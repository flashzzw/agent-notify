package antigravityhooks_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/flashzzw/agent-notify/internal/antigravityhooks"
	"github.com/flashzzw/agent-notify/internal/hookinstall"
)

func TestInstallFlatStopMatcherPreToolUseAndPreserveSiblingGroup(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hooks.json")
	seed := `{
  "my-linter-hook": {
    "PostToolUse": [
      {"matcher": "run_command", "hooks": [{"type": "command", "command": "./scripts/lint.sh"}]}
    ]
  }
}`
	if err := os.WriteFile(path, []byte(seed), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := antigravityhooks.Install(path, "/old/agent-notify", hookinstall.Options{}); err != nil {
		t.Fatalf("Install() error = %v", err)
	}
	installed, err := antigravityhooks.IsInstalled(path)
	if err != nil || !installed {
		t.Fatalf("IsInstalled() = (%v, %v), want (true, nil)", installed, err)
	}

	// 验证 Stop 为扁平 handler 数组、PreToolUse 带 ask_question matcher
	raw, _ := os.ReadFile(path)
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("invalid json: %v\n%s", err, raw)
	}
	group := doc["agent-notify"].(map[string]any)
	stopArr := group["Stop"].([]any)
	stopEntry := stopArr[0].(map[string]any)
	if _, wrapped := stopEntry["hooks"]; wrapped {
		t.Fatalf("Stop entry must be flat handler, got %#v", stopEntry)
	}
	if stopEntry["type"] != "command" || !strings.Contains(stopEntry["command"].(string), "handle-antigravity-hook") {
		t.Fatalf("unexpected flat Stop entry: %#v", stopEntry)
	}
	preArr := group["PreToolUse"].([]any)
	preEntry := preArr[0].(map[string]any)
	if preEntry["matcher"] != "ask_question" {
		t.Fatalf("PreToolUse matcher = %v, want ask_question", preEntry["matcher"])
	}

	// 二进制路径变更后重装应同步两条命令且不重复追加
	if err := antigravityhooks.Install(path, "/new/agent-notify", hookinstall.Options{ConfigPath: "/cfg/notify.yaml"}); err != nil {
		t.Fatalf("re-Install() error = %v", err)
	}
	raw, _ = os.ReadFile(path)
	if strings.Contains(string(raw), "/old/agent-notify") {
		t.Fatalf("old binary path leaked after sync: %s", raw)
	}
	if strings.Count(string(raw), `\"/new/agent-notify\" handle-antigravity-hook --config \"/cfg/notify.yaml\"`) != 2 {
		t.Fatalf("expected exactly 2 synced commands:\n%s", raw)
	}

	// 卸载：保留 my-linter-hook，移除 agent-notify 组
	if err := antigravityhooks.Uninstall(path); err != nil {
		t.Fatalf("Uninstall() error = %v", err)
	}
	installed, err = antigravityhooks.IsInstalled(path)
	if err != nil || installed {
		t.Fatalf("after Uninstall IsInstalled() = (%v, %v), want (false, nil)", installed, err)
	}
	raw, err = os.ReadFile(path)
	if err != nil {
		t.Fatalf("file with sibling group should remain: %v", err)
	}
	if !strings.Contains(string(raw), "my-linter-hook") || strings.Contains(string(raw), "agent-notify") {
		t.Fatalf("unexpected content after Uninstall: %s", raw)
	}
}

func TestUninstallRemovesEmptyFileWhenNoOtherGroups(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hooks.json")
	if err := antigravityhooks.Install(path, "/bin/agent-notify", hookinstall.Options{}); err != nil {
		t.Fatal(err)
	}
	if err := antigravityhooks.Uninstall(path); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("empty hooks.json should be removed, stat err = %v", err)
	}
}

func TestParseMessageAndHookReply(t *testing.T) {
	cases := []struct {
		name          string
		input         string
		wantEvent     string
		wantWorkspace string
		wantModel     string
		wantBody      string
		wantReply     string
		wantErr       bool
	}{
		{
			name:          "Stop NO_TOOL_CALL -> run_completed",
			input:         `{"hookEventName":"Stop","conversationId":"c1","cwd":"/ws/proj","modelName":"gemini-3.6-flash-medium","terminationReason":"NO_TOOL_CALL","finalModelOutput":"修改已完成"}`,
			wantEvent:     "run_completed",
			wantWorkspace: "/ws/proj",
			wantModel:     "gemini-3.6-flash-medium",
			wantBody:      "修改已完成",
			wantReply:     "{}\n",
		},
		{
			name:          "Stop ERROR -> run_failed with workspacePaths fallback",
			input:         `{"hookEventName":"Stop","conversationId":"c2","workspacePaths":["/ws/fallback"],"modelName":"gemini-3.6-pro","terminationReason":"ERROR","error":"model timeout"}`,
			wantEvent:     "run_failed",
			wantWorkspace: "/ws/fallback",
			wantModel:     "gemini-3.6-pro",
			wantBody:      "model timeout",
			wantReply:     "{}\n",
		},
		{
			name:          "Stop MAX_INVOCATIONS -> run_failed",
			input:         `{"hookEventName":"Stop","conversationId":"c3","cwd":"/ws/proj","terminationReason":"MAX_INVOCATIONS"}`,
			wantEvent:     "run_failed",
			wantWorkspace: "/ws/proj",
			wantBody:      "最大调用次数",
			wantReply:     "{}\n",
		},
		{
			name:          "Stop USER_CANCELED -> run_interrupted",
			input:         `{"hookEventName":"Stop","conversationId":"c4","cwd":"/ws/proj","terminationReason":"USER_CANCELED"}`,
			wantEvent:     "run_interrupted",
			wantWorkspace: "/ws/proj",
			wantReply:     "{}\n",
		},
		{
			name:          "PreToolUse ask_question -> input_required",
			input:         `{"hookEventName":"PreToolUse","conversationId":"c5","cwd":"/ws/proj","modelName":"gemini-3.6-flash","toolCall":{"id":"t1","name":"ask_question","args":{"questions":[{"question":"选择目标分支？"}]}}}`,
			wantEvent:     "input_required",
			wantWorkspace: "/ws/proj",
			wantModel:     "gemini-3.6-flash",
			wantBody:      "选择目标分支？",
			wantReply:     "{\"decision\":\"allow\"}\n",
		},
		{
			name:      "PreToolUse non-question tool skipped but reply still allows",
			input:     `{"hookEventName":"PreToolUse","conversationId":"c6","toolCall":{"id":"t2","name":"run_command"}}`,
			wantReply: "{\"decision\":\"allow\"}\n",
			wantErr:   true,
		},
		{
			name:          "Stop object error -> run_failed without decode failure",
			input:         `{"hookEventName":"Stop","conversationId":"c2b","cwd":"/ws/proj","terminationReason":"ERROR","error":{"message":"quota exceeded","code":429}}`,
			wantEvent:     "run_failed",
			wantWorkspace: "/ws/proj",
			wantBody:      "quota exceeded",
			wantReply:     "{}\n",
		},
		{
			name:          "Stop opaque object error -> run_failed",
			input:         `{"hookEventName":"Stop","conversationId":"c2c","cwd":"/ws/proj","terminationReason":"NO_TOOL_CALL","error":{"code":503}}`,
			wantEvent:     "run_failed",
			wantWorkspace: "/ws/proj",
			wantBody:      "503",
			wantReply:     "{}\n",
		},
		{
			name:      "truncated PreToolUse JSON still emits allow reply",
			input:     `{"hookEventName":"PreToolUse","conversationId":"c7","toolCall":{"name":"ask_question","args":{"blob":"` + strings.Repeat("a", 256),
			wantReply: "{\"decision\":\"allow\"}\n",
			wantErr:   true,
		},
		{
			name:      "invalid JSON still returns safe empty reply",
			input:     `{not json`,
			wantReply: "{}\n",
			wantErr:   true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := antigravityhooks.HookReply([]byte(tc.input)); got != tc.wantReply {
				t.Fatalf("HookReply() = %q, want %q", got, tc.wantReply)
			}
			msg, err := antigravityhooks.ParseMessage(strings.NewReader(tc.input))
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got %+v", msg)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseMessage() error = %v", err)
			}
			if msg.Agent != "antigravity" || msg.Event != tc.wantEvent {
				t.Fatalf("got (%q, %q), want (antigravity, %q)", msg.Agent, msg.Event, tc.wantEvent)
			}
			if tc.wantWorkspace != "" && msg.Workspace != tc.wantWorkspace {
				t.Fatalf("Workspace = %q, want %q", msg.Workspace, tc.wantWorkspace)
			}
			if tc.wantModel != "" && msg.Model != tc.wantModel {
				t.Fatalf("Model = %q, want %q", msg.Model, tc.wantModel)
			}
			if tc.wantBody != "" && !strings.Contains(msg.Body, tc.wantBody) {
				t.Fatalf("Body = %q, want substring %q", msg.Body, tc.wantBody)
			}
		})
	}
}
