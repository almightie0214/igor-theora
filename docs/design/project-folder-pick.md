# 프로젝트 경로를 폴더 찾기 창으로 고른다 (project-folder-pick)

프로젝트 추가·디렉터리 바꾸기 창의 [찾아보기]가 콘솔 안 폴더 찾기 창을 열어, 드라이브와 폴더를 오가거나 새 폴더를 만든 뒤 고른 절대 경로를 경로 칸에 채우고 기존 상태 확인을 잇는다.

## 0. 결과

**처음 요청**: "프로젝트 추가의 경로는 디렉토리를 pick 할 수 있게끔 하고 싶은데? browser처럼." (첨부: 이름·경로 칸만 있는 현재 프로젝트 추가 창)

**사람이 정한 것**
- 고르는 방식: 콘솔 안 폴더 탐색 창.
  - 브라우저 기본 선택(`<input webkitdirectory>`·`showDirectoryPicker`)은 절대 경로를 주지 않아 쓰지 않는다.
  - Windows 기본 폴더 선택 창도 쓰지 않는다.
- 적용할 창: 프로젝트 추가와 디렉터리 바꾸기 둘 다.
- 시작 위치: 경로 칸 값. 칸이 비어 있으면 현재 프로젝트(콘솔을 시작한 프로젝트)의 상위 폴더. 예: `I:\project\igor-theora`면 `I:\project`.
- 없는 새 폴더: 탐색 창에 [새 폴더] 버튼을 둔다.

**결과(관찰 가능한 상태)**
- 두 창의 경로 칸 옆에 [찾아보기]가 있다. 누르면 콘솔 안에 `폴더 찾기` 창이 열린다.
- 시작 위치:
  - 경로 칸에 값이 있으면 그 폴더에서 시작한다.
  - 그 폴더를 열 수 없으면 가장 가까운 상위 폴더에서 시작한다.
  - 칸이 비어 있으면 현재 프로젝트의 상위 폴더에서 시작한다.
- 이동:
  - 하위 폴더를 누르면 그 안으로 들어가고, [위로]를 누르면 상위 폴더로 간다.
  - 가장 위에서는 드라이브 목록(`C:\`, `I:\` …)이 보인다.
  - 파일은 보이지 않고 폴더만 보인다.
- [새 폴더]:
  - 이름을 넣으면 지금 보고 있는 폴더 안에 그 폴더가 디스크에 생기고, 그 안으로 들어간다.
  - 다음 이름은 만들지 않고 이유를 보인다: 이미 있는 이름, 빈 이름, 쓸 수 없는 글자(`\ / : * ? " < > |`, `.`·`..`, 끝의 `.`).
- [선택]:
  - 지금 보고 있는 폴더의 절대 경로가 경로 칸에 채워진다.
  - 칸을 손으로 고친 것과 같은 흐름이 이어진다(이름 자동 채움, 300ms 뒤 상태 확인).
  - 직접 입력도 지금처럼 쓸 수 있다.
- 폭이 좁은 모바일 콘솔에서도 같은 순서로 쓸 수 있다.

**확인 방법**

리뷰 전 필수:
- 구현자가 attempt worktree에서 직접 돌리는 테스트다. 엔진 candidate gate의 `cmd/theora` 묶음 안에서 다시 돈다.
- 설계 때 `I:\project\igor-theora`의 main checkout(`main...origin/main`)에서 `go test ./cmd/theora -run "TestConsoleNavigation|TestProjectAdd|TestHTTPBoundary" -count=1`을 돌려 exit 0을 확인했다.
- 두 테스트:
  - `TestProjectFolders`(§3·§4, Task `folder-api`):
    - 폴더 목록 API가 폴더만 돌려주고, 드라이브 목록을 돌려주는지 확인한다.
    - 상대 경로·없는 경로·파일 경로를 거부하고, 다른 사이트 요청을 막는지 확인한다.
    - 새 폴더 API가 디스크에 폴더를 만들고, 거부할 때 디스크에 아무것도 남기지 않는지 확인한다.
  - `TestConsoleNavigation`의 `console_route_folder_picker_test.mjs`(§2, Task `folder-dialog`): [찾아보기]→폴더 이동→[새 폴더]→[선택]으로 경로 칸이 채워지고 상태 확인이 호출되는지 확인한다.

착륙 뒤 운영 관찰:
- 운영자가 [REVIEW-PROTOCOL §8](../../docs/core/REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자)에 따라 새 판본 UI를 캡처한다. 크기는 1440×900·1024×768·390×844이고 라이트·다크 둘 다다.
- 프로젝트 추가 창과 폴더 찾기 창이 다음을 지키는지 확인한다.
  - [UI 디자인 표준](../../docs/core/ui-design-standard.md) §5.10·§5.11·§9
  - [UI/UX 원칙](../../docs/core/uiux-principles.md)
- 확인한 것과 확인하지 못한 것(실제 터치·IME)을 `.theora/evidence/project-folder-pick/`에 남긴다.

## 1. 부족한 것

1-1. 경로는 직접 입력만 받는다.
- 경로 칸은 `<label>경로<input id="project-path" …></label>` 하나뿐이다(`cmd/theora/console/views.js.d/08-assistant-turn.js:37`).
- 디렉터리 바꾸기(`kind==='move'`)도 같은 칸을 쓴다(`08-assistant-turn.js:36-38`).
- **재사용할 것**: 칸의 `input` 처리기가 이름 자동 채움과 300ms 뒤 상태 확인을 한다(`cmd/theora/console/console.js.d/62-dialogs.js:50-54`, `:64-73`). [선택]이 칸 값을 바꾸고 `input` 이벤트를 보내면 이 흐름을 그대로 탄다.

1-2. 폴더 목록을 읽는 GET 경로가 없다.
- 알려진 GET 목록(`cmd/theora/console_api.go:63`)과 처리 분기(`console_api.go:267-271`)에 있는 프로젝트 경로 API는 `/api/project/inspect`뿐이다.
- 이 API는 폴더 상태(`state`·`branch`·`actions`)만 돌려주고 하위 폴더 목록은 주지 않는다(`console_api.go:553-567`, `docs/core/design/18-console.md:304`).

1-3. 새 폴더를 만드는 쓰기 경로가 없다.
- 쓰기 목록(`cmd/theora/console_write.go:77`)에서 폴더를 만드는 것은 `/project/add`·`/project/path`뿐이다.
- 이들도 추가 절차 안에서 없는 경로를 만들 뿐이다(`18-console.md:332`, `docs/core/TESTS.md:249`).

1-4. 새 경로를 보호 목록에 넣어야 한다.
- 코드: GET Sec-Fetch-Site 보호 목록은 `console_api.go:230`, POST 목록은 `console_write.go:120`.
- 문서: `18-console.md:22`, `docs/core/design/13-security.md:34`·`:36`.

1-5. 드라이브 목록을 OS 분기 없이 만들어야 한다. `runtime.GOOS`·`//go:build` 분기는 정해진 파일에서만 허용된다(`docs/core/design/03-budgets.md:35`).

1-6. DESIGN이 새 동작을 적지 않는다. 대화상자 동작은 `18-console.md:193`, HTTP 표는 `18-console.md:304`·`:332`·`:356`이다.

1-7. 테스트와 코드를 둘 자리가 정해져 있지 않다.
- `cmd/theora/console_write_contract_test.go`는 797줄이고 Go 테스트 파일 하드 상한은 900이다(`03-budgets.md:20`). 그래서 새 API 테스트는 새 파일에 둔다.
- 브라우저 시나리오는 `console_route_` 접두 파일이면 Go 목록을 고치지 않아도 `TestConsoleNavigation`이 자동으로 돌린다(`cmd/theora/browser_contract_test.go:43`, `TESTS.md:273`).
- `cmd/theora/console_api.go`는 593줄이고 production 하드 상한은 600이다(`03-budgets.md:19`).
  - 처리 코드는 새 파일에 둔다.
  - `console_api.go`에는 기존 목록 줄 안에 경로를 넣고 분기 하나(약 2줄)만 더한다.

**관찰과 제안의 구분**: 위 행 번호는 이번 설계에서 직접 연 파일이다. 아래 API 모양·오류 문구·파일 이름은 제안이다.

## 2. 화면 흐름

**경로 칸**
- `projectForm`의 add·move 경로 줄에 입력 칸과 그 오른쪽 [찾아보기] 텍스트 버튼(`data-action="folder-browse"`)을 한 줄로 둔다. 좁은 화면에서도 같은 줄이다(UI 표준 §5.5·§5.7).
- 프로젝트 창이 보내는 중에는 [찾아보기]도 비활성이다. `projectWrite`가 버튼·입력을 비활성하는 데 함께 걸린다(`62-dialogs.js:102-104`).

**폴더 찾기 창**
- [찾아보기]는 `dialogShell({title:'폴더 찾기', confirm:'선택', cancelAction:'folder-cancel', confirmAction:'folder-pick'})`(`views.js.d/10-shell.js:1`)로 `<dialog id="folder-dialog">`를 연다.
- 프로젝트 창 위에 `showModal`로 열며, 프로젝트 창과 그 입력은 그대로 남는다.
- 본문은 위에서 아래로 다음 순서다.
  1. 지금 경로 한 줄(`#folder-path`). 드라이브 목록이면 `드라이브`.
  2. 도구 줄: [위로] [새 폴더].
  3. 새 폴더 줄(평소 숨김): 이름 입력 + [만들기] + [취소].
  4. 폴더 목록(`#folder-list`): 행 버튼 하나가 폴더 하나. 폴더가 없으면 `하위 폴더 없음`.
  5. 오류 줄(`#folder-error`, `role="alert"`).
- 목록 행은 UI 표준 §5.10 항목 모양이다. 본문만 스크롤하고 제목과 [취소] [선택] 줄은 고정한다(§5.11).

**시작 위치**
- 시작 경로 `p`는 경로 칸 값을 trim한 것이다.
  - 칸이 비면 `state.projects`의 `current` 행 `path`의 상위다(`18-console.md:303`의 `current`).
  - 그런 행이 없으면 `''`(드라이브 목록)이다.
- `p` 읽기가 실패하면(없음·파일·상대 경로·읽기 오류) `folderParent(p)`로 한 단계 올려 다시 읽는다. `''`에 닿으면 드라이브 목록을 읽는다.
- `folderParent`의 규칙:
  - 끝 구분자를 떼고 마지막 `/`·`\` 앞까지 자른다.
  - `X:`만 남으면 `X:\`, 앞이 비면 `/`, 더 자를 수 없으면 `''`이다.
  - 매 단계 문자열이 짧아지므로 반드시 끝난다.
- 이 위로 올리기는 시작할 때만 한다.

**이동**
- 폴더 행을 누르면 그 행의 `path`를 읽는다.
- [위로]는 응답의 `parent`를 읽는다. `''`이면 드라이브 목록이다.
- 이동 중 실패하면 지금 목록을 그대로 두고 오류 줄에 서버 이유를 보인다.
- 읽기마다 serial을 올리고 마지막 요청의 응답만 반영한다.
- 드라이브 목록에서는 [위로]·[새 폴더]·[선택]이 비활성이다.

**새 폴더**
- [새 폴더]는 이름 줄을 보이고 입력에 포커스를 준다.
- [만들기] 또는 Enter는 `/project/folder`에 `{path:<지금 경로>, name}`을 한 번 보낸다. 보내는 동안 [만들기]는 비활성이다.
- 성공하면 이름 줄을 숨기고, 응답의 `path`를 읽어 그 안으로 들어간다.
- 실패하면 이름 줄·입력 값을 남기고 오류 줄에 서버 이유를 보인다.
- 이름 줄의 [취소]는 줄만 숨긴다.

**선택·닫기**
- [선택]:
  1. `#project-path` 값을 지금 경로로 바꾸고 `input` 이벤트를 보낸다.
  2. 1-1의 기존 처리기가 이름 자동 채움과 300ms 뒤 `/api/project/inspect` 한 번을 한다.
  3. 폴더 찾기 창을 닫고 포커스를 경로 칸에 준다.
- [취소]·Esc: 경로 칸을 바꾸지 않고 닫는다. 포커스는 [찾아보기]로 돌아간다(UI/UX 원칙 0의 연속성).

**소유**
- 화면 제어: 새 조각 `console.js.d/63-folder-picker.js`. 동작 이름은 `folder-*`이고 `onAction`으로 처리기를 하나씩 등록한다.
- 표현: `views.js.d/08-assistant-turn.js`의 `projectForm` 옆 함수.
- 모양: `console.css.d/54-dialogs.css`.

## 3. 폴더 목록 API

`GET /api/project/folders?path=<절대 경로 또는 빈 값>`

**query**
- `path` 하나만 정확히 한 번 받는다. 그 밖은 400이다.
- `/api/project/inspect`와 같은 규칙이다(`console_api.go:554-560`).

**빈 값: 드라이브 목록**
- 응답은 `{path:"", parent:"", folders:[{name,path}]}`이다.
- 후보는 `/`와 `A:\`…`Z:\`이다. `filepath.IsAbs(후보)`이고 `os.Stat`이 폴더인 것만 남긴다.
- Windows에서 `/`는 절대 경로가 아니고 Linux에서 `C:\`는 절대 경로가 아니다. 그래서 OS 분기 없이(§3.2) 각 OS의 뿌리만 남는다.
- 항목의 `name`과 `path`는 같은 뿌리 문자열이다.

**절대 경로: 하위 폴더 목록**
- `filepath.Clean`한 경로를 `os.ReadDir`로 읽고 `IsDir()`인 항목만 남긴다.
  - 링크는 따라가지 않는다.
  - 숨김 여부는 거르지 않는다.
- 대소문자를 무시한 이름순으로 정렬한다. 같으면 원래 이름순이다.
- 응답은 `{path, parent, folders:[{name, path:filepath.Join(path,name)}]}`이다.
- `parent`는 `filepath.Dir(path)`이다. 그 값이 `path`와 같으면(뿌리) `""`이다.

**실패**

| 입력 | 응답 |
| --- | --- |
| 상대 경로 | 400 `path must be an absolute project path` (`consoleProjectPathError` 재사용, `console_write.go:203-208`) |
| 없음 | 404 `폴더가 없습니다` |
| 폴더가 아님 | 400 `폴더가 아닙니다` |
| 그 밖의 읽기 실패 | 500 `폴더를 읽지 못했습니다: <원인>` |

**경계**
- 파일을 쓰지 않고 Fetch를 부르지 않는다.
- 처리 함수는 새 파일 `cmd/theora/project_folders.go`에 두고 `consoleListedAPI`에서 분기한다.

## 4. 새 폴더 API

`POST /project/folder` `{path,name}` → 200 `{path:<만든 폴더의 절대 경로>}`

**본문**
- `decodeConsole`로 엄격하게 해석한다. 모르는 키는 400이다.
- 출처를 받지 않는 쓰기이므로 다른 출처의 `?project`는 기존 경계에서 400이다(`18-console.md:356`).

**`path` 검사(순서대로)**
1. `consoleProjectPathError`
2. `os.Stat`이 폴더인지 본다. 없으면 400 `폴더가 없습니다`, 폴더가 아니면 400 `폴더가 아닙니다`.

**`name` 검사**
- 앞뒤 공백을 뗀다.
- 비면 400 `폴더 이름을 입력하세요`.
- 다음이 있으면 400 `폴더 이름에 쓸 수 없는 글자가 있습니다`: `.`·`..`, `\ / : * ? " < > |`, 제어 문자, 끝의 `.`.
- 이 규칙은 모든 OS에서 같다. 구분자와 `..`를 막으므로 `filepath.Join(path,name)`은 늘 `path` 바로 아래다.

**생성**
- `os.Mkdir(filepath.Join(path,name), 0o755)` 한 번이다. `MkdirAll`이 아니므로 중간 폴더를 만들지 않는다.
- `fs.ErrExist`면 400 `이미 있는 이름입니다`.
- 그 밖의 실패는 500 `폴더를 만들지 못했습니다: <원인>`. OS가 따로 거부하는 이름(예: 장치 이름)도 이 경로로 원인을 보인다.
- 모든 검증은 생성 전에 끝나므로, 거부된 요청은 디스크에 아무것도 남기지 않는다.

**처리 위치**: `project_folders.go`에 두고 `consoleControl.configuration`에서 분기한다.

## 5. 보안·경계

- **권한 범위**: 두 경로는 콘솔에 닿을 수 있는 사람(로컬 또는 같은 tailnet, §18.2)에게 PC 폴더 이름을 보여 주고 빈 폴더를 만들게 한다.
  - 지금도 `/project/add`는 임의 경로에 폴더를 만들고, `/api/project/inspect`는 임의 경로 상태를 읽는다.
  - 새 경로는 이와 같은 범위이며 그보다 넓지 않다.
- **Sec-Fetch-Site**:
  - `GET /api/project/folders`는 `consoleReadSite`의 보호 목록(`console_api.go:230`)에 넣는다.
  - `POST /project/folder`는 `consoleWriteFetch`(`console_write.go:120`)에 넣는다.
  - 둘 다 Sec-Fetch-Site가 있으면 빈 값·`same-origin`·`none`만 받는다. 다른 값은 403이다.
- **그 밖**: POST의 Host·Origin·크기 검사는 모든 쓰기와 같다.
- **문서**: DESIGN §13.3의 민감 GET·POST 목록과 §18.2의 보호 목록을 같은 Task에서 고쳐 쓴다.

## 6. 실패·동시 동작

- 폴더 찾기 창에서 늦게 온 응답은 serial로 버린다.
- 새 폴더를 만든 직후 같은 이름이 생기는 경합은 `os.Mkdir`의 `ErrExist`로 400이 된다.
- 폴더 찾기 창이 열린 동안 프로젝트 창은 남는다. 폴더 찾기 창은 경로 칸 말고는 아무 입력도 바꾸지 않는다.
- 목록 읽기는 개수를 제한하지 않는다. 큰 폴더는 응답이 커질 수 있다. 측정한 상한이 없어 숫자를 정하지 않는다.
- 연결이 끊긴 네트워크 드라이브는 OS가 응답할 때까지 드라이브 목록이 늦을 수 있다.

## 7. 확인 방법 (Task별)

- `folder-api`, 리뷰 전 필수: `TestProjectFolders`(§3·§4·§5)와 TESTS.md 계약 줄.
- `folder-dialog`, 리뷰 전 필수: `TestConsoleNavigation`의 새 시나리오(§2)와 TESTS.md ConsoleNavigation 문장.
- 착륙 뒤 운영 관찰: §0의 REVIEW-PROTOCOL §8 화면 검수. 운영자가 실제 콘솔에서 하고, 증거는 `.theora/evidence/project-folder-pick/`에 둔다.

## 8. 하지 않는 것

8-1. 폴더 이름 바꾸기·지우기.

8-2. 숨김 폴더 켜고 끄기, Windows 숨김 속성 판정. 판정에 플랫폼 분기가 필요하다(§3.2).

8-3. Windows 기본 폴더 선택 창, 브라우저 기본 폴더 선택.

8-4. 링크·junction을 따라가 폴더로 보이기.

8-5. 목록 개수 상한·페이지·찾기 칸.

8-6. 최근 경로 기억, 즐겨찾기, 파일 보기.

8-7. 다른 창(Goal 추가·설정의 작업 폴더)에 [찾아보기] 붙이기.

## 9. Task

1. **`folder-api` — 폴더 목록과 새 폴더 API를 연다** (약 280줄) — 설계 §3·§4·§5·§6. 부족한 것: 1-2, 1-3, 1-4, 1-5, 1-6(§13.3·§18.2·§18.11), 1-7(API 테스트 자리).
   - 완료 조건 테스트: 새 파일 `cmd/theora/project_folders_contract_test.go`의 `TestProjectFolders`가 다음을 단언한다.
     - `t.TempDir()`에 하위 폴더 `b`·`A`와 파일 `f.txt`를 두고 목록을 읽으면 `folders`가 `[A,b]`의 이름·`filepath.Join` 경로뿐이다(파일 없음). `path`는 Clean 값, `parent`는 `filepath.Dir`이다.
     - 빈 `path`는 `parent:""`이다. 목록에 `t.TempDir()`을 `filepath.Dir`로 끝까지 올린 뿌리가 `name==path`로 들어 있다.
     - 그 뿌리를 읽으면 `parent:""`이다.
     - 상대 경로 400, 없는 경로 404, 파일 경로 400, `path` 누락·두 번·모르는 query 400.
     - `Sec-Fetch-Site: cross-site` GET은 403이다. 같은 헤더의 POST도 403이며 폴더가 생기지 않는다.
     - POST `{path:tmp,name:"new"}`는 200 `{path:tmp/new}`이고, `os.Stat`으로 폴더가 실제로 있다.
     - 다음은 모두 400이고, 각각 tmp의 항목 목록이 요청 전과 같다: 이미 있는 이름·빈 이름·공백만·`..`·`a/b`·`a\b`·`a:b`·`x.`·없는 `path`·상대 `path`·모르는 키.
     - `docs/core/TESTS.md`의 `## cmd/theora`에 `ProjectFolders — … — DESIGN §18.11·§13.3` 줄을 더한다.
   - 변경 허용 경로: `cmd/theora/project_folders.go`, `cmd/theora/project_folders_contract_test.go`, `cmd/theora/console_api.go`, `cmd/theora/console_write.go`, `docs/core/TESTS.md`, `docs/core/design/18-console.md`, `docs/core/design/13-security.md`.
   - touches: `cmd/theora/project_folders.go`, `cmd/theora/console_api.go`, `cmd/theora/console_write.go`, `docs/core/design/18-console.md`, `docs/core/design/13-security.md`.
   - deps: 없음.

   brief:
   - 왜: 브라우저는 절대 경로를 알려주지 않으므로 폴더 목록과 새 폴더 생성을 엔진이 해야 한다.
   - 무엇을: `GET /api/project/folders`와 `POST /project/folder`를 보호 경계 안에 연다. 드라이브 목록은 OS 분기 없이 만든다.
   - 어떻게:
     - `projectInspectAPI`와 같은 query 검사와 `consoleProjectPathError`를 재사용한다.
     - 처리는 새 `project_folders.go`에 둔다.
     - `console_api.go`(593줄)는 기존 목록 줄에 경로를 넣고 분기 하나만 더한다.
     - `console_write.go`는 `consoleWritePath`·`consoleWriteFetch`·`action`·`configuration`에 경로를 더한다.
     - DESIGN을 제자리에서 고쳐 쓴다: §18.2 보호 목록, §18.11 GET·POST 표와 출처를 받지 않는 쓰기 목록, §13.3 민감 GET·POST 목록.

2. **`folder-dialog` — 경로 칸에 폴더 찾기 창을 붙인다** (약 300줄) — 설계 §2·§6. 부족한 것: 1-1, 1-6(§18.8), 1-7(브라우저 시나리오 자리).
   - 완료 조건 테스트: 새 시나리오 `cmd/theora/console_route_folder_picker_test.mjs`(`TestConsoleNavigation`이 자동으로 돈다)가 가짜 fetch로 다음을 단언한다.
     - 프로젝트 추가 창의 [찾아보기]가 `folder-dialog`를 연다. 칸이 비어 있으면 첫 요청이 `current` 프로젝트 경로의 상위다.
     - 칸이 없는 경로이면 404 뒤 상위 경로로 다시 요청하고 그 목록을 그린다(요청 순서 단언).
     - 폴더 행을 누르면 그 `path`로, [위로]는 `parent`로 요청하고 목록을 바꾼다. 두 요청이 겹치면 마지막 응답만 남는다.
     - 드라이브 목록(`path:""`)에서는 [위로]·[새 폴더]·[선택]이 비활성이다.
     - [새 폴더]+이름+[만들기]가 `/project/folder`에 `{path,name}`을 한 번 보낸다. 성공하면 응답 `path` 목록으로 들어간다. 400이면 이름 입력 값·오류 문구가 남고 목록은 그대로다.
     - [선택]의 결과:
       - `#project-path`가 지금 경로로 바뀌고, 고치지 않은 이름 칸이 채워진다.
       - 300ms 뒤 `/api/project/inspect`가 그 경로로 한 번 불린다.
       - 폴더 찾기 창은 닫히고 프로젝트 창은 열린 채이며, 포커스는 경로 칸에 있다.
     - [취소]·Esc는 칸을 바꾸지 않고 포커스를 [찾아보기]로 돌린다.
     - 디렉터리 바꾸기 창에도 [찾아보기]가 있다. 채워진 현재 경로에서 시작하고, [선택]이 칸을 바꾸고 상태 확인을 부른다.
     - `docs/core/TESTS.md`의 ConsoleNavigation 문장에 이 동작을 더한다.
   - 변경 허용 경로: `cmd/theora/console/views.js.d/08-assistant-turn.js`, `cmd/theora/console/console.js.d/62-dialogs.js`, `cmd/theora/console/console.js.d/63-folder-picker.js`, `cmd/theora/console/console.css.d/54-dialogs.css`, `cmd/theora/console_route_folder_picker_test.mjs`, `cmd/theora/console_dom_fixture.mjs`, `docs/core/TESTS.md`, `docs/core/design/18-console.md`.
   - touches: `cmd/theora/console/views.js.d/08-assistant-turn.js`, `cmd/theora/console/console.js.d/62-dialogs.js`, `cmd/theora/console/console.js.d/63-folder-picker.js`, `cmd/theora/console/console.css.d/54-dialogs.css`, `docs/core/design/18-console.md`.
   - deps: `folder-api`.

   brief:
   - 왜: 사람은 경로를 외워 치지 않고 폴더를 눌러 고르고 싶다.
   - 무엇을: add·move 경로 칸 옆 [찾아보기]와 콘솔 안 폴더 찾기 창(이동·위로·드라이브·새 폴더·선택)을 만든다.
   - 어떻게:
     - `dialogShell`로 프로젝트 창 위에 `<dialog>`를 연다.
     - `folder-api`의 두 경로를 `get`·`post`로 부른다.
     - [선택]은 칸 값을 바꾸고 `input` 이벤트를 보내, 기존 `bindProjectDialog`의 이름 채움과 상태 확인을 재사용한다.
     - 모양은 UI 표준 §5.5·§5.7·§5.10·§5.11, 동작은 UI/UX 원칙 0(연속성)·7을 따른다.
     - DESIGN §18.8 `프로젝트와 사용량` 문단을 제자리에서 고쳐 쓴다.
