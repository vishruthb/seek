```text
███████╗███████╗███████╗██╗ ██╗
██╔════╝██╔════╝██╔════╝██║ ██╔╝
███████╗█████╗ █████╗ █████╔╝
╚════██║██╔══╝ ██╔══╝ ██╔═██╗
███████║███████╗███████╗██║ ██╗
╚══════╝╚══════╝╚══════╝╚═╝ ╚═╝
```

Answers made from other people's writing, in your terminal and your browser.

`seek` reads essays, discussions and expert answers and keeps them in a library on your machine. Ask a question and it replies with the few sentences that answer it, quoted exactly and credited to the people who wrote them, under a one-sentence summary. Everything it writes itself is set apart from the quotes. One binary gives you a terminal UI, a local web UI and Ollama-style commands for managing what it has read.

> This branch is experimental. The demo GIF below still shows the previous answer style.

![seek demo](assets/seek_demo.gif)

## Install

```bash
curl -fsSL https://seekcli.vercel.app/install.sh | sh
```

That installs the binary to `~/.local/bin/seek`. To build from source instead:

```bash
go build -o ~/.local/bin/seek .
```

To upgrade an existing install later:

```bash
seek --update
```

If `seek` is not found after install, add `~/.local/bin` to your `PATH`:

```bash
export PATH="$HOME/.local/bin:$PATH"
```

## Quick start

You need one language model backend. Nothing else is required.

```bash
seek --setup
```

The wizard writes `~/.config/seek/config.toml`. With Ollama:

```bash
ollama pull llama3.1:8b
ollama pull nomic-embed-text
```

Then ask something:

```bash
seek "what breaks when a small team adopts microservices?"
```

Or run the engine with its web UI and open http://127.0.0.1:7335:

```bash
seek serve
```

The first question on a topic reads the web and takes a few seconds longer. What it reads stays in your library, so later questions on that topic are answered locally.

## How an answer is made

seek stores every page, feed entry and thread it reads as passages, with sentence boundaries, the surrounding paragraphs and the author kept alongside.

A question first searches that local library with BM25 and embeddings. The two result lists are fused, reranked for passages that explain rather than merely mention, and narrowed to a small set from several documents.

The web is read only when the library has too little to answer, and what is read stays in the library. seek searches Hacker News and Stack Exchange through their public APIs, and the wider web through Tavily if you configure a key.

The model never writes a quote. It returns sentence ids, and seek copies those sentences from its database. The only generated text is a one-sentence summary and the short lines that link one quote to the next. It is always set apart from the quotes.

A second model call checks the answer against the source passages. It removes a summary or linking line the sources do not support, and quotes that would mislead out of context. It can also add back a qualification that was left out. This check is a model's judgement and can be wrong, which is why every excerpt links to its source and can show its surrounding text.

Each quote has one sentence picked as the answer. The web UI can fold every quote down to that sentence, so a whole answer fits on one screen, and the same check marks any quote whose key sentence would mislead without its neighbours. Those stay unfolded.

When the sources do not cover part of a question, the answer says so instead of filling the gap.

An ordinary question makes at most these model calls: one to plan web searches (only when the web is read), one to pick and arrange quotes, one to verify. If the library's own attempt comes back empty, the web is read once and the quotes are picked again. Follow-up questions add one call that rewrites them to stand alone.

## Commands

```text
seek                       open the terminal UI
seek "question"            answer a question in the terminal UI
seek ask "question"        print an answer to stdout
seek search "question"     print the best local passages, no model involved
seek serve                 run the local engine and web UI
seek pull <source>...      add a page, RSS/Atom feed, sitemap or hn:<id> to your library
seek list                  list the sources in your library
seek rm <id|url>           remove a source and everything read from it
seek embed                 embed passages that have no vector yet
```

Examples:

```bash
seek pull https://jvns.ca/atom.xml
seek pull https://example.com/sitemap.xml --limit 100
seek pull hn:29576352
seek ask --web never "when does semantic search lose to keyword search?"
seek ask --json "why did segment go back to a monolith?" > answer.json
```

`seek pull` detects what a URL is. A feed's full-text entries are read from the feed itself, a sitemap's newest pages are fetched, and a Hacker News id brings in the discussion and the article it is about. Pulling a page again stores a new version only if its text changed.

`seek ask` writes progress to stderr and the answer to stdout, so it composes with pipes.

## The web UI

`seek serve` listens on `127.0.0.1:7335` and serves the same site that is deployed as the project's landing page.

- **Ask.** As you type, the page shows the passages in your library that mention your words. That lookup uses only the local keyword index: no model call, and nothing leaves your machine. Press Enter for an answer.
- **Read.** While the model picks sentences you already see the passages it is choosing from. The answer is a one-sentence summary in gray, then the quotes in quotation marks, each with who wrote it and a link. Start with the key sentence of each quote, open the excerpt around it, then the full passage and the comment it replied to. `Copy as text` gives you the quotes with their credits.
- **Library.** Add a page, feed, sitemap or thread, remove a source, and choose when seek reads the web.

Press `/` to jump to the question box.

The server only accepts API calls from its own origin and from loopback origins. To let another origin call it, for example a hosted copy of the site, list it explicitly:

```bash
SEEK_ORIGINS="https://seekcli.vercel.app" seek serve
```

To listen on another address:

```bash
seek serve --addr 127.0.0.1:9000
```

### HTTP API

| Route | Purpose |
| --- | --- |
| `GET /api/status` | Version, model, embedding model, library size |
| `GET /api/search?q=` | Best local passages for a question, no model call. Add `fast=1` for a keyword-only lookup with no embedding request |
| `POST /api/ask` | Answer a question. Streams newline-delimited JSON: `stage` events (the one for composing carries the passages), then one `result` or `error` |
| `GET /api/sources` | Sources and library statistics |
| `POST /api/pull` | Add a source. Streams `doc` events, then a `result` |
| `DELETE /api/sources/{id}` | Remove a source |

`POST /api/ask` takes `{"question": "...", "web": "auto|always|never", "history": [{"question": "..."}], "verify": true}`.

## Configuration

`seek --config` prints the config path. The keys that control the engine:

```toml
# "excerpts" arranges verbatim passages; "classic" summarises live web results
engine = "excerpts"
# Read the web while answering: "auto", "always" or "never"
web = "auto"
# Check each composed answer against its sources
verify = true
# Embeddings for semantic retrieval: "auto", "ollama", "openai" or "none"
embed_backend = "auto"
embed_model = ""
# Optional: adds general web search to discovery
tavily_api_key = ""
```

`embed_backend = "auto"` follows your answer backend: `nomic-embed-text` on Ollama, `text-embedding-3-small` on an OpenAI-compatible API. Backends without an embeddings endpoint, such as Groq, fall back to lexical retrieval. If you change the embedding model, run `seek embed` to embed the library again.

Environment variables override the file:

| Variable | Meaning |
| --- | --- |
| `OPENAI_API_KEY`, `OPENAI_BASE_URL`, `SEEK_OPENAI_MODEL` | OpenAI-compatible backend |
| `OLLAMA_HOST`, `SEEK_OLLAMA_MODEL` | Ollama backend |
| `TAVILY_API_KEY` | Optional general web search |
| `SEEK_ENGINE`, `SEEK_WEB`, `SEEK_VERIFY` | Engine, web reading, verification |
| `SEEK_EMBED_BACKEND`, `SEEK_EMBED_MODEL` | Embeddings |
| `SEEK_CORPUS_DB_PATH` | Library location (default `~/.config/seek/corpus.db`) |
| `SEEK_HOST`, `SEEK_ORIGINS` | `seek serve` address and extra allowed origins |
| `SEEK_THEME`, `SEEK_FORMAT` | Terminal theme and classic answer format |

## What seek reads, and how

- It identifies itself as `seek/<version>`, obeys `robots.txt`, spaces out requests to the same host and caps response size.
- Hacker News discussions and Stack Exchange questions come from those sites' public APIs. Stack Exchange posts carry their Creative Commons licence, which seek stores and shows.
- Each comment or answer keeps its author, its permalink and the post it replies to. Text that a post quotes from someone else is dropped so it cannot be credited to the wrong person.
- Unless you pull a private address yourself, seek refuses to fetch loopback and private network targets.
- Pages that are rendered by JavaScript, PDFs and video sites are skipped.

## Privacy

- Your question and the passages retrieved for it are sent to the model backend you configure. With Ollama that stays on your machine.
- When seek reads the web, search queries go to Hacker News and Stack Exchange, and to Tavily if you set a key. Use `web = "never"` or `seek ask --web never` to stay offline.
- The library (`corpus.db`) and search history (`history.db`) are SQLite files in `~/.config/seek`. Disable history with `history_enabled = false` or clear it with `seek --clear-history`.
- The web UI makes no third-party requests when served by `seek serve`. Its one web font is bundled.

## Terminal UI

```bash
seek
```

When launched without a question, the input opens immediately. Answers show the summary and linking lines in italics and each quote as a quoted block with its credit.

Set `theme = "mono"` or `"mono-dark"` (or `SEEK_THEME=mono`) for a black, white and gray theme that matches the web UI. `/toggle` switches between the two.

| Key | Action |
| --- | --- |
| `j` / `k` | Scroll |
| `Tab` | Switch between answer and sources |
| `f` | Open follow-up input |
| `/` | Search within the answer |
| `y` | Copy the full answer |
| `Y` | Copy a fenced code block |
| `o` | Open the selected source |
| `q` | Quit |

Slash commands change the session without restarting:

```text
/web auto|always|never     when to read the web
/pull <url|hn:id>          add a source to your library
/corpus                    show what your library holds
/engine excerpts|classic   switch answer engines
/verify on|off             toggle the verification call
/backend openai|ollama
/model <name>
/new
/resume [id]
/context [on|off]
/history <query>
/recent
/stats
/copy
/show
/help
/exit
```

## Classic mode

Some questions are about your own material, which nobody else has written about. Those keep the earlier behaviour: seek searches the web with Tavily and writes a cited answer. Classic mode needs a Tavily key. It is used automatically for piped command output and attached files, and you can select it for everything with `engine = "classic"` or `/engine classic`.

### Pipe errors directly

```bash
cargo build 2>&1 | seek
go test ./... 2>&1 | seek
kubectl get pods 2>&1 | seek "why is my pod in CrashLoopBackOff"
```

seek extracts the relevant error, searches with your project context and streams an explanation. If stdout is also piped, it prints plain markdown instead of launching the TUI:

```bash
cargo build 2>&1 | seek > fix.md
```

For a best-effort rerun of the last failed command, add a shell hook that records it, then use `seek --last-error`:

```bash
seek_capture_error() {
    local exit_code=$?
    if [[ $exit_code -ne 0 ]]; then
        fc -ln -1 > "/tmp/seek_last_cmd_${USER}.txt" 2>/dev/null
    fi
    return $exit_code
}
precmd_functions+=(seek_capture_error)
```

For bash, wire the same function into `PROMPT_COMMAND`:

```bash
PROMPT_COMMAND="seek_capture_error; $PROMPT_COMMAND"
```

### Local file attachments

Attach files from the input with `@[...]`:

```text
explain @[app.go]
compare @[internal/server.go] and @[internal/router.go]
```

Attached files are read locally and sent to the configured model as context for that question.

### Project context

In classic mode, if seek finds a project manifest (`go.mod`, `package.json`, `Cargo.toml` and others) in the current directory or a parent, it adds that stack to the search and the prompt. `/context off` disables it.

## History

Every completed answer is saved to `~/.config/seek/history.db` by default.

```bash
seek --history "tcp handshake"
seek --recent
seek --recent <count> --project .
seek --stats
seek --resume
seek --resume <id>
seek --open <id>
```

`seek --resume` opens a picker of saved chats; `seek --resume <id>` rebuilds the thread ending at that result.

## Limits

- Vector search is a brute-force scan held in memory. It is fast for tens of thousands of passages and will need an index beyond that.
- A fresh page is embedded only as far as lexical search surfaces it; `seek serve` and the TUI finish the rest in the background, and `seek pull` and `seek embed` do it eagerly.
- Deciding when the library is "enough" is a heuristic backed by the editor's own verdict. `--web always` forces a fresh read.
- Reranking is rule-based. There is no trained reranker or editor model yet; the passages, plans and verification notes that seek produces are the data such training would start from.
- Small local models follow the editing format less reliably than larger ones. Invalid sentence ids are discarded rather than guessed at, so a weak model yields shorter answers, not invented quotes.
