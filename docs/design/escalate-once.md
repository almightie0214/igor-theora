# ❓로 물은 escalate를 🧭로 다시 보내지 않는다 (escalate-once)

Maestro escalate가 needs_input Task의 ❓ 질문으로 Telegram에 한 번 나가면, 그 Task가 답을 받아 needs_input에서 벗어나도 같은 escalate 사유가 `🧭 <goal>/<task>`로 다시 오지 않는다. ❓는 질문 키와 같은 run의 Maestro escalate 사유만 싣는다. ❓로 물은 escalate는 ❓ 한 번으로 끝난다.

이 파일이 이 Goal의 설계 정본이다.

## 0. 결과

**요청 (운영자, 2026-10-16).** "아까 분명 maestro escalate 처리방식을 수정했는데 왜 아직도 질문과 에스컬레이트가 동시에 오지?" "텔레그램으로 두번 왔어." G-183 escalate-question(사람에게는 Maestro의 escalate 하나만 질문으로 보낸다)이 착륙한 뒤에도 같은 escalate가 Telegram에 두 번 왔다.

**지금 (`cmd/theora/telegram_notices.go`, DESIGN §17.18 규칙 2).** G-183 뒤 needs_input Task의 Maestro escalate는 ❓(`input:<goal>/<task>:<마지막 run id>` 키, 본문은 escalate 사유, 답장이 answer)로 간다. `🧭 <goal>/<task>` escalate 알림(`maestro:<goal>/<task>:<maestro run id>` 키)은 `telegramMaestroNotices`가 `task.BlockedReason`이 `needs_input: `로 시작할 때만 건너뛴다(258행). 그래서 Task가 답을 받으면 막힘 사유가 지워지고, 다음 `notify`에서 같은 Maestro run의 escalate가 🧭로 나간다. `telegramCurrentMaestro`(130–146행)는 Task가 blocked가 아니면 `To`가 `human`이거나 비었을 때 그대로 통과시킨다. `telegramQuestionCurrent`는 그 run이 아직 Task의 가장 최근 Maestro 결과이므로 참을 돌려준다.

실측 (2026-10-16, `console-regroup/header-engine`, Maestro run 6076, 엔진 바이너리 aec60371 = G-183 포함):
- 17:49:31 `input:console-regroup/header-engine:6076` ❓ 발송.
- 17:52:44 운영 측이 `task answer` 경로로 답 "(1)로 진행"을 기록(`operator_answer`, `by: human`, Telegram 답장 아님).
- 17:52:50 `maestro:console-regroup/header-engine:6076` 🧭 발송. 본문은 ❓와 같은 escalate 사유다.

(같은 날 11:35·12:14의 ❓+🧭 1초 간격 쌍은 G-183 착륙 전 바이너리 4443d68e가 16:15까지 돌던 때의 것이며 이 Goal의 대상이 아니다.)

또 `telegramTaskNotices`(196–206행)는 Task의 가장 최근 Maestro 결과가 escalate이기만 하면 그 사유를 ❓ 본문에 싣는다. escalate run M 뒤에 답이 들어가고 새 implement run B가 다시 needs_input이 된 뒤 Maestro 한도로 넘어오면(한도 note는 새 Maestro run을 만들지 않는다, `core/engine/maestro_tell.go:35`) 가장 최근 Maestro 결과는 여전히 M이다. 그러면 `input:<goal>/<task>:B` ❓가 B의 질문이 아니라 M의 지난 사유를 싣고, 그 뒤 M의 🧭도 나갈 수 있다.

**바뀐 뒤.**
- ❓ 본문은 escalate run이 그 질문 키의 run(그 Task의 마지막 run)일 때만 escalate 사유이고, 아니면 질문 원문(3,500자까지)이다. 그래서 ❓가 싣는 escalate는 언제나 키와 같은 run id의 Maestro run이다.
- 같은 Maestro run의 escalate가 ❓로 이미 발송됐으면(`input:<goal>/<task>:<그 run id>` 키가 저장돼 있으면) 그 run의 `maestro:` 🧭 알림은 Task 상태와 상관없이 보내지 않는다. 답이 Telegram 답장으로 오든 UI·`task answer`로 오든 같다.
- ❓가 나가지 않은 escalate의 🧭는 지금과 같다: running Task에 tell로 시작된 escalate(§17.18 규칙 3, `TestTelegramRunningTellEscalation`), needs_input이 아닌 blocked Task의 ⛔ 옆 🧭, 상담 escalate.
- 한도 알림(`🧭 … Maestro 한도 도달`)과 "🧭 Maestro 결정"은 바꾸지 않는다. 같은 notice에 한도가 함께 있으면 한도 알림은 그대로 나간다.

**확인 방법.**
1. 테스트: 3절의 완료 조건.
2. 착륙 뒤 운영 확인: 다음 needs_input escalate에 답한 뒤 Telegram에 같은 Task의 🧭가 오지 않는지, `telegram_messages`에 그 run의 `maestro:` 키가 생기지 않는지 본다.

## 1. 부족한 것

1-1. **🧭 생략 조건이 현재 Task 상태만 본다.** `telegramMaestroNotices`의 `case "escalate"`는 `task.BlockedReason`의 `needs_input: ` 접두만 보고, 같은 run의 ❓가 이미 나갔는지는 보지 않는다. 답으로 막힘이 풀리면 조건이 거짓이 된다.

1-2. **❓가 다른 run의 escalate 사유를 실을 수 있다.** `telegramTaskNotices`는 가장 최근 Maestro 결과가 escalate인지만 보고 그 run이 질문 키의 run인지 보지 않는다.

1-3. **설계 문장이 답변 뒤와 run 일치를 말하지 않는다.** DESIGN §17.18 규칙 2의 "❓ 본문은 가장 최근 Maestro 결과가 escalate면 그 사유, 아니면 질문 원문이다"와 "사람에게 넘긴 escalate(§17.5 넘김 판정) 행은 needs_input Task에는 보내지 않는다(❓가 그 사유를 싣는다)."는 Task가 needs_input인 동안만 다룬다.

## 2. 설계

**`cmd/theora/telegram_notices.go`.**
- `telegramTaskNotices`: `maestro.Action == "escalate"`이고 `maestro.RunID`가 `runs`의 가장 큰 run id(= `telegramTaskNotice`가 질문 키에 쓰는 id)와 같을 때만 `escalated`에 사유를 넣는다. 다르면 빈 문자열로 넘겨 ❓ 본문은 질문 원문이다. `telegramTaskNotice`의 시그니처와 동작은 그대로다.
- `telegramCurrentMaestro`: `n.Action == "escalate"`이면 `s.HasTelegramMessage(ctx, fmt.Sprintf("input:%s/%s:%d", n.Task.GoalID, n.Task.ID, n.RunID))`를 읽는다. 참이면 결과에서 `maestro:` 키 알림만 뺀다(한도 알림은 남긴다). 오류는 그대로 돌려준다.
- `telegramMaestroNotices`의 기존 needs_input 생략은 그대로 둔다. 같은 `notify` 안에서는 후보를 모두 만든 뒤에 보내므로, ❓와 🧭가 같은 회차에 만들어질 때는 아직 `input:` 키가 저장되지 않았고 이 조건이 막는다.
- 첫 항목 때문에 ❓가 escalate 사유를 실었다면 그 키의 run id는 escalate run id와 같다. 두 번째 항목은 그 키를 찾는다. 상담 escalate도 stage가 `maestro`인 run이며 마지막 run이므로 같다(`checkTelegramConsultEscalate`).

**`docs/core/design/17-18-telegram-handoff.md`** 규칙 2를 다음처럼 바꾼다.
- "❓ 본문은 가장 최근 Maestro 결과가 escalate면 그 사유, 아니면 질문 원문이다([escalate-question](../../design/escalate-question.md))." → "❓ 본문은 가장 최근 Maestro 결과가 escalate이고 그 run이 질문 키의 run(Task의 마지막 run)이면 그 사유, 아니면 질문 원문이다([escalate-question](../../design/escalate-question.md), [escalate-once](../../design/escalate-once.md))."
- "사람에게 넘긴 escalate(§17.5 넘김 판정) 행은 needs_input Task에는 보내지 않는다(❓가 그 사유를 싣는다)." → "사람에게 넘긴 escalate(§17.5 넘김 판정) 행은 needs_input Task에는 보내지 않고, 같은 Maestro run의 ❓(`input:` 키)가 이미 나갔으면 답으로 needs_input이 풀린 뒤에도 보내지 않는다(❓가 그 사유를 실었다, [escalate-once](../../design/escalate-once.md))."

**바꾸지 않는 것.** 키 형식, `seed`, `TaskHandedOver`, `telegramQuestionCurrent`, `telegramTaskNotice`, ⛔ blocked 알림, 한도 알림, "🧭 Maestro 결정", 상담 알림, UI 받은편지함, `docs/core/design/17-11-console.md`(알림 표는 요약이며 규칙 2가 자세히 쓴다. 이 파일은 다른 열린 Task가 잡고 있다).

## 3. Task

1. **`escalate-once` — ❓로 나간 Maestro escalate를 답변 뒤 🧭로 다시 보내지 않는다** — 이 Goal 2절, DESIGN §17.18(규칙 2·3), §17.11-4(알림 표). 부족한 것: 1-1, 1-2, 1-3. 완료 조건:
   - `cmd/theora/telegram_handover_test.go`의 `telegramWaitsEscalate`(하위 `needs_input escalate`)가 Telegram 답장 뒤 `notify`를 두 번 더 부르고, `🧭 g/t`로 시작하는 전송이 없으며 `maestro:g/t:<escalate run id>` 키가 저장되지 않았음을 단언한다(`telegramEscalate`의 반환값을 쓴다).
   - 같은 `TestTelegramWaitsForMaestroHandover`에 하위 테스트 `needs_input escalate answered outside Telegram`를 더한다: `telegramAsked` → `telegramEscalate` → `notify`(❓ 하나) → `s.Answer(ctx, ref, "A로 진행", "human")` → `notify` 두 번. 전송은 ❓ 하나뿐이고 `🧭 g/t` 전송과 `maestro:g/t:<run id>` 키가 없다.
   - 같은 테스트에 하위 테스트 `needs_input limit after older escalate`를 더한다: `telegramAsked` → `telegramEscalate`(run M) → `notify` 없이 `s.Answer` → `transitionTask` AttemptStarted → implement run B를 `graph.NeedsInput`으로 끝내고 AttemptFailed(Question "B 질문") → B에 `{"maestro":"limit reached"}` note → `notify`. `input:g/t:<B>` ❓의 본문은 "B 질문"이고 "사람 선택"을 싣지 않는다.
   - 기존 `TestTelegramRunningTellEscalation`(running Task의 tell escalate는 🧭를 보낸다), `telegramWaitsBlockedEscalate`, `TestTelegramQuestionCarriesEscalateReason`, `TestTelegramQuestionWaitsForConsistentMaestro`, `TestTelegramSendsOnMaestroLimit`, `TestTelegramNotificationKeysAndText`, 상담 escalate 테스트(`telegram_notices_test.go`)가 바꾸지 않고 통과한다.
   - `docs/core/design/17-18-telegram-handoff.md` 규칙 2가 2절의 두 문장대로 바뀐다(리뷰어가 diff로 확인).
   - 구현자는 실행한 `go test ./cmd/theora -run 'Telegram' -count=1` 원문을 보고에 남긴다.
   - 변경 허용 경로: `cmd/theora/telegram_notices.go`, `cmd/theora/telegram_handover_test.go`, `docs/core/design/17-18-telegram-handoff.md`. touches: `cmd/theora/telegram_notices.go`, `docs/core/design/17-18-telegram-handoff.md`.

   규칙: 정본은 이 Goal 설계 §2이며 DESIGN §17.18을 읽는다. 식별자·파일·테스트 이름에 DESIGN §3.2 금지어를 쓰지 않는다. 변경 범위는 위 허용 경로다. 구현자는 위 집중 검사를 실행하고 원문을 남기며, 전체 검사는 gate가 담당한다.

Task가 하나라 goal-review는 붙지 않는다.

## 4. 이 Goal 밖

- ❓가 한 번도 나가지 않은 escalate(Telegram 미연결이거나 다음 `notify` 전에 UI·`task answer`로 답한 경우)가 답 뒤에 🧭로 한 번 오는 경우. 같은 내용이 두 번 오는 것은 아니다. 1-2를 고친 뒤에는 그 사유가 다른 run의 ❓에 실리지도 않는다.
- 반대 순서: running Task에 tell로 시작된 Maestro run M이 escalate해 🧭가 먼저 나가고, 그 뒤 같은 implement run이 needs_input으로 끝나는 경우. `MaestroHandedOver`(`core/store/maestro_status.go:94`)는 blocking run보다 id가 큰 escalate를 넘김으로 보므로 Maestro가 그 질문을 보지 않은 채 Task가 사람에게 넘어가고, ❓(`input:<goal>/<task>:M`)가 M의 사유를 한 번 더 싣는다. 원인은 Telegram이 아니라 넘김 판정(질문보다 먼저 시작한 escalate를 그 질문의 넘김으로 보는 것)이므로 따로 다룬다. 이 Goal에서 ❓ 본문을 질문 원문으로 바꾸면 G-183의 "implementer 질문은 사람에게 보내지 않는다"를 어긴다.
- UI 받은편지함의 needs_input 카드와 Maestro escalate 카드를 하나로 합치는 일(G-183 §4에 남은 후속).
