# 대화 화면을 텔레그램식 말풍선으로 바꾼다 (chat-bubbles)

설계 대화 화면이 텔레그램처럼 바뀐다.
- 내 글은 오른쪽, 답은 왼쪽 말풍선이다.
- 시각·상태는 말풍선 안의 아이콘으로 보인다.
- 카드는 말풍선 아래에 붙는다.
- 대기 글은 말풍선 아래 버튼으로 끼어들기를 켜고 끈다.
- 입력 줄은 `[+] [입력 · 모델 버튼] [보내기]`다.
- 대화 목록은 미리보기가 있는 두 줄 행이다.

## 0. 결과

**처음 요청.** "채팅창 ui 디자인을 텔레그램이나 디스코드처럼 바꿔야겠어. 아무래도 검증된 디자인이기도 하고, 불편하다고 느낀적이 없으니 괜찮을것 같아. 물론 조금 바뀌는게 있긴 하겠지만."

**사람이 정한 것.**
- **본문**: 텔레그램처럼 양쪽 정렬하되 말풍선을 넓게 쓴다.
  - 넓은 화면: 내 글·답 모두 대화 칸의 약 85%이고, 답 말풍선 왼쪽 옆에 비서 사진을 둔다.
  - 휴대폰: 사진을 숨기고 답은 약 95%, 내 글은 85%다.
  - 범위: 대화 목록까지 전부 바꾼다.
- **말풍선 안**: 시각은 오른쪽 아래, 모델·토큰은 눌러서 펼친다. 내 말풍선은 강조색을 엷게 섞은 색이다.
- **카드**: 결정 카드와 작업 기록은 답 말풍선 아래 같은 폭의 별도 카드다.
- **대화 목록**: 프로젝트별 그룹을 유지한다. 행은 제목 첫 글자 원(대화마다 다른 색)·제목·시각·배지와 마지막 메시지 미리보기 줄이다.
- **입력 줄**:
  - 보내기는 입력칸 밖 가장 오른쪽, 모델 버튼은 입력칸 안 오른쪽 끝, 첨부(+)는 입력칸 밖 왼쪽 원 버튼이다.
  - 모델 버튼 둘레에 컨텍스트 원형 게이지를 둔다.
  - 모델 버튼을 누르면 휴대폰은 키보드 자리가 선택 패널로 바뀌고, PC는 버튼 위로 선택창이 뜬다. 거기서 모델·추론·Fast를 고르고 컨텍스트를 본다.
  - 프로젝트 선택은 새 대화일 때만 입력창 위 한 줄로 둔다. 누적 사용량은 지금 자리에 둔다.
- **대기·끼어들기**:
  - 응답 중에 보내면 기본은 대기열(끝나면 보내기)이다.
  - 대기 글 말풍선 아래에 `끼어들기`를 두고, 누르면 `끼어들기 취소`로 토글한다. `수정`·`취소`도 둔다.
  - 버튼은 테두리 없는 글자 버튼이다. 마우스를 올리면 보이고, 터치에서는 말풍선을 누르면 펼쳐진다.
- **상태와 안내**:
  - 상태 글자는 모두 없앤다. 반영 중은 로딩 표시, 반영됨은 읽음 표시다. 대기·끼어들기 글에는 아이콘이 없다.
  - 입력창 위 안내 문구도 없앤다. 전송 재시도는 말풍선 오른쪽 아래에 표시한다.
  - `생성 정리 중`은 중지 버튼 자리의 로딩 표시이며 누를 수 없다.
- **취소·수정·중지**:
  - 취소한 대기 글은 대화에서 숨기고 문맥에도 없다.
  - 모델에 닿기 전 글을 고치면 고친 내용만 간다. 이미 도착한 글은 고치지 않는다.
  - 중지는 그 답만 멈추고, 대기 글은 곧바로 이어서 보낸다.

**설계자가 덧붙인 것(사람 확인 대상).**
- **미리보기**: 마지막 비취소 턴을 쓴다.
  - 답이 있으면 첫 글 줄에서 Markdown 기호를 지운 것, 오류면 오류 문구, 답이 없으면 `나: <내 글 첫 줄>`이다.
  - 80자를 넘으면 자르고 `…`를 붙인다.
- **목록 시각**: `updated_at`이다. 오늘이면 `HH:MM`, 올해면 `MM-DD`, 그 밖에는 `YYYY-MM-DD`다. 메신저 관례에 따른 상대 시간 원칙의 예외다.
- **첫 글자 원 색**: 테마 부분 색 `chat-initial`을 기준으로 색상을 여섯 단계 돌린다. 같은 대화는 늘 같은 색이다.
- **카드 순서**: 말풍선 → 작업 기록(기본 접힘, 지금의 진행 줄 그대로) → 승인 → 결정이다. 답이 없으면 답 후보 말풍선(있을 때)과 작업 기록 카드만 둔다.
- **보내는 중 말풍선** (§7):
  - 보내는 순간 글·첨부는 그 요청의 보내기 기록으로 옮겨 가고, 입력칸은 빈다. 그 뒤 쓴 글은 내용이 같아도 새 작성값이다.
  - 기록은 요청마다 따로 두므로, 한 대화에 여러 개가 함께 남을 수 있다.
  - 수용(200)이면 그 기록만 지운다.
  - 결과 미확인(5xx·연결 오류)이면 ⚠를 눌러 같은 요청으로 다시 확인한다. 미확인 기록이 있는 동안 보내기를 막는다.
  - 확정 거절(4xx)이면 입력칸이 빈 경우 되돌린다. 아니면 `보내지 못함` 말풍선으로 남는다. 보내지 못함은 여러 개일 수 있고 각각 따로 되돌린다.
  - 새로고침 뒤에도 각 기록이 자기 상태로 돌아온다.
- **입력창 안팎 표시**:
  - 오류 줄(`#design-error`)·첨부 오류는 오류이므로 남긴다.
  - 결정 카드를 기다리는 동안 입력칸 placeholder는 `결정 카드에 먼저 답하세요`다.
  - 첫 Esc는 중지 버튼을 1초 강조하고, 숨긴 `role="status"`가 `한 번 더 누르면 중지`를 읽어 준다.
  - 수정 중에는 입력 상자 안 ✕(`수정 닫기`)를 두고 대상 말풍선을 강조한다.
- **실패 뒤 대기열**: 실패는 지금처럼 대기열을 멈춘다. 그때 대기 글은 `지금 보내기`를 늘 보인다.
- **휴대폰 패널**:
  - 높이는 직전 키보드 높이(창 높이 − 가시 영역 높이)이고, 키보드가 없었으면 가시 영역의 40%다.
  - 버튼 재누름·입력칸 누름·Esc·모델 고르기로 닫는다. 모델을 골라도 키보드를 올리지 않는다.
  - 휴대폰 뒤로 가기로 닫기는 하지 않는다(§10-6).
- **테마 부분**: `chat-answer`(답 말풍선)와 `chat-initial`을 더한다. `chat-message`는 내 말풍선 색으로 이름만 바꾸고 id는 유지한다.
- **공통 UI 기준**: 부딪히는 UI/UX 원칙·UI 표준 문장은 해당 Task가 대화 화면 규칙이나 예외로 고친다(§1-17). 대상은 목록 한 줄·날짜 금지·상대 시간, 전달 시점 짝 버튼, 터치 행 동작 상시 표시, 상태 점+라벨, 작성창 아래 모델 줄이다.

**결과(관찰할 상태).**
1. **말풍선 배치**:
   - 내 글은 오른쪽, 답은 왼쪽 말풍선이다.
   - 689px 이상: 둘 다 약 85%이고, 답 왼쪽에 프로필 사진이 있다.
   - 689px 미만: 사진이 없고, 답 약 95%·내 글 85%다.
   - 넓은 표·그림·코드는 말풍선 안에서 가로로 스크롤한다.
2. **시각과 상태 아이콘**: 시각은 말풍선 안 오른쪽 아래다. 내 말풍선 시각 옆에는 상태 아이콘이 하나 있다.
   - 반영 전: 회전 표시(`반영 중`).
   - 반영됨·끝남·이어감: ✓✓(`반영됨`).
   - 보내는 중·미확인·보내지 못함: 7번.
   - 대기·끼어들기 글에는 아이콘이 없고, 상태 글자도 없다.
3. **답 시각**: 답 말풍선 시각을 누르면(Enter·Space 포함) 모델·소요·토큰이 펼쳐지고, 다시 누르면 접힌다. 폭과 무관하며 쓰기를 보내지 않는다.
4. **카드**: 작업 기록·승인·결정 카드는 답 말풍선 바로 아래에 같은 폭으로 이 순서대로 붙는다.
   - 작업 기록 카드는 기본 접힘이다.
   - 답한 결정 카드의 메타는 시각과 2번의 아이콘이며, `결정 카드에 답함` 글자는 없다.
5. **대기 글 버튼**: 대기 글 아래에 테두리 없는 글자 버튼 줄이 있다.
   - 대기 상태: `끼어들기 · 수정 · 취소`. 끼어들기 상태: `끼어들기 취소 · 수정 · 취소`.
   - 정밀 포인터에서는 hover·포커스 때 보인다. 터치에서는 말풍선 누름으로 펼치고, 다른 곳을 누르면 접힌다.
   - 요청: 끼어들기는 `/design/queue/now`, 끼어들기 취소는 새 `/design/queue/hold`, 수정은 작성창에서 `/design/queue/edit`, 취소는 `/design/queue/cancel`이다.
   - 취소한 글은 새로고침 뒤에도 그리지 않는다.
   - 실행에 묶인 글의 요청은 409이고, 화면을 다시 그린다.
6. **중지와 대기열**:
   - 응답 중 전송은 `mode:queue`다.
   - 중지는 그 답만 멈춘다. 대기열과 미반영 끼어들기는 그대로이고, 정리 뒤 다음 글이 시작한다.
   - 정리 중 중지 자리는 누를 수 없는 로딩 표시(`생성 정리 중`)다.
   - 실패로 멈춘 대화의 대기 글은 `지금 보내기`를 늘 보인다.
7. **보내는 중 말풍선**:
   - 보내면 입력칸이 비고, 로딩 표시가 있는 내 말풍선이 바로 보인다.
   - 200이면 서버 턴으로 바뀐다. 그사이 쓴 같은 내용의 글·첨부는 남는다(화면을 떠나 저장된 작성값도 같다).
   - 5xx·연결 오류면 ⚠(`전송 결과 미확인 · 눌러서 다시 확인`)가 뜬다. 누르면 같은 출처·request_id·payload로 다시 보낸다. 미확인 말풍선이 있는 동안 그 대화의 보내기는 비활성이다.
   - 4xx이고 입력칸이 비었으면 말풍선이 사라지고, 글·첨부가 입력칸으로 돌아오며, 이유가 오류 줄에 보인다.
   - 4xx이고 입력칸에 글이 있으면 `보내지 못함`(`보내지 못함 · 눌러서 입력칸으로 되돌리기`, 설명에 이유) 말풍선으로 남는다. 보내기는 막지 않는다.
     - 그 말풍선을 누르면 입력칸이 빌 때만 되돌리고, 아니면 "먼저 보내거나 비운 뒤" 안내를 보인다.
     - 거절된 A가 남은 채 B를 보내 수용되거나 또 거절돼도, A의 글·첨부는 그대로 남아 따로 되돌릴 수 있다.
   - 새 controller에서도 각 요청의 기록이 보낸 순서대로 돌아온다. 보내는 중·미확인은 ⚠, 거절은 보내지 못함이며, 입력칸 작성값도 그대로다.
8. **입력창 위**: 상태 줄·안내·짝 버튼이 없다.
   - 결정 카드 대기 중에는 placeholder가 `결정 카드에 먼저 답하세요`이고 입력·첨부·보내기가 잠긴다.
   - 수정 중에는 입력 상자 안에 ✕가 있다.
9. **입력 줄**: `[+] [입력칸 … 모델 버튼] [보내기/중지]` 한 줄이다.
   - 여러 줄이면 세 버튼이 맨 아래 줄에 붙는다.
   - 설정 줄은 없다. 새 대화일 때만 입력 줄 위에 프로젝트 줄이 있다.
   - 누적 사용량은 지금 자리다.
10. **모델 버튼**:
    - 둘레가 컨텍스트 점유율만큼 찬다. 75% 이상은 경고, 90% 이상은 위험이고, 측정이 없으면 빈 원이다.
    - 접근 이름은 `모델 <provider/model> · 추론 <강도> · 컨텍스트 <값>[ · <비율>]`이다.
    - PC 선택창은 버튼 위(자리가 없으면 아래)에 뜨고, 컨텍스트 → 추론 → Fast → 검색 → 목록 순서다.
    - ArrowDown으로 열면 검색칸에 포커스가 간다. 강도·Fast는 즉시 저장하고 창은 열린 채다. 모델 선택·Esc로 닫으면 버튼으로 포커스가 돌아온다.
11. **휴대폰 패널**:
    - 터치에서 모델 버튼을 누르면 키보드가 내려가고, 같은 내용의 패널이 아래에 붙는다. 높이는 직전 키보드 높이(없으면 40%)이고, 입력 줄은 그 위에 남는다.
    - 입력칸을 누르면 패널이 닫히고 키보드가 돌아온다. 버튼 재누름·Esc는 패널만 닫는다.
    - 모델을 고르면 저장 뒤 닫고, 키보드는 올리지 않는다.
12. **목록 행**: 두 줄이다.
    - 첫 줄: 첫 글자 원(고정 색, 보조기기 숨김) · 제목 · 시각 · 상태 아이콘 · 안 읽은 수.
    - 둘째 줄: 미리보기(답이 없으면 `나: …`).
    - 그룹·더 보기·행 메뉴·Telegram 배지는 그대로다.
    - `GET /api/design` 행은 `preview`·`preview_mine`을 싣는다.
13. **UI 기준 문서**: UI/UX 원칙과 UI 표준에 이 화면과 부딪히는 문장이 남지 않는다.

**확인 방법.**
- **리뷰 전 필수**(구현자·attempt worktree·후보 gate): 각 Task의 완료 조건 테스트를 gate 전체 테스트로 돌린다. 폭·px·색·배치는 DESIGN §3.3에 따라 자동 단언하지 않는다. 결과 13은 리뷰가 문서 diff로 본다.
- **착륙 뒤 화면 검수**(운영자, [REVIEW-PROTOCOL §8](../core/REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자)):
  - 새 UI 판본을 headless Chromium/Edge로 찍는다. 1440×900, 1024×768(초안 열림), 760×800, 390×844를 라이트·다크로 찍는다.
  - 장면: 긴 표·그림·코드 답, 작업 기록·승인·결정 카드, 대기·끼어들기 글(hover), 보내는 중·⚠·보내지 못함(여러 개), 중지 정리 중, 프로젝트 줄, 모델 선택창, 75%·90% 게이지, 미리보기 목록, Telegram 대화.
  - 기준: [UI 디자인 표준 §9](../core/ui-design-standard.md)와 [UI/UX 원칙 '검수할 때'](../core/uiux-principles.md). 확인한 것과 못 한 것을 나눈다.
  - 결과는 `.theora/evidence/chat-bubbles/`에 남기고 사용자에게 보낸다.
- **착륙 뒤 실기기 확인**(사람 확인 대상: 사용자, Android Chrome과 iPhone Safari 또는 설치 앱):
  - 확인할 것: 키보드 → 모델 패널 → 입력칸 누름 → 키보드 전환, 패널 높이, 대기 글 누름 펼침.
  - 녹화나 캡처를 같은 폴더에 남긴다.

## 1. 빈틈

1. **답에 말풍선이 없다**: 내 글만 말풍선이다(`cmd/theora/console/console.css.d/38-design.css:63-65`, `cmd/theora/console/design.js.d/00-templates.js:95`).
   - 답은 프로필 머리를 단 넓은 본문이다(`00-templates.js:150`, `38-design.css:66`, DESIGN §20.9 `20-design-chat.md:243` 끝).
   - 읽는 글 최대 폭은 760이다(UI 표준 `ui-design-standard.md:118`).
2. **시각·메타가 말풍선 밖에 있다**:
   - 내 글 시각은 말풍선 아래 줄이다(`00-templates.js:95`).
   - 답 메타는 답 아래 줄이다(`00-templates.js:148-149`, `38-design.css:68`, §20.9 `:274`).
   - 턴 메타 펼침은 1000px 미만에서만 있다(`design.js.d/14-draw.js:175-179`, §20.9 `:247`).
3. **카드가 본문에 섞여 있다**: 작업 기록·승인·결정 카드가 답 본문과 같은 흐름에 붙는다(`00-templates.js:150`).
4. **말풍선 색이 하나뿐이다**: 색 부분은 `chat-message` 하나다(`01-parts.css:170`, `theme.js:62`·`:233`).
5. **상태를 글자로 붙인다**:
   - 턴 상태 글자(`design.js.d/26-files.js:93-96`).
   - 답한 카드의 `결정 카드에 답함`(`00-templates.js:117`).
6. **대기 글 버튼이 제한적이다**: 버튼은 queued에만 늘 보이고(`00-templates.js:95`), steer에는 되돌리기·수정·취소가 없다.
7. **서버가 queued만 고친다**: 수정·취소는 queued만 받는다(`core/store/design_delivery.go:98-109`, §20.1 `:19`, §20.10 `:296-297`).
   - steer→queued는 대기열 멈춤에서만 일어난다(`core/store/design_stops.go:57-63`).
   - 승격은 `design_delivery.go:384-395`다.
8. **중지가 대기열을 멈춘다**: `design_stops.go:38`, §20.7 `:205`. 멈춘 대화의 전송은 steer다(`design.js.d/30-send.js:75`).
   - 실패 경로의 멈춤은 유지한다(`core/engine/designer.go:416`, `core/store/design_chats.go:284`).
9. **취소 글이 그려진다**: `thread`가 모든 턴을 그린다(`00-templates.js:95`·`:150`). 문맥에는 완료 턴만 들어간다(§20.1 `:9`, §20.4 `:124`).
10. **입력창 위에 상태 줄이 있다**: 짝 버튼(`00-templates.js:37-38`, `30-send.js:22-23`)과 안내 문구(`30-send.js:24`·`:34-37`·`:46-47`), §20.9 `:243`.
11. **미확인 전송이 입력칸 글과 문구로만 남는다**(`30-send.js:84-102`, §20.9 `:268`).
    - 재확인 기억은 단일 메모리 `e.retry`라 새로고침하면 사라진다(`30-send.js:85`).
    - `acceptedCompose`는 같은 내용이면 지운다(`design.js.d/10-compose.js:77-115`, 열린 입력칸 `:85-86`·메모리 `:95-96`·IndexedDB `:104-110`). 그래서 보낼 때 입력칸을 먼저 비우면 다음 작성값을 지운다.
    - 작성 키는 대화마다 하나다(`10-compose.js:5-6`). 같은 대화의 여러 미처리 요청을 담을 자리가 없다.
12. **입력 줄 배치가 다르다**: 첨부·보내기·중지가 입력 상자 안에 있다(`00-templates.js:39`).
    - 설정 줄에 프로젝트·컨텍스트·Fast·모델이 있다(`00-templates.js:40-43`, §20.9 `:243`·`:276`).
    - UI 표준 `ui-design-standard.md:193`·`:196`·`:321`·`:324-325`도 이 배치다.
13. **선택창이 나뉘어 있다**: 모델 선택창은 추론·검색·목록뿐이다(`00-templates.js:43`). Fast는 설정 줄(`:29`), 컨텍스트 설명은 막대(§20.9 `:278`)에 있다.
    - 휴대폰은 모델 도구를 펼침으로 접는다(§20.9 `:247`).
14. **키보드 자리 패널이 없다**: 셸은 가시 영역 값만 CSS 변수로 둔다(`console.js.d/20-viewport.js:3-12`).
15. **목록 행에 시각·미리보기가 없다**(`00-templates.js:46-53`·`:62`, §20.9 `:235`). 서버 행에도 미리보기가 없다(`cmd/theora/console_design.go:82`, `core/store/design_chats.go:401-407`, §20.10 `:288`).
16. **수정 중 표시가 상태 줄에 있다**: 안내와 `수정 닫기` 글자 버튼이다(`26-files.js:107-125`, `00-templates.js:37`, `30-send.js:24-25`).
17. **공통 UI 기준과 부딪힌다**:
    - UI/UX 원칙(`docs/core/uiux-principles.md`): `:24` 목록 행·설정 줄 한 줄, `:97` 상대 시간, `:113`·`:229` 전달 시점 짝 버튼, `:125` 터치 행 동작 상시 표시, `:195` 점+라벨, `:229` 작성창 아래 모델 줄, `:115`·`:234` 모델 펼침.
    - UI 표준(`docs/core/ui-design-standard.md`): `:15` 점과 라벨, `:197` 한 줄 틀, `:269` 목록 날짜 금지·휴대폰 한 줄, `:517` 틀 줄바꿈 금지, `:343`·`:350`·`:356` 설정 줄 모델·하단 프로젝트 버튼.

## 2. 대기·끼어들기·중지 (저장소·HTTP)

- **hold**: `changeDesignQueue`에 `hold`를 더한다.
  - 미실행(`run_id IS NULL`, 답·오류 없음) `steer`를 `queued`로 바꾸고 `edit_version`을 올린다.
  - 같은 직전 version의 재요청은 현재 결과를 준다(`designQueueRepeated`).
  - queued·ready·running이나 실행에 묶인 대상은 `ErrDesignQueueChanged`이고, 행을 바꾸지 않는다.
  - `Store.HoldDesignQueue(ctx, chat, turn, version, at)`이다.
- **edit·cancel 확장**: `checkDesignQueue`가 edit·cancel에서 미실행 `steer`도 받는다.
  - edit는 전달 상태를 유지한다.
  - 경계 판정(`designSteerQuery`)은 매번 다시 읽으므로, 되돌린 글은 끼어들지 않고 고친 글은 고친 내용으로 claim된다.
- **중지**: `StopDesignTurn`에서 `pauseDesignQueue` 호출을 뺀다.
  - 정지 표식·run 정리 대기(`design_delivery.go:243-250`)는 그대로이고, 정리 뒤 dispatch 우선순위대로 다음 글이 간다.
  - 실패 경로 멈춤은 그대로다.
- **HTTP**: `POST /design/queue/hold` `{chat, turn, edit_version}`이다. cancel/now와 같은 해석·응답이고(409·400·404), 쓰기 경로 목록(`console_write.go:100`·`:208`)에 더하며, 엔진을 깨운다.
- **DESIGN**: §20.1 `:19`·`:31`, §20.7 `:205`, §20.10 `:296-297`·`:301`.

## 3. 목록 미리보기 (저장소·HTTP)

- **저장소**: `designChatColumns`에 마지막 비취소 턴(id 내림차순 첫 행)의 원료 한 열을 더한다.
  - 원료는 답(없으면 오류, 그것도 없으면 사용자 글)의 앞 1,000자와 내 글 표식이다.
  - `DesignChat.Preview`·`PreviewMine`을 같은 질의 snapshot에서 읽는다.
- **다듬기**: `console_design.go`가 한 줄로 만든다.
  - 첫 비어 있지 않은 줄을 쓰고, 코드 블록 시작 줄은 건너뛴다.
  - 줄머리 `#`·`>`·목록·번호 표시와 `*`·`_`·`` ` ``를 지우고 공백을 접는다.
  - 80 rune을 넘으면 80 rune + `…`다.
  - 결과는 `preview`·`preview_mine`이다.
- **DESIGN**: §20.10 `:288`.

## 4. 목록 행

- **링크 구성**: `chatGroup`의 링크 안을 두 줄로 바꾼다.
  - 첫 줄: `span.design-chat-initial`(`aria-hidden`, `data-tone` 0–5) · 제목 · `<time>` · 상태 아이콘 · 숫자 배지.
  - 둘째 줄: 미리보기 `small`이며, `preview_mine`이면 `나: `를 앞에 붙인다.
- **원 색**: `data-tone`은 `(project,chat)` 고정 해시의 6 나머지다. 색은 `oklch(from var(--p-chat-initial-bg) l c calc(h + tone*60))`, 글자는 `--on-accent`이며 §3.9를 따른다.
- **시각**: `updated_at`을 §0 규칙으로 쓰고, 전체 시각을 `title`과 포커스·터치로 볼 수 있게 한다.
- **크기**: 행 높이 48 이하, 터치 44 이상이다. 휴대폰도 같은 두 줄이고 각 줄은 말줄임한다.
- **그대로 둘 것**: 행 메뉴·접기·더 보기·뒤로 버튼은 바꾸지 않는다.
- **테마**: 부분 `chat-initial`(기본 `--accent`)을 부분 표·샘플·기본값에 더한다.
- **DESIGN·기준 문서**:
  - §20.9 `:235`.
  - UI 표준: §5.1에 대화 목록 행을 적고, §5.2 `:269`를 고치고, §3.7 `:197`·§10 `:517`에 "대화 목록 행은 두 줄 틀(48 이하)" 예외를 적는다.
  - UI/UX 원칙: `:24`에 같은 예외, `:97`에 대화 목록 절대 시각을 적는다.

## 5. 말풍선 본문과 카드

- **구조**: `thread`·`turnRequest`를 바꾼다.
  - 내 턴: `.design-user > .design-bubble.mine`(글·첨부·`.design-bubble-meta`).
  - 답 턴: `.design-answer > (사진) + .design-answer-column`.
  - 답 열 안 순서: `.design-bubble.theirs`(본문/오류·답 후보·`다른 프로젝트로 보내기`·메타) → 작업 기록 카드 `.design-turn-card[data-progress]` → 승인 카드 → 결정 카드.
  - 답이 없으면 말풍선 없이 카드만 둔다. 시스템 줄은 그대로다.
- **작업 기록 카드**: §20.8의 진행 줄·`drawLogRun`·펼침·따라가기·스크롤 기억을 그대로 담고, 카드 틀(1px `--line`, `--r-lg`)만 더한다.
- **사진**: 689px 이상에서만 답 열 왼쪽 위에 28px로 둔다(`assistantIdentity`, alt=이름). 답 머리 이름 줄은 없앤다.
- **폭**: 689px 이상은 85%, 미만은 내 글 85%·답 95%다. 824px 칸·여백은 그대로이고, 표·그림·코드는 말풍선 안에서 `overflow-x:auto`다.
- **메타**: 답 시각은 `button`(`aria-expanded`)이다.
  - `turn:<id>` 펼침이 모델·소요·토큰을 시각 위에 펼친다.
  - 기존 펼침 Set·포커스 이어받기·정리(`14-draw.js:175-197`)를 쓰되, 폭과 무관하게 적용한다.
  - 내 시각은 펼침 없는 `time`이다.
- **색**:
  - `chat-message`는 이름을 `내 말풍선`으로 바꾸고, 기본값은 `--accent`를 엷게 섞는다.
  - `chat-answer`는 기본 `--bg-sub`다.
  - 테마 부분 표·샘플·기본값을 고치고, 대비는 §3.9를 따른다.
- **DESIGN·기준 문서**: §20.8 `:211`, §20.9 `:243` 끝·`:247`·`:266`·`:274`, UI 표준 §5 `대화 말풍선` 항·§3.3 `:118`·§5.7 `:326-327`.

## 6. 대기 글 동작과 상태 표시

- **상태 아이콘**: `paintQueue`는 글자 대신 아이콘 하나를 둔다.
  - ready·running이고 반영 전이면 spinner(`반영 중`), 반영·done·steered면 ✓✓(`반영됨`), queued·steer는 없음이다.
  - `role="img"`·`aria-label`·`title`을 두고, 포커스·터치로도 이름을 읽을 수 있다. 움직임 줄이기에서는 멈춘다.
  - ✓✓는 `V.icons`에 더한다.
  - 답한 결정 카드 메타도 같은 아이콘을 쓰고, `결정 카드에 답함`은 지운다.
- **버튼 줄**: queued·steer 말풍선 아래 `.design-queue-actions`에 테두리 없는 §5.5 글자 버튼을 둔다.
  - queued: `끼어들기`(now)·`수정`·`취소`.
  - steer: `끼어들기 취소`(hold)·`수정`·`취소`.
  - `queue_paused`이거나 응답 중이 아닌 queued는 첫 버튼이 `지금 보내기`이고, 줄을 늘 보인다.
  - `queueAction`이 hold도 보낸다. 잠금 조건은 그대로다.
- **보이기**:
  - 정밀 포인터: 그 턴의 `:hover`·`:focus-within`에서 보인다(opacity만 바꾸고 Tab으로 닿는다).
  - 터치: 말풍선이 `button`(`aria-expanded`, `대기 메시지 동작`)이다. 누름·Enter·Space로 펼치고 다른 곳·Esc로 접는다. 다시 그려도 남는다.
- **취소 글**: `cancelled` 턴은 그리지 않고, 날짜 구분선에서도 뺀다.
- **입력창 위 줄 제거**: `#design-timing`·`#design-delivery-note`와 그 그리기를 지운다.
  - 응답 중 전송은 `mode:queue`이고, 멈춘 대화는 steer다.
  - 결정 카드 잠금은 placeholder로 알린다.
  - 수정 중에는 입력 상자 안 ✕(`#design-edit-cancel`)와 대상 말풍선 `data-editing`을 둔다.
- **중지 버튼**:
  - 정리 중에는 spinner·`disabled`·`aria-busy`·`생성 정리 중`이다.
  - 첫 Esc는 1초 강조 class와 숨긴 status를 쓰고, 셈 규칙은 그대로다.
- **DESIGN·기준 문서**:
  - §20.9 `:243`.
  - UI 표준: §2 `:15`·§5.3(말풍선 상태는 아이콘 + 접근 이름 예외), §5.5·§5.7·§7.
  - UI/UX 원칙: `:113`(끼어들기 토글로), `:125`(대기 말풍선 터치 예외), `:195`(아이콘 예외), `:229` 전달 시점 문장 삭제.

## 7. 보내는 중 말풍선과 결과 처리

- **보내기 기록**: 기존 IndexedDB `theora-design`의 `compose` 저장소에, 작성값과 다른 키 `send:<작성 키>:<request_id>`로 요청마다 하나씩 둔다.
  - 값은 `{state:'sending'|'uncertain'|'rejected', source, chat, payload(request_id 포함), files(이름 붙은 Blob), reason, at}`이고, `at`은 보낸 시각(말풍선 순서)이다.
  - 한 대화에 여러 기록이 함께 있을 수 있다.
  - 대화의 기록은 `send:<작성 키>:` 접두 키 범위(IDBKeyRange)로 모두 읽는다.
  - 수용·되돌리기·삭제는 그 요청의 키 하나만 지운다.
  - 화면의 메모리도 단일 `e.retry` 대신 request_id별 Map이다.
- **보낼 때**: `send`가 payload·request_id를 만든 뒤, 입력칸 글과 `files`를 그 요청의 기록으로 옮긴다.
  - 입력칸은 비우고, `files`는 새 빈 배열이며, 작성값 저장을 갱신한다.
  - `data-local` 말풍선(글·첨부 미리보기·spinner)을 `at` 순서로 그린다.
  - 그 뒤 작성값은 새 것이다. 보낸 요청은 그것을 읽거나 지우지 않는다.
  - 대기 글 수정(`/design/queue/edit`) 전송은 기록·말풍선 없이 기존 경로를 쓴다.
- **200**: 그 요청의 기록만 지우고 서버 턴으로 바꾼다.
  - 일반 전송에서는 `acceptedCompose`의 내용 비교 정리(`10-compose.js:85-86`·`:95-96`·`:104-110`)를 쓰지 않는다.
  - 새 대화(chat 0): 보낸 editor가 아직 그 새 대화를 보면 출처를 그 요청의 것으로 하고, 지금 작성값 전체와 남은 다른 기록을 새 id 키로 옮긴다. 떠났으면 키 `0`의 작성값은 옮기거나 지우지 않는다.
  - 비활성 editor·다른 출처의 작성값(`pendingFiles`·저장값)은 내용 비교로 지우지 않는다.
- **미확인(5xx·연결 오류)**: 그 기록을 `uncertain`으로 바꾸고 ⚠ 버튼을 둔다.
  - ⚠는 기록의 출처·request_id·payload로 다시 보낸다.
  - 그 대화에 uncertain 기록이 하나라도 있으면 보내기는 비활성이다(`앞 메시지의 전송 결과를 먼저 확인하세요`).
- **확정 거절(4xx)**:
  - 작성값이 비어 있으면: 그 기록의 글·첨부를 작성값으로 되돌리고, 기록·말풍선을 지운다. 이유는 `#design-error`에 보인다.
  - 작성값이 있으면: 그 기록을 `rejected`(reason)로 바꾸고 `alert` 아이콘의 `보내지 못함` 말풍선으로 남긴다. 보내기는 막지 않는다.
  - rejected 말풍선은 여러 개일 수 있다. 각각 누르면 작성값이 빌 때만 그 기록 하나를 되돌린다. 아니면 `작성 중인 메시지와 첨부를 먼저 보내거나 비운 뒤 되돌리세요`를 보인다.
  - 되돌린 뒤 다시 보내면 새 request_id다. 출처 변경 규칙도 같다.
  - 다른 요청의 수용·거절·삭제는 rejected 기록에 손대지 않는다.
- **새 controller**: 상세를 읽은 뒤 그 대화의 기록을 모두 읽어 `at` 순서로 둔다.
  - 상세에 같은 request_id 턴이 있는 기록은 지운다.
  - sending·uncertain은 ⚠, rejected는 보내지 못함으로 그린다.
  - 작성값은 따로 복원된다.
- **DESIGN**: §20.9 `:268`을 이 소유권·요청별 기록·세 상태 규칙으로 다시 쓴다.

## 8. 입력 줄과 모델 버튼

- **템플릿**: `composer`는 다음 순서다.
  - `#design-project-line`(새 대화일 때만, 기존 `#design-project-pick`)
  - `#design-files`
  - `.design-compose-row`: `#design-attach`(원, 밖) · `.design-compose`(textarea·`#design-model`) · `#design-send`/`#design-stop`(원, 밖)
  - `#design-tools`·설정 줄 `#design-context`는 없앤다.
- **게이지**: 컨텍스트 계산(§20.9 `:276-278` 규칙 그대로)을 모델 버튼의 `data-used`·`--used`·`warning`/`critical`로 받아 `conic-gradient` 고리로 그린다.
  - 접근 이름은 결과 10의 문구이고, `title`은 `provider / model`이다.
  - 같은 값이면 노드를 다시 쓰지 않는다.
- **선택창**: `#design-model-menu`에 `.design-menu-context`(값·비율·기존 툴팁 문장), 추론 묶음, `#design-fast`(즉시 저장, 열린 채), 검색·목록을 담는다.
  - 배치는 `V.placeSurface`(위 우선)다. 키보드·포커스·재배치 규칙(§20.9 `:251`·`:262`·`:264`)은 그대로다.
- **정리**: `model` 펼침은 없애고, `usage:`는 그대로 둔다. 높이 배분(§20.9 `:249`)에서 설정 줄을 지운다.
- **DESIGN·기준 문서**:
  - §20.9 `:243`(설정 줄)·`:247`·`:249`·`:251`·`:276`·`:278`.
  - UI 표준: §5.7 `:321`·`:324-328`, §3.7 `:193`·`:196`·`:197`, §5.9 `:343`, §5.10 `:350`·`:356`.
  - UI/UX 원칙: `:229`, `:24`의 설정 줄, `:115`·`:234`.

## 9. 휴대폰 모델 패널

- **열림**: 터치 배치에서 모델 버튼은 `#design-model-menu`를 `data-docked` 모드로 연다.
  - 위치는 가시 영역 아래(`--view-height`·`--view-top`)다.
  - `--panel-height`는 textarea 포커스 중 `innerHeight − visualViewport.height`(>0)이고, 아니면 직전 값, 그것도 없으면 가시 영역의 40%다.
  - 입력부 `padding-bottom`으로 입력 줄을 패널 위에 둔다.
- **순서**: 높이 재기 → textarea blur → 열기 순서다. 검색칸에는 포커스를 주지 않는다.
- **닫기**:
  - textarea 누름·focus: 닫고 키보드는 브라우저가 올린다.
  - 버튼 재누름·Esc: 닫고 포커스를 버튼에 둔다.
  - 모델 고르기: 저장 뒤 닫고, 포커스를 버튼에 두며, textarea에는 주지 않는다.
  - 입력부가 숨으면 닫는다.
- **셸**: viewport 변화는 위치만 다시 맞추고, 검색어·활성 옵션·작성값은 그대로다. 셸의 `--view-*`는 바꾸지 않는다.
- **DESIGN·기준 문서**: §20.9 `:264` 뒤 문단, UI 표준 §5.10, UI/UX 원칙 원칙 13.

## 10. 하지 않는 것

1. 도착한 글의 수정·되돌려 다시 생성하기.
2. Markdown 그리기, 텔레그램 봇 메시지 모양, 프로젝트 그룹·더 보기·행 메뉴 규칙.
3. 실패 경로의 대기열 멈춤과 해제 규칙.
4. 연속 말풍선 묶음.
5. 대화 머리·초안 패널·결정/승인 카드 안쪽, 누적 사용량 위치.
6. 휴대폰 뒤로 가기로 패널 닫기(history 없음), 길게 누르기 메뉴.
7. `queue_paused` 열 제거.

## 11. Task

1. **`queue-hold` — 끼어들기를 대기열로 되돌리고 중지가 대기열을 멈추지 않게 한다** (~120) — DESIGN §3(특히 §3.2·§3.3), §5, §20.1, §20.3, §20.7, §20.10. 빈틈: 7, 8.
   - 완료 조건 테스트:
     - `TestDesignQueue` scenario `DesignQueueHoldSteer`:
       - 열린 run이 있는 대화의 미실행 steer를 hold하면 queued·edit_version+1이 된다. 같은 직전 version의 재요청은 현재 행을 준다.
       - queued·ready·run에 묶인 대상의 hold는 `ErrDesignQueueChanged`이고, 행은 그대로다.
       - 미실행 steer의 edit는 글·첨부·snapshot을 바꾸고 steer로 남는다. cancel은 cancelled가 된다.
       - `StopDesignTurn` 뒤 `queue_paused`=0이고, queued·steer는 그대로다. 정리 뒤 claim 후보는 steer → queued 순서다.
       - `PauseDesignQueue` 뒤는 지금처럼 `queue_paused`=1이고 steer→queued다.
     - `TestConsoleDesign`:
       - `ConsoleDesignSend` 표의 `/design/queue/hold` 줄: 200 `{chat,turn,input}`(queued), 묶인 대상 409, 미지 필드 400, 없는 대화 404.
       - `ConsoleDesignStop`: 정지 200 뒤 `queue_paused` false, 대기 입력 delivery 그대로.
   - 변경 허용 경로: `core/store/design_delivery.go`, `core/store/design_stops.go`, `cmd/theora/console_design_delivery.go`, `cmd/theora/console_write.go`, `core/store/contract_design_queue_test.go`, `cmd/theora/console_design_contract_test.go`, `cmd/theora/console_design_stop_contract_test.go`, `docs/core/design/20-design-chat.md`, `docs/core/TESTS.md`.
   - touches: `core/store/design_delivery.go`, `core/store/design_stops.go`, `cmd/theora/console_design_delivery.go`, `cmd/theora/console_write.go`, `docs/core/design/20-design-chat.md`, `docs/core/TESTS.md`.
   - deps: 없음.
   - DESIGN 고칠 곳: §20.1 `:19`·`:31`, §20.7 `:205`, §20.10 `:296-297`·`:301`, TESTS.md DesignQueue·ConsoleDesign.
   - brief:
     - 왜: 끼어들기를 되돌리거나 고칠 길이 없고, 중지가 대기 글까지 멈춘다.
     - 무엇을: 미실행 끼어들기의 되돌리기·수정·취소를 허용하고, 중지는 그 답만 멈춘다.
     - 어떻게: 기존 CAS 경로에 hold를 더하고, 정지 transaction에서 멈춤만 뺀다.

2. **`chat-preview` — 대화 목록 응답에 마지막 메시지 미리보기를 싣는다** (~90) — DESIGN §3(특히 §3.3), §5, §20.1, §20.10. 빈틈: 15(서버).
   - 완료 조건 테스트: `TestConsoleDesign` case `ConsoleDesignListPreview`. `GET /api/design` 행에서 다음을 본다.
     - 마지막 답 `# 제목\n\n본문`이면 `preview`는 `제목`, `preview_mine`은 false다.
     - 답 없는 대기 글이면 첫 줄이고 true다.
     - 마지막이 취소면 그 앞 턴이 기준이다.
     - 오류는 오류 문구이고 false다.
     - 81 rune 이상은 80 rune + `…`다.
     - 턴이 없으면 빈 문자열이다.
     - 외부 출처도 같은 규칙이다.
   - 변경 허용 경로: `core/store/design_chats.go`, `cmd/theora/console_design.go`, `cmd/theora/console_design_contract_test.go`, `cmd/theora/contracts_test.go`, `docs/core/design/20-design-chat.md`, `docs/core/TESTS.md`.
   - touches: `core/store/design_chats.go`, `cmd/theora/console_design.go`, `docs/core/design/20-design-chat.md`, `docs/core/TESTS.md`.
   - deps: 없음.
   - DESIGN 고칠 곳: §20.10 `:288`, TESTS.md ConsoleDesign.
   - brief:
     - 왜: 목록이 제목만 보여 대화를 구별하기 어렵다.
     - 무엇을: 행마다 마지막 메시지 한 줄과 내 글 여부를 준다.
     - 어떻게: 목록 질의 snapshot에 원료 열을 더하고, 콘솔 행 변환에서 다듬는다.

3. **`list-rows` — 대화 목록 행을 미리보기 두 줄 행으로 바꾼다** (~140) — DESIGN §3(특히 §3.3), §14, §18.4, §18.9, §20.9. UI 디자인 표준 §3.7·§3.9·§5.1·§5.2·§5.3·§9·§10, UI/UX 원칙(원칙 1·6·14), REVIEW-PROTOCOL §8. 빈틈: 4(첫 글자 원), 15(화면), 17(목록 문장).
   - 완료 조건 테스트:
     - `TestConsoleNavigation`(`console_route_design_groups_test.mjs`):
       - 행 링크 안에 보조기기에 숨긴 첫 글자 원(없는 제목은 `새`), 제목, `updated_at`의 `<time>`(오늘 HH:MM·올해 MM-DD·그 밖 YYYY-MM-DD, title 전체 시각), 미리보기가 있다.
       - `preview_mine`이면 `나: `로 시작한다.
       - 상태 아이콘·숫자·Telegram 배지·더 보기·접기 단언은 그대로 통과한다.
       - 다시 그려도 `data-tone`이 같다.
       - "날짜를 그리지 않는다" 단언은 이 계약으로 바꾼다.
     - `TestConsoleTheme`: 새 부분 `chat-initial`이 부분 표·샘플·기본값 계약을 통과한다.
   - 변경 허용 경로: `cmd/theora/console/design.js.d/00-templates.js`, `cmd/theora/console/console.css.d/38-design.css`, `cmd/theora/console/console.css.d/01-parts.css`, `cmd/theora/console/theme.js`, `core/lang/en/chat.json`, `core/lang/ja/chat.json`, `core/lang/zh-Hans/chat.json`, `core/lang/zh-Hant/chat.json`, `core/lang/en/theme.json`, `core/lang/ja/theme.json`, `core/lang/zh-Hans/theme.json`, `core/lang/zh-Hant/theme.json`, `cmd/theora/console_route_design_groups_test.mjs`, `cmd/theora/console_theme_test.mjs`, `docs/core/design/20-design-chat.md`, `docs/core/ui-design-standard.md`, `docs/core/uiux-principles.md`, `docs/core/TESTS.md`.
   - touches: `cmd/theora/console/design.js.d/00-templates.js`, `cmd/theora/console/console.css.d/38-design.css`, `cmd/theora/console/console.css.d/01-parts.css`, `cmd/theora/console/theme.js`, `core/lang/en/chat.json`, `core/lang/ja/chat.json`, `core/lang/zh-Hans/chat.json`, `core/lang/zh-Hant/chat.json`, `core/lang/en/theme.json`, `core/lang/ja/theme.json`, `core/lang/zh-Hans/theme.json`, `core/lang/zh-Hant/theme.json`, `docs/core/design/20-design-chat.md`, `docs/core/ui-design-standard.md`, `docs/core/uiux-principles.md`, `docs/core/TESTS.md`.
   - deps: `chat-preview`.
   - DESIGN·기준 문서 고칠 곳: §20.9 `:235`, UI 표준 §3.7 `:197`·§5.1·§5.2 `:269`·§10 `:517`, UI/UX 원칙 `:24`·`:97`, TESTS.md ConsoleNavigation·ConsoleTheme.
   - brief:
     - 왜: 행이 제목·배지뿐이고, 기준 문서는 목록 한 줄·상대 시간을 정한다.
     - 무엇을: 미리보기 두 줄 행과 대화 목록 기준 문장을 만든다.
     - 어떻게: `chatGroup`, 서버 `preview`·`updated_at`, 테마 부분 표를 쓴다.

4. **`bubble-thread` — 대화 본문을 양쪽 말풍선과 아래 카드로 바꾼다** (~260) — DESIGN §3(특히 §3.3), §14, §18.4, §18.9, §20.8, §20.9. UI 디자인 표준 §3.3·§3.7·§3.9·§5·§9, UI/UX 원칙, REVIEW-PROTOCOL §8. 빈틈: 1, 2, 3, 4(답 말풍선).
   - 완료 조건 테스트:
     - `TestConsoleChat`(`console_chat_test.mjs`):
       - 내 글·답이 각자 `.design-bubble` 안에 글과 `<time>`을 담는다.
       - 답 시각 버튼 누름·Enter는 `aria-expanded` true와 모델·소요·토큰을 보이고, 다시 누르면 접는다. 1440·390에서 같고, 쓰기를 보내지 않는다.
       - 재그리기·폭 전환 뒤에도 펼침·포커스가 남는다.
       - `data-progress` 카드는 답 말풍선 밖 다음 형제이고, 승인·결정 카드가 그 뒤에 온다.
       - 답 없는 진행 턴은 카드만 있다.
       - 기존 진행 줄·카드·승인 단언은 통과한다.
     - `TestConsoleTheme`: `chat-answer`와 이름을 바꾼 `chat-message`가 계약을 통과한다.
   - 변경 허용 경로: `cmd/theora/console/design.js.d/00-templates.js`, `cmd/theora/console/design.js.d/14-draw.js`, `cmd/theora/console/design.js.d/20-progress.js`, `cmd/theora/console/views.js.d/40-assistant.js`, `cmd/theora/console/console.css.d/38-design.css`, `cmd/theora/console/console.css.d/01-parts.css`, `cmd/theora/console/theme.js`, `core/lang/en/chat.json`, `core/lang/ja/chat.json`, `core/lang/zh-Hans/chat.json`, `core/lang/zh-Hant/chat.json`, `core/lang/en/theme.json`, `core/lang/ja/theme.json`, `core/lang/zh-Hans/theme.json`, `core/lang/zh-Hant/theme.json`, `cmd/theora/console_chat_test.mjs`, `cmd/theora/console_theme_test.mjs`, `docs/core/design/20-design-chat.md`, `docs/core/ui-design-standard.md`, `docs/core/TESTS.md`.
   - touches: `cmd/theora/console/design.js.d/00-templates.js`, `cmd/theora/console/design.js.d/14-draw.js`, `cmd/theora/console/views.js.d/40-assistant.js`, `cmd/theora/console/console.css.d/38-design.css`, `cmd/theora/console/console.css.d/01-parts.css`, `cmd/theora/console/theme.js`, `core/lang/en/chat.json`, `core/lang/ja/chat.json`, `core/lang/zh-Hans/chat.json`, `core/lang/zh-Hant/chat.json`, `core/lang/en/theme.json`, `core/lang/ja/theme.json`, `core/lang/zh-Hans/theme.json`, `core/lang/zh-Hant/theme.json`, `docs/core/design/20-design-chat.md`, `docs/core/ui-design-standard.md`, `docs/core/TESTS.md`.
   - deps: `list-rows`.
   - DESIGN·기준 문서 고칠 곳: §20.8 `:211`, §20.9 `:243` 끝·`:247`·`:266`·`:274`, UI 표준 §3.3 `:118`·§5 대화 말풍선 항·§5.7 `:326-327`, TESTS.md ConsoleChat·ConsoleTheme.
   - brief:
     - 왜: 답에 말풍선이 없고, 시각·메타·카드가 섞여 흩어져 있다.
     - 무엇을: 양쪽 말풍선, 안쪽 시각, 펼치는 메타, 아래 카드를 만든다.
     - 어떻게: `thread` 템플릿·진행 줄·펼침 상태·테마 부분 표를 고친다.

5. **`queue-actions` — 상태 글자와 입력창 위 안내를 말풍선 아이콘·버튼으로 바꾼다** (~290) — DESIGN §3(특히 §3.3), §14, §18.4, §20.1, §20.7, §20.9. UI 디자인 표준 §2·§3.7·§5.3·§5.5·§5.7·§7·§9, UI/UX 원칙(원칙 5·7·10·12), REVIEW-PROTOCOL §8. 빈틈: 5, 6, 9, 10, 16, 17(상태·동작 문장).
   - 완료 조건 테스트: `TestConsoleChat`(`console_chat_test.mjs`)에서 다음을 본다.
     - 응답 중 전송은 `mode:queue`다.
     - `끼어들기`는 `/design/queue/now`에 `{chat,turn,edit_version}`을 보낸다. steer 뒤 같은 자리 `끼어들기 취소`는 `/design/queue/hold`를 보낸다.
     - 두 상태의 `수정`은 작성창 → `/design/queue/edit`다. ✕ `수정 닫기`는 작성값 규칙을 지킨다.
     - `취소`는 `/design/queue/cancel`을 보낸다. 응답 뒤와 새로고침 뒤 그 턴을 그리지 않는다.
     - 409는 다시 그린다.
     - 터치에서 말풍선 누름·Enter는 `aria-expanded` true와 버튼 줄을 보인다. 다른 곳·Esc로 접고, 다시 그려도 남는다.
     - `queue_paused`이면 `지금 보내기`가 펼침 없이 보인다.
     - 상태 아이콘 이름은 `반영 중`/`반영됨`이다. 대기·끼어들기 글에는 없고, 답한 결정 카드도 같다.
     - 정리 중 중지는 disabled·`aria-busy`·`생성 정리 중`이다.
     - 결정 카드 대기 placeholder와 잠금이 유지된다.
     - 첫 Esc의 숨긴 status `한 번 더 누르면 중지`와 기존 1초·반복·조합 규칙이 지켜진다.
   - 변경 허용 경로: `cmd/theora/console/design.js.d/00-templates.js`, `cmd/theora/console/design.js.d/14-draw.js`, `cmd/theora/console/design.js.d/26-files.js`, `cmd/theora/console/design.js.d/28-choice.js`, `cmd/theora/console/design.js.d/30-send.js`, `cmd/theora/console/views.js.d/04-icons.js`, `cmd/theora/console/console.css.d/38-design.css`, `core/lang/en/chat.json`, `core/lang/ja/chat.json`, `core/lang/zh-Hans/chat.json`, `core/lang/zh-Hant/chat.json`, `cmd/theora/console_chat_test.mjs`, `docs/core/design/20-design-chat.md`, `docs/core/ui-design-standard.md`, `docs/core/uiux-principles.md`, `docs/core/TESTS.md`.
   - touches: `cmd/theora/console/design.js.d/00-templates.js`, `cmd/theora/console/design.js.d/14-draw.js`, `cmd/theora/console/design.js.d/26-files.js`, `cmd/theora/console/design.js.d/30-send.js`, `cmd/theora/console/views.js.d/04-icons.js`, `cmd/theora/console/console.css.d/38-design.css`, `core/lang/en/chat.json`, `core/lang/ja/chat.json`, `core/lang/zh-Hans/chat.json`, `core/lang/zh-Hant/chat.json`, `docs/core/design/20-design-chat.md`, `docs/core/ui-design-standard.md`, `docs/core/uiux-principles.md`, `docs/core/TESTS.md`.
   - deps: `queue-hold`, `bubble-thread`.
   - DESIGN·기준 문서 고칠 곳: §20.9 `:243`, UI 표준 §2 `:15`·§5.3·§5.5·§5.7·§7, UI/UX 원칙 `:113`·`:125`·`:195`·`:229`(전달 시점), TESTS.md ConsoleChat.
   - brief:
     - 왜: 상태가 긴 글자이고, 입력창 위 안내·짝 버튼이 자리를 차지하며, 끼어들기를 되돌릴 수 없다.
     - 무엇을: 말풍선 아이콘과 아래 토글 버튼으로 바꾸고, 취소 글을 숨기며, 기준 문서를 맞춘다.
     - 어떻게: `paintQueue`·`queueAction`·`paintSend`와 hold 경로를 쓴다.

6. **`send-retry` — 보내는 중·미확인·거절을 요청별 말풍선으로 보인다** (~260) — DESIGN §3(특히 §3.3), §14, §20.1(request_id), §20.9. UI 디자인 표준 §5.3·§5.7·§9, UI/UX 원칙(원칙 5·10·11·14), REVIEW-PROTOCOL §8. 빈틈: 11.
   - 완료 조건 테스트: `TestConsoleChat`(`console_chat_test.mjs`)에서 다음을 본다.
     - **보낸 직후**: 수용 전 `data-local` 말풍선에 spinner가 있고, 입력칸이 비며, IndexedDB에 `send:<키>:<request_id>` 기록(sending)이 있다.
     - **새 작성값**: 수용 전 같은 글·첨부를 다시 써도 200 뒤 입력칸·작성값 저장에 남는다. 다른 대화로 떠난 뒤의 200에도 남고, 다른 출처 새 대화로 옮겨 쓴 키 0 작성값도 남는다.
     - **미확인**: 500·연결 오류면 ⚠가 보이고 보내기가 비활성이다. ⚠는 같은 request_id·payload·출처로 다시 보낸다.
     - **거절, 입력칸 빔**: 400이면 그 글·첨부가 입력칸으로 돌아오고, 이유가 보이며, 그 기록만 지워진다.
     - **거절, 입력칸에 글**: A가 400이고 입력칸에 B가 있으면 A는 rejected 말풍선으로 남고 보내기는 활성이다.
       - B를 보내 200이 되어도 A 기록과 말풍선이 남는다.
       - 이어 C를 쓴 채 다음 D가 400이면 A·D 두 rejected가 함께 남는다.
       - 각 말풍선은 입력칸이 비었을 때만 자기 글·첨부만 되돌리고, 아니면 "먼저 보내거나 비운 뒤" 오류를 보인다.
     - **새 controller**: 같은 IndexedDB의 새 controller가 다음을 지킨다.
       - 남은 rejected 기록을 모두 보낸 순서대로 그리고, 각각 따로 되돌린다. 재전송은 하지 않는다.
       - uncertain은 ⚠로 그리고 같은 request_id로 확인한다.
       - 작성값은 따로 남는다.
       - 상세에 같은 request_id 턴이 있으면 그 기록만 지운다.
     - **기존 단언**: "거절된 전송의 text·Blob은 새 controller에서도 남는다" 단언은 계속 통과한다.
   - 변경 허용 경로: `cmd/theora/console/design.js.d/10-compose.js`, `cmd/theora/console/design.js.d/14-draw.js`, `cmd/theora/console/design.js.d/26-files.js`, `cmd/theora/console/design.js.d/30-send.js`, `cmd/theora/console/design.js.d/00-templates.js`, `cmd/theora/console/console.css.d/38-design.css`, `core/lang/en/chat.json`, `core/lang/ja/chat.json`, `core/lang/zh-Hans/chat.json`, `core/lang/zh-Hant/chat.json`, `cmd/theora/console_chat_test.mjs`, `docs/core/design/20-design-chat.md`, `docs/core/ui-design-standard.md`, `docs/core/TESTS.md`.
   - touches: `cmd/theora/console/design.js.d/10-compose.js`, `cmd/theora/console/design.js.d/14-draw.js`, `cmd/theora/console/design.js.d/30-send.js`, `cmd/theora/console/design.js.d/00-templates.js`, `cmd/theora/console/console.css.d/38-design.css`, `core/lang/en/chat.json`, `core/lang/ja/chat.json`, `core/lang/zh-Hans/chat.json`, `core/lang/zh-Hant/chat.json`, `docs/core/design/20-design-chat.md`, `docs/core/ui-design-standard.md`, `docs/core/TESTS.md`.
   - deps: `queue-actions`.
   - DESIGN·기준 문서 고칠 곳: §20.9 `:268`, UI 표준 §5.7, TESTS.md ConsoleChat.
   - brief:
     - 왜: 미확인 전송이 입력칸 글로만 보이고 새로고침에 request_id를 잃는다. 입력칸을 먼저 비우면 내용 비교 정리가 새 글을 지우고, 대화당 기록 하나로는 거절된 글을 남긴 채 다음 글을 보낼 수 없다.
     - 무엇을: 보내는 순간 글·첨부를 그 요청의 기록으로 옮기고, 요청별로 수용·미확인·거절을 나누어 보존·복원한다.
     - 어떻게: 기존 `theora-design` 저장소에 request_id 키를 쓰고, 단일 `e.retry`를 요청별 Map으로 바꾸며, 내용 비교 정리를 그 요청 기록 삭제로 바꾼다.

7. **`compose-line` — 입력 줄을 [+][입력·모델][보내기]로 바꾼다** (~260) — DESIGN §3(특히 §3.3), §14, §18.4, §20.2, §20.9. UI 디자인 표준 §3.7·§5.4·§5.7·§5.8·§5.9·§5.10·§9, UI/UX 원칙(원칙 1·7·8·12·13·14), REVIEW-PROTOCOL §8. 빈틈: 12, 13, 17(입력 줄 문장).
   - 완료 조건 테스트:
     - `TestConsoleChat`:
       - ArrowDown 열림은 검색칸에 포커스를 준다.
       - 선택창 Fast·슬라이더는 `/design/model`을 한 번 보내고 창은 열린 채다.
       - Esc·모델 고르기는 닫고 버튼으로 포커스를 돌린다.
       - 선택창 컨텍스트 글이 값·비율·설명을 보인다.
       - 기존 배치 경계·viewport 단언은 통과한다.
     - `TestConsoleScreen`(`console_rows_test.mjs` 컨텍스트 단언 자리):
       - 모델 버튼에 `data-used`·`--used`가 있고, 75·90 경계의 `warning`·`critical`이 있다.
       - 접근 이름은 `모델 … · 추론 … · 컨텍스트 …`다.
       - 미측정·창 미확인은 class가 없고 채움이 0이다.
       - 같은 값이면 노드를 다시 쓰지 않는다.
     - `TestConsoleNavigation`: 새 대화 프로젝트 흐름 단언이 입력 줄 위 프로젝트 줄에서 통과한다.
   - 변경 허용 경로: `cmd/theora/console/design.js.d/00-templates.js`, `cmd/theora/console/design.js.d/14-draw.js`, `cmd/theora/console/design.js.d/24-models.js`, `cmd/theora/console/design.js.d/30-send.js`, `cmd/theora/console/console.css.d/38-design.css`, `cmd/theora/console/console.css.d/18-settings-menus.css`, `core/lang/en/chat.json`, `core/lang/ja/chat.json`, `core/lang/zh-Hans/chat.json`, `core/lang/zh-Hant/chat.json`, `cmd/theora/console_chat_test.mjs`, `cmd/theora/console_rows_test.mjs`, `cmd/theora/console_route_design_test.mjs`, `cmd/theora/console_route_design_source_test.mjs`, `docs/core/design/20-design-chat.md`, `docs/core/ui-design-standard.md`, `docs/core/uiux-principles.md`, `docs/core/TESTS.md`.
   - touches: `cmd/theora/console/design.js.d/00-templates.js`, `cmd/theora/console/design.js.d/14-draw.js`, `cmd/theora/console/design.js.d/24-models.js`, `cmd/theora/console/design.js.d/30-send.js`, `cmd/theora/console/console.css.d/38-design.css`, `core/lang/en/chat.json`, `core/lang/ja/chat.json`, `core/lang/zh-Hans/chat.json`, `core/lang/zh-Hant/chat.json`, `docs/core/design/20-design-chat.md`, `docs/core/ui-design-standard.md`, `docs/core/uiux-principles.md`, `docs/core/TESTS.md`.
   - deps: `send-retry`.
   - DESIGN·기준 문서 고칠 곳: §20.9 `:243`(설정 줄)·`:247`·`:249`·`:251`·`:276`·`:278`, UI 표준 §3.7 `:193`·`:196`·`:197`·§5.7 `:321`·`:324-328`·§5.9 `:343`·§5.10 `:350`·`:356`, UI/UX 원칙 `:24`·`:115`·`:229`·`:234`, TESTS.md ConsoleChat·ConsoleScreen·ConsoleNavigation.
   - brief:
     - 왜: 첨부·보내기가 상자 안에 있고, 설정 줄이 본문을 줄이며, 컨텍스트·Fast가 모델 선택과 떨어져 있다.
     - 무엇을: 텔레그램 입력 줄과, 게이지·선택창을 모은 모델 버튼을 만들고 기준 문서를 맞춘다.
     - 어떻게: 기존 popover·컨텍스트 계산·Fast·프로젝트 버튼을 옮긴다.

8. **`phone-panel` — 휴대폰에서 모델 선택을 키보드 자리 패널로 연다** (~150) — DESIGN §3(특히 §3.3), §14, §18.4, §20.9. UI 디자인 표준 §3.7·§5.10·§9, UI/UX 원칙(원칙 11·12·13·14), REVIEW-PROTOCOL §8. 빈틈: 14.
   - 완료 조건 테스트: `TestConsoleChat`(터치 배치, 셸의 실제 visualViewport listener)에서 다음을 본다.
     - textarea 포커스와 줄어든 가시 높이에서 모델 버튼을 누르면 blur되고 `data-docked`로 열리며, `--panel-height`가 `innerHeight − visualViewport.height`다.
     - 키보드가 없으면 직전 값, 처음이면 40%다.
     - textarea `pointerdown`·focus는 닫는다. 재누름·Esc는 닫고 포커스를 버튼에 둔다.
     - 모델 고르기는 `/design/model`을 한 번 보내고 닫으며, textarea에 포커스를 주지 않는다.
     - 열린 동안 viewport 변화는 검색어·활성 옵션·작성 text·선택 범위를 바꾸지 않는다.
     - 목록·초안 패널로 바꾸면 닫힌다.
   - 변경 허용 경로: `cmd/theora/console/design.js.d/24-models.js`, `cmd/theora/console/design.js.d/12-panels.js`, `cmd/theora/console/design.js.d/00-templates.js`, `cmd/theora/console/console.css.d/38-design.css`, `cmd/theora/console/console.css.d/52-touch.css`, `cmd/theora/console_chat_test.mjs`, `docs/core/design/20-design-chat.md`, `docs/core/ui-design-standard.md`, `docs/core/uiux-principles.md`, `docs/core/TESTS.md`.
   - touches: `cmd/theora/console/design.js.d/24-models.js`, `cmd/theora/console/design.js.d/12-panels.js`, `cmd/theora/console/console.css.d/38-design.css`, `docs/core/design/20-design-chat.md`, `docs/core/ui-design-standard.md`, `docs/core/uiux-principles.md`, `docs/core/TESTS.md`.
   - deps: `compose-line`.
   - DESIGN·기준 문서 고칠 곳: §20.9 `:264` 뒤 문단, UI 표준 §5.10, UI/UX 원칙 원칙 13, TESTS.md ConsoleChat.
   - brief:
     - 왜: 휴대폰 모델 목록이 키보드와 겹치거나 작은 popover로 뜬다.
     - 무엇을: 키보드 자리 패널에서 고르고, 입력칸을 누르면 키보드로 돌아온다.
     - 어떻게: 셸 가시 영역 값과 기존 popover를 붙은 패널 모드로 쓴다.
