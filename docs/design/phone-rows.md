# 휴대폰 화면의 줄 밀림을 없애 본문 높이를 넓힌다 (phone-rows)

휴대폰 배치에서 화면의 틀(머리·도구 줄·표 행·버튼 묶음·토스트·입력부)은 한 줄이다. 넘치면 줄을 바꾸지 않고 말줄임·`⋯` 접기·그 줄 안 가로 스크롤로 처리하고, 말줄임한 글은 터치로 전체를 읽는 길을 둔다. 줄바꿈은 읽는 글에만 쓴다. 이 기준과 세로 예산을 UI 표준에 적고 모든 화면에 적용한다. 넓은 화면의 배치는 바꾸지 않는다.

## 0. 결과

사용자 요청(2026-10-25), 순서대로:

1. "PC모드도 물론 수정할 UI의 디테일들이 많지만, 모바일 모드는 지금 아주 못써먹을 정도야. 이걸 먼저 어떻게든 하지 않으면 안되겠어. 상단과 하단이 너무 많은 높이를 차지해서, 채팅 내용이 2~3줄밖에 보이지 않고있기도 하고 말야."
2. 대화 화면만 고치는 초안을 쓰는 중에: "모바일 화면에 대한 적확한 기준을 세우고 채팅화면 뿐 아니라 다른 화면들도 다 적용하는게 좋겠어. 쓸데없이 줄이 밀려서 높아지는 곳이 없게끔."

### 0.1 측정

운영 콘솔(이 초안 작성 시점 main)을 운영자 로컬 도구 `.theora/tools/phone-audit.mjs`로 쟀다. 도구는 headless Edge를 375×812, 터치(`pointer: coarse`, `hover: none`)로 띄워 26개 상태(화면·열린 메뉴·대화상자·키보드·토스트)를 연다. 상태마다 성립 조건(예: 메뉴가 열림, 상세가 닫힘, textarea에 포커스가 있고 아래 내비가 헤더 메뉴로 접힘, 토스트가 있음)을 먼저 확인하고, 성립하지 않으면 재지 않고 `missing`으로 적는다. 토스트 상태 밖에서는 토스트를 지운 뒤 잰다. 키보드 상태는 375×470으로 줄이고 대화 textarea를 CDP 터치 탭으로 눌러 실제 편집 포커스를 만든다. 토스트 상태는 Task 상세의 로그 복사를 눌러 만든다(headless의 클립보드 거부로 오류 토스트가 뜬다). 안전 영역은 0, 글자 크기는 기본이다. 기록하는 것:

- 본문 스크롤 영역의 위·아래 경계와, 그 위·아래에 쌓인 띠(바깥 여백 포함 높이).
- 화면 밖까지 포함한 모든 배치된 요소 중 자식이 두 줄 이상으로 밀린 행(`flex-wrap` 행 또는 인라인 자식). 자식 상자를 위에서부터 놓아 앞 줄의 아래 끝과 세로로 겹치지 않는 자식이 나오면 새 줄로 센다(높이가 다른 자식이 한 줄에 정렬된 것은 한 줄). 읽는 글(`p`·`pre`·`li`·textarea·Markdown·긴 원문 상자·run 머리줄·토스트 설명·선택지 설명)과 SVG 내부는 뺀다.
- 높이 48을 넘는 표 행, 두 줄이 된 라벨.

결과는 `.theora/evidence/phone-rows/before/`(`audit.json`과 상태별 캡처)에 있다. 공통: 헤더 55, 아래 내비 56(편집 포커스 동안 0).

| 화면 | 본문 시작 / 본문 높이 | 줄 밀림 |
|---|---|---|
| 토스트(Task 상세 위) | 토스트 하나당 +84 | 오류 알림 하나(제목 두 줄)가 68 상자 + 위아래 바깥 여백 16으로 본문 위에 쌓임 |
| 대화(사용량·Goal 링크 있는 대화) | 247 / 358 | 대화 머리 192, 네 줄(목록·이름 / 제목·메뉴 / 사용량 펼침 / Goal 링크). 입력부 151(입력 상자 / 설정 줄이 모델 버튼과 컨텍스트 막대 두 줄로 밀림) |
| 같은 대화, 키보드(375×470, 편집 포커스) | 247 / **72** | 위와 같음. 본문 약 3줄 |
| 대화 새 대화 | 125 / 480 | 머리 70, 입력부 151(설정 줄이 프로젝트 선택·모델과 컨텍스트 두 줄로 밀림) |
| 대화 목록 | — | `뒤로` 버튼이 혼자 한 줄(약 64, 캡처 확인) |
| Task 상세 | 288 / 444 | `뒤로` 혼자 한 줄 44 → 머리 117(맥락 경로 / 제목 / 상태 / `답변 · 지시` 펼침) → 탭 줄 60(바깥 여백 포함) |
| 프로젝트 목록 | — | 프로젝트 표 행 89(행 동작 `Goal · 개요`가 두 줄로 밀림) |
| 프로젝트 상세 | — | `뒤로` 혼자 한 줄 44 → 제목 → 상태 칩(캡처 확인) |
| Task 보드 그래프 | — | Goal 이름표 80(두 줄) |
| 설정 공통 | — | 설정 메뉴 트리거(탭 이름) 아래 같은 이름의 섹션 제목이 한 번 더 나옴(캡처 확인) |
| 설정 · Provider 계정 | — | 계정 행 86~141(사용량 창이 세로로 쌓임, 5개) |
| 설정 · Role·모델 | — | 모델 행 81(18개), 강도 값 표시 네 줄 |
| 설정 · 실행 설정 | — | 캐시 표 셀 세 줄(행 64) |
| 설정 · MCP | — | 프리셋 버튼 묶음 88(두 줄) |
| 설정 · 대화 | — | 규칙 표 행 61~81(8개), 규칙 글 두 줄 |
| 설정 · 테마 | — | 색 항목 머리 100~140(49개, 두 줄), 색 설명 두 줄 |

나머지 상태(보드 세 보기, Goal 추가 대화상자, 도구 메뉴, 받은편지함, 엔진 메뉴, 작업 이력, 사용량, 비교, 설정의 알림)는 줄 밀림·초과 행이 없다.

### 0.2 기준 (UI 표준에 들어갈 내용)

**적용 범위.** 휴대폰 배치(UI 표준 §3.7의 정의, 창 폭 689 미만)에만 적용한다. 넓은 화면의 배치는 바꾸지 않는다.

**1. 세로 예산.** 본문 스크롤 영역 위아래에 늘 있는 띠는 다음뿐이며, 높이는 바깥 여백을 포함한 값이다. 상한은 안전 영역 0·기본 글자 크기의 값이다. 위쪽 안전 영역은 헤더에, 아래쪽 안전 영역은 아래 내비(접힌 동안은 입력부)에 더한다. 글자만 키웠을 때는 UI 표준 §3.7의 글자 확대 규칙대로 행이 글자를 담도록 늘어나며 이 상한을 적용하지 않는다(그때도 2의 한 줄 규칙은 지킨다).

| 띠 | 상한 | 비고 |
|---|---|---|
| 헤더 | 56 + 위쪽 안전 영역 | 한 줄(지금 규칙) |
| 아래 내비 | 56 + 아래 안전 영역 | 편집 포커스 동안 헤더 메뉴로 접힘(지금 규칙) |
| 화면 머리 | 52 | 상세의 뒤로·제목·동작, 대화의 목록·제목·메뉴, 설정의 메뉴 트리거 |
| 상세 맥락 줄 | 28 | 상세 머리 아래 한 줄(경로 · 상태) |
| 상세 펼침 머리 | 44 | `답변 · 지시`처럼 닫힌 펼침 머리 한 줄. 펼치면 펼친 동안만 커짐 |
| 상세 탭 줄 | 48 | |
| 입력부 기본 상태 | 110 | 빈 입력 한 줄, 첨부·안내·오류 없음, 도구 접힘. 그 밖의 상태(여러 줄 입력, 첨부, 전달 안내, 오류, 펼친 도구)는 DESIGN §20.9의 높이 배분 규칙을 그대로 따른다 |
| 토스트 | 알림 하나당 52 | 44 한 줄 + 바깥 여백. 펼친 알림은 펼친 동안만 커지고, 스택 상한(가시 높이 1/4)과 흐름 배치는 지금 규칙 |

**2. 한 줄 요소.** 다음은 휴대폰에서 줄을 바꾸지 않는다: 헤더, 화면·상세·섹션·펼침 머리, 상세 맥락 줄, 탭 줄, 도구 줄과 버튼 묶음, 표 머리·표 행·그룹 행·목록 행, 입력부 설정 줄, 턴 메타·대기 표시 줄, 그래프 이름표, 토스트(닫힌 상태). 표·목록 행의 높이는 48 이하다(터치 44 + 선).

**3. 넘칠 때.** 줄을 바꾸는 대신 다음 순서로 처리한다.

1. 이름·제목·값 글자는 한 줄 말줄임.
2. 보조 동작은 그 줄 끝 `⋯` 메뉴로 접는다. 주 동작과 뒤로·닫기는 접지 않는다.
3. 같은 종류가 여럿인 묶음(프리셋 버튼, 사용량 창, 상태 칩)은 그 줄 안에서 가로로 스크롤한다.
4. 표 셀에 값이 여럿이면 셀 안에서 가로로 잇고(`·` 또는 나란한 칸), 표 전체가 표 영역 안에서 가로로 스크롤한다(지금 규칙).

**4. 말줄임한 글을 읽는 길.** 말줄임은 터치로 전체를 읽는 길이 있을 때만 쓴다(원칙 14). 툴팁과 접근 이름만으로는 길이 아니다. 길은 다음 중 하나다: 그 행·이름을 누르면 전체가 보이는 화면(상세·Goal 탭)이 열린다, 같은 화면의 메뉴·펼침에 전체가 있다, 또는 **펼쳐 읽기**다. 펼쳐 읽기는 말줄임한 제목을 누르면(Enter·Space 포함) 그 자리에서 전체를 줄바꿈해 보이고 다시 누르면 접는 공통 동작이며 `aria-expanded`로 상태를 알린다. 펼친 동안의 높이 증가는 사람이 고른 것이므로 예산 밖이다.

**5. 줄바꿈을 쓰는 곳.** 읽는 글만: 대화 메시지·Markdown·섹션 설명 문단·선택지 설명·오류 원문·로그 원문과 펼친 로그 행·입력 중인 글·펼쳐 읽기로 연 글, 사람이 연 메뉴·선택 목록의 항목 이름(떠 있는 표면이라 본문 높이를 쓰지 않고, 열린 목록이 그 이름의 읽는 길이다). 로그의 run 머리줄은 진행 상태를 자르지 않기 위해 줄을 바꾼다(UI 표준 §5.14, DESIGN §18.6, 바꾸지 않음).

**6. 반복 금지.** 같은 화면에서 같은 제목을 두 번 보이지 않는다(설정 메뉴 트리거가 탭 이름을 보이면 섹션 첫 제목은 같은 이름을 반복해 보이지 않는다. 접근 구조의 heading은 남긴다). 같은 동작의 두 버튼을 한 줄에 두지 않는다(전체 폭 상세의 `뒤로`와 `닫기`, 이미 전체 폭인 상세의 `확대`).

**7. 확인 방법.** 휴대폰 배치 검수는 375×812와 375×470(입력에 터치 포커스) 터치 화면에서 요소 크기(`getBoundingClientRect`, 바깥 여백 포함)로 잰다: 1의 띠 밖의 띠가 없는지, 띠마다 상한 안인지, 2의 한 줄 요소가 두 줄로 밀린 곳이 없는지(5의 읽는 글 제외), 표·목록 행이 48 이하인지. gate의 DOM 검사는 배치를 고정하지 않는다(DESIGN §3.3).

### 0.3 화면별 결과

- **토스트**: 알림마다 한 줄(아이콘 · 제목 말줄임 · 닫기). 설명이 있거나 제목이 잘리면 토스트 본문을 눌러 펼쳐 읽는다(링크·버튼 누름은 그대로 그 동작). 펼침이 자동 닫힘 타이머를 멈추는 것은 지금의 포커스·포인터 멈춤과 같다.
- **Task 상세·프로젝트 상세**: 전체 폭으로 열린 동안 머리 한 줄 = `뒤로`(아이콘 버튼, 접근 이름 `뒤로`) · 제목(말줄임, 펼쳐 읽기) · 상세 동작. 같은 동작인 `닫기`와 `확대`는 숨긴다. 그 아래 맥락 줄 한 줄(경로 · 상태, 말줄임. 경로의 Goal 전체 이름은 Goal 탭), `답변 · 지시` 펼침 머리, 탭 줄. 프로젝트 Goal 표 상태 셀과 프로젝트 표 행 동작은 한 줄(행 동작이 넘치면 `⋯`).
- **열린 목록**: 사람이 연 메뉴·선택 목록(모델 메뉴, 새 대화 프로젝트 메뉴 등)의 항목 이름은 휴대폰에서 말줄임하지 않고 줄바꿈해 전문을 보인다. 지금 한 줄 말줄임 + `title`인 공통 메뉴 항목 이름(`.menu-label`)도 같다.
- **그래프**: Goal 이름표는 한 줄 말줄임이고 이름표를 누르면 펼쳐 읽기다(지금 이름표는 `title`만 있고 그 자리 누름은 그래프 선택을 푼다). 이름표 밖 빈 곳 누름의 선택 해제는 그대로다.
- **읽는 길 일반**: 위에 적지 않은 말줄임 자리는 이미 있는 길(행을 누르면 그 상세가 열림, Goal 탭)이 있으면 그 길을 쓰고, 없으면 펼쳐 읽기를 쓴다. 구현자는 응답에 자리마다 쓴 길을 적는다.
- **대화**: 머리 한 줄 = 목록 열기 · 사진 · 저장 제목(말줄임) · 머리 메뉴 · 초안 토글. 프로필 이름 글자는 사진의 alt·접근 이름으로 남는다. 머리 `⋯` 메뉴 맨 위에 읽기 블록(전체 제목, 누적 사용량 요약)과 등록 초안의 Goal 링크 항목이 있고, 구분선 뒤에 기존 설정·압축·초기화·삭제가 온다. 휴대폰에서는 사용량이 메뉴에 늘 보이므로 사용량 펼침(`usage:<chat>`)을 두지 않는다. 입력부 두 줄: 입력 상자 줄과 설정 줄(프로젝트 선택·모델 버튼·컨텍스트 막대를 한 줄에, 컨텍스트 막대가 남은 폭). 턴 메타·대기 표시·결정 카드 메타는 한 줄. 대화 목록의 `뒤로`는 목록 첫 줄 안의 아이콘 버튼이고 목록 행 제목은 한 줄 말줄임(누르면 그 대화가 열려 메뉴에서 전체 제목을 읽는다).
- **설정**: 섹션 첫 제목이 메뉴 트리거와 같으면 휴대폰에서 보이지 않는다. Provider 계정 행은 계정 이름 · 사용량 창들을 한 줄 가로 배치로 48 이하. Role·모델 행 48 이하, 강도 값 한 줄. 캐시·규칙 표 행 48 이하(셀 값은 가로로 잇고 말줄임). MCP 프리셋 버튼 묶음은 한 줄 가로 스크롤. 테마 편집의 색 항목 머리와 색 설명은 한 줄.

목표(375×812, 측정과 같은 데이터, 토스트 없음): 목록 화면 본문 시작 ≤ 56. Task 상세 로그 영역 시작 ≤ 56+52+28+44+48 = 228. 대화(사용량·Goal 링크 있음) 머리 ≤ 52, 입력부 ≤ 110, 본문 ≥ 530. 키보드 상태(375×470, 편집 포커스, 내비 접힘)의 대화 본문 ≥ 240. 토스트 하나는 ≤ 52. 0.2-7의 검사에서 줄 밀림 0, 표 행 ≤ 48.

### 0.4 확인

- 동작 계약(펼쳐 읽기, 토스트 펼침·닫기, 뒤로·포커스, 접은 `⋯`의 같은 동작, 대화 메뉴 항목·포커스·사용량/Goal 링크 위치)은 Task별 완료 조건의 DOM 테스트가 gate에서 돈다. 배치·숨김 모양·수치는 테스트로 고정하지 않는다(DESIGN §3.3). 리뷰가 diff를 §0.2와 대조하고, 담당 CSS 파일의 줄바꿈 규칙 분류(§2 공통)를 확인한다.
- 착륙 뒤 운영자 확인: 운영 UI를 새 판본으로 재시작한 뒤 같은 도구로 26개 상태를 다시 재서 `.theora/evidence/phone-rows/after/`에 남기고 §0.3 목표와 비교한다. 토스트가 하나 떠 있을 때 한 번 더 재서 토스트 띠를 확인한다. 1440×900에서 대표 화면(보드·대화·Task 상세·설정 계정·테마 편집)을 착륙 전 캡처와 비교해 넓은 화면이 그대로인지 본다. 남은 줄 밀림은 같은 기준으로 후속 Goal에 넣는다.

## 1. 부족한 것

1. **휴대폰 기준이 없다(공통 원인).** UI 표준은 헤더 한 줄(§4 헤더, §10 `헤더 두 줄`)과 표 비교 셀 한 줄(§5.1)만 정하고, 휴대폰의 세로 예산, 그 밖의 한 줄 요소, 넘칠 때 처리 순서, 말줄임 뒤 터치로 읽는 길, 줄바꿈을 쓰는 곳을 정하지 않는다. 원칙 1은 넘친 헤더만 `⋯`에 접는다. 그래서 각 컴포넌트가 좁아지면 `flex-wrap: wrap`·`white-space: normal`·블록 쌓기를 기본값으로 써서 줄이 밀린다(0.1 표의 모든 줄). 로그 run 머리줄은 진행 상태를 자르지 않으려는 의도적인 줄바꿈이라 이 원인에 들지 않는다.
2. **줄바꿈 규칙이 여러 CSS 파일에 흩어져 있다.** `flex-wrap: wrap`·`white-space: normal`이 콘솔 CSS 22개 파일 중 대부분에 있고(`02-base.css`의 `.row`, `00-tokens.css`의 `.task-execution`, `32-bulk.css`, `46-controls.css`, `48-toolbar.css`, `28-settings-sections.css`의 `.mcp-presets`·`.assistant-profile`, `38-design.css` 등), 화면 하나를 고쳐도 공통 규칙이 다른 화면에서 다시 줄을 민다. 파일마다 소유 Task가 있어야 빠짐이 없다(§2 공통의 소유 표).
3. **바뀌는 기존 문장(예시).** 이 기준은 UI 표준·원칙·DESIGN §18·§20·TESTS.md의 여러 문장과 맞지 않게 된다. 설계 리뷰에서 키워드 검색으로 찾은 것이 아래이며, 세 차례 리뷰마다 다른 표현의 문장이 더 나왔으므로 **이 목록은 전부가 아니다**. 전부를 찾는 일은 각 Task가 한다(§2 공통의 문장 찾기). 괄호는 그 문장을 고치는 Task다.
   - UI 표준: §3.7 휴대폰 배치 줄의 세로 예산, §4 좁은 화면, §9·§10, 원칙 1·14의 일반 규칙(`phone-shell`). §5.12 토스트(`phone-shell`). §4 상세 패널의 휴대폰 머리(`phone-detail`). §5.7 대화 입력부의 "프로젝트 버튼과 오른쪽 모델 도구의 줄바꿈 유지", "800px 미만에서 컨텍스트 막대가 마지막 줄 전체 폭", "좁은 화면에서 대화 누적 사용량도 독립 펼침"(휴대폰 689 미만만 바뀌고 689~1000은 지금 규칙, `phone-chat`). §5.2 역할 표 그룹 머리 설명·상속 안내의 `title` 전문, §5.10 공통 메뉴 항목 이름의 한 줄 말줄임(`phone-settings`).
   - UI/UX 원칙 7의 "모델·사용량처럼 읽을 때만 필요한 블록은 이름이 보이는 펼침으로 두고, 접힌 줄에는 무엇을 펼치는지와 요약만 둡니다"와 원칙 14의 "할 것: 대화의 누적 사용량과 턴별 모델·토큰은 … 접힌 채로도 현재 모델과 요약을 알아볼 수 있습니다"(휴대폰 대화의 사용량 요약은 머리 메뉴, `phone-chat`).
   - DESIGN §18.4: touch 토스트 문장(`phone-shell`). "공간이 부족하면 전체 폭으로 열고 뒤로 가기를 둔다. … 확대·축소·닫기를 제공한다"와 우선순위 패널의 "확대·닫기·좁은 화면 뒤로" 공유 문장(`phone-detail`).
   - DESIGN §18.9·§18.10: 계정 표와 사용현황의 사용량 막대 라벨 툴팁 전문(`phone-shell`), 역할 설명 `title` 전문(`phone-settings`), "등록된 초안의 Goal 링크는 대화 머리에서 열고"와 대화 프로필의 이름·사진 표시(`phone-chat`).
   - DESIGN §20.9: "좁은 화면에서는 설정 줄을 줄바꿈하며, 800px 미만에서는 컨텍스트 막대가 마지막 줄 전체 폭을 쓴다", 보조 블록 펼침 문단의 사용량, 뒤쪽 사용량·컨텍스트 문단의 "대화 머리의 누적 사용량은 유지"와 800px 문장, "대화 머리에는 저장 제목·누적 사용량과 등록 초안의 Goal 링크가 있다", "등록된 초안의 Goal 링크는 대화 머리에 보이며", "공유 프로필 이름(빈칸이면 `비서`)과 사진을 대화 머리·답 머리에 쓴다"(휴대폰 대화 머리는 사진과 접근 이름, 답 머리는 그대로)(모두 `phone-chat`).
   - TESTS.md: `ConsoleChat`의 "모델·추론 도구·대화 누적 사용량·턴별 모델·토큰 상세는 좁은 화면에서 각자의 펼침에 접혀"(`phone-chat`), 동작 단언을 더하는 계약의 문장(그 단언을 더하는 Task).
   - 이미 터치 길이 있어 바꾸지 않는 말줄임: §5.10 선택 트리거(펼친 목록), DESIGN §18.5 보드 Task 제목(행 누름의 상세), §5.2 대화 목록 그룹 머리의 프로젝트 이름(프로젝트 화면의 그 프로젝트 상세 제목. 그 머리의 누름은 그룹 접기라 그 자리 펼침을 두지 않는다), §5.7 모델 버튼(모델 메뉴, 이 Goal에서 그 항목 이름이 휴대폰에서 줄바꿈).
   - 바꾸지 않는 것: UI 표준 §5.14와 DESIGN §18.6의 run 머리줄 줄바꿈.
4. **토스트.** UI 표준 §5.12와 `06-header.css`의 touch 토스트가 흐름 안의 제목·설명·닫기 상자(68)에 위아래 바깥 여백을 더해 한 줄 글도 84를 쓴다. `18-toast.js`의 `toast()`는 긴 오류도 제목(`message`)에만 넣을 수 있어 제목 말줄임만으로는 읽는 길이 없다.
5. **상세 머리.** `index.html`의 `#detail`·`#page-detail` `.detail-toolbar`는 `뒤로`(작은 라벨)·동작·확대·닫기를 한 줄에 두고 제목(`#detail-heading`의 `#detail-facts`, 프로젝트 상세 본문)은 다음 줄부터 쌓는다. 전체 폭에서 `뒤로`와 `닫기`는 같은 동작이고 `확대`는 할 일이 없다.
6. **대화.** 머리 템플릿(`thread()`의 heading)이 이름 h2·제목·메뉴·사용량 펼침·Goal 링크를 한 wrap 상자에 넣고 `.design-heading small{width:100%}`가 사용량을 늘 다음 줄로 보낸다. `@media (width < 800px)`의 `.context-bar{flex-basis:100%}`가 컨텍스트 막대를 별도 줄로 보낸다. 대화 목록의 `#design-list-back`이 혼자 한 줄이다.
7. **설정.** 설정 메뉴 트리거(`settings-nav-toggle`)가 탭 이름을 보이는데 탭 본문이 같은 이름의 제목으로 시작한다. 테마 편집의 색 항목 머리는 `theme.js`의 `settingsTheme()`가 만든다.

## 2. Task

공통(모든 Task):

- 휴대폰 배치에만 적용하고 넓은 화면의 배치를 바꾸지 않는다. 새 문구·dependency·API를 더하지 않는다(접근 이름은 기존 문구 `뒤로`·`닫기`·`더 보기` 등을 쓴다). 새 문구가 꼭 필요하면 `core/lang`의 언어 파일 계약을 따른다.
- **소유 표의 자기 CSS 파일에 있는 모든 줄바꿈 규칙(`flex-wrap: wrap`, `white-space: normal`, `flex-basis: 100%` 등 줄을 미는 규칙)을 하나씩 §0.2 기준으로 분류한다**: 읽는 글이면 두고, 틀 요소면 휴대폰에서 한 줄로 바꾼다. 0.1 표는 측정에서 드러난 자리이고 전부가 아니다. 응답에는 분류한 규칙 목록(선택자 · 읽는 글/틀 · 처리)을 적는다.
- 말줄임을 새로 쓰는 자리마다 §0.2-4의 읽는 길을 둔다. 자기 소유 컴포넌트의 기존 말줄임 중 `title`·접근 이름만으로 전문을 보이는 자리도 휴대폰에서 읽는 길을 갖게 한다.
- **문장 찾기.** 동작·모양을 바꾸는 컴포넌트마다 그 컴포넌트를 서술하는 문장을 `docs/core`(UI 표준·원칙·DESIGN 전 장·TESTS.md) 전체에서 이름·클래스·표현을 바꿔 가며 검색해, 바뀐 동작과 맞지 않는 문장을 모두 이 Task에서 고친다. §1-3은 예시다. 응답에 찾은 문장 목록(파일 · 절 · 처리)을 적는다. 문서는 그 동작을 구현하는 Task가 고치며 다른 Task의 동작을 미리 쓰지 않는다.
- 배치·숨김 모양·수치는 테스트로 고정하지 않으며 CSS·소스 문자열 단언을 쓰지 않는다(DESIGN §3.3). 동작을 바꾼 자리만 DOM 테스트로 확인한다. 전체 검사는 gate가 한다.

CSS 파일 소유 표(`cmd/theora/console/console.css.d/`, 22개 전부):

| Task | 파일 |
|---|---|
| `phone-shell` | `00-tokens.css`, `02-base.css`, `04-sidebar.css`, `06-header.css`, `12-tables.css`, `16-log.css`, `32-bulk.css`, `36-graph.css`, `44-dense.css`, `46-controls.css`, `48-toolbar.css`, `52-touch.css`, `54-dialogs.css` |
| `phone-detail` | `14-detail.css`, `24-projects.css` |
| `phone-chat` | `38-design.css` |
| `phone-settings` | `18-settings-menus.css`, `22-providers.css`, `26-roles.css`, `28-settings-sections.css`, `30-models.css`, `58-theme-edit.css` |

### 1. `phone-shell` — 휴대폰 한 줄 기준을 표준에 적고 공통 틀·토스트·표·그래프에 적용한다 (~200)

읽을 것: 본 설계 §0~2, UI 표준 §3.7·§4·§5.1·§5.12·§5.14·§5.16·§9·§10, UI/UX 원칙 1·13·14, DESIGN §3.3(UI 모양 테스트 금지), §18.4(셸 높이·토스트 흐름·헤더 접기).

바꿀 것:

- `docs/core/ui-design-standard.md`·`docs/core/uiux-principles.md`: §0.2의 1~7을 휴대폰 공통 규칙과 이유(본문 높이)로 쓰고, 이 Task가 바꾸는 컴포넌트(토스트·공통 틀·표 머리·그래프·사용량 막대)의 문장을 고친다. 다른 Task 컴포넌트의 문장은 그 Task가 고친다. 날짜·측정 기록은 쓰지 않는다.
- `docs/core/design/18-console.md`: 토스트(§18.4)와 사용량 막대 라벨(§18.9·§18.10) 문장.
- 사용량 막대 라벨(`04-sidebar.css`, `views.js.d/22-quota.js`): 휴대폰에서 펼쳐 읽기. 계정 표와 사용현황 패널이 같은 그리기를 쓴다.
- 그래프 이름표(`views.js.d/18-graph.js`의 `graphGoal()`, 누름 처리가 그래프 선택 해제와 겹치면 `console.js.d/68-events.js`): 펼쳐 읽기.
- 공통 **펼쳐 읽기**: `views.js.d/14-base.js`에 한 곳으로 둔다(말줄임한 제목 노드를 받아 누름·Enter·Space로 펼침/접힘, `aria-expanded`). 이 Task에서 토스트가 첫 사용처이고 `phone-detail`이 상세 제목에 쓴다.
- 토스트(`console.js.d/18-toast.js`, `06-header.css`, `54-dialogs.css`): 휴대폰 한 줄, 본문 누름으로 펼쳐 읽기, 펼침 중 자동 닫힘 멈춤.
- 소유 표의 나머지 파일: 공통 `.row`·실행 버튼 묶음·일괄 동작·컨트롤·도구 줄·도구 메뉴 상태 요약·표 머리 칸·그래프 이름표(필요하면 `views.js.d/18-graph.js`)를 공통 규칙에 맞춘다. 로그는 행·펼친 행 규칙만 분류하고 run 머리줄은 바꾸지 않는다.

변경 허용 경로:

- `docs/core/ui-design-standard.md`
- `docs/core/uiux-principles.md`
- `docs/core/design/18-console.md`
- `cmd/theora/console/console.css.d/00-tokens.css`
- `cmd/theora/console/console.css.d/02-base.css`
- `cmd/theora/console/console.css.d/04-sidebar.css`
- `cmd/theora/console/console.css.d/06-header.css`
- `cmd/theora/console/console.css.d/12-tables.css`
- `cmd/theora/console/console.css.d/16-log.css`
- `cmd/theora/console/console.css.d/32-bulk.css`
- `cmd/theora/console/console.css.d/36-graph.css`
- `cmd/theora/console/console.css.d/44-dense.css`
- `cmd/theora/console/console.css.d/46-controls.css`
- `cmd/theora/console/console.css.d/48-toolbar.css`
- `cmd/theora/console/console.css.d/52-touch.css`
- `cmd/theora/console/console.css.d/54-dialogs.css`
- `cmd/theora/console/console.js.d/18-toast.js`
- `cmd/theora/console/views.js.d/14-base.js`
- `cmd/theora/console/views.js.d/18-graph.js`
- `cmd/theora/console/views.js.d/22-quota.js`
- `cmd/theora/console/console.js.d/68-events.js`
- `cmd/theora/console_toast_test.mjs`
- `cmd/theora/console_graph_interaction_test.mjs`
- `cmd/theora/console_account_quota_test.mjs`
- `docs/core/TESTS.md`

touches: `docs/core/ui-design-standard.md`, `docs/core/uiux-principles.md`, `docs/core/design/18-console.md`, `cmd/theora/console/console.css.d/06-header.css`, `cmd/theora/console/console.css.d/02-base.css`, `cmd/theora/console/console.css.d/12-tables.css`, `cmd/theora/console/console.js.d/18-toast.js`, `cmd/theora/console/views.js.d/14-base.js`, `cmd/theora/console/views.js.d/18-graph.js`, `cmd/theora/console/views.js.d/22-quota.js`, `cmd/theora/console/console.css.d/04-sidebar.css`, `docs/core/TESTS.md`. deps: 없음.

완료 조건(`console_toast_test.mjs`는 `TestConsoleEngine`의 `ConsoleToastJS`로 gate에서 돈다):

- 그래프 Goal 이름표를 누르면 펼쳐 읽기(`aria-expanded` 참)가 되고 다시 누르면 접히며, 이 누름은 그래프 선택을 풀지 않는다. 이름표 밖 빈 곳 누름의 선택 해제와 기존 그래프 계약은 그대로 통과한다.
- 휴대폰 폭(390)에서 설명이 있는 토스트와 설명 없는 토스트 각각: 본문을 누르면 `aria-expanded`가 참이 되고 설명이 읽을 수 있는 상태가 되며, 다시 누르면 접힌다. 펼친 동안 자동 닫힘 타이머가 멈추고 접으면 남은 시간으로 다시 간다. 닫기 버튼과 토스트 안 링크 누름은 펼침을 바꾸지 않고 지금 동작을 한다. 넓은 폭의 토스트는 지금 계약 그대로 통과한다.
- 휴대폰 폭에서 사용량 막대 라벨을 누르면 펼쳐 읽기가 되고 다시 누르면 접힌다(`console_account_quota_test.mjs`). 넓은 폭의 툴팁 계약은 그대로다.
- 동작 단언을 기존 계약에 더하면 그 계약의 TESTS.md 문장(토스트는 `ConsoleEngine`, 그래프는 `ConsoleGraph`, 사용량 막대는 그 테스트의 계약)을 같은 내용으로 고친다.

brief — 왜: 휴대폰에서 틀 요소가 넘치면 줄을 바꾸는 것이 기본값이라 본문 높이가 줄고, 토스트 하나가 84를 쓴다. 무엇을: 세로 예산·한 줄 요소·넘칠 때 순서·읽는 길·줄바꿈 쓰는 곳·확인 방법을 표준에 적고, 공통 CSS·토스트·표 머리·그래프에 적용한다. 어떻게: 표준·원칙·§18.4를 고치고, 공통 펼쳐 읽기를 한 곳에 두고, 소유 CSS의 줄바꿈 규칙을 분류한다.

### 2. `phone-detail` — Task·프로젝트 상세 머리를 한 줄로 만든다 (~120, deps `phone-shell`)

읽을 것: 본 설계 §0.2~0.3, UI 표준 §4 상세 패널, DESIGN §18.4(상세 열기·뒤로·닫기·포커스 돌려주기, 상세가 목록을 덮을 때).

바꿀 것: `index.html`(두 상세의 `.detail-toolbar`), `14-detail.css`, `24-projects.css`(프로젝트 상세 머리와 프로젝트·Goal 표), `48-toolbar.css`의 전체 폭 상세 블록(`@container (width < 900px)`의 `#detail`·`#page-detail`·`.panel-back` 규칙만. 이 파일의 나머지 줄바꿈 규칙은 `phone-shell` 몫이고 이 Task는 그 착륙 뒤에 돈다), `views.js.d/16-board.js`의 `detailFacts()`(제목·맥락·상태를 만드는 원래 렌더러: 머리 줄의 제목과 맥락 한 줄을 여기서 만든다), `console.js.d/50-detail.js`(`taskFacts()`가 그 결과를 머리에 넣고 펼쳐 읽기를 연결), `console.js.d/38-project-panel.js`, `views.js.d/24-projects.js`(프로젝트 상세 머리·Goal 표 상태 셀), `docs/core/design/18-console.md` §18.4와 `docs/core/ui-design-standard.md` §4 상세 패널의 상세 머리·뒤로·닫기·확대 문장(문장 찾기로 나머지도).

변경 허용 경로:

- `cmd/theora/console/index.html`
- `cmd/theora/console/console.css.d/14-detail.css`
- `cmd/theora/console/console.css.d/24-projects.css`
- `cmd/theora/console/console.css.d/48-toolbar.css`
- `cmd/theora/console/views.js.d/16-board.js`
- `cmd/theora/console/console.js.d/50-detail.js`
- `cmd/theora/console/console.js.d/38-project-panel.js`
- `cmd/theora/console/views.js.d/24-projects.js`
- `cmd/theora/console_panel_head_test.mjs`
- `cmd/theora/console_route_panels_test.mjs`
- `cmd/theora/console_route_navigation_test.mjs`
- `cmd/theora/console_language_detail_test.mjs`
- `cmd/theora/console_table_views_test.mjs`
- `docs/core/design/18-console.md`
- `docs/core/ui-design-standard.md`
- `docs/core/TESTS.md`

touches: `cmd/theora/console/index.html`, `cmd/theora/console/views.js.d/16-board.js`, `cmd/theora/console/console.css.d/14-detail.css`, `cmd/theora/console/console.css.d/24-projects.css`, `cmd/theora/console/console.js.d/50-detail.js`, `docs/core/design/18-console.md`, `docs/core/ui-design-standard.md`. deps: `phone-shell`.

완료 조건(기존 콘솔 DOM 테스트 실행 경로):

- 프로젝트 표 행 동작을 `⋯`로 접었다면 휴대폰 폭에서 그 메뉴의 `Goal · 개요`가 지금 버튼과 같은 상세를 열고, 넓은 폭에서는 지금 버튼 계약이 그대로 통과한다.
- 휴대폰 폭(390) 전체 폭 Task 상세와 프로젝트 상세에서 `뒤로`(접근 이름 `뒤로`)를 누르면 지금처럼 목록으로 돌아가 연 행(또는 그 대체)에 포커스가 간다. 상세 제목을 누르면 펼쳐 읽기(`aria-expanded` 참)가 되고 다시 누르면 접힌다. 넓은 폭(1440)의 뒤로·확대·닫기 계약은 그대로 통과한다.

brief — 왜: 휴대폰 Task 상세에서 `뒤로` 혼자 한 줄과 네 줄 머리가 로그를 277부터 시작하게 한다. 무엇을: 전체 폭 상세 머리 한 줄(뒤로·제목·동작), 맥락 한 줄, 같은 동작 버튼 숨김, 제목 펼쳐 읽기. 어떻게: 상세 툴바 마크업·CSS·머리 그리기를 고치고 DOM 테스트로 뒤로 포커스·펼침을 확인한다.

### 3. `phone-chat` — 대화 머리를 한 줄, 입력부를 두 줄로 만든다 (~120, deps `phone-shell`)

읽을 것: 본 설계 §0.2~0.3, DESIGN §18.4(아래 내비 접기, 터치 44), §20.9(좁은 화면 패널, 보조 블록 펼침, 입력부 높이 배분, 대화 머리와 머리 메뉴), UI/UX 원칙 14.

바꿀 것: `design.js.d/00-templates.js`(머리 템플릿: 전체 제목·사용량 요약·Goal 링크를 하나의 그리기로 모아 휴대폰이면 머리 메뉴 맨 위에 둔다. 넓은 화면 출력은 그대로. 목록 `뒤로`를 목록 첫 줄 안 아이콘 버튼으로), `design.js.d/16-contents.js`·`design.js.d/12-panels.js`(메뉴 첫 포커스가 읽기 블록이 아닌 첫 항목, 폭 전환 다시 그리기), `console.css.d/38-design.css`(머리 한 줄, 메뉴 읽기 블록, 입력부 설정 줄 한 줄, 턴 메타·대기 표시·결정 카드 메타 한 줄, 목록 행 한 줄, 그 밖의 줄바꿈 규칙 분류), `docs/core/design/20-design-chat.md` §20.9, `docs/core/design/18-console.md` §18.9의 대화 Goal 링크·프로필 문장, `docs/core/ui-design-standard.md` §5.7, `docs/core/uiux-principles.md` 원칙 7·14의 대화 사용량 문장, `docs/core/TESTS.md`의 `ConsoleChat` 문장(§1-3의 `phone-chat` 몫, 문장 찾기로 나머지도). 휴대폰 대화 머리의 프로필 이름 글자는 사진의 alt·접근 이름으로 남고 답 머리의 이름·사진은 그대로다. 휴대폰 경계는 아래 내비와 같은 창 폭 689 미만이다(대화의 세 칸→한 칸 전환 경계 1000과 별개로 유지).

변경 허용 경로:

- `cmd/theora/console/design.js.d/00-templates.js`
- `cmd/theora/console/design.js.d/12-panels.js`
- `cmd/theora/console/design.js.d/16-contents.js`
- `cmd/theora/console/console.css.d/38-design.css`
- `cmd/theora/console_chat_test.mjs`
- `docs/core/design/20-design-chat.md`
- `docs/core/design/18-console.md`
- `docs/core/ui-design-standard.md`
- `docs/core/uiux-principles.md`
- `docs/core/TESTS.md`

touches: `cmd/theora/console/design.js.d/00-templates.js`, `cmd/theora/console/design.js.d/16-contents.js`, `cmd/theora/console/console.css.d/38-design.css`, `docs/core/design/20-design-chat.md`, `docs/core/design/18-console.md`, `docs/core/ui-design-standard.md`, `docs/core/uiux-principles.md`, `docs/core/TESTS.md`. deps: `phone-shell`.

완료 조건(`cmd/theora/console_chat_test.mjs`, `TestConsoleChat`의 기존 실행 경로):

- 휴대폰 폭(390) 대화 fixture(누적 사용량, Goal이 등록된 초안 하나)에서 머리에는 사용량 요약·Goal 링크가 없고, 머리 메뉴 첫 블록에 전체 제목·사용량 요약 글과 Goal 링크가 있으며 그 뒤에 설정·압축·초기화·삭제가 같은 순서로 있다. 메뉴를 열면 포커스가 Goal 링크로 가고 화살표 이동이 링크와 네 항목을 돌며 읽기 블록에 머물지 않는다. Goal 링크 활성화는 지금과 같은 Goal 화면 이동이다.
- 같은 fixture에서 휴대폰 폭 펼침 목록은 `model`과 턴별 `turn:<id>`이고 `usage:<chat>`이 없다. 기존 "narrow folds hide and keep the model, usage and turn detail without posting" 계약은 이 결과에 맞춰 고친다.
- 넓은 폭(1024)에서 머리의 사용량·Goal 링크와 메뉴 내용은 지금과 같고, 폭 전환 다시 그리기 뒤 사용량·Goal 링크는 한 곳에만 있다.
- 기존 "narrow screen shows the list and the draft one at a time" 계약은 목록 `뒤로`의 위치가 바뀌어도 같은 포커스·패널 전환으로 통과한다.

brief — 왜: 휴대폰 대화에서 머리 네 줄(192)과 입력부 세 줄(151)이 키보드 상태의 본문을 72(약 3줄)로 줄인다. 무엇을: 머리 한 줄(전체 제목·사용량·Goal 링크는 머리 메뉴로), 입력부 두 줄, 메타·목록 행 한 줄. 어떻게: 머리 템플릿·메뉴·CSS를 고치고 DOM 테스트로 메뉴 배치·포커스를 검증한다.

### 4. `phone-settings` — 설정 화면의 반복 제목과 줄 밀림을 없앤다 (~200, deps `phone-shell`)

읽을 것: 본 설계 §0.2~0.3, UI 표준 §4 설정 메뉴·섹션·표, DESIGN §18의 설정 화면 절(§18.9·§18.11). 이 Task가 고치는 문장: DESIGN §18.9 역할 설명의 `title` 전문, UI 표준 §5.2 역할 표 그룹 머리 설명과 §5.10 공통 메뉴 항목 이름(휴대폰에서 줄바꿈), 문장 찾기로 나온 나머지.

바꿀 것: `views.js.d/44-settings.js`(탭 본문의 첫 제목이 현재 탭 이름과 같으면 휴대폰에서 보이지 않게 표시하는 한 곳. 각 탭 그리기 파일은 제목 때문에 고치지 않는다), 계정·Role·캐시·MCP·규칙 표와 그 행 그리기(`views.js.d/34-accounts.js`, `views.js.d/32-roles.js`, `views.js.d/30-models.js`, `views.js.d/42-cache.js`, `views.js.d/40-assistant.js`; 행 동작이 넘치면 기존 행 메뉴 방식의 `⋯`), 테마 편집의 색 항목 머리(`theme.js`의 `settingsTheme()`), 역할 표 그룹 머리 설명·상속 안내의 펼쳐 읽기(`views.js.d/32-roles.js`), 열린 메뉴·선택 목록 항목 이름의 휴대폰 줄바꿈(`18-settings-menus.css`의 `.menu-label`), 소유 표의 CSS 여섯 파일.

변경 허용 경로:

- `cmd/theora/console/views.js.d/44-settings.js`
- `cmd/theora/console/views.js.d/34-accounts.js`
- `cmd/theora/console/views.js.d/32-roles.js`
- `cmd/theora/console/views.js.d/30-models.js`
- `cmd/theora/console/views.js.d/42-cache.js`
- `cmd/theora/console/views.js.d/40-assistant.js`
- `cmd/theora/console/theme.js`
- `cmd/theora/console/console.css.d/18-settings-menus.css`
- `cmd/theora/console/console.css.d/22-providers.css`
- `cmd/theora/console/console.css.d/26-roles.css`
- `cmd/theora/console/console.css.d/28-settings-sections.css`
- `cmd/theora/console/console.css.d/30-models.css`
- `cmd/theora/console/console.css.d/58-theme-edit.css`
- `cmd/theora/console_route_settings_test.mjs`
- `cmd/theora/console_account_settings_test.mjs`
- `cmd/theora/console_account_tables_test.mjs`
- `cmd/theora/console_account_roles_test.mjs`
- `cmd/theora/console_assistant_settings_test.mjs`
- `cmd/theora/console_mcp_test.mjs`
- `cmd/theora/console_theme_test.mjs`
- `docs/core/design/18-console.md`
- `docs/core/ui-design-standard.md`
- `docs/core/TESTS.md`

touches: `cmd/theora/console/views.js.d/44-settings.js`, `cmd/theora/console/views.js.d/32-roles.js`, `cmd/theora/console/theme.js`, `cmd/theora/console/console.css.d/22-providers.css`, `cmd/theora/console/console.css.d/26-roles.css`, `cmd/theora/console/console.css.d/28-settings-sections.css`, `cmd/theora/console/console.css.d/30-models.css`, `cmd/theora/console/console.css.d/58-theme-edit.css`, `cmd/theora/console/console.css.d/18-settings-menus.css`, `docs/core/design/18-console.md`, `docs/core/ui-design-standard.md`. deps: `phone-shell`.

완료 조건(기존 설정 DOM 테스트 실행 경로):

- 계정·규칙 표의 행 동작을 `⋯`로 접었다면 휴대폰 폭(390)에서 그 메뉴 항목이 지금 버튼과 같은 요청·상태를 만들고, 넓은 폭에서는 지금 버튼 계약이 그대로 통과한다. 테마 색 항목 머리의 버튼(쓰인 곳·자동 섞기 등)을 옮겼다면 같은 방식으로 같은 동작을 확인한다. 휴대폰 폭에서 역할 그룹 머리 설명을 누르면 펼쳐 읽기가 되고 다시 누르면 접히며, 그 누름은 그룹 접기를 바꾸지 않는다(`console_account_roles_test.mjs`). 동작 단언을 더한 계약은 TESTS.md 문장을 같은 내용으로 고친다.
- 그 밖의 설정 저장·탭 전환·포커스·순서 이동 계약은 그대로 통과한다. 반복 제목 숨김과 CSS만 바꾼 자리는 테스트를 더하지 않는다(DESIGN §3.3).

brief — 왜: 휴대폰 설정 화면에서 같은 제목이 반복되고 표 행이 81~135, 프리셋 묶음과 테마 색 항목 머리가 두 줄로 높아진다. 무엇을: 반복 제목 숨김, 표 행 48 이하, 묶음·색 항목 머리 한 줄, 넘치는 행 동작 `⋯`. 어떻게: 설정 그리기·테마 편집·CSS를 고치고 옮긴 동작은 DOM 테스트로 확인한다.
