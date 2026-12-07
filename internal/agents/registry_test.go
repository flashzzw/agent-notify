package agents

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/flashzzw/agent-notify/internal/config"
	"github.com/flashzzw/agent-notify/internal/hookinstall"
)

func TestRegistryMatchesConfigCatalog(t *testing.T) {
	catalog := config.AgentCatalog()
	all := All()
	if len(all) != len(catalog) {
		t.Fatalf("agents.All() count = %d, want %d", len(all), len(catalog))
	}
	for i, spec := range catalog {
		ag := all[i]
		if ag.ID() != spec.ID || ag.Name() != spec.DisplayName {
			t.Fatalf("index %d: got (%q, %q), want (%q, %q)", i, ag.ID(), ag.Name(), spec.ID, spec.DisplayName)
		}
		for _, alias := range append([]string{spec.ID, spec.ConfigKey}, spec.Aliases...) {
			got, err := Get(alias)
			if err != nil {
				t.Fatalf("Get(%q) error: %v", alias, err)
			}
			if got.ID() != spec.ID {
				t.Fatalf("Get(%q).ID() = %q, want %q", alias, got.ID(), spec.ID)
			}
		}
	}
	if _, err := Get("unknown-agent"); err == nil {
		t.Fatal("Get(unknown-agent) expected error")
	}
}

func TestSettingsPathForAllAgents(t *testing.T) {
	t.Run("claude", func(t *testing.T) {
		t.Setenv("CLAUDE_CONFIG_DIR", "")
		ag, _ := Get("claude")
		userPath, err := ag.SettingsPath("user")
		if err != nil {
			t.Fatal(err)
		}
		home, _ := os.UserHomeDir()
		if want := filepath.Join(home, ".claude", "settings.json"); userPath != want {
			t.Fatalf("user path = %q, want %q", userPath, want)
		}
		projPath, err := ag.SettingsPath("project")
		if err != nil {
			t.Fatal(err)
		}
		if want := filepath.Join(".claude", "settings.json"); projPath != want {
			t.Fatalf("project path = %q, want %q", projPath, want)
		}
		if _, err := ag.SettingsPath("invalid"); err == nil {
			t.Fatal("invalid scope should fail")
		}
	})

	t.Run("codex", func(t *testing.T) {
		t.Setenv("CODEX_HOME", "")
		ag, _ := Get("codex")
		userPath, err := ag.SettingsPath("user")
		if err != nil {
			t.Fatal(err)
		}
		home, _ := os.UserHomeDir()
		if want := filepath.Join(home, ".codex", "hooks.json"); userPath != want {
			t.Fatalf("user path = %q, want %q", userPath, want)
		}
		projPath, err := ag.SettingsPath("project")
		if err != nil {
			t.Fatal(err)
		}
		if want := filepath.Join(".codex", "hooks.json"); projPath != want {
			t.Fatalf("project path = %q, want %q", projPath, want)
		}
		if _, err := ag.SettingsPath("invalid"); err == nil {
			t.Fatal("invalid scope should fail")
		}
	})

	t.Run("omo uses senpi extension directory", func(t *testing.T) {
		t.Setenv("OMO_CODING_AGENT_DIR", filepath.Join(t.TempDir(), "omo-agent"))
		ag, _ := Get("omo")
		userPath, err := ag.SettingsPath("user")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasSuffix(filepath.ToSlash(userPath), "/omo-agent/extensions/agent-notify.ts") {
			t.Fatalf("user path = %q, want Senpi extension path", userPath)
		}
		projPath, err := ag.SettingsPath("project")
		if err != nil {
			t.Fatal(err)
		}
		if want := filepath.Join(".senpi", "extensions", "agent-notify.ts"); projPath != want {
			t.Fatalf("project path = %q, want %q", projPath, want)
		}
		if _, err := ag.SettingsPath("invalid"); err == nil {
			t.Fatal("invalid scope should fail")
		}
	})

	t.Run("zcode", func(t *testing.T) {
		t.Setenv("ZCODE_CONFIG_DIR", "")
		ag, _ := Get("zcode")
		home, _ := os.UserHomeDir()
		if got, err := ag.SettingsPath("user"); err != nil || got != filepath.Join(home, ".zcode", "cli", "config.json") {
			t.Fatalf("user path = (%q, %v)", got, err)
		}
		t.Setenv("ZCODE_CONFIG_DIR", filepath.Join(t.TempDir(), "zcode-custom"))
		if got, err := ag.SettingsPath("user"); err != nil || !strings.HasSuffix(filepath.ToSlash(got), "/zcode-custom/config.json") {
			t.Fatalf("env override path = (%q, %v)", got, err)
		}
		if got, err := ag.SettingsPath("project"); err != nil || got != filepath.Join(".zcode", "cli", "config.json") {
			t.Fatalf("project path = (%q, %v)", got, err)
		}
		if _, err := ag.SettingsPath("invalid"); err == nil {
			t.Fatal("invalid scope should fail")
		}
	})

	t.Run("grok", func(t *testing.T) {
		t.Setenv("GROK_CONFIG_DIR", "")
		ag, _ := Get("grok")
		home, _ := os.UserHomeDir()
		if got, err := ag.SettingsPath("user"); err != nil || got != filepath.Join(home, ".grok", "hooks", "agent-notify.json") {
			t.Fatalf("user path = (%q, %v)", got, err)
		}
		t.Setenv("GROK_CONFIG_DIR", filepath.Join(t.TempDir(), "grok-custom"))
		if got, err := ag.SettingsPath("user"); err != nil || !strings.HasSuffix(filepath.ToSlash(got), "/grok-custom/hooks/agent-notify.json") {
			t.Fatalf("env override path = (%q, %v)", got, err)
		}
		if got, err := ag.SettingsPath("project"); err != nil || got != filepath.Join(".grok", "hooks", "agent-notify.json") {
			t.Fatalf("project path = (%q, %v)", got, err)
		}
		if _, err := ag.SettingsPath("invalid"); err == nil {
			t.Fatal("invalid scope should fail")
		}
	})

	t.Run("droid", func(t *testing.T) {
		t.Setenv("FACTORY_HOME", "")
		ag, _ := Get("droid")
		home, _ := os.UserHomeDir()
		if got, err := ag.SettingsPath("user"); err != nil || got != filepath.Join(home, ".factory", "hooks.json") {
			t.Fatalf("user path = (%q, %v)", got, err)
		}
		t.Setenv("FACTORY_HOME", filepath.Join(t.TempDir(), "factory-custom"))
		if got, err := ag.SettingsPath("user"); err != nil || !strings.HasSuffix(filepath.ToSlash(got), "/factory-custom/hooks.json") {
			t.Fatalf("env override path = (%q, %v)", got, err)
		}
		if got, err := ag.SettingsPath("project"); err != nil || got != filepath.Join(".factory", "hooks.json") {
			t.Fatalf("project path = (%q, %v)", got, err)
		}
		if _, err := ag.SettingsPath("invalid"); err == nil {
			t.Fatal("invalid scope should fail")
		}
	})

	t.Run("antigravity and alias agy", func(t *testing.T) {
		t.Setenv("ANTIGRAVITY_CONFIG_DIR", "")
		ag, err := Get("agy")
		if err != nil || ag.ID() != "antigravity" {
			t.Fatalf("Get(agy) = (%v, %v)", ag, err)
		}
		home, _ := os.UserHomeDir()
		if got, err := ag.SettingsPath("user"); err != nil || got != filepath.Join(home, ".gemini", "config", "hooks.json") {
			t.Fatalf("user path = (%q, %v)", got, err)
		}
		t.Setenv("ANTIGRAVITY_CONFIG_DIR", filepath.Join(t.TempDir(), "agy-custom"))
		if got, err := ag.SettingsPath("user"); err != nil || !strings.HasSuffix(filepath.ToSlash(got), "/agy-custom/hooks.json") {
			t.Fatalf("env override path = (%q, %v)", got, err)
		}
		if got, err := ag.SettingsPath("project"); err != nil || got != filepath.Join(".agents", "hooks.json") {
			t.Fatalf("project path = (%q, %v)", got, err)
		}
		if _, err := ag.SettingsPath("invalid"); err == nil {
			t.Fatal("invalid scope should fail")
		}
	})
}

func TestInstallLifecycleAndParseHook(t *testing.T) {
	cases := []struct {
		id         string
		relFile    string
		payload    string
		wantEvent  string
		wantAgent  string
		mustAbsent []string
	}{
		{
			id:        "claude",
			relFile:   filepath.Join(".claude", "settings.json"),
			payload:   `{"hook_event_name":"Stop","session_id":"s1","cwd":"/w/demo","last_assistant_message":"done"}`,
			wantEvent: "run_completed",
			wantAgent: "claude",
		},
		{
			id:         "codex",
			relFile:    filepath.Join(".codex", "hooks.json"),
			payload:    `{"hook_event_name":"Stop","session_id":"s2","cwd":"/w/demo","last_assistant_message":"done"}`,
			wantEvent:  "run_completed",
			wantAgent:  "codex",
			mustAbsent: []string{`"Notification"`, `"PostToolUseFailure"`},
		},
		{
			id:        "omo",
			relFile:   filepath.Join(".senpi", "extensions", "agent-notify.ts"),
			payload:   `{"event":"run_completed","session_id":"s3","cwd":"/w/demo","body":"完成"}`,
			wantEvent: "run_completed",
			wantAgent: "omo",
		},
		{
			id:        "zcode",
			relFile:   filepath.Join(".zcode", "cli", "config.json"),
			payload:   `{"hookEventName":"Stop","sessionId":"s4","cwd":"/w/demo","last_assistant_message":"ok"}`,
			wantEvent: "run_completed",
			wantAgent: "zcode",
		},
		{
			id:        "grok",
			relFile:   filepath.Join(".grok", "hooks", "agent-notify.json"),
			payload:   `{"hookEventName":"stop_failure","sessionId":"s5","cwd":"/w/demo","errorMessage":"boom"}`,
			wantEvent: "run_failed",
			wantAgent: "grok",
		},
		{
			id:        "droid",
			relFile:   filepath.Join(".factory", "hooks.json"),
			payload:   `{"hook_event_name":"SubagentStop","session_id":"s6","cwd":"/w/demo","task_name":"review"}`,
			wantEvent: "subagent_completed",
			wantAgent: "droid",
		},
		{
			id:        "antigravity",
			relFile:   filepath.Join(".agents", "hooks.json"),
			payload:   `{"hookEventName":"Stop","conversationId":"s7","cwd":"/w/demo","terminationReason":"NO_TOOL_CALL"}`,
			wantEvent: "run_completed",
			wantAgent: "antigravity",
		},
	}

	for _, tc := range cases {
		t.Run(tc.id, func(t *testing.T) {
			ag, err := Get(tc.id)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(t.TempDir(), tc.relFile)
			if err := ag.Install(path, "/usr/local/bin/agent-notify", hookinstall.Options{}); err != nil {
				t.Fatalf("Install() error: %v", err)
			}
			installed, err := ag.IsHookInstalled(path)
			if err != nil || !installed {
				t.Fatalf("IsHookInstalled() = (%v, %v), want (true, nil)", installed, err)
			}
			if len(tc.mustAbsent) > 0 {
				data, _ := os.ReadFile(path)
				for _, bad := range tc.mustAbsent {
					if strings.Contains(string(data), bad) {
						t.Fatalf("file should not contain %s:\n%s", bad, data)
					}
				}
			}
			msg, err := ag.ParseHook(strings.NewReader(tc.payload))
			if err != nil {
				t.Fatalf("ParseHook() error: %v", err)
			}
			if msg.Event != tc.wantEvent || msg.Agent != tc.wantAgent {
				t.Fatalf("ParseHook() = (%q, %q), want (%q, %q)", msg.Agent, msg.Event, tc.wantAgent, tc.wantEvent)
			}
			if err := ag.Uninstall(path); err != nil {
				t.Fatalf("Uninstall() error: %v", err)
			}
			installed, err = ag.IsHookInstalled(path)
			if err != nil || installed {
				t.Fatalf("after Uninstall IsHookInstalled() = (%v, %v), want (false, nil)", installed, err)
			}
		})
	}
}
