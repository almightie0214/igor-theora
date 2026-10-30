## 10. CLI (`cmd/theora`)

CLI는 프로젝트의 저장 상태를 읽거나 같은 store 동작으로 사람의 요청을 기록한다. 실행 선택의 의미와 admission은 [§4](04-execution.md), 프로세스 기동·종료·wake는 [§15](15-engine.md), 인증은 [§8](08-providers.md), 콘솔 HTTP 경계는 [§18](18-console.md)에서 정한다. 요청 접수와 작업 완료를 구별하므로 `start`·`stop` 성공을 실행·정리 완료로 읽지 않는다.

언어 값과 번역 표의 정본은 프로젝트 설정이 아닌 `core/lang`과 홈 `~/.theora/language.json`이다(§11.6). CLI에서 번역문을 만들 때는 명령 시작에 `lang.Current()`를 읽고 `lang.Text(code, id)`가 돌려준 포맷 문자열을 기존 fmt 호출에 넣는다. 따라서 오류의 `%w` 체인과 종료 코드·인자·저장값의 의미는 바뀌지 않는다. 이 장의 출력 예시는 기본값 `ko` 기준이다. 로그인 콜백의 성공·실패 안내와 하위 패키지가 만드는 사람용 오류도 현재 언어를 따른다. 순수 `graph`의 touches 후보 오류는 원인·후보 값을 가진 오류로 반환하고 `Error()` 원문은 유지하며, CLI 경계에서 후보 안내를 번역한다. 프로젝트 중복 등의 오류는 표시 언어와 관계없이 같은 원인으로 `errors.Is` 판정된다. 부모가 읽는 자식의 포트 점유 안내는 `lang.All`로 다섯 언어를 모두 받으므로 언어 변경이 종료 사유 `port` 판정을 바꾸지 않는다.

### 10.1 명령과 인자

기본 프로젝트는 cwd이며 `--project <path>`로 바꾼다. `.theora/config/theora.json`을 읽는 명령과 달리 `project add`·`project list`·`project remove`·`project rename`·`project path`·`run`·`login`·`logout`·`window`·`version`·`gate`·`uicheck`는 프로젝트 설정 없이 동작한다. `run`은 cwd·프로젝트 설정과 무관하게 홈의 단일 엔진을 켠다. 로그인·로그아웃은 프로젝트 밖에서도 홈 `~/.theora/config`에 자격을 쓰고 홈 엔진 endpoint에 wake를 보낸다. `events compact`는 대상 DB를 직접 열며, DB가 없으면 새로 만들지 않고 exit 1이다. 명령에 맞지 않는 플래그·인자 수는 exit 2다 (`cmd/theora/main.go`의 `dispatch`, `validateArguments`, `flagAllowed`).

**인자 없는 Windows 실행.** 프로젝트 설정·cwd와 무관하게 앱을 연다. 자기 프로세스만 붙은 콘솔(더블클릭)이면 숨기고 연결은 유지하여 자식이 물려받게 하며, 터미널에서 실행했으면 숨기지 않는다. 다른 OS는 사용법 오류 exit 2다. 나머지 시작 실패는 현재 언어의 안내 대화상자와 exit 1로 알린다.

1. `gitops.Executable`로 찾은 Git의 `git version`을 확인한다. Git이 없으면 `winget install --id Git.Git -e --source winget` 명령과 `https://git-scm.com/download/win` 주소를 안내하는 확인·취소 창을 띄우고 2초마다 다시 찾는다. 확인은 즉시 재확인하여 없으면 창을 다시 띄우고, 취소도 마지막으로 한 번 찾은 뒤 없으면 설치 안내와 exit 1로 끝낸다. 발견하면 안내 창을 닫고 시작을 계속한다. 창 goroutine은 OS 스레드를 잠그고 `PeekMessage`로 큐를 만든 뒤 종료 함수를 알리고 MessageBox를 연다. 종료 함수는 그 스레드에 `WM_QUIT`를 보내므로 창이 뜨기 전의 종료 요청도 큐에 남는다. `runAppLaunch`는 성공·취소·오류 모두 창 함수의 반환을 기다린 뒤 진행하며 Git을 직접 설치하지 않는다. 등록 프로젝트를 고르기 전에 아래 홈 설치·판본 게시를 마치며, 홈 밖 실행기는 홈 바이너리를 인자 없이 띄우고 exit 0한다. UI·엔진은 항상 홈 바이너리 경로로 실행되게 하기 위해서다.
2. 등록 목록의 첫 프로젝트를 시작 프로젝트로 쓴다. 목록이 비면 사용자 홈의 `Theora` 폴더를 이름 `Theora`로 `project add` 절차에 따라 추가한다. 추가 실패는 그 출력을 담아 안내한다.
3. 공유 `127.0.0.1:7470`의 `/run`에서 200과 `Theora-Execution-Control: 1`을 확인한다. 지원 UI가 있으면 시작 프로젝트가 달라도 재사용한다. `Theora-Binary`가 자기 실행 경로와 다르면 그 경로를 담은 종료·재실행 안내 후 끝내며 엔진 요청·창 열기는 하지 않는다. 경로는 symlink를 해소한 절대 경로로 Windows에서 대소문자를 무시해 비교하고, 헤더가 없는 UI는 재사용한다. 알 수 없는 서비스가 포트를 쓰면 안내하고 아무것도 띄우지 않는다.
4. UI가 없으면 자기 실행 파일의 `ui --project <시작 프로젝트>`를 숨은 새 콘솔로 한 번 띄운다(환경·cwd·로그는 §15.6). 지원 응답까지 15초 기다리고, 넘기면 `ui.log` 경로를 안내하며 엔진 요청은 하지 않는다.
5. `/api/projects`의 홈 엔진 관측이 명시적 `stopped`로 확인되면 본문 `{}`와 Origin `http://127.0.0.1:7470`으로 `POST /engine/start`를 한 번 보낸다. 409(이미 켜짐)도 성공이다. HTTP 200만으로 관측 성공을 판단하지 않는다. 엔진 관측 행의 오류·알 수 없는 상태 또는 유효한 관측 부재는 진단과 exit 1로 끝내며 엔진 요청·창 열기를 하지 않는다. 관측 부재에서는 응답에 실린 출처·등록 목록의 읽기 진단을 유지한다. 다른 출처를 읽지 못했어도 유효한 홈 관측이 있으면 그 상태를 사용한다. `running`·`restarting`이면 시작 요청 없이 창만 연다. 플래그 없는 냉기동이 선택·자동시작을 비우므로 Task는 시작하지 않는다(§15.1의 냉기동과 §15.2의 빠른 실패 수정 Goal 정책은 유지한다).
6. 확인한 홈 바이너리를 `["window"]` 인자로 한 번 띄워 WebView2 자체 창을 연다. 트레이의 `콘솔 열기`는 `binaryEntry()`의 진입 바이너리에 같은 인자를 준다. 두 경로 모두 `startAppWindow`로 Start 뒤 Release하여 실행기·UI가 끝나도 창은 남는다. 시작 실패는 안내와 exit 1, 성공은 exit 0이다. 브라우저 프로필·설치된 앱 id를 찾지 않으며, 포털 로그인의 브라우저 탐색은 별개로 유지한다.

**자체 앱 창.** `theora window`는 인자·플래그 없이 `Theora` 창을 열며, 창은 Windows 기본 제목 표시줄을 가진 상태로 시작한다. 콘솔 페이지와 호스트가 맨 위 줄 지원을 양방향으로 확인한 뒤 자체 머리줄과 창 버튼을 쓰며, 허용되는 `titlebar`·`minimize`·`maximize`·`close` 명령과 문서 신뢰 경계의 상세는 §18.4를 따른다. 프로젝트 설정·엔진·UI 잠금·DB를 건드리지 않는 별도 프로세스여서 UI 재시작·판본 교체에도 남아 콘솔의 기존 재연결·새로고침을 따른다. 클래스 `TheoraWindow`의 창이 있으면 최소화돼 있을 때 복원하고 전면 전환을 요청한 뒤 exit 0한다. Windows가 전면 전환을 거부하면 작업 표시줄의 창 단추를 깜빡여 알린다. 거의 동시 실행의 중복 창을 막는 잠금은 두지 않는다. 첫 창의 바깥 크기는 논리 1280×800이며, 보이지 않게 만든 창의 DPI/96을 곱해 실제 픽셀 크기를 정한 뒤 표시한다(125%면 1600×1000). 위치는 Windows 기본값이며 내장 Theora 아이콘을 쓴다. 모니터별 v2 배율 인식으로 비트맵 확대의 번짐을 막고, 모니터 이동 때 `WM_DPICHANGED`의 Windows 제안 사각형을 따라 위치·크기를 바꾸며 이어지는 `WM_SIZE`로 WebView2 영역을 맞춘다. 크기·위치는 기억하지 않는다. 사용자 데이터는 홈 `data/webview`에 두며 브라우저 저장소의 화면 설정을 옮기지 않는다. 닫기는 창만 끝내며, 트레이 `종료`는 UI·엔진만 끄므로 창은 남는다.

첫 주소는 `http://127.0.0.1:7470/`다. scheme이 `http`이고 host가 정확히 `127.0.0.1:7470`인 주소만 창 안에서 이동한다. 그 밖의 http·https는 탐색을 취소하고 기본 브라우저로 열며, 다른 scheme·해석 실패는 취소한다. 새 창 요청은 언제나 처리 완료로 표시해 추가 WebView 창을 만들지 않고, 안쪽 주소는 현재 창에서, 바깥 http·https는 기본 브라우저에서 연다. 직접 실행한 `window`는 UI가 없어도 창을 열고 WebView2 연결 오류 화면을 보이며 재시도·대기를 만들지 않는다.

WebView2 런타임 판본이 없거나 창 끌기용 Settings9 설정을 지원하지 않으면 현재 언어의 `WebView2 런타임이 필요합니다: %s` 대화상자에 `https://go.microsoft.com/fwlink/p/?LinkId=2124703`을 알려 주고 exit 1한다. 런타임을 자동 설치하거나 브라우저 창으로 대신 열지 않는다. 나머지 준비 실패(환경·컨트롤러·webview·처리기 등록·완료 콜백 HRESULT 실패 포함)는 `앱 창 오류: %v` 안내와 exit 1이다. 이벤트 처리 중 인자 읽기·비문자열 메시지·알 수 없는 명령·기본 브라우저 열기의 실패는 stderr 한 줄과 그 이벤트 버림으로 끝내며 창 종료나 대화상자를 부르지 않는다. 주 스레드·플랫폼 경계는 §3.2를 따른다. 다른 OS의 `window`는 인자 없는 실행과 같은 미지원 오류와 exit 2다.

COM vtable 호출은 호스트의 `com` 하나가 소유하며 `//go:uintptrescapes`로 호출 인자의 Go 메모리를 살려 둔다. 포인터의 uintptr 변환은 호출식 안에서만 하고, 비동기 처리기와 그 vtable은 힙에 만들어 창 수명 동안 Go 참조를 유지한다. 환경·컨트롤러·webview는 호스트의 AddRef를 붙들고, 설정·Settings9 출력 참조는 사용 뒤 Release하며 반환 문자열은 변환 직후 CoTaskMemFree한다. `WM_DESTROY`는 컨트롤러 Close와 보관 참조 Release 뒤 메시지 루프를 끝낸다.

**홈 설치·판본 게시.** 홈 바이너리는 `config.HomeDir()`의 `theora.exe`다. 자기 실행 파일과 기존 홈 바이너리를 모두 `gitops.PhysicalPath`로 절대·물리 경로로 정규화하여 비교하고, 같으면 설치를 건너뛴다. 홈 또는 `.theora`의 디렉터리 링크·junction도 해소하므로 홈 실행기를 다시 띄우는 반복이 생기지 않는다. 홈 바이너리 부재만 첫 설치로 처리하며 다른 경로 해석 오류는 시작 실패로 알린다. 실행 중인 프로세스를 끄거나 홈 바이너리를 덮어쓰지 않는다.

- 처음 설치는 `<bin>.lock`을 `codex.LockFile`로 기다려 얻은 뒤 홈 바이너리 부재를 다시 확인하고, 자기 파일을 `<bin>.install`에 복사한다. 그 파일의 `version`에 자기 `engine.BinaryRevision()`이 있는지 검증한 뒤 `<bin>`으로 rename한다.
- 홈 바이너리의 revision이 자기 revision과 같으면 판본 파일을 쓰거나 신호를 보내지 않는다. 다르면 같은 잠금 아래 `.new`를 확인하여 이미 자기 revision이면 다시 쓰지 않고, 아니면 검증한 `.install`을 `.new`로 rename한다. 다른 판본 후보는 덮어쓴다. 두 설치기의 게시도 이 잠금으로 직렬화한다.
- 판본 게시 뒤 잠금을 놓고 홈 runtime `replace` 신호를 쓰고 홈 엔진을 wake한다. 엔진이 꺼져 wake가 실패해도 게시는 성공이며, 남은 후보는 다음 자식 시작에서 받는다(§15.4). 복사·검증·게시 실패는 자기 `.install`을 지우고 안내와 exit 1로 끝내며 홈 바이너리와 기존 후보는 유지한다.
- 홈 `theora.ico`를 아이콘으로 쓰는 시작 메뉴(`%APPDATA%\Microsoft\Windows\Start Menu\Programs`)·바탕화면 `Theora.lnk`를 없을 때만 만든다. 대상은 인자 없는 홈 바이너리이고, PowerShell `-NoProfile -NonInteractive`의 `WScript.Shell.CreateShortcut`을 쓴다. 기존 바로가기는 사용자 변경을 보존하기 위해 덮어쓰지 않는다. 생성 실패는 한 번 안내하되 설치·홈 바이너리 실행은 계속한다.
- `appIcon(size)`는 확정 로고 [`docs/brand/logo/`](../../brand/logo/README.md)의 `i/t` 앱 아이콘 PNG를 `cmd/theora/brand/`에서 바이너리에 내장해 16·20·24·30·32·36·40·48·64·180·192·256·512 크기 그대로 반환하고, 그 밖의 크기는 오류다. 64 이하는 축소본이 아니라 그 크기에서 획을 굵게 따로 그린 그림이며 투명 픽셀은 흰색 바탕색이라 축소해도 가장자리가 어두워지지 않는다. 내장 PNG는 `docs/brand/logo/icon-<크기>.png`와 같은 바이트여야 하며 로고를 바꿀 때는 두 곳을 함께 바꾼다. `theora.ico`는 16·20·24·30·32·36·40·48·64·256 PNG를 모두 담은 ICO여서 Windows가 100~200% 배율의 바로가기·작업 표시줄 크기를 확대 없이 고른다. 바로가기를 확인할 때 홈 `theora.ico`가 없거나 내용이 다르면 다시 써서 기존 바로가기도 현재 로고를 쓰게 한다.

| 명령 | 동작 |
| --- | --- |
| `theora` (인자 없음) | Windows에서 홈 설치·판본 게시·바로가기 생성 뒤 공유 UI 재사용·기동, 꺼진 홈 엔진 냉기동, WebView2 자체 창 열기 |
| `theora project add <path> [--name <이름>] [--clone <주소>] [--branch <이름> [--new-branch]]` | 프로젝트 검증·없는 것 생성(clone 포함)·설정·DB·목록 등록 (§10.2) |
| `theora project list` | 홈 `.theora/projects.json`의 이름·Goal 접두·경로·설정의 브랜치·설정 파일 존재 여부·사용 중 이유 출력 |
| `theora project remove <이름>` | 목록에서만 제거하고 홈 엔진을 깨움. 그 프로젝트 UI가 사용 중이면 exit 2 (§10.2) |
| `theora project rename <이름> <새 이름>` | 목록 이름 변경. 사용 중에도 된다 (§10.2) |
| `theora project path <이름> <경로> [--clone <주소>]` | 새 경로에 추가 절차(clone 포함)를 밟은 뒤 경로만 변경하고 홈 엔진을 깨움. 그 프로젝트 UI가 사용 중이면 exit 2 (§10.2) |
| `theora login [--provider codex\|claude\|xai]` | 기본 codex. codex·claude는 PKCE, xai는 device flow. URL을 stdout에, xai는 코드도 출력. 연결된 provider에도 계정을 더하며 `--account`는 받지 않음 (§8) |
| `theora logout [--provider codex\|claude\|xai] [--account <key>]` | 기본 key는 provider 이름. 그 인증 파일을 지우고 우선순위 목록에서 빼며 번호 사용 표시 파일은 유지 (§8) |
| `theora goal add <goal.json>` | 검증 후 Goal·Task를 원자 등록 (§10.3) |
| `theora goal update <goal.json>` | 등록본 수정·Task 추가·선행 추가와 삭제 (§10.4) |
| `theora goal show <goal>` | 저장된 Goal 카드를 goal add 형식 JSON으로 읽기 전용 출력 (§10.4) |
| `theora goal close <goal> <reason>` | done 아닌 Task를 `closed: <reason>`으로 닫음 (§10.4) |
| `theora goal revert <goal>` | 착륙한 Goal의 되돌림 Goal을 등록하고 시작 요청 (§10.3) |
| `theora goal issue <goal>` | issue 사본이 있으면 번호 출력, 없으면 생성 (§10.3) |
| `theora compare add <plan.json>` | 원 Task의 병합 attempt base에서 arm별 비교 Goal 등록 (§10.7) |
| `theora run [--start]` | 프로젝트 설정 없이 홈에서 foreground 감독 부모를 켬. 등록 프로젝트를 모두 들이며 냉기동은 선택·자동시작을 비우고 대기. `--start`는 초기화 뒤 처음 들인 프로젝트 전체 시작 (§15) |
| `theora start [<goal>[/<task>]]` | 요청 시점 프로젝트 전체/Goal/Task와 필요한 미완료 선행 선택 (§4) |
| `theora stop [<goal>[/<task>]]` | 명시 범위만 선택 해제·즉시 중단 요청. 프로젝트 전체는 자동시작도 OFF (§4) |
| `theora goal start <goal>`, `theora goal stop <goal>` | 일반 Goal은 위 명령의 Goal 범위. 비교 Goal은 전용 시작/종료로, 종료는 실행 중 arm을 paused로 (§4) |
| `theora status [goal] [--all]` | 실행 의도·엔진 상태·Goal/Task 표·MAESTRO (§10.5) |
| `theora log <goal>/<task> [--attempt n] [--run <id>] [--raw]` | 시간순 events. run id는 `runs.id` 정수, 각 run 머리는 id와 표시 라벨(§4). `--raw`는 저장 JSON 원문 (§10.6) |
| `theora events compact [--project <path>]` | model_request를 run 단위로 검증·참조 형식 변환 후 VACUUM (§10.6) |
| `theora task retry <goal>/<task>` | blocked → ready, 의존이 남으면 pending. attempt는 0부터 (§4) |
| `theora task answer <goal>/<task> <text>` | needs_input blocked → ready, attempt 유지. 다음 packet에 답 전달 (§4·§7) |
| `theora task tell <goal>/<task> <text>` | 최신 run에 사람의 operator_message note. 활성 Task 입력은 다음 구현 본 요청에 전달하며 첫 run 전에도 저장. 상태 전이·진행 중 attempt 중단 없음 (§5.3·§7.2·§12) |
| `theora task grant <goal>/<task> <reason>` | line·예산 blocked Task에 사람의 승인 기록. 코드 규모 및 implement 예산 규칙은 §3 |
| `theora usage [goal]` | Goal별 또는 지정 Goal의 Task별 토큰 집계. run 없는 예약 Goal은 제외 (§5) |
| `theora retro metrics [--since 7d\|36h] [--json]` | store 운영 지표와 현재 작업 트리의 중복 코드 지표. 이름순 이름·값·근거 run 표 또는 JSON (§12) |
| `theora retro attempts [--since 7d\|36h] [--json]` | 실행 단위 attempt 장부 (§10.7) |
| `theora window` | Windows에서 WebView2 자체 콘솔 창 열기·기존 창 전면 전환. UI·엔진은 시작하지 않으며 인자·플래그는 받지 않음 |
| `theora ui` | `127.0.0.1:7470`의 공유 콘솔. 엔진과 별개 프로세스, Ctrl+C로 종료 (§15·§18·§19) |
| `theora ui stop` | HTTP 종료 요청과 제한된 pid 종료 경로 (§15) |
| `theora gate [--all]` | 현재 tree의 gate 실행. exit 0은 그 정의의 검사 통과이며, 정의가 없으면 검사 없음. 상세는 [§6](06-gate.md) |
| `theora uicheck [--out <dir>] [--browser <exe>] [--calibrate]` | 현재 tree의 콘솔을 fixture로 띄워 headless 브라우저 캡처를 Jev 질문으로 판정. Jev·브라우저 불가는 SKIPPED exit 0 (§14.2) |
| `theora uicheck --serve <port>` | 홈을 격리한 fixture 콘솔을 `127.0.0.1:<port>`에 띄워 종료 신호까지 유지. 브라우저·판정 요청 없이 동작하며 다른 플래그와 함께 쓰거나 포트가 1–65535 밖이면 exit 2 (§14.2) |
| `theora version` | 버전과 실행 프로세스의 링크 revision(없으면 내장 VCS revision) 출력 |

CLI 실행 제어는 `/execution`과 같은 출처·명령 세대·기동·wake 경계를 쓰고 목표 프로젝트가 홈 엔진에 맡겨졌는지 확인한다. 필요하면 홈의 지원 부모를 대기 상태로 띄워 등록 프로젝트를 들인 뒤 목표 프로젝트에 의도를 저장한다. stdout은 `시작 요청: … · 명령 세대 <n>` 또는 `종료 요청 (중단·정리 확인 중): … · 명령 세대 <n>`이다. 저장 뒤 wake가 실패해도 저장된 의도는 되돌리지 않으며 오류의 `accepted`·`generation`이 이를 구별한다 (`cmd/theora/run_control.go`의 `executionCommand`, `console_execution.go`의 `execute`).

**표시 번호.** 프로젝트 DB별 Goal·Task 번호는 1부터 세고 0을 채우지 않는다. 사람에게 보이는 Goal 번호는 등록 목록의 프로젝트 접두를 써서 `<접두>-<n>`(예: `IT-5`), Task 번호는 `T-<n>`이다. 프로젝트 경로는 `sameProjectPath`로 비교하며 CLI는 명령마다 목록을 읽어 접두 변경을 반영한다. 목록 파일이 없거나 정상으로 읽은 목록에 그 경로가 없으면 접두는 `G`로 확정된다. 목록 읽기 실패에서는 표시만 `G`로 하고, 표시 때문에 명령을 실패시키지 않는다. Task 번호열은 Goal마다 다시 시작하지 않는다. 번호와 제목을 함께 쓰면 `T-45 | <제목>`이고 slug는 저장 키·경로·로그 라벨에 남는다. `AddGoal`은 Goal 번호와 JSON 순서의 Task 번호를 같은 트랜잭션에서 부여한다. 예약 Goal 셋(designer·retro·lanes)은 open 뒤 `seq IS NULL` 채우기로 번호를 받아 새 DB의 사람 첫 Goal 번호는 4다. briefer 예약 행은 새로 만들지 않으며 기존 DB의 예약 행·이력·번호를 지우거나 다시 매기지 않는다. 착륙 확인의 `theora-check/check`는 첫 확인 run을 열 때만 Goal·Task·run을 한 트랜잭션으로 만들며 그때 다음 Goal·Task 번호를 받는다. 다시 확인할 때는 같은 예약 행을 쓴다. close·retry·update는 번호를 바꾸지 않는다 (`core/store/seq.go`, `store.go`, `cmd/theora/seq.go`).

`status`·`usage`·`goal show`·`goal close`·`goal revert`·`goal issue`·`goal start/stop`와 콘솔 `/status`·`/usage` 텍스트의 Goal 인자는 그 출처 프로젝트의 접두 번호를 대소문자 무시로 받는다. 정확히 일치하는 slug가 먼저이며 목록 읽기 실패와 무관하게 쓸 수 있다. 그 뒤 `^[A-Za-z]{1,3}-[1-9][0-9]*$` 모양을 번호로 판정한다. 목록을 읽지 못했으면 표시용 `G`로 판정하지 않고, Goal 선택·효과 전에 `Goal 번호 접두를 확인하지 못했다: <읽기 오류> (slug로 지정하거나 ~/.theora/projects.json을 고친다)`와 exit 1로 끝낸다. 확인된 자기 접두의 없는 번호는 `unknown goal <접두>-<n>`, 다른 등록 프로젝트의 접두는 그 프로젝트 이름과 `--project` 안내, 그 밖의 접두는 `unknown goal <입력> (이 프로젝트의 Goal 번호는 <접두>-<n>)`과 exit 2다. 그 밖의 입력은 slug로 넘긴다. `G-<n>`은 자기 접두가 `G`로 확정된 경우에만 번호이며 다른 접두 프로젝트에서 대신 받지 않는다. 번호 인자 오류는 상태를 바꾸지 않는다.

`log`·`task` 명령의 Task 인자는 `T-<n>`을 대소문자 무시로 받고 없는 번호는 `unknown task T-<n>`과 exit 2다. `start/stop` 범위 인자는 소문자 slug `goal[/task]`다. 표시 번호를 JSON id나 deps로 치환하지 않는다 (`cmd/theora/seq.go`, `main.go`의 `controlTarget` 검사).

`goal revert`는 Goal 인자 하나를 받아 되돌림 Goal을 등록한 뒤 같은 프로세스에서 `start <새 Goal id>`와 같은 실행 요청을 보낸다. 성공 출력은 새 Goal 번호이며 실행 완료가 아닌 등록·시작 요청 결과다. 등록 전 검증 거부는 상태를 바꾸지 않고 exit 2다. 등록 뒤 시작 요청이 실패하면 등록은 유지하고 새 Goal 번호와 오류를 함께 알린다. 접수된 실행 의도도 후속 wake 오류만으로 되돌리지 않는다.

### 10.2 프로젝트 목록과 추가

목록은 `config.HomeDir()`가 정한 홈의 `projects.json`(`~/.theora/projects.json`)에 둔 최상위 JSON 배열 `[{name,path,added_at,prefix}, …]`이며 `added_at`은 RFC3339다. 브랜치는 저장하지 않는다: 그 프로젝트 설정의 `project.branch`가 정본이므로 목록 사본과 설정이 어긋날 수 없다. 이름은 비어 있지 않고 목록 안에서 대소문자를 무시해 유일하며 경로는 하나의 정규화 값만 갖는다: 존재하는 디렉터리는 실제 경로(링크 해소)이고, 없는 경로를 추가하면 디렉터리를 만든 뒤 실제 경로를 다시 구해 그 값을 저장한다. 모르는 키는 버리고 `name`이 없는 항목은 형식 오류다.

`projectRegistryRead`는 첫 비공백 글자가 `[`면 배열, `{`면 `{projects:[…]}` 객체를 읽으며 그 밖은 형식 오류다. 내부 값은 `projectRegistry{Projects}`다. 목록 순서대로 접두가 없거나 형식에 맞지 않거나 앞 항목과 겹친 항목을 아래 규칙으로 채우되 파일은 쓰지 않는다. 쓰기는 `projects.json.lock`(O_EXCL, 즉시 실패)을 얻어 채운 목록 읽기 → 변경 적용 → 새 항목도 접두 채우기 → 배열 저장을 하며 잠금 오류는 잠금 파일 경로를 담는다. 잠금 안에서는 git·프로젝트 파일 생성·네트워크를 하지 않는다. 쓰기가 끝나면 `projects` 신호와 홈 엔진 endpoint의 wake를 보낸다. UI가 없어도 등록·제거·경로 변경이 실행 중 호스트에 바로 닿으며, 목록은 어느 프로젝트의 것도 아니므로 신호가 이름하는 경로와 무관하게 콘솔이 전달한다 (§18). `project list`에서 목록이 없으면 `추가된 프로젝트 없음`과 exit 0이다.

**Goal 접두.** 형식은 `^[A-Z]{1,3}$`이며 Task 접두 `T`와 다른 항목이 가진 값은 쓸 수 없다. 이름에서 ASCII 영문자가 이어진 구간을 단어로 보고, 모든 ASCII 영문자를 대문자로 순서대로 모은 문자열을 L이라 한다. 기본값은 단어가 둘 이상이면 앞 세 단어까지의 첫 글자(`igor-theora` → `IT`), 하나면 앞 두 글자(`theora` → `TH`, 한 글자는 그대로), 없으면 `P`다. 다음 후보 중 처음 쓸 수 있는 값을 택한다.
1. 기본값.
2. 기본값이 세 글자 미만이면 기본값 뒤에 L의 글자를 앞에서부터 하나씩 붙인 값, 세 글자면 기본값 앞 두 글자 뒤에 L의 글자를 하나씩 붙인 값. `IT`가 쓰였으면 `igor-test`는 `ITI`, `t`는 `TT`다.
3. `AA`…`ZZ`, 다음 `AAA`…`ZZZ`의 사전순.

유효하고 앞 항목과 겹치지 않는 저장 접두는 그대로 쓴다. 같은 목록은 읽을 때마다 같은 값을 내고, 첫 쓰기에 모든 접두가 저장된다. 저장 뒤 이름 변경·제거·재정렬로 남은 접두를 다시 정하지 않는다. 사람이 겹치는 값을 쓴 경우 뒤 항목을 다시 채우고 다음 쓰기에 저장한다. 등록되지 않은 시작 프로젝트와 목록 읽기 실패에서 콘솔 출처의 접두는 `G`이며, 읽기 실패는 출처 오류로도 남긴다.

접두 수정은 CLI 명령을 더하지 않고 콘솔 `POST /project/prefix`의 `projectPrefixSet(name,prefix,out)`으로 한다. 앞뒤 공백 제거·대문자 변환 뒤 형식 위반 또는 `T`는 `errProjectInvalid`, 다른 항목과 중복은 그 이름을 담은 `errProjectExists`, 없는 이름은 `errProjectUnknown`으로 쓰기 전에 거절한다. 모두 exit 2로 분류되며 콘솔에서는 400이다. 한 목록 잠금 아래 바꾸며 사용 중에도 되고, 성공 출력은 `접두: <이전> → <새 값>`이다. 검증 실패·잠금 경합 때 파일은 그대로다.

**판본 전환.** 배열은 `{projects}` 구조체로 풀리지 않으므로 그 구조체만 읽는 프로세스는 읽기 오류에서 멈추고 새 접두를 지우는 쓰기를 하지 못한다. 새 판본의 읽기만으로 파일은 바뀌지 않고 첫 목록 쓰기(추가·제거·이름·경로·접두 수정)가 배열을 저장한다. 그 전에는 객체만 쓰는 프로세스도 쓸 수 있고 저장 접두가 없는 항목은 읽을 때 정해진다. 배열 저장 뒤 교체되지 않은 콘솔은 출처 오류를, CLI는 읽기 오류와 exit 1을 보이며 파일을 쓰지 않는다. 엔진은 새 바이너리를 빌드하고 UI는 §15.6의 자동 교체를 따르며 엔진 자식 자체는 목록을 쓰지 않는다. 사람이 쓰는 CLI는 다시 빌드하고, 남은 UI는 `POST /ui/restart`로 교체한다. `/api/projects`의 `prefix`와 `project list`의 접두 칸으로 지원 판본을 확인한다.

`project add`는 “있으면 두고 없으면 만든다”는 한 절차다. 이름을 생략하면 디렉터리 마지막 이름을 쓴다. 경로는 절대 경로로 정규화하고, 목록에 같은 이름이나 같은 경로가 있으면 파일·설정을 만들기 전에 exit 1이다. 검증은 쓰기·네트워크 없이 판정(`projectPlan`)과 적용으로 나뉘므로 계획을 두 번 세워도 파일이 바뀌지 않는다. 검증 실패는 모아서 출력하고 exit 2이며 없는 경로를 만들지 않는다.

통합 브랜치는 `--branch <이름>`으로 고르고 `--new-branch`면 현재 HEAD에서 새로 만든다. 입력을 생략하면 설정의 `project.branch` → 현재 HEAD 브랜치 → 저장소가 없으면 `main` 순서다. main·master로 제한하지 않는다. 기존 브랜치는 로컬에 있어야 하고 새 이름은 `git check-ref-format --branch`를 통과한 그대로의 이름이며 미존재여야 한다. 새 표시만 있거나 clone과 브랜치 입력을 함께 쓰면 exit 2다. 저장소가 없으면 고른 이름으로 `git init -b <이름>`이며 clone은 받아 온 기본 브랜치를 쓴다. detached HEAD는 브랜치를 고르면 등록할 수 있고 고르지 않으면 exit 2다.

기존 저장소는 입력을 검증하고 HEAD와 다르면 `git switch <이름>`, 새 브랜치면 `git switch -c <이름>`을 먼저 한다. 그 checkout에서 파일·링크·dirty 검사와 `projectPlan` 전체를 다시 만들어야 선택한 브랜치의 파일 상태로 추가할 수 있다. 전환 자체가 거부되면 Git 원인 오류를 알리고 파일·commit·설정·DB·목록을 쓰지 않는다. 재검사가 실패하면 원래 브랜치로 `git switch`, 원래가 detached면 원래 commit으로 `git switch --detach`한 뒤 이번에 만든 브랜치만 `git branch -d`한다. 되돌림도 거부되면 원래 HEAD와 현재 브랜치 및 되돌림 오류를 함께 알린다. 이 실패 경계에서도 추가 파일은 쓰지 않는다. 재검사가 성공한 뒤에는 아래의 파일·commit·원격 게시·설정·DB·목록 절차를 따른다. 있는 설정을 읽지 못하거나 `project.branch`가 비었으면 설정 부재로 보지 않고 쓰기 전에 exit 2다. 그런 프로젝트는 등록을 성공으로 보고해도 실행할 수 없기 때문이다.

`--clone <주소>`는 git이 없는 경로를 저장소 주소에서 시작한다. 주소는 `https://`·`ssh://`·`git@host:path`·로컬 절대 경로만 받고, `-`·`+`로 시작하면 git 실행 전에 exit 2다. 이미 `.git`이 있거나 비어 있지 않은 디렉터리도 clone을 부르기 전에 exit 2다. 받아 온 디렉터리는 지우지 않으며, clone 뒤 어느 단계가 실패해도(목록 쓰기와 `project path`의 마지막 사용 중 재검사 포함) 그 경로를 출력에 적는다. exit 코드는 실패 종류를 따른다: 검증(브랜치·dirty)·head 비교 불일치는 exit 2, 게시 거부를 포함한 실행 실패는 exit 1이다. clone 실행·오류 분류는 §9.1의 경계를 쓴다.

디렉터리·primary non-bare 저장소·toplevel 일치·통합 worktree 경로 200자 이하를 검증하며, 발견된 상위 저장소의 하위 디렉터리를 새 저장소로 취급하지 않는다. 저장소가 없어도 설정이 있으면 clone 주소가 없으므로 init 뒤 목록에 오르고, 다른 이름을 명시하지 않으면 설정은 그대로 둔다.

`.gitignore`는 줄 끝 CR을 뗀 뒤 끝 ASCII 공백을 떼어 `.theora/` 또는 `/.theora/`와 정확히 일치하는 줄이 없을 때만 `.theora/`를 더한다. 앞 공백·탭과 escape된 끝 공백은 일치하지 않는다. 기존 gate 파일은 두고, 없으면 표지에 따라 §6의 초안을 생성한다. 표지가 없으면 gate 파일을 만들지 않고 검사 정의를 직접 commit하라는 안내와 형식 링크를 출력한다. 대상 파일(`.gitignore`·`theora.gate.json`)과 상태 경로(`.theora`·`.theora/config`·`.theora/tmp`·`.theora/data`·`.theora/data/core.sqlite3`)의 링크는 쓰기 전에 거부한다. DB 경로도 같은 검사의 대상이므로 `.theora/data`가 밖을 가리키는 프로젝트는 등록되지 않고 바깥 디렉터리도 바뀌지 않는다.

사용자 변경을 초기 commit에 섞지 않도록 `.gitignore`·`theora.gate.json`에 추적 변경 또는 새 staged 파일이 있으면 파일·설정 생성 전에 exit 2다. 추적되지 않은 기존 파일은 허용한다. `.theora/tmp`의 임시 index에 head tree(없으면 empty)를 읽고 대상 파일만 더하여 `commit-tree`로 만든다. 메시지는 `Theora project add`, identity는 `Theora <theora@local>`, 게시 명령은 `update-ref --no-deref refs/heads/<branch> <new> <old>` CAS다. 거부되면 exit 1이다. 게시 뒤 그 브랜치가 checkout돼 있으면 대상 파일의 index 항목만 `reset -q -- <files>`로 맞춘다. 다른 stage·작업 변경은 유지한다. unborn이면 `.gitignore`를 고치지 않아도 첫 commit을 만들며, 기존 head에 쓸 파일이 없으면 `commit: none`이다.

**프로젝트 추가·경로 변경은 원격 판정과 프로젝트 파일 쓰기 전에 `InspectProject`로 연 저장소를 같은 `ensureUpstream`에 넘긴다.** 원격 키가 없으면 §9.1의 로컬 bare origin을 먼저 준비한다. 원격 키가 있으면 remote·merge를 쓰지 않고 upstream 완전성만 확인한다. 첫 호출이 오류면 프로젝트 파일·설정·목록을 쓰지 않고 exit 1이다. false면 add commit 뒤 한 번 더 호출한다. unborn 저장소는 이때 첫 commit을 `theora-local/<branch>`에 올리고 upstream을 완성한다. 사용자의 원격 설정이 여전히 불완전하면 add는 성공하되 끝에 `upstream이 완전하지 않아 엔진이 참가하지 못한다: git branch --set-upstream-to=<remote>/<b> <b>` 안내 한 줄을 출력한다. 두 번째 호출 오류는 내용을 출력하고 exit 1이다.

**원격이 있는 프로젝트는 add가 끝나면 원격 브랜치가 add의 commit을 담는다.** add가 commit을 만들 때(`commit: none`이 아닐 때) 로컬 branch head가 원격 추적 head와 같아야 한다. 원격 유무는 설정이 아니라 그 branch의 remote 설정(`branch.<b>.remote`)으로 보고, 이미 있던 저장소는 비교 전에 그 원격의 설정된 refspec으로 `fetch`한다. 아직 없는 원격 branch를 이름으로 요청하지 않으므로 빈 원격도 fetch를 마친 뒤 추적 ref 없음으로 비교한다. 방금 clone한 저장소는 받아 오지 않으며, 로컬이 unborn이고 추적 ref가 없는 것도 같은 상태로 본다. 다르면 프로젝트 파일·설정·목록을 쓰지 않고 exit 2다("원격과 맞춘 뒤 다시 실행"). 특히 로컬 origin의 첫 head인 `refs/theora/<branch>`가 로컬 main보다 앞서면 `git merge --ff-only theora-local/<b>`로 맞춘 뒤 다시 실행한다. 이미 준비한 origin은 그대로 남는다. 같으면 위 commit을 `PushCommit`으로 non-force 게시하고, 성공한 뒤에 로컬 CAS와 index 맞추기를 한다. 게시가 거부되면 exit 1이며 설정·목록은 쓰지 않는다. 사용자가 정한 빈 원격이면 이 게시가 원격 branch를 처음 만들되 remote·merge 설정은 바꾸지 않는다. 쓸 파일이 없으면 게시도 없으므로 비교·fetch·push를 하지 않고, 로컬이 뒤처져 있어도 목록에 오른다. unborn 저장소는 로컬 CAS로 첫 commit을 만든 뒤 위의 두 번째 `ensureUpstream`으로 게시한다. 로컬 head와 origin의 첫 head T가 같으면 add commit A는 T를 부모로 하여 upstream에 게시된다.

프로젝트 설정은 없을 때 `project` 블록의 `branch`만 써서 만든다. 기존 설정과 다른 브랜치를 골랐으면 저장된 `project` 객체의 다른 아는 필드 값과 생략 여부를 유지하고 `project.branch`만 고른 이름으로 저장한다. 로드 때 채운 기본 계약 경로는 쓰지 않으므로 생략된 계약은 다음 판본의 기본 계약을 계속 따른다 ([§11](11-config.md)). 새 프로젝트의 `role_contracts`·`harness_contract`는 생략하여 판본이 바뀌면 그 판본의 기본 계약을 읽고, 이미 키가 있는 기존 설정은 그대로 둔다. 실행 위치에 관계없이 같은 형식이며 일반 설정·`project.settings`는 쓰지 않는다. 홈 설정 `~/.theora/config/theora.json`이 없어도 만들지 않고 기본값으로 읽으며 첫 설정 저장이 파일을 만든다. 프로젝트 경로는 설정 파일에 쓰지 않으며 그 위치가 정본이다. 등록 끝에 프로젝트 DB(`.theora/data/core.sqlite3`)를 열어 만들고 migration을 마치며, DB를 만들지 못하면 목록은 바뀌지 않고 exit 1이다. 목록 잠금 경합·홈 조회·쓰기 실패는 WARN만 내고 add는 성공한다. 콘솔 응답의 `warn` 필드는 이 목록 기록 경고를 나타내며 출력 문장의 언어와 무관하다. 콘솔은 이 필드로 경고 토스트를 판정하고 사용자가 닫을 때까지 남긴다. 등록을 마친 프로젝트는 엔진을 한 번 띄우지 않고도 콘솔에서 읽힌다.

사용 중 판정은 CLI와 콘솔이 함께 그 프로젝트의 `.theora/runtime/ui.pid`만 본다. 홈 엔진이 맡은 프로젝트나 실행 중 Task는 제거·경로 변경을 막지 않으며, 엔진은 목록에서 빠진 프로젝트를 내보내는 중으로 표시하고 worker 합류·마지막 기록 뒤 Store를 닫는다 (§15.2). `project remove`는 목록에서만 빼고 디렉터리·`.theora/`·DB는 그대로 둔다. `project rename`은 목록 이름만 바꾸므로 사용 중에도 되며, 새 이름이 비면 목록을 쓰기 전에 exit 2다(이름 없는 항목은 읽기 형식 오류다). `project path`는 새 디렉터리에 추가 절차를 먼저 밟은 뒤 목록 잠금 안에서 경로만 바꾸며, 새 경로가 다른 이름으로 이미 등록돼 있거나 그 프로젝트에서 UI가 사용 중이면 exit 2이고 절차가 실패하면 목록은 그대로다. 사용 중 조건은 절차 전과 목록 잠금 안에서 두 번 보므로, 절차 중에 그 프로젝트의 콘솔이 뜬 경우에도 목록이 바뀌지 않는다. 이름·경로 중복과 없는 이름은 exit 2다.

add 요약은 쓴 파일 `+`, 둔 파일 `· … (kept)`, `gate: 초안|없음`, `git: initialized|cloned|already a repo`, `commit: <12자>|none`, `목록: 기록됨|WARN …` 순서다. 끝에 `.theora/AGENTS.md`·`.theora/roles/<role>/agent.md`의 프로젝트 계약 안내를 출력하되 계약 파일을 복사하지 않는다. 계약 탐색 규칙은 [§7](07-agent.md)이다. (`core/gitops/repo.go`의 `InspectProject`, `PhysicalPath`, `CheckProjectWorktreePath`, `core/gitops/clone.go`의 `CloneBoundary`·`Clone`, `core/gitops/push.go`의 `Remote`·`TrackingHead`·`PushCommit`, `cmd/theora/project.go`, `cmd/theora/project_registry.go`, `cmd/theora/command_git.go`)

### 10.3 Goal 입력과 등록

```json
{
  "id": "sample", "title": "결과를 말하는 짧은 제목", "summary": "제목 밖의 범위 설명",
  "spec": "Markdown 본문", "design": "Markdown 설계",
  "tasks": [
    {"id": "first", "title": "첫 작업", "spec": "작업 명세", "deps": [],
     "touches": ["core/graph/"], "allowed": ["core/graph/"],
     "brief": {"why": "필요한 이유", "what": "바꾸는 동작", "how": "구현 방법"}},
    {"id": "second", "title": "다음 작업", "spec": "작업 명세", "deps": ["first"],
     "touches": ["core/graph/"]}
  ]
}
```

`core/graph/spec.go`의 `ParseGoalSpec`은 UTF-8 JSON object 하나만 받고 알 수 없는 키·중복 키를 거부한다. id는 1–40자 소문자 영문·숫자·하이픈 slug(첫 자리에 하이픈 불가), 중복 Task id·자기 의존·중복 edge·사이클은 거부한다. Goal title은 1–40 rune, Task title은 1–200 rune, spec은 각각 1–64 KiB다. 제목은 결과 한 구절로, 범위 나열은 summary에 둔다. summary는 선택 문자열로 0–200 rune·줄바꿈 없음, design은 선택 Markdown 문자열로 최대 256 KiB이며 기본은 빈 문자열이다.

`defect_of`는 선택 문자열이며 빈 문자열 또는 `<goal>/<task>` 형식이다. 양쪽 id는 위 slug 규칙을 따르고 형식 오류는 `defect_of`로 거부한다. graph는 형식만 검사하며 store는 등록·갱신 때 등록된 비예약 Goal의 done Task만 받고 그 밖은 `defect_of_unknown`으로 거부한다. 착륙한 Task의 약속이 main에서 성립하지 않는 결함 수정에만 적고 사양 변경이면 비운다 (§12.6).

`related_goals`는 책임·전환을 함께 확인할 같은 프로젝트의 기존 Goal id 배열이며 선택 필드다. 새 Goal에서 생략하면 빈 목록이다. null·배열 아닌 값·문자열 아닌 항목·잘못된 slug·중복·자기 참조는 사양 오류다. store의 등록·갱신 writer는 같은 transaction에서 대상 존재와 비예약 Goal임을 검사하며 없는 대상·예약 내부 Goal은 전체 rollback으로 거부한다. done·closed Goal도 참조할 수 있지만 대상의 사양·Task·실행 상태를 바꾸지 않는다. 이 목록은 deps나 자동 역방향 관계가 아니며 실행 순서·선택·우선순위·슬롯·완료 상태에 영향을 주지 않는다. 등록 JSON을 소비하는 기존 조율자 문맥의 Goal JSON 내보내기도 목록을 보존한다.

`deps`는 같은 Goal의 Task id 또는 등록된 다른 Goal의 `<goal>/<task>`다. 같은 Goal을 긴 표기로 쓰는 것은 `deps_format`으로 거부한다. 교차 선행이 없거나 예약 Goal을 가리키면 `missing_dependency`로 exit 2이며 부분 등록은 없다. 닫힌 Task를 선행으로 등록할 수 있지만 그 Task가 done이 되기 전까지 기다린다. 의존의 실행 의미는 §4다.

`touches`는 필수 1–50개 상대 경로(파일·디렉터리), `allowed`는 이름 접두인 권한 목록으로 선택 최대 100개다. touches는 경로 포함으로 잠그고 allowed는 파일 묶음을 이름 접두로 허용한다 (§4). 절대 경로·`..` 경로 요소는 허용하지 않는다. 비어 있지 않은 allowed는 모든 touches를 포함해야 하며 위반은 `touches_outside_allowed`다. 빈 allowed는 spec 산문으로 허용 범위를 판정한다. `brief`는 선택 object 또는 null이고, object면 why·what·how 셋 모두 1–400 rune·줄바꿈 없음이며 다른 키는 거부한다. 인라인 Markdown은 허용한다.

`checks`는 선택 Task 필드로 완료 조건 검사 argv 배열의 배열이다. 최대 8개이며 각 argv는 하나 이상의 비어 있지 않은 문자열을 가진다. 모든 argv의 문자열 UTF-8 바이트 합계는 4 KiB 이하여야 하고 문자열에 `{affected}` 자리표시자를 넣을 수 없다. 생략하거나 `[]`이면 검사가 없으며 null은 거부한다. argv 순서·인자 경계·문자열 값을 그대로 유지하고 store에는 JSON 원문을 저장한다. 실행은 §6에서 정하며 등록·갱신·조회는 명령을 실행하지 않는다.

`switch_on_merge`는 선택 Task bool 필드이며 생략은 false, null·숫자·문자열 등 다른 형식은 거부한다. 후속 Task가 이 Task의 엔진 동작이나 기본 계약을 써야 할 때만 true로 적는다. 소스 엔진은 Goal done 또는 표시한 Task 병합에서 빌드하고, 그 선행의 병합을 실행 바이너리가 포함할 때까지 후속을 시작하지 않는다 (§4·§15.4).

Task 둘 이상이고 `goal-review`가 없으면 마지막 리뷰 Task와 다른 모든 Task에 대한 의존을 덧붙인다 (§4). 등록은 store 트랜잭션 하나라 id 중복·검증 실패 때 일부만 남지 않는다. 성공 후 대상 엔진을 깨운다 (`core/store/tasks.go`, `core/graph/goal_review.go`, `cmd/theora/tasks.go`).

CLI `goal add`는 등록 성공 뒤 stderr에 `Goal <id> width: tasks <N> chain <L> start <W> review-deps <K>` 한 줄을 쓴다. N은 `goal-review`를 제외한 Task 수, L은 `goal-review`를 뺀 Goal 안 edge만으로 센 가장 긴 경로의 Task 수(일반 Task가 없으면 0), W는 교차 Goal 선행을 포함해 deps가 하나도 없는 일반 Task 수, K는 다른 Goal의 `goal-review`를 가리키는 edge 수다. N≥2이고 L=N이거나 K>0이면 `WARN ` 접두를 붙인다. 폭은 병렬성을 살펴볼 신호이며 등록을 거부하거나 선행을 바꾸는 판정이 아니다. 이 줄은 영문 고정 형식이며 등록 실패에는 쓰지 않는다. 공유 등록 경계가 아닌 CLI에서만 쓰므로 콘솔 `/goal/add` 응답의 `warning`과 `goal revert` 출력에는 폭 줄을 넣지 않는다.

issue는 사본이므로 등록을 막는 전제 조건이 아니다. hosting off면 시도·대기·경고 없이 issue 0으로 등록한다. hosting on일 때 생성은 12초 간격 최대 5회이며 모두 실패하면 나중에 `theora goal issue <goal>`로 만들라는 경고 뒤 등록한다. issue 생성 후 DB 등록 실패면 만든 issue를 닫는다. `goal issue`는 이미 있으면 번호만 출력하고, 없으면 완료되지 않은 Goal만 생성 후 `SetGoalIssueIfMissing`으로 0일 때만 기록한다. 저장 실패나 다른 명령이 먼저 기록한 경우 방금 만든 issue를 닫으며 성공 후 wake한다 (`cmd/theora/goal_issue.go`). 사본 갱신과 알림은 [§19](19-notify.md)다.

#### 착륙한 Goal 되돌리기

`goal revert`는 done Goal만 받는다. 대상 Task를 선행으로 삼는 다른 Goal이 모두 done 또는 closed여야 하며, 열린 의존 Goal이 있으면 등록 전에 거부한다. done 의존 Goal이 있으면 그 번호를 새 Goal spec에 경고로 남기되 자동으로 연쇄 되돌리지 않는다. 대상 Goal·Task의 상태·merged_commit·설계 파일은 바꾸지 않으며 대상 Goal은 done으로 남는다. 되돌림 기록은 `revert-<대상 Goal seq>`라는 새 Goal이고 같은 대상을 다시 요청하면 같은 id의 중복으로 거부한다. 되돌림 Goal을 되돌리면 원래 변경을 다시 넣는다.

대상 Task마다 공유 `engine.MergeRange`로 성공 merge run의 `new`가 `MergedCommit`과 일치하는 {H,N}을 찾고, §9의 `RevertCommit(H,N)`으로 R을 만든 뒤 `ChangedFiles(N,R)`이 비지 않은 Task만 고른다. merge run 없는 무수정 PASS Goal review, H..H 무변경 수정, `theora.budget.json`·`docs/design/` 보호 경로만 바꾼 Task는 빠지고 지적을 고쳐 실제 게시한 Goal review는 포함한다. 되돌릴 Task가 하나도 없으면 거부한다. N의 조상 관계로 최신 착륙부터 정렬하며 run id로 순서를 대신하지 않는다. 조상 관계로 줄 서지 않으면 오류다.

각 되돌림 Task id는 `t<대상 Task seq>`이고 `reverts`에는 `<대상 goal>/<대상 task>`를 저장한다. 가장 최신 착륙의 되돌림 Task에는 deps를 두지 않고 나머지는 바로 앞의 더 최신 되돌림 Task 하나에만 의존하는 사슬을 만든다. Task 둘 이상이면 일반 등록처럼 마지막 `goal-review`를 붙인다. touches는 `ChangedFiles(N,R)`을 `graph.GoalReviewPaths`로 접어 상한에 맞추며 allowed는 비운다. 범위는 경로 목록 대신 엔진이 만든 역방향 변경과 그 위의 충돌 해소를 리뷰하여 판정한다. Goal·Task 제목과 spec은 요청 시점의 현재 언어로 된 고정 문구이고 Task spec에는 대상 Task 번호·범위, 바꿀 것이 없으면 바로 submit하며 충돌 round에서는 되돌림과 뒤 main 변경의 의도를 함께 지키고 되돌림 밖의 변경을 더하지 않는다는 지침, 전체 검사는 gate가 한다는 안내를 넣는다. 생성한 Goal JSON을 `ParseGoalSpec`으로 검증한 뒤 내부 `reverts`를 넣어 일반 issue 등록 경계로 등록한다. 사람이 입력하는 Goal JSON·update patch·show 카드에는 `reverts`를 노출하지 않는다. gate·독립 리뷰·병합·충돌 처리는 일반 Task 경로를 사용한다 (§4·§9).

### 10.4 등록본 수정과 사람의 결정

`goal show <goal>`은 현재 저장 카드를 읽어 기존 Goal의 내용을 이어 고칠 수 있게 한다. 인자는 slug 또는 §10.1의 프로젝트 접두 번호 하나이고 플래그는 `--project`만 받는다. `config.Load` 뒤 `dispatch`가 `databaseWithCompare` 전에 분기하여 `<project>/.theora/data/core.sqlite3`를 기존 `store.OpenReadOnly`로만 연다. `databaseCommand`·`store.Open`을 거치지 않으므로 DB·디렉터리 생성, schema·run model 보충을 포함한 쓰기가 없고 엔진을 깨우지 않는다. 연결은 명령이 끝날 때 닫는다. DB가 없으면 exit 1, 읽기 schema를 지원하지 않으면 `ErrReadSchemaUnsupported`를 담은 오류와 exit 1이며 둘 다 stdout은 비고 파일·표는 만들지 않는다. `resolveGoalArg`로 해석한 id가 예약 Goal을 제외한 `Store.Goals` 목록에 없으면 `unknown goal <입력>`과 exit 2, 빈 stdout으로 끝난다. 번호 오류는 §10.1을 따른다.

출력은 `Store.GoalCard`가 읽기 전용 transaction 하나로 읽은 Goal·Task·edge의 같은 snapshot으로 만든 §10.3의 `ParseGoalSpec`을 통과하는 JSON object 하나이며 2칸 들여쓰기와 끝 줄바꿈을 쓴다. 다른 대화가 조회 중 Task와 의존을 함께 갱신해도 서로 다른 판본을 섞지 않는다. Goal 키 순서는 `id, title, summary, related_goals, spec, design, tasks`이며 `defect_of`는 값이 있을 때만 `summary` 바로 뒤에 출력한다. `related_goals`는 저장 순서 그대로 항상 배열로 출력하며 빈 목록도 `[]`로 내보내므로 생략과 혼동하지 않는다. Task는 표시 번호(seq) 순서이며 키 순서는 `id, title, spec, deps, touches`이고 값이 있을 때만 `allowed`, 비어 있지 않은 `checks`가 있으면 `allowed` 뒤에 `checks`, `switch_on_merge`가 true면 `checks` 뒤에 `switch_on_merge: true`, 저장된 brief가 있을 때만 `brief`를 원문 object로 더한다. deps는 그 Task가 받는 edge를 정렬하여 같은 Goal은 Task id, 다른 Goal은 `<goal>/<task>`로 쓴다. 자동 `goal-review`도 저장된 그대로 포함한다 (`cmd/theora/goal_show.go`).

어느 대화에서든 등록된 일반 Goal과 같은 id의 초안을 리뷰 PASS 뒤 등록하면 새 Goal 없이 그 Goal을 갱신한다. 빠진 Task와 생략한 `goal-review`는 남으며, `related_goals` 생략은 저장 목록 유지이고 명시 `[]`는 비움이다. 기존 Task의 deps가 비어 있으면 저장값을 유지하고 비어 있지 않은 deps 목록은 그 Task의 최종 목록이다. 아래 `goal update`와 같은 완료 Goal·done Task 변경·Goal review 시작 뒤 추가 및 design 변경 거부 규칙을 적용한다. `theora-` 접두 Goal은 초안으로 갱신할 수 없다. 등록한 대화의 초안만 Goal에 연결하고 다른 대화의 초안과 기록은 바꾸지 않는다. 다른 변경보다 먼저 PASS한 미등록 초안도 다시 저장·리뷰하지 않고 나중에 등록하면 그 값이 이기며 이미 등록한 같은 판본은 재등록할 수 없다 (§20.5·§20.6).

`goal update`는 바꿀 부분만 담은 patch `{id, goal?, add?, update?}` 하나를 받는다. `id`만 필수이며 모르는 키는 거부한다. `goal`에는 title·spec·summary·defect_of·related_goals·design 중 바꿀 필드만 적는다. `related_goals`를 생략하면 저장 목록을 유지하고 명시 `[]`는 비우며, 지정한 목록은 저장 순서대로 대체한다. 형식·대상 검증 실패는 다른 Goal·Task·선행 변경과 함께 전체 rollback한다. `update`에는 기존 Task의 id와 바꿀 필드(title·spec·brief·touches·allowed·checks·switch_on_merge)만 적고 선행은 `add_deps`로 더하고 `drop_deps`로 지운다. 두 필드는 §10.3의 deps와 같은 목록 형식을 쓰며 같은 항목이 양쪽에 있으면 `deps_format`으로 거부한다. 적지 않은 Task·필드·deps는 저장값을 유지하며 Task 삭제 수단은 없다. 값 규칙은 §10.3과 같고 summary·defect_of·design·brief·allowed·checks는 각각 빈 문자열·빈 문자열·빈 문자열·null·빈 배열·빈 배열이면 지운다. touches는 바꿀 때만 적으며 최종 touches·allowed의 포함 관계를 검사한다. store는 patch를 저장된 Goal·Task·edge와 합친 전체 정의로 기존 검증·쓰기를 수행한다. brief는 적지 않았거나 저장값과 같은 원문이면 저장된 바이트를 그대로 쓰고, patch에 적었으면 보낸 원문을 그대로 저장한다. checks도 생략한 갱신에서 저장 원문을 유지하며, 지정하면 보낸 JSON 원문을 저장한다. switch_on_merge도 생략하면 유지하고 false를 명시하면 표시를 끈다. 기록되는 Goal 갱신 `operator_action` note(`update_goal`)에는 새 값 `changed`와 실제로 달라진 필드의 이전 값 `before`가 있다. deps가 바뀐 Task는 추가만이든 삭제든 `before.task.deps`에 변경 전 전체 목록, `changed.task.deps`에 변경 뒤 최종 목록을 적는다.

`update`의 미등록 id는 `task_unregistered`, 저장값과 같은 값은 done Task에서도 변경 0이며 다른 값이면 `done_task_changed`다. 기존 Task의 선행 추가·삭제는 pending·blocked이고 goal-review가 아닐 때만 허용한다(`deps_changed`). 없는 edge 삭제도 `deps_changed`로 거부한다. 삭제 뒤에도 최종 그래프를 다시 검증하며 실패하면 다른 변경과 함께 전부 rollback한다. `add`는 §10.3의 Task 형식(title·spec·touches 필수)으로 새 Task를 더한다. 이미 등록된 id는 `task_exists`, Goal review run이 한 번이라도 시작됐으면 `review_started`로 거부한다. 같은 id가 add·update 안이나 둘 사이에서 반복되면 `task_duplicate`다. 새 Task의 deps는 기존·새 Task와 다른 Goal의 등록 Task를 가리킬 수 있으며 최종 그래프와 교차 선행 존재를 검사한다. 모든 Task가 done 또는 `closed: ` blocked인 완료 Goal은 `goal_completed`로, Goal review run 시작 뒤 design 변경도 거부한다. 오류 Path는 `$.add[j]…`·`$.update[j]…`처럼 patch 위치를 가리키며 patch에 없는 저장 Task(재계산된 goal-review 등)의 오류는 `$.tasks.<id>`다. 선행 위치도 최종 정의 기준이므로 `add_deps`는 최종 deps에서의 자리를, `add`의 deps는 보낸 자리를 가리키고, `cycle`은 순환에 포함된 patch 항목의 deps 위치를 가리킨다. 삭제 오류는 `$.update[j].drop_deps[i]`를 가리킨다.

새 Task가 더해질 때만 미완료 goal-review의 경로를 `GoalReviewPaths`로 다시 계산한다. patch의 goal-review touches·allowed 대신 나머지 Task의 최종 값(생략한 필드는 저장값)을 사용하고 새 Task → goal-review 의존을 더한다. goal-review가 없고 Task가 둘 이상이 되면 등록과 같은 방식으로 덧붙인다. done goal-review는 재계산하지 않는다. goal-review를 patch에 적지 않아도 저장된 edge는 유지한다. 자동 edge까지 합친 최종 그래프를 검사한다.

같은 트랜잭션에서 최종 edge를 쓴 뒤 모든 새 edge(자동 edge 포함)의 선행 쪽으로 저장된 deps를 교차 Goal까지 거꾸로 따라 의존하는 Task에 닿으면 `cycle`로 전체를 롤백한다. `missing_dependency` 등 다른 검증 실패도 DB를 바꾸지 않는다. 새 Task는 파일 순서대로 T 번호를 받고 `Updated <n> items`에 추가 수가 포함된다. touches 변경은 다음 tick의 병렬 판정부터 적용하지만 running Task를 멈추지 않는다. 진행 중 attempt packet은 시작 때의 값이며 다음 packet 생성부터 등록본을 읽는다. 구현 근거는 `core/store/goal_update.go`, `goal_land.go`, `goal_review.go`다.

실패 판단의 분할 소비는 공개 `goal update`의 제한을 완화하는 명령이 아니다. 저장된 유효 split 선택의 전용 writer만 원 Task의 결과·완료 checks·기존 선행을 보존하면서 통합 의무와 작은 선행을 더하고, 자동 goal-review·교차 사이클·자식 선택·pending 전이·적용 기록을 한 transaction에 저장한다. 비교·done 변경·최종 검토 시작 뒤 추가와 현재성 경합은 모두 거부한다. 저장 선택 소비는 준비되지만 소모 실패의 자동 분할은 비활성이다 (§4.2·§5.3).

CLI의 close·update 완료 문구와 콘솔의 close 완료 문구는 현재 언어로 표시하고, 기본 `ko`에서는 기존 영문 출력을 유지한다. Task 동작에서 반환한 오류는 CLI와 콘솔이 공유하는 명령 경계에서 원문 메시지 id로 번역하고 `Unwrap`으로 원인 오류를 유지한다. 준비 비트가 0일 때 run 없는 Task의 tell 거부(`store.ErrTellNotStarted`)는 CLI exit 1·콘솔 HTTP 409이며, 빈 tell·answer 입력(`store.ErrTellEmpty`·`store.ErrAnswerEmpty`)은 CLI exit 2·콘솔 HTTP 400으로 언어와 관계없이 유지한다.

`goal close`는 running Task가 있으면 거부한다. 나머지 미완료 Task(pending·ready·blocked·paused)를 attempt 유지한 blocked, reason `closed: <reason>`으로 바꾸고 done은 둔다. 닫힌 Task는 `task retry`로 다시 열 수 있다. `task tell`은 빈 text를 거부하며 running을 포함한 모든 상태에서 최신 run에 지시를 기록한다. `task_inputs_active=0`일 때 run 없는 Task는 거부하고, 1이면 첫 run 전에도 Task 입력 큐에 저장한다. 활성 입력은 다음 구현 본 요청에 id 순으로 한 번 추가하며 paused·gate·review·merge 중에는 다음 구현까지 보관한다. done·closed나 실행 선택을 tell로 다시 열지 않고 수정 round를 강제하지 않는다. 조율자의 기존 blocked tell 경로는 유지한다. answer·retry·tell·grant·close·update는 각각 `store.Answer`·`Retry`·`Tell`·`GrantBudget`·`CloseGoal`·`UpdateGoal`을 `by="human"`으로 부른다. 의존 조회·전이·note 기록은 store 트랜잭션 안에서 처리한다 (§5·§12).

일반 Goal의 `goal start/stop`은 §10.1의 실행 요청 출력을 쓴다. 비교 Goal은 §10.1의 프로젝트 접두로 `<접두>-<seq> <goal> started|stopped`이며 같은 상태에도 exit 0, `ErrGoalUnknown`·`ErrGoalFinished`는 exit 2다 (`cmd/theora/goal_stop.go`).

### 10.5 status

`status`와 UI 텍스트 `/status`는 첫 줄에 실행 의도, 둘째 줄에 엔진 상태를 쓰고 기본으로 끝나지 않은 Goal의 표만 보인다. DB와 무관하게 첫 줄은 `실행 선택: generation=<n> auto_start=<bool> · running <n> · paused <n> · waiting <n> · stopping <n> · unselected <n>`이며 실행 자료가 없는 행은 집계하지 않는다. Task의 STATUS 칸도 저장 lifecycle에 선택·활동 상태와 `selected`·`active`·`gen=<Task 명령 세대>/<전체 세대>`를 함께 보인다 (`cmd/theora/console_execution_view.go`). 지정 Goal은 완료돼도 표시하고 `--all`은 전체다. 표 열은 `NO ID STATUS ATTEMPT STAGE BLOCKED_REASON MERGED_COMMIT`이며 번호는 §10.1의 프로젝트 접두 Goal 번호와 `T-<n>` 표기, ID는 slug다. pending 사유는 done 아닌 선행만 `waits <선행>[, …]`으로 적고 교차 선행은 `<goal>/<task>`다. 사유의 줄바꿈·탭은 공백으로 바꾸고 80 rune 초과는 79 rune+`…`, 빈 값은 `-`다. commit은 앞 12자이며 따옴표·말줄임을 붙이지 않는다. 표가 비면 `진행 중인 Goal 없음`, 숨긴 것이 있으면 `숨긴 Goal: done <n> · closed <m> (--all)`(0 항목 생략)을 쓴다 (`cmd/theora/output.go`).

엔진 줄은 `엔진: 켜짐 · 바이너리 <12자>` 또는 `엔진: 꺼짐 · 마지막 바이너리 <12자>`다. revision은 프로세스의 링크 값(없으면 내장 VCS 값)으로 기록하므로 같은 진입 경로의 파일이 교체돼도 실행 중인 부모·자식의 정체는 바뀌지 않는다. revision 없으면 `바이너리 기록 없음`이다. 바이너리와 부모 revision의 표시용 비교 저장소는 홈 `run.state.source_project`이며 그 소스 프로젝트 설정의 통합 head를 쓴다 (§9.4, 엔진의 판정 head와 같은 선택 규칙). 조회 대상·UI 시작 프로젝트로 소스를 다시 고르거나 대신 비교하지 않는다. 소스가 비어 있으면 비교를 생략하고, 소스 경로·설정·revision이 잘못됐거나 git 조회가 실패하면 기존 비교 오류 표시를 유지한다. 켜졌으면 이 소스의 통합 head와 비교해 ` = main`, ` · main보다 <n> commit 뒤, 빌드 대상 변경 있음|없음`, ` · main의 조상이 아님`을 붙인다. git 비교 실패는 `main 비교 실패: <한 줄 오류>`이며 비교 실패만으로 status를 실패시키지 않는다. 자동 재빌드의 판정 head와 같은 선택 규칙이지만 upstream을 조회마다 다시 읽는다 (§15.4). 엔진은 시작 때 정한 upstream을 재시작까지 유지하므로(§9.1) 실행 중 upstream 설정을 바꾸면 엔진이 다시 시작할 때까지 두 기준이 다를 수 있다. 재빌드 실패 head를 같은 자식이 다시 빌드하지 않으므로 이 줄은 재빌드·재시작을 단정하지 않는다. 부모 revision 이후 통합 head에서 `cmd/theora/parent*.go`(테스트 제외)가 바뀌었을 때만 `부모 <12자> 코드 바뀜 → run 재시작 필요`를 붙인다 (`cmd/theora/state.go`).

끝의 `MAESTRO` 절은 다음 내용을 쓰며 없으면 생략한다.
- `run.state`에서 binary_revision·parent·rebuild·writer_pid·null·빈 object/array를 제외한 항목 한 줄씩 (§15.6).
- Task별 최신 Maestro의 reply·escalate 첫 줄과, 최신 Maestro run의 마지막 event보다 뒤에 기록된 `limit reached`(events.seq 기준).

기본은 done·closed Task의 notice를 빼며 `--all`이면 포함한다. blocked이고 닫히지 않은 Task의 escalate는 `TaskHandedOver`일 때만 표시하고 answer는 항상 제외한다. running Task의 tell 답은 기본에도 남는다. 상세 사람 넘김 판정은 [§12](12-roles.md)다. `cmd/theora/output.go`의 `maestroOutput`이 store의 현재 notice를 읽고 `statusNotices`가 `TaskHandedOver`로 거른다. 저장된 상담 기록은 이력에서만 읽힌다.

### 10.6 로그와 events 변환

text log(UI `/log` 포함)의 model_request Instructions는 run마다 첫 요청만 전문, 뒤에는 `instructions: same as first request (<n> chars)`로 줄인다. Items는 직전 요청 뒤 추가된 항목만 보인다. `--raw`는 저장 event 원문이다. 요청 참조 형식의 조립은 §7을 따른다 (`cmd/theora/output.go`, `core/engine/conversation_events.go`).

`events compact`는 홈 `~/.theora/data/engine.lock`을 `codex.TryLockFile`로 기다리지 않고 잡는다. 얻지 못하면 대상 프로젝트의 등록 여부와 무관하게 `theora run이 실행 중이다`로 exit 1이며 DB를 열지 않는다. 얻으면 정비 전체 동안 쥐어 그 사이 엔진이 시작하지 못하게 한다. 잠금 파일이 남아 있다는 사실이나 pid로 실행 중을 판정하지 않는다. 각 run의 model_request를 참조 형식으로 만들고 모든 요청을 조립하여 원래 Items·Instructions·Tools와 일치할 때만 그 run의 payload 전부를 한 트랜잭션으로 바꾼다. seq·kind·at은 유지하고 이미 참조 형식이면 건너뛴다. 실패는 `run <id>: <사유>`를 stderr에 쓰고 그 run을 둔 채 다음 run을 처리한다. 끝에 VACUUM 후 변환·건너뜀·실패 run 수와 전후 파일 바이트를 출력한다(각각 WAL checkpoint 뒤 main DB 파일 크기). 실패 run 또는 실행 오류는 exit 1, 없으면 0, 인자 오류는 2다. 명령은 백업하지 않으므로 실행 전 백업은 운영자 몫이다 (`cmd/theora/events.go`, `core/store/events_compact.go`).

### 10.7 운영 지표와 비교 등록

`usage`의 Goal·Task 토큰은 모든 run 사용량을 포함한다. attempt 장부는 자식 stage implement인 lane의 사용량은 Implement에, 자식 stage review인 원인 판정의 사용량은 Review에 더한다. run·실패 수와 장부의 결과·시간은 자식 run 없이 계산하며, 비교 보고의 arm 비용도 lane·원인 판정 토큰을 포함한다. 심판 grade는 측정 비용이므로 usage에는 포함하지만 장부의 Implement·Review·Other와 arm 비용·결과·시간에는 넣지 않고 Grade로 따로 보인다.

`retro metrics`·`retro attempts`는 기본 최근 7일, 끝은 현재 시각이다. `--since`는 양의 기간(`7d`, `36h` 등)이며 잘못되면 설정 로드 전에 exit 2다. `--json`은 store 반환값 그대로에 `retro metrics`의 현재 트리 지표(`dup_groups`·`dup_lines`)를 더해 출력한다. 두 중복 지표는 `cfg.Project.Path`의 현재 작업 트리를 재는 값이라 `--since`와 무관하며 표와 JSON 양쪽에 들어간다 (`cmd/theora/retro.go`).

attempt 표는 `NO source arm attempt exec finished models rounds outcome findings rejected grade grade_blocking grade_lines grade(unc/cached/out) lanes cause_fixed cause_unresolved impl(unc/cached/out) review(unc/cached/out) impl_min review_min gate_min wall_min spec touches allowed deps` 열이다. NO는 §10.1의 프로젝트 접두로 `<접두>-<n>/T-<n>`, 모델은 쉼표로 잇고 unc는 input−cached다. grade는 심판 verdict, grade_blocking은 blocking 수, grade_lines는 base..candidate의 추가·삭제 줄 수 합이며 없는 판정·줄 수는 `–`다(측정한 0줄과 구분한다). lanes는 자식 implement run 수, cause_fixed는 원인 판정한 fixed 번호 수, cause_unresolved는 그중 미해결 수다. 행이 없으면 `해당 기간 attempt 없음`이다.

장부는 예약 Goal을 빼고 첫 run 시작이 기간 안인 실행을 시작순으로 돌려준다. grade run은 실행 경계·Outcome·시간·FirstRun·LastRun에 들지 않으며 심판 verdict·blocking 수·변경 줄 수와 심판 사용량만 별도 필드에 기록한다. 같은 Task·attempt에서 interrupted만 있던 구간을 제외하고 다음 prepare가 나오면 execution을 늘려 별도 행으로 나누므로 retry로 attempt 번호를 다시 써도 실행이 합쳐지지 않는다. finished는 마지막 실행이 현재 attempt이고 Task가 running·ready·pending일 때 거짓이다. 성공 merge 또는 pass Goal review는 merged, 비교의 마지막 성공 review는 passed, 그 밖에는 마지막 실패 종류·open·interrupted를 보인다. models는 implement에서 쓴 순서의 중복 없는 목록, rounds는 최대 implement round, findings는 review 지적 수 합, rejected는 review_rejected 수다. 토큰은 implement·review·나머지 stage로 합치고 시간은 implement/review/gate 합 및 처음 시작부터 가장 늦은 종료까지의 wall 분(소수 첫째 자리)이다. 열린 run은 조회 끝 시각까지 센다. spec rune 수·touches/allowed 수·deps 수는 과거 snapshot이 아닌 현재 Task 값이다 (`core/store/attempt_ledger.go`, 저장 규칙은 [§5](05-storage.md)).

비교 plan은 `{"id":"trial","grader":[{"provider":"claude","model":"claude-opus-5-5","effort":"high"}],"arms":{"a":{"implementer":[{"provider":"codex","model":"gpt-6.1-sol","effort":"high"}]},"b":{"implementer":[{"provider":"codex","model":"gpt-6.1-sol","effort":"high"}],"without":["delegate"]}},"tasks":["sample/first"]}` 형태다. arm은 필수 `implementer` 목록과 선택 `reviewer` 목록·`without`·`contracts` 객체다. 리뷰어 생략은 등록 시점 실행 설정의 리뷰어 사슬을 같은 창 검증과 `resolveRoleList`로 해석해 고정한다. 필수 grader도 같은 역할 목록 규칙을 따르며 모든 provider/model이 모든 arm의 구현·리뷰어 사슬과 달라야 한다. `without`은 agent의 구현자 tool 목록 중 submit을 뺀 이름의 중복 없는 목록이다. `contracts`는 프로젝트 루트 기준 상대 폴더이며 복사본 게시 규칙은 §12.1을 따른다. plan·arm 항목의 모르는 키는 거부한다. 모델 값의 실행 가능성은 §8을 따른다. id는 `[a-z0-9-]{1,24}`, arm 이름은 `[a-z0-9]{1,12}`, arm 둘 이상·각 역할 모델은 목록 배열, source Task 하나 이상이어야 한다. 같은 비교 id·예약 Goal·goal-review·비교 Task·성공 merge 없는 Task는 거부한다. 슬롯이 arm 수보다 적으면 `compare needs max_parallel_tasks >= <n>`으로 거부한다.

base는 source의 마지막 성공 merge와 같은 attempt에서 그 merge보다 앞선 마지막 round 1 implement의 base_commit이다. 각 arm Task는 `p<i>-<arm>`, 제목은 `[<arm>] <원 제목>`(200 rune 상한), 작업과 수용 조건인 spec·touches·allowed·brief·checks·reverts는 저장 원문 그대로, switch_on_merge는 저장 bool 그대로 복제하고, 식별·순서·실행 상태·compare는 새로 정하며 deps는 없다. 필드 분류 계약 테스트가 graph.Task의 모든 필드를 복제 또는 새 지정으로 분류하여 새 필드의 누락을 막는다. arm 사전순을 쌍마다 한 칸씩 돌려 seq를 부여한다. Goal id는 `theora-compare-<id>`, 제목은 `비교 <id>`, spec은 plan 원문이며 issue·자동 goal-review 없이 등록 후 wake한다. 출력은 §10.1의 프로젝트 접두로 `<접두>-<seq> theora-compare-<id>: <n>쌍 <m>Task 등록`이다. 비교의 admission·비병합 결과 처리는 §4다 (`cmd/theora/compare.go`).

일반 종료 코드는 0 성공, 1 실행 실패, 2 인자·설정·명세 오류다. 자식의 3은 부모에게 보내는 교체 요청이며 사용자 완료 코드가 아니다 (§15).
