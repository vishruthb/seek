package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"seek/compose"
	"seek/corpus"
	"seek/engine"
	"seek/ingest"
	llmpkg "seek/llm"
	"seek/retrieve"
)

type (
	engineStageMsg struct {
		RequestID int
		Text      string
	}
	engineDoneMsg struct {
		RequestID int
		Result    *engine.Result
	}
	pullDoneMsg struct {
		Summary string
		Err     error
	}
)

// usesExcerpts reports whether the current turn goes through the excerpt
// engine. Piped command output and attached files are explained with a
// written answer instead: they are about the user's own material, which no
// one else has written about.
func (m *model) usesExcerpts() bool {
	if m.engine == nil || m.config.Engine != "excerpts" || m.currentTurn < 0 {
		return false
	}
	turn := m.turns[m.currentTurn]
	return turn.PipedInput == nil && len(turn.AttachedFiles) == 0
}

func (m *model) startEngine() tea.Cmd {
	sub := make(chan tea.Msg, 64)
	m.streamSub = sub
	m.stageText = "Searching your library"

	ctx := m.requestCtx
	requestID := m.requestID
	eng := m.engine
	request := engine.Request{Question: m.turns[m.currentTurn].Query}
	start := max(0, m.currentTurn-m.config.MaxTurns)
	for idx := start; idx < m.currentTurn; idx++ {
		if question := strings.TrimSpace(m.turns[idx].Query); question != "" {
			request.History = append(request.History, engine.Exchange{Question: question})
		}
	}

	go func() {
		defer close(sub)
		result, err := eng.Ask(ctx, request, func(event engine.Event) {
			sendStreamMsg(ctx, sub, engineStageMsg{RequestID: requestID, Text: event.Message})
		})
		if err != nil {
			sendStreamMsg(ctx, sub, streamErrMsg{RequestID: requestID, Err: err})
			return
		}
		sendStreamMsg(ctx, sub, engineDoneMsg{RequestID: requestID, Result: result})
	}()
	return waitForMsg(sub)
}

// applyEngineResult stores a finished excerpt answer on the current turn.
func (m *model) applyEngineResult(result *engine.Result) {
	turn := &m.turns[m.currentTurn]
	turn.Response = sanitizeTerminalText(compose.Markdown(result.Answer))
	turn.Error = ""
	turn.Sources = turn.Sources[:0]
	for _, src := range result.Answer.Sources {
		turn.Sources = append(turn.Sources, Source{
			Title:  sanitizeInlineText(src.Title),
			URL:    sanitizeURLText(src.URL),
			Domain: sanitizeInlineText(src.Domain),
		})
	}
	m.searching = false
	m.stageText = ""
	m.lastSearchMs = result.Timing.ResolveMs + result.Timing.RetrieveMs + result.Timing.WebMs
	m.lastLLMMs = result.Timing.ComposeMs + result.Timing.VerifyMs
	// The whole answer arrives at once, so start the reader at the top.
	m.autoScroll = false
	m.syncSources()

	// A long-running session finishes embedding what it just read, so the
	// next question can find those pages semantically.
	if result.Web.Used && m.engine.Embedder != nil {
		store, embedder := m.engine.Store, m.engine.Embedder
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
			defer cancel()
			_, _ = retrieve.Backfill(ctx, store, embedder, nil)
		}()
	}
}

// scrollToCurrentTurn puts the start of the newest answer at the top of the
// viewport. An excerpt answer arrives whole, so following the tail (as a
// streamed answer does) would open it at its last line.
func (m *model) scrollToCurrentTurn() {
	if m.currentTurn <= 0 {
		m.viewport.GotoTop()
		return
	}
	turns, current := m.turns, m.currentTurn
	m.turns = turns[:current]
	earlier := strings.TrimSpace(m.currentViewportMarkdown())
	m.turns = turns
	m.currentTurn = current
	m.viewport.SetYOffset(lineCount(strings.TrimRight(m.renderMarkdown(earlier), "\n")) + 1)
}

func (m *model) excerptsActive() bool {
	return m.engine != nil && m.config.Engine == "excerpts"
}

// modeLabel is the short mode indicator in the header.
func (m *model) modeLabel() string {
	if m.excerptsActive() {
		return "excerpts"
	}
	return "mode=" + m.config.OutputFormat
}

func (m *model) splashMode() string {
	if m.excerptsActive() {
		return "excerpts"
	}
	return m.config.OutputFormat
}

func (m *model) engineStatusMarkdown() string {
	if m.engine == nil {
		return "- Engine: classic (library unavailable)\n"
	}
	embedding := "off"
	if m.engine.Embedder != nil {
		embedding = m.engine.Embedder.Name()
	}
	verify := "off"
	if m.config.Verify {
		verify = "on"
	}
	return fmt.Sprintf("- Engine: %s\n- Web reading: %s\n- Verification: %s\n- Embeddings: %s\n- Library: %s\n",
		m.config.Engine, m.config.Web, verify, embedding, m.engine.Store.Path())
}

// configureEngine applies session configuration changes to the engine.
func configureEngine(eng *engine.Engine, cfg Config, provider llmpkg.LLMProvider) {
	if eng == nil {
		return
	}
	fresh := newEngine(cfg, eng.Store, provider)
	eng.LLM = fresh.LLM
	eng.Embedder = fresh.Embedder
	eng.WebSearch = fresh.WebSearch
	eng.Config = fresh.Config
}

func (m *model) pullCmd(ref string) tea.Cmd {
	store := m.engine.Store
	embedder := m.engine.Embedder
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		result, err := newPullIngester(store, true).Pull(ctx, ref, ingest.PullOptions{})
		if err != nil && len(result.Docs) == 0 {
			return pullDoneMsg{Err: err}
		}
		added, updated, unchanged, failed, passages := result.Counts()
		_, _ = retrieve.Backfill(ctx, store, embedder, nil)
		return pullDoneMsg{Summary: fmt.Sprintf("Pulled %s: %d new, %d updated, %d unchanged, %d failed, %d passages",
			shortText(firstText(result.Title, result.URL), 40), added, updated, unchanged, failed, passages)}
	}
}

func corpusMarkdown(store *corpus.Store, eng *engine.Engine) string {
	var b strings.Builder
	b.WriteString("## Library\n\n")
	stats, err := store.Stats()
	if err != nil {
		return b.String() + "Could not read the library: " + err.Error()
	}
	fmt.Fprintf(&b, "%d passages from %d documents.", stats.Passages, stats.Documents)
	for model, count := range stats.Embedded {
		fmt.Fprintf(&b, " %d have embeddings from `%s`.", count, model)
	}
	if eng.Embedder == nil {
		b.WriteString(" Embeddings are off, so retrieval is lexical only.")
	}
	b.WriteString("\n\n")

	sources, err := store.Sources()
	if err != nil {
		return b.String() + "Could not list sources: " + err.Error()
	}
	if len(sources) == 0 {
		b.WriteString("Nothing here yet. Use `/pull <url>` or ask a question and seek will read the web for it.\n")
		return b.String()
	}
	b.WriteString("| id | kind | docs | passages | refreshed | source |\n| --- | --- | --- | --- | --- | --- |\n")
	for _, src := range sources {
		name := firstText(src.Title, src.URL)
		if src.URL == corpus.DiscoveredSourceURL {
			name = "read while answering"
		}
		fmt.Fprintf(&b, "| %d | %s | %d | %d | %s | %s |\n", src.ID, src.Kind, src.Documents, src.Passages,
			humanAgo(src.RefreshedAt), escapeInlineMarkdown(shortText(name, 48)))
	}
	b.WriteString("\nAdd sources with `/pull <url>`. Remove one with `seek rm <id>` from the shell.\n")
	return b.String()
}
