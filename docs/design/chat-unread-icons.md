# 대화 목록 상태를 아이콘과 숫자로 한다 (chat-unread-icons)

대화 목록의 각 행은 제목 옆에 상태 아이콘 하나와 안 읽은 수 숫자 배지만 보이고, 좌측 패널·아래 탐색 줄의 `대화`에는 어느 화면에서든 모든 프로젝트 대화의 안 읽은 수가 숫자로 바로 붙는다.

## 0. 결과

**원래 요청.** 대화 목록 제목에 `답하는 중`·`오류`를 글자 라벨로 달지 말고 아이콘 하나로 처리한다. 답하는 중은 돌아가는 아이콘, 오류는 느낌표가 든 삼각형이다. 안 읽은 메시지가 있으면 배지에 숫자로 표시하고 시각은 보이지 않는다. Theora 좌측 패널의 `대화`에도 새 답이 있으면 숫자 배지를 붙인다.

**사람이 정한 것.**
- 숫자는 안 읽은 정상 답과 오류를 합친 수 하나다(목록과 사이드바 모두).
- 사이드바 숫자는 펼친 패널, 접힌 패널, 좁은 화면의 아래 탐색 줄 모두에 붙는다.
- Telegram 대화의 `Telegram` 글자 배지는 그대로 둔다.
- 이 Goal은 G-315 `console-all-projects/any-project-design-inbox`(대화 목록을 모든 프로젝트로 넓힘)가 끝난 뒤 시작하고, 숫자는 콘솔이 읽을 수 있는 모든 프로젝트의 대화를 센다. 그래서 목록에 보이는 대화와 숫자의 범위가 같다.

**관찰할 수 있는 결과.**
1. 대화 목록 행은 제목 → (Telegram이면 `Telegram` 배지) → 상태 아이콘 → 숫자 배지 순서다. 응답 중이면 회전하는 `spinner` 아이콘(접근 이름 `답하는 중`), 응답 중이 아니고 마지막 턴이 오류이면 느낌표가 든 삼각형 아이콘(접근 이름 `오류`)이 붙는다. 둘 다 아니면 아이콘이 없다. `답하는 중`·`오류`·`새 답 N`·`새 오류 N` 글자 배지는 없다.
2. 지금 열려 있지 않은 대화에 안 읽은 턴이 있으면 `unread_answers+unread_errors` 숫자만 든 배지(접근 이름 `읽지 않은 답 N개`)가 붙는다. 0이거나 지금 열린 대화이면 그리지 않는다. "열린 대화"는 (프로젝트, 대화 id) 쌍으로 판정한다. 다른 프로젝트에 같은 번호의 대화가 있어도 그 대화의 숫자는 남는다.
3. 목록 행에 갱신 시각이 없다.
4. 좌측 패널(펼침·접힘)과 아래 탐색 줄의 `대화` 링크 아이콘 오른쪽 위에 숫자 배지가 붙는다. 값은 읽을 수 있는 모든 프로젝트 대화의 안 읽은 수 합에서 지금 대화 화면에 열린 (프로젝트, 대화)의 수를 뺀 값이다. 화면을 옮기지 않아도, 어느 프로젝트에서든 새 답·오류가 저장되거나 읽음이 되면 바로 바뀐다. 0이면 숨는다. 링크의 접근 이름은 `대화 · 읽지 않은 답 N개`다.
5. `prefers-reduced-motion: reduce`에서는 회전 아이콘이 멈춘 모양이다.

**확인 방법.**
- 리뷰 전 필수 — 소유자: implementer, 환경: attempt worktree의 candidate gate, 증거: 엔진이 기록한 candidate gate 결과.
  - `TestDesignUnread`(`core/store`): 대화별 안 읽은 수 조회가 정상 답+오류 합을 대화별로 주고 Telegram·steered·0인 대화는 빼며 읽음 뒤 줄어든다. `unread` 열이 없는 DB는 읽기 연결 열기에서 `ErrReadSchemaUnsupported`다.
  - `TestConsoleDesignUnread`(`cmd/theora`): 두 임시 프로젝트에서 각 출처의 화면 base와 `/api/snapshot`이 그 프로젝트의 `design_unread`를 싣고 읽음 뒤 비며, 실제 `console.js`·`design.js`·`index.html` fixture에서 결과 1-4를 단언한다(같은 번호 대화가 두 프로젝트에 있는 경우 포함).
- 착륙 뒤 운영 관찰 — 소유자: 운영 세션, 환경: [REVIEW-PROTOCOL §8](../core/REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자)의 headless Chromium/Edge 1440×900·1024×768·390×844 × 라이트·다크, 증거: `.theora/evidence/chat-unread-icons/`의 캡처와 확인·미확인 항목. 대화 목록 행(아이콘·숫자 한 줄), 펼친·접힌 사이드바와 아래 탐색 줄의 숫자 위치·대비를 [UI 디자인 표준](../core/ui-design-standard.md) §9와 [UI/UX 원칙](../core/uiux-principles.md) '검수할 때'로 본다. 프로젝트 두 개를 등록한 콘솔에서 다른 프로젝트 대화의 새 답이 설정 화면에 있는 동안 숫자에 더해지는지 본다.

## 1. 부족한 것

1-1. 목록 상태가 글자 배지다. `chatBadge`가 `답하는 중`·`오류`를 `badge running/blocked` 라벨로 그린다(`cmd/theora/console/design.js:33-35`, `:39`).
1-2. 안 읽은 수가 `새 답 N`·`새 오류 N` 두 글자 배지 묶음이다(`cmd/theora/console/design.js:38`, 스타일 `cmd/theora/console/console.css:741`).
1-3. 목록 행에 갱신 시각 `<small>${V.timeTag(c.updated_at)}</small>`이 있다(`cmd/theora/console/design.js:43`, `cmd/theora/console/console.css:742`).
1-4. 느낌표가 든 삼각형 아이콘이 없다. `alert`는 원 도형이다(`cmd/theora/console/views.js:157`). 아이콘 표는 35개다(`docs/core/ui-design-standard.md:360-405`).
1-5. 좌측 패널·아래 탐색 줄의 `대화` 링크에 숫자 자리가 없다(`cmd/theora/console/index.html:22`, `:70`).
1-6. 대화 화면 밖에서 안 읽은 수를 알 경로가 없다. 목록 GET은 대화 그리기 안에서만 읽고(`cmd/theora/console/design.js:366`), 패널 다시 읽기는 `screen==='design'`일 때만 대화를 읽는다(`cmd/theora/console/console.js:3235`). 화면 base의 현재 출처 필드(`cmd/theora/screen_rows.go:275`)와 외부 출처 필드(`cmd/theora/screen_rows.go:249-255`) 어디에도 없다.
1-7. store는 대화 목록 질의의 대화별 하위 질의로만 수를 센다(`core/store/design_chats.go:428-429`). 화면 base가 쓸 집계 조회가 없다.
1-8. 접힌 사이드바는 링크 안 아이콘 아닌 span을 모두 숨긴다(`cmd/theora/console/console.css:484`). 그대로 두면 숫자도 사라진다.
1-9. 문서가 옛 모양을 적는다. DESIGN §20.9가 `새 답 N`·`새 오류 N` 배지를 적고(`docs/core/design/20-design-chat.md:160`), §20.1은 목록 질의만 적는다(`docs/core/design/20-design-chat.md:7`). §18.3 base 표와 §18.11 `/api/snapshot` 필드 목록에 수가 없다(`docs/core/design/18-console.md:44`, `:283`). TESTS.md의 계약 문장도 옛 모양이다(`docs/core/TESTS.md:191`, `:283`).
1-10. 기존 DOM 테스트가 옛 글자 배지를 단언한다(`cmd/theora/console_unread_test.mjs:87-95`).
1-11. 브라우저는 외부 출처를 보드·프로젝트·완료 화면과 열린 상세에서만 구독한다(`cmd/theora/console/console.js:3326-3335`, DESIGN `docs/core/design/18-console.md:52`). 대화·설정 화면에서는 다른 프로젝트의 새 답이 오지 않는다.
1-12. 열린 대화를 대화 번호로만 가린다(`cmd/theora/console/design.js:38`의 `c.id===open`). 대화 번호는 프로젝트 DB마다 따로 매겨지므로, 모든 프로젝트를 한 목록·합계에 담으면 다른 프로젝트의 같은 번호 대화를 잘못 가린다.
1-13. 외부 출처 읽기 연결(`store.OpenReadOnly`, `cmd/theora/console_projects.go:125-131`)은 스키마를 보충하지 않고, 열 검사는 Goal·Task·run·event 열만 본다(`core/store/read.go:47-54`, DESIGN `docs/core/design/05-storage.md:196`). `design_turns.unread` 열이 없는 옛 DB를 집계하면 그 출처 읽기가 실패하고, 출처 읽기 실패는 그 연결의 모든 출처 feed를 닫는다(`cmd/theora/screen_rows.go:186-191`).

다시 쓸 것(관찰):
- 받은편지함 숫자 모양 `#inbox-count`(`cmd/theora/console/console.css:229`)와 그 갱신(`cmd/theora/console/console.js:975`)이 있다.
- `spinner` 아이콘(`cmd/theora/console/views.js:172`)과 `log-spin` 회전(`cmd/theora/console/console.css:379`)이 있다.
- 움직임 줄이기 전역 규칙(`cmd/theora/console/console.css:931`)과 단독 아이콘 색 `--running-icon`·`--blocked-icon`(`cmd/theora/console/console.css:17`, `:37`)이 있다.
- `rows` delta는 목록 키가 아닌 필드를 통째로 교체해 보낸다(`cmd/theora/screen_rows.go:304-321`). 브라우저는 출처별 화면 값을 `sourceViews`에 두고 `rows`를 합친 뒤 `paintPush`를 부른다(`cmd/theora/console/console.js:3298-3305`).
- 등록 목록을 읽을 때 열 검사에 실패한 DB는 오류 출처가 되고(`cmd/theora/console_projects.go:61-70`) 구독 대상에서 빠진다(`cmd/theora/console_events.go:170-172`).
- G-315 `any-project-design-inbox`의 등록 spec은 대화 목록이 두 프로젝트의 대화를 출처와 함께 주고 대화를 그 출처에서 열게 한다(`docs/design/console-all-projects.md:30`, `:222-229`). 안 읽은 수 합계, 외부 출처 구독 범위, 열린 대화 제외 규칙은 그 spec에 없다. 이 Goal이 그 셋을 맡는다.

## 2. 안 읽은 수의 흐름

1. **store.** `core/store/design_unread.go`에 `DesignUnreadByChat(ctx) (map[int64]int64, error)`를 둔다. 질의는 `design_turns`의 `unread=1` 턴을 `design_chats.kind<>'telegram'`인 대화별로 센 `GROUP BY chat_id`이며, 0인 대화는 결과에 없다. 목록의 `unread_answers+unread_errors`와 같은 조건이라 두 값이 어긋나지 않는다. 표시·읽음 규칙(트리거, `MarkDesignTurnsRead`)은 그대로다.
2. **읽기 열 검사.** `checkReadSchema`(`core/store/read.go`)가 집계가 읽는 `design_chats.kind`와 `design_turns`의 `chat_id`·`unread`를 함께 검사한다. 이 열이 없는 옛 DB는 지금 규칙대로 등록 목록에서 오류 출처가 되어 구독되지 않는다. 그 DB를 쓰기 연결로 한 번 열면(`store.Open`의 열 보충, `core/store/seq.go:48`) 다시 읽힌다. 화면 feed가 출처 하나의 열 부족 때문에 닫히지 않는다.
3. **화면 base.** 모든 출처의 base·행(`screenSource.snapshot`의 현재 출처와 외부 출처 두 갈래 모두)에 그 출처 읽기 연결로 조회한 `design_unread`(키는 대화 id 문자열, 값은 수, 없으면 `{}`이며 null이 아님)를 싣는다. `/api/snapshot`(시작 프로젝트)도 같은 필드를 싣는다. 턴 완료·읽음은 그 프로젝트 DB의 `design_turns` 커밋이므로, 그 출처 읽기가 다시 돌면 값이 바뀐 경우에만 기존 스칼라 교체 규칙으로 `rows` delta가 간다. 새 GET이나 polling은 없다.
4. **구독 범위.** 탭이 보이는 동안 브라우저는 화면과 무관하게 오류가 아닌 모든 외부 출처를 구독한다(`syncPolling`의 출처 집합). 숨긴 탭에서 외부 구독을 닫고 복귀 때 다시 여는 규칙은 그대로이며, 복귀 base가 숫자를 채운다. `any-project-design-inbox`가 이미 같은 범위로 구독하게 했으면 그 구독을 그대로 쓴다.
5. **브라우저 합.** `console.js`가 `sourceViews`의 모든 출처 `design_unread` 값을 더한다. 대화 화면에 대화가 열려 있으면 그 (출처, 대화 id)의 값만 뺀다. 열린 대화의 출처는 `any-project-design-inbox`가 대화 화면에 정한 열린 대화의 출처를 그대로 쓰며, 이 Task는 새 주소 형식을 만들지 않는다. 열어 둔 대화에 답이 오면 읽음 저장 전에 숫자가 깜빡이면 안 되기 때문이다(§20.9의 목록 규칙과 같은 이유). 칠하기는 `paintPush`와 주소가 바뀌는 탐색에서 한다. 오류 출처는 합에 들어가지 않는다.

## 3. 화면

1. **목록 행**(`design.js`의 `chatBadge`·`chatList`).
   - 갱신 시각 `<small>`과 `.design-chat-badges` 묶음을 없앤다.
   - 상태는 아이콘 하나다. pending이면 `V.icons.spinner`, 아니고 error이면 새 `V.icons.triangle`이다. `role="img"`·`aria-label`·`title`을 `답하는 중`/`오류`로 단 span에 넣는다. 우선순위는 지금 tone 판정(`pending` 먼저)과 같다.
   - 숫자 배지는 그 행의 (출처, id)가 열린 대화가 아니고 합이 0보다 클 때만 그린다. `role="img"`, `aria-label="읽지 않은 답 N개"`이며 보이는 글자는 숫자뿐이다.
   - Telegram 배지와 `any-project-design-inbox`가 붙인 프로젝트 이름은 그대로다.
2. **사이드바·아래 탐색 줄**(`index.html`, `console.js`, `console.css`).
   - `#sidebar nav a[href="/design"]`와 `#bottom-tabs a[href="/design"]` 안에 `aria-hidden="true"` 숫자 span을 하나씩 둔다. 같은 함수가 두 곳의 글자·`hidden`과 링크 `aria-label`(N>0이면 `대화 · 읽지 않은 답 N개`, 0이면 제거)을 맞춘다.
   - 아래 탐색 줄이 편집 중 `⋯` 메뉴로 옮겨 가도 같은 노드이므로 따로 다루지 않는다.
3. **모양**([UI 디자인 표준](../core/ui-design-standard.md)).
   - 숫자 배지는 `#inbox-count`와 같은 모양이다(높이 16, 최소 폭 12, 좌우 2, `--r-sm` 4, `--bg-active`, 11/600, tabular-nums). 목록 행에서는 흐름 안에 두고, 내비 링크에서는 아이콘 오른쪽 위에 겹친다.
   - 접힌 사이드바 숨김 규칙(`console.css:484`)은 숫자 span을 제외한다.
   - 상태 아이콘은 16, 회전은 `--running-icon`, 삼각형은 `--blocked-icon` 단독 아이콘 색이다. 회전은 기존 `log-spin`을 쓰고 움직임 줄이기 전역 규칙으로 멈춘다.
   - 모양과 접근 이름이 함께 상태를 나타내므로 색만으로 구별하지 않는다([UI/UX 원칙](../core/uiux-principles.md) 12).
4. **아이콘.** `V.icons.triangle`은 Lucide `triangle-alert` 도형이다. 표준 §7 표에 `triangle | 오류 | 대화 목록의 마지막 턴 오류 표시`를 더하고 개수를 36으로 고친다.

## 4. 바꿀 문서

- DESIGN §5.2의 `OpenReadOnly` 문단(`docs/core/design/05-storage.md:196`): 열 검사 대상에 설계 대화 안 읽은 수 열을 더한다.
- DESIGN §18.3(`docs/core/design/18-console.md:44`, `:52`): base 표에 모든 출처의 `design_unread`를 더하고, 외부 출처 구독을 "보이는 탭에서 오류 아닌 모든 출처"로 고쳐 쓴다.
- DESIGN §18.11 `/api/snapshot` 필드 목록(`docs/core/design/18-console.md:283`).
- DESIGN §20.1(`docs/core/design/20-design-chat.md:7`): 목록 질의와 같은 조건의 대화별 집계 `DesignUnreadByChat`를 적는다.
- DESIGN §20.9(`docs/core/design/20-design-chat.md:160`): 목록 행의 아이콘·숫자·시각 없음, 사이드바·아래 탐색 숫자, (출처, id) 기준 열린 대화 제외 규칙으로 고쳐 쓴다.
- UI 디자인 표준 §5.3(숫자 배지 모양)과 §7(아이콘 표·개수).
- TESTS.md의 `DesignUnread`·`ConsoleDesignUnread` 계약 문장.

## 5. 실패와 경계

1. 외부 출처 하나가 열 검사에 실패하면 그 출처만 오류 출처로 빠지고 합에서 빠진다. 다른 출처의 숫자는 계속 바뀐다.
2. 출처 읽기가 일시 실패하면 지금처럼 연결을 닫고 EventSource가 새 base로 다시 받는다. 숫자는 새 base로 다시 맞춰진다.
3. 숨긴 탭에서는 외부 출처 구독이 닫혀 있으므로 그 사이 숫자는 갱신되지 않고, 복귀 base가 맞춘다.

## 6. 하지 않는 것

1. Telegram 대화의 `Telegram` 배지는 바꾸지 않는다(사람의 결정).
2. 읽음 판정·`/design/read`·트리거는 바꾸지 않는다.
3. 오류 아이콘은 마지막 턴 기준이다. 지나간 오류는 숫자에만 들어간다(사람이 합친 수를 고른 이유).
4. `design_turns.unread` 색인은 만들지 않는다. 이 집계의 비용을 잰 근거가 없다.
5. 대화 안의 시각·머리, 받은편지함 종 숫자, 다른 내비 항목의 숫자는 바꾸지 않는다.
6. 대화 목록을 모든 프로젝트로 넓히는 일, 대화 주소에 출처를 싣는 형식, 다른 프로젝트 대화의 열기·쓰기는 `any-project-design-inbox`의 범위다. 이 Task는 그 결과를 읽기만 한다.
7. 오류 출처(열 검사 실패·DB 없음)의 대화를 세거나 그 DB의 열을 읽기 연결에서 보충하지 않는다.

## 7. Task

1. **`unread-icons` — 대화 상태 아이콘과 안 읽은 수 배지를 그린다** (약 290줄) — §2, §3, §4, §5. 부족한 것: 1-1, 1-2, 1-3, 1-4, 1-5, 1-6, 1-7, 1-8, 1-9, 1-10, 1-11, 1-12, 1-13. 완료 조건 테스트:
   - `TestDesignUnread`(`core/store/design_unread_test.go`)에 표 줄을 더한다. 2답+1오류 대화는 `DesignUnreadByChat`에서 3이고, Telegram·steered·미완료만 있는 대화와 0인 대화는 키가 없으며, `MarkDesignTurnsRead` 뒤 값이 줄거나 키가 사라진다. `design_turns.unread` 열을 지운 DB는 `OpenReadOnly`가 `ErrReadSchemaUnsupported`를 돌려준다.
   - `TestConsoleDesignUnread`(`cmd/theora/console_unread_contract_test.go`)에 하위 테스트를 더한다. 두 임시 프로젝트 A(시작)·B에 각각 안 읽은 대화와 Telegram 대화가 있을 때, A·B 출처 화면 base의 `design_unread`가 각 프로젝트의 `{"<chat>":2}`이고 A의 `/api/snapshot`도 같은 값을 싣는다. B에서 `/design/read`(B 출처) 뒤 B base만 `{}`가 된다.
   - 같은 테스트의 `ReadDOM`(`cmd/theora/console_unread_test.mjs`)은 실제 `console.js`·`design.js`·`index.html`로 다음을 단언한다.
     - 응답 중인 행에는 `spinner` 아이콘(접근 이름 `답하는 중`)이, 오류 행에는 `triangle` 아이콘(`오류`)이 붙는다.
     - 어떤 행에도 `답하는 중`·`오류`·`새 답`·`새 오류` 글자 배지와 시각 요소가 없다.
     - 열지 않은 대화의 숫자 배지는 합 하나(`읽지 않은 답 N개`)다. 열린 대화와 0인 대화에는 없고, Telegram 행은 `Telegram` 배지만 있다.
     - A와 B에 같은 번호의 대화가 있을 때 B의 대화를 열면 B 행만 숫자가 없고 A 행의 숫자는 남으며, 사이드바 합에도 A 대화의 수가 들어간다.
     - 사이드바와 아래 탐색 줄의 `대화` 숫자는 모든 출처 합에서 열린 대화를 뺀 값이다. 설정 화면에서도 외부 출처 B가 구독되어 있고, B의 `rows` frame으로 `design_unread`가 바뀌면 이동 없이 갱신된다. `/tasks`로 옮기면 열린 대화도 더해지며, 모든 출처가 `{}`이면 숨고 링크 `aria-label`이 사라진다.
   - 기존 숨김 탭·읽음 단언은 유지한다.

   리뷰 전 필수: 위 두 테스트가 candidate gate(affected 패키지 테스트) 안에서 통과한다.

   변경 허용 경로: `core/store/design_unread.go`, `core/store/design_unread_test.go`, `core/store/read.go`, `cmd/theora/console_snapshot.go`, `cmd/theora/screen_rows.go`, `cmd/theora/console/console.js`, `cmd/theora/console/design.js`, `cmd/theora/console/views.js`, `cmd/theora/console/console.css`, `cmd/theora/console/index.html`, `cmd/theora/console_unread_contract_test.go`, `cmd/theora/console_unread_test.mjs`, `docs/core/design/05-storage.md`, `docs/core/design/18-console.md`, `docs/core/design/20-design-chat.md`, `docs/core/ui-design-standard.md`, `docs/core/TESTS.md`.

   touches: `core/store/design_unread.go`, `core/store/read.go`, `cmd/theora/console_snapshot.go`, `cmd/theora/screen_rows.go`, `cmd/theora/console/console.js`, `cmd/theora/console/design.js`, `cmd/theora/console/views.js`, `cmd/theora/console/console.css`, `cmd/theora/console/index.html`, `docs/core/design/05-storage.md`, `docs/core/design/18-console.md`, `docs/core/design/20-design-chat.md`, `docs/core/ui-design-standard.md`, `docs/core/TESTS.md`.

   deps: `console-all-projects/any-project-design-inbox`.

   brief — 왜: 목록이 상태와 수를 글자 배지 네 종류와 시각으로 보여 한 줄에 들어가지 않는다. 대화 화면 밖에서는 새 답을 알 길이 없고, 모든 프로젝트 목록과 숫자의 범위가 어긋나면 안 된다. 무엇을: 행은 아이콘 하나와 숫자 하나가 되고, 사이드바·아래 탐색의 `대화`는 어느 화면에서든 모든 프로젝트의 안 읽은 수를 보인다. 어떻게: 기존 `unread` 표시를 store 집계 하나로 묶어 모든 출처 화면 base에 싣고, 기존 `rows` 스칼라 교체로 push한다. 보이는 탭은 모든 외부 출처를 구독하고, 브라우저가 `sourceViews`를 더하면서 열린 (출처, 대화)만 뺀다. 모양은 `#inbox-count`, 아이콘은 `spinner`와 새 `triangle`을 쓴다.
