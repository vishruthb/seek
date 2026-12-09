package app

import (
	"context"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"

	projectctx "seek/internal/context"
	historypkg "seek/internal/history"
	llmpkg "seek/internal/llm"
	searchpkg "seek/internal/search"
	"seek/internal/ui"
)

type suggestion struct {
	Title  string
	Detail string
	Value  string
}

type suggestMode int

const (
	suggestNone suggestMode = iota
	suggestCommand
	suggestArg
	suggestFile
)

type suggestState struct {
	mode  suggestMode
	key   string
	items []suggestion
	index int
}

type slashCommand struct {
	Name        string
	Usage       string
	Description string
	Args        func(m *model) []suggestion
	Run         func(m *model, args []string) tea.Cmd
}

// needsArg is true when the command cannot run bare: its usage names an
// argument that is not in square brackets, as in "/model <id>" or
// "/depth ultra-fast|fast|basic|advanced" but not "/context [on|off]".
func (c slashCommand) needsArg() bool {
	fields := strings.Fields(c.Usage)
	return len(fields) > 1 && !strings.HasPrefix(fields[1], "[")
}

func options(values ...string) func(*model) []suggestion {
	return func(*model) []suggestion {
		items := make([]suggestion, 0, len(values)/2)
		for i := 0; i+1 < len(values); i += 2 {
			items = append(items, suggestion{Title: values[i], Detail: values[i+1], Value: values[i]})
		}
		return items
	}
}

// slashCommands lists every command in the order /help and suggestions
// show them.
func slashCommands() []slashCommand {
	return []slashCommand{
		{Name: "new", Usage: "/new", Description: "start a new chat and keep this one", Run: (*model).cmdNew},
		{Name: "side", Usage: "/side [question]", Description: "branch a side chat that keeps this chat's context", Run: (*model).cmdSide},
		{Name: "back", Usage: "/back", Description: "return from a side chat, or to the last chat", Run: (*model).cmdBack},
		{Name: "chats", Usage: "/chats", Description: "switch between this session's chats (ctrl+t)", Run: (*model).cmdThreads},
		{Name: "resume", Usage: "/resume [id]", Description: "continue a saved chat", Run: (*model).cmdResume},
		{Name: "remember", Usage: "/remember <note>", Description: "keep a note that goes with every question", Run: (*model).cmdRemember},
		{Name: "memory", Usage: "/memory", Description: "show notes and whether recall is on", Run: (*model).cmdMemory},
		{Name: "forget", Usage: "/forget <n>|all", Description: "drop a note", Run: (*model).cmdForget},
		{Name: "settings", Usage: "/settings", Description: "change and save your defaults", Run: (*model).cmdSettings},
		{Name: "provider", Usage: "/provider <name> [model]", Description: "switch model provider and save it", Args: providerOptions, Run: (*model).cmdProvider},
		{Name: "model", Usage: "/model <id>", Description: "switch model and save it", Args: modelOptions, Run: (*model).cmdModel},
		{Name: "models", Usage: "/models", Description: "list the provider's models and prices", Run: (*model).cmdModels},
		{Name: "usage", Usage: "/usage", Description: "show tokens, cost, rate limits and quota", Run: (*model).cmdUsage},
		{Name: "mode", Usage: "/mode <style>", Description: "set answer style and save it", Args: options("concise", "short and skimmable", "learning", "intuition first, then mechanics", "explanatory", "sections and tradeoffs", "oneliner", "one or two sentences"), Run: (*model).cmdMode},
		{Name: "depth", Usage: "/depth ultra-fast|fast|basic|advanced", Description: "set Tavily search depth", Args: options("ultra-fast", "quickest, least thorough", "fast", "the default", "basic", "slower, more thorough", "advanced", "slowest, costs 2 Tavily credits"), Run: (*model).cmdDepth},
		{Name: "results", Usage: "/results <1-20>", Description: "set how many search results the model reads", Run: (*model).cmdResults},
		{Name: "context", Usage: "/context [on|off]", Description: "show or toggle project context", Args: options("on", "use the detected stack", "off", "search without the stack"), Run: (*model).cmdContext},
		{Name: "full", Usage: "/full", Description: "toggle the full-screen reader (ctrl+o)", Run: func(m *model, _ []string) tea.Cmd { return m.toggleFullscreen() }},
		{Name: "copy", Usage: "/copy", Description: "copy the whole chat as markdown", Run: (*model).cmdCopy},
		{Name: "code", Usage: "/code", Description: "copy a code block from the last answer", Run: func(m *model, _ []string) tea.Cmd { return m.openCodePicker() }},
		{Name: "open", Usage: "/open <n>", Description: "open source n in the browser", Run: (*model).cmdOpen},
		{Name: "retry", Usage: "/retry", Description: "run the last question again", Run: func(m *model, _ []string) tea.Cmd { return m.retryLastTurn() }},
		{Name: "history", Usage: "/history <query>", Description: "search saved chats", Run: (*model).cmdHistory},
		{Name: "recent", Usage: "/recent [n]", Description: "show recent saved chats", Run: (*model).cmdRecent},
		{Name: "stats", Usage: "/stats", Description: "show history stats", Run: (*model).cmdStats},
		{Name: "clear-history", Usage: "/clear-history", Description: "delete all saved chats", Run: (*model).cmdClearHistory},
		{Name: "toggle", Usage: "/toggle", Description: "switch light and dark theme and save it", Run: (*model).cmdToggleTheme},
		{Name: "backend", Usage: "/backend ollama|openai", Description: "use the legacy ollama_* or openai_* settings", Args: options("ollama", "ollama_url and ollama_model", "openai", "openai_base_url and openai_model"), Run: (*model).cmdBackend},
		{Name: "show", Usage: "/show", Description: "show session settings", Run: (*model).cmdShow},
		{Name: "help", Usage: "/help", Description: "list commands and keys", Run: (*model).cmdHelp},
		{Name: "exit", Usage: "/exit", Description: "quit seek", Run: func(m *model, _ []string) tea.Cmd { return m.quit() }},
	}
}

var commandAliases = map[string]string{"status": "show", "quit": "exit", "fullscreen": "full", "threads": "chats", "fork": "side", "btw": "side"}

func lookupCommand(name string) (slashCommand, bool) {
	name = strings.ToLower(name)
	if alias, ok := commandAliases[name]; ok {
		name = alias
	}
	for _, command := range slashCommands() {
		if command.Name == name {
			return command, true
		}
	}
	return slashCommand{}, false
}

func (m *model) runSlashCommand(raw string) tea.Cmd {
	fields := strings.Fields(strings.TrimPrefix(strings.TrimSpace(raw), "/"))
	if len(fields) == 0 {
		return m.cmdHelp(nil)
	}
	command, ok := lookupCommand(fields[0])
	if !ok {
		return m.flash("Unknown command /"+fields[0]+". Try /help", "error")
	}
	return command.Run(m, fields[1:])
}

func (m *model) usage(command string) tea.Cmd {
	c, _ := lookupCommand(command)
	return m.flash("Usage: "+c.Usage, "error")
}

func (m *model) cmdResume(args []string) tea.Cmd {
	if m.historyStore == nil {
		return m.flash("History is off for this session", "error")
	}
	if len(args) > 1 {
		return m.usage("resume")
	}
	if len(args) == 1 {
		id, err := strconv.ParseInt(args[0], 10, 64)
		if err != nil || id <= 0 {
			return m.usage("resume")
		}
		records, err := loadResumeRecords(m.historyStore, id)
		if err != nil {
			return m.flash(err.Error(), "error")
		}
		return m.resumeHistoryRecords(records)
	}
	records, err := m.historyStore.ResumeCandidates(100, "")
	if err != nil {
		return m.flash("Could not list saved chats: "+err.Error(), "error")
	}
	m.resumeCandidates, m.resumeIndex = records, 0
	m.input.Blur()
	m.focus = focusResume
	return nil
}

func (m *model) resumeHistoryRecords(records []historypkg.SearchRecord) tea.Cmd {
	if len(records) == 0 {
		return m.flash("Nothing to resume", "warning")
	}
	if cmd := m.switchBlocked(); cmd != nil {
		return cmd
	}
	m.stashThread()
	m.openFreshThread(nil)
	workingDir, ctx := resolveSessionProjectContext(m.workingDir, &records[len(records)-1])
	m.workingDir = workingDir
	m.projectContext = cloneProjectContext(ctx)
	m.detectedProjectContext = cloneProjectContext(ctx)
	m.orchestrator.projectContext = m.projectContext
	m.loadHistoryRecords(records)
	label := "turn"
	if len(records) != 1 {
		label = "turns"
	}
	cmds := []tea.Cmd{m.flash(fmt.Sprintf("Resumed %d saved %s", len(records), label), "success")}
	m.focus = focusInput
	cmds = append(cmds, m.input.Focus())
	m.refreshReader(true)
	return tea.Batch(append(cmds, m.commitInline())...)
}

func providerOptions(*model) []suggestion {
	items := make([]suggestion, 0, len(llmpkg.Presets)+1)
	for _, preset := range llmpkg.Presets {
		detail := ""
		switch {
		case preset.Local:
			detail = "local"
		case preset.KeyFromEnv() != "":
			detail = "key in env"
		}
		items = append(items, suggestion{Title: preset.Name, Detail: detail, Value: preset.Name})
	}
	return append(items, suggestion{Title: llmpkg.CustomPreset, Detail: "base_url from config", Value: llmpkg.CustomPreset})
}

func modelOptions(m *model) []suggestion {
	if m.models == nil {
		return nil
	}
	items := make([]suggestion, 0, len(m.models))
	for _, info := range m.models {
		items = append(items, suggestion{Title: info.ID, Detail: info.PriceLabel(), Value: info.ID})
	}
	return items
}

// loadModels fetches the provider's model list once in the background.
func (m *model) loadModels(show bool) tea.Cmd {
	client, ok := m.llmProvider.(interface {
		Models(context.Context) ([]llmpkg.ModelInfo, error)
	})
	if !ok {
		return nil
	}
	if m.modelsLoading && !show {
		return nil
	}
	m.modelsLoading = true
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		models, err := client.Models(ctx)
		return modelsLoadedMsg{Models: models, Err: err, Show: show}
	}
}

func (m *model) cmdModels(args []string) tea.Cmd {
	if m.models != nil {
		return m.showOverlay(modelListMarkdown(m.models, activeModel(m.config)))
	}
	cmd := m.loadModels(true)
	if cmd == nil {
		return m.flash("This provider has no model list", "warning")
	}
	return tea.Batch(cmd, m.flash("Loading models", "success"))
}

func modelListMarkdown(models []llmpkg.ModelInfo, active string) string {
	var b strings.Builder
	b.WriteString("## Models\n\n")
	for _, info := range models {
		line := "- `" + info.ID + "`"
		if price := info.PriceLabel(); price != "" {
			line += " " + price
		}
		if info.ID == active {
			line += " (active)"
		}
		b.WriteString(line + "\n")
	}
	b.WriteString("\nSwitch with `/model <id>`.")
	return b.String()
}

func (m *model) cmdProvider(args []string) tea.Cmd {
	if len(args) == 0 || len(args) > 2 {
		return m.usage("provider")
	}
	name := strings.ToLower(args[0])
	if _, ok := llmpkg.LookupPreset(name); !ok && name != llmpkg.CustomPreset {
		return m.flash("Unknown provider "+name+". Try /provider and pick one", "error")
	}
	cfg := m.config
	cfg.Provider, cfg.Model, cfg.BaseURL = name, "", ""
	if len(args) == 2 {
		cfg.Model = args[1]
	}
	model := cfg.Model
	return m.applySessionConfig(cfg, "Provider set to "+name, func(file *Config) {
		file.Provider, file.Model, file.BaseURL, file.LLMBackend = name, model, "", ""
	})
}

func (m *model) cmdModel(args []string) tea.Cmd {
	if len(args) != 1 {
		return m.usage("model")
	}
	cfg := m.config
	cfg.Model = args[0]
	// The model is saved with the provider it belongs to, so a provider
	// picked with --provider or found from the environment does not leave
	// the saved model pointing at a different one next time.
	provider := cfg.resolveModel().Provider
	return m.applySessionConfig(cfg, "Model set to "+args[0], func(file *Config) {
		file.Model = args[0]
		if _, known := llmpkg.LookupPreset(provider); known && file.Provider != provider {
			file.Provider, file.BaseURL, file.LLMBackend = provider, "", ""
		}
	})
}

func (m *model) cmdBackend(args []string) tea.Cmd {
	if len(args) != 1 || (args[0] != "ollama" && args[0] != "openai") {
		return m.usage("backend")
	}
	cfg := m.config
	cfg.LLMBackend, cfg.Provider, cfg.Model = args[0], "", ""
	return m.applySessionConfig(cfg, "Backend set to "+args[0], nil)
}

func (m *model) cmdMode(args []string) tea.Cmd {
	if len(args) != 1 || !isValidOutputFormat(args[0]) {
		return m.usage("mode")
	}
	cfg := m.config
	cfg.OutputFormat = strings.ToLower(args[0])
	return m.applySessionConfig(cfg, "Answer style set to "+cfg.OutputFormat, func(file *Config) { file.OutputFormat = cfg.OutputFormat })
}

func (m *model) cmdDepth(args []string) tea.Cmd {
	if len(args) != 1 || searchpkg.NormalizeDepth(args[0]) == "" {
		return m.usage("depth")
	}
	cfg := m.config
	cfg.SearchDepth = searchpkg.NormalizeDepth(args[0])
	return m.applySessionConfig(cfg, "Search depth set to "+cfg.SearchDepth, nil)
}

func (m *model) cmdResults(args []string) tea.Cmd {
	if len(args) != 1 {
		return m.usage("results")
	}
	n, err := strconv.Atoi(args[0])
	if err != nil || n < 1 || n > 20 {
		return m.usage("results")
	}
	cfg := m.config
	cfg.MaxResults = n
	return m.applySessionConfig(cfg, fmt.Sprintf("Search results set to %d", n), nil)
}

// applySessionConfig rebuilds the providers for cfg. When persist is set,
// that one change is also written to the config file.
func (m *model) applySessionConfig(cfg Config, message string, persist func(*Config)) tea.Cmd {
	cfg.normalize()
	searchProvider, llmProvider, err := initProviders(cfg)
	if err != nil {
		return m.flash(err.Error(), "error")
	}
	kind := "success"
	if persist != nil {
		if err := updateConfigFile(ConfigPath(), persist); err != nil {
			message += ". Not saved: " + err.Error()
			kind = "warning"
		} else {
			message += " and saved"
		}
	}
	modelChanged := llmProvider.Name() != m.llmProvider.Name()
	m.config = cfg
	m.llmProvider = llmProvider
	m.orchestrator = NewOrchestrator(searchProvider, llmProvider, cfg.MaxResults, cfg.OutputFormat, m.projectContext)
	m.orchestrator.notes = m.notes
	if modelChanged {
		m.models = nil
		preconnect(llmProvider)
	}
	return m.flash(message, kind)
}

func (m *model) cmdToggleTheme(args []string) tea.Cmd {
	theme := "light"
	if resolveThemePreference(m.config.Theme) == "light" {
		theme = "dark"
	}
	m.config.Theme = theme
	m.applyThemeStyles()
	m.refreshReader(false)
	message, kind := "Theme set to "+theme+" and saved", "success"
	if err := updateConfigFile(ConfigPath(), func(file *Config) { file.Theme = theme }); err != nil {
		message, kind = "Theme set to "+theme+". Not saved: "+err.Error(), "warning"
	}
	return m.flash(message, kind)
}

func (m *model) cmdContext(args []string) tea.Cmd {
	switch {
	case len(args) == 0:
	case len(args) == 1 && strings.EqualFold(args[0], "off"):
		m.projectContext = nil
	case len(args) == 1 && strings.EqualFold(args[0], "on"):
		m.detectedProjectContext = cloneProjectContext(projectctx.DetectContext(m.workingDir))
		m.projectContext = cloneProjectContext(m.detectedProjectContext)
	default:
		return m.usage("context")
	}
	m.orchestrator.projectContext = m.projectContext
	return m.showOverlay(contextSummaryMarkdown(m.projectContext, m.detectedProjectContext))
}

func (m *model) cmdCopy(args []string) tea.Cmd {
	if len(m.turns) == 0 {
		return m.flash("Nothing to copy yet", "warning")
	}
	text := m.composeTranscript()
	return copyTextCmd(text, "chat", lineCount(text))
}

func (m *model) cmdOpen(args []string) tea.Cmd {
	idx := m.currentTurn()
	if idx < 0 || len(m.turns[idx].Sources) == 0 {
		return m.flash("No sources yet", "warning")
	}
	n := 1
	if len(args) == 1 {
		value, err := strconv.Atoi(strings.Trim(args[0], "[]"))
		if err != nil {
			return m.usage("open")
		}
		n = value
	}
	if n < 1 || n > len(m.turns[idx].Sources) {
		return m.flash(fmt.Sprintf("Pick a source from 1 to %d", len(m.turns[idx].Sources)), "error")
	}
	return openSourceCmd(m.turns[idx].Sources[n-1].URL, m.config.Browser)
}

func (m *model) cmdHistory(args []string) tea.Cmd {
	if len(args) == 0 {
		return m.usage("history")
	}
	if m.historyStore == nil {
		return m.flash("History is off for this session", "error")
	}
	records, err := m.historyStore.Search(strings.Join(args, " "), 10)
	if err != nil {
		return m.flash("History search failed: "+err.Error(), "error")
	}
	return m.showOverlay(historyRecordsMarkdown("History search", records))
}

func (m *model) cmdRecent(args []string) tea.Cmd {
	if m.historyStore == nil {
		return m.flash("History is off for this session", "error")
	}
	limit := 10
	if len(args) == 1 {
		value, err := strconv.Atoi(args[0])
		if err != nil || value <= 0 {
			return m.usage("recent")
		}
		limit = value
	} else if len(args) > 1 {
		return m.usage("recent")
	}
	records, err := m.historyStore.Recent(limit, "")
	if err != nil {
		return m.flash("Recent history failed: "+err.Error(), "error")
	}
	return m.showOverlay(historyRecordsMarkdown("Recent chats", records))
}

func (m *model) cmdStats(args []string) tea.Cmd {
	if m.historyStore == nil {
		return m.flash("History is off for this session", "error")
	}
	stats, err := m.historyStore.Stats()
	if err != nil {
		return m.flash("History stats failed: "+err.Error(), "error")
	}
	return m.showOverlay(historyStatsMarkdown(stats))
}

func (m *model) cmdClearHistory(args []string) tea.Cmd {
	if m.historyStore == nil {
		return m.flash("History is off for this session", "error")
	}
	deleted, err := m.historyStore.Clear()
	if err != nil {
		return m.flash("Clear history failed: "+err.Error(), "error")
	}
	forget := func(turns []Turn) {
		for i := range turns {
			turns[i].HistoryID = nil
		}
	}
	forget(m.turns)
	if m.side != nil {
		forget(m.side.turns)
	}
	for _, t := range m.threads {
		forget(t.turns)
		if t.side != nil {
			forget(t.side.turns)
		}
	}
	m.historyEpoch++
	return m.showOverlay(historyClearMarkdown(deleted))
}

func (m *model) cmdShow(args []string) tea.Cmd {
	return m.showOverlay(sessionStatusMarkdown(m.config, m.llmProvider.Name(), projectStackLabel(m.projectContext)))
}

func (m *model) cmdHelp(args []string) tea.Cmd {
	var b strings.Builder
	b.WriteString("## Commands\n\n| Command | |\n| --- | --- |\n")
	for _, command := range slashCommands() {
		fmt.Fprintf(&b, "| `%s` | %s |\n", command.Usage, command.Description)
	}
	b.WriteString("\n## Keys\n\n| Key | |\n| --- | --- |\n")
	for _, row := range [][2]string{
		{"enter", "ask, or ask next while an answer streams"},
		{"@[file]", "attach a local file"},
		{"↑ ↓", "earlier questions (ctrl+p ctrl+n in full screen)"},
		{"esc", "stop an answer, clear the input, or browse the answer in full screen"},
		{"ctrl+y", "copy the last answer"},
		{"ctrl+t", "switch chats"},
		{"ctrl+o", "full screen"},
		{"pgup pgdn", "scroll the answer in full screen"},
		{"tab", "list sources in full screen"},
		{"ctrl+r", "retry after an error"},
		{"ctrl+c", "stop an answer, clear the input, or quit"},
	} {
		fmt.Fprintf(&b, "| `%s` | %s |\n", row[0], row[1])
	}
	return m.showOverlay(b.String())
}

// showOverlay prints markdown to scrollback inline, or shows it in the
// reader in full screen until the next key.
func (m *model) showOverlay(markdown string) tea.Cmd {
	m.overlay = strings.TrimSpace(markdown)
	if m.fullscreen {
		m.refreshReader(false)
		m.reader.Top()
		return nil
	}
	width := m.inlineWidth()
	text := ui.RenderMarkdown(m.styles.Markdown, width, prepareMarkdownForRender(m.overlay))
	if m.printedAny {
		text = "\n" + text
	}
	m.printedAny = true
	return tea.Println(text)
}

// refreshSuggestions recomputes suggestions from the input text.
func (m *model) refreshSuggestions() {
	mode, key, items := m.computeSuggestions()
	if mode != m.suggest.mode || key != m.suggest.key {
		m.suggest.index = 0
	}
	m.suggest.mode, m.suggest.key, m.suggest.items = mode, key, items
	m.suggest.index = max(0, min(m.suggest.index, len(items)-1))
}

func (m *model) computeSuggestions() (suggestMode, string, []suggestion) {
	raw := m.input.Value()
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(trimmed, "/") {
		name, argPrefix, hasArg := parseSlashInput(raw)
		if hasArg {
			if command, ok := lookupCommand(name); ok && command.Args != nil {
				var items []suggestion
				prefix := strings.ToLower(argPrefix)
				for _, item := range command.Args(m) {
					if strings.Contains(strings.ToLower(item.Value), prefix) {
						items = append(items, item)
					}
				}
				if len(items) == 1 && strings.EqualFold(items[0].Value, argPrefix) {
					items = nil
				}
				return suggestArg, "arg:" + name + ":" + prefix, items
			}
		}
		if !strings.Contains(trimmed, " ") {
			query := strings.ToLower(strings.TrimPrefix(trimmed, "/"))
			// A name typed in full comes first, so "/mode" highlights /mode
			// and not /model, which is registered before it.
			var exact, prefixed, contains []suggestion
			for _, command := range slashCommands() {
				item := suggestion{Title: "/" + command.Name, Detail: command.Description, Value: command.Name}
				switch {
				case command.Name == query:
					exact = append(exact, item)
				case strings.HasPrefix(command.Name, query):
					prefixed = append(prefixed, item)
				case strings.Contains(command.Name, query):
					contains = append(contains, item)
				}
			}
			return suggestCommand, "cmd:" + query, append(append(exact, prefixed...), contains...)
		}
		return suggestNone, "", nil
	}
	completion, ok := activeAttachmentCompletion(raw, m.input.Position())
	if !ok {
		return suggestNone, "", nil
	}
	if !m.localFilesLoaded {
		m.localFiles, _ = listLocalFiles(m.workingDir)
		m.localFilesLoaded = true
	}
	prefix := strings.ToLower(filepath.ToSlash(strings.TrimSpace(completion.Prefix)))
	var prefixed, contains []suggestion
	for _, file := range m.localFiles {
		lower, base := strings.ToLower(file), strings.ToLower(filepath.Base(file))
		item := suggestion{Title: file, Value: file}
		switch {
		case prefix == "" || strings.HasPrefix(lower, prefix) || strings.HasPrefix(base, prefix):
			prefixed = append(prefixed, item)
		case strings.Contains(lower, prefix):
			contains = append(contains, item)
		}
	}
	return suggestFile, "file:" + prefix, append(prefixed, contains...)
}

// modelsNeeded starts the model list fetch once "/model " is typed.
func (m *model) modelsNeeded() tea.Cmd {
	if name, _, hasArg := parseSlashInput(m.input.Value()); hasArg && name == "model" && m.models == nil && !m.modelsLoading {
		return m.loadModels(false)
	}
	return nil
}

// completeBareCommand handles enter on a command that needs an argument
// and has none, such as "/model" or "/mode ". It leaves "/name " in the
// input with the command's choices listed, so the next enter picks one. It
// reports false when the input is anything else, and the command then runs.
func (m *model) completeBareCommand(query string) (tea.Cmd, bool) {
	fields := strings.Fields(strings.TrimPrefix(query, "/"))
	if len(fields) != 1 {
		return nil, false
	}
	command, ok := lookupCommand(fields[0])
	if !ok || command.Args == nil || !command.needsArg() {
		return nil, false
	}
	m.setInput("/" + fields[0] + " ")
	m.input.CursorEnd()
	load := m.modelsNeeded()
	if len(m.suggest.items) > 0 || load != nil || m.modelsLoading {
		return load, true
	}
	// Nothing to pick from: say what to type, without calling it an error.
	return m.flash("Usage: "+command.Usage, ""), true
}

func (m *model) moveSuggestion(delta int) {
	if n := len(m.suggest.items); n > 0 {
		m.suggest.index = (m.suggest.index + delta + n) % n
	}
}

// shouldAcceptOnEnter is true when enter would otherwise submit text that
// the highlighted suggestion completes.
func (m *model) shouldAcceptOnEnter() bool {
	if len(m.suggest.items) == 0 {
		return false
	}
	selected := m.suggest.items[m.suggest.index]
	switch m.suggest.mode {
	case suggestFile:
		return true
	case suggestCommand:
		typed := strings.TrimPrefix(strings.TrimSpace(m.input.Value()), "/")
		if command, ok := lookupCommand(typed); ok && command.Args == nil && strings.EqualFold(typed, command.Name) {
			return false
		}
		return !strings.EqualFold(typed, selected.Value)
	case suggestArg:
		_, prefix, _ := parseSlashInput(m.input.Value())
		return !strings.EqualFold(prefix, selected.Value)
	}
	return false
}

func (m *model) acceptSuggestion() {
	if len(m.suggest.items) == 0 {
		return
	}
	selected := m.suggest.items[m.suggest.index]
	switch m.suggest.mode {
	case suggestCommand:
		m.input.SetValue("/" + selected.Value + " ")
		m.input.CursorEnd()
	case suggestArg:
		name, _, _ := parseSlashInput(m.input.Value())
		m.input.SetValue("/" + name + " " + selected.Value)
		m.input.CursorEnd()
	case suggestFile:
		completion, ok := activeAttachmentCompletion(m.input.Value(), m.input.Position())
		if !ok {
			return
		}
		next, cursor := insertAttachmentValue(m.input.Value(), completion, selected.Value)
		m.input.SetValue(next)
		m.input.SetCursor(cursor)
	}
	m.refreshSuggestions()
}

// parseSlashInput splits "/name arg" the way strings.Fields does for
// runSlashCommand, and reports the argument typed so far. hasArg is true
// when the name is followed by whitespace and at most one argument word.
func parseSlashInput(raw string) (command string, argPrefix string, hasArg bool) {
	rest, ok := strings.CutPrefix(strings.TrimLeftFunc(raw, unicode.IsSpace), "/")
	if !ok {
		return "", "", false
	}
	fields := strings.Fields(rest)
	if len(fields) == 0 {
		return "", "", false
	}
	command = strings.ToLower(fields[0])
	last, _ := utf8.DecodeLastRuneInString(rest)
	trailingSpace := unicode.IsSpace(last)
	switch {
	case len(fields) == 1 && trailingSpace:
		return command, "", true
	case len(fields) == 2 && !trailingSpace:
		return command, fields[1], true
	}
	return command, "", false
}
