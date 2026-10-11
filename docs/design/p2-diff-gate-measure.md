# affected 선택 결과 — p2-diff-gate / gate-file

## 수용 기준 정정의 출처

출처는 이 Task의 구현 대화에서 측정 완료 조건을 질문한 첫 `ask_user`에 대한
**Operator answer**다. 리뷰 입력에서도 정정 내용을 확인할 수 있도록 답변 원문을
아래에 기록한다.

> 설계 담당 정정(등록 spec 갱신됨): 이 Task에서는 gate 시간을 재지 않는다(gate 파일을 바꾸므로 자기 gate는 ./...). theora.gate.json을 설계 3절대로 바꾸고, 두 예시 입력(docs/core/OPERATOR-BRIEF.md 하나, core/store/runs.go 하나)을 go run ./cmd/affected에 넣은 출력 원문을 docs/design/p2-diff-gate-measure.md에 적는다. 실제 gate 시간 비교는 착륙 뒤 운영 세션이 run 기록으로 한다. 설계 파일은 Goal 브랜치에 있다(Design commit) — 네 worktree에서 읽으면 된다.

이 문서는 위의 명시적인 운영자 정정을 적용한 결과다. 최초 기록 당시에는
설계 정본에 이전 gate 시간 요구가 남아 있었지만, 이후 외부에서 병합된
설계 commit `0f1e97226b8ed14ab9d7173d4e82e82bcc7c6bdd`가
`docs/design/p2-diff-gate.md:58`의 Task 수용 기준을 같은 내용으로 갱신했다.
구현자는 이 Task의 허용 경로 밖인 설계 정본을 수정하지 않았다.

## 범위와 실행 조건

운영자 정정에 따라 이 Task에서는 gate 시간을 측정하지 않는다. 실제 gate 시간
비교는 착륙 뒤 운영 세션이 run 기록으로 수행한다. 이 Task 자체는
`theora.gate.json`을 변경하므로 설계 §2.1에 따라 테스트 대상이 `./...`이다.
아래 두 예시는 각각 **경로 하나만 stdin으로 전달한 선택 결과**이며, 이 Task의
전체 diff나 gate 실행 결과가 아니다. 예시 파일의 내용은 변경하지 않았다.

- 검사한 소스 기준: `e5fd9d03ccbba57aa5bf1e723a837fd10703ab1c`
  (이 Task의 base; `cmd/affected`는 변경하지 않음).
- 플랫폼: `windows/amd64`; Go: `go1.26.5`.
- 작업 디렉터리: 이 Task의 저장소 루트.
- 두 실행 모두 argv: `["go", "run", "./cmd/affected"]`.
- 자식 환경: 상속 환경에 `GOPROXY=off`, `GOSUMDB=off`, `GOFLAGS=`, `GOWORK=off`
  적용. 운영 상태나 네트워크를 사용하지 않았다.

run 도구에는 stdin 인자가 없어서 Go 검증 래퍼의 `exec.Command("go", "run",
"./cmd/affected")`와 `cmd.Stdin = strings.NewReader(input)`으로 입력했다.
래퍼 실행 명령은 `go run -overlay=theora.gate.json cmd/affected/main.go`였으며,
검증 중에만 허용된 두 파일을 overlay 매핑과 래퍼 소스로 사용했다:

```json
{"Replace":{"cmd/affected/main.go":"docs/design/p2-diff-gate-measure.md"}}
```

overlay는 래퍼 컴파일에만 적용했다. 자식 `go run ./cmd/affected`에는 overlay를
전달하지 않았으므로 실제 저장소의 명령을 실행했다. 검증 뒤 두 파일은 최종 gate
JSON과 이 문서로 교체했다. production Go 파일은 수정하지 않았다.

## 1. 문서만 변경한 예시

stdin은 `docs/core/OPERATOR-BRIEF.md` 한 줄과 끝의 LF다.
stdout은 다음 8줄(111 bytes)이며 stderr는 비어 있고 exit code는 0이다.

```text
./cmd/theora
./core/briefer
./core/config
./core/engine
./core/gitops
./core/graph
./core/release
./core/store
```

## 2. core/store 한 파일을 변경한 예시

stdin은 `core/store/runs.go` 한 줄과 끝의 LF다.
stdout은 다음 6줄(84 bytes)이며 stderr는 비어 있고 exit code는 0이다.

```text
./cmd/theora
./core/briefer
./core/engine
./core/policy
./core/release
./core/store
```

## 캡처 원문

다음은 두 자식 실행을 포함한 검증 래퍼의 출력 원문이다. 래퍼도 exit 0으로 끝났다.
패키지 테스트 시간이나 gate 경과 시간으로 해석하지 않는다.

```text
platform: windows/amd64
Go: go1.26.5
argv: ["go" "run" "./cmd/affected"]
stdin: "docs/core/OPERATOR-BRIEF.md\n"
stdout (111 bytes):
./cmd/theora
./core/briefer
./core/config
./core/engine
./core/gitops
./core/graph
./core/release
./core/store
stderr (0 bytes):
exit code: 0
argv: ["go" "run" "./cmd/affected"]
stdin: "core/store/runs.go\n"
stdout (84 bytes):
./cmd/theora
./core/briefer
./core/engine
./core/policy
./core/release
./core/store
stderr (0 bytes):
exit code: 0
```
