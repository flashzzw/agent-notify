package notify

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/flashzzw/agent-notify/internal/config"
	"github.com/flashzzw/agent-notify/internal/state"
)

type Dispatcher struct {
	store       *state.Store
	window      time.Duration
	sendTimeout time.Duration
	senders     []Sender
}

func NewDispatcher(store *state.Store, window time.Duration, senders ...Sender) *Dispatcher {
	return &Dispatcher{
		store:   store,
		window:  window,
		senders: senders,
	}
}

// NewDispatcherWithTimeout 构造带单渠道独立超时的 Dispatcher。
// sendTimeout > 0 时每个渠道各自获得独立超时预算，避免慢渠道饿死后续渠道。
func NewDispatcherWithTimeout(store *state.Store, window, sendTimeout time.Duration, senders ...Sender) *Dispatcher {
	return &Dispatcher{
		store:       store,
		window:      window,
		sendTimeout: sendTimeout,
		senders:     senders,
	}
}

// SendAll 对 store 故障 fail-open:去重是尽力而为的降噪层,不是正确性保障。
// 本工具的存在意义是「agent 需要你时你一定知道」——漏发一条 permission_required
// 的代价(agent 干等)远大于重复一条的代价,因此 store 出错时照发不误,
// 错误仅记入返回值供调用方写日志,绝不因 store 或单渠道卡顿中止其余 sender。
// 多渠道场景并发扇出并各自隔离超时，使最坏总耗时收敛在单次 sendTimeout 内。
func (d *Dispatcher) SendAll(ctx context.Context, msg Message) error {
	if len(d.senders) == 0 {
		return nil
	}
	ppid := os.Getppid()
	if len(d.senders) == 1 {
		errs := d.sendOne(ctx, msg, d.senders[0], ppid)
		if len(errs) == 0 {
			return nil
		}
		return errors.New(strings.Join(errs, "; "))
	}

	perSenderErrs := make([][]string, len(d.senders))
	var wg sync.WaitGroup
	for i, sender := range d.senders {
		wg.Add(1)
		go func(idx int, s Sender) {
			defer wg.Done()
			perSenderErrs[idx] = d.sendOne(ctx, msg, s, ppid)
		}(i, sender)
	}
	wg.Wait()

	var errs []string
	for _, list := range perSenderErrs {
		errs = append(errs, list...)
	}
	if len(errs) == 0 {
		return nil
	}
	return errors.New(strings.Join(errs, "; "))
}

func (d *Dispatcher) sendOne(ctx context.Context, msg Message, sender Sender, ppid int) []string {
	var errs []string
	now := time.Now()
	key := dedupeKey(msg, sender.Name(), ppid)
	allow, err := d.store.ReserveSend(key, d.window, now)
	if err != nil {
		errs = append(errs, fmt.Sprintf("%s: dedupe store: %v", sender.Name(), err))
	}
	if !allow {
		return errs
	}

	sendCtx := ctx
	var cancel context.CancelFunc
	if d.sendTimeout > 0 {
		sendCtx, cancel = context.WithTimeout(ctx, d.sendTimeout)
	}
	sendErr := sender.Send(sendCtx, msg)
	if cancel != nil {
		cancel()
	}
	if sendErr != nil {
		_ = d.store.ClearReservation(key)
		errs = append(errs, fmt.Sprintf("%s: %v", sender.Name(), sendErr))
		return errs
	}
	if err := d.store.MarkSent(key, d.window, now); err != nil {
		errs = append(errs, fmt.Sprintf("%s: mark sent: %v", sender.Name(), err))
	}
	return errs
}

// dedupeKey 构造去重键：agent \x00 session \x00 event \x00 contentHash \x00 sender。
// contentHash 用 fnv-1a-64 对 Title+Body 取哈希，使去重精确到「同一条内容」。
// SessionID 为空时用 ppid 兜底，避免多实例塌缩到同一键而误吞。
func dedupeKey(msg Message, senderName string, ppid int) string {
	agent := config.NormalizeAgent(msg.Agent)
	if agent == "" {
		agent = strings.ToLower(strings.TrimSpace(msg.Agent))
	}
	session := msg.SessionID
	if session == "" {
		session = "ppid-" + strconv.Itoa(ppid)
	}
	h := fnv.New64a()
	_, _ = h.Write([]byte(msg.Title))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write([]byte(msg.Body))
	content := strconv.FormatUint(h.Sum64(), 16)
	return strings.Join([]string{agent, session, msg.Event, content, senderName}, "\x00")
}
