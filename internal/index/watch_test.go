package index

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"sync"
	"testing"
	"time"

	"github.com/ginkcode/agent-sessions/internal/model"
	"github.com/ginkcode/agent-sessions/internal/provider"
)

func openWatchTest(t testing.TB, dir string) *DB {
	t.Helper()
	db, err := Open(context.Background(), dir, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func commitSession(ctx context.Context, db *DB, id string) error {
	meta := model.SessionMeta{Ref: model.SessionRef{Agent: model.AgentClaude, ID: id}, Title: id}
	return db.CommitScan(ctx, model.AgentClaude, provider.ScanResult{Changed: []model.SessionMeta{meta}})
}

// TestHelperCommit is the other process of TestQueueSeesOtherWriters.
func TestHelperCommit(t *testing.T) {
	dir := os.Getenv("INDEX_HELPER_DIR")
	if dir == "" {
		t.Skip("only runs as a helper process")
	}
	if err := commitSession(t.Context(), openWatchTest(t, dir), "other-process"); err != nil {
		t.Fatal(err)
	}
}

func TestQueueSeesOtherWriters(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	db := openWatchTest(t, dir)
	watch := db.watchChanges(ctx)
	if watch == nil {
		t.Fatal("no watch")
	}
	defer watch.close()

	var queue ftsQueue
	refresh := func(want bool, jobs int) {
		t.Helper()
		reread, err := queue.refresh(ctx, db, watch)
		if err != nil || reread != want || len(queue.jobs) != jobs {
			t.Fatalf("reread %t, %d jobs, %v; want %t, %d jobs", reread, len(queue.jobs), err, want, jobs)
		}
	}
	refresh(true, 0)
	refresh(false, 0)
	if _, err := db.ftsProgress(ctx, false); err != nil {
		t.Fatal(err)
	}
	refresh(false, 0) // reading is no change

	if err := commitSession(ctx, db, "same-handle"); err != nil {
		t.Fatal(err)
	}
	refresh(true, 1)
	refresh(false, 1)

	if err := commitSession(ctx, openWatchTest(t, dir), "other-handle"); err != nil {
		t.Fatal(err)
	}
	refresh(true, 2)
	refresh(false, 2)

	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestHelperCommit$")
	cmd.Env = append(os.Environ(), "INDEX_HELPER_DIR="+dir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("helper: %v\n%s", err, out)
	}
	refresh(true, 3)
	refresh(false, 3)
}

// Without a watch every look reads the queue, as before.
func TestQueueWithoutWatch(t *testing.T) {
	ctx := t.Context()
	db := openWatchTest(t, t.TempDir())
	var queue ftsQueue
	for range 2 {
		if reread, err := queue.refresh(ctx, db, nil); err != nil || !reread {
			t.Fatalf("reread %t, %v", reread, err)
		}
	}
	closed := db.watchChanges(ctx)
	closed.close()
	if _, ok := closed.version(ctx); ok {
		t.Fatal("a closed watch gave a version")
	}
}

type watchLoader struct{}

func (watchLoader) LoadForIndex(_ context.Context, ref model.SessionRef) (*model.Transcript, error) {
	return &model.Transcript{Meta: model.SessionMeta{Ref: ref, Title: ref.ID}}, nil
}

// An idle worker picks up jobs nobody told it about, and reports them.
func TestWorkerWakesForUnannouncedJobs(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	db := openWatchTest(t, dir)
	var mu sync.Mutex
	var reports []FTSProgress
	worker := StartIndexer(ctx, db, watchLoader{}, func(p FTSProgress) {
		mu.Lock()
		defer mu.Unlock()
		reports = append(reports, p)
	})
	defer worker.Close()
	last := func() (FTSProgress, int) {
		mu.Lock()
		defer mu.Unlock()
		if len(reports) == 0 {
			return FTSProgress{}, 0
		}
		return reports[len(reports)-1], len(reports)
	}
	await := func(want FTSProgress) {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for {
			got, _ := last()
			if got == want {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("progress %+v, want %+v", got, want)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}

	await(FTSProgress{})
	other := openWatchTest(t, dir)
	for i := range 3 {
		time.Sleep(2 * ftsProgressEvery) // the worker is idle again
		_, n := last()
		time.Sleep(2 * ftsProgressEvery)
		if _, after := last(); after != n {
			t.Fatalf("idle worker reported %d more times", after-n)
		}
		if err := commitSession(ctx, other, fmt.Sprintf("s%d", i)); err != nil {
			t.Fatal(err)
		}
		await(FTSProgress{Done: i + 1})
	}
}

// BenchmarkIdleWorkerTick is one wake of a worker with nothing to do.
func BenchmarkIdleWorkerTick(b *testing.B) {
	for _, n := range []int{1000, 10000} {
		for _, watched := range []bool{false, true} {
			b.Run(fmt.Sprintf("sessions=%d/watched=%t", n, watched), func(b *testing.B) {
				ctx := b.Context()
				db := openWatchTest(b, b.TempDir())
				res := provider.ScanResult{}
				for i := range n {
					ref := model.SessionRef{Agent: model.AgentClaude, ID: fmt.Sprintf("s%d", i)}
					res.Changed = append(res.Changed, model.SessionMeta{Ref: ref, Title: ref.ID})
				}
				if err := db.CommitScan(ctx, model.AgentClaude, res); err != nil {
					b.Fatal(err)
				}
				for _, q := range []string{"DELETE FROM fts_jobs", "UPDATE sessions SET fts_indexed_revision=fts_revision"} {
					if _, err := db.db.ExecContext(ctx, q); err != nil {
						b.Fatal(err)
					}
				}
				var watch *changeWatch
				if watched {
					watch = db.watchChanges(ctx)
					defer watch.close()
				}
				var queue ftsQueue
				if _, err := queue.refresh(ctx, db, watch); err != nil {
					b.Fatal(err)
				}
				b.ReportAllocs()
				for b.Loop() {
					if _, err := queue.refresh(ctx, db, watch); err != nil {
						b.Fatal(err)
					}
					// Without a watch the worker counts progress too, on
					// every other poll.
					if watched {
						if _, ok := watch.version(ctx); !ok {
							b.Fatal("no version")
						}
					} else if _, err := db.ftsProgress(ctx, false); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}
