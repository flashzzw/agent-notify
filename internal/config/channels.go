package config

import (
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// ChannelFieldKind 描述渠道配置字段在向导与环境变量注入中的输入类型。
type ChannelFieldKind string

const (
	ChannelFieldText   ChannelFieldKind = "text"
	ChannelFieldSecret ChannelFieldKind = "secret"
	ChannelFieldSelect ChannelFieldKind = "select"
	ChannelFieldBool   ChannelFieldKind = "bool"
)

// ChannelFieldOption 描述 select 类型字段的一个可选枚举值。
type ChannelFieldOption struct {
	Label string
	Value string
}

// ChannelFieldSpec 声明式描述单个渠道字段，供环境变量注入与交互向导共用，
// 新增渠道或字段时只需维护 channelCatalog 一处。
type ChannelFieldSpec struct {
	Key        string
	Kind       ChannelFieldKind
	Optional   bool
	EnvVar     string
	Prompt     string
	KeepPrompt string // secret 字段已有值时的保留确认文案
	Options    []ChannelFieldOption
	Default    string
	Get        func(ChannelsConfig) string
	Set        func(*ChannelsConfig, string)
	GetBool    func(ChannelsConfig) bool
	SetBool    func(*ChannelsConfig, bool)
}

// ChannelSpec 是 Go 独立模式每个通知渠道的唯一静态元数据声明：
// 统一承载 CLI/Freeze 标识、YAML 键名、展示文案、远程冻结属性、字段定义与配置校验。
// Config.Validate、CLI 命令、freeze、菜单与 doctor 均自动派生。
type ChannelSpec struct {
	ID         string
	ConfigKey  string
	Label      string
	ShortLabel string
	MenuLabel  string
	Remote     bool
	Fields     []ChannelFieldSpec
	IsEnabled  func(ChannelsConfig) bool
	SetEnabled func(*ChannelsConfig, bool)
	Validate   func(ChannelsConfig) error
}

var (
	ntfyTopicPattern  = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	headerNamePattern = regexp.MustCompile(`^[A-Za-z0-9-]+$`)
	forbiddenHeaders  = []string{
		"host",
		"content-length",
		"content-type",
		"transfer-encoding",
		"connection",
	}

	ntfyPriorityOptions = []ChannelFieldOption{
		{Label: "按事件自动（默认）", Value: "auto"},
		{Label: "5 · 紧急 (max)", Value: "5"},
		{Label: "4 · 高 (high)", Value: "4"},
		{Label: "3 · 默认 (default)", Value: "3"},
		{Label: "2 · 低 (low)", Value: "2"},
		{Label: "1 · 最低 (min)", Value: "1"},
	}
)

// IsForbiddenWebhookHeader 报告给定的 HTTP 请求头名称是否属于禁止用户覆盖的保留头。
func IsForbiddenWebhookHeader(name string) bool {
	return slices.Contains(forbiddenHeaders, strings.ToLower(strings.TrimSpace(name)))
}

var channelCatalog = []ChannelSpec{
	{
		ID:         "system",
		ConfigKey:  "system",
		Label:      "Windows 通知",
		ShortLabel: "Windows",
		MenuLabel:  "Windows 通知（支持 WSL）",
		Remote:     false,
		Fields: []ChannelFieldSpec{
			{
				Key:      "urgent",
				Kind:     ChannelFieldBool,
				Optional: true,
				Prompt:   "为高优事件（等待授权/输入/运行失败）开启 Win11 紧急通知（Win10 自动降级）？",
				GetBool:  func(c ChannelsConfig) bool { return c.System.Urgent },
				SetBool:  func(c *ChannelsConfig, v bool) { c.System.Urgent = v },
			},
		},
		IsEnabled:  func(c ChannelsConfig) bool { return c.System.Enabled },
		SetEnabled: func(c *ChannelsConfig, enabled bool) { c.System.Enabled = enabled },
	},
	{
		ID:         "wechat-work",
		ConfigKey:  "wechat_work",
		Label:      "企业微信",
		ShortLabel: "企业微信",
		MenuLabel:  "企业微信机器人",
		Remote:     true,
		Fields: []ChannelFieldSpec{
			{
				Key:        "webhook_url",
				Kind:       ChannelFieldSecret,
				EnvVar:     "AGENT_NOTIFY_WECOM_WEBHOOK",
				KeepPrompt: "已有企业微信 Webhook，继续使用？",
				Prompt:     "企业微信机器人 Webhook（输入隐藏）",
				Get:        func(c ChannelsConfig) string { return c.WechatWork.WebhookURL },
				Set:        func(c *ChannelsConfig, v string) { c.WechatWork.WebhookURL = v },
			},
		},
		IsEnabled:  func(c ChannelsConfig) bool { return c.WechatWork.Enabled },
		SetEnabled: func(c *ChannelsConfig, enabled bool) { c.WechatWork.Enabled = enabled },
		Validate:   func(c ChannelsConfig) error { return ValidateWebhook(c.WechatWork.WebhookURL) },
	},
	{
		ID:         "ntfy",
		ConfigKey:  "ntfy",
		Label:      "ntfy",
		ShortLabel: "ntfy",
		MenuLabel:  "ntfy（ntfy.sh 或自建服务）",
		Remote:     true,
		Fields: []ChannelFieldSpec{
			{
				Key:    "topic",
				Kind:   ChannelFieldText,
				EnvVar: "AGENT_NOTIFY_NTFY_TOPIC",
				Prompt: "ntfy topic（仅字母/数字/_/-）",
				Get:    func(c ChannelsConfig) string { return c.Ntfy.Topic },
				Set:    func(c *ChannelsConfig, v string) { c.Ntfy.Topic = v },
			},
			{
				Key:      "server",
				Kind:     ChannelFieldText,
				Optional: true,
				EnvVar:   "AGENT_NOTIFY_NTFY_SERVER",
				Prompt:   "ntfy 服务地址（留空使用 https://ntfy.sh）",
				Get:      func(c ChannelsConfig) string { return c.Ntfy.Server },
				Set:      func(c *ChannelsConfig, v string) { c.Ntfy.Server = v },
			},
			{
				Key:        "token",
				Kind:       ChannelFieldSecret,
				Optional:   true,
				EnvVar:     "AGENT_NOTIFY_NTFY_TOKEN",
				KeepPrompt: "已有 ntfy Token，继续使用？",
				Prompt:     "ntfy Bearer Token（可选，输入隐藏，留空跳过）",
				Get:        func(c ChannelsConfig) string { return c.Ntfy.Token },
				Set:        func(c *ChannelsConfig, v string) { c.Ntfy.Token = v },
			},
			{
				Key:      "priority",
				Kind:     ChannelFieldSelect,
				Optional: true,
				EnvVar:   "AGENT_NOTIFY_NTFY_PRIORITY",
				Prompt:   "ntfy 推送优先级",
				Options:  ntfyPriorityOptions,
				Default:  "auto",
				Get:      func(c ChannelsConfig) string { return c.Ntfy.Priority },
				Set:      func(c *ChannelsConfig, v string) { c.Ntfy.Priority = v },
			},
		},
		IsEnabled:  func(c ChannelsConfig) bool { return c.Ntfy.Enabled },
		SetEnabled: func(c *ChannelsConfig, enabled bool) { c.Ntfy.Enabled = enabled },
		Validate:   func(c ChannelsConfig) error { return ValidateNtfy(c.Ntfy) },
	},
	{
		ID:         "bark",
		ConfigKey:  "bark",
		Label:      "Bark",
		ShortLabel: "Bark",
		MenuLabel:  "Bark（iOS 推送）",
		Remote:     true,
		Fields: []ChannelFieldSpec{
			{
				Key:        "device_key",
				Kind:       ChannelFieldSecret,
				EnvVar:     "AGENT_NOTIFY_BARK_KEY",
				KeepPrompt: "已有 Bark Device Key，继续使用？",
				Prompt:     "Bark Device Key（输入隐藏）",
				Get:        func(c ChannelsConfig) string { return c.Bark.DeviceKey },
				Set:        func(c *ChannelsConfig, v string) { c.Bark.DeviceKey = v },
			},
			{
				Key:      "server",
				Kind:     ChannelFieldText,
				Optional: true,
				EnvVar:   "AGENT_NOTIFY_BARK_SERVER",
				Prompt:   "Bark 服务地址（留空使用 https://api.day.app）",
				Get:      func(c ChannelsConfig) string { return c.Bark.Server },
				Set:      func(c *ChannelsConfig, v string) { c.Bark.Server = v },
			},
			{
				Key:      "group",
				Kind:     ChannelFieldText,
				Optional: true,
				EnvVar:   "AGENT_NOTIFY_BARK_GROUP",
				Prompt:   "Bark 通知分组（可选，留空跳过）",
				Get:      func(c ChannelsConfig) string { return c.Bark.Group },
				Set:      func(c *ChannelsConfig, v string) { c.Bark.Group = v },
			},
			{
				Key:      "sound",
				Kind:     ChannelFieldText,
				Optional: true,
				EnvVar:   "AGENT_NOTIFY_BARK_SOUND",
				Prompt:   "Bark 提示音名称（可选，如 bell，留空跳过）",
				Get:      func(c ChannelsConfig) string { return c.Bark.Sound },
				Set:      func(c *ChannelsConfig, v string) { c.Bark.Sound = v },
			},
		},
		IsEnabled:  func(c ChannelsConfig) bool { return c.Bark.Enabled },
		SetEnabled: func(c *ChannelsConfig, enabled bool) { c.Bark.Enabled = enabled },
		Validate:   func(c ChannelsConfig) error { return ValidateBark(c.Bark) },
	},
	{
		ID:         "dingtalk",
		ConfigKey:  "dingtalk",
		Label:      "钉钉",
		ShortLabel: "钉钉",
		MenuLabel:  "钉钉自定义机器人",
		Remote:     true,
		Fields: []ChannelFieldSpec{
			{
				Key:        "webhook_url",
				Kind:       ChannelFieldSecret,
				EnvVar:     "AGENT_NOTIFY_DINGTALK_WEBHOOK",
				KeepPrompt: "已有钉钉机器人 Webhook，继续使用？",
				Prompt:     "钉钉机器人 Webhook（输入隐藏）",
				Get:        func(c ChannelsConfig) string { return c.DingTalk.WebhookURL },
				Set:        func(c *ChannelsConfig, v string) { c.DingTalk.WebhookURL = v },
			},
			{
				Key:        "secret",
				Kind:       ChannelFieldSecret,
				Optional:   true,
				EnvVar:     "AGENT_NOTIFY_DINGTALK_SECRET",
				KeepPrompt: "已有钉钉加签密钥，继续使用？",
				Prompt:     "钉钉加签密钥 SEC…（可选，输入隐藏，留空跳过）",
				Get:        func(c ChannelsConfig) string { return c.DingTalk.Secret },
				Set:        func(c *ChannelsConfig, v string) { c.DingTalk.Secret = v },
			},
		},
		IsEnabled:  func(c ChannelsConfig) bool { return c.DingTalk.Enabled },
		SetEnabled: func(c *ChannelsConfig, enabled bool) { c.DingTalk.Enabled = enabled },
		Validate:   func(c ChannelsConfig) error { return ValidateDingTalk(c.DingTalk) },
	},
	{
		ID:         "slack",
		ConfigKey:  "slack",
		Label:      "Slack",
		ShortLabel: "Slack",
		MenuLabel:  "Slack Incoming Webhook",
		Remote:     true,
		Fields: []ChannelFieldSpec{
			{
				Key:        "webhook_url",
				Kind:       ChannelFieldSecret,
				EnvVar:     "AGENT_NOTIFY_SLACK_WEBHOOK",
				KeepPrompt: "已有 Slack Webhook，继续使用？",
				Prompt:     "Slack Incoming Webhook（输入隐藏）",
				Get:        func(c ChannelsConfig) string { return c.Slack.WebhookURL },
				Set:        func(c *ChannelsConfig, v string) { c.Slack.WebhookURL = v },
			},
		},
		IsEnabled:  func(c ChannelsConfig) bool { return c.Slack.Enabled },
		SetEnabled: func(c *ChannelsConfig, enabled bool) { c.Slack.Enabled = enabled },
		Validate:   func(c ChannelsConfig) error { return ValidateSlack(c.Slack.WebhookURL) },
	},
	{
		ID:         "webhook",
		ConfigKey:  "webhook",
		Label:      "自定义 Webhook",
		ShortLabel: "Webhook",
		MenuLabel:  "自定义 HTTP(S) Webhook",
		Remote:     true,
		Fields: []ChannelFieldSpec{
			{
				Key:        "url",
				Kind:       ChannelFieldSecret,
				EnvVar:     "AGENT_NOTIFY_WEBHOOK_URL",
				KeepPrompt: "已有自定义 Webhook URL，继续使用？",
				Prompt:     "自定义 HTTP(S) Webhook URL（输入隐藏）",
				Get:        func(c ChannelsConfig) string { return c.Webhook.URL },
				Set:        func(c *ChannelsConfig, v string) { c.Webhook.URL = v },
			},
			{
				Key:      "header_name",
				Kind:     ChannelFieldText,
				Optional: true,
				EnvVar:   "AGENT_NOTIFY_WEBHOOK_HEADER_NAME",
				Prompt:   "认证请求头名称（可选，留空默认 Authorization）",
				Get:      func(c ChannelsConfig) string { return c.Webhook.HeaderName },
				Set:      func(c *ChannelsConfig, v string) { c.Webhook.HeaderName = v },
			},
			{
				Key:        "header_value",
				Kind:       ChannelFieldSecret,
				Optional:   true,
				EnvVar:     "AGENT_NOTIFY_WEBHOOK_HEADER_VALUE",
				KeepPrompt: "已有自定义认证头值，继续使用？",
				Prompt:     "认证请求头值（可选，输入隐藏，留空跳过）",
				Get:        func(c ChannelsConfig) string { return c.Webhook.HeaderValue },
				Set:        func(c *ChannelsConfig, v string) { c.Webhook.HeaderValue = v },
			},
		},
		IsEnabled:  func(c ChannelsConfig) bool { return c.Webhook.Enabled },
		SetEnabled: func(c *ChannelsConfig, enabled bool) { c.Webhook.Enabled = enabled },
		Validate:   func(c ChannelsConfig) error { return ValidateCustomWebhook(c.Webhook) },
	},
}

func isLoopbackHost(host string) bool {
	return host == "127.0.0.1" || host == "localhost" || host == "::1"
}

func validateBaseHTTPURL(value string, allowQuery bool, errMsg string) error {
	u, err := url.Parse(strings.TrimSpace(value))
	if err != nil || u.Host == "" || u.User != nil || u.Fragment != "" {
		return fmt.Errorf("%s", errMsg)
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return fmt.Errorf("%s", errMsg)
	}
	if !allowQuery && u.RawQuery != "" {
		return fmt.Errorf("%s", errMsg)
	}
	return nil
}

// ValidateNtfy 校验 ntfy 渠道配置；错误消息绝不包含原始令牌或服务 URL。
func ValidateNtfy(cfg NtfyChannelConfig) error {
	topic := strings.TrimSpace(cfg.Topic)
	if !ntfyTopicPattern.MatchString(topic) {
		return fmt.Errorf("ntfy topic 无效：仅支持 1–64 位字母、数字、下划线或连字符")
	}
	if server := strings.TrimSpace(cfg.Server); server != "" {
		if err := validateBaseHTTPURL(server, false, "ntfy 服务地址必须为不含查询参数与用户信息的 http(s) URL"); err != nil {
			return err
		}
	}
	if strings.ContainsAny(cfg.Token, "\r\n") {
		return fmt.Errorf("ntfy token 不能包含换行符")
	}
	p := strings.ToLower(strings.TrimSpace(cfg.Priority))
	if p != "" && p != "auto" && p != "1" && p != "2" && p != "3" && p != "4" && p != "5" {
		return fmt.Errorf("ntfy priority 必须为 auto 或 1–5")
	}
	return nil
}

// ValidateBark 校验 Bark 渠道配置；拒绝把整条 URL 或带斜杠/空白的字符串误填为 Device Key。
func ValidateBark(cfg BarkChannelConfig) error {
	key := strings.TrimSpace(cfg.DeviceKey)
	if key == "" || strings.ContainsAny(key, " \t\r\n/?#") || strings.Contains(key, "://") {
		return fmt.Errorf("Bark Device Key 无效：请仅填写设备 Key，不要粘贴完整推送 URL")
	}
	if server := strings.TrimSpace(cfg.Server); server != "" {
		if err := validateBaseHTTPURL(server, false, "Bark 服务地址必须为不含查询参数与用户信息的 http(s) URL"); err != nil {
			return err
		}
	}
	if strings.ContainsAny(cfg.Group, "\r\n") || strings.ContainsAny(cfg.Sound, "\r\n") {
		return fmt.Errorf("Bark group 或 sound 不能包含换行符")
	}
	return nil
}

// ValidateDingTalk 校验钉钉自定义机器人 Webhook 与可选加签密钥（HTTP 仅限本机回环测试）。
func ValidateDingTalk(cfg DingTalkChannelConfig) error {
	u, err := url.Parse(strings.TrimSpace(cfg.WebhookURL))
	if err != nil || u.Host == "" || u.User != nil || u.Fragment != "" {
		return fmt.Errorf("钉钉 Webhook URL 无效")
	}
	validURL := (u.Scheme == "https" && u.Hostname() == "oapi.dingtalk.com" && u.Path == "/robot/send" && u.Query().Get("access_token") != "") ||
		(u.Scheme == "http" && isLoopbackHost(u.Hostname()))
	if !validURL {
		return fmt.Errorf("请填写钉钉自定义机器人 HTTPS Webhook（oapi.dingtalk.com/robot/send?access_token=…）")
	}
	if strings.ContainsAny(cfg.Secret, " \t\r\n") {
		return fmt.Errorf("钉钉加签密钥不能包含空白字符或换行符")
	}
	return nil
}

// ValidateSlack 校验 Slack Incoming Webhook URL（HTTP 仅限本机回环测试）。
func ValidateSlack(value string) error {
	u, err := url.Parse(strings.TrimSpace(value))
	if err != nil || u.Host == "" || u.User != nil || u.Fragment != "" {
		return fmt.Errorf("Slack Webhook URL 无效")
	}
	if u.Scheme == "https" && u.Hostname() == "hooks.slack.com" && strings.HasPrefix(u.Path, "/services/") && len(u.Path) > len("/services/") {
		return nil
	}
	if u.Scheme == "http" && isLoopbackHost(u.Hostname()) {
		return nil
	}
	return fmt.Errorf("请填写 Slack Incoming Webhook（https://hooks.slack.com/services/…）")
}

// ValidateCustomWebhook 校验自定义 HTTP(S) Webhook URL 与可选认证请求头。
func ValidateCustomWebhook(cfg WebhookChannelConfig) error {
	if err := validateBaseHTTPURL(cfg.URL, true, "请填写合法的 http(s) Webhook URL（不含用户信息与片段）"); err != nil {
		return err
	}
	name := strings.TrimSpace(cfg.HeaderName)
	if name != "" {
		if !headerNamePattern.MatchString(name) {
			return fmt.Errorf("自定义请求头名称无效：仅支持字母、数字与连字符")
		}
		if IsForbiddenWebhookHeader(name) {
			return fmt.Errorf("不允许覆盖保留 HTTP 请求头")
		}
	}
	if strings.ContainsAny(cfg.HeaderValue, "\r\n") {
		return fmt.Errorf("自定义请求头值不能包含换行符")
	}
	return nil
}

// ChannelCatalog 返回全部已注册渠道的只读副本（顺序固定）。
func ChannelCatalog() []ChannelSpec {
	out := make([]ChannelSpec, len(channelCatalog))
	copy(out, channelCatalog)
	return out
}

// LookupChannel 按规范渠道 ID（大小写不敏感）查找静态声明。
func LookupChannel(id string) (ChannelSpec, bool) {
	key := strings.ToLower(strings.TrimSpace(id))
	for _, spec := range channelCatalog {
		if spec.ID == key {
			return spec, true
		}
	}
	return ChannelSpec{}, false
}

// ChannelListText 按目录顺序拼接渠道 ID，供帮助信息与错误提示复用。
func ChannelListText(sep string) string {
	ids := make([]string, 0, len(channelCatalog))
	for _, spec := range channelCatalog {
		ids = append(ids, spec.ID)
	}
	return strings.Join(ids, sep)
}

// RemoteChannelIDs 返回全部支持临时冻结的远程推送渠道 ID（排除本地桌面通知）。
func RemoteChannelIDs() []string {
	var out []string
	for _, spec := range channelCatalog {
		if spec.Remote {
			out = append(out, spec.ID)
		}
	}
	return out
}

// EnabledChannels 按目录顺序返回当前已启用的渠道 ID 列表。
func EnabledChannels(c ChannelsConfig) []string {
	var out []string
	for _, spec := range channelCatalog {
		if spec.IsEnabled != nil && spec.IsEnabled(c) {
			out = append(out, spec.ID)
		}
	}
	return out
}

// HasEnabledChannel 报告是否至少启用了一个通知渠道。
func HasEnabledChannel(c ChannelsConfig) bool {
	return len(EnabledChannels(c)) > 0
}

// ApplyChannelSelection 校验并应用用户选中的渠道集合（全部合法后才写回，避免半修改状态）。
func ApplyChannelSelection(c *ChannelsConfig, ids []string) error {
	resolved := make([]ChannelSpec, 0, len(ids))
	for _, raw := range ids {
		spec, ok := LookupChannel(raw)
		if !ok {
			return fmt.Errorf("unsupported channel %q (%s)", raw, ChannelListText(", "))
		}
		resolved = append(resolved, spec)
	}
	for _, spec := range channelCatalog {
		if spec.SetEnabled != nil {
			spec.SetEnabled(c, false)
		}
	}
	for _, spec := range resolved {
		if spec.SetEnabled != nil {
			spec.SetEnabled(c, true)
		}
	}
	return nil
}

// ApplyChannelEnv 仅向当前已启用的渠道注入非空环境变量，避免静默覆写未启用渠道的已存凭据。
func ApplyChannelEnv(c *ChannelsConfig, getenv func(string) string) {
	if getenv == nil {
		return
	}
	for _, spec := range channelCatalog {
		if spec.IsEnabled == nil || !spec.IsEnabled(*c) {
			continue
		}
		for _, field := range spec.Fields {
			if field.EnvVar == "" || field.Set == nil {
				continue
			}
			if value := strings.TrimSpace(getenv(field.EnvVar)); value != "" {
				field.Set(c, value)
			}
		}
	}
}

// ValidateChannels 校验所有已启用渠道的配置完整性。
func ValidateChannels(c ChannelsConfig) error {
	for _, spec := range channelCatalog {
		if spec.IsEnabled != nil && spec.IsEnabled(c) && spec.Validate != nil {
			if err := spec.Validate(c); err != nil {
				return err
			}
		}
	}
	return nil
}
