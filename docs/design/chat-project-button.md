# 프로젝트 선택을 하단 버튼으로 바꾼다 (chat-project-button)

새 대화의 프로젝트 선택칸을 모델 선택 버튼과 같은 모양의 버튼 하나로 바꾸고, 입력창 밖 하단 맨 왼쪽에 배치한다.

## 0. 결과

- 원래 요청: “프로젝트는 버튼 하나만 놓고, 입력창 밖 하단 좌측 끝에 위치 시키고 싶어. 모델선택 버튼처럼 해놓으면 돼.” 사용자는 목업 배치에 동의했고, 이후 “일단 컴포넌트와 배치만 바꾸는 goal”로 범위를 좁히기로 확정했다.
- 결과: 새 대화의 프로젝트 선택칸을 모델 선택 버튼과 같은 모양의 버튼 하나로 바꾸고, 입력창 밖 하단 맨 왼쪽에 배치한다. 상단 `프로젝트` 라벨은 없애고, 선택된 프로젝트 이름 또는 기존 `프로젝트 선택` 문구를 버튼에 표시한다.
- 목록의 항목·순서·값, 프로젝트 기본값과 탐색·전송 의미, 선택기를 제공하는 조건은 유지한다. 오른쪽 Fast·모델·추론 조작은 바꾸지 않는다. 선행 Goal이 정한 작성값·모델 유지 동작도 그대로 사용한다.
- **리뷰 전 필수:** 구현자가 attempt worktree에서 `go run ./cmd/gatetest -timeout=45m ./cmd/theora`를 실행한다. 기존 TestConsoleNavigation의 실제 버튼·목록 이벤트로 프로젝트 선택, 빈 값의 기존 기본값 처리, 전송 출처, 키보드 선택·취소·포커스와 작성 연속성을 확인한다. 근거는 해당 완료 조건이 들어 있는 엔진 candidate gate의 후보 revision 결합 원문이다. 구현자 별도 출력은 그 근거를 대신하지 않는다. 전체 검사는 gate가 한다.
- 설계자 사전 실행: 이번 턴의 main에서 위 명령을 직접 실행했다. 원문은 `ok github.com/almightie0214/igor-theora/cmd/theora 130.619s`와 `end exit=0`이며 도구 exit도 0이었다. checkout 조회는 `## main...origin/main`, 검사 뒤 HEAD 조회는 `f20c14d8876c59e814428428697004d78b7dc152`였다. 이는 기존 검사 명령의 실행 가능성 확인이며 새 버튼의 구현 통과 증거는 아니다.
- **착륙 뒤 운영 관찰:** 이미 합의한 분담을 유지한다. Goal done 뒤 운영 세션이 새 UI 판본으로 [REVIEW-PROTOCOL §8](../../docs/core/REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자)에 따라 headless Chromium/Edge에서 1440×900, 1024×768, 390×844(CSS px) × 라이트·다크를 캡처한다. 입력창 밖 아래 맨 왼쪽의 단일 버튼, 모델 버튼과 같은 외형, 오른쪽 도구와 비겹침, 모델 접힘 밖 노출, 긴 이름·목록 끝 접근, 브라우저 확대 200%·글자만 200%에서 잘림 여부를 확인한다. 크기는 기존 UI 검수 기준이며 새 breakpoint가 아니다.
- **착륙 뒤 운영 관찰 — 실제 조작:** 캡처 전달 뒤 코리스님이 실제 브라우저의 마우스·키보드·터치·한글 IME로 선택·취소·포커스·작성 연속성을 확인한다. 운영 세션은 판본·브라우저·글꼴·기기·입력 방식·캡처·사용자 결과와 미확인을 `.theora/evidence/chat-project-button/`에 남기고 전달한다. 사용하지 못한 입력 방식은 미확인으로 적는다. 아직 화면·실제 조작 관찰은 수행하지 않았다.

## 1. 부족한 것

1-1. 프로젝트 선택기가 입력 상자 위 label/select다. `cmd/theora/console/design.js.d/14-draw.js:63-69`가 이를 `.design-input` 앞에 삽입한다. 입력 상자 뒤의 `#design-tools`와 오른쪽 모델 영역은 이미 있다(`cmd/theora/console/design.js.d/00-templates.js:30-36`). 같은 도구 줄의 첫 위치로 옮겨야 한다. 담당: project-button.

1-2. 버튼형 선택 목록과 그 입력 처리가 필요하다. 기존 모델의 열기·닫기·키보드·선택 경계는 `cmd/theora/console/design.js.d/24-models.js:48-81,94-119`에 있다. 공용 목록 표면·항목은 `cmd/theora/console/console.css.d/18-settings-menus.css:23-38,49-53`, 도구 줄·모델 버튼은 `cmd/theora/console/console.css.d/38-design.css:111-129`를 재사용할 수 있다. `V.placeSurface`와 셸의 열린 popover 재배치도 이미 있다(`cmd/theora/console/views.js.d/10-shell.js:5-25`, `cmd/theora/console/console.js.d/20-viewport.js:13-19`). 새 범용 선택기나 viewport 측정기는 필요하지 않다. 담당: project-button.

1-3. UI 교체를 선택 의미 변경으로 번지지 않게 해야 한다. 현재 선택기는 새 대화이고 프로젝트 목록이 있을 때만 생성하며 빈 값 `프로젝트 선택` 항목도 있다(`cmd/theora/console/design.js.d/14-draw.js:64-69`). 빈 값은 `chatPath(0,'')`로 이동하고, 라우터는 보드 project를 유지해 기본값으로 사용한다(`cmd/theora/console/design.js.d/00-templates.js:26`, `cmd/theora/console/console.js.d/08-route-apply.js:5,87`). 전송의 미선택 검사는 `#design-project` 존재와 chatSource를 사용한다(`cmd/theora/console/design.js.d/30-send.js:57-59`). 새 버튼에서도 이 계약을 유지해야 한다. 담당: project-button.

1-4. 기존 동작 테스트는 select의 value/onchange를 직접 조작한다(`cmd/theora/console_route_design_source_test.mjs:21-34,60-64`). 실제 버튼 조작으로 준비를 바꾸고 목록 취소·키보드 경계를 검사해야 한다. 기존 계약 연결은 `cmd/theora/contracts_test.go:409-413`, 목록 설명은 `docs/core/TESTS.md:273`, 실행 정의는 `theora.gate.json:2-8`에 있다. 현재 규칙은 `docs/core/design/20-design-chat.md:164,176,184`이며 같은 Task에서 선택기의 표시·조작 문단을 고친다. 담당: project-button.

1-5. 별도 확정 Goal의 작성값 변경을 되돌리면 안 된다. `docs/design/chat-frame-keep.md:57-79,126-139`는 new-chat-keep이 새 작성값 키 0, 프로젝트 전환 때 글·첨부·모델 유지와 그 테스트를 소유한다고 정한다. 이는 현재 구현 완료의 증거가 아니다. 해당 Task에 의존해 착륙한 동작을 재사용하고 이 Goal에서는 저장 키나 모델 정책을 구현하지 않는다. 담당: project-button.

## 2. 컴포넌트와 배치

- `bindProject`가 기존 상단 label/select 대신 버튼과 그 선택 목록을 만든다. 기존 호출 위치를 유지하고 `#design-tools`의 첫 위치에 삽입한다. `.design-compose` 밖이며 오른쪽 `#design-model-tools`의 형제다. 새 대화·프로젝트 목록 존재라는 기존 생성 조건은 유지한다.
- 트리거 id는 `design-project`를 유지해 기존 전송 검사와 연결한다. 버튼은 type=button이며 현재 출처에 대응하는 프로젝트 이름, 미선택이면 `프로젝트 선택`을 표시한다. 별도의 보이는 `프로젝트` 라벨은 두지 않는다. 접근 이름에는 프로젝트 선택이라는 목적과 현재 값을 알린다.
- [UI 디자인 표준](../../docs/core/ui-design-standard.md) §3.7·§5.7·§5.10·§6·§7의 외형, [UI/UX 원칙](../../docs/core/uiux-principles.md) §4·§7·§11–14의 동작을 따른다. `38-design.css`에서 기존 모델 버튼 선언을 프로젝트 버튼에도 적용하여 같은 글자·높이·테두리·여백·포커스 모양을 사용한다. 기존 SVG chevron을 사용하고 기호 문자를 아이콘으로 쓰지 않는다.
- 오른쪽 도구의 margin-left:auto와 기존 줄바꿈을 유지한다. 프로젝트 버튼은 모델 접힘 안으로 넣지 않는다. 긴 이름은 버튼에서 말줄임하되 전체 이름을 접근 이름과 기존 툴팁 경계로 제공하고, 열린 목록에서도 포커스·터치로 전체 이름을 확인할 수 있게 한다. 터치 대상과 글자 확대는 기존 표준을 따르며 새 breakpoint·고정 좌표를 만들지 않는다.
- 목록은 원래 입력부 DOM 안의 native popover=auto로 열고 `.model-menu`, `.menu-item`, `.menu-check`, `.menu-label`의 기존 표면을 재사용한다. 새 CSS는 프로젝트 버튼·목록의 좁은 범위에 둔다. `V.placeSurface`로 배치하고 기존 셸의 viewport 반응을 사용한다. 메뉴가 입력부 스크롤에 잘리지 않도록 top layer를 사용하며 입력부 높이 정책은 바꾸지 않는다. 검색·새 그룹·프로젝트 관리 버튼은 추가하지 않는다.

## 3. 선택 동작과 유지할 경계

- 항목은 기존과 동일하게 빈 값 `프로젝트 선택` 하나 다음에 options.projects의 프로젝트들을 같은 순서·이름·id로 놓는다. `프로젝트 없음` 항목으로 바꾸지 않는다.
- 확정은 기존 `navigate(chatPath(0, value)).catch(fail)` 경계를 사용한다. 표시만 먼저 다른 프로젝트로 바꾸지 않고 라우팅 결과의 출처로 다시 그린다. 같은 항목의 재선택은 닫기만 한다. 이동 실패는 기존 오류 경로로 알리며 임의 기본값·재시도를 추가하지 않는다.
- 빈 항목은 ‘명시적 미선택’이 아니다. 보드 필터에 프로젝트가 남아 있으면 그 프로젝트로 돌아가고, 보드가 전체이면 미선택이 된다. 그때의 전송 거부와 기본값 처리는 기존대로다. 라우터·chatPath·전송 payload·API·DB를 변경하지 않는다.
- 트리거는 aria-haspopup=listbox·aria-expanded·aria-controls, 목록은 role=listbox, 항목은 role=option·aria-selected를 쓴다. 버튼 클릭·Enter·Space 또는 위/아래 화살표로 열고 현재 항목에 포커스를 둔다. 목록에서 위/아래·Home·End는 활성 항목만 바꾸며 클릭·Enter·Space가 확정한다. IME 조합 키는 선택 단축키로 소비하지 않는다.
- Esc·바깥 누름은 선택하지 않고 닫으며 현재 보이는 트리거에 포커스를 돌린다. Tab은 닫기만 하고 다음 포커스를 빼앗지 않는다. 닫힌 목록은 선택 이벤트를 받지 않는다. 비동기 toggle은 실제 열림 상태를 읽어 빠른 닫힘·재열림을 잘못 처리하지 않는다. 선택 뒤 그리기로 버튼이 교체되면 같은 새 대화 화면의 현재 버튼에 포커스를 돌리고 다른 화면으로 떠났으면 강제하지 않는다.
- 열기·닫기·활성 항목 이동·viewport 변화만으로 navigate·전송·모델 저장·작성값 초기화를 하지 않는다. 선택 확정 뒤의 작성값과 모델은 선행 `chat-frame-keep/new-chat-keep`의 경계를 그대로 사용한다. 해당 Goal의 §4와 Task 단락을 읽고, 그 변경을 이 Task에서 선행 구현하거나 과거 키·초기값으로 되돌리지 않는다.
- 기존 대화 표시 여부, 첫 전송 수용·결과 미확인·입력부 채택 수명은 바꾸지 않는다. 대화 생성 뒤 소속 고정 기능이나 별도 읽기 전용 소속 표시는 추가하지 않는다.
- 같은 Task에서 DESIGN §20.9의 프로젝트 선택 UI·설정 줄·목록 조작 문장을 현재 동작으로 고치고, UI 표준 §5.7·§5.10에 하단 프로젝트 트리거·선택 목록의 외형을 반영한다. 다른 작성값·그룹·모델 문단은 유지하며 DESIGN에서 Goal 파일을 가리키지 않는다. TESTS.md의 ConsoleNavigation 설명에 실제 버튼 선택·취소 계약을 반영한다.

## 4. 하지 않는 것

- 프로젝트 없는 대화·planning kind·별도 그룹, 대화 소속 고정·변경·이전, Goal 등록 정책, 기획 모드, 저장 구조·HTTP 입력·라우팅 의미·엔진·실행 계약·운영 전환은 이번 Goal에서 하지 않는다.
- r3의 planning-store·planning-context·planning-api·planning-list Task는 이 수정 초안에 포함하지 않는다. r3 리뷰 지적 1의 원인은 새 저장 의미와 실제 운영 엔진 지원 판본을 함께 보장하지 못한 것이었다. 이번에는 그 기능·저장 의미 자체를 범위에서 제외하므로 전환 설계를 덧붙여 해결하지 않는다.
- r2의 빈 항목 선택을 항상 미선택 복귀라고 한 약속은 제거한다. §3에 현재 기본값 동작을 명시하고 이를 바꾸지 않는 검사로 제한한다.
- 새 작성값 키·모델 저장·대화 목록 그룹은 선행/기존 소유자가 맡으며 중복 구현하지 않는다. 기존 첫 전송의 선택기 수명 등 인접 동작도 재설계하지 않는다.
- 새 역할·도구·일반화된 선택기·공용 셸 변경·검색·정렬·새 재시도는 만들지 않는다. 전역 예산 파일·gate 정의·운영 DB·설정은 변경하지 않는다. 부족한 것 1-1부터 1-5는 아래 단일 Task에 배정한다.

## 5. Task

1. **`project-button` — 프로젝트 선택을 하단 버튼으로 바꾼다** (약 280줄) — 이 설계 §0–4. 부족한 것: 1-1, 1-2, 1-3, 1-4, 1-5. 완료 조건 테스트: **리뷰 전 필수**, 구현자가 attempt worktree에서 기존 TestConsoleNavigation / console_route_design_source_test.mjs의 select 조작을 실제 버튼 열기·항목 선택으로 바꾸고 다음을 검사한다. (a) 기존 순서·값으로 고른 프로젝트가 주소·버튼 표시·첫 전송 출처에 반영된다. (b) 보드 필터가 있는 상태에서 다른 프로젝트를 골랐다 빈 항목을 고르면 보드 기본값으로 돌아가고, 전체 필터에서 빈 항목을 고르면 미선택이며 전송 요청이 나가지 않는다. (c) 화살표·Home·End 후 Enter·Space로 선택할 수 있고 Esc·바깥 누름·Tab은 선택과 작성값을 바꾸지 않는다. 닫힌 목록은 선택하지 않으며 선택·Esc 뒤 현재 버튼으로 포커스가 이어지고 Tab은 다음 포커스를 유지한다. (d) 메뉴 취소·viewport 변화는 출처·작성값·모델·쓰기 요청을 바꾸지 않는다. (e) 선행 new-chat-keep의 글·첨부·모델 유지 및 전송 뒤 정리 단언은 새 버튼 조작에서도 유지하며 기존 대화 출처별 격리 검사를 약화하지 않는다. (f) 선택 이동 조회가 실패하면 기존 오류가 표시되고 다른 출처로 전송하지 않으며, 늦은 메뉴 닫힘이 다른 화면의 포커스를 빼앗지 않는다. 명령은 `go run ./cmd/gatetest -timeout=45m ./cmd/theora`이며 근거는 해당 계약을 포함한 엔진 candidate gate 원문이다. 전체 검사는 gate가 한다. 외형·배치는 §0의 착륙 뒤 운영 관찰로 확인한다. 변경 허용 경로: `cmd/theora/console/design.js.d/14-draw.js`, `cmd/theora/console/console.css.d/38-design.css`, `cmd/theora/console_route_design_source_test.mjs`, `docs/core/design/20-design-chat.md`, `docs/core/ui-design-standard.md`, `docs/core/TESTS.md`. touches: `cmd/theora/console/design.js.d/14-draw.js`, `cmd/theora/console/console.css.d/38-design.css`, `docs/core/design/20-design-chat.md`, `docs/core/ui-design-standard.md`, `docs/core/TESTS.md`. deps: `chat-frame-keep/new-chat-keep`.

brief — 왜: 上단 라벨·선택칸이 사용자가 원하는 단일 하단 버튼과 다르다. 무엇을: 선택 의미를 유지하면서 입력창 밖 아래 맨 왼쪽에 모델 버튼과 같은 프로젝트 버튼을 둔다. 어떻게: 기존 bindProject·도구 줄·목록 표면·V.placeSurface·navigate를 사용하고 선행 작성값 경계를 그대로 두며 DESIGN §20.9와 UI 표준 §5.7·§5.10을 함께 고친다.
