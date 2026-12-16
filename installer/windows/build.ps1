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
$node = '97cde0e6f2bfc44422cdb37ea507ca06f257b8bd70852ee532d44684e46561fc'
$git = 'e9a9cad9be796c049d2bf709aadb728d85615011675b8e0c67548bda66f30d28'
Get-Payload node.zip 'https://nodejs.org/dist/v24.24.0/node-v24.24.0-win-x64.zip' $node
Get-Payload git.zip 'https://github.com/git-for-windows/git/releases/download/v2.56.1.windows.2/MinGit-2.56.1.2-64-bit.zip' $git
Get-Payload webview.exe 'https://msedge.sf.dl.delivery.mp.microsoft.com/filestreamingservice/files/43207df9-e138-4c66-b6d4-73b5f82d6702/MicrosoftEdgeWebView2RuntimeInstallerX64.exe' '00e9d4b9a1fc262393234092f4aa5ec565479caed2801d2df01634a7429674eb'
Get-Payload webview-license.json 'https://developer.microsoft.com/microsoft-edge/api/eula/webview2?locale=ko-kr' '93562a6bbfdf76370d388ebd8ed3772e9f538f8d0079bfaa6675436bfe88dac5'
Get-Payload srt.tgz "https://github.com/almightie0214/sandbox-runtime/releases/download/v$srt/almightie0214-sandbox-runtime-$srt.tgz" '5f2f2f355cc017a93bd550626f65ea02643d2dd66f177777da709d5aeac4dbc2'
Get-Payload git-source.tar.gz 'https://codeload.github.com/git-for-windows/git/tar.gz/refs/tags/v2.56.1.windows.2' '853eb9e041031c896d72939c1c5ebac5afb90d2a935214a9f19c962d13c1cbd6'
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
$terms = (Get-Content -Encoding UTF8 -Raw "$out\webview-license.json" | ConvertFrom-Json).evergreenHtml
$plain = [Net.WebUtility]::HtmlDecode(($terms -replace '<[^>]*>', ''))
[IO.File]::WriteAllText("$licenses\WebView2.txt", ($plain -replace '(?m)^[ \t]+','' -replace '\r?\n',"`r`n"), [Text.UTF8Encoding]::new($true))
Invoke-BuildStep $tar @('-xf',"$out\node.zip",'-C',$licenses,'node-v24.24.0-win-x64/LICENSE')
Invoke-BuildStep $tar @('-xf',"$out\git.zip",'-C',$licenses,'LICENSE.txt','ucrt64/share/licenses','usr/share/licenses','etc/package-versions.txt')
Copy-Item "$pkg\LICENSE" "$licenses\srt-LICENSE.txt"
Get-ChildItem "$pkg\node_modules" -File -Recurse -Filter 'LICENSE*' | ForEach-Object {
    Copy-Item -LiteralPath $_.FullName -Destination "$licenses\$($_.Directory.Name)-$($_.Name)"
}
$bundle = (Get-FileHash "$out\offline.tgz").Hash
$helper = (Get-FileHash "$out\srt-win.exe").Hash
$flags = "-s -w -X main.nodeHash=$node -X main.gitHash=$git -X main.bundleHash=$bundle -X main.helperHash=$helper -X main.version=$srt"
Invoke-BuildStep go @('build','-ldflags',$flags,'-o',"$out\theora-setup.exe",'./installer/windows')
Invoke-BuildStep go @('build','-ldflags','-s -w -H=windowsgui','-o',"$out\theora-app.exe",'./cmd/theora-app')
Invoke-BuildStep go @('build','-ldflags','-s -w','-o',"$out\theora-worker.exe",'./cmd/theora-worker')
Invoke-BuildStep "$stage\tools\ISCC.exe" @('/Q',"/DVersion=$Version","/DPayload=$out","$PSScriptRoot\theora.iss")
Get-FileHash "$out\Theora-$Version-x64.exe"
