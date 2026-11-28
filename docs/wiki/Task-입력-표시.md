---
description: 사람이 넣은 답·지시가 접수됐는지와 실행에 전달됐는지를 Task 보드와 로그에 보이는 경로 — 전달 대기 입력 읽기, 전달 트랜잭션의 Inputs 기록, 보드 문구, 로그 묶음, 갱신 규칙
---

# Task 입력 표시

`theora task tell`·Goal 대화의 답처럼 사람이 Task에 넣은 입력은 접수(저장)와 전달(실행이 읽음)이 따로 일어난다. 콘솔은 이 두 상태를 새로 고침 없이 보인다. 상태의 정본은 `task_inputs`이며(`core/store/schema.sql`, [[저장소-Store]]) 전달은 엔진이 하고, 이 기능은 **화면만** 바꾼다. 엔진이 입력을 전달하는 때와 순서, Task 재개 규칙(사용자 stop은 답으로 풀리지 않는다), 답 대기 기한, DB schema, CLI 출력 형식은 그대로다.

## 왜 만들었나

답을 넣었는데도 로그에 변화가 없고 보드가 계속 "답 대기"로 보이던 사례에서 나왔다. 원인은 하나였다: 화면은 `status`·`pause_reason`과 실행·이벤트만 읽었고 `task_inputs`의 전달 여부를 읽지 않았다. 열린 질문은 답이 접수되면 `human_questions`에서 빠지지만 옛 문구는 그것을 보지 않았다.

## 읽는 경로

- **전달 대기 입력.** `delivered_run`이 비어 있는 `task_inputs`다. `Store.PendingTaskInputsByTask`(`core/store/task_input_delivery.go`)가 모든 Task 몫을 한 쿼리로 읽되 본문은 싣지 않고(`TaskInputState`의 `Body` 비어 있음), `consoleTaskRows`(`cmd/theora/console_snapshot.go`)가 한 번 불러 모든 행에 `pending_inputs`(번호·종류·질문 번호·접수 시각, 번호 순)를 싣는다. 보드·목록·SSE 행이 이 행을 같이 쓴다. 대기가 없으면 빈 배열이다.
- **상세만 본문을 더한다.** `consoleTask`(`cmd/theora/console_task.go`)가 `Store.TaskPendingInputs`로 그 Task의 전달 대기 입력을 본문과 함께 읽어 `pending_inputs`를 교체한다. 원천 턴이 있는 Goal 대화 답이면 `TaskInputState.Source`(사람 원문 범위)도 같이 싣는다 → [[사람-답-원문과-해석]]. Task 하나가 아니면 오류다. 본문 전문은 행마다 싣지 않아 snapshot 크기가 입력 본문에 비례하지 않는다.
- `ReleaseTaskInputs(runIDs)`(`core/store/task_input_delivery.go`)는 run id 목록을 받아 그 run들이 전달했던 입력의 `delivered_run`을 비운다. 엔진은 job의 첫 implement가 새 대화(`fresh`·`next`)로 정해졌을 때 `openStage`가 `recordModelStart`로 결정 note를 적은 뒤 앞 대화 run들의 id(`runTurnReleaseIDs`: 요청이 있는 `fresh|next` run까지 역순으로 걷는다)를 넘긴다. 그 입력은 다시 전달 대기로 보인다. 이어가기(`continue`)면 전달된 입력이 되살린 대화 안에 이미 있으므로 반환하지 않는다. 반환은 멱등이라 note를 적은 뒤 죽어도 다음 판정이 같은 반환을 다시 한다 → [[다음-attempt-모델-선택#같은 attempt 안 중단 재개 (run-turn)]].

## 전달을 이벤트에 남긴다

전달된 입력을 알아보는 방법은 요청 본문 글이 아니라 **요청 이벤트에 남긴 `Inputs` 목록**이다. 본문의 `Items`·`Append`는 직전 요청과 달라진 대화 항목이라 압축 뒤에는 과거 입력이 다시 실려 전달 여부를 가릴 수 없고, 실시간 투영에는 본문이 아예 없다.

- `Store.AppendTaskRequest`는 입력 번호를 받으면 같은 트랜잭션에서 `deliverRequestInputs`로 각 입력에 `delivered_run`을 채우고, 그 호출이 전달한 입력만(`TaskRequestInput`: 번호·종류·질문 번호, 번호 순) payload의 최상위 `Inputs`에 더한 뒤 `model_request` 이벤트를 쓴다. 전달 입력이 없으면 `Inputs`를 붙이지 않는다.
- 요청 본문을 다시 읽는 곳은 모르는 최상위 키를 무시하므로 재조립·재시작 복구·압축 동작은 같다.
- 실시간 투영 `Store.ScreenEvents`(`core/store/events.go`)는 `model_request`를 개수로 줄이면서 `Inputs`만 그대로 싣는다.
- 이 기능 이전에 쓰인 요청 이벤트에는 `Inputs`가 없다. 소급 표시나 본문 판독 분기는 두지 않았다.
- `task_inputs`에 이벤트 번호 열을 더하지 않은 이유: schema 변경과 기존 자료 이관이 필요하고, 전달 트랜잭션이 이벤트를 직접 쓰므로 이벤트 쪽에 남기면 충분하기 때문이다.

## 화면에 보이는 모양

- **보드 문구**(`taskHint`·`taskProgress`, `web/src/screens/board/model.ts`). 행 자료만으로 정한다. 선행·파일 대기 참조는 행 목록(또는 `taskIndex`)과 프로젝트 prefix를 받아 같은 Goal이면 `T-n`, 다른 Goal이면 `<Goal 번호> T-n`으로 쓰고 색인에 없으면 원래 id를 쓴다(작업 공간 `TaskList.tsx`도 같은 함수를 부른다 → [[콘솔-옛-동작-복원]]). `pending_inputs`가 있으면 가장 큰 번호 입력의 종류로 접두어를 만든다: `human_answer`면 "답 접수 · 전달 대기", `tell`이면 "지시 접수 · 전달 대기", 그 밖은 "입력 접수 · 전달 대기". 그 뒤에 기본 진행 문구를 " · "로 잇고 한쪽이 비면 남은 것만 쓴다. `done`은 빈 문구다. "답 대기"는 `paused`+`answer_wait`이면서 `human_questions`가 남아 있을 때만 쓴다. 질문이 모두 답 접수된 뒤에는 그 갈래를 건너뛰고 일시정지·시작 대기, 파일 대기 같은 나머지 갈래(순서 불변)로 간다.
- **전달 전 로그.** Task 로그 맨 아래 "전달 대기" 묶음(`PendingInputs`, `web/src/screens/log/PendingInputs.tsx`; 실행 묶음(`RunSection`) 뒤에 놓는다 `LogTab.tsx`)에 입력마다 한 줄이 있다: 입력 번호·종류(사람 답이면 질문 번호)·접수 시각. 펼치면 본문이 `data-user` `<pre>`로 보인다. 단, Goal 대화에서 접수한 사람 답(원천 턴이 있는 `human_answer`)은 본문 하나가 아니라 `AnswerSourceView`(`web/src/screens/detail/AnswerSource.tsx`)가 `사람 원문` 블록과 `설계자 해석 · 사람 결정 아님` 블록으로 나눠 그린다. 본문(`body`)이 설계자가 쓴 해석이기 때문이다. Task 상세·`task tell`로 직접 쓴 답은 지금처럼 `사람 답` 본문이다. 전달 대기가 없으면 묶음이 없고, 묶음이 실행 묶음 뒤에 그려지므로 새 실행이 생겨도 늘 맨 아래에 남는다. 대기 줄이 사라질 때 포커스가 그 줄에 있으면 로그 상자로 옮긴다. 원문 보기(`raw`)에서는 그리지 않는다(원문 `<pre>`만 보인다).
- **전달 뒤 로그.** `consoleRequestFields`(`cmd/theora/console_log_input.go`)가 `Inputs`가 있는 요청 이벤트를 label "입력", text "입력 59(사람 답) 전달 · 대화 N개"로 만들고 행에 `inputs`를 싣는다. 번호는 모두 적는다. HTTP 로그와 SSE가 모두 `consoleLogEvent`를 거쳐 같은 줄을 만든다. 캐시 갱신 요청(`Refresh`)은 입력 줄이 되지 않는다. 화면의 `project-events.ts`(`web/src/screens/log/`)는 `inputs`가 있는 요청 이벤트만 펼칠 수 있는 줄(`more: true`)로 그리고(펼치면 요청 상세), 없으면 지금처럼 줄을 그리지 않는다. 로그 API 형식은 바꾸지 않았다.
- 번역 키는 `core/lang/<언어>/board.json`·`log.json`에 네 언어로 있다("전달 대기", "입력 %s 전달 · 대화 %d개" 등).
- **Goal 대화의 답 접수 줄.** Goal 대화([[Goal-대화]])에 올라온 Task 질문(`task_question`) 턴은 질문별로 "답 미접수" 또는 "Task 답을 입력 N로 접수했습니다. 실제 구현 반영이나 Task 성공을 뜻하지 않습니다."를 `task_answer_status`로 받는다(`designTurnRow`, `cmd/theora/console_design.go`). 화면은 이 글을 `data-task-answer-status` 요소로 그린다(`TaskQuestionTurn`, `web/src/screens/chat/turns/TurnRow.tsx`). 이 줄은 질문 말풍선(`.chat-bubble`) 안의 `small`이 아니라, 같은 `.chat-answer-column` 안에서 말풍선 바로 다음 형제인 일반 글자 `div`다. 예전에는 말풍선 안에서 "Task 질문" 머리글과 같은 작은 회색 글씨여서, 답을 보낸 사용자가 접수를 알아보지 못하고 답이 안 갔다고 여긴 일이 있었다. 사용자는 상태 줄만 말풍선 밖으로 빼 일반 크기로 올리라고 정했고, 배지·답 원문·전달 여부 표시는 하지 않기로 했다. 문구와 상태 종류는 그대로다. 답이 접수되는 시점(설계자 답글이 결론 날 때)은 [[Goal-설계-대화#Goal 대화의 사람 답은 답글이 결론 날 때 접수한다]]에 있다. 열 배치는 대화 답 열의 기존 규칙을 쓰고, 이 줄에는 말풍선과의 간격(`margin-top:var(--sp-2)`)만 두며 비어 있으면 숨긴다(`web/src/screens/chat/turns/turns.css`의 `.chat-task-answer-status`). 글자 크기·색은 대화 본문 기본값이고 새 토큰은 없다.

## 새로 고침 없이 갱신하는 규칙

- `task_inputs` 변경은 store 변경 hook에서 표 이름 그대로 SSE `tables`까지 오며, Task 상세가 읽는 표 목록 `taskTables`에 `task_inputs`가 들어 있다(`web/src/screens/detail/useTaskDetail.ts`).
- Task 상세 읽기(`useDetailRead`)는 그 표들의 패널 revision(`usePanelRevision`)이 바뀔 때 다시 읽는다. 호출 쪽이 `active`를 끄지 않는 한 개요·로그 탭이 같은 요구를 공유하므로, 다른 탭에서 접수된 입력이 로그로 돌아와도 보인다. 옛 화면에서는 탭을 옮길 때 미룬 갱신을 `task`만 소비하는 결함이 있어 고쳐졌고, 새 앱은 이 구조 때문에 같은 문제가 없다고 코드에서 읽었다.
- 보드 행이 SSE로 바뀌어도 상세의 `pending_inputs`는 상세 응답의 값을 유지한다. `taskDetailFields`(`pending_inputs` 포함)가 상세가 소유하는 필드라 `projectTaskRow`가 보드 행의 메타데이터로 덮지 않는다. 보드 투영은 본문 없는 메타데이터라, 그대로 덮어쓰면 로그를 다시 그릴 때 대기 줄 본문이 사라지고 낡은 번호가 되살아난다.
- 펼침·포커스·스크롤·`after` 이어 받기·새 로그 알림 수는 갱신해도 유지한다(`LogExpansion`, `useFollow`, `web/src/screens/log/`).

## 하지 않은 것

- 요청 본문에서 "# Task input N" 머리줄을 찾는 방법(압축 후 재실림, 실시간 투영에 본문 없음, `cmd/theora`가 `core/agent`를 읽지 못함).
- 로그 API가 입력 줄을 실행 줄 사이에 시각 순으로 끼우는 방법(실행별 `after` 이어 받기와 안 맞음).
- 답을 받으면 `answer_wait`을 다른 사유로 바꾸는 방법(화면 문제를 상태 전이로 고치게 되고 재개 규칙을 건드림).
- CLI `theora status`·`theora log` 출력 변경, Goal 대화·결정 화면·받은편지함 문구 변경. `theora log`는 요청 원문을 찍으므로 `Inputs`가 함께 찍힐 수는 있다.

## 테스트

- 서버·store: `core/store/task_input_delivery_test.go`(전달 대기 읽기·`Inputs` 기록), `core/store/contract_screen_queries_test.go`, `cmd/theora/screen_rows_contract_test.go`, `cmd/theora/console_project_data_contract_test.go`, `cmd/theora/console_log_join_contract_test.go`.
- 브라우저: `web/src/screens/board/model.test.ts`(보드 문구), `web/src/screens/log/LogTab.test.tsx`(전달 대기 묶음·펼침·갱신), `web/src/screens/detail/useTaskDetail.test.tsx`(`task_inputs` 신호 뒤 상세 갱신), `web/src/screens/chat/turns/ChatTranscript.test.tsx`(질문 턴의 답 접수 줄이 말풍선 밖 `data-task-answer-status` 요소임).
- 착륙 뒤 실제 프로젝트에서 일시정지 Task에 `theora task tell`을 보내 보는 운영 관찰은 계획이었고, 이 위키를 쓴 시점에 그 결과는 확인하지 못했다.

관련: 원문·해석 분리 [[사람-답-원문과-해석]], 콘솔 구조 [[콘솔]], 입력이 쌓이는 표 [[저장소-Store]], Task 상태 [[Task-생명주기]], 엔진의 전달 시점 [[Attempt-단계와-병합]].
