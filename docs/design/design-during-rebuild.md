# 재빌드 교체를 기다리는 동안에도 설계 턴을 바로 시작한다 (design-during-rebuild)

새 바이너리가 준비돼 교체를 기다리는 동안에도 엔진은 설계 채팅의 새 턴을 바로 시작한다. 교체는 지금처럼 그 설계 run이 끝난 뒤에 한다. 설계 채팅이 교체 대기 내내 '시작하는 중'에 머무는 일이 없어진다.

이 파일이 이 Goal의 설계 정본이다.

## 0. 결과

**요청 (운영자, 2026-10-16).** 설계 채팅이 '시작하는 중'에서 오래 멈췄다. 운영자: "바이너리 재시작을 한것도 아닌데, 왜 설계가 merge 완료까지 기다릴 필요가 있지? 바이너리 재시작 전후로 자동으로 이어가게 못한다면, 설계 대답까지 기다린 후에 재시작이 되어야 하는게 맞지 않나?"

**관측 (2026-10-16 KST, `.theora/runtime/run.log`, `core.sqlite3`).**
- 00:43:09 `rebuild ready; waiting` (head ba9fb280, runs [5675, 5672]).
- 00:47:35 설계 턴 44(chat 8)가 저장됨.
- 00:48:57 merge 5677이 끝남. 00:49:01 새 바이너리로 엔진 재시작.
- 00:49:04 설계 run 5680 시작. 00:49:32 답변 완료(28초).
- 턴이 저장된 뒤 설계자가 시작하기까지 89초가 걸렸다. 그동안 run이 없으니 실시간 응답 표시에 보일 것이 없었고, 화면은 '시작하는 중'이었다. 교체 대기는 최대 30분(`rebuildWaitCap`)까지 갈 수 있으니, 같은 대기가 그만큼 길어질 수 있다.

**바뀐 뒤.**
- 교체 대기 중인 tick에서도 엔진은 pending 설계 턴의 run을 시작한다. 조건은 지금의 `startDesigner`와 같다: `canStart()`가 참이고 그 chat에 설계자 job이 없다.
- 교체는 지금처럼 설계자 job이 끝날 때까지 기다린다(`readWorkersActive`가 `len(e.designers) > 0`을 본다, `core/engine/rebuild.go:161`). 각 tick은 `checkRebuild`(교체 판정)를 새 설계 run 시작보다 먼저 하므로, 설계 run이 끝나고 다른 조건이 맞으면 다음 턴보다 교체가 먼저 온다.
- 30분 상한에 걸리면 지금처럼 열린 run을 `interrupted`로 두고 교체하며, 새 자식이 그 pending 턴을 다시 시작한다(`TestDesignRunsClosedAtStart`).
- 여러 chat의 설계 run이 겹치면 교체가 그만큼 더 늦어질 수 있다. 상한은 대기 진입 시각(`switching.since`)부터 30분 그대로이고, 상한 검사가 작업 검사보다 먼저라(`rebuild.go:95`) 교체가 끝없이 밀리지는 않는다.
- 시작 오류(store·base 조회 실패)는 지금처럼 Tick 오류로 엔진을 멈춘다(`designer.go:77`, `scheduler.go:339`). 이는 정상 교체가 아닌 기존 오류 종료 경로다.
- 바뀌지 않는 것: 다른 역할의 시작 조건. §17.10-2의 보류 목록(새 attempt, 시작 시 재진입하는 attempt, Maestro, Goal review)과 brief·retro는 대기 중 시작하지 않고, card sync(`scheduler.go:39`)와 curator(`scheduler.go:49`)는 지금처럼 switching 분기 앞에서 돈다.

**확인 방법.**
1. 테스트: 3절의 완료 조건.
2. 착륙 뒤 운영 확인: `rebuild ready; waiting` 다음, 재시작 전에 저장된 설계 턴의 run `started_at`이 재시작 시각보다 앞서는지, 그리고 재시작이 그 run의 `finished_at` 뒤인지 확인한다(`run.log` + `runs`).

## 1. 부족한 것

1-1. **교체 대기 중에는 tick이 admission 전체를 건너뛴다.** `core/engine/scheduler.go` `Tick` 55–57행: `if e.switching != nil { return nil }` 다음에야 `e.admit(ctx)`(58행)가 온다. 설계 턴 시작은 `admit` → `startAncillary`(`scheduler.go:101–115`) → `startDesigner`(`designer.go:29`)에만 있으므로, 교체 대기 내내 설계 턴이 시작하지 않는다.

1-2. **설계 문서와 어긋난다.** §17.10-2(`docs/core/design/17-10-rebuild.md` 10행)는 대기 중 시작하지 않는 것으로 새 attempt, 재진입 attempt, Maestro run, Goal review run만 꼽고 설계 run은 꼽지 않는다. `docs/design/designer-chat.md` 3-1절(109행)은 "재빌드 교체는 brief처럼 이 run이 끝나길 기다린다"고만 적는다. 대기 중 설계 run 시작은 어느 문서도 정하지 않아, 구현이 admission 전체를 막는 쪽으로 남았다. §17.10-4(같은 문서 14행)의 교체 조건 목록은 "Maestro·Goal review·brief·curator 작업이 없다"고 적지만, 코드는 Maestro·Goal review·brief·설계자·retro·card sync를 기다리고(`rebuild.go:161`) curator는 기다리지 않는다(`docs/design/lessons-select.md:36`, `rebuild_curator_test.go:12`). §17.10-6(18행)은 "대기 중에는 새 attempt가 시작하지 않으므로 대기는 진행 중인 사슬의 길이로 끝난다"고 적는다. `docs/design/task-to-main.md` 319행은 역할 구별 없이 "재빌드 대기 중 admission 정지"라고 적는다.

## 2. 설계

**`core/engine/scheduler.go`.** 55–57행을 다음으로 바꾼다.
```go
	if e.switching != nil {
		// Design turns are user-facing; the switch waits for them via readWorkersActive.
		return e.startDesigner(ctx)
	}
```
`startDesigner`는 `canStart()`와 chat별 job 유무를 스스로 본다(`designer.go:29–46`). `e.stopping`이면 tick이 그 전에 끝난다(`scheduler.go:36`). 다른 역할·Task admission은 바꾸지 않는다.

**문서.**
- `docs/core/design/17-10-rebuild.md` 2번 끝에 한 문장을 더한다: "설계 턴(designer-chat)은 대기 중에도 시작한다. 사용자가 기다리는 대화이기 때문이며, 교체는 4의 조건대로 그 run이 끝나길 기다린다."
- 같은 문서 4번 목록의 "Maestro·Goal review·brief·curator 작업이 없다"를 "Maestro·Goal review·brief·설계자·retro·card sync 작업이 없다 (curator는 기다리지 않는다, [lessons-select](../../design/lessons-select.md))"로 바꾼다(코드와 맞춤).
- 같은 문서 6번의 "대기 중에는 새 attempt가 시작하지 않으므로 대기는 진행 중인 사슬의 길이로 끝나지만,"을 "대기 중에는 새 attempt가 시작하지 않으므로 대기는 진행 중인 사슬과 설계 run(2)의 길이로 끝나지만,"으로 바꾸고, 6번 끝에 "설계 run이 겹쳐 대기가 길어져도 상한은 대기 진입 시각부터 센다."를 더한다.
- 같은 문서 4번 끝 문단의 "그동안 늦어지는 것은 교체와 admission뿐이다."를 "그동안 늦어지는 것은 교체와 2에서 보류한 작업의 admission뿐이다."로 바꾼다.
- `docs/design/task-to-main.md` 319행의 "(재빌드 대기 중 admission 정지)"를 "(재빌드 대기 중 Task admission 정지)"로 바꾼다.
- `docs/design/designer-chat.md` 109행 "재빌드 교체는 brief처럼 이 run이 끝나길 기다린다." 뒤에 "교체 대기 중에도 시작한다([design-during-rebuild](design-during-rebuild.md))."를 더한다.

**바꾸지 않는 것.** `checkRebuild`·`switchAttempts`·`readWorkersActive`·`rebuildWaitCap`, `startDesigner` 본문, 다른 역할의 시작 조건, 설계 run의 턴 상한.

## 3. Task

1. **`design-admit` — 교체 대기 중에도 설계 턴을 시작하고 교체는 그 run을 기다린다** — 이 Goal 2절, DESIGN §17.10(재빌드 교체). 부족한 것: 1-1, 1-2. 완료 조건:
   - 새 테스트 `TestRebuildPendingStartsDesignTurn`(`core/engine/designer_test.go`, `newDesignFixture`와 scripted `/designer` provider). 순서와 단언:
     1. `stagedBuild`처럼 열린 gate run을 가진 attempt 하나로 교체를 막고 `f.e.switching`을 세운다. `TestRebuildPendingHoldsAdmission`처럼 시작 가능한 ready Task 하나와 자동 Maestro 대상 Task 하나를 둔다.
     2. 설계 턴을 넣고(`queueDesign`) tick하면: 그 chat의 design run이 하나 생기고(stage `design`, attempt 0, round 1, worktree `designTree(chat)`), `f.e.active`는 막던 attempt 하나 그대로이며, `waitingRuns`에 gate run과 design run이 모두 있다. ready Task의 run과 Maestro run은 생기지 않는다.
     3. 막던 attempt를 치운 뒤(job·active 제거) 설계자가 provider 안에서 기다리는 동안 `f.e.Tick`은 `ErrRestartInto`를 돌려주지 않는다.
     4. 설계자를 풀고 `finishDesigner`로 거둔 뒤, 같은 chat에 두 번째 턴을 넣는다. 다음 `f.e.Tick`은 `ErrRestartInto`를 돌려주고, design run 수는 1 그대로이며, 두 번째 턴의 `RunID`는 0이다(교체 판정이 새 설계 시작보다 먼저다).
   - 기존 `TestRebuildPendingHoldsAdmission`·`TestRebuildPendingWaitsForReadJobs`·`TestRebuildSwitchIgnoresCurator`·`TestEngineStartsDesignRun`·`TestDesignRunsClosedAtStart`가 단언을 바꾸지 않고 통과한다.
   - `docs/core/design/17-10-rebuild.md`(2·4·6번과 4번 끝 문단), `docs/design/designer-chat.md`, `docs/design/task-to-main.md`가 2절의 문장대로 바뀐다(리뷰어가 diff로 확인).
   - 구현자는 실행한 `go test ./core/engine -run 'Rebuild|Design' -count=1` 원문을 보고에 남긴다.
   - 변경 허용 경로: `core/engine/scheduler.go`, `core/engine/designer_test.go`, `docs/core/design/17-10-rebuild.md`, `docs/design/designer-chat.md`, `docs/design/task-to-main.md`. touches: 같은 다섯 경로.

   규칙: 정본은 이 Goal 설계 §2이며 DESIGN §17.10을 읽는다. 식별자·파일·테스트 이름에 DESIGN §3.2 금지어를 쓰지 않는다. 변경 범위는 위 허용 경로다. 구현자는 위 집중 검사를 실행하고 원문을 남기며, 전체 검사는 gate가 담당한다.

Task가 하나라 goal-review는 붙지 않는다.

## 4. 이 Goal 밖

- 교체 대기 중임을 설계 채팅 화면에 표시하는 일. 이 Goal 뒤에는 대기 중에도 설계 턴이 바로 시작하므로 따로 하지 않는다.
- 설계 run을 교체 전후로 끊지 않고 이어 가는 일.
