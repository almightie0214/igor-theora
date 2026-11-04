---
description: gate 정의와 실행 방식(테스트 캐시를 쓰는 이 저장소의 go test 검사), 규모 예산 폐지와 남은 구조 상한, 테스트 계약 규칙을 설명한다
---

# Gate와 품질 규칙

정본은 `docs/core/design/06-gate.md`(§6), `03-budgets.md`(§3), `docs/code-structure-policy.md`, `docs/core/TESTS.md`다. 구현은 `core/gate/`, `core/policy/`, `cmd/affected/`, `cmd/structurecheck/`+`internal/structurecheck/`다. 통과 패키지 재사용과 gate 앞 review 단계에서 도는 후보 전용 검사(Task checks·2a 회귀 쌍)는 [[gate-reuse-and-task-checks]]에 따로 있다.

## gate 정의

대상 프로젝트 루트에 **커밋된** `theora.gate.json`이 병합 조건의 기계 검사다. JSON 객체 하나로 `commands`(비지 않은 argv 배열의 배열), 선택 `affected`(argv 하나), 선택 `timeout`(기본 `30m`)을 가진다. 모르는 키·null·빈 argv는 오류이고 셸 문자열로 해석하지 않는다. 첫 실패에서 멈추며 timeout은 명령 전체 목록의 deadline 하나다.

- 후보 gate는 review PASS 뒤 attempt의 `base_commit`에서 정의를 읽고 후보 worktree에서, 병합 tree gate는 병합 직전 통합 head H의 정의를 integration worktree에서 실행한다. 후보가 자기 검사 정의를 약하게 만들 수 없도록 **후보가 아닌 base의 정의**를 쓴다.
- 파일 읽기의 `gitops.ErrFileNotFound`만 "정의 없음"이다. 이때 gate run 없이 지나가고 capture 결과에 `gate: "absent"`를 남긴다. 정의가 없어도 Task checks는 review 단계에서 실행된다. 파싱 실패나 빈 commands는 review PASS 뒤 gate에서 실패로 드러난다(후보 검사는 정의 유효성을 판단하지 않고 유효하게 파싱된 정의의 `timeout`만 받는다).
- `{affected}` 자리는 `affected` argv의 stdout(변경 경로를 stdin으로 준 결과)로 펼쳐진다. 자리 없이 키만 쓰거나 그 반대는 오류다.
- 실행은 `core/gate`가 프로세스 tree 단위로 시작·종료한다(Unix 프로세스 그룹, Windows Job object). `gate.Start`·`StartPipe`·`StartDesktop`은 플랫폼 분기가 허용된 몇 안 되는 자리다 (`process_unix.go`, `process_windows.go`).
- 출력은 실패 명령 발췌 16 KiB, stdout·stderr 캡처 각 1 MiB 상한이며 `core/gate.Summary`가 요약 경계를 모은다.
- 단일 명령 실행(`gate.RunCommand`)은 총시간 외에 선택적 `Options.IdleTimeout`(무출력 한도)과 구현 명령 전용 환경 `TaskEnv`를 가진다. 둘 다 구현 run의 `run` 도구와 submit 2a 검사 명령만 선택하고, gate 정의 명령의 전체 deadline·환경은 바뀌지 않는다 ([[implementer-commands]]).
- 사람이 `theora gate [--all]`로 같은 파일을 실행할 수 있다. 파일이 없으면 "검사 없음" 안내와 exit 0이다.

## 이 저장소의 gate (`theora.gate.json`)

순서대로 `go build ./...`, `go vet ./...`, `go run ./cmd/structurecheck -root .`, `go test {affected} -timeout=45m`, `go run ./cmd/theora uicheck`이며 전체 timeout은 60분이다. build·vet·structurecheck는 전체를, 테스트만 `cmd/affected`가 고른 영향 패키지를 직접 한 번의 `go test`로 검사한다. 래퍼 없이 직접 검사이므로 엔진의 이전 round 통과 패키지 재사용(`gateSkipDefinition`)이 이 저장소 정의에서 작동한다 ([[gate-reuse-and-task-checks]]).

테스트 명령에는 `-count=1`이 없다(`gate-test-cache`). `-count=1`은 Go 테스트 캐시를 끄는 옵션이므로, 지금 gate의 `go test`는 Go가 가진 테스트 캐시를 쓸 수 있다(`gate.Environment`가 `GOCACHE`를 자식에게 넘긴다, `core/gate/gate.go`). 이전에는 이 정의가 같은 후보의 Task checks를 gate 실행에 편입하지 못하는 대가가 있었지만, 후보 검사가 gate 앞 review 단계로 옮겨 가며 편입 코드는 없어졌다. 지금 gate의 `-count=1` 유무는 후보 검사와 무관하다. 설계 문서(`docs/design/gate-test-cache.md`)는 저장소에서 읽지 못했다. 자세한 영향은 [[gate-reuse-and-task-checks]]의 "gate에 `-count=1`이 없을 때"에 있다. 다른 프로젝트용 초안(`cmd/theora/gate.go`의 `draftCommands`의 `go.mod` 항목, 설계자 `draft` 스킬)은 여전히 `go test ./... -count=1`이다.

구조 검사는 긴 테스트 앞에 둔다. `uicheck`는 판정할 수 없는 환경(Jev·브라우저 불가)에서 SKIPPED exit 0이다.

## 코드 규모와 구조

- 저장소 전체 줄·표·패키지 수의 규모 예산과 승인, 예산 파일 및 Budget commit은 없다. `core/policy.MeasureSource`의 `SourceLines`는 회고용 관측이지 차단 조건이 아니다. 증가한 후보도 기존 gate와 독립 검토를 거친다 (`docs/core/design/03-budgets.md`, `core/engine/merge.go`).
- 구조 상한(`docs/core/design/03-budgets.md` §3.1): production Go 파일 logical lines 권장 400/하드 600, 테스트 파일 600/900, 함수 60/100, cyclomatic complexity 하드 15, nesting depth 하드 4. 하드 초과는 병합을 막는다. 측정은 `internal/structurecheck`의 AST 기반이며 `go/format` 결과와 원문이 다르면 hard finding이다.
- 예외는 자동 분류 셋뿐이다: `generated`(package 앞 표준 header), `vendor`, `fixture`(`testdata` 경로 segment). 분류된 파일은 parse·metric 없이 건너뛰고 경로·header를 읽거나 판정하지 못하면(예: invalid UTF-8) 예외로 추정하지 않고 fail closed한다 (`internal/structurecheck/automatic.go`의 `automaticException`, `parse.go`). 수동 예외 manifest(`structure-exceptions.json`)·`policy_digest`·그 적용 코드는 없어졌고 우회 주석이나 CLI flag도 없다. 하드 위반은 예외 없이 병합을 막는다 (`docs/code-structure-policy.md` §7, `cmd/structurecheck/main_test.go`). 자동 분류의 검증은 `internal/structurecheck/source_test.go`가 맡는다.
- 구조 원칙: 한 lifecycle 한 writer, 결정/저장/외부 effect/표시 분리, 잡동사니 패키지 금지. 줄 수만 맞추려는 무의미한 분할은 blocking이다.
- 금지 어휘(식별자 이름) 기계 검사는 없다. `core/policy`에는 모든 식별자를 목록과 부분 일치로 거르던 검사(`checkIdentifiers` 등)가 지워졌고, 역할 계약·`docs/core/DESIGN.md`·구조 정책에도 금지 목록이나 `t.Helper` 금지 같은 명명 지시가 없다. 이유는 설계가 적은 대로 표준 라이브러리 `t.Helper`까지 걸려 gate 라운드를 낭비했고, 호환 코드를 실제로 잡은 것은 이름 검사가 아니라 리뷰였기 때문이다. 호환 코드 없음과 잡동사니 패키지 금지는 원칙으로 남아 리뷰가 판정한다 (지워진 `repo-rules` 설계 §1-4). import 방향·직접 의존·OS 전용 테스트·시계 직접 호출·`os/exec` 허용 파일·git 실행 위치 검사와 구조 하드 상한은 그대로다.
- Theora 저장소 규칙(`roles/<role>/theora.md`)과 줄 수 측정의 활성은 통합 head의 `go.mod` module이 Theora인지로 정한다 ([[roles-and-agent-loop]]의 "저장소 전용 규칙").
- 코드 규칙 요약: 오류는 원인별 sentinel, 시간은 `Clock` 주입, goroutine 생성은 engine과 프로세스 출력 drain 중심, 플랫폼 분기는 지정 파일만, 로그는 `log/slog` JSON stderr. 파일 교체·이름 바꾸기와 그 대상 읽기는 `core/fileio`만 거친다(DESIGN §3, Windows 분기는 `core/fileio/error_windows.go`·`error_other.go`, [[file-replacement]]). 이 규칙을 직접 `os.Rename` 금지로 검사하는 기계 규칙은 `core/policy`에서 찾지 못했고 import 방향만 검사한다.

## 테스트 계약

`TESTS.md`가 패키지별 `계약 이름 — 한 문장 — DESIGN §n`을 적고 최상위 `Test<계약 이름>` 하나가 검사한다 (`TestContractList`가 대응을 확인). 입력 변형은 한 테스트의 표 한 줄이다. 세 층은 (1) 순수 로직 표 테스트, (2) 가짜 Git·실행기·provider로 tick을 직접 부르는 엔진·명령 계약(`core/engine/fake_git_test.go`), (3) `os/exec`를 허용하는 다섯 파일의 스모크다(`core/gitops/smoke_test.go`, `core/gate/process_test.go`, `core/agent/boundary_test.go`, `cmd/theora/console_browser_test.go`, `cmd/theora/console/browser_test.go`; 화면 JS 시나리오의 자리는 [[console-asset-package]]). 실제 Git은 gitops 스모크만 검사하고 `core/engine` 테스트는 `RepoGit`·`CommandGate`·실제 gate 실행·`gitops.Open` 등을 정책 검사(`TestExecAllowedFiles`)가 거부한다. 같은 약속을 같은 경계·입력에서 반복하는 테스트는 한 소유 위치로 합치되 입력이 다른 표 사례는 남긴다 ([[gate-reuse-and-task-checks]]). 동기화는 채널 신호와 join만 쓰고 `time.Sleep`·폴링·벽시계 창을 두지 않는다. UI 모양(색·px·배치·폭)은 자동 단언하지 않고 리뷰와 착륙 뒤 검수가 본다 ([[console-board-and-detail]]).

### 명령 테스트의 기한과 정리

`cmd/theora/fixture_contract_test.go`의 `contractDeadline`은 `t.Deadline()`이 있으면 호출 시점의 남은 시간 중 마지막 10%를 남긴 시각을 반환한다. `contractContext`는 그 기한을 테스트 context에 적용하고 cleanup에서 취소한다. 기한이 없는 실행에서는 별도 고정 상한을 만들지 않는다. `awaitSignal`은 같은 기한의 타이머로 채널 대기를 실패시키며, 테스트 종료 때 취소되는 `t.Context()`에 의존하지 않아 cleanup의 합류에도 쓸 수 있다. `awaitGroup`도 이를 이용한다. 이는 성공 조건을 시간 경과로 대체하는 것이 아니라 신호가 오지 않을 때 패키지 timeout 전에 실패·정리할 여유를 두는 안전장치다.

- 실제 연결은 대기 자체에 기한이 필요하다. `acceptTestConnection`은 listener에 기한을 설정하고, `account_switch_contract_test.go`는 연결에도 기한을 건다. 설계 스트림의 `designNextEvent`는 scanner를 직접 읽으므로 호출자가 `contractContext`로 만든 HTTP 요청의 취소에 의존한다 (`console_design_contract_test.go`).
- 화면 스트림의 `openScreen`은 기한이 있는 요청과 scanner goroutine을 만들고 취소·본문 닫기를 cleanup에 등록한다. `nextScreen`은 `awaitSignal`을 쓰고 `screenBatch`는 종료 표식 `tables`까지 이벤트를 읽는다 (`screen_rows_contract_test.go`). 포털 fixture는 요청 진입·round 완료 신호를 context와 함께 기다리고, 정리 때 worker를 합류시킨다 (`portal_poll_contract_test.go`).
- 실패 위치를 호출자에 남기려면 안쪽 대기 함수뿐 아니라 그 호출을 감싸는 fixture도 `t.Helper()`여야 한다. `newUIShutdown`, `uiExitFixture`와 `awaitScopeResponse`가 그 예다 (`ui_lifecycle_contract_test.go`, `console_chat_scope_test.go`). `push_devices_join_test.go`는 실패 시에도 막힌 전송을 풀도록 abort cleanup을 합류 cleanup보다 나중에 등록한다.
- `TestMain`은 프로필 외부 조회 주소를 로컬 실패 주소로 지정하고, 해당 프로필 테스트는 별도 서버 주소를 주입한다 (`fixture_contract_test.go`, `console_profile_contract_test.go`). 이는 테스트가 실수로 외부 서비스 응답을 기다리지 않도록 하는 경계다.

엔진 fixture의 `synctest` 기반 막힘 감지는 별도 방식이다 ([[engine-test-stall]]). 모든 대기가 자동으로 제한된다고 보장하지 않는다. Goal 설계 원문은 저장소에서 읽지 못했고, 이 위키는 재현이나 테스트를 실행하지 않았다. 교훈 자료의 일회성 재현은 당시 후보의 결과이지 현재 HEAD의 재실행 기록이 아니다. 검토 근거는 전달되는 필드에 직접 담아야 한다는 교훈과 helper 표시는 [[review-lessons]]에 있다.

### 정책 검사의 도구체인 루트 (`policy-toolchain`)

설계는 `docs/design/policy-toolchain.md`, 규칙은 `docs/core/design/03-budgets.md` §3.3·§3.4다. `-trimpath`로 만든 테스트 바이너리에는 기본 GOROOT가 없어서, `build.Default.Import`로 표준 import를 판정하는 검사와 `importer.Default`로 시간 상수 타입을 해석하는 검사가 둘 다 표준 패키지를 못 찾았다. 설계는 운영 세션에서 GOROOT 없는 `-trimpath` 실행이 실패하고 GOROOT를 지정하면 통과했다고 적는다(이 위키는 재현하지 않았다). 부모 환경만 바꾸는 것은 해결이 아니다. `core/gate`의 자식 환경은 GOROOT를 상속하지 않는다.

- `core/policy/source_contract_test.go`의 `policyToolchainRoot(current, path)`가 루트를 정한다. 현재 `build.Default.GOROOT`가 있으면 그것을 쓰고, 비어 있으면 `go test`가 PATH 맨 앞에 넣는 선택 도구체인의 `GOROOT/bin`(첫 항목이 절대 경로이고 이름이 `bin`)에서 상위를 루트로 삼는다. 어느 쪽이든 절대 경로, `bin/go`(또는 `go.exe`) 일반 파일, `src` 디렉터리가 있어야 하며 아니면 원인을 적은 오류로 실패한다. PATH의 나머지를 뒤지거나 프로세스를 실행해 루트를 구하지 않는다.
- `core/policy/contracts_test.go`의 `TestRepositoryPolicy`가 하위 테스트를 돌리기 전에 이 루트를 `t.Setenv("GOROOT", …)`와 `build.Default.GOROOT`에 적용하고 `t.Cleanup`으로 원래 `build.Default`를 복구한다. 그래서 두 소비자가 같은 도구체인을 본다. 준비 경계의 정상·실패 행(현재 루트 우선, PATH 첫 항목, 상대 경로, 잘못된 첫 항목, `src`·실행 파일 누락)은 `checkPolicyToolchainRoot`의 표가 맡는다.
- `checkPolicyNoDirectClock`은 타입 해석 전에 `importer.Default()`로 `time`·`context`를 가져와 보고, 실패하면 `policy toolchain: import …`로 멈춘다. 준비 실패가 "미검출"로 숨지 않게 하려는 것이다.
- 하지 않은 것: 단언 약화·건너뜀·`-trimpath` 해제, production 코드·설정·환경 allowlist 추가. `os/exec` 허용 파일 네 개는 그대로다 ([[gate-reuse-and-task-checks]], [[worktree-build-cache]]).

### 대역 안의 확인 실패 (`worker-exit-report`)

규칙은 `docs/core/design/03-budgets.md` §3.3 세 층 항목에 있고 설계는 `docs/design/worker-exit-report.md`다.

- **규칙.** `FailNow` 계열(`Fatal`·`Fatalf`·`FailNow`·`Skip`·`Skipf`·`SkipNow`)은 테스트 goroutine에서만 부른다. production에 넘기는 대역(interface 구현·callback·hook·transport·provider 스크립트)은 직접이든 같은 패키지 함수를 거치든 이를 부르지 않는다. 확인 실패는 `t.Errorf`로 기록하고 그 호출의 오류(오류 반환이 없으면 그 경계의 실패 값)를 돌려주며, 테스트가 기다리는 신호는 실패에도 보낸다.
- **이유.** 다른 goroutine의 `FailNow`는 그 goroutine만 `runtime.Goexit`로 끝낸다. 그 goroutine이 보내야 할 완료·신호를 기다리는 테스트는 패키지 timeout(이 저장소 gate는 45분)까지 멈추고 `Fatalf` 메시지도 출력되지 않는다. 설계가 관찰한 사례는 Goal review worker 안의 reviewer 스크립트가 `t.Fatalf`로 끊겨 `fixture.waitJobs`가 멈춘 병합 tree gate다. production 코드에는 `Goexit`를 부르는 곳이 없어 끊김은 대역에서만 생긴다.
- **공용 진입점.** `core/engine/fixture_test.go`의 `testProvider.Complete`는 스크립트 `f(ctx, req, n)`를 잠금 밖 새 goroutine에서 실행하고 반환을 기다린다. 첫머리 `defer`가 결과를 보내므로 스크립트가 반환 없이 끝나면 고정 오류 `script ended without result`가 provider 오류가 되어 run이 `internal_error`로 끝나고 job이 완료를 알린다. 그래서 신호를 보내지 않는 스크립트는 `Fatal`을 불러도 worker를 끊지 않는다. 신호를 보내는 스크립트와 진입점을 거치지 않는 대역(gate 대역, `core/agent`의 provider 대역, `cmd/theora`의 로그 writer 등)은 위 규칙으로 직접 바꾼다.
- **계약 줄.** `core/engine/contract_restart_test.go`의 `caseRestartScriptExit`(`TestRestart` 표의 한 줄)가 reviewer 스크립트의 `runtime.Goexit()`가 Goal review run을 `failed`/`internal_error`와 위 고정 오류로 끝내고 `waitJobs`가 반환하는 것을 확인한다 (`docs/core/TESTS.md`의 Restart 줄). 설계는 이 줄이 진입점 없이는 `waitJobs`에서 deadline까지 멈춘다고 적는다. 나머지 대역 변환은 별도 테스트 없이 그 대역을 쓰는 기존 테스트가 통과하는 것으로 본다.
- **하지 않은 것.** production goroutine을 `Goexit`에 견디게 하지 않고, 이 Goal에서는 `fixture.until`·`fixture.waitJobs`·`awaitSignal`·Cleanup을 바꾸지 않았으며(이들은 뒤의 `engine-test-stall`이 마감 제거와 bubble 안 실행으로 바꿨다, [[engine-test-stall]]), 규칙을 `core/policy` 기계 검사로 만들지 않는다(대역이 어느 goroutine에서 도는지는 production 호출자를 따라가야 정해진다). 처음 실패한 `TestAssetReview/goal_fix/false`의 manifest 누락 원인도 이 Goal 밖이다.
- **확인하지 못한 것.** 이 위키는 테스트를 실행하지 않았다. 착륙 뒤 1주일 gate 기록에서 45분 timeout이 없는지 보는 일은 운영 세션 몫이며 결과를 확인하지 못했다. 변경 파일 목록의 개별 대역을 전수 대조하지 않았고 `core/engine` 스크립트 중 어느 것이 바뀌었는지는 위키가 보증하지 않는다.

### 엔진 테스트의 가짜 시계 (`test-clock-owner`)

설계 문서 `docs/design/test-clock-owner.md`는 저장소에서 지워졌다(`cleanup-leftovers`). 구현자 규칙은 `roles/implementer/skills/engine-tests.md`의 "Wait for events" 절이다. 코드는 `core/engine/fixture_test.go`에 있다. 이 시계는 fixture가 `synctest` bubble 안에서 도는 지금도 그대로 쓰이며, `synctest`의 가짜 시간을 대신하지 않는다. 대기를 시간이 아니라 상태로 끊는 구조는 [[engine-test-stall]]이 설명한다.

- **깨졌던 가정.** `testClock`은 fixture의 모든 job이 나눠 쓰는 시계 하나다. "시계를 밀어도 요청이 안 끊기면 그 요청에 시간 상한이 없다"고 보던 테스트는, 시계를 미는 순간 같은 시계에 기한을 둔 다른 job(예: 디자이너 `runDesigner`의 30초 기록 context)까지 타이밍에 따라 끊었다. 설계가 기록한 증상은 `TestHumanAnswerWait/restored_duration_budget/answer`의 `read run N status: context canceled` 간헐 실패다. 확인하려던 사실은 "이 요청 context에 기한이 붙어 있지 않다"뿐이라 시간을 흘릴 필요가 없었다.
- **지금의 장치.** `testClock.WithTimeout`은 돌려주는 context에 `*clockDeadline`을 값으로 단다(키는 `*testClock` 자신). `clockDeadline.end`는 자기 마감과 부모에 이미 달린 fixture 기한 중 이른 쪽, 곧 context를 실제로 끊는 시각이고 `at`은 `advance`가 만료를 판정하는 자기 마감이다. `testClock.remaining(ctx)`는 가장 가까운 fixture 기한의 `end - Now()`와 `true`를 돌려주고 기한 아래가 아니면 `false`다. 바깥 4시간→중간 1시간→안쪽 4시간이면 안쪽은 1시간이 나온다(`TestTestClockRemaining`).
- **`Deadline()`을 쓰지 않는 이유.** `ctx.Deadline()`은 실제 시각으로 읽히는 계약이라 2026-10-06 기준 가짜 마감이 이미 지난 마감으로 읽힐 수 있다. 가상 마감은 context 값으로만 달고 테스트가 부르는 `remaining` 하나로 읽는다. production은 이 값을 읽지 않는다.
- **사용처.** 상한 부재 확인은 `requireNoDeadline(t, c, ctx, what)`(`fixture_test.go`)로 한다. 쓰는 곳은 `answer_wait_budget_test.go`(`checkHumanBudgetCase`의 answer 경우), `contract_chat_checkpoint_test.go`, `contract_lanes_test.go`(두 번째 lane 요청과 `spec.Join` 감싸기), `contract_settings_reload_test.go`(`caseSettingsReloadNextRun`)다. `contract_cause_check_test.go`의 `checkCauseParentLimit`는 부모 기한을 준 경우 남은 시간이 그 부모 기한 4시간과 같은지, 주지 않은 경우는 기한이 없는지 단언한다. 이를 위해 `causeDeadlineContext.Value`는 fixture 시계 키만 안쪽 context로 넘기고 나머지 키에는 계속 `nil`을 돌려준다(하위 context가 이 감싸기의 `Err()`를 보게 하려는 원래 목적 유지).
- **전진이 남는 곳.** `clock.advance`는 대상 기한의 만료나 흐른 시간 자체(백오프·재시도 시각, 사람 답 대기 예산 소비, 캐시 TTL, rebuild 대기 등)를 확인하는 테스트 goroutine에서만 쓴다. 규칙은 skill 문서에 이유와 함께 있다. `advance`가 지난 기한을 모두 취소하는 동작과 `Now`·`Wait`는 바꾸지 않았다. 만료가 대상인 테스트가 거기에 기대기 때문이다.
- **보장하지 않는 것.** 남은 전진도 그 순간 살아 있는 다른 job의 기한을 끝내거나 다음 `Now()`를 바꿀 수 있다. 설계는 측정 근거(끝낸 기한이 모두 그 테스트의 대상 기한, 전진이 모두 테스트 goroutine, 진행 중 요청은 테스트가 쥠)로 범위를 한정했을 뿐 그런 영향이 없다고 보장하지 않으며, 엔진 `Now()` 판정 전체 전환과 `synctest` 정지 보장은 하지 않았다. `context.WithoutCancel` 아래에서도 값이 남아 실제로는 끊기지 않는 ctx가 "상한 있음"으로 나올 수 있는데, 이는 단언을 실패시킬 뿐 거짓 통과를 만들지 않아 그대로 뒀다. production 엔진의 기한과 `Clock` 인터페이스, `cmd/theora`·`core/agent`·`core/store` 테스트의 가짜 시계는 이 Goal 밖이다.
- **확인하지 못한 것.** 이 위키는 테스트를 실행하지 않았다. 설계가 검증으로 요구한 `-count=20` 통과와 base 대비 `go test ./core/engine -count=1` 시간 비교 원문은 읽지 못했다. 설계가 계획한 죽은 테스트 코드 두 개(`checkAttemptReturnSame`, `answeredInputStage`)는 현재 `core/engine`에서 검색되지 않는다. 같은 Goal의 변경 경로에는 이 주제 밖의 production 파일도 많이 들어 있으나 위키는 그 의미를 이 Goal의 결과로 쓰지 않았다.

## 리뷰와의 관계

병합 조건은 gate exit 0(또는 정의 없음)과 독립 리뷰 PASS다. 순서는 후보 전용 검사 → 리뷰 → gate라서 리뷰어는 gate 결과를 근거로 쓰지 못하고 후보 검사 결과(`Candidate checks:`)만 살펴본다(`roles/reviewer/theora.md`). 리뷰어는 구조 정책의 blocking 항목(하드 상한, writer 중복, 근거 없는 production 예외 등)을 판정한다 ([[roles-and-agent-loop]], [[task-lifecycle]]). 사례는 [[review-lessons]]에 있다.
