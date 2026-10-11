### 17.17 checkpoint 요약 요청의 출력 형식

**관측 (2026-10-07~08, implementer `grok-4.7` high).** grok-4.7의 compaction 7번 중 2번이 `compaction_failed`였다: `p2-accounts/account-failover` a1(run 814)과 `p2-accounts-split/limit-errors` a1(run 847). 둘 다 그 attempt의 첫 compaction이었고, 요약 요청(§17.4-2의 delta 요청: tools 없음, instructions 224자, 제거되는 items를 직렬화한 user message 하나)에 JSON 대신 작업을 이어 가는 문장으로 답했다 (run 847: "retry limit 문자열 단언은 없다. 429 한도 판정과 fallback을 구현한다. 먼저 오류 타입과 Limit hook부터 넣는다.", status `completed`). §17.4-2대로 파싱이 실패해 attempt를 하나씩 소모했다. 같은 모델의 나머지 5번은 성공했다. 요청이 출력 형식을 강제하지 않고, 입력이 "요약할 자료"가 아니라 "이어 갈 대화"처럼 보이기 때문이다. context window(500K, §17.1 표)는 알고 있었다.

**probe (2026-10-08, `NoRefresh` 임시 테스트, 증거 `.theora/review/compaction-format-probe.log`).** 같은 형태의 요청에 아래 `text.format`을 붙여 xAI `grok-4.7`(`https://api.x.ai/v1/responses`)과 Codex `gpt-6-luna`(`chatgpt.com/backend-api/codex/responses`)에 한 번씩 보냈다. 둘 다 status `completed`이고 다섯 키를 모두 가진 스키마대로의 JSON 객체 하나를 돌려줬다 (갱신 없는 필드는 `null`). Claude는 확인하지 않았다 (지금 Claude 역할이 없다).

**규칙.**
1. **출력 스키마.** `codex.Request`에 `OutputSchema json.RawMessage`를 더한다 (events의 `model_request`에는 그대로 남는다). 비어 있지 않으면 Responses 본문(§8.2, Codex·xAI 같다)에 `"text":{"format":{"type":"json_schema","name":"output","schema":<OutputSchema>,"strict":true}}`를 넣는다. 비어 있으면 본문은 지금과 같다 (`text` 키 없음). Claude 본문(§16.4)은 `OutputSchema`를 보내지 않는다 (아래 2만 적용된다).
2. **요약 요청.** §17.4-2의 delta 요청이 `OutputSchema`로 다음 스키마를 보낸다: `{"type":"object","additionalProperties":false,"required":["decisions","open_findings","blockers","remaining_work","notes"],"properties":{<다섯 키 각각>:{"type":["array","null"],"items":{"type":"string"}}}}`. instructions 코드 상수 `CheckpointInstructions`는 **바꾸지 않는다**: engine이 저장된 요청을 이 상수와의 완전 일치로 delta 요청으로 판별해 대화 복원(`core/engine/conversation_events.go`)과 예산 이월(`core/engine/restart_runs.go`)에서 뺀다. 상수를 바꾸면 갱신 전에 기록된 delta 요청이 작업 대화로 복원된다. 요약 자료라는 틀은 입력에만 둔다: user message는 직렬화한 items 앞에 머리 "# 요약할 기록
너는 대화 기록 요약기다. 아래는 제거되는 대화 기록이며 이어 갈 대화가 아니라 요약할 자료다. 작업을 이어 가지 말고 tool을 부르지 말고 instructions의 JSON 객체 하나만 출력하라.

"을 붙인다. 응답 파싱(§17.4-2: 모르는 필드·기계 필드 거부, `null`은 갱신 없음)과 실패 규칙(`compaction_failed`, 재시도 없음)은 그대로다.
3. **바뀌지 않는 것.** compaction 트리거·planner·보호 규칙·기계 필드·merge(§17.4), 일반 요청의 본문, 예산 규칙(§17.4 기록과 예산).

**Task (Goal `p2-compaction-format`, 하나 `checkpoint-format`).** §17 머리의 절 순서와 무관하게 지금 등록한다 (2026-10-08 사용자 결정: implementer `grok-4.7`의 `compaction_failed` 대응). touches가 겹치는 진행 중 Task가 끝난 뒤 engine이 시작한다. 완료 조건: `TestResponsesBodyOutputSchema`(Codex·xAI 본문: `OutputSchema`가 있으면 위 `text.format`이 그대로, 없으면 `text` 키 없음. 기존 `TestRequestBodyMatchesDesign`은 그대로 통과), `TestClaudeBodyOmitsOutputSchema`, `TestCheckpointRequestFormat`(요약 요청의 `OutputSchema`가 다섯 키 required·`additionalProperties:false`·`["array","null"]` 문자열 배열, instructions가 기존 `CheckpointInstructions` 그대로, user message가 머리로 시작), `TestCheckpointProseResponseFails`(스키마를 무시한 문장 응답 → `compaction_failed`, 지금 동작 유지). 테스트는 실제 provider 네트워크와 운영 `.theora/`를 쓰지 않는다. 변경 허용 경로: `core/codex/types.go`와 그 테스트, `core/claude/`의 테스트, `core/agent/compaction_run.go`·`core/agent/checkpoint.go`와 그 테스트.

