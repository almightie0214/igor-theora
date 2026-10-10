# Goal 브랜치와 main 착륙 (p2-goal-branch)

이 파일이 이 Goal의 설계 정본이다. DESIGN.md는 §17.48에 이 파일을 가리키는 한 줄만 둔다. 앞으로 Goal의 설계는 DESIGN.md의 새 절이 아니라 Goal별 파일(`docs/design/<goal-id>.md`)에 쓴다 (6절).

## 0. 관측 (2026-10-10)

**release fix가 통합 브랜치 전체를 멈췄다.** release run 1744(PR #559, head `e42a6158`)의 gate가 `TestRebuildPendingRebuildsOnNewHead`의 `provider signal timeout`으로 실패했다. 같은 commit이 3분 전 Task merge gate(run 1741)는 통과했다. 원인은 flake가 아니라 #559가 만든 경합이었다: `e.repo`가 `Deps.Git`을 다시 쓰면서 두 prepare가 `git worktree add`를 동시에 실행하고, 한쪽이 다른 쪽의 반쯤 쓴 `commondir`을 읽어 exit 128로 끝난다. release가 등록한 fix Goal `fix-559-1`의 Task는 DESIGN §17.9-6에 따라 `touches`가 없어 §4.5의 "혼자만 실행"이 됐다. 그래서 08:02Z부터 G-71 `briefer-package`(08:09 ready)와 G-72 `cross-goal-deps`(09:29 ready)가 슬롯 4개 중 셋이 비어 있는데도 시작하지 못했다. 같은 모양의 정지가 fix-511-1(1시간 52분), fix-520-1·2, fix-533-1에서도 있었다.

**release는 모두가 끝나야 시작한다.** §17.9 (a)는 모든 Goal이 done·closed일 때만 참이다 (`core/release/runner.go` `observeReleaseGoals`). §17.47 이후 Goal을 앞 Goal이 끝나기 전에 등록하므로, 열린 Goal이 늘 있으면 release가 시작되지 않는다. 시작하면 그 사이 쌓인 모든 Goal을 한 번에 리뷰하고, 거기서 나온 fix가 다시 통합 브랜치에 섞여 다음 release의 범위를 넓힌다.

**main이 ff가 아닌 것은 원인이 아니다.** main에만 있는 commit 18개는 모두 내용 없는 병합 commit이고, main tree는 마지막 release head의 tree와 같다 (`git diff origin/main 8880dd9c^2` 비어 있음). `gh pr merge --merge`는 검증한 tree를 그대로 올린다. 다만 `--match-head-commit`은 PR head만 확인하므로, 마지막 확인 뒤 main이 움직이면 검증하지 않은 tree를 병합할 수 있다 (1차 리뷰 지적 1, [gh pr merge](https://cli.github.com/manual/gh_pr_merge)). 그래서 착륙은 PR 병합이 아니라 ff push로 한다 (4-3).

**결정 (사용자, 2026-10-10).** 통합 브랜치(core/p2)와 release를 없애고 Goal마다 main에서 갈라진 브랜치에서 작업한 뒤, 한 번에 하나씩 main에 착륙시킨다. PR은 Goal 하나에 하나다. 설계는 Goal별 파일에 쓰고, Goal 카드의 정본은 로컬(store)이며 GitHub issue는 백업 사본이다. main 병합은 엔진의 non-force push(ff)로 하며 AGENTS.md의 "main 직접 push 금지"는 이 경로만 예외로 바꾼다. 재빌드는 main이 움직일 때만 한다 (선행 Goal `p2-rebuild-main`, docs/design/p2-rebuild-main.md).

## 1. 흐름

```
Goal 등록 ──▶ Goal 브랜치 goal/<goal> = main head (+ 설계 파일 commit)
               │  publish: push, GitHub issue(사본), draft PR goal/<goal> → main
               ▼
Task: worktree theora/<goal>/<task>/a<n> ← goal/<goal> head
      implement → capture → gate → Task review → merge into goal/<goal> → push
               ▼ (Goal의 Task가 모두 done)
land (한 번에 하나): main을 goal/<goal>에 동기화 → gate → Goal review(필요할 때)
      ├ 통과: Goal head를 main으로 ff push(PR은 GitHub가 merged로 표시), 브랜치 삭제, Goal landed
      ├ 동기화 충돌: 같은 Goal에 sync Task 추가 → 해소 → 다시 land
      └ gate 실패·changes_requested: 같은 Goal에 fix Task 추가 → 다시 land
```

다른 Goal은 이 모든 동안 자기 브랜치에서 계속 진행한다. 한 Goal의 fix·충돌 해소는 그 Goal 안의 Task이며 다른 Goal의 Task와 슬롯·touches만 공유한다.

## 2. Goal 브랜치

1. **이름.** `goal/<goal-id>` (상수). Task 브랜치 `theora/<goal>/<task>/a<n>`과 ref 경로가 겹치지 않아야 한다 (`theora/<goal>`을 쓰면 `theora/<goal>/…`과 파일·디렉터리가 충돌한다).
2. **만드는 시점.** 그 Goal의 Task가 처음 prepare될 때, 브랜치가 없으면 엔진이 `main`(설정 `project.branch`, 3항)의 현재 head에서 만든다. Goal의 `design`이 비어 있지 않으면 `docs/design/<goal-id>.md`에 그 내용을 쓴 commit 하나를 브랜치의 첫 commit으로 만든다 (integration worktree에서, merge mutex 안. 메시지 `Design <goal-id>`).
3. **설정.** `project.branch`는 착륙 대상(main)이다. `project.release_branch`는 없어진다 (설정에 있으면 시작 시 설정 오류 exit 2: "release_branch는 Goal 착륙(p2-goal-branch)으로 대체됐다: project.branch를 main으로 바꾸고 release_branch를 지운다". 전환 때 운영 세션이 이 안내대로 고친다, 9절). 시작 시 검사는 지금 release의 것을 그대로 옮긴다: `project.branch`에 upstream이 있어야 하고 `gh auth status`가 exit 0이어야 한다 (exit 2).
4. **Task가 쓰는 브랜치.** 지금 Task 경로가 `e.deps.Branch`를 읽는 곳(prepare의 base, capture·재개의 head sync §17.32-2, 충돌 round §17.32-1, 병합 6-1~6-4, 병합 tree gate §17.22, 이어받기 §17.22-4)은 모두 그 Task의 Goal 브랜치를 쓴다. 병합 6-3의 "사용자 주 checkout" 판정은 Goal 브랜치에는 해당이 없다 (체크아웃돼 있지 않으므로 늘 `update-ref` CAS). integration worktree는 지금처럼 하나이며 전역 merge mutex가 직렬화한다.
5. **push.** Task 병합 뒤 §16.7-1의 push는 `goal/<goal>`을 `project.branch`의 upstream remote로 push한다 (`git push -u <remote> goal/<goal>`. 실패는 지금처럼 WARN).
6. **Task의 base는 Goal 브랜치다 (main이 아니다).** 같은 Goal의 Task 의존(t2가 t1의 결과를 쓴다)이 성립하려면 앞 Task의 병합 결과가 있는 곳에서 갈라져야 한다. Goal 브랜치를 main에 맞추는 것은 착륙(4절) 때만 한다. Task 실행 중에는 main을 따라가지 않는다 (Task는 Goal 브랜치의 head sync만 한다). 오래 걸린 Goal의 충돌은 착륙의 sync Task가 한 번에 푼다.
7. **삭제.** 착륙이 끝나면 remote 브랜치는 `git push <remote> --delete goal/<goal>`로, 로컬 `goal/<goal>`은 `git branch -D`로 지운다 (둘 다 착륙 commit이 main의 조상인지 확인한 뒤. 실패는 WARN).

## 3. Goal 카드: 설계·issue·PR

1. **등록 형식.** Goal JSON에 선택 필드 `design`(문자열, Markdown, 최대 256 KiB)을 더한다. `goals`에 컬럼 `design TEXT NOT NULL DEFAULT ''`, `issue INTEGER NOT NULL DEFAULT 0`, `pr INTEGER NOT NULL DEFAULT 0`, `landed_commit TEXT NOT NULL DEFAULT ''`를 `ALTER TABLE ADD COLUMN`으로 더한다 (§5의 summary 컬럼과 같은 방식. 테이블 수는 그대로). `goal update`는 `design`을 바꿀 수 있고(Goal 브랜치가 이미 있으면 다음 Task 병합과 별개로 바뀐 설계 파일 commit을 Goal 브랜치에 하나 더 만든다), 착륙한 Goal의 변경은 거부한다.
2. **정본은 로컬이다.** store의 Goal(제목·summary·spec·Task·design)이 정본이다. 설계 파일은 Goal 브랜치를 통해 구현과 같은 PR로 main에 들어간다.
3. **publish (네트워크, 착륙 worker 안).** Goal 브랜치가 있고 `pr == 0`인 Goal마다 한 번: (a) `goal/<goal>` push, (b) issue가 0이면 `gh issue create --title <Goal title> --body-file <카드>`(카드 = summary, spec, Task 목록, design. 사본임을 첫 줄에 적는다), (c) `gh pr create --draft --base <project.branch> --head goal/<goal>`(본문에 `Closes #<issue>`와 Goal 카드 요약). 번호를 `goals.issue`·`goals.pr`에 적는다. 실패는 WARN이고 Task 진행을 막지 않는다 (다음 조건에서 다시 한다). 예약 Goal(`theora-` 접두. curator의 `theora-lessons-*` 포함)은 issue를 만들지 않는다.
4. **PR 코멘트.** Task review의 결과(판정·findings 요약)는 그 Goal PR에 코멘트로 남긴다 (착륙 worker가 다음 publish 때 모아서. 실패는 WARN).

## 4. 착륙 (land run, release run을 대체한다)

1. **worker.** 지금 release처럼 슬롯 밖 goroutine 하나다(`e.release` 자리를 쓴다). 한 번에 하나라 이것이 **main 착륙 잠금**이다. publish(3-3)와 착륙을 같은 worker가 처리한다. tick의 시작 조건: publish할 Goal이 있거나, `goal/<goal>` 브랜치가 있고 Task가 모두 done이며 `landed_commit`이 빈 Goal이 있다. 착륙 후보가 여럿이면 마지막 Task가 done이 된 시각이 이른 Goal부터 한다.
2. **run.** `runs.stage='land'`(stage CHECK에 `land`·`curate`를 더하는 재구성. §17.9의 방식 그대로이며, 기존 행이 있으므로 `release`는 목록에 남긴다), 대상 Task는 그 Goal에서 가장 최근에 병합된 Task다. result는 `{"goal","pr","main","head","synced","gate","verdict","findings","added_task","merged_commit"}`. git·gh 실패는 §4.4의 `release_failed`를 그대로 쓴다 (enum을 늘리지 않는다. 다음 조건에서 다시 한다). 착륙 worktree `.theora/worktrees/land`는 지금 `release` worktree와 같은 detached worktree 규칙(`core/gitops/maestro.go`의 허용 이름)에 `land`를 더해 만든다.
3. **절차.**
   - **0 sync.** `git fetch <remote> <project.branch>`. `<remote>/<branch>`가 Goal head의 조상이면 그대로 간다. 아니면 integration worktree에서 Goal head를 checkout하고 `git merge --no-ff --no-edit <remote>/<branch>`. 깨끗하면 그 병합 commit으로 `goal/<goal>`을 CAS 갱신하고 push한다 (`synced: true`). 충돌이면 abort하고 **sync Task**를 더한다 (5항) — run 끝.
   - **1 gate.** Goal head(동기화된 tree)를 착륙 worktree(`.theora/worktrees/land`)에서 `theora.gate.json`으로 실행한다. 동기화했든 안 했든 매번 한다 (텍스트 충돌 없는 의미 충돌은 gate만 잡는다). 실패면 **fix Task**를 더한다 — run 끝.
   - **2 Goal review.** 이 Goal에서 마지막으로 `pass`를 받은 land run 뒤에 병합된 Task 중 sync Task가 아닌 것이 있으면 연다. 없으면(첫 착륙의 재시도에서 바뀐 것이 sync 병합·sync Task뿐) 건너뛴다. 범위는 `merge-base(<remote>/<branch>, head)..head` 전체이고, 이전 land run의 findings·fix Task의 dispositions를 `# Prior findings`로 넣는다 (지금 release review packet과 같다. `# Goals` 대신 이 Goal의 카드). `changes_requested`면 **fix Task**를 더한다 — run 끝.
   - **3 착륙 (ff push).** PR이 draft면 ready로 바꾼다. Goal head를 `git push -- <remote> <head>:refs/heads/<project.branch>`로 **force 없이** push한다 (`PushCommit`, §17.27-2). git 서버는 head가 지금 remote main의 자손일 때만 받으므로, 0에서 맞춘 main 뒤에 누가 main을 움직였으면 non-fast-forward로 거부된다 — 엔진 밖의 병합까지 포함한 경합을 서버가 막는다. 거부되면 0으로 돌아간다 (같은 run 안에서 최대 3회, 넘으면 run을 끝내고 다음 tick에 다시 후보가 된다). 받아들여지면 main == 검증한 head이며, GitHub는 PR head가 base에 들어왔으므로 PR을 merged로 표시한다 (`gh pr view <pr> --json state`로 확인, 아니면 WARN). 그 뒤 `goals.landed_commit` = head, 로컬 `project.branch`를 head로 전진(§4.3-6-3의 주 checkout ff-only·CAS 규칙. 실패는 WARN이고 다음 착륙 전에 다시 한다), 2-7의 브랜치 삭제, PR에 결과 코멘트.
4. **fix Task.** 같은 Goal에 Task `fix-<n>`(n은 그 Goal의 fix Task가 없는 가장 작은 양수)을 더한다. spec은 지금 release fix Goal의 Task spec(번호 붙인 findings 또는 gate 출력 발췌)과 같다. Goal review findings에서 온 fix Task는 round 1의 RoundMessage에도 그 findings를 `# Findings`(같은 번호)로 넣는다. 그러면 `validateSubmit`이 round 1부터 findings마다 `fixed`·`rejected` disposition을 강제하고, 7-1의 교훈 쌍이 `L<land run>.<index>`로 생긴다. Task가 그 land run을 찾는 길은 land run result의 `added_task`다. gate 실패에서 온 fix Task는 findings가 없으므로 round 1 dispositions가 `[]`다. `touches`는 findings의 파일 목록, gate 실패면 `merge-base..head`에서 바뀐 파일 목록(50개를 넘으면 상위 디렉터리로 묶어 50개 안). `deps`는 없다. 한 Goal의 fix Task가 이미 3개면 더하지 않고 result에 `fix_limit`, Maestro 받은편지함에 올린다 (§17.5. 사람 몫).
5. **sync Task.** 같은 Goal에 Task `sync-<n>`을 더한다. spec은 "Goal 브랜치에 main(`<12자>`)을 병합한다. 충돌 파일: …, 그 사이 main에 들어온 commit: …(50줄까지)". `touches`는 충돌 파일. prepare는 Goal head에서 worktree를 만든 뒤 첫 요청 전에 `git merge --no-ff --no-edit <main commit>`을 실행해 표식을 남긴다 (§17.32-1의 2항과 같은 자리와 규칙. capture는 §17.32-1의 4항대로 `MERGE_HEAD`가 있으면 병합 commit을 만들고 표식을 검사한다). Task review packet의 diff는 병합 commit의 combined diff(`git show --cc <candidate>`: 두 부모 모두와 다른 hunk만, 즉 충돌 해소)와 충돌 파일 목록이고, "이 Task는 main 동기화 충돌 해소다. Goal의 다른 변경은 이미 리뷰됐다" 한 줄을 넣는다 (`<main>..candidate`는 Goal의 변경 전체를 포함하므로 쓰지 않는다). 해소의 의미 검증은 그 Task의 gate가 한다. 병합되면 Goal의 Task가 다시 모두 done이 되어 착륙 후보가 된다.
6. **Task 추가.** Goal에 Task를 더하는 store 메서드 `AddTask(ctx, goal, task)`를 새로 둔다 (한 트랜잭션. 착륙한 Goal에는 거부. 상태는 `ready`). `goal update`가 Task 추가를 거부하는 규칙(§16.7-3)은 사람·Maestro에게는 그대로다.

## 5. Goal 상태와 의존

1. **landed.** Goal 표시 상태에 `landed`를 더한다: Task가 모두 done이고 `landed_commit`이 있으면 landed, Task가 모두 done이고 없으면 `landing`(착륙 대기·진행), 그 밖은 지금과 같다. `theora status`의 Goal 줄과 콘솔 Goal 카드가 이 값을 쓴다.
2. **Goal 사이 의존(§17.47).** 다른 Goal의 Task에 의존하는 Task가 하나라도 있는 Goal은, 그 선행 Goal들이 **모두 landed가 될 때까지 Task를 하나도 ready로 만들지 않는다** (사용자 결정 2026-10-10: 다른 Goal의 코드에 의존하면 그 Goal이 main에 들어갈 때까지 움직이지 않는다). 그래서 그 Goal의 브랜치는 선행 코드가 들어간 main에서 갈라진다. 이미 브랜치를 만든 Goal의 Task가 나중에 착륙한 Goal의 코드를 못 보는 경우가 생기지 않는다 (1차 리뷰 지적 2). `graph.Ready`는 Goal별 landed 여부를 인자로 받고(순수 함수 유지), Goal 안 의존은 지금과 같다.

## 6. 설계 파일

1. 새 Goal의 설계는 `docs/design/<goal-id>.md` 하나에 쓴다. DESIGN.md에 새 절을 만들지 않는다. 기존 DESIGN.md §0~§17은 그대로 정본이며, 설계 파일이 DESIGN.md의 규칙을 바꾸면 같은 Goal에서 DESIGN.md의 해당 문장을 고친다 (절 번호를 새로 잡지 않는다).
2. 설계는 설계 담당자(지금은 운영 세션)가 사용자와 정해 쓰고, 리뷰한 뒤 사용자의 승인으로 Goal 카드(`design` 포함)로 등록한다. 설계 PR을 따로 두지 않는다. 대화로 설계하는 Theora 채팅창은 이 Goal의 범위 밖이다 (후속 설계).
3. Task spec과 role 계약의 "읽을 DESIGN 절"은 Goal에 설계 파일이 있으면 그 파일을 먼저 가리킨다 (packet의 Goal spec 뒤에 `Design: docs/design/<goal-id>.md` 한 줄).

## 7. 교훈은 프로젝트 로컬에 둔다 (§17.35-1·§17.35-4를 바꾼다)

**관측.** 지금 교훈 갱신은 Goal이 끝날 때마다 curator Goal(`theora-lessons-<run>-<n>`)을 만들고, 그 Goal이 implement → 전체 gate → review → merge → release를 탄다. 2026-10-10 하루에 5개(실행 합 43분, 입력 약 99만 토큰), main PR 셋(#552·#554·#555)이 교훈만 담았다. 이 Goal의 모델에 그대로 얹으면 갱신마다 Goal 브랜치·PR·착륙이 생기고, 갱신을 각 Goal 안에 넣으면 모든 Goal이 `theora.lessons.md`(첫 줄 `through`, 유형별 count)를 고쳐 거의 매 착륙이 충돌한다. 그리고 curator의 reviewer가 검사하는 것은 교훈의 옳음이 아니라 유형 분류(압축)의 옳음이다 (§17.35-4 수용 기준 (a)~(e)). 압축이 필요한 이유는 교훈 전부를 모든 implementer instructions에 붙이기 때문이다 (§17.35-1).

**결정 (사용자, 2026-10-10).** 교훈은 저장소에 남기지 않고 각 프로젝트의 로컬(`.theora/lessons/`)에 둔다. 교훈의 정본은 리뷰어 지적과 구현자 해결의 한 쌍이다. 요약은 그 위의 보조물이며 reviewer 없이 만든다. 지금은 요약과 경로가 맞는 쌍을 넣지만, 교훈은 계속 늘어나므로 나중에는 curator가 Task마다 필요한 쌍을 골라 건넬 수 있어야 한다 (7-5).

1. **쌍 기록 (LLM 없음).** 재료는 이미 구조화돼 있다: review의 `submit_review.findings`(severity·file·line·summary·reason)와, 그 다음 fix round에서 implementer가 반드시 내는 `submit.dispositions`다. dispositions는 `validateSubmit`(`core/agent/finish.go`)이 강제한다 — `# Findings`가 있는 round에서는 모든 finding 번호를 정확히 한 번, `action`은 `fixed`·`rejected` 중 하나, `reason`은 비어 있으면 안 된다. 그래서 "fixed라고 남겨 주지 않는" 경우는 submit 자체가 거부된다. **기록 시점은 Task가 병합될 때(done)다.** (일반 Task: 같은 attempt 안의 review → 다음 round. 착륙 fix Task: land run의 findings → fix Task round 1, 4-4.) 그 attempt의 review run마다 findings와 다음 implement run의 dispositions를 번호로 짝지어, `action`이 `fixed`인 것만 교훈 하나로 적는다. Task가 병합됐다는 것은 마지막 review가 pass였다는 뜻이므로 그 fix들이 받아들여졌다고 본다 (finding에는 번호 필드가 없어 "다음 review가 같은 번호를 다시 올렸는가"는 요약 문장으로만 알 수 있으므로 그 판정은 쓰지 않는다. 같은 지적이 두 round에 걸쳐 고쳐졌으면 쌍이 둘 생긴다). `rejected`는 적지 않는다 (지적이 틀렸거나 범위 밖이었다). 착륙 Goal review의 findings는 4-4대로 fix Task의 round 1 dispositions와 짝지어 그 fix Task가 병합될 때 적는다 (id `L<land run>.<index>`). 실패로 끝난 attempt의 쌍은 적지 않는다. 기록 위치는 `.theora/lessons/<goal-id>.md`(Goal별 파일, append)이고 항목 하나는:
   ```
   ## L<review 또는 land run id>.<finding index>
   - task: <goal>/<task> attempt <n>
   - file: <path>:<line>
   - finding: <summary 300 rune>
   - why: <reason 첫 1,200 rune>
   - fix: <disposition reason 첫 1,200 rune>
   - fixed_in: run <dispositions를 낸 implement run id>
   ```
   id `L<review run>.<finding index>`는 바뀌지 않는다 (7-5가 이 id로 고른다). 쓰기는 Task를 done으로 만드는 merge 경로(착륙이면 착륙 run)에서 하며 실패는 WARN이다 (병합 결과에 영향 없음). 디렉터리는 `.theora/` 아래라 git이 보지 않는다. 기록할 때마다 `.theora/lessons/log`에 쌍 id 한 줄을 append한다. 이 파일의 줄 번호가 **기록 순서**이며 digest의 위치는 이것으로 센다 (run 번호는 Task 병합이 늦으면 기록 순서와 어긋나므로 쓰지 않는다. 1차 리뷰 지적 6).
2. **요약 `digest.md` (curator, reviewer 없음).** `.theora/lessons/digest.md`는 지금 `theora.lessons.md`의 형식(유형별 When·Don't·Fix·count, 12,000자 상한. 첫 줄만 `<!-- theora-lessons through=<log 줄 번호> -->`로 바뀐다)을 그대로 쓴다. curator는 `roles.curator`의 모델(지금 설정 `codex gpt-6.1-sol`)이 쓰는 LLM 역할이다. 판정 모델 Jev(`judge`, typesafe)는 curator가 아니다 — 지금도 Jev는 finding마다 후보 유형을 확률과 함께 고르는 보조(`choice`)일 뿐 요약을 쓰지 않는다. curator는 Goal이 아니라 maestro·briefer처럼 슬롯 밖 run 하나(`runs.stage='curate'`, 대상 Task는 마지막으로 기록된 쌍의 Task)다. 시작 조건: `roles.curator`가 있고, `log`의 줄 수가 `through`보다 20 이상 많으며(상수), curate run이 돌고 있지 않다. 입력은 지금 digest와 새 쌍들, 출력은 새 digest 전체 하나(`submit_digest` tool). 엔진은 첫 줄 `through`가 입력에 넣은 마지막 log 줄 번호인지, 12,000자 안인지만 보고, 맞으면 이전 판을 `.theora/lessons/digest-<이전 through>.md`로 옮긴 뒤 쓴다. 틀리면 쓰지 않고 run을 실패로 닫는다 (다음 조건에서 다시 한다). reviewer·gate·Goal·PR은 없다. Jev 후보 유형 판정(§17.35-4)은 쓰지 않는다 (관련 파일 고르기 §17.35-2의 Jev는 그대로).
3. **implementer에게 넣는 것.** attempt의 prepare에서 한 번 정한다 (한 attempt 안에서 바뀌지 않는다는 §17.35-1 규칙 그대로): `digest.md` 전체, 그리고 쌍 중 `file`이 그 Task의 `touches` 안에 있는 것을 최근 것부터 8,000자까지(상수). instructions 끝의 `# Lessons` 절에 digest, 그 아래 `# Lessons from the same files`에 쌍들. 파일이 없거나 digest 형식이 틀리면 지금처럼 WARN 뒤 그 부분 없이 간다.
4. **기록.** prepare run에 `note {"lessons_given":{"digest":"<through>","pairs":["L…",…]}}`를 남긴다. 다음 판단(7-5)과 효과 측정의 근거다. 지금의 "받은 교훈" 줄(§17.35-4 3항)은 이 note로 대체한다.
5. **나중: curator가 고른다 (이 Goal에서 만들지 않는다).** 쌍이 늘어 경로로 고른 것이 8,000자를 넘거나 digest가 담지 못하게 되면, 7-3의 "고르기"를 curator가 Task spec을 보고 쌍 id를 짚는 것으로 바꾼다. 그래서 이 Goal은 (a) 고르기를 엔진 안의 한 함수(`selectLessons(task) []id`)로 두고, (b) 쌍을 id로 읽을 수 있게 하며, (c) 7-4로 무엇을 줬는지 남긴다. 그 함수의 구현을 바꾸는 것이 후속 설계의 범위다.
6. **옮기기.** 이 저장소의 `theora.lessons.md`를 `.theora/lessons/digest.md`의 첫 판으로 복사하고(첫 줄을 `through=0`으로 바꾼다. 옛 finding은 이미 그 내용에 들어 있고, `log`는 빈 채로 시작한다), 저장소에서 지운다. 열린 `theora-lessons-*` Goal이 있으면 운영 세션이 닫는다. §17.35-1의 "위치·읽기"와 §17.35-4의 "언제 Goal을 만드나·모으기·Task spec·수용 기준"이 이 절로 대체됐다는 한 줄은 `lessons-local` Task가 각 머리에 둔다.

## 8. 없어지는 것과 옮기는 것

- **release run·release 설정·`theora-release` 브랜치·release fix Goal(`fix-<pr>-<n>`)**: 착륙으로 대체한다. §17.9·§17.21·§17.27 머리에 이 파일로 대체됐다는 한 줄을 `land-flow` Task가 둔다 (본문은 이력으로 남긴다).
- **release 진행 표시(§17.21)**: 콘솔 헤더의 release 칩 대신 Goal 카드에 착륙 단계(`sync`·`gate`·`review`·`merge`)와 PR·issue 링크를 보인다. `theora status`의 `RELEASE` 절은 `LANDING`(착륙 중·대기 Goal과 단계)으로 바뀐다. Telegram의 release 알림은 같은 문장 규칙으로 착륙 알림이 된다.
- **§4.5 "touches 없는 Task는 혼자만 실행"**: 그대로 둔다 (사람이 쓴 Goal은 모두 touches가 있고, 엔진이 더하는 fix·sync Task는 4-4·4-5대로 touches를 갖는다).
- **§17.45의 `core/release`**: release 흐름은 이미 `core/release`의 `Runner`와 소비자 정의 `Host`·`Git`·`Hosting`·`Clock`(host.go)에 있고, engine에는 `releaser()`와 adapter `releaseHost{e}`(release.go)만 남았다 (Goal `p2-engine-split-2`, 2026-10-10 done). 착륙은 이 `Runner`를 착륙 Runner로 바꾸고 `Host`·`Hosting`에 필요한 메서드(Goal 브랜치 갱신, issue·draft PR, Task 추가)를 더한다. 패키지 이름은 그대로 `core/release`다.
- **재빌드(§17.5·§17.10, `p2-rebuild-main`)**: 전환 뒤에는 `release_branch`가 없으므로 판정 head는 `project.branch`(main)의 로컬 head다. main은 착륙 때만 움직이므로 리뷰를 통과해 main에 들어간 코드로만 재빌드한다. 4-3이 로컬 main을 전진시킨 뒤 wake한다.

## 9. 전환 (운영 세션)

1. **선행: `p2-rebuild-main`.** 재빌드를 로컬 release 브랜치(main)에서만 하게 한다. 이 Goal의 첫 Task(`goal-store`)는 그 Task에 의존하므로, 이 Goal의 Task들이 core/p2에 병합되는 동안 엔진은 재빌드하지 않고 지금 코드로 돈다 (반쯤 지어진 엔진이 실행되지 않는다. 1차 리뷰 지적 3).
2. 이 Goal은 지금 흐름(core/p2 → release)으로 구현한다. release는 모든 Goal이 done·closed일 때만 돌므로, 마지막 release 때 진행 중인 Goal은 없다.
3. 마지막 release가 core/p2를 main에 병합하면 `p2-rebuild-main`의 규칙대로 로컬 main이 전진하고 새 엔진으로 재빌드·교체된다. 새 엔진은 `release_branch`가 남은 설정에 2-3의 설정 오류로 멈춘다.
4. 운영 세션이: 사용자 주 checkout을 `main`으로 옮기고(로컬 main == `origin/main` 확인), 설정에서 `release_branch`를 지우고 `project.branch`를 `main`으로 바꾸고, 엔진을 다시 시작한다. 교훈 첫 판을 7-6대로 복사한다.
5. **과거 Goal의 landed 표시 (1차 리뷰 지적 4).** 새 엔진은 시작할 때 한 번, Task가 모두 done·closed이고 `landed_commit`이 비었으며 `goal/<goal>` 브랜치가 없는 Goal마다, 그 Goal Task들의 `merged_commit` 중 마지막 것이 로컬 `project.branch` head의 조상이면 `landed_commit`을 그 commit으로 채운다 (조상이 아니면 WARN 한 줄이고 그 Goal은 착륙 후보가 되지 않는다 — 브랜치가 없는 Goal은 4-1의 후보가 아니다). closed Goal은 Task 병합이 없으면 빈 채로 두고 후보에서 뺀다.
6. AGENTS.md(브랜치·병합 조건·main push 예외), OPERATOR-BRIEF(6절 병합), IMPLEMENTER-BRIEF(읽을 문서)는 `land-console` Task가 고친다. `core/p2`는 전환 뒤 지우지 않고 남긴다 (이력).

## 10. Task (Goal `p2-goal-branch`)

설계는 이 파일이 정본이다. engine·`core/release`·`cmd/theora`의 §3.1 상한에 막히면 같은 Task에서 측정값으로 올리고 `core/policy`의 값과 DESIGN §3.1의 기록을 고친다 (2026-10-07 사용자 결정: 상한을 올리지 쪼개지 않는다). 테스트는 실제 gh·GitHub·운영 `.theora/`·provider 네트워크를 쓰지 않는다 (fake Hosting, 임시 저장소와 bare remote). 모든 Task의 변경 허용 경로에는 그 Task의 테스트 파일, `core/policy/*_test.go`(상한 값만), `docs/core/DESIGN.md`(§3.1 상한 기록, §5 schema 블록, 그리고 Task 단락이 적은 문장)가 포함된다. 괄호 안의 줄 수는 production 변경 예상이다.

1. **`goal-store`** (deps `p2-rebuild-main/rebuild-main`, 약 150줄) — 3-1·3-2·4-6. `goals`의 네 컬럼(`design`·`issue`·`pr`·`landed_commit`, `ALTER TABLE ADD COLUMN`), Goal JSON `design`(256 KiB 상한, `goal update`로 변경, 착륙한 Goal은 거부), `AddTask`. 완료 조건 테스트: `TestGoalSpecDesignLimit`, `TestStoreGoalDesignRoundTrip`, `TestStoreAddTaskRejectsLandedGoal`, `TestGoalUpdateChangesDesign`, `TestGoalColumnsAddedOnOldDB`. 변경 허용 경로: `core/graph/spec.go`·`model.go`, `core/store/schema.sql`·`store.go`·`tasks.go`·`goal_update.go`와 새 `goal_land.go`, `cmd/theora/tasks.go`, DESIGN §10(Goal JSON 형식의 `design`).
2. **`goal-branch`** (deps `goal-store`, 약 250줄) — 2절. Goal 브랜치 이름·생성(설계 파일 commit), Task 경로의 브랜치를 Goal 브랜치로(prepare·capture sync·재개 head sync·충돌 round·병합·병합 tree gate·이어받기), 주 checkout 판정을 `project.branch`에만, Task 병합 뒤 Goal 브랜치 push(`-u`). 이 Task가 병합돼도 엔진은 재빌드하지 않는다(9-1). 완료 조건 테스트: `TestE2ETasksMergeIntoGoalBranch`(두 Goal의 Task가 각자 `goal/<goal>`에 병합되고 `project.branch`는 그대로), `TestE2EGoalBranchStartsWithDesign`(첫 commit이 `docs/design/<goal>.md`, design이 비면 commit 없음), `TestE2EGoalBranchHeadSync`(같은 Goal의 두 Task가 capture에서 Goal 브랜치 head에 맞춘다), `TestE2EGoalBranchPushed`, `TestGitCreateGoalBranch`(core/gitops, 임시 저장소: 없는 브랜치 생성, 있으면 그대로, `theora/<goal>` 이름 거부). 변경 허용 경로: `core/engine/repo.go`·`stages.go`·`merge.go`·`merge_gate.go`·`head_sync.go`·`capture_sync.go`·`conflict.go`·`inherit.go`·`inherit_move.go`·`types.go`와 새 `goal_branch.go`, `core/gitops/` 아래 새 `goal_branch.go`와 `integration.go`·`push.go`, 테스트 `core/engine/fixture_test.go`(fake Git만), DESIGN §4.3-1·§4.3-6·§16.7-1(브랜치 문장).
3. **`land-flow`** (deps `goal-branch`, 약 350줄) — 4-1~4-3, 8절의 release 제거, 9-5. `core/release`의 Runner를 착륙 Runner로(0 sync·1 gate·2 Goal review·3 ff push, main 재시도 3회, 브랜치 삭제, 로컬 main 전진), engine의 adapter·worker(`e.release` 자리), `runs.stage` CHECK에 `land`·`curate`(기존 `release` 유지), `.theora/worktrees/land`, `project.release_branch` 설정 오류와 시작 검사 이전, release run·`theora-release` 경로·release fix Goal 생성 제거, 과거 Goal landed 표시. 4-3의 1·2·0의 충돌은 run 결과에 `"needs":"fix"|"sync"`만 적고 끝낸다 (Task 추가는 `land-tasks`). 완료 조건 테스트: `TestE2ELandMergesGoalAfterReview`, `TestE2ELandSyncsMainBeforeGate`, `TestE2ELandOneAtATime`, `TestE2ELandPushRejectedWhenMainMoved`(remote main이 움직이면 non-ff 거부 → 0부터 다시), `TestE2ELandDeletesGoalBranch`, `TestE2EPastGoalsMarkedLanded`, `TestConfigRejectsReleaseBranch`, `TestStageCheckAddsLandAndCurate`. 변경 허용 경로: `core/release/`, `core/engine/release.go`·`scheduler.go`·`rebuild.go`·`types.go`·`curator.go`(release finding 수집 제거만), `core/gitops/hosting.go`·`release.go`·`push.go`·`maestro.go`(detached worktree 이름 `land`), `core/config/config.go`, `core/store/schema.sql`·`runs_rebuild.go`·`runs.go`·`release.go`, `cmd/theora/run.go`, 테스트 `core/release/runner_test.go`·`core/engine/release_*_test.go`·`rebuild_release_test.go`(지우거나 착륙 테스트로 바꾼다), DESIGN §4.4(`release_failed`가 land run에도 쓰인다는 문장), §11 설정 예시(`release_branch` 삭제, `TestConfigDefaultsMatchDesign`), §17.9·§17.21·§17.27 머리의 "p2-goal-branch로 대체됨" 한 줄.
4. **`land-tasks`** (deps `land-flow`, 약 250줄) — 4-3의 Goal review 생략 규칙, 4-4 fix Task(Goal review findings는 round 1 `# Findings`), 4-5 sync Task(prepare의 main 병합과 표식, combined diff review), fix 한도와 Maestro 받은편지함. 완료 조건 테스트: `TestE2ELandConflictAddsSyncTask`, `TestE2ESyncTaskReviewsCombinedDiff`, `TestE2ELandGateFailureAddsFixTask`(touches가 바뀐 파일, round 1 dispositions `[]`), `TestE2ELandReviewFindingsAddFixTask`(touches가 finding 파일, round 1에 `# Findings`, 다음 land의 `# Prior findings`), `TestE2ELandSkipsGoalReviewAfterSyncOnly`, `TestE2ELandFixLimit`, `TestE2EFixTaskDoesNotBlockOtherGoals`. 변경 허용 경로: `core/release/`, `core/engine/` 아래 새 `land_tasks.go`와 `release.go`·`stages.go`·`conflict.go`·`maestro_packet.go`, `core/gitops/changes.go`(combined diff), `core/agent/packet.go`(review packet 한 줄과 round 1 `# Findings`).
5. **`land-publish`** (deps `land-flow`, 약 150줄) — 3-3·3-4. publish(push, issue 사본, draft PR, `Closes #`), Task review 코멘트, 예약 Goal 제외, 실패 WARN, 착륙 뒤 PR 상태 확인. 완료 조건 테스트: `TestE2EPublishOpensIssueAndDraftPR`, `TestE2EPublishSkipsReservedGoals`, `TestE2EPublishFailureDoesNotBlockTasks`, `TestE2ETaskReviewCommentedOnGoalPR`, `TestGitHubCreateIssue`(core/gitops, fake gh). 변경 허용 경로: `core/release/`(`host.go`의 `Hosting` 포함), `core/gitops/hosting.go`, `core/engine/release.go`(adapter)와 새 `land_publish.go`, `types.go`.
6. **`landed-deps`** (deps `goal-store`, 약 80줄) — 5절. `graph.Ready`의 landed 인자(교차 의존이 있는 Goal은 선행 Goal이 모두 landed일 때까지 Task 전부 pending), Goal 표시 상태 `landing`·`landed`(콘솔·status 반영은 `land-console`). 완료 조건 테스트: `TestReadyWaitsForOtherGoalLanding`, `TestReadyHoldsWholeGoalUntilLanding`(교차 의존 없는 Task도 같은 Goal이면 기다린다), `TestGoalDisplayLandingLanded`. 변경 허용 경로: `core/graph/model.go`(`GoalStatus(tasks)`는 그대로 두고 표시용 `GoalDisplay(tasks, landed bool)`를 더한다. 호출자를 바꾸지 않기 위해서다)·`ready.go`, `core/engine/scheduler.go`, `core/briefer/packet.go`·`task.go`(Goal 상태 문자열만), DESIGN §17.47(교차 의존이 착륙에서 풀린다는 문장).
7. **`land-console`** (deps `land-publish`, `landed-deps`, 약 200줄) — 8절의 표시와 9-6 문서. 콘솔 Goal 카드의 착륙 단계·PR·issue 링크, 헤더 release 칩 제거, `theora status`의 `LANDING` 절, Telegram 착륙 알림, `goal add`·콘솔 `/goal/add`의 `design`, AGENTS.md·OPERATOR-BRIEF·IMPLEMENTER-BRIEF의 브랜치·병합·설계 파일·main push 예외 문장. 완료 조건 테스트: `TestStatusShowsLandingGoals`, `TestSnapshotGoalLanding`, `TestTelegramLandingNotices`, `TestConsoleGoalAddDesign`. 콘솔 화면 확인은 Goal 뒤 운영 세션이 한다. 변경 허용 경로: `cmd/theora/`(output·console·telegram 관련 파일과 `console/`), `AGENTS.md`, `docs/core/OPERATOR-BRIEF.md`, `docs/core/IMPLEMENTER-BRIEF.md`, `docs/core/REVIEW-PROTOCOL.md`(release 문장만), DESIGN §16.1·§17.11·§17.21의 표시 문장.
8. **`lessons-pairs`** (deps `land-flow`, 약 180줄) — 7-1·7-3·7-4. 쌍 기록(Task 병합 경로, 착륙 fix Task의 land findings), `.theora/lessons/<goal>.md`와 `log`, `selectLessons`(digest + touches 안의 쌍 8,000자), prepare의 `lessons_given` note, `theora.lessons.md` 읽기를 `.theora/lessons/digest.md` 읽기로. 완료 조건 테스트: `TestE2EFixedFindingBecomesLessonOnMerge`(fixed 쌍만, rejected·실패한 attempt의 쌍은 없음, `log`에 한 줄씩), `TestE2ELandFixFindingBecomesLesson`, `TestE2ELessonsGivenByTouches`(touches 안의 쌍만, 8,000자 상한, `lessons_given` note), `TestE2ELessonsReadFromLocalDigest`. 변경 허용 경로: `core/engine/lessons.go`·`stages.go`·`merge.go`와 새 `lessons_pairs.go`, `core/release/`(착륙 fix 쌍 기록이 그 경로에 있으면), `core/engine/release.go`, DESIGN §17.35-1 머리의 "p2-goal-branch 7절로 대체됨" 한 줄.
9. **`lessons-curate`** (deps `lessons-pairs`, 약 200줄) — 7-2·7-6. curator를 Goal에서 `runs.stage='curate'` run으로(`submit_digest`, through·12,000자 검사, 이전 판 보관), curator Goal 생성·finding 모으기·Jev 후보 유형 제거, 역할 계약, 저장소 `theora.lessons.md` 삭제(첫 판 복사는 운영 세션). 완료 조건 테스트: `TestE2ECurateWritesDigest`(log가 through보다 20 이상 많으면 curate run → digest 교체·이전 판 보관), `TestE2ECurateRejectsBadThrough`, `TestE2ENoLessonsGoalCreated`. 변경 허용 경로: `core/engine/curator.go`·`curator_spec.go`·`scheduler.go`, `core/agent/schema.go`·`loop.go`·`types.go`(`submit_digest`), `roles/curator/agent.md`, `core/briefer/`(curator Goal 표시를 쓰는 곳만), `cmd/theora/console_roles.go`·`console_settings.go`(curator 카드 문구만), `theora.lessons.md`(삭제), DESIGN §17.35-4 머리의 "p2-goal-branch 7절로 대체됨" 한 줄.

의존 순서: `p2-rebuild-main/rebuild-main` → `goal-store` → `goal-branch` → `land-flow` → (`land-tasks`, `land-publish`, `lessons-pairs` → `lessons-curate`), `goal-store` → `landed-deps`, (`land-publish`, `landed-deps`) → `land-console`.

## 11. 열린 질문

- 착륙 순서를 "마지막 Task가 done이 된 시각"으로 할지, 사용자가 Goal 우선순위를 줄지. 지금은 시각 순이다.
- 사람이 main에 직접 넣는 변경(엔진 밖의 PR)은 4-3의 ff push 거부로 드러나고 착륙이 0부터 다시 한다. 사람의 변경도 착륙 잠금을 거치게 할지는 정하지 않았다.
