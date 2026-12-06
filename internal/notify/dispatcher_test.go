package notify

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/flashzzw/agent-notify/internal/state"
)

type fakeSender struct {
	name  string
	err   error
	calls int
}

func (f *fakeSender) Name() string { return f.name }

func (f *fakeSender) Send(_ context.Context, _ Message) error {
	f.calls++
	return f.err
}

func TestDispatcherSendAllDoesNotStopOnSingleChannelFailure(t *testing.T) {
	store := state.NewStore(filepath.Join(t.TempDir(), "state.json"))
	fail := &fakeSender{name: "remote", err: errors.New("boom")}
	ok := &fakeSender{name: "system"}

	dispatcher := NewDispatcher(store, 60*time.Second, fail, ok)
	err := dispatcher.SendAll(context.Background(), Message{
		Event:     "permission_required",
		SessionID: "sess-1",
	})

	if err == nil {
		t.Fatal("SendAll() error = nil, want aggregated error")
	}
	if fail.calls != 1 || ok.calls != 1 {
		t.Fatalf("calls = fail:%d ok:%d, want 1/1", fail.calls, ok.calls)
	}
}

func TestDispatcherSendAllDedupeIsPerAgentEventSessionAndSender(t *testing.T) {
	store := state.NewStore(filepath.Join(t.TempDir(), "state.json"))
	system := &fakeSender{name: "system"}
	wechatWork := &fakeSender{name: "wechat_work"}
	dispatcher := NewDispatcher(store, 60*time.Second, system, wechatWork)

	msg := Message{
		Agent:     "codex",
		Event:     "permission_required",
		SessionID: "sess-1",
	}
	if err := dispatcher.SendAll(context.Background(), msg); err != nil {
		t.Fatalf("first SendAll() error = %v, want nil", err)
	}
	if err := dispatcher.SendAll(context.Background(), msg); err != nil {
		t.Fatalf("second SendAll() error = %v, want nil", err)
	}

	if system.calls != 1 {
		t.Fatalf("system calls = %d, want 1", system.calls)
	}
	if wechatWork.calls != 1 {
		t.Fatalf("wechat_work calls = %d, want 1", wechatWork.calls)
	}
}

func TestDispatcherSendAllNormalizesAgentAliasForDedupe(t *testing.T) {
	store := state.NewStore(filepath.Join(t.TempDir(), "state.json"))
	sender := &fakeSender{name: "system"}
	dispatcher := NewDispatcher(store, 60*time.Second, sender)

	first := Message{Agent: "claude_code", Event: "run_completed", SessionID: "sess-alias", Title: "T", Body: "B"}
	second := Message{Agent: "claude", Event: "run_completed", SessionID: "sess-alias", Title: "T", Body: "B"}
	if err := dispatcher.SendAll(context.Background(), first); err != nil {
		t.Fatalf("first SendAll() error = %v", err)
	}
	if err := dispatcher.SendAll(context.Background(), second); err != nil {
		t.Fatalf("second SendAll() error = %v", err)
	}
	if sender.calls != 1 {
		t.Fatalf("sender calls = %d, want 1 (claude_code and claude must share dedupe key)", sender.calls)
	}
}

func TestDispatcherSendAllRetriesOnlyFailedSendersAfterPartialFailure(t *testing.T) {
	store := state.NewStore(filepath.Join(t.TempDir(), "state.json"))
	fail := &fakeSender{name: "remote", err: errors.New("boom")}
	ok := &fakeSender{name: "system"}
	dispatcher := NewDispatcher(store, 60*time.Second, ok, fail)

	msg := Message{
		Agent:     "claude",
		Event:     "permission_required",
		SessionID: "sess-1",
	}
	if err := dispatcher.SendAll(context.Background(), msg); err == nil {
		t.Fatal("first SendAll() error = nil, want aggregated error")
	}

	fail.err = nil
	if err := dispatcher.SendAll(context.Background(), msg); err != nil {
		t.Fatalf("second SendAll() error = %v, want nil", err)
	}

	if ok.calls != 1 {
		t.Fatalf("ok calls = %d, want 1", ok.calls)
	}
	if fail.calls != 2 {
		t.Fatalf("fail calls = %d, want 2", fail.calls)
	}
}

func TestDispatcherSendAllDoesNotDuplicateConcurrentSendsForSameSender(t *testing.T) {
	store := state.NewStore(filepath.Join(t.TempDir(), "state.json"))
	sender := &fakeSender{name: "system"}
	dispatcher := NewDispatcher(store, 60*time.Second, sender)
	msg := Message{
		Agent:     "claude",
		Event:     "permission_required",
		SessionID: "sess-1",
	}

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_ = dispatcher.SendAll(context.Background(), msg)
	}()
	go func() {
		defer wg.Done()
		_ = dispatcher.SendAll(context.Background(), msg)
	}()
	wg.Wait()

	if sender.calls != 1 {
		t.Fatalf("sender calls = %d, want 1", sender.calls)
	}
}

// store 故障时必须 fail-open 照发(issue #28):漏发的代价远大于重复。
// 把 state.json 路径造成目录,使 load/save 都必然失败。
func TestDispatcherSendAllFailsOpenOnStoreError(t *testing.T) {
	statePath := filepath.Join(t.TempDir(), "state.json")
	if err := os.MkdirAll(statePath, 0o755); err != nil {
		t.Fatal(err)
	}
	store := state.NewStore(statePath)
	sender := &fakeSender{name: "system"}
	dispatcher := NewDispatcher(store, 60*time.Second, sender)

	err := dispatcher.SendAll(context.Background(), Message{
		Agent:     "claude",
		Event:     "permission_required",
		SessionID: "sess-1",
	})

	if sender.calls != 1 {
		t.Fatalf("sender calls = %d, want 1 (must send despite store failure)", sender.calls)
	}
	if err == nil {
		t.Fatal("SendAll() error = nil, want store error surfaced for logging")
	}
}

func TestUnsupportedSenderReturnsExplicitError(t *testing.T) {
	sender := NewUnsupportedSender("plan9")
	err := sender.Send(context.Background(), Message{Title: "hello"})
	if err == nil {
		t.Fatal("Send() error = nil, want unsupported platform error")
	}
	if !strings.Contains(err.Error(), "unsupported platform") {
		t.Fatalf("Send() error = %v, want unsupported platform message", err)
	}
}

func TestDedupeKeySameContentSameKey(t *testing.T) {
	base := Message{Agent: "claude", Event: "run_completed", SessionID: "s1", Title: "A", Body: "done"}
	k := dedupeKey(base, "system", 100)
	parts := strings.Split(k, "\x00")
	if len(parts) != 5 {
		t.Fatalf("key = %q, want 5 NUL-separated segments, got %d", k, len(parts))
	}
	if parts[0] != "claude" || parts[1] != "s1" || parts[2] != "run_completed" || parts[4] != "system" {
		t.Fatalf("unexpected segments: %#v", parts)
	}
}

func TestDedupeKeyDistinguishesContent(t *testing.T) {
	base := Message{Agent: "claude", Event: "run_completed", SessionID: "s1", Title: "A", Body: "done"}
	k1 := dedupeKey(base, "system", 100)

	diffBody := base
	diffBody.Body = "failed"
	if dedupeKey(diffBody, "system", 100) == k1 {
		t.Fatal("different body must produce different key")
	}

	diffTitle := base
	diffTitle.Title = "B"
	if dedupeKey(diffTitle, "system", 100) == k1 {
		t.Fatal("different title must produce different key")
	}
}

func TestDedupeKeyEmptySessionFallsBackToPPID(t *testing.T) {
	msg := Message{Agent: "claude", Event: "run_completed", Title: "A", Body: "done"} // empty SessionID
	if dedupeKey(msg, "system", 111) == dedupeKey(msg, "system", 222) {
		t.Fatal("empty session with different ppid must not collapse")
	}

	withSess := msg
	withSess.SessionID = "s1"
	if dedupeKey(withSess, "system", 111) != dedupeKey(withSess, "system", 222) {
		t.Fatal("non-empty session must ignore ppid")
	}
}

type funcSender struct {
	name string
	fn   func(context.Context, Message) error
}

func (f *funcSender) Name() string                              { return f.name }
func (f *funcSender) Send(ctx context.Context, m Message) error { return f.fn(ctx, m) }

func TestDispatcherSendAllFansOutConcurrently(t *testing.T) {
	store := state.NewStore(filepath.Join(t.TempDir(), "state.json"))
	// 两个 sender 互相等待对方进入 Send，只有并发扇出才能在超时前完成汇合。
	var arrived sync.WaitGroup
	arrived.Add(2)
	bothEntered := make(chan struct{})
	go func() {
		arrived.Wait()
		close(bothEntered)
	}()

	makeBarrierSender := func(name string) Sender {
		return &funcSender{
			name: name,
			fn: func(ctx context.Context, _ Message) error {
				arrived.Done()
				select {
				case <-bothEntered:
					return nil
				case <-ctx.Done():
					return ctx.Err()
				}
			},
		}
	}

	dispatcher := NewDispatcherWithTimeout(store, 60*time.Second, 2*time.Second, makeBarrierSender("ch1"), makeBarrierSender("ch2"))
	if err := dispatcher.SendAll(context.Background(), Message{Agent: "claude", Event: "run_completed", SessionID: "s-conc"}); err != nil {
		t.Fatalf("SendAll() failed to fan out concurrently: %v", err)
	}
}

func TestDispatcherSendAllIsolatesPerChannelTimeoutAndOrdersErrors(t *testing.T) {
	store := state.NewStore(filepath.Join(t.TempDir(), "state.json"))
	var slowCalls, fastCalls int
	var mu sync.Mutex

	slow := &funcSender{
		name: "slow",
		fn: func(ctx context.Context, _ Message) error {
			mu.Lock()
			slowCalls++
			callNum := slowCalls
			mu.Unlock()
			if callNum == 1 {
				<-ctx.Done()
				return ctx.Err()
			}
			return nil
		},
	}
	fast := &funcSender{
		name: "fast",
		fn: func(_ context.Context, _ Message) error {
			mu.Lock()
			fastCalls++
			mu.Unlock()
			return nil
		},
	}
	fail := &funcSender{
		name: "fail",
		fn: func(_ context.Context, _ Message) error {
			return errors.New("remote boom")
		},
	}

	msg := Message{Agent: "claude", Event: "permission_required", SessionID: "s-iso"}
	dispatcher := NewDispatcherWithTimeout(store, 60*time.Second, 50*time.Millisecond, slow, fast, fail)
	err := dispatcher.SendAll(context.Background(), msg)
	if err == nil {
		t.Fatal("SendAll() error = nil, want aggregated timeout + failure errors")
	}
	errText := err.Error()
	idxSlow := strings.Index(errText, "slow:")
	idxFail := strings.Index(errText, "fail:")
	if idxSlow < 0 || idxFail < 0 || idxSlow > idxFail {
		t.Fatalf("errors should preserve sender registration order (slow before fail), got: %q", errText)
	}
	if !strings.Contains(errText, context.DeadlineExceeded.Error()) {
		t.Fatalf("expected slow sender deadline exceeded in %q", errText)
	}
	if fastCalls != 1 {
		t.Fatalf("fast sender calls = %d, want 1 (must not be starved by slow sender)", fastCalls)
	}

	// 超时失败的 slow 应清除去重预留以便重试，已成功的 fast 保持去重。
	retryDispatcher := NewDispatcherWithTimeout(store, 60*time.Second, 50*time.Millisecond, slow, fast)
	if err := retryDispatcher.SendAll(context.Background(), msg); err != nil {
		t.Fatalf("retry SendAll() error = %v, want nil", err)
	}
	if slowCalls != 2 || fastCalls != 1 {
		t.Fatalf("after retry calls = slow:%d fast:%d, want 2/1", slowCalls, fastCalls)
	}
}
