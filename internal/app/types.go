package app

import (
	historypkg "seek/internal/history"
	searchpkg "seek/internal/search"
)

type Source struct {
	Title  string
	URL    string
	Domain string
}

type Turn struct {
	Query         string
	SearchQuery   string
	Response      string
	Sources       []Source
	AttachedFiles []AttachedFile
	PipedInput    *PipedInput
	IsFollowUp    bool
	Error         string
	HistoryID     *int64

	// results are this turn's search results, kept in memory so a follow-up
	// that only reshapes the answer can reuse them. resultsKept is set once
	// they arrive, including when the search found nothing. reused marks a
	// turn answered from the previous turn's results.
	results     []searchpkg.SearchResult
	resultsKept bool
	reused      bool
	// recalled are earlier saved turns sent with this one as context.
	recalled []historypkg.SearchRecord
}

type CodeBlock struct {
	Language string
	Content  string
}

type SearchTiming struct {
	SearchMs int64
	LLMMs    int64
	TotalMs  int64
}

type PipedInput struct {
	SearchQuery  string
	ErrorContext string
	FullOutput   string
	UserQuery    string
	// ErrorFound is true when the output held a recognized error, so
	// SearchQuery names that error rather than summing up the output.
	ErrorFound bool
}
