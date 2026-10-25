# 실행 파일 하나로 설치하고 앱으로 띄운다 (one-touch-app)

Windows에서 `theora.exe` 하나를 더블클릭하면 홈 `~/.theora`에 설치되고 바로가기가 생긴 뒤 UI·엔진이 켜지고 콘솔이 주소창 없는 앱 창으로 열린다. Task는 시작하지 않는다(예외는 새 판본 시작 실패 때 엔진의 기존 수정 Goal 하나다). UI가 떠 있는 동안 작업표시줄 트레이 아이콘으로 창 열기·엔진 켜기/끄기·종료를 한다. 콘솔은 PWA manifest를 내보내 PC 브라우저의 앱 설치와 폰(Tailscale HTTPS)의 홈 화면 아이콘으로도 열린다. 소스 저장소와 Go가 없는 PC에서도 역할 계약이 바이너리에 들어 있어 그대로 동작한다.

## 0. 결과

사용자 요청(2026-10-25): "theora를 hermes나 claude, pi 처럼 web이 아니라 하나의 패키지로 만들면 어떨까" → "tauri나 wails, 일렉트론, pwa 같은걸 사용하면 비슷하지 않나?" → "트레이, 자동실행, 원터치 설치/실행이 되면 좋지. 설계만 먼저 해보자고."

사용자 결정(2026-10-25):

- 원터치 설치는 다른 PC에도 배포하기 위한 것이다.
- 콘솔은 앱 창(브라우저 `--app` 창)으로 띄운다.
- 자동 실행은 Windows 로그인과 무관하다. 실행 파일을 실행하면 UI와 엔진이 켜지고, Task가 있어도 정지 상태로 대기한다.
- 새 판본이 시작 직후 실패해 복귀할 때 엔진이 소스 프로젝트에 등록하는 `replace-…` 수정 Goal은 지금처럼 바로 시작한다. "실행하면 정지 대기"의 유일한 예외다("예외로 바로 시작").
- 앱 실행 때 다른 실행 파일로 띄운 Theora UI가 떠 있으면 안내하고 끝낸다("안내 후 종료"). 설치·교체는 항상 홈 설치본에 적용된다.
- 판본 교체는 무정지 교체다("무정지 교체로 가자. 설치기는 .new만 놓고 기존 교체 경로를 타게 설계"). 소스 재빌드 PC 예외는 두지 않는다.
- PWA manifest도 이 Goal에 넣는다("Goal에 넣고 r3 돌려보자"). 폰의 PWA는 PC에서 도는 콘솔을 여는 창이며 폰에서 Theora가 따로 돌지 않는다.

결과(관찰 가능한 상태):

1. Theora 소스 checkout이 없는 Windows PC에서 `theora.exe`를 실행하면 홈 `~/.theora/theora.exe`로 설치되고 시작 메뉴·바탕화면에 `Theora` 바로가기가 생긴다. 그 뒤 UI·엔진이 켜지고 콘솔 앱 창이 열린다. 터미널 창은 남지 않는다.
2. 이미 설치된 PC에서 바로가기를 다시 실행하면 새 프로세스를 늘리지 않는다. 떠 있는 UI의 앱 창만 연다. 엔진이 꺼져 있으면 켠다.
3. 엔진은 냉기동이다. 모든 프로젝트의 실행 선택이 비어 있어 Task는 시작되지 않고, 사람이 콘솔에서 시작한 범위만 돈다(§15.1의 기존 냉기동 동작). 예외는 기존 정책 하나다: 새 판본이 시작 직후 실패해 이전 판본으로 돌아가면, 엔진이 등록 소스 프로젝트에 `replace-…` 수정 Goal을 등록·시작한다(§15.2). 소스 프로젝트가 없는 PC에서는 WARN만 남기고 아무것도 시작하지 않는다.
4. 소스 checkout이 없는 PC에서도 각 역할과 설계 대화는 실행 중인 바이너리와 같은 판본의 `AGENTS.md`·`roles/` 계약을 읽고, 홈 엔진이 등록 프로젝트를 맡는다.
5. UI가 떠 있는 동안 트레이 아이콘이 있다. 메뉴는 `콘솔 열기`·`엔진 켜기`(꺼짐일 때)/`엔진 끄기`(켜짐일 때)·`종료`(엔진과 UI 끄기)다. 아이콘을 두 번 누르면 콘솔이 열린다.
6. 콘솔이 `/manifest.webmanifest`와 아이콘을 내보낸다. PC Chrome·Edge에서 `127.0.0.1:7470`을 `Theora` 앱으로 설치할 수 있고, 폰에서 `https://<pc>.<tailnet>.ts.net`을 홈 화면에 추가하면 `Theora` 이름·아이콘의 독립 창(standalone)으로 열린다. 데이터와 동작은 지금처럼 PC의 UI가 처리한다.
7. 다른 판본의 `theora.exe`를 실행하면 엔진·UI를 끄지 않고 바꾼다(무정지 교체). 엔진이 켜져 있으면 기존 재빌드 교체와 같은 경로로 바뀐다: 안전한 순간에, 늦어도 대기 3분에 교체를 결정하고 정리·합류를 마친 뒤 자식만 새 판본으로 바뀌며, 실행 선택과 돌던 Task가 이어지며, 10초 안에 죽으면 이전 판본으로 돌아간다. 그 뒤 UI도 새 판본으로 스스로 바뀐다. 엔진이 꺼져 있으면 다음 엔진 시작이 새 판본으로 뜬다. 감독 부모는 지금처럼 바뀌지 않는다.

확인:

- 리뷰 전 필수: 각 Task 단락의 완료 조건 테스트와 그 `go test` 명령. 전체 검사는 gate가 한다.
- 착륙 뒤 운영 관찰(운영자, 이 PC): 바탕화면 `Theora UI.cmd` 대신 시작 메뉴 `Theora`로 띄운다. 다음을 보고 스크린샷을 `.theora/evidence/one-touch-app/`에 남긴다.
  - UI·엔진·앱 창·트레이가 켜지고 Task가 시작되지 않는다.
  - 트레이 메뉴 세 동작과 엔진 상태에 따른 라벨이 맞다.
  - 터미널 창이 남지 않고, gate·git 실행 중과 UI 자동 교체 뒤에도 새 콘솔 창이 뜨지 않는다. 기본 터미널이 Windows Terminal인 경우도 포함한다.
- 착륙 뒤 운영 관찰(운영자, 무정지 교체): 부모를 한 번 재시작해 새 부모 코드를 올린다(§15.2). 그다음 Task가 도는 동안 다른 revision의 `theora.exe`를 실행한다. 대기 3분 안에 교체가 결정되고 정리 뒤 자식이 그 revision으로 바뀌며, 실행 선택과 Task가 이어지고, UI가 15초 뒤 새 판본으로 바뀌는지 `theora status`와 콘솔로 확인한다.
- 착륙 뒤 운영 관찰(사용자, 폰): Tailscale 주소를 iPhone Safari(또는 Android Chrome)에서 홈 화면에 추가해 `Theora` 아이콘이 생기고 주소창 없는 창으로 보드가 열리는지 본다. 운영자는 PC Edge·Chrome 주소창의 앱 설치 표시를 본다. 스크린샷을 같은 증거 폴더에 남긴다.
- 착륙 뒤 운영 관찰(사용자, 소스 checkout·Go가 없는 다른 Windows PC 또는 새 Windows 사용자 계정): 홈 `~/.theora/theora.exe`를 복사해 실행한다. 설치·바로가기·앱 창을 확인하고, 로그인과 프로젝트 하나 추가 뒤 설계 대화 한 번이 역할 계약 오류 없이 답하는지 본다. 결과를 같은 증거 폴더에 남긴다.

## 1. 부족한 것

관측은 origin/main 64a7541b에서 직접 읽은 코드·문서다. 바탕화면 스크립트는 저장소 밖 운영 관찰이다.

1. 역할 계약 출처가 컴파일 위치에 묶여 있고 그 유효성을 보지 않는다.
   - `core/config`의 `DefaultRoles`·`DefaultHarness`는 `sourceCheckout`(`runtime.Caller`의 컴파일 당시 소스 경로)에서 `checkoutOf`가 고른 루트의 `roles/`·`AGENTS.md`를 가리킨다.
   - `checkoutOf`는 그 루트가 디렉터리인지만 본다. 루트가 없으면 `DefaultHarness`는 빈 값이고 `DefaultRoles`는 대상 프로젝트의 `roles/`다. 같은 경로에 빈 디렉터리만 있으면 없는 계약 파일을 가리킨다.
   - 하네스가 없으면 `cmd/theora/run.go`의 `errRunHarnessMissing`(설정 오류)이고, 홈 호스트는 그 프로젝트를 맡지 못함으로 남긴다(DESIGN §11의 `harness_contract` 문단은 이를 "자식 exit 2"로 적는다). 바이너리만 복사한 PC에서는 엔진이 어떤 프로젝트도 맡지 못한다.
2. `project add`가 새 프로젝트 설정에 `role_contracts = DefaultRoles`·`harness_contract = DefaultHarness`의 절대 경로를 써 넣는다(DESIGN §10.2). 계약 위치가 판본마다 달라지면 기존 프로젝트가 옛 경로에 고정된다. 키를 생략하면 설정 읽기가 기본값을 채운다(`core/config`의 `Default`와 읽기 병합).
3. 계약을 담으면 계약도 바이너리 입력이 되지만 재빌드 판정은 그것을 보지 않는다. `core/gitops/build.go`의 `BuildChanged`와 DESIGN §15.4는 `core`·`cmd/theora`·`go.mod`·`go.sum`의 diff만 본다.
4. 인자 없는 실행이 동작하지 않는다. `cmd/theora/main.go`의 `parseArguments`는 명령이 없으면 사용법 오류(exit 2)다. 더블클릭하면 콘솔 창에 오류만 남고 닫힌다.
5. UI를 띄우는 절차가 바이너리 밖에 있다. 운영 관찰: 이 PC는 바탕화면 `Theora UI.cmd`가 TMP·TEMP를 `<프로젝트>\.theora\tmp`, GOCACHE를 `<프로젝트>\.theora\gocache`로 정한다. 그다음 홈 바이너리로 `ui --project`를 띄우고 2초 뒤 기본 브라우저 탭을 연다.
6. 콘솔 프로세스에는 시작 프로젝트가 필요하다(DESIGN §15.6: UI의 Store·대화·Telegram·`runtime/ui.pid`는 시작 프로젝트에 속한다). 등록 프로젝트가 없는 새 PC에는 정할 시작 프로젝트가 없다.
7. 엔진 켜기가 별도 동작이다. UI만 띄우면 엔진은 꺼진 채로 있다. 사람이 콘솔 엔진 메뉴의 켜기(`POST /engine/start`, `cmd/theora/console_lifecycle.go`)를 눌러야 한다.
8. 콘솔이 일반 브라우저 탭으로 열린다. Chrome·Edge 실행 파일을 찾는 코드는 있다(`cmd/theora/portal_browser.go`의 `findBrowserExecutable`). 기본 브라우저가 Chrome이고 설치돼 있으면 Chrome, 아니면 Edge를 고르고, Edge도 없으면 설치 안내 오류다.
9. 터미널 없이 띄울 경로가 없다.
   - UI가 띄우는 엔진 부모와 UI 자동 교체는 `startConsoleCommand`(`cmd/theora/console_lifecycle.go`)의 보통 `exec.Command`다. 출력은 넘긴 경로의 `.theora/runtime/<log>`에 붙인다. UI 교체는 시작 프로젝트의 `ui.log`이고, 엔진 부모는 `console_execution.go`의 `launchExecution`이 `engineRoot()`를 넘기므로 홈 `~/.theora/runtime/run.log`다.
   - git은 `core/gitops`의 보통 실행이다. gate만 `core/gate/process_windows.go`의 `startProcess`에서 `HideWindow`를 쓴다.
   - 그래서 지금은 모두 스크립트가 연 콘솔을 물려받는다. 콘솔 없는 프로세스가 콘솔 프로그램을 띄우면 Windows는 자식마다 새 콘솔 창을 만든다. `CREATE_NO_WINDOW`는 그 자식에게 콘솔 창을 주지 않을 뿐, 손자가 물려받을 콘솔을 만들지 않는다.
10. 설치 단계가 없다. 홈 `~/.theora/theora.exe`는 이 PC에서 소스 프로젝트 재빌드가 만든다(DESIGN §15.4). 다른 PC에서 받은 실행 파일을 그 자리에 놓거나 바로가기를 만드는 절차가 없다.
11. 무정지 교체 경로는 있지만 자기 빌드만 받는다.
    - 소스 엔진의 빌드가 `<bin>.lock` 아래 `<bin>.new`를 게시하고 `hostProjectSwitch.Ready(head)`로 알린다. 호스트(`cmd/theora/engine_host_replace.go`의 `hostReplace`)는 최초 대기 시각과 3분 상한을 소유하고 `decide`로 안전한 순간을 고른다. 그러면 자식은 `ErrRestartInto`로 exit 3한다(`engine_host.go`).
    - 부모는 exit 3일 때만 `parentReplacement.accept`로 `.new`를 설치하며, 빠른 실패는 `rollback`한다(`cmd/theora/parent.go`의 `parentReplacement.next`, `parent_binary.go`). 냉기동의 첫 자식 전에는 `.new`를 받지 않는다.
    - `Ready`는 소스 프로젝트 엔진만 부르므로(`BuildEnabled`) 소스가 없는 PC에는 교체를 시작할 주체가 없다.
    - `.new`를 지우는 곳이 셋이다. 소스 엔진 시작의 `initRebuild` → `clearBuildFiles`(`core/engine/rebuild.go`), 교체 요청 없는 자식 종료의 `finishChild` → `clearChildCandidate`, 호스트 종료의 `clearCandidateBinary`(`engine_host.go`의 `Run`)다. 셋 다 `.new`가 소스 엔진의 빌드라고 가정한다. 밖에서 놓은 후보도 소스 PC에서는 이 경로로 지워진다.
    - 실행 경로는 프로세스가 시작한 파일이다. `binaryEntry`(`cmd/theora/parent_binary.go`)는 `os.Executable`이며, UI는 그 경로로 부모를 띄우고(`newConsoleControl`의 `binary`, `launchExecution`) 자기를 다시 띄운다. 부모 상태(`parentState`)에는 `Installed` 판본만 있고 경로가 없다. 그래서 UI는 부모가 설치한 파일이 자기가 다시 띄울 파일인지 모른다. 홈 밖 실행 파일 D로 뜬 UI와 홈 부모가 섞이면 준비 판정이 같은 D를 다시 띄우는 반복이 된다.
    - UI 자동 교체 준비 `consoleNextReady`(`cmd/theora/console_snapshot.go`)는 부모의 `Installed`가 UI revision과 다르고, 호스트가 발행한 `source_project` 저장소에서 그 자손일 때만 참이다. 소스가 없는 PC에서는 엔진이 바뀌어도 UI가 옛 판본에 남는다.
    - 엔진 신호는 홈 runtime 신호 파일과 wake로 전달된다(콘솔 `/engine/stop`의 `writeRuntimeSignal`, 자식의 `child_signals.go`).
12. 트레이가 없다. UI 프로세스(`cmd/theora/ui_lifecycle.go`의 `serveConsole`)에는 화면 밖 조작 수단이 없다. 엔진 켜기·끄기와 UI 종료는 콘솔 HTTP 경로로만 할 수 있다. UI 종료는 `consoleControl.write`가 `/ui/stop` 응답 뒤 `exit` 채널로 전달한다. 종료는 `closing`·`workWG`(`handler`, `joinWork`)로 새 작업을 막고 진행 중 작업을 합류시킨다.
13. 플랫폼 분기와 UI goroutine은 DESIGN §3.2의 명시 목록 안에서만 허용된다. 콘솔 숨기기·안내 대화상자·트레이 메시지 루프·숨은 콘솔 시작은 아직 그 목록에 없다.
14. 콘솔에 PWA manifest가 없다. `cmd/theora/console/index.html` head에는 viewport·stylesheet만 있고, `cmd/theora/console_api.go`의 `uiKnownPath`·정적 경로(`/static/`의 `.js`·`.css`·`.txt`, DESIGN §18.2)에는 manifest·PNG 경로가 없다. 브라우저의 일반 사이트 수동 설치는 되지만, 이름·아이콘·standalone 동작을 정하는 계약이 없다. 폰의 Tailscale 접속(`.ts.net` Host, §18.2)은 이미 있다.
15. DESIGN §1.3이 배포를 막는다: "Windows 바이너리 서명·Defender 오탐 대응은 범위 밖이며 사용자가 로컬에서 빌드한다." DESIGN §12.1의 기본 계약 출처 문장도 소스 checkout만 적는다.

재사용할 기존 동작:

- 홈 엔진의 플래그 없는 냉기동(§15.1, 선택·자동시작 비움)
- UI 지원 확인 `checkParentUIExecution`(`cmd/theora/parent_ui.go`, `/run` 200과 `Theora-Execution-Control: 1`)
- 콘솔 `/engine/start`·`/engine/stop`·`/ui/stop`, `startConsoleCommand`, `findBrowserExecutable`, `projectAdd`, `projectRegistryRead`, `config.HomeDir`
- `golang.org/x/sys/windows`(직접 의존 허용, §2.2)

## 2. 설계

### 2.1 바이너리에 담은 계약

- 저장소 루트에 패키지 `theora`의 `contracts.go`를 둔다. `//go:embed AGENTS.md roles`로 `Contracts embed.FS` 하나만 export한다. `go:embed`는 패키지 디렉터리 밖을 가리킬 수 없으므로 계약이 있는 루트에 둔다. 이 패키지는 `core/config`만 import한다. DESIGN §2.1 표와 §2.2 허용 방향, `core/policy`의 import 검사에 `core/config → 모듈 루트 패키지`를 더한다.
- 소스 checkout은 계약 트리가 완전할 때만 출처다. 담은 FS의 모든 파일(`AGENTS.md`, 공용 `roles/tools.md`, 역할별 `agent.md`·`theora.md`·`tools.md`·`skills/*.md`)이 `checkoutOf`가 고른 루트 아래 같은 상대 경로의 읽을 수 있는 일반 파일로 있어야 한다. 하나라도 없으면 담은 계약을 쓴다. 바이너리가 담은 목록이 곧 계약 조립에 필요한 목록이므로 따로 필수 목록을 두지 않는다. 프로젝트 `.theora/` 계약의 오류를 기본 계약으로 덮지 않는 기존 규칙(§7.7)은 그대로다. 이 판정은 `DefaultRoles`·`DefaultHarness`가 함께 쓰는 한 함수에 둔다. 이 PC의 재빌드 바이너리는 지금처럼 빌드 폴더를 가리킨다.
- 담은 계약은 홈 `contracts/<digest 12자>/`에 한 번 풀어 쓰고, 그 아래 `roles`·`AGENTS.md`의 절대 경로를 돌려준다.
  - digest는 담은 파일들의 경로와 내용으로 계산한 sha256이다.
  - 폴더가 있고 모든 파일이 있으면 다시 쓰지 않는다.
  - 없으면 같은 부모 아래 고유 임시 폴더에 모두 쓴 뒤 rename으로 게시한다. 다른 프로세스가 먼저 게시해 rename이 실패하면, 게시된 폴더가 완전할 때 그것을 쓰고 자기 임시 폴더를 지운다.
  - 쓰기 실패는 오류로 돌려준다. 그러면 하네스가 없어 그 프로젝트는 지금처럼 맡지 못함이 된다.
  - 판본마다 새 폴더가 생기므로 실행 중인 프로세스가 읽는 파일을 덮어쓰지 않는다. 옛 폴더는 지우지 않는다. 한계: 판본마다 수백 KB가 쌓인다. 문제가 보이면 정리 규칙을 따로 둔다.
- `project add`는 새 프로젝트 설정의 `project` 블록에 `branch`만 쓰고 `role_contracts`·`harness_contract`를 쓰지 않는다. 판본이 바뀌어도 그 판본의 기본 계약을 읽는다. 이미 키가 있는 기존 설정은 그대로 둔다.
- 재빌드 판정 경로에 `contracts.go`·`AGENTS.md`·`roles`를 더한다(`BuildChanged`). 계약 변경만 착륙해도 담은 계약이 새 판본이 되도록 하기 위해서다.
- DESIGN을 이 동작으로 고친다: §2.1·§2.2, §10.2의 설정 문장, §11의 예시와 `harness_contract` 문단(맡지 못함 동작 포함), §12.1의 기본 계약 출처 문장, §15.4의 빌드 대상 경로.

### 2.2 인자 없는 실행

`theora`를 인자 없이 실행하면 아래 순서로 한다. Win32 호출(자기 콘솔 숨기기·안내 대화상자)은 `cmd/theora/desktop_windows.go`·`desktop_other.go` 한 쌍에 함수 값으로 둔다. 다른 OS의 값은 "Windows에서만 지원" 오류를 내고, 인자 없는 실행은 지금처럼 사용법 오류 exit 2다. 나머지 단계는 바꿔 끼우는 함수 값으로 OS와 무관하게 검사한다(§3.2의 `browser_*.go`와 같은 방식).

1. 자기 프로세스만 붙은 콘솔이면(`GetConsoleProcessList`가 1, 더블클릭) 그 콘솔 창을 숨긴다(`ShowWindow(GetConsoleWindow(), SW_HIDE)`). 콘솔은 붙인 채 두므로 실행기가 부르는 git·PowerShell·홈 바이너리도 창 없이 이 콘솔을 물려받는다. 한계: 숨기기 전 창이 잠깐 깜빡인다. 터미널에서 실행했으면 숨기지 않는다.
2. `git version`이 실패하면 "Git이 필요합니다" 안내 대화상자를 띄우고 exit 1이다. 엔진·프로젝트 추가가 git을 쓰기 때문이다.
3. 시작 프로젝트는 등록 목록(`projectRegistryRead`)의 첫 프로젝트다. 목록이 비어 있으면 `projectAdd` 절차로 홈 사용자 폴더의 `Theora` 디렉터리를 이름 `Theora`로 추가한 뒤 그것을 쓴다. 추가가 실패하면 출력을 담은 안내와 exit 1이다.
4. 공유 `127.0.0.1:7470`을 `checkParentUIExecution`과 같은 판정으로 본다.
   - 지원 UI가 응답하면 그 UI의 실행 파일을 본다. UI는 `/run` 응답에 `Theora-Execution-Control`과 함께 자기 고정 실행 경로를 `Theora-Binary` 헤더로 보낸다(`EvalSymlinks`로 정규화한 절대 경로, 기존 Host 검사 뒤). 그 경로가 이 실행기 자신의 경로와 같으면(Windows에서는 대소문자 무시) 그 UI를 쓰고, 시작 프로젝트가 달라도 새 UI를 띄우지 않는다. 다르면 "다른 실행 파일(<경로>)로 띄운 Theora가 실행 중입니다. 그것을 종료한 뒤 다시 실행하세요" 안내와 exit 1이다. 그래야 엔진 기동·후보 소비·UI 갱신이 모두 이 실행기와 같은 파일로 간다. §2.3 뒤에는 이 실행기가 항상 홈 바이너리다. 헤더가 없는 UI는 이 Goal 전 판본이다. 그런 UI는 이 PC에서 바탕화면 스크립트가 홈 바이너리로 띄운 것뿐이므로 같은 파일로 본다(§3 13).
   - 포트를 다른 서비스가 쓰고 있으면 안내와 exit 1이다.
   - UI가 없으면 `startConsoleCommand(<자기 실행 파일>, ["ui"], <시작 프로젝트>, "ui.log")`로 띄운다. 로그는 기존 `<시작 프로젝트>/.theora/runtime/ui.log`이며 자동 교체·재시작도 같은 함수가 같은 규칙으로 연다.
   - 이 호출에만 숨은 새 콘솔을 준다. `core/gate`의 프로세스 시작 경계(`process_windows.go`·`process_other.go`)에 `exec.Cmd`에 `CREATE_NEW_CONSOLE`과 `HideWindow`를 설정하는 함수를 두고, `startConsoleCommand`가 선택 인자로 그것을 적용한다. UI가 띄우는 엔진 부모·자식·git·다음 UI는 보통 실행이므로 이 숨은 콘솔을 물려받아 창이 생기지 않는다. 다른 OS의 함수는 아무것도 하지 않는다.
   - 환경은 지금 스크립트와 같다: TMP·TEMP = `<시작 프로젝트>\.theora\tmp`, GOCACHE = `<시작 프로젝트>\.theora\gocache`. 없으면 만든다. cwd는 시작 프로젝트다.
   - 띄운 뒤 지원 UI가 응답할 때까지 15초 기다린다. 넘기면 `ui.log` 경로를 담은 안내와 exit 1이다.
5. 홈 엔진이 꺼져 있으면(`/api/projects`의 엔진 관측) 콘솔과 같은 `POST /engine/start`(본문 `{}`, Origin `http://127.0.0.1:7470`)를 한 번 보낸다. 409(이미 켜짐)는 성공으로 본다. 엔진 부모는 UI가 `startConsoleCommand`로 띄우므로 실행기가 끝나도 남는다. 냉기동이 선택을 비우므로 Task는 시작하지 않는다.
6. 앱 창을 연다. `findBrowserExecutable`이 고른 브라우저를 `--app=http://127.0.0.1:7470/`로 보통 `exec.Command(...).Start()` 뒤 `Process.Release`로 띄워 실행기·UI의 수명과 무관하게 남긴다. `gate.StartDesktop`은 job 소유로 실행기가 끝나면 브라우저도 끝내므로 쓰지 않는다. 사용자의 기본 프로필을 그대로 쓴다. 브라우저가 없으면 기존 설치 안내를 대화상자로 보이고 exit 1이다. 성공하면 exit 0이다. 이 함수는 트레이(§2.5)도 쓴다.

안내 문구는 `core/lang` 표로 번역한다.

### 2.3 설치와 판본 게시

인자 없는 실행은 §2.2-3 전에 다음을 한다. 홈 바이너리는 `config.HomeDir()`의 `theora.exe`다. 설치기는 실행 중인 프로세스를 끄거나 실행 중인 파일을 바꾸지 않는다.

1. 자기 실행 파일(`os.Executable`)이 홈 바이너리면 설치를 건너뛴다.
2. **처음 설치.** 홈 바이너리가 없으면 `<bin>.lock`을 `codex.LockFile`로 얻는다. 그 아래에서 다시 없음을 확인하고, 자기 파일을 `<bin>.install`에 복사해 `<bin>.install version`이 자기 revision(`engine.BinaryRevision()`)을 담는지 확인한 뒤 `<bin>`으로 rename한다. 홈 바이너리가 없으면 그것으로 도는 프로세스도 없다.
3. **판본 게시.** 홈 바이너리가 있고 `<bin> version`의 revision이 자기 revision과 다르면 무정지 교체 후보를 낸다. 같으면 아무것도 하지 않는다.
   - `<bin>.lock` 아래에서 `<bin>.new`가 이미 자기 revision이면 건너뛴다. 아니면 `<bin>.install`에 복사해 version을 확인한 뒤 `<bin>.new`로 rename한다. 남은 `.new`(다른 판본 후보)는 덮어쓴다.
   - 잠금을 놓은 뒤 홈 runtime 신호 `replace`를 쓰고 홈 엔진을 wake한다(`writeRuntimeSignal`과 같은 경로). 엔진이 꺼져 있으면 wake 실패는 무시한다. 남은 신호는 다음 엔진 시작의 자식이 시작 확인과 함께 지우고 `.new`를 받는다(§2.4).
   - 두 설치기가 동시에 실행돼도 `<bin>.lock`이 게시를 직렬화하고, 마지막 게시가 후보가 된다.
   - 실패는 `<bin>.install`을 지우고 안내와 exit 1이다. 홈 바이너리는 그대로다.
4. **바로가기.** 홈 `theora.ico`(아래 아이콘)를 쓰고, 시작 메뉴(`%APPDATA%\Microsoft\Windows\Start Menu\Programs`)와 바탕화면에 `Theora.lnk`가 없으면 만든다.
   - 대상은 홈 바이너리, 인자는 없고, 아이콘은 `theora.ico`다.
   - `.lnk`는 COM `IShellLink`가 필요하므로 `powershell.exe -NoProfile -NonInteractive`의 `WScript.Shell` `CreateShortcut` 한 줄로 만든다.
   - 이미 있는 바로가기는 사용자가 바꿨을 수 있으므로 덮어쓰지 않는다.
   - 실패해도 설치는 계속하며, 만들지 못했다는 안내를 한 번 띄운다.
5. 자기 파일이 홈 바이너리가 아니면 홈 바이너리를 인자 없이 띄우고 exit 0이다. 홈 바이너리는 1에서 설치를 건너뛰고 §2.2를 한다. 그래서 UI·엔진은 항상 홈 바이너리 경로로 돈다. 게시 직후에는 그 경로가 아직 옛 판본이며, §2.4가 바꾼다.

**아이콘.** 콘솔 강조색 바탕의 둥근 사각형에 흰 `T`를 둔 그림을 요청한 한 변 크기로 표준 `image`에 그려 PNG 바이트로 인코딩하는 함수 하나를 둔다(`appIcon(size)`). 트레이·ICO는 32, PWA는 180·192·512를 쓴다(§2.6). 트레이는 32 PNG 바이트를 `CreateIconFromResourceEx`에 넘기고, `theora.ico`는 같은 PNG를 ICO 헤더(항목 하나)로 감싼 파일이다. 저장소에 바이너리 그림 파일을 두지 않는다.

DESIGN §1.3은 다음 뜻으로 고친다: 바이너리 서명·Defender 오탐 대응은 범위 밖이다. 다른 PC에는 빌드한 `theora.exe`를 복사해 실행하는 방식으로 설치한다. §15.4의 "다른 엔진·부모·UI는 이 두 파일을 지우지 않는다"와 게시 직렬화 문장에 설치기의 `.new` 게시를 더한다.

### 2.4 밖에서 게시한 후보의 무정지 교체

기존 재빌드 교체 경로에 입구 셋을 더한다. 교체 판정·안전 순간·3분 결정 상한·exit 3·설치·빠른 실패 복귀·재진입은 그대로 쓴다. 3분은 결정까지이며 그 뒤 정리·합류와 새 자식 기동이 이어진다(§15.4).

**두 규칙.**
- **후보 하나.** `<bin>.new`는 다음에 설치할 후보 하나다. 없애는 것은 부모의 설치(`accept`의 rename)와 더 새 게시의 덮어쓰기(소스 빌드 또는 설치기, 둘 다 `<bin>.lock` 아래)뿐이다. 소스 엔진의 `clearBuildFiles`는 자기 임시 `.build`만 지우고, `clearChildCandidate`·`clearCandidateBinary`는 없앤다. 남는 후보는 version 검증을 통과한 빌드 또는 사람이 실행한 판본이다. 소스 PC에서 옛 판본이 설치되면 소스 엔진이 head로 다시 빌드한다. 그래서 halt 재시작(§15.7)도 남은 후보가 있으면 그 판본으로 다시 뜬다. 같은 판본 재시작만 하는 halt는 없어진다. DESIGN §15.7과 `InPlaceBinary` 계약을 이 뜻으로 고친다.
- **UI 준비는 다음 실행 대상과 묶는다.** 부모는 상태에 자기 실행 경로(`parentState.Binary`, 지금 `opts.binary`)를 쓴다. `consoleNextReady`는 그 경로가 UI가 다시 띄울 고정 경로와 같을 때만 참일 수 있다(경로는 `EvalSymlinks`로 정규화해 비교). 그다음 소스가 있으면 지금처럼 계보를, 없으면 `Installed`가 UI revision과 다른지를 본다. 재시작한 UI는 그 파일로 뜨므로 revision이 `Installed`와 같아져 준비가 풀린다. `binaryEntry`는 바꾸지 않는다. 사용자가 홈 밖 실행 파일로 직접 띄운 `run`·`ui`는 그 판본을 쓰며 무정지 교체 대상이 아니다.

**입구.**
1. **엔진이 켜져 있을 때.** 자식은 홈 runtime 신호 `replace`를 다른 신호와 같은 자리(`child_signals.go`)에서 소비한다.
   - `<bin>.new`가 있고 그 revision(부모 수용과 같은 version 조회)이 실행 revision과 다르면 호스트에 후보로 알린다(`hostReplace`의 새 `offer(revision)`).
   - `offer`는 `Ready`와 같은 `head`·`pending`·`since`를 세운다. 그 뒤는 지금과 같은 `decide` → `CancelSwitch` → exit 3 → 부모 `accept`다. 소스 프로젝트 여부와 무관하다.
   - 소스 PC에서 소스 엔진의 다음 빌드가 `.new`를 덮어쓰면 그 빌드가 후보가 된다.
   - `.new`가 없거나 같은 revision이면 신호만 지운다.
2. **자식 시작.** 호스트는 등록 프로젝트를 들인 뒤 첫 tick 전에 같은 확인을 한 번 한다. 남은 `replace` 신호를 지우고, `.new`가 있고 다른 revision이면 `offer`한다. 냉기동이면 아직 도는 작업이 없어 첫 판정이 안전으로 끝나고, exit 3 → `accept` → 새 자식으로 이어진다. 자동 자식 교체는 선택·generation을 유지하므로 냉기동이 비운 선택이 그대로 남는다. 빠른 실패는 기존 `rollback`과 §15.2의 수정 Goal 정책을 따른다(§0 결과 3의 예외). 부모 코드는 바꾸지 않는다.
3. **UI 자동 교체.** 위 규칙의 `consoleNextReady`다.

감독 부모 자신은 교체되지 않는다(§15.2). 새 자식이 더 높은 부모 protocol을 요구하면 지금처럼 `parent_restart_required`로 멈추고 콘솔이 엔진 재기동 필요를 보인다.

### 2.5 트레이

- Windows의 UI 프로세스(`serveConsole`)는 HTTP 서버를 연 뒤 트레이를 시작한다. 터미널에서 띄운 UI도 같다. 다른 OS의 `desktop_other.go` 함수는 아무것도 하지 않는다.
- 트레이는 goroutine 하나다. 잠근 OS 스레드에서 숨은 메시지 창을 만들고 `Shell_NotifyIconW`로 아이콘을 등록한 뒤 메시지 루프를 돈다. 구현은 `golang.org/x/sys/windows`와 shell32·user32 호출이며 새 직접 의존은 없다. DESIGN §3.2의 플랫폼 분기 예외(`desktop_windows.go`·`desktop_other.go`)와 UI goroutine 예외(트레이 메시지 루프)에 더한다.
- **동작은 기존 UI 작업 경계를 탄다.** 메뉴 선택은 `consoleControl.handler`와 같은 admission을 거친다. `closing`이면 무시하고, 아니면 `workWG`에 든 채 실행한다.
  - `콘솔 열기`와 아이콘 두 번 누르기: §2.2-6의 앱 창 열기.
  - 엔진 상태에 따라 `엔진 켜기`·`엔진 끄기` 중 하나: 콘솔 `/engine/start`·`/engine/stop`과 같은 `consoleControl.action` 경로.
  - `종료`: 엔진이 켜져 있으면 정지 action 뒤, `/ui/stop`과 같은 `exit` 채널 전달(`consoleControl.write`의 전달과 같은 select).
- 엔진 상태는 메뉴를 열 때 콘솔 엔진 메뉴와 같은 관측으로 읽는다. 관측 오류면 엔진 항목을 비활성으로 둔다. 툴팁은 `Theora · 엔진 켜짐|꺼짐`이다. 문구는 `core/lang` 표로 번역한다.
- **종료 순서.** `serveConsole`이 `closing`을 세운 뒤 트레이에 종료를 알린다. 트레이는 아이콘을 지우고(`NIM_DELETE`) 창을 닫아 메시지 루프를 끝낸다. `serveConsole`은 `joinWork` 전에 트레이 goroutine을 합류시킨다. UI 자동 교체·재시작은 이 정리 뒤에 새 UI를 띄우므로, 아이콘은 옛 UI와 함께 사라지고 새 UI가 다시 등록한다.

### 2.6 PWA manifest

- 콘솔에 GET 경로 둘을 더한다. 둘 다 기존 Host·메서드 검사(`127.0.0.1`·`localhost`·`.ts.net`)를 그대로 탄다.
  - `/manifest.webmanifest`(`application/manifest+json`): `name`·`short_name` `Theora`, `start_url` `/`, `scope` `/`, `display` `standalone`, `background_color`·`theme_color`는 기본 테마의 바탕색 고정값, `icons`는 192·512 PNG 두 항목(`purpose` `any`).
  - `/icon-<n>.png`(`image/png`): n은 180·192·512만 받고 그 밖은 404다. 본문은 `appIcon(n)`이다.
- `index.html` head에 `<link rel="manifest" href="/manifest.webmanifest">`, `<link rel="apple-touch-icon" href="/icon-180.png">`, 같은 `theme-color` meta를 둔다. iOS는 둘 다 있으면 apple-touch-icon을 우선한다.
- 기본 CSP `default-src 'self'`가 manifest·아이콘을 같은 출처로 허용하므로 CSP를 바꾸지 않는다.
- service worker·오프라인 캐시는 두지 않는다. PWA 창은 PC의 UI에 붙는 창이며, UI가 없으면 지금 브라우저처럼 연결 오류다. PC 앱 창은 §2.2-6의 `--app` 창을 그대로 쓰고 설치된 PWA를 찾지 않는다.
- DESIGN §18.2의 경로 규칙과 §18.11 표에 두 경로를 더한다.

## 3. 하지 않는 것

1. Windows 로그인 자동 실행(Run 레지스트리·시작프로그램)은 하지 않는다. 사용자가 로그인과 무관하게 실행 파일 실행으로 정했다.
2. 릴리스 빌드 파이프라인·다운로드 채널·자동 업데이트 확인은 하지 않는다. 저장소가 비공개라 배포 채널은 사용자가 따로 정할 결정이다. 이 Goal은 빌드한 `theora.exe`를 복사해 실행하는 것까지다.
3. 코드 서명·SmartScreen 경고 대응은 하지 않는다(§1.3 유지).
4. 제거(uninstall) 명령은 두지 않는다. 바로가기와 홈 `~/.theora`를 지우면 된다.
5. macOS·Linux 앱화(트레이·바로가기·인자 없는 실행)는 하지 않는다.
6. Wails·Tauri·Electron은 쓰지 않는다. §2.2의 직접 의존 규칙 안에서 브라우저 `--app` 창과 PWA manifest로 같은 결과를 낸다. PWA의 service worker·오프라인·푸시 알림은 하지 않는다(알림은 Telegram이 맡는다).
7. 실행 파일 자체의 아이콘 리소스(`.syso`)는 넣지 않는다. 바로가기와 트레이만 아이콘을 쓴다.
8. 옛 `contracts/<digest>` 폴더와 `theora.exe.old-*` 정리는 하지 않는다. 기존 `cleanBinary`가 하는 정리는 그대로 둔다.
9. 바탕화면 `Theora UI.cmd`는 사용자 파일이므로 고치거나 지우지 않는다.
10. 이 PC의 재빌드 소스 판정 규칙(§15.4)과 `binaryEntry`는 바꾸지 않는다. 소스 재빌드 PC 예외도 두지 않는다. 이 PC에서 옛 판본을 실행해 교체돼도 소스 엔진이 head로 다시 빌드해 교체한다.
11. 감독 부모의 교체는 하지 않는다(§15.2 유지). 부모 protocol이 바뀐 판본은 지금처럼 엔진 재기동 안내로 한 번 멈춘다.
12. 실행 중인 모델 요청을 끊지 않는 교체, 교체 완료 시간 상한은 두지 않는다. 안전 순간 판정과 3분 결정 상한, 이어 가기는 기존 재빌드 교체와 같다.
13. 옛 판본 설치의 전환 절차는 두지 않는다. 무정지 교체를 지원하는 최소 판본은 이 Goal의 `external-candidate`가 착륙한 판본이다. 그 전 판본으로 소스 없이 설치된 PC는 없다. 이 PC는 소스 재빌드로 새 판본에 들어간다. 부모 상태의 경로 기록은 새 부모 코드이므로 부모를 한 번 재시작해야 올라간다(§0 확인). 이 PC의 UI는 바탕화면 스크립트가 홈 바이너리로 띄운 것이라 기존 소스 계보 교체로 새 UI가 된다. 그 전에는 옛 UI가 지금 규칙대로 동작한다.

## 4. Task

1. **`bundled-contracts` — 역할 계약을 바이너리에 담는다** (~110: `contracts.go` 10, 계약 출처 판정·digest·게시 70, `project add` 5, 재빌드 경로 5, import 규칙 10) — §2.1. 읽을 DESIGN 절: §2.1·§2.2, §10.2, §11의 `harness_contract` 문단, §12.1, §15.4, §7.7, §3.3. Gaps: 1, 2, 3, 15(§12.1). 완료 조건 테스트:
   - `core/config`의 `TestBundledContracts`(홈 환경 변수를 임시 폴더로 바꾼다):
     - 소스 루트 없음, 같은 경로의 빈 디렉터리, 역할 `agent.md`가 빠진 트리, `roles/designer/tools.md`만 빠진 트리: 모두 `DefaultRoles`·`DefaultHarness`가 홈 `contracts/<digest>/` 아래 경로이고, 그 아래 파일이 담은 파일과 바이트가 같다.
     - 두 번째 호출은 같은 경로이며 다시 쓰지 않는다.
     - 미리 게시된 완전한 같은 digest 폴더를 그대로 쓴다.
     - 두 게시자가 모두 부재를 본 뒤 동시에 게시하면 둘 다 완전한 같은 폴더를 돌려주고 임시 폴더가 남지 않는다.
     - 홈에 쓸 수 없으면 오류이며 빈 하네스를 돌려준다.
     - 완전한 소스 트리면 그 트리의 `roles`·`AGENTS.md`다.
   - `cmd/theora`의 `TestProjectAdd` 새 행: 새 프로젝트 설정의 `project` 블록에 `role_contracts`·`harness_contract`가 없다.
   - `core/gitops`의 `TestBuildChanged`(새 계약, 실제 git을 쓰므로 §3.3의 지정 진입 파일 `core/gitops/smoke_test.go`에 둔다): 임시 저장소에서 `roles/`·`AGENTS.md`·`contracts.go`만 바뀐 head는 빌드 대상이고, `docs/`만 바뀐 head는 아니다. 스모크 테스트는 8개에서 9개가 되어 §3.3의 열 개 이하를 지키며, §3.3 표의 `smoke_test.go` 행에 `BuildChanged`를 더한다.
   - `core/policy`의 import 검사: `core/config`의 루트 패키지 import를 허용하고 다른 패키지는 거부한다.

   명령: `go test ./core/config -run '^TestBundledContracts$' -count=1`, `go test ./cmd/theora -run '^TestProjectAdd$' -count=1`, `go test ./core/gitops -run '^TestBuildChanged$' -count=1`, `go test ./core/policy -count=1`. 전체 검사는 gate가 한다. 허용 경로: `contracts.go`, `core/config/`, `core/gitops/build.go`, `core/gitops/smoke_test.go`, `core/policy/source_contract_test.go`, `core/policy/tests_test.go`, `cmd/theora/project.go`, `cmd/theora/project_add_contract_test.go`, `docs/core/design/02-dependencies.md`, `docs/core/design/03-budgets.md`, `docs/core/design/10-cli.md`, `docs/core/design/11-config.md`, `docs/core/design/12-roles.md`, `docs/core/design/15-engine.md`, `docs/core/TESTS.md`. touches: `contracts.go`, `core/config/config.go`, `core/gitops/build.go`, `core/policy/source_contract_test.go`, `cmd/theora/project.go`, `docs/core/design/02-dependencies.md`, `docs/core/design/03-budgets.md`, `docs/core/design/10-cli.md`, `docs/core/design/11-config.md`, `docs/core/design/12-roles.md`, `docs/core/design/15-engine.md`, `docs/core/TESTS.md`. deps: 없음.

   brief — why: 소스 checkout이 없거나 쓸 수 없는 PC에서 엔진이 계약 오류로 프로젝트를 맡지 못한다. what: 쓸 수 있는 소스 트리가 없으면 바이너리에 담은 판본의 계약을 홈에 풀어 기본 경로로 쓰고, 새 프로젝트 설정은 계약 경로를 고정하지 않으며, 계약 변경도 재빌드한다. how: `DefaultRoles`·`DefaultHarness`가 함께 쓰는 출처 판정, 기존 `projectAdd` 설정 쓰기, `BuildChanged` 경로 목록을 고친다.

2. **`app-launch` — 인자 없는 실행으로 UI·엔진·앱 창을 띄운다** (~270: 실행 흐름 170, desktop 한 쌍 60, gate 숨은 콘솔 20, `startConsoleCommand` 인자 20) — §2.2. 읽을 DESIGN 절: §3.2, §10.1, §15.1, §15.6, §18.2, §3.3. Gaps: 4, 5, 6, 7, 8, 9, 13(실행 부분). 완료 조건 테스트: `cmd/theora`의 `TestAppLaunch`. 프로세스 시작·HTTP·브라우저 시작·대화상자·콘솔 숨기기를 바꿔 끼운 표 테스트이며 행은 다음과 같다.
   - UI 없음: `startConsoleCommand`로 `ui --project <시작 프로젝트>`를 한 번 띄운다. 숨은 새 콘솔 적용, TMP·TEMP·GOCACHE 환경, cwd, `.theora/runtime/ui.log`가 맞다. 지원 UI 응답 뒤 `/engine/start`를 한 번 보내고 `--app=` 창을 연다.
   - 지원 UI 있음·엔진 켜짐: 프로세스·엔진 요청 없이 창만 연다.
   - 지원 UI 있음·엔진 꺼짐: 엔진 시작을 한 번 보내고 창을 연다. 409는 성공이다.
   - 다른 시작 프로젝트의 지원 UI가 있음: 새 UI를 띄우지 않는다.
   - `Theora-Binary`가 다른 경로인 지원 UI: 그 경로를 담은 안내, exit 1, 엔진 요청·창 열기 없음. 같은 경로(대소문자만 다름 포함)는 재사용한다. 헤더가 없으면 재사용한다.
   - `/run` 응답에 `Theora-Binary`가 그 UI의 고정 실행 경로로 실린다.
   - 포트를 모르는 서비스가 씀: 안내, exit 1, 아무것도 띄우지 않는다.
   - UI 응답 시간 초과: `ui.log` 경로 안내, exit 1, 엔진 요청 없음.
   - git 없음: 안내, exit 1, 아무것도 띄우지 않는다.
   - 등록 목록이 빔: 홈 `Theora` 폴더를 추가한 뒤 그 경로로 UI를 띄운다.
   - 브라우저 없음: 설치 안내, exit 1.
   - 더블클릭(콘솔 소유)이면 숨기고, 터미널이면 숨기지 않는다.
   - desktop 함수가 플랫폼 미지원이면 인자 없는 실행은 exit 2다.
   - `startConsoleCommand`의 엔진 부모·UI 교체 호출은 숨은 새 콘솔을 쓰지 않는다.

   명령: `go test ./cmd/theora -run '^TestAppLaunch$' -count=1`. 전체 검사는 gate가 한다. 허용 경로: `cmd/theora/main.go`, `cmd/theora/app_launch`, `cmd/theora/ui.go`, `cmd/theora/ui_contract_test.go`, `cmd/theora/desktop_windows.go`, `cmd/theora/desktop_other.go`, `cmd/theora/console_lifecycle.go`, `cmd/theora/ui_lifecycle.go`, `cmd/theora/portal_browser.go`, `core/gate/process_windows.go`, `core/gate/process_other.go`, `core/lang/`, `docs/core/design/03-budgets.md`, `docs/core/design/10-cli.md`, `docs/core/design/15-engine.md`, `docs/core/TESTS.md`, `core/policy/tests_test.go`. touches: `cmd/theora/main.go`, `cmd/theora/app_launch.go`, `cmd/theora/ui.go`, `cmd/theora/desktop_windows.go`, `cmd/theora/desktop_other.go`, `cmd/theora/console_lifecycle.go`, `core/gate/process_windows.go`, `core/gate/process_other.go`, `core/lang/en/cli.json`, `core/lang/ja/cli.json`, `core/lang/zh-Hans/cli.json`, `core/lang/zh-Hant/cli.json`, `docs/core/design/03-budgets.md`, `docs/core/design/10-cli.md`, `docs/core/design/15-engine.md`, `docs/core/TESTS.md`. deps: `bundled-contracts`.

   brief — why: 터미널·스크립트 없이 실행 파일 하나로 띄워야 한다. what: 인자 없는 실행이 숨은 콘솔의 UI를 시작 프로젝트로 띄우고, 엔진을 냉기동한 뒤 앱 창을 연다. how: `checkParentUIExecution` 판정, `startConsoleCommand`, 콘솔 `/engine/start`, `findBrowserExecutable`, `projectAdd`를 엮고, 숨은 콘솔은 `core/gate` 프로세스 시작 경계에 둔다.

3. **`external-candidate` — 밖에서 놓은 후보를 무정지로 교체한다** (~100, 삭제 약 40 포함: 신호 소비와 offer 35, 자식 시작 확인 15, 부모 상태 경로 5, UI 준비 판정 15, 후보 삭제 경로 제거 −40, 연결 30) — §2.4. 읽을 DESIGN 절: §15.1, §15.2, §15.4의 호스트 교체 경계, §15.6의 UI 자동 교체, §3.3. Gaps: 9(로그 설명), 11. 완료 조건 테스트(기존 계약 테스트의 새 행):
   - `core/engine`의 `TestRebuild`: 소스 엔진 시작은 `.build`만 지우고 남은 `.new`를 둔다.
   - `TestHostReplace`: 교체 요청 없는 호스트 종료와 halt 재시작은 `.new`를 지우지 않는다. 소스 엔진이 빌드 중이거나 시작하는 동안 게시된 `.new`도 남아 다음 교체에서 설치된다. 소스 프로젝트가 없는 호스트에서 `replace` 신호와 다른 revision의 `.new`가 있으면 pending·3분 상한이 서고, 안전 순간 또는 상한에 자식이 교체를 요청한다. `.new`가 없거나 같은 revision이면 신호만 지우고 pending이 없다. 소스 엔진의 `Ready`가 뒤에 오면 그 head가 후보다.
   - `TestEngineParent`: 부모 상태에 실행 경로가 기록된다. 소스 프로젝트가 있는 냉기동에서 후보가 빠르게 실패하면 이전 바이너리로 돌아가고, `replace-…` 수정 Goal만 시작되며 다른 실행 선택은 비어 있다. 냉기동에서 `.new`가 있으면 첫 자식이 교체를 요청해 설치되고 `Installed`가 그 revision이다. 그 뒤에도 모든 프로젝트의 실행 선택이 비어 있다. 그 자식이 10초 안에 실패하면 이전 바이너리로 돌아가며, 소스 프로젝트가 없으면 선택이 여전히 비어 있다. `.new`가 없으면 지금과 같다.
   - `TestInPlaceBinary`: halt 재시작은 남은 후보가 있으면 그 판본으로, 없으면 같은 판본으로 다시 뜬다.
   - `TestUILifecycle`: 부모 경로가 UI의 고정 경로와 다르면 거짓이다(홈 밖 UI와 홈 부모 섞임에서 반복 없음). 같고 `source_project`가 없으면 `Installed`가 UI revision과 다를 때 참이고 같으면 거짓이다. 있으면 지금처럼 계보가 아닐 때 거짓이다.

   명령: `go test ./cmd/theora -run '^(TestHostReplace|TestEngineParent|TestUILifecycle|TestInPlaceBinary)$' -count=1`, `go test ./core/engine -run '^TestRebuild$' -count=1`. 전체 검사는 gate가 한다. 허용 경로: `cmd/theora/child_signals.go`, `cmd/theora/engine_host.go`, `cmd/theora/engine_host_replace.go`, `cmd/theora/engine_host_replace_test.go`, `cmd/theora/parent.go`, `cmd/theora/console_snapshot.go`, `cmd/theora/contracts_test.go`, `cmd/theora/parent_supervise_contract_test.go`, `core/engine/rebuild.go`, `core/engine/contracts_test.go`, `core/engine/contract_rebuild_git_test.go`, `cmd/theora/in_place_binary_contract_test.go`, `docs/core/design/15-engine.md`, `docs/core/TESTS.md`, `core/policy/tests_test.go`. touches: `cmd/theora/child_signals.go`, `cmd/theora/engine_host.go`, `cmd/theora/engine_host_replace.go`, `cmd/theora/parent.go`, `cmd/theora/console_snapshot.go`, `core/engine/rebuild.go`, `docs/core/design/15-engine.md`, `docs/core/TESTS.md`. deps: 없음.

   brief — why: 배포 실행 파일로 판본을 바꿀 때 엔진·UI를 끄지 않아야 한다. what: 홈의 `.new`를 신호나 자식 시작에서 받아 기존 재빌드 교체와 같은 경로로 바꾸고, 소스가 없는 PC의 UI도 따라 바뀐다. how: `.new`를 후보 하나로 두고 지우는 세 경로를 없앤다. `hostReplace`에 `Ready`와 같은 상태를 세우는 offer를 더해 신호와 자식 시작에서 부르고, 부모 상태에 실행 경로를 써서 `consoleNextReady`가 다음 UI 대상과 묶이게 한다.

4. **`app-install` — 실행 파일을 홈에 설치하고 바로가기를 만든다** (~170: 처음 설치·판본 게시 70, 바로가기 30, 아이콘 그리기·ICO 50, 연결 20) — §2.3. 읽을 DESIGN 절: §1.3, §3.2, §15.4, §3.3. Gaps: 10, 15(§1.3). 완료 조건 테스트: `cmd/theora`의 `TestAppInstall`. 파일 작업은 임시 홈에서 하고 version 조회·신호·wake·바로가기 생성은 바꿔 끼우며, 잠금은 실제 `codex.LockFile`이다. 행은 다음과 같다.
   - 홈 바이너리 없음: 검증한 복사본이 홈 바이너리가 되고 홈 바이너리를 띄운다.
   - 자기가 홈 바이너리: 설치를 건너뛴다.
   - 같은 revision: 아무 파일도 쓰지 않고 신호도 없다.
   - 다른 revision: `.new`가 자기 revision이 되고 `replace` 신호와 wake가 한 번이다. 홈 바이너리는 바이트가 그대로다.
   - `.new`가 이미 자기 revision: 다시 쓰지 않는다.
   - 다른 판본의 `.new`는 덮어쓴다.
   - 엔진 꺼짐(wake 실패): 게시는 성공이다.
   - 두 설치기 동시 실행: 게시가 직렬화되고 `.new`는 완전한 파일 하나다.
   - `.install` 검증 실패: 홈 바이너리·`.new`가 그대로이고 `.install`이 없으며 exit 1.
   - 다른 프로세스가 `<bin>.lock`을 쥠: 놓을 때까지 기다린 뒤 게시한다.
   - 바로가기: 없으면 만들고 있으면 두며, 생성 실패에도 설치가 계속된다.
   - `theora.ico`는 PNG 항목 하나를 담은 유효 ICO이고 트레이용 바이트는 같은 PNG다.
   - `appIcon(n)`은 32·180·192·512에서 n×n PNG로 디코딩된다.

   명령: `go test ./cmd/theora -run '^TestAppInstall$' -count=1`. 전체 검사는 gate가 한다. 허용 경로: `cmd/theora/app_install`, `cmd/theora/app_icon`, `cmd/theora/app_launch.go`, `cmd/theora/main.go`, `core/lang/`, `docs/core/design/01-scope.md`, `docs/core/design/10-cli.md`, `docs/core/design/15-engine.md`, `docs/core/TESTS.md`, `core/policy/tests_test.go`. touches: `cmd/theora/app_install.go`, `cmd/theora/app_icon.go`, `cmd/theora/app_launch.go`, `core/lang/en/cli.json`, `core/lang/ja/cli.json`, `core/lang/zh-Hans/cli.json`, `core/lang/zh-Hant/cli.json`, `docs/core/design/01-scope.md`, `docs/core/design/10-cli.md`, `docs/core/design/15-engine.md`, `docs/core/TESTS.md`. deps: `app-launch`, `external-candidate`.

   brief — why: 다른 PC에서 받은 실행 파일 하나로 설치하고, 다른 판본은 끄지 않고 바꿔야 한다. what: 인자 없는 실행이 처음이면 홈 바이너리를 놓고, 판본이 다르면 `.new`를 게시해 엔진에 알리며, 바로가기를 만든 뒤 홈 바이너리로 다시 띄운다. how: 기존 `<bin>.lock`·`.new` 게시 규칙과 홈 runtime 신호·wake를 쓰고, 교체는 `external-candidate`의 기존 경로에 맡긴다.

5. **`tray-menu` — UI에 트레이 아이콘과 메뉴를 단다** (~270: 메뉴 모델 70, Win32 트레이·메시지 루프 170, `serveConsole` 시작·합류 30) — §2.5. 읽을 DESIGN 절: §3.2, §15.6, §18.1, §18.11의 `/engine/*`·`/ui/*`, §3.3. Gaps: 12, 13(트레이 부분). 완료 조건 테스트: `cmd/theora`의 `TestTrayMenu`. Win32 호출을 뺀 메뉴 모델과 UI 작업 경계의 표 테스트이며 행은 다음과 같다.
   - 엔진 켜짐·꺼짐에 따라 엔진 항목 라벨과 툴팁이 바뀐다. 관측 오류는 엔진 항목 비활성이다.
   - 각 항목이 `consoleControl`의 같은 action과 앱 창 열기를 부른다.
   - `종료`는 엔진 정지 action 뒤 `exit` 채널로 전달되어 `serveConsole`이 끝난다.
   - `closing` 뒤의 선택은 아무것도 부르지 않는다.
   - 진행 중 메뉴 동작이 있으면 `serveConsole`이 그것과 트레이 goroutine의 종료를 기다린 뒤 반환한다.

   Win32 메시지 루프의 실제 표시는 착륙 뒤 운영 관찰로 본다. 명령: `go test ./cmd/theora -run '^TestTrayMenu$' -count=1`. 전체 검사는 gate가 한다. 허용 경로: `cmd/theora/tray`, `cmd/theora/desktop_windows.go`, `cmd/theora/desktop_other.go`, `cmd/theora/ui_lifecycle.go`, `cmd/theora/console_write.go`, `core/lang/`, `docs/core/design/03-budgets.md`, `docs/core/design/15-engine.md`, `docs/core/TESTS.md`, `core/policy/tests_test.go`. touches: `cmd/theora/tray.go`, `cmd/theora/desktop_windows.go`, `cmd/theora/desktop_other.go`, `cmd/theora/ui_lifecycle.go`, `core/lang/en/base.json`, `core/lang/ja/base.json`, `core/lang/zh-Hans/base.json`, `core/lang/zh-Hant/base.json`, `docs/core/design/03-budgets.md`, `docs/core/design/15-engine.md`, `docs/core/TESTS.md`. deps: `app-install`.

   brief — why: 창을 닫아도 UI·엔진을 다루고 끌 수단이 필요하다. what: Windows UI 프로세스가 트레이 아이콘과 세 항목 메뉴를 갖고, UI 종료·교체 때 아이콘과 메시지 루프가 정리된다. how: x/sys/windows로 shell32·user32를 부르고, 동작은 `consoleControl`의 admission·action·exit 채널과 `app-install`의 아이콘·`app-launch`의 앱 창 열기를 쓴다.

6. **`pwa-manifest` — 콘솔을 PWA로 설치할 수 있게 한다** (~60: 두 경로와 manifest 40, index head 5, 경로 표 15) — §2.6. 읽을 DESIGN 절: §18.2, §18.11, §3.3. Gaps: 14. 완료 조건 테스트: `cmd/theora`의 `TestConsoleAppManifest`. 행은 다음과 같다.
   - `127.0.0.1`과 `.ts.net` Host에서 `/manifest.webmanifest`가 200 `application/manifest+json`이고 `name`·`start_url`·`display` `standalone`·192·512 아이콘 항목을 담는다.
   - 각 아이콘 URL이 200 `image/png`이며 선언한 크기로 디코딩된다. `/icon-180.png`도 같다.
   - `/icon-64.png`는 404, POST는 405다.
   - 허용 밖 Host는 403이다.
   - `/` 응답 head에 manifest·apple-touch-icon link가 있다.

   설치 표시와 홈 화면 창은 착륙 뒤 운영 관찰로 본다. 명령: `go test ./cmd/theora -run '^TestConsoleAppManifest$' -count=1`. 전체 검사는 gate가 한다. 허용 경로: `cmd/theora/console_manifest`, `cmd/theora/console_api.go`, `cmd/theora/console/index.html`, `cmd/theora/app_icon.go`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`, `core/policy/tests_test.go`. touches: `cmd/theora/console_manifest.go`, `cmd/theora/console_api.go`, `cmd/theora/console/index.html`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`. deps: `app-install`.

   brief — why: 폰과 PC에서 콘솔을 이름·아이콘 있는 앱으로 열어야 한다. what: 콘솔이 manifest와 아이콘을 내보내 브라우저가 standalone 앱으로 설치할 수 있다. how: 기존 Host 검사·경로 표에 GET 두 경로를 더하고 `app-install`의 `appIcon`을 쓴다.
