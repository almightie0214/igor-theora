# 끊긴 설계 턴을 처음부터 다시 하지 않고 이어서 끝낸다 (design-turn-continue)

엔진 교체·재시작·provider 실패로 끊긴 일반 설계 턴은 다음 dispatch에서 새 run이 기록된 대화를 이어받아 같은 입력에 답한다. 화면의 작업 기록은 끊기기 전 run과 이어 간 run을 한 턴 안에 차례로 보인다.

## 0. 결과

사용자 요청(2026-10-20, 설계 대화 22): 턴 138(run 8004)은 17:57:04 빌드로 시작된 교체 대기 3분 상한에 걸려 18:00:05에 끊겼다. 턴 140(run 8070)도 19:23:20 빌드 뒤 3분 만인 19:26:22에 끊겼다. 둘 다 `이 요청은 중간에 멈췄습니다…`로 끝났다. 끊긴 턴은 run 연결 일반 턴이라 다시 실행하지 않는다(`core/engine/designer.go:52-56`). 그래서 사용자가 `다시`를 보내면 새 턴이 같은 파일을 처음부터 다시 읽었다. 턴 139(run 8009)가 그렇게 다시 읽다가 당시 30만 토큰 상한을 넘었다. 사용자 결정: 교체 대기 3분은 그대로 두고, 끊긴 턴을 이어 가게 한다.

- 이어 가기는 구현·리뷰 run의 재시작 이어 가기(`conversationFromEvents` → `spec.Prior` + 재시작 안내 + `continued_from`, `core/engine/stages.go:140-141`·`:252-261`)와 같은 방식이다. 처음부터 다시 실행하지 않으므로 결과가 기록된 도구 호출은 다시 실행하지 않는다. 결과 없이 끊긴 마지막 호출만 안내문으로 모델에게 맡긴다.
- 이어 가는 run 자신이 첫 요청 전에 다시 끊겨도 앞 run의 기록을 잃지 않는다. 대화는 `continued_from` 사슬을 거슬러 본 요청이 기록된 가장 최근 run에서 가져온다.
- 오염은 기록에서 정한다. 사슬의 run에 감지 표시(`assistant_blocked`·`assistant_taint`)가 있거나, 사슬 run들의 events에 도구 호출(`tool_call`, `reply`·`save_draft`·`update_card`·`skill` 제외)이 하나라도 있으면 오염된 채 시작한다. 감지 없는 노출(작업 폴더 밖 읽기·MCP)은 events에 표시가 남지 않으므로, 기록된 도구 호출로 보수적으로 판정한다. Prior가 아니라 events로 보므로 run 안 압축으로 Prior에서 사라진 호출도 빠지지 않고, 교체 전 바이너리가 실행한 run에도 같은 규칙이 맞는다.
- 이 판정의 비용: 파일을 하나라도 읽은 턴은 이어 갈 때 오염된 채 시작한다. 그래서 이어 간 run의 행동은 허용 규칙이 있어도 행동 판정을 거치고, 판정이 막으면 사용자에게 다시 묻는다. 끊긴 턴에만 생기는 비용이며, 끊긴 턴을 실패로 닫는 지금보다 낫다.
- 확인: 끊긴 일반 턴이 다음 tick에 새 design run으로 이어져 답을 저장한다. 새 run의 첫 요청은 끊긴 run의 대화 뒤에 재시작 안내를 붙인 것이다. 결과가 기록된 도구는 다시 실행되지 않는다. 이어 가는 run이 요청 전에 다시 끊겨도 같다. 감지 표시나 도구 호출이 기록된 사슬을 이어받으면 압축 뒤라도 오염 상태로 시작한다. 콘솔 작업 기록은 두 run을 차례로 보인다. 전체 검사는 gate가 한다.

## 1. 부족한 것

- 1-1 `core/engine/designer.go:52-56`: run 연결 일반 턴(`turn.RunID != 0`, kind가 review·compact가 아님)을 `FailDesignTurn(..., assistantInterrupted, ...)`으로 닫는다. 끊긴 run의 기록으로 이어 갈 경로가 없다.
- 1-2 이어 가는 run이 끊긴 run의 오염을 물려받는 규칙이 없다. 지금 시작 오염(`assistantStartTaint`, `core/engine/assistant.go:76-100`)은 문맥에 남은 이전 턴들의 run만 본다. 또 감지 없이 외부 글에 노출된 오염(`core/agent/assistant.go:134-136`·`:198-200`, `core/agent/assistant_run.go:245`)은 메모리의 `l.tainted`에만 있고 events에 표시가 남지 않는다.
- 1-3 콘솔 설계 턴의 작업 기록(`cmd/theora/console/design.js:527`)은 턴의 현재 `run_id` 하나만 읽는다. 이어 간 뒤에는 끊기기 전 run의 기록이 화면에서 사라진다.
- 1-4 DESIGN §20(`docs/core/design/20-design-chat.md:62`의 `interrupted` 행, `:70`의 재시작 단락), DESIGN §15(`docs/core/design/15-engine.md:81`의 "run이 연결된 미완료 일반 턴은 재시작 뒤 다시 실행하지 않고 중단 오류로 닫는다")와 TESTS.md `AssistantTurn`(`docs/core/TESTS.md:120`)이 "run 연결 일반 입력은 재실행하지 않는다"를 현재 동작으로 적는다.

## 2. Task

1. **`design-turn-continue` — 끊긴 일반 설계 턴을 기록된 대화에서 이어 간다** (production 약 90줄) — 부족한 것: 1-1, 1-2, 1-4. 읽을 것: DESIGN §20.3 설계자 실행 단락과 `interrupted` 행·재시작 단락, §4.6·§4.7(재시작 이어 가기), §12.6 비서 정책의 오염 문장.
   - `core/engine/designer.go`의 `startDesignTurn`에서 run 연결 일반 턴이고 명시 정지가 아니면 이렇게 한다. 정지 우선은 지금 규칙 그대로다.
     - 사슬을 모은다. `turn.RunID`에서 시작해 각 run의 `continued_from` note를 따라 거슬러 올라간다.
     - 대화는 사슬에서 본 요청이 기록된 가장 최근 run의 events를 `conversationFromEvents`로 읽어 만든다. 이어 가는 run이 첫 요청 전에 끊기면 그 run에는 요청이 없으므로 앞 run의 대화를 쓴다. 그래야 앞 run에서 결과가 기록된 도구를 다시 실행하지 않는다.
     - 사슬 전체에 기록된 본 요청이 없으면(최초 run이 요청 전에 끊김) 실행된 도구가 없으므로 새 턴처럼 처음부터 실행한다. 이때는 note를 남기지 않는다.
     - 대화가 있으면 새 design run을 연다(`openDesignTurn`). **claim 전에** 새 run에 `continued_from: <turn.RunID>` note를 남긴다(`continuationNote`와 같은 형식). 그 뒤 claim한다. 이 순서라야 어느 시점에 끊겨도 기록이 이어진다: note 뒤 claim 전에 끊기면 턴은 여전히 앞 run을 가리킨다(새 run은 재시작 때 interrupted로 닫히는 연결 없는 run이다). claim 뒤에 끊기면 새 run의 note가 사슬을 잇는다.
     - `spec.Prior`는 그 대화, `spec.RoundMessage`는 새 상수 `designRestartMessage`, `spec.Continued`는 true다. 새 packet을 따로 만들지 않는다. packet은 Prior의 첫 요청에 이미 있다.
   - `designRestartMessage`는 `# Restart\n엔진이 재시작돼 이 요청을 이어서 처리한다. 마지막 기록 뒤의 도구 호출은 실행되지 않았거나 실행됐지만 결과가 기록되지 않았을 수 있다. 파일 쓰기·명령·초안 저장은 현재 상태를 먼저 확인한 뒤 다시 할지 정하라. 같은 사용자 요청을 끝내고 reply로 답하라.`이다.
   - 오염 상속:
     - 사슬의 run 중 하나라도 `AssistantTaintedRuns`가 참이면 새 run의 `Assistant.Tainted`를 true로 두고 `assistant_taint: "continued"` note를 남긴다. 다음 턴의 history 오염도 지금처럼 이어진다.
     - 그렇지 않고 사슬 run들의 events에 `reply`·`save_draft`·`update_card`·`skill` 밖의 `tool_call`이 하나라도 있으면 `Assistant.Tainted`만 true로 둔다. note는 남기지 않는다. 다음 턴의 history 오염 규칙(감지된 결과만)이 바뀌지 않게 하려는 것이다. Prior(`conversationFromEvents`는 마지막 요청을 정본으로 쓰므로 run 안 압축 뒤 앞 결과가 빠질 수 있다)가 아니라 events를 본다. 다시 끊겨 이어 가면 사슬이 길어질 뿐 같은 판정이 나온다.
     - `core/agent`는 바꾸지 않는다. 판정은 engine이 사슬의 events만 보고 한다.
   - 끊긴 run의 events를 읽거나 대화를 만들다 실패하면 지금처럼 `assistantInterrupted`로 닫는다.
   - 같은 턴이 여러 번 이어져도 횟수 상한은 두지 않는다. run마다 전역 `limits`가 적용된다.
   - 바꾸지 않는 것: 교체 대기 3분 상한(§15), review·compact의 재실행, 정지·steer 경계, CacheKey, 첫 응답의 output-only 예산 규칙(`Continued`의 기존 의미).
   - `docs/core/design/20-design-chat.md`: `:62` 행을 "명시적인 정지가 우선한다. 그 밖의 run 연결 일반 턴은 다음 dispatch에서 끊긴 run의 기록된 대화를 Prior로 하는 새 run이 재시작 안내와 함께 이어 간다. 기록된 본 요청이 없으면 처음부터 실행한다. 결과가 기록된 도구는 다시 실행하지 않는다. 사슬에 감지 표시나 도구 호출이 기록돼 있으면 오염된 채 시작한다. 새 run의 `continued_from` note는 claim 전에 남긴다. 외부 행동이 없는 review·compact는 다시 실행한다."로 고친다. `:70`의 "run 연결 일반 턴은 중단 오류로 닫고"를 "run 연결 일반 턴은 이어 가고"로 고친다.
   - `docs/core/design/15-engine.md:81`의 "run이 연결된 미완료 일반 턴은 재시작 뒤 다시 실행하지 않고 중단 오류로 닫는다"를 "run이 연결된 미완료 일반 턴은 재시작 뒤 기록된 대화에서 이어 간다(§20.3)"로 고친다.
   - `docs/core/design/12-roles.md:117`의 오염 문장 뒤에 "끊긴 턴을 이어 가는 run은 사슬에 감지 표시나 도구 호출이 기록돼 있으면 오염된 채 시작한다(§20.3)"를 더한다.
   - `docs/core/TESTS.md:120` `AssistantTurn`의 "run 연결 일반 입력은 재실행하지 않으며"를 "끊긴 run 연결 일반 입력은 기록된 대화에서 이어 가 결과가 기록된 도구를 다시 실행하지 않으며 끊긴 run의 오염을 물려받고"로 고친다.
   - 테스트: `core/engine/contract_assistant_test.go`의 `caseAssistantTurnNoRerun`을 `caseAssistantTurnContinues`로 바꾸고 `contracts_test.go`의 등록 이름도 `AssistantTurnContinues`로 바꾼다. 네 가지를 단언한다.
     - 요청 없이 끊김(`open restart`): 처음부터 실행해 답을 저장한다.
     - 결과가 기록된 `write_file` 뒤 끊김(`closed interrupted`·`provider failure`): 두 번째 run의 첫 요청은 첫 run의 대화 + `designRestartMessage`다. `continued_from` note가 있고 답이 저장되며 턴 오류는 비어 있다. `write_file`은 다시 실행되지 않는다.
     - 사슬: 이어 간 run이 첫 요청 전에 끊긴 경우와, note를 쓴 뒤 claim 전에 끊긴 경우 모두, 다음 run이 첫 run의 대화로 이어 가며 도구를 다시 실행하지 않는다.
     - 오염: 차단 표시가 있는 사슬은 `assistant_taint` note로 시작한다. 감지 없는 `read_file` 호출만 있는 사슬은 오염된 채 시작하되 note를 남기지 않는다. run 안 압축으로 Prior에서 그 결과가 빠진 경우도 같다. 그 턴이 답한 뒤 다음 턴은 history 오염으로 시작하지 않는다.
   - 완료 조건: `go build ./...`·`go vet ./core/engine`와 `TestAssistantTurn`이 통과한다. 전체 검사는 gate가 한다.
   - 변경 허용 경로: `core/engine/designer.go`, `core/engine/designer_continue.go`, `core/engine/assistant.go`, `core/engine/contract_assistant_test.go`, `core/engine/contracts_test.go`, `docs/core/design/20-design-chat.md`, `docs/core/design/15-engine.md`, `docs/core/design/12-roles.md`, `docs/core/TESTS.md`. touches: 같은 목록. deps: 없음.
   - brief — 왜: 엔진 교체가 3분 뒤 설계 턴을 끊으면 그 턴은 오류로 닫히고, 사용자가 다시 요청하면 같은 파일을 처음부터 다시 읽어 시간·토큰을 버린다. 무엇을: 끊긴 일반 턴을 구현 run과 같은 방식(기록된 대화 + 재시작 안내 + continued_from)으로 이어 가고, continued_from 사슬로 요청 전 재중단에도 기록을 잃지 않게 하며, 감지 표시·기록된 도구 호출로 오염을 물려받게 하고, DESIGN §12·§15·§20·TESTS.md를 맞춘다. 어떻게: `startDesignTurn`의 실패 분기를 이어 가기로 바꾸고 `conversationFromEvents`·`continuationNote`를 재사용하며, 오염은 사슬의 events로 판정한다(`core/agent` 무변경).

2. **`design-continued-log` — 이어 간 설계 턴의 작업 기록에 앞 run을 함께 보인다** (production 약 25줄) — 부족한 것: 1-3. 읽을 것: DESIGN §20 작업 기록 단락(`docs/core/design/20-design-chat.md:138`).
   - `cmd/theora/console/design.js`의 턴 progress가 run 로그를 처음 읽을 때 `continued_from` note를 찾는다. 있으면 그 run의 로그를 같은 작업 기록 상자 위쪽에 먼저 그리고, 그 run에도 note가 있으면 사슬을 따라 거슬러 올라간다. 앞 run들은 끝난 기록이므로 한 번만 읽는다. 이후 push·`after` cursor는 현재 run에만 적용한다.
   - `docs/core/design/20-design-chat.md:138` 작업 기록 단락에 "이어 간 턴은 `continued_from` 사슬의 앞 run 기록을 먼저 보인다"를 더한다.
   - 테스트: `cmd/theora` `TestConsoleDesign`에 하위 케이스 `ConsoleDesignContinuedLog`를 더한다. 이어 간 턴의 작업 기록에 앞 run의 도구 행이 현재 run의 행보다 먼저 나오고, 새 push가 현재 run에만 붙는지 단언한다.
   - 완료 조건: `TestConsoleDesign`이 통과한다. 전체 검사는 gate가 한다.
   - 변경 허용 경로: `cmd/theora/console/design.js`, `cmd/theora/console_design_contract_test.go`, `cmd/theora/contracts_test.go`, `docs/core/design/20-design-chat.md`. touches: 같은 목록. deps: `design-turn-continue`.
   - brief — 왜: 이어 간 턴은 run_id가 새 run으로 바뀌어 끊기기 전에 한 일이 작업 기록에서 사라진다. 무엇을: `continued_from` 사슬의 앞 run 로그를 같은 상자에 먼저 그린다. 어떻게: 기존 `/api/log/theora-designer/designer?run=` 읽기와 `drawLogRun`을 재사용한다.

전체 검사는 gate가 한다.
