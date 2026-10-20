# 알림 지우기를 누르는 즉시 그 행이 사라지게 한다 (inbox-dismiss-fast)

_revision 4 (2026-10-21): r3 지적. 본문 상한 예외를 적는 §18 공통 제한 문장(`18-console.md` 21행)과 §13(`13-security.md` 34행)에도 `/inbox/dismiss`를 더한다._

_revision 3 (2026-10-21): r2 지적. `모두 읽음`의 본문이 64KiB를 넘으면 전부 거부되므로 `/inbox/dismiss`의 본문 상한을 설계 대화와 같은 16MiB로 올린다(요청을 나누지 않는다). 키 크기 근거를 해시 키와 명시 키로 나눠 적었다._

_revision 2 (2026-10-21): r1 지적을 원인에서 고침. 브라우저 Set과 서버의 어긋남, `모두 읽음`의 개수 거부는 모두 키 목록 상한(1,000개)에서 나왔다. 상한과 개수 검사를 빼고, 키 목록은 지운 것만 쌓는다. 브라우저 Set은 snapshot이 그 행을 더 보이지 않으면 비운다. 포커스는 다시 그려도 같은 키의 `×`에 남는다. 동시성 검사는 서로 다른 키로 한다._

## 0. 결과

사용자 요청(2026-10-21): "알림패널에서 알림 삭제하면 왜 이렇게 오래걸려?" 원인을 설명한 뒤 "알림 지우기에서 스냅숏 재생성을 없애고 행을 바로 숨기는 Goal을 설계해서 등록해줘."

- **누르는 즉시 사라진다.** 받은편지함의 `×`(알림 지우기)나 `모두 읽음`을 누르면 응답을 기다리지 않고 그 행이 사라지고 종의 개수가 준다.
  - 요청이 실패하면 행이 되돌아오고 오류 toast가 뜬다.
  - 지우기는 다른 쓰기 동작과 줄을 서지 않는다. 앞 요청이 진행 중이어도 다음 `×`가 바로 먹힌다.
  - 지우기 뒤에 화면 전체를 다시 읽지 않는다. 다른 창과 서버 화면은 지금처럼 `inbox.hidden` 신호로 따라온다.
  - `×`로 지우면 포커스는 다음 행의 `×`(없으면 앞 행의 `×`, 행이 없으면 종)로 간다. 받은편지함을 다시 그려도 포커스는 같은 키의 `×`에 남는다.
- **서버는 snapshot을 만들지 않는다.** `POST /inbox/dismiss`는 감춘 키 파일을 읽고, 없는 키를 붙여 쓴 뒤 신호를 낸다.
  - 프로젝트 설정 파일이 없어 snapshot을 만들 수 없는 상태에서도 200이고 키가 저장된다. 이것이 snapshot을 읽지 않는다는 관측이다.
  - 키 목록은 지운 키만 쌓고 정리하지 않는다. 키는 사람이 누를 때만 생긴다. 대부분은 16자 hex 해시 키이고, 명시 키(`request:<goal>/<task>:<seq>`, `engine-stopped:<stopped_at>`)도 수십 바이트다. 해시 키로 하루 100번 지워도 1년에 약 700KB다.
  - `/inbox/dismiss`의 본문 상한은 16MiB다. `모두 읽음`은 보이는 키 전부를 한 요청으로 보내고, 받은편지함 행이 그 수(해시 키 약 80만 개)에 이르기 전에 snapshot 자체가 수십 MB가 된다.
- **바뀌지 않는 것.**
  - 사건 키 규칙(§19.3 앞 두 단락), 파일 위치와 쓰기 방식, `inbox.hidden` 신호.
  - 감춘 알림이 새로고침·UI 재시작 뒤에도 나오지 않는 것, 새 사건이 다시 나오는 것.
  - Task·질문·카드·Telegram 기록을 바꾸지 않는 것. `/status`의 받은편지함.
- 확인:
  1. `go test ./cmd/theora -run '^(TestConsoleInbox|TestConsoleNavigation)$' -count=1` exit 0. 이 검사에는 다음이 들어 있다.
     - `TestConsoleInbox`의 `ConsoleInboxDismiss`(Go):
       - 설정 파일을 지운 프로젝트에서도 dismiss가 200이고 키가 저장된다.
       - 화면에 없는 키도 저장되고, 이미 있는 키는 다시 붙지 않는다. 그 전 키(stale 포함)도 남는다.
       - 빈 키와 257바이트 키는 400이다. 64KiB를 넘는 본문(해시 키 4,000개)도 200이다.
       - 서로 다른 키를 동시에 지우면 최종 파일에 모두 남는다.
     - `TestConsoleNavigation`의 브라우저 fixture(`console_project_route_test.mjs` `checkInbox`):
       - `×`를 누르면 dismiss 응답이 오기 전에 그 행이 없어지고 개수가 준다. 포커스는 다음 행의 `×`에 있다.
       - 응답이 오기 전에 다른 `×`도 요청을 보낸다.
       - 같은 snapshot을 다시 push해도 지운 행은 나오지 않고 포커스는 같은 `×`에 있다.
       - dismiss가 실패하면 행이 돌아온다.
       - `모두 읽음`은 그때 보이던 키만 보낸다.
  2. 전체 검사는 gate가 한다.

### 관측 (2026-10-21, main 25432568)

- 지금 지우기 한 번에 일어나는 일:
  1. `console.js` 2487행 `sendAction`이 `post('/inbox/dismiss')`를 보낸다. 이 호출은 `writeAction`(2428행) 안에서 돈다. 2455행 `if(state.writeBusy)return;` 때문에 앞 쓰기가 끝날 때까지 다른 `×` 클릭은 아무 일 없이 버려진다. 행은 미리 지우지 않는다.
  2. 서버 `console_inbox.go` 158행 `inboxDismiss`가 잠금 안에서 `consoleSnapshot` 전체를 만든다. 보이는 키를 확인하고 사라진 키를 버리기 위해서다.
  3. 키 파일을 쓰고 `inbox.hidden` 신호를 낸다. `screen_rows.go`의 화면 원천이 그 신호로 `consoleSnapshot`을 한 번 더 만들어 `rows`를 push하고, 브라우저는 이 push를 받아야 행을 지운다. 그 사이 다른 변경으로 rebuild가 돌고 있으면 그 뒤로 줄을 선다.
  4. `writeAction`은 응답 뒤 `refresh()`(2477행)로 `/api/projects`·현재 화면·로그를 다시 읽고 나서야 `writeBusy`를 푼다.
- 실행 중인 콘솔(127.0.0.1:7470)에서 GET만 잰 값:
  - `/api/snapshot`: 1.37·2.33·1.04·1.19·2.49초. 응답은 137KB다.
  - `/api/projects` 0.26~0.28초, `/api/quotas` 0.003~0.06초.
  - 그래서 지우기 한 번은 snapshot 두 번(2~5초) 뒤에 보이고, 연달아 누른 `×`는 버려진다.
- 운영 키 파일 `.theora/data/inbox-dismissed.json`에는 키 2개가 있다.
- 콘솔 쓰기 본문 상한은 64KiB(`console_write.go` 125행)이고, `/design/send`·`/design/queue/edit`만 16MiB다(127행). 16자 키 3,449개면 본문이 65,541바이트라 `모두 읽음`이 400으로 전부 되돌아간다.
- `paintInbox`(784행)는 804행에서 `#inbox`의 `innerHTML`을 통째로 바꾼다. 그래서 다시 그릴 때마다 받은편지함 안 포커스가 사라진다.
- DESIGN §19.3(`docs/core/design/19-notify.md` 44~51행)은 dismiss가 잠금 안에서 snapshot을 다시 읽고, 보이는 키만 더하고, 사라진 사건 키를 버린다고 적는다. §19.2 19행은 `모두 읽음`이 화면에 보이는 키 전부를 감춘다고 적는다.

## 1. 부족한 것

1. 지우기 판단이 화면 전체 snapshot에 묶여 있다. 판단에는 키 파일만 있으면 된다. 화면에 없는 키는 어떤 행과도 맞지 않아 숨기는 것이 없으므로 걸러 낼 필요가 없다. 사라진 키를 버리는 정리는 키가 사람이 누를 때만 생기므로 필요 없다.
2. 브라우저가 서버 push를 받아야 행을 지운다. 그래서 사람이 누른 결과가 초 단위로 늦게 보인다.
3. 지우기가 일반 쓰기 동작의 `writeBusy`와 쓰기 뒤 `refresh()`를 탄다. 그래서 연달아 누른 `×`가 버려지고, 필요 없는 재조회가 돈다.
4. 받은편지함을 다시 그리면 포커스가 사라진다. 지우기로 다시 그리는 일이 잦아지면 키보드 사용자가 매번 자리를 잃는다.

## 2. Task

### dismiss-now — 지우기를 키 파일 쓰기로 줄이고 브라우저가 바로 숨긴다

읽을 것: 이 설계 §0, DESIGN §19.2·§19.3, `cmd/theora/console_inbox.go`, `console.js` 784~805행·2428~2495행.

- `cmd/theora/console_inbox.go` `inboxDismiss`:
  - snapshot을 만들지 않는다. 순서는 다음과 같다.
    1. 입력 검사.
    2. `consoleInboxDismissing` 잠금 → `consoleInboxRead`.
    3. 목록에 없는 키만 요청 순서대로 붙인다.
    4. 붙인 키가 있을 때만 `consoleInboxWrite`와 `inbox.hidden` 신호.
    5. `{"dismissed": <목록 길이>}`.
  - 입력 검사: 지금의 400(빈 목록·잘못된 JSON·모르는 필드)에 더해, 빈 키와 256바이트를 넘는 키가 400이다. 개수 검사는 없다.
- `cmd/theora/console_write.go`: 본문 상한 switch(126행)의 16MiB case에 `/inbox/dismiss`를 더한다. `모두 읽음`을 나눠 보내지 않기 위해서다.
  - `consoleInboxDismissing`의 주석은 snapshot이 아니라 파일 읽기-쓰기의 직렬화로 고친다. `ctx`·`s` 인자를 더 쓰지 않으면 시그니처에서 빼고 `console_write.go` 157행 호출을 맞춘다.
- `cmd/theora/console/console.js`:
  - `state.inboxHidden`(Set)을 둔다.
  - `paintInbox(d)`:
    - 먼저 `d.inbox`에 없는 키를 Set에서 뺀다. 서버가 감춤을 반영한 snapshot이 오면 비워지고, 아직 반영 전의 snapshot이면 남는다. 화면 원천은 rebuild를 하나씩 돌리므로 반영 뒤 snapshot 다음에 반영 전 snapshot이 오지 않는다.
    - 그다음 `d.inbox`에서 Set의 키를 뺀 목록으로 개수·행·`×`의 `data-key`를 그린다.
    - 다시 그리기 전 포커스가 받은편지함 안 `×`에 있었으면, 그린 뒤 같은 키의 `×`에 포커스를 둔다.
  - `dismissInbox(keys, button)` 하나가 지우기를 맡는다.
    1. `×`이면 지운 행 다음 행의 `×`(없으면 앞 행의 `×`)를 포커스 대상으로 정한다. 행이 남지 않거나 `모두 읽음`이면 종이다.
    2. 키를 Set에 넣고 `paintInbox(state.snapshot)` 뒤 그 대상에 포커스.
    3. `post('/inbox/dismiss',{keys})`를 기다리지 않는다. 실패하면 그 키들을 Set에서 빼고 다시 그린 뒤 `fail(error)`.
  - `writeAction`에서 `inbox-dismiss`·`inbox-dismiss-all`은 `writeBusy` 검사(2455행)보다 앞에서 `dismissInbox`로 보내고 돌아간다. 그래서 `writeBusy`·`refresh()`를 타지 않는다.
  - `모두 읽음`의 키는 지금 그려진(Set으로 거른) 행의 키다. `sendAction`의 두 줄(2487·2488행)은 지운다.
- `docs/core/design/19-notify.md`:
  - §19.2 19행 단락 끝에 다음을 더한다.
    - `×`와 `모두 읽음`은 응답을 기다리지 않고 행을 바로 숨기며 개수를 줄인다. 실패하면 되돌리고 오류를 알린다.
    - 지우기는 다른 쓰기와 줄을 서지 않고, 지우기 뒤 화면을 다시 읽지 않는다. 다른 창은 `inbox.hidden` 신호로 따라온다.
    - 브라우저가 숨긴 키는 snapshot이 그 행을 더 보이지 않으면 잊는다.
    - `×` 뒤 포커스는 다음 행의 `×`(없으면 앞 행, 행이 없으면 종)이고, 다시 그려도 같은 키의 `×`에 남는다.
  - §19.3의 `POST /inbox/dismiss` 처리 목록(44~49행)을 이 Task의 동작으로 다시 쓴다.
    - 400 조건.
    - snapshot을 읽지 않고 파일 목록에 없는 키만 붙인다. 이유: 지우기는 누른 즉시 반영되어야 하고, 화면에 없는 키는 어떤 행과도 맞지 않아 숨기는 것이 없다.
    - 목록은 정리하지 않는다. 키는 사람이 누를 때만 생기고 대부분 16자 해시, 명시 키도 수십 바이트라 크기가 문제 되지 않는다.
    - 본문 상한은 16MiB다. `모두 읽음`이 보이는 키 전부를 한 요청으로 보내기 때문이다.
    - 붙인 키가 없으면 쓰지 않고 200. 저장 실패 500. 성공하면 `inbox.hidden` 신호.

    "보이는 키만 추가", "사라진 사건 키를 버린다"는 문장은 지운다. 절 밖은 바꾸지 않는다.
- `docs/core/design/18-console.md` 21행과 `docs/core/design/13-security.md` 34행: 16MiB 본문 예외 목록에 `/inbox/dismiss`를 더한다. 그 문장의 나머지는 바꾸지 않는다.
- 테스트:
  - `cmd/theora/console_inbox_dismiss_contract_test.go`:
    - `prune`은 stale 키가 남고 새 키가 뒤에 붙는 검사로 바꾼다.
    - `hide`·`batch`의 `"unknown"`은 저장되는 쪽으로 기대를 고친다.
    - `invalid`에 빈 키·257바이트 키를 더한다. 해시 모양 키 4,000개(64KiB 초과) 요청이 200인 검사를 더한다.
    - `concurrent`는 요청마다 다른 키를 지우고 최종 파일에 모두 남는지 본다.
    - 설정 파일(`.theora/config/theora.json`)을 지운 뒤 dismiss가 200이고 키가 저장되는 하위 테스트를 더한다.
  - `cmd/theora/console_project_route_test.mjs` `checkInbox`:
    - `apiOverrides`에 붙잡아 둔 promise로 dismiss 응답을 늦춘다. 이 경로는 POST 기록(`writes`)보다 먼저 반환하므로 요청은 `requests` 경로 기록으로 확인한다.
    - 늦추는 동안 행이 없고 개수가 준 것, 포커스, 두 번째 `×`의 요청, 같은 snapshot push 뒤의 행·포커스를 확인한다.
    - 거부되는 응답으로 행이 돌아오는 것을 확인한다.
  - 새 Test 함수·TESTS.md 항목은 만들지 않는다.
- 크기: production 약 45줄 변경(지우는 줄 포함).

## 3. 착륙 뒤 확인 (운영자)

UI를 새 판본으로 재시작한 뒤 받은편지함에서 다음을 본다.

- `×`를 눌러 행이 바로 사라지는지, 새로고침 뒤에도 없는지 본다.
- `.theora/data/inbox-dismissed.json`에 키가 붙었는지 본다.
- 키보드로 `×`를 연달아 눌러 지울 수 있는지 본다.
