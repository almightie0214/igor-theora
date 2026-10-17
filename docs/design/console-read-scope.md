# 콘솔은 떠난 화면의 읽기를 버리고 UI 세부는 gate에서 검사하지 않는다 (console-read-scope)

콘솔의 읽기 요청은 요청할 때의 화면 주소에 속한다. 주소가 바뀌면 그 주소의 살아 있는 읽기를 모두 취소한다. 그러면 이전 화면의 늦은 응답·오류가 새 화면에 붙지 않는다. 함께 UI 기준을 모든 화면·테마·세 크기에서 전수 검사하던 `TestConsoleStandard`를 gate에서 뺀다.

이 파일이 이 Goal의 설계 정본이다. G-206 console-check-isolation을 대신한다.

## 0. 결과

**관측 (운영 세션, 2026-10-17).**
- 19:30 무렵부터 gate가 길어지고 실패가 잦다. T-574 screen-push/screen-rows, T-580 tick-free-engine/no-tick, T-553 console-standard/goal-review의 gate가 번갈아 `TestConsoleStandard`, `TestConsoleBulkExecution` 등으로 실패했고, 같은 테스트가 혼자 돌면 통과한다.
- `TestConsoleStandard`(`cmd/theora/console_standard_test.go`, `console_standard_check.js` 1,496줄)는 헤드리스 Edge를 화면 크기(1440·1024·390)마다 띄워 콘솔 화면들을 라이트·다크로 열고 UI 기준 항목(토큰·테두리·모서리·글자·아이콘·금지 스타일·글자 대비·hover 상태)을 검사한다. 크기별 보고값 84는 테마별 검사 횟수를 포함한다. 세 크기 전체에 60초 한도가 걸려 있다(`console_standard_test.go:45`; G-193 설계의 "전체 실행 시간은 60초 안이다" 한 문장, 측정 근거 없음). 18:46 T-552 standard-sweep이 화면 전체 대비·hover 검사를 더한 뒤 단독 실행이 약 27초에서 56~59초가 됐다. 이 테스트와 보조 함수는 이 두 파일 밖에서 쓰이지 않는다. `docs/core/REVIEW-PROTOCOL.md:78`이 이 브라우저 검사를 리뷰 의무로 적는다.
- `TestConsoleBulkExecution`(gate 6699·6732)은 `previous screen error must not follow navigation: area=500: {"error":"expected <goal>/<task>"}`로 실패했다. 이 테스트 fixture는 출처 없는 비교 Task를 만든다(`console_execution_test.go:120`). 그래서 비교 화면의 목록 읽기 `/api/compare`(`console.js:1975`)가 500을 받는다(`console_compare_list.go:82` → `compare_projection.go:53`). 테스트가 비교 화면에서 프로젝트 화면으로 옮긴 뒤 그 응답이 늦게 도착하면, `fail` → `leaveError`(`console.js:526`)가 새 화면의 공용 오류 칸 `#area-error`에 쓴다. 보통은 이동 전에 도착해 통과하고, 부하로 느리면 실패한다.
- 콘솔 화면 코드는 프레임워크 없는 JS다. 읽기 결과가 어느 화면 것인지 확인하는 장치는 `state.serial` 비교인데 일부 경로에만 있고(보드·완료·사용량 성공 응답 등), 오류(`fail`·`leaveError`)는 화면을 보지 않는다. 화면 주소는 `console.js`의 `history.pushState`·`replaceState` 7곳에서 바뀐다(경로 이동, Task 열기·닫기, 뒤로, 검색·정렬 등). T-572 fast-board-read에서 고친 사용량 화면 경합도 같은 종류다.

**사용자 결정 (2026-10-17).**
- UI 기준을 지키는 것과 UI를 세세하게 다 테스트하는 것은 다른 일이다. 화면 크기 요구는 한 적이 없고, UI도 UI 기준도 개발 중 언제든 바뀐다. 지금 전수 검사를 gate에 둘 필요가 없다. 측정 근거 없는 제한 시간도 두지 않는다.
- UI 코드 구조부터 잡는다. 요청마다 id를 붙이고, 화면을 옮길 때 살아 있는 요청을 취소한다. loading으로 화면을 막지 않는다. 사용자가 누른 쓰기는 취소하지 않는다.

**결과.**
1. `TestConsoleStandard`와 `console_standard_check.js`가 없다. UI 기준 문서(`docs/core/ui-design-standard.md`, `uiux-principles.md`)는 설계·구현·리뷰가 따르는 지침으로 남는다. DESIGN §17.11과 REVIEW-PROTOCOL이 "gate는 콘솔 화면의 UI 기준 세부(스타일·크기)를 전수 검사하지 않는다"를 적는다.
2. 콘솔의 화면 주소는 함수 하나로만 바뀐다. 이 함수가 주소를 바꾸면 바뀌기 전 주소에 속한 살아 있는 읽기가 모두 취소되고, 새 주소의 화면이 자기에게 필요한 읽기를 스스로 시작한다. 취소로 잃는 읽기는 없다: 새 주소에서 보여야 하는 것(열린 Task 상세와 그 탭, 변경 알림으로 시작한 갱신, 설정 패널)은 새 주소에서 다시 읽어 그린다.
3. 서버 읽기(GET)는 모두 콘솔의 읽기 함수 하나로 나간다. 이 함수는 요청마다 id와 `AbortController`를 두고, 요청할 때의 화면 주소와 함께 살아 있는 목록에 넣고, 끝나면 뺀다. 취소된 읽기는 화면에도 오류 칸에도 아무것도 쓰지 않고, 그 읽기가 켜 둔 진행 표시·캐시를 시작 전 상태로 되돌린다. 사용자가 적고 있던 입력(예: Goal 닫기 사유)은 다시 읽어도 사라지지 않는다. 이를 어떤 변수로 구현하는지는 implementer가 정하며, 지켜야 하는 동작은 `screen-reads`의 완료 조건 테스트가 정한다.
4. 화면과 무관한 상시 연결(`EventSource`)은 읽기 함수에 넣지 않는다. 변경 알림 뒤의 다시 읽기(`refresh`의 `/api/snapshot`·`/api/quotas`)도 그때의 주소에 속하며, 주소가 바뀌어 취소되면 결과 2의 `refresh()`가 새 주소에서 다시 읽는다. 주소가 그대로인 내용 전환(Task 상세 탭, 사용량 분류, 설계 초안 탭 등)은 취소 대상이 아니다.
5. 쓰기(POST)는 취소하지 않는다. 지금처럼 요청 당시 대상으로 끝까지 가고, 현재 화면의 입력·제어별 오류 표시(예: 실행 제어 옆 오류)는 그대로다. 다만 쓰기가 주소가 바뀐 뒤에 끝나면 그 결과는 상태 갱신과 토스트로만 알리고 공용 오류 칸에는 쓰지 않는다.
6. 공용 오류 칸에는 현재 주소에 속한 요청의 오류만 쓴다.
7. 같은 주소 안에서 새 응답이 옛 응답을 이기게 하는 기존 `state.serial` 비교는 역할이 다르므로 그대로 둔다.

**범위 밖.** 화면 push(G-200 screen-push). 비교 fixture의 출처 없는 Task와 그 500(늦은 오류의 원천일 뿐, 저장된 비교 정보 오류의 서버 응답 코드는 바꾸지 않는다). 다른 테스트의 근거 없는 대기 시간 정리(테스트 정리 Goal들). UI 모양 변경.

**확인 방법.** 완료 조건 테스트(§2), Task gate exit 0. 착륙 뒤 운영 세션이 막혀 있던 T-574·T-580을 재개해 gate가 이 두 원인으로 실패하지 않는지 본다.

**운영 순서 (운영 세션 몫).**
- 등록할 때 G-206을 닫는다(이 Goal이 대신한다).
- `drop-standard-check` 시작 전에 G-193 console-standard를 닫는다. T-553 goal-review가 `TestConsoleStandard` 대조를 전제로 하기 때문이다(사용자 결정에 따른 종료). G-204 console-behavior-tests(시작 전)는 `console-standard/goal-review`에 의존하고 `console_standard_check.js`를 받는 fixture로 쓰므로 함께 닫고, `console_standard_check.js` 없이 다시 설계해 새 id로 등록한다(§17.47: 닫힌 Task를 선행으로 둔 Task는 영원히 pending).
- 이 Goal을 등록할 때 G-200 screen-push 설계의 `browser-board`·`browser-log`에 "패널 다시 읽기와 새 읽기는 console-read-scope의 읽기 함수로 보낸다" 한 문장을 `goal update`로 더한다. 이 Goal 착륙 뒤 T-574를 재개한다.

## 1. 부족한 것

1. 측정 근거 없는 60초 한도를 가진 UI 기준 전수 브라우저 검사가 모든 `cmd/theora` gate에서 돌며, 부하 때 무관한 Task를 막는다.
2. 읽기 요청이 어느 화면 주소를 위한 것인지 기억하지 않고 취소되지 않는다. 늦은 응답·오류가 옮긴 뒤의 화면에 그려진다(`fail`·`leaveError`는 현재 화면을 보지 않는다).
3. 화면 주소를 바꾸는 곳이 7곳으로 흩어져 있어 "화면이 바뀌었다"를 한 곳에서 알 수 없다.

## 2. Task

### drop-standard-check — UI 기준 전수 브라우저 검사를 gate에서 뺀다

읽을 것: 본 설계 §0·§1, DESIGN §17.11(`docs/core/design/17-11-console.md`), `docs/core/REVIEW-PROTOCOL.md`(78행 근처의 표준 브라우저 검사 의무), DESIGN §3, `cmd/theora/console_standard_test.go`, `cmd/theora/console_standard_check.js`.

구현:
- `cmd/theora/console_standard_test.go`와 `cmd/theora/console_standard_check.js`를 지운다. 다른 테스트는 바꾸지 않는다.
- DESIGN §17.11에 한 문장: "UI 기준(`docs/core/ui-design-standard.md`·`uiux-principles.md`)은 설계·구현·리뷰가 따르는 지침이다. gate는 콘솔 화면의 UI 기준 세부(스타일·크기)를 전수 검사하지 않으며, 테스트는 동작을 본다."
- `REVIEW-PROTOCOL.md`의 표준 브라우저 검사 의무 문장을 같은 뜻으로 바꾼다 (리뷰어는 기준 위반을 diff에서 지적할 수 있지만, 전수 브라우저 검사를 요구하지 않는다).
- spec 전제: 운영 세션이 G-193·G-204를 닫은 뒤 이 Task를 시작한다. implementer는 이 확인을 대신하지 않는다.
- production 0줄(테스트 약 1,780줄 삭제). 전체 검사는 gate가 한다. implementer는 `go vet ./cmd/theora`만 돌린다.

완료 조건: 두 파일이 없고, 저장소 코드·`docs/core/`에 `TestConsoleStandard`·`console_standard_check`를 가리키는 곳이 없다(`docs/design/`의 지난 설계 기록은 그대로). `go vet ./cmd/theora` exit 0.

변경 허용 경로: `cmd/theora/console_standard_test.go`, `cmd/theora/console_standard_check.js`, `docs/core/design/17-11-console.md`, `docs/core/REVIEW-PROTOCOL.md`.
touches: `cmd/theora/console_standard_test.go`, `cmd/theora/console_standard_check.js`, `docs/core/REVIEW-PROTOCOL.md`. deps: 없음.

brief — 왜: UI 기준을 모든 화면·테마·세 크기로 전수 검사하는 브라우저 테스트가 근거 없는 60초 한도로 부하 때 실패해 무관한 Task를 막고, UI와 기준이 아직 바뀌는 중이라 전수 검사가 필요 없다. 무엇을: 그 테스트와 검사 스크립트를 지우고 DESIGN·REVIEW-PROTOCOL에 원칙을 적는다. 어떻게: 두 파일 삭제와 문서 두 곳의 문장.

### screen-reads — 읽기를 화면 주소에 묶고 주소가 바뀌면 취소한다

읽을 것: 본 설계 §0·§1, DESIGN §17.11(실행 제어 오류 표시 계약 포함), DESIGN §3, `cmd/theora/console/console.js`(`get`·`post`·`fail`·`leaveError`·`history.pushState`/`replaceState` 7곳·`popstate`·`navigate`·`applyRoute`·`openTask`·`view`·`refresh`·`refreshOnce`·설정 읽기의 `settingsBusy`·모델 읽기의 `modelsRequested`/`modelsBusy`·비교의 `compareModels`), `cmd/theora/console/design.js`(서버 읽기), `cmd/theora/console/execution.js`(쓰기와 제어별 오류), `cmd/theora/console_execution_test.mjs`와 그것을 띄우는 `cmd/theora/console_execution_test.go`.

구현 (원칙. 변수·함수 배치는 implementer가 정한다):
- 주소 함수 하나: `console.js`의 `history.pushState`·`replaceState` 7곳과 `popstate`가 모두 이 함수를 거친다. 주소가 실제로 바뀌면 바뀌기 전 주소에 속한 살아 있는 읽기를 모두 취소한다. 새 주소에서 보여야 하는 것은 새 주소의 화면 코드가 스스로 읽는다(기존 `refresh()`·`view`·`routeDetail`·`openTask` 경로를 쓰되, 어떤 경로로 다시 읽을지는 implementer가 정한다). 행 클릭으로 연 상세처럼 주소와 화면 상태가 따로 있는 곳은 현재 주소에서 상세 대상을 복원할 수 있어야 한다.
- 읽기 함수 하나: 지금의 `get`을 바꾼다. 요청마다 id와 `AbortController`를 만들어, 요청할 때의 주소와 함께 살아 있는 목록에 넣고, 끝나면 뺀다. `console.js`·`design.js`의 서버 읽기(GET, `Promise.all` 안 포함)를 모두 이 함수로 보낸다. `EventSource`는 넣지 않는다.
- 취소로 끝난 읽기는 결과도 오류도 쓰지 않고, 그 읽기가 켠 진행 표시·캐시를 시작 전 상태로 되돌린다. 다시 읽기는 사용자가 적고 있던 입력을 지우지 않는다.
- 쓰기(`post`, `/execution` 등)는 취소하지 않고 지금처럼 동작한다. 쓰기의 오류가 주소가 바뀐 뒤에 오면 토스트로만 알린다.
- `leaveError`는 오류를 낸 요청의 주소가 현재 주소일 때만 공용 오류 칸에 쓴다.
- 기존 `state.serial` 비교는 바꾸지 않는다. `console_nav_test.go`·`console_design_first_send_test.go`가 `history.pushState`·`replaceState` 직접 호출 문자열을 단언하는 곳은 주소 함수 호출에 맞게 그 단언만 바꾼다 (serial·실행 순서 단언은 그대로).
- production 약 120줄(JS). 전체 검사는 gate가 한다. implementer는 `go test ./cmd/theora -run 'ConsoleBulkExecution|ConsoleTaskExecution|ConsoleExecution' -count=1`과 바꾼 화면을 띄우는 콘솔 Go 테스트만 돌린다 (`.mjs`는 Go 테스트가 띄운다).

완료 조건 테스트 (`console_execution_test.mjs`의 기존 harness에 시나리오를 더하고 `console_execution_test.go`가 띄운다; 서버 응답을 붙잡는 fetch stub으로 늦은 응답을 만든다):
- ① 비교 화면의 `/api/compare` 읽기를 서버 응답 전에 붙잡은 채 프로젝트 화면으로 옮기면, 그 읽기의 `AbortSignal.aborted`가 참이다. 취소 직후와 붙잡은 응답(500)을 푼 뒤 모두, 새 화면 오류 칸이 비어 있고 그 읽기의 오류·`AbortError` 토스트가 없다.
- ② 다음 각 경우에서 이전 주소의 붙잡은 읽기가 취소되고, 새 주소의 화면이 자기 읽기를 시작해 내용을 그린다: Task 상세를 연 채 다른 Task로 바꾸기, 뒤로 가기, 다른 출처로 바꾸기, `/tasks` 목록에서 행을 클릭해 연 상세(주소에 Task가 있고 `routeTask` 같은 경로 변수는 비어 있는 상태)에서 검색어 바꾸기.
- ③ 설정 화면 읽기를 붙잡은 채 다른 설정 탭으로 옮겼다가 돌아오면, 진행 표시가 풀려 있고 다시 읽어 그린다.
- ④ 서버 처리 전에 붙잡은 쓰기 두 종류 — `/execution`(`execution.js`의 독립 fetch)과 일반 `post`를 거치는 쓰기(예: `/goal/close`) — 각각, 주소를 바꿔도 원래 대상으로 정확히 한 번 끝까지 가고, 붙잡은 실패 응답을 풀면 토스트로는 보이되 새 화면 오류 칸은 비어 있다. 현재 화면의 실행 제어 오류 표시(기존 단언)는 그대로 통과한다.
- ⑤ 현재 주소의 읽기가 500이면 공용 오류 칸에 보인다.
- ⑥ 같은 Task가 열린 채 검색어를 바꿀 때(주소만 바뀜) 다음 세 경우 모두, 붙잡은 읽기가 취소되고 추가 알림 없이 새 주소에서 다시 읽어 그려진다: (가) 이미 그려진 상세의 갱신 읽기와 로그 읽기, (나) 처음 여는 Task 상세 읽기(`openTask`의 첫 GET), (다) 처음 여는 Goal 탭 읽기(`loadGoal`의 첫 GET).
- ⑦ 변경 알림으로 시작한 `refresh`의 `/api/snapshot`·`/api/quotas`를 붙잡은 채 다른 화면으로 옮기면, 추가 알림 없이 새 주소에서 다시 읽어 머리·보드가 최신 값으로 그려진다.
- ⑧ Task 상세를 연 채 검색어를 두 글자 연속으로 바꾸면(첫 글자의 다시 읽기가 끝나기 전에 둘째 글자), 끝난 뒤 주소에 그 Task가 남아 있고 상세가 그려져 있다.
- ⑨ Goal 탭의 닫기 사유 입력란에 글자를 적은 채 같은 Task의 읽기가 취소·다시 읽기를 거쳐도, 그 글자가 남아 있다.
- ①~④·⑧·⑨는 이 수정 없이 실패해야 하며 그 원문을 summary에 남긴다. 기존 `TestConsoleBulkExecution`의 `previous screen error must not follow navigation` 단언은 그대로 통과한다.

변경 허용 경로: `cmd/theora/console/console.js`, `cmd/theora/console/design.js`, `cmd/theora/console/execution.js`, `cmd/theora/console_execution_test.mjs`, `cmd/theora/console_execution_test.go`, `cmd/theora/console_nav_test.go`, `cmd/theora/console_design_first_send_test.go`, `docs/core/design/17-11-console.md`.
touches: `cmd/theora/console/console.js`, `cmd/theora/console/design.js`, `cmd/theora/console_execution_test.mjs`. deps: 없음.

brief — 왜: 읽기 요청이 어느 화면 주소의 것인지 몰라 옮긴 뒤 늦은 응답·오류가 새 화면에 붙고(사용량 표, Bulk 화면 오류), 화면 주소를 바꾸는 곳이 7곳에 흩어져 있다. 무엇을: 주소는 함수 하나로만 바꾸고, 읽기는 그 주소에 묶어 주소가 바뀌면 모두 취소하며, 공용 오류 칸은 현재 주소의 오류만 쓴다. 어떻게: 주소 함수와 읽기 함수(id·`AbortController`·살아 있는 목록), 취소 시 진행 표시·캐시 되돌리기. 세부 변수 배치는 implementer가 정하고 완료 조건 테스트 ①~⑨가 동작을 정한다.

## 3. 설계 리뷰 네 질문

1. 엔진 밖 행위자: 브라우저 사용자만 영향을 받는다. 취소는 브라우저 안의 일이고 서버 상태를 바꾸지 않는다. 쓰기는 취소하지 않는다.
2. 엔진 자기 수정: `cmd/theora` 변경이라 착륙마다 재빌드되고 UI가 자동 교체된다. 열린 옛 화면은 새로고침 전까지 옛 JS로 돈다.
3. 전환: DB·설정은 그대로다.
4. 다른 Goal: G-206(T-595, 멈춤)을 대신하므로 닫는다. G-193 console-standard는 `drop-standard-check` 전에 닫는다(§0 운영 순서). G-204 console-behavior-tests(시작 전)는 닫힌 `console-standard/goal-review`에 의존하고 `console_standard_check.js`를 받는 fixture로 쓰므로 함께 닫고 새 id로 다시 설계·등록한다. G-200 screen-push의 T-575·T-576은 T-574가 막혀 있어 시작 전이며, 등록 때 설계에 새 읽기 함수 사용을 더하고 이 Goal 착륙 뒤 T-574를 재개한다. `screen-reads`와 T-575·T-576은 `console.js`·`design.js` touches가 겹쳐 엔진의 파일 대기가 순서를 지킨다.
