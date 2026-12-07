package notify_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/flashzzw/agent-notify/internal/config"
	"github.com/flashzzw/agent-notify/internal/notify"
)

func TestNtfySenderProtocolPriorityTagsAndRedaction(t *testing.T) {
	var gotAuth string
	var gotPayload map[string]any
	status := http.StatusOK
	respBody := `{"id":"msg1"}`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotPayload = nil
		if err := json.NewDecoder(r.Body).Decode(&gotPayload); err != nil {
			t.Error(err)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(respBody))
	}))
	defer srv.Close()

	sender := notify.NewNtfySender(config.NtfyChannelConfig{
		Enabled:  true,
		Topic:    "agent_alerts",
		Server:   srv.URL,
		Token:    "tk_never_leak",
		Priority: "auto",
	})
	msg := notify.Message{
		Agent:     "claude",
		Event:     "permission_required",
		Title:     "Claude Code 等待授权",
		Body:      "需要执行命令 " + strings.Repeat("中文", 2000),
		Workspace: "/work/agent-notify",
		Tool:      "Bash",
	}
	if err := sender.Send(context.Background(), msg); err != nil {
		t.Fatalf("ntfy send failed: %v", err)
	}
	if gotAuth != "Bearer tk_never_leak" {
		t.Fatalf("Authorization = %q, want Bearer token", gotAuth)
	}
	if gotPayload["topic"] != "agent_alerts" || gotPayload["priority"] != float64(4) {
		t.Fatalf("unexpected payload: %#v", gotPayload)
	}
	bodyStr, _ := gotPayload["message"].(string)
	if len(bodyStr) > 3800 || !utf8.ValidString(bodyStr) || !strings.Contains(bodyStr, "项目：agent-notify") {
		t.Fatalf("ntfy message byte safety/metadata failed: len=%d valid=%v", len(bodyStr), utf8.ValidString(bodyStr))
	}
	tags, _ := gotPayload["tags"].([]any)
	if len(tags) != 2 || tags[0] != "bell" || tags[1] != "claude" {
		t.Fatalf("tags = %#v, want [bell claude]", tags)
	}

	// 通过公开 Send() 验证不同事件在 auto / 默认 / 显式 priority 下的真实载荷优先级，及根路径不输出异常项目名
	for _, tc := range []struct {
		name      string
		priority  string
		event     string
		workspace string
		wantPrio  float64
	}{
		{name: "low event auto", priority: "auto", event: "subagent_completed", workspace: "/", wantPrio: 2},
		{name: "normal event empty", priority: "", event: "run_completed", workspace: `C:\`, wantPrio: 3},
		{name: "fixed override", priority: "5", event: "run_completed", workspace: "", wantPrio: 5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := notify.NewNtfySender(config.NtfyChannelConfig{
				Enabled:  true,
				Topic:    "agent_alerts",
				Server:   srv.URL,
				Priority: tc.priority,
			})
			if err := s.Send(context.Background(), notify.Message{
				Agent:     "claude",
				Event:     tc.event,
				Title:     "t",
				Body:      "b",
				Workspace: tc.workspace,
			}); err != nil {
				t.Fatalf("send failed: %v", err)
			}
			if gotPayload["priority"] != tc.wantPrio {
				t.Fatalf("priority = %v, want %v", gotPayload["priority"], tc.wantPrio)
			}
			if m, _ := gotPayload["message"].(string); strings.Contains(m, "项目：") {
				t.Fatalf("root or empty workspace must not emit 项目：line, got %q", m)
			}
		})
	}

	// 非 JSON 响应与 HTTP 错误不得泄露 token 或 URL
	respBody = "not-json"
	if err := sender.Send(context.Background(), msg); err == nil || strings.Contains(err.Error(), "tk_never_leak") || strings.Contains(err.Error(), srv.URL) {
		t.Fatalf("unexpected invalid response err: %v", err)
	}
	status = http.StatusUnauthorized
	respBody = "tk_never_leak " + srv.URL
	if err := sender.Send(context.Background(), msg); err == nil || !strings.Contains(err.Error(), "401") || strings.Contains(err.Error(), "tk_never_leak") {
		t.Fatalf("unexpected 401 err: %v", err)
	}
}

func TestBarkSenderDeviceKeyInBodyUrgentLevelAndErrors(t *testing.T) {
	var gotPath string
	var gotPayload map[string]any
	respBody := `{"code":200,"message":"success"}`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotPayload = nil
		if err := json.NewDecoder(r.Body).Decode(&gotPayload); err != nil {
			t.Error(err)
		}
		_, _ = w.Write([]byte(respBody))
	}))
	defer srv.Close()

	sender := notify.NewBarkSender(config.BarkChannelConfig{
		Enabled:   true,
		DeviceKey: "bark_secret_device_key",
		Server:    srv.URL + "/",
		Group:     "Coding",
		Sound:     "bell",
	})
	if err := sender.Send(context.Background(), notify.Message{
		Agent: "codex",
		Event: "run_failed",
		Title: "Codex 运行失败",
		Body:  "构建失败",
	}); err != nil {
		t.Fatalf("bark send failed: %v", err)
	}
	if gotPath != "/push" || strings.Contains(gotPath, "bark_secret_device_key") {
		t.Fatalf("unexpected path: %q", gotPath)
	}
	if gotPayload["device_key"] != "bark_secret_device_key" || gotPayload["group"] != "Coding" || gotPayload["sound"] != "bell" || gotPayload["level"] != "timeSensitive" {
		t.Fatalf("unexpected bark payload: %#v", gotPayload)
	}

	// 普通事件不加 level=timeSensitive
	if err := sender.Send(context.Background(), notify.Message{Agent: "codex", Event: "run_completed", Title: "完成", Body: "ok"}); err != nil {
		t.Fatal(err)
	}
	if _, hasLevel := gotPayload["level"]; hasLevel {
		t.Fatalf("non-urgent bark message should not set level: %#v", gotPayload)
	}

	// API 非 200 错误不泄露 device_key
	respBody = `{"code":400,"message":"bark_secret_device_key invalid"}`
	if err := sender.Send(context.Background(), notify.Message{Agent: "codex", Event: "run_completed", Title: "t", Body: "b"}); err == nil || !strings.Contains(err.Error(), "code=400") || strings.Contains(err.Error(), "bark_secret_device_key") {
		t.Fatalf("unexpected bark api error: %v", err)
	}
}

func TestDingTalkSenderHMACSignatureAndAPIValidation(t *testing.T) {
	var gotQuery string
	var gotTimestamp, gotSign string
	var gotPayload map[string]any
	respBody := `{"errcode":0,"errmsg":"ok"}`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		gotTimestamp = r.URL.Query().Get("timestamp")
		gotSign = r.URL.Query().Get("sign")
		gotPayload = nil
		if err := json.NewDecoder(r.Body).Decode(&gotPayload); err != nil {
			t.Error(err)
		}
		_, _ = w.Write([]byte(respBody))
	}))
	defer srv.Close()

	secret := "SEC_test_signing_key_xyz"
	sender := notify.NewDingTalkSender(config.DingTalkChannelConfig{
		Enabled:    true,
		WebhookURL: srv.URL + "/robot/send?access_token=ding_secret_tok",
		Secret:     secret,
	})

	before := time.Now().Add(-time.Second).UnixMilli()
	if err := sender.Send(context.Background(), notify.Message{
		Agent:     "omo",
		Event:     "input_required",
		Title:     "OMO 等待输入",
		Body:      "请确认方案",
		Workspace: "/repo/demo",
	}); err != nil {
		t.Fatalf("dingtalk send failed: %v", err)
	}
	after := time.Now().Add(time.Second).UnixMilli()

	// 独立验算 timestamp 合法范围与 HMAC-SHA256 签名
	tsMillis, err := strconv.ParseInt(gotTimestamp, 10, 64)
	if err != nil || tsMillis < before || tsMillis > after {
		t.Fatalf("timestamp %q out of expected window [%d, %d]", gotTimestamp, before, after)
	}
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(gotTimestamp + "\n" + secret))
	wantSign := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	if gotSign != wantSign || !strings.Contains(gotQuery, "access_token=ding_secret_tok") {
		t.Fatalf("signature mismatch: ts=%q sign=%q want=%q rawQuery=%q", gotTimestamp, gotSign, wantSign, gotQuery)
	}
	if gotPayload["msgtype"] != "text" {
		t.Fatalf("unexpected dingtalk payload: %#v", gotPayload)
	}
	textObj, _ := gotPayload["text"].(map[string]any)
	content, _ := textObj["content"].(string)
	if !strings.Contains(content, "请确认方案") || !strings.Contains(content, "项目：demo") {
		t.Fatalf("unexpected dingtalk content: %q", content)
	}

	// API 错误不泄露 access_token / secret
	respBody = `{"errcode":310000,"errmsg":"sign not match ding_secret_tok"}`
	if err := sender.Send(context.Background(), notify.Message{Agent: "omo", Event: "run_completed", Title: "t", Body: "b"}); err == nil || !strings.Contains(err.Error(), "310000") || strings.Contains(err.Error(), "ding_secret_tok") || strings.Contains(err.Error(), secret) {
		t.Fatalf("unexpected dingtalk api err: %v", err)
	}
}

func TestSlackAndCustomWebhookSendersAndTimeoutRedaction(t *testing.T) {
	// 1. Slack：接收纯文本 "ok"
	var slackBody map[string]any
	slackSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&slackBody); err != nil {
			t.Error(err)
		}
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte("ok"))
	}))
	defer slackSrv.Close()

	slackSender := notify.NewSlackSender(slackSrv.URL + "/services/T1/B2/slack_secret")
	if err := slackSender.Send(context.Background(), notify.Message{Agent: "claude", Event: "run_completed", Title: "完成", Body: "已修复"}); err != nil {
		t.Fatalf("slack send failed: %v", err)
	}
	text, _ := slackBody["text"].(string)
	if !strings.Contains(text, "完成") || !strings.Contains(text, "已修复") {
		t.Fatalf("unexpected slack text: %q", text)
	}

	// 2. Custom Webhook：v1 结构化 JSON（与 magpie-plugin 同构使用 cwd 字段）+ 自定义认证头 + HTTP 204
	var gotHeader, gotCT string
	var webhookPayload map[string]any
	whSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotHeader = r.Header.Get("X-Notify-Auth")
		gotCT = r.Header.Get("Content-Type")
		webhookPayload = nil
		if err := json.NewDecoder(r.Body).Decode(&webhookPayload); err != nil {
			t.Error(err)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer whSrv.Close()

	whSender := notify.NewWebhookSender(config.WebhookChannelConfig{
		Enabled:     true,
		URL:         whSrv.URL + "/hook?token=wh_secret",
		HeaderName:  "X-Notify-Auth",
		HeaderValue: "secret-header-val",
	})
	before := time.Now().UTC().Add(-2 * time.Second)
	if err := whSender.Send(context.Background(), notify.Message{
		Agent:     "claude_code",
		Event:     "permission_required",
		Title:     "等待授权",
		Body:      "需要执行测试",
		Workspace: "/work/my-app",
		SessionID: "sess-123",
		Tool:      "Bash",
		Model:     "claude-opus",
	}); err != nil {
		t.Fatalf("webhook send failed: %v", err)
	}
	after := time.Now().UTC().Add(2 * time.Second)
	if gotHeader != "secret-header-val" || !strings.HasPrefix(gotCT, "application/json") {
		t.Fatalf("headers mismatch: auth=%q ct=%q", gotHeader, gotCT)
	}
	sentAtStr, _ := webhookPayload["sentAt"].(string)
	sentAt, err := time.Parse(time.RFC3339, sentAtStr)
	if err != nil || sentAt.Before(before) || sentAt.After(after) {
		t.Fatalf("sentAt %q invalid or out of window [%v, %v]", sentAtStr, before, after)
	}
	if _, hasOldWorkspaceKey := webhookPayload["workspace"]; hasOldWorkspaceKey {
		t.Fatalf("webhook payload should use cwd instead of workspace: %#v", webhookPayload)
	}
	if webhookPayload["version"] != float64(1) || webhookPayload["source"] != "standalone" ||
		webhookPayload["agent"] != "claude" || webhookPayload["kind"] != "permission_required" ||
		webhookPayload["project"] != "my-app" || webhookPayload["cwd"] != "/work/my-app" ||
		webhookPayload["tool"] != "Bash" || webhookPayload["model"] != "claude-opus" {
		t.Fatalf("unexpected webhook v1 payload: %#v", webhookPayload)
	}

	// 根路径不会产生异常 project 名（如 "C:" 或 "/"）
	if err := whSender.Send(context.Background(), notify.Message{
		Agent:     "claude",
		Event:     "run_completed",
		Title:     "t",
		Body:      "b",
		Workspace: `C:\`,
	}); err != nil {
		t.Fatalf("webhook root path send failed: %v", err)
	}
	if webhookPayload["project"] != "" || webhookPayload["cwd"] != `C:\` {
		t.Fatalf("root workspace project = %q cwd = %q, want empty project", webhookPayload["project"], webhookPayload["cwd"])
	}

	// 3. 超时错误分类且不泄露 URL 中的秘钥
	slowSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(500 * time.Millisecond):
		case <-r.Context().Done():
		}
	}))
	defer slowSrv.Close()
	timeoutSender := notify.NewSlackSender(slowSrv.URL + "/services/T/B/timeout_secret")
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	err = timeoutSender.Send(ctx, notify.Message{Agent: "claude", Event: "run_completed", Title: "t", Body: "b"})
	if err == nil || !strings.Contains(err.Error(), "request timeout") || strings.Contains(err.Error(), "timeout_secret") {
		t.Fatalf("unexpected timeout err: %v", err)
	}
}
