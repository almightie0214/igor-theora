param([Parameter(Mandatory)][string]$AppRoot,
      [Parameter(Mandatory)][int]$Port,
      [Parameter(Mandatory)][string]$Project)
$ErrorActionPreference = 'Stop'
$base = "http://127.0.0.1:$Port"
$session = [Microsoft.PowerShell.Commands.WebRequestSession]::new()
$token = (Get-Content -LiteralPath "$AppRoot\config\console-token" -Raw).Trim()
$session.Cookies.Add([Uri]$base,[Net.Cookie]::new('theora_console',$token,'/'))
$headers = @{ Origin = $base }
function Invoke-PanelRequest($Method, $Path, $Data) {
    $body = if ($Data) { $Data | ConvertTo-Json -Compress }
    Invoke-RestMethod -WebSession $session -Headers $headers -Uri "$base/api/conversations$Path" `
        -Method $Method -ContentType 'application/json' -Body $body
}
git init -q -b main $Project
if ($LASTEXITCODE) { throw 'Cannot initialize terminal project' }
$chat = Invoke-PanelRequest POST '' @{
    repo = $Project
    text = 'Panel'
    mode = 'full'
    model = @{ provider = 'codex'; model = 'panel'; effort = 'low' }
}
$path = "/$($chat.id)/terminals"
$run = (Invoke-PanelRequest GET $path).run
$tab = Invoke-PanelRequest POST $path @{ cols = 100; rows = 30 }
$socket = [Net.WebSockets.ClientWebSocket]::new()
$socket.Options.Cookies = $session.Cookies
$socket.Options.SetRequestHeader('Origin',$base)
$cancel = [Threading.CancellationTokenSource]::new()
try {
    $cancel.CancelAfter(30000)
    $url = "ws://127.0.0.1:$Port/api/conversations$path/$($tab.n)/ws?run=$run"
    [void]$socket.ConnectAsync([Uri]$url,$cancel.Token).GetAwaiter().GetResult()
    # The echoed input must never match the expected output.
    $inputBytes = [Text.Encoding]::UTF8.GetBytes("Write-Output ('theora-panel-' + (17*23))`r")
    [void]$socket.SendAsync([ArraySegment[byte]]::new($inputBytes),'Binary',$true,$cancel.Token).GetAwaiter().GetResult()
    $buffer = [byte[]]::new(8192)
    $text = ''
    while ($text -notmatch 'theora-panel-391') {
        $message = $socket.ReceiveAsync([ArraySegment[byte]]::new($buffer),$cancel.Token).GetAwaiter().GetResult()
        $text += [Text.Encoding]::UTF8.GetString($buffer,0,$message.Count)
        if ($message.MessageType -ne 'Binary') { throw "Terminal ended: $text" }
    }
    Write-Host 'Panel command returned theora-panel-391'
} finally {
    $socket.Dispose()
    $cancel.Dispose()
    Invoke-PanelRequest DELETE "$path/$($tab.n)" | Out-Null
}
