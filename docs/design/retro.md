# 엔진이 운영 기록에서 개선점을 찾아 카드로 올린다 (retro)

이 파일이 이 Goal의 설계 정본이다.

## 0. 결과

**사용자 요청.** 2026-10-10 "내가 지적하지 않아도 개선점이 드러나게" → 운영 지표 + 회고 run으로 합의. 2026-10-11 결정: 빈도는 사용자 설정(`off`·`12h`·`1d`·`3d`·`7d`, 기본 `1d`, 시각 기본 `09:00`), 카드는 로컬 파일이 정본이고 GitHub issue에 항상 사본, 편집·채택·버림은 설계 담당과 상담, Telegram은 카드마다 문제·개선·효과 세 줄, 지표 표는 콘솔에만, "지금 한 번 실행" 버튼, 꺼져 있던 동안의 기간은 다음 한 번이 모두 본다. 2026-10-14 "retro부터 등록하자" (draft PR #573의 `docs/design/p2-retro.md`를 Task→main 흐름·설계 채팅에 맞춰 다시 쓴 것).

**관측 (2026-10-12 06:00 ~ 2026-10-14 11:30, Task→main 이후).** 개선점은 run 기록 안에 이미 있었고 사람이 찾아야 드러났다.
- curate run 94개가 `internal_error`로 실패했는데 아무 알림이 없었다 (G-132 착륙 전 옛 바이너리; 마지막 4548은 성공). 운영 세션이 DB를 열어 보고서야 알았다.
- candidate gate 실패(line_budget 제외) 중 같은 base·candidate가 다시 돌아 통과한 것이 있었다 — flake 후보. 실패 출력의 `TestPolicyLineBudget`은 8개 Goal에서 나왔다.
- needs_input 9건 중 다음 run까지 178분·211분 걸린 것이 2건, 나머지는 8분 이하.
- 병합된 Task 84개의 중앙값은 0.4시간, 가장 긴 `role-contracts/skill-tool`은 5.7시간(implement 5회, gate 실패 3회).
- line_budget 정지 37회가 Maestro run 46개를 불렀다 — 사람이 23/23 승인을 세어 보고서야 G-141(자동 승인)이 나왔다.
- 2026-10-11 엔진이 06:47에 죽고 16분 동안 알림이 없었다. 지금도 부모가 자식을 다시 띄우지 못하고 끝나면 콘솔 상태만 `stopped`가 되고 Telegram은 조용하다 (`cmd/theora/parent.go:105`, `telegram_notices.go:27`).

**결과.**
- 엔진이 store만 읽어 운영 지표를 계산한다 (LLM·Jev 없음). `theora retro metrics [--since 7d] [--json]`과 콘솔 `운영` 페이지(기간 1일·7일·30일)가 같은 함수를 쓰고, 숫자마다 근거 run으로 간다.
- 설정한 빈도마다 슬롯 밖 `retro` run이 마지막 성공 이후의 지표·리뷰 판정·교훈·지난 카드를 읽고 개선 카드 0~5장을 낸다. 숫자 없는 카드는 기계 검사로 거부된다.
- 카드는 `.theora/retro/cards/<id>.md`가 정본이고 GitHub issue 사본이 따라간다. 받은편지함에 열린 카드가 보이고 카드를 누르면 그 카드로 설계 채팅이 열린다. 그 채팅에서 Goal이 등록되면 카드는 채택, 설계자가 버림을 적으면 버림이 된다.
- retro run이 끝나면 Telegram에 카드마다 문제·개선·효과가 간다 (없으면 "이번 주기에는 제안 없음"과 기간).
- 엔진이 다시 뜨지 못하고 멈추면 Telegram에 바로 알린다.

**확인 방법.** 테스트(2~6절), gate exit 0. 병합 뒤: `theora retro metrics --since 3d`의 값을 운영 세션의 손 SQL과 대조, 콘솔 설정의 "지금 한 번 실행" → retro run 성공 → 받은편지함 카드·issue 사본·Telegram 요약, 카드 하나로 설계 상담을 열어 버림 처리 → issue 닫힘.

## 1. 부족한 것

1-1. 지표가 없다. 위 관측은 운영 세션이 SQL로 손으로 셌다. `tasks`에는 ready·병합 시각이 없고(`updated_at`만) run의 시각·실패·결과에서 계산해야 한다. 근접한 것은 `StageUsage`(`core/store/console.go:36`)뿐이다.
1-2. 시각 기준 주기 작업이 없다. 엔진 tick(`scheduler.go:18`)과 Telegram 60초 ticker뿐이다.
1-3. `runs.stage` CHECK(`core/store/schema.sql:41`)에 `retro`가 없고, `config.Roles`(`core/config/config.go:61`)에 `retro` 역할이 없다.
1-4. 숫자 근거를 검사하며 카드를 받는 도구가 없다 (가까운 형태: curator `submit_digest`의 in-run 검사).
1-5. 받은편지함(`console_snapshot.go:62`)은 DB에서 계산하며 파일 출처 항목이 없다. 설계 채팅은 `POST /design/send`(`console_design.go:158`)로만 열리고, 설계자 도구는 `save_draft`·`reply`뿐이다(`core/agent/designer.go:28`). 등록은 설계자 run 없이 `design_chats.goal_id`를 채운다(`core/store/design_decisions.go:142`).
1-6. issue는 Goal에만 있다. 엔진 `Hosting`(`core/engine/types.go:89`)에는 `CreateIssue`가 없다(`gitops.GitHub.CreateIssue`는 있다, `core/gitops/hosting.go:42`). gh 호출에 자체 timeout이 없다.
1-7. 엔진 정지가 Telegram 후보가 아니고, 부모가 끝날 때 원인이 남지 않는다: `parentExit`가 stop 파일을 소비하고 정리 때 pid를 0으로 쓴다 (`parent.go:152`, `parent_signals.go:43`).
1-8. 구조: `sqlite_tables` 14/14, `core_packages` 11/11 (`theora.budget.json`). 이 Goal은 새 표·열·패키지를 만들지 않는다.

## 2. 운영 지표 (`retro-metrics`, production)

1. **함수.** `core/store`에 `RetroMetrics(ctx, since, until time.Time, shared []string) (Metrics, error)` (`shared` = `config.Limits.SharedPaths`(`limits.shared_paths`), 스케줄러가 쓰는 engine 값과 같다). `Metrics`는 `{since, until, values: map[string]Metric}`, `Metric{Value float64, Runs []int64}` (값은 소수 둘째 자리 반올림, `Runs`는 근거 run id 최대 20개, 오름차순). 이름은 `<지표>` 또는 `<지표>@<대상>`이다. 예약 Goal(`theora-*`)은 8·9에서만 본다. 기간 선택은 지표마다 아래에 적은 대로이며 선택된 대상의 이력은 기간 밖 run까지 읽는다.
2. **완료 시각.** Task의 완료 시각 = 마지막 성공 `merge` run의 `finished_at`, 없으면 마지막 성공 `goal_review` run의 `finished_at`(지적 없는 Goal review는 병합 없이 done, `core/engine/goal_review.go:72`). done이 아니면 없음.
3. **Task** (완료 시각이 기간 안인 Task; 대상 = `<goal>/<task>`): `task_wall_h@` = 그 Task의 첫 run 시작 → 완료 시각. `implement_runs@`, `review_rejected@`(failure `review_rejected` 수), `gate_failed@`(`stage='gate'`이고 failure가 `gate_failed`·`merged_gate_failed`인 run 수; merge run의 같은 failure는 8에서 따로 센다). 집계 `tasks_done`, `task_wall_h.p50`, `task_wall_h.max`. Task별 키는 `task_wall_h` 상위 10개만 낸다 (같으면 Task seq 순).
4. **ready 대기** (첫 `prepare` run 시작이 기간 안인 Task): ready 시각 = max(Task `created_at`, `task_edges`의 모든 dep(같은 Goal·교차 Goal)의 완료 시각). `ready_wait_min@` = 첫 `prepare` 시작 − ready 시각 (0 미만은 0). `Runs`는 그 구간에 진행 중이던(`started_at` ≤ 구간 끝, `finished_at`이 없거나 ≥ 구간 시작) 다른 Task의 run 중, 두 Task의 touches가 `graph`의 스케줄러 판정(`blockedBy`의 shared 제외 + `TouchesOverlap`, `core/graph/ready.go:63`)에 걸리는 것 — 원인 단서이며 판정은 하지 않는다. 그 판정을 `graph.TouchesBlock(a, b []string, shared []string) bool`로 꺼내 `blockedBy`와 같이 쓴다. 집계 `ready_wait_min.p50`·`.max`, Task별은 상위 10개.
5. **대기 구간** (시작이 기간 안인 구간; 끝은 `until`에서 자른다): Task가 멈춘 구간 = failure `needs_input`인 run의 끝, 또는 `result.action='escalate'`인 `maestro` run의 끝(그 run의 `maestro_trigger.kind`가 `parent`면 제외)에서 시작해, 같은 Task의 다음 비-`maestro` run 시작에서 끝난다. 한 구간 안의 needs_input과 escalate는 한 구간이다. 구간 안에 그 Task run에 사람이 푼 note — `by == "human"`인 `operator_answer`(`core/store/actions.go:65`)·`budget_grant`(`core/store/budget.go:47`)·`line_grant`(`core/store/line_budget.go:43`), 또는 `action == "retry"`인 `operator_action`(`actions.go:112`) — 가 있으면 (`operator_message`(Tell)·`update_goal` 같은 기록은 Task를 풀지 않으므로 세지 않는다) 사람 대기, 없으면 Maestro 대기 (Maestro는 `by: "maestro"`, `core/engine/maestro_actions.go:36`). `human_wait_min@<goal>/<task>` 합, `human_waits`, `human_wait_min.sum`, `maestro_wait_min.sum`.
6. **리뷰 반복** (완료 시각이 기간 안인 Task): `review_rounds@` = `review` run 최대 round (2 이상만), `reraises@` = review result `findings[].reraises`가 비지 않은 finding 수 (`core/agent/types.go:152`). 집계 `review_rounds.p50`.
7. **flake 후보** (시작이 기간 안인 gate run):
   - candidate gate = 같은 Task·attempt·round에 그보다 **id가 작은** `merge` run이 없는 gate run (merged-tree gate는 merge run이 열린 동안 돌며 원래 candidate를 행에 남기므로 뺀다, `merge_gate.go:18`; 시각은 초 단위라 같을 수 있어 id로 정한다).
   - `gate_flaky` = failure `gate_failed`인 candidate gate 중, 같은 Task·`base_commit`·`candidate_commit`의 다른 candidate gate가 성공한 것의 수. `Runs` = 그 실패 run.
   - `test_failed_goals@<Test 이름>` = 실패 gate run(candidate·merged 모두) result `output`의 `--- FAIL: <이름>` 줄이 나온 서로 다른 Goal 수 (2 이상만).
8. **병합** (시작이 기간 안인 `merge` run): `merge_failed@<failure>` 수, `merge_wait_min.p50` = 같은 Task·attempt에서 성공 `merge` run보다 id가 작고 `candidate_commit`이 같은 마지막 성공 candidate gate의 끝 → 그 `merge` run 시작 (round를 넘어 찾는다: 리뷰 수정이 candidate를 바꾸지 않으면 엔진이 앞 round gate를 재사용한다, `core/engine/round_stages.go:43`; 그런 gate가 없으면 그 merge는 빼고, 0 미만은 0).
9. **보조 run** (시작이 기간 안): `aux_failed@<stage>` = `curate`·`design`·`watch`·`brief`·`retro`·`goal_review`·`maestro`의 `failed` 수 (0이면 키 없음), `interrupted@<stage>` = 모든 stage의 `interrupted` 수, `tokens_m@<stage>` = input+output 합 / 1e6, `cached_pct@<stage>` = cached / input × 100.
10. **CLI.** `theora retro metrics [--since 7d|36h] [--json]`: `--json`은 `Metrics` 그대로, 아니면 이름순 `이름 값 run목록` 표. `--since` 기본 `7d`, until = 지금. shared는 설정에서 읽는다.

**완료 조건.** `TestRetroTaskMetrics`(기간 전 run을 가진 Task의 wall, 병합 없는 goal-review 완료, 상위 10개 자르기), `TestRetroReadyWait`(교차 Goal dep이 지적 없는 goal-review로 done, shared 경로만 겹치면 `Runs`에 없음), `TestRetroWaitEpisodes`(needs_input 뒤 escalate가 한 구간, 사람의 answer·retry·budget_grant·line_grant는 사람 대기, 사람의 Tell·update_goal만 있으면 Maestro 대기, Maestro answer는 Maestro 대기, parent trigger 제외, 다음 run이 없으면 until), `TestRetroFlakeCandidate`(line_budget·merged gate 제외, 같은 초에 시작한 merge·gate는 id로 구분, merge_wait이 앞 round의 재사용 gate를 찾음, 같은 base·candidate 성공이 있어야 셈, 같은 Test 이름이 두 Goal), `TestRetroAuxFailures`, `TestTouchesBlock`(기존 `blockedBy` 테스트 그대로 통과), `TestRetroMetricsCommand`(--json 왕복, 잘못된 --since 거부). 변경 허용 경로: `core/store/`, `core/graph/`, `cmd/theora/`, `docs/core/design/`. touches: `core/store/retro_metrics.go`, `core/store/retro_metrics_test.go`, `core/graph/ready.go`, `cmd/theora/main.go`, `cmd/theora/retro.go`, `cmd/theora/retro_test.go`, `docs/core/design/10-cli.md`.

## 3. 회고 run (`retro-run`, production)

1. **설정.** theora.json 최상위 `retro` `{"every":"1d","at":"09:00"}` (`config.Retro`; 없으면 기본값, `every` ∈ `off|12h|1d|3d|7d`, `at` = `HH:MM` 로컬). `engine.Settings`에 실어 §17.46처럼 다음 tick부터 적용. 역할 `roles.retro`는 optional (키가 없으면 끔, object는 Maestro 첫 항목의 키별 상속 — `optionalRole`), 콘솔 역할 목록·`agentModel`에 추가.
2. **slot.** grid = 매일 `at` (`12h`면 `at`과 `at`+12h). `slot(t)` = t 이하의 마지막 grid 시각. 순수 함수 `RetroDue(now time.Time, runs []RetroRun, every, at string, loc *time.Location) (due bool, next time.Time)`을 `core/engine`에 두고 콘솔이 같은 함수로 다음 예정을 보인다. `RetroRun{Started, Finished, Status, Trigger}`.
   - 정기 run은 시작 note에 자기 slot을 적는다 (`{"retro_trigger":"schedule","slot":"<RFC3339>"}`). slot은 그 slot의 정기 run이 `succeeded`로 끝났거나 `failed`가 두 번이면 **소비**된다. `interrupted`는 시도가 아니다.
   - 미결 slot P = 마지막 정기 run의 slot이 아직 소비되지 않았으면 그 slot. P가 있으면: 마지막 P run이 `interrupted`면 바로, `failed`면 그 끝 + 1시간부터 due이며 새 run도 slot P를 적는다 (grid를 넘어가도 P를 유지한다).
   - P가 없으면: 기준 A = 마지막 소비된 slot. `next` = A + every 이후의 첫 grid (A가 없으면 `slot(now)` — 켜자마자 한 번). `now ≥ next`면 due이며 새 run의 slot = `slot(now)` (밀린 주기는 한 번만).
   - 수동 실행(`trigger=now`)은 slot이 없고 기준·미결을 바꾸지 않는다.
   - 예: `1d/09:00`, 월 09:00 grid에 엔진이 꺼져 있다가 10:30 시작 → slot 월 09:00 run 성공 → 다음 화 09:00. 월 run이 재시작으로 끊기면 재시작 뒤 slot 월 09:00으로 다시 연다. 실패 두 번이면 화 09:00까지 기다린다.
3. **시작.** `scheduler.go`의 `admit`에서 `startBrief`·`startDesigner`와 같은 자리, `e.ctl.ancillary()`일 때만, 슬롯을 쓰지 않는다. 조건: `roles.retro` 설정 + retro run이 돌고 있지 않음 + (요청 파일 `.theora/retro/run-now`가 있음 → trigger `now`, 또는 `every`≠`off`이고 due → trigger `schedule`). run을 연 직후 trigger note(`schedule`이면 slot 포함, `now`면 `{"retro_trigger":"now"}`)를 쓰고, `now`면 요청 파일을 지운다 (note 뒤에 지우므로 재시작에 요청이 사라지지 않는다; 같은 요청으로 두 번 열리는 것은 실행 중 검사가 막는다).
4. **예약 Goal.** `theora-retro/retro` (store open 때 idempotent, `blocked`·`closed: reserved for retro runs`, `addDesignTask`와 같은 방식). `reservedGoals` 목록·`LatestTaskRuns` 제외 stage에 넣는다. stage CHECK에 `retro`를 더하고 기존 DB는 `runs_rebuild.go`의 둘째 예외(§5)로 다시 만든다.
5. **worktree.** designer와 같은 read-only detached worktree를 main head에 만든다 (designer-tree의 허용 이름에 retro 추가). 도구는 `read_file`·`list_dir`·`search`와 `submit_cards`. run 끝에 worktree를 지운다.
6. **입력 packet.** 기간 = 마지막 성공 retro run(trigger 무관)의 `started_at` 이후 전체 (처음이면 최근 7일) ~ 지금.
   - `# Metrics`: `RetroMetrics` JSON.
   - `# Reviews`: 기간 안 `review`·`goal_review` run의 findings `{run, task, severity, file, summary, reraises}`. 60,000자를 넘으면 오래된 것부터 `file`·`severity`별 개수 줄로 바꾼다.
   - `# Lessons`: `lessonsDir()/digest.md` (`core/engine/curator.go:92`).
   - `# Cards`: 지난 카드 파일 전부의 머리(id·status·goal·reason)와 제목.
   - `# Goals`: done이 아닌 Goal의 id·제목, 최근 30개 Goal id·제목 (겹치는 제안은 그 id를 적게 한다).
7. **`submit_cards`.** 인자 `{cards: [{title, problem, improvement, effect, evidence: [{metric, value}], proposal}]}` 0~5장. 검사(`agent.Spec.CheckCards`, in-run — 거부되면 `tool_error`로 이유를 돌려주고 run이 계속된다): title 1–80자, problem·improvement·effect 각 1–300자, proposal 1–6,000자, evidence 1~10개, 각 `metric`이 입력 Metrics의 키이고 `value`가 그 값과 같다(소수 둘째 자리). 성공하면 run이 끝난다. 빈 배열도 정상이다.
8. **카드 파일.** run 성공 때 엔진이 카드마다 `.theora/retro/cards/R<run>.<n>.md`를 쓴다 (n은 1부터, temp + rename). 형식:
   ```
   status: open
   issue: 0
   synced:
   notified:
   goal:
   reason:
   ---
   # <title>
   **문제.** <problem>
   **개선.** <improvement>
   **효과.** <effect>
   ## 근거
   - <metric> = <value> (runs <id…>)
   ## 제안
   <proposal>
   ```
   머리 6줄 + `---`가 아니거나 파일이 64 KiB를 넘으면 그 파일은 무시하고 WARN 한 줄. 같은 run의 카드가 이미 있으면 다시 쓰지 않는다 (재시작 안전).
9. **계약.** `roles/retro/agent.md` (4,000~16,000자): 관측 → 숫자 → 제안 순서, evidence 없는 주장 금지, 해결책보다 문제를 정확히, 사용자가 겪는 말로 problem을 쓰고 effect는 같은 단위로, 이미 열린 Goal·지난 카드와 겹치면 새 카드 대신 그 id를 proposal에 적는다, 카드는 Task 초안까지(등록은 사용자). `core/agent/packet_test.go` 계약 표에 retro를 넣는다.
10. **문서.** `05-storage.md`(stage CHECK 목록, 예약 Goal `theora-retro`, 카드 파일은 DB 밖), `11-config.md`(`retro`·`roles.retro`), `12-roles.md`(retro 역할), `07-agent.md`(`submit_cards`), `17-11-console.md`의 설정 hot-reload 문단에 `retro`.

**완료 조건.** `TestRetroDue`(12h·1d·7d grid, 첫 실행, 월 10:30 시작 성공 → 화 09:00, 꺼져 있던 3일 뒤 한 번, 실패 뒤 1시간 재시도가 같은 slot·grid를 넘어도 유지, 두 번 실패 뒤 다음 slot, interrupted 뒤 같은 slot으로 바로, 수동 실행은 기준·미결 불변), `TestRetroStartsOnSchedule`(fake clock: `off`·역할 없음·stopped 모드면 없음, 실행 중 두 번째 없음, trigger note), `TestRetroRunNowFile`(요청 파일 → 시작·note 뒤 삭제, 실행 중이면 그대로 둠), `TestRetroCardsValidation`(없는 metric·다른 value·6장·빈 evidence·긴 title 거부, 빈 배열 성공), `TestRetroWritesCardFiles`(형식, 재시작해도 한 벌, 64 KiB 초과 무시), `TestRetroPacketPeriod`(마지막 성공 이후 전체, 60,000자 묶기), `TestRunsStageRetroRebuild`, 계약 테스트. 변경 허용 경로: `core/engine/`, `core/agent/`, `core/store/`, `core/config/`, `core/gitops/`, `cmd/theora/`, `roles/retro/`, `docs/core/design/`. touches: `core/engine/retro.go`, `core/engine/retro_due.go`, `core/engine/retro_packet.go`, `core/engine/retro_test.go`, `core/engine/scheduler.go`, `core/engine/types.go`, `core/engine/stages.go`, `core/agent/retro.go`, `core/agent/loop.go`, `core/agent/packet_test.go`, `core/store/schema.sql`, `core/store/runs_rebuild.go`, `core/store/store.go`, `core/store/design_chats.go`, `core/config/config.go`, `cmd/theora/run.go`, `cmd/theora/settings_reload.go`, `cmd/theora/console_roles.go`, `roles/retro/agent.md`, `docs/core/design/05-storage.md`, `docs/core/design/07-agent.md`, `docs/core/design/11-config.md`, `docs/core/design/12-roles.md`, `docs/core/design/17-11-console.md`. deps: `retro-metrics`.

## 4. 카드 사본·상담·알림 (`retro-cards`, production)

1. **동기화 worker.** 엔진이 소유한 goroutine 하나 (`curator`·`designer` job과 같은 `backgroundJob` 형태, 내부 수명 소유권은 [focused-reading §2](focused-reading.md#2-엔진-작업-수명을-한곳에-둔다) 참조; tick은 worker가 없고 할 일이 있을 때 시작만 하고 `e.mu`를 쥔 채 gh를 부르지 않는다). worker는 카드 파일을 읽어 한 번에 최대 5개의 gh 호출을 하고, 호출마다 30초 timeout context, 끝나면 `Wake()`. 엔진 종료 때 cancel. 카드 파일은 카드별 mutex 아래 temp + rename으로 머리만 바꾼다 (본문 그대로). `Hosting`에 `CreateIssue(ctx, title, bodyFile)`를 더한다 (`gitops.GitHub`에 이미 있음; 엔진 test fake `testHosting`에도).
2. **issue 규칙.** Hosting이 nil이면 tick에서 아래 3항의 로컬 채택 전이만 카드별 mutex 아래 파일에 쓴다. job·`cardCall`·호출 budget·retry map은 없고, 바뀌지 않은 파일은 다음 tick에 다시 쓰지 않는다. hosting on일 때만 카드마다 머리 `(status, notified)`로 정한다:
   - `issue: 0` → `CreateIssue`(제목 `[retro] <title>`, 본문 첫 줄 "로컬 `.theora/retro/cards/<id>.md`의 사본" + 카드 본문) 뒤 `issue`·`synced`(본문 sha256)를 쓴다. issue 제목은 이후 바꾸지 않는다.
   - 본문 해시 ≠ `synced` → `EditIssue` 뒤 `synced` 갱신.
   - `adopted`이고 `notified`가 `adopted`·`closed`가 아니며 그 Goal의 `issue`가 0이 아님 → "Goal <goal> (#<Goal issue>)" 코멘트, `notified: adopted`. Goal issue가 아직 0이면(등록 때 gh 실패, `cmd/theora/goal_issue.go:99`) 코멘트를 미룬다.
   - `adopted`·`notified: adopted`이고 `goal`의 Task가 모두 done → 닫기, `notified: closed` (수명 끝: 이후 코멘트·닫기 없음).
   - `dropped`이고 `notified`≠`dropped` → 사유 코멘트 뒤 닫기, `notified: dropped` (수명 끝).
   - 본문 해시 동기화(위 둘째 줄)는 수명이 끝난 카드에도 계속한다 (닫힌 issue의 본문도 로컬과 같게).
   - gh 실패는 WARN 한 줄, 머리는 그대로 두고 그 카드에 재시도 시각(주입된 Clock 기준 지금 + 5분, 엔진 메모리)을 건다. worker는 재시도 시각이 지난 할 일이 있을 때만 시작하므로 `Wake()`로 tick이 빨라져도 실패한 카드를 다시 부르지 않는다.
3. **채택.** `status: open`이고 `goal`이 빈 카드만 대상이다. 그 카드로 연 상담 채팅(첫 턴 text가 `retro 카드 <id>`로 시작) 중 `design_chats.goal_id`가 채워진 것이 있으면, `registered_at`이 가장 이른 것(같으면 chat id가 작은 것) 하나로 worker가 카드를 `status: adopted`, `goal: <goal_id>`로 바꾼다. `adopted`·`dropped`는 끝 결정이라 worker도 도구도 바꾸지 않는다 (나중에 등록된 다른 상담 채팅은 무시). 등록은 사용자 확인 경로 그대로이며 설계자 run이 필요 없다. store에 `DesignChatGoalsByPrefix(ctx, prefix string) (map[int64]string, error)` 같은 읽기 하나 (새 열 없음).
4. **설계자 도구 `update_card`.** `{id, status?: "dropped", reason?, body?}`: 있는 카드만, 상태 변경은 `status: open`인 카드만, `dropped`는 reason 필요, `body`는 `---` 아래 본문 교체(직렬화한 카드 64 KiB 이하). `adopted`는 받지 않는다 (3이 한다). engine의 `designActions`가 카드별 mutex로 파일을 쓴다 (`SaveDraft`와 같은 경로). designer 계약에 한 문단: 첫 턴이 `retro 카드 <id>`면 첨부된 카드를 근거로 grill하고, 사용자가 버리기로 하면 `update_card`로 사유와 함께 버림을 적는다; 채택은 Goal 등록으로 끝난다.
5. **받은편지함.** `status: open` 카드마다 kind `retro` 항목(제목, 문제 한 줄)을 카드 전체가 버튼 하나인 모양으로 보인다. 카드를 누르면 기존 `POST /design/send`로 새 채팅(chat 0)을 연다 — text `retro 카드 <id>를 상담하자`, 첨부 `<id>.md`(text/plain, 카드 파일 원문, 64 KiB 이하라 첨부 상한 안). 응답의 chat으로 `/design/<chat>`에 간다.
6. **Telegram.** 성공 retro run의 카드마다 후보 하나 (key `retro:<card id>`): "🔁 자가개선 <id> <title>" / 문제 / 개선 / 효과 (최대 약 1,100자, 4,000자 자르기에 걸리지 않음). 카드가 없는 성공 run은 후보 하나 (key `retro:<run>`): "🔁 자가개선: 이번 주기에는 제안 없음 (<기간>)". 배포 전 retro run은 없으므로 기존 바인딩에 옛 알림이 쏟아지지 않는다.

**완료 조건.** `TestRetroCardOpensIssue`, `TestRetroCardEditUpdatesIssue`(본문을 바꾸면 다음 worker에서 edit 한 번, 같으면 호출 없음), `TestRetroCardDropClosesIssue`(여러 tick 뒤에도 코멘트·닫기 한 번), `TestRetroCardAdoptedByRegistration`(상담 채팅 등록 → adopted·코멘트 한 번, Goal done → 닫기 한 번, 이후 tick 호출 없음; 상담 채팅 둘이 등록되면 먼저 등록된 Goal; 버린 카드는 뒤늦은 등록으로 채택되지 않음; Goal issue 0이면 코멘트를 미루고 issue가 생긴 뒤 한 번; 닫힌 카드 본문 수정은 edit 한 번), `TestRetroCardGhFailureRetries`(빠른 실패 뒤 Wake가 와도 5분 전에는 다시 부르지 않음), `TestRetroSyncDoesNotBlockTick`(멈춘 fake gh 동안 tick이 돈다, 종료 때 cancel), `TestDesignerUpdateCard`(없는 id·사유 없는 drop·`adopted`·64 KiB 초과 거부), `TestConsoleRetroInbox`, `TestTelegramRetroSummary`(최대 길이 카드 5장이 각각 잘리지 않음, 카드 없음, 한 번만). 변경 허용 경로: `core/engine/`, `core/agent/`, `core/store/`, `cmd/theora/`, `roles/designer/`, `docs/core/design/`. touches: `core/engine/retro_cards.go`, `core/engine/retro_cards_test.go`, `core/engine/types.go`, `core/engine/scheduler.go`, `core/engine/designer.go`, `core/engine/issue_fixture_test.go`, `core/agent/designer.go`, `core/store/design_chats.go`, `roles/designer/agent.md`, `cmd/theora/console_snapshot.go`, `cmd/theora/console_retro.go`, `cmd/theora/console/console.js`, `cmd/theora/telegram_notices.go`, `docs/core/design/17-11-console.md`, `docs/core/design/17-18-telegram-handoff.md`. deps: `retro-run`.

## 5. 운영 페이지와 설정 카드 (`retro-console`, production)

1. **운영 페이지.** 사이드바 `운영`, 경로 `/ops`. `/api/retro/metrics?since=1d|7d|30d` → `RetroMetrics`. 표 묶음: Task(상위 10), ready 대기, 대기 구간, 리뷰 반복, flake 후보, 병합, 보조 run. 각 숫자의 `Runs`는 Task 화면 링크 `/task/<goal>/<task>?run=<id>`이며, Task 화면이 `run` 쿼리를 받으면 로그 탭에서 그 run을 펼치고 그 위치로 스크롤한다 (예약 Goal run은 링크 없이 id만). 지표가 비면 "기간 안 기록 없음".
2. **설정 카드 "자가개선".** 빈도 선택(`off`·`12h`·`1d`·`3d`·`7d`)과 시각 입력, 바뀌면 자동 저장 (`/settings/retro`, `writeConfig` 경로·revision 검사, 잘못된 값 400). 다음 실행 예정(`RetroDue`의 next), 지난 retro run 결과(시각·trigger·카드 수·실패면 failure). "지금 한 번 실행": `POST /retro/run`이 `.theora/retro/run-now`를 쓰고 엔진을 깨운다; `roles.retro`가 없으면 409 "역할 미설정", 실행 중이면 409 "실행 중". 역할이 없으면 카드에 "역할 미설정"을 보이고 빈도는 저장만 된다.

**완료 조건.** `TestConsoleRetroMetricsAPI`(기간별, 잘못된 since 400), `TestConsoleRetroSettings`(저장·검증·revision 충돌 409, 다음 예정 시각), `TestConsoleRetroRunNow`(파일 생성, 역할 없음·실행 중 409), `TestConsoleTaskRunQuery`(`?run=`이 그 run을 펼침), 페이지 shell 테스트에 `운영`. 브라우저 확인은 병합 뒤 운영 세션이 한다. 변경 허용 경로: `cmd/theora/`, `core/config/`, `docs/core/design/`. touches: `cmd/theora/console_retro.go`, `cmd/theora/console_retro_test.go`, `cmd/theora/console_api.go`, `cmd/theora/console_write.go`, `cmd/theora/console_settings.go`, `cmd/theora/console/console.js`, `cmd/theora/console/views.js`, `cmd/theora/console/index.html`, `core/config/retro.go`, `docs/core/design/17-11-console.md`. deps: `retro-metrics`, `retro-run`, `retro-cards` (같은 콘솔 파일).

## 6. 엔진 정지 알림 (`stop-alert`, production)

1. **원인 기록.** 부모 state(`parentState`)에 `stopped_at`과 `stop_reason`을 더해 `superviseChildren`이 반환하기 직전, pid 정리보다 먼저 쓴다. 다시 시작하면 둘을 지운다. 이유:
   - `user`: stop 파일을 소비했거나(`takeStop`) context가 취소됐다(signal·Ctrl+C, `parent_signals.go:63`).
   - `exit`: 위·아래에 해당하지 않는 모든 비정상 종료 — `failures.retry` 오류, 자식 exit code 2, 새 바이너리 경로 읽기 실패(`parent.go:131`) 등 (기본값).
   - `maestro`: parent Maestro가 restart를 고르지 않았다.
   - `port`: wake 포트 점유로 끝났다.
   run-control(정지·종료·긴급종료)은 부모를 끝내지 않으므로(`cmd/theora/run_control.go:35,135`) 이유에 쓰지 않는다.
2. **알림.** UI 프로세스의 Telegram 후보 "🛑 엔진이 멈췄다": `consoleEngine`이 `stopped`이고 `stopped_at`이 비어 있지 않으며 `stop_reason`이 `exit`·`maestro`·`port` 중 하나일 때 (run.state가 없거나 원인이 없으면 알리지 않는다). key `engine-stopped:<stopped_at>`로 한 번. 본문: 이유, 마지막 exit code, restarts, 멈춘 시각, "콘솔에서 다시 시작". 콘솔 받은편지함에도 같은 조건의 항목 (kind `engine_stopped`).

**완료 조건.** `TestParentRecordsStopReason`(stop 파일·context 취소는 user, retry 오류·exit code 2·잘못된 next 바이너리는 exit, maestro·port, pid 정리 뒤에도 남음, 재시작 때 지움, run-control이 stopped여도 자식 실패는 exit), `TestTelegramEngineStopped`(비정상 → 한 번, 같은 `stopped_at` 두 번째 tick 없음, 다음 정지는 새 알림, user·run.state 없음·원인 없음이면 없음), `TestConsoleEngineStoppedInbox`. 변경 허용 경로: `cmd/theora/`, `docs/core/design/`. touches: `cmd/theora/parent.go`, `cmd/theora/parent_signals.go`, `cmd/theora/parent_test.go`, `cmd/theora/telegram_notices.go`, `cmd/theora/telegram_notices_test.go`, `cmd/theora/console_snapshot.go`, `docs/core/design/17-18-telegram-handoff.md`.

## 7. 하지 않는 것

- 지표 계산에 LLM·Jev를 쓰지 않는다. 지표를 저장하지 않는다 (읽을 때 계산).
- 카드를 Goal로 자동 등록하지 않는다. retro가 설정·역할·예산을 바꾸지 않는다.
- 새 SQLite 표·열·core 패키지 (1-8).
- 콘솔의 카드 편집·채택·버림 버튼 (상담으로 한다). issue 제목 동기화.
- 엔진이 꺼져 있던 동안의 밀린 주기를 여러 번 도는 것.
