# 폴더 찾기를 트리 보기로 한다 (folder-tree-view)

폴더 찾기 창이 가운데 몰린 한 단계 목록 대신 드라이브부터 시작 폴더까지 펼친 왼쪽 정렬 트리를 보이고, 고른 폴더를 `선택`·`새 폴더`의 대상으로 쓴다.

## 0. 결과

- 원래 요청: "근본없는 가운데 정렬을 tree view 로 만들어줘. 목업부터." (첨부: 폴더 이름이 가운데로 몰린 `폴더 찾기` 창 화면)
- 사람이 정한 것
  - 트리는 드라이브부터 보이고 처음 열면 시작 폴더까지 펼친다. `위로` 버튼은 없앤다.
  - 행 한 번 누름은 고르기만 한다. 펼침 표시를 누르거나 행을 두 번 누르면 펼치거나 접는다.
  - 대화의 html 목업 동작을 따른다. 목업에 쓴 accent 채움 선택색과 "드라이브" 접미어는 쓰지 않는다. 선택색은 UI 표준을, 드라이브 행 이름은 서버가 준 이름(`I:\`, `/`)을 쓴다.
- 결과(관찰 가능한 상태)
  - `찾아보기`로 연 `폴더 찾기` 창의 행은 왼쪽 정렬이며 단계마다 16px 들여 쓴다.
  - 처음 열면 드라이브 행부터 시작 폴더까지 펼쳐져 있다. 칸에 적은 경로의 대소문자가 실제 폴더 이름과 달라도 같다. 시작 폴더가 골라진 채 보이는 자리로 스크롤된다.
  - 하위 폴더는 처음 펼칠 때 기존 `GET /api/project/folders`로 한 단계만 읽는다. 서버는 바꾸지 않는다.
  - 위 경로 줄은 고른 폴더를 보인다. `선택`은 그 경로를 경로 칸에 넣는다. `새 폴더`는 고른 폴더 안에 만들고 새 폴더를 고른다. 만든 뒤 다시 읽기가 실패해도 접었다 펼치면 새 폴더가 보인다.
  - 키보드 ↑↓는 옮기기, →는 펼치기 또는 첫 자식으로, ←는 접기 또는 부모로 간다. Home·End는 처음·끝 행으로 가고 Enter는 펼치거나 접는다.
- 확인
  - `리뷰 전 필수`: `go test ./cmd/theora -run ^TestConsoleNavigation$ -count=1`
    - 다시 쓴 `cmd/theora/console_route_folder_picker_test.mjs`를 돌린다.
    - 담당은 implementer이고 환경은 attempt worktree다. 엔진의 candidate gate(`cmd/theora` 묶음)가 후보 revision에 묶인 결과를 리뷰어에게 준다.
    - 현재 main(e0bb6c70)에서 설계자가 실행해 exit 0을 확인했다(43.6s, 바꾸기 전 시나리오).
  - `착륙 뒤 운영 관찰`: 실제 콘솔 화면 검수([REVIEW-PROTOCOL §8](../core/REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자))
    - 담당은 운영자(코리스), 환경은 Windows 실제 브라우저의 마우스+키보드다.
    - 볼 것은 다음과 같다.
      - 행 왼쪽 정렬과 단계 들여쓰기
      - 선택 틴트·링과 포커스 외곽선이 함께 보이는지
      - 시작 폴더까지 펼침과 스크롤
      - 긴 이름 말줄임
      - 터치 배치의 44 높이 행
    - 증거는 착륙 판본·브라우저를 적은 스크린샷 또는 검수 메모다.

## 1. 부족한 것

1-1. **행이 가운데로 몰린다.**
   - `cmd/theora/console/console.css.d/02-base.css:5`가 모든 `button`에 `justify-content:center`를 준다.
   - `.folder-row`(`cmd/theora/console/console.css.d/54-dialogs.css:26`)는 `display:flex`로 덮지만 `justify-content`를 다시 지정하지 않는다. `text-align:left`는 flex 배치에 효과가 없다.
   - 행은 `<button class="folder-row">`다(`cmd/theora/console/views.js.d/08-assistant-turn.js:44-45`).

1-2. **한 단계 평면 목록만 있다.** 읽을 때마다 목록 전체를 그 폴더의 자식으로 바꾼다(`cmd/theora/console/console.js.d/63-folder-picker.js:26-28`). 행 누름은 그 폴더로의 이동이다(`63-folder-picker.js:78`). 고르기·펼치기·들여쓰기가 없다.

1-3. **처음 열 때 조상이 없다.** 시작 경로 하나만 읽는다(`63-folder-picker.js:55-56`). 실패하면 상위로 잘라 다시 읽을 뿐이다(`63-folder-picker.js:36`, `folderParent` `63-folder-picker.js:1-7`).

1-4. **`위로` 버튼이 남아 있다.** 그리기는 `08-assistant-turn.js:42`, 동작은 `63-folder-picker.js:79`에 있다.

1-5. **`선택`·`새 폴더`가 고른 행을 쓰지 않는다.**
   - 두 동작의 대상은 현재 목록 경로 `dialog.folder.path`다(`63-folder-picker.js:59-60`, `:86-88`).
   - 비활성 판정도 "드라이브 목록인가"다(`63-folder-picker.js:9-12`).

1-6. **새 폴더 뒤 흐름과 늦은 응답 처리가 트리와 맞지 않는다.**
   - 성공하면 응답 경로의 목록으로 들어간다(`63-folder-picker.js:70`).
   - 늦은 응답을 버리는 serial은 목록 하나에 하나뿐이다(`63-folder-picker.js:17-18`, 생성 때 `:61`). 트리는 노드마다 읽기가 따로 진행되므로 노드 단위의 응답 수용 규칙과, 생성이 자식 목록을 바꾼 뒤의 캐시 유효성 규칙이 필요하다(제안, §4·§5).

1-7. **키보드 탐색이 없다.**
   - 목록은 `aria-label`만 가진 `div`이고(`08-assistant-turn.js:42`) 행은 Tab으로만 옮기는 버튼이다.
   - tree·treeitem 역할·화살표·Home·End가 없다.
   - UI/UX 원칙 12(`docs/core/uiux-principles.md:184`)는 표준 ARIA 패턴의 키보드 동작을 요구한다.

1-8. **들여쓰기를 style 속성으로 줄 수 없다.**
   - 콘솔 CSP가 `default-src 'self'`라서(`cmd/theora/ui.go:54`) HTML 문자열 안의 `style` 속성은 막힌다.
   - 기존 코드는 `style.setProperty('--…')`로 CSS 변수를 준다(`cmd/theora/console/console.js.d/14-panels.js:42`).

1-9. **목업 모양 일부가 UI 표준과 다르다.**
   - 기호 문자 ▸▾는 아이콘으로 쓰지 않는다(`docs/core/ui-design-standard.md:385`). 기존 `V.chevron`(`cmd/theora/console/views.js.d/04-icons.js:51`)과 `.chevron.folded` 회전(`cmd/theora/console/console.css.d/46-controls.css:20`)을 쓴다.
   - 선택은 accent 채움이 아니라 `--accent-soft` 틴트 + 1px `--accent-ring` 안쪽 테두리다(`docs/core/ui-design-standard.md:221`, `:366`).

1-10. **브라우저 시나리오가 평면 목록을 전제한다.** `cmd/theora/console_route_folder_picker_test.mjs:36-37`, `:68-89`가 `folder-open` 행 이동·`folder-up`·`#folder-path`의 `드라이브` 문구를 단언한다.

1-11. **DESIGN과 계약 목록이 옛 동작을 적는다.** `docs/core/design/18-console.md:198`·`:200`(§18.8)과 `docs/core/TESTS.md:275`(`ConsoleNavigation`의 폴더 찾기 구절)가 현재 경로·`위로`·행 이동·드라이브 목록 비활성을 적는다.

1-12. **응답 path가 같은 폴더를 다른 문자열로 줄 수 있다.**
   - 서버는 요청 경로를 `filepath.Clean`한 문자열을 `path`로 돌려주고(`cmd/theora/project_folders.go:31`, `:56`), 자식은 ReadDir의 실제 이름을 `name`으로, `Join(path, 이름)`을 `path`로 준다(`project_folders.go:49`). parent는 그 Clean 문자열의 `Dir`이다(`project_folders.go:52`). 드라이브 목록 항목은 `name`과 `path`가 같다(`project_folders.go:62`, `:70`).
   - 그래서 실제 폴더가 `I:\Work`인데 칸에 `i:\work`를 적으면, 시작 응답 path는 `i:\work`, parent는 `i:\`이고, 부모 `i:\`의 자식 path는 `i:\Work`, 드라이브 목록의 뿌리는 `I:\`다. 정확한 문자열 일치만으로는 사슬을 잇지 못한다.
   - 조상 노드의 키를 실제 표기로 맞춰도 다음 응답 path의 부모 부분은 칸 표기로 남는다. 그래서 전체 path끼리 비교하면, `Work`·`work`가 함께 있는 `I:\data`에서 칸 `i:\data\work`의 정확한 자식 `work`도 대소문자만 다른 후보 둘로 보인다. 비교는 같은 부모 아래의 이름끼리 해야 한다(제안, §3-5).
   - 대소문자를 구별하는 파일 시스템에서는 `Work`와 `work`가 다른 폴더일 수 있으므로 모든 경로를 소문자로 바꿔 비교할 수 없다.

재사용하는 기존 동작(관찰):

- 서버 `GET /api/project/folders`: `{path,parent,folders:[{name,path}]}`를 주고 빈 path는 드라이브 목록이다(`docs/core/design/18-console.md:312`).
- `POST /project/folder`: 응답 path는 `Join(요청 path, trim한 이름)`이다(`18-console.md:345`, `project_folders.go:107`, `:114`, `:121`).
- `V.dialogShell`과 dialog 수명 검사(`63-folder-picker.js:18`, `:47-49`)
- 시작 경로 규칙과 상위 재시도(`63-folder-picker.js:36`, `:55`)
- 새 폴더 중복 제출 차단(`63-folder-picker.js:58-73`)
- `선택`의 `input` 이벤트 재사용(`63-folder-picker.js:86-90`)
- Esc 처리(`63-folder-picker.js:95-100`)
- 터치 44 행(`54-dialogs.css:30`)
- 클릭 위임: `data-action`을 가진 요소면 무엇이든 받는다(`cmd/theora/console/console.js.d/68-events.js:72`).

## 2. 트리 상태와 그리기

- **상태.** 열린 dialog가 path를 키로 한 노드 표를 가진다.
  - 노드는 `{name, path, children, open, loading, stale, gen}`이다.
    - `children`: 읽기 전 `null`, 읽은 뒤 자식 path 배열.
    - `loading`: 그 노드의 읽기가 진행 중이다.
    - `stale`: 자식 목록이 바뀐 것을 알았으나 아직 다시 읽지 못했다(§5).
    - `gen`: 그 노드 읽기의 세대 번호다(§4).
  - dialog는 맨 위 행 path 목록과 고른 path(없으면 빈 값)도 가진다.
- **키(정본 path).** 노드 키는 그 노드를 보여 준 목록 항목의 `path`다.
  - 드라이브 행은 `''` 응답의 항목 path, 나머지는 부모 응답의 항목 path다. 이 path는 서버가 실제 이름으로 만든 것이다(§1-12).
  - 자식 목록을 읽을 때는 이 키로 요청하므로 응답의 자식 path도 같은 표기로 시작한다.
  - 예외는 처음 열기의 사슬 노드뿐이다. 칸 표기로 읽은 응답을 키에 맞추는 규칙은 §3-5다. 그 밖에는 클라이언트가 경로를 만들지 않는다.
  - 고른 path, `#folder-path`, `선택`이 넣는 값, `새 폴더`의 요청 path는 모두 이 키다.
- **그리기.** `#folder-list`는 `role="tree"`다. 보이는 노드(열린 노드의 자식만)를 깊이 우선 순서로 한 줄씩 그린다.
  - 행은 버튼이 아닌 `div`다. `role="treeitem"`, `data-path`, `aria-level`, `aria-selected`를 둔다.
  - `aria-expanded`는 읽기 전이거나 자식이 있을 때만 둔다. 읽어서 비면 빼고 펼침 표시도 그리지 않는다.
  - 로딩 중이면 `aria-busy="true"`다.
  - 안쪽 순서는 다음과 같다.
    1. 펼침 표시: `V.chevron(!open)`, 누름 영역 `data-folder-toggle`, `aria-hidden`
    2. `icons.folder`
    3. 이름: `data-user`, `title`=이름
  - 드라이브 행 이름은 응답 `name`(예: `I:\`)이다.
- **들여쓰기.** 그린 뒤 행마다 `style.setProperty('--folder-depth', 단계-1)`을 준다. CSS는 이 값으로 왼쪽 안쪽 여백을 `calc(8px + var(--folder-depth) * 16px)`로 바꾼다(§1-8).
- **tabindex.** 고른 행만 `tabindex="0"`이고 나머지는 `-1`이다. 고른 행이 없으면 첫 행이 0이다.
- **포커스 유지.** 다시 그리기 전에 포커스가 트리 안이었으면 그린 뒤 고른 행(없으면 첫 행)에 `focus({preventScroll:true})`한다.
- **경로 줄.** `#folder-path`는 고른 path를 보이고, 없으면 `폴더를 고르세요`다. `선택`·`새 폴더`는 고른 path가 없거나 `busy`일 때 비활성이다(§1-5).

## 3. 처음 열기

1. 시작 경로 규칙은 그대로다: 칸 값 trim → `current` 프로젝트 경로의 상위 → 빈 값.
2. 빈 값이면 `''`(드라이브 목록) 하나만 읽고 드라이브 행을 맨 위 행으로 둔다. 고른 행은 없다.
3. 그 밖에는 시작 경로를 읽는다. 지금처럼 실패할 때만 `folderParent`로 잘라 다시 읽는다. 처음 성공한 응답을 P라 한다.
4. P 응답의 `parent`가 빈 값이 될 때까지 `parent`를 차례로 읽어 올라간다. 이어서 `''`를 읽는다. 이 읽기들의 응답 path는 칸 표기를 따를 수 있다(§1-12).
5. 모든 읽기가 끝나면 위에서 아래로 사슬을 잇는다. 사슬의 응답 path를 위에서부터 R0(parent가 빈 값), R1, …, Rn(=P)이라 한다. Rk의 parent가 R(k-1)이므로 R(k-1)은 서버의 `Dir(Rk)`다(§1-12).
   - **이름 뽑기.** R0의 이름은 R0 전체다. k≥1이면 Rk에서 앞의 R(k-1)을 떼고, 남은 앞의 `\` 또는 `/` 하나를 뗀 것이다. Rk가 R(k-1)로 시작하지 않으면 찾지 못한 것으로 본다.
   - **항목 찾기.** 그 이름을 위 목록 항목의 `name`과 비교한다. R0은 드라이브 목록에서, Rk는 R(k-1) 응답의 자식 목록에서 찾는다. 같은 부모 아래의 이름끼리 비교하므로 조상 표기가 칸 표기이든 키 표기이든 결과가 같다.
     - 먼저 이름이 똑같은 항목을 찾는다.
     - 없으면 대소문자만 다른 항목을 찾는다(`toLowerCase` 비교). 그런 항목이 정확히 하나일 때만 그 항목이다. 0개나 2개 이상이면 찾지 못한 것이다.
     - 정확한 일치를 먼저 보므로, 대소문자를 구별하는 파일 시스템에서 `Work`와 `work`가 함께 있어도 조상 대소문자와 관계없이 읽은 쪽에 붙는다. 모든 경로를 소문자로 합치지 않는다.
   - **키 맞추기.** R0이 찾은 드라이브 항목의 path가 그 노드 키 C0이다. k≥1이면 찾은 자식 항목 path(=`Join(R(k-1), 이름)`)의 앞 R(k-1) 길이만큼을 C(k-1)로 바꾼 것이 키 Ck다. Rk 응답의 자식 path도 마찬가지로 앞의 Rk 길이만큼을 Ck로 바꿔 Ck 노드의 `children`으로 둔다. 서버 자식 path는 `Join(Rk, 이름)`이므로 Rk로 시작한다(§1-12).
   - 사슬 노드는 모두 `open`이다. 드라이브 행에 붙은 사슬 맨 위는 그 드라이브 행이 대신한다.
6. 사슬이 끊기면 끊긴 곳 아래 부분을 드라이브 행들 뒤에 따로 맨 위 행으로 둔다. 그 부분의 맨 위 키는 응답 path이고, 그 아래는 5의 규칙으로 잇는다. 끊기는 경우는 다음과 같다.
   - 4의 조상 읽기가 실패한 경우: 서버 이유를 `#folder-error`에 보이고 더 올라가지 않는다.
   - 드라이브 목록 읽기가 실패한 경우: 서버 이유를 보인다.
   - 5에서 항목을 찾지 못한 경우
7. P의 키를 고르고 그 행에 `scrollIntoView({block:'nearest'})`를 한다. 처음 포커스는 지금처럼 `취소`다.
8. 각 읽기 뒤에는 dialog 수명과 처음 열기 serial을 확인한다. 닫혔거나 바뀌었으면 결과를 버린다.

읽는 횟수는 P의 깊이 + 1에 시작 재시도 수를 더한 값이다. 재시도가 끝나는 조건은 기존 규칙과 같다.

## 4. 펼치기·접기·고르기

- **누름.**
  - 행의 `data-folder-toggle` 영역 누름은 펼치기·접기다.
  - 행의 나머지 누름은 그 행 고르기이며 읽기는 없다.
  - 행 `dblclick`은 펼치기·접기다. `#folder-list`의 위임 처리기가 `event.target.closest('[role=treeitem]')`로 행을 찾는다.
  - `busy`(새 폴더 전송 중)이면 모두 무시한다.
- **노드 읽기(펼치기와 §5가 함께 쓴다).**
  - 보낼 때 `gen`을 하나 올리고 그 값을 기억한다. `loading=true`다.
  - 응답은 dialog가 열려 있고 노드 `gen`이 보낸 때 값과 같을 때만 받는다. 아니면 성공·실패 모두 버린다. 그래서 같은 노드의 나중 읽기가 시작되면 앞 읽기는 결과를 남기지 못한다.
  - 성공하면 `children`을 응답 자식 path로 바꾸고 `stale=false`, `loading=false`다. 이미 표에 있는 자식 노드는 상태(`open`·`children`)를 그대로 둔다. 목록에서 빠진 path는 더 보이지 않는다. 고른 행이 빠진 자손이면 고르기를 이 노드로 옮긴다.
  - 실패하면 `loading=false`이고 `children`·`stale`은 그대로다. 서버 이유를 `#folder-error`에 보인다. 다른 행과 고르기는 그대로다.
  - 다음 읽기나 누름에서 오류 줄을 비운다.
- **펼치기.**
  - `children`이 `null`이거나 `stale`이면 노드 읽기를 한다. 아니면 읽지 않는다.
  - 로딩 중 다시 누르면 `open`만 바꾸고 두 번째 요청은 보내지 않는다.
  - 성공하면 펼침 여부는 마지막 누름의 `open`을 따른다. 실패하면 `open=false`다.
- **접기.** 고른 행이 접히는 노드의 자손이면 고르기를 그 노드로 옮긴다(ARIA tree 관례). 자손 정보는 지우지 않는다. `stale`이 아니면 다시 펼칠 때 읽지 않는다.

## 5. 선택·새 폴더

- **`선택`.** 고른 path를 경로 칸에 넣고 `input` 이벤트를 보낸다. 그런 뒤 폴더 창만 닫고 경로 칸에 포커스를 준다. 이름 채움·300ms 상태 확인은 그대로 쓴다. 취소·Esc는 칸을 바꾸지 않는다.
- **`새 폴더`.** 이름 줄을 열고 `/project/folder`에 `{path:<고른 path>, name}`을 한 번 보낸다. 대상 노드를 N이라 한다. 전송 중 비활성은 지금과 같다.
  - 생성이 성공하면 N의 자식 목록이 바뀐 것이다. 이름 줄을 숨기고 `N.stale=true`로 둔 뒤 N을 노드 읽기(§4)로 다시 읽는다.
    - 이 읽기가 `gen`을 올리므로, 생성 전에 시작된 N의 읽기 응답은 늦게 와도 버려진다.
  - 다시 읽기가 성공하면 N을 펼친다. 생성 응답 `path`가 N의 새 자식에 있으면 그것을 고르고 그 행으로 스크롤한다. 없으면 고르기는 N에 둔다.
  - 다시 읽기가 실패하면 이유를 보이고 이전 자식 행·펼침·고르기(N)를 그대로 둔다. `stale`이 남으므로 N을 접었다 펼치거나 닫힌 N을 펼치면 다시 읽는다.
  - 생성이 실패하면 이름·트리·서버 이유를 남기고 N은 바꾸지 않는다.
- **지우는 동작.** `위로` 버튼과 `folder-up`·`folder-open` 동작은 지운다.

## 6. 키보드

트리(`#folder-list`)의 keydown 위임 처리기가 고른 행을 기준으로 처리한다.

- 처리한 키만 `preventDefault`한다.
- `busy`이거나 `isComposing`이면 무시한다.
- 고르기가 포커스를 따른다. 옮긴 뒤 새 행에 포커스를 주고 `scrollIntoView({block:'nearest'})`한다.

| 키 | 동작 |
| --- | --- |
| ↓ / ↑ | 보이는 다음·이전 행으로 간다 |
| → | 닫혀 있고 펼칠 수 있으면 펼친다(필요하면 §4처럼 읽는다). 열려 있고 자식이 있으면 첫 자식으로 간다. 그 밖에는 아무것도 안 한다 |
| ← | 열려 있으면 접는다. 아니면 부모 행으로 간다(맨 위 행이면 아무것도 안 한다) |
| Home / End | 첫·마지막 보이는 행으로 간다 |
| Enter | 펼치거나 접는다(두 번 누름과 같다) |

Esc는 지금처럼 폴더 창만 닫는다.

## 7. 화면

[UI 디자인 표준](../core/ui-design-standard.md)과 [UI/UX 원칙](../core/uiux-principles.md)을 따른다.

- **대화상자.** §5.11을 따른다. 본문만 스크롤하고 제목·`취소`·`선택` 줄은 남는다(`54-dialogs.css:8`).
- **행.**
  - 높이 28(터치 44, `54-dialogs.css:30` 유지), 글자 13, `--r-md`, 왼쪽 정렬이다.
  - hover는 `--bg-hover`다.
  - 선택은 `--accent-soft` + 1px `--accent-ring` 안쪽 테두리다(표준 §5.1·§6).
  - `:focus-visible`은 선택 링과 함께 보인다(표준 §6).
  - 이름은 한 줄 말줄임과 title을 쓴다.
- **펼침 표시.** `V.chevron`(표준 §7 `down`, 접힘은 `-90deg`)을 16 칸에 둔다. 펼칠 수 없는 행도 같은 폭을 비워 아이콘 열을 맞춘다.
- **원칙.** 원칙 12(키보드·보조기기)를 따르고, 원칙 11에 따라 다시 그려도 포커스·스크롤을 유지한다.

## 8. 바꾸는 문서와 검증

- **DESIGN §18.8**(`docs/core/design/18-console.md:198`·`:200`)은 같은 자리에서 다시 쓴다.
  - `tree-dialog`: 트리·정본 path 키와 처음 열기의 사슬 잇기(같은 부모 아래 이름 비교)·펼치기·노드 읽기 세대와 `stale`·고르기·선택·새 폴더 문장
  - `tree-keys`: 키보드 문장
  - §18.11의 두 HTTP 계약은 바꾸지 않는다.
- **`docs/core/TESTS.md`**: `ConsoleNavigation`의 폴더 찾기 구절을 같은 방식으로 고친다. 새 최상위 테스트는 만들지 않는다. 브라우저 시나리오는 기존 `console_route_folder_picker_test.mjs` 한 파일이다(DESIGN §3.3 콘솔 검사 방식).
- **테스트하지 않는 것.** 정렬·들여쓰기 px·색은 테스트하지 않는다(§3.3 UI 모양 단언 금지). 착륙 뒤 화면 검수가 맡는다(§0).

## 9. 하지 않는 것

1. 서버 `/api/project/folders`·`/project/folder`는 바꾸지 않는다(자식 유무를 미리 알리거나, 여러 단계를 한 번에 읽거나, 실제 이름으로 path를 돌려주는 것 등). 그래서 펼침 표시는 읽기 전까지 늘 보이고, 대소문자 맞추기는 §3-5의 클라이언트 규칙이 맡는다.
2. 폴더 이름 바꾸기·지우기, 드래그 이동, 검색·필터.
3. 창을 닫은 뒤 펼침 상태를 기억하기.
4. 전역 `button` 가운데 정렬(`02-base.css:5`) 변경. 다른 화면 버튼에 미치는 영향이 커서, 이 Goal은 폴더 행만 버튼이 아니게 바꾼다.
5. 글자 입력으로 행 찾기(type-ahead).
6. 프로젝트 대화상자의 다른 동작(상태 확인, init/clone).
7. 창이 열린 동안 다른 프로그램이 폴더를 바꾼 것을 알아채기. 이미 읽은 노드는 그 창에서 새 폴더를 만들 때만 `stale`이 된다.

## 10. Task

1. **`tree-dialog` — 폴더 찾기를 트리로 그린다** (약 320줄) — §2·§3·§4·§5·§7·§8. 부족한 것: 1-1, 1-2, 1-3, 1-4, 1-5, 1-6, 1-8, 1-9, 1-10, 1-11, 1-12.
   - **완료 조건 테스트:** `TestConsoleNavigation`이 다시 쓴 `cmd/theora/console_route_folder_picker_test.mjs`로 다음을 단언한다.
     - (a) 처음 열기: current 프로젝트 `/isolated/A`로 열면 읽기가 `['/isolated','/','']` 순이다. 트리 행이 `/`·`isolated`·`A`·`B`이고 `aria-level`은 1·2·3·3이다. `isolated`만 `aria-selected="true"`이고, `#folder-path`는 `/isolated`이며, 그 행에 `scrollIntoView`가 불렸다.
     - (b) 없는 칸 경로로 열면 상위 재시도 뒤 같은 사슬이 된다.
     - (c) 대소문자 맞추기:
       - 칸 `i:\work\sub`이고 가짜 응답이 칸 표기를 따른다: `i:\work\sub`(parent `i:\work`, 자식 `x`), `i:\work`(parent `i:\`, 자식 `Sub` path `i:\work\Sub`), `i:\`(자식 `Work` path `i:\Work`), `''`(뿌리 `I:\`).
       - 행은 `I:\`·`Work`·`Sub`·`x`(level 1·2·3·4) 하나씩이고 중복 행이 없다. `Sub`가 골라지고 `#folder-path`는 `I:\Work\Sub`다.
       - `선택`은 칸에 `I:\Work\Sub`를 넣는다. `x`를 펼치면 `I:\Work\Sub\x`를 읽는다.
       - 조상 대소문자 차이와 대소문자 구별의 결합: 칸 `i:\data\work`이고 응답은 `i:\data\work`(parent `i:\data`, 자식 없음), `i:\data`(parent `i:\`, 자식 `Work`·`work`, path `i:\data\Work`·`i:\data\work`), `i:\`(자식 `data` path `i:\data`), `''`(뿌리 `I:\`)이다. 행은 `I:\`·`data`·`Work`·`work`(level 1·2·3·3) 하나씩이고 드라이브 행 뒤의 맨 위 행은 없다. `work`만 골라지고 `#folder-path`와 `선택`이 넣는 값은 `I:\data\work`이며, `Work`는 `aria-expanded="false"`인 별개 행이다.
     - (d) 사슬 끊김:
       - 조상 읽기가 실패하면 사슬 맨 위가 드라이브 행 뒤의 맨 위 행이 되고 이유가 보인다.
       - 칸 `i:\data\WORK`이고 `i:\data`가 `Work`·`work`를 주면(정확한 이름 일치 없음, 대소문자만 다른 후보 둘) `i:\data\WORK`가 드라이브 행 뒤의 맨 위 행이 되고 골라진다.
     - (e) 빈 시작이면 드라이브 행만 있고 `선택`·`새 폴더`가 비활성이다. 드라이브 행을 누르면 그 행이 골라지고 둘이 활성이 된다.
     - (f) 고르기·펼치기:
       - 행 누름은 고르기만 하고 읽기 0회다.
       - 펼침 표시 누름은 그 path를 한 번 읽어 자식을 다음 단계로 보인다.
       - 다시 누르면 읽기 없이 접고, 다시 펼쳐도 읽지 않는다.
       - `dblclick`도 같다.
       - 읽어서 빈 폴더는 `aria-expanded`가 없다.
     - (g) 경합·실패:
       - 로딩 중 두 번 눌러도 요청은 하나다.
       - 펼치기 실패는 행을 닫힌 채 두고 이유를 보이며, 다른 행·고르기를 유지한다.
       - 닫힌 창의 늦은 응답은 다음 창을 다시 그리지 않는다.
     - (h) 고른 행의 조상을 접으면 그 조상이 골라진다.
     - (i) 새 폴더:
       - `{path:<고른 path>,name}`을 한 번만 보낸다(두 번 누름·Enter 포함).
       - 성공하면 고른 폴더를 다시 읽고 펼쳐 새 path를 고른다.
       - 다시 읽기 실패: 생성은 성공하고 `/isolated` 다시 읽기가 실패하면 이유가 보이고 행 `A`·`B`와 고르기 `/isolated`가 남는다. 이어서 접었다 펼치면 `/isolated`를 한 번 읽어 새 폴더 행이 보인다.
       - 생성 전 읽기의 늦은 응답: 읽지 않은 `B`를 골라 펼친 읽기를 붙잡아 둔 채 `B`에 새 폴더를 만든다. 다시 읽기 응답으로 새 폴더가 골라진 뒤 붙잡아 둔 옛 응답(성공·실패 각각)을 풀어도 행·고르기·오류 줄이 바뀌지 않는다.
       - 생성이 실패하면 이름·트리·이유를 남긴다.
     - (j) `선택`·취소·디렉터리 바꾸기:
       - `선택`은 고른 path를 넣고 이름을 채우며, 300ms 뒤 상태 확인을 1회 하고 경로 칸에 포커스를 준다.
       - 취소·Esc는 칸을 바꾸지 않는다.
       - 디렉터리 바꾸기 흐름은 행 메뉴에서 연다.
   - **변경 허용 경로:** `cmd/theora/console/console.js.d/63-folder-picker.js`, `cmd/theora/console/views.js.d/08-assistant-turn.js`, `cmd/theora/console/console.css.d/54-dialogs.css`, `cmd/theora/console_route_folder_picker_test.mjs`, `cmd/theora/console_dom_fixture.mjs`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`.
   - **touches:** `cmd/theora/console/console.js.d/63-folder-picker.js`, `cmd/theora/console/views.js.d/08-assistant-turn.js`, `cmd/theora/console/console.css.d/54-dialogs.css`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`.
   - **deps:** 없음.

   brief
   - 왜: 폴더 행이 전역 버튼의 가운데 정렬을 물려받아 몰린다. 한 단계 목록이라 다른 드라이브·상위로 가려면 `위로`를 반복해야 한다.
   - 무엇을: 드라이브부터 시작 폴더까지 펼친 왼쪽 정렬 트리를 만든다. 한 번 누름은 고르기, 펼침 표시·두 번 누름은 펼치기다. `선택`·`새 폴더`는 고른 폴더를 쓴다.
   - 어떻게:
     - 목록 항목 path를 정본 키로 한 노드 표를 dialog에 두고 다시 그린다. 처음 열기의 사슬은 같은 부모 아래 이름끼리 정확한 일치 → 유일한 대소문자 일치로 잇고, 응답 path의 앞부분을 부모 키로 바꿔 맞춘다.
     - 노드 읽기마다 세대 번호를 올려 늦은 응답을 버리고, 생성 뒤에는 `stale`로 다시 읽기를 보장한다.
     - 기존 시작 재시도·dialog 수명 검사·새 폴더 중복 차단·`input` 이벤트 재사용을 그대로 쓴다.
     - 행은 `div role=treeitem`으로 바꾸고, 들여쓰기는 `style.setProperty`로 준다.

2. **`tree-keys` — 트리를 키보드로 옮겨 다닌다** (약 90줄) — §6·§8. 부족한 것: 1-7.
   - **완료 조건 테스트:** `TestConsoleNavigation`의 `cmd/theora/console_route_folder_picker_test.mjs`가 `#folder-list`에 keydown을 보내 다음을 단언한다.
     - (a) ↓↑로 보이는 다음·이전 행에 `aria-selected`·포커스·`#folder-path`가 옮겨 가고 그 행의 `tabindex`만 0이다.
     - (b) →: 읽지 않은 닫힌 행은 한 번 읽어 펼치고 고르기를 유지한다. 다시 →이면 첫 자식으로 간다.
     - (c) ←: 열린 행은 접고, 다시 ←이면 부모로 간다.
     - (d) Home·End는 첫·마지막 보이는 행으로 가고, Enter는 펼치기·접기다.
     - (e) `isComposing` 키와 새 폴더 전송 중 키는 고르기·펼침·요청을 바꾸지 않는다. 처리한 키만 `defaultPrevented`다.
   - **변경 허용 경로:** `cmd/theora/console/console.js.d/63-folder-picker.js`, `cmd/theora/console_route_folder_picker_test.mjs`, `cmd/theora/console_dom_fixture.mjs`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`.
   - **touches:** `cmd/theora/console/console.js.d/63-folder-picker.js`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`.
   - **deps:** `tree-dialog`.

   brief
   - 왜: 트리를 마우스 없이 끝까지 써야 한다(UI/UX 원칙 12).
   - 무엇을: ARIA tree 관례대로 화살표·Home·End·Enter로 옮기고 펼친다.
   - 어떻게: `tree-dialog`의 노드 표·보이는 행 순서·펼치기 함수를 쓰는 keydown 처리기 하나를 `#folder-list`에 둔다.
