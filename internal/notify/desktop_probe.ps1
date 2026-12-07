$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
[Console]::OutputEncoding = [Text.UTF8Encoding]::new($false)
$inputRaw = [Console]::In.ReadToEnd()
$req = $null
if (-not [string]::IsNullOrWhiteSpace($inputRaw)) {
    $req = [Text.Encoding]::UTF8.GetString([Convert]::FromBase64String($inputRaw.Trim())) | ConvertFrom-Json
}
$osBuild = 0
$osDisplay = ''
try {
    $cv = Get-ItemProperty -Path 'HKLM:\SOFTWARE\Microsoft\Windows NT\CurrentVersion' -ErrorAction Stop
    if ($null -ne $cv.CurrentBuild) { $osBuild = [int]$cv.CurrentBuild }
    elseif ($null -ne $cv.CurrentBuildNumber) { $osBuild = [int]$cv.CurrentBuildNumber }
    if ($cv.DisplayVersion) { $osDisplay = [string]$cv.DisplayVersion }
    elseif ($cv.ReleaseId) { $osDisplay = [string]$cv.ReleaseId }
} catch {}

$qns = 0
$wnfProfile = -1
try {
    Add-Type -TypeDefinition @"
using System;
using System.Runtime.InteropServices;
public static class AgentNotifyDesktopProbe {
    [DllImport("shell32.dll")]
    public static extern int SHQueryUserNotificationState(out int state);
    [DllImport("ntdll.dll")]
    private static extern int NtQueryWnfStateData(
        ref ulong stateName, IntPtr typeId, IntPtr explicitScope,
        out uint changeStamp, byte[] buffer, ref uint bufferSize);
    public static int QueryQuietHours() {
        ulong name = 0x0D83063EA3BF1C75UL;
        uint stamp = 0; byte[] buf = new byte[4]; uint size = 4;
        int st = NtQueryWnfStateData(ref name, IntPtr.Zero, IntPtr.Zero, out stamp, buf, ref size);
        return (st == 0 && size >= 4) ? BitConverter.ToInt32(buf, 0) : -1;
    }
}
"@
    $tmpQns = 0
    if ([AgentNotifyDesktopProbe]::SHQueryUserNotificationState([ref]$tmpQns) -eq 0) { $qns = $tmpQns }
    $wnfProfile = [AgentNotifyDesktopProbe]::QueryQuietHours()
} catch {}

$globalEnabled = $null
try {
    $p = Get-ItemProperty -Path 'HKCU:\Software\Microsoft\Windows\CurrentVersion\PushNotifications' -Name 'ToastEnabled' -ErrorAction SilentlyContinue
    if ($null -ne $p -and $null -ne $p.ToastEnabled) { $globalEnabled = ([int]$p.ToastEnabled -ne 0) }
} catch {}
try {
    $p2 = Get-ItemProperty -Path 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Notifications\Settings' -Name 'NOC_GLOBAL_SETTING_TOASTS_ENABLED' -ErrorAction SilentlyContinue
    if ($null -ne $p2 -and $null -ne $p2.NOC_GLOBAL_SETTING_TOASTS_ENABLED -and [int]$p2.NOC_GLOBAL_SETTING_TOASTS_ENABLED -eq 0) {
        $globalEnabled = $false
    }
} catch {}

$disabledApps = @()
$nsRoot = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Notifications\Settings'
if (Test-Path $nsRoot) {
    Get-ChildItem -Path $nsRoot -ErrorAction SilentlyContinue | Where-Object { $_.PSChildName -like 'AgentNotify*' } | ForEach-Object {
        try {
            $item = Get-ItemProperty -Path $_.PSPath -Name 'Enabled' -ErrorAction SilentlyContinue
            if ($null -ne $item -and $null -ne $item.Enabled -and [int]$item.Enabled -eq 0) {
                $disabledApps += $_.PSChildName
            }
        } catch {}
    }
}

$missingShortcuts = @()
$shortcutDir = Join-Path ([Environment]::GetFolderPath('Programs')) 'Agent Notify'
$expected = @()
if ($null -ne $req -and $null -ne $req.ExpectedShortcuts) { $expected = @($req.ExpectedShortcuts) }
foreach ($name in $expected) {
    $safe = ([string]$name) -replace '[\\/:*?"<>|]', '_'
    if ([string]::IsNullOrWhiteSpace($safe)) { continue }
    $lnk = Join-Path $shortcutDir ($safe + '.lnk')
    if (-not [IO.File]::Exists($lnk)) { $missingShortcuts += [string]$name }
}

[PSCustomObject]@{
    osBuild            = $osBuild
    osDisplayVersion   = $osDisplay
    quietHoursProfile  = $wnfProfile
    notificationState  = $qns
    globalToastEnabled = $globalEnabled
    disabledApps       = $disabledApps
    missingShortcuts   = $missingShortcuts
} | ConvertTo-Json -Depth 4 -Compress
