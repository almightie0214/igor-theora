# Role·모델 탭을 사용 모델 절과 역할별 모델 절로 나눈다 (role-model-sections)

## 0. 결과

사용자 요청(2026-10-22, 설정 Role·모델 탭을 보며):

- "사용모델에 표가 둘 들어있어서 좀 알기 어려워. 섹션을 나누는게 좋겠어."
- "위에는 사용 가능 모델 중 사용 모델을 선택하는거고, 평소엔 접어놓자."
- "아래는 역할별 모델을 선택하는거고, 접히지 않아."

지금 Role·모델 탭은 `사용 모델` 절(`section#models-card`) 하나 뒤에 역할 표(`roleCards`)가 제목 없이 붙어, 두 표가 한 절 안에 있는 것처럼 보인다.

결과로 바꿀 것:

- **위 절 `사용 모델`** (지금 `#models-card`): 머리 줄 맨 앞에 접기 버튼(역할 표 그룹 머리와 같은 `icon-btn` + `chevron`, `aria-expanded`, aria-label `사용 모델 펼치기`/`사용 모델 접기`)을 두고 그 뒤에 제목·저장 표시를 둔다. **기본은 접힘**이다. 접히면 머리 줄과 `.model-error`만 보이고 설명 문단, 찾기·`쓰는 모델만`·`새 모델 갱신` 줄, `models` 표, `일치하는 모델 없음`은 숨는다(저장 오류는 접혀도 보인다). 접힘 상태는 페이지 메모리에만 두고, 탭을 다시 열거나 `paintShownModels` 재표시를 해도 유지된다(페이지를 새로 읽으면 다시 접힘). 접을 때 열린 편집 popover가 있으면 닫는다. 찾기·`쓰는 모델만`·편집 값·자동 저장 규칙은 그대로다.
- **아래 절 `역할별 모델`** (새 `section.settings-section#roles-card`): 제목 `역할별 모델`, 설명 한 줄 `역할마다 쓸 모델과 대체 순서를 고릅니다. 변경은 다음 run부터 적용됩니다.`, 그 아래 지금의 `roles` 표. 절 자체에는 접기 버튼이 없다. 역할 그룹 머리의 접기(기본 펼침)는 지금 그대로다.
- 두 절 사이는 다른 설정 절과 같은 `.settings-section` 구분선이다. 절 순서는 위 `사용 모델`, 아래 `역할별 모델`이다.
- 두 표의 열·그룹·정렬·드래그·저장 경로는 바꾸지 않는다.

확인:

1. `go test ./cmd/theora -run '^TestConsoleSettings$' -count=1` exit 0. `console_account_table_test.mjs`(settingsBrowser)에 더하는 시나리오:
   - Role·모델 탭을 열면 `#models-card`의 접기 버튼이 `aria-expanded="false"`이고 `models` 표·찾기 줄이 보이지 않으며, `#roles-card` 안에 `역할별 모델` 제목과 `data-table="roles"` 표가 있고 `#roles-card`에는 절 접기 버튼이 없다.
   - 접기 버튼을 누르면 표·찾기 줄이 보이고 `aria-expanded="true"`다. 그 뒤 `새 모델 갱신` 같은 재표시가 일어나도 펼침이 남는다. 다시 누르면 접히고, 열려 있던 편집 popover가 닫힌다.
   - 찾기 결과가 0건인 채 접고 재표시해도 `일치하는 모델 없음`이 보이지 않고, 다시 펼치면 보인다.
   - 기존 사용 모델 시나리오는 준비 단계에서 절을 펼친 뒤 그대로 통과한다.
2. 착륙 뒤 운영자: UI 재시작 뒤 Role·모델 탭을 1440×900·390×844 라이트·다크로 캡처해 접힌 위 절과 아래 절 제목·표를 본다. gate가 아니다.
3. 전체 검사는 gate가 한다.

## 1. 부족한 것

- 1-1. `views.js` `settings()`의 roles 탭 본문은 `shownModelsCard(...)+roleCards(...)`이고 `roleCards`는 표만 돌려줘 역할 표에 절·제목이 없다.
- 1-2. `shownModelsCard`에 접기 버튼·접힘 상태가 없고, `console.js` `state`에 그 값이 없어 `paintShownModels`의 `outerHTML` 재표시가 상태를 지킬 수 없다.
- 1-3. UI 표준 §5.2(`docs/core/ui-design-standard.md:225`)는 역할 표 그룹 머리만 적고 설정 절 머리의 접기를 적지 않는다. DESIGN §18.9 사용 모델 단락(`docs/core/design/18-console.md`의 "사용 모델은 공용 표 틀의 `models` 표다…")과 역할 표 단락이 두 절과 기본 접힘을 적지 않는다. TESTS.md ConsoleSettings 계약(`docs/core/TESTS.md:277`)도 마찬가지다.

## 2. Task

**`model-sections` — 사용 모델 절을 접고 역할 표를 자기 절로 옮긴다** — §0 전부. 부족한 것 1-1~1-3.

- `views.js`: `shownModelsCard`에 접힘 인자(`view.open`)와 머리 줄 접기 버튼, 접힘 때 숨길 부분의 `hidden`. `roleCards`가 `section#roles-card`(제목·설명·표)를 돌려준다.
- `console.js`: `state.modelsOpen`(기본 false), 접기 버튼 처리(재표시 없이 `hidden`·`aria-expanded`·aria-label과 `.chevron`의 `folded` 클래스만 바꾸고, 접을 때 편집 popover를 닫음), `settings()`·`paintShownModels`에 그 값을 넘긴다. `roleTable()` 등 `data-table="roles"` 선택자는 그대로 쓴다.
- CSS는 바꾸지 않는다. 접기 버튼은 기존 `icon-btn`·`chevron`과 `.settings-section>.row` 규칙을 그대로 쓴다.
- `cmd/theora/console_account_table_test.mjs`: §0 확인 1. 새 테스트 함수는 만들지 않는다.
- `docs/core/design/18-console.md` §18.9의 사용 모델·역할 표 단락에 두 절·기본 접힘·페이지 메모리, `docs/core/TESTS.md` ConsoleSettings 계약의 사용 모델 문장, `docs/core/ui-design-standard.md` §5.2 역할 표 그룹 머리 문장 곁에 설정 절 머리(접기 버튼 + 제목 + 저장 표시, 절 사이는 기존 `.settings-section` 구분선) 한 문장.
- 변경 허용 경로: `cmd/theora/console/views.js`, `cmd/theora/console/console.js`, `cmd/theora/console_account_table_test.mjs`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`, `docs/core/ui-design-standard.md`.
- touches: 위와 같다.
- 리뷰 전 필수 검사: `go test ./cmd/theora -run '^TestConsoleSettings$' -count=1`.
- 읽을 DESIGN 절: §18.9 역할·사용 모델 단락, UI 표준 §5.2 그룹 행·역할 표 그룹 머리(`docs/core/ui-design-standard.md:225`).
- 생산 변경 예상 약 30~50줄. deps: 없음.

## 3. 착륙 뒤 운영자 확인

- §0 확인 2. 캡처는 `.theora/evidence/role-model-sections/`에 남긴다.
