package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/flashzzw/agent-notify/internal/agents"
	"github.com/flashzzw/agent-notify/internal/config"
	"github.com/flashzzw/agent-notify/internal/testutil"
)

func isolateEnv(t *testing.T) (home, cfgPath, fakeBin string) {
	t.Helper()
	home = testutil.IsolateHome(t)
	for _, key := range []string{
		"CLAUDE_CONFIG_DIR",
		"CODEX_HOME",
		"OMO_CODING_AGENT_DIR",
		"SENPI_CODING_AGENT_DIR",
		"SENPI_HOME",
		"ZCODE_CONFIG_DIR",
		"GROK_CONFIG_DIR",
		"FACTORY_HOME",
		"ANTIGRAVITY_CONFIG_DIR",
	} {
		t.Setenv(key, "")
	}
	cfgPath = filepath.Join(home, ".agent-notify", "config.yaml")
	fakeBin = filepath.Join(home, "agent-notify")
	if err := os.WriteFile(fakeBin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return home, cfgPath, fakeBin
}

func boolPtr(v bool) *bool { return &v }

func TestConfigureInstallsAndTogglesMagpieTurnEvents(t *testing.T) {
	home, cfgPath, fakeBin := isolateEnv(t)
	endpointFile := filepath.Join(home, "win-endpoint.json")

	cases := []struct {
		agent       string
		turnMarker  string
		plainMarker string
	}{
		{agent: "claude", turnMarker: `"UserPromptSubmit"`, plainMarker: "handle-claude-hook"},
		{agent: "codex", turnMarker: `"UserPromptSubmit"`, plainMarker: "handle-codex-hook"},
		{agent: "omo", turnMarker: "const TURN_EVENTS = true;", plainMarker: "agent-notify senpi extension"},
		{agent: "zcode", turnMarker: `"UserPromptSubmit"`, plainMarker: "handle-zcode-hook"},
		{agent: "droid", turnMarker: `"UserPromptSubmit"`, plainMarker: "handle-droid-hook"},
	}

	for _, tc := range cases {
		t.Run(tc.agent, func(t *testing.T) {
			target, err := Configure(cfgPath, Setup{
				Agent:              tc.agent,
				Scope:              "user",
				BinaryPath:         fakeBin,
				Events:             []string{"run_completed"},
				Channels:           config.ChannelsConfig{System: config.SystemChannelConfig{Enabled: true}},
				Magpie:             boolPtr(true),
				MagpieEndpointFile: endpointFile,
			})
			if err != nil {
				t.Fatalf("Configure(%s, magpie=true) error: %v", tc.agent, err)
			}

			raw, err := os.ReadFile(target)
			if err != nil {
				t.Fatalf("read installed target %s: %v", target, err)
			}
			if !strings.Contains(string(raw), tc.plainMarker) || !strings.Contains(string(raw), tc.turnMarker) {
				t.Fatalf("%s installed file missing expected markers (%q / %q):\n%s", tc.agent, tc.plainMarker, tc.turnMarker, raw)
			}

			cfg, err := config.Load(cfgPath)
			if err != nil {
				t.Fatal(err)
			}
			a, _, err := cfg.Target(tc.agent)
			if err != nil {
				t.Fatal(err)
			}
			if !a.Enabled || a.BinaryPath != fakeBin || len(a.InstalledPaths) != 1 || a.InstalledPaths[0] != target {
				t.Fatalf("unexpected target config after install: %+v", a)
			}
			if !cfg.Magpie.Enabled || cfg.Magpie.EndpointFile != endpointFile {
				t.Fatalf("unexpected magpie config: %+v", cfg.Magpie)
			}

			// 关闭转发后重装：应自动摘除回合开始订阅，同时保留主通知 hook。
			if _, err := Configure(cfgPath, Setup{
				Agent:      tc.agent,
				Scope:      "user",
				BinaryPath: fakeBin,
				Events:     []string{"run_completed"},
				Channels:   config.ChannelsConfig{System: config.SystemChannelConfig{Enabled: true}},
				Magpie:     boolPtr(false),
			}); err != nil {
				t.Fatalf("Configure(%s, magpie=false) error: %v", tc.agent, err)
			}
			raw, err = os.ReadFile(target)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(raw), tc.turnMarker) {
				t.Fatalf("%s should retire turn event when Magpie=false:\n%s", tc.agent, raw)
			}
			if !strings.Contains(string(raw), tc.plainMarker) {
				t.Fatalf("%s lost primary hook when retiring turn event:\n%s", tc.agent, raw)
			}
		})
	}
}

func TestConfigureRecordsPathBeforeInstallFailure(t *testing.T) {
	home, cfgPath, fakeBin := isolateEnv(t)
	badSettings := filepath.Join(home, "custom-claude-settings.json")
	original := `{"hooks":{"Stop":{"mine":true}}}`
	if err := os.WriteFile(badSettings, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := Configure(cfgPath, Setup{
		Agent:        "claude",
		Scope:        "project",
		SettingsPath: badSettings,
		BinaryPath:   fakeBin,
		Events:       []string{"run_completed"},
		Channels:     config.ChannelsConfig{System: config.SystemChannelConfig{Enabled: true}},
	})
	if err == nil {
		t.Fatal("Configure() expected error for non-array hooks.Stop")
	}

	// 即使安装失败，路径也必须先落盘且 Enabled=false，确保后续可发现、重试或卸载。
	cfg, loadErr := config.Load(cfgPath)
	if loadErr != nil {
		t.Fatal(loadErr)
	}
	a, _, _ := cfg.Target("claude")
	if a.Enabled {
		t.Fatal("failed Configure must keep Enabled=false")
	}
	if len(a.InstalledPaths) != 1 || a.InstalledPaths[0] != badSettings {
		t.Fatalf("InstalledPaths = %v, want [%s]", a.InstalledPaths, badSettings)
	}
	// 用户原配置内容不得被破坏。
	after, _ := os.ReadFile(badSettings)
	if string(after) != original {
		t.Fatalf("original settings file changed on failed install:\n%s", after)
	}
}

func TestConfigureRejectsMissingOrDirectoryBinary(t *testing.T) {
	home, cfgPath, _ := isolateEnv(t)

	for _, badBin := range []string{
		filepath.Join(home, "does-not-exist"),
		home,
	} {
		if _, err := Configure(cfgPath, Setup{
			Agent:      "claude",
			BinaryPath: badBin,
			Events:     []string{"run_completed"},
			Channels:   config.ChannelsConfig{System: config.SystemChannelConfig{Enabled: true}},
		}); err == nil {
			t.Fatalf("Configure(BinaryPath=%q) expected error", badBin)
		}
	}
}

func TestUninstallMultiPathAllAndLegacyProjectError(t *testing.T) {
	home, cfgPath, fakeBin := isolateEnv(t)

	// 1. 同一 Agent 登记多个安装路径时，Uninstall 全部清理并重置配置字段。
	pathA := filepath.Join(home, "proj-a", ".claude", "settings.json")
	pathB := filepath.Join(home, "proj-b", ".claude", "settings.json")
	for _, p := range []string{pathA, pathB} {
		if _, err := Configure(cfgPath, Setup{
			Agent:        "claude",
			Scope:        "project",
			SettingsPath: p,
			BinaryPath:   fakeBin,
			Events:       []string{"run_completed"},
			Channels:     config.ChannelsConfig{System: config.SystemChannelConfig{Enabled: true}},
		}); err != nil {
			t.Fatalf("Configure(%s) error: %v", p, err)
		}
	}

	if err := Uninstall(cfgPath, "claude"); err != nil {
		t.Fatalf("Uninstall(claude) error: %v", err)
	}
	claudeAg, _ := agents.Get("claude")
	for _, p := range []string{pathA, pathB} {
		if ok, err := claudeAg.IsHookInstalled(p); err != nil || ok {
			t.Fatalf("after Uninstall(%s): IsHookInstalled=(%v, %v), want (false, nil)", p, ok, err)
		}
	}
	cfg, _ := config.Load(cfgPath)
	ca, _, _ := cfg.Target("claude")
	if ca.Enabled || len(ca.InstalledPaths) != 0 || ca.BinaryPath != "" {
		t.Fatalf("claude config not cleared after Uninstall: %+v", ca)
	}

	// 2. agent="all" 批量卸载全部已安装 Agent。
	omoPath, err := Configure(cfgPath, Setup{
		Agent:      "omo",
		Scope:      "user",
		BinaryPath: fakeBin,
		Events:     []string{"run_completed"},
		Channels:   config.ChannelsConfig{System: config.SystemChannelConfig{Enabled: true}},
	})
	if err != nil {
		t.Fatalf("Configure(omo) error: %v", err)
	}
	codexPath, err := Configure(cfgPath, Setup{
		Agent:      "codex",
		Scope:      "user",
		BinaryPath: fakeBin,
		Events:     []string{"run_completed"},
		Channels:   config.ChannelsConfig{System: config.SystemChannelConfig{Enabled: true}},
	})
	if err != nil {
		t.Fatalf("Configure(codex) error: %v", err)
	}
	if err := Uninstall(cfgPath, "all"); err != nil {
		t.Fatalf("Uninstall(all) error: %v", err)
	}
	omoAg, _ := agents.Get("omo")
	if ok, err := omoAg.IsHookInstalled(omoPath); err != nil || ok {
		t.Fatalf("omo still installed after Uninstall(all): (%v, %v)", ok, err)
	}
	codexAg, _ := agents.Get("codex")
	if ok, err := codexAg.IsHookInstalled(codexPath); err != nil || ok {
		t.Fatalf("codex still installed after Uninstall(all): (%v, %v)", ok, err)
	}

	// 3. 历史旧配置：InstallScope=project 且 Enabled=true 但缺少 InstalledPaths 时应给出清晰报错。
	cfg, _ = config.Load(cfgPath)
	ca, _, _ = cfg.Target("claude")
	ca.InstallScope = "project"
	ca.Enabled = true
	ca.InstalledPaths = nil
	if err := config.Save(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}
	if err := Uninstall(cfgPath, "claude"); err == nil || !strings.Contains(err.Error(), "缺少项目路径") {
		t.Fatalf("Uninstall legacy project scope error = %v, want missing project path error", err)
	}
}
