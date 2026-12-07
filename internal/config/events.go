package config

import (
	"slices"
	"strings"
)

// EventSpec 是 Go 侧所有通知与内部生命周期事件的唯一静态元数据真相源。
// 事件白名单校验、默认订阅集、通知显示名、默认正文、企微 emoji、菜单标签与跨端契约守卫
// 均由此派生，彻底消除跨包平行 switch / map 表。
type EventSpec struct {
	ID                     string
	DisplayName            string
	DefaultBody            string
	Emoji                  string
	Subscribable           bool
	DefaultSelected        bool
	Timed                  bool
	TurnEnd                bool
	ToastExpirationSeconds int
	ToastUrgentEligible    bool
}

const defaultEventEmoji = "🔔"

// eventCatalog 按展示与跨端契约顺序声明全部受支持事件：
// 前 7 项为可订阅通知事件，后 2 项为内部/兼容生命周期事件（不可出现在用户订阅白名单中）。
var eventCatalog = []EventSpec{
	{
		ID:                     "permission_required",
		DisplayName:            "等待授权",
		Emoji:                  "🔐",
		Subscribable:           true,
		DefaultSelected:        true,
		ToastExpirationSeconds: 1800,
		ToastUrgentEligible:    true,
	},
	{
		ID:                     "input_required",
		DisplayName:            "等待输入",
		Emoji:                  "⌨️",
		Subscribable:           true,
		DefaultSelected:        true,
		ToastExpirationSeconds: 1800,
		ToastUrgentEligible:    true,
	},
	{
		ID:                     "run_completed",
		DisplayName:            "运行完成",
		DefaultBody:            "任务已完成，请查看结果",
		Emoji:                  "✅",
		Subscribable:           true,
		DefaultSelected:        true,
		Timed:                  true,
		TurnEnd:                true,
		ToastExpirationSeconds: 300,
	},
	{
		ID:                     "run_failed",
		DisplayName:            "运行失败",
		DefaultBody:            "任务运行失败，请查看对话",
		Emoji:                  "❌",
		Subscribable:           true,
		DefaultSelected:        true,
		Timed:                  true,
		TurnEnd:                true,
		ToastExpirationSeconds: 900,
		ToastUrgentEligible:    true,
	},
	{
		ID:                     "run_interrupted",
		DisplayName:            "运行中断",
		DefaultBody:            "运行已被中断",
		Emoji:                  "🛑",
		Subscribable:           true,
		Timed:                  true,
		ToastExpirationSeconds: 120,
	},
	{
		ID:                     "subagent_completed",
		DisplayName:            "子代理完成",
		DefaultBody:            "子代理任务已完成",
		Emoji:                  "🤖",
		Subscribable:           true,
		Timed:                  true,
		ToastExpirationSeconds: 180,
	},
	{
		ID:                     "tool_failed",
		DisplayName:            "工具失败",
		DefaultBody:            "工具执行失败，请查看详情",
		Emoji:                  "⚠️",
		Subscribable:           true,
		ToastExpirationSeconds: 600,
	},
	{
		ID:                     "turn_started",
		DisplayName:            "回合开始",
		Emoji:                  defaultEventEmoji,
		ToastExpirationSeconds: 300,
	},
	{
		ID:                     "session_start",
		DisplayName:            "会话开始",
		DefaultBody:            "新的 Agent 会话已开始",
		Emoji:                  defaultEventEmoji,
		ToastExpirationSeconds: 180,
	},
}

// EventCatalog 返回全部已注册事件的只读副本（顺序固定）。
func EventCatalog() []EventSpec {
	out := make([]EventSpec, len(eventCatalog))
	copy(out, eventCatalog)
	return out
}

// LookupEvent 按规范事件 ID 查找静态声明。
func LookupEvent(id string) (EventSpec, bool) {
	key := strings.TrimSpace(id)
	for _, spec := range eventCatalog {
		if spec.ID == key {
			return spec, true
		}
	}
	return EventSpec{}, false
}

// SubscribableEvents 按目录顺序返回全部可订阅事件 ID（不含 turn_started 等内部事件）。
func SubscribableEvents() []string {
	var out []string
	for _, spec := range eventCatalog {
		if spec.Subscribable {
			out = append(out, spec.ID)
		}
	}
	return out
}

// DefaultSelectedEvents 返回新装用户的首期默认订阅事件集合。
func DefaultSelectedEvents() []string {
	var out []string
	for _, spec := range eventCatalog {
		if spec.Subscribable && spec.DefaultSelected {
			out = append(out, spec.ID)
		}
	}
	return out
}

// EventDisplayName 返回事件的中文展示名；未知事件原样透传。
func EventDisplayName(id string) string {
	if spec, ok := LookupEvent(id); ok && spec.DisplayName != "" {
		return spec.DisplayName
	}
	return id
}

// EventDefaultBody 返回事件的默认通知正文；未定义时返回空串。
func EventDefaultBody(id string) string {
	if spec, ok := LookupEvent(id); ok {
		return spec.DefaultBody
	}
	return ""
}

// EventEmoji 返回事件对应的通知 emoji；未知事件回落为默认铃铛。
func EventEmoji(id string) string {
	if spec, ok := LookupEvent(id); ok && spec.Emoji != "" {
		return spec.Emoji
	}
	return defaultEventEmoji
}

// AgentsReportingEvent 按 AgentCatalog 顺序返回白名单中包含 eventID 的规范 Agent ID 列表。
func AgentsReportingEvent(eventID string) []string {
	var out []string
	for _, spec := range agentCatalog {
		if slices.Contains(spec.Events, eventID) {
			out = append(out, spec.ID)
		}
	}
	return out
}
