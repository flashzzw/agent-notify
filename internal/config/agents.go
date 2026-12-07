package config

import (
	"slices"
	"strings"
)

// AgentSpec 是单个 Agent 在 Go 侧的唯一静态元数据真相源。
// 配置、通知文案、桌面身份、CLI 菜单/帮助、doctor 提示与隐藏 hook 子命令均由此派生；
// 运行时安装/卸载与 hook 解析绑定在 internal/agents。
type AgentSpec struct {
	ID               string
	ConfigKey        string
	LegacyConfigKeys []string
	Aliases          []string
	DisplayName      string
	MenuLabel        string
	DesktopAppSuffix string
	DesktopName      string
	HookAliases      []string
	Events           []string
	DefaultEvents    []string
	PostInstallHint  string
	DoctorNote       string
}

var defaultFallbackEvents = []string{
	"permission_required",
	"input_required",
	"run_completed",
	"run_failed",
	"run_interrupted",
	"subagent_completed",
}

// agentCatalog 按展示与序列化顺序列出全部受支持的 Agent。
var agentCatalog = []AgentSpec{
	{
		ID:               "claude",
		ConfigKey:        "claude_code",
		Aliases:          []string{"claude_code"},
		DisplayName:      "Claude Code",
		MenuLabel:        "Claude Code",
		DesktopAppSuffix: "Claude",
		DesktopName:      "Claude Notify",
		// Claude Code 无 Interrupt 类 hook 事件，故不提供 run_interrupted。
		// tool_failed（PostToolUseFailure）每次工具失败都会触发，默认不订阅；
		// run_failed 只对应 StopFailure（回合因 API 错误终止）。
		Events:        []string{"permission_required", "input_required", "run_completed", "run_failed", "subagent_completed", "tool_failed"},
		DefaultEvents: []string{"permission_required", "input_required", "run_completed", "run_failed"},
	},
	{
		ID:               "codex",
		ConfigKey:        "codex",
		DisplayName:      "Codex",
		MenuLabel:        "Codex",
		DesktopAppSuffix: "Codex",
		DesktopName:      "Codex Notify",
		Events:           []string{"permission_required", "run_completed", "run_interrupted", "subagent_completed"},
		DefaultEvents:    []string{"permission_required", "run_completed"},
		PostInstallHint:  "请重启 Codex，并运行 /hooks 审核并信任新增/变更的 hook。",
		DoctorNote:       "Codex 接入变更后需 /hooks 信任",
	},
	{
		ID:               "omo",
		ConfigKey:        "omo",
		LegacyConfigKeys: []string{"opencode"},
		Aliases:          []string{"opencode"},
		DisplayName:      "Oh My OpenCode",
		MenuLabel:        "Oh My OpenCode (OMO)",
		DesktopAppSuffix: "OMO",
		DesktopName:      "OMO Notify",
		HookAliases:      []string{"handle-opencode-hook"},
		Events:           []string{"permission_required", "input_required", "run_completed", "run_failed", "run_interrupted", "subagent_completed"},
		DefaultEvents:    []string{"permission_required", "input_required", "run_completed", "run_failed"},
		PostInstallHint:  "请在 OMO 中运行 /reload 或重启 OMO，加载 Senpi 通知扩展。",
		DoctorNote:       "OMO 使用 Senpi Extension 接口",
	},
	{
		ID:               "zcode",
		ConfigKey:        "zcode",
		DisplayName:      "ZCode",
		MenuLabel:        "ZCode",
		DesktopAppSuffix: "ZCode",
		DesktopName:      "ZCode Notify",
		// ZCode hooks schema 为 strict（7 个事件），无 Notification / StopFailure / Interrupt；
		// PostToolUseFailure 映射为 tool_failed（默认不订阅，避免工具重试噪音）。
		Events:          []string{"permission_required", "run_completed", "tool_failed"},
		DefaultEvents:   []string{"permission_required", "run_completed"},
		PostInstallHint: "如 ZCode 正在运行，请重启 ZCode 使 config.json 中的 hooks 生效。",
	},
	{
		ID:               "grok",
		ConfigKey:        "grok",
		DisplayName:      "Grok",
		MenuLabel:        "Grok",
		DesktopAppSuffix: "Grok",
		DesktopName:      "Grok Notify",
		// Grok 通过 StopFailure 报告回合级失败（run_failed），通过 PostToolUseFailure 报告单次工具失败（tool_failed，默认不订阅）。
		Events:          []string{"permission_required", "input_required", "run_completed", "run_failed", "tool_failed"},
		DefaultEvents:   []string{"permission_required", "input_required", "run_completed", "run_failed"},
		PostInstallHint: "Grok 从 ~/.grok/hooks/*.json 加载 hook；如正在运行，请重启会话生效。",
	},
	{
		ID:               "droid",
		ConfigKey:        "droid",
		DisplayName:      "Droid",
		MenuLabel:        "Droid (Factory)",
		DesktopAppSuffix: "Droid",
		DesktopName:      "Droid Notify",
		// Factory Droid 通过 Notification 区分 permission_prompt / elicitation_dialog / idle_prompt，
		// 并支持 Stop 与 SubagentStop；无回合级失败 hook。
		Events:          []string{"permission_required", "input_required", "run_completed", "run_interrupted", "subagent_completed"},
		DefaultEvents:   []string{"permission_required", "input_required", "run_completed"},
		PostInstallHint: "Droid 会热重载 hooks.json，无需重启；可运行 /hooks 检查已生效的 hook。",
		DoctorNote:      "Droid 接入变更后可在内建 /hooks 中查看生效状态",
	},
	{
		ID:               "antigravity",
		ConfigKey:        "antigravity",
		Aliases:          []string{"agy"},
		DisplayName:      "Antigravity",
		MenuLabel:        "Antigravity",
		DesktopAppSuffix: "Antigravity",
		DesktopName:      "Antigravity Notify",
		// Google Antigravity 通过 Stop 的 terminationReason 区分完成/失败/用户中断，
		// 并通过 PreToolUse (matcher: ask_question) 捕获等待用户输入。
		Events:          []string{"input_required", "run_completed", "run_failed", "run_interrupted"},
		DefaultEvents:   []string{"input_required", "run_completed", "run_failed"},
		PostInstallHint: "Antigravity 会在下次执行读取 hooks.json；CLI 可运行 /hooks，IDE 可在 Customizations > Hooks 查看。",
		DoctorNote:      "Antigravity 全局 hooks 位于 ~/.gemini/config/hooks.json",
	},
}

// Agents 按目录顺序列出受支持的规范 Agent ID。
var Agents = collectAgentIDs()

func collectAgentIDs() []string {
	ids := make([]string, len(agentCatalog))
	for i, spec := range agentCatalog {
		ids[i] = spec.ID
	}
	return ids
}

func cloneSpec(s AgentSpec) AgentSpec {
	s.LegacyConfigKeys = slices.Clone(s.LegacyConfigKeys)
	s.Aliases = slices.Clone(s.Aliases)
	s.HookAliases = slices.Clone(s.HookAliases)
	s.Events = slices.Clone(s.Events)
	s.DefaultEvents = slices.Clone(s.DefaultEvents)
	return s
}

// AgentCatalog 返回受支持 Agent 的静态元数据副本。
func AgentCatalog() []AgentSpec {
	out := make([]AgentSpec, len(agentCatalog))
	for i, spec := range agentCatalog {
		out[i] = cloneSpec(spec)
	}
	return out
}

// AgentListText 用指定分隔符拼出规范 Agent ID 列表，供帮助信息与错误提示复用。
func AgentListText(sep string) string {
	return strings.Join(Agents, sep)
}

// LookupAgent 按规范 ID、配置键或别名查找 Agent 元数据（大小写不敏感）。
func LookupAgent(agent string) (AgentSpec, bool) {
	key := strings.ToLower(strings.TrimSpace(agent))
	if key == "" {
		return AgentSpec{}, false
	}
	for _, spec := range agentCatalog {
		if spec.ID == key || spec.ConfigKey == key || slices.Contains(spec.Aliases, key) {
			return cloneSpec(spec), true
		}
	}
	return AgentSpec{}, false
}

func lookupAgentByConfigKey(key string) (AgentSpec, bool) {
	for _, spec := range agentCatalog {
		if spec.ConfigKey == key {
			return spec, true
		}
	}
	return AgentSpec{}, false
}

func lookupAgentByLegacyKey(key string) (AgentSpec, bool) {
	for _, spec := range agentCatalog {
		if slices.Contains(spec.LegacyConfigKeys, key) {
			return spec, true
		}
	}
	return AgentSpec{}, false
}

func AgentName(agent string) string {
	if spec, ok := LookupAgent(agent); ok {
		return spec.DisplayName
	}
	return agent
}

func NormalizeAgent(agent string) string {
	if spec, ok := LookupAgent(agent); ok {
		return spec.ID
	}
	return ""
}

// Events 返回某 Agent 的可订阅事件白名单（校验与向导选项来源）。
// 与 defaultEvents 分离：白名单随版本扩展，默认选择集保持首期集合，
// 升级用户与新装用户都不会意外收到更多通知。
func Events(agent string) []string {
	if spec, ok := LookupAgent(agent); ok {
		return spec.Events
	}
	return slices.Clone(defaultFallbackEvents)
}

// defaultEvents 是新装与缺省配置的默认选择集（首期集合，不含新增事件）。
func defaultEvents(agent string) []string {
	if spec, ok := LookupAgent(agent); ok {
		return spec.DefaultEvents
	}
	return DefaultSelectedEvents()
}
