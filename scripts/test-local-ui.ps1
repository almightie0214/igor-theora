param([Parameter(Mandatory)][string]$Binary, [Parameter(Mandatory)][string]$Scratch)
$ErrorActionPreference = 'Stop'
$Binary = (Resolve-Path -LiteralPath $Binary).ProviderPath
$testRoot = Join-Path $Scratch ('launcher-test-' + [guid]::NewGuid().ToString('N'))
$intended = Join-Path $testRoot 'intended folder'
$competing = Join-Path $testRoot 'competing folder'
foreach ($directory in @($intended, $competing)) { New-Item -ItemType Directory -Force -Path (Join-Path $directory 'data') | Out-Null }
@{ Project='intended-project'; Principal='test'; AuthorityRevision='test' } | ConvertTo-Json | Set-Content (Join-Path $intended 'api.json') -Encoding utf8
@{ Project='wrong-project'; Principal='test'; AuthorityRevision='test' } | ConvertTo-Json | Set-Content (Join-Path $competing 'api.json') -Encoding utf8
$launcher = Join-Path $PSScriptRoot 'start-local-ui.ps1'
$wrapper = Join-Path $testRoot 'invoke.ps1'
$stateFile = Join-Path $testRoot 'state.json'
@'
param($Launcher,$Binary,$Intended,$Competing,$StateFile)
[Environment]::CurrentDirectory=$Competing
Set-Location -LiteralPath $Intended
& $Launcher -Binary $Binary -DataDirectory './data' -APIConfig './api.json' -Capacity 1 -StateFile $StateFile
'@ | Set-Content -LiteralPath $wrapper -Encoding utf8
$start = [Diagnostics.ProcessStartInfo]::new((Get-Process -Id $PID).Path)
$start.UseShellExecute=$false; $start.CreateNoWindow=$true
$start.RedirectStandardOutput=$true; $start.RedirectStandardError=$true
foreach ($argument in @('-NoProfile','-File',$wrapper,$launcher,$Binary,$intended,$competing,$stateFile)) { $start.ArgumentList.Add($argument) }
$hostProcess=[Diagnostics.Process]::Start($start)
$stall=$null; $healthy=$null; $reader=$null; $server=$null
try {
    $deadline=[DateTime]::UtcNow.AddSeconds(20)
    while (-not (Test-Path -LiteralPath $stateFile)) {
        if ($hostProcess.HasExited -or [DateTime]::UtcNow -ge $deadline) { throw 'Fixture host failed to start.' }
        Start-Sleep -Milliseconds 100
    }
    $state=Get-Content -Raw -LiteralPath $stateFile | ConvertFrom-Json
    if ($state.Project -ne 'intended-project') { throw 'Relative configuration resolved against the wrong directory.' }
    if (Test-Path -LiteralPath (Join-Path $competing 'data/bridge.sqlite3')) { throw 'Wrong data directory was opened.' }
    $server=Get-Process -Id $state.ServerPID
    Write-Output 'PASS: differing PowerShell/process directories use intended relative config/data paths.'

    $stall=[IO.Pipes.NamedPipeClientStream]::new('.', $state.PipeName, [IO.Pipes.PipeDirection]::InOut)
    $stall.Connect(3000)
    # The peer deliberately leaves the session bytes unread and never ACKs.
    Start-Sleep -Seconds 6
    $healthy=[IO.Pipes.NamedPipeClientStream]::new('.', $state.PipeName, [IO.Pipes.PipeDirection]::InOut, [IO.Pipes.PipeOptions]::Asynchronous)
    $healthy.Connect(3000)
    $reader=[IO.StreamReader]::new($healthy, [Text.UTF8Encoding]::new($false), $false, 1024, $true)
    $line=$reader.ReadLineAsync()
    if (-not $line.Wait(3000)) { throw 'A stalled peer blocked the next reader.' }
    $session=$line.Result | ConvertFrom-Json
    if ($session.Project -ne 'intended-project' -or -not $session.Bearer) { throw 'Private delivery failed.' }
    $healthy.WriteByte(6); $healthy.Flush()
    $session.Bearer=''; $session=$null; $line=$null
    $reader.Dispose(); $reader=$null; $healthy.Dispose(); $healthy=$null
    $stall.Dispose(); $stall=$null
    Write-Output 'PASS: a non-reading peer times out; a subsequent peer receives and acknowledges the session.'

    $stall=[IO.Pipes.NamedPipeClientStream]::new('.', $state.PipeName, [IO.Pipes.PipeDirection]::InOut)
    $stall.Connect(3000)
    $server.Kill(); $server.WaitForExit()
    if (-not $hostProcess.WaitForExit(4000)) { throw 'Host failed to notice server exit while a peer was stalled.' }
    Write-Output 'PASS: host notices child exit during stalled handoff and cleans up.'
} catch {
    if ($hostProcess.HasExited) { Write-Output $hostProcess.StandardError.ReadToEnd() }
    throw
} finally {
    if ($reader) { $reader.Dispose() }
    if ($healthy) { $healthy.Dispose() }
    if ($stall) { $stall.Dispose() }
    if (-not $hostProcess.HasExited) { $hostProcess.Kill(); $hostProcess.WaitForExit() }
    if ($server -and -not $server.HasExited -and -not $server.WaitForExit(10000)) { $server.Kill() }
}
