// All visible copy and data for the landing page lives in this file.
// Edit strings here; the components only handle layout.
// In any `text` or `lede` string, wrap code in backticks (`seek --setup`)
// to render it in the mono font.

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
  homeLabel: "seek home",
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

// Prints by Utagawa Hiroshige (public domain, images CC0 from the Art
// Institute of Chicago), repainted as brush strokes by scripts/paint.py
// and used as backgrounds. `src` is relative to public/.
export type Artwork = {
  src: string;
  width: number;
  height: number;
};

export const art = {
  hero: { src: "/art/mishima.jpg", width: 1600, height: 993 },
  pipe: { src: "/art/mitsuke.jpg", width: 2400, height: 1351 },
  install: { src: "/art/hamamatsu.jpg", width: 2400, height: 1351 },
} satisfies Record<string, Artwork>;

// Terminal windows. Every line is taken from a real seek session
// (openrouter/free). A line is an array of spans; an empty array is a
// blank line. Plain lines wrap at word boundaries to the window width.
// A `{ left, right }` line pins `right` to the right edge, like seek's
// header and status line.
export type TermTone = "mute" | "strong" | "accent" | "brand" | "code";

export type TermSpan = {
  text: string;
  tone?: TermTone;
};

export type TermLine = TermSpan[] | { left: TermSpan[]; right: TermSpan[] };

export type TermWindow = {
  title: string;
  label: string;
  lines: TermLine[];
  // Pinned to the bottom of a fixed-height window.
  footer?: TermLine[];
};

const say = (text: string): TermSpan => ({ text });
const mute = (text: string): TermSpan => ({ text, tone: "mute" });
const code = (text: string): TermSpan => ({ text, tone: "code" });
const marker: TermSpan = { text: "› ", tone: "accent" };
const asked = (question: string): TermLine => [marker, say(question)];

const windowTitle = "~/work/api";

const composer: TermLine = [marker, mute("Ask anything")];

const statusLine: TermLine = {
  left: [],
  right: [mute("ctrl+o full screen  openrouter/free  go/chi")],
};

const leakQuestion = "what is a goroutine leak and how do I find one?";

const leakAnswer: TermLine[] = [
  [
    say("A "),
    { text: "goroutine leak", tone: "strong" },
    say(" is when goroutines stay blocked after they should have exited, so "),
    code("runtime.NumGoroutine()"),
    say(" keeps growing."),
  ],
  [],
  [say("Short list to find one:")],
  [],
  [
    mute("1. "),
    say("Baseline: capture "),
    code("runtime.NumGoroutine()"),
    say(" before and after load."),
  ],
  [mute("2. "), say("Dump: use "), code('pprof.Lookup("goroutine").WriteTo'), say(".")],
  [
    mute("3. "),
    say("Inspect: run "),
    code("go tool pprof"),
    say(" and look for blocking stacks."),
  ],
  [mute("4. "), say("Test: use "), code("go.uber.org/goleak"), say(" in integration tests.")],
];

const pipedTurn: TermLine[] = [
  [mute("$ "), say('go run . 2>&1 | seek "two sentences"')],
  asked("two sentences"),
  [mute("  piped input (1 line)")],
  [mute("  panic: runtime error: index out of range [3] with length 3")],
  [],
  [
    say(
      "You're accessing index 3 in a slice/array that only has 3 elements (valid indices 0–2). Fix by checking bounds before access or using a safer iteration pattern like for i := range slice.",
    ),
  ],
];

// Front window in the hero. It types the question, shows the spinner,
// then reveals the answer, the input and the status line.
export const heroSession = {
  title: windowTitle,
  label: "seek answering a question inline, with the input below the answer",
  marker: marker.text,
  question: leakQuestion,
  searching: "Searching the web",
  spinner: ["⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"],
  answer: leakAnswer,
  composer,
  status: statusLine,
};

// Back window in the hero: the full-screen reader.
export const heroReader: TermWindow = {
  title: windowTitle,
  label: "The seek full-screen reader showing an answer with a Go code block",
  lines: [
    {
      left: [{ text: "seek", tone: "brand" }, mute("  openrouter/free")],
      right: [mute("go/chi")],
    },
    [],
    asked("how do I add middleware to a chi router?"),
    [],
    [
      say(
        "Use r.Use() on a chi.Router to register middleware. Middleware added to the top-level router runs for all requests; add Use() inside a Route or Group callback to scope it to a subset of routes.",
      ),
    ],
    [],
    [mute("go")],
    [code("  r := chi.NewRouter()")],
    [],
    [code("  // Global middleware")],
    [code("  r.Use(middleware.Logger)")],
    [code("  r.Use(middleware.Recoverer)")],
  ],
  footer: [[mute("j/k scroll  tab sources  f ask  / find  y copy  Y code  q back")]],
};

export const scrollback = {
  heading: "Answers stay in your scrollback",
  text: "seek prints each question and answer into your terminal's scrollback, and the input stays at the bottom for follow-ups. Press `ctrl+o` for a full-screen reader with a sources list and find.",
  window: {
    title: windowTitle,
    label: "Two seek answers in terminal scrollback, with the input at the bottom",
    lines: [...pipedTurn, [], asked(leakQuestion), [], ...leakAnswer, [], composer, statusLine],
  } satisfies TermWindow,
};

export const pipe = {
  heading: "Pipe an error, get the fix",
  text: "seek extracts the error from any command output you pipe in, searches with your project context and explains the fix.",
  window: {
    title: windowTitle,
    label: "A Go panic piped into seek, and its answer",
    lines: pipedTurn,
  } satisfies TermWindow,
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

export const providerSection = {
  heading: "Any model, your key",
  text: "Export a provider key such as `OPENROUTER_API_KEY` and seek uses it, or run a local model. Switch mid-session with `/provider` and `/model`.",
  listLabel: "Model providers",
  window: {
    title: windowTitle,
    label: "The /provider command suggesting model providers",
    lines: [],
    footer: [
      [marker, say("/provider")],
      [{ text: "› openrouter", tone: "accent" }, mute("   key in env")],
      [say("  groq")],
      [say("  cerebras")],
      [say("  together")],
      [say("  ollama"), mute("       local")],
      [say("  lmstudio"), mute("     local")],
    ],
  } satisfies TermWindow,
};

export type Feature = {
  title: string;
  text: string;
};

export const features = {
  label: "More in seek",
  items: [
    {
      title: "Project-aware by default",
      text: "seek reads `go.mod`, `package.json`, `Cargo.toml` and other manifests to detect your stack, then tailors searches and answers to it.",
    },
    {
      title: "Attach local files inline",
      text: "Type `@[` and seek suggests files from the current directory. It reads them locally and sends them to your model with the search results.",
    },
    {
      title: "Local history",
      text: "seek saves every answer to a local SQLite database. Reopen a past chat with `seek --resume`.",
    },
    {
      title: "Keyboard-first",
      text: "Type `/` for commands. `esc` stops an answer and `ctrl+o` opens the full-screen reader.",
    },
  ] satisfies Feature[],
};

export type KeyRow = {
  keys: string[];
  action: string;
};

export type KeyGroup = {
  name: string;
  rows: KeyRow[];
};

export const keybindings = {
  heading: "Keybindings",
  // Shown between alternative keys, as in "j / k".
  separator: "/",
  groups: [
    {
      name: "Inline",
      rows: [
        { keys: ["enter"], action: "Ask, or ask a follow-up" },
        { keys: ["↑"], action: "Edit the last question" },
        { keys: ["esc"], action: "Stop an answer or clear the input" },
        { keys: ["ctrl+o"], action: "Open the full-screen reader" },
        { keys: ["ctrl+r"], action: "Retry after an error" },
        { keys: ["ctrl+c"], action: "Quit" },
      ],
    },
    {
      name: "Full screen",
      rows: [
        { keys: ["j", "k"], action: "Scroll the answer" },
        { keys: ["tab"], action: "Switch to sources" },
        { keys: ["f"], action: "Ask a follow-up" },
        { keys: ["/"], action: "Find in the answer" },
        { keys: ["y", "Y"], action: "Copy the answer or a code block" },
        { keys: ["q"], action: "Back to inline" },
      ],
    },
    {
      name: "Sources",
      rows: [
        { keys: ["j", "k"], action: "Move selection" },
        { keys: ["enter", "o"], action: "Open selected source" },
        { keys: ["y"], action: "Copy selected source URL" },
        { keys: ["tab"], action: "Return to the answer" },
      ],
    },
    {
      name: "Input",
      rows: [
        { keys: ["@[file]"], action: "Attach a local file" },
        { keys: ["/"], action: "Open commands" },
        { keys: ["↑", "↓"], action: "Pick a suggestion" },
        { keys: ["/provider"], action: "Switch model provider" },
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
};

export const install = {
  heading: "Install",
  tabsLabel: "Install method",
  tabs: [
    { id: "shell", label: "Shell script", code: installCommand },
    {
      id: "source",
      label: "Build from source",
      code: "git clone https://github.com/vishruthb/seek.git\ncd seek\ngo build -o ~/.local/bin/seek .",
    },
  ] satisfies InstallTab[],
  steps: [
    {
      title: "Install seek",
      text: "The binary goes to `~/.local/bin/seek`. Upgrade later with `seek --update`.",
    },
    {
      title: "Run setup",
      code: "seek --setup",
      text: "Pick a model provider and paste its key, or choose a local model. Add a Tavily key for web search. The wizard writes `~/.config/seek/config.toml`.",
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
  credit: "Paintings after prints by Utagawa Hiroshige, Art Institute of Chicago (CC0)",
};
