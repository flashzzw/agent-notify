// Package agents 收口全部受支持 Agent 的运行时接入能力：配置文件路径解析、
// 安装/卸载/检测，以及 stdin hook 事件解析。静态元数据全部来自 config.AgentCatalog。
package agents

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/flashzzw/agent-notify/internal/claudehooks"
	"github.com/flashzzw/agent-notify/internal/codexhooks"
	"github.com/flashzzw/agent-notify/internal/common"
	"github.com/flashzzw/agent-notify/internal/config"
	"github.com/flashzzw/agent-notify/internal/hookinstall"
	"github.com/flashzzw/agent-notify/internal/notify"
	"github.com/flashzzw/agent-notify/internal/senpihooks"
)

// Agent 把单个 Agent 的静态元数据与运行时 hook 接入操作绑定到同一对象。
type Agent struct {
	Spec            config.AgentSpec
	settingsPath    func(scope string) (string, error)
	install         func(settingsPath, binaryPath string, opts hookinstall.Options) error
	uninstall       func(settingsPath string) error
	isHookInstalled func(settingsPath string) (bool, error)
	parseHook       func(io.Reader) (notify.Message, error)
}

func (a *Agent) ID() string   { return a.Spec.ID }
func (a *Agent) Name() string { return a.Spec.DisplayName }

func (a *Agent) SettingsPath(scope string) (string, error) {
	return a.settingsPath(scope)
}

func (a *Agent) Install(settingsPath, binaryPath string, opts hookinstall.Options) error {
	return a.install(settingsPath, common.ResolveBinaryPath(binaryPath), opts)
}

func (a *Agent) Uninstall(settingsPath string) error {
	return a.uninstall(settingsPath)
}

func (a *Agent) IsHookInstalled(settingsPath string) (bool, error) {
	return a.isHookInstalled(settingsPath)
}

func (a *Agent) ParseHook(r io.Reader) (notify.Message, error) {
	return a.parseHook(r)
}

type driver struct {
	settingsPath    func(scope string) (string, error)
	install         func(settingsPath, binaryPath string, opts hookinstall.Options) error
	uninstall       func(settingsPath string) error
	isHookInstalled func(settingsPath string) (bool, error)
	parseHook       func(io.Reader) (notify.Message, error)
}

var drivers = map[string]driver{
	"claude": {
		settingsPath: func(scope string) (string, error) {
			return scopedSettingsPath(scope, "CLAUDE_CONFIG_DIR", ".claude", "settings.json")
		},
		install:         claudehooks.Install,
		uninstall:       claudehooks.Uninstall,
		isHookInstalled: claudehooks.IsInstalled,
		parseHook:       claudehooks.ParseMessage,
	},
	"codex": {
		// Codex 同时支持 ~/.codex/hooks.json 与 ~/.codex/config.toml 内联 [hooks]；
		// 这里统一使用 hooks.json，结构上与 Claude settings.json 对齐，便于维护。
		settingsPath: func(scope string) (string, error) {
			return scopedSettingsPath(scope, "CODEX_HOME", ".codex", "hooks.json")
		},
		install:         codexhooks.Install,
		uninstall:       codexhooks.Uninstall,
		isHookInstalled: codexhooks.IsInstalled,
		parseHook:       codexhooks.ParseMessage,
	},
	"omo": {
		// 新版 OMO 使用 Senpi Extension（~/.omo/agent/extensions 或 ~/.senpi/agent/extensions）。
		settingsPath:    senpiSettingsPath,
		install:         senpihooks.Install,
		uninstall:       senpihooks.Uninstall,
		isHookInstalled: senpihooks.IsInstalled,
		parseHook:       senpihooks.ParseMessage,
	},
}

var (
	orderedAgents []*Agent
	agentsByID    map[string]*Agent
)

func init() {
	catalog := config.AgentCatalog()
	orderedAgents = make([]*Agent, 0, len(catalog))
	agentsByID = make(map[string]*Agent, len(catalog))
	for _, spec := range catalog {
		d, ok := drivers[spec.ID]
		if !ok {
			panic(fmt.Sprintf("agents: missing runtime driver for catalog agent %q", spec.ID))
		}
		ag := &Agent{
			Spec:            spec,
			settingsPath:    d.settingsPath,
			install:         d.install,
			uninstall:       d.uninstall,
			isHookInstalled: d.isHookInstalled,
			parseHook:       d.parseHook,
		}
		orderedAgents = append(orderedAgents, ag)
		agentsByID[spec.ID] = ag
	}
}

// All 按 config.AgentCatalog 顺序返回全部已注册 Agent。
func All() []*Agent {
	out := make([]*Agent, len(orderedAgents))
	copy(out, orderedAgents)
	return out
}

// Get 按规范 ID 或别名查找 Agent；未知 Agent 返回清晰错误。
func Get(agent string) (*Agent, error) {
	id := config.NormalizeAgent(agent)
	if ag, ok := agentsByID[id]; ok {
		return ag, nil
	}
	return nil, fmt.Errorf("unsupported agent %q (%s)", agent, config.AgentListText(", "))
}

func scopedSettingsPath(scope, envKey, relDir, fileName string) (string, error) {
	switch scope {
	case "user":
		if dir := os.Getenv(envKey); dir != "" {
			return filepath.Join(dir, fileName), nil
		}
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, relDir, fileName), nil
	case "project":
		return filepath.Join(relDir, fileName), nil
	default:
		return "", fmt.Errorf("unsupported scope: %s", scope)
	}
}

func senpiHome() string {
	for _, key := range []string{"OMO_CODING_AGENT_DIR", "SENPI_CODING_AGENT_DIR", "SENPI_HOME"} {
		if p := os.Getenv(key); p != "" {
			return p
		}
	}
	h, _ := os.UserHomeDir()
	p := filepath.Join(h, ".omo", "agent")
	if _, err := os.Stat(p); err == nil {
		return p
	}
	return filepath.Join(h, ".senpi", "agent")
}

func senpiSettingsPath(scope string) (string, error) {
	switch scope {
	case "user":
		return filepath.Join(senpiHome(), "extensions", "agent-notify.ts"), nil
	case "project":
		return filepath.Join(".senpi", "extensions", "agent-notify.ts"), nil
	default:
		return "", fmt.Errorf("unsupported scope: %s", scope)
	}
}
