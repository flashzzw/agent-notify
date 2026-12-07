package notify

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/flashzzw/agent-notify/internal/config"
)

const (
	defaultNtfyServer = "https://ntfy.sh"
	defaultBarkServer = "https://api.day.app"
)

var (
	ntfyTagAgentPattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	ntfyEventTags       = map[string]string{
		"permission_required": "bell",
		"input_required":      "keyboard",
		"run_completed":       "white_check_mark",
		"run_failed":          "x",
		"run_interrupted":     "stop_sign",
		"subagent_completed":  "robot",
		"tool_failed":         "warning",
		"account":             "key",
		"test":                "bell",
	}
)

// NtfySender 通过 ntfy JSON 发布接口推送通知，避免 HTTP 请求头无法承载中文标题的限制。
type NtfySender struct {
	cfg        config.NtfyChannelConfig
	httpClient *http.Client
}

func NewNtfySender(cfg config.NtfyChannelConfig) *NtfySender {
	return &NtfySender{cfg: cfg, httpClient: &http.Client{}}
}

func (s *NtfySender) Name() string { return "ntfy" }

func (s *NtfySender) Send(ctx context.Context, msg Message) error {
	if err := config.ValidateNtfy(s.cfg); err != nil {
		return fmt.Errorf("ntfy: %w", err)
	}
	server := strings.TrimRight(strings.TrimSpace(s.cfg.Server), "/")
	if server == "" {
		server = defaultNtfyServer
	}
	headers := map[string]string{}
	if token := strings.TrimSpace(s.cfg.Token); token != "" {
		headers["Authorization"] = "Bearer " + token
	}
	payload := map[string]any{
		"topic":    strings.TrimSpace(s.cfg.Topic),
		"title":    truncateUTF8Bytes(resolvedRemoteTitle(msg), remoteTitleMaxBytes),
		"message":  formatRemoteBody(msg, ntfyBodyMaxBytes),
		"priority": ntfyPriority(s.cfg.Priority, msg.Event),
		"tags":     ntfyTags(msg),
	}
	_, body, err := postJSON(ctx, s.httpClient, "ntfy", server, payload, headers)
	if err != nil {
		return err
	}
	var obj map[string]any
	if err := json.Unmarshal(body, &obj); err != nil || obj == nil {
		return fmt.Errorf("ntfy: invalid API response")
	}
	return nil
}

func ntfyPriority(configured, event string) int {
	if n, err := strconv.Atoi(strings.TrimSpace(configured)); err == nil && n >= 1 && n <= 5 {
		return n
	}
	if IsToastUrgentEvent(event) {
		return 4
	}
	if event == "run_interrupted" || event == "subagent_completed" {
		return 2
	}
	return 3
}

func ntfyTags(msg Message) []string {
	tag := ntfyEventTags[msg.Event]
	if tag == "" {
		tag = "bell"
	}
	tags := []string{tag}
	agent := strings.ToLower(strings.TrimSpace(config.NormalizeAgent(msg.Agent)))
	if agent == "" {
		agent = strings.ToLower(strings.TrimSpace(msg.Agent))
	}
	if agent != "" && ntfyTagAgentPattern.MatchString(agent) {
		tags = append(tags, agent)
	}
	return tags
}

// BarkSender 通过 Bark v2 JSON 推送（POST <server>/push），device_key 放在请求体而非 URL 中。
type BarkSender struct {
	cfg        config.BarkChannelConfig
	httpClient *http.Client
}

func NewBarkSender(cfg config.BarkChannelConfig) *BarkSender {
	return &BarkSender{cfg: cfg, httpClient: &http.Client{}}
}

func (s *BarkSender) Name() string { return "bark" }

func (s *BarkSender) Send(ctx context.Context, msg Message) error {
	if err := config.ValidateBark(s.cfg); err != nil {
		return fmt.Errorf("bark: %w", err)
	}
	server := strings.TrimRight(strings.TrimSpace(s.cfg.Server), "/")
	if server == "" {
		server = defaultBarkServer
	}
	payload := map[string]any{
		"device_key": strings.TrimSpace(s.cfg.DeviceKey),
		"title":      truncateUTF8Bytes(config.EventEmoji(msg.Event)+" "+resolvedRemoteTitle(msg), remoteTitleMaxBytes),
		"body":       formatRemoteBody(msg, barkBodyMaxBytes),
	}
	if group := strings.TrimSpace(s.cfg.Group); group != "" {
		payload["group"] = group
	}
	if sound := strings.TrimSpace(s.cfg.Sound); sound != "" {
		payload["sound"] = sound
	}
	if IsToastUrgentEvent(msg.Event) {
		payload["level"] = "timeSensitive"
	}
	_, body, err := postJSON(ctx, s.httpClient, "bark", server+"/push", payload, nil)
	if err != nil {
		return err
	}
	var res struct {
		Code *int `json:"code"`
	}
	if err := json.Unmarshal(body, &res); err != nil || res.Code == nil {
		return fmt.Errorf("bark: invalid API response")
	}
	if *res.Code != 200 {
		return fmt.Errorf("bark: api error code=%d", *res.Code)
	}
	return nil
}

// DingTalkSender 通过钉钉自定义机器人 Webhook 发送纯文本通知，支持可选 HMAC-SHA256 加签。
type DingTalkSender struct {
	cfg        config.DingTalkChannelConfig
	httpClient *http.Client
}

func NewDingTalkSender(cfg config.DingTalkChannelConfig) *DingTalkSender {
	return &DingTalkSender{cfg: cfg, httpClient: &http.Client{}}
}

func (s *DingTalkSender) Name() string { return "dingtalk" }

func (s *DingTalkSender) Send(ctx context.Context, msg Message) error {
	if err := config.ValidateDingTalk(s.cfg); err != nil {
		return fmt.Errorf("dingtalk: %w", err)
	}
	targetURL, err := signDingTalkURL(strings.TrimSpace(s.cfg.WebhookURL), strings.TrimSpace(s.cfg.Secret), time.Now())
	if err != nil {
		return fmt.Errorf("dingtalk: invalid webhook request")
	}
	payload := map[string]any{
		"msgtype": "text",
		"text": map[string]any{
			"content": formatRemotePlainText(msg, dingTalkTextMaxBytes),
		},
	}
	_, body, err := postJSON(ctx, s.httpClient, "dingtalk", targetURL, payload, nil)
	if err != nil {
		return err
	}
	var res struct {
		ErrCode *int `json:"errcode"`
	}
	if err := json.Unmarshal(body, &res); err != nil || res.ErrCode == nil {
		return fmt.Errorf("dingtalk: invalid API response")
	}
	if *res.ErrCode != 0 {
		return fmt.Errorf("dingtalk: api error code=%d", *res.ErrCode)
	}
	return nil
}

// signDingTalkURL 按钉钉机器人官方加签规范计算 timestamp 与 HMAC-SHA256 Base64 签名并附入查询参数。
func signDingTalkURL(rawURL, secret string, ts time.Time) (string, error) {
	if secret == "" {
		return rawURL, nil
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", err
	}
	millis := strconv.FormatInt(ts.UnixMilli(), 10)
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(millis + "\n" + secret))
	sign := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	q := u.Query()
	q.Set("timestamp", millis)
	q.Set("sign", sign)
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// SlackSender 通过 Slack Incoming Webhook 发送纯文本消息（接受 HTTP 200 纯文本 "ok"）。
type SlackSender struct {
	webhookURL string
	httpClient *http.Client
}

func NewSlackSender(webhookURL string) *SlackSender {
	return &SlackSender{webhookURL: strings.TrimSpace(webhookURL), httpClient: &http.Client{}}
}

func (s *SlackSender) Name() string { return "slack" }

func (s *SlackSender) Send(ctx context.Context, msg Message) error {
	if err := config.ValidateSlack(s.webhookURL); err != nil {
		return fmt.Errorf("slack: %w", err)
	}
	payload := map[string]any{
		"text": formatRemotePlainText(msg, slackTextMaxBytes),
	}
	_, _, err := postJSON(ctx, s.httpClient, "slack", s.webhookURL, payload, nil)
	return err
}

// WebhookSender 向用户自定义 HTTP(S) 接口 POST 稳定结构化事件 JSON（v1，与 magpie-plugin 同构）。
type WebhookSender struct {
	cfg        config.WebhookChannelConfig
	httpClient *http.Client
}

func NewWebhookSender(cfg config.WebhookChannelConfig) *WebhookSender {
	return &WebhookSender{cfg: cfg, httpClient: &http.Client{}}
}

func (s *WebhookSender) Name() string { return "webhook" }

func (s *WebhookSender) Send(ctx context.Context, msg Message) error {
	if err := config.ValidateCustomWebhook(s.cfg); err != nil {
		return fmt.Errorf("webhook: %w", err)
	}
	headers := map[string]string{}
	if val := strings.TrimSpace(s.cfg.HeaderValue); val != "" {
		name := strings.TrimSpace(s.cfg.HeaderName)
		if name == "" {
			name = "Authorization"
		}
		headers[name] = val
	}
	agentID := config.NormalizeAgent(msg.Agent)
	if agentID == "" {
		agentID = strings.TrimSpace(msg.Agent)
	}
	payload := map[string]any{
		"version":   1,
		"sentAt":    time.Now().UTC().Format(time.RFC3339),
		"kind":      msg.Event,
		"source":    "standalone",
		"emoji":     config.EventEmoji(msg.Event),
		"title":     resolvedRemoteTitle(msg),
		"body":      msg.Body,
		"agent":     agentID,
		"agentName": appDisplayName(msg.Agent),
		"kindLabel": eventDisplayName(msg.Event),
		"project":   projectBase(msg.Workspace),
		"cwd":       strings.TrimSpace(msg.Workspace),
		"sessionId": msg.SessionID,
		"tool":      msg.Tool,
		"model":     msg.Model,
	}
	_, _, err := postJSON(ctx, s.httpClient, "webhook", strings.TrimSpace(s.cfg.URL), payload, headers)
	return err
}
