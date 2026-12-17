# ChatPlayground Go (`chatplayground-go`)

[![Go Version](https://img.shields.io/badge/Go-%3E%3D1.27.1-blue.svg)](https://go.dev/)
[![License: MIT](https://img.shields.io/badge/License-MIT-green.svg)](LICENSE)
[![Bubble Tea](https://img.shields.io/badge/TUI-Bubble%20Tea-purple.svg)](https://github.com/charmbracelet/bubbletea)
[![Glamour](https://img.shields.io/badge/Markdown-Glamour-pink.svg)](https://github.com/charmbracelet/glamour)

> A single-binary Go client for [ChatPlayground AI](https://web.chatplayground.ai/) with browserless token renewal, parallel multi-model benchmarking, an interactive Bubble Tea terminal UI, and an OpenAI-compatible proxy.

---

## ✨ Why Go?

| Metric / Feature | Node.js CLI | `chatplayground-go` |
| :--- | :--- | :--- |
| **Cold Start Startup** | ~150–300 ms | **< 5 ms** (Instant) |
| **Runtime Dependency** | Node.js + NPM | Single Go binary for normal use; interactive login requires the separate Node.js CLI |
| **Clerk Token Refresh** | Headless Chromium | **REST first**, with a Windows-only browser fallback |
| **Multi-Model Query** | Sequential | **Concurrent Fan-Out / Fan-In** |
| **Terminal Experience** | Text REPL | **Bubble Tea TUI + Glamour Markdown** |

---

## 🚀 Key Capabilities

### 1. ⚡ Instant Cold Start & Pipeline Workflows
Perfect for Git hooks, shell scripts, and hotkey automation where Node startup overhead is noticeable.
Piped stdin is used when no prompt argument is given, so a task that needs both
carries its material in the prompt:

```bash
chatplayground-go "Review this diff for memory leaks and edge cases:
$(git diff)"

# With no prompt argument, the piped text becomes the prompt
printf '%s\n' 'Explain Raft consensus' | chatplayground-go
```

Standard queries and one-shot `chat` commands write successful replies without
prompt decorations when stdout is piped, so the reply can feed another tool.

### 2. 🏁 Parallel Multi-Model Benchmarking
By default, query `claude-sonnet-5-l`, `glm-5.3-flash`, and `deepseek-v4-pro` concurrently:
```bash
chatplayground-go compare "Explain the fundamental trade-offs between B-Trees and LSM-Trees"
```
Once all queries finish, the benchmark prints each model's elapsed time and reply (or error).

### 3. 🔄 Browserless Pure-REST Clerk Token Renewal
Token renewal first calls Clerk's Frontend API directly, using the stored session ID
and the `__client` cookie when available (otherwise `__session`):
```
POST https://clerk.chatplayground.ai/v1/client/sessions/{sessionId}/tokens
```
```bash
# Mint a token now; --json is the form a timer or a health probe reads
chatplayground-go refresh --json
```
`refresh` reads the saved credentials, retries REST renewal once, and can fall
back to a Node.js browser helper on Windows. It exits non-zero if all applicable
attempts fail. `--json` reports the result without printing the token.

### 4. 📊 What the plan actually allows
`models` reports global catalog flags. `usage` reads `/api/me` for this
account's plan, daily image and prompt counters with reset times, and compare
slots. Use JSON to inspect the full response:
```bash
chatplayground-go usage
chatplayground-go usage --json | jq '.entitlement'
```

### 5. 🖥️ Interactive Terminal UI (TUI)
Built with [Bubble Tea](https://github.com/charmbracelet/bubbletea), [Lip Gloss](https://github.com/charmbracelet/lipgloss), and [Glamour](https://github.com/charmbracelet/glamour):
```bash
chatplayground-go tui
```
- Streaming text with syntax-highlighted Markdown rendering when a reply completes
- <kbd>Tab</kbd> to cycle between models on the fly
- Smooth viewport scrolling with conversation memory

### 6. 🎨 Image Generation
Without `--model`, the CLI selects the first non-premium image model in the live
catalog. If the catalog is unavailable or has no match, it falls back to
`gpt-image-2.5-sunburst`. Use `models --json` to look up current model IDs for an override.
```bash
chatplayground-go image --size 1536x1024 -o city.png "A peaceful cyberpunk tea shop in Kyoto"
chatplayground-go image --json -o icon.png "a red panda librarian"
```
`--json` prints `{id, url, prompt, model, size}` plus `path` if the image was
downloaded, or `{"error": …}` with a non-zero exit when generation fails.

### 7. 💬 Self-Contained Chat
No local server or daemon is needed: the thread lives upstream under a
conversation ID, and the transcript is mirrored to `~/.chatplayground/sessions/<name>.json`
(0600). A second run with the same `-s` name resumes that thread if it still exists upstream.
```bash
chatplayground-go chat                      # interactive, session "default"
chatplayground-go chat -m gemini-3.8-flash-l -s work
chatplayground-go chat -s work "and what did I just ask?"   # one-shot, same thread
```
Inside the prompt: `/new` (fresh thread), `/model <id>`, `/models`, `/status`,
`/help`, `/exit`. Only the new prompt is sent on each turn: the upstream endpoint
keeps the conversation and rejects a resent transcript.

---

## 📦 Building & Installation

### Build from Source
Requires Go 1.27.1 or later.

```bash
git clone https://github.com/shaoyanji/chatplayground-go.git
cd chatplayground-go
go build -o chatplayground-go .
```

On Windows, use `go build -o chatplayground-go.exe .`.

### Install Globally via Go
```bash
go install github.com/shaoyanji/chatplayground-go@latest
```

---

## 🛠️ Command Reference

For interactive browser login, install the separate Node.js `chatplayground`
CLI on `PATH`; `chatplayground-go login` delegates to its `login` command.
If you already have a session token, you can instead save it with
`chatplayground-go login <token>` or set `CHATPLAYGROUND_TOKEN` to use it
without saving it. Saving a token alone does not establish a renewable session;
REST renewal also needs the stored Clerk session ID.

```text
USAGE:
  chatplayground-go [options] [prompt]
  chatplayground-go <command> [options] [prompt]

COMMANDS:
  login [token]           Delegate browser login or save an existing token
  chat, repl [-m id] [-s name] [prompt]
                          Self-contained streaming chat (server-side thread)
  models, list [--json]   Catalog; --json adds active/premium_only/tier/credit_weight
  status [--json]         Saved auth state and user; JSON includes credential age
  usage [--json]          Entitlement, limits and counters for this account
  refresh [--json]        Renew the saved Clerk token; exits 1 on failure
  image [-m id] [-s size] [-o file] [--json] [prompt]
                          Generate an image, optionally downloading it
  compare, benchmark [prompt]
                          Parallel comparison across three models
  tui                     Interactive Bubble Tea terminal UI
  serve [--addr host:port] [--tools-emulate]
                          OpenAI-compatible /v1 endpoint

OPTIONS (before the prompt):
  -m, --model <id>        Target model (default for standard queries: gemini-3.8-flash-l)
  -s, --session <name>    Chat session name (chat/repl only; default: default)
  -s, --size <size>       Image size (default: 1024x1024; also 1536x1024 or 1024x1536)
  -o, --output <file>     Download path for image generation
  -h, --help              Show help
  -v, --version           Show version
```

Piped stdin supplies the prompt for a standard query, `compare`, or `image`
only when no prompt argument is given. The legacy `-i` / `--image` vision
input flag is not supported by the current chat route.

`models --json` reports global catalog flags, not account entitlements. For
example, to list IDs not marked premium-only:

```bash
chatplayground-go models --json | jq -r '.[] | select(.premium_only | not) | .id'
```

`CHATPLAYGROUND_BASE_URL` overrides the upstream API origin
(default: `https://web.chatplayground.ai`), not the Clerk renewal endpoint.

---

## 🛰️ OpenAI-compatible API

`chatplayground-go serve` exposes the same account as a standard OpenAI endpoint,
so an OpenAI-compatible client or an agent harness can use a base URL instead of
a CLI.

```bash
chatplayground-go serve                                    # http://127.0.0.1:8787/v1
chatplayground-go serve --addr 127.0.0.1:8787 --tools-emulate
```

| Endpoint | What it does |
| :--- | :--- |
| `GET /v1/models` | Chat model IDs from the live catalog. No upstream token needed. |
| `POST /v1/chat/completions` | Chat, streamed or not. Accepts text from OpenAI `messages`. |
| `GET /healthz` | Liveness. |

For upstream requests, the proxy uses the account's saved session in
`~/.chatplayground/auth.json`, or `CHATPLAYGROUND_TOKEN` in preference to that file
when looking up a token. Interactive login to create a
session still requires the separate Node.js CLI. After an upstream 401, the
proxy retries with a token renewed via Clerk REST if renewal succeeds; the
initial lookup of saved credentials can also use the Windows helper described above.

**Tool calls.** The chat endpoint returns plain text and has no `tools` support,
so tool calling is emulated and off by default. With `--tools-emulate` the tool
schemas from the request are included in the prompt. If the model answers with a
parseable fenced `tool_call` block, the proxy returns an OpenAI `tool_calls` field
with `finish_reason: "tool_calls"`. Replies are buffered when emulating tool calls
so the proxy can parse the complete block. Without the flag, `tools` are ignored
and the model's text comes back untouched.

The proxy does not validate incoming API keys. Keep it on loopback unless you
provide access controls separately. If your local client requires a key, use a
placeholder:

```bash
export OPENAI_BASE_URL=http://127.0.0.1:8787/v1
export OPENAI_API_KEY=local
```

`GET /v1/models` lists each model's catalog slug, falling back to `botId` if
the slug is missing.

## 🏗️ Architecture

```
chatplayground-go/
├── main.go               # Command dispatcher & flag parser
├── pkg/
│   ├── api/              # Upstream REST client, streaming chat, catalog, and images
│   ├── auth/             # Saved credentials and Clerk token renewal
│   ├── benchmark/        # Parallel multi-model benchmarking
│   ├── repl/             # Interactive and one-shot chat with saved sessions
│   ├── server/           # OpenAI-compatible HTTP proxy with optional tool emulation
│   └── tui/              # Bubble Tea TUI with Glamour rendering
├── go.mod
├── go.sum
├── LICENSE
└── README.md
```

---

## 📄 License

[MIT License](LICENSE)
