# 복사 버튼을 시각 왼쪽으로 옮긴다 (copy-by-clock)

대화 말풍선의 복사 버튼을 우상단에서 하단 시각 왼쪽으로 옮기고 복사 전용 본문 여백을 없앤다.

## 0. 결과와 확인

- 원래 요청: “복사 버튼을 우상단 말고 시계 왼쪽에 놓는게 낫겠어.” 첨부 화면의 답 말풍선을 기준으로 하단 오른쪽을 `[다른 프로젝트로 보내기] [복사] [시각]` 순서로 정한다.
- 사용자 결정: 위 방향으로 초안을 만들고 문제가 없으면 등록까지 진행한다. 우상단 버튼과 그 자리 때문에 확보한 본문 여백은 없애며, 원문 복사와 시각의 모델·토큰 펼침은 유지하고 접힌 상태에서도 복사 버튼을 보인다.
- 결과: 기존 복사 대상인 내 글·대기 글·로컬 전송 글·저장 답·검토 답·오류·중단 표시에서 복사 버튼이 하단 시각 바로 왼쪽에 있다. 전달 가능한 답은 전달·복사·시각 순서이고, 전달 불가 답은 복사·시각 순서다. 내 글과 로컬 글의 전달/전송 상태는 시각 뒤에 그대로 둔다. 시각 없는 실시간 답 후보는 하단 오른쪽에 복사 버튼만 두며 확정 시각을 만들지 않는다. 빈 본문과 첨부만 있는 글에는 기존처럼 복사 버튼이 없다.
- 리뷰 전 필수: 구현자가 격리된 attempt에서 기존 `TestConsoleChat/ChatDOM`으로 원문 복사·실패 표시·접힌 메타 안 독립 조작·재그리기 포커스를 검사한다. 후보 gate가 실행한 `checks`의 원문과 후보 revision을 검토자에게 전달한다. 배치·치수는 자동 단언하지 않는다. 전체 검사는 gate가 한다.
- 착륙 뒤 운영 관찰: 운영 세션이 Goal done 뒤 새 UI 판본의 Chromium/Edge에서 [REVIEW-PROTOCOL §8](../../docs/core/REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자)에 따라 1440×900·1024×768·390×844 × 라이트·다크를 캡처한다. 짧은 글·긴 Markdown·표·코드·사진 첨부·오류·대기·로컬·실시간 후보에서 하단 순서, 우상단 복사 전용 공간 제거, 접힘/펼침, 본문과 누름 대상 비겹침, 키보드 포커스와 붙여넣기를 확인한다. 휴대폰의 375×812·375×470과 확대 영향은 UI 표준의 해당 항목대로 확인한다. 판본·환경·실제 글꼴·결과·캡처·미확인을 `.theora/evidence/copy-by-clock/`에 남기고 사용자에게 캡처를 전달한다. 실제 터치·보조기기 사용감은 운영자 관찰로 구별하며 자동 검사로 확인했다고 하지 않는다. 사람의 IME 입력은 이번 배치 변경의 필수 검사에 추가하지 않는다.
- 이는 `bubble-copy/copy-message`의 기존 우상단 배치를 바꾸는 사양 변경이다. 착륙 약속 위반을 고치는 결함 Goal이 아니므로 `defect_of`는 두지 않는다.

## 1. 현재 부족한 것과 재사용할 경계

1. 복사 버튼을 말풍선 직속 첫 자식으로 만드는 배치 가정이 내 글·답·로컬 글에 공통으로 있다. 시각 줄을 소유한 같은 템플릿에서 함께 옮겨야 한다(`cmd/theora/console/design.js.d/00-templates.js:102–114,156–164,180–185`). 답에는 이미 전달 버튼·메뉴와 시각 버튼이 함께 있는 `data-fold-keep` 줄이 있다.
2. 복사 버튼 전용 CSS는 직속 자식 버튼을 absolute로 우상단에 두고 오른쪽 padding과 최소 높이를 늘린다. 버튼만 옮기고 이 가정을 남기면 본문 공간이 돌아오지 않는다(`cmd/theora/console/console.css.d/38-design.css:75–80`). 기존 답 바깥 여백과 본문/메타 경계는 별도 규칙이므로 유지한다(`cmd/theora/console/console.css.d/38-design.css:81–98`).
3. 실시간 후보는 별도 `placeStream`이 복사 버튼을 prepend한다. 저장 답만 고치면 후보가 우상단에 남으며, 후보에는 시각이 없는 기존 계약이 있다(`cmd/theora/console/design.js.d/22-stream.js:10–19,24–29`; `docs/core/design/20-design-chat.md:269`).
4. 복사 원문 선택·대상 소유권·clipboard 성공/오류는 이미 단일 경로다. 버튼의 부모 위치가 아니라 turn/request/stream 소속으로 원문을 읽으므로 이 동작을 재사용한다(`cmd/theora/console/design.js.d/17-copy.js:1–37`). 기존 DOM 검사는 원문·실패·대기 글·로컬 포커스·스트림 append/reset/terminal·대화 전환을 검사하지만, 복사를 메타 안에 넣은 뒤의 펼침 및 전달과의 독립성을 보강해야 한다(`cmd/theora/console_chat_test.mjs:1132–1257`). 전달 메뉴의 접힌 메타 동작 검사도 이미 있다(`cmd/theora/console_chat_test.mjs:809–843`).
5. 현행 문서는 복사를 메타 밖 우상단으로 명시한다. 코드와 같은 Task에서 DESIGN §20.8·§20.9 및 UI 표준 §5.18을 고치고, UI/UX 원칙 7의 일반 우상단 배치에 말풍선 하단 동작 예외를 명시해야 한다(`docs/core/design/20-design-chat.md:225,269–277`; `docs/core/ui-design-standard.md:418–424`; `docs/core/uiux-principles.md:104–115`). 기존 Goal의 원문 복사·단일 위임·독립 조작 계약은 유지한다(`docs/design/bubble-copy.md:25–42,58–60`).

## 2. 하단 줄의 소유권과 흐름

- `00-templates.js`의 `bodyCopyButton`과 기존 `data-copy-body`·`data-copy-id`를 재사용한다. `turnRequest`는 메타에 복사·시각·전달 상태를, `localBubble`은 복사·시각·전송 상태를 이 순서로 그린다. 기존 시각이 없으면 복사만 남기고 상태는 원래 조건을 따른다. 버튼은 본문과 별개이며 대기 글 아래의 끼어들기·수정·취소 줄은 바꾸지 않는다.
- `answerBubble`의 메타 직속 자식은 기존처럼 펼칠 내용과 `data-fold-keep` 두 개로 유지한다. keep 줄 안의 조작 순서는 전달 버튼/메뉴, 복사 버튼, 시각 버튼이다. 전달 메뉴는 같은 keep 안에 남긴다. 복사는 접힌 메타의 숨겨지는 상세 안에 넣지 않는다. 시각을 누르는 조작만 모델·소요·토큰 펼침을 바꾼다.
- `22-stream.js`는 복사할 후보 본문이 있을 때만 후보 본문 뒤 하단 오른쪽 줄에 기존 버튼을 둔다. 후보가 없어지거나 terminal이면 버튼과 빈 전용 줄을 정리한다. 연결 상태·미확정·잘림 표시와 점프 동작은 유지하며 시각·모델 상세·전달 버튼을 새로 만들지 않는다. append 때 같은 복사 버튼을 불필요하게 교체하지 않아 현재 포커스를 유지한다.
- 복사 내용은 기존 소유 문자열 그대로다. 사용자 `turn.text`, 답 `turn.answer`, 표시 오류 `t(turn.error)`, 로컬 `payload.text`, 누른 순간의 후보 `reply` 항목을 쓰고 메타·상태·첨부는 제외한다. 읽기 동작이므로 POST·작성값 저장·대기 상태 변경·강제 스크롤을 하지 않는다. clipboard 실패 및 대화 전환 중 완료의 격리도 그대로 둔다.
- 기존 종류/id 기반 포커스 복원을 유지한다. 복사 위치 변경을 이유로 첫 버튼을 포커스 대상으로 삼거나 시각·재확인 버튼과 복사 버튼을 혼동하지 않는다.

## 3. 화면 규칙과 문서

- 외형은 [UI 디자인 표준](../../docs/core/ui-design-standard.md) §3.7·§5.4·§5.18, 동작은 [UI/UX 원칙](../../docs/core/uiux-principles.md) 원칙 7·11·12·13을 따른다. `V.icons.copy`, 기존 접근 이름·툴팁 `복사`를 재사용하므로 새 문구와 언어 파일 변경은 없다.
- 복사 전용 우상단 absolute 배치·추가 오른쪽 padding·최소 높이를 걷고, 하단의 정상 흐름 안에서 실제 버튼 공간을 확보한다. 기본 본문 padding·내 글 85%·답 오른쪽 바깥 여백·본문 끝과 메타 사이 간격·테마는 유지한다. 새 전폭 머리 띠나 전역 Markdown/버튼 스타일 변경을 넣지 않는다.
- 정밀 포인터는 기존 24×24 버튼과 16 아이콘, 터치는 서로 겹치지 않는 44×44 대상을 유지한다. 하단 줄은 한 줄이고 버튼을 찌그러뜨리거나 상세 접힘 안에 숨기지 않는다. 휴대폰 넘침은 기존 메타 줄 내부 가로 읽기 원칙을 따른다. 수치는 새 실측값이 아니라 기존 UI 표준이다.
- 같은 Task에서 `docs/core/design/20-design-chat.md` §20.8에 후보 하단 복사를, §20.9에 복사·시각 순서와 keep 경계를 현재 동작과 이유로 직접 쓴다. `docs/core/ui-design-standard.md` §5.18과 `docs/core/uiux-principles.md` 원칙 7도 맞춘다. DESIGN에 날짜·변경 이력·Goal 설계 파일 인용을 추가하지 않는다.

## 4. 제외

복사 대상과 원문 규칙 변경, 서식 선택 메뉴, 전체 대화/첨부/결정·승인 카드 복사, 코드 블록 복사 추가, 전달 기능 변경, 작성창·작업 기록·대기 동작 줄 개편, 새 API·DB·설정·권한·재시도·의존성·예산 변경은 하지 않는다. 기존 초안 JSON 복사는 그대로 둔다. 시각 없는 후보에 시각을 만들지 않는다. 위키는 정리자 소유이므로 이 Task에서 고치지 않는다. 관련 없는 미추적 `benchmarks/frontier/`는 읽거나 수정하지 않는다.

## 5. Task

width: tasks 1 chain 1 start 1 review-deps 0

1. **`copy-meta` — 복사 버튼을 하단 시각 줄로 옮긴다** (production 약 100줄 예상, 실측 아님) — 읽을 절: 이 설계 §0–§4, DESIGN §3·§14.2–§14.4·§20.8·§20.9·§20.12, UI 디자인 표준 §3.7·§5.4·§5.18, UI/UX 원칙 7·11–13, REVIEW-PROTOCOL §8. 부족한 것: 1–5. 내 글·대기·로컬·저장 답·검토 답·오류·중단 표시의 복사를 하단 시각 왼쪽으로 옮기고, 전달 가능한 답의 keep 줄은 전달·복사·시각 순서로 둔다. 후보 복사도 본문 뒤 하단 오른쪽으로 옮기되 시각은 만들지 않는다. 우상단 복사 전용 공간 가정을 템플릿과 CSS의 모든 해당 경로에서 함께 제거하고 기존 원문 소유권·실패 처리·포커스·읽기 위치는 유지한다. DESIGN §20.8·§20.9와 UI 표준 §5.18, UI/UX 원칙 7을 같은 Task에서 현행 동작으로 고친다. 완료 조건 검사: 기존 `TestConsoleChat/ChatDOM`의 `bubble copy reads owned bodies at click time and keeps independent actions`를 보강해 접힌/펼친 답에서 복사 클릭·Enter·Space가 같은 원문을 복사하고 메타 펼침이나 전달 요청을 일으키지 않음을 실제 이벤트로 확인한다. 반대로 시각 펼침·전달 메뉴 열기/닫기 뒤에도 복사와 기존 동작이 각각 작동해야 한다. 기존 재그리기·대기 글·로컬 재확인/되돌리기 포커스와 후보 append/reset/terminal 검사를 유지하고 새 하단 경계에서 실패하는 경우만 보강한다. clipboard 부재·reject·throw, 빈 본문·첨부만 있는 글, 대화 전환 중 Promise 완료는 기존 계약 검사로 보호한다. 위치·CSS 수치·소스 문자열·DOM 모양을 새로 고정하는 테스트나 같은 동작의 중복 테스트는 넣지 않는다. 실제 하단 배치와 비겹침은 §0의 착륙 뒤 운영 관찰에서 확인한다. 전체 검사는 gate가 한다. 리뷰 전 필수 `checks`: `[["go","test","./cmd/theora","-run","^TestConsoleChat$","-count=1"]]`. 허용 경로: `cmd/theora/console/design.js.d/00-templates.js`, `cmd/theora/console/design.js.d/22-stream.js`, `cmd/theora/console/console.css.d/38-design.css`, `cmd/theora/console_chat_test.mjs`, `docs/core/design/20-design-chat.md`, `docs/core/ui-design-standard.md`, `docs/core/uiux-principles.md`. touches: `cmd/theora/console/design.js.d/00-templates.js`, `cmd/theora/console/design.js.d/22-stream.js`, `cmd/theora/console/console.css.d/38-design.css`, `docs/core/design/20-design-chat.md`, `docs/core/ui-design-standard.md`, `docs/core/uiux-principles.md`. deps: 없음. 이미 착륙한 복사·메타 계약을 재사용하며 다른 미완료 Task의 새 계약은 필요 없다.

   brief — 이유: 복사 버튼을 시각 옆에 모아 우상단 동작과 본문 여백을 줄이려는 요청이다. 결과: 접힘과 무관하게 하단에서 복사하고 전달·시각 조작과 섞이지 않는다. 방법: 기존 템플릿·keep 줄·단일 복사 위임과 후보 표시 경계를 재사용하고 버튼 전용 CSS만 정상 흐름에 맞춘다.

### 등록 전 기준 확인

현재 checkout 브랜치는 `main`이고 HEAD 조회값은 `eae1cf49520d19856e36057a27e4f4812745bdc0`이다. `git status --short`는 미추적 `benchmarks/frontier/`만 보였으며 이를 변경하지 않았다. 위 `checks`와 같은 argv를 실행한 원문은 `ok  github.com/almightie0214/igor-theora/cmd/theora  11.689s`, exit 0이다. 이는 기존 동작의 기준 실행이며 새 배치 구현·전체 gate·화면 관찰 통과를 뜻하지 않는다. 제안한 `copy-by-clock`·`copy-meta`는 DESIGN §3.2 금지 부분 문자열에 해당하지 않으며 새 파일·식별자 이름을 요구하지 않는다. 부족한 것 1–5는 모두 `copy-meta`가 맡는다.
