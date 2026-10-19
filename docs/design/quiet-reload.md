# 콘솔 파일이 바뀐 때만 다시 열고, 숨긴 탭에서 미리 연다 (quiet-reload)

## 0. 결과

사용자 요청(2026-10-19): Task 화면을 켜 두고 다른 일을 하다 돌아오면 가끔 빈 헤더·skeleton이 잠깐 보인 뒤 테이블이 다시 그려진다. 필요한 부분만 다시 읽고, 꼭 다시 열어야 하면 사용자가 보지 않을 때 해 둔다.

- 엔진 코드만 바뀐 착륙·같은 바이너리의 UI 재시작에서는 페이지를 다시 열지 않는다. 데이터는 지금처럼 SSE로 갱신된다.
- `console.css`만 바뀌면 stylesheet만 바꿔 끼운다. 페이지는 다시 열지 않는다.
- JS·HTML 등 그 밖의 콘솔 파일이 바뀌면 다시 연다. 탭이 숨겨져 있으면 숨긴 채 바로 다시 열고 첫 화면까지 그려 두어, 복귀할 때 skeleton이 보이지 않는다.
- 확인: 콘솔 테스트에서 (1) 같은 파일 hash의 다른 `ui_revision`·UI 재시작은 리로드 0회, (2) style hash만 다르면 리로드 0회이고 새 stylesheet로 바뀜, (3) page hash가 다르면 보이는 탭·숨긴 탭 모두 그 snapshot에서 리로드 1회, (4) 숨긴 채 시작한 페이지가 첫 base로 보드를 그린다.

### 관측 (2026-10-19, 이 세션의 코드 확인)

- `cmd/theora/console_snapshot.go:505`의 `ui_revision`은 `engine.BinaryRevision()`(바이너리 커밋)이다. 콘솔 파일은 `console_api.go:20`의 `//go:embed console/*`로 바이너리에 들어 있다.
- `console.js` `paintPush`는 `[ui_revision, ui_pid]`가 처음 본 값과 다르면 `location.reload()`한다. 이 비교는 `document.hidden`이면 return하는 줄 뒤에 있다.
- `connectScreen`은 탭이 숨겨지면 `/events`를 닫는다. 복귀해서 새 `base`를 받을 때에야 바뀐 판본을 보고 리로드한다. 사용자가 본 skeleton은 그 리로드의 첫 화면(`$('content').innerHTML=V.skeleton()`과 index.html의 빈 헤더)이다.
- `ui_pid` 비교는 같은 바이너리 UI 재시작 뒤 `UI 재시작 중` 토스트가 남지 않도록 더한 것이다(console-regroup 설계). 같은 바이너리라 JS는 같다.

## 1. 부족한 것

1. 판본이 바이너리 커밋이라 콘솔 파일이 같은 착륙에서도 리로드한다.
2. `ui_pid`가 바뀌면 같은 파일이어도 리로드한다. 토스트를 닫는 데는 리로드가 필요 없다.
3. CSS만 바뀌어도 페이지 전체를 다시 연다.
4. 숨긴 탭은 연결이 없어 판본 변화를 모르고, 복귀 순간 리로드한다. 숨긴 채 시작한 페이지는 hidden 검사로 첫 화면을 그리지 않는다.

## 2. Task

### quiet-reload — 콘솔 파일 hash로 다시 열기를 정하고 숨긴 탭에서 미리 연다

읽을 것: 본 설계 §0~2, DESIGN §18.3(`docs/core/design/18-console.md` 화면 데이터·구독·갱신 문단)과 §18의 snapshot engine 필드 문단, §15.6 UI 수명(`docs/core/design/15-engine.md`).

서버:
- UI 프로세스는 embed된 `console/*`에서 두 hash를 한 번 계산한다. `ui_style`은 `console.css` 내용의 sha256, `ui_page`는 `console.css`를 뺀 나머지 파일 전부의 이름과 내용을 경로 순서로 이은 sha256이다(hex). snapshot `engine`에 두 필드를 싣고 `ui_pid`는 지운다. `ui_revision`은 엔진 메뉴 툴팁 표시용으로 그대로 둔다.

브라우저(`console.js`):
- 처음 본 `ui_page`·`ui_style`을 기억한다. `ui_revision`·`ui_pid`는 비교하지 않는다.
- 판본 비교는 `paintPush`의 `document.hidden` return보다 앞에 둔다. `ui_page`가 다르면 숨김 여부와 관계없이 지금처럼 한 번만 `location.reload()`한다.
- `ui_page`가 같고 `ui_style`만 다르면 `/static/console.css?v=<ui_style>` `<link>`를 기존 link 뒤에 넣고, 새 link의 load 뒤에 기존 link를 지운다. 바꾸는 사이에 스타일 없는 화면이 보이지 않게 하려는 것이다. 페이지는 다시 열지 않는다. 서버는 `/static/console.css`를 path로 찾으므로 query는 그대로 무시된다.
- 탭이 숨겨져도 현재 출처 `/events`는 닫지 않는다. 숨긴 동안 그리기와 패널 GET을 건너뛰는 지금의 hidden 검사는 유지한다. `log` 사건(`screenLog`, 설계·비서의 `design.log` 포함)도 숨긴 동안은 처리하지 않는다. `rows`는 지금처럼 snapshot에 합치고 그리기만 건너뛴다. 외부 출처 구독(`syncPolling`)은 지금처럼 숨기면 닫고 복귀하면 다시 연다.
- 복귀(`visibilitychange`로 보이게 됨)하면 현재 snapshot으로 `paintPush`를 한 번 하고, 보이는 패널을 base 읽기(`readPanels({project:currentProject()},true)`)로 한 번 다시 읽는다. 숨긴 동안 건너뛴 `tables` 무효화와 로그를 채우기 위해서다. 지금 base 읽기는 열린 상세 로그를 cursor(`after`) 뒤부터 `loadLog`로, 설계·비서 로그를 `design.refreshLogs`로 읽으므로 그 경로를 그대로 쓴다.
- 숨긴 채 시작한 페이지(숨긴 탭에서 리로드한 경우)도 첫 base는 보이는 탭과 같이 그린다. 첫 그리기 전에는 hidden 검사로 건너뛰지 않는다.
- `ui` SSE 안내(`UI 재시작 중`)는 새 `base`를 받으면 닫는다. 같은 바이너리 재시작은 재연결 base로 닫히고, 다른 page hash면 그 base에서 리로드한다.
- 생산 변경 예상: Go 약 15줄, JS 약 20~30줄. 새 dependency·timer·polling·설정은 더하지 않는다. 옛 탭은 새 UI의 `ui_revision`이 달라 한 번 리로드되어 새 JS를 받으므로 전환 코드를 두지 않는다.

테스트:
- `ui_pid`를 쓰는 기존 검사(`console_rows_test.mjs`의 pid 리로드, `console_engine_menu_test.mjs`의 같은 revision pid 리로드, `console_restart_test.mjs`의 `ui_revision` 리로드)를 `ui_page`·`ui_style` 기준으로 바꾼다. 같은 page·다른 `ui_revision`/재연결 base → 리로드 0회·`ui` 안내 닫힘, 다른 style → 리로드 0회·새 link, 다른 page → 리로드 1회.
- `console_project_route_test.mjs`의 hidden 검사에 다음을 더한다. 숨겨도 현재 출처 stream이 닫히지 않는다. 숨긴 동안 다른 `ui_page`의 rows가 오면 리로드 1회이고, 같은 page의 rows·log는 DOM을 바꾸지 않고 GET도 없다. 복귀하면 그 변경과 로그가 그려진다. 숨긴 채 시작한 페이지는 첫 base로 보드를 그린다(기존 fixture로 가능한 범위).
- Go 테스트는 더하지 않는다. `cmd/theora` Go 테스트 줄은 측정 10,214로 상한 10,215(`core/policy/tests_test.go`)에 닿아 있다. 서버 필드는 `.mjs` 검사의 fixture와 착륙 뒤 운영자 확인으로 본다. 전체 검사는 gate가 한다.

DESIGN:
- §18.3: "숨긴 탭은 연결을 닫고 복귀하면 새 base를 받는다"를 현재 동작으로 고친다. 현재 출처 연결은 유지하고 그리기·패널 읽기만 쉰다. 외부 출처 구독은 닫는다. 복귀하면 다시 그리고 보이는 패널을 읽는다. "UI revision 또는 UI pid가 바뀌면 페이지를 다시 읽는다…" 문단도 page·style hash 규칙, 숨긴 탭에서도 바로 다시 열기, 첫 base 그리기, `ui` 안내 닫기로 고친다.
- §18 snapshot engine 필드 목록에서 `ui_pid`를 `ui_page`·`ui_style`로 바꾼다.

변경 허용 경로:
- `cmd/theora/console_snapshot.go`
- `cmd/theora/console/console.js`
- `cmd/theora/console_restart_test.mjs`
- `cmd/theora/console_rows_test.mjs`
- `cmd/theora/console_engine_menu_test.mjs`
- `cmd/theora/console_project_route_test.mjs`
- `cmd/theora/restart_dom.mjs`
- `cmd/theora/rows_dom.mjs`
- `docs/core/design/18-console.md`

touches: `cmd/theora/console_snapshot.go`, `cmd/theora/console/console.js`, `docs/core/design/18-console.md`. deps: 없음.

완료 조건:
- 실제 `console.js` 실행 테스트에서 다음을 확인한다.
  - 같은 page·style이면 `ui_revision`이 달라도, 재연결 base여도 리로드 0회이고 `ui` 안내가 닫힌다.
  - style만 다르면 리로드 0회이고 `?v=<ui_style>` link로 바뀐 뒤 옛 link가 지워진다.
  - page가 다르면 보이는 탭과 숨긴 탭 모두 리로드 1회다.
- 숨김 동안 현재 출처 stream은 열려 있고 rows·log에 따른 DOM 변경·GET은 0회다. 복귀하면 그 사이 변경과 로그가 그려진다.
- 숨긴 채 시작한 페이지가 첫 base로 화면을 그린다.

brief — 왜: 판본이 바이너리 커밋·pid라서 콘솔 파일이 같아도 리로드하고, 숨긴 탭은 복귀 순간에 리로드해 사용자에게 빈 헤더·skeleton이 보인다. 무엇을: 콘솔 파일 hash(page·style)로 리로드·CSS 교체·무동작을 정하고, 숨긴 탭도 연결을 유지해 숨긴 채 미리 리로드하고 첫 화면을 그려 둔다. 어떻게: snapshot engine에 embed 파일 hash 두 개를 싣고, `paintPush`의 판본 비교를 hidden 검사 앞으로 옮기고, 숨김 때 현재 출처 `/events`를 닫지 않으며 복귀 때 한 번 다시 그린다.

## 3. 착륙 뒤 운영자 확인

- `/api/snapshot`의 `engine`에 `ui_page`·`ui_style`이 있고 `ui_pid`가 없으며, `ui_style`이 실행 바이너리의 `console.css` sha256과 같은지 본다.
- 콘솔 파일을 바꾸지 않은 착륙 뒤 Task 화면이 다시 열리지 않는지 본다.
- 콘솔 JS가 바뀐 착륙이 있으면, 숨긴 탭으로 돌아왔을 때 skeleton 없이 최신 화면이 떠 있는지 본다.
- 브라우저가 오래 숨긴 탭을 얼리거나 버리면(절전 탭·메모리 세이버) 이 Goal로는 가려지지 않는다. 그때도 skeleton이 보이면 마지막 화면을 `sessionStorage`로 복원하는 후속을 정한다.
