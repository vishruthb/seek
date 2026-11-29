package ui

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"
)

// enumerateStrings calls fn for every concatenation of at most maxLen symbols
// from alphabet in shortlex order and returns the number visited. It stops
// when fn returns false, so the first failure reported is a minimal one.
func enumerateStrings(alphabet []string, maxLen int, fn func(string) bool) int {
	visited := 0
	idx := make([]int, maxLen)
	var b strings.Builder
	for n := 0; n <= maxLen; n++ {
		digits := idx[:n]
		for i := range digits {
			digits[i] = 0
		}
		for {
			b.Reset()
			for _, d := range digits {
				b.WriteString(alphabet[d])
			}
			visited++
			if !fn(b.String()) {
				return visited
			}
			pos := n - 1
			for pos >= 0 {
				digits[pos]++
				if digits[pos] < len(alphabet) {
					break
				}
				digits[pos] = 0
				pos--
			}
			if pos < 0 {
				break
			}
		}
	}
	return visited
}

// widthAlphabet has no variation selectors: with U+FE0F the per-rune width sum
// in truncateWidth undercounts (see counterexamples_test.go).
var widthAlphabet = []string{"a", "é", "é", "日", "😀", "👨‍👩", "🇺🇸"}

func TestInvariantTruncateWidthFits(t *testing.T) {
	pairs := 0
	visited := enumerateStrings(widthAlphabet, 4, func(s string) bool {
		for w := 0; w <= 12; w++ {
			pairs++
			out := truncateWidth(s, w)
			if lipgloss.Width(out) > w || !utf8.ValidString(out) {
				t.Errorf("truncateWidth(%q, %d) = %q (width %d)", s, w, out, lipgloss.Width(out))
				return false
			}
			if lipgloss.Width(s) <= w && out != s {
				t.Errorf("truncateWidth(%q, %d) changed a string that fits", s, w)
				return false
			}
			for name, padded := range map[string]string{"PadRight": PadRight(s, w)} {
				if lipgloss.Width(padded) != w {
					t.Errorf("%s(%q, %d) has width %d", name, s, w, lipgloss.Width(padded))
					return false
				}
			}
		}
		return true
	})
	t.Logf("exhaustive: %d strings (<=4 symbols over %d) x widths 0..12 = %d pairs", visited, len(widthAlphabet), pairs)
}
