package notify

import (
	"bytes"
	"encoding/xml"
	"strings"

	"github.com/flashzzw/agent-notify/internal/common"
	"github.com/flashzzw/agent-notify/internal/config"
)

const (
	defaultToastDuration          = "long"
	defaultToastExpirationSeconds = 300
	defaultToastAudioSrc          = "ms-winsoundevent:Notification.Default"
	testToastExpirationSeconds    = 60
	accountToastExpirationSeconds = 1800
)

// ToastPolicy 描述单条 Windows Toast 的展示与过期策略。
// 过期时长按事件语义区分（强交互与失败事件留存更久，完成/中断/测试事件更短）；
// Win11 urgent scenario 默认关闭（opt-in），仅对高优阻塞/失败事件生效并在 Win10 上由 toast.ps1 自动降级。
type ToastPolicy struct {
	Duration          string
	Scenario          string
	ExpirationSeconds int
	AudioSrc          string
}

// IsToastUrgentEvent 报告指定事件是否允许在开启 opt-in urgent 时附加 scenario="urgent"。
func IsToastUrgentEvent(event string) bool {
	if event == "account" {
		return true
	}
	if spec, ok := config.LookupEvent(event); ok {
		return spec.ToastUrgentEligible
	}
	return false
}

// ToastPolicyForEvent 返回指定事件对应的默认 Toast 策略（不含 opt-in urgent）。
func ToastPolicyForEvent(event string) ToastPolicy {
	return ToastPolicyForEventWithUrgent(event, false)
}

// ToastPolicyForEventWithUrgent 返回指定事件在给定 urgent 开关下的 Toast 策略。
func ToastPolicyForEventWithUrgent(event string, urgent bool) ToastPolicy {
	expire := defaultToastExpirationSeconds
	switch event {
	case "test":
		expire = testToastExpirationSeconds
	case "account":
		expire = accountToastExpirationSeconds
	default:
		if spec, ok := config.LookupEvent(event); ok && spec.ToastExpirationSeconds > 0 {
			expire = spec.ToastExpirationSeconds
		}
	}
	scenario := ""
	if urgent && IsToastUrgentEvent(event) {
		scenario = "urgent"
	}
	return ToastPolicy{
		Duration:          defaultToastDuration,
		Scenario:          scenario,
		ExpirationSeconds: expire,
		AudioSrc:          defaultToastAudioSrc,
	}
}

func normalizeToastPolicy(event string, urgent bool, override *ToastPolicy) ToastPolicy {
	p := ToastPolicyForEventWithUrgent(event, urgent)
	if override == nil {
		return p
	}
	if d := strings.TrimSpace(override.Duration); d != "" {
		p.Duration = d
	}
	if s := strings.TrimSpace(override.Scenario); s != "" {
		p.Scenario = s
	}
	if override.ExpirationSeconds > 0 {
		p.ExpirationSeconds = override.ExpirationSeconds
	}
	if a := strings.TrimSpace(override.AudioSrc); a != "" {
		p.AudioSrc = a
	}
	return p
}

// ToastInput 是构造 Windows Toast 请求的归一化输入。
// Attribution 由调用方按运行形态自行组装（Go 独立模式传项目名，magpie 插件传项目与来源），
// 本模块统一负责控制字符清理、长度截断与纯文本 XML 渲染。
type ToastInput struct {
	Agent       string
	Event       string
	Title       string
	Body        string
	Attribution string
	Urgent      bool
	Policy      *ToastPolicy
}

// ToastRequest 是发往 toast.ps1 的结构化 JSON 请求契约（Base64 经 stdin 传入）。
type ToastRequest struct {
	AppID             string `json:"AppID"`
	DisplayName       string `json:"DisplayName"`
	IconFile          string `json:"IconFile,omitempty"`
	Icon              []byte `json:"Icon,omitempty"`
	XML               string `json:"XML"`
	ExpirationSeconds int    `json:"ExpirationSeconds"`
}

// BuildToastRequest 依据 Agent 身份与事件策略生成结构化 Toast 请求。
// 正文只有文字：Agent 图标只作为通知身份小图标（注册表 IconUri）显示在顶部来源名旁。
func BuildToastRequest(in ToastInput) ToastRequest {
	identity := identityForAgent(in.Agent)
	policy := normalizeToastPolicy(in.Event, in.Urgent, in.Policy)

	var payload bytes.Buffer
	payload.WriteString(`<toast duration="`)
	writeEscapedXML(&payload, policy.Duration)
	payload.WriteByte('"')
	if policy.Scenario != "" {
		payload.WriteString(` scenario="`)
		writeEscapedXML(&payload, policy.Scenario)
		payload.WriteByte('"')
	}
	payload.WriteString(`><visual><binding template="ToastGeneric"><text>`)
	writeEscapedXML(&payload, common.TruncateRunes(stripInvalidXMLChars(in.Title), 120))
	payload.WriteString(`</text><text>`)
	writeEscapedXML(&payload, common.TruncateRunes(stripInvalidXMLChars(in.Body), 1200))
	payload.WriteString(`</text>`)
	if attribution := common.TruncateRunes(strings.TrimSpace(stripInvalidXMLChars(in.Attribution)), 60); attribution != "" {
		payload.WriteString(`<text placement="attribution">`)
		writeEscapedXML(&payload, attribution)
		payload.WriteString(`</text>`)
	}
	payload.WriteString(`</binding></visual><audio src="`)
	writeEscapedXML(&payload, policy.AudioSrc)
	payload.WriteString(`"/></toast>`)

	return ToastRequest{
		AppID:             identity.AppID,
		DisplayName:       identity.DisplayName,
		IconFile:          identity.IconFile,
		Icon:              identity.Icon,
		XML:               payload.String(),
		ExpirationSeconds: policy.ExpirationSeconds,
	}
}

func writeEscapedXML(buf *bytes.Buffer, text string) {
	_ = xml.EscapeText(buf, []byte(stripInvalidXMLChars(text)))
}

// stripInvalidXMLChars 剔除 XML 1.0 不允许的控制字符与非字符，
// 避免 WinRT LoadXml 失败或转义时产生 � 替换符。
func stripInvalidXMLChars(s string) string {
	return strings.Map(func(r rune) rune {
		if r == 0x09 || r == 0x0A || r == 0x0D ||
			(r >= 0x20 && r <= 0xD7FF) ||
			(r >= 0xE000 && r <= 0xFFFD) ||
			(r >= 0x10000 && r <= 0x10FFFF) {
			return r
		}
		return -1
	}, s)
}
