# Igor Theora

[![CI](https://github.com/almightie0214/igor-theora/actions/workflows/ci.yml/badge.svg)](https://github.com/almightie0214/igor-theora/actions/workflows/ci.yml)

[English](README.en.md) · 한국어

Windows와 Linux에서 도는 LLM 코딩 에이전트 하네스다. 지금 코어를 다시 짓는 중이며, 이 문서는 그동안 짧게 둔다.

## 정본

- 모듈 사이의 약속: [docs/재설계-코어-인터페이스.md](docs/재설계-코어-인터페이스.md)
- 옛 기능이 어디로 가는지: [docs/재설계-기능-목록.md](docs/재설계-기능-목록.md)
- 저장소 규칙: [AGENTS.md](AGENTS.md)

## Windows 설치와 제거

1. 64비트 Windows에서 [GitHub 배포 페이지](https://github.com/almightie0214/igor-theora/releases)의 `Theora-판번호-x64.exe`를 받는다. 설치 파일 하나로 오프라인 설치가 된다. 앱에서 외부 모델을 쓰려면 인터넷 연결이 필요하다.
2. 코드 서명이 없어 Windows SmartScreen이 실행을 경고하거나 관리자 승인 창에 ‘알 수 없는 게시자’가 나올 수 있다. 내려받은 곳과 파일 이름을 확인한다. 마법사에서 안내한 `theora-setup.exe` 경로와 승인 창의 경로가 다르면 취소한다. 설치 파일을 관리자 권한으로 직접 시작할 필요는 없다.
3. 현재 사용자의 `%LOCALAPPDATA%\Programs\Theora`에 설치한다. 시작 메뉴에서 **Theora**를 연다. 같은 폴더에 다시 설치하면 앱과 서버를 끝내고 진행 중인 Task를 멈춘 뒤 프로그램과 전용 도구를 교체한다. 대화와 설정은 남는다. 멈춘 Task는 목록에서 직접 다시 실행한다.

### 설치 때 고르는 권한

마법사가 이 PC에 필요한 작업과 이유를 먼저 보여 준다. PC 전체에 적용되는 작업은 한 번에 승인한다. Node.js와 Git이 없으면 각각 `%ProgramFiles%\nodejs`와 `%ProgramFiles%\MinGit`에 풀고 PC의 명령 검색 경로에 추가한다. 전용 Windows 계정과 그룹, 암호화한 비밀번호, 이 계정에만 적용되는 네트워크 필터가 없거나 등록이 맞지 않으면 준비한다. 샌드박스에서 인터넷은 Theora를 거치고 이 PC의 로컬 서버에는 직접 연결할 수 있다. 승인을 취소해도 앱은 설치된다. 없는 도구는 전용 사본을 쓴다. 등록이 안 된 경우 셸과 Task를 쓰려면 **설정 → 일반 → Windows 샌드박스**에서 원인을 확인하고 다시 등록한다.

**프로필 읽기 허용**은 처음에 선택돼 있다. 관리자 단계가 끝난 뒤 현재 사용자의 개발 도구와 일부 설정을 읽고 실행하도록 허용한다. 쓰기와 자격 증명 저장소는 제외한다. 다른 Windows 사용자가 실행한 샌드박스에서도 패키지 저장소 토큰이 든 설정 파일 등을 읽을 수 있으므로 **공유 PC에서는 끈다**. 처음 허용하거나 거둘 때 몇 분 걸릴 수 있다. 끄면 프로필에 설치한 명령이 실패할 수 있으며 나중에 일반 설정에서 허용할 수 있다. 기존에 준 권한은 설치 프로그램이 바꾸지 않는다. [포크의 허용 범위와 예외](https://github.com/almightie0214/sandbox-runtime/blob/v0.0.83-theora.8/README.md#reading-your-user-profile)를 참고한다.

### 제거

Windows 설정의 **앱 → 설치된 앱 → Theora → 제거**를 쓴다. 기본은 데이터 보존이다. 자료 삭제를 고르면 대화, 프로젝트별 작업 기록, 설정과 함께 **다른 Theora 홈도 공유하는** `%USERPROFILE%\.theora\secrets` 전체가 지워진다. 계정 인증과 WebView2의 로그인 자료도 포함한다.

앱, 바로가기, 전용 사본과 앱의 Windows 등록은 항상 지운다. 설치 때 새로 준 프로필 읽기 권한은 거두고, 설치 때 만든 샌드박스 등록은 설명 후 관리자 승인을 받아 푼다. 등록을 풀면 다른 사용자도 이 PC에서 샌드박스를 다시 등록해야 한다. 승인을 거절하면 등록이 남는다. PC 전체용 Node.js와 Git, 공유 WebView2는 남긴다.

### 포함된 프로그램과 재배포

| 프로그램 | 선택 기준과 배포 조건 |
|---|---|
| [Node.js 24.24.0](https://nodejs.org/dist/v24.24.0/) | 기존 22.12.0 이상을 사용하고 낮으면 전용 사본을 둔다. MIT와 각 구성 요소의 고지를 포함한다. |
| [Git for Windows 2.56.1.windows.2](https://github.com/git-for-windows/git/tree/v2.56.1.windows.2) | 명령용 배포본 MinGit을 쓴다. 기존 Git은 [절대 경로 출력이 지원되는 2.31](https://github.com/git/git/blob/master/Documentation/RelNotes/2.31.0.adoc) 이상이면 사용하고 낮으면 전용 사본을 둔다. [GNU GPL 버전 2](https://www.gnu.org/licenses/old-licenses/gpl-2.0.html)에 따라 해당 Git 소스를 같은 배포 페이지의 `git-source.tar.gz`로 제공한다. |
| [Microsoft Edge WebView2 Evergreen 159.0.4402.55](https://learn.microsoft.com/microsoft-edge/webview2/concepts/distribution) | 설치된 런타임이 없을 때만 Microsoft 독립 실행형 설치 파일을 변경 없이 실행한다. Microsoft 사용 조건이 적용되며 설치 후 런타임은 자동 갱신될 수 있다. |
| [Theora용 샌드박스 srt](core/sandbox/srt-version.txt) | 지원 판이 있으면 사용한다. 없거나 판이 다르면 선택한 Node.js로 전용 폴더에 설치한다. Apache-2.0 원문과 함께 실행 모듈을 묶어 배포한다. |

설치 마법사에서 Microsoft 사용 조건을 확인하고 동의한다. WebView2에는 Microsoft Defender SmartScreen이 포함되며 사용자 정보를 수집해 Microsoft에 전송한다. [Microsoft 개인정보처리방침](https://aka.ms/privacy)과 [Edge 개인정보 보호 백서](https://learn.microsoft.com/en-us/microsoft-edge/privacy-whitepaper#smartscreen)에 자세한 설명이 있다. 구성 요소의 원문과 [배포 고지](installer/windows/NOTICE.txt)는 설치 폴더의 `licenses`에 있다. 설치 마법사는 [Inno Setup](https://jrsoftware.org/)으로 만든다.

### 설치 파일 빌드와 배포

Windows에서 아래 웹 빌드까지 마친 뒤 저장소 맨 위에서 `./installer/windows/build.ps1 -Version 0.1.0`을 실행한다. [빌드 스크립트](installer/windows/build.ps1)가 필요한 파일을 내려받아 SHA-256으로 검증하고 [설치 스크립트](installer/windows/theora.iss)를 컴파일한다. 출력은 `.theora\setup\Theora-0.1.0-x64.exe`다. srt 판을 바꿀 때는 배포 파일 확인값과 [실행 모듈 목록](installer/windows/srt-lock.json)을 함께 갱신한다.

[설치·배포 자동 검사](.github/workflows/installer.yml)는 `vX.Y.Z` 태그에서 실행한다. 각 자리는 앞에 0을 붙이지 않은 0~65535의 정수다. 예를 들어 `v0.1.0`은 앱 판 0.1.0과 Windows 파일 판 0.1.0.0을 만든다. 새 Windows 실행기에서 [설치 동작 시험](installer/windows/test.ps1)을 통과한 파일과 Git 소스만 같은 태그의 GitHub Release에 올린다. 수동 실행과 설치·앱·도구 선택·등록 관련 변경 요청에서도 같은 빌드와 시험을 하되 공개하지 않는다. 대용량 다운로드와 프로필 권한 처리 시간이 들어 일반 변경 요청 전체에는 넣지 않는다. 이 시험은 실제로 PC 설정과 계정 자료를 변경하므로 개인 PC에서는 실행하지 않는다.

## 빌드와 검사

Go와 Node.js가 필요하다.

### 샌드박스 설치

Theora용 srt 포크를 쓴다. 저장소 맨 위에서 운영체제에 맞는 명령을 실행한다. [지원 판 번호](core/sandbox/srt-version.txt)를 읽어 [배포 파일](https://github.com/almightie0214/sandbox-runtime/releases)을 먼저 내려받고 그 파일로 설치한다.

**Windows PowerShell**

```powershell
$version = (Get-Content -Raw core/sandbox/srt-version.txt).Trim()
$file = "almightie0214-sandbox-runtime-$version.tgz"
$archive = Join-Path $env:TEMP $file
Invoke-WebRequest -Uri "https://github.com/almightie0214/sandbox-runtime/releases/download/v$version/$file" -OutFile $archive -ErrorAction Stop
npm.cmd install -g $archive
```

**Linux**

```sh
version=$(cat core/sandbox/srt-version.txt)
file="almightie0214-sandbox-runtime-$version.tgz"
archive=$(mktemp -d)/"$file"
curl -fLsS "https://github.com/almightie0214/sandbox-runtime/releases/download/v$version/$file" -o "$archive" &&
  npm install -g "$archive"
```

Windows에서는 설치 뒤 `theora-srt windows-install --allow-loopback`을 한 번 실행한다(관리자 승인 필요).
Windows에서 포크를 올린 뒤 샌드박스를 시작할 때 다시 설치하라는 안내가 나오면 `theora-srt windows-install --allow-loopback --force`를 실행한다.

Linux에서는 bubblewrap 0.5.0 이상과 socat이 필요하다.

Windows에서는 엔진을 교체하기 전에 포크를 먼저 설치한다. 권한 변경 버튼을 누르면 서버를 실행한 `theora.exe` 또는 `theora-app.exe`가 관리자 승인을 요청한다. 서명 없는 빌드는 게시자를 알 수 없다고 표시될 수 있다. 승인 전에 실행 파일 위치와 대상 경로를 확인한다. 실행 인자와 권리 범위는 [권한 변경 설명](docs/재설계-코어-인터페이스.md#대화-권한과-턴-되돌리기)에 있다. 다른 프로그램이 바꿀 수 없는 위치의 신뢰할 수 있는 실행 파일을 사용한다. 드라이브 맨 위에는 권한 변경 버튼이 없다. 새 폴더가 필요하면 그 폴더 자체를 작업 폴더(`dir`)로 지정해 다시 실행한다. 쓰기 요청을 허락하면 Theora가 그 폴더를 만든다.

Linux에서는 `ripgrep`도 설치한다. Ubuntu 24.04 이상은 AppArmor가 비특권 user namespace를 막고, bwrap 프로필(`bwrap-userns-restrict`)이 샌드박스 안의 권한을 빼서 srt가 시작하지 못한다. 다음 두 가지를 풀어야 한다(CI도 같게 한다).

```sh
sudo sysctl -w kernel.apparmor_restrict_unprivileged_userns=0
sudo apparmor_parser -R /etc/apparmor.d/bwrap-userns-restrict
```

둘 다 재부팅하면 돌아온다. 계속 쓰려면 sysctl 설정 파일과 `/etc/apparmor.d/disable/`에 남긴다.

```powershell
npm --prefix web ci
npm --prefix web run build
go build ./...
go vet ./...
go run ./cmd/structurecheck -root .
go test -count=1 -timeout=0 ./...
```

## Windows 데스크톱 앱

64비트 Windows에서 WebView2 런타임과 위의 샌드박스를 준비한다. WebView2가 없다면 [Microsoft 설치 페이지](https://developer.microsoft.com/microsoft-edge/webview2/)에서 Evergreen Runtime을 설치한다. PowerShell에서 저장소 맨 위를 기준으로 실행한다. 앱은 항상 실행 파일을 넣은 `bin`의 상위 폴더를 홈으로 쓴다. Windows 로그인과 알림 클릭으로 열 때도 같은 홈을 사용하도록 `THEORA_HOME`을 무시한다.

```powershell
npm --prefix web ci
npm --prefix web run build
$env:CGO_ENABLED = '0'
$appHome = Join-Path $PWD '.theora\desktop'
go build -o "$appHome\bin\theora-worker.exe" ./cmd/theora-worker
go build -ldflags '-H=windowsgui' -o "$appHome\bin\theora-app.exe" ./cmd/theora-app
& "$appHome\bin\theora-app.exe"
```

설치한 앱은 직접 실행하거나 Windows 로그인·알림으로 켜도 `127.0.0.1:7317`에서 콘솔을 시작한다. 다른 프로그램이 이 포트를 이미 사용 중이면 시작할 수 없는 원인을 앱에 표시한다. 같은 홈의 터미널 서버가 먼저 떠 있다면 그 서버가 사용 중인 포트로 연결한다. 앱 설치본에는 터미널용 `theora.exe`가 필요 없다. Windows 로그인 때 자동 실행은 기본으로 꺼져 있다. 자동 실행은 `bin` 아래의 실행 파일 경로를 사용한다.

로그인 주소에는 한 번만 쓸 수 있는 코드가 들어 있다. 다시 열려면 앱에서 브라우저 열기나 폰 접속을 다시 선택한다. 터미널에서 출력한 PC용 코드와 폰용 코드는 서로 다르다. 이미 사용한 주소를 다시 열 수 없으면 콘솔을 계속 켜 둔 채 같은 홈의 다른 터미널에서 `theora console link`를 실행한다. 첫 줄에 새 PC용 주소, 별도 줄에 Tailscale Serve 주소 뒤에 붙일 폰용 경로가 나온다. 로그인 쿠키가 있는 앱의 자료는 사용자 프로필의 `.theora/secrets/webview2` 아래 홈별 폴더에 둔다. 같은 콘솔의 파일 링크는 앱 안에서 열고 바깥 링크는 기본 브라우저에서 연다. Windows에서는 기본 브라우저와 탐색기 열기를 바탕 화면 셸에 맡기므로 앱을 끝내도 이 프로그램들은 계속 실행된다. 셸을 사용할 수 없으면 탐색기를 시작한 뒤 다시 시도한다.

창을 닫으면 화면만 사라진다. 알림 영역에서 다시 열거나 기본 브라우저로 접속할 수 있다. **끝내기**를 고르면 같은 홈의 터미널에서 시작한 Task도 멈추고 서버가 종료된다. 설정의 일반 탭에서 창을 닫을 때도 끝내도록 정할 수 있다. 멈춘 Task는 다시 켠 뒤 Task 목록에서 직접 실행한다.

일반 탭의 **콘솔 안내와 오류**에서 정리 진행과 완료 안내를 볼 수 있다. 오류에는 ‘오류’ 표시가 붙는다. 같은 탭에서 샌드박스를 다시 등록하거나 프로필 읽기를 허용할 수 있다. 폰에서 접속하려면 Tailscale Serve의 기본 HTTPS 주소가 `http://127.0.0.1:<콘솔 포트>`로 연결되게 설정한 뒤 앱에서 **폰 접속 QR 코드**를 누른다. 코드를 가진 사람은 이 PC에서 명령을 실행할 수 있다. 스캔한 뒤 닫는다. 브라우저에서 웹 알림도 켜면 같은 사건에 대해 앱과 브라우저가 각각 알림을 보낼 수 있다.

실행 파일 아이콘은 `web/public/icon-*.png`를 묶은 리소스다. 그림을 바꿀 때만 GNU Binutils의 `windres`를 준비하고 `powershell.exe -NoProfile -ExecutionPolicy Bypass -File cmd/theora-app/icon.ps1`을 실행한다. 스크립트가 `.theora/icon`에서 `windres -F pe-x86-64 -O coff -i theora.rc -o …\icon_windows_amd64.syso`를 실행한다. 다시 만든 리소스도 함께 커밋한다.

### Windows 앱 측정

앱의 `--port N`은 측정·시험 전용이다. `--port 0`을 주면 운영체제가 빈 포트를 배정한다. 이 인자는 Windows의 자동 시작이나 알림 클릭으로 실행할 때 저장하거나 전달하지 않는다. 동작 확인은 아래 예처럼 3회만 실행한다. 1,000회 반복 측정은 사용 중 누수가 의심될 때만 한다. 반복 측정은 끝날 때 앱도 정상 종료한다. **실제 홈과 사용자 프로필을 쓰지 않는다.** 시험용 폴더와 포트를 따로 정한다. 창을 계속 열어 두는 측정은 아래 인자에서 `--measure 3`을 `--observe 1m`으로 바꾸고, 측정을 마칠 때 알림 영역에서 끝낸다. 측정 기록에 로그인 주소를 적지 않는다. 측정은 창을 열고 닫으며 자원 사용량만 기록한다. 링크 확인은 따로 한다. 앱에서 첨부 파일을 눌러 로그인된 보조 창이 뜨는지, 바깥 링크와 MCP 로그인 최종 주소가 기본 브라우저로 가는지 확인한다.

```powershell
$root = Join-Path $PWD '.theora\window-check'
$bin = Join-Path $root 'home\bin'
$program = Join-Path $bin 'theora-app.exe'
New-Item -ItemType Directory -Force $bin | Out-Null
Copy-Item "$appHome\bin\theora-app.exe","$appHome\bin\theora-worker.exe" $bin
$env:USERPROFILE = $env:HOME = Join-Path $root 'profile'
New-Item -ItemType Directory -Force $env:USERPROFILE | Out-Null
Start-Process -FilePath $program -ArgumentList '--port 0 --measure 3' -Wait -RedirectStandardError "$root\measure.log"
```

`load`는 회차, 준비까지 걸린 밀리초, WebView2 프로세스 수와 전용 메모리 합계(바이트)다. `zero`는 회차와 창 및 WebView2 프로세스가 모두 사라질 때까지 걸린 밀리초다. `sample`은 회차, 앱 전용 메모리(바이트), 핸들 수, 고루틴 수, 가비지 수집 뒤 Go 힙(바이트)이다. `observe`는 앱 전용 메모리와 자바스크립트 사용량(바이트), 문서·노드·이벤트 처리기 수다. 여러 구간을 비교해 증가 폭이 줄고 일정 범위에 머무는지 확인한다. 끝나면 [저장 자료와 수명](docs/재설계-코어-인터페이스.md#저장-자료와-수명)에 따라 시험용 홈에 해당하는 등록만 지우고 측정 자료와 임시 폴더를 정리한다.

## 명령

터미널 명령의 홈은 `THEORA_HOME` 또는 실행 파일이 든 `<홈>\bin\`의 상위 폴더다. secrets는 `~/.theora/secrets`에 둔다.

```text
theora console [--port N] | console link | task add <file> [T-번호] | run <task-id> | status [task-id] | tell <task-id> <내용…> | login <provider> | models [provider]
```

콘솔은 이 PC의 `127.0.0.1`에서만 접속을 받는다. 기본 포트는 7317이다. 터미널에서 `theora console --port N`으로 포트를 지정할 수 있다. `N`은 0부터 65535까지의 십진수이며 0이면 빈 포트를 배정받는다.

`theora console`이 출력한 주소는 지난 세션을 정리하는 동안에도 열 수 있다. 머리줄에 ‘샌드박스 정리 중’이 보이는 동안 새 샌드박스가 필요한 명령은 기다린다. 콘솔 창에는 정리를 시작할 때 ‘지난 세션의 샌드박스 정리 중’을, 남은 것 없이 끝나면 ‘지난 세션의 샌드박스 정리 끝’을, 실패가 남으면 ‘지난 세션 정리 실패’와 원인을 출력한다.

Task 진행 화면에서 조각이 막히거나 오류가 나면 구현자의 보고를 읽을 수 있다. 조각을 눌러 명령 기록을 열고 실패한 명령을 펼치면 출력과 저장된 원문 경로를 볼 수 있다.

콘솔은 Ctrl-C로 끝내거나 창을 닫는다. Windows에서 이때 이미 진행 중인 샌드박스 쓰기 권한 조회와 회수는 계속된다. 콘솔이 강제로 끝나면 별도로 실행 중인 정리 프로세스가 남은 샌드박스의 쓰기 권한을 거두고 폴더를 지운다. 정리 프로세스가 시작되지 않거나 도중에 끝나도 콘솔은 계속 쓸 수 있다. 이 경우 콘솔이 표준 오류에 원인을 출력하고 강제 종료 뒤 정리는 다음 콘솔이 맡는다. 운영체제 종료나 전원 차단으로 정리가 끊겨도 다음 시작 때 이어서 처리한다. Windows에서 실행 파일을 교체할 때는 같은 파일을 쓰는 정리 프로세스(`theora.exe watch-console`)와 실행 중인 Task도 끝날 때까지 기다린다.
