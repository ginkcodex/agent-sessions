package scan

import (
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/ginkcode/agent-sessions/internal/model"
	"github.com/ginkcode/agent-sessions/internal/provider"
)

func catalogMeta(id string, updated int64) model.SessionMeta {
	return model.SessionMeta{Ref: model.SessionRef{Agent: model.AgentClaude, ID: id}, Title: id, UpdatedAt: time.Unix(updated, 0)}
}

// Every write must show in the next read, although reads share a cached list.
func TestCatalogReadsFollowWrites(t *testing.T) {
	c := NewCatalog()
	check := func(step string, want ...string) {
		t.Helper()
		got := []string{}
		for _, m := range c.All() {
			s := m.Ref.ID
			if m.Live {
				s += "*" + m.LiveStatus
			}
			got = append(got, s)
			if one, ok := c.Get(m.Ref); !ok || one != m {
				t.Errorf("%s: All has %+v, Get has %+v, %v", step, m, one, ok)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: sessions = %v, want %v", step, got, want)
		}
		if got := slices.Collect(c.Sessions()); !slices.Equal(got, c.All()) || c.Len() != len(got) {
			t.Errorf("%s: Sessions = %+v, Len = %d, All = %+v", step, got, c.Len(), c.All())
		}
	}
	const claude = model.AgentClaude
	ref := func(id string) model.SessionRef { return model.SessionRef{Agent: claude, ID: id} }

	check("empty")
	c.Reset([]model.SessionMeta{catalogMeta("a", 1), catalogMeta("b", 2)})
	check("reset", "b", "a")
	c.Apply(provider.ScanResult{Changed: []model.SessionMeta{catalogMeta("a", 3), catalogMeta("c", 3)}})
	check("apply", "a", "c", "b") // equal times sort by key
	c.Apply(provider.ScanResult{Removed: []model.SessionRef{ref("c")}})
	check("apply removal", "a", "b")
	live := map[string]provider.LiveInfo{"b": {Status: "busy"}}
	c.ApplyLive(claude, provider.ScanResult{}, live, nil, true)
	check("badge only", "a", "b*busy")
	c.ApplyLive(claude, provider.ScanResult{Changed: []model.SessionMeta{catalogMeta("b", 4)}}, nil, errors.New("live failed"), true)
	check("badge kept", "b*busy", "a")
	c.ApplyLive(claude, provider.ScanResult{}, nil, nil, true)
	check("badge gone", "b", "a")
	c.Remove([]model.SessionRef{ref("b")})
	check("remove", "a")
	c.Reset(nil)
	check("reset to none")
}

// An iteration keeps to the sessions it started with, and may write.
func TestCatalogSessionsWhileWriting(t *testing.T) {
	c := NewCatalog()
	c.Reset([]model.SessionMeta{catalogMeta("a", 1), catalogMeta("b", 2)})
	seq := c.Sessions()
	var got []string
	for range 2 {
		for m := range seq {
			got = append(got, m.Ref.ID)
			m.Title = "changed"
			c.Remove([]model.SessionRef{m.Ref})
		}
	}
	if want := []string{"b", "a", "b", "a"}; !slices.Equal(got, want) || c.Len() != 0 {
		t.Errorf("sessions = %v, want %v; %d left", got, want, c.Len())
	}
}

func TestCatalogAllIsIndependent(t *testing.T) {
	c := NewCatalog()
	c.Reset([]model.SessionMeta{catalogMeta("a", 1), catalogMeta("b", 2)})
	first := c.All()
	first[0].Title, first[0].Live = "changed", true
	slices.Reverse(first)
	_ = append(first[:1], model.SessionMeta{})
	second := c.All()
	if second[0].Ref.ID != "b" || second[0].Title != "b" || second[0].Live || second[1].Ref.ID != "a" {
		t.Errorf("a caller's changes reached the next list: %+v", second)
	}
}

// A reader that starts after a write returned must see it, whatever other
// readers are doing.
func TestCatalogConcurrentReads(t *testing.T) {
	c := NewCatalog()
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
				}
				if !slices.IsSortedFunc(c.All(), func(a, b model.SessionMeta) int { return b.UpdatedAt.Compare(a.UpdatedAt) }) {
					t.Error("list is not sorted")
					return
				}
				for range c.Sessions() {
				}
			}
		})
	}
	for i := range 2000 {
		m := catalogMeta(fmt.Sprint(i%50), int64(i))
		c.Apply(provider.ScanResult{Changed: []model.SessionMeta{m}})
		if got := c.All(); got[0] != m {
			t.Errorf("write %d not visible: first is %+v", i, got[0])
			break
		}
	}
	close(stop)
	wg.Wait()
}
