# 언어 파일 잠금을 바꾸는 영역 파일로 좁힌다 (lang-touches)

번역 문구를 바꾸는 Task가 `core/lang/` 폴더 전체가 아니라 실제로 바꾸는 영역 파일만 touches에 적는다. 다른 영역의 문구를 바꾸는 Task끼리는 파일 대기 없이 함께 돈다.

## 0. 결과

**요청.**
- 사용자는 2026-10-27 보드의 `파일 대기`가 많은 것을 보고 "나눌때가 된걸까? 아니면 태스크가 어쩌다보니 같은 파일을 터치해야만 하는 것들이었던 걸까?"라고 물었다.
- 원인 설명(§1)을 들은 뒤 사용자가 요청했다: "core/lang/ 폴더 통째 선언을 파일 단위 선언으로 바꾸는 draft를 만들어줘".

**사람이 정한 것.**
- 언어 파일 잠금은 폴더 전체가 아니라 파일 단위로 선언한다.

**설계자가 정한 기본값.** 사용자가 바꾸라고 하면 고친다.
- 좁히는 것은 touches(스케줄 잠금)뿐이다. allowed(변경 허락)는 `core/lang/` 그대로 둔다. 구현자가 spec과 다른 영역 파일에 문구를 넣어도 막히지 않고, 리뷰 패킷에는 `# Changes outside declared touches`로 보인다. 리뷰어 계약상 이것은 스케줄 정보이고 권한 위반이 아니다. 그렇게 겹친 파일은 DESIGN §4.8 충돌 round가 푼다.
- 적을 영역 파일은 Task가 실제로 바꾸는 키로 정한다. 기존 문구를 고치거나 지우면 그 키가 지금 들어 있는 영역 파일이고, 새 문구는 설계자가 기능 문맥을 보고 고른 영역 하나다. 여러 영역이면 그 합집합이다. 설계의 Task 단락이 영역 이름을 적는다. 소스 파일 단위로 영역을 정하지 않는다. 한 소스 파일의 문구가 여러 영역에 흩어져 있기 때문이다(§1-2).
- 펼친 경로를 더해 Task의 touches가 등록 상한 50개를 넘으면 그 Task만 `core/lang/`을 적는다. 상한 안에서는 늘 파일로 적는다. 폴더 선언의 기준은 이 상한 하나다.
- 엔진·등록 검사는 바꾸지 않는다. `core/graph`의 touches 검사는 모든 대상 프로젝트에 쓰이며 `core/lang`을 모른다. 폴더 선언을 거부하는 특수 분기를 넣으면 상한을 넘는 Task가 등록되지 않는다.

**결과(관찰할 수 있는 상태).**
1. 이 Goal이 착륙한 뒤 사람·역할이 쓰는 Task 카드(운영자 draft, designer 초안, Maestro `add_goal`·`update_goal`)에서, 번역을 바꾸는 Task의 touches는 `core/lang/<언어>/<영역>.json`을 `ko`를 뺀 언어마다 적는다. `core/lang/`은 펼치면 50개를 넘는 Task에만 남는다. 엔진이 경로를 합치거나 물려받는 카드(goal-review의 `GoalReviewPaths`, 착륙 확인 수정 Goal, 되돌리기 Goal, 비교 Task)는 원 카드를 따르며, `GoalReviewPaths`는 상한 때문에 접두 경로로 줄일 수 있다. 이 결과의 대상이 아니다.
2. 운영자 Goal 체크리스트(OPERATOR-BRIEF §2)와 designer의 Theora 계약(`roles/designer/theora.md`)이 이 규칙을 적는다. design review(REVIEW-PROTOCOL §0, 리뷰어는 OPERATOR-BRIEF §2를 적용한다)와 Maestro의 `update_goal`(전에 OPERATOR-BRIEF §2를 읽는다)도 같은 문장을 따른다. Maestro 경로 승인은 요청 경로를 allowed에, 그 아래에서 바꿀 파일을 touches에 더한다(`roles/maestro/agent.md`, DESIGN §12.4).
3. 다른 영역의 문구를 바꾸는 두 Task(예: `chat`과 `board`만 바꾸는 Task)는 언어 파일 때문에 서로를 `파일 대기`로 기다리지 않는다.

**확인 방법.**
- 리뷰 전(구현자, attempt worktree, 후보 gate의 `checks`): `TestRoleFiles`가 두 파일에 새 문장이 있는지 확인한다. 기존 역할 계약 문구 검사와 같은 방식이다.
- 착륙 뒤(설계자): 착륙 뒤 등록한 Goal의 ready·pending Task 가운데 touches에 `core/lang/`이 있는 것을 DB에서 세고, 각각이 영역 파일로 펼치면 50개를 넘는 Task인지 본다 → 결과 1. 그 시각 running·ready Task의 touches로 막는 관계를 다시 계산해(§1-3과 같은 방법), `core/lang/` 아래에서 겹친 관계가 같은 영역 파일이거나 `core/lang/`을 적은 Task와 겹친 경우뿐인지 본다 → 결과 3.

## 1. 빈틈

1-1. 언어 표 하나를 바꾸면 같은 이름의 파일 4개가 바뀐다.
- `core/lang/tables.go`의 `table`은 `<code>/*.json`을 모두 읽어 한 표로 합친다. 영역 파일(`api`·`base`·`board`·`branch`·`chat`·`cli`·`detail`·`git`·`log`·`notice`·`settings`·`talk`·`theme`)의 구분은 조회에 영향이 없고 파일을 나누는 용도일 뿐이다.
- DESIGN §18.2는 콘솔 `t('…')`와 Go `lang.Text`·`lang.All`의 리터럴 id가 `ko`를 뺀 모든 지원 언어 표에 있어야 한다고 정한다. 그래서 영역 하나를 바꾸면 `en`·`ja`·`zh-Hans`·`zh-Hant`의 같은 이름 파일 4개가 함께 바뀐다.
- touches는 접두 경로만 받고 glob을 받지 않는다(`core/graph/spec.go`의 Task 검증, `roles/designer/skills/draft.md`). 영역 하나를 적으려면 경로 4개를 적어야 한다.

1-2. 언어 파일을 적는 법이 없어 폴더 전체로 선언한다.
- 2026-10-27 프로젝트 DB 측정(`goals.seq >= 380`): goal-review가 아닌 Task 122개 중 폴더 touches는 `core/lang/` 하나뿐이고 11개 Task가 썼다. 다른 폴더는 모두 파일 단위로 적었다.
- 같은 시각 열린(running·ready·pending) 일반 Task 가운데 `core/lang/`을 적은 것은 9개(goal-review를 넣으면 12개)다. 설계에 영역 파일을 적은 것은 G-420 `handover-autosend`(`core/lang/*/chat.json`·`core/lang/*/notice.json`)와 G-428 `task-mcp`(`chat`)뿐인데, 둘 다 Task 카드에는 `core/lang/`을 적었다. 영역을 알아도 4개 경로로 펼쳐 적는 규칙이 없다.
- 영역은 소스 파일 단위로 정해지지 않는다. `cmd/theora/console/views.js.d/34-accounts.js`의 `retroStartDialog`는 `chat.json`과 `log.json`의 문구를, 같은 파일의 `telegramState`는 `settings.json` 문구를 쓴다. `core/engine/design_review_answer.go`도 `talk.json`과 `notice.json` 문구를 함께 쓴다.
- 기존 규칙은 일반 문장뿐이다. OPERATOR-BRIEF §2는 "`touches`는 파일 단위로 좁혀 병렬을 살린다"고 적고, `draft.md`는 "touches names actual production files"라고 적는다. 한 변경이 여러 언어 파일로 퍼지는 경우의 적는 법이 없다.

1-3. 대기 측정(2026-10-27, 운영 세션이 DB의 running·ready Task touches로 다시 계산, `docs/` 공유 경로 제외).
- running은 G-420 `auto-tell`, G-431 `wiki-publish`, G-438 `thin-icons`다. 대기 Task 5개와 막는 관계 6개가 있다.
- G-413 `judge-card` ← G-420: `core/lang/`만 겹친다.
- G-414 `roles-empty` ← G-420: `core/lang/`. 또 ← G-431: `core/engine/types.go`.
- G-428 `task-mcp-run` ← G-420: `core/lang/`, `core/engine/designer.go`, `cmd/theora/contracts_test.go`.
- G-436 `served-record` ← G-420: `core/lang/`, `cmd/theora/contracts_test.go`.
- G-432 `grade-run` ← G-431: `core/engine/scheduler.go`, `core/engine/types.go`.
- 그래서 `core/lang/`은 관계 4개에 들어 있고, 그것만으로 막힌 것은 G-413 하나다. 나머지는 실제 파일 겹침이 함께 있어, 언어 선언을 좁혀도 그 겹침 때문에 기다린다. 사용자가 본 보드 화면의 행은 그 시각 snapshot이 없어 이 측정과 1:1로 맞추지 않는다.

## 2. 규칙 문장

2-1. `docs/core/OPERATOR-BRIEF.md` §2의 **touches** 항목 끝에 더한다.
- 문장: "언어 표는 Task가 바꾸는 영역 파일을 `ko`를 뺀 언어 디렉터리마다 적는다(예: `core/lang/en/chat.json`·`core/lang/ja/chat.json`·`core/lang/zh-Hans/chat.json`·`core/lang/zh-Hant/chat.json`). 영역 파일은 고치거나 지우는 키가 지금 들어 있는 파일과, 새 키를 넣으려고 설계에서 고른 영역 하나다. 설계의 Task 단락에 그 영역을 적는다."
- 이어서: "펼친 경로를 더해 touches가 50개를 넘을 때만 `core/lang/`을 적는다. allowed는 `core/lang/`으로 둔다."
- 예시의 언어 목록은 예시일 뿐이다. 규칙은 "`ko`를 뺀 언어 디렉터리마다"이므로 언어가 늘어도 문장을 고치지 않는다.
- 리뷰어는 `roles/reviewer/theora.md`로 §2를 적용하므로 리뷰어 파일과 designer skill(`draft.md`·`sketch-review.md`, 모든 프로젝트용 일반 규칙)에는 문장을 되풀이하지 않는다. Maestro는 §2-4에서 따로 고친다.

2-2. `roles/designer/theora.md`에 같은 뜻의 영어 문단 하나를 더한다.
- 문장: "Language tables: list each area file a Task changes as `core/lang/<code>/<area>.json` in touches for every language directory except `ko`. The area files are those that now hold the keys the Task edits or deletes, plus the one area chosen in the design for its new keys; name the areas in the Task paragraph. List `core/lang/` only when the expanded paths would push touches over 50. Keep `core/lang/` in allowed."
- designer는 OPERATOR-BRIEF를 읽지 않으므로 자기 계약에 직접 적는다.

2-3. `core/agent/contract_role_files_test.go`의 `TestRoleFiles` 문구 표에서 `roles/designer/theora.md` 항목과 `docs/core/OPERATOR-BRIEF.md` 항목에 위 문장의 핵심 구절을 하나씩 더한다(예: "List `core/lang/` only when the expanded paths would push touches over 50.", "펼친 경로를 더해 touches가 50개를 넘을 때만 `core/lang/`을 적는다."). §2-4의 Maestro 문장도 `maestroFileTexts`의 기존 구절을 새 구절로 바꾼다.

2-4. Maestro 경로 승인은 요청 경로를 allowed와 touches 양쪽에 그대로 더한다.
- 지금 문장: `roles/maestro/agent.md`의 "For (a) and (d), add the requested paths to both allowed and touches with update_goal, then answer", DESIGN §12.4(`docs/core/design/12-roles.md`)의 "승인할 경로는 `update_goal`로 allowed·touches에 더한 뒤 answer하며". 구현자가 `core/lang/`을 요청하면 이 문장이 폴더를 touches에 넣는다. Maestro가 OPERATOR-BRIEF §2를 읽어도 자기 계약의 이 지시와 충돌한다.
- 원인은 "승인한 권한 범위 = 잠글 범위"라는 가정이다. allowed는 변경 허락이고 touches는 실제로 바꿀 파일의 스케줄 잠금이라 둘은 다를 수 있다. 이 가정은 언어 표만이 아니라 폴더 경로 승인 전체에 걸린다.
- 바꾸는 문장(Maestro, 모든 프로젝트용): "For (a) and (d), add the requested paths to allowed and, to touches, the files under them that the Task will change (a requested file is both), with update_goal, then answer". 같은 문단의 "Record path approvals in the registered Task's allowed and touches"는 그대로 둔다.
- DESIGN §12.4: "승인할 경로는 `update_goal`로 allowed에, 그 아래에서 Task가 바꿀 파일은 touches에 더한 뒤 answer하며"로 바꾼다. 언어 표의 언어별 펼침은 OPERATOR-BRIEF §2의 문장을 따른다(Maestro는 `add_goal`·`update_goal` 전에 §2를 적용한다).

## 3. 문서

- DESIGN은 §12.4의 Maestro 경로 승인 문장 하나만 바꾼다(§2-4). 언어 표 touches를 적는 법은 엔진 동작이 아니라 Goal 작성 규칙이며, 그 정본은 OPERATOR-BRIEF §2와 designer 계약이다.
- TESTS.md는 바꾸지 않는다. 기존 `TestRoleFiles`의 표에 구절만 더하거나 바꾼다.

## 4. 경계와 실패

- 구현자가 spec과 다른 영역 파일에 문구를 넣으면 그 파일은 잠기지 않은 채 바뀐다. 다른 Task가 같은 파일을 동시에 바꾸면 병합 때 충돌 round(DESIGN §4.8)가 푼다. 영역을 정하는 규칙(§2-1)이 이런 경우를 줄인다.
- 50개를 넘어 `core/lang/`을 적은 Task는 지금처럼 다른 번역 Task를 모두 기다리게 한다. 상한을 넘을 만큼 큰 Task라는 뜻이므로 OPERATOR-BRIEF §2의 크기 규칙(한 Task 약 300줄)으로 나눌 대상인지 함께 본다.
- 같은 영역 파일을 바꾸는 두 Task는 지금처럼 서로 기다린다. 영역 파일은 키를 정렬하지 않으므로 같은 파일 끝에 덧붙이는 두 변경은 실제로 충돌한다. 기다리는 것이 맞다.

## 5. 제외

- `core/lang/`을 공유 경로(`limits.shared_paths`, 기본 `docs/`)에 넣는 방법: 잠금이 아예 없어진다. 같은 영역 파일 끝에 덧붙이는 변경이 늘 충돌하므로, 기다림이 충돌 round 비용으로 바뀔 뿐이다.
- touches에 `*` 경로(`core/lang/*/chat.json`) 지원: 모든 프로젝트에 쓰이는 `core/graph`의 경로 비교에 glob을 더해야 한다. 경로 4개를 적는 것으로 같은 효과를 얻는다.
- 언어 표를 영역당 파일 하나(모든 언어를 한 파일에)로 바꾸는 방법: DESIGN §11.6의 "언어 추가 = 디렉터리 추가" 결정을 바꾼다.
- 엔진 중앙 파일(`core/engine/types.go`·`scheduler.go`)과 `cmd/theora/contracts_test.go`의 겹침: 실제로 같은 파일을 고치는 겹침이라 이 Goal과 원인이 다르다.

## 6. 운영자가 할 일(착륙 뒤, 사용자 결정)

- 지금 열린 Task의 touches는 이 Goal과 함께 바뀌지 않는다. 등록된 카드이므로 사용자가 원하면 운영자가 `theora goal update`로 좁힌다.
- 아래 목록은 2026-10-27 측정값이다. 실행할 때 DB를 다시 세어 그때 ready·pending인 Task만 바꾸고, running이 된 Task는 건너뛴다.
- 대상(2026-10-27 측정, ready·pending 일반 Task 8개): G-413 `judge-card`, G-414 `roles-empty`, G-416 `gh-guide`, G-423 `name-display`, G-428 `task-mcp-run`, G-429 `terms-display`, G-430 `review-display`, G-436 `served-record`. running인 G-420 `auto-tell`은 바꾸지 않는다.
- 절차는 Task마다 같다. 설계와 spec에서 고치거나 지우는 키를 찾아 그 키가 든 영역 파일을, 새 키는 기능 문맥으로 영역 하나를 골라(§2-1), `ko`를 뺀 언어마다 적는다. 펼친 결과가 50개를 넘는 Task만 `core/lang/`을 남긴다. G-429·G-430도 같은 절차로 판정하며 미리 예외로 두지 않는다.
- goal-review Task는 자동으로 다시 계산되지 않는다. `core/store/goal_update.go`의 `extendGoalReview`는 Task를 더할 때만 `GoalReviewPaths`로 합집합을 새로 만들고, 리뷰 중 축소(`core/engine/goal_review.go` → `SetGoalReviewTouches` → `graph.ReviewTouches`)는 리뷰 결과에 수정 지적이 있을 때 그 지적 파일로만 좁힌다. 그래서 같은 `goal update`에서 그 Goal의 pending goal-review touches 가운데 `core/lang/` 항목 하나만, 좁힌 카드들의 언어 파일 경로 합집합으로 바꾼다. goal-review의 다른 touches와 allowed는 그대로 둔다. goal-review allowed에는 `core/lang/`이 남아 있으므로 바꾼 touches가 `validateAllowed`를 통과한다. touches 전체를 `GoalReviewPaths` 결과로 갈아 끼우지 않는다. 경로 확장으로 일반 카드와 goal-review의 allowed가 이미 달라진 Goal(예: G-414의 `cmd/theora/account_*` 네 파일)에서 `touches_outside_allowed`로 거절되기 때문이다. 바꾼 결과가 50개를 넘으면 그 goal-review는 `core/lang/`을 남긴다.

## 7. Task

`lang-touch-rule` — 언어 표 touches를 영역 파일로 적는 규칙을 계약에 넣는다
- 선행: 없음.
- 읽을 것: 이 설계 §0~5, OPERATOR-BRIEF §2, `roles/designer/theora.md`, `roles/maestro/agent.md`의 경로 확장 문단, DESIGN §12.4, §3.3.
- 완료 조건: §2-1·§2-2·§2-4의 문장과 §2-3의 `TestRoleFiles` 구절.
- 리뷰 전 필수 검사: `go test ./core/agent -run '^TestRoleFiles$' -count=1`.
- 변경 허용 경로: `docs/core/OPERATOR-BRIEF.md`, `roles/designer/theora.md`, `roles/maestro/agent.md`, `docs/core/design/12-roles.md`, `core/agent/contract_role_files_test.go`.
