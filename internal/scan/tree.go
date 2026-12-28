package scan

import (
	"github.com/ginkcode/agent-sessions/internal/model"
	"github.com/ginkcode/agent-sessions/internal/provider"
)

// maxTreeChecks bounds the changed sessions whose tree fields and position one
// update compares. A larger update counts as a tree change.
const maxTreeChecks = 32

// TreeRevision advances whenever something the session tree, its counts or its
// filters use may have changed: the set of sessions, their order, or a field
// sameTreeFields compares. It is counted as each update is applied, so a change
// undone by a later one still advances it.
func (c *Catalog) TreeRevision() uint64 { return c.treeRevision.Load() }

// treeBefore is what an update may change, as it was before the update.
type treeBefore struct {
	// changed is already known: sessions come or go, or too many to compare.
	changed bool
	// old holds the sessions the update replaces, by key.
	old map[string]model.SessionMeta
}

// beforeUpdate records what result is about to replace. The caller holds mu.
func (c *Catalog) beforeUpdate(result provider.ScanResult) treeBefore {
	for _, ref := range result.Removed {
		if _, ok := c.byKey[ref.Key()]; ok {
			return treeBefore{changed: true}
		}
	}
	if len(result.Changed) > maxTreeChecks {
		return treeBefore{changed: true}
	}
	old := make(map[string]model.SessionMeta, len(result.Changed))
	for _, m := range result.Changed {
		key := m.Ref.Key()
		was, ok := c.byKey[key]
		if !ok {
			return treeBefore{changed: true}
		}
		old[key] = was
	}
	return treeBefore{old: old}
}

// treeDiffers reports whether the applied update is visible to the tree. The
// caller holds mu.
func (c *Catalog) treeDiffers(before treeBefore) bool {
	if before.changed {
		return true
	}
	// The tree lists sessions newest first. A pair can only swap when one of
	// them changed its time, so only those are compared with the others.
	var moved []movedSession
	for key, was := range before.old {
		now, ok := c.byKey[key]
		if !ok || !sameTreeFields(was, now) {
			return true
		}
		if !was.UpdatedAt.Equal(now.UpdatedAt) {
			moved = append(moved, movedSession{key: key, was: was, now: now})
		}
	}
	if len(moved) == 0 {
		return false
	}
	for key, other := range c.byKey {
		was, replaced := before.old[key]
		if !replaced {
			was = other
		}
		for _, m := range moved {
			if m.key != key && (compareSessions(was, m.was) < 0) != (compareSessions(other, m.now) < 0) {
				return true
			}
		}
	}
	return false
}

type movedSession struct {
	key      string
	was, now model.SessionMeta
}

// sameTreeFields compares what grouping and filtering read from a session,
// apart from UpdatedAt, which only orders the tree. A new field the tree or a
// filter reads belongs here.
func sameTreeFields(a, b model.SessionMeta) bool {
	return a.Ref == b.Ref &&
		a.ParentID == b.ParentID &&
		a.CWD == b.CWD &&
		a.RepoRoot == b.RepoRoot &&
		a.CWDMissing == b.CWDMissing &&
		a.GitBranch == b.GitBranch &&
		a.Title == b.Title &&
		a.FirstPrompt == b.FirstPrompt &&
		a.Model == b.Model &&
		a.Archived == b.Archived &&
		a.Live == b.Live
}
