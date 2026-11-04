---
description: 후보 전용 검사(Task checks·2a 회귀 쌍)가 gate 앞 review 단계에서 도는 구조와 증거 전달, 직접 go test gate의 이전 round 통과 패키지 재사용, 테스트 캐시 gate의 영향, 테스트 단일 소유 원칙
---

# 후보 전용 검사와 gate 재사용 (`review-before-gate`, `gate-test-once`)

설계 문서 `docs/design/review-before-gate.md`·`docs/design/gate-test-once.md`는 저장소에 없어 읽지 못했다(결과는 코드와 `docs/core/DESIGN.md`에서 확인했다), 정본은 `docs/core/DESIGN.md` §4.2·§6·§7과 `docs/core/design/06-gate.md`, `docs/core/TESTS.md`다. 검사 정의 전반은 [[gate-and-quality-rules]]에, 단계 흐름은 [[task-lifecycle]]에 있다. 이 위키는 테스트를 실행하지 않았고 설계가 약속한 시간 절감은 확인하지 못했다.

## 한 round의 순서와 이유

round는 capture → review → gate → merge 순서다(`roundStages`, `core/engine/round_stages.go`). review 단계가 먼저 **후보 전용 검사**를 돌리고, 통과했을 때만 reviewer를 부르며, 프로젝트 gate는 review PASS 뒤에만 돈다.

- **무엇을 하려는가.** 긴 전체 테스트(gate)보다 싼 독립 검토를 앞에 두어, 리뷰어가 거절할 후보에 gate 시간을 쓰지 않는다. 거절된 round에서는 gate run이 생기지 않는다. `TestTaskAttempt`의 `ReviewRejectionThenPass` 입력(`caseReviewRejectionThenPass`, `core/engine/contract_rounds_test.go`)이 gate가 round 2에서 성공한 하나뿐이라고 단언한다.
- **후보 전용 검사란.** 후보에서만 의미가 있는 반복·범위 검사다: submit 2a 항목의 `[base]`(기대 실패)·`[candidate]` 쌍을 먼저, 이어서 Task `checks`(`a.task.Checks`). 프로젝트 gate의 전체 검사는 여기에 중복해 넣지 않는다.
- **정의가 없어도 돈다.** gate 정의가 부재해도 후보 검사는 실행되고 프로젝트 gate만 생략된다(통과가 아니다). `captureForRound`가 capture 결과에 `gate: "absent"`를 남기고 `roundGate`는 gate run을 만들지 않는다.
- **구현자는 직접 돌릴 필요가 없다.** 반복·전체 범위 검사는 구현자 `run`이 거부해도([[implementer-commands]]의 "구현자 run의 `go test` 정책") Task `checks`에 둘 수 있고, 엔진이 review에서 적힌 그대로 실행한다. 설계자 스킬 `roles/designer/skills/draft.md`와 검토자 계약 `roles/reviewer/agent.md`가 같은 전제를 쓴다.

## review 단계의 후보 검사 (`core/engine/checks_stage.go`)

`reviewRound`가 `runCandidateChecks`를 부른 뒤에만 `review`(모델)를 부른다.

1. **준비.** `candidateChecksKey`가 Task checks·정렬한 2a 쌍·base를 해시한 `checks_key`를 만든다. `checkOptions`가 base 정의를 `loadGate`로 읽어 정의 `timeout`을 후보 검사의 전체 제한으로 쓴다. 정의가 없거나 파싱 오류(`gateDefinitionError`)면 실행기 기본값이 남고 정의 검증은 프로젝트 gate가 맡는다. Git 읽기 같은 다른 오류는 그대로 전달된다. run 임시 폴더(`TMP`·`TEMP`·`TMPDIR`)는 `runTemp(runID, "checks")`다.
2. **실행.** `gateBaseCommands`(`run_temp.go`)가 2a 쌍의 base 쪽을 위한 별도 worktree를 만들고(`BaseCheckCommit`), 이어 Task checks를 `Deps.Gate.Run`으로 후보 worktree에서 gate와 같은 실행기·환경 허용 목록·무출력·출력 한도로 돌린다. 명령이 하나도 없으면 통과로 본다. 출력은 `gate.Summary`가 gate와 같은 모양으로 만들고 `tool_result` 이벤트로 review run에 쌓인다.
3. **오류를 버리지 않는다.** `runCandidateChecks`의 `defer`가 준비·실행·정리 오류를 모두 `candidateChecks.Output`(`gate.Summary`)에 기록한다. 준비 단계 실패도 원인이 요약에 남는다 (교훈 L54.0, [[review-lessons]]).
4. **실패하면 reviewer 없이 끝난다.** 실패는 `agent.RunError{Failure: gate_failed}`다. `reviewRound`가 `a.gateOutput = checkSummary(checks)`를 두므로 `attempt.go`의 round 루프는 프로젝트 gate 실패와 같은 방식으로 `agent.BuildRoundMessage(a.round, a.gateOutput, nil)`을 같은 implementer 대화에 보낸다. 컨텍스트가 취소됐으면 취소 오류가 우선한다. 후보 검사가 실패한 round에서는 reviewer도 프로젝트 gate도 호출되지 않는다.
5. **증거를 review 결과에 묶는다.** `checksStageResult`가 review run 결과에 `candidate_checks{checks_key, commands[{argv, exit_code, output_event, label, expect_failure…}], output}`를 넣는다. reviewer packet의 `Candidate checks:` 절(`reviewPacket`의 `ChecksSummary`, 렌더링은 `core/agent/packet.go`)이 이 출력이다. 검사가 없으면 "없음" 줄이 나가며 통과로 읽지 않는다. 프로젝트 gate 결과는 review 뒤에 생기므로 reviewer packet에 없다.

### 같은 증거를 읽는 곳

- **재사용 판정**: `reviewEvidence(runs, candidate)`는 그 후보의 마지막 성공 review run 결과를 읽는다. 병합 tree gate 실패 뒤 capture가 무변경이면(`unchangedMergedCapture`) `reviewPassedCandidate`가 verdict `pass`·보조물 digest·`checks_key`가 모두 현재와 같고 그 후보의 후보 gate도 성공했을 때만 review·gate를 건너뛰고 merge로 간다(`skipped: checks_review_unchanged_after_merged_gate`). 입력이 하나라도 다르면 다시 돈다. 같은 후보에서 검사 입력(예: Task checks, 2a 항목, base)이 바뀌면 후보 검사와 review가 다시 돈다 (`checkUnchangedChecks`).
- **심판(grade)**: `gradePacket`(`core/engine/grade.go`)은 새 검사를 돌리지 않고 같은 후보의 성공한 review 결과에서 `a.checks`를 복원한다 (교훈 L54.1).
- **advisor**: `advisorOutput`(`core/engine/advisor_output.go`)은 실패 advisor가 `gate-<run>-<n>` 원문을 읽을 때 같은 Task·attempt의 종료된 루트 `gate` **또는 `review`** run을 허용한다. 이전 round의 후보 검사 실패 출력이 review run에 있기 때문이다. parent·finished 검사와 `Store.ToolOutput`의 gate 모양 검증은 그대로다 (교훈 L54.2).

## 이전 round 통과 패키지 재사용 (`core/engine/gate_skip.go`)

프로젝트 gate의 테스트 명령은 직접 `go test` 하나이고 래퍼 `cmd/gatetest`는 없다(`theora.gate.json`은 build → vet → `structurecheck` → `go test {affected} -timeout=45m` → `uicheck`, 전체 timeout 60m). 래퍼가 있으면 `gateSkipDefinition`이 "직접 `go test` 한 개"를 인정하지 않아 재사용이 꺼졌다. 구조 검사를 테스트 앞에 둔 것도 같은 이유의 순서다.

- `gateSkipDefinition(commands)`: 정의에 `go test` 명령이 정확히 하나이고 `{affected}`가 정확히 한 번, 그 자리가 그 `go test` 안에 있을 때만 참이다. 앞 명령이 실패하면 뒤 검사가 돌지 않아 한 출력으로 전체 통과를 판단할 수 없기 때문이다.
- `priorGate`는 직전 후보 gate의 run id·base·candidate·report를 프로세스 메모리에만 둔다(DB에 쓰지 않는다). 재시작·새 attempt·reset에서는 기억 없이 시작한다. `runGate`(`core/engine/gate_run.go`)가 후보 gate이고 후보가 base와 다를 때만 `candidateGateReport`로 기억을 갱신한다. 이제 후보 검사가 gate 밖이므로 gate의 보고서에는 선택기(`affected` 사용 시 첫 명령)와 정의 명령만 있고, `candidateGateReport`는 selector 유무만으로 시작 위치를 정한다(예전의 앞 검사 수 인자는 지워졌다, L105.2).
- `gateSkipInput`: base가 같고 직전 후보 이후 변경이 모두 `.go`이며 `lastCompleteGoTest`가 완전한 결과(skipped·출력 잘림·`[build failed]`·`[setup failed]`·`panic:`·`test timed out` 없음)를 줄 때만 증분 선택이 가능하다. 아니면 attempt 전체 diff를 쓴다.
- `gateSkipPlan`: `ok <import path> <초>s` 줄이 있는 패키지만 통과로 인정하고, 직전 affected 중 통과하지 않았거나 결과가 없는 패키지는 이번 선택에 더한다. 바뀐 패키지와 역의존은 selector(`cmd/affected`)가 이미 고르므로 과거 통과가 현재 diff 선택을 이기지 못한다.
- 실제로 빠진 통과 패키지가 있을 때만 `gateSkipped`가 `skipped:{gate_run,packages,diff}`를 만들고 요약 첫 줄에 `skipped N packages passed in gate run <id>: …`을 넣어 로그가 생략 근거를 본다. 병합 tree gate와 무변경 fix gate는 이 기억을 읽거나 바꾸지 않는다.

예전에는 같은 후보의 Task checks 중 포함 관계가 확정되는 Go 검사를 gate의 전체 Go 검사에 편입해 한 번만 돌리는 규칙(`gate_checks.go`, `combined_checks`)이 있었다. 후보 검사가 gate 앞 review 단계로 옮겨 가며 이 편입 코드와 gate 결과의 `combined_checks`는 코드에 없다(`core/engine`에서 `combinedGateChecks`·`planGateChecks`·`combined_checks`를 검색해 결과가 없음을 확인했다). gate 결과의 `checks_key`는 후보 gate에만 남는다.

## gate에 `-count=1`이 없을 때 (`gate-test-cache`)

이 저장소의 gate는 `go test {affected} -timeout=45m`로 `-count=1`을 쓰지 않아 Go 테스트 캐시를 쓸 수 있다.

- **재사용은 그대로 작동한다.** `gateSkipDefinition`은 `go test` 한 개·`{affected}` 한 번만 보므로 `-count=1` 유무와 무관하다. `caseRepositoryGateDefinition`(`core/engine/contract_gate_repository_test.go`)이 실제 `theora.gate.json`의 명령 다섯 개와 `gateSkipDefinition` 참을 고정한다.
- **Task checks는 gate와 무관하다.** 후보 검사는 gate 명령과 합쳐지지 않고 원래 argv로 review 단계에서 따로 실행되므로 gate의 `-count=1` 여부가 후보 검사의 충족에 영향이 없다.
- **캐시 적중 줄의 해석(확인하지 못함).** `passedGatePackages`는 `ok <import path> <숫자>s` 모양의 줄만 통과로 읽는다(`gate_skip.go`). Go는 캐시 적중 때 시간 칸 대신 `(cached)`를 찍는 것으로 알려져 있는데, 그 줄이 통과로 인정되는지 다루는 테스트는 `core/engine`에 없고 이 위키는 실행해 보지 않았다. 코드만 읽으면 그런 줄의 패키지는 통과로 세어지지 않아 다음 round 선택에서 다시 포함되는 보수적 방향이다.
- **손으로 하는 재현은 여전히 `-count=1`.** 구현자 스킬 `roles/implementer/skills/gate-failure.md`는 실패한 테스트 하나를 다시 돌릴 때 캐시 결과를 피하라고 안내한다. 다만 구현자 `run`의 `go test`는 지금 `-count`를 허용하지 않는다([[implementer-commands]]의 "구현자 run의 `go test` 정책").

## 테스트 소유권

- **engine ↔ gitops.** `core/engine` 테스트는 `newFakeGit`·주입 `Gate`만 쓴다. 객체 형식·CRLF checkout·symlink·GC·프로세스 의미는 `core/gitops/smoke_test.go`의 `TestRepository`·`TestOwnedWorktree`·`TestCandidateCapture`·`TestMergeHead`·`TestTreeReads`·`TestLocalBranchAdvance`·`TestBuildChanged`가 한 번만 검사한다. 가짜/실제 이중 실행 계약은 없어졌다.
- **gitops 테스트의 실행 구조.** 실제 git을 소유하는 만큼 시간이 길어 기준 저장소를 한 번 만들어 복사하고 저장소 소유 단위로 병렬 실행한다. 환경 격리는 `TestMain`이 맡는다([[gitops-test-structure]]).
- **cmd/theora ↔ gitops.** origin 생성·unborn·object format 같은 git 상태 자체는 `core/gitops`(`TestRefPublication`)가 검사하고, `cmd/theora`는 `projectStub`·`readStub` 대역으로 자기 판단만 본다 ([[console-asset-package]]의 "git hosting 재검사 정리").
- **`os/exec` 허용 파일은 다섯 개다.** `core/agent/boundary_test.go`, `core/gate/process_test.go`, `core/gitops/smoke_test.go`, `cmd/theora/console_browser_test.go`, `cmd/theora/console/browser_test.go` (`core/policy/tests_test.go`의 `execAllowedFiles`). engine 예외는 제거됐다.
- **콘솔 시나리오.** Go 값이 필요 없는 화면 JS 시나리오는 `cmd/theora/console/`로 옮겨져 그 패키지 안에서 동시에 돈다(자리와 이유는 [[console-asset-package]]). `cmd/theora`에 남은 시나리오의 규칙은 `cmd/theora/browser_contract_test.go`, `console_table_contract_test.go`, `docs/core/TESTS.md` 머리말에 있다.

## 재발 방지 검사 (새 도구 없음)

- `TestGateDefinition`의 `RepositoryGateDefinition` 입력 `caseRepositoryGateDefinition`: 실제 `theora.gate.json`의 명령 다섯 개·`60m`을 고정하고 `gateSkipDefinition`이 참이어야 한다. `wrapped_test`는 `go run ./cmd/gatetest …`로 치환한 정의가 재사용 대상이 아님을 확인한다.
- `TestGateFeedback`(`contract_gate_feedback_test.go`): 두 후보 round의 선택·생략 근거와 새 Task check 패키지가 과거 통과로 생략되지 않음을 본다.
- `TestGateTaskChecks`(`contract_gate_affected_test.go`): `pass`·`check_failure`(reviewer·gate 호출 0회)·`gate_failure`(review PASS 뒤 gate 실행)·`absent`·`merged` 모드, 무변경 후보의 검사 입력 변경(`unchanged_*`), 정의의 `timeout` 전달(`timeout_valid/absent/invalid`, 정의 timeout 제거 변이는 실패했다고 교훈이 적는다), 재시작(`restart_*`)과 이전 결과·재사용 review 재시작 사례를 구별한다. review 행의 `candidate_checks`에 argv·exit code가, 후보 gate 행에 `checks_key`가 있고 병합 gate에는 없음을 본다.
- `TestAdjacentBaseCheck`: `add_error`가 준비 오류 원인의 저장을, `prepare_feedback`이 실제 다음 구현 요청과 두 review 결과를 단언한다 (L54.0).
- `TestAttemptAdvice`(`attempt_advice_test.go`)의 `failure_output_access` 표: round 1 review 실패 뒤 round 2 gate source가 review 출력을 읽는 사례와 review 경계 거부 행 (L54.2).
- `TestComparison`(`contracts_test.go`): 심판 packet의 `Candidate checks`가 후보의 마지막 성공 review 출력과 argv·exit 0으로 연결됨 (L54.1).
- `TestExecAllowedFiles`(`core/policy/tests_test.go`의 `checkExecFiles`, `source_contract_test.go`의 `checkEngineGit`): `core/engine/*_test.go`에서 `RepoGit`·`CommandGate`, `gate.Run`·`RunCommand`·`Start`·`StartPipe`·`StartDesktop`, `gitops.Repo`·`Open`·`InspectProject`·`CloneBoundary` 참조를 거부한다. 주입받은 gate의 `Run` 호출과 `gate.CommandResult` 같은 데이터 타입 사용은 허용한다.

현재 구현 안내(`docs/core/IMPLEMENTER-BRIEF.md`, `docs/core/REVIEW-PROTOCOL.md`, `roles/implementer/skills/engine-tests.md`)도 같은 원칙이다. 엔진 테스트는 주입 대역으로, 실제 Git은 gitops 스모크로 검증하며 구현자는 바꾼 범위만 집중 검사하고 전체·반복 검사는 엔진이 한다.

## 확인하지 못한 것

- 착륙 뒤 같은 source·명령·호스트의 단계별 시간과 겹친 gate 수 관찰은 운영자 몫이며 이 위키는 결과를 확인하지 못했다. 리뷰를 앞에 둔 순서가 실제로 gate 시간을 얼마나 줄였는지도 확인하지 못했다.
- 변경 전후 삭제·합침 대응표 전체는 각 Task의 제출 요약에 있었고 이 위키는 전수 대조하지 않았다.
- `docs/core/design/04-execution.md`·`12-roles.md`·`07-agent.md`의 후보 검사 문구는 전부 읽지는 않았고 `docs/core/DESIGN.md`와 역할 계약 몇 군데만 대조했다. 관련 교훈은 [[review-lessons]]에 있다.
