---
description: 직접 go test gate가 이전 round 통과 패키지를 재사용하는 조건, -count=1 gate에서만 같은 후보 Task checks를 한 번의 Go 검사로 충족하는 규칙, 테스트 캐시 gate의 영향, 테스트 단일 소유 원칙
---

# gate 재사용과 같은 후보 검사 한 번 (`gate-test-once`)

설계는 `docs/design/gate-test-once.md`, 정본은 `docs/core/design/06-gate.md` §6.3·§6.4와 `docs/core/TESTS.md`다. 검사 정의 전반은 [[gate-and-quality-rules]]에, 단계 흐름은 [[task-lifecycle]]에 있다. 이 위키는 테스트를 실행하지 않았고 설계가 약속한 시간 절감은 확인하지 못했다(설계도 개선 후 시간이나 절감률을 약속하지 않는다).

## 무엇이 바뀌었나

1. **gate의 테스트 명령이 직접 `go test` 하나다.** `theora.gate.json`은 build → vet → `structurecheck` → `go test {affected} -timeout=45m` → `uicheck` 순서이고 전체 timeout은 `60m`이다. 래퍼 `cmd/gatetest`는 삭제됐고 `cmd/` 아래에는 `affected`·`structurecheck`·`theora`만 있다. 래퍼가 있으면 `gateSkipDefinition`이 "직접 `go test` 한 개"를 인정하지 않아 통과 패키지 재사용이 꺼졌기 때문이다. 구조 검사를 테스트 앞에 둔 것은 구조 실패가 긴 테스트 뒤에 발견되는 낭비를 없애려는 순서다. 이 명령의 `-count=1`은 `gate-test-cache`에서 빠졌고 그 영향은 아래 "gate에 `-count=1`이 없을 때"에 있다.
2. **같은 후보의 Task checks가 gate의 전체 Go 검사에 편입된다.** 의미상 포함이 확정되는 checks는 한 번의 실제 명령으로 충족하고, 원래 argv와 실제 명령·원문을 연결해 남긴다. 단 gate의 `go test`가 `-count=1`일 때만이며, 이 저장소의 현재 gate는 그렇지 않아 checks를 따로 실행한다.
3. **테스트는 검증 항목마다 한 곳이 소유한다.** engine 테스트는 실제 Git을 쓰지 않고 주입한 가짜 Git으로 조율·상태·오류 전달만 보며, 실제 Git 의미는 `core/gitops`가 단독 소유한다.

gate와 checks의 Go 명령은 argv를 다시 쓰지 않는다. 실행기의 환경 기본값(`gate.Environment`가 `GOFLAGS`가 없을 때 `-trimpath`를 넣음)이 컴파일 경로 독립을 맡으므로 계획(포함 관계·영향 패키지)과 실제 명령이 같은 argv다. 자세한 구조는 [[worktree-build-cache]]에 있다.

## 이전 round 통과 패키지 재사용 (`core/engine/gate_skip.go`)

- `gateSkipDefinition(commands)`: 정의에 `go test` 명령이 정확히 하나이고 `{affected}`가 정확히 한 번, 그 자리가 그 `go test` 안에 있을 때만 참이다. 앞 명령이 실패하면 뒤 검사가 돌지 않아 한 출력으로 전체 통과를 판단할 수 없기 때문이다.
- `priorGate`는 직전 후보 gate의 run id·base·candidate·report를 프로세스 메모리에만 둔다(DB에 쓰지 않는다). 재시작·새 attempt·reset에서는 기억 없이 시작한다. `runGate`(`core/engine/gate_run.go`)가 후보 gate이고 후보가 base와 다를 때만 기억을 갱신하며, 기억에는 gate 파일 명령 구간만 담는다. 앞의 `[base]`·`[candidate]` 검사 쌍과 뒤의 Task checks는 재사용 판정에서 제외된다.
- `gateSkipInput`: base가 같고 직전 후보 이후 변경이 모두 `.go`이며 `lastCompleteGoTest`가 완전한 결과(skipped·출력 잘림·`[build failed]`·`[setup failed]`·`panic:`·`test timed out` 없음)를 줄 때만 증분 선택이 가능하다. 아니면 attempt 전체 diff를 쓴다.
- `gateSkipPlan`: `ok <import path> <초>s` 줄이 있는 패키지만 통과로 인정하고, 직전 affected 중 통과하지 않았거나 결과가 없는 패키지는 이번 선택에 더한다. 바뀐 패키지와 역의존은 selector(`cmd/affected`)가 이미 고르므로 과거 통과가 현재 diff 선택을 이기지 못한다.
- 실제로 빠진 통과 패키지가 있을 때만 `gateSkipped`가 `skipped:{gate_run,packages,diff}`를 만들고 요약 첫 줄에 `skipped N packages passed in gate run <id>: …`을 넣어 리뷰어와 로그가 생략 근거를 본다. 병합 tree gate와 무변경 fix gate는 이 기억을 읽거나 바꾸지 않는다.

## 같은 후보의 Task checks 충족 (`core/engine/gate_checks.go`)

흐름: `runGate`가 후보 gate에서 `opts.Plan`에 `planGateChecks`를 걸고, selector 결과가 나오면 checks를 "편입"과 "별도 실행"으로 가른다. 실행 뒤 `finishCombinedChecks`가 충족을 판정하고 `combinedChecksText`가 리뷰어용 줄을, `stages.go`가 run result의 `combined_checks`(`gateCheckRecord{argv, output_event, fulfilled}`)를 기록한다.

편입 조건(전부 만족해야 하며 하나라도 확정하지 못하면 원래 argv를 별도 실행한다):

- 후보 gate이고 정의가 `gateSkipDefinition`을 만족하며, gate의 마지막 `go test`가 `-count=1`이고 `-run` 없이 전체를 돈다(`combinedGateChecks`의 `full.focused`·`full.uncached`). 이 저장소의 현재 `theora.gate.json`은 `-count=1`이 없어 이 조건을 만족하지 않는다(아래 절).
- check가 `parseGoCheck`로 해석된다: `go test`에 로컬 패키지 인자(`.`·`./...`·`./pkg`)와 `-count=1`·`-timeout`·`-run`만 허용하고 그 밖의 플래그·import 경로 직접 지정·파일 인자는 해석하지 않는다. 패키지를 생략하면 `.`이다. `-timeout`은 생략하면 Go 기본 `10m`으로 보므로 gate의 `45m`과 같은 값을 명시해야 편입된다.
- 선택 결과를 `selectedGoPackages`가 로컬 패키지·현재 module import path·`./pkg/...`로 정규화하고, 루트 module 하나로 확정되며 중첩 `go.mod`·`vendor`·`go.work`를 지나지 않는다(`singleGoModule`).
- 환경이 같다고 확정된다(`goDefaultsKnown`): `GOFLAGS`가 비어 있거나 실행기 기본값 `-trimpath` 그대로이고 `HOME`·`APPDATA`·`XDG_CONFIG_HOME`이 부모와 같으며 기본 사용자 설정 위치의 `go/env` 파일이 없다. 확인하지 못하면 합치지 않는다.

편입된 check의 패키지는 `opts.Packages`에 더해 이전 round의 무관한 통과와 만나도 선택에서 빠지지 않는다. 충족은 실제 명령이 exit 0이고 출력이 완전하며(`lastCompleteGoTest`) 요구 패키지마다 `ok`(또는 `[no test files]`) 줄이 있을 때만 참이다. 실패·시작 오류·잘린 출력은 충족이 아니고 그러면 gate가 실패한다. 원래 argv를 따로 실행한 것처럼 exit 결과를 만들지 않는다. `checks_key`로 checks 변경을 대조하는 기존 재검증과 회귀 입증용 `[base]`/`[candidate]` 쌍은 합치지 않는다. 정의가 없거나 병합 tree gate에는 이 합침을 적용하지 않는다.

## gate에 `-count=1`이 없을 때 (`gate-test-cache`)

이 저장소의 gate는 `go test {affected} -timeout=45m`로 `-count=1`을 쓰지 않아 Go 테스트 캐시를 쓸 수 있다. 설계 문서(`docs/design/gate-test-cache.md`)는 저장소에서 읽지 못했으므로 아래는 코드와 테스트에서 확인한 현재 동작이다.

- **재사용은 그대로 작동한다.** `gateSkipDefinition`은 `go test` 한 개·`{affected}` 한 번만 보므로 `-count=1` 유무와 무관하다. `caseRepositoryGateDefinition`(`core/engine/contract_gate_repository_test.go`)이 실제 `theora.gate.json`의 명령 다섯 개(`go test {affected} -timeout=45m` 포함)와 `gateSkipDefinition` 참을 고정하고, `caseRepositoryGateRounds`는 실행된 Go 명령이 `-timeout=45m`으로 끝나는 것을 본다.
- **Task checks 편입은 꺼진다.** `combinedGateChecks`는 gate 명령이 `-count=1`이 아니면 checks를 그대로 돌려주므로(`!full.uncached`), 후보에 `-count=1` Task check가 있어도 합쳐지지 않고 원래 argv로 따로 실행된다. `checkSeparateGateOptions`의 `cached` 사례가 gate 명령 1개 + checks 2개(총 3개)가 실행되고 `opts.Packages`에 아무것도 더해지지 않음을 확인한다. 편입이 필요한 사례를 검사하는 테스트는 `uncachedGateDefinition`으로 저장소 정의에 `-count=1`을 일부러 더한 정의를 쓴다(`new_check` 경계 등). 편입 쪽 사례들(`combinedChecksFixture`의 정의 등)은 처음부터 `-count=1`이 있는 테스트용 정의다.
- **`parseGoCheck`는 그대로다.** Task check의 `-count`는 값이 `1`일 때만 해석되고(`-count=2` 등은 별도 실행) gate 쪽 `-count=1` 요구도 바뀌지 않았다.
- **캐시 적중 줄의 해석(확인하지 못함).** `passedGatePackages`는 `ok <import path> <숫자>s` 모양의 줄만 통과로 읽는다(`core/engine/gate_skip.go`). Go는 캐시 적중 때 시간 칸 대신 `(cached)`를 찍는 것으로 알려져 있는데, 그 줄이 통과로 인정되는지 다루는 테스트는 `core/engine`에 없고 이 위키는 실행해 보지 않았다. 코드만 읽으면 그런 줄의 패키지는 통과로 세어지지 않아 다음 round 선택에서 다시 포함되는 보수적 방향이다.
- **손으로 하는 재현은 여전히 `-count=1`.** 구현자 스킬 `roles/implementer/skills/gate-failure.md`는 gate 순서를 `go test {affected} -timeout=45m`으로 적고, 실패한 테스트 하나를 다시 돌릴 때는 `go test ./<pkg> -run '^TestX$' -count=1`로 캐시 결과를 피하라고 한다.

## 테스트 소유권

- **engine ↔ gitops.** `core/engine` 테스트는 `newFakeGit`·주입 `Gate`만 쓴다. 객체 형식·CRLF checkout·symlink·GC·프로세스 의미는 `core/gitops/smoke_test.go`의 `TestRepository`·`TestOwnedWorktree`·`TestCandidateCapture`·`TestMergeHead`·`TestTreeReads`·`TestLocalBranchAdvance`·`TestBuildChanged`가 한 번만 검사한다. 가짜/실제 이중 실행 계약은 없어졌다. 삭제한 engine 쪽 검사의 고유 입력(committed/empty Salvage, 빈 `BaseTreeFiles`, 기대 head 불일치, dirty 병합 거부 뒤 보존 등)은 gitops의 기존 테스트에 합쳐졌다.
- **gitops 테스트의 실행 구조.** 실제 git을 소유하는 만큼 시간이 길어 기준 저장소를 한 번 만들어 복사하고 저장소 소유 단위로 병렬 실행한다. 환경 격리는 `TestMain`이 맡는다([[gitops-test-structure]]).
- **cmd/theora ↔ gitops.** origin 생성·unborn·object format 같은 git 상태 자체는 `core/gitops`(`TestRefPublication`)가 검사하고, `cmd/theora`는 `projectStub`·`readStub` 대역으로 자기 판단(어떤 상태에서 무엇을 부르거나 거부하는가)만 본다. 실제 저장소가 필요한 사례는 기준 저장소를 한 번 만들어 복사해 쓴다([[console-asset-package]]의 "git hosting 재검사 정리").
- **`os/exec` 허용 파일은 다섯 개다.** `core/agent/boundary_test.go`, `core/gate/process_test.go`, `core/gitops/smoke_test.go`, `cmd/theora/console_browser_test.go`, `cmd/theora/console/browser_test.go` (`core/policy/tests_test.go`의 `execAllowedFiles`). engine 예외는 제거됐다.
- **콘솔 시나리오.** Go 값이 필요 없는 화면 JS 시나리오는 `cmd/theora/console/`로 옮겨져 그 패키지 안에서 동시에 돈다(자리와 이유는 [[console-asset-package]]). 아래는 `cmd/theora`에 남은 시나리오의 규칙이다. 정적 시나리오는 한 번 펼친 불변 자산 `consoleReadRoot`를 읽고, 서버·DB·HOME·DOM·storage 격리는 기존 fixture와 개별 Node 프로세스가 맡는다. 파일을 쓰는 사례(언어·모듈·HTML 교체, worker·restart, 동적 스크립트, 사본 격리 검증)만 `consoleModuleDir`의 독립 사본을 쓴다 (`cmd/theora/browser_contract_test.go`, `console_table_contract_test.go`, `docs/core/TESTS.md` 머리말). 발견한 시나리오와 명시 파일 목록의 중복 등록은 실행 전에 거부된다. 일반 시나리오는 한 소유 진입점에서 한 번 돌고 서버 매개변수가 필요한 작은 사례만 따로 돈다.

## 재발 방지 검사 (새 도구 없음)

- `TestGateDefinition`의 `RepositoryGateDefinition` 입력 `caseRepositoryGateDefinition`(`core/engine/contracts_test.go`, `contract_gate_repository_test.go`): 실제 `theora.gate.json`의 명령 다섯 개(테스트는 `go test {affected} -timeout=45m`)·`60m`을 고정하고 `gateSkipDefinition`이 참이어야 한다. `wrapped_test`는 `go run ./cmd/gatetest …`로 치환한 정의가 재사용 대상이 아님을 확인한다.
- `TestGateFeedback`: 두 후보 round의 선택·생략 근거와 새 Task check 패키지가 과거 통과로 생략되지 않음을 본다.
- `TestGateTaskChecks`(`contract_gate_affected_test.go`, `contract_gate_checks_test.go`, `contract_gate_module_test.go`): 포함 검사 1회, 추가 패키지 편입, 다른 옵션·`GOFLAGS`·module 경계의 별도 실행, 실패·불완전 출력의 비승격, 재시작·무변경 후보·reviewer 전달·`checks_key`를 구별한다.
- `TestExecAllowedFiles`(`core/policy/tests_test.go`의 `checkExecFiles`, `source_contract_test.go`의 `checkEngineGit`): `core/engine/*_test.go`에서 `RepoGit`·`CommandGate`, `gate.Run`·`RunCommand`·`Start`·`StartPipe`·`StartDesktop`, `gitops.Repo`·`Open`·`InspectProject`·`CloneBoundary` 참조를 함수 값·메서드 식·타입 임베딩·import 별칭·dot import까지 거부한다. 주입받은 gate의 `Run` 호출과 `gate.CommandResult` 같은 데이터 타입 사용은 허용하며, 이 표의 거부·허용 행은 `core/policy/contracts_test.go`의 `checkEngineGitCases`에 있다.

현재 구현 안내(`docs/core/IMPLEMENTER-BRIEF.md` 8번, `docs/core/REVIEW-PROTOCOL.md`, `roles/implementer/skills/engine-tests.md`)도 같은 원칙이다. 엔진 테스트는 주입 대역으로, 실제 Git은 gitops 스모크로 검증하며 이중 실행을 요구하지 않는다. 구현자는 바꾼 범위의 집중 검사를 하되 gate가 맡는 전체 기계 검사를 따로 되풀이하지 않는다.

## 확인하지 못한 것

- 착륙 뒤 같은 source·명령·호스트의 단계별 시간과 겹친 gate 수 관찰은 운영자 몫이며 이 위키는 결과를 확인하지 못했다.
- 변경 전후 삭제·합침 대응표 전체는 각 Task의 제출 요약에 있었고 이 위키는 전수 대조하지 않았다. 위 소유 위치는 현재 코드와 `docs/core/TESTS.md`에서 확인한 것이다.
- `gate_checks.go`의 편입 조건은 코드로 확인했지만 `docs/core/design/04-execution.md`·`12-roles.md`·`07-agent.md`와 역할 계약의 checks 안내 문구는 이 위키가 전부 읽지는 않았다. 관련 교훈은 [[review-lessons]]에 있다.
