# AskMirror（魔镜）交互镜面原型 (`mirror/`)

一个树莓派、一个系统浏览器窗口、一个零第三方依赖的 Go 本机服务。默认离线演示开箱即跑，支持 **DeepSeek API（通用主力直连）** 与 **OpenAI 订阅（经本机受限 Hermes Gateway）** 双路线，以及可选的独立语音转写。

## 1. 本机零密钥演示

需要 **Go ≥ 1.24**，网页资源随二进制嵌入，无需安装 npm 运行依赖：

```sh
cd mirror
go run .
```

打开 [http://127.0.0.1:8787/](http://127.0.0.1:8787/)。未设置 `MIRROR_MODE` 时默认「本机演示」，只模拟照片、语音和回复，不申请设备权限，不访问网络。按 `Ctrl+C` 停止。

| 按键或按钮 | 行为 |
|---|---|
| `T` / 打字 | 输入问题；本地直接处理「计时 1 分 30 秒」「30 秒倒计时」「定个三分钟倒计时」「倒计时半分钟」「取消计时」等口语，一次一个计时器 |
| `空格` / 按住说话 | 按住录音、松开提交，最长 15 秒。演示模式模拟「计时 30 秒」。输入框聚焦时空格保留打字 |
| `C` / 拍照 | 打开摄像头预热 ~400 ms 待曝光稳定后截取单帧并立即关闭摄像头，仅在预览确认后发送 |
| `Enter` / 上箭头 | 发送文字或预览中的照片（无文字时默认请求简短描述照片） |
| `Esc` / 取消 | 清除本轮输入/照片、停止朗读或中断等待（不能撤回已提交上游的请求；计时器单独取消） |
| 右上角朗读 | 默认关闭。仅使用浏览器本地中文声线（绝不回退远程声线），最多读前 280 字 |

正常完成后 60 秒自动回到问候画面（不影响计时器）。键盘映射可直接配合 USB HID 按键做台架或方案 C 验证。

## 2. 真实模型配置

配置前请先阅读 [架构与安全边界](../docs/architecture.md)。服务仅监听 `127.0.0.1:8787`，凭据只通过进程环境变量读取（不自动加载 `.env` 文件，切勿把密钥写入 Git 或网页）。

### 路线 A（通用主力）：DeepSeek API 直连

无需部署 Hermes Gateway，Go 进程常驻仅 ~15 MB，适合 1 GB Pi 3 或大多数开源玩家快速开跑：

```sh
export MIRROR_MODE=deepseek
export DEEPSEEK_API_KEY="你的 DeepSeek API Key"
# 默认模型 deepseek-flash（原生支持图文）；若主模型改用纯文本 deepseek-v4-pro，可同时指定视觉分流模型：
# export MIRROR_MODEL=deepseek-v4-pro
# export MIRROR_VISION_MODEL=deepseek-flash
go run .
```

也可将 `MIRROR_MODE=direct` 配合 `MIRROR_API_URL` 指向任意 OpenAI 兼容 HTTPS 网关或本机回环模型服务（如 `http://127.0.0.1:11434/v1/chat/completions`，回环允许免 Key）。

### 路线 B（OpenAI 订阅 / Agent 扩展）：本机 Hermes Gateway

1. 在同机按 [Hermes 安装文档](https://hermesagent.com/docs/getting-started/installation) 准备**镜面专用受限身份**，使用 `hermes auth add openai-codex` 登录 OpenAI 订阅，开启 [API Server](https://hermesagent.com/docs/user-guide/features/api-server)（仅回环监听 + 强随机 `API_SERVER_KEY`），关闭终端、文件、消息、长期记忆、浏览器与 MCP 等无关工具集。
2. 用带鉴权的 `GET /v1/toolsets` 核对展开工具，用 `GET /api/model/options` 核实订阅账号实际可用模型。
3. 注入环境变量并启动镜面服务：

```sh
export MIRROR_MODE=hermes
export HERMES_API_KEY="匹配 Hermes 的 API_SERVER_KEY"
# 默认使用 OpenAI 订阅路由：HERMES_PROVIDER=openai-codex，HERMES_MODEL=gpt-6.3-astra
# 如需改走 API Key 或其他已配置 provider，可显式覆盖 HERMES_PROVIDER / HERMES_MODEL
go run .
```

### 可选：语音转写（STT）

DeepSeek API 与 OpenAI 订阅均不含 Audio Transcriptions 额度。未配置时自动禁用说话按钮，保留打字、拍照与计时。支持两种启用方式：
- **云端兼容接口（强制 HTTPS + Key）**：设置 `MIRROR_TRANSCRIBE_KEY`（默认 OpenAI `gpt-transcribe`），或同时设置 `MIRROR_TRANSCRIBE_URL` 与 `MIRROR_TRANSCRIBE_MODEL` 指向其他兼容 `/v1/audio/transcriptions` 的云端服务。
- **本机回环开源 Whisper（免 Key）**：例如 `MIRROR_TRANSCRIBE_URL=http://127.0.0.1:8000/v1/audio/transcriptions` 与 `MIRROR_TRANSCRIBE_MODEL=whisper-small`。

## 3. 环境变量总表

| 变量 | 默认值 | 说明 |
|---|---|---|
| `MIRROR_MODE` | `demo` | `demo`（演示）/ `deepseek` 或 `direct`（直连主力）/ `hermes`（本机 Hermes） |
| `MIRROR_API_URL` | `https://api.deepseek.com/chat/completions` | `direct`/`deepseek` 上游地址；远端强制 `https://`，仅回环允许 `http://` |
| `MIRROR_API_KEY` | 空（回退 `DEEPSEEK_API_KEY`） | `direct`/`deepseek` 远端上游必需，本机回环可为空 |
| `MIRROR_MODEL` | `deepseek-flash` | `direct`/`deepseek` 主模型（`deepseek-flash` 原生支持图文） |
| `MIRROR_VISION_MODEL` | 空 | 可选；存在待发送照片时优先使用的视觉模型 |
| `HERMES_API_KEY` | 空 | `hermes` 模式必需，匹配 Gateway 的 `API_SERVER_KEY` |
| `HERMES_PORT` | `8642` | 仅连接 `127.0.0.1` |
| `HERMES_PROVIDER` | `openai-codex` | 默认走 OpenAI 订阅 OAuth；可改为 `openai-api` / `deepseek` / `openrouter` 等 |
| `HERMES_MODEL` | `gpt-6.3-astra` | 与 `HERMES_PROVIDER` 同时发送，以账号实际可用为准 |
| `MIRROR_TRANSCRIBE_URL` | 启用 Key 时默认 OpenAI | 独立 `/v1/audio/transcriptions` 地址；远端强制 `https://`，回环允许 `http://` 免 Key |
| `MIRROR_TRANSCRIBE_KEY` | 空 | 远端转写必需；本机回环可选 |
| `MIRROR_TRANSCRIBE_MODEL` | `gpt-transcribe` | 转写模型名 |

## 4. 离线验证与交叉编译

所有测试均离线运行，不消耗任何 API 额度：

```sh
GOTOOLCHAIN=local go test -v -race -cover ./...
GOTOOLCHAIN=local go vet ./...
node --test tests/*.test.mjs
GOTOOLCHAIN=local CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -o /tmp/askmirror .
```

树莓派真机采样可使用只读脚本 `sh tools/memory.sh [pid ...]`，分阶段方法见 [上板验收](../docs/architecture.md#上板验收与换板条件)。
