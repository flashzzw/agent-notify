package notify

import (
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/flashzzw/agent-notify/internal/common"
)

// HKCU registration gives unpackaged apps a stable name. No activation handler is installed.
//
//go:embed toast.ps1
var toastScript string

// WindowsSender uses Windows PowerShell on native Windows and WSL.
// XML-escaped Base64 payloads never become executable code.
type WindowsSender struct {
	run    Runner
	urgent bool
}

func NewWindowsSender(run Runner) *WindowsSender {
	return NewWindowsSenderWithUrgent(run, false)
}

// NewWindowsSenderWithUrgent 创建支持 Win11 urgent opt-in 的 Windows Toast 发送器。
func NewWindowsSenderWithUrgent(run Runner, urgent bool) *WindowsSender {
	if run == nil {
		run = DefaultRunner
	}
	return &WindowsSender{run: run, urgent: urgent}
}

func (s *WindowsSender) Name() string { return "system" }

func (s *WindowsSender) Send(ctx context.Context, msg Message) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	request, err := json.Marshal(BuildToastRequest(ToastInput{
		Agent:       msg.Agent,
		Event:       msg.Event,
		Title:       msg.Title,
		Body:        msg.Body,
		Attribution: attributionText(msg),
		Urgent:      s.urgent,
	}))
	if err != nil {
		return fmt.Errorf("encode Windows notification: %w", err)
	}
	// Keep images and message text off the Windows command line (32K limit).
	// Base64 on stdin also avoids PowerShell console code-page conversions.
	input := strings.NewReader(base64.StdEncoding.EncodeToString(request))
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
	}
	if err := s.run(ctx, PowerShellPath(), input, "-NoLogo", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-EncodedCommand", common.EncodePowerShell(toastScript)); err != nil {
		return fmt.Errorf("Windows 通知发送失败，请运行 doctor 检查 PowerShell 与 WSL 互操作: %w", err)
	}
	return nil
}

// attributionText 返回 Go 独立模式的 attribution 文案：workspace 的项目末段。
// 空时返回空串，由 BuildToastRequest 省略整个 attribution 元素。
func attributionText(msg Message) string {
	return projectBase(msg.Workspace)
}
