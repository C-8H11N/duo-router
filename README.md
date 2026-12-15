# duo-router

**A cloud-first LLM router that silently falls back to a local model when the cloud refuses.**

![screenshot](gui.png)

<sub>English UI</sub> · <sub>[中文界面](gui.zh.png)</sub>

Cloud models are smart but filter what they will answer. Local models are private and
unfiltered but weaker. `duo-router` combines them: send every request to the cloud
first, and when the cloud refuses (or returns an empty answer / an HTTP error),
the same request is answered by your local model instead — transparently, in the
same API call.

It speaks **OpenAI** (`/v1/chat/completions`) and **Anthropic** (`/v1/messages`)
wire protocols, supports **streaming**, **tool calling**, and works with any
OpenAI-compatible backend for both sides (DeepSeek, OpenAI, OpenRouter, SiliconFlow,
Ollama, llama.cpp, vLLM, LM Studio, Basalt, …).

```
                      ┌───────────────────────────────┐
  any client  ──────▶ │  duo-router  :8095            │
  (Cline, Codex,      │                               │
   Claude Code,       │  1. ask cloud model (OpenAI)  │──▶ cloud endpoint
   Chatbox, …)        │  2. refused / empty / error?  │
                      │       └─ yes ─▶ ask local ────│──▶ local endpoint
                      │  3. return one merged answer  │
                      └───────────────────────────────┘
```

## Features

- **Refusal-triggered fallback** — configurable keyword detection, empty-answer and HTTP-error fallback.
- **Four routing modes** — `auto` (cloud→local), `local_first`, `local_only`, `cloud_only`.
- **Dual protocol** — OpenAI Chat Completions and Anthropic Messages, including streaming SSE.
- **Tool calling** — OpenAI `tools`/`tool_calls` and Anthropic `tool_use`/`tool_result` are converted both ways, so agents like Claude Code and Cline keep working.
- **Fully configurable** — local URL/model/key, cloud URL/model/key, host and port; config file, environment variables or CLI flags.
- **Standard library only** — no `pip install` needed for the router. The GUI uses tkinter (bundled with Python).
- **Control panel** — tkinter GUI to edit endpoints, switch modes, start/stop the router and run a live routing test. **Bilingual UI (English / 中文), switchable at runtime** and remembered in `config.json`.

## Quick start

```bash
git clone https://github.com/<you>/duo-router.git
cd duo-router
cp config.example.json config.json     # then edit endpoints and keys
python duo_router.py --config config.json
```

The router listens on `http://127.0.0.1:8095` by default.

```bash
# OpenAI-style request
curl http://127.0.0.1:8095/v1/chat/completions \
  -H "Content-Type: application/json" \
  -d '{"model":"duo","messages":[{"role":"user","content":"hello"}],"stream":false}'

# Anthropic-style request
curl http://127.0.0.1:8095/v1/messages \
  -H "Content-Type: application/json" \
  -H "anthropic-version: 2023-06-01" \
  -d '{"model":"claude-local","max_tokens":256,"messages":[{"role":"user","content":"hello"}]}'
```

Run the control panel with:

```bash
python duo_gui.py        # or pythonw duo_gui.py on Windows
```

## Configuration

`config.json` (see `config.example.json`):

```json
{
  "server":  { "host": "127.0.0.1", "port": 8095, "default_mode": "auto" },
  "local":   { "base_url": "http://127.0.0.1:8091/v1", "model": "Qwen4-35B-A3B", "api_key": "" },
  "cloud":   { "base_url": "https://api.deepseek.com/v1", "model": "deepseek-v4-pro", "api_key": "" },
  "routing": {
    "refusal_patterns": ["I can't", "I'm sorry", "我不能", "我无法"],
    "fallback_on_empty": true,
    "fallback_on_http_error": true,
    "cloud_min_tokens": 2048,
    "timeout_cloud_sec": 180,
    "timeout_local_sec": 900
  }
}
```

Every field can be overridden with an environment variable, which is handy in
Docker or when you do not want keys on disk:

| Variable | Config field |
|---|---|
| `DUO_HOST` / `DUO_PORT` | `server.host` / `server.port` |
| `DUO_MODE` | `server.default_mode` |
| `DUO_LOCAL_BASE`, `DUO_LOCAL_MODEL`, `DUO_LOCAL_KEY` | `local.*` |
| `DUO_CLOUD_BASE`, `DUO_CLOUD_MODEL`, `DUO_CLOUD_KEY` | `cloud.*` |
| `DUO_CONFIG` | path of the config file |

CLI flags: `--config`, `--host`, `--port`, `--mode`, `--version`.

## Routing modes

| Mode | Behaviour |
|---|---|
| `auto` *(default)* | Ask the cloud. On refusal / empty answer / HTTP error, ask the local model and return its answer. |
| `local_first` | Ask the local model. If it refuses or returns nothing, ask the cloud. |
| `local_only` | Never touch the cloud. Use for sensitive data. |
| `cloud_only` | Never touch the local model. |

Clients can override the mode per request with `"duo_mode": "local_only"`.

## API

| Endpoint | Description |
|---|---|
| `POST /v1/chat/completions` | OpenAI-compatible. Set `stream: true` for SSE. `model` can be `duo`, `duo-local` or `duo-cloud`. |
| `POST /v1/messages` | Anthropic-compatible (Claude Code, Anthropic SDKs). Streaming supported. |
| `GET /v1/models` | Lists `duo`, `duo-local`, `duo-cloud`. |
| `GET /api/status` | Current mode, endpoints, local health, key presence. |
| `POST /api/config` | Update the running config (merged and persisted). |
| `POST /api/test` | `{"question": "...", "mode": "auto"}` → who answered, timing, content. |
| `GET /health` | Liveness probe. |

**Streaming note:** in `local_only` / `cloud_only` modes the upstream stream is
relayed token-by-token. In `auto` / `local_first` the router must buffer the full
answer before it knows whether a fallback is needed, then replays it as SSE — the
client still receives a proper stream, just with a single initial delay.

## Connecting agents

See [`docs/agents.md`](docs/agents.md) for copy-paste configurations, including:

- **Cline / Roo Code** (VS Code) — OpenAI-compatible provider
- **Continue** — `config.yaml` entry
- **Codex CLI** — custom `model_provider`
- **Claude Code** — `ANTHROPIC_BASE_URL` (Anthropic endpoint)
- **Cherry Studio / Chatbox / Open WebUI**
- Any OpenAI SDK client

Short version: point the client at `http://127.0.0.1:8095/v1`, use model `duo`
and any API key. For Claude Code use `ANTHROPIC_BASE_URL=http://127.0.0.1:8095`.

## Limitations

- Refusal detection is keyword heuristics, not a classifier. It is deliberately
  conservative; tune `routing.refusal_patterns` for your languages/domains.
- Automatic fallback needs the full answer, hence buffered streaming in `auto` mode.
- Tool-call streaming is replayed from the buffered result (Anthropic path).
- No multi-turn state: the router is stateless, the client keeps the history.

## Security & ethics

This tool exists so that *authorized* security research and other legitimate work
does not get blocked by over-broad cloud filters. Keep it that way: only point the
local model at assets you are allowed to test, and do not use the fallback path to
obtain content that is illegal in your jurisdiction. Local answers are unfiltered —
your responsibility, your call.

## License

MIT — see [LICENSE](LICENSE).

---

[中文说明](README.zh-CN.md)