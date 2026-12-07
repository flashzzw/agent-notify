package zcodehooks

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/flashzzw/agent-notify/internal/common"
	"github.com/flashzzw/agent-notify/internal/notify"
)

// payload 描述 ZCode hooks 通过 stdin 投递的事件 JSON。
// ZCode 会同时下发下划线与驼峰两套字段名（hook_event_name / hookEventName），这里两者都解析。
type payload struct {
	HookEventName        string          `json:"hook_event_name"`
	HookEventNameCamel   string          `json:"hookEventName"`
	SessionID            string          `json:"session_id"`
	SessionIDCamel       string          `json:"sessionId"`
	CWD                  string          `json:"cwd"`
	Mode                 string          `json:"mode"`
	Source               string          `json:"source"`
	Model                string          `json:"model"`
	PermissionMode       string          `json:"permission_mode"`
	TurnID               string          `json:"turn_id"`
	ToolName             string          `json:"tool_name"`
	ToolNameCamel        string          `json:"toolName"`
	ToolResponse         json.RawMessage `json:"tool_response"`
	ToolResponseCamel    json.RawMessage `json:"toolResponse"`
	Error                json.RawMessage `json:"error"`
	ErrorMessage         string          `json:"errorMessage"`
	ErrorMessageSnake    string          `json:"error_message"`
	LastAssistantMessage string          `json:"last_assistant_message"`
	LastAssistantCamel   string          `json:"lastAssistantMessage"`
	StopHookActive       json.RawMessage `json:"stop_hook_active"`
}

func (p payload) eventOf() string {
	if p.HookEventName != "" {
		return p.HookEventName
	}
	return p.HookEventNameCamel
}

func (p payload) sessionOf() string {
	if p.SessionID != "" {
		return p.SessionID
	}
	return p.SessionIDCamel
}

func (p payload) toolNameOf() string {
	if p.ToolName != "" {
		return p.ToolName
	}
	return p.ToolNameCamel
}

func (p payload) lastAssistantOf() string {
	if p.LastAssistantMessage != "" {
		return p.LastAssistantMessage
	}
	return p.LastAssistantCamel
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

	event := p.eventOf()
	switch event {
	case "SessionStart":
		// 兼容旧版 SessionStart 事件；Dispatch 会忽略它，不产生通知。
		return notify.Message{
			Agent:     "zcode",
			Event:     "session_start",
			SessionID: p.sessionOf(),
			Workspace: p.CWD,
			Title:     notify.FormatTitle("zcode", "session_start"),
			Body:      notify.DefaultBody("session_start"),
			Model:     p.Model,
		}, nil
	case "UserPromptSubmit":
		// 回合开始：只在「转发给 magpie 插件」时订阅，供插件计算用时；提问内容不外传。
		return notify.Message{
			Agent:     "zcode",
			Event:     "turn_started",
			SessionID: p.sessionOf(),
			Workspace: p.CWD,
			Model:     p.Model,
		}, nil
	case "PermissionRequest":
		tool := strings.TrimSpace(p.toolNameOf())
		return notify.Message{
			Agent:     "zcode",
			Event:     "permission_required",
			SessionID: p.sessionOf(),
			Workspace: p.CWD,
			Title:     notify.FormatTitle("zcode", "permission_required"),
			Body:      fmt.Sprintf("工具: %s\n操作需要您的授权许可", fallbackToolName(tool)),
			Tool:      tool,
			Model:     p.Model,
		}, nil
	case "PostToolUseFailure":
		// 单次工具失败归入 tool_failed（默认不订阅，避免工具重试产生噪音）。
		tool := strings.TrimSpace(p.toolNameOf())
		errMsg := extractErrorMessage(p)
		body := fmt.Sprintf("工具 %s 执行失败", fallbackToolName(tool))
		if errMsg != "" {
			body = fmt.Sprintf("工具: %s\n错误: %s", fallbackToolName(tool), errMsg)
		}
		return notify.Message{
			Agent:     "zcode",
			Event:     "tool_failed",
			SessionID: p.sessionOf(),
			Workspace: p.CWD,
			Title:     notify.FormatTitle("zcode", "tool_failed"),
			Body:      body,
			Tool:      tool,
			Detail:    errMsg,
			Model:     p.Model,
		}, nil
	case "Stop":
		detail := strings.TrimSpace(p.lastAssistantOf())
		body := notify.DefaultBody("run_completed")
		if hint := common.TruncateRunes(detail, 200); hint != "" {
			body = hint
		}
		return notify.Message{
			Agent:     "zcode",
			Event:     "run_completed",
			SessionID: p.sessionOf(),
			Workspace: p.CWD,
			Title:     notify.FormatTitle("zcode", "run_completed"),
			Body:      body,
			Detail:    detail,
			Model:     p.Model,
		}, nil
	default:
		return notify.Message{}, fmt.Errorf("unsupported hook event: %s", event)
	}
}

func fallbackToolName(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return "未知工具"
	}
	return name
}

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
	resp := p.toolResponseOf()
	if resp == nil {
		return ""
	}
	for _, key := range []string{"error", "message"} {
		if v, ok := resp[key]; ok {
			if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
				return common.TruncateRunes(strings.TrimSpace(s), 200)
			}
		}
	}
	return ""
}
