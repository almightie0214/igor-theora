## 18. 콘솔

### 18.1 지위와 책임

콘솔은 `cmd/theora`가 제공하는 로컬 운영 화면이다. 여러 프로젝트의 진행을 읽되, 엔진 프로세스·설정·계정·받은편지함의 운영 대상은 콘솔을 시작한 프로젝트다. Task 실행 선택만 등록된 다른 프로젝트에도 전달할 수 있다. 조회 범위와 쓰기 대상을 구별해야 동명 Goal·Task를 잘못 조작하지 않는다.

- 색·글꼴·치수·컴포넌트 외형은 [UI 디자인 표준](../ui-design-standard.md), 동작·정보 구조·컨트롤 선택·맥락 보존은 [UI/UX 원칙](../uiux-principles.md)이 정한다. 이 장은 데이터·HTTP·실행 제어와 화면의 연결을 정한다. 시각 값을 여기에 중복하지 않는다.
- 실행 전이·선행 범위는 §4, 저장은 §5, 계정·provider는 §8, 설정 파일은 §11, 프로세스 시작·교체는 §15가 정한다. 알림 내용·숨김·Telegram은 §19, 설계 대화·첨부·등록은 §20을 따른다. 콘솔 검사 원칙은 §14에 있다.
- 화면은 번들 HTML·CSS·vanilla JavaScript로 구성한다. 표 골격·열 크기 조절은 `table.js`, 행·그룹·정렬은 화면 코드가 소유한다. ELK도 로컬 자산으로 제공한다. 화면을 그리기 위해 CDN에 접속하지 않는다.

구현의 경계는 [HTTP 라우터](../../../cmd/theora/console_api.go), [화면 제어](../../../cmd/theora/console/console.js), [표현 함수](../../../cmd/theora/console/views.js)에 있다.

### 18.2 서버와 요청 경계

`theora ui`는 기본 `127.0.0.1:7470`에서 별도 UI 프로세스로 동작한다. 엔진과 별개이므로 엔진이 꺼져도 저장된 상태·로그를 읽고 설정과 계정을 관리할 수 있다. 프로세스 수명과 공유 포트 처리는 §15를 따른다.

- Host는 실제 리슨 포트의 `127.0.0.1:<port>` 또는 `localhost:<port>`, 또는 `.ts.net`으로 끝나는 포트 없는 이름을 받는다. 같은 tailnet의 `tailscale serve`가 브라우저가 보낸 Host를 그대로 넘기므로 폰은 `https://<pc>.<tailnet>.ts.net`으로 접속한다(serve의 HTTPS 443만 받고 `--http=<port>`·`--https=<port>`는 받지 않는다). POST의 Origin이 있으면 단일 값이고 로컬 두 Host에는 `http://<Host>`, `.ts.net` Host에는 `https://<Host>`여야 한다. 맞지 않으면 403이다. `.ts.net` 이름은 Tailscale이 관리하는 DNS라 rebinding 페이지가 그 이름을 loopback으로 풀리게 할 수 없고, 그래서 이것이 원격 접근의 근거다. `Tailscale-Funnel-Request` 헤더가 있는 요청은 serve가 공개 인터넷 요청에만 붙이며 들어오는 같은 이름 헤더는 지우므로 Host와 무관하게 localhost 예외보다 먼저 403이다. Origin이 없는 로컬 요청도 받는다. 운영자는 PC에서 `tailscale serve --bg 7470`을 실행하고 폰에서 `https://<pc>.<tailnet>.ts.net/`을 연다.
- 모든 응답은 `Cache-Control: no-store`, 기본 CSP는 `default-src 'self'`다. 허용 경로와 메서드를 명시하고 모르는 경로는 404, 다른 메서드는 `Allow`와 405를 준다. 화면 경로는 GET이며 `/settings/roles`는 GET과 POST를 함께 받는다.
- API의 JSON 오류는 줄바꿈을 제거한 `{error}`다. `/execution`은 접수 여부를 잃지 않도록 오류에도 명령 응답 필드를 유지한다.
- form POST는 `/task/answer`, `/task/retry`, `/task/tell`, `/task/grant`, `/goal/close`다. `application/x-www-form-urlencoded` 본문만 해석하고 query와 합치지 않는다. 중복·미지 필드, 필수 값 누락을 거부한다. 허용 필드는 answer·tell의 `task,text`, retry의 `task`, grant의 `task,reason`, close의 `goal,reason`이다.
- 나머지 쓰기는 JSON 객체다. 기본 64 KiB, `/design/send`와 `/design/queue/edit`·`/inbox/dismiss`는 16 MiB까지 받는다. 미지 필드·후행 JSON을 거부한다. 실행 명령은 중복 필드와 null도 거부한다.
- `Sec-Fetch-Site`가 있으면 빈 값·`same-origin`·`none`만 허용하는 경로가 있다. GET은 `/api/assistant/avatar`, `/api/design/*`, `/api/mcp`, `/api/settings`, `/api/settings/models`, `/api/settings/budget`, `/api/settings/cache`다. 대화 상세·stream·첨부도 모두 보호한다. POST는 `/execution`, `/mcp/add`, `/mcp/delete`, `/task/approve_run`, `/compare/add`, `/run/goal`, `/retro/run`, `/settings/*`, `/design/*`다. 모든 POST에 이 검사가 있다고 간주하지 않는다.

`/static/`은 `console.css`, `console.js`, `views.js`, `design.js`, `graph.js`, `table.js`, `execution.js`, `elk.bundled.js`, `elk-license.txt`만 제공한다. CSS·JavaScript·라이선스는 각각의 MIME으로 보내며 그 밖의 이름은 404다. `/visual`은 별도 HTML과 CSP를 갖는다(18.6).

요청 검증은 [ui.go](../../../cmd/theora/ui.go), [쓰기 디스패치](../../../cmd/theora/console_write.go), [출처별 상세·쓰기 경계](../../../cmd/theora/console_project_detail.go)에 모여 있다.

### 18.3 출처와 화면 갱신

#### 출처별 읽기

서버는 시작 프로젝트와 프로젝트 registry를 합쳐 경로 중복을 제거한다. 출처 ID는 정규화한 경로의 해시이고 이름·목록 순번이 아니다. 클라이언트의 ID를 서버에서 해석하며 클라이언트가 보낸 파일 경로를 열지 않는다. DB가 프로젝트 밖으로 향하는 경우도 거부한다.

출처별 조회는 읽기 전용 연결을 사용하여 DB를 만들거나 스키마를 적용하지 않는다. 읽을 수 없는 출처는 오류로 남기고 나머지를 제공하며 `partial`·`registry_error`로 일부 결과임을 알린다. 시작 프로젝트는 registry 읽기가 실패해도 목록에 남는다. 상세·로그의 `project` query는 한 번만 받고, 분리한 뒤 나머지를 리소스의 엄격한 parser로 넘긴다. 출처가 없는 상세 링크는 시작 프로젝트를 뜻한다.

브라우저의 Task 키는 프로젝트/Goal/Task, Goal·접힘·그래프 캐시 키는 프로젝트/Goal이다. 그래프는 출처별로 계산하고 프로젝트 사이 간선을 만들지 않는다. 목록의 `project`와 상세의 `source`는 별개이며 URL이 검색·보기·페이지·정렬·상세 출처의 기준이다.

#### 변경 전달

화면 데이터는 `/events`의 SSE로 받는다. 처음에는 `base`, 이후에는 `rows`·`log`·`tables`를 보낸다. 서버의 변경 허브는 커밋된 변경을 출처와 표 이름으로 묶는다. `projects`, `run.state`, `inbox.hidden`, `login`은 파일·등록·프로세스 변경을 나타내는 특수 이름이다. wake 연결의 성립·끊김은 그 출처의 `run.state` 변경과 `engine` 신호를 만들고, tick 바이트는 버린다. tick마다 화면을 다시 읽지 않는다.

| SSE 이벤트 | 데이터와 소비 방식 |
|---|---|
| `base` | `{sources:[{project,snapshot,after}]}`. 새 연결마다 출처별 현재 화면과 이벤트 cursor를 읽는다. 현재 출처에는 engine·control·inbox·judge와 등록 표 순서의 providers({id,name,login,key})도, 외부 출처에는 그 출처의 행·개수·execution이 온다. |
| `rows` | `project`와 바뀐 머리 필드·행, `removed`의 삭제 행 키. tasks·goals·graph_tasks·goal_tasks는 키별 병합하고 나머지 필드는 교체한다. 내용이 같은 값은 보내지 않는다. |
| `log` | `{project,goal,task,runs,after}`. 바뀐 run 머리와 cursor 뒤의 요약 이벤트를 보낸다. 선택한 Task나 해당 설계 대화의 로그에만 적용한다. |
| `tables` | `{project,tables}`. 상세·완료·사용량·비교·설정 등 현재 보이는 패널의 관련 표만 다시 읽게 한다. 보드 snapshot을 재요청하는 신호가 아니다. |
| `engine`, `ui` | 프로세스 연결·UI 교체 안내 신호. 행·머리 데이터는 위 이벤트로 전달하며 UI 교체 안내는 머무르는 토스트로 보인다. |

서버는 출처마다 읽기와 이전 행·cursor를 공유하고 연결마다 순서 있는 송신 큐를 둔다. 읽는 중 추가 변경은 표 이름의 합집합으로 모아 한 번 더 읽는다. 느린 브라우저 쓰기가 다른 출처 읽기나 브라우저를 막지 않는다. cursor를 행 조회보다 먼저 읽어 동시 쓰기의 이벤트를 건너뛰지 않는다. 읽기가 실패하면 연결을 닫아 EventSource가 새 base로 재접속하게 한다.

브라우저는 현재 출처 `/events`와 보이는 외부 출처만 모은 `/events?project=<id,...>`를 구독한다. 보드·프로젝트·완료의 조회 범위와 열린 상세에 따라 외부 구독을 바꾼다. 숨긴 탭도 현재 출처 연결은 유지하고 rows를 snapshot에 합치되 그리기·패널 읽기·log 처리는 쉰다. 외부 출처 구독은 숨기면 닫고 복귀하면 다시 연다. 복귀할 때 현재 snapshot으로 한 번 다시 그리고 보이는 패널을 base 읽기로 한 번 읽어 건너뛴 tables 무효화와 로그 cursor 뒤의 변경을 채운다. 보드용 `/api/snapshot`·`/api/project-board` 주기 GET, SSE 단절 중 60초 fallback, 실행 종료 1초 polling, 설계 로그 2초 polling은 하지 않는다. 최초 상세 읽기·원본 조회·패널 무효화에 따른 GET은 별개다.

갱신은 주소·요청 serial로 늦은 응답을 버린다. 패널 요청도 주소와 출처별로 합치며 읽는 중 온 표 변경을 잃지 않는다. UI 프로세스는 embed된 console 파일에서 SHA-256 hex hash 두 개를 한 번 계산한다. `ui_style`은 console.css 내용, `ui_page`는 console.css를 뺀 모든 파일의 이름과 내용을 경로 순서로 이은 값의 hash다. 브라우저는 처음 본 hash를 기억하고 `ui_revision`은 메뉴 툴팁에만 쓴다. page hash가 바뀌면 숨긴 탭에서도 즉시 한 번 다시 연다. page는 같고 style만 바뀌면 `/static/console.css?v=<ui_style>` link를 기존 link 뒤에 넣고 load 뒤 옛 link를 지워 스타일 없는 틈 없이 교체한다. 같은 파일의 바이너리 변경·UI 재시작은 페이지를 다시 열지 않는다. 숨긴 채 시작한 페이지도 첫 base는 그려 두어 복귀 순간 skeleton을 피한다. `ui` 안내는 새 base를 받으면 닫는다.

구현: [출처 해석](../../../cmd/theora/console_projects.go), [서버 화면 feed](../../../cmd/theora/screen_rows.go), [SSE](../../../cmd/theora/console_events.go).

### 18.4 공통 틀과 탐색

사이드바와 한 줄 헤더 안에서 목록·상세가 각각 스크롤한다. 헤더 왼쪽은 화면 제목·만들기·프로젝트 선택·보기 세그먼트·검색, 오른쪽은 상태 요약·화면 동작·테마·엔진 메뉴·알림이다. 만들기는 프로젝트 화면의 `프로젝트 추가`, Task 보드의 `Goal 추가`, 비교 목록의 `비교 만들기`를 제목 바로 옆 `plus` 버튼으로 두고 넘쳐도 접지 않는다. Goal 등록 대상은 운영 프로젝트이므로 보드에서 전체 또는 운영 프로젝트를 선택했을 때만 `Goal 추가`를 보인다. 직접 진입·새로고침에도 프로젝트 목록 수신 뒤 표시 조건을 다시 판단한다. 테마·엔진·알림은 모든 화면의 맨 오른쪽 같은 자리에 두며, 휴대폰 배치와 극단 넘침에서는 테마만 접고 엔진·알림은 접지 않는다. 테마 버튼은 테마 패널(popover)을 연다. 패널은 내장 테마 28개 뒤에 사용자 테마의 자기 색 미리보기 카드와 마지막 `직접 만들기` 카드를 보인다. 사용자 카드에는 base·scheme과 inline vars를 적용한다. `직접 만들기`는 테마를 바꾸지 않고 `/settings/theme`로 간다. 테마 카드는 포인터·포커스가 닿은 카드의 테마를 화면 전체에 미리 적용하고, 패널을 벗어나거나 닫으면 저장된 테마(테마 편집 중이면 편집 맵과 켜진 쓰인 곳 표시)로 돌아가며, 카드를 누르면 localStorage `theme`에 저장한다. 선택된 카드는 `aria-pressed`다. 패널을 벗어날 때는 포커스를 유지하고, 선택·Esc·바깥 클릭으로 닫히면 테마 버튼으로 포커스를 돌려준다. 접힌 테마 버튼이 든 도구 메뉴까지 닫혔으면 메뉴를 다시 열어 버튼을 보이게 한 뒤 포커스를 돌려준다. 테마 패널이 열린 동안 도구 메뉴의 키 처리는 네이티브 popover에 맡겨 Esc가 테마 패널부터 닫도록 한다. 검색칸 폭은 240px이다. 넘치는 보조 동작과 검색은 `⋯`로 접으며 검색 아이콘·단축키로 검색을 다시 연다. 좁은 화면의 내비 전환·패널 분할·터치 대상 크기는 UI 표준을 따른다.

- 주 내비는 Task 보드·작업 이력·대화·프로젝트·사용량·비교·설정을 연결한다. Task 보드·작업 이력에서 출처를 골라도 엔진·한도·설정의 운영 대상은 바뀌지 않는다. 전체 프로젝트 조회에는 출처 불명의 일괄 실행을 두지 않는다.
- 상세는 목록을 밀어 분할하며 공간이 부족하면 전체 폭으로 열고 뒤로 가기를 둔다. 경계를 끌어 폭을 바꾸고 확대·축소·닫기를 제공한다. 선택·탭·스크롤·검색·초안·포커스는 갱신으로 초기화하지 않는다.
- 첫 base를 받은 뒤 같은 origin 화면 링크를 `pushState` 탐색으로 바꾼다. 수정키·가운데 버튼·target·download 링크는 브라우저에 맡긴다. 뒤/앞으로도 같은 라우팅을 쓰며 사이드바를 다시 만들지 않는다. 이동은 전체 snapshot GET을 요구하지 않는다.
- Task 상세 주소는 `/task/<goal>/<task>?source=…&from=tasks|done&<목록 query>`다. 직접 진입하면 목록 뒤에 상세를 열고 닫으면 목록 주소로 돌아간다. `/`는 Task 보드다.

엔진 버튼은 꺼짐·실행 중·재시작 중과 요청 중을 구분한다. 켜져 있으면 메뉴에 `다시 확인`·`UI 재시작`·`엔진 끄기`, 꺼져 있으면 `엔진 켜기`·`UI 재시작`을 둔다. 메뉴는 top-layer popover라 헤더에 잘리지 않으며 Esc·바깥 클릭·선택으로 닫고 포커스를 돌려준다. 다시 확인은 설정·main·인증·upstream을 확인하는 요청이지 한도 조회가 아니다. 수동 UI 재시작은 새 바이너리의 유무와 관계없이 받는다. 실제 프로세스 제어는 §15를 따른다.

토스트는 두 종류다. 오류는 `role=alert`로 닫을 때까지, 안내는 `role=status`로 5초간 보이며 hover·focus 동안 타이머가 멈춘다. 머무름 지정은 자동으로 닫히지 않는다. 같은 key는 교체·닫기 단위이고 key 없는 동일 오류도 하나로 합친다. 일반 저장 성공은 토스트 대신 필드 상태로 알린다. 오류는 토스트에만 두지 않고 관련 영역에도 남긴다. `refresh`·`partial`·`quota`·`login`처럼 별도 표시를 가진 오류는 중복 영역 문구를 만들지 않는다.

빌드 중·교체 대기·빌드 실패와 엔진 재시작은 각각 `rebuild`·`engine-restart` key로 알린다. 빌드 완료 안내는 3분 안 재시작 문구를 쓰고, 실패는 head와 오류를 남긴다. UI 교체의 `ui` 안내는 새 base를 받을 때까지 남는다. 받은편지함은 카드별 `알림 지우기`와 보이는 key 전부의 `모두 읽음`을 제공한다. 숨김은 원래 Task·사건을 바꾸지 않는다(§19).

### 18.5 Task 보드와 그래프

보드 보기는 `상태별·Goal별·그래프`다. `boardView`(`status|goals|graph`)를 기억하며 저장소 읽기 실패나 모르는 값은 `status`로 연다. 보기를 바꿔도 검색은 남는다. 예약된 briefer·designer·retro Goal은 보드·완료·Goal 목록에 내보내지 않는다. Goal은 issue 링크·진행과 issue 닫기 실패 경고를 보이고 모든 Task가 done이면 done이다. 표시 번호는 `G-n`, `T-n | 제목`이며 저장 ID를 대체하지 않는다.

- 상태별은 실행 중(일시정지 포함)→막힘→대기 순서로 묶어 지금 볼 것을 위에, 가장 긴 대기를 맨 아래에 둔다. 일시정지는 멈추거나 다시 시작해도 행을 다시 찾지 않도록 실행 중 묶음에 남기며, 배지·점 없이 힌트(`일시정지 · …`)와 행 aria-label의 상태 이름으로 구분한다. 실행 중 묶음 안은 화면 상태 running·paused를 합치며 기본은 Task seq 순이다. 묶음 숫자는 행 수(active + paused)이며, 헤더 실행 중 숫자는 실제 active만 센다. 빈 그룹은 숨긴다. 대기는 pending·ready를 합치며 기본은 Task seq 순이다. 열은 `ID / 제목 / Goal / 진행 / 동작`이다. 그룹에 있는 상태를 열에서 반복하지 않고 진행 단계·시도·검토 회차·대기 사유를 보여준다.
- Goal별 열은 `ID / 제목 / 상태 / 동작`이다. 열린 Goal은 응답 순서로 기본 펼침, done·closed는 `끝난 Goal n개` 아래 기본 접힘이다. 접힘은 프로젝트/Goal별 메모리에 두며 검색에 맞는 Task가 없는 묶음은 숨긴다. 끝난 Goal 행도 받은 `goal_tasks`에서 읽는다.
- 실행 중 묶음 머리는 접기 버튼 옆에 형제 버튼인 `실행 중 n`·`일시정지 n` 칩을 둔다. 프로젝트·검색·Goal 열 필터를 적용한 묶음의 화면 상태 running·paused 수를 각각 세며, 일시정지 행이 있거나 칩이 선택되었을 때만 칩을 보인다. 칩은 하나만 고르는 `aria-pressed` 토글로, 같은 칩을 다시 누르면 풀리고 다른 칩을 누르면 바뀐다. 선택은 실행 중 묶음 행에만 적용하며 막힘·대기 묶음과 헤더 상태 요약은 바꾸지 않는다. 묶음 숫자는 선택 전 전체 행 수다. 선택한 상태가 0개여도 전체 묶음에 행이 있으면 묶음과 개수 0 칩을 남겨 해제할 수 있게 한다. 접힌 묶음에서도 칩을 누를 수 있고 접힘은 바뀌지 않는다.
- 칩 클릭·SSE로 머리를 다시 그릴 때 칩에 있던 포커스는 같은 상태 칩으로 돌린다. 표시 조건이 풀려 칩이 사라지면 같은 묶음 접기 버튼, 빈 묶음이 숨으면 다음 보이는 묶음 접기 버튼, 그것도 없으면 표 스크롤 영역으로 보낸다.
- 상태별 머리의 `ID·제목·Goal`, Goal별 머리의 `ID·제목·상태`는 버튼으로 정렬하고 `aria-sort`로 방향을 알린다. 상태별 `진행`은 정렬·필터 버튼 없는 일반 머리다. 기본은 ID 오름차순이고 활성 머리는 방향을 뒤집으며 다른 머리는 오름차순으로 시작한다. 상태별 묶음과 Goal 묶음 순서는 그대로 두고 안의 Task만 정렬한다. ID는 Task seq, Goal은 Goal seq, 제목은 문자열, 상태는 실행 중→일시정지→막힘→대기→완료→닫힘 순이고 동률은 Task seq다.
- 상태별 Goal, Goal별 상태 머리에는 필터 버튼이 있다. Goal은 입력으로 행에서 모은 값 목록을 대소문자 무시 부분 일치로 좁히고 여러 값을 즉시 고른다. 상태는 입력칸 없이 목록에 포커스를 주며 실행 중→일시정지→막힘→대기→완료→닫힘 고정 옵션을 늘 보인다. 개수 0인 옵션도 흐리게 보이며 고를 수 있다. 두 목록 모두 화살표로 이동하고 Enter·Space로 선택을 바꾼다. 값의 개수는 프로젝트·검색을 적용하되 자기 열 필터와 묶음 칩 선택은 빼고 센다. 사라진 선택도 개수 0으로 남긴다. 검색·열 필터·칩으로 비면 `일치하는 Task가 없습니다.`와 검색어·열 필터·칩 선택을 함께 지우는 `필터 지우기`를 보인다. 목록 창과 키보드 동작은 UI 표준을 따른다.
- 두 보드의 정렬·열 필터와 실행 중 묶음 칩 선택은 화면별 페이지 메모리에만 둔다. SSE 갱신·보기 전환·상세 열고 닫기에 남고 새로고침·프로젝트 선택 변경에는 기본으로 돌아간다. URL·localStorage에는 쓰지 않아 임시로 좁혀 본 조건이 다음 방문의 기본이 되지 않는다.
- 표 전체 폭은 영역에 맞추며 제목이 남는 폭을 받는다. 고정 열은 최소 폭까지 비례 축소하고 그 이하에서만 표 안 가로 스크롤을 쓴다. 상세를 열거나 창을 줄여도 저장한 열 폭을 덮지 않는다.
- 열 폭은 화면·열 ID로 localStorage에 저장한다. 상태별·Goal별은 board 키와 열 합집합을 공유하고 완료는 별도다. 잘못된 값·모르는 열·storage 예외는 기본값을 쓴다. 제목·동작 열을 제외한 손잡이는 드래그와 키보드 조절·확정·취소를 지원한다. 크기 조절 중 갱신은 핸들을 없애지 않는다.
- 상태별은 같은 키의 행을 갱신한다. Goal별·그래프는 직전 생성 HTML과 비교하여 필요한 때만 바꾼다. 선택 class가 있는 살아 있는 HTML과 비교하지 않아 불필요한 DOM 교체와 포커스 손실을 막는다.

대기 관계는 Goal 머리·그래프 lane의 `선행 G-n`·`파일 대기 G-n` 칩과 Task 힌트로 보인다. pending의 선행 표시는 직접 선행만이다. 참조 변환은 같은 Goal이면 `T-n`, 다른 Goal이면 `G-n T-n`, 찾을 수 없으면 ID다. 실행 선택 자료의 파일 대기 힌트는 `waits` 값을 그대로 나열한다. Task 보드·작업 이력의 헤더 상태 요약은 실행 중·막힘·대기·완료 순서이고, 대기 개수는 pending+ready다. 개수의 running은 실제 active를 세며 paused를 포함하지 않는다. 계약 1에서는 lifecycle `status`와 `execution.active`를 구분하므로 active인 Goal 리뷰라도 행 status가 ready일 수 있다. 화면 상태는 execution.active면 running, 아니고 ready면 pending, 나머지는 원래 status다. 배지·점·그래프·상세·행 aria-label은 이 화면 상태의 이름과 색을 쓰며, 실행 동작과 힌트 판정은 원래 status를 쓴다. 실행 선택 자료가 없는 ready Task는 기다릴 이유가 없으면 힌트를 비우고, 선행·파일·Goal 종료·멈춤 사유와 실행 선택 자료의 힌트는 유지한다. 계약 0의 ready Task에 열린 goal_review run이 있으면 표시 행만 running·stage·round로 바꾸며 DB 상태는 바꾸지 않는다.

#### 그래프

그래프는 열린 Goal별로 Task와 필요한 완료·외부 Goal 선행 노드를 묶는다. 검색은 일치 Task가 있는 Goal과 연결에 필요한 노드를 남기고 일치 카드를 강조한다. 빈 데이터와 필터 결과 없음을 다르게 알린다. 보드의 빈 상태는 `프로젝트 보기`, 필터·검색 결과 없음은 `필터 지우기`로 연결한다. 열 계산의 입력은 `before`이며 순환 구성원의 depth는 0으로 두어 계산이 멈추지 않게 한다. 링크는 선행에서 후행 방향이며 `waits`는 막는 Task에서 기다리는 Task 방향의 파일 겹침 점선이다. waits에는 화살촉이 없다.

배치와 직각 경로는 ELK의 `layered / RIGHT / ORTHOGONAL`이 소유한다. 입·출력은 카드 좌우 중앙이고 출력은 EAST, 입력은 WEST의 고정 port다. 입력은 출처 포함 키·seq로 정렬하고 난수 seed를 고정한다. 무관한 선들이 공선 선분을 공유하면 분기 source용 입력 port를 나눠 한 번만 재계산한다. topology당 계산은 최대 두 번이다.

결과는 중앙 port 연결·마지막 수평 접근·직각·카드 관통 없음·무관 선분 중첩 없음을 검사한다. ELK가 없거나 검사에 실패하면 오류를 보이고 수제 배치로 대신하지 않는다. 캐시는 프로젝트/Goal별 topology의 좌표 Promise이며 제목·상태 변경으로 재배치하지 않는다. 사라진 Goal의 캐시를 지우고 그래프를 떠나면 비운다.

노드를 고르면 `aria-pressed`와 선택 표시를 주고 그 노드에 들어오거나 나가는 선 모두를 overlay에 복사해 강조한다. marker는 SVG마다 구분한다. 같은 노드·Esc·빈 곳·노드 소멸로 선택을 푼다. cross·wait 선은 점선이고 완료 여부로 선 색을 바꾸지 않는다. 선·카드의 치수와 색은 UI 표준을 따른다.

구현: [열과 폭](../../../cmd/theora/console/table.js), [그래프 계산·검사](../../../cmd/theora/console/graph.js), [행 projection](../../../cmd/theora/console_snapshot.go), [실행 projection](../../../cmd/theora/console_execution_view.go).

### 18.6 Task 상세와 로그

상세 탭은 `로그·개요·Goal`(`log|task|goal`)이고 기본은 로그다. `detailTab`을 기억한다. 원본 토글과 로그 복사는 로그 탭에만 있다. 상세를 바꿀 때 출처·Task·요청 serial을 함께 검사하여 이전 대상의 응답이 새 상세를 덮지 않게 한다. 완료 상세에는 commit·완료 시각·시도·검토 회차도 남긴다.

개요는 왜·무엇을·어떻게·누가·언제·어디서의 표다. brief가 없으면 Goal summary/title·Task title·`spec 원문 참고`를 쓴다. spec과 완료 조건·변경 허용 경로는 접힌 원문에, run 이력은 그 아래 표에 둔다. 어디서 칸은 Task worktree·경로 안내·touches·merged_commit을 표시한다. 실행 선택 자료가 있으면 미완료 선행 목록과 시작/일시정지의 다른 범위도 보인다. Goal 탭은 열 때 `/api/goal/<goal>`을 읽고 Task 체크리스트·summary·design/spec Markdown·issue 링크를 보인다. Goal 닫기는 사유를 받아 이 탭에서 하며 외부 출처에는 없다.

#### 로그 전달과 표현

`/api/log/<goal>/<task>`는 run별 `{run,header,model,open,events,gates}` 배열을 준다. 닫힌 run 다음 열린 run 순서로 보내며, 브라우저는 새 section만 붙이고 기존 section을 끝으로 옮기지 않는다. 같은 attempt·round에서 merge 아래 열린 병합 tree gate는 부모의 `gates`로 묶는다. 부모가 응답에 없으면 단독으로 보인다.

- 요약 이벤트는 `seq,at,kind,label,text,more`와 종류별 보조 필드다. 일반 문장은 `briefer.EventSummary`를 쓰고, tool·model은 전용 요약을 쓴다. 이벤트 요약은 160자까지이며 원문을 별도로 펼칠 수 있다. 예외로 `design_stream` commentary note는 `seq,at,kind:"note",design_stream:"commentary",request,attempt,item,op,text`를 보내며 text는 자르지 않은 note 원문이다. reply 및 그 밖의 stream note는 글·항목 식별자 없이 `seq,at,kind,design_stream:true`만 보낸다. 진행 설명 문단의 항목별 접기 규칙은 20.8을 따른다.
- tool call/result는 call ID로 짝지어 한 행의 동작·대상·결과로 보인다. 읽기·검색은 대상/범위, 수정·쓰기는 경로와 `+추가/−삭제`, 명령은 argv와 exit·출력 요약을 보인다. read_output·diff·submit_review·skill은 각각 출력·비교·판정·스킬 칩을 쓴다. 출력은 call ID와 범위, 비교는 `from..to`(기본 `base..candidate`)와 경로, 스킬은 이름을 모노 대상으로 보인다. 판정 문장은 동작 머리를 중복하지 않고 `통과` 또는 `변경 요청 · blocking N`에 summary 첫 줄이 있으면 붙인다. 출력·비교·스킬은 읽기 색, 판정은 제출 색이며 실패·거부의 결과 tone이 우선한다. `escalate`는 `<to> · <reason 첫 줄>`이다. 깨진 인자·알 수 없는 verdict·처음 보는 도구는 인자 원문을 남겨 정보를 잃지 않는다. 원문은 한 줄 요약으로 대체하지 않는다.
- model request/response는 연결하여 모델 응답과 사용량을 보인다. run 머리에 역할·모델·강도·회차를 한 번만 쓴다. 머리의 `model`은 store가 실행 중 run이면 `runModelSQL`로 마지막 응답의 `provider/model`을 계산하고, 끝난 run이면 같은 식으로 저장한 `runs.model`을 읽는다. 응답 전에는 비어 있으며 요청 모델로 대신하지 않는다. 화면 push도 같은 모델 필드를 준다. 강도는 브라우저가 `model_request` 행의 `effort`로 채운다. model 전환은 run 안에서 `이전 · 새`로 알린다. 입력·캐시 비율·출력과 정확한 수치 툴팁, 호출 수·응답 문장을 제공한다. 진행 중 마지막 줄은 `다음 이벤트 대기 중`이다.
- 펼친 행의 본문은 하나다. 브라우저는 seq 배열 대신 호출·결과·응답 자리를 기억하며 `showEventBody(line)` 한 진입점에서 본문을 고른다. 모델 행은 응답만, read_file·list_dir·search·read_output·diff·skill·run·delete_file와 이름 없는 gate 명령은 결과(없으면 호출)를 보인다. 나머지 tool은 호출을 보이되 결과 tone이 error면 결과로 바꾼다. 짝 없는 결과·note 등은 자기 이벤트다. 펼침·주소 문맥 변경 뒤 재조회·펼친 채 결과 수신 모두 같은 선택을 쓰며 같은 seq는 다시 그리지 않고 받은 본문은 seq별로 재사용한다. 호출 행에는 응답의 사용량만 붙이며 모델 행의 요청 본문은 붙이지 않는다.
- 본문 조회 `/api/log/<goal>/<task>?event=<seq>`는 `{seq,kind,text,format}`에 선택적으로 `diff`·`diff_lines`를 더한다. `format`은 model_response와 submit·ask_user·escalate·submit_review 호출이면 markdown, 그 밖은 text다. 응답 본문은 메시지 item을 빈 줄로 이으며 메시지가 없으면 `호출: <이름들>`이다. 모델명·Tried·Usage 머리는 넣지 않는다. markdown은 `.markdown`에 `V.md(text)`로, text와 수정·Goal 갱신 diff는 `<pre>` 하나로 그린다. 구분 줄과 본문 상자 복사 버튼은 없으며 전체 원문과 복사는 원본 토글·로그 복사가 맡는다. 잘린 원문은 `원문이 N자에서 잘렸습니다`로 알린다. `event`는 `after`·`attempt`·`run`과 함께 쓰지 못한다. 전용 표시가 없는 tool call 인자 객체는 인자 순서대로 `키: 값` 줄로 보이며 문자열은 escape 없이, 여러 줄 값은 다음 줄부터 보인다. 문자열이 아닌 값은 들여쓴 JSON이고 객체가 아니거나 깨진 인자는 원문(가능하면 들여쓴 JSON)이다. Goal 갱신 note는 `Goal 갱신 · <by>: <바뀐 필드>`로 요약하고, 펼치면 바뀐 필드별 줄 diff(앞뒤 2줄 문맥, 묶음 사이 `…`, 삭제·추가 쌍의 바뀐 가운데 강조)를 보인다. 이전 값이 없는 옛 note는 원문이다.
- 로그 머리의 병합 gate는 `병합 tree gate · run N [status]`와 대상·진행을 보인다. 일반 gate 진행은 `step/steps <명령 앞 세 토큰> · 경과`, affected 수가 있으면 `패키지 n/m 완료`, 모르면 `패키지 n개 완료`, 실패 수와 다음 패키지 `결과 대기`를 붙인다. merge conflict가 round로 이어지면 머리에 `(round로 이어감)`을 붙인다.
- 본문은 자체 스크롤·최대 높이·가로 스크롤 모드를 갖지 않고 Task 상세의 `#detail-log`와 설계 대화의 `.design-progress-log`가 스크롤한다. 본문의 pre(코드 블록 포함)는 줄바꿈하고 Markdown 표도 스크롤 없이 칸을 줄바꿈한다. 다른 화면의 `.source-box`는 이 규칙을 적용하지 않는다. 행은 머리 네 칸을 감싼 `.event-line`과 본문의 세로 묶음이며 머리·본문이 각각 같은 좌우 여백을 갖는다. 펼친 머리줄은 전체 행 너비의 배경으로 run 제목줄 바로 아래에 고정되고 자기 본문이 끝나면 행과 함께 올라간다. run 제목줄은 그 위를 덮는다. 펼침의 role·tabindex·aria-expanded와 클릭·Enter·Space는 `.event`에 두며 본문 클릭은 접지 않는다.
- 맨 아래를 보던 때만 새 로그를 따라간다. 지난 로그를 읽는 중이면 scrollTop을 보존하고 `새 로그 n개`를 누르면 아래로 간다. 원본 모드도 선택 출처와 attempt/run 범위를 유지한다.

목록의 상대 시각은 절대 시각 툴팁과 함께 제공한다. `stamp`는 `YYYY-MM-DD HH:MM KST`(UTC+9 고정), 로그 `clock`은 브라우저 지역 `HH:MM:SS`다. 없는 값·잘못된 시각은 `—`이며 유효한 0은 숨기지 않는다.

#### Markdown과 입력

Markdown은 전체를 escape한 뒤 지원 문법만 태그로 바꾸며 본문의 원시 HTML은 실행하지 않는다. 링크는 HTTP·HTTPS·안전한 상대 URL만 받는다. 단, 언어가 정확히 `svg` 또는 `html`인 코드 블록은 `/visual#<encoded>` iframe으로 그린다. 200,000자 초과는 코드로 남긴다. iframe은 `sandbox="allow-scripts"`로 same-origin 권한을 주지 않고, `/visual` CSP는 `sandbox allow-scripts; default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data:; font-src data:`다. 그림 코드의 실행을 콘솔 DOM·자격·네트워크에서 격리하기 위해서다. 높이 메시지는 실제 iframe의 contentWindow와 유한한 비음수 값을 확인해 제한하여 적용한다.

답변·지시·예산 승인 입력은 대상별 초안을 남기고 갱신은 버튼 가시성만 바꾼다. needs_input 막힘에는 답변, running이고 stage가 goal_review가 아닐 때만 지시, `budget_exhausted: `·`line_budget: ` 막힘에는 사유를 받는 예산 승인을 보인다. 막힌 Task의 재시도는 별도 동작이다. 외부 출처의 이 쓰기들은 숨긴다. Ctrl+Enter 전송·Enter 줄바꿈과 IME 조합 중 전송 방지, 전송 실패 시 초안 유지 규칙은 UI/UX 원칙을 따른다.

구현: [run 머리·순서](../../../cmd/theora/console_log.go), [요약](../../../cmd/theora/console_log_summary.go), [원문 조회](../../../cmd/theora/console_log_detail.go).

### 18.7 실행 제어 화면

#### 계약 1: Task 실행 선택

화면은 lifecycle status, 실행 선택, 실제 active, 일시정지 중, paused를 구분한다. 선택됐다는 이유로 running으로 보이거나 일시정지 요청 접수를 종료 완료로 보이지 않는다.

- Task 시작은 해당 Task와 필요한 미완료 선행을 시작하고, 일시정지는 그 Task만 선택에서 뺀다. 같이 시작한 선행은 계속한다. Task 버튼은 선택 여부에 따라 시작/일시정지 중 하나다. done·closed·예약 Goal의 Task에는 두지 않는다. blocked는 선택 해제·재시도를 구분한다. 지원하지 않는 출처·정지 중에는 이유를 보이고, 동일 대상 요청 중에는 버튼 자리·크기를 유지한 채 비활성·진행 표시로 두며 옆에 문구를 붙이지 않는다: 아이콘 버튼은 회전 아이콘, 라벨 버튼은 클릭 전 라벨 그대로이고 요청 중이라는 사실은 `aria-busy`와 접근 가능한 이름(`… · 시작 요청 중…`)이 말한다.
- 프로젝트·Goal은 전체 시작과 전체 일시정지를 따로 둔다. 부분 일시정지 뒤 전체 시작을 다시 요청할 수 있어야 하므로 토글 하나로 합치지 않는다. 묶음 명령은 대상과 결과를 확인하며, 검색으로 일부가 숨겨져도 서버의 전체 범위를 대상으로 한다. 프로젝트 전체 일시정지는 자동시작도 끈다.
- 자동시작은 프로젝트 범위이며 기본 OFF다. ON 뒤 새 등록만 포함하고 기존 작업을 소급 시작하지 않는다. 꺼진 엔진을 메뉴로 켜면 Task 선택·자동시작은 초기화되어 아무 Task도 시작하지 않는다. 실행 명령으로 기동할 때는 기동 뒤 그 명령의 범위를 적용한다.
- 요청 중 잠금·오류는 출처/범위/대상 키에 붙인다. 같은 대상 중복만 막고 같은 출처의 다른 조작은 큐로 받아 최근 generation으로 직렬 전송한다. 행 교체·접기·화면 이동이 요청 소유권을 없애지 않는다.
- `/execution` 응답의 `accepted`는 의도 접수다. 응답의 `generation`·`control`·오류로 요청 대기와 오류만 갱신한다. snapshot을 붙이거나 응답으로 행 상태를 덮지 않는다. 실제 상태는 해당 출처 SSE rows로 반영하여 늦은 명령 응답이 더 새 서버 관측을 되돌리지 않는다. 성공 응답 뒤에도 버튼은 그것을 그리는 행의 generation이 응답 generation에 닿을 때까지 요청 중이며, 행마다 그 행의 generation으로 판정하므로 상세가 먼저 새 상태를 받아도 아직 낡은 표 행은 요청 중으로 남는다. 오류 응답은 요청 중을 바로 푼다.

등록된 외부 출처는 이 API로만 실행 제어한다. 기타 form·JSON 쓰기는 시작 프로젝트로 제한한다. 비교는 일반 프로젝트 실행 선택과 분리되어 비교 보고서의 Goal 시작/일시정지를 쓴다. 엔진 주소 검증·범위 transaction·세대 충돌·기동 지원 여부와 취소 전이는 §4·§15를 따른다.

#### 계약 0의 화면

계약 값이 0이면 전역 실행 mode와 범위 화면을 쓴다. 꺼짐·stopped에는 전체 시작, running에는 종료·긴급종료, until에는 범위에 따라 전체 시작과 종료·긴급종료, draining에는 전체 시작·긴급종료를 둔다. pending 버튼은 SSE 상태가 목표에 닿을 때까지 요청 중으로 보이며 시간 상한을 넘으면 오류를 알린다. 상단 동작 HTML은 바뀔 때만 교체하고 길게 누르는 동안 교체하지 않는다.

긴급종료는 pointer 또는 Enter·Space로 600ms 길게 눌러 한 번만 보내며 짧은 click은 보내지 않는다. 떼기·포인터 이탈·취소·keyup·blur로 취소한다. 여기까지 버튼은 `여기까지 실행`·`여기까지만 실행`·`여기까지로 변경` 중 현재 범위에 맞는 라벨을 보이며 항상 해당 행의 until을 보낸다. hover·focus로 범위를 미리 보고 줄 대상은 `aria-pressed`로 표시한다. Goal 탭에도 `이 Goal까지 실행`을 둔다.

계약 0 Goal 머리는 시작/종료와 `종료됨` 칩을 보이고 새 Task를 시작하지 않는 의미를 설명한다. 화면의 `control.scope`는 표시 변환 전 저장 상태로 계산한 live 범위를 쓴다. 열린 stage 없이 전역 정지·범위 밖으로 멈춘 running 행에는 `멈춤 · 시작하면 이어 감`을 보인다. 이 화면과 계약 1의 Task 일시정지를 혼동하지 않는다.

구현: [브라우저 명령 소유권](../../../cmd/theora/console/execution.js), [명령 검증·접수](../../../cmd/theora/console_execution.go).

### 18.8 작업 이력·프로젝트·사용량·비교

#### 작업 이력

작업 이력의 열은 `Goal / ID / 제목 / 시도 / Commit / 완료`다. 필터·검색으로 비었으면 `필터 지우기`를 보이지만, 작업 이력 자체가 비었거나 불러오는 중·불러오기 실패·로그 없음·비교 후보 불러오는 중에는 다음 동작이 없으므로 링크를 붙이지 않는다. 기본 보기는 Goal별 접힘이고 Task별 보기로 바꿀 수 있다. 필터·검색은 전체 완료 집합에 먼저 적용하고 정렬한 뒤 페이지를 나눈다. Goal별은 프로젝트/Goal 묶음 50개, Task별은 Task 50개가 한 페이지다. 그룹 안 Task는 최근 완료순이다. Goal 요약은 개수·시도 합·가장 최근 완료 시각을 보이며 Goal과 Task 정렬을 섞어 부분 그룹을 만들지 않는다.

Goal·제목·시도·완료 머리는 정렬 가능하고 활성 머리를 다시 누르면 방향을 뒤집는다. Goal/Task는 기본 오름차순, 시도/완료는 기본 내림차순이며 동률은 출처·Goal·Task 키로 안정화한다. 보기·검색·출처·정렬을 바꾸면 1페이지로 간다. 접힘·스크롤·페이지와 상세 닫기 문맥은 URL 및 출처별 상태로 지킨다. Goal 머리의 필터 버튼은 입력으로 좁히는 다중 선택 목록을 열며, 출처/Goal 키로 구분한 값·표시 이름·완료 Task 개수를 보여 준다. 서버는 프로젝트 선택·검색을 적용한 전체 완료 집합에서 `goal_options`를 계산하고, 선택한 Goal들을 OR로 거른 뒤 정렬·페이지를 적용한다. 따라서 옵션 개수는 현재 페이지나 Goal 필터에 제한되지 않는다. 선택한 값이 사라져도 목록에는 체크된 개수 0 옵션으로 남는다. Goal 필터를 바꾸면 1페이지로 가고, 빈 결과의 `필터 지우기`는 검색과 열 필터를 함께 지운다. 정렬·Goal 필터는 API 요청에만 싣고 주소창 URL의 `sort`·`dir`·`goal`은 읽지도 쓰지도 않는다. 정렬·Goal 필터는 페이지 메모리로 SSE 갱신·보기 전환·상세 열고 닫기·페이지 이동 동안 지키며 새로고침·프로젝트 선택 변경에는 완료 내림차순·필터 없음으로 돌아간다. 브라우저의 `view=done` 주소는 Task별로 해석하지만 API view는 `goals|tasks`만 받는다. 완료 시각은 `updated_at`을 사용하고 닫힌 Goal의 done Task도 포함한다.

#### 프로젝트와 사용량

프로젝트 화면의 `프로젝트 추가`는 필수 `경로`와 기본값 `main`인 `브랜치`를 받는 대화상자를 연다. `/project/add`는 CLI와 같은 절차로 추가한다. 성공하면 닫고 프로젝트 목록을 다시 읽으며, 파일·gate·git·commit·목록 상태를 포함한 add 요약 원문을 info 알림으로 보인다. `목록: WARN`이 있으면 알림은 자동으로 닫히지 않는다. 목록 기록 성공 때는 새 행을 보이고 기록 실패 때는 새 행 없이 WARN이 이유를 알린다. 실패하면 입력과 대화상자를 유지하며 오류 영역에 검증 실패 줄을 모두 보인다. 대화상자를 닫으면 여는 버튼으로 포커스를 돌려준다.

프로젝트 표는 `프로젝트 / 경로 / 진행 / 실행 / 대기 / 상세`다. 프로젝트명은 해당 보드로 연결하고 보조 상세는 `목표 / 개요` 탭이다. 목표는 Goal 진행·issue·설계 상세 접근을, 개요는 경로·병합 브랜치·설정 파일을 보인다. 프로젝트 이름은 머리에 한 번 쓴다. 등록된 Goal이 없으면 설명만 보이되 운영 프로젝트에만 `Goal 추가` 링크를 둔다. 실행 제어는 각 출처를 명시한다.

사용량은 `layers` Goal별·`users` 역할별·`cpu` 모델별 세그먼트이며 계정별 정보는 설정의 Provider 계정 표에서 본다. Goal·역할은 run 집계, 모델별은 `store.ModelUsage`로 `model_usage`의 응답별 누적을 읽는다. uncached 입력·전체 입력(캐시 포함)·출력과 run 수 또는 응답 수를 구분하고 역할별에 brief를 포함한다. Jev는 별도 TypeSafe 표로 오늘·이번 달·전체의 요청·입출력·추정 비용과 월 상한·상태를 보인다. 잔액 조회 API가 있는 것처럼 보이지 않고 외부 콘솔 링크를 제공한다.

#### 비교

비교 목록이 비면 `비교가 없습니다.`와 만들기 대화상자를 여는 `비교 만들기` 링크를 보인다. 비교 목록은 arm·쌍·진행·arm별 passed/n을 보이며 보고서는 `/compare/report/<id>` 아래에 둔다. 고정 경로와 id가 충돌하지 않는다. 만들기는 id·arm별 모델/강도/fast·완료 Task 후보를 받고 등록을 명시적으로 확정한다. UI는 arm당 모델 하나이며 강도는 `/api/settings`의 저장 능력 목록을 따른다. 미확인은 현재 값만 `지원 미확인`, 빈 목록은 현재 값만 `강도 미지원`으로 보이며 목록 밖 현재 값은 `지원 목록에 없음`과 함께 보존한다. Fast tier가 있는 모델만 Fast 토글을 보인다. 후보 검증과 등록은 CLI와 같은 함수를 쓴다. 생성 직후 실행 선택은 별도이며 보고서의 Goal 시작/일시정지로 제어한다. 일시정지는 실행 중 arm을 paused로 두고, Goal 닫기는 arm 상세의 Goal 탭에서 한다.

보고서는 arm 요약·쌍 결과·JSON 링크를 제공한다. 집계 단위는 attempt 번호가 아니라 장부의 실행 행이고 `finished=true`만 요약 모수에 든다. 실패한 앞 실행도 포함한다. `n`은 끝난 실행 수, passed는 성공 수, r1_passed는 성공이면서 rounds=1인 수다. 비율은 각각 n으로 나누고 rounds·wall은 평균, implement uncached/output·findings는 합이다. n=0이면 비율·평균은 null이며 화면은 `–`다. 쌍 표는 Task의 현재 attempt 마지막 실행을 보여 진행 중이면 status, 끝났으면 outcome·rounds·토큰·wall을 보이며 재시도·실행 번호·질문 수를 구분한다.

모든 arm의 n>0일 때만 rule을 만들며 사전순 첫 arm 대비 r1 PASS율 차의 절댓값(퍼센트포인트)과 implement 입력 uncached+출력 토큰 비율을 보인다. 기준 arm 토큰이 0이면 비율은 null이다. 안내 기준은 20쌍 이상·r1 PASS율 차 15%p 이내·비용 절반 이하다. 화면 갱신은 관련 tables 통지로 재조회하되 읽던 스크롤을 지킨다. 목록 조회는 장부를 한 번 묶어 요약하고 상세 보고서·쌍 셀을 만들지 않는다.

구현: [완료·보드 조회](../../../cmd/theora/console_project_data.go), [비교 집계](../../../cmd/theora/compare_projection.go).

### 18.9 설정

설정은 `Provider 계정 / Role·모델 / 실행 설정 / MCP / 대화 / 알림 / 테마` 탭이다. 설정 화면은 탭 제목 구역 없이 왼쪽 메뉴의 활성 항목으로 현재 탭을 알린다. Provider 계정에는 계정 표와 Jev 키만 두고, MCP와 대화는 각자 `/settings/mcp`·`/settings/chat`에서 편집한다. `/settings`는 계정 화면으로 연다. 모르는 탭 키는 그 키를 버리고 계정 화면으로 그린다. `/settings/execution`은 병렬 수 → 프롬프트 캐시 → 코드 예산 순으로 카드를 두고, 옛 `/settings/budget` 주소도 같은 규칙으로 계정 화면을 연다. 테마 외의 설정 진입 때 `/api/settings`를 읽고, 역할 모델 목록·예산 스캔·캐시 연속성 표는 해당 탭에서만 별도로 읽는다. 테마는 브라우저에만 저장하므로 서버 설정 조회 없이 연다. 편집 중 값을 SSE나 늦은 설정 응답이 덮지 않게 초안·설정 serial을 함께 관리한다.

#### 저장

독립 설정은 머리의 저장 버튼 없이 항목별로 자동 저장한다. `role:<역할>`·models·limits·cache·retro·judge·`credits:<계정>`은 종류와 관계없이 마지막 유효 변경 뒤 공용 500ms 타이머와 직렬 큐 하나를 쓴다. 저장 대기·저장 중은 회전 아이콘만 보이고 저장되면 지운다. 역할의 회전 아이콘은 그 역할 칸 머리의 모델 추가 버튼 왼쪽에 두고, 다른 설정은 설정 칸(계정 크레딧은 동작 칸) 오른쪽 위 여백에 겹쳐 흐름의 자리를 차지하지 않는다. 회전 아이콘의 aria-label·title은 저장 중이며 일반 성공 토스트는 내지 않는다. 400·전송 실패는 입력을 남기고 오류·다시 시도를 보인다. 409는 외부 변경이므로 대기 큐·초안을 정리하고 최신 설정을 다시 읽으며 안내한다. 역할은 역할별 kind로 그 역할 목록의 before를 현재 해석값과 비교해 충돌을 검사하며 실패 표시는 조작한 행에만, 목록 조작은 그 역할 행에만 보인다. models·retro는 revision으로 덮어쓰기 충돌을 검사한다. 설정을 떠날 때 저장을 flush하고 드래그 중 이동은 하지 않는다. 파일 교체·검증·적용 시점은 §11이다.

#### 테마

`/settings/theme`는 현재 선택한 테마에서 시작한다. 왼쪽 목록은 바탕·선·글자·버튼·점·아이콘·뱃지·로그 태그 묶음으로 쓰이는 자리별 토큰을 접지 않고 보이며, 줄마다 이름·쓰임새와 자동일 때 현재 테마 선언에서 읽은 값 출처(근원·비율 또는 테마 값)를 한 줄로 보인다. 뱃지 글자 줄은 자동·검정·흰색이며 팔레트를 열지 않는다. 오른쪽 sticky 샘플은 상태 뱃지(대기·열림·실행 중·막힘·완료·경고, 실제 상태 이름)·표의 머리·그룹 행·일반/선택 행·로그 5종·주/위험 버튼·링크·입력·변경량을 보이며 900px 미만에서는 목록 아래에 둔다.

값은 토큰→CSS 문자열 맵 하나다. 자동은 inline 값을 지워 실제 스타일시트 규칙을 따르고 직접은 #rrggbb, 섞기는 근원 토큰·0~100 정수 비율·투명 또는 방향 토큰의 color-mix다. 기본 규칙이 있으면 섞기 초기값으로 쓰며 없으면 글자색 15% 투명(글자색 자신은 바탕색)을 쓴다. 모든 변경 뒤 실제 root·scheme·base 선언 위에 맵을 덮은 var 참조 그래프를 검사하고 순환이면 변경을 되돌리며 그 줄에 잠깐 경고한다. 6개 비율 슬라이더는 자동인 자리만 움직인다. scheme 토글은 상태색·그림자의 라이트/다크 기본값을 정한다. 계산은 CSS가 맡는다.

줄의 이름 버튼과 모드 세그먼트 사이에 있는 `쓰인 곳` 토글은 기존 `small-label` 버튼이며 `aria-pressed=true`의 강조 바탕으로 켜짐을 보인다. 토글은 그 토큰만 #ff00ff로 바꿔 셸과 샘플의 쓰임을 드러내고, 다시 누르면 편집 맵으로 돌아간다. 한 번에 한 줄만 켜지며 포인터·포커스로는 바뀌지 않는다. 이름·모드 버튼은 표시를 바꾸지 않고, 켜진 동안 값을 편집해도 표시는 유지되며 끄면 바뀐 맵 값이 보인다. 표시는 편집 맵과 별개라 저장·복사에 들어가지 않는다. 팔레트는 themeRules()가 실제 스타일시트의 테마·scheme 선언에서 중복을 뺀 견본과 채도·명도 영역, 색상·채도·명도 슬라이더와 숫자 입력, hex 입력으로 보이며 별도 색 자료를 두지 않는다. CSSOM이 없는 fixture에서는 빈 목록이다.

이름과 저장은 내장 테마에서 새 사용자 테마를 만들고 사용자 테마에서는 같은 id를 덮어쓴다. 목록은 localStorage customThemes의 {id,name,base,scheme,vars} 배열이고 선택은 theme 키의 custom-<base36 시각> id다. 손상 JSON은 빈 목록, 모르는 id는 기본 라이트다. 적용은 base·scheme dataset과 inline vars이며 카드도 삽입 뒤 style.setProperty로 값을 넣어 CSP를 지킨다. 삭제는 사용자 테마에만 있고 두 번 눌러 마지막 위험 채움 버튼으로 확정하며 선택 중이면 base로 돌아간다. 저장하지 않은 편집은 즉시 보이되 탭을 떠나거나 새로고침하면 저장된 선택으로 돌아간다. 테마 편집 중 패널의 일시 미리보기를 닫으면 편집 맵과 켜진 쓰인 곳 표시로 돌아가고 늦은 다른 설정 응답은 편집 칸을 교체하지 않는다.

CSS로 복사는 계산값이 아니라 base 블록의 모든 선언(보정값 포함)에 편집 맵과 color-scheme을 덮어 [data-theme=<이름 slug>]{…} 한 줄을 클립보드에 넣고 복사됨을 알린다. CSS 가져오기는 두지 않는다.

#### 계정

Provider 계정은 provider별 한 표에서 순위·사용량·상세·동작을 보인다. 계정 묶음·모델 메뉴·보일 모델 카드·설계 모델 선택·provider 표시 이름은 snapshot의 providers 순서와 이름을 읽는다. 부팅 때 state.snapshot을 읽는 source를 한 번 연결하므로 어느 화면으로 바로 들어와도 첫 base 뒤 같은 목록을 쓰며 이후 snapshot 교체도 즉시 반영한다. /api/settings에는 목록을 복제하지 않는다. 사용량 칸은 한도 창마다 기간·막대·정수 사용률·리셋 남은 시간·표시 칩의 다섯 고정 칸을 한 줄에 두어 표 전체에서 막대의 시작과 끝이 같고, 리셋은 사용률 칸 바로 뒤에서 시작하며 칩이 없는 줄도 칩 자리를 비운다. 기간 칸은 `1주 · Fable`이 들어가는 폭이며 더 긴 이름은 말줄임하고 마우스·키보드 포커스 툴팁으로 전체를 보인다. 키 계정은 잔액(또는 `API 크레딧`)과 관측 시각을 한 줄에, 조회 오류를 그 아래에 둔다. 상세에는 플랜·구독 만료·크레딧만 둔다. account id·토큰 만료는 계정 칸 title에 둔다. 순서는 드래그 또는 Alt+위/아래로 바꾸고 계정별로 연결 해제한다. 한도 소진·거부·조회 오류는 정상 연결과 구별한다. 구독 계정의 `한도 뒤 크레딧`은 계정 key별 토글이며 API 키 계정에는 두지 않는다.

계정 표의 열 폭은 §18.5의 조절·저장 규칙을 쓰되, 손잡이는 `계정|사용량`, `사용량|상세`, `상세|동작` 세 경계에 있고 끄는 경계 양옆의 두 열만 폭을 주고받으므로 표 전체 폭은 영역 폭 그대로다. 경계는 두 열 중 하나가 최소 폭에 닿거나 저장하는 열이 저장 상한에 닿으면 멈추며 Home/End는 그 두 끝으로 간다. 저장 열은 계정·상세·동작이고 `사용량`은 계속 남는 폭 열이라 저장 키 `theora.table.accounts`에 넣지 않으며, 영역이 바뀔 때 남는 폭은 `사용량` 열이 받아 막대 정렬이 그대로다. 열 폭을 조절하는 동안 설정 다시 읽기(자동 저장 409 충돌의 다시 읽기 포함)가 오면 표와 손잡이를 바꾸지 않고, 조절이 끝난 뒤 최신 설정으로 그리며 그린 표의 열을 영역에 맞춘다.

계정 추가는 snapshot.providers의 login·key가 참인 항목에 각각 로그인·API 키 버튼을 그리는 명시적 폼이다. KeyOnly provider는 키로만 연결한다. 로그인 URL 창은 사용자 조작 때 열고 popup 차단 시 토스트에 링크·인증 코드를 남긴다. 진행 중 재클릭이 첫 로그인의 결과 관측을 없애지 않는다. API 키는 password 입력으로 받고 서버 확인 성공 뒤에만 저장한다. Claude는 선택 workspace ID도 받으며 다른 provider를 고르면 workspace 입력·안내를 숨기고 서버도 workspace를 거부한다. 키는 20–512 rune·공백 없음이며 Claude workspace는 `wrkspc_` 형식이다. 키 확인은 생성자 표의 Options.ModelsURL로 공용 Client.CheckAccess를 호출해 모델 목록 조회와 같은 인증·Options 헤더를 보내며 10초 안 확인하고 리다이렉트하지 않는다. 200만 본문과 무관하게 성공이다. 401·403은 400, 다른 upstream 실패는 502이며 키·upstream 본문은 응답에 노출하지 않는다. 키 계정에는 구독 창·토큰 만료·OAuth 갱신을 표시하지 않는다.

UI는 한도 직접 조회나 토큰 refresh를 하지 않는다. 설정 Role·모델 탭에서 목록을 고를 때만 `/api/settings/models`의 Catalog·ListedModels(NoRefresh)를 읽고 만료 시 엔진의 갱신을 요청할 수 있다. 대화·비교는 `/api/settings`의 저장된 보일 모델만 쓰고 실시간 목록을 조회하지 않는다. 키 확인 외에도 설정 읽기에서 Claude·xAI 구독 프로필을 조건부 조회하고 `.theora/data/account-profiles.json`에 캐시한다. API 키 계정은 프로필 조회에서 제외한다. 화면 요청이 모두 오프라인 읽기라는 전제를 두지 않는다.

#### 역할·병렬 수·예산·부가 설정

- 역할 카드는 구현자·검토자·조율자·보고자·정리자·회고자 여섯이다. 보고자는 Telegram 브리핑을 맡는다. curator·retro만 끌 수 있고 두 카드는 낮은 열에 배치한다. 필수 네 역할은 배열이며 선택 역할의 빈 배열은 끄기(키 삭제)로 저장한다.
- 역할 칸 머리는 높이 32의 `--bg-sub` 띠로, 이름(13/600)과 설명·상속 안내(12 muted)를 같은 줄에 두고 오른쪽 세로 가운데에 모델 추가 버튼을 둔다. 넘친 설명은 말줄임하고 title로 전체를 본다. 모델 행은 fast 토글·chevron 없는 값만의 모델 메뉴 트리거·그 오른쪽 effort 단계를 갖고, 트리거는 모델 이름(13/500)만 담고 provider(12 muted)는 트리거 밖 정보 글자다. 트리거 폭은 이름만큼이며 주어진 폭을 넘으면 이름을 말줄임하고 전체 이름은 펼친 목록 항목의 title로 본다. fast를 지원하지 않는 행도 fast 칸 자리를 둔다. 역할 사이는 선 없이 24다. 터치 기기의 44 최소 터치 규칙이 머리·행 높이보다 우선한다. effort 단계는 `/api/settings`의 선택 모델 저장 능력 목록을 따르고 미확인은 현재 값만 `지원 미확인`, 빈 목록은 현재 값만 `강도 미지원`으로 보인다. 목록 밖 저장 값은 `지원 목록에 없음`과 함께 보존하며 목록 안 값으로 바꿀 수 있다. 역할 저장은 능력 목록으로 effort를 거부하지 않는다. Fast tier가 있을 때만 토글·안내를 보이고 토글 상태 글자 없이 켜짐 모양과 aria-pressed로 알리며 숨김 자체로 저장 tier를 바꾸지 않는다. 미지원 모델로 바꿀 때는 default로 돌린다. 순서는 드래그 또는 메뉴 위로/아래로, 삭제는 메뉴에서 하며 하나뿐이면 삭제를 보이지 않는다. 상속 역할은 어느 설정을 따르는지 알린다. 부모 저장 응답의 전체 해석값·상속 표시로 다른 역할과 대기 중 초안의 before 비교 기준도 맞춘다. 화면은 해석값이 바뀐 역할만 갱신하고 대기 중 초안의 화면 값은 유지하여 무관한 역할의 입력·포커스·열린 메뉴를 버리지 않는다. 변경은 다음 run부터 적용한다.
- 사용 모델은 provider별로 후보를 고르는 다중 선택이다. 역할에 쓰는 모델은 숨길 수 없고 catalog에 없어도 현재 값·설정값은 남긴다. 선택을 저장할 때 각 이름의 창·추론 강도·Fast 능력을 함께 기록한다. 조회가 실패한 provider나 항목은 기존 저장 능력을 유지하며, 다른 모델을 고른 동작으로 실패한 항목의 창·능력을 지우지 않는다. 빈 저장 목록은 대화·비교의 후보 없음이며 능력이 없는 이름은 미확인이다. 새 모델 갱신은 후보를 다시 읽어 새 항목을 알린다. 모델 목록 실패와 목록이 비어 있음을 구분한다. 펼친 목록은 provider 묶음 머리에 `고른 수 / 전체 수`를 두고 모델을 한 줄씩 세로로 보이며, 위에 찾기 칸(대소문자 무시 부분 일치, 일치 없는 provider 묶음은 숨김)을 둔다. 모두 걸러지면 `일치하는 모델 없음`을 보인다. 재표시는 찾기 값과 글자 커서·선택 범위를 유지하며 다시 열면 비운다. 찾기 칸의 Home·End는 글자 커서를 옮기고, 키보드 이동은 보이는 항목만 돈다.
- 컨텍스트 창은 모델마다 `models.capabilities[*].context_tokens` 한 곳에 있다. `/api/settings/models` 항목은 provider 원값 `provider_tokens`(그 provider의 이번 조회가 준 양수 창, 그 밖은 0)와 provider만으로 정한 해석값 `context_tokens`를 함께 내고, 화면은 `provider_tokens`로만 provider가 창을 줬는지 판단한다. `사용 모델`의 `창` 숫자 칸은 그 provider 조회가 성공했고 `capability_lookup_failed`가 아니며 `provider_tokens`가 0인 체크된 항목 또는 역할에 쓰는 항목에만 보인다(aria-label `<id> 컨텍스트 창 (토큰)`, min 0). 조회가 실패한 provider 줄에는 칸을 두지 않는다. 칸 값은 편집 중 값 → 저장 창 순이고 0이면 빈칸이며, 빈칸이고 해석값이 양수(내장 표 포함)면 그 값을 placeholder로만 보인다. 적은 0이나 빈칸도 편집으로 남겨 저장 창을 지우며, 적지 않은 창이 저장 창으로 되살아나지 않는다. 아직 숫자가 아닌 입력(`-`, `1e`처럼 `badInput`인 상태)과 음수·비정수는 편집이 아니어서 저장 창을 바꾸지 않는다. 적은 값은 `models` 자동 저장에 실려 `models.capabilities`에 남고, 역할에 쓰지만 `models.shown`에 없는 모델에 적으면 그 키를 `shown`에 넣어 함께 저장한다. 저장이 성공하면 그 저장에 실린 편집 값만 지우고 `savedModels`가 그 값을 가지며, 실패·충돌하면 남긴다. 앞선 저장의 응답은 그 뒤에 만든 선택·편집을 되돌리지 않는다. 409로 파일을 다시 읽을 때도 저장 능력은 `savedModels`로만 들어오고 보이는 줄의 provider 조회 항목은 그대로라, provider가 준 창이 있는 모델은 창 칸이 없고 저장 본문 창도 provider 값이다. 입력은 `input`마다 편집으로 확정되어 재표시 뒤에도 남고, 값을 적은 채 포커스만 옮겨도 그 값이 저장된다. 저장 본문 창은 실패가 아니고 provider가 준 양수 창 → 편집 값 → 저장 창 순이며 해석값은 쓰지 않는다. 강도·tier는 실패면 저장값, 아니면 실시간 값이다. 역할 행에는 창 칸이 없고 역할 저장 항목은 provider·model·effort·service_tier만 담는다. 창을 모르는 모델로 역할을 저장하면 서버가 400 `roles.<role>[<n>]: <model>의 창을 모른다. 사용 모델에서 창을 적어라`를 주며 그 문구는 행 아래 `.model-error`에 보인다. 거부·소진 배지는 연결 계정 전체의 상태를 근거로 한다.
- 병렬 수는 1–16 정수만 저장한다. 예산은 보기 전용이며 `/api/settings/budget`을 열 때만 `policy.ReadBudget`·`MeasureBudget`으로 스캔한다. 다섯 상한·측정·사용률과 줄 예산 다음 단계를 보이며 실패를 0으로 숨기지 않는다.
- 프롬프트 캐시 카드는 Claude 캐시 유지 시간을 `5분`·`1시간` 라디오로 고른다(현재 값 선택, 없으면 1시간). 저장은 다른 설정과 같은 자동 저장 큐·상태 표시·409 처리를 쓰고 `/settings/cache`가 `cache.claude_ttl`만 바꾸므로 다음 Claude 요청부터 적용된다. 카드의 한 줄 안내는 쓰기 단가(5분 1.25배·1시간 2배)와 “캐시를 읽으면 유지 시간이 다시 시작되므로 다음 요청이 5분 안에 오면 둘 다 적중한다”이며, Codex·xAI·Coral은 provider가 정하므로 고르지 않는다. 같은 카드의 표는 기간(`1일`·`7일`·`30일`, 기본 7일)별 캐시 연속성이고 행은 `runs.cache`의 행 키별이다: 이어진 응답·끊김(이어진 응답 대비 정수 %)·끊긴 이유 다섯(앞부분 변경·모델·계정 변경·간격 5–60분·간격 60분 이상·원인 불명)·`5–60분 간격 적중`. 행 이름은 provider 표시 이름이고 TTL이 있으면 `5분`·`1시간`을 붙인다. 표 아래에 집계 시작 시각(기록을 가진 가장 이른 run의 시작)과 “`Claude 1시간` 행의 `5–60분 간격 적중`은 5분이었다면 만료됐을 응답이고, `Claude 5분` 행의 `간격 5–60분` 끊김은 1시간이었다면 만료 전이었을 응답이다”를 둔다. 표는 탭을 열 때와 기간을 바꿀 때만 읽고, 읽기마다 요청 세대를 두어 늦은 성공·실패가 현재 기간의 표를 덮지 않는다. 탭을 떠날 때 표를 버리고 다시 들어오면 새로 읽으며, 떠나기 전에 보낸 읽기의 늦은 성공·실패도 새 방문의 표를 덮지 않는다. 기록이 없는 기간에는 `이 기간에 기록이 없습니다`를 보이되 집계 시작 시각과 해석 안내는 그대로 두어 최근 기간에 응답이 없는 것과 기록 수집 자체가 시작되지 않은 것을 구별한다. 읽기 실패는 0으로 채우지 않고 오류로 보인다. 기록은 이 기능이 착륙한 뒤 응답부터 쌓이며 옛 응답을 되짚어 채우지 않는다.
- Jev는 password 키 입력의 취소·저장·삭제와 사용 토글을 분리한다. API는 키 존재만 보내고 키 자체를 돌려주지 않는다. 키 상태 글자는 `키 있음`·`키 없음`이다. 켜기/끄기는 자동 저장하며 실패 시 값을 되돌려 감추지 않고 오류·다시 시도를 둔다. 키가 없거나 꺼져 있으면 Jev 없이 진행한다(§8·§11).
- 자가개선은 빈도·시각·다음 예정·지난 run·현재 실행과 지금 한 번 실행을 보인다. 일정과 역할 조건은 §12다. 알림 탭의 Telegram 연결·테스트·해제는 §19를 따른다.
- 대화 탭은 프로필·새 대화 기본 범위·작업 폴더·외부 글 경계·저장·허락 규칙 순으로 보이며 켜기·끄기가 없다. 이름(빈칸이면 비서, 최대 20자)·안전 모드/자유 모드·폴더·외부 글 경계는 저장 버튼으로 함께 확정한다. 기본 범위 변경은 새 대화만 복사하고 기존 대화는 자기 범위를 유지한다. 외부 글 경계는 엄격/보통/느슨(0.5/0.65/0.95)이며 다른 저장 값은 “직접 지정 (값)”으로 남겨 움직이기 전에는 바꾸지 않는다. 없는 폴더는 “이 폴더를 찾을 수 없습니다: <경로>”로 알린다. 저장은 회전 아이콘만 보이고 끝나면 안내 줄을 비우며, 적용 시점(“이름·경계·규칙은 다음 턴부터, 기본 범위는 새 대화부터 적용됩니다.”)은 폼의 고정 도움말 글자다.
- 프로필 사진은 PNG·JPEG·WebP 파일을 고르면 canvas로 가운데 정사각형을 잘라 256×256 PNG로 줄여 즉시 업로드하며 삭제도 즉시 저장한다. 사진 작업과 규칙 저장은 이름·범위·폴더·경계의 미저장 편집을 지우지 않는다. 이름과 둥근 사진은 대화 화면 머리와 답 머리에 표시하고 사진 alt는 이름이다. 사진이 없으면 채팅 아이콘이다. 설정 키가 없어도 사진을 읽고 저장한다.
- 허락 규칙은 `이럴 때 / 실행 방식 / 어떻게 / 삭제` 표다. 명령은 시작 인자를 쉬운 문장으로, MCP 쓰기 도구는 `mcp__<서버>__<도구>`의 첫 구분자로 나눈 서버·도구로 보이고 다른 이름은 원문으로 남긴다. 일반 실행/보호 상자 밖 실행 요청은 outside의 정확한 일치이며, MCP에는 실행 방식을 두지 않는다. 바로 허락/매번 묻기/항상 막기 중 고르고, 명령은 공백으로 나누되 큰따옴표 부분을 한 인자로 받는다. MCP는 `/api/mcp`의 서버 선택·도구 목록 제안으로 저장 이름을 만든다. JSON 입력은 없다. 모드별 파일 쓰기 경계·명령 보호 상자와 큰 쓰기·외부 글 뒤 행동의 행동 판정, ask 규칙·판정 실패·잘린 쓰기·오염된 턴의 메모리 쓰기만 사람이 묻는다는 점을 설명하고, MCP 읽기 도구는 묻지 않으며 쓰기 규칙은 막기 > 묻기 > 허락, 규칙이 없으면 판정, curl 등의 바로 허락 주의를 알린다. 사진·규칙은 각자 즉시 저장하며 명시적 폼 저장과 함께 자동 저장 큐에 넣지 않는다. 승인·되돌리기는 §12·§20을 따른다.
- 대화 목록은 Telegram 대화에 Telegram 배지를 붙인다. 모든 대화 턴에 승인·차단·되돌림과 결정 카드를 함께 표시한다. 실행 중에는 되돌림을 제공하지 않는다. 초안 칸은 goal_id 없는 초안 목록과 선택한 초안 본문(설계·Task·JSON)이다. 선택한 초안이 열린 목록에서 빠지면 남은 첫 초안을 고르며 JSON 복사는 표시 중인 그 초안의 본문이다. 등록된 초안의 Goal 링크는 대화 머리에서 열고 등록 뒤에도 입력을 받는다.
- 대화 메뉴는 공통 more SVG·아이콘 버튼·툴팁으로 열며 row-menu의 색·그림자·간격 토큰을 쓴다. 열면 첫 항목(위 화살표로 열면 마지막)에 포커스를 옮기고 공통 메뉴 키 처리로 위·아래·Home·End를 지원한다. Esc·바깥 누름으로 닫으면 여는 버튼으로 돌아간다. 삭제는 맨 아래 구분선 뒤 위험 글자색으로 표시하고 마지막 확인은 위험 채움 버튼이다. 메뉴 항목은 설정(이 대화의 모드·폴더)·압축·초기화·삭제다. 압축은 완료 턴 전체를 checkpoint로 접는 job을 요청하고 초기화는 checkpoint·오염을 비우고 완료 턴에만 표식한다. 화면 기록·초안은 초기화로 지우지 않는다. 삭제는 dialog에서 한 번 확인하며 실행 중인 턴이 있으면 409와 오류를 보인다. 승인 전 취소는 쓰지 않으며 저장 거부는 dialog 입력을 유지한다.
- 폴더 Low 라벨은 sandbox 대화 전체의 folders와 sandbox 설정 기본값 folders, 공용 tmp의 합집합으로 계산한다. 범위·기본값 저장과 삭제 뒤 합집합에서 빠진 폴더만 해제한다. 실패는 저장을 되돌리지 않고 warnings에 담는다. 실행 중 정책 snapshot의 권한을 위해 해제를 미루지 않는다.
- MCP 탭은 “서버를 추가하면 대화가 이 도구를 씁니다.” 안내와 서버 목록의 이름·종류(command/URL)·허용 tool·연결 상태·tool 수·오류를 보인다. token/env는 설정 여부만 보내며 이름·command·URL·오류에서도 비밀을 가린다. 프리셋 또는 직접 추가와 삭제를 명시적으로 확정한다. 유효하지 않은 파일·서버를 덮어쓰지 않고 충돌로 알린다. 실제 연결·설정 형식은 §7·§11이다.

구현: [설정 조회](../../../cmd/theora/console_settings.go), [프로필 캐시](../../../cmd/theora/console_profile.go), [역할 입력](../../../cmd/theora/console_roles.go), [MCP 공개 projection](../../../cmd/theora/console_mcp.go).

### 18.10 사용현황 패널

사이드바 아래 사용현황은 하나의 접힌 요약과 그 위에 뜨는 계정 목록이다. 접힘은 선택한 provider의 사용 중 계정을, 펼침은 provider별 계정 순위 행을 보인다. 다시 렌더하거나 선택을 바꿔도 열림·스크롤·키보드 포커스를 지킨다.

메뉴의 닫힘→열림 때 기존 `/quota/refresh`를 한 번 요청한다. 열린 채 재렌더·계정 선택·조회 중 반복 열기는 추가 요청하지 않는다. 엔진이 꺼져 있으면 요청하지 않고 엔진 정지로 알린다. refresh는 엔진을 깨워 한도를 수집하는 동작이며 UI가 provider 한도 API를 부르지 않는다. 관측 완료·오류·시간 초과 뒤 다시 열면 다시 시도할 수 있다.

- 패널 제목은 `사용현황 · <프로젝트>`와 조회 중·정지·오류 상태다. provider 이름을 계정마다 반복하지 않으며 정상 사용 중·대기·연결됨 문구 대신 예외 상태만 보인다. 연결 안 됨·거부·소진·조회 오류와 계정 설정 접근은 남긴다.
- 이메일은 local part 일부와 `***`로 가리고 도메인은 남긴다. 짧은 이메일도 적어도 한 글자를 숨기며 title·접근성 이름에도 원문을 노출하지 않는다. 별칭·서버 식별자는 바꾸지 않는다.
- 키 계정도 같은 이름·예외 상태 배지 틀을 쓰며 창 자리에는 잔액이 있으면 `잔액 <값>`, 없으면 `API 크레딧`을 보인다. 설정 계정 표도 같은 문구를 쓴다. 연결된 계정 중 Claude 키 계정만 조회 대상에서 빼며, Coral 키만 있어도 관측 또는 오류가 올 때까지 조회 중을 유지한다. Claude 키에는 관측·조회 오류 줄을 두지 않고 Coral 키에는 마지막 잔액·관측 시각·조회 오류를 함께 남긴다.
- Coral Credits는 `$`가 붙은 달러 금액 문자열이므로 소수점 버림·천 단위 변환 없이 그대로 보인다. 그 밖의 크레딧 숫자는 소수점을 버리고 천 단위 구분자를 쓰되 0·정보 없음·무제한 같은 비숫자 의미를 구별한다. 실제 잔액·라우팅 판단을 표시 변환으로 바꾸지 않는다.
- 창별 기간·정수 사용률·사용량 바·리셋 남은 시간·리셋 일시를 보인다. 남은 시간과 일시는 같은 시각 기준이다. 지난 리셋을 다음 창 길이로 추정하지 않으며 최신 조회에도 과거/누락이면 `갱신 대기`·`—`로 보인다. 마지막 관측 시각과 실패를 남겨 오래된 값이 최신처럼 보이지 않게 한다.

### 18.11 HTTP 경로와 데이터

다음 표의 project는 등록된 출처 ID다. query 중복·미지 인자를 허용하는 것으로 해석하지 않는다. 출처별 보드·완료 query는 `project,q`, 완료에만 `page,view,sort,dir`를 받으며 page는 양수, view는 `goals|tasks`, sort는 `goal|task|attempt|completed`, dir은 `asc|desc`다.

#### 화면·읽기

| GET 경로 | 내용 |
|---|---|
| `/`, `/tasks`, `/done`, `/projects`, `/usage-view` | 보드·완료·프로젝트·사용량 화면 shell. |
| `/task/<goal>/<task>` | 출처·목록 query를 유지하는 Task 상세 shell. |
| `/compare`, `/compare/report/<id>` | 비교 목록·보고서 shell. |
| `/settings`, `/settings/accounts`, `/settings/roles`, `/settings/execution`, `/settings/budget`, `/settings/mcp`, `/settings/chat`, `/settings/notify`, `/settings/theme` | 설정 shell. `/settings/execution`은 병렬 수·프롬프트 캐시·코드 예산 카드다. 옛 `/settings/budget`은 모르는 탭 키처럼 계정 화면을 연다. 대화 프로필과 새 대화 기본 범위는 `/settings/chat`에서 편집한다. |
| `/design`, `/design/<chat>` | 한 대화 화면. `/assistant`는 404다. 대화와 승인 계약은 §20·§12. |
| `/visual`, `/static/<name>` | 격리 그림 shell과 허용 자산(18.2·18.6). |
| `/events[?project=<id,...>]` | 18.3의 출처별 SSE. 모르는·읽을 수 없는 출처와 다른 query는 400. |
| `/api/snapshot` | 시작 프로젝트의 `project,engine,control,execution,counts,providers,goals,tasks,graph_tasks,inbox,judge`. 브라우저 보드 갱신용 재조회 경로로 쓰지 않는다. |
| `/api/projects` | `projects,execution,partial,registry_error`. 출처마다 id·name·path·branch·current·error·counts. |
| `/api/project-board` | 출처별 `goals,tasks,goal_tasks,graph_sources,counts,execution`과 부분 결과 정보. 브라우저는 SSE 행으로 보드를 구성한다. |
| `/api/project-done` | 입력 `project,q,view,sort,dir,page`와 반복 가능한 `goal`(비어 있지 않은 출처/Goal 키, 사라진 값도 허용). 출력 `projects,execution,partial,registry_error,counts,view,rows,groups,total,page,goal_options`. `goal_options`는 Goal 필터·페이지 적용 전 검색된 전체 완료 집합의 `{value,label,count}` 목록이며 count는 완료 Task 수다. 18.8의 합산·정렬·페이지 계약. |
| `/api/done` | 시작 프로젝트 완료 행·페이지 조회. |
| `/api/task/<goal>/<task>[?project=…]` | Task 행, spec·brief·touches·before/after·related·runs·merged_commit·execution_control·execution_before. related는 seq·title·status를 포함한다. |
| `/api/goal/<goal>[?project=…]` | Goal id·title·seq·summary·spec/design·issue·status·tasks·execution. |
| `/api/log/<goal>/<task>[?project=…]` | 요약 run 배열. attempt·run·after 범위 또는 event 상세는 18.6. |
| `/api/quotas` | 계정별 provider·key·name·kind·rank·state·until·connected·account·plan·credits·credit_state·windows·observed_at·error/error_at. |
| `/api/settings` | revision·roles·roles_inherited·accounts·login_error·models·models_shown·limits·cache(`claude_ttl`)·credits·judge(키 존재·enabled·url)·retro·assistant·telegram 공개 필드. assistant는 키가 없으면 기본값으로 채워 선택 name과 avatar(사진 mtime 나노초 문자열, 없으면 빈 문자열)를 포함한다. 사진 교체를 반영하도록 `/api/assistant/avatar?v=<avatar>`로 읽는다. budget은 싣지 않는다. |
| `/api/assistant/avatar` | 저장 사진 원문. sniff한 Content-Type·nosniff·Cache-Control: no-cache, 없으면 404. 대화 상세와 같은 Sec-Fetch-Site 보호를 받는다. |
| `/api/settings/models`, `/api/settings/budget`, `/api/settings/cache?days=1\|7\|30`, `/api/mcp` | 후보와 provider별 상태, 예산 측정, 기간별 캐시 연속성 행(provider·ttl·저장된 이유별 수와 `hit_5_60`·집계 시작 시각), 비밀을 가린 MCP 서버 목록. `days`가 없으면 7일이고 명시한 빈 값·다른 값·중복·`days` 밖의 인자·파싱할 수 없는 query는 store 조회 전에 400이며, 집계 시작 시각은 고른 기간에 행이 없어도 기록된 가장 이른 run의 시작을 준다(기록이 하나도 없을 때만 null). |
| `/api/usage?by=goal\|stage\|model` | 해당 사용량 rows·total과 Jev 자료. |
| `/api/compare`, `/api/compare/report/<id>`, `/api/compare/candidates` | 비교 목록·보고서·후보. 후보는 q·page로 검색하며 50개씩 제공한다. |
| `/status[/<goal>]`, `/log/<goal>/<task>`, `/usage[/<by>]` | CLI와 같은 텍스트 출력. log는 project 출처를 지원한다. `/usage`는 HTML Accept일 때 사용량 화면이다. |
| `/api/design`, `/api/design/*` | 모든 종류의 대화 목록·턴·stream·첨부. 상세는 chat의 mode·folders·checkpoint 유무, drafts(id·title·revision·goal_id·body), turns의 asks·blocked·undo를 포함한다. 목록은 대화별 `unread_answers`·`unread_errors`, 턴은 `unread`를 싣는다. `/api/assistant`는 404다. 나머지 필드·검증은 §20. |

현재 출처의 engine은 프로세스 상태·revision·binary_revision·ui_revision·ui_page·ui_style·재시작·stop_reason·stopped_at·rebuild를 포함한다. 내부 `touch_waits`는 Task의 `waits`로 변환하고 JSON에서 제거한다. Task에는 seq·goal_seq·상태·단계·시도·회차·직접 의존·links·waits·depth를 싣는다. 실행 제어는 `supported,contract,available,auto_start,generation`, 계약 1 Task execution은 `selected,active,paused,stopping,state,active_run_id,goal_review_run_id,generation,command_generation,first_request_order`를 구분한다. inbox의 seq·task_title·run·limit_seq·key 등 사건 필드는 §19가 정한다.

#### 쓰기

| POST 경로 | 입력·응답 및 경계 |
|---|---|
| `/task/answer`, `/task/retry`, `/task/tell`, `/task/grant`, `/goal/close` | 18.2의 form. 상태 검증·전이는 §4·§10이며 성공하면 엔진을 깨운다. |
| `/task/approve_run` | `{goal,task,seq,approve}`. 명령 승인/거부, 원래 질문·허용 명령 경계는 §7·§13. |
| `/execution` | `{project,scope,action,target,expected_generation,enabled?}`. scope는 task/goal/project, target은 각각 g/t·g·빈 문자열. auto는 project·빈 target·boolean enabled 필수, start/stop에는 enabled 금지. project query를 쓰면 본문과 같아야 한다. 응답은 출처·범위·동작·대상·accepted와 가능한 generation·control·error이며 snapshot은 없다. |
| `/run/control` | `{action,target?}`. 계약 0의 start·stop·until·halt 제어. |
| `/run/goal` | `{goal,action:"start\|stop"}` → `{goal,stopped}`. 일반 Goal의 계약 0 화면과 비교 전용 어댑터. |
| `/engine/start`, `/engine/stop`, `/engine/reload`, `/ui/restart`, `/ui/stop` | 프로세스 제어 요청. §15. |
| `/project/add` | `{path,branch?}` → 200 `{output}`(§10.2의 add 요약 원문). branch 생략은 main이며 미지 키·빈 path·빈 branch·상대 경로는 400이다. 브라우저에는 cwd가 없으므로 절대 경로만 받는다. CLI의 `projectAddWithGit` 절차로 검증·파일·설정·홈 목록을 기록한다. 검증 실패(exit 2)·이미 추가됨은 400, 그 밖의 실패는 500이고 error에 출력과 오류를 모두 담는다. 목록 기록 실패는 CLI처럼 WARN을 포함한 성공이다. |
| `/goal/add` | Goal 카드 JSON, 등록·issue·중복 검증은 §4·§19·§20. |
| `/compare/add` | CLI와 같은 `{id,arms,tasks}` plan → `{goal,pairs,tasks}`. arm 항목은 provider·model·effort·service_tier만 담고 창은 그 모델의 저장 능력으로 해석하므로 arm 창 키는 모르는 키다. 저장된 보일 모델로 검증하며 provider를 조회하지 않는다. 검증 400·중복 409. |
| `/settings/roles`, `/settings/models`, `/settings/retro` | `{role,before,entries}`, `{revision,shown,capabilities?}`, `{revision,retro}` → 새 revision(역할 저장은 저장 뒤 해석한 전체 roles·roles_inherited도 반환). 충돌 409·검증 400. |
| `/settings/limits` | `{max_parallel_tasks}`. 1–16 정수만 저장. |
| `/settings/cache` | `{claude_ttl:"5m"\|"1h"}`. `cache.claude_ttl`만 바꾸고 다른 키 원문을 보존하며 다른 값은 400이다. limits와 같은 자동 저장·상태 표시·409 처리를 쓴다. 저장 뒤 엔진을 깨워 다음 Claude 요청부터 적용한다. |
| `/provider/connect`, `/provider/disconnect`, `/provider/order` | 표에서 Login인 provider 로그인·계정별 해제·순서 저장. 등록되지 않은 provider와 Login이 아닌 provider의 연결은 400. 로그인 응답은 url과 필요 시 code. |
| `/provider/key`, `/provider/credits` | `{provider,key,workspace_id?}`(provider는 표에서 Key인 항목, workspace는 Claude만), `{account,allow}`. 키 확인·계정별 크레딧 설정. |
| `/quota/refresh` | `{}`. 엔진이 한도를 수집하도록 요청하며 관측 결과는 quota 패널 읽기로 확인한다. |
| `/judge/key`, `/judge/delete`, `/judge/enabled` | `{key}`, `{}`, `{enabled}`. 존재 여부와 공개 상태만 응답하며 키는 보내지 않는다. |
| `/settings/assistant`, `/settings/assistant/rule`, `/design/decide`, `/design/undo` | 공유 프로필·새 대화 기본값·규칙과 턴 승인·되돌리기. 설정 본문은 name·mode·folders·detect_threshold이며 enabled는 거부한다. 키·사진·규칙을 끄기 저장으로 지우지 않는다. §11·§12·§20. |
| `/settings/assistant/avatar`, `/settings/assistant/avatar/delete` | 업로드는 1 MiB 이하 이미지 원문이며 sniff가 PNG·JPEG·WebP일 때만 0600 temp+rename으로 `.theora/data/assistant-avatar`에 저장한다. 다른 형식·초과는 400. 삭제는 없을 때도 200이다. 두 경로는 기존 Origin·Sec-Fetch-Site 검사를 받는다. |
| `/mcp/add`, `/mcp/delete` | 프리셋 또는 이름·command/URL·token 추가, 이름으로 삭제. 비밀 응답 금지. |
| `/retro/run` | `{}`. 설정된 회고 역할을 지금 한 번 요청(§12). |
| `/inbox/dismiss`, `/telegram/token`, `/telegram/bind`, `/telegram/test`, `/telegram/unbind` | 받은편지함 숨김·Telegram 설정/검사. 입력·응답은 §19. |
| `/design/delete`, `/design/scope`, `/design/compact`, `/design/reset` | {chat} (scope는 mode·folders 추가). 실행 중 삭제 409, 없는 대화 404, 범위 검증 실패 400. 압축 job 요청·문맥 초기화는 §20의 checkpoint 규칙을 따른다. |
| `/design/model`, `/design/send`, `/design/register`, `/design/stop`, `/design/read`, `/design/queue/edit`, `/design/queue/cancel`, `/design/queue/now`, `/design/choice/answer` | 방 모델 즉시 저장·설계 전송·등록·중단·읽음 표시·예약 편집/취소/즉시 전달·선택 답변. 입력·응답은 §20. |

`/execution` 외 모든 쓰기는 외부 project를 지정하면 403이다. 현재 프로젝트를 명시해도 다른 query는 거부한다. form과 JSON 두 경계에 같은 출처 검사를 적용하여 읽기 전용 상세에서 요청을 직접 만들어도 운영 대상을 바꾸지 못하게 한다.
