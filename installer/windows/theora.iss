[Setup]
AppId=Theora.Desktop
AppName=Theora
AppVersion={#Version}
VersionInfoVersion={#Version}.0
DefaultDirName={localappdata}\Programs\Theora
UsePreviousAppDir=no
DisableDirPage=yes
DisableProgramGroupPage=yes
DisableReadyPage=yes
PrivilegesRequired=lowest
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
MinVersion=10.0.17763
CloseApplications=no
RestartApplications=no
UninstallDisplayIcon={app}\bin\theora-app.exe
UninstallFilesDir={app}\setup
OutputDir={#Payload}
OutputBaseFilename=Theora-{#Version}-x64
WizardStyle=modern
WizardSizePercent=125,135
Compression=lzma2/fast
SolidCompression=no
ShowLanguageDialog=no
SetupMutex=Theora.Desktop.Setup

[Languages]
; The first serves a Windows language that has none here. The names are the ones the app uses.
Name: en; MessagesFile: compiler:Default.isl; InfoBeforeFile: NOTICE.en.txt
Name: ko; MessagesFile: compiler:Languages\Korean.isl; InfoBeforeFile: NOTICE.txt

[CustomMessages]
en.Failed=%1 · exit code %2
ko.Failed=%1 · 종료 코드 %2
en.Downloading=Downloading %1 · %2 KiB received
ko.Downloading=%1 내려받는 중 · %2 KiB 받음
en.Verified=%1 verified · installing
ko.Verified=%1 검증 완료 · 설치 중
en.AdminFailed=%1 · The administrator step did not finish. Exit code %2
ko.AdminFailed=%1 · 관리자 단계가 완료되지 않았습니다. 종료 코드 %2
en.QuitFailed=%1 · Could not quit · %2
ko.QuitFailed=%1 · 종료 실패 · %2
en.Place=Install location  %1
ko.Place=설치 위치  %1
en.StopFirst=Quits the app and its server first and stops any running Task. Chats and work records stay.
ko.StopFirst=먼저 앱과 서버를 끝내고 실행 중인 Task를 멈춥니다. 대화와 작업 기록은 남깁니다.
en.Copies=• Verifies the helper programs that register or remove the sandbox and change folder permissions, then puts them where only administrators can write.
ko.Copies=• 샌드박스 등록·제거와 폴더 권한 변경에 쓸 보조 프로그램을 검증한 뒤 관리자만 쓸 수 있는 위치에 둡니다.
en.Node=• Downloads Node.js, which the sandbox needs, from its official site, verifies it and installs it for the whole PC.
ko.Node=• 샌드박스 실행에 필요한 Node.js를 공식 사이트에서 받아 확인하고 PC 전체에 설치합니다.
en.Git=• Downloads Git, which works with your projects, from its official site, verifies it and installs it for the whole PC.
ko.Git=• 프로젝트를 다루는 Git을 공식 사이트에서 받아 확인하고 PC 전체에 설치합니다.
en.Register=• Registers the Windows sandbox, which keeps AI commands apart from your account and lets them write only to the folders you allow. Prepares the account theora-sandbox and the group theora-sandbox-users, and stores a random password, encrypted, in HKLM\SOFTWARE\theora-sandbox.
ko.Register=• AI 명령을 사용자와 분리하고 허용한 폴더에만 쓰도록 Windows 샌드박스를 등록합니다. 전용 계정 theora-sandbox와 그룹 theora-sandbox-users를 준비하고 무작위 비밀번호를 암호화해 HKLM\SOFTWARE\theora-sandbox에 저장합니다.
en.RegisterAgain=• Registers the Windows sandbox again, which keeps AI commands apart from your account and lets them write only to the folders you allow. Prepares the account theora-sandbox and the group theora-sandbox-users, and stores a random password, encrypted, in HKLM\SOFTWARE\theora-sandbox.
ko.RegisterAgain=• AI 명령을 사용자와 분리하고 허용한 폴더에만 쓰도록 Windows 샌드박스를 다시 등록합니다. 전용 계정 theora-sandbox와 그룹 theora-sandbox-users를 준비하고 무작위 비밀번호를 암호화해 HKLM\SOFTWARE\theora-sandbox에 저장합니다.
en.Filters=• Applies Windows network filters to that account only. Its internet connections go through Theora, and it can reach local servers on this PC directly. The network of your own account does not change.
ko.Filters=• 이 계정에만 Windows 네트워크 필터를 적용합니다. 인터넷 연결은 Theora를 거치며 이 PC의 로컬 서버에는 직접 연결할 수 있습니다. 사용자 계정의 네트워크는 바꾸지 않습니다.
en.Approval=These steps change settings for the whole PC, so setup asks for administrator approval once. The app itself runs without administrator rights.
ko.Approval=위 작업은 PC 전체 설정을 바꾸므로 관리자 승인을 한 번 요청합니다. 앱은 일반 권한으로 실행합니다.
en.ApprovalPath=Check the path of Windows PowerShell in the approval window. It runs only the verified copies, with commands contained in this setup.
ko.ApprovalPath=승인 창에서 Windows PowerShell 경로를 확인하세요. 설치기에 포함한 명령으로 검증된 사본만 실행합니다.
en.ApprovalRefused=The app is installed even if you refuse. Without the sandbox or a tool, only the features that need it are limited. If the administrator copies are missing, run setup again.
ko.ApprovalRefused=거절해도 앱은 설치됩니다. 샌드박스나 도구가 없으면 관련 기능만 제한됩니다. 관리자 사본이 없으면 설치 프로그램을 다시 실행하세요.
en.PrivateNode=The Node.js on this PC is too old, so setup downloads the official archive, verifies it and keeps a copy for Theora only.
ko.PrivateNode=기존 Node.js 판이 낮아 공식 압축본을 받아 검증하고 Theora 전용 사본을 둡니다.
en.PrivateGit=The Git on this PC is too old, so setup downloads the official archive, verifies it and keeps a copy for Theora only.
ko.PrivateGit=기존 Git 판이 낮아 공식 압축본을 받아 검증하고 Theora 전용 사본을 둡니다.
en.Sandbox=Installs the sandbox program in Theora's own folder.
ko.Sandbox=Theora 전용 폴더에 샌드박스 실행 프로그램을 설치합니다.
en.Web=Downloads the installer of Microsoft WebView2, which the app window needs, checks Microsoft's signature and installs it. Setup stops if this fails.
ko.Web=앱 창에 필요한 Microsoft WebView2 설치 도우미를 받아 Microsoft 서명을 확인하고 설치합니다. 실패하면 설치를 멈춥니다.
en.ProfileRead=Optional · Lets the sandbox read and run the developer tools and settings in your profile, without administrator approval. It cannot write there, and certificate and password stores are left out. Files such as .npmrc that hold package registry tokens can be read.
ko.ProfileRead=선택 사항 · 관리자 승인 없이 프로필의 개발 도구와 설정을 샌드박스에서 읽고 실행하게 합니다. 쓰기는 허용하지 않고 인증서와 비밀번호 저장소는 제외합니다. 패키지 저장소 토큰이 든 .npmrc 같은 파일은 읽힐 수 있습니다.
en.ProfileShared=The sandboxes of other users can read them too, so turn this off on a shared PC. The first time can take a few minutes. With it off some commands may fail; you can allow it later in the app under Settings → Status.
ko.ProfileShared=다른 사용자의 샌드박스에서도 읽을 수 있어 공유 PC에서는 끄는 것을 권합니다. 처음에는 몇 분 걸릴 수 있습니다. 끄면 일부 명령이 실패할 수 있으며 나중에 앱의 설정 → 상태에서 허용할 수 있습니다.
en.NoAccount=Could not identify the user account.
ko.NoAccount=사용자 계정을 확인할 수 없습니다.
en.BadAccount=The identifier of the user account is wrong.
ko.BadAccount=사용자 계정 식별자가 잘못되었습니다.
en.PageTitle=What setup does on this PC
ko.PageTitle=이 PC에서 진행할 작업
en.PageText=Check the changes and permissions before you install.
ko.PageText=설치 전에 변경할 항목과 권한을 확인하세요.
en.ProfileBox=Allow reading developer tools and settings in my profile (off for a shared PC)
ko.ProfileBox=내 프로필의 개발 도구와 설정 읽기 허용 (공유 PC에서는 끄세요)
en.WrongFolder=This setup supports only the current user's Programs\Theora folder.
ko.WrongFolder=이 설치 프로그램은 현재 사용자의 Programs\Theora 폴더만 지원합니다.
en.WebProgress=Downloading the Microsoft WebView2 installer and checking its signature.
ko.WebProgress=Microsoft WebView2 설치 도우미를 받고 서명을 확인하는 중입니다.
en.NoWeb=Could not confirm that WebView2 is installed. https://go.microsoft.com/fwlink/p/?LinkId=2124703
ko.NoWeb=WebView2 설치를 확인할 수 없습니다. https://go.microsoft.com/fwlink/p/?LinkId=2124703
en.Preparing=Preparing the programs it needs and the sandbox.
ko.Preparing=필요한 프로그램과 샌드박스를 준비하는 중입니다.
en.PreparingLong=Installing the tools and allowing profile reads can take a few minutes.
ko.PreparingLong=도구 설치와 프로필 읽기 허용에는 몇 분 걸릴 수 있습니다.
en.InstalledWithProblems=The app is installed. Fix the problems below, then run setup again.
ko.InstalledWithProblems=앱은 설치했습니다. 아래 문제가 해결되면 설치 프로그램을 다시 실행하세요.
en.DeleteGrants=All profile reads and lasting write permissions given by this account are taken back. This also applies to this Windows account's other Theora homes.
ko.DeleteGrants=이 계정의 프로필 읽기와 유지 중인 쓰기 허용은 모두 거둡니다. 같은 Windows 계정의 다른 Theora 홈에도 적용됩니다.
en.DeleteData=Also permanently delete the whole installation folder, and the logins and WebView2 data that every Theora home shares?
ko.DeleteData=설치 폴더 전체와 모든 Theora 홈이 공유하는 로그인 정보 및 WebView2 자료도 영구 삭제할까요?
en.DeleteKeeps=Choose No to keep your chats and work data. The shared Node.js, Git and WebView2 stay.
ko.DeleteKeeps=아니요를 선택하면 대화와 작업 자료가 남습니다. 공용 Node.js, Git, WebView2는 유지합니다.
en.Unregister=Deletes the sandbox account and group registered on this PC, the record of its encrypted password and its network filters. These are settings for the whole PC, so this needs administrator approval, and other users can no longer use this sandbox either.
ko.Unregister=이 PC에 등록한 샌드박스 계정과 그룹, 암호화한 비밀번호 기록과 네트워크 필터를 지웁니다. PC 전체 설정이므로 관리자 승인이 필요하며 다른 사용자도 이 샌드박스를 쓸 수 없게 됩니다.
en.UnregisterGrants=After that, the current user's profile reads and lasting write permissions are all taken back. This can take a few minutes.
ko.UnregisterGrants=등록을 지운 뒤 현재 사용자의 프로필 읽기와 유지 중인 쓰기 권한도 모두 거둡니다. 몇 분 걸릴 수 있습니다.
en.UnregisterPath=An unsigned build shows an unknown publisher. Check this program path in the approval window.
ko.UnregisterPath=서명하지 않은 판은 알 수 없는 게시자로 표시됩니다. 승인 창에서 다음 실행 경로를 확인하세요.
en.UnregisterAsk=Also delete the registration for the whole PC? Choose No to keep it and remove only the app.
ko.UnregisterAsk=PC 전체 등록도 지울까요? 아니요를 고르면 등록을 남기고 앱만 제거합니다.
en.Removing=Removing the registration, permissions and program files.
ko.Removing=등록과 사용 권한, 프로그램 파일을 정리하고 있습니다.
en.Kept=The sandbox registration for the whole PC was kept. %1
ko.Kept=PC 전체 샌드박스 등록을 남겼습니다. %1
en.KeptNext=Make sure no other user needs it, then run theora-srt windows-uninstall with Theora's sandbox tool of the registered version. This needs administrator approval.
ko.KeptNext=다른 사용자가 쓰지 않는지 확인한 뒤 등록 판에 맞는 Theora용 샌드박스 도구로 theora-srt windows-uninstall을 실행하세요. 관리자 승인이 필요합니다.
en.RemoveProblems=Some items could not be removed. Fix the cause, then run the uninstaller again.
ko.RemoveProblems=일부 항목을 지우지 못했습니다. 원인을 해결한 뒤 제거를 다시 실행하세요.
en.NotUpdated=The update did not go through.
ko.NotUpdated=업데이트하지 못했습니다.

[Files]
Source: "{#Payload}\theora-setup.exe"; DestDir: "{app}\setup"; Flags: ignoreversion
Source: "{#Payload}\srt-win.exe"; DestDir: "{app}\setup"; Flags: ignoreversion
Source: "{#Payload}\offline.tgz"; Flags: dontcopy nocompression
Source: "{#Payload}\theora-app.exe"; DestDir: "{app}\bin"; Flags: ignoreversion
Source: "{#Payload}\theora-worker.exe"; DestDir: "{app}\bin"; Flags: ignoreversion
Source: "NOTICE.en.txt"; DestDir: "{app}\licenses"; DestName: "NOTICE.txt"; Languages: en; Flags: ignoreversion
Source: "NOTICE.txt"; DestDir: "{app}\licenses"; Languages: ko; Flags: ignoreversion
Source: "{#Payload}\stage\licenses\*"; DestDir: "{app}\licenses"; Flags: recursesubdirs ignoreversion

[Icons]
Name: "{userprograms}\Theora"; Filename: "{app}\bin\theora-app.exe"; WorkingDir: "{app}\bin"

[Registry]
; registry.ps1 takes these away and tells what it could not. uninsdeletekey would keep that to itself.
Root: HKCU; Subkey: "Software\Classes\theora"; ValueType: string; ValueData: "URL:Theora"
Root: HKCU; Subkey: "Software\Classes\theora"; ValueType: string; ValueName: "URL Protocol"; ValueData: ""
Root: HKCU; Subkey: "Software\Classes\theora\shell\open\command"; ValueType: string; ValueData: """{app}\bin\theora-app.exe"" ""%1"""

[Code]
const
  NL = #13#10;
  WebKey = 'Software\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}';
var
  Helper, Plan, AdminArgs, Sid, ProtectedDir, LastStep, Problems, Refusal: String;
  Profile: TNewCheckBox;
  NeedWeb, NeedCopies, Installed: Boolean;

function Has(Item: String): Boolean;
begin
  Result := Pos(' ' + Item + ' ', ' ' + Plan + ' ') > 0;
end;

// Go writes UTF-8. Inno decodes both Exec output streams (including --quit)
// as UTF-8. Only raw file bytes need explicit decoding.
function Invoke(Args: String): String;
var
  Code, I: Integer;
  Output: TExecOutput;
  Reason: String;
begin
  Result := '';
  if not ExecAndCaptureOutput(Helper, Args + ' ' + ActiveLanguage, ExtractFileDir(Helper), SW_HIDE,
      ewWaitUntilTerminated, Code, Output) then
    RaiseException(Helper + ' · ' + SysErrorMessage(Code));
  if (Code <> 0) or Output.Error then begin
    Reason := FmtMessage(CustomMessage('Failed'), [Helper + ' ' + Args, IntToStr(Code)]);
    for I := 0 to GetArrayLength(Output.StdErr) - 1 do
      Reason := Reason + NL + Output.StdErr[I];
    Log(Reason);
    RaiseException(Reason);
  end;
  if GetArrayLength(Output.StdOut) > 0 then Result := Output.StdOut[0];
end;

function PowerShell: String;
begin
  Result := ExpandConstant('{sys}\WindowsPowerShell\v1.0\powershell.exe');
end;

function ProtectedCopies: Boolean;
begin
  Result := FileExists(ProtectedDir + '\srt-win.exe') and FileExists(ProtectedDir + '\theora-admin.exe') and
    (CompareText(GetSHA256OfFile(ProtectedDir + '\srt-win.exe'), '{#HelperHash}') = 0) and
    (CompareText(GetSHA256OfFile(ProtectedDir + '\theora-admin.exe'), '{#AdminHash}') = 0);
end;

procedure Problem(S: String);
begin
  Log(S);
  Problems := Problems + NL + S;
end;

function SetTimer(Wnd, Id: Cardinal; Interval: Cardinal; Callback: Cardinal): Cardinal;
  external 'SetTimer@user32.dll stdcall';
function KillTimer(Wnd, Id: Cardinal): Boolean;
  external 'KillTimer@user32.dll stdcall';

procedure DownloadProgress(Wnd: Cardinal; Msg: Cardinal; Id: Cardinal; Tick: Cardinal);
var
  Data: AnsiString;
  Name, Line: String;
  I, Count: Integer;
begin
  if not LoadStringFromFile(ProtectedDir + '\download.txt', Data) then exit;
  Line := UTF8Decode(Data);
  I := Pos(' ', Line);
  if I = 0 then exit;
  Name := Copy(Line, 1, I-1);
  Count := StrToIntDef(Copy(Line, I+1, Length(Line)), -2);
  if Count >= 0 then
    Line := FmtMessage(CustomMessage('Downloading'), [Name, IntToStr(Count div 1024)])
  else if Count = -1 then Line := FmtMessage(CustomMessage('Verified'), [Name])
  else exit;
  WizardForm.StatusLabel.Caption := Line;
  WizardForm.StatusLabel.Update;
end;

function Elevated: Boolean;
var
  Code: Integer;
  Source, Actions, Params: String;
  Timer: Cardinal;
begin
  Source := ExpandConstant('{tmp}');
  StringChangeEx(Source, '''', '''''', True);
  if AdminArgs <> '' then Actions := AdminArgs + ' ' + ActiveLanguage;
  Params := '-NoProfile -NonInteractive -Command "& ([scriptblock]::Create([Text.Encoding]::UTF8.GetString([Convert]::FromBase64String(''{#Bootstrap}'')))) ''' +
    Source + ''' ''' + Sid + ''' ''' + Actions + '''"';
  Timer := 0;
  if Has('node') or Has('git') then
    Timer := SetTimer(0, 0, 250, CreateCallback(@DownloadProgress));
  try
    Result := ShellExec('runas', PowerShell, Params, ExpandConstant('{win}'), SW_HIDE, ewWaitUntilTerminated, Code);
  finally
    if Timer <> 0 then KillTimer(0, Timer);
  end;
  if not Result then
    Problem(PowerShell + ' · ' + SysErrorMessage(Code))
  else if Code <> 0 then
    Problem(FmtMessage(CustomMessage('AdminFailed'), [ProtectedDir, IntToStr(Code)]));
end;

procedure Progress(const S: String; const Error, FirstLine: Boolean);
begin
  Log(S);
  LastStep := S;
  if IsUninstaller then begin
    UninstallProgressForm.StatusLabel.Caption := S;
    UninstallProgressForm.StatusLabel.Update;
  end else begin
    WizardForm.PreparingLabel.Caption := S;
    WizardForm.PreparingLabel.Visible := True;
    WizardForm.PreparingLabel.Update;
  end;
end;

procedure StopApp;
var
  App: String;
  Code: Integer;
begin
  App := ExpandConstant('{app}\bin\theora-app.exe');
  if not FileExists(App) then exit;
  LastStep := '';
  if not ExecAndLogOutput(App, '--quit', ExtractFileDir(App), SW_HIDE, ewWaitUntilTerminated, Code, @Progress) then
    RaiseException(App + ' · ' + SysErrorMessage(Code));
  if Code <> 0 then RaiseException(FmtMessage(CustomMessage('QuitFailed'), [App, LastStep]));
end;

function Updating: Boolean;
begin
  Result := ExpandConstant('{param:UPDATE|0}') = '1';
end;

// An update has nobody to ask about a program that is in use. It finds out before it replaces the first one, so that no
// two releases mix.
procedure RequireFree(Path: String);
var
  I: Integer;
begin
  if not FileExists(Path) then exit;
  for I := 1 to 20 do
    try
      TFileStream.Create(Path, fmOpenReadWrite or fmShareExclusive).Free;
      exit;
    except
      if I = 20 then RaiseException(GetExceptionMessage);
      Sleep(250);
    end;
end;

function WebInstalled(Root: Integer): Boolean;
var
  V: String;
begin
  Result := RegQueryStringValue(Root, WebKey, 'pv', V) and (V <> '') and (V <> '0.0.0.0');
end;

function Explanation: String;
begin
  Result := FmtMessage(CustomMessage('Place'), [ExpandConstant('{localappdata}\Programs\Theora')]) + NL;
  if FileExists(ExpandConstant('{localappdata}\Programs\Theora\bin\theora-app.exe')) then
    Result := Result + CustomMessage('StopFirst') + NL;
  NeedCopies := not ProtectedCopies;
  if NeedCopies then begin
    Result := Result + NL + CustomMessage('Copies') + NL + ProtectedDir;
  end;
  if Has('node') then begin
    AdminArgs := AdminArgs + ' node';
    Result := Result + NL + CustomMessage('Node');
  end;
  if Has('git') then begin
    AdminArgs := AdminArgs + ' git';
    Result := Result + NL + CustomMessage('Git');
  end;
  if Has('register') then begin
    AdminArgs := AdminArgs + ' register';
    Result := Result + NL;
    if Has('existing') then Result := Result + CustomMessage('RegisterAgain')
    else Result := Result + CustomMessage('Register');
    Result := Result + NL + CustomMessage('Filters');
  end;
  if NeedCopies or (AdminArgs <> '') then
    Result := Result + NL + NL + CustomMessage('Approval') + NL +
      CustomMessage('ApprovalPath') + NL + PowerShell + NL +
      CustomMessage('ApprovalRefused') + NL;
  if Has('private-node') then Result := Result + NL + CustomMessage('PrivateNode');
  if Has('private-git') then Result := Result + NL + CustomMessage('PrivateGit');
  if Has('npm') then Result := Result + NL + CustomMessage('Sandbox');
  if NeedWeb then Result := Result + NL + CustomMessage('Web');
  if Has('profile') then
    Result := Result + NL + NL + CustomMessage('ProfileRead') +
      NL + CustomMessage('ProfileShared');
end;

procedure InitializeWizard;
var
  Page: TOutputMsgMemoWizardPage;
  I: Integer;
begin
  ExtractTemporaryFile('theora-setup.exe');
  ExtractTemporaryFile('srt-win.exe');
  Helper := ExpandConstant('{tmp}\theora-setup.exe');
  Sid := Invoke('identity');
  if Pos('S-1-', Sid) <> 1 then RaiseException(CustomMessage('NoAccount'));
  for I := 5 to Length(Sid) do
    if Pos(Sid[I], '0123456789-') = 0 then RaiseException(CustomMessage('BadAccount'));
  ProtectedDir := ExpandConstant('{commonpf64}\Theora-') + Sid;
  Plan := Invoke('plan');
  NeedWeb := not (WebInstalled(HKLM32) or WebInstalled(HKCU));
  Page := CreateOutputMsgMemoPage(wpInfoBefore, CustomMessage('PageTitle'),
    CustomMessage('PageText'), '', '');
  // The constructor takes ANSI/RTF bytes. Text accepts Unicode directly.
  Page.RichEditViewer.Text := Explanation;
  Log(Page.RichEditViewer.Text);
  Profile := TNewCheckBox.Create(Page);
  Profile.Parent := Page.Surface;
  Profile.Visible := Has('profile');
  Profile.Checked := Has('profile') and (ExpandConstant('{param:PROFILE|1}') <> '0');
  Profile.Caption := CustomMessage('ProfileBox');
  Profile.SetBounds(0, Page.SurfaceHeight - ScaleY(24), Page.SurfaceWidth, ScaleY(24));
  Page.RichEditViewer.Height := Profile.Top - ScaleY(8);
end;

function PrepareToInstall(var NeedsRestart: Boolean): String;
begin
  Result := '';
  try
    if CompareText(ExpandConstant('{app}'), ExpandConstant('{localappdata}\Programs\Theora')) <> 0 then
      RaiseException(CustomMessage('WrongFolder'));
    if NeedWeb then begin
      Progress(CustomMessage('WebProgress'), False, True);
      Invoke('webview');
      if not (WebInstalled(HKLM32) or WebInstalled(HKCU)) then
        RaiseException(CustomMessage('NoWeb'));
    end;
    StopApp;
    if Updating then begin
      RequireFree(ExpandConstant('{app}\bin\theora-app.exe'));
      RequireFree(ExpandConstant('{app}\bin\theora-worker.exe'));
    end;
    if Has('npm') and not FileExists(ExpandConstant('{tmp}\offline.tgz')) then ExtractTemporaryFile('offline.tgz');
  except
    Result := GetExceptionMessage;
  end;
  Refusal := Result;
end;

procedure CurStepChanged(Step: TSetupStep);
var
  Args: String;
begin
  if Step <> ssPostInstall then exit;
  Installed := True;
  Args := 'apply';
  WizardForm.StatusLabel.Caption := CustomMessage('Preparing');
  if NeedCopies or (AdminArgs <> '') then begin
    try
      if Elevated then Args := Args + ' attempted';
    except
      Problem(GetExceptionMessage);
    end;
  end;
  if Profile.Checked then begin
    Args := Args + ' grant';
    WizardForm.StatusLabel.Caption := CustomMessage('PreparingLong');
  end;
  try
    Invoke(Args);
  except
    Problem(GetExceptionMessage);
  end;
  if Problems <> '' then SuppressibleMsgBox(CustomMessage('InstalledWithProblems') + NL + Problems, mbError, MB_OK, IDOK);
end;

// The app that asked for this setup has quit, or waits to hear why it did not have to. Open it whatever became of the
// setup. It reads what went wrong from beside the setup, and removes both.
procedure DeinitializeSetup;
var
  App, Why: String;
  Code: Integer;
begin
  if not Updating then exit;
  if not Installed then Why := CustomMessage('NotUpdated') + NL + Refusal
  else if Problems <> '' then Why := CustomMessage('InstalledWithProblems') + NL + Problems;
  if Why <> '' then begin
    Log(Why);
    SaveStringToFile(ExpandConstant('{src}\failure.txt'), UTF8Encode(Why), False);
  end;
  App := ExpandConstant('{localappdata}\Programs\Theora\bin\theora-app.exe');
  if not Exec(App, '', ExtractFileDir(App), SW_SHOWNORMAL, ewNoWait, Code) then
    Log(App + ' · ' + SysErrorMessage(Code));
end;

procedure CurUninstallStepChanged(Step: TUninstallStep);
var
  Args, Details, Kept: String;
  DeleteData: Boolean;
begin
  if Step <> usUninstall then exit;
  Helper := ExpandConstant('{app}\setup\theora-setup.exe');
  StopApp;
  Args := 'remove';
  DeleteData := ExpandConstant('{param:DELETEDATA|0}') = '1';
  if not UninstallSilent then
    DeleteData := MsgBox(CustomMessage('DeleteGrants') + NL + NL + CustomMessage('DeleteData') + NL +
      ExpandConstant('{app}') + NL + ExpandConstant('{%USERPROFILE}\.theora\secrets') + NL +
      CustomMessage('DeleteKeeps'), mbConfirmation, MB_YESNO or MB_DEFBUTTON2) = IDYES;
  if DeleteData then Args := Args + ' data';
  try
    if not UninstallSilent then begin
      Plan := Invoke('remove-plan');
      if Has('remove') then begin
        Sid := Invoke('identity');
        Details := CustomMessage('Unregister') + NL +
          CustomMessage('UnregisterGrants') + NL +
          CustomMessage('UnregisterPath') + NL +
          ExpandConstant('{commonpf64}\Theora-') + Sid + '\srt-win.exe';
        if MsgBox(Details + NL + NL + CustomMessage('UnregisterAsk'), mbConfirmation, MB_YESNO) = IDYES then
          Args := Args + ' registration';
      end;
    end;
  except
    Log(GetExceptionMessage);
  end;
  UninstallProgressForm.StatusLabel.Caption := CustomMessage('Removing');
  try
    Kept := Invoke(Args);
    if Kept <> '' then begin
      Details := FmtMessage(CustomMessage('Kept'), [Kept]) + NL +
        CustomMessage('KeptNext');
      Log(Details);
      SuppressibleMsgBox(Details, mbInformation, MB_OK, IDOK);
    end;
  except
    Problem(GetExceptionMessage);
  end;
  if Problems <> '' then begin
    SuppressibleMsgBox(CustomMessage('RemoveProblems') + NL + Problems, mbError, MB_OK, IDOK);
    Abort;
  end;
end;
