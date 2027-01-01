# Embedded in the installation wizard. The signed Windows PowerShell host
# receives this code directly, never via a script path in a user directory.
param([string]$Source, [string]$Sid, [string]$Actions)
$ErrorActionPreference = 'Stop'
$PSModuleAutoLoadingPreference = 'None'
$user = [Security.Principal.SecurityIdentifier]::new($Sid)
$hklm = [Microsoft.Win32.RegistryKey]::OpenBaseKey('LocalMachine','Registry64')
$root = $hklm.OpenSubKey('SOFTWARE\Microsoft\Windows\CurrentVersion').GetValue('ProgramFilesDir')
$dest = [IO.Path]::Combine($root, 'Theora-' + $user.Value)
[Environment]::CurrentDirectory = $root
$acl = [Security.AccessControl.DirectorySecurity]::new()
# Read/execute plus DELETE on the entries themselves, never add, write,
# change ACLs or replace. The parent is writable only by administrators.
$acl.SetSecurityDescriptorSddlForm("O:BAD:P(A;OICI;RC;;;OW)(A;OICI;FA;;;BA)(A;OICI;FA;;;SY)(A;OICI;0x1300a9;;;$user)")
$folder = [IO.Directory]::CreateDirectory($dest, $acl)
if ($folder.Attributes -band [IO.FileAttributes]::ReparsePoint) { throw $dest }
# NTFS may add the auto-inherited control flag without changing any ACE.
$actual = $folder.GetAccessControl()
$type = [Security.Principal.SecurityIdentifier]
$rules = $actual.GetAccessRules($true,$true,$type)
$expected = $acl.GetAccessRules($true,$true,$type)
if (!$actual.AreAccessRulesProtected -or
    !$actual.GetOwner($type).Equals($acl.GetOwner($type)) -or
    $rules.Count -ne $expected.Count) {
    throw "Unexpected permissions: $dest"
}
# Each expected SID occurs exactly once. Do not resolve commands or
# auto-import modules from the caller's PowerShell search path.
foreach ($want in $expected) {
    $found = $false
    foreach ($rule in $rules) {
        if ($rule.IdentityReference.Equals($want.IdentityReference) -and
            $rule.FileSystemRights -eq $want.FileSystemRights -and
            $rule.AccessControlType -eq $want.AccessControlType -and
            $rule.InheritanceFlags -eq $want.InheritanceFlags -and
            $rule.PropagationFlags -eq $want.PropagationFlags -and
            $rule.IsInherited -eq $want.IsInherited) {
            $found = $true
            break
        }
    }
    if (!$found) { throw "Unexpected permissions: $dest" }
}

$sha = [Security.Cryptography.SHA256]::Create()
foreach ($copy in @(@('srt-win.exe','srt-win.exe','@SRT@'),@('theora-setup.exe','theora-admin.exe','@ADMIN@'))) {
    $bytes = [IO.File]::ReadAllBytes([IO.Path]::Combine($Source,$copy[0]))
    if ([BitConverter]::ToString($sha.ComputeHash($bytes)).Replace('-','') -ne $copy[2]) { throw $copy[0] }
    $path = [IO.Path]::Combine($dest,$copy[1])
    [IO.File]::Delete($path)
    $file = [IO.File]::Open($path,'CreateNew','Write','None')
    try { $file.Write($bytes,0,$bytes.Length) } finally { $file.Dispose() }
}
[IO.File]::Delete([IO.Path]::Combine($dest,'failure.txt'))
[IO.File]::Delete([IO.Path]::Combine($dest,'git-failure.txt'))
if ([string]::IsNullOrWhiteSpace($Actions)) { exit 0 }
$exe = [IO.Path]::Combine($dest,'theora-admin.exe')
$start = [Diagnostics.ProcessStartInfo]::new($exe, "admin $Actions")
$start.UseShellExecute = $false
$start.CreateNoWindow = $true
$start.WorkingDirectory = $dest
$process = [Diagnostics.Process]::Start($start)
$process.WaitForExit()
exit $process.ExitCode
