# Task를 main에 바로 병합한다 (task-to-main)

이 파일이 이 Goal의 설계 정본이다. [p2-goal-branch](p2-goal-branch.md)의 Goal 브랜치·착륙(2·4·5절, 8절의 착륙 표시)을 대체한다. 같은 파일의 3절(Goal 카드·design)·6절(설계 파일)·7절(교훈)은 그대로 둔다. 다만 7-1에서 착륙 fix Task의 쌍을 다룬 부분은 이 파일의 4-5로 바뀐다.

## 0. 관측과 결정 (2026-10-12)

- **착륙은 Task 하나를 세 번 gate한다.** Task 하나가 거치는 gate는 후보 gate, Goal head에 대한 병합 tree gate, 착륙 gate다. Goal이 착륙을 기다리는 동안 다른 Goal이 main에 들어가면 동기화(sync)가 필요하고, 충돌이 나면 엔진이 sync Task를 더한다. 착륙 gate나 Goal review가 실패하면 fix Task를 더한다.
- **sync·fix Task가 15개 생겼다** (2026-10-11 12:00Z 이후, budget-merge 설계 0절의 집계).
  - sync Task 하나에 14~48분이 걸렸다. 그 안에서 full gate가 두 번 돈다.
  - fix-1 중에는 flake 반복으로 4시간이 걸린 것이 있다.
  - fix가 도는 동안 다른 Goal이 착륙하면 같은 Goal에 sync가 다시 생긴다 (publish-events sync-1·2·3, model-usage-fast sync-1·2).
- **충돌 파일은 대부분 `theora.budget.json`이다.** 같은 파일은 Task 병합(§17.32 충돌 round)에서도 충돌한다.
- **Task 병합과 착륙이 같은 일을 두 번 한다.** 두 경로 모두 "다른 변경이 섞인 head에 병합 → 충돌이면 round → 병합 tree gate"를 한다. 착륙은 이것을 Goal 단위로 한 번 더 할 뿐이다.
- **결정 (사용자, 2026-10-12).** 처음부터 원했던 B안으로 간다.
  - Task의 병합 대상은 `main`이다. Goal 브랜치는 만들지 않는다.
  - main과의 충돌은 그 Task의 attempt 안에서 기존 충돌 round(§17.32)로 푼다.
  - main에 대한 병합 tree gate가 곧 main 병합 gate다. 그래서 Task당 gate는 두 번(후보 gate, 병합 tree gate)이다.
  - Goal 단위 리뷰는 엔진이 등록 때 더하는 마지막 Task `goal-review`로 한다 (4절).
  - 설계 파일은 등록 때 main에 넣는다 (3절).

## 1. 흐름

```
goal add ──▶ store에 Goal 등록 + GitHub issue (p2-publish-events 1-1)
              Task 2개 이상이면 마지막 Task goal-review를 덧붙인다 (4절)
엔진 다음 tick ──▶ design이 있으면 docs/design/<goal>.md를 main에 commit·push (3절)
Task: worktree ← main head
      implement → capture(+ main head sync) → 후보 gate → review
      → merge: fetch → main에 병합 → 병합 tree gate → main으로 non-force push → 로컬 main 전진
      → done = main에 들어감 → issue 갱신 (p2-publish-events 1-3)
goal-review (deps가 모두 done): 슬롯 밖 Goal review run이 Goal의 Task별 병합 범위를 본다
      pass → Task를 바로 done
      findings → Task admission, round 1 # Findings부터 고치고 보통 Task처럼 gate·review·merge
Goal의 Task가 모두 done ──▶ Goal 완료, issue 닫기
```

착륙 worker, land run, sync·fix Task, 착륙 대기열과 순서는 없다. 한 Task의 충돌이나 의미 충돌(병합 tree gate 실패)은 그 Task의 round가 푼다. 다른 Task·Goal은 기다리지 않는다.

## 2. Task 병합 대상은 main이다

1. **main head가 무엇인가.** Task 경로가 쓰는 "이 Task의 브랜치 head"는 하나의 함수 `goalHead`를 지난다 (prepare base, capture head sync, 재개 head sync, 이어받기, restart merge, merge loop, 병합 tree gate). 이 함수가 **remote-tracking `<remote>/<project.branch>`**의 head를 돌려준다.
   - `goalHead` 자체는 fetch하지 않는다. tick마다 네트워크를 쓰지 않기 위해서다.
   - fetch는 2-2의 merge 각 시도와 3절의 설계 commit 앞에서만 한다.
   - remote-tracking ref는 엔진 자신의 push가 성공하면 같이 움직인다. 엔진 밖에서 main이 움직인 것(사람의 병합)은 merge의 fetch가 받는다.
   - `goalRef`는 `project.branch`를 돌려준다. 이름을 쓰는 곳은 push, advance 대상, packet `Branch`다.
   - 하드코딩된 `"goal/"+id`는 모두 지운다 (engine·release·gitops·cmd/theora. 위치는 부록 A).
> project-add §4-2 보완: upstream이 없으면 통합 head는 `refs/theora/<branch>`이고 게시는 그 ref의 CAS다. 아래 fetch는 사용자 브랜치의 자손 따라잡기와 엔진 ref 조회, push는 엔진 ref의 원자 CAS로 읽는다. 사용자 checkout은 게시 확인과 무관하며 dirty 질문은 없다.

2. **merge (§4.3-6을 바꾼다).** `mergeLocked`의 loop는 그대로 두고 head를 읽는 방법과 갱신 방법을 바꾼다. 각 시도는 다음 순서다.
   1. `git fetch <remote> <project.branch>` 뒤 `H = goalHead`.
   2. **이미 들어갔는지 먼저 본다 (2-2a).**
   3. 지금처럼 `integrationCandidate`를 부른다.
      - `H == a.base`이고 `mergedGateDue`가 아니면 후보를 그대로 쓴다 (gate 없음, 후보 gate가 이미 이 tree다).
      - `mergedGateDue`면 head가 같아도 병합 tree gate를 돌린다. merged-round-direct(G-113)의 규칙 그대로이며 `TestMergedGateUnchangedRoundGoesToMerge`를 유지한다.
      - 그 밖에는 integration worktree에서 병합한다. 충돌이면 §17.32 충돌 round이고, 깨끗하면 병합 tree gate다 (정의는 `H`에서 읽고, affected 범위는 `H..병합 commit`).
   4. **push 전에 기록한다.** merge run에 note `{"merge_validated":{"head":"<H>","commit":"<N>"}}`를 남긴다 (지금 `release/land_push.go`의 `noteValidated`와 같은 자리와 뜻).
   5. 결과 commit `N`을 `git push -- <remote> <N>:refs/heads/<project.branch>`(`PushCommit`)로 **force 없이** push한다. 지금의 Goal 브랜치 CAS(`CasBranch`)와 주 checkout 갱신 대신 이것이 병합의 원자적 확인이다.
      - **non-fast-forward 거부**(그 사이 main이 움직임): 지금의 CAS 실패와 같다. 1로 돌아가며 최대 3회 다시 하고, 네 번째면 `merge_raced`다 (§4.3-6-4의 횟수 그대로).
      - **그 밖의 push 실패**(네트워크·인증, 또는 응답을 잃음): 같은 횟수 안에서 1로 돌아간다. 결과에 `push_error`(exit code)를 남긴다. 응답을 잃었어도 1의 fetch 뒤 2-2a가 성공으로 맞춘다.
   6. push가 성공하면 `merged_commit = N`, result는 `expected_old = H`, `new = N`이고 Task는 done이다. **main에 들어갔다는 것이 done이다** ([feedback-done-means-landed]의 요구가 내부 상태와 같아진다).
   - **2-2a 이미 들어간 병합.** 이 merge run(또는 restart가 이어받는 이전 merge run)에 `merge_validated {H, N}` note가 있고, `N`이 fetch한 remote main의 조상이면 다시 병합하지 않는다. 그 `H`·`N`으로 result를 채워 6과 같이 끝낸다 (`release/land_push.go` `finishPushed`를 engine으로 옮긴다).
     - restart merge(`restartedMerge`)도 이 판정을 쓴다. 지금은 fetch 전에 조상 판정을 하고, 성공이면 `head..head`를 적는다 (`merge.go:72,84`). 이를 "fetch → note의 `N` 조상 판정 → note의 `H..N`"으로 바꾼다. note가 없으면 지금처럼 새로 병합한다.
     - **성공한 merge run result가 먼저 남아야 done이다.** 지금은 merge run의 `FinishRun`이 실패해도 `AttemptMerged`로 done을 적는다 (`attempt.go:235`, `scheduler.go:226`). 바꾼 뒤에는 `FinishRun`(result `expected_old`·`new`)이 실패하면 done을 적지 않고 2-2b처럼 `interrupted`로 둔다. restart merge가 note로 다시 끝낸다.
     - **Task worktree 정리는 done 전이 뒤로 옮긴다.** 지금은 `attempt.go`의 `finish`가 정리를 먼저 하고 scheduler가 나중에 done을 적는다 (`attempt.go:107`, `scheduler.go:232`). 그 사이에 멈추면 worktree 없는 running Task가 남고, restart가 병합 판정 전에 거부한다 (`restart.go:85`). done 전이가 적힌 뒤에 정리한다.
   - **2-2b push 결과를 모르면 attempt를 소모하지 않는다.** 이 run에 `merge_validated` note가 생긴 뒤의 **모든 종료**(시도 횟수 소진, 중간 재시도의 fetch 실패, 그 밖의 오류)는 끝내기 전에 한 번 더 fetch해 2-2a를 본다. restart merge의 fetch가 실패해도 같다. `N`이 remote main에 있으면 성공이다. fetch가 실패해 알 수 없으면 merge run을 `merge_raced`가 아니라 `interrupted`로 닫는다 (result `publication_unknown: true`). `interrupted`는 attempt를 늘리지도 blocked로 만들지도 않고(`transition.go`의 `failedAttempt`) worktree를 남긴다. 재진입은 restart merge이며 2-2a가 note의 `H..N`으로 끝낸다. `N`이 remote main에 없다고 확인되면 그 run은 지금 loop가 낸 결과 그대로 끝난다: 다시 병합하다 난 `merge_conflict`(충돌 round로 이어짐)·`merged_gate_failed`(수정 round로 이어짐)는 지금처럼 continuation을 갖고, push 재시도를 다 쓴 경우만 `merge_raced`다. 그래서 push된 작업이 blocked로 남거나 다른 attempt로 다시 구현되는 일이 없고, 성공한 merge run이 늘 `H..N`을 갖는다 (4-3).
   - **2-2c 이미 들어 있는 무변경 후보.** `unchangedLandFix`(4-2)로 `candidate == base`인 후보가 merge에 왔는데 그 사이 main이 앞으로 가서 후보가 `H`의 조상이면, 병합할 것이 없다 (지금 `integration.go:47`은 반대 방향만 보고 빈 commit에서 실패한다). 그때는 병합·gate·push 없이 `expected_old = new = H`로 done이다. 후보 tree는 이미 gate를 통과한 main의 일부이기 때문이다.
3. **로컬 main 전진 (push 뒤).** 지금 `release/run.go`의 `advanceLocal`과 `gitops.AdvanceBranch`를 engine으로 옮겨, push 성공 직후 같은 merge run 안에서 부른다.
   - 로컬 `<branch>`는 checkout돼 있을 때만 ff-only로 전진시키고, checkout돼 있지 않으면 전진·생성 없이 head마다 WARN 한 번이며 다시 checkout하면 다음 tick에 재시도한다. `update-ref` CAS는 엔진 ref(`refs/theora/*`)에만 쓰며 항상 `--no-deref`와 `<expected_old>`를 준다.
   - 실패(주 checkout dirty 등)는 WARN이며 Task done을 바꾸지 않는다.
   - tick마다 로컬이 remote-tracking보다 뒤면 같은 전진을 다시 시도한다. 지금 `runner.go` `localBehind`가 하던 일을 scheduler로 옮긴다.
   - 그래서 지금 merge의 `main_checkout_dirty` 질문(`ErrDirtyCheckout` → `needs_input`, `merge_answer.go`의 stash 답)은 쓰지 않는다. 병합의 확인이 로컬 checkout이 아니라 remote push이기 때문이다. 해당 분기와 `merge_answer.go`는 지운다.
4. **push 위치.** 지금 Task 병합 뒤의 `pushAfterMerge`(Goal 브랜치 push, 실패 WARN)는 없어진다. 2-2-3이 그 역할이며 실패는 병합 실패다.
5. **바뀌지 않는 것.**
   - capture 뒤 head sync, 재개 sync, 충돌 round와 그 한도(attempt당 2회), 병합 tree gate의 재실행 판정(`untouchedGatePackages`)과 그 round(§17.22-2).
   - `merged-round-direct`(G-113)의 무변경 round 직행. Task는 `theora.budget.json`을 바꾸지 않으므로 병합 충돌이 없다 (line-budget).
   - 전역 merge mutex. 엔진 안의 병합은 지금처럼 하나씩이다. mutex는 fetch부터 push까지를 감싼다. 지금도 병합 tree gate가 mutex 안이며 바꾸지 않는다.
6. **base 이름.** 문서·RoundMessage의 "Goal 브랜치"·"통합 브랜치"는 "main"으로 고친다 (`mergedRoundMessage` 등. 문장 목록은 부록 A).

## 3. 설계 파일은 등록 때 main에 넣는다

1. **언제.** store의 Goal에 컬럼 `design_published TEXT NOT NULL DEFAULT ''`(main에 넣은 design의 SHA-256)를 `ALTER TABLE ADD COLUMN`으로 더한다. 엔진은 tick마다 `design`이 비어 있지 않고 `sha256(design) != design_published`인 Goal마다 commit `Design <goal-id>` 하나를 main에 넣는다 (새 Goal, 또는 `goal update`로 바뀐 design).
   - 경로는 2-2와 같다: merge mutex 안에서 fetch, integration worktree에서 `docs/design/<goal-id>.md` 쓰기와 commit, non-force push, 로컬 전진. commit 메시지 둘째 줄은 `Design-Hash: <hash>`다.
   - **쓰기 전에 이미 들어갔는지 본다.** fetch한 remote main에서 **가장 최근의** `Design <goal-id>` commit(`git log -1 --grep`, 첫 줄 일치)의 `Design-Hash`가 그 hash이면 파일을 쓰지 않고 hash만 기록한다. 가장 최근 것만 보므로, A → B → A로 되돌린 update는 마지막이 B라서 A를 다시 쓴다. push 응답이나 hash 기록을 잃은 뒤 다른 Task가 그 파일을 고쳤어도 되돌리지 않기 위해서다. 파일 내용 비교로 판단하지 않는다.
   - push가 성공하면 `design_published`를 그 hash로 쓴다. Goal이 끝났는지와 상관없이 hash만 본다. 그래서 마지막 Task가 끝나기 직전에 받아들인 `goal update`도 다음 tick에 main에 들어간다.
   - tick마다 main의 파일을 읽지 않는다. 지금 `syncGoalDesigns`의 `FileAt`·`BranchHead` 조회와 `designSynced` memo는 이 비교로 바뀐다 (lean-gate-tests가 잰 tick당 git 호출이 사라진다).
   - 옛 Goal은 `design_published`가 비어 있다. 컬럼을 더할 때 Task가 모두 done·closed인 Goal은 지금 design의 hash를 채워 다시 쓰지 않게 한다. 열린 Goal은 비워 둬 다음 tick에 main에 넣는다.
   - 이 commit은 gate하지 않는다. `docs/design/` 아래 Markdown 한 파일뿐이고, 등록 전에 설계가 리뷰·승인됐다. `core/policy`의 검사는 `docs/design/`를 읽지 않는다.
   - 다음 Task의 병합 tree gate 범위(`H..N`)에는 들어가지 않는다. 이미 `H`에 있기 때문이다.
   - **실패는 Goal별이다.** 지금 `syncGoalDesigns`는 첫 오류를 돌려주고, 그 오류가 admission을 거쳐 `Run`을 멈춘다 (`goal_branch.go:171`, `scheduler.go:258`). 바꾼 뒤에는 Goal 하나의 fetch·commit·push 실패를 WARN(Goal·단계·exit code)으로 남기고 그 Goal만 대기로 둔다. 다른 Goal은 계속하고, 다음 tick에 다시 한다. `mergeMu.TryLock` 실패(병합 중)도 지금처럼 다음 tick으로 미룬다.
2. **기다리는 것.** `design`이 비어 있지 않고 `sha256(design) != design_published`인 Goal은 Task admission과 Goal review run(4-2) 시작을 하지 않는다. `goal update`로 design을 비우면 엔진은 파일을 건드리지 않고 `design_published`를 비운다 (main의 옛 설계 파일은 이력으로 남는다. 지우려면 Task가 지운다). 등록 직후 첫 tick에 들어가므로 보통 기다림이 없다.
   - 그래서 Task·리뷰어가 main에서 지금 설계를 읽는다.
   - **Maestro도 remote-tracking main을 읽는다.** 지금 Maestro의 두 진입점은 로컬 main을 snapshot한다 (`maestro.go:127`, `maestro_once.go:78`). 로컬 전진(2-3)이 막혀도 설계가 보이도록 둘 다 remote-tracking `<remote>/<project.branch>`를 쓴다. 이것으로 backlog 4d(Maestro가 Goal 브랜치를 못 봐서 "설계 파일이 없다"고 에스컬레이션함)가 풀린다.
3. **`goal update`로 design이 바뀌면** 1이 새 commit을 하나 더 만든다.
   - 실행 중인 attempt의 worktree는 바뀌지 않는다. 지금과 같으며, 답에 바뀐 절을 붙인다.
   - 정본은 card다. 엔진은 card의 design이 바뀔 때만 파일을 쓴다. Task가 설계 파일(자기 Goal 것이든 다른 Goal 것이든)을 고쳐 main에 넣으면, 리뷰를 통과한 변경이므로 되돌리지 않는다. 지금의 `ResetGoalDesign`은 지운다. card와 파일을 맞추려면 `goal update`로 card도 고친다 (지금 운영 규칙과 같다).

## 4. Goal review는 마지막 Task `goal-review`다

1. **등록 때 덧붙인다.** `store.AddGoal(ctx, goal, tasks, edges)`은 Task가 2개 이상이고 `goal-review`라는 Task가 없으면, Task 하나와 그 의존을 덧붙여 저장한다. 덧붙이는 함수는 `core/graph`의 순수 함수 `WithGoalReview(tasks, edges)`이다. CLI `goal add`(`cmd/theora/tasks.go`), 콘솔 `/goal/add`(`console_write.go`), Maestro의 Goal 등록(`maestro_actions.go`)이 모두 `AddGoal`을 지나므로 한 곳이다. 사람이 쓰는 JSON에는 적지 않는다. p2-publish-events가 `AddGoal` 전에 만드는 issue 카드에는 이 Task가 빠지지만, 첫 Task 병합 때 store 카드로 다시 쓴다 (publish-events 1-3).
   - `id`: `goal-review`
   - `title`: `Goal 전체 리뷰`
   - `deps`: 그 Goal의 다른 Task 전부
   - `touches`·`allowed`: 다른 Task들의 합집합이다. `touches`가 50개 또는 `allowed`가 100개를 넘으면 **둘 다 같은 규칙으로** 묶는다. 각 경로를 같은 깊이의 상위 디렉터리 접두로 바꾸고, 두 한도 안에 들 때까지 깊이를 하나씩 줄인다. 같은 깊이로 묶으므로 `allowed ⊇ touches`가 유지되어 `touches_outside_allowed`가 생기지 않는다. 묶으면 허용 범위가 넓어지지만, Goal 전체를 고칠 수 있는 리뷰 Task이므로 받아들인다.
     다른 Task 중 하나라도 `allowed`가 비어 있으면 `allowed`는 빈 목록(산문 판정)이고 `touches`만 50개 한도로 묶는다.
   - `spec`: 고정 문장. "이 Goal이 main에 넣은 변경 전체를 Goal의 목적·설계와 대조한 Goal 리뷰의 지적을 고친다."
   - **id는 예약하지 않는다.** 저장된 Goal JSON(Maestro의 `maestroGoal`, 운영 세션의 `goal update`)에는 이 Task가 그대로 들어 있고 그대로 되돌아온다. 그래서 `ParseGoalSpec`·`UpdateGoal`의 Task 집합 검사를 바꾸지 않는다. 지금 엔진이 더한 sync·fix Task를 update JSON에 넣는 것과 같다.
   - 엔진은 id가 `goal-review`인 Task를 4-2대로 다룬다.
   - Task가 1개인 Goal에는 더하지 않는다. 그 Task의 리뷰가 Goal 리뷰다.
2. **reviewer가 먼저다: Goal review run.** 지금 착륙 run과 fix Task가 쓰는 구조(land run의 findings → fix Task round 1 `# Findings`)를 그대로 쓰되, run을 착륙 대신 Goal review 하나로 줄인다.
   - **언제.** `goal-review` Task가 ready(deps 모두 done)이고, 그 Task를 대상으로 한 결과 있는 Goal review run이 없으면, 엔진이 슬롯 밖 run 하나를 연다. `runs.stage='goal_review'`이며 stage CHECK에 더한다. §17.9·p2-goal-branch 4-2와 같은 `runs` 재구성이고, 기존 `land`·`release`는 옛 행 때문에 남긴다. 한 번에 하나다. 착륙 worker(`e.release`)와 다른 필드에 두며, 둘은 `land-removal`까지 함께 있다. 재빌드 교체는 지금 착륙·Maestro·brief·curator worker를 기다리는 것처럼 이 worker도 기다린다 (`rebuild.go:108`, 30분 상한 그대로).
   - **그동안.** 결과가 없는 동안 그 Task는 admission하지 않는다. run이 중단되거나 실패하면(결과 없음) 다음 tick에 다시 연다. 지금 land run의 `release_failed` 재시도와 같다.
   - **Goal review가 시작되면 설계를 고정한다.** 그 Goal의 `goal_review` run이 하나라도 있으면 `goal update`는 design 변경을 거부한다 (`UpdateGoal`의 같은 트랜잭션에서 run 행을 본다). run은 일반 `StartRun`이 아니라 새 store 메서드 `StartGoalReviewRun(goal, task, designHash)`로 연다. 이 메서드는 한 트랜잭션 안에서 지금 card의 design hash가 인자와 같고 `design_published`와도 같을 때(design이 비었으면 비어 있을 때)만 run 행을 넣고, 그 design을 함께 돌려준다. 다르면 넣지 않고 "아직"을 돌려준다(다음 tick). packet은 돌려받은 design으로 만든다. 그래서 확인과 생성 사이에 update가 끼어도 낡은 설계로 리뷰하지 않는다. update가 먼저면 3-2가 새 설계의 main 반영을 기다린 뒤 run을 연다. 그래서 Goal review의 pass·findings·그 수정 merge가 모두 같은 설계를 본다. 설계를 바꿔야 하면 Goal을 닫고 새 Goal로 등록한다.
   - **pass:** 엔진이 그 Task를 바로 done으로 만든다. `merged_commit`은 그때 remote-tracking main head이고, attempt·worktree·merge run은 없다. 이를 위해 graph에 ready → done 사건 `ReviewPassed`(goal-review Task에만), store에 `CompleteReviewedTask(goal, task, commit)`를 더한다. done 뒤 처리(issue 갱신·닫기, 5-3)는 merge로 done이 된 경우와 같은 함수를 부른다.
   - **`changes_requested`:** result에 `{"needs":"fix","findings":[…],"added_task":"goal-review"}`를 적는다. 지금 `release.Result`와 같은 JSON 키를 쓰는 engine 타입이다. 그러면 그 Task가 admission되고, 지금 착륙 fix Task의 경로가 그대로 쓰인다.
     - `taskLand`가 이 run을 찾고(대상 stage만 `goal_review`로), `landTaskInput`이 round 1 RoundMessage에 `# Findings`를 넣고 `a.findings`를 채운다.
     - `Prior` 없는 RoundMessage 처리(`agent/loop.go`)와 `validateSubmit`의 dispositions 강제, `unchangedLandFix`(모두 `rejected`이고 변경 없음 → 그대로 다음 stage)와 `landTaskReview`의 `UnchangedFix`도 그대로 쓴다.
     - **Goal review findings는 그 attempt의 첫 Task review까지 이전 findings다.** 지금 `landTaskInput`은 round 1에서만 findings를 넣고, restart는 Task review run에서만 findings를 복원한다 (`land_tasks.go:203`, `restart_runs.go:158`). 그래서 round 2(gate 수정) 중 재시작하면 첫 Task review가 Goal review findings 없이 열린다 (지금 착륙 fix Task에도 있는 빈틈이다). 바뀐 뒤에는 restart가 attempt 기록을 되짚기 **전에** Goal review findings를 `a.findings`로 넣는다. 그 뒤 verdict가 있는 Task review run을 만나면 그 findings가 대신한다. 중단돼 verdict가 없는 review run은 대신하지 않는다.
     - attempt의 stage 순서(implement → capture → gate → review → merge), restart·이어받기, `max_fix_rounds`, attempt 2 이후는 바꾸지 않는다. attempt 2도 같은 Goal review run의 findings를 받는다 (새 Goal review를 열지 않으므로 attempt 1이 고친 것을 버리지 않는다).
   - deps 중 하나가 closed·blocked로 끝나지 않으면 `goal-review`도 ready가 되지 않는다. Goal은 완료되지 않고, 운영 세션이 다른 Task처럼 처리한다.
3. **packet.** 지금 착륙 Goal review packet(`release/input.go`·`text.go` `Packet`)을 engine으로 옮기고 범위만 바꾼다.
   - `# Goal`: card와 설계 파일 경로 `docs/design/<goal-id>.md`.
   - `# Task merges`: 그 Goal의 done Task마다 `<task> <expected_old>..<new>`(40자 SHA)와 바뀐 파일 목록. 값은 그 Task의 성공한 merge run result의 `expected_old`·`new`에서 읽는다.
     - 2-2-6·2-2a가 ff 병합, restart 병합, 무변경 직행까지 모두 이 둘을 실제 범위로 적는다.
     - 옛 흐름의 merge run(Goal 브랜치 head가 `expected_old`)은 읽지 않는다. 새 흐름에서 등록된 Goal만 이 Task를 갖기 때문이다.
   - `# Files now`: 합집합 파일 목록.
   - **diff 도구에 범위를 준다.** 지금 `diff` 도구는 허가된 `from`과 고정된 `Spec.CandidateCommit` 사이만 본다 (`core/agent/search.go:127–139`, `schema.go:30`). 선택 인자 `to`를 더하고, Goal review run의 Spec에 허가된 범위 목록(`# Task merges`의 쌍)을 넣는다. `from`·`to`는 그 목록의 한 쌍일 때만 받는다. `to`가 없으면 지금과 같다. 리뷰어는 Task별 범위와 지금 main 내용을 이 도구와 읽기 도구로 본다. packet에 diff를 넣지 않는다.
   - 리뷰 기준은 역할 계약 `roles/reviewer/agent.md`의 Goal review 절이다.
     - Task 사이의 어긋남, 설계 대비 빠진 것을 본다.
     - **Goal 목적과 실제 변경이 맞는지** 본다. [feedback-purpose-check-after-review]를 엔진 안으로 가져온다.
     - Task 하나 안의 세부는 이미 Task 리뷰가 봤으므로 다시 지적하지 않는다.
4. **사이에 다른 Goal의 변경이 섞인다.** Goal diff는 연속 범위가 아니므로 Task별 범위로 준다. 그 사이 다른 Goal이 같은 파일을 고쳤으면, 리뷰어는 지금 main과 Task 범위를 둘 다 본다. 그 사이 들어온 변경은 리뷰 대상이 아니다.
5. **교훈.** Goal review run의 findings와 `goal-review` round 1 dispositions는 지금 `landLessonFindings`가 land run에 하던 것과 같이 `L<goal review run>.<index>`로 짝지어진다 (대상 stage만 바꾼다). 그 뒤 round의 review는 보통 쌍이다.

## 5. Goal 상태와 의존

1. **완료.** Goal의 Task가 모두 done이면 완료다. `landing`·`landed` 표시와 `graph.GoalDisplay`의 `landed` 인자는 없앤다. `goals.landed_commit` 컬럼은 남기되(옛 데이터) 더 쓰지 않는다. 그래서 "끝난 Goal은 바꿀 수 없다"는 검사(`goal_update.go:36`의 `UpdateGoal`, `goal_land.go`의 `rejectLandedGoal`을 쓰는 `SetGoalIssue` 등)는 `landed_commit` 대신 Task로 정한다. Task가 모두 done·closed이면 끝난 Goal이다. 옛 Goal은 `landed_commit`이 있어도 같은 결과다. 표시는 `GoalStatus`로 돌아간다. backlog 4c(Goal 브랜치 병합과 main 병합의 표시 구분)는 구분할 것이 없어져 닫는다.
2. **Goal 사이 의존(§17.47)은 Task 단위로 돌아간다.** 다른 Goal의 Task `<goal>/<task>`에 의존하는 Task는 그 Task가 done(= main에 있음)이면 ready다. p2-goal-branch 5-2의 "선행 Goal이 모두 착륙할 때까지 Goal 전체를 막는다"는 없앤다. `graph.Ready`의 `landed` 인자와 `landedReady`(prepare의 선행 착륙 확인)를 지운다.
3. **issue 닫기.** p2-publish-events 1-5의 "main 병합 뒤 `gh issue close`"는 "그 Goal의 마지막 Task가 done이 된 뒤"가 된다. 1-3의 Task 병합 처리(issue 편집·코멘트)와 같은 잠금 안에서, 편집 뒤 Goal의 Task가 모두 done이면 한 번 닫는다 (`Merged into main: <마지막 merged_commit>`). 실패하면 WARN과 알림이고, 다시 시도하지 않는다 (1-5 그대로). 실패 기록은 merge run result가 아니라 Goal을 끝낸 Task의 note `{"issue_close_failed":<n>}`다. `goal-review` pass로 끝나면 merge run이 없기 때문이다. 콘솔 Goal 카드·Telegram 알림은 이 note를 읽는다.

## 6. 재빌드

- 재빌드 판정 head(`judgmentHead`)는 Task base·병합과 같은 `goalHead`다: upstream이 있으면 remote-tracking `<remote>/<project.branch>`, 없으면 `refs/theora/<branch>`다. 판정은 따로 fetch하지 않으며 조회 실패·빈 head인 tick은 판정하지 않는다. upstream 모드에서 로컬 main의 앞섬·갈라짐·뒤처짐은 재빌드에 영향을 주지 않는다 ([rebuild-diverged §§0~2](rebuild-diverged.md)).
- 이제 main은 Task 병합마다 움직인다. 그래서 `core`·`cmd/theora`·`go.mod`·`go.sum`을 바꾼 Task가 병합될 때마다 재빌드한다. 빌드 중에 다시 움직이면 하나로 묶인다.
- p2-rebuild-main의 결정("리뷰를 통과해 main에 들어간 코드로만")에 따라 upstream 모드는 병합·발행된 기준 head를 따른다. 로컬 main에만 있는 직접 commit은 빌드하지 않는다. upstream 없는 로컬 모드가 앞선 사용자 commit을 엔진 ref로 ff 수용하는 동작은 그대로다. 기준 head가 마지막 빌드 시도 revision의 엄격한 조상이면 head마다 한 번 WARN `rebuild skipped: head is not a descendant`를 남기고 건너뛴다. 후손이나 갈라진 head는 diff로 빌드를 판정하며, 갈라진 head의 빌드 시작에는 INFO `rebuild from diverged revision`(head, revision)을 남긴다. 마지막 빌드 시도 revision이 바뀌면 건너뛴 head 기록을 비운다. **여러 Task짜리 엔진 Goal이 자기 중간 상태로 돈다**는 점은 같다 (core/p2 시절과 같다).
- 그래서 설계 규칙 하나를 더한다 (OPERATOR-BRIEF 설계 절): **엔진 동작을 바꾸는 Goal은 Task마다 엔진이 동작하는 상태로 끝나야 한다.** 병합 경로처럼 한 번에 바뀌어야 하는 것은 한 Task에 둔다. 이 Goal 자신은 예외다. 지금 흐름(Goal 브랜치 → 한 번 착륙)으로 구현되므로 착륙 때 한 번에 바뀐다 (8절).

## 7. 없어지는 것

| 무엇 | 위치 | 비고 |
| --- | --- | --- |
| 착륙 worker·land run | `core/release/` 전체 (약 1,580줄), `core/engine/release.go`, scheduler의 `checkRelease`·`collectRelease`·`resetRelease` 호출, `.theora/worktrees/land` | issue 카드(`goalCard`)와 issue 생성은 p2-publish-events가 `cmd/theora/goal_issue.go`로 옮긴 것을 쓴다. `core/release`에 남는 것이 있으면 `core/gitops` 또는 `cmd/theora`로 옮기고 패키지를 지운다 |
| sync·fix Task | `core/engine/land_tasks.go`의 `planTask`·`recordLandTask`·fix 한도, `stages.go`의 착륙 hook(`landTaskInput`의 sync 분기, `enterTaskTree`, `gateOptions`의 착륙 fallback) | `taskLand`·`landTaskInput`의 findings 넣기·`unchangedLandFix`·`landTaskReview`의 `UnchangedFix`는 4-2가 `goal-review`용으로 `goal_review.go`에 남긴다 |
| Goal 브랜치 | `core/engine/goal_branch.go`(생성·push·삭제·Goal 브랜치 design sync), `core/gitops/goal_branch.go`(`GoalBranch`·`CreateGoalBranch`·`CasBranch`·`ResetGoalDesign` 등), `gitops/release.go` `DeleteGoalBranch` | 3절의 design commit 함수는 대상만 바꿔 남긴다 |
| 설정 | `limits.land_gate` | 설정에 남아 있으면 시작 시 설정 오류 exit 2: "land_gate는 task-to-main으로 없어졌다: limits에서 지운다". 운영 세션이 등록 전에 지운다 (8-3) |
| store | `MarkGoalLanded`·`LatestGoalMergedTask`·`CountLandRuns`·`PriorLandRun`·`SetLandCommits`·`RunningReleaseRuns`와 이미 죽은 release 조회 6개, `AddTask` | 컬럼은 `design_published` 하나만 더한다(3-1). `runs.stage`에는 `goal_review`만 더하고(4-2), `land`·`release`는 옛 행 때문에 CHECK에 남긴다. `LatestReleaseRun`을 읽는 표시 3곳은 그 표시와 함께 지운다 |
| 표시 | `cmd/theora/console_landing.go`(repo URL 함수 외), `telegram_landing.go`, `theora status`·Telegram `/status`의 `LANDING` 절, `console/views.js` `goalLandingCard`·`.badge.landing`·`.goal-landing` | Goal 카드는 issue 링크와 Task 진행만 보인다 |
| 문서 | AGENTS.md, OPERATOR-BRIEF, IMPLEMENTER-BRIEF, REVIEW-PROTOCOL, `roles/reviewer/agent.md`, `roles/curator/agent.md`, DESIGN의 해당 문장 | 부록 A |

남는 것은 다음이다: §4.5 touches 배제, 충돌 round, 병합 tree gate, 무변경 직행, publish events(issue), 교훈(`.theora/lessons/`), 재빌드, `gh auth` 시작 검사. Task는 `theora.budget.json`을 바꾸지 않으므로 병합 충돌이 없다 (line-budget).

## 8. 전환

이 Goal은 지금 흐름(Goal 브랜치 → 착륙)으로 구현된다. 착륙하면 엔진이 재빌드되어 새 흐름이 된다. 새 엔진에는 착륙 worker가 없으므로 **그 순간 Goal 브랜치에만 병합되고 main에 없는 Task가 없어야 한다.**

1. **열린 Goal이 먼저 착륙한다.** 이 Goal의 첫 Task에 지금 열린 Goal들의 Task를 Goal 사이 의존으로 건다: `p2-publish-events/issue-on-add`, `budget-merge/budget-auto-merge`, `merged-round-direct/merged-round-direct`, `console-nav-fast/console-nav`. 지금 규칙(p2-goal-branch 5-2)은 선행 Goal이 착륙할 때까지 이 Goal 전체를 막는다. p2-publish-events는 이 Goal의 5-3·7절이 그 코드 위에 서므로 반드시 먼저다.
2. **이 Goal을 등록한 뒤 새 엔진이 돌 때까지 새 Goal을 등록하지 않는다.** 옛 엔진은 `landed_commit`을 적는 순간 의존을 풀고, 재빌드 중에도 admission을 계속한다 (`ready.go:22`, `rebuild.go:208`, `scheduler.go:39`). 그래서 의존을 걸어 두어도 새 엔진이 뜨기 전에 Goal 브랜치를 만들 수 있다. 급한 Goal은 JSON만 `.theora/goals/`에 준비해 두고, 4의 확인 뒤 새 `goal add`로 등록한다 (그러면 `goal-review`도 붙는다).
3. **등록 전 (운영 세션).** 착륙 run은 마지막 Task가 병합된 그 tick에 시작될 수 있다. 그래서 착륙 직전에 할 일을 남기지 않고 등록 전에 끝낸다.
   - `.theora/config/theora.json`에서 `limits.land_gate`를 지운다. 옛 엔진의 기본값은 true이고 지금 값도 true이므로 동작은 같다 (hot-reload, §17.46). 백업 `.bak-pre-task-to-main`을 남긴다.
   - 착륙 뒤 확인: 열린 Goal 중 `goal/<id>`에 main에 없는 commit이 있는 것이 없어야 한다 (`git log main..goal/<id>`). 1·2를 지켰다면 없다. 있으면(규칙을 어긴 등록) 운영 세션이 그 Goal을 닫고 새 흐름에서 다시 등록한다.
4. **착륙 뒤.** 재빌드된 엔진이 새 흐름으로 돈다.
   - 남은 `goal/*` 로컬·remote 브랜치는 운영 세션이 지운다. 착륙한 Goal의 브랜치는 이미 지워졌고, 닫힌 Goal의 것(`land-fix-test-load`, `land-test-stability`, `p2-publish-ahead`)은 이력으로 남길 이유가 없다.
   - 실행 중인 바이너리가 이 Goal의 착륙 commit에서 빌드됐는지 확인한다 (`theora status`의 binary revision). 그 뒤 준비해 둔 Goal을 등록한다.
   - 첫 새 Goal 하나를 지켜본다: 설계 commit, Task 병합 push, `goal-review`, issue 닫기.
5. 옛 Goal의 `landed_commit`·land run·sync/fix Task는 그대로 둔다 (읽는 코드가 없어진다).

## 9. Task (Goal `task-to-main`)

모든 Task에 공통인 규칙:
- 이 파일이 설계 정본이다.
- **Task마다 `go build ./...`와 gate가 통과하는 tree로 끝난다.** API를 지우는 Task는 그 API의 호출자를 같은 Task에서 모두 지우거나 옮긴다.
- 테스트는 실제 gh·GitHub·운영 `.theora/`·provider 네트워크를 쓰지 않는다. 임시 저장소와 bare remote, fake Hosting을 쓴다.
- 지우는 기능의 테스트는 그 기능과 함께 지운다. 새 흐름의 같은 성질을 검사하는 테스트로 바꿀 수 있으면 바꾼다. 테스트 삭제는 §3.5의 금지가 아니라 기능 삭제의 딸린 변경이다 (사용자 결정 2026-10-12).
- **착륙 흐름 테스트는 `main-merge`에서 먼저 지운다 (운영자 승인 2026-10-12, `main-merge` 실행 중).** `main-merge` 뒤에는 새 Goal 브랜치가 생기지 않으므로 착륙 worker·착륙 run·sync/fix Task·Goal 브랜치 경로는 쓰이지 않는 코드가 되고, 그 production은 계획대로 `land-removal`이 지운다. 이 경로만 검사하는 테스트(착륙 run, land gate·land review·review prior, 착륙 sync·fix Task 추가와 한도, 착륙 후보 순서, Goal 브랜치 생성·push·삭제·design reset, `core/release`의 착륙 테스트)가 이 Task의 변경 때문에 깨지면 고치지 않고 지운다. 새 흐름에도 같은 성질이 있는 테스트(Task merge의 push race·이미 들어간 병합·restart·충돌 round·merged-tree gate)는 지우지 않고 새 흐름(main)으로 바꾼다. Task는 `theora.budget.json`을 바꾸지 않으므로 병합 충돌이 없다 (line-budget). 지운 테스트 이름은 submit summary에 적는다. reviewer는 이 목록이 위 범위 안이면 범위 위반으로 보지 않는다. `land-removal`은 남은 착륙 테스트를 production과 함께 지운다.
- §3.1 상한은 줄어드는 쪽이다. 막히면 측정값으로 올린다.
- 모든 Task의 변경 허용 경로에 다음이 포함된다: 그 Task의 테스트 파일, `core/policy/*_test.go`(상한 값만), `theora.budget.json`, DESIGN의 §3.1 기록과 그 Task가 적은 문장.

1. **`main-merge`** (교차 의존 8-1, 약 +180 / −300줄) — 2절, 3절, 5-2.
   - 할 일:
     - `goalHead`·`goalRef`를 main(remote-tracking)으로.
     - merge의 fetch, `merge_validated` note, push-first, 2-2a 이미 들어간 병합(restart 포함), race 재시도, push 오류, `mergedGateDue` 예외 유지.
     - 로컬 main 전진을 engine으로 옮기고 tick마다 재시도. `core/release`의 `advanceLocal`·`localBehind` 호출은 지운다.
     - `main_checkout_dirty` 질문과 `merge_answer.go` 삭제.
     - design commit을 main으로(Goal별 실패), design 없이는 admission하지 않는 조건.
     - Maestro 두 진입점이 remote-tracking main을 쓰게 한다.
     - engine의 Goal 브랜치 생성·push·design reset 삭제. `core/gitops`의 Goal 브랜치 함수(`GoalBranch`·`CasBranch`·`DeleteGoalBranch` 등)는 아직 착륙 worker가 쓰므로 지우지 않는다 (`land-removal`이 지운다).
     - `graph.Ready` Task 단위 교차 의존, `landedReady` 삭제.
   - 이 Task가 Goal 브랜치에 병합돼도 착륙 worker는 남는다. 새 Goal 브랜치가 생기지 않으므로 후보가 없다. 실제 엔진은 이 Goal이 착륙할 때까지 바뀌지 않는다 (재빌드 판정은 로컬 main).
   - 완료 조건 테스트:
     - `TestE2ETaskMergesIntoMain`: 두 Goal의 Task가 각자 main에 병합되고 remote main이 그 commit이다. `goal/*` ref는 없다.
     - `TestE2EMergeRetriesWhenRemoteMainMoved`: gate 중 bare remote main을 밖에서 전진시키면 non-ff 거부 뒤 다시 병합·gate하고 성공한다. 네 번 거부면 `merge_raced`다.
     - `TestE2EMergePushAckLost`: push는 받아들여졌지만 응답 전에 실패를 넣는다. 같은 run의 재시도와 엔진 재시작 뒤 restart merge가 모두 다시 병합하지 않는다. result는 `merge_validated`의 `H..N`, done은 한 번, worktree 정리는 done 뒤다.
     - `TestE2EMergeAckLostOnLastTry`: 네 번째 push가 받아들여지고 응답을 잃으면 마지막 fetch로 성공(`H..N`, 성공한 merge run)이다. 그 fetch도 실패하면 merge run은 `interrupted`(`publication_unknown`)이고 attempt·상태는 그대로다. 다음 restart merge가 `H..N`으로 done을 적고 성공한 merge run result에 그 범위가 남는다. 중간 재시도의 fetch 실패와 restart fetch의 반복 실패도 `interrupted`로 남는다. remote에 `N`이 없다고 확인되면 `merge_raced`다.
     - `TestE2EMergeResultWriteFailure`: push 성공 뒤 merge run result 쓰기가 실패하면 done이 아니고, 재진입이 `H..N` result와 함께 done을 적는다.
     - `TestE2ECleanupAfterDone`: 정리 전에 멈춘 뒤 재시작하면 merge 판정으로 done이 된다 (worktree 없음으로 거부되지 않는다).
     - `TestE2EUnchangedCandidateAlreadyInMain`: 무변경 후보를 capture한 뒤 main이 앞으로 가면 병합·push 없이 `H..H`로 done이다.
     - `TestE2ELocalMainAdvancedAfterPush`: 주 checkout이 dirty면 WARN이고 Task는 done이다. 깨끗해지면 다음 tick에 전진한다.
     - `TestE2EDesignCommittedOnRegistration`: 첫 Task 시작 전에 main에 `Design <id>` commit이 있고 `design_published`가 채워진다. design이 없으면 commit도 없다. `goal update`면 새 commit이 생기고, 마지막 Task가 끝나기 직전에 받아들인 update도 Goal이 끝난 뒤 main에 들어간다. A → B → A update는 파일을 A로 다시 쓴다. Task가 설계 파일을 고친 변경은 되돌리지 않는다. push 응답을 잃은 뒤 Task가 그 파일을 고쳐도 다음 tick은 `Design-Hash` commit을 찾아 기록만 한다. design을 비우면 admission이 막히지 않는다.
     - `TestGoalDesignPublishedColumnBackfill`: 옛 DB에 컬럼을 더하면 끝난 Goal은 hash가 채워지고 열린 Goal은 비어 있다.
     - `TestE2EDesignPublishFailureIsPerGoal`: 한 Goal의 design push가 계속 실패해도 엔진은 멈추지 않고, design 없는 다른 Goal의 Task는 시작한다.
     - `TestMaestroReadsRemoteMain`: 로컬 전진이 막혀도 Maestro worktree에 설계 파일이 있다.
     - `TestReadyCrossGoalPerTask`: 선행 Task가 done이면 ready이고, 같은 Goal의 다른 Task는 막지 않는다.
     - 기존 `TestMergedGateUnchangedRoundGoesToMerge`가 그대로 통과한다.
   - 변경 허용 경로:
     - `core/engine/`: `attempt.go`(정리 순서·`FinishRun` 실패), `goal_branch.go`, `merge.go`, `merge_answer.go`(삭제), `merge_gate.go`, `merge_continue.go`, `head_sync.go`, `capture_sync.go`, `inherit*.go`, `restart*.go`, `stages.go`, `scheduler.go`, `reset.go`(`designSynced` 삭제), `maestro.go`, `maestro_once.go`, `types.go`, 새 `main_merge.go`
     - `core/gitops/`: `integration.go`, `push.go`, `repo.go`(remote-tracking head 읽기), `goal_branch.go`(design commit 대상만)
     - `core/graph/ready.go`
     - `core/store/`: `schema.sql`, `seq.go`(컬럼 추가·채우기), `tasks.go`(`goalColumns`·scan), 새 `goal_design.go`
     - `core/graph/model.go`(`Goal.DesignPublished` 필드만), DESIGN §5 schema 블록(`store_test.go`가 비교한다)
     - `core/release/runner.go`·`run.go`(로컬 전진 호출 삭제만)
     - `core/engine/fixture_test.go`
     - DESIGN §4.3-1·§4.3-6, §9, §16.7-1, §17.47의 문장

2. **`goal-review`** (deps `main-merge`, 약 +300 / −50줄) — 4절.
   - 할 일:
     - `store.AddGoal`의 Task 덧붙이기(`graph.WithGoalReview`, Task 2개 이상, `goal-review` 없을 때).
     - `runs.stage` `goal_review`(runs 재구성), Goal review worker(지금 착륙 worker와 다른 필드. 둘은 `land-removal`까지 함께 있다).
     - pass → `ReviewPassed`(ready → done)와 `CompleteReviewedTask`, done 뒤 처리 호출.
     - `changes_requested` → result와 `taskLand`의 대상 stage.
     - Goal review packet을 engine으로 옮기고 Task별 범위로. `diff` 도구의 `to`와 허가된 범위.
     - 역할 계약의 Goal review 절. 교훈 source stage.
   - 완료 조건 테스트:
     - `TestMaestroAddGoalAppendsGoalReview`: Maestro가 등록한 Task 2개짜리 Goal에도 `goal-review`가 붙는다.
     - `TestGoalAddAppendsGoalReview`: Task 1개면 없다. 이미 `goal-review`가 있으면 더하지 않는다. touches·allowed는 합집합이다. Task 둘이 각 26개 파일이면 둘 다 같은 깊이로 묶여 `ParseGoalSpec`을 통과한다. allowed 합집합이 100개를 넘을 때도 같다.
     - `TestMaestroGoalJSONRoundTripWithGoalReview`: `maestroGoal`의 JSON을 그대로 `UpdateGoal`에 넣으면 성공하고 Task·의존은 그대로다.
     - `TestE2EGoalReviewPassCompletesTask`: attempt·worktree 없이 done이 되고 done 뒤 처리가 불린다. `goal_review` run이 생긴 뒤의 design 변경 `goal update`는 거부된다.
     - `TestE2EGoalReviewRunRetriedWhenInterrupted`: 결과 없이 끝난 run 뒤 Task는 admission되지 않고, 다음 tick에 다시 열린다.
     - `TestE2EGoalReviewFindingsFixedInRounds`: round 1에 `# Findings`, dispositions가 필수다. gate·review·merge 뒤 main에 들어간다. attempt 2도 같은 findings를 받는다.
     - `TestGoalReviewPacketListsTaskRanges`: 두 Task 병합 사이에 다른 Goal이 같은 파일을 병합해도 Task별 `expected_old..new`가 나온다.
     - `TestGoalUpdateRejectsDesignAfterGoalReviewStarts`: `goal_review` run이 있으면 design 변경을 거부하고, 다른 필드 변경은 지금 규칙대로다. 대상 확인 뒤 run 생성 전에 update가 들어오면 `StartGoalReviewRun`이 넣지 않는다.
     - `TestRebuildWaitsForGoalReview`: 빌드가 끝나도 Goal review run이 도는 동안은 교체를 기다린다 (지금의 30분 대기 상한 그대로). 상태 표시에 그 run이 보인다.
     - `TestE2EGoalReviewFindingsSurviveRestart`: Goal review findings → round 1 → gate 실패 → round 2 중 재시작, 그리고 round 2의 첫 Task review 도중 재시작 → 두 경우 모두 다시 연 Task review의 이전 findings에 Goal review findings가 있다.
     - `TestDiffToolRangeAuthorized`: 허가된 쌍만 받고, 그 밖의 `to`는 거부한다. `to` 없이는 지금과 같다.
     - `TestE2EGoalReviewLessonPairs`
   - 변경 허용 경로:
     - `core/graph/`(사건 `ReviewPassed`가 있는 전이 파일)
     - `core/store/`: `schema.sql`, `runs_rebuild.go`, `runs.go`, `tasks.go`, `goal_update.go`(설계 고정), 새 `goal_review.go`
     - `core/store/`의 `AddGoal`이 있는 파일, `core/graph/`(`WithGoalReview`)
     - `core/engine/goal_issue.go`(done 뒤 처리가 `ReviewPassed`도 받도록)
     - `core/engine/`: `scheduler.go`, `rebuild.go`(교체 대기에 Goal review worker), `provider.go`(`goal_review` stage를 reviewer 인증·fallback에), `restart_runs.go`(findings 복원), `land_tasks.go`, 새 `goal_review.go`, `lessons_pairs.go`, `types.go`, `maestro_packet.go`(필요하면)
     - `core/release/input.go`·`text.go`(이전에 필요한 export만)
     - `core/agent/`: `search.go`, `schema.go`, `types.go`, `packet.go`
     - `roles/reviewer/agent.md`
     - DESIGN §5 schema 블록, §10(goal add가 덧붙이는 Task)

3. **`land-removal`** (deps `goal-review`, 약 −2,800줄) — 5-1, 5-3, 7절 전체의 코드.
   - 할 일:
     - `core/release` 패키지 삭제. 남는 함수는 이전한다.
     - engine release adapter·착륙 worker·scheduler 호출 삭제. `land_tasks.go`에서 4-2가 쓰는 부분은 `goal_review.go`로 옮기고 나머지는 지운다.
     - `core/gitops`의 Goal 브랜치 함수, PR 이후 남은 착륙용 Hosting 메서드 삭제.
     - `limits.land_gate` 설정 오류, store 함수 삭제.
     - `GoalDisplay`와 그 호출자 전부(콘솔 API·snapshot·`console_landing.go`·`theora status`·Telegram `/status`·착륙 알림·`views.js` 착륙 카드·briefer)를 같은 Task에서 지운다.
     - issue 닫기를 마지막 Task done 뒤로 (5-3).
   - 완료 조건 테스트:
     - `TestConfigRejectsLandGate`
     - `TestGoalUpdateRejectsCompletedGoal`: `landed_commit` 없이 Task가 모두 done인 Goal의 design·card 변경을 거부한다.
     - `TestE2EIssueClosedWhenLastTaskDone`: merge로 끝나도, `goal-review` pass로 끝나도 닫힌다. 실패하면 `issue_close_failed` note와 알림이다.
     - `TestE2ENoLandRunOrSyncTask`: 두 Goal이 같은 파일을 고쳐 충돌해도 Task 추가가 없고, 충돌 round로 끝난다.
     - `TestStatusHasNoLandingSection`
     - `TestSnapshotGoalWithoutLanding`
     - `TestTelegramNoLandingNotice`
   - 콘솔 화면 확인은 Goal 뒤에 운영 세션이 한다.
   - 변경 허용 경로:
     - `core/release/`(삭제)
     - `core/engine/`: `release.go`, `land_tasks.go`, `goal_review.go`, `scheduler.go`, `reset.go`, `rebuild.go`(release worker 대기 조건만), `types.go`, `stages.go`, `curator.go`, `lessons_pairs.go`
     - `core/gitops/`: `goal_branch.go`, `hosting.go`, `release.go`, `maestro.go`(`land` 이름)
     - `core/config/config.go`
     - `core/store/`: `release.go`, `goal_land.go`, `goal_publish.go`, `goal_update.go`
     - `core/engine/goal_issue.go`(마지막 Task 뒤 issue 닫기, `issue_close_failed` note)
     - `core/graph/model.go`
     - `core/briefer/`
     - `cmd/theora/`(console·status·telegram·run 파일과 `console/`)
     - DESIGN §4.4, §11

4. **`docs`** (deps `land-removal`, 문서만) — 부록 A, 6절의 설계 규칙.
   - 할 일:
     - 부록 A의 문장.
     - DESIGN §17.48과 `docs/design/p2-goal-branch.md` 머리에 "task-to-main으로 대체(2·4·5절)" 한 줄.
     - OPERATOR-BRIEF에 6절의 엔진 Goal 규칙과, `goal add`가 `goal-review`를 자동으로 덧붙인다는 것(4-1. update JSON에는 저장된 그대로 넣는다).
   - 완료 조건: gate exit 0.
   - 변경 허용 경로:
     - `AGENTS.md`
     - `docs/core/`(OPERATOR-BRIEF, IMPLEMENTER-BRIEF, REVIEW-PROTOCOL, `design/` 아래 부록 A의 파일)
     - `docs/core/DESIGN.md`(색인 행)
     - `docs/design/p2-goal-branch.md`(머리 한 줄)
     - `roles/curator/agent.md`
     - `roles/reviewer/agent.md`(소개·Sync Task review·Goal landing review 부분을 4절의 Goal review 계약과 맞추는 문서 변경만. 운영자 승인 2026-10-12, docs needs_input)

의존 순서: (8-1의 교차 의존) → `main-merge` → `goal-review` → `land-removal` → `docs`. 같은 파일(`scheduler.go`·`types.go`·`land_tasks.go`)을 차례로 고치므로 병렬로 두지 않는다.

## 10. 기대와 측정

- **기대.**
  - Task당 gate가 3회에서 2회로 준다.
  - sync·fix Task가 0이 된다.
  - Task가 done이 된 순간 main에 있다.
  - Goal 리뷰는 Goal당 review 1회다. 지적이 있으면 그 Task의 round가 고친다.
- **전환 직후 (운영 세션, 사용자 2026-10-12).** 엔진이 쉬는 동안 G-111 lean-gate-tests의 방법(git shim, `.theora/evidence/gate-tests-20261011/`)으로 `go test ./core/engine`의 git 프로세스 수와 gate 시간을 다시 잰다. 착륙·Goal 브랜치 테스트가 빠진 뒤의 값이다. 값은 lean-gate-tests 설계 5절과 이 절에 적는다. gate cap·test-git-diet 판단은 그 뒤에 한다.
- **측정 (운영 세션, 새 흐름으로 Goal 5개가 끝난 뒤).** events로 센다.
  - Task당 gate 수와 gate 시간 합.
  - 병합 race(`merge_raced`, non-ff 재시도) 수.
  - 충돌 round 수와 파일.
  - `goal-review`의 pass 비율과 지적 수.
  - 재빌드 횟수.
  - 결과는 이 절에 적는다.

## 11. 열린 질문

- 사람이 GitHub에서 main에 병합하는 것(엔진 밖)은 2-2의 non-ff 거부와 fetch로 흡수된다. 그 변경은 어떤 gate도 거치지 않는다. 막을지는 정하지 않았다 (지금과 같다).
- 재빌드가 Task마다 일어나는 빈도가 문제가 되면(재빌드 대기 중 Task admission 정지), "Goal의 Task가 모두 done일 때만 재빌드" 같은 규칙을 측정 뒤 따로 설계한다.

## 부록 A. 고칠 문장

| 파일 | 위치 |
| --- | --- |
| `AGENTS.md` | 4행(설계 파일이 Goal 브랜치 commit), 5행(`goal/<goal-id>` → main), 6행(Task base, 착륙 worker의 main push 예외 → "엔진의 Task 병합·설계 commit이 non-force push하는 경우") |
| `docs/core/OPERATOR-BRIEF.md` | 3, 4, 26, 28, 57, 64–66, 70행 (흐름, 착륙 단계, LANDING) |
| `docs/core/IMPLEMENTER-BRIEF.md` | 9, 13, 18행 |
| `docs/core/REVIEW-PROTOCOL.md` | 4, 11–13(리뷰 종류 표: 착륙 Goal review → `goal-review` Task), 34, 49, 64, 88, 94, 112–138 |
| `roles/reviewer/agent.md` | 3, 19, 21–25 |
| `roles/curator/agent.md` | 11 (`L<land run>`) |
| `docs/core/design/` | 03-budgets 56; 04-execution 48·56·58·62·87; 05-storage 12; 06-gate 5; 09-git 6·12; 11-config 8·37; 16-phase2-first 7·153; 17-10-rebuild 3·15; 17-11-console 22·141·142·148·157; 17-22-worktree-continue 26·55; 17-32-conflict-round 13; 17-35-lessons 28·62; 17-47-cross-goal-deps 5; 17-48-goal-branch 머리 |
| 하드코딩 `"goal/"` | engine `goal_branch.go:152,228,241`, `release.go:77`; release 전체(삭제); gitops `release.go:20`; cmd `telegram_landing.go:36`(삭제) |
