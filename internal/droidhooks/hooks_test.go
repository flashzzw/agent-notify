package droidhooks_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/flashzzw/agent-notify/internal/droidhooks"
	"github.com/flashzzw/agent-notify/internal/hookinstall"
)

func TestInstallRootEventsTurnEventAndUninstall(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".factory", "hooks.json")
	if err := droidhooks.Install(path, "/bin/agent-notify", hookinstall.Options{TurnEvents: true}); err != nil {
		t.Fatalf("Install() error = %v", err)
	}
	installed, err := droidhooks.IsInstalled(path)
	if err != nil || !installed {
		t.Fatalf("IsInstalled() = (%v, %v), want (true, nil)", installed, err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var root map[string]any
	if err := json.Unmarshal(raw, &root); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if _, hasHooksWrapper := root["hooks"]; hasHooksWrapper {
		t.Fatalf("Droid hooks.json events must be top-level, not wrapped under hooks: %s", raw)
	}
	for _, ev := range []string{"Notification", "Stop", "SubagentStop", "UserPromptSubmit"} {
		if _, ok := root[ev]; !ok {
			t.Fatalf("missing root event %s: %s", ev, raw)
		}
	}

	// 关闭 TurnEvents 后重装应移除 UserPromptSubmit
	if err := droidhooks.Install(path, "/bin/agent-notify", hookinstall.Options{TurnEvents: false}); err != nil {
		t.Fatalf("re-Install() error = %v", err)
	}
	raw, _ = os.ReadFile(path)
	if strings.Contains(string(raw), `"UserPromptSubmit"`) {
		t.Fatalf("UserPromptSubmit should be removed: %s", raw)
	}

	// 空文件卸载自动删除
	if err := droidhooks.Uninstall(path); err != nil {
		t.Fatalf("Uninstall() error = %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("empty hooks.json should be removed, stat err = %v", err)
	}
}

func TestUninstallPreservesHooksDisabledAndUserEvents(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hooks.json")
	seed := `{"hooksDisabled":false,"PreToolUse":[{"matcher":"Execute","hooks":[{"type":"command","command":"echo audit"}]}],"SessionStart":[{"hooks":[{"type":"command","command":"/old handle-droid-hook"}]}]}`
	if err := os.WriteFile(path, []byte(seed), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := droidhooks.Install(path, "/new/agent-notify", hookinstall.Options{}); err != nil {
		t.Fatalf("Install() error = %v", err)
	}
	raw, _ := os.ReadFile(path)
	if strings.Contains(string(raw), `"SessionStart"`) {
		t.Fatalf("legacy SessionStart should be removed: %s", raw)
	}
	if err := droidhooks.Uninstall(path); err != nil {
		t.Fatalf("Uninstall() error = %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("file with user keys should be preserved: %v", err)
	}
	if !strings.Contains(string(raw), `"hooksDisabled": false`) || !strings.Contains(string(raw), "echo audit") || strings.Contains(string(raw), "handle-droid-hook") {
		t.Fatalf("unexpected content after Uninstall: %s", raw)
	}
}

func TestParseMessage(t *testing.T) {
	cases := []struct {
		name      string
		input     string
		wantEvent string
		wantBody  string
		wantErr   bool
	}{
		{
			name:      "permission_prompt",
			input:     `{"hook_event_name":"Notification","session_id":"d1","cwd":"/p","notification_type":"permission_prompt","message":"Droid needs your permission"}`,
			wantEvent: "permission_required",
			wantBody:  "Droid needs your permission",
		},
		{
			name:      "elicitation_dialog",
			input:     `{"hook_event_name":"Notification","session_id":"d2","cwd":"/p","notification_type":"elicitation_dialog","message":"Choose deployment environment"}`,
			wantEvent: "input_required",
			wantBody:  "Choose deployment environment",
		},
		{
			name:      "legacy idle_prompt waiting for input",
			input:     `{"hook_event_name":"Notification","session_id":"d3","cwd":"/p","notification_type":"idle_prompt","message":"Droid is waiting for your input"}`,
			wantEvent: "input_required",
			wantBody:  "等待您的操作",
		},
		{
			name:      "modern idle_prompt user stopped turn",
			input:     `{"hook_event_name":"Notification","session_id":"d4","cwd":"/p","notification_type":"idle_prompt","message":"User interrupted the turn"}`,
			wantEvent: "run_interrupted",
			wantBody:  "User interrupted the turn",
		},
		{
			name:    "auth_success silently ignored via error",
			input:   `{"hook_event_name":"Notification","session_id":"d5","cwd":"/p","notification_type":"auth_success","message":"Authentication successful"}`,
			wantErr: true,
		},
		{
			name:      "Stop",
			input:     `{"hook_event_name":"Stop","session_id":"d6","cwd":"/p"}`,
			wantEvent: "run_completed",
		},
		{
			name:      "SubagentStop with task_name and task_result",
			input:     `{"hook_event_name":"SubagentStop","session_id":"d7","cwd":"/p","task_name":"code-review","task_result":"发现 0 个阻塞问题"}`,
			wantEvent: "subagent_completed",
			wantBody:  "code-review",
		},
		{
			name:      "SubagentStop with object task_error",
			input:     `{"hook_event_name":"SubagentStop","session_id":"d8","cwd":"/p","task_name":"lint","task_error":{"message":"timeout"}}`,
			wantEvent: "subagent_completed",
			wantBody:  "timeout",
		},
		{
			name:      "UserPromptSubmit",
			input:     `{"hook_event_name":"UserPromptSubmit","session_id":"d9","cwd":"/p"}`,
			wantEvent: "turn_started",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			msg, err := droidhooks.ParseMessage(strings.NewReader(tc.input))
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got %+v", msg)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseMessage() error = %v", err)
			}
			if msg.Agent != "droid" || msg.Event != tc.wantEvent {
				t.Fatalf("got (%q, %q), want (droid, %q)", msg.Agent, msg.Event, tc.wantEvent)
			}
			if tc.wantBody != "" && !strings.Contains(msg.Body, tc.wantBody) {
				t.Fatalf("Body = %q, want substring %q", msg.Body, tc.wantBody)
			}
		})
	}
}
