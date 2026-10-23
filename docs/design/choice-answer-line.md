# 결정 카드 답 말풍선을 작은 줄로 줄인다 (choice-answer-line)

결정 카드에 답한 턴은 사용자 말풍선 없이 오른쪽 작은 줄에 보낸 시각·`결정 카드에 답함`·전달 상태만 보이고, 답 글은 접힌 카드의 `✓` 줄에서 한 번만 보인다.

## 0. 결과

- 원래 요청(2026-10-23): 결정 카드에 답하면 같은 답이 카드와 사용자 말풍선에 항상 두 번 보이니, 사용자 쪽은 없애도 되지 않을까.
- 사용자 결정:
  - 말풍선을 뺀 뒤에도 시각과 진행 상태는 오른쪽 작은 줄로 남긴다(결정 카드 답 `keep-meta`).
  - 첨부 시안처럼 그 줄에 `결정 카드에 답함`을 함께 둔다. 순서는 `10:03 결정 카드에 답함`이다.
- 결과(관찰 가능한 상태):
  - 설계 대화에서 `kind=answer` 턴의 사용자 쪽에는 말풍선(`.design-message`)이 없다. 말풍선 위에 있던 `결정 카드에 답함` 줄도 따로 없다.
  - 대신 오른쪽 작은 줄 하나에 보낸 시각, `결정 카드에 답함`, 전달 상태(예: `반영 중 · 모델 요청 대기`)가 이 순서로 보인다.
  - 답 글은 위쪽 접힌 카드의 `✓ <질문>: <답>` 줄로만 보인다.
  - 일반 사용자 턴의 말풍선과 상태 줄, 카드의 `✓` 줄, 대기 중이거나 답하지 않은 카드는 지금과 같다.
- 확인:
  - 리뷰 전 필수:
    - 무엇: `go test ./cmd/theora -run TestConsoleScreen/rowsBrowser -count=1`(`console_rows_test.mjs`)이 위 결과를 단언하고 통과한다.
    - 담당·환경: 구현자가 attempt worktree에서 확인하며, 엔진의 candidate gate `cmd/theora` 묶음에 포함된다.
    - 남는 기록: candidate gate 기록.
    - 이 명령은 설계자가 현재 main에서 실행해 exit 0을 확인했다. 그때 검사한 것은 옛 동작이다.
  - 착륙 뒤 운영 관찰:
    - 담당: 운영자.
    - 무엇: 실제 대화에서 카드에 답한 뒤를 본다. 반영 중일 때와 끝난 뒤 모두 말풍선이 없고 카드 아래 오른쪽 작은 줄 하나만 있는지 확인한다.
    - 환경: 데스크톱과 좁은 폭, light와 dark([REVIEW-PROTOCOL §8](../../docs/core/REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자)).
    - 남는 기록: 화면 캡처를 대화에 남긴다.

## 1. 부족한 것

1-1. 답 턴이 같은 글을 두 번 그린다.
- `cmd/theora/console/design.js.d/00-templates.js:60`의 `turnRequest`는 `kind=answer` 턴에도 `.design-user-row` 안에 `.design-message` 말풍선으로 `t.text`를 그린다.
- 같은 글을 `00-templates.js:79`의 `decisionCard`가 `✓` 줄로 이미 보인다(관찰).

1-2. `결정 카드에 답함` 표시의 자리와 모양이 바뀌어야 한다.
- 이 표시는 `00-templates.js:60`에서 말풍선 위 별도 `<small class="design-choice-reply">`로 놓인다.
- `cmd/theora/console/console.css.d/38-design.css:72`가 이를 `display:block; text-align:right; margin-bottom:4px`의 독립 줄로 만든다.
- 시안의 위치는 시각 옆이다. 시각과 전달 상태가 들어가는 줄은 `00-templates.js:60`의 `.design-queue`이고, 그 모양은 `38-design.css:80-81`이다.

1-3. 화면 문서가 지금의 중복을 정본으로 적고 있다.
- `docs/core/design/20-design-chat.md:101`(§20.5)는 "답 턴 말풍선 위에는 작은 `결정 카드에 답함` 표시를 둔다"고 적는다.
- `20-design-chat.md:170`(§20.9)은 사용자 시각을 "말풍선 아래 상태 줄 맨 앞"에 둔다고만 적는다.

1-4. 화면 테스트가 옛 동작을 단언한다.
- `cmd/theora/console_rows_test.mjs:357-359`는 답 턴의 첫 자식이 `결정 카드에 답함`이고 `.design-message`가 답 글이라고 단언한다.
- 이 파일은 `cmd/theora/browser_contract_test.go:60-61`과 `cmd/theora/contracts_test.go:420-421`로 `TestConsoleScreen/rowsBrowser`에서 실행된다.

재사용할 기존 동작(관찰):
- 전달 상태 글은 `cmd/theora/console/design.js.d/26-files.js:75-78`의 `paintQueue`가 `[data-delivery="<id>"]`에 채운다. 끝난 턴은 `작업 종료`, 실행 중은 `반영 중 · 모델 요청 대기`다.
- 읽기 위치 보존은 `00-templates.js:120-128`의 `[data-message]` anchor를 쓴다.

## 2. 화면

`turnRequest`의 `kind=answer` 분기만 바꾼다. review·revise 분기와 일반 사용자 턴은 그대로다.

- 답 턴의 바깥 `<div class="design-user" data-message="<id>:user">`는 남긴다. 읽기 위치 anchor(`00-templates.js:122`)와 상태 칠하기(`26-files.js:77`)가 그대로 동작하게 하기 위해서다.
- 답 턴에서 빼는 것:
  - 말풍선 위 `<small class="design-choice-reply">` 줄.
  - `.design-user-row`와 `.design-message`.
- 답 턴에는 `.design-queue` 줄 하나만 둔다.
  - 줄 안의 순서: 기존 `<time>` → `<small class="design-choice-reply">결정 카드에 답함</small>` → 기존 `[data-delivery]` 상태.
  - 시각이 없는 옛 턴은 시각만 빠진다.
  - 답 턴은 `queued`가 되지 않으므로(§20.5 답은 queue/steer를 받지 않음) 큐 버튼은 생기지 않는다.
  - 첨부도 받지 않으므로 첨부 칸은 빈 채로 둔다.
- `.design-choice-reply`는 독립 줄 모양(block·오른쪽 정렬·아래 여백)을 버리고 상태 줄 안의 글자로 놓인다.
  - 글자 크기는 상태 줄의 메타 크기(UI 표준 §3.3 `--fs-xs`, 시간·메타 용도)를 따른다.
  - 색은 `var(--text-sub)`다.
  - 줄 정렬·줄바꿈은 `.design-queue`(`38-design.css:80`)를 따른다.
- 같은 답을 한 곳에만 둔다([UI/UX 원칙 §4](../../docs/core/uiux-principles.md)). 답 글은 카드 `✓` 줄의 `data-user` 텍스트로 남으므로 보조기기도 답을 읽는다. 사용자 쪽 줄의 `결정 카드에 답함`은 이 턴이 무엇인지 알려 준다.
- 모양은 [UI 디자인 표준](../../docs/core/ui-design-standard.md) §3.3 글자 토큰을 따른다.

## 3. 문서

같은 Task에서 DESIGN 두 문장을 현재 동작으로 고쳐 쓴다.

- §20.5(`20-design-chat.md:101`): "답 턴 말풍선 위에는 작은 `결정 카드에 답함` 표시를 둔다"를 다음으로 바꾼다. "답 턴은 사용자 말풍선을 두지 않고 상태 줄에 보낸 시각·`결정 카드에 답함`·전달 상태만 둔다. 답 글은 접힌 카드의 `✓` 줄로만 보인다."
- §20.9(`20-design-chat.md:170`): 사용자 시각이 상태 줄 맨 앞이라는 문장에 결정 카드 답 턴은 말풍선 없이 이 줄만 둔다는 점을 더한다.

`docs/design/choice-answer.md`와 `docs/design/choice-multi.md`는 지난 Goal의 기록이므로 고치지 않는다.

## 4. 검증

`console_rows_test.mjs`의 결정 카드 시나리오(`:334` 이후)에서 단언을 다음으로 바꾼다. 답 턴 72의 fixture에는 `created_at`을 더해 시각이 그려지게 한다(같은 파일의 준비 변경).

- 답 턴 `[data-message="72:user"]`:
  - `.design-message`와 `.design-user-row`가 없다.
  - `.design-queue` 안에 `time`, `결정 카드에 답함`, `[data-delivery="72"]`가 이 순서로 있다.
  - 이 상태 요소는 `paintQueue`가 채운 글(fixture `delivery:'done'`이면 `작업 종료`)을 가진다.
  - 이 단언은 말풍선을 그대로 두거나 표시를 말풍선 위에 둔 구현에서 실패한다.
- 일반 턴 `[data-message="71:user"]`는 `.design-message` 글 `첫 질문`을 그대로 가지고 `.design-choice-reply`가 없다. 이 단언은 모든 사용자 말풍선을 지운 구현에서 실패한다.
- 기존 카드 `✓` 줄 단언(`:350-356`)과 옛 형식 카드 단언(`:361-363`)은 그대로 둔다.

## 5. 하지 않는 것

5-1. 모든 사용자 턴에 공통인 전달 상태 칩(끝난 뒤 `작업 종료` 등, `26-files.js:75`)의 글과 모양은 바꾸지 않는다. 답 턴도 끝난 뒤 이 칩이 그대로 붙는다.

5-2. 카드의 모양, `✓` 줄 나누기, 대기 중 카드와 미답 카드는 바꾸지 않는다.

5-3. 답 글의 저장 형식, 설계자와 리뷰어 packet, Telegram 표시, `new-chat` 답 처리는 바꾸지 않는다.

5-4. 지난 Goal 기록 문서(`docs/design/choice-answer.md`, `docs/design/choice-multi.md`)는 고치지 않는다.

## 6. Task

1. **`answer-line` — 결정 카드 답 턴을 작은 줄로 줄인다** (약 20줄) — 이 설계 §2·§3·§4. 부족한 것: 1-1, 1-2, 1-3, 1-4. 완료 조건 테스트: `go test ./cmd/theora -run TestConsoleScreen/rowsBrowser -count=1`의 `console_rows_test.mjs` 결정 카드 시나리오. 답 턴 72에는 `.design-message`·`.design-user-row`가 없고 `.design-queue`에 시각·`결정 카드에 답함`·`[data-delivery="72"]` 상태가 이 순서로 있다. 일반 턴 71은 말풍선 `첫 질문`을 유지하고 표시가 없다. 기존 카드 `✓` 줄 단언은 그대로 통과한다. 변경 허용 경로: `cmd/theora/console/design.js.d/00-templates.js`, `cmd/theora/console/console.css.d/38-design.css`, `cmd/theora/console_rows_test.mjs`, `docs/core/design/20-design-chat.md`. touches: `cmd/theora/console/design.js.d/00-templates.js`, `cmd/theora/console/console.css.d/38-design.css`, `docs/core/design/20-design-chat.md`. deps: 없음.

brief — 왜: 카드에 답하면 같은 답이 카드와 말풍선에 두 번 보인다. 무엇을: 답 턴은 말풍선 없이 시각·`결정 카드에 답함`·전달 상태 한 줄만 보이고 답은 카드에만 남게 한다. 어떻게: `turnRequest`의 answer 분기에서 말풍선을 빼고 표시를 기존 `.design-queue` 줄 안으로 옮긴다. 상태 글은 기존 `paintQueue`가 그대로 채운다.
