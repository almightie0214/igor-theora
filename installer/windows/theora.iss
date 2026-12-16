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
ChangesEnvironment=yes
UninstallDisplayIcon={app}\bin\theora-app.exe
UninstallFilesDir={app}\setup
OutputDir={#Payload}
OutputBaseFilename=Theora-{#Version}-x64
WizardStyle=modern
WizardSizePercent=125,135
Compression=lzma2/fast
SolidCompression=no
InfoBeforeFile=NOTICE.txt
LicenseFile={#Payload}\stage\licenses\WebView2.txt
SetupMutex=Theora.Desktop.Setup

[Languages]
Name: korean; MessagesFile: compiler:Languages\Korean.isl

[Files]
Source: "{#Payload}\theora-setup.exe"; DestDir: "{app}\setup"; Flags: ignoreversion
Source: "{#Payload}\srt-win.exe"; DestDir: "{app}\setup"; Flags: ignoreversion
Source: "{#Payload}\node.zip"; Flags: dontcopy nocompression
Source: "{#Payload}\git.zip"; Flags: dontcopy nocompression
Source: "{#Payload}\offline.tgz"; Flags: dontcopy nocompression
Source: "{#Payload}\webview.exe"; Flags: dontcopy nocompression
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
  Helper, Plan, AdminArgs: String;
  Profile: TNewCheckBox;
  NeedWeb: Boolean;

function Has(Item: String): Boolean;
begin
  Result := Pos(' ' + Item + ' ', ' ' + Plan + ' ') > 0;
end;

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

function Elevated(Args: String; Silent: Boolean): Boolean;
var
  Code: Integer;
begin
  if Silent then Args := Args + ' silent';
  if not ShellExec('runas', Helper, 'admin ' + Args, ExtractFileDir(Helper),
      SW_HIDE, ewWaitUntilTerminated, Code) then begin
    if Code <> 1223 then RaiseException(Helper + ' · ' + SysErrorMessage(Code));
    Result := False;
    exit;
  end;
  if Code <> 0 then RaiseException(Helper + ' · 관리자 단계 실패 · 종료 코드 ' + IntToStr(Code));
  Result := True;
end;

function WebInstalled(Root: Integer): Boolean;
var
  V: String;
begin
  Result := RegQueryStringValue(Root, WebKey, 'pv', V) and (V <> '') and (V <> '0.0.0.0');
end;

function Approval: String;
begin
  Result := 'Windows 승인 창에서 프로그램 이름과 위치를 확인하세요. 서명이 없어 ‘알 수 없는 게시자’로 표시됩니다.' + NL + Helper;
end;

function Explanation: String;
begin
  Result := '설치 위치  ' + ExpandConstant('{localappdata}\Programs\Theora') + NL;
  if FileExists(ExpandConstant('{localappdata}\Programs\Theora\bin\theora-app.exe')) then
    Result := Result + '먼저 앱과 서버를 끝내고 실행 중인 Task를 멈춥니다. 대화와 작업 기록은 남깁니다.' + NL;
  if Has('node') then begin
    AdminArgs := AdminArgs + ' node';
    Result := Result + NL + '• 샌드박스 실행에 필요한 Node.js를 PC 전체에 설치하고 명령 검색 경로에 추가합니다.';
  end;
  if Has('git') then begin
    AdminArgs := AdminArgs + ' git';
    Result := Result + NL + '• 프로젝트를 다루는 Git을 PC 전체에 설치하고 명령 검색 경로에 추가합니다.';
  end;
  if Has('register') then begin
    AdminArgs := AdminArgs + ' register';
    Result := Result + NL + '• AI 명령을 사용자와 분리하고 허용한 폴더에만 쓰도록 Windows 샌드박스를 ';
    if Has('existing') then Result := Result + '다시 ';
    Result := Result + '등록합니다. 전용 계정 theora-sandbox와 그룹 theora-sandbox-users를 준비하고 무작위 비밀번호를 암호화해 HKLM\SOFTWARE\theora-sandbox에 저장합니다.' +
      NL + '• 이 계정에만 Windows 네트워크 필터를 적용합니다. 인터넷 연결은 Theora를 거치며 이 PC의 로컬 서버에는 직접 연결할 수 있습니다. 사용자 계정의 네트워크는 바꾸지 않습니다.';
  end;
  if AdminArgs <> '' then
    Result := Result + NL + NL + '위 작업은 PC 전체 설정을 바꾸므로 한 번만 관리자 승인을 요청합니다. 앱은 일반 권한으로 실행합니다.' + NL + Approval + NL +
      '거절해도 앱과 필요한 전용 사본은 설치됩니다. 등록이 안 되면 셸과 Task를 쓸 수 없습니다. 앱의 일반 설정에서 원인을 확인하고 다시 등록할 수 있습니다.' + NL;
  if Has('private-node') then Result := Result + NL + '기존 Node.js 판이 낮아 Theora 전용 사본을 둡니다.';
  if Has('private-git') then Result := Result + NL + '기존 Git 판이 낮아 Theora 전용 사본을 둡니다.';
  if Has('npm') then Result := Result + NL + 'Theora 전용 폴더에 샌드박스 실행 프로그램을 설치합니다.';
  if NeedWeb then Result := Result + NL + '앱 창에 필요한 Microsoft WebView2를 설치합니다.';
  if Has('profile') then
    Result := Result + NL + NL + '선택 사항 · 관리자 승인 없이 프로필의 개발 도구와 설정을 샌드박스에서 읽고 실행하게 합니다. 쓰기는 허용하지 않고 인증서와 비밀번호 저장소는 제외합니다. 패키지 저장소 토큰이 든 .npmrc 같은 파일은 읽힐 수 있습니다.' +
      NL + '다른 사용자의 샌드박스에서도 읽을 수 있어 공유 PC에서는 끄는 것을 권합니다. 처음에는 몇 분 걸릴 수 있습니다. 끄면 일부 명령이 실패할 수 있으며 나중에 앱의 일반 설정에서 허용할 수 있습니다.';
end;

procedure InitializeWizard;
var
  Page: TOutputMsgMemoWizardPage;
begin
  ExtractTemporaryFile('theora-setup.exe');
  ExtractTemporaryFile('srt-win.exe');
  Helper := ExpandConstant('{tmp}\theora-setup.exe');
  Plan := Invoke('plan');
  NeedWeb := not (WebInstalled(HKLM32) or WebInstalled(HKCU));
  Page := CreateOutputMsgMemoPage(wpInfoBefore, '이 PC에서 진행할 작업',
    '설치 전에 변경할 항목과 권한을 확인하세요.', '', Explanation);
  Profile := TNewCheckBox.Create(Page);
  Profile.Parent := Page.Surface;
  Profile.Visible := Has('profile');
  Profile.Checked := Has('profile') and (ExpandConstant('{param:PROFILE|1}') <> '0');
  Profile.Caption := '내 프로필의 개발 도구와 설정 읽기 허용 (공유 PC에서는 끄세요)';
  Profile.SetBounds(0, Page.SurfaceHeight - ScaleY(24), Page.SurfaceWidth, ScaleY(24));
  Page.RichEditViewer.Height := Profile.Top - ScaleY(8);
end;

function PrepareToInstall(var NeedsRestart: Boolean): String;
var
  Code: Integer;
begin
  Result := '';
  try
    if CompareText(ExpandConstant('{app}'), ExpandConstant('{localappdata}\Programs\Theora')) <> 0 then
      RaiseException('이 설치 프로그램은 현재 사용자의 Programs\Theora 폴더만 지원합니다.');
    Invoke('stop');
    ExtractTemporaryFile('node.zip');
    if Has('git') or Has('private-git') then ExtractTemporaryFile('git.zip');
    if Has('register') or Has('npm') then ExtractTemporaryFile('offline.tgz');
    if NeedWeb then begin
      ExtractTemporaryFile('webview.exe');
      if not Exec(ExpandConstant('{tmp}\webview.exe'), '/silent /install', '', SW_HIDE,
          ewWaitUntilTerminated, Code) then RaiseException('WebView2 · ' + SysErrorMessage(Code));
      if not (WebInstalled(HKLM32) or WebInstalled(HKCU)) then
        RaiseException('WebView2 설치를 확인할 수 없습니다. 종료 코드 ' + IntToStr(Code));
    end;
  except
    Result := GetExceptionMessage;
  end;
end;

procedure CurStepChanged(Step: TSetupStep);
var
  Args: String;
  Approved: Boolean;
begin
  if Step <> ssPostInstall then exit;
  WizardForm.StatusLabel.Caption := '필요한 프로그램과 샌드박스를 준비하는 중입니다.';
  Approved := True;
  if AdminArgs <> '' then Approved := Elevated(AdminArgs, WizardSilent);
  Args := 'apply';
  if NeedWeb then Args := Args + ' webview';
  if Approved then begin
    Args := Args + ' approved' + AdminArgs;
    if Profile.Checked then begin
      Args := Args + ' grant';
      WizardForm.StatusLabel.Caption := '도구 설치와 프로필 읽기 허용에는 몇 분 걸릴 수 있습니다.';
    end;
  end else
    SuppressibleMsgBox('관리자 승인을 취소했습니다. 앱은 설치됩니다. 샌드박스가 필요하면 일반 설정에서 다시 등록하세요.', mbInformation, MB_OK, IDOK);
  Invoke(Args);
end;

procedure CurUninstallStepChanged(Step: TUninstallStep);
var
  Args, Details: String;
  DeleteData: Boolean;
begin
  if Step <> usUninstall then exit;
  Helper := ExpandConstant('{app}\setup\theora-setup.exe');
  Invoke('stop');
  Plan := Invoke('remove-plan');
  Details := '';
  if Has('node') then Details := Details + ' Node.js';
  if Has('git') then Details := Details + ' Git';
  if Has('webview') then Details := Details + ' WebView2';
  if Details <> '' then Details := '다른 앱도 쓸 수 있어 다음 프로그램은 남깁니다.' + Details + NL + NL;
  DeleteData := ExpandConstant('{param:DELETEDATA|0}') = '1';
  if not UninstallSilent then
    DeleteData := MsgBox(Details + '대화, Task, 설정과 모든 Theora 홈이 공유하는 로그인 정보 및 WebView2 자료도 영구 삭제할까요?' + NL +
      ExpandConstant('{app}') + NL + ExpandConstant('{%USERPROFILE}\.theora\secrets') + NL +
      '아니요를 선택하면 자료가 남습니다.', mbConfirmation, MB_YESNO or MB_DEFBUTTON2) = IDYES;
  if Has('forget') then begin
    UninstallProgressForm.StatusLabel.Caption := '설치 때 허용한 프로필 읽기를 거둡니다. 몇 분 걸릴 수 있습니다.';
    Invoke('forget');
  end;
  if Has('remove') then begin
    Details := '설치 때 등록한 샌드박스 계정과 그룹, 암호화한 비밀번호 기록과 네트워크 필터를 지웁니다. PC 전체 설정이어서 관리자 승인이 필요하며 다른 사용자도 이 샌드박스를 쓸 수 없게 됩니다.' + NL +
      Approval;
    SuppressibleMsgBox(Details, mbInformation, MB_OK, IDOK);
    if not Elevated('remove', UninstallSilent) then
      SuppressibleMsgBox('승인을 취소해 샌드박스 계정, 그룹, 필터와 HKLM\SOFTWARE\theora-sandbox 기록이 남았습니다.', mbError, MB_OK, IDOK);
  end;
  Args := 'clean';
  if DeleteData then Args := Args + ' data';
  Invoke(Args);
end;
