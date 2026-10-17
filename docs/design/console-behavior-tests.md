# 콘솔 테스트가 소스 글자 대신 화면 동작을 확인한다 (console-behavior-tests)

콘솔 Go 테스트가 제공 정적 파일(`console.js`·`views.js`·`design.js`·`console.css`·`index.html` 등)에 특정 글자가 있는지 단언하는 것을 없앤다. 같은 동작을 이미 Node(`*_test.mjs`)·헤드리스 Edge 테스트가 확인하면 지우고, 아무도 확인하지 않으면 그 동작 검사를 기존 fixture로 옮긴다. 금지·보안 확인(외부 주소 없음, 특정 API를 쓰지 않음 등)만 글자 검사로 남긴다. 그러면 콘솔 코드를 고칠 때 변수 이름·마크업 모양이 바뀌었다는 이유로 테스트가 깨지지 않는다.

이 파일이 이 Goal의 설계 정본이다. 구조 변경으로 낡은 테스트와 그 밖의 중복은 짝 Goal `test-prune`이 다룬다.

## 0. 결과

**관측 (설계 세션, 2026-10-17, main 0986a5d1).**
- G-200 screen-push의 `fast-board-read` Task가 `state.usage`를 지역 값 `by`로 바꾸자 소스 글자를 단언하는 테스트 세 곳(`console_view_test.go:279`, `console_tidy_test.go:76`, `console_mockup_test.go:88`)이 차례로 깨져 `needs_input`이 세 번 났다. 동작은 바뀌지 않았다.
- `cmd/theora/*_test.go` 가운데 콘솔 소스 글자를 읽는 Test 함수가 148개, 약 4,700줄이다(`servedConsoleText(…"/static/…")`, `requireConsoleText`, `requireConsoleSequence`, `consoleTextSection`, `consoleScriptRange`, `mustConsoleAsset`, `consoleFiles.ReadFile`, `os.ReadFile("console/…")`와 파일별 helper).
- 이 방식은 2026-10-08 "Node.js를 쓰지 않는다"는 결정 때 JS 검사 대용으로 시작했고, 그 문장이 §17.21·§17.24~§17.26·§17.29·§17.31·§17.33·§17.34·§17.38 Task 문단에 복사됐다. 사용자가 문자열 테스트를 정한 적은 없다. 2026-10-15부터 저장소는 Node fixture 13개(`cmd/theora/*_test.mjs`, Go 테스트가 `consoleModuleDir`로 띄움)와 헤드리스 Edge 검사(`TestConsoleStandard` + `console_standard_check.js`, `TestConsoleShellDOM`, `console_table_test.mjs`·`console_execution_test.mjs`)를 실제로 쓴다. 둘 다 node·브라우저가 없으면 skip이 아니라 실패한다.
- 단언 묶음을 하나씩 대조한 결과(조사 메모 A1~A4, 덮는 fixture 줄을 직접 읽어 확인): 이미 덮였거나(a) 구현 모양뿐인(d) 단언이 대부분이고, 동작인데 아무 fixture도 보지 않는 것(b) 약 120건, 남길 금지·보안 검사(c) 15건이다. Task별 목록은 §4다. 지울 Go 테스트 줄은 약 2,500줄, 옮겨 붙일 동작 검사는 약 660줄로 추정한다.
- 소스 글자 단언 자체는 실행 시간이 거의 없다. 이 Goal의 이득은 gate 시간보다 깨지기 쉬운 테스트를 없애는 데 있다. 옮기는 검사는 이미 도는 fixture에 붙으므로 새 프로세스·브라우저 기동은 늘지 않는다.

**사용자 결정 (2026-10-17, 운영 세션 전달).** 콘솔 테스트의 소스 문자열 단언을 정리하는 Goal을 만든다. 가장 단순한 방식 먼저.

**결과.**
1. §4 목록의 `지움` 함수가 없고 `줄임` 함수는 소스 글자 부분 없이 HTTP·store·설정 파일 검사만 남는다.
2. §4의 `옮김` 동작은 각각 적힌 fixture(Node `.mjs`, design harness, `console_standard_check.js`)가 실제 화면 모듈을 실행해 확인한다. 지금 코드의 동작을 고정한다(§4에 "DESIGN 불일치"로 적은 곳도 지금 코드 기준).
3. 소스 글자를 읽는 Go 검사는 §4의 `남김(c)` 금지·보안 검사(약 15건)와, 소스를 그대로 실행하려고 읽는 harness뿐이다. `requireConsoleText`·`requireConsoleSequence`는 없다. `consoleTextSection`·`consoleScriptRange`는 남은 harness가 쓰지 않으면 없다.
4. `consoleModuleDir`의 이미 아무것도 바꾸지 않는 fixture 치환 두 곳(project_route `const V=await import(views);`·`{V,D:`, toolbar 라벨 배열)이 없다.
5. DESIGN §17.11 끝 확인 문단이 콘솔 동작은 Node fixture·헤드리스 Edge로 검사하고 소스 글자 검사는 금지·보안 확인에만 쓴다고 적는다. §17.21·§17.25·§17.26·§17.29·§17.31·§17.33·§17.34·§17.38의 "Node 기반 브라우저 테스트는 쓰지 않는다 / 정적 자원 문자열로 단언한다" 문장은 당시 결정이었다고 고친다.

**범위 밖.**
- 소스를 잘라 붙이거나 import·`return {draw};`를 바꿔 실행하는 harness(`designModelScript`, `designQueuePage`, `designStreamScript`, `console_usage_panel_test.mjs`의 `section()`, `console_project_route_test.mjs`의 import 치환, `TestConsoleStandard`의 index/css 치환). 고치려면 화면 모듈의 export·import 경로를 바꿔야 한다. 이 Goal에서 옮김 대상이 된 곳(compose 구역 실행, `consoleScriptRange` 실행)만 사라진다.
- `.mjs` 안의 소스 글자 단언(`console_graph_test.mjs:128`, `console_panel_head_test.mjs:40-43`, `console_toast_test.mjs:152-158`).
- §4 "DESIGN 불일치" 문장(17-19-3.2 로그 section 순서, 17-11/17-31 debounce 300 ms vs 코드 500 ms, 17-26 release 칩, 17-25 compose 줄, toggle-in-place §2, until-icon 문자, design-chat-ui:77 입력 배치)의 문서 정리. 테스트는 지금 코드를 고정하고, 문서 정리는 운영 세션이 따로 판단한다.
- `console.js`의 도달하지 않는 `readGoalTasks`/`goalRows` 경로 삭제(G-200 screen-push가 console.js를 바꾸는 중이라 뒤로 미룬다).
- 짝 Goal `test-prune`의 테스트(콘솔 파일 가운데 `console_done_test.go`·`console_project_route_test.go`는 그쪽이 고친다).

**확인 방법.** 각 Task 완료 조건, Task gate exit 0, goal-review. 착륙 뒤 운영 세션이 `git grep -nE 'requireConsoleText|requireConsoleSequence' -- cmd/theora`가 0줄이고 콘솔 소스를 읽는 Go 테스트가 §4 `남김(c)` 목록과 harness뿐인지 본다.

## 1. 부족한 것

1. 소스 글자 단언이 동작이 아니라 구현 모양(지역 변수 이름, 함수 경계 문자열, 마크업·CSS 값)을 고정해, 동작이 같은 리팩터도 깨뜨린다.
2. 같은 동작을 Node·Edge fixture가 이미 보는데 글자 단언이 따로 또 있다(a).
3. 일부 동작(b)은 글자 단언만 지키고 있어, 그냥 지우면 보호가 사라진다.
4. DESIGN의 옛 Task 문단이 "정적 자원 문자열로 단언한다"를 규칙처럼 남겨, 새 설계가 다시 복사한다.

## 2. Task

공통 규칙(모든 Task):
- 각 Task는 자기 파일 목록(§4의 해당 절)만 정리한다. 받는 fixture(`console_standard_check.js`, `*_test.mjs`, design harness Go 파일)에는 옮김 검사만 더한다. 화면 모듈(`cmd/theora/console/*`)은 고치지 않는다. 옮김 검사를 쓰다 화면 결함을 찾으면 고치지 말고 summary에 적는다.
- `지움`은 그 함수의 소스 글자 부분이 모두 a/d이거나 옮김이 끝난 뒤에만 지운다. a 근거로 적힌 fixture 줄을 열어 같은 동작(같은 조건·같은 입력 경로)을 실제로 보는지 하나씩 확인하고, 다르면 그 항목을 옮김으로 바꿔 처리한다. 설계 리뷰 표본 25건 중 6건이 근처만 보는 근거였으므로 이 확인을 생략하지 않는다. 옮김으로 바꾼 항목은 summary에 적는다. escape·XSS를 지키던 단언은 동작 검사가 생기기 전까지 지우지 않는다.
- **보안·접근성 단언 전수 규칙.** §4가 a/d로 적었어도 이 규칙이 우선한다. 각 Task는 자기 파일에서 `git grep -nE 'esc\(|escape|javascript:|data:|noopener|encodeURIComponent|role=|aria-' -- <자기 파일>`에 걸리는 소스 글자 단언을 모두 찾는다. escape·URL 제한(`javascript:`·`data:` 거부, http(s)만 허용, `noopener`)은 그 값이 나가는 같은 출력 경로에 HTML·따옴표·`javascript:` 링크를 넣어 글자 그대로 보이고 추가 요소·속성·링크가 생기지 않는지 보는 동작 검사로 옮기거나, 출력 경로를 fixture로 띄울 수 없으면 남김(c)로 둔다. ARIA 역할·상태·연결(`role`, `aria-haspopup`·`aria-expanded`·`aria-pressed`·`aria-selected`·`aria-describedby`·`aria-label`·`aria-roledescription`)은 실제 화면 모듈이 그린 DOM에서 그 속성과 연결 대상을 보는 검사로 옮긴다(직접 만든 노드는 근거가 아니다). 다른 필드·다른 경로의 검사는 근거가 아니다. 이 단언 목록과 각 처리(옮긴 fixture 줄 또는 남김)를 summary에 표로 남긴다.
- 테스트를 지울 때 그 테스트가 지키던 요구가 DESIGN에 남아 있으면 §4 근거의 fixture가 지키거나 옮김 검사가 지킨다. 둘 다 아니면 지우지 않고 summary에 적는다.
- 옮김 검사는 화면 모듈을 실행한 결과(DOM·요청·저장값·computed style)를 본다. 소스 글자를 읽어 단언하지 않는다.
- 받는 fixture마다 이 Task가 더한 검사 하나 이상을 골라, 그 동작을 만드는 화면 모듈의 한 줄을 잠시 바꾸거나 지워 fixture가 실패하는 것을 보고 되돌린다. 바꾼 줄과 실패 출력 첫 줄을 summary에 적는다(화면 모듈 변경은 커밋하지 않는다).
- 새 테스트·함수 이름은 `core/policy/source_test.go` 금지어를 쓰지 않는다.
- fixture를 띄우는 Go 테스트: acct=`TestConsoleAccountTable`(console_credits_test.go), cols=`TestConsoleTableColumns`, tool=`TestConsolePageToolbar`, table=`TestConsoleProjectBoardDOM`(console_table_test.go), menu=`TestConsoleEngineMenuJS`, graph·gi·route=`TestConsoleProjectViews`, head=`TestConsolePanelHead`, restart=`TestConsoleRestartJS`, toast=`TestConsoleToastJS`, usage=`TestConsoleUsagePanelJS`, exec=console_execution_test.go, std=`TestConsoleStandard`, shellDOM=`TestConsoleShellDOM`.
- 전체 검사는 gate가 한다. implementer는 고친 파일의 테스트와 받는 fixture를 띄우는 Go 테스트만 `go test ./cmd/theora -run '<이름들>' -count=1`로 돌린다(`TestConsoleStandard`, `TestConsoleShellDOM`은 Edge를 띄우므로 바꾼 경우에만).
- 지운 함수만 쓰던 helper·import는 같이 지운다. 여러 Task가 쓰는 공용 helper(`console_view_test.go`·`console_shell_test.go`·`console_log_join_test.go`의 것)는 `source-text-cleanup` Task가 지운다.

### design-chat-tests — 설계 채팅 테스트의 소스 글자 단언을 동작 검사로 바꾼다

파일(§4.1): `console_design_choice_ui_test.go`, `console_design_compose_test.go`, `console_design_controls_test.go`, `console_design_first_send_test.go`, `console_design_input_test.go`, `console_design_metadata_test.go`, `console_design_models_test.go`, `console_design_queue_ui_test.go`, `console_design_reading_test.go`, `console_design_stream_ui_test.go`, `console_design_terminal_ui_test.go`, `console_design_test.go`, `console_restart_test.go`.
추가: `console_design_test.go`의 `TestConsoleDesignConfirmedRegister` 하위 사례 셋(duplicate·missing dependency·issue unavailable)은 결과·단언이 같으므로 하나(duplicate)로 줄인다(558fbdc1 뒤 등록 확인 문구는 보통 메시지).
받는 곳: design harness(`designQueuePage`·`designStreamScript`·`designModelScript`가 있는 Go 파일), `console_restart_test.mjs`, `console_standard_check.js`의 design 검사, `console_toolbar_test.mjs` 한 줄. 옮김 약 175줄.
읽을 것: 본 설계 §0·§2 공통·§4.1, `docs/design/design-chat-ui.md`·`chat-compose.md`·`chat-input-stability.md`(§4.1이 가리키는 줄), 위 파일들.
완료 조건: §4.1의 지움·줄임·옮김·남김이 반영됐다. `TestConsoleDesign*`, `TestConsoleRestartJS`, `TestConsoleStandard`가 통과한다. 공통 규칙의 실패 확인 원문이 summary에 있다.
변경 허용 경로: `cmd/theora/console_design_choice_ui_test.go`, `cmd/theora/console_design_compose_test.go`, `cmd/theora/console_design_controls_test.go`, `cmd/theora/console_design_first_send_test.go`, `cmd/theora/console_design_input_test.go`, `cmd/theora/console_design_metadata_test.go`, `cmd/theora/console_design_models_test.go`, `cmd/theora/console_design_queue_ui_test.go`, `cmd/theora/console_design_reading_test.go`, `cmd/theora/console_design_stream_ui_test.go`, `cmd/theora/console_design_terminal_ui_test.go`, `cmd/theora/console_design_test.go`, `cmd/theora/console_restart_test.go`, `cmd/theora/console_restart_test.mjs`, `cmd/theora/console_toolbar_test.mjs`, `cmd/theora/console_standard_check.js`.
touches: `cmd/theora/console_design_compose_test.go`, `cmd/theora/console_design_controls_test.go`, `cmd/theora/console_design_test.go`, `cmd/theora/console_design_reading_test.go`, `cmd/theora/console_design_stream_ui_test.go`, `cmd/theora/console_standard_check.js`. deps: `screen-push/goal-review`, `console-standard/goal-review`.
brief — 왜: 설계 채팅 테스트 다수가 design.js 글자·구역을 고정해 동작이 같은 리팩터에도 깨진다. 무엇을: 덮인 단언을 지우고, 진행 패널·첨부 한도·초안 토글처럼 아무도 보지 않는 동작은 design harness·restart·Edge 검사로 옮긴다. 어떻게: §4.1 목록을 따르고, 받는 fixture마다 화면 모듈 한 줄을 잠시 깨뜨려 실패를 확인한다.

### settings-tests — 설정·계정 테스트의 소스 글자 단언을 동작 검사로 바꾼다

파일(§4.2): `console_babysitter_test.go`, `console_credits_test.go`, `console_curator_test.go`, `console_data_test.go`, `console_designer_role_test.go`, `console_judge_test.go`, `console_model_items_test.go`, `console_models_test.go`, `console_nav_roles_test.go`, `console_picker_test.go`, `console_provider_key_test.go`, `console_select_test.go`, `console_settings_test.go`, `console_view_test.go`, `console_write_test.go`, `console_mockup_test.go`, `console_tidy_test.go`.
추가: `console_view_test.go:150-151`의 `t.Run("add-account", TestConsoleProviderConnectAddsAccount)`(최상위가 따로 돈다)와 `console_babysitter_test.go`의 `TestProjectAddBabysitterOff`(원래 없던 키의 부재 검사, 키 무시는 core/config `TestBabysitterKeyIgnored`가 지킨다)를 지운다.
받는 곳: `console_account_table_test.mjs`(대부분), `console_standard_check.js`의 settings 검사, `console_usage_panel_test.mjs`, `console_engine_menu_test.mjs`, `console_toast_test.mjs`, `console_toolbar_test.mjs`, `console_panel_head_test.mjs`. 옮김 약 190줄.
읽을 것: 본 설계 §0·§2 공통·§4.2, DESIGN §17.11 설정 항목(`docs/core/design/17-11-console.md:85-95`), §17.31(`17-31-settings-select.md`), §17.34(`17-34-role-picker.md`), 위 파일들.
완료 조건: §4.2가 반영됐다. 바꾼 파일의 테스트, `TestConsoleAccountTable`, `TestConsoleStandard`가 통과한다. 공통 규칙의 실패 확인 원문이 summary에 있다. 공용 helper 정의(`servedConsoleText`·`requireConsoleText`·`requireConsoleSequence`·`consoleTextSection`)는 이 Task에서 지우지 않는다.
변경 허용 경로: `cmd/theora/console_babysitter_test.go`, `cmd/theora/console_credits_test.go`, `cmd/theora/console_curator_test.go`, `cmd/theora/console_data_test.go`, `cmd/theora/console_designer_role_test.go`, `cmd/theora/console_judge_test.go`, `cmd/theora/console_model_items_test.go`, `cmd/theora/console_models_test.go`, `cmd/theora/console_nav_roles_test.go`, `cmd/theora/console_picker_test.go`, `cmd/theora/console_provider_key_test.go`, `cmd/theora/console_select_test.go`, `cmd/theora/console_settings_test.go`, `cmd/theora/console_view_test.go`, `cmd/theora/console_write_test.go`, `cmd/theora/console_mockup_test.go`, `cmd/theora/console_tidy_test.go`, `cmd/theora/console_account_table_test.mjs`, `cmd/theora/console_usage_panel_test.mjs`, `cmd/theora/console_engine_menu_test.mjs`, `cmd/theora/console_toast_test.mjs`, `cmd/theora/console_toolbar_test.mjs`, `cmd/theora/console_panel_head_test.mjs`, `cmd/theora/console_standard_check.js`.
touches: `cmd/theora/console_picker_test.go`, `cmd/theora/console_select_test.go`, `cmd/theora/console_tidy_test.go`, `cmd/theora/console_view_test.go`, `cmd/theora/console_account_table_test.mjs`, `cmd/theora/console_standard_check.js`. deps: `screen-push/goal-review`, `console-standard/goal-review`.
brief — 왜: 설정 화면 테스트가 views.js·console.js의 함수 본문 글자를 고정해, `state.usage` 같은 지역 이름 변경에도 깨진다. 무엇을: 덮인 단언을 지우고 모델 메뉴·fast·창 크기·사용 모델·역할 drag 같은 동작은 account_table fixture와 Edge 설정 검사로 옮긴다. 어떻게: §4.2 목록을 따르고 받는 fixture마다 실패를 한 번 확인한다.

### board-detail-tests — 보드·상세·로그·받은편지함 테스트의 소스 글자 단언을 동작 검사로 바꾼다

파일(§4.3): `console_board_test.go`, `console_board_views_test.go`, `console_compare_test.go`, `console_detail_tabs_test.go`, `console_graph_route_test.go`, `console_inbox_test.go`, `console_inbox_dismiss_test.go`, `console_log_gate_test.go`, `console_log_join_test.go`, `console_log_test.go`, `console_retro_test.go`, `console_snapshot_test.go`, `console_structure_test.go`, `cross_goal_test.go`, `issue_close_test.go`, `issue_wait_test.go`, `judge_usage_test.go`.
추가: `cross_goal_test.go:93-94`의 `t.Run("add-unregistered", TestGoalAddUnregisteredDependencyExit2)`(최상위가 따로 돈다)를 지운다.
받는 곳: `console_project_route_test.mjs`(대부분, `/api/log` stub 확장 포함), `console_board_columns_test.mjs`, `console_toolbar_test.mjs`, `console_graph_test.mjs`, `console_usage_panel_test.mjs`(`V.md` 적대 입력), `console_panel_head_test.mjs`, `console_engine_menu_test.mjs`, `console_toast_test.mjs`, `console_standard_check.js`의 detail·graph·inbox 검사와 `console_standard_test.go`의 `standardRuns` fixture. 옮김 약 215줄.
읽을 것: 본 설계 §0·§2 공통·§4.3, DESIGN §17.11 상세·로그 항목(`17-11-console.md:50-60`), §17.33(`17-33-log-model.md`), §17.47(`17-47-cross-goal-deps.md:22`), `docs/design/console-detail-tabs.md`, `goal-waits-view.md`, `compare-console.md`, `inbox-design-chat.md`, 위 파일들.
완료 조건: §4.3이 반영됐다. `consoleScriptRange`로 console.js를 잘라 실행하던 검사(`console_inbox_test.go`, `console_log_gate_test.go`, `console_log_join_test.go`, `console_log_test.go`)가 route fixture 검사로 바뀌어 `consoleScriptRange` 호출이 없다. Markdown escape 옮김 검사가 `<script>`·`javascript:` 링크·제어 문자 입력을 실제 `V.md`로 넣어 확인한다. 바꾼 파일의 테스트, `TestConsoleProjectViews`, `TestConsoleTable*`, `TestConsoleStandard`가 통과한다. 공통 규칙의 실패 확인 원문이 summary에 있다.
변경 허용 경로: `cmd/theora/console_board_test.go`, `cmd/theora/console_board_views_test.go`, `cmd/theora/console_compare_test.go`, `cmd/theora/console_detail_tabs_test.go`, `cmd/theora/console_graph_route_test.go`, `cmd/theora/console_inbox_test.go`, `cmd/theora/console_inbox_dismiss_test.go`, `cmd/theora/console_log_gate_test.go`, `cmd/theora/console_log_join_test.go`, `cmd/theora/console_log_test.go`, `cmd/theora/console_retro_test.go`, `cmd/theora/console_snapshot_test.go`, `cmd/theora/console_structure_test.go`, `cmd/theora/cross_goal_test.go`, `cmd/theora/issue_close_test.go`, `cmd/theora/issue_wait_test.go`, `cmd/theora/judge_usage_test.go`, `cmd/theora/console_project_route_test.mjs`, `cmd/theora/console_board_columns_test.mjs`, `cmd/theora/console_toolbar_test.mjs`, `cmd/theora/console_graph_test.mjs`, `cmd/theora/console_usage_panel_test.mjs`, `cmd/theora/console_panel_head_test.mjs`, `cmd/theora/console_engine_menu_test.mjs`, `cmd/theora/console_toast_test.mjs`, `cmd/theora/console_standard_check.js`, `cmd/theora/console_standard_test.go`.
touches: `cmd/theora/console_board_views_test.go`, `cmd/theora/console_detail_tabs_test.go`, `cmd/theora/console_log_join_test.go`, `cmd/theora/console_inbox_test.go`, `cmd/theora/console_project_route_test.mjs`, `cmd/theora/console_standard_check.js`. deps: `screen-push/goal-review`, `console-standard/goal-review`.
brief — 왜: 로그·상세·보드 테스트가 console.js를 글자 구간으로 잘라 실행하거나 함수 본문을 고정해, screen-push 같은 화면 변경마다 깨진다. 무엇을: 덮인 단언을 지우고 로그 짝짓기·상세 탭·인박스·비교 보고서 같은 동작은 route fixture와 Edge 검사로 옮긴다. 어떻게: §4.3 목록을 따르고 받는 fixture마다 실패를 한 번 확인한다.

### shell-nav-tests — 화면 틀·이동·실행 제어 테스트의 소스 글자 단언을 동작 검사로 바꾼다

파일(§4.4): `console_css_test.go`, `console_flat_edges_test.go`, `console_nav_test.go`, `console_pages_test.go`, `console_polish_test.go`, `console_run_control_test.go`, `console_selected_test.go`, `console_shell_test.go`, `console_standard_test.go`, `console_table_test.go`, `console_test.go`, `console_toggle_place_test.go`, `console_until_icon_test.go`, `manual_reload_test.go`, `ui_test.go`.
추가: `consoleModuleDir`(console_table_test.go)의 아무것도 바꾸지 않는 fixture 치환 두 곳(project_route `const V=await import(views);`·`{V,D:`, toolbar 라벨 배열)을 지운다. views.js의 `'./table.js'` 치환은 `console_usage_panel_test.mjs`가 기대므로 둔다.
받는 곳: `console_toolbar_test.mjs`, `console_toast_test.mjs`, `console_engine_menu_test.mjs`, `console_board_columns_test.mjs`, `console_project_route_test.mjs`, `console_account_table_test.mjs`, `TestConsoleShellDOM` 스크립트, `console_standard_check.js`. 옮김 약 75줄.
읽을 것: 본 설계 §0·§2 공통·§4.4, `docs/design/console-nav-fast.md` §2~§4, DESIGN §17.25(`17-25-console-defects.md:9`), `docs/design/run-control.md:21`, `until-icon.md`, 위 파일들.
완료 조건: §4.4가 반영됐다. 계약 0 화면 동작(heldRun 힌트, 600 ms 길게 누르기, until 범위 띠)은 계약 0이 살아 있는 경로이므로 옮김으로 남는다. `console_selected_test.go`·`console_toggle_place_test.go`·`console_until_icon_test.go`·`console_flat_edges_test.go`는 파일째 없다(남김이 없으면). 바꾼 파일의 테스트, `TestConsoleShellDOM`, `TestConsoleStandard`, `TestConsoleTable*`가 통과한다. 공통 규칙의 실패 확인 원문이 summary에 있다.
변경 허용 경로: `cmd/theora/console_css_test.go`, `cmd/theora/console_flat_edges_test.go`, `cmd/theora/console_nav_test.go`, `cmd/theora/console_pages_test.go`, `cmd/theora/console_polish_test.go`, `cmd/theora/console_run_control_test.go`, `cmd/theora/console_selected_test.go`, `cmd/theora/console_shell_test.go`, `cmd/theora/console_standard_test.go`, `cmd/theora/console_table_test.go`, `cmd/theora/console_test.go`, `cmd/theora/console_toggle_place_test.go`, `cmd/theora/console_until_icon_test.go`, `cmd/theora/manual_reload_test.go`, `cmd/theora/ui_test.go`, `cmd/theora/console_toolbar_test.mjs`, `cmd/theora/console_toast_test.mjs`, `cmd/theora/console_engine_menu_test.mjs`, `cmd/theora/console_board_columns_test.mjs`, `cmd/theora/console_project_route_test.mjs`, `cmd/theora/console_account_table_test.mjs`, `cmd/theora/console_standard_check.js`.
touches: `cmd/theora/console_nav_test.go`, `cmd/theora/console_polish_test.go`, `cmd/theora/console_run_control_test.go`, `cmd/theora/console_table_test.go`, `cmd/theora/console_standard_check.js`. deps: `screen-push/goal-review`, `console-standard/goal-review`, `tick-free-engine/goal-review`(G-201이 manual_reload_test.go를 고친다).
brief — 왜: 화면 이동·틀·실행 제어 테스트가 console.js 구간과 CSS 값을 고정하고, `consoleModuleDir`에는 이미 효과 없는 치환이 남아 있다. 무엇을: 덮인 단언과 죽은 치환을 지우고 수정키 링크·설정 재조회·길게 누르기 같은 동작은 toolbar·toast·route fixture와 Edge 검사로 옮긴다. 어떻게: §4.4 목록을 따르고 받는 fixture마다 실패를 한 번 확인한다.

### source-text-cleanup — 남은 소스 글자 helper를 지우고 DESIGN의 검사 규칙을 바로잡는다

읽을 것: 본 설계 §0·§2 공통, `cmd/theora/console_view_test.go`(`servedConsoleText`·`requireConsoleText`·`consoleTextSection`·`requireConsoleSequence`), `console_shell_test.go`(`readConsoleAsset`·`mustConsoleAsset`), `console_log_join_test.go`(`consoleScriptRange`), `docs/core/design/17-11-console.md:269`, §0 결과 5의 각 문장.
구현:
- 앞 네 Task 뒤 `requireConsoleText`·`requireConsoleSequence` 호출이 없으면 정의를 지운다. 남은 호출이 있으면 그것이 §4 `남김(c)`인지 보고, 금지 검사면 `strings.Contains` 부정으로 바꾸고, 아니면 그 줄을 지운 Task의 몫이 남은 것이므로 §4대로 처리한다.
- `consoleTextSection`·`consoleScriptRange`는 호출이 없으면 지운다(harness가 쓰면 둔다).
- `servedConsoleText`의 주석("They do not execute JavaScript; browser rendering is an operational check")을 지금 쓰임(라우트 응답 읽기)에 맞게 한 줄로 고친다.
- DESIGN §17.11 끝 확인 문단(17-11-console.md:269)의 "브라우저 동작은 Go 테스트가 보지 못한다"를 다음 뜻으로 바꾼다: 콘솔 화면 동작은 `cmd/theora/*_test.mjs`(Node, 작은 DOM)와 헤드리스 Edge(`TestConsoleStandard`·`TestConsoleShellDOM`·`console_table_test.mjs`)가 검사한다. 제공 정적 파일의 글자를 단언하는 Go 검사는 금지·보안 확인(외부 주소, 금지 API, CSP)에만 쓴다. 운영 세션의 실제 화면 확인 문장은 둔다.
- §17.21·§17.25·§17.26·§17.29·§17.31·§17.33·§17.34·§17.38의 "Node 기반 브라우저 테스트는 쓰지 않는다 (2026-10-08 사용자 결정)"·"JS 실행 테스트(Node·브라우저)는 쓰지 않는다"·"…정적 자원 문자열(내용)로 단언한다"·"JS·CSS는 Go 테스트가 제공 파일의 문자열을 단언한다" 문장을 "당시에는 …했다 (2026-10-08 결정, 지금 검사 방식은 §17.11 끝 문단)" 꼴로 고친다(§17.24는 이미 "당시"라서 뒤 괄호만 더한다). 다른 문장은 바꾸지 않는다.
완료 조건:
- `git grep -nE 'requireConsoleText|requireConsoleSequence' -- cmd/theora`가 0줄이다.
- `git grep -nE 'consoleTextSection|consoleScriptRange' -- cmd/theora`의 남은 줄이 정의와 harness 호출뿐이다(summary에 목록).
- `git grep -n 'Node 기반 브라우저 테스트는 쓰지 않는다' -- docs/core/design`이 0줄이다.
- implementer는 `go vet ./cmd/theora`와 바꾼 파일의 테스트만 돌린다.
변경 허용 경로: `cmd/theora/console_view_test.go`, `cmd/theora/console_shell_test.go`, `cmd/theora/console_log_join_test.go`, `cmd/theora/console_`(남은 호출이 있는 콘솔 테스트 파일, G-193과 같은 접두 표기), `docs/core/design/17-11-console.md`, `docs/core/design/17-21-release-progress.md`, `docs/core/design/17-24-console-layout.md`, `docs/core/design/17-25-console-defects.md`, `docs/core/design/17-26-console-cleanup.md`, `docs/core/design/17-29-tool-log.md`, `docs/core/design/17-31-settings-select.md`, `docs/core/design/17-33-log-model.md`, `docs/core/design/17-34-role-picker.md`, `docs/core/design/17-38-merge-log.md`.
touches: `cmd/theora/console_view_test.go`, `docs/core/design/17-11-console.md`. deps: `design-chat-tests`, `settings-tests`, `board-detail-tests`, `shell-nav-tests`.
brief — 왜: 문자열 단언 helper와 "Node 테스트를 쓰지 않는다"는 옛 문장이 남으면 다음 설계·구현이 같은 방식을 다시 쓴다. 무엇을: 쓰이지 않게 된 helper를 지우고 DESIGN에 지금 검사 방식을 한 문단으로 적으며 옛 문장을 당시 결정으로 고친다. 어떻게: grep으로 호출 0을 확인하고 문장 단위로 고친다.

## 3. 설계 리뷰 네 질문

1. 엔진 밖 행위자: 사람이 보는 화면과 API는 바뀌지 않는다(테스트·DESIGN 문장만). 운영 세션의 착륙 뒤 화면 확인 절차는 그대로다.
2. 엔진 자기 수정: `cmd/theora`의 테스트 파일과 docs만 바뀐다. production 코드가 바뀌지 않으므로 재빌드돼도 동작이 같다.
3. 전환: 저장 형식·설정·DB가 바뀌지 않는다.
4. 다른 Goal: G-200 screen-push(콘솔 console.js·design.js·execution.js와 콘솔 테스트, `console_project_route_test.mjs`·`console_execution_test.mjs`)가 진행 중이므로 콘솔 Task 넷은 `screen-push/goal-review` 뒤다. G-193 console-standard의 남은 Task(`standard-sweep`, `goal-review`)가 `console_standard_check.js`·`console_standard_test.go`를 고치므로 `console-standard/goal-review` 뒤다. `shell-nav-tests`는 G-201 tick-free-engine이 `manual_reload_test.go`를 고치므로 `tick-free-engine/goal-review` 뒤다. 짝 Goal `test-prune`과는 파일을 나눴다. 콘솔 Task 넷은 `console_standard_check.js`를 함께 고치므로 엔진의 파일 대기가 차례로 돌린다.

## 4. Task별 체크리스트

표기: std=`console_standard_check.js`, route=`console_project_route_test.mjs`, acct=`console_account_table_test.mjs`, cols=`console_board_columns_test.mjs`, tool=`console_toolbar_test.mjs`, toast=`console_toast_test.mjs`, menu=`console_engine_menu_test.mjs`, usage=`console_usage_panel_test.mjs`, head=`console_panel_head_test.mjs`, graph=`console_graph_test.mjs`, gi=`console_graph_interaction_test.mjs`, table=`console_table_test.mjs`, exec=`console_execution_test.mjs`, restart=`console_restart_test.mjs`, quq=`designQueuePage` harness, strm=`designStreamScript` harness, mdl=`designModelScript` harness, shellDOM=`TestConsoleShellDOM` 스크립트. `a`=이미 덮임(근거 줄), `d`=구현 모양뿐. 줄 번호는 main 0986a5d1 기준이며 앞 Task·G-200 변경으로 밀릴 수 있다(이름으로 찾는다). `지움`은 함수 전체, `줄임`은 소스 글자 부분만 지우고 남는 것을 둔다, `옮김`은 받는 fixture에 동작 검사를 더한 뒤 원래 단언을 지운다, `남김(c)`은 글자 검사로 둔다, `패치`는 참고(범위 밖 harness).


### 4.1 design-chat-tests

#### console_design_choice_ui_test.go
- 패치: `designQueuePage`(quq)에 기댐 — design.js import 줄을 스텁 V로 바꿈. 소스 문자열 단언 없음, 유지

#### console_design_compose_test.go
- 지움: `TestConsoleDesignComposer`, `TestConsoleDesignComposerLayout`, `consoleComposeRoots` (함수 전체, 근거 a: std:966·988-998·970, quq:171; d: id 순서·padding·824px·CSS 값)
- 줄임: `TestConsoleDesignPreview` — 남는 것: 119-123 금지 검사(아래 남김). 경쟁·전송 순서는 a: restart:155-178, quq:60-61·73-74·90-91
- 옮김: `TestConsoleDesignPreview` 미리보기가 최종 전송 이미지에서 만들어진다: 원본과 변환 결과가 다른 fixture로 preview 디코딩에 들어간 바이트와 POST 바이트가 같고, 미리보기 크기·비율과 파일명 접근 이름을 본다 → restart canvas/bitmap stub이 입력 Blob을 기록하게 해 (≈10줄) [chat-compose.md:40]. canvas 존재(restart:93)만으로는 덮이지 않는다
- 옮김: `DesignComposer` 도구 줄이 `.design-compose` 밖의 `.design-input` 형제이고 전송·첨부가 도구 줄 안, 입력 focus 시 compose 테두리 강조 없음 → std designShape (≈5줄) [chat-compose.md:17·28] (DESIGN 불일치: design-chat-ui.md:77은 첨부·전송을 입력 테두리 안 같은 줄로 적음, 현재 코드 기준으로 고정)
- 옮김: `ComposerLayout` 빈 값/공백이면 전송 숨김, 첨부만이면 표시·전송, 첨부 준비 대기, 거절 시 입력·첨부 유지, `생성 정리 중` 비활성, 수용 뒤 readback 대기 → quq (≈25줄) [design-chat-ui.md:77]
- 옮김: `DesignPreview` 첨부 5개·합계 10 MiB·text 256 KiB 거부와 오류 문구, bitmap `close()`, UTF-8 fatal → quq attach + restart canvas 스텁 (≈8줄) [design-chat-ui.md:28·43-45]
- 남김(c): `TestConsoleDesignPreview` design.js에 `createObjectURL`·`toDataURL`·`data:image/` 없음
- 패치: 34-65가 `consoleTextSection`으로 design.js 구역 셋을 잘라 내부 이름 스텁과 실행 → 위 옮김으로 대체

#### console_design_controls_test.go
- 지움: `TestConsoleDesignControls`, `TestConsoleDesignPanel` (함수 전체, 근거 a: quq StopRunningView:117-120·SteerSendView:195-200·SteerView:278-280, choice_ui:96, restart:215·227-228, mdl models_test:79-87; d: 등록 버튼 흔적, CSS 값. ARIA는 아래 옮김)
- 옮김: `DesignControls` 화면 쪽 32768 byte 초과면 POST 없음·오류 → quq (≈2줄) [design-chat-ui.md, chat-input-stability.md]
- 옮김(접근성): `DesignControls`(console_design_controls_test.go:12)의 모델 고르기 `role="combobox"`·`aria-haspopup="listbox"`·목록 `role="listbox"`·Fast 설명 `aria-describedby="design-fast-note"`가 실제 composer DOM에 있고 연결 대상이 존재한다 → quq 또는 std designChecks (≈5줄). mdl:271은 직접 만든 노드라 근거가 아니다
- 옮김: `DesignControls` 진행 node·열림 상태가 draw 뒤에도 같은 node로 유지 → strm (≈5줄) [design-chat-ui.md:79]
- 옮김: `DesignPanel` 초안 패널 토글(aria-expanded)·`theora.design.draft` 복원·JSON 복사 → strm (≈6줄) [design-chat-ui.md:13·31·77]

#### console_design_first_send_test.go
- 지움: `TestConsoleDesignFirstSend`, `TestConsoleDesignSendRace` (함수 전체, 근거 a: quq:60-66·65-66·73-74·90-91, restart:107-121, quq SteerSendView:195)
- 옮김: `TestConsoleDesignFirstSend` 첫 전송 POST 성공 → 상세 GET 실패 → 다음 갱신으로 회복하는 동안 확정 chat id·새로 친 입력이 유지되고 추가 POST가 없다 → quq (≈8줄) [chat-input-stability.md:79]
- 옮김: `DesignFirstSend` 새 대화 Ctrl+Enter 뒤 console.js가 편집기를 이어받아 URL `/design/<id>`, 같은 `#design-text` 노드·포커스 유지, 뒤로 가기는 편집 종료 → std designChecks (≈5줄) [chat-input-stability.md §4]

#### console_design_input_test.go
- 지움: `TestConsoleDesignInputDOM`, `TestConsoleDesignComposition` (함수 전체, 근거 a: quq SteerView:275-277·SteerSendView:195-199(조합 중 Enter), restart:155-178; d: 리스너 개수)
- 옮김: `TestConsoleDesignInputDOM` 일반 composer `#design-text`와 조상이 갱신(draw) 중 떼어졌다 다시 붙지 않고, 갱신이 value·selection·focus를 다시 쓰지 않는다(제거 이력과 value/selection setter 감시) → strm (≈10줄) [chat-input-stability.md:31]. 결정 카드 입력(choice_ui:134)·최종 노드 비교(strm:91)만으로는 덮이지 않는다

#### console_design_metadata_test.go
- 줄임: `TestConsoleDesignMetadata` — 남는 것: 40-67 Node 렌더링 검사 (68-69 삭제)
- 옮김: `DesignMetadata` 고른 모델 ≠ 마지막 context 모델이면 `다음 요청에서 확인` → mdl (≈3줄) [design-chat-ui.md:79]
- 패치: 40-44가 `consoleTextSection("const goalLink=","// One console")`로 잘라 스텁 V와 실행

#### console_design_models_test.go
- 패치: `designModelScript`(mdl) 17-25가 import를 바꾸고 `return {draw};`를 내부 변수·함수 노출로 바꿈(가장 깨지기 쉬움). 소스 문자열 단언 없음, 유지

#### console_design_queue_ui_test.go
- 패치: `designQueuePage`(quq) 28-29 import 교체; 186-188·262-264는 strm 하네스 문자열 Replace, strm은 views.js를 `export const esc`부터 잘라 `export ` 제거(console_restart_test.go:219-224도 같음). 소스 문자열 단언 없음, 유지


#### console_design_reading_test.go
- 지움: `TestConsoleDesignReading`, `TestConsoleDesignReadingRoleChanges`, `TestConsoleDesignProgressFinish` (함수 전체, 근거 a: strm stream_ui:88-99·112-115, metadata:50-58 / d: scrollTop 1곳·CSS)
- 줄임: `TestConsoleDesignReadingTimes` — 남는 것: 34-46 `designTurnRow` JSON `answered_at` 0001 표현 (47-49 zero 가드는 a: metadata:55-58)
- 옮김: `TestConsoleDesignReadingTimes` 날짜 구분선은 현지 날짜가 바뀔 때만, zero 시각은 상태를 안 바꿈 → strm(readingTimeRows JSON 렌더) (≈8줄) [design-chat-ui.md:209]
- 옮김: `TestConsoleDesignReading` 읽는 중 첨부·초안 토글·입력 크기·ResizeObserver/load·보내기 뒤 anchor 유지, 새 대화는 하단 → strm StreamReading (≈10줄) [design-progress.md §4.6, design-chat-controls §5.1]
- 옮김: `TestConsoleDesignReading` 대화 제목 `<img>`가 요소로 안 됨, 머리 `다음 요청에서 확인`·`마지막 완료 요청`·기본 designer 모델 → strm (≈6줄) [design-chat-ui.md §2]
- 옮김: `TestConsoleDesignReadingRoleChanges` 설정 역할 변경 뒤 draw하면 모델 표시 갱신 → strm (≈3줄) [DESIGN 근거 불확실, 없으면 d]
- 옮김: `TestConsoleDesignProgressFinish` + Reading 57-60·78 진행 패널 final 1회 조회·폴링 종료, 재그림 때 node·내부 로그 scrollTop 유지 → 아래 design_test 진행 패널 항목에 포함 [design-progress.md §4.4-4.6]

#### console_design_stream_ui_test.go
- 패치: `designStreamScript`(11-19)가 views.js를 `export const esc`부터 잘라 `export `를 모두 지우고 design.js import 줄을 바꾼다. 79-217의 두 탭 부분은 `export function create(`와 assert import를 또 바꾼다. terminal·restart(console_restart_test.go:221-226 복사)가 같이 쓴다.

#### console_design_terminal_ui_test.go
- 패치: strm 위에 하네스 글자만 바꾼다(81-82, 제품 소스 아님). 소스 문자열 단언 없음.

#### console_design_test.go
- 지움: `TestConsoleDesignInlineClock`, `TestConsoleDesignProgressScreen`, `TestConsoleDesignWiring` (함수 전체, 근거 a: route:300·415·299-305, tool:73, restart:106-121, table:333-380, mdl:102-123, std:979-980 / d: 옛 문구·CSS 값)
- 줄임: `TestConsoleDesignScreen` — 남는 것: 833-837 `uiKnownPath` 루프 (마크업 a: restart:218·221, std:992-997 / CSS d: std:970·990)
- 줄임: `TestConsoleDesignReviewTurns` — 남는 것: 852-881 `/api/design` 턴 `kind`·text·순서
- 줄임: `TestConsoleDesignNoRegisterButton` — 848 `post('/design/send')`·`V.md` 줄만 지움 (a: compose:52-60, strm:66)
- 옮김: `TestConsoleDesignProgressScreen` 접힌 진행 줄(시작하는 중 / 파일을 읽는 중 · 경로 / 모델 응답을 기다리는 중 / n초 동안 작업 / 엔진 꺼짐), 1초 경과, 오류 줄, 펼침 유지 → strm (≈25줄). 진행 로그 갱신 방식(폴링 → push)은 G-200 screen-push `browser-log`가 바꾸고 그 Task 테스트가 지키므로 여기서는 갱신 주기를 단언하지 않는다 + std designChecks에서 실제 `D.create(…,drawLogRun)` 배선과 Task 커서 불변 (≈10줄) [design-progress.md §3·§4.1-4.5]
- 옮김(보안): `TestConsoleDesignInlineClock`(console_design_test.go:775·777)의 사용자 본문 `V.esc(t.text)`·`V.esc(label)`·`V.esc(t.answered_model)`: strm에서 `turn.text`·`answered_model`에 HTML·따옴표를 넣어 글자 그대로 보이고 추가 요소·속성이 없다 (≈6줄). strm:61은 답변 Markdown 경로라 근거가 아니다. 옮기기 전까지 원래 단언을 지우지 않는다
- 옮김: `TestConsoleDesignInlineClock` 내 시각은 말풍선 왼쪽 같은 줄, 답 시각은 메타 맨 앞 → std designChecks (≈4줄) [designer-parallel.md §2.4]
- 옮김: `TestConsoleDesignScreen` 사이드바 `a[href="/design"]` → tool (≈1줄)
- 옮김: `TestConsoleDesignScreen` 초안 패널 열림을 `theora.design.draft`에 기억, 배지 답하는 중·오류 → restart (≈6줄) [design-chat-ui.md:94]
- 옮김: `TestConsoleDesignReviewTurns` review/revise 턴은 시스템 한 줄이고 revise 지적은 `<details>`로 접힘 → strm (≈6줄) [register-review.md:202]
- 옮김: `TestConsoleDesignWiring` 붙여넣기 이미지 첨부, 2000px 축소·toBlob, UTF-8 아닌 텍스트 거부, 5개·10MiB·256KiB·5MiB 한도 → restart (≈12줄) [design-chat-ui.md §2]
- 옮김: `TestConsoleDesignWiring` 재진입 때 모델 목록 다시 받고 명시 선택 유지, 늦은 lookup 무시 → mdl (≈5줄) [DESIGN 근거 불확실]
- 남김(c): `TestConsoleDesignNoRegisterButton` design.js에 등록 버튼·dialog·`/design/register`·showModal 없음 (843-847)

#### console_restart_test.go
- 줄임: 없음 (소스 단언 없음, 전부 유지)
- 패치: `TestConsoleRestartJS` 220-227이 views.js를 `export const esc`부터 잘라 `export `를 지우고 design.js import 줄을 치환


### 4.2 settings-tests

#### console_babysitter_test.go
- 지움: `TestConsoleBabysitterAssets` (함수 전체, 근거: 아래 옮김)
- 줄임: `TestConsoleSettingsSevenRoleCards` — 남는 것: 23-66 `/api/settings`·`/settings/roles`가 babysitter 키를 지우고 역할 7개 유지 (18-22 삭제; babysitter 문자열 없음은 a: std:176-177)
- 옮김: `TestConsoleBabysitterAssets`+`SevenRoleCards` curator/retro `끄기` 선택 → 저장됨 → 설정 파일에 역할 없음·`data-off`, 역할 카드 두 열 배치(왼쪽 implementer·maestro / 오른쪽 reviewer·briefer, 끄기 역할은 낮은 열) → std settingsRoleChecks (≈10줄) [17-34-role-picker.md:3, 17-31-settings-select.md:25]

#### console_credits_test.go
- 지움: `checkCreditsAssets` (helper 전체, 근거 a: acct:111-126(토글 POST·실패 되돌림); d: `한도 뒤 크레딧` 문구)
- 옮김: `checkCreditsAssets` 크레딧·건너뜀 칩의 표시 조건: 창별 사용률 99%/100%, reset 미래/지남, 크레딧 허용·`credit_state` none 조합마다 해당 창 칸에만 칩이 있다 → acct (≈10줄) [17-39-credits.md]. 행 전체 글자 검사(acct:70)만으로는 덮이지 않는다
- 줄임: `TestConsoleProviderCredits` — 남는 것: 63-118 `/provider/credits` 검증·파일·wake·엔진 reader (119 호출 삭제)

#### console_curator_test.go
- 줄임: `TestConsoleSettingsCuratorCard` — 남는 것: 17-61 `/settings/roles` curator 저장·삭제·`{}`/`null` 400 (15-16 삭제; 끄기 동작은 babysitter 옮김에 포함)

#### console_data_test.go
- 지움: `checkSettingsModelsAssets` (helper 전체, 근거: 아래 옮김 + eventChip은 board_test 옮김)
- 줄임: `TestConsoleSettingsSkipsModels` — 남는 것: 122-162 `/api/settings`가 모델을 묻지 않음, `/api/settings/models` 목록·접근 (163 호출 삭제)
- 옮김: `checkSettingsModelsAssets` 모델 후보를 roles 탭에서만 한 번 읽음, 응답 전에 바꾼 draft 유지 → acct (`/api/settings/models` 횟수 계수) (≈6줄) [17-31-settings-select.md:31, 17-25-console-defects.md(-4)]

#### console_designer_role_test.go
- 줄임: `TestSettingsDesignerRoleCard` — 남는 것: 41-54 상속 API, 64-77 저장·잘못된 designer 거부 (61-63 상속 readRoles는 a: std:1135-1153)
- 옮김: `TestSettingsDesignerRoleCard` Designer 카드는 왼쪽 열(implementer·maestro·designer)이고 끄기 없음 → std settings roles (≈3줄) [designer-chat.md:153]

#### console_judge_test.go
- 지움: `checkJudgeKeyAssets` (helper 전체 + 호출 :68. 카드·토글·오류는 a: std:1197-1217·1247)
- 줄임: `TestConsoleJudgeKey` — 남는 것: 키 검증·저장·권한·토글·삭제 HTTP
- 옮김: `checkJudgeKeyAssets` 키 입력은 password·autocomplete off, 상태 저장됨/없음, 키 없으면 삭제 비활성, TypeSafe 링크 `noopener noreferrer`, 저장 성공 때 같은 입력이면 비움 → std settingsBinaryChecks (≈6줄) [17-42-judge-key.md]

#### console_mockup_test.go
- 줄임: `TestProjectsGoalRowsShowSummary` — 남는 것: 14-42 snapshot Goal summary·seq API (패널 a: head:10-35, route:291-297, tool:59-61, std:1308-1310)
- 줄임: `TestUsageAccountPanelFields` — 남는 것: 51-81 `/api/quotas` 필드 (quotaCells·usage a: usage:13-24·126, tool:64-65·74-105, std:1311)
- 줄임: `TestSettingsSecondNav` — 남는 것: 111-114 c 줄만 (내비·모델 메뉴·effort·추가·상속 a: std:718-724·1107-1146·1321-1328 / role-grid CSS d)
- 옮김: `TestProjectsGoalRowsShowSummary` Goal 줄은 summary, 비면 id → head (≈1줄) [17-24-console-layout.md:58]
- 옮김: `TestUsageAccountPanelFields` 창 없으면 `한도 정보 없음` → usage (≈1줄)
- 옮김: `TestSettingsSecondNav` login_error가 role=alert로 보임 → acct:33 fixture에 단언 (≈1줄)
- 남김(c): `TestUsageAccountPanelFields` 자산 어디에도 `청구일` 없음 (90-93) [17-11-console.md:23]
- 남김(c): `TestSettingsSecondNav` `GitHub 계정`·`Merge gate`·`위험 구역` 없음 [17-11-console.md:26]

#### console_model_items_test.go
- 지움: `TestConsoleModelItemsReadID` (함수 전체)
- 옮김: `TestConsoleModelItemsReadID` 모델 메뉴 `data-pick`이 catalog id이고 `[object Object]`가 아님 → std:718-724 (≈2줄)
- 옮김(보안): 모델 메뉴·사용 모델 목록·모델 조회 오류의 escape(`console_select_test.go:23`의 `esc(key)`·`esc(m.id)`, :111의 조회 오류): 따옴표·`<img onerror>`가 든 모델 id와 조회 오류 문구를 `/api/settings/models` stub으로 넣어 값이 글자 그대로 보이고 추가 요소·속성이 생기지 않는다 → acct (≈8줄). 옮기기 전까지 원래 단언을 지우지 않는다

#### console_models_test.go
- 지움: `checkRoleListAssets` (helper 전체 + 호출 :46. 추가·삭제·autosave·상속 a: std:1107-1153)
- 줄임: `TestConsoleRoleEntryState` — 남는 것: 124-141 accounts state API
- 줄임: `TestConsoleUsageByModel` — 남는 것: 174-211 `/api/usage?by=model` (탭·`by=` a: tool:64·74-105)
- 옮김: `checkRoleListAssets` 역할 항목 위/아래 교환 뒤 저장 순서 → std settings roles (≈4줄) [17-15-model-chain.md:63]
- 옮김: `TestConsoleRoleEntryState` `roleEntryBadge`: 모두 rejected면 거부됨, 모두 소진이면 가장 이른 until, 아니면 빈 값 → usage (≈6줄) [console-regroup.md:72]
- 옮김: `TestConsoleUsageByModel` model 보기는 `응답 수` 열 → tool 사용량 stub (≈3줄) [17-15-model-chain.md:62]

#### console_nav_roles_test.go
- 지움: `TestConsoleNavigateRoleInheritance` (함수 전체 25줄, 근거 a: std:1135, std:1155 / 나머지 옮김)
- 옮김: `TestConsoleNavigateRoleInheritance` 손대지 않은 maestro·briefer·designer가 부모 목록을 따라 표시·저장 → std settingsRoleChecks (≈8줄) [17-11-console.md:89]
- 옮김: `TestConsoleNavigateRoleInheritance`·`TestConsoleRoleInheritedText` `<부모> 설정을 따름` 라벨 → menu:60 V.settings에 roles_inherited (≈2줄) [17-11-console.md:89]
- 줄임: `TestConsoleRoleInheritanceAfterSave` — 남는 것: 전부 (HTTP·config 왕복). 65-67행 주석의 source check 언급만 고침

#### console_picker_test.go
- 지움: `TestConsoleRoleModelMenu`, `TestConsoleFastToggle`, `TestConsoleWindowFieldInline`, `TestConsoleRoleCardText`, `TestConsoleShownModelsMenu` (파일 전체 99줄, 근거 a: std:719, std:625, std:1117, std:1110 / d: 옛 편집기·옛 문구·h2 CSS 값)
- 옮김: `TestConsoleRoleModelMenu` 모델 메뉴: provider 그룹·✓·`(목록에 없음)`·끄기, 바깥 클릭·하나만 열림, ↑↓·Enter, 고르면 저장, provider small·effort 단계, 추가 뒤 메뉴 열림, 위로·아래로 → acct /settings/roles 시나리오 (≈14줄) [17-34-role-picker.md 17.34-2, 17-11-console.md:89]
- 옮김: 역할 메뉴 후보 집합(`console_picker_test.go:21`, `console_select_test.go:113`): `shown`에 든 모델은 보이고, 빠진 미사용 모델은 숨고, 빠졌지만 역할에 설정된 모델은 보이며, `shown=[]`이면 전체가 보인다 → acct (≈8줄) [17-31-settings-select.md:32]
- 옮김: `TestConsoleFastToggle` fast 토글: codex만 활성, 누르면 토글·저장, payload priority/default, 설정 진입만으로 POST 0, 켜짐 accent 색 → acct (≈6줄) + std (≈1줄) [17-34-role-picker.md 17.34-2]
- 옮김: `TestConsoleWindowFieldInline` 창 미확인 칸: required, 창과 값이 모두 0이면 저장 안 함, 다시 고르면 칸 초기화 → acct (≈6줄) [17-34-role-picker.md 17.34-2, 17-31-settings-select.md 17.31-2]
- 옮김: `TestConsoleShownModelsMenu` 사용 모델 패널: 상태 문구 3종, 설정된 모델 disabled, 새 모델 배지, 다시 그려도 열림·포커스, 체크 → /settings/models → acct (≈12줄, select의 같은 항목과 합침) [17-34-role-picker.md 17.34-3]

#### console_provider_key_test.go
- 지움: `TestConsoleClaudeKeyAssets` (함수 전체 44줄, 근거 a: acct:53, acct:74, usage:99)
- 옮김: `TestConsoleClaudeKeyAssets` 키 입력 type=password, API 키 계정 행 `API 크레딧`·`크레딧 소진`·창 없음, quotaCells·quotaDetails에 창 없음 → acct (≈5줄); quotaProgress가 관측 전 계정이 있으면 대기 유지 → usage (≈2줄) [docs/design/claude-api-key.md]
- 패치: `TestConsoleClaudeKeyAssets`는 views.js import를 정규식으로 지우고 console.js를 indexOf 표지로 잘라 new Function으로 실행 (삭제로 해소)

#### console_select_test.go
- 지움: `TestConsoleRoleSelectOnly`, `TestConsoleRolesAutosave`, `TestConsoleUnknownWindowMarksRequired`, `TestConsoleRoleColumnsIndependent`, `TestConsoleShownModelsCard`, `TestConsoleModelsRefresh`, 헬퍼 `selectAssets` (≈110줄, 근거 a: std:1127, std:1035, std:1107, std:1155, std:1173, std:1219, std:1036 / d: 옛 문자열, grid·CSS 값, 구현 함수)
- 줄임: `TestConsoleRoleDragReorder` — 남는 것: HTML5 DnD 금지 + `V.esc(message)` 확인 (≈10줄, `mustConsoleAsset`로)
- 남김(c): `TestConsoleRoleDragReorder` `draggable=`·`dragstart`·`dragover`·`ondrop`·`aria-grabbed` 없음 [17-31-settings-select.md 17.31-2]
- 남김(c): `TestConsoleRolesAutosave` 서버 오류 문구를 `node.innerHTML=V.esc(message)`로 escape (드래그 테스트로 옮겨 남김)
- 옮김: `TestConsoleRoleSelectOnly` value `<provider>:<id>` 파싱·provider small 갱신·effort 단계(claude 3·xai 2) → picker 모델 메뉴 항목에 합침 (≈3줄 포함) [17-11-console.md:89]
- 옮김: `TestConsoleRolesAutosave` 400 오류를 해당 항목 아래 `.model-error`에, /settings/ POST keepalive → acct (≈3줄); effort `input`만으론 저장 안 함 → std (≈2줄) [17-31-settings-select.md 17.31-2] (DESIGN 불일치: 17-31-2·17-11:89는 300ms debounce, 코드·std:1038은 500ms — 현재 코드 기준)
- 옮김: `TestConsoleUnknownWindowMarksRequired` → picker 창 미확인 항목에 합침 [17-31-settings-select.md 17.31-2]
- 옮김: `TestConsoleRoleColumnsIndependent` 1440에서 한 열 카드가 늘어도 다른 열 불변, 390에서 카드 순서 → std settingsRoleChecks (≈6줄) [17-31-settings-select.md 17.31-2 독립 두 열]
- 옮김: `TestConsoleRoleDragReorder` 역할 항목 pointer drag: `.model-line` 손잡이, 메뉴·effort 제외, drop 시 edited='true'·저장·드래그 뒤 click 삼킴, aria-roledescription, touch-action:none → acct point()/dragTo 재사용 (≈8줄) + std (≈1줄); 여기에 공용 drag 엔진 동작도 더한다: 6px 미만 이동은 drag가 아니다, ghost가 포인터를 따른다, 놓기 전 placeholder가 즉시 자리를 옮긴다, drag 중 autosave debounce가 만료돼도 POST가 없고 drop 뒤 확정 순서만 저장된다 (≈8줄 더) [17-31-settings-select.md:20, 17.31-2]. acct:93은 `point()` 정의일 뿐이라 근거가 아니다
- 옮김: `TestConsoleShownModelsCard`·`TestConsoleModelsRefresh` 사용 모델이 역할 카드 위, 새 모델 갱신(`갱신 중` 잠금·새 id 배지·메뉴 다시 채움) → picker 사용 모델 항목과 같은 acct 시나리오 [17-31-settings-select.md 17.31-2b]

#### console_settings_test.go
- 줄임: `TestSettingsBudgetCard` — 남는 것: `/api/settings/budget` 값·실패·POST 405·`/settings/budget` 페이지 httptest (settingsBudgetView 68-80 삭제, limits 근거 a: std:1027)
- 줄임: `TestConsoleFastToggleSendsDefault` — 남는 것: 120-150 service_tier 저장 httptest (105-119 삭제, picker fast 항목이 대체)
- 옮김: `TestSettingsBudgetCard` budgetCard 오류 분기·rate≥90 warning·escape·root·모든 key → menu V.budgetCard (≈5줄) [console-nav-fast.md §3]

#### console_tidy_test.go (파일 전체 삭제)
- 지움: `TestConsoleTopBarQuiet`, `TestConsoleEngineActionWaits`, `TestConsoleAccountQuotaColumns`, `TestRoleGridTwoColumns`, `TestConsoleAccountDragOnly` (함수 전체, 근거 a: menu:36-42,50-58 / toast:51-53,86-88,129-141 / route:255,399-402 / std:97,1243-1249 / tool:62-65,92-99 / acct:52-59,70-71,89-106 / usage:21; d: eng-label title, busy 폴링 방지, 클라이언트 중복 전송 방지(서버 409 console_write_test.go:360), CSS 값, colspan·provider-scroll 마크업, 옛 식별자, ghost 칸 폭)
- 옮김: `TestConsoleTopBarQuiet` header에 release 칩 없음, Goal 행에 착륙 단계 없음 → head (≈2줄) [docs/core/design/16-phase2-first.md:7] (DESIGN 불일치: 17-26-console-cleanup.md:9는 nothing_to_release일 때만 칩을 숨긴다고 적혀 있음. 현재 코드는 칩이 아예 없음)
- 옮김: `TestConsoleTopBarQuiet` 계약 0 실행 버튼·`엔진 켜기` title에 Ctrl+C 안내 → menu (contract 0 분기 :33, ≈1줄) [docs/core/design/17-11-console.md:43]
- 옮김: `TestConsoleEngineActionWaits` 계약 0 run 버튼 대기 라벨 `시작 중…`/`종료 중…`/`긴급종료 중…`과 aria-busy → toast (:136 act 뒤, ≈2줄) [docs/core/design/17-26-console-cleanup.md:17, docs/design/toggle-in-place.md §0]
- 옮김: `TestConsoleEngineActionWaits` 계약 0 run-until 도달(mode until·target 일치 시 engine toast 없음) → toast (≈3줄) [docs/design/run-control.md §6]
- 옮김: `TestConsoleAccountQuotaColumns` `/usage-view`도 사용량 화면 → tool (≈1줄) [docs/core/design/17-20-console-fixes.md:26]
- 옮김: `TestRoleGridTwoColumns` 역할 카드 열 배치(왼쪽 Implementer·Maestro·Designer, 오른쪽 Reviewer·Briefer, Curator·Retro는 낮은 열) → menu (V.settings roles, ≈4줄) + 1440 두 열 나란함·390 한 열 → std (≈4줄) [docs/core/design/17-26-console-cleanup.md:25]
- 옮김: `TestConsoleAccountDragOnly` 계정 순서 POST 직렬화(진행 중 두 번 옮기면 마지막 순서가 뒤따름)와 드래그 중 설정 재그리기 미룸 → acct (≈10줄) [docs/core/design/17-37-account-limits.md:11]

#### console_view_test.go
- 지움: `checkAccountRowAssets`, `checkQuotaCardAssets`, `TestConsoleAccountRefreshState` (함수 전체와 호출 85·198, 근거 a: acct:52-80,89-106 / usage:86-91,104,119-126,137 / toast:113-124,131 / tool:65 / route:399-402 / std:1248,1322; d: `.warning` CSS, refresh 서명, 설정 재적재 조건(모델 호출 없음은 checkQuotaChangedPath가 지킴), `remember`, `about:blank`)
- 줄임: `TestConsoleAccountRows`, `TestConsoleAccountQuotaCards` — 남는 것: `/api/settings`·`/api/quotas`·`/api/usage` payload, 비밀값 비노출, `/provider/order`·`/provider/disconnect` 쓰기, `/events`·모델 호출 수
- 옮김: `checkAccountRowAssets` 계정 행 순번, 상태 배지(사용 중/한도 소진+시각/거부됨 첫 줄/대기), `토큰 만료됨 · 다음 사용 때 갱신`, 0001 시각 생략, `aria-roledescription`, `키 삭제`/`연결 해제` 라벨, login_error role=alert, `a.error`, 해제 POST에 account key → acct (≈10줄) [docs/core/design/17-24-console-layout.md:45, 17-37-account-limits.md:11]
- 옮김(보안): `checkAccountRowAssets`의 `esc(error.message)`·`esc(a.error)`와 플랜 표시(console_view_test.go:108), `checkQuotaCardAssets`의 사용현황 계정 별칭 escape(:275): 계정 오류·login 오류·플랜(acct), 사용현황 계정 별칭(usage)에 HTML·따옴표 입력을 넣어 글자 그대로 보이고 추가 요소·속성이 없다 → acct (≈6줄). 옮기기 전까지 원래 단언을 지우지 않는다
- 옮김: `checkQuotaCardAssets` quotaChoice 대체 선택(정확 key 없으면 연결·active, 그다음 첫 계정) → usage (≈2줄) [docs/core/design/17-14-accounts.md 사용현황]
- 옮김: `TestConsoleAccountRefreshState` 늦은 settings 응답이 새 SSE round에 버려지지 않고 최신 응답만 settingsDirty를 지움 → toast (`/api/settings` hold, ≈6줄) [docs/core/design/17-31-settings-select.md:18]
- 옮김: `TestConsoleAccountRefreshState` 로그인 대기 중 계정 순서 변경은 완료가 아님 → toast (≈2줄) [docs/core/design/17-37-account-limits.md:11]

#### console_write_test.go
- 줄임: `TestSettingsLimitsRejectsOutOfRange` — 남는 것: 400·403·파일 불변 API 검사. 지울 줄 221-224(a: std:1027-1071,1095-1100)
- 줄임: `TestConsoleRolesSaveWakes` — 남는 것: wake·409·400·500 API 검사. 지울 줄 474-477
- 옮김: `TestConsoleRolesSaveWakes` Role 탭 머리 설명 `다음 run부터 씁니다` → menu (≈1줄) [docs/core/design/17-46-live-settings.md:38]
- 남김: `TestConsoleWritesRejectForeignOrigin` 548 GET `/settings/roles` HTML 확인은 라우트 payload


### 4.3 board-detail-tests

#### console_board_test.go
- 지움: `TestConsoleLabelsUseSeq`, `TestBoardTableMarkup`, `TestConsoleDetailLogAndDraftMarkup` (함수 전체, 근거 a: cols:156-163·218-219, table:17-33·135-148·463, route:290·443-444, std:401-402·424·505-507·522-561·811-812·1266; d: 옛 card/checkbox 흔적·CSS 값)
- 줄임: `TestDetailOverviewShowsSlug` — 남는 것: 37-45 `/api/snapshot` Task 식별 (46-49 삭제)
- 줄임: `TestConsoleDetailRelatedAndDone` — 남는 것: 82-101 `/api/task`·`/api/done` (103-104 삭제, a: route:439-452·469·500)
- 옮김: `LabelsUseSeq` inbox 행 `T-n | 제목` → route (snapshot.inbox 알림 + #bell) (≈3줄) [17-23-display-numbers.md]
- 옮김: `DetailOverviewShowsSlug` 개요 육하원칙 순서·slug·선행/후행 링크 → std:1291 뒤 (≈4줄) [console-detail-tabs.md:55]
- 옮김: `DetailLogAndDraftMarkup` 원본 보기 `aria-pressed` 토글 → route:290 (≈1줄) [console-standard.md:463]
- 옮김: `DetailLogAndDraftMarkup`+data `실패` event kind→칩 tone(start/model/note/error) → route V 단위 블록 (≈3줄) [17-33-log-model.md]
- 옮김: `DetailLogAndDraftMarkup` 갱신해도 `#task-message` 노드·값·선택 유지 → std detailStandard (≈4줄) [console-standard.md (ac)]

#### console_board_views_test.go
- 지움: `TestConsoleGoalStopViews`, `TestConsoleGoalStopPending`, `TestConsoleBoardViews`, `TestConsoleGoalBoard`, `TestConsoleClosedGoalRefreshKeepsRows` (함수 전체, 근거 a: route:212-217·225·244-246·253·280-283·317-332·341-342·358·382-384, table:14-22·154-161, tool:37·38·66·73, std:806; d: `readGoalTasks`/`goalRows` 경로는 console.js:984·177·892상 도달하지 않음 → 이 Goal은 문자열 단언만 지운다. 그 코드 삭제는 범위 밖)
- 줄임: `TestConsoleBoardGraph` — 남는 것: 166-170 CSP 검사(아래 남김). 나머지는 a: graph:46-71·64·109-111·122·128, gi:19·28-30·38·48-52, table:147·516-530, exec:73·158, route:356-358, std:910-958
- 옮김: `GoalStopViews` contract 0 `종료됨` 칩(Goal 머리·그래프 lane), hint `Goal 종료됨 · Goal을 시작하면 진행` → route:244 (≈4줄) [goal-order.md:23·28·86]
- 옮김: `GoalStopPending` contract 0 시작/종료 진행 라벨 `시작 중…/종료 중…`·`disabled aria-busy` → route:384 뒤 (≈2줄) [goal-order.md:23]
- 옮김: `BoardGraph` `선행 G-n`/`파일 대기 G-n` 칩 (waits_for) → cols (≈4줄) [goal-waits-view.md, goal-order.md:66]
- 옮김: `BoardGraph` 다른 Goal 선행 `G-n T-n`, ready+waits hint `파일 대기:` → cols (≈4줄) [goal-waits-view.md, 17-24-console-layout.md]
- 옮김: `BoardGraph` cross·wait 선 점선 구분(strokeDasharray) → std graphStandard:940 (≈2줄) [graph-edge-routing.md:47-49]
- 남김(c): `TestConsoleBoardGraph` 그래프 구역에 `style=`·`http`·`<script` 없음 (오프라인 CSP)

#### console_compare_test.go
- 지움: `TestConsoleCompareShell`, `TestConsoleCompareViews`, `TestConsoleCompareDialogWiring`, `TestConsoleCompareRefreshWiring` (함수 전체, 근거 a: exec:267, tool:67-73, std:608-635·657-682·1313-1314, route:399-402)
- 옮김: `CompareViews` 목록·보고서 열 머리, 요약 값, 룰 문장 `20쌍 이상·15%p 이내·비용 절반 이하`, 칸 형식 → tool `/api/compare/report/sample` 스텁 확장 (≈15줄) [compare-console.md:24·26]
- 옮김: `CompareDialogWiring` plan JSON(arm model/effort/`priority`·`default`, tasks), 중복 arm·모델 없음 오류, 50개 더 보기, arm 추가/삭제, 성공 → `/compare/report/<id>` → std compareEscapeChecks (≈10줄) [compare-console.md:25]
- 옮김: `CompareRefreshWiring` 목록 행 클릭 → 보고서, 갱신 뒤 스크롤 유지, 보고서 Goal 시작/종료 pending → std:1313, tool:70 (≈4줄) [compare-console.md:24·26]

#### console_detail_tabs_test.go
- 지움: `TestConsoleDetailTabs`, `TestConsoleMarkdownEscapes`, `TestConsoleMarkdownRejectsControls` (함수 전체, 근거 a: std:477-495, route:263-264·290, head:27-30 / d: flex·overflow CSS)
- 옮김: `TestConsoleDetailTabs` 선택 탭 localStorage 기억, 원본 토글은 로그 탭에서만, Goal 탭 `/api/goal` 한 번, 복사 버튼, Goal 체크리스트 `[x]/[ ]`·지금 Task 강조·design 없으면 spec, Goal 닫기는 Goal 탭에만 → route (≈15줄) [console-detail-tabs.md §2]
- 옮김: `TestConsoleDetailTabs` 개요 행 순서 왜·무엇을·어떻게·누가·언제·어디서 → std(:1291 개요 탭) (≈3줄). brief 없을 때 대체값 → route `V.taskOverviewData` (≈4줄) [console-detail-tabs.md §1]
- 옮김(보안): `TestConsoleDetailTabs`의 Task brief `why`·`what`·`how` escape(views.js의 `mdInline(esc(...))` 경로, `V.md`와 다른 경로): 세 필드에 HTML·따옴표 입력을 넣어 상세 Task 탭에 글자 그대로 보이고 추가 요소·속성이 없다 → route 또는 std detail (≈6줄). 옮기기 전까지 원래 단언을 지우지 않는다
- 옮김: `TestConsoleMarkdownEscapes`·`RejectsControls` `V.md`: 원시 HTML 미렌더, 지원 문법, 제어문자·javascript:·mailto: 링크 없음, http·https·상대 링크 허용 → usage(V import) (≈12줄) [console-detail-tabs.md §3]

#### console_graph_route_test.go
- 지움: `TestConsoleGraphGoalScroll`, `TestConsoleGraphGoalRefresh`, `TestConsoleGraphRouteMarkup` (함수 전체, 근거 a: graph:65·103-129, 그래프 상호작용 mjs:17-84, route:317-333·350-361, std:97·427·939-958·1305 / d: refX 숫자)
- 남김(c): `TestConsoleGraphGoalScroll`(console_graph_route_test.go:65)의 그래프 스크롤을 `localStorage`에 저장하지 않는다는 금지 검사 [graph-edge-routing.md:57]. 실행 중 redraw 보존(gi:46)과 다른 요구다
- 줄임: `TestConsoleGraphRouteAsset` — 남는 것: 16-28 MIME·본문·`uiKnownPath`, 36-42 모르는 자산 404 (29-32 해시 a: graph:9-10. 34-35 a: std:1305, graph:15)
- 옮김: `TestConsoleGraphGoalScroll` 다른 Goal 참조 노드 라벨 `G-<seq> · <task>`와 원 Goal 제목 → graph (≈2줄)
- 남김(c): `TestConsoleGraphRouteAsset` elk-license.txt에 0.12.0·EPL·SHA256 (33)

#### console_inbox_dismiss_test.go
- 지움: `TestConsoleInboxDismissAssets` (함수 전체, 근거 d: grid·24px CSS)
- 옮김: `TestConsoleInboxDismissAssets` 카드 ×는 키 하나, `모두 읽음`은 snapshot 키 전부를 `POST /inbox/dismiss`, 빈 문구 → route (≈8줄) [inbox-dismiss.md]
- 옮김: `TestConsoleInboxDismissAssets` 카드 내용 왼쪽 정렬 → std:703-710 인박스 (≈1줄) [inbox-dismiss.md]

#### console_inbox_test.go
- 지움: `checkRunRequestRender`, `checkInboxDecisionRender` (helper 전체 + 호출 :33·:213, CSS 정규식 부분 a: std:703-710)
- 줄임: `TestInboxShowsRunRequest`, `TestInboxShowsConsultDecision` — 남는 것: snapshot inbox 행 API·승인 뒤 제거·consult 상태 전이
- 옮김: `checkRunRequestRender` argv·reason 원문(공백·줄바꿈)이 `.source-text`에 그대로 → std:703 (≈3줄). 승인·거절 버튼 → `/task/approve_run` 본문 → route (≈5줄) [console-standard.md:530]
- 옮김: `checkInboxDecisionRender` consult 결정 카드 `설계자 결정`·본문 첫 줄, `🧭 Maestro 결정` 없음 → route (≈3줄)
- 패치: 두 helper 모두 `consoleScriptRange`로 console.js의 `paintInbox`·`sendAction` 구간을 잘라 eval한다(235-236, 274). CSS는 정규식으로 본다(253-257).

#### console_log_gate_test.go
- 지움: `TestConsoleLogNestedSections` (함수 전체, CSS 값 d / 한쪽 테두리 예외 a: std:53-63)
- 옮김: `TestConsoleLogNestedSections` merge 구역 안 `.run-nested`에 gate run(자기 머리), 부모 새 event는 첫 nested 앞, 다시 받아도 nested 한 번, 대기 줄 위치 → route `/api/log` gates (≈12줄). nested 머리 sticky 아님 → std(standardRuns에 merge+gate 추가) (≈3줄) [17-38-merge-log.md:14-19]

#### console_log_join_test.go
- 지움: `TestConsoleLogRowsJoin`, `testConsoleModelRows`, `testConsoleLogColors`, `consoleScriptRange` (함수 전체. 대기 줄 a: std:519-521, 결과 tone a: std:517-518, CSS 색 d)
- 옮김: `TestConsoleLogRowsJoin` 짝짓기는 tool_result를 call id 줄이나 call 없는 바로 앞 호출 줄에 붙이고, tone error면 칩이 kind-error. 펼치기는 aria-expanded, Enter/Space, `?event=` 받기, seq별 재사용, 열린 줄에 짝이 붙으면 그 seq만 덧붙임. diff 줄 표시, 닫힌 run 마무리는 event 뒤 → route `/api/log` stub (≈30줄) [17-29-tool-log.md:12·21, 17-33-log-model.md:26-31]
- 옮김: `testConsoleModelRows` 요청은 줄을 안 만들고, 응답 사용량은 `· N초`, 보류는 다음 tool 줄에, `모델 전환` 줄, run 머리 `.run-model` 유지 → route (≈12줄) [17-33-log-model.md:7-24]
- 옮김: `testConsoleLogColors` 칩 분류 read/write/run/submit, error 우선 → route 또는 usage `V.eventChip` (≈4줄) [17-33-log-model.md:28]

#### console_log_test.go
- 지움: `TestConsoleLogOpenRunAssets` (함수 전체, CSS d / 한쪽 테두리 a: std:53-63)
- 줄임: `TestConsoleLogDesignStream` — 남는 것: 18-44 `/api/log` `design_stream` 표시·커서
- 옮김: `TestConsoleLogDesignStream` `note.design_stream`은 행을 안 그리고 커서만 전진 → route (≈2줄) [chat-experience.md §7.3]
- 옮김: `TestConsoleLogOpenRunAssets` 새 section만 붙이고 이미 있는 section은 갱신 때 옮기지 않음(노드 동일), `open`이면 `run-open` → route 2회 load (≈4줄) (DESIGN 불일치: 17-19-3.2 "이미 있어도 끝으로 옮김"은 b69cd26b 2026-10-08 문장. 테스트의 "옮기지 않음"은 af6d549c 2026-10-12로 더 새롭고 console-nav-fast.md:39와 일치. 현재 코드를 고정한다. 17-19-3.2 문서 정리는 범위 밖)

#### console_retro_test.go
- 지움: 헬퍼 `checkRetroChatWiring` (+46행 호출, 27줄)
- 줄임: `TestConsoleRetroRunNow` — 남는 것: `/retro/run` httptest (257-259 삭제, 근거 a: toast:51, std:1101)
- 줄임: `TestConsoleTaskRunQuery` — 남는 것: 263-307 `?run=` 페이지·`/api/log` httptest (308-321 삭제)
- 옮김: `checkRetroChatWiring`(console_retro_test.go:330)의 받은편지함 링크 분기: `auth_paused` 알림은 `/settings/accounts`로 이동하고, http(s) 링크만 링크가 되며 `javascript:`·`data:` 링크는 생기지 않는다 → toast 또는 route (≈6줄) [17-11-console.md:62, console.js의 URL 제한]. URL 제한은 출력 경로를 띄울 수 없으면 남김(c)
- 옮김: `checkRetroChatWiring` retro·structure 카드 클릭 → /design/send(첨부·문구) → inbox 닫고 /design/<chat> 이동, 카드 없으면 오류 → toast act 헬퍼 (≈10줄) [docs/design/inbox-design-chat.md]
- 옮김: `TestConsoleRetroRunNow` 자가개선 카드 `역할 미설정`·`지금 한 번 실행` → menu V.settings(…,'notify') (≈2줄) [17-11-console.md:58]
- 옮김: `TestConsoleTaskRunQuery` `?run=` 로그 탭·run 펼침·event 펼침과 `&event=` 조회·scrollIntoView center·링크 화면 안 이동 → route /api/log stub (≈12줄) [17-11-console.md:56]

#### console_snapshot_test.go
- 줄임: `TestConsoleGoalReviewRunning` — 남는 것: consoleSnapshot·consoleTask·store 상태 검사(149-216). 지울 줄 217-221(status-tag·processText는 a: std:498, route:443; 순서는 d)
- 옮김: `TestConsoleGoalReviewRunning` goal_review 실행 중 상세에 tell 숨김·stage 표시 → route (≈4줄) [docs/design/goal-review-running.md:19,24]

#### console_structure_test.go
- 지움: `TestConsoleStructureKindLabel` (함수 전체, 근거: 아래 Inbox 옮김에 `.inbox-kind` 단언 포함)
- 줄임: `TestConsoleSettingsNextStep` — 남는 것: `/api/settings/budget` next_step API 검사(68-83)
- 옮김: `TestConsoleSettingsNextStep` 예산 카드 행에 `다음 단계 <n>` → menu (V.settings budget 탭, ≈3줄) [docs/design/line-auto-grant.md:60]

#### cross_goal_test.go
- 줄임: `TestSnapshotCrossGoalDeps` — 남는 것: snapshot·task API waits 검사(171-182). 지울 줄 183-191
- 옮김: `TestSnapshotCrossGoalDeps` 다른 Goal 선행 `G-n T-m` 라벨, 못 찾으면 id → cols (≈3줄) [docs/core/design/17-47-cross-goal-deps.md:22]

#### issue_close_test.go
- 줄임: `TestSnapshotGoalWithoutLanding` — 남는 것: snapshot JSON(landing/release 없음, issue_close_failed). 지울 줄 84-87
- 옮김: `TestSnapshotGoalWithoutLanding` Goal 카드에 `issue #n을 닫지 못함` → head (≈2줄) [docs/design/p2-publish-events.md:27]

#### issue_wait_test.go
- 줄임: `TestStatusShowsIssueWait` — 남는 것: status CLI 출력. 지울 줄 74-80
- 옮김: `TestStatusShowsIssueWait` Goal 카드 `issue 없음 — 대기` → head (≈1줄) [docs/design/p2-publish-events.md:21]

#### judge_usage_test.go
- 줄임: `TestUsageShowsJudgeRow` — 남는 것: snapshot judge 상태 검사(61-138). 지울 줄 139-143
- 옮김: `TestUsageShowsJudgeRow` 사용현황 목록 끝 Jev 줄 → usage (≈2줄). 사용량 화면 Jev 표(오늘/이번 달 (UTC)·전체·비용 (추정))와 `Jev (추정)` 열 → tool (≈3줄) [docs/core/design/17-11-console.md 사용량]


### 4.4 shell-nav-tests

#### console_css_test.go
- 남김(c): `TestConsoleCSSOneRulePerLine`, `TestConsoleCSSLineFormat` CSS 한 줄에 규칙 하나

#### console_flat_edges_test.go
- 지움: `TestConsoleFlatEdges`, `TestConsoleNoThickSideBorders` (파일 전체, 근거 a: std:53-63 borders, std:72-99 appearance, std:690-702 토스트·엔진 메뉴 / d: px 값)

#### console_nav_test.go
- 지움: `TestConsoleNavigateInPage`, `TestConsoleNavigateSettingsSave`, `TestConsoleNavigateDropsLateView`, `TestConsoleRefreshCoalesces`, `TestConsoleLogKeepsScroll` (함수 전체 ≈90줄, 근거 a: route:221, route:212, route:255, route:396, route:268, tool:22, tool:77, std:1067, std:1155, std:1173, std:1084, std:546, table:104 / d: routeTask·openedRoute 변수명, snapshot 호출 위치 개수)
- 줄임: `TestConsoleSettingsBudgetSplit` — 남는 것: 100-133 `/api/settings`·`/api/settings/budget` httptest (134-136 삭제)
- 옮김: `TestConsoleNavigateInPage`·`TestConsoleNavigateDropsLateView` 수정키·target·다른 origin·첫 snapshot 전 클릭은 가로채지 않음 → route (≈5줄) [docs/design/console-nav-fast.md §2]
- 옮김: `TestConsoleNavigateInPage` 화면 이동이 /api/snapshot·/api/quotas를 다시 받지 않음 → route requests 단언 (≈3줄) [console-nav-fast.md §2]
- 옮김: `TestConsoleNavigateInPage` `/`·`/usage-view` 화면 안 렌더 → tool (≈2줄) [console-nav-fast.md §2]
- 옮김: `TestConsoleNavigateSettingsSave` drag 중 leaveSettings가 이동을 막음 → acct point() 재사용 (≈3줄) [console-nav-fast.md §2]
- 옮김: `TestConsoleNavigateSettingsSave` 설정 재조회는 다른 화면에서 진입할 때만, 설정 밖이면 응답을 그리지 않음 → tool (≈4줄) [console-nav-fast.md §2]
- 옮김: `TestConsoleRefreshCoalesces` quota 실패 때도 snapshot 요청이 겹치지 않음 → toast (≈5줄) [console-nav-fast.md §3]
- 옮김: `TestConsoleSettingsBudgetSplit` 예산 탭에서만 /api/settings/budget, 늦은 카드 무시 → tool (≈5줄) [console-nav-fast.md §3]
- 옮김: `TestConsoleLogKeepsScroll` 갱신이 펼친 줄 노드·raw 스크롤을 유지 → std detailStandard (≈3줄) [console-nav-fast.md §4] (DESIGN 불일치: 17-19-followup.md:27은 기존 section도 끝으로 옮긴다고 함, 현재 코드는 새 section만 append — 현재 코드를 고정)

#### console_pages_test.go
- 옮김: `TestConsoleAccountTokenExpiry` 구독은 유효하고 토큰만 만료된 계정: 만료 안내는 계정 칸 title에만 있고 토큰 때문에 `.warning`·경고색이 생기지 않는다 → acct (≈5줄) [17-20-console-fixes.md:30]. acct:60은 구독 만료 쪽이라 근거가 아니다
- 지움: `TestConsoleAccountTokenExpiry` (함수 전체 16줄, 위 옮김 뒤), `TestConsoleRoleInheritedText` (12줄, nav_roles의 라벨 옮김으로 대체)
- 줄임: `TestConsoleTaskAddress` — 남는 것: 16-45 `/task/...` 페이지·CSP·404·405 (46-49 삭제, 근거 a: route:269, route:259, table:166)
- 줄임: `TestUIUsageAcceptsHTML` — 남는 것: `/usage` Accept 분기·`/usage-view` httptest (61-63, 68 삭제; nav의 `/usage-view` 옮김과 shell의 메뉴 집합 옮김이 대체)

#### console_polish_test.go
- 지움: `TestConsoleNarrowTables`, `TestConsoleSmallFixes`, `TestQuotaListControls`, `TestQuotaResetText`, `TestUIRestartKeepsNoticeAndReloads`, `TestDetailPanelLayout`, 헬퍼 `polishAssets` (≈150줄, 근거 a: table:110, table:119, exec:71, cols:86, route:194, menu:62, usage:84, route:435, acct:57, restart:40, toast:57, std:477, std:522, std:97 / d: 옛 선택자, CSS 값, remember)
- 줄임: `TestConsoleClockFormat` — 남는 것: 22-28 locale API 금지 7줄만 (`mustConsoleAsset`로)
- 남김(c): `TestConsoleClockFormat` 자산에 `toLocaleTimeString`·`toLocaleDateString`·`Intl.` 없음 [17-25-console-defects.md:9]
- 옮김: `TestConsoleClockFormat` 로그 event 시각 `HH:MM:SS`, title = stamp, nowrap → std detailStandard (≈2줄) [17-25-console-defects.md:10]
- 옮김: `TestDetailPanelLayout` compose 펼침을 localStorage로 기억, 답변 가능하면 펼침; SSE 갱신이 compose 노드·글·펼침을 유지 → std detailStandard (≈5줄) [17-25-console-defects.md:55] (DESIGN 불일치: 17-25:55는 2줄 높이 한 줄 compose-row, std는 72px 이상을 고정 — 현재 코드 기준)

#### console_run_control_test.go
- 지움: `TestConsoleRunControlButtonWait` (함수 전체 22줄, 근거 a: route:274, menu:50, toast:136 / d: header 호출 위치)
- 줄임: `TestConsoleRunControlOutsideScopeStage` — 남는 것: snapshot scope·stage store 검사 (273-279 삭제)
- 줄임: `TestConsoleRunControlScript` — 남는 것: confirm 금지 3줄만 (나머지 근거 a: toast:138, toast:136, route:289, cols:88, menu:35)
- 남김(c): `TestConsoleRunControlScript` console.js에 `confirm(` 없음 [docs/design/run-control.md:21]
- 옮김: `TestConsoleRunControlOutsideScopeStage`·`TestConsoleRunControlScript` 계약 0: `멈춤 · 시작하면 이어 감` hint, 끝난 Task엔 until 없음, until 범위 `in-scope` 띠 → cols (≈6줄) [docs/design/run-control.md:256]
- 옮김: `TestConsoleRunControlScript` 계약 0 긴급종료 600ms 길게 누르기 (599ms 해제 → POST 0, 600ms → halt 1회), 누르는 동안 재렌더 없음 → toast 가짜 시계 (≈6줄) [docs/design/run-control.md:21]
- 옮김: `TestConsoleRunControlButtonWait` 엔진 대기 중 원래 버튼 disabled → 끝나면 해제 → menu (≈2줄) [17-11-console.md:44]

#### console_selected_test.go
- 지움: `TestConsoleSelectedDistinct` (파일 전체 42줄, 근거 a: std:18, std:49, std:100, std:206, std:910, std:951 / d: CSS 순서)

#### console_shell_test.go
- 지움: `TestConsoleThemeTokens`(+`lightThemeTokens`, `darkThemeTokens`, `assertThemeValues`, `assertThemeRedefined`), `TestConsoleShellMarkup`(+`assertShellNav`, `assertShellChrome`, `assertShellIcons`, `assertShellMeasures`), `TestConsolePanelNavStyles`, `TestConsoleShellFitsViewport`(+`assertHeaderKeepsInputs`, `assertCountsShrinkFirst`, `assertControlStaysShown`, `assertDetailStaysInView`) (≈219줄, 근거 a: std:18, std:42, std:118, std:111, std:342, std:367, std:401, std:438, shell:477, shell:488, shell:504, shell:541, menu:6 / d: 아이콘 이름, CSS 값, 빈 상태 문구). `cssDeclBlock`·`cssVars`는 console_until_icon_test.go가 써서 남김
- 남김(c): `TestConsoleAssetsOffline`·`TestConsoleAssetURLReferences` 자산에 외부 URL·`@import`·외부 `url(` 없음 (+검사기 자체 시험)
- 옮김: `TestConsoleThemeTokens` 글꼴 stack Pretendard…/"JetBrains Mono" → std fonts() 결과 단언 (≈2줄) [docs/core/ui-design-standard.md]
- 옮김: `assertShellNav` 사이드바 메뉴 pathname 집합(설계·/usage 포함) → shellDOM 또는 std shellGeometry (≈2줄) [17-11-console.md:54]
- 옮김: `TestConsolePanelNavStyles` 설정 메뉴 900px 이상 sticky, 미만 가로 → std (≈2줄) [17-11-console.md:87]
- 옮김: `assertControlStaysShown` 좁은 폭에서도 `#theme` 보임 → shellDOM header() (≈1줄) [17-24-console-layout.md:22]
- 옮김: `assertDetailStaysInView` Task 열 때 상세 scrollTop 0 → std splitLayout (≈2줄, 불확실: DESIGN 문장 못 찾음, 없으면 버림)
- 패치: `TestConsolePanelHead`이 띄우는 head:40-43이 console.js·views.js 소스를 정규식으로 검사

#### console_standard_test.go
- 패치: `standardHandler`/`standardTasks`가 index.html·console.css를 `bytes.Replace*`(`/static/console.css`, `@media (hover: none),(pointer: coarse)`→`@media all`, `<script type="module"` 앞 삽입)로 고친다. 문구가 바뀌면 no-op이 되나 touchTargets/initialList가 크게 실패한다. 유지. check.js 읽기에 `consoleModuleDir` 복사는 불필요(`os.ReadFile`로 충분)

#### console_table_test.go
- 줄임: `runTableConsole` — 남는 것: uiKnownPath, Chromium 런처. 지울 줄 126(a: table:26,46-47,53,130,321)
- 패치: `consoleModuleDir` 49-52(project_route `const V=await import(views);`·`{V,D:`)와 53-56(toolbar `['전체 시작','전체 종료','자동시작 OFF']`)은 죽은 no-op → 지움(8줄, d: route:11,184 / tool:47 이미 반영). 36-38 views.js `'./table.js'` 치환은 usage(:9가 graph.js만 치환)가 기대므로 유지

#### console_test.go
- 줄임: `TestConsoleUsageUncachedFirst` — 남는 것: `/api/usage?by=goal|stage` API 검사(127-149). 지울 줄 150-159(요약 순서 a: tool:65)
- 옮김: `TestConsoleUsageUncachedFirst` 사용량 표 열 순서 uncached→전체 입력→출력→run, 모델별 `응답 수` → tool (≈4줄) [docs/core/design/17-11-console.md:85, 17-24-console-layout.md:41]

#### console_toggle_place_test.go (파일 전체 삭제)
- 지움: `TestConsoleToggleInPlace`, `TestConsoleGraphSearch` (함수 전체, 근거 a: std:930-931,947 / route:317-321,330-333 / graph:109-111,122-123 / table:526-528 / cols:90 / tool:38,66; d: 옛 CSS 부재)
- 옮김: `TestConsoleToggleInPlace` 사용현황 목록을 열어도 summary 제자리(펼침·접힘), 접기 버튼 제자리 → std (overlayChecks usage list, shellInteraction, ≈5줄) [docs/design/toggle-in-place.md §0] (DESIGN 불일치: §2의 `#collapse{order:-1}`, `#quota-list` border 1px·radius 10px 대신 현재 `#collapse{flex:none}`, border 0·`--r-lg`. 현재 코드를 고정)
- 옮김: `TestConsoleToggleInPlace` 그래프 보기에서도 검색란 보임 → tool (≈1줄) [docs/design/toggle-in-place.md §0] (DESIGN 불일치: §2의 match 점선 outline 대신 현재 accent-soft 배경. std:930이 현재를 고정)
- 옮김: `TestConsoleGraphSearch` 계약 0 엔진 버튼 순서(run-toggle이 늘 맨 오른쪽)와 `.run-toggle` 같은 폭 → toast (≈4줄) + std (≈1줄) [docs/design/toggle-in-place.md §0]

#### console_until_icon_test.go (파일 전체 삭제)
- 지움: `TestConsoleInboxLabels`, `TestConsoleUntilIcon` (함수 전체, 근거 a: cols:34,88-89 / std:19-22,45,49,247)
- 옮김: `TestConsoleInboxLabels` 생성 접두 이모지 제거·사용자 이모지 제목 유지, `.inbox-kind` 라벨(structure→구조 검토) → toast (`run('paintInbox(...)')`, ≈10줄) [docs/core/design/17-11-console.md 알림 표]
- 패치: `TestConsoleInboxLabels`는 `consoleTextSection`으로 console.js를 잘라 `runDesignJS`로 실행한다. 옮기면 이 slicing은 사라진다
- 옮김: `TestConsoleUntilIcon` heldRun 힌트 `멈춤 · 시작하면 이어 감`·진행 아이콘, until 버튼 라벨(stopped/running/until 범위 안·밖) → cols (≈6줄) [docs/design/until-icon.md:14-15,52-53] (DESIGN 불일치: 문자 `❚❚`/`▶|` 대신 현재 SVG 아이콘)
- 옮김: `TestConsoleUntilIcon` hover 미리보기 띠가 in-scope 띠·선택 행과 다른 색 → std (계약 0 until fixture, ≈4줄) [docs/design/until-icon.md:16] (DESIGN 불일치: `--preview` 토큰은 은퇴했고 현재 미리보기는 `--bg-hover`)

#### manual_reload_test.go
- 지움: `TestEngineReloadAssets` (함수 전체, 근거 a: menu:36,50-54,57)

#### ui_test.go
- 줄임: `TestUIServesStatusLogAndRunState` — 남는 것: 제목·status·log·run 라우트. 지울 줄 76-80(a: std 모든 방문, table:539가 같은 index 부팅)
- 남김: `TestUIRejectsForeignHost` 169 `/` 본문 == `consoleIndex` 라우트 비교
