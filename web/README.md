# 콘솔 개발

`theora ui`는 `web/`에서 빌드해 `cmd/theora/console/dist/`에 넣은 React·TypeScript 앱을 냅니다. 이 앱의 개발·검사는 운영 HOME 대신 `uicheck`가 만든 임시 HOME·fixture를 씁니다. Node.js 24 이상, npm, Go, 설치된 Edge·Chrome·Chromium이 필요합니다. 브라우저는 내려받지 않습니다.

개발 서버로 작업할 때는 `web/`에서 두 터미널을 씁니다.

```text
go -C .. run ./cmd/theora uicheck --serve 4174
```

```text
npm ci
npm run dev
```

운영 서빙을 그대로 확인하려면 빌드한 뒤 `uicheck --serve`에 바로 붙습니다.

```text
npm run build
go -C .. run ./cmd/theora uicheck --serve 4174
```

`npm run dev`는 Vite 루프백 주소에서 API·SSE·언어 모듈·아이콘·manifest와 쓰기 요청을 fixture로 넘깁니다. `/log`·`/status`의 원문 읽기도 보존하며 `/usage`는 HTML 문서 탐색과 원문 요청을 구분합니다. `THEORA_FIXTURE_PORT`는 개발 도구의 fixture 포트를 바꿀 때만 씁니다. `npm run build`의 출력은 `../cmd/theora/console/dist/`이며 `cmd/theora/console`에 내장됩니다.

`npm run check`는 `node --test scripts/limits.test.mjs`(실행기 시간 상한 해제 단언) → strict TypeScript → ESLint(React hooks·구조 상한·테스트 시간 상한 금지 포함) → Vitest/Testing Library/happy-dom → Vite build → Playwright 순서입니다. Playwright의 `globalSetup`(`e2e/global-setup.ts`)이 `test-results/uicheck/theora(.exe)`를 빌드해 자체 임시 포트의 `uicheck --serve <port>` 운영 서빙 서버를 띄우고 준비 줄(`uicheck: serving http://.../`)을 기다리며, 설치된 Chromium 계열 브라우저가 없으면 실패합니다. `e2e/test.ts`에서 `test`·`expect`를 가져오면 실패 trace·스크린샷·브라우저 콘솔 첨부가 `test-results/`에 남습니다. 테스트와 테스트 실행기에는 시간 상한을 두지 않으며(Vitest `testTimeout`·`hookTimeout: 0`, Playwright `timeout`·`expect.timeout: 0`, Testing Library `asyncUtilTimeout: 2147483647`, browser 테스트 `setDefaultTimeout(0)`·`setDefaultNavigationTimeout(0)`·`timeout: 0`), ESLint가 테스트 전용 파일과 설정의 아는 시간 상한 형태를 막습니다.

프로젝트 gate(`theora.gate.json`)는 `web/package-lock.json`이 바뀔 때만 `npm ci`를 다시 도는 `prepare`, 바뀐 경로에 맞는 선행 명령(`npm run build`·Go 빌드·정적 검사·`npm run typecheck`·`npm --prefix web run gate -- lint {changed-file}`), 관계도로 고른 테스트 실행기(Go·`scripts/*.test.mjs`의 `node-test`·Vitest 단위·Vitest browser), 테스트가 모두 통과한 뒤의 후행 명령(`npm --prefix web run gate -- <e2e|uicheck> {changed-file}`)을 차례로 실행합니다. `scripts/gate.mjs`는 `lint`·`e2e`·`uicheck` 세 하위 명령만 받으며 바뀐 파일과 앞 실패 단위 목록(`{changed-file}`)을 읽어 ESLint·Playwright·`uicheck`를 선택 실행합니다. `lint`는 정적 import 그래프에서 구한 테스트 전용 `src/` 파일이 `eslint.config.js`의 테스트 전용 glob에 모두 포함되는지도 함께 검사합니다. `e2e`·`uicheck`는 `core/codegraph/dist/ts_analyzer.mjs`가 없으면 먼저 빌드한 뒤 `cmd/e2eselect`를 호출해 `core/codegraph` 선언 단위 관계도와 전수 검증된 `e2e/owners.json`으로 실행 범위를 정합니다. 도달 대상이 없으면 건너뛰고(`e2e`는 잔여 JUnit 파일 정리 포함), 실행 대상이 있으면 내장 번들 두 개(`cmd/theora/console/dist/index.html`, `core/codegraph/dist/ts_analyzer.mjs`)를 보장한 뒤 선택된 spec 또는 전체 Playwright·`uicheck`를 실행합니다(세부는 `e2e/README.md`). Playwright는 JUnit 보고서(`test-results/junit/e2e.xml`)와 멈춘 단위 기록(`THEORA_UNIT_FILE`)을 남깁니다. 설정은 Node 24의 native TypeScript 로더로 읽고 도구 캐시는 `test-results/`에 두며 Vitest의 실행 순서 캐시는 끕니다.

`@playwright/test`는 `playwright-core`에 없는 테스트 실행기·fixture를 맡고, `@testing-library/dom`은 Testing Library의 peer입니다. `@types/*`는 strict 타입 검사에 필요한 선언입니다. 직접 의존성은 모두 판본을 고정했습니다.

## 화면 등록

`src/screens/<화면>/route.tsx`가 `Route` 객체를 default export합니다. 중앙 등록 파일은 고치지 않습니다.

```tsx
import { lazyScreen } from '../../app/route';
import type { Route } from '../../app/route';
export default {
  name: 'example',
  paths: ['/example'],
  ...lazyScreen(() => import('./ExampleScreen').then(m => m.ExampleScreen)),
} satisfies Route;
```

- 화면 코드는 지연 적재이고 첫 화면이 뜬 뒤 유휴 때 나머지 화면을 미리 받습니다.
- `name`은 고유해야 합니다. 문자열 `paths`는 정확히 일치하고 정규식은 `^`·`$`로 전체 경로를 한정합니다. 경로를 공유하면 `when(address)`로 분리합니다. 중복 소유는 오류입니다.
- `address.url`·`query`는 원본이고 `path`는 한 번 디코딩한 검색용 경로입니다. `/usage-view`는 `/usage`, 유효한 대화 ID는 정규화된 십진 문자열로 읽습니다. 없는 주소·잘못된 ID는 보존하되 일치하지 않습니다.
- `/task/<goal>/<task>` 주소의 목록 맥락(`address.list`)은 `from`이 `tasks`·`done`·`decisions`일 때만 성립합니다. 그 밖의 값(`workspace`·없음·알 수 없는 값)은 `address.list`가 비어 있으며 작업 공간이 맡습니다. 보드·Goal 보드·그래프는 `from=tasks`, 작업 이력은 `from=done`, 결정 목록은 `from=decisions` Task 주소를 각 목록 화면 안에서 받아 `PanelLayout`의 상세 자리에 공용 `RetainedTaskDetail`을 엽니다.
- `boardView`는 명시한 유효 `view` → history 항목에 남긴 보기 → localStorage `boardView` → `status` 순입니다. 직접 진입의 원본 query를 고치지 않습니다. 내부 보드 링크에는 유효 보기를 실체화합니다. 이력의 `view=done`은 `tasks`, 나머지는 `goals`로 읽고 내부 이력 링크에서 `sort`·`dir`·`goal`을 버립니다.
- 선택 프로젝트와 `source`는 구분됩니다. 사용량의 query `project`는 분석 필터이며 콘솔 선택과 별개입니다. `CurrentProjectContext`에 서버의 현재 프로젝트 ID를 넣습니다. 결정 목록은 명시 project(빈 값이면 현재) → 상세 source → 앞선 선택 → 현재 순으로 해석합니다.
- 실제 `href`를 사용합니다. 같은 출처의 등록된 링크만 앱 안에서 처리합니다. 명령형 이동은 `useNavigate()`의 `navigate(href, { replace: true })`(기본 push), 주소 읽기는 `useAddress()`입니다. 내부 대화 이동에는 누락된 project만 승계하고 결정 목록에서 Task로 갈 때는 `from`이 없을 때만 목록 맥락을 승계합니다. 직접 연 URL과 명시 값은 그대로 둡니다.
- 같은 Screen의 주소만 바뀌면 컴포넌트 인스턴스가 유지됩니다. 폼·메뉴·스크롤 등의 수명은 해당 화면이 소유합니다. 문구는 렌더 중 `t('기존 리터럴 id')`로 부릅니다. `/static/lang.js`가 준비된 뒤 첫 렌더를 합니다.
- 부품 CSS는 부품 옆에 두고 `styles/tokens.css`의 토큰만 읽습니다.
