# 컨텍스트 창을 모델별 하나로 하고 역할 칸을 정리한다 (model-window-roles)

컨텍스트 창은 모델마다 `models.capabilities` 한 곳에만 있고(provider 값, 없으면 `사용 모델`에서 직접 입력), 설정의 역할 칸은 회색 머리 띠 아래 한 줄 모델 행으로 역할별 덩어리가 보인다.

## 0. 결과

**요청** (2026-10-20~21, 설계 대화 22, 스크린샷 첨부)
1. 컨텍스트 창은 매핑 파일(`models.capabilities`)에 저장돼야 하지 않나. 왜 역할 행에 나와 있나.
2. 역할과 모델의 경계가 불분명해서 보기 불편하다. 행 위아래 여백도 조절하고 싶다.

**사람의 결정**
- 창은 모델마다 하나만 둔다. 역할 행의 창 칸을 없애고 `roles.*.context_tokens` 필드를 지운다(선택 A).
- 기존 값을 옮기는 코드는 넣지 않는다. 이 키만 거부하거나 무시하는 코드도 넣지 않는다.
  - 남은 키는 G-265(`config-unknown-ignore`)의 일반 규칙대로 WARN 뒤 버려진다.
  - 운영 파일을 사람이 미리 지우지 않는다.
  - 이 Goal은 G-265의 후속이다.
- 능력(창)은 provider 값으로 채운다. provider가 창을 주지 않는 모델만 `사용 모델`에서 직접 적는다.
- 카드화와 카드 끌어 옮기기는 하지 않는다. 시안대로 간다.
  - 역할 머리: `--bg-sub` 띠 32px. 이름 13/600, 설명은 같은 줄 muted, 오른쪽에 `+`.
  - 모델 행: 36px 한 줄. 모델 이름 13/500과 provider muted를 두고, 같은 줄 오른쪽에 강도를 둔다. 행 아래 1px `--line`.
  - 역할 사이: 선 없이 24px.

**결과(관찰 가능한 상태)**
- 다음이 모든 모델의 창을 **저장 능력(`models.shown`의 `models.capabilities`) → provider 카탈로그 → 내장 표** 순서로만 정한다: 엔진, 역할 저장, 설계 대화, 설계 리뷰, 비교. 역할 항목은 창을 갖지 않는다.
- 설정 Role·모델 탭의 역할 행에는 창 칸이 없다. `사용 모델` 메뉴에서는 provider가 창을 주지 않는 모델 줄에만 `창` 칸이 보인다. 적은 값은 그 모델의 `models.capabilities[*].context_tokens`에 저장된다.
- 역할 칸은 회색 머리 띠 아래 36px 한 줄 모델 행이 붙은 덩어리이고, 역할 사이는 24px 간격이다.

**확인**
- `리뷰 전 필수`: 각 Task의 완료 조건 테스트(§7)다.
  - 담당·환경: 구현자, attempt worktree, engine candidate gate.
  - 결과는 candidate gate 기록으로 reviewer에게 간다.
- `착륙 뒤 운영 관찰`: 사용자가 PC 넓은 화면과 폰 콘솔에서 세 Task 착륙과 엔진 교체 뒤에 본다.
  - 화면: [REVIEW-PROTOCOL §8](../core/REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자) 화면 검수로 다음을 본다.
    - 역할 경계가 한눈에 보이는가.
    - 행 여백이 괜찮은가.
    - `사용 모델`의 `창` 칸이 창을 모르는 모델에만 보이는가.
  - 로그: `run.log`에 다음이 남는지 본다.
    - WARN `config unknown key`(path `roles.implementer[0].context_tokens`) 한 번.
    - INFO `role context window`의 deepseek 행이 source `catalog`.
  - 설정 파일: 콘솔에서 구현자 역할을 한 번 저장한 뒤 `theora.json`에서 그 키가 사라졌는지 본다.
  - 증거: 스크린샷과 로그 줄을 이 대화나 Goal 상세에 남긴다.

## 1. 부족한 것

관측은 이 대화에서 직접 읽은 작업 트리 기준이다. 이번 턴에는 base commit 확인이 되지 않았고 `go test`도 실행하지 않았다. 그래서 아래 테스트가 지금 main에서 통과하는지는 확인하지 못했다.

1. **역할 항목이 창을 갖고 가장 먼저 쓰인다.**
   - `core/config/config.go:62` `Role.ContextTokens`.
   - `core/config/context.go:15-20`: 해석이 역할 값을 먼저 쓴다. `:33`의 오류는 "roles.<role>에 적어라"라고 안내한다.
   - `context.go:71-73`: 음수 검사.
   - `core/config/roles.go:148`: 상속을 끊을 때 `context_tokens:0`을 쓴다.
   - DESIGN: `docs/core/design/11-config.md:40`(설정 양수 값이 첫 순서), `:98`(`context_tokens=0` 명시, 0 창 생략), `08-providers.md:88`("명시 context_tokens"), `docs/core/TESTS.md:76`·`:289`("명시 설정").
   - 재사용할 것: 엔진은 이미 저장 능력 → provider 카탈로그 순으로 provider별 카탈로그를 만든다(`cmd/theora/model_roles.go:29-54`).
2. **역할 행에 창 칸이 있다.**
   - `cmd/theora/console/views.js:738-740`: `window-field`와 `window-note`.
   - `console.js:1336`·`:1347`·`:1439-1448`: 칸 바인딩, 모델을 바꿀 때 초기화, `markWindow`.
   - `console.js:2055`: 역할 저장 본문에 `context_tokens`.
   - DESIGN `18-console.md:214`.
3. **`사용 모델` 메뉴에는 창을 적을 곳이 없다.** `views.js:722-724`를 보면 줄마다 체크박스와 id만 있다. 그래서 provider가 창을 주지 않는 모델은 역할 칸에만 창을 적을 수 있었다.
4. **조회가 창 없이 성공하면 저장된 창이 0으로 덮인다.**
   - `console.js:2074-2076`: 성공한 실시간 항목의 `context_tokens||0`을 그대로 보낸다.
   - `cmd/theora/console_account_table_test.mjs:442`가 이 동작을 단언한다.
   - DESIGN: `08-providers.md:88`("새 성공 응답에 metadata가 없어도 이전 capability를 되살리지 않는다"), `18-console.md:213`.
   - 창을 모델에만 두면 직접 적은 창이 다음 저장에서 사라진다.
5. **역할 저장 400 안내가 역할 칸을 가리킨다.** `cmd/theora/console_settings.go:357-358`의 "…의 context_tokens가 필요하다"이다. 이 문구는 `console_model_save_contract_test.go:28`이 단언한다.
6. **설계 대화와 설계 리뷰가 역할 값과 `config.Role` JSON에 기댄다.**
   - `cmd/theora/console_design.go:293-307`: 방 모델을 `config.Role`로 marshal한다.
   - `console_design.go:310-325`: `designWindow`가 역할 항목의 창 최솟값으로 대체한다.
   - `console_design_choices.go:15-24`: 입력 model을 `config.Role`로 decode한다. 그런데 `design.js:714`는 `context_tokens`를 보낸다.
   - `console_design_choices.go:53-56`: `designRoleWindows`.
   - `core/engine/design_review.go:293-306`: `config.Role`에 창을 넣어 marshal한다.
   - `core/engine/designer.go:366-369`: 다른 응답 모델의 창을 역할 항목 값에서 찾는다.
   - `config.Role`은 자체 `MarshalJSON`·`UnmarshalJSON`을 갖는다(`core/config/role_list.go:19-60`). decode는 `strictRoleJSON`으로 모르는 키를 거부한다(`:62-66`). 그래서 `Role`을 임베딩한 타입은 이 메서드를 물려받아, 필드를 지운 뒤에는 바깥 `context_tokens`를 쓰지도 읽지도 못한다.
   - DESIGN `20-design-chat.md:43`·`:45`·`:166`.
   - 방 모델 JSON은 모양을 유지해야 한다. `designer.go:123-133`이 양수 `context_tokens`를 요구한다.
7. **콘솔 비교가 arm 항목에 창을 넣는다.**
   - `cmd/theora/console_compare.go:137`: entries에 `ContextTokens`를 채운다.
   - 필드가 없어지면 arm의 `context_tokens`는 모르는 키로 거부된다(`compare.go:114-116`, G-265).
   - DESIGN `18-console.md:285`("명시 창").
8. **역할 칸의 경계가 약하고 행이 높다.**
   - `console.css:524-525`: 섹션 위쪽 패딩 24와 위쪽 1px 선.
   - `console.css:413`: `.role-entry` 위 1px 선, margin 12, padding 24.
   - 그래서 역할 머리 위와 모델 행 위에 같은 선이 그어진다.
   - `console.css:416-418`, `views.js:740`: 모델 이름과 provider가 세로 두 줄이다.
   - UI 표준의 행 36(`docs/core/ui-design-standard.md:16`, §5.1 `:198`)과 그룹 행 32 `--bg-sub` 13/600(`:208`)을 따르지 않는다.
   - DESIGN `18-console.md:212`.
9. **설정 모델 응답의 `context_tokens`로는 provider가 창을 줬는지 알 수 없다.**
   - `console_settings.go:273`: 항목 창을 `ResolveContextTokens`로 정해 내장 표까지 적용한다. 예를 들어 provider가 `claude-opus-*` 창을 생략해도 1000000이 된다(`context.go:30-31`).
   - `console_settings.go:244-252`: `c.catalog`는 provider별 창을 모델 id만으로 합친다. 그래서 다른 provider의 같은 id 창이 섞인다.
   - `consoleModelItem`(`:118-124`)에는 provider 원값 필드가 없다.
   - 재사용할 것: `consoleModelNames`(`:335-337`)는 provider가 준 양수 창만 `list.Catalog`에 넣는다. `queryModels`(`:244-246`)는 그것을 `c.listed[provider]`와 `c.catalogByProvider[provider]`에 provider별로 둔다.

**운영 사실** (G-265 설계의 관측, `docs/design/config-unknown-ignore.md:16`)
- 운영 `theora.json`의 `roles.implementer[0]`에 `"context_tokens":1048576`이 있다.
- G-265(`unknown-keys` done)는 모르는 키를 경로와 함께 버리고 WARN을 남기며, 저장할 때 지운다(`config-unknown-ignore.md:7-9`).

## 2. 창의 소유와 해석

- 창의 정본은 `models.capabilities["<provider>:<id>"].context_tokens` 하나다(§11.3). 0이나 생략은 미확인이다. 역할 항목(`config.Role`)에는 창 필드가 없다.
- `config.ResolveContextTokens(name, role, catalog)`는 다음 순서로 창을 정한다.
  1. catalog의 양수 값. catalog는 그 provider의 map으로, 저장 능력과 provider 카탈로그를 합친 것이다.
  2. 내장 표.
  3. 둘 다 없으면 오류 `모델 <m>의 창을 모른다. 사용 모델에서 창을 적어라 (roles.<name>)`.
  - 출처는 `catalog|table`이다.
  - 엔진의 provider별 카탈로그 조립(`model_roles.go:29-54`)과 창을 모르는 항목을 빼는 규칙(§11.2)은 그대로다.
- **방·리뷰 모델 JSON 타입**: `core/config`에 평면 구조체 하나를 둔다.
  ```go
  type RoleWindow struct {
      Provider      string `json:"provider"`
      Model         string `json:"model"`
      Effort        string `json:"effort"`
      ServiceTier   string `json:"service_tier,omitempty"`
      ContextTokens int    `json:"context_tokens"`
  }
  ```
  - `Role`을 임베딩하지 않고 자체 `MarshalJSON`·`UnmarshalJSON`도 두지 않는다. 그래서 `Role`의 JSON 메서드가 승격되지 않는다. 표준 encoding이 다섯 키를 모두 쓰고 읽는다.
  - `Role`과의 변환은 메서드 `Target() Role`과 생성 함수 `NewRoleWindow(role Role, tokens int) RoleWindow`로 한다.
  - 엄격함은 decode하는 쪽이 맡는다. 콘솔 `/design/model` 입력은 지금처럼 `decodeConsole`(`console_write.go:93-101`, `DisallowUnknownFields`와 객체 하나 검사)로 읽는다. 따라서 `fallback`이나 오타 키는 400이다.
  - 출력 JSON 모양은 지금 `config.Role` marshal 결과와 같다: `{"provider","model","effort","service_tier"(빈 값 생략),"context_tokens"}`. 엔진 `designer.go:123-133`의 읽기 구조체는 바꾸지 않는다.
  - 다음이 이 타입을 같이 쓴다.
    - 콘솔 `/design/model` 입력 decode. `context_tokens`가 0이거나 생략이면 계산값을 쓰고, 계산값과 다른 양수는 지금처럼 400이다.
    - 방 모델 marshal(`designModel`, `designInitialModel`).
    - `designRoleWindows`.
    - 엔진 `design_review.go`의 리뷰 모델 snapshot.
- `designWindow`는 역할 항목 최솟값 대체를 없앤다. 저장 능력을 카탈로그로 한 `ResolveContextTokens`만 쓴다.
- 엔진 설계 메타(`designer.go`)는 실제 응답 모델이 선택과 다를 때 다음 순서로 창을 쓴다.
  1. 그 모델의 저장 능력 창(`models.shown`에 있을 때).
  2. 내장 표.
  3. 모르면 0.
- 콘솔 `/compare/add`는 arm 항목에 창을 채우지 않는다.
  - `addComparePlan`에 catalog 함수를 넘긴다. 이 함수는 provider마다 `consoleSavedCatalog`를 돌려주며 provider를 조회하지 않는다(§18.9).
  - 창을 모르면 지금처럼 `resolveRoleList(…, false)`가 거부한다.

## 3. 사용 모델 창 입력

**응답 계약 (`/api/settings/models` 항목)**
- `provider_tokens`(정수)를 더한다. 그 provider의 이번 조회가 성공했고 그 id에 양수 창을 줬을 때 그 값(`c.listed[provider].Catalog[id]`)이다. 조회 실패, 목록에 없는 id, 창 생략은 모두 0이다.
- `context_tokens`는 그 provider만으로 정한 표시용 해석값이다. 순서는 저장 능력(`consoleSavedCatalog(cfg.Models, provider)`) → 그 provider의 마지막 성공 창(`c.catalogByProvider[provider]`) → 내장 표다. 엔진 순서(`model_roles.go:29-54`)와 같다.
- 모든 provider 창을 id로 합친 `c.catalog`(`console_write.go:43`, `console_settings.go:247-251`)는 없앤다. 다른 provider의 같은 id 창은 판별에도 해석에도 섞이지 않는다.
- 화면은 provider가 창을 줬는지를 `provider_tokens`로만 판단한다. `context_tokens`는 저장 값으로 쓰지 않는다.

**창 칸 표시**
- `shownModelsCard`의 provider 그룹에서 다음을 모두 만족하는 줄에만 숫자 칸 `창`을 보인다. aria-label은 `<id> 컨텍스트 창 (토큰)`, min은 0이다.
  - 그 provider의 `status.ok`가 true이고 항목의 `capability_lookup_failed`가 아니다.
  - `provider_tokens`가 0이다. 즉 provider가 창을 주지 않았다.
  - 체크됐거나 역할에 쓰는 모델이다.
- 조회가 실패한 provider의 줄에는 칸을 두지 않는다. 이유는 그 그룹에 이미 보이는 `목록을 받지 못함 · 설정값만` 안내다(`views.js:721`). 그동안 저장 창은 그대로 유지된다.
- 칸 값은 편집 중 값 → 저장 창(`savedModels`) 순이고, 0이면 빈칸이다. 빈칸이고 `context_tokens`가 양수(예: 내장 표 값)면 그 숫자를 placeholder로 보인다. placeholder는 저장되지 않는다.

**편집 상태**
- 칸을 바꾸면 `state.windowEdits`(키 `<provider>:<id>` → 정수)에 기록하고 `models` 자동 저장을 부른다.
- 역할에 쓰지만 `models_shown`에 없는 모델에 값을 적으면 그 키를 `shown`에 넣어 함께 저장한다. 엔진은 `models.shown`의 능력만 읽기 때문이다.
- `models` 저장이 성공하면 그 저장에 실린 편집 값을 지운다. 이때 `savedModels`가 그 값을 갖게 된다(`console.js:2139`). 저장이 실패하거나 충돌하면 편집 값은 남는다. 메뉴를 다시 그리거나 `새 모델 갱신`을 해도 남는다.

**`settingsPayload("models")` 규칙** (shown의 키마다)
- 실시간 항목 m, 저장 항목 saved, 실패 여부 failed(`m.capability_lookup_failed` 또는 provider `status.ok===false`)를 본다.
- 창:
  1. failed가 아니고 `m.provider_tokens > 0`이면 provider 값.
  2. 아니면 `windowEdits`에 그 키가 있으면 편집 값.
  3. 아니면 `saved.context_tokens`, 없으면 0.
  - `context_tokens`(표 값 포함)는 쓰지 않는다. 그래서 표에만 있는 모델의 창이 저장 능력으로 굳지 않는다.
- `reasoning_efforts`·`service_tiers`: failed면 저장값, 아니면 실시간 값이다. 둘 다 없으면 null이다(지금 규칙 그대로, 성공 응답에 없으면 되살리지 않는다).
- 항목은 실패하지 않은 실시간 항목, 저장 항목, 편집 값 중 하나라도 있을 때 넣는다.
- 결과적으로 사람이 건드리지 않은 창은 조회가 실패하든 창 없이 성공하든 저장 창이 유지된다. 사람이 적은 창은 조회 상태와 관계없이 그대로 저장되며, provider가 창을 주는 모델에서만 provider 값이 이긴다.

**역할 행**
- 창 칸, `window-note`, `markWindow`가 없다. 역할 저장 본문 항목은 provider·model·effort·service_tier만 담는다.
- 창을 모르는 모델로 역할을 저장하면 서버가 400 `roles.<role>[<n>]: <model>의 창을 모른다. 사용 모델에서 창을 적어라`를 준다. 이 문구는 행 아래 `.model-error`에 보인다.

## 4. 역할 칸 화면

다음 기준을 따른다.
- [UI 표준](../core/ui-design-standard.md) §5.1 표·목록 행(`:198`)과 §5.2 그룹 행(`:208`).
- [UI/UX 원칙](../core/uiux-principles.md) 5 밀도.

**역할 머리**
- 높이 32, `--bg-sub`, 좌우 12.
- 이름(13/600) 뒤 같은 줄에 설명과 상속 안내(12, muted)를 둔다. 넘치면 말줄임하고 전체는 title로 본다.
- 오른쪽 세로 가운데에 모델 추가 `+`를 둔다.

**모델 행**
- 높이 36 한 줄, 아래 1px `--line`. 위쪽 선과 여백은 없다.
- 순서: fast 토글 → 모델 메뉴 트리거 → 오른쪽 강도 단계 → 배지.
- 모델 메뉴 트리거는 모델 이름(13/500)과 provider(12 muted)를 한 줄에 두고, 이름은 말줄임한다.
- 저장 상태 표시는 지금처럼 행 오른쪽 위에 겹친다(UI 표준 `:251`).

**역할 사이**
- 섹션 위쪽 1px 선을 없애고 24 간격만 둔다.
- 그대로 두는 것: 두 열 배치, 좁은 화면의 한 열 순서, 드래그, 메뉴의 위로/아래로.
- 터치 기기의 44 최소 터치 규칙(`console.css:932`)이 우선한다.

**UI 표준 문서**
- §5.2에 "역할 칸 머리" 항목을 한 줄 더한다.
- 테두리 상자를 쓰지 않으므로 비교 목록 카드 금지 규칙(`:16`)에는 걸리지 않는다.

## 5. 실패 경로와 운영 파일

**`shown-window`만 착륙한 상태**
- 콘솔은 역할 저장에 창을 보내지 않는다. 그래서 역할을 저장하면 그 역할의 `context_tokens`가 파일에서 빠진다.
- 창을 모르는 모델이면 400 안내가 난다. `사용 모델`에서 창을 적으면 된다.
- 엔진은 아직 남은 역할 키도 읽는다.

**provider 조회 실패 중**
- 그 provider 줄에는 창 칸이 없고, 저장 창·능력은 그대로 저장된다.
- 실패 전에 적어 두고 아직 저장되지 않은 창은 편집 값으로 그대로 저장된다.

**`window-per-model` 착륙 뒤**
- 운영 파일의 `roles.implementer[0].context_tokens`는 G-265 규칙으로 버려지고 WARN이 한 번 남는다.
- 그 모델의 창은 저장 능력, provider 카탈로그, 표 중 하나에서 온다.
- 셋 다 모르면 §11.2대로 그 항목을 모델 사슬에서 빼고 WARN `role context window unknown`을 남긴다. 운영자는 `사용 모델`을 한 번 저장하거나 창을 적는다.

**비교 plan**
- arm 항목의 `context_tokens`는 `compare arm <name>: unknown key …`로 거부된다. G-265 규칙이며 새 코드는 없다.

**설계 대화**
- 기존 방 모델 snapshot JSON은 모양이 같으므로 그대로 읽힌다.

## 6. 하지 않는 것

1. 역할 카드화, 카드를 끌어 위치 바꾸기, 카드 순서 저장. 사람이 취소했다.
2. 옛 역할 창 값을 `models.capabilities`로 옮기는 코드, 이 키만 따로 거부하거나 무시하는 코드.
3. 운영 `theora.json`을 Task가 직접 고치는 일. 구현자는 운영 파일에 닿지 않는다(§3.5-3).
4. 내장 창 표(`context.go:24-32`)에 모델을 더하는 일. 숫자 근거가 없고, provider 값으로 채운다.
5. provider 카탈로그 조회 방식, 계정 표, 설계 대화의 모델 선택 화면 변경.
6. 비교 화면의 arm 모델 선택 UI 변경.
7. provider 조회가 실패한 동안의 창 입력. 실패 중에는 그 provider가 창을 주는지 알 수 없어서 칸을 두지 않는다(§3).

## 7. Task

1. **`shown-window` — 창 입력을 역할 행에서 사용 모델로 옮긴다** (약 220줄) — §2, §3, §5. 부족한 것: 1-2, 1-3, 1-4, 1-5, 1-9. 완료 조건 테스트:
   - `TestConsoleModels`의 `ConsoleModelCapabilities`(`cmd/theora/console_model_capabilities_contract_test.go`): 실제 응답 생성 경로(httptest provider 본문 → `consoleModelNames` → `/api/settings/models`)로 다음을 단언한다.
     - claude가 `claude-opus-9`를 창 없이 주면 그 항목은 `provider_tokens` 0, `context_tokens` 1000000(표)이다.
     - codex가 `shared`를 창 없이, coral이 `shared`를 `context_length` 777로 주면 codex `shared`는 `provider_tokens` 0·`context_tokens` 0이고, coral `shared`는 777·777이다.
     - 저장 능력 `xai:kept`가 4321이고 xai가 `kept`를 창 없이 주면 `provider_tokens` 0·`context_tokens` 4321이다.
     - 기존 `z` 901 기대 항목에는 `provider_tokens` 901을 더한다. 실패 뒤 창 유지 단언(`:112`)은 `c.catalogByProvider`로 같은 의도를 검사한다.
   - `TestConsoleSettings`의 settingsBrowser(`cmd/theora/console_account_table_test.mjs`): fixture 항목에 `provider_tokens`를 넣고 다음을 단언한다.
     - (a) `provider_tokens` 0인 체크된 `codex:unknown` 줄에 창 칸이 보인다. 300을 적으면 다음 `/settings/models` 본문의 `capabilities["codex:unknown"].context_tokens`가 300이다.
     - (b) `provider_tokens` 0이고 `context_tokens` 1000000(표 값)인 체크된 `codex:tabled` 줄에 창 칸이 보이고, 값은 빈칸, placeholder는 1000000이다. 손대지 않고 다른 모델을 저장하면 본문 창은 0이다.
     - (c) 역할에 쓰지만 `models_shown`에 없는 모델에 창을 적으면 그 키가 `shown`에 들어가 함께 저장된다.
     - (d) 조회가 창 없이 성공한 `claude:retained`는 저장 창 234567을 유지하고, `reasoning_efforts`·`service_tiers`는 null이다(442행 기대 변경).
     - (e) `provider_tokens` 100인 `codex:extra` 줄에는 창 칸이 없고 본문은 100을 보낸다.
     - (f) 조회가 실패한 provider의 줄에는 창 칸이 없다. 그 provider의 항목은 저장값(창·강도·tier)을 그대로 보낸다. `codex:unknown`에 창을 적고 저장이 끝나기 전에 codex 목록이 실패로 바뀌어도 본문 창은 적은 값이다.
     - (g) 역할 저장 본문 항목은 provider·model·effort·service_tier만 담는다.
     - 역할 행 창 칸을 쓰던 기존 단언(391·416·457–459·485·502–542행)은 같은 의도를 effort·tier 편집으로 검사하게 바꾼다. 그 의도는 직렬 자동 저장, 대기 초안 유지, 상속 갱신이다.
   - `TestConsoleModels`의 `RolesSaveRejectsUnknownWindow`(`console_model_save_contract_test.go`): 400 본문 `roles.implementer[0]: claude-sonnet-5-5의 창을 모른다. 사용 모델에서 창을 적어라`와 파일 불변을 단언한다.
   - `TestSavedModelChoices`(`console_shown_test.go`): `c.catalog` 대신 `c.catalogByProvider`에 9999를 넣어도 `designModel` 창이 저장 능력 1234라는 단언을 유지한다(준비 수정만).

   변경 허용 경로: `cmd/theora/console/views.js`, `cmd/theora/console/console.js`, `cmd/theora/console/console.css`, `cmd/theora/console_settings.go`, `cmd/theora/console_write.go`, `cmd/theora/console_account_table_test.mjs`, `cmd/theora/console_model_save_contract_test.go`, `cmd/theora/console_model_capabilities_contract_test.go`, `cmd/theora/console_shown_test.go`, `docs/core/design/18-console.md`, `docs/core/design/08-providers.md`. touches: `cmd/theora/console/views.js`, `cmd/theora/console/console.js`, `cmd/theora/console/console.css`, `cmd/theora/console_settings.go`, `cmd/theora/console_write.go`, `docs/core/design/18-console.md`, `docs/core/design/08-providers.md`. deps: 없음.

   brief — 왜: 창을 적을 곳이 역할 행뿐이라 같은 모델의 창이 역할마다 따로 정해졌다. 조회가 창 없이 성공하면 모델에 적은 창도 지워졌다. 설정 모델 응답의 창은 표 값과 다른 provider 값이 섞여 provider가 창을 줬는지 알 수 없었다. 무엇을: 응답에 provider 원값 `provider_tokens`를 더하고 해석값은 provider별로만 정한다. 역할 행의 창 칸을 없앤다. `사용 모델`에서 조회가 성공했고 provider가 창을 주지 않은 모델에만 창 칸을 보이고, 편집 값과 저장 창이 `models.capabilities`에 남게 한다. 역할 저장 400은 사용 모델을 가리키게 한다. 어떻게: 기존 `consoleModelNames`의 `list.Catalog`와 `c.catalogByProvider`를 쓰고 합친 `c.catalog`를 없앤다. 기존 `shownModelsCard`·`settingsPayload("models")`·`/settings/models` 저장(능력 전체 교체)에 `windowEdits`를 더한다. `readRoles`에서 창을 빼고 `markWindow` 경로를 지운다. DESIGN 두 곳을 제자리에서 고친다: §18.9의 사용 모델·창 칸 문장(`18-console.md:213-214`), §8.3의 응답 항목·성공 응답 metadata 문장(`08-providers.md:88`, `provider_tokens`와 창만 저장값 유지).

2. **`window-per-model` — 역할의 창 필드를 지우고 모델 창만 쓴다** (약 300줄) — §2, §5. 부족한 것: 1-1, 1-6, 1-7. 완료 조건 테스트:
   - `core/config` `TestContextWindow`: 해석 표에서 역할 설정 열을 지운다. catalog → 표 → 오류 순서와 오류 문구 `모델 new-model의 창을 모른다. 사용 모델에서 창을 적어라 (roles.reviewer)`를 단언한다. 역할 `context_tokens` 저장 왕복 부분은 지운다. `RoleWindow`를 marshal하면 다섯 키(`service_tier` 빈 값은 생략)와 양수 `context_tokens`가 나오고, 같은 JSON을 decode하면 원래 값으로 돌아온다.
   - `TestConfigParsing`: 역할 목록 항목에 `"context_tokens":1048576`이 있는 파일이 성공하고 `Unknown`이 `roles.implementer[0].context_tokens`다. 기존 invalid 행 `{"roles":{"implementer":{"context_tokens":-1}}}`은 성공 행으로 옮기고 `roles.implementer.context_tokens` 경로를 단언한다.
   - `cmd/theora` `TestRoleWindows`: 파일 역할 항목에 `context_tokens:500000`, 저장 능력에 1048576이 있으면 채택 창이 1048576이고 출처가 `catalog`다(`model_roles_test.go:128` 행 기대 변경).
   - `TestConsoleDesignRoomModels`: 정상 요청 `{"provider","model","effort","context_tokens":<저장 능력 창>}`이 200이고, 방 모델 JSON의 `context_tokens`가 역할 항목의 창(파일의 9999)과 무관하게 저장 능력 창(양수)이다. `context_tokens`를 생략한 요청도 같은 창으로 200이다. 계산값과 다른 양수는 400이고, `fallback` 같은 모르는 키가 있는 model 객체도 400이다.
   - `TestComparisonViews`: arm 항목 `context_tokens`가 `unknown key`로 거부된다(`compare_contract_test.go:62` 기대 변경). `TestSavedModelChoices`의 콘솔 비교 사례(`console_shown_test.go:81-95`)는 arm 창이 저장 능력에서 온다는 단언 그대로 통과한다.
   - `core/engine` `TestDesignReviseModel`: 역할 항목 창(1234·100) 대신 저장 능력 창이 snapshot된다. snapshot JSON에는 양수 `context_tokens` 키가 있다. 저장 능력도 표도 없으면 거부된다(`contract_design_quota_test.go:160-168` 행 변경).
   - `TestDesignConversation`: 사례 한 줄을 더한다. 실제 응답 모델이 선택과 다를 때 `ContextWindow`가 그 모델의 저장 능력 창이며 역할 항목 값이 아님을 보인다.
   - 역할 창에 기대던 다른 fixture(`contract_design_review_test.go:40`의 reviewer 166667 등)는 저장 능력으로 옮기고 단언은 유지한다(§3.5-1).

   변경 허용 경로: `core/config/`, `core/engine/`, `cmd/theora/console_design.go`, `cmd/theora/console_design_choices.go`, `cmd/theora/console_compare.go`, `cmd/theora/model_roles_test.go`, `cmd/theora/console_design_models_test.go`, `cmd/theora/console_design_contract_test.go`, `cmd/theora/compare_contract_test.go`, `cmd/theora/console_shown_test.go`, `cmd/theora/console_model_save_contract_test.go`, `cmd/theora/console_write_contract_test.go`, `cmd/theora/console_model_capabilities_contract_test.go`, `cmd/theora/console_assistant_contract_test.go`, `docs/core/design/11-config.md`, `docs/core/design/08-providers.md`, `docs/core/design/20-design-chat.md`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`. touches: `core/config/config.go`, `core/config/context.go`, `core/config/roles.go`, `core/engine/designer.go`, `core/engine/design_review.go`, `cmd/theora/console_design.go`, `cmd/theora/console_design_choices.go`, `cmd/theora/console_compare.go`, `docs/core/design/11-config.md`, `docs/core/design/08-providers.md`, `docs/core/design/20-design-chat.md`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`. deps: `shown-window`, `config-unknown-ignore/unknown-keys`.

   brief — 왜: 역할 항목의 창이 모델 창보다 먼저 쓰여, 같은 숫자를 두 곳에서 정할 수 있다. 파일 값과 실제 창이 어긋나도 드러나지 않는다. 무엇을: `Role.ContextTokens`를 지우고 모든 창 해석을 저장 능력 → provider 카탈로그 → 표로만 한다. 방·리뷰 모델 JSON 모양은 유지한다. 어떻게:
   - 필드, 음수 검사, 상속 0 명시를 지운다.
   - `ResolveContextTokens`의 첫 분기와 오류 문구를 바꾼다.
   - 방·리뷰 모델은 `Role`을 임베딩하지 않은 평면 `config.RoleWindow`로 읽고 쓴다. 콘솔 입력은 `decodeConsole`로 엄격하게 읽는다.
   - `designWindow`·설계 메타·콘솔 비교가 쓰던 역할 값 경로를 저장 능력 카탈로그로 바꾼다.
   - 남은 운영 키는 G-265의 모르는 키 규칙에 맡긴다.
   - 다음 DESIGN 문장을 제자리에서 고친다.
     - §11.2(`11-config.md:40`)
     - §11.6(`:98`)
     - §8.3(`08-providers.md:88`의 "명시 context_tokens")
     - §20.2(`20-design-chat.md:43`·`:45`)
     - §20의 사용량 문단(`:166`)
     - §18.9 `/compare/add` 행(`18-console.md:285`)
     - TESTS.md `ContextWindow`·`RoleWindows`

3. **`role-rows` — 역할 칸을 머리 띠와 한 줄 모델 행으로 한다** (약 60줄) — §4. 부족한 것: 1-8. 완료 조건 테스트: `TestConsoleSettings`의 settingsBrowser가 새 마크업에서 기존 단언을 그대로 통과한다. 그 단언은 역할 행 포인터 드래그 순서 변경과 취소, 메뉴 위로/아래로·삭제, 저장 표시가 `.role-entry` 안에 있는 것(368·418행), 모델 메뉴 트리거에 chevron이 없는 것이다. 여기에 단언 한 줄을 더한다: 모델 이름과 provider가 같은 `.model-name` 버튼 안에 있고, 그 버튼을 누르면 모델 메뉴가 열린다. 색·px·간격은 DESIGN §3.3에 따라 테스트하지 않는다. 리뷰가 UI 표준 §5.1·§5.2와 대조하고, 착륙 뒤 REVIEW-PROTOCOL §8 화면 검수로 본다. 변경 허용 경로: `cmd/theora/console/console.css`, `cmd/theora/console/views.js`, `cmd/theora/console_account_table_test.mjs`, `docs/core/design/18-console.md`, `docs/core/ui-design-standard.md`. touches: `cmd/theora/console/console.css`, `cmd/theora/console/views.js`, `docs/core/design/18-console.md`, `docs/core/ui-design-standard.md`. deps: `shown-window`.

   brief — 왜: 역할 머리 위와 모델 행 위에 같은 선이 있다. 모델 행이 두 줄이고 여백이 커서 역할 하나가 덩어리로 보이지 않는다. 무엇을: 역할 머리는 `--bg-sub` 32 띠, 모델 행은 36 한 줄로 하고, 역할 사이는 선 없이 24로 띄운다. 어떻게:
   - `.settings-section::before`와 `.role-entry`의 위쪽 선·여백을 걷어 낸다.
   - 머리와 행을 UI 표준의 그룹 행·목록 행 규칙에 맞춘다.
   - `roleEntry`의 이름과 provider를 한 줄로 둔다. 드래그·메뉴·저장 표시 로직은 건드리지 않는다.
   - DESIGN §18.9 역할 칸 문장(`18-console.md:212`)을 제자리에서 고친다.
   - UI 표준 §5.2에 역할 칸 머리 항목을 더한다.
