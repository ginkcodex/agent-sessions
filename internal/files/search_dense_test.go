package files

import (
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

// lineMatches must give what a search of the whole line gives, as far as it
// goes.
func TestLineMatchesIsAPrefixOfAllMatches(t *testing.T) {
	lines := []string{
		"", "a", "aaaaaaaaaa", "abababab", "bbbbbbbbbbaaa", "one two  three",
		"héllo wörld 😀😀 日本語", "xx" + strings.Repeat(" a", 20), "bad \xff\xfe utf8",
	}
	for _, expr := range []string{
		`a`, `a*`, `x*`, `a?b`, `^`, `^a`, `$`, `\b`, `\ba`, `\B`, `.`, `.*`, `(?i)É|é`, `😀`, `a|`, `|a`,
	} {
		re := regexp.MustCompile(expr)
		for _, s := range lines {
			all := re.FindAllStringIndex(s, -1)
			for want := 1; want <= len(all)+2; want++ {
				got := lineMatches(re, s, want)
				if len(got) > len(all) || !slices.EqualFunc(got, all[:len(got)], slices.Equal) {
					t.Fatalf("%q in %q, want %d: %v, all %v", expr, s, want, got, all)
				}
				marked := 0
				for _, at := range got {
					if at[0] != at[1] {
						marked++
					}
				}
				if marked < want && len(got) != len(all) {
					t.Fatalf("%q in %q, want %d: stopped at %d of %d matches", expr, s, want, len(got), len(all))
				}
			}
		}
	}
}

// The cap counts matches that mark something, across the lines of a file.
func TestSearchDenseLines(t *testing.T) {
	cases := []struct {
		name, text, pattern string
		matches, lastLine   int
		truncated           bool
	}{
		{"one line", strings.Repeat("a", MaxFileMatches+50), "a", MaxFileMatches, 1, true},
		{"exactly the cap", strings.Repeat("a", MaxFileMatches), "a", MaxFileMatches, 1, false},
		{"one over, next line", strings.Repeat("a", MaxFileMatches) + "\na", "a", MaxFileMatches, 1, true},
		{"empty matches first", strings.Repeat("-", 3*MaxFileMatches) + "a-a", "a*", 2, 1, false},
		{"empty matches between", strings.Repeat("a-", MaxFileMatches+1), "a*", MaxFileMatches, 1, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			if err := os.WriteFile(filepath.Join(root, "f.txt"), []byte(c.text), 0o600); err != nil {
				t.Fatal(err)
			}
			got, err := Search(context.Background(), root, SearchQuery{Pattern: c.pattern, Regex: true})
			if err != nil {
				t.Fatal(err)
			}
			if len(got.Files) != 1 {
				t.Fatalf("files %d", len(got.Files))
			}
			f := got.Files[0]
			if len(f.Matches) != c.matches || f.Truncated != c.truncated || f.Matches[len(f.Matches)-1].Line != c.lastLine {
				t.Fatalf("%d matches, last on line %d, truncated %t", len(f.Matches), f.Matches[len(f.Matches)-1].Line, f.Truncated)
			}
		})
	}
}

// A search only needs the paths of a folder outside Git, so it runs no status
// in the repositories below it.
func TestSearchSkipsNestedStatus(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	if err := os.MkdirAll(repo, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		"top.txt": "needle", "repo/in.txt": "needle", "repo/out.log": "needle", "repo/.gitignore": "*.log\n",
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	syncGit(t, repo, "init", "-q")
	asked := 0
	old := nestedStatusOf
	nestedStatusOf = func(context.Context, string) map[string]Status { asked++; return nil }
	t.Cleanup(func() { nestedStatusOf = old })

	got, err := Search(context.Background(), root, SearchQuery{Pattern: "needle"})
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, f := range got.Files {
		paths = append(paths, f.Path)
	}
	if want := []string{"repo/in.txt", "top.txt"}; !slices.Equal(paths, want) || got.Truncated {
		t.Fatalf("found %v (truncated %t), want %v", paths, got.Truncated, want)
	}
	if asked != 0 {
		t.Fatalf("status asked %d times", asked)
	}
}

// referenceMatch is the match as it was built before matchLine, reading the
// line from its start each time.
func referenceMatch(line int, s string, start, end int) SearchMatch {
	m := SearchMatch{Line: line, Start: utf16Len(s[:start])}
	m.End = m.Start + utf16Len(s[start:end])
	from := len(s) - len(strings.TrimLeftFunc(s, unicode.IsSpace))
	from = min(from, start)
	to := len(s)
	if utf8.RuneCountInString(s[from:]) > maxPreviewRunes {
		if lead := s[from:start]; utf8.RuneCountInString(lead) > previewLead {
			from = start - len(lastRunes(lead, previewLead))
		}
		to = from + len(firstRunes(s[from:], maxPreviewRunes))
		to = max(to, end)
	}
	m.Preview = s[from:to]
	m.PreviewStart = utf16Len(s[from:start])
	m.PreviewEnd = m.PreviewStart + utf16Len(s[start:end])
	return m
}

func TestMatchLineBuildsTheSameMatches(t *testing.T) {
	// Lengths around the preview window, leading white space of every kind,
	// wide and astral runes, and bytes that are not UTF-8.
	pieces := []string{"a", "b", " ", "\t", "\u00a0", "\u3000", "é", "日", "😀", "\xff", "\xe2\x82"}
	rng := rand.New(rand.NewPCG(1, 2))
	for _, expr := range []string{`a`, `a+`, `.`, `日|😀`, `\s+`, `.{1,300}`, `\bb`, `$|a`} {
		re := regexp.MustCompile(expr)
		for range 300 {
			var b strings.Builder
			for range rng.IntN(4) * rng.IntN(40) {
				b.WriteString(pieces[2+rng.IntN(4)])
			}
			kinds := 1 + rng.IntN(len(pieces))
			for range rng.IntN(600) {
				b.WriteString(pieces[rng.IntN(kinds)])
			}
			s := b.String()
			var pos matchLine
			for _, at := range re.FindAllStringIndex(s, -1) {
				if at[0] == at[1] {
					continue
				}
				got, want := pos.newMatch(3, s, at[0], at[1]), referenceMatch(3, s, at[0], at[1])
				if got != want {
					t.Fatalf("%q at %v in %q: %+v, want %+v", expr, at, s, got, want)
				}
			}
		}
	}
}

// Results must not hold on to the text of the files they were found in.
func TestSearchResultsDoNotKeepFiles(t *testing.T) {
	root := t.TempDir()
	const files, size = 16, 4 << 20
	text := "needle\n" + strings.Repeat("hay\n", size/4)
	for i := range files {
		if err := os.WriteFile(filepath.Join(root, fmt.Sprintf("f%02d.txt", i)), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	heap := func() int64 {
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		return int64(m.HeapAlloc)
	}
	before := heap()
	got, err := Search(context.Background(), root, SearchQuery{Pattern: "needle"})
	if err != nil || got.Matches != files {
		t.Fatal(got.Matches, err)
	}
	if held := heap() - before; held > size {
		t.Fatalf("%d matches hold %d bytes", got.Matches, held)
	}
	runtime.KeepAlive(got)
}

func BenchmarkSearchDenseLine(b *testing.B) {
	root := b.TempDir()
	if err := os.WriteFile(filepath.Join(root, "min.js"), []byte(strings.Repeat("a;", 1<<20)), 0o600); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		got, err := Search(context.Background(), root, SearchQuery{Pattern: "a"})
		if err != nil || got.Matches != MaxFileMatches {
			b.Fatal(got.Matches, err)
		}
	}
}
