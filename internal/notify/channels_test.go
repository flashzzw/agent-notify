package notify_test

import (
	"context"
	"io"
	"strings"
	"testing"

	"github.com/flashzzw/agent-notify/internal/config"
	"github.com/flashzzw/agent-notify/internal/notify"
)

func availableDesktopEnv() notify.DesktopEnv {
	return notify.DesktopEnv{
		GOOS: "windows",
		LookPath: func(file string) (string, error) {
			return `C:\Windows\System32\WindowsPowerShell\v1.0\powershell.exe`, nil
		},
	}
}

func unavailableDesktopEnv() notify.DesktopEnv {
	return notify.DesktopEnv{
		GOOS: "darwin",
	}
}

// 1:1 契约守卫：config.ChannelCatalog() 与 notify 已注册渠道必须完全对齐，
// 防止新增 0.3 渠道时只改一侧导致运行时注册遗漏或静默失效。
func TestChannelFactoriesMatchConfigCatalog(t *testing.T) {
	catalog := config.ChannelCatalog()
	registered := notify.RegisteredChannels()
	if len(catalog) != len(registered) {
		t.Fatalf("catalog size = %d, registered channels = %v; must match 1:1", len(catalog), registered)
	}

	validCfg := config.ChannelsConfig{
		System: config.SystemChannelConfig{Enabled: true},
		WechatWork: config.WechatWorkChannelConfig{
			Enabled:    true,
			WebhookURL: "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=contract-check",
		},
		Ntfy: config.NtfyChannelConfig{
			Enabled: true,
			Topic:   "agent_contract_check",
		},
		Bark: config.BarkChannelConfig{
			Enabled:   true,
			DeviceKey: "bark-contract-key",
		},
		DingTalk: config.DingTalkChannelConfig{
			Enabled:    true,
			WebhookURL: "https://oapi.dingtalk.com/robot/send?access_token=contract-check",
		},
		Slack: config.SlackChannelConfig{
			Enabled:    true,
			WebhookURL: "https://hooks.slack.com/services/T000/B000/contract-check",
		},
		Webhook: config.WebhookChannelConfig{
			Enabled: true,
			URL:     "https://events.example.com/notify",
		},
	}
	noopRunner := func(context.Context, string, io.Reader, ...string) error { return nil }

	for _, spec := range catalog {
		sender, err := notify.BuildSender(validCfg, spec.ID, notify.WithDesktopEnv(availableDesktopEnv()), notify.WithSystemRunner(noopRunner))
		if err != nil {
			t.Errorf("BuildSender(%q) unexpected error: %v", spec.ID, err)
			continue
		}
		if sender.Name() != spec.ID {
			t.Errorf("BuildSender(%q).Name() = %q, want %q", spec.ID, sender.Name(), spec.ID)
		}
	}

	for _, id := range registered {
		if _, ok := config.LookupChannel(id); !ok {
			t.Errorf("registered channel %q is missing from config.ChannelCatalog()", id)
		}
	}
}

func TestBuildSenderValidatesAvailabilityAndConfig(t *testing.T) {
	if _, err := notify.BuildSender(config.ChannelsConfig{}, "telegram"); err == nil || !strings.Contains(err.Error(), "unsupported channel") {
		t.Fatalf("BuildSender unknown channel err = %v, want unsupported channel error", err)
	}

	if _, err := notify.BuildSender(config.ChannelsConfig{}, "system", notify.WithDesktopEnv(unavailableDesktopEnv())); err == nil || !strings.Contains(err.Error(), "Windows") {
		t.Fatalf("BuildSender unavailable system err = %v, want desktop availability error", err)
	}

	secret := "http://insecure.example/send?key=do-not-leak-secret"
	badCfg := config.ChannelsConfig{
		WechatWork: config.WechatWorkChannelConfig{Enabled: true, WebhookURL: secret},
	}
	if _, err := notify.BuildSender(badCfg, "wechat-work"); err == nil || strings.Contains(err.Error(), "do-not-leak-secret") {
		t.Fatalf("BuildSender invalid wechat-work err = %v, want validation error without secret", err)
	}
}

func TestBuildEnabledSendersIsolatesPartialFailures(t *testing.T) {
	validWecom := "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=valid"

	t.Run("unavailable system does not block wechat-work", func(t *testing.T) {
		cfg := config.ChannelsConfig{
			System:     config.SystemChannelConfig{Enabled: true},
			WechatWork: config.WechatWorkChannelConfig{Enabled: true, WebhookURL: validWecom},
		}
		senders, errs := notify.BuildEnabledSenders(cfg, notify.WithDesktopEnv(unavailableDesktopEnv()))
		if len(senders) != 1 || senders[0].Name() != "wechat-work" {
			t.Fatalf("senders = %v, want [wechat-work]", senders)
		}
		if len(errs) != 1 || !strings.Contains(errs[0].Error(), "system:") {
			t.Fatalf("errs = %v, want single system error", errs)
		}
	})

	t.Run("invalid wechat-work does not block system", func(t *testing.T) {
		cfg := config.ChannelsConfig{
			System:     config.SystemChannelConfig{Enabled: true},
			WechatWork: config.WechatWorkChannelConfig{Enabled: true, WebhookURL: ""},
		}
		senders, errs := notify.BuildEnabledSenders(cfg, notify.WithDesktopEnv(availableDesktopEnv()))
		if len(senders) != 1 || senders[0].Name() != "system" {
			t.Fatalf("senders = %v, want [system]", senders)
		}
		if len(errs) != 1 || !strings.Contains(errs[0].Error(), "wechat-work:") {
			t.Fatalf("errs = %v, want single wechat-work error", errs)
		}
	})

	t.Run("all disabled returns empty without errors", func(t *testing.T) {
		senders, errs := notify.BuildEnabledSenders(config.ChannelsConfig{})
		if len(senders) != 0 || len(errs) != 0 {
			t.Fatalf("got senders=%d errs=%d, want 0/0", len(senders), len(errs))
		}
	})
}
