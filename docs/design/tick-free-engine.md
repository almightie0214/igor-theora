# 엔진은 주기 없이 사건으로만 깨어난다 (tick-free-engine)

엔진의 주기 tick(`tick_interval`)을 없앤다. 엔진 작업의 실패는 그 작업이 정해진 시간 뒤 자기 재시도를 예약하고, 회고 일정은 다음 시각에 한 번 깨우며, merge 잠금 때문에 미룬 일은 잠금을 놓는 쪽이 깨운다. 사람이 Theora 밖에서 바꾼 것(설정 파일 직접 편집, 다른 곳에서 main에 push, 직접 checkout 등)은 화면 엔진 메뉴의 "다시 확인" 한 번으로 반영한다. 건너뛰는 계정의 10분 주기 사용량 조회를 없앤다.

이 파일이 이 Goal의 설계 정본이다.

## 0. 결과

**관측 (운영 세션, 2026-10-17, main b52fa9e0).**
- 엔진 `Run`은 `Tick` 뒤 `waitTick`에서 wake·`tick_interval` 타이머·ctx 중 먼저 오는 것을 기다린다 (`core/engine/scheduler.go:351`, `wake.go:33`). 기본값은 60s이고(§17.8, 2026-10-07에 5s에서 올림), 운영 설정 파일에는 그 전 값 `"tick_interval": "5s"`가 남아 있어 실측 약 5.6초 간격이다.
- 이미 신호가 있는 것: 작업 완료(attempt `scheduler.go:283`, background worker `background_jobs.go:23`의 `Wake`), 화면·CLI 쓰기(커밋 뒤 wake 포트 접속), provider 장애 백오프(`provider.go:40`의 `wakeAfter`, Run ctx), 정지·긴급 정지·쿼터 새로고침 파일(포트 접속 때 `child_signals.go:45`의 `check`), 회고 수동 실행(파일 기록 뒤 wake, `console_retro.go:163`), merge 성공(잠금 해제 뒤 `merge.go:25`의 `Wake`).
- tick이 대신 들여다보는 것:
  - 회고 카드 동기화 실패 뒤 5분 재시도 — 실패 시각만 기록 (`retro_cards.go:180`).
  - Goal 설계 발행 실패 — 재시도 기한 없이 다음 tick마다 다시 시도 (`goal_branch.go:132`). merge 잠금 때문에 건너뛴 발행도 다음 tick.
  - curator가 merge 잠금 때문에 미룬 시작 — `curateDue`를 다시 넣고 다음 tick (`curator.go:46`).
  - 로컬 main 전진 실패(ref 조회·조상 판정·`AdvanceBranch`, `main_merge.go:124`·`:150`)와 재빌드 판단의 git 오류(`IsAncestor`·`BuildChanged`, `rebuild.go:250`·`:269`) — WARN 뒤 다음 tick.
  - 재빌드 교체 대기 3분 상한 — tick마다 경과 확인 (`rebuild.go:101`).
  - 회고 일정(`every`/`at`) — tick마다 도래 확인 (`retro_admission.go:30`).
  - 인증 정지 해제 — tick마다 auth 파일 mtime 확인 (`provider.go:203`). 화면 로그인은 wake를 보내지만 CLI `theora login`은 보내지 않는다 (`cmd/theora/run.go:105`).
  - 사람이 Theora 밖에서 바꾼 것: 설정 파일 직접 편집(`reloadSettings`), main 직접 push·checkout(`advanceLocal`·`checkRebuild`), 회고 카드 파일 직접 편집. upstream이 있으면 `advanceLocal`은 fetch하지 않고 로컬 `refs/remotes/...`만 읽는다 (`main_merge.go:116`, `gitops/goal_branch.go:13`) — 다른 checkout·컴퓨터의 push는 엔진의 다음 착륙 fetch 때까지 보이지 않는다.
  - 자식의 `AfterTick`에서 건너뛰는 계정 10분 주기 사용량 조회 (§17.39-4, `quota_skip.go:105` `pollDue`, `child_signals.go`의 `poll`). 사용량 거절을 받으면 즉시 조회하는 §17.39-3 동작(`quotaRecheck`, `quota_skip.go:151`)은 별개다.
- briefer 요청의 10분 창(`PendingBriefing`)은 오래된 요청을 거르는 조건일 뿐 깨울 일이 없다.

**사용자 결정 (2026-10-17).**
- tick을 싫어한다. 가능하면 전부 구독형으로 바꾼다.
- 재시도 계열 타이머는 tick의 역할이 아니다. 각자 실패한 때부터 정해진 만큼 뒤에 재시도한다.
- 회고 일정은 스케줄러의 영역이다. briefer 10분 창도 tick의 일이 아니다.
- 10분 조회는 뺀다. 사람이 바꾼 것(충전·리셋권)은 사람이 사용량 새로고침으로 재조회한다.
- CLI `theora login`에 wake를 더한다.
- 사용자가 main에 직접 push한 경우 등 사람이 바꾼 것은 수동 리로드로 반영한다. git ref 감시는 하지 않는다.

**결과.**
1. 엔진은 wake와 ctx만 기다린다. 주기 타이머가 없다. 할 일이 없으면 `Tick`이 돌지 않는다.
2. 엔진 작업의 실패는 실패 시각부터 정해진 시간 뒤 재시도를 하나 예약한다 (`wakeAfter`, 엔진 Run ctx — worker ctx가 끝나도 살아 있고 엔진이 멈추면 취소된다). 그 전에 다른 wake로 `Tick`이 돌아도 기한 전에는 다시 시도하지 않는다. 같은 일에 예약은 하나다.
   - 회고 카드 동기화 실패: 카드별 5분 (지금 값).
   - Goal 설계 발행 실패: Goal별 1분.
   - 로컬 main 전진·재빌드 판단의 git 오류: 1분. 사람이 풀어야 하는 상태(main이 checkout돼 있지 않음, 갈라짐)와 빌드 명령 실패(다음 head에서만 다시 시도, 지금 정책)는 예약하지 않는다.
3. 재빌드가 교체 대기에 들어가면 3분 상한 시각에 깨운다. 회고는 다음 일정 시각에 깨운다 (설정이 바뀌면 다음 `Tick`이 다시 계산한다).
4. merge 잠금(`mergeMu`)을 놓는 모든 경로는 놓은 뒤 `Wake`한다. 그래서 잠금 때문에 미룬 설계 발행·curator 시작은 잠금이 풀린 직후의 `Tick`이 다시 본다. 따로 기다리는 goroutine은 없다.
5. 화면 엔진 메뉴에 "다시 확인"이 있다. 누르면 `POST /engine/reload`가 `reload` 실행 신호 파일을 쓰고 wake한다. 자식은 그 파일을 보면 엔진에 다시 확인을 요청하고, 엔진은 다음 `Tick` 처음에 upstream을 한 번 fetch(로컬 모드는 지금의 따라잡기)한 뒤 평소대로 설정 재로드·main 전진·재빌드·인증 확인을 한다. 엔진이 꺼져 있으면 409.
6. CLI `theora login`은 성공한 뒤 wake를 보낸다.
7. 건너뛰는 계정의 10분 **주기** 조회만 없다. 응답 헤더 갱신, 사용량 거절 시 즉시 조회(§17.39-3), 사용량 새로고침 버튼은 그대로다. 엔진 "다시 확인"은 사용량을 조회하지 않는다 (사용량은 새로고침 버튼).
8. 설정의 `limits.tick_interval`은 없다. 파일에 남아 있으면 엔진이 읽을 때 WARN 한 번을 남기고 그 키만 무시한다 (운영 파일에 5s가 남아 있어 키를 오류로 만들면 재빌드로 교체된 자식이 시작하지 못한다). 다른 모르는 키는 지금처럼 오류다.

**범위 밖.** 화면 push(Goal screen-push — 이 Goal은 그 Goal의 `change-hub`가 착륙해 화면이 tick과 무관해진 뒤 tick과 tick 끝 개행을 지운다). git ref·설정 파일 감시. gate 실행 중 출력. provider 백오프(이미 자기 타이머).

**확인 방법.** 완료 조건 테스트(§2), Task gate exit 0. 착륙 뒤 운영 세션이 엔진이 한가할 때 `run.log`에 1분 동안 활동이 없음을, 다른 clone에서 main에 push한 뒤 "다시 확인"을 눌러 재빌드가 시작되는 것을 남긴다.

## 1. 부족한 것

1. 엔진 작업 실패의 재시도가 자기 기한·예약 없이 tick에 기댄다 (§0의 카드·설계 발행·main 전진·재빌드 판단).
2. 교체 대기 상한과 회고 일정이 자기 시각에 깨우지 않는다.
3. merge 잠금을 놓는 경로 가운데 성공 뒤 말고는 `Wake`하지 않는다 (`merge.go:38-39`의 defer, `task_stop.go:163-164`, `curator_spec.go:67-68`, `curator.go:54`, `goal_branch.go:147`).
4. 사람이 바꾼 것을 반영할 수동 리로드가 없고, upstream이 있으면 엔진은 착륙 밖에서 fetch하지 않는다.
5. CLI `theora login`이 wake를 보내지 않는다.
6. `waitTick`이 `tick_interval` 타이머를 기다리고, 설정·DESIGN이 그 키를 정의한다 (`core/config/config.go:83`·`:130`·`:367`, `core/engine/types.go:143`, `cmd/theora/run.go:372`, DESIGN §4·§11·§17.8).
7. 자식의 10분 주기 사용량 조회가 tick 끝에 붙어 있다.

## 2. Task

### own-wakeups — 엔진 작업의 재시도·상한·일정이 스스로 깨운다

읽을 것: 본 설계 §0·§1, DESIGN §4 엔진 tick 단락(`docs/core/design/04-execution.md:119`), DESIGN §3.2(goroutine 규칙, `docs/core/design/03-budgets.md`), DESIGN §17.8, DESIGN §3, `core/engine/wake.go`, `scheduler.go`(`Run`·`runCtx`), `background_jobs.go`, `retro_cards.go`, `goal_branch.go`(`syncGoalDesigns`·`refreshMain`), `main_merge.go`(`advanceLocal`), `rebuild.go`, `curator.go`, `curator_spec.go`, `merge.go`, `task_stop.go`, `retro.go`·`retro_admission.go`·`retro_due.go`, `provider.go`(`wakeAfter` 사용 예).

구현:
- 재시도 예약은 엔진 Run ctx(`runCtx`)로 `wakeAfter`한다. worker ctx를 쓰지 않는다.
- 회고 카드: 실패로 `cardRetry`를 기록할 때 5분 예약 (기존 `cardReady` 기한 검사 그대로).
- Goal 설계 발행: Goal별 다음 시도 시각을 기억하고 그 전에는 건너뛴다. 실패하면 1분 뒤로 정하고 예약한다 (이미 그 Goal에 예약이 있으면 더 만들지 않는다). 성공하면 지운다.
- 로컬 main 전진(`advanceLocal`)과 재빌드 판단(`checkBuildHead`의 `IsAncestor`·`BuildChanged` 오류)의 git 오류: 종류별 다음 시도 시각을 두고 실패하면 1분 예약. 사람이 풀어야 하는 상태(`ErrBranchNotCheckedOut`, 갈라짐 WARN)와 빌드 명령 실패는 예약하지 않는다.
- 재빌드 교체 대기 시작(`switching` 생성) 때 `rebuildWaitCap` 뒤 예약.
- `Tick` 끝에서 회고 다음 일정 시각을 `retroPlan`으로 계산해, 기억한 예약 시각과 다르면 그 시각에 예약한다. 회고가 꺼져 있으면 예약하지 않는다.
- `mergeMu`를 놓는 경로(위 §1-3의 다섯 곳)는 놓은 뒤 `Wake`한다 (예: 놓고 깨우는 작은 메서드 하나로 바꾼다).
- 이 Task에서는 tick이 그대로 돈다 (지금 동작에 깨우기만 더한다).
- DESIGN §4 tick 단락에 각 재시도·일정·잠금 해제가 스스로 깨운다고 적는다.
- production 약 90줄. 전체 검사는 gate가 한다. implementer는 `go test ./core/engine -run 'Wake|Retro|Card|Design|Curator|Rebuild|Main' -count=1`만 돌린다.

완료 조건 테스트 (`core/engine/own_wakeups_test.go`, 새; 가짜 Clock, `tick_interval`을 아주 길게):
- `TestCardRetryWakes`: 카드 동기화 실패 → worker가 끝난 뒤에도 5분 예약이 살아 있어 가짜 시계 5분 진행 → 다시 시도. 엔진을 멈추면 예약이 취소된다 (멈춘 뒤 시계를 진행해도 시도 없음).
- `TestDesignPublishRetryWakes`: 발행 실패 → 중간에 `Wake`를 여러 번 보내도 1분 전에는 다시 시도하지 않고, 1분에 한 번 다시 시도한다. 예약은 하나다.
- `TestMergeUnlockWakes`: merge 잠금 중 설계 발행·curator가 미뤄짐 → 잠금을 놓으면 곧바로 둘 다 다시 시도된다 (실패한 merge 경로 포함).
- `TestMainAdvanceRetryWakes`: `AdvanceBranch` 일시 오류 → 1분 뒤 다시 시도해 전진한다. main이 checkout돼 있지 않으면 예약하지 않는다.
- `TestRebuildWaitCapWakes`: 교체 대기 시작 → 가짜 시계 3분 → 교체가 시작된다.
- `TestRetroScheduleWakes`: `every 1d at 09:00`, 지금 08:59 → 가짜 시계 1분 → 회고 run이 시작된다.

변경 허용 경로: `core/engine/wake.go`, `core/engine/scheduler.go`, `core/engine/types.go`, `core/engine/retro_cards.go`, `core/engine/goal_branch.go`, `core/engine/main_merge.go`, `core/engine/rebuild.go`, `core/engine/curator.go`, `core/engine/curator_spec.go`, `core/engine/merge.go`, `core/engine/task_stop.go`, `core/engine/retro.go`, `core/engine/own_wakeups_test.go`(새), `docs/core/design/04-execution.md`, `docs/core/design/03-budgets.md`.
touches: `core/engine/wake.go`, `core/engine/retro_cards.go`, `core/engine/goal_branch.go`, `core/engine/main_merge.go`, `core/engine/rebuild.go`, `core/engine/merge.go`, `core/engine/retro.go`. deps: 없음.

brief — 왜: 엔진 작업 실패의 재시도·교체 상한·회고 일정·잠금으로 미룬 일이 자기 신호 없이 주기 tick이 들여다보길 기다린다. 무엇을: 실패한 일이 실패 시각부터 정해진 시간 뒤 자기 재시도를 하나 예약하고, 상한·일정은 자기 시각에, 잠금을 놓는 쪽은 놓은 뒤 깨운다. 어떻게: 엔진 Run ctx의 `wakeAfter`와 일별 다음 시도 시각, 잠금 해제 뒤 `Wake`.

### manual-reload — 수동 리로드, CLI 로그인 wake, 10분 주기 조회 제거

읽을 것: 본 설계 §0·§1, DESIGN §17.11 엔진 메뉴 단락, DESIGN §17.39-3·-4(`docs/core/design/17-39-credits.md`), DESIGN §3, `cmd/theora/console_lifecycle.go`(`/engine/stop`·`/quota/refresh`), `cmd/theora/console_write.go`(쓰기 경로 목록), `cmd/theora/ui.go`(경로·메서드 표), `cmd/theora/console/console.js`(엔진 메뉴, 약 `:670`), `cmd/theora/parent_signals.go`(`writeRuntimeSignal`), `cmd/theora/child_signals.go`(`check`·`poll`·`due`), `cmd/theora/run.go`(`authenticate`), `cmd/theora/main.go`, `cmd/theora/quota_skip.go`(`pollDue`), `core/engine/scheduler.go`(`Tick`), `core/engine/goal_branch.go`(`refreshMain`), `core/engine/main_merge.go`(`advanceLocal`), 그리고 `cmd/theora/quota_poll_test.go`, `account_key_test.go`, `wake_test.go`.

구현:
- 엔진: 다시 확인 요청을 받는 메서드 하나(플래그). `Tick`은 플래그가 있으면 처음에 지우고 `refreshMain`으로 upstream을 한 번 fetch(로컬 모드는 따라잡기)한 뒤 평소대로 진행한다. fetch 실패는 WARN으로 남기고 나머지 확인은 한다.
- 자식: `check`가 `reload` 실행 신호 파일을 지우면 엔진의 다시 확인 메서드를 부른다 (`quota`와 같은 방식).
- `POST /engine/reload`: 엔진이 켜져 있으면 `reload` 신호 파일을 쓰고 `connectProjectWake` 뒤 200, 꺼져 있으면 409 "엔진이 꺼져 있다". 쓰기 경로 목록·메서드 표에 더한다.
- 엔진 메뉴에 "다시 확인" 항목: 누르면 `/engine/reload`를 부르고 토스트 "엔진이 설정·main·인증을 다시 확인합니다"를 띄운다.
- CLI `theora login`은 `authenticate` 성공 뒤 `connectProjectWake(project, "")`를 부른다 (엔진이 없으면 접속 실패 무시).
- `pollDue`·자식 `poll`·`serveChild`의 `due` 인자와 호출을 지운다. 쿼터 새로고침 파일 신호와 `quotaRecheck`는 그대로다.
- 테스트: `quota_poll_test.go`의 10분 주기 조회 단언은 지우고 "주기 조회 없음"으로 바꾼다. `account_key_test.go`·`wake_test.go`에서 `due`·`poll`을 쓰던 부분은 새 계약에 맞추되 수동 새로고침, API 키 계정 제외, 프로젝트별 wake 격리 검증은 남긴다.
- DESIGN §17.39-4를 "주기 조회 없음, 충전·리셋권은 사용량 새로고침으로 반영"으로 바꾸고, §17.11 엔진 메뉴에 "다시 확인"(fetch 포함)을 적는다.
- production 약 70줄. 전체 검사는 gate가 한다. implementer는 `go test ./cmd/theora -run 'Lifecycle|Engine|Quota|Login|Child|Wake|AccountKey' -count=1`과 `go test ./core/engine -run 'Reload' -count=1`만 돌린다.

완료 조건 테스트:
- `TestReloadFetchesUpstream` (`core/engine`): upstream만 새 commit으로 전진한 fixture에서 다시 확인 요청 + `Wake` 한 번 → fetch 뒤 새 head를 보고 재빌드 판단(또는 main 전진)이 일어난다. 요청 없는 `Wake`는 fetch하지 않는다.
- `TestEngineReloadRoute` (`cmd/theora`): 엔진이 켜져 있을 때 `POST /engine/reload` → 200, `reload` 신호 파일과 wake 접속 한 건. 꺼져 있으면 409.
- `TestLoginWakesEngine` (`cmd/theora`): 가짜 로그인 성공 뒤 wake 접속 한 건. 실패하면 없음.
- `TestNoSkippedAccountPoll` (`cmd/theora`): 건너뛰는 계정이 있어도 자식이 주기 조회하지 않는다. 쿼터 새로고침 파일 신호에는 조회한다.
- 콘솔 정적 검사: 엔진 메뉴에 "다시 확인"과 `/engine/reload`.

변경 허용 경로: `core/engine/scheduler.go`, `core/engine/types.go`, `core/engine/reload_test.go`(새), `cmd/theora/console_lifecycle.go`, `cmd/theora/console_write.go`, `cmd/theora/ui.go`, `cmd/theora/console/console.js`, `cmd/theora/console/views.js`, `cmd/theora/child_signals.go`, `cmd/theora/run.go`, `cmd/theora/main.go`, `cmd/theora/quota_skip.go`, `cmd/theora/manual_reload_test.go`(새), `cmd/theora/quota_poll_test.go`, `cmd/theora/account_key_test.go`, `cmd/theora/wake_test.go`, `docs/core/design/17-39-credits.md`, `docs/core/design/17-11-console.md`.
touches: `core/engine/scheduler.go`, `cmd/theora/console_lifecycle.go`, `cmd/theora/console/console.js`, `cmd/theora/child_signals.go`, `cmd/theora/quota_skip.go`, `cmd/theora/run.go`. deps: 없음.

brief — 왜: tick이 없어지면 사람이 밖에서 바꾼 것을 반영할 길이 필요하고(upstream push는 fetch 없이는 보이지 않는다), CLI 로그인은 엔진을 깨우지 않으며, 10분 주기 조회는 사람이 한 충전을 폴링으로 알아내는 일이다. 무엇을: 엔진 메뉴 "다시 확인"(fetch 한 번 + 평소 확인), CLI 로그인 뒤 wake, 10분 주기 조회 제거. 어떻게: `reload` 신호 파일 → 엔진 다시 확인 플래그 → `Tick` 처음의 `refreshMain`, `authenticate` 성공 뒤 wake 접속, `pollDue` 경로 삭제.

### no-tick — 엔진의 주기 tick을 없앤다

읽을 것: 본 설계 §0·§1, DESIGN §4 tick 단락, DESIGN §11 config(`docs/core/design/11-config.md`), DESIGN §17.8(`docs/core/design/17-08-wake.md`), DESIGN §3, `core/engine/wake.go`(`waitTick`), `core/engine/scheduler.go`(`Run`), `core/engine/types.go`, `core/config/config.go`, `cmd/theora/run.go`, 그리고 `TickInterval`을 쓰는 테스트들.

구현:
- `waitTick`은 wake·ctx만 기다린다. `Limits.TickInterval`과 config `limits.tick_interval`, `run.go`의 대응, 설정 출력 목록(`config.go:367`)을 지운다.
- 자식 `AfterTick`의 `port.tick()`(tick 끝 개행)과 `wakePort.tick`을 지운다. screen-push `change-hub` 이후 화면은 이 개행을 쓰지 않는다. 엔진 연결은 UI의 켜짐·꺼짐 표시용으로 남는다.
- 지금 실행 중 닫힌 wake 연결을 정리하는 유일한 경로가 `wakePort.tick`의 쓰기 실패다. 그래서 `wakePort.serve`가 접속마다 읽기 goroutine을 두고, EOF·읽기 오류면 그 연결을 닫고 `clients`에서 뺀다 (CLI·UI의 단발 wake가 쌓이지 않게). UI의 지속 연결은 그대로 남는다.
- UI의 옛 판본 보조(screen-push `change-hub`가 둔, tick 개행마다 그 출처를 다시 만드는 분기)를 지운다. 엔진 연결이 붙거나 끊길 때 다시 만드는 것은 남긴다.
- spec 전제: 이 Task 착륙 전에 운영 세션이 모든 프로젝트의 `theora run` 부모·자식이 screen-push `change-hub` 이후 판본인지 `theora status`로 확인한다 (옛 판본 쓰기는 보조가 사라지면 알림이 없다). implementer는 이 확인을 대신하지 않는다.
- config는 파일에 `limits.tick_interval`이 있으면 읽을 때 WARN 한 번("tick_interval은 쓰이지 않는다: limits에서 지운다")을 남기고 그 키만 무시한다. 다른 모르는 키는 지금처럼 오류다.
- 테스트가 tick 간격에 기대던 곳은 명시적 `Wake`나 가짜 시계 진행으로 바꾼다 (준비 부분만).
- DESIGN §4·§11·§17.8에서 tick 간격을 지우고 "wake로만 깨어난다"로 고친다. §11의 config 예시 JSON에서 키를 지운다 (`TestConfigDefaultsMatchDesign`가 파싱한다).
- production 약 30줄(대부분 삭제). 전체 검사는 gate가 한다. implementer는 `go test ./core/config -count=1`, `go test ./core/engine -run 'Wake|Tick|Run' -count=1`만 돌린다.

완료 조건 테스트:
- `TestEngineIdleWithoutWake` (`core/engine`): 할 일 없는 엔진이 가짜 시계 10분 동안 `Tick`을 다시 돌지 않는다. `Wake` 한 번에 `Tick` 한 번.
- `TestWakePortSendsNoTickByte` (`cmd/theora`): 자식이 `Tick`을 돌아도 wake 포트 클라이언트는 바이트를 받지 않는다.
- `TestWakePortDropsClosedConns` (`cmd/theora`): 단발 접속·닫기를 100번 해도 `clients`에 남는 연결이 없고, 지속 연결 하나는 남아 끊김을 알 수 있다.
- `TestConfigIgnoresTickInterval` (`core/config`): `limits.tick_interval`이 있는 파일은 로드에 성공하고 WARN 한 번을 남기며, 다른 모르는 키는 오류다.
- `TestConfigDefaultsMatchDesign`이 키 없이 통과한다.

변경 허용 경로: `core/engine/wake.go`, `core/engine/scheduler.go`, `core/engine/types.go`, `core/config/config.go`, `core/config/config_test.go`, `cmd/theora/run.go`, `cmd/theora/child_signals.go`, `cmd/theora/wake.go`, `cmd/theora/wake_test.go`, `cmd/theora/console_events.go`, `cmd/theora/change_hub_test.go`, `core/engine/no_tick_test.go`(새), `docs/core/design/04-execution.md`, `docs/core/design/11-config.md`, `docs/core/design/17-08-wake.md`.
touches: `core/engine/wake.go`, `core/engine/types.go`, `core/config/config.go`, `cmd/theora/run.go`, `cmd/theora/wake.go`, `cmd/theora/console_events.go`, `docs/core/design/11-config.md`. deps: `own-wakeups`, `manual-reload`, `screen-push/change-hub`.

brief — 왜: 화면 신호가 커밋으로 옮겨 가고 재시도·일정이 스스로 깨우게 되면 주기 tick은 아무 일도 하지 않으면서 엔진 전체를 돈다. 무엇을: 엔진은 wake로만 깨어나고 `tick_interval` 설정이 없어진다. 어떻게: `waitTick`의 타이머와 설정 키를 지우고, 파일에 남은 키는 WARN 뒤 무시한다.

## 3. 설계 리뷰 네 질문

1. 엔진 밖 행위자: 사람이 설정 파일을 직접 고치거나 다른 곳에서 main에 push하면 다음 내부 사건이나 "다시 확인"까지 반영되지 않는다 (사용자 결정). "다시 확인"은 upstream을 fetch하므로 다른 checkout·컴퓨터의 push도 반영한다. 인증 정지는 화면 로그인·CLI 로그인·"다시 확인"으로 풀린다.
2. 엔진 자기 수정: 세 Task 모두 `core`·`cmd/theora` 변경이라 착륙마다 재빌드된다. `no-tick`은 마지막에 착륙하며 그 전까지 tick은 그대로 돈다. `no-tick` 착륙 뒤 교체된 자식은 운영 설정의 `tick_interval`을 WARN 뒤 무시하므로 시작이 막히지 않는다.
3. 전환: DB는 그대로다. 운영 설정 파일의 `tick_interval`은 착륙 뒤 운영 세션이 지운다 (WARN을 없애는 정리, 없어도 동작한다).
4. 다른 Goal: screen-push의 `change-hub`가 화면을 커밋 알림으로 옮긴다 (tick 끝 개행은 옛 UI를 위해 남겨 둔다). 그 전에 tick을 없애면 화면이 멈추므로 `no-tick`이 그 Task에 cross-goal로 의존하고, tick과 함께 tick 끝 개행도 지운다 (screen-push를 먼저 등록한다). G-193 console-standard의 남은 Task가 `console.js`를 touches로 가지므로 `manual-reload`도 `console.js`를 touches에 넣어 파일 대기가 순서를 정한다.
