# duo-router

**云端优先、被拒绝时自动改用本地模型回答的 LLM 路由代理。**

![截图](gui.zh.png)

<sub>中文界面</sub> · <sub>[English UI](gui.png)</sub>

云端模型聪明但有内容审核，本地模型私有、无审核但能力弱一些。`duo-router`
把两者结合起来：请求先发给云端，云端**拒绝回答 / 返回空 / 报错**时，同一个
请求会自动改用你的本地模型回答，客户端无感知。

支持 **OpenAI**（`/v1/chat/completions`）和 **Anthropic**（`/v1/messages`）
两种协议，支持**流式**和**工具调用**；两侧后端只要兼容 OpenAI 格式即可
（DeepSeek、OpenAI、OpenRouter、硅基流动、Ollama、llama.cpp、vLLM、
LM Studio、Basalt 等）。

## 特性

- **按拒答自动降级**：关键词检测 + 空回答 + HTTP 错误三种兜底
- **四种路由模式**：`auto`（云端→本地）、`local_first`、`local_only`、`cloud_only`
- **双协议**：OpenAI Chat Completions 与 Anthropic Messages，均带流式 SSE
- **工具调用互通**：OpenAI `tools/tool_calls` 与 Anthropic `tool_use/tool_result` 双向转换
- **完全可配置**：本地/云端地址、模型、Key、端口，支持配置文件 / 环境变量 / 命令行
- **纯标准库**：路由器无需 `pip install`；控制台用 tkinter（Python 自带）
- **图形控制台**：改配置、切模式、启停服务、测试路由；**中英文界面可随时切换**（记在 `config.json` 的 `ui.language`）

## 快速开始

```bash
git clone https://github.com/<you>/duo-router.git
cd duo-router
cp config.example.json config.json     # 修改地址和 Key
python duo_router.py --config config.json
```

默认监听 `http://127.0.0.1:8095`。控制台：`python duo_gui.py`。

```bash
curl http://127.0.0.1:8095/v1/chat/completions \
  -H "Content-Type: application/json" \
  -d '{"model":"duo","messages":[{"role":"user","content":"你好"}],"stream":false}'
```

## 配置

| 字段 | 说明 |
|---|---|
| `server.host` / `server.port` | 监听地址与端口 |
| `server.default_mode` | 默认路由模式 |
| `local.base_url` / `local.model` / `local.api_key` | 本地模型（任意 OpenAI 兼容端点） |
| `cloud.base_url` / `cloud.model` / `cloud.api_key` | 云端模型（任意 OpenAI 兼容端点） |
| `routing.refusal_patterns` | 判定“拒答”的关键词列表 |
| `routing.fallback_on_empty` / `fallback_on_http_error` | 空回答 / 报错是否降级 |
| `routing.cloud_min_tokens` | 云端最小 max_tokens（推理模型思考会吃 token） |
| `routing.timeout_cloud_sec` / `timeout_local_sec` | 两侧超时 |

环境变量覆盖：`DUO_HOST`、`DUO_PORT`、`DUO_MODE`、`DUO_LOCAL_BASE`、
`DUO_LOCAL_MODEL`、`DUO_LOCAL_KEY`、`DUO_CLOUD_BASE`、`DUO_CLOUD_MODEL`、
`DUO_CLOUD_KEY`、`DUO_CONFIG`。

## 路由模式

| 模式 | 行为 |
|---|---|
| `auto`（默认） | 先云端；拒答/空回答/报错 → 本地 |
| `local_first` | 先本地；本地拒答 → 云端 |
| `local_only` | 只用本地（敏感数据用这个） |
| `cloud_only` | 只用云端 |

客户端可以在请求体里加 `"duo_mode": "local_only"` 单次覆盖。

## 接口

| 接口 | 说明 |
|---|---|
| `POST /v1/chat/completions` | OpenAI 兼容，`stream: true` 走 SSE |
| `POST /v1/messages` | Anthropic 兼容（Claude Code / Anthropic SDK） |
| `GET /v1/models` | 返回 `duo`、`duo-local`、`duo-cloud` |
| `GET /api/status` | 当前模式、端点、本地健康状态 |
| `POST /api/config` | 热更新配置并持久化 |
| `POST /api/test` | 测试一次路由，返回谁回答、耗时 |
| `GET /health` | 存活探测 |

**流式说明**：`local_only`/`cloud_only` 是真·逐 token 转发；`auto`/`local_first`
需要先拿到完整回答才能判断是否降级，因此先缓冲再以 SSE 回放（客户端仍是流式，只是首字延迟一次生成时间）。

## 接入 Agent

见 [`docs/agents.md`](docs/agents.md)，包含 Cline/Roo Code、Continue、Codex CLI、
Claude Code、Cherry Studio、Open WebUI 等配置。

要点：客户端地址填 `http://127.0.0.1:8095/v1`，模型名 `duo`，Key 随便；
Claude Code 用 `ANTHROPIC_BASE_URL=http://127.0.0.1:8095`。

## 限制

- 拒答检测是关键词启发式，按需调整 `refusal_patterns`
- `auto` 模式下流式为“缓冲后回放”
- 无多轮状态，历史由客户端维护

## 安全与合规

本工具用于**授权范围内**的安全研究等合法场景，避免被过宽的云端审核误伤。
本地模型输出无过滤，请自行承担使用责任，并遵守所在地法律法规。

## 许可证

MIT，见 [LICENSE](LICENSE)。