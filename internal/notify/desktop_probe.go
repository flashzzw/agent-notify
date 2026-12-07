package notify

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/flashzzw/agent-notify/internal/common"
	"github.com/flashzzw/agent-notify/internal/config"
)

//go:embed desktop_probe.ps1
var desktopProbeScript string

const (
	win11MinBuild = 22000

	// WNF_SHEL_QUIETHOURS_ACTIVE_PROFILE_CHANGED 状态值（Win10 专注助手 & Win11 勿扰模式共用）
	quietHoursUnknown      = -1
	quietHoursOff          = 0
	quietHoursPriorityOnly = 1
	quietHoursAlarmsOnly   = 2

	// Win32 QUERY_USER_NOTIFICATION_STATE 枚举值
	qunsNotPresent           = 1
	qunsBusy                 = 2
	qunsRunningD3DFullScreen = 3
	qunsPresentationMode     = 4
	qunsAcceptsNotifications = 5
	qunsQuietTime            = 6
	qunsApp                  = 7
)

// DesktopProbeReport 是只读 PowerShell 探针返回的 Windows 桌面通知状态快照。
// 全字段均为只读采集结果，不修改注册表或发送通知。
type DesktopProbeReport struct {
	OSBuild            int      `json:"osBuild"`
	OSDisplayVersion   string   `json:"osDisplayVersion"`
	QuietHoursProfile  int      `json:"quietHoursProfile"`
	NotificationState  int      `json:"notificationState"`
	GlobalToastEnabled *bool    `json:"globalToastEnabled"`
	DisabledApps       []string `json:"disabledApps"`
	MissingShortcuts   []string `json:"missingShortcuts"`
}

// DetectWSLVersion 依据 GOOS、内核版本字符串与环境变量区分非 WSL（0）、WSL1（1）与 WSL2（2）。
func DetectWSLVersion(goos, osRelease string, getenv func(string) string) int {
	if goos != "linux" {
		return 0
	}
	if getenv == nil {
		getenv = os.Getenv
	}
	lower := strings.ToLower(osRelease)
	isWSL := getenv("WSL_DISTRO_NAME") != "" || getenv("WSL_INTEROP") != "" || strings.Contains(lower, "microsoft")
	if !isWSL {
		return 0
	}
	if getenv("WSL_INTEROP") != "" || strings.Contains(lower, "wsl2") || strings.Contains(lower, "microsoft-standard") {
		return 2
	}
	return 1
}

// WSLVersion 返回当前进程的 WSL 主版本（1 或 2）；非 WSL 返回 0。
func WSLVersion() int {
	data, _ := os.ReadFile("/proc/sys/kernel/osrelease")
	return DetectWSLVersion(runtime.GOOS, string(data), os.Getenv)
}

// WindowsVersionLabel 依据 Build 号与版本代号生成可读的 Windows 10/11 标识。
// Windows 11 的注册表 ProductName 仍为 "Windows 10 ..."，必须以 Build >= 22000 区分。
func WindowsVersionLabel(build int, displayVersion string) string {
	if build <= 0 {
		return ""
	}
	family := "Windows 10"
	if build >= win11MinBuild {
		family = "Windows 11"
	}
	dv := strings.TrimSpace(displayVersion)
	if dv != "" {
		return fmt.Sprintf("%s %s (Build %d)", family, dv, build)
	}
	return fmt.Sprintf("%s (Build %d)", family, build)
}

// DesktopProbeOptions 描述完整桌面诊断（doctor）的上下文参数。
type DesktopProbeOptions struct {
	UrgentConfigured bool
	EnabledAgents    []string // 启用了系统通知的 Agent ID；空时跳过开始菜单快捷方式缺失检查
}

// ProbeRunner 执行只读 PowerShell 探针并返回原始 stdout；可由测试替换以隔离宿主机。
type ProbeRunner func(ctx context.Context, name string, stdin io.Reader, args ...string) ([]byte, error)

func focusAssistTerm(isWin11 bool) string {
	if isWin11 {
		return "勿扰"
	}
	return "专注助手"
}

// FocusAssistState 将 WNF 专注助手/勿扰枚举转为规范状态名。
func FocusAssistState(profile int) string {
	switch profile {
	case quietHoursOff:
		return "off"
	case quietHoursPriorityOnly:
		return "priority_only"
	case quietHoursAlarmsOnly:
		return "alarms_only"
	default:
		return ""
	}
}

// EvaluateDesktopProbe 根据只读探针快照生成面向用户的中文诊断提示（Warnings）。
// 纯函数设计，便于覆盖 Win10 21H2/22H2、Win11 与 WSL1/2 矩阵单测。
func EvaluateDesktopProbe(report DesktopProbeReport, wslVersion int, urgentConfigured bool) []string {
	var warnings []string
	isWin11 := report.OSBuild >= win11MinBuild

	if report.GlobalToastEnabled != nil && !*report.GlobalToastEnabled {
		warnings = append(warnings, "Windows 系统全局通知已关闭，桌面弹窗不会显示；请在「系统 → 通知」重新开启。")
	}

	switch report.QuietHoursProfile {
	case quietHoursPriorityOnly:
		if isWin11 {
			warnings = append(warnings, "Windows 勿扰模式当前已开启（仅优先通知），普通通知会被收纳到通知中心；如需弹窗可将 Agent Notify 加入优先通知，或在系统通知配置中启用 Win11 urgent。")
		} else {
			warnings = append(warnings, "Windows 专注助手当前已开启（仅优先通知），普通通知会被静默收纳；请在「系统 → 专注助手」关闭或将 Agent Notify 加入优先列表。")
		}
	case quietHoursAlarmsOnly:
		if isWin11 {
			warnings = append(warnings, "Windows 勿扰模式当前已开启（仅闹钟），桌面弹窗将被系统静音拦截。")
		} else {
			warnings = append(warnings, "Windows 专注助手当前已开启（仅闹钟），桌面弹窗将被系统静音拦截。")
		}
	}

	switch report.NotificationState {
	case qunsBusy, qunsRunningD3DFullScreen, qunsApp:
		warnings = append(warnings, "检测到当前处于全屏应用或忙碌状态，Windows 可能暂时抑制桌面横幅。")
	case qunsPresentationMode:
		warnings = append(warnings, "检测到当前处于演示模式，Windows 会暂停显示桌面通知横幅。")
	case qunsQuietTime:
		warnings = append(warnings, "检测到系统处于静默时间（Quiet Time），桌面通知可能暂不弹出。")
	}

	for _, appID := range report.DisabledApps {
		warnings = append(warnings, fmt.Sprintf("Windows 通知设置中已禁用 %s，请在「系统 → 通知」重新开启。", appID))
	}

	if urgentConfigured && report.OSBuild > 0 && !isWin11 {
		warnings = append(warnings, fmt.Sprintf("当前系统为 %s，不支持 Windows 11 scenario=\"urgent\"，发送时将自动降级为标准通知。", WindowsVersionLabel(report.OSBuild, report.OSDisplayVersion)))
	}

	if len(report.MissingShortcuts) > 0 {
		if report.OSBuild > 0 && !isWin11 {
			warnings = append(warnings, fmt.Sprintf("开始菜单缺少 Agent 快捷方式（%s）；Windows 10 需要这些快捷方式以显示应用身份与系统通知设置，首次发送通知时会自动创建（可运行 test system 验证）。", strings.Join(report.MissingShortcuts, "、")))
		} else {
			warnings = append(warnings, fmt.Sprintf("开始菜单尚未创建 Agent 快捷方式（%s）；首次发送对应 Agent 通知时会自动补建。", strings.Join(report.MissingShortcuts, "、")))
		}
	}

	if wslVersion == 1 {
		warnings = append(warnings, "当前运行在 WSL1 环境下：Windows 桌面通知经互操作可用，但首次调用可能略慢；建议用 test system 确认弹窗到达。")
	}

	return warnings
}

func expectedShortcutNames(enabledAgents []string) []string {
	if len(enabledAgents) == 0 {
		return nil
	}
	want := make(map[string]bool, len(enabledAgents))
	for _, id := range enabledAgents {
		if norm := config.NormalizeAgent(id); norm != "" {
			want[norm] = true
		}
	}
	var names []string
	for _, spec := range config.AgentCatalog() {
		if want[spec.ID] && spec.DesktopName != "" {
			names = append(names, spec.DesktopName)
		}
	}
	return names
}

type desktopProbeInput struct {
	ExpectedShortcuts []string `json:"ExpectedShortcuts"`
}

func defaultProbeRunner(ctx context.Context, name string, stdin io.Reader, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdin = stdin
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	prepareCommand(cmd)
	if err := cmd.Run(); err != nil {
		return nil, err
	}
	return stdout.Bytes(), nil
}

func runWindowsDesktopProbe(ctx context.Context, psPath string, enabledAgents []string, runner ProbeRunner) (DesktopProbeReport, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if runner == nil {
		runner = defaultProbeRunner
	}
	probeCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()

	payload, err := json.Marshal(desktopProbeInput{ExpectedShortcuts: expectedShortcutNames(enabledAgents)})
	if err != nil {
		return DesktopProbeReport{}, err
	}
	stdout, err := runner(
		probeCtx,
		psPath,
		strings.NewReader(base64.StdEncoding.EncodeToString(payload)),
		"-NoLogo", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden",
		"-EncodedCommand", common.EncodePowerShell(desktopProbeScript),
	)
	if err != nil {
		return DesktopProbeReport{}, err
	}
	raw := bytes.TrimSpace(stdout)
	// 兼容 PowerShell 可能带 UTF-8 BOM 的输出
	raw = bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	var report DesktopProbeReport
	if err := json.Unmarshal(raw, &report); err != nil {
		return DesktopProbeReport{}, fmt.Errorf("解析桌面探测结果失败: %w", err)
	}
	return report, nil
}
