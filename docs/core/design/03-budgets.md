## 3. 예산 (하드 상한, 초과 시 merge 금지)

### 3.1 코드 규모

상한의 정본은 `theora.budget.json`(main)이며 전역 규칙이다. Task는 이 파일을 고치지 않는다. packet의 `# Code size budget`은 이 규칙 문장만 싣고 현재 값·여유는 싣지 않는다. 엔진이 gate 전에 후보를 재서 줄 수 키(`core_lines`·`core_package_lines`·`cmd_theora_lines`) 초과는 기계적으로 승인해 `line_grant`(by `engine`)로 기록하고 gate를 계속한다 (Maestro run 없음). 표·패키지 수(`sqlite_tables`·`core_packages`) 초과는 Task를 멈추고 Maestro가 본다 (§17.5 (b)). 승인된 증가분은 Task에 기록했다가 Task가 main에 병합될 때 `Budget <goal>/<task>` commit으로 병합과 함께 상한에 더한다. candidate gate의 저장소 정책 검사는 엔진이 넘긴 상한(`THEORA_BUDGET_FILE`: main 상한 + 그 Task 증가분)으로 한다. 현재 값과 측정은 콘솔 설정의 코드 예산 카드에서 본다. 이력은 git log에 남기고 DESIGN에는 적지 않는다.

착륙한 main의 줄 수는 고정 단계(`core_lines` 5,000줄, `core_package_lines` 2,000줄, `cmd_theora_lines` 2,000줄)로 누적 성장을 본다. 단계값은 `floor(측정값 / step) * step`이며 첫 측정은 기준선만 기록한다. 새 단계로 올라갈 때 받은편지함과 브리핑 Inbox에 키별 `📐 구조 검토` 카드(`structure`)를 보이고 Telegram은 넘김마다 한 번 알린다. 같은 단계 안의 착륙은 카드를 유지하고, 이후 착륙에서 단계 아래로 내려가면 카드가 사라진다 (closed Goal의 Task여도 main 상태이므로 표시한다). 콘솔 설정의 코드 예산 카드는 다음 단계도 보인다. 엔진은 구조 개선 Goal을 자동 등록하지 않으며, 사용자가 카드를 보고 설계부터 가져간다. 카드를 누르면 그 카드로 설계 채팅이 열린다 (chat 0, 본문 `구조 검토 카드(<측정값·넘은 단계>, T-<seq> 착륙)를 상담하자`, 첨부 없음; [inbox-design-chat §2-3](../../design/inbox-design-chat.md)). 단계값은 설정이 아닌 상수다. 카드는 받은편지함의 ×로 감출 수 있고 감춰도 구조 단계 기록과 Telegram 알림은 그대로다 ([inbox-dismiss](../../design/inbox-dismiss.md)).

| 대상 | 상한 |
| --- | ---: |
| 파일 logical lines | 400 권장 / 600 하드 |
| 함수 logical lines | 60 권장 / 100 하드 |
| 함수 cyclomatic complexity | 15 |
| 함수 nesting depth | 4 |
| Go 직접 서드파티 모듈 | 3 (`modernc.org/sqlite`, `golang.org/x/sys`, `github.com/modelcontextprotocol/go-sdk`) |

Go AST·줄 수 예산은 그대로다. 별도의 정적 JS 자산 예외 하나는 §2.2의 고정 elkjs 0.12.0 원본 번들이며 npm/Go 의존 상한을 늘리지 않는다.

logical line의 정의와 파일·함수 상한은 기존 `cmd/structurecheck`의 것을 그대로 쓴다.

### 3.2 코드 규칙

- **오류는 원인별로 구분한다.** 한 sentinel error를 서로 다른 원인 3곳 이상에서 반환하는 것은 금지다. 호출자가 분기해야 하는 원인은 각각 sentinel 또는 타입을 가지며, 그 밖의 오류는 `fmt.Errorf("<무엇을 하다가>: %w", err)`로 맥락을 붙인다. `ErrConflict`, `ErrUnavailable`, `ErrInternal` 같은 범용 이름은 금지다.
- **상태 전이는 한 곳에서.** Task 상태를 바꾸는 코드는 `core/graph`의 순수 전이 함수와 그것을 적용하는 `core/store`의 한 메서드뿐이다. engine은 전이 함수를 호출할 뿐 상태 문자열을 직접 쓰지 않는다.
- **Nouls 배치 예외.** `core/codex`의 `Judge.Nouls`는 40문항 배치를 goroutine·세마포어 채널·`sync.WaitGroup`으로 최대 4요청까지 병렬 전송한다. goroutine은 호출 안에서 취소·join하고 끝난다.
- **동시성 원시는 셋뿐.** `sync.Mutex`, `context`, 채널. 전역 변수 상태 금지. goroutine은 engine과 process 출력 drain에서만 만든다. 예외: `theora ui`(§17.11)의 HTTP 서버·SSE·wake 접속 유지·Telegram polling·Telegram 알림 판정·로그인·시작한 엔진의 `Wait`, `theora run` 자식의 한도 새로고침 조회 하나(§17.11-3), `theora run` 부모가 띄운 UI의 `Wait` 하나(§17.11-1).
- **커밋 알림 예외 (screen-push).** 프로세스 시작 때 한 번 설정하는 `store.SetCommitNotifier`의 알림 함수는 전역 상태 예외다. 알림이 설정된 `store.Open`은 Store별 알림 goroutine 하나를 만들며, `Store.Close`가 남은 알림을 보내고 join하여 끝낸다. 읽기 전용 Store와 알림이 없는 Store에는 훅·goroutine이 없다.
- **시간은 주입한다.** `time.Now`·`time.Sleep` 직접 호출은 `core/engine`·`core/agent`·`core/briefer`·`core/release`에서 금지이며 `Clock` 인터페이스를 받는다. 테스트는 가짜 시계를 쓴다.
- **플랫폼 분기는 process 종료에만.** `//go:build` 또는 `runtime.GOOS` 분기는 `core/gate/process_*.go`에서 자식 프로세스 그룹 시작·종료에만 허용한다. agent의 `run` tool도 이 코드를 쓴다. 유일한 추가 예외는 `cmd/theora/lock_unix.go`·`lock_windows.go`의 pid 생존 검사(`run.lock`, §17.11의 `parent.pid`·`ui.pid`)와 `execution-control.lock`의 OS 파일 잠금(Windows `LockFileEx`, 그 밖 `flock`, 표준 `syscall`만)이다(§10; 표준 라이브러리에 플랫폼 중립 생존 검사·파일 잠금이 없다). 그 밖의 production·test 파일에서 금지다. **`_windows_test.go`·`_linux_test.go`는 금지**다. 모든 테스트는 Linux와 Windows 양쪽에서 통과해야 한다.
- **금지 어휘.** 식별자·파일명에 `recover`, `recovery`, `resume`, `settle`, `settlement`, `receipt`, `fence`, `proof`, `replay`, `quarantine`, `preserved`, `legacy`, `compat`, `v1`, `v2`, `manager`, `helper`, `util`, `common`을 쓰지 않는다. 재기동 초기화는 `reset`이라고 부른다.
- **interface는 소비자가 정의한다.** engine이 필요로 하는 `Provider`, `Git`, `Gate`는 engine이 정의하고 각 패키지가 구조체로 만족시킨다. 패키지 간 interface 수출 금지. 예외: `core/codex`의 `Provider`는 agent가 정의한다 (agent→codex 방향 유지). 분할한 흐름 패키지(`core/release`, 뒤의 maestro)가 engine에서 필요로 하는 `Host`는 그 패키지가 정의하고 engine이 어댑터로 만족한다. import는 `engine → <패키지>` 한 방향이다.
- **설정은 한 파일.** `.theora/config/theora.json` 하나. 비밀은 설정이 아니라 자격 파일이다: `<provider>-auth.json`(§17.14의 `<provider>-auth-<n>.json` 포함)과 §17.11의 `telegram.json`·§17.35-3의 `typesafe-auth.json`·`mcp.json`(MCP 서버와 토큰). 예외로 §17.14의 계정 우선순위 `accounts.json`은 실행 중 바로 적용되는 계정 목록이라 따로 둔다. 같은 이유로 §17.39-2의 구독 계정별 크레딧 사용 설정 `credits.json`과 §17.44의 Jev 켜기·끄기 `judge.json`도 따로 둔다. 환경변수는 `THEORA_LIVE`(라이브 테스트 활성) 하나만 읽는다.
- **로그는 `log/slog` JSON** stderr 하나. 모든 로그 레코드에 `task`(있으면)·`run`(있으면, `runs.id` 정수)·`stage`(있으면) 속성을 붙인다.

### 3.3 테스트 규칙

- 패키지마다 테스트가 있다. `core/codex`·`core/gitops`·`core/gate`·`core/agent`·`core/engine`은 **network 없이** 돈다. 네트워크는 `THEORA_LIVE=1`일 때만, `core/codex`의 live smoke 테스트 하나에서만 쓴다.
- **계약 하나에 top-level 테스트 하나.** 계약은 한 문장으로 적을 수 있고 DESIGN 절 번호가 있는 외부 관찰 약속이다. 거부·충돌·사이클 같은 실패 입력의 약속도 계약이다. 오류 문구·필드 유무·내부 상태 전이 순서·같은 경로의 다른 입력 같은 구현 분기는 계약이 아니다. 입력 변형은 한 테스트 안의 표 한 줄로 둔다. 테스트 이름은 `Test<계약 이름>`이고 [`TESTS.md`](../TESTS.md)에 패키지별 `계약 이름 — 한 문장 — DESIGN §n`을 적는다. 목록에 없는 테스트는 보호 대상이 아니며 삭제는 범위 위반이 아니다.
- **세 층.** (1) 순수 로직(`core/policy`·`core/config`·`core/graph`·store 질의·line budget 산술)은 fixture·저장소 없이 표 테스트한다. (2) 엔진·명령 계약(`core/engine`·`cmd/theora`·`core/agent`)은 소비자 정의 인터페이스의 가짜 Git·실행기와 scripted fake provider를 쓰고 fixture가 tick을 직접 부른다. 동기화는 시작·스트림 진입/해제·취소·종료 신호의 channel 수신과 background job join만 쓴다. `time.Sleep`·주기적 폴링·벽시계의 ‘일어나면 안 됨’ 창은 두지 않는다. 신호가 오지 않는 실패는 `t.Deadline()`으로 만든 context 하나로 끊는다 (`go test` 기본 timeout 10분, `-timeout=0`은 deadline 없음). (3) 실제 실행은 아래 다섯 파일의 스모크만 허용한다. mock 프레임워크·codegen은 쓰지 않는다.
- **프로세스 예외.** `core/**`·`cmd/**`의 `_test.go` 중 `os/exec` import는 다음 다섯 파일만 허용한다.
  - `core/gitops/smoke_test.go`: 병합 commit·충돌 표식·worktree·ref CAS·push 거절·crash 뒤 디스크 상태와 `WithBranch`·`InspectProject`의 실제 동작. 실제 git 스모크는 테스트 10개 이하.
  - `core/engine/fake_git_contract_test.go`: 가짜가 돌려주는 결과 종류(commit·parent·ff/no-ff/충돌·CAS 실패·push 거절·파일 없음·빈 후보·dirty)마다 같은 시나리오를 가짜와 실제 `gitops.Repo`에 돌려 같은 결과임을 확인한다. 일반 engine fixture는 `Deps.Git`에 `core/engine/fake_git_test.go`의 기록형 가짜만 넣는다.
  - `core/gate/process_test.go`: 실행기의 deadline·process tree 종료.
  - `core/agent/boundary_test.go`: §7.3의 실제 디렉터리 링크 경계. 다른 agent 도구 실행은 가짜 실행기다.
  - `cmd/theora/console_browser_test.go`: node 브라우저 runner를 띄우는 유일한 함수. 동작 검사 `.mjs`는 이 함수를 거친다 (파일당 runner 하나). 화면·스타일·뷰포트 sweep `.mjs`는 두지 않으며 UI 기준은 리뷰가 본다.
- Codex 테스트는 `httptest.Server`와 `core/codex/testdata/*.sse` 고정 fixture를 쓴다.
- **Ratchet.** `core/policy/tests_test.go`가 패키지 디렉터리별 테스트 토큰 줄 상한과 `os/exec` 허용 파일 목록을 고정 표로 든다. `MeasureTests(root)`는 `core/**`·`cmd/**`의 테스트 줄과 같은 범위 제품 줄을 §3.4-2의 셈법으로 따로 돌려주며, 기존 `MeasureBudget` 범위·집계는 바꾸지 않는다. `TestTestLineCeiling`은 실제 저장소의 패키지별·합계 상한을, `TestExecAllowedFiles`는 목록 밖 import 부재를 검사한다. test-contract의 첫 Task는 현재 측정값·52개 import 파일로 시작하고 정리 Task들은 자기 패키지 상한과 목록을 삭제 뒤 측정값으로 내린다. 목록은 삭제하거나 같은 패키지 기존 항목을 위 최종 파일로 교체만 한다 (`core/gitops/*` → `smoke_test.go`, `core/agent/*` → `boundary_test.go`, `cmd/theora/console_*` → `console_browser_test.go`). 다섯 파일 밖으로 늘리는 diff는 blocking이다. 상한 증가는 같은 diff에 TESTS.md 계약 추가와 그 이름의 테스트가 있고 리뷰가 확인할 때만 허용한다. `theora.budget.json`·`engine.LineBudget`·§3.1은 이 상한에 쓰지 않는다.

test-rules 초기 기준선 (2026-10-18, base `6b91b11c4a395160878609af8295ac995cc4d819` + 이 Task 변경, `MeasureTests`, 토큰 줄): 테스트 합계 **121,994**, 같은 `core/**`·`cmd/**` 범위 제품 합계 **52,780**. 정리 완료 목표는 테스트 합계 ≤ 제품 합계다. 초기 `os/exec` 목록은 실제 import 파일 **52개**이며 정본은 `core/policy/tests_test.go`다. 다음 표는 이 Task 종료 시 측정값으로 시작하는 상한이고 이후 ratchet 정본은 코드 표다.

| 패키지 디렉터리 | 초기 테스트 토큰 줄 상한 |
| --- | ---: |
| `cmd/affected` | 242 |
| `cmd/gatetest` | 294 |
| `cmd/structurecheck` | 641 |
| `cmd/theora` | 38,162 |
| `core/agent` | 10,389 |
| `core/briefer` | 461 |
| `core/claude` | 1,448 |
| `core/codex` | 4,283 |
| `core/config` | 2,348 |
| `core/engine` | 41,703 |
| `core/gate` | 1,165 |
| `core/gitops` | 3,384 |
| `core/graph` | 1,472 |
| `core/policy` | 1,231 |
| `core/store` | 14,771 |
| **합계** | **121,994** |

- 이 저장소의 전체 Go 테스트는 `-count=1`(캐시 없이)로 패키지마다 **45분** 안에 끝나야 한다 (`theora.gate.json`의 `go run ./cmd/gatetest -timeout=45m {affected}`, §16.6). 선택된 나머지 패키지 묶음 뒤 cmd/theora 묶음을 순차 검사하며, build·vet·두 테스트 묶음·structurecheck가 총 60분을 공유한다 (묶음마다 45분을 보장하지 않는다). 이전 목표(Linux 3분, Windows 5분)는 Windows에서 `core/engine` 하나가 단독 641초(2026-10-10, 병렬 테스트 320개, 테스트 합 2,531초)로 넘었고, 상한에 막히면 상한을 올린다는 사용자 규칙에 따라 측정값으로 올린다. 테스트를 빠르게 하는 일은 별도 주제다.
- `t.Skip`은 `THEORA_LIVE` 미설정 때의 live 테스트에서만 허용한다.

### 3.4 `core/policy` 가 기계적으로 검사하는 것

1. §2.2 import 허용 목록과 방향.
2. `theora.budget.json`의 합계·패키지·`cmd/theora` 줄 수 상한 (go/scanner로 주석·공백 제외 토큰이 있는 줄을 센다).
3. `core/store/schema.sql`의 `CREATE TABLE` 수 ≤ `theora.budget.json`의 `sqlite_tables`.
4. `core/**`에 `_windows_test.go`, `_linux_test.go`, `_darwin_test.go`가 없고, 테스트 파일에 `//go:build`가 없다.
5. §3.2 금지 어휘가 `core/**`·`cmd/theora/**`의 식별자·파일명에 없다 (go/ast 식별자 순회, 문자열 리터럴·주석은 제외, 부분 문자열 일치, 대소문자 무시; universe scope의 builtin `recover`는 제외).
6. `core/engine`·`core/agent`·`core/briefer`·`core/release`에 `time.Now(`·`time.Sleep(` 호출이 없다.
7. `go.mod`의 직접 의존이 `modernc.org/sqlite`, `golang.org/x/sys`, `github.com/modelcontextprotocol/go-sdk`의 부분집합이다.
8. `core/**`·`cmd/**`의 `_test.go` 테스트 토큰 줄이 `core/policy/tests_test.go`의 패키지별·합계 상한 이하이다 (§3.3 ratchet, 셈법은 2번과 같다).
9. 같은 범위의 `_test.go`에서 `os/exec` import는 `core/policy/tests_test.go`의 허용 파일 목록에만 있다 (§3.3의 다섯 최종 파일로 축소).

### 3.5 딸린 변경 (사용자 결정 2026-10-11)

Task spec의 변경 허용 경로는 계획한 변경의 목록이다. 구현 중에 드러나는 다음 두 종류는 묻지 않고 고친다. 이전에는 매번 needs_input → Maestro escalate → 운영자 승인을 거쳤다 (2026-10-11까지 implement run의 needs_input 35건 중 약 16건이 이 두 종류였다. G-82 `goal-branch` 한 Task에서만 네 번).

1. **테스트 준비.** 이 Task의 의도된 계약 변경 때문에 실패하는 기존 `_test.go`는 패키지와 관계없이 준비 부분(fixture·setup·테스트 입력·fake 응답)만 고친다. 단언·기대값·timeout은 spec이 그 동작을 바꾸는 경우가 아니면 바꾸지 않고, TESTS.md의 계약을 검사하는 테스트는 지우거나 건너뛰지 않는다.
2. **같은 패키지의 production.** 변경 허용 경로에 있는 production 파일과 같은 디렉터리의 production 파일은 다음 때만 고친다. (a) 이 Task의 gate 실패나 review finding의 원인이 그 파일에 있다고 확인했고, 수정이 없으면 실패하는 회귀 테스트를 함께 넣는다. (b) 허용된 변경에 기계적으로 딸린 선언이다 (타입 필드, enum·검증 값, schema 설명 문자열).
3. **제한.** 이 규칙으로 새 공개 API·전역 상태·goroutine·플랫폼 분기·의존성·재시도·오류 무시·fallback을 넣지 않는다 (§3.2는 그대로다). 다른 패키지의 production, 설계 계약을 바꾸는 변경, 운영 데이터는 지금처럼 묻는다.
4. **기록과 판정.** implementer는 submit `adjacent` 배열에 파일마다 `{"file": "<경로>", "rule": "1"|"2a"|"2b", "reason": "<근거>"}`를 적는다 (최대 50개, file 중복 금지). reviewer packet은 allowed가 있으면 허용 경로 밖 파일과 근거를 대조하고, 없으면 `# Adjacent changes`에 항목을 그대로 싣는다. `notes`는 reviewer에게 가지 않는다. reviewer는 허용 경로 밖 파일이 이 근거와 1~3에 맞으면 범위 위반으로 보지 않고, 근거가 없거나 규칙 밖이면 blocking으로 올린다. Maestro는 이 두 종류의 needs_input을 escalate하지 않고 규칙대로 진행하라고 answer한다.

   제출 전에는 allowed가 있는 implementer의 실제 제출 tree를 대조하여 정확히 대응한 adjacent가 없는 범위 밖 파일을 한 번 안내한다. 첫 안내는 미제출 비종료 결과이며 같은 응답의 남은 호출을 버리고 다음 응답을 받는다. 같은 Task·attempt의 같은 base·tree·정렬한 allowed·누락 집합은 저장된 submit tool_result로만 반복 안내를 억제한다. allowed 없음·누락 없음은 막지 않으며 Git·저장 조회/해석 오류는 제출을 거부한다. 안내 뒤 adjacent 보완·자신의 불필요한 변경 되돌림 또는 명시적 spec 예외의 summary 근거로 재제출할 수 있으나, 설명이 있거나 이미 안내했다는 사실은 승인이나 근거 의무 면제가 아니다. 최종 판단은 위 reviewer 규칙을 유지한다 ([submit-scope §§3–4](../../design/submit-scope.md#3-누락-대조와-한-번의-보완-기회)).

5. **정본.** 규칙 안의 사례는 설계 파일에 따로 적지 않는다. 규칙 밖의 승인만 그 Goal의 설계 파일에 적고 등록본에도 `goal update`의 `design`으로 반영한다. 엔진은 바뀐 design을 main에 발행한다 (task-to-main §3). Goal review run 시작 뒤에는 design 변경이 금지된다 (task-to-main §4-2).

### 3.6 implement 토큰·시간 한도 승인 (사용자 결정 2026-10-13)

implement의 토큰·시간 한도(`Budget: "limit"`)에 닿은 `budget_exhausted: ` blocked는 Maestro가 진척을 판단한다 (§7.6·§17.5). 전역 `limits`는 바꾸지 않고, `grant_budget`은 그 attempt에 기본 한도만큼 한 번 더 주어 같은 attempt·round의 worktree·대화를 잇는다.

- **승인 (`grant_budget`).** run마다 멈춘 지점이 다르고, salvage가 자라고, gate·리뷰 단계가 앞으로 갔으며, 남은 일이 구체적이면 승인한다. 필수 인자 `reason`에는 관측 근거와 다음 run이 집중할 곳을 쓴다.
- **거부.** 같은 파일을 고쳤다 되돌리기를 반복하거나, 같은 실패·같은 tool 호출이 되풀이되거나, salvage가 자라지 않으면 승인하지 않는다. 다른 접근이 있으면 `retry`하고 인자 `reason`에 다음 attempt가 바꿀 접근을 쓴다. Task가 너무 크면 남은 요구·테스트·실제 deps를 담아 분할(`add_goal` 뒤 원래 Goal을 `close_goal`)하고, 설계 문제면 구체적 선택과 근거를 적어 `escalate`한다.
- **판단 구간.** 승인 횟수 제한은 없다. 매번 앞선 grant 이후의 진척만 보며, 첫 승인에는 현재 attempt 시작 이후를 본다. 앞선 승인 근거를 다시 써서 정체를 가리지 않는다. 이는 승인 판단 기준이며 엔진의 별도 자동 Maestro run 상한을 바꾸지 않는다.
- **범위.** 다른 역할의 예산과 context 예산(`Budget: "context"`)은 기존 규칙 그대로다. 코드 규모 기준(§3.1·§17.5 (b))은 이 토큰·시간 승인 기준의 대상이 아니다.

