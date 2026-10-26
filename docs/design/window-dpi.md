# Theora 창을 화면 배율에 맞춰 선명하게 그린다 (window-dpi)

Windows 화면 배율이 100%가 아닐 때도 Theora 자체 창·트레이 메뉴·안내 대화상자가 그 배율로 직접 그려진다. Windows가 96 DPI 그림을 늘려 보이지 않으므로 글자와 창 버튼이 번지지 않는다.

## 0. 결과

**요청.**
- 사용자는 2026-10-27 자체 창(G-419 `own-window`) 화면을 보고 "앱의 폰트가 해상도와 좀 안맞나? 문자가 흐릿하게 번지는데?", 이어서 "우상단의 버튼들도 두껍고 뭉툭하고 커."라고 했다.
- 원인 설명(§1)을 들은 뒤 사용자가 요청했다: "DPI 인식 수정을 초안부터 Goal 등록·시작까지 진행해줘".

**사람이 정한 것.**
- 번짐은 창 프로세스가 화면 배율을 모르는 데서 오므로, Theora가 Windows에 배율 인식을 선언해 고친다.

**설계자가 정한 기본값.** 사용자가 바꾸라고 하면 고친다.
- 인식 수준은 모니터별 v2(`DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2`)다. 배율이 다른 모니터로 옮겨도 그 모니터 배율로 다시 그린다.
- 첫 창 크기 1280×800은 지금처럼 바깥 창 크기이고, 단위는 논리 크기다. 실제 픽셀은 만들어진 창이 놓인 모니터의 DPI/96을 곱한 값이다(125%면 1600×1000). 지금 사용자가 보는 창 크기와 같다.
- 창 버튼의 논리 크기(폭 46, 높이 = 머리줄 높이)는 바꾸지 않는다. 선명해진 뒤에도 크다고 느끼면 그때 따로 정한다.

**결과(관찰할 수 있는 상태).**
1. 화면 배율 125%인 Windows에서 Theora 자체 창의 글자·아이콘·창 버튼이 늘린 그림이 아니라 그 배율로 그려져 번지지 않는다. 창 안 페이지의 `devicePixelRatio`가 배율(1.25)과 같다.
2. 첫 창의 화면상 크기는 지금과 같다(논리 1280×800).
3. 창을 배율이 다른 모니터로 옮기면 창이 그 모니터의 배율에 맞는 크기로 바뀌고 글자가 계속 선명하다.
4. 트레이 메뉴와 `theora` 실행의 안내 대화상자(Git 설치 안내·WebView2 런타임 안내·앱 창 오류)도 같은 배율로 선명하게 그려진다.
5. 최대화·끌기·스냅·가장자리 크기 조절·창 버튼 동작은 지금과 같다. 최대화해도 머리줄이 잘리지 않는다.

**확인 방법.**
- 리뷰 전(구현자, attempt worktree, 후보 gate의 `checks`): `TestAppWindow`·`TestAppLaunch`·`TestTrayMenu`·`TestRepositoryPolicy`가 그대로 통과하는 것은 기존 계약이 깨지지 않았다는 확인일 뿐, 배율 동작의 확인이 아니다. 배율 선언은 Win32 프로세스·WebView2 경계의 상태라 Linux·Windows 공통 자동 검사로 확인할 수 없고(DESIGN §3.2는 OS 전용 테스트 파일을 금지한다), 곱셈만 떼어 내거나 소스 문자열을 보는 검사는 DESIGN §3.3이 금지한다. 배율 동작은 착륙 뒤 관찰로 확인한다.
- 등록 전(설계자, 이 PC, 2026-10-27, 관찰 완료): §1 측정. 이 측정은 첫 렌더링 배율의 근거이고, 모니터 이동 추종의 근거가 아니다.
- 착륙 뒤(설계자·사용자, 이 PC, 증거 `.theora/evidence/window-dpi/`):
  1. 사용자가 열린 Theora 창을 닫고 다시 연다(호스트 판본은 창을 닫았다 열 때 바뀐다, DESIGN §18.4).
  2. 설계자가 그 창 프로세스의 창 하나에 `GetWindowDpiAwarenessContext`를 묻고, `AreDpiAwarenessContextsEqual`로 모니터별 v2(-4)와 같은지 확인한다. `GetProcessDpiAwareness` 값 2는 모니터별 v1과 v2를 가르지 못하므로 쓰지 않는다 → 결과 1.
  3. 사용자가 창 캡처를 보고 글자·창 버튼이 선명한지, 크기가 전과 같은지 본다 → 결과 1·2. 최대화·끌기·스냅을 한 번씩 해 본다 → 결과 5.
  4. 설계자가 실행 중 UI 프로세스의 바이너리 판본이 착륙 commit을 담는지 확인한다. DESIGN §15.6의 UI 자동 교체는 경로·판본 조건에 따라 일어나지 않을 수 있으므로, 담지 않으면 사용자가 헤더 엔진 메뉴의 `UI 재시작`을 누른다. 그 뒤 UI 프로세스의 트레이 숨은 창에 2와 같은 확인을 하고, 사용자가 트레이 메뉴를 열어 선명한지 본다 → 결과 4의 트레이.
  5. 안내 대화상자는 Git 미설치·WebView2 런타임 없음·창 오류일 때만 뜬다. 이 PC에서 그 상태를 만들지 않으므로 결과 4의 안내창은 관찰하지 않았다고 적는다. 선언은 같은 프로세스 시작 경로(§2-1)를 탄다.
  6. 모니터가 둘 이상이고 배율이 다르면 창을 옮겨 본다 → 결과 3. 아니면 이 항목은 관찰하지 않았다고 적는다.

## 1. 빈틈

1-1. `theora` 바이너리가 Windows에 배율 인식을 선언하지 않는다.
- 실행 파일에 manifest 리소스가 없고, `SetProcessDpiAwarenessContext` 같은 선언 호출도 없다.
- 그래서 창을 만드는 세 프로세스가 모두 배율 비인식이다.
  - `theora window`의 창 호스트(`cmd/theora/app_window_windows.go`의 `appWindowRun`)
  - UI 프로세스의 트레이(`cmd/theora/desktop_windows.go`의 `desktopTray`·`desktopTrayWindow.popup`)
  - 인자 없는 실행의 안내 대화상자(`desktop_windows.go`의 `desktopNotice`·`desktopGitGuide`, `MessageBoxW`)
- 비인식 프로세스의 창은 Windows가 96 DPI로 그리게 한 뒤 비트맵으로 늘린다. 125%처럼 정수가 아닌 배율에서는 글자 가장자리가 번지고 가는 선이 두껍고 뭉툭해진다. 사용자가 본 화면이 이것이다.
- `WM_NCCALCSIZE` 처리(`appWindowHost.message`)는 이미 `GetDpiForWindow`·`GetSystemMetricsForDpi`로 창 DPI별 값을 쓴다. 비인식 프로세스에서는 이 값이 늘 96 기준이다.

1-2. 배율 인식이 되면 픽셀 단위로 정한 값이 실제 픽셀이 된다.
- `appWindowHost.create`의 `CreateWindowExW`는 1280×800을 그대로 넘긴다. 배율 인식 뒤에는 이 값이 실제 픽셀이라 125%에서 창이 논리 1024×640으로 작아진다.
- 창을 배율이 다른 모니터로 옮길 때 오는 `WM_DPICHANGED`를 처리하지 않는다. 모니터별 v2에서는 최상위 창의 크기를 앱이 Windows가 제안한 사각형으로 바꿔야 한다.
- 이미 실제 픽셀로 맞는 것: `appWindowHost.resize`는 `GetClientRect`(실제 픽셀)를 WebView2 컨트롤러 `put_Bounds`에 넘기고, 컨트롤러 기본 좌표 모드가 실제 픽셀이다. 트레이 `popup`의 `GetCursorPos`와 `TrackPopupMenuEx`도 같은 좌표계다. `windowFrame`의 `SetWindowPos`는 `SWP_NOMOVE|SWP_NOSIZE`라 좌표를 쓰지 않는다.
- WebView2 페이지 배율: Theora 호스트는 컨트롤러의 `ShouldDetectMonitorScaleChanges`를 건드리지 않으므로 기본값(참)대로 컨트롤러가 모니터 배율을 따라 `RasterizationScale`을 바꾼다(Microsoft WebView2 `RasterizationScale` 명세). `ZoomFactor`·`RasterizationScale`을 직접 다룰 일은 없다.

**측정·관찰의 근거.** 모두 이 PC, 2026-10-27, 설계자가 직접 확인했다.
- 화면 배율: `HKCU\Control Panel\Desktop\WindowMetrics`의 `AppliedDPI` = 120(125%).
- 실행 중인 Theora 창 프로세스(창 제목 `Theora`)의 `GetProcessDpiAwareness` = 0(비인식).
- 시제품 `.theora/tmp/wv2dpi/main.go`(G-419 시제품 `wv2proto`를 복사한 임시 파일, 이 Goal 밖)로 같은 900×600 창을 두 번 띄웠다.
  - 선언 없음: `GetDpiForSystem` 96, 페이지 `devicePixelRatio` 1, `innerWidth×innerHeight` 884×561, `GetDpiForWindow` 96.
  - 창을 만들기 전에 `SetProcessDpiAwarenessContext(-4)`(모니터별 v2): 반환 1, `GetDpiForSystem` 120, `devicePixelRatio` 1.25, 884×561 대신 706×443(같은 실제 픽셀이 논리 크기로 줄어든다), `GetDpiForWindow` 120.
  - 측정 조건: 새 사용자 데이터 폴더라 페이지 확대 기록이 없고(`Preferences`의 `per_host_zoom_levels` 비어 있음), 접근성 텍스트 크기(`HKCU\Software\Microsoft\Accessibility`의 `TextScaleFactor`)는 설정돼 있지 않다(100%).
  - 그래서 선언만으로 첫 렌더링이 배율대로 되고, 창 크기는 배율을 곱해야 지금과 같다.
  - 이 시제품은 `pkg/edge`를 쓰는데, 그 컨트롤러 생성 처리가 `ShouldDetectMonitorScaleChanges(false)`를 부르고 `WM_DPICHANGED`도 처리하지 않는다. 그래서 모니터 이동 추종은 이 측정의 근거가 아니다. 실제 호스트는 `pkg/edge`를 쓰지 않는다(§1-2의 WebView2 페이지 배율).

## 2. 배율 인식 선언

2-1. 선언 자리.
- Windows desktop 경계(`desktop_windows.go`)가 프로세스마다 한 번, 어떤 창보다 먼저 `SetProcessDpiAwarenessContext(DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2)`를 부른다. 패키지 `init`에서 부르면 `main`보다 먼저라 세 프로세스 모두 첫 창 전에 선언된다.
- 창을 만들지 않는 프로세스(엔진·CLI 명령)에는 효과가 없다. 배율 인식은 창·GDI 좌표의 가상화만 바꾼다.
- `user32.dll`에 `SetProcessDpiAwarenessContext`가 없으면(Windows 10 1703 전) `LazyProc.Find`로 먼저 알아내 부르지 않는다. `LazyProc.Call`은 함수가 없으면 panic하므로 `Find` 확인이 먼저다. 이 `init`은 엔진·CLI와 Windows의 `cmd/theora` 테스트에서도 돌기 때문이다.
- 호출이 실패하면 오류로 올리지 않는다. 실패 원인별 상태는 이렇다.
  - 함수가 없음: 프로세스는 비인식 그대로다. 창은 지금처럼 늘려 그려진다.
  - `ERROR_ACCESS_DENIED`: 이미 다른 수준이 정해져 있다. 그 수준이 남으며, 목표 배율은 보장되지 않는다.
  - `ERROR_INVALID_PARAMETER`: 그 Windows가 모니터별 v2를 모른다. 기존 수준이 남으며, 목표 배율은 보장되지 않는다.
  - 지원 Windows 범위는 바꾸지 않는다. 창 호스트는 이미 `GetDpiForWindow`·`GetSystemMetricsForDpi`를 쓴다.
- 상수 이름은 `core/policy`의 `forbiddenName`(`v2` 등)에 걸리지 않게 짓는다. SDK 이름 `..._V2`를 Go 식별자로 옮기지 않는다.
- `desktop_other.go`에는 대응 코드를 두지 않는다.

2-2. 창 호스트.
- 첫 창 크기는 시스템 DPI가 아니라 만들어진 창의 DPI로 정한다. 시스템 DPI는 로그인 때 주 모니터 배율이라, `CW_USEDEFAULT` 위치가 다른 배율 모니터이거나 로그인 뒤 배율을 바꿨으면 창의 DPI와 다르다. 그 차이로 잘못 정한 크기는 `WM_DPICHANGED`의 비례 조정으로도 논리 1280×800이 되지 않는다.
- 그래서 `appWindowHost.create`는 지금처럼 보이지 않는 창을 만든 뒤(`WS_VISIBLE` 없음), `ShowWindow` 전에 `GetDpiForWindow`로 그 창의 DPI를 읽어 바깥 크기를 1280×800 × DPI/96으로 `SetWindowPos(SWP_NOMOVE|SWP_NOZORDER|SWP_NOACTIVATE)`한다. `CW_USEDEFAULT` 위치 값은 그대로 둔다.
- `appWindowHost.message`는 `WM_DPICHANGED`(0x02E0)에서 lParam의 제안 사각형으로 `SetWindowPos(SWP_NOZORDER|SWP_NOACTIVATE)`를 부르고 0을 돌려준다. 이어지는 `WM_SIZE`가 기존 `resize`로 WebView2 크기를 맞춘다.
- `WM_NCCALCSIZE`의 DPI별 프레임 계산은 그대로 둔다. 배율 인식 뒤에야 의도한 값이 된다.

## 3. 문서

- DESIGN §10.1(`docs/core/design/10-cli.md` "자체 앱 창" 단락): "첫 창은 1280×800"을 만들어진 창의 DPI로 환산하는 논리 크기로 적고, 모니터별 v2 배율 인식과 모니터 이동 때 Windows 제안 크기를 따르는 것을 한 문장으로 더한다.
- DESIGN §3.2(`docs/core/design/03-budgets.md` 플랫폼 분기 단락): desktop 경계가 하는 일에 "프로세스 시작 때 배율 인식 선언"을 더한다.
- TESTS.md는 바꾸지 않는다(새 자동 검사가 없다).

## 4. 경계와 실패

- 선언 호출 실패는 오류로 올리지 않는다. 원인별로 남는 상태는 §2-1과 같다.
- `GetDpiForWindow`가 0이면(잘못된 창 핸들) 크기를 바꾸지 않는다. 그 창은 `create`가 방금 만든 창이라 실제로는 일어나지 않는다.

## 5. 제외

- 실행 파일 manifest 리소스: Go 빌드에 리소스 단계가 없어 `.syso` 생성 도구와 생성물 관리를 더해야 한다. 같은 효과를 호출 한 줄로 얻는다.
- 트레이 아이콘 크기(32px 아이콘을 셸이 줄인다): 사용자가 지적하지 않았고, 선언과 별개인 아이콘 선택 문제다.
- 창 버튼·머리줄의 CSS 크기: 결과 1이 선명해진 뒤 사용자가 다시 본다.
- 창 크기·위치 기억: G-419 결정대로 기억하지 않는다.

## 6. Task

`dpi-aware` — Theora 창·트레이·안내창을 화면 배율로 그린다
- 선행: 없음.
- 읽을 것: 이 설계 §0~5, DESIGN §10.1 자체 앱 창 단락, §3.2 플랫폼 분기 단락, §18.4 자체 창 맨 위 줄 단락.
- 완료 조건: §2의 선언과 창 호스트 처리, §3의 문서 두 곳.
- 리뷰 전 필수 검사: `go test ./cmd/theora -run '^(TestAppWindow|TestAppLaunch|TestTrayMenu)$' -count=1`, `go test ./core/policy -run '^TestRepositoryPolicy$' -count=1`.
- 변경 허용 경로: `cmd/theora/desktop_windows.go`, `cmd/theora/app_window_windows.go`, `docs/core/design/10-cli.md`, `docs/core/design/03-budgets.md`.
