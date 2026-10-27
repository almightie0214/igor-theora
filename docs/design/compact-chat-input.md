# PC 대화 입력란과 모델 선택을 간결하게 바꾼다 (compact-chat-input)

PC에서 입력란을 짧은 한 상자로 모으고, 고정된 설정 팝업 오른쪽에서 모델을 검색·선택하며, 전송 자리의 도넛 게이지로 컨텍스트를 읽는다.

## 0. 결과와 확인

### 처음 요청과 결정

사용자는 PC 대화 입력란이 지나치게 길고 배치가 좋지 않으므로 ChatGPT 입력란을 참고해 목업부터 다듬기를 요청했다. 새 대화의 프로젝트 선택도 옮긴다. 목업 협의 결과는 다음과 같다.

- PC 입력부는 최대 880px로 가운데 정렬한다. 답변 열과 말풍선 폭은 바꾸지 않는다.
- 새 대화 프로젝트 버튼은 입력 상자 안 왼쪽에 놓는다. 첨부·textarea·모델 설정 트리거·보내기/중지를 한 상자에 모으고, 주 동작 자리는 맨 오른쪽이다.
- 컨텍스트 게이지는 모델 트리거 대신 보내기/중지 자리 안쪽의 도넛으로 표시한다. 모델 설정을 열지 않아도 읽을 수 있어야 한다.
- 설정 팝업의 제목 ‘추론’, 우상단 ×, 슬라이더 아래 Low~High 반복 라벨은 없다. 바깥 누름과 Esc로 닫는다.
- 설정 안 강도는 14px·600·강조색, 그 아래 모델명은 15px·500이다. 두 줄의 간격은 좁게 둔다.
- 빠른 모드는 24px 번개 아이콘 하나의 토글이다. 두 줄 전체 높이에 세로 가운데 정렬하고, 가로 중심은 슬라이더 첫째·둘째 눈금의 중간이다. 5단계 목업에서는 12.5%지만 실제 지원 단계 수로 계산한다.
- 슬라이더는 단계 점만 표시한다. 현재 강도 이름은 위에서 실시간으로 바뀐다.
- 컨텍스트는 접힘 없이 한 줄로 표시한다. ‘마지막 완료 요청 기준’ 등의 설명 줄은 없애고, 측정 출처·선택 모델 불일치 안내는 툴팁과 접근 가능한 설명에 남긴다.
- 모델명을 누르면 설정 팝업은 움직이지 않고 오른쪽에 검색·선택 팝업만 열린다. 오른쪽 팝업은 검색칸을 고정하고 목록만 스크롤한다. 제공자 머리행에는 배경 띠를 준다.
- 휴대폰과 터치 배치의 기존 입력·키보드 자리 모델 패널 동작은 유지한다.

이는 기존 약속 위반을 복구하는 결함 Goal이 아니라 사용자가 정한 화면 사양 변경이다. defect_of는 두지 않는다. 위 치수는 성능 측정치가 아니라 대화에서 합의한 목업 기준이다. 예시 모델 10개와 예시 컨텍스트 수치는 제품 목록이나 실제 측정의 근거가 아니다.

### 관찰 가능한 결과

넓은 PC 화면에서 입력란이 화면 끝까지 늘어나지 않는다. 프로젝트를 고르거나 모델 팝업을 조작해도 쓰던 글·첨부·선택 범위가 남는다. 설정 팝업에서 모델명을 눌러도 왼쪽 설정의 위치가 바뀌지 않고 오른쪽에 검색 목록만 생긴다. 강도와 빠른 모드를 조작하면 기존 모델 저장 경로로 반영되고, 팝업을 열고 닫는 것만으로는 저장·전송·탐색이 생기지 않는다. 비어 있는 입력에서도 컨텍스트 표시는 읽을 수 있으나 전송할 수 없는 글을 보내는 동작은 추가되지 않는다.

### 확인 시점

- 검토 전 필수: 구현자가 기존 TestConsoleScreen의 console_rows_test.mjs와 TestConsoleChat의 console_chat_test.mjs에서 변경되는 동작 계약을 수정·확장한다. 후보 gate가 theora.gate.json의 기존 명령으로 실행하고 검토자는 후보 revision에 연결된 원문과 diff를 확인한다. 별도 필수 argv는 없으며 Task checks는 []다. 전체 검사는 gate가 한다. 이 설계 대화에서는 테스트나 gate를 실행하지 않았다.
- 착륙 뒤 운영 관찰: 운영 세션과 착륙 확인이 새 UI 판본의 격리된 화면 확인 환경에서 REVIEW-PROTOCOL §8에 따라 Chromium/Edge의 1440×900·1024×768·390×844, 라이트·다크를 확인한다. PC의 입력·새 대화 프로젝트·도넛·설정·모델 10개 이상 목록을 캡처하고 200% 확대도 확인한다. 휴대폰 배치의 기존 패널과 작성 영역도 회귀 확인한다. 실제 터치·IME·보조기기는 수행한 범위만 기록하고 미실행을 통과로 쓰지 않는다. 추가적인 사람의 사전 조작을 병합 필수로 두지 않는다.
- 시각 확인은 UI 디자인 표준과 UI/UX 원칙에 대조한다. 특히 오른쪽 목록의 열기·검색·스크롤·닫기 전후 왼쪽 설정의 좌표가 같은지, 제공자 배경 띠와 글자가 라이트·다크에서 읽히는지 확인한다. px·색·폭·글꼴·좌표 고정 단언을 DOM 테스트에 넣지 않는다.
- 근거는 .theora/evidence/compact-chat-input/ 아래에 판본·환경·실행 원문·캡처·확인/미확인 목록으로 남기고 사용자에게 캡처를 전달한다. 운영 DB·홈 설정을 검사 준비를 위해 바꾸지 않는다.

## 1. 현재와의 차이

1. 입력의 구조와 폭 소유가 현재 상자 밖 첨부·전송 및 별도 프로젝트 줄을 전제로 한다. composer 템플릿은 그 구조를 직접 생성한다(cmd/theora/console/design.js.d/00-templates.js:33–36). bindProject도 프로젝트 선택기를 design-project-line에 붙인다(cmd/theora/console/design.js.d/14-draw.js:74–85). 입력 행은 남는 폭을 모두 쓰고 프로젝트 줄에 별도 아래 여백이 있다(cmd/theora/console/console.css.d/38-design.css:160–169). PC에서 프로젝트·첨부·입력·모델·동작 자리의 소유를 하나로 바꾸어야 한다.
2. 컨텍스트 writer와 장식은 모델 버튼에 결합돼 있다. paintContext는 값·비율·측정 출처를 계산하고 모델 버튼 class·data-used·--used·접근 이름에 쓴다(cmd/theora/console/design.js.d/12-panels.js:80–99). 고리도 #design-model::before다(cmd/theora/console/console.css.d/38-design.css:197–200). 한편 paintSend는 보내기·중지의 숨김, 접근 이름, 정리 중 spinner 교체를 별도로 소유한다(cmd/theora/console/design.js.d/30-send.js:19–45). 한 버튼에만 고리를 붙이면 중지·spinner·빈 입력 경로에서 사라지거나 값이 덮인다. 공통 동작 자리와 컨텍스트 읽기 출력을 연결해야 한다.
3. 모델 설정은 현재 컨텍스트→추론→Fast→검색→목록의 단일 세로 표면이다(cmd/theora/console/design.js.d/00-templates.js:36). 열기부터 검색에 포커스를 주며, paintModelList가 목록 내용으로 같은 설정 표면을 재배치한다(cmd/theora/console/design.js.d/24-models.js:80–103,153–174). 그래서 오른쪽 목록을 여는 데 왼쪽 전체 높이·위치가 영향을 받는 구조다. 설정과 모델 목록을 별도 표면으로 나누고 위치 소유를 분리해야 한다.
4. 모델 능력·강도·Fast의 저장은 재사용할 수 있다. saveModel은 세대와 직렬 큐로 /design/model을 저장하고, chooseModel은 지원 강도·tier를 기존 규칙대로 고른다(cmd/theora/console/design.js.d/24-models.js:23–48). 강도·Fast 입력은 그 저장 경로를 쓰고, paintEffort는 모델별 목록·미지원·추가 사용량 설명을 소유한다(같은 파일:143–151,197–215). 메뉴를 분리하면서 이 규칙이나 오류 처리를 새로 만들지 않는다.
5. 제공자 머리행에는 이미 menu-head 마크업과 배경 토큰이 있다(cmd/theora/console/design.js.d/24-models.js:156–163; cmd/theora/console/console.css.d/18-settings-menus.css:23–38). 새 오른쪽 목록이 이를 실제로 상속하도록 구성하면 새 색이나 모델 저장소가 필요 없다. 기존 V.placeSurface는 위·아래 배치만 계산하고 표면 하나의 크기로 위치를 제한한다(cmd/theora/console/views.js.d/10-shell.js:5–25). 셸은 열린 표면의 surfaceAnchor를 써 viewport 변화마다 같은 함수를 부른다(cmd/theora/console/console.js.d/20-viewport.js:13–20). 오른쪽 표면과 첫 열림부터의 가로 공간 예약을 이 경계에 좁게 추가해야 한다.
6. 현행 문서와 테스트도 모델 버튼 고리·단일 메뉴를 약속한다. DESIGN §20.9는 프로젝트 줄·입력 구성·메뉴 순서·게이지 소유를 명시한다(docs/core/design/20-design-chat.md:231,245–249,263,274–278,294–298). UI 표준 §5.7·§5.9·§5.10도 같은 구성을 적는다(docs/core/ui-design-standard.md:325–334,345–358). 모델 메뉴 검사는 현재 검색 즉시 포커스·같은 메뉴 스크롤·닫기 경계를 확인한다(cmd/theora/console_chat_test.mjs:373–449). 테스트 계약 목록은 ConsoleScreen·ConsoleChat에 그 약속을 적는다(docs/core/TESTS.md:334,355). 동작을 바꾸는 Task가 해당 문장을 제자리에서 현재 규칙으로 고쳐야 한다.

## 2. 적용 범위와 PC 입력 상자

이 Goal의 PC 모드는 창 폭 689px 이상이며 터치 배치(hover:none 또는 pointer:coarse)가 아닌 경우다. 모드 경계는 CSS와 JS에서 일치시킨다. 그 밖에는 현재 입력 배치·모델 게이지·단일 검색 목록·터치 dock 동작을 유지한다. 경계를 넘는 것만으로 저장·탐색·작성값 초기화가 생기지 않으며, 연결된 입력 DOM을 통째로 다시 만들지 않는다.

PC 입력부는 대화 칸 안의 가용 폭을 넘지 않는 최대 880px로 가운데 정렬한다. 첨부 미리보기·안내·오류도 이 작성 폭을 공유하지만 답 본문은 그대로 넓게 둔다. 한 입력 상자 안 순서는 새 대화 프로젝트 버튼→첨부→textarea→모델 설정 트리거→공통 동작 자리다. 기존 대화에는 프로젝트 버튼이 없다. 프로젝트 이름은 폴더 아이콘과 이름을 보이는 작은 트리거이며 긴 이름은 정한 폭 안에서 말줄임하고 전문은 접근 이름·툴팁·프로젝트 목록으로 읽는다. 입력 상자에는 8px 모서리와 1px 입력 테두리, 8px 안쪽 여백을 쓴다. 기본 한 줄 작성부는 약 52px를 기준으로 하되 글자 확대와 여러 줄에서는 필요한 만큼 커진다. 여러 줄에서 버튼들은 맨 아래 줄에 정렬한다. 이 치수는 작성창에 한정된 UI 표준 예외로 같은 Task에서 명시한다.

기존 textarea의 40% 높이 상한, 입력부·첨부·오류의 스크롤 배분, 수정 닫기·결정 카드 잠금, Enter/Ctrl+Enter·IME 동작은 유지한다. 좁은 대화 칸에서는 긴 프로젝트·모델 트리거가 먼저 줄어들고, 본문을 버튼 아래로 겹치게 하거나 맨 오른쪽 동작을 화면 밖으로 밀지 않는다. 숨은 프로젝트 메뉴나 비노출 패널은 조작되지 않는다. 프로젝트의 출처·기본 선택·첫 전송 검증·작성값 인계는 기존 bindProject와 탐색 경계를 그대로 쓴다.

## 3. 공통 동작 자리와 컨텍스트 도넛

PC의 맨 오른쪽 36×36 자리 하나가 도넛 표시의 소유자다. 고리는 자리 테두리에 내접하는 두께 2px이며 장식이 클릭을 가로채지 않는다. 중앙 보내기·중지 아이콘은 기존 아이콘과 주 동작 의미를 유지하고 포커스 링은 게이지와 구별되는 바깥 윤곽으로 남긴다. 보내기와 중지는 기존 paintSend가 고른 하나만 표시한다. 정리 중 spinner로 바뀌어도 wrapper 고리는 사라지지 않는다.

비어 있는 유휴 입력처럼 두 동작이 모두 숨는 경우에도 자리는 수동적인 컨텍스트 고리로 남는다. 빈 메시지 전송·정지 요청을 새로 허용하거나 가짜 활성 버튼을 만들지 않는다. 버튼 비활성·결정 카드 잠금 중에도 측정치를 읽을 수 있는 포커스 가능한 읽기 경로를 두고, 클릭은 설정 변경이나 전송을 하지 않는다. 동작의 aria-label·disabled·aria-busy는 paintSend가, 컨텍스트 숫자와 출처는 paintContext가 소유한다. 읽기 노드를 aria-describedby 등으로 연결하여 한 writer가 다른 writer의 이름을 덮지 않게 한다. PC에서는 모델 트리거의 옛 고리를 그리지 않고, 비PC에서는 원래 모델 고리를 유지한다.

새 측정·서버 필드·타이머는 추가하지 않는다. 마지막 완료 요청의 사용량/창, 선택 모델과 측정 모델 불일치, 미측정·창 미확인, 0–100으로 자르는 채움과 잘리지 않는 비율 글자, 75%·90% 경고 기준은 기존 계산을 그대로 쓴다. 측정 모델이 달라졌다고 이전 사용량을 새 모델 창으로 재계산하지 않는다. 고리·팝업 한 줄·툴팁·접근 설명은 같은 계산 결과를 읽는다. 값이 같으면 DOM·속성을 불필요하게 다시 쓰지 않는다. 동작 교체·같은 대화 재조회·폭 전환도 마지막 값을 유지한다.

## 4. 고정된 설정과 오른쪽 모델 목록

### 4.1 설정 표면

PC 입력 상자의 모델 설정 트리거는 기존 모델·강도 요약을 유지한다. 누르면 native popover로 설정 표면을 연다. 표시 제목과 닫기 ×는 없지만 접근 이름은 기존 번역 키로 제공한다. 최초 키보드 포커스는 강도 슬라이더로, 미지원이면 모델명 트리거로 간다. 번개와 모델명도 Tab으로 조작한다. 설정의 폭은 300px, 안쪽 여백은 상하 12·좌우 16을 목업 기준으로 UI 표준에 둔다.

위쪽은 강도 이름 14/20·600·강조색, 모델명 트리거 15/22·500을 간격 0으로 쌓는다. 긴 모델명은 한 줄 말줄임과 전문 툴팁을 제공한다. 빠른 모드는 기존 service_tier 아이콘 토글이며 보이는 아이콘만 24px, 누름 영역은 36px이다. 두 줄을 합친 높이에 세로 가운데 정렬한다. 슬라이더의 유효 트랙에서 단계 수 n이 2 이상이면 첫째·둘째 점의 중간인 1/(2(n−1)) 지점에 번개 중심을 맞춘다. 1단계·미지원처럼 두 점이 없으면 첫 유효 지점에 맞추고 강도를 만들어내지 않는다. 글자 확대 시 토글과 모델명은 겹치지 않게 이름 폭을 제한한다. 추가 사용량 설명은 기존 title·접근 설명을 유지하고 별도 상태 글자는 만들지 않는다.

슬라이더는 기존 modelLevels와 effortTrack을 사용해 실제 지원 수만큼 점을 그린다. ‘추론’ 표시 제목과 아래 반복 단계 라벨은 없다. 강도 선택 이름만 상단에서 즉시 갱신한다. 미확인·미지원·목록 밖 저장값의 기존 안내와 유효성은 남기며 일반 상태의 반복 설명 줄만 줄인다. 강도·Fast는 즉시 기존 직렬 큐로 저장하며 열린 상태·포커스·검색·오른쪽 목록 스크롤을 유지한다.

아래 컨텍스트는 라벨·사용량/창·비율의 한 줄이다. 접는 기능과 설명 문단을 두지 않는다. 실제 측정 출처와 모델 불일치 안내는 title 및 접근 가능한 설명으로 읽는다. 글자 확대나 긴 미확인 문구가 넘치면 자기 줄에서 끝까지 읽을 수 있어야 하고 잘라 버리지 않는다.

### 4.2 독립된 오른쪽 선택 표면

설정의 모델명 트리거를 누를 때만 검색·모델 목록 native popover를 오른쪽에 연다. 부모 설정은 움직이거나 높아지지 않는다. 선택 표면은 288px 폭·280px 최대 높이를 기준으로 하고 실제 가시 영역 상한이 더 작으면 그 안에 제한한다. 검색칸은 위에 고정하고 결과 영역만 세로 스크롤한다. 제공자 머리행은 기존 menu-head와 p-menu-head-bg 계열의 배경 띠·색·높이·sticky 규칙을 재사용한다. 별도 색·카드 체계는 만들지 않는다.

오른쪽 표면이 열릴 때 왼쪽을 뒤늦게 올리거나 밀지 않도록 설정 최초 열림부터 두 표면에 필요한 가로 공간을 예약해 위치를 고른다. 설정의 위/아래 판정은 설정 자체 높이로만 한다. 오른쪽 표면은 설정 오른쪽 변+8px에 놓고 자기 높이만 가시 영역에 제한한다. 오른쪽 목록이 더 길면 그 목록만 위쪽으로 제한·스크롤할 수 있고 왼쪽 설정 좌표는 유지한다. 목록 열기·닫기·검색 결과 변경·후보 갱신·강도/Fast 저장 응답으로 왼쪽을 재배치하지 않는다. viewport가 실제로 바뀐 경우에만 두 표면의 위치·상한을 새 가시 영역에 맞춘다. PC 범위의 전면 viewport를 사용하므로 대화 칸이 좁다는 이유로 오른쪽 목록을 왼쪽이나 아래로 바꾸지 않는다. 비PC로 바뀌면 기존 단일 메뉴 모드로 전환한다.

V.placeSurface에 이 두 표면이 필요로 하는 오른쪽 배치와 가로 공간 예약만 추가한다. 기존 위/아래 메뉴·dialog·터치 dock의 결과를 바꾸지 않고 새 전역 배치 등록 체계는 만들지 않는다. 셸의 기존 surfaceAnchor 재배치를 사용한다. 오른쪽 표면의 열기·닫기·실제 열림 판정을 모델 controller 한 곳이 소유하며 native invoker 연결을 유지한다. 서로 사이의 포커스 이동을 바깥 이탈로 오판해 부모를 닫지 않는다. 보이지 않는 예약 여백은 누름을 가로채는 표면으로 만들지 않는다.

오른쪽 열기는 검색칸으로 포커스를 보내고 새 열림 때 검색을 초기화한다. 검색은 실제 보일 모델과 현재 저장 선택만 기존 규칙으로 필터한다. 제공자 순서·모델 정렬·현재 선택 체크·빈 결과 문구·ArrowUp/Down·Home/End·Enter·위임 클릭을 유지한다. 키보드 탐색은 활성 항목만 바꾸며 선택 전에는 저장하지 않는다. 목록의 Esc는 오른쪽만 닫고 설정의 모델명으로 돌아간다. 설정의 Esc는 양쪽을 닫고 입력 상자의 모델 트리거로 돌아가며, 대화의 두 번 Esc 중지로 전파하지 않는다. 설정 안을 눌러도 설정은 열린 채이고, 두 실제 표면 밖 누름은 양쪽을 닫는다. 모델 확정은 chooseModel의 기존 한 번 저장·양쪽 닫기·입력 상자 트리거 복귀를 따른다. 닫힌 목록·늦은 toggle·다른 대화로 이동한 뒤의 이벤트는 선택이나 포커스 이동을 만들지 않는다.

## 5. 소유권·문서·실패 경계

- 00-templates.js는 입력 상자·공통 동작 자리와 설정/선택 표면 골격, 14-draw.js는 프로젝트 선택기의 기존 출처·탐색, 12-panels.js는 컨텍스트 표시, 30-send.js는 전송/중지 표시 의미를 유지한다.
- 24-models.js는 팝업 열림·포커스·목록·강도/Fast·직렬 저장의 단일 소유자다. views.js.d/10-shell.js의 기존 배치 함수를 확장하고 메뉴의 공통 색·행은 18-settings-menus.css의 규칙을 재사용한다. 새 화면 규칙은 38-design.css에서 대화 PC 모드로 한정한다.
- 서버 API·DB·모델 후보 수집·context 계산·저장 형식은 바꾸지 않는다. 저장 실패는 기존 fail 경로로 알리고 작성값과 고른 값을 남기며 새 자동 재시도를 넣지 않는다. 단순 열고 닫기는 HTTP 쓰기를 하지 않는다.
- 번역은 기존 ‘모델 선택’, ‘모델 검색’, ‘빠른 모드’, ‘컨텍스트’와 기존 설명 키를 재사용한다. 새 문구·번역 키·언어 표 변경을 계획하지 않는다. 일반 강도 이름과 모델 id는 원래 값을 표시한다.
- Task별로 DESIGN §20.9의 변경된 입력/프로젝트/게이지 또는 PC 설정/선택/포커스 문장을 제자리에서 고친다. 두 표면의 배치 규칙은 해당 Task가 DESIGN §18.4도 고친다. 현재 규칙 문서에 날짜·이전 방식·Goal 설계 링크를 추가하지 않는다.
- 모양은 [UI 디자인 표준](../../docs/core/ui-design-standard.md) §5.4·§5.7·§5.8·§5.9·§5.10에 PC 예외와 실제 치수를 반영한다. 동작은 [UI/UX 원칙](../../docs/core/uiux-principles.md) 원칙 7·11·12·13·14에 맞추고, 원칙 14의 입력 구성 및 해당 PC 선택 흐름을 현재 규칙으로 고친다. 다른 화면의 아이콘·글자·메뉴 밀도는 바꾸지 않는다.

## 6. 제외

답변 폭·말풍선·표 줄바꿈, 대화 목록·머리·결정 카드, 전송/끼어들기/중지의 실행 계약, 서버·모델 카탈로그·추론 능력 검증·저장 모델, 실시간 토큰 측정, 휴대폰 디자인 변경, 마이크·음성 입력, 모델 요금·새 Fast 정책, 외부 UI 라이브러리 도입은 제외한다. 목업의 예시 모델 10개를 제품에 추가하지 않는다. 예산 파일·운영 DB·설정·위키를 수정하지 않는다.

## 7. Task

1. **`compact-entry` — PC 입력란과 컨텍스트 표시를 모은다** (production 변경 약 240줄) — 읽을 절: 이 설계 §0–3·§5–6, DESIGN §3·§14.2–14.4·§20.9, UI 디자인 표준 §5.4·§5.7, UI/UX 원칙 7·11–14. 차이: 1·2 및 6의 입력/게이지 문서·검사. 완료 조건 검사: 기존 TestConsoleScreen의 console_rows_test.mjs에서 공통 자리의 측정/미측정/창 미확인/75·90/100% 초과 및 같은 값 재그리기, 보내기·중지·정리 중·빈 입력·결정 잠금에도 읽기 값이 유지되고 기존 요청 조건·접근 동작을 해치지 않는지를 검사한다. TestConsoleChat의 console_chat_test.mjs에서 새 대화 프로젝트 전환의 text·첨부·모델·선택 범위 보존과 기존 입력/중지 경계를 확인한다. 시각 크기·정렬은 자동 단언하지 않는다. 전체 검사는 gate가 한다. 검토 전 필수 checks: []. 변경 허용 경로: cmd/theora/console/design.js.d/00-templates.js, cmd/theora/console/design.js.d/12-panels.js, cmd/theora/console/design.js.d/14-draw.js, cmd/theora/console/design.js.d/30-send.js, cmd/theora/console/console.css.d/38-design.css, cmd/theora/console_rows_test.mjs, cmd/theora/console_chat_test.mjs, docs/core/design/20-design-chat.md, docs/core/ui-design-standard.md, docs/core/uiux-principles.md, docs/core/TESTS.md. touches: cmd/theora/console/design.js.d/00-templates.js, cmd/theora/console/design.js.d/12-panels.js, cmd/theora/console/design.js.d/14-draw.js, cmd/theora/console/design.js.d/30-send.js, cmd/theora/console/console.css.d/38-design.css, docs/core/design/20-design-chat.md, docs/core/ui-design-standard.md, docs/core/uiux-principles.md, docs/core/TESTS.md. deps: 없음.

   brief — 이유: 폭·프로젝트 줄·게이지가 각기 다른 자리와 버튼에 결합돼 있다. 결과: PC 입력을 최대 880px 한 상자에 모으고 전송 자리에서 컨텍스트를 늘 읽는다. 방법: 기존 composer·bindProject·paintContext·paintSend의 소유권을 유지하면서 공통 동작 자리와 PC 전용 배치를 만든다. 같은 Task가 DESIGN §20.9의 입력·프로젝트·게이지 문장, UI 표준 §5.4·§5.7, UI/UX 원칙 14, TESTS.md의 ConsoleScreen·ConsoleChat 관련 설명을 현재 동작으로 고친다. 터치·비PC와 전송 API는 유지한다.

2. **`model-side-list` — 모델 목록을 설정 오른쪽으로 나눈다** (production 변경 약 290줄) — 읽을 절: 이 설계 §0·§2·§4–6, DESIGN §3·§14.2–14.4·§18.4·§20.9, UI 디자인 표준 §5.7–5.10, UI/UX 원칙 7·11–14. 차이: 3·4·5 및 6의 모델 메뉴 문서·검사. 완료 조건 검사: 기존 TestConsoleChat의 console_chat_test.mjs에서 설정 열기→모델명으로 오른쪽 목록 열기→검색/빈 결과/키보드·위임 클릭 선택→한 번 저장과 두 표면 닫기·포커스 복귀를 검사한다. 목록만 Esc로 닫기·바깥 닫기·빠른 재열림·닫힌 목록 이벤트·소유 패널 숨김·viewport/모드 전환의 검색어·포커스·작성값 보존을 검사한다. TestConsoleScreen의 console_rows_test.mjs는 실제 모델별 단계·상단 이름 갱신·Fast 토글의 payload와 실패 보존을 확인한다. 긴 목록의 입력·저장 응답·같은 대화 갱신은 열린 상태·활성 항목·스크롤을 빼앗지 않아야 한다. 왼쪽 팝업 불이동·점/글자·제공자 배경은 diff와 착륙 뒤 캡처로 확인하며 px·배치 단언을 새로 넣지 않는다. 전체 검사는 gate가 한다. 검토 전 필수 checks: []. 변경 허용 경로: cmd/theora/console/design.js.d/00-templates.js, cmd/theora/console/design.js.d/24-models.js, cmd/theora/console/views.js.d/10-shell.js, cmd/theora/console/console.css.d/38-design.css, cmd/theora/console_chat_test.mjs, cmd/theora/console_rows_test.mjs, docs/core/design/18-console.md, docs/core/design/20-design-chat.md, docs/core/ui-design-standard.md, docs/core/uiux-principles.md, docs/core/TESTS.md. touches: cmd/theora/console/design.js.d/00-templates.js, cmd/theora/console/design.js.d/24-models.js, cmd/theora/console/views.js.d/10-shell.js, cmd/theora/console/console.css.d/38-design.css, docs/core/design/18-console.md, docs/core/design/20-design-chat.md, docs/core/ui-design-standard.md, docs/core/uiux-principles.md, docs/core/TESTS.md. deps: compact-entry.

   brief — 이유: 검색 목록의 크기와 설정 팝업의 배치가 결합돼 있고 보조 줄이 중복된다. 결과: 작은 설정의 위치를 유지하며 오른쪽 제공자별 모델 목록만 열고, 강도·번개·컨텍스트를 간결하게 조작한다. 방법: 기존 모델 controller·native popover·V.placeSurface·menu-head와 저장 큐를 재사용해 두 표면의 열림·위치를 분리한다. 같은 Task가 DESIGN §18.4의 배치와 §20.9의 PC 설정/검색/포커스 문장, UI 표준 §5.7–5.10의 해당 예외, UI/UX 원칙 13–14 및 TESTS.md의 변경된 ConsoleScreen·ConsoleChat 설명을 제자리에서 고친다. 모바일·단일 메뉴의 기존 모드와 일반 메뉴 배치는 유지한다.
