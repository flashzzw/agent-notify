package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/flashzzw/agent-notify/internal/config"
)

const (
	defaultHTTPTimeout   = 10 * time.Second
	maxResponseBodyBytes = 64 * 1024
	remoteTitleMaxBytes  = 256
	ntfyBodyMaxBytes     = 3800
	barkBodyMaxBytes     = 3200
	dingTalkTextMaxBytes = 4000
	slackTextMaxBytes    = 16384
)

// postJSON 是所有远程 HTTP 渠道共用的受控传输封装：
// 1. 保留调用方截止时间，未设时施加 10s 兜底；
// 2. 限流读取响应体；
// 3. 任何传输错误与非 2xx 错误绝不暴露请求 URL、凭据或原始响应正文。
func postJSON(ctx context.Context, client *http.Client, channelName, targetURL string, payload any, headers map[string]string) (int, []byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, defaultHTTPTimeout)
		defer cancel()
	}
	if client == nil {
		client = &http.Client{}
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return 0, nil, fmt.Errorf("%s: marshal payload: %w", channelName, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(body))
	if err != nil {
		return 0, nil, fmt.Errorf("%s: invalid request URL", channelName)
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	for k, v := range headers {
		name := strings.TrimSpace(k)
		if name == "" || config.IsForbiddenWebhookHeader(name) {
			continue
		}
		req.Header.Set(name, v)
	}

	resp, err := client.Do(req)
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return 0, nil, fmt.Errorf("%s: request timeout", channelName)
		}
		if errors.Is(ctx.Err(), context.Canceled) {
			return 0, nil, fmt.Errorf("%s: request canceled", channelName)
		}
		return 0, nil, fmt.Errorf("%s: send request failed", channelName)
	}
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, maxResponseBodyBytes))
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return resp.StatusCode, nil, fmt.Errorf("%s: unexpected status %d", channelName, resp.StatusCode)
	}
	return resp.StatusCode, respBody, nil
}

// truncateUTF8Bytes 按 UTF-8 字节上限截断，不拆开多字节汉字或 emoji。
func truncateUTF8Bytes(text string, maxBytes int) string {
	text = strings.ToValidUTF8(text, "")
	if maxBytes <= 0 {
		return ""
	}
	if len(text) <= maxBytes {
		return text
	}
	ellipsis := "…"
	if maxBytes <= len(ellipsis) {
		return ""
	}
	end := maxBytes - len(ellipsis)
	for end > 0 && !utf8.RuneStart(text[end]) {
		end--
	}
	return text[:end] + ellipsis
}

func resolvedRemoteTitle(msg Message) string {
	title := strings.TrimSpace(msg.Title)
	if title == "" {
		return appDisplayName(msg.Agent) + " · " + eventDisplayName(msg.Event)
	}
	if !msg.CustomTitle && title == FormatTitle(msg.Agent, msg.Event) {
		return appDisplayName(msg.Agent) + " · " + eventDisplayName(msg.Event)
	}
	return title
}

// formatRemoteBody 将正文与项目/会话/工具等精简元数据拼接为适配推送渠道的纯文本，
// 优先保留元数据并按 UTF-8 字节安全裁剪正文。
func formatRemoteBody(msg Message, maxBytes int) string {
	var meta []string
	if project := projectBase(msg.Workspace); project != "" {
		meta = append(meta, "项目："+truncateUTF8Bytes(project, 120))
	}
	if tool := strings.TrimSpace(msg.Tool); tool != "" {
		meta = append(meta, "工具："+truncateUTF8Bytes(tool, 120))
	}
	if model := strings.TrimSpace(msg.Model); model != "" {
		meta = append(meta, "模型："+truncateUTF8Bytes(model, 80))
	}
	if msg.SessionID != "" {
		meta = append(meta, "会话："+truncateUTF8Bytes(msg.SessionID, 80))
	}

	body := strings.TrimSpace(msg.Body)
	if len(meta) == 0 {
		if body == "" {
			return truncateUTF8Bytes(resolvedRemoteTitle(msg), maxBytes)
		}
		return truncateUTF8Bytes(body, maxBytes)
	}
	metaBlock := strings.Join(meta, "\n")
	if body == "" {
		return truncateUTF8Bytes(metaBlock, maxBytes)
	}
	budget := maxBytes - len(metaBlock) - len("\n\n")
	if budget < 16 {
		return truncateUTF8Bytes(body+"\n\n"+metaBlock, maxBytes)
	}
	return truncateUTF8Bytes(body, budget) + "\n\n" + metaBlock
}

// formatRemotePlainText 组合「emoji + 标题 + 正文/元数据」，供无独立标题字段的群机器人渠道使用。
func formatRemotePlainText(msg Message, maxBytes int) string {
	header := config.EventEmoji(msg.Event) + " " + truncateUTF8Bytes(resolvedRemoteTitle(msg), remoteTitleMaxBytes)
	bodyBudget := maxBytes - len(header) - 1
	if bodyBudget < 32 {
		return truncateUTF8Bytes(header, maxBytes)
	}
	body := formatRemoteBody(msg, bodyBudget)
	if body == "" {
		return header
	}
	return header + "\n" + body
}
