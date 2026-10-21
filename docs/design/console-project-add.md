# 프로젝트 화면의 +로 프로젝트를 추가한다 (console-project-add)

_revision 2 (2026-10-21): r1 지적 반영 — 보드 `+`를 목록 수신 뒤 다시 판단, 목록 기록 실패 시 새 행 없음(r2 minor: WARN 알림은 남는다)._

## 0. 결과

사용자 요청(2026-10-21, 프로젝트 화면 캡처): 프로젝트 화면 제목 옆 `+`를 눌렀더니 프로젝트 추가가 아니라 Goal 추가가 열린다. "프로젝트의 +는 프로젝트 추가 버튼이 맞아. Goal 추가는 태스크보드에 놓자."

### 0.1 이뤄질 상태

1. **프로젝트 화면의 `+`는 `프로젝트 추가`다.** 누르면 `프로젝트 추가` 대화상자가 열린다. 칸은 `경로`(필수)와 `브랜치`(기본값 `main`) 둘이다. [추가]를 누르면 `POST /project/add`로 `theora project add <path> --branch <branch>`와 같은 절차(DESIGN §10.2)를 밟는다.
   - 성공하면 대화상자가 닫히고 프로젝트 표를 다시 읽는다. §10.2의 add 요약(쓴 파일·`gate:`·`git:`·`commit:`·`목록:` 줄)을 info 알림으로 보인다. 목록이 기록되면(`목록: 기록됨`) 새 행이 보인다. 목록 기록이 실패하면(`목록: WARN …`, CLI처럼 성공 응답) 새 행은 없고 알림의 WARN 줄이 그 이유다. WARN 줄이 있으면 알림은 저절로 닫히지 않는다(기존 `toast`의 `stay`).
   - 실패하면 대화상자는 열린 채 오류 줄에 이유를 보인다. 검증 실패(§10.2에서 모아 출력하는 줄들)는 그 줄을 모두 보인다.
2. **Task 보드의 `+`는 `Goal 추가`다.** 지금 프로젝트 화면에 있는 Goal 추가 대화상자를 그대로 연다. 등록 대상은 지금처럼 콘솔의 운영 프로젝트다. 그래서 보드의 프로젝트 선택이 다른 프로젝트일 때는 `+`를 숨긴다(전체 또는 운영 프로젝트일 때만 보인다). 운영 프로젝트 id는 프로젝트 목록을 받은 뒤에야 알므로, `/tasks?project=<운영 프로젝트>` 직접 진입·새로고침에서도 목록 수신 뒤 이 조건을 다시 판단해 `+`가 보인다.
3. **나머지는 바뀌지 않는다.** 비교 목록의 `비교 만들기`, 프로젝트 상세 목표 탭의 빈 상태 `Goal 추가` 링크(운영 프로젝트에만), Goal 추가 대화상자의 내용·검증, CLI `project add`의 동작·출력.

### 0.2 `POST /project/add` 경계

- 입력 `{path, branch?}`. `branch`를 빼면 `main`이다. 모르는 키·빈 path·빈 branch·절대 경로가 아닌 path는 400이다(브라우저에는 cwd가 없으므로 상대 경로를 받지 않는다).
- 다른 콘솔 쓰기와 같은 쓰기 경계(§18.2 출처 검사, `/execution` 외 쓰기의 외부 project 403)를 적용한다.
- 처리는 CLI와 같은 함수(`projectAddWithGit`)다. 콘솔용 사본 절차를 만들지 않는다. 응답: 성공 200 `{output}`(add 요약 원문). 검증 실패(exit 2)와 이미 추가된 프로젝트는 400, 그 밖의 실패는 500이며 `error`에 출력 줄과 오류를 싣는다.
- 홈 `projects.json` 기록·잠금·경고는 §10.2 그대로다. `/api/projects`가 매 요청 목록을 읽으므로 따로 알릴 것은 없다.

### 0.3 확인

- Task의 리뷰 전 필수 검사가 exit 0이다. 검사는 동작만 본다: 프로젝트 화면 `+`의 접근 이름 `프로젝트 추가`와 대화상자 열기, 보드 `+`의 접근 이름 `Goal 추가`와 운영 프로젝트가 아닌 선택에서 숨김, `/tasks?project=<운영 프로젝트>` 직접 진입에서 목록 수신 뒤 보임, `/project/add`의 성공(설정·목록 기록)·400(검증 실패 줄 포함, 상대 경로, 모르는 키)·외부 출처 거부. CSS·구조·문자열 배치는 검사하지 않는다(DESIGN §3.3).
- 전체 검사는 gate가 한다.
- 착륙 뒤 운영자 확인(필수 검사 아님): 실제 콘솔에서 빈 임시 디렉터리를 프로젝트로 추가해 표에 새 행이 보이고 add 요약 알림이 뜨는지, 보드에서 `+`로 Goal 추가 대화상자가 열리는지 본다.

### 관측 (2026-10-21, origin/main 416707aa)

- `cmd/theora/console/console.js` 223행: `const create=screen==='projects'?['Goal 추가','goal-add']:screen==='compare' && route==='/compare'?['비교 만들기','compare-new']:null;` — 헤더 만들기 버튼이 프로젝트 화면에서 Goal 추가다. 2380행 `goalDialog`, 2517행 `goal-add` 동작, 2548행 `goal-submit` 성공 처리.
- `state.project`(202행)가 보드의 프로젝트 선택이다. `currentProject()`(24행)가 운영 프로젝트 id다.
- 콘솔에는 프로젝트 추가 경로가 없다. CLI는 `cmd/theora/project.go`의 `projectCommand`→`projectAdd`→`projectAddWithGit(ctx, a, cwd, out, inspect)`이며 검증 실패 줄은 `out`에 쓰고 exit 2, 이미 설정이 있으면 exit 1(`이미 추가된 프로젝트`)이다.
- `cmd/theora/console_write.go` 61행 `consoleWritePath`가 쓰기 경로 목록이고 169행 근처가 경로별 분기다. `consoleControl`은 `loginRun`처럼 바꿔 끼울 함수 필드를 둔다(테스트가 실제 Git을 부르지 않게, DESIGN §14).
- DESIGN §18.4(18-console.md 60행)가 만들기를 "프로젝트의 `Goal 추가`와 비교 목록의 `비교 만들기`"로 적는다. §18.11 쓰기 표(285행)에 `/goal/add`가 있고 `/project/add`는 없다.
- 테스트: `console_toolbar_test.mjs` 71행이 프로젝트 화면 만들기의 접근 이름을 `Goal 추가`로 단언한다(`TestConsoleNavigation`의 `navigationBrowser`가 돌린다). `console_write_contract_test.go` 79행 `caseConsoleWritesRejectForeignOrigin`이 쓰기 경로 목록을 돈다(`TestHTTPBoundary`). `project_add_contract_test.go` `TestProjectAdd`가 `inspect` 대역으로 add를 검사한다. TESTS.md 245행 `ProjectAdd` 계약.

## 1. 부족한 것

1. 프로젝트 화면 `+`가 Goal 추가를 연다. 프로젝트 추가 대화상자가 없다.
2. 콘솔에 `/project/add` 쓰기 경로가 없다.
3. Task 보드에 Goal 추가 버튼이 없다.
4. DESIGN §18.4·§18.11과 TESTS.md `ProjectAdd`가 지금 배치를 적는다.

## 2. Task

하나의 Task로 묶는다(production 약 80줄).

### `project-add-button` — 프로젝트 화면 +를 프로젝트 추가로, Goal 추가를 Task 보드로 옮긴다

- 읽을 것: 이 설계 §0, DESIGN §10.2, §18.2, §18.4, §18.11 쓰기 표, §3.3 필요한 테스트, §14(테스트가 실제 Git·홈 목록을 부르지 않는 규칙).
- 할 것:
  - `console_write.go`: `/project/add`를 쓰기 경로에 더하고 §0.2대로 처리한다. `consoleControl`에 add 함수 필드를 두어(기본 `projectAddWithGit`+`inspectProjectGit`) 테스트가 대역을 넣는다.
  - `console.js`: 헤더 만들기를 프로젝트 화면 `['프로젝트 추가','project-add']`, Task 보드 `['Goal 추가','goal-add']`(보드 프로젝트 선택이 비었거나 운영 프로젝트일 때만, 프로젝트 목록 수신 뒤에도 다시 판단 — 지금 최초 `applyRoute()` 때는 `currentProject()`가 비어 있고 목록 수신 뒤에는 `view()`만 부른다)로 바꾼다. `프로젝트 추가` 대화상자는 Goal 추가 대화상자와 같은 모양·포커스 반환·오류 줄 방식이며 성공 처리는 §0.1-1.
  - DESIGN §18.4 만들기 문장, §18.8 프로젝트 문단(필요하면), §18.11 쓰기 표에 `/project/add` 행을 지금 동작으로 쓴다. TESTS.md `ProjectAdd` 계약에 콘솔 경로가 같은 절차임을 더한다.
  - 테스트: `TestProjectAdd`에 콘솔 경로 사례(대역 inspect로 성공·검증 실패 400·상대 경로 400), `caseConsoleWritesRejectForeignOrigin` 경로 목록에 `/project/add`, `console_toolbar_test.mjs`의 만들기 단언을 §0.3의 동작으로 고치고 운영 프로젝트 직접 진입 사례를 더한다.
- 리뷰 전 필수 검사: `go test ./cmd/theora -run '^(TestProjectAdd|TestHTTPBoundary|TestConsoleNavigation)$' -count=1`. 전체 검사는 gate가 한다.
- allowed: `cmd/theora/console_write.go`, `cmd/theora/project.go`, `cmd/theora/console/console.js`, `cmd/theora/console/views.js`, `cmd/theora/console/console.css`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`, `cmd/theora/project_add_contract_test.go`, `cmd/theora/console_write_contract_test.go`, `cmd/theora/console_toolbar_test.mjs`, `cmd/theora/contracts_test.go`.
- touches: `cmd/theora/console_write.go`, `cmd/theora/console/console.js`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`, `cmd/theora/project_add_contract_test.go`, `cmd/theora/console_write_contract_test.go`, `cmd/theora/console_toolbar_test.mjs`.
