# 설계·비서 답을 기다리는 동안 모델의 생각 요약을 실시간으로 보인다 (stream-summary)

## 0. 결과

사용자 요청(2026-10-19): 설계 대화에서 `실시간 응답 · 미확정` 아래에 `read_file · 완료` 같은 도구 줄만 쌓이고 모델의 실시간 반응이 보이지 않는다. Claude의 summarized thinking과 Codex의 reasoning summary를 진행 설명으로 보이고, 실시간 영역의 도구 줄은 없앤다.

- 설계·비서 턴이 실행되는 동안 실시간 영역에 provider가 준 생각 요약이 `진행 설명`으로 쓰이는 대로 흐른다. Claude는 `thinking` block의 `thinking_delta`, Codex·xAI는 `response.reasoning_summary_text.delta`다.
- 한 run 안에서 앞 요청의 끝난 진행 설명은 다음 요청이 시작돼도 순서대로 남는다. 실패한 HTTP 시도·무효화·재시도의 조각은 지금처럼 지운다. 답(reply) 후보도 지금처럼 다음 요청·run 종료에서 지우고 저장 답이 확정한다.
- 실시간 영역에 도구 줄(`<도구> · 실행 중/완료`)이 없다. 도구 진행은 위의 접힌 작업 기록 줄이 그대로 보여 준다.
- 서명(`signature`)·`redacted_thinking`·Codex `encrypted_content`·도구 인자 원문은 지금처럼 note·SSE에 나가지 않는다.
- 확인: provider 테스트에서 Claude `thinking_delta`와 Codex `reasoning_summary_text.delta`가 `summary` 조각이 되고 signature·redacted_thinking은 조각이 없다. agent 테스트에서 summary가 `commentary` note가 되고 끝난 commentary가 다음 요청 begin 뒤에도 reset되지 않는다. 콘솔 테스트에서 실시간 영역에 도구 줄이 없고 앞 요청의 진행 설명이 남는다.

### 관측 (2026-10-19, 이 세션의 DB·코드 확인)

- 스트리밍 경로는 동작한다. 턴 61(run 7579, claude-opus-5-5)의 마지막 요청에서 reply가 `begin → append → end`로 흘렀다. 같은 run의 앞 6개 요청에는 `design_stream` note가 하나도 없다.
- 최근 Claude 턴 59~61은 commentary begin이 0개다. Codex(gpt-6-astra) 턴 52~58은 run마다 commentary 0~2개다. 모델이 도구 사이에 공개 text를 거의 쓰지 않는다.
- 생각 요약은 이미 받고 있다. run 7579의 model_response에 summarized `thinking` 문장이 있고, run 6070의 reasoning item에 `summary_text`(`**DESIGN 존재 여부를 확인합니다**`)가 있다. 요청은 Claude `thinking:{type:adaptive,display:summarized}`, Responses `reasoning.summary:auto`다(DESIGN §8.2).
- 화면에 보이지 않는 이유:
  - `core/claude/decode.go` `observeBlock`은 text·tool_use만 내보내고 thinking을 버린다. `core/codex/stream_progress.go` `progressEvent`는 `output_text`·`function_call_arguments` delta만 본다.
  - `core/agent/design_stream.go`는 다음 요청의 `designObserver`에서 `close()`로 끝난 항목까지 모두 reset한다(run 7579의 reply도 `end` 뒤 `reset`). 그래서 앞 요청의 진행 설명이 남지 않는다. `cmd/theora/console_design_stream.go` 투영과 `design.js` `foldStream`도 request가 바뀌면 도구 아닌 항목을 비운다.
  - 도구 줄은 `core/store/design_stream.go`가 `tool_call`·`tool_result`를 `kind:"tool"`로 투영하고 `design.js`가 `details`로 그린 것이다. 같은 내용이 접힌 작업 기록(design-progress)에 이미 있다.

## 1. 부족한 것

1. provider observer가 생각 요약 조각을 내보내지 않는다.
2. design_stream이 요약 조각을 진행 설명으로 받지 않는다.
3. 앞 요청의 끝난 진행 설명이 다음 요청에서 reset되고, 투영·화면도 request가 바뀌면 비운다.
4. 실시간 영역에 도구 줄이 투영·표시된다.
5. DESIGN §8.2·§20.8과 TESTS.md 계약 문장이 "reasoning·private thinking은 내보내지 않는다"로 되어 있다.

## 2. Task

### stream-summary — 생각 요약을 진행 설명으로 흘리고 실시간 도구 줄을 없앤다

읽을 것: 본 설계 §0~2, DESIGN §8.2의 Messages SSE·observer 문단(`docs/core/design/08-providers.md`), §7.2의 설계 observer 문장(`docs/core/design/07-agent.md`), §20.8의 `design_stream`·SSE·화면 문단(`docs/core/design/20-design-chat.md`), DESIGN §3(§3.3 필요한 테스트, §3.5 딸린 수정).

provider (`core/codex`·`core/claude`):
- `StreamEvent.Kind`에 `summary`를 더한다. 생각 요약 텍스트 조각이다.
- Claude: `thinking` block의 `thinking_delta`를 `Kind:"summary"`, `Item`=block index, `Part`=0으로 보낸다. `content_block_start`의 thinking 초기값이 있으면 같은 방식으로 보낸다. `signature_delta`와 `redacted_thinking` block은 지금처럼 보내지 않는다.
- Responses(Codex·xAI 공통 client): `response.reasoning_summary_text.delta`를 `Kind:"summary"`, `Item`=`output_index`, `Part`=`summary_index`, `ItemID`=`item_id`로 보낸다. `encrypted_content`와 그 밖의 reasoning 이벤트는 보내지 않는다. 이 이벤트를 주지 않는 모델·provider는 조각이 없을 뿐 오류가 아니다.

agent (`core/agent/design_stream.go`):
- `summary` 조각을 `commentary` 항목으로 받는다. note의 kind·store·SSE·화면의 종류는 늘리지 않는다. 같은 Item에서 Part가 바뀌면 앞 문단과 빈 줄(`\n\n`)로 띄워 이어 붙인다.
- 정리 규칙을 두 가지로 나눈다.
  - 남기는 정리: 다음 요청의 `designObserver`(`design_stream.go`)와 run 종료(`loop.go`의 run 끝 `close`)는 `end`로 끝난 `commentary` 항목을 reset하지 않는다. 끝나지 않은 항목과 reply 후보는 지금처럼 reset한다.
  - 모두 지우는 정리: 응답이 실패·미완료(`loop.go`의 `finish(true)`)이거나, 응답은 끝났지만 reply 인자 검증이 실패한(`designer.go`의 `parseDesignReply` 오류 뒤 `close`) 경우는 그 응답의 항목을 `end` 여부와 관계없이 모두 reset한다. 검증에 실패한 응답의 진행 설명은 남지 않는다. HTTP 시도 실패(`invalidate`)·새 시도 `begin`도 그 시도의 항목을 지금처럼 모두 reset한다.
  - 지금 이름 하나(`close`)가 두 정리에 같이 쓰이므로 호출처마다 어느 정리인지 갈라 쓴다.
- 256 KiB 항목 한도·append 묶음 경계는 그대로다.

투영·화면 (`core/store`·`cmd/theora`):
- `ReadDesignStream`은 `tool_call`·`tool_result`를 stream 사건으로 내지 않는다. cursor는 지금처럼 모든 행을 넘어간다. `DesignStreamEvent`의 `CallID`·`Name` 필드와 투영의 도구 fold를 지운다.
- `designStreamProjection`은 request·attempt가 바뀌어도 앞 항목을 비우지 않는다. 같은 request의 새 attempt에서 지워질 항목은 엔진이 보낸 reset으로 빠진다.
- `design.js` `foldStream`은 도구 분기와 request·attempt 변경 때의 비우기를 지운다. 오래된 seq를 버리는 검사와 reset 처리는 유지한다. 앞 요청의 진행 설명은 표시 순서대로 남는다. terminal·정지·steered·결정 카드에서 저장 답으로 바꾸는 지금 동작은 그대로다.
- 생산 변경 예상: 더하는 것 약 40~60줄(provider 2곳·agent), 지우는 것 약 30~40줄(store·투영·화면). 새 dependency·설정·timer·저장 열은 없다.

테스트 (기존 계약 테스트 안의 표 줄로 고친다. 새 계약이 필요하면 같은 diff에서 `docs/core/TESTS.md`에 더한다):
- `TestClaudeStream`(`core/claude`): `testdata/thinking.sse`·private block 표에서 thinking text·`thinking_delta`가 `summary` 조각이 되고, signature·redacted_thinking·알 수 없는 block은 조각이 없다로 바꾼다.
- `TestStreamObserver`(`core/codex`): `reasoning_summary_text.delta`가 `summary` 조각(Item·Part·ItemID)이 되고 `encrypted_content`가 조각에 없다.
- `TestDesignStream`(`core/agent`): summary 조각이 commentary note가 되고 Part가 바뀌면 빈 줄로 이어진다. 끝난 commentary는 다음 요청 begin과 run 종료 뒤에도 reset되지 않고, 끝난 reply·실패 시도의 항목은 reset된다. summary와 잘못된 reply 인자를 함께 보낸 응답은 summary까지 reset된다.
- `TestDesignProjection`(`core/store`): `tool_call`·`tool_result` 행은 사건이 없고 cursor는 넘어간다.
- `TestConsoleDesign`(`cmd/theora/contracts_test.go`)에 stream 투영 표 줄을 더한다: 실제 store의 events로 `designStreamProjection`을 읽어 도구 행이 투영에 없고, 다른 request의 끝난 진행 설명이 앞 항목으로 남으며, reset된 항목은 빠진다.
- `cmd/theora/console_assistant_test.mjs`(가짜 EventSource로 실제 `design.js`를 실행하는 지금의 stream 검사): 화면에 도구 줄이 없고, 다른 request의 진행 설명이 앞 항목으로 남는다.
- 전체 검사는 gate가 한다.

DESIGN·TESTS.md:
- §8.2 observer 문단: Claude는 thinking 요약 delta를, Responses는 reasoning summary delta를 `summary` 조각으로 보내며 signature·redacted_thinking·encrypted_content는 보내지 않는다로 고친다. Messages SSE 문단의 thinking 처리는 그대로 둔다.
- §7.2: "공개 답변 stream observer"를 공개 답변·생각 요약 observer로 고친다.
- §20.8: `design_stream`이 commentary·생각 요약·첫 reply 후보의 text를 내고 서명·암호화 reasoning·도구 인자 원문은 내지 않는다, 끝난 진행 설명은 run 안에서 다음 요청에도 남는다, 화면은 도구 상태를 실시간 영역에 그리지 않고 작업 기록에서 본다로 고친다.
- `docs/core/TESTS.md`: ClaudeStream의 "preview에는 비공개 블록을 내보내지 않고"를 "preview에는 서명·redacted 블록을 내보내지 않고 생각 요약만 summary로 보내며"로, DesignStream의 "유효한 답변 텍스트만"을 "유효한 답변 텍스트와 생각 요약만"으로 고친다.

변경 허용 경로:
- `core/codex/types.go`
- `core/codex/stream_progress.go`
- `core/codex/contract_stream_observer_test.go`
- `core/codex/testdata/`
- `core/claude/decode.go`
- `core/claude/contract_claude_stream_test.go`
- `core/claude/testdata/`
- `core/agent/design_stream.go`
- `core/agent/designer.go`
- `core/agent/loop.go`
- `core/agent/contract_design_stream_test.go`
- `core/store/design_stream.go`
- `core/store/contract_design_projection_test.go`
- `cmd/theora/console_design_stream.go`
- `cmd/theora/console/design.js`
- `cmd/theora/contracts_test.go`
- `cmd/theora/console_assistant_test.mjs`
- `docs/core/design/07-agent.md`
- `docs/core/design/08-providers.md`
- `docs/core/design/20-design-chat.md`
- `docs/core/TESTS.md`
- `core/policy/tests_test.go`

touches: `core/codex/stream_progress.go`, `core/claude/decode.go`, `core/agent/design_stream.go`, `core/store/design_stream.go`, `cmd/theora/console_design_stream.go`, `cmd/theora/console/design.js`, `docs/core/design/08-providers.md`, `docs/core/design/20-design-chat.md`. deps: 없음.

완료 조건:
- Claude `thinking_delta`와 Responses `reasoning_summary_text.delta`가 실제 decode 함수에서 `summary` 조각이 되고, signature·redacted_thinking·encrypted_content는 조각·note·SSE 어디에도 없다.
- summary 조각이 commentary note로 저장되고, 끝난 commentary는 같은 run의 다음 요청 begin 뒤에도 reset note가 없다. 실패 시도·끝나지 않은 항목·reply 후보, 그리고 reply 검증이 실패한 응답의 진행 설명은 reset된다.
- stream 투영과 실제 `design.js` 실행에서 도구 줄이 없고, 앞 요청의 진행 설명이 다음 요청의 진행 설명 앞에 남는다.

brief — 왜: 모델이 도구 사이에 공개 text를 거의 쓰지 않아 실시간 영역에 도구 줄만 쌓이고, 이미 받는 생각 요약은 버려진다. 무엇을: Claude summarized thinking과 Responses reasoning summary를 진행 설명으로 흘리고, 끝난 진행 설명을 run 동안 남기며, 실시간 도구 줄을 없앤다. 어떻게: provider observer에 `summary` 조각을 더하고 design_stream이 commentary로 받으며 끝난 commentary는 다음 요청에서 reset하지 않고, store·투영·화면의 도구 분기와 request 변경 비우기를 지운다.

## 3. 착륙 뒤 운영자 확인

- Claude 모델로 설계 대화를 보내고, 답을 기다리는 동안 실시간 영역에 진행 설명이 흐르고 도구 줄이 없는지, 앞 요청의 진행 설명이 다음 도구 호출 뒤에도 남는지 본다. Codex 모델로도 한 번 본다.
- Claude의 생각 요약은 영어로 올 수 있다(run 7579의 요약이 영어였다). 번역하지 않는다. 불편하면 후속으로 정한다.
- 답이 끝나면 실시간 영역은 지금처럼 저장 답으로 바뀌어 진행 설명이 사라진다. 끝난 턴에서도 요약을 보고 싶다면 접힌 작업 기록에 넣는 후속을 정한다.
