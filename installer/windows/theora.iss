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
InfoBeforeFile=NOTICE.txt
SetupMutex=Theora.Desktop.Setup

[Languages]
Name: korean; MessagesFile: compiler:Languages\Korean.isl

[Files]
Source: "{#Payload}\theora-setup.exe"; DestDir: "{app}\setup"; Flags: ignoreversion
Source: "{#Payload}\srt-win.exe"; DestDir: "{app}\setup"; Flags: ignoreversion
Source: "{#Payload}\offline.tgz"; Flags: dontcopy nocompression
Source: "{#Payload}\theora-app.exe"; DestDir: "{app}\bin"; Flags: ignoreversion
Source: "{#Payload}\theora-worker.exe"; DestDir: "{app}\bin"; Flags: ignoreversion
Source: "NOTICE.txt"; DestDir: "{app}\licenses"; Flags: ignoreversion
Source: "{#Payload}\stage\licenses\*"; DestDir: "{app}\licenses"; Flags: recursesubdirs ignoreversion

[Icons]
Name: "{userprograms}\Theora"; Filename: "{app}\bin\theora-app.exe"; WorkingDir: "{app}\bin"

[Code]
const
  NL = #13#10;
  WebKey = 'Software\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}';
var
  Helper, Plan, AdminArgs, Sid, ProtectedDir, LastStep, Problems: String;
  Profile: TNewCheckBox;
  NeedWeb, NeedCopies: Boolean;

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
  if not ExecAndCaptureOutput(Helper, Args, ExtractFileDir(Helper), SW_HIDE,
      ewWaitUntilTerminated, Code, Output) then
    RaiseException(Helper + ' · ' + SysErrorMessage(Code));
  if (Code <> 0) or Output.Error then begin
    Reason := Helper + ' ' + Args + ' · 종료 코드 ' + IntToStr(Code);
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
    Line := Name + ' 내려받는 중 · ' + IntToStr(Count div 1024) + ' KiB 받음'
  else if Count = -1 then Line := Name + ' 검증 완료 · 설치 중'
  else exit;
  WizardForm.StatusLabel.Caption := Line;
  WizardForm.StatusLabel.Update;
end;

function Elevated: Boolean;
var
  Code: Integer;
  Source, Params: String;
  Timer: Cardinal;
begin
  Source := ExpandConstant('{tmp}');
  StringChangeEx(Source, '''', '''''', True);
  Params := '-NoProfile -NonInteractive -Command "& ([scriptblock]::Create([Text.Encoding]::UTF8.GetString([Convert]::FromBase64String(''{#Bootstrap}'')))) ''' +
    Source + ''' ''' + Sid + ''' ''' + AdminArgs + '''"';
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
    Problem(ProtectedDir + ' · 관리자 단계가 완료되지 않았습니다. 종료 코드 ' + IntToStr(Code));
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
  if Code <> 0 then RaiseException(App + ' · 종료 실패 · ' + LastStep);
end;

function WebInstalled(Root: Integer): Boolean;
var
  V: String;
begin
  Result := RegQueryStringValue(Root, WebKey, 'pv', V) and (V <> '') and (V <> '0.0.0.0');
end;

function Explanation: String;
begin
  Result := '설치 위치  ' + ExpandConstant('{localappdata}\Programs\Theora') + NL;
  if FileExists(ExpandConstant('{localappdata}\Programs\Theora\bin\theora-app.exe')) then
    Result := Result + '먼저 앱과 서버를 끝내고 실행 중인 Task를 멈춥니다. 대화와 작업 기록은 남깁니다.' + NL;
  NeedCopies := not ProtectedCopies;
  if NeedCopies then begin
    Result := Result + NL + '• 샌드박스 등록·제거와 폴더 권한 변경에 쓸 보조 프로그램을 검증한 뒤 관리자만 쓸 수 있는 위치에 둡니다.' + NL + ProtectedDir;
  end;
  if Has('node') then begin
    AdminArgs := AdminArgs + ' node';
    Result := Result + NL + '• 샌드박스 실행에 필요한 Node.js를 공식 사이트에서 받아 확인하고 PC 전체에 설치합니다.';
  end;
  if Has('git') then begin
    AdminArgs := AdminArgs + ' git';
    Result := Result + NL + '• 프로젝트를 다루는 Git을 공식 사이트에서 받아 확인하고 PC 전체에 설치합니다.';
  end;
  if Has('register') then begin
    AdminArgs := AdminArgs + ' register';
    Result := Result + NL + '• AI 명령을 사용자와 분리하고 허용한 폴더에만 쓰도록 Windows 샌드박스를 ';
    if Has('existing') then Result := Result + '다시 ';
    Result := Result + '등록합니다. 전용 계정 theora-sandbox와 그룹 theora-sandbox-users를 준비하고 무작위 비밀번호를 암호화해 HKLM\SOFTWARE\theora-sandbox에 저장합니다.' +
      NL + '• 이 계정에만 Windows 네트워크 필터를 적용합니다. 인터넷 연결은 Theora를 거치며 이 PC의 로컬 서버에는 직접 연결할 수 있습니다. 사용자 계정의 네트워크는 바꾸지 않습니다.';
  end;
  if NeedCopies or (AdminArgs <> '') then
    Result := Result + NL + NL + '위 작업은 PC 전체 설정을 바꾸므로 관리자 승인을 한 번 요청합니다. 앱은 일반 권한으로 실행합니다.' + NL +
      '승인 창에서 Windows PowerShell 경로를 확인하세요. 설치기에 포함한 명령으로 검증된 사본만 실행합니다.' + NL + PowerShell + NL +
      '거절해도 앱은 설치됩니다. 샌드박스나 도구가 없으면 관련 기능만 제한됩니다. 관리자 사본이 없으면 설치 프로그램을 다시 실행하세요.' + NL;
  if Has('private-node') then Result := Result + NL + '기존 Node.js 판이 낮아 공식 압축본을 받아 검증하고 Theora 전용 사본을 둡니다.';
  if Has('private-git') then Result := Result + NL + '기존 Git 판이 낮아 공식 압축본을 받아 검증하고 Theora 전용 사본을 둡니다.';
  if Has('npm') then Result := Result + NL + 'Theora 전용 폴더에 샌드박스 실행 프로그램을 설치합니다.';
  if NeedWeb then Result := Result + NL + '앱 창에 필요한 Microsoft WebView2 설치 도우미를 받아 Microsoft 서명을 확인하고 설치합니다. 실패하면 설치를 멈춥니다.';
  if Has('profile') then
    Result := Result + NL + NL + '선택 사항 · 관리자 승인 없이 프로필의 개발 도구와 설정을 샌드박스에서 읽고 실행하게 합니다. 쓰기는 허용하지 않고 인증서와 비밀번호 저장소는 제외합니다. 패키지 저장소 토큰이 든 .npmrc 같은 파일은 읽힐 수 있습니다.' +
      NL + '다른 사용자의 샌드박스에서도 읽을 수 있어 공유 PC에서는 끄는 것을 권합니다. 처음에는 몇 분 걸릴 수 있습니다. 끄면 일부 명령이 실패할 수 있으며 나중에 앱의 일반 설정에서 허용할 수 있습니다.';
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
  if Pos('S-1-', Sid) <> 1 then RaiseException('사용자 계정을 확인할 수 없습니다.');
  for I := 5 to Length(Sid) do
    if Pos(Sid[I], '0123456789-') = 0 then RaiseException('사용자 계정 식별자가 잘못되었습니다.');
  ProtectedDir := ExpandConstant('{commonpf64}\Theora-') + Sid;
  Plan := Invoke('plan');
  NeedWeb := not (WebInstalled(HKLM32) or WebInstalled(HKCU));
  Page := CreateOutputMsgMemoPage(wpInfoBefore, '이 PC에서 진행할 작업',
    '설치 전에 변경할 항목과 권한을 확인하세요.', '', '');
  // The constructor takes ANSI/RTF bytes. Text accepts Unicode directly.
  Page.RichEditViewer.Text := Explanation;
  Log(Page.RichEditViewer.Text);
  Profile := TNewCheckBox.Create(Page);
  Profile.Parent := Page.Surface;
  Profile.Visible := Has('profile');
  Profile.Checked := Has('profile') and (ExpandConstant('{param:PROFILE|1}') <> '0');
  Profile.Caption := '내 프로필의 개발 도구와 설정 읽기 허용 (공유 PC에서는 끄세요)';
  Profile.SetBounds(0, Page.SurfaceHeight - ScaleY(24), Page.SurfaceWidth, ScaleY(24));
  Page.RichEditViewer.Height := Profile.Top - ScaleY(8);
end;

function PrepareToInstall(var NeedsRestart: Boolean): String;
begin
  Result := '';
  try
    if CompareText(ExpandConstant('{app}'), ExpandConstant('{localappdata}\Programs\Theora')) <> 0 then
      RaiseException('이 설치 프로그램은 현재 사용자의 Programs\Theora 폴더만 지원합니다.');
    if NeedWeb then begin
      Progress('Microsoft WebView2 설치 도우미를 받고 서명을 확인하는 중입니다.', False, True);
      Invoke('webview');
      if not (WebInstalled(HKLM32) or WebInstalled(HKCU)) then
        RaiseException('WebView2 설치를 확인할 수 없습니다. https://go.microsoft.com/fwlink/p/?LinkId=2124703');
    end;
    StopApp;
    if Has('npm') and not FileExists(ExpandConstant('{tmp}\offline.tgz')) then ExtractTemporaryFile('offline.tgz');
  except
    Result := GetExceptionMessage;
  end;
end;

procedure CurStepChanged(Step: TSetupStep);
var
  Args: String;
begin
  if Step <> ssPostInstall then exit;
  Args := 'apply';
  WizardForm.StatusLabel.Caption := '필요한 프로그램과 샌드박스를 준비하는 중입니다.';
  if NeedCopies or (AdminArgs <> '') then begin
    try
      if Elevated then Args := Args + ' attempted';
    except
      Problem(GetExceptionMessage);
    end;
  end;
  if Profile.Checked then begin
    Args := Args + ' grant';
    WizardForm.StatusLabel.Caption := '도구 설치와 프로필 읽기 허용에는 몇 분 걸릴 수 있습니다.';
  end;
  try
    Invoke(Args);
  except
    Problem(GetExceptionMessage);
  end;
  if Problems <> '' then SuppressibleMsgBox('앱은 설치했습니다. 아래 문제가 해결되면 설치 프로그램을 다시 실행하세요.' + NL + Problems, mbError, MB_OK, IDOK);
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
    DeleteData := MsgBox('이 계정의 프로필 읽기와 유지 중인 쓰기 허용은 모두 거둡니다. 같은 Windows 계정의 다른 Theora 홈에도 적용됩니다.' + NL + NL + '설치 폴더 전체와 모든 Theora 홈이 공유하는 로그인 정보 및 WebView2 자료도 영구 삭제할까요?' + NL +
      ExpandConstant('{app}') + NL + ExpandConstant('{%USERPROFILE}\.theora\secrets') + NL +
      '아니요를 선택하면 대화와 작업 자료가 남습니다. 공용 Node.js, Git, WebView2는 유지합니다.', mbConfirmation, MB_YESNO or MB_DEFBUTTON2) = IDYES;
  if DeleteData then Args := Args + ' data';
  try
    if not UninstallSilent then begin
      Plan := Invoke('remove-plan');
      if Has('remove') then begin
        Sid := Invoke('identity');
        Details := '이 PC에 등록한 샌드박스 계정과 그룹, 암호화한 비밀번호 기록과 네트워크 필터를 지웁니다. PC 전체 설정이므로 관리자 승인이 필요하며 다른 사용자도 이 샌드박스를 쓸 수 없게 됩니다.' + NL +
          '등록을 지운 뒤 현재 사용자의 프로필 읽기와 유지 중인 쓰기 권한도 모두 거둡니다. 몇 분 걸릴 수 있습니다.' + NL +
          '서명하지 않은 판은 알 수 없는 게시자로 표시됩니다. 승인 창에서 다음 실행 경로를 확인하세요.' + NL +
          ExpandConstant('{commonpf64}\Theora-') + Sid + '\srt-win.exe';
        if MsgBox(Details + NL + NL + 'PC 전체 등록도 지울까요? 아니요를 고르면 등록을 남기고 앱만 제거합니다.', mbConfirmation, MB_YESNO) = IDYES then
          Args := Args + ' registration';
      end;
    end;
  except
    Log(GetExceptionMessage);
  end;
  UninstallProgressForm.StatusLabel.Caption := '등록과 사용 권한, 프로그램 파일을 정리하고 있습니다.';
  try
    Kept := Invoke(Args);
    if Kept <> '' then begin
      Details := 'PC 전체 샌드박스 등록을 남겼습니다. ' + Kept + NL +
        '다른 사용자가 쓰지 않는지 확인한 뒤 등록 판에 맞는 Theora용 샌드박스 도구로 theora-srt windows-uninstall을 실행하세요. 관리자 승인이 필요합니다.';
      Log(Details);
      SuppressibleMsgBox(Details, mbInformation, MB_OK, IDOK);
    end;
  except
    Problem(GetExceptionMessage);
  end;
  if Problems <> '' then begin
    SuppressibleMsgBox('일부 항목을 지우지 못했습니다. 원인을 해결한 뒤 제거를 다시 실행하세요.' + NL + Problems, mbError, MB_OK, IDOK);
    Abort;
  end;
end;
