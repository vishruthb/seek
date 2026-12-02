```text
▀▀▀▀▀▀   ▄▄▄  ▄▄   ▄▄  █  ▄
██████  ▀▄▄  █▄▄█ █▄▄█ █▄▀
██████  ▄▄▄▀ ▀▄▄▄ ▀▄▄▄ █ ▀▄
```

Search the web without leaving your terminal.

Never break flow to look something up. Seek is a performant, customizable search TUI that runs beside your coding harness.

![Seek answering a question inline with its sources, then a follow-up, then the full-screen reader](assets/seek_demo.gif)

## Install

```bash
curl -fsSL https://seekcli.vercel.app/install.sh | sh
```

The script puts one binary at `~/.local/bin/seek`. If `seek` is not found afterwards, add `~/.local/bin` to your `PATH`. Upgrade later with `seek --update`.

To build from source instead, with Go installed:

```bash
go build -o ~/.local/bin/seek ./cmd/seek
```

## Start

Export a key for any model provider. Seek uses the first one it finds.

```bash
export OPENROUTER_API_KEY="sk-or-..."   # free models through openrouter/free
export TAVILY_API_KEY="tvly-..."        # optional: web search and sources
seek "how do I read a file line by line in go"
```

Without a Tavily key, Seek answers from the model alone and says so. With no provider key at all, it uses a local Ollama.

To save a setup, run `seek --setup`. Inside Seek, `/settings` changes your defaults.

![The /settings panel](assets/settings.png)

## What it does

### Answers stay in your scrollback

Each question and its cited answer print into your scrollback, with the input ready for a follow-up. Everything is still there after you quit.

`ctrl+o` switches to full screen. The input stays ready for the next question while `↑`/`↓` and `pgup`/`pgdn` scroll the answer and `tab` lists sources. `esc` gives single-letter keys for find and copy. `ctrl+o` goes back.

![The full-screen reader showing an answer and its sources](assets/reader.png)

### Quick back and forth

Press enter while an answer streams and the question goes next. `↑` brings back earlier questions, `ctrl+y` copies the last answer, and `ctrl+c` stops an answer before it quits. Follow-ups carry the conversation, and short ones like "what about python?" search together with the question before them. `/new` starts a chat and keeps the open one. `/side <question>` branches a side chat that knows everything said so far, and `/back` returns. `ctrl+t` lists the session's chats.

Seek also remembers across sessions. `/remember I use fish and pnpm` keeps a note that goes with every question, and a question that matches an earlier saved chat brings that answer along as context, listed under the sources. `/memory` shows both; `/settings` turns recall off.

### Pipe an error, get the fix

```bash
cargo build 2>&1 | seek
go test ./... 2>&1 | seek
kubectl get pods 2>&1 | seek "why is my pod in CrashLoopBackOff"
```

Seek finds the error in the output, searches with your project as context and explains the fix.

### Your project as context

Seek detects your stack from `go.mod`, `package.json`, `Cargo.toml` and other manifests, and searches with it.

Type `@[` to attach a local file. Seek reads it on your machine and sends it to your model provider with that question.

```text
explain @[app.go]
compare @[internal/server.go] and @[internal/router.go]
```

### Any model, your setup

Seek works with OpenRouter, Groq, Cerebras, Together, Fireworks, DeepInfra, Hugging Face, NVIDIA, SambaNova, Novita, Hyperbolic, Mistral, DeepSeek, xAI, OpenAI, Anthropic and any OpenAI-compatible API. Local models run through Ollama, LM Studio, llama.cpp and vLLM.

`/model` lists each model with its price where the provider reports one. `/settings` saves your theme, answer style and search depth.

![The /model picker listing free and priced models](assets/models.png)

## Docs

The [docs](https://seekcli.vercel.app/docs/) cover the rest:

- [Models and providers](https://seekcli.vercel.app/docs/#providers): each provider's key variable and default model
- [Commands](https://seekcli.vercel.app/docs/#commands), [keyboard](https://seekcli.vercel.app/docs/#keys-reference) and [command-line flags](https://seekcli.vercel.app/docs/#flags)
- [Config file](https://seekcli.vercel.app/docs/#config) and environment variables
- [History](https://seekcli.vercel.app/docs/#history): search, resume and clear saved chats
- [Usage and quota](https://seekcli.vercel.app/docs/#usage): tokens, cost and rate limits
- [Troubleshooting](https://seekcli.vercel.app/docs/#troubleshooting)

## Privacy

- Search queries go to Tavily when a Tavily key is set.
- Search results and the files you attach with `@[...]` go to your model provider for that question.
- Use a local model if you want the answer step to stay on your machine.
- History stays on your machine, at `~/.config/seek/history.db`. Turn it off with `history_enabled = false`, or clear it with `seek --clear-history`.

## Development

```sh
make build   # builds ./seek
make test
make vet
```

| Path | Contents |
| --- | --- |
| `cmd/seek` | entry point |
| `internal/app` | the terminal app: commands, settings, sessions, views |
| `internal/llm` | model providers |
| `internal/search` | Tavily search |
| `internal/history` | local SQLite history |
| `internal/context` | project stack detection |
| `internal/ui` | markdown rendering and themes |
| `landing` | the website |
| `scripts/install.sh` | the installer, also served from `landing/public` |
| `docs/INVARIANTS.md` | invariants and how each was checked |
| `assets` | the README gif and screenshots, with the VHS tapes that record them and the website's video |
