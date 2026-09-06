# M5-T19 usage와 가격 evidence

확인일: 2026-09-06. Provider endpoint는 직접 Chat Completions이며 local fake HTTP로 검증한다.
실계정 호출이나 특정 계정의 모델 사용 가능성을 검증한 기록은 아니다.

| Model snapshot | Input / cached / output USD per 1M tokens | Context / completion 상한 | 공식 출처 |
| --- | --- | --- | --- |
| gpt-4.1-2025-04-14 | 2 / 0.50 / 8 | 1,047,576 / 32,768 | [GPT-4.1](https://developers.openai.com/api/docs/models/gpt-4.1) |
| gpt-5-mini-2025-08-07 | 0.25 / 0.025 / 2 | 400,000 / 128,000 | [GPT-5 Mini](https://developers.openai.com/api/docs/models/gpt-5-mini) |

첫 모델은 non-reasoning, 두 번째 모델은 reasoning token과 Chat Completions를 지원한다.
Pricing revision `openai-standard-text-2026-09-06-v1`은 위 standard-tier text 요금을 고정한다.
Admission의 `PricingSnapshot`에는 provider/model/revision/source/currency/tier 및 nano USD/token
정수를 모두 저장한다. 외부 페이지가 바뀌어도 실행 중 요금을 재해석하지 않는다. 추후 가격
revision을 추가할 때 과거 manifest의 revision을 보존해야 한다. Batch/Flex/Priority, custom
contract, 세금·credits, audio/image와 provider-native Tool의 별도 요금은 이 tariff에 없다.

[Chat Completions reference](https://developers.openai.com/api/reference/resources/chat/subresources/completions/methods/create)는
`prompt_tokens_details.cached_tokens`, `completion_tokens_details.reasoning_tokens`를 선택적인
usage detail로 정의한다. Reasoning은 completion token에 포함되므로 output에 한 번만 과금한다.
`max_completion_tokens`는 visible/reasoning 전체 상한이다. Reasoning route는 내부 system
instruction을 wire developer message로 변환하고 원본 context는 바꾸지 않는다.

Meter revision `openai-chat-usage-2026-09-06-v1`은 유효한 정수·부분집합 범위를 검증하며
누락과 명시적인 0을 구분한다. 요청은 `service_tier=default`로 고정하지만 실제 응답 tier도
검증한다. 다른 tier나 tier 부재를 standard라고 추측하지 않는다. Cached detail이 있어야
정확한 standard text charge를 산출한다. 미계량 dimension의 dispatch reference를 summary에
보존하며 해당 cap을 후속 Run에 추가해도 unknown history는 지워지지 않는다.

기존 공개 loop와 더불어 가격·reasoning pre-admission, 실제 소비, missing detail/tier,
정수 overflow, immutable provenance, replay/reopen/후속 누적을 fixture로 검증한다. 이 지원은
새 model의 native Tool·streaming·provider retry/rotation 기능을 활성화하지 않는다.
