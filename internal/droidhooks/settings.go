package droidhooks

import "github.com/flashzzw/agent-notify/internal/hookinstall"

// hookSpec 描述 Factory Droid（~/.factory/hooks.json 或 .factory/hooks.json）的接入声明：
// Droid 独立 hooks.json 的事件直接位于 JSON 根对象下（RootEvents: true）；
// 旧版 SessionStart 在安装时自动摘除；UserPromptSubmit 仅在 magpie 转发模式订阅；
// 卸载后若文件不再包含用户自定义事件或 hooksDisabled 等键，则删除空文件。
var hookSpec = hookinstall.JSONHookSpec{
	Marker: "handle-droid-hook",
	ManagedEvents: []string{
		"Notification",
		"Stop",
		"SubagentStop",
	},
	TurnEvent:       "UserPromptSubmit",
	LegacyEvents:    []string{"SessionStart"},
	RootEvents:      true,
	RemoveEmptyFile: true,
}

// Install 以增量方式写入或同步 Droid hooks.json，并按 opts.TurnEvents 订阅或摘除 UserPromptSubmit。
func Install(path, binaryPath string, opts hookinstall.Options) error {
	return hookSpec.Install(path, binaryPath, opts)
}

// IsInstalled 检查 hooks.json 中是否已挂载 agent-notify 的 hook。
func IsInstalled(path string) (bool, error) {
	return hookSpec.IsInstalled(path)
}

// Uninstall 仅移除本插件写入的 hook 条目；若文件变空则自动删除。
func Uninstall(path string) error {
	return hookSpec.Uninstall(path)
}
