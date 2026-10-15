### 17.10 재빌드와 교체 시점 분리

> **현재 흐름:** 재빌드 판정 head는 로컬 `project.branch`(main)다 ([task-to-main §6](../../design/task-to-main.md)). Task가 빌드 경로를 바꿔 main에 병합될 때마다 재빌드하므로 엔진 Goal은 Task마다 동작 가능한 상태로 끝나야 한다. `project.release_branch`·착륙 worker는 없다.

**관측 (2026-10-07, p2-release 운영 로그).** §17.5의 재빌드는 빌드가 끝난 tick에 바로 `ErrRestartInto`를 돌려주고, 그때 열려 있던 run을 전부 `interrupted`로 닫는다. 09:26:24에 `release-hosting`이 병합되자 head `ff9ca971`의 빌드가 09:28:25에 끝났다. 그 순간 다른 Task(`release-store`)의 gate run 674(09:27:34 시작)가 끊겼고, 새 자식이 run 675로 같은 gate를 처음부터 다시 돌렸다(1분 48초). §17.2의 재진입 표는 gate·review를 이어 가지 않고 다시 실행한다(성공으로 닫힌 직후에 끊겨도 그렇다). 그래서 이 단계들을 끊으면 그만큼을 통째로 잃는다. 반면 implement는 대화를 복원해 이어 가므로 끊어도 잃는 것은 재독 한 번이다. 재빌드할지는 병합 diff가 정한다(`core`·`cmd/theora`·`go.mod`·`go.sum`). 이 Goal의 Task 여섯 개는 `touches`가 전부 이 경로에 걸려서, 시작 전 예측(`touches`)으로는 고를 것이 없다. 실제로 고를 수 있는 것은 빌드 시점이 아니라 **교체 시점**이다.

**변경.** 빌드는 지금처럼 head가 바뀌자마자 한다. 끝난 바이너리로의 **교체**는 다시 실행해야 하는 stage가 하나도 열려 있지 않을 때 한다. 교체 대기 동안의 규칙(§17.5 절차 3을 대체한다):

1. **교체 대기 진입.** §17.5 절차 2까지 통과한 바이너리가 생기면 engine은 `ErrRestartInto`를 바로 돌려주지 않는다. 바이너리 경로와 그 head, 진입 시각을 메모리에 들고 교체 대기에 들어가며 INFO 한 줄을 남긴다(`rebuild ready; waiting`, head, 기다리는 run id 목록).
2. **대기 중 시작하지 않는 것.** 새 attempt(prepare), 시작 시 재진입을 기다리는 attempt(§17.2), Maestro run(§17.5), Goal review run(task-to-main §4). 이들은 교체 뒤 새 자식이 시작 조건을 다시 판정한다. 대기에 들어가면 교체는 반드시 온다(4 또는 6의 상한). **빌드 중**(대기 전)에는 이 작업들을 보류하지 않는다: 빌드가 실패하면 교체가 없다. 빌드 중에 시작한 슬롯 밖 worker도 대기에 들어가면 4가 기다리는 작업이다. 대기 중에도 완료 수집·병합·store Actions·wake는 그대로다.
3. **대기 중 계속하는 것.** 이미 시작한 attempt는 막지 않는다. capture→gate→review→merge 사슬은 끝까지 가고, implement가 끝난 attempt도 그대로 사슬에 들어간다(§17.2 표에서 implement 직후에 끊으면 implement를 다시 연다). gate·review 실패로 열리는 fix round implement도 그대로 시작한다. 이것은 교체 때 끊겨도 이어 간다.
4. **교체 조건 (tick마다 완료 수집 뒤. 대기에 들어간 그 tick에도 판정한다).** 판정은 store의 `running` 행이 아니라 engine이 추적하는 작업으로 한다: stage가 run을 닫은 뒤 다음 stage의 run을 열기 전의 틈에도 §17.2는 마지막 stage로 재진입하므로(성공으로 닫힌 gate·review도 다시 실행, prepare 뒤는 §4.6 reset) 그 틈은 안전하지 않다. attempt 작업마다 마지막으로 연 run의 stage·id와 그 run이 열려 있는지를 mutex 아래 둔다 (run을 닫아도 다음 run을 열 때까지 지우지 않는다). 다음이 모두 참이면 지금의 §17.5 절차 3(§4.5의 정지, 열린 implement run `interrupted`)과 4를 한다:
   - 모든 attempt 작업이 **열린** implement run 안에 있고, 그 run이 `continued_from` 없는 round 1이거나 `model_request`를 하나 이상 남겼다 (§17.2 표에서 이 경우만 이어 간다. 이어 간 round 1 run이 첫 요청 전에 끊기면 앞 run의 대화를 버린다. 닫힌 implement는 다시 열리고, 요청 없는 round ≥ 2 implement는 그 round를 일으킨 gate·review를 다시 실행한다).
   - Maestro·Goal review·brief·curator 작업이 없다.
   - 빌드가 진행 중이 아니고, 마지막 빌드 시도(성공·실패) 뒤로 로컬 main에 빌드 경로 변경이 없다 (5).
   교체하는 바이너리는 대기 중 마지막으로 성공한 빌드이며 `last_restart.reason`에는 그 바이너리의 head를 적는다. 대기 중 attempt가 implement에 들어가거나 첫 요청을 남겨도 wake는 없으므로(§17.8-1은 작업 완료만 깨운다) 판정은 다음 tick(최대 `tick_interval`)에 된다. 그동안 늦어지는 것은 교체와 admission뿐이다.
5. **빌드 중·대기 중 head가 다시 움직이면.** 빌드 중이나 대기 중의 병합(3의 사슬)이 마지막 빌드 시도의 head 대비 `core`·`cmd/theora`·`go.mod`·`go.sum`을 바꾸면 새 head로 §17.5 절차 1~2를 다시 한다 (대기는 유지한다. 빌드 중이면 4는 거짓이다). 성공하면 그 바이너리로 바꿔 든다. 실패하면 §17.5대로 WARN을 남기고 들고 있던 바이너리를 그대로 쓴다: 실패한 head도 "마지막 빌드 시도"이므로 4의 셋째 조건은 다시 참이 될 수 있다 (옛 head의 바이너리라도 실행 중인 것보다 새롭다. 빌드 실패 기록은 메모리에만 있으므로 새 자식은 그 head를 한 번 다시 빌드한다). 빌드 경로를 바꾸지 않은 병합(문서 등)은 다시 빌드하지 않는다. 대기 중 병합마다 교체를 한 번씩 하지 않고 마지막 head로 한 번만 교체하는 것이 목적이다.
6. **대기 상한.** 대기 진입 뒤 **30분**(상수)이 지나면 4의 조건과 무관하게 교체한다. 열린 run은 지금처럼 `interrupted`가 되고 §17.2가 다시 실행한다. 대기 중에는 새 attempt가 시작하지 않으므로 대기는 진행 중인 사슬의 길이로 끝나지만, review 한 번(`max_run_duration`)이나 이어서 끝나는 implement들 때문에 길어질 수 있어 상한을 둔다. 상한에 걸리면 INFO 대신 WARN.
7. **종료.** 대기 중 Ctrl+C는 지금과 같다(§4.5, 교체 없이 exit). 대기 상태는 메모리에만 있다. 재시작한 자식은 §17.5대로 자기 revision과 head를 다시 비교한다.

**Task 실행 계약 전환의 준비 경계** ([task-execution-parallel §5.4](../../design/task-execution-parallel.md#54-자체-재빌드-중-전환)). 부모는 첫 자식과 교체·실패 fallback 자식을 시작하기 전에 실행 파일의 내부 `__execution-contract` JSON(`parent`, `child`, `activate`)을 조회한다. 조회 실패·DB 계약 미지원은 자식을 실행하지 않고 실패로 표시하며, 지원하지 않는 이전 바이너리로 내려가지 않는다. 부모의 `run.state.parent.execution_contract`는 부모 코드의 지원 단계이며 DB 활성 단계가 아니다. 계약 1 자식은 살아 있는 지원 부모를 확인하고, 구 부모 아래의 자동 교체는 계약 0에서 계속 동작한다.

준비 중 `activate`는 false이고 새 부모도 계약 0을 전환하지 않는다. 자식·`runtime/next`·남은 실행 의도는 활성화 권한이나 수동 전체 시작 요청이 아니다. 계약 1 테스트 경로에서 새 부모의 수동 기동은 기존 선택·자동시작을 비우고 요청 순서·paused·attempt·run 자료는 유지한다. 명시적 범위는 초기화 뒤 별도 실행 명령으로 적용하고 자동 교체·실패 재시도는 초기화하지 않는다. 기존 부모 또는 살아 있는 자식이 있으면 냉기동을 거부한다. 최종 execution-activate가 모든 준비 완료 뒤 지원 부모 냉기동의 잠금 확인·일관된 백업·원자적 0→1 전환을 연결한다. 운영 부모 재시작·백업·전환 확인은 착륙 뒤 운영자 관찰이며, 활성 DB에 구 바이너리를 수동 실행하는 것은 지원하지 않는다.

**바뀌지 않는 것.** 빌드 조건·빌드 절차·`version` 확인(§17.5 절차 1~2), exit 3과 부모의 교체(§17.5 절차 4, 부모 표), §17.2의 재진입 표, `touches` 배제(§4.5). 대기 상태는 `run.state`·`status`에 더하지 않는다(1의 INFO 줄과 `/run`의 열린 run으로 충분하다).

**예산.** `core/engine`에 약 80줄. §17.9의 `release-run`이 상한을 4,000으로 올린 뒤에도 넘으면 이 Task가 §3.1의 `core/<pkg>` 상한을 4,500으로 올리고 `core/policy`의 값을 같은 PR에서 고친다(2026-10-07 사용자 결정: 상한을 올리지 쪼개지 않는다).

**바뀌는 문장.** 이 설계 PR이 고친다: §4.5 tick 목록(재빌드 뒤 "교체 판정"), §17.5 절차 3(이 절을 가리킨다), §17.9 시작 조건(교체 대기 중 보류는 §17.10-2).

**완료 조건 (당시 기록).** 아래 release 관련 테스트·절 참조는 이전 흐름의 이력이다. 현재 슬롯 밖 Goal review의 재빌드 대기는 task-to-main §4-2를 따른다. `TestRebuildWaitsForGateBeforeSwitch`(빌드 완료 시 다른 Task의 gate run이 열려 있음 → `ErrRestartInto` 없음, gate가 끝난 다음 tick에 교체, 같은 때 열린 implement run은 `interrupted`), `TestRebuildPendingHoldsAdmission`(대기 중 ready Task·재진입 대기 attempt·Maestro 시작 조건이 참이어도 run이 열리지 않음), `TestRebuildPendingReleaseAfterSwitch`(마지막 Task의 병합이 core를 바꿈 → 빌드 중에는 release run이 그 tick에 열림; 대기 중 모든 Goal이 done이 됨 → release run 없음 → 교체 뒤 새 Engine의 시작에서 release run이 열림; 빌드 실패 → 대기 없이 지금처럼 release), `TestRebuildPendingFinishesChain`(대기 중 implement가 끝난 attempt가 capture·gate·review·merge까지 간 뒤 교체), `TestRebuildPendingRebuildsOnNewHead`(대기 중 병합이 core를 바꿈 → 새 head로 다시 빌드 → 교체 한 번, `next`의 경로는 새 head의 바이너리; docs만 바뀐 병합 → 다시 빌드하지 않음; 새 head 빌드 실패 → 들고 있던 바이너리로 교체), `TestRebuildPendingWaitsBetweenStages`(gate run이 성공으로 닫히고 review run이 열리기 전의 tick, implement run이 닫히고 capture가 열리기 전의 tick, 요청 없는 round 2 implement → 모두 교체 없음), `TestRebuildPendingCap`(30분 뒤 열린 gate run이 있어도 교체, run은 `interrupted`). 기존 `TestRebuildTriggersOnCoreChange`·`TestRebuildStopsActiveRun`·`TestRebuildUsesProjectExecutor`(열린 run이 4를 만족하거나 없으면 대기에 들어간 그 tick에 교체)는 그대로 통과한다. 변경 허용 경로: `core/engine/`, `core/policy/`(engine 상한), `docs/core/DESIGN.md`(§3.1 상한을 올릴 때만). §17.9가 먼저 병합돼 있어야 한다(`release-run`과 같은 `core/engine/` 파일을 바꾼다). Task는 하나: `rebuild-switch`.

