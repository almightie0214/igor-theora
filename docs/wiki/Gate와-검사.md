---
description: gate 정의와 4단계 실행 순서, 이 저장소 gate 구성, 무출력 한도, 웹 lint·e2e·uicheck 선택기, 사람이 멈춘 검사, 실패 항목, 후보·프로젝트·병합 tree gate 구분, 구조 검사기
---

# Gate와 검사

병합에는 독립 리뷰 PASS와 검사 통과(또는 검사 정의 없음)가 모두 필요하다. 검사는 세 층이다. 어느 것이든 "정의 없음"은 통과가 아니라 검사 없음이다.

## 세 가지 검사

| 검사 | 언제 | 정의의 출처 | 실패하면 |
| --- | --- | --- | --- |
| 후보 검사(Task `checks` + base/candidate 회귀 검사) | review 단계에서 reviewer를 부르기 **전** | Goal 카드의 Task `checks`(최대 8 argv), 구현자가 `submit`에 선언한 `2a` 항목 | reviewer 없이 `gate_failed`, 출력이 다음 수정 round에 전달 |
| 프로젝트 gate | review PASS **뒤**, candidate에서 | attempt base의 `theora.gate.json` | `gate_failed`, 같은 대화의 수정 round |
| 병합 tree gate | 병합 직전 head와 후보를 합친 tree에서 | 병합 직전 head의 `theora.gate.json` | `merged_gate_failed`, 같은 Task의 수정 round |

- 자기 약화를 막기 위해 candidate gate는 후보가 고친 정의가 아니라 **attempt base**의 정의를 쓰고, 병합 tree gate는 병합 직전 head의 정의를 쓴다(`core/engine/stages.go`의 `loadGate`, `gate`). 정의 파일이 없으면 프로젝트 gate만 생략하고 후보 검사는 돈다(`roundGate`의 `gateAbsent`).
- 후보 검사 코드는 `core/engine/checks_stage.go`의 `runCandidateChecks`다. 회귀 검사는 base 쪽 worktree에서는 실패해야 하고(`ExpectFailure`, 라벨 `[base]`) candidate에서는 성공해야 한다(`gateBaseCommands`, `core/engine/run_temp.go`). 결과는 `candidateChecks`로 reviewer packet의 Candidate checks에 들어간다. 프로젝트 gate 결과는 review 뒤에 생기므로 reviewer packet에 없다.
- PASS 재사용: 같은 candidate에서 후보 검사 입력·보조물 digest가 같고 review도 통과했다면 다시 돌리지 않는다(`reviewPassedCandidate`).

## 정의와 스키마

`core/config/gate.go`의 `ParseGate`(타입은 `core/config/config.go`의 `Gate`, 검증은 `gate.go`)가 읽는다. 최상위 키는 넷이다(`Gate`의 필드 `Sources`·`Prepare`·`Tests`·`Commands`).

- `commands`: 각 항목은 argv 배열 또는 `{"argv":[…],"paths":[…],"junit":{"path":…,"root":…},"after_tests":true}` 객체다. `junit`은 검증된 저장소 상대 경로다. `after_tests`가 참인 객체는 JSON으로 되돌릴 때도 객체로 직렬화되어 왕복과 `GateCommand.Equal`이 같다.
- `prepare`: `[{"argv":[…],"keys":[…],"outputs":[…]}]` → [[환경-준비-캐시]].
- `tests`: `[{"runner":"go|vitest|node-test|pytest","dir":…,"args":[…],"include":[…],"exclude":[…],"config":[…]}]` → [[테스트-실행기-보고]], [[관계도-테스트-선택]]. `include`·`exclude`·`config`는 부정(`!`) 없는 저장소 상대 glob이고 `dir`은 `.`을 허용하는 상대 경로다. 명시된 빈 배열은 모든 목록 필드에서 거부한다.
- `sources`: `{"roots":[…],"exclude":[…]}`, 관계도가 읽을 소스 범위. 둘 다 비면 거부한다.

모르는 키(옛 `affected` 포함)·`null`·여러 최상위 값은 오류, 셸 해석 없음이다. `tests`가 하나 이상이면 `commands`는 없어도 되고, 둘 다 없으면 `gate.commands must contain at least one command`로 거부한다. `Gate.UsesChanges()`는 `tests`가 있거나 입력을 쓰는 명령이 있으면 참이다. 작업 디렉터리는 argv가 정하며(`npm --prefix web run <script>`), `npm --prefix … exec`은 호출한 디렉터리에서 돈다. 첫 실패에서 멈추고 취소 때 process tree 전체를 종료한다. gate·Task `checks`·landing check 명령에는 시작부터 재는 시간 상한이 없다(끝은 부모 취소가 낸다). 다만 프로젝트 gate와 병합 tree gate에는 무출력 한도가 걸려 있다(아래 "무출력 한도").

**실행 순서는 네 단계다**: `prepare` → `after_tests`가 없는 `commands` → `tests` → `after_tests: true`인 `commands`. 빌드 자산 생성과 정적 검사는 테스트 전에, 무거운 e2e·`uicheck`는 단위 테스트가 통과한 뒤에만 돌게 하려는 순서이며 단계 번호 규칙은 [[테스트-실행기-보고#4단계 순서]]에 있다. 새 `tests`와 `commands`(`paths`·`junit`)는 한 정의 안에서 함께 쓸 수 있다.

### 이 저장소의 gate

이 저장소의 `theora.gate.json`은 `sources`·`prepare`·`tests`·`commands`를 모두 쓰며 옛 Go 패키지 선택기와 `affected` 키·`{affected}` 자리표시자는 없다. 순서는 위 네 단계 그대로다.

1. `prepare`: `npm --prefix web ci …`(키 `web/package-lock.json`, 산출은 웹 의존성 폴더) → [[환경-준비-캐시]].
2. 선행 `commands`: `npm --prefix web run build`(콘솔 `dist`·코드 관계도 TS 분석기 번들 생성), `go build ./...`, `go vet ./...`, `go run ./cmd/structurecheck -root .`, `npm --prefix web run typecheck`, `npm --prefix web run gate -- lint {changed-file}`. 명령마다 `paths`가 있어 맞는 변경이 없으면 skipped다.
3. `tests`: `go`(`config`는 `go.mod`·`go.sum`), `node-test`(`web`의 `web/scripts/*.test.mjs`), `vitest` 둘(browser가 아닌 테스트 항목과 `*.browser.test.ts` browser 테스트 항목, 각자 `config`에 vitest·vite·tsconfig·lockfile 등 선언). 어떤 케이스가 도는지는 `core/codegraph`의 역방향 도달이 정한다 → [[관계도-테스트-선택]].
4. 후행 `commands`(`after_tests: true`): `gate -- e2e {changed-file}`(`junit`에 e2e 보고서 경로를 선언)와 `gate -- uicheck {changed-file}`.

웹 전체를 Go 테스트 하나로 돌리던 구조(webcheck 패키지의 `TestWebCheck`)는 없다. 그래서 웹 파일 하나만 바꾼 후보는 그 파일에 닿는 케이스만, Go 파일 하나만 바꾼 후보는 vitest·eslint를 돌지 않는다. `sources`의 `exclude`는 관계도가 읽지 않을 경로(문서·`testdata`·`node_modules`·산출물 등)다. 이 저장소는 Python을 필수 의존성으로 두지 않으므로 `**/*.py`·`benchmarks/**`·`docs/**`·`.claude/**`·`core/gate/runners/**`도 제외해 Python 미설치 환경에서 관계도 빌드가 인터프리터 오류로 실패하지 않게 한다(`core/gate/runners/*`·`core/codegraph/py_analyzer.py`는 `//go:embed` 대상이라 고치면 그 소비 Go 테스트가 `//go:embed` 간선으로 선택된다). `web/package.json`의 `check` 스크립트는 사람이 한 번에 돌리는 수동 진입점으로만 남아 있고 gate는 부르지 않는다.

**`dist`는 `prepare`가 아니라 선행 명령이 만든다.** `cmd/theora/console/dist`(`ErrNoWebBuild`)와 `core/codegraph/dist` 폴더 안의 TS 분석기 번들 `ts_analyzer.mjs`(`ErrNoTSAnalyzerBuild`)는 `.gitignore` 산출물이고 Go `//go:embed`가 디렉터리 링크를 거부하므로 `prepare`로 연결할 수 없다. 그래서 `npm --prefix web run build`가 선행 `commands`의 첫 명령이며, `paths`는 `theora.gate.json`·`theora.check.json`·`web/**`·`cmd/theora/**`·`core/**`·`contracts.go`·`go.mod`·`go.sum`·`roles/**`(`!**/*.md` 뒤)다. `core/**`·`cmd/theora/**` 변경에서 `TestConsoleLanguage`(`cmd/theora/language_contract_test.go`)가 `dist/index.html`을 요구하기 때문이다. `MatchPaths`는 패턴을 앞에서 뒤로 보고 마지막 일치가 이기므로 `roles/**`는 `!**/*.md` 뒤에 둔다(앞에 두면 전부 `.md`인 `roles/**`가 지워진다). `e2e`·`uicheck`는 `after_tests: true`라 단위·browser 테스트가 하나라도 실패하면 기동하지 않는다. `gate.mjs`의 `ensureWebBuild`는 수동으로 `e2e`·`uicheck`만 부를 때를 위해 두 산출물(`WEB_BUILD_OUTPUTS`)이 모두 있으면 빌드를 생략하고 아니면 vite 빌드 뒤 `build-codegraph-ts.mjs`를 돌린다. 이 저장소 gate의 구성은 `core/engine/contract_gate_repository_test.go`(`caseRepositoryGateDefinition`·`caseRepositoryGateRounds`·`caseRepositoryGateBoundaries`)가 실제 `theora.gate.json`으로 단언한다.

## 등록 때 실행 파일 확인

새 Goal을 등록하는 진입점은 gate 명령이 시작할 수 있는지 먼저 확인한다. 정의의 실행 파일·해석 문제는 Task로 고칠 수 없기 때문이다. 엔진은 gate 정의를 attempt base와 병합 직전 head의 commit에서 읽으므로(위 `loadGate`), 그 Goal의 Task가 gate 파일을 고쳐도 이미 정해진 base·head의 옛 정의로 돈다. 반대로 명령이 실행하는 코드·테스트의 결함은 Task가 고칠 수 있다.

- 검사는 `core/engine/gate_ready.go`의 `CheckGateRunnable(project)`다. `<project>/theora.gate.json`을 디스크에서 읽어 `config.ParseGate`로 해석하고, `Prepare`·`Commands`의 서로 다른 `argv[0]`을 `gate.LookPath`(`core/gate/gate.go`, `exec.LookPath`를 감싸 gate 실행과 같은 탐색을 쓴다)로 찾는다. `Tests`는 어댑터가 실제로 부르는 호스트 실행 파일을 확인한다(`checkTestRunner`): `go`는 `go`, `vitest`·`node-test`는 `node`(vitest 자체는 `prepare`가 설치하는 프로젝트 로컬 패키지라 확인하지 않는다), `pytest`는 `prepare` 산출에 `.venv`(또는 `<dir>/.venv`)가 있으면 건너뛰고 없을 때만 PATH에 `pytest`·`python3`·`python` 중 하나라도 있는지 본다. 파일이 없으면 nil이라 등록은 그대로 된다.
- 경로 구분자가 있는 상대 경로(`./bin/tool`)는 확인하지 않는다. gate는 attempt worktree 기준으로 돌고 앞 명령이 만드는 파일일 수 있다. 이름과 절대 경로만 PATH 탐색으로 판정한다.
- 실패하면 `ErrGateUnrunnable`로 감싼 오류 하나에 못 찾은 이름을 모두 담는다. 읽기·해석 오류도 같은 sentinel이다. 문구는 "등록 전에 gate를 고친다"로 끝나며 번역은 `core/lang/*/cli.json`에 있다.
- 호출 위치와 거부 방식은 [[Goal-설계-대화#등록 전 gate 실행 파일 확인]]에 있다.
- **한계(제한적인 사전 검사):** 엔진은 `project.branch` commit에서 정의를 읽지만 이 검사는 checkout 파일을 읽는다. checkout이 다른 브랜치이거나 gate 파일에 commit 안 된 변경이 있으면 결과가 다를 수 있다. 호출한 프로세스(사용자 셸, 콘솔, 엔진)의 PATH로 찾으므로 엔진 프로세스의 PATH가 다르면 놓칠 수 있다. gate를 실제로 돌리지 않으므로 엔진 실행 보증이 아니다(`docs/core/DESIGN.md` §10).

설계자 쪽 규칙: `theora.gate.json`이 있으면 등록을 제안하기 전에 현재 main에서 `theora gate`(운영 브리프는 `theora gate --all`)를 실행해 시작 여부를 확인하고, 이미 이 PC에 있는 도구로 돌릴 수 있으면 사용자에게 묻지 않고 명령을 정해 실행으로 확인한다. 그 변경은 등록 전에 main에 들어가야 한다(`roles/designer/skills/draft.md`, `roles/designer/skills/sketch-review.md`, `docs/core/OPERATOR-BRIEF.md` §2 "검사").

## 실행: `core/gate`

- `gate.Run(ctx, dir, commands, Options)`가 위 네 단계를 차례로 실행해 `Report`를 만든다. `Options`에는 단계 입력 `Prepare`·`PrepareCacheDir`·`Prepared`/`PreparedResults`·`Tests`와 idle timeout, 출력 한도(출력 스트림당 1MiB), 허용된 환경변수만 덮어쓰는 `Env`, `Changes`/`All`/`TempDir`, 명령별 `Paths`·`Input`(`Changes`·`Units`)을 담는 `CommandOptions`, `Observe` 진행 콜백이 있다. `paths`(접두사 `dir/`, `**` glob, 부정 `!`)에 맞는 변경과 앞 실패 단위(`U`)가 모두 없으면 그 명령은 `no matching changes`로 skipped다. `{changed-file}`은 `M\t<경로>`·`D\t<경로>`·`U\t<경로>` 줄을 담은 임시 파일의 절대 경로로 펼친다.
- 자식 환경은 닫힌 이름 목록만 넘기고 비밀을 차단한다. Go 빌드 설정은 argv를 고치지 않고 `GOFLAGS`·`GOCACHE` 환경변수로 준다. Task 명령은 `gh` 설정과 Git 자격 도우미를 비운 환경(`task_env.go`)에서 돈다.
- 플랫폼 분기는 `process_unix.go`/`process_windows.go`/`process_other.go`와 `lowil_*.go`(Windows Low 토큰)에만 있다.
- 출력 요약(argv·exit·실패 발췌·`read_output` 참조)은 `core/gate/text.go`의 `Summary` 한 곳이 만든다.
- `junit`이 있는 명령은 실행 전 보고서 파일을 지우고(`PrepareJUnit`) 끝난 뒤 읽고 다시 지운다(`CollectJUnit`, `core/gate/junit.go`). 앞 round의 파일이 남거나 후보 commit에 섞이지 않게 하려는 것이며 git 무시 여부에 기대지 않는다. 항목 규칙은 [[맴돌기-판정#gate 실패 항목]]에 있다.

### 옵션을 만드는 곳은 한 곳이다

파싱한 `config.Gate`를 `gate.Options`로 바꾸는 일(명령별 `Paths`·`JUnit`·`AfterTests`, `Prepare`, 선택 전 빈 `Tests`)은 `engine.GateOptions`(`core/engine/gate_run.go`) 하나가 한다. 엔진의 `gateOptions`가 이 값에 변경 입력만 얹고, CLI의 `gateCommand`(`cmd/theora/gate.go`)도 같은 함수를 쓴다. 변환을 두 곳에 따로 두었을 때 CLI 쪽에서 `junit`이 빠져 `theora gate`가 보고서 파일을 지우지 못한 결함이 있었기 때문이다. 시험은 `cmd/theora/gate_contract_test.go`의 `caseGateJUnitCleanup`이다(`theora gate`·`--all`이 낡은 보고서를 지우고 실행 뒤에도 작업트리가 `clean`으로 남는지, `engine.GateOptions`가 `Paths`·`JUnit`을 싣는지).

## 패키지 밖 파일을 읽는 테스트의 선언

옛 Go 패키지 선택기와 `{affected}`는 지워졌다. Go 테스트의 선택은 `tests` 항목이 `core/codegraph` 역방향 도달로 한다([[관계도-테스트-선택]]). 관계도는 import·호출만 알기 때문에, 패키지 밖 파일을 읽는 테스트는 그 의존을 스스로 적어야 한다.

- **선언.** 패키지 밖 파일을 읽는 테스트는 `_test.go` 첫머리 주석 `//theora:reads <패턴>…`으로 독자임을 적는다. 관계도가 이 주석을 읽어(`core/codegraph/diff.go`의 `parseReadsDirectives`) 맞는 파일이 바뀌면 그 테스트 선언을 시드에 넣는다([[코드-관계도]]). 패턴은 저장소 상대 슬래시 경로이고 `path.Match` 세그먼트 glob과 세그먼트 전체를 차지하는 `**`만 쓴다. 끝 `/`·`..`·`\`·`web/src/**.css` 같은 부분 세그먼트 `**`는 `core/policy`가 거부한다. 예: `cmd/theora/console_shell_contract_test.go`는 embed `dist`를 응답으로 단언하므로 그 웹 원본(`web/index.html`·`web/vite.config.ts`·`web/package-lock.json`·`web/public/**`·`web/src/**/*.css`·entry `web/src/main.tsx`)을 선언하고, `core/policy/contracts_test.go`는 저장소 전체 Go 소스를 AST로 보므로 `**/*.go AGENTS.md roles/AGENTS.md`를 선언한다. 하드코드한 "`.go`가 바뀌면 `core/policy`" 분기는 없고 이 선언이 대신한다.
- **어디에 붙이는가.** 파일 첫머리(어느 선언에도 속하지 않는 주석) 선언은 그 파일의 `Test*`에만 붙고 테스트가 없으면 모든 선언에 붙는다(`applyFileLevelReads`, `core/codegraph/go_decls.go`). 그래서 여러 테스트가 공유하는 헬퍼가 읽는 파일은 헬퍼 함수 선언에 직접 선언해야 다른 파일의 호출 테스트까지 전파된다. `core/gate/runners_test.go`의 `pytestWheelDir`(`core/gate/testdata/pytest-wheels/**`)와 `findVitestNodeModules`(`web/package.json web/package-lock.json`)가 그런 예이며, 파일 첫머리에 두면 `core/gate/runners_completeness_test.go`의 `TestStructuredRunnerCompleteness`가 빠졌다.
- **`testdata`는 스캔에서 제외되므로 선언이 유일한 연결이다.** `sources.exclude`의 `**/testdata/**` 때문에 픽스처 변경은 import 간선으로 잡히지 않는다. `core/claude`의 4개와 `core/codex`의 5개 `_test.go`(`provider_fixture_test.go` 포함)가 각자 `testdata/**`를 선언한다. `core/engine/contract_gate_repository_test.go`의 `checkRepositoryFixtureReaders`는 실제 저장소 gate 정의로 wheel 묶음·`web/package.json` 변경이 `TestStructuredRunners`·`TestStructuredRunnerCompleteness`를 고르고 무관한 `core/claude/testdata` 변경은 아무것도 고르지 않음을 확인한다.
- **전체 실행.** `go.mod`·`go.sum`은 Go 항목의 `config`라서, `theora.gate.json` 자신은 정의가 바뀐 것이라서 케이스를 고르지 않고 전체로 돈다([[관계도-테스트-선택#한 번의 선택]]).
- **선언을 잃지 않게 하는 검사.** `core/policy`의 `checkTestOutsideReads`(`core/policy/tests_test.go`)가 `_test.go`에서 `filepath.Join`·`path.Join`의 `".."` 인자, `os.*`·`filepath.*` 호출의 `"../`로 시작하는 literal 인자, `runtime.Caller`를 `repoRoot`라는 함수 밖에서 쓰면 거부하고, `repoRoot()`를 부르는 파일에 `//theora:reads`가 없어도 거부한다. 각 패키지의 `repoRoot`는 `fixture_test.go`(`cmd/theora`는 `fixture_contract_test.go`)에 한 곳씩 있다. 이 검사는 아는 형태만 막는다. 한 덩어리 literal 입력값(`"../x"`를 값으로만 쓰는 경로 거부 시험), git 범위 문자열 `base+".."+head`, 저장소를 읽지 않는 `os.Getwd`는 걸리지 않으므로 그 밖의 경로는 리뷰가 본다.
- **웹 소스를 읽던 Go 검사는 웹으로 옮겼다.** 웹 `t()` literal id가 모든 언어 표에 있는지는 `web/src/lang-ids.test.ts`, 테마 색 대비는 `web/src/theme-contrast.test.ts`가 vitest에서 `import.meta.glob(…, { query: '?raw', eager: true, import: 'default' })`로 읽는다. Go 쪽에는 Go 소스 `lang.Text` id 검사만 남았다. embed `dist`의 응답을 단언하는 Go 테스트(offline 자산 `caseConsoleAssetsOffline` 포함)는 옮기지 않고 웹 원본을 위 `//theora:reads`로 선언한다. 그 안에서만 `console.Hashes`의 시험과 URL 판정 표가 돌기 때문이다.
- **한계.** 관계도 선택과 웹 선택기(`web/scripts/gate.mjs`)는 후보 tree의 코드로 돈다. 그래서 선택 코드를 약화하는 변경 자체는 선택이 막지 못하고 리뷰가 그 diff를 본다(정의는 base 것이라 정의 약화는 막힌다).

재사용 규칙: 엔진은 같은 attempt에서 base·정의·root·환경(run별 임시 경로 제외)이 같으면 앞 candidate gate 결과를 명령마다 재사용한다(`core/engine/gate_skip.go`의 `planCommandReuse`, 프로세스 메모리에만 두며 저장하지 않는다): 통과(skipped 포함) 명령은 `prior..candidate`, 단위로 덮인 실패 명령은 `prior..candidate`에 그 단위(`U\t<경로>`)를 더한 입력, 덮이지 않은 실패·미실행 명령은 `base..candidate`를 쓴다. 결과를 정의 슬롯에 대응시키는 기준은 `CommandResult.DefinitionIndex`이고 `tests` 항목의 재사용은 [[관계도-테스트-선택#다음 round 재사용]]이 정한다.

## 웹 검사 선택: `web/scripts/gate.mjs`

웹 명령 셋(`lint`·`e2e`·`uicheck`)은 `npm --prefix web run gate -- <하위 명령> <목록 파일>`이다. vitest·browser 테스트와 `web/scripts/*.test.mjs`는 이 스크립트가 아니라 `tests` 항목(`vitest`·`node-test` 실행기)이 돈다. 옛 `test`·`browser` 하위 명령은 없어서 부르면 `unknown gate subcommand`와 exit 2다(`runCli`). `gate.mjs`(`runCli`)가 `{changed-file}` 목록(`parseChangedFile`: `M`·`D`·`U` 줄)을 읽어 하위 명령마다 `plan*` 함수로 무엇을 돌릴지 정하고, 돌릴 것이 없으면 `skipped`를 출력하고 exit 0이다. 모듈 그래프(`buildWebGraph`)와 판정 함수는 `web/scripts/gate-graph.mjs`에 있다. 규칙은 셋이다: 그래프로 독자를 고르고, 그래프 밖 독자는 선언하고, 좁힐 근거가 그래프로 확인되지 않으면 전체를 돈다.

- **전체로 도는 조건(모든 하위 명령 공통, `isFullTrigger`).** `web/scripts/` 아래 전부, `web/e2e/owners.json`, `web/package.json`·`web/package-lock.json`, 각 도구 설정(`eslint.config.js`·`playwright.config.ts`·`tsconfig.json`·`vite.config.ts`)과 `theora.gate.json`·`theora.check.json`(`FULL_TRIGGER_FILES`). 선택기 자신과 도구 설정이 바뀌면 선택을 믿을 수 없기 때문이다. `*.md`는 모든 웹 하위 명령에서 무관하다.
- **`lint`(`planLint`, `runLint`).** 전체 조건이면 `.`, 아니면 바뀐 `web/` 파일 중 지금 있는 것만 ESLint Node API로 본다(cache 없음, 경고도 실패). lint가 돌 때(또는 `web/src` 파일이 지워졌을 때)는 `findUncoveredTestOnlyFiles`도 돈다. 앱 entry·browser 테스트 entry에서 닿지 않는 `web/src` 파일(테스트 전용)이 `web/eslint.config.js`의 `testOnlyFiles` glob에 모두 맞는지 확인해, 새 테스트 전용 파일이 시간 상한 금지 lint를 피해 가지 못하게 한다.
- **vitest 테스트가 읽는 웹 밖 파일.** 테스트가 fs로 읽던 `core/lang`·`web/public/push-worker.js`·CSS는 테스트가 `?raw`·`import.meta.glob`으로 import하게 바꾸었고(`vitest.config.ts`의 `css.include: [/\.css\?raw$/]`가 CSS `?raw`를 빈 문자열로 주지 않게 한다), eslint `no-restricted-imports`가 `web/src`에서 `node:fs`·`fs`(`*.browser.test.ts` 제외)를 막는다. 이렇게 해야 `tests`의 관계도 선택이 그 의존을 본다.
- **`e2e`(`planE2E`)와 `uicheck`(`planUICheck`).** 둘 다 후보 안 변경이 있어야 돈다. 후보는 앱 entry(`web/src/main.tsx`)의 import 닫힘, `web/index.html`, `web/public/**`, browser 테스트가 아닌 `web/e2e/**`, `web/fixture-proxy.ts`, 도구 설정이고, Go는 `go list -deps -json ./cmd/theora`가 낸 이 모듈 패키지의 `GoFiles`·`EmbedFiles`(`loadGoDeps`: `//go:embed`의 `all:` 접두사를 뗀 패턴, 지운 embed 파일 포함)·`go.mod`·`go.sum`이다. 테스트 전용 파일과 `*.md`는 후보 밖이다. `uicheck`는 좁히지 않는다. `e2e`는 아래 소유표로 좁힐 수 있을 때만 spec 일부를 돌고, 아니면 `e2e: full (<이유 파일>)`을 출력하고 전체를 돈다. `U` 줄이 spec 파일이면 그 spec은 반드시 돌고(지운 spec은 버린다), spec으로 풀리지 않는 `U`는 전체다.
- **e2e 소유표(`web/e2e/owners.json`, 설명은 `web/e2e/README.md`).** 화면 디렉터리(`web/src/screens/<s>`) → 그 한 화면 안에서만 이동·마운트하는 spec 목록이다. 여러 라우트 화면을 지나거나 전역 동작을 보는 spec(`board*`·`boot`·`decisions`·`detail*`·`gestures`·`graph`·`header`·`inbox`·`parity`·`push`·`shell`·`theme`)은 표에 두지 않고 후보 안 변경이면 늘 돈다. 옛 표가 이런 spec을 일부 화면 키 아래에만 적어서 다른 화면 변경에서 빠지던 결함이 있었다.
  - **좁힐 수 있는 파일(`narrowScreenForFile`, `isGraphNarrowable`, `isScreenContained`).** `screens/<s>/` 아래 `.ts`·`.tsx`이면서 ① 최상위 부작용이 없고(`hasTopLevelSideEffects`: 선언·함수·literal·`as const` 초기값만, 배열·객체 literal은 원소까지 재귀) ② `route.tsx`·그 직접 import·전역 `import.meta.glob` 등록부 대상(`*/settings.tsx`·`*/detailTab.tsx`)이 아니고 ③ 리터럴이 아닌 `import()`·비 eager glob에 닿지 않으며 ④ importer를 거슬러 올라가도 `screens/<s>/` 밖으로 나가는 간선이 `web/src/app/App.tsx`의 route glob뿐이어야 한다. 그러면 `<s>`의 spec과 표에 없는 spec만 돈다. 하나라도 어긋나거나 `<s>`가 표에 없으면 전체다. CSS는 route glob이 모든 화면 CSS를 부팅 때 전역으로 넣으므로 좁히지 않는다. route의 default export가 모든 화면과 함께 검사되는 전역 표라서 `route.tsx`와 그 직접 import는 같은 이유로 제외된다.
- **JUnit·멈춘 단위.** vitest·node-test 케이스는 `tests` 실행기 스크립트가 직접 보고하므로([[테스트-실행기-보고]]) 여기 JUnit은 e2e뿐이다. Playwright는 `web/playwright.config.ts`의 reporter에 기본 junit(e2e 보고서)와 `./scripts/gate.mjs`(기본 export `GatePlaywrightReporter`)를 함께 둔다. Playwright JUnit reporter에는 `onError`가 없어 worker teardown·test 밖 오류가 testcase가 되지 않으므로, 이 reporter가 `onError`를 모아 `file` 없는 testcase(`classname="(outside tests)"`)로 JUnit에 더한다. 엔진은 이것을 `File` 없는 항목으로 읽으므로 "덮이지 않음"(전체 재실행)이다. 같은 reporter가 환경 변수 `THEORA_UNIT_FILE`에 `START <id>`·`END <id>` 줄을 덧붙여 stop 때의 멈춘 단위를 만든다(위 "사람이 멈춘 검사"). 실패 key에 섞이는 시간·시각·포트·임시 경로는 `normalizeFailureText`(`gate.mjs` 안의 같은 규칙)가 지운다.
- **표 시험.** `web/scripts/gate.test.mjs`(선택 규칙·전체 조건·`U`·glob·부작용 판정), `web/scripts/test-only.test.mjs`(테스트 전용 glob 검사), `web/scripts/limits.test.mjs`(시간 상한 해제 설정 단언)는 `tests`의 `node-test` 항목이 돈다.
- **남은 빈틈.** entry가 아닌 TSX가 동적 import로 새 CSS chunk를 만드는 경우 같은 변경은 Go 쪽 dist 선언에 걸리지 않는다(지금 그런 동적 import는 없다). 소유표·부작용 판정은 이유 파일을 출력해 표를 넓힐 근거를 남긴다.

## 수동 실행

`theora gate [--all] --project <경로>`(`cmd/theora/gate.go`)는 현재 tree의 gate를 설정 파일 없이도 실행하고 명령별 argv·exit·stdout·stderr를 출력한다. `--all`은 `{changed-file}`을 추적 파일 전체(`M`)로 채우고 `paths`를 무시한다. `--all`이 아닐 때는 merge-base·index·작업 트리·미추적 경로 중 작업 트리에 없는 경로를 `D`로 적는다(`.theora/` 아래는 뺀다). `prepare`나 `tests`가 있으면 `.theora/` 아래 자료를 만들기 전에 저장소 `info/exclude`에 `/.theora/`를 더하고, `prepare` 연결과 `tests` 케이스 선택·실행까지 같은 경로로 한다([[환경-준비-캐시]], [[관계도-테스트-선택#CLI에서의 theora gate]]). `--all`은 모든 `tests` 항목을 전체 실행한다. 모두 통과하면 exit 0, 명령 실패는 1, 파일 없음은 `검사 없음`과 exit 0, 잘못된 형식은 2다. 파일 없음의 exit 0은 검사 통과 증거가 아니다.

## 구조 검사기

gate의 늘 도는 명령 하나가 `cmd/structurecheck`(구현은 `internal/structurecheck`)다. Go source의 logical line, cyclomatic complexity, nesting을 AST로 재고 production 600줄·테스트 900줄·함수 100줄·복잡도 15·중첩 4의 하드 상한과 `go/format` 일치를 판정한다. 규칙과 판정 우선순위는 [[개발-규칙과-문서]]에 있다.

검사 대상 파일은 검사기가 디렉터리를 훑어 고르지 않고 git 규칙으로 받는다. `cmd/structurecheck/main.go`의 `checkWorktree`가 `gitops.WorktreeFiles`로 목록을 받아 `structurecheck.Check(root, paths)`에 넘기고, `Discover`(`internal/structurecheck/discovery.go`)는 그 목록의 `.go`만 읽는다. 목록은 `git ls-files -z --cached --others --exclude-standard` 결과 중 작업트리에 있는 것이라 `.gitignore`가 가리는 `node_modules`·`.venv`·`target`·`dist` 같은 의존성·빌드 산출물은 언어와 무관하게 빠진다. 이 이름 목록은 검사기에 없다. Git이 추적하는 파일은 무시 규칙에 걸려도 대상이어서 추적 중인 소스를 `.gitignore`로 검사에서 숨길 수 없고, 무시된 미추적 파일은 capture가 후보 commit에 넣지 않으므로 대상이 아니다. root가 Git 작업트리가 아니면 목록 실패이므로 파일 0개로 통과하지 않고 discovery 실패(exit 2)다. `vendor`·`testdata` 자동 예외, symlink 처리(디렉터리 symlink는 따라가지 않음, root 밖을 가리키는 파일 alias는 discovery 실패)는 그대로다. 정책 본문은 `docs/code-structure-policy.md`의 "Source discovery"이고 목록 함수는 [[Git-경계#작업트리 파일 목록]]에 있다.

## 무출력 한도

웹 테스트에는 테스트별 시간 상한이 없어서 끝나지 않는 테스트 하나가 gate를 몇 시간씩 붙잡은 적이 있다. 구현자 `run` 도구는 이미 `tools.run_idle_timeout`을 무출력 한도로 쓰는데(`core/agent/task_command.go`) 엔진이 돌리는 gate는 그 한도를 넘기지 않았다. 지금은 넘긴다.

- **걸리는 곳.** `runGate`(`core/engine/gate_run.go`)가 `opts.IdleTimeout`에 `e.settings().RunIdleTimeout`을, `opts.Clock`에 `e.deps.Clock`을 넣는다. `runGate`는 프로젝트 gate와 병합 tree gate(`gate`, `core/engine/stages.go`)의 입구다. 후보 검사(`runCandidateChecks`의 `checkOptions`, `core/engine/checks_stage.go`)는 이 값을 넣지 않으므로 Task `checks`와 base/candidate 회귀 검사에는 무출력 한도가 없다. 설정은 `tools.run_idle_timeout`(기본 30분 → [[설정]])이고 `runGate`를 부를 때마다 `e.settings()`의 그때 값을 읽는다.
- **시계.** `startIdle`(`core/gate/command_idle.go`)가 명령마다 감시를 만들고 stdout·stderr에 바이트가 올 때마다(`idleWatch.activity`) 마지막 출력 시각을 갱신한다. 한도는 마지막 출력에서 다시 시작하며, 시작부터 재는 상한은 없다. `Clock`은 테스트가 가짜 시계를 넣는 자리다.
- **끊김은 gate 실패다.** 한도에 닿으면 `no output for <한도>: context.DeadlineExceeded`를 원인으로 그 명령의 context만 취소한다(`runCommand`의 `context.WithCancelCause`). 부모 context는 살아 있으므로 `gate`의 `ctx.Err() != nil` 분기(`stageStop`)를 타지 않고 `graph.GateFailed`(병합 tree gate면 `MergedGateFailed`)로 닫힌다. 사람이 멈춘 검사(`stopped_check`)가 아니고, 오류는 `errors.Is(err, context.DeadlineExceeded)`로 판별된다. 같은 attempt의 수정 round로 이어진다.
- **끝나지 않은 테스트 이름.** 한도로 끊긴 명령도 취소된 명령이므로 `runCommand`가 `Tail`과 `Units`(`THEORA_UNIT_FILE`에서 시작했으나 끝나지 않은 단위)를 `CommandResult`에 남긴다. `Summary`(`core/gate/text.go`)는 `Units`가 있는 명령의 줄 바로 다음, 출력 발췌 앞에 `cut before finishing; unfinished units: <쉼표로 이은 단위>` 한 줄을 쓴다. 단위가 없으면 이 줄이 없다. 이 요약은 `a.gateOutput`과 run 결과 `output`에 들어가 수정 round의 gate 결과로 전달되도록 설계되었다(설계 의도이며 운영에서 구현자 입력을 확인한 기록은 아직 없다). 단위를 파일에 쓰는 쪽은 Playwright reporter와 `tests`의 vitest·node-test·pytest 어댑터 스크립트다. 일반 Go `commands`는 이 줄이 나오지 않는다. `tests`의 Go 실행기는 파일 없이 `test2json`에서 시작했으나 끝나지 않은 케이스를 `Units`로 직접 채운다(`goTestCollector.unfinishedUnits`, [[테스트-실행기-보고]]). 아래 "사람이 멈춘 검사"의 단위 파일을 본다.
- **시험.** `core/engine/contract_gate_absent_test.go`의 `caseGateIdleTimeoutAndClock`(gate가 받은 `Options`의 `IdleTimeout`·`Clock`), `core/gate/contracts_test.go`(silent 명령의 끊김·원인·한도 문장), `core/gate/text_test.go`(`Units` 줄의 유무). 이 문서가 확인한 것은 코드 읽기이며 운영 환경에서 실제 끊김을 관찰한 증거는 아니다.

## 사람이 멈춘 검사

후보 checks·2a 회귀 검사·후보 gate·병합 tree gate 중 사람이 stop하면 그 명령이 어디서 멈췄는지가 남는다. 목적은 멈춘 테스트를 끊은 뒤 다시 start했을 때 구현자가 같은 자리부터 보게 하는 것이다.

- **판별.** `humanStop`(`core/engine/stages.go`)이 `job.userStop && !job.restartStop`으로 본다. 재빌드 교체·재시작·엔진 종료로 끊긴 것은 그대로 `interrupted`다. 사람 stop이면 단계 run이 새 실패 값 `stopped_check`(`core/graph/model.go`)로 닫힌다. attempt 사건은 지금처럼 `Interrupted`→`UserStopped`라 Task는 `paused/user_stop`이고 attempt를 쓰지 않으며 salvage도 만들지 않는다. 사건까지 바꾸면 멈춘 Task가 `ready`로 돌아가 다시 돌기 때문이다.
- **값.** `core/gate/stopped.go`의 `StoppedPosition(report)`가 `StoppedCheck{Commands}`를 만든다: 정의 argv, 경과 초, 출력 뒤쪽 4 KiB(`tailBuffer`, 명령마다 stdout·stderr를 섞어 보관. 출력 한도는 앞쪽만 남기므로 따로 둔 것), 끝나지 않은 단위. 결과는 run 결과의 `stopped`에 저장된다.
- **단위 파일.** `core/gate`가 명령마다 run 임시 디렉터리에 `unit-<n>.txt`를 만들고 그 경로를 환경 변수 `THEORA_UNIT_FILE`로 준다(`Options.Env`가 아니라 명령 env 끝에 덧붙인다. `gate.Environment` 허용 목록에 넣으면 명령별 값이 없는 `RunCommand`가 바깥 값을 물려받는다). 테스트 실행기가 `START <id>`·`END <id>` 줄을 덧붙이고, 엔진은 `unfinishedUnits`로 시작했으나 끝나지 않은 id를 정렬해 단위로 쓴다. 명령 출력에 섞지 않는 이유는 전체 실행의 출력 한도와 events 저장을 키우지 않으려는 것이다. 이 파일을 쓰는 쪽은 `web/scripts/gate.mjs`의 Playwright reporter(위 "웹 검사 선택")와 `tests`의 스크립트 어댑터다. 일반 `commands`는 이 파일을 쓰지 않으므로 단위가 비고 출력 끝부분만 남는다. 환경 지문 계산은 `THEORA_UNIT_FILE`을 뺀다(`core/engine/gate_skip.go`).
- **다시 시작.** `fixRoundEnd`가 `stopped_check` gate·review row도 재개 술어로 받으므로 `resumeEntry`가 `implement`로 가고 round가 올라간다. 되살린 구현자 입력의 첫 글은 `# 사람이 멈춘 검사`(`stoppedRoundMessage`, `core/engine/merge_continue.go`)다. 병합 tree gate에서 멈췄으면 `finishMergedGate`가 merge row를 `stopped_check`로 닫고 `Continue`를 남겨 `continueMergedRound`가 같은 base·candidate로 이어 간다. 그대로 submit하면 같은 gate가 다시 멈추므로 `mergedRoundMessage` 대신 이 글을 쓴다.
- **되풀이·집계에서 뺀다.** 사람 stop은 `previousGateFailure`의 비교 상대가 아니고(`core/engine/attempt_loop.go`), `ConsumesAttempt`는 이 값을 소비로 세지 않으며, 회고 gate 실패 집계·`usage`의 실패 수·attempt 장부(`interrupted`처럼 `open`)에서도 실패로 세지 않는다(`core/store/retro_runs.go`, `core/store/usage.go`, `core/store/attempt_ledger.go`).
- **보이는 곳.** `gateProgressLabel`은 gate뿐 아니라 review 단계의 checks에도 경과를 보이고(checks가 끝나면 진행 기록을 비워 reviewer가 도는 동안 낡은 경과가 오르지 않게 한다), `stoppedCheckLabel`(`cmd/theora/console_log.go`)이 멈춘 run의 머리에 명령·경과·단위를 적는다. landing check는 단계가 아니라 별도 규칙이다 → [[엔진-스케줄러#멈춘 명령이 남을 붙잡지 않는다]].

## 실패 항목

후보 검사·후보 gate·병합 뒤 gate는 끝날 때 명령별 원문 결과(`Report`)에서 실패 항목(`gate.FailureItems`, `core/gate/go_output.go`)을 한 번 만들어 run 결과의 `failure_items`에 저장한다. 실패한 Go 테스트는 패키지별 말단 이름이, `--- FAIL` 없이 실패한 패키지는 패키지 항목이, JUnit이 있는 명령은 testcase별 항목이, `tests` 단계의 실패 케이스는 `test` 항목이, 그 밖의 실패는 argv·exit·`normalizeFailureText`로 소요 시간·시각·임시 경로·포트·ANSI 색을 지운 출력 발췌의 SHA-256이 식별자(`key`)다. 테스트 계열 항목은 사유와 무관한 `test_key`와, 사유(정규화한 발췌)까지 묶은 `loop_key`를 함께 가진다. 기대한 base 실패와 잘린 출력은 항목이 아니다. 엔진의 되풀이 판정과 회고의 테스트별 실패 지표(`core/store/retro_runs.go`의 `gateMetrics`)는 이 저장된 항목만 읽는다 → [[맴돌기-판정#gate 실패 항목]].

## 로그와 확인

gate 명령 결과는 run의 `tool_result` 이벤트로 남고 진행 상황은 `runs.progress`에 갱신된다(`gateEvents`). 구현자는 `read_output`으로 잘린 출력을 읽는다([[에이전트-루프]]). 착륙 뒤 검사 통과를 실사용 확인으로 넓히지 않는다 — 운영 관찰은 [[개발-규칙과-문서]]의 확인 방법을 따른다.

흐름 속 위치는 [[Attempt-단계와-병합]]을 본다.
