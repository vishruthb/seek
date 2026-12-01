package context

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"unicode"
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

func TestInvariantNormalizeDepNameIdempotent(t *testing.T) {
	alphabet := []string{"a", "A", " ", "\"", "'", "\t", "É", "-"}
	visited := enumerateStrings(alphabet, 6, func(s string) bool {
		once := normalizeDepName(s)
		if twice := normalizeDepName(once); twice != once {
			t.Errorf("normalizeDepName(%q) = %q, but normalizeDepName(%q) = %q", s, once, once, twice)
			return false
		}
		if once != strings.TrimSpace(once) || strings.Trim(once, "\"'") != once {
			t.Errorf("normalizeDepName(%q) = %q keeps surrounding space or quotes", s, once)
			return false
		}
		return true
	})
	t.Logf("exhaustive: %d strings (<=6 symbols over %d)", visited, len(alphabet))
}

// The idempotence argument for normalizeDepName relies on unicode.ToLower
// being idempotent and never producing a space or quote from another rune.
func TestInvariantToLowerIdempotentAllRunes(t *testing.T) {
	isTrim := func(r rune) bool { return unicode.IsSpace(r) || r == '"' || r == '\'' }
	for r := rune(0); r <= unicode.MaxRune; r++ {
		lower := unicode.ToLower(r)
		if unicode.ToLower(lower) != lower {
			t.Fatalf("ToLower not idempotent at %U", r)
		}
		if isTrim(lower) != isTrim(r) {
			t.Fatalf("ToLower(%U) changes trim class", r)
		}
	}
	t.Logf("exhaustive: all %d code points", unicode.MaxRune+1)
}

func checkUniqueNonEmpty(values []string, limit int) (msg string) {
	defer func() {
		if r := recover(); r != nil {
			msg = fmt.Sprintf("panic: %v", r)
		}
	}()
	got := uniqueNonEmpty(values, limit)
	var want []string
	seen := map[string]bool{}
	for _, v := range values {
		v = normalizeDepName(v)
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		want = append(want, v)
	}
	if limit > 0 && len(want) > limit {
		want = want[:limit]
	}
	if len(got) != len(want) || (len(want) > 0 && !reflect.DeepEqual(got, want)) {
		return fmt.Sprintf("got %q, want %q", got, want)
	}
	return ""
}

func TestInvariantUniqueNonEmpty(t *testing.T) {
	pool := []string{"a", "A", " a", "", "b", "\"b\""}
	lists := 0
	var list []string
	var walk func(depth int) bool
	walk = func(depth int) bool {
		lists++
		for limit := -2; limit <= 5; limit++ {
			if msg := checkUniqueNonEmpty(list, limit); msg != "" {
				t.Errorf("uniqueNonEmpty(%q, %d): %s", list, limit, msg)
				return false
			}
		}
		if depth == 4 {
			return true
		}
		for _, v := range pool {
			list = append(list, v)
			ok := walk(depth + 1)
			list = list[:len(list)-1]
			if !ok {
				return false
			}
		}
		return true
	}
	walk(0)
	t.Logf("exhaustive: %d lists (<=4 values from %d) x limits -2..5", lists, len(pool))
}
