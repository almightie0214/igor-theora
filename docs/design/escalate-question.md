# 사람에게는 Maestro의 escalate 하나만 질문으로 보낸다 (escalate-question)

implementer의 `ask_user` 질문은 Maestro가 받는다. Maestro가 풀지 못해 `escalate`한 것만 사람에게 가며, Telegram에는 그 escalate 사유가 ❓ 질문 하나로 오고 답장이 답변이 된다. implementer의 질문 원문과 Maestro의 사유를 따로따로, 같은 내용으로 두 번 받는 일이 없어진다. Maestro의 escalate 사유는 사람이 읽는 유일한 글이므로 육하원칙으로 짧게 요약해 쓴다.

이 파일이 이 Goal의 설계 정본이다.

## 0. 결과

**요청 (운영자, 2026-10-16).** Telegram 브리핑이 너무 거창해 읽기 힘들다. T-506 needs_input에서 Telegram에 메시지 둘이 왔다: `❓ T-506 | …`(implementer의 ask_user 질문 원문, 약 1,100자)과 `🧭 task-execution-parallel/execution-activate`(Maestro의 escalate 사유, 약 1,400자). 둘은 같은 내용이다. 운영자: "implementer는 유저가 아니라 maestro한테 물어봐야지. maestro는 자기가 해결 못해서 나한테 escalate 하는거 아냐? implementer의 질문은 내가 아니라 maestro한테만 가는게 맞아. 내가 굳이 알 필요조차 없는거야." "maestro가 나한테 escalate할 때는 세세하게 얘기해봤자 읽기 힘들어. 어디서 자르라는 얘기가 아니야. 육하원칙을 근거로 논리적이고 조리있게 짧게 요약해서 말하라는 뜻이야." "maestro가 답변을 못해서 태스크가 답변을 기다리는 상태라면 maestro가 나한테 답변을 요청해야겠지."

**지금 (`cmd/theora/telegram_notices.go`, DESIGN §17.11-4·§17.18).** needs_input Task는 Maestro가 넘긴 뒤(`TaskHandedOver`: escalate한 Maestro run 또는 한도 note)에만 Telegram으로 간다. 그때 알림이 둘 생긴다. (1) `telegramTaskNotice`가 키 `input:<goal>/<task>:<마지막 run id>`로 `❓ T-<n> | <제목>` + implementer 질문 원문(3,500자까지) + "이 메시지에 답장하면 답변으로 기록됩니다"를 `force_reply`로 보낸다(112–127행). (2) `telegramMaestroNotices`가 키 `maestro:<goal>/<task>:<run id>`로 `🧭 <goal>/<task>` + escalate 사유를 자르지 않고 보낸다(131–135행). 답장은 (1)에만 연결된다(`TelegramQuestion`이 `input:` 키 메시지를 찾는다, `telegram_poll.go:180`). Maestro 계약(`roles/maestro/agent.md` 25행)은 escalate에 "the concrete choice, evidence and consequence"만 요구하고 형식·길이를 정하지 않아 implementer의 질문을 다시 풀어 쓴다.

**바뀐 뒤.**
- needs_input Task가 Maestro escalate로 넘어오면 Telegram 메시지는 **❓ 하나**다: `❓ T-<n> | <제목>` + **Maestro의 escalate 사유** + "이 메시지에 답장하면 답변으로 기록됩니다". 키·`force_reply`·답장이 answer가 되는 것은 그대로다. 같은 Task의 `🧭 <goal>/<task>` escalate 알림은 보내지 않는다.
- needs_input Task가 escalate 없이 Maestro 한도(`{"maestro":"limit reached"}`)로 넘어오면 Maestro의 사유가 없으므로 ❓ 본문은 지금처럼 implementer 질문 원문(3,500자까지)이다. 한도 알림(`🧭 … Maestro 한도 도달`)도 그대로다.
- escalate 뒤에 같은 Task의 더 새로운 Maestro run이 `reply`로 끝나면(사람의 tell에 답한 경우) `MaestroNotices`는 그 reply를 돌려주므로 ❓ 본문은 질문 원문으로 돌아간다. 드문 경우이며 이 Goal은 바꾸지 않는다.
- needs_input이 아닌 blocked Task(⛔ + 사유, 🧭 escalate)는 바꾸지 않는다. 답장할 것이 없고 두 본문의 내용이 다르다.
- Maestro 계약의 escalate 규칙: 사유는 사람이 읽는 유일한 글이다. 무엇이 막혔는지, 어느 Task에서, 왜 Maestro가 정하지 못하는지, 사람이 무엇을 골라야 하는지를 선택지별 결과 한두 마디와 함께 논리 순서로 짧게 요약한다. implementer의 질문·파일 목록·수치·이력을 옮겨 적지 않는다. 글자 수 상한은 두지 않는다(자르는 것이 아니라 요약하는 것이다. Telegram의 4,000자 전송 상한은 그대로다).
- UI 받은편지함(§17.11)은 바꾸지 않는다. needs_input 질문 본문과 🧭 escalate를 지금처럼 따로 보인다(사람이 볼 때만 보는 화면이며 implementer 질문 원문은 여기서 본다).

**확인 방법.**
1. 테스트: 3절의 완료 조건.
2. 착륙 뒤 운영 확인: 다음 needs_input escalate에서 Telegram에 ❓ 하나만 오고 본문이 Maestro의 사유이며, 답장이 그 Task의 answer로 기록되는지(`theora status`의 `MAESTRO` 절·다음 attempt packet의 `# Operator answer`) 본다. 계약 변경은 다음 Maestro run부터 적용된다(§12: 역할 계약은 run마다 다시 읽는다).

## 1. 부족한 것

1-1. **❓ 본문이 implementer 질문이다.** `telegramTaskNotice(t, runs)`는 Task와 run 목록만 받아 `t.BlockedReason`의 `needs_input: ` 뒤를 본문으로 쓴다. Maestro의 escalate 사유는 `telegramCandidates`가 Task 루프 **뒤**에 `s.MaestroNotices(ctx, "")`로 읽어 `telegramMaestroNotices`에만 준다(60–70행).

1-2. **🧭 escalate 알림이 needs_input Task에도 간다.** `telegramMaestroNotices`의 `case "escalate"`는 Task 상태를 보지 않는다(133–135행).

1-3. **계약과 설계가 사유의 형식을 정하지 않는다.** `roles/maestro/agent.md` 25행, DESIGN §17.5 tool 표의 `escalate` 행("사람이 해야 할 일. 아무것도 바꾸지 않는다."), §17.11-4 알림 표의 needs_input 행("질문 원문(3,500자까지)")과 Maestro escalate 행, §17.18 규칙 2("키와 본문 형식 … 그대로다"), §17.13 "바뀌지 않는 것"("알림 다섯 종류와 키").

## 2. 설계

**`cmd/theora/telegram_notices.go`.**
- `telegramCandidates`는 `s.MaestroNotices(ctx, "")`를 Task 루프 앞으로 옮기고, `Action == "escalate"`인 notice의 `Text`를 `<goal>/<task>` 키의 map에 둔다(`MaestroNotices`는 Task당 가장 최근 Maestro run의 결과 하나를 돌려주므로, 그 뒤에 reply가 있으면 비어 있다). Task 루프는 그 값을 `telegramTaskNotices`에 넘기고, 뒤의 Maestro 루프는 같은 notice 목록을 다시 쓴다.
- `telegramTaskNotice(t, runs, escalated string)`: `needs_input: ` 분기에서 `escalated`가 비어 있지 않으면 본문은 `escalated`(자르지 않는다. 전송 때 4,000자), 비어 있으면 지금처럼 질문 원문 3,500자. 키·접미 문장·`force_reply`는 그대로다.
- `telegramMaestroNotices`의 `case "escalate"`: `task.BlockedReason`이 `needs_input: `로 시작하면 `maestro:` 알림을 만들지 않는다(❓가 그 사유를 싣고 답장을 받는다). 한도 알림과 `answer`의 "🧭 Maestro 결정"은 그대로다.
- `seed`(연결 직후 기록만)는 `input:` 키를 건너뛰므로 바뀌지 않는다.

**`roles/maestro/agent.md`** 25행의 첫 문장을 다음으로 바꾼다(나머지 목록은 그대로):
> Escalate when the decision is the human's. The escalate reason is the only text the human reads (for a needs_input Task, Telegram sends it as the ❓ question and the reply becomes the answer, and the implementer's question stays with you; for other blocked Tasks it is sent next to the blocked reason), so write it as a short, logically ordered summary: what is blocked, in which Task, why you cannot decide it, and what the human must choose, naming each option with its consequence in a few words. Do not paste the implementer's question, file lists, counts or the Task history. Escalate for:

**문서.**
- `docs/core/design/17-05-maestro.md` tool 표 `escalate` 행: "사람이 해야 할 일. 아무것도 바꾸지 않는다." → "사람이 해야 할 일. 사람이 읽는 유일한 글이므로 무엇이·어느 Task에서·왜 Maestro가 못 정하는지·무엇을 골라야 하는지를 선택지별 결과와 함께 짧게 요약한다 (implementer 질문·파일 목록·이력을 옮기지 않는다. needs_input이면 Telegram이 이 사유를 ❓ 질문으로 보낸다, [escalate-question](../../design/escalate-question.md)). 아무것도 바꾸지 않는다."
- `docs/core/design/17-11-console.md` 알림 표 needs_input 행의 "질문 원문(3,500자까지)" → "가장 최근 Maestro 결과가 escalate면 그 사유, 아니면(한도로 넘어온 경우, escalate 뒤 reply가 있는 경우) 질문 원문 3,500자까지"; Maestro escalate 행 끝에 "(needs_input Task에는 보내지 않는다. ❓가 그 사유를 싣는다)"를 더한다.
- `docs/core/design/17-18-telegram-handoff.md` 규칙 2의 "키와 본문 형식, ❓ 답장이 answer가 되는 것은 그대로다." → "키와 ❓ 답장이 answer가 되는 것은 그대로다. ❓ 본문은 가장 최근 Maestro 결과가 escalate면 그 사유, 아니면 질문 원문이다([escalate-question](../../design/escalate-question.md))." 같은 규칙의 "Maestro escalate·한도·결정, Goal 완료, release 행은 바뀌지 않는다." → "Maestro 한도·결정, Goal 완료, release 행은 바뀌지 않는다. Maestro escalate 행은 needs_input Task에는 보내지 않는다(❓가 그 사유를 싣는다)."
- `docs/core/design/17-13-briefing.md` "바뀌지 않는 것"의 "알림 다섯 종류와 키" 뒤에 "(needs_input의 ❓ 본문은 [escalate-question](../../design/escalate-question.md))"를 더한다.

**바꾸지 않는 것.** `TaskHandedOver`·`MaestroNotices`·`TelegramQuestion`·`answer` 경로, 키 형식, `seed`, ⛔ blocked 알림, 한도 알림, "🧭 Maestro 결정", UI 받은편지함, implementer 계약의 `ask_user`(Maestro에게 묻는 질문이므로 길이 규칙을 두지 않는다), briefer.

## 3. Task

1. **`escalate-question` — needs_input의 ❓를 Maestro escalate 사유 하나로 보내고 Maestro가 사유를 요약해 쓴다** — 이 Goal 2절, DESIGN §17.5(tool 표), §17.11-4(알림 표), §17.18(규칙 1·2). 부족한 것: 1-1, 1-2, 1-3. 완료 조건:
   - 새 테스트 `TestTelegramQuestionCarriesEscalateReason`(`cmd/theora/telegram_handover_test.go`, `newTelegramTest`·`telegramAsked`·`telegramEscalate` fixture): needs_input Task에 escalate Maestro run을 두고 `notify`하면 전송이 **하나**이며 `❓ T-4 | task`로 시작하고 본문에 escalate의 `reason`("사람 선택")이 있고 질문 원문("질문 원문")이 없으며 `reply_markup`이 있다. `🧭 g/t`로 시작하는 전송이 없고 `maestro:g/t:<run id>` 키가 저장되지 않는다. 같은 테스트의 두 번째 경우: escalate 없이 한도 note(`{"maestro":"limit reached"}`)만 있으면 ❓ 본문이 질문 원문이고 `🧭 g/t Maestro 한도 도달`이 함께 온다. 세 번째 경우: `gate_failed` blocked Task의 escalate는 지금처럼 ⛔와 🧭 둘이 온다.
   - `TestTelegramNotificationKeysAndText`(`cmd/theora/telegram_notices_test.go`)를 새 시그니처에 맞춘다: `telegramTaskNotice(task, runs, "")`는 질문 원문 3,500자 절단 그대로, `telegramTaskNotice(task, runs, "사유")`는 본문이 "사유"; `telegramMaestroNotices`의 escalate는 needs_input Task에 `maestro:` 알림을 만들지 않고 한도 알림만 만들며, `gate_failed` Task에는 지금처럼 둘을 만든다.
   - 기존 `TestTelegramWaitsForMaestroHandover`(하위 `needs_input escalate`는 ❓ 하나·🧭 없음, 본문 "어느 쪽?" 단언을 escalate 사유 "사람 선택"으로 고친다), `TestTelegramSendsOnMaestroLimit`, `TestTelegramRebindKeepsIncidentKeys`·`TestTelegramSeedsWithoutSending`(`seq_test.go`·`telegram_test.go`의 ❓ 접두·`input:` 키 단언)이 통과한다.
   - `core/agent/packet_test.go`의 `TestRoleCodeBudgetAuthority` 표에 `maestro/agent.md`의 필수 구절 `"The escalate reason is the only text the human reads"`를 더한다. `roles/maestro/agent.md`는 4,000~16,000자 안이다(`TestMaestroRoleContract`, `core/agent/maestro_test.go`).
   - 네 설계 문서가 2절의 문장대로 바뀐다(리뷰어가 diff로 확인).
   - 구현자는 실행한 `go test ./cmd/theora -run 'Telegram' -count=1`과 `go test ./core/agent -run 'Role' -count=1` 원문을 보고에 남긴다.
   - 변경 허용 경로: `cmd/theora/telegram_notices.go`, `cmd/theora/telegram_notices_test.go`, `cmd/theora/telegram_handover_test.go`, `cmd/theora/telegram_test.go`, `cmd/theora/seq_test.go`, `roles/maestro/agent.md`, `core/agent/packet_test.go`, `docs/core/design/17-05-maestro.md`, `docs/core/design/17-11-console.md`, `docs/core/design/17-13-briefing.md`, `docs/core/design/17-18-telegram-handoff.md`. touches: `cmd/theora/telegram_notices.go`, `roles/maestro/agent.md`, 네 설계 문서.

   규칙: 정본은 이 Goal 설계 §2이며 DESIGN §17.5·§17.11-4·§17.18을 읽는다. 식별자·파일·테스트 이름에 DESIGN §3.2 금지어를 쓰지 않는다. 변경 범위는 위 허용 경로다. 구현자는 위 집중 검사를 실행하고 원문을 남기며, 전체 검사는 gate가 담당한다.

Task가 하나라 goal-review는 붙지 않는다.

## 4. 이 Goal 밖

- UI 받은편지함의 needs_input 카드와 🧭 escalate 카드를 하나로 합치는 일(화면 선택이며 Telegram과 달리 원문을 볼 곳이 필요하다).
- ⛔ blocked Task의 사유와 🧭 escalate를 하나로 합치는 일.
- implementer `ask_user` 질문의 형식(Maestro가 읽는 글이며 이번 요청의 대상이 아니다).
