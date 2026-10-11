### 17.43 engine 분할 1단계: briefer와 release 문안을 패키지로 뺀다

**관측 (2026-10-10, 91f74e99).** `core/engine` production은 52파일 8,277 logical lines로 §3.1 패키지 상한(8,277)과 같고, 테스트는 90파일 15,595 logical lines(테스트 함수 302개)다. 상한은 Phase 1의 3,000에서 여러 번 측정값으로 올랐다. "쪼개지 말고 상한을 올린다"는 결정은 상한을 조금 넘을 때 내린 것이고 지금은 그 두 배를 넘으므로 분할을 다시 한다. 목적은 구조와 agent의 읽기 비용(§12)이며 gate 시간이 아니다 (gate 시간은 #548·§17.41·#553이 따로 다뤘다). `core/` 아래 패키지는 정확히 10개(agent, claude, codex, config, engine, gate, gitops, graph, policy, store)라 새 패키지는 같은 PR에서 §3.1 패키지 수를 올려야 한다. 분할은 단계로 나눈다 (사용자 결정).

`*Engine` 메서드가 없는 파일과 briefer 파일을 파일 단위 식별자 참조(go/types)로 확인했다. "engine 의존"은 그 파일이 쓰는 같은 패키지의 다른 파일 식별자다.

| 파일 | 줄 | `*Engine` 메서드 | engine 의존 | 판정 |
| --- | ---: | ---: | --- | --- |
| `brief_log.go` | 141 | 0 | `briefCut` | briefer로 |
| `brief_reads.go` | 128 | 0 | `briefActions`가 `*Engine`을 쥐고 `deps.Store`·`Wake`만 쓴다 | briefer로 (Store와 `Wake` 함수를 받는다) |
| `brief_task.go` | 49 | 0 | `deps.Store` | briefer로 |
| `brief_packet.go` | 125 | 3 | `deps.Store`·`deps.Clock`·`state`/`stateMu`·`ref`·`TaskHandedOver` | 얇은 `briefPacket`만 남기고 briefer로 |
| `brief.go` | 115 | 4 | `closeStage`·`agentSpec`·`pauseAuth`·`maestroJob`·`canStart` | engine에 남는다 (run 수명) |
| `release_text.go` | 160 | 0 | `gateText`(`stages.go`) 하나 | release로 (`gateText`는 gate로) |
| `conversation_events.go` | 90 | 0 | 없음 | 남긴다: engine 안의 소비자가 restart·inherit·answer뿐이라 2단계에서 그 묶음과 같이 옮긴다 (`cmd/theora`도 `CompactRequests`·`RunRequestEvents`를 쓴다) |
| `declarations.go` | 69 | 0 | 없음 | 남긴다: 소비자가 `relevant*.go`의 `*Engine` 메서드뿐이고 69줄로 패키지를 만들면 읽기 비용이 는다 |
| `maestro_actions.go` | 66 | 0 | 구조체가 `*Engine`을 쥐고 `e.mu`·`deps.Store`·`Wake`를 쓴다 | 2단계 |
| `maestro_packet.go` | 174 | 4 | `readPatch`·`deps.Store`·`deps.Logger`·`ref` | 2단계 (메서드 없는 파일이 아니다) |
| `restart_order.go` | 181 | 0 | `conflictContinue`·`succeededCandidate`·`mergeContinue`·`providerFailure`·`attemptRunResult`·`fixTrigger`·`integrationGate` | 2단계 |
| `types.go` | 216 | 0 | `Engine`·`Deps`·`Clock`을 정의한다 | engine에 남는다 |

밖에서 쓰는 식별자: `cmd/theora`는 `engine.BriefEventSummary`(`console_log_summary.go`)와 `engine.TaskHandedOver`(`console_snapshot.go`·`telegram_notices.go`), `engine.CompactRequests`(`events.go`)·`engine.RunRequestEvents`(`output.go`), 테스트에서 `engine.RunRequests`를 쓴다. briefer 파일의 core import는 `brief_log.go`의 `codex`(`codex.Response`)와 `store`, `brief_log_test.go`의 `gate`(`gate.CommandResult`)와 `store`, 나머지의 `graph`·`store`다. release 문안 식별자는 engine 안(`release.go`·`release_input.go`·`release_run.go`)과 `release_text_test.go`만 쓴다. `gateText`는 `stages.go`·`reset.go`·`release_text.go`가, `gateOutputLimit`은 그 밖에 `inherit.go`(`attemptNotice`)가 쓰고, 테스트는 `gate_feedback_test.go`·`history_test.go`가 쓴다.

**결정.** 두 Task로 패키지 둘을 만든다. 동작은 바뀌지 않는다: 같은 입력에서 packet·도구 응답·PR 본문·코멘트·fix Goal 문자열은 바이트 단위로 지금과 같다.

1. **`core/briefer` (Task `briefer-package`).** `brief_log.go`·`brief_reads.go`·`brief_task.go`·`brief_packet.go`의 내용을 `core/briefer/log.go`·`reads.go`·`task.go`·`packet.go`로 옮긴다. 수출하는 것:
   - `EventSummary(event store.Event) (string, string)` (지금의 `BriefEventSummary`).
   - `Actions struct { Ctx context.Context; Store *store.Store; ID int64; Wake func() }`와 메서드 `Task`·`Log`·`Usage`·`Tell`. `agent.BriefActions`(agent가 정의한 interface)를 구조로 만족한다. `Tell`은 새로 기록했을 때만 `Wake`를 부른다 (지금의 `e.Wake()`).
   - `PacketInput struct { Briefing store.Briefing; Now time.Time; State string; HandedOver func(context.Context, graph.Task) (bool, error) }`와 `Packet(ctx context.Context, s *store.Store, in PacketInput) (string, error)`. `State`는 `run.state` 줄에 그대로 쓰는 JSON이고, `HandedOver`는 Inbox의 escalate·limit 알림을 보일지 정할 때 지금의 `TaskHandedOver` 자리에서 부른다.
   - 나머지(`briefTaskRef`·JSON·자르기·`taskView`·status·task 행·Inbox)는 수출하지 않는다. 시각은 `in.Now`만 쓰고 `time.Now`를 부르지 않는다. goroutine·패키지 전역 상태가 없다.

   engine에 남는 것: `brief.go`의 `startBrief`·`collectBrief`·`runBrief`·`resetBrief`·`briefRef`와 같은 서명의 `(e *Engine) briefPacket(ctx, b store.Briefing) (string, error)`. 이 메서드는 `e.deps.Clock.Now()`를 읽고, `e.stateMu`를 쥔 채 `e.state`를 JSON으로 만든 뒤 놓고, `HandedOver`에 `TaskHandedOver(ctx, e.deps.Store, task)`를 넘겨 `briefer.Packet`을 부른다. `runBrief`는 `spec.Brief = briefer.Actions{Ctx: ctx, Store: e.deps.Store, ID: b.ID, Wake: e.Wake}`다. `TaskHandedOver`·`MaestroBlockingRun`은 `maestro.go`에 그대로 둔다 (maestro가 쓰고 2단계 대상이다). `cmd/theora/console_log_summary.go`는 `briefer.EventSummary`를 쓴다.

2. **`core/release` (Task `release-text-package`, 1 뒤).** `release_text.go`를 `core/release/text.go`로 옮기고 이름에서 패키지 이름을 뺀다: `ReleaseGoal`→`Goal`, `ReleaseInput`→`Input`, `BuildReleasePacket`→`Packet`, `BuildReleasePRBody`→`PRBody`, `BuildReleaseComment`→`Comment`, `BuildReleaseFixGoal`→`FixGoal`. 수출하지 않는 함수(`releaseExcerpt` 등)는 수출하지 않은 채 둔다. engine의 `release.go`·`release_input.go`·`release_run.go`는 `release.` 이름을 쓴다 (패키지 이름을 가리는 지역 변수 `release`가 있으면 그 이름만 바꾼다). 2단계에서 release run이 이 패키지로 온다.

   `gateText`는 gate 출력을 64 KiB로 자르는 문자열이라 `core/gate/text.go`로 옮긴다: `const TextLimit = 64 << 10`, `type Text struct`(지금의 `buf`·`total`), `(*Text).Add(part string)`(지금의 `write`), `(*Text).String() string`(지금의 `string`). 자르는 위치와 `\n[truncated N bytes]` 표식은 같다. `stages.go`·`reset.go`·`core/release`가 `gate.Text`를, `inherit.go`의 `attemptNotice`가 `gate.TextLimit`을 쓴다 (그 함수의 매개변수 `gate`가 패키지 이름을 가리므로 매개변수 이름만 바꾼다).

3. **import 방향 (§2.2, `core/policy`).** Task 1 뒤 `cmd/theora → … , briefer`, `engine → … , briefer`, `briefer → codex, gate, graph, store` (`codex`는 `EventSummary`의 `codex.Response`, `gate`는 옮기는 `log_test.go`의 `gate.CommandResult`. policy는 테스트 파일의 import도 검사한다). Task 2 뒤 `engine → … , release`, `release → agent, gate, graph, store`. 역방향(`briefer`·`release` → `engine`)과 `cmd/theora → release`는 금지다. §3.2의 `time.Now`·`time.Sleep` 금지와 §3.4-6 검사는 `core/briefer`·`core/release`에도 적용한다 (engine에서 옮긴 코드다).

4. **예산 (§3.1, `core/policy`).** 패키지 수는 Task 1에서 11, Task 2에서 12. 각 Task는 `core/<pkg>` 하나의 상한을 분할 뒤 가장 큰 패키지(engine)의 측정값으로 **내리고**(분할로 줄인 몫이 다음 기능에 말없이 다시 쓰이지 않게. 다음 기능은 지금처럼 측정값으로 올린다), `core/**` 합계 상한은 측정값으로 고친다 (파일 머리·import 줄만큼 늘 수 있으며 Task 시작 시점 base 측정값+60을 넘으면 그 Task가 잘못 옮긴 것이다). 예상: engine Task 1 뒤 약 7,840, Task 2 뒤 약 7,640.

**Task 1 분할 뒤 측정.** `core/engine` production 7,891 logical lines, `core/briefer` 447, `core/**` 합계 19,723, 패키지 수 11. 이전 상한: 패키지 8,321, 합계 19,707, 패키지 수 10 (§17.44 포함 base).

**Task 2 분할 뒤 측정.** `core/engine` production 7,692 logical lines, `core/release` 160, `core/gate` 326, `core/**` 합계 19,732, 패키지 수 12. 이전 상한: 패키지 7,891, 합계 19,723, 패키지 수 11. Task 시작 시점 base 합계 19,723 대비 +9 (허용 증가 기준 19,723+60=19,783 이하).

**완료 조건.**
- Task 1: `TestPacketWithoutEngine`(`core/briefer`: `t.TempDir()`의 `store.Open`에 Goal 하나·Task 하나를 넣고 고정 `Now`·`State` `{"x":1}`·호출 수를 세는 `HandedOver`로 `Packet`을 부르면 `# Briefing`·`Now: <Now의 RFC3339 UTC>`·`run.state: {"x":1}`·그 Task 행·`# Finish`가 있다), `TestActionsTellWakesOnce`(같은 store에서 `StartRun`으로 run이 하나 있는 Task에 같은 `ID`로 `Tell` 두 번: 첫 응답 `전달했습니다`·두 번째 `이미 전달됨`, `Wake`는 한 번, 예약 briefing Task를 가리키는 ref는 오류이고 `Wake`를 부르지 않는다), `brief_log_test.go`를 옮긴 `core/briefer/log_test.go`(테스트 함수 이름 그대로), `TestPolicyImports`에 추가한 사례(`engine_briefer`·`command_briefer`·`briefer_codex` 허용, `briefer_engine` 금지).
- Task 2: `release_text_test.go`를 옮긴 `core/release/text_test.go`(테스트 함수 이름 그대로), `TestGateTextBound`를 옮긴 `core/gate/text_test.go`, `TestPolicyImports`에 추가한 사례(`engine_release` 허용, `release_engine`·`command_release` 금지).
- 두 Task 모두: 옮기지 않은 기존 테스트는 옮긴 식별자의 참조만 바꾸고(`briefActions{ctx: c, e: f.e, id: n}` → `briefer.Actions{Ctx: c, Store: f.db, ID: n, Wake: f.e.Wake}`, `briefJSON` → `brief_test.go`의 테스트용 함수, `gateText`·`gateOutputLimit` → `gate.Text`·`gate.TextLimit`) 단언·시나리오는 바꾸지 않고 통과한다. `go run ./cmd/structurecheck -root .`에 hard finding이 없고 `theora gate` exit 0.

**변경 허용 경로.**
- Task 1: 새 `core/briefer/**`, `core/engine/brief.go`, 지우는 `core/engine/brief_log.go`·`brief_reads.go`·`brief_task.go`·`brief_packet.go`·`brief_log_test.go`, `core/engine/brief_packet_test.go`·`brief_retry_test.go`·`brief_test.go`(위 참조 교체만), `cmd/theora/console_log_summary.go`(import와 호출 한 줄), `core/policy/*_test.go`(방향·시계 대상·상한·패키지 수와 사례), `docs/core/DESIGN.md`(§2.1 디렉터리 블록에 새 패키지 한 줄과 패키지 수 문장, §2.2 방향 블록, §3.1 측정한 상한과 패키지 수, §3.2·§3.4-6의 시계 대상, 이 절에 측정값 기록만).
- Task 2: 새 `core/release/**`, 새 `core/gate/text.go`·`core/gate/text_test.go`, `core/engine/stages.go`·`reset.go`(`gateText` 제거·교체만), `core/engine/inherit.go`(`gateOutputLimit` 참조·import 교체와 `attemptNotice` 매개변수 이름만), `core/engine/release.go`·`release_input.go`·`release_run.go`(이름 교체만), 지우는 `core/engine/release_text.go`·`release_text_test.go`, `core/engine/gate_feedback_test.go`(`TestGateTextBound` 제거와 참조 교체만)·`history_test.go`(참조 교체만), `core/policy/*_test.go`, `docs/core/DESIGN.md`(Task 1과 같은 곳).

**나중 (별도 설계).** 2단계: scheduler가 부르는 묶음 — release run(`release.go`·`release_input.go`·`release_run.go`, 약 560줄), maestro(`maestro*.go`, 약 680줄), restart·inherit(`restart*.go`·`inherit*.go`와 `conversation_events.go`, 약 1,840줄) — 을 패키지로 옮긴다. 이들은 `attemptState`·`closeStage`·`deps`·`providerMu` 등 engine 내부를 쓰므로 새 경계에서 engine이 쓰는 쪽(소비자)이 interface를 정의해야 하며, 1단계 측정 뒤 따로 설계한다. 3단계(선택): fixture 기반 engine 테스트를 영역별 패키지로 나누려면 수출하는 테스트 fixture 패키지가 필요하고 그것도 패키지 한 칸을 쓴다.

