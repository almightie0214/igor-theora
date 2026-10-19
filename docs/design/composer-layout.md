# 설계 대화의 입력창과 말풍선 배치를 시안에 맞춘다 (composer-layout)

## 0. 결과

사용자 요청(2026-10-16, 설계 대화 8 `chat-dialogue`): 엉성한 설계 채팅 UI를 시안(`.theora/drafts/chat-experience-research/2026-10-15-chat-prototype`)에 맞춘다. 2026-10-20 사용자와 시안·현재 화면을 비교해 범위를 다시 정했다(`.theora/drafts/chat-prototype-gap.md`). 진행 설명·도구 접힘은 thinking-fold, 결정 카드는 choice-answer Goal로 따로 간다. 이 Goal은 입력창과 그 주변 상태, 말풍선의 시각·작성자 표시만 다룬다. chat-dialogue r2는 등록하지 않고 이 Goal이 대신한다.

사용자 결정: 색은 바꾸지 않는다(콘솔 표준 팔레트 유지, 배치만 시안대로). 답 위에 `Theora` 작성자 표시를 둔다. 입력창 아래 단축키·상태별 안내 줄은 두지 않는다.

- 설계·비서 화면의 입력부는 위에서 아래로 **상태 줄 → 첨부 미리보기 → 입력 상자 → 설정 줄 → 오류**다.
- 상태 줄: 왼쪽은 지금의 전달 안내(수정 중·재시도·결정 카드 대기·대기열 정지·끼어들기 반영 시점)이고, 그런 안내가 없고 응답 중이면 `응답 중`이다(경과는 답 위의 접힌 진행 줄이 보인다). 왼쪽 안내 옆에 수정 중일 때만 `수정 닫기`가 있다. 오른쪽은 응답 중·정지 대기 중에만 보이는 정지 버튼 하나다. 응답 중에는 `중지`, 열린 run 정리 중(`stopping`)에는 비활성 `생성 정리 중`이다. 보일 것이 없으면 줄 전체가 높이를 차지하지 않는다.
- 입력 상자: 둥근 테두리 안에 왼쪽 첨부 `+`, 가운데 내용에 따라 늘어나는 textarea(UI 표준 §5.7의 최소·최대 높이 그대로), 오른쪽 전송이다. 여러 줄이면 `+`와 전송은 아래 가장자리에 붙는다. 전송은 글이나 첨부가 있을 때만 보이며 어떤 상태에서도 정지로 바뀌지 않는다.
- 설정 줄: 왼쪽은 응답 중에만 `끝나면 보내기 / 지금 끼어들기`(aria-pressed), 오른쪽은 Fast → 모델 → 추론 순서다. 모델 칩은 provider 없이 모델 id만 보이고(전체 `provider / model`은 title과 목록에 남는다), 추론은 작은 `추론` 표시·슬라이더·현재 값이다.
- Fast 추가 사용량 안내는 보이는 줄로 두지 않고 Fast 버튼의 title과 접근 가능한 설명으로만 둔다. 모델 변경으로 설정을 바꿨다는 안내(`design-model-note`)는 지금처럼 바뀐 때만 보인다.
- 사용자 말풍선의 시각은 말풍선 옆이 아니라 아래 상태 줄(`대기 중 · 지금 보내기 …`가 있는 줄) 앞에 작게 붙는다. 긴 글에서도 시각이 세로로 접히지 않는다.
- 설계 대화의 각 답 위에 작은 `Theora` 표시가 한 번 붙는다. 비서 화면은 지금의 프로필 이름·사진 머리를 그대로 쓴다.
- 결정 대기·등록된 대화·모델 메뉴(검색·키보드)·IME·작성값 보존·첨부 검사·전송 재시도 동작은 그대로다.
- 확인: 실제 `design.js`를 실행하는 콘솔 테스트에서 위 DOM 순서, 빈 입력에서 전송 숨김과 응답 중에도 전송이 정지로 바뀌지 않음, 상태 줄의 `중지`가 정지 요청을 보냄, 모드 버튼이 응답 중에만 보임, 모델 칩 text가 모델 id, Fast 안내가 보이는 text로 없음, 사용자 시각이 말풍선 아래 줄에 있음, 설계 답마다 `Theora` 표시가 하나임을 단언한다.

### 관측 (2026-10-20, main 79fe8f10 코드와 운영 화면 1440×900)

- 입력 상자 안에는 textarea만 있고(`rows=3`), 첨부·모델·추론·Fast·전송이 아래 한 줄 왼쪽부터 놓인다. 그 아래 줄에 `끝나면 보내기 / 지금 끼어들기 / 생성 정지`와 전달 안내가 있다(`cmd/theora/console/design.js` `composer`).
- 응답 중 빈 입력이면 전송 자리가 정지로 동작한다(`design.js`의 `$('design-send').onclick`, DESIGN §20.9 "진행 중 전송 자리는 생성 정지"). 그래서 정지가 아래 줄 버튼과 전송 자리 두 곳에 있다.
- 모델 칩은 `provider / model`이다(`design.js` `paintModels`). Fast 안내 `Fast: 추가 사용량이 생길 수 있습니다.`가 보이는 줄로 나온다(`paintEffort`).
- 사용자 시각은 `.design-user-row` 안에서 말풍선 왼쪽에 놓여(`design.js` `turnRequest`, `console.css` `.design-user-row{display:flex;align-items:flex-end}`), 긴 말풍선에서 폭을 잃고 `1 6 : 4 9`처럼 세로로 접힌다(운영 대화 8 턴 58 화면).
- 설계 답에는 작성자 표시가 없다. 비서는 `assistant-answer-heading`이 있다(`design.js` `thread`).

## 1. 부족한 것

1. 입력 상자·설정·전달 조작의 배치가 시안과 다르고 정지가 두 곳이며 전송이 정지로 바뀐다.
2. 모델 칩이 길고 Fast 안내가 상시 줄을 차지한다.
3. 사용자 시각이 긴 말풍선에서 세로로 접힌다.
4. 설계 답에 작성자 표시가 없다.

## 2. Task

### composer-layout — 입력부를 상태 줄·입력 상자·설정 줄로 다시 놓고 말풍선 시각과 작성자 표시를 고친다

읽을 것: 본 설계 §0~2, DESIGN §20.9의 화면·입력 문단과 §20.7(끼어들기와 정지)(`docs/core/design/20-design-chat.md`), `docs/core/ui-design-standard.md`(색·글꼴·간격·터치 크기 토큰).

- `composer`의 DOM을 §0 순서로 다시 놓는다: 상태 줄(`design-delivery-note` + `design-edit-cancel` + `design-stop`), 첨부 미리보기(`design-files`), 입력 상자(`design-attach` `+` · `design-text` · `design-send`), 설정 줄(`design-timing` 왼쪽, `design-fast` · `design-model` · 추론 오른쪽), `design-model-note`, 오류. 기존 id와 이벤트 연결은 유지한다. 새 id를 만들지 않아도 되면 만들지 않는다.
- `design-send`는 보내기만 한다. 응답 중 빈 입력에서 정지로 동작하던 분기를 지운다. 정지는 `design-stop` 하나다. `paintSend`의 숨김 규칙: 전송은 글·첨부·재시도 확인 중일 때만 보인다.
- 상태 줄 text는 지금 `design-delivery-note`가 고르는 안내를 그대로 쓰고, 그것이 비었고 응답 중이면 `응답 중`을 쓴다. 경과 시계는 진행 줄에만 둔다. 줄에 보일 text도 `중지`도 없으면 줄을 숨긴다.
- textarea는 기존 `resizeText`로 늘어나며 최소·최대 높이는 UI 표준 §5.7 그대로다.
- `design-stop`은 응답 중 `중지`, `stopWaiting()`이면 비활성 `생성 정리 중`이다(지금 전송 버튼 aria-label에 있던 상태를 옮긴다).
- `paintModels`의 칩 text는 모델 id만, `title`은 `provider / model`이다. 목록 항목 text는 지금 그대로다.
- `paintEffort`: Fast 안내는 버튼 `title`과 접근 가능한 설명으로만 둔다(보이는 `design-fast-note` 줄 없음). 추론은 작은 `추론` 표시와 슬라이더·현재 값이다.
- `turnRequest`: 시각을 `.design-user-row` 밖, 말풍선 아래 `.design-queue` 줄 맨 앞으로 옮긴다.
- `thread`: 설계 대화(비서 아님)의 답 영역 첫 줄에 작은 `Theora` 표시를 둔다. 답이 없는 턴(대기·취소)에는 두지 않는다.
- CSS는 기존 토큰만 쓴다. 새 색 값을 만들지 않는다. 좁은 화면(390px)에서 설정 줄은 줄바꿈하고 가로 넘침이 없다.

생산 변경 예상: JS 약 40~60줄 바꿈(지우는 분기 포함), CSS 약 20~30줄. 새 API·저장·설정은 없다.

테스트 (기존 계약 테스트 안에서 더하고 고친다):
- `cmd/theora/console_rows_test.mjs`의 설계 화면 검사: §0 확인 문장의 DOM 순서·전송 숨김·정지 단일화·모드 표시·모델 칩 text·Fast 안내·시각 위치·`Theora` 표시. 응답 중 빈 입력에서 `design-send`가 숨겨지고 `design-stop` 클릭이 정지 요청을 보낸다. 기존 모델·추론·Fast 단언은 칩 text 변경에 맞춰 고친다.
- `cmd/theora/console_assistant_test.mjs`: 비서 화면에는 `Theora` 표시가 없고 프로필 머리가 그대로다.
- 정지 HTTP 계약(`caseConsoleDesignStop`)은 바뀌지 않는다.
- 전체 검사는 gate가 한다.

DESIGN:
- §20.7 마지막 문단: 정리 중 표시는 상태 줄의 정지 버튼이 비활성 `생성 정리 중`으로 바뀌는 것이다.
- §20.9 입력 문단: "본문·첨부가 없을 때 진행 중 전송 자리는 생성 정지로 동작한다"를 지우고, 입력부 순서(상태 줄·입력 상자·설정 줄), 단일 `중지`, 전송은 정지로 바뀌지 않음, 모델 칩은 모델 id, Fast 안내는 title, 사용자 시각은 말풍선 아래, 설계 답의 `Theora` 표시를 적는다.

변경 허용 경로:
- `cmd/theora/console/design.js`
- `cmd/theora/console/console.css`
- `cmd/theora/console_rows_test.mjs`
- `cmd/theora/rows_dom.mjs`
- `cmd/theora/console_assistant_test.mjs`
- `docs/core/design/20-design-chat.md`

touches: `cmd/theora/console/design.js`, `cmd/theora/console/console.css`, `docs/core/design/20-design-chat.md`. deps: 없음.

완료 조건:
- 실제 `design.js` 실행 테스트가 §0 확인 문장의 단언을 모두 통과한다.
- 정지 버튼은 상태 줄의 하나뿐이고 전송은 어떤 상태에서도 정지 요청을 보내지 않는다.

brief — 왜: 입력부가 시안과 달리 도구가 한쪽에 몰리고 정지가 두 곳이며 전송이 정지로 바뀌고, 사용자 시각이 긴 말풍선에서 세로로 접힌다. 무엇을: 입력부를 상태 줄·입력 상자·설정 줄로 놓고, 정지를 하나로, 모델 칩을 짧게, 시각을 말풍선 아래로, 설계 답에 `Theora` 표시를 둔다. 어떻게: 기존 id·이벤트를 유지한 채 `composer`·`paintSend`·`paintModels`·`paintEffort`·`turnRequest`·`thread`의 배치와 분기를 고치고 기존 토큰으로 CSS를 맞춘다.

## 3. 착륙 뒤 운영자 확인

- 1440px와 390px에서 설계 대화를 하나 보내 상태 줄·입력 상자·설정 줄 순서, 응답 중 `중지`가 한 곳인지, 전송이 빈 입력에서 숨는지, 긴 사용자 글의 시각이 말풍선 아래에 있는지, 답 위 `Theora` 표시를 본다. 실제 한글 IME로 입력해 조합이 깨지지 않는지 본다.
