package claude

import (
	"bytes"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/ginkcode/agent-sessions/internal/provider"

	"github.com/tidwall/gjson"
)

var recordPaths = []string{
	"timestamp", "cwd", "gitBranch", "version", "type", "isCompactSummary", "isMeta", "isSidechain",
	"isApiErrorMessage", "customTitle", "aiTitle", "summary",
	"message.content", "message.stop_reason", "message.id", "message.usage", "message.model",
}

func checkRecordFields(t *testing.T, line string) {
	t.Helper()
	if !gjson.Valid(line) || !strings.HasPrefix(strings.TrimSpace(line), "{") {
		return // consume rejects the first, and Claude writes only objects
	}
	f := fieldsOf(line)
	got := []gjson.Result{
		f.timestamp, f.cwd, f.gitBranch, f.version, f.kind, f.isCompactSummary, f.isMeta, f.isSidechain,
		f.isAPIError, f.customTitle, f.aiTitle, f.summary,
		f.content, f.stopReason, f.id, f.usage, f.model,
	}
	for i, path := range recordPaths {
		want := gjson.Get(line, path)
		if got[i].Type != want.Type || got[i].Raw != want.Raw || got[i].Str != want.Str || got[i].Num != want.Num {
			t.Fatalf("%q of %q = %q, want %q", path, line, got[i].Raw, want.Raw)
		}
	}
}

// randomRecords are objects with repeated, missing, escaped and wrongly typed
// keys, at the root and in "message".
func randomRecords(n int) []string {
	rng := rand.New(rand.NewPCG(3, 4))
	keys := []string{
		"timestamp", "cwd", "gitBranch", "version", "type", "isCompactSummary", "isMeta", "isSidechain",
		"isApiErrorMessage", "customTitle", "aiTitle", "summary", "content", "stop_reason", "id",
		"usage", "model", "message", `ty\u0070e`, `mess\u0061ge`, "other",
	}
	scalars := []string{
		`"user"`, `"assistant"`, `"custom-title"`, `"ai-title"`, `"summary"`, `"surprise"`,
		`"2026-10-24T00:00:00Z"`, `"/tmp/a"`, `"main"`, `"end_turn"`, `"msg_1"`, `"claude-x"`,
		`"plain words"`, `"esc\"aped\n"`, `""`, `"{\"type\":\"user\"}"`, "true", "false", "null", "0", "12.5",
		`[{"type":"text","text":"hello"},{"type":"tool_use","id":"t1","name":"Read"}]`,
		`[{"type":"tool_result","tool_use_id":"t1","content":"ok"}]`,
		`[{"type":"image"}]`, `{"input_tokens":3,"output_tokens":4}`,
	}
	var object func(depth int) string
	object = func(depth int) string {
		var b strings.Builder
		b.WriteByte('{')
		for i := range rng.IntN(8) {
			if i > 0 {
				b.WriteString(" , ")
			}
			key := keys[rng.IntN(len(keys))]
			value := scalars[rng.IntN(len(scalars))]
			if depth < 2 && rng.IntN(3) == 0 {
				key, value = "message", object(depth+1)
			}
			b.WriteString(`"` + key + `": ` + value)
		}
		b.WriteByte('}')
		return b.String()
	}
	out := make([]string, n)
	for i := range out {
		out[i] = object(0)
	}
	return out
}

func TestRecordFieldsMatchGJSON(t *testing.T) {
	for _, line := range randomRecords(20000) {
		checkRecordFields(t, line)
	}
}

func FuzzRecordFields(f *testing.F) {
	for _, line := range randomRecords(20) {
		f.Add(line)
	}
	f.Fuzz(checkRecordFields)
}

// A checkpoint must not point into the line it was read from, which the
// reader reuses.
func TestConsumeKeepsNothingFromTheLine(t *testing.T) {
	var lines [][]byte
	err := filepath.WalkDir("testdata", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || filepath.Ext(path) != ".jsonl" {
			return err
		}
		data, err := os.ReadFile(path)
		lines = append(lines, bytes.Split(data, []byte("\n"))...)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range randomRecords(2000) {
		lines = append(lines, []byte(line))
	}
	var reused, kept checkpoint
	var reusedDiag, keptDiag provider.Diagnostics
	var buf []byte
	for i, line := range lines {
		kept.consume(bytes.Clone(line), &keptDiag)
		buf = append(buf[:0], line...)
		reused.consume(buf, &reusedDiag)
		for j := range buf {
			buf[j] = 'x'
		}
		if !reflect.DeepEqual(reused, kept) {
			t.Fatalf("after line %d (%q): %+v, want %+v", i, line, reused, kept)
		}
		// Start over now and then, so first-seen fields are set again.
		if i%7 == 6 {
			reused, kept = checkpoint{}, checkpoint{}
		}
	}
	if !reflect.DeepEqual(reusedDiag, keptDiag) {
		t.Fatalf("diagnostics %+v, want %+v", reusedDiag, keptDiag)
	}
}
