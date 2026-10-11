# 바뀐 것과 관련된 패키지만 gate (p2-diff-gate)

이 파일이 이 Goal의 설계 정본이다.

## 0. 관측과 결정 (2026-10-11)

- gate는 Task submit·fix round·병합 tree gate(§17.22)·착륙(p2-goal-branch 4-3)마다 `theora.gate.json`의 전체 검사(`go build ./...`, `go vet ./...`, `go test ./... -count=1 -timeout=25m`, structurecheck)를 돈다. 2026-10-10 이후 gate run 119번, 평균 231초. 문서·콘솔만 바꾼 Task도 `core/engine` 테스트(한 번 300~640초, git 호출 약 22,000번)를 매번 돈다. Task 넷이 동시에 돌면 전체 gate가 겹쳐 git 프로세스가 80개 넘게 뜨고, 부하로 무관한 engine 테스트가 시간 초과·git exit 128로 번갈아 실패한다 (2026-10-11 하루에 needs_input 다섯 건이 이 이유).
- **결정 (사용자, 2026-10-11).** 전체 gate를 매번 돌리지 않는다. 기존 테스트는 이미 통과한 상태이고, 기존 동작을 바꾸면 그 테스트도 함께 고치므로, 바뀐 파일과 그것을 import하는 관련 패키지의 테스트만 돌린다. 착륙 gate는 p2-land-gate-switch의 `limits.land_gate=false`로 끈다. 문제가 늘면 다시 넓힌다.

## 1. 엔진: `affected` 명령과 `{affected}` 자리

1. **gate 파일.** `theora.gate.json`에 선택 키 `affected`(argv 하나)를 더한다. 명령의 인자에 `"{affected}"`가 있으면 엔진은 gate를 돌리기 전에 `affected` 명령을 대상 tree에서 실행하고, 그 출력 줄들(빈 줄 제외)로 그 인자 하나를 바꿔 끼운다. `affected` 키가 없으면 `{affected}`는 오류(`gate.json: {affected} without affected`)다. 키도 자리도 없으면 지금과 같다 (다른 프로젝트·기존 파일은 그대로 돈다).
2. **입력.** 엔진은 base..대상 commit에서 바뀐 경로 목록(`git diff --name-only <base> <commit>`, 이름 바뀜은 양쪽 경로)을 stdin에 한 줄씩 넣는다. base는 그 gate의 기준이다: Task gate는 그 attempt의 `base_commit`, 병합 tree gate는 Goal 브랜치 head(병합 직전), 착륙 gate(켜져 있을 때)는 main. 
3. **빈 결과.** 출력이 비면 `{affected}`가 든 명령은 실행하지 않고 gate 결과의 그 명령에 `"skipped":"no affected packages"`를 남긴다 (통과로 센다). 다른 명령은 그대로 돈다.
4. **사람의 `theora gate`.** `cmd/theora/gate.go`도 같은 규칙을 쓴다: 비교 기준은 `project.branch`의 upstream과 HEAD의 merge-base이고, 바뀐 경로는 그 기준..HEAD에 작업 트리의 미커밋 변경(추적·미추적)을 더한 것이다. `--all`을 주면 `{affected}`를 `./...`로 둔다. 리뷰 증거(REVIEW-PROTOCOL §2)용 사람 gate는 `--all`을 권한다(그 문서에 한 줄).
5. **기록.** gate run result에 `affected`(목록, 200개까지, 넘으면 개수)를 남긴다. 콘솔 로그의 gate 행에 "테스트 대상 N개 패키지"를 보인다.
6. **실패.** `affected` 명령이 실패하면(exit≠0) gate 실패이고 그 출력이 gate 출력에 들어간다 (전체로 넓혀 돌리지 않는다 — 조용한 대체는 하지 않는다).

## 2. Theora의 규칙: `cmd/affected`

Theora 저장소에 `cmd/affected`(Go 명령)를 둔다. stdin의 바뀐 경로를 읽어 테스트할 패키지를 `./core/store` 형식으로 한 줄씩 쓴다. 규칙은 기계적이다:

1. **전체로.** 바뀐 경로에 `go.mod`, `go.sum`, `theora.gate.json`, `cmd/affected/` 아래 파일이 있으면 `./...` 한 줄만 쓴다.
2. **파일 → 패키지.** 각 경로를 그 경로를 담은 가장 가까운 Go 패키지 디렉터리로 바꾼다 (`.go`가 아니어도 — `go:embed`된 콘솔 파일, testdata). 지워진 파일도 디렉터리로 판단한다.
3. **패키지 밖 파일.** 어느 패키지에도 들지 않는 경로(`docs/`, `roles/`, `theora.budget.json` 등)는, 저장소 안 각 패키지의 `_test.go`를 `go/parser`로 읽어 문자열 리터럴을 모은 뒤 다음 중 하나라도 맞는 패키지로 바꾼다: (a) 리터럴이 그 경로 또는 파일 이름과 같다, (b) `*`를 담은 리터럴이 그 파일 이름과 `path.Match`로 맞고 같은 파일에 그 경로의 상위 디렉터리 이름들이 모두 리터럴로 있다 (예: `core/store/store_test.go`의 `filepath.Join(..., "docs", "core", "design", "05-*.md")`가 `docs/core/design/05-storage.md`를 잡는다, `core/config`의 `"11-*.md"`도 같다), (c) 리터럴이 그 경로의 상위 디렉터리와 같다 (`"roles"`를 읽는 `core/agent`). 아무것도 맞지 않으면 테스트 대상이 없다.
4. **관련 패키지.** 2·3의 패키지를 import하는(테스트 import 포함, 전이적으로) 저장소 안 패키지를 모두 더한다 (`go list -deps -test -json ./...`로 역방향 그래프).
5. **언제나.** `.go` 파일이 하나라도 바뀌면 `./core/policy`를 더한다 (import 방향·줄 수·금지 어휘를 저장소 전체로 검사한다).
6. 결과는 정렬하고 중복을 없앤다.

## 3. Theora gate 파일

```json
{
  "affected": ["go", "run", "./cmd/affected"],
  "commands": [
    ["go", "build", "./..."],
    ["go", "vet", "./..."],
    ["go", "test", "{affected}", "-count=1", "-timeout=25m"],
    ["go", "run", "./cmd/structurecheck", "-root", "."]
  ],
  "timeout": "30m"
}
```

build·vet·structurecheck는 전체를 그대로 돈다 (합쳐 수십 초이며 모든 패키지의 컴파일·정적 오류를 잡는다). 줄이는 것은 테스트뿐이다. `{affected}`가 여러 줄이면 그 수만큼의 인자로 펼친다.

## 4. 위험과 되돌리기

- import 관계 밖의 결합(같은 파일을 다른 패키지 테스트가 실행 중에 읽는 경우 등)은 2-3 규칙(테스트가 경로를 언급)으로만 잡는다. 놓친 실패는 다음에 그 패키지를 건드리는 Task의 gate에서 드러난다.
- 착륙 gate도 꺼져 있으므로 main에서 전체 테스트가 도는 곳은 없다. 실패가 늘면 (a) `limits.land_gate=true`로 착륙 때 전체(또는 main..head의 affected) gate를 다시 켜거나, (b) gate 파일에서 `{affected}`를 `./...`로 되돌린다. 둘 다 설정·파일 한 줄이다.

## 5. Task (Goal `p2-diff-gate`)

설계는 이 파일이 정본이다. 테스트는 운영 `.theora/`와 네트워크를 쓰지 않는다. §3.1 상한은 `theora.budget.json`의 측정값으로 올린다. DESIGN §3.5의 딸린 변경을 적용한다. 문서 문장은 `docs/core/design/` 아래 해당 파일을 고친다 (gate는 `06-gate.md`, gate 파일 형식은 `16-phase2-first.md`의 §16.6이 있으면 그 파일).

1. **`gate-affected`** (약 120줄) — 1절. `config.Gate`의 `Affected`, `{affected}` 펼치기, 바뀐 경로를 stdin으로, 빈 결과의 skipped, 실패, result의 `affected`. 완료 조건 테스트: `TestGateAffectedExpands`, `TestGateAffectedEmptySkipsCommand`, `TestGateAffectedFailureFailsGate`, `TestGateWithoutAffectedUnchanged`, `TestGatePlaceholderWithoutAffectedRejected`, `TestE2EGateAffectedUsesAttemptBase`(Task gate는 attempt base, 병합 tree gate는 Goal head 기준), `TestGateCommandAffectedFromMergeBase`(미커밋 변경 포함), `TestGateCommandAllFlag`. 변경 허용 경로: `core/config/config.go`, `core/gate/gate.go`, `core/engine/stages.go`·`merge_gate.go`·`release.go`(gate 호출에 base 전달)와 그 테스트, `cmd/theora/gate.go`(1-4)와 그 테스트, `docs/core/REVIEW-PROTOCOL.md`(§2의 `--all` 한 줄), `cmd/theora`의 콘솔 로그 gate 행(필요하면, 한 줄), `docs/core/design/06-gate.md`·§16.6 파일. touches: `core/config/config.go`, `core/gate/gate.go`, `cmd/theora/gate.go`, `core/engine/stages.go`, `core/engine/merge_gate.go`, `core/engine/gate_affected_test.go`, `core/gate/affected_test.go`.
2. **`affected-cmd`** (약 150줄, 1과 독립) — 2절. 새 `cmd/affected`와 테스트(임시 모듈로 패키지·역방향 import·테스트의 경로 언급·`./...` 조건·`core/policy` 추가를 확인), `core/policy`가 새 명령 패키지를 허용하도록(import 방향 목록·패키지 수 등 필요한 것만). 완료 조건 테스트: `TestAffectedMapsFilesToPackages`, `TestAffectedAddsReverseImporters`, `TestAffectedMapsDocsByTestMentions`(정확한 경로·glob+디렉터리 이름·디렉터리, 이 저장소의 `05-storage.md`→`core/store`와 `11-config.md`→`core/config` 포함), `TestAffectedWholeRepoTriggers`, `TestAffectedAddsPolicyForGoChanges`, `TestAffectedEmptyForUnmentionedDocs`. 변경 허용 경로: `cmd/affected/`(새), `core/policy`의 허용 목록과 그 테스트, `theora.budget.json`. touches: `cmd/affected/`, `core/policy/`.
3. **`gate-file`** (deps `gate-affected`, `affected-cmd`, production 0줄) — 3절. `theora.gate.json`을 3절대로 바꾼다. 측정은 이 Task에서 gate 시간을 재지 않는다(이 Task는 gate 파일을 바꾸므로 자기 gate는 `./...`다). 대신 두 예시 입력 — 문서만 바뀐 경우(`docs/core/OPERATOR-BRIEF.md`)와 `core/store` 한 파일(`core/store/runs.go`) — 을 `go run ./cmd/affected`에 넣은 출력(패키지 목록) 원문을 `docs/design/p2-diff-gate-measure.md`에 적는다. 실제 gate 시간 비교는 착륙 뒤 운영 세션이 run 기록으로 한다 (2026-10-11 설계 담당 정정, needs_input run 2497). 변경 허용 경로: `theora.gate.json`, `docs/design/p2-diff-gate-measure.md`(새). touches: `theora.gate.json`, `docs/design/p2-diff-gate-measure.md`.

## 6. 활성화 순서 (2026-10-11 설계 담당 정정)

실행 중인 엔진은 gate를 돌리기 전에 후보 commit의 `theora.gate.json`을 읽는다. 이 Goal이 gate 파일에 `affected` 키를 넣으면, 아직 그 키를 모르는 엔진(이 Goal이 착륙하기 전의 main 빌드)이 이 Goal 자신의 gate에서 파일을 거부한다(sync-1 run 2590). 그래서 gate 파일 변경은 엔진 지원보다 늦게 활성화한다: 이 Goal은 엔진 지원(`gate-affected`)과 `cmd/affected`, 측정 문서만 착륙시키고 `theora.gate.json`은 main의 내용 그대로 둔다(sync-1이 충돌 해소 때 main 판으로 되돌린다). 착륙 뒤 엔진이 재빌드되면 운영 세션이 3절의 gate 파일을 PR로 main에 넣는다.
