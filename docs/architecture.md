---
last_updated: 2026-12-14
status: active
---

# AskMirror（魔镜）方案架构与硬件评估

**定位：开源方案类实验版本（Experimental Blueprint）。** 以手工木框、单向透视镜和竖屏为载体（实物形态见 `pics/demo.png`：纯黑底、中央留白、下方中文问候），采用零第三方运行依赖的 Go 本机服务 + 系统浏览器架构，主力支持 **DeepSeek API（通用直连）** 与 **OpenAI 订阅（经本机 Hermes Gateway OAuth 路由）** 两条模型路线。主板与显示器交互选型保持开放，等待真机与社区实测数据收敛。

## 内存依据、Hermes ROI 与选板

2026-12-14 提供的参考读数来自 **16 GB Mac mini，Hermes v1.0.3 空闲状态**（保留原单位，不能直接等同 Linux 峰值，另需容纳系统、桌面、Chromium 多进程、镜面服务和相机缓冲）：

| 组件 | Mac mini 空闲读数 | 镜面常驻策略 |
|---|---:|---|
| Desktop | 374 MB | 关闭 |
| 交互 CLI | 320 MB | 调试后退出 |
| Background Gateway | 603 MB | **仅 `hermes` 模式常驻**；`direct` 模式不启动 |
| 三者同时运行 | 1.27 GB | 不启用 |

**关键架构取舍（Hermes 内存 ROI）**：
- 若当前只需要**轻量日常对话 + 单帧识图**，使用 `MIRROR_MODE=direct`（默认 DeepSeek API）时 Go 服务自身常驻仅 ~15 MB，可绕开 603 MB 的 Gateway，使 **Pi 3（1 GB）** 也具备可行的低内存试跑路径。
- 若计划接入 **OpenAI 订阅（`openai-codex` OAuth）** 或后续扩展 **Hermes 技能/受控只读工具**（日程、天气、家庭知识库、智能家居状态），则需要在本机常驻一个受限 Hermes Gateway，此时推荐 **Pi 5 8 GB**。

| 主板方案 | 适用路线 | 装配与实测注意 |
|---|---|---|
| 现有 [Pi 3 B](https://www.raspberrypi.com/products/raspberry-pi-3-model-b/) / [B+](https://www.raspberrypi.com/products/raspberry-pi-3-model-b-plus/) 1 GB | 台架验证与 `direct` 低内存路线；叠加 Hermes Gateway 内存风险高 | 先核实板型、64 位系统与电源余量 |
| [Pi 4 4 GB](https://www.raspberrypi.com/products/raspberry-pi-4-model-b/) | 手上已有或预算受限时的候选 | micro-HDMI、USB-C、15 W 电源 |
| [Pi 5 4 GB](https://www.raspberrypi.com/products/raspberry-pi-5/) | 云推理 + 受限 Gateway 的经济候选，先压测 | 27 W USB-C、主动散热、转接线 |
| **Pi 5 8 GB** | **新购长期首选**（含 Hermes Gateway、浏览器峰值与后续本地语音/TTS 余量） | 27 W USB-C、micro-HDMI 转驱动板、散热间隙 |
| Pi 5 16 GB | 仅当计划额外常驻本地大模型或多服务时再评估 | 内存更大不会缩短云端推理耗时 |

官方 [Kiosk 教程](https://www.raspberrypi.com/tutorials/how-to-use-a-raspberry-pi-in-kiosk-mode/) 基线为 Pi 3 及以上 ≥1 GB；Hermes [平台支持](https://hermesagent.com/docs/getting-started/platform-support) 包含 aarch64，未承诺 Pi 3 整机体验。

## 显示器与交互方式（A / B / C 三案待选型）

三种方案共用同一套后端与模型路线，独立于主板选型。当前原型使用键盘/USB HID 与屏幕按钮验证流程，尚未对三案定型。

| 对比项 | A · 触屏点击 | B · 非触屏，全程语音 | C · 非触屏 + 镜框侧边实体键 + 语音（推荐折中） |
|---|---|---|---|
| 日常操作 | 点击镜面控件触发说话、拍照、确认、取消 | 平时被动显示；唤醒、提问、打断、拍照确认与取消全语音 | 平时被动显示；轻按/按住木框侧边隐藏按键（或外置无线旋钮）触发说话、打断或确认拍照 |
| 显示与装配 | 隔玻璃电容屏（PCAP），或原屏加镜前红外触控框（IR） | 优先复用原屏、驱动板与单向镜 | 优先复用原屏、驱动板与单向镜；仅在木框侧/底面增加微动键或 USB HID 键 |
| 拍照确认 | 点击拍照 → 预览 → 点击发送/丢弃 | 唤醒说拍照 → 预览 → 免二次唤醒短时追问窗口（如 8 秒倒计时内说“发送/取消”） | 按键/语音拍照 → 预览 → 短按确认发送，长按或超时丢弃 |
| 核心风险与取舍 | **金属镀膜屏蔽电容触控**、红外框尺寸/走线、镜面指纹、擦拭误触 | **与默认 IO1 冲突**（需持续本地拾音）、误唤醒/漏唤醒、播报回声打断、Linux 浏览器 TTS 不可用 | 需要伸手轻按镜框边缘（无镜面指纹、零误唤醒、成本最低） |
| 失效与隐私边界 | 无麦克风仍可触控本地功能 | 断网保留时钟；必须配硬件静音开关与可见拾音灯 | 天然 100% 满足 IO1（零后台监听）；未来若升级 B，按键可保留为硬件静音与紧急停止键 |

- **方案 A 必做 10 秒物理证伪**：市面上多数单向镜为铝/铬等**导电金属半透镀膜**，会彻底屏蔽电容触控，即使零空气层贴合也无法工作。采购电容屏前，直接拿手机贴在现有单向镜背面做穿透触控测试；若完全失灵，电容路线直接出局，仅剩[红外触控框](https://www.twowaymirrors.com/ir-touch-overlay/)（需核对 `pics/demo.png` 内凹木框净尺寸、走线与竖屏坐标映射）。部分[电容隔玻璃方案](https://elosupport.elotouch.com/hc/en-us/articles/31649512330135-What-is-the-accepted-cover-material-for-PCAP-Touch-Through)仅适用于非导电介质玻璃且要求无空气层贴合。
- **方案 B 的架构拐点与隐私前提**：24/7 本地唤醒（如 [openWakeWord](https://www.home-assistant.io/voice_control/about_wake_word) / Sherpa-ONNX）、VAD、播报打断（barge-in）和本地神经 TTS（如 Piper / Sherpa-ONNX）**不应放在 Chromium 浏览器标签页中常驻**（易挂起、内存泄露且 Raspberry Pi OS Chromium 默认无高质量中文 `speechSynthesis` 声线），一旦选定方案 B，应将音频采集、唤醒与 TTS 下沉到树莓派本地进程，Chromium 退化为纯显示与拍照画布。选用前须单独修订 `AGENTS.md` IO1，明确仅离线本地检测唤醒词、强制配硬件物理静音与状态灯，摄像头绝不作唤醒传感器。
- **三案对照试验**：用同一面镜子在安静与有背景声下完成问答、计时、拍照确认与取消，记录成功率、耗时、误操作、增量成本与装配改动；A 加测四角/中心点击与擦拭误触，B 加测 0.5 m / 1 m 唤醒与播报自唤醒，C 加测单手盲按手感。三案均要求**未经确认的照片上传为零**。

## 外设与装配顺序

1. 先核对驱动板输入、分辨率、镜框后深度与电源余量；在独立介质试用 [Raspberry Pi OS Desktop 64 位](https://www.raspberrypi.com/software/operating-systems/) 验证竖屏旋转、纯黑底黑位和单向镜下的文字对比度。
2. 摄像头最短路径为带物理遮挡的 UVC USB 摄像头（原型经 `getUserMedia` 取帧并预热 ~400 ms 待自动曝光稳定后截取单帧）。先夹在上边框对比隔镜白天/夜间/点亮屏幕时的曝光与重影，镜头与屏幕间加遮光隔断；隔镜效果差则留在边框外，暂不开孔。空间受限时再评估 [Camera Module 3](https://www.raspberrypi.com/products/camera-module-3/)（CSI 需先用 `rpicam-still` 验通，原型不承诺浏览器直接枚举 CSI）。
3. 音频首选 Linux UAC 免驱的 USB 麦克风扬声器一体设备，带硬件静音、状态灯和声学回声消除（AEC），开口朝外远离风扇与框体共振点。
4. 台架阶段先用 USB HID 按键或普通键盘验证交互，不提前为开孔或触控框做不可逆改动。

## 进程、模型路由与数据流

```text
USB 麦克风 / UVC 相机 / 按键 → Chromium 镜面单页 → 回环 Go 服务 (127.0.0.1:8787)
                                  ↑                ├─ demo: 本机零密钥演示
                         字幕 / 本地朗读           ├─ direct/deepseek (主力): DeepSeek API (deepseek-flash 图文)
                                                   ├─ hermes (订阅/Agent): 本机 Hermes (openai-codex → Astra)
                                                   └─ transcribe (可选): 云端或本机回环 Whisper (/v1/audio/transcriptions)
```

- **通用主力 · DeepSeek API（`MIRROR_MODE=direct` / `deepseek`）**：默认调用 `https://api.deepseek.com/chat/completions` 与 `deepseek-flash`（`DeepSeek-V4.1-Flash-1017`，原生支持文本与 `image_url` Base64 JPEG 图像）。若用户将主模型设为纯文本的 `deepseek-v4-pro`，可通过 `MIRROR_VISION_MODEL=deepseek-flash` 自动将带照片请求分流至视觉模型。服务端仅提取 `choices[0].message.content`，推理链 `reasoning_content` 不会暴露给镜面。该模式亦兼容任意 OpenAI 协议网关或本机回环 Ollama / vLLM。
- **OpenAI 订阅与 Agent 扩展 · Hermes Gateway（`MIRROR_MODE=hermes`）**：通过本机回环 [Hermes v1.0.3](https://github.com/NousResearch/hermes-agent/releases/tag/v1.0.3) [API Server](https://hermesagent.com/docs/user-guide/features/api-server)（Bearer 鉴权）调用，默认 `HERMES_PROVIDER=openai-codex`（使用 `hermes auth add openai-codex` 承载 ChatGPT Plus/Pro / Codex OAuth 订阅额度，无需另付 OpenAI API 按量费用；亦支持改为 `openai-api` / `deepseek` / `openrouter`）、`HERMES_MODEL=gpt-6.3-astra`。每轮发送独立 `X-Hermes-Session-Id`，避免跨人串话。必须使用镜面专用受限 Hermes 身份，关闭终端、文件、消息、长期记忆、浏览器、MCP 等不需要的能力（提示词不能替代权限隔离）。
- **独立语音转写与朗读**：DeepSeek API 与 OpenAI 订阅均不包含 OpenAI Audio Transcriptions 额度，因此语音转写通过 `MIRROR_TRANSCRIBE_URL` / `MIRROR_TRANSCRIBE_MODEL` / `MIRROR_TRANSCRIBE_KEY` 独立配置，支持 OpenAI（[gpt-transcribe](https://developers.openai.com/api/docs/guides/speech-to-text)）、其他兼容云端 STT 或**本机回环开源 Whisper**（如 `http://127.0.0.1:8000/v1/audio/transcriptions`，回环允许免 Key）。未配置时自动保留文字、拍照与计时。朗读方面，原型仅使用浏览器本地中文声线（无声线时退回纯字幕）；树莓派实机与方案 B 需评估本机轻量神经 TTS（Piper / Sherpa-ONNX）。
- **延迟与安全边界**：当前请求使用 `stream: false`，因此实测“首字耗时”等同于整段回复完成耗时；旗舰推理模型延迟通常高于 `deepseek-flash` 等轻量模型，M2 需分层对比并视需要引入 SSE 流式输出。Go 服务仅监听回环，校验 `Host`、`Origin`、`X-AskMirror`、媒体类型、大小、完整 JPEG 解码与单并发；远端上游强制 `https://` 且禁用重定向，服务端只输出脱敏错误类别/状态码日志，不持久化任何媒体或对话。

## 上板验收与换板条件

以下为拟定验收门槛，尚未在树莓派实测。仓库提供只读采样脚本 [mirror/tools/memory.sh](../mirror/tools/memory.sh)（支持追加多个 PID，进程退出或无 `Pss:` 时自动降级输出 `unavailable`）。

1. 核对板型与系统：`cat /proc/device-tree/model`、`uname -m`、`getconf LONG_BIT`、`free -h`（目标 aarch64、64 位用户空间）。
2. 分阶段采样（各稳定 5 分钟）：系统空闲 → 镜面与 Chromium →（`direct` 模式实测）→ 加 Hermes Gateway → 文字/转写/拍照问答，记录 `MemAvailable`、`vmstat 1`（`si/so`）、进程 PSS、`vcgencmd measure_temp` 与 `vcgencmd get_throttled`。
3. 延迟与路由验证：每类 20 轮，记录 p50/p95（区分转写与推理），目标本机交互反馈 <200 ms、短语音到出字 p95 ≤8 s（非流式下若旗舰模型超标，记录对比数据并评估轻量模型或 SSE 流式）。
4. 稳定性：混合负载 ≥1 小时，稳定后 `MemAvailable` ≥15%，无 OOM、持续换页、欠压或热降频，通过 24 小时试运行；断网、拔设备、拒权、取消后时钟持续且采集状态自动恢复。
5. 换板门槛：`direct` 模式若能在 Pi 3 稳定达标则无需急于换板；若启用 Hermes Gateway 或本地唤醒/TTS 后出现持续换页或 OOM，切换至 Pi 5 8 GB。
