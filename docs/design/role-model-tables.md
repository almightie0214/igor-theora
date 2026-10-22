# 역할·사용 모델 설정을 공용 표로 바꾼다 (role-model-tables)

## 0. 결과

사용자 요청(2026-10-22, 설정 Role·모델 탭을 보며, 등록 뒤 갱신 포함):

- "ui 디자인 되게 별로야." — `사용 모델` 펼침 목록 캡처를 보며.
- "측정해서 자동으로 컨텍스트를 넣을 수 없나"
- "설계> Role 모델쪽 페이지를 리뉴얼해보자."
- "공용 테이블 컴포넌트 있으니까 그걸로 가져갈까? 태스크에서 사용하는거 있잖아. 헤더 + 그룹 + body 가져갈 수 있으니까 괜찮을것 같은데."
- "사용 모델 선택하는것도. 모델별 effort와 ctx size 설정이 필요할 때가 있는데, 이걸 어떻게 디자인에 녹일 수 있을까?"
- 확인 답: 모델별 effort는 **지원 강도 목록**이다. 창을 provider 값보다 작게 지정해야 했던 경우는 **없다**.
- 등록 뒤: "hive의 모델 창을 측정 인데 이거 다른 프로바이더의 모델에도 사용할 수 있게 해야 돼."
- 등록 뒤: "claude, codex, xai로는 검증하지 않을거야. 목록을 받지 못하는 provider들을 대상으로만 검증하면 되거든. 타 프로바이더에 대한 검증은 일단 뒤로 미뤄도 돼. 안되면 그 때 수정하면 되니까."
- 등록 뒤(강도 실측을 보고): "그럼 그냥 low, medium, high, xhigh, max 를 넣어보고 사용 가능한 effort만 써야겠다." / "토큰 1개씩만 보내면 되잖아."
- 등록 뒤(리뷰가 15회까지 늘자): "측정은 버튼을 눌러서, 지정하는 model만 측정할거야. 다만 그게 꼭 hive의 모델만인건 아니야. provider 가 ctx창과 effort 정보를 제공하지 않는 모델에서 사용할거야."

계기(2026-10-22 운영자 캡처, headless Edge):

- 역할 카드의 모델 행은 열이 없어 강도 슬라이더 시작 위치가 모델 이름 길이마다 다르다. 행 순서가 대체 순서라는 표시가 없다.
- `사용 모델` 펼침 목록은 sticky 찾기 칸의 위 여백과 아래 4px 간격으로 스크롤된 행이 비친다. provider 안내가 그룹 머리 가운데에 뜬다(안내와 개수 둘 다 `margin-left:auto`). 창 숫자 칸(높이 28·화살표 버튼)이 모델 이름을 잘라 먹고 `창` 글자가 칸 밖에 떨어진다.
- Hive `/api/v3/models`는 `id`·`owned_by`·`shutdown_date`만 주어 창과 강도가 없다. 그래서 창은 손으로 적고 강도는 늘 `지원 미확인`이다.
- 같은 날 운영자가 Hive 실제 키로 쟀다. 한 단어 프롬프트에 `max_tokens`를 이분 탐색하면 `deepseek-ai/deepseek-v4.1-flash-1017`은 1,048,545까지 받고 넘으면 400("Please reduce the length of the messages or completion"), `zai-org/glm-5.3-flash`는 1,048,563까지 받고 넘으면 500("Internal Server Error")이다. 둘 다 22회 요청이며 프롬프트 토큰을 더하면 2²⁰(1,048,576)이다. 강도는 두 모델 모두 `low`~`max`를 다 받았다(deepseek은 없는 값도 받았다).

결과로 바꿀 것:

- **설정 Role·모델 탭은 공용 표 틀(`table.js`) 두 개로 그린다.** 위가 `models`(사용 모델), 아래가 `roles`(역할)다. 지금의 `사용 모델` 펼침 버튼·목록(`.shown-pick`·`.shown-menu`)과 역할 카드(`section.role`·`.role-entry`)는 없앤다. 두 표는 머리·colgroup·경계 손잡이·정렬을 틀에서 받고, 그룹은 provider 계정 표처럼 그룹마다 `tbody` 하나와 첫 행의 그룹 머리로 그린다.
- **`models` 표 (모델이 무엇을 할 수 있나).**
  - 열: `사용`(체크) · `모델` · `창` · `강도` · `Fast` · `쓰는 역할`. 남는 폭은 `모델`이 받는다.
  - 그룹은 provider다. 그룹 머리는 provider 이름, `고른 수 / 전체 수`, 목록 안내(`목록 받는 중…`·`목록을 받지 못함 · 설정값만`·`이 provider의 모델 없음`)를 둔다. 안내는 개수 바로 왼쪽에 붙고 넘치면 말줄임한다.
  - 표 위 한 줄에 찾기 칸, `쓰는 모델만` 토글, `새 모델 갱신`을 둔다. 찾기는 지금 규칙(대소문자 무시 부분 일치, 일치 없는 provider 그룹은 숨김, 모두 걸러지면 `일치하는 모델 없음`)을 표 행에 적용한다. `쓰는 모델만`은 기본 켜짐이며 체크됐거나 역할에 쓰는 행만 보인다. 끄면 provider 목록 전체가 보인다. 두 상태는 페이지 메모리에만 두고 다시 그려도 남는다.
  - `사용` 체크의 뜻과 규칙(역할에 쓰는 모델은 끌 수 없음, 목록에 없는 설정값 행 유지, `새 모델` 배지)은 지금과 같다. `쓰는 역할`은 그 모델을 쓰는 역할 이름과 순서(`구현자 2 · 정리자 1`)이며 체크를 끌 수 없는 이유를 대신한다.
  - `창`은 천 단위 구분 숫자다. provider가 준 값은 그대로, 그 밖의 저장 값은 `설정값` 표시를 붙이고, 없으면 `—`다. `강도`는 지원 목록을 `low · medium · high`처럼 보이고(provider가 주지 않은 목록은 `설정값` 표시), 목록이 nil이면 `미확인`, 빈 목록이면 `미지원`이다. `Fast`는 지원하면 아이콘만 보인다.
- **provider가 주지 않은 창·지원 강도는 사람이 지정한다.** 체크됐거나 역할에 쓰는 행에서 provider 조회가 창을 주지 않았거나(`provider_tokens`가 0) 지원 강도를 주지 않았으면(`reasoning_efforts`가 nil이거나 조회 실패) 그 칸이 버튼이 되어 편집 popover(top-layer)를 연다. popover에는 provider가 주지 않은 항목만 나온다: 창 숫자 칸(지금 `창` 칸의 입력 규칙 그대로), 지원 강도 다중 선택(`none, low, medium, high, xhigh, max` 순), `측정` 버튼, 저장 값을 비우는 `지우기`. provider가 준 값은 고칠 수 없다.
- **저장 규칙.** 창은 지금 규칙 그대로다(provider가 준 양수 창 → 편집 값 → 저장 창). 지원 강도는 같은 꼴로 바꾼다: 이번 조회가 성공해 provider가 준 목록(빈 목록 포함) → 편집 값 → 저장 값. 조회가 실패한 provider·항목도 편집 값이 있으면 그것을 저장한다. 강도 편집은 창 편집과 같이 `models` 자동 저장에 실리고, 저장이 성공하면 실린 편집만 지운다. 역할에 쓰지만 `shown`에 없는 모델을 편집하면 그 키를 `shown`에 넣는다. `models.capabilities` 형식은 바꾸지 않는다.
- **`창 측정`·`강도 측정` 버튼은 사람이 적는 일을 대신한다.** popover에 나온 항목마다 버튼이 있고, 누르면 서버가 그 모델 하나의 그 항목만 재어 돌려주므로 아는 창을 강도와 함께 다시 재지 않는다. 화면은 그 값을 사람이 적은 것처럼 popover의 창 칸과 강도 선택에 채운다. 그다음은 손으로 적은 값과 똑같이 편집 값이 되어 `models` 자동 저장으로 저장되고(손으로 적은 값도 따로 확인 없이 저장된다), 저장된 뒤에도 사람이 그 칸을 고칠 수 있다. 측정은 저절로 돌지 않는다. 측정이 도는 동안 그 popover의 입력과 측정 버튼은 비활성이고 누른 버튼은 `측정 중…`을 보이므로 사람 입력과 측정 결과가 엇갈리지 않는다. popover를 닫으면 요청은 취소된다.
  - 대상은 provider를 가리지 않는다. popover가 열리는 모델(provider가 창이나 강도를 주지 않는 모델)이면 어느 provider든 같은 버튼이다. 이 Goal에서 실제로 확인하는 것은 Hive(와 연결돼 있으면 Coral)이고, 다른 provider에서 측정이 맞지 않으면 그때 고친다.
  - 서버: 콘솔 쓰기 `/settings/models/measure` `{provider, model, window, efforts}`(잴 항목을 불리언으로)가 `consoleModelAuth`의 첫 계정으로 재어 `{context_tokens, reasoning_efforts, window_error, efforts_error}`를 돌려준다. 설정 파일은 쓰지 않는다. 서버 안 mutex로 한 번에 한 측정이며 측정 하나는 2분 상한이고, 요청이 취소되면 측정도 멈춘다. 계정이 없으면 요청 없이 400이다. 창과 강도는 따로 재고 하나가 실패해도 다른 하나는 돌려준다.
  - 요청: `core/codex`의 `Client.Probe(ctx, model, prompt, maxOutput, effort)`는 그 preset의 `Encode`로 본문을 만들어 기존 `Client.send`로 보내고 기존 `readResponse`로 읽는다(지수 재시도 없음, 오류 본문 비밀 가림·거부 훅·stream 해석은 기존 그대로). `Request`에 출력 상한 `MaxOutputTokens`를 더해(0이면 싣지 않음) Chat Completions encoder는 `max_tokens`, Responses encoder는 `max_output_tokens`로 싣는다. 판정은 넷이다. **수용**은 HTTP 200이고 `readResponse`가 오류 없이 돌아왔으며 끝 상태가 `completed`·`incomplete`인 것이다(decoder는 provider 실패를 `Status="failed"`로 돌려주므로 끝 상태까지 본다). **창 초과**는 400 거부이고 message(소문자)에 `context length`·`context window`·`maximum context`·`reduce the length` 중 하나가 든 것이다. **거부**는 그 밖의 400(요청 값을 받지 않음)이다. 그 밖(401·403·405·429·500, 네트워크 오류, 취소, 시간 초과, Decode 오류, `failed`)은 **실패**다.
  - 창: 짧은 입력 `hi`·출력 상한 1이 수용되고(그 응답의 `Usage.Input`이 p) 상한 4,194,304가 창 초과일 때, 그 사이를 이분 탐색해 수용되는 가장 큰 상한 n을 찾고 창은 `p + n`이다. 창 초과가 아닌 거부·실패를 만나면 숫자 없이 실패다. 요청은 25회 이하다. 창 초과를 일반 500으로 답하는 모델(Hive glm)은 실패로 끝나고 사람이 적는다. 측정은 사람이 누른 그 모델 하나에 대해 손 입력을 대신하는 것이고 결과는 손으로 적은 값처럼 화면에 보이며 언제든 고칠 수 있으므로, 입력·출력 상한이 따로 있는 서버까지 가려내는 확인은 두지 않는다.
  - 강도: `low`·`medium`·`high`·`xhigh`·`max`를 하나씩 `Effort`에 넣어 `hi`·출력 상한 1로 보낸다. 수용된 값은 목록에 넣고, 거부(400)된 값은 뺀다. 하나라도 실패하면 강도 측정 전체가 실패다(일시 장애로 목록이 줄어 저장되지 않게). "보내도 거부되지 않는 값"이며 서버가 값마다 다르게 동작한다는 뜻은 아니다. 다섯 모두 거부되면 빈 목록이 아니라 강도 측정 실패다. 요청은 5회 이하다.
- **`roles` 표 (역할에서 어떻게 쓰나).**
  - 열: `순서` · `모델` · `provider` · `창` · `강도` · `Fast` · `상태`. 남는 폭은 `모델`이 받는다.
  - 그룹은 역할이며 순서는 지금 카드 순서(구현자·검토자·조율자·보고자·정리자·회고자)다. 그룹 머리는 접기 chevron, 역할 이름, 설명, 상속 안내, 모델 수, 저장 상태, 오른쪽 `모델 추가` 버튼을 둔다. 꺼진 선택 역할은 머리에 `꺼짐`을 보인다. 접힘은 페이지 메모리에만 두고 기본은 모두 펼침이다.
  - `순서`는 저장 배열의 1부터 시작하는 번호다(대체 순서). `모델`은 지금의 값만 있는 모델 메뉴 트리거이고, 펼친 목록(`modelMenu` 내용: provider 묶음, 끄기, 위로·아래로·삭제)은 top-layer popover로 연다. `창`은 `models` 표와 같은 값을 읽기 전용으로 보인다. `강도`는 지금의 단계 슬라이더(UI 표준 §5.9)와 그 규칙(목록 밖 저장 값은 `지원 목록에 없음`과 함께 보존하고 목록 안 값으로 바꿀 수 있음)을 열 안에 그대로 둔다. 슬라이더를 빼고 글자만 보이는 것은 바꿀 값이 없을 때뿐이다: 목록이 nil(`지원 미확인`), 빈 목록(`강도 미지원`), 또는 목록이 하나이고 현재 값이 그 값일 때. `Fast`·`상태`(거부·소진 배지)는 지금과 같다.
  - **역할 배열이 정본이다.** 표 정렬을 들이면 화면 순서가 대체 순서와 달라지므로, 화면은 역할별 저장 배열(편집 중이면 그 초안 배열)을 그리기만 하고 역할 저장 본문은 그 배열 그대로다. 강도·Fast·모델 바꾸기와 삭제는 배열의 그 항목을 바꾸거나 빼고 다시 그린다. 화면(DOM) 순서는 저장에 쓰지 않는다. 그래서 정렬은 보이는 순서일 뿐이고 정렬한 채 바꾸거나 연속 삭제해도 대체 순서가 그대로다. 서버 오류 `roles.<role>[<n>]`은 보낸 배열의 n번째 항목이며, 응답이 왔을 때 그 역할의 현재 배열이 보낸 배열과 같을 때만 그 항목 행의 `모델` 칸 안 둘째 줄에 보인다(정렬해도 행과 함께 움직임). 그 사이 배열이 바뀌었으면 그 역할의 저장 상태에만 보인다. 순서 바꾸기(끌기·Alt+위/아래·메뉴 위로/아래로)는 기본 순서에서만 받고(계정 표와 같은 규칙) **같은 역할 안에서만** 움직이며, 놓은 결과로 배열 순서를 바꾼다. 저장 형식·역할 저장 경로(`/settings/roles`)와 400 문구(`…창을 모른다. 사용 모델에서 창을 적어라`)는 바꾸지 않는다.
- **sticky 찾기 칸 아래로 행이 비치지 않는다.** `.menu-search`가 위아래 4px를 목록 배경으로 덮는다. 열 필터·설계 모델 목록처럼 찾기 칸을 쓰는 남은 목록에 함께 적용된다.
- 비교 화면의 arm 선택(`.compare-arm`)은 바꾸지 않는다.

확인:

1. `go test ./core/codex -run '^TestModelCatalog$' -count=1` exit 0. httptest 서버는 창 W를 두고 요청의 입력 토큰 p(본문 길이로 정하고 수용 응답의 사용량으로 싣는다)와 출력 상한 n이 `p+n ≤ W`면 정상 stream, 넘으면 창 초과 400을 준다.
   - `Probe` 판정: 200이고 `completed`·`incomplete`로 끝나는 stream은 수용, 200 뒤 Responses `response.failed`나 Chat Completions 오류 chunk로 끝나면 실패, Hive 400 "Please reduce the length of the messages or completion"과 Responses 400 "maximum context length is N tokens"는 창 초과, 그 밖의 400은 거부, 500·401·429·네트워크 오류는 실패.
   - `MeasureWindow`: Chat Completions preset(`max_tokens`)과 Responses preset(`max_output_tokens`) 모두 W를 돌려주고 요청은 25회 이하다. 상한 1부터 400, 상한을 검사하지 않고 늘 받는 서버, 탐색 중 일반 400·500은 숫자 없이 실패한다.
   - `MeasureEfforts`: `xhigh`만 400이면 `low, medium, high, max`, 다섯 모두 400이면 실패, `low` 수용 뒤 하나가 429·500이면 목록 없이 실패.
   - 응답 본문의 API 키는 오류 문자열에 나오지 않는다.
2. `go test ./cmd/theora -run '^TestConsoleModels$' -count=1` exit 0. `caseConsoleModelCapabilities`(`console_model_capabilities_contract_test.go`)에 더하는 시나리오(가짜 provider 서버): `/settings/models/measure`가 첫 계정의 키로 요청한 항목만 재어 돌려주고 설정 파일은 바이트 그대로다. 창만 실패하면 강도와 `window_error`를 돌려준다. 동시에 온 두 측정은 겹치지 않는다(가짜 서버가 본 동시 요청 수 1). 요청이 취소되면 측정도 멈춘다. 계정 없는 provider는 요청 없이 400이다.
3. `go test ./cmd/theora -run '^TestConsoleSettings$' -count=1` exit 0. `console_account_table_test.mjs`(settingsBrowser)에 더하는 시나리오:
   - Role·모델 탭에 `data-table="models"`·`data-table="roles"` 표가 있고 역할마다 `tbody` 하나다.
   - `models`: `쓰는 모델만` 끔에서 목록 전체, 켬에서 체크·역할 사용 행만 보인다. 찾기가 그룹을 숨긴다. provider 창이 있는 행의 창 칸은 편집 버튼이 아니다(그 행도 강도가 미확인이면 강도 칸은 편집할 수 있다). provider 창·강도가 없는 행 popover에서 창과 지원 강도를 고르면 `/settings/models` 본문의 `capabilities[key]`에 실리고, 조회 성공 provider가 준 강도 목록은 편집 값보다 앞선다. popover의 `창 측정`·`강도 측정`을 누르면 그 항목만 `/settings/models/measure`로 부르고 그동안 입력이 비활성이며, 돌아온 창·강도가 popover에 채워져 `/settings/models` 본문에 실린다. 측정 실패는 popover에 `측정 실패`(오류 문구)로 보이고 입력이 다시 활성이 된다.
   - `roles`: 같은 역할 안 끌기는 새 순서를 저장하고 다른 역할로는 옮기지 않는다. 정렬 중에는 순서 바꾸기를 받지 않는다. `모델`로 정렬한 채 강도를 바꾸고 두 행을 잇달아 삭제해도 저장 본문은 원래 대체 순서다. 서버 오류 `roles.<role>[1]`은 배열 두 번째 항목의 행 안에 보이고, 다시 정렬해도 그 행과 함께 있다. `[A,B,C]` 저장이 400을 늦게 돌려주기 전에 A를 삭제했으면 `[1]` 오류는 행에 붙지 않고 역할 저장 상태에만 보인다. 지원 목록이 `['low']`이고 현재 값이 `high`인 행은 `low`로 바꿀 수 있다.
4. 착륙 뒤 운영자: UI 재시작 뒤 REVIEW-PROTOCOL §8대로 Role·모델 탭을 1440×900·1024×768·390×844 라이트·다크로 캡처해 두 표의 열 정렬·그룹 머리·좁은 폭의 표 가로 스크롤·popover가 잘리지 않는지 본다. Hive(연결돼 있으면 Coral) 모델 하나씩 `측정`을 눌러 창·강도가 채워지고 저장되는지, glm처럼 창이 실패하면 강도만 채워지고 창은 손으로 적을 수 있는지 본다. Claude·Codex·xAI는 보지 않는다. gate가 아니다.
5. 전체 검사는 gate가 한다.

## 1. 부족한 것

- 1-1. `core/codex`에 측정이 없고, `Request`(`core/codex/types.go:51`)에 출력 상한이 없어 encoder들(`completions.go:107` `completionsBody`, `types.go:252` `responsesBody`)이 그 값을 실을 수 없다. TESTS.md ModelCatalog 계약과 DESIGN §8.3이 측정을 적지 않는다.
- 1-2. 콘솔 쓰기에 `/settings/models/measure`가 없다(`cmd/theora/console_write.go:64`·`:166` 경로 목록).
- 1-3. 사용 모델은 펼침 목록(`views.js:722` `shownModelsCard`, `console.js:1337` `paintShownModels`)이고 표 정의가 없다(`table.js:13` `tables`).
- 1-4. 저장 본문의 지원 강도는 이번 조회 값 또는 저장 값뿐이고 편집 값이 없다(`console.js:2166`). 창 칸만 있고 강도 편집·측정 버튼이 없다.
- 1-5. 역할은 카드·div 행(`views.js:751` `roleEntry`, `:757` `roleCards`)이고 드래그는 `.role-entries` div 기준이다(`console.js:1555` `dragKinds`). 모델 메뉴는 행 안 `position:absolute`(`console.css:443`)라 `.table-scroll` 안에서 잘린다.
- 1-6. `.menu-search`가 sticky 위아래 간격을 덮지 않는다(`console.css:444`).
- 1-7. 역할 저장 본문 `readRoles`(`console.js:2134`)는 화면(DOM) 행에서 값을 읽어, 표 정렬을 들이면 정렬 순서가 대체 순서로 저장되고 오류 행 연결도 화면 순서에 묶인다.
- 1-8. DESIGN §18.9 역할 칸·사용 모델·컨텍스트 창 단락(`docs/core/design/18-console.md:228-232`), UI 표준 §5.2 역할 칸 머리·모델 행 문장(`docs/core/ui-design-standard.md:224`)·§5.9 단계 슬라이더 위치 문장(`:280`)·§5.10 사용 모델 선택 목록 문장, TESTS.md ConsoleSettings 계약(`docs/core/TESTS.md:277`)이 카드·펼침 목록을 적는다. DESIGN §8.3 저장 능력 문장(`docs/core/design/08-providers.md:96`)은 지원 강도 편집 값을 모른다.

## 2. Task

**`window-measure` — 지정한 모델의 창과 지원 강도를 재는 요청을 둔다** — §0의 측정 단락 중 서버·요청·창·강도. 부족한 것 1-1, 1-2.

- `core/codex`: `Request.MaxOutputTokens`와 두 encoder의 필드, `Client.Probe`(판정 넷, 창 초과 판별 함수 하나), `Client.MeasureWindow`·`Client.MeasureEfforts`. 보내기는 기존 `Client.send`, 읽기는 기존 `readResponse`를 쓴다.
- `cmd/theora`: `/settings/models/measure` 쓰기 경로와 처리(첫 계정, 서버 mutex로 한 번에 하나, 2분 상한, 요청 취소 전파, 요청한 항목만, 설정 파일 안 씀).
- `core/codex/contract_model_catalog_test.go`: `TestModelCatalog`에 §0 확인 1. `cmd/theora/console_model_capabilities_contract_test.go`: `caseConsoleModelCapabilities`에 §0 확인 2. 새 테스트 함수는 만들지 않는다.
- `docs/core/design/08-providers.md` §8.3에 측정 단락(요청과 프로토콜별 출력 상한 필드, 판정 넷, 창 = 입력 토큰 + 받는 가장 큰 출력 상한, 강도 = 받아지는 값(400만 빼고 장애는 실패), 결과는 손 입력과 같은 편집 값으로 저장됨). 측정 날짜·관측 기록은 DESIGN에 넣지 않는다. `docs/core/design/18-console.md` 쓰기 계약표에 `/settings/models/measure`(입력 `{provider, model, window, efforts}`, 응답 `{context_tokens, reasoning_efforts, window_error, efforts_error}`, 계정 없음 400, 설정 파일 안 씀, 한 번에 하나·2분 상한). `docs/core/TESTS.md` ModelCatalog·ConsoleModels 계약 끝에 측정 문장.
- 변경 허용 경로: `core/codex/client.go`, `core/codex/types.go`, `core/codex/completions.go`, `core/codex/window_measure.go`, `core/codex/contract_model_catalog_test.go`, `cmd/theora/console_model_measure.go`, `cmd/theora/console_write.go`, `cmd/theora/console_model_capabilities_contract_test.go`, `docs/core/design/08-providers.md`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`.
- touches: 위와 같다.
- 리뷰 전 필수 검사: `go test ./core/codex -run '^TestModelCatalog$' -count=1`, `go test ./cmd/theora -run '^TestConsoleModels$' -count=1`, `go vet ./core/codex ./cmd/theora`.
- 읽을 DESIGN 절: §8.2의 HTTP 거부·비밀 가림, §8.3, §18.9 컨텍스트 창 단락.
- deps: 없음.

**`model-table` — 사용 모델을 표로 고르고 빠진 창·강도를 지정하거나 잰다** — §0의 `models` 표, 지정, 저장 규칙, `측정` 버튼, sticky 찾기 칸. 부족한 것 1-3, 1-4, 1-6과 1-8의 사용 모델·컨텍스트 창·§5.10·§8.3 문장.

- `table.js`에 `models` 정의(`dom:true`, 열 §0, room `model`, 폭 키 `theora.table.models`).
- `views.js`: `shownModelsCard`를 표 + 위 줄로 바꾸고 편집 popover 내용을 만든다. 쓰지 않게 된 펼침 목록 마크업은 지운다.
- `console.js`: 찾기·`쓰는 모델만`·popover 열기·닫기·포커스 복귀, 강도 편집 상태(창 편집과 같은 꼴), 저장 본문 강도 규칙, `측정` 버튼(요청 중 popover 입력 비활성, 결과를 편집 값으로 채움, 닫으면 취소), 재표시 때 찾기 값·캐럿·포커스 유지(지금 규칙). 쓰지 않게 된 `.shown-menu` 처리는 지운다.
- `console.css`: 표 칸·그룹 머리 안내·popover·`.menu-search` 띠. 쓰지 않게 된 `.shown-*` 규칙은 지운다.
- `cmd/theora/console_account_table_test.mjs`: §0 확인 3의 `models` 시나리오. 기존 사용 모델 시나리오가 펼침 목록 선택자를 쓰면 표 선택자로 준비를 고친다.
- `docs/core/ui-design-standard.md` §5.10의 사용 모델 선택 목록 문장(펼침 목록 → 표와 편집 popover), `docs/core/design/18-console.md` §18.9 사용 모델·컨텍스트 창 단락, `docs/core/design/08-providers.md` §8.3의 저장 능력 보존 문장(지원 강도는 provider 목록 → 편집 값 → 저장 값), `docs/core/TESTS.md` ConsoleSettings 계약의 사용 모델 문장.
- 변경 허용 경로: `cmd/theora/console/table.js`, `cmd/theora/console/views.js`, `cmd/theora/console/console.js`, `cmd/theora/console/console.css`, `cmd/theora/console_account_table_test.mjs`, `docs/core/ui-design-standard.md`, `docs/core/design/18-console.md`, `docs/core/design/08-providers.md`, `docs/core/TESTS.md`.
- touches: 위와 같다.
- 리뷰 전 필수 검사: `go test ./cmd/theora -run '^TestConsoleSettings$' -count=1`.
- 읽을 DESIGN 절: §18.9 역할·사용 모델 단락, §18.4 표, §8.3, UI 표준 §5.1·§5.2·§5.7·§5.10.
- deps: `window-measure`, `table-unify/goal-review`.

**`role-table` — 역할 모델을 표로 보고 같은 역할 안에서 순서를 바꾼다** — §0의 `roles` 표. 부족한 것 1-5, 1-7과 1-8의 역할 칸·§5.2·§5.9 문장.

- `table.js`에 `roles` 정의(`dom:true`, 열 §0, room `model`, 폭 키 `theora.table.roles`).
- `views.js`: `roleCards`·`roleEntry`를 역할별 `tbody`와 행으로 바꾼다. `modelMenu`는 그대로 쓴다.
- `console.js`: 역할별 배열(저장값 또는 편집 초안)을 정본으로 두고 화면은 그 배열을 그린다. 바꾸기·삭제·순서 바꾸기는 배열을 바꾼 뒤 다시 그리고, `readRoles`는 배열을 돌려준다(DOM에서 값을 읽지 않는다). 저장 오류의 행 연결은 보낸 배열과 현재 배열이 같을 때만 한다. 모델 메뉴를 top-layer popover로 열고 닫는다. `dragKinds`의 역할 항목을 `tbody[data-role]` 안 `tr`로 바꾸고, 정렬 중 막기·Alt+위/아래는 계정 표의 처리를 같이 쓴다. 접힘, `모델` 칸 안 오류 줄. 쓰지 않게 된 카드 처리(`numberRoleEntries` 같은 DOM 번호 매기기 포함)는 지운다.
- `console.css`: 열 칸·그룹 머리·popover. 쓰지 않게 된 `.role-*`·`.model-line` 규칙은 지운다. 비교 화면이 쓰는 규칙은 남긴다.
- `cmd/theora/console_account_table_test.mjs`: §0 확인 3의 `roles` 시나리오. 기존 역할 시나리오의 카드 선택자를 표 선택자로 준비를 고친다.
- `docs/core/design/18-console.md` §18.9 역할 칸 단락, `docs/core/ui-design-standard.md`의 역할 칸 머리·모델 행 문장(§5.2)과 단계 슬라이더 위치 문장(§5.9)을 표 열 순서로, `docs/core/TESTS.md` ConsoleSettings 계약의 역할 문장.
- 변경 허용 경로: `model-table`의 경로에서 `docs/core/design/08-providers.md`를 뺀다.
- touches: 위와 같다.
- 리뷰 전 필수 검사: `go test ./cmd/theora -run '^TestConsoleSettings$' -count=1`.
- 읽을 DESIGN 절: §18.9 역할 칸 단락, §18.4 표, UI 표준 §5.1·§5.2·§5.8·§5.9·§5.10.
- deps: `model-table`.

## 3. 착륙 뒤 운영자 확인

- §0 확인 4. 캡처와 관찰은 `.theora/evidence/role-model-tables/`에 남긴다.
