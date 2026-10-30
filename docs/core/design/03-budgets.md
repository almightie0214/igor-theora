## 3. 예산과 코드 구조

### 3.1 코드 규모

전역 상한의 정본은 통합 브랜치의 `theora.budget.json`이다. 일반 Task는 이 파일을 고치거나 상한 증액을 allowed·touches에 넣지 않는다. 사용자가 예산 체계 자체의 폐지를 명시적으로 요청한 Goal에 한해 설계자는 이 파일의 삭제와 소비·강제 경로 제거를 함께 설계할 수 있다. 예산 초과, 상한 증액, 대체 예산 파일이나 경로 승인만으로는 예외가 되지 않는다. 삭제 순서는 Task마다 엔진이 가동되고 기존 base 기준 gate 규칙을 지키도록 계획한다. 이 설계 예외는 현재 제출 불변 점검·gate·독립 검토를 우회하거나 삭제 실행을 허용하지 않는다. 형식은 `core_lines`·`core_package_lines`·`cmd_theora_lines`·`core_packages`·`sqlite_tables` 다섯 키의 객체이며 모르는 키·중복 키·빠진 키·양의 정수가 아닌 값은 오류다. gate 검사는 `core/policy.ReadBudget`·`MeasureBudget`으로 상한을 읽고 후보를 측정한다.

줄 수는 `core/**`·`cmd/theora/**`의 production `.go`만 센다. `_test.go` 줄은 제외하지만 테스트만 있는 디렉터리도 core 패키지 수에 든다. `core_package_lines`는 가장 큰 core 패키지의 줄 수다. 콘솔 HTML·JS·CSS는 이 예산에 세지 않는다. 토큰 줄 셈법은 §3.4-2, 구조 측정·판정·예외는 [코드 구조 정책](../../code-structure-policy.md)을 따른다.

엔진은 gate 전에 후보를 측정하고 줄 수 키 세 개의 초과분을 기계적으로 승인해 `line_grant`(`by: engine`)로 기록한다. packet의 `# Code size budget`에는 규칙만 싣고 현재 값·여유는 싣지 않는다. 줄 수 승인은 코드 품질 승인이 아니며 §0·§3.2의 최소 구현·소유권 규칙을 그대로 적용한다. 표·패키지 수 초과는 Task를 멈추고 Maestro가 판단한다: 새 표·패키지가 Goal 설계에 있고 기존 것으로 대신할 수 없으면 `grant_budget`, 대신할 수 있으면 대상을 짚어 `retry`, 설계 방향과 다르면 `escalate`한다. 이 판단에 별도의 숫자 기준은 없다 (§12).

승인된 증가분은 Task에 기록하고 통합할 때 `Budget <goal>/<task>` commit으로 상한에 더한다. 병합 tree도 다시 측정한다. candidate gate의 저장소 정책 검사는 엔진이 넘긴 `THEORA_BUDGET_FILE`(통합 브랜치 상한 + 그 Task 승인분)을 읽는다. 후보가 전역 파일을 직접 고쳐 검사를 통과시키지 못하게 제출 시에도 파일 불변을 검사한다.

단계 계산과 단계 카드는 없다. 구조 검토는 retro가 packet의 현재 tree 줄 수·중복·리뷰로 판단한다(§12). 엔진은 구조 개선 Goal을 자동 등록하지 않는다.

파일·함수의 구조 상한은 다음과 같다. 권장 상한 초과는 책임을 리뷰할 신호이고, 예외 아닌 하드 상한 초과는 merge를 막는다. Go 테스트에도 함수 상한은 같다.

| 대상 | 권장 상한 | 하드 상한 |
| --- | ---: | ---: |
| production Go 파일 logical lines | 400 | 600 |
| Go 테스트 파일 logical lines | 600 | 900 |
| 함수·메서드·함수 리터럴 logical lines | 60 | 100 |
| 함수 cyclomatic complexity | — | 15 |
| 함수 nesting depth | — | 4 |

Go 직접 의존은 §2.2의 허용 목록(네 모듈)의 부분집합이다. 고정 elkjs 정적 자산 예외도 §2.2를 따르며 Go 모듈·AST 예산을 바꾸지 않는다.

### 3.2 코드 규칙

- **오류는 원인별로 구분한다.** 한 sentinel error를 서로 다른 원인 세 곳 이상에서 반환하지 않는다. 호출자가 분기할 원인은 각각 sentinel 또는 타입으로 구분하고, 나머지는 `fmt.Errorf("<무엇을 하다가>: %w", err)`로 맥락을 붙인다. `ErrConflict`·`ErrUnavailable`·`ErrInternal` 같은 범용 이름은 금지다. 원인을 잃으면 호출자가 적절한 실패 정책을 고를 수 없다.
- **상태 전이는 한 곳에서 한다.** Task 상태 변경은 `core/graph`의 순수 전이 함수와 이를 적용하는 `core/store` 한 메서드가 소유한다. engine은 상태 문자열을 직접 쓰지 않는다. 결정·저장·외부 effect·표시를 구분하여 중복 writer를 막는다.
- **동시성 원시는 `sync.Mutex`·`context`·채널이다.** 전역 가변 상태는 금지하고 goroutine 생성은 engine과 process 출력 drain에 둔다. 실행을 취소하고 끝까지 기다릴 주체를 분명히 하기 위해서다. UI 예외는 HTTP 서버·SSE·wake 접속 유지·변경 허브 수신 하나·단일 알림 감시와 기기별 push 발신·비동기 로그인(OAuth와 포털 로그인)·Windows 트레이 메시지 루프 하나·앱 시작 Git 대기 창 하나(소유자 `runAppLaunch`, 창 함수의 반환을 기다린 뒤 진행)·시작한 엔진의 `Wait`이며, 출처별 push 읽기는 같은 출처 안에서 직렬화한다 (§18). HTTP 핸들러와 응답 뒤에도 도는 OAuth·포털 로그인, 트레이 메뉴 동작은 `consoleControl`의 UI 작업 경계 하나가 소유한다. 접수는 `mu` 아래 `closing`과 UI ctx 취소를 확인한 뒤 `workWG.Add`하며, 종료 중에는 시작 전에 HTTP 요청은 503, 로그인 요청은 409 `UI가 종료 중입니다`로 거부하고 트레이 선택은 무시한다. UI 종료는 요청·감시 취소 → 같은 잠금 아래 경계 닫기(`closing`) → 트레이 종료 통지 → HTTP Shutdown(5초, 실패하면 WARN `ui shutdown forced` 뒤 Close) → 트레이 goroutine 합류 → `joinWork`로 모든 핸들러·로그인·트레이 동작 반환 대기 → 알림·감시·변경 허브 정리와 ui.pid 삭제 순서다. 작업 대기는 제한 시간을 두지 않아 쓰기·브라우저·포털 잠금을 새 UI와 겹치지 않게 하며, 서빙 함수가 정리 후 반환한 뒤 바깥에서 새 UI를 띄운다. 화면 읽기는 `/events` 핸들러 안에서 UI 작업 경계에 들며, UI ctx 취소가 그 ctx에서 파생한 출처 읽기 ctx로 전해져 다음 SQLite step 경계에서 데이터 조회가 끝나고 핸들러가 반환한 뒤 `joinWork`가 끝난다. 다른 접수 작업과 정리도 기다리므로 전체 UI 종료 시간의 상한을 보장하지 않는다. 시작한 엔진의 Wait는 엔진이 UI보다 오래 살 수 있어 이 경계 밖이다. 자식에는 wake port 수신 하나와 조회 작업자 하나(30초 포털 타이머 포함), 부모에는 자신이 띄운 UI의 `Wait` 하나를 허용한다 (§15). `core/agent/cache_refresh.go`의 implementer tool 처리 중 캐시 유지 worker는 호출이 끝나기 전에 취소·join하는 예외다 (§7.2).
- **채팅 처리 루프.** `Engine.Run`은 reset을 마친 뒤 채팅 입력·정지·완료 수거를 맡는 루프 하나를 소유한다. 관리 Tick과 다른 버퍼 1 wake를 소비하고 `chatMu` 아래 대화별 job을 생성·중지·수거한다. 관리 작업이 `e.mu`를 점유해도 실제 채팅 요청을 시작할 수 있게 하기 위한 경계다. Run 종료는 이 루프를 취소·합류한 뒤 채팅 job·캐시 worker를 포함한 작업을 정리하고 Store를 반환한다 (§15·§20.3).
- **Store 커밋 알림 예외.** 프로세스 시작 때 한 번 설정하는 `store.SetCommitNotifier`의 callback은 전역 상태 예외다. 알림이 설정된 쓰기 Store는 알림 goroutine 하나를 만들고 `Store.Close`가 남은 알림을 보내고 join한다. 읽기 전용 Store와 알림 없는 Store에는 훅·goroutine이 없다. SQLite 안에서 외부 알림을 보내지 않고 커밋 뒤에 전달하기 위한 경계다 (§5·§18).
- **Nouls 배치 예외.** `core/codex.Judge.Nouls`는 40문항 배치를 goroutine·세마포어 채널·`sync.WaitGroup`으로 최대 네 요청까지 병렬 전송하고 호출 안에서 취소·join한다. 무제한 병렬 요청을 만들지 않는다.
- **시간은 주입한다.** `core/engine`·`core/agent`는 `time.Now`·`time.Sleep`을 직접 호출하지 않는다. 실행 주체는 `Clock`을 받고 순수 packet은 시각 값만 받는다. 테스트는 가짜 시계를 써 실행 순서를 벽시계 속도에 묶지 않는다.
- **플랫폼 분기는 프로세스 실행·종료와 명시한 OS 경계에만 둔다.** `//go:build`·`runtime.GOOS` 분기는 `core/gate/process_*.go`의 자식 프로세스 그룹 시작·종료에만 허용하며 agent `run`도 이 실행기를 쓴다. 포털 로그인 브라우저도 같은 실행기(`gate.StartDesktop`)를 쓰며, Windows에서는 창을 보이고 job을 가진 프로세스가 끝나면 그룹도 끝난다. 자체 앱 창은 실행기·UI보다 오래 살아야 하므로 예외로 `exec.Command(<바이너리>, "window").Start()` 뒤 `Process.Release`를 쓴다. `core/gate/process_*.go`의 `HiddenConsole`은 인자 없는 앱 실행이 처음 UI를 띄울 때만 Windows의 `CREATE_NEW_CONSOLE`과 `HideWindow`를 설정하고 다른 OS에서는 아무것도 하지 않는다. 엔진 부모·자식과 UI 교체는 이 숨은 콘솔을 상속하므로 새 콘솔을 만들지 않는다. 추가 예외는 `core/gate/lowil_*.go`의 Windows Low 무결성 토큰·디렉터리 레이블 처리(다른 OS는 Low 실행을 거부), `cmd/theora/lock_unix.go`·`lock_windows.go`의 pid 생존 검사와 `core/codex/lockfile_unix.go`·`lockfile_windows.go`의 OS 파일 잠금(`codex.LockFile`), 포털 로그인의 기본 브라우저 찾기(`cmd/theora/browser_windows.go`·`browser_other.go`), 인자 없는 앱 실행의 자기 콘솔 숨기기·안내 대화상자와 UI 트레이(`cmd/theora/desktop_windows.go`·`desktop_other.go`), 자체 앱 창의 Win32·WebView2 호스트(`cmd/theora/app_window_windows.go`·`app_window_other.go`), 설치 뒤 바뀐 시스템·사용자 Path를 레지스트리에서 다시 읽는 실행 파일 탐색과 실행 중 설치 도구의 PATH 갱신(`core/gitops/git_path_windows.go`·`git_path_other.go`)이다. desktop 경계는 Windows에서 프로세스 시작 때 어떤 창보다 먼저 `SetProcessDpiAwarenessContext`로 모니터별 v2 배율 인식을 한 번 선언해 자체 창·트레이 메뉴·안내 대화상자가 화면 배율로 직접 그려지게 한다. 함수가 없으면 호출하지 않고, 이미 인식 수준이 정해졌거나 모니터별 v2를 지원하지 않아 선언이 실패하면 오류로 올리지 않고 기존 수준을 유지한다. 자기 프로세스만 붙은 콘솔은 숨기되 연결은 유지하고, 터미널 콘솔은 숨기지 않는다. 트레이는 잠근 OS 스레드의 숨은 창·Win32 메시지 루프와 `Shell_NotifyIconW`로 아이콘을 소유한다. 자체 앱 창은 주 스레드를 잠그고 `OleInitialize`로 STA COM·OLE를 준비한 뒤 같은 스레드에서 창 생성·WebView2 COM 호출·콜백·메시지 루프를 처리하며 goroutine을 만들지 않는다. 다른 OS는 인자 없는 실행과 `window`를 미지원 오류와 exit 2로 끝내며 UI 트레이는 아무것도 하지 않는다. 표준 라이브러리에는 플랫폼 중립 생존 검사·파일 잠금·레지스트리 읽기가 없고, Windows 외 OS에는 로그인 창을 내지 않는다(`browser_other.go`가 `Windows에서만 지원` 오류다). `execution-control.lock`과 인증 갱신 잠금이 같은 함수를 쓴다. 잠금은 Windows `LockFileEx`, 그 밖 `flock`을 표준 `syscall`로 호출한다. 나머지 production·test의 플랫폼 분기와 `_windows_test.go`·`_linux_test.go` 같은 OS 전용 테스트 파일은 금지하며 Linux·Windows 양쪽에서 통과해야 한다. 로그인 브라우저의 레지스트리 읽기와 실행은 바꿔 끼우는 함수 값이므로 그 밖의 단계는 OS와 무관하게 검사한다.
- **금지 어휘.** `core/**`·`cmd/theora/**`의 식별자·파일명에는 대소문자와 관계없이 부분 문자열 `recover`, `recovery`, `resume`, `settle`, `settlement`, `receipt`, `fence`, `proof`, `replay`, `quarantine`, `preserved`, `legacy`, `compat`, `v1`, `v2`, `manager`, `helper`, `util`, `common`을 쓰지 않는다. 재기동 초기화는 `reset`, 감독 프로세스는 parent·child·supervisor로 부른다. 이름만으로 별도 상태 체계나 잡동사니 소유자를 만들지 않게 한다.
- **interface는 소비자가 정의한다.** engine의 `Git`·`Gate`는 engine이 정의하고 공급 패키지는 구조체로 만족한다. 패키지 간 interface 수출은 금지다. 예외로 provider 모델 루프의 소비자인 agent가 `Provider`를 정의하고 engine도 `agent.Provider`를 받는다. 이 경계는 `agent → codex` 방향을 유지한다.
- **일반 운영 설정은 홈 한 파일이다.** PC의 Theora 홈은 `config.HomeDir()`가 정하는 사용자 홈 아래 `~/.theora` 하나이며 일반 설정은 `~/.theora/config/theora.json`, 프로젝트 파일 `<프로젝트>/.theora/config/theora.json`은 `project` 블록만 쓴다. 자격 파일(`<provider>-auth.json`·`<provider>-auth-<n>.json`·`telegram.json`·`typesafe-auth.json`·`mcp.json`)은 설정과 구분한다. 실행 중 바로 적용하는 계정 목록 `accounts.json`, 구독 크레딧 사용 `credits.json`, Jev 켜기·끄기 `judge.json`은 홈 `config/`에 따로 둔다 (§8·§11·§13). PC 전체에서 공유하는 언어는 프로젝트 설정과 분리한 `~/.theora/language.json` 하나에 두며 `core/lang`이 소유한다. 언어를 프로세스의 전역 가변 값으로 캐시하지 않고 `Current()`가 호출마다 읽는다 (§11.6). `~/.theora/projects.json`은 등록 프로젝트 목록, `~/.theora/ui-changes.addr`는 UI 변경 주소다. `~/.theora/data/account-profiles.json`은 계정 프로필 캐시이며 프로젝트 `.theora/data/*.json`의 execution·inbox-dismissed와 `.theora/data/assistant-avatar` 사진도 상태이지 설정이 아니다. `accounts.state`와 사용량 관측 DB는 홈 `~/.theora/data/`에 둔다. 환경변수로 동작을 바꾸지 않고 자식에게 넘길 환경만 고른다. 예외는 복귀 자식이 실패 head의 재빌드를 건너뛰게 하는 `THEORA_REBUILD_SKIP`(`core/engine/rebuild.go`의 `initRebuild`)과 candidate gate 정책 검사의 `THEORA_BUDGET_FILE`이다.
- **로그는 `log/slog` JSON stderr 하나다.** 해당 값이 있는 레코드에 `task`·`run`(`runs.id` 정수)·`stage`를 붙여 실행 기록을 연결한다.
- **주석은 코드로 알 수 없는 이유만 쓴다.** 왜 이렇게 하는지, 무엇을 일부러 하지 않는지, 바깥 제약(보안·동시성·외부 프로그램 동작)을 쓴다. 코드가 하는 일을 문장으로 다시 쓰지 않고, 테스트 주석은 테스트 이름이 말하는 것을 반복하지 않는다. 이전 동작·변경 경위·Goal·Task 이름·날짜는 git이 가지므로 쓰지 않는다. 한 줄이 기본이며 이유가 여럿일 때만 늘린다. 절 참조는 그 절이 이 이유를 실제로 적을 때만 달고, DESIGN 밖 문서는 `UI 표준 §5.10`처럼 문서 이름을 붙인다. Goal 설계 파일의 절과 번호는 인용하지 않는다(Goal이 끝나면 고치지 않는 기록이다). 코드와 맞지 않는 주석은 결함이다. 가져온 외부 코드(`elk.bundled.js`)와 도구 지시문(`//go:build`·`//go:embed` 등)은 대상이 아니다. 주석이 길어지면 이름이나 구조가 이유를 드러내지 못한다는 신호다.

### 3.3 테스트 규칙

계약 검사는 빠른 가짜 경계와 좁은 실제 실행으로 나누어 같은 동작을 여러 층에서 중복 검사하지 않는다. 검증 항목은 공개 약속·입력/상태·관찰 결과·실패 경계로 구별하며 같은 항목은 소유 테스트 한 곳에서 실행한다. CLI·HTTP의 응답, 저장·재열기·경합, DOM 입력 동작처럼 경계가 다르면 각각 유지한다. 명령과 HTTP 결과를 비교할 때는 이미 실행한 명령의 결과를 사용하고, 요청 표의 프로젝트·handler 준비는 상태 격리가 필요하지 않을 때만 공유한다. HOME을 바꾸는 사례는 직렬·격리를 유지하며 영속 상태·재열기·동시 writer를 검사하는 독립 DB는 공유하지 않는다.

엔진의 성공·충돌·거부·오류 전달과 상태 조율은 주입 Git으로만 검사하고, 실제 객체·checkout 변환·symlink·GC·프로세스 의미는 `core/gitops` 스모크 한 곳이 소유한다. 가짜와 실제 저장소에 같은 시나리오를 반복 실행하지 않는다. 콘솔 검사 방식은 §14를 따른다.

`TestRepositoryPolicy`는 현재 build 컨텍스트의 도구체인 루트를 우선 검증한다. `-trimpath`로 루트가 없으면 `go test`가 PATH 첫 항목으로 보장하는 선택 도구체인의 `GOROOT/bin`에서만 루트를 얻고, 절대 경로·Go 실행 파일·소스 디렉터리가 없으면 원인을 명시해 실패한다. PATH 나머지를 탐색하거나 프로세스를 새로 실행해 루트를 구하지 않는다. 같은 루트를 `build.Default.GOROOT`와 테스트 환경 `GOROOT`에 직렬로 적용하고 정리 시 원래 값으로 돌려 두 소비자가 같은 도구체인을 쓰게 한다.

- 패키지마다 테스트가 있고 외부 network 없이 돈다. provider 프로토콜은 `httptest.Server`와 고정 SSE fixture로 검사한다.
- **계약 하나에 top-level 테스트 하나.** 계약은 한 문장으로 적을 수 있고 DESIGN 절 번호가 있는 외부 관찰 약속이다. 거부·충돌·사이클 같은 실패 입력도 계약이다. 오류 문구·필드 유무·내부 전이 순서·같은 경로의 다른 입력은 별도 계약이 아니라 한 테스트의 표 한 줄이다. 이름은 `Test<계약 이름>`이고 [TESTS.md](../TESTS.md)에 패키지별 `계약 이름 — 한 문장 — DESIGN §n`을 적는다. 목록에 없는 테스트는 보호 대상이 아니며 삭제는 범위 위반이 아니다. 목록의 계약을 검사하는 테스트의 삭제·개명은 Task가 명시적으로 요구할 때만 허용한다.
- **세 층.** (1) 순수 로직(`core/config`·`core/graph`·line budget 산술)은 표 테스트한다. 저장소 정책(`core/policy`)은 임시 디렉터리 fixture와 저장소 읽기를, store 질의는 임시 DB를 써 실제 입력 경계를 검사한다. (2) 엔진·명령 계약(`core/engine`·`cmd/theora`·`core/agent`)은 소비자 정의 인터페이스의 가짜 Git·실행기와 scripted fake provider를 쓰고 fixture가 tick을 직접 부른다. 동기화는 시작·스트림 진입/해제·취소·종료 신호의 channel 수신과 background job join만 쓴다. `time.Sleep`·주기적 폴링·벽시계의 ‘일어나면 안 됨’ 창은 두지 않는다. 신호가 오지 않는 실패는 `t.Deadline()`으로 만든 context 하나로 끊는다 (`go test` 기본 timeout 10분, `-timeout=0`은 deadline 없음). (3) 실제 실행은 아래 네 파일의 스모크만 허용한다. mock 프레임워크·codegen은 쓰지 않는다. `FailNow` 계열(`Fatal`·`Fatalf`·`FailNow`·`Skip`·`Skipf`·`SkipNow`)은 테스트 goroutine에서만 부른다. production에 넘기는 대역(interface 구현·callback·hook·transport·provider 스크립트)은 직접이든 같은 패키지 함수 경유든 이 계열을 부르지 않는다. 확인 실패는 `t.Errorf`로 기록하고 오류(오류 반환이 없으면 그 경계의 실패 값)를 돌려주며, 테스트가 기다리는 신호는 실패에도 보낸다. 다른 goroutine의 `FailNow`는 그 goroutine만 끝내 완료·신호를 기다리는 테스트가 deadline까지 멈추고 메시지를 잃기 때문이다. 공용 진입점이 스크립트를 별도 goroutine에서 실행하고 첫머리 defer로 응답·오류를 보내며, 반환 없이 끝난 경우 고정 오류 `script ended without result`로 바꾸면 신호를 보내지 않는 스크립트에 한해 이 규칙을 대신한다. `core/engine`의 provider 스크립트는 모두 `testProvider.Complete`의 이 경계를 거친다.

`core/**`·`cmd/**`의 `_test.go`에서 `os/exec` import를 허용하는 파일과 목적은 다음뿐이다.

| 파일 | 실제 실행 경계 |
| --- | --- |
| `core/gitops/smoke_test.go` | 병합 commit·충돌 표식·worktree·ref CAS·push 거절·crash 뒤 디스크 상태, `WithBranch`·`InspectProject`·`BuildChanged`. 실제 git 스모크는 테스트 열 개 이하. |
| `core/gate/process_test.go` | 실행기의 deadline·process tree 종료. |
| `core/agent/boundary_test.go` | §7.3의 실제 디렉터리 링크와 command MCP 세션의 프로세스 수명, §11.1의 관리형 Go 빌드 준비·캐시 산출물 식별·실제 계약 출처 연결 경계. Go 빌드 연결은 `TestGoBuildPaths` 한 곳에서 임시 소스·홈으로 검사하고 시간·용량은 측정하지 않는다. 다른 agent 도구 실행은 가짜 실행기. |
| `cmd/theora/console_browser_test.go` | Node 브라우저 runner를 띄우는 유일한 함수. 동작 검사 `.mjs`는 이 함수를 거친다. 일반 시나리오는 소유 계약에서 파일당 한 번 실행하며, 서버 입력이 필요한 고유 사례는 일반 본문을 재실행하지 않는 독립 스크립트로 검사한다. 화면·스타일·뷰포트 sweep `.mjs`는 두지 않고 UI 기준은 리뷰가 확인. |

콘솔 시나리오는 준비 디렉터리의 prefix·`_test.mjs` 발견 목록과 명시한 추가 파일을 한 실행 목록으로 합치고, 경로를 정리한 같은 파일의 중복 등록은 실행 전에 거부한다. 발견·빈 목록·읽기 실패·중복 거부는 기존 탐색 시나리오 계약에서 검사한다. 불변 번들·언어 모듈·스크립트는 `TestMain`의 임시 자료 수명 안에서 한 번 펼쳐 읽기 전용으로 공유한다. 파일을 고치는 언어·worker 등 fixture는 독립 사본을 사용하고, DOM·API·localStorage·IndexedDB 상태는 시나리오별 Node 프로세스가 소유한다. 프로세스 HOME을 바꾸는 테스트의 직렬 실행과 임시 홈 격리는 유지한다. 같은 준비·같은 본문을 다른 소유 진입점에서 반복하는 것은 검증을 더하지 않으므로 두지 않는다.

**필요한 테스트.** 테스트·표 줄은 다음을 모두 만족할 때만 둔다. (1) 계약의 약속을 지킨다: DESIGN 절 번호가 있는 외부 관찰 약속 한 문장이며 실패 입력도 약속이다. (2) 그 약속이 깨지면 실패한다: 요구 동작을 빼거나 바꾼 구현에서 이 단언이 실패해야 한다. (3) 중복이 아니다: 같은 동작을 같은 층에서 이미 보는 테스트·표 줄이 없다. 새 입력은 다른 결과·경계·실패를 내는 경우에만 기존 계약의 표에 한 줄로 더하고, 같은 분기를 다른 값으로 반복하지 않는다. 새 계약은 새 외부 약속일 때만이며 기존 계약의 입력 변형이면 그 계약의 표에 넣는다.

오류 문구·필드 유무·내부 전이 순서·같은 경로의 다른 입력은 지금처럼 별도 계약·별도 최상위 테스트가 아니라 해당 계약 표의 한 줄이며, 그 줄도 위 (2)(3)을 만족할 때만 둔다. 다음은 두지 않는다: 요구가 아니라 구현을 다시 적은 단언(외부에서 관찰되지 않는 내부 호출 횟수·순서·모양), 소스·자산 글자 단언(금지·보안 확인 제외), UI 모양(색·px·배치·폭·글꼴·뷰포트 매트릭스·스타일 sweep)과 측정 근거 없는 시간 제한, 지워진 흐름·기능의 부재 확인(운영 DB에 남은 옛 행 읽기는 제외), 테스트에서만 부르는 production 코드·export, 최상위 테스트 재호출과 같은 helper·같은 인자 반복, 네 파일 밖 실제 프로세스, sleep·polling 동기화.

테스트 양은 상한으로 제한하지 않는다. 계약 목록 대응(§3.4)이 새 테스트를 diff에 드러내고 리뷰가 이 기준으로 판단한다. `core/policy/tests_test.go`는 위 `os/exec` 허용 목록을 고정한다. 허용 목록은 삭제하거나 같은 패키지의 기존 항목을 위 최종 파일로 교체만 하며, 네 파일 밖으로 늘리는 diff는 blocking이다.

이 저장소의 전체 Go 테스트는 캐시 없이 `-count=1`, 패키지마다 45분 안에 끝나야 한다. gate는 build → vet → structurecheck → 직접 `go test {affected} -count=1 -timeout=45m` → uicheck 순서다. 구조 실패를 긴 테스트 전에 확인하고, 직접 Go 검사 한 개로 §6의 통과 패키지 재사용을 적용한다. affected 선택을 포함한 모든 검사는 총 60분을 공유하므로 각 패키지에 45분을 보장하지 않는다 (§6). `t.Skip`은 OS가 symlink를 만들 수 없는 경우에만 허용한다. 필요한 일반 fixture·도구가 없는 것을 skip으로 숨기지 않는다.

### 3.4 `core/policy`가 기계적으로 검사하는 것

1. §2.2의 import 허용 목록과 방향(테스트 포함). `cmd/affected`는 표준 라이브러리만 쓴다. 표준 import 판정과 시간 상수의 타입 해석은 §3.3에서 준비한 같은 도구체인을 사용하며, 타입 해석 전에 `time`·`context` import 성공을 확인해 준비 실패를 미검출로 숨기지 않는다.
2. `theora.budget.json`의 core 합계·패키지별·`cmd/theora` 줄 수와 core 패키지 수. `go/scanner`로 주석·공백을 제외하고 Go 토큰이 있는 물리 줄을 세며 여러 줄 문자열이 덮는 줄도 포함한다. production `.go`만 세고 `_test.go`는 제외하되 테스트만 있는 디렉터리도 패키지 수에 든다.
3. `core/store/schema.sql`의 `CREATE TABLE` 수가 `sqlite_tables` 이하인지 검사한다.
4. `core/**`의 `_windows_test.go`·`_linux_test.go`·`_darwin_test.go`와 테스트 `//go:build` 부재를 검사한다. 더 넓은 이식성 규칙은 §3.2대로 리뷰한다.
5. `core/**`·`cmd/theora/**`의 파일명·AST 식별자에서 §3.2 금지 어휘를 대소문자 무시·부분 문자열로 검사한다. 문자열 리터럴·주석과 universe scope builtin `recover` 참조는 제외한다.
6. `core/engine`·`core/agent`의 `time.Now`·`time.Sleep` 직접 호출 부재를 검사한다. 또한 `core/**`·`cmd/**`의 `_test.go`에서 `time.Sleep`·`time.After`·`time.AfterFunc`·`time.NewTimer`·`time.NewTicker`·`time.Tick`·`context.WithTimeout`의 시간 인자가 `time.Nanosecond`부터 `time.Hour`까지의 단위 상수를 쓰는 상수식이면 거부한다. import 별칭·dot import를 해석하고 문자열은 호출로 보지 않는다. 변수·매개변수·`t.Deadline()`에서 온 값은 검사하지 않아 주입 Clock의 시간 전달과 실제 프로세스 경계의 지연 함수를 오탐하지 않는다.
7. `go.mod` 직접 의존이 §2.2 허용 목록의 부분집합인지 검사한다.
8. `core/**`·`cmd/**`의 각 디렉터리에서 최상위 `Test<X>(t *testing.T)` 이름(`TestMain` 제외)과 TESTS.md의 그 디렉터리 절(`## <dir>`, `## 계약이 아닌 것` 앞)의 `- <X> — …` 계약 이름이 같은 집합인지 `TestContractList`가 검사한다 (§3.3).
9. 같은 범위 `_test.go`의 `os/exec` import가 §3.3 허용 목록 안에만 있는지 검사한다. `core/engine` 테스트는 실제 Git 어댑터·저장소 생성뿐 아니라 실행 어댑터 `CommandGate`와 `gate.Run`·`RunCommand`·`Start`·`StartPipe`·`StartDesktop` 참조도 거부한다. 호출만이 아니라 별칭·메서드 참조를 통한 우회 실행도 막되, 주입 대역의 `Run`과 gate의 결과·옵션 타입은 허용한다. 같은 범위 production은 `core/gitops` 밖에서 `exec.Command`·`CommandContext`에 `"git"`을 직접 넘기지 않으며 Git 경로 탐색은 `gitops.Executable`로 모은다 (§9.1).
10. `TestContractSeparation`은 공용 하네스 `AGENTS.md`에 Theora 전용 문자열 `DESIGN.md`·`legacy-core`·`core/p1`·`.theora/drafts`가 없고 `OPERATOR-BRIEF.md` 안내가 정확히 한 번 있는지 검사한다. 대상 저장소 공통 규칙과 Theora 개발 규칙을 분리하기 위해서다.

별도 구조 gate인 `cmd/structurecheck`는 [코드 구조 정책](../../code-structure-policy.md)에 따라 파일·함수 상한과 `go/format` 결과를 검사한다. 포맷한 바이트가 원문과 다르면 hard finding이다. `gofmt -l` 자체는 위반에도 exit 0이므로 merge 판정 명령으로 대신 쓰지 않는다.

### 3.5 딸린 변경

Task spec의 변경 허용 경로는 계획한 변경의 목록이다. 구현 중 드러난 다음 두 종류는 묻지 않고 고친다. 필요한 좁은 수정을 매번 범위 확대 절차로 보내지 않되 새 설계 선택을 숨기지 않기 위한 규칙이다.

1. **테스트 준비.** 이 Task의 의도된 계약 변경 때문에 실패하는 기존 테스트 파일(`_test.go`와 Go 테스트가 실행하는 `_test.mjs`·`_test.js`)은 패키지와 무관하게 준비(fixture·setup·입력·fake 응답·DOM 파서·선택자)만 고친다. 단언·기대값·timeout은 spec이 그 동작을 바꾸는 경우가 아니면 바꾸지 않으며 TESTS.md 계약 테스트를 지우거나 건너뛰지 않는다.
2. **같은 패키지 production.** 허용된 production 파일과 같은 디렉터리의 production 파일은 (a) 이 Task의 gate 실패나 review finding 원인이 그 파일에 있음을 확인하고 수정 없이는 실패하는 회귀 테스트와 이를 실행하는 `check` argv를 함께 넣거나, (b) 허용 변경에 기계적으로 딸린 선언(타입 필드·enum·검증 값·schema 설명 문자열)일 때만 고친다.
3. **제한.** 이 규칙으로 새 공개 API(새 exported 식별자 포함)·전역 상태·goroutine·플랫폼 분기·의존성·재시도·오류 무시·fallback을 넣지 않는다. 다른 패키지 production과 DESIGN 동기화도 Goal·Task 안에 필요하면 경로와 이유를 `record_decision`으로 남기고 진행하며 독립 검토에서 실제 변경을 판정한다. 운영 데이터·사용자 소유 결정과 §3.2 예외는 여전히 질문 대상이다.
4. **기록·판정.** implementer는 submit `adjacent`에 파일마다 `{"file":"<경로>","rule":"1"|"2a"|"2b","reason":"<근거>"}`를 적는다(최대 50개, file 중복 금지). `2a`는 여기에 `"check":["<명령>","<인자>"]`를 더한다. 이 argv는 submit에서 `run`과 같은 직접 명령 정책을 통과해야 하며, 고정 거부 또는 잘못된 인자는 제출을 거부한다. `check` 없는 2a는 packet에 `§3.5 밖`으로 표시한다. `1`·`2b`에는 check를 요구하지 않는다. reviewer packet은 allowed가 있으면 범위 밖 파일과 근거를 대조하고 없으면 `# Adjacent changes`로 그대로 싣는다. `notes`는 reviewer에게 가지 않는다. 기계 분류는 선택적 검사 자료이며 실제 변경과 근거의 타당성은 독립 검토에서 판단한다.

후보 gate는 gate 파일 명령 전에 각 2a `check`를 `[base]`와 `[candidate]`에서 실행한다(§6.1). base tree는 후보의 모든 2a production 파일만 attempt base 내용으로 바꾸며 회귀 테스트는 후보 내용을 유지한다. 2a 테스트 항목은 같은 디렉터리의 2a production 항목과 짝이어야 한다. `[candidate]` exit≠0과 `[base]` exit 0(`regression check passes without fix`)은 gate 실패다. `[base]` exit≠0은 종류를 판정하지 않고 argv·exit·발췌를 기록한다. reviewer는 이 원문에서 실패한 테스트 이름과 실패 지점이 지적된 회귀인지, 로딩·빌드 오류가 아닌지 확인하고 잘렸으면 `read_output`으로 읽는다. 실행기의 실패 표식만으로 단언 실패를 확정할 수 없으므로 이 내용 판정은 reviewer가 한다. gate 정의가 없으면 검사 쌍도 실행하지 않으며 미실행을 통과 증거로 쓰지 않는다.

제출 전 점검은 implementer run에 항상 연결한다. `SubmitTree`의 실제 변경 파일을 `submit_files` note로 남긴다. allowed 밖 또는 adjacent 근거 누락만으로 제출을 거절하지 않으며, reviewer packet은 범위 밖 파일과 adjacent 대조를 제공한다(§7.7). 구현자가 주장한 변경 목록이나 touches로 실제 tree를 대신하지 않는다. Git 오류와 예산 파일 불변 위반은 제출을 막는다. reviewer는 실제 candidate와 결정 기록으로 변경의 목적 및 근거를 독립 판정한다. 제출 tree 생성은 §9를 따른다.

5. **정본.** 규칙 안의 사례를 설계 파일에 따로 쌓지 않는다. 규칙 밖 승인만 해당 Goal 설계에 적고 등록본 `goal update`의 `design`에도 반영한다. 엔진 발행과 Goal review 시작 뒤 design 변경 금지는 §4를 따른다. Goal·Task 안의 필요한 경로 확장은 `record_decision`의 경로와 이유로 기록하고 독립 검토에서 판정한다. 사전 경로 승인이나 allowed·touches 자동 확대를 요구하지 않으며 Goal 설계 파일의 경로 목록은 등록 때의 계획으로 둔다 (§12.4).

### 3.6 저장된 implement 한도 실패의 승인

저장된 implement 토큰·시간 한도(`Budget: "limit"`)의 `budget_exhausted: ` blocked는 Maestro가 진척으로 판단한다 (§7·§12). `grant_budget`은 해당 실패 run에 by·reason을 기록하고 같은 attempt를 ready로 바꾼다. 재진입은 같은 attempt·round의 worktree·대화와 승인 이유를 이어 가며, 허용량을 증액하거나 승인 횟수로 배증하지 않는다. 누적 토큰·시간 한도 설정과 이월·차감 산술은 없으며 실제 사용량은 관측 기록으로 보존한다. 활성 run의 수명은 §7.6을 따른다.

- **승인.** run마다 멈춘 지점이 다르고 salvage가 자라며 gate·리뷰 단계가 앞으로 갔고 남은 일이 구체적이면 승인한다. 필수 `reason`에 근거와 다음 run의 집중 대상을 쓴다.
- **거부.** 같은 파일 수정·되돌림, 같은 실패·tool 호출 반복, salvage 정체이면 승인하지 않는다. 다른 접근이 있으면 `retry`의 `reason`에 다음 attempt가 바꿀 접근을 쓴다. Task가 너무 크면 남은 요구·테스트·실제 deps를 담아 분할하고, 설계 문제면 선택과 근거를 적어 `escalate`한다. 분할 조작은 §12를 따른다.
- **판단 구간.** 승인 횟수 제한은 없다. 매번 앞선 grant 이후의 진척만 보고 첫 승인에는 현재 attempt 시작 이후를 본다. 앞선 승인 근거를 반복해 정체를 가리지 않는다. 엔진의 자동 Maestro run 상한은 별개다.
- **범위.** 다른 역할의 저장된 한도 실패·실제 context 초과(`Budget: "context"`)는 이 승인 대상이 아니다. 코드 규모 승인(§3.1)과도 구분한다.
