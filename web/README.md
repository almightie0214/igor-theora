# 새 콘솔 개발

전환 Task 전까지 `theora ui`는 기존 콘솔을 냅니다. 이 앱의 개발·검사는 운영 HOME 대신 `uicheck`가 만든 임시 HOME·fixture를 씁니다. Node.js 24 이상, npm, Go, 설치된 Edge·Chrome·Chromium이 필요합니다. 브라우저는 내려받지 않습니다.

`web/`에서 두 터미널로 실행합니다.

```text
go -C .. run ./cmd/theora uicheck --serve 4174
```

```text
npm ci
npm run dev
# 또는 운영과 같은 CSP로 빌드 확인:
npm run build
npm run preview
```

Vite의 루프백 주소를 엽니다. dev·preview는 API·SSE·언어 모듈·아이콘·manifest와 쓰기 요청을 fixture로 넘깁니다. `/log`·`/status`의 원문 읽기도 보존하며 `/usage`는 HTML 문서 탐색과 원문 요청을 구분합니다. `THEORA_FIXTURE_PORT`는 개발 도구의 fixture 포트를 바꿀 때만 씁니다. 전환 전 빌드 출력은 `web/dist/`이며 바이너리에 들어가지 않습니다.

`npm run check`는 strict TypeScript → ESLint(React hooks·구조 상한 포함) → Vitest/Testing Library/happy-dom → Vite build → Playwright 순서입니다. Playwright가 자체 임시 포트의 fixture·preview 서버를 띄우고 설치된 Chromium 계열 브라우저가 없으면 실패합니다. `e2e/test.ts`에서 `test`·`expect`를 가져오면 실패 trace·스크린샷·브라우저 콘솔 첨부가 `test-results/`에 남습니다.

Go 웹 검사는 root 일반 파일·`src`·`e2e`·설치 의존성 전체를 직접 읽어 Go 성공 캐시의 입력으로 기록합니다. 새 파일의 디렉터리 멤버십도 읽습니다. 설정은 Node 24의 native TypeScript 로더로 읽고 도구 캐시는 `test-results/`에 두며 Vitest의 실행 순서 캐시는 끕니다. 검사 출력이 `node_modules` 입력을 바꾸어 성공 캐시를 매번 무효화하지 않기 위해서입니다.

`@playwright/test`는 `playwright-core`에 없는 테스트 실행기·webServer fixture를 맡고, `@testing-library/dom`은 Testing Library의 peer입니다. `@types/*`는 strict 타입 검사에 필요한 선언입니다. 직접 의존성은 모두 판본을 고정했습니다. 앱은 React Aria·Lucide를 사용할 수 있지만 아직 부품·화면은 만들지 않습니다.

## 화면 등록

`src/screens/<화면>/route.tsx`가 `Route` 객체를 default export합니다. 중앙 등록 파일은 고치지 않습니다.

```tsx
import type { Route, ScreenProps } from '../../app/route';
function Screen({ address }: ScreenProps) {
  return <main>{address.project}</main>;
}
export default { name: 'example', paths: ['/example'], Screen } satisfies Route;
```

- `name`은 고유해야 합니다. 문자열 `paths`는 정확히 일치하고 정규식은 `^`·`$`로 전체 경로를 한정합니다. 경로를 공유하면 `when(address)`로 분리합니다. 중복 소유는 오류입니다.
- `address.url`·`query`는 원본이고 `path`는 한 번 디코딩한 검색용 경로입니다. `/usage-view`는 `/usage`, 유효한 대화 ID는 정규화된 십진 문자열로 읽습니다. 없는 주소·잘못된 ID는 보존하되 일치하지 않습니다.
- `boardView`는 명시한 유효 `view` → history 항목에 남긴 보기 → localStorage `boardView` → `status` 순입니다. 직접 진입의 원본 query를 고치지 않습니다. 내부 보드 링크에는 유효 보기를 실체화합니다. 이력의 `view=done`은 `tasks`, 나머지는 `goals`로 읽고 내부 이력 링크에서 `sort`·`dir`·`goal`을 버립니다.
- 선택 프로젝트와 `source`는 구분됩니다. 사용량의 query `project`는 분석 필터이며 콘솔 선택과 별개입니다. `CurrentProjectContext`에 서버의 현재 프로젝트 ID를 넣습니다. 결정 목록은 명시 project(빈 값이면 현재) → 상세 source → 앞선 선택 → 현재 순으로 해석합니다.
- 실제 `href`를 사용합니다. 같은 출처의 등록된 링크만 앱 안에서 처리합니다. 명령형 이동은 `useNavigate()`의 `navigate(href, { replace: true })`(기본 push), 주소 읽기는 `useAddress()`입니다. 내부 대화 이동에는 누락된 project만 승계하고 결정 목록에서 Task로 갈 때는 `from`이 없을 때만 목록 맥락을 승계합니다. 직접 연 URL과 명시 값은 그대로 둡니다.
- 같은 Screen의 주소만 바뀌면 컴포넌트 인스턴스가 유지됩니다. 폼·메뉴·스크롤 등의 수명은 해당 화면이 소유합니다. 문구는 렌더 중 `t('기존 리터럴 id')`로 부릅니다. `/static/lang.js`가 준비된 뒤 첫 렌더를 합니다.

## 옛 시나리오 대응

옛 시나리오는 전환까지 남습니다. 이 Task가 화면·자료 기능을 이미 구현했다는 뜻은 아닙니다.

| 시나리오 | 동작 | 소유 Task |
| --- | --- | --- |
| `console_route_registry_test.mjs` 4–23 | 고유 등록, 내부 링크·직접 진입·뒤로 가기, 경로·query 해석. 전역 action 등록은 React handler로 대체 | web-base |
| `console_route_boot_test.mjs` 11–20, 43–103 | 첫 읽기 한 번, 실패 재시도, 이동·숨김 뒤 늦은 응답 폐기, 스트림 재개 | web-data·web-shell |
| `console_route_boot_test.mjs` 21–39 | 출처 이름·HTTPS issue 링크를 추가 GET 없이 갱신 | web-data·web-shell·web-projects·web-detail |
| `console_route_prefix_test.mjs` 11–65, 92–93 | 출처별 Goal 접두·기본 G·issue 닫기 경고. URL 접두가 아닌 표시 번호 | web-board·web-board-goal·web-graph·web-detail·web-history·web-usage·web-compare·web-projects |
| `console_route_prefix_test.mjs` 68–91, 95–115 | 접두 편집, 중복 저장 방지, 거절 시 입력 보존, 포커스 반환 | web-projects |
| `console_route_registry_test.mjs` 24–40 | 저장된 quota 복원, 이력의 독립 읽기 | web-header·web-history |

이 Task의 브라우저 스모크는 진입 화면·번역·strict CSP·같은 출처 요청·API/SSE 프록시·부팅 오류 복구만 확인합니다. 셸과 화면은 뒤 Task가 등록합니다. 부품 CSS는 부품 옆에 두고 토큰만 읽습니다. `styles/tokens.css`는 옛 `00-tokens.css`의 변수 정의와 scheme 선언만 옮겼습니다.
