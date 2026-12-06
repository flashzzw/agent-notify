package config

import (
	"fmt"
	"strings"
)

// ChannelSpec 是 Go 独立模式每个通知渠道的唯一静态元数据声明：
// 统一承载 CLI/Freeze 标识、YAML 键名、展示文案、远程冻结属性、环境变量注入与配置校验。
// 新增 0.3 独立渠道时在 ChannelsConfig 加一个强类型字段并在此追加一条记录即可，
// Config.Validate、CLI 命令、freeze、菜单与 doctor 均自动派生。
type ChannelSpec struct {
	ID         string
	ConfigKey  string
	Label      string
	ShortLabel string
	MenuLabel  string
	Remote     bool
	EnvVar     string
	IsEnabled  func(ChannelsConfig) bool
	SetEnabled func(*ChannelsConfig, bool)
	Validate   func(ChannelsConfig) error
	ApplyEnv   func(*ChannelsConfig, string)
}

var channelCatalog = []ChannelSpec{
	{
		ID:         "system",
		ConfigKey:  "system",
		Label:      "Windows 通知",
		ShortLabel: "Windows",
		MenuLabel:  "Windows 通知（支持 WSL）",
		Remote:     false,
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
		EnvVar:     "AGENT_NOTIFY_WECOM_WEBHOOK",
		IsEnabled:  func(c ChannelsConfig) bool { return c.WechatWork.Enabled },
		SetEnabled: func(c *ChannelsConfig, enabled bool) { c.WechatWork.Enabled = enabled },
		Validate:   func(c ChannelsConfig) error { return ValidateWebhook(c.WechatWork.WebhookURL) },
		ApplyEnv:   func(c *ChannelsConfig, value string) { c.WechatWork.WebhookURL = strings.TrimSpace(value) },
	},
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

// ApplyChannelEnv 按渠道目录从环境变量注入非空凭据配置。
func ApplyChannelEnv(c *ChannelsConfig, getenv func(string) string) {
	if getenv == nil {
		return
	}
	for _, spec := range channelCatalog {
		if spec.EnvVar == "" || spec.ApplyEnv == nil {
			continue
		}
		if value := strings.TrimSpace(getenv(spec.EnvVar)); value != "" {
			spec.ApplyEnv(c, value)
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
