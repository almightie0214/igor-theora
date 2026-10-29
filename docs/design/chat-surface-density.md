# 대화와 계정 입력 화면을 다듬는다 (chat-surface-density)

모델 선택·대화 작성·말풍선·결정/승인 카드와 계정 추가 화면을 합의한 시안의 폭·밀도·조작 흐름으로 맞춘다.

## 0. 결과와 확인

### 원래 요청과 합의
- 모델 패널의 과한 폭과 모델/추론/번개의 왼쪽 치우침을 줄인다. PC 설정 280px, 오른쪽 목록 288px, 사이 12px를 기준으로 한다. 모델/추론 두 줄의 중심은 패널 가운데, 번개는 그 왼쪽이다. 두 표면의 공통 하단과 목록을 열어도 설정이 움직이지 않는 동작을 유지한다.
- 오른쪽 목록의 공급자 머리는 옅은 중립색 배경으로 구분한다. 최종 선택은 공급자 머리 32px / 모델 행 28px다. PC 기본 글자 크기의 기준이며 글자 확대 때 자르지 않는다.
- PC 입력은 빈 상태 한 줄, 글이 있으면 전폭 본문 아래 조작 전용 줄이다. 입력값에 빈 줄을 추가하지 않는다. 조작 줄 왼쪽에는 새 대화 프로젝트·첨부·수정 닫기, 오른쪽에는 모델·전송/중지를 둔다.
- 내 글과 답은 내용만큼, 최대 85%다. 휴대폰도 85%다. 답의 별도 오른쪽 24/8px 여백은 없앤다. 본문–메타 간격 0px, 아래 padding 4px로 복사·시각·전달 상태를 위로 붙이되 누름 영역은 유지한다. 이중 체크는 읽음이 아닌 기존 반영됨 의미다.
- 미답·답한·닫힌 결정 카드와 승인 카드는 입력창과 같은 폭·중심선을 쓴다. 560px 제한이나 아바타 오른쪽 열 중심을 쓰지 않는다. PC 최대 880px, 좁은 화면은 가용 작성 폭이다.
- 계정 추가는 공급자마다 점·이름·지원하는 구독/API 버튼 한 줄이다. 구독은 기존 로그인, API는 키 단계다. 키 단계는 공급자 이름+API 키 제목·뒤로·입력 위 이름표·콘솔 눈 버튼·Enter 저장·입력 아래 오류를 제공한다. Edge의 중복 보기 버튼은 숨긴다. 모달은 최대 440px 가운데다.
- 반영 중 스크롤바와 말풍선 높이 튐은 숨기지 않고 원인 위치에서 수정하며 같은 회전 구조도 점검한다.

### 확인과 근거
1. 리뷰 전 필수: 구현자가 격리된 attempt에서 기존 gate와 소유 DOM 계약을 충족한다. 모델 검색/선택/포커스/단일 저장, 작성값·선택 범위·IME·요청 원문 보존, 카드 답/닫기/승인과 메타 독립 동작, 계정 단계·보기·Enter·오류·중복 제출·늦은 결과를 검사한다. 후보 gate의 revision별 명령·원문을 독립 검토자에게 전달한다. 전체 검사는 gate가 한다. 추가 Task checks는 없다.
2. 착륙 뒤 운영 관찰: 운영 세션이 Goal done 뒤 새 UI 판본을 별도 테스트 환경에서 열어 [REVIEW-PROTOCOL §8](../../docs/core/REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자)의 1440×900·1024×768·390×844 × 라이트/다크 캡처를 남긴다. 패널 폭·중앙·공급자 띠, 빈/한 줄/긴 입력, 짧은/긴/사진만/혼합 첨부 말풍선, 메타 여백, 본문 스크롤바 유무와 초안 열림/닫힘에서 카드와 입력창 양 끝, 모달 두 단계를 확인한다. 회전 상태를 몇 초 관찰하고 회전 각도별 overflow와 말풍선 높이를 요소 측정/연속 캡처로 확인한다. 이 관찰은 등록 전이나 Task 리뷰 전 필수가 아니다.
3. 실제 터치·IME·보조기기 사용감은 착륙 뒤 운영자가 실제 환경에서 확인한 것만 기록한다. 합성 composition 이벤트를 실제 IME 관찰로 쓰지 않는다. 375×812·375×470과 200% 확대에서도 영향 범위의 잘림을 확인한다. 실행하지 못한 항목은 미확인으로 남긴다.
4. 근거는 UI revision·브라우저·실제 글꼴·화면 크기·테마·시나리오·결과·캡처를 `.theora/evidence/chat-surface-density/`에 남겨 사용자에게 보낸다. 운영 DB/설정·실제 계정/키를 테스트에 쓰지 않는다.

모양은 [UI 디자인 표준](../../docs/core/ui-design-standard.md), 동작은 [UI/UX 원칙](../../docs/core/uiux-principles.md)을 따른다. 폭·px·배치·CSS 문자열·클래스 모양·scrollWidth 수치를 자동 회귀 검사로 고정하지 않는다. DOM 검사는 이벤트·상태·요청·포커스를, 외형은 diff 검토와 운영 관찰을 맡는다. 설계 중 테스트나 브라우저 재현은 실행하지 않았다. 주된 변경은 사용자 화면 사양 변경이고 높이 튐 원인은 미확정이므로 `defect_of`는 두지 않는다.

## 1. 현재 부족한 것

1. 설정/목록 폭은 374/360으로 고정돼 있다. 공통 하단·예약 폭·스크롤 보존은 재사용할 소유 경계다(`cmd/theora/console/views.js.d/10-shell.js:18–30,46–47`). 헤더는 왼쪽 정렬과 앞 Fast 열을 쓴다(`cmd/theora/console/console.css.d/38-design.css:292–299`).
2. PC 목록 머리는 공용 24px 높이와 팝오버 배경 덮어쓰기로 띠가 없다. 모델 행 28px는 재사용한다(`cmd/theora/console/console.css.d/18-settings-menus.css:23–38`; `cmd/theora/console/console.css.d/38-design.css:311–317`).
3. textarea·모델·동작이 같은 가로 줄을 나눠 긴 입력 폭을 계속 차지한다(`cmd/theora/console/design.js.d/00-templates.js:52–55`; `cmd/theora/console/console.css.d/38-design.css:265–289`). 높이 갱신은 `resizeText`가 소유한다(`cmd/theora/console/design.js.d/24-models.js:1–4`).
4. 내 글은 width:85% 고정, 답은 오른쪽 margin, 답 열은 남은 폭 전체다. 내 글의 inline-size containment는 자연 폭 산정과 충돌할 수 있다(`cmd/theora/console/console.css.d/38-design.css:74–96`).
5. 말풍선 위아래 padding 8px와 메타 앞 4px가 있다. 기존 말단 margin 정리 경계는 재사용한다(`cmd/theora/console/console.css.d/38-design.css:76–80,90–93`).
6. 메타는 가로 자동 스크롤이며 자식이 줄어들지 않고 전달/중지 SVG가 회전한다(`cmd/theora/console/console.css.d/38-design.css:102–103,155–169`). 회전 transform 사각형이 overflow에 잡힌다는 것은 가설이며 브라우저 재현으로 확정하지 않았다. 필요한 긴 메타 스크롤과 장식 회전의 가짜 overflow를 구별해야 한다.
7. 승인·결정 카드는 답 열 안에 있고 입력의 880px 상한은 별도 규칙이라 아바타와 스크롤바를 고려한 공통 폭·중심 계약이 없다(`cmd/theora/console/design.js.d/00-templates.js:178–190`; `cmd/theora/console/console.css.d/38-design.css:95–96,117–136,267`). 표시 순서는 유지한다.
8. 계정 선택은 공급자 이름을 반복한 평면 버튼 목록이며 키 단계 제목·뒤로·눈·필드 오류가 없다(`cmd/theora/console/views.js.d/34-accounts.js:27–29`). 단계 전환은 공급자/workspace 표시만 바꾼다(`cmd/theora/console/console.js.d/62-dialogs.js:217–223`). 키 POST는 입력 DOM을 읽고 공용 경로는 현재 id의 dialog를 닫으며 오류를 fail로 보낸다(`cmd/theora/console/console.js.d/40-accounts.js:30–37`; `cmd/theora/console/console.js.d/66-actions.js:12–43`). 늦은 결과의 출발 인스턴스 경계도 필요하다.
9. 공용 dialog의 440px·가운데·본문 스크롤·확정 줄은 재사용한다(`cmd/theora/console/console.css.d/54-dialogs.css:1–9`). 눈 아이콘은 기존 아이콘 공장에 추가한다(`cmd/theora/console/views.js.d/04-icons.js:1–2`). snapshot 기반 추가 공급자도 지원해야 한다(`cmd/theora/console_account_models_test.mjs:85–93`).
10. 기존 계정 검사는 키 성공/거부·workspace·입력 보존을, 대화 검사는 모델/작성 DOM을 소유한다(`cmd/theora/console_account_quota_test.mjs:113–135`; `cmd/theora/browser_contract_test.go:125–128`; `cmd/theora/contracts_test.go:285–306`). 기존 gate가 build/vet/구조/affected Go/uicheck를 소유하므로 중복 checks를 두지 않는다(`theora.gate.json:1–10`).

280/288·32/28·85%·0/4는 측정한 최적값이 아니라 사용자가 맞춘 시안 값이며 880·440은 기존 상한이다. checkout은 main이며 기존 미추적 `benchmarks/frontier/`와 `core/store/zz_probe_test.go`는 읽거나 변경하지 않았다.

## 2. 모델 패널

PC는 기존 창 폭 689 이상·비터치 경계다. `placeSurface`의 기준 폭만 280/288로 바꾸고 간격12·공통 하단·안전 영역·동비율 축소·스크롤 보존을 유지한다. `.design-compose-row`는 작성 상자 전체의 기준으로 남겨 두 층 입력의 본문 위에 패널이 놓이게 한다. 일반 메뉴·비PC 단일 표면·터치 dock에는 새 폭/행 높이를 적용하지 않는다.

모델/추론은 가운데 축, Fast는 왼쪽이다. Fast 미지원 때도 이름 중심을 유지하며 헤더 grid로 맞추고 아이콘별 translate 보정을 쓰지 않는다. 실제 지원 단계·tier·저장 큐는 그대로다. 오른쪽 머리는 PC 32px·`--p-menu-head-bg`·보조 글자·600 굵기, 모델은28px다. opaque sticky 배경과 scroll-padding도 머리 높이에 맞춰 탐색 대상이 가리지 않게 한다. 선택 틴트·오른쪽 체크·검색/0개·활성 항목·읽기 위치·포커스를 보존한다.

담당 Task가 DESIGN §20.9의 배경 띠 없는 머리 문장을 현행 동작으로 고치고 UI 표준 §5.8–§5.10의 폭·정렬·높이를 직접 고친다. DESIGN §18.4의 공통 하단 계약은 유지한다.

## 3. PC 작성창

textarea의 raw value가 빈 문자열이면 한 줄, 아니면 본문+조작 줄이다. 공백/줄바꿈도 입력 중 배치지만 전송 가능 판정은 그대로다. focus 여부로 접지 않는다. 글 없이 첨부만 있으면 기존 첨부 미리보기와 빈 한 줄을 유지한다.

본문과 조작 줄을 CSS grid의 서로 다른 행으로 두어 버튼/프로젝트가 본문 폭을 예약하지 않게 한다. textarea·파일 입력·각 버튼·컨텍스트의 같은 DOM/id를 유지하고 입력마다 교체/복제하지 않는다. 프로젝트의 새 대화 수명과 첫 수용 직후 제거, 출처별 작성값 소유권은 유지한다.

입력/composition 종료·저장 작성값/거절 복원·대기 수정·전송 뒤 비움 등 기존 `resizeText` 경계가 현재 배치를 다시 적용한다. 글·선택·Blob·모델·저장키·request_id는 변하지 않고 전환이 POST/줄바꿈을 만들지 않는다. 잠금·전송/중지·고리·최대 높이·첨부/오류의 스크롤 배분과 비PC 구조는 유지한다.

담당 Task가 DESIGN §20.9·UI/UX 원칙14·UI 표준 §5.7을 현행 두 상태로 고친다.

## 4. 말풍선·카드·회전 넘침

내 글은 오른쪽, 답은 왼쪽으로 내용 기반 폭과 최대85%다. 내 글의 분모는 사용자 영역, 답은 아바타를 뺀 답 열이다. 고정 percentage width/임의 최소폭으로 짧은 글을 늘리지 않는다. 정상 흐름의 메타 누름 영역은 자연 폭에 포함될 수 있으며 최대폭을 넘는 긴 메타는 내부 스크롤로 읽는다. inline-size containment가 자연 폭을 막는 구조도 함께 고쳐 사진만/긴 파일명/로컬 canvas가 붕괴하지 않게 한다. 첨부 순서·사진 비율·두 열/좁으면 한 열·44px 터치와 표/코드/그림 스크롤은 보존한다.

답의 24/8px margin은 제거한다. 본문–메타0px·padding-bottom4px는 기존 말단 margin 경계에서만 적용하며 중간 문단/목록/표·턴 바깥 간격은 바꾸지 않는다. 복사·시각·전달 상태 순서/의미·24px PC/44px 터치 누름 영역을 유지하고 음수 margin이나 겹침으로 당기지 않는다. 답 후보도 복사만 유지하고 시각을 만들지 않는다.

카드와 입력 상자는 하나의 CSS 작성 프레임(PC 최대880·가운데, 좁으면 가용 폭)을 쓴다. 각자 다른 부모의100%로 대신하지 않고 본문 스크롤바 gutter를 입력 쪽에도 일관되게 예약하는 등 실제 양 끝을 맞춘다. 비PC는 작성부 전체 가용 폭이다. 턴 grid에서 아바타/답과 카드 전폭 자리를 구분하며 아바타만큼 음수 margin을 주지 않는다. 필요하면 기존 답 열 wrapper의 CSS box를 풀되 turn/choice/ask 식별자와 작업 기록→답/후보→승인→결정 순서를 유지한다. 승인 완료 결과를 새 카드로 만들지는 않는다. 미답 카드의 입력 연결·선택 범위·composition·첨부·승인 이벤트는 재그리기에도 이어진다.

회전은 먼저 transform의 overflow 기여·아이콘 외곽/line box·가로세로 overflow 결합 원인과 위치를 확인한다. 회전이 원인이면 정사각형 소유 슬롯 안에서 회전 영역을 제한해 메타 overflow를 늘리지 않게 한다. 메타 전체 overflow나 scrollbar를 숨기지 않는다. 같은 원인의 반영·로컬 전송·답한 카드·목록 상태·정리 중 중지를 함께 고친다. reduced-motion·접근 이름은 보존한다. 다른 원인이면 이 결과 범위 안에서 원인과 형제 경로를 기록해 수정한다.

담당 Task가 DESIGN §20.8·§20.9와 UI 표준 §5.18을 직접 고친다. 치수는 UI 표준에, DESIGN에는 동작과 이유만 둔다.

## 5. 계정 추가

snapshot.providers의 순서/name/login/key를 그대로 쓰고 공급자별 점·이름·구독/API 한 줄로 그린다. 지원하는 방식만 보이며 별도 OpenAI 공급자를 만들지 않는다. OpenAI 키도 현재 codex의 API 경로다. 추가 공급자·키 전용·구독 전용·표시 이름 변경도 하드코딩 없이 적용한다. 접근 이름은 공급자와 연결 방식을 포함한다.

구독은 기존 `/provider/connect`와 동기 팝업·차단 시 링크/코드·중복 로그인 방지를 유지한다. API 단계는 같은 dialog에 공급자 이름+API 키 제목·뒤로·위쪽 이름표/키 입력/눈/오류·Claude일 때만 workspace·취소/저장을 둔다. 440px·안전 영역 가운데·본문 스크롤·확정 줄은 기존 dialog다.

뒤로는 요청 없이 선택 단계와 해당 API 버튼 포커스로 돌아간다. 단계 이탈/공급자 변경/닫기 때 키·workspace·오류를 지워 공급자 사이에 섞지 않으며 다시 열면 password다. 같은 단계에서 실패하면 값은 남긴다. 눈은 `eye`/`eyeOff`와 icon-btn·aria-pressed·보기/숨기기 접근 이름/툴팁을 쓰고 값·선택·전송은 바꾸지 않는다. Edge reveal은 해당 키 입력에만 숨기며 다른 password 폼은 건드리지 않는다.

Enter와 저장은 한 제출 함수다. IME 조합·자동 반복·진행 중 재제출은 POST를 만들지 않고 form/keydown/click이 겹쳐 두 번 보내지 않는다. 기존 서버 검증/저장은 유지한다. 키/네트워크 오류는 키 바로 아래, 식별 가능한 workspace 오류는 그 입력 아래에 aria-invalid/aria-describedby로 보인다. 값/모달을 보존하고 토스트로 중복하지 않는다. 키를 로그·localStorage·오류 원문에 추가하지 않는다.

제출은 출발 dialog·공급자·값을 고정하고 기존 writeBusy로 한 번 실행한다. 진행 중 뒤로/공급자 변경/편집은 잠그되 Esc/취소로 닫은 뒤 늦은 결과가 새 dialog의 입력·오류·닫힘·포커스를 바꾸지 않게 한다. 성공은 서버 수용 뒤 출발 인스턴스만 닫고 설정을 갱신한다. 저장 성공 뒤 조회 실패를 키 실패로 보이거나 재제출하지 않는다. 공용 commitWrite는 계정 인스턴스와 키 오류 전달만 좁게 보완하고 다른 쓰기/구독 오류 정책은 유지한다.

문구 영역은 settings다. `core/lang/en/settings.json`, `core/lang/ja/settings.json`, `core/lang/zh-Hans/settings.json`, `core/lang/zh-Hant/settings.json`에 새/변경 키를 모두 반영한다. 기존 뒤로/취소/저장과 API 오류 번역은 재사용하며 ko는 수정하지 않는다. 담당 Task가 DESIGN §18.9·UI 표준 §5.7·§5.11을 직접 고친다.

## 6. 제외와 불변

공급자 등록표·인증 프로토콜·계정 순서·키 검증/저장·잔액/비용 정책·대화 저장/API·전달/읽음·전송 순서·역할/도구/표는 바꾸지 않는다. 다른 password 폼/계정 표·역할/비교 공용 메뉴·비PC 작성/dock 개편도 제외한다. 터치44와 글자 확대는 보존한다. 실제 계정/키 없이 fixture로 검사한다. 전역 scrollbar 숨김·전체 Markdown 간격 삭제·고정 말풍선 폭·입력값 빈 줄 추가·IME 중 textarea 교체는 해결이 아니다. `theora.budget.json`·운영 자료·다른 작업의 미추적 파일은 변경하지 않는다. gate·독립 검토·엔진 병합을 유지한다. 시안의 모델/후보 수/컨텍스트는 예시이며 하드코딩하지 않는다.

## 7. Task

width: tasks 4 chain 1 start 4 review-deps 0

네 Task는 현재 main의 계약을 수정하므로 deps가 없다. 겹치는 CSS/문서는 충돌 처리 대상이지 동작상 선행이 아니다. 각 Task는 약300 production 줄 이하이며 다음 Task를 미리 구현하지 않는다. 등록 때 엔진이 마지막 goal-review를 붙인다.

### 7.1 model-panels
**`model-panels` — 모델 패널을 좁히고 공급자 띠를 구분한다** (production 약100줄). 읽을 절: Goal 설계 §0–§2·§6, DESIGN §3·§18.4·§20.9, UI 표준 §5.8–§5.10, UI/UX 원칙11–13. 부족한 것:1·2 및10의 모델 경로. 완료 조건: §2의 PC280/288/간격12·헤더 중앙/Fast 왼쪽·공급자32/모델28·중립 배경/sticky 탐색 여백을 반영한다. `TestConsoleChat/ChatDOM`의 검색/0개/후보 갱신·한 번 저장·강도/Fast 중 열림/스크롤·Esc/바깥 닫기·새 DOM·모드 전환의 포커스/작성값 계약을 유지한다. 외형은 diff와 §0 착륙 뒤 관찰로 판단하고 CSS/px 단언은 추가하지 않는다. DESIGN §20.9와 UI 표준 §5.8–§5.10을 직접 고친다. 전체 검사는 gate가 한다. 리뷰 전 추가 checks:[]. 변경 허용 경로: `cmd/theora/console/views.js.d/10-shell.js`, `cmd/theora/console/console.css.d/38-design.css`, `cmd/theora/console_chat_test.mjs`, `docs/core/design/20-design-chat.md`, `docs/core/ui-design-standard.md`. touches: `cmd/theora/console/views.js.d/10-shell.js`, `cmd/theora/console/console.css.d/38-design.css`, `docs/core/design/20-design-chat.md`, `docs/core/ui-design-standard.md`. deps:없음.

요약 — 이유: 패널이 과도하게 넓고 공급자 구분이 약하다. 무엇: 폭·헤더 중심·머리 띠의 밀도를 맞춘다. 방법: 기존 placeSurface의 PC 분기와 대화 전용 CSS를 고쳐 공용 메뉴·비PC 동작을 보존한다.

### 7.2 compose-footer
**`compose-footer` — 입력 중 본문과 조작 줄을 나눈다** (production 약180줄). 읽을 절: Goal 설계 §0·§3·§6, DESIGN §3·§18.4·§20.9, UI 표준 §5.7·§3.7, UI/UX 원칙11–14. 부족한 것:3 및10의 작성 경로. 완료 조건: §3의 PC 빈 한 줄/비어 있지 않은 raw value의 전폭 본문+조작 줄을 같은 textarea로 전환한다. `.design-compose-row`는 작성 상자 전체의 기준이며 프로젝트·수정 닫기·컨텍스트·잠금·전송/중지·비PC를 유지한다. `TestConsoleChat/ChatDOM`을 보강해 입력/지움·작성값/거절 복원·대기 수정·전송 뒤 새 글·composition·폭 전환/갱신 동안 같은 입력/선택/원문/첨부가 남고 배치 전환이 요청/줄바꿈을 만들지 않음을 검사한다. 기하/class 모양 단언은 두지 않는다. DESIGN §20.9·UI 표준 §5.7·UI/UX 원칙14·관련 계약 목록을 직접 고친다. 전체 검사는 gate가 한다. 리뷰 전 추가 checks:[]. 변경 허용 경로: `cmd/theora/console/design.js.d/00-templates.js`, `cmd/theora/console/design.js.d/24-models.js`, `cmd/theora/console/console.css.d/38-design.css`, `cmd/theora/console_chat_test.mjs`, `docs/core/design/20-design-chat.md`, `docs/core/ui-design-standard.md`, `docs/core/uiux-principles.md`, `docs/core/TESTS.md`. touches: `cmd/theora/console/design.js.d/00-templates.js`, `cmd/theora/console/design.js.d/24-models.js`, `cmd/theora/console/console.css.d/38-design.css`, `docs/core/design/20-design-chat.md`, `docs/core/ui-design-standard.md`, `docs/core/uiux-principles.md`, `docs/core/TESTS.md`. deps:없음.

요약 — 이유: 긴 입력의 오른쪽을 모델/동작 칸이 계속 예약한다. 무엇: 입력 중 본문은 전폭, 버튼은 아래 조작 줄로 나눈다. 방법: 기존 template과 resizeText 경계의 CSS 상태 적용만 바꾸고 저장·전송·IME 소유권을 유지한다.

### 7.3 thread-fit
**`thread-fit` — 말풍선을 줄이고 카드를 작성 폭에 맞춘다** (production 약240줄). 읽을 절: Goal 설계 §0·§4·§6, DESIGN §3·§20.5·§20.8·§20.9, UI 표준 §3.7·§3.8·§5.18, UI/UX 원칙7·11·12·14. 부족한 것:4·5·6·7 및10의 본문 경로. 완료 조건: §4의 내용 기반 최대85%·답 margin 제거·메타0/바닥4·누름 대상·사진/canvas 자연 폭·카드/입력 공통 프레임/gutter/중심·모든 결정 상태/승인과 표시 순서를 반영한다. 회전 원인을 먼저 확인하고 같은 원인의 상태 슬롯·중지/목록까지 고치며 정상 메타 스크롤은 숨기지 않는다. `TestConsoleChat/ChatDOM`에서 결정 답/닫기/승인·복사/전달/시각 독립성·상태 의미·재그리기 카드 입력/선택/조합·답 후보/작업 기록·대기 동작을 검사한다. 기존 `TestConsolePhotoViewer`의 각 사진 경로도 유지한다. 폭/간격/scrollWidth/회전 높이는 자동 단언하지 않고 §0 관찰로 본다. DESIGN §20.8·§20.9·UI 표준 §5.18·관련 계약 목록을 직접 고친다. 전체 검사는 gate가 한다. 리뷰 전 추가 checks:[]. 변경 허용 경로: `cmd/theora/console/design.js.d/00-templates.js`, `cmd/theora/console/console.css.d/38-design.css`, `cmd/theora/console_chat_test.mjs`, `docs/core/design/20-design-chat.md`, `docs/core/ui-design-standard.md`, `docs/core/TESTS.md`. touches: `cmd/theora/console/design.js.d/00-templates.js`, `cmd/theora/console/console.css.d/38-design.css`, `docs/core/design/20-design-chat.md`, `docs/core/ui-design-standard.md`, `docs/core/TESTS.md`. deps:없음.

요약 — 이유: 고정 폭·메타 여백·아바타 열 종속 카드와 회전 overflow가 대화 밀도를 해친다. 무엇: 내용 기반 말풍선, 밀착 메타, 작성 폭 카드와 안정된 회전 상태를 만든다. 방법: 기존 말풍선/턴 레이아웃과 아이콘 소유 슬롯을 고치며 공용 Markdown·상태/첨부 계약은 유지한다.

### 7.4 account-steps
**`account-steps` — 계정 추가를 구독과 API 단계로 정리한다** (production 약280줄). 읽을 절: Goal 설계 §0·§5·§6, DESIGN §3·§18.4·§18.9·§13.1, UI 표준 §5.4·§5.7·§5.11, UI/UX 원칙8·10–14. 부족한 것:8·9 및10의 계정 경로. 완료 조건: §5의 동적 공급자 구독/API·공급자 제목/뒤로·상단 이름표·eye/eyeOff·Edge 중복 제한·Enter 단일 제출·IME/반복/중복 거부·필드 오류/입력 보존·workspace·출발 dialog/늦은 결과를 구현한다. 구독 로그인과 서버 키 계약은 유지한다. `TestConsoleSettings/settingsBrowser`의 `console_account_quota_test.mjs`, `console_account_models_test.mjs`에 두/한 방식·추가 공급자·뒤로 포커스/초안 지움·보기/선택 보존·버튼/Enter 같은 POST 한 번·거부/네트워크의 필드 오류/토스트 중복 없음/재시도·닫기/새 dialog 뒤 늦은 결과 불간섭·성공 뒤 조회 오류 분리를 검사한다. 기존 성공/거부를 새 단계로 갱신하고 runner 중복은 두지 않는다. 문구 영역 settings의 en·ja·zh-Hans·zh-Hant를 모두 반영한다. DESIGN §18.9·UI 표준 §5.7·§5.11·관련 계약 목록을 직접 고친다. 전체 검사는 gate가 한다. 리뷰 전 추가 checks:[]. 변경 허용 경로: `cmd/theora/console/views.js.d/34-accounts.js`, `cmd/theora/console/views.js.d/04-icons.js`, `cmd/theora/console/console.js.d/62-dialogs.js`, `cmd/theora/console/console.js.d/40-accounts.js`, `cmd/theora/console/console.js.d/66-actions.js`, `cmd/theora/console/console.css.d/54-dialogs.css`, `cmd/theora/console_account_quota_test.mjs`, `cmd/theora/console_account_models_test.mjs`, `core/lang/`, `docs/core/design/18-console.md`, `docs/core/ui-design-standard.md`, `docs/core/TESTS.md`. touches: `cmd/theora/console/views.js.d/34-accounts.js`, `cmd/theora/console/views.js.d/04-icons.js`, `cmd/theora/console/console.js.d/62-dialogs.js`, `cmd/theora/console/console.js.d/40-accounts.js`, `cmd/theora/console/console.js.d/66-actions.js`, `cmd/theora/console/console.css.d/54-dialogs.css`, `core/lang/en/settings.json`, `core/lang/ja/settings.json`, `core/lang/zh-Hans/settings.json`, `core/lang/zh-Hant/settings.json`, `docs/core/design/18-console.md`, `docs/core/ui-design-standard.md`, `docs/core/TESTS.md`. deps:없음.

요약 — 이유: 공급자와 연결 방식이 반복 버튼에 섞이고 키 입력의 단계/오류/보기 조작이 부족하다. 무엇: 공급자별 구독/API 선택과 안전한 키 입력 단계를 만든다. 방법: snapshot 후보·기존 dialog/writeBusy·provider API를 재사용하고 DOM 인스턴스에 결과를 귀속한다.
