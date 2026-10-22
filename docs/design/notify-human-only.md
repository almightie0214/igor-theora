# 알림을 사람이 할 일로만 좁힌다 (notify-human-only)

Maestro가 이미 `answer`로 답한 결정은 콘솔 받은편지함과 Telegram에 더 나오지 않고, 자가개선(retro)은 Telegram으로 보내지 않으며 받은편지함 카드로만 남는다.

## 0. 결과

**요청.** 에스컬레이트 알림은 사람이 답해야 하는 것만 오게 한다. Maestro 선에서 답이 된 일은 사람이 신경 쓸 필요가 없으므로 알림에서 뺀다. 자가개선은 retro가 맡으니 Telegram 알림에서 뺀다. 엔진과 Goal 관련 알림은 계속 받는다.

**사람이 정한 것.**
- Maestro가 이미 답한 결정(🧭 조율자 결정)은 콘솔 받은편지함과 Telegram에서 모두 뺀다.
- 자가개선은 받은편지함 카드로 남긴다. 그 카드가 retro 상담을 시작하는 입구이기 때문이다. Telegram의 🔁 알림(카드별 알림과 "제안 없음" 알림)은 뺀다.
- 그 밖의 알림은 그대로 둔다.
  - Maestro가 사람에게 넘긴 ❓ 질문, ⛔ 막힘, 🧭 escalate·한도 도달. 지금처럼 `TaskHandedOver`일 때만 나온다.
  - 🔧 명령 승인
  - 설계 등록 준비
  - 엔진 정지·인증 중단·전송 실패
  - ✅ Goal 완료와 issue 닫기 실패
  - 대화 승인·차단

**관찰할 수 있는 결과.**
- 진행 중인 Task에 Maestro `answer`가 있어도 받은편지함(`/api/snapshot`의 `inbox`)에 `decision` 행이 없다. 종 개수에도 들어가지 않는다. Telegram으로 `decision:` 키 메시지가 가지 않는다.
- 결정 내용은 Task 상세 로그의 Maestro run에 그대로 남는다. 이의는 지금처럼 UI의 지시(tell)로 한다.
- 성공한 retro run이 있어도 Telegram으로 `retro:` 키 메시지가 가지 않는다. 열린 retro 카드는 받은편지함에 남고, 누르면 지금처럼 설계 상담이 열린다.
- DESIGN §19.1·§19.2·§19.4가 이 상태를 적는다.

**확인 방법.**
- 리뷰 전 필수 (구현자가 고치고, 엔진이 candidate gate의 `cmd/theora` 묶음에서 실행해 그 판본에 기록한다)
  - `TestConsoleInbox/ConsoleInboxDropsResolvedMaestro/answer`: needs_input Task에 Maestro run이 `answer`로 끝나고 Task가 ready이면 inbox가 비어 있다. 지금 구현에서는 `decision` 행 하나가 있으므로 실패한다.
  - `TestTelegramNotices/TelegramWaitsForMaestroHandover/needs_input answer`: 같은 상황에서 `notify`가 아무것도 보내지 않고 `decision:g/t:<run>` 전송 기록이 없다. 지금 구현에서는 🧭 Maestro 결정 한 통을 보내므로 실패한다.
  - 사람에게 넘긴 escalate·한도·질문, 명령 승인, 등록 준비, 회고 카드 받은편지함, 엔진 정지는 기존 계약 테스트가 같은 gate에서 계속 확인한다(`ConsoleInboxDropsResolvedMaestro`의 escalate·limit, `InboxShowsRunRequest`, `InboxShowsDesignReady`, `TelegramWaitsForMaestroHandover`의 escalate 행들).
  - retro Telegram 전송은 기능 자체를 지우는 것이다. DESIGN §3.3은 지워진 흐름의 부재를 테스트하지 말라고 한다. 그래서 테스트를 새로 두지 않고, 리뷰어가 diff에서 `telegram_retro.go` 삭제와 호출 제거를 확인한다.
- 착륙 뒤 운영 관찰 (운영자, 운영 콘솔·연결된 Telegram, 증거는 `.theora/evidence/notify-human-only/`)
  - REVIEW-PROTOCOL §8의 콘솔 화면 검수로 받은편지함을 본다. 증거에는 캡처, 그리고 확인한 항목과 못 한 항목을 남긴다.
    - Maestro가 `answer`한 진행 중 Task가 있어도 종 개수와 목록에 조율자 결정 행이 없어야 한다.
    - retro 카드 행은 남고 누르면 상담이 열려야 한다.
  - 다음 Maestro `answer`와 다음 성공한 retro run 뒤에 Telegram으로 🧭 Maestro 결정이나 🔁 자가개선 메시지가 오지 않았는지 본다.

## 1. 부족한 것

1-1. 받은편지함이 Maestro `answer`를 사람의 일처럼 넣는다. `cmd/theora/console_snapshot.go:330-331`은 Task가 done이 아니면 `consoleDecisionRow`를 넣는다. `console_snapshot.go:344-345`가 `kind: "decision"`, `title: "🧭 Maestro 결정"` 행을 만든다. 이번 T-836 알림이 이 행이다.

1-2. Telegram이 Maestro `answer`를 보낸다. `cmd/theora/telegram_notices.go:241-242`가 `decision:<goal>/<task>:<run>` 키로 "🧭 Maestro 결정 … 이의가 있으면 UI의 지시(tell)로 알려 주세요"를 만든다. `telegram_notices.go:125-148`의 `telegramCurrentMaestro`는 answer일 때 넘김 판정 없이 `telegramMaestroNotices`를 부른다.

1-3. Telegram이 retro 결과를 보낸다. `telegram_notices.go:72-76`이 `telegramRetroNotices`를 후보에 붙인다. `cmd/theora/telegram_retro.go:14-40`은 성공 run마다 카드별 `retro:R<run>.<n>`과 카드 없는 run의 `retro:<run>` "제안 없음"을 만든다.

1-4. DESIGN이 지금 동작을 규칙으로 적고 있다.
- `docs/core/design/19-notify.md:10-11`: "🧭는 Maestro의 결정 통지다", "Maestro `answer` 행은 Task가 `done`·`closed`가 아닐 때 표시한다"
- `19-notify.md:16`: inbox 종류에 `decision`이 있다.
- `19-notify.md:24`: "Task 질문·막힘·결정" 행
- `19-notify.md:75`: Telegram 표의 `decision:` 키
- `19-notify.md:78`: 🔁 자가개선 행

1-5. 계약 목록 문장이 결정을 받은편지함 대상으로 적는다. `docs/core/TESTS.md:269`의 ConsoleInbox에 "현재 사람 넘김·결정·승인…"이라고 되어 있다.

1-6. 기존 테스트 두 줄이 지금 동작을 단언한다.
- `cmd/theora/console_inbox_contract_test.go:109-126`의 `consoleInboxDecisionUntilDone`은 answer 뒤 `decision` 행 하나를 기대한다.
- `cmd/theora/telegram_handover_contract_test.go:78-100`의 `telegramWaitsAnswer`는 🧭 Maestro 결정 한 통과 `decision:` 기록을 기대한다.

재사용할 것(관찰):
- `console_snapshot.go:333-340`은 escalate·한도를 `TaskHandedOver`로 거르는 경로이며 그대로 쓴다.
- `telegram_handover_contract_test.go:230-252`의 `telegramWaitsRetry`가 "Maestro가 스스로 푼 막힘은 보내지 않는다"는 같은 계약의 retry 줄이다. answer 줄도 이 모양이 된다.
- CLI는 이미 answer를 항상 빼고 보여 준다(`docs/core/design/10-cli.md:122`).
- 받은편지함 retro 카드는 `cmd/theora/console_retro.go:20-40`이 만들며 바꾸지 않는다.

## 2. 흐름

2-1. **받은편지함.** `consoleMaestroNotice`(`console_snapshot.go`)는 `answer` notice에 행을 만들지 않는다.
- 대상은 `escalate` 또는 `Limit`인 notice뿐이다. 둘 다 지금처럼 `engine.TaskHandedOver`가 참일 때만 `consoleMaestroRow`로 넣는다.
- `answer`이면서 `Limit`인 notice는 한도 행만 같은 넘김 판정으로 나온다.
- `consoleDecisionRow`는 지운다.
- 종 개수와 Telegram `/status`의 받은편지함 개수는 같은 snapshot을 세므로 함께 줄어든다(§19.5).

2-2. **Telegram 결정.** `telegramMaestroNotices`(`telegram_notices.go`)에서 `answer` 분기를 지운다.
- `escalate`의 `maestro:` 키와 `Limit`의 `limit:` 키는 그대로다.
- 바인딩 seed(`telegram_notices.go:250-264`)는 같은 후보 목록을 쓰므로 따로 고치지 않는다.

2-3. **Telegram 회고.** `telegramCandidates`에서 `telegramRetroNotices` 호출을 지우고 `cmd/theora/telegram_retro.go`를 삭제한다. 다른 곳에서 쓰는 코드가 아님을 확인했다(`retroNoticeCard`는 이 파일 안에서만 쓰인다).

2-4. **이미 저장된 기록.** `telegram_messages`에 남은 `decision:`·`retro:` 키 행은 지우지 않는다. 그 키로 새 후보가 생기지 않으므로 읽히지 않을 뿐이며, 운영 DB는 바꾸지 않는다.

## 3. 문서

DESIGN `docs/core/design/19-notify.md`의 다음 절을 현재 동작으로 다시 쓴다.
- §19.1: 10-11행의 결정 통지 두 줄을 이렇게 바꾼다. "Maestro가 `answer`·`retry`로 스스로 푼 막힘은 사람의 일이 아니므로 받은편지함·Telegram에 넣지 않는다. 결정 내용은 Task 상세의 Maestro run에서 보고 이의는 UI의 지시(`tell`)로 한다. `escalate`·한도 도달은 현재 넘김 판정이 참일 때만 표시한다."
- §19.2: 16행의 inbox 종류에서 `decision`을 빼고, 24행의 행 이름을 "Task 질문·막힘·Maestro 넘김"으로 바꾼다.
- §19.4: 75행을 "🧭 Maestro 넘김·한도"로 바꾸고 `decision:` 키와 tell 안내를 뺀다. 78행 🔁 자가개선 행을 지운다. 81행의 "결정 본문 등은" 같은 결정 메시지 언급도 정리한다.

`docs/core/TESTS.md:269`의 ConsoleInbox 문장에서 "결정"을 빼고 "Maestro가 스스로 푼 사건은 넣지 않으며"를 더한다. DESIGN에는 날짜·이전 동작·결정 이력을 적지 않는다.

## 4. 하지 않는 것

4-1. 콘솔 JS(`cmd/theora/console/console.js:964`, `:974`)의 `decision` 종류 이름표는 손대지 않는다. 서버가 그 행을 보내지 않으면 쓰이지 않는다. 지우려면 그 이름표를 fixture로 쓰는 `console_project_route_test.mjs:1113`, `console_toast_test.mjs:180`까지 바꿔야 해서 이 Goal의 범위를 넘는다. 화면 코드 정리는 후속으로 둔다.

4-2. 브리핑 packet의 Inbox(`core/engine/brief.go`)와 briefer 계약(DESIGN §12)은 바꾸지 않는다. 사람이 물을 때만 답하는 경로이며 알림이 아니다.

4-3. Maestro 역할 계약 `roles/maestro/agent.md:23`의 "answer 첫 줄을 결정 한 문장으로" 규칙은 그대로 둔다. Task 상세 로그에서 읽는 첫 줄로 계속 쓰인다.

4-4. 받은편지함 retro 카드, 등록 준비 설계, 명령 승인, 엔진·계정·전송 실패, Goal 완료·issue 닫기 실패, 대화 승인·차단 알림은 바꾸지 않는다.

4-5. `telegram_messages`에 남은 옛 `decision:`·`retro:` 행은 정리하지 않는다(2-4).

4-6. CLI `theora status`(§10)는 이미 answer를 빼므로 바꾸지 않는다.

## 5. Task

1. **`drop-resolved-notices` — Maestro 결정과 회고 Telegram 알림을 뺀다** (약 80줄) — 설계 §2·§3. 부족한 것: 1-1, 1-2, 1-3, 1-4, 1-5, 1-6. 완료 조건 테스트: 아래 두 테스트 줄, 그리고 기존 escalate·limit·run_request·design_ready·escalate Telegram 줄이 계속 통과한다.
   - `TestConsoleInbox/ConsoleInboxDropsResolvedMaestro/answer`: 기존 `decision` 줄을 바꾼다. needs_input Task에 `store.Answer(..., "maestro")` 뒤 Maestro run이 `{"action":"answer"}`로 끝나면 `/api/snapshot`의 inbox 길이가 0이다.
   - `TestTelegramNotices/TelegramWaitsForMaestroHandover/needs_input answer`: 기존 줄을 바꾼다. 같은 상황에서 `notify` 뒤 전송이 0건이고 `HasTelegramMessage("decision:g/t:<run>")`가 false다.

   변경 허용 경로: `cmd/theora/console_snapshot.go`, `cmd/theora/telegram_notices.go`, `cmd/theora/telegram_retro.go`, `cmd/theora/console_inbox_contract_test.go`, `cmd/theora/telegram_handover_contract_test.go`, `docs/core/design/19-notify.md`, `docs/core/TESTS.md`. touches: `cmd/theora/console_snapshot.go`, `cmd/theora/telegram_notices.go`, `cmd/theora/telegram_retro.go`, `docs/core/design/19-notify.md`, `docs/core/TESTS.md`. deps: 없음.

   brief — 왜: Maestro가 이미 답한 결정과 회고 결과가 사람이 할 일이 아닌데도 종과 휴대폰 알림으로 와서, 사람이 답할 것만 알린다는 원칙을 흐린다. 무엇을: 받은편지함의 `decision` 행, Telegram의 `decision:`·`retro:` 알림이 사라지고, 사람 넘김·승인·엔진·Goal 알림과 받은편지함 retro 카드는 그대로 남는다. 어떻게: `consoleMaestroNotice`의 answer 분기와 `consoleDecisionRow`, `telegramMaestroNotices`의 answer 분기, `telegramRetroNotices` 호출과 `telegram_retro.go`를 지운다. 기존 `TaskHandedOver` 경로는 손대지 않는다. 두 테스트 줄은 retry 줄과 같은 모양으로 바꾸고, §19.1·§19.2·§19.4와 TESTS.md ConsoleInbox 문장을 고쳐 쓴다.
