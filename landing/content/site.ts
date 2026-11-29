// All visible copy and data for the landing page lives in this file.
// Edit strings here; the components only handle layout.
// In any `text`, `note` or `action` string, wrap code in backticks
// (`seek --setup`) to render it in the mono font.

export type Link = {
  label: string;
  href: string;
};

const repo = "https://github.com/vishruthb/seek";

export const links = {
  github: repo,
  docs: `${repo}#readme`,
  license: `${repo}/blob/main/LICENSE`,
} as const;

export const meta = {
  title: "seek | Search the web from your terminal",
  description:
    "seek is a terminal search app. It detects your project stack, attaches local files with @[file], saves history locally, and answers with the model provider you choose.",
  ogDescription:
    "Search the web from your terminal with your project as context.",
  url: "https://seekcli.vercel.app/",
};

export const nav = {
  wordmark: "seek",
  links: [
    { label: "Install", href: "#install" },
    { label: "Docs", href: links.docs },
  ] satisfies Link[],
  githubLabel: "seek on GitHub",
};

export const installCommand =
  "curl -fsSL https://seekcli.vercel.app/install.sh | sh";

export const copyButton = {
  idle: "Copy",
  done: "Copied",
  ariaLabel: "Copy command",
};

export const hero = {
  headline: "Search the web from your terminal with your project as context.",
  lede: "seek detects your stack, reads the files you attach with `@[file]`, and streams a cited answer from the model you choose into your scrollback.",
  primary: { label: "Install", href: "#install" } satisfies Link,
  secondary: { label: "View on GitHub", href: links.github } satisfies Link,
};

// Terminal mockup in the hero. Each line is an array of spans.
// An empty array is a blank line. Tones map to a few muted colors.
export type TerminalTone =
  | "default"
  | "strong"
  | "mute"
  | "command"
  | "string"
  | "cite";

export type TerminalSpan = {
  text: string;
  tone: TerminalTone;
};

export type TerminalLine = TerminalSpan[];

export const terminalLabel = "Example seek session";

// Taken from a real inline session (openrouter/free, no Tavily key set).
export const terminalLines: TerminalLine[] = [
  [
    { text: "~/work/api $ ", tone: "mute" },
    { text: "seek ", tone: "command" },
    { text: '"what is a goroutine leak and how do I find one?"', tone: "string" },
  ],
  [
    { text: "› ", tone: "command" },
    { text: "what is a goroutine leak and how do I find one?", tone: "strong" },
  ],
  [],
  [
    { text: "A ", tone: "default" },
    { text: "goroutine leak", tone: "strong" },
    { text: " is when goroutines stay blocked after they should have exited, so ", tone: "default" },
    { text: "runtime.NumGoroutine()", tone: "string" },
    { text: " keeps growing.", tone: "default" },
  ],
  [],
  [{ text: "Short list to find one:", tone: "default" }],
  [],
  [
    { text: "1. ", tone: "mute" },
    { text: "Baseline: capture ", tone: "default" },
    { text: "runtime.NumGoroutine()", tone: "string" },
    { text: " before and after load.", tone: "default" },
  ],
  [
    { text: "2. ", tone: "mute" },
    { text: "Dump: use ", tone: "default" },
    { text: 'pprof.Lookup("goroutine").WriteTo', tone: "string" },
    { text: ".", tone: "default" },
  ],
  [
    { text: "3. ", tone: "mute" },
    { text: "Inspect: run ", tone: "default" },
    { text: "go tool pprof", tone: "string" },
    { text: " and look for blocking stacks.", tone: "default" },
  ],
  [
    { text: "4. ", tone: "mute" },
    { text: "Test: use ", tone: "default" },
    { text: "go.uber.org/goleak", tone: "string" },
    { text: " in integration tests.", tone: "default" },
  ],
  [],
  [
    { text: "› ", tone: "command" },
    { text: "Ask anything", tone: "mute" },
  ],
  [{ text: "ctrl+o full screen  openrouter/free  go/chi", tone: "mute" }],
];

export type Feature = {
  title: string;
  text: string;
};

export const features = {
  heading: "What seek does",
  items: [
    {
      title: "Project-aware by default",
      text: "seek reads `go.mod`, `package.json`, `Cargo.toml` and other manifests to detect your stack, then tailors searches and answers to it.",
    },
    {
      title: "Attach local files inline",
      text: "Type `@[` and seek suggests files from the current directory. seek reads attached files locally and sends them to your model with the search results.",
    },
    {
      title: "Pipe errors in",
      text: "Run `cargo build 2>&1 | seek` and seek extracts the error, searches with your project context, and explains the fix.",
    },
    {
      title: "Local history",
      text: "seek saves every answer to a local SQLite database with full-text search. Reopen a past chat with `seek --resume`.",
    },
    {
      title: "Inline or full screen",
      text: "Answers print into your scrollback, so they stay after you quit. `ctrl+o` opens a full-screen reader with sources and find.",
    },
    {
      title: "Any model provider",
      text: "Use your own key with OpenRouter, Groq, Cerebras, Hugging Face and more, or a local model. Switch mid-session with `/provider` and `/model`.",
    },
  ] satisfies Feature[],
};

// Model providers with a preset in llm/providers.go. Add names to this array.
export const providers: string[] = [
  "OpenRouter",
  "Groq",
  "Cerebras",
  "Together",
  "Fireworks",
  "DeepInfra",
  "Hugging Face",
  "NVIDIA",
  "SambaNova",
  "Novita",
  "Hyperbolic",
  "Mistral",
  "DeepSeek",
  "xAI",
  "OpenAI",
  "Ollama",
  "LM Studio",
  "llama.cpp",
  "vLLM",
  "any OpenAI-compatible API",
];

export const providersSection = {
  heading: "Model providers",
  note: "Export a provider key such as `OPENROUTER_API_KEY` and seek uses it, or pick one in `seek --setup`. `seek --models` lists free models first. Web search runs on Tavily; without a Tavily key, seek answers from the model alone.",
};

export type KeyRow = {
  key: string;
  action: string;
};

export type KeyGroup = {
  name: string;
  rows: KeyRow[];
};

export const keybindings = {
  heading: "Keybindings",
  keyColumn: "Key",
  actionColumn: "Action",
  groups: [
    {
      name: "Inline",
      rows: [
        { key: "enter", action: "Ask, or ask a follow-up" },
        { key: "↑", action: "Edit the last question" },
        { key: "esc", action: "Stop an answer or clear the input" },
        { key: "ctrl+o", action: "Open the full-screen reader" },
        { key: "ctrl+r", action: "Retry after an error" },
        { key: "ctrl+c", action: "Quit" },
      ],
    },
    {
      name: "Full screen",
      rows: [
        { key: "j / k", action: "Scroll the answer" },
        { key: "tab", action: "Switch to sources" },
        { key: "f", action: "Ask a follow-up" },
        { key: "/", action: "Find in the answer" },
        { key: "y / Y", action: "Copy the answer or a code block" },
        { key: "q", action: "Back to inline" },
      ],
    },
    {
      name: "Sources",
      rows: [
        { key: "j / k", action: "Move selection" },
        { key: "enter / o", action: "Open selected source" },
        { key: "y", action: "Copy selected source URL" },
        { key: "tab", action: "Return to the answer" },
      ],
    },
    {
      name: "Input",
      rows: [
        { key: "@[file]", action: "Attach a local file" },
        { key: "/", action: "Open commands" },
        { key: "↑ / ↓", action: "Pick a suggestion" },
        { key: "/provider", action: "Switch model provider" },
      ],
    },
  ] satisfies KeyGroup[],
};

export type InstallTab = {
  id: string;
  label: string;
  code: string;
};

export type InstallStep = {
  title: string;
  text?: string;
  code?: string;
  tabs?: InstallTab[];
};

export const install = {
  heading: "Install",
  tabsLabel: "Install method",
  steps: [
    {
      title: "Install seek",
      tabs: [
        { id: "shell", label: "Shell script", code: installCommand },
        {
          id: "source",
          label: "Build from source",
          code: "git clone https://github.com/vishruthb/seek.git\ncd seek\ngo build -o ~/.local/bin/seek .",
        },
      ],
      text: "The binary goes to `~/.local/bin/seek`. Upgrade later with `seek --update`.",
    },
    {
      title: "Run setup",
      text: "Pick a model provider and paste its key, or choose a local model. Add a Tavily key for web search. The wizard writes `~/.config/seek/config.toml`.",
      code: "seek --setup",
    },
    {
      title: "Search from any repo",
      code: 'seek "explain @[main.go]"\ngo test ./... 2>&1 | seek',
    },
  ] satisfies InstallStep[],
};

export const footer = {
  wordmark: "seek",
  links: [
    { label: "MIT license", href: links.license },
    { label: "GitHub", href: links.github },
  ] satisfies Link[],
};
