---
description: 콘솔 화면 자산을 cmd/theora/console 패키지로 옮긴 구조, 화면 JS 시나리오의 병렬 실행 자리와 cmd/theora에 남은 것, git 재검사 정리와 고정 대기 주입점, 확인하지 못한 것
---

# 콘솔 자산 패키지와 테스트 자리 (cmd-test-scope)

이 구조의 설계 문서 `docs/design/cmd-test-scope.md`는 저장소에서 지워졌고(`cleanup-leftovers`) 아래는 현재 코드에서 읽은 결과다. 목표는 core 패키지 하나를 고친 Task의 gate에서 `cmd/theora` 테스트가 "main 패키지 자신을 검사하는 것"만 돌게 하는 것이다. gate의 `{affected}`는 바뀐 패키지와 그 importer를 고르고 `cmd/theora`는 core 전부를 import하므로(`cmd/affected`, [[gate-reuse-and-task-checks]]), 화면 JS나 git 동작을 `cmd/theora` 테스트가 검사하면 core 변경마다 그 시간이 gate에 붙는다. 설계가 적은 측정(2026-11-03 `go test ./cmd/theora` 859초, 이 중 node 화면 JS 약 431초, 실제 git hosting 약 224초, 고정 대기 약 30초)과 목표(250초 이하, 콘솔 패키지 60초 이하)는 지워진 설계 문서의 수치다. 이 위키는 착륙 뒤 시간을 다시 재지 못했고 목표 달성은 확인하지 못했다.

## 콘솔 패키지 (`cmd/theora/console`)

콘솔 파일(`index.html`, `*.js`, `console.css.d/`, `console.js.d/`, `views.js.d/`, `design.js.d/`, 아이콘, `push-worker.js` 등)은 이제 Go 패키지 `console`의 `//go:embed`(`assets.go`의 `Files`)에 있다. 이전에는 main 패키지의 embed였고, 다른 패키지가 import할 수 없다는 점이 화면 시나리오가 `cmd/theora`에 묶인 유일한 이유였다. 패키지는 `core/lang`만 import한다(`language.go`). 새 동작은 없고 조립 코드의 이동이다.

| 파일 | 책임 |
| --- | --- |
| `assets.go` | `Files`(embed), `AssetBytes`(`<name>.d` 번들이 있으면 이름순 `JoinFiles`, 아니면 단일 파일), `AssetType`, `StaticKnown`, `ServeStatic`, `Hashes`(화면 판본: `console.css.d`는 스타일 해시만, 나머지는 경로+내용으로 페이지 해시) |
| `language.go` | `LanguagePage`(`index.html` 템플릿을 언어로 렌더), `LanguageModule`(`/static/lang.js`: 사전·언어 코드·언어 목록 모듈) |
| `modules.go` | `PrepareModules(dir, fixtureDirs...)`: 자산을 ko 언어 모듈이 박힌 상태로 임시 폴더에 풀고 지정 폴더의 최상위 `.mjs` fixture를 복사. `DOMLanguage`가 DOM fixture의 언어 import를 바꾼다 |

main은 이 패키지를 쓰는 쪽이다. `cmd/theora/console_asset.go`의 `consoleAssetRoutes`가 `console.StaticKnown(console.Files, …)`으로 `/static/...` 경로를 맞추고 `consoleAsset`이 `console.AssetBytes`와 `console.LanguagePage`로 shell을 낸다. `console_snapshot.go`는 시작 때 `console.Hashes(console.Files)`로 판본 해시를 한 번 정하고 `console_manifest.go`는 `push-worker.js`를 같은 방식으로 읽는다. 옛 `console` 접두 이름의 별칭은 남기지 않았다. HTTP 쪽 경로 선언은 그대로 [[console-route-contract]]를 따른다.

`cmd/affected`의 `checkAffectedFollowsConsolePackage`(`cmd/affected/contracts_test.go`)가 선택 규칙을 고정한다. core/engine의 `.go` 하나를 바꾸면 `./cmd/theora`(importer)·`./core/engine`·`./core/policy`가 고르고 콘솔 패키지는 고르지 않으며, 콘솔 폴더의 `.js` 하나를 바꾸면 `./cmd/theora/console`과 그것을 import하는 `./cmd/theora`가 고른다. 즉 콘솔 JS 변경은 여전히 `cmd/theora` 테스트도 부르고, 줄어든 것은 core 변경이 콘솔 패키지의 node 시나리오를 부르는 길이다.

## 화면 JS 시나리오의 자리

Go 값·서버·Go가 렌더한 페이지가 필요하지 않은 node 시나리오와 그 `.mjs`, DOM fixture(`console_dom_fixture.mjs`, `console_compose_fixture.mjs`, `rows_dom.mjs`, `restart_dom.mjs`, `console_account_setup.mjs`)는 `cmd/theora/console/` 안에 있다.

- 진입은 `cmd/theora/console/browser_test.go`다. `TestMain`이 `PrepareModules`로 불변 모듈 트리 `consoleReadRoot`를 한 번 만들고, `runConsoleBrowser`가 시나리오마다 개별 `node` 프로세스를 실행한다. HOME을 바꾸지 않고 서버도 띄우지 않는다. 최상위 테스트와 하위 시나리오 모두 `t.Parallel()`이라 같은 패키지 안에서 동시에 돈다.
- `runConsoleScenarios`는 접두(`console_route_`, `console_account_`)로 발견한 `*_test.mjs`와 명시 파일 목록의 합집합을 하위 테스트로 돌리고, 중복(`./` 접두 포함)이나 일치하는 파일이 하나도 없는 접두·폴더는 실행 전에 거부한다(`consoleScenarioList`, 검사는 `TestConsoleScenarioFiles`). 새 시나리오 파일은 접두 규칙이면 자동으로 잡히고 아니면 `browser_test.go` 또는 파일 옆 `console_*_test.go`에 진입 테스트를 더한다.
- 이 폴더의 Go 테스트 예: `TestConsoleTables`, `TestConsoleNavigation`(route 시나리오 + 패널 머리·툴바), `TestConsoleSettings`(account 시나리오), `TestConsoleExecution`, `TestConsoleGraph`, `TestConsoleScreen`, `TestConsoleChatDOM`, `TestConsolePullRefresh`, `TestConsoleTheme`, `TestConsoleToastJS`, 사용량 네 개(`TestConsoleUsageCharts`·`Controls`·`PanelJS`·`Surface`), 제스처 선호·마우스, 사진 뷰어, 결정 목록·탭 등. 시나리오 내용과 단언은 옮기면서 바꾸지 않고 경로·import만 고쳤다는 것이 설계의 약속이다.
- `os/exec`은 이 진입 파일이 쓴다. 정책 검사의 허용 목록(`core/policy/tests_test.go`의 `execAllowedFiles`)에 `cmd/theora/console/browser_test.go`가 `cmd/theora/console_browser_test.go`와 함께 들어 있다([[gate-reuse-and-task-checks]]).

### cmd/theora에 남은 것과 이유

Go 값이나 Go가 만든 응답이 필요한 시나리오는 main에 남아 `console.PrepareModules(consoleReadRoot, "console", ".")`(`cmd/theora/fixture_contract_test.go`의 `TestMain`)로 같은 방식의 모듈 트리를 만들어 쓴다. 파일을 쓰는 사례는 `consoleModuleDir`(`console_table_contract_test.go`)의 독립 사본을 쓴다.

- `restartBrowser`(`browser_contract_test.go`): provider 목록(`accountProviders`)을 `design.js`에 주입한다.
- `TestConsolePush`(`console_browser_test.go`): `uiHandler`가 내는 `/push-worker.js` 응답을 검사한다.
- 언어 시나리오(`console_language_*_test.mjs`, `TestLanguage*`·`TestConsoleLanguage`), 비교 화면과 로그 사용량(Go 테스트가 `compare_report_test.mjs`·`compare_plan_test.mjs`·`log_usage_test.mjs`를 임시 사본에 직접 써서 실행), 비서·MCP DOM(`console_assistant*_test.mjs`, `console_mcp_test.mjs`), `console_design_start_test.mjs`(`console_design_models_test.go`), `console_gesture_settings_test.mjs`.
- 이들의 Go 진입은 서버 주소·저장 폴더를 `runConsoleBrowser(t, dir, script, args...)`의 인자로 넘긴다(`cmd/theora/console_browser_test.go`). 콘솔 패키지의 같은 이름 함수는 인자 없이 `dir, script`만 받는 별개 구현이다.

`TestConsoleModuleCopies`는 독립 사본에 쓴 내용이 불변 트리와 다른 사본에 번지지 않는지 본다.

## git hosting 재검사 정리 (`git-dedup`)

`core/gitops`가 이미 `AttachLocalOrigin`·unborn·object format·bounds를 직접 검사한다(`core/gitops/safety_contract_test.go`의 `TestRefPublication`, 사례 본문은 `smoke_fixture_test.go`). 그래서 `cmd/theora`는 git 상태 자체를 다시 만들지 않는다. 지금 남은 `cmd/theora` 쪽 검사는 판단만 본다.

- `projectStub`(`project_clone_contract_test.go`)는 `AttachLocalOrigin`·`Upstream`·`Fetch`·`PushCommit` 등을 대역으로 두고 `projectAddWithGit`이 어떤 상태에서 무엇을 부르거나 거부하는지를 검사한다. `NoUpstreamCreatesLocalOrigin`처럼 mode마다 git 프로세스를 수십 번 돌리던 사례는 현재 파일에 없다.
- `git_read_contract_test.go`의 `originEntryDecisions`는 `projectStub`으로 `ensureUpstream`의 판단(원격이 없을 때만 한 번 origin 생성 요청, 거부된 생성은 오류, 완성된 사용자 원격은 그대로, 불완전한 원격은 거절)을 본다. 실제 저장소가 필요한 `checkUpstreamEntry`는 기준 저장소를 `upstreamBaselineDir`에서 한 번만 만들고(`sync.Once`) 사례마다 복사한다. 사례는 불완전 upstream은 gh를 묻기 전에 `errRunUpstreamIncomplete`로 거절하고 로컬 origin을 만들지 않는 것, 완성된 upstream은 hosting으로 넘기는 것이다.
- 설계는 mode별 처분(삭제·gitops로 이동·stub 전환)을 구현 Task 제출의 표로 남기고 리뷰가 확인하게 했다. 그 표는 이 위키가 읽지 못했으므로 mode 하나하나가 어디로 갔는지는 확인하지 못했다.

## 고정 대기의 테스트 주입점 (`fixed-waits`)

production 기본값은 그대로이고 테스트가 패키지 변수를 짧게 바꾼다. 도우미는 `shortenWait`(`cmd/theora/contracts_test.go`)로, 값을 바꾸고 테스트 정리에서 복원한다.

| 변수 | 기본 | 위치 | 쓰는 테스트 |
| --- | --- | --- | --- |
| `devToolsLimit` | 10초 | `portal_browser.go`(`browserNow` 같은 seam 변수 묶음) | `portal_browser_contract_test.go` |
| `portalLockWait` | 1초 | `portal_file.go` | `portal_login_contract_test.go`, `portal_poll_contract_test.go` |
| `uiNoticeWait` | 1초 | `ui_lifecycle.go`(재시작 알림 뒤 서빙 중단 전) | `ui_lifecycle_contract_test.go` |

대기 의미를 검사하는 단언은 남아 있다. 예를 들어 DevTools 응답 대기 테스트는 짧은 값으로 줄이고도 실제 대기가 그 한도 이상이었는지 확인한다.

## 지금 코드로 쓸 때

- 새 화면 JS 시나리오가 Go 값을 필요로 하지 않으면 `cmd/theora/console/`에 `.mjs`와 진입을 둔다. Go 값·서버가 필요하면 main에 두고 `consoleModuleDir`·`runConsoleBrowser`를 쓴다.
- 자산 조립을 바꾸는 일은 `cmd/theora/console/*.go`에서 하고 main의 응답 바이트는 기존 콘솔 계약 테스트(`console_contract_test.go` 등)가 같은 자산 바이트를 기대한다.
- 전체 `t.Parallel()`은 하지 않기로 했다. 테스트 다수가 HOME 환경변수로 홈을 격리하고 production의 홈 읽기(`config.HomeDir`, `lang.Current`)를 값으로 넘기려면 core 구조를 바꿔야 하기 때문이며, 사용자 결정은 core 구조 개선을 정리 뒤 설계부터 따로 하는 것이었다(지워진 `cmd-test-scope` 설계 §1-6). 콘솔 패키지가 병렬인 것은 HOME을 쓰지 않는 시나리오라서 가능하다.

## 확인하지 못한 것

- 변경 전후 `go test ./cmd/theora`·콘솔 패키지의 시간, 목표(250초·60초) 달성: 측정하지 않았다.
- 착륙 뒤 다음 core 변경 Goal들의 gate에서 `cmd/theora` 시간 관찰: 설계가 운영 관찰로 남겼고 확인하지 못했다.
- 이 위키는 위 테스트들을 실행하지 않았다.
