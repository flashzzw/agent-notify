// Package droidhooks 解析 Factory Droid 的 hook stdin 载荷为 notify.Message。
//
// 官方文档: https://docs.factory.ai/harness/hooks
// Notification 类型：
//   - permission_prompt → permission_required
//   - elicitation_dialog → input_required
//   - idle_prompt → 旧版含等待输入文案时归入 input_required；新版用户中断回合归入 run_interrupted
//   - 其它（如 auth_success）静默丢弃
package droidhooks

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/flashzzw/agent-notify/internal/common"
	"github.com/flashzzw/agent-notify/internal/notify"
)

type payload struct {
	HookEventName    string          `json:"hook_event_name"`
	SessionID        string          `json:"session_id"`
	CWD              string          `json:"cwd"`
	Message          string          `json:"message"`
	NotificationType string          `json:"notification_type"`
	TaskName         string          `json:"task_name"`
	TaskResult       string          `json:"task_result"`
	TaskError        json.RawMessage `json:"task_error"`
}

func ParseMessage(stdin io.Reader) (notify.Message, error) {
	var p payload
	if err := common.DecodeHookPayload(stdin, &p); err != nil {
		return notify.Message{}, err
	}

	switch p.HookEventName {
	case "SessionStart":
		// 兼容旧版 SessionStart；Dispatch 会静默忽略，不产生通知。
		return notify.Message{
			Agent:     "droid",
			Event:     "session_start",
			SessionID: p.SessionID,
			Workspace: p.CWD,
			Title:     notify.FormatTitle("droid", "session_start"),
			Body:      notify.DefaultBody("session_start"),
		}, nil
	case "UserPromptSubmit":
		// 回合开始：只在转发给 magpie 插件时订阅，用于计算用时；提问内容不外传。
		return notify.Message{
			Agent:     "droid",
			Event:     "turn_started",
			SessionID: p.SessionID,
			Workspace: p.CWD,
		}, nil
	case "Notification":
		return parseNotification(p)
	case "Stop":
		return notify.Message{
			Agent:     "droid",
			Event:     "run_completed",
			SessionID: p.SessionID,
			Workspace: p.CWD,
			Title:     notify.FormatTitle("droid", "run_completed"),
			Body:      notify.DefaultBody("run_completed"),
		}, nil
	case "SubagentStop":
		body, detail := formatSubagentBody(p)
		return notify.Message{
			Agent:     "droid",
			Event:     "subagent_completed",
			SessionID: p.SessionID,
			Workspace: p.CWD,
			Title:     notify.FormatTitle("droid", "subagent_completed"),
			Body:      body,
			Detail:    detail,
		}, nil
	default:
		return notify.Message{}, fmt.Errorf("unsupported hook event: %s", p.HookEventName)
	}
}

func parseNotification(p payload) (notify.Message, error) {
	notifType := strings.ToLower(strings.TrimSpace(p.NotificationType))

	switch notifType {
	case "permission_prompt":
		return notify.Message{
			Agent:     "droid",
			Event:     "permission_required",
			SessionID: p.SessionID,
			Workspace: p.CWD,
			Title:     notify.FormatTitle("droid", "permission_required"),
			Body:      permissionBody(p.Message),
			Detail:    strings.TrimSpace(p.Message),
		}, nil
	case "elicitation_dialog":
		hint := extractInputHint(p.Message)
		return notify.Message{
			Agent:     "droid",
			Event:     "input_required",
			SessionID: p.SessionID,
			Workspace: p.CWD,
			Title:     notify.FormatTitle("droid", "input_required"),
			Body:      fmt.Sprintf("提示: %s", hint),
			Detail:    hint,
		}, nil
	case "idle_prompt":
		// 新版 Factory Droid 文档规定 idle_prompt 在用户主动中断回合时触发；
		// 兼容旧版以 "waiting for your input" 文案触发 idle_prompt 的场景。
		if isWaitingInputMessage(p.Message) {
			hint := extractInputHint(p.Message)
			return notify.Message{
				Agent:     "droid",
				Event:     "input_required",
				SessionID: p.SessionID,
				Workspace: p.CWD,
				Title:     notify.FormatTitle("droid", "input_required"),
				Body:      fmt.Sprintf("提示: %s", hint),
				Detail:    hint,
			}, nil
		}
		detail := strings.TrimSpace(p.Message)
		body := notify.DefaultBody("run_interrupted")
		if detail != "" {
			body = common.TruncateRunes(detail, 200)
		}
		return notify.Message{
			Agent:     "droid",
			Event:     "run_interrupted",
			SessionID: p.SessionID,
			Workspace: p.CWD,
			Title:     notify.FormatTitle("droid", "run_interrupted"),
			Body:      body,
			Detail:    detail,
		}, nil
	default:
		return notify.Message{}, fmt.Errorf("unsupported notification type: %s", p.NotificationType)
	}
}

func isWaitingInputMessage(msg string) bool {
	lower := strings.ToLower(strings.TrimSpace(msg))
	if lower == "" {
		return false
	}
	return strings.Contains(lower, "waiting for your input") ||
		strings.Contains(lower, "waiting for input") ||
		strings.Contains(lower, "needs input") ||
		strings.Contains(lower, "等待输入") ||
		strings.Contains(lower, "等待您的输入")
}

func permissionBody(msg string) string {
	msg = strings.TrimSpace(msg)
	if msg != "" {
		return common.TruncateRunes(msg, 200)
	}
	return "操作需要您的授权许可"
}

func extractInputHint(msg string) string {
	msg = strings.TrimSpace(msg)
	if msg == "" {
		return "等待您的操作"
	}
	prefixes := []string{
		"droid is waiting for your input",
		"waiting for your input",
		"waiting for input",
		"needs input",
	}
	lower := strings.ToLower(msg)
	for _, prefix := range prefixes {
		if strings.HasPrefix(lower, prefix) {
			rest := strings.TrimSpace(msg[len(prefix):])
			rest = strings.TrimPrefix(rest, ":")
			rest = strings.TrimSpace(rest)
			if rest != "" {
				return common.TruncateRunes(rest, 100)
			}
			return "等待您的操作"
		}
	}
	return common.TruncateRunes(msg, 100)
}

func formatSubagentBody(p payload) (body, detail string) {
	taskName := strings.TrimSpace(p.TaskName)
	result := strings.TrimSpace(p.TaskResult)
	taskErr := lenientRawString(p.TaskError)

	detail = result
	if detail == "" {
		detail = taskErr
	}
	if detail == "" && taskName != "" {
		detail = taskName
	}

	switch {
	case taskName != "" && result != "":
		return fmt.Sprintf("任务: %s\n%s", taskName, common.TruncateRunes(result, 200)), detail
	case taskName != "" && taskErr != "":
		return fmt.Sprintf("任务: %s\n错误: %s", taskName, common.TruncateRunes(taskErr, 200)), detail
	case result != "":
		return common.TruncateRunes(result, 200), detail
	case taskErr != "":
		return fmt.Sprintf("错误: %s", common.TruncateRunes(taskErr, 200)), detail
	case taskName != "":
		return fmt.Sprintf("子代理任务 %s 已完成", taskName), detail
	default:
		return notify.DefaultBody("subagent_completed"), ""
	}
}

func lenientRawString(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return strings.TrimSpace(s)
	}
	if obj := common.LenientObject(raw); obj != nil {
		for _, k := range []string{"message", "error"} {
			if v, ok := obj[k].(string); ok && strings.TrimSpace(v) != "" {
				return strings.TrimSpace(v)
			}
		}
	}
	return ""
}
