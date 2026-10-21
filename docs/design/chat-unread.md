# 안 읽은 대화 답을 목록에 개수로 보인다 (chat-unread)

콘솔 대화 목록에서, 아직 열어 보지 않은 대화에 새로 끝난 정상 답과 오류의 개수가 서로 다른 색의 배지로 붙고, 그 대화를 열면 사라진다.

## 0. 결과

**요청.** 대화창에 아직 읽지 않은 새 답이 있으면 좌측 대화 목록의 그 대화에 안 읽은 메시지 수를 보이고 싶다.

**사람의 결정.**
- 정상 답과 오류를 따로 센다. 배지 두 개를 서로 다른 바탕색으로 보여서 각각 몇 개인지 알 수 있게 한다.
- 콘솔에서 그 대화를 열면 읽은 것으로 본다. 열어 둔 대화에 새로 온 답도 바로 읽음이다.
- 읽음 상태는 서버 DB에 저장한다. 다른 브라우저·기기, 엔진·UI 재시작 뒤에도 같은 값이 보인다.
- Telegram 대화의 답은 Telegram으로 이미 받았으므로 읽은 것으로 보고 개수를 표시하지 않는다.
- 기존 `오류` 배지(마지막 턴 실패)는 그대로 둔다.

**결과(관찰 가능한 상태).** Telegram이 아닌 대화에서 턴이 끝나면(답·안내 또는 오류), 그 턴은 읽지 않은 것으로 DB에 남는다. 좌측 목록에서 지금 열려 있지 않은 대화에는 `새 답 N` 배지(열림 바탕 `--ready-bg`)와 `새 오류 N` 배지(막힘 바탕 `--blocked-bg`)가 0이 아닐 때만 붙는다. 보이는 콘솔 탭에서 그 대화를 열면 표시된 미읽음 턴이 읽음으로 저장되어 두 배지가 사라지며, 다른 브라우저의 목록에서도 사라진다. 숨긴 탭에서 그려진 대화는 읽음으로 저장하지 않고, 탭이 다시 보일 때 저장한다. 이 Goal이 착륙하기 전에 끝난 턴은 읽은 것으로 시작한다.

**확인 방법.**
- `리뷰 전 필수` — 담당: 구현자, 환경: attempt worktree의 엔진 candidate gate. `TestDesignUnread`(core/store)와 `TestConsoleDesignUnread`(cmd/theora, Node DOM fixture 포함)가 candidate gate 안에서 통과한다. 근거: 엔진이 기록한 candidate gate 결과.
- `착륙 뒤 운영 관찰` — 담당: 운영자, 환경: 새 판본으로 바꾼 실제 콘솔. [UI 디자인 표준](../ui-design-standard.md) §3.2·§5.3과 [UI/UX 원칙](../uiux-principles.md) §12를 기준으로 [REVIEW-PROTOCOL §8](../REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자) 절차를 따른다. 다른 대화를 보는 동안 대화 A에 답과 오류가 생기면 A 항목에 `새 답`·`새 오류` 배지가 색별로 붙는지, A를 열면 사라지는지, 두 번째 브라우저 목록에서도 사라지는지, A 링크를 배경 탭으로 열었을 때 두 번째 브라우저의 배지가 남아 있다가 그 탭으로 옮기면 사라지는지, 좁은 화면 가로 목록과 라이트·다크 테마에서 글자가 읽히는지 본다. 캡처와 확인·미확인 항목은 `.theora/evidence/chat-unread/`에 남긴다.

## 1. 부족한 것

- 1-1. 목록 항목의 배지는 `Telegram`, `답하는 중`, `오류` 셋뿐이다(`cmd/theora/console/design.js:33-37`). 목록은 이 배지를 제목·시각 뒤에 붙인다(`cmd/theora/console/design.js:38-39`). 안 읽은 개수를 그리는 곳이 없다.
- 1-2. `design_turns`에는 읽음 여부를 담는 열이 없다(`core/store/schema.sql:109-132`). open의 열 보충 목록에도 없다(`core/store/seq.go:15-47`).
- 1-3. 턴 완료는 답·안내·오류 중 하나가 생기는 것이다(`core/store/design_chats.go:67-70`). 그런데 완료를 쓰는 곳이 여러 군데다. 답은 `AnswerDesignTurn`(`core/store/design_chats.go:276`), 실패는 `FailDesignTurn`(`core/store/design_chats.go:280-292`, answered_at을 쓰지 않음), 정지는 `core/store/design_stops.go:34`가 쓴다. steered는 `core/store/design_delivery.go:57`·`core/store/design_delivery.go:282`가 빈 답과 안내로 끝낸다. 그래서 writer마다 따로 표시하면 빠뜨리기 쉽다. answered_at이 비는 경로가 있어 시각 비교로도 셀 수 없다. 모든 INSERT는 미완료 턴만 만든다(`core/store/design_chats.go:176`, `core/store/design_choices.go:110`, `core/store/design_reviews.go:83`, `core/store/design_choice_chat.go:43`).
- 1-4. 대화 목록 조회 열(`core/store/design_chats.go:421-430`)과 `DesignChat` 구조(`core/store/design_chats.go:22-34`)에 개수가 없다. 턴 조회(`core/store/design_chats.go:488-498`)와 `DesignTurn`(`core/store/design_chats.go:36-47`)에도 읽음 여부가 없다.
- 1-5. `/api/design` 목록 행(`cmd/theora/console_design.go:55-67`)과 상세 턴 행(`cmd/theora/console_design.go:166-186`)에 개수·읽음 필드가 없다.
- 1-6. 읽음으로 바꾸는 쓰기 경로가 없다. 쓰기 경로 목록(`cmd/theora/console_write.go:61-67`), 디스패치(`cmd/theora/console_write.go:151-168`), 대화 쓰기 분기(`cmd/theora/console_design.go:27-53`) 어디에도 없다.
- 1-7. 화면이 읽음을 서버에 알리지 않는다. 재사용할 동작은 있다. 화면은 목록과 상세를 함께 읽고(`cmd/theora/console/design.js:287-291`), `design_chats`·`design_turns` 변경에 다시 그린다(`cmd/theora/console/console.js:2648`, `cmd/theora/console/console.js:2680`). 탭이 다시 보이면 base 읽기로 보이는 패널을 다시 읽는다(`cmd/theora/console/console.js:2788-2791`). 대화 상세 GET은 상태를 바꾸지 않는 읽기다(`docs/core/design/20-design-chat.md:146`의 같은 원칙). 다만 **그리기가 곧 보였다는 뜻은 아니다.** 숨긴 탭에서 표 변경에 따른 패널 읽기는 쉬지만(`cmd/theora/console/console.js:2666`), 숨긴 채 시작한 페이지도 첫 base에서 화면을 그린다(`cmd/theora/console/console.js:2732-2738`, `docs/core/design/18-console.md:54`). 또 대화 그리기의 유효성 검사는 화면·주소·serial만 본다(`cmd/theora/console/console.js:1167`). 그래서 숨기기 전에 시작한 상세 GET도 응답 뒤 그대로 그려진다(`cmd/theora/console/design.js:291-301`). 읽음 저장은 그리기와 별도로 가시성과 현재 대화를 확인해야 한다.
- 1-8. DESIGN이 이 동작을 적지 않는다. 다음 곳에 내용이 없다.
  - §5 schema 블록(`docs/core/design/05-storage.md:116-139`)과 §5.1 보충 표(`docs/core/design/05-storage.md:170-178`)
  - §20.1 완료 턴 정의(`docs/core/design/20-design-chat.md:7`)
  - §20.9 목록 배지(`docs/core/design/20-design-chat.md:152`)
  - §20.10 경로 표(`docs/core/design/20-design-chat.md:176-177`)
  - §18.11 대화 쓰기 경로 행(`docs/core/design/18-console.md:298`)
- 1-9. UI 기준은 뱃지를 정해진 상태 바탕과 글자 토큰으로만 칠하게 한다(`docs/core/ui-design-standard.md:72-81`). 상태는 점과 라벨로 함께 보이고, 색만 다른 상태는 금지다(`docs/core/uiux-principles.md:185`, `docs/core/uiux-principles.md:188`). 그래서 숫자만 있는 배지나 새 accent 바탕 배지는 기준에 맞지 않는다. 바탕은 기존 상태 바탕으로 하고, 배지에 라벨을 붙여야 한다.

## 2. 저장: 턴별 미읽음 표시

- `design_turns.unread INTEGER NOT NULL DEFAULT 0`을 schema.sql 정의와 open 열 보충 목록에 함께 둔다. 열을 추가할 때 기존 행은 기본값 0, 곧 읽음이 된다. 그래서 착륙 직후 옛 대화에 배지가 쏟아지지 않고 별도 백필도 없다. 동시 open의 중복 열 오류는 다른 보충 열과 같이 성공으로 본다.
- open의 설계 필드 보충 transaction(`fillDesignFields`)에서 `CREATE TRIGGER IF NOT EXISTS design_turn_unread`를 만든다. 정의는 `AFTER UPDATE OF answer,notice,error ON design_turns`이고, 조건은 셋이다.
  - 이전 행이 미완료다(`COALESCE(OLD.answer,'')='' AND OLD.notice='' AND OLD.error=''`).
  - 새 행이 완료다(`COALESCE(NEW.answer,'')<>'' OR NEW.notice<>'' OR NEW.error<>''`).
  - `NEW.delivery<>'steered'`다.

  셋이 모두 맞으면 `UPDATE design_turns SET unread=1 WHERE id=NEW.id`를 한다. 완료 writer가 여러 곳이라(1-3) 판정을 DB 한 곳에 둔다. 트리거는 DB에 있으므로 재빌드 중인 옛 엔진 바이너리가 쓴 완료도 같은 규칙으로 표시된다. 이미 완료된 턴의 후속 갱신(정지 뒤 run 메타 기록 등)은 이전 행이 완료라 다시 표시하지 않는다.
- 셈 규칙: `unread=1`인 턴 중 `error=''`이면 정상 답, `error<>''`이면 오류다. 정지(`DesignTurnStopped`)·재시작으로 끊긴 실패도 오류로 센다. 안내만 붙은 턴, 리뷰·수정·압축처럼 사용자가 직접 보내지 않은 턴도 정상 답으로 센다. 미완료·대기·취소·steered 턴은 세지 않는다.
- `DesignChat`에 `UnreadAnswers`·`UnreadErrors`를 더한다. 목록 조회 열은 대화의 `kind<>'telegram'`일 때만 위 두 수를 세고, Telegram 대화는 늘 0이다. `DesignTurn`에는 `Unread bool`을 더해 원래 플래그를 그대로 읽는다.
- 새 메서드 `MarkDesignTurnsRead(ctx, chat int64, turns []int64) (int64, error)`를 `core/store/design_unread.go`에 둔다. 한 쓰기 transaction에서 대화 존재를 확인하고, 없으면 `sql.ErrNoRows`를 돌려준다. 그다음 `UPDATE design_turns SET unread=0 WHERE chat_id=? AND id IN (...) AND unread=1`을 하고 바뀐 행 수를 돌려준다. 다른 대화의 턴 id는 바꾸지 않는다. 같은 요청을 다시 보내면 0이다. `design_chats.updated_at`은 바꾸지 않는다. 목록 순서가 읽음 때문에 바뀌지 않게 하기 위해서다. `design_chats.go`는 파일 하드 상한(§3.1, 600)에 가까우므로 새 메서드를 새 파일에 둔다.

## 3. HTTP

- `GET /api/design` 목록 행에 `unread_answers`·`unread_errors`(정수)를 더한다. `GET /api/design/<chat>` 턴 행에는 `unread`(bool)를 더한다. 두 GET 모두 읽음 상태를 바꾸지 않는다.
- `POST /design/read` 본문은 `{chat, turns}`다. 기존 대화 쓰기와 같은 same-origin·Sec-Fetch-Site·64 KiB·미지 필드 거부 경계를 쓴다.
  - chat이 양수가 아니거나, turns가 비었거나, 양수가 아닌 id가 있으면 400이다.
  - 없는 대화는 404다.
  - 성공하면 `{chat, read}`를 돌려준다. read는 실제로 읽음으로 바뀐 턴 수다.
  - 엔진을 깨우지 않는다. store 커밋 알림이 `design_turns` 변경을 콘솔에 전달한다.

## 4. 화면

- `chatBadge`는 기존 배지 뒤에 개수 배지를 붙인다. 정상 답은 `<span class="badge open">새 답 N</span>`(열림 바탕·점·라벨), 오류는 `<span class="badge blocked">새 오류 N</span>`이다. 0이면 그리지 않는다. 라벨이 있으므로 색만으로 구별하지 않는다(1-9). 기존 `.badge.open`·`.badge.blocked` 토큰을 쓰고 새 색 토큰은 만들지 않는다.
- 지금 열린 대화(`id`)의 목록 항목에는 개수 배지를 그리지 않는다. 목록과 상세를 함께 읽어서, 읽음 저장 전 잠깐 배지가 깜빡이는 것을 막는다.
- **읽음 요청 조건.** `draw`가 상세를 그린 뒤 `unread===true`인 턴 id를 모은다. 요청을 보내기 바로 직전에 아래 조건을 동기적으로 모두 확인하고, 하나라도 거짓이면 보내지 않는다.
  - 탭이 보인다(`!document.hidden`).
  - 그리기 유효성 검사 `valid()`가 참이다(화면·주소·serial이 그대로다).
  - 그린 대화가 지금 대화다(`chatID===id`이고 상세의 chat id가 `id`다).
  - 모은 id가 하나 이상이다.

  조건이 맞으면 `POST /design/read`를 한 번 보낸다. 같은 id 묶음의 요청이 진행 중이면 다시 보내지 않는다. 읽음 저장 뒤 커밋 알림으로 다시 그리면 미읽음 턴이 없으므로 요청이 이어지지 않는다(되풀이 없음).
- 기존 그리기 생략에 기대지 않는다. 숨긴 채 시작한 페이지의 첫 base 그리기(1-7)와 숨기기 전에 시작한 상세 GET 응답 뒤의 그리기(1-7)는 숨긴 상태에서도 화면을 그린다. 위 가시성 확인이 이 두 경우의 요청을 막는다.
- 열어 둔 대화에 새 답이 오면, 변경 알림으로 다시 그릴 때 같은 경로로 바로 읽음이 된다. 탭이 다시 보이면 기존 visibilitychange 처리가 base 읽기로 대화 화면을 다시 그리고(`console.js:2788-2791`·`console.js:2680`), 그 그리기에서 조건이 맞으므로 그때 읽음이 된다. 새 visibilitychange 처리기는 더하지 않는다.
- 읽음 요청이 실패해도 오류 토스트를 띄우지 않는다. 배지가 남아 있는 것이 실패의 표시다. 다음 그리기에서 다시 보낸다.

## 5. 실패·경합

- 두 브라우저가 같은 대화를 열면 둘 다 읽음을 보낼 수 있다. 조건부 UPDATE이므로 두 번째 요청은 read 0이고 결과는 같다.
- 읽음 요청과 새 턴 완료가 겹칠 수 있다. 요청은 그린 턴 id만 담으므로 아직 그리지 않은 새 턴은 미읽음으로 남는다. 열린 대화라면 다음 그리기에서 읽음이 된다.
- 상세 GET 대기 중 탭을 숨기면, 응답 뒤 그리기는 끝나도 요청 직전 가시성 확인에서 멈춘다. 대기 중 다른 대화로 옮기면 `valid()`가 거짓이 되어 이전 대화의 요청을 보내지 않는다.
- 요청을 보낸 뒤 탭을 숨기는 경우는 막지 않는다. 요청 시점에 보인 상태로 그려진 턴이기 때문이다.
- 대화 삭제는 턴과 함께 표시도 지운다. 압축·초기화는 `unread`를 바꾸지 않는다.

## 6. 하지 않는 것

- 6-1. 스크롤로 그 답까지 내려가야 읽음으로 보는 정밀 판정. 결정에 따라 대화 열기만 기준으로 한다. 창 초점(focus) 여부도 보지 않고 탭 가시성만 본다.
- 6-2. 사이드바 `대화` 메뉴나 브라우저 탭 제목의 전체 미읽음 합계, 소리·알림 표시.
- 6-3. Telegram 대화의 콘솔 개수 표시. Telegram 송신 성공 여부와 읽음을 잇지도 않는다.
- 6-4. 기존 `오류` 배지(마지막 턴 실패)의 동작 변경.
- 6-5. 착륙 전에 끝난 턴의 미읽음 백필.
- 6-6. 읽음 요청 실패의 별도 재시도 타이머나 오류 토스트.
- 6-7. 숨긴 탭의 첫 base 그리기나 대화 그리기 유효성 검사 자체의 변경. 읽음 요청만 따로 가시성을 본다.

## 7. Task

1. **`unread-store` — 완료 턴의 미읽음을 DB에 기록한다** (약 150줄) — 설계 §2·§5. 부족한 것: 1-2, 1-3, 1-4, 1-8(§5·§5.1·§20.1). 완료 조건 테스트: `TestDesignUnread`(core/store)가 아래를 단언한다. 변경 허용 경로: core/store/schema.sql, core/store/seq.go, core/store/design_fields.go, core/store/design_chats.go, core/store/design_unread.go, core/store/design_unread_test.go, docs/core/TESTS.md, docs/core/design/05-storage.md, docs/core/design/20-design-chat.md. touches: core/store/schema.sql, core/store/seq.go, core/store/design_fields.go, core/store/design_chats.go, core/store/design_unread.go, docs/core/design/05-storage.md, docs/core/design/20-design-chat.md. deps: 없음.
   - 일반 대화에서 `AnswerDesignTurn` 2회와 `FailDesignTurn` 1회 뒤 `DesignChats`가 (2,1)을 주고 해당 턴의 `Unread`가 true다.
   - 미완료 턴과 steered로 끝난 턴은 세지 않는다.
   - 정상 답 두 개를 `MarkDesignTurnsRead`로 표시하면 (0,1)이고 반환값은 2다. 같은 요청을 다시 보내면 0이다.
   - 오류까지 표시하면 (0,0)이고, 그 뒤 새 답 하나가 오면 (1,0)이다.
   - 다른 대화 id로 이 대화의 턴을 넘기면 0이고 값이 바뀌지 않는다. 없는 대화는 `sql.ErrNoRows`다.
   - Store를 닫았다 다시 열어도 (1,0)이 유지된다.
   - 같은 방식으로 답한 Telegram 대화는 (0,0)이다.
   - 트리거와 `unread` 열을 지운 DB를 다시 open하면, 그 전에 완료된 턴은 0으로 시작하고 open 뒤 완료된 턴만 1로 센다.
   - 표시 동작이 없으면 개수가 0이 되어 실패하고, 제외 조건이 없으면 steered·Telegram 줄이 실패한다.

   brief — 왜: 완료 writer가 여러 곳이고 answered_at도 비는 경로가 있어, writer별 표시나 시각 비교로는 미읽음을 빠짐없이 셀 수 없다. 무엇을: 턴별 `unread` 열, 완료 전이 트리거, 목록 개수 열, 읽음 표시 메서드, 바뀐 §5·§5.1·§20.1. 어떻게: 기존 `ensureDisplayColumns` 열 보충과 `fillDesignFields` transaction에 열·트리거를 더하고, `designChatColumns`의 대화별 부분 조회 방식으로 두 수를 센다. 새 표는 만들지 않는다.

2. **`unread-console` — 대화 목록에 안 읽은 답·오류 수를 보인다** (약 230줄) — 설계 §3·§4·§5. 부족한 것: 1-1, 1-5, 1-6, 1-7, 1-8(§18.11·§20.9·§20.10), 1-9. 완료 조건 테스트: `TestConsoleDesignUnread`(cmd/theora)가 Go HTTP 검사와 `console_unread_test.mjs` Node DOM 검사를 아래처럼 단언한다. 변경 허용 경로: cmd/theora/console_design.go, cmd/theora/console_write.go, cmd/theora/console/design.js, cmd/theora/console/console.css, cmd/theora/console_unread_contract_test.go, cmd/theora/console_unread_test.mjs, docs/core/TESTS.md, docs/core/design/18-console.md, docs/core/design/20-design-chat.md. touches: cmd/theora/console_design.go, cmd/theora/console_write.go, cmd/theora/console/design.js, docs/core/design/18-console.md, docs/core/design/20-design-chat.md. deps: unread-store.
   - Go HTTP 검사:
     - `/api/design`이 일반 대화의 `unread_answers`·`unread_errors`를 주고, Telegram 대화는 0을 준다.
     - 상세 GET 뒤에도 개수가 그대로다(GET은 상태를 바꾸지 않음). 상세 턴의 `unread`가 true다.
     - `POST /design/read`는 200 `{chat, read:n}`을 주고 목록 개수가 0이 된다. 같은 요청을 다시 보내면 read 0이다.
     - 미지 필드, chat 0, 빈 turns, 음수 id는 400이고 없는 대화는 404다. 다른 대화의 턴 id는 그 대화 개수를 바꾸지 않는다.
   - DOM 검사(기존 Node fixture의 `document.hidden`·`visibilitychange` 조작을 쓴다):
     - 열리지 않은 대화 항목에 `새 답 3`(`badge open`)과 `새 오류 1`(`badge blocked`)이 보인다. 개수가 0인 대화와 지금 열린 대화에는 개수 배지가 없다.
     - 보이는 탭에서 열린 대화를 그린 뒤 `/design/read`가 `{chat:7, turns:[미읽음 id들]}`로 한 번 호출된다. 미읽음이 없는 상세로 다시 그리면 추가 호출이 없다.
     - `document.hidden=true`로 시작한 페이지의 첫 base 그리기는 대화를 그리지만 `/design/read`를 호출하지 않는다. 이어서 `document.hidden=false`와 `visibilitychange`를 보내 다시 그리면 그때 한 번 호출된다.
     - 보이는 탭에서 상세 GET 응답을 붙잡아 둔 채 `document.hidden=true`로 바꾸고 응답을 풀면, 그리기는 끝나도 호출이 없다. 다시 보이게 하면 한 번 호출된다.
     - 상세 GET 대기 중 다른 대화로 주소를 바꾸면 이전 대화 id의 읽음 요청이 없다.
     - 읽음 요청이 500이면 실패 콜백(`fail`)이 호출되지 않고, 다음 그리기에서 다시 요청한다.
     - 가시성 확인이 없으면 숨김 두 줄이 실패한다.

   brief — 왜: 저장된 미읽음을 사람이 볼 수 있게 하고, 보이는 탭에서 대화를 열면 읽음이 되게 해야 결과가 성립한다. 기존 그리기는 숨긴 탭에서도 실행되므로 그리기만으로는 '보았다'를 판정할 수 없다. 무엇을: 목록·상세 API 필드, `POST /design/read`, 목록의 라벨 있는 개수 배지, 요청 직전 가시성·현재 대화를 확인하는 자동 읽음 요청, 바뀐 §18.11·§20.9·§20.10. 어떻게: 기존 `designChatRow`·`designTurnRow`와 대화 쓰기 디스패치에 경로를 더하고, `chatBadge`와 기존 `.badge.open`·`.badge.blocked` 토큰을 쓴다. 다시 그리기와 복귀 시 다시 그리기는 기존 tables 변경·visibilitychange base 읽기 경로에 맡긴다.
