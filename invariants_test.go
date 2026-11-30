package main

import (
	"bytes"
	"fmt"
	"math/rand"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

// enumerateStrings calls fn for every concatenation of at most maxLen symbols
// from alphabet, shortest first and then in alphabet order (shortlex), so the
// first input that fails a check is a minimal one. It stops when fn returns
// false and returns the number of strings visited.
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

// forbiddenControl reports the first C0 control, DEL or C1 control rune in s.
// \n and \t are allowed when allowNewlineTab is set.
func forbiddenControl(s string, allowNewlineTab bool) (rune, bool) {
	for _, r := range s {
		if allowNewlineTab && (r == '\n' || r == '\t') {
			continue
		}
		if r < 0x20 || (r >= 0x7f && r <= 0x9f) {
			return r, true
		}
	}
	return 0, false
}

// ---------------------------------------------------------------------------
// extract.go: byte truncation helpers

var byteHelperAlphabet = []string{"a", "é", "日", "😀", "\xff", "\x80", "\x1b"}

// isHeadPlusTail reports whether out == s[:i] + s[len(s)-k:] for some
// i <= maxHead and k <= maxTail.
func isHeadPlusTail(s, out string, maxHead, maxTail int) bool {
	for i := 0; i <= maxHead && i <= len(out); i++ {
		k := len(out) - i
		if k > maxTail || k > len(s) {
			continue
		}
		if out[:i] == s[:i] && out[i:] == s[len(s)-k:] {
			return true
		}
	}
	return false
}

func checkByteHelpers(s string, limit int) string {
	valid := utf8.ValidString(s)
	outputs := []struct {
		name string
		out  string
	}{
		{"truncateMiddleBytes", truncateMiddleBytes(s, limit)},
		{"truncateEndBytes", truncateEndBytes(s, limit)},
		{"safeBytePrefix", safeBytePrefix(s, limit)},
		{"safeByteSuffix", safeByteSuffix(s, limit)},
	}
	for _, o := range outputs {
		if len(o.out) > limit {
			return fmt.Sprintf("%s: len %d > limit", o.name, len(o.out))
		}
		if valid && !utf8.ValidString(o.out) {
			return fmt.Sprintf("%s: invalid UTF-8 output %q", o.name, o.out)
		}
		if len(s) <= limit && o.out != s {
			return fmt.Sprintf("%s: input within limit was changed to %q", o.name, o.out)
		}
	}
	mid, end, pre, suf := outputs[0].out, outputs[1].out, outputs[2].out, outputs[3].out
	if !strings.HasPrefix(s, end) || !strings.HasPrefix(s, pre) {
		return "prefix helper output is not a prefix"
	}
	if !strings.HasSuffix(s, suf) {
		return "suffix helper output is not a suffix"
	}
	if len(s) > limit {
		if limit == 1 && !strings.HasPrefix(s, mid) {
			return fmt.Sprintf("truncateMiddleBytes: limit 1 output %q is not a prefix", mid)
		}
		if limit >= 2 && !isHeadPlusTail(s, mid, limit/2, limit-limit/2) {
			return fmt.Sprintf("truncateMiddleBytes: %q is not head(<=%d) + tail(<=%d)", mid, limit/2, limit-limit/2)
		}
		if valid && limit-len(pre) >= utf8.UTFMax {
			return fmt.Sprintf("safeBytePrefix dropped %d bytes, more than a partial rune", limit-len(pre))
		}
		if valid && limit-len(suf) >= utf8.UTFMax {
			return fmt.Sprintf("safeByteSuffix dropped %d bytes, more than a partial rune", limit-len(suf))
		}
	}
	if truncateMiddleBytes(mid, limit) != mid || truncateEndBytes(end, limit) != end ||
		safeBytePrefix(pre, limit) != pre || safeByteSuffix(suf, limit) != suf {
		return "not idempotent"
	}
	return ""
}

func TestInvariantByteTruncationHelpers(t *testing.T) {
	pairs := 0
	visited := enumerateStrings(byteHelperAlphabet, 6, func(s string) bool {
		for limit := 1; limit <= len(s)+1; limit++ {
			pairs++
			if msg := checkByteHelpers(s, limit); msg != "" {
				t.Errorf("s=%q limit=%d: %s", s, limit, msg)
				return false
			}
		}
		return true
	})
	t.Logf("exhaustive: %d strings (<=6 symbols over %d), %d (string, limit) pairs", visited, len(byteHelperAlphabet), pairs)
}

func TestInvariantTruncateMiddleBytesLimitOneRegression(t *testing.T) {
	if got := truncateMiddleBytes("é", 1); !utf8.ValidString(got) {
		t.Fatalf("truncateMiddleBytes(%q, 1) = %q, want valid UTF-8", "é", got)
	}
}

func FuzzByteTruncationHelpers(f *testing.F) {
	f.Add("é", 1)
	f.Add("a日b😀c", 4)
	f.Add("\xff\x80\x80", 2)
	f.Add(strings.Repeat("日", 40), 17)
	f.Fuzz(func(t *testing.T, s string, limit int) {
		if limit < 1 || limit > 4*len(s)+4 {
			limit = 1 + int(uint(limit)%uint(len(s)+2))
		}
		if msg := checkByteHelpers(s, limit); msg != "" {
			t.Fatalf("s=%q limit=%d: %s", s, limit, msg)
		}
	})
}

// ---------------------------------------------------------------------------
// extract.go: normalizeSearchText

var searchTextSpecial = regexp.MustCompile("[:()\\[\\],;\"'`\t\n\r\f]|  ")

func checkNormalizeSearchText(s string) string {
	once := normalizeSearchText(s)
	if twice := normalizeSearchText(once); twice != once {
		return fmt.Sprintf("not idempotent: %q -> %q", once, twice)
	}
	if loc := searchTextSpecial.FindStringIndex(once); loc != nil {
		return fmt.Sprintf("output %q still has %q", once, once[loc[0]:loc[1]])
	}
	if once != strings.TrimSpace(once) {
		return fmt.Sprintf("output %q has surrounding space", once)
	}
	return ""
}

func TestInvariantNormalizeSearchTextIdempotent(t *testing.T) {
	alphabet := []string{"a", ":", "`", "\"", "'", " ", "\t", " ", "日", ","}
	visited := enumerateStrings(alphabet, 5, func(s string) bool {
		if msg := checkNormalizeSearchText(s); msg != "" {
			t.Errorf("s=%q: %s", s, msg)
			return false
		}
		return true
	})
	t.Logf("exhaustive: %d strings (<=5 symbols over %d)", visited, len(alphabet))
}

func FuzzNormalizeSearchText(f *testing.F) {
	f.Add("`a` : (b) [c] \"d\" 'e', f;  g")
	f.Add("   x\t")
	f.Fuzz(func(t *testing.T, s string) {
		if msg := checkNormalizeSearchText(s); msg != "" {
			t.Fatalf("s=%q: %s", s, msg)
		}
	})
}

// ---------------------------------------------------------------------------
// safety.go

func checkSanitizeTerminalText(s string) string {
	out := sanitizeTerminalText(s)
	if !utf8.ValidString(out) {
		return fmt.Sprintf("invalid UTF-8 output %q", out)
	}
	if r, bad := forbiddenControl(out, true); bad {
		return fmt.Sprintf("output %q contains control %U", out, r)
	}
	if again := sanitizeTerminalText(out); again != out {
		return fmt.Sprintf("not idempotent: %q -> %q", out, again)
	}
	inline := sanitizeInlineText(s)
	for _, r := range inline {
		if unicode.IsSpace(r) && r != ' ' {
			return fmt.Sprintf("inline output %q contains space rune %U", inline, r)
		}
	}
	if strings.Contains(inline, "  ") || inline != strings.TrimSpace(inline) {
		return fmt.Sprintf("inline output %q has runs of spaces or surrounding space", inline)
	}
	if again := sanitizeInlineText(inline); again != inline {
		return fmt.Sprintf("inline not idempotent: %q -> %q", inline, again)
	}
	u := sanitizeURLText(s)
	if r, bad := forbiddenControl(u, false); bad {
		return fmt.Sprintf("URL text %q contains control %U", u, r)
	}
	if again := sanitizeURLText(u); again != u {
		return fmt.Sprintf("URL text not idempotent: %q -> %q", u, again)
	}
	return ""
}

func TestInvariantSanitizeTerminalText(t *testing.T) {
	alphabet := []string{"x", "\x1b", "[", "]", "\x07", "\\", "\r", "\n", "\u009b", "\xff", " "}
	visited := enumerateStrings(alphabet, 5, func(s string) bool {
		if msg := checkSanitizeTerminalText(s); msg != "" {
			t.Errorf("s=%q: %s", s, msg)
			return false
		}
		return true
	})
	t.Logf("exhaustive: %d strings (<=5 symbols over %d)", visited, len(alphabet))
}

func FuzzSanitizeTerminalText(f *testing.F) {
	f.Add("\x1b[31mred\x1b[0m \x1b]8;;http://x\x07link\x1b]8;;\x1b\\ \r\n\u009b2J\x00\x7f")
	f.Add("\xff\xfe\xc2\x9b\x1b")
	f.Fuzz(func(t *testing.T, s string) {
		if msg := checkSanitizeTerminalText(s); msg != "" {
			t.Fatalf("s=%q: %s", s, msg)
		}
	})
}

func checkValidateExternalURL(raw string) string {
	out, err := validateExternalURL(raw)
	if err != nil {
		if out != "" {
			return fmt.Sprintf("error %v with non-empty result %q", err, out)
		}
		return ""
	}
	parsed, perr := url.Parse(out)
	if perr != nil {
		return fmt.Sprintf("result %q does not parse: %v", out, perr)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return fmt.Sprintf("result %q has scheme %q", out, parsed.Scheme)
	}
	if !parsed.IsAbs() || parsed.Host == "" {
		return fmt.Sprintf("result %q is not absolute with a host", out)
	}
	if parsed.User != nil {
		return fmt.Sprintf("result %q has userinfo", out)
	}
	if r, bad := forbiddenControl(out, false); bad {
		return fmt.Sprintf("result %q contains control %U", out, r)
	}
	again, err := validateExternalURL(out)
	if err != nil || again != out {
		return fmt.Sprintf("not a fixpoint: %q -> %q, %v", out, again, err)
	}
	return ""
}

func TestInvariantValidateExternalURL(t *testing.T) {
	prefixes := []string{"http://", "HTTPS://", "ftp://", "http:", "javascript:"}
	alphabet := []string{"a", "@", ":", "/", "%", "#", "?", "[", "]", " ", "\x1b", "\\"}
	total, accepted := 0, 0
	for _, prefix := range prefixes {
		visited := enumerateStrings(alphabet, 4, func(body string) bool {
			raw := prefix + body
			if msg := checkValidateExternalURL(raw); msg != "" {
				t.Errorf("raw=%q: %s", raw, msg)
				return false
			}
			if _, err := validateExternalURL(raw); err == nil {
				accepted++
			}
			return true
		})
		total += visited
	}
	if got, err := validateExternalURL("http://a? #"); err != nil || got != "http://a?" {
		t.Errorf("regression: validateExternalURL(%q) = %q, %v", "http://a? #", got, err)
	}
	t.Logf("exhaustive: %d URLs (%d prefixes x bodies of <=4 symbols over %d), %d accepted", total, len(prefixes), len(alphabet), accepted)
}

func FuzzValidateExternalURL(f *testing.F) {
	for _, seed := range []string{
		"https://example.com/docs?q=seek", "HTTP://EXAMPLE.com", "https://user:pass@example.com",
		"https://@example.com", "http://[::1]:80/a b", "https://a/%zz", "https://a#", "https://a?",
		"javascript://x", " https://a/‮ ", "https:////a", "http://%41/", "http://a?b c#d e",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		if msg := checkValidateExternalURL(raw); msg != "" {
			t.Fatalf("raw=%q: %s", raw, msg)
		}
	})
}

// ---------------------------------------------------------------------------
// extract.go: ExtractError

func checkExtractError(raw string) string {
	query, errorContext, full := ExtractError(raw)
	if len(full) > pipeInputByteLimit {
		return fmt.Sprintf("fullOutput len %d", len(full))
	}
	if len(errorContext) > errorContextByteLimit {
		return fmt.Sprintf("errorContext len %d", len(errorContext))
	}
	if len(query) > searchQueryByteLimit {
		return fmt.Sprintf("searchQuery len %d", len(query))
	}
	for _, field := range []struct {
		name     string
		value    string
		multline bool
	}{{"fullOutput", full, true}, {"errorContext", errorContext, true}, {"searchQuery", query, false}} {
		if !utf8.ValidString(field.value) {
			return fmt.Sprintf("%s is invalid UTF-8: %q", field.name, field.value)
		}
		if r, bad := forbiddenControl(field.value, field.multline); bad {
			return fmt.Sprintf("%s contains control %U: %q", field.name, r, field.value)
		}
	}
	if _, _, again := ExtractError(full); again != full {
		return "fullOutput is not a fixpoint of ExtractError"
	}
	return ""
}

func TestInvariantExtractErrorBounds(t *testing.T) {
	alphabet := []string{"x", "\x1b", "[", "\x07", "\r", "\n", "\u009b", "\xff", "\x00", "error: "}
	visited := enumerateStrings(alphabet, 4, func(s string) bool {
		if msg := checkExtractError(s); msg != "" {
			t.Errorf("raw=%q: %s", s, msg)
			return false
		}
		return true
	})
	large := []string{
		strings.Repeat("a", 8191) + "é" + strings.Repeat("b", 9000),
		strings.Repeat("a", 8190) + "😀" + strings.Repeat("b", 9000) + "日" + strings.Repeat("c", 8190),
		strings.Repeat("a", 8190) + "\x1b[31m" + strings.Repeat("b", 9000),
		"error: " + strings.Repeat("日", 3000),
		"panic: " + strings.Repeat("😀", 100),
		"./main.go:1:2: " + strings.Repeat("é", 200),
		"Traceback (most recent call last):\n" + strings.Repeat("  File \"x.py\", line 1\n", 900) + "ValueError: " + strings.Repeat("日", 50),
		strings.Repeat("\xff\u009b\x1b]0;title\x07 E failure\r\n", 2000),
		strings.Repeat("normal 日本 line\n", 5000),
	}
	for _, raw := range large {
		if msg := checkExtractError(raw); msg != "" {
			t.Errorf("large input (len %d): %s", len(raw), msg)
		}
	}
	t.Logf("exhaustive: %d strings (<=4 symbols over %d) plus %d large inputs", visited, len(alphabet), len(large))
}

func FuzzExtractError(f *testing.F) {
	f.Add("./main.go:42:15: cannot use x (variable of type string) as int value\n")
	f.Add("Traceback (most recent call last):\n  File \"a.py\"\nValueError: bad\n")
	f.Add("\x1b[31merror[E0308]\x1b[0m: mismatched\n\xff\u009b")
	f.Add("Exception in thread \"main\" java.lang.NullPointerException\n")
	f.Fuzz(func(t *testing.T, raw string) {
		if msg := checkExtractError(raw); msg != "" {
			t.Fatalf("raw=%q: %s", raw, msg)
		}
	})
}

// ---------------------------------------------------------------------------
// pipe.go: middleTruncatingBuffer

func bufferString(stream []byte, chunkSizes func() int) string {
	var buf middleTruncatingBuffer
	for rest := stream; len(rest) > 0; {
		n := chunkSizes()
		if n <= 0 || n > len(rest) {
			n = len(rest)
		}
		if written, err := buf.Write(rest[:n]); err != nil || written != n {
			panic("short write")
		}
		rest = rest[n:]
	}
	return buf.String()
}

func checkBufferResult(stream []byte, got string) string {
	if len(got) > pipeInputByteLimit {
		return fmt.Sprintf("len %d > %d", len(got), pipeInputByteLimit)
	}
	if len(stream) <= pipeInputByteLimit && got != string(stream) {
		return "stream within limit was changed"
	}
	if utf8.Valid(stream) {
		if !utf8.ValidString(got) {
			return "valid stream produced invalid UTF-8 at the seam"
		}
		if want := truncateMiddleBytes(string(stream), pipeInputByteLimit); got != want {
			return fmt.Sprintf("differs from truncateMiddleBytes(stream): len %d vs %d", len(got), len(want))
		}
	}
	return ""
}

func seamStreams() [][]byte {
	var streams [][]byte
	for _, r := range []string{"é", "日", "😀"} {
		for headShift := 0; headShift < 5; headShift++ {
			for tailShift := 0; tailShift < 5; tailShift++ {
				for _, extra := range []int{0, 1, 5, 3000} {
					s := strings.Repeat("a", pipeInputHalfLimit-headShift) + r +
						strings.Repeat("b", extra) + r + strings.Repeat("c", pipeInputHalfLimit-tailShift)
					streams = append(streams, []byte(s))
				}
			}
		}
	}
	return streams
}

func TestInvariantMiddleTruncatingBufferChunking(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	streams := seamStreams()
	for _, size := range []int{0, 1, 8191, 8192, 8193, 16383, 16384, 16385, 20000} {
		valid := bytes.Repeat([]byte("x"), size)
		streams = append(streams, valid)
		random := make([]byte, size)
		rng.Read(random)
		streams = append(streams, random)
	}

	checks := 0
	for i, stream := range streams {
		whole := bufferString(stream, func() int { return 0 })
		if msg := checkBufferResult(stream, whole); msg != "" {
			t.Fatalf("stream %d (len %d), single write: %s", i, len(stream), msg)
		}
		checks++
		for trial := 0; trial < 5; trial++ {
			got := bufferString(stream, func() int { return 1 + rng.Intn(4096) })
			if got != whole {
				t.Fatalf("stream %d: random chunking changed the result", i)
			}
			checks++
		}
		// every two-chunk split within 16 bytes of either seam
		for _, seam := range []int{pipeInputHalfLimit, len(stream) - pipeInputHalfLimit} {
			for cut := seam - 16; cut <= seam+16; cut++ {
				if cut < 0 || cut > len(stream) {
					continue
				}
				first := true
				got := bufferString(stream, func() int {
					if first {
						first = false
						if cut == 0 {
							return len(stream)
						}
						return cut
					}
					return 0
				})
				if got != whole {
					t.Fatalf("stream %d: split at %d changed the result", i, cut)
				}
				checks++
			}
		}
	}

	// every two-chunk split of one stream, and byte-at-a-time for one stream per rune width
	full := seamStreams()[1*100+1*20+0*4+3] // rune 日, headShift 1, tailShift 0, extra 3000
	want := bufferString(full, func() int { return 0 })
	for cut := 1; cut < len(full); cut++ {
		var buf middleTruncatingBuffer
		_, _ = buf.Write(full[:cut])
		_, _ = buf.Write(full[cut:])
		if buf.String() != want {
			t.Fatalf("split at %d changed the result", cut)
		}
		checks++
	}
	for _, idx := range []int{1*5*4 + 0, 100 + 1*5*4 + 2*4, 200 + 3*5*4 + 4*4 + 1} {
		stream := seamStreams()[idx]
		if bufferString(stream, func() int { return 1 }) != bufferString(stream, func() int { return 0 }) {
			t.Fatalf("stream %d: byte-at-a-time differs from single write", idx)
		}
		checks++
	}
	t.Logf("%d streams, %d chunkings checked", len(streams), checks)
}

func TestInvariantMiddleTruncatingBufferSeamRegression(t *testing.T) {
	head := strings.Repeat("a", pipeInputHalfLimit-1) + "é" + strings.Repeat("b", pipeInputHalfLimit)
	tail := strings.Repeat("a", pipeInputHalfLimit) + "xé" + strings.Repeat("b", pipeInputHalfLimit-1)
	for name, stream := range map[string]string{"head seam": head, "tail seam": tail} {
		got, err := readPipedInput(strings.NewReader(stream))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !utf8.ValidString(got) {
			t.Fatalf("%s: readPipedInput split a rune: ...%q|%q...", name, got[pipeInputHalfLimit-2:pipeInputHalfLimit], got[pipeInputHalfLimit:pipeInputHalfLimit+2])
		}
	}
}

func FuzzMiddleTruncatingBuffer(f *testing.F) {
	f.Add("é", "日", uint8(1), uint16(10), uint16(7))
	f.Add("\xff\x80", "😀", uint8(3), uint16(0), uint16(1))
	f.Fuzz(func(t *testing.T, s1, s2 string, shift uint8, gap uint16, chunk uint16) {
		stream := []byte(strings.Repeat("a", pipeInputHalfLimit-int(shift%16)) + s1 +
			strings.Repeat("b", int(gap)%(pipeInputHalfLimit+64)) + s2)
		whole := bufferString(stream, func() int { return 0 })
		if msg := checkBufferResult(stream, whole); msg != "" {
			t.Fatalf("%s", msg)
		}
		size := 1 + int(chunk)%5000
		if got := bufferString(stream, func() int { return size }); got != whole {
			t.Fatalf("chunk size %d changed the result", size)
		}
	})
}

// ---------------------------------------------------------------------------
// attachments.go

func TestInvariantResolveAttachmentPathStaysInsideBase(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	base := filepath.Join(root, "base")
	outside := filepath.Join(root, "outside")
	for _, dir := range []string{filepath.Join(base, "sub"), outside} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range []string{
		filepath.Join(base, "file.txt"), filepath.Join(base, "sub", "inner.txt"),
		filepath.Join(base, "..foo.txt"), filepath.Join(outside, "secret.txt"),
	} {
		if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	links := map[string]string{
		filepath.Join(base, "link_out"):     "../outside",
		filepath.Join(base, "link_out_abs"): filepath.Join(outside, "secret.txt"),
		filepath.Join(base, "link_in"):      "sub",
		filepath.Join(base, "link_base"):    ".",
		filepath.Join(base, "link_parent"):  "..",
		filepath.Join(base, "loop_a"):       "loop_b",
		filepath.Join(base, "loop_b"):       "loop_a",
		filepath.Join(base, "dangling"):     "missing",
		filepath.Join(root, "baselink"):     "base",
	}
	for link, target := range links {
		if err := os.Symlink(target, link); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
	}
	baseLink := filepath.Join(root, "baselink")
	if resolved, err := attachmentBaseDir(baseLink); err != nil || resolved != base {
		t.Fatalf("attachmentBaseDir(%q) = %q, %v; want %q", baseLink, resolved, err, base)
	}

	tokens := []string{"..", ".", "file.txt", "sub", "link_out", "link_out_abs", "link_in",
		"link_base", "link_parent", "loop_a", "..foo.txt", "dangling"}
	tokenSyms := make([]string, len(tokens))
	for i, tok := range tokens {
		tokenSyms[i] = tok + "/"
	}

	inside := func(path string) bool {
		return path == base || strings.HasPrefix(path, base+string(filepath.Separator))
	}
	var calls, accepted, unresolvedAccepted int
	check := func(baseDir, raw string) bool {
		calls++
		full, display, err := resolveAttachmentPath(baseDir, raw)
		cleaned := filepath.Clean(strings.TrimSpace(raw))
		target := cleaned
		if !filepath.IsAbs(target) {
			target = filepath.Join(base, target)
		}
		realTarget, evalErr := filepath.EvalSymlinks(target)
		wantOK := baseDir == base && cleaned != "." && evalErr == nil && inside(realTarget)
		if err != nil {
			if wantOK {
				t.Errorf("base=%q raw=%q rejected (%v) but resolves inside to %q", baseDir, raw, err, realTarget)
				return false
			}
			return true
		}
		if baseDir == base {
			accepted++
		} else {
			unresolvedAccepted++
		}
		canonical, cerr := filepath.EvalSymlinks(full)
		if cerr != nil || canonical != full {
			t.Errorf("raw=%q: returned path %q is not canonical (%q, %v)", raw, full, canonical, cerr)
			return false
		}
		if !inside(full) {
			t.Errorf("base=%q raw=%q: returned %q outside %q", baseDir, raw, full, base)
			return false
		}
		rel, _ := filepath.Rel(base, full)
		if display != filepath.ToSlash(rel) {
			t.Errorf("raw=%q: display %q, want %q", raw, display, filepath.ToSlash(rel))
			return false
		}
		if !wantOK {
			t.Errorf("base=%q raw=%q accepted as %q but the oracle rejects it", baseDir, raw, full)
			return false
		}
		return true
	}

	trim := func(s string) string { return strings.TrimSuffix(s, "/") }
	enumerateStrings(tokenSyms, 4, func(s string) bool {
		return s == "" || check(base, trim(s))
	})
	enumerateStrings(tokenSyms, 3, func(s string) bool {
		return s == "" || check(baseLink, trim(s))
	})
	for _, prefix := range []string{root + "/", base + "/", baseLink + "/", "/"} {
		enumerateStrings(tokenSyms, 3, func(s string) bool {
			return check(base, prefix+trim(s))
		})
	}
	if unresolvedAccepted != 0 {
		t.Errorf("unresolved symlinked baseDir accepted %d paths", unresolvedAccepted)
	}
	t.Logf("exhaustive over token grammar on one fixture: %d calls, %d accepted with resolved base, %d with unresolved symlinked base", calls, accepted, unresolvedAccepted)
}

func checkAttachmentCompletion(t *testing.T, value string, cursor int, suggestions []string) bool {
	t.Helper()
	runes := []rune(value)
	c, ok := activeAttachmentCompletion(value, cursor)
	if !ok {
		return true
	}
	cur := max(0, min(cursor, len(runes)))
	fail := func(format string, args ...any) bool {
		t.Errorf("value=%q cursor=%d completion=%+v: %s", value, cursor, c, fmt.Sprintf(format, args...))
		return false
	}
	if c.Start < 0 || c.Start+2 > cur || cur > c.End || c.End > len(runes) {
		return fail("bounds violated")
	}
	if runes[c.Start] != '@' || runes[c.Start+1] != '[' {
		return fail("start is not an @[ opener")
	}
	if c.Prefix != string(runes[c.Start+2:cur]) || strings.ContainsRune(c.Prefix, ']') {
		return fail("bad prefix")
	}
	if c.End != cur && runes[c.End-1] != ']' {
		return fail("end is neither the cursor nor after a ]")
	}
	// Text after the cursor that starts another token must not be consumed.
	for idx := cur; idx+1 < c.End; idx++ {
		if runes[idx] == '@' && runes[idx+1] == '[' {
			return fail("replaced range [%d,%d) also covers the @[ opener at %d", c.Start, c.End, idx)
		}
	}
	for _, suggestion := range suggestions {
		next, nextCursor := insertAttachmentValue(value, c, suggestion)
		nr := []rune(next)
		token := "@[" + strings.TrimSpace(suggestion) + "]"
		if nextCursor < 0 || nextCursor > len(nr) {
			return fail("cursor %d outside [0,%d]", nextCursor, len(nr))
		}
		if string(nr[:c.Start]) != string(runes[:c.Start]) {
			return fail("text before Start changed: %q", next)
		}
		suffix := string(runes[c.End:])
		if !strings.HasSuffix(next, suffix) {
			return fail("text after End changed: %q", next)
		}
		inserted := string(nr[c.Start:nextCursor])
		if inserted != token && inserted != token+" " {
			return fail("inserted %q, want %q", inserted, token)
		}
		if string(nr[c.Start:len(nr)-len([]rune(suffix))]) != inserted {
			return fail("cursor is not at the end of the inserted token: %q", next)
		}
	}
	return true
}

func TestInvariantAttachmentCompletionInsert(t *testing.T) {
	alphabet := []string{"@", "[", "]", "a", "日", "😀"}
	suggestions := []string{"x.go", " 日本/😀.go "}
	calls := 0
	visited := enumerateStrings(alphabet, 6, func(s string) bool {
		n := utf8.RuneCountInString(s)
		for cursor := -1; cursor <= n+1; cursor++ {
			calls++
			if !checkAttachmentCompletion(t, s, cursor, suggestions) {
				return false
			}
		}
		return true
	})
	t.Logf("exhaustive: %d strings (<=6 symbols over %d), %d (string, cursor) pairs, %d suggestions each", visited, len(alphabet), calls, len(suggestions))
}

func TestInvariantAttachmentCompletionKeepsLaterToken(t *testing.T) {
	value := "@[ma explain @[b.go]"
	c, ok := activeAttachmentCompletion(value, 4)
	if !ok {
		t.Fatalf("expected an active completion")
	}
	next, _ := insertAttachmentValue(value, c, "main.go")
	if next != "@[main.go] explain @[b.go]" {
		t.Fatalf("insert removed text after the cursor: %q", next)
	}
}

func FuzzAttachmentCompletion(f *testing.F) {
	f.Add("review @[ma", 11, "main.go")
	f.Add("@[日本 @[b]", 3, "c.go")
	f.Add("@[@[]", 2, "x")
	f.Fuzz(func(t *testing.T, value string, cursor int, suggestion string) {
		if !utf8.ValidString(value) || !utf8.ValidString(suggestion) {
			return
		}
		checkAttachmentCompletion(t, value, cursor, []string{suggestion})
	})
}

func TestInvariantLoadAttachedFileTruncatesOnRuneBoundary(t *testing.T) {
	dir := t.TempDir()
	for _, r := range []string{"é", "日", "😀"} {
		for shift := 0; shift < len(r); shift++ {
			content := strings.Repeat("a", attachmentPerFileLimit-shift) + r + "tail"
			path := filepath.Join(dir, fmt.Sprintf("f%d%d.txt", len(r), shift))
			if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
			total := 0
			file, err := loadAttachedFile(path, filepath.Base(path), &total)
			if err != nil {
				t.Errorf("rune %q, cut %d bytes into it: %v", r, shift, err)
				continue
			}
			if !file.Truncated || !utf8.ValidString(file.Content) || len(file.Content) > attachmentPerFileLimit ||
				!strings.HasPrefix(content, file.Content) || attachmentPerFileLimit-len(file.Content) >= len(r) {
				t.Errorf("rune %q shift %d: bad truncation (len %d, truncated %v)", r, shift, len(file.Content), file.Truncated)
			}
		}
	}
	// Large binary data made of continuation bytes must still be rejected.
	path := filepath.Join(dir, "binary.bin")
	if err := os.WriteFile(path, bytes.Repeat([]byte{0x80}, attachmentPerFileLimit+10), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := loadAttachedFile(path, "binary.bin", nil); err == nil {
		t.Errorf("continuation-byte file accepted as text")
	}
}

func TestInvariantAttachmentTotalBytesBounded(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < 6; i++ {
		size := attachmentPerFileLimit
		if i%2 == 1 {
			size += 5000 // truncated to the per-file limit
		}
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("f%d.txt", i)), bytes.Repeat([]byte("a"), size), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("f0.txt", filepath.Join(dir, "alias.txt")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	query := "@[f0.txt] @[./f0.txt] @[sub/../f0.txt] @[alias.txt] @[f1.txt] @[f2.txt] @[f3.txt]"
	_, files, err := prepareAttachedFiles(query, dir)
	if err != nil {
		t.Fatalf("four distinct files at the per-file limit should fit: %v", err)
	}
	sum := 0
	for _, file := range files {
		sum += len(file.Content)
	}
	if len(files) != 4 || sum > attachmentTotalByteLimit {
		t.Fatalf("got %d files totalling %d bytes", len(files), sum)
	}
	if _, _, err := prepareAttachedFiles(query+" @[f4.txt]", dir); err == nil || !strings.Contains(err.Error(), "exceed") {
		t.Fatalf("fifth file should exceed the total limit, got %v", err)
	}
}

// ---------------------------------------------------------------------------
// update.go

func TestInvariantNewerReleaseAvailableStrictWeakOrder(t *testing.T) {
	type key struct{ major, minor, patch int }
	var all []string
	keys := map[string]key{}
	for major := 0; major <= 3; major++ {
		for minor := 0; minor <= 3; minor++ {
			for patch := 0; patch <= 3; patch++ {
				for _, prefix := range []string{"", "v"} {
					for _, suffix := range []string{"", "-rc1", "+build.7"} {
						v := fmt.Sprintf("%s%d.%d.%d%s", prefix, major, minor, patch, suffix)
						all = append(all, v)
						keys[v] = key{major, minor, patch}
					}
				}
			}
		}
	}
	keys[" v1.2.3 "] = key{1, 2, 3}
	all = append(all, " v1.2.3 ")
	all = append(all, "", "dev", "latest", "v1.2", "1.2.x", "99999999999999999999.0.0")

	n := len(all)
	less := make([]bool, n*n) // less[i*n+j]: newerReleaseAvailable(all[i], all[j])
	for i := range all {
		for j := range all {
			got := newerReleaseAvailable(all[i], all[j])
			less[i*n+j] = got
			ki, iok := keys[all[i]]
			kj, jok := keys[all[j]]
			var want bool
			switch {
			case !jok:
				want = false
			case !iok:
				want = true
			default:
				want = kj.major > ki.major ||
					(kj.major == ki.major && (kj.minor > ki.minor || (kj.minor == ki.minor && kj.patch > ki.patch)))
			}
			if got != want {
				t.Fatalf("newerReleaseAvailable(%q, %q) = %v, oracle %v", all[i], all[j], got, want)
			}
		}
	}
	for i := 0; i < n; i++ {
		if less[i*n+i] {
			t.Fatalf("not irreflexive at %q", all[i])
		}
		for j := 0; j < n; j++ {
			lij, lji := less[i*n+j], less[j*n+i]
			if lij && lji {
				t.Fatalf("not asymmetric: %q, %q", all[i], all[j])
			}
			for k := 0; k < n; k++ {
				ljk, lkj := less[j*n+k], less[k*n+j]
				if lij && ljk && !less[i*n+k] {
					t.Fatalf("not transitive: %q < %q < %q", all[i], all[j], all[k])
				}
				if !lij && !lji && !ljk && !lkj && (less[i*n+k] || less[k*n+i]) {
					t.Fatalf("incomparability not transitive: %q ~ %q ~ %q", all[i], all[j], all[k])
				}
			}
		}
	}
	// Characterization (not SemVer 2.0 precedence): pre-release and build
	// suffixes are ignored, so a release candidate is never offered its final
	// release. update_test.go pins the same behaviour for "-dev".
	if newerReleaseAvailable("v1.2.3-rc1", "v1.2.3") {
		t.Fatalf("expected pre-release suffix to be ignored")
	}
	t.Logf("exhaustive: %d version strings, %d ordered pairs, %d triples", n, n*n, n*n*n)
}

// ---------------------------------------------------------------------------
// clipboard.go

func TestInvariantSplitCommandLineRoundTrip(t *testing.T) {
	var tokens []string
	enumerateStrings([]string{"a", "-", "日", "=", "/", "😀"}, 2, func(s string) bool {
		if s != "" {
			tokens = append(tokens, s)
		}
		return true
	})
	separators := []string{" ", "\t", "  ", " \n\t"}
	checked := 0
	var list []string
	var walk func(depth int)
	walk = func(depth int) {
		for _, sep := range separators {
			got, err := splitCommandLine(strings.Join(list, sep))
			checked++
			if err != nil || (len(list) == 0 && got != nil) || (len(list) > 0 && !reflect.DeepEqual(got, list)) {
				t.Fatalf("split(join(%q, %q)) = %q, %v", list, sep, got, err)
			}
		}
		if depth == 3 {
			return
		}
		for _, tok := range tokens {
			list = append(list, tok)
			walk(depth + 1)
			list = list[:len(list)-1]
		}
	}
	walk(0)
	t.Logf("exhaustive: %d token lists (<=3 tokens of <=2 symbols) x %d separators = %d splits", checked/len(separators), len(separators), checked)
}

func TestInvariantSplitCommandLineQuotedToken(t *testing.T) {
	alphabet := []string{"a", " ", "\t", "'", "\"", "日", "-"}
	checked := 0
	for _, quote := range []string{"\"", "'"} {
		enumerateStrings(alphabet, 5, func(tok string) bool {
			if tok == "" || strings.Contains(tok, quote) {
				return true
			}
			checked++
			got, err := splitCommandLine("x " + quote + tok + quote + " y")
			if err != nil || !reflect.DeepEqual(got, []string{"x", tok, "y"}) {
				t.Errorf("quoted %q with %s: got %q, %v", tok, quote, got, err)
				return false
			}
			return true
		})
	}
	t.Logf("exhaustive: %d non-empty tokens without the quote char or backslash", checked)
}

func TestInvariantSplitCommandLineUnterminatedQuote(t *testing.T) {
	alphabet := []string{"a", " ", "'", "\""}
	visited := enumerateStrings(alphabet, 8, func(s string) bool {
		var open rune
		for _, r := range s {
			switch {
			case open == 0 && (r == '"' || r == '\''):
				open = r
			case r == open:
				open = 0
			}
		}
		_, err := splitCommandLine(s)
		if (err != nil) != (open != 0) {
			t.Errorf("s=%q: err=%v, unterminated=%v", s, err, open != 0)
			return false
		}
		return true
	})
	t.Logf("exhaustive: %d strings (<=8 symbols over %d, no backslash)", visited, len(alphabet))
}

func FuzzSplitCommandLine(f *testing.F) {
	f.Add(`open -a "Google Chrome" --new-window`)
	f.Add(`'a b' "c\"d" e\ f \`)
	f.Fuzz(func(t *testing.T, s string) {
		args, err := splitCommandLine(s)
		if strings.ContainsAny(s, `"'\`) || !utf8.ValidString(s) {
			return
		}
		want := strings.FieldsFunc(strings.TrimSpace(s), func(r rune) bool { return r == ' ' || r == '\t' || r == '\n' })
		if err != nil || (len(want) == 0 && args != nil) || (len(want) > 0 && !reflect.DeepEqual(args, want)) {
			t.Fatalf("split(%q) = %q, %v; want %q", s, args, err, want)
		}
	})
}

// ---------------------------------------------------------------------------
// config.go (report only: these hold)

func TestInvariantConfigNormalizeIdempotent(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	checked := 0
	for _, depth := range []string{"", "basic", "ADVANCED", " advanced ", "fast", " Ultra-Fast", "x"} {
		for _, results := range []int{-1, 0, 1, 5} {
			for _, backend := range []string{"", "openai", " OpenAI", "x"} {
				for _, ollamaURL := range []string{"", " ", "http://x"} {
					for _, format := range []string{"", "Learning", "x", "oneliner"} {
						for _, theme := range []string{"", "DARK", "tokyo-night", "x"} {
							for _, turns := range []int{-1, 0, 3} {
								for _, dbPath := range []string{"", "/x.db"} {
									cfg := Config{SearchDepth: depth, MaxResults: results, LLMBackend: backend, OllamaURL: ollamaURL,
										OutputFormat: format, Theme: theme, MaxTurns: turns, HistoryDBPath: dbPath}
									cfg.normalize()
									once := cfg
									cfg.normalize()
									if !reflect.DeepEqual(cfg, once) {
										t.Fatalf("normalize not idempotent: %+v -> %+v", once, cfg)
									}
									checked++
								}
							}
						}
					}
				}
			}
		}
	}
	def := DefaultConfig()
	norm := def
	norm.normalize()
	norm.HistoryDBPath = ""
	if !reflect.DeepEqual(norm, def) {
		t.Fatalf("normalize(DefaultConfig()) = %+v, want %+v", norm, def)
	}
	t.Logf("exhaustive: %d configs", checked)
}

func TestInvariantConfigRoundTrip(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	path := filepath.Join(t.TempDir(), "config.toml")
	alphabet := []string{"a", "\"", "\\", "é", "😀", " ", "\n", "\t", "#", "'", " "}
	fields := []func(*Config) *string{
		func(c *Config) *string { return &c.TavilyAPIKey },
		func(c *Config) *string { return &c.OllamaURL },
		func(c *Config) *string { return &c.OllamaModel },
		func(c *Config) *string { return &c.OpenAIAPIKey },
		func(c *Config) *string { return &c.OpenAIBaseURL },
		func(c *Config) *string { return &c.OpenAIModel },
		func(c *Config) *string { return &c.Browser },
		func(c *Config) *string { return &c.Provider },
		func(c *Config) *string { return &c.Model },
		func(c *Config) *string { return &c.BaseURL },
		func(c *Config) *string { return &c.HistoryDBPath },
	}
	checked := 0
	for fi, field := range fields {
		enumerateStrings(alphabet, 2, func(value string) bool {
			cfg := DefaultConfig()
			*field(&cfg) = value
			cfg.PrintOnExit = len(value)%2 == 1
			cfg.HistoryEnabled = len(value)%2 == 0
			cfg.MaxResults = 1 + len(value)
			if value != "" {
				cfg.Keys = map[string]string{"openrouter": value}
			}
			if err := writeConfigFile(path, cfg); err != nil {
				t.Fatalf("write: %v", err)
			}
			got, err := loadConfigFile(path)
			if err != nil {
				t.Errorf("field %d value %q: load failed: %v", fi, value, err)
				return false
			}
			cfg.normalize()
			if !reflect.DeepEqual(got, cfg) {
				t.Errorf("field %d value %q: round trip %+v != %+v", fi, value, got, cfg)
				return false
			}
			checked++
			return true
		})
	}
	t.Logf("exhaustive: %d single-field configs (string fields, values of <=2 symbols over %d printable symbols)", checked, len(alphabet))
}
