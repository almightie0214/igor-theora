# Telegram 알림 검사가 콘솔 응답을 막지 않는다 (notify-lock)

_revision 3 (2026-10-21): r2 지적 반영. 수신 loop의 실패 기록에도 거부 표시 보존 조건을 적용했다. 답장 사례의 판정 방식을 명시했다._

_revision 2 (2026-10-21): r1 지적 반영. 전송·기록과 답장 처리의 순서를 새 `sendMu`로 보장했다. 전송마다 현재 세션·거부 상태를 확인한다. 실행 계획 단언을 결과 계약으로 바꿨다. 테스트는 채널 순서로 확인한다. designer 형식을 맞추고, DESIGN 문장은 현재 규칙만 적는다._

## 0. 결과

사용자 보고(2026-10-21): "다른 화면에 있다가 대화 누르면 좀 느리게 열릴때가 있어. 원인 찾아봐."

원인을 확인한 뒤 사용자가 정했다: "telegram notify 잠금 범위 축소 + 후보 스캔 축소로 후속 Goal 초안을 써 줘."

결과로 보이는 상태는 셋이다.

- 콘솔 설정 응답(`GET /api/settings`)과 `/telegram/*` 설정 요청은 Telegram 알림 후보 검사와 전송을 기다리지 않는다. 대화 화면은 처음 들어올 때 이 응답을 함께 기다리므로 대화도 그만큼 늦게 열리지 않는다.
- 알림 전송과 기록은 지금과 같다.
  - 사건 키당 한 번 보낸다.
  - 성공한 message id를 저장한 뒤에만 보낸 것으로 친다.
  - 바인딩 seed 규칙도 그대로다.
  - 보낸 질문·승인에 대한 답장은 그 전송의 기록이 끝난 뒤에 처리된다.
  - 연결 해제와 토큰 변경은 진행 중인 전송을 취소하고, 남은 후보를 보내지 않는다.
- 알림 후보와 콘솔 snapshot이 쓰는 note 조회 셋은 읽을 run에서 `events_run_kind` 색인으로 읽는다. 결과 행과 순서는 지금과 같다.

확인:

1. 리뷰 전 필수(구현자, attempt worktree, 엔진 candidate gate 원문이 증거):
   - `go test ./cmd/theora -run '^TestTelegramNotices$' -count=1` exit 0.
   - `go test ./core/store -run '^TestRunEvents$' -count=1` exit 0.
   - `go test ./core/store -run '^TestTelegramChatLookup$' -count=1` exit 0.
   - 각 명령이 확인하는 동작은 §5 완료 조건 테스트에 적었다. 세 명령은 designer가 현재 main에서 그대로 실행해 exit 0을 확인했다. 전체 검사는 gate가 한다.
2. 착륙 뒤 운영 관찰(운영자, 실제 콘솔과 운영 DB, `.theora/evidence/notify-lock/`에 원문):
   - UI를 재시작한 뒤, 엔진이 일하는 동안 Task 보드 → 대화를 10회 오가며 `/api/settings` 응답 시간을 잰다. 목표는 1초를 넘는 경우가 없는 것이다.
   - UI 프로세스 CPU, `/api/snapshot` 응답 시간, 세 조회의 실행 시간을 §1 관측과 비교한다.
   - Telegram이 연결된 상태에서 Task 질문·명령 승인 알림이 한 번씩 오고, 그 답장이 원래 요청에 들어가는지 본다.

## 1. 부족한 것

관측 (2026-10-21, main b59bc387 UI, 운영 DB 읽기 전용):

- 콘솔에서 Task 보드 → 대화를 5회 오가자 2회가 3.8초·2.3초 걸렸다. 지연은 전부 `/api/settings`의 응답 대기(2.3~3.8초)였고, 같은 순간 `/api/design`은 90~340ms였다.
- `telegramCandidates`는 Goal 294개, Task 796개, run 8,759개를 다 훑는다. 경합 없는 1회 비용은 `telegramCandidates` 0.87~0.90초, `telegramAssistantNotices` 0.59초였다. 엔진이 일하는 동안 UI 프로세스는 CPU를 0.5~1.6코어 썼다.
- note 조회 셋은 events 421k행 가운데 note 17k개의 payload를 다 읽고, 각 0.23초다. 읽을 run을 앞에 둔 변형은 같은 행 수를 냈다: `LineSteps` 0.021초, `PendingAssistantAsks` 0.010초, `AssistantBlockedEvents` 0.008초.

부족한 것:

1. 대화 화면은 처음 들어올 때 `/api/settings`를 함께 기다린다(`cmd/theora/console/design.js:291`). `/api/settings`는 `telegram.public()`을 부르고(`cmd/theora/telegram_settings.go:24`), `public()`은 `b.mu`를 잡는다(`cmd/theora/telegram.go:77-78`).
2. `notify`는 `b.mu`를 함수 끝까지 쥔 채 다음을 한다(`cmd/theora/telegram_notices.go:275-314`):
   - 브리핑 전송(`:281`)
   - 후보 읽기(`:284`, `:288`)
   - `HasTelegramMessage`
   - `sendMessage` HTTP(`:305`)
   - 기록(`:310`)

   감시 loop는 DB 변경 신호마다, 그리고 60초마다 `notify`를 다시 돈다(`:317-331`). `b.mu`의 주석도 "settings, update handling and notification sends"를 한 잠금으로 묶는다(`cmd/theora/telegram.go:43`).
3. 답장 처리 `accept`는 `b.mu`를 잡고(`cmd/theora/telegram_poll.go:99-100`), 보낸 메시지의 기록으로 원래 요청을 찾는다(`:162`, `:230`, `core/store/telegram.go:37,59,81`). 지금은 `notify`가 전송부터 기록까지 `b.mu`를 쥐고 있어서, 답장이 기록보다 앞서지 않는 순서가 이 잠금에 기대어 있다. 잠금만 좁히면 기록 전에 온 답장이 브리핑으로 처리되고, offset이 진행되어(`telegram_poll.go:93-94`) 입력을 잃는다.
4. `sendReply`는 `b.cfg`의 chat·토큰을 직접 읽는다(`cmd/theora/telegram.go:170-183`). `sendBriefings`도 이 함수를 쓴다(`cmd/theora/telegram_brief.go:71`). `apiFailure`는 거부 상태만 정하고 세션을 끝내지 않으므로(`cmd/theora/telegram_poll.go:35-45`), 검사 중에 생긴 401은 세션만 보아서는 알 수 없다.
5. note 조회 셋이 `WHERE e.kind='note'`로 events 전체를 훑는다: `core/store/line_steps.go:80-82`, `core/store/assistant_asks.go:46`·`:55`, `core/store/assistant.go:118`. 색인은 `(run_id, kind)`뿐이다(`core/store/schema.sql:143`).
   - `line_step` note는 merge attempt의 run에만 기록된다(`core/engine/main_merge.go:33,66,86` → `core/engine/line_steps.go:93`).
   - DESIGN §5 note 정의(`docs/core/design/05-storage.md:241`)는 이 note를 기록하는 run을 적지 않는다.
6. DESIGN §19.4 송신 문단(`docs/core/design/19-notify.md:66`)과 TESTS.md의 `TelegramNotices`·`RunEvents`·`TelegramChatLookup` 문장(`docs/core/TESTS.md:288`, `:198`, `:209`)에 잠금 범위, 전송·답장 순서, run별 note 조회 계약이 없다.

## 2. 알림 전송 잠금

- `telegramBot`에 `sendMu sync.Mutex`를 더한다. 이 잠금은 사건 키 전송과 그 기록, 답장 처리를 직렬화한다.
  - 잠금 순서는 `sendMu` → `mu`다.
  - `mu`는 설정·대기 chat·오류·세션만 지킨다. 주석도 이 범위로 고친다.
- `notify`는 다음 순서로 돈다.
  1. `mu` 안에서 `cfg`·`session`·`rejected`를 복사하고 놓는다. chat이 없거나 거부 상태면 끝낸다.
  2. 잠금 없이 읽는다: 브리핑 후보(`UnsentBriefings`), `telegramCandidates`, `telegramAssistantNotices`, `HasTelegramMessage`.
  3. 보낼 항목마다:
     - `sendMu`를 잡는다.
     - `mu` 안에서 세션이 복사본과 같고, 거부 상태가 아니고, chat id가 같은지 확인한다. 다르면 이번 검사를 끝낸다. 같으면 그 순간의 토큰·chat을 복사한다.
     - `mu`를 놓고 HTTP를 보낸다. context는 복사한 세션에서 만든 10초 제한이다.
     - 성공하면 기록(`SaveTelegramMessage` 또는 `MarkBriefingSent`)까지 마친 뒤 `sendMu`를 놓는다.
- 전송이 실패하면 `mu` 안에서 세션이 그대로이고 아직 거부 상태가 아닐 때만 `apiFailure`로 남긴다. 늦게 도착한 실패가 토큰 거부 표시를 덮지 않게 하기 위해서다. 이번 검사는 그 오류로 끝난다. 수신 loop의 실패 기록(`telegram_poll.go:75-78`)도 같은 조건을 쓴다. 지금은 세션만 확인해서, `notify`가 401을 기록한 뒤 끝난 `getUpdates` 실패가 "토큰 거부"를 일반 오류로 덮을 수 있다.
- `accept`는 `sendMu`를 먼저 잡고 `mu`를 잡는다. 따라서 보낸 질문·승인에 온 답장은 그 기록이 끝난 뒤에 원래 요청을 찾는다. `accept` 안의 응답 전송(`b.send`)은 `sendMu`를 다시 잡지 않는다.
- 전송 함수는 토큰·chat을 인자로 받는다. 기존 `send`·`sendReply`는 `b.cfg`를 넘기는 얇은 호출로 남기고, `accept`와 `/telegram/test`의 잠금 안 호출은 그대로 둔다. 토큰 치환(`b.clean`)도 넘긴 토큰으로 한다. 이렇게 §13의 토큰 비노출을 지킨다.
- 사건 키를 기록하는 알림 송신자는 감시 goroutine의 `notify` 하나다. 바인딩 seed는 chat이 없을 때 `mu` 안에서 돌고, 그때 `notify`는 1단계에서 끝난다. 연결 해제·토큰 변경(`reset`)은 `mu`만 잡고 세션을 취소한다. 그러면 진행 중인 HTTP가 끝나고, 다음 항목은 3단계 확인에서 멈춘다.

## 3. run별 note 조회

세 SQL 모두, 읽을 run의 집합을 앞에 두고 `CROSS JOIN events e ON e.run_id=<run> AND e.kind='note'`로 읽는다. `json_valid` 확인, 기존 필터, `ORDER BY e.seq`(`LineSteps`는 `e.seq,k.key`)는 그대로 둔다. run 집합에는 같은 run이 두 번 들어가지 않는다.

- `LineSteps`: `stage='merge'` run에서 읽는다.
- `PendingAssistantAsks`: `status='running' AND stage='design'` run에서 읽는다. 미답변 turn, 결정 없음, 만료 조건은 그대로다.
  - `assistantAsksSQL`의 공통 머리는 run·seq로 찾는 조회(`assistant_asks.go:134`)도 쓰고, 그 조회는 이미 `run_id`로 좁히므로 그대로 둔다. 바꾸는 것은 `:55`의 목록 조회다.
- `AssistantBlockedEvents`: `design_turns`에 있는 run의 중복 없는 집합에서 읽는다. `design_turns.run_id`는 고유하지 않으므로, 집합을 쓰지 않으면 행이 늘어난다.
- 실행 계획과 시간은 계약이 아니라 성능 관측이다(§0 확인 2).

## 4. 하지 않는 것

1. 끝난 Goal을 후보 검사에서 건너뛰기. Task별 run·issue·승인 요청 조회 약 0.25초를 더 아낄 수 있다. 하지만 Goal이 done이 된 바로 그 검사에서 전송이 실패하면 알림이 빠지는 경계를 새로 정해야 한다. 잠금과 조회를 고친 뒤에도 부족할 때 따로 정한다.
2. `MaestroNotices`(0.16초)의 조회 형태. 콘솔 status와 공유하므로 이 Goal에서 건드리지 않는다.
3. 알림 검사 주기 조절(신호 묶기·최소 간격). 이번 측정으로는 근거가 없다.
4. 대화 화면이 `/api/settings`를 기다리는 구조(`design.js:291`). 응답이 빨라지면 원인이 사라지므로 바꾸지 않는다.

## 5. Task

1. **`notify-lock` — 알림 검사를 잠금 밖으로 옮기고 note 조회를 run별로 읽는다** (약 250줄) — §2, §3. 부족한 것: 1-1, 1-2, 1-3, 1-4, 1-5, 1-6.
   - 완료 조건 테스트:
     - `TestTelegramNotices`의 새 사례 `TelegramSettingsDuringSend`. 가짜 API의 `sendMessage`가 진입 채널을 닫고 해제 채널이나 요청 취소를 기다리게 한다. 붙잡힌 동안 확인할 것:
       - `public()`이 해제 전에 돌아온다.
       - 그 질문 메시지에 온 답장을 다른 goroutine의 `accept`로 넣는다. `accept`가 시작했다는 신호를 받고, 짧게 기다린 동안 `accept`가 끝나지 않는지 본 뒤 해제한다. 그러면 답장이 원래 Task 답변으로 기록되고 브리핑이 생기지 않는다. 느린 스케줄링에서는 이 사례가 잘못 통과할 수는 있지만, 잘못 실패하지는 않는다.
       - 다른 실행에서 붙잡힌 동안 `/telegram/unbind`를 하면, 그 전송은 취소되어 기록되지 않고, 남은 후보는 보내지 않으며, `apiFailure` 오류도 남지 않는다.
       - 실패 판정 대기는 `t.Deadline()`을 쓴다.
     - 기존 사례는 그대로 통과한다: `TelegramNotifiesOnce`, `TelegramSeedsWithoutSending`, `TelegramWaitsForMaestroHandover`.
     - `TestRunEvents`의 새 사례 `NoticeReadsByRun`: merge run의 `line_step` note는 seq 순서로 나오고, merge가 아닌 run의 `line_step` note는 `LineSteps`에 나오지 않는다.
     - `TestTelegramChatLookup`에 다음 경우를 더한다:
       - 한 run이 `design_turns` 두 행에 있을 때 `AssistantBlockedEvents`가 각 차단 note를 한 번씩 seq 순서로 낸다.
       - 실행 중이 아닌 design run의 ask는 `PendingAssistantAsks`에 나오지 않는다.
   - 변경 허용 경로: `cmd/theora/telegram.go`, `cmd/theora/telegram_notices.go`, `cmd/theora/telegram_brief.go`, `cmd/theora/telegram_poll.go`, `cmd/theora/telegram_contract_test.go`, `cmd/theora/contracts_test.go`, `core/store/line_steps.go`, `core/store/assistant_asks.go`, `core/store/assistant.go`, `core/store/contract_run_events_test.go`, `core/store/contract_telegram_chat_test.go`, `docs/core/design/19-notify.md`, `docs/core/design/05-storage.md`, `docs/core/TESTS.md`.
   - touches: `cmd/theora/telegram.go`, `cmd/theora/telegram_notices.go`, `cmd/theora/telegram_brief.go`, `cmd/theora/telegram_poll.go`, `core/store/line_steps.go`, `core/store/assistant_asks.go`, `core/store/assistant.go`, `docs/core/design/19-notify.md`, `docs/core/design/05-storage.md`, `docs/core/TESTS.md`.
   - deps: 없음.
   - 리뷰 전 필수 검사: `go test ./cmd/theora -run '^TestTelegramNotices$' -count=1`, `go test ./core/store -run '^TestRunEvents$' -count=1`, `go test ./core/store -run '^TestTelegramChatLookup$' -count=1`. 전체 검사는 gate가 한다.
   - DESIGN·TESTS.md 수정:
     - DESIGN §19.4 송신 문단에 현재 규칙과 이유를 적는다. 규칙: 알림 검사·전송은 설정 잠금 밖에서 그 순간의 토큰·chat과 세션으로 한다. 사건 키 전송과 기록, 답장 처리는 한 전송 잠금으로 순서를 지킨다. 세션이 바뀌면 진행 중 전송을 취소하고 남은 후보를 보내지 않는다. 알림·수신의 늦은 실패는 토큰 거부 표시를 덮지 않는다. 이유: 설정 응답과 화면이 알림 검사를 기다리지 않게 하기 위해서다.
     - DESIGN §5 `line_step` 정의에 "merge run의 note로 기록하고, 조회는 merge run에서 색인으로 읽는다"를 더한다.
     - TESTS.md의 `TelegramNotices`·`RunEvents`·`TelegramChatLookup` 문장에 같은 계약을 더한다.

   brief — 왜: 콘솔 설정 응답과 대화 화면이 알림 후보 검사·전송 시간(관측 2.3~3.8초)만큼 기다리고, 후보 검사는 note 조회 셋에서 events 전체를 훑는다. 무엇을: 설정 응답은 검사를 기다리지 않고, 전송·기록·답장 순서와 사건 키 규칙은 유지하며, note 조회는 읽을 run에서 색인으로 읽어 같은 결과를 낸다. 어떻게: `poll`이 쓰는 "잠금 안 복사 → 잠금 밖 네트워크 → 잠금 안 세션 확인" 순서를 `notify`에 쓰고, 전송과 답장 사이는 새 `sendMu`로 묶는다. SQL은 run 집합을 앞에 둔 `CROSS JOIN`으로 바꾼다.
