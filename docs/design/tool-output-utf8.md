# tool 출력을 유효한 UTF-8로 기록한다 (tool-output-utf8)

운영자는 git diff 같은 tool 출력에 잘린 멀티바이트 문자가 섞여도 다음 모델 요청이 `internal_error` 없이 이어지는 것을 본다.

## 0. 결과

사용자 보고(2026-10-19): G-215 T-624 contract-list가 충돌 수정 round에 들어갈 때마다 `encode request references: inline request does not match sent request: assembled request differs from sent request`로 멈춘다 (run 7175·7179·7185·7190·7194·7198, 여섯 attempt 모두 같은 자리).

- 모든 tool 결과의 `output`이 유효한 UTF-8이다. 유효하지 않은 바이트 열은 자르기 전에 U+FFFD 하나로 바뀌어 §7.4의 64 KiB 상한과 `[exit N]` 꼬리가 그대로다.
- 그 결과 §17.6의 요청 기록 검증(기록에서 재조립한 요청 == 보낸 요청)이 tool 출력 내용과 무관하게 통과한다.
- T-624는 이 Goal이 착륙하고 엔진이 재빌드된 뒤 `task retry`로 재개된다 (운영자).

리뷰 전 필수: implementer가 아래 검사를 실행하고 명령·대상 commit·exit·출력 원문을 `submit.summary`에 적는다. 전체 검사는 gate가 한다. gate exit 0과 독립 리뷰 PASS 뒤 엔진이 병합한다.

## 1. 부족한 것

1-1. `core/agent/loop.go:435`(`finishCall`)는 tool 출력 문자열을 그대로 `function_call_output` item의 `Output`에 넣는다. `run` tool의 `git diff` 출력에서 hunk 머리줄의 함수 문맥은 git이 바이트 단위로 자르므로 한글 문장이 중간에서 끊겨 유효하지 않은 UTF-8이 된다 (run 7198의 두 번째 tool_result: `@@@ -14,133 -12,21 +14,137 @@@ DESIGN은 `docs/core/DESIGN.md`가 연` 뒤의 잘린 바이트).

1-2. `encoding/json`은 유효하지 않은 바이트를 **마샬할 때** ASCII escape 시퀀스 `\ufffd`(백슬래시·u·f·f·f·d 여섯 글자)로 쓰고, 유효한 U+FFFD rune은 escape 없이 UTF-8 세 바이트 그대로 쓴다. 그래서 같은 item을 (a) Go 문자열에서 바로 마샬한 바이트(보낸 요청, `request_emit.go:149`의 `actual`)와 (b) 기록된 event를 언마샬했다가 다시 마샬한 바이트(재조립, `request_emit.go:170` `verify`)가 다르다. `appendedRef`(`request_emit.go:95`)의 `tool_result` 참조 비교도 같은 이유로 실패해 inline으로 떨어지고, inline 검증도 같은 이유로 실패한다. 검증 논리는 맞고 입력이 JSON 왕복에 안전하지 않은 것이 원인이다.

1-3. 이번에 관측된 오류는 tool 출력에서 났다. tool 결과가 요청과 기록으로 가는 공통 경계는 `finishCall`(`loop.go:430~440`) 하나다. tool 종류·오류·`skill`(`loop.go:454`) 등 어느 경로로 돌아오든 결과 문자열은 여기서 `clipOutput`으로 잘린 뒤 `l.result.Conversation.Items`(다음 요청)와 `ToolResult` event(기록) 양쪽에 같은 값으로 들어간다. 다만 `run`은 `runCommandTool`(`tools.go:390`)이 `[exit N]` 꼬리를 먼저 확보하고 앞을 64 KiB에 맞춰 자른 결과를 돌려주므로, `finishCall`에서 바이트가 늘면 꼬리가 다시 잘릴 수 있다. 그래서 run은 자기 잘림 전에 한 번 더 정리한다. 역할 문서(`skills.go:87`)·packet(`packet.go:82`, salvage patch·gate 출력 포함)·`RoundMessage`처럼 tool을 거치지 않고 요청에 들어가는 문자열의 UTF-8 처리는 이 Goal 밖이다 (저장소 문서는 유효한 UTF-8이고 관측된 오류가 없다).

## 2. 변경

정리는 **자르기 전에** 한다. 그래야 치환으로 늘어난 바이트(유효하지 않은 바이트 하나가 U+FFFD 세 바이트가 된다)가 §7.4의 64 KiB 상한과 `[exit N]` 꼬리 보존을 깨지 않는다. 세 곳이다.

1. `runCommandTool`(`tools.go:398`): 합친 원문 `raw := string(result.Stdout) + string(result.Stderr)`는 지금처럼 그대로 `writeFullOutput`(401행)에 쓰고(§17.6-3 "합친 그대로" 유지), 돌려줄 출력만 `output := strings.ToValidUTF8(raw, "\uFFFD")`로 정리한 뒤 411~412행의 `clipHeadTailNotice(output, limit, …) + tail`이 상한을 적용한다. 꼬리는 그대로 보존된다. `read_output`이 그 파일을 다시 읽을 때의 정리는 아래 3이다.
2. `finishCall`(`loop.go:435`): `Output: clipOutput(strings.ToValidUTF8(out, "\uFFFD"), limit)`. 모든 tool 결과(성공·오류·`skill`·MCP 포함)가 이 한 줄을 지난다. run 출력은 1에서, `read_output`은 3에서 이미 유효하므로 바뀌지 않는다.
3. `read_output`(`tools.go:220` 부근, `numberedOutput`에 넘기기 전): 파일이나 event에서 읽은 원문을 `strings.ToValidUTF8(…, "\uFFFD")`로 정리한 뒤 조각·offset을 센다. 그래야 §7.3 "offset으로 끝까지 읽을 수 있다"가 정리로 늘어난 바이트에도 성립한다 (정리 전 길이로 조각을 나누면 `finishCall`의 잘림이 마지막 조각을 잃는다). 파일 내용은 그대로다.

`clipOutput`·`truncatedOutput`·`clipHeadTailNotice`·`outputBoundary`·`tools.go:76~85`의 종류별 분기·요청 기록 검증(`request_emit.go`)·출력 파일 내용은 바꾸지 않는다.

DESIGN §7.3의 tool 결과 문장에 "tool 결과 `output`은 유효한 UTF-8이다(유효하지 않은 바이트 열은 U+FFFD 하나로 바꾼다, §17.6 요청 기록의 JSON 왕복 조건)"를 한 문장 더한다.

## 3. 하지 않는 것

- 요청 기록·재조립 검증의 완화, 비교 전 정규화, 오류 무시는 하지 않는다. §17.6의 "원문 요청까지 불일치하면 중단"은 그대로다.
- git 명령 인자(`--no-prefix`, `--function-context` 등)나 `run` 허용 목록을 바꾸지 않는다. 다른 tool의 출력 형식·잘림 규칙은 바꾸지 않는다.
- 기존 event의 변환(`events compact`)은 하지 않는다. 과거 기록은 그대로다.

## 4. Task

1. **`output-utf8` — tool 결과 출력을 유효한 UTF-8로 기록한다** (production 3줄). 읽기: 이 설계 §0~3, DESIGN §7.3·§7.4·§17.6, `core/agent/tools.go`(`runCommandTool`·clip 함수들), `core/agent/loop.go` `finishCall`, `core/agent/request_emit.go`. 부족한 것: 1-1·1-2·1-3. 완료 조건 테스트: `TestToolOutputValidUTF8`(`core/agent`, Sink를 `captureRequestEvents`로 연결한 `loop`: (a) 유효하지 않은 바이트가 든 tool 출력이 `finishCall`을 거치면 conversation item과 `tool_result` event의 `output`이 같고 `utf8.ValidString`이며 잘린 바이트 자리는 U+FFFD 하나다; (b) 그 뒤 `requestPayload`가 오류 없이 통과한다; (c) 유효한 출력은 바뀌지 않는다; (d) 64 KiB 경계 근처에 유효하지 않은 바이트가 있는 `run` 출력도 결과가 64 KiB 이하이고 `[exit N]` 꼬리가 남는다; (e) 개행 없이 `0xFF`+`A`를 30,000번 반복하고 `END`로 끝나는 출력 파일을 `read_output`으로 읽으면 결과가 유효한 UTF-8이고 조각이 정리된 길이로 나뉘어 offset을 올려 가며 `END`까지 읽힌다). 이 계약을 `docs/core/TESTS.md` core/agent 절에 적고, `core/policy/tests_test.go`의 core/agent 상한을 새 테스트 줄만큼 올린다 (test-contract §2의 계약 추가 조건). 기존 `core/agent` 테스트 통과. 변경 허용 경로: `core/agent/tools.go`, `core/agent/loop.go`, `core/agent/tools_test.go`, `core/agent/loop_test.go`, `docs/core/design/07-agent.md`, `docs/core/TESTS.md`, `core/policy/tests_test.go`. touches: `core/agent/tools.go`, `core/agent/loop.go`, `core/agent/tools_test.go`, `docs/core/design/07-agent.md`, `docs/core/TESTS.md`, `core/policy/tests_test.go`. deps: 없음.

   brief — 왜: git diff가 낸 잘린 멀티바이트 바이트가 tool 출력에 들어가 §17.6 요청 기록 검증이 JSON 왕복 차이로 실패한다. 무엇을: tool 결과 output을 자르기 전에 유효한 UTF-8로. 어떻게: `finishCall`의 `clipOutput` 앞, `runCommandTool`의 자기 잘림 앞, `read_output`의 조각 계산 앞 세 곳에서 `strings.ToValidUTF8`. 리뷰 전 필수 검사는 `go test ./core/agent ./core/policy -count=1`이다.
