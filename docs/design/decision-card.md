# 결정 카드를 한 카드 입력으로 바꾼다 (decision-card)

결정 카드는 질문 묶음 전체가 한 카드이고 그 안에서 질문을 접고 펴며, 선택지에 덧붙이는 글과 직접 입력(스크린샷 첨부 포함)을 쓰고 카드 안 버튼으로 보내며, 답한 카드는 시각·`결정 카드에 답함`·전달 상태를 카드 안에 품어 바깥 여백이 생기지 않는다.

## 0. 결과

사용자 요청(2026-10-23, 답한 카드 화면 첨부):

- "카드와 라벨 사이의 여백이 신경쓰여. 못없애나?"
- "카드 선택하면 접히잖아. 접힌걸 열었다가 다른걸 선택하지 않고 다시 닫을 방법이 없어."
- "보내기 버튼도 카드 내부에 넣으면 어떨까 싶어."
- "'수정하고 싶은 부분이 있음.' 이 있는데, 이걸 선택하면 뭘 선택하고 싶은지 쓸 수 있어야 하는데 그게 안되고 있어."
- "기타항목 작성할 때 스크린샷을 못넣어."

사용자 결정(결정 카드 답):

- 답한 카드의 `결정 카드에 답함` 줄은 카드 안 아래쪽으로 옮긴다.
- 모든 선택지에 덧붙이기 칸을 둔다(비워도 된다). 모델이 만드는 카드 형식은 그대로다.
- 직접 입력은 카드 안 입력칸에서 쓰고 첨부·이미지 붙여넣기를 받는다. 하단 입력창에 쓰던 글은 그대로 둔다.
- 질문이 여럿이면 한 카드 안에 질문들과 보내기 버튼을 둔다.

설계자가 정한 기본값(사용자 확인 대상): 선택지를 고르면 그 질문은 펼쳐진 채 덧붙이기 칸을 보이고 자동으로 다음 질문으로 넘어가지 않는다. 다음 미답 질문은 `다음 질문` 버튼이나 그 질문 머리를 눌러 연다.

결과(관찰 가능한 상태):

1. 답한 카드 안 오른쪽 아래에 보낸 시각·`결정 카드에 답함`·전달 상태가 있고, 카드 밖에는 그 줄이 없다. 카드와 그 줄 사이 빈 공간이 없다.
2. 대기 카드는 바깥 카드 하나이고, 질문은 그 안에서 구분선으로 나뉜다. 질문 머리를 누르면 열리고, 열린 질문의 머리를 다시 누르면 다른 답을 고르지 않아도 닫힌다.
3. 어떤 선택지를 골라도 덧붙이기 칸이 열리고, 선택지와 덧붙인 글이 함께 전송·저장되어 설계자가 `<제목>: <선택지> — <글>`로 읽는다.
4. `직접 입력`은 카드 안 입력칸이며 첨부 버튼과 이미지 붙여넣기를 받는다. 하단 입력창의 작성값은 건드리지 않는다. 첨부는 답 턴에 저장되고 다음 설계 요청에 이미지·글 본문으로 실린다.
5. `선택 보내기` 버튼은 카드 안 오른쪽 아래에 있다.

확인:

- 리뷰 전 필수(Task별, 구현자가 attempt worktree에서 실행, 결과는 엔진의 후보 gate 기록):
  - `go test ./core/store -run '^TestDesignDecisions$' -count=1`
  - `go test ./core/engine -run '^TestDesignConversation$' -count=1`
  - `go test ./cmd/theora -run '^TestConsoleDesign$' -count=1`
  - `go test ./cmd/theora -run '^TestConsoleScreen$' -count=1`
  - 네 명령 모두 2026-10-23 main `014ed403`에서 설계자가 실행해 exit 0을 확인했다. 각 Task의 완료 조건 테스트는 이 함수들 안에 더한다.
- 착륙 뒤 운영 관찰(운영자, 실제 콘솔, [REVIEW-PROTOCOL §8](../../docs/core/REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자)): UI 재시작 뒤 설계 대화에서 질문 둘 이상인 결정 카드를 받아 1440px·390px, 밝은·어두운 테마로 본다. 답한 카드 안 상태 줄과 바깥 여백 없음, 질문 접기·펴기, 덧붙이기 칸, 카드 안 직접 입력에 실제 크기(수백 KiB) 스크린샷 붙여넣기, 카드 안 보내기 위치를 확인하고, 다음 설계 답이 그 스크린샷 내용을 언급하는지 본다. 캡처는 `.theora/evidence/decision-card/`에 남긴다.

## 1. 부족한 것

- 1-1. **답한 카드와 상태 줄 사이 여백.** 카드는 질문 턴의 답 영역 안에 있고(`cmd/theora/console/design.js.d/00-templates.js:118`), 답 턴의 상태 줄은 다음 article의 사용자 영역에 따로 그린다(`00-templates.js:76`). 그 사이에 답 영역 아래 여백 28px(`cmd/theora/console/console.css.d/38-design.css:58`)과 상태 줄 위 5px(`38-design.css:85`)이 들어간다.
- 1-2. **열린 질문을 닫을 수 없다.** 접힌 줄을 누르면 그 질문을 열기만 하고(`cmd/theora/console/design.js.d/28-choice.js:22-25`), 미답 질문은 제목만 보이며 누를 곳이 없다(`00-templates.js:89`).
- 1-3. **선택지에 글을 붙일 수 없다.** 선택지를 고르면 `{option_id}`만 답이 되고 바로 다음 질문으로 넘어간다(`28-choice.js:31-36`). 서버는 option_id와 text를 함께 주면 거부한다(`cmd/theora/console_design_choices.go:137-139`, `core/store/design_choices.go:148-150`).
- 1-4. **답에 첨부를 받지 않는다.** 콘솔은 답에 첨부가 있으면 400이다(`console_design_choices.go:74`). store도 첨부를 거부하고(`core/store/design_choices.go:51`) 답 턴을 만들 때 첨부를 넣지 않는다(`design_choices.go:107`). 답 형식은 `OptionID`·`Text`뿐이다(`design_choices.go:125-128`).
- 1-5. **직접 입력이 하단 입력창을 빌린다.** `직접 입력`을 고르면 입력창 작성값을 치워 두고 입력창을 쓴다(`28-choice.js:38-40`, `:51-64`, `cmd/theora/console/design.js.d/30-send.js:18-25`, `:47-55`). 대기 카드가 있으면 첨부 버튼과 첨부 추가가 잠긴다(`30-send.js:14-15`, `cmd/theora/console/design.js.d/26-files.js:9`).
- 1-6. **질문마다 따로 테두리 카드다.** 질문은 각각 `design-choice` 카드이고(`00-templates.js:89`, `38-design.css:64`, `:79`) 바깥 묶음은 테두리가 없다(`00-templates.js:96`).
- 1-7. **보내기 버튼이 카드 밖.** `선택 보내기`가 질문 카드들 바깥 아래에 있다(`00-templates.js:96`, `38-design.css:81`).
- 1-8. **재사용할 동작(관찰).** 설계 packet은 대화의 첨부 중 이번 턴 것을 함께 고른다(`core/engine/designer_packet.go:35`, `:49`, `:122-132`). 그래서 답 턴에 첨부가 저장되면 packet 코드는 바꾸지 않아도 이미지·글이 다음 요청에 실린다. 첨부 검사(`core/store/design_attachments.go:32-56`)와 요청 hash의 첨부 digest(`core/store/design_delivery.go:130-135`), 첨부 저장(`design_delivery.go:197-204`), 브라우저의 파일 읽기·축소·미리보기(`26-files.js:34-73`)도 그대로 쓴다.
- 1-9. **DESIGN이 지금 동작을 적는다.** §20.5는 질문별 카드·직접 입력은 채팅 입력창·첨부 미수용·option_id 또는 text 하나를 규칙으로 적고(`docs/core/design/20-design-chat.md:99`, `:101`), §20.9는 답 턴의 오른쪽 작은 줄(`:176`), §20.10은 답 API 형식(`:212`)을 적는다.
- 1-10. **답 API의 요청 본문이 64 KiB로 묶여 있다.** 콘솔 쓰기 진입점은 기본 64 KiB이고 16 MiB는 `/design/send`·`/design/queue/edit`·`/inbox/dismiss`에만 준다(`cmd/theora/console_write.go:142-149`). 한도를 넘으면 `consoleBody`가 400을 돌려 `designChoiceAnswer`에 닿지 않는다(`console_write.go:149-152`). 같은 경로 목록을 DESIGN §18(`docs/core/design/18-console.md:21`)과 §20.10(`docs/core/design/20-design-chat.md:200`)이 적는다. base64는 원래 크기의 약 4/3이므로 약 48 KiB를 넘는 이미지 하나만 넣어도 답이 거부된다.

## 2. 답 계약

### 2.1 API

`POST /design/choice/answer`의 `answers[i]`는 다음 필드를 가진다.

- `option_id`(선택): 질문의 선택지 id.
- `text`(선택): 선택지가 있으면 덧붙인 글, 없으면 직접 입력 글.
- `attachments`(선택): `{name, mime, data}` 목록. 형식은 `/design/send`의 첨부와 같다.

규칙:

- 답마다 `option_id`, 공백이 아닌 `text`, 첨부 중 하나 이상이 있어야 한다. 아무것도 없으면 400이다.
- `text`가 있으면 공백만이면 400이다. 브라우저는 비운 덧붙이기 칸을 보내지 않는다.
- `option_id`는 그 질문의 선택지에 있어야 한다.
- 모든 답 `text`의 합은 32 KiB 이하다.
- 모든 답의 첨부를 질문 순서대로 이어 붙인 것이 이 답 턴의 첨부다. §20.2의 턴 규칙(5개, text 256 KiB, 이미지 검사, 합 10 MiB)을 그대로 적용하고 위반은 `DesignAttachmentError` → 400이다.
- 최상위 `text`·`attachments`·queue/steer mode는 지금처럼 400이다.

### 2.2 store

- `store.DesignAnswer`는 `OptionID`·`Text`·`Files`(이 답에 속한 첨부 수)다. 콘솔은 답별 첨부를 `DesignTurnInput.Attachments`로 질문 순서대로 이어 붙이고 각 답의 `Files`에 개수를 적는다. `Files` 합이 첨부 수와 다르면 오류다.
- `designChoiceHash`는 첨부를 거부하지 않는다. 지금처럼 `designRequestHash`(첨부 이름·MIME·digest 포함)와 answers로 hash를 만든다. 같은 request_id 재요청은 같은 턴을 돌려주고, 같은 request_id에 다른 첨부·글은 기존 request hash 불일치 오류다.
- `AnswerDesignChoice`는 답 턴 INSERT 뒤 같은 transaction에서 `insertDesignAttachments`로 첨부를 저장한다. 실패하면 질문 소비·답 턴·첨부가 모두 남지 않는다.
- 답 턴 글은 질문마다 한 줄이다.
  - 선택지만: `<제목>: <label>`
  - 선택지와 글: `<제목>: <label> — <글>`
  - 직접 입력: `<제목>: <글>`
  - 첨부가 있으면 끝에 ` (첨부: <이름>, <이름>)`. 첨부만 있는 직접 입력은 `<제목>: (첨부: <이름>)`.
  - 글 안 줄바꿈은 지금처럼 `\n  `으로 저장한다.
- `new-chat` 답은 지금처럼 원인 턴의 글·첨부를 새 대화로 복사한다. 답 턴의 첨부는 원래 대화의 답 턴에 남는다.

### 2.3 콘솔 사전 검사

`designAnswersValid`(`console_design_choices.go:131`)는 2.1 규칙을 store와 같게 검사한다. store가 writer 잠금 안에서 같은 규칙을 다시 적용한다.

### 2.4 설계자 문맥

packet은 바꾸지 않는다(1-8). 답 턴의 첨부는 그 턴이 이번 입력일 때 `# Attachments`와 이미지로, 지난 턴이면 Conversation의 첨부 이름과 §20.4 예산 안 본문으로 실린다.

### 2.5 HTTP 본문 한도

- 요청 본문 한도는 첨부 계약과 따로 경로 목록으로 정해진다(1-10). 첨부를 받는 경로가 늘면 그 목록도 함께 늘어야 한다. 이 Goal에서 첨부를 새로 받는 경로는 `/design/choice/answer` 하나다.
- `cmd/theora/console_write.go`의 16 MiB 목록에 `/design/choice/answer`를 더한다. 값은 `/design/send`와 같다. 턴 첨부 합 10 MiB의 base64(약 13.4 MiB), 글 32 KiB, JSON 필드가 그 안에 들어간다. 새 값을 만들지 않는다.
- 16 MiB를 넘는 본문은 지금처럼 `consoleBody`가 400으로 거부한다. 질문 소비 전이므로 질문은 미답으로 남는다. 첨부 개수·크기·형식 판정은 2.1의 store 규칙이 한다.
- 다른 경로의 한도는 바꾸지 않는다.

## 3. 답한 카드

- 답한 카드(`design-choice-done`) 안에 `✓ <제목>: <답>` 줄들 뒤에 답 턴의 첨부 미리보기(기존 `attachments()`)와, 오른쪽 아래 정렬의 상태 줄 `design-choice-meta`를 둔다. 상태 줄은 보낸 시각 `<time>`·`결정 카드에 답함`·`[data-delivery=<답 턴 id>]` 순서다. 시각이 없으면 시각만 뺀다.
- 답 턴(kind `answer`)의 article은 사용자 영역(`design-user`)을 그리지 않는다. 날짜 구분선과 설계자 답 영역은 그대로 그린다. `paintQueue`는 문서 전체에서 `[data-delivery]`를 찾으므로 카드 안 표시도 지금처럼 `반영됨` 등으로 갱신된다.
- 모양은 [UI 디자인 표준](../../docs/core/ui-design-standard.md) §3.3 글자·§3.4 간격·§3.2 상태 색을 따른다. 상태 줄은 지금 `.design-queue`와 같은 크기·색이다.

## 4. 대기 카드

동작은 [UI/UX 원칙](../../docs/core/uiux-principles.md) §7(지금 할 수 있는 동작만), §11(맥락을 지킵니다), §12(키보드와 보조기기), §14(쓰던 글은 지킵니다)를 따른다.

### 4.1 구조

- 바깥 `section.design-choice[data-choice]` 하나가 테두리·배경을 가진 카드다. 질문은 그 안의 `section.design-choice-question`이며 테두리 없이 위쪽 구분선으로 나뉜다.
- 질문 머리는 `button[data-choice-head]`이고 `aria-expanded`로 열림을 알린다. 닫힌 답한 질문의 머리는 `✓ <제목>: <답 요약>`이다. 요약은 선택지 label, 덧붙인 글이 있으면 ` — <글>`, 첨부가 있으면 ` · 첨부 <n>`이다.
- 카드 아래 `div.design-choice-foot` 안 오른쪽에 `[data-choice-send]`(`선택 보내기`)를, 왼쪽에 `[data-choice-error]`를 둔다.

### 4.2 열고 닫기

- 처음에는 첫 미답 질문이 열린다. 한 번에 한 질문만 열린다.
- 닫힌 질문의 머리를 누르면 그 질문이 열리고 다른 질문은 닫힌다. 열린 질문의 머리를 누르면 닫히고 열린 질문이 없게 된다. 답은 바뀌지 않는다.
- 보내는 중이거나 재확인 대기 중에는 지금처럼 바꾸지 않는다.

### 4.3 선택지와 덧붙이기

- 열린 질문은 선택지들과 `직접 입력`, 그 아래 글 칸 `textarea[data-choice-note]`, 첨부 버튼, 첨부 칩을 보인다. 글 칸과 첨부는 선택지나 `직접 입력`을 고른 뒤에 보인다.
- 선택지를 고르면 그 질문은 열린 채로 있고 글 칸의 이름은 `덧붙이기 (선택)`이다. 선택지 답은 글이 비어도 성립한다.
- `직접 입력`을 고르면 글 칸의 이름은 `직접 입력`이다. 글이나 첨부가 하나 이상 있어야 답이 성립한다.
- 미답 질문이 남아 있으면 글 칸 아래 `다음 질문` 버튼이 보인다. 누르면 이 질문을 닫고 다음 미답 질문을 연다.
- 선택지를 바꿔도 그 질문의 글·첨부는 유지한다.

### 4.4 첨부

- 첨부 버튼은 숨은 file input을 열고, 글 칸의 붙여넣기 중 이미지 파일은 첨부로 받는다(composer의 `onpaste`와 같은 판정).
- 파일 읽기·이미지 축소·미리보기는 `readFile`·`imagePreview`(`26-files.js:34-73`)를 그대로 쓴다.
- 한 카드 전체에 5개, 합 10 MiB, text 256 KiB를 넘기면 그 파일을 넣지 않고 카드 오류 줄에 `첨부는 한 카드에 5개까지입니다` 같은 이유를 보인다. 칩의 제거 버튼으로 뺄 수 있다.

### 4.5 하단 입력창

- 대기 카드가 있는 동안 하단 입력창·첨부·전송은 지금처럼 잠기고 작성값·첨부는 그대로 남는다. 카드 입력이 하단 입력창 값을 치우거나 되돌리는 처리(`startTyping`·`endTyping`)는 없앤다.
- 하단 전송 버튼은 대기 카드가 있으면 숨긴다. 안내 줄은 `결정 카드에 먼저 답하세요 · 작성 중인 메시지와 첨부는 유지됩니다`(모두 답했으면 `모두 답했습니다 · 선택 보내기`)다.

### 4.6 보내기

- `선택 보내기`는 모든 질문의 답이 성립하고 보내는 중이 아닐 때만 누를 수 있다. 카드 글 칸에서 Ctrl+Enter도 같은 동작이다(IME 조합 중 무시).
- 보내는 내용은 2.1 형식이다. 덧붙이기 글은 앞뒤 공백을 자른 값이 있을 때만 `text`로 보낸다. 직접 입력 글은 입력 그대로 보낸다.
- request_id 재사용·재확인·오류 표시는 지금 `answerChoice`(`28-choice.js:71-85`)를 따른다.
- 카드 작성값(선택·글·첨부)은 지금처럼 메모리에만 있고 새로고침하면 사라진다.

## 5. 문서

- DESIGN §18: 쓰기 본문 한도 문장(`18-console.md:21`)의 16 MiB 경로 목록에 `/design/choice/answer`를 더한다(2.5).
- DESIGN §20.5: 질문 카드 구조·열고 닫기·덧붙이기·카드 안 직접 입력과 첨부·카드 안 보내기(4), 답 규칙과 답 턴 글 형식·첨부 저장(2.1·2.2), 답한 카드 안 상태 줄(3)을 지금 동작으로 고쳐 쓴다.
- DESIGN §20.9: 답 턴의 오른쪽 작은 줄 대신 답한 카드 안 상태 줄로 고쳐 쓴다.
- DESIGN §20.10: 본문 한도 문장(`20-design-chat.md:200`)의 16 MiB 경로에 `/design/choice/answer`를 더하고, `/design/choice/answer` 행(`:212`)을 2.1 형식으로 고친다.
- `docs/core/TESTS.md`: DesignDecisions·ConsoleDesign 계약 문장에 답의 덧붙인 글·첨부와 답 API의 16 MiB 본문을 더한다.

## 6. 하지 않는 것

1. 모델이 만드는 결정 카드 형식(질문·선택지·추천)과 설계자 계약은 바꾸지 않는다. 선택지별 "글 필수" 표시는 두지 않는다.
2. Telegram의 결정 카드 처리는 바꾸지 않는다.
3. 카드 작성값을 IndexedDB 등에 저장해 새로고침 뒤 되살리지 않는다.
4. 설계 packet·첨부 예산(§20.4)과 첨부 형식 제한(§20.2)은 바꾸지 않는다.
5. 질문 수 상한(1~4)과 답한 카드의 `✓` 줄 나누기 규칙(옛 형식 포함)은 그대로다.
6. 일반 대화 턴의 상태 줄 위치와 대화 간격은 바꾸지 않는다.
7. 본문 한도를 경로 목록 대신 첨부 계약에서 끌어내는 구조 변경은 하지 않는다. `/design/choice/answer` 밖 경로의 한도도 바꾸지 않는다.

## 7. Task

순서: `answer-files`와 `answered-meta`는 서로 기다리지 않지만 같은 DESIGN 파일을 고쳐 엔진이 차례로 돌린다. `card-input`은 둘 뒤다.

1. **`answer-files` — 결정 카드 답에 덧붙인 글과 첨부를 받는다** (약 170줄) — §2, §5. 읽을 절: DESIGN §3, §18, §20.2, §20.4, §20.5, §20.10. 부족한 것: 1-3(서버), 1-4, 1-8, 1-9(§20.5 답 규칙·§20.10), 1-10.
   - 완료 조건 테스트:
     - `TestDesignDecisions/DesignChoiceNoteFiles`(`core/store/contract_design_decisions_test.go`): 두 질문 카드에 `[{OptionID:"a",Text:"이 부분 수정"},{Text:"화면 참고",Files:1}]`과 png 하나로 답하면 답 턴 글이 `<제목1>: <label a> — 이 부분 수정\n<제목2>: 화면 참고 (첨부: shot.png)`이고 `DesignAttachments`에 그 png가 답 턴 id로 한 번 있다. 같은 request_id 재요청은 같은 턴을 돌려주고 첨부가 늘지 않는다. 같은 request_id에 다른 png bytes는 오류다. 첨부만 있는 직접 입력 답은 `<제목>: (첨부: shot.png)`로 수용된다. 무효 입력(`Files` 합 불일치, 공백만인 `Text`, 답 없음, 첨부 6개, MIME 불일치 png)은 오류이고 질문은 미답(`PendingChoiceID` 유지)이며 첨부 행이 없다.
     - `TestDesignConversation/DesignerChoiceFiles`(`core/engine/contract_design_choice_files_test.go`, `core/engine/contracts_test.go`에 등록): png와 text 첨부가 있는 답 턴을 설계자가 처리할 때 provider 요청에 그 png 이미지와 text 본문이 실린다.
     - `TestConsoleDesign/ConsoleDesignChoiceFiles`(`cmd/theora/console_design_choice_files_test.go`, `cmd/theora/contracts_test.go`에 등록): 콘솔 handler에 `consolePost`로 보내 실제 쓰기 진입점(`console_write.go`의 본문 한도)을 거친다. `/design/choice/answer`에 `answers[{option_id,text},{text,attachments:[png]}]`는 200이다. 이때 png는 원래 bytes가 100 KiB 이상인 유효 이미지(가로·세로 2,000 이하, 예: 256×256 무작위 픽셀)라 요청 본문이 64 KiB를 넘는다. 상세 GET의 답 턴에 첨부가 있으며 `/api/design/attachment/<id>`가 같은 bytes를 돌려준다. 16 MiB를 넘는 본문은 400이고 질문은 미답이다. 최상위 `attachments`는 400, 답별 MIME 불일치 png는 400이고 질문은 미답이다.
   - 변경 허용 경로: `core/store/design_choices.go`, `core/store/contract_design_decisions_test.go`, `cmd/theora/console_design_choices.go`, `cmd/theora/console_write.go`, `cmd/theora/console_design_choice_files_test.go`, `cmd/theora/contracts_test.go`, `core/engine/contract_design_choice_files_test.go`, `core/engine/contracts_test.go`, `docs/core/design/18-console.md`, `docs/core/design/20-design-chat.md`, `docs/core/TESTS.md`.
   - touches: `core/store/design_choices.go`, `cmd/theora/console_design_choices.go`, `cmd/theora/console_write.go`, `docs/core/design/18-console.md`, `docs/core/design/20-design-chat.md`.
   - deps: 없음.

   brief — 왜: 선택지와 글을 함께 줄 수 없고 답에 첨부를 받지 않으며 답 API 본문이 64 KiB로 묶여 있어, "수정하고 싶은 부분"을 적거나 스크린샷을 보낼 길이 없다. 무엇을: 답마다 선택지·글·첨부를 함께 받아 답 턴에 저장하고 설계자가 그 글과 이미지를 받게 하며, 답 API가 `/design/send`와 같은 16 MiB 본문을 받게 한다. 어떻게: `DesignAnswer`에 `Files`를 더하고 콘솔이 답별 첨부를 턴 첨부로 이어 붙이며, store는 기존 첨부 검사·hash·`insertDesignAttachments`를 답 턴에 그대로 쓰고, `console_write.go`의 16 MiB 경로 목록에 답 경로를 더한다. packet은 이번 턴 첨부를 이미 고르므로 바꾸지 않는다.

2. **`answered-meta` — 답한 카드 안에 시각과 상태를 둔다** (약 60줄) — §3, §5. 읽을 절: DESIGN §3, §20.5, §20.9, [UI 디자인 표준](../../docs/core/ui-design-standard.md) §3.2·§3.3·§3.4. 부족한 것: 1-1, 1-9(§20.9와 §20.5의 답한 카드 문장).
   - 완료 조건 테스트: `TestConsoleScreen/rowsBrowser`(`cmd/theora/console_rows_test.mjs`): 답한 카드 `[data-choice="71"]` 안 `.design-choice-meta`의 자식이 `time`(답 턴 `created_at`)·`결정 카드에 답함`·`[data-delivery="72"]`(`작업 종료`) 순서다. 답 턴 72에는 `[data-message="72:user"]`와 카드 밖 `.design-queue`가 없다. 답 턴에 첨부가 있으면 그 `.design-file` 링크가 카드 안에 있다. 일반 턴 71의 사용자 말풍선과 상태 줄은 그대로다.
   - 변경 허용 경로: `cmd/theora/console/design.js.d/00-templates.js`, `cmd/theora/console/console.css.d/38-design.css`, `cmd/theora/console_rows_test.mjs`, `docs/core/design/20-design-chat.md`.
   - touches: `cmd/theora/console/design.js.d/00-templates.js`, `cmd/theora/console/console.css.d/38-design.css`, `docs/core/design/20-design-chat.md`.
   - deps: 없음.

   brief — 왜: 답한 카드는 질문 턴에, 상태 줄은 다음 턴에 있어 둘 사이에 대화 간격이 낀다. 무엇을: 상태 줄과 답 첨부를 카드 안 오른쪽 아래로 옮기고 답 턴의 사용자 영역을 그리지 않는다. 어떻게: `decisionCard`가 이미 찾는 답 턴으로 시각·라벨·`data-delivery`를 그리고, `turnRequest`는 answer 턴을 비우며 기존 `paintQueue`가 전달 상태를 채운다.

3. **`card-input` — 대기 카드를 한 카드로 하고 카드 안에서 답을 쓴다** (약 250줄) — §4, §5. 읽을 절: DESIGN §3, §20.5, §20.9, [UI/UX 원칙](../../docs/core/uiux-principles.md) §7·§11·§12·§14, [UI 디자인 표준](../../docs/core/ui-design-standard.md) §3.4·§3.6·§5.4·§5.5·§5.7. 부족한 것: 1-2, 1-3(화면), 1-5, 1-6, 1-7, 1-9(§20.5의 대기 카드 문장).
   - 완료 조건 테스트: `TestConsoleScreen/rowsBrowser`(`cmd/theora/console_rows_test.mjs`)의 대기 카드 단언을 다음으로 바꾼다.
     - 대기 카드는 `.design-choice` 하나이고 질문 section에는 `.design-choice` 클래스가 없으며, `[data-choice-send]`는 그 카드의 `.design-choice-foot` 안에 있다.
     - 열린 질문의 `[data-choice-head]`를 누르면 `aria-expanded="false"`이고 어떤 질문의 fieldset도 보이지 않는다. 다시 누르면 열리고 답은 그대로다.
     - 선택지를 고르면 그 질문이 열린 채 `[data-choice-note]`가 보인다. 글을 쓰고 `다음 질문`을 누르면 머리가 `✓ <제목>: <label> — <글>`로 접히고 다음 질문이 열린다.
     - `직접 입력`에서 카드 글 칸에 쓰고 카드 file input으로 png를 넣으면 미리보기 칩이 생긴다. 하단 `design-text`는 disabled이고 값 `카드 전 작성값`이 그대로다.
     - 보낸 payload의 answers가 `[{option_id:'a',text:'<글>'},{text:'<글>',attachments:[{name,mime,data}]}]`이다. 첨부만 있는 직접 입력도 답으로 세어 보내기가 켜진다.
     - 여섯 번째 파일은 들어가지 않고 카드 오류 줄에 이유가 보인다.
     - 카드 글 칸 Ctrl+Enter가 모두 답한 카드를 보낸다. 5xx 뒤 재확인은 같은 request_id다.
   - 변경 허용 경로: `cmd/theora/console/design.js.d/00-templates.js`, `cmd/theora/console/design.js.d/28-choice.js`, `cmd/theora/console/design.js.d/30-send.js`, `cmd/theora/console/design.js.d/26-files.js`, `cmd/theora/console/design.js.d/14-draw.js`, `cmd/theora/console/console.css.d/38-design.css`, `cmd/theora/console_rows_test.mjs`, `cmd/theora/rows_dom.mjs`, `docs/core/design/20-design-chat.md`.
   - touches: `cmd/theora/console/design.js.d/00-templates.js`, `cmd/theora/console/design.js.d/28-choice.js`, `cmd/theora/console/design.js.d/30-send.js`, `cmd/theora/console/console.css.d/38-design.css`, `docs/core/design/20-design-chat.md`.
   - deps: `answer-files`, `answered-meta`.

   brief — 왜: 질문마다 따로 카드이고 열린 질문을 닫을 수 없으며, 선택지에 글을 붙일 수 없고 직접 입력이 하단 입력창을 빌려 첨부가 잠기고 보내기가 카드 밖에 있다. 무엇을: 한 카드 안에서 질문을 접고 펴며 선택지·덧붙이기·직접 입력·첨부를 쓰고 카드 안 버튼으로 보낸다. 어떻게: `choiceState`에 질문별 글·첨부를 두고 `paintChoice`가 머리 토글·글 칸·칩을 그리며, 파일은 `readFile`·`imagePreview`를 재사용하고 하단 입력창 차용(`startTyping`·`endTyping`)을 없앤 뒤 `answerChoice`가 §2.1 형식으로 보낸다.
