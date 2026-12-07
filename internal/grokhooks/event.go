package grokhooks

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/flashzzw/agent-notify/internal/common"
	"github.com/flashzzw/agent-notify/internal/notify"
)

// payload 描述 Grok hooks 通过 stdin 投递的事件 JSON。
// Grok 文档使用 camelCase 字段名且 hookEventName 为 snake_case（如 session_start）；
// 同时兼容 PascalCase 事件名与下划线字段名。
type payload struct {
	HookEventName         string          `json:"hook_event_name"`
	HookEventNameCamel    string          `json:"hookEventName"`
	SessionID             string          `json:"session_id"`
	SessionIDCamel        string          `json:"sessionId"`
	CWD                   string          `json:"cwd"`
	WorkspaceRoot         string          `json:"workspaceRoot"`
	Model                 string          `json:"model"`
	Message               string          `json:"message"`
	NotificationType      string          `json:"notification_type"`
	NotificationTypeCamel string          `json:"notificationType"`
	ToolName              string          `json:"tool_name"`
	ToolNameCamel         string          `json:"toolName"`
	ToolResponse          json.RawMessage `json:"tool_response"`
	ToolResponseCamel     json.RawMessage `json:"toolResponse"`
	Error                 json.RawMessage `json:"error"`
	ErrorMessage          string          `json:"errorMessage"`
	ErrorMessageSnake     string          `json:"error_message"`
	LastAssistantMessage  string          `json:"last_assistant_message"`
	LastAssistantCamel    string          `json:"lastAssistantMessage"`
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func (p payload) eventOf() string     { return firstNonEmpty(p.HookEventName, p.HookEventNameCamel) }
func (p payload) sessionOf() string   { return firstNonEmpty(p.SessionID, p.SessionIDCamel) }
func (p payload) workspaceOf() string { return firstNonEmpty(p.CWD, p.WorkspaceRoot) }
func (p payload) toolNameOf() string  { return firstNonEmpty(p.ToolName, p.ToolNameCamel) }
func (p payload) notificationTypeOf() string {
	return firstNonEmpty(p.NotificationType, p.NotificationTypeCamel)
}
func (p payload) lastAssistantOf() string {
	return firstNonEmpty(p.LastAssistantMessage, p.LastAssistantCamel)
}

func (p payload) toolResponseOf() map[string]any {
	if m := common.LenientObject(p.ToolResponse); m != nil {
		return m
	}
	return common.LenientObject(p.ToolResponseCamel)
}

func ParseMessage(stdin io.Reader) (notify.Message, error) {
	var p payload
	if err := common.DecodeHookPayload(stdin, &p); err != nil {
		return notify.Message{}, err
	}

	switch normalizeEventName(p.eventOf()) {
	case "session_start":
		// 兼容旧版 SessionStart 事件；Dispatch 会忽略它，不产生通知。
		return notify.Message{
			Agent:     "grok",
			Event:     "session_start",
			SessionID: p.sessionOf(),
			Workspace: p.workspaceOf(),
			Title:     notify.FormatTitle("grok", "session_start"),
			Body:      notify.DefaultBody("session_start"),
			Model:     p.Model,
		}, nil
	case "notification":
		return parseNotification(p)
	case "stop":
		detail := strings.TrimSpace(p.lastAssistantOf())
		body := notify.DefaultBody("run_completed")
		if hint := common.TruncateRunes(detail, 200); hint != "" {
			body = hint
		}
		return notify.Message{
			Agent:     "grok",
			Event:     "run_completed",
			SessionID: p.sessionOf(),
			Workspace: p.workspaceOf(),
			Title:     notify.FormatTitle("grok", "run_completed"),
			Body:      body,
			Detail:    detail,
			Model:     p.Model,
		}, nil
	case "stop_failure":
		return failureMessage(p, "run_failed"), nil
	case "post_tool_use_failure":
		// 单次工具失败归入 tool_failed（默认不订阅），与回合级 stop_failure（run_failed）分离。
		return failureMessage(p, "tool_failed"), nil
	default:
		return notify.Message{}, fmt.Errorf("unsupported hook event: %s", p.eventOf())
	}
}

func failureMessage(p payload, event string) notify.Message {
	errMsg := extractErrorMessage(p)
	tool := strings.TrimSpace(p.toolNameOf())
	var body string
	switch {
	case tool != "" && errMsg != "":
		body = fmt.Sprintf("工具: %s\n错误: %s", tool, errMsg)
	case errMsg != "":
		body = fmt.Sprintf("错误: %s", errMsg)
	case tool != "" && event == "tool_failed":
		body = fmt.Sprintf("工具 %s 执行失败", tool)
	default:
		body = notify.DefaultBody(event)
	}
	return notify.Message{
		Agent:     "grok",
		Event:     event,
		SessionID: p.sessionOf(),
		Workspace: p.workspaceOf(),
		Title:     notify.FormatTitle("grok", event),
		Body:      body,
		Tool:      tool,
		Detail:    errMsg,
		Model:     p.Model,
	}
}

// parseNotification 分类 Grok 的 Notification 事件（issue #22 精确白名单策略）：
//   - 提供了 notificationType 时只认白名单内的授权/输入类型，其余信息类通知（如 auth_success、
//     permission_granted）直接拒绝跳过，防止误判为 input_required 或 permission_required；
//   - 省略 notificationType 时按正文精确短语识别授权/输入，普通含 "permission" 的文案不会误判为授权；
//     仍有非空文案则归入 input_required，空载荷拒收。
func parseNotification(p payload) (notify.Message, error) {
	msg := p.Message
	notifType := p.notificationTypeOf()
	typeLower := strings.ToLower(strings.TrimSpace(notifType))
	tool := strings.TrimSpace(p.toolNameOf())

	if typeLower != "" {
		if isPermissionNotificationType(typeLower) {
			return permissionMessage(p, msg, tool), nil
		}
		if isInputRequiredNotificationType(typeLower) {
			return inputRequiredMessage(p, msg), nil
		}
		return notify.Message{}, fmt.Errorf("unsupported notification type: %q", notifType)
	}

	msgLower := strings.ToLower(msg)
	if isPermissionNotificationMessage(msgLower) {
		return permissionMessage(p, msg, tool), nil
	}
	if isInputRequiredNotificationMessage(msgLower) || strings.TrimSpace(msg) != "" {
		return inputRequiredMessage(p, msg), nil
	}

	return notify.Message{}, fmt.Errorf("unsupported notification: message=%q type=%q", msg, notifType)
}

func permissionMessage(p payload, msg, tool string) notify.Message {
	return notify.Message{
		Agent:     "grok",
		Event:     "permission_required",
		SessionID: p.sessionOf(),
		Workspace: p.workspaceOf(),
		Title:     notify.FormatTitle("grok", "permission_required"),
		Body:      permissionBody(msg, tool),
		Tool:      tool,
		Detail:    strings.TrimSpace(msg),
		Model:     p.Model,
	}
}

func inputRequiredMessage(p payload, msg string) notify.Message {
	hint := extractInputHint(msg)
	body := "提示: 等待您的操作"
	if hint != "" {
		body = fmt.Sprintf("提示: %s", hint)
	}
	return notify.Message{
		Agent:     "grok",
		Event:     "input_required",
		SessionID: p.sessionOf(),
		Workspace: p.workspaceOf(),
		Title:     notify.FormatTitle("grok", "input_required"),
		Body:      body,
		Detail:    hint,
		Model:     p.Model,
	}
}

func permissionBody(msg, tool string) string {
	msg = strings.TrimSpace(msg)
	if msg != "" {
		body := common.TruncateRunes(msg, 200)
		if tool != "" {
			return fmt.Sprintf("工具: %s\n%s", tool, body)
		}
		return body
	}
	if tool != "" {
		return fmt.Sprintf("工具: %s\n操作需要您的授权许可", tool)
	}
	return "操作需要您的授权许可"
}

func normalizeEventName(name string) string {
	name = strings.TrimSpace(name)
	switch name {
	case "SessionStart", "session_start":
		return "session_start"
	case "Notification", "notification":
		return "notification"
	case "Stop", "stop":
		return "stop"
	case "StopFailure", "stop_failure":
		return "stop_failure"
	case "PostToolUseFailure", "post_tool_use_failure":
		return "post_tool_use_failure"
	default:
		return strings.ToLower(name)
	}
}

func isPermissionNotificationType(t string) bool {
	switch t {
	case "permission_prompt",
		"permission",
		"permission_request",
		"approval",
		"approval_prompt",
		"approval_request":
		return true
	default:
		return false
	}
}

func isInputRequiredNotificationType(t string) bool {
	switch t {
	case "idle_prompt",
		"input_required",
		"waiting_input",
		"needs_input",
		"elicitation_dialog":
		return true
	default:
		return false
	}
}

func isPermissionNotificationMessage(msg string) bool {
	if msg == "" {
		return false
	}
	return strings.Contains(msg, "permission required") ||
		strings.Contains(msg, "requires permission") ||
		strings.Contains(msg, "needs permission") ||
		strings.Contains(msg, "needs your permission") ||
		strings.Contains(msg, "approval required") ||
		strings.Contains(msg, "needs approval") ||
		strings.Contains(msg, "requires approval") ||
		strings.Contains(msg, "awaiting approval") ||
		strings.Contains(msg, "authorization required") ||
		strings.Contains(msg, "requires authorization") ||
		strings.Contains(msg, "needs authorization") ||
		strings.Contains(msg, "需要您的授权") ||
		strings.Contains(msg, "需要授权") ||
		strings.Contains(msg, "授权许可") ||
		strings.Contains(msg, "等待授权")
}

func isInputRequiredNotificationMessage(msg string) bool {
	if msg == "" {
		return false
	}
	return strings.Contains(msg, "waiting for your input") ||
		strings.Contains(msg, "waiting for input") ||
		strings.Contains(msg, "needs input") ||
		strings.Contains(msg, "等待输入") ||
		strings.Contains(msg, "等待您的输入") ||
		strings.Contains(msg, "等待您的操作")
}

func extractInputHint(msg string) string {
	msg = strings.TrimSpace(msg)
	prefixes := []string{
		"grok is waiting for your input",
		"waiting for your input",
		"waiting for input",
		"needs input",
	}
	lower := strings.ToLower(msg)
	for _, prefix := range prefixes {
		if strings.HasPrefix(lower, prefix) {
			rest := strings.TrimSpace(msg[len(prefix):])
			rest = strings.TrimPrefix(rest, ":")
			return common.TruncateRunes(strings.TrimSpace(rest), 100)
		}
	}
	return common.TruncateRunes(msg, 100)
}

// extractErrorMessage 提取原始错误摘要（纯领域文本，未提供时返回空串，避免污染跨端转发的 text）。
func extractErrorMessage(p payload) string {
	for _, raw := range []string{p.ErrorMessage, p.ErrorMessageSnake} {
		if msg := strings.TrimSpace(raw); msg != "" {
			return common.TruncateRunes(msg, 200)
		}
	}
	if len(p.Error) > 0 {
		var s string
		if json.Unmarshal(p.Error, &s) == nil && strings.TrimSpace(s) != "" {
			return common.TruncateRunes(strings.TrimSpace(s), 200)
		}
	}
	if detail := strings.TrimSpace(p.lastAssistantOf()); detail != "" {
		return common.TruncateRunes(detail, 200)
	}
	response := p.toolResponseOf()
	if response == nil {
		return ""
	}
	for _, key := range []string{"error", "message"} {
		if v, ok := response[key]; ok {
			if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
				return common.TruncateRunes(strings.TrimSpace(s), 200)
			}
		}
	}
	return ""
}
