# Contributing to AskMirror（魔镜）

欢迎一起构建和验证 AskMirror（魔镜）！作为面向 DIY 玩家与开发者的**开源实验方案仓库**，以下几类贡献同样宝贵：

## 1. 最需要的社区实测贡献

无需写代码也能帮大忙——请使用 [Hardware Experiment Report](.github/ISSUE_TEMPLATE/hardware-experiment.md) 模板提交脱敏实测数据：

- **主板内存与稳定性数据**：在 Pi 3 / Pi 4 / Pi 5 或其他 ARM64 单板机上运行 `sh mirror/tools/memory.sh <pids...>`，对比 `direct`（DeepSeek API）与叠加 Hermes Gateway 的 `MemAvailable`、换页增量和温度。
- **单向镜光学与交互验证（方案 A / B / C）**：
  - 方案 A：不同材质单向镜（金属镀膜 vs 介质镀膜 vs 亚克力）的隔镜电容触控结果、红外触控框装配尺寸与竖屏映射经验；
  - 方案 B：树莓派上的本地唤醒词（openWakeWord / Sherpa-ONNX）、回声消除（AEC）与本地中文神经 TTS（Piper / Sherpa-ONNX）实测；
  - 方案 C：镜框侧边实体微动键 / USB HID 按键 / 无线旋钮的装配方案。
- **摄像头隔镜成像**：不同 UVC 摄像头或 Camera Module 3 在单向镜后的白天/夜间曝光和遮光隔断方案。

## 2. 提交代码 PR

1. 开发前先读 [AGENTS.md](./AGENTS.md) 与 [docs/conventions.md](./docs/conventions.md) 了解安全、UI 和代码健康约定。
2. 所有测试必须**完全离线**，不得依赖真实 API 密钥、外部网络或本机隐私文件。
3. 提交前在 `mirror/` 内运行完整校验：

```sh
cd mirror
GOTOOLCHAIN=local go test -v -race -cover ./...
GOTOOLCHAIN=local go vet ./...
node --test tests/*.test.mjs
GOTOOLCHAIN=local CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -o /tmp/askmirror .
rm -f /tmp/askmirror
```

4. 提交信息遵循 `feat:` / `fix:` / `docs:` / `refactor:` / `chore:` 前缀。

## 3. 安全与隐私底线

- **严禁提交**任何 `.env*`、API Key、局域网/公网 IP、个人设备清单、真实人像照片、原始录音或 Hermes 会话记录。
- 涉及媒体采集、自动监听或设备动作的改动，必须明确保留可见状态、超时与停止路径，且照片默认仅预览确认后上传、不落盘（见 [AGENTS.md](./AGENTS.md) IO1–IO3）。
