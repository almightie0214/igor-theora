---
description: 감독 부모와 엔진 자식, 홈 단일 엔진 호스트, wake, Goal 완료 때의 재빌드와 시간 상한 없는 교체 대기, 부모의 후보 바이너리 수용과 복귀 없음, 공유 설정 판본, UI 수명을 설명한다
---

# 엔진 프로세스와 바이너리 교체

정본은 `docs/core/design/15-engine.md`(§15)다. 이 페이지는 프로세스 경계를 요약하고 구현 위치를 가리킨다. Task 단계 자체는 [[task-lifecycle]]을 본다.

## 부모·자식·UI

- `theora run`은 홈 `~/.theora`에서 등록 프로젝트 전체를 맡는 **foreground 감독 부모**다. 같은 바이너리를 `run --child ...`로 띄워 기다린다 (`cmd/theora/parent.go`의 `launchChild`, `runChild`). 부모는 프로젝트 Store·worktree를 만지지 않는다.
- **자식**이 호스트 하나를 만들어 등록 프로젝트마다 `engine.Engine`을 들인다 (`cmd/theora/engine_host.go`, `engine_host_slots.go`). Store·Git·gate·worktree·병합은 프로젝트 엔진이, provider·계정 상태·설정 판본·동시 Task 한도·바이너리 교체는 호스트가 소유한다.
- **UI**(`theora ui`, 기본 `127.0.0.1:7470`)는 엔진과 별개 프로세스라 엔진이 꺼져도 조회·설정이 된다 ([[console-ui]]). 기기 푸시 알림의 사건 감시와 발신도 이 UI 프로세스가 소유해 엔진이 꺼져도 계속된다 (`cmd/theora/ui_lifecycle.go`의 `serveConsoleControl`이 `watchNotices`를 띄우고 UI 종료 때 합류한다, [[push-notifications]]).
- 소유권은 OS 파일 잠금이 정한다. 부모는 `parent.lock`, 자식은 `engine.lock`을 `codex.TryLockFile`로 기다리지 않고 얻는다. pid나 파일 존재로 배타 소유를 판정하지 않는다.
- 엔진 초기화(`Engine.Reset` → `resetTasks`, `core/engine/reset.go`)는 `validateDeps`와 `mainRemote`(upstream 확인) 뒤 임시 정리 → 자산 상태 → 보조 run 초기화 → 멈춘 비교 arm 중단 → 실행 중 Task 재진입 → 통합 준비 → `resetTaskQuestions` 순이고 어느 단계 오류든 그대로 돌려줘 `e.reset`이 서지 않는다. 그러면 Task·채팅 admission이 시작되지 않고 원인이 풀린 뒤 다음 Tick의 초기화가 다시 시도한다. 예전에는 이 앞에 `Store.ActivateTaskInputs`·`ActivateAttemptChoices`(입력·실패 판단 표식을 1로 확정)가 있었으나 표식과 호출이 `cleanup-store`에서 사라졌다 ([[storage-sqlite]]의 "지워진 입력 활성화 표식").
- 냉기동은 사람이 켠 부모가 표시를 넘긴 첫 자식에서만 실행 선택·자동시작을 비우고 generation을 올린다. 호스트의 `resetColdStart`가 프로젝트마다 `.theora/data/execution-control.lock`을 잡고 `writeChildControl` → `Store.ResetExecution` 한 번을 하며, `--start`이면 이어서 프로젝트 전체 시작을 선택한다(`writeExecutionColdStart`). 자동 교체와 실패 재시도는 선택을 그대로 둔다. DB가 어떤 판본이든 같은 길이며 실행 계약 번호 판정·활성화·백업·공유 UI 확인은 없다 (`cmd/theora/child_start.go`, `engine_host.go`). 자세한 이유는 [[exec-control-selection]].

## 자식 종료 코드

0이면 부모도 종료, 2(인자·설정 오류)도 재시작 없이 종료, 3은 교체 요청이다. 사람의 긴급종료 신호(`runtime/halt`)와 그에 따른 exit 3 재기동은 없어졌다. 진행 중 Task를 끊는 사람의 명령은 사용자 정지뿐이다 ([[exec-control-selection]]). 교체 요청이면 부모가 `<bin>.new` 후보를 `<bin>`으로 옮기고 같은 경로로 다시 띄운다(`parentReplacement.accept`, `cmd/theora/parent_binary.go`). 후보가 없거나 수용에 실패하면 요청한 바이너리로 계속한다. 이름 바꾸기가 중간에 실패할 때만 즉시 원래 파일을 되살린다. 교체 직전의 파일은 `<bin>.old-<revision 12자>`로 남기고 새 자식이 10초 동안 살아 있으면(`launchChild`의 steady 콜백) 락 아래서 지운다(`cleanBinary`, 지우지 못하면 다음 정리에 맡긴다). 정리는 잠금을 기다리지 않는다(다른 감독자가 진행 중인 교체에 이전 이미지를 쓸 수 있다는 것이 `cleanBinary` 주석의 이유다). 그 밖의 종료는 10초 뒤 같은 바이너리로 다시 띄운다. **이전에 두었던 두 장치는 없다**(`drop-binary-fallback`): 교체한 바이너리가 빠른 실패 구간에 죽으면 직전 바이너리로 되돌리는 복귀와, 복귀한 호스트가 `replace-<head 12자>` 수정 Goal(Task `startup-fix`)을 등록·선택하는 일(`child_startup_goal.go`)이 저장소에 없고 `restart_failing` 기록도 없다. 이제 실패하는 새 바이너리는 자동으로 이전 것으로 돌아가지 않고 10초 간격의 재시도를 반복한다(사람이 내용을 고치는 일은 이 코드가 대신하지 않는다). 재시작 횟수는 `parent.state`의 `Restarts`로 계속 기록된다. 부모 코드 변경은 사람이 부모를 재시작해야 한다. 이 Goal의 설계 `docs/design/cleanup-engine.md`는 읽지 못했고 위는 현재 코드에서 확인한 사실이다.

## wake

엔진은 버퍼 1의 wake 채널과 context 취소만 기다린다. 중복 wake는 하나로 합친다. `Engine.Wake`는 관리 Tick용 `wake`와 별개인 채팅 루프용 `chatWake`에 각각 신호를 넣으므로 한쪽이 상대 신호를 소비하지 않는다. `Run`은 `Reset` 뒤 채팅 루프를 따로 띄워 관리 Tick이 `e.mu` 아래 오래 걸려도 새 채팅의 provider 요청이 시작된다 (`core/engine/chat_dispatch.go`, [[chat-standby]]). 호스트의 `Wake`도 시작된 프로젝트 엔진에 순회·교체 판정을 거치지 않고 직접 전달한다. 시각이 정해진 일(backoff 만료, 설계/위키 게시 재시도 1분, 로컬 main 전진 오류 1분, 재빌드 판정 Git 오류 1분 등)은 스스로 wake를 예약한다 (`core/engine/wake.go`, `scheduler.go`). 외부 신호는 홈 `runtime/execution.json`의 loopback endpoint로 들어온다 (`cmd/theora/execution_endpoint.go`, `wake.go`). 화면 변경 신호는 별도 허브(`change_hub.go`, `core/store/changes.go`)로 UI에 전달된다.

## 재빌드와 교체

- 실행 바이너리 revision을 가진 등록 소스 프로젝트가 있을 때만 자동 재빌드가 켜진다 (`core/engine/rebuild.go`). 빌드는 **교체 시점 병합**이 있을 때만 한다. 교체 시점 병합은 비교 arm이 아닌 done Task의 `merged_commit` 가운데 그 Task의 Goal이 done이고, 판정 head에서 도달하지만 마지막 빌드 시도 revision에서는 도달하지 않으면서 그 revision과의 `BuildChanged`(`core`·`cmd/theora`·`go.mod`·`go.sum`·`contracts.go`·`AGENTS.md`·`roles` tree 차이, docs만 바뀌면 거짓)가 참인 것이다 (`unbuiltSwitch`). 그래서 Task 병합마다가 아니라 Goal이 끝날 때 한 번 빌드·교체한다. 예전에는 Task가 선택하는 `switch_on_merge`도 빌드 시점이었고 그 선행의 후속은 실행 바이너리가 병합을 포함해야 시작했지만 `drop-runtime-revision-gate`가 둘 다 지웠다(아래 "지워진 장치" 참고). 빌드는 판정 head 전체이므로 그 사이 들어온 다른 Goal의 중간 병합도 함께 반영된다. 판정은 store(`tasks.merged_commit`·`compare`·Goal 상태)와 Git, 마지막 시도 revision(재시작 뒤에는 자기 revision)만으로 다시 만들 수 있어 따로 저장하는 상태가 없다. 진행 중 Goal의 중간 병합은 빌드도 교체 차단도 일으키지 않는다. `merged_commit`에는 통합하지 않은 비교 후보도 적히므로 비교 제외와 head 도달 집합 교차를 함께 쓴다. 병합 없는 Goal review pass도 head는 그대로지만 완료 저장 뒤 `Wake`해(`core/engine/goal_review.go`) 같은 판정을 다시 한다.
- **미처리 완료만 일괄 선별한다.** `schedule`은 `admit` 전에 `checkRebuild`를 호출하고, 호스트 `CanSwitch`도 `prepareBuild` → `checkBuildHead` → `unbuiltSwitch`를 공유한다 (`core/engine/scheduler.go`, `core/engine/rebuild.go`). `Git.CommitsBetween(buildTried, head)`가 head에서 도달하되 마지막 시도에서 도달하지 않는 commit을 한 번 읽고, 엔진은 그 집합과 Task의 `merged_commit`을 교차한 뒤 해당 후보에만 `BuildChanged`를 호출한다. 실제 Git 구현 `core/gitops/ancestor.go`는 두 전체 commit ID를 검증하고 `rev-list head ^revision --`를 실행해 갈라진 계보와 merge의 모든 부모를 포함한다. 이미 포함된 과거 Task가 늘어도 Task마다 Git 조상 조회를 반복하지 않지만, 미처리 후보별 `BuildChanged`와 이력 집합·Task 순회는 남는다.
- **최종 tree나 head 캐시로 교체 시점을 대체하지 않는다.** 완료 commit 이후 코드가 되돌려져 최종 head의 빌드 차이가 없어도 완료 시점의 차이는 빌드를 요구할 수 있다. 문서만 바뀐 head는 `buildTried`를 소비하지 않고, 같은 head에서도 Goal 완료 상태를 다시 확인한다. 일괄 조회나 후보 차이 조회 오류는 부분 결과를 쓰지 않고 WARN과 1분 예약 재시도로 처리하며 context 취소는 반환한다 (`checkBuildHead`, `buildWarning`). `core/engine/contract_rebuild_goal_test.go`는 완료 이력 1개와 1,200개에서 첫·반복 Tick과 `CanSwitch`의 호출 수, 첫 admission 및 완료 뒤 되돌림을 단언한다. `core/engine/contract_rebuild_git_test.go`는 조회 오류·기한 전 중복 억제·재시도와 취소를, `core/gitops/smoke_fixture_test.go`는 실제 Git 도달 가능성과 오류를 검증하는 계약이다. 이 위키에서 테스트를 실행하지는 않았다. 설계의 지연 조사에서도 별도 재현과 실제 전체 시작 시간의 함수별 귀속은 구분한다 (`docs/design/rebuild-admission.md`).
- 빌드는 소스 프로젝트의 detached `.theora/worktrees/build`에서 `go build -trimpath -o <bin>.build -ldflags "-X ...engine.BuildRevision=<head> -X ...config.BuildSourceRoot=<build checkout>" ./cmd/theora`로 `<bin>.build`를 만들고 `<bin>.build version`이 head를 담고 있는지 확인한 뒤 `<bin>.new`로 게시한다(`buildCommands`, 인자를 만드는 준비 함수 없이 고정 argv이고 왜 이 경로에만 루트 링크가 있는지는 [[worktree-build-cache]]). 실패한 head도 마지막 시도로 세어 같은 head를 다시 빌드하지 않고, 이때는 앞선 성공 바이너리로 교체한다.
- **교체는 안전 경계에서만, 시간 상한은 없다.** 호스트(`cmd/theora/engine_host_replace.go`의 `hostReplace.decide`)가 등록 프로젝트 전체의 `LockSwitch`를 잡은 채 각 엔진의 `CanSwitch`를 불러, 모두 참일 때만 `CancelSwitch`로 교체를 확정한다. 이전의 3분 상한·`forced` 판정·run.state rebuild의 `deadline`은 모두 사라졌다. 조건은 하나다: 모든 attempt가 안전하고(열린 implement 또는 `held`), 이어 가지 못하는 background 일이 없으며, 빌드 중이 아니고, 처리 안 한 교체 시점 병합이 없을 때다 (`canSwitchJobs`, `canSwitchAttempt`, `readWorkersActive`). 상한을 없앨 수 있는 이유는 대기 중 새로 생기는 병합이 대기 전에 merge mutex를 얻은 merge뿐이고 새 Goal done도 이미 돌던 Goal review의 완료뿐이라 추가 빌드가 유한하며, 이어 가지 못하는 일은 새로 시작하지 않아 줄어들기만 하기 때문이다.
- **대기 중에도 끊겨도 이어 가는 일은 시작한다.** 설계 근거는 [[task-lifecycle]]의 "교체 대기 중의 배정"에 있다. 열린 implement와 설계 턴은 교체를 막지 않으며 교체는 이를 implement처럼 끊고 새 엔진이 기존 재시작 경로(`restartDesignChat` 등)로 잇는다. 설계 턴 시작은 관리 Tick이 아니라 채팅 루프가 맡고, 교체 확정(`CancelSwitch`)은 `closeChats`로 새 턴 시작을 막는다 ([[chat-standby]]). Goal review·retro·착륙 확인·심판·위키·사서 run과 card sync는 새로 시작하지 않고 이미 시작한 것은 끝나기를 기다린다. 구현을 마친 attempt는 capture를 열지 않고 구현 run을 연 채 `held`로 멈춘다. 이미 capture·gate·review·merge에 든 attempt는 이어 가다 merge에서 `held`가 되거나 실패해 fix round implement로 간다. 이 `held` 동작은 `switch-keep-stages`, 새 구현 시작과 상한 제거는 `goal-done-switch`의 결과다.
- **빌드는 교체 자체의 일이라 대기 중에도 한다.** 대기 중 처리 안 한 교체 시점 병합이 더 생기면 새 head를 빌드하고 대기를 유지하며, 외부 후보 offer(`offer`)로 선 대기도 같다. 빌드 성공은 들고 있는 바이너리를 바꾸고 실패는 마지막 성공 바이너리를 유지한다.
- **지워진 장치: 실행 바이너리 revision 게이트** (`drop-runtime-revision-gate`). 예전에는 `switch_on_merge` Task 선행의 후속을 `switchDependencies`가 `dependencyReady` 안에서 막아 실행 바이너리가 그 병합을 포함할 때까지 ready에서 빼고, 구현자·검토자 입력에 `# Engine revision` 관측을 붙였다. 지금 `dependencyReady`(`core/engine/scheduler.go`)는 `executionReady`가 고른 후보에 `DependenciesDone` 전이를 일으킬 뿐 바이너리를 묻지 않는다. Task 정의의 `switch_on_merge` 필드·열도 없어졌다([[storage-sqlite]]). 설계자 스킬은 "`switch_on_merge`를 정하지 말고 엔진은 Goal이 done일 때 다시 빌드한다"고 적고(`roles/designer/skills/draft.md`) 운영 브리프도 같은 말을 한다(`docs/core/OPERATOR-BRIEF.md`). 그 조회의 Git 오류 처리에서 나왔던 교훈(L15559.0)은 일반 원칙으로만 [[review-lessons]]에 남아 있다. 이 Goal의 설계 `docs/design/cleanup-engine.md`는 읽지 못했고 위는 현재 코드와 계약 파일에서 확인한 사실이다.
- 교체 대기는 토스트가 아니라 엔진 상태 자리의 상시 표시로 보인다. 호스트가 대기 중 홈 관측에 내는 `rebuild.stage=ready`를 콘솔이 읽어 정상 실행 중이면 `엔진 재시작 대기 중`을 보이며, 교체 시점은 약속하지 않고 교체가 끝나 ready가 사라지면 곧 `엔진 실행 중`으로 돌아간다. 빌드 완료 토스트는 더 이상 만들지 않는다 ([[console-ui]]의 "엔진 상태 표시와 재시작 알림").

`goal-done-switch`가 설계한 착륙 뒤 24시간 `run.log` 관찰을 이 위키는 확인하지 못했다. (관찰 항목: `switch decided` 수, `prepare`·`implement` 시작 확인.)

## 공유 설정 판본

호스트가 wake마다 홈 `config/theora.json`을 한 번 읽어 hash와 계정 있는 provider 집합으로 판본을 정하고 모든 엔진에 `Settings{Roles, Retro, Limits, RunIdleTimeout}`를 전달한다 (`core/engine/settings.go`). 열린 run은 시작 snapshot으로 끝나고 다음 run부터 새 값을 쓴다. 필수 역할(implementer·reviewer)이 비면 새 실행을 열지 않고 `setup_needed`로 대기한다 ([[first-run-and-hosting]], [[config-and-home]]).

## 관찰 상태

부모는 `~/.theora/data/parent.state`, 자식 호스트는 `~/.theora/data/run.state`만 쓴다 (`core/engine/run_state.go`, `cmd/theora/state.go`). 서로의 snapshot으로 덮지 않는 단일 writer 경계다. 콘솔은 두 파일과 프로젝트 관찰 파일을 따로 읽는다.
