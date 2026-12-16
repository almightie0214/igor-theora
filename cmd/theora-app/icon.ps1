$ErrorActionPreference = 'Stop'
$root = (Resolve-Path "$PSScriptRoot\..\..").Path
$tmp = New-Item -ItemType Directory -Force "$root\.theora\icon"
$frames = 16,20,24,30,32,36,40,48,64,256 | ForEach-Object {
    [PSCustomObject]@{ Size = $_ % 256; Data = [IO.File]::ReadAllBytes("$root\web\public\icon-$_.png") }
}
$icon = [IO.BinaryWriter]::new([IO.File]::Create("$tmp\theora.ico"))
try {
    $icon.Write([uint16]0)
    $icon.Write([uint16]1)
    $icon.Write([uint16]$frames.Count)
    $position = 6 + $frames.Count * 16
    foreach ($frame in $frames) {
        $icon.Write([byte]$frame.Size)
        $icon.Write([byte]$frame.Size)
        $icon.Write([uint16]0)
        $icon.Write([uint16]1)
        $icon.Write([uint16]32)
        $icon.Write([uint32]$frame.Data.Length)
        $icon.Write([uint32]$position)
        $position += $frame.Data.Length
    }
    foreach ($frame in $frames) { $icon.Write($frame.Data) }
} finally { $icon.Dispose() }
Push-Location $tmp
try {
    Set-Content -Encoding ascii theora.rc '3 ICON "theora.ico"'
    windres -F pe-x86-64 -O coff -i theora.rc -o "$PSScriptRoot\icon_windows_amd64.syso"
    if ($LASTEXITCODE) { throw "windres failed ($LASTEXITCODE)" }
} finally { Pop-Location }
