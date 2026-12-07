package notify

import (
	"context"
	"fmt"
	"slices"

	"github.com/flashzzw/agent-notify/internal/config"
)

type buildOptions struct {
	systemRunner Runner
	desktopEnv   *DesktopEnv
	systemSender func() (Sender, error)
}

// BuildOption 用于在测试或特殊宿主环境中定制渠道构造依赖，生产调用方无需传入。
type BuildOption func(*buildOptions)

// WithSystemRunner 替换 WindowsSender 执行 PowerShell 的底层 Runner。
func WithSystemRunner(run Runner) BuildOption {
	return func(o *buildOptions) { o.systemRunner = run }
}

// WithDesktopEnv 替换 system 渠道的环境可用性探测接缝。
func WithDesktopEnv(env DesktopEnv) BuildOption {
	return func(o *buildOptions) {
		copyEnv := env
		o.desktopEnv = &copyEnv
	}
}

// WithSystemSender 替换 system 渠道的构造逻辑（用于隔离本机桌面依赖的测试）。
func WithSystemSender(fn func() (Sender, error)) BuildOption {
	return func(o *buildOptions) { o.systemSender = fn }
}

type channelFactory func(config.ChannelsConfig, buildOptions) (Sender, error)

// channelFactories 是 Go 独立模式渠道运行时构造的唯一注册表，
// 与 config.ChannelCatalog() 严格 1:1 对齐（由单测强制守卫）。
var channelFactories = map[string]channelFactory{
	"system": func(cfg config.ChannelsConfig, opts buildOptions) (Sender, error) {
		if opts.systemSender != nil {
			return opts.systemSender()
		}
		var diag DesktopDiagnostics
		if opts.desktopEnv != nil {
			diag = DiagnoseDesktopWith(context.Background(), *opts.desktopEnv)
		} else {
			diag = DiagnoseDesktop(context.Background())
		}
		if !diag.Available {
			return nil, diag.Err
		}
		return NewWindowsSenderWithUrgent(opts.systemRunner, cfg.System.Urgent), nil
	},
	"wechat-work": func(cfg config.ChannelsConfig, _ buildOptions) (Sender, error) {
		if err := config.ValidateWebhook(cfg.WechatWork.WebhookURL); err != nil {
			return nil, err
		}
		return NewWechatWorkSender(cfg.WechatWork.WebhookURL), nil
	},
	"ntfy": func(cfg config.ChannelsConfig, _ buildOptions) (Sender, error) {
		if err := config.ValidateNtfy(cfg.Ntfy); err != nil {
			return nil, err
		}
		return NewNtfySender(cfg.Ntfy), nil
	},
	"bark": func(cfg config.ChannelsConfig, _ buildOptions) (Sender, error) {
		if err := config.ValidateBark(cfg.Bark); err != nil {
			return nil, err
		}
		return NewBarkSender(cfg.Bark), nil
	},
	"dingtalk": func(cfg config.ChannelsConfig, _ buildOptions) (Sender, error) {
		if err := config.ValidateDingTalk(cfg.DingTalk); err != nil {
			return nil, err
		}
		return NewDingTalkSender(cfg.DingTalk), nil
	},
	"slack": func(cfg config.ChannelsConfig, _ buildOptions) (Sender, error) {
		if err := config.ValidateSlack(cfg.Slack.WebhookURL); err != nil {
			return nil, err
		}
		return NewSlackSender(cfg.Slack.WebhookURL), nil
	},
	"webhook": func(cfg config.ChannelsConfig, _ buildOptions) (Sender, error) {
		if err := config.ValidateCustomWebhook(cfg.Webhook); err != nil {
			return nil, err
		}
		return NewWebhookSender(cfg.Webhook), nil
	},
}

func resolveBuildOptions(opts []BuildOption) buildOptions {
	var resolved buildOptions
	for _, opt := range opts {
		if opt != nil {
			opt(&resolved)
		}
	}
	return resolved
}

// RegisteredChannels 返回独立模式已注册的渠道 ID 列表（升序）。
func RegisteredChannels() []string {
	ids := make([]string, 0, len(channelFactories))
	for id := range channelFactories {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

// BuildSender 按规范渠道 ID 构造单个 Sender，并统一执行可用性与配置校验。
// cli send/test 与 magpie 降级路径共用此唯一入口。
func BuildSender(cfg config.ChannelsConfig, channelID string, opts ...BuildOption) (Sender, error) {
	spec, ok := config.LookupChannel(channelID)
	if !ok {
		return nil, fmt.Errorf("unsupported channel %q (%s)", channelID, config.ChannelListText(", "))
	}
	factory, ok := channelFactories[spec.ID]
	if !ok {
		return nil, fmt.Errorf("channel %q is not registered", spec.ID)
	}
	return factory(cfg, resolveBuildOptions(opts))
}

// BuildEnabledSenders 按目录顺序构造所有已启用的渠道 Sender。
// 单个渠道不可用或配置非法时仅记入 errs，不阻断其余已启用渠道的构造与发送。
func BuildEnabledSenders(cfg config.ChannelsConfig, opts ...BuildOption) ([]Sender, []error) {
	resolved := resolveBuildOptions(opts)
	var senders []Sender
	var errs []error
	for _, spec := range config.ChannelCatalog() {
		if spec.IsEnabled == nil || !spec.IsEnabled(cfg) {
			continue
		}
		factory, ok := channelFactories[spec.ID]
		if !ok {
			errs = append(errs, fmt.Errorf("%s: channel is not registered", spec.ID))
			continue
		}
		sender, err := factory(cfg, resolved)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", spec.ID, err))
			continue
		}
		senders = append(senders, sender)
	}
	return senders, errs
}
