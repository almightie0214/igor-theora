---
description: cmd/e2eselect가 바뀐 코드의 선언 단위 관계도 도달로 e2e spec과 uicheck 실행 여부를 정하는 규칙, web/e2e/owners.json 전수 소유표, 서버 라우트 연결과 전체 실행 조건
---

# e2e 화면 선택

gate의 `e2e`와 `uicheck`는 바뀐 코드가 실제로 닿는 콘솔 화면의 Playwright spec만 돌리거나, 닿는 화면이 없으면 둘 다 `skipped`로 끝낸다. 판정은 저장소 전용 선택기 `cmd/e2eselect`가 `core/codegraph` 관계도([[코드-관계도]])와 `web/e2e/owners.json`으로 한다. 옛 방식(`web/scripts/gate.mjs`의 파일 단위 모듈 그래프·`go list` 의존 수집·미등록 spec 상시 동반 실행)은 지워졌다. 이 페이지는 Goal e2e-screen-select의 결과를 현재 코드 기준으로 설명한다. gate 전체 구성은 [[Gate와-검사]]에 있다.

## 왜 별도 선택기인가

- **배포 바이너리에 섞지 않는다.** 화면 진입 파일 규칙(`route.tsx`·`settings.tsx`·`detailTab.tsx`)과 `owners.json`은 이 저장소 콘솔 앱의 구조이므로 `cmd/theora`나 범용 테스트 실행기([[관계도-테스트-선택]])에 두지 않고 `cmd/e2eselect`에 둔다. `go run`으로 바로 돌아 엔진을 다시 빌드하기 전의 gate에서도 동작한다.
- **import 방향이 좁다.** `core/policy/source_contract_test.go`의 `allowedCoreImport`가 `cmd/e2eselect`에 `codegraph`·`config`·`fileio`·`gitops`만 허용하고, sqlite·`golang.org/x/sys` 직접 import는 금지한다([[패키지-지도]]).
- **선택 단위는 spec 파일이다.** 한 spec 안의 `test(...)` 제목 단위 부분 실행, `uicheck`가 캡처하는 화면 목록과 질문(`uicheckQuestions`) 세분화는 하지 않는다.

## 호출과 출력

`web/scripts/gate.mjs`의 `runE2E`·`runUICheck`가 `go -C <repoRoot> run ./cmd/e2eselect [-uicheck] <changed-file>`(수동 전체 실행은 `--all`)을 한 번 부르고 stdout의 JSON 한 줄을 읽는다(`selectorArgs`, `selectWithE2ESelect`). 선택기는 `-root`(기본 `.`)도 받는다(`cmd/e2eselect/main.go`).

| 모드 | 출력 |
| --- | --- |
| 기본(`e2e`) | `{"mode":"skip"}`, `{"mode":"specs","specs":["web/e2e/compare.spec.ts",…]}`, `{"mode":"all","reason":…}` |
| `-uicheck` | `{"mode":"skip"}`, `{"mode":"run","reason":…}` |

`--all`은 관계도를 만들지 않고 `owners.json` 전수 검증만 한 뒤 `all`(`-uicheck`는 `run`)을 낸다. 소유표 검증 실패·잘못된 인자·변경 목록 읽기 실패는 stderr에 원인을 쓰고 exit 1이며 gate가 곧바로 잡는다. `gate.mjs`는 JSON을 검증(`isValidDecision`)하고 잘못된 출력도 exit 1로 처리한다. 자식 출력은 프로세스 종료가 아니라 stdio가 모두 닫힌 `close` 뒤에 확정한다(`spawnCapture`). `exit` 시점에 반환하면 마지막 JSON 조각이 잘릴 수 있어서다.

`skip`이면 `runE2E`는 남은 JUnit 파일을 지우고 `skipped`를 출력한다. `specs`면 `e2e: specs (<목록>)`을 출력하고 그 파일만 Playwright에 넘기며, `all`이면 `e2e: full (<이유>)`로 전체를 돈다. 실행이 필요할 때만 `ensureWebBuild`가 두 산출물(`cmd/theora/console/dist`의 콘솔 셸과 `core/codegraph/dist` 안의 `ts_analyzer.mjs`)을 보장한다. 선택기가 `ts_analyzer.mjs`를 쓰므로 그 파일이 없으면 선택 전에 먼저 빌드한다.

## 소유표: `web/e2e/owners.json`

형식은 spec 파일 이름 → 비어 있지 않은 대상 배열이다. 대상은 `"boot"`(앱 부팅 `web/src/main.tsx`, 공통 셸·헤더·전역 서비스·청크 적재·공통 fixture 응답을 단언할 때)와 `web/src/screens` 아래 화면 디렉터리 중 `route.tsx`·`settings.tsx`·`detailTab.tsx` 중 하나 이상이 있는 디렉터리 이름이다(`discoverTargets`가 작업 트리에서 발견). 설명은 `web/e2e/README.md`.

선택기는 실행마다 `web/e2e/*.spec.ts` 실제 파일 집합과 `owners.json` 키 집합이 정확히 1:1인지 검사한다(`loadAndValidateOwners`, `cmd/e2eselect/owners.go`). 미등록 spec, 지운 spec의 잔류 항목, 빈 배열, 중복 대상, 모르는 대상은 파일 이름을 담은 오류로 exit 1이다. 이전에는 표에 없는 spec을 늘 같이 돌려(`unmapped`) 단일 화면 변경에도 15개가 동반 실행됐고, `board`·`decisions`·`graph`·`inbox`는 키가 없어 내부 파일 변경이 전체 e2e로 떨어졌다. 지금은 spec마다 소유가 있어 그런 우회로가 없다.

소유를 적는 기준: spec이 `page.goto`·내부 링크·탭 전환으로 마운트하거나 DOM·응답을 단언하는 모든 대상, 그리고 앱 부팅·공통 셸·헤더·청크·전역 서비스를 검증하면 `"boot"`다. 리뷰에서 공통 헤더·탐색·`/events`·`ComposeProvider` 재로드를 단언하는 spec(`decisions`·`graph`·`history`·`parity`·`usage`·`workspace`)에 `boot`가 빠져 있던 것을 전수 대조로 바로잡았다. 빠뜨리면 `Header.tsx` 같은 공통 파일 변경에서 그 spec이 선택되지 않는다. 이 대조는 `web/scripts/gate.test.mjs`가 실제 `cmd/e2eselect`로 `web/src/main.tsx`(`boot` 소유 spec 정확 일치)·`web/src/header/Header.tsx`·`CompareScreen.tsx`를 호출해 고정한다.

선택된 spec은 `owners[spec]`가 도달한 대상 집합과 겹치는 모든 spec에 관계도로 직접 도달한 spec과 강제 spec을 합쳐 사전순으로 정렬한 것이다(`expandOwnerSpecs`).

## 변경 입력 분류 (`cmd/e2eselect/input.go`)

한 우선순위로 처리한다.

1. **선행 단위 `U`.** `-uicheck`는 비지 않은 `U`가 있으면 곧바로 `run`이다. `e2e`는 `U`가 지금 있는 `web/e2e` 아래 spec 파일(또는 JUnit의 `<name>.spec.ts` 접두)로 풀리면 강제 실행 집합에 넣고, 지운 spec의 `U`는 버리며, spec으로 풀리지 않는 `U`(`(outside tests)` 등)는 `all`이다(`resolveUnitSpec`, `triageUnits`).
2. **무관 파일.** `roles/**`를 뺀 `*.md`·`docs/**`, `*_test.go`·`*.test.mjs`, `web/eslint.config.js`의 테스트 전용 패턴과 같은 `web/src` 테스트 전용 파일(`*.test.*`·`*-fixture.*`·`*test-helpers*`·`test-harness*`·`testData*`·`test-setup.ts`)은 먼저 뺀다(`isIgnoredDocFile`, `isIgnoredTestFile`). `roles/**`는 루트 `contracts.go`의 `//go:embed roles` 입력이라 남긴다. `web/e2e/**` 도우미(`test.ts`, `parity-fixture.ts` 등)는 빼지 않는다.
3. **즉시 전체.** 공통(`theora.gate.json`, `theora.check.json`, `go.mod`, `go.sum`, `web/package.json`, `web/package-lock.json`, `web/vite.config.ts`, `web/tsconfig.json`, `web/index.html`, `web/fixture-proxy.ts`, `web/public/**`, 전역 스타일 `web/src/styles/**`, `web/scripts/**`, `cmd/e2eselect/**`)은 `all`/`run`이다. `e2e`만의 전체 트리거는 `web/playwright.config.ts`, `web/e2e/owners.json`, `web/e2e/global-setup.ts`, `web/e2e/chromium.ts`다. 선택기 자신과 도구 설정이 바뀌면 선택을 믿을 수 없어서다. 이 경우 관계도를 만들지 않는다.
4. **spec 변경.** `web/e2e` 아래 `*.spec.ts` 파일의 `M`은 `e2e`에서만 강제 실행에 더한다(`D`는 제외, `-uicheck`는 무시). 남은 변경 파일이 없으면 강제 spec 유무로 `skip`/`specs`를 곧바로 낸다.

## 기준 스냅샷과 관계도 캐시 (`cmd/e2eselect/select.go`)

후보 변경이 남아 있을 때만 관계도를 만든다. 문서·테스트 전용 변경이나 전체 트리거에서는 `ExtractTree`와 `codegraph.Build`가 0회다.

- `gitops.OpenWorktree`로 링크드 worktree에서도 주 checkout을 찾고(`--git-common-dir`), `Repo.MergeBase`로 통합 브랜치(upstream 우선, 없으면 로컬 브랜치)와 `HEAD`의 공통 조상을 구한다. 통합 브랜치 이름은 주 checkout의 프로젝트 설정 파일(`project.branch`)에서 읽는다(`configuredBranch`; 없으면 `main`). Git 저장소가 아니거나 기준을 못 구하면 오류 대신 `all`/`run`(`missing base commit`)으로 넓힌다. 세 함수는 `core/gitops/tree.go`에 있고 [[Git-경계#기준 스냅샷 추출]]이 설명한다.
- 기준 스냅샷은 임시 폴더(`theora-e2eselect-*`)에 `ExtractTree`로 풀고, 후보의 웹 의존성 폴더(`prepare`가 연결한 `node_modules`)가 있으면 `fileio.LinkDir`로 연결한다. 종료할 때 `fileio.UnlinkDir`로 링크만 먼저 끊은 뒤 폴더를 지워 공유 `prepare` 캐시를 건드리지 않는다.
- 소스 범위는 독자적 표가 아니라 `theora.gate.json`의 `sources`를 `config.ParseGate`로 읽어 그대로 쓴다(`loadSourceSpec`; 파일이나 `sources`가 없는 단독 fixture만 `["."]`). 캐시는 주 checkout의 `<project>/.theora/codegraph/`를 공유하므로 gate의 `tests` 단계가 채운 캐시를 100% 적중하고 TS 분석기를 다시 띄우지 않는다([[코드-관계도-분석기와-캐시]]). 단독 호출에서 캐시가 없을 때만 최대 두 번 분석한다.

## 시드: 무엇이 바뀐 것으로 치는가 (`cmd/e2eselect/seeds.go`)

기본 시드는 `codegraph.ChangedDecls(baseGraph, candGraph, changedFiles)`이며 삭제된 선언의 생존 호출자·Go `struct` 본문 해시·JSON 키 문자열 참조·`//go:embed`·CSS `@import`는 관계도가 이미 담는다. 여기서 세 가지를 빼고, 되돌림은 시드를 다시 더하고 고아 CSS는 전체로 넓힌다.

- **등록부 시드 차단.** `web/src/app/App.tsx#var:appRoutes`, `web/src/screens/settings/contract.ts#var:modules`, `web/src/screens/detail/tabs.ts#var:modules`는 각각 `route.tsx`·`settings.tsx`·`detailTab.tsx`를 `import.meta.glob`으로 모으는 호스트다. 그 호스트 파일이 변경 목록에 없고 해당 진입 파일 삭제도 없으면 이 선언을 시드에서 빼고(`activeBlockedHosts`), 역방향 탐색에서도 진입 파일 → 호스트 간선을 지나지 않는다(`isBlockedRegistryEdge`). 그래서 usage 화면의 `route.tsx`나 accounts 플러그인의 `settings.tsx` 하나를 고쳐도 `boot`·전체 설정·전체 상세 탭으로 번지지 않는다. 호스트 파일 자체가 바뀌거나 진입 파일이 삭제되면 차단하지 않아 호스트 검증이 돈다.
- **테스트 전용 선언.** `isIgnoredTestFile`인 파일의 선언(예: `//theora:reads`를 가진 `_test.go`)은 시드와 역방향 전파에서 모두 뺀다. 테스트 전용 선언이 콘솔 패키지로 번지는 것을 막는다.
- **번역 키.** 번역 JSON(`core/lang` 아래 언어 폴더의 영역별 `.json`) 한 키를 고치면 키 단위 문자열 참조로 그 키를 쓰는 화면만 시드가 된다. 사전 전체를 싣는 `core/lang/tables.go#var:tables`(`//go:embed`)는 `tables.go` 무변경·`core/lang/` 삭제 없음·바뀐 `core/lang` 파일이 모두 유효한 JSON 객체(기준·후보 모두)일 때만 차단한다(`shouldBlockLangEmbedSeed`). 차단하지 않으면 `tables` → 콘솔 언어 모듈 → `/static/lang.js` 같은 전역 라우트로 번져 한 키 변경이 전체 e2e가 된다. `tables.go`·`name.txt` 수정, 번역 JSON 삭제, 깨진 JSON은 차단하지 않아 전체 검증을 유지한다.
- **되돌림 보강.** 앞선 round의 수정을 되돌려 기준과 같아진 파일은 두 관계도의 해시가 같아 `ChangedDecls`에 안 나온다. 그러면 직전에 실패했던 화면이 다시 선택되지 않는다. 그래서 변경 목록의 파일이 기준과 같으면 후보 관계도에서 그 파일 선언(JSON이면 키 참조, CSS면 그것을 import하는 웹 파일, `roles/`면 `contracts.go`, `core/lang/`이면 `tables`)을 시드에 다시 넣는다(`addRevertedSeeds`). 비교는 `git archive` 추출본과 checkout의 줄바꿈이 다를 수 있어(`core.autocrlf`·`.gitattributes eol=crlf`) 바이너리가 아닌 파일의 CRLF/LF 정규화 비교(`sameLogicalFile`)로 한다. 원시 바이트 비교는 CRLF 후보의 되돌림을 놓쳤다.
- **고아 CSS.** `web/src/**/*.css`가 바뀌었는데 어떤 웹 선언 시드에도 연결되지 않으면 `all`/`run`(`reason`은 그 CSS 경로)으로 넓힌다(`checkChangedCSSFiles`).

## 웹 도달 계산

시드 중 `.go` 선언은 서버 쪽 계산으로 넘기고 나머지를 웹 시드로 둔다(`partitionSeeds`). 웹 시드에서는 후보 관계도의 `Reverse`를 따라 올라가며 도달한 파일을 대상으로 환산한다(`traverseWebReachability`).

- 진입 파일(`route.tsx`·`settings.tsx`·`detailTab.tsx`)에 닿으면 그 `<target>`, `web/src/main.tsx`에 닿으면 `boot`다. 공통 셸·헤더·`web/src/app/**`는 `main.tsx`에 도달하므로 `boot` 소유 spec이 선택된다.
- **호스트 → 플러그인 확장.** `web/src/screens/settings/contract.ts`·`SettingsScreen.tsx`에 닿으면 `settings.tsx`를 가진 모든 대상(`accounts`·`assistant`·`gestures`·`push`·`roles-models`·`theme`)을, `web/src/screens/detail/tabs.ts`·`TaskDetail.tsx`에 닿으면 `detailTab.tsx`를 가진 모든 대상(`decisions`·`log`)을 함께 더한다(`expandHostPlugins`). 방향이 비대칭이다: 플러그인 한 개 수정은 호스트로 올라가지 않고, 호스트 수정은 모든 플러그인을 검증한다.
- `web/e2e/global-setup.ts`·`chromium.ts` 선언에 닿으면 `e2e`는 `all`이다. 관계도로 직접 도달한 spec 파일은 그대로 선택된다.
- `-uicheck`는 도달한 대상이 하나라도 있으면 `run`(`reached console targets`), 없으면 `skip`이다.

## Go 콘솔 서버 변경 연결

e2e·uicheck 서버는 `theora uicheck --serve`(`cmd/theora/uicheck.go`)가 띄우는 콘솔이고 모든 HTTP 핸들러는 `cmd/theora/console_routes.go`의 `consoleRoutes()`가 `consoleJoinRoutes(…)`로 묶는 라우트 묶음 함수(현재 53개)에서 등록된다. 선택기는 이 목록을 하드코드하지 않고 AST로 뽑는다(`parseConsoleAST`, `extractConsoleRouteGroups`).

1. Go 시드에서 `Reverse`를 따라 올라가며 라우트 묶음 함수에서 멈춘다(`walkGoServerReachability`). 묶음을 거치지 않고 `cmd/theora`의 `<init>`·`uicheckCommand`·`uicheckQuestions`·`uiHandlerRoutes`·`uiHandler`·`consoleRoutes`(`commonServerEntrypoints`)에 닿으면 공통 서버 프레임이 바뀐 것이라 `all`/`run`이다. 어느 묶음에도 안 닿으면(`core/policy`, 비콘솔 CLI 명령) 서버가 쓰지 않는 코드라 도달은 공집합이고 `e2e`·`uicheck` 모두 `skip`이다.
2. 도달한 묶음 함수가 등록하는 개별 라우트(`consoleRoute{path,match,shell,api,serve}` 리터럴, `consolePostRoute` 호출, 슬라이스 `range`, 같은 패키지 `match` 헬퍼의 접두·세그먼트 비교)를 해석한다. 해석하지 못한 `match` 식이 하나라도 있으면 즉시 `all`/`run`이다. 일부만 해석하고 성공으로 치지 않도록, 미지원 문장·표현식·추적 변수의 재대입·분기 내 쓰기는 모두 "알 수 없음"으로 기록하고 `match` 판정은 모든 반환 경로를 합쳐 검증한다(`routes_ast.go`의 `walkRouteStmt` 계열, `routes_matcher.go`의 `evalMatcherStmts`, 합집합 대수는 `routes_cover.go`). 형제 라우트가 매칭돼도 다른 라우트의 미확인을 가리지 않는다.
3. 라우트마다 순서대로 판정한다(`matchSingleRoutePattern`).
   - 전역 경로(`/events`, `/static/lang.js`, `/assets/`, `/visual`, `/manifest.webmanifest`, `/icon-`)는 `all`/`run`이다.
   - `shell: true` 문서 경로는 그 문서를 마운트하는 화면을 직접 더한다(`shellRouteTargets`: `/` → `board`·`graph`·`workspace`, `/task/` → `board`·`decisions`·`graph`·`history`·`workspace`, `/settings/accounts` → `accounts`, `/settings` → `settings` 등).
   - 헤더가 `'/' + name.replace('-', '/')`로 런타임에 조립하는 `/engine/start`·`/engine/stop`·`/ui/restart`·`/ui/stop`은 `boot`다(`headerRuntimeRoutes`).
   - API·비-shell 경로는 웹 소스의 호출과 대조한다. 정적 문자열은 관계도 `StringRefs`와 정확·접두 비교하고(`matchStaticStringRefs`), 동적 경로(템플릿 리터럴 머릿말, `'/prefix/' + …`)는 관계도가 줄 번호·문맥을 공개하지 않으므로 선택기가 `web/src/**`·`web/e2e/**` TS/TSX를 직접 토큰화해 찾는다(`webscan.go`의 `scanWebDynamicPaths`, `dynamicPathMatchesRoute`). 이동·접두 검사(`href=`·`navigate(`·`.startsWith(`) 자리는 호출이 아니라서 제외한다. 일치한 파일의 모든 선언을 웹 시드에 넣는다.
   - 화면도 웹 호출도 없는 라우트는 브라우저가 부르지 않는 순수 CLI·내부 경로(`/usage/`, `/run`, `/engine/wake`; `nonScreenCLIPaths`)일 때만 건너뛰고, 그 밖의 미확인 라우트는 하나만 있어도 `all`/`run`(`unmapped server route: <경로>`)이다.

## 설계 의도: 놓치지 않는 쪽으로 틀린다

경계가 불확실하면 검증을 건너뛰지 않고 가장 작은 범위로 넓히거나 전체를 돈다(fail-open). 대신 소유표 자체의 누락은 넓히지 않고 오류로 막는다. 임베딩·새 외부 의존은 쓰지 않고, 시작부터 재는 시간 상한도 없다.

## 확인하지 못한 것

- 착륙 뒤 운영 gate에서 단일 화면·단일 API 변경이 `e2e: specs (…)`로, 무관 Go 변경이 `skipped`로 나오는 실제 출력은 이 위키를 쓰며 확인하지 못했다. 설계는 이 관찰을 `<project>/.theora/evidence/e2e-screen-select/`에 남기도록 정했다.
- 시험(근거 파일 절의 `cmd/e2eselect` 시험들과 `web/scripts/gate.test.mjs`)과 gate를 이 위키를 쓰며 실행하지 않았다.

## 근거 파일

`cmd/e2eselect/`(`main.go`, `input.go`, `owners.go`, `select.go`, `seeds.go`, `routes.go`, `routes_ast.go`, `routes_matcher.go`, `routes_cover.go`, `webscan.go`), `core/gitops/tree.go`·`git_class.go`, `web/e2e/owners.json`·`web/e2e/README.md`, `web/scripts/gate.mjs`, `theora.gate.json`. 관련 시험: `cmd/e2eselect/go_routes_test.go`·`inputs_test.go`·`owners_test.go`·`web_reach_test.go`, `core/gitops/extract_tree_test.go`, `web/scripts/gate.test.mjs`.
