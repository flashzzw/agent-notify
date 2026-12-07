// Package hookinstall 封装 Agent hook 配置文件的声明式安装、增量同步、
// 保序改写、备份与卸载逻辑。对外仅暴露 Options 与 JSONHookSpec 两个类型，
// 隐藏底层保序 JSON 与条目字节级操作细节。
package hookinstall

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/flashzzw/agent-notify/internal/common"
)

// Options 是全部受支持 Agent 接入共用的安装选项。
type Options struct {
	// ConfigPath 写进 hook 命令的 --config；留空则使用默认配置位置。
	ConfigPath string
	// TurnEvents 额外订阅「回合开始」（Claude / Codex 的 UserPromptSubmit、
	// OMO 的 agent_start）。只有转发给 magpie 插件时才有用：每次提问都会
	// 起一个进程，没人消费时纯属浪费，所以默认不订阅。
	TurnEvents bool
}

// JSONHookSpec 用声明式方式描述一个 JSON-hook Agent 的配置文件安装/卸载契约。
// Claude、Codex 及后续 JSON-hook Agent 共用这一套保序读写、增量同步、
// 遗留事件清理与卸载剪枝逻辑，各自只声明差异字段。
type JSONHookSpec struct {
	Marker        string
	ManagedEvents []string
	TurnEvent     string
	LegacyEvents  []string
	// HooksPath 指定事件映射在 JSON 中的嵌套键路径；留空且 RootEvents 为 false 时默认 ["hooks"]
	//（例如嵌套配置可配 ["hooks", "events"]，命名分组可配 ["agent-notify"]）。
	HooksPath []string
	// RootEvents 为 true 时表示事件直接位于 JSON 根对象下（如 Factory Droid 的 hooks.json），
	// 不再默认落到 ["hooks"] 子对象下。
	RootEvents bool
	// RemoveEmptyFile 为 true 时，卸载清光托管条目且文件不再包含任何其余顶层键时删除整个文件
	//（适用于 agent-notify 专用或纯 hooks 文件，如 Grok / Droid / Antigravity）。
	RemoveEmptyFile bool
	// FlatEvents 列出使用扁平 handler 数组（[{"type":"command","command":"..."}]）而非
	// matcher 包装对象（[{"hooks":[...]}]）的事件名（如 Antigravity 的 Stop）。
	FlatEvents []string
	// EventMatchers 为指定事件新建 matcher group 条目时附带 "matcher" 字段（如 Antigravity 的 PreToolUse: "ask_question"）。
	EventMatchers map[string]string
	// BeforeInstall 可选安装前钩子，在进入 HooksPath 写入前规整或校验根对象（例如 ZCode 规整 hooks 形状并置 enabled=true）。
	BeforeInstall func(path string, settings *common.OrderedObject) error
	// BuildCommand 可选自定义命令构造；留空使用标准 shell 引号 + Marker + --config。
	BuildCommand func(binaryPath, configPath string) string
	// AfterInstall 可选安装后钩子（例如 Codex 启用 config.toml 的 [features] hooks = true）。
	AfterInstall func(settingsPath string) error
}

func (s JSONHookSpec) hooksPath() []string {
	if s.RootEvents {
		return nil
	}
	if len(s.HooksPath) == 0 {
		return []string{"hooks"}
	}
	return s.HooksPath
}

func (s JSONHookSpec) hooksPathPrefix() string {
	path := s.hooksPath()
	if len(path) == 0 {
		return "(root)"
	}
	return strings.Join(path, ".")
}

func (s JSONHookSpec) isFlatEvent(event string) bool {
	return slices.Contains(s.FlatEvents, event)
}

func (s JSONHookSpec) buildCommand(binaryPath, configPath string) string {
	binaryPath = common.ResolveBinaryPath(binaryPath)
	if s.BuildCommand != nil {
		return s.BuildCommand(binaryPath, configPath)
	}
	return common.QuotePathForShell(binaryPath) + " " + s.Marker + configArgument(configPath)
}

func configArgument(configPath string) string {
	configPath = strings.TrimSpace(configPath)
	if configPath == "" {
		return ""
	}
	// 与 ResolveBinaryPath 对齐：统一使用正斜杠，避免 Windows 路径经 QuotePathForShell
	// 输出双反斜杠（正斜杠在 cmd.exe / PowerShell / Git Bash 中均原生可用）。
	configPath = strings.ReplaceAll(configPath, "\\", "/")
	return " --config " + common.QuotePathForShell(configPath)
}

// Install 按 spec 增量安装或同步托管 hook，并按 opts.TurnEvents 订阅或摘除回合开始事件。
func (s JSONHookSpec) Install(path, binaryPath string, opts Options) error {
	settings, err := readOrderedSettings(path)
	if err != nil {
		return err
	}
	if s.BeforeInstall != nil {
		if err := s.BeforeInstall(path, &settings); err != nil {
			return err
		}
	}
	hooksPath := s.hooksPath()
	objs := make([]common.OrderedObject, len(hooksPath)+1)
	objs[0] = settings
	for i, key := range hooksPath {
		child, err := childObject(objs[i], key)
		if err != nil {
			return err
		}
		objs[i+1] = child
	}

	target := &objs[len(hooksPath)]
	for _, legacy := range s.LegacyEvents {
		if err := removeManagedEvent(target, legacy, s.Marker); err != nil {
			return err
		}
	}
	events := s.ManagedEvents
	if s.TurnEvent != "" {
		if opts.TurnEvents {
			events = append(append([]string(nil), s.ManagedEvents...), s.TurnEvent)
		} else if err := removeManagedEvent(target, s.TurnEvent, s.Marker); err != nil {
			return err
		}
	}
	command := s.buildCommand(binaryPath, opts.ConfigPath)
	if err := installManagedHooks(target, events, s.Marker, command, s.isFlatEvent, s.EventMatchers,
		refuseNonArrayEvent(s.hooksPathPrefix())); err != nil {
		return err
	}

	for i := len(hooksPath) - 1; i >= 0; i-- {
		if err := setChildObject(&objs[i], hooksPath[i], objs[i+1]); err != nil {
			return err
		}
	}
	if err := writeOrderedSettings(path, objs[0]); err != nil {
		return err
	}
	if s.AfterInstall != nil {
		return s.AfterInstall(path)
	}
	return nil
}

// IsInstalled 检查配置文件的托管事件下是否已挂载带 Marker 的命令。
func (s JSONHookSpec) IsInstalled(path string) (bool, error) {
	settings, err := readOrderedSettings(path)
	if err != nil {
		return false, err
	}
	cur := settings
	for _, key := range s.hooksPath() {
		child, err := childObject(cur, key)
		if err != nil {
			return false, nil
		}
		cur = child
	}
	return hasManagedHook(cur, s.ManagedEvents, s.Marker), nil
}

// Uninstall 仅移除带 Marker 的托管条目并清理因此变空的父对象；用户自定 hook 原样保留。
func (s JSONHookSpec) Uninstall(path string) error {
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	settings, err := readOrderedSettings(path)
	if err != nil {
		return err
	}
	hooksPath := s.hooksPath()
	objs := make([]common.OrderedObject, len(hooksPath)+1)
	objs[0] = settings
	for i, key := range hooksPath {
		if _, ok := objs[i].Get(key); !ok {
			return nil
		}
		child, err := childObject(objs[i], key)
		if err != nil {
			// 非对象不是我们写的形态，原样跳过
			return nil
		}
		objs[i+1] = child
	}

	removed, err := uninstallManagedHooks(&objs[len(hooksPath)], s.Marker)
	if err != nil {
		return err
	}
	if !removed {
		// 文件中没有任何带 Marker 的托管条目：绝不改写、绝不落备份、绝不误删用户空配置。
		return nil
	}
	for i := len(hooksPath) - 1; i >= 0; i-- {
		if objs[i+1].Len() == 0 {
			objs[i].Delete(hooksPath[i])
		} else if err := setChildObject(&objs[i], hooksPath[i], objs[i+1]); err != nil {
			return err
		}
	}
	if s.RemoveEmptyFile && objs[0].Len() == 0 {
		return common.RemoveFileWithBackup(path)
	}
	return writeOrderedSettings(path, objs[0])
}

// stripEventEntries 摘除单个事件的托管条目，同时保留用户在同一事件下的其他处理器。
// ignoreNonArray 为 true 时，非数组形态的事件值原样保留（用于卸载不阻塞用户无关配置）。
// 返回是否实际摘除了带 marker 的托管条目。
func stripEventEntries(events *common.OrderedObject, event, marker string, ignoreNonArray bool) (bool, error) {
	raw, ok := events.Get(event)
	if !ok {
		return false, nil
	}
	entries, err := hookEntries(raw)
	if err != nil {
		if ignoreNonArray {
			return false, nil
		}
		return false, err
	}
	kept := make([]json.RawMessage, 0, len(entries))
	removedAny := false
	for _, entry := range entries {
		stripped, keep, changed := stripManagedHooks(entry, marker)
		if changed {
			removedAny = true
		}
		if keep {
			kept = append(kept, stripped)
		}
	}
	if !removedAny {
		return false, nil
	}
	if len(kept) == 0 {
		events.Delete(event)
		return true, nil
	}
	encoded, err := json.Marshal(kept)
	if err != nil {
		return false, err
	}
	events.Set(event, encoded)
	return true, nil
}

// removeManagedEvent 摘除单个事件的托管条目，同时保留用户在同一事件下的其他处理器。
func removeManagedEvent(events *common.OrderedObject, event, marker string) error {
	_, err := stripEventEntries(events, event, marker, false)
	return err
}

// readOrderedSettings 以保序形式读入一个 JSON 配置文件。
// 文件不存在或为空时返回空对象，让调用方走「新建」路径。
func readOrderedSettings(path string) (common.OrderedObject, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return common.OrderedObject{}, nil
		}
		return nil, err
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return common.OrderedObject{}, nil
	}
	return common.DecodeOrderedObject(data)
}

// writeOrderedSettings 缩进写出保序对象。未被改动的子树以原始字节透传，
// MarshalIndent 只统一缩进，键序与数值字面量原样保留。
func writeOrderedSettings(path string, settings common.OrderedObject) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	out, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return err
	}
	// 用户配置文件：原子写 + 覆盖式 .bak 备份（issue #29）
	return common.WriteFileAtomicWithBackup(path, out, 0o644)
}

// childObject 取出 key 对应的子对象。键不存在或为 null 时返回空对象。
// 值存在但不是对象时报错——调用方需要据此决定是拒绝写入还是原样跳过。
func childObject(parent common.OrderedObject, key string) (common.OrderedObject, error) {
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

// setChildObject 把子对象写回 parent 的 key 下，保持 key 的原有位置。
func setChildObject(parent *common.OrderedObject, key string, child common.OrderedObject) error {
	encoded, err := json.Marshal(child)
	if err != nil {
		return err
	}
	parent.Set(key, encoded)
	return nil
}

// installManagedHooks 在 events 对象里为每个托管事件登记一条 hook。
//
// 已存在托管 hook 的事件只同步 command（二进制路径可能已过期，issue #34），
// 不重复追加。用户挂在同一事件下的其它 entry 一个字节都不会被碰。
//
// 事件的值不是数组时把它交给 onNonArray 处理：返回错误则中止整个安装
// （文件不被写入，用户原值完好），返回 nil 则跳过该事件、保留原值。
func installManagedHooks(events *common.OrderedObject, managed []string, marker, command string,
	isFlat func(string) bool, matchers map[string]string,
	onNonArray func(event string, err error) error) error {
	for _, event := range managed {
		raw, _ := events.Get(event)
		entries, err := hookEntries(raw)
		if err != nil {
			if handleErr := onNonArray(event, err); handleErr != nil {
				return handleErr
			}
			continue
		}

		found := false
		for i, entry := range entries {
			updated, hit, _ := syncEntryCommand(entry, marker, command)
			if hit {
				found = true
				entries[i] = updated
			}
		}
		if !found {
			entry, err := newManagedEntry(command, matchers[event], isFlat != nil && isFlat(event))
			if err != nil {
				return err
			}
			entries = append(entries, entry)
		}

		encoded, err := json.Marshal(entries)
		if err != nil {
			return err
		}
		events.Set(event, encoded)
	}
	return nil
}

// uninstallManagedHooks 从 events 对象里摘掉所有托管 hook，并删除因此变空的事件。
//
// 非数组形态的事件值原样保留：那里面不可能有我们写的 entry，而卸载不该被
// 用户的无关配置阻塞。
func uninstallManagedHooks(events *common.OrderedObject, marker string) (bool, error) {
	removed := false
	for _, event := range events.Keys() {
		changed, err := stripEventEntries(events, event, marker, true)
		if err != nil {
			return false, err
		}
		if changed {
			removed = true
		}
	}
	return removed, nil
}

// hasManagedHook 检测 events 对象里是否已登记我们的 hook。
// 任一托管事件命中即视为已安装。
func hasManagedHook(events common.OrderedObject, managed []string, marker string) bool {
	for _, event := range managed {
		raw, ok := events.Get(event)
		if !ok {
			continue
		}
		entries, err := hookEntries(raw)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if entryHasManagedHook(entry, marker) {
				return true
			}
		}
	}
	return false
}

// refuseNonArrayEvent 构造 installManagedHooks 的 onNonArray 策略：报错中止整个安装。
//
// 用户把某个托管事件手写成对象形式时，我们无法安全地往里追加——旧实现把它
// 当成「没有」而整个替换掉，用户的 hook 定义无声消失。拒绝写入让文件保持
// 原样，并告诉用户该改哪里。
//
// pathPrefix 是事件在文件里的父路径，用于让报错指向准确位置（如 "hooks" 或 "hooks.events"）。
func refuseNonArrayEvent(pathPrefix string) func(string, error) error {
	return func(event string, err error) error {
		return fmt.Errorf("%s.%s %w;无法安全追加 agent-notify hook,"+
			"请先手动改成数组形式后重试", pathPrefix, event, err)
	}
}
