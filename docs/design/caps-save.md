# 미확인 능력이 섞여도 보일 모델 저장이 실패하지 않는다 (caps-save)

## 0. 결과

사용자 요청(2026-10-19): model-caps 착륙 뒤에도 설정 `Role·모델` 탭의 모든 역할 행이 `high · 지원 미확인`이고 강도 슬라이더가 움직이지 않는다.

- 설정 `Role·모델` 탭에서 Claude·xAI 모델이 포함된 보일 모델 목록을 저장하면 성공하고, provider가 알려준 강도 목록이 `models.capabilities`에 기록된다.
- 확인 안 된 능력(nil)은 설정 파일에 키를 쓰지 않고, 확인된 빈 목록은 `[]`로 쓴다. 다시 읽으면 nil·빈 목록이 그대로 구별된다.
- 확인: `SaveShownModels`에 강도는 있고 `service_tiers`가 nil인 능력을 넣어도 저장되고, 다시 읽은 값이 넣은 값과 같다.

### 관측 (2026-10-19, 이 세션)

- 실행 중 콘솔(바이너리 2f325468, model-caps 포함)의 `/api/settings/models`는 Claude 4개 모델 low~max, grok-4.7 low~xhigh, Codex 3개 모델 low~max + `priority`를 준다. 파싱은 맞다.
- `.theora/config/theora.json`의 `models`에 `capabilities`가 없다(마지막 쓰기 16:56, model-caps 착륙 18:22).
- 화면과 같은 `settingsPayload` 본문(Claude·xAI의 `service_tiers: null`)을 `/settings/models`에 보내면 `{"error":"config values must not be null"}`로 거부된다. Claude·xAI 목록에는 Fast tier 필드가 없어 `service_tiers`가 nil(미확인)이고, `config.ModelCapability`가 nil slice를 `null`로 marshal하며, 설정 쓰기(`core/config/config.go` null 검사)가 null을 모두 거부한다. 그래서 Claude·xAI 모델이 하나라도 보이면 저장이 항상 실패하고 능력이 기록되지 않는다.
- 운영 우회: 같은 본문에서 null을 `[]`로 바꿔 보내 저장했다. 지금 설정에는 Claude·xAI `service_tiers: []`(지원 없음)가 기록되어 있다. Fast 표시는 미확인·지원 없음 모두 숨김이라 화면 차이는 없다.

## 1. 부족한 것

1. `config.ModelCapability`의 `ReasoningEfforts`·`ServiceTiers`가 nil이면 `null`로 쓰여 설정 null 금지 검사에 걸린다. DESIGN §11은 "capability 생략·null은 미확인"이라 쓰지만, 설정 파일을 읽는 `Parse`는 명시적 null을 거부한다. API 입력의 null과 설정 파일의 null이 구분되어 있지 않다.

## 2. Task

### caps-save — 미확인 능력을 키 없이 저장한다

읽을 것: 본 설계 §0~1, DESIGN §11의 `models.capabilities` 문단(`docs/core/design/11-config.md`).

- `core/config/models.go`의 `ModelCapability.ReasoningEfforts`·`ServiceTiers` JSON tag에 `omitzero`를 더한다. nil slice는 키가 빠지고, 비어 있지만 nil이 아닌 slice는 `[]`로 남는다. 읽을 때 키가 없으면 nil이므로 미확인이 유지된다. 콘솔 JS·API·검증 규칙은 바꾸지 않는다.
- `core/config/models_test.go`의 `TestShownModelCapabilities` 입력에 `context_tokens`만 있고 두 slice가 nil인 능력 하나를 더한다. 기존 `reflect.DeepEqual` 왕복 검사가 저장 성공과 nil·빈 목록 구별을 함께 확인한다. 새 테스트 함수는 더하지 않는다.
- DESIGN §11 `models.capabilities` 문단의 "capability 생략·null은 미확인"을 다음으로 고친다: 저장 API 입력의 생략·null은 미확인으로 받아 설정 파일에는 키를 빼고 저장한다. 설정 파일에서 키 생략은 미확인이고 명시적 null은 다른 설정 값처럼 오류다. 빈 배열은 확인된 지원 없음이다.
- 생산 변경 약 2줄. 전체 검사는 gate가 한다.

변경 허용 경로:
- `core/config/models.go`
- `core/config/models_test.go`
- `docs/core/design/11-config.md`

touches: `core/config/models.go`, `docs/core/design/11-config.md`. deps: 없음.

완료 조건:
- `SaveShownModels`가 `{context_tokens:N}`만 있는 능력(두 slice nil)을 포함한 입력을 저장하고, 파일에 `null`이 없으며, `Load` 결과가 입력과 `reflect.DeepEqual`로 같다(nil은 nil, 빈 목록은 빈 목록).

brief — 왜: Claude·xAI는 Fast tier 필드가 없어 `service_tiers`가 nil이고, 설정 저장이 그 `null`을 거부해 보일 모델 저장이 실패하므로 강도 능력이 기록되지 않는다. 무엇을: 미확인 능력을 키 없이 저장한다. 어떻게: `ModelCapability` 두 slice tag에 `omitzero`를 더하고 기존 왕복 테스트에 nil 능력을 넣는다.

## 3. 착륙 뒤 운영자 확인

- 재빌드 뒤 설정 `Role·모델` 탭에서 보일 모델 하나를 껐다 켜서 저장이 성공하는지, 설정 파일의 Claude·xAI 능력에 `service_tiers` 키가 없는지(미확인) 본다.
