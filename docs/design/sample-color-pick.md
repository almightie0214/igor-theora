# 테마 색을 샘플에서 눌러 바꾼다 (sample-color-pick)

테마 편집 화면의 색 목록 약 50줄을 없앤다. 대신 콘솔을 본뜬 샘플의 한 부분을 누르면, 그 부분 전용 색을 고르거나 다른 부분에서 가져오거나 연결해서 바꾼다.

## 0. 결과

**요청 원문**: "테마 설정에서, 무슨색 무슨색 하면서 목록 나열하기보다 샘플 올려놓은걸 클릭하면 그 색을 바꿀 수 있게 가져가는게 훨씬 직관적이고 좋겠어."

**사람의 결정**
- 한 부분에 색이 여럿이면 누를 때 그 자리 색 목록을 작게 띄워 하나를 고른다. 항목 이름은 `배경 · 글자 · 아이콘 · 테두리`에 `채움 · 눈금`을 더해 쓴다. "막힘 바탕"처럼 공통 색 이름을 쓰지 않는다.
- 색 목록은 없애고 샘플만 남긴다. 지금 샘플에 없는 요소도 모두 넣는다. 사용량 바, 컨텍스트 게이지, 추론 강도 슬라이더 같은 게이지도 포함한다.
- 샘플 위에 포인터를 올리면 그 부분에 외곽선과 이름을 보인다.
- 팔레트 위에 `자동 · 직접 · 가져오기`를 두고 `섞기`는 없앤다. 비율 슬라이더는 샘플 위에 남긴다.
- 가져오기는 스포이드 커서로 **샘플 안의 다른 부분 색**을 그 순간 값으로 **복사**한다. 원래 색이 나중에 바뀌어도 따라가지 않는다.
- 모든 부분이 각자 전용 색을 가진다. 함께 바꾸는 편이 나은 경우에는 항목을 **연결**해서 같이 바뀌게 할 수 있다.
- 게이지의 배경(트랙)과 채움은 별개 색이다. 사용량 바의 배경은 지금은 투명할 뿐이다.
- 목업 방향(2026-10-26 대화의 두 번째 목업)으로 초안을 쓴다.
- (설계 리뷰 r1 지적 1에 대한 답) 팝오버·대화상자·토스트·툴팁·그래프 연결선, 버튼 hover·누름 바탕도 **전부 샘플에 넣고 각자 전용 색**으로 나눈다.
- 사용량 표 막대는 브라우저 기본 막대 대신 직접 그린 막대로 바꿔 트랙 색을 따로 둔다. **트랙 기본값은 투명**이다. 지금의 브라우저 기본 회색 트랙은 보이지 않게 되며, 내장 겉모습이 바뀌는 유일한 예외다.
- (PR #919 뒤 결정) 사이드바 로고는 DESIGN §18.2의 i/theora 가로 로고로 샘플에 보인다. 색 편집 부분은 아니며, `theora` 글자 끝은 실제와 같이 '본문' 공통 색을 따른다. 사이드바를 접으면 보이는 작은 아이콘은 고정 그림이다.

**결과(관찰할 상태)**
1. `/settings/theme`에는 이름·저장·삭제·CSS로 복사·라이트/다크 선택·비율 슬라이더와 콘솔 축소판 샘플만 있다. 색 토큰 줄 목록, `쓰인 곳` 토글, `섞기` 모드는 없다.
2. 샘플에 포인터를 올리면 가장 안쪽 부분에 외곽선이 생기고 부분 이름(예: "막힘 뱃지")이 뜬다. 누르거나 포커스한 뒤 Enter·Space를 누르면 그 부분의 색 항목(배경·글자·아이콘·테두리·채움·눈금 중 쓰인 것)이 색 견본·현재 상태와 함께 작은 메뉴로 뜬다. 샘플 사이드바 머리의 가로 로고는 부분이 아니어서, 그 위의 포인터 표시와 누름은 둘러싼 사이드바 부분에 간다.
3. 항목을 고르면 팔레트가 그 부분 옆에 열린다. 팔레트에는 `자동 · 직접 · 가져오기 · 연결`이 있다. 뱃지 글자 항목만 `자동 · 검정 · 흰색`이다. 바꾼 색은 그 부분 전용 토큰(`--p-*`)에만 들어가므로 콘솔의 같은 종류 부분만 바뀌고 다른 부분은 바뀌지 않는다.
4. 자동인 항목은 따르는 공통 색을 알려 주고 `공통 색 바꾸기`로 그 공통 색을 편집할 수 있다. 공통 색을 바꾸면 그 색을 자동으로 따르는 모든 부분이 함께 바뀐다.
5. 가져오기는 샘플의 다른 부분 색을 그 순간 값으로 복사한다. 반투명 색은 투명도까지 복사한다. 이때 커서는 같은 출처 `/static/pipette.svg`의 스포이드 그림이다. 연결은 다른 부분 색을 참조로 걸어 그 색을 따라가게 하며, 순환이 생기면 거부한다.
6. 콘솔의 부품 CSS 규칙은 공통 부분 7개(§2)를 빼면 모두 자기 부분 토큰을 읽는다. 셸·표·상태·로그·게이지·버튼·팝오버·대화상자·토스트·툴팁·그래프가 모두 해당한다. 기본값이 바꾸기 전 값과 같으므로 내장 테마 28개의 겉모습은 그대로다. 예외는 사용량 표 막대 트랙(투명)뿐이다.

**확인**
- 검토 전 필수(구현 Task마다, 구현자, attempt worktree): `go test ./cmd/theora -run "^(TestConsoleTheme|TestLanguageTheme|TestThemeContrast|TestThemeParts|TestLanguageTables|TestConsoleTables|TestLanguageSettings)$" -count=1`의 exit 0. `pick-link`는 같은 목록에 `TestHTTPBoundary`를 더한다. 각 Task가 정한 표 줄이 요구 동작을 구분해야 한다.
  - 두 명령 모두 2026-10-26 현재 main에서 exit 0을 확인했다. `TestThemeParts`는 아직 없어 일치하는 테스트 없이 통과했다.
- 목록·`쓰인 곳`·`섞기`가 없어졌는지는 자동 테스트로 단언하지 않는다(DESIGN §3.3). 각 Task 리뷰와 착륙 뒤 검수에서 확인한다.
- 착륙 뒤 관찰(운영자, 설치 앱 콘솔의 실제 브라우저, [REVIEW-PROTOCOL §8](../../docs/core/REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자)):
  - 넓은 화면(1440)과 휴대폰 폭(390)에서 다음을 직접 해 본다: hover 외곽선·이름, 누름·Enter로 메뉴 열기, 색 바꾸기, 가져오기 스포이드 커서(그림이 실제로 보이는지)와 복사, 연결과 따라 바뀜, 공통 색 바꾸기.
  - 내장 테마 몇 개(light·dark·paper-clay·paper-plane)에서 샘플과 실제 화면(메뉴·대화상자·토스트·툴팁·그래프 포함)의 겉모습이 착륙 전과 같은지 본다. 사용량 표 막대 트랙만 투명으로 바뀐 것이 맞다.
  - 샘플 사이드바의 가로 로고가 실제 사이드바와 같게 보이는지, '본문' 공통 색을 바꾸면 글자 끝이 함께 바뀌는지, 콘솔 사이드바를 접어 둔 상태에서도 샘플은 펼친 모습인지 본다.
  - 결과는 §8 검수 기록으로 남긴다.

## 1. 빈틈

이 절의 줄 번호는 등록 때(2026-10-26) main의 관찰이다. `part-tokens`(`fa649622`)·`surface-tokens`(`d51cc989`) 착륙 뒤 CSS 조각의 줄과 읽는 토큰은 바뀌었다.

**판본(r4 개정)**: 기준은 엔진의 통합 head `origin/main`(2026-10-26 `f003c7ff`, PR #919 병합 `4a6f0e5a` 포함)이다. 프로젝트 checkout `I:\project\igor-theora`의 로컬 `main`은 사람의 결정으로 이 통합 head 위에 rebase했다(`git status` = `[ahead 2]`). 위에 남은 것은 푸시하지 않은 벤치 커밋 2개(`9b5d0b59`·`c738c6fe`)뿐이고, 이 커밋들은 `benchmarks/swebench/` 아래 8파일만 바꾼다. 그래서 checkout 작업 트리의 콘솔·문서 파일은 통합 head와 같다. 아래 1-4의 로고 근거는 rebase 뒤 작업 트리에서 직접 읽은 값이다.

1-1. 편집기 왼쪽은 토큰 50개를 7묶음으로 접지 않고 줄마다 늘어놓는다(`cmd/theora/console/theme.js:13-45`의 `tokens`, `:175-178` `row()`, `:185` 묶음 그리기, `docs/core/design/18-console.md:289`).

1-2. 샘플은 보기만 한다. `sample()`(`theme.js:179-181`)은 뱃지·표·로그·버튼을 그리기만 하고, 클릭 처리(`theme.js:237-274`)는 `[data-token]` 줄·`[data-palette]`·저장·삭제·복사만 다룬다. 샘플에서는 링크의 기본 동작을 막을 뿐이다(`:240`).

1-3. 팔레트가 목록 줄에 묶여 있다. `openPalette`·`chooseColor`가 `[data-token]` 줄을 찾아 그 줄의 컨트롤을 다시 그린다(`theme.js:275-294`). 줄이 없으면 열 곳도, 결과를 그릴 곳도 없다.

1-4. 샘플에는 상태 뱃지 6, 표, 로그 5, 주/위험 버튼, 링크, 입력, 변경량만 있다(`theme.js:180`). 실제 콘솔에서 색을 쓰는 다음 요소는 빠져 있다.
- 게이지: 사이드바 사용량 바(`04-sidebar.css:36-44`), 컨텍스트 게이지(`38-design.css:134-144`), 추론 강도 슬라이더(`18-settings-menus.css:73-78`), 사용량 표 막대(`02-base.css:38-40`, `views.js.d/26-usage.js:25`)
- 활성 메뉴, 사진 자리, 엔진 점, 켜진 아이콘 버튼
- 선택된 세그먼트(`18-settings-menus.css:95`)·선택된 탭(`02-base.css:65`, `14-detail.css:8`, `24-projects.css:22`)·상태 태그(`14-detail.css:25`)·열린 메뉴 버튼(`38-design.css:157`)
- 실행 중 행·선택 행·hover 행, 단독 아이콘, 시작·모델·메모·기타 로그 태그, 체크박스, 제공자 아이콘
- 정지 길게 누르기(`00-tokens.css:21-23`), 포커스된 입력칸(`44-dense.css:4`), 그래프 노드·대화 목록 활성 행·고른 설계 선택지
- 떠 있는 표면: 팝오버 메뉴(`06-header.css:24`, `54-dialogs.css:51`, `48-toolbar.css:13,38`, `30-models.css:18`, `04-sidebar.css:24`, `18-settings-menus.css:23`), 메뉴 항목 hover(`06-header.css:27`), 대화상자·뒤 가림(`54-dialogs.css:1-4`), 토스트와 종류별 아이콘(`06-header.css:46-55`), 툴팁(`46-controls.css:25`)
- 그래프 연결선(`36-graph.css:9`), 버튼 hover(`02-base.css:11`, `54-dialogs.css:57`)
- 근거: `console.css.d` 아래 CSS를 색 토큰·선택자로 검색한 결과(2026-10-26)
- 사이드바 로고(색 부분이 아닌 이유):
  - 펼친 머리는 `docs/brand/logo/lockup-light.svg`를 넣은 `<svg class="lockup">` 가로 로고다(`cmd/theora/console/index.html:21`). i 표시의 선과 `t`는 고정 브랜드색(`t`는 `#2b7cff`)이다. 나머지 글자 다섯은 `cmd/theora/console/console.css.d/04-sidebar.css:8-12`가 `color-mix(in oklab,#2b7cff n%,var(--text))`와 `var(--text)`로 칠한다. 읽는 테마 색은 공통 부분 '본문'의 `--text` 하나다.
  - 접으면 가로 로고를 숨기고(`18-settings-menus.css:83`) 28px `<img class="logo">` `/icon-32.png`(고밀도 화면은 `/icon-64.png`)를 보인다(`index.html:21`, `04-sidebar.css:4`, `18-settings-menus.css:85`). 색 토큰을 읽지 않는 고정 그림이다.
  - DESIGN §18.2(`docs/core/design/18-console.md:28`)가 이 동작을 적는다.
  - 경위: Goal 밖 커밋 `c407e1de`가 로고를 i/theora 그림으로 바꿨다. 그 병합 `fcc1df8f`가 `01-parts.css`의 `--p-logo-bg`·`--p-logo-text`, `console_theme_contrast_test.go` 판정 목록의 `logo`, UI 표준 §3.9의 `logo` 판정을 지웠다(`git diff 62402ea7 fcc1df8f`). 이어 PR #919(`4a6f0e5a`)가 펼친 머리를 가로 로고로 바꿨다. 셋 다 `origin/main`의 조상이다.

1-5. 부품이 공통 색을 함께 쓴다. 그래서 한 부분만 바꿀 수 없다.
- 컨텍스트 채움(`38-design.css:141`), 추론 슬라이더 채움·손잡이(`18-settings-menus.css:75,77`), 진행 막대(`02-base.css:38`)가 모두 `--accent`를 쓴다.
- 팝오버·대화상자·토스트·입력칸 바탕은 모두 `--bg`를 쓴다.
- UI 표준 §3.1(`docs/core/ui-design-standard.md:23`)에는 기본·파생 토큰 두 층만 있다.

1-6. 게이지 트랙이 따로 없다.
- 사용량 바는 `::before` 채움만 있어 배경이 투명하다(`04-sidebar.css:36-39`).
- 컨텍스트 트랙은 공통 구분선 `--line`이다(`38-design.css:140`).
- 사용량 표 막대는 `accent-color`만 정하는 브라우저 기본 `<progress>`라 트랙 색을 정할 수 없다(`02-base.css:38-40`).

1-7. 샘플 위 포인터 표시가 없다. `bind()`에는 pointerover 처리가 없다(`theme.js:187-322`).

1-8. 모드는 `자동 · 섞기 · 직접`이다(`theme.js:54`, `:166-174`, `:248`). 가져오기·연결은 없다.

1-9. `쓰인 곳` 토글이 줄마다 있다(`theme.js:177`, `:241-245`, `18-console.md:293`).

1-10. 좁은 화면 규칙이 목록을 전제로 쓰여 있다. 18-console.md:285의 "테마 샘플은 목록 아래에 둔다"와 "테마의 색 항목 머리·설명·컨트롤·견본 묶음도 줄 안 가로 스크롤", 그리고 `ui-design-standard.md:240`의 "테마 편집 머리·색 항목 머리·색 컨트롤·견본"이다.

1-11. 계약 문장이 목록과 섞기를 말한다(`docs/core/TESTS.md:334-336`). `console_theme_test.mjs`도 토큰 줄과 묶음 제목을 단언한다(`:28-41`).

1-12. 테마 문구 번역은 `core/lang/{en,ja,zh-Hans,zh-Hant}/theme.json`에 있다. 새 문구는 네 표 모두에 있어야 한다(`TESTS.md:285` LanguageTables).

1-13. 스포이드 커서가 없고, 지금 구조로는 그림을 보낼 수도 없다.
- 콘솔에 가져오기 모드 자체가 없다.
- 콘솔 응답의 CSP는 `default-src 'self'`라(`cmd/theora/ui.go:54`) `data:` 이미지 커서가 막힌다.
- 정적 경로는 `.css`·`.txt`·`.js`만 MIME을 주므로(`cmd/theora/console_api.go:216-230`) `/static/*.svg`는 알려진 경로가 아니고(`:232-241`) 404다(`:251-261`). DESIGN §18.2(`18-console.md:26`)도 이 세 확장자만 적는다.
- 정적 경로 계약은 `TestHTTPBoundary`의 `ConsoleRoutesAndHeaders`(`cmd/theora/contracts_test.go:597`, `console_contract_test.go:175-243`)가 검사한다.

1-14. DESIGN §18.9 `#### 테마`(`18-console.md:287-297`)는 공통 토큰 맵만 설명하고, 부품이 어떤 색 층을 읽는지는 적지 않는다. §14 첫 문단(`14-checks.md:3`)은 동작을 바꾸는 Task가 해당 장을 같은 Task에서 고치라고 요구한다.

**재사용할 동작(관찰)**
- 팔레트의 견본·HSV 영역·슬라이더·hex: `theme.js:185`, `:209-236`, `:275-282`
- 순환 검사 `cyclic`: `:94-104`
- 자동 출처 문구 `sourceText`: `:117-130`
- 적용·저장·삭제·CSS 복사: `:56-71`, `:258-272`
- 표면 배치 `V.placeSurface`: `:281`
- 실제 부품 그리기 `V.badge`·`V.tableFrame('theme-sample')`·`V.eventChip`: `:180`
- 실제 마크업: 사용량 바 `views.js.d/22-quota.js:45`, 컨텍스트 게이지 `design.js.d/00-templates.js:41`, 강도 슬라이더 `views.js.d/32-roles.js:14`, 툴팁 `views.js.d/10-shell.js:30`, 사이드바 가로 로고 `index.html:21`(DOM fixture도 `index.html`을 싣는다, `console_dom_fixture.mjs:21`)
- 대비 판정 조합: UI 표준 §3.9(`ui-design-standard.md:211-221`)
- 정적 자산 제공: `consoleAssetType`·`consoleAssetBytes`·`consoleServeStatic`(`console_api.go:216-264`)

## 2. 색의 두 층: 공통 색과 부분 색

- **공통 색**은 지금의 `tokens` 50개다. 기본 11개, 상태 6개, 파생 토큰이 여기에 든다. 테마 블록·scheme 블록·파생 규칙·비율 변수는 바꾸지 않는다.
- **부분 색**은 부분마다 쓰는 전용 토큰 `--p-<부분>-<역할>`이다. 역할 접미사는 `bg`(배경)·`text`(글자)·`icon`(아이콘)·`line`(테두리)·`fill`(채움)·`tick`(눈금)이다.
  - 기본값은 새 조각 `cmd/theora/console/console.css.d/01-parts.css`의 `:root,[data-theme]{…}` 블록 하나에 둔다.
  - 각 기본값은 **바꾸기 전 그 규칙의 값 그대로**다. 공통 토큰의 `var()`이거나, 그 규칙이 쓰던 리터럴이다. 리터럴은 대화상자 뒤 가림 `rgb(0 0 0 / .32)`과 사용량 바 트랙 `transparent` 두 가지다. 사용량 표 막대 트랙은 사람의 결정으로 `transparent`다.
  - `[data-theme]` 경계에 두므로 테마 카드도 자기 기본색으로 다시 계산된다(UI 표준 §3.1과 같은 이유).
- **적용 범위**: 콘솔 CSS의 부품 규칙은 공통 토큰을 직접 읽지 않고 부분 토큰을 읽는다.
  - 직접 읽어도 되는 것은 공통 부분 7개 토큰(아래)뿐이다.
  - 다음은 이 규칙에서 뺀다:
    - 정의 블록: `:root`·`[data-theme]`·`[data-scheme]` 선택자, `01-parts.css`
    - 테마 편집기 자신(`58-theme-edit.css`)
    - 테마 패널 카드의 견본(`48-toolbar.css`의 `#theme-menu .theme-card`·`.theme-mock`~`.theme-link`). 카드마다 그 테마의 공통 색을 미리 보이는 것이 역할이다.
  - 같은 부분인데 규칙마다 읽던 값이 다르면, 내장 겉모습이 바뀌지 않게 부분을 나눈다. 아래 표에 없는 부품 종류가 나오면 같은 원칙으로 부분을 더하고, Task 응답에 더한 목록을 적는다.
  - 사이드바 로고는 부분이 아니다(사람의 결정). 가로 로고 글자는 공통 부분 '본문'의 `--text`를 직접 읽으므로 적용 범위 규칙 안이다. 나머지 색은 고정 브랜드색이고, 접힌 아이콘은 고정 그림이다(1-4). 그래서 부분 표·`01-parts.css`·대비 판정에 `logo`를 넣지 않고, `04-sidebar.css`의 로고 규칙도 바꾸지 않는다(§9-8).
- **포커스된 입력칸의 바깥 빛**은 `color-mix(in srgb, var(--p-input-focus-line) var(--mix-soft), transparent)`로 만들어 자기 테두리를 따른다. 기본값은 지금의 `--accent-soft`와 같다.
- **사용량 표 막대**는 `<progress>`를 `appearance:none`으로 두고, 트랙(`::-webkit-progress-bar`, Firefox는 요소 자체)과 채움(`::-webkit-progress-value`·`::-moz-progress-bar`)을 부분 토큰으로 칠한다. 마크업(`26-usage.js:25`)은 바꾸지 않는다.

**공통 부분**: 공통 색 자체를 대표하는 부분이다. 역할이 공통 토큰에 직접 묶인다.
- 기본 배경: 배경 `--bg`
- 본문: 글자 `--text`
- 보조 글자: 글자 `--text-sub`
- 메타 글자: 글자 `--muted`
- 구분선: 테두리 `--line`
- 포인터가 닿은 자리: 배경 `--bg-hover`
- 포커스 링: 테두리 `--accent-ring`

이들은 콘솔 전체에 퍼진 쓰임이다. 부분 토큰으로 나누면 샘플 밖은 바뀌지 않아 기대와 어긋난다. 버튼 hover·메뉴 항목 hover는 아래처럼 자기 부분을 가진다.

**부분**(괄호는 기본값. "지금 값"은 그 규칙이 지금 읽는 값)

- 셸
  - 사이드바 `side`: bg(`--bg-sub`)·line(`--line`)
  - 사진 자리 `avatar`: bg(`--accent-fill`)
  - 활성 메뉴 `nav-on`: bg(`--accent-soft`)·text(지금 값). 사이드바·설정 메뉴·하단 탭이 해당한다.
  - 사용량 바 `quota`: bg(`transparent`)·fill(`--accent-soft`)·text(`--text`)
  - 사용량 바(주의) `quota-warn`: fill(`--warn-bg`)
  - 사용량 바(위험) `quota-crit`: fill(`--blocked-bg`)
  - 사용량 리셋 시각 `quota-reset`: text(`--text-sub`)
  - 엔진 점(실행) `engine-on`: icon(`--done`)
  - 엔진 점(재시작) `engine-restart`: icon(`--warn`)
- 머리줄과 탭
  - 머리줄 `header`: bg·line(지금 값)
  - 선택된 세그먼트 `segment-on`: bg(`--bg-active`)·text(`--text`)
  - 선택된 탭 `tab-on`: bg(`--bg-active`)·text(지금 값)
  - 열린 메뉴 버튼 `trigger-open`: bg(`--bg-active`)
  - 켜진 아이콘 버튼 `icon-on`: bg(`--accent-soft`)·icon(지금 값)
- 표
  - 표 머리 `table-head`: bg(`--bg-sub`)·text(`--text-sub`)·line(`--line`)
  - 그룹 행 `group-row`: bg(`--bg-group`)
  - 실행 중 행 `running-row`: bg(`--running-bg`)
  - 선택 행 `selected-row`: bg(`--accent-soft`)·line(`--accent-ring`)
- 상태(pending·ready·running·blocked·done·warn)
  - `<상태> 뱃지` `badge-<상태>`: bg(`--<상태>-bg`)·text(`--<상태>-label`, 자동·검정·흰색)·icon(`--<상태>`, 라벨 옆 점). 닫힘·일시정지·중지 뱃지는 대기 뱃지 부분을 쓴다.
  - `<상태> 아이콘` `state-icon-<상태>`: icon(`--<상태>-icon`)
  - `<상태> 점` `dot-<상태>`: icon(`--<상태>`). 그룹 행·그래프·상태 요약의 점이며, 점이 있는 pending·running·blocked·done만 해당한다.
  - 상태 태그 `status-tag`: bg(`--bg-active`)
- 로그 태그: 각 태그가 bg·text(`--text-sub`)를 가진다.
  - 시작 `log-start`(`--ready-bg`), 모델 `log-model`(`--accent-soft`), 메모 `log-note`(`--done-bg`)
  - 읽기 `log-read`(`--log-read`), 수정 `log-edit`(`--log-edit`), 명령 `log-run`(`--log-cmd`)
  - 제출 `log-submit`(`--log-submit`), 지적 `log-flag`(`--log-flag`), 기타 `log-other`(`--pending-bg`)
- 게이지
  - 컨텍스트 게이지 `ctx`: bg(`--line`)·fill(`--accent`)
  - 컨텍스트 게이지(주의) `ctx-warn`: fill(`--warn`)
  - 컨텍스트 게이지(위험) `ctx-crit`: fill(`--blocked`)
  - 추론 강도 슬라이더 `effort`: bg(`--line`)·fill(`--accent`, 손잡이 포함)·tick(`--line-strong`)
  - 사용량 표 막대 `usage`: bg(`transparent`)·fill(`--accent`)
  - 사용량 표 막대(주의·위험) `usage-warn`·`usage-crit`: fill(`--warn`·`--blocked`)
  - 정지 길게 누르기 `halt`: fill(`--blocked-bg`)·text·line(`--danger-text`)
- 조작
  - 주 버튼 `primary`: bg(`--accent-fill`)·text(`--on-accent`)
  - 위험 버튼 `danger`: bg(`--danger-fill`)·text(`--on-accent`)
  - 위험 글자 버튼 `danger-text`: text(`--danger-text`)
  - 버튼 hover `button-hover`: bg(`--bg-hover`)·text(지금 값)
  - 링크 `link`: text(`--accent-text`)
  - 켜진 기간 버튼 `until-on`: bg(`--accent-soft`)·line(`--accent`)
  - 체크박스 `check`: bg(`--accent-fill`)·icon(`--on-accent`). 모델 체크와 다중 선택 메뉴가 해당한다.
  - 입력칸 `input`: bg(`--bg`)·line(`--line-strong`)
  - 포커스된 입력칸 `input-focus`: line(`--accent`)
  - 제공자 아이콘 `provider-codex`(`--accent`)·`provider-claude`(`--warn`)·`provider-coral`(`--accent`)·`provider-hive`(`--done`): icon
  - 추가 변경량 `diff-add`: text(`--add-text`)
  - 삭제 변경량 `diff-del`: text(`--del-text`)
- 떠 있는 표면
  - 팝오버 메뉴 `popover`: bg(`--bg`)·text(`--text`)·line(지금 값. 테두리가 있는 메뉴만)
  - 메뉴 항목 hover `menu-hover`: bg(`--bg-hover`)
  - 대화상자 `dialog`: bg(`--bg`)·text(`--text`)
  - 대화상자 뒤 가림 `backdrop`: bg(`rgb(0 0 0 / .32)`)
  - 토스트 `toast`: bg(`--bg`)·text(`--text`)
  - 토스트 아이콘 `toast-error`(`--danger-icon`)·`toast-warn`(`--warn-icon`)·`toast-done`(`--done-icon`)·`toast-info`(`--accent`): icon
  - 툴팁 `tooltip`: bg(`--text`)·text(`--bg`)
- 그래프와 대화
  - 그래프 연결선 `graph-edge`: line(`--line-strong`)
  - 그래프 노드 선택 `graph-selected`: bg(`--accent-soft`)
  - 그래프 검색 일치 `graph-match`: bg(`--accent-soft`)
  - 대화 목록 활성 행 `chat-on`: bg(`--accent-soft`)
  - 고른 설계 선택지 `choice-done`: bg(`--done-bg`)

모든 공통 토큰은 공통 부분의 역할이거나 어떤 부분 역할의 기본값이다. 그래서 `공통 색 바꾸기`로 모두 닿는다(§4). 로고를 뺀 뒤에도 `--accent-fill`·`--on-accent`는 `primary`의 기본값으로 닿는다. 비율 6개는 지금처럼 슬라이더로 바꾼다. 그림자(`--shadow-pop`)는 색 토큰이 아니라 대상이 아니다.

**대비**: 판정 대상은 역할 접미사로 정하지 않는다. UI 표준 §3.9(`ui-design-standard.md:211-221`)가 지금 판정하는 조합을 그대로 쓰고, 그 조합의 공통 토큰을 기본값으로 갖는 부분 역할만 같은 면·같은 기준으로 판정한다.
- 글자 4.5:1
  - `link` text, `nav-on`·`tab-on` text(기본값이 `--accent-text`·`--text`·`--text-sub`일 때): 기본·보조·hover·누름·선택 다섯 면
  - `danger-text`·`halt`의 text, `diff-add`·`diff-del` text, `quota-reset` text: 기본·보조면
  - `table-head` text: 보조면
  - `segment-on` text: 누름 면
  - `badge-<상태>` text: 자기 `badge-<상태>` bg를 기본·보조·선택 면에 얹은 색
  - `primary`·`danger` text: 자기 bg 위
  - `popover`·`dialog`·`toast` text: 자기 bg 위(기본면 조합과 같다)
- 3:1
  - `state-icon-<상태>` icon: 기본·보조면
  - `input` line: 기본·보조면
  - `selected-row` line: 다섯 면
- 판정하지 않는 것
  - 라벨과 짝인 점·아이콘: `badge-<상태>` icon, `dot-<상태>`, `engine-*`, `provider-*`, `toast-*` 아이콘
  - 지금 §3.9에 조합이 없는 쓰임: 로그 태그 글자/바탕, 사용량 바 글자/채움, 게이지 채움·트랙, 체크박스 아이콘, `input-focus` line, 툴팁, 연결선, 뒤 가림

이 조합은 기본값에서 지금 통과하는 판정과 같은 값이므로, 내장 테마 겉모습을 바꾸지 않고 통과한다. 사용자 테마는 지금처럼 대비를 판정하지 않는다.

**부분 배선 검사**: 새 계약 `TestThemeParts`(`cmd/theora/console_theme_parts_test.go`)가 콘솔 CSS를 읽어 다음을 확인한다.
- (1) 참조된 `--p-*`가 모두 기본값 블록에 있다.
- (2) 기본값이 공통 토큰의 `var()` 또는 위 리터럴 세 가지 중 하나다.
- (3) 적용 범위의 부품 규칙이 공통 부분 7개 토큰 밖의 공통 토큰을 직접 읽지 않는다. 이 항목은 `surface-tokens`가 더한다.

## 3. 샘플

- 편집 본문은 위에서부터 이름·저장·삭제·CSS로 복사 → 라이트/다크 선택 → 비율 슬라이더 6개 → 샘플 순서다. 샘플은 본문 폭 전체를 쓴다.
- 샘플은 콘솔 축소판이다. 왼쪽에 사이드바(가로 로고·활성/보통 메뉴·사용량 바 3단계·리셋 시각·엔진 점 2), 오른쪽에 머리줄(선택된 세그먼트·선택된 탭·열린 메뉴 버튼·켜진 아이콘 버튼·메타 글자)과 본문을 둔다. 본문 내용은 다음과 같다.
  - 본문·보조 글자
  - `theme-sample` 공통 틀의 표: 머리, 그룹 행과 점, 실행 중·hover·선택·일반 행
  - 상태 뱃지 6, 단독 아이콘 6, 상태 태그, 로그 태그 9
  - 컨텍스트 게이지 3단계, 추론 강도 슬라이더, 사용량 표 막대 3단계, 정지 길게 누르기
  - 주·위험·위험 글자·보통·hover 상태 버튼, 링크, 켜진 기간 버튼, 체크박스, 제공자 아이콘 4
  - 입력칸·포커스된 입력칸, 변경량, 고른 설계 선택지
  - 그래프 노드 둘(선택·일치)과 연결선, 대화 목록 활성 행
  - 떠 있는 표면 견본: 메뉴(항목 하나는 hover 상태), 대화상자와 뒤 가림, 토스트 4종, 툴팁
- 각 요소는 실제 부품과 같은 class·그리기 함수로 그린다(`V.badge`·`V.tableFrame`·`V.eventChip`, 사용량 바·컨텍스트 게이지·강도 슬라이더·`<progress>`와 같은 마크업). 그래서 부분 토큰을 바꾸면 실제 화면과 같은 규칙으로 샘플이 바뀐다.
  - 실제 규칙이 화면 고정 위치·열림 상태에 묶인 떠 있는 표면(대화상자·뒤 가림·팝오버·토스트·툴팁)과 hover 상태는, 같은 부분 토큰을 읽는 샘플 전용 class로 제자리에 그린다.
  - 샘플 요소는 `data-part="<부분 id>"`와 `tabindex="0"`을 가진다.
  - 샘플 바깥 틀 자체가 `기본 배경` 부분이다.
  - 게이지·버튼 안의 글자는 해당 공통 부분(본문·보조·메타 글자) 요소로 둔다.
  - 사이드바 머리에는 실제 가로 로고를 둔다. 문서의 실제 `.brand .lockup` 요소를 복제해 넣으므로 SVG 원문을 `theme.js`에 다시 쓰지 않는다. 같은 `.lockup` 규칙이 샘플의 `--text`로 글자를 칠한다. 그래서 '본문' 공통 색을 바꾸면 샘플 로고의 글자 끝도 실제와 같이 바뀐다. 로고는 부분이 아니어서 `data-part`·`tabindex`가 없고, 그 위의 포인터 표시와 누름은 둘러싼 사이드바(`side`) 부분에 간다.
  - 샘플 사이드바는 늘 펼친 모습이다. 콘솔 사이드바가 접힌 상태(`body.collapsed`, `18-settings-menus.css:83,85`)에서도 샘플 안의 가로 로고·메뉴 이름·사용량 글자가 숨지 않도록 `58-theme-edit.css`가 샘플 범위에서 접힘 숨김을 되돌린다. 접힌 아이콘은 고정 그림이라 샘플에 두지 않는다.
  - 샘플 안의 실제 입력·버튼·링크는 동작하지 않는다(누름은 고르기다).
- 부분 표(id·이름·역할→토큰·뱃지 글자 여부)는 `theme.js` 한 곳에 둔다. 샘플 그리기, 메뉴, 테스트가 같은 표를 읽는다. 별도 모듈은 만들지 않는다(fixture가 `theme.js`의 import를 지워 싣는다, `console_dom_fixture.mjs:20`). `01-parts.css`에 선언된 모든 `--p-*`는 이 표의 어떤 역할이어야 한다.
- 좁은 화면(900px 미만·휴대폰)에서는 샘플이 자기 틀 안에서 가로로 스크롤한다. 머리·비율 줄은 한 열이다.

## 4. 고르기 흐름

1. **포인터 표시**: 샘플 위 pointerover에서 가장 안쪽 `[data-part]`에 외곽선 class를 붙이고, 샘플 위에 바로 뜨는 이름표 하나에 부분 이름을 쓴다. pointerout·샘플 이탈 때 지운다. 터치에서는 이 표시 없이 누름이 바로 메뉴를 연다.
2. **부분 메뉴**: 누름 또는 포커스 뒤 Enter·Space로 popover `#theme-part-menu`를 그 부분에 `V.placeSurface`로 연다.
   - 머리에 부분 이름을 쓰고, 그 부분의 역할마다 버튼 하나를 둔다.
   - 버튼은 견본(그 토큰), 역할 이름(배경·글자·아이콘·테두리·채움·눈금), 현재 상태를 보인다. 현재 상태는 `자동`, `#rrggbb`(투명도가 있으면 `· n%`), `연결 · <부분> <역할>` 중 하나다.
   - 역할이 하나여도 메뉴를 거친다. 무엇을 바꾸는지 보이기 위해서다.
3. **팔레트**: 역할을 고르면 기존 `#theme-palette`를 그 부분 옆에 연다.
   - 머리는 `<부분> · <역할>`이고, 세그먼트는 `자동 · 직접 · 가져오기 · 연결`이다.
   - 직접은 기존 견본·HSV·hex로 `#rrggbb`를 쓴다.
   - 뱃지 글자 역할은 세그먼트가 `자동 · 검정 · 흰색`이고 팔레트 본체를 열지 않는다.
   - 자동이면 "공통 색 '<이름>'을 따름"과 `공통 색 바꾸기` 버튼을 보인다. 출처 문구는 `sourceText`를 재사용한다. 기본값이 리터럴인 역할(뒤 가림·트랙)은 "기본값 <값>"만 보이고 `공통 색 바꾸기`가 없다.
4. **공통 색 편집**: `공통 색 바꾸기`는 같은 팔레트를 그 공통 토큰으로 다시 연다.
   - 머리는 `공통 색 · <이름>`, 세그먼트는 `자동 · 직접 · 가져오기`다. 공통 색에는 연결을 두지 않는다. 자동이 이미 공통 층의 파생 관계이기 때문이다.
   - 공통 부분(§2)을 고르면 처음부터 이 화면이다.
5. **닫기·포커스**: Esc와 바깥 누름은 가장 안쪽 표면부터 닫는다(팔레트 → 메뉴). 팔레트를 닫으면 메뉴 항목으로, 메뉴를 닫으면 그 부분 요소로 포커스가 돌아간다. 샘플 밖 누름은 아무 표면도 열지 않는다.
6. **표시 갱신**: 값이 바뀔 때마다 기존 `paint()`가 편집 맵을 적용한다. 열린 메뉴의 견본·상태 문구도 갱신한다.

## 5. 가져오기·연결

용어: **대상**은 팔레트를 연 부분 역할(값이 바뀌는 쪽), **원천**은 고르기 모드에서 누른 부분 역할(값을 읽기만 하는 쪽)이다.

- **가져오기**: 대상 팔레트에서 세그먼트를 누르면 팔레트를 닫고 샘플에 고르기 모드 class를 붙인다.
  - 커서는 스포이드 그림 `cursor:url(/static/pipette.svg) 2 22, crosshair`다. 샘플 위에 "가져올 부분을 누르세요 · Esc 취소" 안내 한 줄을 보인다. 이름표는 `가져오기 · <부분>`으로 바뀐다.
  - 다음 누름이 부분 X에 닿으면 다음 순서로 진행한다.
    1. X의 역할이 하나면 그 토큰을, 여럿이면 `가져올 색 · <X>` 메뉴에서 고른 토큰을 원천으로 삼는다.
    2. 원천 토큰을 칠한 탐침 요소의 계산된 색을 읽는다.
    3. 불투명이면 `#rrggbb`를, 투명도가 있으면 `color-mix(in srgb, #rrggbb <a%>, transparent)`를 **대상** 토큰에 쓴다. 원천 토큰은 바꾸지 않는다.
    4. 대상 팔레트를 `직접` 상태로 다시 연다.
  - 쓴 값은 복사본이다. 나중에 원천이 바뀌어도 대상은 그대로다.
  - Esc나 샘플 밖 누름은 값을 바꾸지 않고 모드를 끝낸다.
- **스포이드 그림 제공**: 콘솔 CSP가 `default-src 'self'`라(`ui.go:54`) `data:` 커서는 쓰지 않는다. 그림은 같은 출처 정적 자산으로 보낸다.
  - 파일은 `cmd/theora/console/pipette.svg` 하나다. Lucide `pipette` 도형이며 흰 채움·검은 선으로 그려 어느 바탕에서도 보이게 한다.
  - `consoleAssetType`(`console_api.go:216-230`)에 `.svg` → `image/svg+xml`을 더한다. 이름·`/` 검사, `.d` 묶음 규칙, 404 규칙은 그대로 두므로 `/static/pipette.svg`가 다른 정적 자산과 같은 경계로 나간다.
  - 응답 머리(CSP·`no-store`)는 기존 핸들러가 붙인다.
  - CSS `cursor` 목록의 `crosshair`는 그림을 못 읽을 때 브라우저가 쓰는 표준 대체다. 우리 쪽 별도 대체 경로는 두지 않는다.
- **연결**(대상이 부분 토큰일 때만): 가져오기와 같은 고르기 모드로 원천 부분 역할을 고르고, 대상 토큰에 `var(--p-<원천>)`을 쓴다. 원천이 바뀌면 대상도 따라 바뀐다.
  - 원천은 부분 역할이어야 한다. 공통 부분을 누르면 고르지 않고 안내를 유지한다. 공통 색을 따르게 하려면 `자동`이다.
  - 기존 `cyclic`으로 순환이 생기면 값을 바꾸지 않고 팔레트에 `순환`을 잠깐 보인다.
  - 연결된 역할의 팔레트는 "연결 · <부분> <역할>"을 보이며, `자동`·`직접`을 고르면 연결이 끊긴다.
- **같이 바뀜**: 팔레트 아래에 이 토큰을 연결로 따르는 부분 역할을 보인다. 공통 색 팔레트에서는 그 공통 색을 자동으로 따르는 부분을 보인다. 앞 네 개를 쓰고 나머지는 `외 n곳`으로 줄인다.

## 6. 값·저장·복사

- 편집 맵은 지금처럼 토큰 → CSS 문자열 맵 하나이며, 부분 토큰 `--p-*`와 공통 토큰이 함께 든다. 저장·이름·삭제·scheme·선택·customThemes 검증·CSS로 복사(base 선언 + 맵 + color-scheme)는 그대로다.
- 이미 저장한 사용자 테마의 공통 토큰 값(직접·섞기)은 그대로 적용·저장·복사한다. 섞은 값은 공통 색 팔레트에서 `직접`으로 보이며 원문을 그대로 보인다. `자동`이나 새 색으로 바꿀 수 있다.
- 비율 슬라이더는 그대로다. 자동인 자리만 움직인다.
- 저장하지 않은 편집은 지금처럼 탭 이동·새로고침에 버린다. 테마 패널 미리보기를 닫으면 편집 맵으로 돌아간다(`쓰인 곳` 표시는 없다).

## 7. 실패 경로

- 순환 연결: 거부, 맵 불변, `순환` 표시
- 잘못된 hex 입력: 무시
- 고르기 모드에서 부분이 아닌 곳(샘플 밖)을 누름: 취소
- 공통 부분을 연결 원천으로 누름: 고르지 않음
- 계산 색을 읽지 못함(`rgb()`·`color(srgb …)`가 아닌 값): 대상을 바꾸지 않고 팔레트에 실패 안내
- 열린 메뉴·팔레트에서 viewport가 바뀜: 지금 팔레트 규칙대로 값·포커스 유지
- 없는 `.svg` 이름 요청: 다른 정적 자산과 같이 404

## 8. 바꾸는 문서

- `part-tokens`: DESIGN §18.9 `#### 테마`(`18-console.md:287-297`) 첫머리에 색 층 문단을 둔다. 내용은 부품 규칙이 부분 토큰을 읽는다는 것, 기본값과 공통 색의 관계, 적용 범위다. 같은 Task에서 UI 표준 §3.1(`ui-design-standard.md:23`)의 토큰 층과 §3.9 판정 조합, TESTS.md의 ThemeContrast 문장과 새 ThemeParts 계약도 고친다.
- `surface-tokens`: §18.9 색 층 문단에 떠 있는 표면·사용량 표 막대 트랙·적용 범위 완결을 더한다. UI 표준 §3.1과 TESTS.md ThemeParts 문장도 고친다.
- `sample-parts`: §18.9의 샘플 문단을 고친다. 샘플 사이드바의 가로 로고는 부분이 아니라는 문장도 넣는다.
- `part-menu`: §18.9의 목록·모드·`쓰인 곳`·값 문단, `:285`의 테마 문구, UI 표준 §4 휴대폰 설정(`:240`)을 고친다.
- `pick-link`: §18.9의 가져오기·연결 문단을 고친다. §18.2 정적 자산 문단(`18-console.md:26`)의 확장자·MIME 목록에 `.svg`(`image/svg+xml`)를 더하고, 표(`:370`)는 그대로 둔다. 정적 경로 계약이 SVG를 포함하도록 TESTS.md의 HTTPBoundary 문장도 고친다.
- TESTS.md의 ConsoleTheme·LanguageTheme 문장은 해당 Task가 고친다.
- 로고 교체(`c407e1de`·`fcc1df8f`)와 가로 로고(PR #919, `4a6f0e5a`)가 이미 고친 문서는 이 Goal이 다시 고치지 않는다. §18.2 로고 문장(`docs/core/design/18-console.md:28`)과 UI 표준 §3.9의 `logo` 판정 제거가 여기에 해당한다. 로고 마크업·규칙(`index.html:21`, `04-sidebar.css:4-12`, `18-settings-menus.css:83,85`)도 이 Goal이 바꾸지 않는다. 그래서 로고를 바꾸는 선행 Task나 허용 경로가 없다.

## 9. 제외

1. 브라우저 EyeDropper(화면 밖 픽셀)는 쓰지 않는다. 가져오기는 샘플 안만 대상이다.
2. 테마 편집기 자신과 테마 패널 카드 견본은 부분으로 나누지 않는다(§2 적용 범위).
3. 그림자(`--shadow-pop`)와 색이 아닌 값(두께·모서리)은 편집하지 않는다.
4. 사용자 테마의 대비 판정, CSS 가져오기, 테마 패널(카드 28개) 변경은 하지 않는다.
5. 공통 색 층의 새 토큰과 비율 추가는 하지 않는다.
6. 이전 섞기 값을 부분 토큰으로 옮기는 변환은 하지 않는다. 공통 토큰 값으로 그대로 둔다.
7. CSP(`ui.go:54`)는 바꾸지 않는다. 다른 이미지 형식(PNG 등)을 `/static/`에 여는 일도 하지 않는다.
8. 사이드바 로고의 색은 편집하지 않는다. 로고 전용 부분 토큰을 두지 않고, 고정 브랜드색(i 표시·`t`), 접힌 아이콘 그림, `04-sidebar.css`·`18-settings-menus.css`의 로고 규칙도 바꾸지 않는다. 글자 끝이 '본문' 색을 따르는 것은 PR #919의 현행 동작 그대로다.
9. checkout 위에 남은 벤치 커밋 2개(`9b5d0b59`·`c738c6fe`)를 푸시하거나 정리하는 일은 이 Goal이 하지 않는다.

## 10. Task

1. **`part-tokens` — 부분마다 전용 색 토큰을 둔다** (~280) — 읽을 절: 이 설계 §2·§8, DESIGN §3·§14·§18.9, UI 표준 §3.1·§3.9. Gaps: 1-5, 1-6(사용량 바), 1-11(ThemeContrast), 1-14. 범위: `01-parts.css`(새)와 `00-tokens.css`·`02-base.css`·`04-sidebar.css`·`06-header.css`·`12-tables.css`·`14-detail.css`·`16-log.css`의 부품 규칙(셸·사용량 바·토스트·버튼 hover·탭·표·상태·로그·사용량 표 막대).
   - 완료 조건 테스트 `TestThemeContrast`: 테마 28개 × scheme에서 `01-parts.css` 기본값을 공유·scheme·테마 층에 함께 풀고, §2 **대비** 목록의 부분 역할을 그 면·기준으로 판정한다. 라벨과 짝인 점은 판정하지 않는다.
   - 완료 조건 테스트 새 `TestThemeParts`: (1) 참조된 `--p-*`가 기본값 블록에 없으면 실패한다. (2) 기본값이 공통 토큰 `var()`·§2 리터럴이 아니면 실패한다. 실패 입력 표 줄을 둔다.

   검사(checks): `go test ./cmd/theora -run "^(TestConsoleTheme|TestLanguageTheme|TestThemeContrast|TestThemeParts|TestLanguageTables|TestConsoleTables|TestLanguageSettings)$" -count=1`. Allowed paths: `cmd/theora/console/console.css.d/`, `cmd/theora/console_theme_contrast_test.go`, `cmd/theora/console_theme_parts_test.go`, `docs/core/design/18-console.md`, `docs/core/ui-design-standard.md`, `docs/core/TESTS.md`. touches: `cmd/theora/console/console.css.d/01-parts.css`, `00-tokens.css`, `02-base.css`, `04-sidebar.css`, `06-header.css`, `12-tables.css`, `14-detail.css`, `16-log.css`(모두 `cmd/theora/console/console.css.d/` 아래), `docs/core/design/18-console.md`, `docs/core/ui-design-standard.md`. deps: 없음.

   brief — why: 게이지·뱃지 같은 부분이 공통 색을 같이 써서 한 부분만 바꿀 수 없다. what: 부분마다 바꾸기 전 값을 기본값으로 갖는 전용 토큰이 있고, 실제 부품 규칙이 그것을 읽으며, 내장 테마 겉모습은 그대로다. how: 기존 `:root,[data-theme]` 파생 규칙 방식의 기본값 블록 하나와 기존 대비 판정 수식·조합을 쓴다.

2. **`surface-tokens` — 나머지 부품도 전용 색을 읽게 한다** (~280) — 읽을 절: 이 설계 §2·§8, DESIGN §3·§14·§18.9, UI 표준 §3.1·§3.9. Gaps: 1-4(떠 있는 표면·그래프·탭), 1-5, 1-6(컨텍스트·강도 슬라이더), 1-14. 범위: `18-settings-menus.css`·`22-providers.css`·`24-projects.css`·`30-models.css`·`32-bulk.css`·`36-graph.css`·`38-design.css`·`44-dense.css`·`46-controls.css`·`48-toolbar.css`·`52-touch.css`·`54-dialogs.css`의 부품 규칙(팝오버·메뉴 hover·대화상자·뒤 가림·툴팁·그래프·게이지·입력·체크박스·제공자 아이콘 등), `01-parts.css` 추가분.
   - 완료 조건 테스트 `TestThemeParts`에 (3)을 더한다: §2 적용 범위의 부품 규칙이 공통 부분 7개 토큰 밖의 공통 토큰을 직접 읽으면 실패한다. 이 Task 전 main에서는 실패하고 뒤에는 통과해야 한다.
   - 완료 조건 테스트 `TestThemeContrast`: 추가 부분(`popover`·`dialog` text 등)이 §2 대비 목록대로 통과한다.

   검사(checks): 위와 같은 argv. Allowed paths: Task 1과 같다. touches: `cmd/theora/console/console.css.d/01-parts.css`, `18-settings-menus.css`, `22-providers.css`, `24-projects.css`, `30-models.css`, `32-bulk.css`, `36-graph.css`, `38-design.css`, `44-dense.css`, `46-controls.css`, `48-toolbar.css`, `52-touch.css`, `54-dialogs.css`(모두 `cmd/theora/console/console.css.d/` 아래), `docs/core/design/18-console.md`, `docs/core/ui-design-standard.md`. deps: `part-tokens`.

   brief — why: 사용자는 팝오버·대화상자·토스트·툴팁·그래프·버튼 hover까지 모든 부분을 각자 바꾸기를 원한다. what: 적용 범위의 모든 부품 규칙이 부분 토큰을 읽고, 공통 색은 공통 부분 7개만 직접 쓰인다. how: Task 1과 같은 기본값 블록·검사에 나머지 CSS 조각을 옮긴다.

3. **`sample-parts` — 샘플을 콘솔 축소판으로 넓힌다** (~350, 번역 JSON 포함) — 읽을 절: 이 설계 §1-4(로고 판본)·§2·§3·§4-1·§9-8, DESIGN §3·§14·§18.2(로고 문장)·§18.9, UI 표준 §5, UI/UX 원칙. Gaps: 1-4, 1-7, 1-11(ConsoleTheme 샘플), 1-12. 완료 조건 테스트: `TestConsoleTheme`는 다음을 확인한다.
   - (a) `theme.js` 부분 표의 모든 부분이 샘플에 `data-part`로 정확히 한 번 있고, `01-parts.css`에 선언된 모든 `--p-*`가 부분 표의 어떤 역할이다.
   - (b) 공통 토큰 50개가 모두 공통 부분 역할이거나 어떤 부분 역할의 기본값이다.
   - (c) 중첩된 뱃지 위 pointerover는 바깥 행이 아니라 뱃지에 외곽선 class를 붙이고 이름표에 "막힘 뱃지"를 쓰며, pointerout은 둘 다 지운다.
   - (d) 샘플 요소는 포커스할 수 있다.

   `TestLanguageTheme`: en에서 부분 이름·이름표가 번역된다. `TestConsoleTables`: 샘플 표가 `theme-sample` 공통 틀을 유지한다. 이 Task에서는 목록 편집이 그대로 동작한다. 사이드바 가로 로고는 부분이 아니며, 실제 `.lockup`을 복제해 펼친 모습으로 둔다(§1-4·§2·§3·§9-8). 검사(checks): 위와 같은 argv. Allowed paths: `cmd/theora/console/theme.js`, `cmd/theora/console/console.css.d/58-theme-edit.css`, `cmd/theora/console/console.css.d/01-parts.css`, `core/lang/en/theme.json`, `core/lang/ja/theme.json`, `core/lang/zh-Hans/theme.json`, `core/lang/zh-Hant/theme.json`, `cmd/theora/console_theme_test.mjs`, `cmd/theora/language_theme_contract_test.go`, `cmd/theora/console_table_views_test.mjs`, `cmd/theora/console_dom_fixture.mjs`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`. touches: `cmd/theora/console/theme.js`, `cmd/theora/console/console.css.d/58-theme-edit.css`, `cmd/theora/console/console.css.d/01-parts.css`, `core/lang/en/theme.json`, `core/lang/ja/theme.json`, `core/lang/zh-Hans/theme.json`, `core/lang/zh-Hant/theme.json`, `docs/core/design/18-console.md`. deps: `surface-tokens`.

   brief — why: 목록을 없애려면 모든 색이 샘플 어딘가에 보여야 하고, 무엇을 누를지 보여야 한다. what: 실제 부품과 같은 규칙으로 그린 콘솔 축소판 샘플이 모든 부분을 담고 hover로 부분 이름을 보인다. 가로 로고는 실제와 같이 보이되 부분이 아니다. how: 기존 `sample()`과 `V.badge`·`V.tableFrame`·`V.eventChip`, 실제 마크업, 같은 부분 토큰을 읽는 떠 있는 표면 견본을 부분 표 하나로 그린다.

4. **`part-menu` — 샘플 부분을 눌러 그 색을 바꾼다** (~300) — 읽을 절: 이 설계 §4·§6·§7, DESIGN §3·§14·§18.9, UI 표준 §4·§5.10, UI/UX 원칙. Gaps: 1-1, 1-2, 1-3, 1-8(섞기 제거), 1-9, 1-10, 1-11(ConsoleTheme 편집), 1-12. 목록·`쓰인 곳`·`섞기` 제거는 리뷰가 diff로 확인하며 부재 단언 테스트는 두지 않는다(DESIGN §3.3). 완료 조건 테스트: `TestConsoleTheme`는 다음을 확인한다.
   - (a) '막힘 뱃지'를 누르거나 Enter를 누르면 배경·글자·아이콘 항목이 `--p-badge-blocked-bg/-text/-icon`에 대응해 열린다.
   - (b) 배경에서 hex를 입력하면 편집 맵의 `--p-badge-blocked-bg`만 바뀌고 `--blocked-bg`는 그대로이며, 저장 뒤 다시 와도 남는다.
   - (c) 글자 항목은 자동·검정·흰색만 있고 팔레트 본체를 열지 않는다.
   - (d) 자동 항목의 `공통 색 바꾸기`가 `--blocked-bg`를 편집한다. 리터럴 기본값 역할(뒤 가림)에는 그 버튼이 없다.
   - (e) Esc는 팔레트 → 메뉴 순으로 닫고 포커스가 메뉴 항목 → 부분으로 돌아간다.
   - (f) 샘플 밖 누름은 표면을 열지 않는다.
   - (g) 이전 섞기 값이 저장된 공통 토큰은 팔레트에서 직접·원문으로 보이고, 자동이 그 값을 지운다.
   - (h) 기존의 저장·삭제·복사·scheme·메뉴/viewport 연속성 단언은 유지한다.

   `TestLanguageTheme`: 메뉴·역할·공통 색 문구가 번역된다. 검사(checks): 위와 같은 argv. Allowed paths: Task 3과 같고 `docs/core/ui-design-standard.md`를 더한다. touches: `cmd/theora/console/theme.js`, `cmd/theora/console/console.css.d/58-theme-edit.css`, `core/lang/en/theme.json`, `core/lang/ja/theme.json`, `core/lang/zh-Hans/theme.json`, `core/lang/zh-Hant/theme.json`, `docs/core/design/18-console.md`, `docs/core/ui-design-standard.md`. deps: `sample-parts`.

   brief — why: 색을 바꾸려면 목록에서 줄을 찾아야 해서 직관적이지 않다. what: 샘플 부분을 누르면 역할 메뉴와 팔레트로 그 부분 전용 색이나 따르는 공통 색을 바꾸고, 목록은 사라진다. how: 기존 팔레트 popover·`placeSurface`·`update`·`cyclic`·`sourceText`를 목록 줄 대신 부분과 역할에 붙인다.

5. **`pick-link` — 다른 부분 색을 가져오거나 연결한다** (~240) — 읽을 절: 이 설계 §5·§7, DESIGN §3·§14·§18.2·§18.9, UI 표준 §5.10. Gaps: 1-8(가져오기·연결), 1-11(ConsoleTheme), 1-12, 1-13. 완료 조건 테스트: `TestConsoleTheme`는 다음을 확인한다.
   - (a) 링크 글자 팔레트(대상 `--p-link-text`)에서 가져오기를 고르고 주 버튼을 누른 뒤 `가져올 색` 메뉴에서 배경을 고르면, 링크 글자에 주 버튼 배경(`--p-primary-bg`)의 그 순간 값이 쓰이고 주 버튼 배경 값은 바뀌지 않는다. 그 뒤 주 버튼 배경을 다른 색으로 바꿔도 링크 글자는 그대로다.
   - (b) 반투명 원천은 대상에 `color-mix(… n%, transparent)`로 투명도를 유지해 쓴다.
   - (c) 역할이 하나인 원천은 메뉴 없이 바로 쓴다.
   - (d) Esc·샘플 밖 누름은 맵을 바꾸지 않고 모드를 끝낸다.
   - (e) 연결은 대상에 `var(--p-<원천>)`을 쓰고 원천 변경을 따른다.
   - (f) A→B 연결 뒤 B→A 연결은 `순환`으로 거부되고 맵은 그대로다.
   - (g) 공통 부분은 연결 원천이 되지 않는다.
   - (h) 같이 바뀜이 연결한 부분을 보인다.

   `TestHTTPBoundary`의 `ConsoleRoutesAndHeaders` 표: 격리된 `httptest` 요청으로 다음을 확인한다. 요구 동작이 없으면 404라 실패한다.
   - `/static/pipette.svg`가 200, `Content-Type: image/svg+xml`, 임베드한 파일과 같은 본문, CSP `default-src 'self'`·`no-store` 머리로 온다.
   - `/static/nope.svg`는 404다.

   `TestLanguageTheme`: 가져오기·연결 안내가 번역된다. 검사(checks): `go test ./cmd/theora -run "^(TestConsoleTheme|TestLanguageTheme|TestThemeContrast|TestThemeParts|TestLanguageTables|TestConsoleTables|TestLanguageSettings|TestHTTPBoundary)$" -count=1`. Allowed paths: `cmd/theora/console/theme.js`, `cmd/theora/console/console.css.d/58-theme-edit.css`, `cmd/theora/console/pipette.svg`, `cmd/theora/console_api.go`, `cmd/theora/console_contract_test.go`, `core/lang/en/theme.json`, `core/lang/ja/theme.json`, `core/lang/zh-Hans/theme.json`, `core/lang/zh-Hant/theme.json`, `cmd/theora/console_theme_test.mjs`, `cmd/theora/language_theme_contract_test.go`, `cmd/theora/console_dom_fixture.mjs`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`. touches: `cmd/theora/console/theme.js`, `cmd/theora/console/console.css.d/58-theme-edit.css`, `cmd/theora/console/pipette.svg`, `cmd/theora/console_api.go`, `core/lang/en/theme.json`, `core/lang/ja/theme.json`, `core/lang/zh-Hans/theme.json`, `core/lang/zh-Hant/theme.json`, `docs/core/design/18-console.md`. deps: `part-menu`.

   brief — why: 부분이 독립 색을 가지면 같은 색을 맞추거나 함께 바꾸는 손이 많이 든다. what: 스포이드 커서로 샘플의 다른 부분 색을 대상에 복사하거나, 연결로 그 색을 따르게 한다. how: Task 4의 부분 메뉴·팔레트와 기존 `update`·`cyclic`을 고르기 모드 하나로 잇고, 커서 그림은 기존 정적 자산 경로에 `.svg` MIME을 더해 같은 출처로 보낸다.
