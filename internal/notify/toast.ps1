$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
function Write-AtomicFile([string]$path, [scriptblock]$write, [bool]$replace = $false) {
    $tmp = $path + '.' + [Guid]::NewGuid().ToString('N') + '.tmp'
    try {
        & $write $tmp
        if ($replace -and [IO.File]::Exists($path)) {
            try { [IO.File]::Replace($tmp, $path, $null) } catch { [IO.File]::Copy($tmp, $path, $true); [IO.File]::Delete($tmp) }
        } else {
            try { [IO.File]::Move($tmp, $path) } catch { if (-not [IO.File]::Exists($path)) { throw } }
        }
    } finally { if ([IO.File]::Exists($tmp)) { [IO.File]::Delete($tmp) } }
}
$request = [Text.Encoding]::UTF8.GetString([Convert]::FromBase64String([Console]::In.ReadToEnd())) | ConvertFrom-Json
$appID = $request.AppID
$iconPath = $null
$icoPath = $null
if ($request.Icon) {
    $iconDir = Join-Path ([Environment]::GetFolderPath('LocalApplicationData')) 'AgentNotify\icons'
    [IO.Directory]::CreateDirectory($iconDir) | Out-Null
    $iconBytes = [Convert]::FromBase64String($request.Icon)
    $iconPath = Join-Path $iconDir $request.IconFile
    if (-not [IO.File]::Exists($iconPath)) {
        Write-AtomicFile $iconPath { param($p) [IO.File]::WriteAllBytes($p, $iconBytes) }
    }
    if ($iconBytes.Length -ge 24 -and $iconBytes[0] -eq 0x89 -and $iconBytes[1] -eq 0x50) {
        $icoPath = [IO.Path]::ChangeExtension($iconPath, '.ico')
        if (-not [IO.File]::Exists($icoPath)) {
            $w = ([int]$iconBytes[16] -shl 24) -bor ([int]$iconBytes[17] -shl 16) -bor ([int]$iconBytes[18] -shl 8) -bor [int]$iconBytes[19]
            $h = ([int]$iconBytes[20] -shl 24) -bor ([int]$iconBytes[21] -shl 16) -bor ([int]$iconBytes[22] -shl 8) -bor [int]$iconBytes[23]
            $icoBytes = New-Object byte[] (22 + $iconBytes.Length)
            $icoBytes[2] = 1; $icoBytes[4] = 1
            $icoBytes[6] = if ($w -ge 256) { [byte]0 } else { [byte]$w }
            $icoBytes[7] = if ($h -ge 256) { [byte]0 } else { [byte]$h }
            $icoBytes[10] = 1; $icoBytes[12] = 32
            [Array]::Copy([BitConverter]::GetBytes([uint32]$iconBytes.Length), 0, $icoBytes, 14, 4)
            [Array]::Copy([BitConverter]::GetBytes([uint32]22), 0, $icoBytes, 18, 4)
            [Array]::Copy($iconBytes, 0, $icoBytes, 22, $iconBytes.Length)
            Write-AtomicFile $icoPath { param($p) [IO.File]::WriteAllBytes($p, $icoBytes) }
        }
    }
}
$key = 'HKCU:\Software\Classes\AppUserModelId\' + $appID
$prevIcon = $null
if (Test-Path $key) {
    try { $prevIcon = [string](Get-ItemPropertyValue -Path $key -Name 'IconUri' -ErrorAction Stop) } catch {}
} else {
    New-Item -Path $key -Force | Out-Null
}
New-ItemProperty -Path $key -Name 'DisplayName' -Value $request.DisplayName -PropertyType String -Force | Out-Null
if ($iconPath) {
    New-ItemProperty -Path $key -Name 'IconUri' -Value $iconPath -PropertyType String -Force | Out-Null
}
# Per-Agent Start Menu .lnk with System.AppUserModel.ID for Win10/11 notification identity.
# Fast-path skips Add-Type once the shortcut exists and the icon hash is unchanged.
$safeName = ([string]$request.DisplayName) -replace '[\\/:*?"<>|]', '_'
if ([string]::IsNullOrWhiteSpace($safeName)) { $safeName = 'Agent Notify' }
$shortcutDir = Join-Path ([Environment]::GetFolderPath('Programs')) 'Agent Notify'
$shortcutPath = Join-Path $shortcutDir ($safeName + '.lnk')
$iconChanged = [bool]($iconPath -and $prevIcon -ne $iconPath)
if ((-not [IO.File]::Exists($shortcutPath)) -or $iconChanged) {
    try {
        [IO.Directory]::CreateDirectory($shortcutDir) | Out-Null
        Add-Type -TypeDefinition @"
using System;
using System.Runtime.InteropServices;
public static class AgentNotifyLnk {
    [ComImport, Guid("00021401-0000-0000-C000-000000000046")] private class CShellLink {}
    [ComImport, InterfaceType(ComInterfaceType.InterfaceIsIUnknown), Guid("000214F9-0000-0000-C000-000000000046")]
    private interface IShellLinkW {
        void _0(); void _1(); void _2(); void _3();
        void SetDescription([MarshalAs(UnmanagedType.LPWStr)] string n);
        void _5(); void _6(); void _7(); void _8(); void _9(); void _10(); void _11();
        void SetShowCmd(int s); void _13();
        void SetIconLocation([MarshalAs(UnmanagedType.LPWStr)] string p, int i);
        void _15(); void _16();
        void SetPath([MarshalAs(UnmanagedType.LPWStr)] string f);
    }
    [ComImport, InterfaceType(ComInterfaceType.InterfaceIsIUnknown), Guid("0000010b-0000-0000-C000-000000000046")]
    private interface IPersistFile {
        void _0(); void _1(); void _2();
        void Save([MarshalAs(UnmanagedType.LPWStr)] string f, [MarshalAs(UnmanagedType.Bool)] bool r);
        void _4(); void _5();
    }
    [StructLayout(LayoutKind.Sequential, Pack = 4)] private struct PK { public Guid g; public uint p; }
    [StructLayout(LayoutKind.Explicit, Size = 24)] private struct PV {
        [FieldOffset(0)] public ushort vt; [FieldOffset(8)] public IntPtr ptr; [FieldOffset(8)] public uint u;
    }
    [ComImport, InterfaceType(ComInterfaceType.InterfaceIsIUnknown), Guid("886D8EEB-8CF2-4446-8D02-CDBA1DBDCF99")]
    private interface IPropertyStore {
        void _0(); void _1(); void _2();
        void SetValue(ref PK k, ref PV v); void Commit();
    }
    [DllImport("ole32.dll")] private static extern int PropVariantClear(ref PV v);
    public static void Write(string lnk, string target, string desc, string ico, string appId) {
        var link = (IShellLinkW)new CShellLink();
        link.SetPath(target); link.SetDescription(desc); link.SetShowCmd(7);
        if (!string.IsNullOrEmpty(ico)) link.SetIconLocation(ico, 0);
        var store = (IPropertyStore)link;
        var kId = new PK { g = new Guid("9F4C2855-9F79-4B39-A8D0-E1D42DE1D5F3"), p = 5 };
        var pvId = new PV { vt = 31, ptr = Marshal.StringToCoTaskMemUni(appId) };
        try { store.SetValue(ref kId, ref pvId); } finally { PropVariantClear(ref pvId); }
        var kPin = new PK { g = new Guid("9F4C2855-9F79-4B39-A8D0-E1D42DE1D5F3"), p = 12 };
        var pvPin = new PV { vt = 19, u = 1 };
        store.SetValue(ref kPin, ref pvPin);
        store.Commit();
        ((IPersistFile)link).Save(lnk, true);
    }
}
"@
        $targetExe = Join-Path ([Environment]::GetFolderPath('System')) 'rundll32.exe'
        Write-AtomicFile $shortcutPath { param($p) [AgentNotifyLnk]::Write($p, $targetExe, $request.DisplayName, $icoPath, $appID) } $true
    } catch {}
}
$osBuild = 0
try { $osBuild = [int](Get-ItemPropertyValue -Path 'HKLM:\SOFTWARE\Microsoft\Windows NT\CurrentVersion' -Name 'CurrentBuild' -ErrorAction Stop) } catch {}
$toastXml = [string]$request.XML
if ($osBuild -gt 0 -and $osBuild -lt 22000) {
    $toastXml = [regex]::Replace($toastXml, '\s+scenario="urgent"', '')
}
[Windows.UI.Notifications.ToastNotificationManager, Windows.UI.Notifications, ContentType = WindowsRuntime] | Out-Null
[Windows.Data.Xml.Dom.XmlDocument, Windows.Data.Xml.Dom.XmlDocument, ContentType = WindowsRuntime] | Out-Null
$xml = New-Object Windows.Data.Xml.Dom.XmlDocument
$xml.LoadXml($toastXml)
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
try {
    $notifier.Show($toast)
} catch {
    if ($toastXml -match '\s+scenario="urgent"') {
        $fallbackXml = New-Object Windows.Data.Xml.Dom.XmlDocument
        $fallbackXml.LoadXml([regex]::Replace($toastXml, '\s+scenario="urgent"', ''))
        $fallbackToast = [Windows.UI.Notifications.ToastNotification]::new($fallbackXml)
        $fallbackToast.ExpirationTime = [DateTimeOffset]::Now.AddSeconds($expireSeconds)
        $notifier.Show($fallbackToast)
    } else { throw }
}
