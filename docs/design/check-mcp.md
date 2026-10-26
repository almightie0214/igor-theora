# 착륙 확인이 브라우저 MCP로 앱을 직접 조작한다 (check-mcp)

checker가 사용자가 mcp.json에 붙인 브라우저 조작 MCP 서버(기준: Playwright MCP)를 이번 확인의 serve 주소로 띄워, 앱을 클릭·입력·이동하며 한 단계씩 확인한다. 그 서버가 돌려준 스크린샷은 look과 같은 증거 이미지가 되어 모델이 보고 판정 근거로 쓴다.

## 0. 결과

사용자 요청(2026-10-27, 운영 세션, 원문):

- "theora도 computer use를 사용하게끔 하고 싶어. 만들기 어려울까?"
- "MCP 이미지 결과 전달 + checker에 조작 MCP 도구 허용(Playwright MCP 기준) Goal 초안을 .theora/drafts에 써 줘."

배경: checker는 지금 `look`으로 serve 주소를 한 장씩 캡처하고(`checkCapture`), 상호작용은 `run_allow`의 `node`로 임시 CDP 스크립트를 한 번에 돌려야 한다. 화면을 보고 다음 행동을 고르는 반복(computer use)은 없다. MCP 연결은 있지만 결과의 이미지를 버리고, task-mcp(G-428)가 착륙해도 checker run에는 연결되지 않는다. 브라우저 조작은 사용자가 설치한 MCP 서버가 맡고, Theora는 연결 범위와 이미지 전달만 넓힌다.

이 Goal이 끝나면 다음이 성립한다.

1. **serve 자리.** mcp.json command 서버의 argv와 env 값에 `{serve}`를 쓸 수 있다. checker run이 연결할 때 이번 serve URL의 origin(`scheme://host:port`)으로 바꾼다. 예: `["npx","-y","@playwright/mcp@0.0.83","--headless","--isolated","--browser","msedge","--allowed-origins","{serve}"]`.
2. **연결 범위.** 서버는 run이 채울 수 있는 자리만 가질 때 연결된다. checker run은 정의에 serve가 있을 때 `{serve}`가 있는 command 서버만 연결하고 run이 끝나면 닫는다. 대화와 implementer·reviewer run은 `{serve}`를 채우지 않으므로 그 서버를 연결하지 않는다. serve가 없는 정의의 checker run에는 MCP가 없다.
3. **checker의 도구.** checker run에는 그 서버의 쓰기 도구를 포함한 전체 도구를 승인 없이 노출한다. 조작 대상은 이번 run이 띄운 임시 serve 인스턴스다. 엔진의 `reason` 속성은 승인 카드가 있는 대화의 쓰기 도구에만 붙으므로(task-mcp 결과 5) checker 도구에는 없다. 서버가 원래 가진 `reason` 속성은 그대로 둔다. 노출 이름·비밀 가리기·출력 상한·60초 호출 제한은 대화와 같다.
4. **서버 프로세스 수명.** command 서버는 gate·serve와 같은 프로세스 그룹 경계(Windows job, Unix process group)로 띄운다. 세션을 닫으면 launcher가 먼저 끝났어도 `npx → 서버 → 브라우저` 후손까지 끝나고, Windows에서는 엔진이 죽어도 job과 함께 끝난다. 이 규칙은 대화·Task run·checker의 모든 command 서버에 같다.
5. **이미지 결과.** MCP 결과의 image 콘텐츠는 run의 `Spec.Look` 콜백에 바이트로 넘긴다. 콜백이 받으면 look과 같은 이미지 검사(PNG·JPEG, 5 MiB, 가로세로 2,000 이하)를 거쳐 `look-<n>` 이름으로 증거 폴더에 저장하고, 도구 결과 텍스트에 그 이름을 적는다. 이미지는 look과 같은 user message로 붙어 같은 전달·compaction·재열람(`look{evidence}`) 규칙을 따른다. 따라서 checker는 그 이름을 `submit_check` 증거로 쓸 수 있다. 콜백이 없거나 바이트 이미지를 받지 않는 run(대화, 수정 Goal implementer·reviewer의 evidence 전용 look)과 검사에 떨어진 이미지는 텍스트 표시만 남는다(떨어진 경우 이유 포함).
6. **checker 계약.** `mcp__` 도구가 보이면 사용자가 붙인 브라우저 조작 도구다. 화면 상호작용이 필요한 확인은 그 도구로 이번 serve 인스턴스에서 수행하고, 시각 판단의 근거는 그 도구의 스크린샷 결과 이름이나 look 이름으로 남긴다. 다른 사이트·사용자 계정은 조작하지 않는다.
7. **콘솔.** MCP 탭 안내 글이 `{serve}`가 있는 command 서버는 착륙 확인에만 붙고 전체 도구를 쓴다는 것을 말한다.

확인 방법:

- 계약 테스트(`TestMCPSession` 하위): `{serve}` 치환(argv·env), 채울 수 없는 자리가 있는 서버는 대화·Task 범위에서 제외, checker 범위는 전체 도구·엔진 `reason` 없음·서버 자체 `reason` 보존, 대화는 쓰기 도구에만 엔진 `reason`. 이미지: `text A → image 1 → text B → image 2` 결과가 텍스트 순서와 이름 순서를 지키고 두 이미지를 담은 look message 하나가 붙음, 일부 이미지가 검사에 떨어지면 그 이유를 적고 나머지는 전달, 전달 전 재진입 복원·compaction 보호·전달 뒤 `look{evidence}` 안내가 기존 look과 같음, 콜백이 없거나 거절하면 텍스트 표시만, 모델 인자로 바이트 칸을 채우면 거절. 세션을 닫으면 launcher가 먼저 끝난 서버의 손자 프로세스까지 끝남.
- 계약 테스트(`TestGateProcess` 하위): 파이프 배경 실행은 stdin·stdout을 연결하고 지정 환경을 그대로 쓰며, Stop이 손자까지 끝내고 재호출은 무동작이다.
- 계약 테스트(`TestLandingCheck` 하위): serve가 있는 checker run이 `{serve}` 서버를 serve origin으로 연결하고 run 끝에 닫음, 가짜 MCP 서버의 스크린샷 이름이 `submit_check` 증거로 통과, serve 없는 정의는 연결하지 않음, 수정 Goal의 evidence 전용 콜백은 바이트 요청을 거절.
- 착륙 뒤 운영 관찰: 콘솔 MCP 탭에서 위 예시 명령으로 Playwright MCP를 추가한 뒤, 다음 Goal의 착륙 확인 run 로그에 `mcp__` 도구 호출과 `look-<n>` 증거가 있고 report.md 증거 표에 그 이름이 보이는지 본다. checker 모델 선택(예: GPT-6.1 Terra)은 설정에서 사용자가 정한다.

## 1. 부족한 것

- `MCPSession.Call`은 텍스트 콘텐츠만 돌려주고 image 콘텐츠는 `[%s 생략]` 표시로 바꾼다.
- `LookRequest`는 path·url·evidence만 받는다. 도구 결과로 받은 이미지 바이트를 run 증거로 저장하는 길이 없다. 이름 매기기·검사·저장은 `checkLook`과 `checkImage`가 소유한다.
- task-mcp의 연결 범위는 대화(전체 서버)와 Task 모드(`{worktree}` 서버, 읽기 도구만) 둘이다. checker run(`executeCheck`)은 MCP를 열지 않고, `{serve}` 자리도 없다. 대화는 모든 서버를 연결하므로 `{serve}` 서버를 넣으면 치환되지 않은 글자 그대로 실행된다.
- `reason` 속성은 승인 카드용인데, task-mcp 뒤에도 쓰기 도구라면 승인이 없는 run에도 붙는다. 제거는 대화의 `assistantInput`만 하므로 그대로 두면 서버에 모르는 인자가 간다.
- `mcpTransport`는 일반 `exec.Command`를 SDK `CommandTransport`에 넘긴다. SDK의 닫기는 stdin을 닫고 직접 자식만 끝내므로 `npx`가 띄운 서버·브라우저 후손이 남을 수 있다. gate·serve·desktop 실행은 모두 `core/gate`의 프로세스 그룹(`startProcess`, `Background`)이 소유하는데 MCP만 그 밖에 있다. `gate.Start`는 허용 환경만 쓰고 stdin·stdout 파이프를 주지 않아 MCP가 그대로 쓸 수 없다.
- checker 계약(`roles/checker/agent.md`)은 look과 정의의 명령만 안내한다.
- 콘솔 MCP 안내(`40-assistant.js`)는 대화와 구현·리뷰 run만 말한다.

## 2. 변경

- **연결 범위(`core/agent/mcp.go`).** task-mcp가 둔 Task 모드를 run이 넘기는 범위 하나로 일반화한다: 채울 자리와 값, 반드시 있어야 하는 자리(없으면 전체), 읽기 도구만 여부, 승인 카드 여부. 엔진이 아는 자리(`{worktree}`·`{serve}`) 중 이 run이 채우지 못하는 것이 argv·env에 남은 서버는 연결하지 않는다. 그 밖의 `{…}` 글자는 자리가 아니라 인자 그대로다. 대화는 (`{worktree}`=checkout, 필수 자리 없음, 전체 도구, 승인 카드), implementer·reviewer는 (`{worktree}`=worktree, 필수 `{worktree}`, 읽기만, 승인 카드 없음), checker는 (`{serve}`=origin, 필수 `{serve}`, 전체 도구, 승인 카드 없음)이다. 엔진 `reason`은 승인 카드가 있는 범위의 쓰기 도구에만 붙이며 서버 자체 `reason`이 있으면 붙이지 않는 `mcpReason` 규칙을 유지한다.
- **서버 프로세스(`core/gate`·`mcpTransport`).** `core/gate`에 파이프 배경 실행 하나를 둔다: `Background`와 같은 `startProcess` 그룹(owner 종료 포함)으로 띄우되 호출자가 준 전체 환경을 쓰고 stdin·stdout 파이프를 돌려준다. `mcpTransport`는 command 서버를 이것으로 띄워 SDK `IOTransport`로 연결하고, `MCPSession.Close`는 연결을 닫은 뒤 그 `Background.Stop`으로 트리를 끝낸다. 연결 실패 경로도 Stop한다. 환경은 지금처럼 사용자 환경에 서버 env를 더한 것이다(§13.5).
- **이미지 결과(`MCPSession.Call`·loop).** `Call`이 콘텐츠 순서대로 텍스트 조각과 image 콘텐츠(MIME·바이트)를 함께 돌려준다. 대화 밖 `mcp__` 호출 자리(task-mcp가 둔 loop의 한 자리)는 이미지마다 그 자리에서 `Spec.Look`에 바이트 요청을 보내 받은 이름(거절이면 이유)을 텍스트 순서에 끼우고, 받은 이미지들을 이름 순서대로 담은 look message 하나를 기존 `batchStats.look` 경로로 붙인다. 이벤트 저장·`EventItems` 복원·전달 표식은 이미지 여러 장의 look message를 이미 다루므로 바꾸지 않는다. 대화의 `assistantMCP`는 콜백이 없으므로 이미지 자리에 지금 표시를 넣는다.
- **look 요청(`core/agent/look.go`).** `LookRequest`에 모델 인자로 받지 않는 이미지 칸을 둔다. `lookArguments`의 키 허용 목록은 그대로라 모델은 이 칸을 채울 수 없다.
- **checker 콜백(`core/engine/check_packet.go`).** `checkLook`이 바이트 요청을 MIME에 맞는 확장자로 `checkImage`에 넘겨 같은 검사를 하고, 같은 `look-<n>` 번호·`seen` 표에 저장한다. 수정 Goal의 evidence 전용 콜백은 바이트 요청을 거절한다.
- **checker run(`core/engine/check.go`).** `executeCheck`가 serve 응답을 받은 뒤 task-mcp의 mcp.json 읽기 함수로 서버 목록을 채우고 checker 범위(origin 값)를 `Spec`에 넣는다. 열기·닫기·실패 note는 task-mcp의 `agent.Run` 수명을 그대로 쓴다.
- **역할 계약.** `roles/checker/agent.md`에 결과 6의 문단.
- **콘솔.** `40-assistant.js` 안내 글과 다섯 언어 파일.
- **DESIGN.** §6(파이프 배경 실행), §7.2(MCP 이미지의 look message), §7.3 대화 도구 단락·look 행(바이트 요청), §11 mcp.json 형식(`{serve}`·채울 수 없는 자리), §12.10 checker(MCP 연결·증거), §13.5(command 서버는 사용자 환경 전체를 상속하고 프로세스 그룹으로 끝난다, checker는 승인 없이 전체 도구를 실행한다, `--allowed-origins`는 보안 경계가 아니다, 사용자 로그인이 없는 격리 프로필을 권한다), §18 MCP 탭, TESTS.md의 MCPSession·LandingCheck·GateProcess 문장.

## 3. 하지 않는 것

- 브라우저 조작을 Theora 엔진에 넣지 않는다(CDP 클라이언트·websocket 의존성 없음). 서버 설치는 사용자 몫이다.
- provider 전용 computer 도구 형식(OpenAI `computer_call` 등)을 쓰지 않는다. MCP 도구는 모든 provider에 같은 function tool이다.
- 데스크톱 앱 조작(Windows-MCP 등)과 VM·Windows Sandbox 격리는 다루지 않는다. 사용자 화면과 입력이 겹치므로 격리 설계가 먼저다.
- 대화·Task run에 MCP 이미지를 전달하지 않는다. 증거 저장소가 없는 run이며, 필요가 생기면 그때 정한다.
- 기존 `look{url}` 캡처와 checker의 `node` run_allow는 그대로 둔다. MCP 서버가 없는 설치의 확인 수단이다.
- 서버별 역할 선택 칸을 두지 않는다. 자리 이름이 연결 대상을 정한다.
- serve origin 밖 이동을 Theora가 막지 않는다. 경계는 사용자의 서버 선언이며 §13.5에 그렇게 적는다.

## 4. Task

Task 하나다. 이미지 전달은 checker 연결 없이는 쓰이는 곳이 없고, 서버 프로세스 수명은 무인 checker가 브라우저를 띄우는 순간 필요하며, 콘솔 안내는 런타임 동작을 설명하므로 같은 Task에서 바꾼다. task-mcp의 `task-mcp-run`이 만드는 Task run MCP 수명·호출 자리 위에 얹으므로 그 Task 뒤에 한다.

1. **`check-mcp-run` — checker run이 `{serve}` MCP 서버로 앱을 조작하고 스크린샷을 증거로 본다** (production 약 180줄).
   - 선행: `task-mcp/task-mcp-run`
   - 읽을 것: 이 설계 §0~3, `docs/design/task-mcp.md`, DESIGN §7.2·§7.3, §11의 mcp.json, §12.10, §13.5, §18의 MCP 탭
   - 코드: `core/agent/mcp.go`의 `OpenMCP`·`mcpTransport`·`connect`·`Call`·`Close`·`mcpReason`·`assistantInput`, `core/agent/assistant_run.go`의 `assistantMCP`(`Call` 호출부), `core/gate/gate.go`의 `Start`·`Background`·`startProcess`, task-mcp가 둔 loop의 `mcp__` 호출 자리, `core/agent/look.go`의 `LookRequest`·`lookArguments`·`lookTool`·`pendingLook`, `core/agent/types.go`의 `Spec`, `core/engine/check.go`의 `executeCheck`, `core/engine/check_packet.go`의 `checkLook`·`checkImage`, `core/engine/check_fix.go`의 evidence 전용 `spec.Look`, `core/engine/mcp.go`(task-mcp의 mcp.json 읽기), `core/engine/designer.go`의 `openDesignMCP`, `core/engine/stages.go`의 `agentSpecWith`, `roles/checker/agent.md`, `cmd/theora/console/views.js.d/40-assistant.js`, `core/lang/*/chat.json`
   - 완료 조건: 결과 1~7과 §0 확인 방법의 계약 테스트, TESTS.md의 MCPSession·LandingCheck·GateProcess 문장
   - 리뷰 전 필수 검사: `go test ./core/agent/ -run ^TestMCPSession$ -count=1`, `go test ./core/engine/ -run ^TestLandingCheck$ -count=1`, `go test ./core/gate/ -run ^TestGateProcess$ -count=1` (빌드는 gate 파일의 `go build ./...`가 한다)
   - 변경 허용 경로: `core/agent/mcp.go`, `core/agent/assistant_run.go`, `core/gate/gate.go`, `core/gate/process_test.go`, `docs/core/design/06-gate.md`, `core/agent/loop.go`, `core/agent/look.go`, `core/agent/types.go`, `core/agent/contract_mcp_session_test.go`, `core/engine/mcp.go`, `core/engine/designer.go`, `core/engine/stages.go`, `core/engine/check.go`, `core/engine/check_packet.go`, `core/engine/check_fix.go`, `core/engine/contract_landing_check_test.go`, `core/engine/contracts_test.go`, `roles/checker/agent.md`, `cmd/theora/console/`, `core/lang/`, `docs/core/design/07-agent.md`, `docs/core/design/11-config.md`, `docs/core/design/12-roles.md`, `docs/core/design/13-security.md`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`, `core/policy/tests_test.go`
