```text
███████╗███████╗███████╗██╗  ██╗
██╔════╝██╔════╝██╔════╝██║ ██╔╝
███████╗█████╗  █████╗  █████╔╝
╚════██║██╔══╝  ██╔══╝  ██╔═██╗
███████║███████╗███████╗██║  ██╗
╚══════╝╚══════╝╚══════╝╚═╝  ╚═╝
```

AI web search from your terminal, with your project as context.

`seek` detects your stack from the current directory (`go.mod`, `package.json`, `Cargo.toml` and more), searches the web with Tavily, and streams a cited answer from the model you choose: OpenRouter, Groq, Cerebras, Together, Hugging Face, Anthropic, any OpenAI-compatible API, or a local model through Ollama, LM Studio, llama.cpp or vLLM. Answers print into your terminal's scrollback, so they stay after you quit. Every answer is saved to a local SQLite history.

![seek demo](assets/seek_demo.gif)

## Install

```bash
curl -fsSL https://seekcli.vercel.app/install.sh | sh
```

That installs the binary to `~/.local/bin/seek`. Upgrade later with `seek --update`. From source:

```bash
go build -o ~/.local/bin/seek ./cmd/seek
```

If `seek` is not found, add `~/.local/bin` to your `PATH`.

## Setup

The fastest start is to export a key for any provider. seek picks the first one it finds:

```bash
export OPENROUTER_API_KEY="sk-or-..."   # free models through openrouter/free
export TAVILY_API_KEY="tvly-..."        # optional: web search and sources
seek "how do I read a file line by line in go"
```

Without a Tavily key, seek answers from the model alone and says so. With no provider key at all, it uses a local Ollama.

For a saved setup, run the wizard. It lists the provider's models, with prices where the provider reports them, and writes `~/.config/seek/config.toml`:

```bash
seek --setup
```

### Providers

| Provider | Key env var | Default model |
| --- | --- | --- |
| `openrouter` | `OPENROUTER_API_KEY` | `openrouter/free` |
| `groq` | `GROQ_API_KEY` | pick one |
| `cerebras` | `CEREBRAS_API_KEY` | pick one |
| `together` | `TOGETHER_API_KEY` | pick one |
| `fireworks` | `FIREWORKS_API_KEY` | pick one |
| `deepinfra` | `DEEPINFRA_API_KEY` | pick one |
| `huggingface` | `HF_TOKEN` | pick one |
| `nvidia` | `NVIDIA_API_KEY` | pick one |
| `sambanova` | `SAMBANOVA_API_KEY` | pick one |
| `novita` | `NOVITA_API_KEY` | pick one |
| `hyperbolic` | `HYPERBOLIC_API_KEY` | pick one |
| `mistral` | `MISTRAL_API_KEY` | pick one |
| `deepseek` | `DEEPSEEK_API_KEY` | pick one |
| `xai` | `XAI_API_KEY` | pick one |
| `openai` | `OPENAI_API_KEY` | pick one |
| `anthropic` | `ANTHROPIC_API_KEY` | `claude-sonnet-5-5` |
| `ollama` | none | `llama3.1:8b` |
| `lmstudio`, `llamacpp`, `vllm` | none | pick one |
| `custom` | `SEEK_API_KEY` | set `base_url` and `model` |

"Pick one" means seek has no default for that provider: list the models with `seek --provider groq --models`, then pass `--model <id>` or set `model` in the config. Keys can also live in the config under `[keys]`, one per provider, so switching providers never sends one provider's key to another:

```toml
provider = "openrouter"
model = "openrouter/free"

[keys]
openrouter = "sk-or-..."
groq = "gsk_..."
```

Local servers on your machine or private network (localhost, LAN, `*.local`, Tailscale) can use plain `http`; everything else needs `https`.

Older configs that use `llm_backend`, `openai_*` and `ollama_*` keep working.

`/model` lists the provider's models, with prices where the provider reports them:

![The /model picker listing free and priced models](assets/models.png)

## Privacy

- Search queries go to Tavily when a Tavily key is set.
- Search results and files you attach with `@[...]` go to your model provider for that question.
- Use a local model if you want the answer step to stay on your machine.
- History is stored at `~/.config/seek/history.db`. Turn it off with `history_enabled = false` or clear it with `seek --clear-history`.

## Usage

```bash
seek "what is a transformer in ML?"
seek --format learning "how does QUIC differ from TCP?"
seek --provider groq --model <id> "compare goroutines and threads"
seek
```

With no question, seek opens the input. If it finds a project manifest in the current directory or a parent, it adds your stack to searches and answers.

A follow-up that only reshapes the last answer, such as "make that shorter" or "put this as a table", reuses that answer's sources instead of searching again. `/retry` runs it with a new search.

### Inline and full screen

By default seek runs inline: the question, the answer and its sources print into your terminal's scrollback as they finish, and the input stays at the bottom for follow-ups. Press `ctrl+o` for a full-screen reader with scrolling, a sources list and find. Press `q` to go back.

![The full-screen reader showing an answer and its sources](assets/reader.png)

To start in full screen, use `seek --fullscreen`, or make it the default in `/settings`.

### Pipe errors in

Pipe any command output into seek. It extracts the error, searches with your project context and explains the fix:

```bash
cargo build 2>&1 | seek
go test ./... 2>&1 | seek
kubectl get pods 2>&1 | seek "why is my pod in CrashLoopBackOff"
```

If stdout is also piped, seek prints plain markdown instead of opening the interface:

```bash
cargo build 2>&1 | seek > fix.md
```

To rerun the last failed command, record it with a shell hook and run `seek --last-error`. seek only runs the file if you own it and no one else can write to it. zsh:

```bash
seek_capture_error() {
    local exit_code=$?
    if [[ $exit_code -ne 0 ]]; then
        fc -ln -1 > "${TMPDIR:-/tmp}/seek_last_cmd_${USER}.txt" 2>/dev/null
    fi
    return $exit_code
}
precmd_functions+=(seek_capture_error)
```

For bash, use the same function with `PROMPT_COMMAND="seek_capture_error; $PROMPT_COMMAND"`.

### Attach local files

```text
explain @[app.go]
compare @[internal/server.go] and @[internal/router.go]
```

Type `@[` and seek suggests files from the current directory. Attached files are read locally and sent to your model provider with that question.

### History

```bash
seek --history "tcp handshake"
seek --recent
seek --recent 20 --project .
seek --stats
seek --resume
seek --resume <id>
seek --open <id>
```

`seek --resume` lists saved chats; `seek --resume <id>` reopens the whole thread ending at that entry.

### Commands

Type `/` in the input to see them all.

| Command | |
| --- | --- |
| `/settings` | change and save defaults: start inline or full screen, theme, answer style, provider, model, keys, search, history |
| `/provider <name> [model]` | switch provider and save it |
| `/model <id>` | switch model and save it; suggestions come from the provider's list |
| `/models` | list models, with prices where reported |
| `/usage` | tokens and cost this session, rate limits, and quota where the provider reports it |
| `/mode <style>` | concise, learning, explanatory or oneliner, saved |
| `/new`, `/resume [id]` | start fresh or continue a saved chat |
| `/copy`, `/code`, `/open <n>` | copy the chat, copy a code block, open source n |
| `/retry` | ask the last question again |
| `/context [on\|off]` | show or toggle project context |
| `/history <q>`, `/recent`, `/stats` | browse saved chats |
| `/depth`, `/results`, `/toggle`, `/show`, `/help`, `/exit` | search depth, result count, theme, settings, help, quit |

![The /settings panel](assets/settings.png)

## Keys

| Key | Inline | Full screen |
| --- | --- | --- |
| `enter` | ask or follow up | ask (`f` opens the input) |
| `↑` | edit the last question | scroll |
| `esc` | stop an answer, clear input | back, stop an answer |
| `ctrl+o` | open the reader | back to inline |
| `ctrl+r` | retry after an error | retry after an error |
| `j` / `k`, `tab`, `/`, `y`, `Y` | | scroll, sources, find, copy answer, copy code |
| `ctrl+c` | quit | quit |

seek is one binary with no background services.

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
| `assets` | the README gif and screenshots, with the VHS tapes that record them |
