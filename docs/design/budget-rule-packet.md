# 새 attempt가 코드 줄 수를 미리 세지 않고 바로 구현을 시작한다 (budget-rule-packet)

prepare 단계에서 attempt base의 코드 줄 수를 미리 세는 일을 없앤다. packet의 `# Code size budget` 절은 숫자 없이 규칙 문장만 싣는다. 그러면 새 attempt가 prepare에서 약 26초 동안 git 프로세스 934개를 띄우지 않고 바로 구현을 시작한다.

이 파일이 이 Goal의 설계 정본이다.

## 0. 결과

**관측 (운영 세션, 2026-10-17, main 430f60f3, T-560 `role-contracts-trim/contract-move` attempt 1).**
- 시작 명령 15:06:12.16 → prepare run 6464 시작 13.09 → implement run 6465 시작 39.52. prepare가 26.4초였고, 그동안 로그에는 첫 note(`lessons_given`) 하나뿐이었다. worktree 생성은 0.28초, 관련 파일 선택(`relevant_files`)은 258ms였다.
- 나머지 대부분은 `measureLineBase`(`core/engine/line_packet.go:13`)다. base 커밋의 `core/`·`cmd/theora/` Go 파일과 `schema.sql` 934개를 `Git.FileAt`(파일마다 `git show` 프로세스 하나)으로 꺼내 임시 디렉터리에 쓴 뒤 `MeasureLines`로 센다. 운영 checkout에서 `git show` 50번이 1.9초였다(약 38ms/회).
- 같은 측정 함수(`policy.MeasureBudget`)로 main checkout을 디스크에서 세는 콘솔 `GET /api/settings/budget`은 응답까지 0.4초다.
- 그 결과(`attemptState.budgetBase`)는 packet 문구에만 쓰인다: implementer의 키별 `현재 / 상한 (여유)` 표와 touches 패키지 줄, reviewer의 `Task 증가분`. 상한 검사(`measureAndGrantLines`, `line_budget.go:152`)는 gate 직전 후보 worktree를 디스크에서 따로 재며 base 값을 쓰지 않는다.
- 2026-10-14 line-auto-grant부터 줄 수 키(`core_lines`·`core_package_lines`·`cmd_theora_lines`) 초과는 엔진이 기계적으로 승인한다. 숫자 여유는 아무것도 막지 않는 참고 정보다. 막는 것은 표·패키지 수뿐이다.

**사용자 결정 (2026-10-17).**
- prepare의 줄 수 사전 측정은 없앤다.
- "더 적은 코드로 쓸 수 있는지 본다"는 여유와 상관없이 항상 유도할 규칙이다. 그 규칙을 역할 계약에 두는 일은 별도 Goal이다 (범위 밖).

**결과.**
1. prepare는 줄 수를 세지 않는다. `measureLineBase`와 `attemptState.budgetBase`가 없고, prepare에서 `MeasureLines`를 부르지 않으며 예산 사전 측정을 위한 소스 파일별 `Git.FileAt` 순회가 없다. 관련 파일 선택(`selectRelevant`)의 파일 읽기는 그대로다.
2. `# Code size budget` 절은 Theora 예산이 적용되는 프로젝트(`deps.MeasureLines != nil`)의 implementer·reviewer packet에 지금처럼 들어간다. 본문은 지금의 끝 문장 하나다 (글자 그대로, `TestRoleCodeBudgetAuthority`가 이 문장을 본다). 키별 수치·여유·패키지 줄·`Task 증가분`은 없다.
3. prepare는 지금처럼 통합 head의 `theora.budget.json`을 읽고 `ReadLineBudget`으로 검사한다. 파일이 없거나 형식이 틀리면 prepare가 지금처럼 실패한다 (깨진 예산이 implementer에게 가지 않는다, `cmd/theora/line_project_test.go`의 `missing-budget`·`invalid-budget`).
4. gate 직전 측정·자동 승인·표·패키지 수 멈춤·Budget commit·구조 단계 카드는 그대로다.
5. DESIGN §3.1이 packet은 규칙만 싣고 현재 값은 콘솔 설정의 코드 예산 카드에서 본다고 적는다.

**범위 밖.** 역할 계약에 "더 적은 코드·중복·비대화·방향 이탈" 상시 규칙을 넣는 일 (G-196 role-contracts-trim 뒤 별도 Goal). packet 끝 문장의 글자는 바꾸지 않는다. 콘솔 설정의 코드 예산 카드, gate 직전 측정 방식, `theora.budget.json` 형식은 바꾸지 않는다.

**확인 방법.** 완료 조건 테스트(§2), Task gate exit 0. 착륙 뒤 운영 세션이 다음 새 attempt의 prepare run 시작과 implement run 시작 사이 시간을 `run.log`의 `stage started`로 읽어 남긴다 (목표: 수 초).

## 1. 부족한 것

1. `codeBudgetPacket`(`line_packet.go:53`)이 처음 불릴 때 `measureLineBase`로 base 전체를 센다. 파일마다 `git show` 프로세스를 띄워 새 attempt마다 수십 초가 든다.
2. 그 숫자는 상한 검사에 쓰이지 않는다. 줄 수 키 자동 승인 뒤로 implementer 여유 표는 판단에 쓰이지 않고, reviewer `Task 증가분`도 후보 diff가 이미 보여 주는 정보다.
3. DESIGN §3.1(`docs/core/design/03-budgets.md:5`)이 "Task는 이 파일을 고치지 않고 packet으로 받는다"고 적어 상한 값을 packet으로 받는 것처럼 읽힌다.

## 2. Task

### rule-only-packet — 코드 예산 절을 규칙 문장만으로 만든다

읽을 것: 본 설계 §0·§1, DESIGN §3.1(`docs/core/design/03-budgets.md` 첫 단락), DESIGN §3, `core/engine/line_packet.go`, `core/engine/attempt.go`의 `attemptState`, `core/engine/stages.go`의 reviewer packet 구성(`codeBudgetPacket(ctx, a, true)` 근처), `core/engine/line_budget_test.go`(`setLineFixture`·`TestPacketShowsCodeBudget`·`TestPacketBudgetUsesBaseInsteadOfWorkingEdits`), `core/agent/packet_test.go`의 `TestRoleCodeBudgetAuthority`.

구현:
- `line_packet.go`: `measureLineBase`와 그만 쓰는 `lineSource`를 지운다. `codeBudgetPacket`은 `deps.MeasureLines == nil`이면 지금처럼 아무것도 하지 않고, 아니면 통합 head의 `theora.budget.json`을 읽어 `ReadLineBudget`으로 검사한 뒤(오류는 그대로 반환) `a.packet.CodeBudget`에 지금의 끝 문장만 넣는다. `review` 인자와 증가분 계산을 없앤다. `lineNumber`는 `line_budget.go`의 오류 문구가 쓰므로 남긴다.
- `attempt.go`: `budgetBase` 필드를 지운다.
- `stages.go`: reviewer 직전의 `codeBudgetPacket(ctx, a, true)` 호출을 지운다. reviewer는 같은 `a.packet`을 받으므로, prepare(`inherit.go:46`)나 재시작 뒤 이어지는 attempt(`restart.go:114`)의 `taskPacket`이 채운 `CodeBudget`이 그대로 실린다.
- DESIGN §3.1 첫 단락의 "Task는 이 파일을 고치지 않고 packet으로 받는다"를 "Task는 이 파일을 고치지 않는다. packet의 `# Code size budget`은 이 규칙 문장만 싣고 현재 값·여유는 싣지 않는다"로 바꾼다 (같은 단락 끝의 "현재 값과 측정은 콘솔 설정의 코드 예산 카드에서 본다"는 그대로).
- production은 줄이는 변경이다 (약 50줄 삭제, 몇 줄 추가). 전체 검사는 gate가 한다. implementer는 `go test ./core/engine -run 'Packet|LineBudget|LineAuto|LineCounts|TaskWithoutLineBudget' -count=1`, `go test ./core/agent -run 'RoleCodeBudget' -count=1`, `go test ./cmd/theora -run 'LineBudgetProject' -count=1`만 돌린다.

완료 조건 테스트 (`core/engine/line_budget_test.go`):
- `TestPacketShowsCodeBudget`를 고친다: implementer와 reviewer 첫 요청 모두 `# Code size budget`과 지금의 끝 문장 네 구절(`이 상한은 전역 규칙이다.`, `` `theora.budget.json`을 고치지 않는다 ``, `엔진이 재서 기록하고 병합 때 상한에 더한다.`, ``표(`sqlite_tables`)·패키지 수(`core_packages`)를 늘리면 Maestro가 판단한다.``)을 담고, `여유`·`core_lines `·`Task 증가분`을 담지 않는다. 나머지 흐름(막힘 → 사람 승인 → 완료)은 그대로다.
- `TestPrepareDoesNotMeasureLines`(새로): `setLineFixture`의 `MeasureLines`를 호출 횟수를 세는 함수로 감싼다. implementer 첫 요청이 올 때 호출 횟수가 0이다. 그 Task가 gate에 이른 뒤에는 1 이상이다 (gate 직전 측정은 남아 있다).
- `TestPacketBudgetUsesBaseInsteadOfWorkingEdits`는 지운다 (base 측정이 없다).
- 기존 `TestTaskWithoutLineBudgetCanChangeBudgetNamedFile`, `cmd/theora` `TestLineBudgetProject*`(다섯 mode), `core/agent` `TestRoleCodeBudgetAuthority`, `line_auto_test.go`·`line_counts_test.go`는 고치지 않고 통과한다.

변경 허용 경로:
- `core/engine/line_packet.go`
- `core/engine/attempt.go`
- `core/engine/stages.go`
- `core/engine/line_budget_test.go`
- `docs/core/design/03-budgets.md`

touches: `core/engine/line_packet.go`, `core/engine/attempt.go`, `core/engine/stages.go`. deps: 없음.

brief — 왜: 새 attempt마다 prepare가 base 소스 934개를 파일마다 git 프로세스로 꺼내 줄 수를 세느라 약 26초 걸리고, 그 숫자는 packet 참고 문구에만 쓰인다. 무엇을: prepare의 사전 측정을 없애고 `# Code size budget` 절을 지금의 규칙 문장 하나로 만든다. 어떻게: `measureLineBase`·`budgetBase`·증가분 계산을 지우고 예산 파일 검사만 남기며, 끝 문장은 글자 그대로 둔다.

## 3. 설계 리뷰 네 질문

1. 엔진 밖 행위자: 사람이 `theora.budget.json`을 깨뜨리면 지금처럼 prepare가 실패한다. 줄 수가 넘는 변경은 지금처럼 gate 직전에 엔진이 재서 처리한다.
2. 엔진 자기 수정: `core/engine` 변경이라 착륙하면 재빌드된다. 이 Task 도중 엔진은 옛 바이너리로 돌고, 착륙 뒤 새 attempt부터 측정 없이 시작한다. 진행 중인 attempt는 prepare를 다시 하지 않으므로 영향이 없다.
3. 전환: DB·설정·예산 파일 형식이 그대로다. `budgetBase`는 메모리 값이라 저장된 것이 없고, 재시작 뒤 이어지는 attempt도 `restart.go:114`의 `taskPacket`으로 같은 규칙 문장을 받는다.
4. 다른 Goal: G-196 role-contracts-trim의 goal-review와 G-197 run-feedback-fixes의 goal-review touches에 `core/engine/stages.go`가 있다. 겹치면 엔진의 파일 대기가 순서를 정한다. `line_packet.go`의 끝 문장을 G-196 `TestRoleCodeBudgetAuthority`가 읽으므로 글자를 바꾸지 않는다.
