# 공용 표

`DataTable`은 React Aria Table의 행·셀 탐색, 선택, 정렬 접근성과 `ColumnResizer`의 입력 수명을 사용합니다. 열 경계의 짝 계산·맞춤·저장 정책은 `widths.ts`, 조작 시작값과 취소는 `resize.ts`가 소유합니다. 새 npm 의존성이나 옛 콘솔 import는 없습니다.

- `columns`: 고유 `id`, 번역한 `label`, `minWidth`, 선택적 기본 `width`, `render(value)`를 공급합니다. `sortValue(value)`가 있는 열만 정렬됩니다. 표시값과 다른 숫자·시각 등은 원시 정렬값을 공급합니다. `firstDirection`은 기본 오름차순입니다.
- `room`: 남는 폭을 받는 열입니다. `saved`: 영속 저장할 열 id입니다. 남는 폭 열은 넣지 않습니다. `widthKey`가 같은 보기들은 저장할 열 폭을 공유합니다. `memory="page"`는 동적 비교·Markdown 표처럼 현재 열/머리 구성별 페이지 메모리만 씁니다.
- `items`: `{id, textValue, value}` 행과 `{type:'group', id, label, rows}` 그룹을 공급합니다. 갱신은 불변 자료로, 바뀌지 않은 행 객체와 고유 id를 유지합니다. 그룹 id도 전체 표에서 고유해야 합니다. 그룹 사이를 넘지 않고 각 구간 안에서만 정렬합니다.
- 그룹의 `leading`, `count`, `actions`는 점·개수·동작 자리입니다. 기본 머리는 전 열을 덮습니다. `cells`를 주면 첫 열에 접기 버튼을, 다른 열에 그 id의 내용을 놓아 Goal 머리도 자식과 같은 열을 씁니다.
- `kind="id|title|number|meta|actions"`는 셀 역할의 모양입니다. 행 메뉴는 `actions` 열의 `render`에 공용 부품으로 넣습니다. `headerActions`는 정렬과 별개인 필터 등의 자리입니다. 줄인 내용 전문으로 가는 링크·상세·펼쳐 읽기는 화면이 공급합니다.
- 셸에서 페이지 수명의 `new TablePreferences()` 하나를 `TablePreferencesProvider`에 공급합니다. 프로젝트 선택 변경에는 `resetOrders()`를 호출합니다. SSE 갱신에는 초기화하지 않습니다. 정렬은 새로고침 뒤 남기지 않습니다. Provider 없이도 한 표 인스턴스 안에서는 동작합니다.
- 선택은 `selectionMode`, `selectedKeys`, `onSelectionChange`로 제어할 수 있습니다. 주소 이동 뒤 선택·스크롤 복원은 화면의 탐색 맥락에서 소유합니다. 같은 표 인스턴스의 행 갱신은 DOM과 스크롤 영역을 교체하지 않습니다.
- `SectionHeader`는 제목·설명·오른쪽 동작을 가진 절 머리입니다. 실제 동작은 `controls` 부품을 공급합니다.

## 옛 시나리오 대응

- `console_table_test.mjs`: 폭 읽기/맞춤/머리 최소폭/콘텐츠 상한/남는 폭 열/오른쪽 짝/최소폭 이후 넘침/반전/저장 키/페이지 메모리 → `widths.test.ts`, `preferences.test.ts`, `Resize.test.tsx`.
- 같은 파일의 pointer·키보드 확정, Esc·pointercancel 복원, 드래그 후 클릭, 재그리기 중 조작 → `Resize.test.tsx`. happy-dom에 없는 이벤트 `pageX/pageY`만 실제 PointerEvent에 공급하며 DOM 모형을 만들지 않습니다.
- 같은 파일의 숫자·문자 정렬, 동점 순서, 세 번째 누름 원래 순서, 갱신 뒤 정렬, 그룹 경계 → `DataTable.test.tsx`.
- `console_table_views_test.mjs`의 화면별 열 정의·서식·링크·Markdown 원문 신원·초안 명세 펼침은 해당 화면 Task가 공급할 몫입니다. 이 부품에서는 원시 정렬값·동작/필터 자리·공유 폭·그룹 경계를 검사합니다.
- `console_table_contract_test.go`는 옛 JS 테스트 자료 복사 helper이며 새 표에는 Go 실행이나 DOM fixture를 추가하지 않습니다.

부품 테스트는 CSS 글자·치수·색을 단언하지 않습니다. 실제 모양·터치·보조기기 검수와 Goal 전체의 옛/새 200행 성능 대조는 이 부품의 happy-dom 검사 통과와 구분합니다.
