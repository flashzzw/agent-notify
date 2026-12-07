package hookinstall_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/flashzzw/agent-notify/internal/common"
	"github.com/flashzzw/agent-notify/internal/hookinstall"
)

func TestJSONHookSpec_RefusesNonArrayEventsAndLeavesFileUntouched(t *testing.T) {
	spec := hookinstall.JSONHookSpec{
		Marker:        "handle-claude-hook",
		ManagedEvents: []string{"Stop", "Notification"},
	}
	cases := []struct {
		name     string
		rawValue string
		wantKind string
	}{
		{name: "object", rawValue: `{"mine":true}`, wantKind: "对象"},
		{name: "string", rawValue: `"a string"`, wantKind: "字符串"},
		{name: "number", rawValue: `42`, wantKind: "数字"},
		{name: "bool", rawValue: `true`, wantKind: "布尔值"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "settings.json")
			original := `{"hooks":{"Stop":` + tc.rawValue + `,"Notification":[]}}`
			if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
				t.Fatal(err)
			}

			err := spec.Install(path, "/bin/agent-notify", hookinstall.Options{})
			if err == nil {
				t.Fatal("非数组的事件值必须让安装失败")
			}
			for _, want := range []string{"hooks.Stop", tc.wantKind, "数组"} {
				if !strings.Contains(err.Error(), want) {
					t.Fatalf("错误信息 %q 应当提到 %q", err, want)
				}
			}

			got, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != original {
				t.Fatalf("拒绝写入时不应改动原文件:\n got %s\nwant %s", got, original)
			}
		})
	}
}

func TestJSONHookSpec_RefusesNonArrayEventNamesNestedHooksPath(t *testing.T) {
	spec := hookinstall.JSONHookSpec{
		Marker:        "handle-nested-hook",
		ManagedEvents: []string{"Stop"},
		HooksPath:     []string{"hooks", "events"},
	}
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"hooks":{"events":{"Stop":"a string"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}

	err := spec.Install(path, "/bin/agent-notify", hookinstall.Options{})
	if err == nil || !strings.Contains(err.Error(), "hooks.events.Stop") {
		t.Fatalf("错误信息应指向 hooks.events.Stop,实际是 %v", err)
	}
}

func TestJSONHookSpec_TreatsMissingAndNullEventValuesAsEmpty(t *testing.T) {
	spec := hookinstall.JSONHookSpec{
		Marker:        "handle-claude-hook",
		ManagedEvents: []string{"Stop", "Notification"},
	}
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"hooks":{"Stop":null}}`), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := spec.Install(path, "/bin/agent-notify", hookinstall.Options{}); err != nil {
		t.Fatalf("Install() error = %v", err)
	}
	installed, err := spec.IsInstalled(path)
	if err != nil || !installed {
		t.Fatalf("IsInstalled() = (%v, %v), want (true, nil)", installed, err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(data), "handle-claude-hook") != 2 {
		t.Fatalf("expected managed hook in both Stop and Notification:\n%s", data)
	}
}

func TestJSONHookSpec_IsInstalledToleratesMalformedEntries(t *testing.T) {
	spec := hookinstall.JSONHookSpec{
		Marker:        "handle-claude-hook",
		ManagedEvents: []string{"Stop"},
	}
	for _, rawEntry := range []string{`"text"`, `[1,2]`, `{"hooks":"not-an-array"}`, `{}`, `{"matcher":"Bash","hooks":[{"type":"command","command":"echo hi"}]}`} {
		t.Run(rawEntry, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "settings.json")
			if err := os.WriteFile(path, []byte(`{"hooks":{"Stop":[`+rawEntry+`]}}`), 0o644); err != nil {
				t.Fatal(err)
			}
			installed, err := spec.IsInstalled(path)
			if err != nil {
				t.Fatalf("IsInstalled() unexpected error = %v", err)
			}
			if installed {
				t.Fatalf("IsInstalled() = true for non-managed entry %s", rawEntry)
			}
		})
	}
}

func TestJSONHookSpec_PreservesForeignEntriesSyncsMixedEntryAndIdempotentReinstall(t *testing.T) {
	spec := hookinstall.JSONHookSpec{
		Marker:        "handle-claude-hook",
		ManagedEvents: []string{"Stop", "Notification"},
	}
	path := filepath.Join(t.TempDir(), "settings.json")
	// Stop 下既有纯用户 entry（保留键序与自定义键），也有与托管命令同组的混合 entry。
	seed := `{
  "hooks": {
    "Stop": [
      {"matcher": "Read", "note": "mine", "hooks": [{"type": "command", "command": "echo keep-foreign"}]},
      {"matcher": "Bash", "hooks": [{"type": "command", "command": "echo sibling", "extra": true}, {"type": "command", "command": "/old/path handle-claude-hook"}]}
    ]
  }
}`
	if err := os.WriteFile(path, []byte(seed), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := spec.Install(path, "/new/path/agent-notify", hookinstall.Options{}); err != nil {
		t.Fatalf("Install() error: %v", err)
	}
	firstData, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	firstText := string(firstData)

	// 旧命令被原地同步为新路径，且不重复追加新的 Stop 托管条目。
	if strings.Contains(firstText, "/old/path") {
		t.Fatalf("stale command was not updated:\n%s", firstText)
	}
	if strings.Count(firstText, `\"/new/path/agent-notify\" handle-claude-hook`) != 2 {
		t.Fatalf("expected exactly one managed hook in Stop and one in Notification:\n%s", firstText)
	}
	// 纯用户 entry 与混合 entry 内的兄弟字段都完好保留。
	for _, want := range []string{`"note": "mine"`, `"echo keep-foreign"`, `"echo sibling"`, `"extra": true`, `"matcher": "Bash"`} {
		if !strings.Contains(firstText, want) {
			t.Fatalf("missing preserved user content %s:\n%s", want, firstText)
		}
	}
	if strings.Index(firstText, `"matcher": "Read"`) > strings.Index(firstText, `"note": "mine"`) {
		t.Fatalf("foreign entry key order was disrupted:\n%s", firstText)
	}

	// 同参数再次安装应幂等，文件内容保持逐字节一致。
	if err := spec.Install(path, "/new/path/agent-notify", hookinstall.Options{}); err != nil {
		t.Fatalf("second Install() error: %v", err)
	}
	secondData, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(secondData) != firstText {
		t.Fatalf("idempotent reinstall altered file:\nfirst:\n%s\nsecond:\n%s", firstText, secondData)
	}

	// 卸载：纯用户 entry 原样保留，混合 entry 仅摘除托管命令而保留兄弟 hook，纯托管事件整个删除。
	if err := spec.Uninstall(path); err != nil {
		t.Fatalf("Uninstall() error: %v", err)
	}
	afterUninstall, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	afterText := string(afterUninstall)
	if strings.Contains(afterText, "handle-claude-hook") {
		t.Fatalf("managed hook remained after Uninstall:\n%s", afterText)
	}
	if strings.Contains(afterText, `"Notification"`) {
		t.Fatalf("managed-only Notification event should be deleted:\n%s", afterText)
	}
	for _, want := range []string{`"note": "mine"`, `"echo keep-foreign"`, `"echo sibling"`, `"extra": true`, `"matcher": "Bash"`} {
		if !strings.Contains(afterText, want) {
			t.Fatalf("Uninstall dropped user content %s:\n%s", want, afterText)
		}
	}
}

func TestJSONHookSpec_UninstallKeepsNonArrayEvent(t *testing.T) {
	// 卸载不该被用户的无关配置阻塞：非数组里不可能有我们的 entry
	spec := hookinstall.JSONHookSpec{
		Marker:        "handle-claude-hook",
		ManagedEvents: []string{"Stop", "Notification"},
	}
	path := filepath.Join(t.TempDir(), "settings.json")
	seed := `{"hooks":{"Stop":{"mine":true},"Notification":[{"hooks":[{"type":"command","command":"/x handle-claude-hook"}]}]}}`
	if err := os.WriteFile(path, []byte(seed), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := spec.Uninstall(path); err != nil {
		t.Fatalf("卸载不应报错: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if !strings.Contains(text, `"mine": true`) {
		t.Fatalf("非数组事件应原样保留:\n%s", text)
	}
	if strings.Contains(text, `"Notification"`) {
		t.Fatalf("清空后的 Notification 应被移除:\n%s", text)
	}
}

func TestJSONHookSpec_NestedHooksPathLifecycle(t *testing.T) {
	spec := hookinstall.JSONHookSpec{
		Marker:        "handle-nested-hook",
		ManagedEvents: []string{"PermissionRequest", "Stop"},
		TurnEvent:     "UserPromptSubmit",
		LegacyEvents:  []string{"SessionStart"},
		HooksPath:     []string{"hooks", "events"},
	}
	path := filepath.Join(t.TempDir(), "settings.json")
	seed := `{"theme":"dark","hooks":{"events":{"SessionStart":[{"hooks":[{"type":"command","command":"/old handle-nested-hook"}]}],"Stop":[{"hooks":[{"type":"command","command":"echo keep-me"}]}]}}}`
	if err := os.WriteFile(path, []byte(seed), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := spec.Install(path, "/bin/agent-notify", hookinstall.Options{TurnEvents: true}); err != nil {
		t.Fatalf("Install() error: %v", err)
	}
	installed, err := spec.IsInstalled(path)
	if err != nil || !installed {
		t.Fatalf("IsInstalled() = (%v, %v), want (true, nil)", installed, err)
	}
	data, _ := os.ReadFile(path)
	text := string(data)
	for _, want := range []string{`"theme": "dark"`, `"echo keep-me"`, `"PermissionRequest"`, `"UserPromptSubmit"`, "handle-nested-hook"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %s in:\n%s", want, text)
		}
	}
	if strings.Contains(text, `"SessionStart"`) {
		t.Fatalf("legacy SessionStart should be removed:\n%s", text)
	}

	// 关闭 TurnEvents 重装后应摘除 UserPromptSubmit，再卸载应保留用户 Stop hook 与 theme
	if err := spec.Install(path, "/bin/agent-notify", hookinstall.Options{TurnEvents: false}); err != nil {
		t.Fatalf("reinstall error: %v", err)
	}
	data, _ = os.ReadFile(path)
	if strings.Contains(string(data), `"UserPromptSubmit"`) {
		t.Fatalf("UserPromptSubmit should be removed when TurnEvents=false:\n%s", data)
	}

	if err := spec.Uninstall(path); err != nil {
		t.Fatalf("Uninstall() error: %v", err)
	}
	installed, err = spec.IsInstalled(path)
	if err != nil || installed {
		t.Fatalf("after Uninstall IsInstalled() = (%v, %v), want (false, nil)", installed, err)
	}
	data, _ = os.ReadFile(path)
	if !strings.Contains(string(data), "echo keep-me") || strings.Contains(string(data), "handle-nested-hook") {
		t.Fatalf("user hook should remain and managed hook removed:\n%s", data)
	}

	// 只有托管条目时卸载应清理空的嵌套 hooks.events 与 hooks 节点
	onlyManaged := filepath.Join(t.TempDir(), "clean.json")
	if err := os.WriteFile(onlyManaged, []byte(`{"theme":"dark"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := spec.Install(onlyManaged, "/bin/agent-notify", hookinstall.Options{}); err != nil {
		t.Fatal(err)
	}
	if err := spec.Uninstall(onlyManaged); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(onlyManaged)
	if strings.Contains(string(data), `"hooks"`) || !strings.Contains(string(data), `"theme": "dark"`) {
		t.Fatalf("empty nested hooks tree should be pruned cleanly:\n%s", data)
	}
}

func TestJSONHookSpecRootEventsAndRemoveEmptyFile(t *testing.T) {
	spec := hookinstall.JSONHookSpec{
		Marker:          "handle-root-hook",
		ManagedEvents:   []string{"Notification", "Stop"},
		RootEvents:      true,
		RemoveEmptyFile: true,
	}

	// 纯托管文件卸载后应自动删除，且先保留 .agent-notify.bak 备份
	emptyPath := filepath.Join(t.TempDir(), "hooks.json")
	if err := spec.Install(emptyPath, "/bin/agent-notify", hookinstall.Options{ConfigPath: `C:\Users\demo\.agent-notify\config.yaml`}); err != nil {
		t.Fatalf("Install() error = %v", err)
	}
	installedData, err := os.ReadFile(emptyPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(installedData), `C:/Users/demo/.agent-notify/config.yaml`) || strings.Contains(string(installedData), `C:\\Users`) {
		t.Fatalf("Windows configPath should be normalized to forward slashes:\n%s", installedData)
	}
	if ok, err := spec.IsInstalled(emptyPath); err != nil || !ok {
		t.Fatalf("IsInstalled() = (%v, %v), want (true, nil)", ok, err)
	}
	if err := spec.Uninstall(emptyPath); err != nil {
		t.Fatalf("Uninstall() error = %v", err)
	}
	if _, err := os.Stat(emptyPath); !os.IsNotExist(err) {
		t.Fatalf("empty root hooks file should be removed, stat err = %v", err)
	}
	if _, err := os.Stat(emptyPath + common.BackupSuffix); err != nil {
		t.Fatalf("expected backup file before removing empty hooks.json: %v", err)
	}

	// 从未安装托管 hook 的空文件 {} 与用户自定义文件：Uninstall 绝不能误删、改写或产生 .bak
	untouchedEmpty := filepath.Join(t.TempDir(), "untouched-empty.json")
	if err := os.WriteFile(untouchedEmpty, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := spec.Uninstall(untouchedEmpty); err != nil {
		t.Fatalf("Uninstall(untouched empty) error = %v", err)
	}
	if got, err := os.ReadFile(untouchedEmpty); err != nil || string(got) != "{}" {
		t.Fatalf("untouched empty file should remain intact: (%q, %v)", got, err)
	}
	if _, err := os.Stat(untouchedEmpty + common.BackupSuffix); !os.IsNotExist(err) {
		t.Fatalf("untouched empty file must not create backup: %v", err)
	}

	untouchedUser := filepath.Join(t.TempDir(), "untouched-user.json")
	userSeed := `{"Stop":[{"hooks":[{"type":"command","command":"echo keep"}]}]}`
	if err := os.WriteFile(untouchedUser, []byte(userSeed), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := spec.Uninstall(untouchedUser); err != nil {
		t.Fatalf("Uninstall(untouched user) error = %v", err)
	}
	if got, err := os.ReadFile(untouchedUser); err != nil || string(got) != userSeed {
		t.Fatalf("untouched user file should remain byte-identical:\n got: %s\nwant: %s", got, userSeed)
	}
	if _, err := os.Stat(untouchedUser + common.BackupSuffix); !os.IsNotExist(err) {
		t.Fatalf("untouched user file must not create backup: %v", err)
	}

	// 包含其它用户顶层键时卸载应保留文件与用户键
	mixedPath := filepath.Join(t.TempDir(), "mixed.json")
	if err := os.WriteFile(mixedPath, []byte(`{"hooksDisabled":false}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := spec.Install(mixedPath, "/bin/agent-notify", hookinstall.Options{}); err != nil {
		t.Fatalf("Install() error = %v", err)
	}
	if err := spec.Uninstall(mixedPath); err != nil {
		t.Fatalf("Uninstall() error = %v", err)
	}
	data, err := os.ReadFile(mixedPath)
	if err != nil {
		t.Fatalf("mixed file should be preserved: %v", err)
	}
	if !strings.Contains(string(data), `"hooksDisabled": false`) || strings.Contains(string(data), "handle-root-hook") {
		t.Fatalf("unexpected mixed file after Uninstall:\n%s", data)
	}
}

func TestJSONHookSpecFlatEventsMatchersAndBeforeInstall(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hooks.json")
	called := 0
	spec := hookinstall.JSONHookSpec{
		Marker:          "handle-hybrid-hook",
		ManagedEvents:   []string{"Stop", "PreToolUse"},
		HooksPath:       []string{"agent-notify"},
		FlatEvents:      []string{"Stop"},
		EventMatchers:   map[string]string{"PreToolUse": "ask_question"},
		RemoveEmptyFile: true,
		BeforeInstall: func(_ string, _ *common.OrderedObject) error {
			called++
			return nil
		},
	}

	if err := spec.Install(path, "/old/bin", hookinstall.Options{}); err != nil {
		t.Fatalf("Install() error = %v", err)
	}
	if called != 1 {
		t.Fatalf("BeforeInstall called %d times, want 1", called)
	}
	// 重装同步路径应覆盖扁平与 matcher 两种条目
	if err := spec.Install(path, "/new/bin", hookinstall.Options{}); err != nil {
		t.Fatalf("re-Install() error = %v", err)
	}
	data, _ := os.ReadFile(path)
	text := string(data)
	if strings.Contains(text, "/old/bin") || strings.Count(text, "/new/bin") != 2 {
		t.Fatalf("sync failed across flat and matcher entries:\n%s", text)
	}
	if !strings.Contains(text, `"matcher": "ask_question"`) {
		t.Fatalf("missing matcher on PreToolUse:\n%s", text)
	}

	// BeforeInstall 返回错误时原文件必须一字节不变
	before := string(data)
	failing := spec
	failing.BeforeInstall = func(_ string, _ *common.OrderedObject) error {
		return errors.New("schema rejected")
	}
	if err := failing.Install(path, "/bad/bin", hookinstall.Options{}); err == nil || !strings.Contains(err.Error(), "schema rejected") {
		t.Fatalf("expected BeforeInstall error, got %v", err)
	}
	after, _ := os.ReadFile(path)
	if string(after) != before {
		t.Fatalf("file changed despite BeforeInstall error:\n%s", after)
	}
}
