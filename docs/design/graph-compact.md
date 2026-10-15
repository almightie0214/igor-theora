# 그래프를 자동 배치하고 연결을 강조한다 (graph-compact)

Task 관계로 노드와 선을 자동 배치하고, 노드를 선택하면 그 노드에서 직접 나가는 연결을 끝까지 강조한다.

## 0. 결과

2026-10-15 사용자는 상단 여백·꼬인 선·서로 다른 관계가 합쳐져 보이는 그래프를 지적했다. 시안에서 중앙 입출력, 같은 출발점의 분기와 같은 목적지의 합류, 노드 순서를 함께 계산하는 ELK Layered, 클릭한 노드의 직접 출력 선 강조를 확인한 뒤 “좋아. 이걸로 가자.”로 최종안을 확정했다. 기준 시안은 `.theora/evidence/graph-compact/crossings.html`, 생성기는 `elk-preview.mjs`, 선택 동작은 `preview-interaction.js`다. 이 문서는 판본 4이며 이전의 수제 경로 탐색·포트 분리 설계를 대체한다. 앞선 “한 번 바꿔줘봐”는 실제 구현 승인이 아니라 시안 수정 요청이었다는 정정도 반영한다.

- ELK Layered가 관계만으로 노드 순서·좌표·직각 경로를 함께 계산한다. 특정 Task 번호별 위치·경로 예외나 학습 모델을 사용하지 않는다.
- 카드는 기존 180×52px, 입력·출력은 각각 좌우 중앙 한 점이다. 의존 화살촉은 목적지 카드 바깥 3px에서 끝나고 마지막 가로 선분과 이어진다. 내용 위아래 여백은 16px이며 제목은 SVG 밖에 한 번만 표시한다.
- 같은 source의 선은 한 줄기로 나간 뒤 분기할 수 있고, 같은 target의 선은 먼저 합류해 한 줄기로 들어갈 수 있다. source와 target이 모두 다른 관계는 같은 선분을 공유하지 않는다. 같은 출발점의 분기를 서로 다른 목적지라는 이유만으로 분리하지 않는다.
- 노드 클릭은 해당 표시 Goal 안에서 그 노드의 **직접 나가는** 선·화살표 전체를 강조색으로 표시한다. 경로가 다른 선과 겹쳐도 강조선이 위에 보여야 한다. 후속 Task의 출력까지 재귀 강조하지 않는다. 같은 노드 재클릭·Esc·그래프 빈 곳 클릭은 해제, 다른 노드 클릭은 전환이다. Enter/Space로도 선택·해제한다.
- 기존 Task 상세 열기, 상태 배지·완료색·cross 점선·wait 무화살표, 검색·선택·키보드 포커스, Goal별 독립 스크롤, 외부 참조, G-175의 프로젝트 출처 구분을 유지한다. 강조 해제 후 원래 선과 색이 그대로 남는다.
- 같은 topology와 노드 크기에서 상태·제목·입력 배열 순서만 바뀌어도 좌표·경로가 유지된다. 새 snapshot·프로젝트·검색·보기 전환 뒤 늦게 끝난 계산이 최신 화면을 덮지 않는다.

### 검증 시점과 담당

리뷰 전 필수: 구현자는 명시된 Go 계약 검사를 실행하고 Node 검사·브라우저 fixture를 준비한다. 현재 implementer run_allow는 Go와 git 상태/차이/로그만 허용하므로 Node·브라우저 검사 실행이 필요할 때 `ask_user`로 **운영 세션**에 요청하고 worktree 경로·대상 파일·실행 명령을 남긴다. 운영 세션이 그 worktree에서 Node fixture와 격리된 localhost 브라우저 시나리오를 실행해 원문을 제공한 뒤 진행한다. 미실행을 통과로 적거나 run_allow를 바꾸지 않는다. 전체 검사는 gate가 한다.

착륙 뒤 운영 관찰: 운영 세션이 실제 콘솔의 desktop/390px와 light/dark에서 위 조건, 상세 열기, 상태 갱신 뒤 강조·포커스·Goal별 scrollLeft, 네트워크 차단 상태의 로컬 자산 로딩을 확인한다. 데이터 변경·운영 실행 버튼을 테스트하지 않는다. 후보/병합 head, 검사 원문, 캡처, 사용량은 `.theora/evidence/graph-compact/`에 남긴다. 구현·gate·독립 리뷰·병합은 엔진 담당이며 최종 화면 확인 전에는 사용 확인 완료로 보고하지 않는다.

## 1. 부족한 것

1-1. 현재 `cmd/theora/console/graph.js:7`의 arrange와 `graph.js:95`의 graphRoutes는 각각 노드 행과 선별 경로를 계산한다. 짧은 분기와 합류의 줄기를 함께 배치하지 못한다. 빈 상단 행과 제목 예약 높이가 `views.js`의 SVG 높이에 포함된다.

1-2. `cmd/theora/console/views.js:229`의 boardGraph와 `cmd/theora/console/console.js:445`의 graphBoard는 동기 문자열 생성이다. ELK의 Promise 결과를 기다리는 경계, topology 캐시와 늦은 결과 폐기가 필요하다. 현재 `graphBoard`는 프로젝트별 source를 합치고 Goal별 스크롤·포커스를 보존하므로 이 경계를 재사용해야 한다.

1-3. `cmd/theora/console/console.js:1426`의 Task 클릭과 1433의 Enter 처리는 상세를 열지만 출력 경로 강조는 없다. `views.js`는 상태별 marker를 공유하며, 선은 순서대로 칠한다. 원본 경로에 색 class만 붙이면 나중에 그린 다른 부모의 공유 선이 강조를 덮을 수 있다.

1-4. `cmd/theora/console_api.go:20`은 console 자산을 embed하고 57·99행 부근은 자산 URL/MIME을 명시적으로 허용한다. ELK 번들·라이선스 파일은 아직 없다. DESIGN §2.2는 새 의존을 설계 변경 없이 넣지 못하게 한다. §3.1의 모듈 상한은 Go 직접 의존 둘을 열거하므로 정적 JavaScript 자산 예외를 명확히 해야 한다.

1-5. 기존 `console_graph_test.mjs`는 수제 동기 geometry와 서로 다른 입력 포트 등을 단언한다. 승인된 비동기 배치·중앙 포트·공유 source/target·직접 출력 강조로 실제 출력 검사를 갱신해야 한다. G-175의 프로젝트별 marker·data-task·포커스 계약 검사를 약화하지 않는다.

관찰 기준 main: `3b3f381b6745e2af9177568d6d452b72204e3e25`. 동일 head의 깨끗한 로컬 체크아웃 gate는 exit 0(build/vet/structurecheck 0; affected package 없음으로 Go test skipped)이며 원문은 `final-design-base-gate.log`다. 시안의 ELK 0.12.0에서 3 Goal/46개 카드/50개 관계를 계산해 중앙 포트·카드 침범 없음·무관한 선의 겹침/내부 교차 없음·T-453의 한 줄기 분기를 확인했다. 새 선택 스크립트는 실제 시안과 분리된 합성 브라우저 fixture에서 클릭·전환·토글·Enter·Space·leaf·Esc 7개 검사를 통과했다. 이 관찰은 최종 제품 구현 검사를 대신하지 않는다.

## 2. ELK 자산과 배치

새 Go 모듈이나 npm 빌드 시스템은 추가하지 않는다. `elkjs` **0.12.0**의 배포 `lib/elk.bundled.js`를 수정하지 않고 `cmd/theora/console/elk.bundled.js`로 포함한다. SHA256은 `1222e44f953ce7746af23801e723708f8e6f436b8b377a6a5fc7552f34a307b3`, 크기는 1,609,707 bytes다. 공식 npm tgz의 SHA512 무결성과 시안 번들이 일치함을 운영 세션이 확인했다. 패키지 LICENSE.md를 `cmd/theora/console/elk-license.txt`로 함께 제공하고 버전·원본 URL·해시·EPL-2.0 출처를 기록한다. 원본 URL: `https://cdn.jsdelivr.net/npm/elkjs@0.12.0/lib/elk.bundled.js`, 패키지 `https://registry.npmjs.org/elkjs/-/elkjs-0.12.0.tgz`.

고정 공개 배포본 취득은 구현 준비 작업이며 허용된 run 도구 안에서 수행한다. 권한/도구상 취득할 수 없으면 운영 세션에 자산 준비를 요청한다. 쉘을 우회 실행하거나 run_allow를 바꾸지 않는다. gate와 테스트는 이미 포함된 번들만 사용해 offline으로 실행한다. 브라우저는 `/static/elk.bundled.js`와 `/static/elk-license.txt`만 읽으며 CDN에 접속하지 않는다. 기존 CSP `default-src 'self'`를 완화하지 않는다. bundle·license의 실제 200 응답·MIME·내용 일치·알 수 없는 경로 거부와 로딩 순서를 검사한다.

시안에서 사용한 전역 옵션은 algorithm=layered, direction=RIGHT, edgeRouting=ORTHOGONAL, spacing.nodeNode=24, layered.spacing.nodeNodeBetweenLayers=48, spacing.edgeEdge=10, layered.spacing.edgeEdgeBetweenLayers=10, padding=[top=16,left=32,bottom=16,right=32], randomSeed=1이다. 각 node는 180×52, portConstraints=FIXED_POS이며 출력은 EAST (180,26), 입력은 WEST (0,26)의 공유 port로 먼저 계산한다. 이 결과를 화면에 내기 전에 양 endpoint가 모두 다른 edge 쌍의 양의 길이 공선 겹침을 검사한다. 문제가 없으면 승인한 시안과 같은 결과를 그대로 사용한다.

겹침이 발견되면 **한 번만** 입력 port id를 세분해 ELK를 다시 계산한다. 출발 노드가 여러 목적지로 분기하면 목적지 안에서 그 source 전용 입력 port id를 쓰고, 목적지가 하나뿐인 source들의 입력은 같은 port id로 묶는다. 모든 입력 port의 좌표는 WEST (0,26) 그대로이며 분기 차수는 links/waits의 서로 다른 target key 수다. 이 구분은 ELK 내부의 자동 묶기 범위이고 화면의 중앙 연결점은 여전히 하나다. a→c, a→d, b→c, b→d에서 a→d와 b→c가 역방향으로 76px를 공유하는 경우를 이 방식으로 해소한다. 449/450 같은 단일 목적지의 합류와 453 같은 source의 분기는 유지한다. 두 번째 결과도 같은 겹침 검사를 통과해야 표시하며 실패하면 §3의 오류 표시로 끝낸다. 계산 횟수는 topology당 최대 두 번이고 임의 반복·수제 routing fallback은 없다. 상태만 바뀌면 검증된 좌표·경로를 재사용한다.

node·edge 입력은 출처를 포함한 Task key와 seq로 정렬하고 status·title·검색 강조는 배치 입력에서 제외한다. 직접 참조 카드와 실제 links/waits만 전달하고 없는 참조는 기존처럼 제외한다. `depth`가 같은 노드의 고정 순서나 열을 강제하지 않고 ELK가 전체 관계를 배치한다.

각 edge의 source/target을 보존해 ELK section을 SVG 경로로 변환한다. 중앙 연결·카드 회피·arrow 진입을 실제 좌표로 확인하고, 원래 관계를 삭제하거나 가상의 의존을 추가하지 않는다. waits는 기존 점선·무화살표로 표시하며 같은 열·역방향·혼합 관계도 검사한다. 이전 수제 arrange/후보 탐색을 fallback이나 병렬 경로로 남기지 않는다.

## 3. 비동기 화면 갱신

기존 graph.js 계산 → views.js SVG 생성 → console.js DOM 반영 경계를 사용한다. ELK 결과를 기다리도록 호출자를 함께 바꾸고 Promise 문자열이나 중간 불완전 SVG를 표시하지 않는다. 같은 프로젝트·Goal의 정렬된 topology/크기에 대해서는 계산 중 Promise 또는 좌표·경로를 재사용한다. 캐시에는 최신 상태·Task 객체·HTML을 넣지 않아 오래된 상태색/제목을 재사용하지 않는다. 표시 범위를 벗어난 Goal의 캐시는 정리해 무한히 쌓이지 않게 한다.

현재 프로젝트·보기·필터·요청 세대와 DOM root를 확인한 결과만 반영한다. 이전 계산의 완료·실패가 새 프로젝트 화면이나 바뀐 보기의 DOM을 덮지 않는다. ELK 로딩/계산 실패는 기존 실패 표시 경로로 알리고 무한 로딩이나 조용한 수제 알고리즘 fallback을 만들지 않는다. 한 번의 갱신에 여러 source가 있으면 결과 순서는 기존 프로젝트/Goal 순서를 유지한다.

동일 HTML이면 DOM을 유지한다. 갱신 전에 표시 Goal(프로젝트 포함)별 scrollLeft와 같은 표시 Goal+Task의 포커스를 기억하고, 반영 후 복원한다. 상태만 바뀌어도 좌표·경로는 같아야 한다. 최신 데이터로 색·배지·제목을 그린 뒤 선택 경로를 다시 강조한다.

## 4. 직접 출력 경로 강조

선 몸통과 화살표 끝선 모두 source의 **프로젝트/Goal/Task key**를 가진다. 단순 seq나 Task id만으로 다른 프로젝트·참조 Goal을 묶지 않는다. 선택은 클릭한 표시 Goal과 source Task 조합으로 보관한다.

원래 선을 변형하거나 상태별 공유 marker를 바꾸지 않는다. 선택된 source의 직접 출력 몸통·끝선만 SVG의 별도 강조 layer에 복사해 기존 선 위·카드 아래에 그린다. 강조색은 기존 accent를 사용하고 화살표는 SVG별 독립 강조 marker를 쓴다. 공유 줄기 위에서도 강조가 이어져 실제 목적지를 읽을 수 있어야 한다. wait는 원래처럼 화살표를 만들지 않는다. 강조 layer는 pointer-events none이며 해제 때 복사본만 제거한다.

클릭·Enter/Space로 선택, 같은 노드 재선택·Esc·해당 그래프 빈 공간 클릭으로 해제, 다른 노드 선택으로 전환한다. aria-pressed는 출력 강조 여부를 나타내며 기존 상세의 state.selected 및 카드 선택 표시와 독립적으로 관리한다. 기존 focus-visible과 노드 클릭/Enter의 상세 열기, 다른 보드의 클릭 동작은 보존한다. 마지막 노드처럼 출력이 없어도 선택은 가능하며 없는 선을 만들지 않는다. 다른 표시 Goal의 같은 참조 Task를 클릭하면 그 표시 Goal 안의 출력만 강조한다. 화면/프로젝트/필터가 바뀌어 선택 source가 사라지면 강조를 지운다. 현재 보이는 source의 상태 갱신에는 강조·포커스·스크롤을 유지한다. 새 컨트롤·설정·저장 기능은 추가하지 않는다.

## 5. 설계 정본과 제외 범위

DESIGN §2.2에 고정 버전 ELK 정적 자산 하나를 허용하고, §3.1에서 Go 직접 모듈 둘의 상한과 별도 정적 JS 자산 하나를 구별한다. Go AST/줄 수 예산은 유지하며 vendor 이름을 피하려고 번들을 다시 작성하지 않는다. §17.24-3의 그래프 정본은 이 문서 §0~4를 가리키도록 바꾼다. 이전 `graph-edge-routing`의 외부 라이브러리 금지·수제 배치·seq 기반 동기 출력·입력 포트 분리 설명은 이 범위에서 대체한다. §17.11에는 그래프 클릭의 출력 강조와 기존 상세 열기 병행을 반영한다.

GNN·학습/추론 서비스, 확대·드래그·수동 위치 저장, 숫자별 배치 예외, 새 backend/API/DB/Go 모듈, 다른 진행 Goal 수정은 하지 않는다. 외부 모델/provider에 리뷰를 요청하지 않는다. 기존 G-175의 출처·marker·포커스/스크롤 기능과 G-176의 Task 조작 UI를 보존한다.

## 6. Task

1. **`graph-spacing` — 자동 배치와 출력 경로 강조를 적용한다** (수기 production 약 200~300줄, 별도 원본 vendor 자산) — 이 설계 §0~5, DESIGN §2.2·§3·§17.11·§17.24-3. 부족한 것: 1-1~1-5. 현재 Task id와 deps=[]는 유지한다. 리뷰 전 필수: Go `TestConsoleGraphRouteAsset`, `TestConsoleGraphGoalScroll`, `TestConsoleGraphGoalRefresh`, `TestConsoleGraphRouteMarkup`, `TestConsoleBoardGraph`와 기존 프로젝트 그래프/선택 검사를 새 async·ELK·강조 계약에 맞게 갱신·실행한다. Node fixture는 실제 고정 번들로 §7 topology와 chain/branch/long/dense/cross-Goal/waits/missing-reference를 계산해 중앙 포트, 카드 침범 없음, source 또는 target을 공유하지 않는 선분 겹침 없음, 공유 분기/합류, 화살촉·bounds, 상태·순서 안정성을 확인한다. 비동기 완료 역전·동일 topology 재사용·다중 프로젝트 동명 Task의 격리와 늦은 실패를 검사한다. 선택 fixture는 직접 출력만 강조, 몸통·화살표 색 일치, 공유 선 위의 강조 layer, toggle/전환/Enter/Space/Esc/leaf, 기존 상세 열기, 갱신 후 강조·포커스·scrollLeft, 다른 표시 Goal 격리를 확인한다. 현재 run_allow에서 Node/브라우저를 실행할 수 없으면 운영 세션에 ask_user로 요청해 원문을 받은 뒤 리뷰로 넘긴다. 기존 동기 함수 문자열과 분리 포트 단언은 의도된 계약에 맞게 바꾸되 unrelated board 검사를 약화하지 않는다. 전체 검사는 gate가 한다. 변경 허용 경로: cmd/theora/console/graph.js, cmd/theora/console/views.js, cmd/theora/console/console.js, cmd/theora/console/console.css, cmd/theora/console/index.html, cmd/theora/console/elk.bundled.js, cmd/theora/console/elk-license.txt, cmd/theora/console_api.go, cmd/theora/console_api_test.go, cmd/theora/console_graph_test.mjs, cmd/theora/console_graph_route_test.go, cmd/theora/console_board_views_test.go, cmd/theora/console_selected_test.go, cmd/theora/console_toggle_place_test.go, cmd/theora/console_project_views_test.go, cmd/theora/console_graph_interaction_test.mjs, cmd/theora/console_graph_fixture.html, docs/core/design/02-dependencies.md, docs/core/design/03-budgets.md, docs/core/design/17-11-console.md, docs/core/design/17-24-console-layout.md. touches: cmd/theora/console/graph.js, cmd/theora/console/views.js, cmd/theora/console/console.js, cmd/theora/console/console.css, cmd/theora/console/index.html, cmd/theora/console/elk.bundled.js, cmd/theora/console/elk-license.txt, cmd/theora/console_api.go, docs/core/design/02-dependencies.md, docs/core/design/03-budgets.md, docs/core/design/17-11-console.md, docs/core/design/17-24-console-layout.md. deps: 없음.

운영 승인(2026-10-16, graph-spacing needs_input): 기존 프로젝트 그래프 실행 fixture cmd/theora/console_project_route_test.mjs를 allowed·touches에 더한다. 범위는 고정 번들 로딩, async 완료 대기, DOM clone/removeAttribute 준비, 새 강조 marker 기대값 갱신뿐이며 unrelated board 단언은 약화하지 않는다. console_graph_interaction_test.mjs는 이 fixture의 격리 DOM/API 준비를 재사용할 수 있다.

   brief — 왜: 수제 배치·선별 라우팅은 가지 순서와 공유 줄기를 함께 정하지 못하고, 공유 선에서 source의 실제 목적지를 읽기 어렵다. 무엇을: 승인한 ELK 자동 배치와 직접 출력 경로 강조. 어떻게: 고정 로컬 번들·기존 SVG 경계를 사용하고 async 결과를 최신 화면에만 반영하며 선택 경로를 overlay로 그린다.

규칙: 발행된 docs/design/graph-compact.md와 지정 DESIGN 절이 기준이다. allowed 안에서 구현하고 §3.5의 딸린 변경만 허용한다. Task id/deps를 바꾸거나 다음 Task를 선구현하지 않는다. 운영 DB·설정·실계정·고정 포트 7470/7471을 테스트에 사용하지 않는다. 임시 자료와 검사 원문은 .theora/ 아래에 둔다. 실행하지 않은 검사를 통과로 적지 않는다. run_allow를 확대하거나 외부 리뷰 서비스를 호출하지 않는다. 구현·gate·독립 리뷰·main 병합은 엔진이 한다.

## 7. 승인 시안의 회귀 topology

아래 숫자는 fixture의 표시 번호일 뿐 production 배치 규칙이 아니다. `target: sources`이며 상태는 검사 목적에 맞게 바꾼다. 다른 Goal의 직접 참조 476은 소비 Goal에서 leaf다.

- G-176: 477:476; 478:477; 479:478; 480:479; 481:480; 482:478; 483:477; 484:483; 485:481,484,482; 486:485; 487:485; 488:486,487; 489:488; 490:489; 491:490.
- G-175: 467부터 476까지 인접한 번호의 단순 chain.
- G-169: 440:없음; 441:없음; 442:441; 443:442; 444:443; 445:443; 446:445,444; 447:440,446; 448:없음; 449:448; 450:없음; 451:449,450,444; 452:451; 453:447,452; 454:453; 455:453; 456:453; 457:456; 458:457,454,455; 459:458.

특히 449·450은 모두 451로 가며 먼저 합쳐져 444→451과 합류할 수 있다. 444는 446과 451 양쪽으로 나간다. 453의 454/455/456 출력은 한 줄기에서 분기한다. 이 관계는 바꾸지 않으며 특정 예시의 절대 좌표를 정답으로 고정하지 않는다.

독립 설계 리뷰에서 확인한 필수 회귀: a→c, b→c, a→d, b→d의 완전 연결 2×2와 마지막 b→d를 뺀 부분 연결, 이들의 입력 배열 반전과 상태 변경을 검사한다. a→d/b→c처럼 양 endpoint가 모두 다른 관계는 어떤 양의 길이 선분도 공유하지 않아야 한다. 모든 source와 target의 중앙 좌표·카드 회피·원래 관계 수는 유지한다. 이 네 관계에서 역방향 수직 선분 76px를 공유하던 기존 단일 입력 port 방식은 실패하고 §2의 source별 입력 port 구분은 통과함을 운영 세션이 Node로 확인했다(`elk-port-probe.mjs`).
