### 17.20 콘솔 결함 (받은편지함, 완료 Task 상세, `/usage`, 토큰 만료 표시, 문구, 예약 Goal 사용량)

**관측 (2026-10-08, 운영 세션의 콘솔 확인).** 실제 DB와 UI 바이너리 5c5e37dd로 확인했다 (근거 `.theora/evidence/console-20261008/README.md`와 스크린샷).
1. **받은편지함이 끝난 일을 계속 보인다.** `/api/snapshot`의 `inbox` 다섯 행이 모두 이미 done인 Task였다: Maestro `escalate` 넷(`p2-accounts-split/account-view` run 936, `p2-console/console-write` 763, `p2-console/quota-source` 727, `p2-release/release-status` 700)과 2026-10-06의 "🧭 Maestro 결정" 하나(`p2-request-refs/events-compact` 603). "알림 5"도 이 개수다. `consoleMaestroInbox`(`cmd/theora/console_snapshot.go`)는 `store.MaestroNotices`(Task마다 가장 최근 Maestro run 하나)를 Task 상태와 무관하게 넣는다. Telegram `/status`의 "받은편지함 n개"(같은 `consoleSnapshot`)와 브리핑 packet의 Inbox(`core/engine/brief_packet.go`, 같은 목록을 따로 만든다)도 같은 행을 센다.
2. **끝난 Task의 로그를 열 수 없다.** 완료 표에서 Task id 버튼만 `data-task`를 가져 상세가 열리고, 행의 다른 칸을 누르면 아무 일도 없다 (보드 행은 `tr[data-task]`라 어디를 눌러도 열린다). `/task/<goal>/<task>` 주소는 404다 (`uiKnownPath`에 없다). 상세 패널·`/api/task`·`/api/log`는 done Task도 연다 (확인: `p2-followup-fixes/provider-errors`의 run 1020부터).
3. **`GET /usage`가 텍스트다.** 사이드바의 사용량은 `/usage-view`이고 `/usage`는 §16.1의 텍스트(`theora usage`와 같음)라, 주소창에 `/usage`를 치면 콘솔 대신 평문 표가 나온다.
4. **claude 계정 카드가 지난 시각의 "토큰 만료"와 "● 연결됨"을 같이 보인다.** `expires_at`은 access token의 만료다. auth 파일은 refresh token이 있어야 유효하므로(`codex.LoadAuth`) 연결된 계정은 다음 요청 때 갱신되지만, 화면은 만료된 계정처럼 읽힌다.
5. **문구.** 상속 표시가 `"<role>을 따름"`이라 `maestro을 따름`·`reviewer을 따름`이 된다 (`views.js` `roleCards`, `console.js` `rolesDirty`).
6. **사용량 Goal별의 예약 Goal.** brief run이 하나도 없는데도 `theora-briefer` 행(모두 0)이 보인다. `store.Usage`가 `goals` LEFT JOIN `runs`라 run 없는 Goal도 행이 된다.

#### 17.20-1 받은편지함의 Maestro 행

1. **넘김 판정을 한 곳에 둔다.** `core/engine`에 `func TaskHandedOver(ctx context.Context, s *store.Store, task graph.Task) (bool, error)`를 둔다: `task.Status`가 `blocked`이고 `BlockedReason`이 `closed: `로 시작하지 않으며, `s.MaestroHandedOver(ctx, MaestroBlockingRun(runs))`(runs는 `s.Runs(ctx, ref, nil)`)가 참이면 참이다. 쓰는 것은 `task`의 `GoalID`·`ID`·`Status`·`BlockedReason`뿐이다. §17.18-1의 넘김 정의 그대로이며 Telegram의 `telegramTaskNotices`도 이 함수를 쓰도록 바꾼다 (동작은 같다. closed Goal 판정은 호출부에 남는다).
2. **콘솔 받은편지함.** Maestro `escalate`·한도 행(`kind` `maestro`)은 그 Task가 `TaskHandedOver`일 때만 넣는다. "🧭 Maestro 결정" 행(`kind` `decision`, `answer`)은 그 Task가 `done`이 아닐 때만 넣는다. 그래서 사람이 답했거나(`answer` → `ready`), 재시도됐거나(`retry`), 끝났거나(`done`), 같은 Task가 새 run으로 다시 blocked되어 아직 Maestro가 보지 않은 escalate는 빠진다. 행의 필드·문구·순서와 Task 행(needs_input·blocked는 바로 보인다, §17.18-3), closed Goal 제외, release·auth_paused·push_failed 행은 그대로다. 알림 종의 개수와 Telegram `/status`의 "받은편지함 n개"는 `consoleSnapshot`을 쓰므로 같이 맞는다.
3. **브리핑 packet.** `briefStatus`(packet `# Snapshot`)의 Inbox에 넣는 Maestro 줄도 2와 같은 규칙을 따른다 (`answer`는 done이 아닐 때, `escalate`·한도는 `TaskHandedOver`일 때). 줄 형식은 그대로다.
4. **바뀌지 않는 것.** `store.MaestroNotices`(Task마다 가장 최근 Maestro run 하나. Telegram 키와 `theora status`가 쓴다), Telegram 알림(키로 한 번 보내는 사건 알림이고 보낸 것을 지우지 않는다. Maestro escalate·한도·결정 알림은 지금처럼 run이 끝날 때 보낸다), `theora status`의 `MAESTRO` 절(Task별 마지막 Maestro 결과의 기록이다) → [status-view](../../design/status-view.md)에서 기본은 done·closed Task의 notice만 빼고(콘솔의 `TaskHandedOver` 규칙과 다르다), `--all`이 전체 기록이다.

#### 17.20-2 완료 Task의 상세와 주소

1. **완료 표의 행.** `doneTable`의 행을 보드 행과 같이 `<tr data-task="<goal>/<task>" tabindex="0" role="button">`로 둔다. 행 어디를 누르거나 Enter를 누르면 상세(로그·개요)가 열린다 (기존 click·keydown 처리가 `[data-task]`·`tr[data-task]`를 본다). Task id 버튼과 선행·후행 링크는 그대로다.
2. **Task 주소.** `GET /task/<goal>/<task>`(두 이름이 `taskReference`로 유효할 때)는 `index.html`을 준다 (`consolePage`). 이름이 틀리거나 마디 수가 다르면 404, GET이 아니면 405(`Allow: GET`)다. 두 마디인 쓰기 경로(`/task/answer`·`/task/tell`·`/task/retry`)와는 마디 수로 갈린다.
3. **화면.** 경로가 `/task/`로 시작하면 화면은 Task 보드이고, 첫 갱신 뒤 그 Task의 상세를 연다 (done Task도 같다). 상세를 열면 `history.replaceState`로 주소를 `/task/<goal>/<task>`로 바꾸고, 닫으면 처음 화면의 경로(처음이 `/task/…`였으면 `/tasks`)로 되돌린다. 화면은 다시 그리지 않으며 주소를 다시 열면 보드와 그 상세가 뜬다.

#### 17.20-3 `/usage`

`GET /usage`(goal 없음)는 요청의 `Accept` 헤더에 `text/html`이 있으면 `index.html`(사용량 화면)을, 없으면 지금처럼 `theora usage`와 같은 텍스트를 준다. 두 응답 모두 `Vary: Accept`를 붙인다. 브라우저 주소창은 `text/html`을 보내고 `curl`·`fetch`의 기본값(`*/*`)은 텍스트를 받는다. `/usage/<goal>`·`/status`·`/log`·`/run`은 그대로 텍스트다 (§16.1). 사이드바의 사용량 링크는 `/usage`로 바꾸고, `/usage-view`는 같은 화면을 주는 경로로 남는다. `console.js`는 두 경로를 모두 사용량 화면으로 고른다.

#### 17.20-4 토큰 만료 표시

설정 → Provider 계정 카드의 `토큰 만료 <시각>` 줄은, `expires_at`이 지났으면 `토큰 만료됨 · 다음 사용 때 갱신 (<시각>)`으로 보인다 (warning class 없음). 연결된 auth 파일에는 refresh token이 있으므로 다음 요청이 갱신한다. 갱신이 실패하면 지금처럼 `accounts.state`가 `rejected`가 되어 `거부됨` 배지가 보인다 (§17.14-2). 0 시각(`0001-…`)은 만료로 보지 않는다. 지나지 않았으면 지금 줄 그대로다. 한도 카드(`quotaDetails`)는 토큰 만료를 보이지 않으므로 바뀌지 않는다.

#### 17.20-5 상속 문구

상속 중인 역할 표시는 `<물려준 역할> 설정을 따름`이다 (`views.js` `roleCards`와 `console.js` `rolesDirty` 둘 다. 영어 역할 이름 뒤 조사를 고르지 않도록 "설정"을 붙인다). §17.15-5의 문장도 같이 고친다.

#### 17.20-6 사용량의 예약 Goal

`store.Usage(ctx, "")`(Goal별)는 run이 하나도 없는 `theora-briefer`·`theora-babysitter` 행을 뺀다 (`HAVING g.id NOT IN ('theora-briefer','theora-babysitter') OR COUNT(r.id)>0`). brief·watch run이 있으면 §17.13·§17.28대로 해당 행이 보인다 (실제 사용량이며 역할별 `brief`·`watch`와 합계가 맞는다). `theora usage`, `/usage` 텍스트, `/api/usage?by=goal`이 모두 이 함수라 같이 바뀐다. `theora usage theora-briefer`·`theora usage theora-babysitter`(Task별)와 다른 Goal의 0 행은 그대로다.

#### 17.20-7 Task (Goal `p2-console-fixes`)

§17 머리의 절 순서와 무관하게 지금 등록한다 (2026-10-08 사용자 결정). 두 Task는 `cmd/theora/`·`core/policy/`·`docs/core/DESIGN.md`가 겹치므로 touches로 차례로 진행한다. touches는 각 Task의 변경 허용 경로(테스트 포함)를 모두 적는다. 테스트는 실제 provider·Telegram 네트워크와 운영 `.theora/`를 쓰지 않는다. JS 실행 테스트(Node·브라우저)는 쓰지 않는다 (2026-10-08 사용자 결정): httptest의 API 응답과 제공되는 정적 자원의 내용으로 단언한다.

1. **`console-inbox`** — 17.20-1. 완료 조건: `TestTaskHandedOver`(core/engine: blocked Task에 실패한 implement run 뒤 `escalate`로 끝난 Maestro run → 참. escalate가 blocked를 일으킨 run보다 앞이면 거짓. blocked가 아님·`closed: `·run 없음 → 거짓. blocking run의 한도 note → 참이고 `merged_gate_failed` gate run이면 바깥 merge run의 note → 참), `TestConsoleInboxDropsResolvedMaestro`(httptest `/api/snapshot`: needs_input Task + 실패한 implement run + escalate → `needs_input`과 `maestro` 두 행. answer로 `ready`가 되면 `maestro` 행 없음. 다시 needs_input으로 blocked되고 Maestro run이 아직 없으면 `needs_input` 행만. 한도 note → `maestro` 행 "limit reached". needs_input에 대한 Maestro `answer` → `decision` 행이 Task가 done이 아닐 동안만. done Task의 escalate·결정 → 행 없음. `inbox` 길이로 단언), `TestBriefInboxDropsResolvedMaestro`(core/engine 브리핑 packet의 Inbox: done Task의 escalate·answer 줄 없음, 넘겨진 blocked Task의 escalate 줄 있음). 기존 `TestConsoleSnapshotInboxKinds`는 Maestro run 앞에 실패한 implement run을 두도록 고친 뒤 통과. Telegram 테스트는 그대로 통과. 변경 허용 경로: `core/engine/maestro.go`(`TaskHandedOver` 추가만), `core/engine/brief_packet.go`, 테스트 `core/engine/maestro_inbox_test.go`(새 파일)·`core/engine/brief_packet_test.go`, `cmd/theora/console_snapshot.go`·`cmd/theora/telegram_notices.go`(`TaskHandedOver`를 쓰는 것만), 테스트 `cmd/theora/console_snapshot_test.go`·`cmd/theora/console_inbox_test.go`(새 파일), `core/policy/**`(상한만. 사용자 결정: 상한을 올리지 쪼개지 않는다), `docs/core/DESIGN.md`(§17.11-2 받은편지함 문단, §17.13 packet 줄, §17.20만).
2. **`console-pages`** — 17.20-2~6. 완료 조건: `TestConsoleTaskAddress`(httptest: `GET /task/g/t` → 200 `index.html`, CSP·`no-store`. `/task/g`·`/task/g/t/x`·`taskReference`가 거부하는 이름 → 404. `POST /task/g/t` → 405 `Allow: GET`. `/task/answer` GET은 지금처럼 405 `Allow: POST`. 제공되는 `/static/console.js`가 `/task/` 경로를 보드로 고르고 `history.replaceState`를 쓰며, `/static/views.js`의 `doneTable` 행이 `data-task`·`tabindex="0"`·`role="button"`을 가짐), `TestUIUsageAcceptsHTML`(`GET /usage`에 `Accept: text/html,…` → `index.html`, 없거나 `*/*` → `usageOutput`과 같은 텍스트, 둘 다 `Vary: Accept`. `/usage/g`는 `text/html`이어도 텍스트. `index.html` 사이드바가 `href="/usage"`, `/usage-view`는 200 `index.html`, `console.js`가 두 경로를 usage로 고름), `TestConsoleAccountTokenExpiry`(제공되는 `views.js`의 `accountRow`가 지난 `expires_at`에 `다음 사용 때 갱신`을 쓰고 `0001` 시각을 만료로 보지 않음), `TestConsoleRoleInheritedText`(`views.js`·`console.js`에 `설정을 따름`이 있고 `'을 따름'` 문자열이 없음), `TestUsageHidesIdleBriefGoal`(core/store: brief run 없음 → Goal별에 `theora-briefer` 행 없음, brief run 하나 → 행 있음, `Usage(ctx, "theora-briefer")`는 그대로). 기존 테스트 중 0인 `theora-briefer` 행이나 `을 따름`·`토큰 만료 ${esc(stamp(a.expires_at))}` 문자열을 단언하는 것은 새 규칙에 맞춰 고친 뒤 통과. 변경 허용 경로: `cmd/theora/console_api.go`·`cmd/theora/ui.go`, `cmd/theora/console/index.html`·`console.js`·`views.js`, 테스트 `cmd/theora/console_test.go`·`console_view_test.go`·`console_models_test.go`·`console_account_test.go`·`ui_test.go`·`output_test.go`·`console_pages_test.go`(새 파일), `core/store/runs.go`(`Usage`의 Goal별 쿼리만)와 테스트 `core/store/runs_test.go`·`core/store/briefings_test.go`, `core/policy/**`(상한만), `docs/core/DESIGN.md`(§16.1의 `/usage` 줄, §17.11-2의 경로 문단, §17.13의 사용량 문장, §17.15-5의 상속 문장, §17.20만).

- 운영 확인(Goal 뒤 운영 세션): 실제 DB로 받은편지함이 넘겨진 blocked Task만 보이는지, 완료 행과 `/task/<goal>/<task>`로 끝난 Task의 로그가 열리는지, 주소창의 `/usage`가 콘솔인지, claude 계정 카드의 문구를 본다. §17.19의 열린 run 강조도 실행 중 Task가 있을 때 같이 본다.

