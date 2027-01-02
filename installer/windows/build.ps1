param([Parameter(Mandatory)][string]$Version)
$ErrorActionPreference = 'Stop'
if ($Version -cnotmatch '^(0|[1-9]\d{0,4})\.(0|[1-9]\d{0,4})\.(0|[1-9]\d{0,4})$' -or
    ($Version.Split('.') | Where-Object { [int]$_ -gt 65535 })) { throw "Invalid version: $Version" }
Set-Location "$PSScriptRoot\..\.."
$out = Join-Path $PWD '.theora\setup'
New-Item -Type Directory -Force $out | Out-Null
$env:CGO_ENABLED = '0'
function Invoke-BuildStep($Program, [string[]]$Arguments) {
    & $Program @Arguments
    if ($LASTEXITCODE) { throw "$Program failed: $LASTEXITCODE" }
}
function Get-Payload($Name, $Url, $Hash) {
    $path = Join-Path $out $Name
    if (!(Test-Path -LiteralPath $path)) {
        Invoke-BuildStep curl.exe @('-fsSL','--retry','3','-o',"$path.part",$Url)
        Move-Item -LiteralPath "$path.part" -Destination $path
    }
    if ((Get-FileHash -LiteralPath $path).Hash -ne $Hash) { throw "SHA-256 mismatch: $path" }
    Write-Host $Name (Get-Item $path).Length $Hash
}

$srt = (Get-Content -Raw core/sandbox/srt-version.txt).Trim()
Get-Payload srt.tgz "https://github.com/almightie0214/sandbox-runtime/releases/download/v$srt/almightie0214-sandbox-runtime-$srt.tgz" 'af1c5e4c420ead4063fc0029c8bb6a08a3d5ca30ccdc25a6ee045fda5ed4c482'
Get-Payload inno.zip 'https://api.nuget.org/v3-flatcontainer/tools.innosetup/6.7.3/tools.innosetup.6.7.3.nupkg' 'f780898e402ff80612cc8d9fcb8c6e02932bd1cb4c900ffdaa31f9341cfb49f4'

$tar = "$env:SystemRoot\System32\tar.exe"
$stage = Join-Path $out 'stage'
if (Test-Path $stage) {
    if ((Resolve-Path -LiteralPath $stage).Path -ne "$PWD\.theora\setup\stage") { throw "Unexpected stage: $stage" }
    Remove-Item -LiteralPath $stage -Recurse -Force
}
New-Item -Type Directory $stage | Out-Null
Invoke-BuildStep $tar @('-xf',"$out\inno.zip",'-C',$stage)
Invoke-BuildStep $tar @('-xf',"$out\srt.tgz",'-C',$stage)
$pkg = "$stage\package"
Copy-Item "$PSScriptRoot\srt-lock.json" "$pkg\package-lock.json"
Push-Location $pkg
try {
    Invoke-BuildStep node.exe @("$PSScriptRoot\bundle.cjs",$srt)
    Invoke-BuildStep npm.cmd @('ci','--omit=dev','--ignore-scripts','--no-audit','--no-fund')
    Invoke-BuildStep npm.cmd @('pack','--ignore-scripts','--offline','--silent')
    Copy-Item "almightie0214-sandbox-runtime-$srt.tgz" "$out\offline.tgz" -Force
    Copy-Item 'vendor\srt-win\x64\srt-win.exe' "$out\srt-win.exe" -Force
} finally { Pop-Location }

$licenses = "$stage\licenses"
New-Item -Type Directory $licenses | Out-Null
Copy-Item LICENSE "$licenses\Theora.txt"
Invoke-BuildStep node.exe @('installer/build-asr.mjs',$out,$licenses)
Copy-Item "$(go env GOROOT)\LICENSE" "$licenses\Go.txt"
# Without production, Wails asks Git for its own version at every start, and Windows opens a terminal for it.
# devtools keeps the developer tools of the pages in the app.
$tags = 'production,devtools'
$modules = go list -tags $tags -deps -f '{{with .Module}}{{if not .Main}}{{.Dir}}{{end}}{{end}}' ./cmd/theora-app ./cmd/theora-worker ./installer/windows
if ($LASTEXITCODE) { throw 'go list failed' }
$cache = go env GOMODCACHE
foreach ($module in ($modules | Where-Object { $_ } | Sort-Object -Unique)) {
    $label = $module.Substring($cache.Length + 1) -replace '[\\/]', '-'
    Get-ChildItem -LiteralPath $module -File | Where-Object { $_.Name -match '^(LICENSE|NOTICE|COPYING)' } | ForEach-Object {
        Copy-Item -LiteralPath $_.FullName -Destination "$licenses\$label-$($_.Name)"
    }
}
$web = node.exe -p "Object.entries(require('./web/package-lock.json').packages).filter(([p,v])=>p&&!v.dev).map(([p])=>p).join('\n')"
if ($LASTEXITCODE) { throw 'web dependency list failed' }
foreach ($module in $web) {
    $label = $module -replace 'node_modules/','' -replace '/', '-'
    Get-ChildItem -LiteralPath "web\$module" -File | Where-Object { $_.Name -match '^(LICENSE|NOTICE|COPYING)' } | ForEach-Object {
        Copy-Item -LiteralPath $_.FullName -Destination "$licenses\$label-$($_.Name)"
    }
}
Copy-Item "$pkg\LICENSE" "$licenses\srt-LICENSE.txt"
Get-ChildItem "$pkg\node_modules" -File -Recurse -Filter 'LICENSE*' | ForEach-Object {
    Copy-Item -LiteralPath $_.FullName -Destination "$licenses\$($_.Directory.Name)-$($_.Name)"
}
$flags = "-s -w -X main.version=$srt"
# Setup asks for administrator approval again only when this changes: what the app has the administrator copy do later, and
# how the copy is put in place. Everything else in the copy runs only right after an approval has replaced it.
$code = go run installer/windows/admin_code.go
if ($LASTEXITCODE -or $code -notmatch '^[0-9A-F]{64}$') { throw 'Cannot tell what the administrator copy does' }
$problems = $null
$tokens = [Management.Automation.PSParser]::Tokenize([IO.File]::ReadAllText("$PSScriptRoot\bootstrap.ps1"), [ref]$problems)
if ($problems.Count) { throw $problems[0].Message }
$placing = ($tokens | Where-Object { $_.Type -notin 'Comment','NewLine' } | ForEach-Object { "$($_.Type) $($_.Content)" }) -join "`n"
$code += [BitConverter]::ToString([Security.Cryptography.SHA256]::Create().ComputeHash([Text.Encoding]::UTF8.GetBytes($placing))).Replace('-','')
Write-Host 'administrator code' $code
Invoke-BuildStep go @('build','-ldflags',"$flags -X main.adminCode=$code",'-o',"$out\theora-setup.exe",'./installer/windows')
Invoke-BuildStep go @('build','-tags',$tags,'-ldflags',"-s -w -H=windowsgui -X github.com/almightie0214/igor-theora/internal/theora.Version=$Version",'-o',"$out\theora-app.exe",'./cmd/theora-app')
Invoke-BuildStep go @('build','-ldflags','-s -w','-o',"$out\theora-worker.exe",'./cmd/theora-worker')
$helper = (Get-FileHash "$out\srt-win.exe").Hash
$admin = (Get-FileHash "$out\theora-setup.exe").Hash
$source = [IO.File]::ReadAllText("$PSScriptRoot\bootstrap.ps1").Replace('@SRT@',$helper).Replace('@ADMIN@',$admin)
$bootstrap = [Convert]::ToBase64String([Text.Encoding]::UTF8.GetBytes($source))
Invoke-BuildStep "$stage\tools\ISCC.exe" @('/Q',"/DBootstrap=$bootstrap","/DVersion=$Version","/DPayload=$out","$PSScriptRoot\theora.iss")
# The app of an older release reads this beside the setup in the newest release.
$setup = Get-FileHash "$out\Theora-$Version-x64.exe"
$oldest = (Get-Content -Raw "$PSScriptRoot\reads-from.txt").Trim()
[IO.File]::WriteAllText("$out\update.json", (@{version=$Version; reads_from=$oldest; sha256=$setup.Hash.ToLowerInvariant()} | ConvertTo-Json -Compress))
$setup
