package codexhooks

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/flashzzw/agent-notify/internal/hookinstall"
)

func TestInstall_RegistersManagedEvents(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hooks.json")
	if err := Install(path, "/tmp/agent-notify", hookinstall.Options{}); err != nil {
		t.Fatalf("Install() error = %v", err)
	}
	wantCommand := `"/tmp/agent-notify" handle-codex-hook`
	if runtime.GOOS == "windows" {
		wantCommand = `& '/tmp/agent-notify' handle-codex-hook`
	}

	got := readSettingsForTest(t, path)
	hooks, ok := got["hooks"].(map[string]any)
	if !ok {
		t.Fatalf("hooks type = %T, want map[string]any", got["hooks"])
	}

	for _, event := range []string{"PermissionRequest", "Stop", "Interrupt", "SubagentStop"} {
		items, ok := hooks[event].([]any)
		if !ok || len(items) != 1 {
			t.Fatalf("%s entries missing or invalid: %v", event, hooks[event])
		}
		entry, _ := items[0].(map[string]any)
		entryHooks, ok := entry["hooks"].([]any)
		if !ok || len(entryHooks) != 1 {
			t.Fatalf("%s command list missing or invalid", event)
		}
		cmd, _ := entryHooks[0].(map[string]any)
		if cmd["command"] != wantCommand {
			t.Fatalf("%s command = %v, want %q", event, cmd["command"], wantCommand)
		}
		if cmd["type"] != "command" {
			t.Fatalf("%s type = %v, want command", event, cmd["type"])
		}
	}

	// 不应注册未托管的事件：Notification / PostToolUseFailure 是 Codex 根本没有的事件，
	// UserPromptSubmit / PreToolUse / PostToolUse 是 Codex 有但本插件不订阅的事件。
	for _, unmanaged := range []string{"Notification", "PostToolUseFailure", "UserPromptSubmit", "PreToolUse", "PostToolUse"} {
		if _, exists := hooks[unmanaged]; exists {
			t.Fatalf("hooks should not contain %s for Codex", unmanaged)
		}
	}
}

func TestInstall_UpdatesWindowsHookCommands(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("requires Windows hook command generation")
	}
	path := filepath.Join(t.TempDir(), "hooks.json")
	existing := `{"hooks":{"Stop":[{"hooks":[
		{"type":"command","command":"echo user-stop"},
		{"type":"command","command":"\"C:/old/agent-notify.exe\" handle-codex-hook"}
	]}]}}`
	if err := os.WriteFile(path, []byte(existing), 0o644); err != nil {
		t.Fatal(err)
	}
	options := hookinstall.Options{ConfigPath: "C:\\O’Brien $Team`DEV\\config.yaml", TurnEvents: true}
	if err := Install(path, `C:\O'Brien $Team\agent-notify.exe`, options); err != nil {
		t.Fatal(err)
	}
	hooks := readSettingsForTest(t, path)["hooks"].(map[string]any)
	wantCommand := "& 'C:/O''Brien $Team/agent-notify.exe' handle-codex-hook --config 'C:\\O’’Brien $Team`DEV\\config.yaml'"
	for _, event := range []string{"PermissionRequest", "Stop", "Interrupt", "SubagentStop", "UserPromptSubmit"} {
		commands := collectCommandsForTest(hooks[event].([]any))
		if event == "Stop" {
			if len(commands) == 0 || commands[0] != "echo user-stop" {
				t.Fatalf("user hook changed: %q", commands)
			}
			commands = commands[1:]
		}
		if len(commands) != 1 || commands[0] != wantCommand {
			t.Errorf("%s commands = %q, want only %q", event, commands, wantCommand)
		}
	}
}

func TestInstall_MergesExistingHooks(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hooks.json")
	existing := `{"hooks":{"PermissionRequest":[{"hooks":[{"type":"command","command":"echo hi"}]}]}}`
	if err := os.WriteFile(path, []byte(existing), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := Install(path, "/tmp/agent-notify", hookinstall.Options{}); err != nil {
		t.Fatalf("Install() error = %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	var got map[string]any
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	hooks, ok := got["hooks"].(map[string]any)
	if !ok {
		t.Fatal("hooks key missing or wrong type")
	}
	for _, key := range []string{"PermissionRequest", "Stop"} {
		if _, exists := hooks[key]; !exists {
			t.Fatalf("hooks missing key %q after install", key)
		}
	}
}

func TestInstall_CreatesParentDirectories(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", "deeper", "hooks.json")

	if err := Install(path, "/tmp/agent-notify", hookinstall.Options{}); err != nil {
		t.Fatalf("Install() error = %v", err)
	}

	if _, err := os.Stat(path); err != nil {
		t.Fatalf("hooks.json not created at %q: %v", path, err)
	}
}

// TestInstall_PreservesUserHooks 用户已经在 Stop 事件下挂了自己的 hook，
// 增量安装应当追加 agent-notify 条目而不是覆盖。
func TestInstall_PreservesUserHooks(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hooks.json")
	existing := `{
  "hooks": {
    "Stop": [
      {"hooks": [{"type": "command", "command": "echo user-stop"}]}
    ]
  }
}`
	if err := os.WriteFile(path, []byte(existing), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := Install(path, "/tmp/agent-notify", hookinstall.Options{}); err != nil {
		t.Fatalf("Install() error = %v", err)
	}

	got := readSettingsForTest(t, path)
	hooks := got["hooks"].(map[string]any)
	stopEntries := hooks["Stop"].([]any)
	if len(stopEntries) != 2 {
		t.Fatalf("Stop entry count = %d, want 2 (user + agent-notify)", len(stopEntries))
	}

	commands := collectCommandsForTest(stopEntries)
	if !containsString(commands, "echo user-stop") {
		t.Fatalf("user hook command lost: %v", commands)
	}
	if !containsSubstring(commands, hookCommandMarker) {
		t.Fatalf("agent-notify hook command missing: %v", commands)
	}
}

// TestInstall_Idempotent 重复安装不应产生重复的 agent-notify 条目。
func TestInstall_Idempotent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hooks.json")

	if err := Install(path, "/tmp/agent-notify", hookinstall.Options{}); err != nil {
		t.Fatalf("first install error = %v", err)
	}
	if err := Install(path, "/tmp/agent-notify", hookinstall.Options{}); err != nil {
		t.Fatalf("second install error = %v", err)
	}

	got := readSettingsForTest(t, path)
	hooks := got["hooks"].(map[string]any)
	for _, event := range hookSpec.ManagedEvents {
		entries := hooks[event].([]any)
		marked := 0
		for _, cmd := range collectCommandsForTest(entries) {
			if strings.Contains(cmd, hookCommandMarker) {
				marked++
			}
		}
		if marked != 1 {
			t.Fatalf("%s has %d agent-notify hooks after re-install, want 1", event, marked)
		}
	}
}

// TestUninstall_RemovesOnlyManagedHooks 卸载只删 agent-notify 写入的 hook，
// 用户自定义 hook 原样保留。
func TestUninstall_RemovesOnlyManagedHooks(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hooks.json")
	existing := `{
  "hooks": {
    "Stop": [
      {"hooks": [{"type": "command", "command": "echo user-stop"}]}
    ]
  }
}`
	if err := os.WriteFile(path, []byte(existing), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := Install(path, "/tmp/agent-notify", hookinstall.Options{}); err != nil {
		t.Fatalf("Install() error = %v", err)
	}
	if err := Uninstall(path); err != nil {
		t.Fatalf("Uninstall() error = %v", err)
	}

	got := readSettingsForTest(t, path)
	hooks, ok := got["hooks"].(map[string]any)
	if !ok {
		t.Fatal("user Stop hook should remain — hooks map missing entirely")
	}
	if _, exists := hooks["PermissionRequest"]; exists {
		t.Fatal("PermissionRequest should be removed (no user hooks under it)")
	}

	stopEntries, ok := hooks["Stop"].([]any)
	if !ok || len(stopEntries) != 1 {
		t.Fatalf("Stop should retain 1 user hook entry, got %v", hooks["Stop"])
	}
	commands := collectCommandsForTest(stopEntries)
	if !containsString(commands, "echo user-stop") {
		t.Fatalf("user hook lost after uninstall: %v", commands)
	}
	if containsSubstring(commands, hookCommandMarker) {
		t.Fatalf("agent-notify hook still present after uninstall: %v", commands)
	}
}

// TestUninstall_LeavesFeaturesHooksFlag 卸载不能动 config.toml 里的 features.hooks
// 开关 —— 这是通用开关，其他 hook 可能依赖它。
func TestUninstall_LeavesFeaturesHooksFlag(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hooks.json")
	tomlPath := filepath.Join(dir, "config.toml")

	if err := Install(path, "/tmp/agent-notify", hookinstall.Options{}); err != nil {
		t.Fatalf("Install() error = %v", err)
	}
	// Install 会写入 features.hooks=true
	if _, err := os.Stat(tomlPath); err != nil {
		t.Fatalf("config.toml not written by Install: %v", err)
	}

	if err := Uninstall(path); err != nil {
		t.Fatalf("Uninstall() error = %v", err)
	}
	if _, err := os.Stat(tomlPath); err != nil {
		t.Fatalf("config.toml should still exist after Uninstall: %v", err)
	}
}

func TestUninstall_NoFileIsNoop(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "missing.json")
	if err := Uninstall(path); err != nil {
		t.Fatalf("Uninstall on missing file should be no-op, got error: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("Uninstall should not create the file when it didn't exist")
	}
}

func readSettingsForTest(t *testing.T, path string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]any{}
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	return got
}

func collectCommandsForTest(entries []any) []string {
	var out []string
	for _, e := range entries {
		entryMap, ok := e.(map[string]any)
		if !ok {
			continue
		}
		inner, ok := entryMap["hooks"].([]any)
		if !ok {
			continue
		}
		for _, h := range inner {
			hm, ok := h.(map[string]any)
			if !ok {
				continue
			}
			if cmd, ok := hm["command"].(string); ok {
				out = append(out, cmd)
			}
		}
	}
	return out
}

func containsString(haystack []string, needle string) bool {
	for _, s := range haystack {
		if s == needle {
			return true
		}
	}
	return false
}

func containsSubstring(haystack []string, needle string) bool {
	for _, s := range haystack {
		if len(s) >= len(needle) && len(needle) > 0 {
			for i := 0; i+len(needle) <= len(s); i++ {
				if s[i:i+len(needle)] == needle {
					return true
				}
			}
		}
	}
	return false
}

// TestInstallRefusesNonArrayHookValue 是 issue #39 第 6 项的回归测试。
// 旧实现把非数组事件当成「这个事件下什么都没有」而整个替换掉——
// 用户手写成对象形式的 hook 定义因此无声消失。
func TestInstallRefusesNonArrayHookValue(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hooks.json")
	original := `{"hooks":{"Stop":{"hooks":[{"type":"command","command":"echo mine"}]}}}`
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}

	err := Install(path, "/tmp/agent-notify", hookinstall.Options{})
	if err == nil {
		t.Fatal("Install 应当拒绝写入,而不是替换掉用户的定义")
	}
	if !strings.Contains(err.Error(), "hooks.Stop") {
		t.Fatalf("错误信息应指出是哪个事件,实际是: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != original {
		t.Fatalf("拒绝写入时文件不该被改动:\n got %s\nwant %s", data, original)
	}
}

// TestUninstallKeepsNonArrayHookValue 卸载不该被用户的无关配置阻塞:
// 非数组形态里不可能有我们写的 entry。
func TestUninstallKeepsNonArrayHookValue(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hooks.json")
	if err := os.WriteFile(path, []byte(`{"hooks":{"Stop":{"mine":true},"PermissionRequest":[{"hooks":[{"type":"command","command":"/x handle-codex-hook"}]}]}}`), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := Uninstall(path); err != nil {
		t.Fatalf("Uninstall 不应报错: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"mine"`) {
		t.Fatalf("用户手写的非数组值被删掉了:\n%s", data)
	}
	if strings.Contains(string(data), hookCommandMarker) {
		t.Fatalf("托管 hook 未被移除:\n%s", data)
	}
}

// 回合开始事件只在转发给 magpie 插件时订阅；关掉转发后重装要摘掉它。
func TestInstallSubscribesAndRetiresTurnEvent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hooks.json")
	if err := Install(path, "/tmp/agent-notify", hookinstall.Options{TurnEvents: true}); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), `"UserPromptSubmit"`) || strings.Count(string(data), "handle-codex-hook") != len(hookSpec.ManagedEvents)+1 {
		t.Fatalf("turn event not subscribed: %s", data)
	}
	if err := Install(path, "/tmp/agent-notify", hookinstall.Options{}); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(path)
	if strings.Contains(string(data), `"UserPromptSubmit"`) || strings.Count(string(data), "handle-codex-hook") != len(hookSpec.ManagedEvents) {
		t.Fatalf("turn event not retired: %s", data)
	}
}
