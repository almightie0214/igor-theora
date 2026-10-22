# Claude 캐시를 5분으로 쓰고 대기 중 읽어서 살린다 (cache-refresh)

_revision 6 (2026-10-23): main 4e1226b9 기준 갱신 — console-feature-split로 `appendModelEvent`가 `console.js.d/52-log.js`, route 로그 시나리오가 `console_route_log_test.mjs`로 옮겨 경로를 고침. cache-record가 끝나 §1의 6 근거를 지금 코드로 바꿈. Hive의 Chat Completions encode도 Refresh를 무시함을 적음. §1 근거를 줄 번호 없이 파일·함수 이름으로만 댄다(r6·r7에서 줄 번호가 거듭 낡음)._

_revision 5 (2026-10-21): r4 지적 반영 — 콘솔 JS(`console.js`의 `appendModelEvent`)가 Refresh 쌍을 한 행 `캐시 갱신`으로 그리고 `(빈 응답)`·`모델 전환` 행을 만들지 않도록 Task 1에 `console.js`·`console_project_route_test.mjs`·`TestConsoleNavigation`을 더함. DESIGN에는 동작·상수·이유만 쓰고 표본 수·백분위는 이 설계 파일에만 남긴다._

_revision 4 (2026-10-21): r3 지적 반영 — 응답에 실제 송신 Effort·ServiceTier를 남기고(CacheTTL은 cache-ttl-key가 이미 남김) Refresh는 그 값을 그대로 보내며 fileProvider가 되덮지 않는다. Refresh에서 quota 헤더 저장과 고정 계정의 사용량 한도 검사·reasoning 필터는 유지하고 계정 전환·rejected 갱신·fallback·인증 대기·cache_keys 기록만 생략한다. round 사이 refresh 사용량을 `store.AddRunUsage`로 종료된 implement run의 열에 더한다. 루프 worker는 ToolCall 기록부터 finishCall까지 전 구간(delegate·Join 대기 포함)이다. 콘솔 로그가 Refresh 행을 `캐시 갱신`으로 보인다. 카드의 `hit_5_60` 해석을 삭제하고 Refresh events로 확인한다. §8.6을 수정 목록에 넣는다._

_revision 3 (2026-10-21): r2 지적 반영 — 계정 고정, Refresh 쌍의 투명성, `round_stages.go` 수명 관리, 채팅 제외, 실패 시 중단._

_revision 2 (2026-10-21): 실측으로 r1의 "접두 1h 고정"과 "submit 시점 1h refresh"를 버리고 keep-alive만 남김._

Claude 캐시 유지 시간은 5분(`cache.claude_ttl: 5m`, cache-ttl Goal의 설정)으로 쓰고, 같은 대화가 5분 넘게 비는 두 자리에서 마지막 요청을 그대로 `max_tokens: 1`로 다시 보내(refresh) 접두를 살린다. 자리는 (1) implementer run이 끝난 뒤 다음 round까지의 capture·gate·review 대기, (2) implementer의 4분 30초를 넘기는 tool 호출 처리다. refresh는 `codex.Request.Refresh` 하나로 표현하는 기능이라 뒤에 다른 자리가 필요해지면 호출만 더한다. 실측 run 모양으로 계산한 비용은 1h 단독 대비 Task implement −15.2%(Claude run)·−22.0%(codex 모양), 설계 대화 −18.3%다.

## 0. 결과

사용자 요청(2026-10-21): "컴팩션 후에도 가능한 한 기존 캐시를 가져갈 수 있는 방안" → "캐시 설정을 5분으로 낮추는 중인데 컴팩션이 5분을 넘기면 캐시가 다 죽는 거 아닌가, 평소 5분으로 쓰다가 한 번만 60분으로 늘릴 수 있나" → 실측 비교 뒤 "5분 + KA로 가자. 사람의 대기는 앞으로 점점 없어지게 만들 거니까."

- `codex.Request`와 `codex.Response`에 `Refresh bool`이 생기고, `codex.Response`에 실제 송신한 `Effort`·`ServiceTier`가 남는다(`CacheTTL`은 이미 남는다). Claude encode는 Refresh면 `max_tokens: 1`을 쓰고 그 밖(system·tools·messages·cache_control·thinking·output_config)은 같은 요청의 본문과 바이트 단위로 같다. Responses·Chat Completions encode는 무시한다. Refresh 대상은 모델 이름과 무관하게 provider id가 `claude`인 요청뿐이다. 응답은 `incomplete`(stop max_tokens)가 정상이며 호출자는 Items를 버리고 응답에 `Refresh: true`를 두어 기록한다. Claude usage의 `cache_creation` 5m/1h 분해가 `Usage.CacheWrite5m`·`CacheWrite1h`로 남고 다른 provider는 0이다.
- Refresh 요청은 호출자가 마지막 본 요청의 Instructions·Items·Tools·CacheKey·RunID를 그대로 쓰고 `Provider`·`Model`·`Effort`·`ServiceTier`·`CacheTTL`을 마지막 본 응답에 남은 값으로 채우며 `Fallback`을 비운다. `fileProvider.Complete`는 Refresh 요청을 그 CacheKey에 기록된 마지막 계정으로만 보내고 요청의 model·effort·service tier·CacheTTL을 되덮지 않는다. 기록이 없거나 계정이 rejected·exhausted이거나 기록의 provider·model이 요청과 다르거나 그 계정·모델에 사용량 한도 skip(`quotaSkip`)이 걸려 있으면 보내지 않고 `codex.ErrRefreshSkipped`를 돌려준다. 보낸 뒤 응답·429의 quota 헤더는 §8.5대로 저장하되 계정 상태(active·rejected·exhausted)·cache_keys 기록·fallback 순회·Tried는 바꾸지 않는다. reasoning 필터(계정 전환 뒤 자기 reasoning 제외)는 본 요청과 같이 적용한다. 엔진의 `observedProvider`는 Refresh 요청의 오류·`failed` 응답에 backoff·인증 대기를 걸지 않는다.
- Refresh 쌍은 기록에만 남고 상태를 바꾸지 않는다. 재기동의 대화 복원(`conversationFromEvents`)은 Refresh 요청을 snapshot으로 삼지 않고 그 응답 Items·`MeasureInput`을 적용하지 않는다(요청 참조 인덱스는 유지). 예산 이월(`stageSpent`)은 Refresh 쌍을 토큰·target에서 빼고 `first`·`afterCompaction` 상태를 바꾸지 않는다. 실행 시간(`implementDuration`)·마지막 target(`lastResponseTarget`)·stages.go Sink의 `a.priorTarget`·답 전달(`answer.go`)의 대화·계정 reasoning 기록(`account_state.go`)은 Refresh 요청·응답을 건너뛴다. cache-record(cache-ttl Goal)는 Refresh 응답을 판정하지 않고, 같은 run에서 성공한 refresh 뒤 첫 본 응답도 판정하지 않는다. 다음 round의 첫 응답은 run의 첫 응답이라 이미 판정 대상이 아니다. 콘솔 로그는 Refresh 쌍을 `캐시 갱신` 행 하나로 보인다: `ScreenEvents` projection이 요청·응답에 `Refresh`를 넣고, `consoleLogEvent`가 그 행의 라벨을 `캐시 갱신`으로 두며, `console.js.d/52-log.js`의 `appendModelEvent`는 Refresh 요청에서 대기 표시를 바꾸지 않고 Refresh 응답을 라벨 `캐시 갱신`·토큰 사용량만 있는 한 행으로 그리고 `(빈 응답)`·`모델 전환` 행과 `responseModel` 갱신을 하지 않는다. CLI 원문 로그는 필드를 그대로 보인다.
- **round 사이 대기(Task 3).** implement stage가 성공하면 `roundStages`가 그 자리에서 run id·마지막 본 요청(응답의 Effort·ServiceTier·CacheTTL 포함)·마지막 응답 target·마지막 요청 시작 시각·provider를 고정한 snapshot으로 keep-alive goroutine을 시작하고, capture·gate·review를 돌리는 동안 마지막 요청(또는 직전 성공 refresh 요청) 시작 뒤 4분 30초마다 Refresh를 보낸다. target provider가 claude일 때만, implement run의 마지막 요청 시작에서 60분까지다. `roundStages`의 모든 반환(review 통과·거부, gate 실패, capture 조기 종료, 오류, ctx 취소)에서 cancel하고 join한 뒤 돌아가므로 다음 implement·merge와 겹치지 않는다. 60분 deadline은 진행 중 호출도 취소한다. 요청·응답은 고정한 implement run의 events에 `model_request`·`model_response`(Refresh)로 남고 사용량은 `store.AddRunUsage`로 그 run의 사용량 열에 한 번 더해져 `theora usage`·비교 장부에 든다. blocked·paused에는 보내지 않는다.
- **tool 호출 처리 중(Task 2).** implementer 루프의 `executeCall`은 ToolCall을 기록한 뒤 worker를 시작하고 `finishCall`(또는 종료 처리) 전에 모든 경로(정상·tool 오류·ctx 취소)에서 cancel+join한다. 그 구간은 tool 실행, `delegate`의 lane 대기, `submit`·`ask_user`의 `Join` 대기를 모두 포함한다(모두 끝난 뒤 대화가 이어질 수 있는 대기다). worker는 마지막 본 요청(또는 직전 성공 refresh 요청) 시작 뒤 4분 30초마다 같은 Refresh를 보낸다. `lastTarget.Provider == "claude"`이고 ctx가 살아 있을 때만이다. 사용량은 `addUsage`로 run 사용량에 더하되 실행 예산(§7.6)·`lastTarget`·`lastInput`·`skipInput`·`responses`·무진전 상태·`Result.Last`는 바꾸지 않는다. designer·assistant·maestro·reviewer·curator 루프와 compaction delta에는 보내지 않는다.
- refresh의 오류(ErrRefreshSkipped 포함)·`failed` 응답·취소는 WARN(엔진) 또는 note(루프) 뒤 무시하고 그 대기의 keep-alive를 끝낸다. 즉시 재호출하지 않는다. run·attempt 결과는 바뀌지 않는다.
- 간격 4분 30초와 상한 60분은 DESIGN의 상수다. 설정 키를 두지 않는다.
- 확인:
  1. `go test ./core/claude -run '^TestMessagesProtocol$' -count=1` exit 0. Refresh 요청의 본문이 `max_tokens: 1`이고 그 밖은 같은 요청의 본문과 같은 경우, Responses 본문이 Refresh에 영향받지 않는 경우, usage의 `cache_creation` 분해가 디코드되고 `Input`은 종전처럼 input+read+creation인 경우가 들어 있다.
  2. `go test ./cmd/theora -run '^TestAccountSelection$' -count=1` exit 0. 성공 응답에 송신 Effort·ServiceTier가 남는 경우, Refresh 요청이 CacheKey의 마지막 계정으로만 가며 요청의 model·effort·TTL이 그대로인 경우, 기록 없음·계정 rejected·provider 불일치·사용량 한도 skip에 ErrRefreshSkipped이며 다른 계정을 시도하지 않는 경우, Refresh의 `failed` 응답·오류 뒤 계정 상태·cache_keys가 그대로이고 quota 헤더는 저장되는 경우가 들어 있다.
  3. `go test ./cmd/theora -run '^TestConsoleLog$' -count=1`, `go test ./cmd/theora -run '^TestConsoleNavigation$' -count=1` exit 0. 서버 요약에 Refresh 요청·응답이 `캐시 갱신` 라벨로 나오는 경우, 콘솔 DOM에서 Refresh 쌍이 `캐시 갱신` 한 행으로 그려지고 `(빈 응답)`·`모델 전환` 행이 생기지 않는 경우가 들어 있다.
  4. `go test ./core/engine -run '^TestRestart$' -count=1`, `go test ./core/engine -run '^TestProviderAdmission$' -count=1` exit 0. Refresh 쌍이 끝에 붙은 implement run의 복원이 쌍이 없을 때와 같은 대화·이월 토큰·실행 시간·priorTarget을 주는 경우, Refresh 요청의 오류·failed 응답이 backoff·인증 대기를 만들지 않는 경우가 들어 있다.
  5. `go test ./core/agent -run '^TestAgentLoop$' -count=1` exit 0. 가짜 시계로 implementer tool이 4분 30초를 넘기면 마지막 본 요청과 Items·Instructions·Tools가 같고 Provider·Model·Effort·ServiceTier·CacheTTL이 마지막 응답 값인 Refresh 요청·응답이 tool 결과 앞에 기록되고 사용량이 Result 사용량에는 더해지되 예산 토큰·lastInput·무진전 상태에는 영향이 없는 경우, 9분을 넘기면 두 번인 경우, 마지막 provider가 codex이거나 역할이 designer이면 없는 경우, refresh 오류가 note로 남고 그 뒤 같은 호출 중에는 다시 보내지 않으며 tool 결과·run 결과는 그대로인 경우, 성공한 refresh 뒤 첫 본 응답에 cache-record의 `Cache` 키가 없는 경우가 들어 있다.
  6. `go test ./core/engine -run '^TestTaskAttempt$' -count=1`, `go test ./core/store -run '^TestUsageQueries$' -count=1` exit 0. 가짜 시계로 capture·gate·review 대기가 4분 30초를 넘기면 implement run의 events 끝에 Refresh 요청·응답이 붙고 그 run의 사용량 열이 한 번 늘며, review가 거부로 끝나 다음 round의 implement가 열리기 전에 멈추는 경우, review 통과 뒤 merge 중에는 없는 경우, 60분 상한 뒤 없는 경우, 마지막 provider가 codex이면 없는 경우, 첫 refresh 오류 뒤 같은 대기에 다시 보내지 않는 경우, `AddRunUsage`가 종료된 run의 열에 더하고 `Usage`·attempt 장부에 드는 경우가 들어 있다.
  7. 전체 검사는 gate가 한다. 적중 효과는 §4의 운영 DB 확인이다.

### 관측 (2026-10-21, main cd1597b0, 운영 DB 읽기 전용 + Claude API 실험)

**캐시 동작 실험** (Opus 5.5, API key 계정, 접두 약 3.5k 토큰, 모든 요청 `max_tokens` 0 또는 1, adaptive thinking; usage의 `cache_read`·`cache_creation.ephemeral_5m/1h`를 그대로 읽음)

- 5m entry를 같은 자리 1h marker로 읽음 → 읽기만(쓰기 0). 6.4분 뒤 다시 읽음 → 만료되어 다시 씀. 두 fixture에서 재현. **1h marker 읽기는 수명을 늘리지 않는다.**
- 5m으로 캐시된 접두 뒤에 작은 블록을 붙이고 그 블록에 1h marker → 앞의 5m 적중을 쓰지 않고 접두 전체를 1h로 다시 씀(write1h = 접두 크기, 2×). 그 1h entry는 6.5분 뒤 블록을 포함한 요청과 접두만의 요청 모두에 적중. **1h entry를 만드는 값은 접두 전체 2×이며, 다음 round에서 1.25×로 다시 쓰는 것보다 비싸다.**
- 5m 쓰기 → 4.5분 뒤 `max_tokens: 0`(stream off) 읽기 또는 `max_tokens: 1`(stream) 읽기 → 쓰기에서 8분 뒤 다시 읽음 → 둘 다 전부 적중. **읽기는 출력과 무관하게 5m timer를 다시 시작한다.** `max_tokens: 0`은 `stream: true`와 함께 쓸 수 없어 기존 SSE 경로를 그대로 쓰는 `max_tokens: 1`을 택한다(출력 1토큰).
- 단어 나열 fixture는 `refusal`로 끝났고 캐시 쓰기·읽기는 정상이었다. Theora는 `failed` 응답을 계정 rejected로 두므로(`accountOutcome`) Refresh는 그 경로를 타지 않게 한다(위 결과 둘째 항목).

**간격 실측 (events, 2026-10-10 이후)**

- 같은 run 안 연속 요청(시작→시작): Claude 788쌍 중 5분 초과 12(5.0~11.6분 걸린 tool), codex 19,712쌍 중 71.
- fix round 사이(round r 마지막 요청 → r+1 첫 요청, 같은 대화): Claude p50 6.5분·5분 초과 67%, codex p50 5.8분·p90 17.4분·5분 초과 61%. 지금(1h) r+1 첫 요청 적중 78%·90%.
- implement 끝 → 그 round의 gate·review 끝: Claude p50 7.7분·p90 17분, codex p50 6.5분·p90 30분. 468분·822분짜리 꼬리가 있어 상한이 필요하다.
- 사람 대기(needs_input·interrupted 뒤 이어 감, codex 290건): 5분 미만 54%, 5~60분 34%, 1시간 이상 12%.

**정책 비교** (요청별 실측 Input·CachedInput·간격에 Opus 5.5 배수 읽기 0.05×·쓰기 5m 1.25×·1h 2×를 적용한 입력 토큰 환산. keep-alive 창은 gate·review 대기와 tool 실행 중, 상한 60분)

| 대상 | 1h | 1h + KA 59.5분 | 5m | 5m + KA 4.5분 |
|---|---|---|---|---|
| Task implement, Claude run 27개 | 9,673,865 | +0.1% | +6.4% | **−15.2%** |
| Task implement, codex run 모양 1,249개 | 323,634,313 | −0.5% | −11.0% | **−22.0%** |
| 설계 대화, Claude run 74턴 | 10,334,101 | +0.5% | −13.1% | **−18.3%** |

1h의 비용은 매 요청의 새 입력과 새 대화 첫 요청을 2×로 쓰는 데서 오고 keep-alive가 줄여 주지 못한다. 5m 단독은 round 사이 재쓰기 때문에 Claude run에서 손해다. 5m + KA는 round 사이와 긴 tool 둘 다에 있어야 Claude run에서 이득이 난다(round 사이만이면 +0.1%).

사람 대기 중 KA는 30분 상한에서 최저였지만(290건 12.6M vs 없음 16.6M vs 1h 14.2M) 사용자가 사람 대기를 없애는 방향이라 이 Goal에서는 보내지 않는다. 2~3시간 대기 단건에서는 1h + KA가 가장 싸다(P=120k: 18k vs 5m 150k). 설계 대화의 사용자 대기 중 KA(−18.3% 중 약 5%p)도 이 Goal 밖이다.

4분 50초(만료 10초 전)는 택하지 않았다. tick이 5초, 첫 재시도 대기가 2초이고 서버 수신 시각을 모르며, 얻는 것은 refresh 7% 감소(전체의 약 0.2%)인데 한 번 놓치면 1.2P다. refresh 왕복이 events에 쌓여 p99가 3초 아래로 확인되면 상수를 당긴다.

## 1. 부족한 것

근거는 파일과 함수·타입 이름으로만 댄다(줄 번호는 main이 움직이면 틀어진다).

1. `core/codex/types.go`의 `Request`·`Response` — refresh 표시가 없고 `Provider`·`Fallback`은 JSON에서 제외돼(`json:"-"`) 저장 요청만으로는 보낸 provider를 알 수 없다. `Response`에 송신 Effort·ServiceTier가 없어(`CacheTTL`만 있음) fallback이 바꾼 effort를 재현할 수 없다. `core/claude/encode.go`의 `encodeRequest`가 `max_tokens: 64000`으로 고정이다. → Task 1.
2. `core/claude/decode.go`의 `messageUsage`와 `merge` — `cache_creation_input_tokens` 합계만 읽는다. `core/codex/types.go`의 `Usage`에 쓰기 분해가 없다. → Task 1.
3. `cmd/theora/account_switch.go` — `Complete`는 빈 Provider를 codex로 고르고 fallback을 순회하며, `nextModel`은 model·effort·service tier·CacheTTL을 송신 직전에 되덮고, `sendAccount`가 부르는 `accountRequest`(`account_state.go`)는 cache_keys 기록을 쓰며, `accountResult`·`accountOutcome`은 `failed` 응답을 계정 rejected로 둔다. `core/engine/provider.go`의 `observedProvider`는 오류·failed에 backoff·인증 대기를 건다. `quota_skip.go`의 `quotaSkip`(사용량 한도 skip)은 `accounts.state`와 별도다. Refresh에 그대로 쓸 수 없다. → Task 1.
4. `core/engine/conversation_events.go`의 `conversationFromEvents` — 마지막 비-checkpoint 요청을 snapshot으로 삼고 그 응답 Items를 붙인다. `core/engine/restart_runs.go`의 `lastResponseTarget`·`stageSpent`·`implementDuration`이 모든 응답·event를 센다. `core/engine/stages.go`의 `agentSpecWith` Sink가 모든 model_response로 `a.priorTarget`을 덮는다. `core/engine/answer.go`의 `hasMainRequest`와 `cmd/theora/account_state.go`의 `accountRequest`는 checkpoint만 구별한다. Refresh 쌍이 끼면 재기동 대화가 되감기고 예산·시간·target이 틀어진다. → Task 1.
5. `core/store/events.go`의 `ScreenEvents` projection과 `cmd/theora/console_log_summary.go`의 `consoleLogEvent`가 Refresh 필드를 전달하지 않고, `cmd/theora/console/console.js.d/52-log.js`의 `appendModelEvent`(`modelRow`·`flushModel`과 함께)는 요청 행을 숨기고 Items 없는 응답을 `(빈 응답)`으로 그리며 라벨이 `모델`로 고정이라 refresh가 일반 모델 행의 빈 응답으로 보인다. → Task 1.
6. `core/agent/loop.go`의 `complete`·`executeCall` — `complete`는 요청을 `l.sent`에 두고 요청 시작 시각을 지역 변수 `sent`로 기록한다. 완료된 cache-record는 직전 본 요청 시작부터 이번 본 요청 시작까지의 간격으로 판정한다. `executeCall`은 tool 실행·`Join` 대기 중 아무것도 보내지 않는다. tool 대기의 refresh에 필요한 시각·송신 응답 값을 보존하고, 성공한 refresh 뒤 첫 본 응답은 판정에서 제외하되 그 본 응답은 다음 판정의 기준으로 저장한다. → Task 2.
7. `core/engine/round_stages.go`의 `roundStages` — implement → capture → gate → review를 돌리는 동안 대화 접두를 읽는 요청이 없다. `core/engine/attempt.go`의 `closeStage`가 `a.runID`를 0으로 지우므로 run id는 implement 성공 직후 고정해야 한다. `core/store/runs.go`의 `FinishRun`만 사용량 열을 쓰고 종료된 run에 더하는 길이 없어(`Store.Usage`와 `attempt_ledger.go`의 `addRun`이 이 열을 합산) round 사이 refresh 비용이 `theora usage`·비교 장부에서 빠진다. → Task 3.
8. DESIGN §8.2(Refresh 본문·usage 분해·응답의 송신 값), §8.4(fileProvider 계정 선택의 Refresh 예외), §8.5(quota 헤더 저장 유지), §8.6(observedProvider의 backoff·인증 대기 예외), §4.7(복원·이월의 Refresh 제외), §18.6(콘솔 로그 행), §7.2·§7.6(tool 호출 처리 중 refresh와 예산), §4.3(round 사이 대기 refresh), §5(사용량 열 추가 경로)가 지금 동작을 적는다. → Task 1·2·3.

## 2. 설계

**Refresh 요청과 응답.** `codex.Request.Refresh bool`·`codex.Response.Refresh bool`·`codex.Response.Effort, ServiceTier string`(모두 JSON 저장; `fileProvider.sendAccount`가 `CacheTTL`과 함께 송신 값을 응답에 둔다). Claude encode는 Refresh면 `max_tokens: 1`, 그 밖은 같은 요청과 동일한 본문이다. `tool_choice`를 넣지 않는다(Claude에서 tool_choice 변경은 messages 캐시를 무효화한다). Responses·Chat Completions encode는 Refresh를 무시한다. Refresh 대상은 모델 이름과 무관하게 provider id가 `claude`인 요청뿐이다. 호출자는 마지막 본 요청의 Instructions·Items·Tools·CacheKey·RunID를 그대로 쓰고 `Provider`·`Model`·`Effort`·`ServiceTier`·`CacheTTL`을 마지막 본 응답의 값으로, `Fallback`을 nil로 둔다. 응답은 Items를 버리고 `Refresh: true`로 기록한다. 저장 요청은 §7.4 참조 압축을 그대로 거친다(Items가 같아 Keep 전부·Append 없음).

**계정 라우팅.** `fileProvider.Complete`는 `req.Refresh`면 `nextModel`을 거치지 않고 `previousTarget(req)`의 계정 하나만 쓴다. 기록이 없거나 계정 상태가 rejected·exhausted이거나 기록의 provider·model이 요청과 다르거나 `quotaSkip(provider, key, model, now)`이 걸리면 보내지 않고 `codex.ErrRefreshSkipped`다. 보낼 때 요청의 model·effort·service tier·CacheTTL을 되덮지 않는다. `accountRequest`는 Refresh에서 reasoning 필터만 적용하고 cache_keys 기록을 쓰지 않는다. `targetSwitch`는 부르지 않는다(from == to). 보낸 뒤 `result.Quota`·429의 quota 헤더는 `saveQuota`로 저장하되 `accountOutcome`·`markAccountActive`·`noteModelUnsupported`·Tried·다른 계정·모델 시도는 없다. `observedProvider.Complete`는 `req.Refresh`면 결과를 그대로 돌려주고 backoff·`startAfter`·`observeAuth`를 건드리지 않는다.

**쓰기 분해.** `messageUsage`에 `cache_creation` 객체(`ephemeral_5m_input_tokens`·`ephemeral_1h_input_tokens`)를 더해 `merge`가 같은 규칙으로 덮고 `codex.Usage.CacheWrite5m/1h`로 낸다. `Input`·`CachedInput`·`Output` 계산과 runs·model_usage 합산 열은 그대로다.

**복원·이월·기록·표시에서 투명.** `conversationFromEvents`는 Refresh 요청을 `found` snapshot으로 삼지 않고 그 응답에 `MeasureInput`·Items 적용을 하지 않는다. `RunRequests`는 참조 인덱스를 위해 모든 요청을 그대로 재조립한다. `stageSpent`는 Refresh 쌍을 토큰·target에서 빼고 `first`·`afterCompaction`을 바꾸지 않는다. `implementDuration`은 Refresh 요청·응답 event를 건너뛴다. `lastResponseTarget`과 stages.go Sink는 `Refresh` 응답으로 target을 덮지 않는다. `answer.go`의 대화 조립과 `account_state.go`의 reasoning 계정 기록은 `Request.Refresh`로 건너뛴다. 판별은 요청·응답의 `Refresh` 필드이며 `CheckpointRequest`는 바꾸지 않는다. `ScreenEvents`는 요청·응답 projection에 `Refresh`를 넣고 `consoleLogEvent`는 Refresh 행을 라벨 `캐시 갱신`으로 보인다(요청 행은 대화 개수 대신 `캐시 갱신`, 응답 행은 토큰 수만). `console.js.d/52-log.js`의 `appendModelEvent`는 `e.refresh`인 요청에서 `data.request`·대기 표시를 바꾸지 않고, `e.refresh`인 응답을 `modelRow`와 같은 모양의 한 행(라벨 `캐시 갱신`, 본문 없음, 사용량·초)으로 그리며 `flushModel`·`responseModel` 비교·`(빈 응답)`을 거치지 않는다.

**루프의 tool 호출 처리 중 refresh(Task 2).** `complete`는 보낸 요청과 `Spec.Clock.Now()` 시작 시각을 `l.lastRequest`·`l.lastRequestAt`에 두고 응답의 Provider·Model·Effort·ServiceTier·CacheTTL을 `l.lastSent`에 둔다. `executeCall`은 ToolCall을 기록한 뒤, `writerRole(l.spec.Role)`이고 `l.lastTarget.Provider == "claude"`이면 worker goroutine을 시작하고, tool 실행·`delegate`의 lane 대기·`Join` 대기를 포함한 모든 경로에서 `finishCall`(또는 종료 처리) 전에 cancel+join한다. worker는 `lastRequestAt + 4m30s`에 `l.refresh(ctx)`를 부르고 성공하면 그 요청 시작 시각 기준으로 반복한다. `refresh`는 위 모양의 Refresh 요청을 `requestPayload`로 `model_request`에, `Provider.Complete` 결과(`Refresh: true`)를 `model_response`에 기록하고 `addUsage`만 한다. 오류·`failed`·ErrRefreshSkipped면 `l.emit(Note, {"cache_refresh_error": …})` 뒤 worker가 끝난다. tool 호출 처리 중 Sink·requestLog를 쓰는 것은 worker 하나다(implementer tool은 events를 내지 않고 lane은 자기 Sink를 쓴다). designer·assistant 루프의 tool은 사람 승인을 기다리고 note를 내므로 제외한다(역할 조건). 성공한 refresh 뒤 첫 `complete` 응답은 cache-record 판정을 하지 않는다(`Cache` 키 없음).

**엔진의 round 사이 refresh(Task 3).** `roundStages`에서 implement stage가 성공하면(`a.conversation != nil`, `a.priorTarget.Provider == "claude"`) `closeStage` 전에 snapshot을 고정한다: implement run id, `RunRequests(events)`의 마지막 비-checkpoint·비-Refresh 요청과 그 응답의 Provider·Model·Effort·ServiceTier·CacheTTL, 그 요청의 `model_request` 시각, `e.attemptProvider(a, "implementer")`. `e.keepCache(ctx, snapshot)` goroutine을 시작하고 `roundStages`는 defer로 모든 반환에서 cancel+join한다. worker는 snapshot만 읽고 `a`를 읽지 않는다. 시각 + 4m30s마다 Refresh를 보내 `store.AppendEvent`로 고정 run에 `model_request`·`model_response`를 남기고 `store.AddRunUsage(ctx, runID, usage)`로 그 run의 `input_tokens`·`cached_input_tokens`·`output_tokens`에 더하며, 성공한 요청 시작 시각 기준으로 반복한다. 오류·failed·ErrRefreshSkipped·60분 deadline(진행 중 호출도 취소)·ctx 취소에 끝난다. review 거부면 roundStages 반환 → cancel → 다음 round implement의 첫 요청이 바로 적중한다. 통과면 merge로 가며 대화가 이어지지 않는다(merged-tree gate 실패·충돌 round는 드물어 다시 쓴다). model_usage는 events 트리거로, runs 열은 `AddRunUsage`로 각각 한 번씩 집계된다.

**하지 않는 것.** 사람 대기(blocked·paused)·설계 대화 사용자 대기 중 refresh. designer·assistant·maestro·reviewer·curator 루프와 compaction delta 중 refresh. Codex·xAI·Coral·Hive refresh(TTL 손잡이가 없고 round 사이 적중 90%). 접두 TTL 분리(keep-alive가 접두까지 읽는다). 설정 키. 컴팩션 delta를 본 대화 접두에 얹는 변경(별도 Goal). 기본 TTL 변경(cache-ttl 카드에서 운영자가 5m을 고른다). cache-ttl 카드 변경(Refresh와 그 뒤 첫 본 응답은 `Cache` 키가 없어 카드 표에 들지 않는다. keep-alive 효과는 Refresh events로 본다).

## 3. Task

**`cache-refresh-request` — 같은 요청을 출력 없이 다시 보내는 Refresh를 두고 기록·계정·표시에서 투명하게 한다** — §1의 1~5·8(§8.2·§8.4·§8.5·§8.6·§4.7·§18.6). deps: `cache-ttl/cache-ttl-key`(done).

- `codex.Request.Refresh`·`codex.Response.Refresh/Effort/ServiceTier`·`codex.ErrRefreshSkipped`. Claude encode `max_tokens: 1`, 그 밖 동일. Responses·Chat Completions encode 무시. `messageUsage.cache_creation` 디코드와 `codex.Usage.CacheWrite5m/1h`. `fileProvider.Complete`·`sendAccount`·`accountRequest`의 Refresh 라우팅(§2 계정 라우팅)과 `observedProvider.Complete`의 Refresh 예외. `conversationFromEvents`·`stageSpent`·`implementDuration`·`lastResponseTarget`·stages.go Sink·`answer.go`·`account_state.go`의 Refresh 건너뛰기. `ScreenEvents`·`consoleLogEvent`·`console.js.d/52-log.js`의 `캐시 갱신` 행과 DOM 계약 사례.
- DESIGN에는 동작·상수·이유만 쓴다(표본 수·백분위·날짜는 이 설계 파일에만 남긴다). §8.2 Claude 본문 문단에 Refresh 규칙과 이유(같은 접두를 다시 읽으면 5분 수명이 다시 시작하므로 출력 없이 읽는다)와 응답의 송신 Effort·ServiceTier, usage 문단에 쓰기 분해. §8.4에 Refresh의 계정 선택 예외(마지막 계정만, 되덮지 않음, 상태·기록 변경 없음). §8.5에 Refresh의 quota 헤더 저장 유지. §8.6에 observedProvider의 Refresh 예외. §4.7에 복원·이월·시간·target이 Refresh 쌍을 제외함. §18.6에 `캐시 갱신` 행.
- 변경 허용 경로: `core/codex/types.go`, `core/claude/encode.go`, `core/claude/decode.go`, `core/claude/contract_messages_protocol_test.go`, `cmd/theora/account_switch.go`, `cmd/theora/account_state.go`, `cmd/theora/console_log_summary.go`, `cmd/theora/console/console.js.d/52-log.js`, `cmd/theora/console_route_log_test.mjs`, `cmd/theora/contracts_test.go`, `core/store/events.go`, `core/engine/provider.go`, `core/engine/conversation_events.go`, `core/engine/restart_runs.go`, `core/engine/answer.go`, `core/engine/stages.go`, `core/engine/contracts_test.go`, `core/engine/contract_provider_errors_test.go`, `docs/core/design/04-execution.md`, `docs/core/design/08-providers.md`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`, `core/policy/tests_test.go`.
- 리뷰 전 필수 검사: `go test ./core/claude -run '^TestMessagesProtocol$' -count=1`, `go test ./cmd/theora -run '^TestAccountSelection$' -count=1`, `go test ./cmd/theora -run '^TestConsoleLog$' -count=1`, `go test ./cmd/theora -run '^TestConsoleNavigation$' -count=1`, `go test ./core/engine -run '^TestRestart$' -count=1`, `go test ./core/engine -run '^TestProviderAdmission$' -count=1`. 전체 검사는 gate가 한다.
- 읽을 DESIGN 절: §8.2 요청·응답, §8.4 계정 순서, §8.5 사용량, §8.6 provider 실패, §7.4 요청 참조 저장, §4.7 이어 가기·재진입, §18.6 콘솔 로그.
- 크기 약 220줄(대부분 2~5줄짜리 건너뛰기와 분기). 엔진 동작은 바뀌지 않는다(Refresh 요청을 보내는 곳이 아직 없다).

**`cache-keep-alive-tool` — implementer tool 호출 처리가 4분 30초를 넘기면 refresh를 보낸다** — §1의 6·8(§7.2·§7.6). deps: `cache-refresh-request`, `cache-ttl/cache-record`(done).

- `complete`의 `lastRequest`·`lastRequestAt`·`lastSent`, `refresh`, `executeCall`의 worker 시작·cancel+join(§2). 성공한 refresh 뒤 첫 `complete` 응답의 cache-record 판정 제외. 상수 `cacheRefreshInterval = 4m30s`.
- DESIGN §7.2에 tool 호출 처리 중 refresh 한 문단(언제·무엇을·왜: tool 처리가 5분을 넘기면 다음 요청이 접두 전체를 다시 쓰므로 4분 30초마다 읽는다. delegate·Join 대기도 끝나면 대화가 이어지므로 포함), §7.6에 "refresh 사용량은 사용량에만 넣는다", cache-record 문단에 refresh 뒤 첫 응답 제외. 수치는 쓰지 않는다.
- 변경 허용 경로: `core/agent/loop.go`, `core/agent/contract_agent_loop_test.go`, `docs/core/design/07-agent.md`, `docs/core/TESTS.md`, `core/policy/tests_test.go`.
- 리뷰 전 필수 검사: `go test ./core/agent -run '^TestAgentLoop$' -count=1`. 전체 검사는 gate가 한다.
- 읽을 DESIGN 절: §7.2 루프, §7.4, §7.6 예산, §8.2 Claude Messages.
- 크기 약 100줄.

**`cache-keep-alive-round` — implement 뒤 capture·gate·review 대기에 refresh를 보낸다** — §1의 7·8(§4.3·§5). deps: `cache-refresh-request`.

- `roundStages`의 snapshot 고정·`keepCache` 시작·defer cancel+join(§2), `core/engine/cache_refresh.go`의 worker, `store.AddRunUsage`, 상수 `cacheRefreshInterval = 4m30s`·`cacheRefreshWindow = 60m`(Task 2와 같은 값, 패키지별 상수).
- DESIGN §4.3 attempt 절차에 round 사이 refresh 한 문단(왜: gate·review 대기가 5분을 넘기는 일이 잦아 다음 round의 첫 요청이 접두 전체를 다시 쓴다. 상한 60분은 보통의 gate·review 대기를 덮고 긴 꼬리의 반복 읽기를 막는다), §5에 `AddRunUsage`(종료된 run의 사용량 열 가산, 호출자는 round 사이 refresh만). 수치는 쓰지 않는다.
- 변경 허용 경로: `core/engine/round_stages.go`, `core/engine/attempt.go`, `core/engine/cache_refresh.go`, `core/engine/contracts_test.go`, `core/store/runs.go`, `core/store/contract_usage_queries_test.go`, `docs/core/design/04-execution.md`, `docs/core/design/05-storage.md`, `docs/core/TESTS.md`, `core/policy/tests_test.go`.
- 리뷰 전 필수 검사: `go test ./core/engine -run '^TestTaskAttempt$' -count=1`, `go test ./core/store -run '^TestUsageQueries$' -count=1`. 전체 검사는 gate가 한다.
- 읽을 DESIGN 절: §4.3 attempt 절차, §4.7, §4.8 round 종류, §5 저장, §8.2.
- 크기 약 170줄.

## 4. 착륙 뒤 운영자 확인

- cache-ttl 카드(또는 설정)에서 `cache.claude_ttl`을 `5m`으로 둔다.
- 재빌드 뒤 Claude implementer run의 events에 Refresh 요청·응답이 있고, 각 응답이 `incomplete`·출력 1·`CachedInput ≈ Input`·`CacheWrite5m ≈ 0`·같은 계정·같은 Effort·CacheTTL인지 본다. `CacheWrite5m`이 접두 크기면 간격이 늦은 것이다. `cache_refresh_error` note·WARN의 사유를 본다. 콘솔 로그에 `캐시 갱신` 행이 보이는지 본다.
- 재기동 한 번 뒤 이어 간 run의 대화에 Refresh 응답 Items가 없고 이월 토큰이 refresh 전과 같은지 본다.
- 열흘 뒤 fix round r+1 첫 응답의 캐시 적중률을 §0 관측(Claude 78%)과, Claude run의 `theora usage` 비캐시 입력을 전과 비교한다. keep-alive 성공 수는 Refresh 응답 중 `CachedInput ≈ Input`인 수로 센다(카드 표에는 들지 않는다). refresh 요청→응답 왕복 p99가 3초 아래면 간격을 4분 45초로 당기는 것을 검토한다.
