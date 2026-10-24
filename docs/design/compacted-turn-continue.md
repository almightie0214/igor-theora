# 대화를 압축한 설계 턴도 끊긴 뒤 이어 간다 (compacted-turn-continue)

설계 턴이 시작할 때 대화를 압축하면 그 요약 요청·응답이 같은 run에 먼저 기록된다. 그 뒤 loop가 저장하는 요청 참조(앞선 응답 번호, 이전 요청 접두)는 run에 기록된 순서 그대로를 가리킨다. 그래서 그 턴이 엔진 재시작으로 끊겨도 기록된 대화로 이어 간다. 작업 기록 표시와 예산 집계도 같은 요청을 다시 조립한다.

## 0. 결과

사용자 요청(2026-10-25): board-game 설계 대화를 분석한 뒤 "1번(gate·run 환경 변수)과 2번(대화 압축 뒤 이어가기 실패)부터 .theora/drafts에 Goal 초안으로 써 줘."

관측(2026-10-24, board-game chat 2, design run 23):

- 설계 리뷰 r1의 지적을 반영하는 수정 턴(run 23)이 시작할 때 대화 압축이 돌았다(`compaction` note: `removed_turns` 11, `chars_before` 39958 → `chars_after` 23372). 그 뒤 loop가 도구 3개를 부르고 세 번째 본 요청의 응답을 기다리는 중이었다.
- 04:58:25(+09:00)에 run.log의 `rebuild wait cap reached; switching`으로 엔진이 새 바이너리로 바뀌었고 run 23은 interrupted로 끝났다. §20.3대로라면 기록된 대화로 이어 가야 한다. 그런데 턴은 "이 요청은 중간에 멈췄습니다…" 오류로 닫혔고, 출력 약 7.7k 토큰은 버려졌다.
- 같은 run 23 events로 origin/main의 `conversationFromEvents`와 `RunRequests`를 돌리면 둘 다 `parse model_request event 24: Append 2: response 0 index 2 not found`로 실패한다(임시 테스트로 재현). `designContinuation`이 이 오류를 받아 턴을 실패로 닫았다.
- 원인: 대화 압축의 요약 호출(`chatCheckpointCall`)은 `spec.Sink`로 `model_request`·`model_response`를 run에 바로 쓴다. 이 기록은 loop의 요청 기록(`requestLog`)에 들어가지 않는다. 그래서 loop가 처음 받은 응답을 "응답 0번"으로 참조한다. 반면 조립하는 쪽(`AssembleRequests`)은 DESIGN §7.4("같은 run의 이전 요청 … 앞선 model_response의 항목 위치")대로 run의 모든 응답을 세므로 요약 응답이 0번이다. 번호가 하나씩 밀린다. 저장 전 검사(`requestLog.verify`)도 loop가 본 기록만으로 조립하므로 이 차이를 잡지 못한다.
- 번호가 밀려도 범위 안이면 오류 없이 다른 항목을 조립한다. 그러면 이어 간 대화나 표시가 조용히 틀린다. 영향은 대화 압축이 돈 모든 설계 턴이다. 지금 남아 있는 데이터에서는 board-game run 23 한 건이었다.

결과:

- **한 run의 요청 참조는 run에 저장된 기록 하나의 번호를 쓴다.** loop의 요청 기록은 run 기록의 사본이 아니라, loop가 시작하는 순간 store에 저장된 그 run의 이벤트에서 시작한다. 그래서 loop가 저장하는 응답 번호와 이전 요청 접두는 `AssembleRequests`가 run에서 세는 순서와 같다.
- loop 밖 기록자가 자기가 쓴 것을 따로 복사해 넘기지 않는다. 그러면 기록자를 하나 더할 때마다 넘기는 일을 빠뜨릴 수 있다. 대신 설계 턴이 `agent.Run`을 부르기 직전에 그 run의 events를 store에서 읽어 Spec으로 넘긴다. 이 시점까지 그 run에 무엇을 썼든(지금은 대화 압축 요약 호출) 모두 들어간다.
- 경계: loop가 시작한 뒤 그 run의 `model_request`·`model_response`·`tool_result`는 loop의 `emit` 경로만 쓴다. loop 안의 compaction과 캐시 유지 worker가 이미 그렇다. 저장 전 검사(`requestLog.verify`)는 이렇게 시작한 기록을 기준으로 다시 조립한다. 참조 표현이 맞지 않으면 지금처럼 전체 inline envelope로 다시 검사한다.
- engine의 캐시 유지(`refreshCache`)는 loop가 끝난 implement run에 응답 참조 없이 기록한다. 그 run에서는 다른 loop가 다시 돌지 않는다. 다른 `agent.Run` 호출은 모두 새 run에서 시작하고, 시작 전에 그 run에 모델 기록을 쓰지 않는다. 그래서 이 둘은 바꾸지 않는다.
- 이미 끊긴 run 23은 고치지 않는다. 그 턴은 오류로 닫혔고, 사용자가 다시 말하면 새 run으로 진행한다.

확인 방법:

- 리뷰 전 필수: `TestRequestHistory`(core/agent)에 행을 더한다. Spec에 이미 기록된 요청과 항목 2개짜리 응답이 있는 상태에서 loop가 도구를 부르고 다음 요청을 보낸다. 앞선 응답과 loop 응답의 항목 내용은 서로 다르게 둔다. Sink에 저장된 전체 기록(앞선 기록 포함)을 `AssembleRequests`로 다시 조립한 결과가 provider가 실제로 받은 요청과 같아야 한다. 앞선 기록을 요청 기록에 넣지 않는 구현이면 범위 밖 참조 오류나 내용 불일치로 실패한다.
- 리뷰 전 필수: `TestChatCheckpoint`(core/engine)에 "compacted turn restart" 행을 더한다. 기존 "compact restart"는 수동 압축 재실행이라 이것을 대신하지 못한다. 자동 대화 압축이 도는 일반 턴에서 도구 호출 뒤 두 번째 요청 중에 엔진을 끊고 다시 시작한다. 그러면 턴이 실패로 닫히지 않고 이어 가며, 이어 간 요청이 앞 run의 도구 결과를 담고 있어야 한다. 앞 run의 실제 store events에 `RunRequests`를 돌리면 오류 없이 provider가 받은 요청과 같아야 한다. 요약 응답과 loop 응답의 항목은 서로 다르게 둔다.
- 착륙 뒤 운영자 관측(evidence `.theora/evidence/compacted-turn-continue/`): 다음에 대화 압축이 돈 설계 턴의 run events로 `RunRequests`가 오류 없이 끝나는지 원문으로 남긴다. 압축된 턴이 재시작으로 끊기면 이어 가는지도 본다.

## 1. 부족한 것

1. loop의 요청 기록은 빈 상태에서 시작해 loop가 쓴 것만 센다. 그런데 run에는 loop 전에 쓴 기록(대화 압축 요약 호출, `chatCheckpointCall`)이 있을 수 있다. 쓰는 쪽과 읽는 쪽의 번호 기준이 다르다(`requestLog`, `AssembleRequests`).
2. loop가 시작할 때 run에 이미 저장된 기록을 받는 길이 없다(`agent.Spec`, `loop`의 `requests` 초기화, `runDesignAgent`).
3. DESIGN §7.4는 참조가 "같은 run"의 기록을 가리킨다고 적지만, loop의 요청 기록이 어디서 시작하는지와 loop 시작 뒤 누가 모델 기록을 쓰는지는 적지 않는다. §20.11도 요약 호출이 이어 가기 기록과 어떻게 맞물리는지 적지 않는다.
4. 대화 압축 뒤의 이어 가기와 요청 재조립을 확인하는 테스트가 없다.

## 2. 설계

- `core/agent/types.go`: `Spec`에 `Recorded []EventRecord`를 둔다. "loop 시작 때 이 run에 이미 저장된 이벤트"다.
- `core/agent/loop.go`: `Run`이 loop를 만든 뒤 첫 요청 전에 `spec.Recorded`의 각 이벤트를 `l.requests.record`에 넣는다. `record`는 모델·도구 결과 외의 kind를 이미 건너뛴다.
- `core/engine/designer.go`: `runDesignAgent`가 `designSpec` 뒤, `agent.Run` 직전에 `e.deps.Store.Events(ctx, a.runID)`를 읽고 기존 `requestRecords`로 바꿔 `spec.Recorded`에 넣는다. 대화 압축은 `designSpec` 안에서 끝나므로 그 기록이 포함된다.
- `chatCheckpointCall`은 바꾸지 않는다. 지금처럼 Sink로 쓰면 된다.
- `docs/core/design/07-agent.md` §7.4에 세 가지를 더한다. loop의 요청 기록은 시작 때 그 run에 저장된 이벤트에서 시작한다. 그 뒤 그 run의 모델 기록은 loop만 쓴다. loop가 끝난 뒤의 캐시 유지 기록은 응답 참조를 쓰지 않는다.
- `docs/core/design/20-design-chat.md` §20.11: 턴 시작 요약 호출의 기록은 같은 run의 요청 기록에 들어가므로 그 턴이 끊겨도 §20.3대로 이어 간다고 적는다.
- `docs/core/TESTS.md`: `RequestHistory`에 "loop 밖에서 먼저 기록된 요청·응답을 포함해 run 기록 전체로 참조를 매긴다"를, `ChatCheckpoint`에 "압축한 턴이 끊겨도 이어 간다"를 더한다.

## 3. 하지 않는 것

- 응답 참조를 event seq 같은 다른 형식으로 바꾸지 않는다. 저장 형식은 그대로이고, 기록자가 하나의 번호를 쓰게만 한다.
- 대화 압축 요약을 다른 run으로 옮기지 않는다. 사용량·예산이 그 턴의 run에 붙어 있어야 한다.
- 재빌드 교체가 기다리는 상한(`rebuildWaitCap`)은 바꾸지 않는다. 끊긴 턴을 이어 가는 것이 정한 해법이다(G-272).
- run 23 같은 이미 기록된 데이터를 고치는 이행 코드는 두지 않는다.

## 4. Task

### checkpoint-records

부족한 것 1–4. 변경 허용 경로:

- `core/agent/types.go`
- `core/agent/loop.go`
- `core/agent/contract_request_history_test.go`
- `core/engine/designer.go`
- `core/engine/contract_chat_checkpoint_test.go`
- `docs/core/design/07-agent.md`
- `docs/core/design/20-design-chat.md`
- `docs/core/TESTS.md`

읽을 절: DESIGN §7.4, §7.5, §20.3, §20.11. 완료 조건: `TestRequestHistory`(core/agent), `TestChatCheckpoint`(core/engine)가 통과한다. 생산 코드는 약 15줄로 본다.
