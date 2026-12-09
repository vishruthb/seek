// All copy for the docs page lives in this file. Wrap code in backticks
// (`seek --setup`) to render it in the mono font, in paragraphs, list items
// and table cells alike.

import {
  context,
  heroReader,
  installCommand,
  pipe,
  providerSection,
  scrollback,
  settings,
  shots,
  sourceBuild,
  usage,
  type Recording,
  type TermWindow,
} from "@/content/site";

export type FlowStep = {
  title: string;
  text: string;
};

export type DocBlock =
  | { type: "p"; text: string }
  | { type: "h3"; id: string; text: string }
  // copy: put on the clipboard in place of `code`. See CodeBlock.
  | { type: "code"; code: string; copy?: string }
  | { type: "list"; items: string[] }
  | { type: "table"; head: string[]; rows: string[][] }
  // rows: fixed height in terminal rows, for windows that pin a footer.
  | { type: "window"; window: TermWindow; rows?: number }
  // A recorded session, in a terminal window.
  | { type: "video"; title: string; recording: Recording }
  // Steps that happen in order, drawn as a row of joined boxes.
  | { type: "flow"; label: string; steps: FlowStep[] };

export type DocSection = {
  id: string;
  title: string;
  blocks: DocBlock[];
};

export const docsMeta = {
  title: "Seek docs",
  description:
    "How to install, set up and use Seek: asking questions, piping errors, attaching files, model providers, web search, history, commands, keys, flags and the config file.",
  heading: "Docs",
  lede: "Seek searches the web from your terminal and answers with the model you choose.",
  tocLabel: "On this page",
  copy: { idle: "Copy page as Markdown", done: "Copied" },
};

const p = (text: string): DocBlock => ({ type: "p", text });
const h3 = (id: string, text: string): DocBlock => ({ type: "h3", id, text });
const code = (text: string, copy?: string): DocBlock => ({ type: "code", code: text, copy });
const list = (...items: string[]): DocBlock => ({ type: "list", items });
const table = (head: string[], ...rows: string[][]): DocBlock => ({ type: "table", head, rows });
const shot = (window: TermWindow, rows?: number): DocBlock => ({ type: "window", window, rows });

export const docs: DocSection[] = [
  {
    id: "install",
    title: "Install",
    blocks: [
      code(installCommand),
      p("The script downloads the latest release for macOS or Linux (amd64 or arm64), checks it against the release checksums and puts the binary at `~/.local/bin/seek`. If `seek` is not found afterwards, add `~/.local/bin` to your `PATH`."),
      p("To build from source instead, with Go installed:"),
      code(sourceBuild.code, sourceBuild.copy),
      table(
        ["Command", "What it does"],
        ["`seek --update`", "Installs the latest release over the current binary"],
        ["`seek --version`", "Prints the version, commit and build date"],
      ),
      p("Seek checks for a new release once an hour and tells you when one is out, on start and again when you quit. It is one binary with no background services."),
    ],
  },
  {
    id: "setup",
    title: "Set up",
    blocks: [
      p("The quickest start is to export a key for any provider. Seek uses the first provider whose key it finds in your environment."),
      code('export OPENROUTER_API_KEY="sk-or-..."   # free models through openrouter/free\nexport TAVILY_API_KEY="tvly-..."        # optional: web search and sources\nseek "how do I read a file line by line in go"'),
      list(
        "Without a Tavily key, Seek answers from the model alone and says so.",
        "With no provider key at all, Seek uses a local Ollama at `localhost:11434`.",
      ),
      h3("setup-wizard", "The setup wizard"),
      p("`seek --setup` asks for a provider, its key, a model, a Tavily key, a search depth and an answer style, then writes `~/.config/seek/config.toml`. It lists the provider's models as you choose, with prices where the provider reports them. Press `enter` to keep a value."),
      code("seek --setup"),
      h3("settings", "Settings inside Seek"),
      p("`/settings` opens a panel of your saved defaults. Move with `j` and `k`, change a choice with `←` and `→`, and press `enter` to edit a text value. Each change is saved as you make it. Keys are typed masked and never shown."),
      { type: "window", window: settings.window },
    ],
  },
  {
    id: "ask",
    title: "Ask a question",
    blocks: [
      code('seek "what is a transformer in ML?"\nseek --format learning "how does QUIC differ from TCP?"\nseek'),
      p("With a question, Seek searches and answers straight away. With none, it opens the input. Each answer cites its sources as `[1]`, `[2]` and lists them underneath."),
      h3("how", "How an answer is made"),
      {
        type: "flow",
        label: "How an answer is made",
        steps: [
          { title: "Your question", text: "Sent with your detected stack and any files you attach." },
          { title: "Web search", text: "Tavily returns the top results, 5 by default." },
          { title: "Your model", text: "Reads the results and writes an answer that cites them." },
          { title: "Your terminal", text: "The answer and its sources print into your scrollback." },
        ],
      },
      h3("project-context", "Project context"),
      p("If Seek finds a project manifest in the current directory or a parent (`go.mod`, `package.json`, `Cargo.toml` and others), it adds your language and framework to the search and tells the model which stack you use. `/context` shows what it detected. `/context off` turns it off for the session."),
      shot(context.window, 10),
      h3("answer-styles", "Answer styles"),
      table(
        ["Style", "What you get"],
        ["`concise`", "Short and skimmable. The default."],
        ["`learning`", "Intuition first, then mechanics, then a takeaway"],
        ["`explanatory`", "Sections, tradeoffs and examples"],
        ["`oneliner`", "One or two sentences"],
      ),
      p("Pick one for a single run with `--format`, or save it with `/mode <style>`."),
      h3("follow-ups", "Follow-ups"),
      p("Type below an answer to ask a follow-up. Seek sends the earlier questions and answers of the chat to the model, up to 10 turns back, and runs a new web search for the new question. A short follow-up such as \"what about python?\" is searched together with the question before it."),
      p("A follow-up that only reshapes the last answer, such as \"make that shorter\", \"summarize\" or \"put this as a table\", skips the search and reuses that answer's sources. The status line says so. `/retry` runs the question again with a new search."),
      shot(shots.reuse),
      list(
        "Press `enter` while an answer is being written and the question goes next.",
        "`esc` stops an answer that is still being written. The part already written stays.",
        "`↑` in an empty input brings back earlier questions, from this session and saved ones.",
        "`ctrl+r` retries after an error.",
      ),
      h3("chats", "Chats and side chats"),
      list(
        "`/new` starts a chat with no earlier context and keeps the open one.",
        "`/side <question>` starts a side chat that carries everything said so far. `/back` returns to the chat it came from.",
        "`ctrl+t` lists the session's chats. `enter` opens one, `n` starts a chat, `s` starts a side chat and `x` closes one.",
      ),
      h3("memory", "Memory"),
      p("`/remember <note>` keeps a note that goes with every question, such as `/remember I use fish and pnpm`. `/memory` lists notes and `/forget <n>` drops one. They are in `~/.config/seek/memory.md`."),
      p("When a question matches an earlier saved chat, that answer goes with it as context, and the answer lists it under its sources. Recall in `/settings` turns this off."),
    ],
  },
  {
    id: "reader",
    title: "Inline and full screen",
    blocks: [
      p("By default Seek runs inline. The question, the answer and its sources print into your terminal's scrollback as they finish, and the input stays at the bottom. Everything is still there after you quit."),
      { type: "video", title: scrollback.title, recording: scrollback.recording },
      p("Press `ctrl+o` for full screen, and again to go back. To start there, run `seek --fullscreen` or set Start in to `fullscreen` in `/settings`."),
      { type: "window", window: heroReader, rows: 22 },
      p("The input stays ready for the next question. `↑`, `↓`, `pgup` and `pgdn` scroll the answer, and `tab` moves to the sources list. On an empty input, `esc` switches to single-letter keys: `j` and `k` scroll, `/` finds text and `y` copies. Every key is listed under Keyboard."),
    ],
  },
  {
    id: "pipe",
    title: "Pipe errors in",
    blocks: [
      p("Pipe any command's output into Seek. It extracts the error, searches with your project context and explains the fix. Add a question to steer it."),
      shot(pipe.window),
      code('cargo build 2>&1 | seek\ngo test ./... 2>&1 | seek\nkubectl get pods 2>&1 | seek "why is my pod in CrashLoopBackOff"'),
      p("If Seek's own output is piped or redirected too, it prints plain markdown instead of opening the interface:"),
      code("cargo build 2>&1 | seek > fix.md"),
      h3("last-error", "Explain the last failed command"),
      p("`seek --last-error` reruns your last failed command and explains its output. It needs a shell hook that records the command. Seek only runs the recorded file if you own it and no one else can write to it. For zsh:"),
      code('seek_capture_error() {\n    local exit_code=$?\n    if [[ $exit_code -ne 0 ]]; then\n        fc -ln -1 > "${TMPDIR:-/tmp}/seek_last_cmd_${USER}.txt" 2>/dev/null\n    fi\n    return $exit_code\n}\nprecmd_functions+=(seek_capture_error)'),
      p("For bash, define the same function and add this line:"),
      code('PROMPT_COMMAND="seek_capture_error; $PROMPT_COMMAND"'),
    ],
  },
  {
    id: "attach",
    title: "Attach files",
    blocks: [
      code("explain @[app.go]\ncompare @[internal/server.go] and @[internal/router.go]"),
      p("Type `@[` and Seek suggests files from the current directory. Pick one with `↑`, `↓` and `tab`."),
      shot(shots.attach),
      list(
        "Files are read on your machine and sent to your model provider with that question. They are not sent to Tavily.",
        "A file must be inside the current directory and be UTF-8 text.",
        "Seek sends the first 24 KB of each file and at most 96 KB across all files in one question.",
      ),
    ],
  },
  {
    id: "providers",
    title: "Models and providers",
    blocks: [
      p("Seek works with these providers. Set one with `--provider`, `/provider` or the config file. A provider with no default model needs you to pick one."),
      table(
        ["Provider", "Key variable", "Default model"],
        ["`openrouter`", "`OPENROUTER_API_KEY`", "`openrouter/free`"],
        ["`groq`", "`GROQ_API_KEY`", "pick one"],
        ["`cerebras`", "`CEREBRAS_API_KEY`", "pick one"],
        ["`together`", "`TOGETHER_API_KEY`", "pick one"],
        ["`fireworks`", "`FIREWORKS_API_KEY`", "pick one"],
        ["`deepinfra`", "`DEEPINFRA_API_KEY`", "pick one"],
        ["`huggingface`", "`HF_TOKEN`", "pick one"],
        ["`nvidia`", "`NVIDIA_API_KEY`", "pick one"],
        ["`sambanova`", "`SAMBANOVA_API_KEY`", "pick one"],
        ["`novita`", "`NOVITA_API_KEY`", "pick one"],
        ["`hyperbolic`", "`HYPERBOLIC_API_KEY`", "pick one"],
        ["`mistral`", "`MISTRAL_API_KEY`", "pick one"],
        ["`deepseek`", "`DEEPSEEK_API_KEY`", "pick one"],
        ["`xai`", "`XAI_API_KEY`", "pick one"],
        ["`openai`", "`OPENAI_API_KEY`", "pick one"],
        ["`anthropic`", "`ANTHROPIC_API_KEY`", "`claude-sonnet-5-5`"],
        ["`ollama`", "none", "`llama3.1:8b`"],
        ["`lmstudio`, `llamacpp`, `vllm`", "none", "pick one"],
        ["`custom`", "`SEEK_API_KEY`", "set `base_url` and `model`"],
      ),
      h3("choose-model", "Choose a model"),
      p("`/model` lists the provider's models as you type, and `/models` prints the whole list. Both show `free` or the price per million tokens where the provider reports one, cheapest first. From the shell, `seek --models` prints the same list."),
      { type: "window", window: providerSection.window, rows: 10 },
      list(
        "`/provider <name> [model]` and `/model <id>` switch and save your choice.",
        "`--provider` and `--model` apply to one run only.",
      ),
      h3("keys", "Where API keys live"),
      p("A key comes from the provider's env var or from `[keys]` in the config file, one entry per provider. The env var wins. A key is only ever sent to its own provider, so switching providers never sends one provider's key to another."),
      code('provider = "openrouter"\nmodel = "openrouter/free"\n\n[keys]\nopenrouter = "sk-or-..."\ngroq = "gsk_..."'),
      h3("local-models", "Local and custom endpoints"),
      p("Ollama, LM Studio, llama.cpp and vLLM run on your machine and need no key. A server on your machine or private network (localhost, LAN, `*.local`, Tailscale) can use plain `http`. Everything else needs `https`."),
      p("For any other OpenAI-compatible API, set `provider = \"custom\"`, `base_url` and `model`, and put the key in `SEEK_API_KEY`."),
    ],
  },
  {
    id: "search",
    title: "Web search",
    blocks: [
      p("Seek searches with Tavily. Get a key at tavily.com, then set `TAVILY_API_KEY` or add it in `/settings`. A deeper search is slower and more thorough:"),
      table(
        ["Depth", "Speed", "Tavily credits"],
        ["`ultra-fast`", "Quickest, least thorough", "1"],
        ["`fast`", "The default", "1"],
        ["`basic`", "Slower, more thorough", "1"],
        ["`advanced`", "Slowest", "2"],
      ),
      list(
        "`/depth <name>` or `--depth <name>` sets the depth. Typing `/depth` and a space lists the four.",
        "`/results <1-20>` or `--results <n>` sets how many results the model reads. The default is 5.",
      ),
      shot(shots.depth),
    ],
  },
  {
    id: "usage",
    title: "Usage and quota",
    blocks: [
      p("`/usage` shows what your provider reports: tokens and cost for this session, your rate limits, and account quota where the provider has an endpoint for it."),
      { type: "window", window: usage.window, rows: 24 },
      table(
        ["Provider", "What it reports"],
        ["OpenRouter", "Tokens, cost, free requests left today, plan, spend, credits and key expiry"],
        ["Anthropic", "Tokens and rate limits"],
        ["Other hosted providers", "Tokens and rate limits, when they send them"],
        ["Local models", "Tokens, when the server sends them"],
      ),
      p("A free model can be rate limited even when your own quota is fine, because its capacity is shared between every user. Seek names the host that refused the request. Wait a moment, or switch with `/model`."),
    ],
  },
  {
    id: "history",
    title: "History",
    blocks: [
      p("Seek saves every answer to a SQLite database at `~/.config/seek/history.db`."),
      code('seek --history "tcp handshake"   # search saved answers\nseek --recent                    # the latest answers\nseek --recent 20 --project .     # the latest 20 from this project\nseek --stats                     # totals\nseek --resume                    # pick a saved chat to continue\nseek --resume <id>               # continue one chat\nseek --open <id>                 # view one saved answer'),
      list(
        "Inside Seek, `/history <query>`, `/recent [n]`, `/stats` and `/resume [id]` do the same. `/resume` with no id lists your saved chats.",
        "`seek --clear-history` or `/clear-history` deletes all saved chats.",
        "To stop saving, turn History off in `/settings` or set `history_enabled = false`.",
      ),
      shot(shots.resume),
    ],
  },
  {
    id: "commands",
    title: "Commands",
    blocks: [
      p("Type `/` in the input to see every command with suggestions for its arguments."),
      shot(shots.commands),
      table(
        ["Command", "What it does"],
        ["`/new`", "Start a new chat and keep this one"],
        ["`/side [question]`", "Start a side chat that carries this chat's context"],
        ["`/back`", "Return from a side chat, or to the last chat"],
        ["`/chats`", "Switch between the session's chats, same as `ctrl+t`"],
        ["`/remember <note>`", "Keep a note that goes with every question"],
        ["`/memory`", "Show notes and whether recall is on"],
        ["`/forget <n>|all`", "Drop a note"],
        ["`/resume [id]`", "Continue a saved chat"],
        ["`/settings`", "Change and save your defaults"],
        ["`/provider <name> [model]`", "Switch model provider and save it"],
        ["`/model <id>`", "Switch model and save it"],
        ["`/models`", "List the provider's models and prices"],
        ["`/usage`", "Show tokens, cost, rate limits and quota"],
        ["`/mode <style>`", "Set the answer style and save it"],
        ["`/depth <name>`", "Set the search depth for this session"],
        ["`/results <1-20>`", "Set how many search results the model reads"],
        ["`/context [on|off]`", "Show or toggle project context"],
        ["`/full`", "Toggle the full-screen reader, same as `ctrl+o`"],
        ["`/copy`", "Copy the whole chat as markdown"],
        ["`/code`", "Copy a code block from the last answer"],
        ["`/open <n>`", "Open source n in the browser"],
        ["`/retry`", "Run the last question again, with a new search"],
        ["`/history <query>`", "Search saved chats"],
        ["`/recent [n]`", "Show recent saved chats"],
        ["`/stats`", "Show history stats"],
        ["`/clear-history`", "Delete all saved chats"],
        ["`/toggle`", "Switch between light and dark and save it"],
        ["`/show`", "Show the session's settings"],
        ["`/help`", "List commands and keys"],
        ["`/exit`", "Quit Seek"],
      ),
      p("`/status`, `/quit`, `/fullscreen`, `/threads` and `/fork` are other names for `/show`, `/exit`, `/full`, `/chats` and `/side`. `/backend ollama|openai` switches to the older `ollama_*` or `openai_*` settings in configs that still use them."),
    ],
  },
  {
    id: "keys-reference",
    title: "Keyboard",
    blocks: [
      h3("keys-everywhere", "Inline and full screen"),
      table(
        ["Key", "Inline", "Full screen"],
        ["`enter`", "Ask, or ask next while an answer is written", "Ask, or ask next while an answer is written"],
        ["`↑` / `↓`", "Earlier questions", "Scroll"],
        ["`ctrl+p` / `ctrl+n`", "Earlier questions", "Earlier questions"],
        ["`pgup` / `pgdn`", "—", "Scroll a page"],
        ["`tab`", "—", "Open the sources list"],
        ["`esc`", "Stop an answer, or clear the input", "Stop an answer, clear the input, or browse the answer"],
        ["`ctrl+t`", "Switch chats", "Switch chats"],
        ["`ctrl+y`", "Copy the last answer", "Copy the last answer"],
        ["`ctrl+o`", "Full screen", "Back to inline"],
        ["`ctrl+r`", "Retry after an error", "Retry after an error"],
        ["`ctrl+l`", "Redraw the screen", "Redraw the screen"],
        ["`ctrl+c`", "Stop an answer, clear the input, or quit", "Stop an answer, clear the input, or quit"],
      ),
      h3("keys-reader", "Browsing an answer"),
      p("In full screen, `esc` on an empty input switches to these keys. Any other letter goes back to the input and is typed there."),
      table(
        ["Key", "What it does"],
        ["`j` / `k`", "Scroll a line"],
        ["`d` / `u`", "Scroll a page down or up"],
        ["`g` / `G`", "Jump to the top or the bottom"],
        ["`/`", "Find in the answer, then `n` and `N` for the next and previous match"],
        ["`tab`", "Switch to the sources list"],
        ["`esc` / `f`", "Back to the input"],
        ["`y` / `Y`", "Copy the answer, or pick a code block to copy"],
        ["`p`", "Print the chat to your terminal when you quit, on or off"],
        ["`r`", "Retry after an error"],
        ["`q`", "Back to inline, or quit when Seek started in full screen"],
      ),
      h3("keys-sources", "The sources list"),
      table(
        ["Key", "What it does"],
        ["`j` / `k`", "Move the selection"],
        ["`enter` / `o`", "Open the source in your browser"],
        ["`y`", "Copy the source's URL"],
        ["`tab` / `esc`", "Go back"],
      ),
      h3("keys-chats", "The chat list"),
      table(
        ["Key", "What it does"],
        ["`j` / `k`", "Move the selection"],
        ["`enter`", "Open the chat"],
        ["`n` / `s`", "Start a chat, or a side chat"],
        ["`x`", "Close the chat; saved turns stay in history"],
        ["`esc`", "Go back"],
      ),
      h3("keys-input", "The input"),
      table(
        ["Key", "What it does"],
        ["`@[`", "Suggest a local file to attach"],
        ["`/`", "Suggest a command"],
        ["`↑` / `↓`", "Pick a suggestion"],
        ["`tab`", "Complete the picked suggestion"],
      ),
    ],
  },
  {
    id: "flags",
    title: "Command-line flags",
    blocks: [
      table(
        ["Flag", "What it does"],
        ["`--provider <name>`", "Use a model provider for this run"],
        ["`--model <id>`", "Use a model for this run"],
        ["`--models`", "List the provider's models, with prices where reported"],
        ["`--format <style>`", "Answer style: `concise`, `learning`, `explanatory` or `oneliner`"],
        ["`--depth <name>`", "Search depth: `ultra-fast`, `fast`, `basic` or `advanced`"],
        ["`--results <n>`", "How many search results the model reads"],
        ["`--inline`", "Answer inline, into your scrollback"],
        ["`--fullscreen`", "Open the full-screen reader"],
        ["`--last-error`", "Rerun the last failed command and explain its output"],
        ["`--history <query>`", "Search saved answers"],
        ["`--recent [n]`", "Print recent answers"],
        ["`--project <dir>`", "Limit `--recent` and `--resume` to one project"],
        ["`--stats`", "Print history totals"],
        ["`--resume [id]`", "Continue a saved chat"],
        ["`--open <id>`", "View one saved answer"],
        ["`--clear-history`", "Delete all saved chats"],
        ["`--setup`", "Run the setup wizard"],
        ["`--config`", "Print the config file's path"],
        ["`--update`", "Install the latest release"],
        ["`--version`", "Print the version"],
      ),
    ],
  },
  {
    id: "config",
    title: "Config file",
    blocks: [
      p("The config file is `~/.config/seek/config.toml`. `seek --config` prints its path. `seek --setup` and `/settings` write it for you, and you can edit it by hand."),
      table(
        ["Key", "Values", "Default"],
        ["`provider`", "A provider name, or empty to use the first one whose key is in your environment", "empty"],
        ["`model`", "A model id, or empty for the provider's default", "empty"],
        ["`base_url`", "Only for `custom`, or a local server on another port", "empty"],
        ["`tavily_api_key`", "Your Tavily key", "empty"],
        ["`search_depth`", "`ultra-fast`, `fast`, `basic` or `advanced`", "`fast`"],
        ["`max_results`", "1 to 20", "5"],
        ["`output_format`", "`concise`, `learning`, `explanatory` or `oneliner`", "`concise`"],
        ["`theme`", "`auto`, `dark` or `light`", "`auto`"],
        ["`display`", "`inline` or `fullscreen`", "`inline`"],
        ["`print_on_exit`", "In full screen, print the chat when you quit", "`false`"],
        ["`browser`", "Command that opens sources, or empty for the system default", "empty"],
        ["`max_turns`", "Earlier turns sent with a follow-up", "10"],
        ["`history_enabled`", "Save answers to the history database", "`true`"],
        ["`memory`", "Send matching earlier chats along as context", "`true`"],
        ["`[keys]`", "One API key per provider name", "empty"],
      ),
      h3("env", "Environment variables"),
      p("These override the config file for the shell they are set in."),
      table(
        ["Variable", "Overrides"],
        ["`SEEK_PROVIDER`", "`provider`"],
        ["`SEEK_MODEL`", "`model`"],
        ["`SEEK_BASE_URL`", "`base_url`"],
        ["`SEEK_API_KEY`", "The key for a `custom` provider"],
        ["`TAVILY_API_KEY`", "`tavily_api_key`"],
        ["`SEEK_FORMAT`", "`output_format`"],
        ["`SEEK_THEME`", "`theme`"],
        ["`SEEK_DISPLAY`", "`display`"],
        ["`SEEK_HISTORY_ENABLED`", "`history_enabled`"],
        ["`OLLAMA_HOST`", "The address of a local Ollama"],
      ),
      p("Each provider's own key variable, such as `OPENROUTER_API_KEY`, overrides its entry under `[keys]`. Older configs that use `llm_backend`, `openai_*` and `ollama_*` keep working."),
    ],
  },
  {
    id: "privacy",
    title: "Privacy",
    blocks: [
      list(
        "Search queries go to Tavily when a Tavily key is set.",
        "Search results and the files you attach with `@[...]` go to your model provider for that question.",
        "Use a local model if you want the answer step to stay on your machine.",
        "Notes you keep with `/remember`, and earlier chats that Seek recalls, go to your model provider with the question.",
        "History and notes stay on your machine, in `~/.config/seek/history.db` and `~/.config/seek/memory.md`.",
        "The config file is readable only by you.",
      ),
    ],
  },
  {
    id: "troubleshooting",
    title: "Troubleshooting",
    blocks: [
      table(
        ["What you see", "What to do"],
        ["`seek: command not found`", "Add `~/.local/bin` to your `PATH` and open a new shell"],
        ["No API key set for a provider", "Export its key variable, or add the key under Provider key in `/settings`"],
        ["A provider rejected the API key", "Check the key under `[keys]` in the config, or the env var that overrides it"],
        ["A model is rate limited", "Wait a moment and press `ctrl+r`, or switch with `/model`"],
        ["Cannot connect to Ollama", "Start it with `ollama serve`, or switch with `/provider`"],
        ["No sources under an answer", "Add a Tavily key. Without one, Seek answers from the model alone"],
        ["An unknown model id", "Run `/models` and pick one from the list"],
      ),
    ],
  },
];
