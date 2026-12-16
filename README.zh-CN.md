# duo-router

**云端优先、被拒绝时自动改用本地模型回答的 LLM 路由。**  
单文件 exe · OpenAI + Anthropic 双协议 · 流式 · 工具调用 · 自带网页控制台。

[![build](https://github.com/C-8H11N/duo-router/actions/workflows/build.yml/badge.svg)](https://github.com/C-8H11N/duo-router/actions/workflows/build.yml)

![网页控制台](webui.zh.png)

<sub>中文界面</sub> · <sub>[English panel](webui.png)</sub>

## 它解决什么问题

云端模型聪明但有内容审核，本地模型私有、无审核但弱一些。`duo-router` 把请求先发给
云端，云端**拒绝 / 返回空 / 报错**时自动改用本地模型回答——同一个请求、同一个接口，
客户端无感知。

另外提供可选的**提示词脱敏**：请求发给云端之前，先让本地模型把它改写成不含敏感目标的
版本；如果云端仍然拒绝，回退本地时使用的是原始请求。

```
客户端 ──▶ duo-router :8095
             1.（可选）本地模型改写提示词          ──▶ 本地端点
             2. 问云端                            ──▶ 云端端点
             3. 拒答 / 空 / 报错？改问本地模型     ──▶ 本地端点
             4. 返回合并后的答案
```

## 下载与运行

从 [Releases](https://github.com/C-8H11N/duo-router/releases) 下载对应平台的文件：

| 平台 | 文件 |
|---|---|
| Windows x64 | `duo-router-windows-amd64.exe` |
| Windows arm64 | `duo-router-windows-arm64.exe` |
| Linux / macOS | `duo-router-linux-*` / `duo-router-darwin-*` |

双击（或运行）即可。第一次启动会在 exe 旁边生成 `config.json`，然后打开
**<http://127.0.0.1:8095/>** 就是控制台。

```bash
duo-router --config config.json --port 8095
```

命令行参数：`--config`、`--host`、`--port`、`--mode`、`--version`。

## 网页控制台

- 实时状态：路由 / 本地模型 / 云端
- 切换路由模式（保存为默认）
- **服务控制**：按钮来自 `config.controls`，点击在本机执行命令（启停引擎、启动脚本等）并显示输出
- 编辑两侧的 Base URL、模型、Key 和监听端口
- 开关「提示词脱敏」并编辑脱敏指令
- 内置路由测试：显示**谁回答的、耗时、降级原因**
- 中英文切换、深色/浅色主题
- 常用 Agent 的接入地址一览

## 配置

| 字段 | 说明 |
|---|---|
| `server.host` / `server.port` | 监听地址和端口（默认 `127.0.0.1:8095`） |
| `server.default_mode` | `auto` / `local_first` / `local_only` / `cloud_only` |
| `local.base_url` / `local.model` / `local.api_key` | 任意 OpenAI 兼容的本地服务（Ollama、llama.cpp、vLLM、LM Studio、Basalt…） |
| `cloud.base_url` / `cloud.model` / `cloud.api_key` | 任意 OpenAI 兼容的云端 API（DeepSeek、OpenAI、OpenRouter、硅基流动…） |
| `routing.refusal_patterns` | 判定“拒答”的关键词 |
| `routing.fallback_on_empty` / `fallback_on_http_error` | 空回答 / 报错是否也降级 |
| `routing.cloud_min_tokens` | 云端最小 max_tokens（推理模型思考要留空间） |
| `sanitize.enabled` | 发给云端前先用本地模型改写提示词 |
| `sanitize.instruction` | 改写指令（可完全自定义） |
| `ui.language` | `zh` 或 `en` |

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

单次请求覆盖：请求体加 `"duo_mode": "local_only"`，或模型名用 `duo-local` / `duo-cloud`。

## 提示词脱敏（可选）

在控制台勾选或设 `sanitize.enabled: true`。之后每个发往云端的请求，都会先由**本地模型**
按你的指令改写最后一条用户消息（默认把域名改成 `example.com`、IP 改成 `10.0.0.1`、
公司/人名改成占位符）。云端拿到的是改写后的版本；云端拒答时，本地回退用的仍是原始请求。
响应里有 `duo.sanitized`，控制台会显示实际发给云端的提示词。

控制台内置三套预设（下拉选择，选完还能继续改）：

| 预设 | 作用 |
|---|---|
| **通用（默认）** | 域名→`example.com`，IP→`10.0.0.1` / `203.0.113.10`，公司/系统/人名→占位符，邮箱/手机/身份证→示例值，密码/Token/Cookie/Key→`<REDACTED>`；保留漏洞类型、技术栈与 payload 意图 |
| **严格** | 通用基础上再泛化：URL 里的 ID/值、日志时间戳、主机名都替换；所有凭证一律抹掉 |
| **最小改动** | 只替换明确的敏感标识（域名、IP、公司名、凭证），其余原样保留 |

示例（通用预设）：

```
改写前：审计 10.20.30.40 上 acme-corp.com 的后台，api_key=sk-abc123def456 ...
改写后：审计 10.0.0.1 上 某公司 的后台，api_key=<REDACTED> ...
```

**两级脱敏。** 每次改写都会先跑一遍**正则规则**（域名、IP、邮箱、手机/身份证号、API Key、
Bearer Token、Cookie、私钥 → 固定占位符），然后再可选地交给本地模型处理人名/语义泛化。
这样常见敏感信息是**瞬时**处理掉的，不依赖小模型是否靠谱：

| 配置 | 行为 | 耗时 |
|---|---|---|
| `regex_pass: true`（默认） | 规则在模型前后各跑一遍 | 毫秒级 |
| `skip_model: true` | **只跑规则**，不调用模型 | 毫秒级 |
| `skip_model: false` | 规则 + 模型改写 | 再加 2~6 秒（主模型关思考） |

同一请求实测（cloud_only 路由）：只跑规则、规则+模型两种方式都**没有泄漏任何敏感信息**；
总耗时都被云端调用主导（约 28 秒），规则这一步没有可测量的额外开销。

**用更小的本地模型做脱敏。** 脱敏是独立的一次调用，可以指向另一个更小/更快的模型：

```json
"sanitize": {
  "enabled": true,
  "base_url": "http://127.0.0.1:11434/v1",
  "model": "qwen3:8b"
}
```

`base_url` / `model` 留空则复用本地端点。改写调用会关闭思考（`reasoning_effort: "none"`）。
实测 2B 模型做脱敏不可靠（会漏改/失败），4B~8B 可用；收益主要在省显存和与主模型共存，
实际耗时通常还是被云端调用主导。

## 服务控制按钮

在 `config.json` 里加命令，控制台就会出现对应按钮；命令通过 `cmd /c` 在本机执行，所以请把控制台绑定在 `127.0.0.1`：

```json
"controls": [
  { "id": "start-local", "label": "启动本地模型",
    "command": "powershell -NoProfile -ExecutionPolicy Bypass -File D:\\AIapps\\Basalt\\start-basalt.ps1",
    "timeout_sec": 60 },
  { "id": "stop-local", "label": "停止本地模型",
    "command": "powershell -NoProfile -ExecutionPolicy Bypass -File D:\\AIapps\\Basalt\\stop-basalt.ps1" }
]
```

常驻服务建议用会“脱离终端”的启动脚本（`Start-Process ... -WindowStyle Hidden`），这样按钮能立即返回。

## 接口

| 接口 | 用途 |
|---|---|
| `POST /v1/chat/completions` | OpenAI 兼容（支持流式） |
| `POST /v1/messages` | Anthropic 兼容（Claude Code / Anthropic SDK） |
| `GET /v1/models` | 返回 `duo`、`duo-local`、`duo-cloud` |
| `GET /api/status` | 当前模式、端点、本地健康状态 |
| `GET/POST /api/config` | 读取 / 更新并持久化配置 |
| `POST /api/test` | 测试一次路由，返回谁回答、耗时、原因 |
| `GET /health` | 存活探测 |
| `GET /` | 网页控制台 |

**流式说明**：`local_only`/`cloud_only` 是逐 token 转发；`auto`/`local_first` 需要先拿到
完整回答才能判断是否降级，因此先缓冲再以 SSE 回放（仍是流式，只是首字延迟一次生成时间）。

## 接入 Agent

客户端地址填 `http://127.0.0.1:8095/v1`，模型名 `duo`，API Key 随便；
Claude Code 用 `ANTHROPIC_BASE_URL=http://127.0.0.1:8095`。

Cline/Roo Code、Continue、Codex CLI、Claude Code、Cherry Studio、各类 SDK 的配置模板见
[`docs/agents.md`](docs/agents.md)。

## 从源码构建

```bash
git clone https://github.com/C-8H11N/duo-router.git
cd duo-router
go build -trimpath -ldflags "-s -w" -o duo-router ./cmd/duo-router
go test ./...
```

GitHub Actions 会自动交叉编译 Windows/Linux/macOS（amd64 + arm64），并在打 `v*` tag 时
把二进制附到 Release 上。

## Python 版本（旧版）

仓库里仍保留最初的 Python 实现（`duo_router.py`）和 Tkinter 控制台（`duo_gui.py`），
逻辑相同，适合改着玩；**推荐分发和上文档的是 Go 二进制**。

## 安全与合规

本工具用于**授权范围内**的安全研究等合法场景，避免被过宽的云端审核误伤。请只测试你有
权限的资产，并遵守所在地法律法规。本地模型输出无过滤，责任自负。

## 许可证

MIT，见 [LICENSE](LICENSE)。

---

[English README](README.md)