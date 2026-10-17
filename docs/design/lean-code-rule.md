# 구현자는 늘 적은 코드로 쓰고 리뷰자는 중복·비대화·방향 이탈을 막는다 (lean-code-rule)

implementer 계약의 "가장 작은 완전한 변경" 문장에 "예산 숫자와 상관없이 항상 더 적은 코드, 있는 코드 재사용, 필요한 것만, Goal 설계 방향 유지"를 합친다. reviewer 계약의 범위·불필요한 추상화 단락에 "중복·필요 없는 추가·방향 이탈은 근거를 짚을 수 있으면 blocking"을 합친다.

이 파일이 이 Goal의 설계 정본이다.

## 0. 결과

**관측 (운영 세션, 2026-10-17, main 3c5143ec).**
- 줄 수 초과 때만 하던 판단이 있었다. line-budget(G-127)은 줄 수가 상한을 넘으면 Maestro가 diff를 보고 "늘어난 줄이 spec의 기능에 쓰였고, 기존 함수·타입과 중복되지 않고, 쓰이지 않는 분기·필드·함수나 미리 만든 확장점이 없으며, 방향이 Goal 설계와 맞다"를 판단하게 했다 (`docs/design/line-budget.md` §3). line-auto-grant(2026-10-14)부터 줄 수 키 초과는 엔진이 기계적으로 승인한다 (DESIGN §3.1). 그 뒤로 이 판단 가운데 **있는 코드 재사용(중복)**과 **Goal 설계 방향**을 명시적으로 보는 곳이 없다.
- 지금 계약에 있는 관련 규칙:
  - implementer `roles/implementer/agent.md:19`: "Prefer the smallest complete change … do not add future extension points, new roles, alternate providers, or persistence layers for work that the design defers or the Task excludes." — 작은 변경과 미래 확장점 금지는 있으나, 있는 코드를 찾아 재사용하라는 문장과 Goal 설계 방향을 벗어나지 말라는 문장이 없고, 예산과 무관하게 늘 적용된다는 말도 없다.
  - reviewer `roles/reviewer/agent.md:41`의 "Simplification: structures DESIGN section 1.2 rules out, and interfaces or configuration keys the design lacks"와 `:43`의 "Scope that DESIGN section 1.3 defers … Do not reward an unnecessary abstraction merely because it sounds future-proof." — 설계 밖 구조·미룬 범위·불필요한 추상화는 보지만, 기존 함수·타입과의 중복, spec이 요구하지 않는 추가 코드, Goal 설계 방향 이탈을 확인하라는 기준이 없다.

**사용자 결정 (2026-10-17).**
- "더 적은 코드로 쓸 수 있는지"는 여유가 있든 없든 항상 유도한다.
- 중복 코드, 비대해지는 코드, 방향 이탈은 항상 경계한다.
- 구현자는 그것을 경계하고, 리뷰자는 그것을 확인한다. 역할 계약에 넣는다.

**결과.** (같은 규칙은 한 곳에 둔다 — G-196 원칙. 새 단락을 따로 두지 않고 기존 문장에 합친다.)
1. `roles/implementer/agent.md`의 "Implement and check the result" 첫 단락(`:19`)이 아래와 글자 그대로 같다:
   > Always write less code, whatever the code size budget shows: prefer the smallest complete change that satisfies the Task and follows the existing package boundaries, and when a simpler change or a deletion gives the same result, choose it. Before adding a function, type or branch, search the repository for one that already does the job and reuse or extend it instead of writing a second one. Add only what the Task specification needs: no unused branches, fields or functions. Inspect error paths as well as the successful path. Keep APIs and state owned by the existing components; do not add future extension points, new roles, alternate providers, or persistence layers for work that the design defers or the Task excludes. Stay within the direction of the Goal design; if that direction looks wrong for the Task, call ask_user instead of departing from it.
2. `roles/reviewer/agent.md`의 범위·불필요한 추상화 단락(`:43`)이 아래와 글자 그대로 같다 (앞 세 문장은 지금 그대로, 마지막 문장을 더한다):
   > Scope that DESIGN section 1.3 defers, or that the Task specification excludes, is blocking even if its implementation appears useful. Do not ask for a deferred feature or extension point as a condition of passing a Task. Do not reward an unnecessary abstraction merely because it sounds future-proof. Whatever the code size budget shows, also block logic that duplicates an existing function or type, added code the Task specification does not need (unused branches, fields or functions, or code kept for a possible later need), and departures from the direction of the Goal design, when you can cite the existing function or type, the unneeded addition, or the design sentence it departs from.
3. 두 역할 모두 `agent.md` + `theora.md` 합이 20,000자 이하다. 측정(main 3c5143ec, rune): implementer 10,511 + 2,597 = 13,108, reviewer 14,811 + 2,298 = 17,109. 늘어나는 양은 implementer 약 400자, reviewer 약 390자다. Task는 선행 T-567 착륙 뒤 base에서 다시 잰 값을 summary에 남긴다.
4. `TestRoleContractsLengthAndContent`가 새 규칙의 핵심 문장 전부를 요구한다 (§2).

**범위 밖.** designer·Maestro 계약은 바꾸지 않는다. packet `# Code size budget` 끝 문장(`TestRoleCodeBudgetAuthority`가 읽는다)은 바꾸지 않는다. 엔진 동작·gate는 바꾸지 않는다.

**확인 방법.** 완료 조건 테스트(§2), Task gate exit 0. 착륙 뒤 운영 세션이 이후 Task 리뷰 몇 건에서 이 기준의 지적이 나오는지 읽어 남긴다.

## 1. 부족한 것

1. implementer 계약에 "예산과 무관하게 늘", "있는 코드를 찾아 재사용", "Goal 설계 방향 유지(어긋나 보이면 ask_user)"가 없다 (`roles/implementer/agent.md:19`).
2. reviewer 계약에 기존 함수·타입 중복, spec이 요구하지 않는 추가 코드, Goal 설계 방향 이탈을 blocking으로 보는 기준이 없다 (`roles/reviewer/agent.md:41`·`:43`은 설계 밖 구조·미룬 범위·불필요한 추상화만 본다).
3. 계약 내용 테스트가 이 규칙을 요구하지 않는다 (`core/agent/packet_test.go` `TestRoleContractsLengthAndContent`).

## 2. Task

### lean-rule-contracts — 두 역할 계약의 기존 규칙에 상시 코드 기준을 합친다

읽을 것: 본 설계 §0·§1, DESIGN §12(`docs/core/design/12-roles.md`의 계약 길이 규칙), DESIGN §3, `roles/implementer/agent.md`, `roles/reviewer/agent.md`, `roles/implementer/theora.md`, `roles/reviewer/theora.md`, `core/agent/packet_test.go`(`TestRoleContractsLengthAndContent`), `core/agent/contract_map_test.go`·`core/agent/testdata/role-contract-map.json`(`TestRoleContractMap`).

구현:
- 결과 1의 단락으로 implementer "Implement and check the result" 첫 단락을 바꾼다. 결과 2의 단락으로 reviewer 범위·불필요한 추상화 단락을 바꾼다. 다른 문장은 바꾸지 않는다.
- `TestRoleContractsLengthAndContent`의 implementer 목록에 결과 1의 다섯 문장을 각각 완전한 문장으로 더한다: `"Always write less code, whatever the code size budget shows: prefer the smallest complete change that satisfies the Task and follows the existing package boundaries, and when a simpler change or a deletion gives the same result, choose it."`, `"Before adding a function, type or branch, search the repository for one that already does the job and reuse or extend it instead of writing a second one."`, `"Add only what the Task specification needs: no unused branches, fields or functions."`, `"Stay within the direction of the Goal design; if that direction looks wrong for the Task, call ask_user instead of departing from it."` (기존 `"for work that the design defers or the Task excludes."`는 그대로 남는다). reviewer 목록에 결과 2의 마지막 문장 전체를 더한다.
- 계약 맵: 새 문장은 맵에 새 항목으로 더하지 않는다 (맵은 기준 문장만 다루고 `old` 전체의 hash를 고정한다). 맵 검사는 항목의 `new`가 있으면 `new`를, 없으면 `old`를 `where` 파일에서 찾는다 (`contract_map_test.go:130`). 그래서 바꾼 두 단락의 기존 문장을 찾는 항목(`new` 또는 `new`가 없으면 `old`가 그 문장인 항목)마다 `new`를 그 문장을 대신하는 새 문장으로 둔다. 예: `old`가 "Prefer the smallest complete change …"이고 `new`가 없는 implementer 항목(`role-contract-map.json:378` 근처)에는 결과 1의 첫 문장을 `new`로 더한다. `old`·`base`·항목 순서는 그대로다. `TestRoleContractMap`이 그 밖의 이유로 실패하면 ask_user로 알린다.
- 합 길이가 20,000자를 넘으면 문장을 줄이지 말고 ask_user로 알린다. base에서 잰 두 합을 summary에 남긴다.
- production 0줄. 전체 검사는 gate가 한다. implementer는 `go test ./core/agent -run 'RoleContract|RoleCodeBudget' -count=1`만 돌린다.

완료 조건 테스트: `TestRoleContractsLengthAndContent`(위 다섯 문장과 합 길이), `TestRoleContractMap`, `TestRoleCodeBudgetAuthority`가 통과한다.

변경 허용 경로:
- `roles/implementer/agent.md`
- `roles/reviewer/agent.md`
- `core/agent/packet_test.go`
- `core/agent/testdata/role-contract-map.json`

touches: `roles/implementer/agent.md`, `roles/reviewer/agent.md`, `core/agent/packet_test.go`. deps: `run-feedback-fixes/role-texts`.

brief — 왜: 줄 수 초과를 엔진이 자동 승인한 뒤로 기존 코드 중복과 Goal 설계 방향 이탈을 명시적으로 보는 곳이 없고, 사용자는 이를 예산 숫자와 상관없이 늘 경계하길 원한다. 무엇을: implementer의 "작은 변경" 단락과 reviewer의 "범위·불필요한 추상화" 단락에 그 기준을 합친다. 어떻게: 설계가 준 두 단락으로 기존 단락을 바꾸고, 계약 내용 테스트가 새 규칙 문장 전부를 요구하게 한다.

## 3. 설계 리뷰 네 질문

1. 엔진 밖 행위자: 없다. 계약 문장만 바뀐다.
2. 엔진 자기 수정: 역할 계약은 run마다 읽힌다. 착륙 뒤 시작하는 run부터 새 문장을 받는다. 진행 중인 run은 시작 때 받은 계약을 쓴다.
3. 전환: DB·설정이 그대로다.
4. 다른 Goal: G-197 run-feedback-fixes의 `role-texts`(T-567)가 `roles/implementer/agent.md`·`core/agent/packet_test.go`를 고친다. 같은 파일이라 deps로 그 뒤에 둔다. G-196 role-contracts-trim의 goal-review는 선행으로 걸지 않는다: 그 수정 round가 같은 파일을 고치면 touches 겹침으로 동시에 돌지 않고, 순서가 바뀌어도 이 Task는 기존 단락을 바꾸는 것이라 충돌 round가 푼다.
