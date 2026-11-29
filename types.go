package main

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
}
