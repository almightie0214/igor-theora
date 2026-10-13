# 중단된 리뷰를 이어서 한다 (review-continue)

프로세스 재시작으로 끊긴 Task review는 같은 attempt·round의 새 review run이 끊긴 run의 대화를 복원해 이어 가고, 첫 요청이 끊긴 run의 마지막 요청을 앞부분으로 그대로 포함해 provider prompt 캐시도 이어진다.

## 0. 결과

**사용자 요청 (2026-10-13).** run 4270(`design-chat-ui/design-chat-screen/a1/review-r2`)이 서버 종료로 끊기고 재시작 뒤 run 4271이 같은 리뷰를 처음부터 다시 했다. "독립 리뷰가 새 패킷으로 보는건 리뷰를 시작할 때의 얘기지, 중간에 끊겼다고 버리겠다는 의미는 아닐거아냐", "리뷰도 하던거 이어서 가져가는게 좋아. 캐시도 가능하면 이어갈 수 있게 하자."

**결정 (사용자, 2026-10-13).**
1. 끊긴 review는 버리지 않고 이어 간다. 새 round마다 새 reviewer 대화로 시작하는 규칙(§4.3-5)은 그대로다. 이어 가는 것은 같은 round의 중단에 한한다.
2. 이어 간 run은 같은 attempt·round다. 이름은 `a<n>/review-r<m>` 그대로이고 run id로 구분한다 (`interrupted`는 attempt를 소모하지 않고, round는 같은 candidate를 가리킨다).
3. 캐시는 새 장치 없이 이어지게 한다. 같은 CacheKey로, 끊긴 run의 마지막 요청을 앞부분으로 그대로 보낸다.

**결과.**
- `model_response`가 하나 이상 있는 review run이 `interrupted`로 닫히면, 재시작 뒤 같은 attempt·round의 새 review run이 그 run의 대화(마지막 요청 + 응답 + 짝이 맞는 tool 결과)를 Prior로 시작한다. 그 뒤에 review용 `# Restart` 메시지 하나가 붙는다. 새 run에는 `continued_from: <끊긴 run id>`가 남는다.
- 새 run의 첫 요청은 instructions·tools·CacheKey(`<goal>/<task>/a<n>/reviewer`)가 끊긴 run과 같고, input은 끊긴 run의 마지막 요청 input으로 시작한다. 같은 계정으로 가고 provider 캐시 보존 시간 안이면 그 앞부분이 캐시에 맞는다.
- 이어 간 run은 끊긴 run이 쓴 토큰·시간을 뺀 한도로 시작한다 (§17.2 예산 이월과 같은 식). 첫 응답의 비캐시 입력은 예산에 넣지 않는다.
- 응답이 하나도 없던 review run, 복원한 packet의 diff가 지금 base·candidate와 다른 경우, 복원 실패는 지금처럼 새 packet으로 review를 처음부터 한다.

**확인 방법.**
1. 테스트: `TestE2ERestartContinuesReview`, `TestRestartReviewWithoutResponseStartsFresh`, `TestRestartReviewDiffMismatchStartsFresh`, `TestRestartCarriesReviewBudget` (6절). 기존 `TestRestartReviewRefillsPacketAndPriorFindings`(첫 요청 도중 중단 → 새 packet)가 그대로 통과한다.
2. 착륙 뒤 운영 확인: 다음에 review 도중 재시작이 생기면, 새 review run의 result에 `continued_from`이 있고, 첫 `model_request`의 Items 수가 1보다 크며, 끊긴 run이 이미 읽은 파일을 다시 읽는 호출로 시작하지 않는다. 첫 `model_response`의 `CachedInput`을 끊긴 run의 마지막 요청 `Input`과 나란히 기록한다 (캐시 적중은 provider 보존 시간에 달려 있어 판정이 아니라 관측이다).

## 1. 부족한 것

1-1. **설계가 review 재진입을 새 대화로 정했다.** `docs/core/design/17-02-continuation.md:28` 재진입 표 review 행: "새 reviewer 대화로 review를 다시 한다 (reviewer는 원래 매 round 새 대화다)". `:36` "바뀌지 않는 것"도 review를 packet을 다시 채우는 경우로 적는다.

1-2. **review run의 대화를 읽지 않는다.** `readAttemptRun`은 implement가 아니면 대화를 읽지 않고 돌아간다 (`core/engine/restart_runs.go:108`). review 재진입은 packet 앞부분까지 비운다 (`core/engine/restart_stages.go:75-79`).

1-3. **reviewer spec에 Prior가 없다.** `agentSpecWith`는 `Prior`·`RoundMessage`·`PriorTarget`·`Continued`와 남은 한도를 writer 역할에만 넘긴다. reviewer는 `DiffBases`만 받는다 (`core/engine/stages.go:111-127`).

1-4. **review에 이어 간 기록이 없다.** `continued_from` note는 implement만 쓴다 (`implementNotes`, `core/engine/stages.go:207`). 프로세스가 죽은 뒤 열린 run을 닫을 때도 implement만 note를 result로 옮긴다 (`core/engine/restart.go:38`). 재시작 문구는 implementer용("worktree는 그대로다. `git status`·`git diff`로 확인하고 계속하라")뿐이다 (`core/engine/conversation_events.go:14`, `core/engine/restart.go:166`).

1-5. **예산 이월이 implement만 센다.** `readAttemptRun`의 이월 합계(`core/engine/restart_runs.go:108-120`)와 `carryEarlierBudget`(`:232`)이 implement run만 본다. review를 이어 가면 끊길 때마다 한도가 새로 찬다.

1-6. **관측 (run 4270·4271, `core.sqlite3`).** 4270은 응답 4번(입력 195,278, 캐시 113,152)을 받고 22:21:18에 끊겼다. 9분 뒤 4271은 같은 4번의 호출을 거의 같은 크기로 되풀이했다 (입력 197,546, 캐시 117,248). 4271 첫 응답의 캐시는 16,759 중 4,352였다. 끊긴 run의 비캐시 입력 약 82k가 버려졌다.

**재사용할 기존 동작.**
- `conversationFromEvents`(`core/engine/conversation_events.go:20`)는 stage를 가리지 않는다. 마지막 `model_request` Items + 응답 Items + `call_id`로 짝지은 tool 결과를 만들고, 결과 없는 호출은 뺀다.
- CacheKey는 이미 `<goal>/<task>/a<attempt>/<role>`이라 재시작 전후가 같다 (`core/engine/stages.go:89`, §8 `08-codex.md:30`).
- 계정 선택은 저장된 계정 순서와 상태로 정해진다 (`cmd/theora/account_switch.go:195`). 재시작 사이에 quota·거부가 바뀌지 않으면 같은 계정이다. 계정이 바뀌면 `accountRequest`가 reasoning을 지우는 기존 규칙이 그대로 적용된다 (`cmd/theora/account_state.go:102`).
- review 재진입에는 head sync가 없다 (`core/engine/attempt.go:188`은 implement만). 그래서 base·candidate는 끊긴 run과 같다.
- review 다음 review 순서는 이미 허용된다 (`core/engine/restart_order.go:177`).

## 2. 복원 대상과 조건

1. **대상.** 재진입이 review일 때(`a.entry == "review"`), 현재 attempt의 마지막 non-review run 뒤에 이어진 같은 round의 review run들이다. 그중 `model_response`가 하나 이상 있는 가장 최근 run이 원본이다. 응답이 없는 뒤쪽 run(이어 열렸다가 첫 응답 전에 다시 끊긴 run)은 건너뛴다. 원본이 없으면 지금처럼 새로 시작한다.
2. **응답이 있어야 하는 이유.** 응답이 없는 run의 대화는 packet 하나뿐이라 이어 갈 이득이 없다. 그 사이 `goal update`로 바뀐 spec을 쓰는 지금 동작(`TestRestartReviewRefillsPacketAndPriorFindings`)을 지킨다.
3. **packet 검사.** 복원한 대화의 첫 item은 user message여야 하고, 그 본문에 `\nDiff: <a.base>..<a.candidate>\n`이 있어야 한다 (reviewer packet의 diff 줄, `core/engine/stages.go:137`). 아니면 WARN(`task`·`attempt`·`run`·사유) 하나를 남기고 새로 시작한다. reset하지 않는다. review는 새로 해도 잃는 것이 그 run의 토큰뿐이기 때문이다.
4. **spec이 바뀐 경우.** 응답이 있는 run을 이어 가면 원래 packet을 쓴다. implement 재개(§17.2)와 같다.

## 3. 이어 가는 review run

1. **spec.** reviewer에도 다음을 넘긴다.
   - `Prior` = 복원한 대화.
   - `RoundMessage` = review 재시작 문구 (아래 2).
   - `PriorTarget` = 원본 run의 마지막 응답 target.
   - `Continued` = true.
   - `Limits` = 설정 한도에서 같은 attempt·round의 앞선 review run들(1절의 연속 구간)이 쓴 토큰·시간을 뺀 값. 합은 implement와 같은 `implementSpent` 규칙이다 (첫 응답의 비캐시 입력 제외, target이 바뀐 응답의 비캐시 입력 제외). 이름이 implement 전용이 아니게 되면 `stageSpent`로 바꾼다. 남은 한도가 0 이하면 즉시 `budget_exhausted`이고, 이후 처리는 기존 review 예산 소진과 같다.
   - `PriorFindings` 수와 `submit_review` 검증은 그대로다. findings·dispositions는 지금처럼 run 결과에서 복원한다.
2. **문구.** review 재시작 문구는 하나다. "# Restart\n프로세스가 재시작됐다. 마지막 기록 뒤의 tool 호출은 실행되지 않았을 수 있다. 같은 diff의 리뷰를 이어서 하고 `submit_review`로 끝내라." provider 실패 뒤 이어 갈 때(§17.16)는 첫 문장을 "provider 요청이 실패해 run이 끝났다(<kind>)."로 바꾼다. implement 문구와 같은 함수에서 역할로 고른다.
3. **기록.** 새 review run은 첫 요청 전에 `{"continued_from": <원본 run id>}` note를 쓴다 (`implementNotes`와 같은 방식). `interruptOpenRuns`는 review run의 note도 result에 옮긴다 (`core/engine/restart.go:38`의 조건을 implement·review로 넓힌다). run result에도 `continued_from`이 남는다.
4. **packet 재구성.** `review()`는 지금처럼 `a.packet`을 채운다 (Prior가 있으면 loop는 `spec.Packet`을 쓰지 않는다, `core/agent/loop.go:56-58`). `restart_stages.go:75-79`의 `packetContext` 비우기는 복원하지 않을 때만 한다.

## 4. 캐시

새 장치를 더하지 않는다. 3절대로 하면 다음이 성립한다.
- instructions: 같은 reviewer 계약 파일을 읽는다 (`core/agent/loop.go:129`). 재빌드로 `roles/reviewer/agent.md`가 바뀌었다면 앞부분이 달라지며, 그때는 캐시가 맞지 않아도 정상이다.
- tools: reviewer tool 목록이 같다.
- input: 복원한 대화는 원본 run의 마지막 요청 Items로 시작하고 새 항목은 뒤에만 붙는다.
- `prompt_cache_key`·`session_id`: 같은 CacheKey다.
- 계정: 1절의 "재사용할 기존 동작"대로 대개 같은 계정이다.

캐시 보존 시간은 provider가 정한다. 재시작이 길면 맞지 않을 수 있으며, 이 Goal은 그것을 판정하지 않고 0절 확인 방법 2로 관측만 한다.

## 5. 하지 않는 것

1. 새 round의 reviewer 대화를 이어 가는 것. round마다 새 대화는 §4.3-5 그대로다.
2. Goal review(`goal-review` Task의 Goal 단위 review, `core/engine/goal_review.go`)의 중단 재개. 같은 문제가 관측되면 따로 설계한다.
3. 캐시를 위한 계정 고정(CacheKey별로 계정을 우선 선택), 캐시 보존 시간 연장.
4. 콘솔 표시 변경. run 머리줄은 지금처럼 run id로 구분된다.
5. implement 재개 규칙의 변경.

## 6. Task (Goal `review-continue`)

설계는 이 파일이 정본이다. Task 하나라 `goal-review` Task를 덧붙이지 않는다. 테스트는 실제 provider와 운영 `.theora/`를 쓰지 않는다.

1. **`review-continue` — 중단된 review를 같은 대화로 이어 간다** (약 200줄, 절반이 테스트) — 2–4절. 부족한 것: 1-1, 1-2, 1-3, 1-4, 1-5.
   - 코드: `core/engine/restart_runs.go`(review 대화 읽기, 원본 선택, 예산 합계), `core/engine/restart_stages.go`(복원 여부에 따른 `packetContext`), `core/engine/restart.go`(review note 이월, 재시작 문구), `core/engine/stages.go`(reviewer spec, review의 `continued_from` note), `core/engine/conversation_events.go`(문구 상수).
   - 문서: `docs/core/design/17-02-continuation.md` 재진입 표 review 행을 "`model_response`가 있는 review run이면 같은 round의 새 review run이 복원한 대화와 review용 `# Restart`로 이어 간다. 없거나 diff 줄이 다르면 새 reviewer 대화로 다시 한다 (review-continue)"로 바꾸고, `:36`의 review 예외 문장도 같은 조건으로 고친다.
   - 완료 조건 테스트:
     - `TestE2ERestartContinuesReview`: review r2가 응답 1번과 tool 결과 1개 뒤 다음 요청에서 막힘 → 중단·재시작. 새 review run은 attempt 1·round 2이고 result에 `continued_from`=끊긴 run id. 첫 요청의 Items는 끊긴 run의 마지막 요청 Items로 시작하고(앞부분 바이트 동일) 응답·tool 결과·review `# Restart`가 뒤에 붙는다. CacheKey는 `g1/t1/a1/reviewer`, instructions는 끊긴 run과 같다. implementer 호출 수는 늘지 않는다.
     - `TestRestartReviewWithoutResponseStartsFresh`: 첫 요청 도중 중단 → 새 run 첫 요청 Items 1개(새 packet), `continued_from` 없음.
     - `TestRestartReviewDiffMismatchStartsFresh`: 복원한 첫 item의 diff 줄이 지금 base·candidate와 다름 → WARN 한 줄, 새 packet, Task reset 없음.
     - `TestRestartCarriesReviewBudget`: 끊긴 review가 쓴 만큼 한도가 줄어 있고, 남은 한도가 0 이하면 즉시 `budget_exhausted`.
     - 기존 `TestRestartReviewRefillsPacketAndPriorFindings`, `TestRestartReviewKeepsCompletedResultOnInterruption`, `TestE2ERestartContinuesImplement`, `TestRestartCarriesBudget` 통과.
   - 변경 허용 경로: `core/engine/`, `docs/core/design/17-02-continuation.md`.
   - touches: `core/engine/restart_runs.go`, `core/engine/restart_stages.go`, `core/engine/restart.go`, `core/engine/stages.go`, `core/engine/conversation_events.go`, `docs/core/design/17-02-continuation.md`.
   - deps: 없음.
   - brief — 왜: 재시작으로 끊긴 review가 처음부터 다시 돌아 읽은 파일과 토큰(4270에서 비캐시 약 82k)을 버리고 캐시도 놓친다. 무엇을: 응답이 있던 review run은 같은 round의 새 run이 그 대화를 Prior로 이어 받고, 같은 CacheKey와 같은 앞부분으로 보내 캐시를 잇는다. 어떻게: implement 재개의 `conversationFromEvents`·`continued_from`·예산 이월을 review에도 쓰고, 새 round의 새 대화 규칙과 계정 선택은 바꾸지 않는다.
