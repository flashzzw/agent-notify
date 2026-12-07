package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/flashzzw/agent-notify/internal/config"
	"github.com/flashzzw/agent-notify/internal/notify"
	"github.com/flashzzw/agent-notify/internal/state"
	"github.com/flashzzw/agent-notify/internal/testutil"
)

func runCLI(t *testing.T, path, input string, args ...string) (string, error) {
	t.Helper()
	var out, stderr bytes.Buffer
	args = append([]string{"--config", path}, args...)
	err := Run(context.Background(), args, strings.NewReader(input), &out, &stderr)
	return out.String() + stderr.String(), err
}

func TestInstallHookSendsOnceAndUninstallPreservesUserSettings(t *testing.T) {
	testutil.IsolateHome(t)
	var received atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
		}
		if payload["msgtype"] != "text" {
			t.Errorf("unexpected payload: %#v", payload)
		}
		received.Add(1)
		_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok"}`))
	}))
	defer server.Close()
	for _, id := range []string{"claude", "codex", "omo"} {
		t.Run(id, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "notify.yaml")
			settings := filepath.Join(dir, "settings.json")
			original := `{"theme":"user-theme","hooks":{"Stop":[{"hooks":[{"type":"command","command":"user-handler"}]}]},"plugin":["oh-my-opencode"]}`
			if id == "omo" {
				settings = filepath.Join(dir, "agent-notify.ts")
			} else if err := os.WriteFile(settings, []byte(original), 0600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("AGENT_NOTIFY_WECOM_WEBHOOK", server.URL)
			if out, err := runCLI(t, path, "", "install", "--agent", id, "--settings", settings, "--channels", "wechat-work", "--events", "run_completed"); err != nil {
				t.Fatalf("install: %v %s", err, out)
			}
			hook, payload := "handle-"+id+"-hook", `{"hook_event_name":"Stop","session_id":"example","cwd":"/project"}`
			if id == "omo" {
				payload = `{"event":"run_completed","session_id":"example","cwd":"/project"}`
			}
			before := received.Load()
			for i := 0; i < 2; i++ {
				if out, err := runCLI(t, path, payload, hook); err != nil || out != "" {
					t.Fatalf("hook: %v %s", err, out)
				}
			}
			if got := received.Load() - before; got != 1 {
				t.Fatalf("received %d messages; want one", got)
			}
			if out, err := runCLI(t, path, "", "uninstall", "--agent", id); err != nil {
				t.Fatalf("uninstall: %v %s", err, out)
			}
			data, _ := os.ReadFile(settings)
			if id == "omo" {
				if _, err := os.Stat(settings); err == nil {
					t.Fatalf("OMO extension was not removed")
				}
			} else if !strings.Contains(string(data), "user-handler") || !strings.Contains(string(data), "oh-my-opencode") || strings.Contains(string(data), "handle-"+id+"-hook") {
				t.Fatalf("user settings changed: %s", data)
			}
			if _, err := runCLI(t, path, payload, hook); err != nil {
				t.Fatal(err)
			}
			if received.Load()-before != 1 {
				t.Fatal("disabled integration still sends")
			}
		})
	}
}

func TestConfigShowRedactsWebhookAndHookFailureIsSilent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	cfg := config.Default()
	_, n, _ := cfg.Target("claude")
	n.Channels.WechatWork.WebhookURL = "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=never-print-me"
	if err := config.Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	out, err := runCLI(t, path, "", "config", "show")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "never-print-me") {
		t.Fatal("secret exposed")
	}
	if err := os.WriteFile(path, []byte("invalid: [yaml"), 0600); err != nil {
		t.Fatal(err)
	}
	out, err = runCLI(t, path, "{}", "handle-codex-hook")
	if err != nil || out != "" {
		t.Fatalf("hook error broke caller: %v %s", err, out)
	}
	log, _ := os.ReadFile(filepath.Join(filepath.Dir(path), "agent-notify.log"))
	if len(log) == 0 {
		t.Fatal("failure was not observable")
	}
}

func TestConfigShowRedactsNestedLegacySecrets(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	data := `legacy_keys:
  webhook_url: https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=map-secret
token_history:
  - array-secret
preferences:
  theme: visible-theme
`
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	out, err := runCLI(t, path, "", "config", "show")
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"map-secret", "array-secret"} {
		if strings.Contains(out, secret) {
			t.Fatal("config show exposed a nested credential")
		}
	}
	if !strings.Contains(out, "visible-theme") {
		t.Fatal("config show hid a non-sensitive setting")
	}
}

// magpie 转发的整条 CLI 路径：install --magpie 订阅回合开始并开启转发，
// hook 把事件交给插件且不向 stdout 输出，test magpie 与 doctor 可用，
// 重装不关转发，--magpie=false 才关并摘掉回合开始订阅。
func TestInstallWithMagpieForwardsHookEventsToPlugin(t *testing.T) {
	testutil.IsolateHome(t)
	original := locateWindowsEndpointFile
	locateWindowsEndpointFile = func(context.Context) (string, error) { return "", os.ErrNotExist }
	t.Cleanup(func() { locateWindowsEndpointFile = original })

	const token = "9999999999999999999999999999999999999999999999999999999999999999"
	var events []map[string]any
	plugin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/event" || r.Header.Get("x-agent-notify-token") != token {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var event map[string]any
		if err := json.NewDecoder(r.Body).Decode(&event); err != nil {
			t.Error(err)
		}
		events = append(events, event)
		w.WriteHeader(http.StatusAccepted)
	}))
	defer plugin.Close()
	_, portText, _ := net.SplitHostPort(plugin.Listener.Addr().String())
	port, _ := strconv.Atoi(portText)

	dir := t.TempDir()
	path := filepath.Join(dir, "notify.yaml")
	settings := filepath.Join(dir, "settings.json")
	endpoint := filepath.Join(dir, "magpie-endpoint.json")
	data, _ := json.Marshal(map[string]any{"port": port, "token": token})
	if err := os.WriteFile(endpoint, data, 0600); err != nil {
		t.Fatal(err)
	}
	cfg := config.Default()
	cfg.Magpie.EndpointFile = endpoint
	if err := config.Save(path, cfg); err != nil {
		t.Fatal(err)
	}

	// 转发模式不要求 --channels。
	if out, err := runCLI(t, path, "", "install", "--agent", "claude", "--settings", settings, "--magpie"); err != nil {
		t.Fatalf("install --magpie: %v %s", err, out)
	}
	installed, _ := os.ReadFile(settings)
	if !strings.Contains(string(installed), `"UserPromptSubmit"`) {
		t.Fatalf("turn start not subscribed: %s", installed)
	}

	for _, payload := range []string{
		`{"hook_event_name":"UserPromptSubmit","session_id":"s1","cwd":"/project","prompt":"机密提问"}`,
		`{"hook_event_name":"Stop","session_id":"s1","cwd":"/project","last_assistant_message":"改好了"}`,
		`{"hook_event_name":"PostToolUseFailure","session_id":"s1","cwd":"/project","tool_name":"Bash","error":"Exit code 1"}`,
	} {
		// UserPromptSubmit 的 stdout 会被 Claude 注入上下文：hook 不得输出任何内容。
		if out, err := runCLI(t, path, payload, "handle-claude-hook"); err != nil || out != "" {
			t.Fatalf("hook: %v %q", err, out)
		}
	}
	if len(events) != 3 {
		t.Fatalf("plugin received %d events; want 3: %v", len(events), events)
	}
	if events[0]["event"] != "turn_started" || events[1]["event"] != "run_completed" || events[2]["event"] != "tool_failed" {
		t.Fatalf("unexpected events: %v", events)
	}
	if text, _ := events[0]["text"].(string); text != "" {
		t.Fatalf("prompt text must not be forwarded: %q", text)
	}
	if events[1]["text"] != "改好了" || events[1]["agent"] != "claude" || events[2]["tool"] != "Bash" {
		t.Fatalf("unexpected event fields: %v", events[1:])
	}

	out, err := runCLI(t, path, "", "test", "magpie", "--agent", "claude")
	if err != nil || len(events) != 4 || events[3]["event"] != "test" {
		t.Fatalf("test magpie: %v %s events=%v", err, out, events)
	}
	out, err = runCLI(t, path, "", "doctor")
	if err != nil || !strings.Contains(out, "magpie 转发: 已开启") || !strings.Contains(out, "可连接") || strings.Contains(out, token) {
		t.Fatalf("doctor: %v %s", err, out)
	}
	if len(events) != 4 {
		t.Fatal("doctor must not send events")
	}

	// 重装（不带 --magpie）保持转发；--magpie=false 关闭并摘掉回合开始订阅。
	if out, err := runCLI(t, path, "", "install", "--agent", "claude", "--settings", settings); err != nil {
		t.Fatalf("reinstall: %v %s", err, out)
	}
	loaded, err := config.Load(path)
	if err != nil || !loaded.Magpie.Enabled {
		t.Fatalf("reinstall silently disabled forwarding: %+v err=%v", loaded.Magpie, err)
	}
	if _, err := runCLI(t, path, "", "install", "--agent", "claude", "--settings", settings, "--magpie=false"); err == nil {
		t.Fatal("turning forwarding off without any local channel should ask for channels")
	}
	if out, err := runCLI(t, path, "", "install", "--agent", "claude", "--settings", settings, "--magpie=false", "--channels", "system"); err != nil {
		t.Fatalf("install --magpie=false: %v %s", err, out)
	}
	loaded, err = config.Load(path)
	if err != nil || loaded.Magpie.Enabled {
		t.Fatalf("forwarding still enabled: %+v err=%v", loaded.Magpie, err)
	}
	installed, _ = os.ReadFile(settings)
	if strings.Contains(string(installed), `"UserPromptSubmit"`) {
		t.Fatalf("turn start still subscribed after disabling forwarding: %s", installed)
	}
}

func TestDoctorReportsUnreachableMagpiePlugin(t *testing.T) {
	testutil.IsolateHome(t)
	path := filepath.Join(t.TempDir(), "config.yaml")
	cfg := config.Default()
	cfg.Magpie.Enabled = true
	if err := config.Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	out, err := runCLI(t, path, "", "doctor")
	if err == nil || !strings.Contains(out, "端点文件未找到") {
		t.Fatalf("doctor should flag the missing endpoint: %v %s", err, out)
	}
	if _, err := runCLI(t, path, "", "test", "magpie"); err == nil {
		t.Fatal("test magpie should fail without an endpoint")
	}
}

func TestFreezeUsesRemoteChannelsFromCatalog(t *testing.T) {
	testutil.IsolateHome(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if out, err := runCLI(t, path, "", "freeze", "--for", "5m"); err != nil {
		t.Fatalf("freeze: %v %s", err, out)
	}
	st := state.NewFreezeStore(filepath.Join(dir, "freeze.json")).Load()
	want := config.RemoteChannelIDs()
	if len(st.Channels) != len(want) || st.Channels[0] != want[0] {
		t.Fatalf("frozen channels = %v, want %v", st.Channels, want)
	}
	if out, err := runCLI(t, path, "", "unfreeze"); err != nil {
		t.Fatalf("unfreeze: %v %s", err, out)
	}
}

func TestInstallSystemUrgentAndDoctorDesktopDiagnostics(t *testing.T) {
	testutil.IsolateHome(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	settings := filepath.Join(dir, "settings.json")

	// 开启 --system-urgent 并确认重装省略时沿用、--system-urgent=false 显式关闭
	if out, err := runCLI(t, path, "", "install", "--agent", "claude", "--settings", settings, "--channels", "system", "--system-urgent"); err != nil {
		t.Fatalf("install --system-urgent: %v %s", err, out)
	}
	loaded, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	_, claudeNotify, _ := loaded.Target("claude")
	if !claudeNotify.Channels.System.Urgent {
		t.Fatal("expected System.Urgent = true after --system-urgent")
	}

	if out, err := runCLI(t, path, "", "install", "--agent", "claude", "--settings", settings); err != nil {
		t.Fatalf("reinstall: %v %s", err, out)
	}
	loaded, _ = config.Load(path)
	_, claudeNotify, _ = loaded.Target("claude")
	if !claudeNotify.Channels.System.Urgent {
		t.Fatal("reinstall without --system-urgent must preserve urgent=true")
	}

	// doctor 应把 urgentConfigured=true 与仅已启用系统通知的 Agent 传给桌面探针，展示完整系统摘要与勿扰提示，且不把警告当失败退出
	origDiag := diagnoseDesktopForDoctor
	t.Cleanup(func() { diagnoseDesktopForDoctor = origDiag })
	var gotOpts notify.DesktopProbeOptions
	diagnoseDesktopForDoctor = func(_ context.Context, opts notify.DesktopProbeOptions) notify.DesktopDiagnostics {
		gotOpts = opts
		return notify.DesktopDiagnostics{
			Available:      true,
			Platform:       "wsl",
			WSLVersion:     2,
			OSBuild:        22631,
			OSVersionLabel: "Windows 11 23H2 (Build 22631)",
			FocusAssist:    "priority_only",
			Warnings:       []string{"Windows 勿扰模式当前已开启（仅优先通知）"},
		}
	}
	out, err := runCLI(t, path, "", "doctor")
	if err != nil {
		t.Fatalf("doctor returned error on warning-only desktop state: %v\n%s", err, out)
	}
	if !gotOpts.UrgentConfigured {
		t.Fatal("doctor did not pass UrgentConfigured=true to desktop probe")
	}
	if len(gotOpts.EnabledAgents) != 1 || gotOpts.EnabledAgents[0] != "claude" {
		t.Fatalf("doctor EnabledAgents = %v, want [claude] only", gotOpts.EnabledAgents)
	}
	for _, want := range []string{
		"wsl/WSL2",
		"Windows 11 23H2 (Build 22631)",
		"勿扰=仅优先通知",
		"Windows 通知提示: Windows 勿扰模式当前已开启（仅优先通知）",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("doctor output missing %q:\n%s", want, out)
		}
	}

	// 关闭 --system-urgent=false
	if out, err := runCLI(t, path, "", "install", "--agent", "claude", "--settings", settings, "--system-urgent=false"); err != nil {
		t.Fatalf("install --system-urgent=false: %v %s", err, out)
	}
	loaded, _ = config.Load(path)
	_, claudeNotify, _ = loaded.Target("claude")
	if claudeNotify.Channels.System.Urgent {
		t.Fatal("expected System.Urgent = false after --system-urgent=false")
	}
}

func TestInstallHookFansOutToNewRemoteChannelsAndFreezePausesAll(t *testing.T) {
	testutil.IsolateHome(t)
	var ntfyHits, barkHits, dingHits, slackHits, whHits atomic.Int32

	ntfySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer ntfy_tok_e2e" {
			t.Errorf("ntfy auth = %q", r.Header.Get("Authorization"))
		}
		ntfyHits.Add(1)
		_, _ = w.Write([]byte(`{"id":"ok"}`))
	}))
	defer ntfySrv.Close()

	barkSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/push" {
			t.Errorf("bark path = %q", r.URL.Path)
		}
		barkHits.Add(1)
		_, _ = w.Write([]byte(`{"code":200}`))
	}))
	defer barkSrv.Close()

	dingSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("sign") == "" || r.URL.Query().Get("timestamp") == "" {
			t.Errorf("dingtalk missing signature query: %s", r.URL.RawQuery)
		}
		dingHits.Add(1)
		_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok"}`))
	}))
	defer dingSrv.Close()

	slackSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		slackHits.Add(1)
		_, _ = w.Write([]byte("ok"))
	}))
	defer slackSrv.Close()

	whSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer wh_secret_e2e" {
			t.Errorf("webhook auth = %q", r.Header.Get("Authorization"))
		}
		whHits.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer whSrv.Close()

	t.Setenv("AGENT_NOTIFY_NTFY_TOPIC", "e2e_topic")
	t.Setenv("AGENT_NOTIFY_NTFY_SERVER", ntfySrv.URL)
	t.Setenv("AGENT_NOTIFY_NTFY_TOKEN", "ntfy_tok_e2e")
	t.Setenv("AGENT_NOTIFY_BARK_KEY", "bark_key_e2e")
	t.Setenv("AGENT_NOTIFY_BARK_SERVER", barkSrv.URL)
	t.Setenv("AGENT_NOTIFY_DINGTALK_WEBHOOK", dingSrv.URL+"/robot/send?access_token=ding_e2e")
	t.Setenv("AGENT_NOTIFY_DINGTALK_SECRET", "SEC_e2e_secret")
	t.Setenv("AGENT_NOTIFY_SLACK_WEBHOOK", slackSrv.URL+"/services/T/B/slack_e2e")
	t.Setenv("AGENT_NOTIFY_WEBHOOK_URL", whSrv.URL+"/events?k=wh_url_e2e")
	t.Setenv("AGENT_NOTIFY_WEBHOOK_HEADER_VALUE", "Bearer wh_secret_e2e")

	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	settings := filepath.Join(dir, "settings.json")
	if out, err := runCLI(t, path, "", "install", "--agent", "claude", "--settings", settings,
		"--channels", "ntfy,bark,dingtalk,slack,webhook", "--events", "permission_required"); err != nil {
		t.Fatalf("install 5 remote channels: %v %s", err, out)
	}

	// 1. config show 绝不泄露任何新渠道的凭据
	shown, err := runCLI(t, path, "", "config", "show")
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"ntfy_tok_e2e", "bark_key_e2e", "ding_e2e", "SEC_e2e_secret", "slack_e2e", "wh_url_e2e", "wh_secret_e2e"} {
		if strings.Contains(shown, secret) {
			t.Fatalf("config show exposed secret %q:\n%s", secret, shown)
		}
	}

	// 2. hook 触发并发扇出到全部 5 个远程渠道
	payload := `{"hook_event_name":"PermissionRequest","session_id":"s-e2e","cwd":"/project","tool_name":"Bash"}`
	if out, err := runCLI(t, path, payload, "handle-claude-hook"); err != nil || out != "" {
		t.Fatalf("hook: %v %q", err, out)
	}
	if ntfyHits.Load() != 1 || barkHits.Load() != 1 || dingHits.Load() != 1 || slackHits.Load() != 1 || whHits.Load() != 1 {
		t.Fatalf("fanout counts = ntfy:%d bark:%d ding:%d slack:%d wh:%d, want all 1",
			ntfyHits.Load(), barkHits.Load(), dingHits.Load(), slackHits.Load(), whHits.Load())
	}

	// 3. test 命令可直接测试任意新渠道
	for _, ch := range []string{"ntfy", "bark", "dingtalk", "slack", "webhook"} {
		if out, err := runCLI(t, path, "", "test", ch, "--agent", "claude"); err != nil {
			t.Fatalf("test %s failed: %v %s", ch, err, out)
		}
	}
	if ntfyHits.Load() != 2 || barkHits.Load() != 2 || dingHits.Load() != 2 || slackHits.Load() != 2 || whHits.Load() != 2 {
		t.Fatalf("after test counts = ntfy:%d bark:%d ding:%d slack:%d wh:%d, want all 2",
			ntfyHits.Load(), barkHits.Load(), dingHits.Load(), slackHits.Load(), whHits.Load())
	}

	// 4. freeze 统一暂停全部远程渠道（不再由 hook 外发）
	if out, err := runCLI(t, path, "", "freeze", "--for", "5m"); err != nil {
		t.Fatalf("freeze: %v %s", err, out)
	}
	payload2 := `{"hook_event_name":"PermissionRequest","session_id":"s-e2e-2","cwd":"/project","tool_name":"Edit"}`
	if out, err := runCLI(t, path, payload2, "handle-claude-hook"); err != nil || out != "" {
		t.Fatalf("frozen hook: %v %q", err, out)
	}
	if ntfyHits.Load() != 2 || barkHits.Load() != 2 || dingHits.Load() != 2 || slackHits.Load() != 2 || whHits.Load() != 2 {
		t.Fatalf("freeze did not pause all remote channels: ntfy:%d bark:%d ding:%d slack:%d wh:%d",
			ntfyHits.Load(), barkHits.Load(), dingHits.Load(), slackHits.Load(), whHits.Load())
	}
}

type fakeWizardPrompter struct {
	selects      []string
	multiSelects [][]string
	confirms     []bool
	inputs       []string
	passwords    []string
}

func (f *fakeWizardPrompter) Select(_ string, _ []PromptOption, _ string) (string, error) {
	v := f.selects[0]
	f.selects = f.selects[1:]
	return v, nil
}

func (f *fakeWizardPrompter) MultiSelect(_ string, _ []PromptOption, _ []string) ([]string, error) {
	v := f.multiSelects[0]
	f.multiSelects = f.multiSelects[1:]
	return v, nil
}

func (f *fakeWizardPrompter) Confirm(_ string, _ bool) (bool, error) {
	v := f.confirms[0]
	f.confirms = f.confirms[1:]
	return v, nil
}

func (f *fakeWizardPrompter) Input(_, _ string) (string, error) {
	v := f.inputs[0]
	f.inputs = f.inputs[1:]
	return v, nil
}

func (f *fakeWizardPrompter) Password(_ string) (string, error) {
	v := f.passwords[0]
	f.passwords = f.passwords[1:]
	return v, nil
}

func TestInstallEnvPreservesDisabledChannelAndWizardConfiguresAllFields(t *testing.T) {
	testutil.IsolateHome(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	settings := filepath.Join(dir, "settings.json")

	// 预先保存企业微信凭据，随后只启用 ntfy 安装；环境中存在新的企业微信 Webhook 时不得覆写未启用渠道的已存凭据
	cfg := config.Default()
	_, claudeNotify, _ := cfg.Target("claude")
	claudeNotify.Channels.WechatWork.WebhookURL = "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=original-saved"
	if err := config.Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AGENT_NOTIFY_WECOM_WEBHOOK", "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=env-overwrite-attempt")
	t.Setenv("AGENT_NOTIFY_NTFY_TOPIC", "env_topic_ok")

	if out, err := runCLI(t, path, "", "install", "--agent", "claude", "--settings", settings, "--channels", "ntfy"); err != nil {
		t.Fatalf("install ntfy: %v %s", err, out)
	}
	loaded, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	_, claudeNotify, _ = loaded.Target("claude")
	if claudeNotify.Channels.WechatWork.WebhookURL != "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=original-saved" {
		t.Fatalf("disabled wechat-work credential was overwritten by env: %q", claudeNotify.Channels.WechatWork.WebhookURL)
	}
	if !claudeNotify.Channels.Ntfy.Enabled || claudeNotify.Channels.Ntfy.Topic != "env_topic_ok" {
		t.Fatalf("enabled ntfy did not pick up env: %+v", claudeNotify.Channels.Ntfy)
	}

	// 验证向导通过 ChannelSpec.Fields 驱动，支持配置 system.urgent、ntfy.priority 与 bark.group/bark.sound
	t.Setenv("AGENT_NOTIFY_NTFY_TOPIC", "")
	origPrompter := newPrompter
	t.Cleanup(func() { newPrompter = origPrompter })
	fake := &fakeWizardPrompter{
		selects: []string{
			"claude", // 选择 Agent
			"user",   // 安装范围
			"5",      // ntfy 推送优先级
		},
		multiSelects: [][]string{
			{"system", "ntfy", "bark"}, // 通知渠道
			{"permission_required"},    // 需要接收的事件
		},
		confirms: []bool{
			false, // 不走 magpie 转发
			true,  // system.urgent 开启
		},
		inputs: []string{
			"wizard_topic",             // ntfy topic
			"https://ntfy.example.com", // ntfy server
			"https://bark.example.com", // bark server
			"CodingGroup",              // bark group
			"bell",                     // bark sound
		},
		passwords: []string{
			"ntfy_wizard_tok",  // ntfy token
			"bark_wizard_dkey", // bark device_key
		},
	}
	newPrompter = func(Streams) (Prompter, error) { return fake, nil }
	if out, err := runCLI(t, path, "", "init"); err != nil {
		t.Fatalf("init wizard failed: %v %s", err, out)
	}

	loaded, err = config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	_, claudeNotify, _ = loaded.Target("claude")
	if !claudeNotify.Channels.System.Enabled || !claudeNotify.Channels.System.Urgent {
		t.Fatalf("wizard did not enable system.urgent: %+v", claudeNotify.Channels.System)
	}
	if claudeNotify.Channels.Ntfy.Topic != "wizard_topic" || claudeNotify.Channels.Ntfy.Priority != "5" || claudeNotify.Channels.Ntfy.Token != "ntfy_wizard_tok" {
		t.Fatalf("wizard ntfy config mismatch: %+v", claudeNotify.Channels.Ntfy)
	}
	if claudeNotify.Channels.Bark.DeviceKey != "bark_wizard_dkey" || claudeNotify.Channels.Bark.Group != "CodingGroup" || claudeNotify.Channels.Bark.Sound != "bell" {
		t.Fatalf("wizard bark config mismatch: %+v", claudeNotify.Channels.Bark)
	}
	if claudeNotify.Channels.WechatWork.WebhookURL != "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=original-saved" {
		t.Fatalf("wizard overwrote unselected wechat-work credential: %q", claudeNotify.Channels.WechatWork.WebhookURL)
	}
}

func TestPhase4AgentsCLIInstallHandleHookAndAntigravityReply(t *testing.T) {
	testutil.IsolateHome(t)
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	t.Setenv("AGENT_NOTIFY_WEBHOOK_URL", srv.URL+"/events")

	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.yaml")

	cases := []struct {
		agentArg  string
		handleCmd string
		events    string
		payload   string
		wantOut   string
	}{
		{
			agentArg:  "zcode",
			handleCmd: "handle-zcode-hook",
			events:    "run_completed",
			payload:   `{"hookEventName":"Stop","sessionId":"z-1","cwd":"/work/p","last_assistant_message":"done"}`,
			wantOut:   "",
		},
		{
			agentArg:  "grok",
			handleCmd: "handle-grok-hook",
			events:    "run_failed",
			payload:   `{"hookEventName":"stop_failure","sessionId":"g-1","cwd":"/work/p","errorMessage":"upstream 503"}`,
			wantOut:   "",
		},
		{
			agentArg:  "droid",
			handleCmd: "handle-droid-hook",
			events:    "subagent_completed",
			payload:   `{"hook_event_name":"SubagentStop","session_id":"d-1","cwd":"/work/p","task_name":"review","task_result":"ok"}`,
			wantOut:   "",
		},
		{
			agentArg:  "agy",
			handleCmd: "handle-antigravity-hook",
			events:    "run_completed,input_required",
			payload:   `{"hookEventName":"PreToolUse","conversationId":"a-1","cwd":"/work/p","toolCall":{"id":"t1","name":"ask_question","args":{"questions":[{"question":"继续？"}]}}}`,
			wantOut:   "{\"decision\":\"allow\"}\n",
		},
	}

	var expectedHits int32
	for _, tc := range cases {
		settings := filepath.Join(dir, tc.agentArg+"-hooks.json")
		if out, err := runCLI(t, cfgPath, "", "install", "--agent", tc.agentArg, "--settings", settings, "--channels", "webhook", "--events", tc.events); err != nil {
			t.Fatalf("install %s: %v %s", tc.agentArg, err, out)
		}
		out, err := runCLI(t, cfgPath, tc.payload, tc.handleCmd)
		if err != nil {
			t.Fatalf("%s error: %v %q", tc.handleCmd, err, out)
		}
		if out != tc.wantOut {
			t.Fatalf("%s stdout = %q, want %q", tc.handleCmd, out, tc.wantOut)
		}
		expectedHits++
		if hits.Load() != expectedHits {
			t.Fatalf("after %s hits = %d, want %d", tc.handleCmd, hits.Load(), expectedHits)
		}
		if out, err := runCLI(t, cfgPath, "", "uninstall", "--agent", tc.agentArg); err != nil {
			t.Fatalf("uninstall %s: %v %s", tc.agentArg, err, out)
		}
	}

	// Antigravity 在 Stop 事件以及配置文件缺失（出错）时也必须向 stdout 输出安全放行 JSON，不能阻断宿主。
	stopPayload := `{"hookEventName":"Stop","conversationId":"a-2","cwd":"/work/p","terminationReason":"NO_TOOL_CALL"}`
	if out, err := runCLI(t, cfgPath, stopPayload, "handle-antigravity-hook"); err != nil || out != "{}\n" {
		t.Fatalf("antigravity Stop reply = (%q, %v), want ({}\\n, nil)", out, err)
	}
	missingCfg := filepath.Join(dir, "missing.yaml")
	prePayload := `{"hookEventName":"PreToolUse","conversationId":"a-3","toolCall":{"id":"t2","name":"ask_question"}}`
	if out, err := runCLI(t, missingCfg, prePayload, "handle-antigravity-hook"); err != nil || out != "{\"decision\":\"allow\"}\n" {
		t.Fatalf("antigravity PreToolUse with missing config = (%q, %v), want allow JSON", out, err)
	}

	// 超过 1 MiB（但在 16 MiB 上限内）的 Antigravity 载荷不得被提前截断，且必须正常触发通知并返回放行 JSON。
	settingsBig := filepath.Join(dir, "agy-big-hooks.json")
	if out, err := runCLI(t, cfgPath, "", "install", "--agent", "agy", "--settings", settingsBig, "--channels", "webhook", "--events", "run_completed,input_required"); err != nil {
		t.Fatalf("reinstall agy: %v %s", err, out)
	}
	pad := strings.Repeat("x", (1<<20)+16*1024)
	bigPre := `{"hookEventName":"PreToolUse","conversationId":"a-big-pre","cwd":"/work/p","toolCall":{"id":"t3","name":"ask_question","args":{"questions":[{"question":"确认部署？"}],"blob":"` + pad + `"}}}`
	beforeBig := hits.Load()
	if out, err := runCLI(t, cfgPath, bigPre, "handle-antigravity-hook"); err != nil || out != "{\"decision\":\"allow\"}\n" {
		t.Fatalf("antigravity >1MiB PreToolUse = (%q, %v), want allow JSON", out, err)
	}
	if hits.Load() != beforeBig+1 {
		t.Fatalf("antigravity >1MiB PreToolUse did not deliver notification: hits=%d want=%d", hits.Load(), beforeBig+1)
	}
	bigStop := `{"hookEventName":"Stop","conversationId":"a-big-stop","cwd":"/work/p","terminationReason":"NO_TOOL_CALL","finalModelOutput":"` + pad + `"}`
	if out, err := runCLI(t, cfgPath, bigStop, "handle-antigravity-hook"); err != nil || out != "{}\n" {
		t.Fatalf("antigravity >1MiB Stop = (%q, %v), want {}\n", out, err)
	}
	if hits.Load() != beforeBig+2 {
		t.Fatalf("antigravity >1MiB Stop did not deliver notification: hits=%d want=%d", hits.Load(), beforeBig+2)
	}
}
