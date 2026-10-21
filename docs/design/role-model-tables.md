# 역할·사용 모델 설정을 공용 표로 바꾼다 (role-model-tables)

## 0. 결과

사용자 요청(2026-10-22, 설정 Role·모델 탭을 보며):

- "ui 디자인 되게 별로야." — `사용 모델` 펼침 목록 캡처를 보며.
- "측정해서 자동으로 컨텍스트를 넣을 수 없나"
- "설계> Role 모델쪽 페이지를 리뉴얼해보자."
- "공용 테이블 컴포넌트 있으니까 그걸로 가져갈까? 태스크에서 사용하는거 있잖아. 헤더 + 그룹 + body 가져갈 수 있으니까 괜찮을것 같은데."
- "사용 모델 선택하는것도. 모델별 effort와 ctx size 설정이 필요할 때가 있는데, 이걸 어떻게 디자인에 녹일 수 있을까?"
- 확인 답: 모델별 effort는 **지원 강도 목록**이다. 창을 provider 값보다 작게 지정해야 했던 경우는 **없다**.

계기(2026-10-22 운영자 캡처, headless Edge):

- 역할 카드의 모델 행은 열이 없어 강도 슬라이더 시작 위치가 모델 이름 길이마다 다르다. 행 순서가 대체 순서라는 표시가 없다.
- `사용 모델` 펼침 목록은 sticky 찾기 칸의 위 여백과 아래 4px 간격으로 스크롤된 행이 비친다. provider 안내가 그룹 머리 가운데에 뜬다(안내와 개수 둘 다 `margin-left:auto`). 창 숫자 칸(높이 28·화살표 버튼)이 모델 이름을 잘라 먹고 `창` 글자가 칸 밖에 떨어진다.
- Hive `/api/v3/models`는 `id`·`owned_by`·`shutdown_date`만 주어 창과 강도가 없다. 그래서 창은 손으로 적고 강도는 늘 `지원 미확인`이다.
- Hive는 창 초과를 숫자 없는 오류("Please reduce the length of the messages or completion")로 거부한다. 같은 날 운영자가 실제 키로 측정했다. 한 단어 프롬프트에 `max_tokens`를 이분 탐색하면 `deepseek-ai/deepseek-v4.1-flash-1017`은 1,048,545까지 받고(초과는 400), `zai-org/glm-5.3-flash`는 1,048,563까지 받는다(초과는 500). 둘 다 22회 요청이며 프롬프트 토큰을 더하면 2²⁰(1,048,576)이다.

결과로 바꿀 것:

- **설정 Role·모델 탭은 공용 표 틀(`table.js`) 두 개로 그린다.** 위가 `models`(사용 모델), 아래가 `roles`(역할)다. 지금의 `사용 모델` 펼침 버튼·목록(`.shown-pick`·`.shown-menu`)과 역할 카드(`section.role`·`.role-entry`)는 없앤다. 두 표는 머리·colgroup·경계 손잡이·정렬을 틀에서 받고, 그룹은 provider 계정 표처럼 그룹마다 `tbody` 하나와 첫 행의 그룹 머리로 그린다.
- **`models` 표 (모델이 무엇을 할 수 있나).**
  - 열: `사용`(체크) · `모델` · `창` · `강도` · `Fast` · `쓰는 역할`. 남는 폭은 `모델`이 받는다.
  - 그룹은 provider다. 그룹 머리는 provider 이름, `고른 수 / 전체 수`, 목록 안내(`목록 받는 중…`·`목록을 받지 못함 · 설정값만`·`이 provider의 모델 없음`)를 둔다. 안내는 개수 바로 왼쪽에 붙고 넘치면 말줄임한다.
  - 표 위 한 줄에 찾기 칸, `쓰는 모델만` 토글, `새 모델 갱신`을 둔다. 찾기는 지금 규칙(대소문자 무시 부분 일치, 일치 없는 provider 그룹은 숨김, 모두 걸러지면 `일치하는 모델 없음`)을 표 행에 적용한다. `쓰는 모델만`은 기본 켜짐이며 체크됐거나 역할에 쓰는 행만 보인다. 끄면 provider 목록 전체가 보인다. 두 상태는 페이지 메모리에만 두고 다시 그려도 남는다.
  - `사용` 체크의 뜻과 규칙(역할에 쓰는 모델은 끌 수 없음, 목록에 없는 설정값 행 유지, `새 모델` 배지)은 지금과 같다. `쓰는 역할`은 그 모델을 쓰는 역할 이름과 순서(`구현자 2 · 정리자 1`)이며 체크를 끌 수 없는 이유를 대신한다.
  - `창`은 천 단위 구분 숫자다. provider가 준 값은 그대로, 그 밖의 저장 값은 숫자 옆에 `설정값` 표시를 붙이고, 없으면 `—`다. `강도`는 지원 목록을 `low · medium · high`처럼 보이고, 목록이 nil이면 `미확인`, 빈 목록이면 `미지원`이다. `Fast`는 지원하면 아이콘만 보인다.
- **provider가 주지 않은 창·지원 강도만 사람이 지정한다.** 체크됐거나 역할에 쓰는 행에서 provider 조회가 창을 주지 않았거나(`provider_tokens`가 0) 지원 강도를 주지 않았으면(`reasoning_efforts`가 nil이거나 조회 실패) 그 칸이 버튼이 되어 편집 popover(top-layer)를 연다. popover에는 provider가 주지 않은 항목만 나온다: 창 숫자 칸(지금 `창` 칸의 입력 규칙 그대로), 지원 강도 다중 선택(`none, low, medium, high, xhigh, max` 순), 측정 가능한 provider면 `측정`, 그리고 `지우기`. provider가 준 값은 고칠 수 없다.
- **저장 규칙.** 창은 지금 규칙 그대로다(provider가 준 양수 창 → 편집 값 → 저장 창). 지원 강도는 같은 꼴로 바꾼다: 이번 조회가 성공해 provider가 준 목록(빈 목록 포함) → 편집 값 → 저장 값. 조회가 실패한 provider·항목도 편집 값이 있으면 그것을 저장한다. 강도 편집은 창 편집과 같이 `models` 자동 저장에 실리고, 저장이 성공하면 실린 편집만 지운다. 역할에 쓰지만 `shown`에 없는 모델을 편집하면 그 키를 `shown`에 넣는다. `models.capabilities` 형식은 바꾸지 않는다.
- **Hive 창은 엔진이 측정해 넣는다.**
  - `core/codex`에 `Client.MeasureWindow(ctx, model) (int, error)`를 둔다. `Options.WindowOverflow func(status int, body []byte) bool`이 있는 preset(지금은 `HiveOptions`만)에서만 동작하고, 없으면 `측정하지 않는 provider` 오류다. 이 함수가 그 provider의 확인된 창 초과 응답만 알아본다.
  - 요청은 기존 `Client.send`(인증·비밀 가림 포함)로 그 preset의 `URL`에 보내는 `{"model":…,"stream":true,"max_tokens":n,"messages":[{"role":"user","content":"hi"}]}`이다. 모델 POST의 지수 재시도는 하지 않는다.
  - **수용**은 200이고 첫 SSE `data:` 줄이 `"object":"chat.completion.chunk"`인 JSON일 때다. 그 줄을 읽으면 바로 연결을 끊는다. 200인데 첫 줄이 오류·다른 형식이면 측정 실패다.
  - **거부**는 `WindowOverflow`가 참인 응답뿐이다. Hive preset은 400이고 message에 `reduce the length of the messages or completion`이 든 응답만 창 초과로 본다. 일반 400·500(glm의 창 초과 500 "Internal Server Error" 포함)·401·403·405·429·네트워크 오류·취소·상한 초과는 측정 실패로 바로 끝낸다. 그래서 glm처럼 창 초과를 일반 500으로 답하는 모델은 측정되지 않고 손 입력으로 남는다(일반 장애를 창으로 저장하지 않는 쪽을 고른다).
  - 먼저 `max_tokens`=1이 수용되는지 본다(아니면 실패: 모델 이름 오류 같은 일반 400을 창으로 잘못 읽지 않는다). 그다음 1에서 4,194,304 사이를 이분 탐색한다. 끝에서 찾은 값 `lo`를 다시 보내 수용, `lo+1`을 다시 보내 거부가 나와야 하고 아니면 실패다. 결과는 `lo`이며 프롬프트 토큰을 더하지 않는다(실제 창보다 수십 토큰 작은 쪽). 요청은 25회 이하다.
  - 콘솔 쓰기 `/settings/models/measure` `{provider, model}`이 `consoleModelAuth`의 첫 계정으로 측정해 `{context_tokens}`를 돌려준다. 설정 파일은 쓰지 않는다. 측정은 서버에서 한 번에 하나이며(뒤 요청은 앞 측정이 끝날 때까지 기다린다) 측정 하나는 2분 상한이다. `measure`가 아닌 provider는 요청 없이 400이다. `/api/settings/models`의 `status[provider]`에 `measure:true|false`를 더해 화면이 측정 가능 여부를 안다.
  - 화면은 Hive처럼 `measure:true`인 provider의 행이 체크되거나 역할에 쓰이는데 provider 창·저장 창·편집 값이 모두 없으면, 그 페이지에서 그 키마다 한 번 자동으로 측정을 요청한다. popover의 `측정`은 언제든 다시 측정한다. 결과는 **요청할 때와 응답이 왔을 때 그 키의 창 편집 값·저장 창이 같고 그 키가 아직 체크되거나 역할에 쓰이며 같은 프로젝트일 때만** 창 편집 값이 되어 보통의 `models` 자동 저장으로 저장된다. 그 사이 사람이 창을 적거나 지웠거나 체크를 껐으면 결과를 버린다. 실패는 popover와 그 행의 `창` 칸에 `측정 실패`(title에 오류)로 남기고 손 입력은 그대로 쓸 수 있다.
- **`roles` 표 (역할에서 어떻게 쓰나).**
  - 열: `순서` · `모델` · `provider` · `창` · `강도` · `Fast` · `상태`. 남는 폭은 `모델`이 받는다.
  - 그룹은 역할이며 순서는 지금 카드 순서(구현자·검토자·조율자·보고자·정리자·회고자)다. 그룹 머리는 접기 chevron, 역할 이름, 설명, 상속 안내, 모델 수, 저장 상태, 오른쪽 `모델 추가` 버튼을 둔다. 꺼진 선택 역할은 머리에 `꺼짐`을 보인다. 접힘은 페이지 메모리에만 두고 기본은 모두 펼침이다.
  - `순서`는 저장 배열의 1부터 시작하는 번호다(대체 순서). `모델`은 지금의 값만 있는 모델 메뉴 트리거이고, 펼친 목록(`modelMenu` 내용: provider 묶음, 끄기, 위로·아래로·삭제)은 top-layer popover로 연다. `창`은 `models` 표와 같은 값을 읽기 전용으로 보인다. `강도`는 지금의 단계 슬라이더(UI 표준 §5.9)와 그 규칙(목록 밖 저장 값은 `지원 목록에 없음`과 함께 보존하고 목록 안 값으로 바꿀 수 있음)을 열 안에 그대로 둔다. 슬라이더를 빼고 글자만 보이는 것은 바꿀 값이 없을 때뿐이다: 목록이 nil(`지원 미확인`), 빈 목록(`강도 미지원`), 또는 목록이 하나이고 현재 값이 그 값일 때. `Fast`·`상태`(거부·소진 배지)는 지금과 같다.
  - 정렬은 공용 틀 규칙대로 모든 머리에 있다. 정렬은 보이는 순서일 뿐이다. 역할 저장 본문(`readRoles`)은 화면 순서가 아니라 행의 저장 배열 번호(`data-index`) 순으로 읽으므로, 정렬한 채 강도·Fast·모델을 바꾸거나 메뉴로 삭제해도 남은 항목의 대체 순서는 그대로다. 정렬한 동안은 계정 표처럼 순서 변경(끌기·Alt+위/아래·메뉴 위로/아래로)을 받지 않는다. 순서 변경은 기본 순서에서만 일어난다. 삭제 뒤에는 정렬 여부와 관계없이 남은 행의 `data-index`를 저장 순서(이전 `data-index` 순)대로 0부터 다시 매기고 화면 순서는 그대로 둔다. 그래서 정렬 중 연속 삭제와 서버 오류의 `roles.<role>[<n>]` 행 연결이 저장 배열과 맞는다. 기본 순서에서는 행을 끌거나 Alt+위/아래로 **같은 역할 안에서만** 옮기고, 메뉴의 위로·아래로·삭제도 그대로다. 저장 형식·역할 저장 경로(`/settings/roles`)와 400 문구(`…창을 모른다. 사용 모델에서 창을 적어라`)는 바꾸지 않는다. 그 문구는 행 아래 오류 행에 보인다.
- **sticky 찾기 칸 아래로 행이 비치지 않는다.** `.menu-search`가 위아래 4px를 목록 배경으로 덮는다. 열 필터·설계 모델 목록처럼 찾기 칸을 쓰는 남은 목록에 함께 적용된다.
- 비교 화면의 arm 선택(`.compare-arm`)은 바꾸지 않는다.

확인:

1. `go test ./core/codex -run '^TestModelCatalog$' -count=1` exit 0. 새 시나리오: httptest 서버가 `max_tokens`가 N 이하면 200 chunk stream, 넘으면 Hive 창 초과 400을 줄 때 `MeasureWindow`가 N을 돌려주고 요청 수가 25 이하다. `max_tokens`=1부터 400이면, 200의 첫 줄이 chunk가 아니면, 401·429·네트워크 오류면, 탐색 중 일반 400·500이 오면 모두 실패이고 숫자를 내지 않는다. `WindowOverflow`가 없는 preset은 요청 없이 실패한다. `max_tokens`가 1000을 넘으면 일반 500을 주는 서버에서는 숫자를 내지 않고 실패한다. 응답 본문의 API 키는 오류 문자열에 나오지 않는다.
2. `go test ./cmd/theora -run '^TestConsoleModels$' -count=1` exit 0. `caseConsoleModelCapabilities`(`console_model_capabilities_contract_test.go`)에 더하는 시나리오: `/settings/models/measure`가 첫 계정의 키로 측정하고 설정 파일을 바꾸지 않는다. `measure`가 아닌 provider는 요청 없이 400이다. 동시에 온 두 측정은 겹치지 않는다(가짜 서버가 본 동시 요청 수 1). 요청이 취소되면 측정도 멈춘다. `/api/settings/models`의 `status[provider].measure`가 preset을 따른다.
3. `go test ./cmd/theora -run '^TestConsoleSettings$' -count=1` exit 0. `console_account_table_test.mjs`(settingsBrowser)에 더하는 시나리오:
   - Role·모델 탭에 `data-table="models"`·`data-table="roles"` 표가 있고 역할마다 `tbody` 하나다.
   - `models`: `쓰는 모델만` 끔에서 목록 전체, 켬에서 체크·역할 사용 행만 보인다. 찾기가 그룹을 숨긴다.
   - provider 창이 있는 행에는 편집 버튼이 없다. provider 창·강도가 없는 Hive 행 popover에서 창과 지원 강도를 고르면 `/settings/models` 본문의 `capabilities[key]`에 그 값이 실린다. 성공 뒤 편집이 지워진다.
   - 조회 성공 provider가 준 강도 목록은 편집 값보다 앞선다.
   - `measure:true` 행이 창 없이 체크되면 `/settings/models/measure`를 한 번 부르고, 돌려받은 값이 저장 본문 창이 된다. 측정 응답이 오기 전에 사람이 그 창을 적으면 늦은 결과는 버려지고 적은 값이 저장된다.
   - `roles`: 같은 역할 안 끌기는 새 순서를 `/settings/roles`로 저장하고 다른 역할 `tbody`로는 옮기지 않는다. 머리 정렬 중에는 끌기가 시작되지 않는다. `모델`로 정렬한 채 한 행의 강도를 바꾸고 다른 두 행을 메뉴로 잇달아 삭제해도 저장 본문의 남은 항목은 원래 대체 순서이고, 그 뒤 서버의 `roles.<role>[1]` 오류는 저장 배열 두 번째 항목의 행 아래에 보인다. 지원 목록이 `['low']`이고 현재 값이 `high`인 행은 `low`로 바꿀 수 있다.
4. 착륙 뒤 운영자: UI 재시작 뒤 Role·모델 탭을 1440폭 라이트·다크로 캡처해 두 표의 열 정렬·그룹 머리·popover가 잘리지 않는지 본다. Hive 모델 하나의 창을 지우고 다시 체크해 측정값이 저장되는지 본다. gate가 아니다.
5. 전체 검사는 gate가 한다.

## 1. 부족한 것

- 1-1. `core/codex`에 창 측정이 없다. `HiveOptions`(`core/codex/options.go:67`)에 측정 가능 표시가 없다. TESTS.md ModelCatalog 계약과 DESIGN §8.3이 측정을 적지 않는다.
- 1-2. 콘솔 쓰기에 `/settings/models/measure`가 없고(`cmd/theora/console_write.go:64`·`:166` 경로 목록), `/api/settings/models`의 `status`에 `measure`가 없다(`cmd/theora/console_settings.go`).
- 1-3. 사용 모델은 펼침 목록(`views.js:722` `shownModelsCard`, `console.js:1337` `paintShownModels`)이고 표 정의가 없다(`table.js:13` `tables`).
- 1-4. 저장 본문의 지원 강도는 이번 조회 값 또는 저장 값뿐이고 편집 값이 없다(`console.js:2166`). 창 칸만 있고 강도 편집이 없다.
- 1-5. 역할은 카드·div 행(`views.js:751` `roleEntry`, `:757` `roleCards`)이고 드래그는 `.role-entries` div 기준이다(`console.js:1555` `dragKinds`). 모델 메뉴는 행 안 `position:absolute`(`console.css:443`)라 `.table-scroll` 안에서 잘린다.
- 1-6. `.menu-search`가 sticky 위아래 간격을 덮지 않는다(`console.css:444`).
- 1-6b. 역할 저장 본문 `readRoles`(`console.js:2135`)는 화면(DOM) 순서로 읽어, 표 정렬을 들이면 정렬 순서가 대체 순서로 저장된다. UI 표준 §5.2 역할 칸 머리·모델 행 문장(`docs/core/ui-design-standard.md:224`)과 §5.9 단계 슬라이더 위치 문장(`:280`)이 카드 배치를 적는다.
- 1-7. DESIGN §18.9 역할 칸·사용 모델·컨텍스트 창 단락(`docs/core/design/18-console.md:228-232`)과 TESTS.md ConsoleSettings 계약(`docs/core/TESTS.md:277`)이 카드·펼침 목록을 적는다. DESIGN §8.3 저장 능력 문장(`docs/core/design/08-providers.md:96`)은 지원 강도 편집 값을 모른다.

## 2. Task

**`window-measure` — Hive 모델의 창을 측정한다** — §0의 측정 단락. 부족한 것 1-1, 1-2.

- `core/codex`: `Options.WindowOverflow`, `HiveOptions`에서 창 초과 400 message를 알아보는 함수. `Client.MeasureWindow`는 §0의 요청·판정·이분 탐색·끝 확인을 따른다. 요청은 기존 `Client.send`로 보내 인증·비밀 가림을 다시 만들지 않는다.
- `cmd/theora`: `/settings/models/measure` 쓰기 경로와 처리(첫 계정, 서버 안에서 한 번에 하나, 측정 하나 2분 상한, 요청 취소 전파, 설정 파일 안 씀, 측정 아닌 provider는 요청 없이 400). `/api/settings/models` `status[provider].measure`.
- `core/codex/contract_model_catalog_test.go`: `TestModelCatalog`에 §0 확인 1 시나리오. `cmd/theora/console_model_capabilities_contract_test.go`: `caseConsoleModelCapabilities`에 §0 확인 2 시나리오. 새 테스트 함수는 만들지 않는다.
- `docs/core/design/08-providers.md` §8.3에 측정 한 단락(대상 preset, 요청, 수용·거부·실패 판정과 그 이유, 끝 확인, 결과가 실제 창보다 프롬프트만큼 작음). 측정 날짜·관측 기록은 DESIGN에 넣지 않는다. §8.3의 `/api/settings/models` 문장에 `status.measure`. `docs/core/TESTS.md` ModelCatalog 계약 끝에 측정 문장, ConsoleModels 계약 끝에 측정 경로 문장.
- 변경 허용 경로: `core/codex/client.go`, `core/codex/options.go`, `core/codex/window_measure.go`, `core/codex/contract_model_catalog_test.go`, `cmd/theora/console_model_capabilities_contract_test.go`, `cmd/theora/console_settings.go`, `cmd/theora/console_shown.go`, `cmd/theora/console_write.go`, `cmd/theora/console_api.go`, `docs/core/design/08-providers.md`, `docs/core/TESTS.md`.
- touches: 위와 같다.
- 리뷰 전 필수 검사: `go test ./core/codex -run '^TestModelCatalog$' -count=1`, `go test ./cmd/theora -run '^TestConsoleModels$' -count=1`, `go vet ./core/codex ./cmd/theora`.
- 읽을 DESIGN 절: §8.3, §8.2의 HTTP 거부·비밀 가림, §18.9 컨텍스트 창 단락.
- deps: 없음.

**`model-table` — 사용 모델을 표로 고르고 빠진 창·강도를 지정한다** — §0의 `models` 표, 지정, 저장 규칙, 자동 측정, sticky 찾기 칸. 부족한 것 1-3, 1-4, 1-6과 1-7의 사용 모델·컨텍스트 창 단락.

- `table.js`에 `models` 정의(`dom:true`, 열 §0, room `model`, 폭 키 `theora.table.models`).
- `views.js`: `shownModelsCard`를 표 + 위 줄로 바꾸고 편집 popover 내용을 만든다. 쓰지 않게 된 펼침 목록 마크업은 지운다.
- `console.js`: 찾기·`쓰는 모델만`·popover 열기·닫기·포커스 복귀, 강도 편집 상태(창 편집과 같은 꼴), 저장 본문 강도 규칙, 자동 측정 한 번·`측정` 버튼, 재표시 때 찾기 값·캐럿·포커스 유지(지금 규칙). 쓰지 않게 된 `.shown-menu` 처리는 지운다.
- `console.css`: 표 칸·그룹 머리 안내·popover·`.menu-search` 띠. 쓰지 않게 된 `.shown-*` 규칙은 지운다.
- `cmd/theora/console_account_table_test.mjs`: §0 확인 3의 `models` 시나리오. 기존 사용 모델 시나리오가 펼침 목록 선택자를 쓰면 표 선택자로 준비를 고친다.
- `docs/core/design/18-console.md` §18.9 사용 모델·컨텍스트 창 단락, `docs/core/design/08-providers.md` §8.3의 저장 능력 보존 문장(지원 강도는 provider 목록 → 편집 값 → 저장 값), `docs/core/TESTS.md` ConsoleSettings 계약의 사용 모델 문장.
- 변경 허용 경로: `cmd/theora/console/table.js`, `cmd/theora/console/views.js`, `cmd/theora/console/console.js`, `cmd/theora/console/console.css`, `cmd/theora/console_account_table_test.mjs`, `docs/core/design/18-console.md`, `docs/core/design/08-providers.md`, `docs/core/TESTS.md`.
- touches: 위와 같다.
- 리뷰 전 필수 검사: `go test ./cmd/theora -run '^TestConsoleSettings$' -count=1`.
- 읽을 DESIGN 절: §18.9 역할·사용 모델 단락, §18.4 표, UI 표준 §5.1·§5.2·§5.7·§5.10.
- deps: `window-measure`, `table-unify/goal-review`.

**`role-table` — 역할 모델을 표로 보고 같은 역할 안에서 순서를 바꾼다** — §0의 `roles` 표. 부족한 것 1-5, 1-6b와 1-7의 역할 칸 단락.

- `table.js`에 `roles` 정의(`dom:true`, 열 §0, room `model`, 폭 키 `theora.table.roles`).
- `views.js`: `roleCards`·`roleEntry`를 역할별 `tbody`와 행으로 바꾼다. `modelMenu`는 그대로 쓴다.
- `console.js`: 모델 메뉴를 top-layer popover로 열고 닫는다. `readRoles`는 `data-index` 순으로 읽는다. 삭제 뒤에는 정렬 중이어도 남은 행 번호를 저장 순서대로 다시 매기고(`numberRoleEntries`를 그렇게 고친다), 정렬 중에는 끌기·Alt+위/아래·메뉴 위로·아래로를 막는다. `dragKinds`의 역할 항목을 `tbody[data-role]` 안 `tr`로 바꾸고, 정렬 중 막기·Alt+위/아래는 계정 표의 처리를 같이 쓴다. 접힘, 오류 행. 쓰지 않게 된 카드 처리는 지운다.
- `console.css`: 열 칸·그룹 머리·popover. 쓰지 않게 된 `.role-*`·`.model-line` 규칙은 지운다. 비교 화면이 쓰는 규칙은 남긴다.
- `cmd/theora/console_account_table_test.mjs`: §0 확인 3의 `roles` 시나리오. 기존 역할 시나리오의 카드 선택자를 표 선택자로 준비를 고친다.
- `docs/core/design/18-console.md` §18.9 역할 칸 단락, `docs/core/ui-design-standard.md`의 역할 칸 머리·모델 행 문장(§5.2)과 단계 슬라이더 위치 문장(§5.9)을 표 열 순서로, `docs/core/TESTS.md` ConsoleSettings 계약의 역할 문장.
- 변경 허용 경로: `model-table`의 경로에서 `docs/core/design/08-providers.md`를 빼고 `docs/core/ui-design-standard.md`를 더한다.
- touches: 위와 같다.
- 리뷰 전 필수 검사: `go test ./cmd/theora -run '^TestConsoleSettings$' -count=1`.
- 읽을 DESIGN 절: §18.9 역할 칸 단락, §18.4 표, UI 표준 §5.1·§5.2·§5.8·§5.9·§5.10.
- deps: `model-table`.

## 3. 착륙 뒤 운영자 확인

- §0 확인 4. 캡처와 관찰은 `.theora/evidence/role-model-tables/`에 남긴다.
