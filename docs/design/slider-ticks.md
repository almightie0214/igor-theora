# 단계 슬라이더의 눈금 점이 각 단계 위치에 찍힌다 (slider-ticks)

## 0. 결과

사용자 요청(2026-10-19, settings-steady 착륙 뒤 화면 확인): 강도 슬라이더 가운데 찍힌 점들이 의미가 없다. 점이 한 칸의 표식이 되어야 한다.

- 단계 슬라이더(역할 행·설계·비서의 강도. 비교 arm은 `<select>`라 대상 아님)의 눈금 점은 단계마다 하나씩, 손잡이가 그 단계 값일 때 손잡이 중심이 놓이는 자리에 찍힌다. 5단계면 점 5개, 3단계면 3개다.
- 채움은 손잡이 중심까지다.
- 확인: 콘솔 JS 실행 테스트에서 단계 수와 현재 index가 슬라이더 CSS 변수로 설정되고, CSS 규칙이 아래 §2 식을 쓴다. 실제 렌더는 착륙 뒤 운영자가 화면으로 본다.

### 관측 (2026-10-19, 이 세션)

- `console.css` `.effort-control input`의 점은 `radial-gradient(circle, …) left center / var(--tick) 4px repeat-x`이고 `--tick`은 `100%/(단계-1)`이다(`console.js` roleEffort, `design.js` 702). 점이 각 타일 가운데에 그려지므로 단계 사이(`(i+0.5)·W/(n-1)`)에 찍히고 n-1개뿐이다.
- 손잡이 지름 12px, 폭 W=120px이라 단계 i의 손잡이 중심은 `6px + i·(W−12px)/(n−1)`이다. 채움 `--fill`은 `i/(n−1)·100%`라 손잡이 중심과도 조금 어긋난다.
- 이 세션에서 아래 식을 독립 HTML로 Chromium 렌더해 5·4·3단계 모두 점이 손잡이 중심과 겹치고 채움이 손잡이 중심에서 끝나는 것을 확인했다.

```css
background:
  radial-gradient(circle at 2px 50%, var(--line-strong) 2px, transparent 2px) 4px 50% / calc((100% - 12px) / var(--gaps,1)) 4px repeat-x,
  linear-gradient(to right, var(--accent) calc(6px + (100% - 12px) * var(--at,0) / var(--gaps,1)), var(--line) 0);
```

## 1. 부족한 것

1. 눈금 점 위치가 단계 위치와 다르고 하나 모자란다.
2. 같은 CSS 변수 설정이 `console.js`·`design.js`에 따로 있다.

## 2. Task

### slider-ticks — 눈금 점과 채움을 단계 위치에 맞춘다

읽을 것: 본 설계 §0~1, UI 표준 `docs/core/ui-design-standard.md` §5.9.

- `console.css` `.effort-control input`의 background를 §0의 식으로 바꾼다. `--gaps`는 단계 수−1(최소 1), `--at`은 현재 index(0 이상)이다. 타일 폭이 `(W−12px)/gaps`이고 점이 타일 왼쪽 2px에 있으며 시작 offset이 4px이라 점 중심이 `6px + i·(W−12px)/gaps`에 놓인다. 마지막 점 뒤 타일은 폭 밖이다.
- `--tick`·`--fill` 대신 `--gaps`·`--at`을 쓴다. 두 값을 정하는 작은 함수 하나를 `views.js`에 두고 `console.js` roleEffort(역할 행)와 `design.js` 설계·비서 슬라이더가 같이 쓴다. 단계가 하나 이하면(두 경로 모두 `max="0"`) `--gaps` 1, `--at` 0이고, CSS `.effort-control input[max="0"]{background-repeat:no-repeat}`로 점은 왼쪽 끝(손잡이 자리) 하나만 보인다. 비활성 여부는 지금 규칙(단계 없음이면 비활성)을 바꾸지 않는다.
- UI 표준 §5.9에 "눈금 점은 단계마다 하나, 손잡이 중심 자리. 채움은 손잡이 중심까지"를 더한다.
- 생산 변경 약 ±10줄. 새 dependency·설정은 더하지 않는다.

테스트:
- `--tick`·`--fill`을 단정하는 기존 `.mjs` 검사가 있으면 `--gaps`·`--at`으로 바꾼다. 역할 행과 설계 슬라이더 하나씩 단계 수·index를 바꿨을 때 두 변수가 맞는지 단정한다. 렌더 픽셀 검사는 더하지 않는다. 전체 검사는 gate가 한다.

변경 허용 경로:
- `cmd/theora/console/console.css`
- `cmd/theora/console/console.js`
- `cmd/theora/console/design.js`
- `cmd/theora/console/views.js`
- `cmd/theora/console_rows_test.mjs`
- `cmd/theora/console_account_table_test.mjs`
- `cmd/theora/console_assistant_test.mjs`
- `docs/core/ui-design-standard.md`

touches: `cmd/theora/console/console.css`, `cmd/theora/console/console.js`, `cmd/theora/console/design.js`, `cmd/theora/console/views.js`, `docs/core/ui-design-standard.md`. deps: 없음.

완료 조건:
- 실제 `console.js`·`design.js` 실행에서 5단계 index 1이면 `--gaps` 4·`--at` 1, 4단계 index 3이면 `--gaps` 3·`--at` 3, 단계 없음이면 `--gaps` 1·`--at` 0이다.
- `console.css`의 `.effort-control input` background가 §0 식이고 `[max="0"]` no-repeat 규칙이 있으며 `--tick`·`--fill` 참조가 남지 않는다.

brief — 왜: 눈금 점이 타일 가운데에 그려져 단계 사이에 찍히고 하나 모자라 단계 표식 역할을 못 한다. 무엇을: 점을 단계마다 손잡이 중심 자리에, 채움을 손잡이 중심까지 그린다. 어떻게: CSS background를 손잡이 폭을 뺀 타일 식으로 바꾸고, 단계 수·index를 `--gaps`·`--at`으로 넣는 공용 함수를 두 화면이 쓴다.

## 3. 착륙 뒤 운영자 확인

- 재빌드 뒤 설정 `Role·모델` 탭과 비서 화면에서 5단계(Claude·Codex)·4단계(grok) 슬라이더의 점이 손잡이 자리와 겹치는지 화면으로 본다.
