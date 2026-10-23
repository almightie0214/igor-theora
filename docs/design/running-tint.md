# 실행 중 Task 배경을 연한 청록으로 한다 (running-tint)

보드의 그래프 카드와 상태별·Goal별 표 행 가운데 화면 상태가 '실행 중'인 Task만 `--running-bg` 연한 청록 배경으로 칠하고, 그 면 위의 메타 글자(행 오류 글자 포함)는 `--text-sub`로 읽히게 하며, 선택·hover·검색 일치 배경은 그 위에 그대로 우선한다.

## 0. 결과

- 처음 요청: "실행중의 배경색을 살짝 바꾸고 싶어." (보드 그래프 화면 캡처 첨부)
- 사용자 결정:
  - 칠할 곳: 그래프의 '실행 중' Task 카드와 표 보기(상태별 표·Goal별 표)의 '실행 중' 행. Goal 묶음 띠는 바꾸지 않는다.
  - 색: 실행 중 상태색의 연한 배경 `--running-bg`(라이트 12%, 다크 18%).
- 결과(관찰 가능한 상태):
  - 보드에서 화면 상태가 running인 Task는 그래프 카드, 상태별 표 행, Goal별 표 행 세 곳 모두 연한 청록 배경으로 보인다.
  - 대기·막힘·완료·일시정지 Task의 배경은 지금과 같다. 상태별 표에서 '실행 중' 묶음 안에 있는 일시정지 행도 칠하지 않는다.
  - hover·선택·검색 일치·범위 미리보기 배경은 지금처럼 실행 중 배경보다 먼저 보인다.
  - 실행 중 면 위의 ID·Goal 번호·진행 힌트·행 동작 사유·행 동작 오류 글자는 `--text-sub`로 보인다.
  - Task 상태가 바뀌어 다시 그려지면 배경도 곧바로 바뀐다. 상태별 표가 같은 행 요소를 다시 쓸 때도 마찬가지다.
- 확인 방법:
  - **리뷰 전 필수**: 엔진이 기록하는 candidate gate의 `cmd/theora` 묶음에서 `TestConsoleNavigation`이 새 시나리오 `console_route_running_test.mjs`를 돌려 통과한다. 담당은 구현자이며 실행은 엔진, 환경은 attempt worktree, 남는 근거는 gate 기록이다. 이 시나리오는 세 보기에서 running Task 요소에만 `data-status="running"`이 붙고, 같은 Task가 일시정지·대기로 바뀌면 그 값이 바뀌는지(상태별 표는 같은 행 요소에서) 검사한다. 색·글자색·CSS 순서는 DESIGN §3.3에 따라 테스트하지 않고 리뷰가 §2의 규칙으로 확인한다.
  - **착륙 뒤 운영 관찰**: Goal이 done이 된 뒤 운영 세션이 REVIEW-PROTOCOL §8에 따라 라이트·다크에서 보드의 그래프·상태별·Goal별 화면을 캡처하고 코리스님이 직접 확인한다. 실행 중 Task만 연한 청록인지, 선택한 카드·행과 구분되는지, 그래프 카드가 Goal 띠 색에 섞이지 않는지, 실행 중 행·카드의 ID·Goal 번호·진행 힌트 글자가 읽히는지 본다. 근거는 `.theora/evidence/running-tint/`에 남긴다.

## 1. 부족한 것

1-1. 그래프 카드는 상태와 상관없이 배경이 `var(--bg)`다(`cmd/theora/console/console.css.d/36-graph.css:19`). 카드는 이미 화면 상태를 `data-status`로 갖고 있으므로(`cmd/theora/console/views.js.d/18-graph.js:46`) 그리기 코드를 바꿀 필요는 없다. 검색 일치·hover·선택 규칙은 같은 특이도로 뒤에 놓여 있다(`36-graph.css:27-29`).
1-2. `--running-bg`는 `color-mix(in srgb, var(--running) var(--mix-status-bg), transparent)`라서 반투명이다(`cmd/theora/console/console.css.d/00-tokens.css:18`, 다크 `:38`). 그래프 카드는 `--bg-sub` 띠 위에 놓이므로(`36-graph.css:2`) 이 토큰만 칠하면 띠 색이 비쳐 섞인다. 근거는 토큰 정의이고, 화면에서 섞이는 정도는 착륙 뒤 관찰로 확인한다.
1-3. 상태별 표는 같은 키의 행 요소를 다시 쓴다(`cmd/theora/console/console.js.d/28-board.js:93`, `:109-112`). 행에는 task 키·tabIndex·role·aria-label만 붙고 화면 상태 값은 붙지 않는다(`28-board.js:110`). 그래서 CSS가 실행 중 행을 가려낼 수 없다.
1-4. Goal별 표 행 HTML(`cmd/theora/console/views.js.d/16-board.js:104-106`)에도 화면 상태 값이 없다. 그리기 쪽은 직전 HTML과 비교해 다를 때만 tbody를 바꾼다(`console.js.d/30-goal-board.js:35-39`).
1-5. 표 행의 배경 규칙은 hover·범위 미리보기·선택 세 개뿐이다(`console.css.d/02-base.css:32-34`). 전역 `.running{color:var(--text-sub)}`(`02-base.css:48`)가 있어서 행에 `running` class를 붙이면 글자색까지 바뀐다. 지금 콘솔에서 `data-status`를 가진 요소는 그래프 카드뿐이다(`18-graph.js:46`, 콘솔 전체 검색 결과 1건).
1-6. 실행 중 면 위의 메타 글자는 지금 `--muted`라서 대비가 모자란다.
   - 그 글자들: 그래프 카드 ID `.mono.muted`(`18-graph.js:46`), 두 표의 Task ID 칸 `td.mono.muted`와 그 안의 프로젝트 이름(`views.js.d/14-base.js:82`), 상태별 표의 Goal 번호 `.mono.muted`(`14-base.js:79`), 진행 힌트 `.subtext`(`16-board.js:46`, 색은 `console.css.d/12-tables.css:28`), 행 동작의 `small.muted` 사유(`16-board.js:32`), 행 동작의 `small.error-text` 오류(`16-board.js:34`).
   - 행 동작 오류 글자의 실제 색은 `--danger-text`가 아니라 `--muted`다. `.row-actions small{…color:var(--muted)}`(`12-tables.css:54`, 특이도 0,1,1)가 `.error-text{color:var(--danger-text)}`(`22-providers.css:25`, 0,1,0)를 이긴다. 정지 요청 실패도 이 글자로 남고, 행 동작은 hover·선택이 없어도 포커스가 행 안에 있거나 터치 환경이면 보인다(`12-tables.css:52`, `:64`).
   - 공용 대체 규칙은 `44-dense.css:21`이다: `:is(tr,.graph-node,…):is(:hover,.selected,.active,.scope-preview) :is(small,.muted,.mono,.subtext,time,…):not(.badge *){color:var(--text-sub)}`. 표 행과 그래프 카드의 hover·선택·범위 미리보기 면에서 위 글자를 모두(`small`이라 오류 글자도) `--text-sub`로 바꾼다. 실행 중 면은 이 상태 목록에 없다. `12-tables.css:55`는 같은 일을 표 행 `.muted`·`.subtext`에만 하는 좁은 규칙이다.
   - 계산(브라우저 측정 아님): 테마 28개의 선언(`00-tokens.css`)에서 테마의 `color-scheme`을 scheme으로 보고 `--running-bg`를 `--bg` 위에 합성한 면의 WCAG 대비를 셌다(`node .theora/tmp/running-contrast.mjs cmd/theora/console/console.css.d/00-tokens.css`, exit 0, 이번 턴 실행). `--muted`는 16개 테마에서 4.5:1 미만이다(기본 라이트 4.246, 다크 4.323, 최저 teal-deep 3.270). `--text-sub`는 28개 모두 4.5:1 이상이다(최저 grass 4.951, 라이트 5.221, 다크 6.689). `--text`는 모두 5.4 이상이다.
1-7. 문서가 지금 동작을 정본으로 적고 있다.
   - UI 표준 §3.1의 대체 규칙은 `--bg-hover`·`--bg-active`·`--accent-soft` 면만 든다(`docs/core/ui-design-standard.md:55`).
   - UI 표준 §5.1은 표 행 hover·선택만 정하고 메타 글자는 §3.1을 따른다(`ui-design-standard.md:220-221`).
   - UI 표준 §5.3은 표 안 상태 표시에 "배경은 넣지 않습니다"라고 한다(`ui-design-standard.md:235`).
   - UI 표준 §5.16은 그래프 노드를 "`--bg` 면"으로 정한다(`ui-design-standard.md:344`, 선택·hover `:346`).
   - UI 표준 §6 겹칠 때 규칙은 "실행 중: 상태 점과 라벨만 바뀝니다. 행 모양은 바꾸지 않습니다."라고 한다(`ui-design-standard.md:372`). 이 목록은 위에서 아래 순서로 덧씌우며 선택이 1번이다(`:370-371`).
   - DESIGN §18.5는 화면 상태를 쓰는 표시로 배지·점·그래프·상세·aria-label만 든다(`docs/core/design/18-console.md:114`). 실행 중 배경과 그 우선순위는 없다.
1-8. 계약 목록 `ConsoleNavigation`(`docs/core/TESTS.md:271`)에 실행 중 표시 약속이 없다. `console_route_` 시나리오는 이름 접두로 자동으로 포함된다(같은 줄 끝의 시나리오 문장). 그래서 Go 목록은 고치지 않는다.

다시 쓰는 기존 동작:
- 화면 상태 판정 `taskStatus`(execution.active면 running, ready면 pending, 나머지는 원래 status; DESIGN §18.5 `18-console.md:114`).
- 상태 토큰 `--running-bg`(`00-tokens.css:18`, `:38`)와 공용 메타 글자 대체 규칙(`44-dense.css:21`).
- DOM fixture의 `rows` 변경과 `push()` SSE 재현(`cmd/theora/console_dom_fixture.mjs`).

## 2. 표시 규칙

2-1. **표시 값.** 그래프 카드와 두 표의 Task 행은 화면 상태(`V.taskStatus(t)`)를 `data-status`로 갖는다.
  - 그래프는 이미 그렇게 한다.
  - Goal별 표는 `goalTaskRow`의 `<tr>`에 `data-status`를 넣는다.
  - 상태별 표는 행을 새로 만들든 다시 쓰든 그릴 때마다 `row.dataset.status`를 설정한다. 그래서 같은 요소에서도 상태가 바뀐다.
  - class가 아니라 속성을 쓰는 이유는 전역 `.running` 글자색 규칙(1-5)을 피하기 위해서다.
2-2. **칠하는 대상.** `data-status="running"`만 칠한다. paused·pending·blocked·done·closed는 칠하지 않는다. 일시정지는 상태별 표의 실행 중 묶음에 있어도 화면 상태가 paused이므로 칠하지 않는다.
2-3. **표 행 배경.** `02-base.css`의 `tr[data-task]:hover` 앞에 `tr[data-task][data-status=running]{background:var(--running-bg)}`를 둔다.
  - 특이도가 hover·`.scope-preview`·`.selected` 규칙과 같고 그 앞에 놓이므로, 그 셋이 실행 중 배경을 이긴다.
  - 표는 `--bg` 바탕 위에 있어서 반투명 토큰을 그대로 쓴다.
2-4. **그래프 카드 배경.** `36-graph.css`에서 `.graph-node` 기본 규칙 바로 뒤, `.match`·`:hover`·`.selected` 앞에 `.graph-node[data-status=running]{background:linear-gradient(var(--running-bg),var(--running-bg)) var(--bg)}`를 둔다.
  - 반투명 토큰을 `--bg` 위에 겹쳐 그려서 띠의 `--bg-sub`가 비치지 않게 한다(1-2).
  - 뒤의 세 규칙은 `background` 축약형이라 그림 층까지 지우므로, 검색 일치·hover·선택이 그대로 우선한다.
2-5. **실행 중 면의 메타 글자.** 공용 대체 규칙 `44-dense.css:21`의 상태 목록에 `[data-status=running]`을 더한다: `:is(tr,.graph-node,…):is(:hover,.selected,.active,.scope-preview,[data-status=running]) :is(small,.muted,.mono,.subtext,time,…):not(.badge *){color:var(--text-sub)}`.
  - 이 규칙은 앞 `:is`에 `#sidebar a`가 있어 특이도가 ID 단위이므로 `.row-actions small`(0,1,1)·`.error-text`(0,1,0)·`.muted`·`.subtext`를 모두 이긴다. 그래서 실행 중 면 위의 Task ID 칸(프로젝트 이름 포함), Goal 번호, 진행 힌트, `small.muted` 사유, `small.error-text` 오류, 그래프 카드 ID가 모두 `--text-sub`가 된다. 1-6의 계산으로 28개 테마 모두 4.5:1 이상이다.
  - `data-status`를 가진 요소는 그래프 카드와 2-1의 두 표 행뿐이다(1-5). `tr.group`에는 `data-status`가 없으므로 걸리지 않는다.
  - 이 규칙은 배경과 별개라 hover·선택·검색 일치가 배경을 바꿔도 글자는 `--text-sub`로 남는다. 그 면들은 이미 같은 규칙으로 `--text-sub`를 쓴다.
  - 상태 라벨(`.graph-node-status`, 표의 배지)은 이미 `--text-sub`이고 제목은 `--text`이므로 바꾸지 않는다. 배지 안 글자는 `:not(.badge *)`로 계속 빠진다.
  - `12-tables.css:55`는 바꾸지 않는다. 실행 중 면의 글자는 공용 규칙 하나가 정한다.
2-6. **색 말고도 상태를 알 수 있다.** 배경은 보조 표시다. 그래프는 점+라벨, Goal별 표는 상태 배지, 상태별 표는 묶음 머리와 행 aria-label이 상태를 그대로 알린다. 그래서 색만 다른 상태가 생기지 않는다(`docs/core/uiux-principles.md:188`, `:191`).
2-7. **문서 정본.** 같은 Task가 문서를 제자리에서 고친다. 바뀌는 문장은 아래와 같다.
  - DESIGN §18.5 화면 상태 문단(`18-console.md:114`): 그래프 카드와 두 표의 Task 행이 화면 상태를 `data-status`로 갖고, running만 `--running-bg`를 깔며 그 위 메타 글자(행 동작 사유·오류 포함)는 `--text-sub`이고, hover·선택·검색 일치·범위 미리보기가 그 배경을 대신한다는 현재 동작을 적는다.
  - UI 표준 §3.1 대체 규칙(`ui-design-standard.md:55`): 대체가 걸리는 면에 "보드 Task 행·그래프 노드의 실행 중 면(`--running-bg`, 그래프는 `--bg` 위 합성)"을 더하고, 대체 대상이 `small`(행 동작 사유·오류 글자 포함)·muted·mono·subtext·time 글자임을 적는다.
  - UI 표준 §5.1(`:220-221`): 보드 Task 행은 실행 중이면 `--running-bg` 보조 배경을 깔고 hover·범위 미리보기·선택이 그 배경을 대신한다는 문장을 더한다. 메타 글자 문장은 "선택·hover·실행 중 행"으로 넓힌다.
  - UI 표준 §5.3(`:235`): "배경은 넣지 않습니다"에 보드 Task 행·그래프 노드의 실행 중 면(§5.1·§5.16)은 행 전체 보조 배경이며 상태 점·라벨을 대신하지 않는다는 예외를 붙인다.
  - UI 표준 §5.16(`:344`, `:346`): 노드 면은 `--bg`이고 실행 중 노드는 `--bg` 위에 `--running-bg`를 겹친 면이며 그 위 id는 `--text-sub`이고, 검색 일치·hover·선택이 그 면을 대신한다고 고친다.
  - UI 표준 §6 겹칠 때 규칙(`:370-374`): '실행 중' 항목을 선택 앞의 1번으로 옮기고 "실행 중: 보드 Task 행·그래프 노드는 `--running-bg` 보조 배경과 `--text-sub` 메타 글자를 씁니다. 다른 목록 행은 상태 점과 라벨만 바뀝니다."로 바꾼다. 그 아래 선택 항목에 hover·검색 일치·범위 미리보기와 함께 실행 중 배경을 대신한다는 구절을 더해, 위에서 아래로 덧씌우는 순서가 §2-3·§2-4의 CSS 순서와 같게 한다.
  - TESTS.md `ConsoleNavigation` 문장에 실행 중 표시 약속을 한 구절 더한다.

## 3. 검증

3-1. 새 시나리오 `cmd/theora/console_route_running_test.mjs`는 fixture로 자기 상태를 부팅한다. 다음 순서로 단언한다.
  1. A 프로젝트 Task를 `execution:{active:true}`로, B 프로젝트 Task를 blocked로 둔다.
  2. 상태별 보기: A 행은 `data-status="running"`, B 행은 `blocked`다.
  3. A를 `status:'paused'`(active 아님)로 바꾸고 `push()`한다. 같은 행 요소가 남아 있고 그 값이 `paused`다. 같은 요소인지는 바뀌기 전에 잡아 둔 요소와 비교해 확인한다.
  4. A를 `ready`(active 아님)로 바꾸면 값이 `pending`이다.
  5. Goal별 보기와 그래프 보기(`.graph-node[data-task]`)에서도 running과 running이 아닌 상태의 값을 같은 방식으로 단언한다. Goal별 보기는 상태 변경 뒤 값이 바뀌는 것까지 단언한다.
  6. 실행 중 행을 선택하면 `selected` class와 `data-status="running"`이 함께 있다. 우선순위를 CSS 순서로 정하는 전제를 확인하는 단언이다.
3-2. 이 시나리오는 2-1을 빼면(속성을 넣지 않거나 상태별 표가 다시 쓰는 행에서 갱신하지 않으면) 실패한다. 색·글자색·px·CSS 글자 단언은 넣지 않는다(DESIGN §3.3). CSS 순서, 그래프의 겹쳐 그리기, 2-5의 상태 목록과 특이도는 리뷰가 확인한다.
3-3. 대비 수치는 1-6의 선언값 계산이 근거이고, 실제 화면에서 읽히는지는 착륙 뒤 운영 관찰(§0)로 본다.

## 4. 경계

4-1. 실행 중 배경과 글자 대체는 표시만 바꾼다. 실행 동작·힌트 판정·정렬·필터·개수는 그대로다.
4-2. 그래프 배치 캐시는 제목·상태 변경으로 다시 배치하지 않는다(DESIGN §18.5 그래프). 상태가 바뀌면 생성 HTML의 `data-status`가 달라지므로 기존 비교(`30-goal-board.js`)로 카드만 다시 그려진다.
4-3. 상태별 표는 `row.innerHTML`이 같아도 `data-status`가 바뀔 수 있다. 그래서 속성은 innerHTML 비교와 상관없이 매번 설정한다.

## 5. 하지 않는 것

5-1. Goal 묶음 띠(`.graph-goal`, `--bg-sub`)의 색은 바꾸지 않는다.
5-2. 작업 이력 표, Goal 개요 체크리스트, 프로젝트 표 등 보드 밖 목록은 칠하지 않는다.
5-3. 일시정지·막힘·대기 등 다른 상태의 배경을 새로 칠하지 않는다.
5-4. 테마 토큰 값(`--running`, `--mix-status-bg`, `--muted`, `--danger-text`)과 테마 설정 화면은 바꾸지 않는다.
5-5. 색·CSS 순서를 검사하는 스타일 테스트는 두지 않는다(DESIGN §3.3). `TestThemeContrast`의 판정 조합에 실행 중 면을 더하지도 않는다.
5-6. 행 동작 오류 글자를 `--danger-text`로 칠하지 않는다. 지금 그 글자는 cascade로 다른 행 동작 글자와 같은 메타 색을 쓰고(1-6), 이 Goal은 실행 중 면에서 그 메타 색을 `--text-sub`로 바꿀 뿐이다. 오류임은 문구와 `role="status"`로 알린다. 행 오류를 위험 색으로 바꾸면 graphite(4.058)·rust(4.031)에서 실행 중 면 대비가 모자라므로 토큰 변경과 함께 다룰 일이다.
5-7. 공용 규칙과 겹치는 `12-tables.css:55`를 정리하지 않는다.

## 6. Task

1. **`running-tint` — 실행 중 카드와 행에 연한 상태 배경을 칠한다** (약 70줄) — §2, §3, §4. 부족한 것: 1-1, 1-2, 1-3, 1-4, 1-5, 1-6, 1-7, 1-8. 완료 조건 테스트: `TestConsoleNavigation`의 새 시나리오 `cmd/theora/console_route_running_test.mjs`. 상태별 표·Goal별 표·그래프에서 화면 상태 running인 Task 요소에만 `data-status="running"`이 붙는지 단언한다. 같은 Task를 일시정지·대기로 바꾸고 `push()`하면 값이 `paused`·`pending`으로 바뀌는지도 단언한다. 상태별 표에서는 같은 행 요소에서 바뀌는지 본다. 막힘 Task는 `blocked`인지, 선택한 실행 중 행이 `selected`와 `data-status="running"`을 함께 갖는지도 단언한다. 2-1을 빼면 실패해야 하며 색·글자색·CSS 글자 단언은 두지 않는다. 변경 허용 경로: `cmd/theora/console/console.css.d/36-graph.css`, `cmd/theora/console/console.css.d/02-base.css`, `cmd/theora/console/console.css.d/44-dense.css`, `cmd/theora/console/console.js.d/28-board.js`, `cmd/theora/console/views.js.d/16-board.js`, `cmd/theora/console_route_running_test.mjs`, `docs/core/design/18-console.md`, `docs/core/ui-design-standard.md`, `docs/core/TESTS.md`. touches: `cmd/theora/console/console.css.d/36-graph.css`, `cmd/theora/console/console.css.d/02-base.css`, `cmd/theora/console/console.css.d/44-dense.css`, `cmd/theora/console/console.js.d/28-board.js`, `cmd/theora/console/views.js.d/16-board.js`, `docs/core/design/18-console.md`, `docs/core/ui-design-standard.md`, `docs/core/TESTS.md`. deps: 없음.

   brief — 왜: 지금은 실행 중 Task가 점 색으로만 구분되어 보드에서 한눈에 찾기 어렵다. 무엇을: 그래프 카드와 두 표의 실행 중 Task만 `--running-bg`로 칠하고 그 면의 메타 글자(행 동작 사유·오류 포함)를 `--text-sub`로 바꾸며 hover·선택·검색 일치가 배경에 우선하게 한다. 어떻게: 기존 `taskStatus`를 `data-status` 속성으로 두 표 행에도 싣고, 같은 특이도의 배경 규칙을 hover·선택 규칙 앞에 둔다. 그래프는 `--bg` 위에 겹쳐 그린다. 공용 메타 글자 대체 규칙 `44-dense.css:21`의 상태 목록에 `[data-status=running]`을 더한다. 그다음 DESIGN §18.5·UI 표준 §3.1·§5.1·§5.3·§5.16·§6·TESTS.md를 현재 동작으로 고친다.
