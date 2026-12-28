package index

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ginkcode/agent-sessions/internal/model"
	"github.com/ginkcode/agent-sessions/internal/provider"
)

// countingLoader counts loads, and fails those of the sessions fails picks.
type countingLoader struct {
	loads atomic.Int64
	fails func(id string) bool
}

func (l *countingLoader) LoadForIndex(_ context.Context, ref model.SessionRef) (*model.Transcript, error) {
	l.loads.Add(1)
	if l.fails != nil && l.fails(ref.ID) {
		return nil, errors.New("unreadable")
	}
	return &model.Transcript{Meta: model.SessionMeta{Ref: ref, Title: ref.ID}}, nil
}

// backlog returns a database with n jobs past their quiet period.
func backlog(t *testing.T, n int) *DB {
	t.Helper()
	db := openWatchTest(t, t.TempDir())
	res := provider.ScanResult{}
	for i := range n {
		ref := model.SessionRef{Agent: model.AgentClaude, ID: fmt.Sprintf("s%02d", i)}
		res.Changed = append(res.Changed, model.SessionMeta{Ref: ref, Title: ref.ID})
	}
	if err := db.CommitScan(t.Context(), model.AgentClaude, res); err != nil {
		t.Fatal(err)
	}
	time.Sleep(ftsQuietPeriod)
	return db
}

func TestBacklogDrainsWithoutWaitingForTicks(t *testing.T) {
	const jobs = 60
	db := backlog(t, jobs)
	var mu sync.Mutex
	var reports []FTSProgress
	start := time.Now()
	worker := StartIndexer(t.Context(), db, &countingLoader{}, func(p FTSProgress) {
		mu.Lock()
		defer mu.Unlock()
		reports = append(reports, p)
	})
	defer worker.Close()
	want := FTSProgress{Done: jobs}
	for {
		mu.Lock()
		done := slices.Contains(reports, want)
		mu.Unlock()
		if done {
			break
		}
		if time.Since(start) > 30*time.Second {
			t.Fatalf("no final report: %+v", reports)
		}
		time.Sleep(10 * time.Millisecond)
	}
	took := time.Since(start)
	// A job a tick would take 9 s.
	if took > jobs*ftsPollInterval/2 {
		t.Errorf("drain took %v", took)
	}

	mu.Lock()
	defer mu.Unlock()
	// The idle report, one when indexing starts, one per throttle period and
	// the final one.
	if limit := int(took/ftsProgressEvery) + 4; len(reports) > limit {
		t.Errorf("%d reports in %v, want at most %d", len(reports), took, limit)
	}
	// Running stays on from the first job until the queue is empty.
	for i, p := range reports[1 : len(reports)-1] {
		if !p.Running {
			t.Errorf("report %d of %d is not running: %+v", i+1, len(reports), p)
		}
	}
	if last := reports[len(reports)-1]; last != want {
		t.Errorf("last report %+v, want %+v", last, want)
	}
}

// Failing jobs wait for the tick: a short pause would retry a large number of
// unreadable sessions, each parsed again, many times as often.
func TestFailingJobsKeepTheTickPace(t *testing.T) {
	db := backlog(t, 40)
	loader := &countingLoader{fails: func(string) bool { return true }}
	start := time.Now()
	worker := StartIndexer(t.Context(), db, loader, nil)
	defer worker.Close()
	time.Sleep(time.Second)
	loads := loader.loads.Load()
	if limit := int64(time.Since(start)/ftsPollInterval) + 2; loads > limit {
		t.Errorf("%d loads in %v, want at most %d", loads, time.Since(start), limit)
	}
}

// A failure slows only the step after it.
func TestBacklogDrainsPastFailingJobs(t *testing.T) {
	const jobs = 60
	db := backlog(t, jobs)
	loader := &countingLoader{fails: func(id string) bool { return id == "s00" || id == "s30" }}
	start := time.Now()
	worker := StartIndexer(t.Context(), db, loader, nil)
	defer worker.Close()
	for {
		p, err := db.ftsProgress(t.Context(), false)
		if err != nil {
			t.Fatal(err)
		}
		if p.Done == jobs-2 && p.Failed == 2 {
			break
		}
		if time.Since(start) > 30*time.Second {
			t.Fatalf("progress %+v", p)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if took := time.Since(start); took > jobs*ftsPollInterval/2 {
		t.Errorf("drain took %v", took)
	}
}
