# 비서 설정 변경이 현재 화면의 탐색 링크에 즉시 반영된다

## 0. 결과와 근거

pc-assistant(G-208)/assistant-settings 및 goal-review의 미해결 결함에 대한 작은 후속 Goal이다. 2026-10-18 운영자 보고: 후보 f1f937236fc3와 같은 현재 설정 코드에서 임시 HOME·프로젝트·DB의 assistant=nil /settings/accounts를 실제 Browser로 열었을 때 비서 anchor는 0개였다. UI에서 켜기 저장 후 저장됨·기본 규칙 둘·GET /api/assistant 200인데도 현재 문서의 링크는 계속 0개였다(settings-nav-before-fix.json). 운영자가 보고한 원인은 서버의 off shell anchor 제거와 client의 기존 anchor hidden 토글이다. Maestro는 이 관측을 직접 실행하지 않았다.

기존 docs/design/pc-assistant.md §0·§1·§2 assistant-console 및 assistant-settings가 정한 기능만 바로잡는다. 켜기 성공 직후 새로고침 없이 비서 링크가 생기고 그 링크로 /assistant에 이동한다. 끄기 성공 뒤 링크가 제거되고 API는 409다. 취소·잘못된 입력은 저장 설정과 nav를 바꾸지 않으며 반복 전환에도 링크가 중복되지 않는다. 새 제품 범위·권한·dependency·추상화·프레임워크는 없다.

## 1. 부족한 것

초기 비서 anchor가 없는 서버 shell에서 켜기 저장 후의 nav 생성과 그 경계를 검증하는 DOM/API 회귀 검사가 필요하다. 처음부터 anchor가 있는 mock만으로는 이 결함을 잡을 수 없다. 기존 Goal의 done 상태나 읽기 전용 Goal 리뷰 성공은 운영자가 관측한 결함의 해결 증거가 아니다.

## 2. Task

### settings-nav — 초기 꺼짐 화면에서도 비서 탐색 링크를 갱신한다

읽을 것: 이 문서, docs/design/pc-assistant.md §0·§1·§2 assistant-console/settings, DESIGN §3.2·§3.3 및 §17.3, docs/core/IMPLEMENTER-BRIEF.md. 기존 console.js·views.js·design.js, console_assistant.go의 assistantNav, ui.go의 uiHandlerSignals, console_assistant_settings_test.go·.mjs, console_project_route_test.mjs와 console_table_test.go의 consoleModuleDir를 필요한 부분만 읽는다. docs/core/TASKS.md의 공통 gate·독립 리뷰 조건을 유지한다.

구현: 기존 client 설정 저장 성공 경로에서 초기 off shell에 없는 비서 anchor를 가장 단순하게 생성하고, 끄기 성공 뒤 제거한다. 기존 nav 위치·표시·프로젝트 경로·클릭 라우팅을 재사용하고 반복 저장에도 중복시키지 않는다. 취소나 실패 때는 저장된 enabled 상태와 nav를 바꾸지 않는다. 서버의 off shell 필터·API 409·설정 저장과 승인 경계는 바꾸지 않는다. 새 abstraction/framework/package/dependency를 만들지 않는다.

검증: 기존 TestConsoleAssistantSettingsDOM과 console_assistant_settings_test.mjs를 강화한다. 별도 TestConsoleAssistantSettingsInitialOffDOM을 추가하여 실제 uiHandlerSignals/assets가 임시 HOME·프로젝트·DB의 assistant=nil 상태에서 제공한 /settings/accounts HTML을 초기 DOM으로 사용하고, 콘솔의 실제 console.js·views.js·design.js를 기존 consoleModuleDir 및 Node DOM/API fixture로 실행한다. 초기 anchor 0개를 확인하고 UI 켜기 저장 → 저장됨·기본 규칙 둘·실제 GET /api/assistant 200·같은 문서에 링크 한 개 출현 → 링크 클릭으로 /assistant 화면 이동을 검사한다. 이후 끄기 확인 취소는 요청/설정/nav를 그대로 유지하고, 확정은 링크 0개·실제 API 409다. 잘못된 폴더 또는 임계값 저장 실패는 저장된 설정과 nav를 바꾸지 않는다. 다시 켜기 및 반복 전환은 활성 링크 정확히 한 개/비활성 0개를 유지한다. API 상태를 가짜 성공 응답으로 대체하지 않는다. 임시 프로젝트의 설정 파일 보존도 확인한다. 기존 규칙·Origin·승인·설정/파일 보존 검사는 유지한다. 새 테스트는 수정 전 결함에서 켜기 후 nav 출현 단언이 실패하도록 한다. 처음부터 anchor가 있는 mock만 사용, 소스 문자열 단언, Node 부재 skip, t.Helper는 금지한다. 공유 fixture 수정은 필요한 실제 초기 HTML·DOM 동작 지원에 한정하고 기존 검사를 삭제하거나 약화하지 않는다.

implementer는 go test ./cmd/theora -run 'AssistantSettings|ConsoleSettings' -count=1 및 공유 fixture 변경 영향 확인을 위한 go test ./cmd/theora -run 'ConsoleProjectRoute|ConsoleAssistant' -count=1을 실행한다. Go 변경은 gofmt하고 git diff --check 및 go run ./cmd/structurecheck -root cmd/theora를 실행한다. 전체 검사는 gate가 한다. 엔진의 vet·전체 suite·독립 리뷰를 유지한다. 이 한 Task의 독립 리뷰가 Goal 리뷰이며 리뷰어는 실제 initial-off shell 경계와 각 수용 조건을 대조한다.

변경 허용 경로: cmd/theora/console/console.js, cmd/theora/console/views.js, cmd/theora/console/design.js, cmd/theora/console_assistant_settings_test.go, cmd/theora/console_assistant_settings_test.mjs, cmd/theora/console_project_route_test.mjs.

touches: cmd/theora/console/console.js, cmd/theora/console_assistant_settings_test.go, cmd/theora/console_assistant_settings_test.mjs, cmd/theora/console_project_route_test.mjs. deps: 없음(기존 기능은 이미 착륙).

범위 밖: 완료 Goal 재시작, main 직접 수정, 운영 config·실사용 폴더·자격값 변경, 중단된 다른 Goal 조작, 엔진 리뷰 packet 결함 수정. 자동 DOM/API 통과를 실제 Browser·PC·Telegram 운영 관측 완료로 주장하지 않는다. 착륙 뒤 실제 UI 재확인은 운영자 몫이다. 등록만으로 기존 실행 범위를 넓히지 않는다.
