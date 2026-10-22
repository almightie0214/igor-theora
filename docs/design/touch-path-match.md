# 파일 대기가 실제로 같은 파일을 고칠 때만 걸린다 (touch-path-match)

_revision 3 (2026-10-23): r2 지적 반영 — 공통 정규화에 끝 `/` 무시를 넣어 권한(allowed `core/`가 `corex/`)을 넓힐 수 있었다. 정규화는 그대로 두고 경로 포함 비교 안에서만 끝 `/`를 뗀다. 운영 보정이 엔진 규칙·goal update 제약과 따로 놀았다. 엔진의 `ReviewTouches` 규칙을 그대로 쓰고 닫힌 Goal을 뺀다._

_revision 2 (2026-10-23): r1 지적 1~4의 공통 원인 — 잠금 목록(touches)과 권한 목록(allowed·lane paths)을 한 비교 함수로 다뤘고, 초안은 그 함수 하나의 동작만 바꿨다. 경로 관계 두 가지(경로 포함, 이름 접두)를 정의하고 호출자마다 어느 관계인지 정한다. 루트·shared 방향은 경로 포함 정의에 들어간다. 지적 5 — 운영 보정을 착륙 뒤 엔진 교체 시점의 재조회 절차로 바꾼다._

## 0. 결과

사용자 요청(2026-10-23): 콘솔 보드에 `파일 대기`가 많이 보여 "터치 정확한가?"를 확인했다. 실행 중 Task의 touches는 실제 변경과 맞았지만, 대기의 상당수는 세 원인에서 나왔다. "세 원인(접두 비교, 없는 파일 경로, 50개 초과 디렉터리 축약)을 고치는 엔진 Goal 초안을 써 줘."

- touches끼리의 겹침(스케줄 잠금)은 **경로 포함**으로 판정한다. `a/b.js`는 `a/b.js`와 `a/b.js/…`와만 겹치고 `a/b.js.d/x.js`·`a/b.jsx`와는 겹치지 않는다. `a/`와 `a`는 같은 디렉터리이고, 루트(`.`)는 모든 경로를 포함한다. 그래서 분할로 없어진 파일 경로(`cmd/theora/console/console.js`)가 새 조각 디렉터리(`console.js.d/`) 전체를 잠그지 않는다.
- 권한 목록(allowed, implementer lane paths)은 지금처럼 **이름 접두**다. 열린 Task들이 `cmd/theora/console_route_` 같은 이름 접두로 파일 묶음을 허용하고, lane paths는 그 lane의 allowed가 된다. touches ⊆ allowed 검사, 쓰기 허용, lane 겹침·잠금, 설계 리뷰의 관련 Task 판정은 지금 동작 그대로다.
- `goal-review`의 리뷰가 지적으로 끝나 fix round로 들어가면, 그 Task의 touches는 **지적(findings)이 가리키는 파일**이 된다(현재 allowed 안의 것만, 정렬·중복 제거). Goal 전체 변경 파일을 잠그지 않는다. fix round가 고칠 범위를 정하는 것은 지적이기 때문이다. 그래서 변경 파일이 수백 개인 Goal(code-comments 401개)도 지적 파일 몇 개만 잠그고, 50개를 넘어 디렉터리 합집합으로 되돌아가는 일이 사라진다.
- 거른 지적 파일이 없거나 50개를 넘으면 지금처럼 저장된 touches를 그대로 둔다.
- fix가 지적 파일 밖이면서 allowed 안인 파일을 고치는 것은 지금처럼 허용한다(touches는 스케줄 선언). 다른 Task와 같은 줄이 겹치면 병합 때 이 Task의 충돌 round가 푼다.
- 확인:
  1. `go test ./core/graph -run '^Test(TaskReadiness|GoalReviewTask)$' -count=1` exit 0. touches 겹침: `a/b.js`↔`a/b.js.d/x.js` 안 겹침, `a/b.js`↔`a/b.jsx` 안 겹침, `a/b.js`↔`a/b.js` 겹침, `a/`↔`a/x` 겹침, `a`↔`a/x` 겹침, `.`↔`core/x.go` 겹침(기존 root 사례 유지), 대소문자·`\` 정규화 유지. shared 제외: shared `core/shared/`일 때 touch `core/shared/x.go`는 빠지고 touch `core/`는 남아 `core/private/x.go`를 가진 Task를 막는다. 이름 접두 관계: allowed `a/foo_`는 `a/foo_bar.go`를 포함하고, allowed `core/`는 `corex/file.go`를 포함하지 않으며(끝 `/` 보존), 이름 접두 겹침은 `a/b.js`↔`a/b.js.d/x.js`를 겹침으로 본다. touches `core/`↔`core`는 겹침이다. 지적 파일로 touches를 만들 때 allowed 밖·빈 파일을 빼고 비거나 50개를 넘으면 빈 목록이다.
  2. `go test ./core/engine -run '^Test(GoalReview|Lanes)$' -count=1` exit 0. (가) 두 Task Goal에서 바뀐 파일이 `a/x.go`·`a/y.go`이고 리뷰 지적이 `a/x.go` 하나로 끝나면 `goal-review` touches가 `["a/x.go"]`이고, fix round 동안 `a/y.go`만 가진 다른 Goal Task가 admission된다. (나) 엔진을 같은 저장소로 다시 만든 뒤에도 같다. `TestLanes`는 lane 동작이 바뀌지 않았음을 확인하는 회귀 실행이다.
  3. 전체 검사는 gate가 한다.
- 착륙 뒤 운영 확인: `.theora/data/core.sqlite3`를 읽기 전용으로 열어 열린 Task 쌍의 파일 대기를 새 규칙으로 다시 계산하고, `console.js`류 옛 경로로 생긴 대기가 사라졌는지 본다.

## 1. 부족한 것

근거는 파일과 함수·타입 이름으로만 댄다.

1. `core/graph/ready.go`의 `TouchesOverlap` — `normalizedPrefix`로 정규화한 두 문자열을 `strings.HasPrefix`로 양방향 비교한다. 경로 경계를 보지 않아 파일 `console.js`가 `console.js.d/40-accounts.js`의 접두가 된다. 이 함수가 잠금(touches)과 권한(lane paths, 설계 리뷰의 touches+allowed 묶음) 양쪽에 쓰여, 한 규칙으로 두 의미를 맡고 있다. 잠금 쪽 호출자: `TouchesBlock`(`Startable`·`TouchWaits`·`core/store/retro_tasks.go`), `core/engine/stages.go`의 선언 밖 변경 표시. 권한 쪽 호출자: `core/engine/lanes.go`의 `checkLanes`, `core/engine/design_review.go`의 `designReviewTask`. → Task 1.
2. `core/graph/ready.go`의 `exclusiveTouches` — shared 접두가 touch를 문자열 접두로 포함하는지 본다. 잠금 쪽이므로 경로 포함(shared → touch 한 방향)이어야 한다. → Task 1.
3. `core/graph/spec.go`의 `CoversPath` — allowed·lane 쓰기 허용·lane 잠금(`lockedLane`, `laneSpec`의 `Locked`, `fillAllowed`)이 쓰는 이름 접두 포함이다. 권한 쪽이므로 바꾸지 않는다. → 변경 없음, 근거.
4. `core/engine/goal_review.go`의 `finishGoalReview` — 지적으로 끝나면 `goalReviewPacket`이 돌려준 Goal 전체 변경 파일을 `Store.SetGoalReviewTouches`에 넘긴다. `graph.ReviewTouches`는 50개를 넘으면 빈 목록을 돌려 저장된 등록 합집합이 남는다. 등록 합집합은 `GoalReviewPaths`가 50개를 넘을 때 디렉터리로 줄인 것이라(code-comments: `cmd/theora/`·`core/engine/` 등 17개) fix round가 사실상 전역 잠금이 된다. 실제 fix 범위는 `goalReviewResult.Findings`의 `File`에 이미 있다. → Task 1.
5. 없는 파일 경로 자체는 엔진이 막을 수 없다. 새 파일을 만드는 Task는 아직 없는 경로를 touches에 적는다. 1을 고치면 없어진 경로는 아무것과도 겹치지 않고, 4를 고치면 goal-review는 등록 합집합으로 잠그지 않는다. 열린 일반 Task가 옛 경로를 touches로 가진 경우와 이 Goal 전에 fix round로 들어간 goal-review는 착륙 뒤 운영 단계(§2 끝)로 고친다. → 운영 단계, 엔진 변경 없음.
6. DESIGN §4 touches 판정 단락은 "양방향 접두 일치", §4.9는 "실제로 바뀐 파일 목록", §10.3은 touches를 "상대 경로 접두"로 적는다. → Task 1.

## 2. 설계

**두 관계.** `core/graph`에 경로 관계를 둘로 둔다. 둘 다 지금 정규화(`normalizedPrefix`: `\`→`/`, 소문자, clean, 끝 `/` 보존)를 그대로 거친다. 정규화는 바꾸지 않는다.
- 경로 포함(잠금용): 정규화 결과에서 끝 `/`를 이 비교 안에서만 뗀다. 부모가 루트(빈 문자열)이면 모든 경로를 포함한다. 아니면 자식이 부모와 같거나 부모 + `/`로 시작할 때 포함이다. `TouchesOverlap(a, b)`는 어느 쪽이든 경로 포함이 있으면 겹침이다. 빈 목록이면 겹침(혼자 실행)인 규칙은 그대로다. `exclusiveTouches`는 shared 항목이 touch를 경로 포함할 때만 그 touch를 뺀다(한 방향). `docs/`는 지금과 결과가 같다.
- 이름 접두(권한용): 지금의 문자열 접두다. `CoversPath`(한 방향)는 그대로다. 지금 `TouchesOverlap`의 양방향 문자열 접두 비교는 이름을 바꿔 권한 쪽 양방향 판정으로 남긴다(예: `PrefixesOverlap`).

**호출자.** 잠금 쪽 `TouchesBlock`·`stages.go`의 선언 밖 변경 표시는 새 `TouchesOverlap`을 쓴다(코드 변경 없음). 권한 쪽 `checkLanes`·`designReviewTask`는 이름 접두 양방향 판정으로 바꿔 지금 동작을 유지한다. `lockedLane`·`laneSpec`·`fillAllowed`·`validateAllowed`·`checkUpdatedPaths`·`submit_scope.go`·`ReviewTouches`는 `CoversPath` 그대로다.

**지적 파일로 fix round 잠금.** `finishGoalReview`는 지적일 때 `review.Findings`의 `File` 목록을 `SetGoalReviewTouches`에 넘긴다. `goalReviewPacket`이 변경 파일 목록을 돌려주던 반환값과 `runGoalReview`의 전달은 지운다. `SetGoalReviewTouches`·`ReviewTouches`(한 쓰기 transaction에서 현재 status·allowed로 거르기, 비거나 50개 초과면 유지)는 그대로 쓴다.

**하지 않는 것.** allowed·lane paths 문법이나 의미 변경. 등록 때 합집합·디렉터리 축약(`WithGoalReview`·`GoalReviewPaths`) 변경 — 리뷰 단계는 잠그지 않고 fix round는 지적 파일로 바뀌므로, 등록 합집합은 거른 지적 파일이 비거나 50개를 넘는 경우에만 잠금에 남는다. 없는 경로 거부. done Task touches 갱신. 리뷰 단계 잠금.

**착륙 뒤 운영 단계(엔진 코드 없음).** 이 Goal이 착륙하고 엔진이 새 코드로 교체된 뒤, 운영 세션이 core DB를 읽기 전용으로 다시 조회해 그 시점의 대상을 모두 고친다. 특정 Task 번호로 대상을 미리 고정하지 않는다. 교체 전 옛 엔진이 끝낸 리뷰도 이때 잡힌다.
대상은 닫히지 않은 Goal의 done이 아닌 Task만이다(닫힌 Goal은 `goal update`가 거부한다).
1. 대상 A: `goal-review` 중 마지막 `goal_review` run 결과가 `needs: fix`인 것. 그 run의 지적 파일을 엔진과 같은 규칙(`graph.ReviewTouches`: 현재 allowed 안, 정렬·중복 제거, 결과 1~50개)으로 걸러 touches로 `goal update`한다. 결과가 비거나 50개를 넘으면, 또는 이미 touches와 같으면 바꾸지 않고 사유를 기록한다.
2. 대상 B: 일반 Task 중 touches에 main에 없는 경로가 있고, 그 경로 + `.d/`가 main에 디렉터리로 있는 것(분할로 없어진 묶음 파일). 그 항목을 `.d/` 디렉터리로 1:1 바꿔 `goal update`한다(개수 불변, allowed 이름 접두 안). allowed는 바꾸지 않는다.
3. 다시 조회해 저장값이 바뀌었는지 확인하고 대상·결과·건너뛴 사유 원문을 `.theora/` 아래에 남긴다.

## 3. Task

**`touch-path-match` — touches 겹침을 경로 포함으로 판정하고 Goal 리뷰 fix round를 지적 파일로 잠근다** — §0 결과·확인 1~2, §1의 1·2·4·6, §2.

- `core/graph/ready.go`: 경로 포함 관계, 새 `TouchesOverlap`, `exclusiveTouches`(shared → touch 한 방향), 지금 비교를 옮긴 이름 접두 양방향 판정. `core/engine/lanes.go`의 `checkLanes`와 `core/engine/design_review.go`의 `designReviewTask`는 이름 접두 양방향 판정을 쓴다. `core/engine/goal_review.go`의 `finishGoalReview`가 지적 파일을 넘기고 `goalReviewPacket` 반환·`runGoalReview` 전달의 변경 파일 목록을 지운다.
- DESIGN: §4 touches 판정 단락에 잠금은 경로 포함(루트는 전체, shared는 한 방향)이고 이유(파일 경로가 이름이 이어지는 다른 파일·디렉터리를 잠그지 않게), 권한(allowed·lane paths)은 이름 접두이고 이유(파일 묶음을 이름 접두로 허용한다). §4.9의 fix round touches를 지적 파일로, 이유(fix 범위는 지적이 정하고 Goal 전체 변경 파일은 상한을 넘어 합집합으로 되돌아간다). §10.3의 touches 설명을 경로(파일·디렉터리)로. 수치·날짜는 쓰지 않는다. TESTS.md의 TaskReadiness·GoalReview·GoalReviewTask 계약 문장을 같은 뜻으로 고친다.
- 변경 허용 경로: `core/graph/ready.go`, `core/graph/goal_review.go`, `core/graph/contracts_test.go`, `core/engine/goal_review.go`, `core/engine/lanes.go`, `core/engine/design_review.go`, `core/engine/contracts_test.go`, `core/engine/contract_goal_review_test.go`, `core/engine/contract_goal_review_restart_test.go`, `core/engine/contract_lanes_test.go`, `core/engine/contract_design_review_test.go`, `core/store/goal_review.go`, `docs/core/design/04-execution.md`, `docs/core/design/10-cli.md`, `docs/core/TESTS.md`, `core/policy/tests_test.go`.
- 리뷰 전 필수 검사: `go test ./core/graph -run '^Test(TaskReadiness|GoalReviewTask)$' -count=1`, `go test ./core/engine -run '^Test(GoalReview|Lanes)$' -count=1`. 전체 검사는 gate가 한다.
- 읽을 DESIGN 절: §4 touches 판정 단락(`limits.shared_paths` 포함), §4.3-2 lane, §4.9 Goal review, §10.3 Goal 형식.
- 크기 약 60~100줄.
