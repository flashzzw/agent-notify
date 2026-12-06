package codexhooks

import (
	"path/filepath"
	"runtime"
	"strings"

	"github.com/flashzzw/agent-notify/internal/common"
	"github.com/flashzzw/agent-notify/internal/hookinstall"
)

const hookCommandMarker = "handle-codex-hook"

// hookSpec 描述 Codex 的 hooks.json 接入声明。
// 安装后同步启用同目录 config.toml 中的 [features] hooks = true：
// 失败必须显式上抛，避免向导显示「安装成功」而 Codex 不执行任何 hook（issue #31）。
// 卸载时不动 [features] hooks 开关，避免影响用户其他 hook。
var hookSpec = hookinstall.JSONHookSpec{
	Marker: hookCommandMarker,
	ManagedEvents: []string{
		"PermissionRequest",
		"Stop",
		"Interrupt",
		"SubagentStop",
	},
	TurnEvent:    "UserPromptSubmit",
	LegacyEvents: []string{"SessionStart"},
	BuildCommand: buildHookCommand,
	AfterInstall: func(settingsPath string) error {
		return EnableHooksFeature(filepath.Join(filepath.Dir(settingsPath), "config.toml"))
	},
}

func buildHookCommand(binaryPath, configPath string) string {
	quotePath := common.QuotePathForShell
	prefix := ""
	if runtime.GOOS == "windows" {
		quotePath = quotePowerShellPath
		prefix = "& "
	}
	command := prefix + quotePath(binaryPath) + " " + hookCommandMarker
	if configPath != "" {
		command += " --config " + quotePath(configPath)
	}
	return command
}

var powerShellSingleQuotes = strings.NewReplacer("'", "''", "‘", "‘‘", "’", "’’", "‚", "‚‚", "‛", "‛‛")

func quotePowerShellPath(path string) string {
	return "'" + powerShellSingleQuotes.Replace(path) + "'"
}

// Install 以增量方式写入或同步 hooks.json，按 opts.TurnEvents 订阅或摘除回合开始事件，
// 并启用 config.toml 的 [features] hooks = true。
func Install(path, binaryPath string, opts hookinstall.Options) error {
	return hookSpec.Install(path, binaryPath, opts)
}

// IsInstalled 检查 hooks.json 中是否已挂载 agent-notify 的 hook。
func IsInstalled(path string) (bool, error) {
	return hookSpec.IsInstalled(path)
}

// Uninstall 仅移除本插件写入的 hook 条目，不修改 config.toml 的 [features] hooks。
func Uninstall(path string) error {
	return hookSpec.Uninstall(path)
}
