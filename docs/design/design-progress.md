# 설계자가 답하는 동안 걸린 시간과 도구 호출을 접힌 줄로 보여준다 (design-progress)

이 파일이 이 Goal의 설계 정본이다.

## 0. 결과

**사용자 요청 (2026-10-13).** 설계 화면에서 `설계자가 답하는 중입니다`가 꽤 길게 이어진다. "여기 소모시간이 나왔으면 좋겠고, 클로드나 지피티처럼 '무엇을 하는 중입니다...' 하고 접은 상태로 나왔으면 좋겠어. 접힌걸 열면 이제 응답이 한번에 나오는게 아니라 일부 응답이 먼저 보이게끔."

**결정 (사용자, 2026-10-13).** 펼쳤을 때는 설계자 run의 도구 호출 행만 보인다. 답 텍스트를 쓰는 대로 흘려 보내는 것(provider 스트리밍 저장)은 이 Goal에 넣지 않는다.

**결과.**
- 답을 기다리는 턴의 답 자리에 접힌 한 줄이 나온다. 형식은 `▸ <지금 하는 일> · <경과 시간>`이고, 경과 시간은 메시지를 보낸 시각부터 1초마다 오른다 (예: `▸ 파일을 읽는 중 · core/engine/designer.go · 1분 23초`).
- 줄을 펼치면 그 턴을 처리하는 설계자 run의 행이 Task 로그와 같은 모양으로 보인다. 도구 호출과 결과가 한 행이고 모델 요청·응답 행도 나오며, 행을 누르면 원문이 펼쳐진다. run이 진행되는 동안 새 행이 2초 안에 붙는다.
- 답이 끝나면 접힌 줄은 `▸ <n분 m초> 동안 작업` 요약이 되어 답 위에 남는다. 펼치면 같은 행이 보인다. 이미 답한 지난 턴도 `run_id`가 있으면 같은 줄이 나온다.
- 펼침 상태, 이미 받은 행, 펼친 행의 원문은 화면이 다시 그려져도(SSE 갱신, 보내기, 초안 탭 전환) 유지된다.

**확인 방법.**
1. 테스트: `TestDesignTurnRunLinkedAtStart`, `TestConsoleDesignProgressLog`, `TestConsoleDesignProgressScreen`(5절). 기존 `TestEngineStartsDesignRun`, `TestDesignRunReplyAnswers`, `TestDesignRunFailureWritesError`, `TestConsoleDesignAPI`, `TestConsoleDesignScreen`, `TestConsoleDesignWiring`이 통과한다.
2. 착륙 뒤 브라우저 확인: 설계 대화에 메시지를 보내고 접힌 줄의 시간이 오르는지, 설계자가 파일을 읽을 때 줄의 문구가 바뀌는지 본다. 펼쳐서 행이 붙는지, 행 원문이 펼쳐지는지, 답이 끝난 뒤 요약 줄로 바뀌는지, 펼친 채로 SSE 갱신이 와도 닫히지 않는지도 확인한다.

## 1. 부족한 것

1-1. **답을 기다리는 턴이 run을 모른다.** `design_turns.run_id`는 `AnswerDesignTurn`·`FailDesignTurn`만 쓴다 (`core/store/design_chats.go:158,166`). run은 `startDesigner`가 만들지만 id를 메모리 `maestroJob`에만 둔다 (`core/engine/designer.go:52-58`). 그래서 화면은 진행 중인 run의 로그를 찾을 수 없다.

1-2. **화면이 고정 문장만 그린다.** `thread()`는 답이 없는 턴에 점 세 개와 `설계자가 답하는 중입니다`를 그린다 (`cmd/theora/console/design.js:28`). 시간도, 하는 일도 없다.

1-3. **로그 행 그리기가 Task 화면에 묶여 있다.** `drawLogRun`이 커서를 전역 `state.after`에 직접 쓴다 (`cmd/theora/console/console.js:825`). 다른 화면에서 부르면 Task 로그의 커서가 섞인다.

1-4. **설계 화면은 갱신마다 전부 다시 그린다.** `draw`가 `root.innerHTML`을 통째로 바꾼다 (`design.js:72`). 펼친 패널과 받은 행을 따로 들고 있지 않으면 갱신마다 닫히고 처음부터 다시 받는다.

1-5. **갱신 주기가 run 진행과 맞지 않는다.** 콘솔 SSE `changed`는 엔진 tick의 wake 바이트에 따라 온다 (`cmd/theora/child_signals.go:32`, `console_events.go:113-115`). event를 쓸 때마다 오는 것이 아니다.

**재사용할 기존 동작.**
- run 이벤트는 Task 로그와 같은 `events` 표에 쌓인다 (`core/engine/stages.go:98-107`, designer spec은 `agentSpec`을 쓴다, `designer.go:81`).
- `GET /api/log/<goal>/<task>?run=<id>&after=<seq>`가 run 하나의 이벤트를 커서 뒤부터 준다 (`cmd/theora/console_log.go:40-65`, `core/store/task_log.go:19-38`). 설계자 run은 `theora-designer/designer`에 속한다 (`core/store/design_chats.go:11-12`). 행 원문은 `?event=<seq>`(`console_log_detail.go:16-53`).
- 행 모양·짝짓기·원문 펼치기는 `drawLogRun`·`appendLogEvent`·`drawLogRow`·`toggleEventDetail`(`console.js:821-953`)과 전역 `.event*` CSS가 이미 한다.
- tool_call 행의 `label`은 도구 이름이고 `text`는 경로 등 요약이다 (`console_log_summary.go:268-270`). 설계자 도구는 `read_file`·`list_dir`·`search`·`save_draft`·`reply`다 (`core/agent/schema.go:23-24`, `core/agent/designer.go:18-23`).

## 2. 턴과 run 잇기

1. **store.** `SetDesignTurnRun(ctx, turnID, runID int64) error`: `UPDATE design_turns SET run_id=? WHERE id=? AND answer IS NULL AND error=''`. [design-chat-controls §3](design-chat-controls.md#3-해당-턴의-생성만-정지한다)의 확장으로 조건에 맞는 행이 없으면 `ErrDesignTurnNotPending`, DB 실패면 그 오류를 반환해 연결 거부와 쓰기 실패를 구별한다. error 반환형과 pending 연결은 유지한다.
2. **engine.** `startDesigner`는 `StartRun` 바로 뒤에 `SetDesignTurnRun(turn.ID, a.runID)`를 부른다. 실패하면 지금 `StartRun` 실패와 같이 오류를 돌려준다.
3. 같은 턴을 provider 실패나 중단 뒤 새 run이 다시 맡으면 `run_id`가 새 run으로 바뀐다. 답·오류를 쓸 때의 `run_id`는 지금처럼 그 run이다.
4. `Pending`은 `answer IS NULL AND error=''`로 계산하므로(`design_chats.go:223`) `run_id`가 있어도 답하는 중 판정은 바뀌지 않는다. 턴 토큰 JOIN(`:284`)은 진행 중 run의 값을 보일 수 있지만, 화면은 토큰 줄을 답이 있을 때만 그린다 (`design.js:28`).

## 3. 로그 그리기를 나눠 쓴다

1. `drawLogRun(section, run, key)`는 전역 `state.after`를 쓰지 않고, 그린 이벤트(중첩 gate run 포함)의 가장 큰 seq를 돌려준다. `loadLog`는 `state.after=Math.max(state.after, drawLogRun(...))`로 커서를 올린다. Task 로그 동작은 그대로다.
2. `console.js`는 `D.create(get,post,navigate,fail,reload,drawLogRun)`로 넘긴다. 새 파일로 옮기지 않는다.

## 4. 설계 화면

1. **답 자리.** `run_id`가 있는 턴은 답(또는 오류) 위에 `div.design-progress`를 둔다. 머리 줄은 `button.design-progress-head`(`aria-expanded`, `▸`/`▾`)이고, 그 아래 `div.design-progress-log`(접혀 있으면 `hidden`) 안에 run 하나의 `section`이 있다.
   - 답하는 중이고 `run_id`가 0인 턴: 엔진이 꺼져 있으면 지금 문장 그대로, 아니면 `<점 세 개> 설계자 차례를 기다리는 중 · <경과>`.
   - 답하는 중이고 `run_id`가 있는 턴: 머리 줄은 `<점 세 개> <지금 하는 일> · <경과>`다.
   - 끝난 턴: 머리 줄은 `<n분 m초> 동안 작업`이고 회색이다. 시간은 `answered_at − created_at`이다. 오류로 끝난 턴은 `answered_at`이 없으므로 `작업 기록`이다.
2. **경과 시간.** `created_at`부터 지금까지이고 형식은 `n초`, `n분 m초`, `n시간 m분`이다. 답하는 중인 턴이 화면에 있을 때만 1초 interval로 그 글자만 바꾼다.
3. **지금 하는 일.** 받은 행 중 마지막으로 정한다.
   - 결과가 아직 없는 `tool_call`: `read_file` → `파일을 읽는 중 · <text>`, `list_dir` → `폴더를 보는 중 · <text>`, `search` → `검색하는 중 · <text>`, `save_draft` → `초안을 저장하는 중`, `reply` → `답을 정리하는 중`, 그 밖 → `<label> 실행 중`.
   - 마지막이 `model_request`이거나 결과가 붙은 호출 뒤: `모델 응답을 기다리는 중`.
   - 행이 아직 없음: `시작하는 중`.
   - `<text>`는 60자에서 자른다.
4. **행 받기.** 펼침과 관계없이 답하는 중인 턴은 2초마다 `GET /api/log/theora-designer/designer?run=<run_id>&after=<cursor>`를 부른다. 응답 run 항목을 그 턴의 `section`에 `drawLogRun`으로 그리고 돌려받은 seq로 커서를 올린다. 지금 하는 일을 정하는 데 행이 필요하기 때문이다. 요청이 진행 중이면 다음 요청을 건너뛴다. 대화를 떠나거나(`valid()` 거짓) 답하는 중인 턴이 없어지면 멈춘다. 마지막으로 한 번 더 받아 끝난 run의 행을 채운다.
   - 끝난 턴은 처음 펼칠 때 한 번 `after=0`으로 받는다.
   - 요청 오류는 패널 안 한 줄 `로그를 불러오지 못했습니다: <오류>`이고 다음 주기에 다시 한다.
5. **보존.** `create`의 closure에 `Map<turnID, {node, runID, after, open, busy}>`를 둔다. `draw`는 HTML에 `div[data-progress="<turn id>"]` 자리만 넣고, `innerHTML` 뒤에 같은 턴의 보관 `node`로 그 자리를 바꾼다. `run_id`가 바뀐 턴은 보관 항목을 새로 만든다 (2절 3, 이전 run의 행은 버린다). 다른 대화로 옮기면 Map을 비운다.
6. **스크롤.** 외부 `#design-thread` 보정의 정본은 [design-chat-controls §5.1](design-chat-controls.md#51-스크롤)이다. 펼침/접힘·새 행·진행 문구·오류 높이 변경도 입력·첨부·이미지·패널과 같은 경계를 쓴다. 하단 40px 규칙이면 새 하단, 위를 읽으면 메시지 키와 상대 위치를 보존하며 전송 성공도 추적을 강제로 켜지 않는다. 별도의 외부 scrollTop 쓰기는 하지 않는다. §4.5의 node·커서·열림 상태를 유지하고 재삽입 때 내부 로그와 펼친 원문의 scrollTop도 보존한다. 내부 로그 자체의 스크롤 규칙은 바꾸지 않는다.
7. **CSS** (`console.css`): `.design-progress-head`는 테두리·배경 없는 회색 글자 버튼이다. `.design-progress-log`는 왼쪽 2px 선(`var(--line)`)과 들여쓰기, 최대 높이 360px에 `overflow:auto`. 행 자체는 기존 `.event*` 규칙을 쓴다. `prefers-reduced-motion`에서는 점 애니메이션 규칙을 지금처럼 끈다.

## 5. Task (Goal `design-progress`)

설계는 이 파일이 정본이다. Task 하나라 `goal-review` Task를 덧붙이지 않는다. 테스트는 실제 provider와 운영 `.theora/`를 쓰지 않는다.

1. **`design-progress` — 답하는 동안 경과 시간과 도구 호출을 접힌 줄로 보인다** (약 230줄, 그중 테스트 약 90줄) — 2–4절. 부족한 것: 1-1, 1-2, 1-3, 1-4, 1-5.
   - 코드: `core/store/design_chats.go`(`SetDesignTurnRun`), `core/engine/designer.go`(시작 때 연결), `cmd/theora/console/console.js`(`drawLogRun` 반환값, `D.create` 인자), `cmd/theora/console/design.js`(접힌 줄·경과·지금 하는 일·폴링·보존), `cmd/theora/console/console.css`.
   - 완료 조건 테스트:
     - `TestDesignTurnRunLinkedAtStart` (`core/engine/designer_test.go`): 답하는 중인 턴 하나 → tick 뒤 그 턴의 `RunID`가 열린 design run id다. 가짜 provider가 `reply`하면 `RunID`가 같은 id로 남는다. run이 `interrupted`로 끝나면 다음 tick의 새 run id로 바뀐다.
     - store 테스트 (`core/store/design_chats_test.go`): `SetDesignTurnRun`은 답이나 오류가 있는 턴을 바꾸지 않는다. 연결된 턴도 `Pending`이 true다.
     - `TestConsoleDesignProgressLog` (`cmd/theora/console_design_test.go`): 설계자 run에 tool_call·tool_result·model_request 이벤트를 쓰고 `GET /api/log/theora-designer/designer?run=<id>&after=0`를 부른다 → 200, run 하나, 이벤트 3개, tool 행 `label`이 `read_file`. `after=<마지막 seq>` → 이벤트 0개. 다른 Task의 run id → 400 `run not found for selected task and attempt` (`console_log.go:54`). `GET /api/design/<id>`의 답하는 중 턴에 `run_id`가 있다.
     - `TestConsoleDesignProgressScreen`: `design.js`에 `design-progress`, `design-progress-head`, `aria-expanded`, `설계자 차례를 기다리는 중`, `모델 응답을 기다리는 중`, `파일을 읽는 중`, `동안 작업`, `/api/log/theora-designer/designer?run=`가 있다. `console.js`의 `D.create` 호출이 `drawLogRun`을 넘기고, `drawLogRun` 안에 `state.after=` 대입이 없다. `console.css`에 `.design-progress-log` 규칙이 있다.
     - 기존 `TestEngineStartsDesignRun`, `TestDesignRunReplyAnswers`, `TestDesignRunFailureWritesError`, `TestDesignRunsClosedAtStart`, `TestConsoleDesignAPI`, `TestConsoleDesignScreen`, `TestConsoleDesignWiring`과 Task 로그 테스트가 통과한다. `typing` 문장 단언은 바뀐 문구에 맞춘다.
   - 변경 허용 경로: `core/store/design_chats.go`, `core/store/design_chats_test.go`, `core/engine/designer.go`, `core/engine/designer_test.go`, `cmd/theora/console/console.js`, `cmd/theora/console/design.js`, `cmd/theora/console/console.css`, `cmd/theora/console_design_test.go`.
   - touches: `core/store/design_chats.go`, `core/engine/designer.go`, `cmd/theora/console/console.js`, `cmd/theora/console/design.js`, `cmd/theora/console/console.css`.
   - deps: 없음.
   - brief:
     - 왜: 설계자 답이 몇 분씩 걸리는데 화면은 고정 문장뿐이라 얼마나 걸렸는지, 무엇을 하는지 알 수 없다.
     - 무엇을: 답 자리에 경과 시간과 지금 하는 일을 접힌 한 줄로 보인다. 펼치면 그 run의 도구 호출 행이 Task 로그 모양으로 붙는다.
     - 어떻게: run 시작 때 턴에 `run_id`를 잇는다. 기존 `/api/log` run 커서와 `drawLogRun`을 커서 반환형으로 바꿔 다시 쓴다. 설계 화면은 패널 node를 보관해 다시 그려도 유지한다.

## 6. 착륙 뒤

- 콘솔 재빌드 뒤 0절 확인 방법 2를 브라우저로 한다.

## 7. 하지 않는 것

1. 답 텍스트를 쓰는 대로 보이기(provider 스트리밍, 부분 응답 저장). 필요해지면 따로 설계한다.
2. 같은 턴을 앞서 맡았다가 끊긴 run의 행 표시. 패널은 지금 run만 보인다.
3. 진행 행을 위한 새 API·SSE 이벤트. 기존 `/api/log`와 2초 폴링으로 한다.
4. Task 화면 로그의 동작·모양 변경.
