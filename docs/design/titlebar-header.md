# 제목 표시줄 자리에 머리줄을 올린다 (titlebar-header)

설치된 Theora 앱 창에서는 따로 된 제목 표시줄이 사라지고, 사이드바 여닫이 버튼과 콘솔 머리줄 전체가 창 맨 위 줄을 차지한다. 실행기와 트레이는 설치된 앱 창을 연다.

## 0. 결과

**요청.** "PWA 껍데기의 제목 표시줄을 커스텀할 수 있나? Claude Code나 ChatGPT처럼 상단 제목 표시줄에 제목 대신 도구를 넣으면 더 깔끔할 것 같다."

**사람이 정한 것.**
- 창 맨 위 줄에는 왼쪽 패널 여닫이 버튼과 지금 머리줄 전체(제목·만들기·프로젝트 선택·검색·상태 요약·화면 동작·언어·테마·엔진·알림)를 올린다.
- 콘솔에 `앱으로 설치` 버튼을 두고, 설치한 뒤에는 실행기·트레이가 설치된 앱을 연다.
- 테마 색 따르기는 모든 창(설치 전 `--app=` 창·폰 포함)에 적용한다.
- Edge 설치 폴더 구조는 등록 전에 설계자(코리스)가 읽기 전용으로 확인한다.
- 착륙 뒤 화면 확인은 사용자가 Edge에서 직접 한다.
- 결과 문장(아래)에 동의했다.

**결과(관찰할 수 있는 상태).**
1. PC Chrome·Edge에 설치된 Theora 앱 창에는 따로 된 제목 표시줄이 없다. 창 맨 위 줄 왼쪽에 사이드바 여닫이 버튼, 그 옆에 머리줄 전체가 놓인다. 최소화·최대화·닫기 버튼과 겹쳐 가려지는 도구가 없다. 남는 폭이 모자라면 지금처럼 보조 도구가 `⋯`로 접힌다.
2. 그 줄의 빈 곳(머리줄 빈칸, 사이드바 머리의 빈칸)을 끌면 창이 옮겨진다. 버튼·입력·링크는 끌기가 아니라 원래 동작을 한다.
3. 창 버튼 바탕과 머리줄 바탕은 고른 테마의 머리줄 바탕색을 따른다. 테마를 바꾸거나 미리 보면 함께 바뀐다.
4. 설치할 수 있는 브라우저 창에서는 머리줄 오른쪽에 `앱으로 설치` 버튼이 보인다. 누르면 브라우저의 설치 확인이 뜬다. 설치를 마쳤거나 이미 설치된 앱 창 안이면 버튼은 보이지 않는다.
5. 인자 없는 `theora` 실행과 트레이의 앱 열기는 현재 브라우저 프로필에 Theora가 설치돼 있는지 본다. 현재 프로필은 브라우저가 마지막으로 쓴 프로필로, 지금 `--app=` 창이 열리는 바로 그 프로필이다. 설치돼 있으면 그 프로필의 설치된 앱 창을 열고, 아니면 지금처럼 `--app=` 창을 연다. 다른 프로필에만 설치돼 있어도 그 프로필로 바꾸지 않는다.
6. 일반 브라우저 탭·폰 홈 화면 앱·설치 전 `--app=` 창의 배치는 지금 그대로다. 테마 색 따르기는 theme-color 하나로 정해지므로, 사람의 결정대로 이 창들의 브라우저 제목 표시줄·상태 표시줄 색도 테마를 따른다.

**확인 방법.**
- 리뷰 전(구현자, attempt worktree, gate 기록):
  - `TestAppLaunch`: 현재 프로필(`Local State`의 `profile.last_used`, 없으면 `Default`)에 설치 폴더가 있으면 `--profile-directory=<그 프로필> --app-id=<id>`로, 없으면 `--app=http://127.0.0.1:7470/`로 브라우저를 띄우는지 확인한다.
  - `TestConsoleAppManifest`: manifest의 `id`·`display_override`를 확인한다.
  - `TestConsoleNavigation`의 `console_route_titlebar_test.mjs`:
    - 여닫이 버튼이 맨 위 줄 모드에서만 머리줄 앞으로 옮겨 가는지
    - 넘침 접기가 창 버튼 여백을 뺀 폭으로 판단하는지
    - 설치 버튼이 표시·숨김·prompt를 지키는지
    - theme-color가 테마를 따르는지
- 등록 전(설계자, 이 PC, 읽기 전용): Edge 프로필의 `Web Applications\Manifest Resources\<앱 id>` 폴더 구조가 §2.2의 가정과 맞는지 확인한다. 지금 Edge `Default` 프로필에는 `Web Applications` 폴더가 아직 없다(§1 관찰). 그래서 사용자가 지금 콘솔을 Edge에 한 번 설치한 뒤 다시 확인한다. 지금 manifest로도 설치할 수 있고, 설치되는 앱 id는 §2.1 변경 뒤와 같다. 맞지 않으면 §2.2를 고친 뒤 등록한다.
- 착륙 뒤(사용자, Windows Edge, REVIEW-PROTOCOL §8):
  - 설치 전 `theora` 실행 → `--app=` 창이 뜨고 `앱으로 설치`가 보인다.
  - 설치 → 새 창에 제목 표시줄이 없고 머리줄이 맨 위 줄에 있다.
  - 창 폭을 줄여도 창 버튼과 겹치는 도구가 없고 넘친 도구는 `⋯`로 접힌다. 빈칸을 끌면 창이 옮겨진다.
  - 어두운 테마로 바꾸면 창 버튼 바탕도 따라 바뀐다.
  - 앱 창을 닫고 `theora`를 다시 실행하거나 트레이로 열면 설치된 앱 창이 열린다.
  - 사용자가 각 단계의 화면 캡처를 대화에 첨부한다.

## 1. 빈틈

1-1. manifest에 `id`·`display_override`가 없다. `cmd/theora/console_manifest.go:5-17`은 `display: standalone`과 `theme_color: #ffffff`만 낸다. 창 맨 위 줄을 쓰려면 manifest의 `display_override`에 `window-controls-overlay`가 있어야 하고, 앱이 데스크톱에 설치돼 있어야 한다(MDN https://developer.mozilla.org/en-US/docs/Web/API/Window_Controls_Overlay_API).

1-2. 실행기·트레이는 언제나 `--app=` 창을 연다. `cmd/theora/app_launch.go:255-261`의 `appWindow`가 `--app=http://127.0.0.1:7470/` 하나만 넘기고, 트레이도 같은 함수를 부른다(`cmd/theora/console_write.go:83`). DESIGN §10.1-6(`docs/core/design/10-cli.md:18`)과 G-400 설계(`docs/design/one-touch-app.md:174` "설치된 PWA를 찾지 않는다")가 이 동작을 정한다. `--app=` 창은 설치된 앱이 아니므로 1-1을 고쳐도 실행기로 연 창은 바뀌지 않는다.

1-3. 설치된 앱을 찾는 수단이 없다. `findBrowserExecutable`(`cmd/theora/portal_browser.go:64-82`)은 브라우저 실행 파일 경로만 돌려준다. `appWindow`는 프로필 인자를 넘기지 않으므로(`app_launch.go:260`), 브라우저는 마지막으로 쓴 프로필로 `--app=` 창을 연다. Chromium은 이 프로필 폴더 이름을 `Local State`의 `profile.last_used`에 기록한다(`chrome/common/pref_names.h`의 `kProfileLastUsed`, 주석 "Directory of the last profile used."). 다시 쓸 수 있는 부분은 브라우저를 고르는 순서(기본 브라우저가 ChromeHTML이면 Chrome, 아니면 Edge)다.

1-4. 머리줄은 창 버튼 자리를 피하지 않고 끌기 영역도 없다. `cmd/theora/console/console.css.d/06-header.css:2`의 `header`는 `min-height:40px; padding:0 12px`뿐이고, 콘솔 CSS·JS 어디에도 `app-region`·`display-mode`·`titlebar-area` 처리가 없다(`cmd/theora/console` 전체 검색 결과 없음). 맨 위 줄 모드에서는 오른쪽 끝의 엔진·알림 버튼이 창 버튼 밑에 깔린다. 사이드바는 `position:fixed; inset:0 auto 0 0`(`04-sidebar.css:1`)이라 이미 창 맨 위부터 시작한다.

1-5. 넘침 접기가 머리줄 좌우 여백을 고정값으로 뺀다. `cmd/theora/console/console.js.d/12-shell.js:109-114`의 `fitToolbar`는 `#filters`의 border-box 폭을 재고, `overflowing`이 그 폭에서 24(기본 좌우 여백 12+12)만 뺀 값과 `#toolbar-left`·`#toolbar-right` 폭 합을 비교한다. 두 묶음은 `flex:none`이라 줄어들지 않는다(`06-header.css:5`). 오른쪽 여백에 창 버튼 폭을 더하면 접기 판단이 실제 남는 폭보다 넓게 잡혀, 도구가 창 버튼 자리로 넘친다. 재계산은 `#filters`의 ResizeObserver와 MutationObserver가 맡는다(`12-shell.js:129-130`).

1-6. 사이드바 여닫이 버튼은 사이드바 맨 아래에 있다(`cmd/theora/console/index.html:32`의 `.side-bottom` 안 `#collapse`). 접기 동작과 저장은 `12-shell.js:5-14`의 `sidebarFold`·`localStorage sidebarFold`가 소유하고, 1024px 미만에서는 숨기고 강제로 접는다(`48-toolbar.css:42`, `12-shell.js:6-8`). 노드를 옮겨도 이 소유자는 다시 쓸 수 있다. 노드를 옮기는 기존 방식으로 `phoneNav`의 사용현황 카드 이동(`12-shell.js:45-48`)이 있다.

1-7. theme-color가 흰색 고정이다. `index.html:9`의 `<meta name="theme-color" content="#ffffff">`와 DESIGN §18.2(`docs/core/design/18-console.md:28`)의 "같은 theme-color meta"가 그렇다. 테마 적용의 한 곳인 `cmd/theora/console/theme.js:56-62`의 `apply`는 이 meta를 건드리지 않는다. 그래서 어두운 테마에서는 창 버튼 바탕이 흰 띠로 남는다. `apply`는 저장 테마(`10-theme.js:2`)·미리보기(`10-theme.js:28`)·테마 편집이 모두 거치는 경계다.

1-8. 설치 진입점이 없다. `#top-right`(`index.html:49-54`)에는 언어·테마·엔진·알림만 있고, `beforeinstallprompt`·`appinstalled` 처리가 없다(검색 결과 없음). 넘침 접기 목록(`12-shell.js:116`, `:124`)은 언어·테마를 접는다.

1-9. 정본 문서가 이 동작을 적지 않는다.
- DESIGN §10.1-6(`10-cli.md:18`), §18.2(`18-console.md:28`), §18.4 머리줄 단락(`18-console.md:72`).
- UI 표준(모양의 정본): §3.7 헤더 행 "높이 40, 좌우 여백 12"(`docs/core/ui-design-standard.md:148`), §4 헤더 왼쪽 첫 항목·오른쪽 순서(`:227-229`), 사이드바 "아래 접기 버튼"(`:230`).
- TESTS.md의 `AppLaunch`(:301), `ConsoleAppManifest`(:326), `ConsoleNavigation`(:333).

**측정·관찰의 근거.**
- 앱 id 계산은 Chromium 소스에서 확인했다. `chrome/browser/web_applications/app_id_helpers.cc`의 `GenerateAppIdFromManifestId`가 `crx_file::id_util::GenerateId(SHA256(manifest_id.spec()))`를 돌려주고, `components/crx_file/id_util.cc`의 `GenerateId`는 입력을 다시 SHA-256으로 해시해 앞 16바이트를 16진수로 쓴 뒤 `0-f`를 `a-p`로 바꾼다. manifest `id`가 있으면 manifest id는 `start_url`의 origin + `/` 뒤에 그 값을 이은 URL이다.
- 이 PC에서 읽기 전용으로 관찰한 것:
  - `%LOCALAPPDATA%\Microsoft\Edge\User Data`는 있다.
  - 그 아래 프로필은 `Default` 하나이고, `Web Applications` 폴더가 없다. 설치된 웹 앱이 아직 없다는 뜻이다.
  - `%LOCALAPPDATA%\Google\Chrome\User Data`는 없다.
- 미확인으로 남은 것:
  - `Manifest Resources\<id>` 구조는 아직 확인하지 못했다.
  - 이 PC의 Edge `Local State`에서 `profile.last_used`를 읽는 명령은 판정에서 막혀 실행하지 않았다.
  - 앱 id 값을 계산하는 명령도 판정에서 막혀 실행하지 않았다.

## 2. 설치된 앱 열기

### 2.1 manifest
`consoleAppManifest`에 `"id": "/"`와 `"display_override": ["window-controls-overlay"]`를 더한다. `display`는 `standalone`으로 두어, 맨 위 줄 모드를 모르는 브라우저(폰 포함)는 지금처럼 standalone으로 연다. `id`를 적으면 `start_url`이 나중에 바뀌어도 앱 id가 유지된다. 그 값은 `http://127.0.0.1:7470/`로, 지금 `id` 없이 설치한 앱의 manifest id(`start_url`)와 같다. 다른 키·아이콘·Host 경계는 그대로 둔다.

### 2.2 현재 프로필과 실행 인자
- `consoleAppID()`는 manifest id 문자열 `appAddress + "/"`에 1절의 Chromium 방식(SHA-256 두 번, 앞 16바이트, `a-p`)을 적용해 32글자 id를 만든다. 표준 `crypto/sha256`만 쓴다.
- `installedAppProfile(dataRoot, browser string) (string, error)`는 현재 프로필에 Theora가 설치돼 있을 때만 그 프로필 폴더 이름을 돌려준다.
  1. 브라우저 실행 파일 이름(대소문자 무시)으로 사용자 데이터 폴더를 고른다. `msedge.exe`면 `<dataRoot>/Microsoft/Edge/User Data`, `chrome.exe`면 `<dataRoot>/Google/Chrome/User Data`, 그 밖이면 바로 `""`다.
  2. 현재 프로필을 정한다. 그 폴더의 `Local State` JSON에서 `profile.last_used` 문자열을 읽는다. 파일이 없거나 키가 없거나 빈 문자열이면 `Default`다. 이는 프로필 인자 없는 `--app=` 창이 쓰는 프로필과 같다(1-3).
  3. `<현재 프로필>/Web Applications/Manifest Resources/<consoleAppID()>`가 디렉터리면 현재 프로필 이름을, 없으면(`ErrNotExist`) `""`를 돌려준다. 다른 프로필은 보지 않는다.
  - `Local State` 읽기 오류(없음 제외)·JSON 해석 실패, 그 밖의 stat 오류는 `read installed app: %w`로 감싸 돌려준다.
  - 실제 실행에서는 `dataRoot`로 `os.UserCacheDir()`(Windows의 `%LOCALAPPDATA%`)를 넘긴다. 플랫폼 분기는 두지 않는다(DESIGN §3.2). 인자 없는 실행은 Windows 전용이다.
- `appWindow(find, profile, start)`는 브라우저를 찾은 뒤 `profile(binary)`를 묻는다.
  - 결과가 비지 않으면 `--profile-directory=<프로필>`과 `--app-id=<consoleAppID()>`로 띄운다.
  - 결과가 비면 지금처럼 `--app=http://127.0.0.1:7470/`로 띄운다.
  - profile 오류면 창을 열지 않고 실패를 그대로 돌려준다. 실행기는 이 실패를 지금의 시작 실패 안내와 exit 1로, 트레이는 기존 `openApp` 오류 경로로 다룬다.
- `appLaunchOptions`에 `profile` 함수 값을 더해 실행기 테스트가 바꿔 끼운다. 트레이의 `openApp`(`console_write.go:83`)도 같은 실제 함수를 넘긴다.
- 띄우는 방식(`startAppWindow`의 Start 뒤 Release)은 그대로다. 열리는 프로필도 `--app=` 창과 같은 현재 프로필이며, 설치된 경우 그 이름을 인자로 명시할 뿐이다.

### 2.3 실패 경로
- 브라우저 없음: 지금과 같은 설치 안내와 exit 1이다.
- 설치 폴더가 남아 있는데 앱이 지워진 경우 브라우저가 `--app-id`를 어떻게 처리하는지는 미확인이다. 착륙 뒤 확인 대상이며 §4-4에 적는다.

## 3. 창 맨 위 줄의 머리줄

UI 표준 §4(레이아웃)·§3.7(크기)과 UI/UX 원칙 §7(지금 할 수 있는 동작만)·§11(맥락을 지킵니다)을 따른다. 이 절의 맨 위 줄 모드 규칙은 Task 2가 UI 표준 §3.7 헤더 행과 §4 헤더·사이드바 항목에 "설치된 앱의 맨 위 줄 모드" 예외로 적는다. 일반 탭·폰·설치 전 창의 기존 규칙(높이 40·여백 12·아래 접기 버튼)은 그대로 남긴다.

### 3.1 맨 위 줄 모드
- 판정은 `matchMedia('(display-mode: window-controls-overlay)')` 하나다. JS는 이 질의의 `matches`와 `change`로만 모드를 안다.
- CSS는 같은 질의의 `@media` 안에서만 다음을 적용한다.
  - `header`의 오른쪽 안쪽 여백은 `calc(100vw - env(titlebar-area-x, 0px) - env(titlebar-area-width, 100vw) + 12px)`, 최소 높이는 `max(40px, env(titlebar-area-height, 0px))`다.
  - `header`와 `.side-head`는 `app-region: drag`(`-webkit-app-region` 포함)다. 그 안의 `button`·`a`·`input`·`select`·`[role]`·`[tabindex]`는 `no-drag`다.
- 모드가 아니면 env 대체값과 질의가 아무것도 바꾸지 않으므로 지금 배치와 같다.

### 3.2 넘침 접기의 가용 폭
- `fitToolbar`의 가용 폭은 `#filters`의 content 폭이다. 이 값은 `clientWidth`에서 `getComputedStyle(#filters)`의 `padding-left`·`padding-right`를 뺀 값이다.
  - `overflowing`은 두 묶음 폭 합 + 사이 간격 8이 이 가용 폭보다 클 때 참이다.
  - `toolbarWidth` 비교와 펼침 재시도도 같은 가용 폭을 쓴다.
  - 고정값 `24`는 없앤다. 기본 모드에서는 계산된 여백이 12+12라 결과가 지금과 같다.
- 가용 폭이 바뀌는 경계에서 `scheduleToolbar()`를 부른다.
  - 기존 `#filters` ResizeObserver(content box가 바뀌면 불린다)
  - 맨 위 줄 질의의 `change`
  - `navigator.windowControlsOverlay`가 있으면 그 `geometrychange`
- 넘친 도구는 기존 순서대로 `⋯`로 접히고 여닫이 버튼·만들기·엔진·알림은 접지 않는다.

### 3.3 여닫이 버튼 자리
- 모드에 들어가면 `#collapse` 노드를 `#toolbar-left` 맨 앞으로 옮기고, 나오면 `.side-bottom` 안 원래 자리(`#quota-card` 앞)로 돌린다. 새로 만들지 않고 옮기므로 `sidebarFold`의 클릭·`aria-expanded`·이름·저장값은 그대로다.
- 옮기는 동안 포커스가 그 버튼에 있었으면 옮긴 뒤에도 그 버튼에 둔다.
- 1024px 미만에서 숨기고 강제로 접는 규칙(`48-toolbar.css:42`, `sidebarFold`)은 자리와 상관없이 그대로다.
- 옮긴 뒤 넘침 계산에는 `#toolbar-left` 폭으로 들어간다.

### 3.4 테마 색
`theme.js`의 `apply`가 테마를 적용한 뒤 `meta[name=theme-color]`의 `content`를 머리줄(`#filters`)의 계산된 바탕색으로 바꾼다. 저장 테마·카드 미리보기·미리보기 복원·테마 편집이 모두 `apply`를 거치므로 한 곳에서 맞춘다. manifest의 `theme_color`·`background_color`는 설치 첫 화면용 고정값으로 둔다.

### 3.5 앱으로 설치
- `#top-right`의 언어 버튼 앞에 `#app-install` 아이콘 버튼(접근 이름·툴팁 `앱으로 설치`, 새 `download` 아이콘)을 `hidden`으로 둔다.
- `beforeinstallprompt`가 오면 다음 순서로 처리한다.
  - `preventDefault()`로 브라우저 기본 띠를 막고 이벤트를 보관한다.
  - `(display-mode: standalone)`·`(display-mode: window-controls-overlay)`가 모두 아닐 때만 버튼을 보인다.
  - 누르면 보관한 이벤트의 `prompt()`를 한 번 부른다. `userChoice`가 끝나면 이벤트를 버리고 버튼을 숨긴다.
  - 거절했으면 다음 `beforeinstallprompt`가 다시 보이게 한다.
- `appinstalled`가 오면 이벤트를 버리고 숨긴다.
- 좁은 화면에서는 `fitToolbar`의 언어·테마와 같은 목록에서 `⋯`로 접는다.
- 새 문구 `앱으로 설치`는 `core/lang`의 en·ja·zh-Hans·zh-Hant 표에 더한다.

## 4. 제외

1. Firefox·Safari·macOS·Linux 앱 창. 맨 위 줄 모드와 설치형 앱 열기는 Windows의 Chrome·Edge만 대상으로 한다.
2. 폰 홈 화면 앱과 tailnet 주소로 설치한 앱. 배치는 지금 그대로이고, 실행기는 `127.0.0.1:7470` 앱만 찾는다.
3. Chrome·Edge의 Beta·Dev·Canary와 사용자 지정 사용자 데이터 폴더. 찾지 못하면 `--app=` 창을 연다.
4. 설치 폴더가 남은 채 앱이 지워진 경우의 별도 처리. 착륙 뒤 확인에서 문제가 보이면 새 Goal로 다룬다.
5. 현재 프로필이 아닌 다른 프로필의 설치를 찾아 여는 동작과 프로필 고르기 화면.
6. 사람 클릭 없는 자동 설치(정책·레지스트리), 앱 제거 버튼, service worker·오프라인.
7. 사용자가 브라우저의 맨 위 줄 접기 버튼으로 제목 표시줄을 되살리는 경우. env 대체값으로 지금 배치가 되며 따로 막지 않는다.
8. 머리줄의 도구 구성·순서 변경과 `<title>` 문구.

## 5. Task

1. **`installed-app-open` — 실행기가 설치된 앱을 연다** (~190) — 이 설계 §0·§1(1-1~1-3)·§2, DESIGN §3(예산·§3.2 플랫폼·금지 어휘·§3.3 테스트)·§10.1·§18.2를 읽는다. Gaps: 1-1, 1-2, 1-3, 1-9(§10.1-6·§18.2 manifest 문장·TESTS `AppLaunch`·`ConsoleAppManifest`). Completion-condition tests:
   - `TestAppLaunch` 표에 임시 사용자 데이터 폴더로 다음 줄을 더한다.
     - `msedge.exe`: `Local State`가 `{"profile":{"last_used":"Profile 2"}}`이고 `Profile 2/Web Applications/Manifest Resources/<consoleAppID()>`가 있으면 `--profile-directory=Profile 2 --app-id=<id>`로 띄운다.
     - 같은 `Local State`인데 설치 폴더가 `Default`에만 있으면 `--app=http://127.0.0.1:7470/`로 띄운다.
     - `Local State`가 없고 `Default`에 설치 폴더가 있으면 `--profile-directory=Default --app-id=<id>`로 띄운다.
     - 브라우저가 `chrome.exe`인데 Edge 폴더만 있으면 `--app=`로 띄운다.
     - `Local State`가 깨진 JSON이면 창 없이 exit 1과 안내를 낸다.
     - `consoleAppID()`가 32글자 `a-p` 고정값과 같다. 이 값은 구현자가 Chromium 방식으로 한 번 계산해 리터럴로 적고, 착륙 뒤 실제 폴더 이름으로 확인한다.
   - `TestConsoleAppManifest`는 `id` `/`와 `display_override` `["window-controls-overlay"]`를 확인하고, 기존 `display` `standalone`도 유지되는지 확인한다.

   Allowed paths: `cmd/theora/app_launch.go`, `cmd/theora/app_launch_test.go`, `cmd/theora/console_write.go`, `cmd/theora/console_manifest.go`, `cmd/theora/console_manifest_test.go`, `docs/core/design/10-cli.md`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`. touches: `cmd/theora/app_launch.go`, `cmd/theora/console_write.go`, `cmd/theora/console_manifest.go`, `docs/core/design/10-cli.md`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`. deps: 없음.

   brief — why: 맨 위 줄 모드는 설치된 앱 창에서만 동작하는데 실행기·트레이는 늘 `--app=` 창을 연다. what: manifest가 맨 위 줄 모드와 고정 id를 선언하고, 실행기·트레이는 현재 프로필에 설치돼 있으면 그 앱 id로, 아니면 지금처럼 연다. how: 기존 `appWindow`·`findBrowserExecutable`·`startAppWindow`와 manifest 상수를 그대로 쓰고, 현재 프로필과 설치 여부만 브라우저 사용자 데이터 폴더의 `Local State`·설치 폴더에서 읽는다.

2. **`header-in-titlebar` — 머리줄을 창 맨 위 줄로 올린다** (~240) — 이 설계 §0·§1(1-4~1-9)·§3, DESIGN §3(§3.3 테스트·금지 어휘)·§18.2·§18.4, UI 표준 §3.7·§4, UI/UX 원칙 §7·§11을 읽는다. Gaps: 1-4, 1-5, 1-6, 1-7, 1-8, 1-9(§18.2 theme-color 문장·§18.4 머리줄 단락·UI 표준 §3.7 헤더 행과 §4 헤더·사이드바 항목·TESTS `ConsoleNavigation`). Completion-condition tests: `TestConsoleNavigation`이 새 시나리오 `cmd/theora/console_route_titlebar_test.mjs`를 돌린다. 이 시나리오는 다음을 확인한다.
   - (a) `(display-mode: window-controls-overlay)`를 참으로 바꾸면 같은 `#collapse` 노드가 `#toolbar-left` 첫 자식이 된다. 눌러 접기·펴기와 `sidebarFold` 저장이 그대로 동작하고, 거짓으로 돌리면 `.side-bottom`의 원래 자리로 돌아온다. 포커스가 버튼에 있었으면 남는다. 질의가 처음부터 거짓이면 노드는 움직이지 않는다.
   - (b) 맨 위 줄 모드에서 `#filters`의 계산된 오른쪽 여백을 키우면, 두 묶음 폭 합이 border-box 폭 − 24에는 들어가지만 content 폭에는 넘치는 상태가 된다. 이때 `fitToolbar`가 보조 도구(`#counts` 등)를 `#toolbar-menu`로 접고 `#toolbar-more`를 보인다. 모드를 끄고 여백이 12로 돌아오면 다시 펼친다. `geometrychange`만 와도 다시 판단한다.
   - (c) `beforeinstallprompt`가 오면 `preventDefault`되고 `#app-install`이 보인다. 누르면 `prompt()`가 한 번 불리고 `userChoice` 뒤 숨는다. `appinstalled`에도 숨는다. standalone이나 맨 위 줄 모드에서는 이벤트가 와도 숨은 채다.
   - (d) 테마를 적용·미리보기·복원할 때마다 `meta[name=theme-color]`의 `content`가 그때 머리줄의 계산된 바탕색과 같다.

   Allowed paths: `cmd/theora/console/index.html`, `cmd/theora/console/theme.js`, `cmd/theora/console/console.js.d/12-shell.js`, `cmd/theora/console/console.css.d/06-header.css`, `cmd/theora/console/console.css.d/48-toolbar.css`, `cmd/theora/console/views.js.d/04-icons.js`, `cmd/theora/console_route_titlebar_test.mjs`, `cmd/theora/console_dom_fixture.mjs`, `core/lang/en/base.json`, `core/lang/ja/base.json`, `core/lang/zh-Hans/base.json`, `core/lang/zh-Hant/base.json`, `docs/core/design/18-console.md`, `docs/core/ui-design-standard.md`, `docs/core/TESTS.md`. touches: `cmd/theora/console/index.html`, `cmd/theora/console/theme.js`, `cmd/theora/console/console.js.d/12-shell.js`, `cmd/theora/console/console.css.d/06-header.css`, `cmd/theora/console/console.css.d/48-toolbar.css`, `cmd/theora/console/views.js.d/04-icons.js`, `core/lang/en/base.json`, `core/lang/ja/base.json`, `core/lang/zh-Hans/base.json`, `core/lang/zh-Hant/base.json`, `docs/core/design/18-console.md`, `docs/core/ui-design-standard.md`, `docs/core/TESTS.md`. deps: `installed-app-open`.

   brief — why: 설치된 앱 창에서 제목 표시줄 한 줄을 없애고 그 자리를 도구가 쓰게 하려 한다. what: 맨 위 줄 모드에서 여닫이 버튼과 머리줄이 창 버튼을 피해 맨 위 줄을 차지하고, 남는 폭이 모자라면 `⋯`로 접으며, 빈칸으로 창을 끈다. 창 버튼 바탕은 테마를 따르고, 설치할 수 있으면 `앱으로 설치`를 보인다. how: 기존 머리줄·`sidebarFold`·`fitToolbar`·`theme.js apply`를 다시 쓰고 노드 이동은 `phoneNav`와 같은 방식으로 한다. 맨 위 줄 모드 판정은 `display-mode` 질의 하나이며, 넘침 판단은 머리줄의 실제 content 폭으로 한다.
