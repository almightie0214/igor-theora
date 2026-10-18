# 테스트를 계약 단위로 줄이고 프로세스 없이 돌린다 (test-contract)

운영자는 테스트가 설계의 약속 하나에 하나씩만 있고, gate가 프로세스를 거의 띄우지 않으며, 그 상태가 Task마다 되돌아오지 않는 것을 본다.

## 0. 결과

사용자 결정(2026-10-18): "테스트가 너무 과해. 단단한 원칙대로 테스트 지우고, 경로 정리하고, path도 필요하면 수정하고."

- 테스트 코드 줄 수가 제품 코드 줄 수 이하가 된다. 지금 `core/**`·`cmd/**`의 `_test.go`는 637개 파일 128,744줄(물리 줄, Test 함수 2,384개, 서브테스트 1,074개)이고 같은 범위의 제품 코드는 57,816줄이다. 완료 판정은 `core/policy`가 같은 범위를 같은 단위(토큰 줄, §3.4-2와 같은 셈법)로 잰 값이며, 첫 Task가 그 기준선을 §2의 상한 표에 적는다. 예상 결과는 물리 줄 약 33,000줄이다.
- 테스트가 자식 프로세스를 띄우지 않는다. 예외는 §2의 다섯 파일뿐이다. 지금은 `_test.go` 52개 파일이 `os/exec`를 import한다 (engine fixture의 실제 git 분기, `newGitFixture` 66곳, cmd의 `gitProject`·`readyRunProject`·`gitTest` 직접 git, console 테스트 16개 파일이 각각 띄우는 node 브라우저 runner, agent 도구·gate·structurecheck·gatetest의 자식 프로세스).
- 남는 테스트는 `docs/core/TESTS.md`의 계약 하나에 하나다. 계약은 설계 절 번호가 있는 외부 관찰 약속이고, 테스트 이름이 계약 이름이다.
- 되돌아오지 않는다. `core/policy` 테스트가 패키지별 테스트 줄 상한과 `os/exec` 허용 파일 목록을 들고 gate마다 실제 저장소를 검사한다. 정리 Task 4~7은 둘 다 측정값으로 **내린다**. 테스트 줄 상한을 올리는 변경은 이 Goal 안이든 뒤든 같은 diff에 TESTS.md 계약 추가와 그 이름의 테스트가 있고 리뷰가 그것을 확인할 때만 허용된다. `os/exec` 허용 목록은 §2의 다섯 파일 밖으로 늘릴 수 없다. 리뷰 규칙은 계약 없는 테스트 추가를 blocking으로, 계약 없는 테스트 삭제를 범위 위반이 아닌 것으로 바꾼다.
- `core/gitops`가 Windows의 `cmd\git.exe` 래퍼 대신 실제 `git.exe`를 실행해 래퍼가 만드는 추가 프로세스가 없어진다 (측정 2.46 → 약 1.2 프로세스/호출).

리뷰 전 필수: implementer가 각 Task의 좁은 검사를 수행하고 명령·대상 commit·exit·출력 원문(긴 출력은 `run` 결과 파일의 call id)을 `submit.summary`에 적는다. implementer는 `.theora/` 아래에 쓰지 못하므로(§7.3) 파일 보관은 운영자가 `.theora/evidence/test-contract/<task-id>/`에 한다. 전체 검사는 gate가 한다. 각 Task는 gate exit 0과 독립 리뷰 PASS 뒤 엔진이 병합한다.

착륙 뒤 운영 관찰: 운영자가 `TESTS.md`의 계약 목록을 읽어 빠진 약속이 있는지 보고, 실제 gate 한 번의 wall time과 `spawnwatch.ps1`의 프로세스 수를 `.theora/evidence/gate-slowdown-20261015/README.md`의 기준(단독 gate 233 s, 프로세스 수만 개)과 비교해 이 절에 적는다.

## 1. 부족한 것

1-1. 테스트가 계약이 아니라 구현 분기를 베낀다. `core/engine`은 Test 함수 721개(44,099줄, 제품 15,544줄의 2.8배)이고 기능 하나에 top-level 테스트가 10~15개다 (MergedGate 15, LineBudget 14, DesignReview 13, Inherit 13: `RejectsMismatchedHead`·`CarriesSameNumber`·`MovedHeadKeepsTalk`처럼 if문 하나에 하나). `cmd/theora`는 697개(40,348줄, 2.4배), `core/store` 280개(1.8배), `core/agent` 262개(1.6배), `core/policy` 16개(5.0배)다. 분기를 고치면 테스트 묶음이 깨지고 Task는 테스트를 고치는 대신 하나 더 붙인다.

1-2. 분기 테스트의 비용이 e2e다. engine 테스트 파일 103개가 `newFixture`(sqlite + 저장소 + 자식 gate + tick 루프)를 띄우고 신호를 기다린다. 테스트 안의 `time.Sleep`·`awaitSignal`·`waitFor`·`Eventually` 지점이 271곳이다. 이름이 E2E인 것은 97개지만 비용은 거의 전부가 e2e다.

1-3. 가짜 Git(`core/engine/fake_git_test.go`, 메모리 구현)이 있는데 유일한 경로가 아니다. `core/engine/fixture_test.go`는 373·651·778행에서 실제 git을 띄우는 분기를 유지하고(`isolate real Git consumers` 절충), `race_test.go`는 git을 직접 띄우며, `cmd/theora`의 일반 store fixture(`projectStore`, `configProject`)는 프로세스가 없지만 `gitProject`(36곳)·`readyRunProject`·`gitTest`는 실제 git을 띄우고 `state.go:126` 같은 소비자가 `gitops.Open`을 안에서 부른다. `core/store/execution_test.go:22`도 `git init`을 띄운다. `core/agent`(`tools_test.go`·`skills_test.go`·`assistant_ask_test.go`)와 `core/gate`·`cmd/structurecheck`·`cmd/gatetest` 테스트는 git 외의 자식 프로세스를 직접 띄운다. console 테스트 16개 파일은 각각 node runner를 띄운다.

1-4. 줄이는 Goal이 늘어나는 구조를 이기지 못했다. test-prune(G-203)의 base 5ace90ae에서 테스트는 126,595줄이었고 완료 뒤 HEAD는 128,744줄이다. 지운 양보다 그 사이 Task들이 리뷰 PASS를 위해 붙인 테스트가 많다. 비용을 줄인 Goal(lean-gate-tests, fake-git-tests, slow-tests, test-wait, gate-test-headroom)도 같은 자리로 돌아왔다. 양을 책임지는 기계 검사가 없다.

1-5. 규칙이 삭제를 막는다. DESIGN §3.5-1은 "테스트를 지우거나 건너뛰지 않는다", REVIEW-PROTOCOL 57행은 테스트 삭제를 §3.5 밖 blocking으로, 52행은 "이름이 적힌 테스트" 존재 확인만 요구하고 계약 근거는 묻지 않는다. §3.3은 "`core/agent`의 git 출력 처리와 `cmd/theora`의 저장소 읽기는 실제 git", "흐름 경계마다 실제 git E2E 하나"를 허용한다. IMPLEMENTER-BRIEF 25행도 같다. 실행 중 알림 `test_deleted`(`core/agent/rules.go:69`, §17.28 표)는 Task가 명시하지 않은 테스트 삭제를 복원하라고 한다.

1-6. 프로세스 하나가 커널 객체를 남긴다(이 PC: 프로세스 생성마다 File 1·IoFE 2·D2d 1 객체가 커널에 남고 다시 시작으로만 사라진다. 생성 언어·방식과 무관, `.theora/evidence/gate-slowdown-20261015/README.md`). 보통 프로그램은 spawn이 드물어 드러나지 않고, theora는 gate와 에이전트의 테스트로 초당 평균 43개를 띄워 드러낸다. 드라이버 탐색은 이 PC 한정이고, theora 쪽 해결은 spawn 수다. `core/gitops/repo.go:309`는 PATH의 `git`을 쓰는데 Windows Git의 PATH 항목은 `cmd\git.exe` 래퍼라 호출당 프로세스 둘이다 (측정 2.46 대 1.22). `Repo`는 `Open`(`repo.go`)과 `InspectProject`(`repo.go:95`) 두 곳에서 만들어진다.

1-7. `theora.budget.json`은 쓸 수 없다. §3.1 "Task는 이 파일을 고치지 않는다"를 엔진이 기계적으로 지킨다 (`core/engine/line_scope.go:38`, `line_budget.go:267`은 변경을 거부하고, `cmd/theora/line_budget.go:31`과 `engine.LineBudget`은 다섯 필드만 전달한다). 새 상한은 그 파일 밖에 있어야 한다.

## 2. 규칙

**계약.** 한 문장으로 적을 수 있고 DESIGN 절 번호가 있는 외부 관찰 약속이다. 거부·충돌·사이클 같은 실패 입력에 대한 약속도 계약이다 (IMPLEMENTER-BRIEF 21행 유지). 구현의 분기(오류 문구, 필드 유무, 내부 상태 전이 순서, 같은 경로의 다른 입력)는 계약이 아니다. 계약 하나에 top-level 테스트 하나이고, 입력 변형은 그 안의 표 한 줄이다. 테스트 이름은 `Test<계약 이름>`이며 `docs/core/TESTS.md`에 패키지별로 `계약 이름 — 한 문장 — DESIGN §n`이 적힌다. TESTS.md에 없는 테스트는 보호 대상이 아니다. 이 Goal이 새로 넣는 테스트(`TestTestLineCeiling`, `TestExecAllowedFiles`, `TestGitPathSkipsWrapper`)도 그 Task에서 TESTS.md에 적는다.

**세 층.**
1. 순수 로직 (`core/policy`, `core/config`, `core/graph`, `core/store`의 질의, line budget 산술 등): fixture 없음, 저장소 없음, 표 테스트.
2. 엔진·명령 계약 (`core/engine`, `cmd/theora`, `core/agent`): `Deps.Git`은 가짜 Git, provider는 scripted fake, 실행기(자식 프로세스)는 소비자 정의 인터페이스의 가짜. fixture는 tick을 직접 부른다. 동기화는 channel 수신(시작·스트림 진입/해제·취소·종료의 신호, background job의 join)으로만 하고, `time.Sleep`·주기적 폴링·벽시계 "일어나면 안 됨" 창은 두지 않는다. 신호가 안 오는 실패는 `t.Deadline()`으로 만든 context 하나가 끊는다 (`go test`의 기본 `-timeout`은 10분이고 `-timeout=0`이면 deadline 없음).
3. 실제 실행 스모크: 아래 다섯 파일만 `os/exec`를 import한다.
   - `core/gitops/smoke_test.go`: 실제 git으로 증명해야 하는 결과(병합 commit·충돌 표식·worktree·ref CAS·push 거절·crash 뒤 디스크 상태, `WithBranch`·`InspectProject`의 실제 동작). 테스트 10개 이하.
   - `core/engine/fake_git_contract_test.go`: 가짜가 돌려주는 결과 종류마다 실제 `gitops.Repo`와 같은 결과임을 확인한다 (§3.3 유지).
   - `core/gate/process_test.go`: 실행기의 deadline·process tree 종료.
   - `core/agent/boundary_test.go`: §7.3 경로 경계의 실제 디렉터리 링크(Windows symlink 권한이 없으면 junction, `mklink /J` 한 번). 다른 agent 테스트의 도구 실행은 가짜 실행기다.
   - `cmd/theora/console_browser_test.go`: node 브라우저 runner를 띄우는 유일한 함수. console 동작 검사 `.mjs`는 이 함수를 거친다 (파일당 runner 하나). 화면·스타일·뷰포트 sweep `.mjs`는 두지 않는다 (UI 기준은 리뷰가 본다).
   그 밖의 `_test.go`에 `os/exec` import가 있으면 `core/policy`의 `TestExecAllowedFiles`가 실패한다.

**가짜 Git.** `core/engine/fake_git_test.go`는 유지하되 TESTS.md의 engine 계약이 쓰는 연산만 남긴다. `fixture_test.go`의 실제 git 분기와 `newGitFixture`, `race_test.go`의 직접 git은 삭제한다. `cmd/theora`는 engine의 `Git`이나 engine 테스트의 `fakeGit`(비공개)을 가져오지 않는다 (§3.2 interface는 소비자가 정의, 수출 금지). cmd가 git을 쓰는 소비자(`state.go:126` 등 `gitops.Open`을 안에서 부르는 곳)는 cmd 소유의 필요한 메서드만 가진 인터페이스를 받도록 생성·주입을 바꾸고, cmd 테스트는 그 인터페이스의 작은 가짜를 쓴다. `core/agent`의 직접 git 실행(`search.go:182`)과 gate 실행(`tools.go:391`)은 agent 소유 실행기 인터페이스를 거치고 테스트는 가짜를 넣는다.

**상한 (ratchet).** `core/policy/tests_test.go`가 두 표를 상수로 든다. (a) 패키지 디렉터리별 테스트 토큰 줄 상한(`core/**`·`cmd/**`의 `_test.go`, 셈법은 §3.4-2와 같고 측정 함수 `MeasureTests(root)`가 테스트 줄과 같은 범위의 제품 줄을 따로 돌려준다; 기존 `MeasureBudget`의 범위·집계는 바꾸지 않는다). (b) `os/exec`를 import해도 되는 `_test.go` 파일 목록. `TestTestLineCeiling`은 실제 저장소를 재서 패키지마다 상한 이하이고 합이 상한 합 이하임을, `TestExecAllowedFiles`는 목록 밖 import가 없음을 검사한다. 첫 Task는 두 표를 지금 측정값(52개 파일)으로 채우고, 각 패키지 Task는 자기 패키지의 상한과 목록 항목을 삭제 뒤 값으로 **내린다**. 목록의 항목은 같은 패키지 안의 기존 항목들을 §2의 지정된 최종 파일 하나로 바꾸는 교체만 허용한다 (`core/gitops/*` → `smoke_test.go`, `core/agent/*` → `boundary_test.go`, `cmd/theora/console_*` → `console_browser_test.go`). 목록을 다섯 파일 밖으로 늘리는 diff는 blocking이다. 상한을 올리는 diff는 같은 diff에 TESTS.md 계약 추가와 그 이름의 테스트가 있을 때만 허용하고 그 밖에는 리뷰가 blocking으로 본다. 상한을 고치는 Task는 `core/policy/tests_test.go`를 허용 경로에 가진다. `theora.budget.json`·`engine.LineBudget`·§3.1은 바꾸지 않는다.

**리뷰·구현 규칙 개정.**
- DESIGN §3.3: 위 계약·세 층·다섯 파일 예외·ratchet을 적고, "`core/agent`의 git 출력 처리와 `cmd/theora`의 저장소 읽기는 실제 git", "흐름 경계마다 실제 git E2E 하나(`newGitFixture`)"를 지운다. 45분·60분 상한 문장은 그대로 둔다 (측정 뒤 별도 Goal).
- DESIGN §3.5-1: "테스트를 지우거나 건너뛰지 않는다"를 "TESTS.md의 계약을 검사하는 테스트는 지우거나 건너뛰지 않는다"로 바꾼다.
- §7.3(`07-agent.md:55`): 경로 경계 fixture가 `core/agent/boundary_test.go`에 있고 그 파일만 프로세스를 띄운다고 적는다.
- REVIEW-PROTOCOL 52행: 완료 조건 테스트 이름이 TESTS.md에 있는지도 확인한다. 57행: TESTS.md에 없는 테스트의 삭제는 범위 위반이 아니다. 79행 테스트 품질에 "새 테스트가 계약 없이 구현 분기를 검사하면 blocking, `core/policy/tests_test.go`의 상한을 올리는 diff는 같은 diff의 TESTS.md 계약 추가와 그 이름의 테스트를 확인하고 없으면 blocking, 목록을 다섯 파일 밖으로 늘리면 blocking"을 더한다.
- DESIGN §3.4: 기계 검사 목록에 8번 테스트 토큰 줄 상한(패키지별·합계, `core/**`·`cmd/**`)과 9번 `os/exec` 허용 파일 목록(같은 범위)을 더한다.
- IMPLEMENTER-BRIEF 21·25·66·67행을 세 층 규칙에 맞춘다 (가짜 Git은 engine 밖에서도 쓴다, 실제 git은 gitops 스모크만).
- `test_deleted` 알림(`core/agent/rules.go:69`, §17.28 표의 같은 행): "TESTS.md에 있는 테스트의 삭제·개명은 Task가 명시적으로 요구할 때만 허용된다. 목록에 없는 테스트는 복원하지 않는다"로 바꾼다. 기존 테스트 `core/agent/rules_test.go`의 기대 문구만 같이 고친다.

**git 경로.** `Repo`를 만드는 두 곳(`Open`, `InspectProject`)이 새 `gitExecutable()`로 경로를 정해 `Repo` 필드에 들고 `WithBranch` 복사본이 공유하며 `repo.go:309`의 `"git"` 자리에 쓴다. `gitExecutable()`은 `exec.LookPath("git")` 결과가 `<root>\cmd\git.exe`이고 `<root>\mingw64\bin\git.exe`가 있으면 후자, 아니면 LookPath 결과 그대로다. 프로세스를 띄우지 않는 순수 함수이며 다른 OS·설치 형태는 그대로다. 설정 키·환경변수는 두지 않는다.

## 3. 하지 않는 것

- 제품 코드의 동작·git 호출 수·gate 정의(`theora.gate.json`)·45분/60분 상한·`theora.budget.json`을 바꾸지 않는다. go-git 같은 라이브러리 전환, 실행기 공유, 드라이버 조사는 이 Goal 밖이다.
- mock 프레임워크·codegen·새 의존성·테스트 전용 환경변수·전역 배율을 넣지 않는다.
- 테스트 시간 상한을 깎기 위한 `t.Parallel` 조정이나 대기 상수 조정은 하지 않는다. 대기 자체를 없앤다.
- 운영 DB·설정·자격·고정 포트를 쓰지 않는다. main에 직접 commit·push·병합하지 않는다.

## 4. Task

경로 표기: 변경 허용 경로는 엔진이 접두어로 대조하므로 디렉터리로 적는다. 각 단락의 "production 변경"이 그 디렉터리 안에서 고쳐도 되는 제품 파일의 전부이며, 그 밖의 제품 파일 변경은 범위 위반이다.

1. **`test-rules` — 테스트 규칙·상한·리뷰 규칙을 바꾼다** (production: `core/policy` 측정 함수 약 40~60줄, `core/agent/rules.go` 문구 한 줄). 읽기: 이 설계 §0~3, DESIGN §3.2~3.5·7.3·17.28, REVIEW-PROTOCOL, IMPLEMENTER-BRIEF. 부족한 것: 1-4·1-5·1-7. 완료 조건 테스트: `TestTestLineCeiling`(`core/policy`: 실제 저장소에서 패키지별·합계 테스트 토큰 줄이 표 이하; 임시 모듈 fixture로 초과 시 실패·동일 시 통과·제품 줄 미포함도 검사), `TestExecAllowedFiles`(`core/policy`: 실제 저장소에서 목록 밖 `_test.go`의 `os/exec` import 없음; 임시 모듈 fixture로 목록 밖 import 실패·목록 안 통과). 두 표의 첫 값은 이 Task가 잰 현재 값과 현재 52개 파일이라 이 Task의 gate에서 통과한다. `TESTS.md`는 §2 규칙 머리말·패키지별 빈 절·`core/policy` 절의 위 두 계약으로 만든다. `core/agent/rules_test.go`의 기대 문구를 고친다. 변경 허용 경로: `core/policy/`, `core/agent/rules.go`, `core/agent/rules_test.go`, `docs/core/design/03-budgets.md`, `docs/core/design/07-agent.md`, `docs/core/design/17-28-babysitter.md`, `docs/core/REVIEW-PROTOCOL.md`, `docs/core/IMPLEMENTER-BRIEF.md`, `docs/core/TESTS.md`. touches: 같다. deps: 없음.

   brief — 왜: 규칙이 테스트 삭제를 막고 양을 재는 검사가 없다. 무엇을: 계약 규칙·다섯 파일 예외·ratchet 표·리뷰 규칙 개정. 어떻게: policy 검사 둘(현재 값으로 시작)과 문서 다섯 곳, 알림 문구 하나. 리뷰 전 필수 검사는 `go test ./core/policy ./core/agent -count=1`과 `go run ./cmd/structurecheck -root .`이다.

2. **`contract-list` — 패키지별 계약 목록을 적는다** (문서만). 읽기: 이 설계 §2, DESIGN §4·6·7·9·10·12·17 전체, AGENTS.md, 각 패키지의 현재 `_test.go` 이름. 부족한 것: 1-1. 완료 조건: `docs/core/TESTS.md`에 `core/engine`·`cmd/theora`·`core/store`·`core/agent`·`core/codex`·`core/claude`·`core/gitops`·`core/gate`·`core/config`·`core/graph`·`core/policy`·`core/briefer`·나머지 cmd 패키지의 계약이 `계약 이름 — 한 문장 — DESIGN §n` 형식으로 적히고, 각 줄의 §n이 실제 절이며, 지금 테스트 이름 접두어 중 목록에 안 들어간 것은 끝의 "계약이 아닌 것" 절에 접두어 단위로 이유와 함께 적힌다. 독립 리뷰는 목록이 §2 계약 정의에 맞는지(분기가 섞이지 않았는지, AGENTS.md와 DESIGN의 약속이 빠지지 않았는지)를 본다. 변경 허용 경로: `docs/core/TESTS.md`. touches: `docs/core/TESTS.md`. deps: `test-rules`.

   brief — 왜: 무엇을 남길지 정하지 않고 지우면 회귀를 잡던 테스트가 섞여 사라진다. 무엇을: 보호 대상 계약의 전체 목록. 어떻게: 설계 절을 따라 약속을 적고 현재 테스트 접두어를 대조한다. 리뷰 전 필수 검사는 §n 참조의 존재 확인이다.

3. **`git-path` — gitops가 git.exe를 직접 실행한다** (production 약 20~30줄). 읽기: 이 설계 §2 git 경로, DESIGN §17.41. 부족한 것: 1-6. 완료 조건 테스트: `TestGitPathSkipsWrapper`(`core/gitops`: 프로세스 없이 `gitExecutable`의 선택만 검사 — 임시 디렉터리의 `cmd\git.exe`·`mingw64\bin\git.exe` 자리와 PATH 조작으로 래퍼면 후자, 후자가 없으면 전자, 래퍼 형태가 아니면 LookPath 결과). `Open`·`InspectProject`·`WithBranch`가 같은 경로를 드는 것은 기존 gitops 실제 git 테스트가 통과함으로 확인한다. TESTS.md gitops 절에 이 계약을 적고 `core/policy/tests_test.go`의 gitops 상한을 새 테스트의 줄만큼 올린다 (§2의 계약 추가 조건). §17.41에 측정 전후(호출당 프로세스 2.46 → 약 1.2)를 적는다. 변경 허용 경로: `core/gitops/`, `core/policy/tests_test.go`, `docs/core/design/17-41-git-processes.md`, `docs/core/TESTS.md`. touches: 같다. deps: `test-rules`.

   brief — 왜: PATH의 git이 cmd 래퍼라 호출당 프로세스가 둘이다. 무엇을: 실제 git.exe 경로를 한 번 정해 두 생성 경로가 쓴다. 어떻게: 순수 함수 `gitExecutable`과 `Repo` 필드. 리뷰 전 필수 검사는 `go test ./core/gitops -count=1`이다.

4. **`engine-tests` — core/engine 테스트를 계약으로 다시 쓴다** (테스트 약 44k → 약 8k줄, production 0줄). 읽기: 이 설계 §2, TESTS.md engine 절, DESIGN §3.3·4·17. 부족한 것: 1-1·1-2·1-3. 완료 조건: TESTS.md engine 절의 계약마다 같은 이름의 테스트가 있고, `core/engine/*_test.go`에 `os/exec`는 `fake_git_contract_test.go`에만 있으며, `fixture_test.go`에 실제 git 분기와 `newGitFixture`가 없고(실제 저장소 초기화 `fixture_test.go:651`과 `fixtureTemplate`·`fixtureGitArgs` 중 계약 테스트가 쓰는 부분은 `fake_git_contract_test.go`로 옮기고, 가짜 fixture의 파일 준비는 프로세스 없이 한다), `race_test.go`의 직접 git이 없고, `time.Sleep`·폴링 대기가 없고, 옛 테스트 파일은 삭제되어 있다. `core/policy/tests_test.go`의 engine 상한과 목록 항목을 삭제 뒤 값으로 내린다. 변경 허용 경로: `core/engine/`(테스트 파일만), `core/policy/tests_test.go`, `docs/core/TESTS.md`(engine 절의 이름 정정만). touches: 같다. deps: `contract-list`.

   brief — 왜: engine 테스트가 분기 721개를 e2e 비용으로 돈다. 무엇을: 계약 하나에 테스트 하나, 가짜 Git만, Sleep·폴링 없음. 어떻게: 계약 파일을 새로 쓰고 옛 파일을 지우며 fixture의 실제 git 경로를 삭제한다. 리뷰 전 필수 검사는 `go test ./core/engine ./core/policy -count=1`이다. 삭제 전후 줄 수·Test 수를 `submit.summary`에 적는다.

5. **`cmd-tests` — cmd/theora 테스트를 계약으로 다시 쓴다** (테스트 약 40k → 약 8k줄, production: cmd 소유 Git 인터페이스 선언과 `gitops.Open`을 안에서 부르는 소비자의 생성·주입 변경만). 읽기: 이 설계 §2, TESTS.md cmd/theora 절, DESIGN §10·11·17.11. 부족한 것: 1-1·1-3. 완료 조건: TESTS.md cmd/theora 절의 계약마다 같은 이름의 테스트, `gitProject`·`readyRunProject`·`gitTest`·직접 `exec.Command("git"` 없음, `os/exec`는 `console_browser_test.go`에만, 브라우저 검사는 동작 검사 `.mjs`만 남기고 화면·스타일 sweep `.mjs`(`console_visual_test.mjs` 등)는 삭제. `core/policy/tests_test.go`의 cmd/theora 상한과 목록 항목을 내린다. 변경 허용 경로: `cmd/theora/`, `core/policy/tests_test.go`, `docs/core/TESTS.md`(cmd 절 이름 정정만). touches: 같다. deps: `engine-tests`.

   brief — 왜: 명령 테스트가 실제 git과 node runner를 파일마다 띄운다. 무엇을: cmd 소유 Git 인터페이스의 가짜, runner 한 파일, 계약 하나에 하나. 어떻게: 소비자 주입을 바꾸고 옛 파일을 지운다. 리뷰 전 필수 검사는 `go test ./cmd/theora ./core/policy -count=1`이다.

6. **`core-tests` — store·agent·codex·claude 테스트를 계약으로 다시 쓴다** (테스트 약 33k → 약 10k줄, production: agent 소유 실행기 인터페이스 선언과 `search.go:182`·`tools.go:391`의 주입만). 읽기: 이 설계 §2, TESTS.md 해당 절, DESIGN §5·7·8. 부족한 것: 1-1·1-3. 완료 조건: 네 패키지의 계약마다 테스트, `os/exec`는 `core/agent/boundary_test.go`에만(junction fixture), `core/store/execution_test.go`의 `git init` 없음, `httptest`·`testdata/*.sse`는 유지. 상한·목록 항목을 내린다. 변경 허용 경로: `core/store/`(테스트만), `core/agent/`, `core/codex/`(테스트만), `core/claude/`(테스트만), `core/policy/tests_test.go`, `docs/core/TESTS.md`(해당 절 이름 정정만). touches: 같다. deps: `cmd-tests`.

   brief — 왜: 네 패키지가 제품의 1.6~1.8배 테스트를 들고 agent 테스트는 프로세스를 띄운다. 무엇을: 표 테스트와 가짜 실행기, 경계 fixture 한 파일. 어떻게: 계약 파일 새로 쓰고 옛 파일 삭제. 리뷰 전 필수 검사는 네 패키지와 policy의 `go test -count=1`이다.

7. **`edge-tests` — gitops·gate·나머지 패키지 테스트를 계약으로 다시 쓴다** (테스트 약 12k → 약 5k줄, production 0줄). 읽기: 이 설계 §2, TESTS.md 해당 절, DESIGN §6·9·2.2·3.4. 부족한 것: 1-1·1-3. 완료 조건: `core/gitops/smoke_test.go`(실제 git, 10개 이하, `git-path`가 넣은 실제 동작 확인 포함)와 그 밖의 gitops 계약 테스트, `core/gate/process_test.go` 하나만 프로세스, `core/config`·`core/graph`·`core/policy`·`core/briefer`·`cmd/structurecheck`(`run` 직접 호출)·`cmd/affected`·`cmd/gatetest`(실행 함수 주입)의 계약 테스트, 옛 파일 삭제. 상한·목록을 내려 목록이 §2의 다섯 파일이 되고 합계 테스트 줄이 같은 범위의 제품 줄 이하가 된다 (이 Task가 Goal의 마지막 정리라 여기서 전체 수치를 검증한다). 변경 허용 경로: `core/gitops/`(테스트만), `core/gate/`(테스트만), `core/config/`(테스트만), `core/graph/`(테스트만), `core/policy/`(테스트만), `core/briefer/`(테스트만), `cmd/structurecheck/`(테스트만), `cmd/affected/`(테스트만), `cmd/gatetest/`(테스트만), `docs/core/TESTS.md`(해당 절 이름 정정만). touches: 같다. deps: `core-tests`, `git-path`.

   brief — 왜: 실제 git 증명이 gitops 밖에 흩어져 있고 작은 패키지도 제품의 수 배 테스트를 든다. 무엇을: 실제 git 스모크 한 파일과 계약 테스트, 전체 수치 달성. 어떻게: 새로 쓰고 지운다. 리뷰 전 필수 검사는 해당 패키지 `go test -count=1`과 policy다.

Task 4~7은 직렬이다. 같은 `core/policy/tests_test.go`를 고치고, 이 PC에서 gate가 겹치면 서로 느려지기 때문이다. 등록 시 엔진이 모든 Task에 의존하는 마지막 `goal-review`를 자동으로 붙인다. Goal review는 TESTS.md와 남은 테스트의 1:1 대응, 다섯 파일 밖 프로세스 없음, 테스트 줄 ≤ 제품 줄, 규칙 문서의 정합성을 본다.
