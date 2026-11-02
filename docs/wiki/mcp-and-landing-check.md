---
description: MCP 서버 연결 범위(대화·Task run·checker), 읽기 도구 제한, 이미지 증거 전달, 착륙 확인(checker)의 요청·실행·수정 Goal 흐름을 설명한다
---

# MCP 연결과 착륙 확인

MCP 클라이언트는 `core/agent/mcp.go`(`OpenMCP`, `MCPSession`, `MCPServer`, `MCPScope`, `runMCP`)에 있고 SDK `github.com/modelcontextprotocol/go-sdk`는 `core/agent`에서만 import한다. 서버 목록은 홈 `config/mcp.json`(콘솔 MCP 탭 `console_mcp.go`)이고 command 서버의 프로세스는 `gate.StartPipe`로 띄운다. 근거는 DESIGN §7.2·§12.10·§13.5와 `docs/design/task-mcp.md`, `docs/design/check-mcp.md`다.

## 어디에 연결되나

| 실행 | 연결되는 서버 | 노출 도구 |
| --- | --- | --- |
| 설계 대화 | mcp.json 서버 (승인 경계 있음) | 승인 규칙을 따른다 ([[design-chat]]) |
| implementer·reviewer (lane, goal review 포함) | argv나 env에 `{worktree}`가 있는 **command 서버**만. run 시작에 mcp.json을 새로 읽고 run이 끝나면 닫는다 | **읽기 도구만** (`readOnlyHint`, 없으면 mcp.json `tools` 선언) |
| checker | serve가 있을 때 `{serve}`가 있는 command 서버. 이번 serve의 실제 URL origin을 넘긴다 | 전체 도구(승인 없이) |

Task run에 쓰기 도구를 빼는 이유는 `rename_symbol`·`edit_file` 같은 도구가 Theora의 경로 경계(allowed·lane 잠금)를 거치지 않기 때문이다. `{worktree}`는 연결 시 엔진이 실제 경로로 치환한다(Task run은 그 run의 worktree, 대화는 프로젝트 checkout). 대표 용도는 LSP를 감싼 MCP 서버(정의·참조·진단·hover)이며 언어 지원은 사용자가 설치한 서버가 맡고 Theora 코드는 언어와 무관하다. 연결·도구 목록 실패는 비밀을 가린 서버별 note를 남기고 해당 서버 없이 계속한다. 승인 이유용 `reason` 속성은 쓰기 도구에만 붙는다.

## 이미지 증거와 이름 보존

MCP 도구 결과의 이미지는 `Spec.Look` 콜백으로 보내 `look`과 같은 증거 이미지가 된다. 다음 본 응답이 completed로 기록되면 이미지를 `<이름>을 보였다. 다시 보려면 look{evidence}를 부른다`로 바꾼다 (`core/agent/look.go`, 정본 §7.2). 서버가 준 텍스트·오류의 비밀은 가리지만 **엔진이 발급한 증거 이름은 원문으로 유지**한다. 이유는 서버 글과 엔진 소유 식별자를 같은 치환 대상으로 삼으면 환경값과 겹치는 증거 이름이 변조되어 `submit_check`와 재열람이 실패하기 때문이다 ([[review-lessons]]의 L13958.0). 이름이 비밀과 걸치면 텍스트만 가리고, 결과 상한이 이름 중간을 자르면 이름 앞에서 자른다.

## 착륙 확인 (checker)

착륙 확인은 merge 조건이 아니라 **done 뒤의 앱 확인**이다.

1. **요청.** 마지막 Task 완료 저장 직전, `roles.checker` 설정 + 병합 head의 `theora.check.json` + Goal 설계(`goal.Design`)가 모두 있으면 완료 run에 `landing_check_request` note를 Goal당 하나 남긴다 (`core/engine/check.go`의 `requestCheck`, 정의 파싱과 packet은 `check_packet.go`). 조건이 빠지면 INFO `landing check: none <goal> <checker off|no design|no definition>`을 남긴다.
2. **정의** (`theora.check.json`, 이 저장소에도 있다): `run_allow`(checker가 쓸 argv 접두), 선택 `serve{argv,url}`(`{port}` 치환), 선택 `timeout`. 신뢰하는 저장소의 실행 정의이지 OS sandbox가 아니다.
3. **실행.** 보조 worker가 `.theora/worktrees/check`를 main head에 만들고 serve를 띄워 HTTP 응답을 받은 뒤에만 checker를 부른다. 정의 오류·serve 실패·응답 전 종료·timeout은 checker 없이 `앱 시작` fail 항목이 된다. checker는 `look`(path는 worktree/`{tmp}`, url은 이번 serve와 같은 origin만)과 MCP로 앱을 조작하며 `submit_check{items}`(0–20개, result `pass|fail|manual`, reason, evidence 이름)로 끝낸다. 직접 얻은 증거 없이 pass라 하지 않고, 임시 환경에서 재현할 수 없는 항목은 `manual`이다.
4. **증거.** `.theora/evidence/<goal>/check-<run>/`에 이미지·serve.log·report.md를 남긴다.
5. **결과는 기록으로만 남는다.** checker run의 결과(`checkResult`의 항목들)는 run 행과 위 증거 디렉터리의 `report.md`에 있다. fail 항목이 있어도 확인 수정 Goal이나 Task를 자동으로 등록하지 않고(`Store.AddCheckFix`·`check_fix.go`는 현재 코드에 없다), 받은편지함 행이나 푸시 사건도 만들지 않는다 (`cmd/theora/console_inbox.go`의 `consoleActionInbox`와 `console_snapshot.go`의 받은편지함 원천에 착륙 확인이 없고, 푸시 원천에도 없다, [[push-notifications]]). 결과를 소비하는 다른 코드 경로는 찾지 못했다. 요청 재시도는 `PendingChecks`가 정한다: 성공한 run이 있으면 끝이고, interrupted가 아닌 실패가 두 번이면 더 시작하지 않는다 (`core/store/check.go`의 `pendingChecksSQL`).

check-mcp 설계(`docs/design/check-mcp.md`)의 의도는 checker가 임시 CDP 스크립트 대신 사용자가 mcp.json에 붙인 브라우저 조작 MCP(기준: Playwright MCP)로 화면을 보며 단계적으로 확인하게 하는 것이다. 브라우저 조작 자체는 사용자가 설치한 MCP 서버가 맡고 Theora는 연결 범위와 이미지 전달만 넓힌다. 실제 Playwright MCP로 착륙 확인이 성공했는지는 이 위키가 확인하지 못했다.
