# ADR 0004：多渠道扩展与 Windows 10/11、WSL 通知策略

## 状态

已接受

## 背景

ADR 0001 与 ADR 0003 将首期渠道限定为 Windows Toast 与企业微信机器人。实际使用中存在两类明确需求：

1. 用户希望把提醒推送到手机、桌面跨端或自有工作流（ntfy、Bark、钉钉、Slack、Gotify、Server酱、自定义 Webhook），同时保持「配置简单、单向通知、零外部守护进程」的定位；
2. Windows 10 21H2/22H2、Windows 11 23H2/24H2 与 WSL1/WSL2 在应用通知身份、专注助手 / 勿扰模式以及 `scenario="urgent"` 行为上存在系统级差异，需要统一策略与只读排错能力，而不是只在出问题时无声丢通知。

## 决策

1. **多渠道扩展与单一真相源**：
   - `magpie-plugin/` 扩展至 8 个内置渠道：`toast`、`wecom`、`ntfy`、`bark`、`gotify`、`serverchan`、`slack`、`webhook`，由无依赖 `page/channels-schema.js` 唯一驱动运行时校验、脱敏与无网络沙箱配置页，发送适配统一经过 `channels.mjs` 受控 HTTP 传输与出口脱敏。
   - Go 独立模式扩展至 7 个内置渠道：`system`、`wechat-work`、`ntfy`、`bark`、`dingtalk`、`slack`、`webhook`，由 `internal/config/channels.go` 的 `ChannelCatalog()`（含声明式 `ChannelFieldSpec`）唯一驱动 CLI 参数、向导交互、环境变量注入、`freeze`、脱敏与 `doctor`，并与 `internal/notify/channels.go` 通过契约测试保持 1:1 对齐。
   - 环境变量注入（`ApplyChannelEnv`）只作用于当前已启用的渠道，避免静默覆写未启用渠道已保存的凭据。
   - 自定义 Webhook 采用跨端同构的 v1 结构化 JSON 载荷（统一使用 `cwd` 表示工作目录），并禁止覆盖 `Host`、`Content-Type`、`Content-Length`、`Transfer-Encoding`、`Connection` 等保留 HTTP 头。
2. **Windows 10/11 与 WSL 通知策略**：
   - 为每个 Agent 在开始菜单 `Programs\Agent Notify\` 下生成带 `System.AppUserModel.ID` 与 PNG-in-ICO 图标的 `.lnk` 快捷方式，目标指向 `rundll32.exe` 且不注册 `ToastActivatorCLSID`（继续坚持 ADR 0001 单向通知决策）；图标哈希变更时自动原子刷新 `.lnk`，未变更时跳过 `Add-Type` 保持快路径。
   - Toast 过期时间按事件分级管理（`permission_required` / `input_required` / `account` 1800s、`run_failed` 900s、`tool_failed` 600s、`run_completed` 300s、`subagent_completed` 180s、`run_interrupted` 120s、`test` 60s），Go 端与插件端通过跨端单测守卫一致。
   - Windows 11 `scenario="urgent"` 为 opt-in（Go 端 `channels.system.urgent` / `--system-urgent`，插件端 `channels.toast.urgent`），仅作用于高优事件；Windows 10（`CurrentBuild < 22000`）在发送脚本内自动剥离 `scenario="urgent"`，并在运行时失败时降级重试。
   - `internal/notify/toast.ps1` 与 `magpie-plugin/toast.ps1` 保持逐字节一致，由 Go 与 Bun 双端测试守卫。
3. **只读 `doctor` 诊断接缝**：
   - hook 热路径上的 `DiagnoseDesktop` 保持零子进程；仅 `agent-notify doctor` 调用 `DiagnoseDesktopFull`，执行只读 `desktop_probe.ps1` 检测 Windows Build、WNF 专注助手 / 勿扰状态、`SHQueryUserNotificationState`、全局及应用通知开关，以及**仅已启用系统通知的 Agent** 对应的开始菜单快捷方式。

## 已知取舍

- 飞书自定义机器人需要富文本或特定交互约定，当前先用自定义 Webhook 覆盖，暂缓作为独立内置渠道。
- 插件侧的 Gotify 与 Server酱面向自托管/个人网关场景，Go 独立模式优先覆盖 ntfy / Bark / 钉钉 / Slack / 自定义 Webhook。
- 点击聚焦终端与静默修改系统勿扰设置仍然不做（遵循 ADR 0001）。
