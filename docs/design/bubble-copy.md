# 대화 말풍선에 복사 버튼을 더한다 (bubble-copy)

내 글과 답 말풍선의 우상단 복사 버튼으로 메타 정보 없이 본문 원문을 클립보드에 옮긴다.

## 0. 결과와 확인

- 원래 요청: “대화 말풍선 우상단에 복사 버튼 하나 놓자.”
- 사용자 결정: 내 글과 답 모두에 둔다. 답은 화면에서 추출한 일반 텍스트가 아니라 Markdown 원문으로 복사한다. 시각·모델·토큰·첨부는 빼고 성공은 짧게 알리며 실패는 오류로 표시한다.
- 결과: 본문이 있는 각 말풍선 우상단에 복사 아이콘 하나가 항상 보인다. 클릭·터치·키보드로 그 말풍선의 본문만 복사하며 대기 글 펼침·전송 재확인·되돌리기·사진 보기·메타 펼침·다른 프로젝트로 보내기는 발동하지 않는다. 기존 정렬·폭·답 오른쪽 여백과 읽던 위치를 유지한다.
- 리뷰 전 필수: 구현자가 격리된 attempt에서 기존 `TestConsoleChat/ChatDOM`의 실제 화면 모듈과 가짜 clipboard 경계로 §2의 원문 선택·성공·거부·API 부재·재그리기·대기 및 로컬 말풍선·스트림 갱신을 검사한다. 버튼 동작이 빠지거나 렌더된 글/메타를 복사하면 실패해야 한다. 후보 gate의 `checks` 원문과 revision을 검토자에게 전달한다. 전체 검사는 gate가 한다.
- 착륙 뒤 운영 관찰: 운영 세션이 새 UI 판본의 Chromium/Edge에서 [REVIEW-PROTOCOL §8](../../docs/core/REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자)에 따라 1440×900·1024×768·390×844의 라이트·다크를 캡처한다. 짧은 글·긴 글·표·코드·사진 첨부·오류·대기 글에서 우상단 위치, 본문/누름 대상 비겹침, 포커스와 읽던 위치를 확인하고 붙여넣기 내용도 비교한다. `.theora/evidence/bubble-copy/`에 판본·환경·관찰·캡처·미확인을 남기고 사용자에게 캡처를 전달한다. 실제 터치·보조기기 확인은 운영자 몫으로 미확인을 구별하며 Task의 사전 필수 조건으로 바꾸지 않는다.
- 이는 기능 추가이며 기존 done Task의 약속 위반을 고치는 Goal이 아니므로 `defect_of`는 두지 않는다.

## 1. 현재 부족한 것과 재사용할 경계

1. 내 글과 저장 답의 템플릿에는 본문·첨부·메타가 있지만 본문 복사 동작이 없다. 답은 Markdown 렌더링 전의 `turn.answer`, 내 글은 표시용 변환 전의 `turn.text`를 이미 가진다(`cmd/theora/console/design.js.d/00-templates.js:102–112,155–162`). 렌더된 말풍선 전체를 읽으면 메타와 표시 변환이 섞이므로 원문 데이터 소유자가 복사 대상을 골라야 한다.
2. sending·uncertain·rejected 로컬 내 말풍선은 별도 `localBubble`을 쓰고 원문은 `r.payload.text`다(`cmd/theora/console/design.js.d/00-templates.js:179–183`). `paintLocal`은 전송 동작과 사진 동작을 따로 연결하며 현재 포커스를 같은 요청의 첫 버튼으로 돌린다(`cmd/theora/console/design.js.d/30-send.js:62–78`). 복사 버튼을 첫 버튼으로 추가할 때 기존 동작 포커스를 빼앗지 않아야 한다.
3. 실시간 답 후보도 `.design-bubble.theirs`가 되고, 본문 원문은 순서를 가진 `stream.items`에 남는다. 후보가 없는 상태·terminal·reset에서 항목과 노드가 바뀐다(`cmd/theora/console/design.js.d/22-stream.js:10–24,56–81,84–103`). 저장 답만 처리하면 생성 중 말풍선이 같은 조작을 제공하지 못한다.
4. 일반 재그리기와 대기 글 재그리기는 노드를 다시 만든다. 대기 말풍선은 안쪽 독립 버튼을 펼침 대상으로 취급하지 않는 경계를 이미 갖는다(`cmd/theora/console/design.js.d/16-contents.js:7–23`, `cmd/theora/console/design.js.d/26-files.js:155–174`). 복사는 이 경계를 유지하고 재그리기마다 새 listener를 쌓지 않아야 한다.
5. CSS는 내 글 85% 폭, 답 바깥 여백과 말단 본문/메타 간격을 소유한다(`cmd/theora/console/console.css.d/38-design.css:75–99`). 새 버튼의 공간 확보만 추가하고 기존 폭·간격을 전역으로 바꾸지 않는다. 24×24 아이콘 버튼과 터치 44×44는 측정으로 새로 정한 수치가 아니라 기존 [UI 디자인 표준 §3.7·§5.4·§5.18](../../docs/core/ui-design-standard.md)의 기준을 재사용한다.
6. 초안 JSON 복사는 이미 clipboard를 쓰지만 본문 복사와는 별개다(`cmd/theora/console/design.js.d/16-contents.js:28`). 기존 `create`는 오류·토스트를 주입받는다(`cmd/theora/console/design.js.d/10-compose.js:1–4`). 기존 `TestConsoleChat/ChatDOM`은 배포 화면 모듈과 가짜 clipboard로 동작을 검사한다(`cmd/theora/contracts_test.go:284–301`, `cmd/theora/console_chat_test.mjs:33–59,79–80`). 이를 확장하고 새 서버 API·저장 상태는 만들지 않는다.

## 2. 복사 대상과 소유권

### 2.1 대상 선택

- 일반 내 글: `turn.text`를 공백·줄바꿈·Markdown 기호까지 그대로 복사한다. queued·steer도 같다. 표시용 `V.retroCardText`나 DOM의 `innerText`로 대체하지 않는다.
- 로컬 내 글: 해당 요청의 `r.payload.text`만 복사한다. 전송 상태나 재전송 잠금과 무관한 읽기 동작이며 요청을 보내거나 지우지 않는다.
- 저장 답과 검토 답: `turn.answer`의 원문을 그대로 복사한다. `V.md`나 `reviewText`의 표시용 결과를 역변환하지 않는다. 중단 안내가 본문이면 그 원문을 쓴다. 오류가 표시 우선권을 가지는 말풍선은 숨은 답 대신 실제 표시하는 오류 문자열 `t(turn.error)`를 복사한다.
- 실시간 답 후보: 누른 시점의 현재 `reply` 항목 원문만 표시 순서대로 빈 줄로 이어 한 번 고정한다. 진행 설명·미확정 라벨·잘림 라벨·연결 상태는 넣지 않는다. 이후 append/reset/terminal은 이미 시작한 복사의 내용을 바꾸지 않는다. 잘린 후보는 수신된 부분까지만 복사하고 기존 미확정·잘림 표시는 유지한다. 원문 전체는 저장 답 확정 뒤 복사한다.
- 본문이 빈 문자열이거나 첨부만 있으면 복사 버튼을 두지 않는다. 공백만 있는 값의 원문은 임의로 자르지 않는다. 후보 없는 상태 글·시스템 줄·승인/결정 카드·작업 기록·초안 패널은 대상이 아니다.
- 시각·날짜·모델·토큰·전달 상태·첨부 이름과 바이트·화면 버튼 글자는 모두 제외한다.

### 2.2 한 복사 경로

`design.js.d/17-copy.js`를 새로 두어 controller 내부의 대상 해석과 clipboard 쓰기·결과 표시를 한 곳이 소유하게 한다. 기존 자산 조립은 디렉터리 파일을 이름순으로 합치므로 별도 manifest나 서버 변경은 필요 없다(`cmd/theora/console_api.go:186–217`).

템플릿은 본문을 HTML 속성에 통째로 넣지 않고 말풍선 종류와 기존 turn/request 식별자로 버튼 대상을 표현한다. `14-draw.js`가 새 대화 본문을 만들 때 안정된 `#design-thread`에 위임 listener 하나를 연결한다. 같은 대화의 일반·대기·로컬·스트림 재그리기에는 다시 연결하지 않는다. 대상은 현재 controller의 source/chat/turn 또는 request/stream과 일치할 때만 해석한다. 대화가 바뀌었거나 대상이 사라졌으면 이전 대상이나 다른 대화의 같은 번호를 복사하지 않는다.

클릭의 사용자 동작 안에서 문자열과 source/chat을 고정하고 `navigator.clipboard.writeText`를 호출한다. 이 동작은 모델 호출·POST·작성값 저장·대기 상태 변경·강제 스크롤을 하지 않는다. `writeText`가 resolve된 뒤에만 `toast(t('복사됨'),'info')`를 보인다. API 부재와 거부/실패는 같은 경로에서 잡아 고른 언어의 `본문을 복사하지 못했습니다` 안내와 원인 맥락을 기존 오류 경로로 전달하고 성공 표시는 하지 않는다. 자동 재시도나 다른 복사 API로의 우회는 넣지 않는다. 완료 전에 대화가 바뀌면 새 대화에 이전 결과 안내를 붙이지 않는다.

로컬 말풍선 재그리기는 복사 버튼과 전송/되돌리기 버튼의 포커스를 식별자로 구별해 유지한다. 복사 버튼 추가 때문에 기존 첫 버튼 선택이 다른 동작으로 바뀌지 않게 `30-send.js`의 포커스 복원을 함께 고친다. 대기 말풍선의 독립 버튼 제외 경계는 그대로 재사용하며 복사로 펼침·재전송·사진 보기 등의 동작이 일어나지 않게 한다.

## 3. 화면과 현행 문서

- 모양은 [UI 디자인 표준](../../docs/core/ui-design-standard.md) §3.7·§5.4·§5.18, 동작은 [UI/UX 원칙](../../docs/core/uiux-principles.md) 원칙 5·6·7·연속성 기준을 따른다.
- `V.icons.copy`를 쓰는 아이콘 버튼 하나를 말풍선 내부 우상단에 항상 둔다. 접근 이름과 툴팁은 기존 번역 키 `복사`로 동일하게 한다. 메타 접힘 상자 바깥에 두어 메타 상태와 무관하게 접근할 수 있게 한다.
- 정밀 포인터는 24×24 버튼과 16 아이콘, 터치는 겹치지 않는 44×44 대상을 쓴다. 버튼의 실제 영역이 글·링크·표·코드·사진과 겹치지 않도록 말풍선 안에 공간을 확보한다. 새 전폭 머리 띠는 만들지 않는다. 기존 내 글 폭, 답 오른쪽 여백, 본문 끝/시각 줄 간격과 테마를 유지하고 공용 `.markdown`·전역 버튼 스타일은 바꾸지 않는다.
- `복사`·`복사됨` 키를 그대로 쓰며 새 실패 안내 키는 `chat` 영역에 추가한다. `core/lang/en/chat.json`, `core/lang/ja/chat.json`, `core/lang/zh-Hans/chat.json`, `core/lang/zh-Hant/chat.json`에 뜻을 맞춰 추가하며 `ko`에는 파일을 추가하지 않는다.
- 같은 구현 Task에서 DESIGN §20.8의 후보 본문 복사와 §20.9의 내 글/답/로컬 본문 복사·실패·독립 조작 경계를 `docs/core/design/20-design-chat.md`에 현행 동작과 이유로 고쳐 쓴다. §5.18의 모양은 `docs/core/ui-design-standard.md`에 직접 반영한다. DESIGN에서 Goal 설계 파일로 현행 규칙을 위임하거나 변경 이력을 덧붙이지 않는다.

## 4. 제외

일반 텍스트/서식 선택 메뉴, 전체 대화 일괄 복사, 첨부 복사, 결정·승인 카드 복사, 코드 블록별 새 복사 버튼, 전송/입력부 디자인 변경, 새 clipboard 권한 설정, 서버 API·DB·설정·예산 변경은 하지 않는다. 실시간 스트림의 수집·잘림 한도나 확정 규칙도 바꾸지 않는다. 기존 초안 JSON 복사는 그대로 둔다. 관련 없는 미추적 `benchmarks/frontier/`는 읽거나 수정하지 않는다.

## 5. Task

1. **`copy-message` — 말풍선 본문 복사를 연결한다** (production 약 200줄 예상, 실측 아님) — 읽을 절: 이 설계 §0–§4, DESIGN §3·§14.2–§14.4·§20.8·§20.9, UI 디자인 표준 §3.7·§5.4·§5.18, UI/UX 원칙 5·6·7, REVIEW-PROTOCOL §8. 부족한 것: 1–6. 내 글·저장 답·검토 답·오류·중단 표시·대기 글·로컬 전송 글·실시간 답 후보를 §2의 한 복사 경로와 우상단 버튼으로 연결한다. 원문 선택과 클릭 시점 고정, API 부재/거부 안내, 동적 재그리기와 대화 전환의 대상 격리, 로컬 포커스 보존을 함께 구현한다. DESIGN §20.8·§20.9와 UI 디자인 표준 §5.18을 같은 Task에서 현행 동작으로 고친다. 언어 영역은 새 실패 키의 `chat`이며 기존 `복사`·`복사됨` 키는 재사용한다. 완료 조건 검사: 기존 `TestConsoleChat/ChatDOM`의 `console_chat_test.mjs`에 새 본문 복사 약속을 추가하고 `docs/core/TESTS.md`의 기존 `ConsoleChat` 계약 설명에 §20.8·§20.9 복사를 반영한다. 가짜 clipboard에 전달된 값을 원문과 대조해 Markdown/공백/줄바꿈 보존과 메타/첨부 제외를 본다. 내 글·저장/오류 답·로컬 글·스트림 후보의 서로 다른 소유 경계를 검사하고, 첨부만 있는 입력, clipboard API 부재·reject, 재그리기 뒤 클릭, 후보 append/reset/terminal과 클릭 시점 값, 대화 전환 중 Promise 완료를 필요한 표 항목으로 검사한다. 복사 시 대기 펼침·전송 재확인·되돌리기가 실행되지 않고 작성값·읽기 위치가 바뀌지 않으며, 로컬 재그리기 뒤 포커스가 같은 동작에 남는지 실제 이벤트 경로로 확인한다. 같은 동작의 중복 테스트나 소스 문자열/색·px·뷰포트 단언은 넣지 않는다. 전체 검사는 gate가 한다. 리뷰 전 필수 `checks`: `[["go","test","./cmd/theora","-run","^TestConsoleChat$/^ChatDOM$","-count=1"]]`. 허용 경로: `cmd/theora/console/design.js.d/00-templates.js`, `cmd/theora/console/design.js.d/14-draw.js`, `cmd/theora/console/design.js.d/17-copy.js`(신규), `cmd/theora/console/design.js.d/22-stream.js`, `cmd/theora/console/design.js.d/30-send.js`, `cmd/theora/console/console.css.d/38-design.css`, `cmd/theora/console_chat_test.mjs`, `cmd/theora/console_dom_fixture.mjs`, `cmd/theora/rows_dom.mjs`, `core/lang/`, `docs/core/design/20-design-chat.md`, `docs/core/ui-design-standard.md`, `docs/core/TESTS.md`. touches: `cmd/theora/console/design.js.d/00-templates.js`, `cmd/theora/console/design.js.d/14-draw.js`, `cmd/theora/console/design.js.d/17-copy.js`, `cmd/theora/console/design.js.d/22-stream.js`, `cmd/theora/console/design.js.d/30-send.js`, `cmd/theora/console/console.css.d/38-design.css`, `core/lang/en/chat.json`, `core/lang/ja/chat.json`, `core/lang/zh-Hans/chat.json`, `core/lang/zh-Hant/chat.json`, `docs/core/design/20-design-chat.md`, `docs/core/ui-design-standard.md`, `docs/core/TESTS.md`. deps: 없음.

   brief — 이유: 말풍선 글을 드래그하지 않고 정확한 원문으로 재사용하려는 요청이다. 결과: 내 글과 답의 우상단 버튼 하나로 본문만 복사하고 실패를 정직하게 알린다. 방법: 기존 turn/request/stream 원문, controller 이벤트 경계, clipboard와 토스트·오류 경로를 재사용한다.

### 등록 전 기준 확인

현재 checkout은 `main...origin/main`이고 미추적 `benchmarks/frontier/`가 있다. 이 경로는 변경하지 않았다. 위 `checks`와 같은 argv를 현재 checkout에서 실행해 `ok github.com/almightie0214/igor-theora/cmd/theora 3.223s`, exit 0을 확인했다. 이는 기존 기준 실행이며 새 복사 기능 검증이나 전체 gate 통과를 뜻하지 않는다. 새 기능 검사는 구현 후 후보 gate에 묶어 수행한다. 제안한 Goal/Task id·새 파일명은 DESIGN §3.2의 금지 부분 문자열에 해당하지 않는다.
