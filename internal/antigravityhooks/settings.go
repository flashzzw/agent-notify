package antigravityhooks

import "github.com/flashzzw/agent-notify/internal/hookinstall"

// hookSpec 描述 Google Antigravity（~/.gemini/config/hooks.json 或 .agents/hooks.json）的接入声明：
// Antigravity hooks.json 顶层按 hook 名称分组，本工具使用专属组名 "agent-notify"：
//   - Stop 使用扁平 handler 数组（[{"type":"command","command":"..."}]）
//   - PreToolUse 使用 matcher group，仅匹配 ask_question 工具，零常规工具开销
//
// 卸载时仅摘除 "agent-notify" 组；若文件中不再存在其他用户命名 hook 组，则删除空文件。
var hookSpec = hookinstall.JSONHookSpec{
	Marker: "handle-antigravity-hook",
	ManagedEvents: []string{
		"Stop",
		"PreToolUse",
	},
	HooksPath:       []string{"agent-notify"},
	FlatEvents:      []string{"Stop"},
	EventMatchers:   map[string]string{"PreToolUse": "ask_question"},
	RemoveEmptyFile: true,
}

// Install 以增量方式写入或同步 Antigravity hooks.json，不影响用户其他命名 hook 组。
func Install(path, binaryPath string, opts hookinstall.Options) error {
	return hookSpec.Install(path, binaryPath, opts)
}

// IsInstalled 检查 hooks.json 的 agent-notify 组下是否已挂载本工具 hook。
func IsInstalled(path string) (bool, error) {
	return hookSpec.IsInstalled(path)
}

// Uninstall 仅移除本工具写入的 hook 条目；若文件变空则自动删除。
func Uninstall(path string) error {
	return hookSpec.Uninstall(path)
}
