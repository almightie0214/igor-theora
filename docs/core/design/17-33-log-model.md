### 17.33 Task 로그: 모델은 run 머리에, 토큰은 동작 줄에, 색으로 읽는다

**사용자 요청 (2026-10-09 밤, 콘솔 Task 로그 run 1477 화면).** (1) `모델` 줄이 왜 자꾸 보이나. 모델은 run 머리(틀고정 줄)에 쓰고, 토큰은 각 동작 줄에 박는다. (2) 더 알록달록하게. `edit_file`의 `−a`는 빨강, `+b`는 초록.

**지금 (`7c2ce87b`).** agent loop는 모델 응답 → tool 실행 → 다음 모델 요청을 되풀이한다(§7). 그래서 §17.29-1의 모델 줄(`model_request`·`model_response` 한 쌍)이 tool 줄 사이마다 끼어 (응답 하나가 호출 하나인 흔한 경우 1:1로 번갈아 줄 수가 두 배가 되고. 응답 하나가 여러 호출을 내면 그 호출 줄들 앞에 한 번), 모델 줄마다 같은 `gpt-6.1-sol`이 반복된다. 모델 줄 본문(Model·Effort·CacheKey, `대화 N개`, `[tool_result call_…]` 참조)은 대부분 바로 앞 tool 줄의 되풀이다. tool 칩은 종류와 상관없이 회색 `kind-tool`이고 오류만 빨강이다. edit 요약 `경로 · −a +b줄`은 한 색 문자열이고, 펼친 edit 본문도 `--- old`·`+++ new` 한 색 텍스트다.

#### 17.33-1 run 머리의 모델

- `consoleEvent`는 `model_request`에 `model`(요청의 `Model`)과 `effort`(요청의 `Effort`, 비면 싣지 않는다)를 싣는다. `model_response`의 `model`(provider/model@account)은 지금 그대로다.
- `console.js`는 run 구역마다 마지막 응답의 `model`(첫 응답 전에는 마지막 요청의 `model`)과 마지막 요청의 `effort`를 기억하고, `.run-heading`을 `run.header` 텍스트와 그 뒤 `.run-model` span(` · codex/gpt-6.1-sol@codex · high`, accent 색)으로 그린다. 증분 받기마다 `run.header`를 다시 써도 기억한 모델은 남는다.
- 같은 run에서 응답의 `model`이 앞 응답의 것과 다르면(§17.15 전환) 그 자리에 단독 줄 하나를 둔다: 칩 `모델 전환`(`kind-model`), 내용 `이전 → 새`. 머리는 새 모델로 바뀐다.

#### 17.33-2 토큰은 동작 줄에

- 모델 요청·응답은 더 이상 짝 줄(`응답 대기…`가 달린 `모델` 줄)을 만들지 않는다.
- `consoleEvent`는 `model_response`에 `usage`(`81k (캐시 99%) · 출력 796`. 입력이 10,000 이상이면 천 단위 반올림 정수에 `k`, 아니면 쉼표. 출력은 쉼표. 캐시 비율은 §17.29-1 그대로), `usage_title`(`입력 81,166 · 캐시 80,412 · 출력 796`), `calls`(function_call item 수), `message`(message text 첫 줄, rune 경계 160자, 없으면 빈 값)를 싣고, `text`는 `message`다.
- **화면.** `model_request`는 줄을 만들지 않고 구역에 seq와 `at`을 기억하며, run이 열려 있으면 구역 끝에 `.event-waiting` 한 줄(`모델 응답 대기…`, 펼침 없음)을 둔다. `model_response`가 오면 대기 줄을 지우고 사용량 `usage · N초`(N은 기억한 요청 `at`과의 차)를 만든다. 사용량은 응답 하나에 한 번만 보인다.
  - `message`가 있거나 `calls`가 0이면 모델 줄 하나를 그린다: 칩 `모델`, 내용 `message`(비면 `(빈 응답)`), 끝에 사용량. 이 줄의 seq는 [요청, 응답]이다. message와 호출이 함께 있는 응답은 모델 줄이 사용량을 갖고 뒤따르는 호출 줄에는 사용량이 없다.
  - 아니면 보류 하나를 구역에 둔다: 그 응답의 요청 seq·응답 seq·`at`·`calls`·만든 사용량 문자열의 사본이다 (이후 `model_request`가 기억한 요청을 바꿔도 보류의 요청 seq는 바뀌지 않는다). 보류는 그 뒤 처음 오는 `tool_call` 줄에 사용량을 붙이고 사라진다 (같은 응답의 둘째 이후 호출 줄에는 붙이지 않는다). 그 줄의 seq 목록 끝에 응답 seq를 더한다. 요청 seq는 어느 tool 줄에도 넣지 않는다 (원문 토글로 본다).
  - 보류가 남은 채 다음 `model_response`가 오면 새 응답을 처리하기 전에 보류를 위 모델 줄로 그린다 (내용 `(호출 N개)`, seq는 보류의 [요청, 응답]). 예: `요청 A → 응답 A(호출, 실행 없음) → 요청 B → 응답 B`면 A의 줄은 [요청 A, 응답 A]다.
  - **마무리.** `loadLog`는 받은 run마다 그 run의 event를 모두 처리한 **뒤에** `run.open`이 거짓이면 남은 보류를 같은 모델 줄로 그리고 대기 줄을 지운다 (event가 없는 증분 받기도 같다). 처음 받을 때 이미 닫힌 run도 event 반복 중에는 보류를 그리지 않고 반복 뒤에 마무리하므로 호출 줄 앞에 모델 줄이 생기지 않는다.
  - 증분 받기에서 요청과 응답, 응답과 호출이 다른 받기에 와도 같다 (기억·보류는 구역에 둔다).
- **사용량 칸.** 내용 칸(`.event-content`)을 `display:flex; flex-wrap:wrap; gap`으로 하고 끝에 `.event-usage`(muted, 11px, `white-space:nowrap`, `margin-left:auto`, `title`=`usage_title`)를 둔다. 좁으면 다음 줄 오른쪽으로 내려간다.
- **펼친 본문의 구분 줄**은 붙는 seq의 kind로 정한다: `tool_result` → `── 결과 ──`, `model_response` → `── 모델 응답 ──`.

#### 17.33-3 색

- **칩.** `views.js eventChip`은 tool 종류로 색을 나눈다 (`tone`이 `error`면 지금처럼 빨강이 이긴다): `read_file`·`list_dir`·`search` → `kind-read`(파랑, `--ready`·`--ready-bg`), `edit_file`·`write_file`·`delete_file` → `kind-write`(주황, `--warn`과 새 `--warn-bg`: light `#fef4e2`, dark `rgba(245,165,36,.18)`), `run` → `kind-run`(보라, `--running`·`--running-bg`), `submit`·`ask_user` → `kind-submit`(초록, `--done`·`--done-bg`), 그 밖 tool → 지금 `kind-tool`. 합친 줄에서 결과의 `tone`이 `error`면 `kind-error`로 바뀌는 것(§17.29-1)은 그대로다. 모델·note·start 칩은 지금대로.
- **edit·write 요약.** `consoleEvent`는 `edit_file` 호출에 `path`·`removed`·`added`(old·new 줄 수), `write_file` 호출에 `path`·`added`(content 줄 수)를 싣는다 (`text`는 지금 요약 그대로). 화면은 이 값이 있으면 내용을 `경로 · <span class="diff-del">−a</span> <span class="diff-add">+b</span>줄`(write는 `경로 · <span class="diff-add">+N</span>줄`)로 그린다. `.diff-del`은 `--blocked`, `.diff-add`는 `--done` 글자색에 굵게.
- **결과 칸.** `tone` `ok`는 `--done`, `error`는 `--blocked` 글자색. `실행 중…`·`—`는 지금처럼 muted.
- **펼친 edit 본문.** `?event=`는 `edit_file` 호출에 `diff:{"path","old","new"}`(전문)를 더 싣는다 (`text`는 지금 그대로). 화면은 그 seq 부분을 텍스트 대신 경로 한 줄, old 각 줄을 `- ` 접두의 `.diff-del-line`(`--blocked` 글자, `--blocked-bg` 배경), new 각 줄을 `+ ` 접두의 `.diff-add-line`(`--done` 글자, `--done-bg` 배경)로 그린다. 줄 단위 diff 계산은 하지 않는다 (old 전부 빨강, new 전부 초록). 200,000자 자르기는 `text`와 같은 규칙을 old·new 합에 적용한다.

#### 17.33-4 바뀌는 문장, 예산, Task (Goal `p2-log-model`)

- §17.29-1의 "모델 줄" 항목과 "화면" 항목의 `model_request` 줄 짝짓기 문장, §17.29-2 "화면"의 "모델 줄도 요청·응답 둘을 같은 방식으로 잇는다"는 이 절이 대신한다 (§17.29에 그 표시 한 줄을 둔다). briefer log tool 출력과 `engine.BriefEventSummary`는 바꾸지 않는다.
- 예산: §3.1 상한(`cmd/theora` 생산 줄 수)을 넘으면 쪼개지 않고 같은 PR에서 측정값으로 상한을 올린다.
- Node 기반 브라우저 테스트는 쓰지 않는다 (2026-10-08 사용자 결정). httptest 응답과 제공되는 정적 자원 내용으로 단언한다.

1. **`log-model`** (17.33-1~3). 완료 조건: `TestConsoleLogModelFields`(`consoleEvent`가 `model_request`에 `model`·`effort`, `model_response`에 `usage` `81k (캐시 99%) · 출력 796`(입력 81,166)과 입력 9,876이면 `9,876`, `usage_title`, `calls`, `message` 첫 줄과 message가 없을 때 빈 `text`, `edit_file` 호출에 `path`·`removed`·`added`, `write_file` 호출에 `path`·`added`를 싣는다), `TestConsoleLogEventDetail`(기존 단언에 더해 `edit_file`의 `diff` old·new 전문), `TestConsoleLogRowsJoin`(새 규칙으로 고친다: `console.js`가 `model_request`로 줄을 만들지 않고 `.event-waiting`을 두는 분기, `message`가 없고 `calls`>0인 응답의 사용량·응답 seq를 다음 첫 `tool_call` 줄에만 붙이는 분기, `message`가 있거나 `calls` 0이면 모델 줄(message와 호출이 함께면 모델 줄이 사용량을 갖는 분기), 보류가 요청 seq 사본을 가지며 다음 응답 처리 전에 [보류 요청, 보류 응답] 모델 줄로 그려지는 분기, `loadLog`의 event 반복 **뒤에** 닫힌 run의 보류·대기 줄을 마무리하는 분기, `모델 전환` 줄, `.run-model`이 `run.header` 재작성 뒤에도 남는 분기, `── 모델 응답 ──` 구분, `.diff-del`·`.diff-add` 요약과 `.diff-del-line`·`.diff-add-line` 본문 그리기; `views.js`의 `kind-read`·`kind-write`·`kind-run`·`kind-submit`과 `error` 우선; `console.css`에 그 class들과 `--warn-bg`(light·dark), `.event-usage`, `.event-waiting`, 결과 칸 tone 색). 기존 `TestConsoleLogToolSummaries`의 `model_response` 단언은 새 필드에 맞춰 고친 뒤 통과하고 briefer 테스트는 고치지 않고 통과. 변경 허용 경로: `cmd/theora/console/**`, `cmd/theora/console*.go`, `cmd/theora/console*_test.go`, `core/policy/**`(§3.1 상한만), `docs/core/DESIGN.md`(§17.33, §3.1의 측정한 상한 변경만).
- 운영 확인(Goal 뒤 운영 세션): UI 재시작 뒤 진행 중 Task와 끝난 Task의 로그에서 tool 줄 사이의 `모델` 줄이 17.33-2가 정한 경우(message가 있거나 호출 없는 응답, 실행되지 않은 호출의 보류 `(호출 N개)`)와 `모델 전환` 줄에만 남고, run 머리에 모델·effort가 보이며, 응답마다 토큰·시간이 한 번(그 응답의 모델 줄, 아니면 처음 실행된 동작 줄, 아니면 보류 모델 줄) 붙고, 칩이 종류별 색이며, edit 줄의 `−a`·`+b`가 빨강·초록이고 펼친 edit 본문이 빨강·초록 줄인지 light·dark 둘 다 본다. 근거는 `.theora/evidence/`에 남긴다.

