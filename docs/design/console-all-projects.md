# 콘솔 하나로 모든 프로젝트를 운영한다 (console-all-projects)

콘솔은 등록된 모든 프로젝트의 Task·Goal·엔진·설계 대화·받은편지함을 같은 동작으로 다루고, 보드의 프로젝트 선택은 보이는 범위만 좁히며, 역할·모델·provider 설정은 프로젝트끼리 함께 쓴다.

## 0. 결과

사용자 요청(2026-10-22):

- "설계에 '콘솔을 띄운 프로젝트 하나뿐'이라는게 써있는게 이상한데? theora를 열어서 여러 프로젝트를 관리할 수 있는게 맞는데?"
- "단일콘솔로 여러 프로젝트를 관리할 수 있게 하는 골이 하나고." 프로젝트 추가·제거·수정은 별도 Goal [project-manage](project-manage.md)다.
- "보드에서 고른 프로젝트가 조작대상이라기 보다는, 전체 프로젝트가 다 조작 대상이고, 그 중 우리는 프로젝트별로 필터링 해서 조작할수도 있는거고, 아닐수도 있는거야. 굳이 전체를 막을 이유가 없어."
- "설정도 프로젝트별 설정이 필요해질 수는 있지만, 적어도 롤/모델/프로바이더는 당장 프로젝트별 설정이 필요하지 않아."

배경: [console-project-board](console-project-board.md) §0은 "전체 조회부터 구현하고 실행·설정·한도·엔진 제어는 콘솔 시작 프로젝트에 유지"를 첫 단계로 정했다. 그 뒤 Task 실행 선택만 다른 프로젝트로 넓혔다(`/execution`). 그 결과가 DESIGN §18.1 "운영 대상은 콘솔을 시작한 프로젝트다"(`docs/core/design/18-console.md:5`)로 남았다. 이 Goal이 그 다음 단계다.

### 0.1 이뤄질 상태

1. **모든 등록 프로젝트가 조작 대상이다.**
   - Task·Goal 행과 상세의 동작은 어느 프로젝트든 같다(재시도·답·지시·한도 승인·명령 승인·Goal 닫기·시작/정지).
   - 그 행이 속한 프로젝트에 적용된다.
   - `읽기 전용`·`운영 대상` 표시와 외부 프로젝트 쓰기 403은 없어진다.
2. **보드의 프로젝트 선택은 필터일 뿐이다.** `전체`에서도 모든 동작을 쓸 수 있다. 행마다 프로젝트 이름이 보이고, 동작은 그 행의 프로젝트로 간다.
3. **Goal 추가는 프로젝트를 고른다.** 대화상자에 `프로젝트` 선택이 있다. 기본값은 보드에서 고른 프로젝트이고, `전체`이면 사람이 고른다. Goal은 그 프로젝트의 DB에 등록된다.
4. **엔진은 프로젝트마다 하나이고 콘솔이 각각 다룬다.**
   - 프로젝트 표에 `엔진` 열을 새로 두어 그 프로젝트 엔진의 상태와 시작/정지를 보인다. 지금의 `실행` 열(실행 중 Task 수)은 그대로다.
   - 머리 엔진 메뉴는 보드에서 고른 프로젝트의 엔진을 다룬다. `전체`이면 프로젝트별 엔진 목록을 보인다.
   - 다시 읽기도 그 프로젝트에 간다. 사용량 새로고침은 계정이 공용이므로 지금처럼 하나다.
   - 엔진 사건(시작·정지·교체·오류) 알림은 모든 프로젝트에서 받는다.
5. **설계 대화와 받은편지함은 모든 프로젝트를 다룬다.**
   - 대화 목록은 모든 프로젝트의 대화를 프로젝트 이름과 함께 보인다.
   - 새 대화는 프로젝트를 고른다. 기본값은 보드에서 고른 프로젝트다.
   - 설계자 run은 그 프로젝트 엔진에서 돈다. 그 엔진이 꺼져 있으면 입력은 엔진이 켜질 때까지 대기로 보인다(지금 규칙).
   - 받은편지함은 모든 프로젝트의 항목을 프로젝트 이름과 함께 보이고, 그 항목의 프로젝트에서 처리한다.
6. **설정은 함께 쓴다.**
   - 프로젝트 설정의 새 키 `project.settings`(절대 경로)가 가리키는 디렉터리에서 다음을 읽고 쓴다: 역할·모델·한도·회고·비서·캐시 설정(`theora.json`의 `project` 밖 키), 계정·인증·계정 순서·크레딧, MCP, 판정기, Telegram 파일.
   - 키가 없으면 지금처럼 그 프로젝트 자신의 `.theora/config`다.
   - `project add`는 명령을 실행한 곳이 Theora 프로젝트이면 새 프로젝트에 이 키를 쓴다. 값은 그 프로젝트의 설정 디렉터리다(콘솔에서는 콘솔을 띄운 프로젝트, CLI에서는 cwd). 아니면 키를 쓰지 않아 지금처럼 자기 설정으로 돈다. 새 공용 위치를 따로 만들지 않는다. 키를 쓸 때 새 프로젝트 파일에는 `project`만 담는다. 그 파일의 다른 키는 읽지 않으므로 기본값 전체를 써 두면 매번 버림 WARN만 남는다.
   - "명령을 실행한 곳이 Theora 프로젝트"는 `<cwd>/.theora/config/theora.json`이 있다는 뜻이다(`projectCreate`가 이미 받는 `cwd`, `cmd/theora/project.go:132,163,298`).
   - 그래서 이 저장소는 손대지 않고, 앞으로 추가하면서 설정을 새로 만드는 프로젝트는 이 저장소의 계정·역할·모델을 그대로 쓴다. 설정이 이미 있는 디렉터리를 추가하면 그 설정을 바꾸지 않는다([project-manage](project-manage.md) 0.1-4). 그 프로젝트도 함께 쓰려면 그 설정에 `project.settings`를 사람이 적는다.
   - 설정 화면 하나가 모두에게 적용되고, 각 엔진은 다음 run부터 반영한다(지금의 다시 읽기 규칙, DESIGN §11.6).
   - `.theora/data`(DB·사용량 관측·계정 상태)는 프로젝트별로 남는다.
7. **여러 엔진이 같은 인증 파일을 써도 토큰이 깨지지 않는다.** 인증 갱신(refresh token 교환)은 그 인증 파일 옆 잠금 파일의 OS 배타 잠금을 쥔 채 한다. 프로세스가 죽으면 OS가 잠금을 푼다. 다른 프로세스가 먼저 갱신했으면 다시 교환하지 않고 그 결과를 받는다. "먼저 갱신했다"는 파일의 access token이 이 프로세스가 보낸 것과 다르다는 뜻이다. 지금 규칙은 refresh token을 비교하는데(`core/codex/auth.go:254-260`), refresh token을 돌려주지 않는 provider는 갱신 뒤에도 refresh token이 같아(`auth.go:246-248`) 이 비교로는 앞선 갱신을 알 수 없다.

### 0.2 확인

- **리뷰 전 필수:** 각 Task에 적은 `go test` 명령이 exit 0이다. 검사는 동작만 본다.
  - 다른 프로젝트 행 동작이 그 프로젝트 DB만 바꾸는지(두 임시 프로젝트 fixture).
  - `전체`에서 동작과 Goal 추가가 되는지.
  - 엔진 시작·정지 요청이 요청한 프로젝트로 가는지(대역 실행).
  - `project.settings`의 병합과 쓰기 대상.
  - 동시 인증 갱신이 교환을 한 번만 하는지.
  - 대화·받은편지함 항목의 출처별 처리.
  - 시작 출처가 아닌 출처의 화면 base도 같은 필드(engine·inbox)를 갖는지.

  전체 검사는 gate가 한다.
- **착륙 뒤 운영 관찰(운영 세션, 필수 검사 아님):** [project-manage](project-manage.md)로 임시 프로젝트 하나를 추가한 뒤, 실제 콘솔에서 다음을 보고 `.theora/evidence/console-all-projects/`에 캡처와 로그를 남긴다.
  1. 그 프로젝트의 엔진 시작.
  2. 보드 `전체`에서 그 프로젝트에 Goal 추가와 1-Task Goal 착륙.
  3. 설계 대화 하나.
  4. 이 저장소 엔진과 동시에 도는 동안 인증 오류가 없다.

## 1. 부족한 것

1-1. **쓰기는 시작 프로젝트로만 간다.**
- 모든 쓰기 경로는 시작 프로젝트의 store `s`와 `consoleControl.project`로 처리된다(`cmd/theora/console_write.go:56-59,152-185`, `cmd/theora/ui.go:47-48,129,169-199`).
- 다른 프로젝트를 `?project=`로 지정하면 403이다(`cmd/theora/console_project_detail.go:119-128`).
- 예외는 `/execution` 하나다(`cmd/theora/console_project_detail.go:106`, `cmd/theora/console_execution.go:113-135`).

1-2. **다른 프로젝트 DB는 읽기로만 연다.** `store.OpenReadOnly`(`cmd/theora/console_projects.go:56,113-119`, `cmd/theora/console_project_detail.go:39-100`).

1-3. **브라우저가 행 출처가 아닌 시작 프로젝트를 보낸다.**
- `post()`가 언제나 `currentProject()`를 붙인다(`cmd/theora/console/console.js:2331`).
- 다른 프로젝트 행은 `readonly:!p.current`이다(`console.js:166,170,1037,1737,1834,1859`).
- `sendAction`은 "외부 프로젝트는 읽기 전용입니다."로 막는다(`console.js:2665`).
- views.js는 보류·재시도·until·Goal 시작/정지를 숨기고 `운영 대상`/`읽기 전용`을 붙인다(`cmd/theora/console/views.js:398,404,410,469,476,489,625,635,685`).
- 보드의 `Goal 추가`는 다른 프로젝트를 고르면 숨는다(`console.js:374`).

1-4. **Goal 추가·비교·설계·받은편지함이 시작 프로젝트에 묶여 있다.**
- `/goal/add`(`cmd/theora/console_write.go:347-365`).
- `/design/*`와 `/api/design`(`cmd/theora/console_design.go:28-56`, `cmd/theora/console_api.go:187`).
- 받은편지함 숨김 파일과 항목(`cmd/theora/console_inbox.go:26-28,146-182,235`).

1-5. **엔진 제어가 시작 프로젝트에 묶여 있다.**
- `/engine/stop`·`/engine/reload`·`/quota/refresh`는 `c.project`에 신호 파일을 쓴다(`cmd/theora/console_lifecycle.go:27-47`).
- `/engine/start`는 `startExecutionEngine(c.project)`다(`cmd/theora/console_write.go:221-236`, `cmd/theora/console_lifecycle.go:60-78`).
- 엔진 메뉴는 `state.snapshot.engine` 하나다(`console.js:744`).
- 엔진 사건 구독과 재접속 감시도 시작 프로젝트만 본다(`console.js:2916-2922`, `cmd/theora/ui_lifecycle.go:43`, `cmd/theora/console_events.go:219-256`).
- 다른 프로젝트 엔진을 띄우는 코드는 이미 있다. `launchExecution(source.Path)`가 `theora run --project <path>`를 띄우고 경로별로 추적한다(`cmd/theora/console_execution.go:283-314`). 신호 쓰기·엔진 관측 함수도 프로젝트 인자를 받는다(`cmd/theora/parent_signals.go:98-104`, `cmd/theora/console_snapshot.go:514`).

1-6. **설정·계정이 프로젝트마다 따로다.**
- `theora.json`(역할·한도·모델·회고·비서·캐시)과 인증·계정·순서·MCP·판정기·Telegram 파일이 모두 `<project>/.theora/config` 아래 있다. 아래의 각 함수가 그 프로젝트 경로로 연다:
  - 읽기: `core/config/config.go:139-173`.
  - 인증·계정: `cmd/theora/run.go:453-454`, `cmd/theora/console_provider.go:25`, `cmd/theora/console_accounts.go:21,103`, `cmd/theora/console_order.go:43,108`.
  - MCP: `cmd/theora/console_mcp.go:146`, `core/engine/designer.go:257`.
  - 판정기: `cmd/theora/judge.go`.
  - Telegram: `cmd/theora/telegram.go:75`.
  - 설정 다시 읽기: `cmd/theora/settings_reload.go:30`.
- 새로 추가한 프로젝트는 계정이 없어 provider를 부를 수 없다. 설정 화면은 시작 프로젝트 파일만 고친다.

1-7. **인증 갱신 잠금이 프로세스 안에만 있다.** `Auth.refresh`는 `a.mu`(프로세스 안 mutex) 아래에서 교환한 뒤, 파일의 refresh token이 바뀌었으면 그것을 받아들인다(`core/codex/auth.go:209-268`). 두 프로세스가 같은 refresh token으로 동시에 교환하면 회전 방식의 provider에서 한쪽 교환이 실패할 수 있다. 지금도 UI와 엔진이 같은 파일을 쓰지만, 엔진이 프로젝트 수만큼 늘면 겹칠 가능성이 커진다.

1-8. **문서·계약이 단일 운영 대상을 적는다.** DESIGN §18.1·§18.2·§18.3·§18.4·§18.6·§18.8·§18.11(`docs/core/design/18-console.md:5,44,62,139,157,179,276,278,324`), TESTS.md `ExecutionRequests`(`docs/core/TESTS.md:263`)·`ConsoleNavigation`(`:271`). 테스트: `caseConsoleExecutionScope`(`cmd/theora/console_execution_contract_test.go:136-138`), `caseConsoleProjectInput`(`cmd/theora/project_add_contract_test.go:220-224`), `console_project_route_test.mjs:349,377-381,712`.

1-9. **외부 출처의 화면 base에는 엔진·받은편지함이 없다.** 출처별 SSE base는 `{goals,tasks,counts,execution}`이고, engine·inbox는 시작 출처에만 실린다(`cmd/theora/screen_rows.go:248-255,275`). 화면 모델이 시작 출처를 특별 취급한다.

1-10. **쓰기 처리기가 시작 프로젝트를 암묵 대상으로 쓴다.** 처리기는 `consoleControl.project`와 넘겨받은 `s`로 대상을 정한다. 예: 명령 승인은 `connectProjectWake(c.project, …)`라 다른 프로젝트 승인도 시작 프로젝트 엔진을 깨운다(`cmd/theora/console_inbox.go:257`). 생성 때 붙잡은 closure도 있다. `wakeSettings`는 시작 프로젝트로 고정되고(`cmd/theora/console_write.go:57`), 설계 입력·전달·중단이 그것을 부른다(`cmd/theora/console_chat.go:98,177`, `cmd/theora/console_design_delivery.go:57`, `cmd/theora/console_design_stop.go:32`). `c.project`·`c.wake`·`c.wakeSettings`의 쓰임은 cmd/theora production 파일 25개에 있다(2026-10-22 main). 처리기마다 출처를 따로 고치면 빠뜨리는 곳이 생긴다.

1-11. **설정 다시 읽기와 사건 감시가 한 파일·한 출처만 본다.** 다시 읽기는 자기 `theora.json` bytes의 hash만 비교한다(`cmd/theora/settings_reload.go:41-52`). 엔진 재접속 감시는 시작 때 시작 프로젝트에 한 번 열린다(`cmd/theora/ui_lifecycle.go:43`). 사건 기본 출처는 `Sources[0]`이다(`cmd/theora/console_events.go:164`).

1-12. **설계 턴 stream이 시작 프로젝트에 고정돼 있다.** `designStreamSource{signals, project}`를 시작 프로젝트로 만들고(`cmd/theora/ui.go:90`), stream은 그 프로젝트의 변경만 구독한다(`cmd/theora/console_design_stream.go:69`). 다른 프로젝트 대화의 답이 흘러오지 않는다.

## 2. 쓰기 경계

- **출처를 받는 경로와 받지 않는 경로를 경계 하나가 정한다.** 공용 쓰기 경계 `consoleProjectWrite`(`cmd/theora/console_project_detail.go:105-137`)가 경로 표 하나로 나눈다. 기준은 "그 쓰기가 한 프로젝트의 DB·엔진을 바꾸는가"다.
  - **출처를 받는 경로**는 한 프로젝트의 DB·엔진을 바꾼다. 예: Task·Goal 조작, `/execution`, 엔진 시작·정지·다시 읽기, 설계 대화, 받은편지함 처리·명령 승인, 회고 실행, 비교 등록.
  - **받지 않는 경로**는 공용 설정·계정·콘솔 프로세스·등록 목록을 바꾼다. 예: 설정·provider·판정기·Telegram·MCP·사용량 새로고침·UI 수명, `/project/` 접두의 경로 전체([project-manage](project-manage.md) §4).
  - 구현자는 실제 쓰기 경로 전부(`consoleWritePath`와 `uiWrite`의 경로)를 이 기준으로 빠짐없이 나눠 표에 둔다.
  - 처리기 안의 공용 설정 접근은 쓰기든 읽기든 `home`의 설정이다(예: 새 대화의 시작 모델, `cmd/theora/console_chat.go:74`, `cmd/theora/console_design.go:273,313`). 대상 프로젝트의 설정을 따로 읽지 않는다. 설정은 공용이기 때문이다(§0.1-6).
  - 지정 없음과 현재 출처 지정은 둘 다 시작 프로젝트다(지금 규칙). 받는 경로에 다른 출처를 지정하면 그 프로젝트다. 받지 않는 경로에 다른 출처를 지정하면 400이다. 등록 목록에 없는 id는 400이다.
- **공유 상태와 요청 대상을 나눈다.**
  - 지금 `consoleControl`은 프로세스가 하나만 가져야 하는 공유 상태(`mu`와 그것이 지키는 `execution` 표, signals, telegram, 모델 캐시: `cmd/theora/console_write.go:25-54`, `console_execution.go:269-281`)와 대상 프로젝트(`project`·`wake` 필드, 그것을 붙잡은 `wakeSettings` closure)를 한 struct에 든다(1-10).
  - 대상 필드와 closure를 없앤다. 콘솔 자신의 프로젝트가 필요한 곳(공용 설정 디렉터리, Telegram, UI 수명)은 이름을 바꾼 `home` 필드를 쓴다. 대상이 필요한 곳은 요청 대상 `consoleTarget{path, store, wake}`을 인자로 받는다. 경계 함수가 요청마다 이 값을 만든다.
  - 필드 이름이 바뀌므로 기존 쓰임이 모두 컴파일 오류로 드러난다. production 파일과, 필드·closure를 대입하거나 struct 리터럴로 만드는 테스트 파일이 그 범위다. Task의 변경 허용 경로는 이 참조 목록 전체(grep `wakeSettings|consoleControl{|c.project|c.wake|control.project|control.wake`)로 정한다. 구현자는 쓰임마다 `home`인지 대상인지를 위 경로 기준으로 정한다. 빠뜨린 곳이 컴파일로 남지 않는다.
  - 공유 상태는 복사하지 않으므로 직렬화(`console_execution.go:133`)가 그대로다.
- **요청 대상 store.** 시작 프로젝트(`home`)가 대상이면 콘솔이 이미 연 장수 store `s`를 쓴다(`cmd/theora/console_project_detail.go:37-38,105`). 다른 출처면 요청마다 그 프로젝트 DB를 `store.Open`으로 열고 닫는다. 어느 쪽이든 실행 계약은 검사하지 않는다. 계약 검사는 지금처럼 `/execution`의 `consoleExecutionStore`(`console_execution.go:188-209`)에만 있다. 그래서 계약 0인 새 DB에도 Goal 등록·엔진 시작이 된다.
- 등록된 프로젝트에는 언제나 DB가 있다. [project-manage](project-manage.md)의 `project-registry`가 추가·목록 등록·갈음 때 store를 열어 만든다. 그래서 이 경계는 "설정만 있고 DB 없음"을 따로 다루지 않는다. DB를 열 수 없는 출처는 지금처럼 오류 출처이고, 그 쓰기는 400이다.
- Origin·Host·크기 경계(§18.2)는 그대로다. 같은 이름의 Goal·Task가 여러 프로젝트에 있어도 출처 id가 대상을 정한다.
- 쓰기 뒤 wake는 요청 대상의 `wake`, 곧 그 프로젝트 엔진의 endpoint로 간다(§15 "프로젝트별 접속"의 기존 해석).
- **브라우저.** `post(path, data, source)`의 `source`는 출처를 받는 동작의 호출자만 넘긴다. 넘기는 값은 그 행·상세·알림·받은편지함 항목의 출처다. 기본은 출처 없음이다. 지금처럼 모든 쓰기에 현재 출처를 붙이지 않는다(`cmd/theora/console/console.js:27,2331`).

## 3. 엔진

- `/engine/start|stop|reload`가 `?project=`를 받는다. 처리는 지금 함수에 요청 대상의 경로를 넘긴다.
- **콘솔이 띄우는 엔진은 언제나 지원 냉기동 부모다.**
  - 지금 `/engine/start`는 DB 계약이 0이면 옛 `run --start` 경로로 간다(`cmd/theora/console_write.go:226-235`).
  - 새로 만든 DB는 `run_control` 행이 없어 계약 0이다(`core/store/execution_schema.go:47-49`). 계약 1은 지원 부모의 냉기동이 올린다(`cmd/theora/parent.go:107-108`, §15.1). 그래서 새 프로젝트는 콘솔에서 시작할 수 없었다.
  - 이 저장소는 이미 계약 1로 돈다(`.theora/runtime/execution.json` 있음). 계약 0은 옛 DB에만 남은 전환 상태다.
  - 따라서 `/engine/start`는 DB 계약과 관계없이 `startExecutionEngine`→`launchExecution` 경로로 간다. 계약 0 DB는 그 냉기동이 §15.1의 잠금·백업·전환으로 계약 1로 올린다. 콘솔의 계약 0 시작 갈래와 `enginePID`는 없앤다.
- **콘솔에는 계약 0 화면·제어가 없다.** 계약 0 DB는 콘솔에게 "아직 엔진을 켜지 않은 프로젝트"일 뿐이다. 엔진 메뉴는 `엔진 켜기`이고, Task 실행 선택은 엔진이 켜질 때까지 지금처럼 거부된다(`/execution`의 계약 검사, `cmd/theora/console_execution.go:188-209`).
  - 지금 콘솔에는 계약 0 전용 화면·제어가 남아 있다. 엔진 메뉴의 `전체 시작/종료/긴급종료`(`cmd/theora/console/console.js:717,735,761-764`), Goal 머리의 시작/종료와 `이 Goal까지 실행`(`cmd/theora/console/views.js:415,489,685`), 그리고 이를 받는 `/run/control`(`cmd/theora/console_write.go:67,165`, `cmd/theora/console_lifecycle.go:99-202`의 `runControl`·`startRunControl`·`startEngine`·`enginePID`)이다. 지금까지는 외부 출처가 읽기 전용이라 새 DB 프로젝트에서 이 화면이 가려져 있었다.
  - 이것들을 지운다. 콘솔의 쓰기 경로에서 `/run/control`을 빼고, 위 함수들과 `enginePID`, 브라우저의 `run-*` 동작·`contract!==1` 갈래, 이 동작을 적은 문서 문장(문서에서 `/run/control`·"계약 0 화면"을 grep한 결과 전부)을 지금 동작으로 고친다: DESIGN §18.7 "계약 0의 화면"(`docs/core/design/18-console.md:159-165`), §18.11의 `/run/control` 행(`:302`)과 `/run/goal` 행의 "일반 Goal의 계약 0 화면" 구절(`:303`), §15.7의 콘솔 문장(`docs/core/design/15-engine.md:107`), 운영 브리프의 `/run/control`·`/engine/start` 409 문장(`docs/core/OPERATOR-BRIEF.md:45`).
  - CLI의 계약 0 제어(`applyRunControl`, `cmd/theora/run_control.go:22`, `cmd/theora/execution_contract.go`·`main.go`가 씀)는 그대로다. 비교 Goal 전용 `/run/goal`(`cmd/theora/goal_stop.go:71`)도 그대로다.
- `/quota/refresh`는 계정이 공용이므로 프로젝트를 받지 않는다.
- **화면 base는 모든 출처가 같은 필드를 갖는다.** 출처별 base·행에 그 프로젝트의 `engine`(`consoleEngine` 관측)을 싣는다. 시작 출처만 engine·inbox를 갖던 특별 취급(1-9)을 없앤다. 프로젝트 표 `엔진` 열과 엔진 메뉴는 이 값을 읽는다.
- **감시는 프로젝트마다 하나다.**
  - 지금 엔진 접속 감시는 두 장치다. 시작 프로젝트에 대한 프로세스 감시(`cmd/theora/ui_lifecycle.go:43`)와, 외부 출처를 담은 SSE 요청마다 여는 감시(`cmd/theora/console_events.go:201-217`)다. 같은 엔진에 접속이 여럿 생긴다.
  - 이것을 하나로 한다. UI 프로세스가 등록된 프로젝트마다 감시 하나(`signals.watch`)를 두고, SSE 스트림은 그 감시의 변경을 구독한다. 스트림별 감시(`projectWatchStream`)는 없앤다.
  - 목록 변경 신호(`projects`)가 오면 감시 집합을 목록에 맞게 열고 닫는다.
  - 사건의 기본 출처는 `Sources[0]` 대신 `resolve("")`(Current)로 정한다.

## 4. 설정 디렉터리

- `config.SettingsDir(projectFile)`가 설정 디렉터리를 정한다. `project.settings`가 있으면 그 값, 없으면 `<project>/.theora/config`다. 그 안의 `theora.json`이 공용 설정 파일이다.
- **읽기.** `config.Load(<project>/.theora/config/theora.json)`는 자기 파일의 `project`만 읽는다. 합치기는 두 bytes를 받는 한 함수(`config.ParseWith(path, own, shared []byte)`)가 한다. `Load`는 두 파일을 한 번씩 읽어 이 함수에 넘기고, 설정 다시 읽기는 hash한 바로 그 두 bytes를 넘긴다. 그래서 "한 판본을 한 번 읽어 검증"(TESTS.md `SettingsReload`)이 그대로다. `Parse`는 지금처럼 주어진 bytes만 해석하고, `config.Load` 호출자는 바꾸지 않는다. `project.settings`가 있으면 그 디렉터리의 `theora.json`에서 `project` 밖 키를 읽어 합친다. 키가 없으면 지금처럼 자기 파일 전체다.
  - `project.settings`가 있는 프로젝트 파일에 `project` 밖 키가 있으면, 모르는 키처럼 경로별 WARN을 남기고 버린다(§11.1의 기존 규칙).
  - 공용 파일의 `project`는 읽지 않는다.
- **쓰기.** 설정 화면의 모든 writer(역할·보일 모델·limits·캐시·회고·비서·계정·순서·크레딧·인증·MCP·판정기·Telegram)는 콘솔 시작 프로젝트의 설정 디렉터리에 쓴다. revision은 그 파일의 hash다(지금 규칙).
- **엔진.** 설정 다시 읽기와 provider·계정·MCP·판정기 경로는 자기 프로젝트의 설정 디렉터리를 쓴다. 다시 읽기의 변경 판정은 합친 결과의 원본인 두 파일(자기 파일과 공용 파일) bytes를 함께 hash하고, 그 bytes를 그대로 `ParseWith`에 넘긴다. 인증 파일은 지금처럼 요청마다 mtime을 다시 본다.
- **잠금.** 인증 갱신은 `<auth 파일>.lock`을 열어 OS 배타 잠금을 쥔 채 파일을 다시 읽는다. `execution-control.lock`과 같은 방식이다. 기존 `tryExecutionControlLock`/`unlockExecutionControl` 구현(`cmd/theora/lock_unix.go`, `cmd/theora/lock_windows.go`)은 `package main`이라 `core/codex`가 import할 수 없다. 그래서 잠금 구현을 `core/codex`로 옮긴다. 새 패키지를 만들지 않는 이유: 함수 하나 때문에 core 패키지 수(`theora.budget.json` `core_packages`)와 import 표를 늘릴 필요가 없고, cmd/theora는 이미 `core/codex`를 import한다(§2.2). 옮기는 것은 두 OS 함수만이 아니라 context가 끝날 때까지 기다리는 대기까지다(지금 `lockExecutionControl`의 대기 루프, `cmd/theora/execution_contract.go:128-163`). `codex.LockFile(ctx, path) (release, error)` 하나를 두고, execution-control 잠금은 그것을 자기 timeout으로 감싸기만 한다. 인증 갱신도 같은 함수를 쓴다. 복사하지 않는다. import 방향은 바뀌지 않는다. 그 파일 이름을 적는 DESIGN 문장도 함께 고친다: §3.2의 플랫폼 분기 허용 파일 목록(`docs/core/design/03-budgets.md:35`, 새 위치 `core/codex/lockfile_*.go`)과 §15.1의 잠금 구현 인용(`docs/core/design/15-engine.md:19`). 프로세스가 죽으면 OS가 풀기 때문에 남은 잠금을 따로 치우는 규칙이 없다. Claude 인증도 `codex.Auth`를 쓰므로(`core/claude/options.go:15`) 같은 잠금이 덮는다.
  - 잠금 안에서 파일을 다시 읽어 access token이 이 요청이 보낸 것과 다르면 그것을 받아들인다. 같으면 교환하고 저장한 뒤 잠금을 푼다.
  - 잠금은 다른 프로세스가 놓을 때까지 그 요청의 context 안에서 기다린다. 교환 한 번(HTTP 왕복)만 잠금 안에 있으므로 기다림은 그 길이다.

## 5. 하지 않는 것

1. 프로젝트별로 다른 역할·모델·계정. 필요해지면 `project.settings`를 그 프로젝트 자신의 디렉터리로 두면 된다. 그 화면은 만들지 않는다.
2. Telegram의 여러 프로젝트 알림·명령. Telegram은 지금처럼 콘솔 시작 프로젝트의 엔진·DB와 묶인다.
3. 비교 화면을 다른 프로젝트로 넓히는 화면 작업. 비교 쓰기 요청도 §2의 요청 대상을 따르지만, 화면은 지금처럼 시작 프로젝트 기준이다.
4. 사용량 화면의 프로젝트 합산. 지금처럼 시작 프로젝트의 관측이다.
5. 콘솔 포트·UI 프로세스 구조 변경. UI는 지금처럼 한 프로젝트에서 뜨고 7470을 공유한다.
6. 프로젝트 추가·제거·수정. [project-manage](project-manage.md)가 한다.

## 6. Task

1. **`shared-settings` — 역할·모델·계정 설정을 프로젝트끼리 함께 쓴다** (약 230줄) — §0.1-6, §4(잠금 제외). 부족한 것: 1-6, 1-11(다시 읽기). 완료 조건 테스트:
   - `TestConfigParsing`: `project.settings`가 있으면 공용 파일의 키와 자기 `project`를 합치고, 자기 파일의 다른 키는 경로별 unknown으로 버리며, 키가 없으면 지금 결과와 같다.
   - `TestConsoleSettings`: 설정 writer가 시작 프로젝트의 설정 디렉터리 파일에 쓴다.
   - `TestSettingsReload`: 공용 파일만 바뀌어도 변경으로 보고, 그것을 가리키는 프로젝트 엔진이 다음 run에 반영한다.
   - `TestProjectAdd`: Theora 프로젝트에서 실행한 add는 `project`만 담은 새 설정에 `project.settings`를 쓰고, 아닌 곳에서는 지금처럼 기본 설정 전체를 쓰며 키가 없다.

   리뷰 전 필수 검사: `go test ./core/config -count=1`, `go test ./cmd/theora -run '^(TestSettingsReload|TestConsoleSettings|TestProjectAdd)$' -count=1`. 전체 검사는 gate가 한다. 읽을 DESIGN 절: §11.1·§11.6, §13.2, §10.2, §3.3. 변경 허용 경로: `core/config/`, `core/engine/designer.go`, `core/engine/design_review.go`, `core/engine/provider.go`, `cmd/theora/run.go`, `cmd/theora/settings_reload.go`, `cmd/theora/project.go`, `cmd/theora/account_login.go`, `cmd/theora/console_accounts.go`, `cmd/theora/console_order.go`, `cmd/theora/console_profile.go`, `cmd/theora/console_provider.go`, `cmd/theora/console_mcp.go`, `cmd/theora/console_judge.go`, `cmd/theora/judge.go`, `cmd/theora/telegram.go`, `cmd/theora/console_settings.go`, `cmd/theora/console_write.go`, `cmd/theora/console_shown.go`, `cmd/theora/console_retro.go`, `cmd/theora/console_assistant.go`, `cmd/theora/console_assistant_settings.go`, `cmd/theora/telegram_assistant.go`, `cmd/theora/child_signals.go`, `cmd/theora/contracts_test.go`, `cmd/theora/settings_reload_contract_test.go`, `cmd/theora/console_write_contract_test.go`, `cmd/theora/browser_contract_test.go`, `cmd/theora/project_add_contract_test.go`, `docs/core/design/11-config.md`, `docs/core/design/08-providers.md`, `docs/core/TESTS.md`. touches: `core/config/config.go`, `cmd/theora/run.go`, `cmd/theora/settings_reload.go`, `cmd/theora/console_settings.go`, `cmd/theora/project.go`, `docs/core/design/11-config.md`, `cmd/theora/console_write.go`, `cmd/theora/console_order.go`, `cmd/theora/console_provider.go`, `cmd/theora/console_accounts.go`, `cmd/theora/console_mcp.go`, `cmd/theora/console_judge.go`, `cmd/theora/judge.go`, `cmd/theora/telegram.go`, `cmd/theora/console_assistant.go`, `cmd/theora/console_assistant_settings.go`, `cmd/theora/console_retro.go`, `cmd/theora/console_shown.go`, `cmd/theora/console_profile.go`, `cmd/theora/child_signals.go`, `cmd/theora/account_login.go`, `cmd/theora/telegram_assistant.go`, `core/engine/provider.go`, `core/engine/designer.go`. deps: `project-manage/project-registry`. 같은 project.go의 add 절차를 고치므로 그 뒤에 얹는다.

   brief — 왜: 새 프로젝트는 계정·역할이 없어 돌 수 없고, 설정 화면은 시작 프로젝트만 고친다. 무엇을: 한 설정 디렉터리를 여러 프로젝트가 가리켜 함께 쓴다. 어떻게: `config.Load`의 한 지점에서 합치고, 설정 디렉터리를 쓰는 경로를 `config.SettingsDir` 하나로 모은다. 바꿀 파일은 설정 디렉터리를 직접 join하는 곳 전부(grep `".theora", "config"` 중 `theora.json`을 `config.Load`로만 읽는 곳 제외)다. 키가 없는 이 저장소는 동작이 바뀌지 않는다(엔진 자동 재빌드 중간 상태에서도 안전).

2. **`auth-refresh-lock` — 인증 갱신을 프로세스 사이에서 한 번만 한다** (약 120줄) — §0.1-7, §4 "잠금". 부족한 것: 1-7. 완료 조건 테스트: `TestAuthentication`:
   - 같은 파일을 가리키는 두 Auth가 동시에 갱신하면 교환은 한 번이고 둘 다 새 토큰을 쓴다. refresh token을 돌려주는 provider와 돌려주지 않는 provider 둘 다다.
   - 잠금을 쥔 동안의 교환 실패가 파일을 바꾸지 않는다.
   - 잠금을 쥔 쪽이 잠금을 놓지 않고 끝나도(파일 핸들 닫힘) 다음 갱신이 잠금을 얻는다.
   - 기다리는 쪽의 context가 끝나면 교환 없이 오류다.
   - execution-control 잠금은 같은 `codex.LockFile`을 써서 지금처럼 동작한다(기존 `TestEngineParent` 사례가 그대로 통과).

   리뷰 전 필수 검사: `go test ./core/codex -count=1`, `go test ./cmd/theora -run '^TestEngineParent$' -count=1`. 전체 검사는 gate가 한다. 읽을 DESIGN 절: §8.1(인증 갱신), §15.1(`execution-control.lock` OS 잠금), §3.2(플랫폼 분기), §3.3. 변경 허용 경로: `core/codex/lockfile_unix.go`, `core/codex/lockfile_windows.go`, `core/codex/auth.go`, `core/codex/contract_authentication_test.go`, `cmd/theora/lock_unix.go`, `cmd/theora/lock_windows.go`, `cmd/theora/execution_contract.go`, `docs/core/design/08-providers.md`, `docs/core/TESTS.md`, `docs/core/design/03-budgets.md`, `docs/core/design/15-engine.md`. touches: `core/codex/lockfile_unix.go`, `core/codex/lockfile_windows.go`, `core/codex/auth.go`, `cmd/theora/lock_unix.go`, `cmd/theora/lock_windows.go`, `cmd/theora/execution_contract.go`, `docs/core/design/08-providers.md`, `docs/core/design/03-budgets.md`, `docs/core/design/15-engine.md`. deps: 없음.

   brief — 왜: 인증 갱신 잠금이 프로세스 안 mutex뿐이라, 같은 인증 파일을 쓰는 엔진이 늘면 회전 refresh token 교환이 겹친다. 무엇을: 프로세스 사이에서 교환을 한 번으로 줄인다. 어떻게: 이미 있는 OS 배타 잠금 구현을 `core/codex`로 옮겨 cmd와 함께 쓰므로, 죽은 프로세스가 잠금을 남기지 않는다. 지금의 "파일 토큰이 바뀌었으면 받아들임" 규칙을 잠금 안으로 옮긴다.

3. **`console-target` — 콘솔 쓰기가 요청한 프로젝트를 대상으로 한다** (약 260줄) — §2(브라우저 제외). 부족한 것: 1-1, 1-2, 1-10, 1-8(§18.1·§18.2·§18.11 쓰기 표, ExecutionRequests). 완료 조건 테스트:
   - `TestConsoleExecution`(`caseConsoleExecutionScope`를 바꾼다): 두 임시 프로젝트에서 B 출처로 보낸 `/task/retry`·`/goal/add`·`/goal/close`·`/task/approve_run`이 B DB만 바꾸고 wake는 B로만 간다. A는 그대로다. 지정이 없거나 A 출처면 A다. 없는 출처 id는 400이다. B DB가 계약 0이어도 `/goal/add`가 된다.
   - `TestConsoleDesign`: B 출처의 설계 입력·전달·중단의 wake가 B로 간다.
   - `TestHTTPBoundary`: 출처를 받지 않는 경로(설정 하나, `/project/add`)에 B 출처를 지정하면 400이고, 현재 출처 지정은 성공한다.

   리뷰 전 필수 검사: `go test ./cmd/theora -run '^(TestConsoleExecution|TestConsoleDesign|TestHTTPBoundary|TestProjectAdd)$' -count=1`. 전체 검사는 gate가 한다. 읽을 DESIGN 절: §18.1·§18.2, §18.11 쓰기 표, §15 "프로젝트별 접속", §13.3, §3.3. 변경 허용 경로: `cmd/theora/console_project_detail.go`, `cmd/theora/console_projects.go`, `cmd/theora/console_write.go`, `cmd/theora/ui.go`, `cmd/theora/ui_lifecycle.go`, `cmd/theora/console_execution.go`, `cmd/theora/console_lifecycle.go`, `cmd/theora/console_settings.go`, `cmd/theora/console_order.go`, `cmd/theora/console_provider.go`, `cmd/theora/console_retro.go`, `cmd/theora/console_inbox.go`, `cmd/theora/console_design.go`, `cmd/theora/console_chat.go`, `cmd/theora/console_assistant.go`, `cmd/theora/console_assistant_settings.go`, `cmd/theora/goal_stop.go`, `cmd/theora/console_mcp.go`, `cmd/theora/console_judge.go`, `cmd/theora/console_compare.go`, `cmd/theora/telegram_settings.go`, `cmd/theora/console_shown.go`, `cmd/theora/console_design_stop.go`, `cmd/theora/console_design_delivery.go`, `cmd/theora/console_design_choices.go`, `cmd/theora/console_execution_contract_test.go`, `cmd/theora/console_rows_contract_test.go`, `cmd/theora/console_design_contract_test.go`, `cmd/theora/console_design_stop_contract_test.go`, `cmd/theora/console_design_decisions_contract_test.go`, `cmd/theora/console_write_contract_test.go`, `cmd/theora/console_contract_test.go`, `cmd/theora/ui_contract_test.go`, `cmd/theora/project_add_contract_test.go`, `cmd/theora/contracts_test.go`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`, `cmd/theora/console_account_contract_test.go`, `cmd/theora/console_api.go`, `cmd/theora/console_assistant_contract_test.go`, `cmd/theora/console_assistant_settings_contract_test.go`, `cmd/theora/console_chat_contract_test.go`, `cmd/theora/console_chat_scope_test.go`, `cmd/theora/console_retro_contract_test.go`, `cmd/theora/console_shown_test.go`, `cmd/theora/telegram_assistant.go`, `cmd/theora/ui_lifecycle_contract_test.go`, `cmd/theora/console_model_capabilities_contract_test.go`, `cmd/theora/console_model_measure.go`. touches: `cmd/theora/console_project_detail.go`, `cmd/theora/console_write.go`, `cmd/theora/ui.go`, `cmd/theora/console_lifecycle.go`, `cmd/theora/console_chat.go`, `cmd/theora/console_design_stop.go`, `cmd/theora/console_design_delivery.go`, `cmd/theora/console_inbox.go`, `cmd/theora/goal_stop.go`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`, `cmd/theora/console_api.go`, `cmd/theora/console_assistant.go`, `cmd/theora/console_assistant_settings.go`, `cmd/theora/console_compare.go`, `cmd/theora/console_design.go`, `cmd/theora/console_design_choices.go`, `cmd/theora/console_execution.go`, `cmd/theora/console_judge.go`, `cmd/theora/console_mcp.go`, `cmd/theora/console_model_measure.go`, `cmd/theora/console_order.go`, `cmd/theora/console_provider.go`, `cmd/theora/console_retro.go`, `cmd/theora/console_settings.go`, `cmd/theora/console_shown.go`, `cmd/theora/telegram_assistant.go`, `cmd/theora/telegram_settings.go`, `cmd/theora/ui_lifecycle.go`. deps: 없음.

   brief — 왜: 다른 프로젝트 쓰기는 403이고, 처리기는 생성 때 붙잡은 시작 프로젝트를 대상으로 쓴다. 무엇을: 쓰기가 요청한 출처 프로젝트의 DB·엔진에 간다. 어떻게: 경계 함수가 경로 표로 출처를 받는 쓰기를 가르고, 요청 대상 `consoleTarget`을 만들어 넘긴다. `consoleControl`에서 대상 필드·closure를 없애 컴파일러가 모든 쓰임을 드러내게 한다. 등록 프로젝트의 DB 존재는 [project-manage](project-manage.md)가 보장하지만, 이 Task의 코드·테스트는 그것에 기대지 않는다(테스트는 두 임시 프로젝트 DB를 스스로 만든다).

4. **`any-project-actions` — 화면에서 어느 프로젝트의 Task·Goal이든 조작한다** (약 200줄) — §0.1-1~3, §2 "브라우저". 부족한 것: 1-3, 1-4(Goal 추가), 1-8(§18.4·§18.6). 완료 조건 테스트: `TestConsoleNavigation`.
   - `console_project_route_test.mjs`: B 행·상세의 재시도·답·지시·승인·Goal 닫기가 B 출처로 간다. `읽기 전용`·`운영 대상` 표시가 없다. 설정 저장은 출처 없이 간다.
   - `console_toolbar_test.mjs`: `전체`에서 `Goal 추가`가 보이고, 대화상자 프로젝트 선택의 기본값이 보드 필터를 따르며, `전체`면 선택을 요구한다. 등록 요청은 고른 출처로 간다.

   리뷰 전 필수 검사: `go test ./cmd/theora -run '^TestConsoleNavigation$' -count=1`. 전체 검사는 gate가 한다. 읽을 DESIGN 절: §18.4 만들기, §18.5, §18.6, §3.3. 변경 허용 경로: `cmd/theora/console/console.js`, `cmd/theora/console/views.js`, `cmd/theora/console/execution.js`, `cmd/theora/console_project_route_test.mjs`, `cmd/theora/console_toolbar_test.mjs`, `cmd/theora/console_rows_test.mjs`, `cmd/theora/browser_contract_test.go`, `cmd/theora/console_pages_contract_test.go`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`, `cmd/theora/console_board_columns_test.mjs`, `cmd/theora/console_account_table_test.mjs`, `cmd/theora/console_assistant_test.mjs`, `cmd/theora/console_restart_test.mjs`, `cmd/theora/console_toast_test.mjs`, `cmd/theora/console_engine_menu_test.mjs`. touches: `cmd/theora/console/console.js`, `cmd/theora/console/views.js`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`. deps: `console-target`.

   brief — 왜: 브라우저는 모든 쓰기에 현재 출처를 붙이고 다른 프로젝트 동작을 숨긴다. 무엇을: 행의 출처로 동작이 가고 `전체`에서도 조작과 Goal 추가가 된다. 어떻게: `post`가 출처를 받는 동작에서만 그 행의 출처를 받게 하고, 읽기 전용 표시·숨김을 지운다. `post`·`sourcePath`·`readonly`를 참조하는 브라우저 테스트(grep 결과 전부)가 변경 허용 경로다.

5. **`any-project-engine` — 프로젝트마다 엔진을 콘솔에서 켜고 끈다** (약 240줄) — §0.1-4, §3. 부족한 것: 1-5, 1-9(engine), 1-11(감시), 1-8(§18.3·§18.7·§18.8). 완료 조건 테스트:
   - `TestConsoleEngine`(`console_engine_menu_contract_test.go`): B 출처 `/engine/start`가 B 경로로 냉기동 실행 대역을 부른다. B DB가 계약 0(새 DB)이어도 같다. `/engine/stop`·`/engine/reload`는 B의 신호 파일만 쓴다. 콘솔 쓰기 경로에 `/run/control`이 없다(모르는 경로). 계약 0 출처의 엔진 메뉴는 `엔진 켜기`만 보이고, 그 출처 Goal 머리에 계약 0 시작/종료·`이 Goal까지 실행`이 없다.
   - `TestEngineWake`(`wake_contract_test.go`): 엔진 접속 감시가 등록된 프로젝트마다 하나 열린다(SSE 스트림 수와 무관). 목록 변경 신호 뒤 추가·제거된 프로젝트에 맞게 열리고 닫히며, 한 프로젝트 사건이 다른 프로젝트로 가지 않는다.
   - `TestConsoleScreen`(`screen_rows_contract_test.go`): 시작 출처가 아닌 출처의 base·행에도 `engine`이 있다.
   - `TestConsoleNavigation`: 엔진 메뉴가 보드 필터 프로젝트의 엔진을 다루고, `전체`에서는 프로젝트별 목록을 보인다. 프로젝트 표 `엔진` 열이 시작/정지를 보낸다.

   리뷰 전 필수 검사: `go test ./cmd/theora -run '^(TestConsoleEngine|TestEngineWake|TestConsoleScreen|TestConsoleNavigation)$' -count=1`. 전체 검사는 gate가 한다. 읽을 DESIGN 절: §18.3, §18.7, §18.8 프로젝트 문단, §15.1·§15.3·§15.6, §3.3. 변경 허용 경로: `cmd/theora/console_lifecycle.go`, `cmd/theora/console_write.go`, `cmd/theora/console_execution.go`, `cmd/theora/console_events.go`, `cmd/theora/ui_lifecycle.go`, `cmd/theora/console_snapshot.go`, `cmd/theora/console_project_data.go`, `cmd/theora/screen_rows.go`, `cmd/theora/change_hub.go`, `cmd/theora/console/console.js`, `cmd/theora/console/views.js`, `cmd/theora/console/table.js`, `cmd/theora/contracts_test.go`, `cmd/theora/console_engine_menu_contract_test.go`, `cmd/theora/console_toast_contract_test.go`, `cmd/theora/console_execution_contract_test.go`, `cmd/theora/wake_contract_test.go`, `cmd/theora/screen_rows_contract_test.go`, `cmd/theora/browser_contract_test.go`, `cmd/theora/console_project_route_test.mjs`, `cmd/theora/console_toolbar_test.mjs`, `docs/core/design/18-console.md`, `docs/core/design/15-engine.md`, `docs/core/TESTS.md`, `cmd/theora/console_settings.go`, `cmd/theora/execution_contract_contract_test.go`, `cmd/theora/console_engine_menu_test.mjs`, `cmd/theora/console_toast_test.mjs`, `cmd/theora/console/execution.js`, `cmd/theora/console_board_columns_test.mjs`, `cmd/theora/console_rows_test.mjs`, `docs/core/OPERATOR-BRIEF.md`. touches: `cmd/theora/console_lifecycle.go`, `cmd/theora/console_write.go`, `cmd/theora/console_events.go`, `cmd/theora/ui_lifecycle.go`, `cmd/theora/screen_rows.go`, `cmd/theora/console/console.js`, `cmd/theora/console/views.js`, `docs/core/design/18-console.md`, `cmd/theora/console_settings.go`, `docs/core/design/15-engine.md`, `cmd/theora/console/execution.js`, `docs/core/OPERATOR-BRIEF.md`. deps: `console-target`.

   brief — 왜: 다른 프로젝트 엔진을 띄우는 함수는 있지만, 엔진 메뉴·정지·다시 읽기·화면 base·감시가 시작 프로젝트만 보고, 새 DB는 옛 계약이라 시작되지 않는다. 무엇을: 엔진마다 상태·시작·정지가 보이고 필터를 따른다. 어떻게: 시작은 언제나 지원 냉기동 하나로 모으고(계약 0 갈래 제거), 화면 base의 시작 출처 특별 취급과 두 겹의 감시를 없애 모든 출처가 같은 필드와 감시 하나를 갖게 한다.

6. **`any-project-design-inbox` — 설계 대화와 받은편지함을 모든 프로젝트로 넓힌다** (약 220줄) — §0.1-5. 부족한 것: 1-4(설계·받은편지함 목록), 1-9(inbox), 1-12, 1-8(§18.8, §19, §20). 완료 조건 테스트:
   - `TestConsoleDesign`(`console_design_contract_test.go`): 대화 목록이 두 프로젝트의 대화를 출처와 함께 주고, B 출처로 만든 새 대화가 B DB에 생긴다. B 대화의 턴 stream이 B의 변경을 받는다.
   - `TestConsoleInbox`(`console_inbox_contract_test.go`, `console_inbox_dismiss_contract_test.go`): 두 프로젝트의 항목이 출처와 함께 온다(시작 출처가 아닌 base에도 inbox). B 항목의 처리·dismiss가 B에만 적용된다.
   - `TestConsoleNavigation`: 새 대화 프로젝트 선택의 기본값이 보드 필터다.

   리뷰 전 필수 검사: `go test ./cmd/theora -run '^(TestConsoleDesign|TestConsoleInbox|TestConsoleNavigation)$' -count=1`. 전체 검사는 gate가 한다. 읽을 DESIGN 절: §20(설계 대화), §19.1·§19.2, §18.8, §3.3. 변경 허용 경로: `cmd/theora/console_design.go`, `cmd/theora/console_api.go`, `cmd/theora/console_inbox.go`, `cmd/theora/console_snapshot.go`, `cmd/theora/console_chat.go`, `cmd/theora/screen_rows.go`, `cmd/theora/console/console.js`, `cmd/theora/console/views.js`, `cmd/theora/console/design.js`, `cmd/theora/contracts_test.go`, `cmd/theora/console_design_contract_test.go`, `cmd/theora/console_inbox_contract_test.go`, `cmd/theora/console_inbox_dismiss_contract_test.go`, `cmd/theora/browser_contract_test.go`, `cmd/theora/console_project_route_test.mjs`, `docs/core/design/18-console.md`, `docs/core/design/19-notify.md`, `docs/core/design/20-design-chat.md`, `docs/core/TESTS.md`, `cmd/theora/console_design_stream.go`, `cmd/theora/ui.go`. touches: `cmd/theora/console_api.go`, `cmd/theora/console_inbox.go`, `cmd/theora/screen_rows.go`, `cmd/theora/console/console.js`, `cmd/theora/console/design.js`, `docs/core/design/20-design-chat.md`, `docs/core/design/19-notify.md`, `cmd/theora/console_design_stream.go`, `cmd/theora/ui.go`. deps: `console-target`.

   brief — 왜: 설계 대화와 사람 넘김의 목록이 시작 프로젝트만 보여, 다른 프로젝트의 Goal을 설계하거나 질문에 답할 수 없다. 무엇을: 모든 프로젝트의 대화·항목을 한 목록에서 보고 그 프로젝트에서 처리한다. 어떻게: 쓰기는 `console-target`의 요청 대상이 이미 맡으므로, 이 Task는 읽기(기존 출처별 `resolve`/`open`)를 모으고 화면 base에 모든 출처의 inbox를 싣는다. 설계 stream은 시작 프로젝트 고정 대신 요청한 대화의 출처로 구독한다.
