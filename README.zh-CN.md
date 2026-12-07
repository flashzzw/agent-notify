<p align="center">
  <img src="docs/assets/logo.svg" width="84" alt="Agent Notify">
</p>

<h1 align="center">Agent Notify</h1>

<p align="center">
  <strong>Agent 需要你时，第一时间收到提醒。</strong><br>
  面向 Windows 与 WSL 的多 Agent 单向通知工具：覆盖 7 款编程 Agent、多渠道并发推送，支持独立 CLI 与 magpie 网关插件双模式。
</p>

<p align="center">
  <a href="README.md">English</a> ·
  <a href="docs/usage.md">使用与排错</a> ·
  <a href="magpie-plugin/README.md">magpie 插件</a> ·
  <a href="https://github.com/flashzzw/agent-notify/releases/latest">下载发行版</a> ·
  <a href="https://github.com/flashzzw/agent-notify/issues">反馈问题</a>
</p>

<p align="center">
  <a href="https://github.com/flashzzw/agent-notify/actions/workflows/test.yml"><img src="https://github.com/flashzzw/agent-notify/actions/workflows/test.yml/badge.svg" alt="Test"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-blue.svg" alt="License: MIT"></a>
</p>

---

## 核心特性

- **开箱接入 7 款编程 Agent** — Claude Code、Codex、基于 Senpi 的新版 Oh My OpenCode（OMO）、ZCode、Grok、Factory Droid 与 Antigravity（别名 `agy`）。
- **专为 Windows 10/11 与 WSL 打磨的系统通知** — 按 Agent 区分独立通知身份与内置图标（`Claude Notify`、`Codex Notify`、`OMO Notify`、`ZCode Notify`、`Grok Notify`、`Droid Notify`、`Antigravity Notify`），底部归属行展示项目名、纯文字正文、按事件分级保留时长，并可选开启 Windows 11 高优紧急通知。
- **多渠道并发扇出与故障隔离** — 支持 Windows 通知、企业微信、ntfy、Bark、钉钉、Slack 与自定义 HTTP(S) Webhook（magpie 插件另支持 Gotify 与 Server酱），单渠道独立超时、互不拖累，内置防重复推送去重。
- **独立运行或中枢转发任选** — 既可单文件独立运行，也可接入仓库内置的 [magpie 插件](magpie-plugin/README.md)，让 Windows 与 WSL 两侧共用同一份渠道与凭据配置。
- **安全且绝不阻断 Agent** — Hook 全程无交互、快速失败、写日志后正常返回；坚持单向提醒定位（不劫持终端焦点）；`config show` 与运行日志自动脱敏所有渠道密钥。

## 选择适合你的模式

| 模式 | 适用场景 | 工作方式 |
| --- | --- | --- |
| **独立 CLI 模式** | 直接在 Windows 或 WSL 中使用任意受支持的 Agent | 单个 `agent-notify` 二进制写入 Agent hook，按每个 Agent 独立配置的渠道直接发送通知。 |
| **magpie 插件中枢模式** | 使用 [magpie](https://usemagpie.ai) 网关，希望跨 Windows / WSL 统一管理通知 | 在插件里配置一次渠道即可。走网关的 Agent 无需安装任何 hook 就能收到完成/失败提醒（附带用时、模型与来源）；需要「等待授权 / 等待输入」或不走网关的 Agent，再在对应一侧运行 `agent-notify install --agent <id> --magpie` 转发。 |

> 同一侧不要对同一个 Agent 同时启用独立模式（`--channels`）与 magpie 插件，否则同一个回合会重复发送两条通知。

## 快速开始

### 方式一：独立 CLI 模式

#### 1. 下载发行版

前往 [Releases](https://github.com/flashzzw/agent-notify/releases/latest) 按 Agent 所在环境下载压缩包（常规 Intel/AMD 选 `amd64`，ARM 设备选 `arm64`）：

| Agent 运行环境 | 发行压缩包 |
| --- | --- |
| Windows 10/11 原生 | `agent-notify-<版本>-windows-amd64.zip` 或 `windows-arm64.zip` |
| WSL | `agent-notify-<版本>-linux-amd64.tar.gz` 或 `linux-arm64.tar.gz` |

解压到**固定目录**（Agent hook 会记录程序的绝对路径），建议将该目录加入 `PATH`。运行通知工具本身无需 Go 或额外的 Node.js 环境。发行二进制暂未签名，可用随附的 `SHA256SUMS` 校验完整性（详见[校验下载](docs/usage.md#校验下载--verify-downloads)）。

> WSL 桌面通知需要启用 Windows 互操作并能调用 `powershell.exe`。本版本不包含普通 Linux 桌面通知渠道。

#### 2. 通过交互向导或命令行安装

在解压目录下直接运行进入交互向导：

```powershell
# Windows 原生 PowerShell
.\agent-notify.exe
```

```bash
# WSL
chmod +x agent-notify
./agent-notify
```

或直接使用非交互命令行安装（将 `claude` 替换为 `codex`、`omo`、`zcode`、`grok`、`droid` 或 `antigravity` / `agy`）：

```bash
# 仅开启 Windows 桌面通知
agent-notify install --agent claude --channels system
agent-notify test system --agent claude
agent-notify doctor
```

同时启用多个渠道（渠道密钥可在 `init` 向导的隐藏输入框中粘贴，或在自动化脚本中通过环境变量注入，完整变量列表见 [docs/usage.md](docs/usage.md#自定义目录--custom-paths)）：

```bash
# 示例：Windows 通知 + 企业微信（通过密钥管理工具预先注入 AGENT_NOTIFY_WECOM_WEBHOOK）
agent-notify install --agent claude --channels system,wechat-work
agent-notify test wechat-work --agent claude
```

追加 `--system-urgent` 可为高优事件（等待授权 / 等待输入 / 运行失败）开启 Windows 11 紧急通知（`scenario="urgent"`），Windows 10 会自动降级兼容。

### 方式二：配合 magpie 插件使用

需要 magpie `0.1.3443` 或更新版本，可直接从 GitHub 安装插件：

```bash
magpie plugin add github:flashzzw/agent-notify
```

随后在 magpie 侧边栏打开 **Agent 通知** 页面配置渠道，Windows 与 WSL 两侧共用这一份设置。

如需捕获本地的「等待授权 / 等待输入」事件，或接入不走网关的 Agent，在对应一侧运行转发安装：

```bash
agent-notify install --agent claude --magpie
agent-notify test magpie
agent-notify doctor
```

WSL 侧通过 Windows 互操作访问 Windows 上的 magpie 端点，同时支持默认 NAT 与 mirrored 网络；若插件暂不可达，本机订阅的事件会自动降级为 Windows 桌面通知。插件选项与去重机制详见 [magpie-plugin/README.md](magpie-plugin/README.md)。

## 支持的 Agent

| Agent | `--agent` 标识（别名） | 默认用户级接入位置 | 支持事件 | 生效方式 |
| --- | --- | --- | --- | --- |
| **Claude Code** | `claude`（`claude_code`） | `~/.claude/settings.json` | 授权、输入、完成、失败、子代理完成\*、工具失败\* | 自动生效 / 新会话生效 |
| **Codex** | `codex` | `~/.codex/hooks.json` + `config.toml` | 授权、完成、运行中断\*、子代理完成\* | 重启 Codex 并运行 `/hooks` 审核信任 |
| **Oh My OpenCode** | `omo`（`opencode`） | `~/.omo/agent/extensions/agent-notify.ts`（否则 `~/.senpi/agent/extensions/agent-notify.ts`） | 授权、输入、完成、失败、运行中断\*、子代理完成\* | 运行 `/reload` 或重启 OMO |
| **ZCode** | `zcode` | `~/.zcode/cli/config.json`（`hooks.events` 且开启 `hooks.enabled`） | 授权、完成、工具失败\* | 如正在运行则重启 ZCode |
| **Grok** | `grok` | `~/.grok/hooks/agent-notify.json` | 授权、输入、完成、失败、工具失败\* | 重启会话 |
| **Factory Droid** | `droid` | `~/.factory/hooks.json` | 授权、输入、完成、运行中断\*、子代理完成\* | 热重载无需重启（可用 `/hooks` 检查） |
| **Antigravity** | `antigravity`（`agy`） | `~/.gemini/config/hooks.json`（命名组 `agent-notify`） | 输入（`ask_question`）、完成、失败、运行中断\* | 下次执行生效（`/hooks` 或 `Customizations > Hooks`） |

- 标注 `*` 的事件（`run_interrupted`、`subagent_completed`、`tool_failed`）均为 **opt-in 可选事件**：全新安装与升级均默认关闭，需在 `init` 或 `--events` 中显式勾选。
- **Hook 订阅快照**：各 Agent 的 hook 配置在安装时写入。升级 `agent-notify` 后，对相应 Agent 重跑一次 `install` 即可增量同步新增事件（用户原有其他 hooks 会被完整保留）。
- **项目级与自定义路径**：支持 `--scope project` 与 `--settings <路径>` 覆盖接入目标，详见 [docs/usage.md](docs/usage.md)。
- **OMO 说明**：接入新版 Senpi Extension 接口（`agent_settled`、`herdr:blocked`），不安装旧版 OpenCode 插件。
- **Antigravity 说明**：任意执行路径下都会向 stdout 返回合法放行 JSON（`{"decision":"allow"}` / `{}`），确保绝不误阻断工具调用。

## 通知渠道

| 渠道 | 独立 CLI（`--channels`） | magpie 插件 | 特点与安全约束 |
| --- | --- | --- | --- |
| **Windows 通知** | `system` | `toast` | 支持 Windows 10/11 与 WSL；独立 Agent 图标与身份（离线内置缓存）、分级过期时间、可选 Win11 紧急提醒 |
| **企业微信** | `wechat-work` | `wecom` | 群机器人纯文本（`msgtype: text`），兼容微信端，按 UTF-8 字符边界安全截断至 2048 字节以内 |
| **ntfy** | `ntfy` | `ntfy` | 支持 `ntfy.sh` 或自建服务，JSON 发布，支持 Bearer Token 与按事件自动/指定优先级（`1`–`5`） |
| **Bark** | `bark` | `bark` | iOS 推送，支持 `api.day.app` 或自建 `bark-server`；`device_key` 走 POST 请求体，不暴露在 URL 中 |
| **钉钉** | `dingtalk` | — | 自定义群机器人 Webhook，支持可选 HMAC-SHA256 加签密钥 |
| **Slack** | `slack` | `slack` | Incoming Webhook（`hooks.slack.com/services/…`）纯文本消息 |
| **Gotify** | — | `gotify` | 自建推送服务，经 `X-Gotify-Key` 请求头鉴权 |
| **Server酱** | — | `serverchan` | 同时支持 Server酱 Turbo（`SCT…`）与 Server酱³（`sctp…`） |
| **自定义 Webhook** | `webhook` | `webhook` | 向任意 HTTP(S) 接口 POST v1 结构化事件 JSON（含 `cwd`、`agent`、`event`、`title`、`body` 等），支持自定义认证头并保护保留头 |

### 可订阅事件

| 事件 ID | 展示名 | 默认订阅 | Toast 保留时长 | 支持 Win11 紧急模式 |
| --- | --- | --- | --- | --- |
| `permission_required` | 🔐 等待授权 | 开启 | 30 分钟 | 是 |
| `input_required` | ⌨️ 等待输入 | 开启 | 30 分钟 | 是 |
| `run_completed` | ✅ 运行完成 | 开启 | 5 分钟 | 否 |
| `run_failed` | ❌ 运行失败 | 开启 | 15 分钟 | 是 |
| `run_interrupted` | 🛑 运行中断 | 关闭（按需开启） | 2 分钟 | 否 |
| `subagent_completed` | 🤖 子代理完成 | 关闭（按需开启） | 3 分钟 | 否 |
| `tool_failed` | ⚠️ 工具失败 | 关闭（按需开启） | 10 分钟 | 否 |

独立模式下可通过 `behavior.title_template` 与 `behavior.body_template` 自定义通知标题与正文（支持 `{agentName}`、`{event}`、`{project}`、`{workspace}`、`{session}`、`{message}`、`{time}` 占位符），详见[通知模板](docs/usage.md#通知模板--notification-templates)。

## 日常命令速查

```bash
agent-notify                                        # 启动交互式菜单
agent-notify doctor                                 # 只读检查配置、接入、路径与 Windows 专注助手状态（不发消息）
agent-notify config show                            # 查看当前配置（自动隐藏所有密钥与 Webhook）
agent-notify config path                            # 打印生效的配置文件路径
agent-notify test <渠道|magpie> --agent claude      # 发送一条测试通知验证渠道
agent-notify send "构建已完成" --channel system      # 显式发送自定义通知
agent-notify disable --agent codex                  # 暂停单个 Agent 通知（保留 hook 接入）
agent-notify enable --agent codex                   # 恢复单个 Agent 通知
agent-notify freeze --for 30m                       # 临时暂停全部远程渠道（桌面通知继续）
agent-notify unfreeze                               # 立即恢复远程渠道
agent-notify uninstall --agent claude               # 无损卸载接入（--agent all 卸载全部，保留其他 hooks 与配置）
```

配置、去重状态、冻结状态、日志与备份文件默认保存在 `~/.agent-notify/`（Windows 为 `%USERPROFILE%\.agent-notify\`），可通过 `--config <路径>` 或环境变量 `AGENT_NOTIFY_CONFIG` 指定其他路径。

## 隐私与安全

- **外发内容**：已启用的远程渠道会收到事件类型、消息正文及可用的项目/工作目录信息。Agent 输出摘要可能包含代码片段或仓库名称；如果推送到多人可见的群聊，请评估是否关闭 `includeText`（magpie 插件）或收窄远程渠道。
- **本地凭据**：本地 `config.yaml` 与 `.bak` 备份包含渠道密钥（Webhook URL、Token、Device Key、加签密钥与自定义认证头），请妥善保管、切勿提交或明文分享；`agent-notify config show` 与运行日志会自动脱敏。
- **只读诊断**：`doctor` 只检查环境状态（包括 Windows 专注助手 / 勿扰模式），绝不静默修改系统通知设置。
- 分享诊断日志或报告安全问题前，请先阅读 [SECURITY.md](https://github.com/flashzzw/agent-notify/blob/main/SECURITY.md)。

## 开发与测试

环境要求：

- **Go 1.25+** — 核心 CLI 与 Go 测试套件
- **Bun** — 运行 `magpie-plugin` 测试套件（`bun test magpie-plugin`）
- **Node.js 22+** *（可选）* — 运行 Senpi 扩展契约测试，未安装时自动跳过
- **Python 3 + Make** *（可选）* — 生成跨平台发行包（`make package`）

```bash
make test                    # 运行 Go 单元测试与集成测试
bun test magpie-plugin       # 运行 magpie 插件测试
make vet                     # 静态检查
make build                   # 编译二进制到 bin/
make package VERSION=v0.1.0  # 生成发行压缩包与 SHA256SUMS 到 dist/
```

原生 Windows 未安装 Make 时可直接执行：

```powershell
go test ./...
go vet ./...
bun test magpie-plugin
go build -o bin/agent-notify.exe ./cmd/agent-notify
python scripts/package.py --version v0.1.0
```

贡献规范与架构取舍见 [CONTRIBUTING.md](https://github.com/flashzzw/agent-notify/blob/main/CONTRIBUTING.md) 与 [docs/adr/](docs/adr/)。

## 许可证与来源

基于 [MIT](LICENSE) 许可证开源。

本项目由 [hellolib/agent-notify](https://github.com/hellolib/agent-notify) 衍生改造，完整保留原作者版权与 Git 提交历史。本仓库维护面向 Windows / WSL 的独立版本与发布序列，与上游 npm 包及 Release 相互独立。
