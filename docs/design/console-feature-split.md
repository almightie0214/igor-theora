# 콘솔 화면 코드를 기능별 파일로 나눈다 (console-feature-split)

콘솔 화면 코드(JS·CSS·큰 테스트)를 기능별 조각 파일로 나눈다. 서버는 묶음 디렉터리의 조각을 이름순으로 이어 붙여 지금과 같은 주소·같은 바이트로 보낸다. 측정상 효과가 큰 중앙 목록 넷(data-action 분기, 화면 분기, 주소→화면 분기, state 초기값)은 기능이 스스로 등록하게 바꾼다. 그래서 서로 다른 기능을 고치는 Task는 touches가 겹치지 않고 동시에 돈다.

## 0. 결과

사용자 요청(2026-10-22, 대기 중인 콘솔 Task들이 한 줄로 서는 것을 보고):

- "병렬이 가능한데 이상하게 병목이 있는것 같달까...?"
- "기능별 파일로 나눠야지. 이건 console이나 views 뿐만이 아니라, 우리가 병렬작업을 강점으로 놓기 위해서는 모든 부분에서 지켜져야 한다고 봐."
- "일단 기능별로 분할하고, 그 라인 수를 보고 상한을 정하자. 기능별로 나눴는데도 너무 크면 그걸 또 나누긴 해야겠지만 말야. 어쨌든 나누긴 해야돼."
- 승인한 범위: 콘솔 화면 코드를 이 Goal에서 다룬다. Go 쪽 중앙 목록은 분할 뒤 다시 측정해 정한다.
- 결정(설계 리뷰 r1 뒤 측정 결과를 보고): "응. 등록부는 일단 넷까지. 그 후에 분할하면 좀 빨라지겠지. 파일 분할까지 끝나면 그 때 다시 한 번 측정해보자고." 없앨 등록부는 data-action 분기, 화면 분기 `view()`, 주소→화면 분기, state 초기값 넷이다. click·keydown 처리기, 설정 메뉴 분기, import 목록, 갱신 대상 목록은 남긴다.
- 파일 줄 수 상한은 분할 뒤 줄 수를 보고 사용자가 정한다. 이 Goal은 상한을 두지 않는다.
- 결정(등록 뒤): "T-837이 반영되고 나서 g-326을 넣을거야. T-843은 진척이 별로 없을테니 그냥 무시하고 다시 시작해도 돼." 선행은 `project-manage/project-console-manage`(T-837) 하나다. `console-all-projects/any-project-engine`(T-843)은 기다리지 않는다. 등록된 선행은 지울 수 없어서 G-326 `console-feature-files`를 닫고 이 id로 다시 등록한다(같은 설계에 선행만 바뀜).
- 결정(설계 리뷰 r2 중): "LLM까지 쓸 필요 없이 스크립트로 후딱 해버리자고." 연속 구간 자르기는 판단이 없는 작업이므로 Task가 아니라 운영 세션의 스크립트로 한다(§5). 자르는 자리는 "어느정도 의미대로", 즉 기능 덩어리가 시작하는 곳이다.

결과:

- **기능별 조각.** 화면 제어(`console.js`), 표현 함수(`views.js`), 설계 대화(`design.js`), 스타일(`console.css`)은 각각 묶음 디렉터리 아래의 조각 파일이다. 큰 콘솔 테스트 두 개(`console_project_route_test.mjs`, `console_account_table_test.mjs`)는 공용 fixture와 기능별 시나리오 파일로 나뉜다.
- **목록 없이 더하기.** 새 조각 파일을 더해도 서버 허용 목록·`index.html`·진입 import를 고치지 않는다. 새 `data-action`·화면·state 필드를 더해도 그 기능 코드만 고친다.
- **동작은 그대로.** 브라우저가 받는 주소(`/static/console.js`·`/static/views.js`·`/static/design.js`·`/static/console.css`)와 내용이 같다. 자르기는 원문을 연속 구간으로만 자르므로 이어 붙인 결과가 자르기 전 파일과 바이트까지 같다. 등록 Task만 코드를 바꾸며 기존 동작 테스트가 그대로 통과한다.

확인:

1. 리뷰 전 필수(Task마다): `go test ./cmd/theora -run '^(TestHTTPBoundary|TestConsole.*|TestThemeContrast)$' -count=1` exit 0. 결과는 `.theora/evidence/console-feature-split/precheck-main.txt`(현재 main에서 exit 0).
2. 착륙 뒤 운영 관찰(운영 세션, gate 아님):
   - §5 절차로 대기 Task들을 새 조각 경로로 고친 뒤, 열린 Task 사이에서 서로 막는 쌍 수를 센다. 2026-10-22 기준은 13개 Task, 78쌍 중 66쌍이다. 과거 Task 136개 diff로 어림한 값은 파일 단위 91%, 기능별 분할 35%, 등록부 넷 제거 27%다.
   - 조각 파일별 줄 수와 Task별 겹침을 다시 재서 사용자에게 보고한다. 상한과 다음 분할은 사용자가 정한다.
   - UI 재시작 뒤 headless Edge CDP로 보드·상세·설정(역할·모델·계정)·설계 대화·사용량 화면을 1440px·390px에서 분할 전 판본과 나란히 캡처해 비교한다.
3. 전체 검사는 gate가 한다.

## 1. 부족한 것

측정(2026-10-22, main `054af7d2`, `seq ≥ 600`인 Task 227개의 touches):

| 파일 | touches에 나온 Task 수 | 줄 수 |
|---|---:|---:|
| `cmd/theora/console/console.js` | 67 | 3,478 |
| `cmd/theora/console/views.js` | 56 | 1,040 |
| `cmd/theora/console/console.css` | 54 | 1,164 |
| `cmd/theora/console/design.js` | 33 | 1,361 |
| `core/engine/designer.go`(가장 많은 Go 파일) | 22 | 621 |
| `cmd/theora/console_project_route_test.mjs` | 14 | 1,305 |
| `cmd/theora/console_account_table_test.mjs` | 9 | 1,314 |

과거 diff(2026-10-12 이후 `console.js`·`views.js`를 고친 Task 136개, 커밋의 `Task:` 표시로 묶고 바뀐 줄을 최상위 선언에 배정):

| 등록부 | 고친 Task |
|---|---:|
| data-action 분기 `writeAction`·`sendAction` | 35 |
| 주소→화면 분기 `titles`·`applyRoute`·`consolePath`·`listPath` | 31 |
| 화면 분기 `view()` | 29 |
| state 초기값 | 28 |
| click 처리기 / keydown 처리기 | 22 / 15 |
| 설정 메뉴 `settings()` / import 목록 / 갱신 대상 | 14 / 12 / 5 |

- 1-1. **크기 상한 밖의 큰 파일.** 구조 상한(DESIGN §3.1)은 Go에만 적용된다(`docs/core/design/03-budgets.md:7`, `:17-23`). 콘솔 JS·CSS·`.mjs`만 커졌고 거의 모든 콘솔 기능이 같은 네 파일을 touches에 적는다. 2026-10-22 대기 Task 13개 중 12개가 `console.js`나 `views.js`를 적어 동시 실행 한도 6에서 2개만 돌았다.
- 1-2. **파일 이름 허용 목록.** 서버는 `/static/` 이름을 하나씩 적은 목록으로만 보낸다(`cmd/theora/console_api.go:57`의 `uiKnownPath`, `:106-114`의 `consoleRead` switch). DESIGN §18.2도 같은 목록을 적는다(`docs/core/design/18-console.md:24`).
- 1-3. **해시와 읽는 곳이 파일 하나를 가정한다.** 스타일 해시는 `console/console.css` 한 파일이다(`cmd/theora/console_snapshot.go:32`). 테스트 준비 `consoleModuleDir`(`cmd/theora/console_table_contract_test.go:12`)와 `readConsoleAsset`(`cmd/theora/console_shell_contract_test.go:69`), 대비 검사(`cmd/theora/console_theme_contrast_test.go:16`)는 embed 파일을 직접 읽는다. `.mjs` 테스트는 준비된 `console/console.js`·`views.js`·`design.js`·`console.css`를 읽는다(예: `console_usage_panel_test.mjs:10`, `console_theme_test.mjs:128`, `console_toast_test.mjs:230`, `console_account_table_test.mjs:11`).
- 1-4. **중앙 목록 넷.** 기능을 더할 때마다 같은 자리를 고친다.
  - data-action: `writeAction`(`console.js:3087`)과 `sendAction`(`:3151`)이 `if(action==='…')`를 이어 붙인다.
  - 화면: `view()`(`console.js:1432`)가 화면마다 분기한다.
  - 주소→화면: `titles`(`console.js:343`), `applyRoute`의 `screen=` 삼항 사슬과 화면 이름 목록들(`:367`, `:381-387`), `consolePath`의 경로 목록(`:435-437`).
  - state 초기값: `state` 선언과 `Object.assign(state,{…})`(`console.js:7-9`)에 모든 기능의 필드가 모여 있다.
- 1-5. **큰 테스트가 fixture와 시나리오를 섞는다.** `console_project_route_test.mjs`는 DOM·API fixture와 시나리오를 한 파일에 두고, `process.argv[2]`로 일부를 건너뛴다(`:375`, `:901-902`, `:1182`). 다른 테스트는 이 파일을 import하므로(`console_account_table_test.mjs:4` 등 Go 호스트 17곳) import할 때마다 route 시나리오가 함께 돈다. export는 `:1080` 근처에 있다. `console_account_table_test.mjs`도 준비와 시나리오 단언이 1행부터 섞여 있다(`:11-20`, `:119-131`).
- 1-6. **`design.js`는 함수 하나다.** `create`(`design.js:136`)가 1,227줄이고, 테스트가 `create`를 여러 번 새로 만든다(`console_chat_test.mjs:25`, `console_rows_test.mjs:172`, `console_restart_test.mjs:85`).
- 1-7. **원칙이 문서에 없다.** 구조 정책은 "파일 수보다 변경 이유의 수"만 말한다(`docs/code-structure-policy.md:71`).

## 2. 설계

### 2.1 묶음

- 묶음은 `cmd/theora/console/<자산 이름>.d/` 디렉터리다(예: `console.js.d/`, `console.css.d/`). 조각 이름은 `NN-<기능>.<확장자>`(두 자리 순번)다.
- 서버는 `/static/<자산 이름>` 요청에 `console/<자산 이름>.d/`가 있으면 그 안의 파일을 이름순으로 **그대로 이어 붙여**(구분자 없음) 보내고, 없으면 `console/<자산 이름>` 파일을 보낸다. 둘 다 없거나, 확장자가 `.js`·`.css`·`.txt`가 아니거나, 이름에 `/`가 있으면 404다. MIME은 확장자로 정한다. `uiKnownPath`도 같은 판정(보낼 것이 있는가)을 쓴다. 이름 목록은 없앤다.
- 묶음 넷: `console.js.d/`, `views.js.d/`, `design.js.d/`, `console.css.d/`. 주소와 `index.html`은 바뀌지 않는다. `elk.bundled.js`·`graph.js`·`table.js`·`execution.js`·`theme.js`·`elk-license.txt`는 파일 그대로다.
- 이어 붙인 결과가 한 모듈·한 stylesheet다. 조각 사이에 import는 없고 import 문은 첫 조각에만 있다. 조각 하나가 혼자 완결된 JS일 필요는 없다(`design` 묶음은 `create` 본문을 나눈다).
- 해시: 스타일 해시는 `console/console.css.d/` 아래 전체, 페이지 해시는 그 밖의 `console/` 아래 전체다(경로와 내용).
- 읽는 곳: `readConsoleAsset`·`consoleModuleDir`·대비 검사는 서버와 같은 production 함수로 자산을 읽는다. `consoleModuleDir`는 묶음 결과를 준비 디렉터리의 `console/<자산 이름>`에 쓴다. 그래서 `.mjs` 테스트는 지금 경로를 그대로 읽는다. 이어 붙이는 규칙의 구현은 그 함수 하나뿐이다.
- 경로 판정: 옛 경로 `cmd/theora/console/console.js`는 문자열 접두라서 `console.js.d/…`를 덮는다(`core/graph/spec.go:366`의 `CoversPath`, `core/graph/ready.go:136`의 `TouchesOverlap`). 그래서 옛 allowed를 가진 Task도 새 조각을 고칠 수 있고, 옛 touches를 가진 Task는 그 묶음 전체와 겹치는 것으로 보수적으로 막힌다.

### 2.2 등록부 넷

`console.js.d/00-console.js` 안에서(아직 자르기 전) 바꾼다. 등록 함수와 처리는 파일 앞쪽에 둔다. 각 기능의 state 기본값은 한 줄 문장 `Object.assign(state,{…});` 하나로, 그 기능의 시작 표시(§2.3 표) 줄 바로 위에 둔다. 표시에 붙어 있던 주석은 그 문장 위에 그대로 둔다. 동작·화면 등록 문장은 그 기능의 시작 표시와 다음 시작 표시 사이에 둔다. 그래서 §2.3의 연속 구간 자르기가 이 문장들을 그 기능 조각으로 데려간다.

- **state 초기값.** `state` 선언에는 여러 기능이 함께 쓰는 필드만 남긴다. 기능 하나만 쓰는 필드는 그 기능의 시작 표시 바로 앞 `Object.assign(state,{…})`로 옮긴다. 값은 바꾸지 않는다. 다만 모듈 평가 중 그 자리보다 앞에서 **읽거나 쓰는** 필드는 옮기지 않는다. 예를 들어 `state.quota`는 `console.js:466` 근처에서 저장값으로 복원되므로, 기본값을 `quotas` 앞으로 옮기면 복원된 값을 다시 덮는다. 이런 필드는 `state` 선언에 남는다. 기본값 → 저장값 복원 → 사용 순서를 지킨다.
- **data-action.** `onAction(name, fn)`은 이름 하나에 처리기 하나다. 같은 이름을 다시 등록하면 예외다. `writeAction`은 등록표에서 이름을 찾아 부르고, 지금 앞뒤에서 하는 공통 처리는 한 번만 한다. 접두로 나누던 `assistant-*`·`mcp-*`는 그 기능이 이름마다 등록한다. `sendAction`의 POST 이름들도 같은 표에 등록한다. 지금 `if` 사슬의 검사 순서 차이로만 생기는 결과는 없다(이름은 서로 같지 않음).
- **화면.** `onScreen(name, def)`로 화면을 등록한다. `def`에는 제목, 주소 판정(`match(route, query)`), 머리 도구 표시(`counts`·`pageTools`·`summary`·`search` 여부), 화면에 들어올 때 처리(`enter(previous)`), 그리기(`draw(serial, redraw)`), 콘솔이 가로채는 주소(`paths`)가 있다.
  - `applyRoute`는 등록된 화면의 `match`를 등록순으로 물어 첫 화면을 고르고, 맞는 것이 없으면 `tasks`다. 지금 삼항 사슬의 순서(compare → design → settings → 상세 → 나머지)를 등록 순서로 지킨다.
  - `titles`, `$('counts').hidden=…` 같은 화면 이름 목록, `view()`의 화면 분기, `consolePath`의 경로 목록은 등록값에서 계산한다. `view()`는 공통 앞부분(취소된 읽기 기다리기, 프로젝트 목록, `browseHeader`) 뒤에 그 화면의 `draw`를 부른다.
  - 화면 하나를 더하는 일은 그 화면의 등록 하나만 더하는 것이다.
- 남기는 것: click·keydown 처리기, 설정 메뉴 `settings()`, import 목록, 갱신 대상 목록. 이벤트 순서(정렬 capture 뒤 안내 갱신, Escape 소비 순서)를 바꾸지 않는다.

### 2.3 연속 구간 분할

자르기는 운영 세션의 일회용 스크립트가 한다(§5, Task 아님). 원문을 **연속 구간으로만** 자르므로 조각을 이름순으로 이어 붙인 결과는 자르기 직전 파일과 바이트까지 같다. 그래서 실행 순서·listener 등록 순서·cascade가 그대로다. 한 기능이 원문 두 곳에 있으면 조각도 둘이다. 조각을 합치거나 함수를 옮기는 일은 이 Goal에서 하지 않는다(측정 뒤 정한다). 20줄이 안 되는 구간(요청 함수 `get`·`post` 등)은 표에 두지 않아 앞 조각에 붙는다.

자르는 자리는 아래 **시작 표시**(그 기능 덩어리가 시작하는 선언·선택자)다. 조각의 첫 줄은 표시에서 위로 올라가며 정한다. 바로 위 줄이 `Object.assign(state,` 로 시작하는 한 줄 기본값 문장(§2.2)이면 포함하고, 그 위로 이어진 주석 줄을 모두 포함한다. 조각은 다음 조각의 첫 줄 바로 앞에서 끝난다. 표시는 자르는 시점의 파일에 있는 이름이다. 그 사이 다른 Task가 더한 코드는 들어간 구간의 조각에 속한다. 표시가 없으면 이웃 조각으로 합친다. 스크립트는 자른 뒤 이어 붙인 결과가 원본과 같은지 확인하고, 다르면 쓰지 않는다.

`console.js.d/`(이 표시는 §2.2가 끝난 뒤의 파일 기준이다):

| 조각 | 시작 표시 |
|---|---|
| `00-state.js` | 파일 처음(import·`$`·`state`·등록 함수) |
| `02-route.js` | `route` |
| `04-execution.js` | `execution` |
| `06-board-data.js` | `boardData` |
| `08-route-apply.js` | `titles`(또는 그 자리를 대신한 화면 계산) |
| `10-theme.js` | `currentTheme` |
| `12-shell.js` | `sidebarWidth` |
| `14-panels.js` | `clearDetailActions` |
| `18-toast.js` | `closeToast` |
| `20-viewport.js` | `paintIcons` |
| `22-header.js` | `boardColumns` |
| `24-inbox.js` | `inboxTitle` |
| `26-quotas.js` | `quotas` |
| `28-board.js` | `resetTables` |
| `30-goal-board.js` | `ownScope` |
| `32-view.js` | `routeDetail` |
| `34-settings.js` | `applySettingsDrafts` |
| `36-models.js` | `loadSettingsModels` |
| `38-project-panel.js` | `paintPagePanel` |
| `40-accounts.js` | `accountQuotas` |
| `42-roles.js` | `selectedModel` |
| `44-drag.js` | `dragKinds` |
| `46-drops.js` | `roleDropped` |
| `48-refresh.js` | `refresh` |
| `50-detail.js` | `revealDetail` |
| `52-log.js` | `loadLog` |
| `56-settings-save.js` | `readRoles` |
| `60-compare.js` | `drawCompare` |
| `62-dialogs.js` | `accountDialog` |
| `64-assistant.js` | `loadMCP` |
| `66-actions.js` | `writeAction` |
| `68-events.js` | `tableSizing` |
| `70-screen.js` | `panelTables` |

`views.js.d/`:

| 조각 | 시작 표시 | 조각 | 시작 표시 |
|---|---|---|---|
| `00-theme.js` | 파일 처음 | `22-quota.js` | `quotaReset` |
| `02-markdown.js` | `md` | `24-projects.js` | `numericCell` |
| `04-icons.js` | `icon` | `26-usage.js` | `usageSummary` |
| `08-assistant-turn.js` | `confirmAssistantUndo` | `28-overview.js` | `goalOverview` |
| `10-shell.js` | `dialogShell` | `30-models.js` | `roleEntryBadge` |
| `12-names.js` | `statusNames` | `32-roles.js` | `roleTableOrder` |
| `14-base.js` | `empty` | `34-accounts.js` | `telegramState` |
| `16-board.js` | `boardTable` | `36-compare.js` | `compareNumber` |
| `18-graph.js` | `graphRef` | `40-assistant.js` | `mcpContent` |
| | | `42-cache.js` | `cacheReasons` |
| | | `44-settings.js` | `settings` |

`design.js.d/`:

| 조각 | 시작 표시 |
|---|---|
| `00-templates.js` | 파일 처음 |
| `10-compose.js` | `export function create` |
| `12-panels.js` | `progress`(`create` 안) |
| `14-draw.js` | `draw` |
| `16-contents.js` | `updateContents` |
| `18-assistant.js` | `assistantClocks` |
| `20-progress.js` | `mountProgress` |
| `22-stream.js` | `closeStream` |
| `24-models.js` | `resizeText` |
| `26-files.js` | `paintFiles` |
| `28-choice.js` | `mountChoice` |
| `30-send.js` | `paintSend` |

`console.css.d/`(최상위 규칙 사이에서만 자른다. 참고 줄은 main `054af7d2`):

| 조각 | 시작 표시 | 조각 | 시작 표시 |
|---|---|---|---|
| `00-tokens.css` | 파일 처음 | `28-settings-sections.css` | `.settings-section`(~592) |
| `02-base.css` | `*`(~90) | `30-models.css` | `.model-table`(~639) |
| `04-sidebar.css` | `#sidebar`(~154) | `32-bulk.css` | `#project-operations`(~668) |
| `06-header.css` | `#workspace`(~199) | `36-graph.css` | `.board-graph`(~700) |
| `12-tables.css` | `.table-scroll`(~259) | `38-design.css` | `body[data-screen=design]`(~730) |
| `14-detail.css` | `#detail`(~316) | `44-dense.css` | `b`(~942) |
| `16-log.css` | `#log-pane`(~352) | `46-controls.css` | 공통 조정 주석(~967) |
| `18-settings-menus.css` | `.settings-layout`(~404) | `48-toolbar.css` | `.side-bottom`(~998) |
| `22-providers.css` | `.provider-codex`(~502) | `52-touch.css` | `button` 높이 주석(~1049) |
| `24-projects.css` | `.project-table`(~534) | `54-dialogs.css` | `dialog`(~1083) |
| `26-roles.css` | `.role-table`(~563) | `58-theme-edit.css` | 테마 편집 주석(~1118) |

### 2.4 큰 테스트

- `console_project_route_test.mjs`는 `console_dom_fixture.mjs`(준비만)와 시나리오 파일 `console_route_<기능>_test.mjs`들로 나눈다.
  - fixture에는 import, fake DOM·API·시계, `boot`·`run`·`flush`·`dispatch`·`move`·`back` 같은 준비 함수, 첫 `boot`, 다른 테스트가 import하는 export만 둔다. import할 때 단언이나 시나리오를 실행하지 않는다. `filterBar`·`check`처럼 단언을 담은 함수는 그것을 쓰는 시나리오 파일로 간다(둘 이상이 쓰면 fixture에 export).
  - 시나리오는 지금 `PASS` 단락과 `process.argv[2]` 분기(`rows`·`done-time`·`done-views`) 단위로 나눈다. 인자로 고르던 시나리오는 자기 파일이 되어 인자가 필요 없다. 시나리오 파일은 시작할 때 fixture의 `boot`로 자기 상태를 만든다. 앞 시나리오가 남긴 상태에 기대던 단언은 그 준비를 자기 파일에서 다시 한다.
- `console_account_table_test.mjs`는 같은 fixture를 쓰는 시나리오 파일 `console_account_<기능>_test.mjs`(계정 표·정렬·끌기, 설정 표 budget·MCP·rules, 캐시 카드)로 나눈다. 1~131행의 준비 중 공용인 것은 그 파일들만의 준비 모듈 `console_account_setup.mjs`에 둔다.
- Go 호스트: fixture 이름을 `console_dom_fixture.mjs`로 바꾼다. route·account 시나리오를 돌리던 case는 준비 디렉터리의 `console_route_*_test.mjs`·`console_account_*_test.mjs`를 이름순으로 모두 돌린다(파일 목록을 Go에 적지 않는다).
- 단언 문장은 바꾸지 않는다. 다른 테스트를 돌릴 때 함께 돌던 route 시나리오는 이제 한 번만 돈다.

### 2.5 원칙 문서

- `docs/code-structure-policy.md` §5: "기능 하나를 더하거나 고치는 변경은 그 기능 파일만 고친다. 기능마다 고쳐야 하는 중앙 목록은 측정으로 효과가 확인된 것부터 기능 등록으로 바꾼다. 묶음은 조각을 이름순으로 이어 붙인 한 원문이다(DESIGN §18.1)."
- DESIGN §18.1·§18.2·§18.3: 구현 경계(묶음 디렉터리), `/static/` 판정(§2.1), 해시를 지금 동작으로 고친다. §18.4에 화면 등록(§2.2)을 쓴다.

## 3. 하지 않는 것

1. 파일·함수 줄 수 상한을 JS·CSS·`.mjs`에 두지 않고, 조각 크기를 이유로 더 나누지 않는다. 상한과 다음 분할은 착륙 뒤 측정을 보고 사용자가 정한다.
2. click·keydown 처리기, 설정 메뉴 `settings()`, import 목록, 갱신 대상 목록과 Go 쪽 중앙 목록은 바꾸지 않는다.
3. 자르기는 원문을 자르기만 한다. 함수 이름·동작·문구·스타일 값을 바꾸지 않는다. 자르기 스크립트는 저장소에 넣지 않는다.
4. 모듈 bundler·빌드 단계·새 의존을 들이지 않는다.
5. 자르기와 다른 Goal의 Task 갱신은 이 Goal의 Task가 아니라 §5의 운영 절차다.


## 4. Task

순서: `bundle-serve` → `feature-registry` → `test-split`. 자르기 ①(views·design·style)은 `bundle-serve` 착륙 뒤, 자르기 ②(console)는 `feature-registry` 착륙 뒤 운영 세션이 한다(§5). `feature-registry`는 자르기 ①과 다른 묶음만 고쳐 함께 돈다.

1. **`bundle-serve` — 기능 조각을 이어 붙여 같은 주소로 보낸다** (약 60~100줄) — §2.1, §2.5. 읽을 절: DESIGN §18.1~§18.3, `docs/code-structure-policy.md` §5. 부족한 것: 1-2, 1-3, 1-7.
   - 네 파일을 묶음의 첫 조각으로 옮긴다(`git mv`): `console/console.js` → `console/console.js.d/00-console.js`, `console/views.js` → `console/views.js.d/00-views.js`, `console/design.js` → `console/design.js.d/00-design.js`, `console/console.css` → `console/console.css.d/00-console.css`. 내용은 바꾸지 않는다.
   - `consoleRead`·`uiKnownPath`·`consoleAsset`를 §2.1 판정으로 바꾸고 이름 목록을 지운다. 해시(`console_snapshot.go`), `readConsoleAsset`, `consoleModuleDir`(묶음 결과를 `console/<자산 이름>`에 쓰고, 지금처럼 그 `views.js`의 table import를 바꾼다), 대비 검사의 읽기를 같은 함수로 바꾼다.
   - 완료 조건 테스트(`TestHTTPBoundary`의 `ConsoleRoutesAndHeaders`, `TestConsoleNavigation`의 `ConsoleAssetsOffline`):
     - `/static/console.js`·`/static/console.css` 응답이 각 묶음 디렉터리의 파일을 이름순으로 이어 붙인 바이트와 같고, MIME이 지금과 같다.
     - 묶음에 조각을 하나 더한 fake FS에서 응답에 그 조각이 이름 순서 자리에 들어가고, 이름 목록 수정 없이 200이다.
     - `/static/nope.js`·`/static/console.js.d/00-console.js`·`/static/x.exe`는 404다.
     - 스타일 조각만 바뀌면 스타일 해시만, JS 조각만 바뀌면 페이지 해시만 바뀐다.
     - TESTS.md의 HTTPBoundary·ConsoleNavigation 계약 문장을 고친다.
   - 변경 허용 경로: `cmd/theora/console/`, `cmd/theora/console_api.go`, `cmd/theora/console_snapshot.go`, `cmd/theora/console_table_contract_test.go`, `cmd/theora/console_shell_contract_test.go`, `cmd/theora/console_contract_test.go`, `cmd/theora/console_theme_contrast_test.go`, `docs/core/design/18-console.md`, `docs/code-structure-policy.md`, `docs/core/TESTS.md`.
   - touches: `cmd/theora/console/console.js`, `cmd/theora/console/views.js`, `cmd/theora/console/design.js`, `cmd/theora/console/console.css`, `cmd/theora/console_api.go`, `cmd/theora/console_snapshot.go`, `cmd/theora/console_table_contract_test.go`, `cmd/theora/console_shell_contract_test.go`, `docs/core/design/18-console.md`, `docs/code-structure-policy.md`.
   - deps: `project-manage/project-console-manage`(이미 console.js를 고친 진행 중 worktree가 있어 먼저 착륙한다).

   brief — 왜: 서버가 정적 파일을 이름 목록으로만 보내고 해시·테스트 준비가 파일 하나를 가정해, 파일을 나누면 목록·해시·준비를 매번 고쳐야 한다. 무엇을: `console/<자산 이름>.d/`의 조각을 이름순으로 이어 붙여 같은 주소로 보내고, 해시·테스트 준비·대비 검사가 같은 함수로 읽게 한다. 어떻게: 네 파일을 묶음의 00 조각으로 옮기고, `consoleRead`·`uiKnownPath`의 이름 목록을 "보낼 것이 있는가" 판정으로 바꾸며, `consoleModuleDir`가 묶음 결과를 지금 경로에 쓴다.

2. **`feature-registry` — 화면·동작·state 기본값을 기능이 등록하게 한다** (약 150~250줄) — §2.2, §2.3의 `console.js.d/` 시작 표시. 읽을 절: DESIGN §18.3, §18.4. 부족한 것: 1-4.
   - `console.js.d/00-console.js` 안에서 §2.2의 넷을 바꾼다. 기본값·등록 문장은 §2.2가 정한 자리(시작 표시 기준)에 둔다. 파일은 자르지 않는다(§5의 자르기 ②가 자른다).
   - 완료 조건 테스트(`TestConsoleNavigation`·`TestConsoleQuota`, 지금 `console_project_route_test.mjs`에 단언 추가):
     - 같은 `data-action` 이름을 두 번 등록하면 예외다.
     - fixture에서 화면 하나(제목·경로·`draw`)를 `onScreen`으로 등록하면, 그 주소로 이동했을 때 제목·머리 도구·그리기가 등록값대로 되고 링크 click이 콘솔 이동으로 가로채진다. 다른 파일은 고치지 않는다.
     - localStorage에 `quota`가 `claude`로 저장된 채 부팅하면 `state.quota`가 `claude`다(기본값이 복원을 덮지 않는다).
     - 나머지는 기존 동작 테스트가 단언 수정 없이 통과한다.
   - 변경 허용 경로: `cmd/theora/console/console.js.d/`, `cmd/theora/console_project_route_test.mjs`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`.
   - touches: `cmd/theora/console/console.js.d/`, `docs/core/design/18-console.md`.
   - deps: `bundle-serve`.

   brief — 왜: 과거 Task 136개 중 data-action 분기 35, 주소→화면 분기 31, `view()` 29, state 초기값 28개가 같은 자리를 고쳐, 파일을 나눠도 이 넷이 Task를 묶는다. 무엇을: 동작 이름·화면·state 필드를 그 기능 옆에서 등록하고, 처리 코드는 기능을 더해도 바뀌지 않게 한다. 어떻게: 기능별 기본값은 시작 표시 바로 위 한 줄 `Object.assign(state,…)`로, `onAction`·`onScreen` 등록문은 그 기능 구간 안에 두고, `applyRoute`·`titles`·`consolePath`·`view()`가 등록값에서 계산한다. 평가 중 먼저 쓰이는 필드와 이벤트 처리기는 그대로 둔다.

3. **`test-split` — 큰 콘솔 테스트를 fixture와 기능별 시나리오로 나눈다** (약 40~80줄 Go·준비 코드) — §2.4. 읽을 절: DESIGN §3.3, `docs/core/TESTS.md`의 Console 계약. 부족한 것: 1-5.
   - `console_project_route_test.mjs`를 `console_dom_fixture.mjs`와 `console_route_<기능>_test.mjs`들로, `console_account_table_test.mjs`를 `console_account_setup.mjs`와 `console_account_<기능>_test.mjs`들로 나눈다. fixture를 import하는 테스트와 Go 호스트의 fixture 이름을 고치고, 나뉜 시나리오는 이름 패턴으로 돌린다.
   - 완료 조건: 나누기 전 `console_project_route_test.mjs`(인자 없음·`rows`·`done-time`·`done-views`)와 `console_account_table_test.mjs`가 찍던 `PASS` 줄이 나눈 뒤 각각 정확히 한 번 찍힌다(Go case 로그). 다른 테스트의 `PASS` 줄은 그대로다. 단언 문장은 바뀌지 않는다.
   - 변경 허용 경로: `cmd/theora/console_project_route_test.mjs`, `cmd/theora/console_account_table_test.mjs`, `cmd/theora/console_dom_fixture.mjs`, `cmd/theora/console_route_`, `cmd/theora/console_account_`, `cmd/theora/console_panel_head_test.mjs`, `cmd/theora/console_toolbar_test.mjs`, `cmd/theora/console_graph_interaction_test.mjs`, `cmd/theora/console_board_columns_test.mjs`, `cmd/theora/console_rows_test.mjs`, `cmd/theora/console_restart_test.mjs`, `cmd/theora/console_assistant_test.mjs`, `cmd/theora/console_assistant_settings_test.mjs`, `cmd/theora/console_engine_menu_test.mjs`, `cmd/theora/console_mcp_test.mjs`, `cmd/theora/console_theme_test.mjs`, `cmd/theora/console_toast_test.mjs`, `cmd/theora/console_unread_test.mjs`, `cmd/theora/browser_contract_test.go`, `cmd/theora/console_assistant_contract_test.go`, `cmd/theora/console_assistant_settings_contract_test.go`, `cmd/theora/console_design_contract_test.go`, `cmd/theora/console_engine_menu_contract_test.go`, `cmd/theora/console_mcp_contract_test.go`, `cmd/theora/console_theme_contract_test.go`, `cmd/theora/console_toast_contract_test.go`, `cmd/theora/console_unread_contract_test.go`, `cmd/theora/console_table_contract_test.go`, `docs/core/TESTS.md`.
   - touches: `cmd/theora/console_project_route_test.mjs`, `cmd/theora/console_account_table_test.mjs`, `cmd/theora/console_dom_fixture.mjs`, `cmd/theora/browser_contract_test.go`.
   - deps: `feature-registry`(둘 다 console_project_route_test.mjs를 고친다).

   brief — 왜: 두 테스트가 각 1,300줄이고, route 테스트는 다른 테스트들이 import하는 fixture와 자기 시나리오를 한 파일에 담아 import할 때마다 시나리오가 돌고 거의 모든 콘솔 Task가 함께 고친다. 무엇을: 준비만 담은 fixture를 떼고 시나리오를 기능별 파일로 나눈다. 어떻게: 인자 분기를 파일로 바꾸고, Go case는 이름 패턴으로 시나리오를 모두 돌려 시나리오를 더해도 Go 목록을 고치지 않는다.

## 5. 운영 절차 (운영 세션, Task 아님)

운영 PR의 착륙은 엔진 밖의 사건이고, 엔진은 fetch해야 그것을 본다(DESIGN §15.5의 다시 확인). 그래서 운영 착륙에 기대는 시작(4의 Goal 리뷰, 5의 재개) 전에는 매번 `POST /engine/reload`(콘솔 엔진 메뉴 "다시 확인")로 fetch를 요청하고, 엔진 저장소에서 `git merge-base --is-ancestor <운영 커밋> origin/main`이 성공하는지 확인한 뒤에 시작한다.

이 Goal은 Task별로만 시작한다(`theora start console-feature-split/<task>`). Goal 전체 시작이나 자동시작으로 `goal-review`를 먼저 선택하지 않는다. 자동시작은 지금 OFF이며 전환이 끝날 때까지 켜지 않는다.

1. **등록 때:** 콘솔 화면 파일(`cmd/theora/console/`, `console_project_route_test.mjs`, `console_account_table_test.mjs`)을 touches나 allowed에 가진 다른 Goal의 시작 안 한 Task를 `theora stop <goal>/<task>`로 선택 해제한다. 선행 T-837은 두고 먼저 착륙시킨다. T-843(`console-all-projects/any-project-engine`)은 멈춘 채 두고 5의 재개 대상에 넣는다. 재개하면 엔진은 그 worktree를 이어받아 새 main에 맞추고, 옛 경로 편집과의 충돌은 충돌 round가 푼다(DESIGN §4.3 이어받기). 새 attempt도 같은 worktree를 이어받으므로 진행분을 버리는 수단이 아니다. 운영 세션은 worktree를 지우지 않는다(OPERATOR-BRIEF §7). 풀리지 않아 막히면 진행분을 버려도 된다는 사용자 결정과 함께 사용자에게 올린다. T-837 착륙 뒤 `bundle-serve`만 시작한다.
2. **자르기 ① (`bundle-serve` 착륙 뒤):** `feature-registry`를 시작한다. 동시에 main에서 일회용 스크립트로 `views.js.d/`·`design.js.d/`·`console.css.d/`의 00 조각을 §2.3 표대로 자른다. 스크립트는 이어 붙인 결과가 원본과 같은지 확인한다. 그 커밋에서 `theora gate` exit 0과 독립 리뷰 PASS(이어 붙인 바이트가 같은지, 첫 줄이 기능 덩어리의 시작인지)를 받고 운영 PR로 main에 넣는다.
3. **자르기 ② (`feature-registry` 착륙 뒤):** `test-split`을 시작한다. 동시에 `console.js.d/00-console.js`를 같은 방식으로 잘라 넣는다.
4. **Goal 리뷰:** 자르기 ①·②가 모두 main에 들어가고, 엔진이 두 운영 커밋을 본 것을 위 방법으로 확인한 뒤에 `goal-review`를 시작한다.
5. **재개 (`test-split` 착륙과 자르기 ② 뒤), 두 단계:**
   - 갱신: 그 시점의 등록 목록을 다시 읽어, 콘솔 화면 파일이나 옛 테스트 경로를 touches·allowed에 가진 미완료 Task(1에서 멈춘 Task, 그 미완료 선행, 전환 중 새로 등록된 Task) **모두**를 `goal update`의 `update`로 먼저 고친다.
     - touches: 실제로 고칠 조각 경로와 새 테스트 경로.
     - allowed: 옛 두 테스트 경로를 `cmd/theora/console_dom_fixture.mjs`, `cmd/theora/console_route_`, `cmd/theora/console_account_`(그 Task가 쓰는 것)로 바꾼다. 자산 경로(`cmd/theora/console/console.js` 등)는 접두로 새 조각을 덮으므로 그대로 둔다.
     - spec 끝: "콘솔 파일은 console-feature-split으로 묶음 조각이 되었고 큰 테스트는 fixture와 시나리오로 나뉘었다. spec의 줄 번호와 파일 이름은 그 전 기준이다."
   - 시작: 갱신이 모두 끝나고 엔진이 자르기 ②를 본 것을 확인한 뒤에 `theora start <goal>/<task>`로 다시 시작한다(`start`는 미완료 선행도 고르므로 선행까지 먼저 갱신해 둔다).
6. **측정:** 확인 2를 하고 결과를 `.theora/evidence/console-feature-split/`에 남긴 뒤 사용자에게 보고한다.
