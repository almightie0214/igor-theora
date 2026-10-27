# 대화 사진을 화면 안 뷰어로 연다 (chat-photo-viewer)

PC·PWA·모바일에서 대화와 입력란의 사진을 현재 화면 안에서 열어 넘기고 확대하며, 닫으면 작성값과 읽던 자리로 돌아간다.

## 0. 결과와 확인

### 요청과 결정
- 원래 요청: 보낸 사진과 입력란 첨부 사진을 가운데 팝업으로 열고 닫기·좌우 이동·전체화면·휠 확대/축소를 지원한다.
- 사용자 결정: 보낸 사진은 현재 대화 전체를 순서대로 넘긴다. 입력란에서는 아직 보내지 않은 첨부 사진끼리 넘긴다.
- 사용 목적: PWA에서 사진을 열면 대화를 벗어나 Alt+←로 돌아와야 하는 불편을 없앤다. 모바일 화면도 고려한다. 실제 PWA의 이탈은 사용자 관찰이며 설계자가 재현한 결과는 아니다.
- 합의한 보완: 화면 맞춤, 확대 후 드래그 이동, 화면 맞춤 복귀, 키보드 ←·→·Esc, 닫은 뒤 스크롤·작성 글·첨부 유지.
- 설계 제안: 모바일에는 핀치 확대/축소와 확대·축소 버튼을 함께 제공한다. 같은 첨부 구조인 대기 글 수정·결정 카드 작성란·로컬 전송 기록도 같은 뷰어로 연결한다.

### 완료 상태
1. 사진을 눌러도 주소·현재 대화·방문 이력은 바뀌지 않는다. 사진은 가운데 비율을 유지해 맞춰 열리고 닫기 버튼이 항상 보인다.
2. 보낸 사진은 현재 `(source, chat)`의 취소되지 않은 턴 순서와 턴 안 첨부 순서로 넘긴다. 답한 결정 카드 사진은 해당 답 턴에서 한 번 포함한다. 텍스트 첨부는 제외하고 기존 열기를 유지한다. 한 장이면 이동 버튼을 숨기고, 여러 장이면 양 끝 방향을 비활성으로 두며 순환하지 않는다.
3. 일반 작성·대기 글 수정·결정 카드의 현재 질문 답은 각각 자기 첨부 사진끼리, sending/uncertain/rejected 로컬 말풍선은 해당 요청 사진끼리 넘긴다. 보낸 사진·다른 질문·다른 요청과 섞지 않는다.
4. 휠·버튼·키보드·핀치 확대/축소와 확대 사진의 드래그/한 손가락 이동을 지원한다. 화면 맞춤과 사진 전환은 확대·이동을 초기화한다. 전체화면에서도 닫기·탐색·확대 조작을 유지한다.
5. 보기 동작은 작성 글·선택 범위·첨부·답·전송 기록을 변경하거나 저장·전송·제거하지 않는다. Esc는 생성 중지로 전파되지 않는다. 같은 대화 갱신은 열린 사진과 조작 상태를 초기화하지 않으며 실제 대화/출처 이동이나 화면 이탈은 뷰어를 정리한다.
6. 모바일 세로·가로 화면과 안전 영역 안에서 사진과 버튼을 사용할 수 있다. 닫은 뒤 읽던 메시지와 사진 열기 버튼으로 돌아가며 모바일 키보드를 강제로 올리지 않는다.

### 확인과 근거
- **검토 전 필수 / 구현자·후보 gate:** 기존 Node DOM fixture 경계에서 실제 대화 모듈을 실행하는 `TestConsolePhotoViewer`를 추가한다. 각 Task가 자기 약속의 성공·실패·중단·동시 갱신 항목을 추가하고 관련 `TestConsoleChat`도 실행한다. 모양·px·뷰포트 조합은 자동 단언하지 않는다. 후보 revision에 묶인 gate 원문을 검토자에게 전달한다.
- 모든 Task의 checks: `[["go","test","./cmd/theora","-run","^(TestConsoleChat|TestConsolePhotoViewer)$","-count=1"]]`.
- 설계 중 현재 checkout에서 위 argv를 실행했다. 원문은 `ok github.com/almightie0214/igor-theora/cmd/theora 13.469s`, exit 0이었다. 현재 존재하는 `TestConsoleChat`의 기준 실행이며 아직 없는 뷰어 계약의 통과를 뜻하지 않는다.
- **착륙 뒤 운영 관찰 / 운영 세션:** 새 UI 판본에서 [REVIEW-PROTOCOL §8](../../docs/core/REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자)에 따라 1440×900·1024×768·390×844 CSS px × 라이트·다크를 캡처한다. 가운데 정렬·닫기·긴 파일명·맞춤/확대·세로/가로 전환·키보드 자리 변화의 영향 범위를 확인한다. 실제 PC 설치형 PWA에서도 열기→넘기기→확대/이동→전체화면→닫기 뒤 주소·작성값·읽던 위치를 관찰한다. `.theora/evidence/chat-photo-viewer/`에 판본·환경·수행/미확인 항목·스크린샷을 남겨 사용자에게 전달한다. 자동 검사로 실제 PWA/터치 확인을 대신하지 않는다.
- **등록 전 정할 실기기 확인:** 실제 모바일 터치·핀치·설치형 PWA는 DOM fixture 밖이다. 제안은 사용자가 실제 쓰는 모바일 PWA에서 착륙 뒤 확인하고 기기/OS/브라우저·결과·가능한 스크린샷을 이 대화에 전달하며, 운영 세션이 같은 evidence에 정리하는 분담이다. 이 담당·환경·시점·전달 방법은 아직 사용자 확정 전이며 등록 전에 확인한다.

## 1. 현재와 부족한 것

1. **보낸 사진:** `cmd/theora/console/design.js.d/00-templates.js:30–31`은 사진과 텍스트 첨부를 같은 `target="_blank"` 링크로 만든다. 내부 뷰어와 전체 대화 사진 탐색이 없다. 출처 포함 URL 생성(`00-templates.js:28`)은 재사용한다. → `photo-gallery`.
2. **작성 사진:** `cmd/theora/console/design.js.d/26-files.js:1–5`는 미리보기/제거만 제공한다. `26-files.js:52–89`의 검증·축소된 bytes와 작은 canvas를 재사용하되 작은 미리보기를 확대하는 것으로 대체하지 않는다. → `draft-photos`.
3. **형제 경로:** `cmd/theora/console/design.js.d/28-choice.js:81–97`은 결정 카드의 첨부를 별도 칩으로 만들고, `30-send.js:62–75`는 로컬 전송 말풍선에 미리보기를 붙인다. 사진이 작성/전송 상태에 따라 열리지 않는 같은 원인을 함께 닫아야 한다. → `draft-photos`.
4. **갱신과 수명:** `cmd/theora/console/design.js.d/14-draw.js:31–60`은 같은 대화 갱신과 대화 이동을 구분한다. `12-panels.js:54–78`은 reading과 화면 이탈 정리를 소유한다. `30-send.js:5–14`는 모달이 열린 Esc를 중지에서 제외한다. 여기에 뷰어 수명을 연결해야 한다. → `photo-gallery`; 로컬 원본/전송 연동은 `draft-photos`.
5. **사진 표면과 조작:** 확인한 사진 경로에는 확대·이동·전체화면·핀치가 없다(`00-templates.js:30–31`, `26-files.js:80–89`). 일반 모달의 폭 440/560 제한(`docs/core/ui-design-standard.md:366–370`)은 사진 표면에 맞지 않는다. 넓은 사진 모달 예외와 모바일 조작이 필요하다. 기존 16px 여백과 44px 터치 기준을 재사용하며 새 성능/용량 제한은 만들지 않는다. → 기본 표면 `photo-gallery`, 확대/전체화면/제스처 `photo-controls`.
6. **검사:** `cmd/theora/contracts_test.go:284–294`와 `cmd/theora/console_browser_test.go:8–15`의 대화 DOM runner를 재사용한다. 화면 동작은 이벤트/상태로 검사해야 한다(`docs/core/design/14-checks.md:15–19,31–37`). → 각 Task가 같은 뷰어 계약에 자기 동작 항목을 추가한다.

## 2. 사진 집합과 소유권

- 새 `cmd/theora/console/design.js.d/27-photo-viewer.js`를 기존 `create` 안에 결합되는 조각으로 둔다. 대화 컨트롤러 인스턴스 안의 뷰어 하나가 모달·목록·선택·이미지 읽기 세대·디코딩 자원·확대/이동·이벤트를 소유한다. 새 전역 상태·저장 표·설정·서비스·외부 라이브러리는 없다.
- 내부 표시 경계는 이름·정체성·이미지 바이트 읽기 함수를 가진 항목 배열, 시작 항목, 포커스 복귀 대상을 받는다. 원격과 로컬 바이트의 차이는 호출 경로가 소유한다. 이는 요청된 두 출처를 위한 최소 경계이지 공개 확장 API가 아니다.
- 보낸 사진은 현재 DOM의 접힘 여부가 아닌 상세 데이터의 취소되지 않은 턴에서 모은다. 출처·대화·첨부 id로 식별해 다른 프로젝트의 같은 숫자 id와 섞지 않는다. 순서는 턴 순서 다음 첨부 순서다. 본문 Markdown의 임의 그림·프로필 사진·텍스트 첨부는 제외한다.
- 열 때 사진 목록을 고정한다. 같은 대화의 새 답/SSE는 목록에 사진을 끼워 넣거나 현재 위치를 바꾸지 않는다. 다시 열면 최신 목록을 쓴다. 삭제/취소 등으로 읽기가 실패하면 해당 항목 오류를 보이고 다른 사진/닫기는 유지한다.
- 작성란은 현재 `files`, 결정 카드는 현재 질문 답의 attachments, 로컬 말풍선은 해당 request의 files에서 PNG/JPEG만 선택한다. 객체 정체성으로 시작 사진을 찾아 텍스트 첨부와 인덱스를 혼동하지 않는다. 열 때 바이트 참조를 고정하고 원본 목록을 변경하지 않는다.
- 보기 button과 제거 button을 분리한다. 제거는 뷰어를 열지 않고 보기는 제거·전송·대기 글 펼침에 전파되지 않는다. 대기 글 터치 동작의 interactive descendant 제외도 원인 위치에서 함께 고친다.

## 3. 화면과 조작

### 기본 팝업
- `dialog.showModal()`로 열고 [UI 디자인 표준](../../docs/core/ui-design-standard.md)의 색·표면·모서리·그림자·포커스와 [UI/UX 원칙](../../docs/core/uiux-principles.md) 0·11–14의 맥락·접근성·모바일 동작을 따른다.
- UI 표준 §5.11에 사진 전용 넓은 모달 예외를 추가한다. 기본 팝업은 가시 화면에서 기존 16px 바깥 여백/안전 영역을 뺀 넓은 공간을 쓰고, 사진은 도구 줄을 제외한 무대 가운데 비율을 유지해 맞춘다. 작은 사진은 기본 맞춤에서 불필요하게 확대하지 않는다.
- 위 한 줄은 파일명·현재/전체 수·닫기다. 긴 파일명은 공간을 양보하되 터치·포커스로 전체 이름을 읽을 길을 둔다. 닫기는 메뉴에 숨기지 않는다. 이전/다음 button과 ←·→를 제공하고 한 장/양 끝 동작은 §0을 따른다.
- 읽는 중·실패·표시 완료를 구분한다. 새 사진 이름 아래 이전 사진을 남기지 않는다. 실패는 모달 안에서 짧게 알리고 다른 사진/닫기 경로를 유지하며 자동 재시도나 새 탭 이동은 하지 않는다.

### 확대·이동
- 무대 위 휠만 소비하고 커서 아래 사진 지점을 기준으로 확대한다. 모바일은 두 포인터의 거리/중심으로 핀치하고 확대 사진은 한 포인터로 이동한다. 포인터 수 전환은 기준점을 다시 잡고 pointercancel/lost capture는 조작을 끝낸다.
- 확대·축소·맞춤 button과 키보드 +/-를 제공한다. 유한 양수 배율과 표시 가능한 좌표를 유지하고 실제 표시 경계로 이동을 제한해 사진이 무대 밖으로 완전히 사라지지 않게 한다. 임의 확대 상한을 새 제품 제한으로 만들지 않는다.
- 새 열기와 사진 전환은 기본 맞춤이다. 크기/회전/전체화면 변화는 같은 사진을 유지한다. 맞춤 상태는 새 무대에 다시 맞추고 확대 상태는 보던 중심과 상대 배율을 잇되 이동 경계에 맞춘다.

### 전체화면·모바일
- 전체화면 button은 앱 가시 영역 전체 보기와 기본 팝업을 전환한다. 지원 환경에서는 사용자 동작 안에서 같은 뷰어에 Fullscreen API도 요청한다. 미지원/거부 환경에서도 내부 전체 보기는 유지하되 브라우저 전체화면이 아니라는 상태를 짧게 알린다. 이는 모바일에서도 전체 사진 보기를 제공하기 위한 경계이며 새 창이나 새 탭으로 대체하지 않는다.
- native fullscreenchange를 실제 상태의 근거로 삼는다. 브라우저가 Esc로 전체화면만 해제하면 뷰어는 남긴다. 일반 모달의 Esc는 뷰어만 닫는다. 닫기 button은 어느 모드든 닫고 자신이 시작한 native 전체화면도 정리한다. 늦은 요청 완료가 이미 닫힌 뷰어를 다시 남기지 않게 한다.
- 터치 대상은 44×44 이상이며 hover에 의존하지 않는다. 닫기/이전/다음은 항상 닿고 확대·축소·맞춤·전체화면은 한 줄 안에서 가로 스크롤할 수 있다. 사진은 남은 높이를 쓰며 가로 화면에서도 사라지지 않게 한다. touch-action 제한은 사진 무대에만 둔다.
- 셸의 가시/안전 영역을 재사용한다. 모달 열 때 작성값과 선택 범위를 보존한 채 포커스를 옮겨 키보드를 내린다. 닫기는 `preventScroll`로 사진 열기 버튼에 복귀한다. 재그리기로 사라졌으면 같은 정체성 버튼, 없으면 보이는 대화 머리의 안정된 버튼으로 돌아가며 textarea에 강제 포커스하지 않는다.

## 4. 데이터·수명·실패

- 원격 사진은 기존 출처 지정 `/api/design/attachment/<id>?project=<source>`를 읽는다. 새 API·저장 형식·보안/CSP 변경은 없다. 로컬은 기존 검증/축소가 끝난 bytes와 MIME을 쓰며 축소 전 원본을 새로 보관하지 않는다.
- 바이트 Blob을 기존 createImageBitmap 경계로 디코딩해 canvas에 그린다. 화면용 blob/data URL·외부 주소·inline HTML은 추가하지 않는다. 96px 미리보기가 아니라 첨부 바이트를 쓰고 캔버스는 실제 표시 크기와 기기 배율에 맞춘다.
- 사진 전환·닫기·화면 이탈 때 이전 읽기를 무효화한다. 읽기/디코딩 완료는 뷰어 세대와 사진 정체성을 확인한 뒤 적용하고 사용하지 않는 ImageBitmap을 닫는다. 늦은 성공/실패/전체화면 결과가 다른 사진·대화에 반영되지 않아야 한다. 전체 사진 선행 디코딩 캐시는 없다.
- 뷰어는 `.design-messages` 재그리기 밖에 둔다. `14-draw.js`의 대화 전환과 `12-panels.js`의 이탈 정리에 닫기를 연결하되 일반 모달 닫기로 대화 정리를 호출하지 않는다.
- 기존 reading 소유 경계를 재사용해 resize·포커스 변화가 읽던 위치를 바꾸지 않게 한다. 보기 때문에 작성값 저장을 호출하거나 localStorage/IndexedDB 상태를 추가하지 않는다.
- 새 문구 영역은 `chat`이다. 기존 base의 닫기 등 키는 재사용하고 새 키는 `core/lang/en/chat.json`, `core/lang/ja/chat.json`, `core/lang/zh-Hans/chat.json`, `core/lang/zh-Hant/chat.json`에 둔다. `ko` 표는 변경하지 않는다.
- 각 동작을 바꾸는 Task가 `docs/core/design/20-design-chat.md` §20.9를 제자리에서 현재 동작으로 고쳐 쓴다. 기본 사진 표면 예외는 UI 표준 §5.11도 함께 바꾼다. DESIGN에 Goal 파일로 연결하는 대신 현재 규칙 자체를 적는다. §20.2 업로드 한도와 §18.2 보안은 변경하지 않는다.

## 5. 범위 밖과 미확인

- 새 이미지 형식·영상·PDF/텍스트 뷰어, 본문 Markdown 그림/프로필 사진, 편집·회전·다운로드·원본 추가 저장·사진 검색·썸네일 띠는 하지 않는다.
- 업로드 개수/용량/축소·DB·PWA 설치/푸시 정책을 바꾸지 않는다. 별도 스와이프 사진 전환이나 모바일 뒤로가기를 위한 방문 이력은 추가하지 않는다.
- G-457 입력란/모델 선택 변경을 가져오거나 선행으로 가정하지 않는다. 첨부의 보기 연결만 바꾸고 같은 파일 충돌은 최신 통합 head에서 의미를 지켜 해결한다.
- 기준 테스트 외 뷰어 검사·실제 PWA/전체화면/모바일 터치·화면 캡처는 미실행이다. §0의 모바일 실기기 확인 분담은 등록 전에 정한다.

## 6. Task

1. **`photo-gallery` — 보낸 사진을 대화 안 갤러리로 연다** (production 약 280줄). 읽을 절: 이 설계 §0–4·§6, DESIGN §3·§18.2·§20.2·§20.9·§14.2–14.4, UI 표준 §5.11, UI/UX 원칙 11–14. 부족한 것: 1·4·5의 기본 표면·6. 보낸 사진을 출처/대화 전체 목록의 사진 열기 button으로 바꾸고 컨트롤러 안 `27-photo-viewer.js`, `39-photo-viewer.css`를 만든다. 모달·canvas·이름/개수·좌우/닫기·키보드·읽는 중/실패·기본 모바일 표면을 구현한다. 텍스트 링크를 유지하고 대기 글의 interactive descendant 제외를 원인 위치에서 고친다. 같은 대화 갱신 유지, 대화/화면 이탈 정리, 늦은 읽기 차단, 포커스/reading 복귀를 연결한다. DESIGN §20.9와 UI 표준 §5.11을 현재 기본 보기로 고친다. 확대·전체화면·로컬 연결은 후속 Task다. 완료 조건 테스트: 새 `TestConsolePhotoViewer`와 `console_photo_viewer_test.mjs`가 실제 모듈의 사진 클릭/Enter·순서/양 끝/한 장·텍스트 혼합·다른 출처의 같은 id·답한 카드 단일 포함·실패/늦은 읽기·Esc 중지 차단·SSE 유지·대화 전환 정리·포커스/읽던 자리 복귀를 검사한다. TESTS.md에 계약과 DESIGN §20.9를 적는다. 전체 검사는 gate가 한다. 검토 전 필수 checks: `[["go","test","./cmd/theora","-run","^(TestConsoleChat|TestConsolePhotoViewer)$","-count=1"]]`. 허용 경로: `cmd/theora/console/design.js.d/00-templates.js`, `cmd/theora/console/design.js.d/12-panels.js`, `cmd/theora/console/design.js.d/14-draw.js`, `cmd/theora/console/design.js.d/26-files.js`, `cmd/theora/console/design.js.d/27-photo-viewer.js`, `cmd/theora/console/console.css.d/39-photo-viewer.css`, `cmd/theora/console_photo_viewer_contract_test.go`, `cmd/theora/console_photo_viewer_test.mjs`, `cmd/theora/console_dom_fixture.mjs`, `cmd/theora/rows_dom.mjs`, `core/lang/`, `docs/core/design/20-design-chat.md`, `docs/core/ui-design-standard.md`, `docs/core/TESTS.md`. touches: `cmd/theora/console/design.js.d/00-templates.js`, `cmd/theora/console/design.js.d/12-panels.js`, `cmd/theora/console/design.js.d/14-draw.js`, `cmd/theora/console/design.js.d/26-files.js`, `cmd/theora/console/design.js.d/27-photo-viewer.js`, `cmd/theora/console/console.css.d/39-photo-viewer.css`, `core/lang/en/chat.json`, `core/lang/ja/chat.json`, `core/lang/zh-Hans/chat.json`, `core/lang/zh-Hant/chat.json`, `docs/core/design/20-design-chat.md`, `docs/core/ui-design-standard.md`, `docs/core/TESTS.md`. deps: 없음.

   brief — why: 사진 링크가 대화를 벗어나 PWA에서 돌아오기 어렵다. what: 보낸 사진을 대화 안에서 열어 전체 사진을 넘기고 안전하게 닫는다. how: 기존 출처 지정 첨부 읽기·모달·reading 정리 경계를 연결한다.

2. **`photo-controls` — 사진을 확대하고 화면 가득 본다** (production 약 260줄). 읽을 절: 이 설계 §0·§3–4·§6, DESIGN §3·§20.9·§14.2–14.4, UI 표준 §5.11, UI/UX 원칙 11–14. 부족한 것: 5의 확대/전체화면/제스처·6. 뷰어에 휠/버튼/키보드 확대·축소·맞춤, 드래그, 모바일 핀치/한 손가락 이동과 pointercancel 정리를 더한다. 실제 무대 경계로 이동을 제한하고 사진 전환 초기화, resize/회전의 중심/상대 배율 유지를 구현한다. 전체화면은 앱 전체 보기와 지원 환경 native API를 연결하고 미지원/거부 안내, native 해제/닫기 구분, 늦은 요청 완료 정리를 처리한다. 기존 가시/안전 영역을 재사용하며 모바일 도구는 hover 없이 조작한다. DESIGN §20.9를 현재 조작 규칙으로 고친다. 새 문구 영역은 chat이다. 완료 조건 테스트: `TestConsolePhotoViewer`의 같은 fixture에 휠/버튼/키보드의 표시 배율/기준점·드래그 경계·핀치/포인터 수 전환/취소·사진 전환/맞춤·무대 변경·전체화면 성공/미지원/거부/native 해제·닫힌 뒤 늦은 요청의 항목을 추가한다. 실제 이벤트 뒤 canvas 표시·현재 사진·상태·대화 불변을 검사하고 CSS 모양/소스 문자열은 단언하지 않는다. 전체 검사는 gate가 한다. 검토 전 필수 checks: `[["go","test","./cmd/theora","-run","^(TestConsoleChat|TestConsolePhotoViewer)$","-count=1"]]`. 허용 경로: `cmd/theora/console/design.js.d/27-photo-viewer.js`, `cmd/theora/console/console.css.d/39-photo-viewer.css`, `cmd/theora/console_photo_viewer_contract_test.go`, `cmd/theora/console_photo_viewer_test.mjs`, `cmd/theora/console_dom_fixture.mjs`, `cmd/theora/rows_dom.mjs`, `core/lang/`, `docs/core/design/20-design-chat.md`. touches: `cmd/theora/console/design.js.d/27-photo-viewer.js`, `cmd/theora/console/console.css.d/39-photo-viewer.css`, `core/lang/en/chat.json`, `core/lang/ja/chat.json`, `core/lang/zh-Hans/chat.json`, `core/lang/zh-Hant/chat.json`, `docs/core/design/20-design-chat.md`. deps: `photo-gallery`.

   brief — why: 사진을 세부까지 확인하고 모바일에서도 조작할 수 있어야 한다. what: 사진 확대·이동·전체화면을 같은 뷰어에서 사용한다. how: 뷰어의 canvas 변환·Pointer Events·Fullscreen API·가시 영역을 한 소유자가 다룬다.

3. **`draft-photos` — 작성 중 사진도 같은 뷰어로 연다** (production 약 150줄). 읽을 절: 이 설계 §0·§2·§4·§6, DESIGN §3·§20.2·§20.5·§20.9·§14.2–14.4, UI 표준 §5.11, UI/UX 원칙 11–14. 부족한 것: 2·3·4의 로컬 작성/전송 소유·6. 일반 작성·대기 글 수정·결정 카드의 현재 질문 답·로컬 전송 기록의 사진 칩에 독립적인 보기 button을 연결한다. 각 소유자의 검증된 bytes와 사진 목록을 전달하고 텍스트 혼합에서도 시작 사진을 정확하게 찾는다. 다른 질문/요청/보낸 사진 집합을 섞지 않는다. 보기와 제거/전송을 분리하고 잠긴 작성란도 기존 사진 보기는 허용하되 제거/전송 잠금은 유지한다. 작성값·답·request·IndexedDB 정책은 변경하지 않는다. DESIGN §20.9에 작성/로컬 사진 집합과 불변 규칙을 고쳐 쓴다. 완료 조건 테스트: `TestConsolePhotoViewer`에 작성/수정/결정 카드/sending/uncertain/rejected 경계·텍스트 혼합 인덱스·제거/보기 분리·잠금 중 읽기·열린 동안 수용으로 로컬 말풍선이 교체되는 항목을 추가한다. 보기 전후 글/선택 범위·첨부 바이트/순서·답·request 기록·저장 호출이 바뀌지 않고, 열린 사진은 세션 바이트로 유지되며 없어진 복귀 대상은 안정된 버튼으로 대체하는지 검사한다. 전체 검사는 gate가 한다. 검토 전 필수 checks: `[["go","test","./cmd/theora","-run","^(TestConsoleChat|TestConsolePhotoViewer)$","-count=1"]]`. 허용 경로: `cmd/theora/console/design.js.d/00-templates.js`, `cmd/theora/console/design.js.d/26-files.js`, `cmd/theora/console/design.js.d/28-choice.js`, `cmd/theora/console/design.js.d/30-send.js`, `cmd/theora/console_photo_viewer_contract_test.go`, `cmd/theora/console_photo_viewer_test.mjs`, `cmd/theora/console_dom_fixture.mjs`, `cmd/theora/rows_dom.mjs`, `docs/core/design/20-design-chat.md`. touches: `cmd/theora/console/design.js.d/00-templates.js`, `cmd/theora/console/design.js.d/26-files.js`, `cmd/theora/console/design.js.d/28-choice.js`, `cmd/theora/console/design.js.d/30-send.js`, `docs/core/design/20-design-chat.md`. deps: `photo-gallery`.

   brief — why: 사진이 작성·결정 답·전송 상태에 따라 열리지 않는 차이를 없애야 한다. what: 아직 보내지 않았거나 전송 기록에 남은 사진도 같은 뷰어로 확인한다. how: 각 작성/요청 소유자의 bytes를 뷰어 읽기 경계에 전달하고 작성·저장 경로는 그대로 둔다.

등록 시 엔진이 마지막 `goal-review`를 덧붙인다. 직접 카드에 추가하지 않는다.
