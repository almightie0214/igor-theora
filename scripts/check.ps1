$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
Set-Location (Join-Path $PSScriptRoot '..')

$evidence = Join-Path (Get-Location).Path ('.theora/scratch/check.' + [guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $evidence -Force | Out-Null
Write-Output "Check evidence: $evidence"

try {
    # Traverse explicitly so reserved local worktrees are never formatted.
    $directories = [Collections.Generic.Stack[string]]::new()
    $directories.Push((Get-Location).Path)
    $formatOutput = @()
    while ($directories.Count -gt 0) {
        $directory = $directories.Pop()
        foreach ($entry in Get-ChildItem -LiteralPath $directory -Force) {
            if ($entry.PSIsContainer) {
                if ($entry.Name -eq '.git') { continue }
                if ($directory -eq (Get-Location).Path -and $entry.Name -in @('.theora', '.relay')) { continue }
                if ($entry.Attributes -band [IO.FileAttributes]::ReparsePoint) { continue }
                $directories.Push($entry.FullName)
            } elseif ($entry.Extension -eq '.go') {
                $formatOutput += & gofmt -l $entry.FullName
                if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
            }
        }
    }
    $formatOutput | Set-Content -Encoding utf8 (Join-Path $evidence 'gofmt.txt')
    if ($formatOutput.Count -gt 0) {
        $formatOutput | Write-Output
        exit 1
    }
    & go build ./...
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
    & go vet ./...
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
    & go test ./... -count=1 | Tee-Object -FilePath (Join-Path $evidence 'tests.txt')
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
    $binary = Join-Path $evidence 'structurecheck.exe'
    & go build -o $binary ./cmd/structurecheck
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
    $process = Start-Process -FilePath $binary -ArgumentList @('-root', '.') -WindowStyle Hidden -Wait -PassThru `
        -RedirectStandardOutput (Join-Path $evidence 'structurecheck.json') `
        -RedirectStandardError (Join-Path $evidence 'structurecheck.stderr')
    Get-Content (Join-Path $evidence 'structurecheck.stderr') | ForEach-Object { [Console]::Error.WriteLine($_) }
    Write-Output "structurecheck: exit $($process.ExitCode)"
    if ($process.ExitCode -ne 0) { exit $process.ExitCode }
    & go test ./core/policy/ -count=1 -v | Tee-Object -FilePath (Join-Path $evidence 'policy.txt')
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
    $lineCount = Select-String -Path (Join-Path $evidence 'policy.txt') -Pattern 'core/\*\* logical lines: [0-9]+'
    if (-not $lineCount) { throw 'Policy test did not report logical lines' }
    $lineCount.Matches.Value | Write-Output
    exit 0
} catch {
    [Console]::Error.WriteLine($_)
    exit 1
}
