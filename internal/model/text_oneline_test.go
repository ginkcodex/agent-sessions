package model

import (
	"math/rand/v2"
	"strings"
	"testing"
	"unicode"
)

// runeOneLine is OneLine one rune at a time, as the reference.
func runeOneLine(s string) string {
	var b strings.Builder
	inSpace := false
	for _, r := range strings.TrimSpace(s) {
		if unicode.IsSpace(r) {
			if !inSpace {
				b.WriteByte(' ')
				inSpace = true
			}
		} else {
			b.WriteRune(r)
			inSpace = false
		}
	}
	return b.String()
}

func checkOneLine(t *testing.T, s string, n int) {
	t.Helper()
	want := runeOneLine(s)
	if got := OneLine(s); got != want {
		t.Fatalf("OneLine(%q) = %q, want %q", s, got, want)
	}
	if got, want := OneLineCapped(s, n), TruncateUTF8(want, n); got != want {
		t.Fatalf("OneLineCapped(%q, %d) = %q, want %q", s, n, got, want)
	}
}

func TestOneLineMatchesRuneByRune(t *testing.T) {
	// ASCII and Unicode spaces, controls that are not spaces, multi-byte
	// runes, and bytes that are not valid UTF-8 on their own.
	pieces := []string{
		"a", "bc", "defghijklmnop", "~", "\x7f", "\x00", "\x01", "\x1b",
		" ", "  ", "\t", "\n", "\r", "\v", "\f", "\u0085", "\u00a0", "\u2028", "\u3000",
		"é", "中", "🙂", "\ufffd", "\xff", "\x80", "\xc2", "\xe2\x80",
	}
	rng := rand.New(rand.NewPCG(1, 2))
	for range 20000 {
		var b strings.Builder
		for range rng.IntN(24) {
			b.WriteString(pieces[rng.IntN(len(pieces))])
		}
		s := b.String()
		checkOneLine(t, s, rng.IntN(len(s)+4)-1)
	}
}

func FuzzOneLine(f *testing.F) {
	f.Add("  one\t two \u00a0 three  ", 7)
	f.Add("x\xffy\xe2\x80 z", 3)
	f.Fuzz(checkOneLine)
}
