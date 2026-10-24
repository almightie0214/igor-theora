# 비서 승인 카드는 답하거나 요청이 닫힐 때까지 유효하다 (assistant-ask-wait)

설계 대화의 비서 승인 카드(🔐 승인 요청)는 10분 시계로 만료되지 않는다. 사람이 콘솔이나 Telegram에서 승인·항상·거부를 고르거나, 엔진이 그 요청의 대기를 끝내면(대상 변경, 정지, 재시작, run 한도) 닫힌다. 요청의 끝은 run events의 기록 하나로 정한다. 엔진 대기, store의 목록·결정 수용, 콘솔 표시, Telegram 답장이 모두 그 기록을 본다.

## 0. 결과

사용자 요청(2026-10-25): board-game 설계 대화 분석의 4번 "승인 카드가 10분이면 말없이 만료됨"을 듣고 "그것들도 다 초안 써서 올리자."

관측(2026-10-24, board-game chat 2, DB 대조):

- run 14에서 사용자가 "만들어서 돌려도 된다"를 고른 뒤 설계자가 `.theora/tmp/stubcount.fsx`를 쓰려 했다. 행동 판정 입력이 잘려(`input truncated`) 승인 카드가 떴고, 10분 뒤 거절됐다. 사용자는 다음 카드에서 "지금 PC 앞에 있다. 다시 시도한다"를 골라야 했다.
- run 19에서 메모리 파일 `dotnet-env.md` 수정 승인 카드도 10분 뒤 거절됐다. 메모리는 바뀌지 않았다.
- 원인 1: 승인 수명이 이유 없는 시간 상수다. 같은 10분이 여러 곳에 따로 있다.
  - 엔진 대기: `waitAssistantAsk`
  - store: `PendingAssistantAsks`, `DecideAssistantAsk`
  - 콘솔 상태: `assistantTurnNotes`, 카드 시계 `assistantClocks`(진행 타이머 `progressClocks`가 매초 부른다)
  - Telegram 카드 제목: `🔐 비서 승인 요청 (10분)`(`telegramAssistantCard`, `assistantReply`의 카드 확인)
  - DESIGN §19: "승인 요청은 10분 유효"
- 원인 2: 요청이 끝났다는 사실이 기록되지 않는다. 엔진 대기는 대상 파일이 바뀌면 `"changed"`로 끝나고 도구는 거절된다. 그런데 store와 콘솔은 run이 활성인지만 본다. 시간 상수만 지우면, 이미 끝난 요청의 카드가 턴이 끝날 때까지 `pending`으로 남고 늦은 승인도 저장된다.
- Task 명령 승인(`run_request`)에는 시간 만료가 없다. 요청한 Task가 그 막힘에 있는 동안 유효하다(`runRequestValid`).

결과:

- **요청의 끝은 기록 하나다.** 요청이 닫히는 경우는 두 가지다.
  - 사람의 결정 note(`assistant_decision`, by human)가 있을 때
  - 엔진의 닫음 note(`assistant_decision`, decision `closed`, by engine)가 있을 때
- **사람의 결정과 엔진의 닫음은 같은 store 전이 하나를 쓴다.** `DecideAssistantAsk`가 by human(allow·always·deny)과 by engine(`closed`)을 모두 받는다. 한 writer transaction 안에서 기존 기록이 있는지 확인하고, 없을 때만 기록한다. 그래서 한 요청의 종료 기록은 언제나 하나다. 먼저 확정된 쪽이 이긴다.
  - 엔진이 닫으려 할 때 사람의 결정이 이미 있으면, 그 결정이 요청의 결과다. 실행 직전의 대상 변경 검사(`AssistantUnchanged`)는 지금처럼 따로 돈다. 그래서 대상이 바뀐 뒤의 승인은 실행되지 않고 도구는 `changed`로 거절된다.
  - 사람이 결정하려 할 때 닫음이 이미 있으면 `ErrAssistantAskExpired`다.
- 엔진은 대기를 끝낼 조건(대상 변경, ctx 취소)이 생기면 닫음 전이를 부른다. 그 전이가 기록되거나 사람의 결정이 확인될 때까지 대기를 끝내지 않는다. 저장이 실패하면 1초 뒤 다시 부른다. ctx가 끝나 기록하지 못한 채 run이 닫히면, 지금처럼 run 비활성이 닫음이다. 그래서 "엔진 대기는 끝났는데 store는 요청이 열려 있다고 보는" 상태가 남지 않는다. 도구 오류를 run 종료로 바꾸는 경로는 필요 없다.
- **유효한 요청**은 run이 활성이고, 턴이 미답이며, 결정·닫음 note가 없는 요청이다. 시간은 보지 않는다. 기다림의 상한은 이미 있는 턴의 `max_run_duration`(기본 2시간)과 사용자의 대화 정지다.
- **모든 읽는 쪽이 같은 규칙을 쓴다.**
  - store의 대기 목록과 결정 수용: 닫힌 요청에 대한 결정은 `ErrAssistantAskExpired`다.
  - 콘솔: 닫힌 요청을 "만료 · 실행하지 않음"으로 보인다.
  - Telegram: 답장은 저장된 chat·message 연결(`TelegramAssistantAsk`)로 run·seq를 찾은 뒤, 카드 제목을 보기 전에 그 요청의 상태를 읽기 전용으로 먼저 판정한다. 닫혔으면 "만료됨", 사람이 이미 결정했으면 "이미 처리됨"이다. 열린 요청에만 잘린 카드 확인과 결정 수용(유효성 재검사 포함)을 한다.
- 카드의 남은 시간 표시와 시계(`assistantClocks`와 그 호출)를 없앤다. Telegram 카드 제목은 `🔐 비서 승인 요청`이다. 상태를 제목보다 먼저 보므로, 엔진 교체 재시작으로 닫힌 옛 제목(`(10분)`) 카드에 답장해도 "만료됨"이 나온다. 옛 제목을 받는 판독은 두지 않는다.
- 도구 결과: 대기가 끝나면 도구는 지금처럼 `대상이 바뀌었거나 요청이 중단되었다 — 다시 요청한다`로 거절된다. 이 경로 말고는 거절할 일이 없으므로, 닿지 않게 되는 `expired` 분기와 그 번역은 지운다.

확인 방법:

- 리뷰 전 필수: `TestAssistantDecisions`(core/store)
  - `timeout` 행: 카드 시각에서 11분 뒤에도 run이 활성이고 턴이 미답이며 닫음 note가 없으면 결정이 기록된다.
  - 새 `closed` 행: 엔진 닫음 note가 있으면 결정은 `ErrAssistantAskExpired`이고 대기 목록에 없다.
  - 기존 run 종료·`stopped`·`answered` 행은 그대로다.
- 리뷰 전 필수: `TestAssistantTurn`(core/engine)에 대기 행을 더한다.
  - fake clock을 11분 넘겨도 대기가 이어지고, 그 뒤 결정이 기록되면 행동이 실행된다.
  - 대기 중 대상 파일을 바꾸면 도구는 거절되고 닫음 note가 남는다. 같은 run이 계속 도는 동안 그 카드의 늦은 승인은 거부되고 행동은 실행되지 않는다.
  - 대상 변경 뒤 닫음 저장을 처음 한 번 실패시키면, 도구 호출은 다음 시도에서 닫음이 기록될 때까지 끝나지 않는다. 기록 뒤 도구는 `changed`로 거절되고, 그 카드의 늦은 승인은 거부된다.
- 리뷰 전 필수: `TestAssistantDecisions`(core/store)에 경합 행을 더한다. 두 연결에서 사람 승인과 엔진 닫음을 양쪽 순서로 보낸다. 기록은 하나이고, 먼저 확정된 쪽이 남는다. 뒤의 호출은 `ErrAssistantAskDecided` 또는 `ErrAssistantAskExpired`다. 콘솔·Telegram·엔진이 같은 결과를 읽는다.
- 리뷰 전 필수: `TestLanguageTalk`(core/engine)의 `approval expired` 행을 `approval closed`로 바꾼다. 대상 변경으로 닫힌 요청의 도구 결과가 작성 시점 언어의 `대상이 바뀌었거나 요청이 중단되었다` 문구이고, 그 뒤 모델 답이 이어지는지 본다.
- 리뷰 전 필수: `TestConsoleChat`(cmd/theora)의 `ConsoleAssistantDecide`·`ConsoleAssistantDOM`
  - 11분 지난 열린 카드는 `pending`이고 결정이 200이다. 닫음 note가 있는 카드는 `expired`이고 결정은 410이다.
  - DOM은 진행 중 대화에서 진행 타이머가 여러 번 돈 뒤에도 승인 버튼이 동작하고 콘솔 오류가 없다.
- 리뷰 전 필수: `TestTelegramChat`(cmd/theora)의 `Approval`이 새 제목 카드로 승인·거부를 확인한다. 닫힌 요청의 "만료됨", 결정된 요청의 "이미 처리됨"을 확인한다. 옛 제목(`(10분)`)으로 보낸, 이미 닫힌 카드에 답장해도 "만료됨"인지 확인한다.
- 착륙 뒤 운영자 관측(evidence `.theora/evidence/assistant-ask-wait/`): 엔진·UI를 새 바이너리로 재시작한 뒤(§15.4·§15.6) 승인 카드를 10분 넘게 두고 승인해 행동이 실행되는지 본다.

## 1. 부족한 것

1. 승인 수명이 시간 상수이고, 같은 상수와 문구가 엔진·store·콘솔·Telegram·DESIGN §19에 따로 있다.
2. 엔진이 요청 대기를 끝낸 사실을 기록하지 않아, store·콘솔·Telegram이 끝난 요청을 유효하다고 볼 수 있다. 종료를 기록하는 전이가 사람 쪽(`DecideAssistantAsk`)에만 있다.
3. 카드 시계(`assistantClocks`)와 진행 타이머의 호출(`progressClocks`)이 시간 만료를 화면에서 다시 구현한다.
4. 닿지 않게 될 `expired` 도구 결과 분기와 번역, 그것을 검사하는 `LanguageTalk` 행이 남는다.
5. DESIGN §12.6·§19·§20에 요청 수명 규칙(닫음 기록, Task 명령 승인과 같은 기준)이 없다.

## 2. 설계

- `core/engine/assistant_ask.go`: `waitAssistantAsk`에서 시각 검사를 지운다. 끝낼 조건이 생기면 `DecideAssistantAsk(run, seq, "closed", "engine")`를 부른다. 기록됐거나 `ErrAssistantAskDecided`(사람의 결정이 먼저)면 그 결과로 끝내고, 다른 오류면 1초 뒤 다시 부른다.
- `core/agent/assistant_run.go`: 닿지 않게 되는 `expired` 분기를 지운다.
- `core/store/assistant_asks.go`
  - `PendingAssistantAsks`와 `DecideAssistantAsk`에서 시각 조건을 지운다. 쓰지 않게 되는 `PendingAssistantAsks`의 `now` 인자도 지우고 호출처를 고친다.
  - `DecideAssistantAsk`는 by `engine`과 decision `closed`를 받는다(by engine은 closed만). 이전 기록이 `closed`이면 `ErrAssistantAskExpired`, 사람의 결정이면 `ErrAssistantAskDecided`다. 지금처럼 run 활성 확인과 기존 기록 확인, 기록을 한 writer transaction 안에서 한다.
- `cmd/theora/console_assistant.go`: 상태는 그 요청의 종료 기록(하나뿐이다. `closed`는 `expired`)과 run 활성만으로 정한다. `assistantTurnFields`·`assistantTurnNotes`의 `now` 인자를 지우고 `console_design.go`의 호출을 고친다.
- `cmd/theora/console/views.js.d/08-assistant-turn.js`의 `data-ask-until`, `cmd/theora/console/design.js.d/18-assistant.js`의 `assistantClocks`, `cmd/theora/console/design.js.d/20-progress.js`의 호출을 지운다.
- `core/store/assistant_asks.go`에 읽기 전용 `AssistantAskState(ctx, run, seq)`(open·decided·closed)를 둔다. `DecideAssistantAsk`와 같은 판정 SQL을 쓴다.
- `cmd/theora/telegram_assistant.go`: `assistantReply`가 `TelegramAssistantAsk` 다음에 `AssistantAskState`를 먼저 보고, 열린 요청에만 카드 확인과 `DecideAssistantAsk`를 한다. 카드 제목과 확인 문자열을 `🔐 비서 승인 요청`으로 바꾼다.
- `core/lang`: 네 언어 `notice.json`의 제목, `talk.json`의 `expired` 문구, `chat.json`의 `(남은 시간 {0}:{1})`를 고친다.
- `docs/core/design/12-roles.md` §12.6에 요청 수명 규칙을 적는다. `docs/core/design/19-notify.md`의 "10분 유효"를 같은 규칙으로 바꾼다. `docs/core/TESTS.md`의 `AssistantDecisions`·`LanguageTalk`·콘솔·Telegram 계약 문장을 고친다.

## 3. 하지 않는 것

- 판정 입력이 잘렸을 때 승인 카드로 가는 규칙과, 오염된 턴의 메모리 쓰기 승인 규칙은 바꾸지 않는다.
- 기다리는 동안 run 시간 한도를 멈추지 않는다.
- 알림 경로(콘솔 카드, Telegram 🔐)는 늘리거나 줄이지 않는다.
- 옛 Telegram 제목을 받는 전환 판독은 두지 않는다(위 이유).

## 4. Task

### ask-lifetime

부족한 것 1–5. 변경 허용 경로:

- `core/engine/assistant_ask.go`
- `core/engine/contract_assistant_test.go`
- `core/engine/contract_chat_checkpoint_test.go`
- `core/engine/language_talk_contract_test.go`
- `core/store/assistant_asks.go`
- `core/store/contract_assistant_decisions_test.go`
- `core/store/contract_telegram_chat_test.go`
- `core/agent/assistant_run.go`
- `cmd/theora/console_assistant.go`
- `cmd/theora/console_design.go`
- `cmd/theora/console_assistant_contract_test.go`
- `cmd/theora/console_assistant_test.mjs`
- `cmd/theora/telegram_assistant.go`
- `cmd/theora/telegram_assistant_contract_test.go`
- `cmd/theora/console/views.js.d/08-assistant-turn.js`
- `cmd/theora/console/design.js.d/18-assistant.js`
- `cmd/theora/console/design.js.d/20-progress.js`
- `core/lang/en/chat.json`
- `core/lang/en/notice.json`
- `core/lang/en/talk.json`
- `core/lang/ja/chat.json`
- `core/lang/ja/notice.json`
- `core/lang/ja/talk.json`
- `core/lang/zh-Hans/chat.json`
- `core/lang/zh-Hans/notice.json`
- `core/lang/zh-Hans/talk.json`
- `core/lang/zh-Hant/chat.json`
- `core/lang/zh-Hant/notice.json`
- `core/lang/zh-Hant/talk.json`
- `docs/core/design/12-roles.md`
- `docs/core/design/19-notify.md`
- `docs/core/TESTS.md`

읽을 절: DESIGN §12.6, §15.4, §15.6, §19(비서 승인 답장), §20.3, §20.4, §20.7. 완료 조건: `TestAssistantDecisions`·`TestTelegramChatLookup`(core/store), `TestAssistantTurn`·`TestChatCheckpoint`·`TestLanguageTalk`(core/engine), `TestConsoleChat`·`TestTelegramChat`(cmd/theora)가 통과한다. 생산 코드는 약 10줄 줄어든다.
