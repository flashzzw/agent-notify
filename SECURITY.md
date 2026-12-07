# Security and privacy

Agent Notify runs locally. The desktop channel invokes Windows PowerShell. Enabled remote channels — WeCom, ntfy, Bark, DingTalk, Slack, custom HTTP(S) webhooks, and (in the magpie plugin) Gotify and ServerChan — send event descriptions, message text and available workspace/project metadata to the configured endpoints. Agent-provided messages may include private project content.

Remote channel configurations contain credentials (webhook URLs, Bearer tokens, Bark device keys, DingTalk signing secrets, Gotify app tokens, ServerChan SendKeys, and custom authentication headers). Setup stores standalone credentials in the local YAML configuration (`~/.agent-notify/config.yaml`), and the magpie plugin stores its credentials in magpie's local plugin options; configuration backups can contain previous credentials. Treat the entire configuration directory as private. `config show` redacts sensitive channel keys (such as URLs, tokens, secrets, keys and auth header values), and channel error logs strip secrets and URLs, but that does not make raw files or all log content safe to publish. Review and redact any diagnostic material before sharing it.

Only grant access to notification channels appropriate for the information your agents process. If a credential or webhook is exposed, rotate or revoke it on the provider side and update your local configuration and backups.

## Reporting a vulnerability

Use GitHub's private **Report a vulnerability** option on this repository's Security page when available. Do not post working credentials, private configuration, or an exploitable vulnerability in a public issue. If private reporting is unavailable, open a minimal issue asking the maintainer for a private contact route without including sensitive details.

Security fixes target the latest release of this edition; older releases have no separate maintenance promise.
