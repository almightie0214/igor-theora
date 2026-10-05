# Windows PowerShell 5.1 launcher for the supervised local Theora runtime.
param(
    [string]$ProjectRoot = '',
    [string]$Project = '',
    [ValidateRange(1, 65535)][int]$Port = 4173
)
$ErrorActionPreference = 'Stop'

if (-not (Get-Command go -ErrorAction SilentlyContinue)) { throw 'Go must be installed and available on PATH.' }
if (-not (Get-Command git -ErrorAction SilentlyContinue)) { throw 'Git must be installed and available on PATH.' }

$theoraRoot = (Resolve-Path -LiteralPath (Split-Path -Parent $PSScriptRoot)).ProviderPath
$stateRoot = Join-Path $theoraRoot '.theora'
$configPath = Join-Path $stateRoot 'config\api-config.json'
$runtimeRoot = Join-Path $stateRoot 'runtime'

Push-Location $theoraRoot
try {
    if ((Test-Path -LiteralPath $configPath -PathType Leaf) -and ($ProjectRoot -or $Project)) {
        throw 'ProjectRoot and Project are setup-only; existing configuration is authoritative.'
    }

    if (-not (Test-Path -LiteralPath $configPath -PathType Leaf)) {
        $setup = @('run', './cmd/theora-setup', '--theora-root', $theoraRoot)
        if ($ProjectRoot) { $setup += @('--project-root', $ProjectRoot) }
        if ($Project) { $setup += @('--project', $Project) }
        & go @setup
        if ($LASTEXITCODE -ne 0) { throw 'Theora setup failed.' }
    }

    New-Item -ItemType Directory -Force -Path $runtimeRoot | Out-Null
    $maestro = Join-Path $runtimeRoot 'IgorTheoraMaestro.exe'
    $bridge = Join-Path $runtimeRoot 'IgorTheora.exe'
    & go build -o $maestro ./cmd/maestro
    if ($LASTEXITCODE -ne 0) { throw 'IgorTheoraMaestro build failed.' }
    & go build -o $bridge ./cmd/bridge
    if ($LASTEXITCODE -ne 0) { throw 'IgorTheora build failed.' }

    Write-Host "Open http://127.0.0.1:$Port/ in a browser."
    Write-Host 'Keep this window open. Press Ctrl+C to stop the server.'
    & $maestro --source-root $theoraRoot --bridge-bin $bridge --data-dir (Join-Path $stateRoot 'data') --api-config $configPath --port $Port --local-no-auth
    if ($LASTEXITCODE -ne 0) { throw 'Theora stopped with an error.' }
} finally {
    Pop-Location
}
