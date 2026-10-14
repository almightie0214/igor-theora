# 콘솔에서 모델 비교를 만들고 결과 보고서를 본다 (compare-console)

콘솔 사이드바에 `비교` 메뉴가 생긴다. 그 화면에서 arm(모델)을 둘 이상 고르고 끝난 Task를 골라 비교를 등록하면 model-compare의 `compare add`와 같은 Goal이 만들어지고, 비교 목록에서 하나를 누르면 arm별 요약과 쌍별 결과 표(보고서)가 보인다. 판정은 사람이 한다 — 보고서는 사전 등록 룰의 입력값을 나란히 보여 줄 뿐이다.

이 파일이 이 Goal의 설계 정본이다.

## 0. 결과

**요청 (사용자, 2026-10-14).** "콘솔 UI에서도 따로 메뉴 만들어서 어떤 모델과 어떤 모델로, 어떤 태스크를 비교할 수 있게끔 하면 더 좋을것같네. 결과 보고서까지 볼 수 있게 하면 더 좋고." — G-158 model-compare(`theora compare add`, 쌍대 비교 attempt, attempt 표의 `source`·`arm`·`passed`)를 등록한 직후.

**관측 (2026-10-14, 코드 읽기).**
- 콘솔은 `cmd/theora/console/`의 정적 자산 넷(`index.html`·`console.js` 1,241줄·`views.js` 459줄·`design.js`)과 Go 핸들러다. 화면은 `index.html`의 사이드바 `nav` 링크 일곱(프로젝트·Task 보드·완료·설계·사용량·운영·설정)과 `console.js`의 `titles`(`:6`)·`applyRoute`(`:8-26`, 경로 → `screen`)·`view`(`:375-`, screen별 GET과 렌더)·`consolePath`(`:50`)로 정해진다. 서버 쪽 경로 목록은 `consolePage`(`console_api.go:82`)·`uiKnownPath`(`:49`)·`consoleResourcePath`(`:60`)·`consoleWritePath`(`console_write.go:53`)다. 아이콘은 `views.js:64-77`의 인라인 SVG다 (외부 자산 금지, §17.24-1).
- 보고서 화면의 선례는 운영 화면이다: `GET /api/retro/metrics` → `V.retroMetrics(data, since)`(`views.js:438`). 표 생김새 규칙은 §17.24-1(행 46px, 머리 12px 흐린 글자, 그룹 띠, 말줄임).
- 모델 고르기 UI는 설정 Role·모델 탭에 있다: `V.modelMenu`(`views.js:362`, listbox)·`roleCards`(`:390`), 후보는 `GET /api/settings/models`(`console_settings.go:120` `settingsModels` → `consoleModelChoices` `:230`, provider별 `{id, context_tokens, listed}`).
- 끝난 Task 목록은 `GET /api/done?q=&page=`(`console_api.go:268` `consoleDone`, 50개씩, 검색)와 `V.doneTable`이다. Task 행은 `console_snapshot.go:443`의 키(`goal`,`id`,`seq`,`title`,`touches`,`merged_commit`…)를 쓴다.
- 쓰기 동작은 `POST`를 `consoleControl.write`(`console_write.go:93`)가 받아 `action`(`:124`)으로 보낸다. Goal 등록 선례는 `POST /goal/add` → `registerGoalCard`(`:224`)이고 JS 쪽은 `goalDialog()`(`<dialog>`에 textarea)와 `writeAction`(`:1115-`)이다. 쓰기 경로는 Host·Origin·`Sec-Fetch-Site` 검사(§17.3·17.11-5)를 받는다.
- model-compare(G-158)가 주는 것: `tasks.compare` 메타(`source`·`pair`·`base`·`arm`·`role`), Goal `theora-compare-<id>`, Task `p<i>-<arm>`, CLI `theora compare add <plan.json>`(plan 검증·base 선택·`Role` 변환·인터리브·`AddGoal`), `store.AttemptLedger` 행의 `source`·`arm`과 outcome `passed`(attempt-ledger 2-2, model-compare 2-5). 등록 함수는 `cmd/theora/compare.go`에 생기며 이 Goal은 그것을 HTTP에서 다시 쓴다 (plan JSON 하나가 CLI·콘솔 공용 계약).
- attempt 표(`store.AttemptLedger`)는 `(goal, task, attempt)`로 묶는다 (attempt-ledger 2-2, `core/store/attempt_ledger.go:137`). 그런데 같은 attempt 번호 안에 **실행이 둘 이상** 있을 수 있다. 새 prepare run이 열리는 경로는 `task retry`(번호 0 → 다음 시작 1, §17.22 이어받기 판정 포함), 재시작·provider 실패·answer 재개에서 **복원이 실패**한 경우, 마지막 run이 prepare인 재시작이다 (`attempt.go:89`, `restart.go:70`, `provider_entry.go:13`, `answer.go:16`). 보통의 answer 재개(§17.22-9)·provider 실패 재개(§17.16)·충돌 round(§17.32)는 prepare 없이 같은 대화를 잇는다 (`TestAnswerContinuesAttempt`가 answer 뒤 prepare 수가 늘지 않음을 단언; 운영 DB `readme-start/readme-start`: 4762 `needs_input` → 4764 implement `continued_from: 4762`). 운영 DB에서 prepare run이 둘 이상인 attempt가 423개 중 31개다 (예 `p2-console-polish/console-data` a1: prepare 1328 → implement 1329 `needs_input` → maestro 1330(retry note) → prepare 1331 → implement 1332 … merge 1336). 표는 이것을 한 행으로 합치므로 실패 실행의 비용·라운드가 성공 실행에 섞인다. prepare 자체도 실패할 수 있다 (`inherit.go:33`의 Git·파일 오류 → `internal_error`, `attempt.go:391`).
- 사이드바 메뉴를 검사하는 테스트가 있다 (`TestConsoleShellMarkup` → `assertShellNav`, `console_shell_test.go:187`: 메뉴 이름·링크의 존재를 검사한다. 개수 단언은 없다).
- 쓰기 경로의 `Sec-Fetch-Site` 검사는 `consoleControl.write`(`console_write.go:93`)가 `/run/goal`·`/retro/run`·`/settings/*`·`/design/*`에만 하고, `/goal/add`에는 하지 않는다. `action`에는 요청 헤더가 오지 않는다. GET·POST 공통 Host·Origin 검사는 §17.3의 바깥 층이다. 고정 경로는 `uiMethod`(`cmd/theora/ui.go:112`)가 `consoleWritePath`면 POST 전용으로 판정한다.
- G-158의 비교 id 규칙(`[a-z0-9-]{1,24}`)은 `add`·`tasks` 같은 값도 허용한다 — 비교별 경로와 고정 경로를 같은 자리에 두면 충돌한다.

**관측할 결과.**
1. 사이드바에 `비교` 메뉴(저울 아이콘)가 있고 `/compare`로 간다. 화면 위 도구 줄에 `비교 만들기` accent 버튼, 본문에 비교 목록 표: 비교 id, arm(이름 + 모델), 쌍 수, 진행(`done/전체`, running 수), arm별 `passed/n`, 만든 시각. 행을 누르면 `/compare/report/<id>`.
2. `비교 만들기`는 dialog다: id(기본값 `c<월일>-<n>`, 24자 슬러그), arm 둘 이상(이름 + provider/모델 listbox(설정 탭과 같은 후보) + effort + fast 토글; `+ arm`·삭제), Task 선택(완료 Task 검색 목록에서 체크, 선택 수 표시, 50개씩 더 보기), 아래 `등록`. 등록은 `POST /compare/add`에 CLI와 같은 plan JSON을 보내고, 성공하면 `/compare/report/<id>`로 이동한다. 검증 오류(400)는 dialog 안에 그대로 보인다 (CLI와 같은 문구).
3. `/compare/report/<id>`는 보고서다: 머리(비교 id, arm 이름과 모델, 쌍 수, 진행, 만든 시각, `JSON` 링크 = `/api/compare/report/<id>`, Goal `종료`/`시작` 버튼), **arm 요약 표**(arm | attempt n | passed | r1 PASS율 | 라운드 평균 | implement uncached·output 토큰 합 | wall 평균(분) | findings 합), **쌍 표**(쌍 번호 | 원 Task `G-n/T-n 제목`(누르면 Task 상세) | arm마다 `outcome · r<라운드> · <impl 토큰> · <wall>` 칸, 진행 중이면 상태 배지), 아래 사전 등록 룰 안내 한 줄(model-compare 2-6: 20쌍 이상, PASS율 차 15%p 이내, 비용 절반 이하 — 비용은 단가가 없어 토큰 비율로 표시).
4. 보고서는 `GET /api/compare/report/<id>`가 서버에서 계산해 준 값(`store.AttemptLedger` 행을 Goal·쌍·arm으로 묶은 것)을 그린다. 진행 중 비교도 같은 화면이며 SSE 갱신(`/events`)에 따라 다시 그린다.
5. 기존 화면·경로·테스트는 그대로다. 외부 자산은 없다.

**확인 방법.** 4절 완료 조건. 착륙 뒤 UI를 다시 띄워(사용자) 파일럿 비교 하나를 화면에서 만들어 보고서를 본다 (model-compare 3절의 파일럿을 이 화면으로 한다).

## 1. 부족한 것

1-1. `/compare`·`/compare/report/<id>` 화면과 `비교` 메뉴가 없다 (`index.html`, `console.js:6-26·50·375-`). 1-2. 비교 목록·보고서를 주는 GET과 등록 POST가 없다 (`console_api.go`, `console_write.go`). 1-3. arm 모델 고르기·완료 Task 고르기 폼이 없다 (설정 탭의 `modelMenu`와 완료 화면의 목록을 다시 쓸 수 있다). 1-4. 보고서 집계(쌍·arm 묶음)가 없다 — attempt 표는 행 단위다. 1-5. attempt 표가 같은 번호의 재실행을 한 행에 합친다 (`attempt_ledger.go:137`).

## 2. 설계

### 2-1. 경로 (`cmd/theora/console_api.go`, `console_write.go`, `console/console.js`)

| 경로 | 내용 |
| --- | --- |
| `GET /compare`, `GET /compare/report/<id>` | 화면 (`index.html`). `<id>`는 plan id(`theora-compare-` 뒤). **비교별 경로는 모두 `…/report/<id>` 아래**이고 고정 경로(`/compare`, `/compare/add`, `/api/compare`, `/api/compare/candidates`)와 접두사가 겹치지 않으므로 id가 `add`·`tasks`·`report`여도 충돌하지 않는다 (완료 조건에 `add`·`tasks` id 왕복). `consolePage`·`consolePath`·`applyRoute`(`screen = 'compare'`, `titles.compare = '비교'`)에 추가. |
| `GET /api/compare` | `{compares:[{id, goal, title, created_at, arms:[{name, provider, model, effort, service_tier}], pairs, tasks:{total, done, running, blocked, pending}, summary:[{arm, n, passed}]}]}` — Goal id가 `theora-compare-`인 Goal 전부, 만든 시각 내림차순. arm은 Task들의 `compare` 메타에서 모은다. |
| `GET /api/compare/report/<id>` | 2-3의 보고서 JSON. 없는 id는 404. |
| `GET /api/compare/candidates?q=&page=` | 등록 폼의 완료 Task 후보: `consoleDone`과 같은 검색·50개 페이지를 쓰되 **비교 가능한 Task만** — 판정은 `cmd/theora/compare.go`의 원 Task 검증 함수(model-compare 2-4: 등록된 Task, `theora-` Goal·goal-review·비교 Task 제외, 성공 merge run과 base 존재)를 **그대로 호출**해 거른다. 조건을 콘솔에 다시 쓰지 않는다 (CLI가 받는 Task와 화면 후보가 어긋나지 않게). 행 `{goal, goal_seq, id, seq, title, touches: n, merged_at}`. |
| `POST /compare/add` | 본문 = CLI plan JSON(`{id, arms:{<name>:[role…]}, tasks:["g/t"…]}`) → `cmd/theora/compare.go`의 등록 함수(G-158 compare-cli가 만든 것: plan 검증 → base 선택 → `Role` 변환 → 인터리브 → `AddGoal`)를 그대로 호출 → `{goal:"theora-compare-<id>", pairs, tasks}`. spec·검증 오류는 400과 CLI 문구, 이미 있는 id는 409, 모델 catalog 조회 실패는 502. 성공 뒤 `connectWake`. Host·Origin은 §17.3의 공통 층이 하고, `Sec-Fetch-Site`는 `consoleControl.write`(`console_write.go:93`)의 검사 대상 목록에 `/compare/add`를 **더해서** 받는다 (`/goal/add`에는 이 검사가 없다 — 비교 등록은 엔진 작업을 만드는 쓰기라 `/run/goal`과 같은 쪽에 둔다). JSON은 `consoleBody`의 64 KiB·객체 검사 뒤 `decodeConsole`(모르는 필드·후행 JSON 거부)로 plan 구조체에 넣고 등록 함수에 넘긴다. 같은 id가 검증을 지나 `AddGoal`의 PK 충돌로 끝나면 `c.goal`과 같이 SQLite 제약 코드(1555·2067)를 409로 맞춘다. `uiKnownPath`·`consoleWritePath`에 추가. |

CLI 쪽 등록 함수의 시그니처가 콘솔에서 쓰기 어렵게 생겼으면(예: 파일 경로를 받음) `compare.go` 안에서 "plan 구조체 → 검증·등록" 함수로 한 겹 나누고, 원 Task 검증(base 선택 포함)도 Task 하나를 받는 함수로 꺼낸다 (허용 경로에 둔다). CLI는 파일을 읽어 같은 strict 디코드 뒤 그 함수를, 콘솔은 `decodeConsole` 뒤 그 함수를 부른다. plan JSON 계약 자체는 바꾸지 않는다.

### 2-2. 화면 (`cmd/theora/console/index.html`, `console.js`, `views.js`, `console.css`)

- **메뉴.** `index.html` nav에 `<a title="비교" href="/compare">` + `icons.compare`(저울: 가로 막대와 양쪽 접시, 16px 선 아이콘). `TestConsoleShellMarkup`의 `assertShellNav`에 `비교`·`/compare` 검사를 더한다.
- **목록 (`/compare`).** `page-tools`에 `V.actionButton('비교 만들기','compare-new')`(accent 채움). 본문 `V.compareList(data)`: 표 열 `비교`(굵게 id, 둘째 줄 흐린 상대 시각) / `arm`(`<이름> <provider>/<model>` 칩들) / `쌍` / `진행`(`done/전체`, running이면 running 배지) / `결과`(arm마다 `passed/n`) . 행 `data-compare="<id>"` → `navigate('/compare/report/<id>')`. 비었으면 `V.empty('비교가 없습니다')`.
- **만들기 dialog.** `compareDialog()`: `goalDialog`와 같은 `<dialog>`. 칸: `id`(text, 기본 `c<MMDD>-<n>`에서 n은 목록에 없는 첫 수), **arm 목록**(처음 둘: 이름 `a`·`b`; 각 arm = 이름 input(`[a-z0-9]{1,12}`), 모델 선택(`V.modelMenu`를 그대로 쓰되 `data-pick`은 arm 안에서, 후보는 `GET /api/settings/models`를 dialog 첫 열림에 한 번), effort(`low|medium|high`, 기본 `high`), fast 토글(codex만, `service_tier: 'priority'`/`'default'`), 삭제 버튼; `+ arm` 버튼), **Task 선택**(검색 input + `GET /api/compare/candidates` 목록을 체크박스 행 `G-n/T-n 제목 · touches n`으로, 50개 뒤 `더 보기`, 위에 `선택 n개`), `등록`·`취소`. arm은 **모델 하나씩**(fallback 목록은 CLI로만. 5절). `등록`은 `{id, arms:{<name>:[{provider, model, effort, service_tier}]}, tasks:[...]}`를 `POST /compare/add`하고, 400/409 본문의 `error`를 `#compare-error`에, 성공하면 dialog를 닫고 `navigate('/compare/report/<id>')`.
- **보고서 (`/compare/report/<id>`).** `view`에서 `GET /api/compare/report/<id>` → `V.compareReport(data)`. 머리(§17.24-1 상세 패널 머리 꼴을 본문에): 맥락 줄 `비교 · G-<seq>`, 제목 id, 배지 줄(arm 칩들, `쌍 n`, 진행 `done/전체`, `JSON` 링크 `/api/compare/report/<id>`(새 탭), Goal `종료`/`시작` 버튼은 기존 `goal-stop`/`goal-start` 동작 그대로). **arm 요약 표** 열: `arm` / `attempt` / `passed` / `r1 PASS` (`k/n (p%)`) / `라운드 평균` / `impl uncached` / `impl output` / `wall 평균` / `findings`. **쌍 표** 열: `쌍` / `Task`(`V.taskLink` 꼴, `G-n/T-n 제목`) / arm마다 한 열(머리 = arm 이름): 끝났으면 `<outcome 배지> r<rounds> · <uncached>k/<output>k · <wall>m`, 아니면 Task 상태 배지(`running`·`ready`·`pending`·`blocked`), 비교 Task 자체로 가는 링크(`data-task`). 아래 흐린 안내 한 줄: `사전 등록 룰(model-compare 2-6): 20쌍 이상 · r1 PASS율 차 15%p 이내 · 비용 절반 이하. 현재 쌍 <n> · PASS율 차 <x>p · implement 토큰 비율 <arm2/arm1>` (arm이 셋 이상이면 첫 arm 대비 각각).
- **갱신.** `/events`(SSE) 신호가 오면 지금 화면이 `compare`면 다시 GET해 그린다 (다른 화면의 기존 방식과 같다). 다시 그릴 때 스크롤 위치를 유지한다 (§17.25의 로그 스크롤 교훈과 같은 처리: 스크롤 컨테이너는 `#content-wrap`(`overflow:auto`)이므로 재렌더 전후 그 `scrollTop`을 보존).
- **CSS.** 칩·표는 기존 클래스(`badge`, `segments`, 표)를 쓰고 새 규칙은 arm 칩과 dialog 안 Task 목록 높이(최대 40vh 스크롤) 정도다.

<a id="2-3-보고서-집계-cmdtheoraconsole_comparego"></a>

### 2-3. 보고서 집계

순수 Task index·요약·룰은 `cmd/theora/compare_projection.go`, 상세 조회·원 Task 표시는 `cmd/theora/console_compare_report.go`, 목록 전용 조회는 `cmd/theora/console_compare_list.go`에 둔다. 경로 분기·후보 검색·등록은 `cmd/theora/console_compare.go`에 남긴다. 내부 책임 경계는 [focused-reading §3](focused-reading.md#3-비교의-집계와-조회를-나눈다)을 따른다. 아래 외부 JSON·집계 계약은 그대로다.

`GET /api/compare/report/<id>`:

```json
{"id":"luna-1","goal":"theora-compare-luna-1","goal_seq":160,"created_at":"…","stopped":false,
 "arms":[{"name":"sol","provider":"codex","model":"gpt-6.1-sol","effort":"high","service_tier":"default"}, …],
 "tasks":{"total":6,"done":4,"running":2,"blocked":0,"pending":0},
 "summary":[{"arm":"sol","n":3,"passed":3,"r1_passed":2,"pass_rate":1.0,"r1_pass_rate":0.667,"rounds_mean":1.3,"implement_uncached":480000,"implement_output":36000,"wall_mean_min":31.2,"findings":4}, {"arm":"luna","n":0,"passed":0,"r1_passed":0,"pass_rate":null,"r1_pass_rate":null,"rounds_mean":null,"implement_uncached":0,"implement_output":0,"wall_mean_min":null,"findings":0}],
 "pairs":[{"pair":1,"source":"status-view/status","source_seq":{"goal":154,"task":370},"source_title":"…",
           "arms":{"sol":{"task":"p1-sol","status":"done","attempt":1,"execution":1,"finished":true,"outcome":"passed","rounds":1,"questions":0,"implement_uncached":120000,"implement_output":12000,"wall_min":16.1,"findings":0},
                   "luna":{"task":"p1-luna","status":"running","attempt":1,"execution":1,"finished":false}}}, …],
 "pairs_total":3,
 "rule":null}
```

- **attempt 표를 실행 단위로 나눈다 (`core/store/attempt_ledger.go`, attempt-ledger 2-2의 확장).** 한 attempt의 run을 id 순으로 보며 **`prepare` run마다 새 실행(execution)이 시작**한다. 예외 하나: run이 모두 `interrupted`인 실행(재시작으로 끊긴 prepare만 있는 것)은 다음 실행에 합친다 — 끝난 run(`succeeded`·`failed`)이 하나라도 있는 실행은 implement가 없어도 행이다 (prepare가 `internal_error`로 실패하고 retry한 경우 실패 행이 남는다). 행 하나 = 실행 하나이고 `AttemptRow`에 `Execution int`(`json:"execution"`, attempt 안에서 1부터), `Questions int`(`json:"questions"`, 그 실행에서 `failure = needs_input`인 run 수), **`Finished bool`(`json:"finished"`)**이 생긴다. `Finished`는 ledger가 Task 행과 대조해 정한다: 그 행이 현재 attempt(`tasks.attempt`)의 **마지막 실행이고 Task가 `running`·`ready`·`pending`이면 false**, 그 밖의 모든 행(앞 attempt의 실행, 같은 attempt의 앞 실행, Task가 `done`·`blocked`인 마지막 실행)은 true. `outcome`은 지금 규칙 그대로다 (진행 중 실행에도 앞선 실패 run의 사유가 올 수 있다 — `finished`가 그것을 가른다). outcome·rounds·토큰·시간·findings·models는 그 실행의 run으로만 계산한다 (`WallMin` = 그 실행 run들의 MIN(started)→MAX(finished)). `open` 판정은 그 실행이 현재 attempt(`tasks.attempt`)의 **마지막 실행**일 때만 적용한다. 실행이 하나인 attempt(392/423)는 지금과 같은 행이다. `retro attempts` 표에 `exec`·`finished` 열, JSON에 `execution`·`questions`·`finished` 필드. 발행된 `docs/design/attempt-ledger.md` 끝에 "변경 (compare-console)" 절로 적는다.
- 행 출처: `store.AttemptLedger(ctx, goal.CreatedAt, now)`에서 `goal == theora-compare-<id>`인 행. 행 하나 = 실행 하나다.
- **끝난 실행 = `finished == true`인 행.** 콘솔은 판정을 다시 하지 않는다. 뜻: review 거부 뒤 같은 실행의 수정 round가 도는 경우는 진행 중(`finished false`, outcome은 `review_rejected`). `blocked`의 `needs_input`은 끝난 것(`finished true`, outcome `needs_input`). 사람이 답하면(§17.22-9) 보통 **같은 실행이 prepare 없이 이어진다**: 그 행은 `finished false`로 돌아가 모수에서 빠지고, 끝나면 한 행으로 센다 (`questions`에 질문 수가 남는다). 복원이 실패해 새 prepare가 열렸거나 retry한 경우만 **새 실행**이고 앞 실행은 `finished true`로 남는다.
- **요약 표·룰의 모수 = 끝난 실행** 전부, arm별. 실패한 앞 attempt·앞 실행도 한 행씩이다. 공식: `n` = 끝난 실행 수, `passed` = outcome `passed` 수, `r1_passed` = passed이고 `rounds == 1`인 수, `pass_rate = passed / n`, `r1_pass_rate = r1_passed / n`, `rounds_mean` = 끝난 실행의 `rounds` 평균, `implement_uncached`·`implement_output` = 끝난 실행의 합(uncached = implement input − cached), `wall_mean_min` = 끝난 실행의 `wall_min` 평균, `findings` = 합. `n == 0`이면 비율·평균은 JSON `null`이고 UI는 `–`다.
- **쌍 표 = Task마다 현재 attempt의 마지막 실행 행 한 칸.** `finished false`면 Task 상태 배지와 `attempt n`, true면 그 행의 outcome·rounds·토큰·wall이다. 앞 attempt·앞 실행의 실패는 쌍 표에는 보이지 않고 요약의 `n`에만 든다 (칸에 `attempt n · 실행 k`를 적어 재시도·재실행이 있었음을 알린다; 둘 다 1이면 생략. `questions > 0`이면 `❓n`).
- `rule`: **모든 arm의 `n > 0`일 때만** 있고 아니면 `null`(UI는 안내 줄에 `아직 끝난 attempt가 없는 arm이 있습니다`). 각 arm을 첫 arm(arms 순서 = plan의 사전순) 대비로: `pass_gap_points = |r1_pass_rate(arm) − r1_pass_rate(첫 arm)| × 100`(소수 첫째 자리. model-compare 2-6의 지표는 **r1 PASS율**이다), `implement_token_ratio = (uncached + output 합)(arm) / (첫 arm)`(첫 arm 합이 0이면 `null`). `pairs` = 쌍 수(등록 때 정해진 값, 진행과 무관).
- 사례별 기대값(완료 조건 테스트): (a) 등록 직후 — `tasks.total 6, pending 6`, 모든 arm `n 0`, 비율 null, `rule null`, 쌍 표 6칸 모두 `pending` 배지. (b) 한 arm만 끝남 — 그 arm만 `n > 0`, 다른 arm `n 0`, `rule null`. (c) 실패 뒤 재시도 — `p2-a` a1 `gate_failed`, a2 `passed` → a의 `n`에 둘 다 들고(`passed 1 of 2`), 쌍 표 칸은 a2의 `passed · r1 · attempt 2`. (d) 수정 round 진행 중 — `p2-b` attempt 1에 review 거부 run이 있고 Task가 `running`(round 2 implement 중) → 표의 outcome은 `review_rejected`지만 끝난 attempt가 아니라 b의 `n`에 들지 않고, 쌍 표 칸은 `running · attempt 1`. (e) 최종 PASS율은 같고 r1 PASS율이 다름 — a 20 실행 모두 r1 passed, b 20 실행 모두 r2 passed → `pass_gap_points.b = 100.0`. (f1) answer 재개 — `p1-b` a1 implement `needs_input` → Task blocked: b의 `n 1`, outcome `needs_input`, 칸 `needs_input · ❓1`. `task answer` 뒤 prepare 없이 implement가 이어져 running: 그 행은 진행 중 → `n 0`, 칸 `running · attempt 1 · ❓1`. PASS 뒤: `n 1, passed 1`, 칸 `passed · r<rounds> · ❓1`. (f2) retry 재실행 — `max_attempts 1`에서 a1 실행 1 `gate_failed` → blocked → retry → 새 prepare → 실행 2: 실행 2가 running이면 `n 1`(실행 1의 실패)이고 칸은 `running · attempt 1 · 실행 2`; PASS하면 `n 2, passed 1`, 칸은 실행 2의 `passed · 실행 2`. (f3) prepare 실패 뒤 retry — a1 prepare `internal_error` → blocked → retry → prepare → implement → PASS: 실행 1(implement 없음, outcome `internal_error`, rounds 0)이 행으로 남아 `n 2, passed 1`.
- `source_title`·`source_seq`는 원 Task 행에서 읽는다 (없으면 id만). 단가는 없다 (attempt-ledger 5절).
- 비교 Goal 목록(`GET /api/compare`)은 [focused-reading §3.2](focused-reading.md#32-목록-전용-조회)의 목록 전용 조회로 만든다. 요청마다 비교 Goal들의 생성 시각·Tasks·순수 index를 읽고, 가장 이른 생성 시각부터 같은 요청의 `now`까지 `AttemptLedger`를 한 번 읽는다 (비교가 없으면 0번). 장부를 Goal별로 묶고 각 Goal의 `created_at <= FirstRun <= now`인 행의 `finished` 값 그대로 arm/n/passed를 요약한다. 상세 보고서·쌍 셀·룰·원 Task 제목/번호 조회는 하지 않는다. 생성 시각 내림차순 stable 정렬·빈 배열·외부 JSON은 그대로이며, 조회 실패·취소는 부분 성공이나 재시도 없이 반환한다. 요청 간 캐시·전체 snapshot transaction은 없다. 3절의 응답 시간은 착륙 뒤 운영 목표이며 이번 구조 정리의 측정값은 아니다.

### 2-4. 바뀌는 문장

- `docs/core/design/17-11-console.md`: §17.11-2 화면 목록에 `비교` 화면 한 단락, §17.11-5 표에 2-1의 다섯 경로.
- `docs/core/design/17-24-console-layout.md` §17.24-2 사이드바 메뉴 목록에 `비교`, §17.24-1 아이콘 목록에 저울.
- `docs/design/model-compare.md` 끝에 "변경 (compare-console)" 절: 등록 함수를 콘솔이 다시 쓴다, 보고서는 콘솔에 있다 (5절의 `compare show` 안 함을 콘솔로 대체).
- `docs/design/attempt-ledger.md` 끝에 "변경 (compare-console)" 절: 행이 실행 단위(prepare 경계), `execution`·`questions`·`finished` 필드와 뜻, `exec`·`finished` 열.

## 3. 착륙 뒤 확인

| 확인 | 기대 |
| --- | --- |
| UI 재시작(사용자) 뒤 사이드바 | `비교` 메뉴, 누르면 빈 목록과 `비교 만들기` |
| `비교 만들기`로 파일럿(arm sol·luna, Task 3개) 등록 | `/compare/report/<id>`로 이동, `theora status`에 Goal `theora-compare-<id>` Task 6개, CLI `compare add`와 같은 메타 |
| 진행 중 보고서 | 쌍 표에 running 배지, SSE로 갱신, 스크롤 유지 |
| 끝난 뒤 보고서 | arm 요약·쌍 표·룰 안내 수치가 `retro attempts --json`(끝난 attempt만 세어)과 일치 |
| `GET /api/compare` 응답 시간 (비교 Goal 5개, run 5,000행) | 200 ms 안 |

## 4. Task

1. **`compare-api` — 비교 목록·보고서 GET과 등록 POST가 있다**
   2-1·2-3. 완료 조건:
   - `TestConsoleCompareList` (`cmd/theora/console_compare_test.go`, store fixture): 비교 Goal 둘(각 arm 둘·쌍 둘)과 보통 Goal 하나 → `GET /api/compare`에 비교 Goal 둘만, 만든 시각 내림차순, arm이 메타에서 모이고, `tasks` 카운트와 `summary`의 `n`·`passed`가 fixture와 같다.
   - `TestConsoleCompareReport`: 비교 Goal 하나(쌍 둘, arm 둘; `p1-a` PASS r1, `p1-b` PASS r2 findings 2, `p2-a` attempt 1 `gate_failed` 뒤 attempt 2 PASS, `p2-b` attempt 1에 `review_rejected` run 뒤 round 2 implement running) → `summary`(a: n 3, passed 2, r1_passed 1, pass_rate 0.667, r1_pass_rate 0.333, rounds_mean, 토큰 합, wall 평균; b: n 1, passed 1, r1_passed 0 — 진행 중 attempt는 outcome이 `review_rejected`여도 모수에 들지 않음), `pairs`에 쌍 1 두 칸의 outcome·rounds·토큰·wall, 쌍 2의 a 칸은 attempt 2의 passed, b 칸은 `running` 배지, `rule`의 `pass_gap_points.b`·`implement_token_ratio.b`, `source_title`·`source_seq`. 2-3의 사례 (a) 등록 직후(모두 pending, n 0, 비율 null, rule null), (b) 한 arm만 끝남(rule null), (d) 수정 round 진행 중, (e) 최종 PASS율 같고 r1 PASS율 다름(`pass_gap_points` 100.0), (f1) answer 재개(blocked → n 1·`needs_input`, answer 뒤 running → n 0, PASS 뒤 n 1·`questions 1`), (f2) retry 재실행(실행 2 running이면 n에 실행 1만, PASS 뒤 n 2), (f3) prepare 실패 뒤 retry(실패 행 유지, n 2)도 단언. 없는 id → 404. id `add`·`tasks`인 비교도 `/api/compare/report/<id>`로 읽힌다.
   - `TestAttemptLedgerSplitsExecutions` (`core/store/attempt_ledger_test.go`): (i) attempt 1에 prepare → implement `gate_failed`(gate 실패로 attempt 소모 뒤 retry를 흉내: Task attempt 다시 1) → prepare → implement → capture → gate → review → merge 성공 → 행 둘: `execution 1` outcome `gate_failed`(토큰·wall은 앞 run만), `execution 2` outcome `merged`(rounds 1). (ii) prepare `interrupted` → prepare → implement … → 행 하나(`execution 1`, 첫 prepare의 시간 포함). (iii) prepare `failed`(`internal_error`) → prepare → implement … → 행 둘, 첫 행 outcome `internal_error`·rounds 0·implement 토큰 0. (iv) implement `needs_input` → (prepare 없이) implement `continued_from` → … merge → 행 하나, `questions 1`. (v) 보통 attempt → 행 하나 `execution 1`·`questions 0`; 기존 `TestAttemptLedgerRows`의 구조체 비교에 `Execution: 1`·`Finished`를 더한 뒤 그대로 통과. (vi) `finished`: Task running이고 현재 attempt 마지막 실행에 `review_rejected` run 뒤 round 2 implement running → outcome `review_rejected`·`finished false`; 같은 attempt의 앞 실행 → true; Task blocked(`needs_input`) 마지막 실행 → true; Task done → true; 앞 attempt의 행 → true. `retro attempts` 표에 `exec` 열, `--json`에 `execution`.
   - `TestConsoleCompareTasks`: `GET /api/compare/candidates?q=`가 성공 merge run이 있는 done Task만 주고(goal-review·`theora-` Goal·비교 Task·병합 없는 done 제외 — `compare.go`의 검증 함수가 거절하는 Task는 후보에 없음을 같은 fixture로 단언), 검색·50개 페이지가 `/api/done`과 같다.
   - `TestConsoleCompareAdd`: plan JSON POST → CLI `compare add`와 같은 Goal·Task·메타(`compare.go`의 함수를 공유함을 두 경로의 결과 비교로 단언), 응답 `{goal,pairs,tasks}`, wake 호출. 잘못된 plan 400(CLI와 같은 문구), 모르는 필드·후행 JSON 400, 중복 id 409(검증 단계와 `AddGoal` PK 충돌 둘 다), `Sec-Fetch-Site: cross-site` 403, JSON 아님 400. id `add`로 등록한 뒤 `GET /compare/report/add`가 화면(`index.html`)이고 `POST /compare/add`는 그대로 등록이다. `uiKnownPath`·`consoleWritePath`·`consolePage`·`consoleResourcePath`에 새 경로가 있다 (기존 경로 일관성 테스트가 있으면 거기에).
   - 문서: `docs/core/design/17-11-console.md` §17.11-5 표, `docs/design/attempt-ledger.md` 끝 절(실행 분할). gate exit 0.
   deps: `model-compare/compare-cli`.
   touches: `cmd/theora/console_compare.go`, `cmd/theora/console_compare_test.go`, `cmd/theora/console_api.go`, `cmd/theora/console_write.go`, `cmd/theora/compare.go`, `cmd/theora/retro.go`, `core/store/attempt_ledger.go`, `core/store/attempt_ledger_test.go`, `docs/core/design/17-11-console.md`, `docs/design/attempt-ledger.md`.
   변경 허용 경로: touches와 같음 (`cmd/theora/console_api.go`는 경로 목록과 GET dispatch 분기만, `console_write.go`는 경로 목록·`write`의 `Sec-Fetch-Site` 검사 대상 추가·`action` 분기만, `compare.go`는 등록 함수를 "plan 구조체 → 등록"으로 한 겹 나누고 원 Task 검증 함수를 꺼내는 것만, `retro.go`는 `exec`·`finished` 열만).

   brief — 왜: 콘솔이 비교를 만들고 보려면 plan 등록과 보고서 집계를 HTTP로 받아야 하고, 같은 attempt 번호의 재실행(answer·retry)이 한 행에 섞이거나 진행 중 실행이 끝난 것으로 세어지면 비용·PASS율이 틀린다. 무엇을: `GET /api/compare`·`/api/compare/report/<id>`·`/api/compare/candidates`, `POST /compare/add`, attempt 표의 실행(prepare 경계) 분할과 `execution`·`questions`·`finished` 필드, 행을 쌍·arm으로 묶는 집계와 룰 입력값. 어떻게: 등록·후보 판정은 G-158의 `compare.go` 함수를 그대로 부르고, 끝남·실행 판정은 ledger 한 곳에 두고, 콘솔은 `finished` 행을 묶기만 한다.

2. **`compare-screen` — `비교` 메뉴·만들기 dialog·보고서 화면이 있다**
   2-2. 완료 조건:
   - `TestConsoleCompareShell` (`cmd/theora/console_compare_test.go` 또는 기존 shell 테스트 파일): `index.html`에 `href="/compare"` 메뉴와 `data-icon="compare"`, `views.js`에 `icons.compare`·`compareList`·`compareReport`·`compareDialog` 렌더 함수, `console.js`의 `titles.compare`·`consolePath`에 `/compare`와 `/compare/report/<id>` 패턴, 외부 URL 없음(`TestConsoleAssetsOffline` 그대로 통과). `TestConsoleShellMarkup`의 `assertShellNav`에 `비교`·`/compare` 추가.
   - `TestConsoleCompareViews`(Go에서 JS 문자열 검사, 기존 console 뷰 테스트 방식): `views.js`의 `compareReport` 소스에 arm 요약 열 아홉 머리글과 쌍 표의 `data-task`·`data-compare`가 있고, `compareList`가 `compare-new` 액션 버튼을 쓴다.
   - 문서: `docs/core/design/17-11-console.md` §17.11-2, `docs/core/design/17-24-console-layout.md` §17.24-2, `docs/design/model-compare.md` 끝 절. gate exit 0.
   - 운영 확인(3절)은 착륙 뒤 사용자가 UI를 다시 띄운 뒤 한다.
   deps: `compare-api`.
   touches: `cmd/theora/console/index.html`, `cmd/theora/console/console.js`, `cmd/theora/console/views.js`, `cmd/theora/console/console.css`, `cmd/theora/console_compare_test.go`, `cmd/theora/console_shell_test.go`, `docs/core/design/17-11-console.md`, `docs/core/design/17-24-console-layout.md`, `docs/design/model-compare.md`.
   변경 허용 경로: touches와 같음 (`console_shell_test.go`가 다른 이름이면 메뉴 수를 단언하는 그 테스트 파일).

   brief — 왜: 사용자가 모델 둘과 Task들을 화면에서 골라 비교를 만들고 결과를 표로 읽고 싶어 한다. 무엇을: 사이드바 `비교` 메뉴, 목록 화면, 만들기 dialog(설정 탭의 모델 listbox 재사용, 완료 Task 체크 목록), 보고서 화면(arm 요약·쌍 표·룰 안내), SSE 갱신. 어떻게: 운영 화면(`retroMetrics`)·완료 화면(`doneTable`)·Goal 추가 dialog의 꼴을 따르고 새 CSS는 최소로.

## 5. 하지 않는 것

- arm에 fallback 모델 목록 넣기 (CLI plan으로는 된다). 화면은 arm당 모델 하나.
- 자동 판정·모델 전환 버튼. 룰 입력값만 보인다 (model-compare 2-6).
- 단가 입력·달러 표시 (attempt-ledger 5절).
- 쌍별 diff 비교 보기·리뷰 findings 본문 보기 — Task 상세(기존 로그 탭)로 간다.
- 비교 Goal 삭제. `goal close`·`goal stop`으로 한다 (보고서 머리의 `종료`/`시작`은 기존 동작).
- 콘솔 외 알림(Telegram 요약).
