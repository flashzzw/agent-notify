package agenthooks

import (
	"context"
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/flashzzw/agent-notify/internal/config"
	"github.com/flashzzw/agent-notify/internal/magpieforward"
	"github.com/flashzzw/agent-notify/internal/notify"
	"github.com/flashzzw/agent-notify/internal/state"
)

// Handle 统一执行「从 stdin 解析 Agent hook 事件 → 解析失败记日志跳过 → 分发通知」，
// 取代各 *hooks 包中逐行重复的 handler 包装。
func Handle(ctx context.Context, cfg config.Config, statePath, logPath string, stdin io.Reader, parse func(io.Reader) (notify.Message, error)) error {
	msg, err := parse(stdin)
	if err != nil {
		return state.AppendLog(logPath, fmt.Sprintf("skip event: %v", err))
	}
	return Dispatch(ctx, cfg, statePath, logPath, msg)
}

// turnStarted 只用来让 magpie 插件计算回合用时，本身永远不是一条通知。
const turnStarted = "turn_started"

// newSystemSender 仅作测试接缝：非 nil 时通过 notify.WithSystemSender 替换
// 本机 Windows Toast 构造，隔离 PowerShell 调用；生产路径为 nil，直接走 notify 唯一注册表。
var newSystemSender func() (notify.Sender, error)

func channelBuildOpts() []notify.BuildOption {
	if newSystemSender == nil {
		return nil
	}
	return []notify.BuildOption{notify.WithSystemSender(newSystemSender)}
}

func Dispatch(ctx context.Context, cfg config.Config, statePath, logPath string, msg notify.Message) error {
	// Old SessionStart hooks remain harmless until the user reinstalls the integration.
	if msg.Event == "session_start" {
		return nil
	}
	a, n, err := cfg.Target(msg.Agent)
	if err != nil || !a.Enabled {
		return nil
	}
	msg.Workspace = notify.ResolveWorkspace(msg.Workspace)
	subscribed := slices.Contains(n.Events, msg.Event)
	if cfg.Magpie.Enabled {
		// 转发模式：事件过滤、文案、去重都由插件决定，这里不看本机的 events。
		forwardErr := magpieforward.Send(ctx, cfg.Magpie, magpieforward.EventFromDomain(msg.DomainEvent()))
		if forwardErr == nil {
			return nil
		}
		// 回合开始只用于计时，每次提问都有一条：插件不在时不值得各记一行日志。
		if msg.Event == turnStarted {
			return nil
		}
		logErr := state.AppendLog(logPath, fmt.Sprintf("magpie forward error agent=%s event=%s: %v", msg.Agent, msg.Event, forwardErr))
		// 降级契约：插件不可达时，本机订阅了的事件仍弹一条 Windows Toast——
		// 漏掉「等待授权」的代价远大于多一条本地通知。企业微信需要凭据且由
		// 插件统一管理，不参与降级。
		if !subscribed {
			return logErr
		}
		sender, err := notify.BuildSender(n.Channels, "system", channelBuildOpts()...)
		if err != nil {
			return state.AppendLog(logPath, fmt.Sprintf("magpie fallback unavailable agent=%s event=%s: %v", msg.Agent, msg.Event, err))
		}
		return send(ctx, cfg, statePath, logPath, msg, []notify.Sender{sender})
	}
	if msg.Event == turnStarted || !subscribed {
		return nil
	}
	senders, buildErrs := notify.BuildEnabledSenders(n.Channels, channelBuildOpts()...)
	var logErr error
	for _, err := range buildErrs {
		logErr = state.AppendLog(logPath, fmt.Sprintf("channel unavailable agent=%s event=%s: %v", msg.Agent, msg.Event, err))
	}
	if len(senders) == 0 {
		return logErr
	}
	return send(ctx, cfg, statePath, logPath, msg, senders)
}

// send 是本机发送路径：渲染模板、应用冻结、并发扇出并按单渠道隔离超时。
func send(ctx context.Context, cfg config.Config, statePath, logPath string, msg notify.Message, senders []notify.Sender) error {
	// 模板在 Dispatch 层渲染：各 hooks 解析器只产默认文案，全部渠道共享
	// 模板后的 Title/Body（企微排版逻辑不变，自然生效）。
	msg = notify.ApplyTemplates(msg, cfg.Behavior.TitleTemplate, cfg.Behavior.BodyTemplate)
	freeze := state.NewFreezeStore(state.FreezePath(statePath)).Load()
	active := senders[:0]
	for _, s := range senders {
		if !freeze.Blocks(s.Name(), time.Now()) {
			active = append(active, s)
		}
	}
	dispatcher := notify.NewDispatcherWithTimeout(
		state.NewStore(statePath),
		time.Duration(cfg.Behavior.DedupeSeconds)*time.Second,
		time.Duration(cfg.Behavior.SendTimeoutSeconds)*time.Second,
		active...,
	)
	if err := dispatcher.SendAll(ctx, msg); err != nil {
		return state.AppendLog(logPath, fmt.Sprintf("dispatch error agent=%s event=%s: %v", msg.Agent, msg.Event, err))
	}
	return nil
}
