# theora.budget.json 충돌은 엔진이 키별 최대값으로 푼다 (budget-merge)

이 파일이 이 Goal의 설계 정본이다.

## 0. 관측 (2026-10-11 12:00Z 이후, 2026-10-12 03시 집계)

- sync·fix Task 15개가 생겼다. sync Task 하나는 14~48분이고 단계는 prepare → implement(LLM) → capture → 후보 gate → review → merge → land → **착륙 gate**다. 충돌 하나를 푸는 데 full gate 두 번과 implementer·reviewer 호출이 든다.
- sync Task를 만든 충돌 파일은 `theora.budget.json` 6건, 그 밖의 파일 7종이 각 1~2건이다. Task 병합(`integrationCandidate`)의 충돌 round도 같은 파일에서 났다 (G-111 engine-unit-tests run 3062: `files: ["theora.budget.json"]`).
- 원인은 규칙 자체다. DESIGN §3.1 상한에 막힌 Task는 `theora.budget.json`의 값을 측정값으로 올린다. 그래서 거의 모든 Goal 브랜치가 같은 파일의 같은 다섯 줄을 고치고, 두 브랜치가 만나면 늘 충돌한다. 이 파일의 병합은 "양쪽 의도를 지켜라"가 아니라 **키별로 큰 값을 취한다**로 끝나는 기계적 병합이다. 상한은 올리기만 하고(§3.1·사용자 규칙 "상한에 막히면 올린다") 다섯 키는 모두 양의 정수다 (`core/policy/budget.go` `ReadBudget`: 키 다섯, 미지 키 거부).
- 착륙 설계(`docs/design/p2-goal-branch.md` 4-3-0)는 이미 깨끗한 병합을 Task 없이 처리한다. 즉 budget 충돌만 없애면 sync Task의 절반 가까이와 Task 병합의 충돌 round 일부가 사라진다.
- 착륙 후보가 여럿일 때 `release/runner.go` `Next`는 "마지막 Task가 done이 된 시각이 이른 Goal"을 고른다. sync·fix를 막 끝낸 Goal A와 새로 done이 된 Goal B가 동시에 후보면 B가 먼저 갈 수 있고, 그러면 A는 다시 sync다 (publish-events sync-1·2·3, model-usage-fast sync-1·2가 이 연쇄다).

**결정 (사용자, 2026-10-12, 측정 전이라도 지금 넣는다).** (1) `gitops.Repo.Merge`가 `theora.budget.json` 충돌을 키별 최대값으로 스스로 푼다. Task 병합과 착륙 sync가 모두 이 함수를 지나며, `MergeHead`를 쓰는 capture sync·prepare도 같은 resolver를 호출한다 (착륙 review 수정: capture sync와 재진입도 round 전 해소). (2) 착륙 후보 순서는 "이미 착륙을 시작한 Goal(land run이 있는 Goal) 먼저, 그 안에서 첫 land run이 이른 순"으로 바꾼다. 테스트는 지우지 않는다.

## 1. budget 충돌 자동 해소 (`budget-auto-merge`)

1. **자리.** `core/gitops/integration.go`의 `Merge`에서 `git merge --no-ff --no-commit`이 실패했을 때, `abortMerge`로 가기 전에 `resolveBudgetConflict(ctx, path)`를 부른다 (새 파일 `core/gitops/budget_merge.go`). capture sync(`core/engine/capture_sync.go`, §17.32-2)도 `MergeHead` 뒤와 pending merge 재진입에서 `ResolveBudgetConflict`를 먼저 부르고 충돌 목록을 다시 읽는다. budget-only면 남은 병합을 같은 capture round에서 commit하고 `synced` result로 닫아 gate로 간다 (충돌 round·한도 소모 없음). budget을 이미 stage한 뒤 중단된 경우도 pending merge의 충돌 목록이 비었으면 commit하며, commit 뒤 중단된 경우는 기존 두 부모 검증으로 `synced`를 복원한다. `capture_sync` note를 먼저 기록하는 순서는 그대로다.
2. **규칙.** 충돌 파일 목록(`diff --name-only --diff-filter=U -z`)에 정확히 `theora.budget.json`(저장소 루트, 이 이름만)이 있으면: `git show :2:theora.budget.json`(ours = head 쪽)과 `:3:theora.budget.json`(theirs = candidate 쪽)을 읽어 둘 다 `core/policy.ReadBudget`과 같은 형식(객체, 키 다섯, 양의 정수, 미지 키 없음)이면 키별 `max`를 취한 객체를 지금 파일과 같은 들여쓰기(두 칸, 키 순서는 ours의 순서)로 쓰고 `git add -- theora.budget.json`한다. 어느 한쪽이라도 형식이 맞지 않으면 아무것도 하지 않는다 (사람·implementer 몫으로 남긴다).
3. **나머지 충돌.** budget을 풀고도 충돌 파일이 남으면 지금처럼 `abortMerge`가 `ErrMergeConflict`를 돌려주되, `Files`에는 budget을 넣지 않는다 (sync Task·충돌 round의 touches와 spec에서 budget이 빠진다. prepare가 다시 `git merge`를 하면 budget 충돌이 다시 생기므로, **충돌 round·sync Task의 prepare 병합 뒤에도 같은 `resolveBudgetConflict`를 부른다** — `core/engine`의 §17.32-1 2항 자리(`conflict*.go`의 prepare 병합)와 sync Task prepare가 그 함수를 쓰도록 `Repo`에 `ResolveBudgetConflict(ctx, worktree) (bool, error)`를 공개한다. 반환값은 "풀었는가").
4. **충돌이 budget뿐이면** `commit`까지 진행해 지금의 성공 경로와 같은 병합 commit을 돌려준다. 메시지는 그대로 "Merge task candidate"다.
5. **기록.** 자동으로 푼 병합은 `Merge`의 반환에 표시가 없으므로, `Repo`가 돌려주는 commit의 메시지 본문 둘째 줄에 `budget: max(core_lines 23467, 23480)`처럼 키별로 어느 값을 택했는지 한 줄씩 적는다 (git log로 추적 가능). 로그는 남기지 않는다 (gitops는 logger가 없다).
6. **안전.** 값이 줄어드는 병합은 없다 (max). 다섯 키 외의 내용이 있으면 손대지 않는다. `core.hooksPath`·환경 규칙은 기존 `run`을 그대로 쓴다. 원자적 budget 교체용 임시 파일은 검증된 worktree의 Git 관리 디렉터리에 만든다. 쓰기 도중 중단돼 파일이 남아도 Task tree의 `git add -A`·capture에 포함되지 않는다.

**완료 조건.** `TestMergeResolvesBudgetConflictByMax` (`core/gitops`: 두 브랜치가 다른 키·같은 키를 올린 경우 병합 commit이 생기고 파일은 키별 max, 메시지에 `budget:` 줄), `TestMergeBudgetConflictWithOtherFilesStillConflicts` (budget과 다른 파일이 함께 충돌하면 `ErrMergeConflict.Files`에 다른 파일만 있고 병합은 abort된다), `TestMergeBudgetInvalidLeavesConflict` (한쪽이 키 여섯이거나 정수가 아니면 `Files`에 budget이 남는다), `TestResolveBudgetConflictInWorktree` (prepare 병합 뒤 worktree에서 공개 함수가 budget만 풀고 `true`를 돌려준다), `TestE2EBudgetConflictMergesWithoutRound` (`core/engine`: Task 둘이 각각 `theora.budget.json`의 다른 키를 올리면 둘째 Task가 충돌 round 없이 병합되고 Goal 브랜치의 파일은 max). `TestE2EBudgetCaptureSyncMergesWithoutRound` (같은 base에서 출발한 첫 Task가 둘째 capture 전에 병합돼도 둘째는 같은 round에서 sync·gate·review·병합하며 파일은 max), `TestBudgetCaptureSyncRestartsWithoutRound` (pending 충돌·budget stage 뒤·commit 뒤 중단 및 반복 재진입에서 같은 capture 의도를 완료하고 최종 tree를 gate), `TestBudgetInterruptedWriteStaysOutsideCapture` (`core/gitops`: 빈·부분 임시 쓰기를 남기고 재진입·stage·capture해도 budget 외 파일이 후보에 추가되지 않음). 기존 테스트는 고치지 않고 통과. gate exit 0.

변경 허용 경로: `core/gitops/integration.go`, 새 `core/gitops/budget_merge.go`, `core/gitops/budget_merge_test.go`, `core/engine/conflict.go`·`core/engine/conflict_entry.go`·`core/engine/land_tasks.go`(prepare 병합 뒤 호출 한 줄씩), `core/engine/capture_sync.go`(capture sync·재진입의 budget 자동 해소와 병합 완료), `core/engine/types.go`(Git interface에 `ResolveBudgetConflict` 메서드 선언), `core/engine/fixture_test.go`(wrapper가 interface를 만족하도록 메서드 위임 추가만), 새 `core/engine/budget_merge_test.go`, `docs/design/p2-goal-branch.md`(4-3-0·4-5에 한 문장씩), `docs/core/design/09-git.md`(병합 규칙 한 문장), `theora.budget.json`(§3.1 상한). touches: `core/gitops/integration.go`, `core/gitops/budget_merge.go`, `core/gitops/budget_merge_test.go`, `core/engine/budget_merge_test.go`.

## 2. 착륙 후보 순서 (`land-order`)

**철회 (사용자, 2026-10-12).** 이 절과 Task `land-order`는 철회한다. Task를 Goal 브랜치 없이 main에 바로 병합하는 후속 설계(task-to-main)에서 착륙 worker와 착륙 순서가 없어지므로 `release/runner.go` `Next`를 바꾸지 않는다. Task `land-order`는 아래 문서 한 줄만 고친다.

1. `release/runner.go` `Next`의 후보 선택을 바꾼다. 후보(Goal 브랜치가 있고 Task가 모두 done이며 `landed_commit`이 빈 Goal) 중 **land run이 하나라도 있는 Goal을 먼저**, 그 안에서는 **첫 land run의 시작 시각이 이른 순**, land run이 없는 Goal들은 지금처럼 마지막 Task done 시각 순이다. 즉 착륙을 시작한 Goal은 새로 끝난 Goal에 밀리지 않는다.
2. 한 Goal이 fix Task를 도는 동안(Task가 done이 아니라 후보가 아님) 다른 Goal이 착륙하는 것은 막지 않는다 — 몇 시간짜리 fix 뒤에 main을 묶어 두면 더 나쁘다. 그 Goal이 돌아왔을 때 budget 외 충돌이 없으면 4-3-0의 깨끗한 병합으로 Task 없이 다시 간다.
3. store에 land run의 첫 시작 시각을 묻는 조회가 없으면 `core/store/release.go`에 `FirstLandRun(ctx, goal) (time.Time, bool, error)`를 더한다.

**완료 조건.** `TestLandOrderPrefersGoalAlreadyLanding` (`core/release`: A는 land run이 있고 B는 마지막 Task done이 더 이르다 → `Next`가 A), `TestLandOrderAmongLandingGoalsByFirstRun` (A·B 둘 다 land run이 있으면 첫 land run이 이른 쪽), `TestLandOrderWithoutLandRunsUnchanged` (land run이 없으면 기존 순서). 기존 `runner_test.go`는 고치지 않고 통과. 변경 허용 경로: `core/release/runner.go`, `core/release/runner_test.go`·새 `core/release/land_order_test.go`, `core/store/release.go`(조회 하나), `docs/design/p2-goal-branch.md`(4-1 한 문장). touches: `core/release/runner.go`, `core/release/land_order_test.go`, `core/store/release.go`.

## 3. 기대와 측정

sync Task 수가 절반 이하로 줄고(오늘 기준 budget 충돌 6건이 0건), Task 병합의 budget 충돌 round가 사라진다. 착륙 뒤 운영 세션이 48시간의 sync·fix Task 수와 충돌 파일 분포를 같은 조회로 세어 이 절에 적는다.

## 4. 하지 않는 것

- 깨끗한 병합의 Task 생략 (이미 4-3-0이 한다).
- sync Task의 착륙 gate 생략 (이전에 unsound로 기각된 covered-skip과 같은 문제).
- 상한 규칙 자체의 변경 (§3.1은 그대로다. 이 Goal은 그 규칙이 만드는 충돌을 기계적으로 흡수할 뿐이다).
