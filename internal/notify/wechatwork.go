package notify

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/flashzzw/agent-notify/internal/config"
)

// WechatWorkSender sends notifications via WeChat Work (企业微信) group bot webhook.
type WechatWorkSender struct {
	webhookURL string
	httpClient *http.Client
}

// NewWechatWorkSender creates a new WechatWorkSender with the given webhook URL.
func NewWechatWorkSender(webhookURL string) *WechatWorkSender {
	return &WechatWorkSender{
		webhookURL: webhookURL,
		httpClient: &http.Client{},
	}
}

func (s *WechatWorkSender) Name() string { return "wechat-work" }

// Send uses plain text so notifications also display in WeChat.
func (s *WechatWorkSender) Send(ctx context.Context, msg Message) error {
	if s.webhookURL == "" {
		return fmt.Errorf("wechat-work: webhook_url is empty")
	}

	payload := map[string]any{
		"msgtype": "text",
		"text": map[string]any{
			"content": s.buildText(msg),
		},
	}

	status, body, err := postJSON(ctx, s.httpClient, "wechat-work", s.webhookURL, payload, nil)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return fmt.Errorf("wechat-work: unexpected status %d", status)
	}

	var result struct {
		ErrCode *int `json:"errcode"`
	}
	if err := json.Unmarshal(body, &result); err != nil || result.ErrCode == nil {
		return fmt.Errorf("wechat-work: invalid API response")
	}
	if *result.ErrCode != 0 {
		return fmt.Errorf("wechat-work: api error code=%d", *result.ErrCode)
	}

	return nil
}

// buildText preserves the original notifier's layout and reserves space for
// metadata within WeCom's 2048-byte UTF-8 text limit.
func (s *WechatWorkSender) buildText(msg Message) string {
	title := msg.Title
	if !msg.CustomTitle && title == FormatTitle(msg.Agent, msg.Event) {
		title = appDisplayName(msg.Agent) + " · " + eventDisplayName(msg.Event)
	}
	prefix := config.EventEmoji(msg.Event) + " " + truncateUTF8Bytes(title, 240) + "\n消息内容：\n"
	metadata := []string{"时间：" + time.Now().Format("2006-01-02 15:04:05")}
	if workspace := strings.TrimSpace(msg.Workspace); workspace != "" {
		if project := projectBase(workspace); project != "" {
			metadata = append(metadata, "项目："+truncateUTF8Bytes(project, 160))
		}
		metadata = append(metadata, "工作目录："+truncateUTF8Bytes(workspace, 400))
	}
	if msg.SessionID != "" {
		metadata = append(metadata, "会话："+truncateUTF8Bytes(msg.SessionID, 80))
	}
	suffix := "\n" + strings.Join(metadata, "\n")
	return prefix + truncateUTF8Bytes(msg.Body, 2048-len(prefix)-len(suffix)) + suffix
}
