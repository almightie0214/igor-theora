$ErrorActionPreference = 'Stop'
$PSModuleAutoLoadingPreference = 'None'
[Console]::OutputEncoding = [Text.Encoding]::UTF8
$id = $env:THEORA_DESKTOP_ID
$exe = $env:THEORA_DESKTOP_EXE
$hk = [Microsoft.Win32.Registry]::CurrentUser
$base = 'Software\Microsoft\Windows\CurrentVersion'
$app = "Software\Classes\AppUserModelId\$id"
$failures = [Collections.Generic.List[string]]::new()

function Remove-DesktopKey($key) {
    try { $hk.DeleteSubKeyTree($key,$false) }
    catch { $failures.Add("HKCU\$key - $_") }
}

if ($hk.OpenSubKey($app)) {
    try {
        [Windows.UI.Notifications.ToastNotificationManager,Windows.UI.Notifications,ContentType=WindowsRuntime]::History.Clear($id)
    } catch { $failures.Add("$id - $_") }
    $guid = [Microsoft.Win32.Registry]::GetValue("HKEY_CURRENT_USER\$app",'CustomActivator','')
    if ($guid -match '^\{[0-9a-f-]{36}\}$') {
        $cls = "Software\Classes\CLSID\$guid"
        $server = [Microsoft.Win32.Registry]::GetValue("HKEY_CURRENT_USER\$cls\LocalServer32",'','')
        if ($server -eq ('"' + $exe + '"')) {
            $icon = [Microsoft.Win32.Registry]::GetValue("HKEY_CURRENT_USER\$app",'IconUri','')
            if ($icon -eq [IO.Path]::Combine([IO.Path]::GetTempPath(), "$id$guid.png")) {
                try { [IO.File]::Delete($icon) } catch { $failures.Add("$icon - $_") }
            }
            Remove-DesktopKey $cls
        }
    }
    Remove-DesktopKey $app
}
Remove-DesktopKey "Software\$id\NotificationCategories"
$categories = $hk.OpenSubKey("Software\$id")
if ($categories -and !$categories.SubKeyCount -and !$categories.ValueCount) { Remove-DesktopKey "Software\$id" }
Remove-DesktopKey "$base\Notifications\Settings\$id"
Remove-DesktopKey "$base\PushNotifications\Backup\$id"
$run = $hk.OpenSubKey("$base\Run",$true)
if ($run -and $run.GetValue($id) -eq ('"' + $exe + '"')) { $run.DeleteValue($id) }
$scheme = 'Software\Classes\theora'
if ([Microsoft.Win32.Registry]::GetValue("HKEY_CURRENT_USER\$scheme\shell\open\command",'','') -eq ('"' + $exe + '" "%1"')) { Remove-DesktopKey $scheme }
$tray = 'Control Panel\NotifyIconSettings'
$icons = $hk.OpenSubKey($tray)
if ($icons) {
    foreach ($name in $icons.GetSubKeyNames()) {
        $path = [Microsoft.Win32.Registry]::GetValue("HKEY_CURRENT_USER\$tray\$name",'ExecutablePath','')
        $path = $path -replace '^\{F1B32785-6FBA-4FCF-9D55-7B8E7F157091\}', [Environment]::GetFolderPath('LocalApplicationData')
        if ($path -eq $exe) { Remove-DesktopKey "$tray\$name" }
    }
}
if ($failures.Count) { throw ($failures -join [Environment]::NewLine) }
