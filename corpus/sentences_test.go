package corpus

import (
	"reflect"
	"testing"
)

func sentencesOf(text, kind string) []string {
	var out []string
	for _, span := range SplitSentences(text, kind) {
		out = append(out, text[span.Start:span.End])
	}
	return out
}

func TestSplitSentences(t *testing.T) {
	cases := []struct {
		name string
		kind string
		text string
		want []string
	}{
		{
			name: "plain",
			text: "We abandoned microservices. There were only three engineers maintaining the entire product!",
			want: []string{"We abandoned microservices.", "There were only three engineers maintaining the entire product!"},
		},
		{
			name: "abbreviations and decimals",
			text: "Latency rose to 3.5 ms, e.g. Postgres under load. Dr. Smith measured it at example.com vs. the baseline.",
			want: []string{"Latency rose to 3.5 ms, e.g. Postgres under load.", "Dr. Smith measured it at example.com vs. the baseline."},
		},
		{
			name: "quotes and questions",
			text: `He asked "why now?" and left. "It was too slow." Then we rewrote it.`,
			want: []string{`He asked "why now?" and left.`, `"It was too slow."`, "Then we rewrote it."},
		},
		{
			name: "initials and etc",
			text: "J. R. Smith wrote the indexer, the crawler, etc. It shipped in 2019.",
			want: []string{"J. R. Smith wrote the indexer, the crawler, etc.", "It shipped in 2019."},
		},
		{
			name: "ellipsis continues",
			text: "It worked... until it did not. Then it broke.",
			want: []string{"It worked... until it did not.", "Then it broke."},
		},
		{
			name: "list lines",
			kind: KindList,
			text: "1. Install the binary\n2. Run seek serve. Then open the page.",
			want: []string{"1. Install the binary", "2. Run seek serve.", "Then open the page."},
		},
		{
			name: "code stays whole",
			kind: KindCode,
			text: "fmt.Println(\"a. b\")\nreturn x. y",
			want: []string{"fmt.Println(\"a. b\")\nreturn x. y"},
		},
		{
			name: "tiny fragment merges",
			text: "No. We never tried that.",
			want: []string{"No. We never tried that."},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			kind := tc.kind
			if kind == "" {
				kind = KindPara
			}
			if got := sentencesOf(tc.text, kind); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %q\nwant %q", got, tc.want)
			}
		})
	}
}

func TestSplitSentencesSpansAreExact(t *testing.T) {
	text := "  First one here.   Second one, with unicode — naïve café.\n\nThird."
	spans := SplitSentences(text, KindPara)
	if len(spans) != 3 {
		t.Fatalf("got %d spans: %q", len(spans), sentencesOf(text, KindPara))
	}
	for _, span := range spans {
		piece := text[span.Start:span.End]
		if piece == "" || piece[0] == ' ' || piece[len(piece)-1] == ' ' {
			t.Fatalf("span not trimmed: %q", piece)
		}
	}
}
