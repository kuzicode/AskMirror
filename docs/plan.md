---
last_updated: 2026-12-14
status: active
---

# AskMirror（魔镜）实施计划

[历史里程碑](./plan-archive.md) · [架构与硬件](./architecture.md) · [问题索引](./issues.md)

## 当前阶段：开源实验蓝图（`main`）

本仓库定位为**面向开源共建的方案类实验版本**：主力支持 **DeepSeek API（直连）** 与 **OpenAI 订阅（经 Hermes `openai-codex`）**，主板与显示器交互保持开放选型，等待真机与社区实测数据收敛。

## 显示器与交互方式（A / B / C 待选型）

[三案对照与验收](./architecture.md#显示器与交互方式abc三案待选型)独立于主板选型。

- [ ] A · 触屏点击：先用手机贴现有单向镜背面 10 秒证伪金属镀膜屏蔽；若走红外触控框，核对木框尺寸、竖屏映射与擦拭误触。
- [ ] B · 非触屏全程语音：评估本机离线唤醒 + VAD + Piper/Sherpa-ONNX TTS 下沉方案，经单独确认修订 IO1 后再试跑免键唤醒、打断与拍照语音确认。
- [ ] C · 原非触屏 + 镜框侧边实体键 + 语音（推荐折中）：复用原屏与 USB HID 按键，验证盲按手感、一键打断与拍照确认。
- [ ] 相同任务比较三案成功率、耗时、误操作与改造成本，全部要求未确认照片上传为零。

## M2 · 真机台架实测与社区数据回收（待上板）

预计涉及 `mirror/tools/memory.sh`、`mirror/web/media.mjs`、`mirror/gateway.go` 与文档。只提交脱敏实测数据，原始日志、密钥与真实照片留在本机。

- [ ] 在 Pi 3（1 GB）上先跑 `MIRROR_MODE=direct`（DeepSeek API）基线，再叠加 Hermes Gateway，按架构文档记录内存、交换、温度与延迟，决定是否换购 Pi 5 8 GB。
- [ ] 实测双主力路线：DeepSeek API（`deepseek-flash` 图文 / `deepseek-v4-pro` + 视觉分流）与 Hermes `openai-codex` OpenAI 订阅路由（`GET /api/model/options`、`GET /v1/toolsets` 核权）。
- [ ] 验证语音转写（云端兼容接口或本机回环 Whisper）与树莓派本地中文 TTS（Piper / Sherpa-ONNX），评估是否需要 SSE 流式输出。
- [ ] 先裸机后隔镜测试 UVC 摄像头曝光预热与回声消除（AEC），按门槛定型硬件 BOM。
- [ ] 精简 pass（CH3），收尾临时联调代码。

## 待办

| 优先级 | 功能 | 进入条件 |
|---|---|---|
| 高 | 硬件静音开关与摄像头物理遮挡 | 三案共用，定型外设位置后验证 |
| 高 | SSE 流式回复与本地轻量神经 TTS | M2 实测延迟与 Raspberry Pi 声线后启动 |
| 中 | 天气、日历、新闻等受控信息卡片 | 逐项确认免费/可控数据源与零密钥透传 |
