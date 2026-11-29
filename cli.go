package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"seek/compose"
	"seek/corpus"
	"seek/engine"
	"seek/ingest"
	"seek/landing"
	"seek/retrieve"
	"seek/server"
)

const subcommandHelp = `seek commands:
  seek                       open the terminal UI
  seek "question"            answer a question in the terminal UI
  seek ask "question"        print an answer to stdout
  seek search "question"     print the best local passages, no model involved
  seek serve                 run the local engine and web UI
  seek pull <source>...      add a page, RSS/Atom feed, sitemap or hn:<id> to your corpus
  seek list                  list the sources in your corpus
  seek rm <id|url>           remove a source and everything read from it
  seek embed                 embed passages that have no vector yet`

// runSubcommand handles the Ollama-style verbs. It reports handled=false when
// the arguments are an ordinary question for the TUI.
func runSubcommand(args []string, stdout, stderr io.Writer) (code int, handled bool) {
	if len(args) == 0 {
		return 0, false
	}
	rest := args[1:]
	switch args[0] {
	case "help":
		if len(rest) == 0 {
			fmt.Fprintln(stdout, subcommandHelp)
			fmt.Fprintln(stdout, "\nRun \"seek --help\" for flags.")
			return 0, true
		}
	case "serve":
		if onlyFlags(rest) {
			return cmdServe(rest, stdout, stderr), true
		}
	case "list", "ls":
		if onlyFlags(rest) {
			return cmdList(stdout, stderr), true
		}
	case "embed":
		if onlyFlags(rest) {
			return cmdEmbed(stdout, stderr), true
		}
	case "pull":
		if len(operands(rest)) > 0 && allMatch(operands(rest), looksLikeSource) {
			return cmdPull(rest, stdout, stderr), true
		}
	case "rm":
		if ops := operands(rest); len(ops) == 1 && (looksLikeSource(ops[0]) || isNumber(ops[0]) || ops[0] == corpus.DiscoveredSourceURL) {
			return cmdRemove(ops[0], stdout, stderr), true
		}
	case "ask":
		if len(operands(rest)) > 0 {
			return cmdAsk(rest, stdout, stderr), true
		}
	case "search":
		if len(operands(rest)) > 0 {
			return cmdSearch(rest, stdout, stderr), true
		}
	}
	return 0, false
}

func onlyFlags(args []string) bool {
	return len(operands(args)) == 0
}

// operands returns the non-flag arguments. Flags that take a value are
// written as --flag=value or --flag value; the known value flags are skipped.
func operands(args []string) []string {
	valueFlags := map[string]bool{"--limit": true, "-limit": true, "--addr": true, "-addr": true, "--web": true, "-web": true,
		"--backend": true, "-backend": true, "--model": true, "-model": true}
	var out []string
	for idx := 0; idx < len(args); idx++ {
		arg := args[idx]
		if strings.HasPrefix(arg, "-") && arg != "-" {
			if valueFlags[arg] {
				idx++
			}
			continue
		}
		out = append(out, arg)
	}
	return out
}

func allMatch(values []string, pred func(string) bool) bool {
	for _, value := range values {
		if !pred(value) {
			return false
		}
	}
	return true
}

func looksLikeSource(arg string) bool {
	if _, ok := ingest.HNStoryID(arg); ok {
		return true
	}
	if strings.ContainsAny(arg, " \t") {
		return false
	}
	return strings.Contains(arg, "://") || strings.Contains(arg, ".") || strings.HasPrefix(arg, "localhost")
}

func isNumber(arg string) bool {
	_, err := strconv.ParseInt(arg, 10, 64)
	return err == nil
}

func loadCommandConfig(stderr io.Writer) (Config, bool) {
	cfg, err := LoadConfig()
	if err != nil {
		fmt.Fprintf(stderr, "seek: failed to load config: %v\n", err)
		return cfg, false
	}
	return cfg, true
}

func openCorpus(cfg Config, stderr io.Writer) (*corpus.Store, bool) {
	store, err := corpus.Open(cfg.CorpusDBPath)
	if err != nil {
		fmt.Fprintf(stderr, "seek: could not open corpus: %v\n", err)
		return nil, false
	}
	return store, true
}

func signalContext() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
}

// ---- serve ----

func cmdServe(args []string, stdout, stderr io.Writer) int {
	cfg, ok := loadCommandConfig(stderr)
	if !ok {
		return 1
	}
	fs := flag.NewFlagSet("seek serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	addr := fs.String("addr", cfg.ServeAddr, "address to listen on")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	store, ok := openCorpus(cfg, stderr)
	if !ok {
		return 1
	}
	defer store.Close()

	model, err := newLLMProvider(cfg)
	if err != nil {
		fmt.Fprintf(stderr, "seek: %v\n", err)
		return 1
	}
	eng := newEngine(cfg, store, model)

	srv := server.New(server.Options{
		Engine:         eng,
		Pull:           newPullIngester(store, true),
		PullPublic:     newPullIngester(store, false),
		Static:         landing.FS,
		Version:        version,
		AllowedOrigins: cfg.AllowedOrigins,
	})

	ctx, cancel := signalContext()
	defer cancel()

	fmt.Fprintf(stdout, "seek is listening on http://%s\n", *addr)
	fmt.Fprintf(stdout, "  model      %s\n", model.Name())
	if eng.Embedder != nil {
		fmt.Fprintf(stdout, "  embeddings %s\n", eng.Embedder.Name())
	} else {
		fmt.Fprintln(stdout, "  embeddings off (lexical retrieval only)")
	}
	fmt.Fprintf(stdout, "  corpus     %s\n", store.Path())
	if err := srv.ListenAndServe(ctx, *addr); err != nil {
		fmt.Fprintf(stderr, "seek: %v\n", err)
		return 1
	}
	return 0
}

// ---- pull ----

func cmdPull(args []string, stdout, stderr io.Writer) int {
	cfg, ok := loadCommandConfig(stderr)
	if !ok {
		return 1
	}
	fs := flag.NewFlagSet("seek pull", flag.ContinueOnError)
	fs.SetOutput(stderr)
	limit := fs.Int("limit", 0, "max feed entries or sitemap pages to read")
	noEmbed := fs.Bool("no-embed", false, "skip computing embeddings")
	if err := fs.Parse(reorderFlags(args)); err != nil {
		return 2
	}

	store, ok := openCorpus(cfg, stderr)
	if !ok {
		return 1
	}
	defer store.Close()

	ctx, cancel := signalContext()
	defer cancel()

	ingester := newPullIngester(store, true)
	failed := false
	for _, ref := range fs.Args() {
		fmt.Fprintf(stdout, "pulling %s\n", ref)
		result, err := ingester.Pull(ctx, ref, ingest.PullOptions{
			Limit: *limit,
			Progress: func(doc ingest.DocResult) {
				switch {
				case doc.Err != nil:
					fmt.Fprintf(stdout, "  ✗ %s: %v\n", shortText(firstText(doc.Title, doc.URL), 60), doc.Err)
				case doc.Created || doc.Changed:
					fmt.Fprintf(stdout, "  ✓ %-60s %4d passages\n", shortText(firstText(doc.Title, doc.URL), 60), doc.Passages)
				}
			},
		})
		if err != nil && len(result.Docs) == 0 {
			fmt.Fprintf(stderr, "seek: %v\n", err)
			failed = true
			continue
		}
		added, updated, unchanged, bad, passages := result.Counts()
		fmt.Fprintf(stdout, "%s %s: %d new, %d updated, %d unchanged, %d failed · %d passages\n",
			result.Kind, shortText(firstText(result.Title, result.URL), 50), added, updated, unchanged, bad, passages)
		if result.FeedHint != "" {
			fmt.Fprintf(stdout, "this site has a feed. To read all of it: seek pull %s\n", result.FeedHint)
		}
	}

	if !*noEmbed {
		if embedder := newEmbedder(cfg); embedder != nil {
			if code := runBackfill(ctx, store, cfg, stdout, stderr); code != 0 {
				return code
			}
		}
	}
	if failed {
		return 1
	}
	return 0
}

// reorderFlags moves flags ahead of operands so "seek pull url --limit 5"
// parses the same as "seek pull --limit 5 url".
func reorderFlags(args []string) []string {
	ops := operands(args)
	var flags []string
	for idx := 0; idx < len(args); idx++ {
		arg := args[idx]
		if strings.HasPrefix(arg, "-") && arg != "-" {
			flags = append(flags, arg)
			if !strings.Contains(arg, "=") && idx+1 < len(args) && !strings.HasPrefix(args[idx+1], "-") && !contains(ops, args[idx+1]) {
				flags = append(flags, args[idx+1])
				idx++
			}
		}
	}
	return append(flags, ops...)
}

func contains(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func runBackfill(ctx context.Context, store *corpus.Store, cfg Config, stdout, stderr io.Writer) int {
	embedder := newEmbedder(cfg)
	if embedder == nil {
		fmt.Fprintln(stdout, "embeddings are off; retrieval is lexical only")
		return 0
	}
	pending, err := store.MissingEmbeddings(embedder.Name(), nil, 1)
	if err != nil {
		fmt.Fprintf(stderr, "seek: %v\n", err)
		return 1
	}
	if len(pending) == 0 {
		return 0
	}
	fmt.Fprintf(stdout, "embedding with %s ", embedder.Name())
	done, err := retrieve.Backfill(ctx, store, embedder, func(int) { fmt.Fprint(stdout, ".") })
	fmt.Fprintf(stdout, " %d passages\n", done)
	if err != nil {
		// Embeddings are an optimisation; the pull itself succeeded.
		fmt.Fprintf(stderr, "seek: embeddings incomplete (%v). Lexical search still works; run `seek embed` to retry.\n", err)
	}
	return 0
}

func cmdEmbed(stdout, stderr io.Writer) int {
	cfg, ok := loadCommandConfig(stderr)
	if !ok {
		return 1
	}
	store, ok := openCorpus(cfg, stderr)
	if !ok {
		return 1
	}
	defer store.Close()
	ctx, cancel := signalContext()
	defer cancel()
	return runBackfill(ctx, store, cfg, stdout, stderr)
}

// ---- list / rm ----

func cmdList(stdout, stderr io.Writer) int {
	cfg, ok := loadCommandConfig(stderr)
	if !ok {
		return 1
	}
	store, ok := openCorpus(cfg, stderr)
	if !ok {
		return 1
	}
	defer store.Close()

	sources, err := store.Sources()
	if err != nil {
		fmt.Fprintf(stderr, "seek: %v\n", err)
		return 1
	}
	if len(sources) == 0 {
		fmt.Fprintln(stdout, "Your corpus is empty. Add a source with `seek pull <url>`, or just ask a question.")
		return 0
	}
	tw := tabwriter.NewWriter(stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tKIND\tDOCS\tPASSAGES\tREFRESHED\tSOURCE")
	for _, src := range sources {
		name := src.URL
		if src.URL == corpus.DiscoveredSourceURL {
			name = "read while answering"
		} else if src.Title != "" {
			name = fmt.Sprintf("%s  %s", shortText(src.Title, 40), src.URL)
		}
		fmt.Fprintf(tw, "%d\t%s\t%d\t%d\t%s\t%s\n", src.ID, src.Kind, src.Documents, src.Passages, humanAgo(src.RefreshedAt), name)
	}
	tw.Flush()
	stats, err := store.Stats()
	if err == nil {
		fmt.Fprintf(stdout, "\n%d documents · %d passages", stats.Documents, stats.Passages)
		for model, count := range stats.Embedded {
			fmt.Fprintf(stdout, " · %d embedded (%s)", count, model)
		}
		fmt.Fprintln(stdout)
	}
	return 0
}

func cmdRemove(ref string, stdout, stderr io.Writer) int {
	cfg, ok := loadCommandConfig(stderr)
	if !ok {
		return 1
	}
	store, ok := openCorpus(cfg, stderr)
	if !ok {
		return 1
	}
	defer store.Close()

	if !isNumber(ref) && ref != corpus.DiscoveredSourceURL {
		if normalized, err := ingest.NormalizeURL(ref); err == nil {
			ref = normalized
		}
	}
	removed, err := store.RemoveSource(ref)
	if err != nil {
		fmt.Fprintf(stderr, "seek: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "removed %s (%d documents)\n", firstText(removed.Title, removed.URL), removed.Documents)
	return 0
}

// ---- ask / search ----

func cmdAsk(args []string, stdout, stderr io.Writer) int {
	cfg, ok := loadCommandConfig(stderr)
	if !ok {
		return 1
	}
	fs := flag.NewFlagSet("seek ask", flag.ContinueOnError)
	fs.SetOutput(stderr)
	web := fs.String("web", "", "read the web while answering: auto, always or never")
	noVerify := fs.Bool("no-verify", false, "skip the verification call")
	asJSON := fs.Bool("json", false, "print the full result as JSON")
	backend := fs.String("backend", "", "override the LLM backend (ollama or openai)")
	model := fs.String("model", "", "override the model for the active backend")
	if err := fs.Parse(reorderFlags(args)); err != nil {
		return 2
	}
	if err := validateFlagOverrides(*backend, "", ""); err != nil {
		fmt.Fprintf(stderr, "seek: %v\n", err)
		return 2
	}
	cfg.ApplyFlagOverrides(*backend, *model, "", "", 0)
	if value := strings.ToLower(strings.TrimSpace(*web)); value != "" {
		switch value {
		case engine.WebAuto, engine.WebAlways, engine.WebNever:
		default:
			fmt.Fprintf(stderr, "seek: unknown --web value %q (use auto, always or never)\n", *web)
			return 2
		}
		cfg.Web = value
	}
	question := strings.TrimSpace(strings.Join(fs.Args(), " "))

	store, ok := openCorpus(cfg, stderr)
	if !ok {
		return 1
	}
	defer store.Close()
	provider, err := newLLMProvider(cfg)
	if err != nil {
		fmt.Fprintf(stderr, "seek: %v\n", err)
		return 1
	}
	eng := newEngine(cfg, store, provider)

	ctx, cancel := signalContext()
	defer cancel()

	result, err := eng.Ask(ctx, engine.Request{Question: question, NoVerify: *noVerify}, func(event engine.Event) {
		if !*asJSON {
			fmt.Fprintf(stderr, "· %s\n", event.Message)
		}
	})
	if err != nil {
		fmt.Fprintf(stderr, "seek: %s\n", friendlyError(err, cfg))
		if result == nil || len(result.Passages) == 0 {
			return 1
		}
		// The model failed but retrieval worked: show what was found.
		fmt.Fprintln(stderr, "seek: showing the passages found instead")
		printPassages(stdout, result)
		return 1
	}
	if *asJSON {
		encoder := json.NewEncoder(stdout)
		encoder.SetIndent("", "  ")
		_ = encoder.Encode(result)
		return 0
	}
	fmt.Fprintln(stdout, sanitizeTerminalText(compose.Markdown(result.Answer)))
	if len(result.Answer.Sources) > 0 {
		fmt.Fprintln(stdout)
		for _, src := range result.Answer.Sources {
			fmt.Fprintf(stdout, "[%d] %s — %s\n", src.N, sanitizeInlineText(src.Title), sanitizeURLText(src.URL))
		}
	}
	if result.Retrieval.SemanticErr != "" {
		fmt.Fprintf(stderr, "· semantic search skipped, keyword matches only: %s\n", sanitizeInlineText(result.Retrieval.SemanticErr))
	}
	fmt.Fprintf(stderr, "· %s\n", timingLine(result))
	return 0
}

func cmdSearch(args []string, stdout, stderr io.Writer) int {
	cfg, ok := loadCommandConfig(stderr)
	if !ok {
		return 1
	}
	store, ok := openCorpus(cfg, stderr)
	if !ok {
		return 1
	}
	defer store.Close()

	eng := newEngine(cfg, store, nil)
	ctx, cancel := signalContext()
	defer cancel()
	result, err := eng.Search(ctx, strings.Join(operands(args), " "))
	if err != nil {
		fmt.Fprintf(stderr, "seek: %v\n", err)
		return 1
	}
	if len(result.Passages) == 0 {
		fmt.Fprintln(stdout, "No passages in your corpus match. Try `seek ask` to read the web, or `seek pull <url>`.")
		return 0
	}
	printPassages(stdout, result)
	return 0
}

func printPassages(w io.Writer, result *engine.Result) {
	for idx, hit := range result.Passages {
		if idx > 0 {
			fmt.Fprintln(w)
		}
		who := hit.Title
		if hit.Author != "" {
			who = hit.Author + " · " + hit.Title
		}
		fmt.Fprintf(w, "[%d] %s · %s\n", idx+1, sanitizeInlineText(who), sanitizeInlineText(hit.Domain))
		fmt.Fprintf(w, "    %s\n", sanitizeInlineText(hit.Text))
		fmt.Fprintf(w, "    %s\n", sanitizeURLText(hit.Permalink))
	}
}

func timingLine(result *engine.Result) string {
	parts := []string{fmt.Sprintf("retrieve %dms", result.Timing.RetrieveMs)}
	if result.Web.Used {
		ok := 0
		for _, doc := range result.Web.Read {
			if doc.Error == "" {
				ok++
			}
		}
		parts = append(parts, fmt.Sprintf("web %dms (%d read)", result.Timing.WebMs, ok))
	}
	parts = append(parts, fmt.Sprintf("compose %dms", result.Timing.ComposeMs))
	if result.Timing.VerifyMs > 0 {
		parts = append(parts, fmt.Sprintf("verify %dms", result.Timing.VerifyMs))
	}
	parts = append(parts, fmt.Sprintf("total %dms", result.Timing.TotalMs))
	return strings.Join(parts, " · ")
}

func firstText(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func shortText(text string, limit int) string {
	text = sanitizeInlineText(text)
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit-1]) + "…"
}

func humanAgo(t time.Time) string {
	if t.IsZero() {
		return "never"
	}
	elapsed := time.Since(t)
	switch {
	case elapsed < time.Minute:
		return "just now"
	case elapsed < time.Hour:
		return fmt.Sprintf("%dm ago", int(elapsed.Minutes()))
	case elapsed < 48*time.Hour:
		return fmt.Sprintf("%dh ago", int(elapsed.Hours()))
	default:
		return fmt.Sprintf("%dd ago", int(elapsed.Hours()/24))
	}
}
