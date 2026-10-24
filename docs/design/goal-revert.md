# 착륙한 Goal을 요청 하나로 되돌린다 (goal-revert)

착륙한 Goal 하나를 `theora goal revert <goal>` 또는 콘솔의 [Goal 되돌리기] 한 번으로 main에서 되돌린다. 되돌림도 보통 Task처럼 gate·독립 리뷰·엔진 병합을 거친다. 역방향 변경은 모델이 다시 쓰지 않고 엔진이 Git으로 만든다. 대상 Goal이 게시한 Task마다 되돌림 Task를 하나씩 두고, 최신 착륙부터 차례로 되돌린다. main과의 병합·충돌·재시작은 기존 capture sync와 충돌 round가 맡는다.

## 0. 결과

사용자 요청(2026-10-25): Theora에 없는 기능으로 "착륙한 Goal 되돌리기 (goal revert)"를 들은 뒤 "맞네. 1,2,3 진행하는게 좋겠다." 그리고 단위 질문에 "Goal 단위만"을 골랐다(Goal 하나의 병합 commit을 전부 되돌리는 수정 Goal을 만들고, 충돌은 기존 충돌 round가 풀고 gate·리뷰를 그대로 거친다).

관측(2026-10-25, origin/main 3a3e3caa):

- 엔진은 검증된 Task를 main에 직접 게시한다(§4.3-6). 착륙한 변경을 되돌리는 명령·화면은 없다. 사람이 손으로 revert commit을 main에 push하면 gate·리뷰를 우회한다. 지금은 수정 Goal을 새로 설계해 모델이 역방향 변경을 다시 써야 한다.
- 각 Task의 main 반영은 성공한 merge run result의 `expected_old`(H)와 `new`(N)로 기록된다. `Engine.taskMergeRange`는 그 N이 `Task.MergedCommit`과 같을 때만 범위로 인정한다(`core/engine/goal_review.go`). 반면 무수정 PASS로 끝난 `goal-review`도 `MergedCommit`을 받지만 merge run은 없다(`completeGoalReview`·`CompleteReviewedTask`). 그래서 "게시한 Task"는 `MergedCommit`이 아니라 일치하는 성공 merge run으로 가려야 한다.
- N은 보통 H를 첫 부모로 한 `Merge task candidate` commit이다. 다만 head가 base와 같으면 candidate를 그대로 쓰는 fast-forward이고, 이때 H..N에는 여러 round의 commit과 capture sync 병합이 섞인다. 그래서 되돌림 단위는 commit이 아니라 두 tree(H, N)의 차이다.
- 같은 Goal의 N들은 main에 차례로 non-force 게시되므로 조상 관계로 줄 선다. merge run id는 run을 먼저 열고 잠금을 나중에 잡으며 재진입이 과거 범위를 새 run에 기록할 수 있어 착륙 순서가 아니다(`openStage`·`mergeLocked`·`finishPublished`).
- 승인된 코드 예산은 Task 쪽 `Budget <goal>/<task>` commit으로 `theora.budget.json`에 더해지므로 H..N 안에 있다. Task는 이 파일을 바꿀 수 없다(`core/engine/line_scope.go`). Task가 리뷰를 거쳐 `docs/design/<goal>.md`를 고쳤다면 그것도 H..N 안에 있다(§4.3-1).
- capture는 round 1 무변경이어도 worktree HEAD가 base와 다르면 그 HEAD를 candidate로 채택한다(`captureCandidate`). 그 뒤 main head가 base와 다르면 `capture_sync`로 main을 병합하고, 충돌은 `continue.kind: conflict` 충돌 round로 간다(`finishCaptureSync`). 진짜 Git 병합 상태(MERGE_HEAD·unmerged index)·표식 검사·재시작 완결은 이 경로가 이미 갖고 있다(§4.3-3·§4.8). 이 경로는 commit 하나를 main에 병합하므로, 되돌림을 "commit 하나 + main 병합"으로 만들면 충돌을 모두 그대로 맡길 수 있다.

결과:

- **요청.** `theora goal revert <goal>`(번호·slug, §10.1의 Goal 인자 규칙)과 콘솔 Task 상세 Goal 영역의 [Goal 되돌리기]가 같은 함수를 쓴다. 다음을 모두 만족할 때만 받는다. 상태를 바꾸지 않는 거부는 exit 2·HTTP 400이다.
  - 대상 Goal이 done이다.
  - 되돌릴 변경이 있는 Task가 하나 이상이다(아래 Task 구성).
  - 대상의 Task에 선행으로 걸린 다른 Goal이 모두 done 또는 closed다. 열린 의존 Goal은 지울 코드 위에 구현되기 때문이다.
  - DB가 실행 계약 1이다.

  받으면 Goal `revert-<대상 seq>`를 등록하고, 같은 프로세스에서 `theora start <id>`와 같은 실행 요청(계약 1 `execute`)으로 시작을 요청한다. 출력·응답은 새 Goal 번호다.
- **Task 구성.** 대상 Goal에서 되돌릴 변경이 있는 Task마다 되돌림 Task를 하나씩 둔다. 기준은 하나다. 성공한 merge run의 `new`가 `MergedCommit`과 같아 범위 {H,N}이 있고, 아래 R이 N과 다른 tree를 가진 Task다(`ChangedFiles(N,R)`이 비지 않음). 그래서 merge run이 없는 무수정 PASS `goal-review`, findings를 모두 거절해 H..H로 기록된 무변경 수정, 보호 경로(`docs/design/` 등)만 바꾼 Task는 빠진다. 지적을 고쳐 병합한 `goal-review`는 들어간다. Task id는 `t<대상 Task 표시 번호>`(예: `t951`)로, 대상 Task id가 `goal-review`여도 자동 Goal 리뷰 Task와 겹치지 않는다. `reverts`에 `<대상 goal>/<대상 task>`를 저장한다. 순서는 범위 N의 조상 관계로 최신 착륙부터이며, 각 Task는 바로 다음으로 최신인 되돌림 Task를 `deps`로 갖는다. 조상 관계로 줄 서지 않으면 오류다. Task가 둘 이상이면 `goal add`처럼 마지막 `goal-review`가 붙어 되돌림 전체를 리뷰한다.
- **되돌림 commit.** Task 하나의 범위 {H,N}에 대해 R = tree는 H, 부모는 N인 commit이다. 단 Goal 기록 경로 `theora.budget.json`과 `docs/design/` 아래 항목은 N 판본으로 둔다. 그래서 N..R의 차이는 그 착륙의 역방향 그대로이고, 상한은 낮아지지 않으며 Goal 설계 기록도 남는다. 이 commit은 범위 두 개만으로 정해지며 만들 때 충돌이 없다.
- **엔진.** `reverts`가 있는 Task의 prepare가 새 worktree를 만들 때(`freshTree`)만, 통합 head 대신 base = N, worktree branch head = R로 만든다. 이후는 바뀌지 않는다.
  - implementer는 고칠 것이 없으면 바로 submit한다.
  - capture는 HEAD R을 candidate로 채택하고 main head(N의 후손이며 앞선 되돌림이 이미 착륙한 상태)를 capture sync로 병합한다. merge-base가 N이므로 결과는 main에서 그 착륙만 빠진 tree다.
  - 충돌은 기존 충돌 round로 간다. gate·리뷰·병합·head sync·재시작·이어받기도 기존 경로다.
  - R이 commit이므로 worktree에 엔진만 아는 미커밋 상태가 없다.
- **등록 내용.** 각 Task의 touches는 ChangedFiles(N,R)을 `graph.GoalReviewPaths`의 접기로 상한에 맞춘 것이다(병렬 잠금 힌트). allowed는 두지 않는다. 되돌림의 범위는 설계가 쓰는 경로 목록이 아니라 엔진이 만든 R과 그 위의 충돌 해소이고, 리뷰가 그 diff를 판정한다. main의 이름 바꿈을 따라간 경로도 그래서 막히지 않는다. Goal·Task 제목과 spec은 고정 문구다(현재 언어, §10). Task spec에는 다음을 쓰고, 대상에 기대는 done Goal이 있으면 Goal spec에 그 번호를 적는다.
  - 대상 Task 번호·범위
  - "엔진이 되돌림 commit을 worktree에 두었다. 바꿀 것이 없으면 바로 submit한다. 충돌 round가 열리면 되돌림과 그 뒤 main 변경의 의도를 함께 지켜 풀고 되돌림 밖의 변경을 더하지 않는다. 전체 검사는 gate가 한다."
- **상태.** 대상 Goal은 done으로 남는다(Task 상태·`merged_commit`·설계 파일 불변). 되돌림 기록은 revert Goal 자체다. 같은 Goal을 다시 요청하면 같은 id라 등록이 거부된다. revert Goal을 되돌리면 원래 변경을 다시 넣는다.

확인:

- 리뷰 전 필수(구현 Task의 테스트). 아래 명령은 설계자가 origin/main 3a3e3caa에서 그대로 실행해 exit 0을 확인했고, 새 테스트는 Task가 더한다.
  - `TestRevertCommit`(core/gitops 실제 Git):
    - merge commit 범위와 capture sync 병합이 섞인 fast-forward 범위 각각에서 R의 tree는 H, 부모는 N이다.
    - `theora.budget.json`·`docs/design/x.md`는 N 판본이고 N..R 변경에 없다.
    - R에 그 뒤 main을 병합하면 그 착륙만 빠지고, 같은 줄을 뒤에 고친 commit이 있으면 충돌 표식이 남는다(사용자 index·worktree는 R 생성 중 불변).
  - `TestGoalRevert`(core/engine 가짜 Git):
    - 되돌림 Task의 새 attempt는 base N·HEAD R로 준비되고, round 1 무변경 submit이 candidate R을 채택한 뒤 main으로 capture sync한다.
    - 그 병합 충돌은 기존 충돌 round로 간다.
    - 이어받은 worktree와 prepare 직후 재시작은 R을 다시 만들지 않는다.
  - `TestGoalRegistration`의 새 행: `reverts`가 저장·조회되고 Goal JSON에는 없다.
  - `TestGoalCommands`의 새 행:
    - CLI와 `/goal/revert`가 done 아님·되돌릴 변경 없음(모든 Task가 merge run 없음·H..H·보호 경로만)·열린 의존 Goal·계약 0을 상태 변경 없이 거부한다.
    - 정상 요청은 `revert-<seq>`에 되돌릴 변경이 있는 Task(무수정 PASS `goal-review`·H..H 무변경 수정·`docs/design/`만 바꾼 Task는 섞여 있어도 빠진다)별 되돌림 Task를 최신 착륙부터 deps 사슬로 등록한다. run id가 착륙 순서와 뒤집힌 입력에서도 사슬은 조상 관계를 따른다. 각 Task는 `reverts`·접힌 touches·빈 allowed를 갖고 등록 뒤 시작이 요청되며, 두 번째 요청은 거부한다.
- 착륙 뒤 운영 관찰(운영자): Task 둘인 작은 done Goal 하나를 임시 프로젝트에서 되돌려 revert Goal이 gate·리뷰·병합을 지나 main에서 그 변경이 빠지는지 본다. 결과를 `.theora/evidence/goal-revert/`에 남긴다.

## 1. 부족한 것

- 되돌림 대상을 표시하는 Task 필드가 없다(`graph.Task`, `tasks` 표, `store.AddGoal`).
- 게시 범위를 고르는 규칙이 Goal review 안에만 있고(`taskMergeRange`), 게시 없는 Task를 오류로만 다룬다.
- 착륙 범위 하나를 "부모 N·tree H" commit으로 만드는 Git 동작이 없다(`gitops`, engine `Git` interface).
- prepare가 Task 종류에 따라 다른 base·시작 commit으로 worktree를 만드는 자리가 없다(`Engine.freshTree`).
- 요청 명령·콘솔 경로·버튼과 그 거부·Task 구성 규칙이 없다(`cmd/theora` dispatch, `uiWrite`, `50-detail.js`의 Goal 영역).

## 2. 설계

### 2.1 저장

`tasks`에 `reverts TEXT NOT NULL DEFAULT ''`를 더한다(`<goal>/<task>`). 새 DB는 `schema.sql`, 기존 DB는 `addTaskCompareColumn`과 같은 방식의 열 추가로 맞춘다. 두 열 추가는 한 함수로 묶어도 된다. `graph.Task.Reverts`로 읽고 `AddGoal`이 쓴다. Goal JSON(`ParseGoalSpec`)·`goal update` patch·`goal show` 카드에는 이 키가 없다. 내부 `compare`와 같다. 사람이 Goal 파일로 되돌림 Task를 만들거나 바꾸지 못하게 하려는 것이다. 요청 함수만 등록 직전에 값을 넣는다.

### 2.2 되돌림 commit (gitops)

`Repo.RevertCommit(ctx, from, to, message string) (string, error)`는 범위 {H=from, N=to}의 R을 만든다. 순서는 다음과 같다.

1. 임시 index에 H를 읽는다.
2. `theora.budget.json`과 `docs/design/` 아래 항목을 지우고 N의 같은 항목으로 채운다.
3. `write-tree` 뒤 `commit-tree -p N`으로 만든 commit id를 돌려준다(ref 없음).

사용자 index·worktree는 건드리지 않는다. engine `Git` interface에 같은 메서드를 더하고 가짜 Git(`fake_git_test.go`)도 구현한다. `RepoGit`은 `*gitops.Repo`를 품어 그대로 만족한다.

### 2.3 엔진

- `MergeRange(ctx, store, task) (DiffRange, bool, error)`: `taskMergeRange`를 패키지 함수로 꺼낸다. 성공 merge run이 없으면 `false`, 있는데 `MergedCommit`과 다르면 오류다. Goal review는 지금처럼 `goal-review`가 아닌 done Task에서 `false`를 오류로 다룬다. CLI도 같은 함수를 쓴다.
- `freshTree`: `a.task.Reverts != ""`이면 `removePriorTrees` 뒤 그 Task의 범위를 읽어 `RevertCommit(H, N, "Revert <goal>/<task>")`로 R을 만든다. a.base·`base_commit`은 N으로 하고 `AddWorktree(a.worktree, a.branch, R)`로 만든다. 범위가 없으면 prepare 실패다(요청 뒤 기록이 바뀐 경우). `adoptTree`·head sync·capture·capture sync·충돌 round·restart는 바꾸지 않는다. R은 branch의 commit이므로 이어받기·salvage·재시작이 보통 candidate처럼 다룬다.

### 2.4 요청 (cmd/theora)

`goal revert`는 인자 1개다(`main.go`의 counts·dispatch). 함수 `goalRevert(ctx, store, project, goalArg, out)`는 다음 순서로 동작한다.

1. `resolveGoalArg`로 대상을 찾는다.
2. 실행 계약 1인지 확인한다.
3. `graph.GoalStatus`가 done인지 확인한다.
4. 모든 Goal의 `Edges` 중 `FromGoal`이 대상인 다른 Goal을 모아, done·closed가 아닌 것이 있으면 거부한다.
5. 대상 Task마다 `MergeRange`가 `true`이면 `RevertCommit`으로 R을 만들고 `ChangedFiles(N,R)`을 읽는다. 목록이 빈 Task는 뺀다. 남은 Task가 없으면 "되돌릴 변경 없음"으로 거부한다. R 객체는 쓰지 않는다.
6. 남은 범위의 N을 `IsAncestor`로 최신부터 줄 세운다.
7. 각 목록을 `GoalReviewPaths`로 접어 touches로 쓴다.
8. Goal JSON(Task와 deps 사슬)을 만들어 `ParseGoalSpec`으로 같은 검증을 거친다. 자동 `goal-review`는 등록(`AddGoalTx`의 `WithGoalReview`)이 붙인다.
9. 각 Task에 `Reverts`를 넣어 `issueService(...).register`로 등록한다(issue 사본 포함).
10. 시작을 요청한다. CLI는 `executionCommand`, 콘솔은 같은 `consoleControl.execute`를 쓴다.

검증 실패는 아무것도 쓰지 않는다. 시작 요청 실패는 등록을 되돌리지 않고 오류와 Goal 번호를 함께 알린다(§10.1의 접수·완료 구별).

콘솔 `/goal/revert`는 `/goal/close`와 같은 form·출처(`?project`)·Origin 경계를 쓴다(`ui.go`의 `uiMethod`·`uiWrite`, `console_api.go`, `console_project_detail.go`의 목록). 거부는 400·409, 성공은 새 Goal 번호다. Task 상세 Goal 영역(`50-detail.js`의 `loadGoal`)에 Goal이 done일 때만 [Goal 되돌리기] 버튼을 그린다. 누르면 확인 뒤 보내고 결과를 toast로 보인다. 문구는 lang 표에 넣는다.

## 3. 하지 않는 것

- Task 하나만 골라 되돌리기(사용자 선택: Goal 단위만). 내부 Task 분할은 요청 단위가 아니다.
- 되돌림 전용 stage·역할·리뷰 기준·packet 절. 기존 implement·capture sync·충돌 round·gate·review를 그대로 쓴다.
- 대상 Goal의 상태 변경(done 유지), 설계 파일 삭제, issue 다시 열기.
- 대상에 기대는 done Goal의 자동 연쇄 되돌림. 깨지면 revert Task의 gate·리뷰가 드러내고 기존 Maestro 경로로 다룬다.
- `theora.budget.json` 상한 낮추기.
- 사람이 Goal JSON으로 `reverts`를 지정하는 것.
- 실행 계약 0 DB 지원.

## 4. Task

### revert-prepare

엔진이 되돌림 Task를 대상 착륙의 되돌림 commit 위에서 시작한다. §2.1·§2.2·§2.3을 구현한다. 읽을 DESIGN 절: §4.3-1, §4.3-3, §4.6, §4.7, §4.8, §4.9의 Goal 전체 리뷰, §5, §9.2, §9.3. 리뷰 전 필수 검사: `go test ./core/gitops -run '^TestRevertCommit$' -count=1`, `go test ./core/engine -run '^(TestGoalRevert|TestGoalReview)$' -count=1`, `go test ./core/store -run '^TestGoalRegistration$' -count=1`, `go test ./core/policy -run '^TestContractList$' -count=1`. 전체 검사는 gate가 한다. TESTS.md에 core/gitops `RevertCommit`(스모크 계약 수 문장 포함)과 core/engine `GoalRevert`를 더한다.

허용 경로: `core/graph/model.go`, `core/store/schema.sql`, `core/store/store.go`, `core/store/tasks.go`, `core/store/contract_goal_registration_test.go`, `core/gitops/revert.go`, `core/gitops/smoke_test.go`, `core/engine/types.go`, `core/engine/inherit.go`, `core/engine/goal_review.go`, `core/engine/goal_revert.go`, `core/engine/fake_git_test.go`, `core/engine/contracts_test.go`, `core/engine/contract_goal_revert_test.go`, `docs/core/design/04-execution.md`, `docs/core/design/05-storage.md`, `docs/core/design/09-git.md`, `docs/core/TESTS.md`.

### revert-command

`theora goal revert`와 콘솔 [Goal 되돌리기]로 되돌림 Goal을 등록하고 시작한다. §2.4를 구현한다. 선행: `revert-prepare`. 읽을 DESIGN 절: §4.9, §4.10, §10.1, §10.3, §18.2, §18.6, §18.11의 쓰기 표, §19.7. 리뷰 전 필수 검사: `go test ./cmd/theora -run '^(TestGoalCommands|TestLanguageTables)$' -count=1`, `go test ./core/policy -run '^TestContractList$' -count=1`. 전체 검사는 gate가 한다. TESTS.md의 cmd/theora `GoalCommands` 문장에 되돌림 요청을 더한다.

허용 경로: `cmd/theora/main.go`, `cmd/theora/goal_revert.go`, `cmd/theora/tasks.go`, `cmd/theora/ui.go`, `cmd/theora/console_api.go`, `cmd/theora/console_project_detail.go`, `cmd/theora/console/console.js.d/50-detail.js`, `cmd/theora/console/console.css.d/14-detail.css`, `cmd/theora/contracts_test.go`, `cmd/theora/goal_revert_contract_test.go`, `cmd/theora/ui_contract_test.go`, `core/lang/en/cli.json`, `core/lang/ja/cli.json`, `core/lang/zh-Hans/cli.json`, `core/lang/zh-Hant/cli.json`, `core/lang/en/detail.json`, `core/lang/ja/detail.json`, `core/lang/zh-Hans/detail.json`, `core/lang/zh-Hant/detail.json`, `docs/core/design/10-cli.md`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`.
