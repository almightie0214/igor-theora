$ErrorActionPreference = 'Stop'
$env:PSModulePath = [IO.Path]::Combine($PSHOME,'Modules')
$path = $env:THEORA_WEBVIEW
$s = Microsoft.PowerShell.Security\Get-AuthenticodeSignature -LiteralPath $path
if ($s.Status -ne 'Valid' -or $s.SignatureType -ne 'Authenticode' -or
    $s.SignerCertificate.GetNameInfo('SimpleName',$false) -cne 'Microsoft Corporation') {
    throw "Invalid Microsoft signature: $($s.Status)"
}
$chain = [Security.Cryptography.X509Certificates.X509Chain]::new()
if (!$chain.Build($s.SignerCertificate)) { throw 'Untrusted certificate chain' }
$root = $chain.ChainElements[$chain.ChainElements.Count - 1].Certificate
$sha = [Security.Cryptography.SHA256]::Create()
# Microsoft Root Certificate Authority 2011. Review the pin on root rotation.
if ([BitConverter]::ToString($sha.ComputeHash($root.RawData)).Replace('-','') -ne
    '847DF6A78497943F27FC72EB93F9A637320A02B561D0A91B09E87A7807ED7C61') {
    throw "Unexpected root certificate: $($root.Subject)"
}
# The bootstrapper shares the version resource with Edge Update. Check the
# product selection tag, not the name the downloader assigned the file.
$info = [Diagnostics.FileVersionInfo]::GetVersionInfo($path)
$bytes = [IO.File]::ReadAllBytes($path)
$tags = [regex]::Matches([Text.Encoding]::Unicode.GetString($bytes),'MSEDGE_appguid=[^\x00]*?_EGDESM')
if ($info.OriginalFilename -ne 'MicrosoftEdgeUpdateSetup.exe' -or $tags.Count -ne 1 -or
    $tags[0].Value -notlike 'MSEDGE_appguid={F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}&appname=Microsoft%20Edge%20Webview2%20Runtime&*') {
    throw 'Not the Microsoft Edge WebView2 Runtime bootstrapper'
}
