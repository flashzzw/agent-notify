package notify

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

const wslPowerShellPath = "/mnt/c/Windows/System32/WindowsPowerShell/v1.0/powershell.exe"

type Runner func(context.Context, string, io.Reader, ...string) error

func DefaultRunner(ctx context.Context, name string, stdin io.Reader, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdin = stdin
	prepareCommand(cmd)
	// PowerShell may print payloads on failure; report status only.
	return cmd.Run()
}

func IsWSL() bool {
	return WSLVersion() > 0
}

// DesktopDiagnostics 表示 Windows 桌面通知环境的只读诊断结果，
// 供 doctor 与系统通知前提检查共用同一套环境判定。
type DesktopDiagnostics struct {
	Available      bool
	Platform       string // "windows"、"wsl" 或其他 runtime.GOOS
	WSLVersion     int    // 1 或 2（仅 Platform == "wsl" 且已识别时非零）
	OSBuild        int    // Windows Build 号（如 19045、22631）；轻量检查时为 0
	OSVersionLabel string // 如 "Windows 11 23H2 (Build 22631)"
	FocusAssist    string // "off"、"priority_only"、"alarms_only" 或 ""
	PowerShellPath string
	Warnings       []string
	Err            error
}

// UrgentSupported 报告已探测到的 Windows 系统是否支持 scenario="urgent"（Windows 11 Build >= 22000）。
func (d DesktopDiagnostics) UrgentSupported() bool {
	return d.OSBuild >= win11MinBuild
}

// FocusAssistLabel 将专注助手 / 勿扰模式状态格式化为面向用户的短标签。
func (d DesktopDiagnostics) FocusAssistLabel() string {
	var state string
	switch d.FocusAssist {
	case "off":
		state = "关闭"
	case "priority_only":
		state = "仅优先通知"
	case "alarms_only":
		state = "仅闹钟"
	default:
		return ""
	}
	return focusAssistTerm(d.UrgentSupported()) + "=" + state
}

// Summary 返回适合 doctor 展示的单行桌面环境摘要（平台、Windows 版本与勿扰状态）。
func (d DesktopDiagnostics) Summary() string {
	parts := make([]string, 0, 3)
	platform := d.Platform
	if platform == "wsl" && d.WSLVersion > 0 {
		platform = fmt.Sprintf("wsl/WSL%d", d.WSLVersion)
	}
	if platform != "" {
		parts = append(parts, platform)
	}
	if d.OSVersionLabel != "" {
		parts = append(parts, d.OSVersionLabel)
	}
	if label := d.FocusAssistLabel(); label != "" {
		parts = append(parts, label)
	}
	return strings.Join(parts, " · ")
}

// DesktopEnv 封装桌面通知环境探测所依赖的外部查询接缝，
// 便于单测完全隔离宿主机状态，支持轻量前提检查与只读深度探针。
type DesktopEnv struct {
	GOOS             string
	IsWSL            func() bool
	WSLVersion       func() int
	LookPath         func(string) (string, error)
	Stat             func(string) (os.FileInfo, error)
	Probe            func(ctx context.Context, psPath string) []string
	ProbeReport      func(ctx context.Context, psPath string) (DesktopProbeReport, error)
	ProbeRunner      ProbeRunner
	UrgentConfigured bool
	EnabledAgents    []string
}

func defaultDesktopEnv() DesktopEnv {
	return DesktopEnv{
		GOOS:       runtime.GOOS,
		IsWSL:      IsWSL,
		WSLVersion: WSLVersion,
		LookPath:   exec.LookPath,
		Stat:       os.Stat,
	}
}

func resolvePowerShell(env DesktopEnv, wsl bool) (string, error) {
	lookPath := env.LookPath
	if lookPath == nil {
		lookPath = exec.LookPath
	}
	if p, err := lookPath("powershell.exe"); err == nil {
		return p, nil
	}
	if wsl {
		stat := env.Stat
		if stat == nil {
			stat = os.Stat
		}
		if st, err := stat(wslPowerShellPath); err == nil && !st.IsDir() {
			if p, err := lookPath(wslPowerShellPath); err == nil {
				return p, nil
			}
		}
	}
	return "", fmt.Errorf("未找到 powershell.exe；WSL 请启用 Windows 互操作和 Windows PATH")
}

// PowerShellPath locates Windows PowerShell on native Windows and WSL.
func PowerShellPath() string {
	env := defaultDesktopEnv()
	if p, err := resolvePowerShell(env, env.IsWSL()); err == nil {
		return p
	}
	return "powershell.exe"
}

// DiagnoseDesktop 执行轻量、无子进程的 Windows/WSL 桌面通知前提检查，不发送任何通知。
// BuildSender("system") 在 hook 路径调用它，因此不启动 PowerShell 探针以保持零额外延迟。
func DiagnoseDesktop(ctx context.Context) DesktopDiagnostics {
	return DiagnoseDesktopWith(ctx, defaultDesktopEnv())
}

// DiagnoseDesktopFull 执行包含只读 PowerShell 探针的完整桌面通知诊断（供 doctor 使用）：
// 检测 Windows Build、专注助手/勿扰模式、全屏状态、全局/应用通知开关与已启用 Agent 的开始菜单快捷方式。
func DiagnoseDesktopFull(ctx context.Context, opts DesktopProbeOptions) DesktopDiagnostics {
	env := defaultDesktopEnv()
	env.ProbeRunner = defaultProbeRunner
	env.UrgentConfigured = opts.UrgentConfigured
	env.EnabledAgents = opts.EnabledAgents
	return DiagnoseDesktopWith(ctx, env)
}

// DiagnoseDesktopWith 使用给定的环境接缝执行只读桌面通知诊断。
func DiagnoseDesktopWith(ctx context.Context, env DesktopEnv) DesktopDiagnostics {
	goos := env.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	wsl := false
	wslVer := 0
	if goos == "linux" {
		if env.IsWSL != nil {
			wsl = env.IsWSL()
		} else if env.WSLVersion != nil {
			wslVer = env.WSLVersion()
			wsl = wslVer > 0
		} else {
			wsl = IsWSL()
		}
		if wsl && wslVer == 0 && env.WSLVersion != nil {
			wslVer = env.WSLVersion()
		}
	}
	platform := goos
	if wsl {
		platform = "wsl"
	}
	if goos != "windows" && !wsl {
		return DesktopDiagnostics{
			Platform: platform,
			Err:      fmt.Errorf("系统通知仅支持 Windows 10/11 或 WSL"),
		}
	}
	psPath, err := resolvePowerShell(env, wsl)
	if err != nil {
		return DesktopDiagnostics{
			Platform:   platform,
			WSLVersion: wslVer,
			Err:        err,
		}
	}
	diag := DesktopDiagnostics{
		Available:      true,
		Platform:       platform,
		WSLVersion:     wslVer,
		PowerShellPath: psPath,
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if env.ProbeReport != nil || env.ProbeRunner != nil {
		var (
			report DesktopProbeReport
			err    error
		)
		if env.ProbeReport != nil {
			report, err = env.ProbeReport(ctx, psPath)
		} else {
			report, err = runWindowsDesktopProbe(ctx, psPath, env.EnabledAgents, env.ProbeRunner)
		}
		if err != nil {
			diag.Warnings = append(diag.Warnings, "未能读取 Windows 勿扰与通知状态，请确保 Windows 互操作正常。")
		} else {
			diag.OSBuild = report.OSBuild
			diag.OSVersionLabel = WindowsVersionLabel(report.OSBuild, report.OSDisplayVersion)
			diag.FocusAssist = FocusAssistState(report.QuietHoursProfile)
			diag.Warnings = append(diag.Warnings, EvaluateDesktopProbe(report, wslVer, env.UrgentConfigured)...)
		}
	}
	if env.Probe != nil {
		diag.Warnings = append(diag.Warnings, env.Probe(ctx, psPath)...)
	}
	return diag
}

// SystemStatus checks prerequisites without sending a notification.
func SystemStatus() error {
	return DiagnoseDesktop(context.Background()).Err
}
