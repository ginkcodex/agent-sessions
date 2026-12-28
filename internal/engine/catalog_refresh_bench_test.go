package engine

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/ginkcode/agent-sessions/internal/model"
	"github.com/ginkcode/agent-sessions/internal/provider"
	"github.com/ginkcode/agent-sessions/internal/scan"
)

// BenchmarkCatalogRefresh measures what a client asks for after a catalog
// event: the tree, the agent counts and the whole session list. In "changed"
// a session changes before each round, as when an agent is writing; in
// "unchanged" the catalog stays as it is.
func BenchmarkCatalogRefresh(b *testing.B) {
	for _, n := range []int{1000, 10000} {
		for _, changed := range []bool{true, false} {
			name := "unchanged"
			if changed {
				name = "changed"
			}
			b.Run(fmt.Sprintf("%d/%s", n, name), func(b *testing.B) {
				catalog, all := benchCatalog(n)
				svc := NewService(catalog, nil)
				b.ReportAllocs()
				i := 0
				for b.Loop() {
					if changed {
						m := all[i%n]
						m.UpdatedAt = m.UpdatedAt.Add(time.Duration(i) * time.Minute)
						catalog.Apply(provider.ScanResult{Changed: []model.SessionMeta{m}})
						i++
					}
					if _, err := svc.ListGroups(GroupModeAgentDir, FilterOpts{}); err != nil {
						b.Fatal(err)
					}
					if counts, err := svc.AgentCounts(FilterOpts{}); err != nil || counts[string(model.AgentClaude)] != n {
						b.Fatalf("counts = %v, err = %v", counts, err)
					}
					if rows, err := svc.ListSessions("", FilterOpts{}, SortOpts{Desc: true}); err != nil || len(rows) != n {
						b.Fatalf("rows = %d, err = %v", len(rows), err)
					}
				}
			})
		}
	}
}

// BenchmarkKnownDirectory measures the check made for every file request.
func BenchmarkKnownDirectory(b *testing.B) {
	catalog, all := benchCatalog(10000)
	svc := NewService(catalog, nil)
	dir := all[0].CWD // the oldest session's
	b.ReportAllocs()
	for b.Loop() {
		if !svc.knownDirectory(dir) {
			b.Fatal("directory not known")
		}
	}
}

func benchCatalog(n int) (*scan.Catalog, []model.SessionMeta) {
	start := time.Unix(1_600_000_000, 0)
	all := make([]model.SessionMeta, n)
	for i := range all {
		all[i] = model.SessionMeta{
			Ref:       model.SessionRef{Agent: model.AgentClaude, ID: fmt.Sprintf("session-%05d", i)},
			Title:     "synthetic session",
			CWD:       fmt.Sprintf("/tmp/synthetic/project%03d", i*100/n),
			CreatedAt: start,
			UpdatedAt: start.Add(time.Duration(i) * time.Second),
		}
	}
	catalog := scan.NewCatalog()
	catalog.Reset(all)
	return catalog, all
}

// BenchmarkListGroupSessions measures the session list of one selected group.
func BenchmarkListGroupSessions(b *testing.B) {
	catalog, all := benchCatalog(10000)
	svc := NewService(catalog, nil)
	for _, bc := range []struct{ name, key string }{
		{"directory", "dir:" + all[0].CWD},
		{"agent", "agent:" + string(model.AgentClaude)},
		{"session", "session:" + all[0].Ref.Key()},
	} {
		b.Run(bc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if rows, err := svc.ListSessions(bc.key, FilterOpts{}, SortOpts{Desc: true}); err != nil || len(rows) == 0 {
					b.Fatalf("rows = %d, err = %v", len(rows), err)
				}
			}
		})
	}
}

// BenchmarkTreeReload compares what a client's tree reload costs the server with
// the check that lets it be skipped, after one session gained messages.
func BenchmarkTreeReload(b *testing.B) {
	catalog, _ := benchCatalog(10000)
	svc := NewService(catalog, nil)
	svc.SetDataDir(b.TempDir())
	newest := catalog.All()[0]
	b.Run("reload", func(b *testing.B) {
		b.ReportAllocs()
		size := 0
		for b.Loop() {
			nodes, err := svc.ListGroups(GroupModeDirAgent, FilterOpts{})
			if err != nil {
				b.Fatal(err)
			}
			counts, err := svc.AgentCounts(FilterOpts{})
			if err != nil {
				b.Fatal(err)
			}
			data, err := json.Marshal([]any{nodes, counts})
			if err != nil {
				b.Fatal(err)
			}
			size = len(data)
		}
		b.ReportMetric(float64(size), "wire-B")
	})
	b.Run("apply-and-check", func(b *testing.B) {
		b.ReportAllocs()
		check := svc.treeCheck()
		for b.Loop() {
			newest.UpdatedAt = newest.UpdatedAt.Add(time.Second)
			newest.Counts.Assistant++
			catalog.Apply(provider.ScanResult{Changed: []model.SessionMeta{newest}})
			check()
		}
	})
}
