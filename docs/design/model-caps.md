# 모델별 추론 강도·Fast를 provider가 알려준 대로 보인다 (model-caps)

## 0. 결과

사용자 요청(2026-10-19): 비서·설계에서 Opus 5.5가 effort `high`로 고정되고 `지원 미확인`이 뜬다. 모델별 가능한 effort를 전수조사하고, Fast가 안 되거나 지원 미확인인 모델은 Fast 아이콘을 보이지 않는다.

- 설정 `Role·모델` 탭에서 보일 모델을 저장하면 Claude·xAI 모델도 provider가 알려준 추론 강도가 기록되고, 비서·설계·역할·비교 화면의 강도 단계가 그 목록을 따른다.
- 표시하는 강도는 provider가 알려준 값이다. 순서는 `none, low, medium, high, xhigh, max`이다. 요청 API가 거부하는 것으로 확인된 `ultra`만 뺀다.
- Fast 버튼(⚡)과 켜짐/꺼짐 표시는 그 모델의 저장 능력에 Fast tier가 있을 때만 보인다. 미지원·미확인이면 버튼과 Fast 안내 문구를 숨긴다. 역할 행·비교 arm도 같다.
- 확인: 아래 실측 표의 모델을 fixture로 쓴 실행 검사에서 강도 단계와 Fast 버튼 노출이 표와 같다.

### 실측 (2026-10-19, 이 세션)

provider 모델 목록 원문과 실제 요청으로 확인했다.

| provider | 모델 | 목록이 알려준 effort | 실제 요청 | Fast(service_tier) |
| --- | --- | --- | --- | --- |
| claude | opus-5-5, sonnet-5-5, haiku-5-5, fable-5-1 | low·medium·high·xhigh·max (`capabilities.effort.<level>.supported`) | opus low·max OK, haiku max OK, `ultra` 400 | 목록에 없음, Theora는 Codex만 보냄 → 숨김 |
| claude | opus-4-5-20251101 | low·medium·high (xhigh·max false) | xhigh 400 | 숨김 |
| xai | grok-4.7 | low·medium·high·xhigh (`capabilities.reasoning_effort`) | xhigh OK, none·max 400 | 숨김 |
| xai | grok-4.3 | none·low·medium·high·xhigh | 요청 미실행 | 숨김 |
| codex | gpt-6.1-sol, gpt-6-sol, gpt-6-astra | low·medium·high·xhigh·max·ultra | ultra 400 (`Supported values: none, minimal, low, medium, high, xhigh, max`) | priority, low+priority OK |
| codex | gpt-6-luna | low·medium·high·xhigh·max | ultra 400 | priority |

## 1. 부족한 것

1. `core/codex/catalog.go`의 `ListedModels`는 Claude·xAI 응답도 Codex 필드(`supported_reasoning_levels`, `service_tiers`)로만 읽는다. Claude는 `capabilities.effort`, xAI는 `capabilities.reasoning_effort`로 주므로 항상 nil(미확인)이다.
2. 인식 강도에 `ultra`가 있고 `none`이 없다. `ultra`는 Codex 카탈로그가 광고하지만 요청 API는 거부한다. `none`은 xAI grok-4.3이 알려준다.
3. `design.js`의 Fast 버튼은 미지원·미확인에도 비활성 상태로 보이고 `Fast 미지원`/`Fast 지원 미확인` 안내를 쓴다.
4. 역할 행(`console.js roleEffort`)은 provider별 하드코딩 표(codex low~xhigh, claude low~high, xai low·high)를 쓰고 Fast를 `provider==='codex'`로 정한다. 비교 arm은 low·medium·high 고정 select와 같은 provider 규칙을 쓴다. 저장 능력과 다르다.
5. 강도 목록·Fast 판정이 `design.js`(`modelLevels`, `fastTier`)에만 있다. 세 화면이 같은 함수를 쓰도록 `views.js`로 옮긴다.

## 2. Task

### caps — provider 능력 파싱과 세 화면의 강도·Fast 표시를 고친다

읽을 것: 본 설계 §0~2, DESIGN §8.3(`docs/core/design/08-providers.md`), §18의 역할 행·비교 만들기(`docs/core/design/18-console.md`), §20의 설계·비서 모델 선택(`docs/core/design/20-design-chat.md`).

- `ListedModels`: 기존 필드가 없을 때 Claude `capabilities.effort`(`supported:false`면 빈 목록, 단계별 `supported:true`만), xAI `capabilities.reasoning_effort` 배열을 읽는다. 필드 누락·형식 오류는 nil(미확인), 명시적 빈 목록은 빈 slice로 기존 규칙을 지킨다. 인식 강도는 `none, low, medium, high, xhigh, max` 순서이며 `ultra`는 버린다. `design.js`의 `effortOrder`도 같은 목록이다.
- `views.js`에 강도 목록·Fast tier 판정 함수를 두고 `design.js`·`console.js`가 쓴다. 역할 행과 비교 arm은 선택 모델의 저장 능력(`/api/settings`의 models)으로 강도 단계를 만들고, 미확인이면 설계 화면처럼 현재 값만 둔다.
- 목록 밖 저장 값: 화면은 그 값과 `지원 목록에 없음`을 보이고 지우지 않는다. 설계·비서 슬라이더는 목록이 있으면 비활성으로 두지 않고(`index<0`이어도) 목록 안 값으로 바꿀 수 있다. 전송 허용은 서버의 기존 `checkDesignModel` 규칙(능력 목록 안이거나 같은 모델 역할의 저장 값) 그대로이며 그 밖은 기존 오류로 거부한다. 역할 행 저장은 지금처럼 능력으로 effort를 검사하지 않는다.
- 명시적 빈 목록(Claude `effort.supported:false`): 강도 단계 없이 현재 값만 보이고 `강도 미지원`이라고 안내한다. 모델을 고를 때 effort를 빈 값으로 바꾸지 않는다(`chooseModel`의 `levels[0]||''` 경로). 전송은 서버의 기존 `checkDesignModel` 규칙을 따른다: 같은 모델 역할에 저장된 비어 있지 않은 effort면 허용, 그 밖은 거부. effort 없는 Claude 요청 지원은 이 Goal 밖이다.
- Fast 버튼·상태 표시·Fast 안내는 Fast tier가 있을 때만 보인다(`hidden`). 숨겨진 경우 저장된 service_tier는 바꾸지 않던 기존 규칙(미지원 모델로 바꾸면 default로 돌림)을 그대로 둔다.
- DESIGN §8.3·§18·§20의 해당 문장을 현재 동작으로 고친다. 새 provider 호출·저장 형식·API는 더하지 않는다. 생산 변경 예상 약 80~120줄. 전체 검사는 gate가 한다.

변경 허용 경로:
- `core/codex/catalog.go`
- `core/codex/contract_model_catalog_test.go`
- `cmd/theora/console/design.js`
- `cmd/theora/console/console.js`
- `cmd/theora/console/views.js`
- `cmd/theora/console_model_capabilities_contract_test.go`
- `cmd/theora/console_rows_test.mjs`
- `cmd/theora/console_account_table_test.mjs`
- `cmd/theora/console_assistant_test.mjs`
- `docs/core/design/08-providers.md`
- `docs/core/design/18-console.md`
- `docs/core/design/20-design-chat.md`

touches: `core/codex/catalog.go`, `cmd/theora/console/design.js`, `cmd/theora/console/console.js`, `cmd/theora/console/views.js`, `docs/core/design/08-providers.md`, `docs/core/design/18-console.md`, `docs/core/design/20-design-chat.md`. deps: 없음.

완료 조건:
- 실측 응답 형태의 Claude(effort 전부 true / 일부 false / effort 누락)·xAI(reasoning_effort 있음 / 없음 / none 포함) fixture로 `ListedModels` 결과가 §0 표와 같고 `ultra`만 빠지며 `none`은 남는다.
- 실제 JS 실행으로 설계·비서 화면, 역할 행, 비교 arm에서 Claude 모델은 5단계·Fast 숨김, Codex 모델은 Fast 보임, 능력 미확인 모델은 현재 값 하나·Fast 숨김임을 확인한다.
- 강도 목록 밖의 저장 값이 표시·보존되고, 슬라이더로 목록 안 값으로 바꿀 수 있으며, 그대로 전송하면 기존 서버 규칙대로 처리된다.
- 빈 목록 모델을 고르면 effort가 빈 값으로 저장되지 않는다(`/design/model` 요청 본문 확인).

brief — 왜: Claude·xAI 능력이 파싱되지 않아 강도 선택이 막히고 Fast 버튼이 쓸 수 없는 모델에도 보인다. 무엇을: provider별 능력 필드 파싱과 세 화면의 공통 강도·Fast 표시. 어떻게: catalog 파싱에 두 provider 형태를 더하고, 판정 함수를 views.js로 모아 세 화면이 쓴다.

## 3. 착륙 뒤 운영자 확인

- 저장된 `models.capabilities`가 현재 비어 있다. 착륙·재빌드 뒤 설정 `Role·모델` 탭에서 보일 모델을 한 번 다시 저장해 능력을 기록한다.
- 비서에서 Opus 5.5의 강도 슬라이더가 low~max로 움직이고 ⚡가 보이지 않는지, Codex 모델에서 ⚡가 보이는지 화면으로 확인한다.
- 범위 밖 관찰: Claude 요청은 effort를 줄 때 adaptive thinking을 쓰므로 opus-4-5처럼 adaptive 미지원 모델은 effort 요청이 400이다. 보일 모델에 없으므로 이 Goal에서 다루지 않는다.
