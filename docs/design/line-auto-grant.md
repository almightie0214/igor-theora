# 코드 줄 수 초과는 엔진이 승인하고, 기준선을 넘는 성장은 받은편지함 카드로 알린다 (line-auto-grant)

이 파일이 이 Goal의 설계 정본이다.

## 0. 결과

**사용자 요청 (2026-10-14).** "최근 마에스트로 호출 27회 중 23회가 줄 예산 때문이래. 토큰 예산은 진척이 있는지 확인이라도 되는데, 줄 예산은 승인하지 않으면 의미가 없는 느낌이 강하네. 차라리 기계적으로 승인하고, 몇 회 이상 승인된 경우에는 구조개선을 진행하는게 어떨까."

**관측 (store `runs`, line-budget 착륙 2026-10-13 이후).** 줄 예산으로 뜬 Maestro run 23회가 모두 `grant_budget`이다 (거부·escalate 0). 넘친 양은 4~249줄, 중앙값 약 29줄, 10줄 이하가 8건. 입력 227만 토큰(캐시 149만 별도), 대기 합계 약 15분. 같은 diff를 독립 리뷰어가 이미 중복·죽은 코드 기준으로 본다 (REVIEW-PROTOCOL). 성장 속도: `theora.budget.json` 이력에서 `core_lines` 23,015 (10-11) → 25,226 (10-13), `core_package_lines`(engine) 8,150 → 10,276. 같은 기간 신호는 없었다.

**결정 (사용자, 2026-10-14).**
1. 줄 수 키(`core_lines`·`core_package_lines`·`cmd_theora_lines`) 초과는 엔진이 기계적으로 승인한다. Maestro run을 띄우지 않는다. `sqlite_tables`·`core_packages` 초과는 구조 결정이므로 지금처럼 blocked → Maestro가 본다.
2. 구조 검토 신호는 승인 횟수가 아니라 **기준선 대비 누적 성장량**이다. 키마다 고정 단계(step)를 두고, 착륙한 main의 측정값이 새 단계를 넘을 때 한 번 알린다.
3. 신호는 받은편지함·Telegram의 카드 한 장이다. 엔진은 Goal을 등록하지 않는다. 사용자가 카드를 보고 설계부터 가져간다.

**결과.**
- 줄 수만 넘친 후보는 멈추지 않는다. gate run 로그에 `line_grant`(by `engine`) 한 줄이 남고 gate가 바로 돈다. 병합 때 지금처럼 `Budget <goal>/<task>` commit으로 상한이 오른다.
- 받은편지함에 `📐 구조 검토` 카드가 나온다: 제목은 착륙한 Task(`T-350 …`), 본문 `core/engine 12,034줄 — 12,000 단계를 넘음`. 카드는 그 키의 측정값이 다음 착륙에서 단계 아래로 내려갈 때까지 남는다. Telegram은 넘을 때마다 한 번 보낸다. 브리핑 packet의 Inbox에도 같은 행이 있다.
- Maestro 계약·§17.5 (b)·§3.1에서 줄 수 승인 기준이 빠지고 표·패키지 수만 남는다.

**확인 방법.**
1. 테스트 (3절). gate exit 0.
2. 착륙 뒤: 줄 수를 넘기는 다음 Task에서 Maestro run이 뜨지 않고 gate run 로그에 `line_grant` 행이 있는지, `theora.budget.json`이 병합과 함께 오르는지 본다. 받은편지함 카드는 engine 패키지가 12,000줄을 넘는 착륙에서 확인한다.

## 1. 부족한 것

1-1. **넘치면 무조건 멈춘다.** `checkLineBudget`(`core/engine/line_budget.go:98-152`)은 키를 가리지 않고 `lineBudgetError`를 돌려주고 Task는 `line_budget: ` blocked가 된다. 승인은 사람·Maestro의 `GrantBudget` → `store.grantLines`(`core/store/line_budget.go:13`)가 **실패한 gate run**에 `line_grant` note를 쓰는 길뿐이다.

1-2. **성장을 보는 곳이 없다.** 상한은 승인 때마다 측정값까지 오른다 (`commitLineBudget`, `core/engine/line_merge.go:11`). 콘솔 설정의 코드 예산 카드는 현재 값만 보인다 (`cmd/theora/console_settings.go:87-91`). 기준선도 단계도 없다.

1-3. **받은편지함에 Task와 무관한 카드 종류가 없다.** `consoleSnapshot`의 inbox 행은 Task 행·Maestro 행(`cmd/theora/console_snapshot.go:259-302`)·`run.state` 행(`:445`)뿐이다. Telegram 알림도 `store.MaestroNotices` 기반 키(`maestro:`·`decision:`·`limit:`, `cmd/theora/telegram_notices.go:108-113`)뿐이다.

**재사용할 기존 동작.**
- `lineGrants`(`line_budget.go:46`)는 마지막 `retry` 뒤 모든 run의 `line_grant` note를 키별로 더한다. 누가 썼든 같다.
- 엔진은 `Store.AppendEvent(runID, "note", payload)`(`core/store/events.go:64`)로 note를 쓴다.
- 병합의 Budget commit·`Budget-Grant:` 본문·push ack·재시작 처리는 그대로다 (line-budget §1-7).
- `MeasureLines`는 패키지별 줄 수(`PackageLines`)를 준다 (`cmd/theora/line_budget.go:37`).
- 받은편지함 행 형식 `{kind,goal,task,title,text,at,url}`과 Telegram 키 중복 방지(`HasTelegramMessage`).

## 2. 엔진이 줄 수 초과를 승인한다 (`auto-grant`, production)

1. **candidate 단계 (`checkLineBudget`).** 넘친 키를 두 묶음으로 나눈다. 줄 수 키(`core_lines`·`core_package_lines`·`cmd_theora_lines`)가 넘쳤으면 먼저 현재 gate run(`a.runID`, `e.stage(ctx, a, "gate", …)` 안이므로 그 gate run이다)에 note `{"line_grant":{"by":"engine","reason":"auto","over":{줄 수 키: 넘친 양}}}`를 `writeNote`로 쓰고 `lineLimits`를 다시 읽어 상한을 구한다. 그 상한으로도 `sqlite_tables`·`core_packages`가 넘치면 지금처럼 `lineBudgetError`로 멈춘다 (`over`에는 그 두 키만 남는다. 사람·Maestro의 `grantLines`가 실패한 gate run의 `over`를 승인하는 것은 지금과 같다). 넘친 키가 없으면 `THEORA_BUDGET_FILE`을 쓰고 gate를 진행한다. 성공한 gate run에 note가 있어도 `readLineStop`·`grantedLinesEntry`·`selectLineEntry`는 실패한 run만 보므로 영향이 없다.
2. **merged 단계는 Budget commit 앞에서 잰다.** 지금은 `integrationCandidate`가 `Merge` → `commitLineBudget` → `mergedGate`(중첩 gate run에서 측정) 순이라(`merge.go:141-166`, `merge_gate.go:38`) 측정이 Budget commit 뒤다. 바꾼다: `Merge` 직후 병합 commit의 tree를 `MeasureLines`로 재고, 줄 수 키가 넘치면 **바깥 merge run**(`integrationCandidate`의 `a.runID`)에 같은 `line_grant` note를 쓴다. 그다음 `commitLineBudget`이 `lineGrants`로 candidate·merged note를 더해 Budget commit을 만든다. `mergedGate`의 중첩 gate run은 지금처럼 다시 재지만(`checkGateLines`) 상한에 증가분이 들어가 있어 줄 수 키는 넘치지 않고, `sqlite_tables`·`core_packages`가 넘치면 지금처럼 `stage=merged`로 막힌다. 측정값은 `attemptState`에 둔다 (3절이 쓴다).
3. **fast 경로·재실행·재시작.** `head == a.base`로 병합이 없는 경로는 candidate gate에서 이미 승인·측정했으므로 지금처럼 grants가 있으면 후보 위에 Budget commit만 얹는다. merged-tree gate 재실행(`merged_gate_rerun`)·CAS 반복·재시작으로 같은 병합을 다시 재면 상한에 이미 증가분이 들어가 넘치지 않으므로 note가 두 번 쓰이지 않는다 (다른 Task가 그사이 착륙해 더 넘친 만큼만 새 note). 수정 round로 이어 갈 때 Budget commit을 뺀 후보를 기록하는 규칙(`budgetCodeCommit`)은 그대로다.
4. **로그 요약.** 콘솔 로그의 note 행 요약에 `line_grant`가 이미 있으면 by `engine`도 같은 행이다. 없으면 `줄 예산 승인 engine: core_lines +86`으로 한 줄 더한다 (`cmd/theora/console_log_summary.go`).
5. **packet 문구.** `core/engine/line_packet.go:108`의 마지막 문장을 "엔진이 재서 기록하고 병합 때 상한에 더한다. 표(`sqlite_tables`)·패키지 수(`core_packages`)를 늘리면 Maestro가 판단한다."로 바꾼다. reviewer packet의 "이 Task가 늘린 줄 수" 절은 그대로다. `core/agent/packet_test.go`의 단어 목록이 이 문장을 보면 같이 맞춘다.
6. **바뀌지 않는 것.** `GrantBudget`·`grant_budget` tool·`theora task grant`·`POST /task/grant`·`store.grantLines`(표·패키지 초과와 토큰 예산에 계속 쓴다), `retry`가 grant를 초기화하는 규칙(`runsAfterRetry`), Budget commit·push ack·`finishPublished`, `budgetPathChanged` 범위 검사, Maestro 자동 run 상한 10회.

**완료 조건.** `TestLineBudgetAutoGrantCandidate`(가짜 측정 core_lines +86 → blocked 없이 gate 명령이 돌고, gate run에 `line_grant` note by engine, `THEORA_BUDGET_FILE`의 상한이 +86, 병합 뒤 main `theora.budget.json`이 +86), `TestLineBudgetAutoGrantMerged`(candidate 통과 뒤 다른 Task 착륙으로 merged tree가 +20 → 바깥 merge run에 note +20 → Budget commit이 두 note의 합이고 중첩 gate run은 넘치지 않는다; merged gate 재실행과 push ack 유실 재시작에서 note가 늘지 않는다), `TestLineBudgetTablesStillBlock`(sqlite_tables +1과 core_lines +5가 함께 넘침 → gate run에 engine note +5가 먼저 쓰이고 `line_budget: ` blocked, `over`에는 sqlite_tables만, 사람 grant 뒤 둘 다 상한에 더해짐), `TestLineBudgetRetryDropsEngineGrant`(engine note 뒤 retry → 다음 attempt는 새로 잰다). 기존 `TestLineBudgetBlocksBeforeGate`·`TestLineBudgetGrantCandidate`·`TestLineBudgetGrantMerged`는 넘치는 키를 `sqlite_tables`로 바꿔 유지한다. 변경 허용 경로: `core/engine/`, `core/store/`, `cmd/theora/`, `docs/core/design/`. touches: `core/engine/line_budget.go`, `core/engine/merge.go`, `core/engine/attempt.go`, `core/engine/line_packet.go`, `cmd/theora/console_log_summary.go`.

## 3. 단계를 넘는 성장을 카드로 알린다 (`growth-card`, production)

1. **단계.** engine 상수 `lineSteps = map[string]int{"core_lines": 5000, "core_package_lines": 2000, "cmd_theora_lines": 2000}`. 키의 단계값 = `floor(측정값 / step) * step`.
2. **착륙 때는 측정값만 적는다.** `integrationCandidate`가 push할 commit을 정할 때(2절-2의 merged 측정값, fast 경로는 candidate gate가 잰 후보 측정값; 재시작으로 메모리에 없으면 그 tree를 다시 잰다) 세 줄 수 키의 측정값과 가장 큰 패키지 이름을 `merge_validated` note(`main_merge.go:14`)의 새 필드 `measure: {core_lines, core_package_lines, cmd_theora_lines, package}`에 함께 적는다. 단계 비교는 여기서 하지 않는다. 측정값이 없으면(`MeasureLines == nil`) `measure`는 없다. `readMergeValidated`·`a.validated`가 이 필드를 그대로 나른다.
3. **발행은 착륙 순서대로 한 함수가 한다.** `publishLineSteps(ctx, runID, head)`: (a) store에서 아직 발행되지 않은 측정 — done이 아닌 Task(closed Goal의 Task도 포함한다; ack 유실 뒤 닫힌 Goal의 착륙도 발행해야 한다)의 run에 있는 `measure` 달린 `merge_validated` note 중 같은 `commit`의 (키가 있는) `line_step` note가 없고, 그 validation의 `events.seq`를 `validation_seq`로 적은 종결 note도 없는 것. 같은 commit의 validation note가 여럿이면(`finishPublished`가 다시 쓴다, `main_merge.go:28`) **가장 이른 seq 하나**만 (`GROUP BY commit`, `MIN(seq)`) — 을 그 seq 순으로 읽고, (b) `head`의 **first-parent 이력 전체**를 한 번 읽고(`Git` interface에 `FirstParents(ctx, head string) ([]string, error)`를 더한다; gitops는 `git rev-list --first-parent <head>`, 잘라 읽지 않는다 — main은 지금 first-parent 631 commit이라 한 번 읽는 비용이 작고, 잘린 목록의 부재는 미착륙의 근거가 못 된다. 가짜·계약 테스트에 더한다) 그 안에 `commit`이 있는 측정만 순서대로 발행한다 ( `IsAncestor`는 안 된다: push가 거부된 fast 경로 후보 C는 다음 integration 병합 M의 두 번째 부모가 되어(`core/gitops/integration.go:57`) 조상이지만 main의 tree였던 적이 없다): 키마다 `to = floor(lines/step)*step`, `from` = 그 키의 가장 최근 `line_step`의 `to`(없으면 `to`와 같다고 본다)를 구해 현재 run에 **commit당 note 하나** `{"line_step":{"commit","package","task":{"goal","id"},"keys":{<key>:{"lines","from","to"}}}}`를 쓴다 (`to == from`이어도 쓴다; 한 insert라 부분 발행이 없고 commit으로 중복을 막는다. `task`는 측정을 적은 validation note의 run이 속한 Task다). 호출하는 곳: push가 성공한 직후(`merge.go:108`)와 `finishPublished`가 이미 들어간 commit을 확인했을 때(`main_merge.go:19`), 그리고 `integrationCandidate`가 측정값을 적기 직전(그래야 앞선 착륙의 미발행 측정이 먼저 발행된다). push가 거부되거나 결과를 모르는 validation은 따로 표시하지 않는다: first-parent 이력에 없으면 발행되지 않고, 뒤에 같은 commit이 실제로 들어가면(거부 뒤 같은 후보 C의 재시도 성공, 또는 받아들여졌는데 exit code만 0이 아니었던 push) 그때 발행된다. 그 Task가 `done`이 되면 (a)에서 빠진다. **closed Goal의 validation**이 first-parent 전체에 없으면 그 validation을 종결한다: `{"line_step":{"commit","task","validation_seq":<그 validation note의 events.seq>,"keys":{}}}`(키 없음). 종결은 그 validation 하나에만 붙는다. closed Task가 `retry`로 다시 돌아(`transition_test.go:26`, 후보 재사용 `inherit.go:305`) 같은 commit을 새로 validation하면 seq가 새로워 다시 자격이 있고, 그 commit이 first-parent에 들어가면 발행된다. 그래서 (a)의 목록은 열린 Goal의 끝나지 않은 Task 것만 남는다. 확정된 착륙의 validation note는 앞선 착륙의 push 뒤에 쓰이므로 seq 순서가 착륙 순서다. 그래서 A(올림)가 note를 쓰기 전에 멈추고 B가 착륙하면 B가 A의 넘김을 먼저 발행하고 자기 것(내림)을 그 뒤에 발행한다; A가 재시작해 `finishPublished`를 지나면 A의 commit에 이미 `line_step`이 있어 아무것도 쓰지 않는다. 같은 commit의 Telegram 키는 하나, 카드는 키별 마지막 행이라 B의 내림이 이긴다.
4. **store.** `UnpublishedLineMeasures(ctx) ([]LineMeasure, error)`(3의 (a); `LineMeasure{Commit, Package string; Lines map[string]int; Task graph.TaskRef; EventSeq int64}`)와 `LineSteps(ctx) ([]LineStep, error)`: 모든 `line_step` note를 `events.seq` 오름차순으로 키마다 한 행씩 펼쳐서 (`json_extract(payload,'$.line_step')`가 있는 note 행, `maestro_status.go:21`과 같은 꼴; Task는 note의 `task`로 `tasks`에 이어 `seq`를 얻는다, 발행한 run의 Task가 아니다). 호출자가 고른다. 단계 note는 착륙마다 하나라 전부 읽어도 된다. `LineStep{Key, Package, Commit string; Lines, From, To int; At string; Task graph.TaskRef; TaskSeq int; EventSeq int64}`. `TaskSeq`는 `tasks.seq`이고 `EventSeq`는 note의 `events.seq`다. 새 표는 없다. **카드 상태**: 키마다 `to != from`인 마지막 행(전이)을 고르고, 그것이 `to > from`이면 카드가 있다. `to == from` 행(같은 단계 안의 착륙)은 카드를 바꾸지 않는다.
5. **받은편지함.** `consoleSnapshot`이 4의 카드 상태(키별 마지막 전이가 올라감)마다 행 `{kind:"structure", goal, task, seq: TaskSeq, task_title, title:"📐 구조 검토", text:"<package 또는 키 이름> <lines>줄 — <to> 단계를 넘음", at, url:"", run:0}`을 Maestro 행 뒤에 넣는다. 마지막 전이가 내려감이면 넣지 않는다. closed Goal의 Task여도 넣는다 (Task가 아니라 main의 상태다). `console.js` `paintInbox`의 `kinds`에 `structure:'📐 구조 검토'`를 더한다; 행에 `task`가 있으므로 제목은 지금 규칙대로 Task 라벨(`T-<seq> 제목`)이고 누르면 그 Task 상세가 열린다. 알림 종 개수·Telegram `/status`의 "받은편지함 n개"는 `consoleSnapshot`을 쓰므로 같이 맞는다.
6. **브리핑 packet.** 브리핑 Inbox는 `core/briefer/packet.go:45`의 `briefStatus`가 따로 만든다. 같은 카드 상태의 행을 `structure	<goal>/<task>	<text>` 한 줄로 Inbox에 더한다.
7. **Telegram.** `telegramCandidates`에 `LineSteps`의 **모든** `to > from` 행마다 키 `structure:<key>:<commit>`, 본문 `📐 구조 검토 <package 또는 키> <lines>줄 — <to> 단계를 넘음 (T-<TaskSeq>)`를 더한다 (보낸 것은 `HasTelegramMessage`가 거른다). 한 폴링 사이에 올라갔다 내려가거나 두 번 올라가도 올라간 행마다 한 번씩 보낸다. 연결 직후 seed(기존 대상은 기록만)·중복 방지는 기존 규칙 그대로.
8. **콘솔 설정 카드.** `/api/settings/budget`의 응답(`consoleBudget`, `console_settings.go:87-91`, `console_api.go:158`)에 줄 수 키마다 `next_step`(`floor(측정/step)*step + step`)을 더하고 `views.js:392`의 카드 행이 `다음 단계 <next_step>`를 덧붙인다. step 값은 engine 상수를 `engine.LineSteps`로 내보내 cmd가 읽는다. 그 밖은 그대로.

**완료 조건.** `TestLineStepNoteOnLanding`(step 2,000에서 첫 착륙 10,050 → note `from 10000 to 10000`(카드 없음); 다음 착륙 10,300 → `10000 → 10000`; 12,010 → `from 10000 to 12000`, 카드), `TestLineStepDownAfterShrink`(12,010 뒤 11,900 착륙 → `from 12000 to 10000`), `TestLineStepPushRejected`(fast 경로 후보 C 12,010이 push 거부 → 다음 반복에서 C를 두 번째 부모로 가진 병합 M 11,900이 성공 → M의 note만, C는 first-parent가 아니라 발행되지 않음, 올라감 카드 없음; 변형: C 거부 뒤 head가 그대로라 C 자체가 다시 push돼 성공 → C의 note 하나; 변형: push가 받아들여졌는데 exit code가 0이 아님 → 재시작 뒤 `finishPublished`에서 note 하나), `TestLineStepClosedGoalStillPublishes`(A 착륙 → ack 유실 → Goal close → B 착륙 때 A의 넘김이 발행되고(T-<A>) B의 카드 상태가 마지막), `TestLineStepPushAckLost`(push ack 유실 → 재시작 → `finishPublished` 경로에서 note 하나; 이미 썼으면 두 번째는 없다), `TestLineStepLateRestartKeepsNewer`(기준선 10,000, A가 12,010으로 착륙하고 발행 전 중단 → B가 11,900으로 착륙 → B의 발행이 A의 `10000→12000`을 먼저(`task`는 A), 자기 `12000→10000`을 뒤에 쓴다 → 카드 없음, Telegram은 A의 넘김 한 번에 T-<A>; A 재시작으로 validation note가 다시 쓰여도 commit당 하나만 읽어 `finishPublished`에서 아무것도 쓰지 않음), `TestLineStepSameBandKeepsCard`(`10000→12000` 뒤 12,050 착륙 → `12000→12000` 행 → 카드·브리핑 행 유지; 11,900 착륙 → 카드 사라짐), `TestLineStepsQuery`(모든 행이 seq 순, 키별로 펼침, Task는 note의 `task`, `TaskSeq`≠`EventSeq`인 값으로), `TestUnpublishedLineMeasuresQuery`(done Task 제외, closed Goal 포함; 키가 있는 line_step은 그 commit 전체를 제외하고, 키 없는 종결 note는 그 `validation_seq` 하나만 제외해 같은 commit의 더 새로운 validation은 남는다; 제외한 뒤 같은 commit의 validation note 둘 → 이른 것 하나), `TestLineStepRetiresClosedValidations`(closed Goal의 미착륙 validation 셋과 착륙했으나 ack 유실된 하나(first-parent 깊숙이, 그 뒤 설계 commit 여럿) → 한 번의 발행에서 셋은 키 없는 종결, 하나는 발행; 다음 발행의 미발행 목록은 비어 있고 `FirstParents` 호출은 한 번), `TestLineStepRetryAfterRetire`(C 거부 → Goal close → 다른 발행 pass가 C의 validation을 종결 → retry로 같은 C를 다시 validation·push 성공 → C의 넘김이 한 번 발행), gitops `TestFirstParents`와 가짜 계약 시나리오, `TestConsoleSnapshotStructureInbox`(`to > from` 행만, 내려간 키는 빠짐, `kind`·`seq`·문구), `TestConsoleStructureKindLabel`(`console.js`의 `kinds`에 `structure`), `TestBriefInboxStructure`(packet Inbox에 행, 내려가면 빠짐), `TestTelegramNotifiesStructurePerCrossing`(같은 commit 두 번 폴링 → 한 번; 한 폴링 사이에 올림·내림·올림 세 note → 올라간 둘 모두 전송; seed는 기록만), `TestConsoleSettingsNextStep`. 변경 허용 경로: `core/engine/`, `core/store/`, `core/gitops/`, `core/briefer/`, `cmd/theora/`, `docs/core/design/`. touches: `core/gitops/`, `core/engine/types.go`, `core/engine/merge.go`, `core/engine/line_merge.go`, `core/engine/main_merge.go`, `core/store/line_budget.go`, `core/briefer/packet.go`, `cmd/theora/console_snapshot.go`, `cmd/theora/console_settings.go`, `cmd/theora/console/console.js`, `cmd/theora/console/views.js`, `cmd/theora/telegram_notices.go`. deps: `auto-grant`.

## 4. 문서와 역할 계약 (`line-docs`, docs)

1. `docs/core/design/03-budgets.md` §3.1: "Maestro가 늘어난 코드를 보고 승인하면" → "줄 수 키는 엔진이 승인해 기록하고, 표·패키지 수는 Maestro가 본다". 단계와 카드 한 문단 (3절 요약, 상수 값).
2. `docs/core/design/17-05-maestro.md` §17.5 (b): 대상을 `sqlite_tables`·`core_packages` 초과로 좁힌다 (승인 기준은 "새 표·패키지가 Goal 설계에 있고 기존 것으로 대신할 수 없다"). 줄 수 diff 읽기 문장을 지운다. `grant_budget` 표의 설명도 같이.
3. `roles/maestro/agent.md` (b): 같은 변경 (영문). `roles/implementer/agent.md:41`("Maestro decides whether to approve the increase" → 엔진이 줄 수는 기록하고 표·패키지는 Maestro), `roles/reviewer/agent.md:47`("Maestro approves budgets" → 같은 구분), `roles/designer/agent.md`의 `theora.budget.json` 문장(승인 주체 언급이 있으면 같은 구분)을 고친다. 역할 계약의 단어 목록 테스트(`core/agent/packet_test.go`·`roles` 검사)가 이 문장을 보면 같이 맞춘다.
4. `docs/design/line-budget.md` §0 결정 끝에 "2026-10-14 line-auto-grant가 줄 수 키의 Maestro 판정을 엔진 승인으로 바꿨다" 한 줄.
5. `docs/core/design/17-11-console.md` 받은편지함 문단에 `structure` 행 한 문장.

**완료 조건.** 문서 diff. `core/policy` 문서 검사와 역할 계약 테스트 통과. 변경 허용 경로: `docs/core/design/`, `docs/design/line-budget.md`, `roles/`, `core/agent/packet_test.go`. touches: `docs/core/design/03-budgets.md`, `docs/core/design/17-05-maestro.md`, `docs/core/design/17-11-console.md`, `docs/design/line-budget.md`, `roles/maestro/agent.md`, `roles/implementer/agent.md`, `roles/reviewer/agent.md`, `roles/designer/agent.md`, `core/agent/packet_test.go`. deps: `auto-grant`, `growth-card`.

## 5. 하지 않는 것

- 구조 개선 Goal의 자동 등록. 카드는 신호이고 설계는 사용자 세션이 쓴다.
- 단계값의 설정화. 상수가 맞지 않으면 Task 하나로 바꾼다.
- 카드 닫기 버튼. 측정값이 단계 아래로 내려가면 사라진다.
- 줄 수 상한 자체의 삭제. 측정·상한 파일·Budget commit은 성장 기록으로 남긴다.
