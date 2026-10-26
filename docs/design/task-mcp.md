# MCP 읽기 도구를 구현·리뷰 run에서도 쓴다 (task-mcp)

사용자가 mcp.json에 붙인 MCP 서버 중 작업 폴더를 받는 서버를 implementer·reviewer run이 그 run의 worktree로 띄워 읽기 도구를 쓴다. 대표 용도는 LSP를 감싼 MCP 서버(예: mcp-language-server, Serena)의 정의·참조·진단·hover다. 언어 지원은 사용자가 설치한 서버가 맡고 Theora 코드는 언어와 무관하다.

## 0. 결과

사용자 결정(2026-10-26, 운영 세션, 원문):

- "theora는 코드를 만지는 프로그램이잖아. 꼭 지금 언어에 필요치 않다 해서 없어야 한다는건 이상하단 말이지."
- "그냥 유저별로 MCP 깔아서 쓰라고 하면 될것도 같은데"
- "응. MCP를 태스크런까지 넓히자."

배경: `read_file`은 worktree 밖(Go module cache, NuGet 패키지, 엔진 API)을 읽지 못하고, `search`는 텍스트 일치이며, 오류는 전체 빌드로만 본다. LSP는 언어와 무관하게 의존성 정의·정확한 참조·파일 단위 진단을 준다. LSP 클라이언트를 Theora에 넣지 않고, 이미 있는 MCP 클라이언트를 Task run까지 넓힌다.

이 Goal이 끝나면 다음이 성립한다.

1. **작업 폴더 자리.** mcp.json command 서버의 argv와 env 값에 `{worktree}`를 쓸 수 있다. 연결할 때 엔진이 그 자리를 실제 경로로 바꾼다. Task run은 그 run의 worktree, 대화는 그 엔진의 프로젝트 checkout이다. 예: `["mcp-language-server","--workspace","{worktree}","--lsp","gopls"]`.
2. **Task run의 서버.** implementer(lane run 포함)·reviewer(goal review 포함) run은 run을 시작할 때 mcp.json을 새로 읽어 argv나 env에 `{worktree}`가 있는 command 서버만 연결하고 run이 끝나면 닫는다. `{worktree}`가 없는 서버(웹 검색·GitHub 등)와 URL 서버는 Task run에 연결하지 않는다. 그 밖의 역할(Maestro·checker·cause·curator·briefer·retro)은 바뀌지 않는다.
3. **읽기 도구만.** Task run에는 기존 읽기 판정(`mcpReadOnly`: readOnlyHint, 없으면 mcp.json `tools` 선언)이 읽기인 도구만 노출한다. `rename_symbol`·`edit_file` 같은 쓰기 도구는 Theora의 경로 경계(allowed·lane 잠금)를 거치지 않으므로 Task run에 없다. 노출 이름·비밀 가리기·출력 상한·60초 호출 제한은 대화와 같다.
4. **연결 실패.** 연결이나 도구 목록에 실패한 서버는 비밀을 가린 오류를 run의 note로 남기고, run은 그 서버 없이 계속한다. 서버가 하나도 없으면 지금과 같다.
5. **승인 이유 칸.** MCP 도구 schema에 엔진이 더하는 `reason` 속성은 승인 카드에만 쓰이므로 쓰기 도구에만 붙인다. 읽기 도구는 서버 schema 그대로 노출한다(대화 포함).
6. **역할 안내.** implementer·reviewer 계약에 한 줄: `mcp__` 도구가 보이면 사용자가 이 worktree에 붙인 읽기 도구(예: 정의·참조·진단)이며, 파일 변경은 Theora 파일 도구로만 한다.
7. **콘솔.** MCP 탭의 직접 추가에 `읽기 도구`(공백 구분) 칸이 생겨 mcp.json `tools`를 채운다. 안내 글은 대화와 구현·리뷰가 쓴다는 것과 `{worktree}`가 있는 command 서버만 구현·리뷰 run에 붙는다는 것을 말한다.

확인 방법:

- 계약 테스트(`TestMCPSession` 하위): `{worktree}` 치환(argv·env), Task 모드에서 `{worktree}` 없는 서버·URL 서버 제외, 읽기 도구만 노출, 읽기 도구에 `reason` 없음·쓰기 도구에 있음, implementer run이 읽기 도구를 불러 결과를 받고 run 끝에 연결이 닫힘, 연결 실패 note와 run 계속.
- 계약 테스트(`TestConsoleMCP` 하위): 직접 추가의 읽기 도구 칸이 `tools`로 저장된다.
- 착륙 뒤 운영 관찰: mcp-language-server + gopls를 콘솔에서 `{worktree}` 명령과 읽기 도구 `definition references diagnostics hover`로 추가한 뒤, 다음 Theora Task의 implementer run 로그에 `mcp__` 도구 목록과 호출 결과가 보이는지 본다. board-game(C#)은 서버를 정한 뒤 같은 방식으로 본다.

## 1. 부족한 것

- MCP 연결은 대화 한 곳(`openDesignMCP`)만 연다. implementer·reviewer의 `agent.Spec`에는 MCP 세션이 없다(`agentSpecWith`).
- mcp.json argv는 고정값이라 run마다 다른 worktree를 넘길 수 없다(`mcpTransport`).
- `MCPSession`은 연결한 서버의 전체 도구를 노출한다. 쓰기 도구를 빼는 방식이 없다(`openMCP`·`mcpToolEntry`).
- `mcpReason`은 모든 도구 schema에 `reason`을 더한다. 승인 카드가 없는 읽기 도구에도 붙는다.
- `mcp__` 호출을 실행하는 자리는 대화(`assistantMCP`)뿐이다. 다른 역할의 호출은 도구 실행(`executeToolObserved`)에서 모르는 도구로 거부된다.
- mcp.json을 읽어 `agent.MCPServer`로 바꾸는 코드가 `openDesignMCP` 안에 있어 Task run이 같이 쓸 수 없다.
- 콘솔 직접 추가(`consoleMCPInput`, `64-assistant.js`의 `mcp-add`)는 `tools`를 받지 못해 annotations 없는 서버는 모든 도구가 쓰기로 판정된다. 안내 글(`40-assistant.js`)은 대화만 말한다.

## 2. 변경

- **연결 범위(`core/agent/mcp.go`).** `OpenMCP`가 작업 폴더와 Task 모드 여부를 받는다. 작업 폴더로 `{worktree}`를 치환한다. Task 모드는 `{worktree}`가 없는 서버를 연결하지 않고 읽기가 아닌 도구를 세션에 넣지 않는다. 그래서 `Tools`·`Call`은 바뀌지 않고 Task 세션에는 쓰기 도구가 존재하지 않는다. `mcpReason`은 읽기가 아닌 도구에만 적용한다.
- **run 수명(`agent.Run`).** `Spec`에 서버 목록 칸을 둔다. 목록이 있고 `Spec.MCP`가 비어 있으면 `Run`이 `requestFrame` 전에 Task 모드로 열어 `Spec.MCP`에 두고, 실패 서버마다 note를 남기며, `Run` 자신의 defer로 닫는다. `Spec.Close`는 lane 정리(`bindLanes`)가 쓰므로 건드리지 않는다. `agentSpecWith`는 Limits 조회에도 불리므로 목록만 채우고 연결하지 않는다. 도구 목록은 기존 `specTools`가 `Spec.MCP`에서 붙인다. 대화는 지금처럼 엔진이 연 세션을 넘긴다.
- **호출.** 대화 밖 역할의 `mcp__` 호출은 loop의 도구 실행 한 자리에서 `MCPSession.Call`로 보낸다. 세션에 없는 이름은 기존 모르는 도구 거부다. 읽기 도구라 오염·승인 경로는 없다.
- **설정 읽기(`core/engine`).** mcp.json을 `agent.MCPServer` 목록과 잘못된 항목으로 바꾸는 함수 하나를 두고 `openDesignMCP`와 `agentSpecWith`가 같이 쓴다. `agentSpecWith`는 implementer·reviewer에만 서버 목록을 채운다(lane run·goal review도 이 함수를 거친다). 대화는 프로젝트 checkout을 작업 폴더로 넘긴다.
- **역할 계약.** `roles/implementer/agent.md`·`roles/reviewer/agent.md`에 결과 6의 한 줄.
- **콘솔.** `consoleMCPInput`이 직접 추가의 `tools` 문자열을 공백으로 나눠 저장한다. `40-assistant.js`에 칸과 안내 글, `64-assistant.js`의 `mcp-add` 본문과 `34-settings.js`의 폼 필드 목록에 `mcp-tools`. 다섯 언어 파일.
- **DESIGN.** §7.3 대화 도구 단락(Task run 노출·읽기만·`reason`), §7.2 또는 §7.3 run 수명, §11 mcp.json 형식(`{worktree}`), §13.5(Task run 경계), §18 MCP 탭, TESTS.md의 MCPSession·ConsoleMCP 계약 문장.

## 3. 하지 않는 것

- LSP 클라이언트를 Theora에 넣지 않는다. 서버 설치·언어 선택은 사용자 몫이다.
- Task run에 MCP 쓰기 도구를 주지 않는다. 경로 경계를 지키는 쓰기 경로는 Theora 파일 도구 하나다.
- run 사이에 서버를 살려 두거나 worktree 사이에 공유하지 않는다. 필요가 측정되면 그때 정한다.
- 서버별 역할 선택 칸을 새로 두지 않는다. `{worktree}`가 있는 command 서버라는 한 규칙이 Task run 대상이다.
- LSP 서버 프리셋을 두지 않는다. 언어마다 명령이 달라 직접 추가로 넣는다.
- Maestro·checker·cause 등 다른 역할에는 넓히지 않는다.

## 4. Task

Task 하나다. 콘솔 안내는 런타임 동작을 설명하므로 그 동작과 같은 Task에서 바꾼다.

1. **`task-mcp-run` — 구현·리뷰 run이 worktree MCP 읽기 도구를 쓴다** (production 약 140줄).
   - 읽을 것: 이 설계 §0~3, DESIGN §7.2·§7.3, §11의 mcp.json, §13.5, §18의 MCP 탭
   - 코드: `core/agent/mcp.go`의 `OpenMCP`·`openMCP`·`mcpTransport`·`mcpToolEntry`·`mcpReason`·`mcpReadOnly`, `core/agent/loop.go`의 `Run`·`executeCall`, `core/agent/look.go`의 `executeToolObserved`, `core/agent/maestro.go`의 `specTools`, `core/agent/types.go`의 `Spec`, `core/engine/designer.go`의 `openDesignMCP`, `core/engine/stages.go`의 `agentSpecWith`, `core/engine/lanes.go`의 `bindLanes`(`Spec.Close` 소유), `cmd/theora/console_mcp.go`의 `consoleMCPInput`, `cmd/theora/console/views.js.d/40-assistant.js`, `cmd/theora/console/console.js.d/64-assistant.js`의 `mcp-add`, `34-settings.js`의 `settingsFormField`, `core/lang/*/chat.json`
   - 완료 조건: 결과 1~7. `TestMCPSession`에 치환·Task 모드 제외·읽기만·`reason` 위치·run 수명·실패 note 하위 테스트, `TestConsoleMCP`에 직접 추가 `tools` 저장 하위 테스트, TESTS.md의 MCPSession·ConsoleMCP 문장
   - 리뷰 전 필수 검사: `go test ./core/agent/ -run ^TestMCPSession$ -count=1`, `go test ./cmd/theora/ -run ^TestConsoleMCP$ -count=1`, `go build ./...`
   - 변경 허용 경로: `core/agent/mcp.go`, `core/agent/loop.go`, `core/agent/look.go`, `core/agent/types.go`, `core/agent/contract_mcp_session_test.go`, `core/engine/mcp.go`, `core/engine/designer.go`, `core/engine/stages.go`, `cmd/theora/console_mcp.go`, `cmd/theora/console_mcp_contract_test.go`, `cmd/theora/contracts_test.go`, `cmd/theora/console/`, `core/lang/`, `roles/implementer/agent.md`, `roles/reviewer/agent.md`, `docs/core/design/07-agent.md`, `docs/core/design/11-config.md`, `docs/core/design/13-security.md`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`, `core/policy/tests_test.go`
