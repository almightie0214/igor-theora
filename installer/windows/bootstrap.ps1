# Embedded in the installation wizard. The signed Windows PowerShell host
# receives this code directly, never via a script path in a user directory.
param([string]$Source, [string]$Sid, [string]$Actions)
$ErrorActionPreference = 'Stop'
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
$fields = 'IdentityReference','FileSystemRights','AccessControlType','InheritanceFlags','PropagationFlags','IsInherited'
if (!$actual.AreAccessRulesProtected -or
    !$actual.GetOwner($type).Equals($acl.GetOwner($type)) -or
    (Compare-Object @($acl.GetAccessRules($true,$true,$type)) @($actual.GetAccessRules($true,$true,$type)) -Property $fields)) {
    throw "Unexpected permissions: $dest"
}

function Publish-Verified([string]$Name,[string]$To,[string]$Expected) {
    $bytes = [IO.File]::ReadAllBytes([IO.Path]::Combine($Source,$Name))
    $sha = [Security.Cryptography.SHA256]::Create()
    if ([BitConverter]::ToString($sha.ComputeHash($bytes)).Replace('-','') -ne $Expected) { throw $Name }
    $path = [IO.Path]::Combine($dest,$To)
    [IO.File]::Delete($path)
    $file = [IO.File]::Open($path,'CreateNew','Write','None')
    try { $file.Write($bytes,0,$bytes.Length) } finally { $file.Dispose() }
}
Publish-Verified 'srt-win.exe' 'srt-win.exe' '@SRT@'
Publish-Verified 'theora-setup.exe' 'theora-admin.exe' '@ADMIN@'
[IO.File]::Delete([IO.Path]::Combine($dest,'failure.txt'))
if ([string]::IsNullOrWhiteSpace($Actions)) { exit 0 }
$exe = [IO.Path]::Combine($dest,'theora-admin.exe')
$process = [Diagnostics.Process]::Start($exe, "admin $Actions")
$process.WaitForExit()
exit $process.ExitCode
