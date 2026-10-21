# 모바일 콘솔을 읽고 조작할 수 있게 한다 (mobile-console)

iPhone 16 Pro Safari에서 콘솔 전체의 내용을 읽고 주요 조작을 끝낼 수 있으며, 채팅 입력과 읽던 맥락이 유지된다.

## 0. 결과

- 원래 요청: iPhone 16 Pro Safari에서 콘솔 UI가 어그러지고 채팅조차 보이지 않으므로 깔끔하게 고친다.
- 사용자 결정: 채팅만이 아니라 Task 보드·그래프·상세·로그, 작업 이력, 프로젝트, 사용량, 비교, 설정 전체 및 알림·메뉴·대화상자를 포함한다. 대화 목록·모델 설정·상세 사용량은 필요할 때 펼치고, 목록과 상세는 좁은 화면에서 하나씩 본다. 표는 유지하며 표 안에서만 가로로 넘긴다. PC의 기존 배치·기능을 유지한다. 이 범위와 확인 방법으로 설계하는 데 동의했다. 등록 동의는 아니다.
- 결과: **iPhone 16 Pro Safari에서 콘솔 전체의 내용을 읽고 주요 조작을 끝낼 수 있으며, 채팅 입력과 읽던 맥락이 유지된다.** 주소창·키보드·화면 방향 변화와 응답 수신이 입력·전송·돌아가기 동작을 가리지 않고, 긴 내용은 지정된 스크롤 영역에서 끝까지 닿는다.
- **리뷰 전 필수:** 구현자와 엔진이 attempt worktree의 기존 candidate gate에서 §9의 계약 테스트를 실행한다. 관찰 결과는 탐색 대상·요청 payload·입력과 선택 범위·저장 후 재진입 값·포커스·읽기 anchor가 유지되는 것이다. 근거는 엔진이 candidate revision에 연결한 gate 원문과 그 안의 완료 조건 테스트다. 별도 실행 출력이나 소스 문자열 검사로 이를 대신하지 않는다. 실행 명령과 사전 실행 결과는 §7에 적는다.
- **착륙 뒤 운영 관찰:** 운영 세션이 새 UI 판본으로 [REVIEW-PROTOCOL §8](../../docs/core/REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자)에 따라 1440×900·1024×768·390×844 CSS px, 라이트·다크의 §7 화면 목록을 캡처한다. 브라우저 확대 200%와 글자만 200%도 구분한다. 페이지의 가로 밀림·내용 잘림·겹침이 없고 마지막 내용과 동작에 닿는지 확인한다. PC·태블릿에서 기존 탐색·표·분할·작성 동작도 확인한다.
- **착륙 뒤 운영 관찰:** 사용자 본인이 iPhone 16 Pro의 실제 Safari에서 세로·가로, 주소창 펼침·접힘, 키보드 열림·닫힘, 한글 조합, 응답 수신 중 과거 글 읽기·전송·대화 전환, 표 스크롤·메뉴·설정 입력을 확인한다. 담당·환경·시점은 앞선 선택에서 동의했다. 운영 세션이 사용자 캡처와 관찰을 모아 `.theora/evidence/mobile-console/`에 UI revision, iOS/Safari 버전, 실제 viewport, 글꼴, 결과·미확인 목록과 함께 남긴다. 실제 Safari 확인을 DOM 검사나 Chromium 캡처로 대신하지 않는다.

## 1. 부족한 것

1-1. **가시 화면의 높이·위치를 셸 전체가 공유하지 않는다.** 일반 workspace는 `100vh`, 휴대폰은 `100dvh - 56px`와 별도 fixed 아래 탭을 사용한다(`cmd/theora/console/console.css:198–205`, `cmd/theora/console/console.css:988–1005`). viewport meta에는 safe-area 확장 선언이 없다(`cmd/theora/console/index.html:5`). 기존 휴대폰 판정과 헤더 접기는 재사용한다(`cmd/theora/console/console.js:356–416`). 실제 키보드 실패 원인은 아직 재현하지 않았으며, visualViewport·safe-area를 한 소유자에서 반영하는 것은 해결 제안이다. → viewport-frame.

1-2. **좁은 화면도 대화 목록을 가로로 상시 배치한다.** 목록 가로 나열·초안 overlay 규칙과 절대 위치 토글이 있다(`cmd/theora/console/console.css:750`, `cmd/theora/console/console.css:852`). 현행 DESIGN도 이를 명시한다(`docs/core/design/20-design-chat.md:158`). 첨부 화면에서는 목록 오른쪽 잘림이 보인다. 대화 이동 때 목록을 유지하고 대화·초안만 바꾸는 경계는 재사용할 수 있다(`cmd/theora/console/design.js:290–330`, `cmd/theora/console/design.js:356–377`). → chat-panels.

1-3. **본문보다 보조 정보와 작성 도구가 공간을 많이 쓴다.** 전달 시점·모델·추론은 한 입력부에 늘 존재하고 flex-wrap으로 여러 줄이 된다(`cmd/theora/console/design.js:24–30`, `cmd/theora/console/console.css:798–829`). 누적·턴별 사용량도 펼침 없이 그린다(`cmd/theora/console/design.js:82–95`). 터치 컨트롤은 이미 44px 최소 크기이므로 이를 줄이는 해결은 부적절하다(`cmd/theora/console/console.css:1005`). IndexedDB 작성값, IME, 동일 대화 입력 DOM, 읽기 anchor는 재사용한다(`cmd/theora/console/design.js:131–170`, `cmd/theora/console/design.js:243–265`, `cmd/theora/console/design.js:334–354`). → chat-tools.

1-4. **목록·상세·표·로그의 모바일 동작을 한 흐름으로 정리할 필요가 있다.** 상세 전체 폭·뒤로·inert 처리는 이미 있다(`cmd/theora/console/console.js:475–520`, `cmd/theora/console/console.css:983–987`). 표와 그래프는 별도 가로 스크롤을 제공한다(`cmd/theora/console/console.css:258–259`, `cmd/theora/console/console.css:691–695`, `cmd/theora/console/table.js:133`). 로그 머리는 고정 높이·nowrap·hidden이므로 긴 모델·상태 정보에 대한 모바일 읽기 경계를 보완해야 한다(`cmd/theora/console/console.css:390–394`). 이 화면들이 실제 Safari에서 모두 깨졌다고 단정하지 않는다. 기존 기능을 보존하며 폭·높이 제약과 복귀 맥락을 정리한다. → content-panels.

1-5. **설정 탐색이 좁아지면 여러 줄로 펼쳐져 본문 공간을 차지한다.** 설정은 200px 메뉴와 본문, 900px 미만에서는 가로 wrap 메뉴다(`cmd/theora/console/console.css:395–399`, `cmd/theora/console/console.css:655`). 설정 renderer는 메뉴와 본문을 한 경계로 제공한다(`cmd/theora/console/views.js:934`). 탭별 주소·자동 저장·실패 입력 유지가 이미 계약이다(`docs/core/design/18-console.md:197–203`). → settings-panels.

1-6. **설정 행의 스와이프가 순서 변경으로 해석될 수 있다.** 모델 행·계정 행 전체에 `touch-action:none`이 있고, 행에서 시작한 pointer 이동을 공용 drag가 받는다(`cmd/theora/console/console.css:418`, `cmd/theora/console/console.css:592`, `cmd/theora/console/console.js:1553–1584`). 모바일 스크롤과 순서 변경의 시작 대상을 분리해야 한다. 기존 drop·저장·정렬 중 제한은 유지한다(`docs/core/design/18-console.md:219–221`, `docs/core/design/18-console.md:230`). → touch-order.

1-7. **떠 있는 영역의 기준이 제각각이다.** 받은편지함은 top 50px·60vh, 메뉴는 innerHeight, 대화 모델 선택은 작성부 absolute를 쓴다(`cmd/theora/console/console.css:246`, `cmd/theora/console/console.css:823–824`, `cmd/theora/console/console.js:641–646`, `cmd/theora/console/console.js:784`가 아니라 `cmd/theora/console/design.js:784–805`). 공용 dialog 본문·동작 분리는 이미 있어 재사용한다(`cmd/theora/console/views.js:217–219`, `cmd/theora/console/console.css:1029–1036`). → floating-panels. 위 인용에서 메뉴의 입력 소유자는 design.js이며 console.js:784는 근거로 사용하지 않는다.

1-8. **기존 자동 검사만으로 실제 모바일 렌더링을 확인할 수 없다.** gate는 affected 계약 테스트와 uicheck를 실행하지만, uicheck의 기본 화면은 1440×900 라이트 네 장이며 실패 시 SKIPPED도 가능하다(`theora.gate.json:2–10`, `docs/core/design/14-checks.md:17–25`). 기존 Node runner를 쓰고 실제 Safari·확대·터치는 별도 관찰해야 한다(`cmd/theora/console_browser_test.go:8–15`, `docs/core/REVIEW-PROTOCOL.md:148–150`). → 모든 Task의 동작 계약 및 §7 착륙 뒤 관찰. 새 화면 sweep gate는 만들지 않는다.

## 2. 공통 셸과 가시 화면

외형은 [UI 디자인 표준](../../docs/core/ui-design-standard.md) §3.7·§4·§5·§9, 동작은 [UI/UX 원칙](../../docs/core/uiux-principles.md) 1·7·11–14를 따른다. 기존 689px 휴대폰 판정, 900px 내용 폭의 상세 분할, 1024px 사이드바 전환을 재사용한다. 새 기기별 UA 분기나 별도 모바일 앱을 두지 않는다.

- `console.js`가 한 문서의 가시 화면 갱신을 소유한다. touch 환경에서 visualViewport가 제공하는 유한한 양수 크기·offset을 사용하며 resize·scroll과 창 resize에 반응한다. 유효하지 않은 측정이나 API 부재에는 기존 CSS `100dvh`와 layout viewport를 사용한다. 장치·키보드 종류를 추측하는 고정 높이 임계값은 두지 않는다.
- 측정값은 CSS 사용자 속성으로 전달하고 셸·아래 내비·떠 있는 표면이 같은 기준을 쓴다. 헤더·내비의 실제 높이를 flex/grid 흐름으로 배분하며 56px를 여러 곳에서 중복 차감하지 않는다. `viewport-fit=cover`와 `env(safe-area-inset-*)`는 바깥 경계에서 한 번 반영한다. 가로 화면의 좌우 안전 영역도 포함한다.
- pinch 확대는 막지 않는다. `scale`이 1이 아닌 동안은 visualViewport 크기에 맞춰 앱을 다시 축소하는 처리를 하지 않고 브라우저 확대·이동에 맡긴다. `maximum-scale`·`user-scalable=no`를 쓰지 않는다.
- 휴대폰에서 편집 가능한 input·textarea·contenteditable에 포커스가 있는 동안은 아래 내비가 입력 공간을 차지하지 않게 접고, 같은 탐색 링크를 기존 헤더 `⋯`에서 이용할 수 있게 한다. 비활성·readonly·range·checkbox·radio는 이 조건에서 제외한다. 메뉴로 포커스가 이동할 때 입력과 메뉴를 다시 만들지 않는다. 편집 포커스가 끝나면 아래 내비를 원래 상태로 돌린다. 키보드가 열렸다는 추정이 아니라 명시된 편집 모드다.
- 헤더 제목·만들기·엔진·알림은 유지하고 보조 동작·검색은 기존 접기 순서를 쓴다. 작은 높이에서도 본문 스크롤과 작성 주 동작을 우선한다. editable 입력 글자는 touch 환경에서 최소 16 CSS px로 제안해 포커스 시 자동 확대의 유발 요인을 줄인다. 실제 Safari 결과는 운영 관찰로 확인하며 PC 글꼴 크기는 유지한다.
- viewport 변경은 라우팅·HTTP 재조회·전송·초안 초기화의 이유가 아니다. 입력 DOM과 선택 범위를 보존하고 대화의 기존 ResizeObserver/anchor 경계가 읽기 위치를 맞춘다. 페이지를 강제 scrollTo하여 키보드를 따라가는 방식은 쓰지 않는다.
- 이 Task에서 DESIGN §18.4, UI 표준 §3.7·§4·§5.7, UI/UX 원칙 13을 현행 동작으로 고친다.

## 3. 대화 본문 우선 배치

### 3.1 대화 목록·초안

- 기존 대화의 1000px 미만 단일 칸 전환을 활용하되 목록을 상시 가로 나열하지 않는다. 대화 머리의 목록 열기에서 세로 목록을 전체 폭으로 열고 뒤로·선택으로 본문에 돌아온다. 새 대화도 목록에서 시작한다. 목록 제목·상태·미읽음 개수는 유지한다.
- 좁은 화면에서는 본문·목록·초안 중 하나만 조작 가능하다. 목록·초안을 열 때 대화 DOM을 제거하지 않고 숨김/inert와 포커스 이동으로 처리한다. 초안 닫기·목록 복귀는 원래 트리거 또는 살아 있는 대화 머리로 포커스를 돌린다. 같은 대화에서 목록을 열었다 닫으면 쓰던 글·첨부·읽던 anchor가 남는다.
- 실제 대화 선택만 기존 navigate와 주소 변경을 사용한다. 늦은 GET은 valid/serial 검사로 버리고 전환 실패는 기존 오류·재시도 경계를 지킨다. 새로고침·직접 링크는 요청 대화 본문으로 시작하며, 데스크톱에서 저장했던 초안 열림 때문에 휴대폰에서 본문을 가리지 않는다. 넓은 화면에서는 기존 세 칸과 초안 저장 선택을 유지한다.
- 폭 전환만으로 목록을 새로 읽거나 /design/read를 보내지 않는다. 좁은 화면에서 목록 또는 초안이 본문을 가린 동안에는 대화의 새 턴을 읽음으로 기록하지 않는다. 본문으로 돌아왔을 때 기존 읽음 경로의 보이는 탭·현재 대화·유효 그리기 조건에 본문 노출 조건을 더해 실제 보인 턴만 보낸다. 읽음 POST 실패 처리와 미읽음 집계는 바꾸지 않는다.
- DESIGN §20.9의 목록·초안·읽음 조건과 UI/UX 원칙 13을 같은 Task에서 고친다.

### 3.2 작성·보조 정보

- 본문 아래에 첨부·textarea·보내기, 응답 중 전달 시점의 두 라벨 버튼, 단일 중지를 둔다. `끝나면 보내기`·`지금 끼어들기`의 의미·기본값·큐 동작은 바꾸지 않는다. 전송을 중지로 바꾸거나 두 전달 방식을 아이콘 하나로 합치지 않는다.
- 휴대폰 모델·추론·Fast는 현재 모델을 보여주는 펼침 안으로 모은다. 선택 상태와 오류·모델 변경 안내는 숨겨서 유실하지 않는다. 펼침은 실제 값 변경이 아니므로 /design/model을 보내지 않는다. 모델 선택·직렬 저장은 기존 소유자가 처리한다.
- 누적 사용량·컨텍스트와 턴별 모델·토큰 상세는 각각 같은 위치의 펼침으로 읽는다. 원래 시각·응답 상태·오류·작업 기록·결정·승인 동작은 보조 정보와 함께 숨기지 않는다. 수치 계산·집계·컨텍스트 기준을 바꾸지 않는다.
- 펼침 상태는 대화/턴별 현재 페이지 메모리로 유지하고 새 저장소를 만들지 않는다. SSE 갱신 중 열림과 포커스를 지키며 삭제된 턴은 메모리에서 버린다. 너비 변경만으로 textarea를 교체하거나 저장한 text·Blob을 지우지 않는다.
- 작성창 최대 높이 40%는 기존 표준을 유지하되 실제 대화 가용 높이를 기준으로 한다. 첨부가 많거나 안내가 길면 보조 구역 안에서 스크롤하며 작성·전송을 화면 밖으로 밀지 않는다. 단순 overflow:hidden으로 내용 접근을 없애지 않는다.
- DESIGN §20.9와 UI 표준 §5.7, UI/UX 원칙 7·14를 같은 Task에서 고친다.

## 4. 목록·상세·설정

### 4.1 보드·작업 이력·프로젝트·사용량·비교

- 기존 `.table-scroll`과 `table.js`를 그대로 사용한다. 페이지 폭을 늘리는 자식의 min-width, 길고 끊기지 않는 제목·경로, 헤더 동작을 해당 영역 안에 제한한다. 표 열·정렬·폭 기억·공용 표 알고리즘은 다시 만들지 않는다. 카드형 목록으로 바꾸지 않는다.
- Task·프로젝트·비교의 목록→상세→뒤로가 동일한 출처·검색·필터·정렬·페이지·선택으로 돌아온다. 상세 뒤 목록은 inert이며 전체 폭 상세에서 숨은 목록을 터치하지 못한다. 내용 폭 변경 시 기존 `sizePanels`와 CSS container 판정이 같은 경계를 쓴다. PC의 저장 분할 폭은 휴대폰에서 덮어쓰지 않는다.
- 그래프는 그래프 내부에서 가로로 이동하고 노드 선택·상세·복귀를 유지한다. 배치 엔진·좌표·노드 의미는 바꾸지 않는다. 로그는 제목과 펼친 머리줄의 내용을 줄바꿈하여 읽을 수 있게 하고 기존 상세/진행 로그 스크롤 주체·하단 추적을 유지한다. 코드·표는 현행 원문 규칙을 따른다.
- DESIGN §18.4–18.6·§18.8, UI 표준 §4·§5.14를 해당 Task에서 고친다.

### 4.2 설정 탐색

- 휴대폰 설정 메뉴는 현재 탭을 알리는 접힌 탐색과 펼친 전체 메뉴로 제공한다. 다른 설정을 선택하면 기존 `/settings/<tab>` 탐색을 하고 메뉴는 닫힌다. 메뉴를 열고 닫는 것만으로 편집 폼을 재생성하거나 저장하지 않는다. 900px 미만의 가로 다중 줄 메뉴가 화면을 채우지 않게 한다. PC 메뉴는 그대로다.
- Provider 계정, Role·모델, 실행 설정(병렬 수·캐시·예산), MCP, 대화(프로필·범위·허락 규칙), 알림, 테마의 모든 현재 탭을 포함한다. 표는 표 안, 설정 본문은 본문 안에서 끝까지 이동한다. 폼은 좁은 폭에서 한 열로 배치하며 테마 샘플은 기존 좁은 화면의 아래 배치를 유지한다.
- 자동 저장과 명시적 저장을 합치지 않는다. 실패 시 입력·오류·다시 시도, 409 시 기존 충돌 처리, 대기 저장의 화면 이동 처리를 유지한다. 테마 편집 맵·쓰인 곳 표시를 viewport 이벤트로 초기화하지 않는다.
- DESIGN §18.9, UI 표준 §4, UI/UX 원칙 13을 같은 Task에서 고친다.

### 4.3 touch 스크롤과 순서 변경

- 계정·역할 모델의 touch 행 본문은 pan-x/pan-y로 스크롤하게 한다. 터치에서만 명확한 순서 이동 손잡이를 제공하고, 그 손잡이에서 시작한 pointer만 기존 dragKinds에 들어간다. 손잡이는 표준의 44×44 대상과 접근 가능한 이름을 갖는다. 새 drag 엔진·장시간 누름 타이머는 두지 않는다.
- 마우스의 기존 행 드래그, 계정 Alt+위/아래, 역할 메뉴 위로/아래로를 유지한다. 계정이 정렬된 상태에서는 touch 손잡이도 기존 제한과 같은 이유로 비활성이다. 열 경계 손잡이·슬라이더는 순서 변경으로 보내지 않는다.
- pointercancel·capture 상실·화면 이탈은 원래 순서를 복원하고 저장 요청을 만들지 않는다. 실제 drop만 기존 계정/역할 저장을 호출한다. 스와이프·취소·정렬 중 드래그에서 요청이 발생하지 않는 것이 핵심 계약이다.
- DESIGN §18.9와 UI 표준 §3.7·§5.2를 같은 Task에서 고친다.

## 5. 메뉴·알림·대화상자

- 셸의 가시 화면 측정값을 사용해 모든 기존 떠 있는 표면의 최대 폭·높이·위치를 맞춘다. 대상은 헤더/엔진/아래 내비/테마/행 메뉴, 열 필터, 계정 사용현황, 받은편지함, 대화 메뉴·모델 선택, 설정 모델·사용 모델 메뉴, 테마 팔레트, 토스트 및 모든 기존 dialog다.
- 화면 밖이면 트리거 위·아래의 사용 가능한 쪽에 배치하고 양 끝을 가시 영역 안으로 제한한다. 긴 목록은 목록 자체가 스크롤한다. 모델 선택처럼 overflow 조상에 잘릴 수 있는 표면은 기존 native popover top layer를 사용하되 원래 DOM의 이벤트 위임·값 소유권을 유지한다. 공용 새 프레임워크는 만들지 않고 기존 views.js의 표면 동작과 console.js의 셸 소유권을 확장한다.
- dialogShell의 제목·본문·확정 쌍을 유지하고 본문만 스크롤한다. 키보드가 올라오거나 가로로 바뀌어도 취소·확정에 닿는다. 폼 오류는 폼 안에 남는다. 토스트·받은편지함은 입력·전송을 덮어 고정하지 않으며 자기 닫기와 스크롤을 제공한다.
- Esc·바깥 누름·선택·닫기에 따른 포커스 복귀, 중첩 표면의 안쪽 우선 닫기, dialog focus trap을 유지한다. 트리거가 제거되었으면 현재 화면의 살아 있는 대응 트리거/머리로 복귀하고 숨은 요소에 포커스를 보내지 않는다. viewport 변화 자체는 표면 닫기·폼 취소·요청 발송이 아니다.
- DESIGN §18.4·§18.9·§18.10·§20.9, UI 표준 §5.10–§5.12를 같은 Task에서 고친다.

## 6. 소유권·실패 경계·병행 변경

서버 endpoint·store·SSE 프로토콜·실행 권한·모델 선택 검증은 바꾸지 않는다. console.js는 셸/탐색/설정 이벤트, design.js는 대화/작성/읽음, views.js는 기존 표현·표면, table.js는 기존 표 폭·정렬을 계속 소유한다. 새 Go 패키지·DB 표·의존성·역할·tool·재시도 정책이 필요하지 않다.

이미 열린 Goal인 table-fit, role-model-tables, board-group-control의 제목을 구현 증거로 삼지 않는다. 이 설계는 직접 본 현재 경계를 기반으로 하며 해당 Goal의 열 폭 산정·설정 표 전환·일괄 제어를 대신 구현하지 않는다. 각 attempt의 base에 착륙한 변경은 같은 기능을 유지한 채 모바일 배치에 적용한다. 공통 CSS·JS·DESIGN을 함께 만지므로 본 Goal의 Task는 좁은 순서로 직렬화한다. 별도 Goal 브랜치나 수동 통합은 하지 않는다.

## 7. 검증과 남길 근거

### 사전 실행 관찰

설계 시 checkout은 `main...origin/main`, 미수정 상태였으며 HEAD는 `cfd4fd742b34f1be3a0329f0e0014987850ea388`이었다. 직접 실행한 결과:

- `go run ./cmd/gatetest -timeout=45m ./cmd/theora` → exit 0. 내부 `go test github.com/almightie0214/igor-theora/cmd/theora -count=1 -timeout=45m0s`, 출력 `ok ... 113.190s`.
- `go build ./...` → exit 0.
- `go vet ./...` → exit 0.
- `go run ./cmd/structurecheck -root .` → exit 0, complete true, soft_warnings 98, hard_findings 0, blocking_findings 0.

이는 기존 검사 경로의 실행 가능성이지 아직 없는 모바일 변경의 통과 근거가 아니다. 전체 gate와 uicheck·실제 Safari는 실행하지 않았다. packet의 Base 확인 실패는 attempt worktree 식별 문제이며 designer는 checkout만 읽었다. 이를 구현 base 검증 성공으로 보고하지 않는다.

### 리뷰 전 필수

모든 Task는 위와 같은 `go run ./cmd/gatetest -timeout=45m ./cmd/theora`로 실행 가능한 기존 Go 계약의 Node fixture에 동작 단언을 넣는다. candidate gate는 실제 affected를 선정하며 이 Goal의 console 자산 변경은 cmd/theora에 속한다. build·vet·structurecheck 및 기존 uicheck도 설정된 gate가 실행한다. **전체 검사는 gate가 한다.** Node 프로세스는 `console_browser_test.go`의 기존 runner만 사용한다. 기존 계약 입력의 추가라면 그 표/시나리오에 더하고, 별도 새 외부 약속이 필요하면 DESIGN 절과 TESTS.md를 대응시킨다. 크기·색·픽셀·CSS 문자열·뷰포트 sweep 단언은 만들지 않는다.

구현자는 spec의 테스트가 candidate gate 안에 실제로 실행되도록 연결하고, 리뷰어는 그 candidate의 gate 원문과 diff에서 단언을 대조한다. 영속 작성값의 검사는 응답만 보지 않고 같은 IndexedDB를 공유하는 새 controller에서 text·Blob을 다시 읽어 확인한다. 시간·연결은 기존 가짜 경계의 신호로 진행하며 sleep·임의 timeout·일반 도구 부재 skip을 추가하지 않는다.

### 착륙 뒤 운영 관찰의 화면·행동 목록

운영 세션은 §0 환경에서 아래를 확인하고 항목별 캡처/결과를 남긴다. 목록 전체는 모든 크기·테마의 진입 화면을 포함하며, 실패 입력과 실시간 시나리오는 격리 데이터에서 수행한다. 실제 운영 설정·DB를 검증용으로 바꾸지 않는다.

1. 대화: 빈/긴 대화·목록·초안 세 탭, 접힌/펼친 사용량·모델, 긴 첨부·Markdown 표/코드, 결정·승인 카드, 전송 실패, 응답 중 과거 위치, 대화 전환·복귀. 실제 기기에서 한글 조합 중 Enter·버튼 입력이 보내지지 않고 조합 종료 뒤 자동 전송되지 않음을 확인한다.
2. Task 보드 상태별·Goal별·그래프, Task 상세 로그·개요·Goal, 작업 이력 두 보기와 페이지 복귀. 표 양끝·그래프 끝 노드·긴 로그 마지막 줄·행 동작·검색·필터에 닿는지 본다.
3. 프로젝트 목록·상세·추가, 사용량 세 보기·Jev, 비교 목록·보고서·만들기. 생성은 격리 fixture를 쓰고 운영 작업을 만들지 않는다.
4. 설정의 일곱 탭과 내부 폼·표·테마 팔레트, 계정/모델 순서 변경과 스크롤, 실패·409의 입력/오류, 마지막 저장 동작.
5. 헤더/엔진/행/하단/선택/테마 메뉴, 받은편지함·사용현황·토스트·대화상자. 키보드 열린 상태에서 입력·닫기·취소·확정 접근, 안쪽 우선 닫기와 포커스 복귀.
6. 사용자 iPhone에서는 키보드·주소창·회전을 각각 바꾸고 pinch 확대 및 Safari 글자 확대도 확인한다. 본문·입력·전송 중 하나를 가려 해결한 화면은 실패다. PC에서는 같은 내용을 기존 세 칸/분할·마우스·키보드로 사용한다.

캡처·UI revision·환경·실행/미실행 항목을 `.theora/evidence/mobile-console/`에 남긴다. 발견한 제품 문제는 REVIEW-PROTOCOL §8에 따라 후속 Goal로 처리하고 현재 관찰을 성공으로 꾸미지 않는다. 이 관찰은 병합 전 필수 동작 검사와 별개다.

## 8. 하지 않는 것

네이티브 iOS 앱·PWA·오프라인 동기화, 새로운 UI 프레임워크, 서버/DB/API 변경, provider·비용·계정 정책 변경, 표 알고리즘·그래프 배치 재작성, PC 전면 재디자인, 운영 DB·설정 변경, 실제 Safari를 대체한다고 주장하는 자동 화면 테스트, uicheck 질문·임계값·gate 정의 변경은 하지 않는다. 모든 인접 화면을 새로 꾸미는 것이 아니라 현재 기능의 모바일 접근성을 고친다. 새 기기별 숫자 한도나 전체 CSS 리팩터를 끼워 넣지 않는다.

## 9. Task

각 Task는 §0·§7·§8과 자기 지정 절을 읽는다. 크기는 구현 변경의 계획치이며 검증된 측정치가 아니다. 동작을 바꾸는 Task가 적힌 DESIGN 절을 그 자리에서 현행 설명으로 고친다. TESTS.md는 필요한 계약 설명만 수정하며 테스트를 숨기거나 삭제하지 않는다.

1. **`viewport-frame` — 셸을 가시 화면에 맞춘다** (약 280줄) — 설계 §2·§6·§7. 부족한 것: 1-1, 1-8. 완료 조건 테스트: 리뷰 전 필수 `TestConsoleNavigation`의 기존 toolbar/navigation fixture에 가시 화면 resize·scroll·API 부재·무효 값·확대 이벤트 동안 현재 경로·검색·입력 노드/선택 범위가 유지되고 추가 POST가 없는 경우, 편집 포커스에서 접힌 내비 링크로 같은 화면에 이동하고 종료 후 기존 내비로 돌아가는 경우를 추가한다. 담당 구현자/엔진, 환경 attempt worktree, 근거 candidate gate 원문. 픽셀 배치는 §7 착륙 뒤 운영 관찰이다. 변경 허용 경로: `cmd/theora/console/index.html`, `cmd/theora/console/console.css`, `cmd/theora/console/console.js`, `cmd/theora/console_toolbar_test.mjs`, `cmd/theora/console_project_route_test.mjs`, `docs/core/design/18-console.md`, `docs/core/ui-design-standard.md`, `docs/core/uiux-principles.md`, `docs/core/TESTS.md`. touches: `cmd/theora/console/index.html`, `cmd/theora/console/console.css`, `cmd/theora/console/console.js`, `docs/core/design/18-console.md`, `docs/core/ui-design-standard.md`, `docs/core/uiux-principles.md`. deps: 없음.

brief — 왜: 키보드·주소창과 별개인 높이 계산이 주요 조작을 가릴 수 있다. 무엇을: safe-area를 포함한 셸과 편집 중 내비를 가시 화면에 맞춘다. 어떻게: console.js의 기존 셸에 측정 소유권을 두고 CSS 배분·기존 toolbar 접기를 사용하며 DESIGN §18.4를 고친다.

2. **`chat-panels` — 대화 목록과 초안을 선택해 연다** (약 270줄) — 설계 §3.1·§6·§7. 부족한 것: 1-2, 1-8. 완료 조건 테스트: 리뷰 전 필수 `TestConsoleChat`, `TestUILifecycle`의 기존 chat/restart fixture에서 목록·초안 열고 닫기, 대화 선택·뒤로·직접 진입·전환 GET 실패·늦은 응답을 통과시킨 뒤 대상/포커스/작성 text·Blob·선택 범위·목록 위치가 맞는지 검사한다. `TestConsoleDesignUnread`에는 목록/초안에 가린 본문의 새 턴은 읽음 POST가 없고 본문 복귀 뒤 그 턴만 읽히는 경우를 추가한다. 담당 구현자/엔진, 환경 attempt worktree, 근거 candidate gate 원문. 변경 허용 경로: `cmd/theora/console/design.js`, `cmd/theora/console/console.css`, `cmd/theora/console_chat_test.mjs`, `cmd/theora/console_restart_test.mjs`, `cmd/theora/console_unread_test.mjs`, `cmd/theora/rows_dom.mjs`, `docs/core/design/20-design-chat.md`, `docs/core/uiux-principles.md`, `docs/core/TESTS.md`. touches: `cmd/theora/console/design.js`, `cmd/theora/console/console.css`, `docs/core/design/20-design-chat.md`, `docs/core/uiux-principles.md`. deps: `viewport-frame`.

brief — 왜: 가로 대화 목록이 본문 공간과 탐색을 막는다. 무엇을: 좁은 화면에서 본문·목록·초안을 하나씩 조작하고 돌아온다. 어떻게: 기존 draw/navigate·editor·읽음 경계를 유지하고 노출 조건·포커스를 보강하며 DESIGN §20.9를 고친다.

3. **`chat-tools` — 작성 도구와 사용량을 접어 정리한다** (약 280줄) — 설계 §3.2·§6·§7. 부족한 것: 1-3, 1-8. 완료 조건 테스트: 리뷰 전 필수 `TestConsoleChat`과 `TestUILifecycle`의 chat/restart fixture에서 보조 펼침·viewport 변화·SSE 갱신 중 입력 노드/선택·첨부·읽기 anchor와 펼침이 유지되는지 검사한다. 모델 펼침만으로 저장하지 않고 실제 변경만 기존 model payload를 보내는지, queue/steer/stop 대상이 유지되는지, IME 중 전송이 없고 빈 입력 거부·전송 실패 뒤 같은 IndexedDB를 공유하는 새 controller에서 text·Blob이 남는지 기존 시나리오를 확장한다. 담당 구현자/엔진, 환경 attempt worktree, 근거 candidate gate 원문. 변경 허용 경로: `cmd/theora/console/design.js`, `cmd/theora/console/console.css`, `cmd/theora/console_chat_test.mjs`, `cmd/theora/console_restart_test.mjs`, `cmd/theora/rows_dom.mjs`, `docs/core/design/20-design-chat.md`, `docs/core/ui-design-standard.md`, `docs/core/uiux-principles.md`, `docs/core/TESTS.md`. touches: `cmd/theora/console/design.js`, `cmd/theora/console/console.css`, `docs/core/design/20-design-chat.md`, `docs/core/ui-design-standard.md`, `docs/core/uiux-principles.md`. deps: `chat-panels`.

brief — 왜: 여러 줄 보조 도구와 사용량이 대화 읽을 공간을 잠식한다. 무엇을: 작성·전송·중지는 남기고 모델/사용량을 펼쳐 본다. 어떻게: 기존 composer·직렬 model 저장·IndexedDB·읽기 anchor를 재사용하며 DESIGN §20.9를 고친다.

4. **`content-panels` — 목록과 상세의 모바일 맥락을 지킨다** (약 240줄) — 설계 §4.1·§6·§7. 부족한 것: 1-4, 1-8. 완료 조건 테스트: 리뷰 전 필수 `TestConsoleNavigation`의 project-route/panel-head fixture에 좁은 내용 영역에서 Task·프로젝트·비교 상세를 열고 뒤로/브라우저 뒤로 돌아온 출처·검색·필터·정렬·페이지·선택·포커스와 숨은 목록 inert를 검사한다. `TestConsoleGraph`와 `TestConsoleScreen`의 기존 graph/rows fixture에 상세 복귀 후 노드 선택과 과거 로그 읽기 중 새 로그가 위치를 빼앗지 않는 입력을 필요한 경우만 추가한다. `TestConsoleTables`는 표 정렬·저장 폭·동작 대상의 기존 계약을 유지한다. 담당 구현자/엔진, 환경 attempt worktree, 근거 candidate gate 원문. 표·그래프 끝과 긴 로그의 시각 접근성은 §7 착륙 뒤 운영 관찰이다. 변경 허용 경로: `cmd/theora/console/console.css`, `cmd/theora/console/console.js`, `cmd/theora/console_project_route_test.mjs`, `cmd/theora/console_panel_head_test.mjs`, `cmd/theora/console_graph_interaction_test.mjs`, `cmd/theora/console_rows_test.mjs`, `docs/core/design/18-console.md`, `docs/core/ui-design-standard.md`, `docs/core/TESTS.md`. touches: `cmd/theora/console/console.css`, `cmd/theora/console/console.js`, `docs/core/design/18-console.md`, `docs/core/ui-design-standard.md`. deps: `chat-tools`.

brief — 왜: 좁은 목록·상세와 긴 로그에서도 원래 작업으로 돌아갈 수 있어야 한다. 무엇을: 영역 안 스크롤과 상세 복귀 맥락을 맞춘다. 어떻게: 기존 table/graph/sizePanels 경계를 유지하고 최소 크기·로그 머리 배치를 정리하며 DESIGN §18.4–18.6·§18.8을 고친다.

5. **`settings-panels` — 설정 탐색과 본문을 모바일에 맞춘다** (약 240줄) — 설계 §4.2·§6·§7. 부족한 것: 1-5, 1-8. 완료 조건 테스트: 리뷰 전 필수 `TestConsoleSettings`의 account-table fixture와 `TestConsoleNavigation`의 project-route fixture에서 설정 메뉴 열고 닫기·탭 이동·뒤로·늦은 설정 응답 후 현재 탭과 미저장 값이 유지되는지 검사한다. 기존 저장 실패/409 계약은 바꾸지 않고 메뉴 조작만으로 POST가 없으며 실제 변경만 저장되는지 확인한다. `TestConsoleTheme`의 theme fixture에서 편집 중 메뉴/viewport 변화가 테마 값·포커스를 초기화하지 않는 경우를 추가한다. 담당 구현자/엔진, 환경 attempt worktree, 근거 candidate gate 원문. 일곱 탭의 마지막 내용·버튼 접근은 §7 착륙 뒤 운영 관찰이다. 변경 허용 경로: `cmd/theora/console/console.css`, `cmd/theora/console/console.js`, `cmd/theora/console/views.js`, `cmd/theora/console_account_table_test.mjs`, `cmd/theora/console_project_route_test.mjs`, `cmd/theora/console_theme_test.mjs`, `docs/core/design/18-console.md`, `docs/core/ui-design-standard.md`, `docs/core/uiux-principles.md`, `docs/core/TESTS.md`. touches: `cmd/theora/console/console.css`, `cmd/theora/console/console.js`, `cmd/theora/console/views.js`, `docs/core/design/18-console.md`, `docs/core/ui-design-standard.md`, `docs/core/uiux-principles.md`. deps: `content-panels`.

brief — 왜: 여러 줄 설정 메뉴가 모바일 본문을 밀고 편집 연속성이 필요하다. 무엇을: 설정 전체를 접힌 탐색과 가용 본문으로 제공한다. 어떻게: 기존 settings renderer·주소·저장 큐를 유지하며 DESIGN §18.9를 고친다.

6. **`touch-order` — 스크롤과 순서 변경의 터치를 나눈다** (약 200줄) — 설계 §4.3·§6·§7. 부족한 것: 1-6, 1-8. 완료 조건 테스트: 리뷰 전 필수 `TestConsoleSettings`의 account-table fixture에서 touch 행 스와이프·열 경계·슬라이더 조작은 순서 저장을 보내지 않고, 손잡이 drop만 올바른 계정/역할 순서를 보내며, 정렬 중·pointercancel·capture 상실은 원래 순서와 저장 무발생을 지키는지 검사한다. 기존 마우스·키보드 순서 변경 계약도 유지한다. 담당 구현자/엔진, 환경 attempt worktree, 근거 candidate gate 원문. 실제 touch 스크롤 편의는 §7 착륙 뒤 운영 관찰이다. 변경 허용 경로: `cmd/theora/console/console.css`, `cmd/theora/console/console.js`, `cmd/theora/console/views.js`, `cmd/theora/console_account_table_test.mjs`, `cmd/theora/console_project_route_test.mjs`, `docs/core/design/18-console.md`, `docs/core/ui-design-standard.md`, `docs/core/TESTS.md`. touches: `cmd/theora/console/console.css`, `cmd/theora/console/console.js`, `cmd/theora/console/views.js`, `docs/core/design/18-console.md`, `docs/core/ui-design-standard.md`. deps: `settings-panels`.

brief — 왜: 행 전체 드래그가 손가락 스크롤을 순서 변경으로 만들 수 있다. 무엇을: touch에서 스크롤과 의도적인 순서 변경을 분리한다. 어떻게: 기존 dragKinds의 시작 대상을 손잡이로 한정하고 drop·저장 경계를 재사용하며 DESIGN §18.9를 고친다.

7. **`floating-panels` — 메뉴와 대화상자를 화면 안에 둔다** (약 290줄) — 설계 §5·§6·§7. 부족한 것: 1-7, 1-8. 완료 조건 테스트: 리뷰 전 필수 `TestConsoleNavigation`, `TestConsoleSettings`, `TestConsoleChat`의 기존 toolbar/account-table/chat fixture에서 열린 표면의 viewport 변경 뒤 선택·입력·대상 유지, 안쪽 Esc 우선 닫기, 선택/취소/바깥 누름의 포커스 복귀와 닫힌 표면 조작 불가를 검사한다. dialog 실패 입력은 그대로 남고 재확정 때 원래 대상 payload를 보내는 기존 계약을 유지한다. 새 top-layer 모델 메뉴에서 검색·키보드 선택·이벤트 위임이 동작하는지 검사한다. 담당 구현자/엔진, 환경 attempt worktree, 근거 candidate gate 원문. §5 전체 표면의 잘림·키보드 가림·확정 버튼 접근은 §7 착륙 뒤 운영 관찰이다. 변경 허용 경로: `cmd/theora/console/console.css`, `cmd/theora/console/console.js`, `cmd/theora/console/design.js`, `cmd/theora/console/views.js`, `cmd/theora/console/theme.js`, `cmd/theora/console_toolbar_test.mjs`, `cmd/theora/console_account_table_test.mjs`, `cmd/theora/console_chat_test.mjs`, `cmd/theora/console_theme_test.mjs`, `cmd/theora/console_project_route_test.mjs`, `cmd/theora/rows_dom.mjs`, `docs/core/design/18-console.md`, `docs/core/design/20-design-chat.md`, `docs/core/ui-design-standard.md`, `docs/core/TESTS.md`. touches: `cmd/theora/console/console.css`, `cmd/theora/console/console.js`, `cmd/theora/console/design.js`, `cmd/theora/console/views.js`, `cmd/theora/console/theme.js`, `docs/core/design/18-console.md`, `docs/core/design/20-design-chat.md`, `docs/core/ui-design-standard.md`. deps: `touch-order`.

brief — 왜: 각자 다른 viewport 기준의 메뉴와 dialog가 키보드·회전 때 가려질 수 있다. 무엇을: 모든 기존 표면을 가시 영역에서 조작하고 닫는다. 어떻게: 셸의 측정값과 기존 popover/dialogShell을 사용하고 DESIGN §18.4·§18.9·§18.10·§20.9를 고친다.
