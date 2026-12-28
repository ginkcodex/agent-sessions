package engine

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/ginkcode/agent-sessions/internal/model"
)

// searchEveryTree is how a group was looked up before its key's prefix chose
// the tree: the first match in the trees of all modes.
func searchEveryTree(key string, sessions []model.SessionMeta) ([]model.SessionRef, bool) {
	for _, mode := range []GroupMode{GroupModeDirAgent, GroupModeAgentDir, GroupModeFlat} {
		for _, node := range flattenGroupNodes(buildGroupNodes(sessions, mode)) {
			if node.Key == key && len(node.Sessions) > 0 {
				return node.Sessions, true
			}
		}
	}
	return nil, false
}

// Every key of every mode selects the same sessions, in the same order, as
// searching all the trees.
func TestGroupSessionRefsMatchesEveryTree(t *testing.T) {
	dirs := []string{"", "/a", "/a/b", "/A", `C:\Work\App`, `c:\work\app`, "/with:colon", "agent:claude-code"}
	agents := []model.AgentID{model.AgentClaude, model.AgentCodex, model.AgentOpenCode}
	for seed := range uint64(20) {
		r := rand.New(rand.NewPCG(seed, 1))
		sessions := make([]model.SessionMeta, 40)
		for i := range sessions {
			m := model.SessionMeta{
				Ref: model.SessionRef{Agent: agents[r.IntN(len(agents))], ID: fmt.Sprintf("s%d", i)},
				CWD: dirs[r.IntN(len(dirs))],
				// Few distinct times, so that ties are common.
				UpdatedAt: time.Unix(int64(r.IntN(5)), 0),
			}
			if i > 0 && r.IntN(2) == 0 {
				parent := sessions[r.IntN(i)]
				m.Ref.Agent, m.ParentID = parent.Ref.Agent, parent.Ref.ID
			}
			sessions[i] = m
		}
		// A parent cycle and a parent that is not in the list.
		sessions[0].ParentID, sessions[0].Ref.Agent = "s1", sessions[1].Ref.Agent
		sessions[1].ParentID = "s0"
		sessions[2].ParentID = "gone"

		keys := []string{"", "dir", "dir:", "dir:/none", "agent:none", "agent-dir:1:x:/a", "dir-agent:2:/a:none", "session:none", "other:/a"}
		for _, mode := range []GroupMode{GroupModeDirAgent, GroupModeAgentDir, GroupModeFlat} {
			for _, node := range flattenGroupNodes(buildGroupNodes(sessions, mode)) {
				keys = append(keys, node.Key)
			}
		}
		for _, key := range keys {
			want, wantOK := searchEveryTree(key, sessions)
			got, ok := groupSessionRefs(key, sessions)
			if ok != wantOK || !slices.Equal(got, want) {
				t.Errorf("seed %d, key %q: %v, %v; want %v, %v", seed, key, got, ok, want, wantOK)
			}
		}
	}
}
