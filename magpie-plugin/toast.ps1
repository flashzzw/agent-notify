$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
$request = [Text.Encoding]::UTF8.GetString([Convert]::FromBase64String([Console]::In.ReadToEnd())) | ConvertFrom-Json
$appID = $request.AppID
$iconPath = $null
if ($request.Icon) {
    $iconDir = Join-Path ([Environment]::GetFolderPath('LocalApplicationData')) 'AgentNotify\icons'
    [IO.Directory]::CreateDirectory($iconDir) | Out-Null
    $iconPath = Join-Path $iconDir $request.IconFile
    if (-not [IO.File]::Exists($iconPath)) {
        $temporaryIcon = $iconPath + '.' + [Guid]::NewGuid().ToString('N') + '.tmp'
        try {
            [IO.File]::WriteAllBytes($temporaryIcon, [Convert]::FromBase64String($request.Icon))
            try { [IO.File]::Move($temporaryIcon, $iconPath) } catch {
                if (-not [IO.File]::Exists($iconPath)) { throw }
            }
        } finally {
            if ([IO.File]::Exists($temporaryIcon)) { [IO.File]::Delete($temporaryIcon) }
        }
    }
}
$key = 'HKCU:\Software\Classes\AppUserModelId\' + $appID
if (-not (Test-Path $key)) { New-Item -Path $key -Force | Out-Null }
New-ItemProperty -Path $key -Name 'DisplayName' -Value $request.DisplayName -PropertyType String -Force | Out-Null
if ($iconPath) {
    New-ItemProperty -Path $key -Name 'IconUri' -Value $iconPath -PropertyType String -Force | Out-Null
}
[Windows.UI.Notifications.ToastNotificationManager, Windows.UI.Notifications, ContentType = WindowsRuntime] | Out-Null
[Windows.Data.Xml.Dom.XmlDocument, Windows.Data.Xml.Dom.XmlDocument, ContentType = WindowsRuntime] | Out-Null
$xml = New-Object Windows.Data.Xml.Dom.XmlDocument
$xml.LoadXml($request.XML)
$toast = [Windows.UI.Notifications.ToastNotification]::new($xml)
$expireSeconds = 300
if ($null -ne $request.ExpirationSeconds -and [int]$request.ExpirationSeconds -gt 0) {
    $expireSeconds = [int]$request.ExpirationSeconds
}
$toast.ExpirationTime = [DateTimeOffset]::Now.AddSeconds($expireSeconds)
$notifier = [Windows.UI.Notifications.ToastNotificationManager]::CreateToastNotifier($appID)
# Before the first toast, Windows may not have settings for this app yet.
# PowerShell's property access hides the resulting E_ELEMENT_NOT_FOUND as null.
$setting = $null
try { $setting = $notifier.get_Setting() } catch {
    if ($_.Exception.InnerException.HResult -ne -2147023728) { throw }
}
if ($null -ne $setting -and $setting -ne [Windows.UI.Notifications.NotificationSetting]::Enabled) { throw 'Windows notifications are disabled for Agent Notify or by policy' }
$notifier.Show($toast)
