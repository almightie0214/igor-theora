# 일시정지한 Task를 실행 중 묶음에 그대로 둔다 (paused-in-running)

Task 보드 상태별에서 실행 중인 Task를 일시정지하면 그 행이 실행 중 묶음에서 일시정지 묶음으로 옮겨 간다. 방금 누른 행이 다른 자리로 가서 눈으로 다시 찾아야 한다. 일시정지는 돌던 Task를 사용자가 멈춘 상태이고 다시 시작하면 실행 중으로 돌아가므로, 같은 묶음에 두고 배지·힌트로만 구분한다.

이 파일이 이 Goal의 설계 정본이다. `wait-group`(G-220)이 정한 화면 상태·묶음 순서 위에서 바꾼다.

## 0. 결과

사용자 검토(2026-10-19, G-220 설계 뒤): 실행 중 Task를 일시정지하면 행이 실행 중에서 일시정지 묶음으로 내려가 불편하다.

엔진에서 `paused`가 생기는 경우는 시작한 적 있는 실행 중 Task를 사용자가 멈출 때와 돌던 Goal 리뷰를 멈출 때다(`core/graph/transition.go` `executionTransition`). 다시 시작하면 `running`으로 돌아간다. 예외로 attempt 0인 백그라운드 Goal 리뷰는 `ready`로 돌아간다.

결과(착륙 뒤 참이어야 하는 것):
1. Task 보드 상태별 묶음은 위에서부터 `실행 중 → 막힘 → 대기` 세 개다. 일시정지 묶음은 없다.
2. `paused` Task는 실행 중 묶음에 들어간다. 상태별 행은 지금처럼 배지·점 없이 힌트(`일시정지 · …`)와 aria-label의 상태 이름(`일시정지`)으로 멈춘 것을 보인다. 새 표시는 더하지 않는다. 실행 중 묶음 안 순서는 Task seq 순이며 멈추거나 다시 시작해도 행이 묶음을 옮기지 않는다.
3. 실행 중 묶음 머리의 숫자는 묶음 안 행 수(active + paused)다. 헤더 상태 요약의 `실행 중` 숫자는 지금처럼 실제 active만 센다(§18.5 "running은 실제 active를 세며 paused를 포함하지 않는다").
4. 그 밖의 화면(Goal별·그래프·상세)의 상태 표시는 바꾸지 않는다. 엔진 상태값·API·행 동작은 바꾸지 않는다.

확인: 착륙 뒤 운영자가 실행 중 Task 하나를 일시정지·다시 시작하며 Task 보드 상태별을 1440×900으로 캡처해 행이 실행 중 묶음에 남는지 본다. 자동 검사로 대신하지 않는다.

## 1. 부족한 것

- 1-1 `console.js` `board()`가 실행 선택 자료가 있으면 `paused` 묶음을 따로 만든다(`statuses.push('paused')`, `group-paused`).
- 1-2 기준 문서가 일시정지 묶음을 둔다: `docs/core/design/18-console.md` §18.5 상태별 문장, `docs/core/uiux-principles.md` 원칙 2의 묶음 순서.

## 2. 변경

- `board()` 묶음은 `running, blocked, pending`이고 실행 중 묶음은 화면 상태가 `running`인 행과 `paused` 행을 모은다. 상태 이름·배지를 정하는 화면 상태 함수는 바꾸지 않는다(묶음 배정만 바꾼다). `group-paused` 행과 그 숨김 분기는 지운다.
- 문서: §18.5 상태별 문장을 "실행 중(일시정지 포함) → 막힘 → 대기, 묶음 숫자는 행 수, 헤더 실행 중 숫자는 active만"으로, 원칙 2의 묶음 순서에서 일시정지를 빼고 "일시정지는 실행 중 묶음에 남는다"를 적는다.

## 3. 하지 않는 것

- 일시정지 배지·색·힌트 문구, 헤더 상태 요약 순서·숫자는 바꾸지 않는다.
- 새 테스트 함수를 더하지 않는다. 기존 테스트가 옛 값(`group-paused`, 일시정지 묶음 순서)을 고정하면 새 값으로 바꾼다(DESIGN §3.5). 기존 상태별 묶음 검사(`console_board_columns_test.mjs`·`console_project_route_test.mjs`)의 fixture에 paused 행을 더해 실행 중 묶음 소속과 묶음 숫자를 확인하는 단언은 더할 수 있다. 전체 검사는 gate가 한다.

## 4. Task

1. **`paused-in-running` — 일시정지한 Task를 실행 중 묶음에 그대로 둔다** (production 약 5~15줄 + 문서). 읽기: 이 설계 §0~3, G-220 설계 `docs/design/wait-group.md`, `docs/core/design/18-console.md` §18.5, `docs/core/uiux-principles.md` 원칙 2, DESIGN §3(§3.5). 코드: `cmd/theora/console/console.js`(`board`). 부족한 것: 1-1~1-2. 완료 조건: §0 결과 1~4가 코드와 문서에 반영되고, 옛 값을 고정한 기존 테스트가 새 값으로 바뀌어 gate가 통과한다. 리뷰 전 필수 검사는 `go test ./cmd/theora -run Console -count=1`이다. 변경 허용 경로: `cmd/theora/console/`, `cmd/theora/console_`(접두어, 테스트 포함), `docs/core/uiux-principles.md`, `docs/core/design/18-console.md`. touches: `cmd/theora/console/console.js`, `cmd/theora/console_project_route_test.mjs`, `cmd/theora/console_board_columns_test.mjs`, `docs/core/uiux-principles.md`, `docs/core/design/18-console.md`. deps: `wait-group/wait-group`.
