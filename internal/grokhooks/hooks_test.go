package grokhooks_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/flashzzw/agent-notify/internal/grokhooks"
	"github.com/flashzzw/agent-notify/internal/hookinstall"
)

func TestInstallAndUninstallRemovesEmptyDedicatedFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hooks", "agent-notify.json")
	if err := grokhooks.Install(path, "/bin/agent-notify", hookinstall.Options{}); err != nil {
		t.Fatalf("Install() error = %v", err)
	}
	installed, err := grokhooks.IsInstalled(path)
	if err != nil || !installed {
		t.Fatalf("IsInstalled() = (%v, %v), want (true, nil)", installed, err)
	}
	raw, _ := os.ReadFile(path)
	for _, ev := range []string{`"Notification"`, `"Stop"`, `"StopFailure"`, `"PostToolUseFailure"`} {
		if !strings.Contains(string(raw), ev) {
			t.Fatalf("missing event %s in %s", ev, raw)
		}
	}

	if err := grokhooks.Uninstall(path); err != nil {
		t.Fatalf("Uninstall() error = %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("dedicated empty file should be removed on Uninstall, stat err = %v", err)
	}
}

func TestUninstallPreservesTopLevelUserKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agent-notify.json")
	seed := `{"$schema":"https://example.com/hooks.schema.json","hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"/old handle-grok-hook"}]}]}}`
	if err := os.WriteFile(path, []byte(seed), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := grokhooks.Install(path, "/new/agent-notify", hookinstall.Options{}); err != nil {
		t.Fatalf("Install() error = %v", err)
	}
	raw, _ := os.ReadFile(path)
	if strings.Contains(string(raw), `"SessionStart"`) {
		t.Fatalf("legacy SessionStart should be removed: %s", raw)
	}
	if err := grokhooks.Uninstall(path); err != nil {
		t.Fatalf("Uninstall() error = %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("file with user $schema should be preserved: %v", err)
	}
	if !strings.Contains(string(raw), `"$schema"`) || strings.Contains(string(raw), `"hooks"`) {
		t.Fatalf("unexpected content after Uninstall: %s", raw)
	}
}

func TestParseMessage(t *testing.T) {
	cases := []struct {
		name          string
		input         string
		wantEvent     string
		wantWorkspace string
		wantTool      string
		wantBody      string
		wantErr       bool
	}{
		{
			name:          "permission_prompt notification",
			input:         `{"hookEventName":"notification","sessionId":"g1","cwd":"/w/app","toolName":"run_terminal_command","message":"Permission required to run shell command","notificationType":"permission_prompt"}`,
			wantEvent:     "permission_required",
			wantWorkspace: "/w/app",
			wantTool:      "run_terminal_command",
			wantBody:      "run_terminal_command",
		},
		{
			name:          "ordinary word permission granted without notificationType maps to input_required not permission_required",
			input:         `{"hookEventName":"notification","sessionId":"g2","workspaceRoot":"/w/root","message":"permission granted for read"}`,
			wantEvent:     "input_required",
			wantWorkspace: "/w/root",
			wantBody:      "permission granted",
		},
		{
			name:    "non-allowlist notificationType like auth_success or permission_granted is rejected",
			input:   `{"hookEventName":"notification","sessionId":"g2b","workspaceRoot":"/w/root","message":"permission granted for read","notificationType":"permission_granted"}`,
			wantErr: true,
		},
		{
			name:    "auth_success notificationType is rejected",
			input:   `{"hookEventName":"notification","sessionId":"g2c","workspaceRoot":"/w/root","message":"Authentication successful","notificationType":"auth_success"}`,
			wantErr: true,
		},
		{
			name:          "idle notification without notificationType",
			input:         `{"hookEventName":"notification","sessionId":"g3","workspaceRoot":"/w/root","message":"Grok is waiting for your input"}`,
			wantEvent:     "input_required",
			wantWorkspace: "/w/root",
			wantBody:      "提示:",
		},
		{
			name:    "empty notification rejected",
			input:   `{"hookEventName":"notification","sessionId":"g4"}`,
			wantErr: true,
		},
		{
			name:          "stop",
			input:         `{"hookEventName":"stop","sessionId":"g5","cwd":"/w/app"}`,
			wantEvent:     "run_completed",
			wantWorkspace: "/w/app",
		},
		{
			name:          "stop_failure maps to run_failed",
			input:         `{"hookEventName":"stop_failure","sessionId":"g6","cwd":"/w/app","errorMessage":"API rate limit exceeded"}`,
			wantEvent:     "run_failed",
			wantWorkspace: "/w/app",
			wantBody:      "API rate limit exceeded",
		},
		{
			name:          "stop_failure snake_case error_message fallback",
			input:         `{"hook_event_name":"stop_failure","session_id":"g6b","cwd":"/w/app","error_message":"gateway 502"}`,
			wantEvent:     "run_failed",
			wantWorkspace: "/w/app",
			wantBody:      "gateway 502",
		},
		{
			name:          "post_tool_use_failure maps to tool_failed",
			input:         `{"hookEventName":"post_tool_use_failure","sessionId":"g7","cwd":"/w/app","toolName":"run_terminal_command","toolResponse":{"error":"exit code 1"}}`,
			wantEvent:     "tool_failed",
			wantWorkspace: "/w/app",
			wantTool:      "run_terminal_command",
			wantBody:      "exit code 1",
		},
		{
			name:    "unsubscribed user_prompt_submit rejected",
			input:   `{"hookEventName":"user_prompt_submit","sessionId":"g8","cwd":"/w/app"}`,
			wantErr: true,
		},
		{
			name:          "PascalCase SessionStart",
			input:         `{"hook_event_name":"SessionStart","session_id":"g0","cwd":"/w/app"}`,
			wantEvent:     "session_start",
			wantWorkspace: "/w/app",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			msg, err := grokhooks.ParseMessage(strings.NewReader(tc.input))
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got %+v", msg)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseMessage() error = %v", err)
			}
			if msg.Agent != "grok" || msg.Event != tc.wantEvent {
				t.Fatalf("got (%q, %q), want (grok, %q)", msg.Agent, msg.Event, tc.wantEvent)
			}
			if tc.wantWorkspace != "" && msg.Workspace != tc.wantWorkspace {
				t.Fatalf("Workspace = %q, want %q", msg.Workspace, tc.wantWorkspace)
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

func TestParseMessagePureDomainDetailAndHintTruncation(t *testing.T) {
	// 无错误文本的 stop_failure / post_tool_use_failure 必须保留 Detail 为空串（避免硬编码中文污染 magpie 线协议）。
	for _, ev := range []string{"stop_failure", "post_tool_use_failure"} {
		msg, err := grokhooks.ParseMessage(strings.NewReader(`{"hookEventName":"` + ev + `","sessionId":"s","cwd":"/w"}`))
		if err != nil {
			t.Fatalf("%s error: %v", ev, err)
		}
		if msg.Detail != "" {
			t.Fatalf("%s Detail = %q, want empty string", ev, msg.Detail)
		}
		if strings.TrimSpace(msg.Body) == "" {
			t.Fatalf("%s Body should still carry local fallback text", ev)
		}
	}

	// 前缀剥离后的超长输入提示同样必须截断至 100 runes 以内。
	longHint := "Grok is waiting for your input: " + strings.Repeat("请确认", 60)
	msg, err := grokhooks.ParseMessage(strings.NewReader(`{"hookEventName":"notification","sessionId":"s","notificationType":"idle_prompt","message":"` + longHint + `"}`))
	if err != nil {
		t.Fatalf("notification error: %v", err)
	}
	if len([]rune(msg.Detail)) > 100 {
		t.Fatalf("stripped input hint was not truncated: len=%d (%q)", len([]rune(msg.Detail)), msg.Detail)
	}
}
