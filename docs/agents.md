# Connecting agents to duo-router

The router exposes both **OpenAI** and **Anthropic** compatible APIs:

- OpenAI base URL: `http://127.0.0.1:8095/v1`
- Anthropic base URL: `http://127.0.0.1:8095`
- Model name: `duo` (or `duo-local` / `duo-cloud` to pin a side)
- API key: anything (the router holds the real keys)

## Cline / Roo Code (VS Code)

| Setting | Value |
|---|---|
| API Provider | `OpenAI Compatible` |
| Base URL | `http://127.0.0.1:8095/v1` |
| API Key | `sk-local` (any) |
| Model ID | `duo` |

## Continue (config.yaml)

```yaml
models:
  - name: duo
    provider: openai
    model: duo
    apiBase: http://127.0.0.1:8095/v1
    apiKey: sk-local
    roles: [chat, edit, apply]
```

## Codex CLI (~/.codex/config.toml)

```toml
[model_providers.duo]
name = "duo-router"
base_url = "http://127.0.0.1:8095/v1"
env_key = "DUO_KEY"
wire_api = "chat"

[profiles.duo]
model = "duo"
model_provider = "duo"
```

```bash
export DUO_KEY=sk-local   # PowerShell: $env:DUO_KEY="sk-local"
codex --profile duo
```

## Claude Code

The router implements the Anthropic Messages API, so Claude Code can use it directly:

```bash
export ANTHROPIC_BASE_URL=http://127.0.0.1:8095
export ANTHROPIC_AUTH_TOKEN=sk-local
export ANTHROPIC_MODEL=duo
export CLAUDE_CODE_MAX_CONTEXT_TOKENS=262144   # optional, silences the 200k warning
claude
```

## Cherry Studio / Chatbox / Open WebUI

Add an OpenAI provider:
`Base URL = http://127.0.0.1:8095/v1`, `API Key = sk-local`, `Model = duo`.

## OpenAI SDK

```python
from openai import OpenAI

client = OpenAI(base_url="http://127.0.0.1:8095/v1", api_key="sk-local")
r = client.chat.completions.create(
    model="duo",
    messages=[{"role": "user", "content": "hello"}],
    extra_body={"duo_mode": "auto"},   # override the routing mode per request
)
print(r.choices[0].message.content, r.model_dump().get("duo"))
```

## Anthropic SDK

```python
from anthropic import Anthropic

client = Anthropic(base_url="http://127.0.0.1:8095", api_key="sk-local")
msg = client.messages.create(
    model="duo", max_tokens=512,
    messages=[{"role": "user", "content": "hello"}],
)
print(msg.content[0].text)
```

## Pinning a side

- `duo-local` → always the local model (sensitive data)
- `duo-cloud` → always the cloud model (no fallback)
- or send `"duo_mode": "local_only"` / `"cloud_only"` in the request body.
## Notes

- The Go binary serves the control panel at `http://127.0.0.1:8095/`; the API base URL is
  `http://127.0.0.1:8095/v1` (OpenAI) or `http://127.0.0.1:8095` (Anthropic).
- Prompt sanitizing is transparent to clients: it happens inside the router before the
  cloud call. Turn it on in the panel or set `sanitize.enabled: true` in `config.json`.
- To force one side regardless of the default mode, send `"duo_mode": "local_only"` /
  `"cloud_only"` in the request body, or use the model ids `duo-local` / `duo-cloud`.
