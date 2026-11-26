# Goal별 보드

- `BoardScreen`의 기본 Goal 본문이다. 보기·검색 대기의 Activity 경계가 접힘·상태 필터를 보존하고 숨은 조회 effect를 멈춘다.
- `projection.ts`는 기존 `boardData`로 열린 머리·전체 Task·서버 검색 matches를 투영한다. 상태별 본문의 미완료 `tasks`만으로 Goal 자식을 만들지 않는다. 신원은 항상 프로젝트/Goal/Task다.
- 끝난 띠의 수·상태 개수는 snapshot `finished` 요약을 쓴다. 펼침 또는 완료/막힘 필터가 머리를 요구할 때만 기존 `FinishedHeadsCache`의 `/api/project-board?finished=1` 읽기를 사용한다. 프로젝트별 이전 revision·조회 수요·띠 열림 전이를 대조하며 형제 프로젝트 조작은 변하지 않은 실패를 재시도하지 않는다. `rev`만 머리를 무효화하며, 실패는 해당 띠를 다시 접고 펼쳐 재시도한다. 재조회 중 마지막 성공 행을 남기되 재열린 Goal과 끝난 수 0은 현재 snapshot이 우선한다.
- 끝난 Goal 자식은 펼칠 때 `/api/goal-tasks/<id>`로 읽는다. Goal key·revision마다 진행 중 요청을 소유하고 demand 집합과 대조해 빠지거나 무효화된 요청만 취소한다. 형제 Goal의 조작은 기존 읽기·성공·실패를 다시 시작하지 않는다. 완료 Goal의 성공은 접힘 왕복에도 재사용하고 닫힌 Goal은 출처 revision으로 재검증한다. 숨김·접힘은 해당 Task 읽기의 publication 권한을 취소한다. 오류 원문과 마지막 성공 시각을 해당 표 구간에 남긴다.
- `DataTable`과 같은 config의 `useTablePreferences`가 정렬의 정본이다. ID는 열린/끝난 구간과 프로젝트 경계 안에서 Goal 묶음만 이동한다. 자식은 번호 오름차순이며, 제목·상태만 공용 표가 자식 정렬한다. 필터는 고정 상태 여섯 값·다중 선택·0개 선택·지우기를 제공한다.
- 빈 표는 전체 관측 성공·실제 읽는 중·종료된 미확인/부분 관측을 구분한다. 조회가 끝났어도 전체 자료를 확인하지 못했으면 확정 0개나 로딩으로 표시하지 않는다.
- 공용 `TableGroup.collapsible: false`는 자식 없는 전폭 안내에만 쓴다. 안내 키는 실제 머리 키와 다르고 접힘 저장·행 선택·실행 대상이 아니다. 전체 0행은 공용 `emptyState`를 쓴다. 상태 선택 목록은 화면 안에서 React Aria로 조립하고 선행 Goal 필터 CSS를 재사용했다.
- 제목과 Goal 링크는 작업 공간을 열어 전체 이름을 읽는 길이다. Task는 기존 행 동작·실행 확인 부품을 사용하고 행/제목/행 동작에서 `boardTaskHref`의 `from=tasks` 상세 주소로 이동한다. 상세 본문은 `BoardScreen`의 `PanelLayout`이 공용 `RetainedTaskDetail`로 연다.

## 옛 기능 대응

| `30-goal-board.js` 기능 | 새 검사 |
| --- | --- |
| Goal 머리·출처·전체 자식·대기·priority 표시 | `GoalBoard.test.tsx` |
| Goal/프로젝트/끝난 띠 접힘, 기본 접힘과 영속 프로젝트 접힘 | `GoalBoard.test.tsx`, `Finished.test.tsx` |
| ID 3상태·제목/상태 자식 정렬·프로젝트 경계 | `GoalBoard.test.tsx`, `Finished.test.tsx` |
| 끝난 머리 지연 읽기·rev·오류·재펼침·상태 요약 개수 | `Finished.test.tsx` |
| 완료/닫힘 자식 읽기·실패·늦은 응답·숨김 복귀 | `Finished.test.tsx` |
| 서버 검색의 끝난 머리/일치 행 보충·검색 0개 | `Search.test.tsx` |
| 보기/상세 왕복·SSE 메뉴/포커스·임시 조건 초기화 | `GoalBoard.test.tsx`, `Search.test.tsx` |
| 실제 주소의 키보드 접힘·상세 복귀·터치 상태 필터 | `web/e2e/board-goal.spec.ts` |

우선순위 패널·넣기/빼기·순서 저장/끌기는 선행 경계와 검토자 확인에 따라 `web-board-drag`에 남긴다. 동작 없는 버튼은 두지 않는다. 그래프 코드는 기존 그래프 화면을 재사용하며 이 폴더에서 복제하지 않는다. 원본 JS·서버 API·운영 자료는 바꾸지 않았다.

웹 종합 검사는 엔진 gate(`theora.gate.json`의 웹 gate 명령) 몫이다. 구현자 검사는 변경 테스트·변경 경로 lint·타입 검사·빌드·해당 e2e로 제한한다. 실제 기기·Safari·보조기기 사용감과 최종 화면 대조는 자동 동작 검사와 별개다.
