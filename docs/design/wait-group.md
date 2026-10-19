# 콘솔에서 대기와 준비를 대기 하나로 보이고 대기 묶음을 맨 아래에 둔다 (wait-group)

엔진의 `pending`(선행 Task가 안 끝남)과 `ready`(시작할 수 있음)는 스케줄러가 쓰는 구분이다. 사용자 눈에는 둘 다 "아직 안 도는 Task"라서 콘솔은 둘을 **대기** 하나로 보인다. 예외로 계약 1에서는 실제로 돌고 있는 Goal 리뷰도 `status=ready`일 수 있다(§18.5). 이 행은 지금도 힌트에 실행 진행을 보이며, 이제 상태도 `실행 중`으로 보인다. Task 보드 상태별 묶음은 지금 볼 것부터 놓고, 가장 긴 대기 묶음은 맨 아래로 보낸다.

이 파일이 이 Goal의 설계 정본이다.

## 0. 결과

사용자 검토(2026-10-19, main 25f5a891 화면)에서 나온 지적:
- Task 보드 상태별 묶음이 위에서부터 `대기 → 준비 → 실행 중 → 막힘 → 일시정지` 순이다. 보통 대기가 가장 길어서 실행 중·막힘을 보려면 스크롤해야 한다.
- 대기와 준비가 왜 나뉘는지 사용자가 알 수 없다. 준비도 파일 겹침·실행 슬롯·Goal 정지 때문에 바로 시작하지 않으니, 화면에서는 둘 다 기다리는 Task다. 내부 상태를 사용자에게 보일 필요가 없다.
- 왜 기다리는지는 지금 행 힌트(`선행 대기: …`, `파일 대기: …`, `Goal 종료됨 · …`)가 이미 보인다. 시작만 기다리는 Task에 "곧 시작" 같은 표시는 필요 없다.

결과(착륙 뒤 참이어야 하는 것):
1. 콘솔 어디에서도 Task 상태 `준비`를 보이지 않는다. 화면 상태는 `execution.active`면 `실행 중`, 아니고 `ready`면 `대기`이며 점·배지 색도 그 상태 색이다(대기는 `--pending`). 대상: 보드 상태별 묶음, Goal별 행 상태 배지, 그래프 카드 상태, 상세의 상태 배지, 행 aria-label, 헤더 상태 요약.
2. Task 보드 상태별 묶음은 화면 상태로 나누며 위에서부터 `실행 중 → 막힘 → 일시정지 → 대기`다. 실행 중 묶음은 헤더의 실행 중 숫자처럼 실제 active를 담는다. 일시정지는 지금처럼 실행 선택 자료가 있을 때만, 빈 묶음은 지금처럼 숨긴다. 대기 묶음 안 행은 Task seq 순이다(`pending`·`ready` 섞임).
3. 헤더 상태 요약(Task 보드와 작업 이력이 함께 쓰는 `#counts`)은 `실행 중 · 막힘 · 대기 · 완료` 순이고 `준비` 칸이 없다. 대기 숫자는 `pending + ready`다(프로젝트 화면 표·요약줄이 이미 이렇게 센다).
4. 실행 선택 자료가 없는 행에서 기다리는 이유가 없는 `ready` Task의 힌트(지금 `다음 선택 예정`)는 비운다. `선행 대기`·`파일 대기`·`Goal 종료됨`·`멈춤` 힌트와, 실행 선택 자료가 있는 행의 `executionHint` 전체(`실행 대기`·`시작 대기`처럼 사용자가 시작했는지를 알리는 문구 포함)는 그대로다.
5. 엔진 상태값, API(`counts`의 `pending`·`ready` 키, 행 `status`), 행 동작(시작·정지 버튼 판정)은 바꾸지 않는다. 바뀌는 것은 콘솔이 그리는 이름·색·순서뿐이다.

확인: 착륙 뒤 운영자가 Task 보드 상태별·Goal별·그래프와 Task 상세를 1440×900 라이트·다크로 캡처해 1~4를 본다. 자동 검사로 대신하지 않는다.

## 1. 부족한 것

- 1-1 `console.js` `board()`의 묶음 순서가 `['pending','ready','running','blocked']`(+`paused`)이고 원래 `status`로 나눈다. 계약 1의 active Goal 리뷰(`ready`)는 준비 묶음에 들어간다.
- 1-2 `index.html` `#counts`에 `pending`·`ready` 칸이 따로 있고 순서가 `대기·준비·실행 중·막힘`이다. `console.js`의 개수 채우기 두 곳(`header`와 Task 보드·작업 이력용 `browseHeader`)도 네 키를 따로 쓴다.
- 1-3 `views.js` `statusNames.ready`가 `준비`이고, `badge`·`groupRow`·그래프 카드 `data-status`·행 aria-label이 `ready`를 그대로 class·이름으로 쓴다. CSS의 상태용 `.ready` 규칙(배지·점·`status-tag`·그래프 점·개수 점)이 파랑(`--ready`)을 칠한다.
- 1-4 `taskHint`가 이유 없는 `ready`에 `다음 선택 예정`을 쓴다.
- 1-5 기준 문서가 `준비`를 화면 상태로 둔다: `docs/core/uiux-principles.md` 원칙 2의 "할 것"(`대기 → 준비 → 실행 중 → 막힘 → 완료 → 닫힘`)과 상태 이름 목록, `docs/core/ui-design-standard.md` §3.2 상태 색 표의 `준비` 행, `docs/core/design/18-console.md` §18.5의 "상태별은 대기→준비→실행 중→막힘".

## 2. 변경

- 화면 상태는 한 함수가 정한다: `execution.active`면 `running`, 아니고 `ready`면 `pending`, 나머지는 `status` 그대로. 이름·class·aria-label·묶음이 이 값을 쓰고, 그리는 곳마다 따로 분기하지 않는다. 행 동작·실행 판정·힌트 분기는 원래 `status`를 쓴다.
- `board()` 묶음은 화면 상태로 `running, blocked, (paused), pending`이다. 접힘 기억 키는 묶음의 화면 상태를 쓴다.
- `#counts`에서 `ready` 칸을 지우고 순서를 `running, blocked, pending`으로 바꾼다. 대기 숫자는 `pending+ready`다.
- `taskHint`의 기본 힌트를 빈 문자열로 바꾼다.
- 상태용 `.ready` CSS 규칙 중 쓰이지 않게 된 것은 지운다. `--ready` 토큰은 읽기 로그(`--log-read`)·시작 칩(`kind-start`)이 쓰므로 남긴다.
- 문서:
  - `uiux-principles.md` 원칙 2: 묶음은 지금 볼 것부터 놓고 가장 긴 대기는 맨 아래(`실행 중 → 막힘 → 일시정지 → 대기`, 끝난 것은 작업 이력)라고 고친다. 상세 탭 순서 문장은 그대로 둔다. 상태 이름 목록에서 `준비`를 빼고 "엔진의 ready는 화면에서 대기로 보인다"를 적는다.
  - `ui-design-standard.md` §3.2: 상태 표에서 `준비` 행을 빼고, `--ready`는 상태 색이 아니라 읽기 로그·시작 칩 색이라고 적는다.
  - `18-console.md` §18.5: 상태별 묶음 순서와 대기 합침, 헤더 상태 요약 순서를 위 결과대로 적는다.

## 3. 하지 않는 것

- 엔진·스토어의 `pending`/`ready` 상태와 전이, API 응답 모양, `theora status` CLI·Telegram 문구는 바꾸지 않는다.
- 대기 행에 "곧 시작" 같은 새 표시나 이유 칩을 더하지 않는다.
- Goal별 보기의 Goal 순서, 작업 이력의 표·정렬·동작은 바꾸지 않는다(공유 헤더 `#counts`는 결과 3대로 바뀐다).
- 새 테스트를 더하지 않는다. 기존 테스트가 옛 값(`준비` 이름, `data-count="ready"`, 묶음 순서, `다음 선택 예정`)을 고정하면 새 값으로 바꾼다(DESIGN §3.5의 spec이 바꾸는 동작). 전체 검사는 gate가 한다.

## 4. Task

1. **`wait-group` — 콘솔에서 대기와 준비를 대기 하나로 보이고 대기 묶음을 맨 아래에 둔다** (production 약 20~40줄 + 문서). 읽기: 이 설계 §0~3, `docs/core/design/18-console.md` §18.5, `docs/core/ui-design-standard.md` §3.2, `docs/core/uiux-principles.md` 원칙 2와 상태 이름 문단, DESIGN §3(§3.5). 코드: `cmd/theora/console/console.js`(`board`, 개수 채우기 두 곳), `cmd/theora/console/views.js`(`statusNames`, `badge`, `groupRow`, `taskHint`, 그래프 카드, 행 aria-label), `cmd/theora/console/index.html`(`#counts`), `cmd/theora/console/console.css`(상태용 `.ready` 규칙). 부족한 것: 1-1~1-5. 완료 조건: §0 결과 1~5가 코드와 문서에 반영되고, 옛 값을 고정한 기존 테스트가 새 값으로 바뀌어 gate가 통과한다. 리뷰 전 필수 검사는 `go test ./cmd/theora -run Console -count=1`이다. 변경 허용 경로: `cmd/theora/console/`, `cmd/theora/console_`(접두어, 테스트 포함), `docs/core/ui-design-standard.md`, `docs/core/uiux-principles.md`, `docs/core/design/18-console.md`. touches: `cmd/theora/console/console.js`, `cmd/theora/console/views.js`, `cmd/theora/console/index.html`, `cmd/theora/console/console.css`, `cmd/theora/console_project_route_test.mjs`, `cmd/theora/console_board_columns_test.mjs`, `docs/core/ui-design-standard.md`, `docs/core/uiux-principles.md`, `docs/core/design/18-console.md`. deps: 없음.
