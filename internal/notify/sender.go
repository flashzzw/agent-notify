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
	if runtime.GOOS != "linux" {
		return false
	}
	if os.Getenv("WSL_DISTRO_NAME") != "" || os.Getenv("WSL_INTEROP") != "" {
		return true
	}
	data, _ := os.ReadFile("/proc/sys/kernel/osrelease")
	return strings.Contains(strings.ToLower(string(data)), "microsoft")
}

// DesktopDiagnostics 表示 Windows 桌面通知环境的只读诊断结果，
// 供 doctor 与系统通知前提检查共用同一套环境判定。
type DesktopDiagnostics struct {
	Available      bool
	Platform       string // "windows"、"wsl" 或其他 runtime.GOOS
	PowerShellPath string
	Warnings       []string
	Err            error
}

// DesktopEnv 封装桌面通知环境探测所依赖的外部查询接缝，
// 便于单测完全隔离宿主机状态，并为 0.2.x 只读探针（OS Build / 勿扰状态）预留单一扩展点。
type DesktopEnv struct {
	GOOS     string
	IsWSL    func() bool
	LookPath func(string) (string, error)
	Stat     func(string) (os.FileInfo, error)
	Probe    func(ctx context.Context, psPath string) []string
}

func defaultDesktopEnv() DesktopEnv {
	return DesktopEnv{
		GOOS:     runtime.GOOS,
		IsWSL:    IsWSL,
		LookPath: exec.LookPath,
		Stat:     os.Stat,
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

// DiagnoseDesktop 检查 Windows/WSL 桌面通知环境，不发送任何通知。
func DiagnoseDesktop(ctx context.Context) DesktopDiagnostics {
	return DiagnoseDesktopWith(ctx, defaultDesktopEnv())
}

// DiagnoseDesktopWith 使用给定的环境接缝执行只读桌面通知诊断。
func DiagnoseDesktopWith(ctx context.Context, env DesktopEnv) DesktopDiagnostics {
	goos := env.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	wsl := false
	if goos == "linux" {
		if env.IsWSL != nil {
			wsl = env.IsWSL()
		} else {
			wsl = IsWSL()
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
			Platform: platform,
			Err:      err,
		}
	}
	diag := DesktopDiagnostics{
		Available:      true,
		Platform:       platform,
		PowerShellPath: psPath,
	}
	if env.Probe != nil {
		if ctx == nil {
			ctx = context.Background()
		}
		diag.Warnings = env.Probe(ctx, psPath)
	}
	return diag
}

// SystemStatus checks prerequisites without sending a notification.
func SystemStatus() error {
	return DiagnoseDesktop(context.Background()).Err
}
