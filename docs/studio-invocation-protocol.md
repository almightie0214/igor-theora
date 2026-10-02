# Studio 공통 Invocation 계약

Studio invocation owner의 현재 typed boundary 정본이다. [OAuth 설계](design/M5-STUDIO-OAUTH-REMEDIATION.md#4-theora-공통-요청응답-계약)의 canonical 요청·evidence bytes를 정의한다. [Chat protocol](studio-provider-protocol.md), text `LoopProtocol`, broker `ToolCall`/`ToolResult` 및 실제 HTTP codec·Tool 실행 권한은 각각의 경계에서 집행한다. 고정 형식 tag 제거는 새 요청·evidence digest에도 반영하며 과거 개발 자료의 재직렬화·자동 변환은 하지 않는다.

## 소비 경계

[타입](../internal/studio/invocation.go)의 `InvocationRequest`는 Studio ID, principal/model/provider/protocol scope, 고정 route/capability revision, protected instructions, ordered typed history, Tool schema, Crew output contract와 명시 budget 요구를 담는다. 실제 capability 및 budget admission은 후속 owner가 집행한다. Schema object를 담는 것은 JSON Schema 전체 validator를 구현했다는 뜻이 아니다. Crew authority 및 arguments/schema 일치는 Tool 실행 직전에 별도로 검증해야 한다.

`InvocationToolCall`은 완성된 structured native intent이며 기존 authorized filesystem `ToolCall`과 다르다. `InvocationToolResult`는 같은 call/invocation, status, bounded output, exact source 및 effect receipt reference를 담는다. Adapter가 이를 native 결과로 변환한다. 일반 text에서 JSON Tool 지시를 추출하지 않는다. `InvocationResult`는 한 모델 호출의 결과이지 역할 최종 제출이나 Flow acceptance가 아니다. Crew의 `implementation_result`, `findings_and_verdict`, `revised_artifact` 검증은 별도 경계다.

구현·수정 성공 제출의 `submitted_paths` scope, ignored inventory acknowledgment와 durable
교정은 [실행·복구 계약 §6](execution-recovery-contract.md#6-검증리뷰통합-기준)을 따른다.

`source.read`의 `origin_run`은 same-Run이면 생략할 수 있다. prior Run을 지정하면 현재 Run의 검증된 work continuation, origin/current Context View의 동일 projection binding, execution scope, Crew `source.read` authority와 Reviewer isolation이 모두 일치해야 한다. `PreviousRun` 문자열만으로 접근 권한을 만들지 않으며 unbound origin은 exact-open과 inline disclosure를 모두 거부한다.

새 turn은 Session의 `P + B + append-only H`를 사용한다. P는 실제 역할·지시·Tool 설정,
B는 활성 paging 세대의 기준 업무 문맥이다. D는 이번에 추가하는 정보이며 한 번 포함한 뒤
같은 위치의 H에 남는다. 일반 후속·재개는 전달한 표현과 순서를 그대로 사용하며, 제거·압축과
B 재구성은 paging에 모은다. Studio Session ID와 각 Invocation ID는 별개다.

`ContextObservation`의 pre-projection item/decoded-byte, projected item/decoded-byte,
final serialized envelope byte와 local estimated input token은 서로 다른 관측이다. before/after
수치는 H 표현의 조립 경계이며 같은 값이나 절감률로 해석하지 않는다. 관측용 prefix/cache
digest는 없다. Codex adapter는 Session의 stable cache affinity를 `session-id`와
`prompt_cache_key`로 전달한다. 원격 hit/TTL은 보장하지 않는다. Provider가 보고한 usage는
공통 `DispatchEvidence.Invocation.Result.Usage`에 출처와 함께 저장하며, 미보고 dimension은
nil(unknown)이다. `OAuth`에는 인증·wire·private 자료와 전송 오류처럼 adapter 고유 자료만 둔다.

이 구분은 런타임 타입의 책임 분리다. 불변 dispatch JSON은 기존 `OAuth` payload key 하나를
그대로 사용하며 저장 경계에서 공통 invocation과 선택적인 adapter 자료를 매핑한다. 상세 이력과
원 호출 confirmation은 같은 저장 계약을 읽는다. 기존 row의 변환·재기록이나 두 형식 fallback은 없다.

`context.update`는 `expected_state_revision`과 ID-keyed delta만 받는다. decision은
add/replace/revoke, question은 add/resolve/reopen이며 observed state, target-specific
verification, unverified, remaining work, pending input, pin과 required source를 별도 범주로
갱신한다. omitted 항목은 유지되고 stale/malformed delta는 state와 View head를 바꾸지 않는다.
Studio는 이 current state와 #371 sealed claim/evidence/unverified를 non-authoritative bounded
Work Trail로 만들며, same-submission limitation과 partial/omitted 범위를 분리하지 않는다.
Trail과 #409 retrieval은 처음 전달한 표현·출처로 H에 남고 새 정보만 끝에 append한다.
원래 포함 receipt는 이후 invocation에서 다시 발급하지 않는다. 전송되지 않은 준비 입력은
새 호출을 준비할 때 첫 inclusion identity를 확정한다. 공개 원문은 공통 `source.read`로 연다.

새 send의 final envelope가 비교 가능한 catalog high-water에 도달하면 Studio는 oldest completed
dispatch-level causal prefix를 low-water 방향으로 page-out한다. low-water는 high-water 아래에
기존 one-eighth-capped-at-16k headroom을 적용한다. current state, pending/pin, newest completed
group, unresolved call/result와 `effect_unknown`은 보호한다. materially smaller, high-water 미만,
hard-admissible candidate만 publish하며 low-water 미달은 관측으로 남긴다. no progress 또는
비교 불가능한 policy/private accounting은 provider send 없이 `context_capacity_exceeded`로
park하고 같은 attempt를 새 generation으로 반복하지 않는다.

Archive manifest는 immutable portable public content range를 가리키며 raw wire/private/grant를
복사하지 않는다. archive, successor View, generation과 head는 state/head/history/pending/effect/
loop fence CAS 뒤 한 transaction에서 publish한다. ordinary state/trail/retrieval successor는
generation을 상속한다.

최초, follow-up, restart/resume와 새 invocation은 같은 compose/measure/Paging 경로를 사용한다.
Paging을 위한 no-send operation은 Studio evidence로 확정하고 fresh selection/operation identity로 다시
준비한다. 이미 committed dispatch는 stored exact request만 replay하고 현재 state·retrieval로
재구성하지 않는다. accepted-state revision, Paging generation 또는 head와 다른 late response는
원 evidence로 보존하지만 Tool/final consumption과 submission sealing에서 거부한다. private
continuation과 native mapping은 최종 retained public content에서만 다시 만들며 retired history를
재도입하는 binding은 사용하지 않는다.

`AssembleInvocation`은 `start` → ordered `delta`/`content`/`usage` → 단일 `terminal`을 검증한다. Event ID는 비어 있지 않고 invocation 내 유일하며 sequence는 0부터 연속이다. 하나의 partial item을 순차 조립한다. Interleaved partial items는 unavailable이며 codec이 완성된 ordered items를 제공해야 한다. Delta만으로 Tool을 실행할 수 없고, text content는 누적 delta bytes와 정확히 같아야 한다. Tool arguments는 기존 canonical JSON object 규칙으로 비교하므로 저장 과정의 Unicode/HTML escape, 공백, object key 순서 차이는 같은 값으로 인정한다. 문자열 값·array 순서·숫자 lexeme의 차이는 거부하며 JSON 중복 key·잘린 입력·trailing value도 그대로 거부한다. 기존 저장 자료를 다시 쓰거나 별도 구버전 변환 경로를 만들지 않는다. Partial/malformed arguments, duplicate JSON keys, 중복 item/call, foreign invocation, 알려지지 않은 event/content/effect는 거부한다. Tool-ready 관찰은 실행 허가가 아니다.

Terminal의 `reason`, `delivery`, `effect`, `evidence`는 독립 필드다. `completed`/`tool_calls`는 received/ended evidence를 요구하지만 Tool 실행·정산이나 Flow 예약 해제를 의미하지 않는다. `unknown` effect는 그대로 보존한다. EOF·`[DONE]`은 공통 terminal이 아니다. Usage는 각 input/output/cache-read/cache-write/reasoning dimension에 nullable value, unit, inclusion, source를 갖는다. Nil은 unknown이며 zero나 다른 dimension으로 보충하지 않는다. Snapshot event history는 canonical evidence에 모두 남고 result는 마지막 snapshot이다. Inclusion의 provider별 사실 및 monetary accounting은 후속 meter owner가 고정한다.

Private continuation은 public content kind가 아니다. `InvocationPrivateRef`는 opaque reference만 담고 provider/principal/model/protocol exact scope가 request와 같아야 한다. Payload 저장·권한·resume 검증은 context owner 책임이다. Native mapping은 `NativeCallMapping`으로 분리한다. `ValidateNativeCallMappings`는 provider+invocation binding, 완성 call과의 일대일 대응 및 native item/call의 missing/duplicate를 거부한다. Native ID를 Studio call ID나 전역 멱등 키로 삼지 않는다.

## 공개 관찰과 canonical 완료의 분리

Codex transport는 하나의 reader에서 frame을 완성한 뒤 `codexDecodeState.applyFrame`으로
검증·적용하고, 그 결과만 Studio의 공개 projection에 넘긴다. 공개 DTO는 observation
kind별 allowlist이며 `constituent`, invocation/sequence, stable target identity와 해당
kind의 `text`, `name`, `status`만 담는다. 열거하지 않은 canonical 필드, raw wire,
credential, request/history instruction, private continuation, reasoning, token-assessment
본문, Tool arguments/output/error와 provider·DB 진단은 live와 snapshot/replay 모두에서
기본 거부한다.

공개 batch는 canonical invocation과 별도 evidence다. Studio가 observation과 evidence를
같은 transaction에 저장하고 commit한 뒤에만 subscriber에 enqueue한다. 이미 commit된
prefix는 이후 malformed frame, mirror mismatch, 비정상 EOF, cancel 또는 저장 실패가
발생해도 조회할 수 있지만 `InvocationResult`, Tool 허가·실행, Flow acceptance, retry/resume
판단이나 effect 정산으로 승격되지 않는다. EOF finalize가 terminal과 전체 event assembly,
native mapping을 모두 검증해야 canonical response가 성립한다. 공개 journal은 다음 model
context, Crew Tool Authority와 execution briefing invalidation의 입력이 아니다.

## Canonical identity

OAuth catalog/account의 provider 정본은 `openai`, auth는 `oauth`, protocol은 `codex-oauth`이다. CatalogRoute의 provider/principal/model/profile을 common scope에 그대로 전달하며 `codex` alias로 변환하지 않는다. Generic assembler의 `fixture-v1`/`codex` 및 Anthropic conformance identity는 test-only이며 활성 가능한 route를 뜻하지 않는다.

[Canonical 구현](../internal/studio/invocation_canonical.go)의 `CanonicalInvocationRequest`와 `CanonicalInvocationEvidence`는 검증 후 JSON bytes와 SHA-256을 반환한다. Evidence에는 전체 ordered events와 조립 result가 포함된다. Request/Event/Result와 evidence wrapper에는 고정 version tag를 두지 않는다. Request digest와 실제 HTTP body digest는 별개다. Credential과 raw private payload는 어느 쪽 common envelope에도 넣지 않는다.

현재 serialization은 Go JSON string escaping, lexical object-key ordering, 공백 없는 encoding, 선언된 null/empty array 구분, ordered arrays, 원 number lexeme 보존이다. 따라서 `1`과 `1.0`은 별도 identity다. Duplicate key, trailing value, object가 아닌 schema/arguments, 64단계를 넘는 JSON nesting은 거부한다. 이는 RFC 8785/JCS라는 주장이 아니다. Decoder/저장 writer는 원 bytes를 보존하며 과거 Chat/Tool receipt를 이 규칙으로 재직렬화하지 않는다.

## 고정 source conformance

두 fixture는 Sir commit `36eebe5586220d4a556bfa7e21c4e7209c1b32a9`의 [src/selftest.ts](https://github.com/almightie0214/igor-sir/blob/36eebe5586220d4a556bfa7e21c4e7209c1b32a9/src/selftest.ts) IG40에서 가져온 synthetic wire event 배열이다. 이번 작업은 로컬 Git object를 확인했으며 외부 최신성 확인이나 live 호출을 하지 않았다. SSE framing이 아니라 원 event JSON을 보존한다.

| Fixture | 고정 source | 기대 common 의미와 차이 |
| --- | --- | --- |
| [Responses](../internal/studio/testdata/invocation-responses.json) | IG40 §4 `responsesEvents` | `output_text`로 `the answer`, function_call `c1/read_file`, arguments string `{"path":"x"}`, response.completed usage 3/7. Public reasoning summary는 text와 별도이며 이 최소 content 지원 밖이다. Source에 native item ID가 없어 완전한 dispatch evidence로 admission할 수 없다. |
| [Anthropic](../internal/studio/testdata/invocation-anthropic.json) | IG40 첫 `anthropicSseResponse` | block index별 text와 tool_use `tu1/read_file`, partial_json, stop_reason=tool_use + message_stop. Input은 message_start의 3, output은 message_delta의 7. Thinking/signature/redacted payload는 public text로 옮기지 않는다. |

[Conformance test](../internal/studio/invocation_conformance_test.go)는 서로 다른 shape의 text/Tool/terminal/usage 관찰을 같은 typed 의미에 연결한다. Anthropic의 `stop_reason=tool_use`는 종료 예고이며 실제 `message_stop`을 관측해야 common terminal을 구성한다. Tool call 이름도 wire의 `name`에서 가져오며, [Codex 비교](../internal/studio/codex_codec_test.go)의 test-only alias `read_file` → `workspace.read`로 비교한다. 기대 이름으로 관측값을 덮어쓰지 않는다. [음성 회귀](../internal/studio/m10_t03_conformance_test.go)는 `message_stop` 제거와 Tool 이름 변경을 같은 비교 경로에서 거부한다. Missing native identity는 임의로 채우지 않고 mapping 검증 실패로 고정한다. Cache/reasoning usage와 inclusion은 이 fixture에서 unknown이다. 이것은 완전한 provider decoder나 second production provider 지원이 아니다. T34 codec은 framing, native identity, terminal ordering, private-material capability를 별도로 검증해야 하며 이 불완전 source fixture를 성공 evidence로 승격하면 안 된다.

## 검증

### Tool 결과의 바이트와 텍스트

Tool receipt는 원 출력 바이트와 그 size/digest를 보존한다. Common `InvocationToolResult`의
`output`은 UTF-8 텍스트이며, 원 바이트가 유효한 UTF-8이면 `output_encoding`을 생략한다.
바이트 범위가 문자의 중간에서 끝나거나 일반 binary인 경우에는 원 바이트를 canonical base64로
담고 `output_encoding: "base64"`를 명시한다. 출력 길이 한도는 인코딩 전 원 바이트에 적용한다.
허용되지 않은 encoding, 잘못된 base64와 한도를 넘는 출력은 거절한다.

이는 원 파일·read 범위·Tool receipt의 보정이 아니다. 문자를 버리거나 대체하지 않으며,
native 결과 소비와 저장된 결과 재개/private-history 검증은 같은 원 바이트에서 같은 표현을
재구성한다. 토큰 감독의 Tool evidence도 인코딩을 명시하여 무효 UTF-8이 조용히 대체문자로
바뀌지 않게 한다. 모델은 필요하면 적절한 범위로 텍스트를 다시 읽을 수 있다.

`go test ./internal/studio -run TestInvocation -count=1`은 canonical JSON,
unsafe order/identity/effect, partial arguments, scoped private continuation 및 source
conformance를 검증한다. Incremental 공개 경계는 named
`TestCodexPublicProjection*`, `TestCodexHTTPPublishesBeforeEOF`,
`TestOAuthDispatchPersistsPublicPrefixBeforeCanonicalResponse`,
`TestCodexTenThousandDeltaRetentionBounds`,
`TestRunLogProviderFrameCommitToSubscriberLatency`로 검증한다. 전체 suite 대신
변경 seam의 named test와 exact-tree fresh `structurecheck` 결과만 사용한다.
