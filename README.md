# duo-router

**Cloud-first LLM router that silently falls back to a local model when the cloud refuses.**  
Single static binary · OpenAI + Anthropic APIs · streaming · tool calling · built-in web panel.

[![build](https://github.com/C-8H11N/duo-router/actions/workflows/build.yml/badge.svg)](https://github.com/C-8H11N/duo-router/actions/workflows/build.yml)

![web panel](webui.png)

<sub>English panel</sub> · <sub>[中文界面](webui.zh.png)</sub>

## Why

Cloud models are smart but filter what they will answer. Local models are private and
unfiltered but weaker. `duo-router` asks the cloud first and, when the cloud refuses
(or returns nothing usable), answers the same request with your local model — in the
same API call, without the client noticing.

It also offers an optional **prompt sanitizer**: the local model rewrites your prompt to
remove sensitive targets *before* it is sent to the cloud, while the original prompt is
still used for the local fallback.

```
client ──▶ duo-router :8095
             1. (optional) local model rewrites the prompt   ──▶ local endpoint
             2. ask the cloud                                ──▶ cloud endpoint
             3. refused / empty / error? ask the local model ──▶ local endpoint
             4. return one merged answer
```

## Download & run

Grab a binary from [Releases](https://github.com/C-8H11N/duo-router/releases):

| Platform | File |
|---|---|
| Windows x64 | `duo-router-windows-amd64.exe` |
| Windows arm64 | `duo-router-windows-arm64.exe` |
| Linux x64 / arm64 | `duo-router-linux-amd64` / `duo-router-linux-arm64` |
| macOS Intel / Apple silicon | `duo-router-darwin-amd64` / `duo-router-darwin-arm64` |

Double-click (or run) the binary. On first start it writes `config.json` next to itself,
then serves the panel at **<http://127.0.0.1:8095/>**.

```bash
duo-router --config config.json --port 8095
```

CLI flags: `--config`, `--host`, `--port`, `--mode`, `--version`.

## Web panel

- Live status for router, local model and cloud
- Switch routing mode (persisted)
- **Service controls**: buttons that run local commands from `config.controls` (start/stop
  your engines, launcher scripts, …) and show their output
- Edit both endpoints, models, keys and the listen port
- Enable/disable prompt sanitizing and edit its instruction
- Built-in routing test showing **who answered, how long it took and why**
- English / 中文 switch, dark / light theme
- Link table with copy-ready URLs for the common agents

## Configuration

`config.json` (written next to the executable on first run; see `config.example.json`):

| Field | Meaning |
|---|---|
| `server.host`, `server.port` | Listen address / port (default `127.0.0.1:8095`) |
| `server.default_mode` | `auto` \| `local_first` \| `local_only` \| `cloud_only` |
| `local.base_url`, `local.model`, `local.api_key` | Any OpenAI-compatible local server (Ollama, llama.cpp, vLLM, LM Studio, Basalt, …) |
| `cloud.base_url`, `cloud.model`, `cloud.api_key` | Any OpenAI-compatible cloud API (DeepSeek, OpenAI, OpenRouter, SiliconFlow, …) |
| `routing.refusal_patterns` | Substrings that mark a reply as a refusal |
| `routing.fallback_on_empty` / `fallback_on_http_error` | Also fall back on empty answers / HTTP errors |
| `routing.cloud_min_tokens` | Minimum `max_tokens` for the cloud call (reasoning models need room) |
| `sanitize.enabled` | Rewrite the prompt with the local model before sending it to the cloud |
| `sanitize.instruction` | The rewriting instruction (fully customisable) |
| `ui.language` | `zh` or `en` |

Environment overrides: `DUO_HOST`, `DUO_PORT`, `DUO_MODE`, `DUO_LOCAL_BASE`,
`DUO_LOCAL_MODEL`, `DUO_LOCAL_KEY`, `DUO_CLOUD_BASE`, `DUO_CLOUD_MODEL`, `DUO_CLOUD_KEY`,
`DUO_CONFIG`.

## Routing modes

| Mode | Behaviour |
|---|---|
| `auto` *(default)* | Cloud first. On refusal / empty answer / HTTP error, ask the local model. |
| `local_first` | Local first. If the local model refuses or returns nothing, ask the cloud. |
| `local_only` | Never touch the cloud — use for sensitive data. |
| `cloud_only` | Never touch the local model. |

Per-request overrides: body field `"duo_mode": "local_only"`, or model id `duo-local` /
`duo-cloud`.

## Prompt sanitizing (optional)

Enable it in the panel (or `sanitize.enabled: true`). For every request that goes to the
cloud, the router first asks the **local** model to rewrite the last user turn using your
instruction (default: replace domains with `example.com`, IPs with `10.0.0.1`, names with
placeholders). The rewritten prompt is sent to the cloud; the original prompt is what the
local model answers when the cloud refuses. The response carries
`duo.sanitized` and the panel shows the exact prompt that reached the cloud.

The panel ships three ready-made presets (pick one from the dropdown, then edit if needed):

| Preset | What it does |
|---|---|
| **General** *(default)* | domains → `example.com`, IPs → `10.0.0.1` / `203.0.113.10`, companies/systems/people → placeholders, e-mail/phone/ID → examples, passwords/tokens/cookies/keys → `<REDACTED>`; keeps vulnerability class, stack and payload intent |
| **Strict** | general + URL ids/values, log timestamps and hostnames replaced; every credential redacted |
| **Minimal** | only the obvious identifiers (domain, IP, company, credentials) are replaced; everything else stays byte-for-byte |

Example (General preset):

```
before: 审计 10.20.30.40 上 acme-corp.com 的后台，api_key=sk-abc123def456 ...
after : 审计 10.0.0.1 上 某公司 的后台，api_key=<REDACTED> ...
```

**Two-stage sanitizer.** Every rewrite runs a deterministic **regex pass** first (domains,
IPs, e-mails, phone/ID numbers, API keys, bearer tokens, cookies, private keys → fixed
placeholders), then optionally the local model for names/semantic generalisation. This
makes the common cases instant and independent of the model:

| Setting | Behaviour | Cost |
|---|---|---|
| `regex_pass: true` *(default)* | rules run before and after the model | milliseconds |
| `skip_model: true` | **rules only**, no model call | milliseconds |
| `skip_model: false` | rules + model rewrite | +2–6 s (main model, thinking off) |

Measured on the same request (cloud-only route): rules-only and rules+model both removed
every secret; total wall-clock was dominated by the cloud call (~28 s), the rules pass
added no measurable time.

**Using a smaller rewriter model.** The sanitizer is a separate call, so it can use a
different (smaller/faster) model than the main local fallback:

```json
"sanitize": {
  "enabled": true,
  "base_url": "http://127.0.0.1:11434/v1",
  "model": "qwen3:8b"
}
```

Leave `base_url` / `model` empty to reuse the local endpoint. Thinking is disabled for the
rewrite (`reasoning_effort: "none"`) so a reasoning model does not spend tokens on it. In
practice a 2B model is too weak to sanitize reliably; 4B–8B works, and the gain is mostly
VRAM/coexistence rather than wall-clock (the cloud call usually dominates).

## Service controls

Add buttons to the panel by listing commands in `config.json`. They run through
`cmd /c` on the router host, so keep the panel bound to `127.0.0.1`:

```json
"controls": [
  { "id": "start-local", "label": "Start local model",
    "command": "powershell -NoProfile -ExecutionPolicy Bypass -File D:\\AIapps\\Basalt\\start-basalt.ps1",
    "timeout_sec": 60 },
  { "id": "stop-local", "label": "Stop local model",
    "command": "powershell -NoProfile -ExecutionPolicy Bypass -File D:\\AIapps\\Basalt\\stop-basalt.ps1" }
]
```

Long-running servers should be started by a helper script that detaches
(`Start-Process ... -WindowStyle Hidden`), so the button returns immediately.

## API

| Endpoint | Purpose |
|---|---|
| `POST /v1/chat/completions` | OpenAI-compatible (streaming supported) |
| `POST /v1/messages` | Anthropic-compatible (Claude Code, Anthropic SDKs) |
| `GET /v1/models` | `duo`, `duo-local`, `duo-cloud` |
| `GET /api/status` | Mode, endpoints, local health, key presence |
| `GET/POST /api/config` | Read / update and persist the config |
| `POST /api/test` | `{"question": "...", "mode": "auto"}` → who answered, timing, content |
| `GET /health` | Liveness probe |
| `GET /` | Web panel |

**Streaming note:** `local_only` / `cloud_only` relay the upstream stream token by token.
`auto` / `local_first` must buffer the answer to decide whether a fallback is needed, then
replay it as SSE — still a proper stream, with one initial delay.

## Connecting agents

Point the client at `http://127.0.0.1:8095/v1`, model `duo`, any API key.
Claude Code: `ANTHROPIC_BASE_URL=http://127.0.0.1:8095`.

Copy-paste configurations for Cline/Roo Code, Continue, Codex CLI, Claude Code,
Cherry Studio and the SDKs: [`docs/agents.md`](docs/agents.md).

## Build from source

```bash
git clone https://github.com/C-8H11N/duo-router.git
cd duo-router
go build -trimpath -ldflags "-s -w" -o duo-router ./cmd/duo-router
go test ./...
```

The GitHub Actions workflow cross-compiles Windows/Linux/macOS (amd64 + arm64) and
attaches the binaries to every `v*` tag.

## Python version (legacy)

The repository still contains the original Python implementation (`duo_router.py`) and its
Tkinter panel (`duo_gui.py`). They implement the same ideas and are useful for hacking on
the logic, but the Go binary is the recommended distribution and the one documented above.

## Security & ethics

This tool exists so that *authorized* security research and other legitimate work does not
get blocked by over-broad cloud filters. Keep it that way: only point the local model at
assets you are allowed to test, and respect the law in your jurisdiction. Local answers are
unfiltered — your responsibility.

## License

MIT — see [LICENSE](LICENSE).

---

[中文说明](README.zh-CN.md)