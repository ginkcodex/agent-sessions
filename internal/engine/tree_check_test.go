package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/ginkcode/agent-sessions/internal/model"
	"github.com/ginkcode/agent-sessions/internal/provider"
	"github.com/ginkcode/agent-sessions/internal/scan"
)

// treeView is everything a client loads when the tree is dirty, for every mode
// and every kind of filter.
func treeView(t *testing.T, svc *Service) string {
	t.Helper()
	filters := []FilterOpts{
		{},
		{Archived: true},
		{LiveOnly: true},
		{HideSubagents: true},
		{HasSubagents: true},
		{Agent: string(model.AgentCodex)},
		{Query: "x"},
		{Path: "/a"},
	}
	var views []any
	for _, filter := range filters {
		for _, mode := range []GroupMode{GroupModeDirAgent, GroupModeAgentDir, GroupModeFlat} {
			nodes, err := svc.ListGroups(mode, filter)
			if err != nil {
				t.Fatal(err)
			}
			views = append(views, nodes)
		}
		counts, err := svc.AgentCounts(filter)
		if err != nil {
			t.Fatal(err)
		}
		views = append(views, counts)
	}
	data, err := json.Marshal(views)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func treeTestService(t *testing.T, sessions ...model.SessionMeta) *Service {
	t.Helper()
	catalog := scan.NewCatalog()
	catalog.Reset(sessions)
	svc := NewService(catalog, nil)
	svc.SetDataDir(t.TempDir())
	return svc
}

func treeSession(id string, hour int) model.SessionMeta {
	at := time.Date(2026, 1, 1, hour, 0, 0, 0, time.UTC)
	return model.SessionMeta{
		Ref:       model.SessionRef{Agent: model.AgentClaude, ID: id},
		CWD:       "/a",
		Title:     "title " + id,
		CreatedAt: at,
		UpdatedAt: at,
	}
}

// changeField gives one field of a session another value.
func changeField(t *testing.T, v reflect.Value) {
	t.Helper()
	switch x := v.Addr().Interface().(type) {
	case *model.SessionRef:
		x.ID += "-x"
	case *time.Time:
		*x = x.Add(90 * time.Minute)
	case *string:
		*x += "x"
	case *bool:
		*x = !*x
	case *float64:
		*x++
	case *model.MessageCounts:
		x.User++
	case *model.TokenUsage:
		x.Input++
	default:
		t.Fatalf("no change for a %s field; decide whether the tree reads it", v.Type())
	}
}

// Every field that shows in the tree, its counts or its filters must advance
// the revision. A field added to SessionMeta is tried too.
func TestTreeRevisionCoversEveryField(t *testing.T) {
	// Fields that change on a live session and that the tree never reads.
	quiet := map[string]bool{
		"ParentToolCallID": true, "SourcePath": true, "AgentName": true, "CreatedAt": true,
		"Counts": true, "Tokens": true, "CostUSD": true, "LiveStatus": true,
		"AgentVersion": true, "Turn": true,
	}
	fields := reflect.TypeFor[model.SessionMeta]()
	for i := range fields.NumField() {
		name := fields.Field(i).Name
		svc := treeTestService(t, treeSession("a", 3), treeSession("b", 2), treeSession("c", 1))
		before, revision := treeView(t, svc), svc.catalog.TreeRevision()

		m := treeSession("b", 2)
		changeField(t, reflect.ValueOf(&m).Elem().Field(i))
		result := provider.ScanResult{Changed: []model.SessionMeta{m}}
		if m.Ref.ID != "b" {
			result.Removed = []model.SessionRef{{Agent: model.AgentClaude, ID: "b"}}
		}
		svc.catalog.Apply(result)

		advanced := svc.catalog.TreeRevision() != revision
		if !advanced && treeView(t, svc) != before {
			t.Errorf("%s changed the tree without advancing the revision", name)
		}
		// UpdatedAt moved b past a, so it advances too.
		if advanced == quiet[name] {
			t.Errorf("%s: revision advanced = %v", name, advanced)
		}
	}
}

func TestTreeRevisionFollowsOrder(t *testing.T) {
	svc := treeTestService(t, treeSession("a", 3), treeSession("b", 1))
	advanced := func(change func()) bool {
		revision := svc.catalog.TreeRevision()
		change()
		return svc.catalog.TreeRevision() != revision
	}
	apply := func(sessions ...model.SessionMeta) func() {
		return func() { svc.catalog.Apply(provider.ScanResult{Changed: sessions}) }
	}
	if advanced(apply(treeSession("a", 4))) {
		t.Error("a newer time that keeps the order advanced the revision")
	}
	if advanced(apply(treeSession("b", 2))) {
		t.Error("an older session staying last advanced the revision")
	}
	if !advanced(apply(treeSession("b", 5))) {
		t.Error("passing another session did not advance the revision")
	}
	if advanced(apply(treeSession("a", 6), treeSession("b", 7))) {
		t.Error("two sessions moving together advanced the revision")
	}
	if !advanced(apply(treeSession("a", 9), treeSession("b", 8))) {
		t.Error("two sessions swapping did not advance the revision")
	}
	if !advanced(apply(treeSession("new", 1))) {
		t.Error("an added session did not advance the revision")
	}
	if !advanced(func() { svc.catalog.Remove([]model.SessionRef{{Agent: model.AgentClaude, ID: "new"}}) }) {
		t.Error("a removed session did not advance the revision")
	}
}

// Over random updates, an unchanged revision must mean an unchanged tree.
func TestTreeRevisionNeverMissesAChange(t *testing.T) {
	live := func(sessions ...string) map[string]provider.LiveInfo {
		out := map[string]provider.LiveInfo{}
		for i, id := range sessions {
			out[id] = provider.LiveInfo{Status: []string{"busy", "idle"}[i%2]}
		}
		return out
	}
	unchanged := 0
	for seed := range uint64(20) {
		r := rand.New(rand.NewPCG(seed, 1))
		id := func() string { return fmt.Sprint(r.IntN(6)) }
		session := func() model.SessionMeta {
			m := treeSession(id(), r.IntN(8))
			if r.IntN(2) == 0 {
				m.Ref.Agent = model.AgentCodex
			}
			m.CWD = []string{"/a", `C:\Work`, `c:\work`}[r.IntN(3)]
			if r.IntN(3) == 0 {
				m.ParentID = id()
			}
			return m
		}
		svc := treeTestService(t, session(), session(), session(), session(), session(), session())
		before, revision := treeView(t, svc), svc.catalog.TreeRevision()
		for step := range 150 {
			all := svc.catalog.All()
			pick := func() model.SessionMeta {
				if len(all) == 0 {
					return session()
				}
				m := all[r.IntN(len(all))]
				switch r.IntN(5) {
				case 0:
					m.UpdatedAt = m.UpdatedAt.Add(time.Duration(r.IntN(9)-4) * time.Hour)
				case 1:
					m.UpdatedAt = m.UpdatedAt.Add(time.Minute)
					m.Tokens.Output++
				case 2:
					m.Live = !m.Live
				case 3:
					m.LiveStatus = "idle"
				default:
					return session()
				}
				return m
			}
			switch r.IntN(8) {
			case 0:
				svc.catalog.Remove([]model.SessionRef{pick().Ref})
			case 1:
				svc.catalog.ApplyLive(model.AgentClaude, provider.ScanResult{}, live(id(), id()), nil, true)
			case 2:
				svc.catalog.ApplyLive(model.AgentCodex, provider.ScanResult{Changed: []model.SessionMeta{pick()}}, live(id()), nil, true)
			case 3:
				svc.catalog.ApplyLive(model.AgentClaude, provider.ScanResult{Changed: []model.SessionMeta{pick()}}, nil, errors.New("live"), true)
			case 4:
				svc.catalog.Apply(provider.ScanResult{Changed: []model.SessionMeta{pick(), pick()}})
			default:
				svc.catalog.Apply(provider.ScanResult{Changed: []model.SessionMeta{pick()}})
			}
			after, next := treeView(t, svc), svc.catalog.TreeRevision()
			if next == revision {
				unchanged++
				if after != before {
					t.Fatalf("seed %d step %d: the tree changed without a new revision", seed, step)
				}
			}
			before, revision = after, next
		}
	}
	if unchanged < 100 {
		t.Fatalf("only %d updates kept the revision; the test checks too little", unchanged)
	}
}

func TestCatalogEventsReportTreeChanges(t *testing.T) {
	svc := treeTestService(t, treeSession("a", 3), treeSession("b", 2))
	timers, events := &fakeTimers{}, &recorder{}
	bus := NewCatalogBusWith(events, timers.afterFunc, time.Second)
	bus.SetTreeCheck(svc.treeCheck())
	a := []model.SessionRef{{Agent: model.AgentClaude, ID: "a"}}
	dirty := func(note func()) bool {
		t.Helper()
		note()
		timers.fire()
		all := events.get()
		return all[len(all)-1].GroupsDirty
	}
	changed := func() { bus.NoteChanged(a, nil) }
	apply := func(m model.SessionMeta) { svc.catalog.Apply(provider.ScanResult{Changed: []model.SessionMeta{m}}) }

	if !dirty(changed) {
		t.Error("the first event must be dirty")
	}
	if dirty(func() {
		m := treeSession("a", 4)
		m.Counts.Assistant = 7
		apply(m)
		changed()
	}) {
		t.Error("new messages alone made the tree dirty")
	}
	if !dirty(func() {
		m := treeSession("a", 5)
		m.Title = "renamed"
		apply(m)
		changed()
		m.Tokens.Input = 1
		apply(m)
		changed()
	}) {
		t.Error("a rename merged with a quiet change was not dirty")
	}
	if !dirty(func() { bus.NoteChanged(nil, a) }) {
		t.Error("a removal was not dirty")
	}
	if !dirty(func() { bus.NotifyFullRefresh() }) {
		t.Error("a full refresh was not dirty")
	}

	// The tree also lists registered workspaces.
	dir := filepath.Join(t.TempDir(), "workspace")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := svc.updateWorkspace(dir, true); err != nil {
		t.Fatal(err)
	}
	if !dirty(changed) {
		t.Error("a registered workspace did not make the tree dirty")
	}
	if dirty(changed) {
		t.Error("an unchanged workspace made the tree dirty")
	}
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	if !dirty(changed) {
		t.Error("a deleted workspace folder did not make the tree dirty")
	}
}

func TestEngineEventsCheckTheTree(t *testing.T) {
	e := NewEngine(WithService(treeTestService(t)), WithCacheEnabled(false))
	if err := e.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = e.Close() }()
	bus := e.Events()
	bus.mu.Lock()
	defer bus.mu.Unlock()
	if bus.treeChanged == nil {
		t.Fatal("the engine's events do not check the tree")
	}
}
