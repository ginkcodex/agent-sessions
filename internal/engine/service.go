package engine

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"iter"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/ginkcode/agent-sessions/internal/bundle"
	"github.com/ginkcode/agent-sessions/internal/files"
	"github.com/ginkcode/agent-sessions/internal/group"
	"github.com/ginkcode/agent-sessions/internal/launch"
	"github.com/ginkcode/agent-sessions/internal/model"
	"github.com/ginkcode/agent-sessions/internal/paths"
	"github.com/ginkcode/agent-sessions/internal/pathutil"
	"github.com/ginkcode/agent-sessions/internal/provider"
	"github.com/ginkcode/agent-sessions/internal/scan"
)

// transcriptLRUCapacity bounds how many full transcripts stay resident.
const transcriptLRUCapacity = 4

// maxBlobTextBytes caps blob payloads converted to UTF-8 text.
const maxBlobTextBytes = 4 << 20

// ErrUnknownSession is returned when a session reference is not in the catalog.
var ErrUnknownSession = errors.New("unknown session")

// ErrUnknownProvider is returned when no provider is registered for an agent.
var ErrUnknownProvider = errors.New("unknown provider")

// ErrUnknownGroup is returned when a group key does not match any group.
var ErrUnknownGroup = errors.New("unknown group")

// ErrUnknownDirectory is returned when the file viewer is asked for a
// directory no session belongs to.
var ErrUnknownDirectory = errors.New("not a session directory")

// Service is the core application service. It owns the session catalog, the
// provider set, and the transcript/bundle LRUs. It has no Wails or GUI dependencies.
type Service struct {
	catalog   *scan.Catalog
	providers provider.Set

	diagMu   sync.RWMutex
	diag     map[model.AgentID]provider.Diagnostics
	scanErrs map[model.AgentID]error
	states   map[model.AgentID]provider.ScanState

	projects    *projectIndex
	transcripts *transcriptCache
	searchTexts *LRU[string, *sessionSearchText]
	bundles     *LRU[string, *bundle.Bundle]
	dataDir     string
	chatOwners  *chatOwners
}

// NewService wires a Service onto an existing catalog and provider set.
func NewService(catalog *scan.Catalog, providers provider.Set) *Service {
	if catalog == nil {
		catalog = scan.NewCatalog()
	}
	return &Service{
		catalog:     catalog,
		providers:   providers,
		diag:        make(map[model.AgentID]provider.Diagnostics),
		scanErrs:    make(map[model.AgentID]error),
		states:      make(map[model.AgentID]provider.ScanState),
		projects:    newProjectIndex(),
		transcripts: newTranscriptCache(transcriptLRUCapacity, transcriptByteBudget, transcriptBackgroundBudget),
		searchTexts: NewLRU[string, *sessionSearchText](sessionSearchCacheSize),
		bundles:     NewLRU[string, *bundle.Bundle](8),
		chatOwners:  processChatOwners,
	}
}

// Catalog returns the underlying session catalog.
func (s *Service) Catalog() *scan.Catalog {
	return s.catalog
}

// Providers returns the underlying provider set.
func (s *Service) Providers() provider.Set {
	return s.providers
}

// DataDir returns the base directory for handoffs and app data.
func (s *Service) DataDir() string {
	if s.dataDir != "" {
		return s.dataDir
	}
	roots, err := paths.Default()
	if err == nil && roots.Data != "" {
		return roots.Data
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "share", "agent-sessions")
}

// SetDataDir overrides the data directory used for handoff context files.
func (s *Service) SetDataDir(dir string) {
	s.dataDir = dir
}

// ApplyReport records scan diagnostics, errors, and resume states from the
// latest scan run so the frontend can display provider health.
func (s *Service) ApplyReport(report scan.Report) {
	s.diagMu.Lock()
	defer s.diagMu.Unlock()
	for id, d := range report.Diag {
		s.diag[id] = d
	}
	for id, err := range report.Errors {
		s.scanErrs[id] = err
	}
	for id, st := range report.States {
		s.states[id] = st
	}
}

// ListGroups returns the grouped navigation tree for the filtered snapshot.
func (s *Service) ListGroups(mode GroupMode, filter FilterOpts) ([]GroupNode, error) {
	sessions := s.filteredSessions(filter)
	nodes := buildGroupNodes(sessions, mode)
	if mode != GroupModeAgentDir && mode != GroupModeFlat {
		nodes = s.workspaceGroupNodes(nodes, filter)
	}
	return nodes, nil
}

// AgentCounts returns the number of sessions per agent across the whole
// catalog. The agent filter is ignored so every agent's total stays visible
// while one agent is selected; every other filter applies.
func (s *Service) AgentCounts(filter FilterOpts) (map[string]int, error) {
	filter.Agent = ""
	counts := make(map[string]int)
	for m := range filterSessions(s.sessions(), filter) {
		counts[string(m.Ref.Agent)]++
	}
	return counts, nil
}

// ListSessions returns session metadata for one group (or every session when
// groupKey is empty), filtered and sorted for the session list pane.
func (s *Service) ListSessions(groupKey string, filter FilterOpts, sortOpts SortOpts) ([]model.SessionMeta, error) {
	sessions := s.filteredSessions(filter)
	if groupKey == "" {
		sortSessions(sessions, sortOpts)
		return sessions, nil
	}
	refs, ok := groupSessionRefs(groupKey, sessions)
	if !ok {
		if strings.HasPrefix(groupKey, "dir:") && s.registeredWorkspace(strings.TrimPrefix(groupKey, "dir:")) {
			return []model.SessionMeta{}, nil
		}
		return nil, fmt.Errorf("%w: %s", ErrUnknownGroup, groupKey)
	}
	byKey := make(map[string]model.SessionMeta, len(refs))
	for _, m := range sessions {
		byKey[m.Ref.Key()] = m
	}
	out := make([]model.SessionMeta, 0, len(refs))
	for _, ref := range refs {
		if m, ok := byKey[ref.Key()]; ok {
			out = append(out, m)
		}
	}
	sortSessions(out, sortOpts)
	return out, nil
}

// GetSessionMeta returns the catalog metadata for one session.
func (s *Service) GetSessionMeta(ref model.SessionRef) (model.SessionMeta, error) {
	m, ok := s.catalog.Get(ref)
	if !ok {
		return model.SessionMeta{}, fmt.Errorf("%w: %s", ErrUnknownSession, ref.Key())
	}
	return s.withChatLive(m), nil
}

// Chat liveness is a read overlay, never persisted or overwritten by scans.
func (s *Service) withChatLive(m model.SessionMeta) model.SessionMeta {
	if s.chatOwners != nil {
		if _, owned := s.chatOwners.owner(m.Ref); owned {
			m.Live = true
		}
	}
	return m
}

// sessions yields the catalog's sessions with their current chat liveness.
func (s *Service) sessions() iter.Seq[model.SessionMeta] {
	all := s.catalog.Sessions()
	return func(yield func(model.SessionMeta) bool) {
		for m := range all {
			if !yield(s.withChatLive(m)) {
				return
			}
		}
	}
}

// filteredSessions returns the sessions f selects, in a list of the caller's own.
func (s *Service) filteredSessions(f FilterOpts) []model.SessionMeta {
	out := make([]model.SessionMeta, 0, s.catalog.Len())
	return slices.AppendSeq(out, filterSessions(s.sessions(), f))
}

// GetMessages returns one page of a session transcript.
// An offset of -1 requests the latest limit messages, with their actual offset.
func (s *Service) GetMessages(ctx context.Context, ref model.SessionRef, offset int, limit int) (MessagesPage, error) {
	return s.GetMessagesCapped(ctx, ref, offset, limit, PageCap{})
}

// GetMessagesCapped returns one page of a session transcript, as GetMessages
// does, then within the size budget of pc (see PageCap).
func (s *Service) GetMessagesCapped(ctx context.Context, ref model.SessionRef, offset int, limit int, pc PageCap) (MessagesPage, error) {
	if offset < -1 || limit <= 0 || pc.MaxBytes < 0 || pc.Anchor < -1 {
		return MessagesPage{}, fmt.Errorf("invalid page offset=%d limit=%d maxBytes=%d anchor=%d", offset, limit, pc.MaxBytes, pc.Anchor)
	}
	all, rev, err := s.loadTranscriptRevision(ctx, ref)
	if err != nil {
		return MessagesPage{}, err
	}
	page, _ := pageOf(all, rev, offset, limit)
	return capPage(page, pc), nil
}

// pageOf returns the page of all at a validated offset and limit, and the
// index its messages start at.
func pageOf(all *model.Transcript, rev string, offset, limit int) (MessagesPage, int) {
	total := len(all.Messages)
	if offset == -1 {
		offset = max(0, total-limit)
	}
	start := min(offset, total)
	end := min(start+limit, total)
	page := make([]model.Message, end-start)
	copy(page, all.Messages[start:end])
	return MessagesPage{
		Messages:   page,
		Offset:     offset,
		Limit:      limit,
		TotalCount: total,
		HasMore:    end < total,
		Revision:   rev,
	}, start
}

// capPage keeps the contiguous run of page's messages around pc.Anchor that
// fits pc.MaxBytes: from the anchor it adds one message before and one after
// in turn, stopping on each side at the first that does not fit. The anchor
// is always kept, even alone over budget.
func capPage(page MessagesPage, pc PageCap) MessagesPage {
	n := len(page.Messages)
	if pc.MaxBytes <= 0 || n == 0 {
		return page
	}
	start := min(page.Offset, page.TotalCount) // index of page.Messages[0]
	anchor := n - 1
	if pc.Anchor >= 0 {
		anchor = min(max(pc.Anchor-start, 0), n-1)
	}
	lo, hi := anchor, anchor+1 // kept: page.Messages[lo:hi]
	used := model.MessageBytes(&page.Messages[anchor])
	for before, after := lo > 0, hi < n; before || after; {
		if before {
			if b := model.MessageBytes(&page.Messages[lo-1]); used+b <= pc.MaxBytes {
				used += b
				lo--
				before = lo > 0
			} else {
				before = false
			}
		}
		if after {
			if b := model.MessageBytes(&page.Messages[hi]); used+b <= pc.MaxBytes {
				used += b
				hi++
				after = hi < n
			} else {
				after = false
			}
		}
	}
	if lo == 0 && hi == n {
		return page
	}
	page.Messages = page.Messages[lo:hi:hi]
	page.Offset = start + lo
	page.Limit = hi - lo
	page.HasMore = start+hi < page.TotalCount
	page.Capped = true
	return page
}

// GetBlob returns provider-attached content referenced by a message part.
func (s *Service) GetBlob(ctx context.Context, ref model.SessionRef, key string) (BlobResponse, error) {
	prov, ok := s.providers.Get(ref.Agent)
	if !ok {
		return BlobResponse{}, fmt.Errorf("%w: %s", ErrUnknownProvider, ref.Agent)
	}
	raw, err := prov.Blob(ctx, ref, key)
	if err != nil {
		return BlobResponse{}, err
	}
	resp := BlobResponse{Mime: "application/octet-stream"}
	if len(raw) <= maxBlobTextBytes && utf8.Valid(raw) && !looksBinary(raw) {
		resp.Data = string(raw)
		resp.Mime = "text/plain"
		return resp, nil
	}
	resp.Data = base64.StdEncoding.EncodeToString(raw)
	resp.IsBinary = true
	return resp, nil
}

func looksBinary(data []byte) bool {
	n := len(data)
	if n > 1024 {
		n = 1024
	}
	return bytes.IndexByte(data[:n], 0) != -1
}

// CopyResumeCommand builds the provider resume command for a session as one
// line for the local shell (see launch.Format).
func (s *Service) CopyResumeCommand(ref model.SessionRef) (string, error) {
	cmd, err := s.ResumeLaunch(ref)
	if err != nil {
		return "", err
	}
	return launch.Format(cmd), nil
}

// ResumeLaunch returns the provider resume command for a session, to run in
// the session's working directory.
func (s *Service) ResumeLaunch(ref model.SessionRef) (provider.Command, error) {
	prov, ok := s.providers.Get(ref.Agent)
	if !ok {
		return provider.Command{}, fmt.Errorf("%w: %s", ErrUnknownProvider, ref.Agent)
	}
	m, ok := s.catalog.Get(ref)
	if !ok {
		return provider.Command{}, fmt.Errorf("%w: %s", ErrUnknownSession, ref.Key())
	}
	cmd := prov.ResumeCommand(m)
	if m.CWD != "" {
		cmd.Dir = m.CWD
	}
	return cmd, nil
}

// NewSessionLaunch returns the command that starts a fresh session of agent
// in dir. Sessions start only in directories the catalog knows that still
// exist, so a typo or a stale project never starts an agent elsewhere.
func (s *Service) NewSessionLaunch(agent model.AgentID, dir string) (provider.Command, error) {
	prov, ok := s.providers.Get(agent)
	if !ok {
		return provider.Command{}, fmt.Errorf("%w: %s", ErrUnknownProvider, agent)
	}
	if err := s.checkLaunchDir(dir); err != nil {
		return provider.Command{}, err
	}
	cmd := prov.NewSessionCommand(dir)
	cmd.Dir = dir
	return cmd, nil
}

// checkLaunchDir allows starting an agent only in a directory the catalog
// knows that still exists, so a typo or a stale project never starts one
// elsewhere.
func (s *Service) checkLaunchDir(dir string) error {
	if !s.knownDirectory(dir) {
		return fmt.Errorf("%w: %s", ErrUnknownDirectory, dir)
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return fmt.Errorf("the project directory %s no longer exists", dir)
	}
	return nil
}

// AgentStatus is whether an agent's CLI is installed where its new sessions
// would start.
type AgentStatus struct {
	Agent model.AgentID `json:"agent"`
	Name  string        `json:"name"`
	// Installed is true when the lookup a launch makes finds the CLI.
	Installed bool `json:"installed"`
	// Hint says what to install when it is not.
	Hint string `json:"hint,omitempty"`
}

// findAgent locates an agent CLI as launches do; tests replace it.
var findAgent = launch.Find

// NewSessionAgents reports each provider's agent and whether its CLI is
// installed on this machine, found the way NewSessionLaunch's command is.
func (s *Service) NewSessionAgents() []AgentStatus {
	out := make([]AgentStatus, 0, len(s.providers))
	for _, prov := range s.providers {
		st := AgentStatus{Agent: prov.ID(), Name: prov.DisplayName()}
		argv := prov.NewSessionCommand("").Argv
		if len(argv) == 0 {
			continue
		}
		if _, err := findAgent(argv[0]); err != nil {
			st.Hint = strings.TrimPrefix(err.Error(), launch.ErrAgentNotFound.Error()+": ")
		} else {
			st.Installed = true
		}
		out = append(out, st)
	}
	return out
}

// RevealSource exposes the session's source path directory.
func (s *Service) RevealSource(ref model.SessionRef) (string, error) {
	m, ok := s.catalog.Get(ref)
	if !ok {
		return "", fmt.Errorf("%w: %s", ErrUnknownSession, ref.Key())
	}
	if m.SourcePath == "" {
		return "", fmt.Errorf("session %s has no source path", ref.Key())
	}
	return filepath.Dir(m.SourcePath), nil
}

// Diagnostics returns aggregated scanner health.
func (s *Service) Diagnostics() (provider.Diagnostics, error) {
	s.diagMu.RLock()
	defer s.diagMu.RUnlock()

	var total provider.Diagnostics
	for _, d := range s.diag {
		total.Merge(d)
	}
	return total, nil
}

// DiagnosticsByProvider returns per-provider diagnostics and errors.
func (s *Service) DiagnosticsByProvider() map[string]provider.Diagnostics {
	s.diagMu.RLock()
	defer s.diagMu.RUnlock()

	out := make(map[string]provider.Diagnostics, len(s.diag))
	for id, d := range s.diag {
		out[string(id)] = d
	}
	return out
}

// ScanErrors returns the last scan error per provider, if any.
func (s *Service) ScanErrors() map[string]string {
	s.diagMu.RLock()
	defer s.diagMu.RUnlock()

	out := make(map[string]string, len(s.scanErrs))
	for id, err := range s.scanErrs {
		out[string(id)] = err.Error()
	}
	return out
}

// ScanStates returns a snapshot of provider scan states for incremental runners.
func (s *Service) ScanStates() map[model.AgentID]provider.ScanState {
	s.diagMu.RLock()
	defer s.diagMu.RUnlock()

	out := make(map[model.AgentID]provider.ScanState, len(s.states))
	for id, st := range s.states {
		out[id] = st
	}
	return out
}

func (s *Service) loadTranscript(ctx context.Context, ref model.SessionRef) (*model.Transcript, error) {
	tr, _, err := s.loadTranscriptRevision(ctx, ref)
	return tr, err
}

// LoadForIndex loads a transcript for full-text indexing. It never returns a
// snapshot read before the call: with an incremental provider it resumes the
// session's cached state to the source's current end, without making a
// foreground entry more recently used or evicting one for a session that is
// not open. Other providers parse the session in full, bypassing the cache.
func (s *Service) LoadForIndex(ctx context.Context, ref model.SessionRef) (*model.Transcript, error) {
	prov, ok := s.providers.Get(ref.Agent)
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrUnknownProvider, ref.Agent)
	}
	if _, ok := prov.(provider.IncrementalLoader); !ok {
		return prov.Load(ctx, ref)
	}
	return s.transcripts.loadForIndex(ctx, ref.Key(), func(loadCtx context.Context, prev provider.TranscriptState) (provider.IncrementalResult, error) {
		return provider.LoadIncremental(loadCtx, prov, ref, prev)
	})
}

// loadTranscriptRevision also returns the snapshot's cache revision, or ""
// when the snapshot was superseded before it could be published.
func (s *Service) loadTranscriptRevision(ctx context.Context, ref model.SessionRef) (*model.Transcript, string, error) {
	// Preserve unknown-provider errors without scheduling shared work.
	prov, ok := s.providers.Get(ref.Agent)
	if !ok {
		return nil, "", fmt.Errorf("%w: %s", ErrUnknownProvider, ref.Agent)
	}
	_, resumable := prov.(provider.IncrementalLoader)
	return s.transcripts.load(ctx, ref.Key(), resumable, func(loadCtx context.Context, prev provider.TranscriptState) (provider.IncrementalResult, error) {
		return provider.LoadIncremental(loadCtx, prov, ref, prev)
	})
}

// EvictTranscript drops one cached transcript and its provider state, and
// prevents loads already in flight for that session from caching their
// possibly stale result. The next load parses cold.
func (s *Service) EvictTranscript(key string) {
	s.transcripts.evict(key)
}

// EvictTranscripts handles a scan's changes. Changed sessions become stale:
// the next read loads their current content, resuming the provider's previous
// parse where it can. Removed sessions are dropped. Loads of other sessions
// are unaffected.
func (s *Service) EvictTranscripts(changed, removed []model.SessionRef) {
	keys := func(refs []model.SessionRef) []string {
		out := make([]string, len(refs))
		for i, ref := range refs {
			out[i] = ref.Key()
		}
		return out
	}
	s.transcripts.invalidate(keys(changed)...)
	s.transcripts.evict(keys(removed)...)
}

// ClearTranscripts drops every cached transcript, for scans that rebuild the
// catalog without reporting which sessions changed. No load started before it
// can populate the cache.
func (s *Service) ClearTranscripts() {
	s.transcripts.clear()
}

func (s *Service) evictTranscript(key string) {
	s.EvictTranscript(key)
}

// ValidateRefs checks that refs still exist in the current catalog.
func (s *Service) ValidateRefs(refs []model.SessionRef) error {
	for _, ref := range refs {
		if _, ok := s.catalog.Get(ref); !ok {
			return fmt.Errorf("%w: %s", ErrUnknownSession, ref.Key())
		}
	}
	return nil
}

func (s *Service) validateRefs(refs []model.SessionRef) error {
	return s.ValidateRefs(refs)
}

// filterSessions yields the sessions f selects. With HasSubagents it goes
// through sessions twice.
func filterSessions(sessions iter.Seq[model.SessionMeta], f FilterOpts) iter.Seq[model.SessionMeta] {
	query := strings.ToLower(strings.TrimSpace(f.Query))
	path := strings.ToLower(strings.TrimSpace(f.Path))
	agent := model.AgentID(f.Agent)
	var hasChild map[string]bool
	if f.HasSubagents {
		hasChild = make(map[string]bool)
		for m := range sessions {
			if m.ParentID != "" {
				hasChild[model.SessionRef{Agent: m.Ref.Agent, ID: m.ParentID}.Key()] = true
			}
		}
	}
	return func(yield func(model.SessionMeta) bool) {
		for m := range sessions {
			if agent != "" && m.Ref.Agent != agent {
				continue
			}
			if f.LiveOnly && !m.Live {
				continue
			}
			if f.HideSubagents && m.ParentID != "" {
				continue
			}
			if !f.Archived && m.Archived {
				continue
			}
			if query != "" && !matchesQuery(m, query) {
				continue
			}
			if path != "" && !matchesPath(m, path) {
				continue
			}
			if f.HasSubagents && !hasChild[m.Ref.Key()] {
				continue
			}
			if !yield(m) {
				return
			}
		}
	}
}

func matchesQuery(m model.SessionMeta, query string) bool {
	haystacks := []string{
		m.Title,
		m.FirstPrompt,
		m.CWD,
		m.RepoRoot,
		m.Model,
		m.GitBranch,
		string(m.Ref.Agent),
		m.Ref.ID,
	}
	for _, h := range haystacks {
		if h != "" && strings.Contains(strings.ToLower(h), query) {
			return true
		}
	}
	return false
}

func matchesPath(m model.SessionMeta, path string) bool {
	return strings.Contains(strings.ToLower(m.CWD), path) ||
		strings.Contains(strings.ToLower(m.RepoRoot), path)
}

// groupSessionRefs returns the sessions of the group with the given key. The
// key's prefix names the one tree that holds it.
func groupSessionRefs(groupKey string, sessions []model.SessionMeta) ([]model.SessionRef, bool) {
	var mode GroupMode
	switch prefix, _, _ := strings.Cut(groupKey, ":"); prefix {
	case "dir", "dir-agent":
		mode = GroupModeDirAgent
	case "agent", "agent-dir":
		mode = GroupModeAgentDir
	case "session":
		// A session's subtree is the same in every mode; Flat is the cheapest.
		mode = GroupModeFlat
	default:
		return nil, false
	}
	for _, node := range flattenGroupNodes(buildGroupNodes(sessions, mode)) {
		if node.Key == groupKey && len(node.Sessions) > 0 {
			return node.Sessions, true
		}
	}
	return nil, false
}

// FlattenGroupNodes recursively walks a tree of group nodes into a flat slice.
func FlattenGroupNodes(nodes []GroupNode) []GroupNode {
	out := make([]GroupNode, 0, len(nodes))
	var walk func([]GroupNode)
	walk = func(ns []GroupNode) {
		for _, n := range ns {
			out = append(out, n)
			walk(n.Children)
		}
	}
	walk(nodes)
	return out
}

func flattenGroupNodes(nodes []GroupNode) []GroupNode {
	return FlattenGroupNodes(nodes)
}

func buildGroupNodes(sessions []model.SessionMeta, mode GroupMode) []GroupNode {
	groupMode := group.GroupMode(mode)
	switch mode {
	case GroupModeDirAgent, GroupModeAgentDir, GroupModeFlat:
	default:
		groupMode = group.DirAgent
	}
	nodes := group.Build(sessions, group.Options{Mode: groupMode})
	out := make([]GroupNode, 0, len(nodes))
	for _, n := range nodes {
		out = append(out, convertGroupNode(n))
	}
	return out
}

func convertGroupNode(n group.Node) GroupNode {
	out := GroupNode{
		Key:          n.Key,
		Label:        n.Label,
		Kind:         string(n.Kind),
		Agent:        string(n.Agent),
		CWD:          n.Path,
		CWDMissing:   n.Missing,
		SessionCount: n.Count,
	}
	if n.Kind != group.Session {
		out.Sessions = n.SessionRefs
		out.Secondary = n.Label
	} else {
		out.Sessions = sessionSubtreeRefs(n)
	}
	if len(n.Children) > 0 {
		out.Children = make([]GroupNode, 0, len(n.Children))
		for _, child := range n.Children {
			out.Children = append(out.Children, convertGroupNode(child))
		}
	}
	return out
}

func sessionSubtreeRefs(n group.Node) []model.SessionRef {
	refs := append([]model.SessionRef(nil), n.SessionRefs...)
	for _, child := range n.Children {
		if child.Kind == group.Session {
			refs = append(refs, sessionSubtreeRefs(child)...)
		}
	}
	return refs
}

func sortSessions(sessions []model.SessionMeta, opts SortOpts) {
	desc := opts.Desc
	less := func(a, b model.SessionMeta) bool { return false }
	switch opts.Field {
	case "created", "createdAt":
		less = func(a, b model.SessionMeta) bool { return a.CreatedAt.Before(b.CreatedAt) }
	case "title":
		less = func(a, b model.SessionMeta) bool { return strings.ToLower(a.Title) < strings.ToLower(b.Title) }
	case "messages", "count":
		less = func(a, b model.SessionMeta) bool { return a.Counts.Total() < b.Counts.Total() }
	case "tokens":
		less = func(a, b model.SessionMeta) bool {
			return a.Tokens.Input+a.Tokens.Output < b.Tokens.Input+b.Tokens.Output
		}
	case "cost", "costUsd":
		less = func(a, b model.SessionMeta) bool { return a.CostUSD < b.CostUSD }
	default:
		less = func(a, b model.SessionMeta) bool { return a.UpdatedAt.Before(b.UpdatedAt) }
	}
	sort.SliceStable(sessions, func(i, j int) bool {
		if desc {
			return less(sessions[j], sessions[i])
		}
		return less(sessions[i], sessions[j])
	})
}

// knownDirectory authorizes only explicit workspace roots and exact session
// cwd/repository roots. Registering a root does not authorize other roots.
func (s *Service) knownDirectory(dir string) bool {
	if dir == "" {
		return false
	}
	if s.registeredWorkspace(dir) {
		return true
	}
	want := pathutil.Clean(dir)
	for m := range s.catalog.Sessions() {
		if m.CWD != "" && pathutil.Clean(m.CWD) == want || m.RepoRoot != "" && pathutil.Clean(m.RepoRoot) == want {
			return true
		}
	}
	return false
}

// ListFiles lists the files of a session directory for the file viewer.
func (s *Service) ListFiles(ctx context.Context, dir string) (files.Listing, error) {
	if !s.knownDirectory(dir) {
		return files.Listing{}, fmt.Errorf("%w: %s", ErrUnknownDirectory, dir)
	}
	out, err := s.projects.listing(ctx, pathutil.Clean(dir))
	if !s.knownDirectory(dir) {
		return files.Listing{}, fmt.Errorf("%w: %s", ErrUnknownDirectory, dir)
	}
	if err != nil {
		return files.Listing{}, err
	}
	// Preserve the caller's root spelling on the wire.
	out.Root = dir
	return out, nil
}

// ProjectSnapshot returns only an explicitly unverified path hint. Authorization
// is checked on every hit; retained entries never grant access to forgotten roots.
func (s *Service) ProjectSnapshot(ctx context.Context, dir string) (files.ListingSnapshot, error) {
	if err := ctx.Err(); err != nil {
		return files.ListingSnapshot{}, err
	}
	if !s.knownDirectory(dir) {
		return files.ListingSnapshot{}, fmt.Errorf("%w: %s", ErrUnknownDirectory, dir)
	}
	paths, generation, ok := s.projects.snapshot(pathutil.Clean(dir))
	if !s.knownDirectory(dir) {
		return files.ListingSnapshot{}, fmt.Errorf("%w: %s", ErrUnknownDirectory, dir)
	}
	if !ok {
		return files.ListingSnapshot{}, nil
	}
	paths.Root = dir
	return files.ListingSnapshot{Paths: &paths, Generation: fmt.Sprint(generation), Unverified: true}, nil
}

// BlameFile authorizes and blames one saved line in a session directory.
func (s *Service) BlameFile(ctx context.Context, dir, rel string, line int) (files.BlameLine, error) {
	if !s.knownDirectory(dir) {
		return files.BlameLine{}, fmt.Errorf("%w: %s", ErrUnknownDirectory, dir)
	}
	return files.BlameFile(ctx, dir, rel, line)
}

// SearchFiles authorizes and searches the text of a session directory's
// files.
func (s *Service) SearchFiles(ctx context.Context, dir string, q files.SearchQuery) (files.SearchResult, error) {
	if !s.knownDirectory(dir) {
		return files.SearchResult{}, fmt.Errorf("%w: %s", ErrUnknownDirectory, dir)
	}
	return files.Search(ctx, dir, q)
}

// ReadFile reads one file of a session directory for the file viewer. A
// text file's edit eligibility is checked against policy.
func (s *Service) ReadFile(ctx context.Context, dir, rel string, policy files.EditPolicy) (files.Content, error) {
	if !s.knownDirectory(dir) {
		return files.Content{}, fmt.Errorf("%w: %s", ErrUnknownDirectory, dir)
	}
	c, err := files.Read(ctx, dir, rel)
	if err == nil {
		files.CheckEdit(policy, dir, rel, c.Edit)
	}
	return c, err
}

// ProbeFiles authorizes the exact catalog directory before any filesystem work.
func (s *Service) ProbeFiles(ctx context.Context, dir string, paths []string) (files.ProbeResult, error) {
	if !s.knownDirectory(dir) {
		return files.ProbeResult{}, ErrUnknownDirectory
	}
	return files.Probe(ctx, dir, paths)
}

// SaveFile saves an edited file of a session directory, if it still has the
// revision it was edited from.
func (s *Service) SaveFile(ctx context.Context, dir string, req files.SaveRequest, policy files.EditPolicy) (files.SaveResult, error) {
	if !s.knownDirectory(dir) {
		return files.SaveResult{}, fmt.Errorf("%w: %s", ErrUnknownDirectory, dir)
	}
	return withProjectMutation(s.projects, dir, func() (files.SaveResult, error) {
		return files.Save(ctx, policy, dir, req)
	})
}

// ReplaceInFiles replaces search matches in files of a session directory,
// through the same policy and revision checks as SaveFile.
func (s *Service) ReplaceInFiles(ctx context.Context, dir string, req files.ReplaceRequest, policy files.EditPolicy) (files.ReplaceResult, error) {
	if !s.knownDirectory(dir) {
		return files.ReplaceResult{}, fmt.Errorf("%w: %s", ErrUnknownDirectory, dir)
	}
	return withProjectMutation(s.projects, dir, func() (files.ReplaceResult, error) {
		return files.Replace(ctx, policy, dir, req)
	})
}
