# 엔진 테스트의 헛도는 tick과 직렬 구간을 없앤다 (test-wait)

이 파일이 이 Goal의 설계 정본이다.

## 0. 목적, 관측, 결정 (2026-10-13)

**목적.** slow-tests(G-125)와 같은 목적이다: gate가 짧고 가볍게 끝나서 엔진이 gate를 돌리는 동안 PC가 끊기지 않게 한다. 사용자 요청 2026-10-13: G-125 착륙 뒤 재측정에서 `core/engine` 시간이 줄지 않은 원인("대기 구간")을 분석하고, 그 결과로 테스트를 고친다. gate 동시 실행 상한(`.theora/drafts/gate-cap.md`)은 이번 측정으로 근거가 없어 보류한다 (CPU가 포화되지 않는다).

**관측.** main `4708e030`, 엔진이 쉬는 동안 운영 세션이 쟀다 (`.theora/evidence/gate-tests-20261013b/summary.txt`, "Wait analysis" 절).

- **같은 코드의 `go test ./core/engine` 단독 실행이 95–158 s로 흔들린다** (10회). 느린 실행은 테스트마다 약 2배 길고 CPU 평균이 44–49%로 낮다. CPU 클럭·Defender·남은 프로세스·휴식 시간은 원인이 아니었다. 그래서 단일 측정은 판단 근거가 못 된다 (6절의 측정 방법).
- 실제 엔진 gate(운영 DB, slow-tests 착륙 뒤 12건, 대부분 겹침 없음): gate 전체 110–189 s (중앙값 약 145 s), `core/engine` 패키지 106–151 s.
- **병렬 구간 내내 실행 중인 leaf 테스트가 16개(= `-parallel` 기본값 GOMAXPROCS)로 차 있고 CPU는 50–70%다.** `-parallel 32`로 돌리면 테스트마다 약 3배 길어지고 wall은 줄지 않는다 (152 s). 슬롯 수가 아니라 git 프로세스 생성 경합이 한계다.
- **git 실행이 테스트 시간의 약 2/3다** (shim: git wall 합 1,041 s / leaf 합 1,565 s, git 15,402회, rev-parse 1회 평균 56 ms).
- **그중 tick 폴링이 가장 큰 단일 원천이다.** fixture의 `waitProgress`(`core/engine/fixture_test.go:469`)는 5 ms마다 `step`(= `f.tick` → `Engine.Tick`)을 부른다. `Tick`은 매번 `advanceLocal`(`core/engine/scheduler.go:38` → `main_merge.go:69`)에서 `RemoteHead`(`rev-parse --verify refs/remotes/<remote>/main`)와 `BranchHead(main)`(`rev-parse --verify --quiet refs/heads/main^{commit}`)를 띄운다. shim 기록에서 `refs/remotes/fixture/main` 2,253회, `--verify --quiet refs/heads/…` 1,795회로 git 호출의 약 26%(약 230 s)다. tick은 git 비용만큼만 늦어지므로 기다리는 테스트 하나가 쉬지 않고 git을 띄운다. 운영 엔진은 `Run`이 `waitTick`(`wake.go:31`, `tick_interval` 5 s 또는 `Wake`)으로 쉬므로 이 비용이 테스트에만 있다.
- **직렬 구간.** 최상위에서 `t.Parallel()`을 부르지 않는 테스트 50개가 먼저 돈다 (단독 약 30 s, gate 안에서 약 60 s 뒤에야 첫 병렬 테스트가 시작한다). 큰 것: `TestE2EGateAffectedUsesAttemptBase` 6.5 s, `TestGateSkipKeepsUnrunChecks` 6.1 s, `TestE2ENoLandRunOrSyncTask` 6.0 s, `TestMergedGateIgnoresSkipPlan` 5.1 s, `TestGateSkipRetriesUnchangedFailure` 4.1 s (gate 실행 기준). 부모가 `t.Parallel()` 없이 병렬 subtest만 여는 테스트(`TestFakeGitContract` 등)도 직렬 구간에 subtest 시간 전부를 둔다. 50개 중 package 전역 변수·env·cwd를 바꾸는 테스트는 없다 (정적 확인; 구현자가 다시 확인한다). G-111이 직렬 54개를 병렬로 바꾼 뒤 새 테스트가 다시 직렬로 들어왔다.
- **임시 디렉터리 누수.** `TestMain`(`fixture_test.go:594`)은 `TestHelperProcess` 자식만 건너뛰고, `-test.run=^TestGateSkipProcess$ -- …`·`-test.run=^TestEngineAffectedProcess$ -- …` 자식에서도 `prepareFixtureTemplate`(git init·config 2·add·commit)을 돈다. 그 테스트들은 안에서 `os.Exit`하므로 `TestMain`의 `RemoveAll`에 닿지 않는다. 실행마다 템플릿 45개(git 225회)가 남아 `.theora\tmp`에 7,295개(2.2 GB)가 쌓였다 (운영 세션이 2026-10-13에 지웠다).
- **강제 종료된 run의 잔여물.** `.theora\tmp`에 `Test…<숫자>`(`t.TempDir`) 491개 325 MB, `go-build…`(`go test` 작업 폴더) 34개 706 MB, 빈 `theora-hooks-…`(`core/gitops/repo.go:207`) 410개가 10-10부터 쌓였다 (운영 세션이 2026-10-13에 지웠다). 정상 종료한 실행은 남기지 않는다 (운영 세션의 13:51–14:51 실행 10회는 0개). 오늘 생긴 것은 09:50–09:59·10:10–10:19 KST에 몰렸고, 같은 시각 slow-tests의 implement run 3911–3917·3939·3942가 `interrupted`로 끝났다: 엔진 재시작·전환이 에이전트 `run` 도구의 `go test`와 gate를 프로세스 그룹째 끊어(§6 gate) Go의 정리 코드가 돌지 못했다. gate 자식과 에이전트 `run` 도구는 엔진의 `TMP`(`Theora UI.cmd`가 `.theora\tmp`로 둔다)를 그대로 물려받는다 (`core/gate/gate.go:316`, `core/agent/tools.go:304`).

**결정.**
1. 1–3절은 테스트 쪽 변경이다. 엔진에는 `AfterTick`과 같은 관찰 hook 하나(`AfterWake`)만 더하고 스케줄링은 바꾸지 않는다. production 동작이 바뀌는 것은 4절(자식 프로세스의 `TMP`)뿐이다.
2. fixture의 대기는 일이 생겼을 때만 tick한다: 엔진의 `Wake`, 로그·provider 요청의 변화, 또는 1초 경과.
3. `core/engine`의 최상위 테스트는 모두 `t.Parallel()`을 부른다. 예외는 이름과 이유를 표로 두고 AST 테스트가 지킨다.
4. 자식 프로세스 모드에서는 fixture 템플릿을 만들지 않는다.
5. 테스트 삭제·축소는 없다. 단언은 그대로다.
6. 엔진은 gate와 에이전트 run마다 전용 임시 폴더를 `TMP`로 주고, 그 run이 끝나면 결과와 관계없이 지운다. 강제 종료로 남은 폴더는 다음 엔진 시작이 지운다.
7. 코드 줄 예산(`theora.budget.json`)은 Task가 고치지 않는다. 넘으면 엔진의 증액 절차(DESIGN §3.1, Maestro 승인)를 따른다.

## 1. Wake로 tick한다 (`wake-ticks`, production hook + 테스트)

1. `Deps`(`core/engine/types.go`)에 `AfterTick` 옆으로 `AfterWake func()`를 둔다. 주석: "AfterWake observes Wake calls; it does not participate in scheduling." `Wake()`(`core/engine/wake.go:15`)는 채널 보내기 뒤에 `AfterWake`가 있으면 부른다 (보내기가 coalesce되어도 부른다). `Run`·`waitTick`·스케줄링은 바꾸지 않는다.
2. fixture(`newConfiguredFixture`, `fixture_test.go:271`)는 `f.deps`를 만들 때 `AfterWake`를 넣는다: 버퍼 1인 `f.woken chan struct{}`에 막히지 않게 보낸다. `New(f.deps)`·`New(f.e.deps)`로 엔진을 다시 만드는 재시작 테스트도 같은 hook을 갖는다. hook이 없는 엔진(따로 만든 `Deps`)은 4항의 1초 경과로만 tick하므로 느려질 뿐 틀리지 않는다.
3. `waitProgress`에 `wake <-chan struct{}` 인자를 더한다. `wake == nil`이면 지금과 같다 (5 ms마다 step). `wake != nil`이면 5 ms마다 `check()`와 `progress()`를 보되 `step()`은 다음 중 하나일 때만 부른다:
   - 첫 반복,
   - `wake`에서 값을 받았다 (막히지 않게 읽는다),
   - 직전 step이 끝난 뒤로 `progress()` 값이 바뀌었다 (job goroutine의 로그·provider 요청 등 step 밖의 변화),
   - 직전 step **자체가** `progress()`를 바꿨고(step 직전 값 ≠ 직후 값) 그 step이 이 규칙으로 부른 후속 step이 아니다 — 결과를 적용한 tick 뒤에 admit하는 tick이 따로 필요한 연쇄를 위해 **한 번만** 바로 잇는다. 후속 step도 progress를 바꾸면 (예: 같은 경고를 tick마다 다시 쓰는 `TestE2EDesignPublishFailureIsPerGoal`, `goal_branch.go:69`) 다음 step은 다른 신호나 1초 경과를 기다린다,
   - 직전 step에서 1초가 지났다.
   무진전 window·limit 판정(`waitWindow`, 10분)은 그대로다.
4. `f.until`은 `f.woken`을 넘긴다. `f.waitJobs`와 `issue_cancel_test.go:67`은 `nil`을 넘긴다 (바뀌지 않는다).
5. 테스트 (모두 `t.Parallel()`을 부르되 실시간 경과를 단언하는 것은 2절 `serialTests` 표의 대상이다; 2절이 이 Task 뒤에 표를 만든다):
   - `TestWakeCallsAfterWake` (`wake_test.go`): `Wake()`를 두 번(두 번째는 coalesce) 부르면 hook이 두 번 불린다.
   - `TestWaitProgressStepsOnSignals` (`wait_progress_test.go`): `wake != nil`일 때 신호도 progress 변화도 없으면 300 ms 동안 step이 첫 한 번뿐이다; `wake`에 값을 넣으면 다음 반복에서 step한다; progress가 바뀌면 step한다; 1초 뒤에는 신호 없이도 step한다; step이 매번 progress를 바꿔도(반복 경고) 신호 없이 300 ms 동안 step은 2번(첫 step과 후속 하나)이다. 시간 단언은 하한만 엄격하게 두고 상한은 넉넉히(부하 아래 gate) 둔다.
   - `TestUntilTicksOnEvents` (`wait_progress_test.go`): 가짜 `oneTask` lifecycle(`newFixture` + `f.done()`)의 tick 수를 `AfterTick`으로 센다. 상한은 구현자가 측정한 값의 2배로 두고, 바꾸기 전 같은 lifecycle의 tick 수와 함께 PR에 적는다.

**완료 조건.** gate exit 0. 위 세 테스트 존재·통과. PR에 `go test ./core/engine -count=1 -json`의 패키지 시간과 leaf 합을 전후 1회씩 적는다 (편차가 크므로 판정은 6절 운영 측정으로 한다). 변경 허용 경로: `core/engine/types.go`, `core/engine/wake.go`, `core/engine/wake_test.go`, `core/engine/fixture_test.go`, `core/engine/wait_progress_test.go`, `core/engine/issue_cancel_test.go`. touches: `core/engine/fixture_test.go`, `core/engine/wake.go`, `core/engine/wait_progress_test.go`. deps: 없음.

## 2. 최상위 테스트는 병렬로 돈다 (`parallel-tests`, 테스트만)

이 Task는 `wake-ticks`·`child-temp-clean`·`run-temp`가 main에 들어간 뒤 돈다 (deps). 그래서 세 Task가 더한 테스트까지 포함해 표를 만든다.

1. `core/engine`의 `func TestX(t *testing.T)` 중 함수 본문 최상위 문장에 `t.Parallel()` 호출이 없는 것에 첫 문장으로 `t.Parallel()`을 넣는다. 대상은 0절의 50개다 (목록은 `go test ./core/engine -count=1 -json`에서 `pause` 동작이 없는 최상위 테스트로 다시 뽑는다).
2. 각 대상이 package 수준 변수 대입, `os.Setenv`/`t.Setenv`, `os.Chdir`/`t.Chdir`, 전역 hook 교체, 고정 파일 경로(실행 파일 옆 파일·실행 파일 메타데이터·`t.TempDir()` 밖의 경로) 쓰기를 하지 않는지 구현자가 확인한다. 하는 테스트와 다음은 직렬로 두고 3항 표에 이유를 적는다:
   - 자식 프로세스 진입점: `TestGateSkipProcess`, `TestEngineAffectedProcess` (부모 실행에서는 바로 돌아온다). `TestHelperProcess`는 함수가 아니라 `TestMain`이 가로채는 인자라 표에 넣지 않는다.
   - 고정 경로를 공유하는 테스트: `TestBinaryRevisionPrefersRevisionFile`, `TestBinaryRevisionIgnoresStaleRevisionFile` (둘 다 `os.Executable()+".revision"`을 쓰고 지우며, 뒤의 것은 실행 파일의 시각을 바꾼다, `rebuild_main_test.go:154`·`192`).
   - 실시간 경과를 단언하는 `wait_progress_test.go`의 시간 테스트 (부하 아래 상한이 흔들린다). 시간 단언이 없는 `TestUntilReportsProgressKind`, `TestFixtureProgressUsesLogsAndRequests`는 병렬로 바꾼다.
3. 새 `core/engine/parallel_tests_test.go`에 `TestEngineTestsParallel`을 둔다: package 디렉터리의 `*_test.go`를 `go/parser`로 읽어, `TestMain`을 뺀 모든 `func Test…(t *testing.T)`의 최상위 문장에 `t.Parallel()`(받는 이름은 함수 인자 이름) 호출이 있는지 본다. 없으면 `serialTests map[string]string`(이름 → 이유)에 있어야 하고, 표에 있는데 함수가 없거나 이미 병렬이면 실패한다. 이 테스트 자신도 `t.Parallel()`을 부른다.
4. 병렬로 바꾼 뒤 실패·flake가 나면 그 테스트를 표에 넣지 말고 원인(공유 자원)을 찾아 PR에 적는다. 원인을 고칠 수 없으면 표에 넣고 이유에 그 공유 자원을 적는다.

**완료 조건.** gate exit 0. `TestEngineTestsParallel` 통과, `serialTests` 10개 이하. PR에 바꾸기 전후 첫 병렬 최상위 테스트의 시작 시각(패키지 첫 `run` 기준, `-json`의 `cont`)을 적는다. 변경 허용 경로: `core/engine/`의 `_test.go`만 (production 파일 변경은 범위 위반). touches: `core/engine/parallel_tests_test.go`, `core/engine/gate_affected_test.go`, `core/engine/gate_skip_test.go`, `core/engine/no_land_test.go`, `core/engine/goal_issue_test.go`, `core/engine/task_allowed_test.go`, `core/engine/wait_progress_test.go`. deps: `wake-ticks`, `child-temp-clean`, `run-temp`.

## 3. 자식 프로세스는 fixture 템플릿을 만들지 않는다 (`child-temp-clean`, 테스트만)

1. `TestMain`은 `os.Args`에 `--`가 있으면 (자식 프로세스 모드: `TestHelperProcess`, `TestGateSkipProcess`, `TestEngineAffectedProcess`) `prepareFixtureTemplate`을 부르지 않는다. `TestHelperProcess` 분기는 지금 자리 그대로 두고, 나머지 자식은 `os.Exit(m.Run())`로 돈다. 자식 모드 테스트는 `fixtureTemplate`을 쓰지 않는다 (구현자가 확인한다; 쓰면 그 테스트가 템플릿을 스스로 만들고 지운다).
2. `TestProcessChildLeavesNoTemplate`(`gate_affected_test.go`): `os.Args[0] -test.run=^TestEngineAffectedProcess$ -- args x`를 `TMP`·`TEMP`·`TMPDIR`을 `t.TempDir()`의 하위 디렉터리로 바꾼 env로 실행하고, exit 0과 그 디렉터리가 비어 있음을 확인한다.

**완료 조건.** gate exit 0. 위 테스트 통과. 변경 허용 경로: `core/engine/fixture_test.go`, `core/engine/gate_affected_test.go`. touches: `core/engine/fixture_test.go`, `core/engine/gate_affected_test.go`. deps: 없음.

## 4. run마다 임시 폴더를 주고 지운다 (`run-temp`, production)

1. **경로.** `<ProjectPath>/.theora/tmp/run-<run id>-<종류>`. 종류는 gate면 `gate`, 에이전트면 role 이름이다 (같은 run id로 implementer와 babysitter가 함께 돌 수 있다, `core/engine/watch.go:34`). run id가 0이면 임시 폴더를 주지 않고 지금처럼 엔진의 `TMP`를 물려준다. 경로를 만드는 함수는 새 `core/engine/run_temp.go` 하나에 둔다.
2. **gate.** `runGate`(`core/engine/stages.go:403`)는 `deps.Gate.Run` 직전에 폴더를 만들고(`MkdirAll`) `opts.Env`에 `TMP`·`TEMP`·`TMPDIR`을 그 경로로 넣는다 (`THEORA_BUDGET_FILE`이 있으면 함께 둔다; 지금 코드는 map을 새로 만들어 덮으므로 합친다). `Run`이 돌아오면 결과와 관계없이 `os.RemoveAll`한다. 지우기 실패는 Warn 로그만 남기고 gate 결과를 바꾸지 않는다 (Windows에서 끊긴 자식이 핸들을 잠시 쥘 수 있다; 다음 시작이 다시 지운다). 폴더를 만들지 못하면 `deps.Gate.Run`을 부르지 않고 `runGate`의 기존 오류 반환(정의 읽기 실패와 같은 길)으로 돌려준다.
3. **에이전트.** `agent.Spec`에 `TempDir string`을 둔다. `agentSpecWith`(`stages.go:81`)가 1항의 경로를 채운다 (모든 role이 이 함수를 거친다: implementer·reviewer·maestro·designer·briefer·curator·babysitter). `agent.Run`(`core/agent/loop.go:35`)은 `TempDir`이 있으면 시작에 만들고 끝에(모든 반환 경로, `defer`) 지운다. `runTool`(`core/agent/tools.go:296`)은 `TempDir`이 있으면 `gate.Options.Env`에 `TMP`·`TEMP`·`TMPDIR`을 넣는다. `TempDir`이 비면 지금과 같다.
4. **엔진 시작.** `resetTasks`(`core/engine/reset.go:32`)는 맨 앞에서 `<ProjectPath>/.theora/tmp/run-*`를 모두 지운다 (Reset은 active attempt가 없을 때만 돈다, `reset.go:26`). 하나를 못 지우면 Warn 로그를 남기고 계속한다. `run-` 접두가 아닌 항목은 건드리지 않는다.
5. **문서.** `docs/core/design/06-gate.md`의 환경변수 줄 뒤에 한 단락: 엔진이 돌리는 gate와 에이전트 `run` 도구에는 `TMP`·`TEMP`·`TMPDIR`을 run 전용 폴더 `.theora/tmp/run-<id>-<종류>`로 바꿔 준다. run이 끝나면 지우고, 엔진 시작 때 남은 `run-*`를 지운다 (테스트 임시 파일·`go-build` 작업 폴더가 강제 종료 뒤에 남지 않게).
6. **테스트.**
   - `TestGateRunGetsRunTemp` (새 `core/engine/run_temp_test.go`): 기록하는 가짜 `Gate`로 gate stage 하나를 돌려 `opts.Env`의 `TMP`·`TEMP`·`TMPDIR`이 `run-<gate run id>-gate`이고, `Run` 중에는 폴더가 있으며 돌아온 뒤에는 없음을 확인한다. `THEORA_BUDGET_FILE`과 함께 오는 경우도 확인한다.
   - `TestResetRemovesRunTemp` (같은 파일): `.theora/tmp/run-1-gate/x`와 `.theora/tmp/keep/x`를 만들고 `Reset` 뒤 앞의 것만 없다.
   - `TestRunToolUsesTempDir` (`core/agent`): `TempDir`을 준 `run` 호출의 자식 프로세스가 본 `TMP`가 그 경로이고, `agent.Run`이 끝난 뒤 폴더가 없다.

**완료 조건.** gate exit 0. 위 세 테스트 통과. 변경 허용 경로: `core/engine/run_temp.go`, `core/engine/run_temp_test.go`, `core/engine/stages.go`, `core/engine/reset.go`, `core/agent/types.go`, `core/agent/loop.go`, `core/agent/tools.go`, `core/agent/`의 `_test.go`, `docs/core/design/06-gate.md`. touches: `core/engine/stages.go`, `core/engine/reset.go`, `core/agent/loop.go`, `core/agent/tools.go`. deps: 없음.

## 5. 하지 않는 것

- gate 동시 실행 상한 (`.theora/drafts/gate-cap.md`). 이번 측정에서 CPU가 포화되지 않았다.
- `-parallel` 값 변경. 32에서 더 느렸다.
- production `advanceLocal`의 ref 조회 합치기·캐시. 운영 엔진은 5초 간격과 `Wake`로만 tick하므로 효과가 테스트에 한정되고, 1절이 테스트 쪽 tick 수를 줄인다.
- 실행마다 95/155 s로 갈리는 편차의 원인 조사. 측정 방법(6절)으로 다룬다.
- 엔진 프로세스 자신이 git 실행 중에 죽어 남기는 빈 `theora-hooks-*` (엔진 `TMP` 바로 아래; 콘솔·CLI도 같은 접두를 쓴다). 크기가 0이고 엔진 kill 때만 생긴다. 테스트·gate 안의 것은 4절의 run 폴더에 들어가 함께 지워진다.
- `GOTMPDIR`·`GOCACHE` 위치.
- 실제 git 테스트 수의 추가 축소 (slow-tests 4절 이후 별도 주제).

## 6. 기대와 측정

| | 지금 (4708e030) | Goal 뒤 기대 |
|---|---|---|
| `go test ./core/engine` git 프로세스 (shim) | 15,402 | 12,500 이하 |
| 그중 `rev-parse --verify refs/remotes/fixture/main` | 2,253 | 500 이하 |
| 직렬 구간 (첫 병렬 최상위 테스트 시작까지, 단독) | 약 30–43 s | 10 s 이하 |
| `.theora\tmp`에 남는 `theora-fixture-*` (실행당) | 45 | 0 |
| 강제 종료된 run이 남긴 `Test…`·`go-build…` | 계속 쌓임 (3일 약 1 GB) | 다음 엔진 시작에 0 |
| `core/engine` 단독, 3회 중앙값 | 102 s (95–158) | 85 s 이하 |
| 실제 엔진 gate 전체 중앙값 (착륙 뒤 10건) | 약 145 s | 120 s 이하 |

**측정 방법.** 엔진이 쉬는 동안 `TMP=TEMP=.theora\tmp`, `GOCACHE=.theora\gocache`로 `go test ./core/engine -count=1 -json`을 3회 돌려 중앙값을 쓴다 (`.theora/evidence/gate-tests-20261013b/exp*.sh`). git 횟수는 shim판으로 1회 (`gate-tests-20261013b/gitshim.go`). 실제 gate는 운영 DB `runs`(stage `gate`, `succeeded`)의 시작–끝 시간과 events의 `go test` 출력에서 패키지 시간을 읽는다. 착륙 뒤 운영 세션이 이 절에 적는다.

**측정 결과 (2026-10-13 17:01–17:12 KST, 7a60f64d, 엔진 쉬는 동안; `.theora/evidence/gate-tests-20261013c/summary.txt`).** git (shim) 15,402 → 13,314 (−14%, 목표 12,500 이하 미달), 그중 `rev-parse --verify refs/remotes/fixture/main` 2,253 → 1,447 (목표 500 이하 미달). 직렬 구간: 첫 병렬 최상위 테스트가 2 s에 시작한다 (전 31–43 s), 병렬이 아닌 최상위 테스트 50 → 7. `.theora\tmp`에 남는 것은 매 실행 뒤 `theora-fixture`·`Test*`·`go-build`·`theora-hooks`·`run-*` 모두 0 (전 실행당 fixture 45). `core/engine` 단독은 같은 기계에서 빠른 회차·느린 회차가 번갈아 나오는 현상이 남아 같은 모드끼리 비교한다: shim 135 → 95 s (−30%), 느린 모드 약 155 → 124 s (3회 중앙값, 약 −20%; 목표 85 s 이하 미달). 전 패키지 gate 192 → 157 s (`core/engine` 152 s; engine의 병렬 구간이 바로 시작해 모든 패키지가 겹치므로 `core/gitops` 143 s가 함께 길다). 실제 엔진 gate(운영 DB): 착륙 전 마지막 gate 4084가 79 s(`core/engine` 73 s, 전 106–151 s), 착륙 뒤 gate 4097·4103·4107이 95·26·104 s다 (diff gate라 패키지 수가 달라 착륙 전 중앙값 약 145 s와 바로 비교하지 않는다).

## 7. Task 요약

| id | 종류 | production 줄 | deps |
|---|---|---|---|
| `wake-ticks` | hook + 테스트 | 약 5 | — |
| `run-temp` | 엔진 + agent | 약 40 | — |
| `parallel-tests` | 테스트 | 0 | `wake-ticks`, `child-temp-clean`, `run-temp` |
| `child-temp-clean` | 테스트 | 0 | — |
| `goal-review` | (엔진이 붙인다) | | 전부 |

- `wake-ticks` brief — 왜: 기다리는 테스트가 5 ms마다 tick하고 tick마다 git 2개를 띄워 engine 테스트 git의 약 26%가 헛도는 tick이다. 무엇을: fixture 대기가 엔진 `Wake`·진척 변화·1초 경과 때만 tick한다. 어떻게: `Deps.AfterWake` 관찰 hook 하나와 `waitProgress`의 `wake` 인자.
- `parallel-tests` brief — 왜: `t.Parallel()` 없는 최상위 테스트 50개가 30–60 s 직렬 구간을 만든다. 무엇을: 모두 병렬로 돌고 예외는 이유가 있는 표로만 둔다. 어떻게: 첫 문장 `t.Parallel()`, 표는 AST 테스트 `TestEngineTestsParallel`이 지킨다.
- `child-temp-clean` brief — 왜: 자식 프로세스 테스트마다 fixture 템플릿 저장소를 만들고 지우지 않아 실행당 45개가 남는다 (2.2 GB가 쌓였다). 무엇을: 자식 모드에서는 템플릿을 만들지 않는다. 어떻게: `TestMain`이 `--` 인자를 보고 건너뛰고, 임시 디렉터리가 비는지 확인하는 테스트.
- `run-temp` brief — 왜: 엔진 재시작·전환이 gate와 에이전트의 `go test`를 끊으면 테스트 임시 폴더와 `go-build` 작업 폴더가 지워지지 않고 쌓인다 (3일에 약 1 GB). 무엇을: gate와 에이전트 run마다 전용 `TMP` 폴더를 주고 run이 끝나면 지우며, 엔진 시작 때 남은 것을 지운다. 어떻게: `run-<id>-<종류>` 경로 함수 하나, `runGate`·`agent.Run`·`runTool`의 env, `resetTasks`의 정리.
