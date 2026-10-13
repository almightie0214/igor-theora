# theora.budget.json 병합 충돌 장치 제거 (budget-merge)

이 Goal의 budget 자동 병합 설계는 line-budget §1b로 대체되었다 (사용자 결정 2026-10-13).

## 0. 관측 (2026-10-11 12:00Z 이후, 2026-10-12 03시 집계)

- sync·fix Task 15개가 생겼다. sync Task 하나는 14~48분이고 단계는 prepare → implement(LLM) → capture → 후보 gate → review → merge → land → **착륙 gate**다. 충돌 하나를 푸는 데 full gate 두 번과 implementer·reviewer 호출이 든다.
- sync Task를 만든 충돌 파일은 `theora.budget.json` 6건, 그 밖의 파일 7종이 각 1~2건이다. Task 병합(`integrationCandidate`)의 충돌 round도 같은 파일에서 났다 (G-111 engine-unit-tests run 3062: `files: ["theora.budget.json"]`).
- 당시 Task가 상한을 직접 올리던 규칙이 같은 파일의 변경과 충돌을 만들었다. Task는 `theora.budget.json`을 바꾸지 않으므로 병합 충돌이 없다 (line-budget).
- 착륙 후보가 여럿일 때 `release/runner.go` `Next`는 "마지막 Task가 done이 된 시각이 이른 Goal"을 골랐다. sync·fix를 막 끝낸 Goal A와 새로 done이 된 Goal B가 동시에 후보면 B가 먼저 갈 수 있고, 그러면 A는 다시 sync였다 (publish-events sync-1·2·3, model-usage-fast sync-1·2).

## 1. budget 충돌 장치 (`budget-auto-merge`, 대체됨)

Task는 `theora.budget.json`을 바꾸지 않으므로 병합 충돌이 없다 (line-budget).

기존 자동 해소 함수·호출·가짜 구현·계약 시나리오·전용 테스트는 line-budget의 `drop-budget-merge`가 지운다. capture sync와 충돌 round의 재진입은 DESIGN §17.32의 일반 규칙을 따른다. 상한 승인 증가분은 Task 병합 때 엔진이 더한다 (line-budget §1-7).

## 2. 착륙 후보 순서 (`land-order`)

**철회 (사용자, 2026-10-12).** 이 절과 Task `land-order`는 철회한다. Task를 Goal 브랜치 없이 main에 바로 병합하는 후속 설계(task-to-main)에서 착륙 worker와 착륙 순서가 없어지므로 `release/runner.go` `Next`를 바꾸지 않는다. Task `land-order`는 아래 문서 한 줄만 고친다.

1. `release/runner.go` `Next`의 후보 선택을 바꾼다. 후보(Goal 브랜치가 있고 Task가 모두 done이며 `landed_commit`이 빈 Goal) 중 **land run이 하나라도 있는 Goal을 먼저**, 그 안에서는 **첫 land run의 시작 시각이 이른 순**, land run이 없는 Goal들은 지금처럼 마지막 Task done 시각 순이다. 즉 착륙을 시작한 Goal은 새로 끝난 Goal에 밀리지 않는다.
2. 한 Goal이 fix Task를 도는 동안(Task가 done이 아니라 후보가 아님) 다른 Goal이 착륙하는 것은 막지 않는다 — 몇 시간짜리 fix 뒤에 main을 묶어 두면 더 나쁘다. 그 Goal이 돌아왔을 때 충돌이 없으면 4-3-0의 깨끗한 병합으로 Task 없이 다시 간다. Task는 `theora.budget.json`을 바꾸지 않으므로 병합 충돌이 없다 (line-budget).
3. store에 land run의 첫 시작 시각을 묻는 조회가 없으면 `core/store/release.go`에 `FirstLandRun(ctx, goal) (time.Time, bool, error)`를 더한다.

**완료 조건.** `TestLandOrderPrefersGoalAlreadyLanding` (`core/release`: A는 land run이 있고 B는 마지막 Task done이 더 이르다 → `Next`가 A), `TestLandOrderAmongLandingGoalsByFirstRun` (A·B 둘 다 land run이 있으면 첫 land run이 이른 쪽), `TestLandOrderWithoutLandRunsUnchanged` (land run이 없으면 기존 순서). 기존 `runner_test.go`는 고치지 않고 통과. 변경 허용 경로: `core/release/runner.go`, `core/release/runner_test.go`·새 `core/release/land_order_test.go`, `core/store/release.go`(조회 하나), `docs/design/p2-goal-branch.md`(4-1 한 문장). touches: `core/release/runner.go`, `core/release/land_order_test.go`, `core/store/release.go`.

## 3. 기대와 측정

Task는 `theora.budget.json`을 바꾸지 않으므로 병합 충돌이 없다 (line-budget). 당시 budget 충돌 6건의 원인은 자동 해소 대신 Task의 파일 변경 금지로 없앤다.

## 4. 하지 않는 것

- 깨끗한 병합의 Task 생략 (이미 4-3-0이 한다).
- sync Task의 착륙 gate 생략 (이전에 unsound로 기각된 covered-skip과 같은 문제).
- 상한 승인 규칙의 추가 변경 (line-budget §1·§3을 따른다).
