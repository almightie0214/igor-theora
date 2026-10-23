# 대화 목록에서 대기 중인 대화를 지운다 (chat-row-delete)

대화 목록의 각 행에 있는 `⋯` 메뉴로 대화를 열지 않고도 설정·압축·초기화·삭제를 할 수 있다. 삭제는 그 대화에 닫히지 않은 실행이 없을 때만 확인을 거쳐 이루어진다. 응답 중에는 Esc를 두 번 눌러 중지할 수 있다.

## 0. 결과

**원래 요청**: 14번 대화가 결정 카드를 보이지 못한 채 잠겼다(내용은 필요 없으니 지워도 된다). "생각난 김에 대화 지우는 기능을 추가해야겠다."

**사람의 결정**
- 옛 형식 결정 카드(`questions` 없음) 버그는 고치지 않는다. 14번 대화는 지금 있는 머리 메뉴의 `삭제`로 지운다.
- 대화 목록의 각 행에도 `⋯` 메뉴를 둔다.
  - 데스크톱에서는 마우스를 올리거나 키보드 포커스가 그 행에 있을 때 보인다. 터치 화면에서는 늘 보인다.
  - 항목은 머리 메뉴와 같은 설정·압축·초기화·삭제다.
- 삭제 전에는 지금과 같은 확인 창을 한 번 띄운다.
- **모델이 대기 중일 때만 삭제할 수 있다.** 대기 중이란 그 대화에 닫히지 않은 실행이 없다는 뜻이다.
  - 답·설계 작성·리뷰·등록·지적 수정을 모두 똑같이 다룬다.
  - 사용자가 중지한 뒤 정리가 끝나기를 기다리거나, 응답이 끝나기를 기다린 뒤 지운다.
  - 아직 시작하지 않은 대기 입력은 대화와 함께 지워진다.
- 대기 중이 아니면 행 메뉴와 머리 메뉴 모두 삭제가 흐리게 보이고 눌리지 않는다.
  - 이유 `작업 중에는 삭제할 수 없습니다. 먼저 중지하세요.`는 길어서 늘 보이지 않는다. 툴팁으로만 보인다.
  - 툴팁이 뜨지 않는 터치 화면에서 누르면 같은 문구가 토스트로 잠깐 보인다.
  - 서버도 409로 거절한다.
- 응답하는 중에 Esc를 1초 안에 두 번 누르면 `중지` 버튼과 똑같이 취소한다.
  - 첫 Esc 뒤에는 "한 번 더 누르면 중지"가 1초 동안 보인다.
  - 한글 조합 중에 누른 Esc와, 메뉴·창을 닫는 Esc는 세지 않는다.
  - Esc를 누른 채 있어서 생기는 자동 반복은 한 번 누름으로 본다. 길게 한 번 눌러서는 중지되지 않는다.
- 지운 뒤에는 이렇게 된다.
  - 열려 있던 대화를 지웠으면 빈 대화 화면으로 간다.
  - 다른 대화를 지웠으면 보던 화면이 그대로 남는다.
  - 실패하면 확인 창에 이유를 보인다.

**결과(관찰할 상태)**
- 목록의 아무 대화나 열지 않은 채 행 메뉴로 관리할 수 있다.
- 열린 실행이 남아 있는 대화는 어느 경로(행 메뉴·머리 메뉴·API)로도 지워지지 않는다. 실행이 닫히면 지울 수 있다.
- 지운 대화 때문에 엔진 tick이 오류로 멈추지 않는다.
- 따로 두 번 누른 Esc로만 응답을 중지할 수 있다.

**확인**
- 리뷰 전 필수: 구현자가 attempt worktree에서 실행한다. 엔진이 기록한 candidate gate의 해당 패키지 테스트 결과가 증거다. 설계자가 2026-10-23에 프로젝트 checkout에서 아래 세 명령을 실행했고 모두 exit 0이었다(지금 있는 테스트 기준).
  - `go test ./core/store -run TestChatDelete -count=1`
    - 정지 표시가 붙었지만 run이 아직 열린 대화는 삭제가 거절된다.
    - 답은 저장됐지만 run이 열린 대화도 거절된다.
    - run이 닫히면 지워진다.
    - run 없는 대기 입력만 있으면 지워진다.
  - `go test ./core/engine -run TestDesignConversation -count=1`
    - run이 닫힌 뒤 수거되기 전에 대화를 지워도 다음 tick에 오류가 나지 않고, 그 job이 수거된다. 다른 대화의 job은 계속 돈다.
    - run을 시작한 뒤 claim하기 전에 지워진 대화는 run이 interrupted로 닫히고 오류가 나지 않는다.
  - `go test ./cmd/theora -run TestConsoleChat -count=1`
    - API: 작업 중이면 409와 이유 문구가 오고, 목록·상세에 `running`이 실린다.
    - 콘솔 DOM: 행 메뉴, 삭제 대상과 출처, 비활성 삭제의 툴팁·토스트·전송 0건, 삭제 뒤 이동, Esc 두 번과 안내, 자동 반복 Esc 무시, IME 조합 중 Esc 무시를 확인한다.
- 착륙 뒤 운영 관찰: 운영자가 실제 콘솔 브라우저에서 [REVIEW-PROTOCOL §8](../../docs/core/REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자)으로 검수하고, 그 기록(데스크톱·모바일 폭 스크린샷)을 증거로 남긴다. 확인할 것은 다음과 같다.
  - 행 메뉴가 데스크톱에서는 hover·포커스 때만, 터치에서는 늘 보이는지.
  - 비활성 삭제의 툴팁과 터치 토스트가 뜨는지.
  - 답하는 중인 대화를 중지하고 `생성 정리 중`이 끝난 뒤 지울 수 있는지.
  - Esc 두 번 안내와 중지가 동작하는지, Esc를 길게 한 번 눌러서는 중지되지 않는지, 한글 IME 조합 중 Esc가 무시되는지.
  - 그 동안 엔진 로그에 오류가 없는지.

## 1. 부족한 것

1-1. 삭제 검사가 정지된 턴을 끝난 것으로 본다.
- `core/store/design_drafts.go:93`은 `answer IS NULL AND error=''`인 턴만 실행 중으로 센다.
- 정지는 그 턴에 정지 오류를 바로 쓴다(`core/store/design_stops.go:34`). run 정리는 그 뒤에 따로 한다(`design_stops.go:89-98`, `docs/core/design/20-design-chat.md:140`).
- 답을 저장한 뒤에도 run은 정리를 위해 열려 있다(`core/store/design_chats.go:262`).
- 그래서 지금은 실행이 닫히기 전에도 삭제가 통과한다. 기존 콘솔 테스트도 run을 닫지 않고 답만 저장한 뒤 삭제 200을 기대한다(`cmd/theora/console_chat_contract_test.go:138-139`). store 테스트는 run을 닫지 않고 턴만 실패시킨 뒤 삭제를 기대한다(`core/store/contract_chat_delete_test.go:66-67`).

1-2. 화면이 "대기 중"을 알 수 없다.
- 목록·상세의 `pending`에는 run 없는 대기·준비 입력과 미답 결정 카드까지 들어간다(`core/store/design_chats.go:418,435`).
- 정리 중 표시 `stopping`은 상세 chat에만 있고 목록 행에는 없다(`cmd/theora/console_design.go:74,259`). 정리 중 판정은 run status로 한다(`cmd/theora/console_design_stop.go:38-55`).

1-3. 삭제 409가 영어 sentinel 그대로 나간다(`cmd/theora/console_design.go:314-315`, `core/store/design_chats.go:19`).

1-4. 엔진의 정지 검사가 사라진 대화를 오류로 본다.
- `core/engine/designer_stop.go:13-23`은 대화를 읽지 못하거나 턴이 없으면 오류를 돌려준다. `stopDesigner`는 그 오류를 모은다(`designer_stop.go:27-36`).
- tick은 `core/engine/scheduler.go:35-37`에서 바로 반환하므로 수거하는 `collectCompleted`(`scheduler.go:41`)에 닿지 못한다.
- job은 run을 닫은 뒤 수거되기 전까지 `e.designers`에 남는다. 그래서 run이 닫힌 직후 대화를 지우면, 끝난 job이 남은 채 다음 tick마다 같은 오류가 날 수 있다. 이는 코드를 읽고 추론한 것이며 실행으로 재현하지 않았다.

1-5. dispatch 읽기와 claim 사이에 삭제가 끼어들 수 있다.
- `core/engine/designer.go:64-76`은 run을 먼저 시작한 뒤 `linkDesigner`로 claim한다.
- claim은 대화를 쓰기 잠금으로 읽는다(`core/store/design_choices.go:33-35`). 대화가 없으면 `linkDesigner`가 run을 interrupted로 닫고도 그 오류를 그대로 돌려준다(`core/engine/designer_stop.go:50-61`).

1-6. 목록 행에는 동작이 없다.
- 행은 링크 하나뿐이다(`cmd/theora/console/design.js.d/00-templates.js:51`).
- 메뉴는 대화 머리에만 있다(`00-templates.js:107`). 그 동작은 열린 대화의 `data.chat`과 `chatSource`에 묶여 있다(`design.js.d/16-contents.js:96-126`).
- 열린 대화가 아닌 대상을 바꾼 뒤에는 다시 읽지 않고 반환한다(`16-contents.js:129`).

1-7. 머리 메뉴의 삭제는 실행 중 여부와 관계없이 늘 눌린다(`00-templates.js:107`, `16-contents.js:96-123`).

1-8. Esc로 중지하는 기능이 없다.
- 입력의 keydown은 조합 중이면 건너뛰고 Ctrl+Enter만 처리한다(`design.js.d/14-draw.js:77-80`).
- 중지는 `중지` 버튼으로만 할 수 있다(`14-draw.js:85`, `design.js.d/30-send.js:28-42`).
- 콘솔 JS에는 keydown 자동 반복(`event.repeat`)을 거르는 곳이 없다(`cmd/theora/console` 아래 `*.js`에서 `repeat`를 검색해 나온 것은 `views.js.d/14-base.js:10`의 문자열 `.repeat(3)` 하나뿐이다). 그래서 keydown 이벤트 하나를 누름 하나로 세면, Esc를 길게 한 번 누른 것이 두 번 누름이 된다.

1-9. 현재 동작을 적은 문서가 바뀐다.
- `docs/core/design/05-storage.md:262`(§5.5)
- `docs/core/design/20-design-chat.md:11`(§20.1)
- `20-design-chat.md:47-74`(§20.3)
- `20-design-chat.md:168,176,184,186`(§20.9)
- `20-design-chat.md:204-205`(§20.10)
- `docs/core/design/18-console.md:350`(§18.11)
- 계약 목록 `docs/core/TESTS.md:118,209,288`

1-10. 다시 쓰는 기존 동작(관찰)
- 행 동작의 hover·포커스·터치 표시: `cmd/theora/console/console.css.d/12-tables.css:52,64`
- 오류가 아닌 토스트의 5초 자동 닫힘: `console.js.d/18-toast.js:34`
- 메뉴 키 탐색 `V.menuKeys`·배치 `V.placeSurface`: `16-contents.js:91,94`
- `/design/stop`이 즉시 엔진을 깨우고 provider context를 취소하는 동작: `cmd/theora/console_design_stop.go:24-33`, `core/engine/designer_stop.go:27-33`
- `runs` 변경이 오면 설계 화면을 다시 읽는 동작: `console.js.d/70-screen.js:2`

1-11. UI/UX 원칙과의 관계
- `docs/core/uiux-principles.md:103`은 꼭 알아야 하는 이유를 툴팁에만 두지 말라고 한다. 이번에는 사람이 "상시 표시는 보기 좋지 않다"고 결정했으므로 툴팁과 누를 때의 토스트로 대신한다. 행과 머리에는 이미 `답하는 중` 상태 아이콘이 보인다(`20-design-chat.md:168`).
- 행 동작을 hover·포커스·선택 때 보이고 터치에서는 늘 보이게 하는 것은 `uiux-principles.md:119`를 그대로 따른다.

## 2. 대기 중 판정 (store)

- **작업 중(running)**: 그 대화의 턴 가운데 `run_id`가 있으면서 다음 둘 중 하나에 해당하는 턴이 하나라도 있다.
  - 턴이 미완료다(`answer IS NULL AND error=''`).
  - 연결된 `runs.status='running'`이다.
- 그 밖에는 **대기 중**이다.
  - run이 연결되지 않은 ready·queued·steer 입력과 답하지 않은 결정 카드는 작업이 아니다. 그래서 대화와 함께 지워진다.
  - 정지한 턴은 run이 interrupted로 닫히는 순간 대기 중이 된다.
  - 끊겨서 이어 가기를 기다리는 run 연결 미완료 턴(§20.3)은 작업 중으로 본다.
- 판정 SQL은 `core/store/design_chats.go`의 조각 하나로 둔다. 아래 두 곳이 같은 조각을 쓰므로 화면과 서버의 판정이 갈라지지 않는다.
  - `DeleteDesignChat`의 writer transaction 안 검사. 검사와 삭제가 같은 transaction이다.
  - `DesignChat.Running`. 목록과 상세가 공통으로 쓰는 `designChatColumns`에 들어간다.
- 작업 중이면 지금처럼 `ErrDesignChatRunning`을 돌려준다. 삭제는 지금처럼 첨부·턴·초안·대화 행만 지우고 `goals`·`runs`·`events`는 남긴다.

## 3. API

- `designChatRow`에 `running`(bool)을 싣는다. 이 값은 `GET /api/design`의 행, `GET /api/design/<chat>`의 chat, stream terminal의 chat에 모두 나간다.
- `/design/delete`가 `ErrDesignChatRunning`이면 409 `작업 중에는 삭제할 수 없습니다. 먼저 중지하세요.`를 돌려준다. 없는 대화는 지금처럼 404다.
- `/design/stop`과 정지 저장 동작은 바꾸지 않는다.

## 4. 엔진: 사라진 대화

- `designStopped`: 대화가 없거나(`sql.ErrNoRows`) 그 턴이 없으면 `(false, nil)`을 돌려준다. 그 job은 정지 검사에서 건너뛰고, 같은 tick의 `collectCompleted`가 수거한다.
  - 이 경로는 삭제 수단이 아니다. §2 때문에 job의 run이 열려 있는 동안에는 대화가 지워지지 않는다. 그러니 여기에 오는 job은 이미 run을 닫은 job이다.
  - 그 밖의 읽기 오류는 지금처럼 오류로 돌려준다.
- `linkDesigner`: claim이 `sql.ErrNoRows`이면 대화가 dispatch 읽기 뒤에 지워진 것이다. 이때는 `ErrDesignQueueChanged`와 똑같이 run을 interrupted로 닫고 `(false, nil)`을 돌려준다.

## 5. 콘솔: 행 메뉴와 삭제 비활성

- **행 마크업**
  - 각 행은 `.design-chat` 링크와 그 형제 `⋯` 아이콘 버튼을 감싼 묶음이다. 링크 안에 버튼을 넣지 않는다.
  - 버튼은 `data-chat-menu`로 행의 `(project, chat)`를 가리킨다.
  - 버튼에는 `aria-label`·툴팁 `<제목> 대화 메뉴`, `aria-haspopup="menu"`, `aria-expanded`를 둔다.
- **표시**
  - 행의 `:hover`·`:focus-within`과 열린 대화 행에서 보인다. `(hover: none),(pointer: coarse)`에서는 늘 보이고 44px 대상이다.
  - 숨어 있어도 Tab으로 갈 수 있고, 포커스가 오면 보인다. 기존 `.row-actions` 규칙과 같은 방식이다.
  - 모양·치수는 [UI 디자인 표준](../../docs/core/ui-design-standard.md)을, 동작은 [UI/UX 원칙](../../docs/core/uiux-principles.md)을 따른다.
- **메뉴**
  - 목록 칸에 `role="menu"` popover 하나를 두고, 연 버튼의 대화를 연 시점에 대상으로 고정한다. 항목·순서·라벨은 머리 메뉴와 같다.
  - 키 탐색은 `V.menuKeys`, 배치는 `V.placeSurface`를 쓴다. 버튼에서 ArrowDown/ArrowUp을 누르면 메뉴가 열린다.
  - Esc·바깥 누름·선택 뒤에는 연 버튼으로 포커스를 돌린다. 목록이 다시 그려져 버튼이 바뀌었으면 같은 `(project, chat)` 행의 새 버튼으로, 그것도 없으면 목록의 포커스 대체 대상으로 돌린다.
  - 열린 메뉴는 목록이 다시 그려져도 고정한 대상을 유지한다.
- **동작 공통화**
  - 머리 메뉴와 행 메뉴는 하나의 동작 함수를 쓴다. 이 함수는 대상 chat 행(목록 행 또는 상세 chat)과 그 출처를 받는다. 요청은 그 출처로 간다.
  - 설정은 그 행의 mode·folders로 대화상자를 연다. 압축은 바로 보낸다. 초기화·삭제는 대화상자로 확인한다. 문구·실패 표시·재확정 대상 유지는 지금 머리 메뉴와 같다.
- **삭제 비활성**
  - 삭제를 누르는 시점에 최신 목록 행(머리 메뉴는 최신 상세 chat)의 `running`이 참이면, 그 항목은 `aria-disabled="true"`로 흐리게 보인다. 툴팁과 `aria-description`에 이유를 단다.
  - 이때 누르면(클릭·Enter·터치) 확인 창을 열지 않고 요청도 보내지 않는다. 대신 이유를 info 토스트로 보인다. 오류가 아닌 토스트라 5초 뒤 닫힌다. 마우스 클릭도 같은 경로를 탄다.
  - 서버 409가 마지막 경계다. 화면 값이 오래되어 확인 뒤 거절되면 확인 창에 서버 문구를 보이고 창은 연 채 둔다.
- **삭제 뒤**
  - 대상이 지금 열린 `(source, chat)`이면 지금처럼 `/design`으로 이동한다.
  - 다른 대화면 목록과 열린 대화를 다시 읽는다. 열린 대화의 DOM·작성값·스크롤은 같은 대화 갱신 규칙(§20.9)대로 남는다. 다른 대화를 대상으로 한 설정·압축·초기화도 다시 읽기만 한다.

## 6. 콘솔: Esc 두 번 중지

- 세는 단위는 keydown 이벤트가 아니라 **누름**이다. 누름은 `event.key==='Escape'`이고 `event.repeat`가 거짓인 keydown 하나다. Esc를 누른 채 있어서 브라우저가 보내는 자동 반복 keydown(`event.repeat===true`)은 새 누름이 아니다.
- 대화 칸(`.design-conversation`)의 keydown에서 누름을 센다. 입력창에서 올라오는 이벤트도 포함한다.
- 아래 경우는 세지 않는다.
  - `event.repeat`인 경우. 셈에 넣지 않고, 첫 누름 시각을 바꾸지 않고, 안내 1초를 늘리지 않고, `stop()`도 부르지 않는다. 그래서 길게 한 번 누르면 첫 누름 하나로만 남는다.
  - `event.defaultPrevented`인 경우. 안쪽 메뉴·모델 목록·dialog가 먼저 소비한 Esc다.
  - `event.isComposing`이거나 editor가 조합 중인 경우.
  - 열린 modal dialog나 popover가 있는 경우.
  - 응답 중이 아닌 경우: `pendingTurn()`이 없거나, 정지 대기 중이거나, 전송 중이다.
- 첫 누름의 `event.timeStamp`를 기억하고, 상태 줄에 `role="status"` 안내 `한 번 더 누르면 중지`를 1초 동안 보인다.
- 1,000ms 안에 두 번째 누름이 오면 안내를 지우고 기존 `stop()`을 부른다. `중지` 버튼과 같은 대상·같은 요청이다.
- 1초가 지나면 셈을 처음부터 다시 한다. 대화를 옮기거나 응답이 끝나면 셈과 안내를 지운다.

## 7. 문서 갱신

- `delete-idle`: §5.5, §20.1, §20.3(사라진 대화의 정지 검사·claim), §20.10(목록·상세 `running`), §18.11(`/design/delete` 409 문구). `TESTS.md`의 ChatDelete·DesignConversation 문장도 고친다.
- `chat-row-menu`: §20.9의 목록 행·대화 머리 메뉴·메뉴 포커스 문단. `TESTS.md`의 ConsoleChat 문장도 고친다.
- `esc-stop`: §20.9의 입력 단축키 문단(자동 반복은 누름이 아니라는 규칙 포함). `TESTS.md`의 ConsoleChat 문장도 고친다.
- 각 Task가 바꾸는 동작을 그 절에서 제자리 고쳐 쓴다. Goal 설계 파일을 가리키지 않는다.

## 8. 하지 않는 것

1. 옛 형식 결정 카드의 표시·답 받기. 사람이 고치지 않기로 결정했다. 14번 대화는 지금 메뉴로 지운다.
2. 삭제가 중지를 대신 보내거나 실행이 닫히기를 기다리는 흐름. 사람의 결정은 "먼저 중지한 뒤 삭제"다.
3. `startDesignTurn`의 정지 턴 마무리·이어 가기 실패 기록(`core/engine/designer.go:55-62`)에서, dispatch 읽기 직후 지워진 대화 때문에 오류가 한 번 날 수 있는 경합. 재현하지 않았고 job이 남지 않아 반복되지 않으므로 이번에 고치지 않는다.
4. 여러 대화 한꺼번에 삭제, 삭제 되돌리기.
5. 압축·초기화·설정의 실행 중 규칙 변경.
6. Telegram 명령과 Telegram 쪽 삭제 화면. store 판정은 같이 적용된다.
7. `goals`·`runs`·`events` 삭제.
8. 다른 단축키(Ctrl+Enter 등)의 자동 반복 처리. 이번 Goal은 Esc 중지의 누름 셈만 다룬다.

## 9. Task

1. **`delete-idle` — 대기 중인 대화만 지우게 한다** (약 280줄) — §2, §3, §4, §7. 부족한 것: 1-1, 1-2, 1-3, 1-4, 1-5, 1-9. 완료 조건 테스트: `TestChatDelete`(core/store)의 표 줄로 확인한다. ① run 연결 미완료 턴이 있으면 `ErrDesignChatRunning`이다. ② `StopDesignTurn` 뒤 run이 `running`인 동안 거절되고 `DesignChat`·`DesignChats`의 `Running`이 참이다. ③ 답을 저장했지만 run이 `running`이면 거절된다. ④ `FinishRun` 뒤에는 지워지며 턴·첨부·초안·대화 행이 0이고 goals·runs·events는 남는다. ⑤ run 없는 queued·ready 입력만 있는 대화는 `Running`이 거짓이고 지워진다. 거절된 삭제는 행을 바꾸지 않고, 다른 대화는 바뀌지 않는다. `TestDesignConversation`(core/engine)에는 새 case `DesignerDeletedChat`를 둔다. ⑥ 두 대화 job 중 A를 정지해 provider가 취소되고 A의 run이 interrupted로 닫힌 뒤, 수거 tick 전에 A를 지우면 다음 tick이 오류 없이 끝나고 `e.designers`에서 A가 빠지며 B는 취소되지 않고 이어서 끝난다. ⑦ run 시작 뒤 claim 전에 대화를 지우면 `linkDesigner`가 `(false, nil)`이고 그 run이 interrupted다. `TestConsoleChat`(cmd/theora) ChatActions로 확인한다. ⑧ claim한 턴의 대화를 `/design/delete`하면 409와 본문 오류 `작업 중에는 삭제할 수 없습니다. 먼저 중지하세요.`다. ⑨ `/design/stop` 뒤 run이 열린 동안 409이고 `GET /api/design` 행과 `GET /api/design/<chat>`의 chat에 `running:true`가 실린다. ⑩ `FinishRun` 뒤에는 `running:false`, 삭제 200, 다시 404다. 변경 허용 경로: core/store/design_chats.go, core/store/design_drafts.go, core/store/contract_chat_delete_test.go, core/engine/designer_stop.go, core/engine/contract_designer_deleted_test.go, core/engine/contract_designer_parallel_test.go, core/engine/contracts_test.go, cmd/theora/console_design.go, cmd/theora/console_chat_contract_test.go, cmd/theora/console_chat_scope_test.go, cmd/theora/telegram_assistant_contract_test.go, docs/core/design/05-storage.md, docs/core/design/20-design-chat.md, docs/core/design/18-console.md, docs/core/TESTS.md. touches: core/store/design_chats.go, core/store/design_drafts.go, core/engine/designer_stop.go, cmd/theora/console_design.go, docs/core/design/05-storage.md, docs/core/design/20-design-chat.md, docs/core/design/18-console.md, docs/core/TESTS.md. deps: 없음.

   brief — 왜: 지금은 정지 표시만 붙으면 실행이 아직 정리 중이어도 삭제가 통과한다. 그래서 사라진 대화 때문에 엔진 tick이 오류로 멈출 수 있고, 화면은 언제 지울 수 있는지 알 수 없다. 무엇을: 열린 run이 없는 대화만 지워지고, 그 판정이 목록·상세의 `running`으로 보이며, 엔진은 지워진 대화를 오류 없이 지나간다. 어떻게: store의 SQL 조각 하나를 삭제 검사와 `designChatColumns`가 함께 쓰고, `designChatRow`가 그 값을 싣는다. 엔진의 `designStopped`·`linkDesigner`는 `sql.ErrNoRows`를 이미 끝난 대상으로 처리한다.

2. **`chat-row-menu` — 대화 목록 행에 메뉴를 단다** (약 280줄) — §5, §7. 부족한 것: 1-2, 1-6, 1-7, 1-9, 1-10, 1-11. 완료 조건 테스트: `TestConsoleChat`의 ChatDOM(`cmd/theora/console_chat_test.mjs`)에 새 test를 더한다. ① 목록 각 행에 `.design-chat` 링크와 형제인 `[data-chat-menu]` 버튼(`aria-label`·`aria-haspopup="menu"`)이 있고, 링크 안에는 버튼이 없다. ② 열지 않은 다른 출처 대화의 행 메뉴에는 설정·압축·초기화·삭제 4개 항목이 있다. 삭제를 확인하면 `/design/delete` `{chat:<그 id>}`가 그 행의 출처로 한 번 가고, 이동은 없으며, `/api/design`을 다시 읽어도 열린 대화의 작성 text가 남는다. ③ 열린 대화를 행 메뉴로 지우면 `/design`으로 이동한다. ④ `running:true` 행의 삭제는 `aria-disabled="true"`이고 툴팁이 `작업 중에는 삭제할 수 없습니다. 먼저 중지하세요.`다. 누르면 확인 창이 열리지 않고 요청이 0건이며 같은 문구의 info 토스트가 뜬다. 머리 메뉴도 같다. ⑤ 409 응답이면 확인 창 오류 줄에 서버 문구가 보이고 창이 열린 채 남는다. ⑥ 행 버튼에서 ArrowDown을 누르면 메뉴가 열리고 첫 항목에 포커스가 간다. Esc를 누르면 닫히고 그 행 버튼으로 포커스가 돌아온다. 취소하면 요청이 0건이다. 표시 규칙(hover·포커스·터치 상시)은 착륙 뒤 화면 검수로 확인한다. 변경 허용 경로: cmd/theora/console/design.js.d/00-templates.js, cmd/theora/console/design.js.d/10-compose.js, cmd/theora/console/design.js.d/16-contents.js, cmd/theora/console/console.css.d/38-design.css, cmd/theora/console_chat_test.mjs, docs/core/design/20-design-chat.md, docs/core/TESTS.md. touches: cmd/theora/console/design.js.d/00-templates.js, cmd/theora/console/design.js.d/16-contents.js, cmd/theora/console/console.css.d/38-design.css, docs/core/design/20-design-chat.md, docs/core/TESTS.md. deps: delete-idle.

   brief — 왜: 대화를 지우거나 설정하려면 지금은 그 대화를 열어야 한다. 머리 메뉴의 삭제도 작업 중인지 알려 주지 않는다. 무엇을: 목록 행마다 머리 메뉴와 같은 `⋯` 메뉴를 두고, 작업 중인 대화의 삭제는 비활성 상태로 툴팁·토스트로 이유를 알린다. 어떻게: 머리 메뉴의 동작을 대상 chat 행과 출처를 받는 한 함수로 바꿔 두 메뉴가 함께 쓴다. 기존 `V.menuKeys`·`V.placeSurface`·`dialogShell`·토스트·`.row-actions` 표시 규칙을 다시 쓴다.

3. **`esc-stop` — Esc 두 번으로 응답을 중지한다** (약 130줄) — §6, §7. 부족한 것: 1-8, 1-9. 완료 조건 테스트: `TestConsoleChat`의 ChatDOM(`cmd/theora/console_chat_test.mjs`)에 새 test를 더한다. 응답 중인 턴이 있는 대화에서 확인한다. ① 첫 Esc(timeStamp 0, repeat false)는 `/design/stop`을 보내지 않고, `role="status"` 안내가 `한 번 더 누르면 중지`다. ② timeStamp 500, repeat false의 두 번째 Esc는 `/design/stop` `{chat, turn}`을 한 번 보낸다. ③ 1,500ms 간격의 두 Esc(둘 다 repeat false)는 보내지 않는다. ④ `isComposing` Esc, `defaultPrevented` Esc, 열린 popover·dialog가 있을 때의 Esc는 세지 않는다. ⑤ 응답 중이 아니면 안내도 요청도 없다. ⑥ 안내는 1초 뒤 사라진다. ⑦ 자동 반복: 첫 Esc(timeStamp 0, repeat false) 뒤 timeStamp 300·600·900의 `repeat:true` Esc keydown은 `/design/stop`을 0건 보낸다. 그 뒤 timeStamp 950의 repeat false Esc가 와야 비로소 한 번 보낸다. ⑧ 길게 누름: 첫 Esc(timeStamp 0) 뒤 1,000ms를 넘긴 timeStamp 1,200·1,500의 `repeat:true` Esc는 새 첫 누름이 되지 않는다. 안내가 다시 뜨지 않고 요청도 0건이다. 변경 허용 경로: cmd/theora/console/design.js.d/00-templates.js, cmd/theora/console/design.js.d/14-draw.js, cmd/theora/console/design.js.d/30-send.js, cmd/theora/console_chat_test.mjs, docs/core/design/20-design-chat.md, docs/core/TESTS.md. touches: cmd/theora/console/design.js.d/00-templates.js, cmd/theora/console/design.js.d/14-draw.js, cmd/theora/console/design.js.d/30-send.js, docs/core/design/20-design-chat.md, docs/core/TESTS.md. deps: 없음.

   brief — 왜: 지금 응답을 멈추려면 `중지` 버튼을 찾아 눌러야 한다. 무엇을: 응답 중에 Esc를 1초 안에 따로 두 번 누르면 같은 중지가 되고, 첫 Esc 뒤 안내가 보인다. Esc를 길게 한 번 눌러서는 중지되지 않는다. 어떻게: 대화 칸 keydown에서 자동 반복(`event.repeat`)·이미 소비된 Esc·조합 중 Esc·열린 표면의 Esc를 걸러 낸 누름만 세고, `event.timeStamp`로 간격을 재서 기존 `stop()`을 부른다.
