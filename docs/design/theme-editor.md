# 콘솔 테마를 쓰임새별 색으로 직접 만들고 저장한다 (theme-editor)

_revision 6 (2026-10-20): PASS 뒤 땜빵 점검 — 순환 처리를 "변경 뒤 그래프 검사, 순환이면 되돌림" 한 규칙으로 줄이고(드롭다운 거르기와 fixture용 토큰 표 대체 삭제), §1의 테마 수 정정._
_revision 5 (2026-10-20): r4 지적 반영 — 사용자 테마 카드의 `vars`는 CSP(`default-src 'self'`)가 막는 `style` 속성 대신 삽입 뒤 `style.setProperty`로 넣는다._
_revision 4 (2026-10-20): r3 지적 반영 — 순환 그래프는 토큰 표가 아니라 base·scheme 블록의 실제 선언(`themeRules()`)에 맵을 덮어 만든다._
_revision 3 (2026-10-20): r2 지적 반영 — 단독 아이콘 대비는 모든 scheme에서 검사, 순환은 모든 변경 뒤 그래프 검사로 되돌림, 테마 블록의 파생 토큰 금지를 없애고(복사한 CSS를 그대로 내장할 수 있게) 대비 검사만 남김, `color-mix` 두 형태와 생략 비율 보완, 기본 라이트·다크 블록 위치 서술 정정._
_revision 2 (2026-10-20): r1 지적 반영 — 파생 규칙을 `:root,[data-theme]`·scheme 블록에 두어 카드 미리보기에서도 재계산, 테마 블록의 §3.9 보정은 파생 토큰도 허용(네 토큰만 금지), 대비 조합을 §3.9 그대로, 순환 참조 규칙, 복사는 base 블록 선언 + 맵, 테마 28·기본 토큰 12로 수량 수정, Node fixture 보강을 touches에 추가._

## 0. 결과

사용자 요청(2026-10-20): 콘솔 테마를 직접 만들 수 있는 페이지. 클래스 이름이 아니라 "이 색은 어디에 쓰이는가"를 보고 팔레트에서 고른다. 파생되는 색(hover 바탕, 상태 뱃지 바탕 같은 것)은 비율을 정할 수도, 파생 대상을 바꿀 수도, 아예 새 색으로 잡을 수도 있다. 상태색도 고른다. 만든 테마는 이름을 붙여 저장하고 지울 수 있다.

- **파생 색은 CSS가 계산한다.** 테마 블록(`[data-theme=<id>]`)은 기본 토큰 12개(`--bg` `--bg-sub` `--line` `--line-strong` `--text` `--text-sub` `--muted` `--accent` `--accent-text` `--accent-fill` `--on-accent` `--accent-ring`)와 `color-scheme`, 그리고 덧씌움(§3.9 미달 보정값, 또는 복사해 넣은 사용자 테마의 섞기·직접 값)만 적는다. 파생 토큰은 `:root,[data-theme]`(테마 카드도 `data-theme`를 가지므로 카드 경계에서 그 카드의 기본색으로 다시 계산된다)와 `[data-scheme]` 블록의 `color-mix()` 규칙이 비율 변수로 만든다. 규칙 블록은 덧씌움을 가진 테마 블록(38행 이후)보다 앞에 있어 같은 specificity에서 테마 블록이 이긴다. 기본 라이트·다크 블록(15·35행)은 scheme 블록보다 앞이지만 덧씌움이 없어 그대로 둔다.

  | 파생 토큰 | 규칙 | 비율 변수(기본값) |
  |---|---|---|
  | `--bg-hover` | `color-mix(in srgb, var(--text) var(--mix-hover), transparent)` | `--mix-hover` 5% |
  | `--bg-active` | 같은 식, `--mix-active` | 9% |
  | `--accent-soft` | `color-mix(in srgb, var(--accent) var(--mix-soft), transparent)` | 16% |
  | `--<상태>-bg` (6종) | `color-mix(in srgb, var(--<상태>) var(--mix-status-bg), transparent)` | 라이트 12% / 다크 18% |
  | `--<상태>-icon` (6종) | `color-mix(in srgb, var(--<상태>), var(--text) var(--mix-status-ink))` | 라이트 25% / 다크 0% |
  | `--danger-text` `--del-text` / `--add-text` | `color-mix(in srgb, var(--blocked)` 또는 `var(--done), var(--text) var(--mix-status-text))` | 30% |

  글자색 쪽으로 섞는 규칙은 라이트에서 어두워지고 다크에서 밝아지므로 scheme 분기가 없다. `--mix-hover` `--mix-active` `--mix-soft` `--mix-status-text`와 `--bg-hover` `--bg-active` `--accent-soft` 규칙은 `:root,[data-theme]`에, `--mix-status-bg` `--mix-status-ink`와 상태 파생 규칙은 scheme 블록에 둔다. 상태 기본색 6개(`--pending` `--ready` `--running` `--blocked` `--done` `--warn`), `--danger-fill`, `--shadow-pop`, 별칭(`--danger*` `--log-*` `--accent-ring: var(--accent)`)은 지금처럼 scheme 블록의 값이다. `--accent-strong`은 CSS·JS 어디서도 쓰지 않으므로 지운다(표준 §3.1 행과 "선택·hover 배경 위 메타 글자" 문구에서도).
- **테마 블록은 줄어든다.** 28개 테마 블록(라이트·다크 포함)에서 `--bg-hover` `--bg-active` `--accent-soft` `--accent-strong`을 지운다. 상태 파생 토큰 보정(paper-plane·rust의 `--*-icon`·`--danger-text`·`--add-text`·`--del-text`, 여러 테마의 `--add-text`)도 지우되, 지운 뒤 §3.9에 못 미치는 토큰만 그 블록에 보정값으로 다시 적는다(예: paper-plane의 `--add-text`는 규칙값이 바탕 대비 1.25, paper-plane·rust의 `--blocked-icon`은 1.05·2.56이라 보정이 남는다). 이 정리는 한 번의 작업이고, 그 뒤 테마 블록이 어떤 토큰을 적는지는 제한하지 않는다. 대비만 테스트가 센다(아래 확인 (2)).
- **설정에 `테마` 탭이 있다.** `/settings/theme`. 테마 팝오버의 마지막 카드 `직접 만들기`가 이 탭으로 간다(테마는 바꾸지 않는다). 탭은 현재 테마에서 시작한다.
- **왼쪽은 색 목록, 오른쪽은 샘플이다.** 목록의 한 줄은 `견본 · 이름 · 쓰임새 · 모드`다. 이름·쓰임새는 UI 표준 §3.1·§3.2의 용도 글이다(예: `--bg-sub` "보조 배경 — 사이드바, 표 머리, 그룹 행, 실행 머리줄"). 줄은 묶음으로 나뉜다: 바탕(`--bg` `--bg-sub`), 선(`--line` `--line-strong`), 글자(`--text` `--text-sub` `--muted`), 강조(`--accent` `--accent-text` `--accent-fill` `--on-accent` `--accent-ring`), 상태 6종. 파생 토큰은 근원 줄 아래 `<details>`로 접힌다: `--text` 아래 `--bg-hover` `--bg-active`; `--accent` 아래 `--accent-soft`; 각 상태 아래 `--<상태>-bg` `--<상태>-icon`과 그 상태의 로그 별칭(`--ready`→`--log-read`, `--warn`→`--log-edit`, `--running`→`--log-cmd`, `--done`→`--log-submit`·`--add-text`, `--blocked`→`--log-flag`·`--danger-text`·`--del-text`·`--danger-fill`). 접힌 요약에는 파생 수가 보인다(`파생 3`). 오른쪽 샘플은 설정 화면에 없는 요소를 기존 뷰 함수로 한 번씩 그린다: 상태 뱃지 6종, 표 한 줄(선택 행 포함), 로그 행 5종(읽기·수정·명령·제출·지적), 주 버튼·위험 버튼·링크, 입력칸, 변경량 `+n −n`. 900px 미만에서는 목록 아래 샘플이다.
- **한 줄의 값은 CSS 문자열 하나이고 모드는 셋이다.** `자동`은 inline 값이 없어 스타일시트 규칙(테마 블록 또는 `color-mix` 규칙)이 채운다. `직접`은 색 하나(`#rrggbb`)다. `섞기`는 `color-mix(in srgb, var(--<근원>) <비율>%, <방향>)`이며 근원은 토큰 하나, 방향은 `투명(바탕에 얹기)` 또는 토큰 하나다. 자동에서 섞기로 바꾸면 기본 규칙의 근원·비율·방향이 미리 채워진다(기본 규칙이 없는 기본 토큰은 근원 `--text` 15% 투명, `--text` 자신은 근원 `--bg`). 순환은 규칙 하나로 막는다: 모든 변경(모드 전환, 섞기 초기값, 근원·방향 선택, 자동 복귀) 뒤에 `cyclic(map)`을 돌려 순환이면 그 변경을 되돌리고 줄에 `순환` 경고를 잠깐 보인다. `cyclic`은 `themeRules()`가 읽은 `:root,[data-theme]`·현재 scheme·base 테마 블록의 실제 선언(내장화한 사용자 테마의 섞기 값도 여기 있다)에 편집 맵을 덮어쓴 뒤 각 선언의 `var()` 참조로 그래프를 만들어 걷는다. 자기 자신을 고르는 것도 길이 1의 순환이라 같은 규칙에 걸린다. 모드와 값은 `documentElement.style.setProperty(토큰, 문자열)` / `removeProperty`로 바로 적용된다. 편집 중의 값 전체는 `토큰 → 문자열` 맵 하나다.
- **비율 슬라이더 6개가 목록 위에 있다.** `--mix-hover` `--mix-active` `--mix-soft` `--mix-status-bg` `--mix-status-ink` `--mix-status-text`를 0~100% 정수로 움직이며, 같은 맵에 `--mix-…: N%`로 들어간다. 슬라이더는 자동인 자리 전체를 움직이고 섞기·직접인 자리는 자기 값을 지킨다. 각 슬라이더 옆에 규칙 설명("hover 바탕 = 글자색을 바탕에 얹는 양")과 현재 결과 견본이 있다.
- **"어디에 쓰이는지"는 깜빡임으로 보인다.** 줄에 포인터·포커스가 닿으면 그 토큰만 inline `#ff00ff`로 바꿔 화면 전체(콘솔 셸과 샘플)에서 그 색이 쓰인 자리가 드러나고, 벗어나면 맵의 값으로 돌아간다. 근원 줄에 닿으면 파생 자리도 함께 바뀌어 번지는 범위가 보인다.
- **팔레트는 기존 테마의 값이다.** 줄을 누르면 작은 popover가 열린다. 위쪽은 그 토큰에 대해 `document.styleSheets`의 `[data-theme=…]`·`[data-scheme=…]` 규칙이 가진 값들의 견본(중복 제거), 아래쪽은 `<input type="color">`다. 팔레트 자료를 따로 두지 않는다. 규칙 읽기는 `themeRules()` 한 함수이며 `document.styleSheets`가 없으면(Node fixture) 빈 목록이다.
- **scheme 토글이 있다.** `상태색·그림자 기본값: 라이트 / 다크`. `documentElement.dataset.scheme`에 바로 적용되고 테마와 함께 저장된다.
- **저장·삭제.** 사용자 테마 하나는 `{id, name, base, scheme, vars}`다. `base`는 시작한 내장 테마 id, `vars`는 맵이다. 적용은 `dataset.theme=base`, `dataset.scheme=scheme`, `vars`를 inline으로 넣는 것이다. 목록은 localStorage `customThemes`(JSON 배열), 선택은 지금의 `theme` 키에 사용자 테마 id(`custom-<base36 시각>`)다. 탭 머리의 이름 입력과 `저장`: 현재가 내장 테마면 새 사용자 테마를 만들어 선택하고, 사용자 테마면 같은 id를 덮어쓴다(이름 바꾸기 포함). `삭제`는 사용자 테마에서만 보이며 두 번 누름(위험 버튼의 마지막 확인)이다. 지운 테마가 선택 중이면 그 `base`로 돌아간다. 저장하지 않은 편집은 화면에 바로 보이지만 탭을 떠나거나 새로고침하면 저장된 테마로 돌아간다(원칙 "미리보기는 저장하지 않는다").
- **팝오버에 사용자 테마가 보인다.** 내장 28개 뒤에 사용자 테마 카드가 같은 미리보기 mock으로 이어지고(카드에 `data-theme=base`·`data-scheme`·`data-custom=id`; `vars`는 CSP `default-src 'self'`가 `style` 속성을 막으므로 카드를 넣은 뒤 `card.style.setProperty`로 적용한다 — 콘솔은 inline `style` 속성을 어디서도 쓰지 않는다), 마지막이 `직접 만들기` 카드다. 사용자 테마 카드의 hover 미리보기·선택·저장은 내장 카드와 같다. 모르는 id는 지금처럼 기본 라이트다.
- **`CSS로 복사`.** `[data-theme=<이름 slug>]{…}` 한 줄을 클립보드에 넣고 토스트 `복사됨`을 띄운다. 내용은 `base` 테마 블록의 선언 전부(`themeRules()`로 읽은 그대로, 보정값 포함)에 맵의 섞기·직접·비율 항목을 덮어쓴 것과 `color-scheme`이다. 계산값을 읽지 않는다. 이 줄을 `console.css`에 붙이고 `views.js`의 `themes`에 한 줄 더하면 내장 테마가 된다. CSS 문자열 가져오기는 두지 않는다.
- 확인: (1) 라이트·다크·paper-clay·paper-plane·rust의 `--bg-hover` `--ready-bg` `--blocked-icon` `--danger-text` `--add-text` 계산값이 지금 값과 같거나 §3.9를 만족한다, (2) 테스트가 `console.css`의 테마 블록 28개를 각자의 scheme으로 읽어 §3.9 조합을 같은 섞기·합성 수식으로 계산해 전부 통과한다 — `--text`·`--text-sub`·`--accent-text` 4.5:1 on `--bg`·`--bg-sub`·`--bg-hover`·`--bg-active`·`--accent-soft` 합성면; `--muted`·`--danger-text`·`--add-text`·`--del-text` 4.5:1 on `--bg`·`--bg-sub`; `--line-strong` 3:1 on `--bg`·`--bg-sub`; `--accent-ring` 3:1 on 위 다섯 면; 모든 scheme에서 `--*-icon` 6종 3:1 on `--bg`·`--bg-sub`; `--on-accent` 4.5:1 on `--accent-fill`·`--danger-fill` — 테마 블록이 어떤 토큰을 적든 검사는 같다, (3) `/settings/theme`가 기본 토큰 12·상태 6·파생 토큰 전부·비율 6을 쓰임새 글과 함께 그린다, (4) 직접 → inline 색, 섞기 → `color-mix(in srgb, var(--accent) 20%, transparent)` 꼴의 inline 문자열, 자동 → inline 없음, 슬라이더 → `--mix-…` inline이고, 순환을 만드는 변경(자기 자신을 근원으로, 또는 `--accent`→`--bg-hover`→`--accent`)은 되돌려져 맵이 전과 같으며, 포인터가 닿은 줄의 토큰이 `#ff00ff`였다가 벗어나면 맵 값으로 돌아온다, (5) 저장이 `customThemes`에 `{id,name,base,scheme,vars}`를 넣고 `theme`를 그 id로 두며, 다시 부팅하면 `dataset.theme=base`·`dataset.scheme`·inline `vars`가 적용되고 팝오버에 내장 카드 뒤 사용자 카드(`style.getPropertyValue`로 `vars`가 읽힌다)와 마지막 `직접 만들기` 카드가 있다, (6) 선택 중인 사용자 테마를 지우면 `customThemes`에서 빠지고 `theme`·`dataset.theme`가 `base`다, (7) `CSS로 복사`가 base 블록 선언(fixture에서는 빈 목록)에 맵 항목을 덮어쓴 것과 `color-scheme`을 가진 한 줄이다.

### 관측 (2026-10-20, main c1171ea1)

- `console.css` 15~88행: 테마 블록 28개(`:root,[data-theme=light]`·`[data-theme=dark]` 포함, `views.js` 5행 `themes`와 같은 수)가 각각 기본 토큰 11~12개와 `--bg-hover` `--bg-active` `--accent-soft` `--accent-strong`, 일부 `--accent-ring`·`--add-text`·`--*-icon` 보정을 적는다. 사용자 정의 속성의 `var()`는 선언된 요소에서 풀린 뒤 계산값으로 상속되므로, `:root`에만 둔 파생 규칙은 `data-theme`를 가진 테마 카드(`views.js` 38행, `console.css` 899행이 카드 안에서 `--accent-soft`를 씀)에서 그 카드의 기본색으로 다시 계산되지 않는다. 27개 테마의 `--bg-hover`가 글자색 5%, `--accent-soft`가 강조색 16% 꼴이다. `[data-scheme=light|dark]`(16·36행)가 상태 6종 × (기본·bg·icon)과 `--danger-text` `--add-text` `--del-text` `--danger-fill` `--shadow-pop`·별칭을 적는다. 라이트의 `--ready-bg #e8f0fe`는 `--ready` 12%를 흰 바탕에 얹은 값과 같고, 다크는 `rgba(…,.18)`이다. `var(--accent-strong)`은 CSS에 0회, JS에도 없다.
- 테마 선택: `console.js` 288~320행 `applyTheme(id)`가 `V.themes`에서 찾아 `dataset.theme`·`dataset.scheme`을 두고, 팝오버 `#theme-menu`는 `V.themeCards`(`views.js` 37행) 카드에 `data-theme`를 달아 카드 자신이 그 테마 블록의 토큰으로 mock을 그린다. 선택은 localStorage `theme`. `console_toolbar_test.mjs` 197~220행이 카드 목록이 `V.themes`와 같다고 본다.
- 설정: `views.js` 879행 `menus` 6개, `console.js` 264행 경로 목록, `console_api.go` 88행 shell 경로·57행 정적 자산 목록, `console_contract_test.go` 164행 경로 목록, DESIGN §18.11 표. 정적 모듈은 `console.js`가 import하고(`table.js` 등) `//go:embed console/*`로 실린다. 브라우저 계약은 `console_project_route_test.mjs`의 고립 DOM 위에서 `node`로 돈다(`runConsoleBrowser`). 그 fixture는 73행에서 `console.js`의 import 줄을 지우고 222행에서 `V,T,E,D` 모듈을 주입하며, 77행의 style 객체에 `removeProperty`가, 131행의 document에 `styleSheets`가 없다. `getComputedStyle`로 CSS 변수를 풀지도 않는다.
- UI 표준 §3.1 23행: 테마는 기본 토큰과 `color-scheme`만 정하고 상태·별칭은 scheme 기본값을 받되 §3.9 미달만 덧씌운다. §3.9 171행: 28개 테마를 같은 계산으로 맞췄다고 적혀 있으나 계산 스크립트·테스트는 저장소에 없다.

## 1. 부족한 것

1. 파생 색이 테마마다 손으로 적혀 있어 비율을 바꾸거나 근원을 바꿀 자리가 없다.
2. 색을 고를 화면이 없다. 토큰 이름이 아닌 쓰임새로 고르고, 쓰인 자리를 눈으로 확인할 방법이 없다.
3. 사용자가 만든 테마를 저장·선택·삭제할 자리가 없다.
4. §3.9 대비 기준을 지키는지 확인하는 기계적 검사가 없어, 파생 규칙으로 바꾼 뒤 28개 테마가 기준 안인지 사람이 세어야 한다.

## 2. Task

### theme-mix — 파생 색을 CSS 규칙과 비율 변수로 옮긴다

읽을 것: 본 설계 §0 첫 두 항목·확인 (1)(2), UI 표준 §3.1·§3.2·§3.9, `console.css` 14~88행.

- `cmd/theora/console/console.css`: 14행 `:root` 블록 바로 뒤에 새 블록 `:root,[data-theme]{…}`을 두어(14행의 글꼴·크기 블록은 넓히지 않는다) `--mix-hover:5%;--mix-active:9%;--mix-soft:16%;--mix-status-text:30%`와 `--bg-hover` `--bg-active` `--accent-soft`의 `color-mix` 규칙을 적는다(15행 `:root,[data-theme=light]` 블록은 그대로 기본 테마). `[data-scheme=light]`(16행)·`[data-scheme=dark]`(36행)에 `--mix-status-bg`(12%/18%)·`--mix-status-ink`(25%/0%)와 상태 6종의 `-bg`·`-icon`, `--danger-text` `--del-text` `--add-text`의 `color-mix` 규칙; 상태 기본색·`--danger-fill`·`--shadow-pop`·별칭은 그대로. 덧씌움을 가진 테마 블록(38행 이후)은 지금처럼 scheme 블록 뒤에 둔다. 테마 블록 28개에서 `--bg-hover` `--bg-active` `--accent-soft` `--accent-strong`과 상태 파생 보정값을 지우고, 아래 테스트가 §3.9 미달로 잡는 토큰만 그 블록에 보정값으로 다시 적는다.
- `cmd/theora/console_theme_contrast_test.go`(새 파일, `TestThemeContrast`): `console.css`를 읽어 `:root,[data-theme]`·scheme 블록·`[data-theme=<id>]` 블록을 정규식으로 토큰 맵에 담고(테마의 scheme은 그 블록의 `color-scheme`), `color-mix(in srgb, A p%, B)`와 `color-mix(in srgb, A, B p%)`(색은 `transparent`·토큰·`#hex`·`rgba`; 한쪽 비율이 없으면 100−p)·`var()`·`rgba`·`#hex`를 sRGB 채널 보간과 알파 합성으로 풀어 §0 확인 (2)의 조합마다 WCAG 대비를 계산한다. 반올림 전 값으로 판정한다. 테마 블록이 적는 토큰 종류는 검사하지 않는다. 테마 색 수식은 이 한 곳에만 둔다.
- `docs/core/ui-design-standard.md` §3.1: 23행을 "테마 블록은 기본 토큰 12개와 `color-scheme`, 덧씌움(§3.9 보정 또는 사용자 테마의 섞기·직접 값)만 적고 파생 토큰은 `:root,[data-theme]`·scheme 블록의 비율 변수와 `color-mix` 규칙이 만든다"로 고치고 위 파생 표를 넣는다. `--accent-strong` 행과 44행의 `--accent-strong` 문구를 지운다. §3.2 머리말을 파생 규칙으로 고치고 단독 아이콘 열의 뜻을 "기본색을 `--text` 쪽으로 `--mix-status-ink`만큼 섞은 값"으로 적는다. §3.9 171·172행을 "`TestThemeContrast`가 같은 수식으로 센다"로 고친다.
- `docs/core/TESTS.md`: `ThemeContrast — 테마 블록 28개는 파생 규칙을 같은 수식으로 풀어 모든 scheme에서 §3.9 조합을 만족한다. — UI 표준 §3.1·§3.9` 행을 콘솔 계약 옆에 더한다.
- 생산 변경 예상: CSS −120줄·+25줄, 문서 약 20줄. 새 의존성 없음.

변경 허용 경로: `cmd/theora/console/console.css`, `cmd/theora/console_theme_contrast_test.go`, `docs/core/ui-design-standard.md`, `docs/core/TESTS.md`.

완료 조건: §0 확인 (1)(2)가 `TestThemeContrast`로 성립하고 gate exit 0.

### theme-editor — 테마 탭에서 쓰임새별로 색을 고르고 저장·삭제한다

선행: theme-mix. 읽을 것: 본 설계 §0 전부, DESIGN §18.4 테마 패널 문단·§18.9·§18.11, UI 표준 §3.1·§3.2·§5(버튼·입력·메뉴), `console.js` 286~320행·1220행·264행, `views.js` 5~50행·879행.

- `cmd/theora/console/theme.js`(새 모듈): 토큰 표(이름·쓰임새·묶음·근원·기본 규칙)를 §0의 묶음대로 한 배열에 둔다. `settingsTheme(current)`가 탭 markup(이름 입력·저장·삭제·`CSS로 복사`·scheme 토글·슬라이더 6·목록·샘플)을 돌려준다. `edit` 상태는 `{base, scheme, vars}` 하나다. `apply(theme)`가 `dataset.theme`·`dataset.scheme`·inline `vars`를 넣고 지운다(사용자 테마·편집 중 둘 다 이 함수). 줄의 모드 전환·팔레트 popover·섞기 세 칸·슬라이더·포인터 깜빡임·저장·삭제·복사 핸들러를 둔다. 팔레트 견본은 `document.styleSheets`에서 읽는다. `customThemes()`·`saveCustom`·`deleteCustom`은 localStorage `customThemes`를 읽고 쓰며 손상 JSON은 빈 목록이다. 복사 문자열은 `themeRules()`가 돌려준 base 블록 선언에 맵을 덮어쓴다. 순환 검사 `cyclic(map)`은 `themeRules()`의 실제 선언에 맵을 덮어쓴 뒤 `var()` 참조로 그래프를 만든다(선언이 없는 fixture에서는 맵만의 그래프이며, 테스트는 맵 안의 순환으로 되돌림을 확인한다). 토큰 표의 근원은 섞기 초기값에만 쓴다.
- `cmd/theora/console/console.js`: `applyTheme(id)`가 `V.themes`에 없으면 `customThemes()`에서 찾아 `theme.js`의 `apply`로 넘기고, 그래도 없으면 기본 라이트. 팝오버 카드는 `V.themeCards(V.themes, customs, saved)`로 그리고 `직접 만들기` 카드 click은 `/settings/theme`로 이동한다. 264행 경로 목록에 `/settings/theme`. 1220행에서 tab이 `theme`면 `settingsTheme`를 쓰고 그 아래 핸들러를 붙인다. 탭을 떠날 때(다른 화면 render) 저장된 테마를 다시 적용한다.
- `cmd/theora/console/views.js`: `themeCards(themes, customs, current)`가 사용자 카드(`data-theme=base`, `data-scheme`, `data-custom=id`; `style` 속성 없음)와 마지막 `직접 만들기` 카드(`data-maker`, 아이콘 `plus`)를 더한다. `console.js`가 카드 markup을 넣은 뒤 `data-custom` 카드마다 `theme.js`의 `apply`와 같은 방식으로 `card.style.setProperty`에 `vars`를 넣는다. `menus`에 `['theme','테마']`.
- `cmd/theora/console/console.css`: 테마 탭 레이아웃(목록 | sticky 샘플, 900px 미만 세로), 줄·견본·모드 세그먼트·섞기 세 칸·팔레트 popover·슬라이더 행. 표준 §5의 컨트롤 크기(28/24)를 따른다. 약 60줄.
- `cmd/theora/console_api.go`: 57행 정적 목록에 `/static/theme.js`, 88행 shell 경로에 `/settings/theme`.
- `cmd/theora/console_project_route_test.mjs`: 73행의 import 제거와 222행의 모듈 주입에 `theme.js`(`Th`)를 더하고, 77행 style 객체에 `removeProperty`를 둔다. `document.styleSheets`는 두지 않는다(`themeRules()`가 빈 목록).
- `cmd/theora/console_theme_test.mjs`(새)·`cmd/theora/console_theme_contract_test.go`(새, `TestConsoleTheme`가 `runConsoleBrowser`로 실행): §0 확인 (3)~(7). `console_toolbar_test.mjs` 215~217행의 카드 비교를 `data-custom`·`data-maker`가 없는 카드만 `V.themes`와 비교하고 마지막 카드가 `data-maker`인지로 고친다. `console_contract_test.go` 164행 경로 목록에 `/settings/theme`와 `/static/theme.js`.
- `docs/core/design/18-console.md`: §18.4 테마 패널 문단에 사용자 테마 카드·`직접 만들기` 카드, §18.9 탭 목록에 `테마`와 `#### 테마` 문단(§0의 목록·모드·슬라이더·깜빡임·팔레트·저장·삭제·복사·떠날 때 복귀), §18.11 표에 `/settings/theme`. `docs/core/uiux-principles.md` 163행을 "테마 id와 사용자 테마 목록은 localStorage, 미리보기·저장하지 않은 편집은 저장하지 않는다"로. `docs/core/TESTS.md`에 `ConsoleTheme — 테마 탭은 토큰마다 자동·섞기·직접 값을 즉시 적용하고 저장한 테마를 팝오버와 재방문에 유지하며 지운 테마가 선택 중이면 그 바탕 테마로 돌아간다. — DESIGN §18.9`.
- 생산 변경 예상: JS 약 320줄(`theme.js` 280, `console.js`·`views.js` 40), CSS 약 60줄, Go 2줄, 문서 약 30줄. 새 의존성 없음. 색 수식은 JS에 두지 않는다(계산은 CSS, 검사는 Go 테스트).

변경 허용 경로: `cmd/theora/console/theme.js`, `cmd/theora/console/console.js`, `cmd/theora/console/views.js`, `cmd/theora/console/console.css`, `cmd/theora/console_api.go`, `cmd/theora/console_contract_test.go`, `cmd/theora/console_project_route_test.mjs`, `cmd/theora/console_toolbar_test.mjs`, `cmd/theora/console_theme_test.mjs`, `cmd/theora/console_theme_contract_test.go`, `docs/core/design/18-console.md`, `docs/core/uiux-principles.md`, `docs/core/TESTS.md`.

완료 조건: §0 확인 (3)~(7)이 `TestConsoleTheme`로 성립하고 기존 콘솔 계약과 gate exit 0.

## 3. 착륙 뒤 확인 (운영자)

재빌드 뒤 브라우저에서: 라이트·다크·paper-clay·paper-plane을 차례로 골라 hover 바탕·상태 뱃지·로그 행·`+n −n`·경고 아이콘이 전과 같은 인상인지 본다. `/settings/theme`에서 `--accent` 줄에 포인터를 올려 링크·아이콘·선택 행이 함께 깜빡이는지, `--ready-bg`를 섞기로 바꿔 로그 읽기 행이 따라오는지, 저장 뒤 팝오버와 새로고침에서 유지되는지, 삭제 뒤 바탕 테마로 돌아오는지, `CSS로 복사` 결과를 `console.css`에 붙였을 때 같은 모습인지 본다. 390px 폭에서 목록·샘플이 세로로 쌓이는지 본다.
