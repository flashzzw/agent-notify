package zcodehooks

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/flashzzw/agent-notify/internal/common"
	"github.com/flashzzw/agent-notify/internal/hookinstall"
)

const hookCommandMarker = "handle-zcode-hook"

// validEvents 是 ZCode strict schema 认可的全部 7 个事件名；
// hooks 对象里出现任何未知键会导致 ZCode 静默丢弃整个 hooks 配置（issue #35）。
var validEvents = map[string]bool{
	"SessionStart":       true,
	"UserPromptSubmit":   true,
	"PreToolUse":         true,
	"PermissionRequest":  true,
	"PostToolUse":        true,
	"PostToolUseFailure": true,
	"Stop":               true,
}

// hookSpec 描述 ZCode config.json 的 hook 接入声明：
// 事件挂在 hooks.events.<Event> 下，并通过 BeforeInstall 规整旧扁平形状、校验 strict 键及启用 hooks.enabled = true。
// 卸载时不回退 hooks.enabled，避免影响用户自建或其他 hook（对齐 Codex 保留 [features] hooks）。
var hookSpec = hookinstall.JSONHookSpec{
	Marker: hookCommandMarker,
	ManagedEvents: []string{
		"PermissionRequest",
		"PostToolUseFailure",
		"Stop",
	},
	TurnEvent:     "UserPromptSubmit",
	LegacyEvents:  []string{"SessionStart"},
	HooksPath:     []string{"hooks", "events"},
	BeforeInstall: prepareZCodeHooks,
}

// Install 以增量方式写入或同步 ZCode config.json，并按 opts.TurnEvents 订阅或摘除 UserPromptSubmit。
func Install(path, binaryPath string, opts hookinstall.Options) error {
	return hookSpec.Install(path, binaryPath, opts)
}

// IsInstalled 检查 ZCode config.json 中是否已挂载 agent-notify 的 hook。
func IsInstalled(path string) (bool, error) {
	return hookSpec.IsInstalled(path)
}

// Uninstall 仅移除本插件写入的 hook 条目，保留 config.json 其它顶层键、用户自定义事件及 hooks.enabled。
func Uninstall(path string) error {
	return hookSpec.Uninstall(path)
}

// prepareZCodeHooks 在写入前将 hooks 对象规整为 ZCode 认可的 {enabled: true, events: {...}} 形状。
func prepareZCodeHooks(path string, settings *common.OrderedObject) error {
	hooks, err := decodeChildObject(*settings, "hooks")
	if err != nil {
		return err
	}
	events, err := decodeChildObject(hooks, "events")
	if err != nil {
		return err
	}
	if err := normalizeHooksShape(&hooks, &events); err != nil {
		return err
	}
	if err := ensureHooksEnabled(&hooks, path); err != nil {
		return err
	}
	if err := setChildObject(&hooks, "events", events); err != nil {
		return err
	}
	return setChildObject(settings, "hooks", hooks)
}

func decodeChildObject(parent common.OrderedObject, key string) (common.OrderedObject, error) {
	raw, ok := parent.Get(key)
	if !ok {
		return common.OrderedObject{}, nil
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return common.OrderedObject{}, nil
	}
	return common.DecodeOrderedObject(trimmed)
}

func setChildObject(parent *common.OrderedObject, key string, child common.OrderedObject) error {
	encoded, err := json.Marshal(child)
	if err != nil {
		return err
	}
	parent.Set(key, encoded)
	return nil
}

// ensureHooksEnabled 保证 hooks.enabled 为 true；非布尔值属于损坏数据，报错中止写入。
func ensureHooksEnabled(hooks *common.OrderedObject, path string) error {
	raw, ok := hooks.Get("enabled")
	trimmed := bytes.TrimSpace(raw)
	if !ok || len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		hooks.Set("enabled", json.RawMessage("true"))
		return nil
	}
	var enabled bool
	if err := json.Unmarshal(trimmed, &enabled); err != nil {
		return fmt.Errorf("%s 中 hooks.enabled 不是布尔值(%s),请手动修正后重试", path, trimmed)
	}
	if !enabled {
		hooks.Set("enabled", json.RawMessage("true"))
	}
	return nil
}

// normalizeHooksShape 校验 hooks 与 hooks.events 的 strict schema 键，
// 并将历史/手写的 Claude 风格扁平事件键（hooks.Stop）去重迁移进 hooks.events；
// 遇到 ZCode 不识别的未知键直接拒绝写入，防止 ZCode 因 strict schema 丢弃整份 hooks 配置。
func normalizeHooksShape(hooks, events *common.OrderedObject) error {
	for _, key := range events.Keys() {
		if !validEvents[key] {
			return fmt.Errorf("hooks.events 中存在无法识别的事件键 %q,ZCode 会因此丢弃整个 hooks 配置;"+
				"请先手动移除该键后重试", key)
		}
	}
	for _, key := range hooks.Keys() {
		if key == "enabled" || key == "events" {
			continue
		}
		if !validEvents[key] {
			return fmt.Errorf("hooks 中存在无法识别的键 %q,ZCode 会因此丢弃整个 hooks 配置;"+
				"请先手动移除该键或将其移入 hooks.events 后重试", key)
		}
		raw, _ := hooks.Get(key)
		flat, err := decodeEntryArray(raw)
		if err != nil {
			return fmt.Errorf("hooks.%s 不是数组,无法自动迁移到 hooks.events;请手动调整后重试", key)
		}
		existingRaw, _ := events.Get(key)
		existing, err := decodeEntryArray(existingRaw)
		if err != nil {
			return fmt.Errorf("hooks.events.%s 不是数组,无法合并 hooks.%s;请手动调整后重试", key, key)
		}
		merged, err := json.Marshal(mergeUniqueEntries(existing, flat))
		if err != nil {
			return err
		}
		events.Set(key, merged)
		hooks.Delete(key)
	}
	return nil
}

// mergeUniqueEntries 保序合并两段 hook 条目并按紧凑 JSON 字节去重；
// 始终返回非 nil 切片，避免空数组迁移被序列化为 JSON null 触发 strict schema 失败。
func mergeUniqueEntries(existing, flat []json.RawMessage) []json.RawMessage {
	out := make([]json.RawMessage, 0, len(existing)+len(flat))
	seen := make(map[string]struct{}, len(existing)+len(flat))
	add := func(list []json.RawMessage) {
		for _, item := range list {
			key := canonicalEntryKey(item)
			if _, dup := seen[key]; dup {
				continue
			}
			seen[key] = struct{}{}
			out = append(out, item)
		}
	}
	add(existing)
	add(flat)
	return out
}

func canonicalEntryKey(raw json.RawMessage) string {
	var buf bytes.Buffer
	if json.Compact(&buf, raw) == nil {
		return buf.String()
	}
	return string(bytes.TrimSpace(raw))
}

func decodeEntryArray(raw json.RawMessage) ([]json.RawMessage, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, nil
	}
	if trimmed[0] != '[' {
		return nil, fmt.Errorf("expected array")
	}
	var entries []json.RawMessage
	if err := json.Unmarshal(trimmed, &entries); err != nil {
		return nil, err
	}
	return entries, nil
}
