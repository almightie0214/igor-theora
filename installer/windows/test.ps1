# Only a disposable hosted machine may run the install and data-removal cases.
$ErrorActionPreference = 'Stop'
if ($env:GITHUB_ACTIONS -ne 'true' -or $env:RUNNER_ENVIRONMENT -ne 'github-hosted' -or
    $env:RUNNER_OS -ne 'Windows') { throw 'Requires a fresh GitHub-hosted Windows runner' }
$root = "$env:LOCALAPPDATA\Programs\Theora"
$secrets = "$env:USERPROFILE\.theora\secrets"
$machine = 'HKLM:\SOFTWARE\theora-sandbox'
$shortcut = Join-Path ([Environment]::GetFolderPath('Programs')) 'Theora.lnk'
foreach ($p in $root,$secrets,$machine,$shortcut) {
    if (Test-Path -LiteralPath $p) { throw "Unexpected existing installation: $p" }
}
$setup = (Get-Item '.theora\setup\Theora-*-x64.exe').FullName
$app = "$root\bin\theora-app.exe"
$record = "$root\setup\installed.json"
$probe = (Resolve-Path '.theora\setup\srt-win.exe').Path
$hash = [Security.Cryptography.SHA256]::HashData([Text.Encoding]::UTF8.GetBytes($root.ToLowerInvariant()))
$id = 'Theora.Desktop.' + [Convert]::ToHexString($hash,0,8).ToLowerInvariant()
$classes = 'HKCU:\Software\Classes'
$windows = 'HKCU:\Software\Microsoft\Windows\CurrentVersion'
$registration = "$classes\AppUserModelId\$id"
$run = "$windows\Run"
$tray = 'HKCU:\Control Panel\NotifyIconSettings'
function Assert-Path($Path, $Exists = $true) {
    if ((Test-Path -LiteralPath $Path) -ne $Exists) { throw "Expected exists=$Exists for $Path" }
}
function Invoke-Wizard($Program, $Options, $Log) {
    $path = "$env:RUNNER_TEMP\$Log.log"
    $argsLine = "/VERYSILENT /SUPPRESSMSGBOXES /NORESTART /LOG=""$path"" $Options"
    $proc = Start-Process -WindowStyle Hidden -FilePath $Program -ArgumentList $argsLine -Wait -PassThru
    if ($proc.ExitCode) {
        Get-Content $path -Tail 60
        throw "$Program failed: $($proc.ExitCode)"
    }
}
function Get-SandboxStatus {
    $state = & $probe status | ConvertFrom-Json
    if ($LASTEXITCODE -or !$state.user.setup_version) { throw 'Cannot query sandbox' }
    return $state
}
function Assert-Installed($Profile) {
    foreach ($path in $app,"$root\bin\theora-worker.exe",$shortcut,$record,"$root\licenses\NOTICE.txt",$machine) {
        Assert-Path $path
    }
    Assert-Path "$root\bin\theora.exe" $false
    $tools = Get-Content "$root\config\tools.json" -Raw | ConvertFrom-Json
    foreach ($path in $tools.node,$tools.git,$tools.srt) { Assert-Path $path }
    if ($tools.node -ne (Get-Command node.exe).Source -or $tools.git -ne (Get-Command git.exe).Source) {
        throw 'Existing Node or Git was replaced'
    }
    $env:Path = "$(Split-Path $tools.node);$env:Path"
    $version = (Get-Content core/sandbox/srt-version.txt -Raw).Trim()
    $actual = & $tools.srt --version
    if ($LASTEXITCODE -or $actual -ne $version) { throw "Unexpected sandbox version $actual" }
    $state = Get-SandboxStatus
    $i = Get-Content $record -Raw | ConvertFrom-Json
    if (!$state.user.cred_present -or !$state.wfp.allow_loopback -or
        $state.user.setup_version -ne $state.user.marker_version -or
        $state.user.marker_user_sid -ne $i.machine_sid -or !$i.machine_sid -or
        ($state.user.profile_grant.state -eq 'present') -ne $Profile -or
        [bool]$i.profile_sid -ne $Profile) { throw "Registration mismatch: $($state.user.marker_version)" }
}

Invoke-Wizard $setup '' install
Assert-Installed $true
$log = "$env:RUNNER_TEMP\measure.log"
$proc = Start-Process -WindowStyle Hidden -FilePath $app -ArgumentList '--port 0 --measure 3' -Wait -PassThru -RedirectStandardError $log
$lines = Get-Content $log
$lines
if ($proc.ExitCode -or ($lines -match 'load \d+ ').Count -ne 3 -or !($lines -match 'complete')) { throw 'Desktop measurement failed' }
Assert-Path $registration
$toast = Get-ItemProperty -LiteralPath $registration
$class = "$classes\CLSID\$($toast.CustomActivator)"
Assert-Path $class
Assert-Path "$secrets\webview2\$id"
$token = (Get-FileHash "$root\config\console-token").Hash
$database = "$root\data\theora.sqlite3"
Assert-Path $database
$secret = "$secrets\installer-test"
Set-Content $secret 'keep'
if (!(Test-Path $run)) { New-Item -Path $run | Out-Null }
Set-ItemProperty -LiteralPath $run -Name $id -Value ('"' + $app + '"')
$live = Start-Process -WindowStyle Hidden -FilePath $app -ArgumentList '--port 0' -PassThru
$idle = [Diagnostics.Stopwatch]::StartNew()
while (!(Get-NetTCPConnection -State Listen -LocalAddress 127.0.0.1 -OwningProcess $live.Id -ErrorAction SilentlyContinue)) {
    if ($live.HasExited -or $idle.Elapsed.TotalSeconds -gt 60) { throw 'No desktop server before reinstall' }
    Start-Sleep -Milliseconds 200
}
Invoke-Wizard $setup '' reinstall
if (!$live.HasExited) { throw 'Reinstall did not stop the running app' }
Assert-Installed $true
if ((Get-FileHash "$root\config\console-token").Hash -ne $token) { throw 'Reinstall replaced settings' }
Invoke-Wizard (Get-Item "$root\setup\unins*.exe").FullName '' keep
foreach ($path in $secret,$database,"$secrets\webview2\$id","$root\config\console-token") { Assert-Path $path }
foreach ($path in "$root\bin","$root\npm","$root\setup","$root\config\tools.json",$shortcut,$registration,$class,
    "HKCU:\Software\$id\NotificationCategories","$windows\Notifications\Settings\$id","$windows\PushNotifications\Backup\$id") {
    Assert-Path $path $false
}
if ($toast.IconUri) { Assert-Path $toast.IconUri $false }
if ((Get-Item -LiteralPath $run).GetValue($id)) { throw 'Startup entry remained' }
$env:THEORA_DESKTOP_ID = $id
& "$env:SystemRoot\System32\WindowsPowerShell\v1.0\powershell.exe" -NoProfile -NonInteractive -Command '
    $ErrorActionPreference = "Stop"
    if (@([Windows.UI.Notifications.ToastNotificationManager,Windows.UI.Notifications,ContentType=WindowsRuntime]::History.GetHistory($env:THEORA_DESKTOP_ID)).Count) { exit 1 }
'
if ($LASTEXITCODE) { throw 'Notification history was not cleared' }
if (Test-Path $tray) {
    if (Get-ChildItem $tray | Where-Object { $_.GetValue('ExecutablePath') -like '*\Programs\Theora\bin\theora-app.exe' }) {
        throw 'Tray entry remained'
    }
}
function Assert-Unregistered {
    $state = Get-SandboxStatus
    if ($state.user.cred_present -or $state.user.user.exists -or $state.user.user.group_exists -or
        $state.wfp.allow_loopback -or $state.user.profile_grant.state -ne 'none') { throw 'Sandbox remnants' }
}
Assert-Unregistered
Invoke-Wizard $setup '/PROFILE=0' restricted
Assert-Installed $false
Invoke-Wizard (Get-Item "$root\setup\unins*.exe").FullName '/DELETEDATA=1' delete
Assert-Unregistered
foreach ($path in $secrets,$shortcut,"$root\bin","$root\setup","$root\config","$root\data","$root\npm","$root\licenses") {
    Assert-Path $path $false
}

# A registration provided by another program must survive removal.
& $probe install --allow-loopback
if ($LASTEXITCODE) { throw 'Cannot prepare existing registration' }
try {
    $sid = (Get-SandboxStatus).user.marker_user_sid
    Invoke-Wizard $setup '/PROFILE=0' existing
    $i = Get-Content $record -Raw | ConvertFrom-Json
    if (!$sid -or $i.machine_sid -or $i.profile_sid) { throw 'Claimed existing registration' }
    Invoke-Wizard (Get-Item "$root\setup\unins*.exe").FullName '/DELETEDATA=1' preserve
    if ((Get-SandboxStatus).user.marker_user_sid -ne $sid) { throw 'Existing registration removed' }
} finally {
    & $probe uninstall
    if ($LASTEXITCODE) { throw 'Fixture removal failed' }
}
Assert-Unregistered
