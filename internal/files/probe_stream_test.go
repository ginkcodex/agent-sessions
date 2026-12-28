package files

import (
	"bytes"
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"
)

// A probe's revision is that of the bytes a read would return, whatever the
// size, and the batch's byte budget is spent as before.
func TestProbeStreamedRevisions(t *testing.T) {
	root := t.TempDir()
	rng := rand.NewChaCha8([32]byte{1})
	var paths []string
	want := map[string]string{}
	// Around the copy buffer, and up to the largest file a probe reads.
	for i, size := range []int{0, 1, 32<<10 - 1, 32 << 10, 32<<10 + 1, 1 << 20, MaxReadBytes, 1, 2 << 20} {
		data := make([]byte, size)
		_, _ = rng.Read(data)
		name := fmt.Sprintf("f%d", i)
		if err := os.WriteFile(filepath.Join(root, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
		paths, want[name] = append(paths, name), revisionOf(data)
	}
	got, err := Probe(context.Background(), root, paths)
	if err != nil {
		t.Fatal(err)
	}
	spent := 0
	for _, o := range got.Observations {
		info, err := os.Stat(filepath.Join(root, o.Path))
		if err != nil {
			t.Fatal(err)
		}
		if spent+int(info.Size()) > MaxProbeBytes {
			if o.State != "unknown" || o.Reason != "limit" {
				t.Fatalf("%s past the budget: %+v", o.Path, o)
			}
			continue
		}
		spent += int(info.Size())
		if o.State != "present" || o.Revision != want[o.Path] {
			t.Fatalf("%s: %+v, want %s", o.Path, o, want[o.Path])
		}
	}
	if last := got.Observations[len(got.Observations)-1]; last.Reason != "limit" {
		t.Fatalf("the budget was never used up: %+v", last)
	}
}

func BenchmarkProbe(b *testing.B) {
	root := b.TempDir()
	var paths []string
	for i := range 4 {
		name := fmt.Sprintf("f%d", i)
		if err := os.WriteFile(filepath.Join(root, name), bytes.Repeat([]byte("x"), 1<<20), 0o600); err != nil {
			b.Fatal(err)
		}
		paths = append(paths, name)
	}
	b.ReportAllocs()
	for b.Loop() {
		got, err := Probe(context.Background(), root, paths)
		if err != nil || got.Observations[3].State != "present" {
			b.Fatal(got, err)
		}
	}
}
