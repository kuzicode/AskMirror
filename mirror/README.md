---
last_updated: 2026-12-25
---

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
| `空格` / `V` / 说话 | **轻按**（`<350ms` 或按 `V`）进入自动聆听，停顿约 1.4 秒自动结束并发送；**长按**（`≥350ms`）按住说话、松开提交，最长 15 秒；检测物理静音键无声音时直接提示。演示模式模拟「计时 30 秒」 |
| `C` / 拍照 | 打开摄像头预热 ~400 ms 待曝光稳定后截取单帧并立即关闭摄像头，仅在预览确认后发送 |
| `Enter` / 上箭头 | 发送文字或预览中的照片（无文字时默认请求简短描述照片） |
| `Esc` / 取消 | 清除本轮输入/照片、停止朗读或中断等待（不能撤回已提交上游的请求；计时器单独取消） |
| `K` / `?kiosk=1` | 切换 Kiosk 沉浸态（隐藏鼠标、按钮栏与底部提示，仅保留快捷键和镜面看板） |
| 右上角朗读 | 默认关闭。仅使用浏览器本地中文声线（绝不回退远程声线），最多读前 280 字 |

待机态每 30 秒轮播中文问候语，回复最多 70 字、三句，50 秒后自动回到问候画面。计时支持「计时 1.5 分钟」等可精确换算为整秒的表达。演示看板单独标注「演示」，旧数据标注未更新或断连和上次获取时间。过期或演示天气不参与问候。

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

### 路线 B（OpenAI 订阅 / DeepSeek Agent 扩展）：本机 Hermes Gateway

1. 在同机按 [Hermes 安装文档](https://hermesagent.com/docs/getting-started/installation) 准备**镜面专用受限身份**（参考 [deploy/hermes-mirror.config.yaml.example](../deploy/hermes-mirror.config.yaml.example)），开启 [API Server](https://hermesagent.com/docs/user-guide/features/api-server)（仅回环监听 `127.0.0.1:8642` + 强随机 `API_SERVER_KEY`），关闭终端、文件、消息、长期记忆、浏览器与 MCP 等无关工具集。
2. 注入环境变量（参考 [deploy/mirror.env.example](../deploy/mirror.env.example)），先运行 `go run . --check`（或 `./askmirror --check`）自动核对 `/v1/toolsets` 权限与 `/api/model/options` 模型列表，确认通过后再启动镜面服务：

```sh
export MIRROR_MODE=hermes
export HERMES_API_KEY="匹配 Hermes 的 API_SERVER_KEY"
# 接入 DeepSeek-Flash（不填 HERMES_MODEL 时自动默认 deepseek-flash）：
export HERMES_PROVIDER=deepseek
export HERMES_MODEL=deepseek-flash
# 如需走 OpenAI 订阅，保持默认 HERMES_PROVIDER=openai-codex 与 HERMES_MODEL=gpt-6.3-astra；
# 如需由 Hermes 自身 config.yaml 决定路由，可设 HERMES_PROVIDER=default
go run . --check
go run .
```

显式指定的主模型和视觉模型都要出现在 Gateway 返回的模型列表中。工具权限无法确认、列表读取失败或模型不匹配时，`--check` 和服务启动都会失败。使用 `HERMES_PROVIDER=default` 且不指定模型时，主模型交给 Gateway 选择，仍检查工具权限。预检不会发起推理或语音转写请求。

### 可选：语音转写（STT）

DeepSeek API 与 OpenAI 订阅均不含 Audio Transcriptions 额度。未配置时自动禁用说话按钮，保留打字、拍照与计时。后端同时兼容 **16 kHz 单声道 WAV**（前端默认采集，兼容 Safari/Chromium 与无 ffmpeg 的 `whisper-server`）与 **WebM**，支持两种启用方式：
- **云端兼容接口（强制 HTTPS + Key）**：设置 `MIRROR_TRANSCRIBE_URL`、`MIRROR_TRANSCRIBE_KEY`、`MIRROR_TRANSCRIBE_MODEL`（如硅基流动 `FunAudioLLM/SenseVoiceSmall`、Groq Whisper 或 OpenAI `gpt-transcribe`），建议加设 `MIRROR_TRANSCRIBE_LANG=zh`。
- **本机回环开源 Whisper（免 Key）**：例如 `MIRROR_TRANSCRIBE_URL=http://127.0.0.1:8000/v1/audio/transcriptions` 与 `MIRROR_TRANSCRIBE_MODEL=whisper-small`。

### 本机开发机全链路模拟联调（零密钥 · 真实麦克风）

开发机尚未安装 Hermes 或不想消耗真实 API 额度时，可启动内置回环替身测试完整麦克风录音 → WAV 上传 → Hermes 核权与问答闭环：

```sh
# 终端 1：启动回环 Hermes(:8642) + STT(:8000) 替身（可加 --unsafe-tools 验证 --check 拦截）
node tools/dev-mock.mjs

# 终端 2：按终端 1 输出命令先跑 --check 核权，再启动 go run . 并打开 http://127.0.0.1:8787/
```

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
| `HERMES_PROVIDER` | `openai-codex` | 可选 `deepseek`（自动默认 `deepseek-flash`）、`default`/`auto`（省略字段走 Hermes 默认配置）或其他已配置 provider |
| `HERMES_MODEL` | `gpt-6.3-astra` | `HERMES_PROVIDER=deepseek` 时默认 `deepseek-flash`，`default` 时默认 `hermes-agent`；带照片时支持 `MIRROR_VISION_MODEL` 分流 |
| `HERMES_ALLOWED_TOOLSETS` | 空（默认零工具集） | 可选逗号分隔白名单；`--check` 与启动核权默认采用 Fail-Closed 拦截全部已启用工具集（高危工具集即使写入白名单也会被拦截） |
| `MIRROR_TRANSCRIBE_URL` | 启用 Key 时默认 OpenAI | 独立 `/v1/audio/transcriptions` 地址；远端强制 `https://`，回环允许 `http://` 免 Key |
| `MIRROR_TRANSCRIBE_KEY` | 空 | 远端转写必需；本机回环可选 |
| `MIRROR_TRANSCRIBE_MODEL` | `gpt-transcribe` | 转写模型名 |
| `MIRROR_TRANSCRIBE_LANG` | 空 | 可选转写语言提示（推荐中文设为 `zh`，未设时不传字段） |
| `MIRROR_DASHBOARD` | 跟随 `MIRROR_MODE` | `demo`（离线演示看板）/ `live`（后端并发定时抓取并缓存）/ `off`（关闭） |
| `MIRROR_MARKET_CRYPTO_URL` | CryptoCompare | 设为 `off` 可跳过加密源请求，避免国内直连不可达时等待超时 |
| `MIRROR_MARKET_ITEMS` | 默认 6 标的 | 可选 JSON 数组（最多 8 项，默认上证指数/沪深300/标普500/纳指100/BTC/ETH） |
| `MIRROR_WEATHER_NAME` | 空 | 区级显示名称（如 `某市·某区`）；与经纬度同时设置后在右上显示天气，未配置则隐藏 |
| `MIRROR_WEATHER_LAT` / `LON` | 空 | 区级纬度/经度（不写入仓库，仅放本机环境变量或已忽略 `.env`） |
| `MIRROR_GEOCODE_URL` | Open-Meteo 地理编码 | 异地天气快查地址（强制 HTTPS）；设为 `off` 可关闭异地快查交由模型处理 |
| `MIRROR_VOICE_HOTWORDS` | 空 | 可选本机私有热词文件路径（免触控模式与内置 `hotwords.txt` 合并加权地名与口令，不入仓） |

## 4. 离线验证与交叉编译

所有测试均离线运行，不消耗任何 API 额度：

```sh
GOTOOLCHAIN=local go test -v -race -cover ./...
GOTOOLCHAIN=local go vet ./...
node --test tests/*.test.mjs
GOTOOLCHAIN=local CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -o /tmp/askmirror .
```

树莓派真机移植与采样可使用 `deploy/pi-smoke.sh`、`deploy/pi-kiosk.sh` 与只读脚本 `sh tools/memory.sh [pid ...]`，分阶段方法见 [上板验收](../docs/architecture.md#上板验收与换板条件)。

## 5. 家庭内网联调

镜面服务始终监听树莓派的 `127.0.0.1:8787`。以下步骤适用于已部署并验收的版本，假设二进制、两个 Pi 脚本和 `memory.sh` 位于同一目录。环境文件只放在设备上，权限设为 `600`。

1. **先跑离线演示**。在树莓派桌面终端执行 `MIRROR_MODE=demo MIRROR_DASHBOARD=demo sh pi-kiosk.sh --env /dev/null`。按 `V` 应启动 30 秒计时，按 `C` 后按 `Esc` 应丢弃模拟照片。关闭窗口后应能立即重启。
2. **从开发机查看镜面**。将 `PI_SSH` 设为已配置的树莓派 SSH 别名，确认开发机 8787 端口空闲，再运行下方命令。浏览器打开 [本机镜面](http://127.0.0.1:8787/)，调试结束按 Ctrl+C 关闭隧道。无需放行 8787 或转发 Hermes 管理接口。

   ```sh
   ssh -NT -o ExitOnForwardFailure=yes -L 127.0.0.1:8787:127.0.0.1:8787 "$PI_SSH"
   ```

3. **检查模型和设备**。关闭演示窗口。按 `mirror.env.example` 设置设备端 `.env`，首次建议使用 `MIRROR_DASHBOARD=demo` 隔离行情和天气请求。在树莓派执行 `sh pi-smoke.sh --env ./.env --bin ./askmirror --memory ./memory.sh`，核对 UAC、默认输入源、模型和 STT 状态。
4. **在树莓派本机验收 USB 麦**。在桌面终端运行 `sh pi-kiosk.sh --setup --env ./.env`。配置真实转写服务后，确认允许发送测试语音再按键授权。检查实体静音、按下立即说话、按住松开、Esc 取消和 15 秒停止。关闭窗口后运行 `sh pi-kiosk.sh --env ./.env` 进入全屏。开发机经隧道打开的网页使用开发机的麦克风和摄像头，两个窗口的计时与会话相互独立。

### 使用受限的 Hermes 1.1.0 用户服务

仓库提供 [网关服务](../deploy/askmirror-hermes.service) 和 [镜面服务](../deploy/askmirror.service)。默认手动启动，开机自启按需启用。受限网关使用独立的运行时目录，停止服务时清除其中的对话状态。请将三个位置分开管理。

- `~/.local/share/askmirror/venv-1.1.0/bin/hermes` 为按官方发布提交和锁文件安装的 CLI。
- `~/.local/share/askmirror/current` 指向以提交号命名的发布目录，包含 ARM64 二进制、启动脚本、采样脚本与 `hermes-mirror.config.yaml.example`。网关每次启动将这份受限配置复制到运行时目录。
- `~/.config/askmirror/hermes/.env` 保存网关的环境变量和 DeepSeek 密钥。`~/.config/askmirror/mirror.env` 只配置镜面路由、与网关匹配的 `HERMES_API_KEY` 及看板等选项。两个文件权限均为 `600`。仅配置 DeepSeek 时，语音转写保持关闭。

镜面用户服务用临时 Chromium 配置和 `--incognito` 启动，停服自动清理浏览器配置。免触控窗口仅在 systemd 指定的运行时目录内使用 `--password-store=basic`，避免自动登录后的钥匙环弹窗遮住镜面。该后端不加密保存的密码，镜面窗口只用于本机页面，不用于登录网站。普通浏览器和持久配置沿用原设置。需要保留麦克风授权时，先停镜面服务，按上面的手动流程使用同一个持久配置目录执行 `--setup` 和普通启动。

将两个服务单元放到 `~/.config/systemd/user/` 后，按顺序启动。网关单元需要 `/usr/bin/curl`，等回环 `/health` 就绪后才结束启动流程。Pi 4B 首次枚举工具集和模型实测约 23 秒，两个检查共用 45 秒超时。遇到工具集、模型或鉴权错误时停止并核实配置。

```sh
systemctl --user daemon-reload
systemctl --user start askmirror-hermes.service
cd ~/.local/share/askmirror/current
sh pi-smoke.sh --env ~/.config/askmirror/mirror.env --bin ./askmirror --memory ./memory.sh
systemctl --user start askmirror.service
systemctl --user is-active askmirror-hermes.service askmirror.service
```

结束联调执行 `systemctl --user stop askmirror.service askmirror-hermes.service`。如需回滚，停服后将 `current` 切回上一次已验收的发布目录，再按上面步骤启动。首次部署可直接停服，保留配置。

### 可选的免触控模式

USB 麦克风及 PipeWire 由树莓派提供，当前选择默认输入中的 UM10。开启后，无需配置云端 STT。镜面右上角出现本地待机提示后，直接说“嘿魔镜”“魔镜”或“魔镜魔镜”。看到水幕即可继续提问。回答时可以打断，直连模式携带最近四轮问答，Hermes 模式在本次唤醒期间沿用同一会话。说“退出”“闭嘴”“结束对话”“再见”或静默 30 秒回到本地待机。按 Esc 暂停麦克风，V 恢复。停用服务或隐藏页面会释放输入设备。

- 在 `~/.local/share/askmirror/voice-env` 创建独立 Python 3.13 虚拟环境，安装 `sherpa-onnx==2.0.4` 和 `numpy==2.5.5`。系统需有 `wpctl` 与 `pw-record`。
- 从 [sherpa-onnx 关键词模型](https://github.com/k2-fsa/sherpa-onnx/releases/download/kws-models/sherpa-onnx-kws-zipformer-wenetspeech-3.3M-2024-01-01-mobile.tar.bz2) 与 [中文流式模型](https://github.com/k2-fsa/sherpa-onnx/releases/download/asr-models/sherpa-onnx-streaming-zipformer-zh-14M-2023-02-23.tar.bz2) 分别提取模型到同级 `voice-models/kws/` 和 `voice-models/asr/`。两个目录都需要 `tokens.txt` 和重命名为 `encoder.onnx`、`decoder.onnx`、`joiner.onnx` 的模型文件，优先选 int8 版本，关键词解码器使用浮点版。
- 发布目录包含 `tools/voice.py`、`tools/wake-words.txt` 与 `tools/hotwords.txt` 的同名副本，与 `askmirror` 并列。可在板端另建权限 `600` 的私有热词文件并通过 `MIRROR_VOICE_HOTWORDS` 注入常用地名。确认允许本地唤醒后，将 [voice.conf](../deploy/voice.conf) 放入 `~/.config/systemd/user/askmirror.service.d/`，重新加载用户单元并重启镜面。移除该覆盖配置再重载重启可关闭免触控模式，原有键盘流程不变。
- 本地进程只输出状态及唤醒后的语音文本。普通隧道页面不接收语音事件。镜面使用启动时临时分配的标识读取 `POST /api/listen` 事件流，并通过 `POST /api/dialogue` 获取回答。语音和键盘请求共用单任务上限。仅向所选模型发送激活后的文本问题及有限上下文。请留意周围说话者，静音或停服后再处理私人谈话。
- 离线验证加跑 `python3 -B -m unittest discover -s tests -p 'test_*.py'`。不接真实麦克风，无需下载模型。

### 共享办公室模式

**需所有者明确启用**。任意能唤醒镜子的人都能使用工具，所有来访者共享持久会话。内容可能被下一位访客问到，文件和凭证也有风险。保留 Hermes 原生审批，勿连接无关的敏感账户。实机键盘和语音问答都需要启动凭据，普通隧道仅可看板。办公室模式用以下步骤替代受限网关的配置。

1. 停止镜面，再停止网关。为镜面系统账户创建权限为 0700 的 `~/.local/share/askmirror/office/` 与 `workspace/` 子目录。复制 [办公室配置](../deploy/hermes-office.config.yaml.example) 为该目录的 `config.yaml`，将 [RSS 搜索插件](../deploy/office-search/) 放入同目录的 `plugins/office-search/`，使用 Hermes 所在环境的 requests。仅搜索时将搜索词发往 Bing，不把整段历史作为搜索词。
2. 在该目录的 `.env` 按受限网关相同的变量配置供应商，新生成独立的 `API_SERVER_KEY`。在 `~/.config/askmirror/office.env` 使用相同的 `HERMES_API_KEY`，设置 `MIRROR_MODE=hermes`、`HERMES_OFFICE=1` 和本地天气名称与坐标。在 `~/.config/askmirror/hermes/SOUL.md` 写入魔镜身份、服务对象和表达偏好。镜面与 Telegram 都直接回答，省去称呼。三份私有配置都设为 0600，不放入发布包。
3. 分别把 [网关覆盖文件](../deploy/office.conf) 放入用户级 `askmirror-hermes.service.d/`、[镜面覆盖文件](../deploy/office-display.conf) 放入 `askmirror.service.d/`。重载用户服务，启动网关，再启动镜面。服务会核对模型以及终端、文件、技能、联网与定时任务工具。回滚时仍先停镜面再停网关，移走两个覆盖文件，切换回受限版本后重载重启。保留办公室目录以便恢复。
4. 说“退出”或静默 30 秒只结束聆听，再次唤醒沿用主会话。说“叫我停下 / 停下 / 别查了”（兼容“取消任务”）请求中止当前模型调用，不能回滚已执行操作或删除已建定时任务。单次语音请求最多 5 分钟。对话长度达到窗口一半或 32768 tokens 中较低者时，Hermes 自动压缩早期内容，配置保护最近 10 条消息；压缩会调用模型，也不会删除原始记录。完整任务依赖原生工具及各服务自身的配置。

### 树莓派开机自启

在已完成手动联调的设备上，确认桌面自动登录到镜面账户且支持 XDG 自启动。以该账户从仓库根目录执行以下命令。启用 linger 会让该用户的服务在开机时就绪，退出登录后也能继续运行。若设备已有同名文件，先备份并核对差异。

```sh
install -Dm600 deploy/askmirror-hermes.service ~/.config/systemd/user/askmirror-hermes.service
install -Dm600 deploy/askmirror.desktop ~/.config/autostart/askmirror.desktop
sudo loginctl enable-linger "$USER"
systemctl --user daemon-reload
systemctl --user enable --now askmirror-hermes.service
```

网关随用户管理器启动。桌面登录后由 [XDG 入口](../deploy/askmirror.desktop) 请求启动镜面，等网关健康检查结束再打开全屏窗口。此方式适用于没有激活 `graphical-session.target` 的 labwc。办公室模式只运行服务内部的工具和模型校验，校验失败不会监听端口。开机后检查 `systemctl --user is-active askmirror-hermes.service askmirror.service`、窗口及拾音状态。镜面服务本身显示 `static` 属正常现象。

关闭自启时将 `~/.config/autostart/askmirror.desktop` 移出该目录，再执行 `systemctl --user disable askmirror-hermes.service`。只有此前专为魔镜启用 linger 且没有其他服务需要它时，才关闭该选项。

### Telegram 私聊与共享记忆

办公室模式可选安装 [Telegram 覆盖文件](../deploy/telegram-office.conf)，仅放入 `askmirror-hermes.service.d/`。一份网关同时负责镜面和 Telegram，不并行启动第二个机器人。镜面的主会话和原生 Telegram 私聊各自续接，二者共用模型、配置、技能和 Hermes 的长期记忆。不要把私聊原文写入共享记忆。拥有同一系统账户的工具权限，无法提供严格的数据隔离。

用镜面服务账户创建权限 0600 的 `~/.config/askmirror/telegram.env`，每行一个无引号的键值对。包含 `TELEGRAM_BOT_TOKEN`、`TELEGRAM_ALLOWED_USERS`、`TELEGRAM_ALLOWED_CHATS` 和 `TELEGRAM_PROXY=http://127.0.0.1:17891`。两个 ID 只填相同的一个私聊用户编号。禁止群聊、访客、其他机器人和通配访问。仅该适配器用代理，镜面 API、天气和模型照常直连。办公室主配置及其 .env 不另存 Telegram 凭据。

把 [telegram_office.py](../deploy/telegram_office.py) 和镜面程序放在同一发布目录中，重载服务后依次重启网关与镜面。启动器只放行上述独立配置，缺失或不合法时不注入机器人凭据。核验网关状态文件中两个平台的连接状态，避免打印密钥、聊天 ID 或正文。回退时移除 Telegram 覆盖文件，重载并重启网关。
