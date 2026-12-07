<p align="center"><img src="docs/assets/logo.svg" width="88" alt="Agent Notify 铃铛"></p>

# Agent Notify

**Agent 需要你时，及时收到提醒。** 将等待授权、等待输入、任务完成和任务失败事件发送到 Windows 系统通知，以及企业微信、ntfy、Bark、钉钉、Slack 或自定义 Webhook。

[English](README.md) · [下载](https://github.com/flashzzw/agent-notify/releases/latest) · [反馈问题](https://github.com/flashzzw/agent-notify/issues)

[![Test](https://github.com/flashzzw/agent-notify/actions/workflows/test.yml/badge.svg)](https://github.com/flashzzw/agent-notify/actions/workflows/test.yml)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

本版本面向 **Windows 和 WSL**，接入 **Claude Code、Codex、基于 Senpi 的新版 Oh My OpenCode（OMO）、ZCode、Grok、Factory Droid 与 Antigravity（别名 `agy`）**。每个 Agent 可以单独配置 Windows 通知、企业微信、ntfy、Bark、钉钉、Slack 或自定义 Webhook，支持多渠道并发发送与独立超时。交互向导目前使用中文。

企业微信通知使用纯文本，兼容微信端显示；内容包含标题、正文、时间及可用的项目、工作目录和会话信息。超长内容按 UTF-8 字节安全截断，整条消息不超过 2048 字节。

Windows 通知顶部按 Agent 显示独立名称与小图标：`Codex Notify`、`Claude Notify`、`OMO Notify`、`ZCode Notify`、`Grok Notify`、`Droid Notify`、`Antigravity Notify`，底部 attribution 行显示项目名。正文只有文字：只包含事件消息本身，不放图片，也不再附带时间行。图标内置于程序，首次通知时缓存到 Windows 本地目录，Windows 原生和 WSL 均可离线使用。标题与正文可通过 `behavior.title_template` / `body_template` 占位符（如 `{agentName}`、`{event}`）自定义，详见[使用与排错](docs/usage.md)。

## 下载安装

打开 [Releases](https://github.com/flashzzw/agent-notify/releases/latest)，按 Agent 所在环境下载。普通 Intel/AMD 电脑选择 `amd64`，ARM 设备选择 `arm64`。

| Agent 运行环境 | 压缩包 |
| --- | --- |
| Windows 10/11 原生 | `agent-notify-<版本>-windows-amd64.zip` 或 `windows-arm64.zip` |
| WSL | `agent-notify-<版本>-linux-amd64.tar.gz` 或 `linux-arm64.tar.gz` |

解压到固定目录。包内包含 `agent-notify.exe`（Windows）或 `agent-notify`（WSL）、使用文档和 MIT 许可证。通知工具本身不需要安装 Go 或额外的 Node.js；编程 Agent 仍需它自己的运行环境。

在解压目录中打开 Windows PowerShell：

```powershell
.\agent-notify.exe
```

WSL 用户在解压目录中运行：

```bash
chmod +x agent-notify
./agent-notify
```

按向导选择 Agent、安装范围、渠道和事件。一般选择「当前用户」，多个 Agent 分别配置。将解压目录加入 `PATH` 后，可以直接使用下文的 `agent-notify` 命令；否则使用 `./agent-notify` 或 `.\agent-notify.exe`。

WSL 系统通知需要启用 Windows 互操作，并能够调用 `powershell.exe`。本版本不提供普通 Linux 桌面通知。发行二进制暂未签名，下载完整性可用随附的 `SHA256SUMS` 校验。

## 快速开始

只接收桌面通知：

```bash
agent-notify install --agent claude --channels system
agent-notify test system --agent claude
agent-notify doctor
```

把 `claude` 替换为 `codex`、`omo`、`zcode`、`grok`、`droid` 或 `antigravity`（`agy`）即可配置对应 Agent。使用企业微信时，在群内创建机器人，然后在向导的隐藏输入框粘贴 Webhook。自动化安装也可以预先注入 `AGENT_NOTIFY_WECOM_WEBHOOK`：

```bash
agent-notify install --agent claude --channels system,wechat-work
agent-notify test wechat-work --agent claude
```

环境变量在安装时读取并保存到本地配置，后续 hook 从配置读取。建议通过密钥管理工具或隐藏输入提供变量；直接在终端输入含密钥的赋值命令，仍可能被 shell 历史记录。

## Agent 接入

| Agent（`--agent`） | 默认用户级接入位置 | 支持事件 |
| --- | --- | --- |
| Claude Code（`claude`） | `~/.claude/settings.json` | 授权、输入、完成、失败、子代理完成、工具失败 |
| Codex（`codex`） | `~/.codex/hooks.json`，并在 `config.toml` 中启用 hooks | 授权、完成、运行中断、子代理完成 |
| OMO / Senpi（`omo`） | 若 `~/.omo/agent` 存在，写入其 `extensions/agent-notify.ts`；否则使用 `~/.senpi/agent/extensions/agent-notify.ts` | 授权、输入、完成、失败、运行中断、子代理完成 |
| ZCode（`zcode`） | `~/.zcode/cli/config.json`（`hooks.events` 且开启 `hooks.enabled`） | 授权、完成、工具失败 |
| Grok（`grok`） | `~/.grok/hooks/agent-notify.json` | 授权、输入、完成、失败、工具失败 |
| Factory Droid（`droid`） | `~/.factory/hooks.json` | 授权、输入、完成、运行中断、子代理完成 |
| Antigravity（`antigravity`，别名 `agy`） | `~/.gemini/config/hooks.json`（命名组 `agent-notify`） | 输入（`ask_question`）、完成、失败、运行中断 |

「运行中断」「子代理完成」与「工具失败」默认不订阅：升级与全新安装都不会自动开启，需在向导或 `--events` 中显式勾选。Hook 订阅是安装时的快照——升级二进制后需对相应 Agent 重跑 `install` 才会写入新事件订阅。

OMO 接入使用 Senpi 的 `agent_settled` 和 `herdr:blocked` 扩展接口，不安装旧版 OpenCode 插件。Codex 安装后请重启并运行 `/hooks` 审核、信任变更；OMO 运行 `/reload` 或重启以加载扩展；Factory Droid 支持热重载配置，无需重启；ZCode、Grok 与 Antigravity 请重启 CLI/应用或开启新会话使新配置生效。自定义目录、项目级安装和事件名称见[使用与排错](docs/usage.md)。

## 配合 magpie 使用

使用 [magpie](https://usemagpie.ai) 网关时，可以改用仓库里的 [magpie 插件](magpie-plugin/README.md) 发送通知：所有渠道（Windows 通知、企业微信、ntfy、Bark、Gotify、Server酱、Slack 和自定义 Webhook）只在插件里配置一次，WSL 与 Windows 两侧共用，通知里带用时、模型和来源。走网关的 Agent 不装 hook 也能收到「完成 / 失败」通知；「等待授权 / 等待输入」和不走网关的 Agent，在对应一侧运行 `agent-notify install --agent <id> --magpie`，把 hook 事件转发给插件。详见[使用与排错](docs/usage.md)。

## 日常使用

```bash
agent-notify config show                 # 自动隐藏所有渠道密钥与 Webhook
agent-notify disable --agent codex
agent-notify enable --agent codex
agent-notify freeze --for 30m            # 暂停所有远程渠道，系统通知继续
agent-notify unfreeze
agent-notify uninstall --agent claude    # 保留其他 hooks 和通知配置
agent-notify --help
```

配置位于 `~/.agent-notify/config.yaml`（Windows 为 `%USERPROFILE%\.agent-notify\config.yaml`），可用 `--config <路径>` 或 `AGENT_NOTIFY_CONFIG` 修改。同目录保存状态、日志和配置备份。

Agent hook 保存程序绝对路径。移动或更换安装目录后，重新运行 `install` 或向导。发送具有超时和去重保护；hook 错误写入日志后返回成功，避免通知失败中断 Agent。通知为单向提醒，不支持点击后返回或聚焦终端。

## 隐私

已启用的远程渠道（企业微信、ntfy、Bark、钉钉、Slack、自定义 Webhook，以及 magpie 插件中的 Gotify / Server酱）会收到通知事件、消息正文及可用的工作区信息，Agent 消息中可能包含代码或项目资料。本地配置及其备份包含各渠道密钥（Webhook URL、Token、Device Key、加签密钥与自定义认证头等），请妥善保管。分享配置或日志前请阅读 [SECURITY.md](https://github.com/flashzzw/agent-notify/blob/main/SECURITY.md)。

## 开发

需要 Go 1.25 或更新版本。Senpi 扩展契约测试需要 Node.js 22 或更新版本，未安装 Node 时该测试会跳过。`make package` 还需要 Python 3 和 Make。

```bash
make test
make vet
make build
make package VERSION=v0.1.0
```

程序输出到 `bin/`，压缩包和 `SHA256SUMS` 输出到 `dist/`。原生 Windows 可直接使用 `go test ./...`、`go vet ./...`、`go build -o bin/agent-notify.exe ./cmd/agent-notify` 和 `python scripts/package.py --version v0.1.0`。更多说明见 [CONTRIBUTING.md](https://github.com/flashzzw/agent-notify/blob/main/CONTRIBUTING.md)。

## 许可证与来源

使用 [MIT](LICENSE) 许可证，基于 [hellolib/agent-notify](https://github.com/hellolib/agent-notify) 改造，保留原作者版权和 Git 历史。本仓库维护面向 Windows/WSL 的独立版本及发布序列；上游 npm 包和 Release 与本仓库版本分开。
