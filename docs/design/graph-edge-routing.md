# 그래프 연결선과 화살표를 또렷하게 한다 (graph-edge-routing)

Task 그래프는 연결 관계에 맞춰 노드를 자동 배치하고, 필요한 Goal 안에서만 가로 스크롤하며, 완료된 연결을 구분하고 이어진 화살표와 중립 카드 테두리로 출발·도착을 읽기 쉽게 한다.

## 0. 결과

사용자 요청(2026-10-15): 첨부한 G-169 그래프에서 노드 뒤로 지나가 출발·도착을 알기 어려운 엣지와 몸통·머리가 떨어져 보이는 화살표를 고치고, 카드 한 변만 색으로 강조하는 장식을 없앤다.

추가 결정: 사용자에게 기존 설계의 등록·진행 승인을 받았다. 완료된 Task 사이의 연결 색도 구분하고, 복잡한 우회선보다 노드 위치 조정을 우선하며, 가로 스크롤은 Goal별로 둔다. 드래그 포함 여부에 사용자는 **자동 배치부터 개선**을 선택했다. 이번 범위에 수동 배치·위치 저장은 없다.

- 연결선은 출발·도착 카드를 제외한 카드 내부를 통과하지 않는다. 여러 열을 건너뛰거나 Goal 사이를 잇는 연결에도 적용한다.
- 의존 화살표는 목적지 카드 바깥에서 몸통과 이어지며, 선과 머리의 색과 방향이 일치한다. 파일 대기 선은 기존대로 화살표가 없다.
- 카드의 네 변은 동일한 중립 테두리다. 상태는 기존 텍스트·점 배지로 읽고, 검색·선택·키보드 포커스 표시를 유지한다.
- 의존 선의 양 끝 Task가 모두 `done`이면 선·화살표를 같은 차분한 녹색으로 표시한다. 한쪽만 done이거나 closed이면 완료 연결로 처리하지 않는다. 교차 Goal의 점선 의미는 유지하고 파일 대기 선은 이 색 구분에서 제외한다.
- 연결된 노드를 가능한 같은 행·가까운 행에 놓아 교차와 우회를 줄인다. 상태만 변하는 갱신에서 노드가 재배치되지 않는다.
- 각 Goal은 독립된 가로 스크롤 영역이다. 짧은 Goal은 불필요하게 넓어지지 않고 페이지 전체가 그래프 폭 때문에 가로로 넘치지 않는다. 다른 Goal의 선행·대기 Task는 소비 Goal 안의 출처가 명시된 참조 카드로 연결한다.
- 착륙 뒤 필수 운영 검증: 운영 세션이 fixture를 실제 렌더링해 카드 침범 여부, 화살표 끝점·방향·색상과 카드 테두리를 검사한다. 인접 열, 건너뛴 열, 분기·합류, Goal 간 연결, 같은 열·역방향 파일 대기, 누락된 참조를 포함한다. desktop 및 390px viewport, light/dark에서 캡처와 검사 원문을 `.theora/` 아래에 보관한다. 긴 Goal 두 개와 짧은 Goal 하나를 함께 두고 독립 스크롤·제목 고정·페이지 가로 넘침 없음을 확인한다. 상태 갱신 후 각 Goal의 scrollLeft와 같은 Goal 안 노드 포커스가 유지되는지도 확인한다.
- 리뷰 전 필수: 구현자는 기존 Go 콘솔 계약 검사를 수정·실행하고, 배치·경로·색상·Goal별 출력의 실제 결과를 검사하는 Node 표준 assert/test 기반 fixture를 `cmd/theora/console_graph_test.mjs`에 작성한다. Node/브라우저는 현재 구현자의 run_allow에 없으므로 구현자에게 실행·캡처를 요구하지 않는다. 실행한 Go 검사 원문은 submit summary에 남기고 Node/화면 검증은 미실행·운영 세션 담당으로 명시한다. reviewer는 fixture가 요구 동작을 구별하는지 함께 검토한다. 운영 세션은 착륙 후 설치된 Node로 fixture를 실행하고 브라우저 검증 원문·캡처와 검증한 main hash를 `.theora/evidence/graph-edge-routing/`에 남긴다. 이 증거 없이 사용자 사용 확인을 완료로 보고하지 않는다. 운영 설정/run_allow는 변경하지 않는다.
- 착륙 뒤 운영 관찰: 운영 세션이 실제 그래프의 긴 연결, 카드 클릭/Enter 상세 열기, 검색·선택·갱신 후 포커스를 확인한다. gate와 독립 리뷰는 엔진이 수행한다.

## 1. 부족한 것

1-1. `cmd/theora/console/views.js:210`의 `boardGraph`가 깊이별 열과 Goal별 행에 카드를 배치한다. `views.js:233`의 의존 선과 `views.js:240`의 파일 대기 선은 양 끝점의 중간 x만으로 곡선을 만든다. 중간 카드·다른 lane을 장애물로 고려하지 않는다.

1-2. `views.js:248`의 marker는 `refX=7`인데 화살촉은 x=8이며, 선의 끝점은 목적지 카드 경계다. `cmd/theora/console/console.css:29`에서 교차 Goal 선은 accent지만 화살표는 muted 고정이다. 점선 끝·클리핑·곡선 접선이 첨부 화면의 분리에 얼마나 기여하는지는 실제 렌더링으로 확인해야 한다.

1-3. `console.css:29`는 카드 왼쪽에 3px 상태색 테두리를 둔다. `cmd/theora/console_board_views_test.go:200`과 `cmd/theora/console_selected_test.go:42`는 이 표현을 고정하므로 수정해야 한다.

1-4. `console_board_views_test.go:167`은 좌표 계산 소스 문자열을 고정한다. 경로가 실제로 카드 뒤를 통과하는지 검증하지 못한다. 기능 계약은 남기고 바뀌는 좌표 구현에 종속된 단언을 정리한다.

1-5. `views.js:212`는 모든 Goal의 최대 depth로 공통 SVG 폭을 정한다. `views.js:218`은 연결 관계와 무관하게 seq 순으로 같은 열을 채운다. 따라서 한 Goal의 긴 그래프가 전체 폭을 늘리고, 선을 짧게 만들 수 있는 행 배치가 고려되지 않는다.

1-6. `cmd/theora/console/console.js:367`의 `graphBoard`는 하나의 루트를 통째로 바꾼 뒤 data-task로만 포커스를 복원한다. Goal별 스크롤과 동일 Task의 참조 카드가 생기면 Goal별 scrollLeft 및 Goal+Task 조합의 포커스 복원이 필요하다.

1-7. `console.css:29`와 `views.js:231`의 간선은 양 끝 상태에 따른 색 구분이 없다.

재사용: `cmd/theora/console/console.js:370`의 `boardGraph` 호출과 HTML 비교·포커스 복원, 기존 SVG/foreignObject 렌더링, 상태 배지·검색·선택 표시. API나 엔진 변경은 필요 없다.

## 2. 연결선 배치

깊이별 열과 Goal별 묶음은 유지하되 **노드 배치를 먼저 고친다**. 각 Goal에서 선행·후속 관계를 따라 같은 열의 행 순서를 정해 단순 체인은 수평에 가깝게 이어지고 분기·합류는 가까운 행에 모이게 한다. 동률은 seq/id로 정해 결정적으로 배치하고 status는 배치 입력에서 제외한다. 열 전체를 멀리 벌리거나 모든 긴 선을 바깥으로 빼는 방식으로 해결하지 않는다.

긴 연결이 지나는 열에는 카드와 겹치지 않는 빈 행/통로를 확보한다. 연결된 노드의 행을 조정하는 것으로 해결되지 않는 선만 짧게 우회한다. fixture에서 단순 체인은 우회하지 않고, seq 순서 때문에 교차하는 분기 사례는 행 재정렬로 교차가 감소하며, 긴 연결이 중간 카드와 겹치지 않음을 확인한다. Goal 경계 밖의 전체 둘레를 도는 선은 만들지 않는다. 같은 열·역방향 파일 대기는 여전히 처리한다.

의존 선과 대기 선은 같은 경로 계산을 사용한다. 필요하면 그래프 계산만 맡는 작은 순수 함수를 둔다. 별도 `graph.js` 모듈로 분리한다면 `cmd/theora/console_api.go`의 경로 허용 목록과 JS Content-Type 분기를 함께 갱신하고 Go HTTP 테스트로 자산 200 응답과 MIME을 확인한다. 테스트 fixture는 공개 정적 자산 디렉터리 밖에 둔다. 외부 그래프 라이브러리나 일반 목적 경로 탐색 프레임워크는 추가하지 않는다. 다른 간선의 합류처럼 보이는 긴 겹침을 피하도록 별도 통로·진입 위치를 배정한다. 경로 범위를 SVG 크기에 포함해 화면 가장자리에서 자르지 않는다. 누락된 참조는 현재처럼 건너뛴다.

목적지 직전은 일정 방향의 짧은 선분으로 둔다. marker의 기준점을 실제 화살촉과 맞추고, 카드 바깥에서 화살표가 완성되게 한다. 교차 Goal 점선도 화살표 바로 앞은 몸통이 이어져 보이게 하며 marker 색을 선과 맞춘다. 기존 cross/wait 구분은 유지한다.

양 끝이 done인 의존 선은 기존 `--done` 계열을 써서 다른 선과 구분하되, 단순히 투명도를 크게 낮춰 잘 안 보이게 하지 않는다. light/dark에서 선과 화살표 모두 읽히게 한다. 그 외 일반 의존 선은 muted, 미완료 교차 Goal 선은 accent이며 교차 Goal 여부는 점선으로 계속 구분한다.

### Goal별 표시와 스크롤

Goal마다 제목과 독립 `overflow-x:auto` 영역 및 SVG를 둔다. 제목은 가로 스크롤 밖에 둔다. 각 Goal의 열 시작·폭은 그 Goal과 직접 참조 카드의 범위로 정한다. CSS의 min-width 및 상위 flex 제약을 함께 확인해 문서 전체로 넘치지 않게 한다.

서로 다른 스크롤 영역을 한 선으로 연결하지 않는다. 다른 Goal의 직접 선행·파일 대기 Task는 소비 Goal 안에 참조 카드로 표시하고 `G-<n> · T-<n>` 및 출처 Goal 이름을 읽을 수 있게 한다. 실제 Task의 data-task와 상태를 그대로 쓰므로 클릭/Enter는 원래 상세를 연다. 같은 외부 Task를 같은 Goal 안에 여러 번 복제하지 않는다. 선택은 같은 Task의 모든 표현에 적용하되 포커스 복원은 **표시 Goal+Task**로 구별한다. 검색에서 참조만 남은 완료 Goal은 그 참조 때문에 별도 빈 섹션을 추가하지 않는다. 선행 외부 Task의 선행까지 재귀적으로 펼치지 않는다.

실시간 갱신으로 DOM을 바꿀 때 표시 Goal id별 scrollLeft를 수집해 새 DOM에 복원하고, 포커스를 preventScroll로 복원한다. 동일 HTML이면 기존처럼 DOM을 바꾸지 않는다. 새로고침 뒤 스크롤 저장은 하지 않는다. 여러 SVG의 marker id는 문서 안에서 중복되지 않게 한다. 입력 id/제목의 escaping과 offline CSP를 유지한다.

## 3. 카드 표현과 설계 정본

`.graph-node`의 한쪽 3px 테두리와 상태별 border-left-color 규칙을 제거하고 기본 1px 중립 테두리를 사용한다. 상태 배지, outside 투명도, 선택 배경·전체 테두리, 검색 점선, 키보드 포커스는 유지한다.

DESIGN §17.24-3(`docs/core/design/17-24-console-layout.md`)의 그래프 참조에 이 설계의 연결선·카드 표현을 추가해 기존 `board-graph` §5의 seq 고정 행 배치·단일 SVG·공통 폭·lane 사이 직접 연결·한쪽 상태색 표현을 대체함을 명시한다. 1번 Task는 배치/선/테두리만, 2번 Task는 Goal별 표시/스크롤까지 정본에 반영해 각 중간 상태와 문서를 맞춘다. 구현자는 DESIGN §3과 §17.24-3, `docs/design/board-graph.md` §5를 읽는다.

## 4. 하지 않는 것

다른 화면의 장식 일괄 변경, Task 관계·상태 변경, 새 레이아웃 설정, 확대·드래그·사용자 배치 저장, 운영 DB·설정 변경은 하지 않는다. 선과 선의 모든 교차를 없애는 최적화는 요구하지 않는다. 목적은 우회 때문에 더 복잡해지지 않으면서 연결을 따라갈 수 있는 그래프다.

## 5. Task

1. **`graph-edges` — 자동 배치와 연결선 표현을 개선한다** (production 약 200~250줄) — 이 설계 §0~3 중 Goal별 스크롤 분리 이전의 배치·경로·색상·카드 표현. 부족한 것: 1-1~1-4, 1-5의 행 배치, 1-7. 읽을 정본: DESIGN §3·§17.24-3 및 board-graph §5. 완료 조건: 운영 세션이 실행할 Node 배치/경로 fixture를 작성해 실제 계산 결과로 카드 침범 없음·끝점 방향·단순 체인의 수평 배치·분기 교차 감소·상태만 바뀔 때 동일 좌표를 검증한다. 양 끝 done일 때만 선/머리의 완료색을 적용하며, cross 점선 및 wait의 무화살표를 유지한다. desktop/390px, light/dark 렌더링과 Node 실행은 §0의 착륙 뒤 운영 검증으로 명시한다. 구현자는 Go 계약 검사 원문과 Node/화면 미실행을 submit summary에 정확히 보고한다. 기존 `TestConsoleBoardGraph`, `TestConsoleSelectedDistinct`, 그래프 검색 검사를 새 표현에 맞게 고친다. 소스 문자열 존재만으로 경로 검증을 대신하지 않는다. focused 검증을 먼저 수행하며 전체 검사는 gate가 한다. 변경 허용 경로: `cmd/theora/console/views.js`, `cmd/theora/console/console.css`, `cmd/theora/console/graph.js`, `cmd/theora/console_api.go`, `cmd/theora/console_api_test.go`, `cmd/theora/console_board_views_test.go`, `cmd/theora/console_selected_test.go`, `cmd/theora/console_graph_route_test.go`, `cmd/theora/console_graph_test.mjs`, `docs/core/design/17-24-console-layout.md`. touches: `cmd/theora/console/views.js`, `cmd/theora/console/console.css`, `docs/core/design/17-24-console-layout.md`. deps: 없음.

   brief — 왜: 긴 연결이 숨거나 복잡한 우회가 읽기를 방해한다. 무엇을: 연결 중심의 자동 배치·최소 우회·이어진 화살표·완료선 색·중립 테두리. 어떻게: 기존 SVG 그래프의 좌표·경로·marker와 CSS를 고치고 실제 계산과 렌더링으로 확인한다.

2. **`goal-scroll` — Goal마다 그래프를 독립적으로 스크롤한다** (production 약 150~250줄) — 이 설계 §0~3의 Goal별 표시와 스크롤. 부족한 것: 1-5의 공통 폭, 1-6. 읽을 정본: DESIGN §3·§17.24-3 및 board-graph §5. 완료 조건: 운영 세션용 fixture에 긴 Goal 두 개·짧은 Goal 한 개를 두고 각각의 scrollWidth/scrollLeft 독립성·문서 가로 넘침 없음·고정 제목을 확인한다. 외부 선행/대기 참조 카드의 출처 표시·중복 제거·상세 열기·선택·표시 Goal을 구별한 포커스 복원을 검증한다. status 갱신 후 각 스크롤을 유지하고 동일 HTML에서는 DOM을 바꾸지 않는다. marker id 중복, 누락 참조, 검색·Goal 필터와 완료 참조도 검사한다. 실제 스크롤/포커스·desktop/390px·light/dark 확인은 운영 세션이 착륙 후 수행한다. 구현자는 실행 가능한 Go HTML/CSS/자산 계약 검사를 추가·실행하고 실제 브라우저 검증은 미실행으로 보고한다. 기존 보드·검색·선택 검사를 통과하고 전체 검사는 gate가 한다. 변경 허용 경로: `cmd/theora/console/views.js`, `cmd/theora/console/console.js`, `cmd/theora/console/console.css`, `cmd/theora/console/graph.js`, `cmd/theora/console_api.go`, `cmd/theora/console_api_test.go`, `cmd/theora/console_board_views_test.go`, `cmd/theora/console_selected_test.go`, `cmd/theora/console_toggle_place_test.go`, `cmd/theora/console_graph_route_test.go`, `cmd/theora/console_graph_test.mjs`, `docs/core/design/17-24-console-layout.md`. touches: `cmd/theora/console/views.js`, `cmd/theora/console/console.js`, `cmd/theora/console/console.css`, `docs/core/design/17-24-console-layout.md`. deps: `graph-edges`.

   brief — 왜: 하나의 넓은 Goal 때문에 모든 Goal과 페이지가 가로로 밀린다. 무엇을: Goal별 독립 스크롤·출처가 명시된 외부 참조 카드·갱신 중 위치 유지. 어떻게: 기존 렌더러를 Goal별 SVG로 나누고 기존 상세/선택 동작을 재사용한다.

Task 두 개이므로 등록 때 엔진이 마지막 goal-review를 추가한다. 구현·gate·독립 리뷰·병합은 엔진이 담당한다.

## 6. 현재 확인 범위

이 문서는 등록용 설계다. 사용자 결정은 등록만 하고 기존 `chat-experience/goal-review` 실행 한도를 유지하는 것이다. 이 기능의 코드 수정·테스트·브라우저 검증은 아직 하지 않았다. 현재 checkout은 main이고 기존 미추적 `temp.log`는 건드리지 않았다. 기존 `.theora/runtime/theora.exe status` 실행은 `decode config: json: unknown field "judge"`로 실패했다. 현재 source로 별도 `.theora/runtime/graph-edge-operator.exe`를 빌드해 status를 확인했으며 구형 바이너리 문제는 해소됐다. 작업 폴더의 baseline gate는 다른 worktree 안 임시 Go 파일의 gofmt 오류로 실패했으므로 그 파일을 변경하지 않고 소스를 내보낸 별도 폴더에서 확인한다. 이 UI 작업 때문에 운영 설정을 변경하지 않는다.

