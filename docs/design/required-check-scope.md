# 설계의 리뷰 전 필수 검사를 구현자가 만들 수 있는 증거로 한정한다 (required-check-scope)

설계자가 Goal 설계에 적는 `리뷰 전 필수` 검사는 구현자가 attempt worktree에서 자기 도구로 실행할 수 있고, 엔진 gate가 후보에 기록하는 증거와 같은 범위여야 한다.

## 0. 결과

사용자 요청(2026-10-20): chat-unify/chat-run이 코드 결함 없이 round 4까지 막힌 원인을 교훈으로 남긴다. 설계가 `리뷰 전 필수`에 `go test ./core/... ./cmd/... -count=1`과 `node --test cmd/theora/*.mjs`를 적었는데, 전자는 엔진 후보 gate(affected 패키지)보다 넓어 구현자가 만들 수 없는 증거를 리뷰어가 round마다 요구했고, 후자는 Go contract test가 띄워야 하는 fixture 5개를 쓸어 담아 main에서도 실패했다. 이 두 유형을 설계자 규칙으로 금지한다.

결과:

- designer 역할 계약(`roles/designer/agent.md` "Check timing and evidence")에 규칙 한 단락이 있다: `리뷰 전 필수` 검사는 구현자가 attempt worktree에서 실행할 수 있어야 하고 증거는 엔진 gate가 후보에 기록하는 것이어야 한다. Task의 완료 조건 테스트와 그 Task가 만드는 단독 실행 스크립트만 적는다. 저장소 전체 테스트 명령·`gate --all`·다른 runner가 띄워야 하는 fixture를 포함하는 glob은 적지 않는다.
- DESIGN §12.6(`docs/core/design/12-roles.md`)에 같은 규칙이 현행 동작과 이유로 있다.
- OPERATOR-BRIEF §2 체크리스트의 "전체 검사는 gate가 한다" 항목이 같은 금지 목록을 구체적으로 든다(`node --test cmd/theora/*.mjs` 예 포함).
- `core/agent/contract_role_files_test.go`의 designer 문장 목록이 새 규칙 문장을 요구한다.

확인:

- 리뷰 전 필수(implementer): `go test ./core/agent -run RoleFiles -count=1`. 전체 검사는 gate가 한다.
- 착륙 뒤 운영 관찰: 없음.

## 1. 부족한 것

- 1-1 `roles/designer/agent.md:64-70` "Check timing and evidence"는 담당·환경·증거를 적으라고만 하고 검사의 범위 상한이 없다.
- 1-2 `docs/core/design/12-roles.md:111` §12.6은 리뷰 전 필수와 착륙 뒤 관찰의 구분만 있다.
- 1-3 `docs/core/OPERATOR-BRIEF.md:57` "spec에 \"전체 검사는 gate가 한다\"를 쓰고 implementer에게 전체 테스트를 시키지 않는다"는 전체 테스트만 막고 `gate --all`·fixture glob을 막지 않는다.
- 1-4 `core/agent/contract_role_files_test.go:115-128` designer 문장 목록에 검사 범위 문장이 없다.

## 2. Task

1. **`required-check-scope` — 설계의 리뷰 전 필수 검사를 구현자가 만들 수 있는 증거로 한정한다** (약 15줄) — 부족한 것: 1-1~1-4. 읽을 것: DESIGN §12.6, §12.2의 제출 기준 문단, REVIEW-PROTOCOL §2의 gate 증거 규칙.
   - `roles/designer/agent.md` "Check timing and evidence" 첫 단락 뒤에 한 단락: A `리뷰 전 필수` check must be one the implementer can run inside the attempt worktree with its own tools, and its evidence must be what the engine gate records for the candidate. Name the Task's own completion-condition tests and, only when the Task creates one, a standalone script file. Do not name whole-repository test commands, `gate --all`, or shell globs that sweep in fixtures another runner must host; the implementer cannot produce that evidence and the reviewer blocks every round on it.
   - `docs/core/design/12-roles.md` §12.6 "각 확인을 리뷰 전 필수와…" 단락 뒤에 같은 규칙을 현행 동작과 이유로 한국어 2~3문장.
   - `docs/core/OPERATOR-BRIEF.md` §2 해당 항목을 다음으로 바꾼다: spec에 "전체 검사는 gate가 한다"를 쓰고 implementer에게 전체 테스트를 시키지 않는다. 리뷰 전 필수 검사는 Task의 완료 조건 테스트와 그 Task가 만드는 단독 스크립트뿐이며, 저장소 전체 테스트 명령·`gate --all`·Go contract test가 띄우는 `.mjs` fixture를 포함하는 glob(`node --test cmd/theora/*.mjs`)은 적지 않는다. 구현자가 만들 수 없는 증거는 리뷰어가 round마다 막는다 (DESIGN §12.6).
   - `core/agent/contract_role_files_test.go` designer 목록에 "its evidence must be what the engine gate records for the candidate" 문장을 더한다. 새 테스트 함수는 없다.
   - 완료 조건 테스트: `TestRoleFiles`(기존, designer 목록의 새 문장)가 통과한다. 변경 허용 경로: `roles/designer/agent.md`, `docs/core/design/12-roles.md`, `docs/core/OPERATOR-BRIEF.md`, `core/agent/contract_role_files_test.go`. touches: 같은 네 파일. deps: 없음.
   - brief — 왜: 구현자가 만들 수 없는 필수 검사는 리뷰를 round마다 막고 사람 승인 카드로만 풀린다. 무엇을: 설계자 규칙·DESIGN §12.6·OPERATOR-BRIEF §2에 검사 범위 상한. 어떻게: 기존 문단에 문장을 더하고 기존 역할 파일 문장 검사에 한 항목을 더한다.

리뷰 전 필수 검사는 Task의 완료 조건 테스트뿐이다. 전체 검사는 엔진 gate가 한다.
