# 대화 목록을 프로젝트 그룹으로 묶는다 (chat-project-groups)

대화 목록이 프로젝트별로 접고 펼 수 있는 그룹으로 나뉜다. 그룹마다 최근 대화 5개가 먼저 보이고 '더 보기'를 누를 때마다 5개씩 늘어나며, 그룹 머리의 +를 누르면 그 프로젝트에서 새 대화가 시작된다.

## 0. 결과

**원래 요청.** 대화 목록의 줄마다 `igor-theora`를 붙이지 말고, 프로젝트별 그룹을 만들어 열고 닫을 수 있게 한다. 그룹마다 날짜는 보이지 않는다. 최근 것만 보이고 나머지는 '더 보기' 안에 둔다(첨부 화면: 맨 위 `새 대화` 버튼 아래로 줄마다 `igor-theora`가 붙은 목록).

**사람이 정한 것.**
- '최근'은 기간이 아니라 개수로 센다. 처음에는 그룹마다 5개를 보이고, '더 보기'를 누를 때마다 5개씩 늘어 10개, 15개가 된다.
- 접고 편 상태는 브라우저에 기억하며, 처음에는 모든 그룹이 펼쳐져 있다.
- 그룹 머리의 + 버튼은 그 프로젝트에서 새 대화를 시작한다. '더 보기' 버튼은 그룹 목록 아래에 하나씩 둔다.
- 지금 연 대화, 답하는 중인 대화, 안 읽은 답·오류가 있는 대화는 5개 밖에 있어도 보인다.
- 맨 위의 `새 대화` 버튼은 없애고, 그룹 머리의 +만 남긴다.
- 대화가 하나도 없는 프로젝트도 그룹으로 보인다. 이때 그룹에는 머리와 +만 있다.
- (앞 턴에 보이고 사람이 받아들인 결과) '더 보기'로 늘린 개수는 기억하지 않아서 새로고침하면 5개로 돌아간다. 그룹은 가장 최근에 활동한 프로젝트부터 놓인다. 상태 아이콘, 안 읽은 수, Telegram 배지는 지금처럼 대화 줄에 남는다.

**관찰할 수 있는 결과.**
1. 대화 목록은 프로젝트 그룹으로 나뉜다. 그룹 머리에는 접기 버튼(chevron과 프로젝트 이름)과 + 아이콘 버튼이 있다. 대화 줄에는 프로젝트 이름도 날짜도 없다. 목록 맨 위에는 `새 대화` 버튼이 없다.
2. 그룹은 대화가 있는 프로젝트부터 가장 최근 대화 순서로 놓인다. 그 뒤에 대화가 없는 프로젝트가 머리와 +만 가진 그룹으로 놓인다. 조회에 실패한 프로젝트는 그룹을 만들지 않고 지금처럼 오류 표시에만 나온다.
3. 그룹 안의 대화는 최근 활동 순서다. 처음에는 앞에서 5개까지만 보인다. 다만 지금 연 대화, 답하는 중인 대화, 안 읽은 답이나 안 읽은 오류가 1개 이상인 대화는 몇 번째에 있든 보인다. 마지막 턴이 오류여도 그 오류를 이미 읽었으면 예외가 아니어서 다른 대화처럼 범위 밖이면 숨는다. 숨은 대화가 있으면 그룹 끝에 `더 보기` 버튼이 있다. 누를 때마다 보이는 범위가 5개씩 늘고, 숨은 대화가 없어지면 버튼이 사라진다.
4. 그룹 머리를 누르면 그 그룹의 대화와 `더 보기`가 사라지고(접힘) 다시 누르면 나타난다. 접힌 상태는 새로고침이나 새 탭에서도 유지된다. 처음에는 모든 그룹이 펼쳐져 있다. '더 보기'로 늘린 개수는 목록 갱신과 대화 이동에는 남고, 새로고침하면 5개로 돌아간다.
5. 그룹 머리의 +를 누르면 그 프로젝트가 골라진 새 대화(`/design?source=<프로젝트>`)가 열린다.

**확인 방법.**
- 리뷰 전 필수: 소유자는 implementer, 환경은 attempt worktree의 candidate gate, 증거는 엔진이 기록한 candidate gate 결과다. 검사는 `TestConsoleNavigation`(`cmd/theora`)이 실행하는 새 시나리오 `console_route_design_groups_test.mjs`다. 실제 `design.js`와 DOM fixture로 결과 1-5를 단언한다(§8 Task의 완료 조건). 같은 명령 `go test ./cmd/theora -run ^TestConsoleNavigation$ -count=1`을 설계자가 현재 main(62ad330c)에서 직접 실행했고 exit 0이었다. 이것은 기존 시나리오의 통과이며 새 시나리오의 증거가 아니다.
- 착륙 뒤 운영 관찰: 소유자는 운영 세션이다. 환경은 [REVIEW-PROTOCOL §8](../core/REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자)의 headless Chromium/Edge 1440×900·1024×768·390×844 × 라이트·다크다. 증거는 `.theora/evidence/chat-project-groups/`에 남기는 캡처와 확인한 항목·확인하지 못한 항목이다. 다음을 [UI 디자인 표준](../core/ui-design-standard.md) §9와 [UI/UX 원칙](../core/uiux-principles.md) '검수할 때'로 본다: 그룹 머리 한 줄(이름 말줄임, + 위치), `더 보기`의 자리, 대화 줄에 프로젝트 이름이 없는지, 좁은 화면 목록 패널에서 머리·`더 보기`·+의 터치 대상. 실제 터치는 확인하지 못한 항목으로 따로 적는다.

## 1. 부족한 것

1-1. 목록이 모든 프로젝트의 대화를 한 줄로 섞고, 줄마다 프로젝트 이름 `<small>`을 붙인다(`cmd/theora/console/design.js.d/00-templates.js:51`, 모양 `cmd/theora/console/console.css.d/38-design.css:21`). 서버는 모든 출처의 대화를 `updated_at` 내림차순으로 합쳐 준다(`cmd/theora/console_design.go:171-179`). DESIGN도 그렇게 적는다(`docs/core/design/20-design-chat.md:158` "수정 시각 내림차순으로 모으고 프로젝트 이름을 함께 보인다").
1-2. 그룹 접기·펴기와 그 기억이 없다. 대화 화면의 localStorage 기억은 초안 칸 `theora.design.draft` 하나뿐이다(`cmd/theora/console/design.js.d/10-compose.js:14`).
1-3. 그룹 안 개수 제한과 `더 보기`가 없다. `chatList`는 받은 대화를 모두 그린다(`cmd/theora/console/design.js.d/00-templates.js:51`).
1-4. 새 대화 버튼은 목록 맨 위 하나뿐이고 프로젝트 없이 `/design`으로 간다(`cmd/theora/console/design.js.d/00-templates.js:51`의 `#design-new`, `cmd/theora/console/design.js.d/16-contents.js:16`의 `navigate(chatPath(0))`).
1-5. 대화가 없는 프로젝트는 목록에 드러나지 않는다. 목록 응답의 `projects`에는 이미 모든 출처의 `id`·`name`·`error`가 담긴다(`cmd/theora/console_design.go:180`, `cmd/theora/console_projects.go:14-23`). 하지만 `chatList`는 이것을 오류 문구에만 쓴다(`cmd/theora/console/design.js.d/00-templates.js:48`).
1-6. 포커스 대체 대상이 없어질 `#design-new`를 가리킨다. 목록 열기(`cmd/theora/console/design.js.d/12-panels.js:116-117`), 전환 실패(`cmd/theora/console/design.js.d/14-draw.js:17-18`), 대화 메뉴·dialog 닫기(`cmd/theora/console/design.js.d/16-contents.js:59-62`)가 그렇다.
1-7. 문서가 지금 모양을 적는다. DESIGN §20.9의 목록 문단(`docs/core/design/20-design-chat.md:158`)과 패널 문단의 "새 대화 선택"(`docs/core/design/20-design-chat.md:160`)이 그렇고, TESTS.md `ConsoleNavigation`의 "설계 목록은 모든 출처 이름을 보이고"(`docs/core/TESTS.md:271`)도 그렇다. UI 디자인 표준 §5.2에는 대화 목록 그룹 머리 모양이 없다(`docs/core/ui-design-standard.md:227-231`).
1-8. 기존 테스트가 `#design-new`에 기댄다. 화면 요소가 있는지 단언하고(`cmd/theora/console_assistant_test.mjs:58`), 새 대화 실패 경로를 그 버튼으로 연다(`cmd/theora/console_restart_test.mjs:129`).

다시 쓸 것(관찰):
- `chatPath(id,source)`는 출처를 붙인 새 대화 주소 `/design?source=<id>`를 만든다(`cmd/theora/console/design.js.d/00-templates.js:26`). 새 대화 작성부의 프로젝트 선택은 그 출처를 기본값으로 잡는다(`cmd/theora/console/design.js.d/14-draw.js:63-69`). 주소의 `source`는 경로 적용에서 대화 출처가 된다(`cmd/theora/console/console.js.d/08-route-apply.js:5`).
- 행의 상태 판단(`pending`, `unread_answers+unread_errors`, 열린 `(source,chat)`)은 `chatBadge`와 `chatList`가 이미 쓴다(`cmd/theora/console/design.js.d/00-templates.js:39-46`, `:51`). 목록 행은 마지막 턴 오류 `error`와 안 읽은 오류 수 `unread_errors`를 따로 받는다(`cmd/theora/console_design.go:74`).
- 목록 칸은 같은 노드에 `put`으로 HTML을 바꾸고 스크롤을 되돌린다(`cmd/theora/console/design.js.d/12-panels.js:26-31`, `cmd/theora/console/design.js.d/16-contents.js:6-15`). 좁은 화면의 선택 표시는 `markPick`이다(`cmd/theora/console/design.js.d/12-panels.js:118-122`).
- 접기 chevron `V.chevron`(`cmd/theora/console/views.js.d/04-icons.js:50`)은 보드 묶음 머리 버튼 모양에서 쓰인다(`cmd/theora/console/views.js.d/16-board.js:6`). 그룹 행 바탕은 `--bg-group`이다(`cmd/theora/console/console.css.d/00-tokens.css:15`).
- `console_route_` 접두 시나리오는 Go 목록을 고치지 않아도 `TestConsoleNavigation`에서 이름순으로 돈다(`cmd/theora/browser_contract_test.go:42-43`, `cmd/theora/contracts_test.go:409-410`).

## 2. 목록 그리기 (`chatList`)

1. **그룹 만들기.** 받은 `chats`를 서버 순서(최근 활동 내림차순)대로 읽고, `c.project`(없으면 `''`)로 묶는다. 그룹 순서는 그 프로젝트의 대화가 처음 나온 순서이고, 이름은 그 대화의 `project_name`이다. 그다음 `projects` 중 `error`가 없고 아직 그룹이 없는 항목을 응답 순서대로 빈 그룹으로 더하며, 이름은 `name`이다. 서버 정렬을 그대로 쓰므로 브라우저는 시각을 비교하지 않는다. 그룹이 하나도 없을 때만 지금의 빈 안내를 쓴다. partial이면 `불러온 대화가 없습니다.`이고, 아니면 `아직 대화가 없습니다.`이다.
2. **머리.** 그룹마다 `div.design-group-head` 하나를 둔다.
   - 접기 버튼(`data-chat-group="<프로젝트>"`, `aria-expanded`): `V.chevron(접힘)` + 프로젝트 이름(`data-user`, 넘치면 말줄임하고 `title`로 전체를 보인다).
   - + 아이콘 버튼(`data-chat-new="<프로젝트>"`, `V.icons.plus`): `aria-label`과 `data-tip`은 `<프로젝트 이름> 새 대화`다.
3. **행.** 지금 행에서 프로젝트 이름 `<small>`만 뺀다. 순서는 제목 → Telegram 배지 → 상태 아이콘 → 숫자 배지이며 `active` 판정, 상태 아이콘(`pending`·`error`)과 `href`는 그대로다.
4. **보이는 행.** 그룹의 i번째(0부터) 대화는 `i < 보이는 수`이거나 다음 중 하나이면 그린다: 열린 `(source,chat)`, `pending`, `(unread_answers||0)+(unread_errors||0) > 0`. `error`(마지막 턴 오류)만으로는 예외가 아니다. 보이는 수는 그룹마다 5에서 시작한다. 보이지 않는 대화는 DOM에 넣지 않는다. 보이는 행은 원래 순서를 지킨다.
5. **더 보기.** 그리지 않은 대화가 하나라도 있으면 그룹 끝에 `button.small-label[data-chat-more="<프로젝트>"]` `더 보기`를 둔다. 없으면 두지 않는다.
6. **접힌 그룹.** 머리만 그리고 행과 `더 보기`는 넣지 않는다. 그래서 접힌 그룹의 열린 대화에는 `a.active`가 없다.
7. **그 밖의 목록 요소.** partial 오류 표시(`role="alert"`)와 좁은 화면의 `뒤로` 버튼은 지금 자리(목록 맨 위)에 둔다. `#design-new`는 없앤다.

## 3. 접힘·더 보기·새 대화

1. **접힘 기억.** localStorage `theora.design.folded`는 접힌 프로젝트 id 문자열의 JSON 배열이다.
   - 대화 컨트롤러를 만들 때 한 번 읽는다(`theora.design.draft`와 같은 자리).
   - 문자열 배열이 아닌 값, JSON 오류, storage 예외는 빈 집합(모두 펼침)으로 본다.
   - 머리를 누를 때마다 그 페이지의 집합 전체를 쓴다. 쓰기 예외는 무시하고 페이지 안의 접힘은 유지한다.
   - 지금 목록에 없는 id도 지우지 않는다. 일부 조회 실패로 잠시 빠진 프로젝트의 접힘을 잃지 않기 위해서다.
2. **보이는 수.** 프로젝트별 보이는 수는 컨트롤러의 페이지 메모리(Map)다. `더 보기`를 누를 때마다 5를 더한다. 새로 보일 행이 없어도(늘어난 범위의 대화가 이미 예외로 보이고 있어도) 5를 더하는 규칙은 같다. 목록 갱신(SSE·변경 알림), 대화 이동, 접고 펴기에는 남고, 새로고침(새 컨트롤러)에서 5로 돌아간다.
3. **다시 그리기.** 머리와 `더 보기`는 `/api/design`을 다시 읽지 않는다. 마지막으로 받은 목록 응답과 현재 열린 대화로 목록 칸만 `put`해 바꾸고, 처리기를 다시 단다. 대화·초안 칸, 작성값, 목록 스크롤은 건드리지 않는다. 좁은 화면에서도 패널(`panel`)을 바꾸지 않는다.
4. **포커스.** 머리를 누른 뒤에는 포커스를 새 DOM의 같은 `data-chat-group` 버튼으로 옮긴다. `더 보기`를 누른 뒤에는 새로 보인 첫 대화 링크로 옮긴다. 새로 보인 링크가 없으면(늘어난 범위가 모두 이미 보이던 예외 행이면) 새 DOM의 같은 `data-chat-more` 버튼에 포커스를 둔다. 새 링크가 없는데 버튼이 사라지는 경우는 없다: 버튼이 있었다는 것은 숨은 행이 있었다는 뜻이고, 버튼이 사라지려면 그 행이 새로 보여야 하기 때문이다. 어느 경우든 `preventScroll`을 써서 목록 위치를 덮지 않는다.
5. **+.** `markPick()` 뒤 `navigate(chatPath(0,<프로젝트>))`를 한다. 그 결과 `/design?source=<프로젝트>`가 열리고, 작성부의 프로젝트 선택은 기존 `bindProject`가 그 값으로 잡는다. 좁은 화면에서는 지금 `새 대화`처럼 본문으로 돌아간다. `''` 그룹(출처 없는 fixture 대화)의 +는 `/design`이다.
6. **포커스 대체 대상.** 1-6의 세 곳이 `#design-new` 대신 같은 순서를 쓴다: `.design-list a.active` → 목록의 첫 `data-chat-group` 버튼. 대화 메뉴·dialog 닫기의 대체 목록(`focusChatTrigger`)도 `design-new` 자리에 첫 그룹 머리를 쓴다.
7. 사이드바의 `대화` 링크로 `/design`에 직접 들어오는 새 대화는 지금처럼 보드 필터를 기본값으로 쓰고, `전체`이면 명시 선택이 필요하다. 이 규칙은 바꾸지 않는다.

## 4. 모양

[UI 디자인 표준](../core/ui-design-standard.md)과 [UI/UX 원칙](../core/uiux-principles.md)을 따른다.
- **그룹 머리.** 표준 §5.2 그룹 행처럼 높이 32, `--bg-group` 바탕을 쓴다. 접기 버튼은 chevron + 이름(13/600, 한 줄 말줄임)이고 남는 폭을 채운다. + 아이콘 버튼은 오른쪽 끝에 두며 §5.4 기본 24이고 툴팁이 있다. 그룹 사이 간격은 머리 위 여백으로 둔다. 개수는 보이지 않는다(사람이 날짜를 비롯한 보조 정보를 줄이기로 했다).
- **행.** §5.1·§5.3의 지금 행 모양 그대로이며 프로젝트 이름 자리만 없어진다.
- **더 보기.** §5.5 작은 라벨 버튼이다. 그룹의 마지막 행 아래, 행과 같은 왼쪽 여백에 둔다.
- **터치.** §3.7의 44×44 최소 대상을 머리 접기 버튼, +, `더 보기`에 적용한다(`(hover:none),(pointer:coarse)`).
- 원칙 7: + 아이콘 버튼에는 툴팁과 접근 이름이 있다. 원칙 11: 접힘은 다시 방문해도 유지하고, 개수 늘리기는 페이지 메모리에만 둔다. 원칙 12: 머리는 `aria-expanded`를 가진 button이고 키보드로 접고 편다.
- `#design-new` 여백 규칙과 `.design-chat small` 규칙은 쓰는 곳이 없어지므로 지운다.

## 5. 바꿀 문서

- DESIGN §20.9(`docs/core/design/20-design-chat.md:158`): 목록을 "프로젝트별 접힘 그룹, 그룹 순서, 빈 프로젝트 그룹, 조회 실패 프로젝트 제외, 5개씩 더 보기, 늘 보이는 대화 조건(열린 대화·답하는 중·안 읽은 답 또는 오류 수 1 이상), 접힘 localStorage `theora.design.folded`와 개수 페이지 메모리, 머리의 +는 그 출처의 새 대화"로 고쳐 쓰고 "프로젝트 이름을 함께 보인다"를 지운다. 같은 절 `:160`의 "새 대화 선택"은 "그룹 머리의 + 선택"으로, `:162`의 행 순서 문장은 프로젝트 이름이 없다는 점이 드러나게 고친다.
- UI 디자인 표준 §5.2(`docs/core/ui-design-standard.md:227-231`): `대화 목록 그룹 머리` 항목(§4의 치수와 구성)을 더한다.
- TESTS.md `ConsoleNavigation`(`docs/core/TESTS.md:271`): "설계 목록은 모든 출처 이름을 보이고"를 이 Goal의 관찰 결과 요약으로 바꾸고, 끝의 DESIGN 절 목록에 §20.9를 더한다.

## 6. 실패와 경계

1. 목록 GET이 partial이면 읽힌 대화의 그룹은 그대로 그리고, 실패한 프로젝트는 그룹 없이 오류 표시에만 나온다. 다음 성공 응답에서 그 프로젝트의 그룹이 생기며, 기억한 접힘을 따른다.
2. 전환 읽기가 실패해 본문이 비어도 목록은 남고, 그룹의 +와 대화 링크로 다시 고를 수 있다(§20.9의 지금 규칙). 포커스는 §3-6의 대체 순서를 따른다.
3. localStorage를 쓸 수 없으면 접힘은 그 페이지 안에서만 유지되고 오류를 띄우지 않는다.
4. 머리나 `더 보기`를 누르는 동안 들어온 목록 갱신은 그 시점의 접힘과 보이는 수로 그린다. 두 상태 모두 컨트롤러 변수라 갱신이 덮지 않는다.
5. 범위 밖의 대화가 오류를 읽음 처리하면(안 읽은 수가 0이 되면) 다음 목록 갱신에서 그 줄은 다시 숨는다. 열린 대화는 열린 동안 계속 보인다.

## 7. 하지 않는 것

1. `GET /api/design` 응답과 서버 정렬은 바꾸지 않는다. 그룹과 개수는 브라우저가 정한다.
2. 접힌 그룹 머리에 안 읽은 수나 응답 중 표시를 합쳐 보이지 않는다. 사이드바의 `대화` 숫자는 지금처럼 모든 대화를 센다.
3. 그룹 순서를 손으로 바꾸거나 고정하지 않는다.
4. '더 보기'로 늘린 개수는 저장하지 않는다(사람이 받아들인 결과).
5. 대화 줄에 날짜나 시각을 다시 넣지 않는다.
6. 새 대화 작성부의 프로젝트 선택(`#design-project`)은 그대로 둔다.
7. 대화 검색과 그룹 머리의 대화 수 표시는 하지 않는다.
8. 조회에 실패한 프로젝트는 빈 그룹으로 만들지 않는다. 그 DB에서는 새 대화를 열 수 없다.
9. 이미 읽은 마지막 턴 오류만 있는 대화를 늘 보이는 예외로 삼지 않는다. 사람이 정한 예외는 안 읽은 답·오류다.

## 8. Task

1. **`chat-groups` — 대화 목록을 프로젝트 그룹으로 그린다** (약 240줄) — §2, §3, §4, §5, §6. 부족한 것: 1-1, 1-2, 1-3, 1-4, 1-5, 1-6, 1-7, 1-8. 완료 조건 테스트: `TestConsoleNavigation`(`cmd/theora`)이 돌리는 새 시나리오 `cmd/theora/console_route_design_groups_test.mjs`. 실제 `design.js`와 `console_dom_fixture.mjs`를 쓰고, localStorage는 값을 기록하는 Map 대체물로 둔다. `/api/design`은 다음과 같다: 프로젝트 A(Alpha)의 대화 12개, B(Beta)의 대화 11개(B의 대화는 모두 A의 0번째보다 오래됨), `projects`에 대화 없는 C(Gamma)와 `error`가 있는 D. A의 6번째(0부터)는 `pending`, 7번째는 `error:"..."`이고 `unread_errors:0`(이미 읽은 오류), 8번째는 `unread_answers:2`, 9번째는 `error:"..."`이고 `unread_errors:1`, 10번째는 `/design/<id>?source=A`로 연 대화다. B의 5-9번째는 모두 `unread_answers:1`이고 0-4번째와 10번째는 예외 조건이 없다. 다음을 단언한다.
   - 그룹 머리가 Alpha → Beta → Gamma 순서이고 D 그룹은 없다. 어느 `.design-chat`에도 프로젝트 이름 글자가 없고, `#design-new`가 없다. Gamma 그룹에는 머리와 +만 있고 행이 없다.
   - 처음에 A 그룹 행은 0-4, 6, 8, 9, 10번째의 9개이고 5, 7, 11번째는 없다(이미 읽은 오류인 7번째는 숨고, 안 읽은 오류인 9번째는 보인다). 연 대화에는 `active`가 있다. `더 보기`를 한 번 누르면 행이 11개(11번째만 없음)이고 버튼이 남는다. 포커스는 새로 보인 5번째 대화 링크에 있다. 한 번 더 누르면 12개이고 A 그룹에 `더 보기`가 없다.
   - 처음에 B 그룹 행은 0-9번째의 10개이고 `더 보기`가 있다. 한 번 누르면 행은 그대로 10개이고(새로 보인 행 없음) 포커스는 새 DOM의 B `더 보기` 버튼에 있다. 한 번 더 누르면 11개이고 B 그룹에 `더 보기`가 없다.
   - 위의 누름과 아래 접기는 `/api/design` 요청 수를 늘리지 않는다. 이어서 `design_chats` 변경 알림으로 목록을 다시 읽어도 A의 보이는 범위(12개)가 남는다.
   - A 머리를 누르면 A의 행과 `더 보기`가 사라진다. 머리 `aria-expanded`가 `false`이고 포커스는 새 A 머리 버튼에 있으며, localStorage `theora.design.folded`는 `["A"]`이다. 새 컨트롤러로 다시 부팅하면 A는 접혀 있고 B·Gamma는 펼쳐져 있다. A를 펴면 보이는 범위는 처음 9개로 돌아가 있고 저장값에는 A가 없다.
   - 저장값이 JSON이 아니거나 문자열 배열이 아니면 모든 그룹이 펼쳐진 채 그려진다.
   - B 머리의 +를 누르면 주소가 `/design?source=B`이고 `#design-project` 값이 `B`다.
   변경 허용 경로: `cmd/theora/console/design.js.d/00-templates.js`, `cmd/theora/console/design.js.d/10-compose.js`, `cmd/theora/console/design.js.d/12-panels.js`, `cmd/theora/console/design.js.d/14-draw.js`, `cmd/theora/console/design.js.d/16-contents.js`, `cmd/theora/console/console.css.d/38-design.css`, `cmd/theora/console_route_design_groups_test.mjs`, `cmd/theora/console_assistant_test.mjs`, `cmd/theora/console_restart_test.mjs`, `docs/core/design/20-design-chat.md`, `docs/core/ui-design-standard.md`, `docs/core/TESTS.md`. touches: `cmd/theora/console/design.js.d/00-templates.js`, `cmd/theora/console/design.js.d/10-compose.js`, `cmd/theora/console/design.js.d/12-panels.js`, `cmd/theora/console/design.js.d/14-draw.js`, `cmd/theora/console/design.js.d/16-contents.js`, `cmd/theora/console/console.css.d/38-design.css`, `docs/core/design/20-design-chat.md`, `docs/core/ui-design-standard.md`, `docs/core/TESTS.md`. deps: 없음.

   리뷰 전 필수: 위 시나리오와 기존 `cmd/theora` 브라우저 시나리오가 candidate gate(affected 패키지 테스트) 안에서 통과한다. `console_assistant_test.mjs:58`의 `#design-new` 단언은 그룹 머리 + 존재 단언으로 바꾸고, `console_restart_test.mjs:129`는 같은 실패 경로를 그룹 +로 연다. 두 파일의 다른 단언은 바꾸지 않는다.

   brief — 왜: 모든 프로젝트 대화가 한 줄로 섞이고 줄마다 프로젝트 이름이 반복되어, 목록이 길고 원하는 프로젝트의 대화를 찾기 어렵다. 무엇을: 목록이 프로젝트별 접힘 그룹이 되고, 그룹마다 5개씩 더 보며(열린 대화·답하는 중·안 읽은 답·오류가 있는 대화는 늘 보임), 머리의 +로 그 프로젝트의 새 대화를 연다. 어떻게: 서버 응답(`chats`의 출처·순서, `projects`)을 그대로 두고 `chatList`가 묶는다. 접힘은 `theora.design.draft`와 같은 방식의 localStorage에, 개수는 컨트롤러 메모리에 둔다. 처리기는 목록 칸만 `put`으로 다시 그리고, +는 기존 `chatPath(0,source)`와 `bindProject`를 쓴다.
