# AskMirror · 魔镜 (Experimental Blueprint)

> **EN TL;DR:** *AskMirror ("MoJing / 魔镜")* — Open-source DIY AI smart mirror blueprint & working prototype that turns a two-way mirror + vertical monitor + Raspberry Pi into a conversational home terminal. Zero-dependency Go backend (`>= 1.24`) + native web UI (`mirror/`). Supports **DeepSeek API** (primary direct route, text + vision), **OpenAI Subscription** (via local Hermes Gateway `openai-codex` OAuth), and an **offline demo mode** out of the box. Hardware & interaction tracks (Touch / Voice-only / Side-button + Voice) are open for community co-building.

把手工单向镜和闲置竖屏，改造成可以随时对话、识图的开源家庭 AI **「魔镜」**。

**本项目当前为“方案类实验版本”**——它不是成品消费硬件，而是一套**可立即在开发机跑通的原型 + 透明的硬件/交互/模型选型蓝图**，欢迎一起实测硬件、打磨交互、共建家庭 AI 镜面方案。

<p align="center">
  <img src="pics/askmirror.png" alt="AskMirror 魔镜实机全景" width="384">
</p>

---

## 30 秒本机试玩（零密钥 · 零外设）

只需 **Go ≥ 1.24**，无需安装任何第三方运行依赖，默认进入离线演示模式（不会申请麦克风/摄像头权限，不访问外部网络）：

```sh
cd mirror
go run .
```

打开 [http://127.0.0.1:8787/](http://127.0.0.1:8787/) 即可体验纯黑镜面时钟、中文问候、模拟对话、本地中文计时（如 `计时 1 分 30 秒`、`30 秒倒计时`）和模拟拍照预览：
- `T` 打字 · `空格` 按住模拟说话 · `C` 模拟单帧拍照预览 · `Enter` 发送 · `Esc` 取消

---

## 系统架构与双主力模型路线

```text
USB 麦克风 / UVC 相机 / 按键 → Chromium 镜面单页 → Go 本机服务 (127.0.0.1:8787)
                                  ↑                 ├─ demo（默认）：本机零密钥离线演示
                         字幕 / 本地朗读            ├─ direct / deepseek（通用主力）：DeepSeek API (deepseek-flash 图文)
                                                    ├─ hermes（OpenAI 订阅 / Agent）：本机 Hermes (openai-codex → Astra)
                                                    └─ transcribe（可选）：云端兼容 STT 或本机回环 Whisper
```

| 运行路线 | 适合谁 | 核心配置 | 特点 |
|---|---|---|---|
| **`demo`（默认）** | 首次体验 UI 与交互流程 | 无需环境变量 | 零密钥、零外设权限、零网络请求 |
| **`direct` / `deepseek`（通用主力）** | 绝大多数 DIY 玩家、低内存 Pi 3/4 | `MIRROR_MODE=deepseek` + `DEEPSEEK_API_KEY` | 默认 `deepseek-flash` 原生支持图文；可选 `MIRROR_VISION_MODEL` 做文本/视觉分流；Go 服务常驻仅 ~15 MB，不依赖 Hermes |
| **`hermes`（OpenAI 订阅 / Agent 扩展）** | 已有 ChatGPT Plus/Pro 订阅或需要 Agent 技能扩展 | `MIRROR_MODE=hermes` + `HERMES_API_KEY` | 默认 `HERMES_PROVIDER=openai-codex` 复用 OpenAI 订阅额度（`gpt-6.3-astra`），受限身份隔离权限；推荐 Pi 5 8 GB |

> **关于语音转写（STT）**：DeepSeek API 与 OpenAI 订阅均不包含 OpenAI Audio Transcriptions 额度。未配置转写时，文字问答、单帧拍照与本地计时全部正常可用；启用语音按键说话可配置任意兼容 `/v1/audio/transcriptions` 的云端服务或**本机回环开源 Whisper**（回环地址免 Key）。详细变量见 [mirror/README.md](./mirror/README.md)。

---

## 开放共创议题（欢迎一起 Build）

下列关键选型有意保持开放，等待真机与社区实测数据收敛：

### 1. 显示器与交互方式（A / B / C 三案并行评估）

| 方案 | 交互方式 | 关键验证点 | 当前判断 |
|---|---|---|---|
| **A · 触屏点击** | 隔玻璃电容屏，或原屏加镜前红外触控框 | **单向镜金属镀膜电磁屏蔽（10 秒手机贴镜背面自测）**、红外框装配、指纹与擦拭误触 | 需先证伪现有镜片镀膜 |
| **B · 非触屏全程语音** | 被动显示，本地唤醒 + 全程语音打断/确认 | 本地唤醒词 + VAD + 本地神经 TTS（Piper/Sherpa-ONNX）下沉出 Chromium、回声与隐私 | 已支持可选的本地唤醒与连续字幕问答，播报仍为可选扩展 |
| **C · 原非触屏 + 侧边实体键 + 语音** | 复用原屏，木框侧边隐藏微动键/无线旋钮触发 | 盲按手感、一键打断与拍照确认 | **推荐折中**：零指纹、零后台监听、零改镜片 |

### 2. 主板与硬件 BOM 参考

| 硬件 | 推荐与定位 | 状态 |
|---|---|---|
| **Pi 4 B (2 GB)** | **当前台架开发主力**：`direct` 路线内存充裕，同步实测 Hermes Gateway 上限 | 已到位，系统烧录与上板测试中 |
| **Pi 3 B / B+ (1 GB)** | 镜背原有机型；仅建议 `direct` 低内存模式，叠加 Hermes Gateway 内存风险高 | 待对比采样（[memory.sh](./mirror/tools/memory.sh)） |
| **Pi 5 (8 GB)** | **新购长期首选**（容纳 Chromium + Hermes Gateway + 后续本地语音/TTS 余量） | 推荐升级方案 |
| **单向透视镜 + 竖屏 + 木框** | 手工木框 + DELL S2340Mc（DVI-D）竖屏与单向透视镜（如上图） | 已验证光学显示，待配 Micro-HDMI→DVI 短线接 Pi 4 |
| **USB 全向麦克风（v1 纯字幕）** | Linux UAC 免驱、带物理静音键与状态灯；v1 仅拾音+镜面出字，免扬声器/AEC；后续开启语音播报再换带硬件 AEC 的麦箱一体机 | 已到位，待上板联调 STT |
| **USB 摄像头（UVC）** | 首选带物理遮挡盖的 UVC 摄像头（内置冷启动预热帧防黑图）；空间受限再评 Camera Module 3 | v1 语音文字闭环后跟进隔镜实测 |

---

## 文档导航

- [架构、硬件选型与真机验收指标](./docs/architecture.md) — 完整 A/B/C 方案对照、内存口径、模型路由与上板门槛
- [实施计划与路线图](./docs/plan.md) — 当前里程碑与待验证清单
- [镜面原型开发与配置指南](./mirror/README.md) — 环境变量全表、DeepSeek / Hermes 配置与离线测试命令
- [参与贡献与提交实测报告](./CONTRIBUTING.md) — 如何提交树莓派实测数据、光学/触控验证或代码 PR

---

## 许可协议

本项目采用 [MIT License](./LICENSE.md) 开源。
