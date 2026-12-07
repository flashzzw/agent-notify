package grokhooks

import "github.com/flashzzw/agent-notify/internal/hookinstall"

// hookSpec 描述 Grok（~/.grok/hooks/agent-notify.json）的 hook 接入声明：
// 结构与 Claude settings.json 的 hooks 段一致；旧版 SessionStart 在安装时自动摘除；
// 因为是 agent-notify 专用文件，卸载后若无其他用户顶层键则自动删除空文件。
var hookSpec = hookinstall.JSONHookSpec{
	Marker: "handle-grok-hook",
	ManagedEvents: []string{
		"Notification",
		"Stop",
		"StopFailure",
		"PostToolUseFailure",
	},
	LegacyEvents:    []string{"SessionStart"},
	RemoveEmptyFile: true,
}

// Install 以增量方式写入或同步 Grok hook 文件，不覆盖用户自己挂载的其他 hook。
func Install(path, binaryPath string, opts hookinstall.Options) error {
	return hookSpec.Install(path, binaryPath, opts)
}

// IsInstalled 检查 hook 文件中是否已挂载 agent-notify 的 hook。
func IsInstalled(path string) (bool, error) {
	return hookSpec.IsInstalled(path)
}

// Uninstall 仅移除本插件写入的 hook 条目；若文件不再有其它顶层键则删除该文件。
func Uninstall(path string) error {
	return hookSpec.Uninstall(path)
}
