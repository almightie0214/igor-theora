# 목업 틀을 테두리로 하고 새 대화 입력·모델을 지킨다 (chat-frame-keep)

설계 대화의 svg/html 목업은 콘솔이 그리는 얇은 테두리 안에 배경 없이 보이고, 새 대화는 프로젝트를 바꿔도 작성 글·첨부·모델 선택을 잃지 않으며 어느 기기에서든 마지막으로 직접 고른 모델·추론·Fast로 시작한다.

## 0. 결과

**처음 요청.** "html 목업을 보여주는 영역은 배경 없이 테두리만 있는 게 좋겠다. html의 디자인 요소를 방해한다." "입력란에 글을 쓰고 프로젝트를 선택하면 초기화되는 것을 고치고 싶다." "채팅 모델 기본값은 고정이 아니라 마지막 채팅에서 **선택했던** 값으로. 사용했던이 아니라 선택했던."

**사람의 결정.**
- 목업 배경: 콘솔이 테두리를 그리고, 설계자 지시에 "목업 바깥 상자에 배경을 칠하지 않는다"를 더한다(둘 다).
- 마지막 선택: 서버에 저장한다. 다른 기기의 콘솔, Telegram의 새 대화방, retro 상담 시작 창의 기본값도 이 값이다.
- 세 가지를 Goal 하나로 묶는다.

**결과(관찰 가능한 상태).**
1. 답·초안의 svg/html 그림은 1px `--line` 테두리와 둥근 모서리(`--r-lg`)의 틀 안에 보이며, 콘솔은 틀과 그림 뒤에 배경을 칠하지 않는다. 설계자 지시는 그림의 가장 바깥 요소에 배경을 칠하지 말라고 한다.
2. 새 대화 입력란에 글·첨부를 넣고 프로젝트를 바꿔도 글·첨부·모델·추론·Fast가 그대로이고, 그 프로젝트로 보낸다.
3. 새 대화(콘솔 새 대화, 모델이 아직 없는 Telegram 방, retro 상담 시작 창)는 사람이 모델 선택에서 마지막으로 고른 모델·추론·Fast로 시작한다. 고른 곳이 다른 기기여도, 이미 열려 있던 콘솔이 새 대화를 시작하는 순간의 서버 값을 쓴다. 다른 대화를 열어 보거나 보내기만 해서는 이 값이 바뀌지 않는다. 고른 적이 없거나 그 선택을 지금 고를 수 없으면(보일 모델에서 빠짐 등) reviewer 첫 항목으로 시작한다. 이미 쓰고 있는 새 대화의 선택은 다른 기기의 이후 고름으로 바뀌지 않는다.

**확인 방법.**
- 리뷰 전 필수(각 Task의 구현자, attempt worktree의 candidate gate 안, 증거는 gate 기록):
  - `go test ./core/agent -run '^TestRoleFiles$' -count=1` — 설계자 지시 문장과 계약 길이 상한(Task `visual-frame`).
  - `go test ./cmd/theora -run '^TestConsoleDesignRoomModels$' -count=1` — 서버의 마지막 선택 기록·초기값(Task `last-pick-store`).
  - `go test ./cmd/theora -run '^(TestConsoleNavigation|TestConsoleInbox)$' -count=1` — 프로젝트 전환 뒤 작성값·모델 유지, 다른 기기 고름의 반영, 앞선 고름 저장과 설정 읽기의 순서, retro 창 초기값(Task `new-chat-keep`).
  - 설계자가 등록 전 main `5330a2d1`에서 `go test ./cmd/theora -run '^(TestConsoleNavigation|TestConsoleInbox|TestConsoleDesignRoomModels)$' -count=1`과 `go test ./core/agent -run '^TestRoleFiles$' -count=1`을 실행해 둘 다 exit 0을 확인했다(확장 전 기준선).
- 착륙 뒤 운영 관찰 1(소유자: 운영 세션, 환경: [REVIEW-PROTOCOL §8](../core/REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자)의 headless Chromium 1440×900·390×844 × 라이트·다크, 증거: `.theora/evidence/chat-frame-keep/` 캡처와 확인한 항목·확인하지 못한 항목): html 목업이 있는 답에서 틀이 1px `--line`·모서리 8이고 콘솔 배경이 없는지, 그림이 틀 안쪽 여백 안에서 잘리지 않는지, 새 대화에 글·첨부를 넣고 프로젝트를 바꾼 뒤 남아 있는지 본다. 기준은 [UI 디자인 표준](../core/ui-design-standard.md) §9와 [UI/UX 원칙](../core/uiux-principles.md) '검수할 때'다.
- 착륙 뒤 운영 관찰 2(실제 한글 IME 입력, 소유자·환경·증거는 등록 전에 사람이 정한다. 제안: 사용자 본인이 착륙 뒤 실제 콘솔에서 한글로 입력하고 프로젝트를 바꾼 뒤 글이 남는지 확인하고, 대화에 결과를 답한다).

## 1. 부족한 것

1-1. 목업 iframe에는 틀이 없다. `.md-visual{width:100%;border:0;display:block}`(`cmd/theora/console/console.css.d/00-tokens.css:1`)이고 그림 문서의 body는 `background:transparent`다(`cmd/theora/console/views.js.d/02-markdown.js:44`). 즉 콘솔은 배경을 칠하지 않으며, 스크린샷의 색 면은 모델이 HTML 바깥 상자에 직접 칠한 것이다(관찰: 콘솔 코드에 그 색이 없음).
1-2. 설계자 지시에 바깥 배경에 관한 말이 없다(`roles/designer/agent.md:11`). 이 문장은 `core/agent/contract_role_files_test.go:115`가 그대로 고정한다. `agent.md`+`theora.md`는 상한 20,000자(`contract_role_files_test.go:219-220`)에 대해 19,864자다(직접 잰 값: PowerShell 문자열 길이 17,732+2,132, UTF-16 단위라 rune 수는 이 값 이하). 그래서 더할 수 있는 글은 약 130자뿐이다.
1-3. UI 표준은 섹션을 테두리 상자로 만드는 것을 금지하고 예외에 그림 틀이 없다(`docs/core/ui-design-standard.md:446`). DESIGN §20.9의 그림 문장도 틀을 말하지 않는다(`docs/core/design/20-design-chat.md:196`).
1-4. 새 대화의 작성값 키가 프로젝트마다 다르다. `composeKey`는 시작 프로젝트면 `0`, 아니면 `<project>:0`이다(`cmd/theora/console/design.js.d/10-compose.js:6`). 프로젝트 선택은 다른 출처의 새 대화로 이동하고(`14-draw.js:69`) 그 키의 작성값을 읽는다(`14-draw.js:49`). 그래서 빈 입력이 나온다. DESIGN이 이 분리를 규칙으로 적고(`20-design-chat.md:164`), 테스트가 바꾼 뒤 빈 입력을 단언한다(`cmd/theora/console_route_design_source_test.mjs:24-29`).
1-5. 대화 이동마다 첨부와 모델 선택이 초기화된다. 다른 대화로 가면 `files=[]`이고 모델을 방 모델 또는 reviewer 첫 항목으로 다시 정한다(`14-draw.js:28-33`). `setRoomModel`은 "사람이 고름" 표시(`modelDirty`)도 지운다(`24-models.js:18-22`).
1-6. 새 대화에서 모델을 골라도 서버에 가지 않는다. `saveModel`은 chat이 없으면 돌아간다(`24-models.js:26`). 서버도 `chat`이 0 이하이면 400이다(`cmd/theora/console_design_models.go:32`, 테스트 `console_design_models_test.go:133`).
1-7. 초기 모델은 늘 reviewer 첫 항목이다(`cmd/theora/console_design_choices.go:38-51`). 같은 함수를 상세 표시(`console_design_models.go:17`), 모델 생략 입력(`console_design_choices.go:26-35`), Telegram 입력(`cmd/theora/telegram_assistant.go:28`)이 쓴다. DESIGN도 그렇게 적는다(`20-design-chat.md:43`, `:182`).
1-8. `/api/settings`에 초기 모델이 없다(`cmd/theora/console_settings.go:103`). 화면은 새 대화 모델을 `settings.roles.reviewer[0]`에서 가져온다(`14-draw.js:32`, `24-models.js:6`).
1-9. retro 상담 시작 창도 reviewer 첫 항목으로 시작한다(`cmd/theora/console/console.js.d/24-inbox.js:83-84`, `docs/core/design/19-notify.md:35`). 창은 열 때마다 `/api/settings`를 읽는다(`24-inbox.js:80`).
1-10. 설정 디렉터리의 별도 파일 표에 마지막 선택 파일이 없다(`docs/core/design/11-config.md:111-116`).
1-11. 설계 화면은 진입 때만 `/api/settings`를 읽고 화면 안 대화 이동에는 다시 읽지 않는다(`14-draw.js:10`의 `entering?get('/api/settings'):null`, `20-design-chat.md:182`). 그래서 서버에 기록한 마지막 선택을 이미 열린 콘솔이 새 대화 시작 때 알 방법이 없다. 다른 기기에서 고르거나 보일 모델을 바꾼 결과가 반영되지 않는다. 또 모델 저장은 `modelWrites` 큐로만 직렬화되고(`24-models.js:23-30`; 실패는 `.catch(fail)`로 잡혀 큐가 이어진다), 이동(`navigate`, `cmd/theora/console/console.js.d/08-route-apply.js:79-90`)과 그리기는 그 큐를 기다리지 않는다. 그래서 설정을 다시 읽게 하더라도, 고른 직후 새 대화를 열면 그 읽기가 방금 고른 값의 저장보다 먼저 서버에 닿아 이전 값을 받을 수 있다.

재사용할 기존 동작(관찰): 방 모델이 비어 있으면 첫 입력 수용이 입력 모델을 방에 저장한다(`core/store/design_models.go:29-37`). 그래서 모델 없는 방은 첫 입력 전에만 있다. 모델 검증은 `designModel`이 한다(`cmd/theora/console_design.go:395-421`). 설정 디렉터리 파일 경로는 `settingsFileIn`이다(`cmd/theora/project.go:187`). 설정 응답은 로컬 설정·store만 읽는다(`profiles=1`일 때만 외부 갱신, `cmd/theora/console_retro.go:72-82`). 그리기 순번(`drawSequence`, `14-draw.js:2-3`)이 지난 그리기의 응답을 버린다. 모델 저장은 `modelWrites`로 직렬화되고 실패해도 큐가 끝난다(`24-models.js:28-30`). 테스트 fixture의 `apiOverrides` 값은 Promise여도 된다(`cmd/theora/console_dom_fixture.mjs:169`의 `await`). 그래서 늦은 응답과 거부되는 응답을 fixture 수정 없이 만들 수 있다.

## 2. 목업 틀

1. `mdVisual`은 iframe을 `<div class="md-visual-frame">`로 감싼다. 틀은 1px `--line` 테두리, `--r-lg`, 안쪽 여백 8·12, 배경 없음, `overflow:hidden`이다. iframe 자체는 지금처럼 테두리 없이 폭 100%이고, 그림 문서의 body도 지금처럼 margin 0·배경 투명이다. 높이 메시지 처리(`console.js.d/08-route-apply.js:95`)는 `iframe.md-visual`을 그대로 찾으므로 바꾸지 않는다. 200,000자 초과 블록은 지금처럼 코드 블록이며 틀을 두지 않는다.
2. UI 표준에 "Markdown 그림 틀"을 컴포넌트로 적고(§5에 한 항목), §10 금지 목록의 예외에 그림 틀을 더한다. 그림은 콘솔 밖에서 만든 시각물이라 본문과의 경계가 필요하고, 면을 칠하면 그림의 색을 방해하기 때문이다.
3. 설계자 지시(`roles/designer/agent.md:11`) 문장에 다음 뜻을 더한다: 콘솔이 그림 둘레에 틀을 그리므로 가장 바깥 요소에는 배경을 칠하지 않는다. 1-2의 여유 때문에 문장 순증가는 100자 이하로 한다(예: ` The console frames it, so leave the outermost element unpainted.`). `contract_role_files_test.go`의 designer 기대 문장을 같은 문장으로 바꾸며, 같은 테스트의 길이 검사(`:219`)가 상한을 지킨다.

## 3. 마지막으로 고른 모델 기록(서버)

1. **저장 위치.** 시작 프로젝트의 설정 디렉터리 `design-model.json`(`settingsFileIn(home,"design-model.json")`). 내용은 `{provider,model,effort,service_tier}` 하나다(빈 tier는 생략). 창(`context_tokens`)은 저장하지 않고 읽을 때 계산한다. 설정 디렉터리에 두어 `project.settings`를 공유하는 모든 프로젝트와 모든 기기가 같은 값을 본다. `theora.json`에 넣지 않는 이유: 고를 때마다 설정 판본(revision)과 엔진의 설정 다시 읽기를 바꾸지 않기 위해서다. 쓰기는 같은 디렉터리 0600 임시 파일 + rename이며 동시 저장은 마지막 쓰기가 남는다.
2. **기록 경로.** `POST /design/model`이 `chat:0`을 받는다. `chat:0`은 "새 대화에서 고름"이며 방을 만들거나 바꾸지 않고 검증 뒤 파일만 쓴다. `chat>0`은 지금처럼 방 선택을 저장한 뒤 같은 값을 파일에 쓴다. 검증은 둘 다 지금의 `designInputModel`/`designModel`이다. 응답은 `{chat, model}`(model은 창을 포함한 해석값)이다. 음수 chat·잘못된 모델은 400이고 파일을 바꾸지 않는다. 방 저장 뒤 파일 쓰기가 실패하면 500이며 방 선택은 남는다(다음 고름이 다시 쓴다). 응답은 파일 쓰기가 끝난 뒤에 보낸다. 그래서 응답을 받은 화면이 그 뒤에 보낸 `/api/settings`는 그 기록을 본다(§4-3). 전송·질문 답·대기 수정·상세 읽기는 파일을 쓰지 않는다. "사용"이 아니라 "선택"만 기록한다는 사람의 결정 때문이다.
3. **초기값 해석.** `designInitialModel(project)`이 먼저 파일을 읽어, 해석되고 지금 설정으로 `designModel`과 같은 검사(보일 모델 목록 포함·effort·tier 검사·창 계산)를 통과하면 그 값을 쓴다. 파일이 없거나, JSON이 아니거나, 검사를 통과하지 못하면 지금처럼 reviewer 첫 항목이다. 지난 선택이 새 대화를 막지 않게 하기 위한 대체이며, 검사 기준은 새 코드가 아니라 `designModel`의 검사를 project 인자로 함께 쓴다. 이 함수를 쓰는 모든 곳(모델 없는 방의 상세 표시, 모델 생략 입력, Telegram 입력)이 요청 시점의 같은 초기값을 얻는다.
4. **설정 응답.** `GET /api/settings`에 `design_model`을 더한다. 값은 요청 시점에 3으로 해석한 결과(창 포함)이고 해석에 실패하면 null이다. 화면이 이 값을 언제 읽고 어떻게 쓰는지는 §4-3이 정한다.

## 4. 새 대화 작성값과 모델(화면)

1. **작성값 키.** 새 대화(chat 0)의 작성값 키는 출처와 관계없이 숫자 `0` 하나다. 기존 대화의 키(`<id>`, `<project>:<id>`)와 같은 id 격리는 그대로다. 새 대화의 글은 아직 어느 프로젝트에도 속하지 않고, 프로젝트는 보낼 곳일 뿐이기 때문이다. 수용 뒤 정리(`acceptedCompose`)는 지금처럼 키 0을 비우고 새 대화 id 키로 옮긴다.
2. **시작값과 작성 중 선택의 소유 경계.**
   - 새 대화의 **시작값**은 서버가 소유한다. 그 값은 `/api/settings`의 `design_model`이다.
   - **새 대화 시작**은 이전 화면이 새 대화가 아닌 그리기다(설계 화면 진입, 기존 대화에서 새 대화로). 이 그리기는 §4-3의 순서로 `/api/settings`를 읽고, 그 응답으로 `settings`를 바꾼 뒤 §4-3이 정한 값으로 시작한다. 그래서 다른 기기의 고름과 보일 모델 변경이 다음 새 대화 시작에 반영된다. 기존 대화 사이의 이동과 대화 갱신은 지금처럼 설정을 다시 읽지 않는다.
   - **작성 중 선택**은 시작된 새 대화 화면이 소유한다. 새 대화에서 새 대화로 출처만 바뀌는 그리기(프로젝트 선택, 목록 그룹의 + 포함)는 설정을 다시 읽지 않는다. 입력부를 새로 만들더라도 메모리의 글·첨부(`files`)·모델 선택·추론·Fast·`modelDirty`를 그대로 옮기고 IndexedDB 키 0의 기록을 잇는다. 그래서 첨부 처리 중이거나 고름 저장 응답 전에 바꿔도 잃지 않는다. 열려 있는 새 대화는 다른 기기의 이후 고름으로 바뀌지 않는다. 쓰던 중에 모델이 바뀌면 사람이 고른 것을 잃기 때문이다(`docs/core/uiux-principles.md:10`).
3. **시작값 순서 규칙.** 이 화면의 고름 저장과 시작값 읽기를 하나의 순서로 묶는다. controller는 세 값을 둔다.
   - `knownStart`: 이 화면이 마지막으로 안 시작값. 이 화면의 고름이나, 6에서 쓴 설정 응답 값 중 나중 것이다.
   - `pickChange`: 이 화면의 고름 세대.
   - `pickUnsaved`: 가장 최근 고름의 저장이 실패했음.

   `saveModel`은 부를 때마다 `pickChange`를 올리고, `knownStart`를 고른 값으로, `pickUnsaved`를 false로 한다. 그 저장이 실패했고 그때 `pickChange`가 그 저장의 세대와 같으면 `pickUnsaved`를 true로 한다. 방 모델 적용(`setRoomModel`)은 셋을 바꾸지 않는다. 설정을 읽는 그리기(진입, 새 대화 시작)는 다음 순서를 따른다.
   1. 그리기를 시작할 때 `pickChange`와 그 순간의 `modelWrites`를 기억한다.
   2. 기억한 `modelWrites`가 끝난 뒤에 `/api/settings`를 요청한다. 대화 목록·상세 요청은 기다리지 않는다. 큐는 실패도 잡으므로 늘 끝난다. 그래서 이 그리기 전에 이 화면에서 고른 값은 둘 중 하나다. 저장이 성공했으면 서버 응답에 들어 있다(그 뒤 다른 기기가 고른 값이면 그 값이 마지막 고름이다). 실패했으면 `pickUnsaved`가 true다. 미완료 저장은 이 시점에 남지 않는다. 새 시간 제한은 두지 않는다.
   3. 그리기 순번이 지났으면 응답을 버린다.
   4. `pickChange`가 기억한 값과 다르면(기다리거나 읽는 사이 이 화면에서 고름) `knownStart`를 쓴다. 그 고름의 저장은 읽기 뒤에 큐에 들어가 응답에 없을 수 있기 때문이다.
   5. 아니고 `pickUnsaved`가 true이면 `knownStart`를 쓴다. 서버에 없는 사람의 마지막 고름을 잃지 않기 위해서다. 새 대화 시작이 이 값을 쓰면 `pickUnsaved`를 false로 한다. 그래서 실패한 고름은 바로 다음 새 대화 하나에만 쓰이고, 지난 실패가 다른 기기의 이후 고름 반영을 계속 막지 않는다.
   6. 아니면 응답의 `design_model`(null이면 reviewer 첫 항목)을 쓰고 `knownStart`를 그 값으로 한다.

   새 대화 시작은 이렇게 정한 값으로 모델을 정한다. 진입이 기존 대화이면 모델은 방 모델이고, 정한 값은 `knownStart`에만 남는다. 오래된 로컬 값이 서버 값을 이기는 경우는 4(읽기보다 나중의 고름)와 5(서버에 기록되지 않은 마지막 고름, 한 번)뿐이다.
4. **조회 실패.** 진입 때의 설정 조회 실패는 지금처럼 화면 오류다. 기존 대화에서 새 대화로 갈 때의 조회 실패는 이동을 막지 않는다. 이전 `settings`를 유지하고 `knownStart`(없으면 reviewer 첫 항목)로 시작하며, `pickUnsaved`를 false로 한다. `knownStart`는 이 화면이 마지막으로 받은 서버 값과 마지막 고름 중 나중 것이라 조회 없이 알 수 있는 가장 새 값이다. 설정 읽기 하나의 실패가 새 대화 쓰기를 막지 않게 하기 위해서다. 오류는 지금의 `fail` 경로로 알린다.
5. **새 대화의 고름 저장.** `saveModel`은 새 대화에서도 `/design/model`에 `{chat:0, model}`을 보낸다. 출처는 지금의 대화 출처(`post`)이며, 서버는 출처와 관계없이 시작 프로젝트 설정 디렉터리에 쓴다. 실패는 지금처럼 오류로 알리고 화면 선택은 남는다.
6. **retro 상담 시작 창.** 창은 열 때마다 `/api/settings`를 읽으므로(`24-inbox.js:80`) 그 응답의 `design_model`을 초기값으로 쓴다. 없으면 reviewer 첫 항목이다. 창 안의 고름은 지금처럼 그 창에서만 쓰며 마지막 고름으로 기록하지 않는다(§6-3).

## 5. 바꾸는 DESIGN 절

- §20.9의 그림 틀 문장(`:196`)은 Task `visual-frame`이 고친다.
- §20.9의 나머지는 Task `new-chat-keep`이 고친다.
  - 새 대화 작성값 키(`:164`).
  - 모델 선택 문단(`:182`)의 "진입 때 `/api/settings`를 한 번 읽고 … 다시 읽지 않는다", "새 방의 선택은 첫 전송 때 저장한다", "없으면 reviewer 첫 항목". §4-2·4-3·4-4의 시작값 읽기 시점·작성 중 선택 소유·시작값 순서 규칙으로 바꾼다.
- §20.2: 초기 모델 문장(`:43`) — Task `last-pick-store`.
- §20.10: `/design/model` 행과 `/api/settings`의 `design_model` — Task `last-pick-store`.
- §11.6: 별도 파일 표에 `design-model.json` 한 줄 — Task `last-pick-store`.
- §19.2: retro 창 초기값(`19-notify.md:35`) — Task `new-chat-keep`.

## 6. 하지 않는 것

1. 이미 저장된 답 속 목업의 배경은 그대로 보인다. 콘솔이 모델 HTML의 배경을 지우거나 덮어쓰지 않는다(그림 문서를 고치는 것은 그림의 의도를 바꿀 수 있다).
2. 이전 판에서 다른 프로젝트 새 대화 키(`<project>:0`, `:0`)에 남은 미전송 작성값은 키 0으로 옮기지 않는다. 지우지도 않는다.
3. retro 상담 시작 창에서 고른 값은 마지막 고름으로 기록하지 않는다.
4. 엔진의 자동 revise가 모델 없는 방에 reviewer 첫 항목을 쓰는 경로(`core/engine/design_review.go:374-385`)는 바꾸지 않는다. 방은 첫 입력 때 모델이 저장되므로(`core/store/design_models.go:29-37`) revise가 닿는 방은 이미 모델이 있다.
5. Telegram에서 이미 모델이 있는 방, 콘솔의 기존 대화 모델은 바꾸지 않는다. 마지막 고름은 새 대화의 시작값일 뿐이다.
6. 열려 있는 새 대화를 다른 기기의 고름에 맞춰 실시간으로 바꾸지 않는다(이벤트 구독·주기 조회 없음). 반영 시점은 다음 새 대화 시작이다(§4-2).
7. 프로젝트 선택칸의 위치·모양은 바꾸지 않는다(다른 대화에서 설계 중).
8. 기기별·프로젝트별로 다른 마지막 고름은 두지 않는다. 설정 디렉터리 하나에 하나다.
9. 실패한 고름 저장을 자동으로 다시 보내지 않고, 설정 읽기가 앞선 저장을 기다리는 데 새 시간 제한을 두지 않는다. 다음 고름이 다시 기록하며, 저장 요청의 끝은 지금의 `post` 경로가 정한다.
10. 다른 브라우저 탭·기기 사이에 서로의 진행 중 저장을 기다리게 하지 않는다. 기기 사이 순서는 서버 파일의 마지막 쓰기가 정한다(§3-1).

## 7. Task

1. **`visual-frame` — 목업을 테두리 틀 안에 배경 없이 그린다** (약 50줄) — §2, §5. 부족한 것: 1-1, 1-2, 1-3. 완료 조건 테스트: `TestRoleFiles`(`core/agent`)의 designer 기대 문장을 §2-3의 새 문장으로 바꾼다. 설계자 계약이 "그림의 가장 바깥 요소에 배경을 칠하지 않는다"는 지시를 담지 않으면 실패하고, `agent.md`+`theora.md`가 20,000자를 넘어도 실패한다(기존 길이 검사). 틀의 모양(테두리·모서리·여백·배경 없음)은 DESIGN §3.3에 따라 UI 모양 단언을 두지 않고 착륙 뒤 운영 관찰 1로 확인한다. 리뷰 전 필수: `go test ./core/agent -run '^TestRoleFiles$' -count=1`(candidate gate의 affected 패키지 테스트 안). 변경 허용 경로: `cmd/theora/console/views.js.d/02-markdown.js`, `cmd/theora/console/console.css.d/00-tokens.css`, `roles/designer/agent.md`, `core/agent/contract_role_files_test.go`, `docs/core/design/20-design-chat.md`, `docs/core/ui-design-standard.md`. touches: `cmd/theora/console/views.js.d/02-markdown.js`, `cmd/theora/console/console.css.d/00-tokens.css`, `roles/designer/agent.md`, `docs/core/design/20-design-chat.md`, `docs/core/ui-design-standard.md`. deps: `chat-project-groups/chat-groups`.

   brief — 왜: 목업이 틀 없이 본문에 붙고 모델이 칠한 바깥 배경이 그림의 디자인을 가린다. 무엇을: 콘솔이 배경 없는 1px 틀을 그리고 설계자에게 바깥 배경을 칠하지 말라고 지시한다. 어떻게: `mdVisual`이 iframe을 틀 div로 감싸고 `00-tokens.css`에 틀 규칙을 둔다. 높이 메시지 처리와 sandbox 경계는 그대로 둔다. 설계자 문장은 계약 길이 여유(약 130자) 안에서 100자 이하로 더한다. UI 표준 §5·§10과 DESIGN §20.9 문장을 같은 Task에서 고친다.

2. **`last-pick-store` — 마지막으로 고른 모델을 서버에 기록한다** (약 150줄) — §3, §5. 부족한 것: 1-6(서버), 1-7, 1-8(서버), 1-10. 완료 조건 테스트: `TestConsoleDesignRoomModels`(`cmd/theora/console_design_models_test.go`)에 하위 검사 `last pick`을 더해 다음을 단언한다.
   - (a) 파일이 없으면 `/api/settings`의 `design_model`과 모델 없는 방 상세의 model이 reviewer 첫 항목(`first`, 창 1234)이다.
   - (b) `/design/model {"chat":0,"model":<second/low/priority>}`가 200이고 응답 model 창이 2345이며 대화 수가 그대로다. 응답을 받은 시점에 설정 디렉터리 `design-model.json`이 있고 provider·model·effort·service_tier만 담는다. 이어서 `design_model`과 모델 없는 방 상세가 `second`이고, model 없는 `/design/send` chat 0의 턴·방 model이 `second`다.
   - (c) 기존 방에 `/design/model`로 `first`를 저장하면 방과 `design_model`이 모두 `first`다.
   - (d) 방 상세 GET과 다른 방의 model 생략 전송은 파일 bytes를 바꾸지 않는다.
   - (e) `chat:0`에 목록 밖 모델은 400, `chat:-1`은 400이며 둘 다 파일을 바꾸지 않는다. 기존 `{"chat":0,...}`→400 줄은 이 줄들로 바뀐다.
   - (f) 설정의 `models.shown`에서 `second`를 빼면 `design_model`이 `first`로 돌아가고 chat 0 전송이 200이다.
   - (g) 파일 내용이 JSON이 아니면 `design_model`이 `first`다.
   - (h) Telegram 입력이 쓰는 `designInputModel(ctx,nil,s,<모델 없는 Telegram 방>)`이 기록된 선택을 돌려준다.

   리뷰 전 필수: `go test ./cmd/theora -run '^TestConsoleDesignRoomModels$' -count=1`(candidate gate의 `cmd/theora` 묶음 안). 변경 허용 경로: `cmd/theora/console_design_models.go`, `cmd/theora/console_design_choices.go`, `cmd/theora/console_design.go`, `cmd/theora/console_settings.go`, `cmd/theora/console_design_models_test.go`, `docs/core/design/20-design-chat.md`, `docs/core/design/11-config.md`, `docs/core/TESTS.md`. touches: `cmd/theora/console_design_models.go`, `cmd/theora/console_design_choices.go`, `cmd/theora/console_design.go`, `cmd/theora/console_settings.go`, `docs/core/design/20-design-chat.md`, `docs/core/design/11-config.md`, `docs/core/TESTS.md`. deps: `chat-project-groups/chat-groups`.

   brief — 왜: 새 대화가 늘 reviewer 첫 항목으로 시작해 사람이 매번 다시 골라야 하고, 새 대화의 고름은 서버에 남지 않는다. 무엇을: 사람이 고른 마지막 모델·추론·Fast를 설정 디렉터리에 기록하고, 모든 새 대화 초기값이 요청 시점의 그 값(쓸 수 없으면 reviewer 첫 항목)이 된다. 어떻게: `/design/model`이 `chat:0`을 받고, 저장 성공 뒤 `design-model.json`을 쓴 다음 응답한다. `designInitialModel`이 그 파일을 `designModel`과 같은 검사로 해석하며, `/api/settings`가 `design_model`로 그 값을 준다. DESIGN §20.2·§20.10·§11.6과 TESTS.md의 ConsoleDesignRoomModels 줄을 고친다.

3. **`new-chat-keep` — 새 대화의 글·첨부·모델을 프로젝트 전환에도 지킨다** (약 240줄) — §4, §5. 부족한 것: 1-4, 1-5, 1-6(화면), 1-8(화면), 1-9, 1-11. 완료 조건 테스트: `TestConsoleNavigation`의 `cmd/theora/console_route_design_source_test.mjs`를 고쳐 다음을 단언한다.
   - (a) 새 대화(B)에 글과 텍스트 첨부 하나를 넣으면 IndexedDB 키 `0`에 둘 다 있다. 프로젝트를 A로 바꾸면 `#design-project`가 A이고 글과 첨부 미리보기가 그대로이며, B로 돌아와도 그대로다. 전송은 `project=B`이고 글·첨부를 담으며, 전송 뒤 키 `0`이 비어 있다. 기존 24-29행의 빈 입력 단언은 이 단언으로 바뀐다.
   - (b) 가짜 `/api/settings`의 `design_model`이 reviewer 첫 항목과 다른 모델 S이면 새 대화 모델 칩이 S이다.
   - (c) 새 대화에서 모델 T를 고르면 `/design/model`에 `{chat:0, model:T…}`가 한 번 나간다. 이어서 프로젝트를 바꿔도 칩·추론이 T이고 전송 payload model이 T다.
   - (d) 앞선 고름 저장과 읽기의 순서: 가짜 설정이 S인 상태에서 기존 대화(방 모델 X)에서 모델 U를 고르고 `/design/model` 응답을 Promise로 붙잡은 채 새 대화로 이동을 시작한다. 붙잡는 동안 이동 뒤 `/api/settings` 요청이 기록되지 않는다. 가짜 설정을 U로 바꾸고 저장 응답을 풀면 `/api/settings` 요청이 한 번 기록되고 새 대화가 U로 시작한다. 같은 조작에서 저장 응답을 풀기 전에 가짜 설정을 W로 바꿔 두면(저장 뒤 다른 기기가 고름) 새 대화가 W로 시작한다.
   - (e) `design_model`이 null이면 새 대화가 reviewer 첫 항목으로 시작한다.
   - (f) 다른 기기의 고름: 진입 때 `design_model` S로 시작한다. 가짜 설정의 `design_model`을 W로 바꾼 뒤(이 화면에서는 고르지 않음) 방 모델이 X인 기존 대화를 열었다가 새 대화로 오면, `/api/settings` 요청이 한 번 더 기록되고 칩이 W다. 이어서 가짜 값을 S로 되돌리고 프로젝트를 바꾸면, `/api/settings` 요청 수가 그대로이고 칩이 W로 남는다.
   - (g) 늦은 조회: 기존 대화에서 새 대화로 갈 때의 `/api/settings` 응답(`design_model` W)을 Promise로 붙잡아 둔다. 그동안 기존 대화에서 모델 V를 고르고 응답을 풀면 새 대화가 V로 시작한다. 같은 조작에서 고르지 않았다면 W로 시작한다.
   - (h) 기존 대화에서 새 대화로 갈 때 `/api/settings`가 실패해도 새 대화가 그려지고 입력할 수 있다. 모델은 `knownStart`다: 진입 때 S를 받은 뒤 고르지 않았으면 S, 기존 대화에서 U를 고른 뒤면 U다.
   - (i) 저장 실패: 가짜 설정이 S인 상태에서 기존 대화에서 U를 고르고 `/design/model`이 거부되면 오류가 보이고, 이어 새 대화로 가면 U로 시작한다. 그 뒤 기존 대화를 열었다가 다시 새 대화로 오면 S로 시작한다(실패한 고름은 다음 새 대화 하나에만 쓴다).

   `TestConsoleInbox`의 `console_retro_start_test.mjs`에 한 줄을 더한다: 가짜 설정에 `design_model`이 있으면 창의 초기 모델·추론이 그 값이다. 아무것도 바꾸지 않고 시작한 `/design/send`의 `model`도 그 provider·model·effort다. 없을 때 reviewer 첫 항목인 기존 (c)는 그대로 둔다.

   리뷰 전 필수: `go test ./cmd/theora -run '^(TestConsoleNavigation|TestConsoleInbox)$' -count=1`(candidate gate의 `cmd/theora` 묶음 안). 변경 허용 경로: `cmd/theora/console/design.js.d/10-compose.js`, `cmd/theora/console/design.js.d/14-draw.js`, `cmd/theora/console/design.js.d/24-models.js`, `cmd/theora/console/design.js.d/12-panels.js`, `cmd/theora/console/console.js.d/24-inbox.js`, `cmd/theora/console_route_design_source_test.mjs`, `cmd/theora/console_retro_start_test.mjs`, `docs/core/design/20-design-chat.md`, `docs/core/design/19-notify.md`, `docs/core/TESTS.md`. touches: `cmd/theora/console/design.js.d/10-compose.js`, `cmd/theora/console/design.js.d/14-draw.js`, `cmd/theora/console/design.js.d/24-models.js`, `cmd/theora/console/design.js.d/12-panels.js`, `cmd/theora/console/console.js.d/24-inbox.js`, `docs/core/design/20-design-chat.md`, `docs/core/design/19-notify.md`, `docs/core/TESTS.md`. deps: `last-pick-store`, `chat-project-groups/chat-groups`.

   brief — 왜: 새 대화에서 프로젝트를 고르면 작성 키가 바뀌고 첨부·모델이 초기화되어 쓰던 글이 사라진다. 새 대화 모델도 마지막 고름이 아니라 reviewer 첫 항목이다. 화면은 진입 때만 설정을 읽어 다른 기기의 고름을 모르고, 고름 저장이 끝나기 전에 읽으면 방금 고른 값을 놓친다. 무엇을: 새 대화 작성값은 키 0 하나로 프로젝트와 무관하게 남는다. 새 대화를 시작할 때마다 이 화면의 앞선 고름 저장이 끝난 뒤의 서버 `design_model`로 시작하고, 시작된 새 대화 사이 이동은 글·첨부·모델 선택을 그대로 옮긴다. 읽기 뒤의 고름과 기록되지 못한 마지막 고름은 덮이지 않는다. 어떻게: `composeKey`의 chat 0 규칙을 고친다. `draw`에서 새 대화 시작 그리기(진입·기존 대화에서)만 기억한 `modelWrites`가 끝난 뒤 `/api/settings`를 읽고, `knownStart`·`pickChange`·`pickUnsaved`로 §4-3 순서대로 시작값을 정한다. 새 대화 → 새 대화 분기는 작성 상태를 옮긴다. `saveModel`이 세 값을 갱신하고 `chat:0`도 저장한다. DESIGN §20.9·§19.2와 TESTS.md의 ConsoleNavigation·ConsoleInbox 줄을 고친다. UI 원칙의 연속성("쓰던 글, 고르던 것을 잃지 않는다", `docs/core/uiux-principles.md:10`)을 따른다.
