# 대화 입력창과 모델 패널을 시안에 맞춘다 (chat-design-align)

PC 입력창의 중심을 맞추고, 배경 없는 보내기·정지 아이콘과 시안에 가까운 모델 설정·목록을 입력창 위의 공통 하단에 배치한다.

## 0. 결과와 확인

### 사용자 요청과 결정
- 첨부 773의 위쪽 시안을 최대한 재현한다. 단, 두 모델 패널은 **아랫선을 맞추고 공통 아랫선은 입력창 상단 테두리보다 위**에 둔다. 목록 열기·검색으로 설정이 움직이지 않는다.
- 첨부 775에서 처진 프로젝트·첨부·입력 글자·모델의 중심을 맞춘다. 한 줄은 같은 세로 중심, 여러 줄은 마지막 조작 줄의 중심을 사용한다.
- 프로젝트 선택은 새 대화에만 보인다. 첫 전송 수용 후에는 선택기와 빈 자리까지 없앤다.
- 첨부 776의 방향으로 모델 트리거는 평소 배경·테두리 없는 보조색 글자로 둔다. 보내기는 위 화살표, 정지는 속이 빈 사각형의 선 아이콘이다. 버튼 배경을 채우지 않으며 컨텍스트 고리가 유일한 원형 테두리다.
- 사용자의 결정에 따라 PC 입력부와 모델 설정·목록에는 별도의 키보드 포커스 강조 테두리·고리를 두지 않는다. Tab·Enter·Esc·화살표, 접근 이름, 기존 포커스 복귀는 제거하지 않는다. 해당 좁은 예외를 UI 기준에도 반영한다.
- 완료 Goal의 약속 복원이 아니라 새 외형·배치 사양이므로 defect_of는 비운다.

### 관찰 가능한 결과
1. PC 입력부 최대 880px와 답 영역 폭은 유지한다. 프로젝트·첨부·수정 닫기·입력 글자·모델·동작 자리의 중심을 같은 조작 줄에서 맞추고 개별 top/translate 보정을 쌓지 않는다.
2. 기존 대화 진입·첫 전송 수용·뒤 상세 조회 실패·대화 이동에서도 프로젝트 선택이 기존 대화에 남지 않는다. 새로 작성한 글·Blob·모델·선택 범위·출처는 보존한다.
3. 보내기·정지·정리 spinner 전환에도 PC 36px 컨텍스트 고리·채움·읽기 값의 위치와 크기는 유지된다. 빈 입력·결정 대기의 표시와 잠금 의미는 그대로다.
4. 모델 설정의 강도/모델 두 줄과 번개, 연속 트랙·채움·단계 점·테두리 손잡이, 컨텍스트 구분선, 검색 안내·결과 수, 배경 띠 없는 제공자 머리, 선택 틴트와 오른쪽 체크를 위쪽 시안에 맞춘다. 실제 모델·지원 단계·사용량은 예시 값으로 바꾸지 않는다.
5. 두 패널은 입력 상자의 실제 상단 테두리 위에서 하단 정렬한다. 검색 결과가 줄거나 0개가 되어도 설정 위치와 공통 하단은 유지한다. 짧은 화면에서는 위쪽 가용 높이 안에서 각 표면을 스크롤한다.

### 확인 방법과 현재 확인 상태
- **검토 전 필수:** 각 Task의 checks를 후보 gate가 실행하고 독립 검토자는 후보 revision에 묶인 출력과 diff를 확인한다. TestConsoleChat의 실제 이벤트·전송 수용·대화 이동·모델 검색/선택과 TestConsoleScreen의 컨텍스트/동작 전환을 재사용·보강한다. 외형·px·폭·정렬은 DOM 단언으로 고정하지 않는다. 전체 검사는 gate가 한다.
- **기준 실행:** 설계자가 `git branch --show-current`로 `main`과 exit 0을 확인했다. `go test ./cmd/theora -run ^(TestConsoleChat|TestConsoleScreen)$ -count=1`의 실제 출력은 `ok   github.com/almightie0214/igor-theora/cmd/theora  19.627s`, exit 0이었다. 이는 현재 기준의 실행 가능성만 확인한 것이며 후보/화면 통과가 아니다. packet의 Base 확인은 실패 상태다.
- **착륙 뒤 운영 관찰:** [REVIEW-PROTOCOL §8](../../docs/core/REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자)에 따라 착륙 확인 담당이 새 UI 판본을 격리 fixture의 Chromium/Edge에서 확인한다. 1440×900·1024×768·390×844 × 라이트/다크를 캡처하고 PC의 한 줄/여러 줄·새/기존 대화·보내기/정지/정리·목록 열림/검색/빈 결과를 직접 조작한다. 중심 정렬, 공통 하단과 입력창 상단의 관계, 선택 행·슬라이더·고리 가독성을 캡처와 요소 경계 측정으로 비교한다. 브라우저 배율·실제 글꼴·화면 크기와 확인/미확인을 `.theora/evidence/chat-design-align/`에 남기고 사용자에게 캡처를 보낸다. 브라우저를 못 쓰면 미확인으로 남기며 gate로 대신하지 않는다. 실제 터치·IME·보조기기는 사전 필수가 아니며 미확인으로 구분한다. 현재 화면 검수는 미실행이다.

## 1. 현재 상태와 부족한 것

1-1. `.design-compose`와 `.design-compose-row`의 flex-end, 28px textarea, 36px 동작 자리와 프로젝트의 align-self:end는 서로 다른 높이의 바닥을 맞춘다. 이 구조가 중심을 다르게 만든다. `cmd/theora/console/console.css.d/38-design.css:163–176,248–270`. 담당: entry-line.

1-2. `bindProject`는 기존 id면 반환하지만 기존 선택기를 정리하지 않는다. 첫 수용은 adopt에서 chatID를 먼저 바꾸므로 다음 draw가 sameChat로 판단하여 입력 DOM을 유지할 수 있다. 생성 때만 표시 수명을 관리하는 구조의 누락이다. `cmd/theora/console/design.js.d/14-draw.js:31–59,74–85`, `cmd/theora/console/design.js.d/30-send.js:108–117`. 작성값·Blob 이동은 기존 `acceptedCompose`가 소유한다. `cmd/theora/console/design.js.d/10-compose.js:110–126`. 사용자 화면의 발생 경로 자체는 아직 재현하지 않았으며 이 코드 경계를 회귀 시나리오로 확인한다. 담당: entry-line.

1-3. 템플릿의 btn-accent와 send 아이콘에 더하여 최종 CSS가 배경·정지 rect fill을 지정한다. square SVG 자체는 선 아이콘이다. 앞쪽 CSS만 고치면 최종 규칙이 다시 채운다. `cmd/theora/console/design.js.d/00-templates.js:41–44`, `cmd/theora/console/console.css.d/46-controls.css:1–9`, `cmd/theora/console/views.js.d/04-icons.js:1–14`. `paintSend`의 잠금·spinner·중지 전환은 재사용한다. `cmd/theora/console/design.js.d/30-send.js:19–45`. 담당: entry-line.

1-4. 기본 채움 모델 트리거·입력부/컨텍스트 포커스 강조와 UI 기준의 채운 전송/항상 보이는 포커스 규칙이 사용자 결정과 다르다. `cmd/theora/console/console.css.d/38-design.css:176,199–200,252,268–270`, `docs/core/ui-design-standard.md:325–331`, `docs/core/uiux-principles.md:188–201`. 담당: entry-line(입력부), model-surface(모델 표면).

1-5. PC slider override가 연속 트랙을 점 무늬만으로 바꾸며, 검색칸에는 placeholder·개수가 없고 목록은 왼쪽 체크·제공자 배경 띠를 쓴다. `cmd/theora/console/console.css.d/38-design.css:273–291`, `cmd/theora/console/console.css.d/18-settings-menus.css:33–54,74–79`, `cmd/theora/console/design.js.d/00-templates.js:44`, `cmd/theora/console/design.js.d/24-models.js:225–248,276–294`. 지원 단계·활성 항목·스크롤 보존·직렬 저장은 재사용한다. 담당: model-surface.

1-6. 오른쪽 배치는 opener 윗선 기준으로 개별 clamp하고 설정은 버튼 높이/예약 폭을 사용한다. 입력 상자와 공통 하단의 소유가 없다. `cmd/theora/console/views.js.d/10-shell.js:5–32`, `cmd/theora/console/design.js.d/24-models.js:54–98,128–151`. 셸은 열린 popover의 surfaceAnchor로 재배치하므로 첫 열림 외 이 경로도 같은 기준이 필요하다. `cmd/theora/console/console.js.d/20-viewport.js:3–19`. 현 DESIGN은 설정 자신의 높이로 위/아래를 고르는 규칙이다. `docs/core/design/18-console.md:66–70`, `docs/core/design/20-design-chat.md:271–286`. 담당: panel-bottom.

1-7. UI 표준은 설정 300px·목록 288px/280px와 공용 제공자 머리/왼쪽 체크를 규정한다. `docs/core/ui-design-standard.md:344–361`. 기존 입력부 880·동작 자리 36·제어 28은 유지한다. 시안에 맞추는 기준 폭 설정 374/목록 360, 목록 최대 높이 348, 패널 간격 12는 **설계 목표값**이며 실행 화면의 실측 결과가 아니다. 입력창 위 간격 8은 기존 간격 단계다. 담당: model-surface(외형), panel-bottom(위치).

## 2. 입력부와 프로젝트 표시

### 2.1 중심 정렬
PC 판정은 기존 689px 이상·정밀 포인터 조건이다. 한 조작 줄은 기존 36px 동작 자리 중심을 공유하고 28px 제어를 중앙에 둔다. textarea 최소 줄 상자도 같은 기준에 맞추고 글자 line-height와 위아래 padding을 대칭으로 둔다. 여러 줄에서는 내용만 위로 늘고 프로젝트·첨부·수정 닫기·모델·동작은 마지막 줄 중심에 남는다. project grid 셀도 같은 기준을 쓴다. 아이콘별 top/translate 조정, 입력 DOM 재생성, 기존 말줄임·작성 열 최소 몫·첨부/오류 높이 제한 변경은 하지 않는다.

### 2.2 프로젝트 수명
`bindProject`를 현재 대화 정체성에 따라 생성/갱신/닫기/제거하는 경계로 정리한다. 기존 id 또는 후보 프로젝트 없음이면 열린 프로젝트 popover를 닫고 picker를 제거하고 줄을 hidden으로 한다. 새 대화이면 기존 picker를 갱신하거나 만든다. 같은 DOM의 draw도 이를 호출하며, 첫 수용에서 chatID를 채택한 즉시 적용하여 상세 GET 실패에도 선택기가 남지 않게 한다. id 0의 출처만 바뀌면 선택기와 작성값을 유지한다. 기존 active/currentEditor 경계를 지켜 이탈 뒤 늦은 응답이 다른 대화에 영향을 주지 않게 한다. 표시 처리가 저장키·Blob·request_id·전송 상태를 바꾸지 않는다.

### 2.3 아이콘과 약한 모델 표시
공유 send는 유지하고 `arrowUp`을 아이콘 표에 추가해 입력 보내기에만 사용한다. square 선 SVG는 재사용한다. 템플릿과 최종 `46-controls.css`의 입력 버튼 btn-accent·흰 글자·rect fill 원인을 고친다. 보내기/정지는 16px·선 두께 1px, 배경/별도 원형 테두리 없는 아이콘이며 PC 36px 공통 자리의 컨텍스트 고리가 유일한 원형 테두리다. `--p-chat-action-icon`을 `01-parts.css`에서 공통 `--accent-text`에 연결하고 UI 표준 §3.1에 기록한다. hover에도 배경을 채우지 않는다. disabled·정리 spinner·Esc 예고·빈 입력/결정 잠금 의미는 유지한다. 비PC도 같은 선 아이콘을 쓰되 44px 터치 대상과 모델 둘레 게이지/기존 입력 배치를 유지한다.
PC 모델 트리거는 평소 무배경·무테두리·보조 글자색, hover/open에서만 기존 옅은 hover 배경이다. PC 입력부 버튼/컨텍스트 읽기의 별도 focus outline/box-shadow와 입력창 focus-within 강조는 제거한다. 실제 키 조작·tabindex·접근 이름·포커스 이동/복귀는 유지하며 다른 화면/비PC 포커스 스타일은 바꾸지 않는다.

## 3. 모델 표면 외형

외형은 [UI 디자인 표준](../../docs/core/ui-design-standard.md) §3.1·§5.7–§5.10, 동작은 [UI/UX 원칙](../../docs/core/uiux-principles.md) 5·8·11–13에 반영한다. 별도 포커스 강조가 없는 PC 입력부/모델 표면의 예외를 원칙 12에 한정해 명시하고 다른 약속은 유지한다.

- 기준 폭 설정 374px·목록 360px, 간격 12px, 목록 최대 높이 348px로 시안 비율을 맞춘다. 설정 높이는 heading·슬라이더·구분선·컨텍스트 내용에 따라 정한다. 두 폭 합계가 가시 폭에 안 들어가면 같은 비율로 줄여 내부 글자는 말줄임하고 목록 열림 여부로 설정 위치를 바꾸지 않는다. 공통 배경·얇은 경계·모서리·그림자를 맞추고 기존 popover/effort/input 토큰을 재사용한다. 필요한 선택 틴트는 대화 모델 부분 토큰으로 `01-parts.css`에 정의한다.
- 번개와 강도/모델명 두 줄을 공통 heading 구조로 정렬하여 absolute top·단계 수에 따른 이름 들여쓰기 결합을 없앤다. 번개는 두 줄의 세로 중심, 강도와 모델명은 같은 가로 기준에 둔다. 강도 표시의 첫 글자만 대문자로 하되 실제 effort id는 유지한다. 미지원 Fast는 기존처럼 숨기며 이름이 빈 자리로 밀리지 않는다.
- range와 `V.effortTrack`의 실제 지원 단계/현재 위치로 연속 트랙·손잡이 중심까지 채움·단계 점을 그린다. 손잡이는 바탕색 내부와 accent 테두리의 원이다. 다섯 단계를 하드코딩하지 않고 0/1단계·미확인·목록 밖 값과 aria-valuetext 의미를 유지한다. 공용 역할 slider는 바꾸지 않는다.
- 컨텍스트 위 구분선, 왼쪽 라벨, 오른쪽 실제 값/비율을 둔다. 검색줄은 고정하며 기존 `t('모델 검색')` placeholder와 `t('{0}개', count)`를 재사용한다. 개수는 현재 검색에 일치하여 렌더되는 후보 수로 0도 표시한다. 후보 생성/정렬/현재 선택 포함 규칙과 언어 파일은 바꾸지 않는다.
- PC만 제공자 머리는 배경 없는 보조 글자, 고른 행은 옅은 틴트·보통 굵기 모델명·오른쪽 체크로 둔다. 활성 탐색과 저장된 선택은 구분한다. 공용/비PC의 왼쪽 체크·제공자 띠는 유지한다. 검색·Fast·강도·저장 응답·같은 대화 갱신에서 활성 항목과 스크롤을 보존한다.
- PC 모델 표면의 검색칸까지 별도 포커스 outline/링을 좁게 제거한다. 기존 실제 포커스·키 조작·바깥 닫기·실패 시 선택 보존은 유지한다.

## 4. 공통 하단 배치

기존 `V.placeSurface`의 대화 PC 예약/오른쪽 분기에만 쌍의 배치를 둔다. 새 범용 배치 체계·타이머·ResizeObserver는 만들지 않는다. 소유 입력부의 `.design-compose-row` border-box top을 읽는다. PC 테두리는 같은 grid 행의 가상 요소이므로 입력부 Task는 이 상단 일치를 유지한다. 첨부/안내를 포함한 `.design-input` 전체 top이나 버튼 top을 쓰지 않는다.

공통 하단 B는 입력 상자 top에서 8px 위다. 셸의 가시/안전 영역 상단부터 B까지를 양쪽 높이 상한으로 쓰고 각각 최종 높이를 잰 뒤 top=B-height로 둔다. 설정 오른쪽에 12px 간격의 목록을 둔다. 좌우 배치는 처음부터 두 패널 합계 폭을 예약하여 가시 폭 안에 제한하며 목록이 닫혀도 예약을 유지한다. 목록 검색/저장 응답은 설정 하단·좌우 기준을 바꾸지 않고, 목록만 자기 높이에 맞춰 top을 바꾼다.

첫 열림/재열림·검색 뒤 측정·모드 변경·셸 viewport resize/scroll은 같은 경계를 사용한다. surfaceAnchor로 재호출해도 소유 설정/입력에서 B를 구할 수 있게 하며, 다른 대화의 입력이나 셸의 부모/자식 순회 순서에 기대지 않는다. 높이 제한 전후 스크롤 복원은 기존 경계에서 유지한다. 짧은 화면에서도 위 가용 높이로 제한하고 내부를 스크롤하며 PC 쌍을 입력창 아래로 넘기지 않는다. viewport 변화는 검색·활성 항목·포커스·작성값/선택·저장 요청을 바꾸지 않는다. 일반 메뉴와 비PC 단일 표면/터치 dock 배치는 유지한다.

변경 DESIGN 절은 §20.9(입력부 수명/정렬·모델 표시/목록·배치)와 §18.4(쌍 배치/viewport)다. 해당 Task가 같은 Task에서 제자리 수정한다. 외형 수치는 UI 표준에만 두며 DESIGN에 이 Goal 문서 링크나 경위/관측을 넣지 않는다.

## 5. 제외와 경계

답 영역 폭·말풍선·사진 뷰어·전송/API·모델 후보/능력 조회·사용량 계산은 바꾸지 않는다. 휴대폰 모델 dock/비PC 메뉴/게이지 소유 위치는 재설계하지 않으며 보내기·정지 선 아이콘 외 비PC 외형은 유지한다. 전역 포커스/키보드/ARIA 제거, 공용 send 교체, 역할 slider/목록 변경, 고정 화면 좌표 배치, 운영 예시 데이터 삽입, 예산 파일/운영 DB/설정 변경은 제외한다. 초안 저장은 구현·등록이 아니고 화면 미실행을 자동 검사 통과로 표시하지 않는다.

## 6. Task

1. **`entry-line` — 입력창 중심과 동작 아이콘을 맞춘다** (예상 production 약 220줄) — 읽을 절: 이 설계 §0–2·§5, DESIGN §3·§14.2–14.4·§20.9, UI 표준 §3.1·§5.7, UI/UX 원칙 11–13. 부족한 것: 1-1·1-2·1-3·1-4의 입력부. PC 조작 줄과 여러 줄의 마지막 줄 중심을 한 기준으로 맞춘다. bindProject가 생성/갱신/닫기/제거를 소유하고 첫 수용의 id 채택 즉시 및 기존 대화/같은 DOM draw에서도 선택기를 정리한다. 상세 실패·늦은 수용·출처 전환에서 후속 작성 text/Blob/저장키/모델/선택을 지킨다. arrowUp 추가·square 재사용과 템플릿/최종 controls CSS의 채움 원인 수정을 통해 배경 없는 아이콘을 사용하고 컨텍스트·spinner·잠금·Esc 예고는 유지한다. PC 모델 트리거를 평소 무배경으로, PC 입력부만 별도 포커스 강조 없이 둔다. DESIGN §20.9, UI 표준 §3.1·§5.7, UI/UX 원칙 12의 좁은 예외를 제자리에서 고친다. 완료 조건 검사: TestConsoleChat의 실제 첫 수용/id 채택 뒤 picker 정리·후속 text/Blob/저장키 보존·상세 실패·이탈 후 늦은 수용을 기존 계약의 구별되는 경계로 보강한다. TestConsoleScreen의 보내기/정지/정리/빈 입력/결정 잠금 컨텍스트 보존을 유지한다. 외형·정렬은 §0 착륙 뒤 관찰로 판단한다. 전체 검사는 gate가 한다. 변경 허용 경로: `cmd/theora/console/design.js.d/00-templates.js`, `cmd/theora/console/design.js.d/14-draw.js`, `cmd/theora/console/design.js.d/30-send.js`, `cmd/theora/console/views.js.d/04-icons.js`, `cmd/theora/console/console.css.d/01-parts.css`, `cmd/theora/console/console.css.d/38-design.css`, `cmd/theora/console/console.css.d/46-controls.css`, `cmd/theora/console_chat_test.mjs`, `cmd/theora/console_rows_test.mjs`, `docs/core/TESTS.md`, `docs/core/design/20-design-chat.md`, `docs/core/ui-design-standard.md`, `docs/core/uiux-principles.md`. touches: `cmd/theora/console/design.js.d/00-templates.js`, `cmd/theora/console/design.js.d/14-draw.js`, `cmd/theora/console/design.js.d/30-send.js`, `cmd/theora/console/views.js.d/04-icons.js`, `cmd/theora/console/console.css.d/01-parts.css`, `cmd/theora/console/console.css.d/38-design.css`, `cmd/theora/console/console.css.d/46-controls.css`, `docs/core/design/20-design-chat.md`, `docs/core/ui-design-standard.md`, `docs/core/uiux-principles.md`. deps: 없음. checks: `[["go","test","./cmd/theora","-run","^(TestConsoleChat|TestConsoleScreen)$","-count=1"]]`.

   요지 — 이유: 다른 높이의 바닥 정렬·생성 전용 표시 수명·최종 CSS 채움이 시안과 다르다. 변경: 입력부 중심과 새/기존 대화 표시를 맞추고 고리를 가리지 않는 선 아이콘으로 바꾼다. 방식: 입력 DOM·bindProject·id 채택·paintSend와 최종 controls CSS의 원인을 직접 고친다.

2. **`model-surface` — 모델 패널 외형을 시안에 맞춘다** (예상 production 약 200줄) — 읽을 절: 이 설계 §0·§1·§3·§5, DESIGN §3·§14.2–14.4·§20.9, UI 표준 §3.1·§5.7–§5.10, UI/UX 원칙 5·8·11·12. 부족한 것: 1-4의 모델 표면·1-5·1-7의 외형. §3의 PC 설정/목록 기준 크기·heading 중심·연속 slider/채움/테두리 손잡이·컨텍스트 구분선·고정 검색 안내/개수·제공자 머리·선택 틴트/오른쪽 체크를 적용한다. 실제 단계·후보·직렬 저장·실패 시 선택·열림/스크롤과 기존 키 조작/포커스 복귀는 유지하며 PC 표면만 별도 포커스 강조를 제거한다. 기존 '모델 검색'·'{0}개' 번역을 재사용하고 언어 파일·공용/비PC 목록·역할 slider는 바꾸지 않는다. DESIGN §20.9, UI 표준 §3.1·§5.7–§5.10, UI/UX 원칙 12의 해당 예외를 제자리 수정한다. 완료 조건 검사: TestConsoleChat의 모델 목록에서 검색 변경·빈 결과·후보 갱신의 표시 개수와 후보 일치, 선택/강도/Fast payload·한 번 저장·열림/스크롤 보존을 확인한다. TestConsoleScreen의 실제 지원 단계/컨텍스트를 유지한다. 시안 외형은 §0 착륙 뒤 캡처로 판단한다. 전체 검사는 gate가 한다. 변경 허용 경로: `cmd/theora/console/design.js.d/00-templates.js`, `cmd/theora/console/design.js.d/24-models.js`, `cmd/theora/console/console.css.d/01-parts.css`, `cmd/theora/console/console.css.d/38-design.css`, `cmd/theora/console_chat_test.mjs`, `cmd/theora/console_rows_test.mjs`, `docs/core/TESTS.md`, `docs/core/design/20-design-chat.md`, `docs/core/ui-design-standard.md`, `docs/core/uiux-principles.md`. touches: `cmd/theora/console/design.js.d/00-templates.js`, `cmd/theora/console/design.js.d/24-models.js`, `cmd/theora/console/console.css.d/01-parts.css`, `cmd/theora/console/console.css.d/38-design.css`, `docs/core/design/20-design-chat.md`, `docs/core/ui-design-standard.md`, `docs/core/uiux-principles.md`. deps: 없음. checks: `[["go","test","./cmd/theora","-run","^(TestConsoleChat|TestConsoleScreen)$","-count=1"]]`.

   요지 — 이유: PC override와 공용 목록 외형이 시안과 다른 정보 배치 기준을 쓴다. 변경: 실제 데이터를 유지하며 PC 모델 표면을 시안에 맞춘다. 방식: 기존 템플릿·paintModelList·paintEffort와 대화 전용 CSS만 고치고 공용 외형을 전역 교체하지 않는다.

3. **`panel-bottom` — 모델 패널 하단을 입력창 위에 맞춘다** (예상 production 약 150줄) — 읽을 절: 이 설계 §0·§1·§4–5, DESIGN §3·§14.2–14.4·§18.4·§20.9, UI 표준 §5.10, UI/UX 원칙 11·13. 부족한 것: 1-6·1-7의 위치. §4의 소유 입력 상자 기준 공통 하단과 초기 예약 폭을 기존 placeSurface의 대화 PC 분기에 적용한다. 첫 열림/재열림·검색 뒤 최종 높이·후보 갱신·모드 전환·셸 viewport resize/scroll이 같은 소유 입력을 참조하도록 하며 결과 수나 표면 순회 순서로 설정이 움직이지 않게 한다. 위 가용 높이·내부 스크롤·공통 하단을 지키고 일반 메뉴/비PC dock 배치는 유지한다. DESIGN §18.4·§20.9와 UI 표준 §5.10을 제자리 수정한다. 완료 조건 검사: TestConsoleChat의 실제 셸 viewport/모드 전환과 목록 시나리오로 검색어·활성 항목·작성 text/선택·요청 없음·닫기/Esc·부모 조작 시 목록 열림·스크롤 보존을 확인한다. 기하 수치 단언·스타일 sweep은 추가하지 않는다. 공통 하단/이격/축소/짧은 화면 스크롤은 §0 착륙 뒤 측정·캡처로 확인한다. 전체 검사는 gate가 한다. 변경 허용 경로: `cmd/theora/console/views.js.d/10-shell.js`, `cmd/theora/console/design.js.d/24-models.js`, `cmd/theora/console/console.css.d/38-design.css`, `cmd/theora/console_chat_test.mjs`, `docs/core/TESTS.md`, `docs/core/design/18-console.md`, `docs/core/design/20-design-chat.md`, `docs/core/ui-design-standard.md`. touches: `cmd/theora/console/views.js.d/10-shell.js`, `cmd/theora/console/design.js.d/24-models.js`, `cmd/theora/console/console.css.d/38-design.css`, `docs/core/design/18-console.md`, `docs/core/design/20-design-chat.md`, `docs/core/ui-design-standard.md`. deps: `model-surface`(표면 크기/검색줄 확정 후 기하 연결). checks: `[["go","test","./cmd/theora","-run","^(TestConsoleChat|TestConsoleScreen)$","-count=1"]]`.

   요지 — 이유: 버튼/부모 윗선의 독립 배치가 입력창 기준 하단을 공유하지 못한다. 변경: 두 하단을 입력창 위에 맞추고 검색/viewport 변화의 맥락을 지킨다. 방식: 기존 placeSurface·surfaceAnchor·모델 컨트롤러가 같은 소유 입력 상자를 사용한다.

복수 Task이므로 등록 시 엔진이 마지막 goal-review를 추가한다. entry-line과 model-surface는 독립된 결과이며 공유 파일 충돌은 엔진의 충돌 round가 푼다. panel-bottom은 model-surface의 최종 크기/검색줄을 사용하므로 그 뒤에 둔다.
