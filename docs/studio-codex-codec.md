# Codex invocation codec

Studio protocol owner의 순수 encoding/decoding 경계다. [지원 프로필](studio-codex-profile.md), [공통 계약 source](../internal/studio/invocation.go)를 소비하며 HTTP, credential, persistence, Tool 실행 또는 production admission 권한은 제공하지 않는다.

## 호출 경계

Provider identity는 [공통 정본](studio-invocation-protocol.md#canonical-identity)을 따른다. Encoder와 decoder는 `openai`/`codex-oauth-profile-v1`만 허용하고 native mapping provider는 검증한 request scope를 그대로 보존한다.

- `EncodeCodexInvocation`은 common canonical digest와 exact body SHA-256을 분리한다. Tool definition/call/result는 native function wire로 바뀐다. 결과의 status/source/effect receipt를 output JSON string에 보존한다. unknown Tool effect는 재전송하지 않는다.
- Native mapping은 provider/source invocation/Studio call에 묶인다. Request의 `codexHistoryMappings`는 소비하는 history 전체에서 동일 provider+source invocation 내 StudioCall·NativeCall·NativeItem의 일대일 대응을 wire 생성 전에 검증한다. 누락 identity, 중복 Studio mapping, native call/item 충돌은 거부하되 서로 다른 source invocation의 native ID 재사용은 허용한다. History 밖의 mapping은 소비하지 않는다. Result-side `ValidateNativeCallMappings`는 현재 result invocation 하나를 검증하는 별도 경계다.
- Private material은 exact scope/reference를 확인한 별도 adapter buffer이며 공개 content가 아니다. 호출자가 보호 저장과 reference resolution을 소유한다.
- `CodexSSEParser.Feed`는 임의 byte fragment를 받고 `Finish`는 완성된 common events/result/mapping/private material을 반환한다. parser 자체는 I/O를 하지 않는다. 오류 이후 parser는 재사용할 수 없다.
- 총 4 MiB, frame 256 KiB, event 8192개 상한이다. EOF에서 미완성 frame을 dispatch하지 않는다. transport deadline/idle/cancel/close는 후속 transport 책임이다.

## 검증과 지원 한계

`response.created`의 nonempty response identity부터 순차 item의 add/delta/done 및 terminal output mirror를 검사한다. function arguments는 조립 bytes와 done JSON이 일치해야 한다. native item/call 중복과 누락은 거부한다. `response.completed`만 성공 terminal 후보이며 failed/incomplete는 실패/unknown으로 보존한다. `[DONE]`, EOF, text delta는 completion 증거가 아니다. 누락 usage는 dimension별 unknown이다.

현재 순차 output item과 message당 단일 output_text part를 지원한다. interleaved item, 여러 text part, refusal 및 미지원 event는 unavailable이다. 알려진 content/text/arguments mirror event는 identity와 payload를 검사한다. metadata 예외는 profile reference의 `response.in_progress`뿐이며 response identity/status를 확인한다. 임의 unknown event allowlist는 없다. 지원되지 않은 Required capability와 hard output/monetary cap을 삭제하지 않고 거부한다. effort/tier는 아직 common request field가 없어 이 codec이 기본값을 추정하지 않는다. OutputContract는 Crew의 local 최종 제출 계약으로 유지하며 vendor structured-output schema로 오인하지 않는다.

## Evidence

[회귀 테스트](../internal/studio/codex_codec_test.go)는 [고정 reference](studio-codex-profile.md#evidence와-지원-판정)의 Responses event shape를 사용한다. reference `stream_test.go`의 identity-incomplete fixture를 성공으로 승격하지 않는다. 성공 transcript의 response/item identity와 status는 명시적인 synthetic 보완이다. fragment/multiline/CRLF, multiple item, arguments, malformed/truncated/duplicate JSON, failure/missing meter, native Tool result와 private scope를 검증한다.

[Catalog 연결 회귀](../internal/studio/catalog_invocation_test.go)는 실제 SQLite에 저장한 synthetic `fixture-alias` catalog의 Text capability, `medium` effort, 빈 tier admission 뒤 common scope/canonical digest → uncapped budget → encode/decode와 mapping provider를 검사한다. Effort/tier는 catalog admission 조건일 뿐 wire 전송 검증이 아니며 native Tool transcript도 synthetic fixture다. 실제 모델 지원, remote bound, credential/HTTP, production activation 또는 live 성공을 증명하지 않는다. 기존 synthetic meter receipt의 namespace/bytes는 재작성하지 않는다.

두 번째 wire는 기존 pinned Sir `IG40` [Anthropic fixture](../internal/studio/testdata/invocation-anthropic.json)를 test-only translator와 common assembler로 소비한다. text/Tool/terminal 의미를 비교하되 signed thinking을 public text로 넣지 않으며 cache-write/reasoning unknown을 유지한다. 두 번째 provider registration이나 live 성공은 없다.

[Scoped mapping 회귀](../internal/studio/codex_mapping_test.go)는 유효한 common history의 두 호출에 대한 native call 충돌과 native item 충돌을 별도 거부 사례로 고정하고, source invocation이 다르면 두 ID의 재사용과 ToolCall/ToolResult 역변환을 확인한다. T34 historical probe를 덮어쓰거나 실행한 것으로 주장하지 않는다. 동일 충돌 의미를 새 fixture로 재현하며 historical `codex` 대신 T41 canonical provider `openai`를 request와 mapping에 사용한다. 충돌 조건과 기대 거부 결과는 유지한다.

검증 명령: `go test ./internal/studio -run "TestCodexCodec|TestInvocation|TestCatalogInvocation" -count=1`. 새 tree로 `go build -o <relay-tmp>/structurecheck.exe ./cmd/structurecheck` 후 해당 binary의 `-root .`를 실행한다. 실제 HTTP/live OAuth 검증과 production composition은 이 경계 밖이다.
