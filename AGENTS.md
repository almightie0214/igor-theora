# AGENTS.md — Theora 저장소 계약

이 저장소는 Theora 소스다. Go로 쓰고 Windows 네이티브가 주 실행 환경이다. 지금은 새 코어로 깎아내는 중이다.

## 정본

- 모듈 사이의 약속: [docs/재설계-코어-인터페이스.md](docs/재설계-코어-인터페이스.md)
- 옛 기능이 어디로 가는지: [docs/재설계-기능-목록.md](docs/재설계-기능-목록.md)
- `docs/core/`, `docs/wiki/`, `docs/code-structure-policy.md`는 옛 구조를 설명한다. 따르지 않는다. 구조 수치의 정본은 `internal/structurecheck`다.

## 검사

```text
go build ./...
go vet ./...
go run ./cmd/structurecheck -root .
go test -count=1 ./...
```

- 작업 중에는 바뀐 패키지의 테스트만 돌린다. 끝낼 때 네 명령을 모두 돌리고, structurecheck는 hard 0이어야 한다.
- 결과는 직접 실행한 것만 보고한다.

## 코드

- 호환 코드를 두지 않는다. 활성화 표식, 호환 분기, 옛 형식 읽기, DB 이관 코드가 모두 해당한다. 바꿀 때는 한 번에 바꾼다.
- 쓰지 않는 확장점과 구현이 하나뿐인 추상을 만들지 않는다. `cmd/theora-run`, `cmd/theora-worker`, `cmd/structurecheck`에서 닿지 않는 코드는 지운다(`deadcode`로 확인).
- 의존 방향은 인터페이스 문서를 따른다. 예를 들어 store는 loop와 theora만 쓰고, session·gate·sandbox·snapshot은 DB를 모른다.
- 코드 주석은 영어로 쓴다.

## 테스트

- 경계에서만 테스트한다. Go는 외부 테스트 패키지(`package foo_test`)만 쓰고, 내부 함수 테스트는 만들지 않는다.
- 옛 테스트가 새 약속과 맞지 않아 깨지면 고치지 말고 지운다.

## 보호

- 사용자의 `~/.theora`(설정, secrets, DB)와 provider 인증 파일은 읽기만 한다. 고치거나 지우지 않는다.
- provider 자격 증명을 샌드박스 안에 넣지 않는다.
- push하지 않는다.

## 문서와 커밋

- 문서, 커밋 메시지, 보고는 한국어로 쓴다. 커밋 제목은 "…을 추가함", "…을 지움"처럼 한 일을 적는다.
