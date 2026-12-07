package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestLegacyOpenCodeMigratesToOMOWithoutClickToFocus(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	old := "version: 2\nagent:\n  opencode:\n    enabled: true\n    install_scope: user\nnotify:\n  opencode:\n    events: [run_completed]\n    channels:\n      system:\n        enabled: true\n        click_to_focus: true\n      wechat_work:\n        enabled: true\n        webhook_url: https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=example\n"
	if err := os.WriteFile(path, []byte(old), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	agent, n, err := cfg.Target("omo")
	if err != nil {
		t.Fatal(err)
	}
	if !agent.Enabled || !n.Channels.System.Enabled || !strings.Contains(n.Channels.WechatWork.WebhookURL, "key=example") {
		t.Fatalf("migration lost settings: %#v %#v", agent, n)
	}
	if err := Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if strings.Contains(string(data), "click_to_focus") || strings.Contains(string(data), "focus_debug") {
		t.Fatal("removed feature persisted")
	}
	if !strings.Contains(string(data), "omo:") {
		t.Fatal("OMO identity not persisted")
	}
}

func TestSaveRestrictsExistingConfigurationAndBackupPermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix file modes do not represent Windows ACLs")
	}
	for _, existingBackup := range []bool{false, true} {
		t.Run(map[bool]string{false: "new backup", true: "existing backup"}[existingBackup], func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.yaml")
			backup := path + ".agent-notify.bak"
			original := []byte("legacy_token: test-credential\n")
			if err := os.WriteFile(path, original, 0644); err != nil {
				t.Fatal(err)
			}
			if existingBackup {
				if err := os.WriteFile(backup, original, 0644); err != nil {
					t.Fatal(err)
				}
			}
			if err := Save(path, Default()); err != nil {
				t.Fatal(err)
			}
			for _, file := range []string{path, backup} {
				info, err := os.Stat(file)
				if err != nil {
					t.Fatal(err)
				}
				if info.Mode().Perm() != 0600 {
					t.Errorf("%s permissions = %o, want 600", filepath.Base(file), info.Mode().Perm())
				}
			}
			data, err := os.ReadFile(backup)
			if err != nil || string(data) != string(original) {
				t.Fatal("original configuration backup was not preserved")
			}
		})
	}
}

func TestEmptyEventSelectionRemainsEmptyAfterSave(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	cfg := Default()
	_, n, _ := cfg.Target("codex")
	n.Events = []string{}
	n.Channels.System.Enabled = true
	if err := Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	_, n, _ = got.Target("codex")
	if len(n.Events) != 0 {
		t.Fatal("empty event selection silently re-enabled")
	}
}

func TestConfigRejectsInvalidTimeoutAndPreservesFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	cfg := Default()
	if err := Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(path)
	cfg.Behavior.SendTimeoutSeconds = -1
	if err := Save(path, cfg); err == nil {
		t.Fatal("negative timeout accepted")
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Fatal("invalid config overwrote file")
	}
}

// 升级守卫：白名单随版本扩展,默认选择集保持首期集合,
// 保证已有用户与新装用户升级后不会突然收到更多通知。
func TestEventsWhitelistGrowsButDefaultsDoNot(t *testing.T) {
	if !strings.Contains(strings.Join(Events("claude"), ","), "subagent_completed") {
		t.Fatalf("claude whitelist should include subagent_completed: %v", Events("claude"))
	}
	if strings.Contains(strings.Join(Events("claude"), ","), "run_interrupted") {
		t.Fatalf("claude has no interrupt hook; run_interrupted must stay off the whitelist")
	}
	if !strings.Contains(strings.Join(Events("codex"), ","), "run_interrupted") {
		t.Fatalf("codex whitelist should include run_interrupted: %v", Events("codex"))
	}
	cfg := Default()
	for _, id := range Agents {
		_, n, _ := cfg.Target(id)
		for _, event := range n.Events {
			if event == "subagent_completed" || event == "run_interrupted" {
				t.Fatalf("Default() enabled %s for %s; new events must be opt-in", event, id)
			}
		}
	}
}

func TestTemplateValidationRoundTripAndRejection(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	cfg := Default()
	cfg.Behavior.TitleTemplate = "{agentName} · {event}"
	cfg.Behavior.BodyTemplate = "[{session}] {message}"
	if err := Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Behavior.TitleTemplate != "{agentName} · {event}" || got.Behavior.BodyTemplate != "[{session}] {message}" {
		t.Fatalf("templates did not round-trip: %+v", got.Behavior)
	}

	before, _ := os.ReadFile(path)
	cfg.Behavior.TitleTemplate = "标题\n带换行"
	if err := Save(path, cfg); err == nil {
		t.Fatal("newline in title template accepted")
	}
	cfg.Behavior.TitleTemplate = strings.Repeat("长", 101)
	if err := Save(path, cfg); err == nil {
		t.Fatal("oversized title template accepted")
	}
	cfg.Behavior.TitleTemplate = "合法 {unknown_placeholder} 标题"
	cfg.Behavior.BodyTemplate = "正文\n多行 {message}"
	if err := Save(path, cfg); err != nil {
		t.Fatalf("unknown placeholders and body newlines should stay legal: %v", err)
	}
	// Re-baseline after the legal save, then confirm rejected saves never touch disk.
	before, _ = os.ReadFile(path)
	cfg.Behavior.BodyTemplate = strings.Repeat("长", 501)
	if err := Save(path, cfg); err == nil {
		t.Fatal("oversized body template accepted")
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Fatal("invalid config overwrote file")
	}
}

func TestMagpieForwardingDefaultsAndValidation(t *testing.T) {
	cfg := Default()
	if cfg.Magpie.Enabled || cfg.Magpie.Port != DefaultMagpiePort {
		t.Fatalf("defaults = %+v, want disabled on port %d", cfg.Magpie, DefaultMagpiePort)
	}
	// 旧配置没有 magpie 段，或只写了 enabled：端口继承默认值。
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("version: 3\nmagpie:\n  enabled: true\n  endpoint_file: /mnt/c/Users/u/.agent-notify/magpie-endpoint.json\n"), 0600); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !loaded.Magpie.Enabled || loaded.Magpie.Port != DefaultMagpiePort {
		t.Fatalf("loaded = %+v", loaded.Magpie)
	}
	redacted, err := loaded.Redacted()
	if err != nil || !strings.Contains(string(redacted), "magpie-endpoint.json") {
		t.Fatalf("endpoint_file should stay visible in diagnostics: %s err=%v", redacted, err)
	}
	for _, port := range []int{0, 65536} {
		bad := Default()
		bad.Magpie.Port = port
		if err := bad.Validate(); err == nil {
			t.Fatalf("port %d should be rejected", port)
		}
	}
}

func TestToolFailedIsOptInForClaudeOnly(t *testing.T) {
	if !slices.Contains(Events("claude"), "tool_failed") {
		t.Fatal("claude should offer tool_failed")
	}
	cfg := Default()
	_, claude, _ := cfg.Target("claude")
	if slices.Contains(claude.Events, "tool_failed") {
		t.Fatal("tool_failed must not be subscribed by default")
	}
	for _, id := range Agents {
		if slices.Contains(Events(id), "turn_started") {
			t.Fatalf("%s: turn_started is internal and must not be selectable", id)
		}
	}
	if slices.Contains(Events("codex"), "tool_failed") {
		t.Fatal("codex has no tool failure hook")
	}
}

func TestDynamicAgentYAMLWireCompatibilityAndUnknownRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	raw := `version: 3
agent:
  claude_code:
    enabled: true
    install_scope: user
  opencode:
    enabled: true
    install_scope: project
  omo:
    enabled: false
    install_scope: user
  future_agent:
    enabled: true
    custom_flag: 42
notify:
  claude_code:
    events: [run_completed]
  opencode:
    events: [run_failed]
  omo:
    events: [permission_required]
  future_agent:
    events: [run_completed]
`
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	// 显式 omo 优先于旧 opencode 键；opencode 不应进入 Extra
	omoTarget, omoNotify, _ := cfg.Target("omo")
	if omoTarget.Enabled || omoTarget.InstallScope != "user" {
		t.Fatalf("explicit omo should win over opencode: %+v", omoTarget)
	}
	if !slices.Equal(omoNotify.Events, []string{"permission_required"}) {
		t.Fatalf("explicit omo events = %v, want [permission_required]", omoNotify.Events)
	}
	if _, leaked := cfg.Agent.Extra["opencode"]; leaked {
		t.Fatal("legacy opencode key must not leak into Agent.Extra")
	}
	if _, kept := cfg.Agent.Extra["future_agent"]; !kept {
		t.Fatal("unknown agent key must be preserved in Agent.Extra")
	}

	if err := Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	out, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(out)
	// 验证目录序列化顺序与线格式键名（claude_code -> codex -> omo -> future_agent）
	idxClaude := strings.Index(text, "claude_code:")
	idxCodex := strings.Index(text, "codex:")
	idxOMO := strings.Index(text, "omo:")
	idxFuture := strings.Index(text, "future_agent:")
	if !(idxClaude >= 0 && idxClaude < idxCodex && idxCodex < idxOMO && idxOMO < idxFuture) {
		t.Fatalf("unexpected YAML key ordering:\n%s", text)
	}
	if strings.Contains(text, "opencode:") {
		t.Fatalf("migrated opencode key should not be written back:\n%s", text)
	}

	// AgentCatalog 返回防御性副本，外部修改不污染全局目录
	cat := AgentCatalog()
	cat[0].DisplayName = "MUTATED"
	cat[0].Events[0] = "MUTATED"
	if AgentName("claude") != "Claude Code" || Events("claude")[0] == "MUTATED" {
		t.Fatal("AgentCatalog must return defensive copies")
	}
}

func TestChannelCatalogSelectionEnvAndValidation(t *testing.T) {
	cat := ChannelCatalog()
	wantIDs := []string{"system", "wechat-work", "ntfy", "bark", "dingtalk", "slack", "webhook"}
	if len(cat) != len(wantIDs) {
		t.Fatalf("unexpected channel catalog size = %d, want %d: %+v", len(cat), len(wantIDs), cat)
	}
	for i, want := range wantIDs {
		if cat[i].ID != want {
			t.Fatalf("catalog[%d].ID = %q, want %q", i, cat[i].ID, want)
		}
	}
	cat[0].Label = "MUTATED"
	if got, _ := LookupChannel("system"); got.Label == "MUTATED" {
		t.Fatal("ChannelCatalog must return defensive copies")
	}

	if spec, ok := LookupChannel("  WECHAT-WORK "); !ok || spec.ID != "wechat-work" {
		t.Fatalf("LookupChannel case-insensitive failed: %+v ok=%v", spec, ok)
	}
	if _, ok := LookupChannel("unknown"); ok {
		t.Fatal("LookupChannel accepted unknown channel")
	}
	if got := ChannelListText(","); got != strings.Join(wantIDs, ",") {
		t.Fatalf("ChannelListText = %q, want %q", got, strings.Join(wantIDs, ","))
	}
	wantRemote := []string{"wechat-work", "ntfy", "bark", "dingtalk", "slack", "webhook"}
	if got := RemoteChannelIDs(); !slices.Equal(got, wantRemote) {
		t.Fatalf("RemoteChannelIDs = %v, want %v", got, wantRemote)
	}

	// ApplyChannelSelection 遇到非法渠道应保持原子性，不半修改既有配置。
	ch := ChannelsConfig{System: SystemChannelConfig{Enabled: true}}
	if err := ApplyChannelSelection(&ch, []string{"wechat-work", "bogus"}); err == nil {
		t.Fatal("ApplyChannelSelection accepted unknown channel")
	}
	if !ch.System.Enabled || ch.WechatWork.Enabled {
		t.Fatalf("failed ApplyChannelSelection mutated channels: %+v", ch)
	}
	if err := ApplyChannelSelection(&ch, []string{"wechat-work", "ntfy"}); err != nil {
		t.Fatalf("ApplyChannelSelection valid failed: %v", err)
	}
	if ch.System.Enabled || !ch.WechatWork.Enabled || !ch.Ntfy.Enabled || !HasEnabledChannel(ch) {
		t.Fatalf("unexpected channels after selection: %+v", ch)
	}
	if got := EnabledChannels(ch); !slices.Equal(got, []string{"wechat-work", "ntfy"}) {
		t.Fatalf("EnabledChannels = %v, want [wechat-work ntfy]", got)
	}

	// 未配置合法凭据时 ValidateChannels 应拒绝已启用的渠道。
	if err := ValidateChannels(ch); err == nil {
		t.Fatal("ValidateChannels accepted enabled channels with missing credentials")
	}
	ApplyChannelEnv(&ch, func(key string) string {
		switch key {
		case "AGENT_NOTIFY_WECOM_WEBHOOK":
			return "  https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=env-secret  "
		case "AGENT_NOTIFY_NTFY_TOPIC":
			return "agent_alerts_01"
		default:
			return ""
		}
	})
	if err := ValidateChannels(ch); err != nil {
		t.Fatalf("ValidateChannels failed after env injection: %v", err)
	}
	// 空环境变量不得覆盖已有凭据。
	ApplyChannelEnv(&ch, func(string) string { return "   " })
	if !strings.Contains(ch.WechatWork.WebhookURL, "key=env-secret") || ch.Ntfy.Topic != "agent_alerts_01" {
		t.Fatalf("blank env overwrote channel config: %+v", ch)
	}
	// 关闭渠道后，即使环境变量非空也不得覆写未启用渠道已存凭据，且空凭据可通过校验。
	ch.WechatWork.Enabled = false
	ch.WechatWork.WebhookURL = "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=saved-wecom"
	ApplyChannelEnv(&ch, func(key string) string {
		if key == "AGENT_NOTIFY_WECOM_WEBHOOK" {
			return "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=overwritten-by-env"
		}
		return ""
	})
	if ch.WechatWork.WebhookURL != "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=saved-wecom" {
		t.Fatalf("ApplyChannelEnv overwrote disabled channel credential: %q", ch.WechatWork.WebhookURL)
	}
	ch.WechatWork.WebhookURL = ""
	ch.Ntfy.Enabled = false
	ch.Ntfy.Topic = ""
	if HasEnabledChannel(ch) {
		t.Fatal("HasEnabledChannel should be false when all channels disabled")
	}
	if err := ValidateChannels(ch); err != nil {
		t.Fatalf("disabled channels should not fail validation: %v", err)
	}
}

func TestNewChannelsValidationEnvRoundTripAndRedaction(t *testing.T) {
	// 1. 合法与非法配置边界（错误消息严禁回显凭据或 URL）
	if err := ValidateNtfy(NtfyChannelConfig{Topic: "bad/topic?x=1"}); err == nil {
		t.Fatal("ntfy accepted invalid topic with slash/query")
	}
	if err := ValidateNtfy(NtfyChannelConfig{Topic: "ok_1", Server: "https://ntfy.example/path?token=leak"}); err == nil || strings.Contains(err.Error(), "leak") {
		t.Fatalf("ntfy server query validation = %v", err)
	}
	if err := ValidateNtfy(NtfyChannelConfig{Topic: "ok_1", Priority: "9"}); err == nil {
		t.Fatal("ntfy accepted priority=9")
	}
	if err := ValidateNtfy(NtfyChannelConfig{Topic: "ok_1", Server: "https://ntfy.example", Token: "tk_secret", Priority: "4"}); err != nil {
		t.Fatalf("valid ntfy rejected: %v", err)
	}

	if err := ValidateBark(BarkChannelConfig{DeviceKey: "https://api.day.app/my-secret-key"}); err == nil || strings.Contains(err.Error(), "my-secret-key") {
		t.Fatalf("bark URL-as-key validation = %v", err)
	}
	if err := ValidateBark(BarkChannelConfig{DeviceKey: "bk_123", Server: "https://bark.example?k=secret"}); err == nil || strings.Contains(err.Error(), "secret") {
		t.Fatalf("bark server query validation = %v", err)
	}
	if err := ValidateBark(BarkChannelConfig{DeviceKey: "bk_123", Server: "https://bark.example", Group: "dev", Sound: "bell"}); err != nil {
		t.Fatalf("valid bark rejected: %v", err)
	}

	if err := ValidateDingTalk(DingTalkChannelConfig{WebhookURL: "https://oapi.dingtalk.com/robot/send"}); err == nil {
		t.Fatal("dingtalk accepted URL without access_token")
	}
	if err := ValidateDingTalk(DingTalkChannelConfig{WebhookURL: "https://evil.example/robot/send?access_token=tok_leak"}); err == nil || strings.Contains(err.Error(), "tok_leak") {
		t.Fatalf("dingtalk host validation = %v", err)
	}
	if err := ValidateDingTalk(DingTalkChannelConfig{WebhookURL: "https://oapi.dingtalk.com/robot/send?access_token=abc", Secret: "SEC bad space"}); err == nil {
		t.Fatal("dingtalk accepted secret with spaces")
	}
	if err := ValidateDingTalk(DingTalkChannelConfig{WebhookURL: "https://oapi.dingtalk.com/robot/send?access_token=abc", Secret: "SEC123456"}); err != nil {
		t.Fatalf("valid dingtalk rejected: %v", err)
	}

	if err := ValidateSlack("https://hooks.slack.com/services/"); err == nil {
		t.Fatal("slack accepted empty services path")
	}
	if err := ValidateSlack("https://evil.example/services/T/B/secret"); err == nil || strings.Contains(err.Error(), "secret") {
		t.Fatalf("slack host validation = %v", err)
	}
	if err := ValidateSlack("https://hooks.slack.com/services/T000/B000/XXXX"); err != nil {
		t.Fatalf("valid slack rejected: %v", err)
	}

	if err := ValidateCustomWebhook(WebhookChannelConfig{URL: "ftp://example.com/hook"}); err == nil {
		t.Fatal("custom webhook accepted ftp")
	}
	if err := ValidateCustomWebhook(WebhookChannelConfig{URL: "https://hook.example/v1", HeaderName: "Content-Type", HeaderValue: "text/plain"}); err == nil {
		t.Fatal("custom webhook allowed overriding Content-Type")
	}
	if err := ValidateCustomWebhook(WebhookChannelConfig{URL: "https://hook.example/v1", HeaderName: "Host", HeaderValue: "evil"}); err == nil {
		t.Fatal("custom webhook allowed overriding Host")
	}
	if err := ValidateCustomWebhook(WebhookChannelConfig{URL: "https://hook.example/v1", HeaderName: "X-API-Key", HeaderValue: "hv_secret"}); err != nil {
		t.Fatalf("valid custom webhook rejected: %v", err)
	}

	// 2. 多环境变量注入 + 保存往返 + Redacted 全面脱敏
	env := map[string]string{
		"AGENT_NOTIFY_NTFY_TOPIC":           "alerts_prod",
		"AGENT_NOTIFY_NTFY_SERVER":          "https://ntfy.internal.example",
		"AGENT_NOTIFY_NTFY_TOKEN":           "ntfy_secret_token_999",
		"AGENT_NOTIFY_NTFY_PRIORITY":        "4",
		"AGENT_NOTIFY_BARK_KEY":             "bark_secret_key_888",
		"AGENT_NOTIFY_BARK_SERVER":          "https://bark.internal.example",
		"AGENT_NOTIFY_BARK_GROUP":           "AgentGroup",
		"AGENT_NOTIFY_BARK_SOUND":           "chime",
		"AGENT_NOTIFY_DINGTALK_WEBHOOK":     "https://oapi.dingtalk.com/robot/send?access_token=ding_tok_777",
		"AGENT_NOTIFY_DINGTALK_SECRET":      "SEC_ding_secret_666",
		"AGENT_NOTIFY_SLACK_WEBHOOK":        "https://hooks.slack.com/services/T1/B2/slack_secret_555",
		"AGENT_NOTIFY_WEBHOOK_URL":          "https://events.internal.example/notify?k=wh_url_444",
		"AGENT_NOTIFY_WEBHOOK_HEADER_NAME":  "X-Hook-Auth",
		"AGENT_NOTIFY_WEBHOOK_HEADER_VALUE": "Bearer wh_header_secret_333",
	}
	cfg := Default()
	_, claude, _ := cfg.Target("claude")
	if err := ApplyChannelSelection(&claude.Channels, []string{"ntfy", "bark", "dingtalk", "slack", "webhook"}); err != nil {
		t.Fatal(err)
	}
	ApplyChannelEnv(&claude.Channels, func(k string) string { return env[k] })

	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := Save(path, cfg); err != nil {
		t.Fatalf("Save with all new channels failed: %v", err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("Load round-trip failed: %v", err)
	}
	_, got, _ := loaded.Target("claude")
	if got.Channels.Ntfy.Token != "ntfy_secret_token_999" || got.Channels.Bark.DeviceKey != "bark_secret_key_888" ||
		got.Channels.DingTalk.Secret != "SEC_ding_secret_666" || got.Channels.Webhook.HeaderValue != "Bearer wh_header_secret_333" {
		t.Fatalf("round-trip lost channel fields: %+v", got.Channels)
	}

	redacted, err := loaded.Redacted()
	if err != nil {
		t.Fatal(err)
	}
	redactedStr := string(redacted)
	for _, secret := range []string{
		"ntfy_secret_token_999",
		"bark_secret_key_888",
		"ding_tok_777",
		"SEC_ding_secret_666",
		"slack_secret_555",
		"wh_url_444",
		"wh_header_secret_333",
	} {
		if strings.Contains(redactedStr, secret) {
			t.Fatalf("Redacted() leaked secret %q:\n%s", secret, redactedStr)
		}
	}
	for _, visible := range []string{"alerts_prod", "AgentGroup", "X-Hook-Auth"} {
		if !strings.Contains(redactedStr, visible) {
			t.Fatalf("Redacted() hid non-sensitive field %q:\n%s", visible, redactedStr)
		}
	}
}

func TestEventCatalogAndWireContractAlignment(t *testing.T) {
	// EventCatalog 返回防御性副本，外部修改不污染全局目录。
	cat := EventCatalog()
	if len(cat) == 0 {
		t.Fatal("EventCatalog is empty")
	}
	cat[0].DisplayName = "MUTATED"
	if EventDisplayName("permission_required") == "MUTATED" {
		t.Fatal("EventCatalog must return defensive copies")
	}

	// 每个 Agent 声明的 Events、DefaultEvents 以及 fallback 列表必须全部在目录内且可订阅。
	for _, spec := range AgentCatalog() {
		for _, ev := range spec.Events {
			evSpec, ok := LookupEvent(ev)
			if !ok || !evSpec.Subscribable {
				t.Errorf("agent %q declares invalid/non-subscribable event %q", spec.ID, ev)
			}
		}
		for _, ev := range spec.DefaultEvents {
			if !slices.Contains(spec.Events, ev) {
				t.Errorf("agent %q default event %q is missing from its whitelist %v", spec.ID, ev, spec.Events)
			}
		}
	}
	for _, ev := range defaultFallbackEvents {
		if evSpec, ok := LookupEvent(ev); !ok || !evSpec.Subscribable {
			t.Errorf("defaultFallbackEvents contains invalid event %q", ev)
		}
	}

	// 未知事件回退行为稳定。
	if got := EventDisplayName("custom_event"); got != "custom_event" {
		t.Fatalf("EventDisplayName(unknown) = %q, want passthrough", got)
	}
	if got := EventDefaultBody("custom_event"); got != "" {
		t.Fatalf("EventDefaultBody(unknown) = %q, want empty", got)
	}
	if got := EventEmoji("custom_event"); got != "🔔" {
		t.Fatalf("EventEmoji(unknown) = %q, want bell", got)
	}

	// 与跨端共享 v1 契约夹具严格对齐。
	raw, err := os.ReadFile(filepath.Join("..", "..", "contracts", "magpie-event-v1.json"))
	if err != nil {
		t.Fatalf("read shared v1 contract fixture: %v", err)
	}
	var contract struct {
		SubscribableEvents       []string `json:"subscribableEvents"`
		DefaultSelectedEvents    []string `json:"defaultSelectedEvents"`
		TimedEvents              []string `json:"timedEvents"`
		TurnEndEvents            []string `json:"turnEndEvents"`
		HookReportsFailureAgents []string `json:"hookReportsFailureAgents"`
	}
	if err := json.Unmarshal(raw, &contract); err != nil {
		t.Fatalf("parse shared v1 contract fixture: %v", err)
	}
	if !slices.Equal(SubscribableEvents(), contract.SubscribableEvents) {
		t.Fatalf("SubscribableEvents = %v, contract = %v", SubscribableEvents(), contract.SubscribableEvents)
	}
	if !slices.Equal(DefaultSelectedEvents(), contract.DefaultSelectedEvents) {
		t.Fatalf("DefaultSelectedEvents = %v, contract = %v", DefaultSelectedEvents(), contract.DefaultSelectedEvents)
	}
	var timed, turnEnd []string
	for _, spec := range EventCatalog() {
		if spec.Timed {
			timed = append(timed, spec.ID)
		}
		if spec.TurnEnd {
			turnEnd = append(turnEnd, spec.ID)
		}
	}
	if !slices.Equal(timed, contract.TimedEvents) {
		t.Fatalf("Timed events = %v, contract = %v", timed, contract.TimedEvents)
	}
	if !slices.Equal(turnEnd, contract.TurnEndEvents) {
		t.Fatalf("TurnEnd events = %v, contract = %v", turnEnd, contract.TurnEndEvents)
	}
	if got := AgentsReportingEvent("run_failed"); !slices.Equal(got, contract.HookReportsFailureAgents) {
		t.Fatalf("AgentsReportingEvent(run_failed) = %v, contract = %v", got, contract.HookReportsFailureAgents)
	}
}

func TestLoadIgnoresLegacyLocaleAndDropsOnSave(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	legacy := `version: 2
behavior:
  dedupe_seconds: 15
  send_timeout_seconds: 12
  locale: zh-CN
`
	if err := os.WriteFile(path, []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load() with legacy locale failed: %v", err)
	}
	if cfg.Behavior.DedupeSeconds != 15 || cfg.Behavior.SendTimeoutSeconds != 12 {
		t.Fatalf("unexpected behavior config: %+v", cfg.Behavior)
	}
	if err := Save(path, cfg); err != nil {
		t.Fatalf("Save() error: %v", err)
	}
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(saved), "locale:") {
		t.Fatalf("dead locale field should not be written back:\n%s", saved)
	}
}
