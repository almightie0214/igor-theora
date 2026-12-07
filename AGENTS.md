# AGENTS.md — Theora 저장소 계약

이 저장소는 Theora 소스다. Go로 쓰고 Windows와 Linux에서 네이티브로 돈다. OS마다 다른 코드는 OS 전용 함수를 부르는 부분만 `_windows.go`·`_linux.go`로 나누고, 나머지는 공통 파일에 둔다. 지금은 새 코어로 깎아내는 중이다.

## 정본

- 모듈 사이의 약속: [docs/재설계-코어-인터페이스.md](docs/재설계-코어-인터페이스.md)
- 옛 기능이 어디로 가는지: [docs/재설계-기능-목록.md](docs/재설계-기능-목록.md)
- 구조 수치의 정본은 `internal/structurecheck`다.

## 검사

```text
go build ./...
go vet ./...
go run ./cmd/structurecheck -root .
deadcode ./cmd/theora ./cmd/theora-worker ./cmd/structurecheck
go test -count=1 ./...
```

- 작업 중에는 바뀐 패키지의 테스트만 돌린다. 끝낼 때 다섯 명령을 모두 돌린다. structurecheck는 hard 0, deadcode는 출력 0줄이어야 한다.
- `core/sandbox`나 `core/taskloop`를 바꿨으면 `go test -count=1 -run 'TestSRT|TestTaskWithSRT' ./core/sandbox ./core/taskloop`도 돌린다. srt 샌드박스 안에서는 이 테스트가 srt를 띄우지 못하므로, 돌리지 못했으면 그렇다고 보고한다.
- `web/`을 바꿨으면 `npm --prefix web run typecheck`, `npm --prefix web test`, `npm --prefix web run build`도 돌린다.
- 결과는 직접 실행한 것만 보고한다.

## 코드

- 호환 코드를 두지 않는다. 활성화 표식, 호환 분기, 옛 형식 읽기, DB 이관 코드가 모두 해당한다. 바꿀 때는 한 번에 바꾼다.
- 쓰지 않는 확장점과 구현이 하나뿐인 추상을 만들지 않는다. `cmd/theora`, `cmd/theora-worker`, `cmd/structurecheck`에서 닿지 않는 코드는 지운다(위 deadcode 명령. 없으면 `go install golang.org/x/tools/cmd/deadcode@latest`).
- 의존 방향은 인터페이스 문서를 따른다. 예를 들어 store는 loop, conversation, theora만 쓰고, session·gate·sandbox·snapshot·permission은 DB를 모른다.
- 코드 주석은 영어로 쓴다.

## 테스트

- 경계에서만 테스트한다. Go는 외부 테스트 패키지(`package foo_test`)만 쓰고, 내부 함수 테스트는 만들지 않는다.
- 옛 테스트가 새 약속과 맞지 않아 깨지면 고치지 말고 지운다.

## 결함

- 결함은 실제로 오는 입력과 상태(provider 응답, 사용자 입력, 저장된 자료, 동시 실행)에서 재현되는 것이다. 만들어낼 수만 있고 실제로는 오지 않는 입력은 결함이 아니다. 보안, 자료 손실, 신뢰 경계는 출처를 따지지 않는다.
- 결함을 고칠 때는 원인(깨진 가정, 규칙, 구조)과 그 원인이 있는 곳을 먼저 찾는다. 원인에서 나온 기준으로 같은 원인이 있는 자리를 모두 찾는다. 호출자와 형제 함수도 본다.
- 원인이 있는 한 곳에서 고쳐 찾은 자리가 함께 사라지게 하는 것을 먼저 고른다. 그럴 수 없으면 찾은 자리를 모두 함께 고친다. 보고된 입력만 막거나 특수 분기를 덧대는 수정은 해결이 아니다.
- 보고에는 원인, 찾은 자리, 각 자리의 처리를 적는다.

## 보호

- 사용자의 실제 Theora 홈 `I:\project\igor-theora\.theora\`, `~/.theora`(secrets 포함), provider 인증 파일은 읽기만 한다. 고치거나 지우지 않는다.
- 테스트에서는 `THEORA_HOME`이나 `Options.Home`에 기본적으로 저장소 `.theora\` 아래의 임시 폴더를 준다. srt 샌드박스 안처럼 그곳에 보호 폴더를 만들 권한이 없으면 `internal/testdir`가 실행 계정의 프로필 Temp를 쓴다. secrets를 쓰는 테스트는 사용자 프로필도 같은 기준 위치 아래의 별도 임시 폴더에 격리한다.
- provider 자격 증명을 샌드박스 안에 넣지 않는다.
- push하지 않는다.
- 임시 빌드·실험 자료는 저장소의 `.theora/` 아래에 둔다(git이 무시한다).

## 문서와 커밋

- 문서, 커밋 메시지, 보고는 한국어로 쓴다. 커밋 제목은 "…을 추가함", "…을 지움"처럼 한 일을 적는다.
