# Igor Theora

[![CI](https://github.com/almightie0214/igor-theora/actions/workflows/ci.yml/badge.svg)](https://github.com/almightie0214/igor-theora/actions/workflows/ci.yml)

[English](README.en.md) · 한국어

Windows와 Linux에서 도는 LLM 코딩 에이전트 하네스다. 지금 코어를 다시 짓는 중이며, 이 문서는 그동안 짧게 둔다.

## 정본

- 모듈 사이의 약속: [docs/재설계-코어-인터페이스.md](docs/재설계-코어-인터페이스.md)
- 옛 기능이 어디로 가는지: [docs/재설계-기능-목록.md](docs/재설계-기능-목록.md)
- 저장소 규칙: [AGENTS.md](AGENTS.md)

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

Windows에서는 엔진을 교체하기 전에 포크를 먼저 설치한다. 권한 변경 버튼을 누르면 현재 콘솔과 같은 경로의 `theora.exe`가 관리자 승인을 요청한다. 서명 없는 빌드는 게시자를 알 수 없다고 표시될 수 있다. 승인 전에 실행 파일 위치와 대상 경로를 확인한다. 실행 인자와 권리 범위는 [권한 변경 설명](docs/재설계-코어-인터페이스.md#대화-권한과-턴-되돌리기)에 있다. 다른 프로그램이 바꿀 수 없는 위치의 신뢰할 수 있는 실행 파일을 사용한다. 드라이브 맨 위에는 권한 변경 버튼이 없다. 새 폴더가 필요하면 그 폴더 자체를 작업 폴더(`dir`)로 지정해 다시 실행한다. 쓰기 요청을 허락하면 Theora가 그 폴더를 만든다.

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

## 명령

홈은 `THEORA_HOME` 또는 실행 파일이 든 `<홈>\bin\`의 상위 폴더다. secrets는 `~/.theora/secrets`에 둔다.

```text
theora console [--addr IP:PORT] | task add <file> [T-번호] | run <task-id> | status [task-id] | tell <task-id> <내용…> | login <provider> | models [provider]
```

`theora console`이 출력한 주소는 지난 세션을 정리하는 동안에도 열 수 있다. 머리줄에 ‘샌드박스 정리 중’이 보이는 동안 새 샌드박스가 필요한 명령은 기다린다. 콘솔 창에는 정리를 시작할 때 ‘지난 세션의 샌드박스 정리 중’을, 남은 것 없이 끝나면 ‘지난 세션의 샌드박스 정리 끝’을, 실패가 남으면 ‘지난 세션 정리 실패’와 원인을 출력한다.

콘솔은 Ctrl-C로 끝내거나 창을 닫는다. Windows에서 이때 이미 진행 중인 샌드박스 쓰기 권한 조회와 회수는 계속된다. 콘솔이 강제로 끝나면 별도로 실행 중인 정리 프로세스가 남은 샌드박스의 쓰기 권한을 거두고 폴더를 지운다. 정리 프로세스가 시작되지 않거나 도중에 끝나도 콘솔은 계속 쓸 수 있다. 이 경우 콘솔이 표준 오류에 원인을 출력하고 강제 종료 뒤 정리는 다음 콘솔이 맡는다. 운영체제 종료나 전원 차단으로 정리가 끊겨도 다음 시작 때 이어서 처리한다. Windows에서 실행 파일을 교체할 때는 같은 파일을 쓰는 정리 프로세스(`theora.exe watch-console`)와 실행 중인 Task도 끝날 때까지 기다린다.
