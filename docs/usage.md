# 使用与排错 / Usage and troubleshooting

命令前加 `agent-notify`；程序未加入 `PATH` 时，Windows 使用 `.\agent-notify.exe`，WSL 使用 `./agent-notify`。Run commands with the executable prefix appropriate to your shell.

## 安装位置与事件 / Scope and events

默认安装到当前用户。只对当前项目生效时，在项目根目录执行：

```bash
agent-notify install --agent claude --scope project --channels system
agent-notify install --agent codex --scope project --channels system
agent-notify install --agent omo --scope project --channels system
agent-notify install --agent zcode --scope project --channels system
agent-notify install --agent grok --scope project --channels system
agent-notify install --agent droid --scope project --channels system
agent-notify install --agent antigravity --scope project --channels system
```

Project scope writes `.claude/settings.json`, `.codex/hooks.json` (and `config.toml`), `.senpi/extensions/agent-notify.ts`, `.zcode/cli/config.json`, `.grok/hooks/agent-notify.json`, `.factory/hooks.json`, or `.agents/hooks.json` under the current directory. These contain local executable/config paths; keep the generated entries out of shared configuration. Agent-side loading and trust rules still apply.

可用事件 / Event names:

| Event | 含义 | Agent | 默认订阅 / Default |
| --- | --- | --- | --- |
| `permission_required` | 等待授权 / Approval needed | Claude, Codex, OMO, ZCode, Grok, Droid | 是 / Yes |
| `input_required` | 等待输入 / Input needed | Claude, OMO, Grok, Droid, Antigravity | 是 / Yes |
| `run_completed` | 任务完成 / Completed | Claude, Codex, OMO, ZCode, Grok, Droid, Antigravity | 是 / Yes |
| `run_failed` | 运行失败 / Failed | Claude, OMO, Grok, Antigravity | 是 / Yes |
| `tool_failed` | 工具失败 / A tool call failed | Claude, ZCode, Grok | 否 / No |
| `run_interrupted` | 运行中断 / Interrupted by the user | Codex, OMO, Droid, Antigravity | 否 / No |
| `subagent_completed` | 子代理完成 / Subagent finished | Claude, Codex, OMO, Droid | 否 / No |

`tool_failed`、`run_interrupted` 与 `subagent_completed` 均为显式 opt-in 事件，默认不订阅：升级或全新安装都不会自动开启，需要显式勾选或通过 `--events` 指定。`run_interrupted` 在 Codex 来自 `Interrupt` hook、在 OMO 来自主会话 `aborted`、在 Droid 来自新版 `Notification`（`idle_prompt`）、在 Antigravity 来自 `Stop`（`terminationReason: USER_CANCELED`）；`subagent_completed` 来自 Claude Code / Codex / Droid 的 `SubagentStop` hook 与 OMO 的 worker 会话完成；`tool_failed` 来自 Claude Code / ZCode / Grok 的 `PostToolUseFailure`。Antigravity 的 `PreToolUse`（`ask_question`）和 `Stop` hook 在处理后会自动向 stdout 返回放行 JSON（`{"decision":"allow"}` / `{}`），不会阻断执行。

```bash
agent-notify install --agent claude --channels system --events permission_required,run_completed,subagent_completed
```

`--channels` 和 `--events` 会替换对应 Agent 当前的选择；省略时沿用现有配置。Defaults for a new configuration subscribe to all events supported by that agent; channels must be selected explicitly.

企业微信使用 `msgtype: text` 纯文本消息，微信端可直接显示。示例：

```text
✅ Codex · 运行完成
消息内容：
任务已完成，请查看结果
时间：2026-11-10 14:30:00
项目：agent-notify
工作目录：/home/user/agent-notify
会话：example-session
```

缺失的项目、工作目录或会话字段会省略；消息总长度限制为 2048 UTF-8 字节，超长正文保留开头并以 `…` 结束。WeCom uses plain text, omits unavailable metadata, and truncates long content without splitting a Unicode character.

Windows 通知来源分别为 `Codex Notify`、`Claude Notify`、`OMO Notify`、`ZCode Notify`、`Grok Notify`、`Droid Notify`、`Antigravity Notify`，顶部来源名称旁显示对应小图标，底部 attribution 行显示项目名（工作目录末段）。正文只有文字：只包含事件消息本身，不放图片，也不再附带工作目录与时间行——Windows 通知自带时间显示。OMO 图标由 `assets/omo-icon-light.svg` 转为 PNG 后内置。各自使用独立的通知身份，可在 Windows「设置 → 系统 → 通知」中分别控制。图标内置于程序，首次使用时写入 `%LOCALAPPDATA%\AgentNotify\icons`；WSL 也写入此 Windows 本地目录，无需保留旧版工具或单独安装图片。

## 通过 magpie 插件发送 / Sending through the magpie plugin

使用 [magpie](https://usemagpie.ai) 时，可以把渠道配置集中到 `magpie-plugin/` 插件里：WSL 与 Windows 两侧共用一份，所有远程渠道凭据只需填一次。安装和选项见 [magpie-plugin/README.md](../magpie-plugin/README.md)。

插件装好后，在需要「等待授权 / 等待输入」通知、或 Agent 不走 magpie 网关的每一侧运行：

```bash
agent-notify install --agent claude --magpie
agent-notify install --agent codex --magpie
agent-notify install --agent omo --magpie
# 也支持 zcode / grok / droid / antigravity（别名 agy）
agent-notify test magpie
agent-notify doctor
```

`--magpie` 开启转发模式：hook 事件交给插件发送，这一侧不需要 `--channels`，事件过滤、文案、去重都由插件决定。它还会为支持回合开始 hook 的 Agent 多订阅一个「回合开始」事件（Claude / Codex / ZCode / Droid 的 `UserPromptSubmit`、OMO 的 `agent_start`）用于计算用时，提问内容不会被转发。重装时省略 `--magpie` 沿用原设置；`--magpie=false` 关闭并摘掉回合开始 hook。

WSL 里的 `install --magpie` 会把 `magpie.endpoint_file` 指向 Windows 用户目录下的 `.agent-notify/magpie-endpoint.json`（magpie 通常运行在 Windows 上）；定位不到时按提示在配置里手工填写。插件不可达时，本机 `events` 里订阅的事件降级为本机 Windows 通知，原因写入日志。

magpie 在 Windows、Agent 在 WSL 时，Agent Notify 通过 Windows 互操作访问 Windows 侧的 `127.0.0.1`，支持默认 NAT 和 mirrored 网络。它会先核对监听进程与端点文件记录的 PID。曾手工启用 `agent-notify-magpie-relay.socket` 的用户可在 WSL 用 `systemctl --user disable --now agent-notify-magpie-relay.socket` 停用旧转发器，释放插件的端口。通知没来时先运行 `agent-notify doctor`，再查 magpie 所在系统的 `~/.agent-notify/magpie-plugin.log`，含义见[插件 README 的排错一节](../magpie-plugin/README.md#排错)。同一侧不要把 `--channels` 的独立模式和转发模式混着用，否则同一个回合会各发一条。

With the magpie plugin installed, `install --magpie` forwards hook events to it. The plugin configures channels, filtering and wording. If the plugin cannot be reached, subscribed events fall back to a local Windows toast. A WSL agent reaches magpie on Windows through Windows interop in both NAT and mirrored network modes. The client checks that the endpoint's recorded PID owns the Windows loopback listener before connecting. If you previously installed `agent-notify-magpie-relay.socket` manually, disable it in WSL with `systemctl --user disable --now agent-notify-magpie-relay.socket` to free the port. The plugin's log (`~/.agent-notify/magpie-plugin.log` on the magpie side) records why an event was not sent.

## 通知模板 / Notification templates

`behavior.title_template` 与 `behavior.body_template`（配置文件或「通知超时与去重」向导）可自定义通知标题与正文；留空使用各事件的默认文案。占位符 / Placeholders:

| Placeholder | 展开为 / Expands to |
| --- | --- |
| `{agentName}` | Agent 显示名（如 Claude Code）/ Agent display name |
| `{event}` | 事件显示名（如 运行完成）/ Event display name |
| `{project}` | 项目名（工作目录末段）/ Last workspace segment |
| `{workspace}` | 完整工作目录 / Full workspace path |
| `{session}` | 会话 ID 前 8 位 / First 8 characters of the session ID |
| `{message}` | 事件默认正文 / Default event body |
| `{time}` | 发送时刻 HH:MM:SS / Send time |

未知占位符原样保留。标题模板最长 100 字符且不允许换行，正文模板最长 500 字符。模板对所有独立模式渠道生效；`send` / `test` 显式命令不经过模板。

```yaml
behavior:
  title_template: "{agentName} · {event}"
  body_template: "[{session}] {message}"
```

## 自定义目录 / Custom paths

| Setting | Meaning |
| --- | --- |
| `--config <file>` | Agent Notify 配置文件，优先于环境变量 / Overrides the config environment variable |
| `AGENT_NOTIFY_CONFIG` | Agent Notify 配置文件 / Config path |
| `CLAUDE_CONFIG_DIR` | Claude 用户配置目录 / User settings directory |
| `CODEX_HOME` | Codex 用户配置目录 / User settings directory |
| `OMO_CODING_AGENT_DIR` | OMO agent 目录 / Agent directory |
| `SENPI_CODING_AGENT_DIR`, `SENPI_HOME` | OMO 目录未设置时依次使用 / Fallback agent directories |
| `ZCODE_CONFIG_DIR` | ZCode 用户配置目录（默认 `~/.zcode/cli`）/ ZCode config directory |
| `GROK_CONFIG_DIR` | Grok 用户配置目录（默认 `~/.grok`）/ Grok config directory |
| `FACTORY_HOME` | Factory Droid 用户配置目录（默认 `~/.factory`）/ Factory Droid home |
| `ANTIGRAVITY_CONFIG_DIR` | Antigravity 用户配置目录（默认 `~/.gemini/config`）/ Antigravity config directory |
| `AGENT_NOTIFY_WECOM_WEBHOOK` | 企业微信 Webhook，向导或 install 时读取并保存 / WeCom webhook saved during setup |
| `AGENT_NOTIFY_NTFY_TOPIC`, `AGENT_NOTIFY_NTFY_SERVER`, `AGENT_NOTIFY_NTFY_TOKEN`, `AGENT_NOTIFY_NTFY_PRIORITY` | ntfy 渠道参数（`server` 默认 `https://ntfy.sh`，`priority` 默认 `auto`） |
| `AGENT_NOTIFY_BARK_KEY`, `AGENT_NOTIFY_BARK_SERVER`, `AGENT_NOTIFY_BARK_GROUP`, `AGENT_NOTIFY_BARK_SOUND` | Bark 渠道参数（`server` 默认 `https://api.day.app`，`device_key` 走请求体） |
| `AGENT_NOTIFY_DINGTALK_WEBHOOK`, `AGENT_NOTIFY_DINGTALK_SECRET` | 钉钉机器人 Webhook 与可选 HMAC-SHA256 加签密钥 |
| `AGENT_NOTIFY_SLACK_WEBHOOK` | Slack Incoming Webhook（`https://hooks.slack.com/services/…`） |
| `AGENT_NOTIFY_WEBHOOK_URL`, `AGENT_NOTIFY_WEBHOOK_HEADER_NAME`, `AGENT_NOTIFY_WEBHOOK_HEADER_VALUE` | 自定义 HTTP(S) Webhook（POST v1 结构化事件 JSON，工作区字段为 `cwd` 与 magpie 插件一致，默认认证头 `Authorization`） |

独立模式支持的 `--channels` ID：`system`、`wechat-work`、`ntfy`、`bark`、`dingtalk`、`slack`、`webhook`。运行 `agent-notify freeze --for 30m` 会统一暂停所有远程渠道，本机 `system` 通知继续。启用 `--system-urgent` 可为 Windows 11 高优事件（等待授权/等待输入/运行失败）开启 `scenario="urgent"`，Windows 10 上会自动降级。

`install --settings <file>` overrides the integration destination; `--binary <file>` sets the permanent notifier executable. Hooks retain the absolute config and binary paths used at install time.

## 升级与卸载 / Updating and uninstalling

将新程序解压到原位置，重新运行 `install` 更新接入，随后按 Agent 的要求重新加载 hooks 或扩展。配置保存前会备份现有文件。升级自原仓库时，先备份配置，旧渠道不会在本版本发送通知；旧版 OpenCode 插件需在原工具中卸载，再安装 Senpi/OMO 扩展。

Hook 订阅是安装时的快照：升级二进制不会自动补新事件订阅。v0.2 为 Claude Code 新增 `StopFailure` / `SubagentStop`、为 Codex 新增 `Interrupt` / `SubagentStop` 订阅，升级后需对相应 Agent 重跑 `install`（增量安装，保留用户自己的 hooks），再在配置中勾选 `run_interrupted` / `subagent_completed`。OMO 扩展重跑 `install` 即整体重渲染。

Extract updates into the existing installation directory, rerun setup and reload the agent. Hook subscriptions are a snapshot taken at install time: upgrading the binary alone does not subscribe new events — rerun `install` per agent (incremental; user hooks are preserved) and opt in to the new events in your configuration. Back up existing settings when migrating from upstream. Legacy channels are inactive in this edition. Remove an older OpenCode plugin using the tool that installed it before installing the Senpi extension.

```bash
agent-notify uninstall --agent all
```

卸载只移除 Agent Notify 管理的接入并关闭通知，保留其他 hooks、本地通知配置、备份、日志、ZCode `hooks.enabled` 开关及 Codex 通用 hooks 开关（Grok / Droid / Antigravity 若卸载后配置文件无其它用户键则自动移除空文件）。Windows Toast 首次发送时创建的当前用户 `AgentNotify.Desktop` 及其各 Agent 身份注册项（`.Codex`、`.Claude`、`.OMO`、`.ZCode`、`.Grok`、`.Droid`、`.Antigravity`）及 `%LOCALAPPDATA%\AgentNotify\icons` 缓存也保留。确认不再使用后，可自行删除程序目录及私有配置目录。

Uninstall preserves unrelated hooks, local configuration/backups/logs, the shared Codex hooks feature flag and ZCode `hooks.enabled` flag (dedicated empty hook files for Grok/Droid/Antigravity are removed automatically), the per-user Windows `AgentNotify.Desktop` registrations (including `.Codex`, `.Claude`, `.OMO`, `.ZCode`, `.Grok`, `.Droid`, and `.Antigravity` identities), and cached icons created when sending a toast.

## 排错 / Troubleshooting

1. Run `agent-notify doctor`. It checks configuration, installed entries, executable paths and PowerShell availability without sending messages. 它检查接入文件，不代表 Agent 已实际加载。
2. Run `agent-notify test system --agent <id>` or `agent-notify test <channel> --agent <id>` (e.g. `wechat-work`, `ntfy`, `bark`, `dingtalk`, `slack`, `webhook`) to verify the selected channel. These are explicit sends and bypass enable flags, event filters, freeze and deduplication.
3. If the channel works but agent events do not, reload the integration. For Codex, restart and review `/hooks`; for OMO, `/reload` or restart. Check the configured agent and subscribed events.
4. If Windows notifications do not appear, check Windows notification settings, Do Not Disturb / Focus Assist and PowerShell availability. WSL must be able to run `powershell.exe`; a successful submission cannot prove a visible toast appeared.
5. If a remote channel fails, check its webhook/token/key, network access, provider rate limits and policies. 更新凭据后需要重新运行安装或向导。
6. Read `agent-notify.log` beside the selected config. Review and redact private content before sharing. `agent-notify config show` hides channel secrets and webhook values; raw config and `.bak` files contain secrets.

## 校验下载 / Verify downloads

WSL: place the four archives and `SHA256SUMS` in one directory and run `sha256sum --check SHA256SUMS`; if you downloaded only one archive, compare its `sha256sum <archive>` output with the matching line.

Windows PowerShell: run `Get-FileHash .\agent-notify-<version>-windows-amd64.zip -Algorithm SHA256` and compare with the same filename in `SHA256SUMS`.
