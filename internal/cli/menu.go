package cli

import (
	"context"
	"fmt"
	"github.com/flashzzw/agent-notify/internal/app"
	"github.com/flashzzw/agent-notify/internal/config"
	"os"
	"strconv"
	"strings"
)

func agentOptions() []PromptOption {
	catalog := config.AgentCatalog()
	opts := make([]PromptOption, len(catalog))
	for i, spec := range catalog {
		label := spec.MenuLabel
		if label == "" {
			label = spec.DisplayName
		}
		opts[i] = PromptOption{Label: label, Value: spec.ID}
	}
	return opts
}

func agentBannerLine() string {
	catalog := config.AgentCatalog()
	names := make([]string, len(catalog))
	for i, spec := range catalog {
		names[i] = spec.DisplayName
	}
	return strings.Join(names, " · ")
}

func channelMenuOptions() []PromptOption {
	catalog := config.ChannelCatalog()
	opts := make([]PromptOption, len(catalog))
	for i, spec := range catalog {
		label := spec.MenuLabel
		if label == "" {
			label = spec.Label
		}
		opts[i] = PromptOption{Label: label, Value: spec.ID}
	}
	return opts
}

func testChannelOptions() []PromptOption {
	catalog := config.ChannelCatalog()
	opts := make([]PromptOption, 0, len(catalog)+1)
	for _, spec := range catalog {
		label := spec.Label
		if label == "" {
			label = spec.ID
		}
		opts = append(opts, PromptOption{Label: label, Value: spec.ID})
	}
	opts = append(opts, PromptOption{Label: "magpie 插件转发", Value: "magpie"})
	return opts
}

func channelBannerLine() string {
	catalog := config.ChannelCatalog()
	parts := make([]string, 0, len(catalog))
	for _, spec := range catalog {
		if spec.ID == "system" {
			parts = append(parts, "Windows / WSL")
		} else {
			parts = append(parts, spec.ShortLabel)
		}
	}
	return strings.Join(parts, " · ")
}

func runMenu(ctx context.Context, s Streams, path string) error {
	p, err := newPrompter(s)
	if err != nil {
		return err
	}
	fmt.Fprintf(s.Stdout, "\nAgent Notify %s\n%s\n%s\n\n", Version, agentBannerLine(), channelBannerLine())
	for {
		choice, err := p.Select("请选择操作", []PromptOption{
			{Label: "配置 Agent 和通知", Value: "setup"},
			{Label: "测试通知", Value: "test"},
			{Label: "查看配置", Value: "view"},
			{Label: "诊断", Value: "doctor"},
			{Label: "通知超时与去重", Value: "behavior"},
			{Label: "启用 / 关闭 Agent 通知", Value: "toggle"},
			{Label: "卸载 Agent 接入", Value: "uninstall"},
			{Label: "退出", Value: "quit"},
		}, "setup")
		if err != nil {
			return err
		}
		switch choice {
		case "quit":
			return nil
		case "setup":
			err = runSetup(s, path, p)
		case "view":
			var cfg config.Config
			cfg, err = config.Load(path)
			if err == nil {
				var data []byte
				data, err = cfg.Redacted()
				if err == nil {
					fmt.Fprintf(s.Stdout, "配置: %s\n%s\n", path, data)
				}
			}
		case "doctor":
			err = doctor(ctx, s, path)
		case "test":
			var id, ch string
			id, err = p.Select("使用哪个 Agent 的配置", agentOptions(), "claude")
			if err == nil {
				ch, err = p.Select("测试哪个渠道", testChannelOptions(), "system")
			}
			if err == nil && ch == "magpie" {
				err = forwardTest(ctx, s, path, id)
			} else if err == nil {
				err = deliver(ctx, s, path, id, ch, "test", "Agent Notify 测试", "这是一条测试通知。")
			}
		case "behavior":
			err = runBehavior(path, p)
		case "toggle":
			var id string
			id, err = p.Select("选择 Agent", agentOptions(), "claude")
			if err == nil {
				var cfg config.Config
				cfg, err = config.Load(path)
				if err == nil {
					a, _, _ := cfg.Target(id)
					var enabled bool
					enabled, err = p.Confirm("启用通知", a.Enabled)
					if err == nil {
						if enabled && len(a.InstalledPaths) == 0 {
							err = fmt.Errorf("请先配置该 Agent 的接入")
						} else {
							a.Enabled = enabled
							err = config.Save(path, cfg)
						}
					}
				}
			}
		case "uninstall":
			var id string
			options := append(agentOptions(), PromptOption{Label: "全部首期 Agent", Value: "all"})
			id, err = p.Select("卸载哪个 Agent 的接入", options, "claude")
			if err == nil {
				var yes bool
				yes, err = p.Confirm("移除 Agent Notify 接入，保留其他 hooks 和通知配置？", false)
				if err == nil && yes {
					err = app.Uninstall(path, id)
				}
			}
		}
		if err != nil {
			if err == ErrCancelled {
				return nil
			}
			fmt.Fprintf(s.Stderr, "操作失败: %v\n\n", err)
		}
	}
}
func runSetup(s Streams, path string, p Prompter) error {
	cfg, err := config.Load(path)
	if err != nil {
		return err
	}
	id, err := p.Select("选择 Agent", agentOptions(), "claude")
	if err != nil {
		return err
	}
	a, n, _ := cfg.Target(id)
	scope, err := p.Select("安装范围", []PromptOption{{Label: "当前用户（推荐）", Value: "user"}, {Label: "当前项目", Value: "project"}}, a.InstallScope)
	if err != nil {
		return err
	}
	// 转发模式下渠道与事件都在插件页面配置，向导不再逐项询问；本机已有的
	// 渠道和事件选择原样保留，供插件不可达时降级使用。
	forward, err := p.Confirm("通过 magpie 插件发送通知（渠道与事件在插件页面配置）？", cfg.Magpie.Enabled)
	if err != nil {
		return err
	}
	if forward {
		setup := app.Setup{Agent: id, Scope: scope, Events: n.Events, Channels: n.Channels, Magpie: &forward}
		if cfg.Magpie.EndpointFile == "" {
			setup.MagpieEndpointFile = windowsEndpointFile(context.Background(), s)
		}
		target, err := app.Configure(path, setup)
		if err != nil {
			return err
		}
		printSetupDone(s, id, target)
		fmt.Fprintln(s.Stdout, "事件将转发给 magpie 插件；可在「测试通知」里选择 magpie 插件转发来验证。")
		return nil
	}
	channels, err := p.MultiSelect("通知渠道（空格选择，回车确认）", channelMenuOptions(), config.EnabledChannels(n.Channels))
	if err != nil {
		return err
	}
	if len(channels) == 0 {
		return fmt.Errorf("请至少选择一个渠道；临时关闭请使用启用 / 关闭菜单")
	}
	selected := n.Channels
	if err := config.ApplyChannelSelection(&selected, channels); err != nil {
		return err
	}
	if err := configureSelectedChannels(p, &selected); err != nil {
		return err
	}
	opts := []PromptOption{}
	for _, event := range config.Events(id) {
		opts = append(opts, PromptOption{Label: config.EventDisplayName(event), Value: event})
	}
	events, err := p.MultiSelect("需要接收的事件", opts, n.Events)
	if err != nil {
		return err
	}
	if len(events) == 0 {
		return fmt.Errorf("请至少选择一个通知事件")
	}
	target, err := app.Configure(path, app.Setup{Agent: id, Scope: scope, Events: events, Channels: selected, Magpie: &forward})
	if err != nil {
		return err
	}
	printSetupDone(s, id, target)
	return nil
}
func secretInput(p Prompter, message string) (string, error) {
	if secret, ok := p.(interface{ Password(string) (string, error) }); ok {
		return secret.Password(message)
	}
	return p.Input(message, "")
}

func promptSecretOrKeep(p Prompter, existing, keepLabel, promptLabel string, optional bool) (string, error) {
	if existing != "" {
		keep, err := p.Confirm(keepLabel, true)
		if err != nil {
			return "", err
		}
		if keep {
			return existing, nil
		}
	}
	val, err := secretInput(p, promptLabel)
	if err != nil {
		return "", err
	}
	val = strings.TrimSpace(val)
	if val == "" && optional {
		return "", nil
	}
	return val, nil
}

// configureSelectedChannels 依据 config.ChannelCatalog() 声明式字段表逐项提示配置，
// 仅对已启用渠道注入非空环境变量并交互补充，新增渠道无需修改此处。
func configureSelectedChannels(p Prompter, selected *config.ChannelsConfig) error {
	config.ApplyChannelEnv(selected, os.Getenv)

	for _, spec := range config.ChannelCatalog() {
		if spec.IsEnabled == nil || !spec.IsEnabled(*selected) {
			continue
		}
		for _, field := range spec.Fields {
			if field.EnvVar != "" && strings.TrimSpace(os.Getenv(field.EnvVar)) != "" {
				continue
			}
			switch field.Kind {
			case config.ChannelFieldBool:
				if field.GetBool == nil || field.SetBool == nil {
					continue
				}
				yes, err := p.Confirm(field.Prompt, field.GetBool(*selected))
				if err != nil {
					return err
				}
				field.SetBool(selected, yes)
			case config.ChannelFieldSecret:
				if field.Get == nil || field.Set == nil {
					continue
				}
				val, err := promptSecretOrKeep(p, field.Get(*selected), field.KeepPrompt, field.Prompt, field.Optional)
				if err != nil {
					return err
				}
				field.Set(selected, val)
			case config.ChannelFieldSelect:
				if field.Get == nil || field.Set == nil {
					continue
				}
				opts := make([]PromptOption, len(field.Options))
				for i, o := range field.Options {
					opts[i] = PromptOption{Label: o.Label, Value: o.Value}
				}
				cur := field.Get(*selected)
				if cur == "" {
					cur = field.Default
				}
				val, err := p.Select(field.Prompt, opts, cur)
				if err != nil {
					return err
				}
				field.Set(selected, strings.TrimSpace(val))
			case config.ChannelFieldText:
				if field.Get == nil || field.Set == nil {
					continue
				}
				val, err := p.Input(field.Prompt, field.Get(*selected))
				if err != nil {
					return err
				}
				field.Set(selected, strings.TrimSpace(val))
			}
		}
		if spec.Validate != nil {
			if err := spec.Validate(*selected); err != nil {
				return err
			}
		}
	}

	return nil
}
func runBehavior(path string, p Prompter) error {
	cfg, err := config.Load(path)
	if err != nil {
		return err
	}
	for _, field := range []struct {
		label string
		value *int
	}{{"去重窗口（秒，0–3600）", &cfg.Behavior.DedupeSeconds}, {"发送超时（秒，1–60）", &cfg.Behavior.SendTimeoutSeconds}} {
		answer, err := p.Input(field.label, strconv.Itoa(*field.value))
		if err != nil {
			return err
		}
		value, err := strconv.Atoi(strings.TrimSpace(answer))
		if err != nil {
			return fmt.Errorf("请输入整数")
		}
		*field.value = value
	}
	// 模板输入：留空使用默认文案。占位符见 usage.md（{agentName}、{event} 等）。
	for _, field := range []struct {
		label string
		value *string
	}{{"标题模板（留空使用默认，如 {agentName} · {event}）", &cfg.Behavior.TitleTemplate}, {"正文模板（留空使用默认）", &cfg.Behavior.BodyTemplate}} {
		answer, err := p.Input(field.label, *field.value)
		if err != nil {
			return err
		}
		*field.value = strings.TrimSpace(answer)
	}
	return config.Save(path, cfg)
}
