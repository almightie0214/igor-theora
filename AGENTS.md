# AGENTS.md — Theora 저장소 계약

이 저장소는 Theora 소스다. Go로 쓰고 Windows와 Linux에서 네이티브로 돈다. OS마다 다른 코드는 OS 전용 함수를 부르는 부분만 `_windows.go`·`_linux.go`로 나누고, 나머지는 공통 파일에 둔다. 지금은 새 코어로 깎아내는 중이다.

## 정본

- 모듈 사이의 약속: [docs/재설계-코어-인터페이스.md](docs/재설계-코어-인터페이스.md)
- 옛 기능이 어디로 가는지: [docs/재설계-기능-목록.md](docs/재설계-기능-목록.md)
- [저장 자료와 수명](docs/재설계-코어-인터페이스.md#저장-자료와-수명)이 파일·폴더·DB 행·git ref·srt 권한의 정본이다. 새 자료를 만들 때 표에 읽는 곳과 지우는 때를 함께 적는다. 읽는 곳을 적을 수 없는 자료는 저장하지 않는다. 표의 정리 동작이 실패하면 호출자나 콘솔에 남은 경로와 원인을 전달한다.
- 구조 수치의 정본은 `internal/structurecheck`다.

## 설치

샌드박스는 Theora용 srt 포크를 쓴다. [설치 명령](README.md#샌드박스-설치)을 저장소 맨 위에서 실행한다. [지원 판 번호](core/sandbox/srt-version.txt)를 읽어 배포 파일을 먼저 내려받은 뒤 로컬 파일로 설치한다. Windows에서는 설치 뒤 `theora-srt windows-install --allow-loopback`을 한 번 실행한다(관리자 승인 필요). Linux에서는 bubblewrap 0.5.0 이상과 socat이 필요하다.

## 검사

```text
go build ./...
go vet ./...
go run ./cmd/structurecheck -root .
deadcode ./cmd/theora ./cmd/theora-app ./cmd/theora-worker ./cmd/structurecheck ./installer/windows
go test -count=1 -timeout=0 ./...
```

- 위 deadcode 명령은 Windows용이다. Linux에서는 Windows 전용인 `./cmd/theora-app`과 `./installer/windows`를 뺀다.
- Windows 앱 동작은 [Windows 앱 측정](README.md#Windows-앱-측정)에 따라 몇 회만 실행해 확인한다. 1,000회 반복 측정은 사용 중 누수가 의심될 때만 한다. 완료 검사나 CI에 넣지 않는다. 시험용 홈의 `bin`에 실행 파일을 두고 별도 사용자 프로필을 사용한다. 콘솔과 앱 시험은 `--port 0`으로 `127.0.0.1`의 빈 포트를 배정받는다. 시험 뒤 알림 등록·기록과 알림 영역 설정을 정리한다.
- 작업 중에는 바뀐 패키지의 테스트만 돌린다. 끝낼 때 다섯 명령을 모두 돌린다. structurecheck는 hard 0, deadcode는 출력 0줄이어야 한다.
- 실제 srt를 띄우는 시험 이름은 `TestSRT`로 시작한다. 두 운영체제 모두 시험용 폴더·파일을 만들기 전에 `testdir.SRT(t)`를 한 번만 부른다. 병렬 시험은 `t.Parallel()` 뒤에 부르고, 부모가 자리를 잡았으면 하위 시험에서 다시 부르지 않는다. 어기면 오류 없이 멈출 수 있다.
- Windows srt는 사용자별로 권한 명령을 한 줄로 세운다. 측정한 PC에서는 기본 16개로 통과했지만 32개에서는 상태 조회가 포크의 기본 15초 제한에 걸렸다. 코어가 많은 기기에서도 이를 피하도록 4개·16개보다 빨랐던 8개로 동시 실행을 제한한다. 이 상한과 무진전 한도 1.5초인 시험의 순차 실행은 시험 실행 파일별로 적용되며 패키지끼리는 겹칠 수 있다.
- `core/sandbox`나 `core/taskloop`를 바꿨으면 `go test -count=1 -timeout=0 -run '^TestSRT' ./cmd/theora ./core/taskloop`도 돌린다. srt 샌드박스 안에서는 이 테스트가 “이 환경에서는 srt를 띄울 수 없다”라는 문구와 원래 오류를 남기고 실패한다. 결과를 그대로 보고한다.
- `web/`을 바꿨으면 `npm --prefix web run typecheck`, `npm --prefix web test`, `npm --prefix web run build`도 돌린다.
- 결과는 직접 실행한 것만 보고한다.

## 코드

- 호환 코드를 두지 않는다. 활성화 표식, 호환 분기, 옛 형식 읽기, DB 이관 코드가 모두 해당한다. 바꿀 때는 한 번에 바꾼다.
- 쓰지 않는 확장점과 구현이 하나뿐인 추상을 만들지 않는다. `cmd/theora`, `cmd/theora-app`, `cmd/theora-worker`, `cmd/structurecheck`, `installer/windows`에서 닿지 않는 코드는 지운다(위 deadcode 명령. 없으면 `go install golang.org/x/tools/cmd/deadcode@latest`).
- 의존 방향은 인터페이스 문서를 따른다. 예를 들어 store는 loop, conversation, theora만 쓰고, session·gate·sandbox·snapshot·permission은 DB를 모른다.
- 코드 주석은 영어로 쓴다.

## 테스트

- 동작 전체만 테스트한다. 동작은 사람이 Theora로 하는 일 하나, 또는 사람이 보는 결과 하나다. 예: 대화에 말을 보내면 답이 온다, 대화 셸 명령은 srt 샌드박스에서 돈다, 권한을 물으면 답에 따라 진행한다, Task가 검사를 통과해 착륙하고 push한다, 콘솔을 다시 켜면 지난 세션이 남긴 것이 없다, 계정 로그인과 로그아웃.
- 테스트는 사람이 쓰는 접점으로 들어가 접점에서 결과를 본다. 접점은 콘솔 HTTP API(SSE 포함), `theora` 명령과 Windows 앱, 모델 제공자와 주고받는 HTTP 형식, OS 쪽 결과(srt·git·파일)다. 대화 엔진 함수는 접점이 아니다(콘솔 API로 들어간다).
- 동작 안의 단계나 패키지 함수가 내놓는 중간 결과는 테스트하지 않는다. 외부 테스트 패키지(`package foo_test`)에서 부른다고 경계가 되지 않는다. 모듈 사이의 약속(docs/재설계-코어-인터페이스.md)은 설계의 경계이고 테스트의 경계가 아니다.
- 가짜는 접점 바깥에만 둔다. 모델은 가짜 HTTP 서버로, 실패는 폴더·파일·프로세스·git 상태를 미리 만들어 일으킨다. 충돌, 강제 종료, 모델 오류, 네트워크 실패 같은 드문 상황도 동작 테스트 안에서 일부러 만들어 확인한다. 테스트만 값을 넣는 공개 필드·인자·분기를 만들지 않는다.
- 예외는 입력 모양이 수십 가지인 판정 표 셋이다. 경로 권한 판정과 대화 셸 읽기 훅은 각각 실제 입구로 넣는 표 하나를 둔다. Windows Defender 탐지 해석에도 표 하나를 둔다.
- 테스트가 만든 것(파일, DB 행, git ref, srt 쓰기 권한)은 모두 지우는 때가 있다.
- 테스트의 양(개수·줄 수)으로 판단하지 않는다. 필요한 동작 테스트가 느리면 원인(고정 대기, 폴링, 테스트마다 되풀이하는 빌드·저장소 준비, 병렬 실행을 막는 전역 상태)을 고친다.
- 같은 동작을 이미 다른 테스트가 보면 새로 만들지 않고 그 테스트에 확인을 더한다.
- 옛 테스트가 새 약속과 맞지 않아 깨지면 고치지 말고 지운다.

## 결함

- 결함은 실제로 오는 입력과 상태(provider 응답, 사용자 입력, 저장된 자료, 동시 실행)에서 재현되는 것이다. 만들어낼 수만 있고 실제로는 오지 않는 입력은 결함이 아니다. 보안, 자료 손실, 신뢰 경계는 출처를 따지지 않는다.
- 결함을 고칠 때는 원인(깨진 가정, 규칙, 구조)과 그 원인이 있는 곳을 먼저 찾는다. 원인에서 나온 기준으로 같은 원인이 있는 자리를 모두 찾는다. 호출자와 형제 함수도 본다.
- 원인이 있는 한 곳에서 고쳐 찾은 자리가 함께 사라지게 하는 것을 먼저 고른다. 그럴 수 없으면 찾은 자리를 모두 함께 고친다. 보고된 입력만 막거나 특수 분기를 덧대는 수정은 해결이 아니다.
- 보고에는 원인, 찾은 자리, 각 자리의 처리를 적는다.

## 보호

- 사용자의 실제 Theora 홈 `I:\project\igor-theora\.theora\`, `~/.theora`(secrets 포함), provider 인증 파일은 읽기만 한다. 고치거나 지우지 않는다.
- 테스트에서는 `THEORA_HOME`이나 `Options.Home`에 기본적으로 저장소 `.theora\testdirs\` 아래의 임시 폴더를 준다. srt 샌드박스 안처럼 그곳에 보호 폴더를 만들 권한이 없으면 `internal/testdir`가 실행 계정의 프로필 Temp 아래 `theora-testdirs\`를 쓴다. secrets를 쓰는 테스트는 사용자 프로필도 같은 기준 위치 아래의 별도 임시 폴더에 격리한다.
- 두 `testdirs` 폴더는 `internal/testdir`만 쓴다. 테스트 프로세스는 자기 폴더를 쓰는 동안 그 안의 자기 잠금 파일을 쥐고, 다음 테스트 실행이 잠금이 풀린(끝났거나 죽은) 프로세스의 폴더와 잠금 파일을 지운다.
- provider 자격 증명을 샌드박스 안에 넣지 않는다.
- push하지 않는다.
- 임시 빌드·실험 자료는 저장소의 `.theora/` 아래에 둔다(git이 무시한다). `.theora/testdirs/`에는 두지 않는다.

## 문서와 커밋

- 문서, 커밋 메시지, 보고는 한국어로 쓴다. 커밋 제목은 "…을 추가함", "…을 지움"처럼 한 일을 적는다.
