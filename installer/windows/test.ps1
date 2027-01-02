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
$admin = Join-Path $env:ProgramFiles ("Theora-" + [Security.Principal.WindowsIdentity]::GetCurrent().User.Value)
if (Test-Path -LiteralPath $admin) { throw "Existing admin copy: $admin" }
$probe = (Resolve-Path '.theora\setup\srt-win.exe').Path
$srtHash = (Get-FileHash $probe).Hash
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
function Invoke-Wizard($Program, $Options, $Log, [switch]$ExpectFailure, [string[]]$Text) {
    $path = "$env:RUNNER_TEMP\$Log.log"
    $argsLine = "/VERYSILENT /SUPPRESSMSGBOXES /NORESTART /LOG=""$path"" $Options"
    $proc = Start-Process -WindowStyle Hidden -FilePath $Program -ArgumentList $argsLine -Wait -PassThru
    if (($proc.ExitCode -ne 0) -ne [bool]$ExpectFailure) {
        Get-Content $path -Tail 60
        throw "$Program failed: $($proc.ExitCode)"
    }
    foreach ($line in $Text) {
        if (!(Select-String -Quiet -SimpleMatch -LiteralPath $path -Pattern $line)) {
            Get-Content -LiteralPath $path -Tail 60
            throw "Missing wizard text in ${Log}: $line"
        }
    }
}
function Get-SandboxStatus {
    $state = & $probe status | ConvertFrom-Json
    if ($LASTEXITCODE -or !$state.user.setup_version) { throw 'Cannot query sandbox' }
    return $state
}
function Assert-Installed($Profile, $ExpectedGit = (Get-Command git.exe).Source) {
    foreach ($path in $app,"$root\bin\theora-worker.exe","$root\bin\theora-asr.exe","$root\licenses\TinyASR.txt",$shortcut,$record,"$root\licenses\NOTICE.txt",$machine) {
        Assert-Path $path
    }
    Assert-Path "$root\bin\theora.exe" $false
    $tools = Get-Content "$root\config\tools.json" -Raw | ConvertFrom-Json
    foreach ($path in $tools.node,$tools.git,$tools.srt) { Assert-Path $path }
    if ($tools.git_error -or $tools.node -ne (Get-Command node.exe).Source -or $tools.git -ne $ExpectedGit) {
        throw 'Unexpected Node or Git selection'
    }
    foreach ($pair in @(@('theora-admin.exe','theora-setup.exe'),@('srt-win.exe','srt-win.exe'))) {
        $file = Join-Path $admin $pair[0]
        if ((Get-FileHash $file).Hash -ne (Get-FileHash ".theora\setup\$($pair[1])").Hash) {
            throw "Wrong protected copy: $file"
        }
    }
    foreach ($path in $admin,"$admin\theora-admin.exe","$admin\srt-win.exe") {
        $rules = (Get-Acl -LiteralPath $path).GetAccessRules($true,$true,[Security.Principal.SecurityIdentifier])
        foreach ($rule in $rules) {
            if ($rule.IdentityReference.Value -notin 'S-1-5-18','S-1-5-32-544' -and
                $rule.AccessControlType -eq 'Allow' -and ([int]$rule.FileSystemRights -band 0xC0156)) {
                throw "Unprotected administrator file: $path"
            }
        }
    }
    $env:Path = "$(Split-Path $tools.node);$env:Path"
    $version = (Get-Content core/sandbox/srt-version.txt -Raw).Trim()
    $actual = & $tools.srt --version
    if ($LASTEXITCODE -or $actual -ne $version) { throw "Unexpected sandbox version $actual" }
    $state = Get-SandboxStatus
    $owner = (Get-ItemProperty $machine).TheoraDesktopSid
    if (!$state.user.cred_present -or !$state.wfp.allow_loopback -or
        $state.user.setup_version -ne $state.user.marker_version -or
        $state.user.marker_user_sid -ne $owner -or !$owner -or
        ($state.user.profile_grant.state -eq 'present') -ne $Profile) { throw "Registration mismatch: $($state.user.marker_version)" }
}

# This runner starts without a registration. Cleanup must stay read-only for srt.
$store = "$env:LOCALAPPDATA\theora-sandbox"
Assert-Path $store $false
& (Join-Path $PWD '.theora\setup\theora-setup.exe') remove
if ($LASTEXITCODE) { throw 'Cleanup on an unregistered machine failed' }
Assert-Path $store $false
Invoke-Wizard $setup '/LANG=en' install
Assert-Installed $true
# An interrupted session may leave the endpoint empty. The desktop must start without a reinstall.
$quitFile = "$root\data\desktop.quit"
[IO.File]::WriteAllText($quitFile, '')
$log = "$env:RUNNER_TEMP\measure.log"
$proc = Start-Process -WindowStyle Hidden -FilePath $app -ArgumentList '--port 0 --measure 3' -Wait -PassThru -RedirectStandardError $log
$lines = Get-Content $log
$lines
if ($proc.ExitCode -or ($lines -match 'load \d+ ').Count -ne 3 -or !($lines -match 'complete')) { throw 'Desktop measurement failed' }
# Wails writes this line in a development build, after it asks Git for its version. Windows opens a terminal for that Git.
if ($lines -match 'Build Info:') { throw 'The app is a development build' }
Assert-Path $quitFile $false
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
function Wait-Server($Process) {
    $idle = [Diagnostics.Stopwatch]::StartNew()
    while (!(Get-NetTCPConnection -State Listen -LocalAddress 127.0.0.1 -OwningProcess $Process.Id -ErrorAction SilentlyContinue)) {
        if ($Process.HasExited -or $idle.Elapsed.TotalSeconds -gt 60) { throw 'No desktop server' }
        Start-Sleep -Milliseconds 200
    }
}
$live = Start-Process -WindowStyle Hidden -FilePath $app -ArgumentList '--port 0' -PassThru
Wait-Server $live
# A copy of an older release that does something else is replaced.
Copy-Item "$env:SystemRoot\System32\where.exe" "$admin\theora-admin.exe" -Force
# The app keeps the language of the first setup, whatever this one speaks.
Invoke-Wizard $setup '/LANG=ko' reinstall -Text '설치 위치', '먼저 앱과 서버를 끝내고', 'Waiting for the app and server to answer the quit request'
if (!$live.HasExited) { throw 'Reinstall did not stop the running app' }
Assert-Installed $true
if ((Get-FileHash "$root\config\console-token").Hash -ne $token) { throw 'Reinstall replaced settings' }

# The setup as the app starts it for an update. It ends the app and opens it again, also when it could not install.
function Stop-Update($Log, $Why) {
    Get-Content "$env:RUNNER_TEMP\$Log.log" -Tail 80 -ErrorAction SilentlyContinue | Out-Host
    throw $Why
}
function Wait-Gone($Path) {
    $idle = [Diagnostics.Stopwatch]::StartNew()
    while (Test-Path -LiteralPath $Path) {
        if ($idle.Elapsed.TotalSeconds -gt 90) { throw "The app kept $Path" }
        Start-Sleep -Milliseconds 200
    }
}
Add-Type -Namespace Theora -Name Policy -MemberDefinition '[DllImport("kernel32.dll", SetLastError=true)] public static extern bool GetProcessMitigationPolicy(IntPtr process, int policy, out uint flags, IntPtr size);'
# Links made without administrator rights stop a process with this policy, and all that it starts.
function Assert-FollowsLinks($Process) {
    [uint32]$flags = 0
    $redirectionTrust = 16
    if (![Theora.Policy]::GetProcessMitigationPolicy($Process.Handle, $redirectionTrust, [ref]$flags, [IntPtr]4)) { throw 'Cannot read the link policy' }
    if ($flags -band 1) { throw 'The opened app cannot follow folder links' }
}
function Invoke-Update($Old, $Log) {
    $updates = (New-Item -Type Directory -Force "$root\setup\update").FullName
    Copy-Item $setup "$updates\Theora-update-x64.exe"
    # Waiting for the process alone: the opened app is a child of the setup and stays.
    $proc = Start-Process -FilePath "$updates\Theora-update-x64.exe" -PassThru -ArgumentList (
        "/VERYSILENT /SUPPRESSMSGBOXES /NORESTART /UPDATE=1 /PROFILE=0 /LANG=en /LOG=""$env:RUNNER_TEMP\$Log.log""")
    $null = $proc.Handle
    $proc.WaitForExit()
    if (!$Old.HasExited) { Stop-Update $Log "The update did not end the app: $($proc.ExitCode)" }
    $opened = Get-Process theora-app | Where-Object { $_.Path -eq $app -and $_.Id -ne $Old.Id } | Sort-Object StartTime | Select-Object -First 1
    if (!$opened) { Stop-Update $Log 'The update did not open the app again' }
    Assert-FollowsLinks $opened
    Wait-Server $opened
    Wait-Gone $updates
    return $opened, $proc.ExitCode
}
# The app removes what a past update left when it starts. Only after that does it download the next setup.
New-Item -Force "$root\setup\update\past.exe" | Out-Null
$live = Start-Process -WindowStyle Hidden -FilePath $app -ArgumentList '--port 0' -PassThru
Wait-Server $live
Wait-Gone "$root\setup\update"
# Other bytes that do the same, as when a release only changes a translation, need no administrator.
[IO.File]::AppendAllText("$admin\theora-admin.exe", 'x')
$same = (Get-FileHash "$admin\theora-admin.exe").Hash
$live, $code = Invoke-Update $live update
if ($code) { Stop-Update update "Update failed: $code" }
if ((Get-FileHash "$admin\theora-admin.exe").Hash -ne $same) { throw 'The update replaced an administrator copy that does the same' }
Copy-Item "$root\setup\theora-setup.exe" "$admin\theora-admin.exe" -Force
Assert-Installed $true
# An update asked for from a phone has nobody to approve it. It leaves the app as it runs and changes nothing.
Copy-Item "$env:SystemRoot\System32\where.exe" "$admin\theora-admin.exe" -Force
$updates = (New-Item -Type Directory -Force "$root\setup\update").FullName
Copy-Item $setup "$updates\Theora-update-x64.exe"
$binary = (Get-FileHash "$root\bin\theora-worker.exe").Hash
$proc = Start-Process -FilePath "$updates\Theora-update-x64.exe" -PassThru -ArgumentList (
    "/VERYSILENT /SUPPRESSMSGBOXES /NORESTART /UPDATE=1 /APPROVE=0 /PROFILE=0 /LANG=en /LOG=""$env:RUNNER_TEMP\update-away.log""")
$null = $proc.Handle
$proc.WaitForExit()
if ($live.HasExited) { Stop-Update update-away 'An update that needs approval ended the app with nobody at the PC' }
if (!$proc.ExitCode -or (Get-FileHash "$root\bin\theora-worker.exe").Hash -ne $binary -or
    (Get-Content "$updates\failure.txt" -Raw) -notmatch 'needs administrator approval') {
    Stop-Update update-away "The update did not tell that it needs approval: $($proc.ExitCode)"
}
Copy-Item "$root\setup\theora-setup.exe" "$admin\theora-admin.exe" -Force
$busy = [IO.File]::Open("$root\bin\theora-worker.exe",'Open','Read','Read')
try { $live, $code = Invoke-Update $live update-refused } finally { $busy.Dispose() }
if (!$code -or !(Select-String -Quiet -SimpleMatch -LiteralPath "$env:RUNNER_TEMP\update-refused.log" -Pattern 'The update did not go through.')) {
    Stop-Update update-refused "The update did not tell why it failed: $code"
}
$peer = New-Item -Type Directory "$env:ProgramFiles\Theora-S-1-5-21-11025-11026-11027-11028"
$sharedSid = (Get-SandboxStatus).user.marker_user_sid
try {
    if ((& "$root\setup\theora-setup.exe" remove-plan) -eq 'remove') { throw 'Removal offered while a peer is installed' }
    Invoke-Wizard (Get-Item "$root\setup\unins*.exe").FullName '' keep
    $state = Get-SandboxStatus
    if ($state.user.marker_user_sid -ne $sharedSid -or $state.user.profile_grant.state -ne 'none') {
        throw 'Shared registration or grant removal mismatch'
    }
} finally { Remove-Item -LiteralPath $peer.FullName }
Assert-Path $admin $false
# Even with no executable left, setup must clear stale state from the retained data.
[IO.File]::WriteAllText($quitFile, '')
Invoke-Wizard $setup '/PROFILE=0 /LANG=ja' restore -Text 'インストール先'
Assert-Path $quitFile $false
New-Item -Force "$root\setup\update\called-off.exe" | Out-Null
Invoke-Wizard (Get-Item "$root\setup\unins*.exe").FullName '' silent
if ((Get-SandboxStatus).user.marker_user_sid -ne $sharedSid) { throw 'Silent uninstall removed registration' }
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
$originalPath = $env:Path
$old = New-Item -Type Directory "$env:RUNNER_TEMP\unsupported"
Copy-Item "$env:SystemRoot\System32\where.exe" "$old\git.exe"
try {
    # Hide the runner's Git and block the official install directory with a file.
    # Both downloads can fail without blocking npm or registration.
    $git = "$env:ProgramFiles\Git"
    $saved = "$git.runner"
    Assert-Path $saved $false
    $gitDirs = (Get-Command git.exe -All).Source | ForEach-Object { Split-Path $_ }
    $env:Path = (($originalPath -split ';') | Where-Object { $_.TrimEnd('\') -notin $gitDirs }) -join ';'
    Rename-Item -LiteralPath $git -NewName 'Git.runner'
    try {
        New-Item -Type File -Path $git | Out-Null
        # Only on this disposable runner, fail resolution of the Git release host.
        $hostsFile = "$env:SystemRoot\System32\drivers\etc\hosts"
        $original = [IO.File]::ReadAllBytes($hostsFile)
        try {
            [IO.File]::AppendAllText($hostsFile,"`r`n127.0.0.1 github.com`r`n::1 github.com`r`n")
            Clear-DnsClientCache
            Invoke-Wizard $setup '/PROFILE=0 /LANG=en' offline
        } finally {
            [IO.File]::WriteAllBytes($hostsFile,$original)
            Clear-DnsClientCache
        }
        $tools = Get-Content "$root\config\tools.json" -Raw | ConvertFrom-Json
        Assert-Path $app
        Assert-Path $tools.srt
        if ($tools.git -or $tools.git_error -notmatch '/Git-.*-64-bit\.exe' -or $tools.git_error -notmatch 'MinGit-' -or
            !(Get-SandboxStatus).user.cred_present) { throw 'Failed to isolate Git error' }
        Invoke-Wizard $setup '/PROFILE=0 /LANG=en' fallback -Text 'Git installation failed', $git, 'Git features are ready to use.'
        Assert-Installed $false "$root\git\cmd\git.exe"
        Assert-Path "$admin\git-failure.txt" $false
        if (Select-String -Quiet -LiteralPath "$env:RUNNER_TEMP\fallback.log" -Pattern 'administrator step did not finish|Fix the problems below') {
            throw 'Setup treated a recovered Git failure as fatal'
        }
        Invoke-Wizard $setup '/PROFILE=0 /LANG=en' reuse
        if (Select-String -Quiet -LiteralPath "$env:RUNNER_TEMP\reuse.log" -SimpleMatch -Pattern 'Downloads and verifies Git') {
            throw 'Setup tried to install shared Git again instead of reusing MinGit'
        }
    } finally {
        if (Test-Path -LiteralPath $git -PathType Leaf) { Remove-Item -LiteralPath $git }
        Rename-Item -LiteralPath $saved -NewName 'Git'
    }
    $env:Path = "$old;$originalPath"
    Invoke-Wizard $setup '/PROFILE=0' restricted
    Assert-Installed $false "$root\git\cmd\git.exe"
    # Re-create the account through the same protected command the app uses.
    & "$admin\srt-win.exe" uninstall
    if ($LASTEXITCODE) { throw 'Cannot prepare a missing account' }
    & "$admin\theora-admin.exe" admin register
    if ($LASTEXITCODE -or (Get-SandboxStatus).user.marker_user_sid -eq $sharedSid) { throw 'Account was not re-created' }
    Assert-Installed $false "$root\git\cmd\git.exe"
    # Keep the host fixture's npm command outside the ungranted real profile.
    Copy-Item -LiteralPath "$root\npm" -Destination ".theora\ci-npm" -Recurse
    $env:Path = "$root\git\cmd;$PWD\.theora\ci-npm;$originalPath"
    go test -count=1 -timeout=0 -run '^TestSRTDesktopTools$' ./cmd/theora
    if ($LASTEXITCODE) { throw 'Private Git failed inside conversation shell' }
} finally {
    $env:Path = $originalPath
}
$uninstall = (Get-Item "$root\setup\unins*.exe").FullName
$future = New-Item -Type Directory "$root\future-data"
$lock = [IO.File]::Open("$future\locked",'Create','ReadWrite','None')
try {
    Invoke-Wizard $uninstall '/DELETEDATA=1' partial -ExpectFailure
    foreach ($p in $record,$uninstall,"$root\setup\theora-setup.exe") { Assert-Path $p }
    foreach ($p in $app,$secrets,"$root\git","$root\npm") { Assert-Path $p $false }
} finally { $lock.Dispose() }
Invoke-Wizard $uninstall '/DELETEDATA=1' delete
if (!(Get-SandboxStatus).user.cred_present) { throw 'Silent data removal removed registration' }
foreach ($path in $secrets,$shortcut,$admin,$future,"$root\bin","$root\setup","$root\config","$root\data","$root\npm","$root\licenses") {
    Assert-Path $path $false
}

# Exercise the very command issued after a positive answer, without a UAC dialog.
Invoke-Wizard $setup '/PROFILE=0 /LANG=zh' final-owner -Text '安装位置'
if ((Get-Content "$root\config\console.json" -Raw | ConvertFrom-Json).language -cne 'zh') {
    throw 'Wrong initial app language'
}
$cleanup = "$root\setup\theora-setup.exe"
if ((& $cleanup remove-plan) -ne 'remove') { throw 'Last owner cannot remove registration' }
if (!([Security.Principal.WindowsPrincipal]::new([Security.Principal.WindowsIdentity]::GetCurrent())).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
    throw 'This test requires an already elevated hosted runner'
}
& $cleanup remove registration data
if ($LASTEXITCODE) { throw 'Confirmed removal failed' }
Assert-Unregistered
Invoke-Wizard (Get-Item "$root\setup\unins*.exe").FullName '/DELETEDATA=1' finish

# A registration provided by another program must survive removal.
$fixture = New-Item -Type Directory "$env:ProgramFiles\TheoraFixture-$([guid]::NewGuid())"
$external = Join-Path $fixture.FullName 'srt-win.exe'
Copy-Item -LiteralPath $probe -Destination $external
if ((Get-FileHash $external).Hash -ne $srtHash) { throw 'Unexpected external sandbox helper' }
& $external install --allow-loopback
if ($LASTEXITCODE) { throw 'Cannot prepare existing registration' }
try {
    $sid = (Get-SandboxStatus).user.marker_user_sid
    Invoke-Wizard $setup '/PROFILE=0' existing
    if (!$sid -or (Get-ItemProperty $machine).TheoraDesktopSid) { throw 'Claimed existing registration' }
    # Grant after setup: uninstall still owns the current user's cleanup.
    $project = New-Item -Type Directory "$PWD\.theora\keep-project"
    @{read=@();write=@($project.FullName)} | ConvertTo-Json -Compress |
        & $external acl grant --persistent --holder-pid $PID --sandbox-user-sid $sid
    if ($LASTEXITCODE) { throw 'Cannot prepare persistent access' }
    try {
        Invoke-Wizard (Get-Item "$root\setup\unins*.exe").FullName '/DELETEDATA=1' held -ExpectFailure
        if (!(Select-String -Quiet -LiteralPath "$env:RUNNER_TEMP\held.log" -Pattern 'exit status 22')) {
            throw 'Expected a live holder refusal'
        }
    } finally {
        & $external acl revoke --holder-pid $PID --sandbox-user-sid $sid
    }
    if ($LASTEXITCODE -or !(Get-SandboxStatus).user.persistent_grants.roots.Count) { throw 'Missing retained grant' }
    Invoke-Wizard (Get-Item "$root\setup\unins*.exe").FullName '/DELETEDATA=1' preserve
    $state = Get-SandboxStatus
    if ($state.user.marker_user_sid -ne $sid -or $state.user.persistent_grants.roots.Count) { throw 'External registration or retained grant mismatch' }
    Remove-Item -LiteralPath $project.FullName
} finally {
    & $external uninstall
    if ($LASTEXITCODE) { throw 'Fixture removal failed' }
    Remove-Item -LiteralPath $external
    Remove-Item -LiteralPath $fixture.FullName
}
Assert-Unregistered
