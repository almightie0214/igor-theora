# E2E spec 소유표 (`owners.json`)

`web/scripts/gate.mjs`의 `e2e` 하위 명령은 `owners.json`과 TypeScript 모듈 그래프로 Playwright 실행 범위를 좁힙니다.

## `owners.json` 형식

키는 라우트 화면 디렉터리 이름(`web/src/screens/<s>`의 `<s>`), 값은 실행 전체가 그 단일 라우트 화면 안에만 머무는 `web/e2e/` 하위 `.spec.ts` 파일 목록입니다.

- **표에 있는 spec**: 모든 이동과 마운트가 해당 라우트 화면 안에서만 일어나는 spec입니다.
  - `/settings/*` 전용 spec(`settings.spec.ts`, `accounts.spec.ts`, `assistant.spec.ts`, `roles-models.spec.ts`)은 모두 `SettingsScreen` 호스트와 내장 섹션을 마운트하므로 `settings` 아래에 둡니다.
  - `/`·`/design*`·`/goal/*`·`/task/*` 전용 spec(`workspace.spec.ts`, `chat*.spec.ts`, `log.spec.ts`)은 모두 `workspace/route.tsx` 아래에서 실행되므로 `workspace` 아래에 둡니다.
- **표에 없는 spec**: 여러 라우트 화면을 거치거나 전역 동작을 보는 spec(`board*`, `boot`, `decisions`, `detail`, `detail-return`, `gestures`, `graph`, `header`, `inbox`, `parity`, `push`, `shell`, `theme`, `uicheck-variants`)입니다. 후보 안 변경이면 좁혀진 실행에서도 항상 함께 돕니다. 전용 spec이 없는 화면 키는 표에 두지 않습니다(표에 없는 화면은 전체 e2e 실행).

## 좁히기 조건과 전체 실행

`web/src/screens/<s>/` 아래의 `.ts`·`.tsx` 파일이 다음 조건을 모두 만족하고 `<s>`가 `owners.json`에 있을 때만 `<s>`의 spec과 표에 없는 spec으로 좁힙니다.

1. 최상위 부작용이 없음(import·export·함수·클래스·타입·인터페이스·enum 선언, 또는 함수·화살표·리터럴·`as const`로만 초기화된 `const`·`let`; 배열·객체 리터럴은 재귀 검사).
2. `screens/<s>/route.tsx`와 그 파일이 직접 import하는 파일이 아니며, 전역 `import.meta.glob` 등록부 대상(`settings.tsx`·`detailTab.tsx` 등)도 아님.
3. 리터럴이 아닌 `import()`나 비 eager `import.meta.glob`(호출자·대상·하위 import 닫힘 포함)에 닿지 않고, 역방향 import를 따라가도 `screens/<s>/` 밖으로 나가는 간선이 `app/App.tsx`의 `route.tsx` glob뿐임.

CSS, `public/**`, `index.html`, 공용 모듈(`app/`·`shell/`·`header/`·`parts/`·`data/`), 다른 화면이 import하는 파일, `cmd/theora` Go·embed 의존, `owners.json` 자체 변경은 전체 e2e를 돌고 이유 파일을 출력합니다. 테스트 전용 파일과 `*.md`, 관련 없는 Go·문서 파일은 후보 밖이라 건너뜁니다.

## 새 화면이나 spec을 추가할 때

- 모든 탐색과 마운트가 한 라우트 화면 안에만 머무는 새 `.spec.ts`를 추가할 때만 `owners.json`의 해당 라우트 화면 배열에 파일 이름을 더합니다.
- 다른 라우트 화면으로 이동하거나 여러 화면·전역 셸·헤더·테마·제스처를 검증하는 spec은 `owners.json`에 넣지 않습니다.
- `owners.json`을 바꾸면 웹 gate 전체가 한 번 돕니다.
