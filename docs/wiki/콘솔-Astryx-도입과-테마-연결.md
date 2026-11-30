---
description: Astryx(@astryxdesign/core 0.7.16)를 콘솔에 들인 방식 - CSS 반입 순서, Theme 감싸개, Theora 테마 변수 연결, data-palette 이동, 번역·크기·모서리, 대비 검사, CSP 제약
---

# 콘솔의 Astryx 도입과 테마 연결

콘솔 틀([[콘솔-셸-옆-막대와-머리-줄]])은 Astryx 부품으로 그린다. 화면 안쪽 부품은 아직 Theora 부품이므로 둘이 섞여 있다. 이 페이지는 두 체계가 만나는 경계, 곧 반입·테마·크기·번역·검사를 설명한다. 앱 전체 구조는 [[콘솔]]에 있다.

## 판본과 반입

- `web/package.json`이 `@astryxdesign/core`·`@astryxdesign/theme-neutral` 0.7.16과 `@stylexjs/stylex` 0.19.0을 정확한 판으로 고정한다. 판 올리기는 따로 Goal로 한다(이 Goal은 상한도 정하지 않았다).
- 빌드된 CSS를 쓰므로 StyleX 빌드 설정은 없다. `web/src/main.tsx`가 순서대로 불러온다: `@astryxdesign/core/astryx.css` → `@astryxdesign/theme-neutral/theme.css` → `styles/tokens.css` → `styles/astryx-tokens.css` → `styles/base.css`. Astryx `reset.css`는 쓰지 않고 문서 기본은 `base.css`가 맡는다. 빌드는 CSS를 한 스타일시트로 둔다(`cssCodeSplit: false`).
- Astryx의 실행 중 `defineTheme` 테마는 쓰지 않는다. 콘솔의 `Content-Security-Policy`가 `default-src 'self'`라([[콘솔#서버 구조]]) Astryx `Theme`가 빌드되지 않은 테마의 CSS를 `<style>` 태그로 주입하면 막힌다. 빌드된 `neutralTheme`(`@astryxdesign/theme-neutral/built`)는 주입을 건너뛴다.
- 같은 이유로 인라인 스타일을 주입하려는 두 곳(react-aria `usePress`, Astryx Layer 슬라이드 규칙)의 규칙은 별도 스타일시트로 둔다: `Shell.tsx`가 `web/src/shell/pressable.css`·`web/src/shell/astryx-slide-rules.css`를 `?url&no-inline`으로 `<link>`에 걸고 id(`react-aria-pressable-style`, `astryx-layer-slide-rules`)를 Astryx·react-aria가 알아보는 값으로 맞춘다. 위반이 나는지는 `web/e2e/boot.spec.ts`의 "CSP 위반·외부 요청·콘솔 오류 없음" 검사가 지킨다.

## 앱 뿌리: `AstryxRoot`

`web/src/app/AstryxRoot.tsx`가 `RoutedApp`의 가장 바깥에서 `InternationalizationProvider`와 빌드된 `Theme`(`neutralTheme`) 하나를 둔다.

- **`mode`는 Theora 테마의 scheme(`light`/`dark`)이다.** `useSyncExternalStore(subscribeThemeScheme, themeScheme)`가 `web/src/app/theme.ts`의 `applyThemeValue`가 알리는 scheme을 따라간다.
- **번역은 언어 하나만 받는다.** `astryxLocale(langCode)`가 콘솔 언어를 `en`·`ja-JP`·`ko-KR`·`zh-CN`·`zh-TW`로 옮기고, `en`이 아니면 그 언어의 `@astryxdesign/core/locales/*.generated.js`를 동적 `import`로 받는다(`loadAstryxMessages`). 받기 전과 실패 때는 Astryx 기본(en)이다. 시제품은 `ko-KR` 고정이었으나 콘솔 언어가 다섯이라 따라가게 했다. 테스트가 loader를 주입한다(`web/src/app/AstryxRoot.test.tsx`).

## 테마 속성 이름: `data-theme`은 Astryx, `data-palette`는 Theora

Theora는 `<html>`의 `data-theme`에 테마 이름을 썼는데, Astryx 루트 `Theme`도 같은 속성에 light/dark를 쓰고 system 모드와 unmount에서는 지운다. 그대로 두면 Theora 테마 선택자가 깨진다. 그래서 Theora의 테마 이름은 `data-palette`로 옮겼다(`data-scheme`은 그대로).

- 주인: `applyThemeValue`(`web/src/app/theme.ts`)가 `root.dataset.palette`와 `root.dataset.scheme`을 쓴다. `web/index.html`, 테마 코드(`web/src/screens/theme/`), `tokens.css`와 부품 CSS의 테마 블록·파생 규칙 선택자가 모두 `[data-palette=…]`다. 사용자 테마를 "CSS로 복사"하는 글도 같은 속성을 쓴다. 저장된 사용자 테마(`localStorage`의 `customThemes`)에는 속성 이름이 없어 옮길 자료가 없다.
- 규칙 문서: `docs/core/ui-design-standard.md` §3.1이 `data-palette`를 계약으로 적는다. 이 속성을 `data-theme`으로 되돌리거나 새 CSS에서 `data-theme`을 Theora 테마로 읽으면 Astryx 루트와 충돌한다.

## 토큰 연결: `astryx-tokens.css`

`web/src/styles/astryx-tokens.css`는 Astryx 의미 토큰을 Theora 변수에 잇는다. 28개 기본 테마와 사용자 테마(CSSOM으로 붙는 변수, `theme.ts`의 `applyVariables`)가 따로 손대지 않아도 Astryx 부품에 적용된다.

- **선택자는 `:root, [data-palette], [data-astryx-theme]`다.** Theora 변수는 `<html>`에서 정해지고 Astryx 토큰은 `Theme` 감싸개와 포털에서 정해지므로, 둘 다에서 Theora 값으로 풀리려면 neutral 테마 CSS보다 **뒤에** 불러오고 그 선택자를 이기는 선택자에 둬야 한다.
- 연결: 바탕(`--color-background-body`←`--bg-sub`, surface←`--bg`), 선(`--color-border`←`--line`, 강조선←`--line-strong`), 글자·아이콘(`--text`·`--text-sub`·`--muted`), 강조(`--color-accent`←`--accent-fill`, `--color-on-accent`←`--on-accent`, 강조 글자←`--accent-text`), 상태(성공←`--done`, 경고←`--warn`, 오류←`--blocked`, 정보←`--ready`와 각 `-bg`·`-label`·`-icon`). 글꼴은 Pretendard·JetBrains Mono다.
- 상태 색 대응: 완료→성공, 답 대기→경고, 막힘→오류, 준비→정보, 대기→중립. 실행 중은 강조색 점(깜박임)과 글자다.
- **면 위 표시는 `--accent-ring`으로 돌린다.** Astryx는 `--color-accent`를 버튼 채움(`--accent-fill`+`--on-accent`)과 면 위 표시(선택 탭 밑줄, 깜박이는 실행 중 점)에 함께 쓴다. 후자는 `.astryx-tab-indicator[data-selected="selected"]`와 `.astryx-status-dot[data-variant="accent"]`에서만 `--color-accent`를 `--accent-ring`으로 바꿔, 모든 테마에서 면과 3:1을 지키게 한다.
- **neutral의 일반 문서 리셋을 되돌린다.** 빌드된 `theme.css`는 토큰 외에 `@layer reset` 안에서 `h1…h6`·`p`·`small`·`code`·`pre`·`hr`의 글꼴·크기·줄 높이·색·테두리를 직접 지정한다. 앱 루트 `Theme` 경계가 이를 막지 않아 아직 Theora 부품인 요소의 상속(예: `.surface-markdown p`의 14px/23px, `.chat-system > p`의 12px/`--muted`)이 덮였다(리뷰 교훈). 그래서 `astryx-tokens.css`가 `@layer reset, astryx-base, astryx-theme;` 순서를 선언하고 `[data-astryx-theme="neutral"] :where(h1, …, hr)`에 `all: revert-layer`를 둔다. `web/e2e/boot.spec.ts`가 실제 Chromium으로 "Theora 단락·보조 문구 스타일이 유지된다"와 Astryx `body`가 14px/20px인지를 지킨다. 같은 원인으로 새 Astryx CSS를 들일 때는 전역 요소 선택자·`@layer`가 Theora 상속을 덮지 않는지 먼저 본다.

## 크기와 모서리

- **컨트롤 높이.** 기본은 촘촘하게 28·32(운영자 결정)이며 Astryx 높이 토큰을 그대로 쓴다. 손가락 기기(`(hover: none), (pointer: coarse)`)에서는 같은 파일의 media 규칙이 `--size-element-sm`·`--size-element-md`를 44px로 올린다.
- **본문 글자 14.** `--fs-md`·`--fs-read`가 14이다(`web/src/styles/tokens.css`).
- **모서리.** `--r-sm` 6, `--r-md` 10, `--r-lg` 12. Astryx의 작은 부품(배지·툴팁) 6, 누르는 것 10, 카드 12와 맞췄고(`web/e2e/boot.spec.ts`가 `--radius-inner`·`--radius-element`·`--radius-container`를 6·10·12로 확인한다), 안쪽 Theora 화면도 토큰이 바뀌어 곧바로 10·12다.
- **모양 규칙의 적용 범위.** Astryx 부품은 Astryx 모양(밑줄 탭, 알약 숫자 배지, 머리 줄 알약 상태, 스위치)을 쓰고 아직 옮기지 않은 Theora 부품은 `docs/core/ui-design-standard.md` §5가 적는 지금 모양(바탕색 탭, 모서리 작은 숫자 배지, 표 안의 점+글자 상태)을 쓴다. 표·요약 안 상태는 점과 글자이고 머리 줄 상태 하나만 알약이다. 탭 모양 차이는 화면 안쪽을 옮기는 뒤 Goal까지 받아들이기로 한 것이다(운영자 결정 카드).

## 대비 검사

`web/src/theme-contrast.test.ts`는 Theora 변수 조합에 더해 `astryx-tokens.css`의 연결(`parseAstryxBindings`)을 읽어 Astryx 부품이 쓰는 조합을 28개 테마마다 확인한다(`checkAstryxContrast`).

- 연결된 값이 모두 Theora 변수로 풀리는지(`assertAstryxMappedToTheora`), 없는 변수를 가리키지 않는지.
- 바탕(surface·body) 위에서 비활성·오류·성공·정보·경고 글자 4.5:1, 강조선·아이콘·테두리 3:1, 회색 면 글자, 상태 muted 면과 그 글자 4.5:1, 호버·눌림·중립·강조 muted 겹침 면 위 기본·보조·강조 글자 4.5:1과 초점 윤곽 3:1.
- 카드·팝오버·muted 면 위 글자 4.5:1, 채움 위 글자(`on-accent`/`accent`, 상태 넷) 4.5:1.
- 선택 탭 밑줄과 깜박이는 실행 중 점이 면과 3:1(`astryxSurfaceAccentIndicators`). 이 표시의 덮어쓰기 규칙이 CSS에서 빠지면 검사가 실패한다.
- 통과하지 못한 테마는 `tokens.css`의 그 테마 값을 고친다(설계 결정).

이 위키를 쓰며 검사를 실행하지 않았다.

## 크기 예산

설계는 Astryx 미리 빌드된 CSS를 약 292KB, neutral 테마를 약 28KB, 기존 자체 CSS를 약 180KB로 적었고(운영자 초안의 실측) 이 Goal은 크기 상한을 새로 정하지 않았다. 반입 전후 빌드 산출물 크기 측정은 둘째 Task의 보고 몫이었고 이 위키는 그 수치를 읽지 못했다.
