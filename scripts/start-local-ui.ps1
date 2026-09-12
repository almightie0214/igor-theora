# Requires PowerShell 7 on Windows. Only non-secret host metadata is written.
param(
    [Parameter(Mandatory)][string]$Binary,
    [Parameter(Mandatory)][string]$DataDirectory,
    [Parameter(Mandatory)][string]$APIConfig,
    [Parameter(Mandatory)][ValidateRange(1,2147483647)][int]$Capacity,
    [Parameter(Mandatory)][string]$StateFile
)
$ErrorActionPreference = 'Stop'
$Binary = (Resolve-Path -LiteralPath $Binary).ProviderPath
$APIConfig = (Resolve-Path -LiteralPath $APIConfig).ProviderPath
$DataDirectory = (Resolve-Path -LiteralPath $DataDirectory).ProviderPath
$StateFile = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($StateFile)
if (-not (Test-Path -LiteralPath $DataDirectory -PathType Container)) { throw 'Data directory required.' }

function Wait-PrivateDelivery([Threading.Tasks.Task]$Task, [Diagnostics.Process]$Server, [DateTime]$Deadline) {
    while (-not $Task.IsCompleted) {
        if ($Server.HasExited -or [DateTime]::UtcNow -ge $Deadline) { return $false }
        [Threading.Thread]::Sleep(25)
    }
    $Task.GetAwaiter().GetResult() | Out-Null
    return $true
}
$sessionPipe = [IO.Pipes.AnonymousPipeServerStream]::new([IO.Pipes.PipeDirection]::In, [IO.HandleInheritability]::Inheritable)
$lifetimePipe = [IO.Pipes.AnonymousPipeServerStream]::new([IO.Pipes.PipeDirection]::Out, [IO.HandleInheritability]::Inheritable)
$child = $null
$accessPipe = $null
$sessionReader = $null
try {
    $start = [Diagnostics.ProcessStartInfo]::new($Binary)
    $start.WorkingDirectory = Split-Path -Parent $Binary
    $start.UseShellExecute = $false
    $start.CreateNoWindow = $true
    $start.RedirectStandardOutput = $true
    $start.RedirectStandardError = $true
    foreach ($argument in @('--data-dir', $DataDirectory, '--api-config', $APIConfig, '--capacity', "$Capacity",
        '--session-channel', $sessionPipe.GetClientHandleAsString(), '--shutdown-channel', $lifetimePipe.GetClientHandleAsString())) {
        $start.ArgumentList.Add($argument)
    }
    $child = [Diagnostics.Process]::Start($start)
    $sessionPipe.DisposeLocalCopyOfClientHandle()
    $lifetimePipe.DisposeLocalCopyOfClientHandle()
    $sessionReader = [IO.StreamReader]::new($sessionPipe)
    $delivery = $sessionReader.ReadLineAsync()
    if (-not $delivery.Wait(30000) -or $child.HasExited) {
        if ($child.HasExited) { Write-Error $child.StandardError.ReadToEnd() }
        throw 'Local API did not start; check configuration and data lease.'
    }
    $session = $delivery.Result | ConvertFrom-Json
    if (-not $session.Bearer -or -not $session.Origin.StartsWith('http://127.0.0.1:')) { throw 'Invalid private session delivery.' }
    $pipeName = 'theora-ui-' + [guid]::NewGuid().ToString('N')
    $options = [IO.Pipes.PipeOptions]::Asynchronous -bor [IO.Pipes.PipeOptions]::CurrentUserOnly
    $accessPipe = [IO.Pipes.NamedPipeServerStream]::new($pipeName, [IO.Pipes.PipeDirection]::InOut, 1,
        [IO.Pipes.PipeTransmissionMode]::Byte, $options)
    # This is an OS-user-only handoff, never an HTTP bootstrap endpoint.
    $executionMode = if ((Get-Content -LiteralPath $APIConfig -Raw | ConvertFrom-Json).Development) { 'project-execution' } else { 'owner-api-no-dispatch' }
    @{ Origin = $session.Origin; Project = $session.Project; PipeName = $pipeName;
       HostPID = $PID; ServerPID = $child.Id; Mode = $executionMode } |
        ConvertTo-Json | Set-Content -LiteralPath $StateFile -Encoding utf8
    Write-Output "Theora UI: $($session.Origin)"
    while (-not $child.HasExited) {
        $accept = $accessPipe.WaitForConnectionAsync()
        while (-not $accept.Wait(500)) { if ($child.HasExited) { throw 'Local API exited.' } }
        $deliveryCancellation = [Threading.CancellationTokenSource]::new(5000)
        $payload = [Text.Encoding]::UTF8.GetBytes(($session | ConvertTo-Json -Compress) + "`n")
        try {
            $deadline = [DateTime]::UtcNow.AddSeconds(5)
            $write = $accessPipe.WriteAsync($payload, 0, $payload.Length, $deliveryCancellation.Token)
            if (-not (Wait-PrivateDelivery $write $child $deadline)) { throw [IO.IOException]::new('Private delivery timeout.') }
            $flush = $accessPipe.FlushAsync($deliveryCancellation.Token)
            if (-not (Wait-PrivateDelivery $flush $child $deadline)) { throw [IO.IOException]::new('Private delivery timeout.') }
            $ack = [byte[]]::new(1)
            $read = $accessPipe.ReadAsync($ack, 0, 1, $deliveryCancellation.Token)
            if (-not (Wait-PrivateDelivery $read $child $deadline)) { throw [IO.IOException]::new('Private acknowledgement timeout.') }
            if ($read.Result -ne 1 -or $ack[0] -ne 6) { throw [IO.IOException]::new('Private acknowledgement required.') }
        } catch [IO.IOException] {
            # A disconnected local reader does not stop the owner runtime.
        } catch [OperationCanceledException] {
            # A connected peer also has a bounded delivery/ACK deadline.
        } finally {
            $deliveryCancellation.Cancel()
            try { $accessPipe.Disconnect() } catch [IO.IOException] { }
            $deliveryCancellation.Dispose()
            [Array]::Clear($payload, 0, $payload.Length)
        }
    }
} finally {
    if ($accessPipe) { $accessPipe.Dispose() }
    $lifetimePipe.Dispose()
    if ($sessionReader) { $sessionReader.Dispose() }
    $sessionPipe.Dispose()
    if ($child -and -not $child.HasExited -and -not $child.WaitForExit(10000)) { $child.Kill() }
    $session = $null
}
