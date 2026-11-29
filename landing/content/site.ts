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
    "seek is a terminal search app. It detects your project stack, attaches local files with @[file], saves history locally, and answers with the LLM backend you choose.",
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
  lede: "seek detects your stack, reads the files you attach with `@[file]`, and streams a cited answer from the LLM you choose.",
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

export const terminalLines: TerminalLine[] = [
  [
    { text: "~/work/my-chi-api $ ", tone: "mute" },
    { text: "seek ", tone: "command" },
    {
      text: '"add chi middleware around @[internal/http/server.go]"',
      tone: "string",
    },
  ],
  [],
  [
    { text: "seek", tone: "strong" },
    { text: "  go/chi", tone: "mute" },
  ],
  [],
  [
    { text: "The current project already looks like a ", tone: "default" },
    { text: "Go / Chi", tone: "strong" },
    {
      text: " service, and the attached file shows where the router is wired up ",
      tone: "default",
    },
    { text: "[FILE 1]", tone: "cite" },
    { text: ".", tone: "default" },
  ],
  [],
  [
    {
      text: "Add the middleware at router construction time so every request passes through the same chain before your handlers run ",
      tone: "default",
    },
    { text: "[1][2]", tone: "cite" },
    { text: ".", tone: "default" },
  ],
  [],
  [
    { text: "1. ", tone: "mute" },
    { text: "Create a middleware function with the standard ", tone: "default" },
    { text: "func(http.Handler) http.Handler", tone: "strong" },
    { text: " shape.", tone: "default" },
  ],
  [
    { text: "2. ", tone: "mute" },
    { text: "Register it with ", tone: "default" },
    { text: "r.Use(...)", tone: "strong" },
    {
      text: " close to where the router is assembled in the attached file.",
      tone: "default",
    },
  ],
  [
    { text: "3. ", tone: "mute" },
    {
      text: "Keep auth, logging, and recovery ordered from broadest to most specific so the chain stays predictable.",
      tone: "default",
    },
  ],
  [],
  [{ text: "Sources + file context", tone: "strong" }],
  [
    { text: "[1] ", tone: "cite" },
    { text: "Chi middleware guide  ", tone: "default" },
    { text: "go-chi.io", tone: "mute" },
  ],
  [
    { text: "[2] ", tone: "cite" },
    { text: "net/http middleware patterns  ", tone: "default" },
    { text: "pkg.go.dev", tone: "mute" },
  ],
  [
    { text: "[FILE 1] ", tone: "cite" },
    { text: "internal/http/server.go  ", tone: "default" },
    { text: "attached locally", tone: "mute" },
  ],
  [],
  [{ text: "j/k scroll  tab sources  f follow-up  @[file] attach", tone: "mute" }],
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
      text: "Type `@[` and seek suggests files from the current directory. seek reads attached files locally and sends them to your LLM with the search results.",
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
      title: "Keyboard-first",
      text: "Scroll with `j` and `k`, switch to sources with `tab`, and change settings mid-session with slash commands.",
    },
    {
      title: "Local or hosted backends",
      text: "Keep the answer step on your machine with Ollama, or use a hosted API. Switch mid-session with `/backend`.",
    },
  ] satisfies Feature[],
};

// Answer backends that work today. Add names to this array.
export const providers: string[] = [
  "Ollama",
  "Groq",
  "OpenRouter",
  "Together",
  "any OpenAI-compatible API",
];

export const providersSection = {
  heading: "Answer backends",
  note: "Search runs on Tavily. In `seek --setup`, pick `ollama` to answer locally or `openai` for any hosted, OpenAI-compatible API.",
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
      name: "Answer",
      rows: [
        { key: "j / k", action: "Scroll the answer" },
        { key: "tab", action: "Switch to sources" },
        { key: "f", action: "Open follow-up input" },
        { key: "/", action: "Search within the answer" },
        { key: "y", action: "Copy the full answer" },
        { key: "Y", action: "Copy a fenced code block" },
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
        { key: "↑ / ↓", action: "Pick a suggestion" },
        { key: "/history", action: "Search local history" },
        { key: "/context", action: "Show or toggle the detected stack" },
      ],
    },
    {
      name: "Global",
      rows: [
        { key: "q", action: "Quit and restore the terminal" },
        { key: "ctrl+c", action: "Quit immediately" },
        { key: "ctrl+l", action: "Redraw the screen" },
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
      text: "You need a Tavily API key for search and one answer backend. The wizard writes `~/.config/seek/config.toml`.",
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
