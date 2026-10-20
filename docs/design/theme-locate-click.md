# 테마 편집기의 색 쓰인 곳 표시를 누를 때만 켠다 (theme-locate-click)

_revision 2 (2026-10-21): r1 지적 반영 — 토글은 기존 `small-label`로 켜짐을 보이고, 켜진 상태의 값 변경·저장·복사·탭 이탈·패널 미리보기 복귀를 확인에 넣고, DESIGN의 패널 미리보기 복귀 문장(설정 테마 단락과 헤더 단락 두 곳)도 맞춘다. CSS는 고치지 않는다._

## 0. 결과

사용자 요청(2026-10-21): 테마 편집기에서 `기본 배경`·`보조 배경` 줄에 마우스만 가져가도 화면 전체가 자주색이 되어 눈이 아프다. "마우스 오버 말고 클릭했을 때 선택되게끔 하면 될 것 같아."

- **포인터·포커스로는 색이 바뀌지 않는다.** `/settings/theme`의 색 줄에 포인터가 닿거나 Tab으로 포커스가 들어와도 화면은 편집 맵 그대로다.
- **줄마다 `쓰인 곳` 토글 버튼이 있다.** 줄 머리의 이름 버튼과 모드 세그먼트 사이에 기존 `small-label` 버튼으로 둔다. 켜짐은 `small-label[aria-pressed=true]`의 기존 강조 바탕으로 보인다. 머리의 기존 줄바꿈은 그대로다. 누르면 그 토큰만 inline `#ff00ff`로 바뀌어 화면 전체(셸과 샘플)에서 쓰인 자리가 드러나고, 버튼은 `aria-pressed="true"`다.
  - 같은 버튼을 다시 누르면 꺼지고 편집 맵의 값(자동이면 inline 없음)으로 돌아간다.
  - 다른 줄의 버튼을 누르면 표시가 그 토큰으로 옮겨 가고 앞 버튼은 `aria-pressed="false"`다. 한 번에 하나만 켜진다.
  - 켜진 동안 그 토큰의 모드·값을 바꾸면 맵은 바뀌고 화면은 계속 `#ff00ff`다. 끄면 바뀐 값이 보인다.
  - 이름 버튼(팔레트 열기)과 모드 버튼은 지금과 같다. 표시를 켜거나 끄지 않는다.
  - 테마 패널의 카드 미리보기를 닫고 편집 화면으로 돌아오면 켜져 있던 표시도 다시 보인다(`restoreThemePreview`가 `paint`를 부른다). 탭을 떠나면 표시는 사라진다.
- **바뀌지 않는 것.** 근원 토큰을 켜면 파생 자리도 함께 바뀌는 것, 저장·복사에 `#ff00ff`가 들어가지 않는 것, 테마 패널 카드의 포인터·포커스 미리보기.
- 확인:
  1. `go test ./cmd/theora -run '^TestConsoleTheme$' -count=1` exit 0. 이 검사(`console_theme_test.mjs`)에는 다음이 들어 있다.
     - `--accent`·`--bg` 줄에 `pointerover`·`focusin`을 보내도 inline 값이 그대로다.
     - `--accent` 줄의 `쓰인 곳`을 누르면 `#ff00ff`이고 버튼이 `aria-pressed="true"`다. `--bg` 줄 버튼을 누르면 `--accent`는 맵 값(`#123456`)으로, `--bg`는 `#ff00ff`로 바뀌고 `--accent` 버튼은 `false`다. `--bg` 버튼을 다시 누르면 `--bg` inline이 비고 버튼은 `false`다.
     - `--accent`를 켠 채로 팔레트에서 다른 색을 고르면 화면은 `#ff00ff`이고, 끄면 고른 색이다.
     - 켠 채로 `CSS로 복사`·`저장`을 하면 복사 줄과 `customThemes`의 `vars`에 `#ff00ff`가 없다.
     - 켠 채로 테마 패널 카드에 포인터를 올렸다가 벗어나면 다시 `#ff00ff`다. 켠 채로 다른 설정 탭으로 옮기면 inline이 저장된 테마 값이다.
     - 끝맺음 `PASS ConsoleTheme` 문구의 `pointer/focus flash`를 `locate toggle`로 바꾼다.
  2. 전체 검사는 gate가 한다.

### 관측 (2026-10-21, main baef3ca9)

- `cmd/theora/console/theme.js` 138행 `paint`가 `lit` 토큰을 `#ff00ff`로 덮어 `apply`한다. 220~223행이 `pointerover`·`focusin`에서 `lit`를 줄의 토큰으로, `pointerout`·`focusout`에서 빈 값으로 두고 `paint`를 부른다.
- 125행 `row(token)`의 줄 머리는 `.theme-color-name` 버튼(견본·이름·쓰임새, `data-palette`)과 `nav.segments`(자동·섞기·직접)다. `console.css` 995행 `.theme-color-head`가 flex·wrap이다.
- `console_theme_test.mjs` 59~66행이 두 이벤트로 `--accent`·`--bg`의 깜빡임과 복귀를 본다.
- DESIGN `docs/core/design/18-console.md`의 `/settings/theme` 단락이 "줄의 포인터·포커스는 그 토큰만 #ff00ff로 잠깐 바꾼다", "테마 편집 중 패널의 일시 미리보기를 닫으면 편집 맵으로 돌아간다"고 적는다.
- `console.js`의 `restoreThemePreview`는 설정 테마 탭에서 `themePaint`(= `bind`가 돌려준 `paint`)를 부르므로 패널 미리보기 뒤 `lit` 표시도 되살아난다. 탭을 떠나면 `applyTheme(savedTheme)`로 inline이 저장된 값이 된다.
- `console.css`의 `.small-label`·`.small-label[aria-pressed=true]` 규칙이 작은 토글 버튼과 켜짐 바탕을 이미 준다.
- `--bg`·`--bg-sub`는 화면 대부분의 바탕이라 포인터가 목록을 지나갈 때마다 화면 전체가 자주색으로 번쩍인다.

## 1. 부족한 것

1. 쓰인 곳 표시가 포인터·포커스에 묶여 있어, 목록을 훑거나 Tab으로 지나가기만 해도 넓은 면이 번쩍인다. 사용자가 원할 때 켜고 끌 자리가 없다.

## 2. Task

### locate-click — 쓰인 곳 표시를 줄의 토글 버튼으로 옮긴다

읽을 것: 이 설계 §0, DESIGN §18의 `/settings/theme` 단락, `cmd/theora/console/theme.js` `row`·`bind`, `console.js` `restoreThemePreview`.

- `cmd/theora/console/theme.js`:
  - `row(token)`의 이름 버튼과 `nav.segments` 사이에 `<button type="button" class="small-label" data-locate aria-pressed="false">쓰인 곳</button>`을 둔다.
  - `bind`의 포인터·포커스(`pointerover`·`focusin`·`pointerout`·`focusout`) 리스너를 지운다.
  - 기존 `click` 리스너에서 `[data-locate]`를 누르면 `lit`를 그 줄의 토큰으로(이미 그 토큰이면 빈 값으로) 두고, `root`의 모든 `[data-locate]`의 `aria-pressed`를 `lit`와 맞춘 뒤 `paint()`.
- `cmd/theora/console_theme_test.mjs`: 포인터·포커스 깜빡임 검사를 §0 확인 1의 내용으로 바꾼다.
- `docs/core/design/18-console.md` `/settings/theme` 단락: "줄의 포인터·포커스는 … 편집 맵으로 돌아간다." 문장을 "줄의 `쓰인 곳` 토글은 그 토큰만 #ff00ff로 바꿔 셸과 샘플의 쓰임을 드러내고, 다시 누르면 편집 맵으로 돌아간다. 한 번에 한 줄만 켜지며 포인터·포커스로는 바뀌지 않는다."로, "패널의 일시 미리보기를 닫으면 편집 맵으로 돌아가고"를 "패널의 일시 미리보기를 닫으면 편집 맵과 켜진 쓰인 곳 표시로 돌아가고"로 고친다. 헤더 단락의 "저장된 테마(테마 편집 중이면 편집 맵)로 돌아가며"도 "저장된 테마(테마 편집 중이면 편집 맵과 켜진 쓰인 곳 표시)로 돌아가며"로 맞춘다.

리뷰 전 필수 검사: `go test ./cmd/theora -run '^TestConsoleTheme$' -count=1`. 전체 검사는 gate가 한다.
