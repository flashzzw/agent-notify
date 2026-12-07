package zcodehooks_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/flashzzw/agent-notify/internal/hookinstall"
	"github.com/flashzzw/agent-notify/internal/zcodehooks"
)

func TestInstallSyncTurnEventsAndUninstallPreservesEnabled(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	seed := `{
  "mcp": {"servers": {"demo": true}},
  "hooks": {
    "enabled": false,
    "Stop": [{"hooks": [{"type": "command", "command": "echo flat-user"}]}],
    "events": {
      "SessionStart": [{"hooks": [{"type": "command", "command": "/old/bin handle-zcode-hook"}]}],
      "Stop": [{"hooks": [{"type": "command", "command": "echo nested-user"}]}]
    }
  }
}`
	if err := os.WriteFile(path, []byte(seed), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := zcodehooks.Install(path, "/new/bin/agent-notify", hookinstall.Options{TurnEvents: true}); err != nil {
		t.Fatalf("Install() error = %v", err)
	}
	installed, err := zcodehooks.IsInstalled(path)
	if err != nil || !installed {
		t.Fatalf("IsInstalled() = (%v, %v), want (true, nil)", installed, err)
	}

	var parsed map[string]any
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("invalid json: %v\n%s", err, raw)
	}
	hooksObj := parsed["hooks"].(map[string]any)
	if hooksObj["enabled"] != true {
		t.Fatalf("hooks.enabled = %v, want true", hooksObj["enabled"])
	}
	if _, flatLeft := hooksObj["Stop"]; flatLeft {
		t.Fatalf("legacy flat hooks.Stop should have been migrated into hooks.events: %s", raw)
	}
	eventsObj := hooksObj["events"].(map[string]any)
	if _, hasSessionStart := eventsObj["SessionStart"]; hasSessionStart {
		t.Fatalf("legacy SessionStart should have been removed: %s", raw)
	}
	for _, want := range []string{"PermissionRequest", "PostToolUseFailure", "Stop", "UserPromptSubmit"} {
		if _, ok := eventsObj[want]; !ok {
			t.Fatalf("missing event %s in hooks.events: %s", want, raw)
		}
	}
	if !strings.Contains(string(raw), "echo flat-user") || !strings.Contains(string(raw), "echo nested-user") {
		t.Fatalf("user hooks lost after migration: %s", raw)
	}

	// 关闭 TurnEvents 后重装应摘除 UserPromptSubmit
	if err := zcodehooks.Install(path, "/new/bin/agent-notify", hookinstall.Options{TurnEvents: false}); err != nil {
		t.Fatalf("re-Install() error = %v", err)
	}
	raw, _ = os.ReadFile(path)
	if strings.Contains(string(raw), `"UserPromptSubmit"`) {
		t.Fatalf("UserPromptSubmit should be removed when TurnEvents=false: %s", raw)
	}

	// 卸载：只摘除本工具 hook，保留 mcp、用户自定义事件与 hooks.enabled
	if err := zcodehooks.Uninstall(path); err != nil {
		t.Fatalf("Uninstall() error = %v", err)
	}
	installed, err = zcodehooks.IsInstalled(path)
	if err != nil || installed {
		t.Fatalf("after Uninstall IsInstalled() = (%v, %v), want (false, nil)", installed, err)
	}
	raw, _ = os.ReadFile(path)
	if strings.Contains(string(raw), "handle-zcode-hook") {
		t.Fatalf("managed hook leaked after Uninstall: %s", raw)
	}
	for _, keep := range []string{`"mcp"`, `"enabled": true`, "echo flat-user", "echo nested-user"} {
		if !strings.Contains(string(raw), keep) {
			t.Fatalf("Uninstall should preserve %s:\n%s", keep, raw)
		}
	}
}

func TestInstallRejectsUnknownStrictKeyAndCorruptEnabled(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
	}{
		{
			name: "unknown top-level key under hooks",
			body: `{"hooks":{"enabled":true,"UnknownKey":[]}}`,
			want: "UnknownKey",
		},
		{
			name: "unknown event key inside hooks.events",
			body: `{"hooks":{"enabled":true,"events":{"BogusEvent":[]}}}`,
			want: "BogusEvent",
		},
		{
			name: "non-boolean hooks.enabled",
			body: `{"hooks":{"enabled":"yes","events":{}}}`,
			want: "hooks.enabled",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.json")
			if err := os.WriteFile(path, []byte(tc.body), 0o644); err != nil {
				t.Fatal(err)
			}
			err := zcodehooks.Install(path, "/bin/agent-notify", hookinstall.Options{})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Install() err = %v, want substring %q", err, tc.want)
			}
			got, _ := os.ReadFile(path)
			if string(got) != tc.body {
				t.Fatalf("file modified on rejected install:\n got: %s\nwant: %s", got, tc.body)
			}
		})
	}
}

func TestInstallMigratesEmptyFlatArrayWithoutNullAndDeduplicates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	seed := `{
  "hooks": {
    "PreToolUse": [],
    "Stop": [{"hooks": [{"type": "command", "command": "echo dup"}]}],
    "events": {
      "Stop": [{"hooks":[{"type":"command","command":"echo dup"}]}]
    }
  }
}`
	if err := os.WriteFile(path, []byte(seed), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := zcodehooks.Install(path, "/bin/agent-notify", hookinstall.Options{}); err != nil {
		t.Fatalf("Install() error = %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), `"PreToolUse": null`) {
		t.Fatalf("empty flat array migrated as null instead of []:\n%s", raw)
	}
	if !strings.Contains(string(raw), `"PreToolUse": []`) {
		t.Fatalf("expected PreToolUse to remain empty array []:\n%s", raw)
	}
	if strings.Count(string(raw), "echo dup") != 1 {
		t.Fatalf("duplicate hook entry should be deduplicated during migration:\n%s", raw)
	}
}

func TestParseMessage(t *testing.T) {
	cases := []struct {
		name      string
		input     string
		wantEvent string
		wantTool  string
		wantBody  string
		wantErr   bool
	}{
		{
			name:      "PermissionRequest snake_case",
			input:     `{"hook_event_name":"PermissionRequest","session_id":"s1","cwd":"/work/p","tool_name":"Bash"}`,
			wantEvent: "permission_required",
			wantTool:  "Bash",
			wantBody:  "Bash",
		},
		{
			name:      "PostToolUseFailure camelCase maps to tool_failed",
			input:     `{"hookEventName":"PostToolUseFailure","sessionId":"s2","cwd":"/work/p","toolName":"Read","toolResponse":{"error":"file not found"}}`,
			wantEvent: "tool_failed",
			wantTool:  "Read",
			wantBody:  "file not found",
		},
		{
			name:      "PostToolUseFailure lenient non-object toolResponse",
			input:     `{"hookEventName":"PostToolUseFailure","sessionId":"s2b","cwd":"/work/p","toolName":"Bash","toolResponse":"raw string"}`,
			wantEvent: "tool_failed",
			wantTool:  "Bash",
			wantBody:  "Bash",
		},
		{
			name:      "PostToolUseFailure snake_case error_message fallback",
			input:     `{"hook_event_name":"PostToolUseFailure","session_id":"s2c","cwd":"/work/p","tool_name":"Bash","error_message":"command timed out"}`,
			wantEvent: "tool_failed",
			wantTool:  "Bash",
			wantBody:  "command timed out",
		},
		{
			name:      "Stop with assistant summary",
			input:     `{"hookEventName":"Stop","sessionId":"s3","cwd":"/work/p","last_assistant_message":"全部检查通过"}`,
			wantEvent: "run_completed",
			wantBody:  "全部检查通过",
		},
		{
			name:      "UserPromptSubmit turn_started",
			input:     `{"hook_event_name":"UserPromptSubmit","session_id":"s4","cwd":"/work/p"}`,
			wantEvent: "turn_started",
		},
		{
			name:      "SessionStart legacy",
			input:     `{"hook_event_name":"SessionStart","session_id":"s0","cwd":"/work/p"}`,
			wantEvent: "session_start",
		},
		{
			name:    "unsupported event",
			input:   `{"hook_event_name":"PreToolUse"}`,
			wantErr: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			msg, err := zcodehooks.ParseMessage(strings.NewReader(tc.input))
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got %+v", msg)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseMessage() error = %v", err)
			}
			if msg.Agent != "zcode" || msg.Event != tc.wantEvent {
				t.Fatalf("got (%q, %q), want (zcode, %q)", msg.Agent, msg.Event, tc.wantEvent)
			}
			if tc.wantTool != "" && msg.Tool != tc.wantTool {
				t.Fatalf("Tool = %q, want %q", msg.Tool, tc.wantTool)
			}
			if tc.wantBody != "" && !strings.Contains(msg.Body, tc.wantBody) {
				t.Fatalf("Body = %q, want substring %q", msg.Body, tc.wantBody)
			}
		})
	}
}
