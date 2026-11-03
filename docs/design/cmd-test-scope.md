# cmd/theora 테스트를 검사 대상 가까이로 옮겨 core 변경 gate를 줄인다 (cmd-test-scope)

초안 2026-11-04. 사용자 검토 전. 등록 전에 이 문서의 §2 목록을 확정한다.

## 0. 결과

core 패키지 하나를 고친 Task의 gate에서 `cmd/theora` 테스트가 다음만 돈다: cmd/theora 자신의 코드(main 패키지)를 검사하는 테스트. 화면 JS 시나리오와 git 동작의 중복 검사는 그 코드가 있는 패키지로 옮기거나 지운다.

완료 후 관찰 가능한 결과:

1. `go test ./cmd/theora -count=1`이 859초(2026-11-03 실측) → 250초 이하. 각 Task가 바꾸기 전후 시간을 submit에 적는다.
2. core/engine `.go` 하나를 바꾼 입력에서 `cmd/affected`가 새 콘솔 패키지를 고르지 않는다. 콘솔 JS·`.mjs` 하나를 바꾼 입력에서는 고른다. 둘 다 `cmd/affected` 계약 테스트 사례로 고정한다.
3. 화면 JS 시나리오는 새 콘솔 패키지 안에서 동시에 돈다. 그 패키지 테스트 시간이 지금 node 합계(431초)보다 크게 짧다(목표 60초 이하).
4. 지운 git 검사가 지키던 동작은 `core/gitops` 테스트나 cmd/theora의 stub 테스트 중 한 곳에 남는다. 리뷰는 지운 사례마다 남은 자리를 확인한다.
5. 새 기능·호환 코드 없음. production 변경은 콘솔 자산 코드의 패키지 이동과 고정 대기의 테스트 주입점뿐이다.

검증 담당: 각 Task checks와 gate, 독립 리뷰. 착륙 뒤 운영 관찰: 다음 core 변경 Goal 몇 개의 gate에서 `cmd/theora` 시간.

## 1. 측정과 원인

1-1. 2026-11-03 gate 70여 개에서 `cmd/theora`가 550~960초, core/engine은 약 70초였다. gate 시간의 대부분이다. `{affected}`는 바뀐 패키지와 그 importer를 고르고, `cmd/theora`는 core 전부를 import하므로 core 변경마다 전부 돈다.

1-2. main 5dfdd61a0에서 `go test ./cmd/theora -count=1 -json`: 859초, 최상위 106개, `t.Parallel` 0개. 각 테스트 고유 시간 기준 분류:

| 분류 | 초 | 검사 대상 |
|---|---|---|
| node 화면 JS(52개 테스트, node 95회, 실행점 `runConsoleBrowser` console_browser_test.go:52 하나) | 430.7 | `cmd/theora/console/*.js` |
| 실제 git hosting | 223.9 | 대부분 `core/gitops` 동작의 재검사 |
| production 고정 대기 | 약 30 | main 패키지 |
| 나머지(SQLite·httptest, 1,777개) | 약 185 | main 패키지 — 남긴다 |

1-3. node 시나리오는 Go 서버나 바이너리를 띄우지 않는다. `TestMain`이 `consolePrepareModules`(console_table_contract_test.go:33)로 콘솔 파일과 `lang.js`(`consoleLanguageModule`, console_asset.go:83, `core/lang` 표)를 임시 폴더에 쓰고, node가 그 폴더를 읽는다. 콘솔 파일은 main 패키지의 `//go:embed console`(console_asset.go:18)이라 다른 패키지가 import할 수 없다. 이것이 시나리오가 cmd/theora에 묶인 유일한 이유다.

1-4. git hosting 224초:
- `TestProjectAdd/NoUpstreamCreatesLocalOrigin` 125.5초(project_clone_contract_test.go:599, mode 6개 + linked-origin 4개). mode마다 git 프로세스 60~100회.
- `TestEngineParent/hostingGitCases` 84.4초(git_read_contract_test.go:136; `hostingOriginEntry` mode 7개, `hostingSHAOriginEntry`).
- `TestEngineHost/hosting_setup_reentry` 14.0초(git_read_contract_test.go:328).
- `core/gitops`가 `AttachLocalOrigin`·`Unborn`·`ObjectFormat`·`Bounds`를 이미 직접 검사한다(core/gitops/safety_contract_test.go:28-31). unborn·sha256은 양쪽에 있다.

1-5. 고정 대기: `devToolsLimit` 10초(portal_browser.go:29, `DebugNoReply`가 다 기다림), `portalLockWait` 1초(portal_file.go:19, 포털 로그인·쿠키 사례 여러 번), UI 종료 1초(ui_lifecycle.go:79, shutdown·tray 사례 6~7번).

1-6. 전체 병렬(`t.Parallel`)은 이 Goal에서 하지 않는다. 테스트 590곳이 HOME 환경변수로 홈을 격리하고, production의 홈 읽기(`config.HomeDir` 호출 22곳, `lang.Current` 235곳)를 값으로 넘기려면 core 구조를 바꿔야 한다. 사용자 결정(2026-11-03): core 구조 개선은 정리 뒤 설계부터 따로 잡는다.

## 2. Task

### 1. `console-package` — 콘솔 자산을 별도 패키지로 옮긴다

규모: production 이동만(새 동작 0). 읽기: 이 문서 §0~§1, console_asset.go, console_table_contract_test.go, cmd/affected/main.go.

- `cmd/theora/console`을 Go 패키지로 만든다. 그 패키지가 자기 파일을 embed하고, 지금 main의 콘솔 자산 조립 함수(`consoleAssetBytes`·`consoleJoinFiles`·`consoleLanguageModule`·모듈 bundle 등 node 준비와 HTTP 제공이 함께 쓰는 것)를 옮겨 노출한다. 이 패키지는 `core/lang`만 import한다(core 다른 패키지 금지).
- main은 그 패키지를 import해 지금과 같은 응답을 낸다. 바이트 단위로 같은 자산이 나가는지는 기존 콘솔 계약 테스트가 지킨다(기대값 변경 금지).
- 옮긴 함수의 이름 앞 `console` 접두는 패키지 이름과 겹치면 뺀다. 이전 이름 별칭을 남기지 않는다.
- `cmd/affected` 계약 테스트에 §0-2의 두 사례를 더한다.

touches/allowed: `cmd/theora/console_asset.go`, 그 자산 함수를 쓰는 main 파일, `cmd/theora/console/*.go`(새), `cmd/affected/*_test.go`, 옮긴 함수를 부르는 cmd/theora 테스트.
checks: `go vet ./cmd/theora/... ./cmd/affected`, `go test ./cmd/affected -count=1`, `go test ./cmd/theora -run 'TestConsole(Asset|Static|Route)' -count=1`(실제 테스트 이름은 소스에서 확인해 고친다).

### 2. `console-scenarios` — 화면 JS 시나리오를 콘솔 패키지로 옮기고 동시에 돌린다

deps: console-package. 규모: 테스트 이동, production 0줄.

- 옮길 수 있는 node 테스트(§1-3 조건: Go 값 주입 없음)와 그 `.mjs`·DOM fixture를 `cmd/theora/console`로 옮긴다. 대표: `navigationBrowser`(33개), `settingsBrowser`(11개), `executionBrowser`, `rowsBrowser`, `graphBrowser`, `TestConsolePullRefresh`, `TestConsoleTheme`, `TestConsoleDecisionList`, `TestConsoleUsageControls`, `TestConsoleMouseGestures`, `ConsoleToastJS`, `ConsoleEngineMenuJS`, `ChatDOM` 등. 최종 목록과 남긴 것의 이유를 submit에 적는다.
- 그 패키지의 `TestMain`이 모듈 폴더를 한 번 만든다(지금 `consolePrepareModules`). HOME을 바꾸지 않는다. 시나리오마다 `t.Parallel`을 쓴다.
- 남기는 것(Go 값·Go 서버·Go가 렌더한 페이지가 필요한 것): `restartBrowser`(provider 목록), `TestConsolePush`(push-worker 응답), `TestLanguage*`·`TestConsoleLanguage`·`TestLanguageCli`, `TestComparisonViews`, Assistant·MCP DOM, `TestConsoleDesignRoomModels/reviewer_start`, `ConsoleLogEventDetail`, `TestConsoleGestureSettings`. 남긴 테스트는 콘솔 패키지가 노출한 함수로 모듈 폴더를 만든다.
- 시나리오 내용과 단언은 바꾸지 않는다. 경로·import만 고친다.

touches/allowed: `cmd/theora/*_test.go`, `cmd/theora/*.mjs`, `cmd/theora/console/` 아래 테스트·`.mjs`.
checks: `go vet ./cmd/theora/...`, `go test ./cmd/theora/console -count=1`.

### 3. `git-dedup` — git hosting 재검사를 지우고 cmd/theora 판단만 stub으로 남긴다

규모: 테스트 삭제·축소, production 0줄. 읽기: §1-4, core/gitops/safety_contract_test.go와 smoke_fixture_test.go:602, project_clone_contract_test.go:573-760, git_read_contract_test.go:136-340.

- 각 mode가 실제로 지키는 동작을 둘로 나눈다. (a) git 상태 자체(origin 생성, push, object format, unborn): `core/gitops`에 같은 사례가 있으면 cmd/theora 쪽을 지우고, 없으면 `core/gitops` 테스트로 옮긴다. (b) cmd/theora의 판단(어떤 상태에서 무엇을 부르거나 거부하는가, 사용자에게 보이는 결과): 기존 `projectStub`·`readStub` 같은 stub으로 바꿔 cmd/theora에 남긴다.
- mode별 처분(삭제·gitops로 이동·stub으로 전환)과 남은 자리를 submit 표로 적는다. 리뷰는 이 표로 §0-4를 확인한다.
- 실제 git이 꼭 필요한 cmd/theora 사례가 남으면 공용 기준 저장소를 패키지에서 한 번 만들고 복사해 쓴다.

touches/allowed: `cmd/theora/project_clone_contract_test.go`, `cmd/theora/git_read_contract_test.go`, `cmd/theora/project_add_contract_test.go`, `cmd/theora/engine_host_contract_test.go`, `core/gitops/*_test.go`.
checks: `go vet ./cmd/theora ./core/gitops`, `go test ./core/gitops -count=1`, `go test ./cmd/theora -run 'TestProjectAdd|TestEngineParent|TestEngineHost' -count=1`.

### 4. `fixed-waits` — 고정 대기를 테스트에서 줄일 수 있게 한다

규모: production 몇 줄.

- `devToolsLimit`, `portalLockWait`, ui_lifecycle.go:79의 1초를 테스트가 바꿀 수 있는 패키지 변수로 둔다(기본값 그대로). 해당 테스트는 짧은 값을 쓴다. 기존 seam 변수(`browserNow` 등, portal_browser.go:17-23)와 같은 방식이다.
- 대기 의미를 검사하는 단언(시간 초과가 나는지)은 유지한다.

touches/allowed: `cmd/theora/portal_browser.go`, `cmd/theora/portal_file.go`, `cmd/theora/ui_lifecycle.go`와 해당 `_test.go`.
checks: `go vet ./cmd/theora`, `go test ./cmd/theora -run 'TestPortalBrowser|TestPortalLogin|TestUILifecycle|TestTrayMenu|TestQuotaRefresh' -count=1`.

## 3. 순서·실행

- 1 → 2 순서. 3·4는 1·2와 파일이 겹치지 않아 동시에 가능하다.
- checks는 `-run`으로 좁힌다. 전체 검사는 gate가 한다. 구현자는 `go test ./cmd/theora` 전체를 반복하지 않는다(전후 시간 측정 각 1회만).
- 우선순위: f보다 먼저(사용자 결정 2026-11-03). c′ goal-review fix round와 파일이 겹치지 않는다(c′는 core/engine).
- 구현 모델: 기본 순서. 1467처럼 빈 후보가 반복되면 그때 판단한다.
