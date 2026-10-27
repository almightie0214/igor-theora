---
description: Task 보드·상세의 실행 버튼과 다시 시작(restart) 동작, 동작 열 폭, 본문 여백, 상세 머리 줄, 우선순위 패널과 상세의 자리, 순서 이동 손잡이 드래그를 현재 코드 기준으로 설명한다
---

# 콘솔 보드와 Task 상세

설계 근거는 `docs/design/console-trim.md`(`start-unblocks`, `board-trim`), `detail-head-line.md`, `priority-handle-drag.md`, `priority-over-detail.md`이고 현행 규칙은 DESIGN §18.4~§18.7·§18.11, `docs/core/ui-design-standard.md`다. 콘솔 전체 구조는 [[console-ui]]를 본다.

## 막힌 Task의 "다시 시작" (restart)

**왜.** 막힌 Task를 다시 돌리려면 예전에는 `재시도`와 `시작`을 두 번 눌러야 했고 두 요청이 갈라질 수 있었다. 그렇다고 일반 `start`가 막힘을 풀면 일괄 시작이 확인창을 연 뒤 막힌 대상까지 풀어 버린다. 그래서 막힘을 푸는 동작을 `start`와 분리했다.

**현재 동작.**
- 실행 요청의 동작은 `start`·`stop`·`restart`다. `restart`는 `scope:task`에서만 받는다 (`core/store/execution.go` 40행 부근의 검증, `cmd/theora/console_execution.go` 63행 부근). 다른 범위의 `restart`는 콘솔에서 400, 저장소에서 거부다.
- store는 같은 transaction에서 대상을 본다. closed가 아닌 blocked이면 기존 `Retry` 전이(attempt 0, 의존이 남으면 pending 아니면 ready, `operator_action` retry 기록)를 적용하고 이어서 실행 선택을 저장한다. 막혀 있지 않으면 `start`와 같다. 같이 선택되는 선행 Task의 막힘은 풀지 않는다. generation 불일치·쓰기 실패는 막힘도 선택도 바뀌지 않는다 (`core/store/execution.go`의 88행 분기, `actions.go`에서 `Retry`의 본문을 transaction을 받는 `retryTask`로 분리).
- 일반 `start`(Task·Goal·프로젝트 범위, 묶음 일괄 시작, CLI)는 막힘을 풀지 않는다. 사람이 막힌 것을 보고 누른 버튼만 질문·작업을 버린다 ([[task-lifecycle]]).
- 콘솔 행·상세는 blocked Task에 선택 여부와 관계없이 `restart`(아이콘 play, 이름 `다시 시작`, 설명 "막힘을 풀고 이 Task를 처음부터 다시 시작합니다. 남은 질문·작업은 버립니다.")를 보낸다 (`views.js.d/16-board.js`의 `taskExecution`). 콘솔의 별도 재시도 버튼과 `50-detail.js`의 재시도 전송은 지워졌다. 서버 `/task/retry`, CLI `task retry`, Maestro의 `retry`는 그대로 남아 다른 경로가 쓴다.
- 요청 중 의도 판정 `groupOn`(`console.js.d/04-execution.js`)은 대기 중인 동작이 `stop`이 아니면(`start`·`restart`) 켜짐으로 센다. Goal·프로젝트 전체 토글과 상태별 묶음 머리가 이 판정을 공유하므로, 응답을 기다리는 사이 SSE가 행을 다른 묶음으로 옮겨도 묶음 동작이 뒤집히지 않는다. 묶음·전체 전송이 보내는 동작은 계속 `start`/`stop`이다.

## 동작 열과 본문 여백

- `table.js`의 `columns.actions`는 기본·최소 폭이 68이다(터치 대상 44 + 칸 좌우 12×2). 상태별·Goal별 보드(`board`, `goals`)의 `saved` 열에서 `actions`를 뺐으므로 폭은 저장되지 않고 새로 열 때마다 바닥과 내용 폭에서 시작한다. 이전에 저장된 128은 `readWidths`가 `saved`만 읽어서 무시된다. 이유는 열 경계를 한 번 확정하면 모든 열 폭이 저장되어 기본값을 줄여도 화면이 바뀌지 않았기 때문이다. MCP·계정·프로젝트 표의 동작 열은 바뀌지 않았다.
- 정밀 포인터(`hover: hover` + `pointer: fine`)에서 목록 본문 `#content`의 오른쪽 padding은 4px다 (`console.css.d/30-models.css`의 마지막 줄, 900px 미만 규칙보다 뒤). 세로 스크롤이 바깥 `#content-wrap`에 생겨 이 여백이 표와 스크롤바 사이에 남기 때문이다. 터치 배치(16·12)와 설정·대화 화면의 0 여백은 그대로다.
- 폭·여백의 px 값은 자동 단언하지 않고 diff 리뷰와 착륙 뒤 캡처로 확인한다 ([[gate-and-quality-rules]]). 이 위키는 실제 화면 측정을 하지 않았다.

## Task 상세 머리 줄

넓은 화면의 상세에서 버튼만 있던 위쪽 줄을 없애고, 동작 버튼·확대·닫기를 맥락 줄(`프로젝트 · Goal 번호 · Goal 이름`) 오른쪽 끝에 붙였다. 맥락 줄이 길면 버튼 앞에서 말줄임한다. 제목 줄은 패널 폭을 다 쓰며, 좁은 배치(내용 폭 900·689 미만)와 프로젝트 상세·우선순위 패널은 바뀌지 않았다. 구현은 `console.css.d/14-detail.css`의 `#detail>.detail-head` grid(`minmax(80px,1fr) auto`)와 `.detail-context` 말줄임 규칙이다 (`detail-head-line` Goal).

## 우선순위 패널과 Task 상세의 자리

**왜.** 보드 오른쪽 자리는 우선순위 패널과 Task 상세가 번갈아 쓴다. 예전에는 보이는지 판정이 두 곳에 있었고 `우선순위` 버튼의 눌림 표시와 토글은 저장된 켜짐 값만 봤다. 그래서 상세가 열린 채 버튼이 눌려 보이고, 누르면 보이지도 않는 패널을 끄는 동작이 됐다.

**현재 동작.** 오른쪽 자리는 마지막에 연 쪽이 쓴다.
- 판정은 `priorityPanelShown()` 하나다: 보드 화면(`screen==='tasks'`)이고 `state.priorityPanel`이 켜졌으며 `state.selected`가 없을 때 보인다 (`console.js.d/30-goal-board.js`). `paintPagePanel`(`38-project-panel.js`)이 이 값으로 `#page-detail` 숨김과 버튼 `aria-pressed`를 정하고, 상세를 여는 `revealDetail`(`50-detail.js`)도 `paintPagePanel`을 거쳐 패널을 숨긴다.
- `togglePriorityPanel`은 `open=!priorityPanelShown()`으로 정한다. 상세가 열려 있으면 `closeTaskDetail`(`14-panels.js`, 닫기 버튼과 같은 경로: 초안 저장·주소를 목록으로 교체·선택 해제)로 닫고 `priorityPanel`을 `on`으로 저장한 뒤 포커스를 `#priority-title`에 둔다. 상세가 없으면 기존처럼 열기·닫기 토글이다. `⋯` 메뉴에 접힌 버튼도 같고 메뉴는 닫힌다.
- 우선순위가 켜진 채 Task를 열면 패널만 숨고 저장값은 `on`으로 남으며 버튼 `aria-pressed`는 `false`다. 상세를 닫거나 뒤로 가면 패널이 돌아온다. 새 문구·저장 키·서버 요청은 없다.
- 패널과 상세를 나란히 보이는 배치와 작업 이력·프로젝트 화면 변경은 하지 않기로 했다.

자동 단언은 `cmd/theora/console_board_columns_test.mjs`의 우선순위 패널 블록이 맡고, 실제 창 캡처 확인은 착륙 뒤 운영자 몫이다. 이 위키는 그 테스트를 실행하거나 화면을 보지 않았다. 규칙 문장은 DESIGN §18.5, `docs/core/ui-design-standard.md`, `docs/core/TESTS.md`에 있다.

## 순서 이동 손잡이 드래그

Goal 우선순위·역할 표·계정 표는 공용 드래그(`console.js.d/44-drag.js`의 `dragKinds`)를 쓴다. 각 항목은 `handle`(행), `touch`(손잡이 `.order-handle`), 제외 선택자(`skip`), `drop` 콜백을 가진다. `priority-handle-drag` Goal은 마우스·펜으로 손잡이를 잡아도 행 본문을 끈 것과 같은 드래그·drop·저장 경로를 타게 했다. 예외는 손잡이가 아닌 버튼·링크·입력·라벨과 각 목록의 기존 제외(역할 표의 모델 메뉴·강도 조절, 우선순위의 `x`)다. 현재 코드의 손잡이 판정 세부는 이 페이지가 확인하지 못했으니 `44-drag.js`를 직접 본다.
