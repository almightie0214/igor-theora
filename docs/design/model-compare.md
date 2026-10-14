# 같은 Task를 같은 base에서 두 모델로 돌려 비교한다 (model-compare)

이미 끝난 Task를 골라 그 attempt의 base commit에서 implementer 모델 A·B가 각자 worktree를 받아 같은 tick에 implement → capture → gate → 독립 리뷰까지 돈다. 병합은 하지 않는다. 리뷰어는 `roles.reviewer`(설정값)다. 결과 run은 보통 attempt와 같은 행이라 `theora retro attempts`(attempt-ledger)가 모델별로 묶는다. 라우터·판정 자동화는 범위 밖이다.

이 파일이 이 Goal의 설계 정본이다.

## 0. 결과

**요청 (사용자, 2026-10-14).** "제대로 된 비교라면 같은 시간에 같은 태스크를 다른 모델로 돌려야 하잖아. Auto-relay 때 … 썼던 A/B 테스트가 있었던 것 같은데." → 운영 세션이 auto-relay M160 §Scope 4(쌍대 replay: 같은 base commit, 격리 worktree 둘, arm 인터리브, patch만 보는 독립 리뷰어 채점, 사전 등록 판정 룰, 셀 멱등 재개, 유휴 창 실행. 결론: N=3 신호가 N=10에서 뒤집힘 — 세션 분산이 arm 효과보다 컸다)을 확인하고 오프라인 쌍대 실행(1안)과 라이브 그림자(2안)를 제시. 사용자 결정: **"1번으로 하되, 독립리뷰는 astra 고정이 아니라 설정할 수 있어야 해. 독립 diff 검토인 reviewer의 모델을 그대로 따라가면 될것같네."**

**관측 (2026-10-14, 코드 읽기와 운영 DB 읽기 전용).**
- attempt는 prepare → implement → capture → gate → review → merge 순서의 run이다 (`core/engine/attempt.go:89` `runAttemptStages`, `round_stages.go:7`). base는 prepare의 `freshTree`가 `goalHead`(remote-tracking main head)로 잡는다 (`core/engine/inherit.go:53-63`, `goal_branch.go:14`). gate 명령은 base commit의 `theora.gate.json`을 읽는다 (`core/engine/stages.go:301` `Git.FileAt`) — 옛 base에서도 그 시점의 gate가 돈다.
- **main head는 prepare 뒤에도 여러 곳에서 다시 읽힌다.** capture는 main이 base와 다르면 main을 candidate에 병합하고 base·candidate를 바꾼다 (`capture_sync.go:38-60`, `goalHead` → `finishCaptureSync`). 이어받기(`inherit_move.go:296` `mergeIfMoved`)와 재시작의 `syncOpeningImplement`(`head_sync.go:68`)도 `inspectHead`로 같은 동기화를 한다. 이미 끝난 Task를 다시 돌리면 main에 있는 원래 답이 candidate에 섞인다.
- **재시작은 prepare 없이 attempt 상태를 다시 만든다** (`restart.go:84` `attemptState{...}` 직접 생성, `attempt.go:78` `newAttempt`와 별개). prepare에서만 읽는 값은 재시작 뒤 사라진다.
- implementer 모델은 `agentModel(s, role)`이 `Settings.Roles.Implementer`에서 고른다 (`stages.go:167`). reviewer는 `Roles.Reviewer`다 — 사용자 결정대로 비교 run의 리뷰어는 이 값을 그대로 쓴다.
- 리뷰 PASS 뒤 merge를 거쳐 `AttemptMerged`(running→done)로 끝난다. 병합 없이 done이 되는 전이는 goal-review Task의 `ReviewPassed`(ready→done)만 있고, `Next`의 `eventStates`(`core/graph/transition.go:104`)와 `validateReviewPass`(`:122`)가 goal-review로 막는다. `scheduler.collect`(`scheduler.go:303-320`)의 완료 정리는 `AttemptMerged`에만 걸린다.
- 스케줄러는 touches가 겹치는 Task를 동시에 시작하지 않고(`core/graph/ready.go:86-107` `blockedBy`·`TouchesBlock`; 빈 touches는 모두와 배타), 빈 슬롯마다 Task 하나씩 시작한다 (`scheduler.go:97`). 그 전에 `controlCandidates`(`run_control.go:142`)가 `--until`·`start` 경계 밖 후보를 뺀다. 같은 Task를 복제한 두 arm은 touches가 같아 지금 규칙으로는 직렬화되고, 슬롯 하나만 비면 한 arm만 먼저 간다.
- Goal은 issue가 없으면 admission을 기다리되 `theora-` 접두사는 예외다 (`scheduler.go:158`). `theora-` 접두사 Goal은 retro 지표에서 예약으로 빠지고(`core/store/retro_metrics.go:209`), issue를 만들지 않으며(`cmd/theora/goal_issue.go:67`), `goal stop/start`가 거부한다(`core/store/goal_stop.go:30` `SetGoalStopped`. `goal close`에는 접두사 거부가 없다). Task 2개 이상인 Goal은 `AddGoal`이 goal-review를 덧붙인다 (`core/store/tasks.go:18` → `core/graph/goal_review.go:10`). Goal·Task id는 40자 이하 슬러그이고 Goal title도 40자 이하다 (`core/graph/spec.go:115·240`).
- `tasks` 행에 "이 Task는 비교용이다"를 적을 곳이 없다 (`core/store/schema.sql` tasks, `core/graph/model.go:20` `Task`).
- 원 attempt의 base: prepare run의 `base_commit` 열은 비어 있다 (run을 연 뒤에 base를 정한다. 운영 DB 성공 prepare 461개 모두 빈 값, `result.base_commit`에만 있다). prepare 뒤의 run(implement·capture·gate·review·merge)은 열리는 때의 `a.base`를 `base_commit` 열에 갖는다 (`attempt.go:211`; implement 991/991 채워짐). main이 attempt 중에 움직여 capture가 동기화하면 뒤 run의 base가 바뀐다 (성공 merge 357건 중 95건이 첫 implement의 base와 다르다). retry(`task retry`)는 attempt 번호를 다시 쓰므로 같은 attempt 번호에 실패 실행의 run이 먼저 있을 수 있다 (`budget.go:39` `runsAfterRetry`가 그래서 retry note 뒤만 본다).
- 비교 결과를 읽을 표는 attempt-ledger(G-155, `theora retro attempts`)가 만든다. 그 표의 `Outcome`은 성공한 merge run을 `merged`로 보므로 병합하지 않는 비교 attempt에는 결과 값이 없다.

**관측할 결과.**
1. `theora compare add <plan.json>`이 Goal `theora-compare-<id>`를 만든다. plan의 원 Task(쌍) i마다 arm 수만큼 Task `p<i>-<arm>`이 생기고, 쌍마다 arm 순서를 교대해 등록한다. 각 Task는 원 Task의 spec·touches·allowed·brief를 **그대로** 갖고 `compare` 메타(원 Task, 쌍 번호, base commit, arm 이름, arm의 implementer `Role`)를 가진다. issue·goal-review·설계 발행은 없다.
2. 비교 Task의 attempt는 보통 attempt와 같은 run을 남기되 (a) attempt 전체에서 "main head"가 메타의 base commit이다 — prepare의 base, capture·이어받기·재시작의 head 동기화 모두 (그래서 동기화는 일어나지 않는다), (b) implement 모델이 arm `Role`, (c) 리뷰어는 `roles.reviewer`, (d) 리뷰 PASS면 merge run 없이 done (`merged_commit` = 리뷰를 통과한 candidate commit, main에는 없다), (e) fix round·attempt 상한·실패 종류·재시작 재진입은 보통과 같다. 재시작 뒤에도 (a)·(b)·(d)가 유지된다.
3. 같은 쌍의 arm들은 **같은 tick에 함께** 시작하거나 함께 기다린다 (슬롯이 쌍 크기 이상일 때만). 비교 Task는 다른 Task를 경로로 막지도, 막히지도 않는다.
4. `theora retro attempts`의 행에 `source`·`arm`이 붙고, 비교 attempt의 `outcome`은 리뷰 통과면 `passed`다.
5. `goal stop/start`가 `theora-compare-` Goal에 된다 (`goal close`는 지금도 된다). 비교 Goal은 retro 지표·콘솔 자가개선 카드에서 예약 Goal로 빠진다.

**확인 방법.** 4절 완료 조건. 착륙 뒤 3절의 파일럿(3쌍)으로 배선을 확인한다.

## 1. 부족한 것

1-1. Task에 비교 메타를 둘 곳과 engine에 전하는 필드가 없다 (`schema.sql`, `graph.Task`, `graph.TaskRef`). 1-2. attempt가 main head를 읽는 네 지점(`inherit.go:53`, `capture_sync.go:49`, `inherit_move.go:296`, `head_sync.go:68`)이 고정 base를 모르고, 재시작(`restart.go:84`)이 메타를 다시 싣지 않는다. 1-3. implementer 모델 분기와 merge 생략이 없다 (`stages.go:167`, `attempt.go:95-101`). 1-4. 병합 없는 running→done 전이가 없다 (`transition.go:104·122`, `scheduler.go:318`). 1-5. touches 배제 제외와 쌍 단위 admission이 없다 (`ready.go:86`, `scheduler.go:97`). 1-6. 계획 파일을 읽어 Goal을 만드는 CLI가 없고 `theora-` Goal의 stop/start가 막혀 있다. 1-7. attempt 표에 비교 열·결과 값이 없다 (attempt-ledger 2-2).

## 2. 설계

### 2-1. 비교 메타 (`core/store`, `core/graph`)

- 열: `tasks.compare TEXT NOT NULL DEFAULT ''`. 빈 값이 보통 Task다. 내용은 JSON:
  ```json
  {"source": "<goal>/<task>", "pair": 1, "base": "<40자 sha>", "arm": "luna",
   "role": {"Provider": "codex", "Model": "gpt-6-luna", "Effort": "high", "ServiceTier": "default", "ContextTokens": 400000,
            "Fallback": [{"Provider": "codex", "Model": "gpt-6.1-sol", "Effort": "high", "ServiceTier": "default"}]}}
  ```
  `role`은 engine의 `Role`(`core/engine/types.go:110`)을 그대로 JSON으로 적은 것이다 — CLI가 `theora run`과 같은 변환(`cmd/theora/run.go:212` `runRoles`의 목록 하나 변환: catalog로 `ContextTokens` 해석, 첫 항목 + 나머지 `Fallback`)을 미리 해 두므로 engine은 unmarshal만 한다.
- open 시 아홉째 예외: `PRAGMA table_info(tasks)`에 `compare`가 없으면 `ALTER TABLE tasks ADD COLUMN compare TEXT NOT NULL DEFAULT ''` (`addTaskAllowedColumn`과 같은 꼴, `core/store/store.go:92`). 백필 없음.
- `graph.Task`에 `Compare string`(JSON 원문, 빈 값 = 보통), `graph.TaskRef`에 `Isolated bool`(= `Compare != ""`)과 `Pair string`(= `"<goal>#<pair>"`, 보통 Task는 빈 값). `taskColumns`·`scanTask`·`insertTask`가 열을 읽고 쓴다. `UpdateGoal`(§16.7)은 `compare`를 바꾸지 않는다. `Ready`가 Task에서 TaskRef를 만들 때와 engine의 `ref(task)`가 두 필드를 채운다.
- `graph.WithGoalReview`는 Goal id가 `theora-`로 시작하면 덧붙이지 않는다 (예약 Goal은 모두 Task 하나라 기존 동작은 그대로다).
- `SetGoalStopped`(`goal_stop.go:30`)의 `theora-` 거부는 `theora-compare-` 접두사를 허용한다. 다른 `theora-*` 예약 Goal은 그대로 거부한다.
- **id 규칙 (40자 계약, §4.1).** plan `id`는 `[a-z0-9-]{1,24}` → Goal id `theora-compare-<id>`(≤ 39자). arm 이름은 `[a-z0-9]{1,12}`. Task id는 `p<쌍 번호>-<arm>`(쌍 번호는 1부터, 자리수 제한 없음; 쌍 999개까지 ≤ 17자). 원 Task는 메타의 `source`에만 있다. Task title은 `[<arm>] <원 title>`을 `graph`의 Task title 상한(`parseIdentity`의 `titleMax`)에 맞춰 rune 단위로 자른다. 생성한 Goal·Task는 `graph.ParseGoalSpec`이 받는 JSON으로 만들어 그 parser를 통과시킨 뒤 `AddGoal`에 넣는다 (계약 밖 카드가 저장되지 않는다. `compare` 메타는 parser를 거친 뒤 Task에 붙인다).

### 2-2. 전이 (`core/graph/transition.go`)

`ReviewPassed`를 비교 Task에도 허용한다: `eventStates`는 `task.Compare != ""`이면 `Running → Done`, 아니면 지금처럼 `Ready → Done`. `validateReviewPass`는 "goal-review Task" 또는 "비교 Task" 둘 중 하나와 비어 있지 않은 commit을 요구한다. `running_without_attempt` 등 `validateEvent`의 기존 검사는 그대로다. `MergedCommit = ev.Commit`(리뷰를 통과한 candidate commit). §4.2 전이 표에 행 하나를 더한다: `running → done | 비교 Task의 리뷰 PASS (ReviewPassed), 통과한 candidate commit을 merged_commit으로 기록 (main에 없다)`.

### 2-3. engine 분기 (`core/engine`)

`attemptState`에 `compare *compareMeta`를 둔다. **`task.Compare`에서 채우는 곳은 attempt 상태를 만드는 두 곳 모두다**: `newAttempt`(`attempt.go:78`)와 `restartAttempt`(`restart.go:84`). 파싱 실패는 그 attempt의 `internal_error`다. 분기는 다음과 같다.
- **main head = base.** `func (e *Engine) attemptHead(ctx, a) (string, error)`를 두어 `a.compare != nil`이면 `a.compare.Base`, 아니면 `goalHead(ctx, a.task.GoalID)`를 돌려준다. main head를 읽는 attempt 경로 네 곳이 이것을 쓴다: `freshTree`(`inherit.go:56`), `capture`(`capture_sync.go:49`), `mergeIfMoved`(`inherit_move.go:296` → `inspectHead`에 head를 넘기는 쪽), `syncOpeningImplement`(`head_sync.go:68`). head == base이므로 capture sync·이어받기 병합·재시작 동기화는 **코드 변경 없이 일어나지 않는다** (각 함수의 "head가 base와 같으면 그대로" 분기). 충돌 round(§17.32)는 merge run이 없으니 시작점이 없다. `checkHeadSync`는 headChecks가 비어 있어 그대로다.
- **implementer 모델.** `agentSpecWith`(`stages.go:98`)에서 `role == "implementer" && a.compare != nil`이면 `agentModel` 대신 `a.compare.Role`. reviewer·maestro 등 다른 역할은 설정값 그대로다 — 사용자 결정. 설정 reload(§17.46)로 reviewer가 바뀌면 다음 review run부터 새 모델이다.
- **merge 생략.** `runAttemptStages`(`attempt.go:89`)에서 `rounds`가 끝나면 `a.compare != nil`이면 merge stage를 열지 않고 돌아오며, `runAttempt`는 `outcome{event: graph.Event{Kind: graph.ReviewPassed, Commit: a.candidate}}`를 낸다. `a.entry == "merge"`로 들어온 재진입은 비교 attempt에서는 있을 수 없으나(merge run을 열지 않으므로), 방어적으로 `a.compare != nil`이면 같은 `ReviewPassed` 경로로 보낸다. `collect`(`scheduler.go:308·318`)는 `ReviewPassed`를 `AttemptMerged`와 같이 다룬다 (오류 판정·worktree·출력 정리). `mergedIssue`는 `goal.Issue == 0`이라 아무것도 하지 않는다 (`goal_issue.go:44`). curate(교훈)는 merge를 조건으로 하므로 열리지 않는다.
- **스케줄러.** `graph.blockedBy`·`Startable`·`TouchWaits`에서 `Isolated`인 Task는 `TouchesBlock`을 양방향으로 건너뛴다 (같은 Task id 중복 검사는 그대로). **쌍 단위 admission**: `admit`(`scheduler.go:97`)은 `Startable` 결과를 순서대로 보되 `Pair != ""`인 후보는 같은 `Pair`의 ready 후보를 모아, 남은 슬롯이 그 수 이상이면 **모두 같은 tick에** 시작하고 아니면 **모두 건너뛴다** (뒤의 다른 후보는 계속 본다). 이미 running·done·blocked인 쌍 구성원은 세지 않는다 — a2는 홀로 시작할 수 있다 (동시성은 a1의 것이다). **실행 범위 필터와의 관계:** `controlCandidates`(`run_control.go:142`)가 `--until`·`start <goal>/<task>` 경계 밖 후보를 걸러낸 뒤 `Startable`이 돈다. 쌍의 ready 구성원 중 하나라도 걸러졌으면(필터 전 `ready`에는 있고 `candidates`에는 없음) **그 쌍 전체를 보류한다** — 실행 범위를 넓히지 않고, 한쪽만 시작하지도 않는다. 경계가 쌍 전체를 덮으면 보통대로 시작한다. (`admit`은 필터 전 `ready`와 필터 뒤 `candidates`를 둘 다 갖고 있다.) `max_parallel_tasks`가 arm 수보다 작으면 쌍이 영원히 기다리므로 `compare add`가 거부한다 (2-4). 슬롯은 보통대로 차지한다.

바뀌지 않는 것: fix round(`max_fix_rounds`)·attempt 상한·실패 종류·salvage·Maestro 처리·예산 grant·§17.2 재시작 재진입(비교 attempt도 같은 run 행이라 같은 경로로 이어지며, 재시작이 메타를 다시 싣는다).

### 2-4. CLI (`cmd/theora`)

`theora compare add <plan.json>`. 인자 규칙은 `goal add`와 같다 (`counts["compare add"] = {1,1}`, `main.go:116`의 두 단어 명령에 `compare` 추가).

```json
{"id": "luna-1",
 "arms": {"sol": [{"provider": "codex", "model": "gpt-6.1-sol", "effort": "high", "service_tier": "default"}],
          "luna": [{"provider": "codex", "model": "gpt-6-luna", "effort": "high", "service_tier": "default"},
                   {"provider": "codex", "model": "gpt-6.1-sol", "effort": "high", "service_tier": "default"}]},
 "tasks": ["status-view/status", "inbox-design-chat/inbox-chat-buttons"]}
```

- 검증 (exit 2): `id`·arm 이름은 2-1의 규칙, Goal `theora-compare-<id>`가 없어야 한다. `arms`는 2개 이상이고 각 목록은 `roles.<role>` 배열과 같은 규칙으로 검증한다 (`config`의 역할 목록 검증 재사용, §17.15-1). `tasks`는 1개 이상, 각각 등록된 Task이고 `theora-` Goal·goal-review·비교 Task가 아니며 **성공한 merge run이 있어야** 한다. `limits.max_parallel_tasks < len(arms)`면 거부 (`compare needs max_parallel_tasks >= <n>`).
- base: 그 Task의 성공한 `merge` run(M)과 같은 attempt에서, **id가 M보다 작은 `implement` run 중 `round = 1`인 마지막 run**의 `base_commit` — 성공한 실행이 실제로 시작한 base다. retry(§4.2, attempt 번호 재사용)로 같은 attempt 번호에 앞선 실패 실행이 있어도 그 실행의 base를 고르지 않는다 (운영 DB `p2-console-polish/console-data`: 실패 implement 1329 base `2500d000…` → retry note 1330 → 성공 implement 1332 base `ec597c27…` → merge 1336; 이 규칙은 `ec597c27…`을 고른다). 재시작으로 이어진 round 1 implement run이 여럿이면 마지막 것이고, 그 base는 `syncOpeningImplement`가 동기화한 값일 수 있다 — 어느 쪽이든 두 arm이 같은 base를 쓰고 gate가 그 base의 `theora.gate.json`으로 돈다. 그런 run이 없으면 exit 2 (`<goal>/<task>: no merged attempt`).
- `role` 변환: `theora run`이 `roles.implementer` 목록을 engine `Role`로 바꾸는 함수를 arm 목록에 적용한다 (catalog 조회 포함. 조회 실패는 `run`과 같은 오류).
- Task 만들기: 원 Task를 읽어 `title = "[<arm>] <원 title>"`(상한 자르기), **`spec`·`touches`·`allowed`·`brief`는 원본 그대로**, id `p<i>-<arm>`, `compare` 메타(`source`·`pair`=i·`base`·`arm`·`role`). **등록 순서(seq)**: 쌍 i의 arm 순서는 `arms` 키의 사전순을 i−1만큼 돌린 것 (쌍 1: A,B / 쌍 2: B,A / …) — 인터리브. deps 없음. Goal: `id = theora-compare-<id>`, `title = "비교 <id>"`(≤ 27자, Goal title 상한 40자 안), `spec`에 plan 원문(arm 이름·모델 목록이 여기 있다). `graph.ParseGoalSpec`을 통과시킨 뒤 `compare`를 붙여 `s.AddGoal`로 넣고 issue는 만들지 않으며 `connectWake`로 엔진을 깨운다.
- 출력: `G-<seq> theora-compare-<id>: <n>쌍 <m>Task 등록` 한 줄.
- 다른 하위 명령은 없다. 중단·삭제는 `goal stop`·`goal close`로 한다.

### 2-5. attempt 표 (`core/store/attempt_ledger.go`, attempt-ledger 2-2의 확장)

`AttemptRow`에 `Source string`(`json:"source"`)·`Arm string`(`json:"arm"`)을 더한다 (비교 Task가 아니면 빈 값. `tasks.compare`에서 읽는다). `Outcome`: 비교 Task이고 attempt의 마지막 `review` run이 `succeeded`(=PASS)면 `passed` (merge 규칙 앞에 둔다). 표 출력(`retro attempts`)에 `source`·`arm` 열을 더한다. 발행된 `docs/design/attempt-ledger.md` 끝에 "변경 (model-compare)" 절로 이 확장을 적는다.

### 2-6. 운영 절차와 사전 등록 판정 룰 (코드 밖)

- **창.** 엔진에 다른 Goal이 없거나 `goal stop`으로 멈춘 상태에서 `compare add`한다. 비교 Task는 경로로 막히지 않으므로 다른 Task와 섞여 돌 수는 있지만 gate CPU·quota를 나눠 쓰므로 비교 중 다른 Goal은 등록하지 않는다 (auto-relay의 유휴 창 규칙). `max_parallel_tasks`는 arm 수 이상으로 둔다.
- **쌍 선택.** 최근 done Task 중 touches 수 소·중 위주, 대형 1~2개. 파일럿 3쌍 → 배선 확인 → 20쌍 이상.
- **판정 룰 (실행 전에 이 절에 적는다).** arm별 (1) r1 PASS율(`rounds == 1 AND outcome == passed`), (2) 라운드 수 분포, (3) implement 토큰(uncached·output), (4) wall(prepare 시작 → 마지막 review 끝), (5) findings 수. 모델 전환을 권하는 조건은 쌍 20개 이상에서 (1)의 차이가 15%p 이내이고 (3) 비용(단가 적용)이 절반 이하인 경우다. 그 밖의 결과는 "데이터 더 모음" 또는 "유지"다. 이 룰은 운영 세션이 결과를 보기 전에 바꾸지 않는다.
- **읽기.** `theora retro attempts --since 30d --json`에서 `source`가 있는 행만, `arm`별로 묶는다. 단가는 분석 쪽이 적용한다 (attempt-ledger 5절).
- **활성화.** 착륙 뒤 §17.10 재빌드 교체로 엔진이 새 바이너리가 된 것을 `theora status`의 엔진 줄로 확인한 뒤 파일럿을 등록한다.

### 2-7. 바뀌는 문장

- `docs/core/design/04-execution.md`: §4.2 전이 표에 비교 Task 행, §4.3-1에 "비교 Task는 `compare.base`가 main head다" 한 문장, §4.3-3(capture 동기화)에 "비교 attempt에서는 head가 base와 같아 동기화가 없다", §4.3-6 앞에 "비교 Task는 merge를 열지 않고 `ReviewPassed`로 7로" 한 문장, §4.5(동시성)에 `Isolated`의 경로 배제 예외와 쌍 단위 admission.
- `docs/core/design/17-22-worktree-continue.md`·`17-32-conflict-round.md`: 각 한 문장 — 비교 attempt의 head 동기화는 base 고정으로 일어나지 않는다.
- `docs/design/run-control.md` §2: 한 문장 — 실행 범위가 비교 쌍의 일부만 덮으면 그 쌍은 시작하지 않는다.
- `docs/core/design/05-storage.md`: 3행 예외 목록에 아홉째(`tasks.compare`), tasks schema 발췌에 열 추가.
- `docs/core/design/10-cli.md`: `theora compare add` 한 줄.
- `docs/design/attempt-ledger.md`: 끝에 "변경 (model-compare)" 절 (2-5).

## 3. 착륙 뒤 확인 (파일럿)

| 확인 | 기대 |
| --- | --- |
| plan 3쌍 `compare add` → `theora status` | Goal `theora-compare-pilot` 아래 Task 6개(`p1-a`,`p1-b`,`p2-b`,`p2-a`,…), 쌍마다 arm 순서가 교대 |
| 엔진 첫 tick (`max_parallel_tasks` 2) | 쌍 1의 두 Task가 같은 tick에 running; 한쪽이 먼저 끝나도 쌍 2는 두 슬롯이 빌 때까지 기다림 |
| 두 Task의 첫 implement run `base_commit` | plan Task의 병합 attempt 첫 base와 같음, 둘이 같음; capture run에 `capture_sync` note 없음 |
| implement run `model` (attempt-ledger) | arm 목록의 모델 |
| review run의 요청 모델 | `roles.reviewer` 값 |
| PASS한 Task | `done`, `merged_commit` = candidate, merge run 없음, remote main head 변화 없음, worktree 삭제 |
| 비교 review 도중 엔진 재시작 | 같은 attempt가 이어지고 PASS 뒤에도 merge run 없음 |
| `retro attempts --json` | 6행에 `source`·`arm`, outcome `passed` 또는 실패 사유 |

## 4. Task

1. **`compare-store` — Task가 비교 메타를 갖고 병합 없이 done이 될 수 있다**
   2-1·2-2. 완료 조건:
   - `TestTaskCompareColumn` (`core/store/tasks_test.go`): `compare` 열 없는 DB를 `Open` → 열이 생기고 기존 행은 빈 값. `AddGoal`로 `Compare`가 있는 Task를 넣고 `Task`·`Tasks`로 읽으면 원문 그대로. `UpdateGoal`은 `compare`를 건드리지 않는다.
   - `TestWithGoalReviewSkipsReservedGoals` (`core/graph/goal_review_test.go`): `theora-compare-x`의 Task 둘 → goal-review가 붙지 않는다. 보통 Goal은 지금처럼 붙는다.
   - `TestReviewPassedForCompareTask` (`core/graph/transition_test.go`): `Compare != ""`·running·attempt 1에 `ReviewPassed{Commit: c}` → done, `MergedCommit = c`. `Compare == ""`인 running Task에는 `invalid_goal_review_pass`. 빈 commit 거부. goal-review(ready) 경로는 그대로 통과. `running_without_attempt`는 그대로 거부.
   - `TestIsolatedTasksSkipTouchBlocking` (`core/graph/ready_test.go`): touches가 같은 `Isolated` Task 둘이 `Startable`에 함께 나온다. `Isolated` Task는 touches가 겹치는 보통 running Task에 막히지 않고 보통 Task도 그것에 막히지 않는다. 같은 Task가 running이면 그대로 막힌다. `TouchWaits`도 같다. `Ready`가 `Isolated`·`Pair`를 채운다.
   - `TestGoalStopAllowsCompareGoals` (`core/store/goal_stop_test.go`): `theora-compare-x`는 stop/start가 되고 `theora-briefer`는 지금처럼 `ErrGoalUnknown`.
   - 문서: `docs/core/design/04-execution.md` §4.2 행, §4.5 문장; `docs/core/design/05-storage.md` 3행·tasks 발췌. gate exit 0.
   deps: 없음.
   touches: `core/store/schema.sql`, `core/store/store.go`, `core/store/tasks.go`, `core/store/goal_stop.go`, `core/store/goal_update.go`, `core/store/tasks_test.go`, `core/store/goal_stop_test.go`, `core/graph/model.go`, `core/graph/transition.go`, `core/graph/ready.go`, `core/graph/goal_review.go`, `core/graph/transition_test.go`, `core/graph/ready_test.go`, `core/graph/goal_review_test.go`, `docs/core/design/04-execution.md`, `docs/core/design/05-storage.md`.
   변경 허용 경로: touches와 같음.

   brief — 왜: 같은 Task를 두 모델로 동시에 돌리려면 Task가 "비교용"임을 저장하고, 경로 배제에서 빠지고, 병합 없이 끝날 수 있어야 한다. 무엇을: `tasks.compare` 열과 `graph.Task.Compare`·`TaskRef.Isolated`·`TaskRef.Pair`, `ReviewPassed`의 비교 Task 허용(running→done), `Isolated`의 touches 배제 제외, 예약 접두사 Goal의 goal-review 생략, `theora-compare-` stop/start 허용. 어떻게: 열 추가는 `allowed` 열과 같은 open 예외, 전이는 `eventStates`·`validateReviewPass`에 조건 하나씩, 스케줄러는 `blockedBy`에 분기 하나.

2. **`compare-engine` — 비교 attempt가 고정 base·arm 모델로 돌고 리뷰 PASS에서 끝난다**
   2-3. 완료 조건:
   - `TestE2ECompareAttemptPinsBaseAndModel` (`core/engine/compare_test.go`, fixture): fixture 저장소에 commit 둘(B0 → B1 = main head). `Compare{base: B0, role: {codex, "arm-a"}}`인 Task → 첫 implement run `base_commit == B0`, worktree가 B0에서 열림, implement 요청 모델이 `arm-a`, review 요청 모델이 fixture의 reviewer, capture에 `capture_sync` note 없음(main은 B1인데도), PASS 뒤 merge run이 없고 Task `done`·`merged_commit == candidate`, remote main head는 B1 그대로, worktree·출력 삭제(`collect`).
   - `TestE2ECompareArmsStartTogether` (`MaxParallelTasks 2`): 쌍 1(`p1-a`,`p1-b`)·쌍 2(`p2-b`,`p2-a`) 등록, touches 모두 같음 → 첫 tick에 쌍 1 둘만 running. `p1-a`가 먼저 끝나 슬롯 하나가 비어도 쌍 2는 시작하지 않고, `p1-b`도 끝나 둘이 비면 쌍 2 둘이 같은 tick에 시작한다. 같은 touches의 보통 Task가 running이어도 비교 Task는 그것에 막히지 않는다. `MaxParallelTasks 1`이면 쌍은 시작하지 않는다 (CLI가 막지만 engine도 멈추지 않는다). `--until p1-a`(또는 `start theora-compare-x/p1-a`)처럼 경계가 쌍의 한쪽만 덮으면 둘 다 시작하지 않고, 경계가 `p1-b`까지 덮으면 둘이 함께 시작한다.
   - `TestE2ECompareFixRound`: review `changes_requested` → round 2 implement(같은 arm 모델) → PASS → done. gate 실패 상한 초과 → 보통처럼 `gate_failed`로 attempt 소모·blocked. a2는 쌍 상대와 무관하게 홀로 시작한다.
   - `TestE2ECompareRestartKeepsPin`: review run 도중 재시작(§17.2 fixture 방식) → 재시작 뒤 attempt 상태에 메타가 있고, `syncOpeningImplement`가 main(B1)을 가져오지 않으며, review 다시 → PASS → merge run 없이 done. PASS 저장 뒤 done 전이 전 재시작도 같은 결과.
   - `TestE2ECompareReviewerFollowsSettings`: 설정 reload(§17.46)로 reviewer 모델을 바꾸면 다음 review run이 새 모델이고 implement는 arm 모델 그대로.
   - 기존 restart·inherit·conflict 테스트 통과. 문서: `docs/core/design/04-execution.md` §4.3-1·§4.3-3·§4.3-6 문장, §4.5 쌍 admission; `17-22-worktree-continue.md`·`17-32-conflict-round.md` 각 한 문장; `docs/design/run-control.md` §2 한 문장. gate exit 0.
   deps: `compare-store`.
   touches: `core/engine/attempt.go`, `core/engine/inherit.go`, `core/engine/inherit_move.go`, `core/engine/capture_sync.go`, `core/engine/head_sync.go`, `core/engine/restart.go`, `core/engine/stages.go`, `core/engine/scheduler.go`, `core/engine/run_control.go`, `core/engine/compare.go`, `core/engine/compare_test.go`, `core/engine/fixture_test.go`, `docs/core/design/04-execution.md`, `docs/core/design/17-22-worktree-continue.md`, `docs/core/design/17-32-conflict-round.md`, `docs/design/run-control.md`.
   변경 허용 경로: touches와 같음.

   brief — 왜: 비교의 전제는 "같은 base, 지정 모델, 병합 없음, 쌍 동시 시작"이고 main head를 읽는 네 지점·재시작·admission이 그것을 모른다. 무엇을: `compareMeta`를 `newAttempt`·`restartAttempt` 둘에서 파싱, `attemptHead`(비교면 base)로 네 지점 치환, `agentSpecWith`의 implementer 분기, `runAttemptStages`의 merge 생략과 `ReviewPassed` 반환, `collect`의 `ReviewPassed` 정리, `admit`의 쌍 단위 시작, `ref`의 `Isolated`·`Pair`. 어떻게: head 조회를 함수 하나로 모아 분기하고, 나머지는 `a.compare != nil` 분기 하나씩. 다른 단계·실패 처리는 그대로 둔다.

3. **`compare-cli` — `theora compare add`가 계획을 Goal로 등록하고 attempt 표가 arm을 보인다**
   2-4·2-5. 완료 조건:
   - `TestCompareAddRegistersInterleavedPairs` (`cmd/theora/compare_test.go`, store fixture + 가짜 catalog): plan 2쌍·arm 2개(`a`,`b`) → Goal `theora-compare-<id>`, Task id·seq 순서가 `p1-a, p1-b, p2-b, p2-a`, 각 Task의 spec·touches·allowed·brief가 원본과 **같고** title이 `[a] <원 title>`, `compare` 메타의 `pair`·`source`, base가 원 Task 병합 attempt의 **성공 merge 직전 마지막 round-1 implement run의 `base_commit`**(fixture 둘: (i) main이 attempt 중 움직여 merge run의 base가 다른 경우 → implement r1의 base, (ii) 같은 attempt 번호에 실패 implement → retry note → 성공 implement가 있는 경우 → 뒤 implement의 base), `role`이 변환된 engine `Role`(첫 항목 + Fallback + ContextTokens). goal-review 없음, issue 0. 생성 카드가 `ParseGoalSpec`을 통과한다 — 24자 id와 12자 arm 둘의 최대 길이 입력에서도 (Goal title `비교 <id>`, Task id `p1-<arm>`).
   - `TestCompareAddRejections`: 중복 id, 25자 id, 13자 arm 이름, arm 1개, 잘못된 역할 목록(빈 배열·중복 모델), 미등록 Task, 병합 attempt 없는 Task, `theora-` Goal의 Task, goal-review Task, 비교 Task, `max_parallel_tasks` < arm 수 → exit 2와 사유. `--all` 등 다른 플래그 거부.
   - `TestAttemptLedgerCompareRows` (`core/store/attempt_ledger_test.go`): 비교 Task의 행에 `source`·`arm`이 있고 마지막 review 성공이면 outcome `passed`; 보통 Task는 빈 `source`·`arm`과 기존 outcome. `retro attempts` 표에 두 열.
   - 문서: `docs/core/design/10-cli.md` 한 줄, `docs/design/attempt-ledger.md` 끝 절. gate exit 0.
   deps: `compare-engine`, `attempt-ledger/attempt-table`.
   touches: `cmd/theora/main.go`, `cmd/theora/compare.go`, `cmd/theora/compare_test.go`, `cmd/theora/run.go`, `cmd/theora/retro.go`, `core/store/attempt_ledger.go`, `core/store/attempt_ledger_test.go`, `docs/core/design/10-cli.md`, `docs/design/attempt-ledger.md`.
   변경 허용 경로: touches와 같음 (`cmd/theora/main.go`는 사용 문구·두 단어 명령·`counts`·`flagAllowed`·dispatch의 `compare add` 분기만, `cmd/theora/run.go`는 역할 목록 하나를 engine `Role`로 바꾸는 함수를 꺼내는 것만).

   brief — 왜: 비교 계획을 사람이 Task JSON으로 손수 만들면 base·모델 변환·인터리브·id 길이를 매번 틀릴 수 있고, 결과 표에 arm이 없으면 비교를 읽을 수 없다. 무엇을: plan.json 검증과 Goal·Task 생성(인터리브, `p<i>-<arm>` id, 메타, parser 통과), `runRoles`의 목록 변환 재사용, attempt 표의 `source`·`arm`·`passed`. 어떻게: `goal add`의 등록 경로(`s.AddGoal`)를 issue 없이 쓰고, 표는 attempt-ledger의 집계에 열 둘과 outcome 규칙 하나를 더한다.

## 5. 하지 않는 것

- 라이브 그림자 attempt(실제 Task와 동시에 다른 모델로 복제) — 비용·스케줄러 복잡도. 오프라인 쌍대로 충분하다고 사용자가 결정.
- 자동 판정·모델 전환·라우터. 판정 룰은 2-6에 사전 등록하고 사람이 읽는다.
- 비교 전용 화면·`compare show`. `retro attempts --json`과 분석 스크립트로 읽는다.
- 쌍 결과를 같은 리뷰어 대화에서 나란히 채점하는 방식 (auto-relay도 셀당 독립 리뷰어 1명이었다).
- 단가 표 (attempt-ledger 5절과 같다).
- 원 Task 사양이 `goal update`로 바뀐 뒤의 시점 복원 — 지금 사양을 복사한다.
- 비교 attempt에 main의 뒤 commit을 가져오는 선택지 — 비교의 전제에 어긋난다.

## 변경 (compare-console)

콘솔은 CLI와 같은 plan 등록 함수를 다시 쓴다. `/compare`에서 모델 arm 둘 이상과 비교 가능한 완료 Task를 골라 등록하고 `/compare/report/<id>`에서 진행 중·완료 보고서를 본다. 위 5절의 비교 전용 화면 제외는 이 변경으로 대체되며 `compare show`는 여전히 만들지 않는다. arm당 fallback 모델 목록은 CLI에서만 입력한다.

보고서는 arm 요약(끝난 실행 전체)·쌍 표(현재 attempt의 마지막 실행)·사전 등록 룰 입력값을 보여 준다. r1 PASS율 차·implement 토큰 비율은 서버 집계값이며, 20쌍 이상·차 15%p 이내·비용 절반 이하의 판정은 사람이 한다. 단가·자동 판정·모델 전환은 없으며 SSE 갱신 때 스크롤을 유지한다.
