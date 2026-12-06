package notify

import "context"

// Event 表示从 Agent hook 归一化出的纯领域事件（不含本机排版字段），
// 是转发路径（magpieforward）与本机渲染层之间的清晰契约。
type Event struct {
	Agent     string
	Event     string
	SessionID string
	Workspace string
	Tool      string
	Detail    string
	Model     string
}

// Message 承载送往本机渠道的通知视图（Title/Body/CustomTitle）及事件上下文。
// 转发路径通过 DomainEvent() 仅消费纯领域字段，不依赖任何排版结果。
type Message struct {
	Agent       string
	Event       string
	SessionID   string
	Workspace   string
	Title       string
	Body        string
	CustomTitle bool
	// 以下原始领域字段仅作 hook 解析到转发/渲染之间的数据传递；
	// 转发层统一通过 DomainEvent() 读取。
	Tool   string
	Detail string
	Model  string
}

// DomainEvent 返回剥离本机渲染字段后的纯领域事件视图。
func (m Message) DomainEvent() Event {
	return Event{
		Agent:     m.Agent,
		Event:     m.Event,
		SessionID: m.SessionID,
		Workspace: m.Workspace,
		Tool:      m.Tool,
		Detail:    m.Detail,
		Model:     m.Model,
	}
}

type Sender interface {
	Name() string
	Send(context.Context, Message) error
}
