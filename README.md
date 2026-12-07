<p align="center">
  <img src="docs/assets/logo.svg" width="84" alt="Agent Notify">
</p>

<h1 align="center">Agent Notify</h1>

<p align="center">
  <strong>Know the moment your coding agent needs you.</strong><br>
  One-way Windows, WSL, and multi-channel notifications for 7 coding agents — standalone or via the magpie gateway plugin.
</p>

<p align="center">
  <a href="README.zh-CN.md">简体中文</a> ·
  <a href="docs/usage.md">Usage &amp; Troubleshooting</a> ·
  <a href="magpie-plugin/README.md">magpie Plugin</a> ·
  <a href="https://github.com/flashzzw/agent-notify/releases/latest">Downloads</a> ·
  <a href="https://github.com/flashzzw/agent-notify/issues">Issues</a>
</p>

<p align="center">
  <a href="https://github.com/flashzzw/agent-notify/actions/workflows/test.yml"><img src="https://github.com/flashzzw/agent-notify/actions/workflows/test.yml/badge.svg" alt="Test"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-blue.svg" alt="License: MIT"></a>
</p>

---

## Highlights

- **7 coding agents out of the box** — Claude Code, Codex, Senpi-based Oh My OpenCode (OMO), ZCode, Grok, Factory Droid, and Antigravity (`agy`).
- **Windows 10/11 & WSL native desktop alerts** — Distinct per-agent toast identity and embedded icon (`Claude Notify`, `Codex Notify`, `OMO Notify`, `ZCode Notify`, `Grok Notify`, `Droid Notify`, `Antigravity Notify`), project attribution line, text-only body, tiered toast expiration, and opt-in Windows 11 urgent alerts.
- **Multi-channel delivery with isolation** — Fan out concurrently to Windows Toast, WeCom, ntfy, Bark, DingTalk, Slack, or a custom HTTP(S) webhook (plus Gotify and ServerChan in the magpie plugin), with isolated per-channel timeouts and deduplication.
- **Two deployment modes** — Run the single-binary Go CLI standalone, or centralize channels in the [magpie plugin](magpie-plugin/README.md) so WSL and Windows share one configuration.
- **Safe and non-blocking by design** — Hooks run non-interactively, fail fast, log errors, and never block your agent. Notifications are one-way reminders (no click-to-focus terminal hijacking), and `config show` / logs redact all channel secrets.

## Choose Your Setup

| Mode | Best for | How it works |
| --- | --- | --- |
| **Standalone CLI** | Direct use with any supported agent on Windows or WSL | Single `agent-notify` binary installs agent hooks and sends directly to your enabled channels per agent. |
| **magpie Plugin Hub** | Users running the [magpie](https://usemagpie.ai) gateway across Windows & WSL | Configure channels once in the plugin. Gateway-routed agents get completion/failure alerts with zero hooks (including duration, model, and origin); optionally add `agent-notify install --agent <id> --magpie` for approval/input prompts or non-gateway agents. |

> Avoid enabling both standalone channels (`--channels`) and the magpie plugin on the same side for the same agent, or each turn will notify twice.

## Quick Start

### Option A: Standalone CLI

#### 1. Download

Grab the archive matching where your agent runs from [Releases](https://github.com/flashzzw/agent-notify/releases/latest) (`amd64` for most Intel/AMD machines, `arm64` for ARM):

| Agent runtime | Release archive |
| --- | --- |
| Native Windows 10/11 | `agent-notify-<version>-windows-amd64.zip` or `windows-arm64.zip` |
| WSL | `agent-notify-<version>-linux-amd64.tar.gz` or `linux-arm64.tar.gz` |

Extract to a permanent directory (hooks store the absolute binary path) and optionally add it to `PATH`. No Go or Node.js runtime is required to run the notifier. Release binaries are unsigned; verify downloads with the accompanying `SHA256SUMS` (see [Verify downloads](docs/usage.md#校验下载--verify-downloads)).

> WSL desktop notifications require Windows interoperability with access to `powershell.exe`. Plain Linux has no desktop notification channel in this edition.

#### 2. Configure with the wizard or CLI

Run the interactive wizard (currently uses Chinese prompts) from the extracted directory:

```powershell
# Native Windows PowerShell
.\agent-notify.exe
```

```bash
# WSL
chmod +x agent-notify
./agent-notify
```

Or install directly via CLI (replace `claude` with `codex`, `omo`, `zcode`, `grok`, `droid`, or `antigravity` / `agy`):

```bash
# Windows desktop notifications
agent-notify install --agent claude --channels system
agent-notify test system --agent claude
agent-notify doctor
```

Enable multiple channels at once (credentials can be entered via hidden prompts in `init` or supplied through environment variables during `install` — see [docs/usage.md](docs/usage.md#自定义目录--custom-paths)):

```bash
# Example: desktop + WeCom (inject AGENT_NOTIFY_WECOM_WEBHOOK via your secret manager)
agent-notify install --agent claude --channels system,wechat-work
agent-notify test wechat-work --agent claude
```

Add `--system-urgent` to enable Windows 11 `scenario="urgent"` for high-priority events (`permission_required`, `input_required`, `run_failed`); Windows 10 falls back automatically.

### Option B: With the magpie Plugin

Requires magpie `0.1.3443` or newer. Install the plugin directly from GitHub:

```bash
magpie plugin add github:flashzzw/agent-notify
```

Open **Agent Notify** in the magpie sidebar to configure channels once for both Windows and WSL.

For approval/input prompts (`permission_required`, `input_required`) or agents that bypass the gateway, install forwarding hooks on each side where those agents run:

```bash
agent-notify install --agent claude --magpie
agent-notify test magpie
agent-notify doctor
```

WSL agents reach magpie running on Windows through Windows interop in both NAT and mirrored network modes. If the plugin is unreachable, locally subscribed events automatically fall back to Windows desktop notifications. See [magpie-plugin/README.md](magpie-plugin/README.md) for all plugin options and deduplication rules.

## Supported Agents

| Agent | `--agent` ID (aliases) | Default User Integration | Supported Events | Activation |
| --- | --- | --- | --- | --- |
| **Claude Code** | `claude` (`claude_code`) | `~/.claude/settings.json` | permission, input, completed, failed, subagent\*, tool failed\* | Active automatically / next session |
| **Codex** | `codex` | `~/.codex/hooks.json` + `config.toml` | permission, completed, interrupted\*, subagent\* | Restart Codex & review `/hooks` |
| **Oh My OpenCode** | `omo` (`opencode`) | `~/.omo/agent/extensions/agent-notify.ts` (fallback `~/.senpi/agent/extensions/agent-notify.ts`) | permission, input, completed, failed, interrupted\*, subagent\* | Run `/reload` or restart OMO |
| **ZCode** | `zcode` | `~/.zcode/cli/config.json` (`hooks.events` + `hooks.enabled`) | permission, completed, tool failed\* | Restart ZCode if running |
| **Grok** | `grok` | `~/.grok/hooks/agent-notify.json` | permission, input, completed, failed, tool failed\* | Restart session |
| **Factory Droid** | `droid` | `~/.factory/hooks.json` | permission, input, completed, interrupted\*, subagent\* | Hot-reloads (check `/hooks`) |
| **Antigravity** | `antigravity` (`agy`) | `~/.gemini/config/hooks.json` (group `agent-notify`) | input (`ask_question`), completed, failed, interrupted\* | Next run (`/hooks` or `Customizations > Hooks`) |

- Events marked with `*` (`run_interrupted`, `subagent_completed`, `tool_failed`) are **opt-in** and remain off by default on both fresh installs and upgrades until explicitly selected via `init` or `--events`.
- **Hook snapshots**: Agent hook files are written at install time. After upgrading `agent-notify`, rerun `install` per agent to pick up newly supported hook subscriptions (user hooks are preserved).
- **Project scope & custom paths**: Pass `--scope project` or `--settings <path>` to target a specific project or custom config directory. Details in [docs/usage.md](docs/usage.md).
- **OMO note**: Targets the modern Senpi extension interface (`agent_settled`, `herdr:blocked`), not the legacy OpenCode plugin.
- **Antigravity note**: Emits compliant stdout JSON (`{"decision":"allow"}` / `{}`) on every execution path so hooks never interrupt tool calls.

## Notification Channels

| Channel | Standalone CLI (`--channels`) | magpie Plugin | Highlights |
| --- | --- | --- | --- |
| **Windows Toast** | `system` | `toast` | Native Windows 10/11 & WSL, per-agent icon & identity, tiered expiration, opt-in Win11 urgent mode |
| **WeCom (企业微信)** | `wechat-work` | `wecom` | Group robot plain text (`msgtype: text`), UTF-8 boundary-safe truncation within 2048 bytes |
| **ntfy** | `ntfy` | `ntfy` | `ntfy.sh` or self-hosted, JSON publish, optional Bearer token, auto or fixed priority (`1`–`5`) |
| **Bark** | `bark` | `bark` | iOS push via `api.day.app` or self-hosted `bark-server`; `device_key` sent in POST body (never in URL) |
| **DingTalk (钉钉)** | `dingtalk` | — | Custom group robot webhook with optional HMAC-SHA256 signing secret |
| **Slack** | `slack` | `slack` | Incoming Webhook (`hooks.slack.com/services/…`) plain text |
| **Gotify** | — | `gotify` | Self-hosted push server authenticated via `X-Gotify-Key` header |
| **ServerChan (Server酱)** | — | `serverchan` | Supports both ServerChan Turbo (`SCT…`) and ServerChan³ (`sctp…`) |
| **Custom Webhook** | `webhook` | `webhook` | POST structured v1 event JSON (`cwd`, `agent`, `event`, `title`, `body`, …); optional auth header (reserved headers protected) |

### Subscribable Events

| Event ID | Label | Default | Toast TTL | Win11 Urgent Eligible |
| --- | --- | --- | --- | --- |
| `permission_required` | 🔐 Approval needed | On | 30 min | Yes |
| `input_required` | ⌨️ Input needed | On | 30 min | Yes |
| `run_completed` | ✅ Run completed | On | 5 min | No |
| `run_failed` | ❌ Run failed | On | 15 min | Yes |
| `run_interrupted` | 🛑 Run interrupted | Off (opt-in) | 2 min | No |
| `subagent_completed` | 🤖 Subagent completed | Off (opt-in) | 3 min | No |
| `tool_failed` | ⚠️ Tool failed | Off (opt-in) | 10 min | No |

Titles and bodies in standalone mode can be customized with `behavior.title_template` and `behavior.body_template` (supporting `{agentName}`, `{event}`, `{project}`, `{workspace}`, `{session}`, `{message}`, `{time}`). See [Notification templates](docs/usage.md#通知模板--notification-templates).

## Daily Commands

```bash
agent-notify                                        # Open interactive menu
agent-notify doctor                                 # Check config, hooks, binary path & Windows Focus Assist (no messages sent)
agent-notify config show                            # Print config with all secrets & webhook URLs redacted
agent-notify config path                            # Show active config file path
agent-notify test <channel|magpie> --agent claude   # Send an explicit test notification
agent-notify send "Build finished" --channel system # Send an ad-hoc notification
agent-notify disable --agent codex                  # Pause notifications for one agent (keeps hooks)
agent-notify enable --agent codex                   # Re-enable notifications for one agent
agent-notify freeze --for 30m                       # Pause all remote channels; desktop alerts continue
agent-notify unfreeze                               # Resume remote channels immediately
agent-notify uninstall --agent claude               # Remove managed hooks only (use --agent all for all)
```

Configuration, deduplication state, freeze state, logs, and backups live in `~/.agent-notify/` (`%USERPROFILE%\.agent-notify\` on Windows). Override the config path with `--config <path>` or `AGENT_NOTIFY_CONFIG`.

## Privacy & Security

- **Outbound payload**: Enabled remote channels receive event type, message text, and available workspace/project metadata. Agent summaries may contain snippets of your code or repository names — disable `includeText` (magpie plugin) or limit remote channels if posting to shared chats.
- **Local secrets**: Local `config.yaml` and `.bak` files store channel credentials (webhook URLs, tokens, device keys, signing secrets, auth headers). Never commit or share them raw; `agent-notify config show` and runtime logs redact secrets automatically.
- **No silent tampering**: `doctor` performs read-only checks (including Windows Focus Assist / Do Not Disturb status) and never modifies system notification settings.
- Review [SECURITY.md](https://github.com/flashzzw/agent-notify/blob/main/SECURITY.md) before sharing diagnostic logs or reporting a security issue.

## Development

Prerequisites:

- **Go 1.25+** — core CLI and Go test suite
- **Bun** — `magpie-plugin` test suite (`bun test magpie-plugin`)
- **Node.js 22+** *(optional)* — runs the Senpi extension contract test (skipped when Node is absent)
- **Python 3 + Make** *(optional)* — cross-platform release packaging (`make package`)

```bash
make test                    # Run Go unit & integration tests
bun test magpie-plugin       # Run magpie plugin tests
make vet                     # Static analysis
make build                   # Output binary to bin/
make package VERSION=v0.1.0  # Build release archives & SHA256SUMS into dist/
```

On native Windows without Make:

```powershell
go test ./...
go vet ./...
bun test magpie-plugin
go build -o bin/agent-notify.exe ./cmd/agent-notify
python scripts/package.py --version v0.1.0
```

See [CONTRIBUTING.md](https://github.com/flashzzw/agent-notify/blob/main/CONTRIBUTING.md) and the architecture decision records in [docs/adr/](docs/adr/) for design rationale and contribution guidelines.

## License & Origin

Released under the [MIT License](LICENSE).

Originally derived from [hellolib/agent-notify](https://github.com/hellolib/agent-notify), preserving the original copyright and Git history. This repository maintains an independent Windows/WSL-focused edition and release series separate from upstream npm packages and releases.
