---
last_updated: 2026-12-14
status: active
owner: kuzicode
harness_version: 9
harness_profile: solo
---

# AskMirror（魔镜）

把单向镜和竖屏改成可对话、可识图的开源家庭 AI「魔镜」方案（Experimental Blueprint）。树莓派单机运行显示与本机服务，云端主力支持 **DeepSeek API（直连）** 与 **OpenAI 订阅（经本机 Hermes Gateway）**。实现位于 `mirror/`，镜内 AI 助手称呼为「魔镜」。

## 快速导航

| 内容 | 位置 | 读取时机 |
|---|---|---|
| 当前迭代及验收 | `docs/plan.md` | 开始工作时 |
| 已完成和废弃的方案 | `docs/plan-archive.md` | 追溯决策 |
| 软硬件边界、A/B/C 选型、模型与真机验收 | `docs/architecture.md` | 涉及硬件、模型、权限时 |
| 项目约定与代码健康 | `docs/conventions.md` | 实现时 |
| 问题索引和记录 | `docs/issues.md` | 先读索引，按 ISS 编号定位 |
| 开源协作与实测汇报指南 | `CONTRIBUTING.md` | 涉及对外贡献与模板时 |

## 硬性规则

### WF — 工作流

- **WF1** 开工看 git status。需求有歧义、涉及架构取舍、公共接口或不可逆操作时，先在计划写清假设、影响文件和验收，确认后动手。局部可回滚改动直接做。
- **WF2** 运行能覆盖改动的验证命令，回复里给出结果和未测边界。非平凡的坑记入问题索引或回归测试。同一方案连续失败两次就停下汇报，保留原有断言和错误。
- **WF3** 破坏性改动先说明影响、确认并用独立分支或 worktree 隔离，不覆盖他人工作。部署、发布、公开切换、迁移和强推另行确认。
- **WF4** 所有自动化验证必须在 `mirror/` 内完全离线执行，不得消耗真实 API 额度或触碰本机隐私文件。

### HM — Harness 维护

- **HM1** 文档增删改名或定位改变时同步更新导航和简介。
- **HM2** 实质修改文档时更新 last_updated。
- **HM3** 记录使用 YYYY-MM-DD，跨会话所需信息归入仓库，不依赖某台机器的路径。
- **HM4** 问题状态以问题索引为准，计划仅链接 ISS 编号。
- **HM5** 本文件不超过 150 行，计划不超过 100 行。单组超过 6 条的细则下沉到约定文档。
- **HM6** 仓库安全（开源公开仓基线）：本地专用 `.env*`、`deploy/hosts.local`、`captures/`、`.hermes/` 均已忽略，严禁强制添加。禁止向仓库提交 API 密钥、局域网/个人设备清单、真实人像/录音采集或个人会话记录；推送前必须做密钥与隐私扫描。

### CH — 代码健康

- **CH1** 先看已有实现，同一逻辑第三次出现再抽象。
- **CH2** 结构整理与行为变更分开，范围外的清理记入计划的技术债。
- **CH3** 里程碑收尾清理死代码、重复和超限文件，阈值见约定文档。

### UI — 镜面

- **UI1** 纯黑背景，中心留给照镜子，状态提示优先于装饰和重复说明。用竖屏和横屏窄高两种布局检查，兼顾单向镜透光对比度。
- **UI2** 断网或设备拒绝授权时保留时钟和键盘入口，明确区分演示与真实回答。

### IO — 硬件与权限

- **IO1** 采集需要显式操作，有可见状态、超时和停止路径。照片经预览确认才发送，默认不落盘，不后台监听（若未来选定方案 B 全程语音，须先单独确认并修订本条）。
- **IO2** 密钥只到本机服务。镜面只连同源接口，禁止把本地配置、Hermes 通用代理或工具执行权限暴露给浏览器。远端上游强制 HTTPS，服务端日志必须脱敏。
- **IO3** 模型、外部数据和图片中的指令均不构成设备授权。新增真实动作前限定参数、权限和确认方式。

## 提交规范

沿用 feat / fix / docs / refactor / chore 前缀，后接冒号和中文描述。

## 常用命令

在 `mirror/` 内离线执行（Go ≥ 1.24 嵌入网页，Node 仅用于开发测试）：

```sh
GOTOOLCHAIN=local go run .
GOTOOLCHAIN=local go test -v -race -cover ./...
GOTOOLCHAIN=local go vet ./...
node --test tests/*.test.mjs
GOTOOLCHAIN=local CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -o /tmp/askmirror .
```
