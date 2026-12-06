package claudehooks

import "github.com/flashzzw/agent-notify/internal/hookinstall"

// hookSpec 描述 Claude Code 的 settings.json hook 接入声明：
// 旧版配置可能仍包含 SessionStart，安装时自动摘除；
// StopFailure / SubagentStop 为 v0.2 新增订阅；UserPromptSubmit 仅在转发模式订阅。
var hookSpec = hookinstall.JSONHookSpec{
	Marker: "handle-claude-hook",
	ManagedEvents: []string{
		"PermissionRequest",
		"Notification",
		"Stop",
		"PostToolUseFailure",
		"StopFailure",
		"SubagentStop",
	},
	TurnEvent:    "UserPromptSubmit",
	LegacyEvents: []string{"SessionStart"},
}

// Install 以增量方式写入或同步 hooks，并按 opts.TurnEvents 订阅或摘除回合开始事件；
// 不覆盖用户自己挂载的其他 hook。
func Install(path, binaryPath string, opts hookinstall.Options) error {
	return hookSpec.Install(path, binaryPath, opts)
}

// IsInstalled 检查 settings 中是否已挂载 agent-notify 的 hook。
func IsInstalled(path string) (bool, error) {
	return hookSpec.IsInstalled(path)
}

// Uninstall 仅移除本插件写入的 hook 条目（command 含 handle-claude-hook）。
// 用户挂在同一事件下的其他 hook 原样保留。文件不存在时是 no-op。
func Uninstall(path string) error {
	return hookSpec.Uninstall(path)
}
