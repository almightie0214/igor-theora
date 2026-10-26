# 콘솔을 브라우저 대신 자체 창으로 연다 (own-window)

인자 없는 `theora` 실행과 트레이의 `콘솔 열기`는 브라우저 앱 창 대신 WebView2로 만든 Theora 자체 창 하나를 연다. 그 창의 맨 위 줄에는 브라우저 버튼 없이 사이드바 여닫이, 머리줄, Theora가 그린 최소화·최대화·닫기 버튼만 놓인다.

## 0. 결과

**요청.**
- 사용자는 G-412 `titlebar-header`(제목 표시줄 자리에 머리줄을 올린다)가 착륙한 뒤 Brave에 설치한 앱 창을 보고, 맨 위 줄 오른쪽에 남은 브라우저 버튼 네 개(맨 위 줄 접기 `˅`, 확장 프로그램, Brave Shields, 메뉴)를 "이런 쓸데없는게 있어."라고 했다.
- 이 버튼들은 브라우저가 window-controls-overlay 창에 직접 그리므로 페이지에서 없앨 수 없다. 설명을 들은 뒤 사용자가 요청했다: "브라우저 설치 앱 대신 WebView2 자체 창으로 바꾸는 초안을 써줘. 앱으로 설치 버튼과 프로필 탐색은 지우는 방향으로."

**사람이 정한 것.**
- 콘솔은 브라우저에 설치한 앱이 아니라 Theora가 WebView2로 띄우는 자체 창에서 연다.
- `앱으로 설치` 버튼을 지운다. 브라우저 프로필에 설치된 앱을 찾는 코드(현재 프로필·앱 id·`--app-id` 실행)도 지운다.

**설계자가 정한 기본값.** 사용자가 바꾸라고 하면 고친다.
- 창 버튼 모양은 Windows 11 제목 줄을 따른다.
  - 머리줄 오른쪽 끝, 알림 다음에 최소화·최대화(최대화 중이면 이전 크기로 복원)·닫기를 둔다. 각 버튼은 폭 46, 높이는 머리줄 높이다.
  - 닫기는 hover 때 기존 위험 색 토큰으로 칠한다.
- 첫 창은 1280×800이다. 위치는 Windows 기본 위치에 맡기고, 크기와 위치는 기억하지 않는다.
- 창은 하나만 둔다. 이미 떠 있으면 새 창을 만들지 않고 그 창을 앞으로 가져온다.
- 콘솔 주소(`http://127.0.0.1:7470/`) 밖의 http·https 링크와 새 창 요청은 기본 브라우저로 연다.
- 트레이의 `종료`는 지금처럼 UI·엔진만 끈다. 창은 남아 연결 끊김 상태를 보인다.
- 브라우저 저장소에 있던 화면 설정은 새 창에서 한 번 기본값으로 시작한다. 테마 선택·직접 만든 테마·사이드바 접힘·작성 중 초안이 여기에 든다.

**결과(관찰할 수 있는 상태).**
1. Windows에서 인자 없는 `theora` 실행, 바탕화면·시작 메뉴 바로가기, 트레이의 `콘솔 열기`는 모두 `Theora` 이름과 Theora 아이콘을 가진 창 하나를 연다. 브라우저 창이나 탭은 열리지 않는다.
2. 그 창에는 Windows 제목 표시줄과 브라우저 버튼이 없다. 맨 위 줄에는 다음이 놓인다.
   - 왼쪽: 사이드바 여닫이 버튼
   - 가운데: 지금 머리줄 전체
   - 오른쪽 끝: 최소화·최대화(복원)·닫기 버튼
   - 폭이 모자라면 지금처럼 보조 도구가 `⋯`로 접힌다. 창 버튼과 여닫이는 접히지 않는다.
3. (Task 2 판본의 창과 화면이 함께 떠 있을 때) 머리줄과 사이드바 머리의 빈칸을 끌면 창이 옮겨진다. 끌어서 화면 가장자리에 붙이는 스냅도 된다.
   - 빈칸을 두 번 누르면 최대화·복원이 바뀐다.
   - 창의 네 변과 모서리를 끌면 크기가 바뀐다.
   - 최대화해도 머리줄이 화면 위로 잘리지 않는다.
4. 창 버튼을 누르면 최소화·최대화(복원)·닫기가 된다. 최대화 버튼의 아이콘과 이름은 창이 최대화돼 있으면 `이전 크기로 복원`으로 바뀐다. Win+↑ 같은 키로 바꿔도 같이 바뀐다.
5. 창이 떠 있는 동안 `theora`를 다시 실행하거나 트레이에서 열면, 새 창 없이 기존 창이 앞으로 온다. 최소화돼 있었으면 복원된다. Windows가 전면 전환을 막는 경우에는 작업 표시줄의 창 단추가 깜빡이는 것으로 대신한다(Windows의 `SetForegroundWindow` 규칙).
6. UI 재시작과 판본 교체(hot swap) 뒤에도 창은 닫히지 않고, 지금 브라우저 창처럼 다시 연결된다.
7. 콘솔 안의 바깥 링크(GitHub issue 등)는 기본 브라우저에서 열린다. 콘솔 화면 이동은 창 안에서 그대로 된다.
   - 창 안에서 provider 로그인을 누르면 미리 빈 창을 열지 않는다. 기존 대체 경로대로 알림에 `로그인 페이지 열기` 링크가 뜨고, 그 링크를 누르면 기본 브라우저에서 로그인 페이지가 열린다. 일반 브라우저 탭의 로그인은 지금처럼 새 탭을 먼저 연다.
8. 콘솔 머리줄에 `앱으로 설치` 버튼이 없다. 일반 브라우저 탭(`http://127.0.0.1:7470/`)과 폰 홈 화면 앱은 지금 배치 그대로이고 창 버튼도 없다.
9. WebView2 런타임이 없거나 맨 위 줄 끌기를 지원하지 않는 낡은 판본이면, 현재 언어의 안내 대화상자로 런타임 설치 주소를 알리고 exit 1로 끝난다. 이때 브라우저 창으로 대신 열지 않는다.

**확인 방법.**
- 리뷰 전(구현자, attempt worktree, 후보 gate의 `checks`):
  - `TestAppLaunch`: 실행기가 자기 홈 바이너리의 `window`를 띄우는지 확인한다.
  - `TestAppWindow`: 두 표를 확인한다.
    - 링크·새 창 판정 표
    - 콘솔 출처에서 온 창 명령만 받는 표
  - `TestTrayMenu`: 트레이 `콘솔 열기`가 기존 `openApp`을 부르는지 확인한다.
  - `TestRepositoryPolicy`: 새 직접 의존의 `webviewloader` 패키지만, `cmd/theora`에서만 import되는지 확인한다.
  - `TestConsoleEngine`의 `ConsoleToastJS`: 창 안 로그인이 빈 창 없이 알림 링크로 가는지 확인한다.
  - `TestConsoleAppManifest`: manifest의 `display_override`가 없는지 확인한다. manifest는 외부 약속이라 값 검사가 맞다.
  - `TestConsoleNavigation`의 `console_route_window_test.mjs`: 가짜 `chrome.webview`로 호스트 상태 메시지를 받은 뒤의 창 버튼 동작·메시지와 사이드바 접기를 확인한다. 배치·폭은 검사하지 않는다(DESIGN §3.3).
- 등록 전(설계자, 이 PC, 2026-10-26, 관찰 완료): §1 측정에 적은 시제품으로 결과 2~4의 기반 동작을 확인했다.
- 착륙 뒤(사용자, Windows, REVIEW-PROTOCOL §8, 증거 `.theora/evidence/own-window/`):
  1. Task 2 착륙 뒤 열려 있는 Theora 창을 닫고(Task 1 판본의 창은 기본 제목 표시줄을 가진 채 남아 있다, §3.1), 홈 엔진·UI 재시작 뒤 바로가기로 `theora` 실행 → 결과 1·2. 창 캡처를 남긴다.
  2. 끌기·스냅·두 번 누르기·네 변 크기 조절·최대화 상태 캡처 → 결과 3·4.
  3. 창이 떠 있을 때 트레이 `콘솔 열기` → 결과 5.
  4. 헤더 엔진 메뉴 `UI 재시작` → 결과 6.
  5. Task 상세의 issue 링크 → 결과 7. 대화 입력칸에 파일을 끌어 놓아 첨부되는지와 복사 버튼이 클립보드에 쓰는지도 본다(§2.3 스레드 준비).
  6. 일반 Edge 탭으로 콘솔 열기 → 결과 8.
  - 사용자는 원하면 Brave에 설치한 Theora 앱을 브라우저에서 직접 제거한다(§5-9).

## 1. 빈틈

1-1. 실행기·트레이가 브라우저 창을 연다.
- `cmd/theora/app_launch.go`의 `runAppLaunch`는 마지막에 `appWindow(opts.browser, opts.profile, opts.window)`를 부른다.
- `appWindow`는 `findBrowserExecutable`이 고른 Chrome·Edge를 다음 둘 중 하나로 띄운다.
  - `--profile-directory=<현재 프로필> --app-id=<consoleAppID()>`
  - `--app=http://127.0.0.1:7470/`
- 트레이의 `openApp`(`cmd/theora/console_write.go`의 `consoleControl` 생성)도 같은 `appWindow`를 부른다.
- 브라우저가 그리는 창이라 제목 줄·window-controls-overlay의 브라우저 버튼을 페이지가 없앨 수 없다. 사용자가 받은 화면이 이것이다.
- `findBrowserExecutable`(`cmd/theora/portal_browser.go`)은 Chrome·Edge만 알기 때문에, Brave에 설치한 앱은 실행기가 열지 못한다. 이 PC의 Brave `Default` 프로필 `Web Applications`에 Theora 앱이 있다.

1-2. 지울 브라우저 앱 탐색 코드가 남아 있다.
- `app_launch.go`의 `consoleAppID`·`installedAppProfile`·`appBrowserProfile`·`appWindow`
- `appLaunchOptions`의 `browser`·`profile` 필드
- `app_launch_test.go`의 해당 표 줄
- 문서: DESIGN §10.1-6(`docs/core/design/10-cli.md` "인자 없는 Windows 실행" 6번), TESTS.md `AppLaunch` 문장, DESIGN §3.1의 "§2.2의 허용 목록(세 모듈)" 문장(`03-budgets.md`)

1-3. 자체 창을 띄우는 명령·코드가 없다.
- 이미 있는 것:
  - `startAppWindow`(`exec.Command` Start 뒤 Release, 실행기보다 오래 사는 프로세스)
  - `appIcon`·`CreateIconFromResourceEx`로 아이콘을 만드는 트레이 코드(`desktop_windows.go`의 `desktopTrayWindow.initialize`). `appIcon`은 내장 `cmd/theora/brand/icon-<크기>.png`를 그대로 읽으며 내장 크기는 32·180·192·512뿐이다.
  - `desktopNotice` 안내 대화상자
  - `binaryEntry`(`parent_binary.go`)
- 없는 것: WebView2를 품은 창, 그 창의 메시지 루프, 바깥 링크 처리.

1-4. WebView2를 쓸 직접 의존이 허용 목록 밖이다.
- DESIGN §2.2(`docs/core/design/02-dependencies.md` "import와 외부 의존")와 `core/policy`가 직접 의존을 셋으로 고정한다.
  - `contracts_test.go`의 `checkModule`
  - `source_contract_test.go`의 `allowedImport`
  - 허용된 셋: `modernc.org/sqlite`·`golang.org/x/sys`·`github.com/modelcontextprotocol/go-sdk`
- DESIGN §3.2(`03-budgets.md` 플랫폼 분기 단락)의 OS 경계 파일 목록에도 창 파일이 없다.

1-5. 콘솔이 브라우저의 맨 위 줄 모드에 맞춰져 있다.
- `cmd/theora/console/console.js.d/12-shell.js`가 다음을 갖고 있다.
  - `titlebarMode`(`display-mode: window-controls-overlay`)·`standaloneMode`
  - `titlebarHeader`가 `#collapse` 노드를 `#toolbar-left` 앞으로 옮긴다.
  - `geometrychange`
  - `beforeinstallprompt`·`appinstalled`·`paintAppInstall`·`#app-install` 클릭
- 그 밖의 자리:
  - `console.css.d/06-header.css`의 `@media (display-mode: window-controls-overlay)` 블록: `env(titlebar-area-*)` 여백, `app-region: drag`/`no-drag`
  - `#app-install`: `index.html` `#top-right`, `fitToolbar` 접기 목록 두 곳, 아이콘 `download`(`views.js.d/04-icons.js`, 이 버튼만 쓴다), 문구 `앱으로 설치`(`core/lang`의 en·ja·zh-Hans·zh-Hant)
  - manifest(`console_manifest.go`의 `consoleAppManifest`)의 `"display_override": ["window-controls-overlay"]`

  설치를 권하지 않으면 이 manifest 줄은 쓸모가 없다. 더 나쁜 점도 있다. 이미 설치된 브라우저 앱 창은 이 줄 때문에 맨 위 줄 모드로 열리는데, 콘솔이 그 모드를 처리하지 않게 되면 도구가 창 버튼 밑에 깔린다.
- 다시 쓸 것:
  - `#collapse` 이동과 포커스 유지
  - `fitToolbar`의 content 폭 계산(고정값 24 제거)
  - `app-region` 규칙
  - `theme.js` `apply`의 theme-color 갱신(브라우저 탭·폰용)

1-6. 창 모드의 창 버튼이 없다.
- 헤더 오른쪽(`index.html` `#top-right`)은 언어·테마·엔진·알림까지다.
- 아이콘 표에 `x`는 있고 최소화·최대화·복원 아이콘은 없다.

1-8. 콘솔의 로그인은 팝업이 열렸는지로 대체 경로를 고른다.
- `console.js.d/66-actions.js`의 `commitWrite`는 로그인 동작이면 먼저 `window.open('about:blank','_blank')`를 동기로 연다.
- 결과 URL이 오면 그 창의 `location`에 넣는다. 창이 없을 때(`!popup`)만 알림에 `로그인 페이지 열기` 링크를 보인다.
- WebView2에서 `NewWindowRequested`를 `Handled=true`로 처리하면 `window.open`은 null이 아니라 연결되지 않은 창 객체를 돌려준다(Microsoft `CoreWebView2NewWindowRequestedEventArgs.Handled` 문서). 그래서 지금 코드로는 로그인 URL이 아무 데도 열리지 않고 대체 링크도 뜨지 않는다.
- 원인은 "창을 못 열었는지"를 `window.open`의 반환값으로 판단한다는 점이다. 자체 창에서는 팝업을 줄 수 없다는 사실을 콘솔이 미리 알아야 한다.
- 기존 검사: `console_toast_test.mjs`(`TestConsoleEngine`의 `ConsoleToastJS`)가 `window.open=()=>null`로 대체 링크 경로를 확인한다.

1-7. 정본 문서가 브라우저 앱 창을 적는다.
- DESIGN §10.1의 명령 표(`theora` 인자 없음 줄)와 "인자 없는 Windows 실행" 6번
- DESIGN §18.2의 manifest 문장
- DESIGN §18.4의 헤더·`앱으로 설치`·맨 위 줄 모드 단락
- UI 표준 §3.7 헤더 행, §4 헤더 오른쪽 순서·맨 위 줄 모드 문장·사이드바 항목
- TESTS.md의 `AppLaunch`·`ConsoleAppManifest`·`ConsoleNavigation`

**측정·관찰의 근거.** 모두 이 PC, 2026-10-26, 설계자가 직접 확인했다.
- 이 PC의 WebView2 런타임은 155.0.4283.62다. 레지스트리 `HKLM\SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`의 `pv`에서 읽었다.
- 후보 의존은 `github.com/wailsapp/go-webview2` v1.0.23이다.
  - MIT 라이선스이고, 직접 의존은 `golang.org/x/sys`·`github.com/jchv/go-winloader`다.
  - 기본 빌드(`native_webview2loader` 태그 없음)는 `webviewloader` 패키지의 순수 Go 로더로 설치된 런타임의 `EmbeddedBrowserWebView.dll`을 찾는다. 따로 넣을 DLL이 없다.
- 첫 시제품 `.theora/tmp/wv2proto/main.go`(약 120줄, 이 Goal 밖의 임시 파일, `pkg/edge` 사용 — 본 구현은 쓰지 않는다)로 다음을 관찰했다.
  - `edge.Chromium`의 `DataPath` 지정·`Embed`·`NavigateToString`·`MessageCallback`이 동작한다.
  - Settings9는 `GetSettings()` 결과에 IID `{0528a73b-e92d-49f4-927a-e547dddaa37d}`로 QueryInterface해서 얻는다.
    - vtable 37번(Get)·38번(Put, BOOL 값 전달)으로 `IsNonClientRegionSupportEnabled`를 켜고 읽었다(hr 0, 값 1).
    - 라이브러리의 `webview2.ICoreWebView2Settings9`는 쓰지 않는다. 그 QueryInterface는 ICoreWebView2에 대고 묻고, Put은 값 대신 포인터를 넘긴다.
  - 창은 `WS_OVERLAPPEDWINDOW`이고 `WM_NCCALCSIZE`(wParam 참)에서 `DefWindowProc` 뒤 위쪽 좌표만 원래 값으로 되돌린다. 최대화 중에는 위쪽 좌표를 프레임 두께만큼 내린다. 이 조건에서:
    - `app-region: drag` 머리줄을 끌면 창이 (+150,+80) 옮겨졌다.
    - 두 번 누르면 최대화됐다.
    - 아래·오른쪽·위 가장자리를 끌면 크기가 바뀌었다(위 가장자리는 0·2·5px 지점 모두).
    - 최대화 상태 캡처에서 머리줄이 잘리지 않았다.
    - 페이지 버튼의 `chrome.webview.postMessage('max')`가 호스트에 닿아 최대화됐다.
    - `!!window.chrome?.webview`는 참이었다.
  - 시제품의 프레임 두께는 고정 8px이었다. 본 구현은 DPI별 시스템 값(§3.1)을 쓴다.
- 같은 모듈에는 이 Goal이 쓸 수 없는 결함이 둘 더 있다.
  - **ABI 결함(리뷰 r1·r4가 소스에서 확인):** `pkg/webview2`의 편의 메서드 여럿이 인자를 잘못 넘긴다.
    - `ICoreWebView2NavigationStartingEventArgs.GetUri`·`ICoreWebView2NewWindowRequestedEventArgs.GetUri`는 출력 포인터 대신 nil을 넘긴다.
    - `PutCancel`·`PutHandled`는 BOOL 값 대신 포인터를 넘긴다.
    - `ICoreWebView2Environment.CreateCoreWebView2Controller`는 HWND 값 대신 그 주소를 넘긴다.
  - **오류 시 종료(리뷰 r4가 소스에서 확인):** `pkg/edge`의 `Chromium`은 생성 때 자기 `WebMessageReceived`·`NavigationCompleted` 등 처리기를 등록한다. `MessageReceived`는 사용자 콜백보다 먼저 `TryGetWebMessageAsString`을 부르고, 실패하면 `errorCallback`이 안내 뒤 무조건 `os.Exit(1)`한다. 그래서 창 안 문서가 `postMessage({})` 하나만 보내도 출처 검사에 닿기 전에 창이 꺼진다. 원인은 이 래퍼가 페이지가 조종할 수 있는 입력에 "오류면 종료" 정책을 건다는 것이다.
  - 그래서 이 모듈에서는 `webviewloader` 패키지(런타임 판본 확인·환경 생성)만 쓴다. 나머지 COM 호출과 처리기는 호스트가 직접 소유한다(§2.3).
- 두 번째 시제품 `.theora/tmp/wv2proto2/main.go`(약 150줄, 이 Goal 밖의 임시 파일)로 그 방식을 관찰했다.
  - `webviewloader.CreateCoreWebView2EnvironmentWithOptions`로 환경을 만들었다(hr 0). 이어서 vtable을 직접 불렀다(모두 hr 0): 환경 3번 `CreateCoreWebView2Controller`(HWND 값), 컨트롤러 6번 `put_Bounds`(RECT 주소)·25번 `get_CoreWebView2`, webview 3번 `get_Settings`·34번 `add_WebMessageReceived`·6번 `NavigateToString`, Settings9 38번.
  - 처리기 객체는 vtable 넷(QueryInterface·AddRef·Release·Invoke)을 가진 Go 구조체 하나를 `syscall.NewCallback`으로 만들었다.
  - 페이지가 `postMessage({a:1})`·`postMessage(42)`를 보내자 메시지 인자 5번 `TryGetWebMessageAsString`이 `0x80070057`(E_INVALIDARG)을 돌려줬다. 처리기는 그 메시지를 버렸고 프로세스는 계속 살아 있었다. 이어 보낸 `'hello'`는 hr 0으로 읽혔다. 출처는 3번 `get_Source`로 읽었다.
  - COM 객체를 `vtable 포인터 하나를 가진 구조체`의 포인터 형으로, 콜백 인자도 포인터 형으로 받으면 `go vet`의 `possible misuse of unsafe.Pointer` 경고가 나지 않았다. `uintptr`로 받아 바꾸던 첫 판은 경고 4개가 났다.
  - `com`에 `//go:uintptrescapes`를 붙인 판도 vet 경고 없이 같은 결과(hr 0, 비문자열 메시지 버림, `'hello'` 수신)였다(`proto3.log`). vet 무경고는 인자 수명을 보장하지 않으므로, 수명은 §2.3의 규칙이 맡는다.
  - 쓴 vtable 칸 번호는 모듈의 `pkg/webview2` vtable 구조체 필드 순서에서 셌다. 구현자는 Microsoft SDK `WebView2.h`의 메서드 순서와 다시 대조한다(§2.3).
- 시제품은 링크 차단·OAuth·호스트 교체를 검증하지 않았다. 이 셋은 §2.4·§3.1의 규칙과 착륙 뒤 확인으로 다룬다.

## 2. 자체 창 호스트

### 2.1 명령과 프로세스
- `theora window`는 콘솔 창 하나를 띄우는 새 명령이다. 인자는 받지 않는다. 다른 OS에서는 인자 없는 실행과 같은 미지원 오류(`errBrowserPlatform`)와 exit 2로 끝난다.
- 창은 UI와 별개 프로세스다. UI 재시작·hot swap에도 창이 남아 다시 연결되게 하려는 것이다(결과 6). 콘솔의 재연결·조용한 새로고침은 기존 동작을 그대로 쓴다.
- 실행기와 트레이는 `startAppWindow(<바이너리>, ["window"])` 하나로 창을 띄운다.
  - 실행기: `runAppLaunch`가 확인한 홈 바이너리(`binary`)
  - 트레이: `binaryEntry()`
  - `appWindow`·`findBrowserExecutable` 호출은 이 경로에서 빠진다. `findBrowserExecutable`은 포털 로그인용으로 남는다.
- 창 프로세스는 `main`에서 OS 스레드를 잠그고 그 스레드에서 Win32 메시지 루프를 돈다. 새 goroutine은 만들지 않는다. WebView2 콜백도 같은 스레드에서 온다.

### 2.2 한 창
- 창 클래스 이름은 `TheoraWindow`다.
- 시작하면 먼저 `FindWindowW(TheoraWindow)`를 본다. 있으면 최소화 상태일 때 `SW_RESTORE`한 뒤 `SetForegroundWindow`하고 exit 0이다.
- 거의 동시에 두 번 실행해 창이 둘 생기는 경우는 막지 않는다(§5-5).

### 2.3 창과 WebView2
- **호스트가 COM을 직접 소유한다.** 모듈에서는 `webviewloader`만 import한다(§1 측정). `pkg/edge`·`pkg/webview2`는 쓰지 않는다.
  - COM 객체는 `vtable 포인터 하나를 가진 구조체`의 포인터로 다룬다. 호출은 `com(obj, 칸, 인자…)` 한 함수가 `syscall.SyscallN`으로 한다. 출력은 포인터의 주소, BOOL은 값, RECT는 주소, HWND는 값으로 넘긴다.
  - **인자 메모리 수명 규칙.** COM 객체의 수명(아래 처리기 참조 붙들기)과 호출 인자로 넘기는 Go 메모리의 수명은 다른 문제다. `uintptr`로 바꾼 주소는 객체를 살려 두지도, 스택이 옮겨질 때 갱신되지도 않는다(Go `unsafe.Pointer` 규칙).
    - `com`은 `x/sys/windows`의 `Proc.Call`과 같은 방식으로 선언 바로 위에 `//go:uintptrescapes`를 둔다. 그러면 그 호출 동안 인자로 바뀐 포인터의 대상이 힙에 놓이고 살아 있다.
    - 호출하는 쪽은 `uintptr(unsafe.Pointer(&x))`를 그 `com(…)`·`LazyProc.Call(…)` 호출식 안에 바로 쓴다. 바꾼 값을 변수·슬라이스에 담아 두었다가 넘기지 않는다.
    - 이 규칙은 `com`만이 아니라 창 호스트가 Go 메모리 주소를 네이티브 코드에 넘기는 모든 자리에 같다(`LazyProc.Call`로 부르는 Win32 함수, 아이콘 PNG 버퍼, 문자열 버퍼). `x/sys/windows`의 형 있는 함수(`windows.ShellExecute` 등)는 그대로 쓴다.
    - 처리기 객체처럼 호출이 끝난 뒤에도 네이티브 쪽이 붙드는 주소는 `new`로 힙에 만들고 창이 사는 동안 Go 쪽 참조를 남긴다. Go GC는 힙 객체를 옮기지 않는다.
  - 처리기(완료·이벤트)는 vtable 넷을 가진 Go 구조체 하나를 `syscall.NewCallback`으로 만들어 쓴다. 콜백 인자는 SDK 선언의 형을 따른다. 네이티브 포인터(COM 객체·인자 객체)는 포인터 형으로 받아 `go vet` 경고가 없게 하고, 완료 처리기의 `HRESULT errorCode`는 정수로 받아 음수면 준비 실패로 다룬다. 처리기 객체는 창이 사는 동안 Go 참조를 붙들어 GC가 걷지 않게 한다.
  - **COM 참조 소유권.** Go 참조를 남기는 것은 네이티브 참조 수를 늘리지 않는다. 그래서 소유자를 나눈다.
    - 호스트가 창이 사는 동안 보관하는 환경·컨트롤러·webview는 받은 콜백·출력 인자에서 `AddRef`한다. `webviewloader`는 환경 완료 콜백이 돌아온 뒤 환경 참조를 `Release`하므로, 콜백 안에서 `AddRef`하지 않으면 환경이 사라진다. 컨트롤러 참조가 모두 사라지면 WebView도 닫힌다.
    - 이벤트 인자·설정 객체처럼 그 호출 안에서만 쓰는 것은 붙들지 않는다. 출력 인자로 받은 객체(설정·Settings9)는 다 쓴 뒤 `Release`한다.
    - COM이 돌려준 문자열(`get_Source`·`get_Uri`·`TryGetWebMessageAsString`)은 Go 문자열로 바꾼 직후 `CoTaskMemFree`한다.
    - `WM_DESTROY`에서는 컨트롤러 `Close`를 부르고, 보관한 참조를 `Release`한 뒤 루프를 끝낸다.
  - 쓰는 칸 번호는 이름 있는 상수로 한 곳에 둔다. 구현자는 각 상수를 Microsoft SDK `WebView2.h`의 메서드 순서와 대조한 표를 리뷰 응답에 적는다. 빌드와 테스트는 칸 오류를 드러내지 못하기 때문이다.
  - **스레드 준비.** `pkg/edge`를 쓰던 첫 시제품은 그 패키지의 `init`이 주 스레드를 잠그고 `CoInitializeEx(COINIT_APARTMENTTHREADED)`를 불러 줬다. 이제 그 패키지를 쓰지 않으므로 호스트가 직접 한다. `window` 명령은 `runtime.LockOSThread()` 뒤 그 스레드에서 `OleInitialize(nil)`(STA COM + OLE 클립보드·끌어 놓기)을 부르고, 실패하면 준비 실패로 다룬다. 창 생성·환경 생성·메시지 루프·모든 COM 호출과 콜백은 이 스레드 하나에서 일어난다. 두 번째 시제품은 이 초기화 없이도 hr 0이었지만, 그것은 보장이 아니므로 기대지 않는다.
  - **오류 정책은 둘로 나눈다.** 준비 단계(환경·컨트롤러·webview·Settings9·처리기 등록)의 실패는 안내와 exit 1이다. 이벤트 처리기 안의 실패(인자 읽기 실패, 문자열이 아닌 메시지, 알 수 없는 명령, 기본 브라우저 열기 실패)는 그 이벤트만 버리고 stderr에 한 줄을 쓴다. 이벤트 처리기는 종료·안내 대화상자를 부르지 않는다. 페이지가 조종할 수 있는 입력으로 창이 꺼지지 않게 하려는 것이다.
- 창: 제목 `Theora`, 첫 크기 1280×800, 위치는 `CW_USEDEFAULT`다.
- 아이콘: 내장 `appIcon(32)` PNG 하나를 `CreateIconFromResourceEx`에 32×32와 16×16으로 각각 넘겨 큰 아이콘·작은 아이콘을 만든다(트레이와 같은 방식). 새 아이콘 크기 자산은 더하지 않는다.
- 런타임 확인: `webviewloader.GetAvailableCoreWebView2BrowserVersionString("")`이 오류이거나 빈 판본이면 환경을 만들기 전에 안내하고 exit 1이다.
  - 안내는 `desktopNotice`, 현재 언어 문구 `WebView2 런타임이 필요합니다: %s`이고, `%s`는 `https://go.microsoft.com/fwlink/p/?LinkId=2124703`이다.
- 사용자 데이터 폴더(`WithUserDataFolder`)는 `config.HomeDir()`의 `data/webview`다. 사이트 저장소는 이 폴더에 남는다.
- 준비 단계 실패는 안내(문구 `앱 창 오류: %v`)와 exit 1이다. 완료 처리기의 HRESULT가 실패여도 같다.
- `WM_SIZE`에서 컨트롤러 `put_Bounds`(클라이언트 영역), `WM_MOVE`에서 `NotifyParentWindowPositionChanged`를 부른다. `WM_DESTROY`면 루프를 끝내고 exit 0이다.
- 처리기 등록은 `WebMessageReceived`·`NavigationStarting`·`NewWindowRequested` 셋이다. Task 1에서 `WebMessageReceived`는 메시지를 읽기만 하고 버린다(명령은 Task 2). 문자열이 아닌 메시지도 마찬가지로 버린다.
- 첫 주소는 `http://127.0.0.1:7470/`다.

### 2.4 링크와 새 창
판정은 플랫폼 중립 파일 `cmd/theora/app_window.go`의 순수 함수 `appWindowTarget(uri string) (inside, external bool)` 하나다.
- inside: scheme이 `http`이고 host가 정확히 `127.0.0.1:7470`이다.
- external: inside가 아니고 scheme이 `http`·`https`다.
- 나머지(`about:`·`file:`·`javascript:`·`data:`·해석 실패)는 둘 다 거짓이다.

호스트의 두 이벤트가 이 함수 하나를 쓴다.
- 최상위 `NavigationStarting`: inside면 그대로 둔다. 아니면 취소하고, external이면 기본 브라우저로 연다.
- `NewWindowRequested`: 언제나 `Handled=true`로 새 WebView 창을 만들지 않는다. inside면 지금 창에서 `Navigate`하고, external이면 기본 브라우저로 연다.

기본 브라우저 열기는 `windows.ShellExecute(0, "open", url, "", "", SW_SHOWNORMAL)`이다.
- 이벤트 인자의 `get_Uri`·`put_Cancel`·`put_Handled`는 §2.3의 직접 호출 규칙을 따른다. 어느 것이든 실패하면 §2.3의 오류 정책대로 그 이벤트만 버린다.

**로그인 창(1-8).** 콘솔은 자체 창 안인지를 `const appWindow=!!window.chrome?.webview` 하나로 안다. 이 상수는 `12-shell.js`에 한 번 두고 `66-actions.js`와 Task 2가 같이 쓴다.
- `commitWrite`는 `appWindow`이면 로그인 전에 `window.open`을 부르지 않는다. 그러면 기존 `!popup` 경로가 결과 URL로 `로그인 페이지 열기` 링크를 알림에 보인다.
- 사용자가 그 링크를 누르면 `NewWindowRequested`의 external 규칙으로 기본 브라우저가 연다. 사용자 클릭에서 시작하므로 팝업 차단과도 무관하다.
- 일반 브라우저 탭은 지금처럼 동기 팝업을 먼저 연다.

## 3. 맨 위 줄

### 3.1 호스트
- 창은 언제나 Windows 기본 제목 표시줄을 가진 채 시작한다. 테두리를 걷는 것은 페이지가 맨 위 줄을 그리겠다고 요청한 뒤뿐이다(아래 두 방향 확인).
- 테두리 없는 상태는 §1 측정의 방식을 쓴다.
  - `WM_NCCALCSIZE`(wParam 참)에서 `DefWindowProc` 뒤 위쪽 좌표만 원래 값으로 되돌린다. 좌·우·아래의 시스템 크기 조절 테두리와 스냅은 그대로다.
  - 최대화 중(`IsZoomed`)에는 위쪽을 `GetSystemMetricsForDpi(SM_CYFRAME)+GetSystemMetricsForDpi(SM_CXPADDEDBORDER)`(창 DPI)만큼 내린다.
  - 테두리 없음을 켜고 끌 때는 `SetWindowPos(SWP_FRAMECHANGED|SWP_NOMOVE|SWP_NOSIZE|SWP_NOZORDER)`로 `WM_NCCALCSIZE`를 다시 부른다.
- WebView2 Settings9의 `IsNonClientRegionSupportEnabled`를 켠다. 방법은 §1 측정의 QueryInterface와 vtable 38번이다.
  - 이렇게 하면 콘솔 CSS의 `app-region: drag` 영역이 제목 줄처럼 동작한다(끌기·스냅·두 번 눌러 최대화·우클릭 시스템 메뉴).
  - Settings9를 얻지 못하거나 Put이 실패하면, 낡은 런타임으로 보고 §2.3과 같은 런타임 안내로 exit 1이다.
- 페이지 → 호스트 명령은 `chrome.webview.postMessage`의 문자열 `titlebar`·`minimize`·`maximize`·`close` 넷이다. 판정은 `app_window.go`의 순수 함수 `appWindowCommand(source, message string, read error) (string, bool)` 하나다. `read`는 메시지를 문자열로 읽은 결과의 오류이며, 오류가 있으면(문자열이 아닌 메시지 등) 무조건 버린다.
  - source(메시지를 보낸 최상위 문서의 URI)가 `appWindowTarget`의 inside이고, 그 경로가 `consoleShellPath`(아래)이며, message가 넷 중 하나일 때만 받는다. 나머지는 버린다.
  - **신뢰 경계는 주소가 아니라 문서다.** 같은 `127.0.0.1:7470`에서도 서버는 신뢰 수준이 다른 문서를 낸다. `/visual`은 `consoleRead`가 `sandbox allow-scripts` CSP로 내는 비신뢰 HTML(`visual.html`이 fragment의 HTML을 실행)이고, Markdown 링크(`02-markdown.js`의 `mdInline`)로 최상위 탐색될 수 있다. WebView2 메시지의 출처는 sandbox origin이 아니라 문서 URI다. 그래서 탐색 허용(`appWindowTarget`)과 호스트 권한(`consoleShellPath`)을 나눈다.
  - `consoleShellPath(path string) bool`은 `console_api.go`에 두는 한 함수로, 서버가 콘솔 화면(`index.html`)을 내주는 주소 집합이다: `consolePage(path) || path == "/usage"`. `consoleRead`의 화면 분기가 이 함수를 쓰고 `/usage`만 기존처럼 HTML Accept를 더 본다(`consoleUsagePage`). 그래서 서버가 콘솔 화면으로 내는 주소와 창 명령을 받는 주소가 같은 판정에서 나온다. `/visual`·`/api/*`·`/static/*`는 들지 않는다.
  - 콘솔 화면 안의 iframe(시각화 등)은 `chrome.webview` 최상위 메시지를 보낼 수 없다. WebView2의 `WebMessageReceived`는 최상위 문서의 메시지만 받는다.
  - `titlebar` → 테두리 없음을 켜고 현재 상태를 보낸다(아래).
  - `minimize` → `SW_MINIMIZE`
  - `maximize` → `IsZoomed`이면 `SW_RESTORE`, 아니면 `SW_MAXIMIZE`
  - `close` → `WM_CLOSE`
- 호스트 → 페이지: 테두리 없음이 켜져 있는 동안 `titlebar`를 받은 직후와 `WM_SIZE`의 `SIZE_MAXIMIZED`·`SIZE_RESTORED` 때 현재 상태를 `PostWebMessageAsString("maximized"|"restored")`로 보낸다.
- 최상위 `NavigationStarting`(inside, 새로고침 포함)마다 테두리 없음을 끄고 기본 제목 표시줄로 돌아간다. 새 문서가 다시 `titlebar`를 보내야 다시 걷힌다.

**두 방향 확인.** 콘솔 화면은 판본 교체 때 조용한 새로고침으로 새 판본이 되지만, 떠 있는 창 프로세스(호스트)는 닫았다 열기 전까지 옛 판본이다. 반대로 새 바이너리의 창이 아직 교체되지 않은 옛 UI의 화면을 실을 수도 있다(UI 교체는 `consoleUIUpdate`가 새 판본을 확인한 뒤에도 기다린다). 되돌림 Goal로 화면만 옛 판본이 되는 경우도 있다. 그래서 어느 한쪽 판본으로 상대의 능력을 짐작하지 않는다.
- 페이지는 맨 위 줄을 그릴 수 있을 때만 `titlebar`를 보낸다. 호스트는 그것을 받은 뒤에만 테두리를 걷는다. 페이지는 호스트의 상태 메시지를 받은 뒤에만 창 버튼과 끌기 영역을 켠다.
- 네 조합의 결과:
  - 옛 호스트(Task 1) + 새 페이지: `titlebar`를 모르는 호스트는 응답하지 않는다. 페이지는 지금 배치로 남고, 창은 기본 제목 표시줄로 다룬다.
  - 새 호스트 + 옛 페이지(Task 1 이전 화면 포함): 페이지가 `titlebar`를 보내지 않으므로 기본 제목 표시줄이 남는다.
  - 새 + 새: 맨 위 줄 모드다.
  - 새로고침·판본 교체로 페이지가 바뀌면 `NavigationStarting`에서 기본 제목 표시줄로 돌아간 뒤 새 페이지 판본에 따라 위 규칙을 다시 탄다. 그래서 새로고침 때 기본 제목 표시줄이 잠깐 보였다 사라질 수 있다.
- 창은 자동으로 닫지 않는다(결과 6). 옛 호스트 창은 사용자가 닫았다 열면 새 판본이 된다.

### 3.2 콘솔
UI 표준 §4(레이아웃)·§3.7(크기)과 UI/UX 원칙 §7·§11을 따른다.
- `appWindow`(Task 1의 상수)가 참이면 시작할 때 `chrome.webview.postMessage('titlebar')`를 한 번 보낸다.
- 맨 위 줄 모드는 그 뒤 호스트의 첫 상태 메시지(`maximized`·`restored`)를 받았을 때 들어간다. 같은 문서 안에서는 나가지 않는다(새 문서는 §3.1대로 다시 확인한다). 메시지 수신은 `chrome.webview`의 `message` 이벤트 하나다.
- 모드에 들어가면 `<html>`에 `app-window` class를 단다. G-412의 맨 위 줄 판정·설치 코드는 모두 지운다(1-5).
- `#collapse`: 모드에 들어갈 때 한 번 `#toolbar-left` 맨 앞으로 옮긴다. 노드를 옮기는 것이므로 `sidebarFold`의 클릭·이름·저장값과 1024px 미만 규칙은 그대로다. 포커스가 그 버튼에 있었으면 남긴다. 모드가 아니면 움직이지 않는다.
- 끌기 영역: `html.app-window`일 때만 `header`와 `.side-head`에 `app-region: drag`(+ `-webkit-` 접두)를 준다. 그 안의 `button`·`a`·`input`·`select`·`[role]`·`[tabindex]`에는 `no-drag`를 준다. G-412의 규칙을 선택자만 바꿔 다시 쓴다.
  - `env(titlebar-area-*)` 여백은 지운다. 창 버튼이 머리줄 안의 실제 요소라 폭 계산에 그대로 들어가기 때문이다.
- `#window-controls`: `#top-right`의 알림 다음에 둔다. 버튼 셋이다.
  - `#window-minimize`(아이콘 `minimize`, 이름 `최소화`)
  - `#window-maximize`(`maximize`·`최대화` ↔ `restore`·`이전 크기로 복원`)
  - `#window-close`(`x`, `닫기`)
  - 맨 위 줄 모드가 아니면 `hidden`이다.
  - 누르면 `chrome.webview.postMessage(<명령>)`를 보낸다.
  - 상태 메시지마다 최대화 버튼의 아이콘·접근 이름·툴팁을 바꾼다.
  - `fitToolbar`의 접기 목록에 넣지 않는다.
- 모양: 각 버튼은 폭 46, 높이는 머리줄 높이, 모서리 0이다.
  - 최소화·최대화 hover는 `--p-menu-hover-bg`다.
  - 닫기 hover는 바탕 `--p-danger-bg`, 아이콘 `--p-danger-text`다.
  - 창 모드에서 머리줄 오른쪽 여백은 0이다. 창 버튼이 창 오른쪽 끝에 붙는다.
- 아이콘 `minimize`·`maximize`·`restore`를 `views.js.d/04-icons.js`에 더한다. `download`는 지운다.
- 문구: `최소화`·`최대화`·`이전 크기로 복원`을 `core/lang`의 en·ja·zh-Hans·zh-Hant에 더하고 `앱으로 설치`는 지운다. `닫기`는 이미 있다. §2.3의 두 안내 문구는 Task 1이 더한다.
- manifest의 `display_override` 줄을 지운다. `id`·`display: standalone`·아이콘은 폰 앱용으로 둔다.
- `theme.js` `apply`의 theme-color 갱신은 브라우저 탭·폰용으로 그대로 둔다.

## 4. 경계와 실패
- 창 명령은 콘솔 출처에서 온 것만 받는다(§3.1). 바깥 페이지는 창 안에 머무를 수 없다(§2.4). 그래서 다른 사이트가 창을 조작하지 못한다.
- `theora window`는 7470이 비어 있어도 창을 띄운다. 이때 WebView2의 연결 오류 화면이 보인다. 실행기·트레이는 UI를 확인한 뒤에만 부른다(§5-6).
- 창 프로세스는 엔진·UI 잠금이나 DB를 건드리지 않는다.

## 5. 제외
1. macOS·Linux의 자체 창. 인자 없는 실행처럼 Windows만 대상으로 한다.
2. 창 크기·위치 기억, Windows 11 최대화 버튼 hover의 스냅 레이아웃 메뉴.
3. 트레이 `종료` 때 창 닫기. 지금 브라우저 창처럼 남는다.
4. 브라우저 저장소(테마 선택·직접 만든 테마·사이드바 접힘·작성 중 초안)를 새 창으로 옮기는 일. 옮기는 코드를 두지 않는다.
5. 거의 동시 실행으로 생기는 두 번째 창을 막는 잠금.
6. UI 없이 직접 실행한 `theora window`의 재시도·대기.
7. 폰 홈 화면 앱·tailnet 주소·일반 브라우저 탭의 배치 변경, service worker·오프라인.
8. WebView2 런타임 자동 설치.
9. 이미 브라우저에 설치된 Theora 앱의 제거. 사용자가 브라우저에서 직접 지운다.
10. 콘솔 안 OAuth 로그인을 한 번의 클릭으로 기본 브라우저에 여는 일. 기존 알림 링크를 쓴다.

## 6. Task

1. **`window-host` — 실행기·트레이가 자체 창을 연다** (~300) — 이 설계 §0·§1(1-1~1-4, 1-7, 1-8)·§2·§4, DESIGN §2.2·§3.1·§3.2(플랫폼 분기·동시성 원시·금지 어휘)·§3.3·§10.1·§18.4를 읽는다. Gaps: 1-1, 1-2, 1-3, 1-4, 1-8, 1-7(§10.1 명령 표와 인자 없는 실행 6번·§2.2·§3.1 "세 모듈" 문장·§3.2 목록·§18.4에 창 안 로그인 한 문장·TESTS `AppLaunch`·`ConsoleEngine`·새 `AppWindow`).
   - 이 Task의 창은 Windows 기본 제목 표시줄을 가진 일반 창이다. 테두리 없는 창은 Task 2가 한다. 그래서 이 Task만 착륙해도 창을 옮기고 닫을 수 있다.

   Completion-condition tests:
   - `TestAppLaunch`
     - 성공 경로가 `opts.window`를 홈 바이너리와 `["window"]`로 한 번 부르는지 확인한다.
     - 창 시작 실패는 기존처럼 안내와 exit 1이다.
     - 지운 코드의 프로필·앱 id 표 줄은 함께 지운다.
   - `TestConsoleEngine`의 `ConsoleToastJS`(`console_toast_test.mjs`)에 한 줄을 더한다. 가짜 `window.chrome.webview`를 두고 `window.open`이 호출을 기록하며 빈 창 객체를 돌려주게 한 뒤 로그인을 누르면:
     - `window.open`이 불리지 않는다.
     - 알림에 결과 URL을 가리키는 `로그인 페이지 열기` 링크가 보인다.
     - `chrome.webview`가 없을 때의 기존 줄은 그대로 통과한다.
   - `TestAppWindow` 표: `appWindowTarget`이 다음을 판정한다.
     - `http://127.0.0.1:7470/`·`http://127.0.0.1:7470/tasks?x=1`은 inside
     - `https://github.com/o/r/issues/1`·`http://example.com/`은 external
     - `http://127.0.0.1:7471/`·`http://localhost:7470/`은 external
     - `about:blank`·`file:///C:/x`·`javascript:alert(1)`·`data:text/html,x`·`%zz`는 둘 다 거짓
   - `TestTrayMenu`: 기존 `openApp` 호출 줄이 그대로 통과한다.
   - `TestRepositoryPolicy`
     - `PolicyModuleDependencies`가 `github.com/wailsapp/go-webview2` 직접 의존을 받는다.
     - `PolicyImports`의 표에 다음 줄을 더한다: `cmd/theora` 안의 `github.com/wailsapp/go-webview2/webviewloader`는 허용, `cmd/theora` 안의 `.../pkg/edge`·`.../pkg/webview2`는 거부, `cmd/theora` 밖의 `webviewloader`는 거부.

   checks:
   - `["go","test","./cmd/theora","-run","^(TestAppLaunch|TestAppWindow|TestTrayMenu)$","-count=1"]`
   - `["go","test","./core/policy","-run","^TestRepositoryPolicy$","-count=1"]`
   - `["go","test","./cmd/theora","-run","^TestConsoleEngine$/^ConsoleToastJS$","-count=1"]`

   Allowed paths: `cmd/theora/app_window.go`, `cmd/theora/app_window_windows.go`, `cmd/theora/app_window_other.go`, `cmd/theora/app_window_test.go`, `cmd/theora/app_launch.go`, `cmd/theora/app_launch_test.go`, `cmd/theora/console_write.go`, `cmd/theora/main.go`, `cmd/theora/console/console.js.d/12-shell.js`, `cmd/theora/console/console.js.d/66-actions.js`, `cmd/theora/console_toast_test.mjs`, `go.mod`, `go.sum`, `core/policy/contracts_test.go`, `core/policy/source_contract_test.go`, `core/lang/en/base.json`, `core/lang/ja/base.json`, `core/lang/zh-Hans/base.json`, `core/lang/zh-Hant/base.json`, `docs/core/design/02-dependencies.md`, `docs/core/design/03-budgets.md`, `docs/core/design/10-cli.md`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`.

   touches: `cmd/theora/app_window.go`, `cmd/theora/app_window_windows.go`, `cmd/theora/app_window_other.go`, `cmd/theora/app_launch.go`, `cmd/theora/console_write.go`, `cmd/theora/main.go`, `cmd/theora/console/console.js.d/12-shell.js`, `cmd/theora/console/console.js.d/66-actions.js`, `go.mod`, `go.sum`, `core/lang/en/base.json`, `core/lang/ja/base.json`, `core/lang/zh-Hans/base.json`, `core/lang/zh-Hant/base.json`, `docs/core/design/02-dependencies.md`, `docs/core/design/03-budgets.md`, `docs/core/design/10-cli.md`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`.

   deps: 없음.

   brief — why: 브라우저가 그리는 앱 창은 맨 위 줄의 브라우저 버튼을 없앨 수 없고, 실행기는 Brave 설치 앱을 열지 못한다. what: `theora window`가 WebView2 창 하나를 띄우고, 실행기·트레이는 브라우저 대신 이 명령을 띄운다. 이미 창이 있으면 앞으로 가져오고, 바깥 링크는 기본 브라우저로 연다. 창 안 로그인은 빈 창 없이 알림 링크로 간다. 프로필·앱 id 탐색은 지운다. how: 기존 `startAppWindow`·`appIcon`·`desktopNotice`·`binaryEntry`를 다시 쓰고, `wailsapp/go-webview2`에서는 순수 Go 로더 `webviewloader`만 `cmd/theora`의 Windows 파일에서 쓴다. 나머지 COM 호출과 처리기는 호스트가 직접 소유하며, 이벤트 처리기의 실패는 그 이벤트만 버린다.

2. **`window-titlebar` — 자체 창의 맨 위 줄을 머리줄이 쓴다** (~200) — 이 설계 §0·§1(1-5, 1-6, 1-7)·§3·§4, DESIGN §3(§3.3 테스트·금지 어휘)·§18.2·§18.4·§18.1·§18.6(`/visual` 문서와 CSP), UI 표준 §3.7·§4, UI/UX 원칙 §7·§11을 읽는다. Gaps: 1-5, 1-6, 1-7(§18.2 manifest 문장·§18.4 헤더·설치·맨 위 줄 단락·UI 표준 §3.7 헤더 행과 §4 헤더·사이드바 항목·TESTS `ConsoleAppManifest`·`ConsoleNavigation`·`AppWindow`).

   Completion-condition tests:
   - `TestAppWindow`에 `appWindowCommand` 표를 더한다.
     - source `http://127.0.0.1:7470/`·`/tasks`·`/usage`·`/settings/theme`에서 `titlebar`·`minimize`·`maximize`·`close`는 받는다.
     - 같은 source라도 `read`가 오류(문자열이 아닌 메시지)이면 버린다.
     - source `http://127.0.0.1:7470/visual#%3Cb%3Ex%3C%2Fb%3E`·`/api/snapshot`·`/static/console.js`의 `close`·`titlebar`는 버린다.
     - 같은 표에서 `/api/*`를 뺀 각 경로를 `consoleRead`에 HTML Accept GET으로 넣었을 때 `index.html`을 낸 경로 집합이 `consoleShellPath`가 참인 집합과 같다. 서버 경계와 창 명령 경계가 갈라지면 실패한다.
     - 같은 source의 `drag`·빈 문자열은 버린다.
     - source `https://example.com/`·`about:blank`의 `close`는 버린다.
   - `TestConsoleAppManifest`: `display_override` 키가 없고, `id` `/`·`display` `standalone`이 유지되는지 확인한다. manifest는 브라우저에 주는 외부 약속이라 그 값이 계약이다.
   - `TestConsoleNavigation`이 `console_route_titlebar_test.mjs`를 지우고 새로 `console_route_window_test.mjs`를 돌린다. 이 시나리오는 다음을 확인한다.
     - (a) 가짜 `window.chrome.webview`(postMessage 기록·`message` 이벤트 발송)를 두고 콘솔을 띄우면 `titlebar`가 한 번 기록된다. 호스트 메시지가 오기 전에는 창 버튼이 숨어 있다. 옛 호스트처럼 응답이 없으면 창을 다룰 버튼이 생기지 않아야 하기 때문이다.
     - (b) `restored`를 보내면 창 버튼 셋이 보인다. 세 버튼을 누르면 `titlebar` 다음에 `minimize`·`maximize`·`close`가 차례로 기록된다. `maximized`를 보내면 최대화 버튼의 접근 이름이 `이전 크기로 복원`, 다시 `restored`면 `최대화`가 된다.
     - (c) 모드에 들어간 뒤에도 사이드바 여닫이를 누르면 접기·펴기와 `sidebarFold` 저장이 그대로 동작한다.
     - (d) `chrome.webview`가 없을 때 `restored` 형태의 `message` 이벤트를 `window`에 보내도 창 버튼은 숨은 채다.
     - 배치·폭·접기 위치와 지운 기능의 부재는 검사하지 않는다(DESIGN §3.3). 이것들은 착륙 뒤 화면 확인(§0)이 본다.

   checks:
   - `["go","test","./cmd/theora","-run","^(TestAppWindow|TestConsoleAppManifest|TestConsoleNavigation)$","-count=1"]`

   Allowed paths: `cmd/theora/app_window.go`, `cmd/theora/app_window_windows.go`, `cmd/theora/app_window_test.go`, `cmd/theora/console_api.go`, `cmd/theora/console_manifest.go`, `cmd/theora/console_manifest_test.go`, `cmd/theora/console/index.html`, `cmd/theora/console/console.js.d/12-shell.js`, `cmd/theora/console/console.css.d/06-header.css`, `cmd/theora/console/console.css.d/48-toolbar.css`, `cmd/theora/console/views.js.d/04-icons.js`, `cmd/theora/console_route_titlebar_test.mjs`, `cmd/theora/console_route_window_test.mjs`, `cmd/theora/console_dom_fixture.mjs`, `core/lang/en/base.json`, `core/lang/ja/base.json`, `core/lang/zh-Hans/base.json`, `core/lang/zh-Hant/base.json`, `docs/core/design/18-console.md`, `docs/core/ui-design-standard.md`, `docs/core/TESTS.md`.

   touches: `cmd/theora/app_window.go`, `cmd/theora/app_window_windows.go`, `cmd/theora/console_api.go`, `cmd/theora/console_manifest.go`, `cmd/theora/console/index.html`, `cmd/theora/console/console.js.d/12-shell.js`, `cmd/theora/console/console.css.d/06-header.css`, `cmd/theora/console/console.css.d/48-toolbar.css`, `cmd/theora/console/views.js.d/04-icons.js`, `core/lang/en/base.json`, `core/lang/ja/base.json`, `core/lang/zh-Hans/base.json`, `core/lang/zh-Hant/base.json`, `docs/core/design/18-console.md`, `docs/core/ui-design-standard.md`, `docs/core/TESTS.md`.

   deps: `window-host`.

   brief — why: 자체 창에서 제목 표시줄 한 줄을 없애고 그 자리를 머리줄과 Theora 창 버튼이 쓰게 하려 한다. 브라우저 맨 위 줄 모드·설치 버튼 코드는 쓸모가 없어진다. what: 테두리 없는 창에서 머리줄 빈칸으로 창을 끌고 네 변으로 크기를 바꾸며, 머리줄 오른쪽 끝의 최소화·최대화·닫기 버튼이 창을 다룬다. G-412의 설치·맨 위 줄 코드와 manifest `display_override`는 지운다. how: 호스트는 페이지가 `titlebar`를 요청한 뒤에만 `WM_NCCALCSIZE`로 테두리를 걷고 WebView2 비클라이언트 영역 설정으로 CSS `app-region`을 제목 줄로 쓰며, 창 명령은 서버가 콘솔 화면으로 내는 문서(`consoleShellPath`)의 문자열 넷만 받는다. 콘솔은 자체 창 안이고 호스트의 상태 메시지를 받았을 때만 맨 위 줄 모드로 들어가며, G-412의 노드 이동·끌기 규칙을 다시 쓴다.
