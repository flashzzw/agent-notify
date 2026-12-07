package config

import (
	"errors"
	"fmt"
	"github.com/flashzzw/agent-notify/internal/common"
	"gopkg.in/yaml.v3"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const currentConfigVersion = 3

type Config struct {
	Version  int            `yaml:"version"`
	Agent    AgentConfig    `yaml:"agent"`
	Notify   NotifyConfig   `yaml:"notify"`
	Behavior BehaviorConfig `yaml:"behavior"`
	Magpie   MagpieConfig   `yaml:"magpie"`
	// Legacy fields round-trip without being executable in the first-release runtime.
	Extra map[string]any `yaml:",inline"`
}

// AgentConfig 按静态 Agent 目录动态保存每个 Agent 的接入状态，同时保留未知配置键往返。
// YAML 序列化严格按目录顺序和 ConfigKey（claude_code / codex / omo）输出，线格式完全兼容。
type AgentConfig struct {
	items map[string]*AgentTargetConfig
	Extra map[string]any
}

type AgentTargetConfig struct {
	Enabled        bool     `yaml:"enabled"`
	InstallScope   string   `yaml:"install_scope"`
	InstalledPaths []string `yaml:"installed_paths,omitempty"`
	BinaryPath     string   `yaml:"binary_path,omitempty"`
}

// NotifyConfig 按静态 Agent 目录动态保存每个 Agent 的事件与渠道配置，同时保留未知配置键往返。
type NotifyConfig struct {
	items map[string]*AgentNotifyConfig
	Extra map[string]any
}

type AgentNotifyConfig struct {
	Events   []string       `yaml:"events"`
	Channels ChannelsConfig `yaml:"channels"`
}

type ChannelsConfig struct {
	System     SystemChannelConfig     `yaml:"system"`
	WechatWork WechatWorkChannelConfig `yaml:"wechat_work"`
	Ntfy       NtfyChannelConfig       `yaml:"ntfy,omitempty"`
	Bark       BarkChannelConfig       `yaml:"bark,omitempty"`
	DingTalk   DingTalkChannelConfig   `yaml:"dingtalk,omitempty"`
	Slack      SlackChannelConfig      `yaml:"slack,omitempty"`
	Webhook    WebhookChannelConfig    `yaml:"webhook,omitempty"`
	Extra      map[string]any          `yaml:",inline"`
}

type SystemChannelConfig struct {
	Enabled bool `yaml:"enabled"`
	// Urgent 为 Win11 高优事件（等待授权/等待输入/运行失败）开启 scenario="urgent"（opt-in，默认关闭）；
	// Windows 10 上会在 toast.ps1 中按 OS Build 自动降级为标准通知。
	Urgent bool `yaml:"urgent,omitempty"`
}

type WechatWorkChannelConfig struct {
	Enabled    bool   `yaml:"enabled"`
	WebhookURL string `yaml:"webhook_url,omitempty"`
}

type NtfyChannelConfig struct {
	Enabled  bool   `yaml:"enabled"`
	Topic    string `yaml:"topic,omitempty"`
	Server   string `yaml:"server,omitempty"`
	Token    string `yaml:"token,omitempty"`
	Priority string `yaml:"priority,omitempty"`
}

type BarkChannelConfig struct {
	Enabled   bool   `yaml:"enabled"`
	DeviceKey string `yaml:"device_key,omitempty"`
	Server    string `yaml:"server,omitempty"`
	Group     string `yaml:"group,omitempty"`
	Sound     string `yaml:"sound,omitempty"`
}

type DingTalkChannelConfig struct {
	Enabled    bool   `yaml:"enabled"`
	WebhookURL string `yaml:"webhook_url,omitempty"`
	Secret     string `yaml:"secret,omitempty"`
}

type SlackChannelConfig struct {
	Enabled    bool   `yaml:"enabled"`
	WebhookURL string `yaml:"webhook_url,omitempty"`
}

type WebhookChannelConfig struct {
	Enabled     bool   `yaml:"enabled"`
	URL         string `yaml:"url,omitempty"`
	HeaderName  string `yaml:"header_name,omitempty"`
	HeaderValue string `yaml:"header_value,omitempty"`
}

type BehaviorConfig struct {
	DedupeSeconds      int `yaml:"dedupe_seconds"`
	SendTimeoutSeconds int `yaml:"send_timeout_seconds"`
	// TitleTemplate / BodyTemplate 渲染通知标题与正文；空值保持各解析器的默认文案。
	TitleTemplate string `yaml:"title_template,omitempty"`
	BodyTemplate  string `yaml:"body_template,omitempty"`
}

// MagpieConfig 控制「转发给 magpie 插件」模式。开启后 hook 事件交给插件的
// 本地服务发送，渠道、事件过滤与文案都由插件决定；本机 channels 只在转发
// 失败时作为降级使用。口令不在这里：它由插件写进端点文件。
type MagpieConfig struct {
	Enabled bool `yaml:"enabled"`
	Port    int  `yaml:"port"`
	// EndpointFile 指向插件写出的端点文件；留空时使用 ~/.agent-notify 下的默认位置。
	// WSL 中它通常是 Windows 用户目录下的那一份。
	EndpointFile string `yaml:"endpoint_file,omitempty"`
}

// DefaultMagpiePort 与插件 package.json 里的默认端口一致。
const DefaultMagpiePort = 3497

func (a *AgentConfig) ensure(id string) *AgentTargetConfig {
	if a.items == nil {
		a.items = make(map[string]*AgentTargetConfig, len(agentCatalog))
	}
	if a.items[id] == nil {
		a.items[id] = &AgentTargetConfig{}
	}
	return a.items[id]
}

func (n *NotifyConfig) ensure(id string) *AgentNotifyConfig {
	if n.items == nil {
		n.items = make(map[string]*AgentNotifyConfig, len(agentCatalog))
	}
	if n.items[id] == nil {
		n.items[id] = &AgentNotifyConfig{}
	}
	return n.items[id]
}

func (a *AgentConfig) UnmarshalYAML(value *yaml.Node) error {
	return unmarshalAgentMap(value, func(id string) any { return a.ensure(id) }, &a.Extra)
}

func (a AgentConfig) MarshalYAML() (any, error) {
	return marshalAgentMap(func(id string) any {
		if a.items != nil && a.items[id] != nil {
			return a.items[id]
		}
		return AgentTargetConfig{}
	}, a.Extra)
}

func (n *NotifyConfig) UnmarshalYAML(value *yaml.Node) error {
	return unmarshalAgentMap(value, func(id string) any { return n.ensure(id) }, &n.Extra)
}

func (n NotifyConfig) MarshalYAML() (any, error) {
	return marshalAgentMap(func(id string) any {
		if n.items != nil && n.items[id] != nil {
			return n.items[id]
		}
		return AgentNotifyConfig{}
	}, n.Extra)
}

func unmarshalAgentMap(value *yaml.Node, targetFor func(id string) any, extra *map[string]any) error {
	if value.Kind == yaml.ScalarNode && value.Tag == "!!null" {
		return nil
	}
	if value.Kind != yaml.MappingNode {
		return fmt.Errorf("agent 配置节必须为 YAML 映射")
	}
	seen := make(map[string]bool, len(agentCatalog))
	legacy := make(map[string]*yaml.Node)
	for i := 0; i+1 < len(value.Content); i += 2 {
		key := value.Content[i].Value
		val := value.Content[i+1]
		if spec, ok := lookupAgentByConfigKey(key); ok {
			if err := val.Decode(targetFor(spec.ID)); err != nil {
				return err
			}
			seen[spec.ID] = true
			continue
		}
		if spec, ok := lookupAgentByLegacyKey(key); ok {
			// 旧键仅在目标规范键未显式出现时迁入，绝不写入 Extra。
			legacy[spec.ID] = val
			continue
		}
		var raw any
		if err := val.Decode(&raw); err != nil {
			return err
		}
		if *extra == nil {
			*extra = map[string]any{}
		}
		(*extra)[key] = raw
	}
	for id, node := range legacy {
		if seen[id] {
			continue
		}
		if err := node.Decode(targetFor(id)); err != nil {
			return err
		}
	}
	return nil
}

func marshalAgentMap(valueFor func(id string) any, extra map[string]any) (*yaml.Node, error) {
	out := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	for _, spec := range agentCatalog {
		var vn yaml.Node
		if err := vn.Encode(valueFor(spec.ID)); err != nil {
			return nil, err
		}
		out.Content = append(out.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: spec.ConfigKey},
			&vn,
		)
	}
	if len(extra) > 0 {
		keys := make([]string, 0, len(extra))
		for k := range extra {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			var vn yaml.Node
			if err := vn.Encode(extra[k]); err != nil {
				return nil, err
			}
			out.Content = append(out.Content,
				&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: k},
				&vn,
			)
		}
	}
	return out, nil
}

// Target centralizes aliases and prevents an unknown agent falling back to Claude.
func (c *Config) Target(agent string) (*AgentTargetConfig, *AgentNotifyConfig, error) {
	id := NormalizeAgent(agent)
	if id == "" {
		return nil, nil, fmt.Errorf("unsupported agent %q (%s)", agent, AgentListText(", "))
	}
	return c.Agent.ensure(id), c.Notify.ensure(id), nil
}

func Default() Config {
	c := Config{
		Version:  currentConfigVersion,
		Behavior: BehaviorConfig{DedupeSeconds: 10, SendTimeoutSeconds: 10},
		Magpie:   MagpieConfig{Port: DefaultMagpiePort},
	}
	for _, id := range Agents {
		a, n, _ := c.Target(id)
		a.InstallScope = "user"
		n.Events = defaultEvents(id)
	}
	return c
}

func RecordInstalledPath(paths []string, path string) []string {
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	if !slices.Contains(paths, abs) {
		paths = append(paths, abs)
	}
	return paths
}

func dataPath(name string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".agent-notify", name), nil
}

func DefaultPath() (string, error) { return dataPath("config.yaml") }

// MagpieEndpointPath 是插件与本程序同在一个系统时端点文件的默认位置。
func MagpieEndpointPath() (string, error) { return dataPath("magpie-endpoint.json") }
func StatePath() (string, error)          { return dataPath("state.json") }
func LogPath() (string, error)            { return dataPath("agent-notify.log") }

func Load(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return Default(), nil
	}
	if err != nil {
		return Config{}, err
	}
	c := Default()
	if err := yaml.Unmarshal(data, &c); err != nil {
		return Config{}, fmt.Errorf("配置 YAML 无效: %w", err)
	}
	if c.Version > currentConfigVersion {
		return Config{}, fmt.Errorf("配置版本 %d 高于当前支持版本 %d", c.Version, currentConfigVersion)
	}
	c.Version = currentConfigVersion
	if err := c.Validate(); err != nil {
		return Config{}, err
	}
	return c, nil
}

func (c Config) Validate() error {
	if c.Version != currentConfigVersion {
		return fmt.Errorf("不支持的配置版本 %d", c.Version)
	}
	if c.Behavior.DedupeSeconds < 0 || c.Behavior.DedupeSeconds > 3600 {
		return fmt.Errorf("dedupe_seconds 必须在 0–3600 之间")
	}
	if c.Behavior.SendTimeoutSeconds < 1 || c.Behavior.SendTimeoutSeconds > 60 {
		return fmt.Errorf("send_timeout_seconds 必须在 1–60 之间")
	}
	if c.Magpie.Port < 1 || c.Magpie.Port > 65535 {
		return fmt.Errorf("magpie.port 必须在 1–65535 之间")
	}
	if err := ValidateTemplate("title_template", c.Behavior.TitleTemplate, 100, false); err != nil {
		return err
	}
	if err := ValidateTemplate("body_template", c.Behavior.BodyTemplate, 500, true); err != nil {
		return err
	}
	for _, id := range Agents {
		a, n, _ := c.Target(id)
		if a.InstallScope != "user" && a.InstallScope != "project" {
			return fmt.Errorf("%s install_scope 必须为 user 或 project", id)
		}
		for _, event := range n.Events {
			if !slices.Contains(Events(id), event) {
				return fmt.Errorf("%s 不支持事件 %q", id, event)
			}
		}
		if err := ValidateChannels(n.Channels); err != nil {
			return fmt.Errorf("%s: %w", id, err)
		}
	}
	return nil
}

// ValidateTemplate 校验通知模板：长度按 rune 计，标题不允许换行（Toast 单行
// 展示）。未知占位符不在此拒绝——渲染时原样保留。
func ValidateTemplate(field, template string, maxRunes int, allowNewlines bool) error {
	if template == "" {
		return nil
	}
	if n := len([]rune(template)); n > maxRunes {
		return fmt.Errorf("%s 长度 %d 超过上限 %d", field, n, maxRunes)
	}
	if !allowNewlines && strings.ContainsAny(template, "\r\n") {
		return fmt.Errorf("%s 不允许换行", field)
	}
	return nil
}

// URL values are never interpolated into validation errors because query strings contain secrets.
// HTTP is accepted only for loopback test servers.
func ValidateWebhook(value string) error {
	u, err := url.Parse(value)
	if err != nil || u.Host == "" || u.User != nil || u.Fragment != "" {
		return fmt.Errorf("企业微信 Webhook URL 无效")
	}
	if u.Scheme == "https" && u.Hostname() == "qyapi.weixin.qq.com" && u.Path == "/cgi-bin/webhook/send" && u.Query().Get("key") != "" {
		return nil
	}
	if u.Scheme == "http" && (u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost" || u.Hostname() == "::1") {
		return nil
	}
	return fmt.Errorf("请填写企业微信群机器人 HTTPS Webhook（qyapi.weixin.qq.com/cgi-bin/webhook/send?key=…）")
}

func Save(path string, c Config) error {
	if err := c.Validate(); err != nil {
		return err
	}
	data, err := yaml.Marshal(c)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	// The generic writer inherits source permissions. Tighten both existing
	// files before copying credentials, including backups left by older versions.
	for _, privatePath := range []string{path, path + common.BackupSuffix} {
		if err := os.Chmod(privatePath, 0600); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("protect configuration permissions: %w", err)
		}
	}
	if err := common.WriteFileAtomicWithBackup(path, data, 0600); err != nil {
		return err
	}
	return os.Chmod(path, 0600)
}

// Redacted is the safe representation for terminals and diagnostics, including legacy fields.
func (c Config) Redacted() ([]byte, error) {
	data, err := yaml.Marshal(c)
	if err != nil {
		return nil, err
	}
	var node yaml.Node
	if err := yaml.Unmarshal(data, &node); err != nil {
		return nil, err
	}
	var walk func(*yaml.Node)
	walk = func(n *yaml.Node) {
		if n.Kind == yaml.MappingNode {
			for i := 0; i < len(n.Content); i += 2 {
				key, val := n.Content[i], n.Content[i+1]
				k := strings.ToLower(key.Value)
				if isSensitiveConfigKey(k) {
					if val.Kind != yaml.ScalarNode || val.Value != "" {
						*val = yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: "[已隐藏]"}
					}
				} else {
					walk(val)
				}
			}
		} else {
			for _, child := range n.Content {
				walk(child)
			}
		}
	}
	walk(&node)
	return yaml.Marshal(&node)
}

func isSensitiveConfigKey(lowerKey string) bool {
	for _, needle := range []string{"url", "token", "secret", "key", "header_value", "password", "auth"} {
		if strings.Contains(lowerKey, needle) {
			return true
		}
	}
	return false
}
