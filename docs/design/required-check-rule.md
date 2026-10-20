# 설계의 리뷰 전 필수 검사는 구현자가 실행하고 리뷰어가 후보에서 볼 수 있는 것만 적는다 (required-check-rule)

설계자가 Goal 설계에 적는 `리뷰 전 필수` 검사는, 실행 주체가 그 검사를 실제로 돌릴 수 있고 그 결과가 리뷰어에게 후보에 묶여 도달하는 경로가 있을 때만 유효하다. 둘 중 하나라도 없으면 필수 검사가 아니다.

## 0. 결과

사용자 요청(2026-10-20): chat-unify/chat-run이 코드 결함 없이 round 4까지 막힌 원인을 설계자 규칙으로 남긴다. 설계가 `리뷰 전 필수`에 `go test ./core/... ./cmd/... -count=1`과 `node --test cmd/theora/*.mjs`를 적었다. 전자는 구현자가 돌릴 수는 있지만 그 출력이 후보 revision에 묶이지 않아 리뷰어가 증거로 받지 않았고, 엔진 gate는 affected 패키지만 기록하므로 리뷰어는 round마다 없는 증거를 요구했다. 후자는 Go contract test가 띄워야 하는 fixture 5개를 쓸어 담아 main에서도 실패했다. 사례 목록으로 막으면 목록 밖의 다른 형태로 같은 실수가 나므로, 검사가 유효한 조건을 원리로 적는다.

규칙(세 곳에 같은 뜻으로 들어간다):

1. **실행 가능.** 구현자가 attempt worktree에서 자기 도구로 그 명령을 그대로 실행할 수 있어야 한다. 설계자는 등록 전에 그 명령을 현재 main에서 적힌 그대로 한 번 실행해 exit 0을 본다. 실행해 보지 않은 명령은 적지 않는다.
2. **증거 도달.** 결과가 리뷰어가 후보 revision에 묶어 읽을 수 있는 경로로 가야 한다. 그 경로는 엔진이 후보에 기록하는 gate 원문(affected 패키지의 테스트·build·vet·structurecheck)과 그 안에서 도는 Task 완료 조건 테스트뿐이다. 구현자가 따로 돌린 출력은 revision 표식이 없어 증거가 아니며, 엔진 gate 범위 밖의 검사를 필수로 적으면 구현자가 만들 수 없는 증거를 리뷰어가 round마다 요구한다.
3. **못 맞추면 필수가 아니다.** 엔진 gate에 들어가야 하는 검사는 gate 정의를 바꾸는 Task로 만들고, 사람이 봐야 하는 검사는 착륙 뒤 운영 관찰로 적는다. 구현자에게 ask_user로 결정을 넘기게 두는 것은 설계 결함이다.

사례(규칙이 아니라 예): 저장소 전체 테스트 명령, `gate --all`, 다른 runner가 띄워야 하는 fixture를 포함하는 glob(`node --test cmd/theora/*.mjs`), 수동 브라우저·IME 확인을 필수에 두는 것.

결과:

- designer 역할 계약(`roles/designer/agent.md` "Check timing and evidence")에 위 세 조건이 한 단락으로 있다.
- DESIGN §12.6(`docs/core/design/12-roles.md`)에 같은 규칙이 현행 동작과 이유로 있다.
- OPERATOR-BRIEF §2 체크리스트의 "전체 검사는 gate가 한다" 항목이 세 조건과 사례를 든다.
- `core/agent/contract_role_files_test.go`의 designer 문장 목록이 새 규칙 문장을 요구한다.

확인:

- 리뷰 전 필수(implementer): `go test ./core/agent -run RoleFiles -count=1`. 전체 검사는 gate가 한다.
- 착륙 뒤 운영 관찰: 없음.

## 1. 부족한 것

- 1-1 `roles/designer/agent.md:64-70` "Check timing and evidence"는 담당·환경·증거를 적으라고만 하고, 그 담당이 실제로 실행할 수 있는지와 증거가 리뷰어에게 닿는지 확인하라는 조건이 없다.
- 1-2 `docs/core/design/12-roles.md:111` §12.6은 리뷰 전 필수와 착륙 뒤 관찰의 구분만 있다.
- 1-3 `docs/core/OPERATOR-BRIEF.md:57` "spec에 \"전체 검사는 gate가 한다\"를 쓰고 implementer에게 전체 테스트를 시키지 않는다"는 전체 테스트 한 사례만 막는다.
- 1-4 `core/agent/contract_role_files_test.go:115-128` designer 문장 목록에 검사 유효 조건 문장이 없다.

## 2. Task

1. **`required-check-rule` — 설계의 리뷰 전 필수 검사는 구현자가 실행하고 리뷰어가 후보에서 볼 수 있는 것만 적는다** (약 20줄) — 부족한 것: 1-1~1-4. 읽을 것: DESIGN §12.6, §12.2 "필수 확인과 제출 근거", REVIEW-PROTOCOL §2의 gate 증거 규칙.
   - `roles/designer/agent.md` "Check timing and evidence" 첫 단락 뒤에 한 단락(영어). 뜻: A `리뷰 전 필수` check is valid only when (1) the implementer can run it as written inside the attempt worktree with its own tools, which the designer confirms by running the exact command on current main before registration, and (2) its result reaches the reviewer bound to the candidate revision, which only the engine's recorded candidate gate (affected packages, build, vet, structurecheck) and the Task's completion-condition tests running inside it provide; output the implementer runs separately carries no revision and is not evidence. A check that fails either condition is not a required check: put it into the engine gate through a Task that changes the gate definition, or record it as a post-landing observation. Do not leave it for the implementer to settle with ask_user. Examples, not the rule: whole-repository test commands, `gate --all`, globs that sweep in fixtures another runner must host, manual browser or IME checks.
   - `docs/core/design/12-roles.md` §12.6 "각 확인을 리뷰 전 필수와…" 단락 뒤에 위 세 조건을 현행 동작과 이유로 한국어 3~4문장. 날짜·사건은 쓰지 않는다.
   - `docs/core/OPERATOR-BRIEF.md` §2 해당 항목을 세 조건과 사례로 바꾼다: spec에 "전체 검사는 gate가 한다"를 쓴다. 리뷰 전 필수 검사는 (1) 구현자가 attempt worktree에서 그대로 실행할 수 있고(등록 전 main에서 직접 실행해 확인) (2) 결과가 엔진이 후보에 기록하는 gate 원문이나 그 안의 완료 조건 테스트로 리뷰어에게 닿는 것만 적는다. 못 맞추면 gate 정의를 바꾸는 Task나 착륙 뒤 운영 관찰로 돌린다. 사례: 저장소 전체 테스트 명령, `gate --all`, Go contract test가 띄우는 `.mjs` fixture를 포함하는 glob(`node --test cmd/theora/*.mjs`) (DESIGN §12.6).
   - `core/agent/contract_role_files_test.go` designer 목록에 "its result reaches the reviewer bound to the candidate revision" 문장을 더한다. 새 테스트 함수는 없다.
   - 완료 조건 테스트: `TestRoleFiles`(기존, designer 목록의 새 문장)가 통과한다. 변경 허용 경로: `roles/designer/agent.md`, `docs/core/design/12-roles.md`, `docs/core/OPERATOR-BRIEF.md`, `core/agent/contract_role_files_test.go`. touches: 같은 네 파일. deps: 없음.
   - brief — 왜: 실행 주체가 돌릴 수 없거나 증거가 리뷰어에게 닿지 않는 필수 검사는 리뷰를 round마다 막고 사람 승인 카드로만 풀린다. 무엇을: 설계자 규칙·DESIGN §12.6·OPERATOR-BRIEF §2에 검사가 유효한 세 조건. 어떻게: 기존 문단에 문장을 더하고 기존 역할 파일 문장 검사에 한 항목을 더한다.

리뷰 전 필수 검사는 Task의 완료 조건 테스트뿐이다. 전체 검사는 엔진 gate가 한다.
