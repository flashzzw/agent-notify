# Agent Notify

这是一个 Go 命令行应用，支持 Claude Code、Codex、新版 Senpi-based OMO、ZCode、Grok、Factory Droid 与 Antigravity（别名 `agy`），以及 Windows Toast 与多远程渠道（企业微信、ntfy、Bark、钉钉、Slack、自定义 Webhook），覆盖 Windows 原生与 WSL。

## 常用命令

```bash
make test
bun test magpie-plugin
make build
make package VERSION=v0.1.0
go test ./internal/notify -run TestName
go vet ./...
```

## 架构

- `internal/cli`：Cobra 命令和 Survey 交互向导。
- `internal/config`：`~/.agent-notify/config.yaml` 与唯一 Agent / 渠道 / 事件静态元数据目录（`agents.go`、`channels.go`、`events.go`），按目录动态序列化 Agent 配置并驱动渠道选择、校验、远程冻结与事件展示；保存前校验 Webhook 与超时。
- `internal/agents`：统一 Agent 运行时注册表（路径解析、安装/卸载、hook 解析绑定）。
- `internal/app`：安装、启用、卸载 Agent 接入的生命周期。
- `internal/claudehooks`、`internal/codexhooks`、`internal/senpihooks`、`internal/zcodehooks`、`internal/grokhooks`、`internal/droidhooks`、`internal/antigravityhooks`：各 Agent 的 hook / Senpi 扩展协议解析与接入配置（JSON-hook Agent 复用 `hookinstall.JSONHookSpec`，统一 `Install(path, binaryPath, hookinstall.Options)` 入口；Antigravity 另提供 `HookReply` 在 stdout 输出放行 JSON 契约）。
- `internal/hookinstall`：深模块，集中封装 JSON-hook 配置文件的声明式安装、保序改写、增量同步、前置规范化校验（`BeforeInstall`）、根级事件 / 扁平 handler / matcher 组、备份与空文件卸载清理，对外仅暴露 `Options` 与 `JSONHookSpec`。
- `internal/agenthooks`：统一 hook 处理入口（`Handle`）与分发层（`Dispatch`：经 `notify.BuildSender` / `notify.BuildEnabledSenders` 组装发送器、去重、单渠道隔离超时和日志；通知模板在 Dispatch 层渲染）。
- `internal/notify`：独立模式渠道构造注册表（`channels.go`，与 `config.ChannelCatalog()` 1:1 对齐）、纯领域事件 `Event` 与本机渲染视图 `Message`（`CustomTitle`）、`Dispatcher` 多渠道并发扇出与单渠道独立超时、企业微信 HTTP Sender 与 Windows/WSL Toast（`ToastPolicy` / `ToastRequest` 结构化请求模型、嵌入 `toast.ps1` 与 `magpie-plugin/toast.ps1` 共享契约、`DiagnoseDesktop` 环境诊断接缝；按 Agent 区分的通知身份与小图标、attribution 项目名；正文只有文字）。
- `internal/magpieforward`：转发模式——找到 magpie 插件的端点文件并按 v1 线协议上报纯领域事件（与 `magpie-plugin/` 共享 `contracts/magpie-event-v1.json` 契约夹具）。
- `internal/state`：发送去重、冻结和日志文件。
- `internal/common`：纯底层通用工具（原子写入、文件锁、保序 JSON、宽容 JSON、hook payload 上限流式解码、命令路径与 shell 引用、PowerShell 编码与截断）。

`magpie-plugin/` 是 magpie 网关插件（Bun，`bun test magpie-plugin`），通知的中枢：网关钩子判断回合完成与失败，本地服务接收 Go 程序转发的 hook 事件，两者在 `hub.mjs` 汇合后发送；渠道、事件与 Agent 元数据分别由无依赖共享 schema（`page/channels-schema.js`、`page/events-schema.js`、`page/agents-schema.js`）统一驱动运行时与设置页。开启转发（`install --magpie`）时，Go 端不再按本机 `events` 过滤，文案与渠道由插件决定；取舍见 `docs/adr/0003-magpie-plugin-as-notification-hub.md`。改上报协议时同步更新 `contracts/magpie-event-v1.json` 与两端实现。

OMO 使用新版 Senpi Extension。用户级扩展位于 `~/.omo/agent/extensions` 或 `~/.senpi/agent/extensions`，项目级位于 `.senpi/extensions`。不要把新版 OMO 当作旧版 OpenCode 插件或 OMP。

通知是单向的；代码不包含通知点击后返回终端、窗口聚焦或终端 helper 逻辑。hook 处理必须无交互、快速失败并写日志，不能阻断 Agent。

Webhook 属于敏感配置，错误和诊断输出不得泄露完整 URL。修改公共配置结构时同步更新迁移、校验和测试。测试从公开接口验证行为，不测试私有实现细节。
