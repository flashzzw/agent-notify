package notify

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"encoding/xml"
	"errors"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/flashzzw/agent-notify/internal/config"
)

func TestDesktopNotificationEncodesUntrustedTextWithoutClickAction(t *testing.T) {
	var script string
	var request desktopTestRequest
	sender := NewWindowsSender(func(_ context.Context, name string, input io.Reader, args ...string) error {
		if !strings.EqualFold(filepath.Base(name), "powershell.exe") {
			t.Fatalf("unexpected runner: %s", name)
		}
		raw, err := base64.StdEncoding.DecodeString(args[len(args)-1])
		if err != nil {
			t.Fatal(err)
		}
		units := make([]uint16, len(raw)/2)
		for i := range units {
			units[i] = binary.LittleEndian.Uint16(raw[2*i:])
		}
		script = string(utf16.Decode(units))
		request = readDesktopTestRequest(t, input)
		return nil
	})
	body := "中文 <xml> ' $([System.IO.File]::Delete('oops'))"
	if err := sender.Send(context.Background(), Message{Agent: "codex", Title: "测试", Body: body}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(script, body) || strings.Contains(script, "anfocus") || strings.Contains(script, "ActivationArguments") {
		t.Fatalf("unsafe notification script: %s", script)
	}
	if !strings.Contains(script, "FromBase64String") || !strings.Contains(script, "CreateToastNotifier") {
		t.Fatal("missing encoded toast delivery")
	}
	var toast struct {
		Texts []string `xml:"visual>binding>text"`
	}
	if err := xml.Unmarshal([]byte(request.XML), &toast); err != nil {
		t.Fatal(err)
	}
	if len(toast.Texts) != 2 || toast.Texts[0] != "测试" || toast.Texts[1] != body {
		t.Fatalf("notification text did not survive encoding: %v", toast.Texts)
	}
	assertToastHasNoImage(t, request.XML)
}

// The toast body is text only: the agent is identified by the small icon Windows
// draws beside the source name, not by a logo placed in front of the text.
// User text is XML-escaped, so a literal "<image" can only be an element.
func assertToastHasNoImage(t *testing.T, toastXML string) {
	t.Helper()
	if strings.Contains(toastXML, "<image") {
		t.Fatalf("notification carries an image, want text only: %s", toastXML)
	}
}

func TestDesktopNotificationShowsProjectAttributionAndNoTimestamp(t *testing.T) {
	var request desktopTestRequest
	sender := NewWindowsSender(func(_ context.Context, _ string, input io.Reader, _ ...string) error {
		request = readDesktopTestRequest(t, input)
		return nil
	})
	msg := Message{
		Agent:     "claude_code",
		Workspace: "/home/u/学习ai编程项目/agent-notify",
		Title:     "Claude Code 运行完成",
		Body:      "任务已完成，请查看结果",
	}
	if err := sender.Send(context.Background(), msg); err != nil {
		t.Fatal(err)
	}
	var toast struct {
		Texts []struct {
			Text      string `xml:",chardata"`
			Placement string `xml:"placement,attr"`
		} `xml:"visual>binding>text"`
	}
	if err := xml.Unmarshal([]byte(request.XML), &toast); err != nil {
		t.Fatal(err)
	}
	if len(toast.Texts) != 3 {
		t.Fatalf("notification texts = %v, want title, body, attribution", toast.Texts)
	}
	if toast.Texts[0].Text != msg.Title || toast.Texts[0].Placement != "" {
		t.Fatalf("title = %+v, want %q", toast.Texts[0], msg.Title)
	}
	// The body must be byte-identical: no workspace line, no hand-rolled timestamp.
	if toast.Texts[1].Text != msg.Body {
		t.Fatalf("body = %q, want %q exactly (no extra lines)", toast.Texts[1].Text, msg.Body)
	}
	if toast.Texts[2].Placement != "attribution" || toast.Texts[2].Text != "agent-notify" {
		t.Fatalf("attribution = %+v, want project name agent-notify", toast.Texts[2])
	}
}

func TestDesktopNotificationOmitsAttributionWithoutWorkspace(t *testing.T) {
	var request desktopTestRequest
	sender := NewWindowsSender(func(_ context.Context, _ string, input io.Reader, _ ...string) error {
		request = readDesktopTestRequest(t, input)
		return nil
	})
	if err := sender.Send(context.Background(), Message{Agent: "codex", Title: "t", Body: "b"}); err != nil {
		t.Fatal(err)
	}
	var toast struct {
		Texts []struct {
			Placement string `xml:"placement,attr"`
		} `xml:"visual>binding>text"`
	}
	if err := xml.Unmarshal([]byte(request.XML), &toast); err != nil {
		t.Fatal(err)
	}
	if len(toast.Texts) != 2 || toast.Texts[1].Placement == "attribution" {
		t.Fatalf("texts = %+v, want exactly title+body without attribution", toast.Texts)
	}
}

func TestDesktopNotificationHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	called := false
	err := NewWindowsSender(func(context.Context, string, io.Reader, ...string) error { called = true; return nil }).Send(ctx, Message{})
	if err == nil || called {
		t.Fatalf("err=%v called=%v", err, called)
	}
}

func TestWindowsSenderRespectsCallerDeadlineAndAppliesFallback(t *testing.T) {
	// 调用方显式给出大于 10s 的超时预算时，不应被内部 10s 兜底截断。
	var gotLongDeadline time.Time
	var hasLongDeadline bool
	sender := NewWindowsSender(func(ctx context.Context, _ string, _ io.Reader, _ ...string) error {
		gotLongDeadline, hasLongDeadline = ctx.Deadline()
		return nil
	})
	longCtx, cancelLong := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancelLong()
	if err := sender.Send(longCtx, Message{Agent: "claude", Title: "t", Body: "b"}); err != nil {
		t.Fatal(err)
	}
	if !hasLongDeadline || time.Until(gotLongDeadline) < 20*time.Second {
		t.Fatalf("caller 25s deadline was truncated: has=%v remaining=%v", hasLongDeadline, time.Until(gotLongDeadline))
	}

	// 调用方未设截止时间时，自动施加 10s 兜底超时。
	var gotFallback time.Time
	var hasFallback bool
	fallbackSender := NewWindowsSender(func(ctx context.Context, _ string, _ io.Reader, _ ...string) error {
		gotFallback, hasFallback = ctx.Deadline()
		return nil
	})
	if err := fallbackSender.Send(context.Background(), Message{Agent: "claude", Title: "t", Body: "b"}); err != nil {
		t.Fatal(err)
	}
	remaining := time.Until(gotFallback)
	if !hasFallback || remaining <= 0 || remaining > 11*time.Second {
		t.Fatalf("expected ~10s fallback deadline, got has=%v remaining=%v", hasFallback, remaining)
	}
}

type desktopTestRequest struct {
	AppID, DisplayName, IconFile, XML string
	Icon                              []byte
	ExpirationSeconds                 int
}

func readDesktopTestRequest(t *testing.T, input io.Reader) desktopTestRequest {
	t.Helper()
	var request desktopTestRequest
	if err := json.NewDecoder(base64.NewDecoder(base64.StdEncoding, input)).Decode(&request); err != nil {
		t.Fatal(err)
	}
	return request
}

func TestDesktopNotificationUsesAgentIdentityAndEmbeddedLogo(t *testing.T) {
	logos := map[string]string{}
	for _, tc := range []struct{ agent, appID, name string }{
		{"codex", "AgentNotify.Desktop.Codex", "Codex Notify"},
		{"claude_code", "AgentNotify.Desktop.Claude", "Claude Notify"},
		{"claude", "AgentNotify.Desktop.Claude", "Claude Notify"},
		{"omo", "AgentNotify.Desktop.OMO", "OMO Notify"},
		{"opencode", "AgentNotify.Desktop.OMO", "OMO Notify"},
		{"zcode", "AgentNotify.Desktop.ZCode", "ZCode Notify"},
		{"grok", "AgentNotify.Desktop.Grok", "Grok Notify"},
		{"droid", "AgentNotify.Desktop.Droid", "Droid Notify"},
		{"antigravity", "AgentNotify.Desktop.Antigravity", "Antigravity Notify"},
		{"agy", "AgentNotify.Desktop.Antigravity", "Antigravity Notify"},
		{"unknown'; throw 'injected", "AgentNotify.Desktop", "Agent Notify"},
	} {
		t.Run(tc.agent, func(t *testing.T) {
			sender := NewWindowsSender(func(_ context.Context, _ string, input io.Reader, args ...string) error {
				request := readDesktopTestRequest(t, input)
				if request.AppID != tc.appID || request.DisplayName != tc.name {
					t.Fatalf("identity = %q / %q, want %q / %q", request.AppID, request.DisplayName, tc.appID, tc.name)
				}
				// The logo travels in the request for the notification identity
				// (the small header icon); the toast itself shows none.
				assertToastHasNoImage(t, request.XML)
				if tc.appID == "AgentNotify.Desktop" {
					if len(request.Icon) != 0 || request.IconFile != "" {
						t.Fatal("unknown agent inherited a different agent's logo")
					}
					return nil
				}
				if _, err := png.DecodeConfig(bytes.NewReader(request.Icon)); err != nil {
					t.Fatalf("embedded icon is not a PNG: %v", err)
				}
				if filepath.Base(request.IconFile) != request.IconFile || !strings.HasSuffix(request.IconFile, ".png") {
					t.Fatalf("unsafe icon filename: %q", request.IconFile)
				}
				for appID, logo := range logos {
					if (appID == tc.appID) != (logo == string(request.Icon)) {
						t.Fatalf("logo does not match agent identity %s", tc.appID)
					}
				}
				logos[tc.appID] = string(request.Icon)
				// Windows CreateProcess limits the command line to 32767 characters.
				if len(strings.Join(args, " ")) > 30000 {
					t.Fatal("notification command exceeds the Windows command-line budget")
				}
				return nil
			})
			if err := sender.Send(context.Background(), Message{Agent: tc.agent, Title: strings.Repeat("中", 120), Body: strings.Repeat("<&🙂", 1200)}); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestBuildToastRequestPolicyControlCharsAndAttribution(t *testing.T) {
	def := ToastPolicyForEvent("permission_required")
	if def.Duration != "long" || def.ExpirationSeconds != 1800 || def.Scenario != "" || def.AudioSrc != "ms-winsoundevent:Notification.Default" {
		t.Fatalf("unexpected default policy: %+v", def)
	}

	// 默认策略 + 非法 XML 1.0 控制字符剔除（不产生 U+FFFD 乱码块）+ attribution 裁剪
	req := BuildToastRequest(ToastInput{
		Agent:       "claude",
		Event:       "run_completed",
		Title:       "完成\x00\x01\x0b\x1f标题",
		Body:        "第一行\n第二行\t\x07" + string(rune(0xFFFE)) + string(rune(0xFFFF)) + "正文",
		Attribution: "  " + strings.Repeat("项", 70) + "  ",
	})
	if req.ExpirationSeconds != 300 {
		t.Fatalf("ExpirationSeconds = %d, want 300", req.ExpirationSeconds)
	}
	if strings.ContainsRune(req.XML, 0xFFFD) || strings.Contains(req.XML, "scenario=") {
		t.Fatalf("unexpected XML output: %s", req.XML)
	}
	var parsed struct {
		Duration string `xml:"duration,attr"`
		Scenario string `xml:"scenario,attr"`
		Texts    []struct {
			Text      string `xml:",chardata"`
			Placement string `xml:"placement,attr"`
		} `xml:"visual>binding>text"`
	}
	if err := xml.Unmarshal([]byte(req.XML), &parsed); err != nil {
		t.Fatalf("invalid XML: %v\n%s", err, req.XML)
	}
	if parsed.Duration != "long" || parsed.Scenario != "" {
		t.Fatalf("duration/scenario = (%q, %q), want (long, empty)", parsed.Duration, parsed.Scenario)
	}
	if len(parsed.Texts) != 3 || parsed.Texts[0].Text != "完成标题" || parsed.Texts[1].Text != "第一行\n第二行\t正文" {
		t.Fatalf("texts = %+v", parsed.Texts)
	}
	if parsed.Texts[2].Placement != "attribution" || len([]rune(parsed.Texts[2].Text)) != 60 {
		t.Fatalf("attribution = %+v, want 60 runes", parsed.Texts[2])
	}

	// 自定义策略覆写：支持 scenario 与自定义过期时长；空白 attribution 省略
	custom := BuildToastRequest(ToastInput{
		Agent:       "codex",
		Event:       "permission_required",
		Title:       "等待授权",
		Body:        "请确认",
		Attribution: "   ",
		Policy: &ToastPolicy{
			Duration:          "short",
			Scenario:          "urgent",
			ExpirationSeconds: 1800,
		},
	})
	if custom.ExpirationSeconds != 1800 {
		t.Fatalf("ExpirationSeconds = %d, want 1800", custom.ExpirationSeconds)
	}
	if !strings.Contains(custom.XML, `<toast duration="short" scenario="urgent">`) {
		t.Fatalf("missing custom duration/scenario in XML: %s", custom.XML)
	}
	if strings.Contains(custom.XML, `placement="attribution"`) {
		t.Fatalf("blank attribution should be omitted: %s", custom.XML)
	}
}

func TestToastPolicyPerEventExpirationAndUrgentOptIn(t *testing.T) {
	wantExpiration := map[string]int{
		"permission_required": 1800,
		"input_required":      1800,
		"run_completed":       300,
		"run_failed":          900,
		"run_interrupted":     120,
		"subagent_completed":  180,
		"tool_failed":         600,
		"turn_started":        300,
		"session_start":       180,
		"test":                60,
		"account":             1800,
		"unknown_future":      300,
	}
	wantUrgent := map[string]bool{
		"permission_required": true,
		"input_required":      true,
		"run_failed":          true,
		"account":             true,
	}

	for event, exp := range wantExpiration {
		off := ToastPolicyForEventWithUrgent(event, false)
		if off.ExpirationSeconds != exp || off.Scenario != "" {
			t.Errorf("event=%s urgent=false: got %+v, want exp=%d scenario=''", event, off, exp)
		}
		on := ToastPolicyForEventWithUrgent(event, true)
		wantScenario := ""
		if wantUrgent[event] {
			wantScenario = "urgent"
		}
		if on.ExpirationSeconds != exp || on.Scenario != wantScenario {
			t.Errorf("event=%s urgent=true: got %+v, want exp=%d scenario=%q", event, on, exp, wantScenario)
		}
	}

	// 验证 NewWindowsSenderWithUrgent 仅对高优事件写入 scenario="urgent"
	var gotRequests []desktopTestRequest
	sender := NewWindowsSenderWithUrgent(func(_ context.Context, _ string, input io.Reader, _ ...string) error {
		gotRequests = append(gotRequests, readDesktopTestRequest(t, input))
		return nil
	}, true)
	for _, ev := range []string{"permission_required", "run_completed", "run_failed", "test"} {
		if err := sender.Send(context.Background(), Message{Agent: "claude", Event: ev, Title: "t", Body: "b"}); err != nil {
			t.Fatal(err)
		}
	}
	if len(gotRequests) != 4 {
		t.Fatalf("got %d requests", len(gotRequests))
	}
	if !strings.Contains(gotRequests[0].XML, `scenario="urgent"`) || gotRequests[0].ExpirationSeconds != 1800 {
		t.Fatalf("permission_required should be urgent+1800s: %+v", gotRequests[0])
	}
	if strings.Contains(gotRequests[1].XML, `scenario="urgent"`) || gotRequests[1].ExpirationSeconds != 300 {
		t.Fatalf("run_completed must not be urgent: %+v", gotRequests[1])
	}
	if !strings.Contains(gotRequests[2].XML, `scenario="urgent"`) || gotRequests[2].ExpirationSeconds != 900 {
		t.Fatalf("run_failed should be urgent+900s: %+v", gotRequests[2])
	}
	if strings.Contains(gotRequests[3].XML, `scenario="urgent"`) || gotRequests[3].ExpirationSeconds != 60 {
		t.Fatalf("test should be non-urgent+60s: %+v", gotRequests[3])
	}
}

func decodeEncodedPSCommand(t *testing.T, args []string) (encoded string, script string) {
	t.Helper()
	for i := 0; i < len(args)-1; i++ {
		if args[i] == "-EncodedCommand" {
			encoded = args[i+1]
			break
		}
	}
	if encoded == "" {
		t.Fatalf("missing -EncodedCommand in args: %v", args)
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatalf("decode -EncodedCommand: %v", err)
	}
	units := make([]uint16, len(raw)/2)
	for i := range units {
		units[i] = binary.LittleEndian.Uint16(raw[2*i:])
	}
	return encoded, string(utf16.Decode(units))
}

func TestToastAndProbeScriptSafetyAndWin10CompatContract(t *testing.T) {
	// 1. 经公开 NewWindowsSender runner 捕获实际传给 PowerShell 的 toast 脚本，验证契约与单向约束
	var toastEncoded, capturedToastScript string
	sender := NewWindowsSender(func(_ context.Context, _ string, _ io.Reader, args ...string) error {
		toastEncoded, capturedToastScript = decodeEncodedPSCommand(t, args)
		return nil
	})
	if err := sender.Send(context.Background(), Message{Agent: "claude", Event: "run_completed", Title: "t", Body: "b"}); err != nil {
		t.Fatalf("toast send failed: %v", err)
	}
	for _, required := range []string{
		"Write-AtomicFile",
		"AgentNotifyLnk",
		"Agent Notify",
		"rundll32.exe",
		"$iconChanged",
		"CurrentBuild",
		"22000",
		"scenario",
		"CreateToastNotifier",
	} {
		if !strings.Contains(capturedToastScript, required) {
			t.Fatalf("toast.ps1 missing required contract marker %q", required)
		}
	}
	for _, forbidden := range []string{"ToastActivatorCLSID", "anfocus", "ActivationArguments"} {
		if strings.Contains(capturedToastScript, forbidden) {
			t.Fatalf("toast.ps1 must stay strictly one-way (found %q)", forbidden)
		}
	}
	if len(toastEncoded) > 28000 {
		t.Fatalf("toast.ps1 encoded length = %d, too close to CreateProcess 32767 limit", len(toastEncoded))
	}

	// 2. 经公开 DiagnoseDesktopWith + ProbeRunner 捕获实际探针脚本和 stdin，验证只读契约与仅检查已启用 Agent 快捷方式
	var probeEncoded, capturedProbeScript string
	var probeInput struct {
		ExpectedShortcuts []string `json:"ExpectedShortcuts"`
	}
	psFound := func(string) (string, error) { return "powershell.exe", nil }
	diag := DiagnoseDesktopWith(context.Background(), DesktopEnv{
		GOOS:          "windows",
		LookPath:      psFound,
		EnabledAgents: []string{"claude"},
		ProbeRunner: func(_ context.Context, _ string, stdin io.Reader, args ...string) ([]byte, error) {
			probeEncoded, capturedProbeScript = decodeEncodedPSCommand(t, args)
			rawIn, err := io.ReadAll(stdin)
			if err != nil {
				t.Fatal(err)
			}
			decodedIn, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(rawIn)))
			if err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(decodedIn, &probeInput); err != nil {
				t.Fatal(err)
			}
			return []byte(`{"osBuild":22631,"osDisplayVersion":"23H2","quietHoursProfile":0,"notificationState":5,"globalToastEnabled":true}`), nil
		},
	})
	if !diag.Available || diag.Summary() != "windows · Windows 11 23H2 (Build 22631) · 勿扰=关闭" {
		t.Fatalf("unexpected probe diag: %+v summary=%q", diag, diag.Summary())
	}
	if !slices.Equal(probeInput.ExpectedShortcuts, []string{"Claude Notify"}) {
		t.Fatalf("ExpectedShortcuts = %v, want only enabled agent [Claude Notify]", probeInput.ExpectedShortcuts)
	}
	for _, required := range []string{
		"CurrentBuild",
		"SHQueryUserNotificationState",
		"NtQueryWnfStateData",
		"0x0D83063EA3BF1C75UL",
		"Agent Notify",
	} {
		if !strings.Contains(capturedProbeScript, required) {
			t.Fatalf("desktop_probe.ps1 missing required probe marker %q", required)
		}
	}
	for _, forbidden := range []string{
		"Set-ItemProperty",
		"New-Item",
		"WriteAllBytes",
		"CreateToastNotifier",
		"ToastNotificationManager",
	} {
		if strings.Contains(capturedProbeScript, forbidden) {
			t.Fatalf("desktop_probe.ps1 must remain read-only (found %q)", forbidden)
		}
	}
	if len(probeEncoded) > 20000 {
		t.Fatalf("desktop_probe.ps1 encoded length = %d, exceeds budget", len(probeEncoded))
	}

	// 未启用任何系统通知 Agent 时，探针不检查快捷方式（不产生误报）
	probeInput.ExpectedShortcuts = nil
	DiagnoseDesktopWith(context.Background(), DesktopEnv{
		GOOS:     "windows",
		LookPath: psFound,
		ProbeRunner: func(_ context.Context, _ string, stdin io.Reader, _ ...string) ([]byte, error) {
			rawIn, _ := io.ReadAll(stdin)
			decodedIn, _ := base64.StdEncoding.DecodeString(strings.TrimSpace(string(rawIn)))
			_ = json.Unmarshal(decodedIn, &probeInput)
			return []byte(`{"osBuild":19045,"osDisplayVersion":"22H2","quietHoursProfile":1,"notificationState":5}`), nil
		},
	})
	if len(probeInput.ExpectedShortcuts) != 0 {
		t.Fatalf("no enabled agents should check zero shortcuts, got %v", probeInput.ExpectedShortcuts)
	}
}

func TestDesktopEnvironmentMatrix(t *testing.T) {
	// 1. WSL1 vs WSL2 vs Native 检测
	envMap := func(m map[string]string) func(string) string {
		return func(k string) string { return m[k] }
	}
	if v := DetectWSLVersion("windows", "", envMap(nil)); v != 0 {
		t.Fatalf("windows WSL version = %d, want 0", v)
	}
	if v := DetectWSLVersion("linux", "6.8.0-generic", envMap(nil)); v != 0 {
		t.Fatalf("native linux WSL version = %d, want 0", v)
	}
	if v := DetectWSLVersion("linux", "4.4.0-19041-Microsoft", envMap(map[string]string{"WSL_DISTRO_NAME": "Ubuntu"})); v != 1 {
		t.Fatalf("WSL1 version = %d, want 1", v)
	}
	if v := DetectWSLVersion("linux", "6.18.40.1-microsoft-standard-WSL2", envMap(map[string]string{"WSL_DISTRO_NAME": "Ubuntu", "WSL_INTEROP": "/run/WSL/1_interop"})); v != 2 {
		t.Fatalf("WSL2 version = %d, want 2", v)
	}

	// 2. Win10 / Win11 版本标签
	if got := WindowsVersionLabel(19044, "21H2"); got != "Windows 10 21H2 (Build 19044)" {
		t.Fatalf("Win10 21H2 label = %q", got)
	}
	if got := WindowsVersionLabel(19045, "22H2"); got != "Windows 10 22H2 (Build 19045)" {
		t.Fatalf("Win10 22H2 label = %q", got)
	}
	if got := WindowsVersionLabel(22631, "23H2"); got != "Windows 11 23H2 (Build 22631)" {
		t.Fatalf("Win11 23H2 label = %q", got)
	}
	if got := WindowsVersionLabel(0, ""); got != "" {
		t.Fatalf("zero build label = %q", got)
	}

	boolPtr := func(v bool) *bool { return &v }
	psFound := func(string) (string, error) { return "powershell.exe", nil }

	// 3. 跨环境诊断矩阵：Win10 21H2 / Win10 22H2+WSL1 / Win11 23H2+WSL2 / Win11 24H2 正常 / 探针异常
	t.Run("Win10 21H2 Native 专注助手+缺快捷方式+urgent降级", func(t *testing.T) {
		diag := DiagnoseDesktopWith(context.Background(), DesktopEnv{
			GOOS:             "windows",
			LookPath:         psFound,
			UrgentConfigured: true,
			ProbeReport: func(context.Context, string) (DesktopProbeReport, error) {
				return DesktopProbeReport{
					OSBuild:            19044,
					OSDisplayVersion:   "21H2",
					QuietHoursProfile:  1,
					NotificationState:  5,
					GlobalToastEnabled: boolPtr(true),
					MissingShortcuts:   []string{"Claude Notify", "Codex Notify"},
				}, nil
			},
		})
		if !diag.Available || diag.UrgentSupported() || diag.FocusAssist != "priority_only" || diag.OSVersionLabel != "Windows 10 21H2 (Build 19044)" {
			t.Fatalf("unexpected Win10 21H2 diag: %+v", diag)
		}
		if got := diag.Summary(); got != "windows · Windows 10 21H2 (Build 19044) · 专注助手=仅优先通知" {
			t.Fatalf("Win10 Summary() = %q", got)
		}
		joined := strings.Join(diag.Warnings, "\n")
		for _, want := range []string{"专注助手", "不支持 Windows 11 scenario=\"urgent\"", "Windows 10 需要这些快捷方式", "Claude Notify、Codex Notify"} {
			if !strings.Contains(joined, want) {
				t.Fatalf("missing warning %q in:\n%s", want, joined)
			}
		}
	})

	t.Run("Win10 22H2 WSL1 全局通知关+单应用禁用", func(t *testing.T) {
		diag := DiagnoseDesktopWith(context.Background(), DesktopEnv{
			GOOS:       "linux",
			IsWSL:      func() bool { return true },
			WSLVersion: func() int { return 1 },
			LookPath:   psFound,
			ProbeReport: func(context.Context, string) (DesktopProbeReport, error) {
				return DesktopProbeReport{
					OSBuild:            19045,
					OSDisplayVersion:   "22H2",
					QuietHoursProfile:  0,
					NotificationState:  5,
					GlobalToastEnabled: boolPtr(false),
					DisabledApps:       []string{"AgentNotify.Desktop.Claude"},
				}, nil
			},
		})
		if !diag.Available || diag.Platform != "wsl" || diag.WSLVersion != 1 || diag.FocusAssist != "off" {
			t.Fatalf("unexpected Win10 WSL1 diag: %+v", diag)
		}
		joined := strings.Join(diag.Warnings, "\n")
		for _, want := range []string{"全局通知已关闭", "AgentNotify.Desktop.Claude", "WSL1"} {
			if !strings.Contains(joined, want) {
				t.Fatalf("missing warning %q in:\n%s", want, joined)
			}
		}
	})

	t.Run("Win11 23H2 WSL2 勿扰仅闹钟+全屏状态+urgent不降级", func(t *testing.T) {
		diag := DiagnoseDesktopWith(context.Background(), DesktopEnv{
			GOOS:             "linux",
			IsWSL:            func() bool { return true },
			WSLVersion:       func() int { return 2 },
			LookPath:         psFound,
			UrgentConfigured: true,
			ProbeReport: func(context.Context, string) (DesktopProbeReport, error) {
				return DesktopProbeReport{
					OSBuild:            22631,
					OSDisplayVersion:   "23H2",
					QuietHoursProfile:  2,
					NotificationState:  3,
					GlobalToastEnabled: boolPtr(true),
				}, nil
			},
		})
		if !diag.Available || !diag.UrgentSupported() || diag.WSLVersion != 2 || diag.FocusAssist != "alarms_only" {
			t.Fatalf("unexpected Win11 WSL2 diag: %+v", diag)
		}
		joined := strings.Join(diag.Warnings, "\n")
		for _, want := range []string{"勿扰模式当前已开启（仅闹钟）", "全屏应用"} {
			if !strings.Contains(joined, want) {
				t.Fatalf("missing warning %q in:\n%s", want, joined)
			}
		}
		if strings.Contains(joined, "自动降级") {
			t.Fatalf("Win11 should not warn about urgent downgrade:\n%s", joined)
		}
	})

	t.Run("Win11 24H2 WSL2 健康环境无告警", func(t *testing.T) {
		diag := DiagnoseDesktopWith(context.Background(), DesktopEnv{
			GOOS:             "linux",
			IsWSL:            func() bool { return true },
			WSLVersion:       func() int { return 2 },
			LookPath:         psFound,
			UrgentConfigured: true,
			ProbeReport: func(context.Context, string) (DesktopProbeReport, error) {
				return DesktopProbeReport{
					OSBuild:            26100,
					OSDisplayVersion:   "24H2",
					QuietHoursProfile:  0,
					NotificationState:  5,
					GlobalToastEnabled: boolPtr(true),
				}, nil
			},
		})
		if !diag.Available || len(diag.Warnings) != 0 {
			t.Fatalf("healthy Win11 should have no warnings: %+v", diag)
		}
	})

	t.Run("探针失败降级为友好提示", func(t *testing.T) {
		diag := DiagnoseDesktopWith(context.Background(), DesktopEnv{
			GOOS:     "windows",
			LookPath: psFound,
			ProbeReport: func(context.Context, string) (DesktopProbeReport, error) {
				return DesktopProbeReport{}, errors.New("probe timeout")
			},
		})
		if !diag.Available || len(diag.Warnings) != 1 || !strings.Contains(diag.Warnings[0], "未能读取 Windows 勿扰与通知状态") {
			t.Fatalf("unexpected probe failure diag: %+v", diag)
		}
	})
}

type fakeFileInfo struct{ dir bool }

func (f fakeFileInfo) Name() string       { return "powershell.exe" }
func (f fakeFileInfo) Size() int64        { return 1 }
func (f fakeFileInfo) Mode() os.FileMode  { return 0o755 }
func (f fakeFileInfo) ModTime() time.Time { return time.Time{} }
func (f fakeFileInfo) IsDir() bool        { return f.dir }
func (f fakeFileInfo) Sys() any           { return nil }

func TestDiagnoseDesktopWithPlatformsAndProbe(t *testing.T) {
	t.Run("windows available with probe warnings", func(t *testing.T) {
		diag := DiagnoseDesktopWith(context.Background(), DesktopEnv{
			GOOS:     "windows",
			LookPath: func(name string) (string, error) { return `C:\Windows\System32\powershell.exe`, nil },
			Probe: func(_ context.Context, ps string) []string {
				if !strings.Contains(ps, "powershell.exe") {
					t.Errorf("unexpected ps path: %s", ps)
				}
				return []string{"系统当前开启免打扰模式"}
			},
		})
		if !diag.Available || diag.Platform != "windows" || diag.Err != nil {
			t.Fatalf("unexpected diag: %+v", diag)
		}
		if !slices.Equal(diag.Warnings, []string{"系统当前开启免打扰模式"}) {
			t.Fatalf("warnings = %v", diag.Warnings)
		}
	})

	t.Run("wsl falls back to interop powershell path", func(t *testing.T) {
		diag := DiagnoseDesktopWith(context.Background(), DesktopEnv{
			GOOS:  "linux",
			IsWSL: func() bool { return true },
			LookPath: func(name string) (string, error) {
				if name == wslPowerShellPath {
					return name, nil
				}
				return "", errors.New("not in PATH")
			},
			Stat: func(name string) (os.FileInfo, error) {
				if name == wslPowerShellPath {
					return fakeFileInfo{}, nil
				}
				return nil, os.ErrNotExist
			},
		})
		if !diag.Available || diag.Platform != "wsl" || diag.PowerShellPath != wslPowerShellPath {
			t.Fatalf("unexpected WSL diag: %+v", diag)
		}
	})

	t.Run("wsl missing powershell reports error", func(t *testing.T) {
		diag := DiagnoseDesktopWith(context.Background(), DesktopEnv{
			GOOS:     "linux",
			IsWSL:    func() bool { return true },
			LookPath: func(string) (string, error) { return "", errors.New("missing") },
			Stat:     func(string) (os.FileInfo, error) { return nil, os.ErrNotExist },
		})
		if diag.Available || diag.Platform != "wsl" || diag.Err == nil || !strings.Contains(diag.Err.Error(), "powershell.exe") {
			t.Fatalf("unexpected diag: %+v", diag)
		}
	})

	t.Run("non-wsl linux unsupported", func(t *testing.T) {
		diag := DiagnoseDesktopWith(context.Background(), DesktopEnv{
			GOOS:  "linux",
			IsWSL: func() bool { return false },
		})
		if diag.Available || diag.Platform != "linux" || diag.Err == nil {
			t.Fatalf("unexpected diag: %+v", diag)
		}
	})
}

func TestToastContractMatchesMagpiePlugin(t *testing.T) {
	pluginPS1Path := filepath.Join("..", "..", "magpie-plugin", "toast.ps1")
	pluginPS1Bytes, err := os.ReadFile(pluginPS1Path)
	if errors.Is(err, os.ErrNotExist) {
		t.Skip("magpie-plugin sibling directory not present")
	}
	if err != nil {
		t.Fatal(err)
	}
	norm := func(s string) string { return strings.ReplaceAll(s, "\r\n", "\n") }
	if norm(toastScript) != norm(string(pluginPS1Bytes)) {
		t.Fatal("internal/notify/toast.ps1 drifted from magpie-plugin/toast.ps1")
	}

	// 校验每个目录 Agent 均已嵌入图标，且双端 icons/*.png 文件集合与 sha256 完全一致
	for _, spec := range config.AgentCatalog() {
		if len(embeddedAgentIcons[spec.ID]) == 0 {
			t.Fatalf("agent %q missing embedded desktop icon", spec.ID)
		}
	}
	goIcons := readPNGHashes(t, "icons")
	jsIcons := readPNGHashes(t, filepath.Join("..", "..", "magpie-plugin", "icons"))
	if len(goIcons) != len(jsIcons) {
		t.Fatalf("icon file count drift: go=%v js=%v", goIcons, jsIcons)
	}
	for name, hash := range goIcons {
		if jsIcons[name] != hash {
			t.Fatalf("icon %s sha256 mismatch: go=%x js=%x", name, hash, jsIcons[name])
		}
	}

	// 校验每个可订阅事件的过期时长与 urgent 资格与 magpie-plugin/page/events-schema.js 保持一致
	eventsJSBytes, err := os.ReadFile(filepath.Join("..", "..", "magpie-plugin", "page", "events-schema.js"))
	if err != nil {
		t.Fatal(err)
	}
	eventsJS := string(eventsJSBytes)
	for _, spec := range config.EventCatalog() {
		if !spec.Subscribable {
			continue
		}
		needle := `id: "` + spec.ID + `"`
		idx := strings.Index(eventsJS, needle)
		if idx < 0 {
			t.Fatalf("magpie-plugin/page/events-schema.js missing event %q", spec.ID)
		}
		blockEnd := strings.Index(eventsJS[idx:], "toastUrgentEligible:")
		if blockEnd < 0 {
			t.Fatalf("events-schema.js missing toastUrgentEligible for %q", spec.ID)
		}
		block := eventsJS[idx : idx+blockEnd+30]
		wantExp := "toastExpirationSeconds: " + strconv.Itoa(spec.ToastExpirationSeconds)
		if !strings.Contains(block, wantExp) {
			t.Fatalf("event %q expiration mismatch in events-schema.js: want %q in %s", spec.ID, wantExp, block)
		}
		wantUrg := "toastUrgentEligible: false"
		if spec.ToastUrgentEligible {
			wantUrg = "toastUrgentEligible: true"
		}
		if !strings.Contains(block, wantUrg) {
			t.Fatalf("event %q urgent mismatch in events-schema.js: want %q in %s", spec.ID, wantUrg, block)
		}
	}
}

func readPNGHashes(t *testing.T, dir string) map[string][32]byte {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][32]byte{}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".png") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		out[e.Name()] = sha256.Sum256(data)
	}
	return out
}
