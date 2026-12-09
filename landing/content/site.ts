// All visible copy and data for the landing page lives in this file.
// Edit strings here; the components only handle layout.
// In any `text` or `lede` string, wrap code in backticks (`seek --setup`)
// to render it in the mono font, and write a link as [label](url).

export type Link = {
  label: string;
  href: string;
};

const repo = "https://github.com/vishruthb/seek";

export const links = {
  github: repo,
  license: `${repo}/blob/main/LICENSE`,
} as const;

export const meta = {
  title: "Seek | Search the web from your terminal",
  description:
    "Seek is a customizable search TUI. Look something up without leaving your terminal, with cited answers, your project as context and the model you choose.",
  ogDescription:
    "A customizable search TUI. Look something up without breaking flow.",
  url: "https://seekcli.vercel.app/",
};

export const nav = {
  wordmark: "seek",
  homeLabel: "Seek home",
  // Paths starting with "/" are pages on this site.
  links: [
    { label: "Install", href: "/#install" },
    { label: "Docs", href: "/docs/" },
  ] satisfies Link[],
  githubLabel: "Seek on GitHub",
};

export const installCommand =
  "curl -fsSL https://seekcli.vercel.app/install.sh | sh";

export const copyButton = {
  idle: "Copy",
  done: "Copied",
  ariaLabel: "Copy command",
};

export const hero = {
  headline: "Search the web without leaving your terminal.",
  lede: "Never break flow to look something up. Seek is a performant, customizable search TUI that runs beside your coding harness.",
  // The install command above these is the main action.
  links: [
    { label: "Read the docs", href: "/docs/" },
    { label: "View on GitHub", href: links.github },
  ] satisfies Link[],
};

// Prints by Utagawa Hiroshige (public domain, images CC0 from the Art
// Institute of Chicago), repainted as brush strokes by scripts/paint.py
// and used as backgrounds. Each is cropped to drop the print's title seal
// and, on the hero, its blue sky band. `src` is relative to public/.
export type Artwork = {
  src: string;
  width: number;
  height: number;
};

export const art = {
  hero: { src: "/art/mishima.jpg", width: 1600, height: 893 },
  pipe: { src: "/art/mitsuke.jpg", width: 2316, height: 1351 },
  install: { src: "/art/hamamatsu.jpg", width: 2304, height: 1331 },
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
// seek prints the question in bold.
const asked = (question: string): TermLine => [marker, { text: question, tone: "strong" }];

const windowTitle = "~/work/api";

// seek's mark and its spinner, as the app draws them (internal/ui/theme.go).
const seal: TermSpan = { text: "■ ", tone: "accent" };
const name: TermSpan = { text: "seek", tone: "strong" };
// The busy wave: three bars that rise and fall, from SpinnerFrames in
// internal/ui/theme.go. It plays at 12 frames a second.
const spinnerFrames = [
  "▅▁▁", "▆▃▁", "▇▄▁", "█▆▂", "█▇▃", "▇█▅", "▆█▆",
  "▅██", "▃▆█", "▂▅█", "▁▃▇", "▁▂▆", "▂▁▄", "▃▁▃",
];

// The input after an answer, and while one is being written.
const composer: TermLine = [marker, mute("Ask a follow-up")];
const composerBusy: TermLine = [marker, mute("Ask next. It goes when this answer finishes")];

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

// The hero is one terminal split in two panes. This is the seek pane. It
// types the question, shows the spinner, then reveals the answer, the
// input and the status line.
export const heroSession = {
  title: windowTitle,
  label:
    "A terminal split in two panes. A coding agent runs tests in one pane while Seek answers a question in the other.",
  marker: marker.text,
  question: leakQuestion,
  searching: "Searching the web",
  spinner: spinnerFrames,
  answer: leakAnswer,
  composer,
  status: statusLine,
  // For panes too narrow for the full status line.
  statusNarrow: { left: [], right: [mute("openrouter/free  go/chi")] } satisfies TermLine,
};

// The other pane: a coding agent partway through a task. Illustrative, not
// taken from any one agent, and kept free of the accent color so the seek
// pane draws the eye.
const step = (verb: string, target: string): TermLine => [mute("• "), say(verb), mute(` ${target}`)];

export const heroAgent = {
  lines: [
    [mute("> "), say("the worker pool leaks goroutines under load, find it and fix it")],
    [],
    step("Read", "internal/worker/pool.go"),
    step("Grep", '"go func" internal/worker'),
    step("Edit", "internal/worker/pool.go"),
    [mute("  - go p.run(job)")],
    [mute("  + go p.run(ctx, job)")],
    step("Run", "go test -race ./internal/..."),
    [],
  ] satisfies TermLine[],
  running: "Running tests",
};

// The full-screen reader, shown in the docs.
export const heroReader: TermWindow = {
  title: windowTitle,
  label: "The Seek full-screen reader showing an answer with a Go code block",
  lines: [
    {
      left: [seal, name, mute("  openrouter/free")],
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
  footer: [
    [marker, mute("Ask a follow-up, or esc to browse the answer")],
    { left: [mute("Searched in 1.1s, answered in 2.4s")], right: [mute("↑↓ scroll  tab sources")] },
  ],
};

// A screen recording, made with a tape in assets/ at twice its display size.
// Paths are relative to public/. The window data beside each recording is
// the same screen as text, which the docs show.
export type Recording = {
  mp4: string;
  webm: string;
  poster: string;
  width: number;
  height: number;
  label: string;
  play: string;
  pause: string;
};

export const scrollback = {
  heading: "Answers stay in your scrollback",
  text: "Each question and its cited answer print into your scrollback, with the input ready for a follow-up. `ctrl+o` opens a full-screen reader with sources and find.",
  title: windowTitle,
  recording: {
    mp4: "/media/session.mp4",
    webm: "/media/session.webm",
    poster: "/media/session.png",
    width: 1312,
    height: 920,
    label:
      "A recorded Seek session: a question answered inline with its sources, a follow-up that reuses them, then the full-screen reader",
    play: "Play",
    pause: "Pause",
  } satisfies Recording,
};

export const pipe = {
  heading: "Pipe an error, get the fix",
  text: "Pipe in any command's output. Seek finds the error, searches with your project as context and explains the fix.",
  recording: {
    mp4: "/media/pipe.mp4",
    webm: "/media/pipe.webm",
    poster: "/media/pipe.png",
    width: 1312,
    height: 600,
    label:
      "A recording of a Go panic piped into Seek, and its answer with sources",
    play: "Play",
    pause: "Pause",
  } satisfies Recording,
  window: {
    title: windowTitle,
    label: "A Go panic piped into Seek, and its answer",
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
  "Anthropic",
  "Ollama",
  "LM Studio",
  "llama.cpp",
  "vLLM",
  "any OpenAI-compatible API",
];

export const providerSection = {
  heading: "Any model, your setup",
  text: "Export a key such as `OPENROUTER_API_KEY`, or run a local model. `/model` lists each model with its price where the provider reports one. `/settings` saves your theme, answer style and search depth.",
  listLabel: "Model providers",
  recording: {
    mp4: "/media/models.mp4",
    webm: "/media/models.webm",
    poster: "/media/models.png",
    width: 1312,
    height: 600,
    label:
      "A recording of the /model list narrowing to gemma models as the name is typed, with each price",
    play: "Play",
    pause: "Pause",
  } satisfies Recording,
  window: {
    title: windowTitle,
    label: "The /model command listing models with their prices",
    lines: [],
    footer: [
      [marker, say("/model ")],
      [{ text: "› baidu/ernie-5.5-flash-pre…", tone: "accent" }, mute("  free")],
      [say("  google/gemma-4-31b-it:free"), mute("  free")],
      [say("  inference-net/schematron-…"), mute("  $0.03 in, $0.15 out per 1M tokens")],
      [say("  cohere/command-r7b-12-2024"), mute("  $0.04 in, $0.15 out per 1M tokens")],
      [say("  google/gemma-3-12b-it     "), mute("  $0.05 in, $0.15 out per 1M tokens")],
    ],
  } satisfies TermWindow,
};

const readerHeader: TermLine = {
  left: [seal, name, mute("  openrouter/baidu/ernie-5.5-flash-preview:free")],
  right: [],
};

const bullet = (text: string): TermLine => [mute("• "), say(text)];
const heading = (text: string): TermLine => [{ text, tone: "strong" }];

// The /usage screen, shown in the docs.
export const usage = {
  window: {
    title: windowTitle,
    label: "The /usage command showing session tokens, rate limits and account quota",
    lines: [
      readerHeader,
      [],
      heading("Usage"),
      [],
      [say("OpenRouter, baidu/ernie-5.5-flash-preview:free")],
      [],
      heading("This session"),
      [],
      bullet("Answers: 3"),
      bullet("Tokens: 6,420 in, 1,236 out"),
      bullet("Cost: $0"),
      [],
      heading("Rate limits"),
      [],
      bullet("Requests: 17 of 20 left, resets in 41s"),
      [],
      heading("Account"),
      [],
      bullet("Free model requests today: 38 of 50 left"),
      bullet("Plan: free tier"),
      bullet("Spent: $0 today, $0 this month, $0 in total"),
    ],
    footer: [
      [marker, mute("Ask anything, or esc to close")],
      { left: [mute("Searched in 1.1s, answered in 2.4s")], right: [mute("↑↓ scroll")] },
    ],
  } satisfies TermWindow,
};

const setting = (label: string, value: string): TermLine => [
  say(`  ${label.padEnd(16)}  `),
  mute(value),
];

// The /settings panel, shown in the docs.
export const settings = {
  window: {
    title: windowTitle,
    label: "The /settings panel with the search depth row selected",
    lines: [
      [mute("Settings, saved to /Users/dev/.config/seek/config.toml")],
      setting("Start in", "inline"),
      setting("Theme", "auto"),
      setting("Answer style", "concise"),
      setting("Provider", "openrouter"),
      setting("Model", "baidu/ernie-5.5-flash-preview:free"),
      setting("Provider key", "set"),
      setting("Tavily key", "set"),
      [
        { text: "› ", tone: "accent" },
        { text: "Search depth".padEnd(16), tone: "strong" },
        say("  "),
        { text: "‹ fast ›", tone: "accent" },
      ],
      setting("Search results", "5"),
      setting("Follow-up memory", "10"),
      setting("History", "on"),
      setting("Recall", "on"),
      setting("Print on quit", "off"),
      setting("Browser", "system default"),
      [mute("advanced is slowest and costs 2 Tavily credits")],
      [],
      [mute("j/k move  ←/→ change  esc close")],
    ],
  } satisfies TermWindow,
};

const picked = (text: string): TermSpan => ({ text, tone: "accent" });
const option = (selected: boolean, title: string, detail: string): TermLine => [
  selected ? picked(`› ${title}`) : say(`  ${title}`),
  mute(`  ${detail}`),
];
const busy = (label: string, right: string): TermLine => ({
  left: [picked(spinnerFrames[1]), mute(` ${label}`)],
  right: [mute(right)],
});

// The landing page shows five things: the scrollback, piping, project
// context, providers and chats. Everything else is in the docs.
export const context = {
  heading: "Your project as context",
  text: "Seek detects your stack from `go.mod`, `package.json`, `Cargo.toml` and other manifests, and searches with it. Type `@[` to attach a local file.",
  recording: {
    mp4: "/media/attach.mp4",
    webm: "/media/attach.webm",
    poster: "/media/attach.png",
    width: 1312,
    height: 600,
    label:
      "A recording of Seek suggesting files after @[ and completing one, with the detected stack go/chi",
    play: "Play",
    pause: "Pause",
  } satisfies Recording,
  window: {
    title: windowTitle,
    label:
      "Seek searching for an answer, with the detected stack go/chi in its header and one attached file under the question",
    lines: [
      { left: [seal, name, mute("  openrouter/free")], right: [mute("go/chi")] },
      [],
      asked("how do I add auth middleware to @[internal/api/router.go]?"),
      [mute("  with internal/api/router.go")],
    ],
    footer: [busy("Searching the web", "openrouter/free")],
  } satisfies TermWindow,
};

// Chats, side chats and notes. The window is the chat list that ctrl+t
// opens, with the open chat first.
export const chats = {
  heading: "Quick back and forth",
  text: "Press `enter` while an answer is being written and your question goes next. `/side` starts a side chat that carries the conversation, and `ctrl+t` switches between chats. `/remember` keeps a note that goes with every question.",
  window: {
    title: windowTitle,
    label: "The chat list with the open chat, a side chat of it and one other chat",
    lines: [
      [mute("Chats")],
      { left: [picked("› chi middleware order")], right: [mute("open  2 turns")] },
      {
        left: [say("  does chi have a timeout middleware?")],
        right: [mute("side of chi middleware order  1 turn")],
      },
      {
        left: [say("  what is a goroutine leak and how do I find one?")],
        right: [mute("3 turns")],
      },
    ],
    footer: [[mute("enter open  n new  s side chat  x close  esc back")]],
  } satisfies TermWindow,
};

// Terminal shots for the docs, drawn the way seek draws them at 80 columns.
export const shots = {
  attach: {
    title: windowTitle,
    label: "The input with @[ro typed and two matching files suggested",
    lines: [
      [marker, say("explain @[ro")],
      [picked("› internal/api/router.go")],
      [say("  internal/api/routes_test.go")],
    ],
  },
  reuse: {
    title: windowTitle,
    label: "A follow-up question with the status line reading Reusing the last sources",
    lines: [
      asked("shorter, as a checklist"),
      [],
      composerBusy,
      busy("Reusing the last sources", "openrouter/free  go/chi"),
    ],
  },
  depth: {
    title: windowTitle,
    label: "The /depth command listing the four search depths",
    lines: [
      [marker, say("/depth ")],
      option(false, "ultra-fast", "quickest, least thorough"),
      option(true, "fast      ", "the default"),
      option(false, "basic     ", "slower, more thorough"),
      option(false, "advanced  ", "slowest, costs 2 Tavily credits"),
    ],
  },
  resume: {
    title: windowTitle,
    label: "The resume list with two saved chats",
    lines: [
      [mute("Resume a chat")],
      {
        left: [picked("› how do I add middleware to a chi router?")],
        right: [mute("2h ago  go/chi")],
      },
      {
        left: [say("  what is a goroutine leak and how do I find one?")],
        right: [mute("yesterday  go/chi")],
      },
    ],
  },
  commands: {
    title: windowTitle,
    label: "The input with / typed and the first six commands suggested",
    lines: [
      [marker, say("/")],
      option(true, "/new          ", "start a new chat"),
      option(false, "/resume       ", "continue a saved chat"),
      option(false, "/settings     ", "change and save your defaults"),
      option(false, "/provider     ", "switch model provider and save it"),
      option(false, "/model        ", "switch model and save it"),
      option(false, "/models       ", "list the provider's models and prices"),
      [mute("  1 of 25")],
    ],
  },
} satisfies Record<string, TermWindow>;

export type InstallTab = {
  id: string;
  label: string;
  code: string;
  // Copied in place of `code`. See CodeBlock.
  copy?: string;
};

// Building from source is three steps. They are shown one per line and
// copied as one command joined with &&, so a single paste runs them all.
const sourceSteps = [
  "git clone https://github.com/vishruthb/seek.git",
  "cd seek",
  "go build -o ~/.local/bin/seek ./cmd/seek",
];

export const sourceBuild = {
  code: sourceSteps.join("\n"),
  copy: sourceSteps.join(" && "),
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
    { id: "source", label: "Build from source", ...sourceBuild },
  ] satisfies InstallTab[],
  steps: [
    {
      title: "Install Seek",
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
  docs: { label: "Read the docs for commands, keys and settings", href: "/docs/" } satisfies Link,
};

// The color scheme selector in the footer.
export const theme = {
  label: "Theme",
  options: [
    { id: "system", label: "System" },
    { id: "light", label: "Light" },
    { id: "dark", label: "Dark" },
  ] satisfies { id: "system" | "light" | "dark"; label: string }[],
};

export const footer = {
  wordmark: "seek",
  links: [
    { label: "Docs", href: "/docs/" },
    { label: "GitHub", href: links.github },
    { label: "MIT License", href: links.license },
  ] satisfies Link[],
};
