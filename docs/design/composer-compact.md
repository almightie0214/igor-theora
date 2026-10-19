# 입력창을 한 줄로 줄이고 첨부 아이콘을 키운다 (composer-compact)

설계·비서 화면의 빈 입력창은 한 줄 높이로 시작하고, 첨부 버튼은 전송 버튼과 같은 16px `plus` 아이콘으로 보이며, 글은 `+` 바로 옆에서 시작한다.

## 0. 결과

사용자 요청(2026-10-20, 설계 대화 13): "채팅창의 파일 첨부 아이콘이 너무 작고, 여백이 너무 큰 것 같아. 그리고 빈 입력창은 1줄로 했으면 좋겠어." 스크린샷(첨부 73)에서 빈 상자가 3줄 높이이고, 글이 상자 왼쪽에서 멀리 떨어져 시작하며, 아래 왼쪽의 `+`가 글자 크기로 작다.

사용자 결정:
- 줄일 여백은 가로(`+`와 글 사이)와 세로(빈 상자의 위아래 빈 공간) 둘 다다.
- 제안 수치(textarea `rows` 1, 최소 높이 28, 안쪽 여백 4·4, 아이콘 `plus` 16px)에 동의했다.
- 국소 수정이므로 화면 크기·테마·IME별 추가 확인은 두지 않는다. 착륙 뒤에는 운영 세션의 표준 화면 검수만 한다.

결과(관측 가능한 상태):
- 설계 화면과 비서 화면(같은 `composer`를 쓴다)에서 빈 입력창은 한 줄 높이다. textarea는 최소 28(줄 20 + 위아래 4)이고 상자 안쪽 여백 4를 더해 상자 바깥 높이가 약 38이다.
- 첨부 버튼은 글자 `+`가 아니라 콘솔 `V.icons.plus` 16px 아이콘이고, 28×28 아이콘 버튼으로 전송 아이콘과 같은 크기로 보인다. `aria-label="파일 첨부"`와 클릭 시 파일 선택 동작은 그대로다.
- textarea 안쪽 여백은 위아래·좌우 4다. 글이 `+` 바로 옆(버튼 28 + 틈 4 + 여백 4)에서 시작한다.
- 한 줄일 때 textarea와 버튼 높이가 28로 같아 `+`·글·전송이 한 줄에 맞는다. 여러 줄이면 지금처럼 `resizeText`로 늘어나고(최대 영역의 40%, 넘치면 안에서 스크롤) 두 버튼은 아래에 붙는다.
- Goal 설명(`#task-message`) 등 다른 여러 줄 입력은 지금처럼 최소 3줄(72)이다. 터치 화면의 아이콘 버튼 44×44 규칙도 그대로다.

확인:
- 리뷰 전 필수 — 구현자, gate와 같은 Node 환경, 실제 `design.js`를 실행하는 `cmd/theora/console_rows_test.mjs`의 composer 검사. 다음을 단언한다: 첨부 버튼 안에 `plus` 아이콘 svg가 있고 버튼의 보이는 text에 `+`가 없다, `aria-label`이 `파일 첨부`다, `design-text`의 `rows`가 `1`이다, 입력 상자 자식 순서(`design-attach`·`design-text`·`design-send`)와 기존 전송 숨김·첨부 전송·정지 단언은 그대로 통과한다. 증거는 테스트 출력의 PASS 줄이다. 실제 높이·여백 픽셀은 이 환경에서 계산되지 않는다.
- 착륙 뒤 운영 관찰 — 운영 세션이 [REVIEW-PROTOCOL §8](../core/REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자)의 표준 캡처로 하는 화면 검수. 이 Goal이 따로 더하는 항목은 없고, 영향 범위는 설계 화면의 빈 입력창이 한 줄인지, `+`가 전송 아이콘과 같은 크기인지, 글이 `+` 바로 옆에서 시작하는지다. 증거는 §8이 남기는 캡처다.

## 1. 부족한 것

1-1. 첨부 버튼이 아이콘이 아니라 글자 `+`다(`cmd/theora/console/design.js:26`). 콘솔에는 Lucide `plus` 아이콘이 이미 있고(`cmd/theora/console/views.js:86`), UI 표준은 아이콘 버튼의 아이콘을 항상 16으로 둔다(`docs/core/ui-design-standard.md:127`). 지금 테스트가 글자 `+`를 단언한다(`cmd/theora/console_rows_test.mjs:315`).

1-2. 빈 입력창이 3줄 높이다. textarea가 `rows="3"`이고(`cmd/theora/console/design.js:26`) CSS가 `min-height:72px`, `max-height:max(72px,40cqh)`이다(`cmd/theora/console/console.css:683`). 높이는 `resizeText`가 `scrollHeight`로 맞추므로(`cmd/theora/console/design.js:588-591`) 최소값만 바꾸면 늘어나는 동작은 재사용된다.

1-3. 글이 상자 왼쪽에서 멀리 시작한다. 상자 안쪽 여백 4·틈 4(`cmd/theora/console/console.css:680`)에 `+` 버튼 28과 textarea 안쪽 여백 `8px 12px`(`cmd/theora/console/console.css:683`)가 더해진다. 버튼은 `align-items:flex-end`로 아래에 붙어(`console.css:680`) 한 줄 높이보다 큰 상자에서 왼쪽 위가 빈 공간으로 보인다.

1-4. 현행 문서가 3줄을 규정한다. UI 표준 §5.7은 "여러 줄 입력(설계 대화 작성창, Goal 설명 등): 최소 높이 72(3줄) … 안쪽 여백 8·12"다(`docs/core/ui-design-standard.md:235`). DESIGN §20.9는 입력 상자를 "첨부 `+`·늘어나는 textarea·전송 순서이며 여러 줄에서는 양쪽 버튼을 아래에 붙인다"로만 적고 빈 입력 높이를 말하지 않는다(`docs/core/design/20-design-chat.md:154`).

재사용(관측): 터치 화면에서 아이콘 버튼을 44×44로 키우는 규칙(`console.css:862`)은 `textarea`에 최소 높이를 주지 않는다. 그래서 한 줄 textarea는 그 환경에서도 늘어나지 않고, 버튼 높이 44를 따라 상자만 커진다. 착륙 뒤 화면 검수는 REVIEW-PROTOCOL §8이 운영 세션의 표준 절차로 이미 정한다(`docs/core/REVIEW-PROTOCOL.md:150`).

## 2. 화면 계약

- `composer()`의 `design-attach` 내용을 `${V.icons.plus}`로 바꾸고 `aria-label="파일 첨부"`는 유지한다. `design-text`는 `rows="1"`이다. id·이벤트 연결(`design.js:317`, `:893`의 잠금)은 바꾸지 않는다.
- `#design-text`: `min-height:28px`, `padding:4px`, `max-height:max(28px,40cqh)`. `line-height:20px`·`font-size`·테두리 없음은 그대로다.
- `.design-compose`의 `align-items:flex-end`, 안쪽 여백·틈 `var(--sp-1)`은 그대로 둔다. 한 줄에서 textarea(28)와 버튼(28)이 같은 높이라 세로 맞춤을 위한 JS 분기는 두지 않는다.
- 새 색·토큰·아이콘을 만들지 않는다. 기존 `.icon-btn` 크기 규칙(28, 터치 44)을 그대로 쓴다.

## 3. 문서 갱신

- `docs/core/ui-design-standard.md` §5.7 여러 줄 입력: 설계 대화 작성창은 한 줄(최소 28, 안쪽 여백 4)에서 시작해 내용에 따라 늘어나고 최대 영역의 40%라고 적는다. Goal 설명 등 다른 여러 줄 입력은 최소 72(3줄)·여백 8·12 그대로다.
- DESIGN §20.9(`docs/core/design/20-design-chat.md`) 입력 문단: 빈 입력 상자는 한 줄이고 첨부는 `plus` 아이콘 버튼이라고 고친다. 현재 동작만 적는다.

## 4. 하지 않는 것

4-1. 상태 줄·첨부 미리보기·설정 줄(모델·추론·Fast)의 배치와 간격은 바꾸지 않는다.
4-2. Goal 설명(`#task-message`) 등 다른 여러 줄 입력의 높이는 바꾸지 않는다.
4-3. 한 줄일 때 버튼을 가운데 정렬로 바꾸는 별도 JS·CSS 분기를 두지 않는다(높이가 같아 필요 없다).
4-4. 전송·정지·IME·작성값 보존·첨부 검사 동작은 바꾸지 않는다.
4-5. REVIEW-PROTOCOL §8 표준 검수 밖의 화면 크기·테마·IME별 추가 확인은 두지 않는다(사용자 결정).

## 5. Task

1. **`compact-box` — 입력창을 한 줄로 줄이고 첨부 아이콘을 키운다** (약 40줄) — 이 설계 §0–4, DESIGN §3과 §20.9(`docs/core/design/20-design-chat.md`), `docs/core/ui-design-standard.md` §5.4·§5.7, `docs/core/uiux-principles.md`. 부족한 것: 1-1, 1-2, 1-3, 1-4. 완료 조건 테스트: `cmd/theora/console_rows_test.mjs`의 composer 검사(실제 `design.js` 실행)가 첨부 버튼 안의 `plus` 아이콘 svg와 보이는 text `+` 없음, `aria-label` `파일 첨부`, `design-text`의 `rows` `1`을 단언하고, 기존 입력 상자 자식 순서·빈/공백/첨부 전송·재시도·단일 정지 단언을 그대로 통과한다(글자 `+`를 단언하던 줄은 아이콘 단언으로 바꾼다). 리뷰 전 필수: 구현자가 이 테스트를 돌려 PASS를 확인한다. 픽셀 높이·여백은 착륙 뒤 운영자 화면 검수가 본다. 변경 허용 경로: `cmd/theora/console/design.js`, `cmd/theora/console/console.css`, `cmd/theora/console_rows_test.mjs`, `cmd/theora/rows_dom.mjs`, `docs/core/ui-design-standard.md`, `docs/core/design/20-design-chat.md`. touches: `cmd/theora/console/design.js`, `cmd/theora/console/console.css`, `docs/core/ui-design-standard.md`, `docs/core/design/20-design-chat.md`. deps: 없음.

brief — 왜: 빈 입력창이 3줄 높이이고 첨부가 글자 `+`라 작으며 textarea 여백 때문에 글이 멀리서 시작한다. 무엇을: 빈 입력은 한 줄, 첨부는 16px `plus` 아이콘, textarea 여백은 4로 만든다. 어떻게: 기존 `composer()` 마크업·`V.icons.plus`·`.icon-btn` 규칙·`resizeText`를 그대로 쓰고 `#design-text`의 최소 높이·여백만 바꾸며, UI 표준 §5.7과 DESIGN §20.9를 현행으로 고친다.
