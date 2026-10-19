# MCP와 비서 설정을 각자 탭으로 나누고 비서에 이름과 사진을 준다 (assistant-profile)

## 0. 결과

사용자 요청(2026-10-19): "provider 계정 설정에 MCP와 비서가 왜 있는지 모르겠어. MCP 설정 따로, 비서 설정 따로 놔야지. 비서의 설정값은 개발자가 아니라 유저가 알아보기 좋게 해야 하고, 이름도 설정해줄 수 있어야 해. 프로필 사진도 등록해주자."

- 설정 메뉴는 `Provider 계정 | Role·모델 | 병렬 수·코드 예산 | MCP | 비서 | 알림`이다. `/settings/mcp`, `/settings/assistant`가 새 화면 경로다. Provider 계정 탭에는 계정 표와 Jev 키만 남는다.
- MCP 탭은 지금의 MCP 절을 그대로 옮긴다. 안내문은 "서버를 추가하면 설계 채팅과 비서가 이 도구를 씁니다."로 고치고, 머리의 파일 경로는 `.theora/config/mcp.json`이다.
- 비서 탭은 개발자 용어 없이 읽힌다. 머리에 설정 파일 경로를 보이지 않는다. 위에서부터:
  1. **비서 사용** 토글(지금처럼 누르면 바로 저장). 꺼져 있으면 "켜면 콘솔 비서 화면과 Telegram에서 PC 작업을 부탁할 수 있습니다." 한 줄만 보인다. 끄기 확인 문구는 "비서를 끌까요? 이름·사진·작업 폴더·허락 규칙이 모두 삭제됩니다."이다.
  2. **프로필**: 둥근 사진(없으면 지금의 채팅 아이콘), `사진 바꾸기`·`사진 삭제`, 이름 입력(빈칸이면 `비서`, 최대 20자). 사진은 고르거나 삭제하는 즉시 저장한다(비서가 켜져 있을 때만 보이므로 꺼진 상태 업로드는 없다).
  3. **작업 범위**: 두 선택 카드.
     - `안전 모드 (권장)` — "파일은 작업 폴더 안에서만 바로 고치고, 밖은 먼저 물어봅니다. 명령은 보통 작업 폴더에만 쓸 수 있는 보호 상자 안에서 실행합니다. 보호 상자 밖 실행은 아래 규칙대로 허락·질문·차단합니다."
     - `자유 모드` — "파일을 어디서든 바로 고칩니다. 명령도 보호 상자 없이 실행합니다."
     - 두 카드 아래 공통 한 줄: "명령과 MCP 쓰기 도구는 어느 모드든 아래 규칙대로 허락·질문·차단합니다. MCP 읽기 도구는 묻지 않고 씁니다. 큰 파일 쓰기와 외부 글을 읽은 뒤의 행동은 항상 먼저 물어봅니다."
     - 근거(현재 동작, 바꾸지 않는다): `agent.Decide`의 write는 unrestricted이거나 지정 폴더 안이면 허용, 그 밖은 묻기, Large·tainted는 묻기. 명령은 sandbox이고 outside가 아니면 Low 무결성으로 실행한다.
  4. **작업 폴더**: 목록과 삭제, "폴더 경로 붙여넣기 (예: D:\문서\메모)" 입력과 `추가`. 없는 폴더는 저장 때 "이 폴더를 찾을 수 없습니다: <경로>"로 알린다.
  5. **외부 글 경계**: 3단계 슬라이더 `엄격 | 보통 | 느슨` = detect_threshold `0.5 | 0.8 | 0.95`(기본 보통). 설명: "웹 페이지·메일 같은 외부 글에 숨은 지시가 있으면 막습니다. 엄격할수록 더 자주 막습니다." 세 값 밖의 저장 값은 `직접 지정 (0.7)`로 보이고 슬라이더를 움직이기 전까지 그대로 저장된다.
  6. `저장` 버튼: 이름·작업 범위·작업 폴더·외부 글 경계를 한 번에 저장한다(기존처럼 명시 저장). 토글·사진·규칙은 각자 즉시 저장한다.
  7. **허락 규칙** 표: `이럴 때 | 실행 방식 | 어떻게 | 삭제`.
     - 이럴 때: 명령은 "`git status`로 시작하는 명령", MCP 쓰기는 "MCP 서버 `<서버>`의 도구 `<도구>` 사용"(저장 이름 `mcp__<서버>__<도구>`에서 첫 `__`로 나눈다. 이 형식이 아니면 이름 원문).
     - 실행 방식: 명령 규칙은 outside=false면 `일반 실행`, true면 `보호 상자 밖 실행 요청`, MCP 규칙은 `—`. 표 아래 한 줄: "안전 모드에서 일반 실행은 보호 상자 안에서 돌고, 자유 모드에서는 둘 다 상자 없이 돕니다. 규칙은 적힌 실행 방식에만 맞습니다."(근거: `Decide`는 outside를 정확히 비교하고, Low 무결성은 sandbox이며 outside가 아닐 때만이다.)
     - 어떻게: `바로 허락 | 매번 묻기 | 항상 막기`.
     - 추가 폼: 종류(`명령`/`MCP 쓰기 도구`), 대상(명령은 공백으로 나눈 글 `git status`, 큰따옴표로 묶은 부분은 한 인자; MCP 도구는 서버 선택(`/api/mcp`의 서버 이름)과 도구 이름 입력(그 서버의 `tools` 목록 datalist)으로 받아 `mcp__<서버>__<도구>`로 저장), 실행 방식 선택 `일반 실행 | 보호 상자 밖 실행 요청`(명령만), 어떻게. JSON 입력은 없다. 기존 API `/settings/assistant/rule`과 저장 형식은 그대로다.
     - 안내: "MCP 규칙은 쓰기 도구에만 적용됩니다. 맞는 규칙이 여러 개면 막기 > 묻기 > 허락 순입니다. 맞는 규칙이 없으면 물어봅니다. 인터넷에서 내용을 받아오는 명령(curl 등)은 '바로 허락'하지 마세요."
- 비서 이름과 사진은 사이드바·하단 메뉴의 비서 링크(사진이 있으면 아이콘 자리에 20px 원형 사진), 비서 화면 제목, 비서 답 머리(28px 사진 + 이름)에 쓰인다. 비서는 턴 입력에서 자기 이름을 받아 그 이름으로 대화한다.
- Telegram 문구는 바꾸지 않는다. 봇의 이름·사진은 @BotFather 설정이고, 승인 답장 인식이 고정 머리 `🔐 비서 승인 요청`에 묶여 있다.

## 1. 부족한 것

1. `config.Assistant`에 이름이 없다. `SaveAssistantSettings`·`/settings/assistant`가 이름을 받지 않는다.
2. 사진을 올리고·지우고·읽는 경로가 없다.
3. 비서 턴 입력(`core/engine/assistant.go assistantMessage`의 `# Turn`)에 이름이 없다.
4. `views.js settings()`가 accounts 탭에 MCP 절과 비서 절을 함께 그린다. 설정 메뉴·셸 경로에 mcp·assistant 탭이 없다.
5. `views.js assistantSettings()`가 sandbox·detect_threshold·JSON 배열 대상 같은 개발자 표기를 쓴다.
6. 비서 nav·화면 제목·답 머리가 고정 `비서`와 채팅 아이콘이다.

## 2. 서버 계약 (Task 1)

- `assistant.name`: 선택 문자열. 앞뒤 공백을 자르고 1~20 rune, 제어 문자 금지. 빈 값은 키를 빼고 저장하며 표시 이름은 `비서`다. `SaveAssistantSettings`가 mode·folders·threshold와 함께 name을 저장하고 rules는 지금처럼 보존한다. 끄면 지금처럼 assistant 키 전체를 지운다.
- 사진 파일은 `.theora/data/assistant-avatar` 하나(0600, temp+rename)다. 설정이 아니라 상태 파일이다.
  - `POST /settings/assistant/avatar`: 본문이 이미지 원문. 1 MiB 이하, `http.DetectContentType`이 `image/png`·`image/jpeg`·`image/webp`일 때만 저장한다. SVG·그 밖은 400. 비서가 꺼져 있으면 409.
  - `POST /settings/assistant/avatar/delete`: 파일을 지운다. 없으면 그대로 200.
  - `GET /api/assistant/avatar`: 저장된 파일을 sniff한 Content-Type, `X-Content-Type-Options: nosniff`, `Cache-Control: no-cache`로 준다. 없으면 404. 기존 `/api/assistant`와 같은 Sec-Fetch-Site 보호를 받는다.
  - 두 POST는 `consoleWritePath`에 등록해 기존 Origin·Sec-Fetch-Site 검사를 그대로 받는다. `console_write.go write()`의 64 KiB 본문 제한은 업로드 경로만 1 MiB로 두고, 업로드 본문은 JSON 디코드 없이 원문을 쓴다.
  - 비서 끄기 저장이 성공하면 사진 파일도 지운다. 삭제 실패는 저장을 되돌리지 않고 warnings에 넣는다.
- `/api/settings`의 assistant 공개 값에 `avatar`(사진 파일 mtime 나노초 문자열, 없으면 빈 문자열)를 더한다. UI는 `/api/assistant/avatar?v=<avatar>`로 캐시를 깬다.
- 셸 경로 `/settings/mcp`, `/settings/assistant`를 `/settings/*` 화면 목록에 더한다. `/settings/assistant`는 이미 POST 쓰기 경로이므로 `ui.go uiMethod`에서 `/settings/roles`처럼 `GET, POST`로 판정하고 GET은 셸을 준다. 서버 셸의 비서 nav 링크 글자는 저장된 이름(없으면 `비서`)이다.
- 비서 턴 `# Turn` 블록에 `이름: <name>` 한 줄을 더한다(없으면 `비서`). 역할 계약 파일은 바꾸지 않는다.

## 3. Task

### assistant-profile-server — 비서 이름·사진 저장과 설정 탭 경로를 만든다

읽을 것: 이 문서 §0~3, DESIGN §11.5(`docs/core/design/11-config.md`), §18의 18.9 계정·18.11 HTTP 경로(`docs/core/design/18-console.md`), §12.10(`docs/core/design/12-roles.md`), §3(`docs/core/design/03-budgets.md`)의 상태 파일 문장, docs/core/IMPLEMENTER-BRIEF.md.

구현: §2 서버 계약. 기존 `core/config/assistant.go`, `cmd/theora/console_assistant_settings.go`, `cmd/theora/console_api.go`, `cmd/theora/console_write.go`, `cmd/theora/ui.go`, `cmd/theora/console_settings.go`, `cmd/theora/console_assistant.go`(nav 셸), `core/engine/assistant.go`를 고친다. 새 package·dependency·추상화를 만들지 않는다. 이미지 변환·크기 조절은 서버에서 하지 않는다. DESIGN §11.5에 name, §18.11 표에 새 경로, §3의 상태 파일 문장에 assistant-avatar, §12.10에 턴 입력 이름을 현재 동작으로 적는다. 생산 변경 약 120~160줄. 전체 검사는 gate가 한다.

완료 조건:
- name 검증(공백만·21자·제어 문자 거부, 앞뒤 공백 자름, 빈 값은 키 없음)과 rules 보존을 config 테스트로 확인한다.
- 실제 콘솔 핸들러로 PNG·JPEG·WebP 저장 → GET 200·sniff Content-Type·nosniff, SVG·텍스트·1 MiB 초과 400, 꺼진 비서 409, 삭제 뒤 404, 끄기 저장 뒤 사진 파일 없음을 확인한다.
- `/api/settings` assistant.avatar가 사진 유무·교체에 따라 바뀐다.
- `GET /settings/mcp`·`GET /settings/assistant` 셸 200(기존 `POST /settings/assistant` 저장도 그대로), 셸 nav 링크 글자가 저장 이름을 따른다.
- 비서 턴 packet의 `# Turn`에 이름 줄이 있다(이름 없음은 `비서`).
- name·nav·턴 입력 검사는 `docs/core/TESTS.md`의 기존 계약(HarnessConfiguration·ConfigWrites·AssistantTurn 등)의 테스트 안에 넣는다. 사진 경로는 새 외부 약속이므로 TESTS.md `cmd/theora`에 `AssistantAvatar — 비서 사진은 PNG·JPEG·WebP 1 MiB 이하만 저장하고 sniff한 형식·nosniff로 읽으며 삭제·비서 끄기 뒤에는 없다 — DESIGN §18.11`을 더하고 `TestAssistantAvatar` 하나로 검사한다. `core/policy/tests_test.go`의 cmd/theora 상한은 같은 diff에서 측정값으로 올린다(DESIGN §3.3, 2026-10-19 사용자 결정 — T-668 질문 답).

변경 허용 경로:
- `core/config/assistant.go`
- `core/config/contracts_test.go`
- `core/policy/tests_test.go`
- `docs/core/TESTS.md`
- `core/engine/assistant.go`
- `core/engine/contract_assistant_test.go`
- `cmd/theora/console_assistant_settings.go`
- `cmd/theora/console_assistant_settings_contract_test.go`
- `cmd/theora/console_assistant.go`
- `cmd/theora/console_assistant_contract_test.go`
- `cmd/theora/console_api.go`
- `cmd/theora/console_write.go`
- `cmd/theora/ui.go`
- `cmd/theora/console_settings.go`
- `cmd/theora/console_contract_test.go`
- `docs/core/design/03-budgets.md`
- `docs/core/design/11-config.md`
- `docs/core/design/12-roles.md`
- `docs/core/design/18-console.md`

touches: `core/config/assistant.go`, `core/engine/assistant.go`, `cmd/theora/console_assistant_settings.go`, `cmd/theora/console_assistant.go`, `cmd/theora/console_api.go`, `cmd/theora/console_write.go`, `cmd/theora/ui.go`, `cmd/theora/console_settings.go`, `docs/core/design/03-budgets.md`, `docs/core/design/11-config.md`, `docs/core/design/12-roles.md`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`, `core/policy/tests_test.go`. deps: 없음.

brief — 왜: 비서에 사용자가 정한 이름과 사진을 주고 MCP·비서 설정을 각자 화면으로 나눈다. 무엇을: name 설정, 사진 업로드·삭제·읽기 경로, 새 설정 셸 경로, 턴 입력 이름. 어떻게: 기존 비서 설정 저장·콘솔 라우팅을 고치고 실제 핸들러로 검증한다.

### assistant-profile-ui — MCP·비서 탭을 나누고 비서 설정을 쉬운 말로 다시 그린다

읽을 것: 이 문서 §0~3, DESIGN §18의 18.9(`docs/core/design/18-console.md`), §20의 비서 화면(`docs/core/design/20-design-chat.md`), `docs/core/ui-design-standard.md`, docs/core/IMPLEMENTER-BRIEF.md.

구현: `views.js settings()`의 메뉴·탭 분리, `assistantSettings()`·`assistantRules()`를 §0의 비서 탭으로 다시 쓴다. 기존 저장·규칙 API(`/settings/assistant`, `/settings/assistant/rule`)와 MCP 화면 함수(`mcpContent`)를 재사용한다. 슬라이더는 Role·모델 탭의 기존 단계 슬라이더를 재사용한다. 사진은 `<input type="file" accept="image/png,image/jpeg,image/webp">`로 고르고 canvas로 가운데를 정사각형으로 잘라 256×256 PNG로 줄인 뒤 업로드한다. 사진·이름을 nav(console.js의 비서 링크 갱신)·비서 화면 제목·답 머리(design.js)에 쓴다. 이미지는 `alt`에 이름을 넣는다. DESIGN §18.9의 비서·MCP 문단을 현재 동작으로 고친다. 새 dependency·프레임워크를 만들지 않는다. 생산 변경 약 180~230줄. 전체 검사는 gate가 한다.

완료 조건:
- 실제 console.js·views.js·design.js를 기존 Node DOM fixture로 실행해: accounts 탭에 MCP·비서 절 0개, mcp 탭에 MCP 표, assistant 탭에 §0 1~7 항목이 있고 sandbox·unrestricted·detect_threshold·JSON 같은 글자가 화면 글에 없다.
- 명령 대상 `git "my file" status` → `["git","my file","status"]`, MCP 서버 `github`·도구 `create_issue` → `["mcp__github__create_issue"]`로 규칙 추가 요청을 보낸다. 실행 방식 `보호 상자 밖 실행 요청` → outside=true. 표에 쉬운 말 행으로 보인다.
- 슬라이더 3단계가 0.5/0.8/0.95로 저장되고, 0.7 저장 값은 `직접 지정 (0.7)`로 보이며 움직이지 않으면 0.7 그대로 저장된다.
- 저장 버튼 요청에 이름·mode·folders·detect_threshold가 실리고, 사진 선택 → 저장 버튼 없이 256×256 PNG 업로드 요청 1회, 삭제 요청, 이름 저장 뒤 같은 문서의 nav 글자·비서 화면 제목·답 머리가 이름과 사진을 따른다.
- 끄기 확인 문구가 §0과 같다.
- 영향을 받는 기존 계약(`console_assistant_settings_test.mjs`, `console_mcp_test.mjs`, `console_account_table_test.mjs` 등)을 맞춘다. 문자열 소스 검사만으로 DOM 동작 검증을 대신하지 않는다.
- 검사는 `docs/core/TESTS.md`의 기존 계약 테스트 안에 넣는다. cmd/theora 테스트 상한을 넘으면 먼저 같은 동작을 중복 검사하는 기존 줄을 줄이고, 그래도 넘으면 DESIGN §3.3대로 TESTS.md 계약 `AssistantSettingsView — 비서 설정 탭은 사용자 말로 그리고 이름·사진을 nav·비서 화면에 쓴다 — DESIGN §18.9`와 그 이름의 테스트를 더하고 상한을 측정값으로 올린다.
- 화면 크기·light/dark 렌더링은 gate·구현 완료 조건이 아니다(사용자 2026-10-17: UI 모양은 테스트하지 않는다). 착륙 뒤 운영 세션이 브라우저로 1440×900·390×844, light/dark에서 비서·MCP 탭을 본다(미실행, 운영자 담당). 구현자는 렌더링 완료를 주장하지 않는다.

변경 허용 경로:
- `cmd/theora/console/console.js`
- `cmd/theora/console/views.js`
- `cmd/theora/console/design.js`
- `cmd/theora/console/console.css`
- `cmd/theora/console/index.html`
- `cmd/theora/console_assistant_settings_test.mjs`
- `cmd/theora/console_assistant_settings_contract_test.go`
- `cmd/theora/console_assistant_test.mjs`
- `cmd/theora/console_mcp_test.mjs`
- `cmd/theora/console_mcp_contract_test.go`
- `cmd/theora/console_account_table_test.mjs`
- `cmd/theora/console_project_route_test.mjs`
- `cmd/theora/console_engine_menu_test.mjs`
- `core/policy/tests_test.go`
- `docs/core/TESTS.md`
- `docs/core/design/18-console.md`
- `docs/core/design/20-design-chat.md`

touches: `cmd/theora/console/console.js`, `cmd/theora/console/views.js`, `cmd/theora/console/design.js`, `cmd/theora/console/console.css`, `docs/core/design/18-console.md`. deps: `assistant-profile-server`.

brief — 왜: 계정 탭에 섞인 MCP·비서 설정을 나누고, 비서 설정을 사용자 말로 바꾸고, 이름·사진을 보이게 한다. 무엇을: 설정 탭 분리, 비서 탭 재작성, 사진 업로드, 이름·사진 표시. 어떻게: 기존 설정 화면 함수와 API를 고치고 실제 DOM fixture와 두 viewport로 검증한다.

## 4. 범위 밖

Telegram 문구·봇 프로필, 비서 설정의 자동 저장 전환, 사진 편집기(확대·이동), 끄기 때 이름·사진을 남기는 동작, 역할 계약 파일 변경.
