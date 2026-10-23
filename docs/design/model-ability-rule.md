# 모델 능력 판정을 한 함수로 모은다 (model-ability-rule)

사용 모델의 창·강도·Fast 값을 provider·편집·저장 값 중 무엇으로 정할지는 `views`의 함수 하나가 정하고, 사용 모델 표·편집 버튼·편집 popover·`models` 저장 본문이 모두 그 결과를 쓴다.

## 0. 결과

- **처음 요청.** retro 카드 R9201.1: 모델 창·강도 저장 규칙이 여러 곳에 흩어져 설정 Goal마다 같은 결함(저장값이 0·null로 지워짐, 화면 미갱신)이 리뷰에서 반복된다(shown-window 반려 3회·리뷰 4라운드). 규칙을 한 함수로 모으고 동작 테스트로 고정한다.
- **사람의 결정.**
  - 카드의 수용 테스트 1~5는 이미 `console_account_roles_test.mjs`에 동작 테스트로 있으므로 다시 만들지 않는다.
  - 범위는 A: 판정 함수 하나를 만들고 네 곳(표·편집 가능 여부·popover 값·저장 본문)이 모두 그것을 쓴다.
  - Fast 표시의 (a)/(b) 선택은 없어졌다. 서버는 조회 실패 때 능력 정보를 비워 보내므로 지금 화면과 저장이 어긋나는 경우가 실제로 생기지 않는다. 함수는 저장 본문의 현재 규칙(조회가 성공했을 때만 provider tier, 아니면 저장 tier)을 쓴다.
- **결과(관찰 가능한 상태).** 같은 입력(이번 조회 항목·provider 상태·저장 능력·편집 값)에 대해 사용 모델 표의 `창`·`강도`·`Fast` 칸, 편집 버튼 유무, popover의 창 값·강도 체크, `settingsPayload('models')`의 `capabilities[key]`가 한 함수의 결과로 서로 같다. 서버가 실제로 보내는 데이터에서 화면과 저장 결과는 착륙 전과 같다.
- **확인 방법.**
  - `리뷰 전 필수` — 소유자: implementer, 환경: attempt worktree, 결과: `go test ./cmd/theora -run ^TestConsoleSettings$ -count=1`이 새 시나리오 `console_account_ability_test.mjs`를 포함해 exit 0, 보존 evidence: 엔진이 기록하는 candidate gate 결과(`cmd/theora` 묶음). 설계자가 현재 main에서 같은 명령을 실행해 exit 0(`ok ... 40.154s`)을 확인했다(새 시나리오는 아직 없음).
  - `착륙 뒤 운영 관찰` — 소유자: 운영자, 환경: 실제 콘솔 Role·모델 탭, 결과: 사용 모델 표의 창·강도·Fast와 편집 버튼이 착륙 전과 같게 보인다([REVIEW-PROTOCOL §8](../REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자)), 보존 evidence: 검수 메모.
  - `착륙 뒤 운영 관찰` — 소유자: retro, 환경: 다음 설정 모델·역할 규칙을 바꾸는 Goal, 결과: 그 Task의 `review_rejected`·`review_rounds`를 이번 기준(반려 3회, 4라운드)과 비교, 보존 evidence: retro 카드. 한 기간으로 인과를 단정하지 않는다.

## 1. 부족한 것

1-1. 같은 우선순위 규칙("이번 조회가 성공하면 provider 값 → 편집 값 → 저장 값")이 네 곳에 따로 적혀 있다.
  - 표: `cmd/theora/console/views.js.d/30-models.js:32-41` (`modelAbilities`)
  - 편집 가능 여부: `cmd/theora/console/console.js.d/36-models.js:64-71` (`modelParts`)
  - popover 값: `cmd/theora/console/console.js.d/36-models.js:72-79` (`modelValues`)
  - 저장 본문: `cmd/theora/console/console.js.d/56-settings-save.js:14-24` (`settingsPayload`의 `addModel`)
  - "조회 성공(given)" 판정도 네 번 적혀 있고 모양이 다르다(`30-models.js:34`는 `!!live` 없음, `36-models.js:67,75`·`56-settings-save.js:17`은 있음).
1-2. Fast tier 규칙이 표와 저장 본문에서 다르게 적혀 있다. 표는 조회 실패 때 `stored.service_tiers ?? m.service_tiers`로 조회 항목 값까지 본다(`30-models.js:40`). 저장 본문은 저장 tier만 보고 없으면 `null`이다(`56-settings-save.js:20,23`). 서버는 조회 실패 때 그 provider의 능력을 비우므로(`cmd/theora/console_settings.go:264-265`, 항목 생성 `:300`) 지금 데이터에서는 결과가 같다. 코드를 읽고 판단했고 실행으로 재현하지는 않았다.
1-3. 표·popover·저장 본문이 같은 입력에서 같은 값을 내는지 함께 보는 테스트가 없다. 저장 본문은 `cmd/theora/console_account_roles_test.mjs:351,359,404,408`, 표는 `cmd/theora/console_account_models_test.mjs:59-68`에서 따로 본다. 그래서 한 곳만 고치면 테스트가 그 차이를 잡지 못한다.
1-4. DESIGN §18.9의 사용 모델 창 설명이 실제 표 순서와 다르고(`docs/core/design/18-console.md:255`는 `창` 칸 값을 "편집 중 값 → 저장 창 순"이라 적지만 표는 provider 양수 창을 먼저 본다, `30-models.js:38`), 표의 Fast 출처와 판정의 소유자를 적지 않는다(`18-console.md:254`는 "Fast는 지원하면 아이콘만"). TESTS.md의 ConsoleSettings 계약(`docs/core/TESTS.md:279`)도 세 출력의 일치를 약속으로 적지 않는다.

재사용할 기존 동작(관찰):
- 미완성 입력이 편집이 되지 않음 `console_account_roles_test.mjs:349-359`, 일부러 비운 칸의 지우기 전송 `:360-361`, 측정 실패가 저장값을 지우지 않음 `:398-408`, 응답 대기 중 편집 유지 `:334-344`, 저장 뒤 역할 행 다시 그리기 `:438-441`. 입력 해석(`56-settings-save.js:160-172`)과 저장 성공 뒤 편집 정리(`:85-93`)는 이미 한 곳씩이다.
- 설정 브라우저 시나리오는 `console_account_` 접두와 `_test.mjs` 접미의 파일을 이름순으로 모두 돌리므로(`cmd/theora/browser_contract_test.go:17-40,56-58`) 새 시나리오 파일을 더해도 Go 목록을 고치지 않는다. 준비는 `cmd/theora/console_account_setup.mjs`(모델 목록 `:134`, claude 상태 실패 포함)를 쓴다.

## 2. 판정 함수

`cmd/theora/console/views.js.d/30-models.js`에 `export function modelAbility(live,status,stored,windowEdit,effortEdit)`를 둔다. 순수 함수이며 DOM·`state`를 읽지 않는다.

- 입력: `live`(그 provider 이번 조회 항목, 없으면 `undefined`), `status`(`models.status[provider]`), `stored`(`savedModels[provider]`의 같은 id 항목, 없으면 `undefined`), `windowEdit`·`effortEdit`(편집 값, 없으면 `undefined`).
- 출력 `{given,providerWindow,providerEfforts,window,efforts,tiers,windowPart,effortPart}`:
  - `given` = `!!live && !live.capability_lookup_failed && status?.ok!==false`
  - `providerWindow` = given이면 `Number(live.provider_tokens||0)`, 아니면 0
  - `providerEfforts` = given이고 `live.reasoning_efforts`가 배열이면 그 배열, 아니면 `null`
  - `window` = `providerWindow>0` → `windowEdit`(undefined 아니면) → `Number(stored?.context_tokens||0)`
  - `efforts` = `providerEfforts` → `effortEdit`(undefined 아니면) → 저장 배열 → `null`
  - `tiers` = given이면 `live.service_tiers ?? null`, 아니면 `stored?.service_tiers ?? null`
  - `windowPart` = `providerWindow===0`, `effortPart` = `providerEfforts===null`

편집 값 0과 빈 배열은 "적은 값"이므로 그대로 결과가 된다(지우기). 판정은 이 함수 밖에 다시 적지 않는다.

## 3. 네 소비자

- 표(`shownModelsCard`): `modelAbilities`를 없애고 각 행에서 `modelAbility`를 부른다. `창`·`강도` 칸 글자, `설정값` 표시, 편집 버튼 유무(`checked && windowPart`/`effortPart`), `Fast` 아이콘(`fastTier({service_tiers:tiers})`)이 그 결과를 쓴다.
- `modelParts(key)`: key를 provider·id로 나누고 `modelAbility`의 `windowPart`·`effortPart`를 돌려준다.
- `modelValues(key)`: `windowValue`=`window`, `effortList`=`efforts||[]`. `placeholder`(조회 항목의 해석값 `context_tokens`)는 popover만의 표시이므로 지금처럼 둔다.
- `settingsPayload('models')`의 `addModel`: `{context_tokens:window,reasoning_efforts:efforts,service_tiers:tiers}`. 키를 싣지 않는 조건(`!given && !stored`이고 편집 없음, `56-settings-save.js:19`)과 `shown` 추가 규칙(`:25-26`)은 값 우선순위가 아니므로 그대로 둔다.

네 곳의 `live`·`stored` 찾기는 key를 provider·id로 나눠 `state.settings.models`·`state.settings.savedModels`에서 찾는 같은 방식을 쓴다. 표는 이미 받은 인자(`models`·`saved`·편집 객체)에서 찾는다. 입력 해석(`windowEdit`·`effortEdit`), 저장 성공 뒤 편집 정리·`paintRoleCapabilities`, 409 처리는 바꾸지 않는다.

## 4. 테스트

새 시나리오 `cmd/theora/console_account_ability_test.mjs`(설정 브라우저 묶음에 자동 포함)가 `openAccounts`·`installSettings`로 준비한 뒤, 아래 경우마다 같은 입력을 `state.settings.models`·`status`·`savedModels`·`windowEdits`·`effortEdits`·`models_shown`에 넣고 표를 다시 그려 세 출력을 함께 단언한다: 표의 `창`·`강도` 칸 글자와 Fast 아이콘 유무·편집 버튼 유무, popover를 열었을 때 창 입력 값과 체크된 강도, `settingsPayload('models').capabilities[key]`. 각 경우는 기대값을 직접 적고(셋이 같은 틀린 값으로 일치하는 것을 막는다) 세 출력이 그 값과 같은지 본다.

| 경우 | 입력 | 기대 |
| --- | --- | --- |
| 조회 성공 | provider 창 양수·강도 목록·Fast, 저장값은 다른 값 | provider 값, 편집 버튼 없음, 본문도 provider 값 |
| 항목 조회 실패 | `capability_lookup_failed`인 항목에 창·강도·Fast가 남아 있음, 저장 창 5000·강도 `['low']`·tier 없음 | 표 `5,000`+`설정값`, `low`, Fast 없음; popover 5000·low; 본문 `{5000,['low'],null}` |
| provider 상태 실패 | `status.ok=false`, 저장 tier에 Fast | 저장값, 표 Fast 아이콘 있음, 본문 tier Fast |
| provider 창 0 | 조회 성공, `provider_tokens:0`, 강도 목록 있음, 저장 창 있음 | 창만 편집 버튼, 창은 저장값, 강도는 provider 값 |
| 편집 0·빈 목록 | 위 실패 경우에 편집 창 0·강도 `[]` | 표 `—`·`미지원`; popover 빈 창·체크 없음; 본문 `{0,[],…}` |
| 저장값 없음 | 조회 실패, 저장 항목 없음, 편집 없음 | 표 `—`·`미확인`; 본문에 그 key 없음 |

"항목 조회 실패" 줄은 조회 실패 항목에 남은 Fast를 표가 따로 보는 지금 코드(`30-models.js:40`)에서 실패하므로 판정이 하나인지 가린다. 기존 `console_account_roles_test.mjs`·`console_account_models_test.mjs` 단언은 그대로 통과해야 한다. 모두 `TestConsoleSettings` 하나로 돈다(§3.3 계약 하나에 테스트 하나, 새 Go 테스트 없음).

## 5. 문서

- DESIGN §18.9(`docs/core/design/18-console.md`)의 사용 모델 설명을 현재 동작으로 고친다: 창·강도·Fast의 출처는 판정 함수 하나가 정하고 표·편집 버튼·popover·저장 본문이 그 결과를 쓴다; `창` 칸 값은 provider 양수 창 → 편집 값 → 저장 창 순이다; Fast는 이번 조회가 성공한 provider 항목의 tier, 아니면 저장 tier다.
- TESTS.md ConsoleSettings 계약 문장에 "같은 입력에서 사용 모델 표·popover·저장 본문의 창·강도·Fast가 같다"를 더한다.

## 6. 하지 않는 것

6-1. 카드의 수용 테스트 1~5를 새로 쓰지 않는다. 이미 `console_account_roles_test.mjs`에 있다(1절 재사용 목록).
6-2. 입력 해석(`windowEdit`·`effortEdit`)·저장 성공 뒤 편집 정리·`paintRoleCapabilities`·409 처리의 구조는 바꾸지 않는다. 이미 한 곳씩이다.
6-3. 역할 표 행의 창·강도·Fast(저장 능력만 읽음)와 비교 dialog는 이 판정을 쓰지 않으며 바꾸지 않는다.
6-4. 서버의 조회 실패 처리(`console_settings.go:264-273`)와 popover placeholder 해석값은 바꾸지 않는다.
6-5. console 파일 분할이나 다른 설정 영역의 저장 규칙 정리는 하지 않는다.
6-6. 화면 모양·문구를 바꾸지 않는다. 그래서 UI 표준·UI/UX 원칙의 새 판단은 없고, 착륙 뒤 화면 검수로 변화 없음만 본다.

## 7. Task

1. **`ability-rule` — 창·강도·Fast 판정을 한 함수로 모은다** (약 200줄) — 2·3·4·5절, DESIGN §3·§18.9. 부족한 것: 1-1, 1-2, 1-3, 1-4. 완료 조건 테스트: `TestConsoleSettings`가 도는 새 시나리오 `cmd/theora/console_account_ability_test.mjs`가 4절 표의 여섯 경우마다 사용 모델 표 글자·Fast 아이콘·편집 버튼, popover 창 값·강도 체크, `settingsPayload('models').capabilities[key]`가 적힌 기대값과 같음을 단언한다("항목 조회 실패" 줄은 지금 코드에서 실패한다). 기존 `console_account_roles_test.mjs`·`console_account_models_test.mjs`가 단언 변경 없이 통과한다. `go test ./cmd/theora -run ^TestConsoleSettings$ -count=1` exit 0. 변경 허용 경로: cmd/theora/console/views.js.d/30-models.js, cmd/theora/console/console.js.d/36-models.js, cmd/theora/console/console.js.d/56-settings-save.js, cmd/theora/console_account_ability_test.mjs, docs/core/design/18-console.md, docs/core/TESTS.md. touches: cmd/theora/console/views.js.d/30-models.js, cmd/theora/console/console.js.d/36-models.js, cmd/theora/console/console.js.d/56-settings-save.js, docs/core/design/18-console.md, docs/core/TESTS.md. deps: 없음.

brief — 왜: 같은 우선순위 규칙이 네 곳에 따로 적혀 있어 한 곳만 고치면 다른 곳이 어긋나고, 그 어긋남을 잡는 테스트가 없어 리뷰에서야 드러났다. 무엇을: `views`의 `modelAbility` 하나가 창·강도·Fast·편집 가능 여부를 정하고, 표·`modelParts`·`modelValues`·`settingsPayload`가 그 결과만 쓰며, 새 시나리오가 세 출력의 일치를 고정한다. 어떻게: 기존 `modelAbilities`를 export 순수 함수로 바꾸고 저장 본문의 Fast 규칙을 따르게 한 뒤, 콘솔 쪽 세 함수가 `V.modelAbility`를 부르게 하고, 설정 브라우저 시나리오 묶음과 `console_account_setup.mjs` 준비를 그대로 쓴다.
