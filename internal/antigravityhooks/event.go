// Package antigravityhooks 解析 Google Antigravity（App / CLI / IDE）的 hook stdin 载荷。
//
// 官方文档: https://antigravity.google/docs/hooks
// 字段采用 camelCase（protojson 编码）：
//   - Stop 按 terminationReason 区分 run_completed / run_failed / run_interrupted
//   - PreToolUse（matcher: ask_question）映射为 input_required
//   - HookReply 按事件输出合法 JSON 到 stdout，确保不会阻断或产生解析告警
package antigravityhooks

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/flashzzw/agent-notify/internal/common"
	"github.com/flashzzw/agent-notify/internal/notify"
)

type toolCall struct {
	ID   string          `json:"id"`
	Name string          `json:"name"`
	Args json.RawMessage `json:"args"`
}

type payload struct {
	HookEventName     string          `json:"hookEventName"`
	ConversationID    string          `json:"conversationId"`
	CWD               string          `json:"cwd"`
	WorkspacePaths    []string        `json:"workspacePaths"`
	ModelName         string          `json:"modelName"`
	TerminationReason string          `json:"terminationReason"`
	Error             json.RawMessage `json:"error"`
	FinalModelOutput  string          `json:"finalModelOutput"`
	ToolCall          *toolCall       `json:"toolCall"`
}

func (p payload) workspaceOf() string {
	if p.CWD != "" {
		return p.CWD
	}
	for _, ws := range p.WorkspacePaths {
		if strings.TrimSpace(ws) != "" {
			return ws
		}
	}
	return ""
}

func ParseMessage(stdin io.Reader) (notify.Message, error) {
	var p payload
	if err := common.DecodeHookPayload(stdin, &p); err != nil {
		return notify.Message{}, err
	}

	switch p.HookEventName {
	case "PreToolUse":
		if p.ToolCall == nil || p.ToolCall.Name != "ask_question" {
			name := ""
			if p.ToolCall != nil {
				name = p.ToolCall.Name
			}
			return notify.Message{}, fmt.Errorf("unsupported PreToolUse tool: %s", name)
		}
		hint := extractQuestionHint(p.ToolCall.Args)
		body := "等待您的输入"
		if hint != "" {
			body = fmt.Sprintf("提示: %s", hint)
		}
		return notify.Message{
			Agent:     "antigravity",
			Event:     "input_required",
			SessionID: p.ConversationID,
			Workspace: p.workspaceOf(),
			Title:     notify.FormatTitle("antigravity", "input_required"),
			Body:      body,
			Tool:      p.ToolCall.Name,
			Detail:    hint,
			Model:     p.ModelName,
		}, nil
	case "Stop":
		return parseStop(p), nil
	default:
		return notify.Message{}, fmt.Errorf("unsupported hook event: %s", p.HookEventName)
	}
}

func parseStop(p payload) notify.Message {
	reason := strings.ToUpper(strings.TrimSpace(p.TerminationReason))
	errText := extractErrorText(p.Error)
	output := strings.TrimSpace(p.FinalModelOutput)

	switch {
	case reason == "USER_CANCELED":
		return notify.Message{
			Agent:     "antigravity",
			Event:     "run_interrupted",
			SessionID: p.ConversationID,
			Workspace: p.workspaceOf(),
			Title:     notify.FormatTitle("antigravity", "run_interrupted"),
			Body:      notify.DefaultBody("run_interrupted"),
			Model:     p.ModelName,
		}
	case isFailureReason(reason) || errText != "":
		detail := errText
		if detail == "" {
			detail = output
		}
		if detail == "" {
			detail = failureReasonText(reason)
		}
		body := notify.DefaultBody("run_failed")
		if detail != "" {
			body = common.TruncateRunes(detail, 200)
		}
		return notify.Message{
			Agent:     "antigravity",
			Event:     "run_failed",
			SessionID: p.ConversationID,
			Workspace: p.workspaceOf(),
			Title:     notify.FormatTitle("antigravity", "run_failed"),
			Body:      body,
			Detail:    detail,
			Model:     p.ModelName,
		}
	default:
		body := notify.DefaultBody("run_completed")
		if output != "" {
			body = common.TruncateRunes(output, 200)
		}
		return notify.Message{
			Agent:     "antigravity",
			Event:     "run_completed",
			SessionID: p.ConversationID,
			Workspace: p.workspaceOf(),
			Title:     notify.FormatTitle("antigravity", "run_completed"),
			Body:      body,
			Detail:    output,
			Model:     p.ModelName,
		}
	}
}

func isFailureReason(reason string) bool {
	switch reason {
	case "ERROR", "MAX_INVOCATIONS", "MAX_FORCED_INVOCATIONS", "MAX_TOKEN_BUDGET_EXCEEDED":
		return true
	default:
		return false
	}
}

func failureReasonText(reason string) string {
	switch reason {
	case "MAX_INVOCATIONS", "MAX_FORCED_INVOCATIONS":
		return "已达到最大调用次数限制"
	case "MAX_TOKEN_BUDGET_EXCEEDED":
		return "已超出 Token 预算限制"
	default:
		return ""
	}
}

func extractQuestionHint(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var args struct {
		Questions []struct {
			Question string `json:"question"`
		} `json:"questions"`
	}
	if json.Unmarshal(raw, &args) == nil {
		for _, q := range args.Questions {
			if text := strings.TrimSpace(q.Question); text != "" {
				return common.TruncateRunes(text, 100)
			}
		}
	}
	return ""
}

var preToolUseEventRe = regexp.MustCompile(`"hookEventName"\s*:\s*"PreToolUse"`)

func extractErrorText(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return ""
	}
	var s string
	if json.Unmarshal(trimmed, &s) == nil {
		return strings.TrimSpace(s)
	}
	if obj := common.LenientObject(trimmed); obj != nil {
		for _, key := range []string{"message", "error", "detail"} {
			if v, ok := obj[key].(string); ok && strings.TrimSpace(v) != "" {
				return strings.TrimSpace(v)
			}
		}
		if len(obj) > 0 {
			return common.TruncateRunes(string(trimmed), 200)
		}
	}
	return ""
}

// HookReply 返回满足 Antigravity protojson 契约的 stdout 响应：
//   - PreToolUse 必须返回 {"decision":"allow"} 以委托默认策略放行工具执行；
//   - Stop 与其余事件返回 {}（零值 decision 允许正常结束）。
//
// 当超大载荷被上限截断导致 JSON 不完整时，回退检测头部字段，避免误阻断工具调用。
func HookReply(raw []byte) string {
	var head struct {
		HookEventName string `json:"hookEventName"`
	}
	if json.Unmarshal(raw, &head) == nil {
		if head.HookEventName == "PreToolUse" {
			return "{\"decision\":\"allow\"}\n"
		}
		return "{}\n"
	}
	if preToolUseEventRe.Match(raw) {
		return "{\"decision\":\"allow\"}\n"
	}
	return "{}\n"
}
