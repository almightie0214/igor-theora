---
description: gate 정의·실행 방식, 후보 검사와 프로젝트 gate와 병합 tree gate의 구분, affected 선택, 구조 검사기의 현재 구조
---

# Gate와 검사

병합에는 독립 리뷰 PASS와 검사 통과(또는 검사 정의 없음)가 모두 필요하다. 검사는 세 층이다. 어느 것이든 "정의 없음"은 통과가 아니라 검사 없음이다.

## 세 가지 검사

| 검사 | 언제 | 정의의 출처 | 실패하면 |
| --- | --- | --- | --- |
| 후보 검사(Task `checks` + base/candidate 회귀 검사) | review 단계에서 reviewer를 부르기 **전** | Goal 카드의 Task `checks`(최대 8 argv), 구현자가 `submit`에 선언한 `2a` 항목 | reviewer 없이 `gate_failed`, 출력이 다음 수정 round에 전달 |
| 프로젝트 gate | review PASS **뒤**, candidate에서 | attempt base의 `theora.gate.json` | `gate_failed`, 같은 대화의 수정 round |
| 병합 tree gate | 병합 직전 head와 후보를 합친 tree에서 | 병합 직전 head의 `theora.gate.json` | `merged_gate_failed`, 같은 Task의 수정 round |

- 자기 약화를 막기 위해 candidate gate는 후보가 고친 정의가 아니라 **attempt base**의 정의를 쓰고, 병합 tree gate는 병합 직전 head의 정의를 쓴다(`core/engine/stages.go`의 `loadGate`, `gate`). 정의 파일이 없으면 프로젝트 gate만 생략하고 후보 검사는 돈다(`roundGate`의 `gateAbsent`).
- 후보 검사 코드는 `core/engine/checks_stage.go`의 `runCandidateChecks`다. 회귀 검사는 base 쪽 worktree에서는 실패해야 하고(`ExpectFailure`, 라벨 `[base]`) candidate에서는 성공해야 한다(`gateBaseCommands`, `core/engine/run_temp.go`). 결과는 `candidateChecks`로 reviewer packet의 Candidate checks에 들어간다. 프로젝트 gate 결과는 review 뒤에 생기므로 reviewer packet에 없다.
- PASS 재사용: 같은 candidate에서 후보 검사 입력·보조물 digest가 같고 review도 통과했다면 다시 돌리지 않는다(`reviewPassedCandidate`).

## 정의: `theora.gate.json`

`core/config/gate.go`의 `ParseGate`가 읽는다: `commands`(argv 배열의 배열, 필수), 선택 `affected`(argv 하나)와 `timeout`(기본 30분). 모르는 키는 오류, 셸 해석 없음, `{affected}`가 있는데 `affected`가 없으면 오류다. 첫 실패에서 멈추고 timeout·취소 때 process tree 전체를 종료한다.

이 저장소의 gate(`theora.gate.json`)는 `go build ./...` → `go vet ./...` → `go run ./cmd/structurecheck -root .` → `go test {affected} -timeout=45m` → `go run ./cmd/theora uicheck`이고 timeout은 60분이다.

## 실행: `core/gate`

- `gate.Run(ctx, dir, commands, Options)`가 명령을 차례로 실행해 `Report`를 만든다. `Options`에는 timeout, idle timeout, 출력 한도(출력 스트림당 1MiB), 허용된 환경변수만 덮어쓰는 `Env`, `Affected`/`ChangedFiles`/`Packages`/`All`, `Observe` 진행 콜백이 있다.
- 자식 환경은 닫힌 이름 목록만 넘기고 비밀을 차단한다. Go 빌드 설정은 argv를 고치지 않고 `GOFLAGS`·`GOCACHE` 환경변수로 준다. Task 명령은 `gh` 설정과 Git 자격 도우미를 비운 환경(`task_env.go`)에서 돈다.
- 플랫폼 분기는 `process_unix.go`/`process_windows.go`/`process_other.go`와 `lowil_*.go`(Windows Low 토큰)에만 있다.
- 출력 요약(argv·exit·실패 발췌·`read_output` 참조)은 `core/gate/text.go`의 `Summary` 한 곳이 만든다.

## `{affected}` 선택

`cmd/affected`(`main.go`, `packages.go`)는 stdin의 변경 경로에서 영향받는 Go 패키지를 골라 출력한다. 변경 파일이 속한 패키지와 그 패키지를 import하는 패키지(역의존)를 포함하고, 전체가 바뀌면 `./...`를 출력한다. 결과가 비면 그 명령은 skipped다. selector 실패는 gate 실패다. 엔진은 같은 attempt에서 앞서 통과한 패키지가 후속 후보에서 영향이 없으면 건너뛰는 증분 계획을 갖는다(`core/engine/gate_skip.go`의 `gateSkipPlan`, 프로세스 메모리에만 두며 저장하지 않는다).

## 수동 실행

`theora gate [--all] --project <경로>`(`cmd/theora/gate.go`)는 현재 tree의 gate를 설정 파일 없이도 실행하고 명령별 argv·exit·stdout·stderr를 출력한다. 모두 통과하면 exit 0, 명령 실패는 1, 파일 없음은 `검사 없음`과 exit 0, 잘못된 형식은 2다. 파일 없음의 exit 0은 검사 통과 증거가 아니다.

## 구조 검사기

gate의 세 번째 명령이 `cmd/structurecheck`(구현은 `internal/structurecheck`)다. Go source의 logical line, cyclomatic complexity, nesting을 AST로 재고 production 600줄·테스트 900줄·함수 100줄·복잡도 15·중첩 4의 하드 상한과 `go/format` 일치를 판정한다. 규칙과 판정 우선순위는 [[개발-규칙과-문서]]에 있다.

## 로그와 확인

gate 명령 결과는 run의 `tool_result` 이벤트로 남고 진행 상황은 `runs.progress`에 갱신된다(`gateEvents`). 구현자는 `read_output`으로 잘린 출력을 읽는다([[에이전트-루프]]). 착륙 뒤 검사 통과를 실사용 확인으로 넓히지 않는다 — 운영 관찰은 [[개발-규칙과-문서]]의 확인 방법을 따른다.

흐름 속 위치는 [[Attempt-단계와-병합]]을 본다.
