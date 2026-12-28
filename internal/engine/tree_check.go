package engine

import (
	"fmt"
	"os"
	"strings"
)

// treeCheck returns a function reporting whether what ListGroups and
// AgentCounts read may have changed since its previous call; the first call
// says yes. Chat ownership, which also reaches them, is announced by a full
// refresh. The function is not safe for concurrent calls.
func (s *Service) treeCheck() func() bool {
	var (
		seen       bool
		revision   uint64
		workspaces string
	)
	return func() bool {
		nextRevision, nextWorkspaces := s.catalog.TreeRevision(), s.workspaceState()
		changed := !seen || nextRevision != revision || nextWorkspaces != workspaces
		seen, revision, workspaces = true, nextRevision, nextWorkspaces
		return changed
	}
}

// workspaceState is what the tree shows of the registered workspaces. Another
// window can change the list and anything can remove a folder, so it is read
// for every event.
func (s *Service) workspaceState() string {
	dirs, err := s.listWorkspaces()
	if err != nil {
		return "unreadable"
	}
	var state strings.Builder
	for _, dir := range dirs {
		info, err := os.Stat(dir)
		fmt.Fprintf(&state, "%q %t\n", dir, err == nil && info.IsDir())
	}
	return state.String()
}
