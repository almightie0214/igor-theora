# Studio provider protocol

Studio의 catalog와 순수 JSON adapter 경계 정본이다. HTTP dispatch, credential 조회,
Flow reservation, context token 추정 및 Tool 실행은 여기서 수행하지 않는다.
상위 권한은 [Studio runtime](agents-and-runtime.md#provider-adapter와-model-catalog)을 따른다.

## 공통 Invocation 계약

새 provider-independent typed 경계는 [공통 Invocation 계약](studio-invocation-protocol.md)의
`studio-invocation-v1`이다. 기존 Chat/text loop와 receipt를 대체하거나 production에 연결하지 않는다.

## Codex OAuth 프로필

새 OAuth 경로의 관찰값·unknown·미지원 상태는 [Codex 지원 프로필](studio-codex-profile.md)이
정본이다. `codex-oauth-profile-v1`은 검사 전용이며 production route를 활성화하지 않는다.
기존 `ResolveModel`의 API-key catalog를 Codex OAuth 지원 목록으로 사용하지 않는다.

## 지원 revision과 공식 근거

Adapter revision은 `openai-chat-text-v1`이다. `ResolveModel`은 `openai`의
`gpt-4.1-2025-04-14` snapshot만 허용한다. 이동 alias `gpt-4.1`도 거부한다.
공식 model의 context window는 1,047,576 tokens, max output은 32,768 tokens다.
Provider 자체는 Tool calling, structured output, image input 등을 제공하지만 이 adapter가
구현하고 admission에서 허용하는 capability는 `text`뿐이다. 나머지 requirement는
명시적으로 거부하며 native CLI 우회나 임의 model fallback은 없다.

이번 구현에서 직접 확인한 공식 자료:

- [GPT-4.1 model](https://platform.openai.com/docs/models/gpt-4.1): snapshot 이름과 위 token 한도를 확인했다.
  수신 HTML SHA-256: `3ff270ff672ccd074d5bb695968e5247c79e11d54e5f0ab7f97e43e7b8b5ab02`.
- [OpenAI OpenAPI](https://github.com/openai/openai-openapi/blob/master/openapi.yaml):
  `info.version: 2.3.0`, 수신 YAML SHA-256:
  `2c6921661f0491ac041d3a5b131b571114decf0d51f3f90f651ff6b1db54c669`.
  `CreateChatCompletionRequest`, `CreateChatCompletionResponse`,
  `ChatCompletionResponseMessage`의 message/usage/finish_reason 계약을 사용한다.
  Mutable URL이므로 위 content digest를 검토 revision으로 고정한다.
- HTML API reference는 403으로 열리지 않아 공식 OpenAPI 원문으로 대체 확인했다.

[로컬 response fixture](../internal/studio/testdata/openai-chat.json)는 공식 wire shape를
기반으로 작성한 synthetic example이지 실제 유료 호출 evidence가 아니다.
공식 전체 원문은 이번 attempt의 relay tmp `openapi.yaml`, `openai-model.html`에 보존했다.

## Input/output와 continuation

[구현](../internal/studio/protocol.go)의 `EncodeChat(ChatInput)`은 POST
`https://api.openai.com/v1/chat/completions`용 JSON만 반환한다. Transport가 나중에
`Content-Type: application/json` 및 선택 계정의 Bearer credential을 적용한다.
Credential은 input/output에 넣지 않는다. `stream:false`, `store:false`, `n:1`이며
`max_completion_tokens`는 양수이고 catalog output limit 이하여야 한다.
Message role은 system/user/assistant, content는 비어 있지 않은 text만 지원한다.

Continuation은 caller가 portable history 전체를 다시 구성하는 방식이다.
Response ID는 evidence identity이지 Room/Lane identity나 native continuation handle이 아니다.
Provider session, persisted reasoning, background response, SSE, Tool messages 및
structured output은 아직 지원하지 않는다. `length`는 `output_limit`이며 완료나 자동
재시도 지시가 아니다. Caller가 새 유효 context를 구성하고 새 admission/reservation을
받아야 한다. 전체 직렬화 envelope의 context admission은 후속 context 단계 책임이다.

`DecodeChat(status, body, expectedModel)`은 완전한 non-streaming body 하나만 받는다.
정확한 model/response identity, 한 assistant choice, 알려진 terminal reason과 usage를
확인한다. `stop`은 `completed`, `length`는 `output_limit`, `content_filter` 또는
refusal은 `refused`다. Tool/function call, 알 수 없는 terminal, 누락 usage,
잘못된 usage 합계, 잘린 JSON은 error와 `protocol_unknown`으로 실패 폐쇄한다.
추가 provider metadata는 무시하되 알려진 비지원 effect payload는 거부한다.

HTTP 401/403은 `authentication_failed`, 429는 `rate_limited`, 그 외 4xx는
`invalid_request`(408은 `effect_unknown`), 5xx는 `provider_failure`다.
그 외 status도 `effect_unknown`이다. Error body는 output/error 문자열에 복사하지 않는다.
이는 진단 분류이며 retry 허가나 remote effect 종료 증명이 아니다. Timeout/응답 유실은
transport에서 `effect_unknown`으로 처리하고 blind replay하지 않는다. 어떤 반환값도
단독으로 Flow 예약 해제를 허가하지 않는다.

## 검증 및 다음 소비 경계

M5-T04 base는 `e8ba0377f14a828d8de2c61ba8d01e0f7fc3c42d`다.
새 public symbols는 `ResolveModel`, `ModelSpec`, `Capability`, `ChatInput`,
`EncodeChat`, `DecodeChat`, `ChatOutput`, `ChatOutcome`, `ChatUsage`, `ChatEndpoint`다.
예: `ResolveModel("openai", "gpt-4.1-2025-04-14", []Capability{Text})` 후
`EncodeChat`을 호출한다. 기존 immutable manifest나 Flow store는 수정하지 않는다.

Focused regression은 `go test ./internal/studio`, 전체 검증은 `go test ./...`와
`go vet ./...`다. Windows native deterministic fixture 검증이며 실제 HTTP inference와
Unix 실행은 미수행이다. 구조 report는 relay tmp `structure.json`/`structure.stderr`다.
후속 account registry는 credential reference를, dispatch 단계는 예약 binding 검사,
bounded body 수집 및 canonical stream을 추가해야 한다. 현재 실행 경로에 연결하지 않았다.
