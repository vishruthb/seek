package history

import (
	"fmt"
	"math"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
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

func openInvariantStore(t testing.TB) *HistoryStore {
	t.Helper()
	store, err := NewHistoryStore(filepath.Join(t.TempDir(), "history.db"))
	if err != nil {
		t.Fatalf("NewHistoryStore: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}

func seedSearchStore(t testing.TB, store *HistoryStore) {
	t.Helper()
	for _, rec := range []SearchRecord{
		{Query: "hello world 日本語 café", Response: "near and or not"},
		{Query: "under_score value", Response: "a-b \"quoted\" *star*"},
	} {
		rec := rec
		if _, err := store.Save(&rec); err != nil {
			t.Fatalf("Save: %v", err)
		}
	}
}

var (
	ftsBarewordQuery = regexp.MustCompile(`^[a-z0-9_]+\*( AND [a-z0-9_]+\*)*$`)
	ftsQuotedQuery   = regexp.MustCompile(`^"([^"\x00]|"")*"$`)
)

func checkSearch(store *HistoryStore, q string) string {
	if _, err := store.Search(q, 5); err != nil {
		return fmt.Sprintf("Search(%q) error: %v (fts query %q)", q, err, buildFTSQuery(strings.TrimSpace(q)))
	}
	if trimmed := strings.TrimSpace(q); trimmed != "" {
		fts := buildFTSQuery(trimmed)
		if !ftsBarewordQuery.MatchString(fts) && !ftsQuotedQuery.MatchString(fts) {
			return fmt.Sprintf("buildFTSQuery(%q) = %q is neither ANDed prefix terms nor one quoted string", trimmed, fts)
		}
	}
	return ""
}

func TestInvariantSearchNeverErrors(t *testing.T) {
	store := openInvariantStore(t)
	seedSearchStore(t, store)
	alphabet := []string{"a", "\"", "*", "-", ":", "(", "^", "+", " ", "é", "日", "\x00", "_", "AND", "NEAR", "'"}
	visited := enumerateStrings(alphabet, 3, func(q string) bool {
		if msg := checkSearch(store, q); msg != "" {
			t.Errorf("%s", msg)
			return false
		}
		return true
	})
	// Bare CJK queries have no ASCII tokens; they must keep finding records.
	if got, err := store.Search("日本語", 5); err != nil || len(got) != 1 {
		t.Errorf("Search(日本語) = %d records, %v; want 1", len(got), err)
	}
	t.Logf("exhaustive: %d queries (<=3 symbols over %d) against a real FTS5 store", visited, len(alphabet))
}

func FuzzSearchNeverErrors(f *testing.F) {
	store := openInvariantStore(f)
	seedSearchStore(f, store)
	for _, seed := range []string{`"`, `*`, `NEAR`, `AND`, `OR`, `-`, `:`, `é`, `日本語 *`, "\x00", `a"b`, `NEAR(a b)`, `^x`, `col:val`, `{a b}`} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, q string) {
		if msg := checkSearch(store, q); msg != "" {
			t.Fatalf("%s", msg)
		}
	})
}

func setParent(t *testing.T, store *HistoryStore, id int64, parent *int64) {
	t.Helper()
	var value any
	if parent != nil {
		value = *parent
	}
	if _, err := store.db.Exec(`UPDATE searches SET parent_id = ? WHERE id = ?`, value, id); err != nil {
		t.Fatalf("set parent: %v", err)
	}
}

func TestInvariantThreadParentChains(t *testing.T) {
	store := openInvariantStore(t)
	const n = 4
	ids := make([]int64, n)
	for i := range ids {
		id, err := store.Save(&SearchRecord{Query: fmt.Sprintf("q%d", i), Response: "r"})
		if err != nil {
			t.Fatalf("Save: %v", err)
		}
		ids[i] = id
	}

	parents := make([]int, n) // -1 means no parent
	configs, threads := 0, 0
	var walk func(i int)
	walk = func(i int) {
		if t.Failed() {
			return
		}
		if i < n {
			for p := -1; p < n; p++ {
				parents[i] = p
				walk(i + 1)
			}
			return
		}
		configs++
		for node := 0; node < n; node++ {
			if parents[node] < 0 {
				setParent(t, store, ids[node], nil)
			} else {
				setParent(t, store, ids[node], &ids[parents[node]])
			}
		}
		for start := 0; start < n; start++ {
			threads++
			var chain []int64
			seen := map[int]bool{}
			cycle := false
			for node := start; node >= 0; node = parents[node] {
				if seen[node] {
					cycle = true
					break
				}
				seen[node] = true
				chain = append([]int64{ids[node]}, chain...)
			}
			got, err := store.Thread(ids[start])
			if cycle {
				if err == nil || !strings.Contains(err.Error(), "cycle") {
					t.Errorf("parents=%v start=%d: want cycle error, got %d records, %v", parents, start, len(got), err)
				}
				continue
			}
			if err != nil || len(got) != len(chain) {
				t.Errorf("parents=%v start=%d: got %d records, %v; want %d", parents, start, len(got), err, len(chain))
				continue
			}
			for k, rec := range got {
				if rec.ID != chain[k] {
					t.Errorf("parents=%v start=%d: record %d has id %d, want %d", parents, start, k, rec.ID, chain[k])
				}
				switch {
				case k == 0 && rec.ParentID != nil:
					t.Errorf("parents=%v start=%d: root has parent %d", parents, start, *rec.ParentID)
				case k > 0 && (rec.ParentID == nil || *rec.ParentID != got[k-1].ID):
					t.Errorf("parents=%v start=%d: record %d does not point at the previous record", parents, start, k)
				}
			}
		}
	}
	walk(0)
	t.Logf("exhaustive: all %d parent functions on %d records, %d Thread calls", configs, n, threads)
}

func TestInvariantThreadDepthLimit(t *testing.T) {
	store := openInvariantStore(t)
	var parent *int64
	var ids []int64
	for i := 0; i < 201; i++ {
		id, err := store.Save(&SearchRecord{Query: "q", Response: "r", IsFollowUp: parent != nil, ParentID: parent})
		if err != nil {
			t.Fatalf("Save: %v", err)
		}
		ids = append(ids, id)
		parent = &ids[len(ids)-1]
	}
	if got, err := store.Thread(ids[199]); err != nil || len(got) != 200 {
		t.Fatalf("Thread of 200 records: %d, %v", len(got), err)
	}
	// Characterization: a thread longer than 200 records cannot be loaded.
	if _, err := store.Thread(ids[200]); err == nil || !strings.Contains(err.Error(), "too deep") {
		t.Fatalf("Thread of 201 records: want too-deep error, got %v", err)
	}
	if _, err := store.Thread(0); err == nil {
		t.Fatalf("Thread(0) should fail")
	}
	if _, err := store.Thread(ids[200] + 1000); err == nil {
		t.Fatalf("Thread(missing) should fail")
	}
}

func checkRoundTrip(store *HistoryStore, rec SearchRecord) string {
	in := rec
	id, err := store.Save(&in)
	if err != nil {
		if y := rec.CreatedAt.UTC().Year(); !rec.CreatedAt.IsZero() && (y < 0 || y > 9999) {
			return "" // rejected up front, which is allowed
		}
		return fmt.Sprintf("Save failed: %v", err)
	}
	got, err := store.Get(id)
	if err != nil {
		return fmt.Sprintf("Get(%d) after a successful Save failed: %v", id, err)
	}
	if !rec.CreatedAt.IsZero() {
		if !got.CreatedAt.Equal(rec.CreatedAt) || got.CreatedAt.Location() != time.UTC {
			return fmt.Sprintf("CreatedAt %v, want instant %v in UTC", got.CreatedAt, rec.CreatedAt)
		}
	} else if d := time.Since(got.CreatedAt); d < -2*time.Second || d > 5*time.Second {
		return fmt.Sprintf("zero CreatedAt became %v, want the DB default (now)", got.CreatedAt)
	}
	got.CreatedAt, rec.CreatedAt = time.Time{}, time.Time{}
	rec.ID = id
	if !reflect.DeepEqual(*got, rec) {
		return fmt.Sprintf("round trip mismatch:\n got %#v\nwant %#v", *got, rec)
	}
	return ""
}

func TestInvariantSaveGetRoundTrip(t *testing.T) {
	store := openInvariantStore(t)
	parentID, err := store.Save(&SearchRecord{Query: "parent", Response: "r"})
	if err != nil {
		t.Fatal(err)
	}
	plus := time.FixedZone("plus0530", 5*3600+1800)
	minus := time.FixedZone("minus05", -5*3600)
	times := []time.Time{
		{},
		time.Date(2026, 11, 29, 12, 34, 56, 123456789, time.UTC),
		time.Date(2026, 1, 1, 2, 0, 0, 1, plus), // previous day in UTC
		time.Date(1970, 1, 1, 0, 0, 0, 0, minus),
		time.Date(0, 1, 1, 0, 0, 0, 0, time.UTC),
		time.Date(1, 1, 1, 0, 0, 0, 1, time.UTC),
		time.Date(9999, 12, 31, 23, 59, 59, 999999999, time.UTC),
		time.Date(9999, 12, 31, 23, 0, 0, 0, minus), // year 10000 in UTC
		time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC),
		time.Date(-1, 1, 1, 0, 0, 0, 0, time.UTC),
		time.Now(), // carries a monotonic reading
	}
	sources := [][]Source{nil, {}, {{Title: "日本 <&>", URL: "https://x/?q=a&b= ", Domain: "x"}}}
	texts := []string{"", "a\x00b", "\xff\xfe", "日本語 😀", "'; DROP TABLE searches; --"}
	parents := []*int64{nil, &parentID}
	cases := 0
nextTime:
	for ti, ts := range times {
		for si, src := range sources {
			for xi, text := range texts {
				for pi, parent := range parents {
					rec := SearchRecord{
						Query: text, Response: texts[(xi+1)%len(texts)], Sources: src,
						ProjectDir: text, ProjectStack: "go", LLMBackend: "ollama/x", OutputFormat: "concise",
						SearchMs: int64(ti) - 3, LLMMs: math.MaxInt64, TotalMs: math.MinInt64,
						IsFollowUp: pi == 1, ParentID: parent, CreatedAt: ts,
					}
					cases++
					if msg := checkRoundTrip(store, rec); msg != "" {
						t.Errorf("time %v sources %d text %d parent %d: %s", ts, si, xi, pi, msg)
						continue nextTime
					}
				}
			}
		}
	}
	// No row written above may poison list queries.
	if _, err := store.Recent(1000, ""); err != nil {
		t.Errorf("Recent after round trips: %v", err)
	}
	t.Logf("exhaustive over the listed field values: %d records", cases)
}

func FuzzSaveGetRoundTrip(f *testing.F) {
	store := openInvariantStore(f)
	f.Add("q", "r", "dir", int64(5), true, int64(1764419696), uint32(123), int16(330))
	f.Add("a\x00b", "\xff", "日本", int64(-1), false, int64(253402300800), uint32(0), int16(-300))
	f.Add("", "", "", int64(0), false, int64(-62167219201), uint32(999999999), int16(0))
	f.Fuzz(func(t *testing.T, query, response, dir string, ms int64, followUp bool, sec int64, nsec uint32, offsetMin int16) {
		zone := time.FixedZone("z", int(offsetMin%(18*60))*60)
		rec := SearchRecord{
			Query: query, Response: response, ProjectDir: dir, SearchMs: ms, LLMMs: -ms, TotalMs: ms / 2,
			IsFollowUp: followUp, CreatedAt: time.Unix(sec, int64(nsec%1e9)).In(zone),
		}
		if utf8.ValidString(dir) {
			rec.Sources = []Source{{Title: dir, URL: query, Domain: response}}
			if !utf8.ValidString(query) || !utf8.ValidString(response) {
				rec.Sources = []Source{{Title: dir}}
			}
		}
		if msg := checkRoundTrip(store, rec); msg != "" {
			t.Fatalf("%s", msg)
		}
	})
}
