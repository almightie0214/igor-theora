# gate가 도는 동안 몇 단계·몇 패키지 끝났는지 로그에 보인다 (gate-progress)

gate 명령 결과를 끝날 때 한꺼번에가 아니라 명령마다 바로 로그에 쓰고, 도는 중인 명령의 단계 n/m과 `go test` 패키지 완료 n/m을 run 행 하나(`runs.progress`)에 덮어써 로그의 gate 머리에 보인다.

이 파일이 이 Goal의 설계 정본이다.

## 0. 관측 (2026-10-12)

사용자 요청: "gate 돌 때에도 로그에 뭔가 자세히 나왔으면 좋겠어. 몇개 중 몇개를 완료했다던가정도라도 나오면 기다릴 맛이 날 것 같은데."

- **gate 출력은 끝난 뒤 한 번에 쓴다.** `core/engine/stages.go:270-326` `gate`는 `runGate`(330-340, `e.deps.Gate.Run`)가 돌아온 뒤 `report.Commands`를 돌며 `tool_result` event를 쓴다(303행). `core/gate/gate.go:47-75` `Run`은 명령을 차례로 `RunCommand`(133행)로 돌리고 stdout·stderr를 메모리(`cappedOutput`, 150-151행)에 모은다. 도는 중 출력을 밖으로 내는 경로가 없다.
- **운영 DB 실측 (읽기 전용).** gate run 3435(2026-10-12 06:56:21~07:04:52, 8분 31초)의 `tool_result` 5개가 모두 `07:04:52`에 쓰였다. 그동안 콘솔 로그에는 `gate-r1 [running]` 머리만 있었다. 최근 후보 gate 10개의 명령별 시간: `go run ./cmd/affected` 0.6–0.9 s, `go build` 0.7–1.7 s, `go vet` 0.3–1.8 s, **`go test` 301–506 s**, `structurecheck` 0.5–1.0 s. affected 패키지는 3–11개. gate run 수는 하루 39–213개(2026-10-11이 213).
- **`go test`는 패키지 결과를 인자 순서로 찍는다.** Go 1.26 `cmd/go/internal/test/test.go:1457-1476`: 패키지가 여럿이고 `-json`이 아니면 패키지별 출력을 모아 두었다가 차례로 내보낸다. run 3435의 stdout은 `ok  	…/cmd/theora	29.275s`, `…/core/agent 14.086s`, … `…/core/engine 503.223s`, `…/core/gitops 107.798s` … 순서였다 (인자 `./cmd/theora ./core/agent … ./core/store`와 같은 순서). 그래서 `ok`/`FAIL`/`?` 줄 수로 센 완료 수는 앞 4개가 30 s 안에 나온 뒤 `core/engine`이 끝날 때까지(약 8분) 4/10에 머문다. 머무는 동안 결과를 기다리는 패키지는 "아직 결과 줄이 없는 첫 인자"다 (affected 목록은 정렬돼 있고 `go test` 인자도 그 순서다).
- **콘솔 로그.** `cmd/theora/console_log.go:100-120` `consoleLogRow`가 run 머리 `run N <label> [status]`에 `gateTargetLabel`(`cmd/theora/gate.go:91-109`, ` · 테스트 대상 N개 패키지`)을 붙인다. 그런데 `core/store/task_log.go:19-23·51-67`의 두 쿼리가 `r.result`를 읽지 않아 `Run.Result`가 늘 비고, 이 표시는 실제 로그에 한 번도 나오지 않는다 (운영 `/api/log/fake-git-tests/gate-skip-passed`의 run 3435 머리에 없음. `TestGateConsoleAffectedCount`는 `store.Run`을 직접 만들어 통과한다). `console.js:641-659` `loadLog`는 갱신마다 모든 run 머리를 받아 `paintRunHeading`으로 다시 쓰므로 머리 문자열이 바뀌면 JS 변경 없이 화면이 따라온다. 병합 tree gate는 merge 행 안의 접힌 `병합 tree gate · run N [status]` 머리다 (§17.38, `console_log.go:75-98`).
- **갱신 주기.** 콘솔은 엔진 tick 완료 통지(`child_signals.go` `AfterTick`)마다 SSE `changed`로 다시 읽는다. 운영 `limits.tick_interval`은 5 s다. 그보다 잦은 기록은 화면에 보이지 않는다.

## 1. gate 패키지: 진행 관찰 (`core/gate/gate.go`)

1. `Options`에 `Observe func(Progress)`를 더한다. nil이면 지금과 똑같다 (`theora gate` CLI, agent `run` tool).
   ```go
   // Progress describes the command Run is executing. Result is set exactly once
   // per entry Run appends to Report.Commands, right after appending it.
   type Progress struct {
   	Step, Steps          int      // 1-based; Steps counts the affected selection too
   	Argv                 []string // as given, before {affected} expansion
   	Packages             int      // {affected} count; 0 when unknown (a "..." pattern)
   	Done, Failed         int      // distinct packages with a result line
   	Next                 string   // first {affected} entry without a result line
   	Result               *CommandResult
   }
   ```
2. **부르는 때.** `Run`은 (a) `report.Commands`에 들어갈 명령(affected 선택 포함)을 시작하기 직전에 `Result` 없이, (b) `report.Commands`에 항목 하나를 붙인 직후에 그 항목을 `Result`로 부른다. 자리 비어 건너뛴 명령(`Skipped`)과 시작 실패(`ExitCode -1`)도 (b)로 한 번 부른다. 그래서 (b)의 `Result` 순서는 `report.Commands`와 같다. `Steps`는 `len(commands)`에 affected를 쓰면 1을 더한 값이다. `Observe`는 동시에 불리지 않는다. stdout 복사 경로는 패키지 진행 스냅샷만 큐에 넣고, 실행 호출자가 프로세스의 출력 drain·종료 대기와 독립적으로 큐를 읽어 콜백을 직렬 호출한다. 종료 대기와 그룹 정리는 별도 process 출력 drain goroutine에서 끝내고 join하며, 남은 진행을 모두 전달한 뒤에 (b)가 온다. 콜백을 실행하는 동안 큐 잠금은 잡지 않는다.
3. **패키지 세기.** `{affected}` 자리를 쓰는 명령만 센다 (theora.gate.json에서 `go test`). 프로세스가 도는 동안 세야 한다: stdout writer(`cmd.Stdout`) 안에서 `Write`가 올 때마다 `cappedOutput`에 넘기는 것과 별도로 줄 단위로 나눠 `^(ok|FAIL|\?)\s+(\S+)` 줄의 둘째 값(import path)을 집합에 넣고, 집합이 커질 때마다 (c) `Result` 없는 스냅샷을 큐에 넣는다. 실행 호출자가 명령 실행 중에도 이를 전달하므로 느린 콜백이 stdout 수집을 기다리게 하지 않는다. 큐에는 원문이 아닌 진행 메타데이터만 들어간다. `FAIL`로 시작한 줄은 `Failed`도 센다. 줄은 1 MiB 출력 상한과 무관하게 모두 본다 (`cappedOutput`이 버린 뒤에도). 4 KiB를 넘는 한 줄은 세지 않는다 (요약 줄은 짧다). `--- FAIL:`·맨 `FAIL`·들여쓴 테스트 출력은 형식이 달라 세지 않는다.
   - `Packages`는 `report.Affected`의 개수, 그 가운데 `...`을 담은 항목이 있으면 0이다 (`./...`이면 총수를 모른다).
   - `Next`는 `Packages > 0`이고 `Done < Packages`일 때 `report.Affected[Done]`이다 (0절: 인자 순서로 찍히므로 결과 줄이 `Done`개 나왔다면 기다리는 것은 `Done`번째 인자다). 세기가 틀려도 표시만 틀린다.
   - 한계: 실패한 테스트가 자기 출력에 `ok <단어>`로 시작하는 줄을 찍으면 하나 더 센다. 표시 전용이라 받아들인다.
4. 바꾸지 않는 것: 명령 실행·출력 캡처·상한·결과(`Report`)·오류. `RunCommand`의 공개 시그니처.

## 2. 엔진: 결과는 바로, 진행은 run 행에 (`core/engine/stages.go`, `core/store`)

1. **`runs.progress TEXT`** 컬럼을 더한다 (NULL 기본). `schema.sql`의 `runs` 끝(`result TEXT,` 뒤)과 `runs_rebuild.go`의 `runsNextSQL`에 같은 줄을 두고, `seq.go` `ensureDisplayColumns` 목록에 `{"runs", "progress", "TEXT"}`를 더한다 (없으면 `ALTER TABLE … ADD COLUMN`, `duplicate column name`은 성공). store에 `SetRunProgress(ctx, id int64, progress string) error`(`UPDATE runs SET progress=? WHERE id=? AND status='running'`, 닫힌 run이면 0행이고 오류가 아니다)를 둔다. `FinishRun`은 progress를 건드리지 않는다.
2. **`gate`의 관찰자.** `runGate`가 `opts.Observe`를 단다.
   - `Result`가 있으면 지금 303행과 같은 `tool_result` event를 그 자리에서 쓴다 (`context.WithoutCancel`, 같은 payload). 첫 쓰기 오류를 기억하고, `Run`이 돌아온 뒤 그 오류가 있으면 지금처럼 그 오류로 stage를 끝낸다.
   - `Result`가 없으면 `SetRunProgress(a.runID, json)`. 값은 `{"step":4,"steps":5,"command":"go test {affected}","at":"<단계 시작 RFC3339>","packages":10,"done":4,"failed":0,"next":"./core/engine"}`다. `command`는 `Argv`의 앞 세 토큰을 공백으로 이은 것, `at`은 그 단계의 (a) 호출 때 `Clock.Now()`. 쓰기 오류는 무시한다 (표시 전용. 다음 호출이 다시 쓴다).
   - `Run`이 돌아온 뒤 `report.Commands` 가운데 (b)로 받지 못한 꼬리(`report.Commands[delivered:]`)는 지금처럼 그 자리에서 쓴다. `Observe`를 부르지 않는 테스트용 `Gate` 구현은 지금과 같은 event를 남긴다.
   - `commandRecord`(`output_event`)·`a.gateOutput`·`a.result`·실패 판정은 지금과 같다. event 내용과 수도 같고 쓰는 시각만 앞당겨진다.
3. **쓰기 양.** gate 한 번에 UPDATE는 단계 시작 수(지금 5) + 패키지 결과 줄 수(affected 3–11개, 저장소 전체 15개)로 20회 안쪽이고 event 수는 지금과 같다. 하루 213 gate여도 UPDATE 4천여 회다. 시간 기준 솎기는 두지 않는다 (줄 수가 상한이다).
4. **병합 tree gate**도 같은 `gate`를 지나므로 같다 (§17.22-1 재실행 포함).
5. **재시작.** 엔진이 gate 중에 죽으면 그 run은 `running`인 채 progress·이미 끝난 명령의 `tool_result`를 갖고 남고, 다음 시작의 `interruptOpenRuns`가 `interrupted`로 닫는다. 새 gate run은 progress 없이 시작한다. 닫힌 run의 progress는 지우지 않는다 (콘솔은 `running`일 때만 읽는다). 지금과 달리 `interrupted` gate run에 끝난 명령의 결과가 남는다 (gate event를 읽는 곳은 콘솔·briefer log뿐이다).

## 3. 콘솔: gate 머리에 진행을 붙인다 (`core/store/task_log.go`, `cmd/theora/console_log.go`)

1. `TaskLog`·`LatestTaskLog`는 run 머리에 `COALESCE(r.progress,'')`(새 `Run.Progress`)와, gate run이면 result 전체가 아니라 `{"affected":…}`만 `Run.Result`에 싣는다 (gate result는 출력 64 KB를 담으므로 5 s마다 다 읽지 않는다. 다른 stage는 지금처럼 빈 값). 이것으로 0절의 죽은 ` · 테스트 대상 N개 패키지`가 끝난 gate 머리에 나온다.
2. `consoleLogRow`(최상위 gate 행)와 `consoleLogRows`의 접힌 병합 tree gate 머리는 run이 `running`이고 progress가 읽히면 끝에 다음을 붙인다 (`gateProgressLabel(run, now)`, 순수 함수):
   - ` · 4/5 go test {affected} · 3분 12초` — 단계/전체, `command`, 그 단계 경과(`now - at`, 60초 미만은 `N초`, 아니면 `M분 S초`).
   - 패키지를 세는 명령이면 이어서 ` · 패키지 4/10 완료` (`packages`가 0이면 ` · 패키지 4개 완료`), `failed > 0`이면 ` (실패 1)`, `next`가 있으면 ` · ./core/engine 결과 대기`.
   - 예: `run 3435 fake-git-tests/gate-skip-passed/a1/gate-r1 [running] · 4/5 go test {affected} · 3분 12초 · 패키지 4/10 완료 · ./core/engine 결과 대기`.
   - progress가 비었거나 JSON이 아니거나 run이 `running`이 아니면 아무것도 붙이지 않는다 (지금 머리 그대로).
3. `now`는 `consoleLog`가 `time.Now()`로 한 번 정해 넘긴다. JS·CSS는 바꾸지 않는다: 머리 문자열은 갱신마다 다시 그려지고(0절), 끝난 명령의 `결과` 줄은 2-2로 event가 앞당겨져 갱신마다 하나씩 붙는다.
4. 바뀌지 않는 것: Task 카드의 단계 표시(`gate · r1`), Task 개요의 run 표, `theora log`·`theora gate` CLI 출력, briefer log tool, 병합 merge 머리의 ` · 병합 tree gate 중`.

## 4. DESIGN 반영

- §5(`05-storage.md`): schema 블록의 `runs`에 `progress TEXT,`(`result TEXT,` 뒤), 3행 migration 예외에 "일곱째는 `runs.progress`(gate-progress)다: open 시 없으면 `ALTER TABLE runs ADD COLUMN progress TEXT`, `duplicate column name`은 성공으로 본다. 재구성 상수 `runsNextSQL`에도 같은 컬럼을 둔다."
- §6(`06-gate.md`) 셋째 문단 뒤에 한 단락 (Task `gate-observe`): "엔진은 명령 결과를 끝나는 대로 `tool_result`로 쓰고, 도는 명령의 단계·`{affected}` 명령의 패키지 결과 줄 수·결과를 기다리는 첫 인자를 run의 `progress`에 덮어쓴다 (명령 시작과 새 결과 줄마다 한 번). 실행·출력·판정은 바뀌지 않는다." 같은 문단의 "콘솔 gate 행은 테스트 대상 패키지 수를 표시한다" 뒤에 (Task `log-progress`): "도는 gate 행 머리는 progress로 `단계/전체 명령 · 경과 · 패키지 n/m 완료 (실패 k) · <패키지> 결과 대기`를 붙인다."

## 5. 하지 않는 것

- `go test -json`으로 바꿔 테스트 단위·순서 무관 진행을 보이기: 저장 출력(`tool_result`·reviewer `GateSummary`·`failedGoPackages`·gate-skip-passed의 `ok` 줄 판정)이 모두 지금 텍스트 형식에 기대고, `-json`은 통과 테스트의 `=== RUN`까지 내보낸다. `core/engine` 한 패키지가 8분을 차지하는 동안 숫자가 멈추는 것은 경과 시간과 `결과 대기` 패키지 이름으로 보인다.
- 직전 gate의 같은 단계 소요를 기준으로 보이기("지난번 5분 36초"), 남은 시간 추정, 진행 막대·칩 모양(JS·CSS). 필요해지면 progress JSON 위에 콘솔만 고친다.
- Task 카드(`gate · r1`)에 진행 붙이기, `theora gate` CLI의 실시간 단계 출력.
- progress 기록의 시간 솎기 (2-3: 줄 수가 상한).

## 6. Task (Goal `gate-progress`)

설계는 이 파일이 정본이다. 테스트는 운영 `.theora/`와 네트워크를 쓰지 않는다. §3.1 상한은 `theora.budget.json`의 측정값으로 올린다. DESIGN §3.5의 딸린 변경을 적용한다. 전체 검사는 gate가 한다.

1. **`gate-observe` — gate 명령 결과를 바로 쓰고 진행을 run에 기록한다** (약 110줄, 테스트 별도) — 1·2절, 4절의 §5와 §6 첫 문장. 완료 조건 테스트: `TestGateObserveProgress`(새 `core/gate/observe_test.go`, `affected_test.go`의 기존 `TestAffectedProcess` 도우미 프로세스에 결과 줄을 찍는 모드를 더해: affected `./a ./b ./c`, 명령 `[build]`·`[test {affected}]`에서 (a) 호출 `Step`이 1·2·3이고 `Steps` 3, test 단계에서 `ok  	m/a	0.1s`·`--- FAIL: TestX`·`FAIL	m/b	0.2s`·맨 `FAIL`·`?   	m/c	[no test files]`를 찍으면 `Done`이 1·2·3, `Failed`가 b 뒤 1, `Next`가 `./b`·`./c`·빈 값 순서; `Result`로 받은 목록이 `report.Commands`와 같음(affected·`Skipped` 포함); 1 MiB를 넘는 출력 뒤의 결과 줄도 센다; affected가 `./...`이면 `Packages` 0·`Next` 빈 값; `Observe`가 nil이면 지금과 같은 `Report`), `TestGateObserveStreamsBeforeExit`(`observe_test.go`, 실제 도우미 프로세스가 `ok  	m/a	0.1s` 한 줄을 찍고 flush한 뒤 표식 파일이 생길 때까지 멈춘다: `Run`을 goroutine에서 돌리고 `Done == 1`·`Next == "./b"`인 호출이 `Run`이 돌아오기 **전에** 온 것을 확인한 뒤 표식을 만들어 풀어 준다. 출력을 `cmd.Wait()` 뒤에 한꺼번에 세는 구현은 이 테스트에서 시간 초과로 실패한다), `TestStoreRunProgress`(`runs_test.go`; 옛 DB·재구성 단언은 `seq_test.go`·`runs_rebuild_test.go`에 둘 수 있다: `SetRunProgress`가 running run에만 쓰고 닫힌 run은 0행·오류 없음; `runs.progress` 없는 옛 DB를 `Open`하면 컬럼이 생기고 두 번째 `Open`과 동시 `Open`이 성공; stage 재구성이 필요한 옛 runs에 progress가 있어도 재구성이 값을 보존), `TestGateWritesProgressWhileRunning`(`core/engine` 새 `gate_progress_test.go`, `restart_stages_test.go`처럼 `f.deps.Gate`에 `Observe`를 부르는 scripted gate를 넣고: 둘째 단계에서 `Done` 1을 알린 뒤 멈춘 동안 그 gate run이 `running`이고 `progress`의 `step` 2·`done` 1·`next`, event는 첫 단계의 `tool_result` 하나뿐; 풀어 준 뒤 event가 명령 수만큼 순서대로이고 result의 `output_event`가 지금과 같음; 병합 tree gate run에도 progress가 있음; `Observe`를 부르지 않는 gate는 지금과 같은 event를 남김. git 결과를 보지 않으므로 `newFixture`가 가짜든 실제든 같은 단언이다), 기존 `core/gate`·`core/store`·`core/engine` gate 테스트와 `TestSchemaMatchesDesign` 통과. 변경 허용 경로: `core/gate/gate.go`, `core/gate/affected_test.go`, `core/gate/observe_test.go`, `core/store/schema.sql`, `core/store/runs.go`, `core/store/runs_rebuild.go`, `core/store/seq.go`, `core/store/runs_test.go`, `core/store/runs_rebuild_test.go`, `core/store/seq_test.go`, `core/engine/stages.go`, `core/engine/gate_progress_test.go`, `docs/core/design/05-storage.md`, `docs/core/design/06-gate.md`, `theora.budget.json` (경로 접두사 목록, 카드 `allowed`와 같다). touches: `core/gate/gate.go`, `core/store/schema.sql`, `core/store/runs.go`, `core/store/runs_rebuild.go`, `core/store/seq.go`, `core/engine/stages.go`, `docs/core/design/05-storage.md`, `docs/core/design/06-gate.md`. deps: `fake-git-tests/gate-skip-passed`.
   brief — 왜: gate가 5–8분 도는 동안 로그에 아무것도 없고 결과 다섯 줄이 끝에 한꺼번에 붙는다. 무엇을: 명령 결과를 끝나는 대로 쓰고, 도는 명령의 단계와 `go test` 패키지 결과 줄 수를 run 행의 `progress`에 덮어쓴다. 어떻게: `gate.Options.Observe` 콜백을 시작·결과 줄·끝에 부르고, 엔진이 끝은 `tool_result`로, 나머지는 `SetRunProgress`로 쓴다.
2. **`log-progress` — 로그의 gate 머리에 진행을 붙인다** (약 50줄, 테스트 별도) — 3절, 4절의 §6 둘째 문장. 완료 조건 테스트: `TestConsoleLogGateProgress`(`console_log_gate_test.go`: `gateProgressLabel`이 고정 `now`로 ` · 4/5 go test {affected} · 3분 12초 · 패키지 4/10 완료 · ./core/engine 결과 대기`, `failed` 1이면 ` (실패 1)`, `packages` 0이면 `패키지 4개 완료`, 패키지 없는 단계는 단계·경과만, 59초는 `59초`; `running`이 아니거나 progress가 비었거나 JSON이 아니면 빈 값; 최상위 gate 행과 접힌 병합 tree gate 머리 둘 다에 붙음), `TestTaskLogReadsGateProgress`(`core/store/task_log_test.go`: `TaskLog`·`LatestTaskLog`의 run 머리에 `Progress`와 gate run의 `Result` `{"affected":[…]}`(출력 필드 없음)가 있고, gate가 아닌 run의 `Result`는 빈 값; 그 행으로 만든 끝난 gate 머리에 ` · 테스트 대상 N개 패키지`), 기존 `TestConsoleLog*`·`TestGateConsoleAffectedCount`·`task_log` 테스트 통과. 변경 허용 경로: `core/store/task_log.go`, `core/store/runs.go`, `core/store/task_log_test.go`, `cmd/theora/console_log.go`, `cmd/theora/console_log_gate_test.go`, `cmd/theora/gate_affected_test.go`, `docs/core/design/06-gate.md`, `theora.budget.json` (경로 접두사 목록, 카드 `allowed`와 같다). touches: `core/store/task_log.go`, `core/store/runs.go`, `cmd/theora/console_log.go`, `docs/core/design/06-gate.md`. deps: `gate-observe`.
   brief — 왜: 진행이 run 행에 쓰여도 화면에 보이지 않으면 소용없고, 지금 gate 머리의 `테스트 대상 N개 패키지`도 store가 result를 안 읽어 나온 적이 없다. 무엇을: 도는 gate 머리에 `단계/전체 · 경과 · 패키지 n/m 완료 (실패 k) · <패키지> 결과 대기`를 붙이고, 끝난 gate 머리의 패키지 수를 살린다. 어떻게: `TaskLog`가 progress와 gate result의 affected만 읽고, `consoleLogRow`가 순수 함수로 머리 문자열을 만든다 (JS는 그대로).

이 Goal은 Goal `fake-git-tests`의 Task `gate-skip-passed`(같은 `core/gate/gate.go`·`core/engine/stages.go`·`06-gate.md`를 고친다)에 의존한다.
