# 로그 펼침을 본문 하나로 줄이고 머리줄을 고정한다 (log-expand-one)

_revision 2 (2026-10-21): r1 지적을 원인에서 고침. 본문 선택을 진입점 하나로 모아 seq 배열과 `routeDetail`의 별도 순회를 없앴다. run 모델은 응답 기준 한 규칙으로 정했다(요청 payload에는 provider가 없고, 요청으로는 답한 모델을 알 수 없다). `runModelSQL`은 감싸서 재사용한다. §18.6 해당 절은 통째로 다시 쓴다. 스크롤 규칙은 "본문은 스크롤하지 않고 로그 컨테이너가 스크롤한다"로 바꿨다. `.event`의 좌우 여백은 머리줄과 본문이 각자 갖는다._

## 0. 결과

사용자 요청(2026-10-20, 2026-10-21): 로그 행을 펼치면 호출·`── 모델 응답 ──`·`── 결과 ──`가 상자 여러 개로 쌓이고 상자마다 가로·세로 스크롤과 복사 버튼이 붙어 읽히지 않는다. 원문은 `</>`(원본 보기)로 따로 보므로 펼침은 간결하게, Markdown은 Markdown으로 보이게 한다. 스크롤은 하나이고, 펼친 행의 머리줄은 run 제목줄 바로 아래에 고정된다. run 제목줄에 모델명이 가끔 빠지는 것도 고친다.

- **펼친 행의 본문은 하나다.** 행이 가진 이벤트(호출·결과·모델 응답) 중 하나만 받아 보인다.

  | 행 | 본문 |
  |---|---|
  | 모델 행 | 그 `model_response`. 메시지가 있으면 메시지, 없으면 `호출: <이름>, …` |
  | `read_file` `list_dir` `search` `read_output` `diff` `skill` `run` `delete_file`, 이름 없는 명령(gate 명령) | 결과. 결과가 아직 없으면 호출 |
  | 그 밖의 tool(`edit_file` `write_file` `submit` `ask_user` `escalate` `submit_review` 등) | 호출. 결과의 tone이 `error`면 결과 |
  | 짝 없는 결과, note 등 나머지 행 | 그 이벤트 |

  고르는 일은 브라우저가 한다.
  - 행은 seq 배열 대신 `call`·`result`·`response` 자리를 따로 기억한다.
  - 본문을 그리는 진입점은 `showEventBody(line)` 하나다. 위 표로 seq를 고르고, 그 seq의 본문(재사용 또는 `?event=<seq>`)을 행의 본문 자리 하나에 그린다.
  - 펼칠 때, 주소 문맥이 바뀌어 다시 읽을 때(`routeDetail`), 펼친 채 결과가 붙거나 오류로 바뀔 때 모두 이 함수를 부른다. 고른 seq가 지금 그린 것과 같으면 다시 그리지 않는다.
  - 받은 본문은 지금처럼 seq별로 재사용한다.
- **없어지는 것.**
  - `── 결과 ──`·`── 모델 응답 ──` 구분 줄.
  - 호출 행에 붙던 모델 응답(Tried·Usage·function_call). 사용량은 행 끝에 이미 있다.
  - 모델 행의 요청 본문.
  - 본문 상자의 복사 버튼과 `source-code` 가로 스크롤 모드(`eventWrap`).

  전체 원문과 복사는 `</>`와 로그 복사가 맡는다.
- **서버는 본문에 `format`을 붙인다.**
  - `/api/log/<goal>/<task>?event=<seq>` 응답은 `{seq,kind,text,format}`이고, 있으면 `diff`·`diff_lines`가 더 붙는다. `format`은 `"markdown"` 또는 `"text"`다.
  - `markdown`은 `model_response`와, 이름이 `submit` `ask_user` `escalate` `submit_review`인 `tool_call`이다. 나머지는 `text`다. 읽기 결과는 줄 번호 접두가 붙어 Markdown이 아니므로 `text`다.
  - `model_response` 본문(`consoleResponseDetail`)은 메시지 item들을 빈 줄로 이은 것이다. 메시지가 없으면 `호출: <function_call 이름들>`이다. 머리의 모델명·Tried·Usage 줄은 없앤다.
- **그리는 법.** `markdown`은 `.markdown` 상자에 `V.md(text)`로, `text`는 `<pre>` 하나에 그린다. 수정 diff(`body.diff`)와 Goal 갱신 diff(`body.diff_lines`)는 지금 표시 그대로 `<pre>` 안에 그린다. 잘린 원문 안내(`원문이 N자에서 잘렸습니다`)도 그대로다.
- **스크롤은 하나다.** 펼친 본문은 스크롤을 갖지 않고, 행을 담은 로그 컨테이너가 스크롤한다. Task 상세에서는 `#detail-log`, 설계 대화 진행 로그에서는 `.design-progress-log`이며, 둘 다 지금 스크롤하는 그 상자다.
  - `.event-detail`과 그 안 상자에는 `max-height`·`overflow`가 없다.
  - `<pre>`(Markdown 코드 블록 포함)는 `white-space:pre-wrap; overflow-wrap:anywhere`로 줄을 바꾼다.
  - `.event-detail` 안의 `.md-table`은 `overflow:visible`이고 칸은 줄바꿈한다.
  - 다른 화면의 `.source-box`(설계 지적 등)는 바꾸지 않는다.
- **펼친 행의 머리줄이 고정된다.**
  - `.event`의 머리 네 칸(시각·칩·문장·끝)을 `.event-line` 하나로 감싼다. `.event`는 머리줄 + 본문의 세로 묶음이고 아래 경계선만 가진다.
  - grid·32px 높이·좌우 여백은 `.event-line`이 갖고, `.event-detail`은 같은 좌우 여백을 자기가 갖는다. 그래서 고정된 머리줄의 배경이 행 너비 전체를 덮는다.
  - 펼친 행은 `.event[aria-expanded=true]>.event-line{position:sticky;top:32px;z-index:1;background:var(--bg);border-bottom:1px solid var(--line)}`이다.
  - 머리줄은 그 컨테이너의 run 제목줄(`.run-heading`, `top:0`, 32px) 바로 아래에 붙는다. 그 행의 본문을 지나면 자기 `.event`와 함께 올라가며 풀린다. 이때 제목줄 아래로 지나가도록 `.run-heading`의 `z-index`를 2로 올린다.
  - `role=button`·`tabindex`·`aria-expanded`와 Enter·Space·클릭 동작은 지금처럼 `.event`에 두고, 본문 안 클릭은 접지 않는다.
- **run 제목줄의 모델은 서버가 준다.**
  - 지금은 브라우저가 그 run의 모델 이벤트를 받을 때마다 `section.modelData.model`을 적는다. 그래서 push로 모델 이벤트를 못 받으면 제목줄에 역할만 남는다.
  - 이제 `/api/log`와 화면 push의 run 행은 `{run,header,model,open,events,gates}`이고, 제목줄은 `model`을 쓴다.
  - 값은 store가 run 머리를 읽을 때(`TaskLog`·`LatestTaskLog`·`ScreenRuns`) 정한다. 실행 중 run은 `runModelSQL`(마지막 응답의 `provider/model`)을 그 자리에서 계산하고, 끝난 run은 저장된 `runs.model`이다. 끝날 때 같은 식으로 저장되므로 두 값은 같은 규칙이다.
  - 첫 응답 전에는 비어 있어 제목줄은 역할·회차만 보인다. 요청으로는 답한 모델을 알 수 없고, 요청 payload에는 provider도 없기 때문이다.
  - 강도(effort)는 지금처럼 `model_request` 행의 `effort`로 브라우저가 적는다(아래 관측: 전체 run 머리마다 계산하면 push당 약 100ms). 모델과 함께 보인다.
  - 브라우저의 `data.model` 추적은 지운다. `responseModel`은 run 안 `모델 전환` 행에만 남는다.
- 확인:
  1. `go test ./cmd/theora -run '^(TestConsoleLog|TestConsoleNavigation)$' -count=1` exit 0. 이 검사에는 다음이 들어 있다.
     - `TestConsoleLog`(Go): `?event=`가 `model_response`에는 메시지만(메시지가 없으면 `호출: run`)과 `format:"markdown"`을, `submit` 호출에는 `markdown`을, 읽기 결과에는 `text`를 준다. `/api/log` run 행의 `model`은 응답 없는 실행 중 run이면 빈 값, 응답 뒤면 그 응답의 `provider/model`, 끝난 run이면 저장값이다.
     - `TestConsoleNavigation`의 로그 fixture(`console_project_route_test.mjs` `checkLog`): 수정 행을 펼치면 본문 하나(호출 diff)만 보이고 응답 seq는 요청하지 않는다. 오류 결과가 붙으면 같은 본문 자리가 결과로 바뀌고 `── 결과 ──`는 없다. `read_file` 행은 결과 seq만, 모델 행은 응답 seq만 요청한다. 주소 문맥이 바뀌어 다시 읽어도 펼친 행은 고른 seq 하나만 다시 그린다. `markdown` 본문의 `**x**`는 `<strong>`이 된다. 모델 이벤트 없이도 run 행의 `model`이 제목줄에 보인다. 펼친 행은 `.event>.event-line` 머리줄을 가진다.
  2. `go test ./core/store -run '^TestScreenQueries$' -count=1` exit 0. `ScreenRuns`가 실행 중 run의 `Model`을 마지막 응답으로 계산하고(응답 전 빈 값), 끝난 run은 저장값을 준다.
  3. 전체 검사는 gate가 한다.

### 관측 (2026-10-21, main 98a95ebb)

- 펼침(`console.js`):
  - `drawLogRow`(1923행)가 머리 네 칸을 `.event` grid에 바로 놓는다.
  - `logData.seqs`에는 호출, 붙은 모델 응답, 결과가 들어 있다. 이 배열을 세 곳이 순회한다: `toggleEventDetail` 1943행, `routeDetail` 1135행, 결과 짝 처리 `appendLogEvent` 1889행.
  - `appendEventDetail`(1945행)이 seq마다 `.source-box`와 복사 버튼을 만들고, `paintEventBody`(1977행)가 두 번째 seq부터 `── 모델 응답 ──`·`── 결과 ──`를 끼운다.
  - 호출 행에 모델 응답 seq가 붙는 곳은 1897행(메시지 없이 호출만 한 응답)이다.
- CSS(`console.css`):
  - 351·352행: `.event` grid, 32px, `padding:0 8px`.
  - 382행 `.event-detail`.
  - 384행: `.run-heading` sticky `top:0`, `z-index:1`.
  - 771행: `.design-progress-log`가 `max-height:360px; overflow:auto`로 설계 대화 로그를 스크롤한다.
  - 959~962행: `.source-box`는 `max-height:240px; overflow:auto`이고, `.source-code`는 가로 스크롤이다.
- 서버 본문(`console_log_detail.go`):
  - 48행이 `{seq,kind,text}`(+`diff`·`diff_lines`)를 준다.
  - 305행 `consoleResponseDetail`이 `provider/model@account`, `Tried`, `Usage`, 메시지, `function_call:`을 잇는다.
  - `tool_result` payload는 `{call_id, output}`뿐이라 결과만으로는 읽은 파일 경로를 모른다.
- 모델명:
  - `console.js` 1825행 `paintRunHeading`은 `modelData.model`을 쓰고, 1848행 `appendModelEvent`가 모델 이벤트를 받을 때만 그 값을 채운다.
  - 서버 run 행(`console_log.go` 117~123행)에는 모델이 없다.
  - `runs.model`은 run이 끝날 때 `runModelSQL`(`core/store/runs.go` 144행, `runs.id`를 참조)로 저장된다. 이 식은 `runs.go`·`goal_review.go`·`store.go`가 쓴다. 실행 중 run의 저장값은 비어 있다.
  - 운영 DB의 최근 `model_request` payload에서 `$.Provider`는 null이고, `$.Model`·`$.Effort`만 있다.
- 비용(운영 DB 읽기 전용, run 8,271개 전부):
  - 머리만 읽으면 16ms다.
  - 모델이 빈 run에 응답 모델 subquery를 더하면 20ms다.
  - 마지막 요청의 effort를 더하면 100ms다.
  - `model_request` payload는 평균 15.6KB다.
- `design.js` 565·570행의 설계 대화 진행 로그도 같은 `drawLogRun`을 쓴다. 354행은 `.design-progress-log`와 `.event-detail`의 scrollTop을 보존하는데, 본문 스크롤이 없어지면 `.event-detail` 쪽은 할 일이 없다.
- DESIGN §18.6(`18-console.md` 110~117행)은 run 행 필드를 `{run,header,open,events,gates}`로, 펼침을 "seq별 원문 상자·복사, 짝의 결과·모델 응답은 구분해서 붙인다"로 적는다.

## 1. 부족한 것

1. 펼친 행이 이벤트마다 상자를 쌓는다. 같은 내용(인자·사용량)이 요약 줄과 겹치고, 상자마다 스크롤·복사 버튼이 붙는다. 무엇을 보일지를 세 곳이 각자 정한다.
2. Markdown 본문(모델 메시지, 제출·질문)이 원문 글자로 보인다.
3. 펼친 행을 읽으며 내리면 어떤 행의 본문인지 머리줄이 사라진다.
4. run 제목줄의 모델이 브라우저가 받은 이벤트에 달려 있어 push를 놓치면 빠진다.

## 2. Task

### log-expand — 펼침을 본문 하나로 줄이고 머리줄을 고정한다

읽을 것: 이 설계 §0, DESIGN §18.6 「로그 전달과 표현」, `console.js` 1135행과 1799~1995행, `console.css` 351~387행, `console_log_detail.go`, `core/store/task_log.go`, `core/store/runs.go` 141~148행.

- `core/store/task_log.go`:
  - run 머리 모델 식 하나를 상수로 둔다: `CASE WHEN r.status='running' THEN (SELECT `+runModelSQL+` FROM runs WHERE runs.id=r.id) ELSE r.model END`. `runModelSQL`은 고치지 않고 감싸서 재사용한다.
  - `taskLogQuery`·`latestTaskLogQuery`·`ScreenRuns`가 이 식을 읽는다. `ScreenRuns`는 `runs r` 별칭을 쓴다.
  - `scanTaskLogRow`·`ScreenRuns`는 읽은 값을 `Run.Model`에 담는다.
- `cmd/theora/console_log.go`: `consoleLogRow`가 `"model": run.Model`을 싣는다.
- `cmd/theora/console_log_detail.go`: 48행 응답에 `format`을 붙인다(§0 규칙). `consoleResponseDetail`은 메시지만, 없으면 `호출: …`이다.
- `cmd/theora/console/console.js`:
  - `drawLogRow`는 머리 네 칸을 `.event-line`으로 감싸고, `logData`는 `{key,call,result,response,bodies,pending}`이다. seq 배열은 없다.
  - `showEventBody(line)` 하나가 §0 표로 seq를 고르고 본문 자리 하나에 그린다. `toggleEventDetail`, `routeDetail`(1135행), `appendLogEvent`의 짝 처리는 펼친 행에 이 함수만 부른다. 1897행은 사용량만 붙이고 응답 seq는 기억하지 않는다.
  - `paintEventBody`는 `format`에 따라 `.markdown`+`V.md` 또는 `<pre>` 하나를 그린다. `joined` 라벨, 상자 복사 버튼, `eventWrap`, detail scrollTop 보존(1958행)은 지운다.
  - `paintRunHeading`은 run 행의 `model`과 `modelData.effort`로 그린다. `modelData.model`과 그 갱신은 지우고, `responseModel`은 전환 행에만 쓴다.
- `cmd/theora/console/console.css`:
  - `.event`는 세로 묶음과 아래 경계선만 갖는다.
  - 351·352행의 grid·32px·좌우 여백 규칙은 `.event-line`으로 옮기고, `.event-detail`은 같은 좌우 여백을 갖는다.
  - 펼친 머리줄 sticky 규칙을 넣고 `.run-heading`은 `z-index:2`로 올린다.
  - `.event-detail` 안 `pre`의 줄바꿈과 `.md-table` 비스크롤 규칙을 넣는다.
- `cmd/theora/console/design.js` 354행: 선택자에서 `.event-detail`을 뺀다.
- `docs/core/design/18-console.md` §18.6 「로그 전달과 표현」: 이 설계의 동작으로 절을 다시 쓴다. 다음이 들어간다.
  - run 행 필드 목록(`model` 포함)과 모델 규칙(실행 중은 마지막 응답, 끝나면 저장값, 강도는 요청 행).
  - 행당 본문 하나의 규칙(§0 표를 문장으로).
  - `?event=` 응답 필드(`format` 포함).
  - 본문은 스크롤하지 않고 로그 컨테이너가 스크롤한다는 것, 구분 줄·상자 복사가 없다는 것, 펼친 머리줄이 run 제목줄 아래에 고정된다는 것.

  절 밖의 내용은 바꾸지 않는다.
- 테스트: `cmd/theora/console_log_join_contract_test.go`(`caseConsoleLogEventDetail`에 format·응답 본문·run 행 model), `cmd/theora/console_project_route_test.mjs`(`checkLog`), `core/store/contract_screen_queries_test.go`(`checkScreenRunsHeaders`에 실행 중·끝난 run model). 새 Test 함수·TESTS.md 항목은 만들지 않는다.
- 크기: production 약 120줄 변경(지우는 줄 포함).

## 3. 착륙 뒤 확인 (운영자)

UI를 새 판본으로 재시작한 뒤 다음을 라이트·다크로 캡처해 `.theora/evidence/log-expand-one/`에 둔다. 대상은 실행 중 Task의 로그와 설계 대화 진행 로그다.

- 명령·읽기·수정 행을 하나씩 펼쳤을 때 본문 하나만 보이고 가로 스크롤이 없는지 본다.
- 모델 행의 Markdown(목록·코드 블록)이 그려지는지 본다.
- 긴 본문을 내릴 때 머리줄이 제목줄 아래에 행 너비 전체로 붙어 있다가, 본문이 끝나면 함께 올라가며 풀리는지 본다.
- 탭을 숨겼다 돌아온 뒤에도 제목줄에 모델명이 있는지 본다.
