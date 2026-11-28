# E2E spec 소유표 (`owners.json`)

`web/scripts/gate.mjs`의 `e2e`·`uicheck` 하위 명령은 저장소 선택기 `cmd/e2eselect`를 호출해 `core/codegraph` 선언 단위 관계도와 `owners.json`으로 실행 범위를 결정합니다.

## `owners.json` 형식

키는 `web/e2e/` 아래 `.spec.ts` 파일 이름, 값은 비어 있지 않은 유효 대상 배열(`Record<string, string[]>`)입니다.

```json
{
  "accounts.spec.ts": ["accounts"],
  "boot.spec.ts": ["boot", "usage", "workspace"],
  "compare.spec.ts": ["compare"],
  "log.spec.ts": ["log", "workspace"]
}
```

- **유효 대상(`validTargets`)**:
  - `"boot"`: 앱 부팅(`web/src/main.tsx`), 공통 셸·탐색·헤더·전역 서비스(`GestureServices`·`PushServices`·`ThemeServices`·`ComposeProvider`), 청크 적재, 공통 fixture 응답을 검증할 때 적습니다.
  - `<target>`: `web/src/screens/<target>/` 아래 `route.tsx`, `settings.tsx`, `detailTab.tsx` 중 하나 이상을 가진 화면·플러그인 디렉터리 이름입니다.
- **전수 1:1 검증**: 선택기는 실행할 때마다 디스크의 `web/e2e/*.spec.ts` 집합과 `owners.json` 키 집합이 정확히 일치하는지 검사합니다. 미등록 spec, 삭제된 spec 잔류, 빈 배열, 중복 대상, 유효하지 않은 대상 키가 하나라도 있으면 stderr에 원인을 쓰고 exit 1로 종료합니다.

## 선택과 전체 실행

- **선언 단위 도달**: 묶음 re-export·공유 모듈의 단일 선언, 단일 화면 컴포넌트·진입 파일·CSS(`@import` 닫힘 포함), 단일 설정 플러그인(`settings.tsx`), 단일 상세 탭(`detailTab.tsx`), 단일 번역 키, 단일 콘솔 API 핸들러 변경은 `core/codegraph` 선언 단위 관계도로 실제로 도달하는 대상의 spec만 실행합니다.
- **플러그인 등록부 경계**: 비삭제 플러그인 진입 파일 수정(`M`)은 호스트 등록부(`App.tsx`, `settings/contract.ts`, `detail/tabs.ts`)로 역전파하지 않습니다. 반대로 설정 호스트 프레임(`SettingsScreen.tsx`·`settings/contract.ts`) 변경은 모든 `settings.tsx` 대상을, 상세 호스트 프레임(`TaskDetail.tsx`·`detail/tabs.ts`) 변경은 모든 `detailTab.tsx` 대상을 함께 포함하며, 플러그인 진입 파일 삭제(`D`)는 호스트 검증으로 넓힙니다.
- **생략과 안전 확장**: 도달 대상이 없으면 `e2e`와 `uicheck` 모두 `skipped`로 건너뜁니다(`e2e`는 잔여 JUnit 파일 정리 포함). `--all`, gate·빌드·Playwright 설정, `web/src/styles/**`, `web/public/**`, `web/scripts/**`, `web/e2e/owners.json`, `web/e2e/global-setup.ts`, `web/e2e/chromium.ts`, `cmd/e2eselect/**`, 고아 CSS, 전역·미확인 서버 라우트 변경, spec으로 풀리지 않는 `U` 단위는 전체 실행으로 넓힙니다.

## 새 spec이나 화면을 추가·삭제할 때

- 새 `web/e2e/<name>.spec.ts`를 추가하면 그 spec이 `page.goto`·내부 링크·탭 전환으로 마운트하거나 DOM·응답을 단언하는 모든 `<target>`(및 앱 부팅·셸·헤더·전역 서비스·청크 적재 검증 시 `"boot"`)을 `owners.json`에 함께 등록합니다.
- `.spec.ts`를 삭제하면 `owners.json`의 해당 항목도 함께 제거합니다.
- `owners.json`을 변경하면 전체 e2e가 실행됩니다.
