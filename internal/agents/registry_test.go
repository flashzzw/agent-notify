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
