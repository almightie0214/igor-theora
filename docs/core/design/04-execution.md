## 4. 실행 모델

엔진은 Task별 worktree에서 구현·검사·리뷰하고 결과를 `project.branch`에 게시한다. 이 장에서 main은 그 설정이 가리키는 통합 대상이다. 상태 전이는 순수 `core/graph.Next`가 정하고 `core/store`가 적용한다. 엔진은 실행·게시·종료 확인을 맡는다. 실패한 작업을 확인 없이 버리지 않고, 질문과 provider 장애를 Task 결함으로 세지 않는 이유는 §0을 참고한다.

### 4.1 식별자

- Goal id와 Task id는 `^[a-z0-9][a-z0-9-]{0,39}$`인 slug다. Task id는 Goal 안에서 유일하며 전역 참조는 `<goal>/<task>`다. 자동 `goal-review`의 제목은 store가 생성 시점의 `lang.Current()`로 번역해 순수 함수 `graph.WithGoalReview`에 넘긴다. 기본값 ko의 제목은 `Goal 전체 리뷰`이며 저장한 제목은 언어 전환으로 바꾸지 않는다.
- attempt는 Task 안에서 1부터 시작한다. 미시작 Task의 attempt는 0이다. run의 식별자는 행을 열 때 발급하는 정수 `runs.id`다 (§5). 재진입과 병합 tree 검사 때문에 같은 `(goal, task, attempt, round, stage)`에 여러 run이 있을 수 있다.
- `goal/task/a<attempt>/<stage>[-r<round>]`는 표시 라벨이지 식별자가 아니다. round는 implement round를 열 때 증가하고 그 round의 capture·gate·review·merge가 같은 번호를 쓴다. 슬롯 밖 읽기 역할의 attempt·round는 §4.5·§4.9처럼 별도로 정한다.

구현 위치: `core/graph/spec.go`, `model.go`, `core/store/runs.go`, `core/engine/attempt.go`.

### 4.2 Task 상태와 전이

| 상태 | 뜻 |
| --- | --- |
| `pending` | 직접 선행 중 done이 아닌 Task가 있다. |
| `ready` | 의존이 완료되어 실행을 기다린다. 실행 선택·슬롯 등 admission 조건은 별도로 확인한다. |
| `running` | 양의 attempt가 진행 중이다. 세부 stage는 run에 있다. |
| `done` | `merged_commit`이 있다. 보통 Task는 main에 게시된 결과, Goal review pass는 리뷰 완료 시점의 통합 head, 비교 Task는 main에 게시하지 않은 리뷰 통과 candidate다. |
| `blocked` | `blocked_reason`이 있다. 답·승인·retry처럼 그 원인에 맞는 동작이 필요하다. |
| `paused` | 계약 1에서 실제 사용자 중단·정리를 확인하고 자료를 유지하며 대기한다. 단순 선택 해제와 다르다. |

다음 표와 달리 상태를 직접 바꾸지 않는다. 의존 완료와 게시 확인 같은 외부 조건은 호출자가 확인한다.

| from | to | 사건·조건 |
| --- | --- | --- |
| pending | ready | `DependenciesDone`, 모든 직접 선행 done |
| ready | running | `AttemptStarted`, 슬롯·touches·실행 제어를 통과한 실제 dispatch |
| running | done | `AttemptMerged`, 게시 확인과 성공 merge run 결과 저장 뒤 commit 기록 |
| running | done | 비교 Task의 `ReviewPassed`, 리뷰 통과 candidate 기록 |
| ready | done | `goal-review`의 `ReviewPassed`, 현재 통합 head 기록 |
| running | ready | 상한 미만의 소모 실패, provider 장애·interrupted·conflict_unresolved, 또는 reset |
| running | blocked | 소모 실패가 attempt 상한에 도달, `needs_input`, implement 한도 대기 또는 코드 예산 대기 |
| blocked | ready | 의존이 완료된 `Retry`(Task 범위 `restart`의 막힌 대상 포함), 또는 원인이 맞는 `Answer`·`BudgetGrant` |
| blocked | pending | `Retry`(Task 범위 `restart`의 막힌 대상 포함)인데 done이 아닌 선행이 있음 |
| pending·ready·blocked·paused | blocked | `Close`, reason `closed: <사유>`, attempt 유지 |
| running | paused | 계약 1 `UserStopped`, 실제 종료·정리 확인, attempt 유지 |
| ready | paused | 계약 1의 attempt 0 `goal-review`가 실행 중인 별도 run을 소유하고 중단·정리 확인 |
| paused | running | 계약 1 `ExecutionStarted`, 의존 완료, 기존 양의 attempt로 실제 재시작 |
| paused | ready | 계약 1의 attempt 0 `goal-review` 재시작, 별도 리뷰 경로 유지 |

최초 `AttemptStarted`만 attempt 0을 1로 만든다. 소모 실패는 상한 미만이면 다음 attempt 번호로 올리고, 상한에서는 그 번호로 blocked가 된다. `Retry`는 0으로 돌리고 `Answer`·`BudgetGrant`·reset은 유지한다. `Answer`는 `needs_input: ` blocked에만, `BudgetGrant`는 `budget_exhausted: `·`line_budget: ` blocked에만 허용한다. 빈 질문·빈 merge commit·알 수 없는 failure는 거부한다. `Transition`은 상태뿐 아니라 결과 attempt·reason·merged commit을 함께 반환하므로 store에 별도 전이 계산을 두지 않는다.

`Retry`·`Answer`·`Close`는 running Task에 적용하지 않는다. `CloseGoal`은 running Task가 있는 Goal을 거부하고, 나머지 done 아닌 Task를 닫으며 done은 그대로 둔다. 사용자 쓰기 뒤에는 엔진을 wake한다. `start`·`stop`은 실행 선택만 바꾸며 lifecycle을 바꾸지 않는다. Task 범위 `restart`만 같은 transaction의 대상 판정에서 closed가 아닌 blocked이면 기존 `Retry` 전이·기록과 실행 선택을 함께 저장한다. 막히지 않은 대상은 선택만 바꾸고 함께 선택하는 선행의 막힘은 풀지 않는다 (§4.10).

Goal 상태는 저장하지 않고 Task에서 계산한다: 모두 done이면 `done`, done 아닌 Task가 모두 `closed: ` blocked면 `closed`, 그 밖에 blocked가 하나라도 있으면 `blocked`, 나머지는 `open`이다.

구현 위치: `core/graph/transition.go`의 `Next`·`executionTransition`·`failedAttempt`, `model.go`의 `GoalStatus`, `core/store/actions.go`·`tasks.go`.

### 4.3 attempt 절차

기본 한도는 §11에서 적용해 엔진에 전달한다. 엔진이 기본값을 다시 정하지 않으며 한도가 0 이하이거나 통합 브랜치가 비어 있으면 reset에서 작업 시작 전에 거부한다. 각 stage 진입은 새 run을 연다. 병합 tree gate는 merge run 안에서 별도 gate run을 연다.

#### 4.3-1 prepare

보통 Task의 base는 `attemptHead`가 고르는 통합 head다. upstream이 있으면 `refreshMain`으로 fetch한 뒤 `goalHead`가 읽는 remote-tracking `<remote>/<project.branch>`, 없으면 엔진 소유 `refs/theora/<branch>`다. fetch 실패는 WARN 뒤 가진 ref를 쓴다. 새 worktree와 이어받기·구현 재진입은 같은 선택 지점을 지나므로 엔진 밖 push도 별도 수동 확인 없이 다음 attempt에 반영한다. 사용자 로컬 브랜치 head를 게시 결과의 정본으로 쓰지 않는다. 비교 attempt는 준비·이어받기·재시작 모두 `compare.base`를 고정 head로 쓴다.

비어 있지 않은 Goal 설계는 Task admission 전에 발행한다. 엔진은 merge 잠금을 `TryLock`으로 잡고 통합 head를 갱신한 뒤 integration worktree에서 `docs/design/<goal>.md` 한 파일만 쓴다. commit 제목은 `Design <goal-id>`, 빈 줄 뒤 본문은 `Design-Hash: <원문 SHA-256>`이며 gate하지 않는다. 이미 발행했는지는 fetch한 head의 가장 최근 `Design <goal-id>` commit의 `Design-Hash`만 본다. 파일 내용으로 판단하지 않으므로 Task가 리뷰를 거쳐 고친 설계를 되돌리지 않으며, 설계 A→B→A 갱신은 A를 다시 발행한다.

`project.landing`이 `push`이면 CAS 또는 upstream non-force push로 게시한다. `pr`이면 `theora/design/<goal>` 브랜치에 게시하고 제목 `Design <goal-id>`인 PR을 열거나 이어 쓴다. 열린 PR head는 먼저 `pullHead`로 객체를 확보한다. 그 head의 최근 설계 hash가 등록 hash와 같고 `BEHIND`·`DIRTY`가 아니면 새 commit 없이 재사용하며, 아니면 fresh main 위에 설계 commit을 만들고 앞 PR head의 후손으로 잇는다(§9.4). GitHub이 `CLEAN`·`HAS_HOOKS`·`UNSTABLE`이라고 보고할 때만 `MergePull`로 현재 게시 head를 고정해 병합을 요청한다. 기다리며 권한을 끌 주체가 없는 설계 발행에는 auto-merge를 걸지 않는다. 설계를 되돌리거나 비우면 이전 판본의 열린 PR도 스스로 병합되지 않는다.

fetch한 main의 최근 설계 hash가 등록 hash와 같아진 뒤 `design_published`에 hash를 기록한다. 직접 게시 성공도 표식을 기록한다. 표식은 발행 재시도를 건너뛰는 캐시일 뿐 admission의 증거가 아니다. 보통 Task의 자리를 고른 Goal은 그 Tick에 한 번 upstream을 fetch한 뒤 `designOnMain`으로 통합 head의 실제 최근 `Design-Hash`를 대조한다. 슬롯·touches 때문에 기다리기만 하는 Task는 이 fetch를 하지 않으며 upstream 없는 로컬 모드는 엔진 ref가 정본이므로 fetch하지 않는다. 표식이 같아도 main의 hash가 다르면 Task admission을 보류하고 표식을 비워 다음 동기화가 다시 발행한다. fetch가 실패하면 그 Goal은 그 Tick에 보류하고 다음 기회에 다시 판정하며 prepare의 가진 ref 사용 규칙으로 우회하지 않는다. 설계 확인에서 탈락한 Goal은 후보에서 제외한 뒤 슬롯·touches 계획을 다시 계산해 다른 Goal의 시작을 막지 않는다. fetch 중에는 stage 잠금을 놓으며, 최종 계획과 우선순위 자리 양보의 취소 효과는 다시 읽은 같은 stage snapshot에서 적용한다. dispatch에는 슬롯 안에서 설계 판정을 통과한 그룹만 넘긴다. 앞 그룹이 선택 해제나 슬롯 취득 거부로 실제 시작하지 못해도 미검증 뒤 후보로 대체하지 않고 다음 admission에서 다시 선택·검증한다. admission fetch 뒤 prepare fetch 사이의 외부 main 변경은 다음 admission에서 다시 판정한다. Goal review 시작도 같은 최신 판정 경계를 지난다.

설계를 비우면 파일은 건드리지 않고 `design_published`만 비운다. 발행 미완료는 WARN 없이, 발행 실패(gh 병합 거부 포함)는 WARN과 함께 그 Goal만 보류하고 Goal별 예약 하나로 1분 뒤 다시 시도한다. 설계 발행은 Task 질문을 만들지 않는다. 잠금이 사용 중이면 미루며, merge 잠금 해제 뒤 wake로 다시 판정한다. Maestro의 두 진입점도 사용자 checkout 대신 `goalHead`를 snapshot한다. issue는 진행의 전제조건이 아니다 (§19).

prepare는 history를 읽고 §4.7의 worktree 이어받기를 먼저 판정한다. 내부 `reverts`가 있는 Task의 새 worktree만 대상 Task의 성공 게시 범위 H..N을 읽어 base=N, branch head=R로 만든다. R은 H의 tree에서 `theora.budget.json`·`docs/design/`를 N 판본으로 유지하고 부모를 N으로 둔 `Revert <goal>/<task>` commit이다 (§9.3). 범위가 없거나 저장된 `merged_commit`과 맞지 않으면 prepare가 실패한다. 역방향 변경을 모델이 다시 쓰거나 엔진만 아는 미커밋 상태로 남기지 않기 위해서다. 이어받기·재기동은 R을 보통 commit처럼 유지하며 다시 만들지 않는다. 무변경 submit도 capture가 R을 candidate로 채택하고 현재 main을 capture sync하므로 이후의 병합·충돌 round·gate·리뷰·게시는 일반 Task 경로를 그대로 쓴다.

새로 만들 때 경로는 `<project>/.theora/worktrees/<goal>--<task>--a<attempt>`, 브랜치는 `theora/<goal>/<task>/a<attempt>`다. packet과 관련 입력을 채운다 (§7). 코드 예산 측정이 적용되는 프로젝트에서는 통합 head의 `theora.budget.json`을 읽어 `ReadLineBudget`으로 검사한다. 없거나 잘못됐으면 prepare 실패다. prepare에서 줄 수를 세지는 않는다.

구현 위치: `core/engine/goal_branch.go`의 `goalHead`·`syncGoalDesigns`·`publishGoalDesign`, `inherit.go`의 `prepare`, `line_packet.go`, `maestro.go`·`maestro_once.go`, `core/gitops/goal_branch.go`.

#### 4.3-2 implement

round 1부터 §7의 implementer 루프를 실행한다. 성공하려면 `submit`을 호출해야 한다. 오류 없이 반환했어도 종료 결과가 없으면 `no_submit`이다. tool 없는 완료 응답만 연속 두 번이면 §7.2의 `no_progress`다. attempt의 역할 run 설정은 `attemptRole` 한 곳에서 고른다. 비교 Task의 implementer·lane은 fallback을 포함한 `compare.role`, reviewer·cause는 메타의 `reviewer` 모델 사슬을 쓴다. reviewer는 등록 시점 실행 설정 또는 arm의 명시적 사슬로 고정된다. reviewer·grader 모델이 없는 메타는 attempt 시작 전에 거부한다. 보통 Task와 Maestro는 실행 설정을 그대로 쓴다. 비교의 `contracts`가 있으면 `.theora/compare/contracts/<sha256>`를 역할 계약 후보 루트로 넘기며, 해당 역할 폴더 선택과 하네스 분리는 §12.1을 따른다. implementer·lane에만 `without` 도구 제외 목록을 넘기고 `delegate`를 빼면 엔진의 Delegate 콜백도 두지 않는다. agent·cause·lane spec은 같은 역할 spec 조립을 쓰고, provider 관측과 종료 시점 인증 일시정지도 같은 역할 설정 선택을 지나므로 구현과 리뷰의 모델 사슬이 섞이지 않는다.

implementer는 `delegate`로 같은 worktree의 독립 paths를 lane 1~4개에 맡긴다. 모든 입력을 검사한 뒤 부모 루프에서 run과 spec 전부를 만들고 goroutine을 시작하므로 attempt 상태를 lane과 공유하지 않는다. lane은 예약 Goal/Task `theora-lanes/lanes`의 implement run이며 `parent_run`으로 부모를 가리켜 일반 Task run 목록·복원 순서에 끼지 않는다. 부모는 자기 몫을 계속하고 submit·ask_user에서 전부 합류한 비종료 안내를 받은 뒤 검사·재제출한다. 합류 전 부모는 lane paths 안, lane은 자기 paths 밖 쓰기를 거부한다. lane 실패는 부모가 판단하며 attempt 실패로 전파하지 않는다. lane의 internal_error도 §4.4와 같이 result.error에 원인을 최대 2,000자로 남겨 최초 note나 agent 준비·기록 실패를 나중에 조회할 수 있게 한다. 각 lane goroutine만 취소와 무관한 30초 기록 문맥으로 행을 한 번 닫고 done 채널을 닫는다. agent의 Close는 모든 반환 경로에서 lane 종료를 기다린 뒤 TempDir 삭제·salvage·부모 종료가 진행되게 한다. lane 종료 기록 실패는 implement 실행의 internal_error로 돌려 기존 fail·salvage·closeStage가 부모 행을 한 번 기록한다. 사용자 정지는 lane·원인 판정의 열린 자식 run까지 모두 끝나 부모 attempt의 OpenLaneRuns가 비어야 paused가 되며, 시작 초기화는 열린 lane과 원인 판정 자식 run을 interrupted로 닫는다. 재진입 Restart에는 이전 부모 run의 stage가 implement인 자식만 lane으로 적어 paths·저장 status/failure와 남은 편집을 확인해 다시 맡기거나 직접 하라는 안내를 덧붙인다.

submit은 lane 합류와 구조·예산 검증, 허용 경로 확인을 거친 뒤 원인 판정을 한다. 현재 round 메시지에 리뷰 또는 Goal review findings가 있고 dispositions에 `fixed`가 하나 이상이며, 이 attempt의 implement events에 첫 줄이 `cause check notice: round <n>`인 submit tool_result가 아직 없을 때만 판정한다. lane submit·`rejected`뿐인 submit·gate-only·충돌 round는 판정하지 않는다. 판정은 round를 소비하지 않으므로 마지막 보통 round에도 실행한다.

원인 판정은 `theora-lanes/lanes`의 stage `review` 자식 run으로 부모 implement의 `parent_run`·attempt·round·worktree를 기록하고 동기 실행한다. 모델·fallback은 같은 attempt의 reviewer 선택을 쓰며(비교이면 메타의 reviewer), 한도·읽기 도구 권한은 실행 설정을 쓰되 역할은 `cause`이며 일반 reviewer 계약은 붙이지 않는다 (§12.3-1). 허용 경로 확인의 `SubmitTree`를 candidate로, 직전 candidate(없으면 attempt base)를 base로 삼고 추가 DiffBases는 두지 않는다. implementer는 submit 호출 안에서 기다리고 lane은 이미 합류했으므로 판정 중 worktree를 쓰는 주체가 없다. run id·events·ReadOutput·TempDir·logger는 자식의 것이며 캐시 키는 `<goal>/<task>/a<n>/cause`다. provider 관측은 자식 run의 review stage로 남겨 reviewer 인증 정지·backoff가 적용되게 한다. 판정 spec은 Prior·RoundMessage·Continued·submit/lane hook을 비우며 attempt의 packet·priorTarget·reviewPrior를 바꾸지 않는다.

`submit_cause.prior`가 모두 resolved면 submit을 받는다. 미해결이 있으면 `cause check notice: round <n>`과 번호별 reason, 원인을 고쳐 같은 번호로 재제출하거나 근거와 함께 rejected로 바꾸라는 비종료 안내를 돌려준다 (§7.8). 안내 뒤 같은 round의 submit은 판정을 다시 열지 않는다. 안내가 아직 없으면 이 attempt·round의 implement run들을 부모로 둔 succeeded review 자식을 먼저 찾고 그 저장 결과로 수용 또는 안내하므로, 판정 저장과 안내 저장 사이의 중단도 미해결 판정을 없애지 않는다. 다음 독립 리뷰에는 원래 findings 전부와 최종 수용된 dispositions를 그대로 준다.

판정 context는 submit 호출을 처리하는 부모 loop context에서 만든다. 부모 취소·시간 한도·사용자 정지이면 자식을 interrupted로 닫고 submit을 받지 않으며 부모가 자기 취소·한도 경로로 끝난다. 부모 context 종료 없이 provider 실패·no_submit·자식 한도·internal_error 등으로 판정을 얻지 못하면 실패를 기록해 행을 닫고 WARN 뒤 submit은 받는다. provider 인증 정지·backoff 효과는 없애지 않는다. 자식은 Task run 순서·교훈 기록에 끼지 않고 사용량만 부모 실행의 Review에 귀속된다 (§5).

run 밖의 캐시 유지는 Task별 worker 하나가 맡는다. 캐시 원본은 현재 attempt의 implement run들 중 가장 최근의 비-checkpoint·비-Refresh 본 요청과 그 응답이다. 모델 호출 없이 끝난 implement(받은 commit 채택 등)은 원본이나 비용 누계를 바꾸지 않는다. 응답의 `CacheTTL`이 비어 있지 않을 때만 유지한다. TTL이 있는 캐시만 그 시간에 만료되고 provider 송신 한 곳이 TTL을 정하므로 provider별 켜짐 설정을 다시 판단하지 않는다(§8.2). TTL이 없어도 다음 implement에 넘길 캐시 상태는 읽는다.

Task worker의 수명은 특정 수거·답·재진입 함수가 아니라 저장 상태로 맞춘다. tick은 `collectCompleted` 뒤 다음 조건을 읽는다.

- 유지: Task가 done·closed가 아니고 현재 attempt가 끝나지 않았으며, running implement run이 없고, 실행 선택에 포함되고 사용자 정지(paused·stopping)가 아니며, worker의 원본이 지금 원본과 같다. 살아 있는 worker는 이 조건이 깨질 때만 cancel·join한다. 예산·실패 판정은 worker가 다음 전송 직전에 하므로, 정상 Refresh의 응답을 기다리는 동안 다른 wake가 와도 그 요청을 끊거나 중복 전송하지 않는다.
- 시작: worker가 없을 때 유지 조건에 더해, 원본 뒤 실패하거나 소유자 없이 응답이 없는 Refresh가 없고 다음 적중 비용이 §7.2의 예산 안이어야 시작한다. stopping 중에는 시작하지 않는다. 반복 wake·재기동은 끝난 원본의 실패·누계를 지우지 않는다.
- 합류: 새 implement run을 연 직후, 이어 갈 대화를 정하기 전에 Task worker를 cancel·join한다. 열린 implement가 있는 동안 tick은 옛 원본으로 worker를 다시 시작하지 않는다. implement 종료 저장 뒤 `Wake`하므로 외부 신호 없이 긴 gate가 시작되어도 다음 tick이 worker를 맞춘다. 실행 선택·Task 상태 변경도 wake한다.

capture·gate·review, 병합 잠금·병합 tree gate와 그 실패 뒤 수정 round 진입 전, Maestro·사람 대기를 모두 같은 worker가 잇는다. 마지막 본 요청 또는 직전 성공 Refresh 시작부터 4분 30초마다 §8.2의 Refresh를 보내며 시간 상한 없이 §7.2의 비용 예산에서 멈춘다. 작업 하나를 끝까지 잇되 대기가 아무리 길어도 유지 비용은 예산에 Refresh 한 번의 최대 비용을 더한 값 이하다. 요청·응답은 원본 implement run의 events에 남기고 사용량은 `AddRunUsage`로 그 종료 행에 더한다(§5). 오류·failed·`ErrRefreshSkipped`·취소는 WARN 뒤 worker만 끝내며 attempt 결과를 바꾸지 않는다. 도구 대기 worker의 실패도 같은 원본의 events에서 보므로 Task worker가 다시 보내지 않는다. 새 본 요청은 새 원본과 예산을 만든다.

대화를 잇는 다음 implement run은 Task worker의 cancel+join 뒤 현재 attempt의 가장 최근 본 요청을 가진 implement run의 events를 다시 읽는다. 모델을 부르지 않은 implement run이 사이에 있어도 같은 원본을 쓴다. snapshot 읽기는 마지막 본 요청·시작 시각·응답(Input과 provider·model·account target), 그 뒤 마지막으로 성공한 캐시 유지 요청·target·시작 시각, 그 뒤 checkpoint에 의한 대화 재작성 여부를 함께 만든다. 이를 agent Spec의 직전 캐시 상태로 넘겨 다음 round의 첫 본 응답도 직전 본 요청 시작과 비교한다(§7.2). 도구 대기와 Task 캐시 유지는 같은 events에 남으므로 보낸 worker에 관계없이 같은 경로로 읽는다. TTL이 없는 provider도 끊김을 판정한다. `ka_kept_tokens`는 같은 캐시 항목의 5분 이상 적중 중 응답 TTL이 `5m`이고 마지막 성공 Refresh 시작 뒤 5분 미만에 시작한 본 요청에만 남긴다. 자연 적중이나 만료된 Refresh를 기여로 세지 않기 위한 조건이다(§7.2). Task 캐시 유지 응답의 비용 기록은 agent 도구 대기와 같은 함수로 만들며 판정 결과 없이 `ka_*` 합만 남긴다(§5·§7.2).

#### 4.3-3 capture

엔진이 worktree의 변경을 `.gitignore`를 존중해 add·commit하고 `candidate_commit`을 기록한다. round 1 무변경은 `empty_candidate`다. 다만 worktree HEAD가 base와 다르면 그 HEAD를 candidate로 채택할 수 있고, Goal review 지적을 전부 거절하는 무변경 수정은 §4.9의 예외를 따른다. round ≥ 2 무변경은 직전 candidate와 `unchanged: true`를 기록한다 (§4.8).

commit 전 cached diff의 삭제되지 않은 모든 파일에서 충돌 표식의 세 줄 짝을 검사한다. `MERGE_HEAD`가 있으면 status가 비어 있어도 부모 둘인 commit을 만든다. 표식이 남으면 commit하지 않고 충돌 round를 연다 (§4.8).

commit 직후 main head가 base와 다르면 먼저 `capture_sync{from,to,candidate}` note를 쓰고 그 head를 Task worktree에 병합한다. 깨끗하면 result의 `synced{base,candidate}`로 base·candidate를 바꾸어 최종 tree를 gate·review한다. 충돌이면 표식을 남기고 capture를 `merge_conflict`와 `continue.kind: conflict`로 닫아 round+1 implement로 간다. 비교 attempt는 head가 고정이므로 sync하지 않는다. 무변경 병합 tree round는 §4.8처럼 sync를 merge에 맡긴다.

구현 위치: `core/engine/stages.go`의 `captureCandidate`, `capture_sync.go`, `conflict_markers.go`, `core/gitops/changes.go`.

#### 4.3-4 gate

§6의 gate를 Task worktree에서 실행한다. 정의는 attempt base에서 읽고 gate 파일 명령을 모두 통과한 뒤 Task `checks`를 순서대로 실행한다. 파일이 없을 때만 `checks`도 실행하지 않고 gate run 없이 review로 가며 capture result에 `gate: "absent"`를 남긴다. 다른 읽기 오류는 오류이며, 정의가 있으면 파싱 실패·빈 commands도 gate run 실패다. 수정 round의 검사 선택과 출력 요약·발췌·원문 참조 규칙은 §6을 따른다.

실패하고 보통 round 수가 `max_fix_rounds`보다 작으면 같은 worktree·같은 implementer 대화에 gate 출력을 붙여 fix round로 간다. 상한이면 `gate_failed`로 attempt를 실패시킨다. `max_fix_rounds`는 최초 구현을 포함한 보통 round 수다. 충돌 round의 별도 한도는 §4.8을 따른다.

#### 4.3-5 review

reviewer는 읽기 전용 tool로 `base_commit..candidate_commit`을 보고 `submit_review`로 끝낸다. `changes_requested`면 같은 implementer 대화에 findings를 붙여 fix round로 간다. implementer는 각 finding을 고치거나 근거와 함께 거절하고 `submit.dispositions`에 모든 번호를 정확히 한 번씩 보고한다. 다음 review는 새 대화로 이전 findings·dispositions를 받아 해결 여부부터 본다. 보통 round 상한이면 `review_rejected`다. pass면 merge로 간다. 비교 Task는 merge run 없이 candidate를 `refs/theora-compare/<goal>/<task>`에 먼저 기록한 뒤 `ReviewPassed`로 done 처리한다. ref 쓰기 실패는 완료를 막으며, 완료 뒤 Task worktree·브랜치가 정리되어도 ref는 지우지 않는다. 같은 Task의 새 attempt는 ref를 새 통과 candidate로 덮어쓴다. 심판 사슬은 arm의 리뷰 통과와 완료 판정에는 쓰지 않는다.

메타에 grader가 있는 done 비교 Task는 별도 측정 run `grade`로 판정한다. 현재 attempt에 성공한 grade가 없고 interrupted가 아닌 실패가 2개 미만이면 대기한다. ancillary 허용·provider 시작 조건에서 한 번에 하나를 Task 슬롯 밖 background job으로 실행한다. 보존 ref가 Task의 merged_commit과 일치할 때만 `.theora/worktrees/grade`에 그 candidate를 detached로 펼치며, ref가 없거나 다르면 실패로 기록하고 다시 대기하지 않는다. 다른 실행 실패는 최대 두 번 시도하고 interrupted는 실패 횟수에 넣지 않는다.

심판은 메타 grader 모델·fallback과 실행 설정의 reviewer 계약을 쓴다. arm 계약·without 없이 round 1 리뷰와 같은 Task·base..candidate·검사 근거·구현 주장을 주되 이전 findings·dispositions·원인 판정은 주지 않는다. `submit_review` 결과의 pass와 changes_requested 모두 성공한 측정이며 결과에 Git numstat의 추가+삭제 줄 합 `lines`를 기록한다(이진 파일은 줄 수 없음). grade의 실패·취소·재시작은 arm의 상태·attempt·결과·비용·시간을 바꾸지 않는다. 심판 비용은 일반 usage·model_usage에는 들고 arm 장부에는 별도 Grade로 기록하며 Jev judge_usage·retro 지표·현재 Task stage·issue 알림에서는 제외한다. 인증 거부는 착륙 확인과 같은 일시정지를 하되 실제 grader 모델 사슬을 따른다.

구현 위치: `core/engine/stages.go`, `round_stages.go`, `attempt.go`·`compare.go`. agent의 종료·dispositions 계약은 §7을 참고한다.

#### 4.3-6 merge

fetch부터 게시까지 엔진 전역 merge mutex로 직렬화한다. H는 이번 시도에서 읽은 main head, N은 게시할 결과 commit이다.

##### 4.3-6-1 head와 기존 게시 확인

upstream이 있으면 fetch한다. 없으면 사용자 `<branch>`가 엔진 ref의 자손일 때 CAS로 따라잡은 뒤 엔진 ref를 읽는다. 갈라짐은 `run.state.local_main_diverged: {local,theora}`와 WARN으로 알리고 엔진 ref에서 계속하며, 풀리면 항목을 지운다.

`merge_validated{head,commit}`에 기록된 N이 main에 포함되면 다시 병합하지 않고 그 기록의 H..N을 성공 결과로 쓴다. 게시된 뒤 main이 더 전진해도 결과 N을 바꾸지 않는다. 무변경 candidate가 이미 main에 있고 병합 tree 재검사가 필요하지 않으면 H..H로 끝낸다.

##### 4.3-6-2 병합 tree 검사

head가 base와 같고 `mergedGateDue`가 아니면 이미 후보 gate가 검사한 tree이므로 후보를 그대로 쓴다. 그 밖에는 detached integration worktree(`<project>/.theora/worktrees/integration`)에서 H에 candidate를 병합한다. 충돌이면 abort 전에 파일 목록을 읽고 abort한 뒤 §4.8의 충돌 round로 간다.

깨끗한 병합은 그 tree에서 gate를 다시 돌리고 review는 다시 하지 않는다. gate 정의는 H에서 읽는다. H에 gate 파일이 없으면 별도 gate·재실행 run 없이 merge result에 `gate: "absent"`를 남긴다. 이 표식은 fast-forward·게시 재확인·무변경 완료 경로에도 적용한다. 정의가 있으면 merge run을 연 채 integration 경로를 가진 별도 gate run을 기록한다. 무관한 패키지 실패의 1회 재실행, 병합 tree fix round, 코드 예산 처리와 `mergedGateDue`는 §4.8을 따른다.

##### 4.3-6-3 게시와 결과 저장

게시 전에 merge run에 `merge_validated:{head:H,commit:N}` note를 쓴다. upstream 모드는 N을 remote main에 non-force push하고, 로컬 모드는 `refs/theora/<branch>`를 H에서 N으로 원자 CAS한다. 사용자 브랜치를 먼저 쓰지 않는다. 게시 성공 또는 포함 확인 뒤 성공 merge run result의 `expected_old=H`, `new=N`을 영속화한 다음에만 Task를 done으로 전이한다. 결과 저장 실패는 `interrupted`와 `publication_unknown`으로 남겨 attempt·worktree를 유지한다. 재진입은 게시 기록을 확인해 마친다.

Goal의 마지막 미완료 Task라면 성공 merge 결과 저장 뒤 done 전이 직전에 완료 run에 `{"wiki_request":"<goal>"}` note를 Goal마다 한 번 쓴다. 사서·checker 설정이나 설계·확인 정의 유무와 무관하며, 저장 오류는 완료를 막는다. 이미 done인 Goal에는 소급 요청하지 않고 대기열은 Goal이 done인 뒤에만 이를 돌려준다. 같은 자리에서 착륙 확인 요청도 판정한다. `roles.checker`가 설정되고 게시한 head에 `theora.check.json`이 있으며 Goal 등록 설계가 비어 있지 않거나 확인이 등록한 수정 Goal이면, 완료 run에 `{"landing_check_request":"<goal>"}` note를 Goal마다 한 번 쓴다. 파일 조회는 게시한 commit에서 하며 `gitops.ErrFileNotFound`만 정의 없음이다. 조건이 빠지면 INFO `landing check: none <goal> <이유>`를 남기고 완료한다. 조회·요청 저장 오류는 완료를 막는다. 요청 저장과 done 사이에 끊겨도 note가 남으며, 대기열은 Goal이 done인 뒤에만 이를 돌려주므로 완료됐는데 요청이 없는 틈을 만들지 않는다. 이미 done인 Goal에는 소급 요청하지 않는다. 요청의 저장·소비 규칙은 §5를 따른다.

##### 4.3-6-4 경합과 불명확한 게시

게시 실패 뒤 통합 head를 다시 갱신해 N의 포함부터 확인한다. 포함돼 있으면 같은 H..N으로 성공한다. 포함되지 않았으면 새 head로 병합·gate·게시를 다시 시도한다. 최초 시도와 재시도 3회를 합쳐 최대 4회이며, 마지막 확인에도 포함되지 않았으면 `merge_raced`다. 원격의 네트워크·인증 등 다른 push 실패도 이 한도 안에서 재시도하고 exit code를 `push_error`에 남긴다. 로컬 모드는 fetch 대신 따라잡기·엔진 ref 조회, push 거부 대신 CAS 거부를 쓰며 push 실패 상태를 쓰지 않는다.

`merge_validated` 이후 오류로 끝날 때는 한 번 더 게시 포함 여부를 확인한다. fetch·조회 실패로 알 수 없으면 `merge_raced`로 소모하지 않고 `interrupted`, `publication_unknown: true`로 둔다. 확인된 미게시에서 생긴 충돌·병합 tree 실패는 해당 continuation 규칙을 따른다.

##### 4.3-6-5 사용자 checkout과 분리

이 반복들은 같은 merge run 안에서 하며 병합 tree gate만 별도 run이다. 로컬 main 전진은 best-effort다. checkout된 브랜치에서 실행 직전 head를 확인하고 ff-only를 시도한다. checkout되지 않은 브랜치는 전진·생성하지 않고 head별 WARN만 남긴다. 뒤에 있지 않은 브랜치의 WARN은 upstream 모드에서만 남기며, 로컬 모드의 갈라짐은 `local_main_diverged`로 알린다. 두 경우는 재시도를 예약하지 않고 엔진이 다시 깨어날 때 본다. 조상 판정 오류는 정상적인 뒤처짐 판정과 구분해 `local main ancestry check failed` WARN(exit_code 포함)을 남긴다. git 오류는 1분 뒤 다시 시도하며 기한 전 다른 wake에는 같은 조회·WARN을 반복하지 않는다. dirty·head 이동·전진 실패는 게시된 Task의 done을 취소하거나 질문을 만들지 않는다. 사용자의 변경을 지우거나 사용자 브랜치에 commit하지 않는다. ref 안전 규칙은 §9를 참고한다.

##### 4.3-6-6 PR 착륙

`Deps.Pulls`가 있으면 Task는 검증한 N을 main에 직접 push하지 않고 Task 브랜치 이름의 원격 브랜치에 올린다. 후보 gate·독립 리뷰·필요한 병합 tree gate까지는 같은 절차다. main에 들어갈 조합은 저장소의 보호 규칙과 GitHub auto-merge가 정한다. 보호 규칙이 없으면 즉시 병합될 수 있으며, 그 사이 main 이동으로 생긴 조합을 엔진이 다시 검사한다고 보장하지 않는다. `Deps.Pulls`가 nil인 직접 게시 경로는 바꾸지 않는다.

**게시 단계와 의도.** merge mutex 안에서 fetch·기존 게시 판정·병합 tree 검사를 한다. `openPull`은 `RemoteBranchHead`로 앞 브랜치 head B를 읽고, B가 있고 올릴 commit X의 조상이 아니면 `JoinCommit(X,B)`로 같은 tree와 두 부모를 가진 commit을 만든다. B 객체가 로컬에 없으면 해당 브랜치를 fetch한 뒤 판정한다. B=X이면 push하지 않으며 그 밖에는 non-force push한다. push 전에 `merge_validated{head:H,commit:X,code,pull:{repo,base,branch}}`를 기록한다. `code`는 Budget commit을 뺀 코드 commit이다. PR 대상 저장소는 `Pulls.Repository()`에서 읽으며 별도의 설정 복사본으로 대조하지 않는다.

PR은 기록한 base·branch의 전체 목록에서 같은 저장소의 PR만 찾는다. 목록이 한도에 닿으면 잘렸을 수 있으므로 미병합·열린 PR 없음·걸린 열린 PR 없음을 확정하지 않고 오류로 둔다. 새 PR도 열지 않는다. 이 attempt의 PR은 head가 이 attempt의 기록 commit 또는 그 후손인 PR이다. 열린 PR을 이어 쓰고, 열린 PR이 없더라도 이 attempt의 병합된 PR이 있으면 새 PR을 만들지 않고 게시 판정으로 돌아간다. 병합되지 않은 채 닫힌 이전 PR만 있으면 새 PR을 연다. 제목은 `T-<n> | <Task 제목>`, 본문은 Goal 번호·제목, `<goal>/<task>`, attempt이며 issue 연결은 넣지 않는다. gh 호출의 `CommandResult`는 merge run note에 남긴다. `AutoMerge(n,X)`는 `--auto --merge --match-head-commit X`로 head와 병합 방식을 고정한다. 게시 단계의 경합 한도는 단계마다 4회다. 병합 tree gate의 무관한 패키지 실패 재실행은 §4.8대로 merge run 전체에서 한 번이며, PR 재게시가 이 허용량을 새로 만들지 않는다. PR 생성·auto-merge 요청 실패는 취소가 아니면 아래의 저장소 거부 질문으로 보낸다.

무변경 candidate가 이미 main에 있고 병합 tree 재검사가 필요하지 않거나, 검사한 병합 결과가 현재 main과 같으면 새 PR 없이 H..H로 완료한다. 기록된 PR 의도가 있으면 먼저 auto-merge 끄기·새 fetch·게시 판정을 거쳐 실제 착륙을 우선하며, 미병합과 꺼짐이 확인된 경우에만 무변경 완료로 간다. 확인 오류는 게시 불명확이며 무변경이라는 이유로 우회하지 않는다.

**단일 게시 판정.** `pullLanded`는 기다림·재진입·지연 확인·정지 확인에서 같은 규칙을 쓴다. 판정 종류는 현재 설정이 아니라 `merge_validated`의 `pull` 유무가 정한다. `pull` 없는 의도는 PR 호출이 연결돼 있어도 기존 조상 판정이다. `pull` 있는 의도의 repo가 현재 `Pulls.Repository()`와 다르거나 `Deps.Pulls`가 nil이면 조회·끄기·걸기 등 그 기록에 대한 gh 호출 없이 게시 불명확으로 둔다.

이 attempt의 PR이 `MERGED`이고 그 merge commit이 fetch한 main에 포함되며, 같은 브랜치에 auto-merge가 걸린 열린 PR이 없어야 게시다. 걸린 열린 PR이 있으면 끄고 다시 확인한 뒤에만 게시로 인정한다. 결과 `new`는 실제 merge commit, `expected_old`는 그 commit의 첫 부모이므로 기다리는 동안 들어온 다른 Task의 변경을 이 Task 범위에 넣지 않으며 squash 병합도 판정한다. PR head가 기록 commit의 후손이면 사람이 더한 commit을 WARN과 note로 남기고 게시로 받는다. head 객체가 없으면 조상 판정 전에 `FetchPullHead(remote,n)`로 확보한다. 브랜치가 지워진 뒤에도 PR head ref로 받을 수 있다. 받기 실패, 조회 실패, 병합됐으나 main 포함을 확인하지 못한 경우는 미병합이 아니라 판정 오류다. 이전 attempt의 head가 현재 기록의 후손이 아니면 이 attempt에 섞지 않는다.

**기다림.** 게시 뒤 같은 merge run이 mutex를 놓고 주입 `Clock.Wait`로 30초마다 fetch·`pullLanded`를 실행한다. 게시면 mutex 안에서 성공 결과 저장 뒤 done으로 간다. `OPEN`이고 `BEHIND`·`DIRTY`이거나 PR head가 마지막 기록 commit과 다르면 새 게시 단계에서 새 main 위에 병합·gate하고 같은 PR 브랜치를 갱신한다. 그 사이 병합되면 새 PR을 만들지 않고 판정으로 돌아간다. 현재 열린 PR의 필수 검사는 `pr checks --required --json name,bucket,link`의 bucket으로 판정한다. `fail`·`cancel`은 아래의 원격 검사 실패로, 기다리던 이 attempt의 PR이 병합 없이 `CLOSED`가 되면 저장소 거부 질문으로 간다. 나머지 미병합은 상한 없이 기다리며 조회 실패는 run당 종류별 WARN 한 번만 남기고 다음 확인으로 간다. 기다리는 merge도 Task 슬롯을 쓰지만 mutex는 점유하지 않아 다른 Task의 게시가 진행된다.

**성공 밖으로 떠나기.** 취소(정지·교체·엔진 끄기)·충돌 또는 병합 tree 실패·원격 필수 검사 실패·저장소 거부 질문·소모 실패 등으로 게시 단계나 기다림을 떠나면 결과 기록 전에 취소와 무관한 30초 context로 이 attempt의 열린 PR auto-merge를 끄고, `pullLanded`와 목록의 `autoMergeRequest`로 확인한다. 게시가 확인되면 성공으로 마친다. 미병합이고 auto-merge가 비었으면 원래 결과를 기록한다. 끄기·확인 실패나 게시 판정 오류면 `interrupted`와 `publication_unknown: true`로 running과 자료를 유지한다. 성공 경로는 이미 걸린 열린 PR 없음을 확인했으므로 별도로 끄지 않는다. 기다리는 merge는 §15.4의 안전한 대기 merge이며, 교체로 끊기면 취소·끄기를 거친 뒤 새 엔진이 같은 candidate로 재진입한다. 프로세스가 죽어 끄지 못한 동안 병합되면 재진입이 같은 게시 판정으로 done을 기록한다.

**원격 필수 검사 실패.** 로컬 gate 정의 유무와 무관하게 위의 auto-merge 끄기·게시 확인을 마친 뒤 별도 gate run을 열어 실패를 기록한다. 출력은 빈 `gate.Report`의 엔진 판정으로 `원격 필수 검사 실패 (PR #<n>)`와 실패한 검사 이름·bucket·링크를 적으며 실행하지 않은 gate 명령 행은 만들지 않는다. Actions `/actions/runs/<id>/` 링크의 `run view <id> --log-failed` 출력을 붙이고, 잘림은 오류 대신 표시한다. 실패 로그 조회는 부가 진단이므로 권한·네트워크 등 조회 오류는 출력에 표시하되 bucket으로 확정한 검사 실패와 round 처리를 바꾸지 않는다. 취소와 gh 호출 note의 저장 오류는 전파한다. 실제 실행한 checks·실패 로그 gh 호출의 argv·exit·출력은 그 gate run note의 `CommandResult`로 남긴다. gate 명령이 없으므로 무관한 Go 패키지 재실행 판정은 적용하지 않는다. continuation 생성은 병합 tree gate 실패와 같은 경계이며 `continue{base:H,candidate:code,gate_run}`으로 §4.8의 round와 상한을 따른다.

**저장소 거부 질문.** PR 생성·auto-merge 요청 실패(취소 제외) 또는 기다리던 PR의 미병합 닫힘은 끄기·확인 뒤 merge의 `needs_input`으로 끝낸다. `a.question`과 merge result의 `question`에는 고정 문구로 호출 이름·gh exit code·PR 링크와 저장소 설정(auto-merge·merge commit 허용·권한·검사)을 고친 뒤 답하면 같은 attempt의 merge를 다시 한다는 안내를 넣는다. 생성 실패로 PR 링크가 없으면 대상 저장소의 PR 목록 링크를 쓴다. gh stderr 원문은 질문에 넣지 않고 merge run의 gh 호출 note로 안내한다. Maestro가 먼저 보되 저장소 설정은 사람 소유 환경이므로 사람에게 넘긴다. 답 뒤에는 worktree·PR을 유지한 같은 attempt의 merge로 재진입하며, 닫힌 PR만 있으면 같은 브랜치에 새 PR을 연다.

merge queue를 쓰는 base는 지원하지 않는다. 큐에서는 auto-merge 끄기가 효과 없이 성공할 수 있기 때문이다. up-to-date 보호 규칙을 쓰면 다른 PR이 병합될 때마다 새 게시와 원격 검사가 반복될 수 있다. PR은 닫지 않고 원격 브랜치도 지우지 않으며, 다음 게시는 같은 열린 PR을 이어 쓴다. 삭제는 저장소의 자동 브랜치 삭제 설정과 사람이 맡는다.

구현 위치: `core/engine/merge.go`, `main_merge.go`, `pull_landing.go`, `goal_branch.go`, `merge_gate.go`, `line_merge.go`.

#### 4.3-7 done과 attempt 실패

게시 결과 저장 뒤 `merged_commit`과 done 전이를 기록하고 의존 Task의 준비 여부를 다시 계산한다. 그 뒤 Task worktree·브랜치·attempt 출력을 정리한다. 정리 실패여도 done과 적용된 commit은 유지하며 오류를 반환해 엔진 실행을 끝낸다. 같은 candidate를 다시 병합해 정리를 숨기지 않는다. done 또는 attempt 실패가 저장되면 다음 tick이 Task 캐시 유지 worker를 cancel·join한다(§4.3-2).

소모 실패는 salvage 전에 진행 중 merge를 abort하고 §4.8의 `after_abort`를 기록한다. base 대비 diff(untracked 포함)를 `<project>/.theora/salvage/<goal>--<task>--a<attempt>.patch`에 쓰고 run을 닫는다. worktree·브랜치·소유 표식·attempt 출력은 남기며 다음 prepare가 이어받기를 판정한다. 삭제는 done 뒤, 이어받지 않기로 판정한 prepare, 사람이 정리할 때뿐이다. Goal close도 worktree를 지우지 않는다.

다음 attempt에는 실패 종류·마지막 submit 요약·salvage(최대 200 KiB)·마지막 gate 출력 또는 findings를 전달한다 (§7.7). patch는 보조 입력이지 자동 적용 명령이 아니다. patch가 없거나 읽히지 않으면 원본 task·run·stage를 가진 WARN과 함께 patch만 비워 전달하며, 이 부재로 attempt를 실패시키지 않는다.

구현 위치: `core/engine/attempt.go`의 `fail`·`finish`, `scheduler.go`의 `applyCompleted`, `reset.go`·`inherit.go`.

### 4.4 run 실패와 admission 정지

run failure enum은 `no_submit`, `empty_candidate`, `gate_failed`, `review_rejected`, `merge_conflict`, `conflict_unresolved`, `merged_gate_failed`, `merge_raced`, `budget_exhausted`, `line_budget`, `compaction_failed`, `no_progress`, `provider_unavailable`, `provider_rejected`, `tool_denied`, `needs_input`, `interrupted`, `internal_error`다 (`core/graph/model.go`). `internal_error` result에는 원인 `error`를 2,000자까지 남기고 Task stage 실패를 WARN `stage failed`로 기록한다.

- `interrupted`·provider 장애·질문·`conflict_unresolved`는 attempt를 소모하지 않는다. continuation이 있는 충돌·병합 tree 실패도 Task 전이 없이 같은 attempt의 round를 연다. 나머지는 소모하되 아래 예산 대기는 예외다.
- `provider_unavailable`: ready로 돌아가고 새 run admission은 `provider_backoff` 동안 멈춘다. 연속 발생마다 2배, 최대값과 초기값은 §11이며 성공한 completed 응답은 초기화한다. 진행 중인 다른 attempt는 계속한다.
- `provider_rejected`: 로그인·자격 수정 안내 뒤 auth 파일 변경을 확인할 때까지 새 run admission을 멈춘다. `ErrProviderRejected`와 `context_length_exceeded`가 아닌 failed 응답이 auth pause 대상이다. 과부하·서버 장애·모델 미지원은 unavailable 쪽이며 인증 pause로 바꾸지 않는다. provider별 분류·계정·모델 사슬은 §8을 참고한다.
- provider 실패 run의 `fail`도 worktree·브랜치·출력을 지우지 않고 salvage를 남긴다. 실패 run은 이력에 남는다. backoff·auth pause는 메모리 상태라 엔진 재시작 시 초기화한다. `canStart`가 풀린 뒤 §4.7로 같은 attempt·round를 잇는다.
- `budget_exhausted`: 입력·provider 컨텍스트 초과는 attempt 소모 실패이며 auth pause하지 않는다. implementer의 토큰·시간 한도(`budget: "limit"`)만 attempt를 소모하지 않고 `budget_exhausted: ` blocked로 대기한다. 승인 판단은 §3.6, 한도 이월과 agent 예산은 §7.6을 참고한다. `line_budget`은 §4.8의 별도 대기다.
- `compaction_failed`: planner·delta·checkpoint 상한·축약 결과 검증 실패는 자동 재시도나 조용한 절삭 없이 실패시킨다. compaction 요청의 provider 오류는 같은 provider 분류를 따른다 (§7).
- `needs_input`: implementer의 `ask_user` 또는 PR 착륙의 저장소 거부 질문으로 `blocked`, reason `needs_input: <질문>`이 된다. 답은 가장 최근 needs_input run에 `operator_answer` note로 붙고 `Answer` 전이로 ready가 된다. payload의 `Question`·`Answer` 키 대소문자는 그대로이며 여러 답 중 마지막 것을 읽는다. implement 질문의 답 뒤에는 §4.7처럼 같은 attempt·round의 implement를 잇고, 복원 불가면 같은 attempt의 prepare와 packet의 `# Operator answer`를 쓴다. 답 진입은 ID가 가장 큰 run이 아니라 중첩 gate를 제외한 바깥 실행 단계의 질문·답을 선택한다. merge 질문의 답은 같은 attempt·round의 merge를 다시 열어 PR 게시를 판정한다. 질문은 attempt를 소모하지 않는다.

로컬 main 전진·issue 후처리 실패는 Task 실패가 아니다. 마지막 Task의 durable done 뒤 Goal의 모든 Task가 done이면 issue를 닫는 후처리는 §19를 따른다. hosting이 없거나 issue 0이면 진행을 기다리지 않는다.

구현 위치: `core/engine/provider.go`, `provider_entry.go`, `answer.go`, `line_budget.go`, `attempt.go`, `core/graph/transition.go`. gate 출력 전달은 §6을 참고한다.

### 4.5 동시성과 스케줄러

- 새 attempt는 `max_parallel_tasks`를 넘겨 시작하지 않는다 (§11). `Deps.Slots`가 있으면 `Available()`이 돌려주는 이 프로젝트의 한도(합친 한도에서 다른 프로젝트 점유를 뺀 값)를 자리 양보와 admission에 함께 쓴다. 실제 dispatch 직전에 `Take(n)`으로 그룹 전체를 한꺼번에 얻고, 거부되면 그 그룹은 시작하지 않는다. 비교 그룹의 일부만 자리를 얻지 않는다. 띄우지 못한 예약은 즉시, 띄운 job의 자리는 worker가 종료할 때 `Give(n)`으로 돌려준다. 슬롯 공급자는 취득·반납을 mutex 아래 직렬화하고 반납 뒤 모든 프로젝트를 깨운다. nil이면 설정 한도만 쓰는 프로젝트 단독 동작이다. 수를 낮춰 이미 넘친 점유는 종료하면서 줄어들며, 낮추는 것만으로 멈추지 않는다. 같은 Task의 attempt를 동시에 둘 시작하지 않는다. implement·gate·review는 Task 간 병렬이고 merge만 전역 mutex로 직렬이다.
- touches는 `\`를 `/`로 바꾸고 소문자화·clean한 경로의 양방향 포함으로 배제한다. 이 비교 안에서만 끝 `/`를 떼며, 루트는 전체 경로를 포함하고 나머지는 같거나 부모 경로 뒤 `/`로 이어진 자식만 포함한다. 파일 이름이 이어지는 다른 파일·디렉터리까지 잠그지 않기 위해서다. `limits.shared_paths`는 shared 경로가 선언을 포함할 때만 배타 경로에서 빼며, shared를 포함하는 넓은 선언은 남긴다. 선언이 전부 shared면 다른 Task를 막거나 막히지 않는다. 빈 touches가 저장된 Task는 혼자 실행한다. 새 Task의 touches는 필수다. 권한인 allowed·lane paths는 파일 묶음을 이름 접두로 허용하므로 정규화에서 끝 `/`를 보존한 이름 접두 판정을 쓴다. touches의 allowed 포함 검사·쓰기 허용·lane 겹침과 잠금·설계 리뷰의 관련 Task 판정도 이 이름 접두 관계를 쓴다. touches 배제는 스케줄링이지 쓰기 금지가 아니며 선언 밖 변경은 리뷰 입력에 표시한다.
- 점유는 running Task에서 `continued`에만 있고 `active`에는 없는 멈춘 attempt를 뺀 것이다. active 없는 continued는 후보이지 점유가 아니다. 새 후보와 허용된 이어 가기의 시작·보류·멈춤은 정렬된 후보를 한 번 탐색해 함께 정한다. 계약 1의 순서는 §4.10, 계약 0의 순서는 그 소절을 따른다. 계약 1의 process continued는 같은 Goal 우선순위 안에서 새 후보보다 먼저 자리와 touches를 받는다. 선택된 paused는 새 후보보다 무조건 앞세우지 않는다. 반쯤 고친 worktree의 파일을 다른 Task가 먼저 고쳐 head sync와 충돌 round 비용이 생기는 것을 줄이기 위해서다.
- 비교 Task(`Compare != ""`, `Isolated`)는 touches 배제를 양방향으로 건너뛰되 같은 Task 중복은 금지한다. 같은 `Pair`의 ready arm은 남은 슬롯이 그 수 이상일 때 같은 Tick에 모두 dispatch한다. 부족하면 그 그룹을 건너뛰고 뒤 후보를 본다. ready arm 하나라도 실행 범위·선택에서 빠지면 그룹 전부 보류한다. running·done·blocked인 arm은 그 수에 세지 않아 다음 attempt가 홀로 시작할 수 있다. 비교 선택을 읽는 동안 generation이 바뀌면 그룹을 보류하며, 그룹 승인 뒤 arm 사이의 종료는 그 그룹을 일부만 시작시키지 않는다.

순위 있는 후보가 자리나 touches 때문에 들어가지 못할 때만 자리 양보를 판단한다. 멈출 수 있는 점유는 그 후보보다 순위가 낮은(순위 없음 포함) 일반 Task의 열린 implement이며, 같은 순위·높은 순위, gate·review·merge, 비교 Task·슬롯 밖 Goal review는 대상이 아니다. 이미 멈추는 중인 점유를 뺀 뒤 후보와 touches가 겹치는 점유 전부를 골라야 하고 하나라도 멈출 수 없으면 그 후보의 양보를 건너뛴다. 그래도 병렬 수 안 자리가 부족하면 멈출 수 있는 나머지에서 ① 후보에게 순위를 준 우선 Goal 묶음의 touches와 겹침 → ② 낮은 순위 → ③ 늦은 launch 시각 순으로 더 고른다. 묶음은 그 Goal의 미완료 Task와 전이 선행 전체이며 다른 우선 Goal과 공유하여 더 높은 실행 순위를 받은 선행도 포함한다. launch 시각은 job을 띄울 때 주입된 Clock으로 기록한다. 필요한 점유를 모두 멈추면 후보가 들어갈 수 있을 때만 멈춤을 고른다.

양보받는 후보는 점유가 풀릴 때까지 보류하며 이후 후보에 대해 자리 하나와 자기 touches를 잡는다. 이미 멈추는 중인 점유는 풀릴 자리로 세어 같은 후보 때문에 더 멈추지 않고, 보류는 저장하지 않고 판단마다 다시 계산한다. 이는 먼저 풀린 Task나 낮은 후보가 우선 후보의 자리를 다시 차지하지 않게 한다. 시작 목록은 `Startable`처럼 touches만으로 고르되 보류 후보를 점유로 더하며, 슬롯으로 자르지 않는다. 점유 수 O, 그중 멈추는 중(이번에 고른 것 포함) S, 보류 수 H일 때 시작 자리 수는 `min(max_parallel_tasks − O, max_parallel_tasks − (O − S) − H)`다. 앞의 값은 지금의 상한, 뒤의 값은 멈춤 뒤 보류 후보의 예약을 지킨다. 보류 후보가 쓸 자리는 멈추는 점유가 내줄 자리이므로 지금 빈 자리에서 두 번 빼지 않는다. 이 시작 목록과 자리 수를 `startCandidates`에 넘겨 비교 쌍의 그룹·슬롯 규칙은 한 곳에서 적용한다. 순위 있는 후보가 없으면 시작 목록은 `Startable`과 같고 보류는 없다.

점유 job이 implement run을 열어 양보 가능한 상태가 되면 엔진을 깨워 admission을 다시 판단한다. gate 실패·review 지적·충돌 뒤 구현 재진입도 같은 stage 진입 사건을 쓰므로 attempt 전체 종료나 추가 사용자 조작을 기다리지 않는다. 멈출 수 있는 열린 implement 판정부터 순수 판단 함수 호출·종료 표시·cancel까지는 `stageMu` 아래에서 한다. 종료 표시 직전에 실행 generation이 `readExecution` 때와 같은지, 보류 후보 모두가 시작 직전과 공유하는 선택·현재 상태 재검사를 통과하는지 확인한다. 현재 상태는 ready·paused 또는 process continued인 running이어야 한다. 하나라도 어긋나면 이번 판단에서는 아무것도 멈추지 않고 다음 판단에서 다시 계산한다. 이 재검사는 generation이 변하지 않는 Goal 닫기 같은 상태 변화도 잡으며, stage 잠금은 판정과 종료 표시 사이에 gate가 열리지 않게 한다. 통과하면 고른 job만 종료 표시·cancel하고 실행 선택은 유지한다. INFO `priority pause`에 멈춘 Task와 양보받은 Task를 남긴다.

엔진은 시작 시 한 번, 이후에는 wake를 받아 Tick한다. 주기 tick 타이머는 없다. wake 전달·자기 시각 예약·프로세스 종료·재빌드와 교체의 소유권은 §15를 참고한다. Tick의 순서는 다음과 같다 (`core/engine/scheduler.go`).

1. 호스트가 전달한 공유 설정과 판본 읽기. 같은 판본은 엔진별로 재적용하지 않는다.
2. `e.mu` 아래 최초 reset, designer 중단·Task 중단 처리, 완료 수집. 엔진이 정지 중이면 새 worker를 시작하지 않고 여기서 끝낸다.
3. 회고 카드 동기화 시작, 실행 제어 읽기 뒤 Task 캐시 유지 worker를 저장 상태로 맞추고(§4.3-2), 로컬 main 전진, 설계 발행, 위키 게시, 재빌드·교체 판정, curator 확인을 한다. 같은 Tick에서 시작한 빌드도 curate 시작을 미루며 빌드·교체 대기 중에는 curate 알림만 남긴다. 교체가 결정되면 curator를 확인하지 않고 재시작 reset의 알림으로 남은 쌍을 다시 본다. 교체 대기 중이면 designer만 시작하고 admission을 하지 않는다.
4. ready 계산, Goal review 처리·시작. `canStart`가 참이면 brief → designer → (ancillary 허용 시) retro → check → grade → wiki → Maestro를 확인하고 빈 슬롯만큼 attempt를 시작한다.
5. 승인된 명령을 확인한다. 정상 Tick 종료 시 다음 회고 시각을 예약한다.

백그라운드 슬롯은 brief·cardSync·retro·check·grade·wiki·maestro·approved·goalReview·curator와 설계 대화별 designer다. 고정 칸은 `backgroundSlots` 한 목록에서 완료 수거·종료 취소와 합류·교체 대기 조회에 공급하며, curator를 교체에서 기다리지 않는 정책은 별도로 유지한다. Task 슬롯을 쓰지 않으며 역할별 시작 정책은 §12·§20을 따른다. brief는 한 번에 하나, 가장 오래된 미완료 요청부터이며 예약 Goal `theora-briefer`의 stage `brief`, attempt 0을 쓴다. Maestro는 한 번에 하나, stage `maestro`, 대상 Task의 현재 attempt와 그 Task의 n번째 Maestro round를 쓴다.

Tick이 `e.mu` 아래 슬롯 생성·수집을 소유한다. `startBackground`는 메타·슬롯을 공개한 뒤 worker를 시작하고 worker는 완료 값을 보내고 wake할 뿐이다. 완료 수집은 attempt → brief → cardSync → retro → check → grade → wiki → maestro → approved → goalReview → curator → 대화별 designer 순이며 첫 오류에서 멈춘다. 완료 값은 한 번 소비한다. poll이 있는 Goal review는 Task 마무리 확인 실패 시 결과를 되돌려 소유권을 유지한다. `waitBackground`는 받은 완료 값을 채널에 돌려놓아 마지막 수집에 남긴다. 대기 상한 30초 초과 오류는 `read job shutdown exceeded 30s`다.

승인된 명령은 admission 뒤 승인됐고 결과 없는 요청의 첫 항목 하나를 시작한다. Task 슬롯·실행 선택·mode·provider 상태와 무관하되 교체 대기나 엔진 정지 중에는 시작하지 않는다. 실행 직전 요청의 유효성을 다시 검사한다. 정지·교체 대기의 읽기 작업에 포함되며, 결과 저장 전에 엔진이 끊기면 다시 실행될 수 있다. 승인·출력·보안 계약은 §12·§13을 참고한다.

`touch_waits`는 admission 뒤 실제 점유와 시작한 후보를 active로, 시작하지 않은 후보를 waiting으로 나누어 `graph.TouchWaits`로 계산한다. shared·비교 배제도 위 규칙과 같다. run.state에는 바뀔 때만 쓰고 admission이 없던 Tick은 `{}`다. 엔진은 이 표시용 값을 판정 입력으로 읽지 않는다. issue 대기는 scheduler에 없다.

구현 위치: `core/engine/scheduler.go`, `background_jobs.go`, `execution.go`, `approved_run.go`, `run_state.go`, `core/graph/ready.go`.

### 4.6 재기동 reset

시작 시 단 한 번 실행 기록과 worktree로 이어 갈 수 있는지 판정한다. upstream 모드는 시작 시 판정해 캐시하고 재시작 때만 바뀐다. 로컬 엔진 ref 초기화·symbolic ref 거부와 부모 냉기동 경계는 §9·§15를 참고한다.

reset은 슬롯 밖 열린 run을 정리하고 running Task의 열린 run 전부를 먼저 `interrupted`로 닫는다. merge 안의 gate run도 포함한다. 그 뒤 §4.7로 복원 가능한 Task는 running을 유지하고 기존 worktree·브랜치로 `continued`에 둔다. 복원 실패는 task·attempt·사유를 WARN으로 남겨 그 Task만 ready로 reset하며 attempt를 늘리지 않는다. worktree·브랜치는 지우지 않고 다음 prepare에 맡긴다. integration worktree는 다시 만든다. 계약 1 냉기동으로 paused가 된 비교의 열린 run도 interrupted로 닫아 provenance를 유지하고 비교 전용 시작을 기다린다.

프로세스 교체는 작업의 실행 의도를 유지하는 재기동이고 사용자 종료의 paused 처리와 다르다 (§4.10). 복원된 Task도 실행 제어·의존·슬롯·touches를 통과해야 실제로 시작한다. reset 때 한도를 넘겨 일괄 재시작하지 않는다.

구현 위치: `core/engine/reset.go`의 `resetTasks`·`resetSideRuns`, `restart.go`의 `interruptOpenRuns`.

### 4.7 이어 가기·재진입·worktree 이어받기

#### 같은 attempt의 복원

별도 attempt checkpoint를 저장하지 않는다. 현재 attempt의 runs·events·worktree를 읽고 Maestro run은 attempt stage 순서에서 제외한다. done 비교 Task의 grade는 attempt 재진입 대상이 아니다. reset은 열린 grade를 interrupted로 닫고 전용 worktree를 정리하며, 성공 기록이 없으면 별도 대기열에서 다시 시작한다. base·candidate·round·submit·gate 출력·findings·dispositions·질문·답을 복원한다. `continue`, `synced`, `head_sync`도 적용하며 `after_abort`의 base·candidate는 같은 run의 continue보다 우선한다. merge의 continuation은 그 안의 gate 기록을 검사한 뒤 적용한다.

예약 Task의 lane·원인 판정 자식 run은 부모 Task의 복원 순서에 들어가지 않는다. 판정 중 중단된 열린 자식은 초기화에서 interrupted로 닫고 부모 implement를 잇는다. 결과 없는 submit 호출은 대화에서 빠지므로 재제출하면 succeeded 판정이 없는 경우 다시 판정한다. succeeded 저장 뒤 안내 저장 전에 중단됐다면 새 판정 없이 저장 결과를 사용한다 (§4.3-2).

대화는 다음 순서로 복원한다.

1. 마지막 본 `model_request`의 Items를 기준으로 한다. compaction delta 요청 자체는 본 대화가 아니다.
2. 뒤의 `model_response` Items를 붙인다.
3. `tool_result`를 call_id로 짝지어 붙이고 결과 없는 function_call은 제외한다.
4. 중단된 implement를 이을 때만 RoundMessage 자리에 `# Restart`를 붙인다. 본문은 “프로세스가 재시작됐다. 마지막 기록 뒤의 tool 호출은 실행되지 않았을 수 있다. worktree는 그대로다. `git status`·`git diff`로 확인하고 계속하라.”다. provider 실패 뒤에는 첫 문장을 “provider 요청이 실패해 run이 끝났다(<kind>).”로 바꾼다.

Refresh 요청·응답 쌍은 기록에만 남고 대화 snapshot·응답 Items·입력 측정에는 쓰지 않는다. 요청 참조 인덱스는 유지해 뒤의 본 요청을 같은 방식으로 재조립한다. 예산 이월의 토큰·target·첫 응답/compaction 직후 상태, implement 실행 시간, 마지막 응답 target·Sink의 priorTarget, 답 뒤 본 요청 판별에서도 Refresh를 제외한다. 보조 캐시 읽기가 실제 대화를 되감거나 예산·실행 시간을 소모하게 하지 않기 위해서다. compaction 요청 판별(`CheckpointRequest`)은 그대로다.

새 fix round를 열 때는 `# Round n`만 보내며 Restart를 함께 보내지 않는다. review-fix implement를 중단 지점부터 이을 때는 Restart에 현재 findings를 붙여 dispositions 의무를 유지한다. 답 뒤 재진입은 `# Operator answer`와 현재 findings를 쓴다. 첫 요청 전에 다시 끊겨도 같은 round의 `continued_from`과 요청 없는 implement를 거슬러 답·한도 승인 원본을 찾아 같은 메시지·대화로 잇는다. 본 요청이 이미 있었다면 Restart 경로다.

| 마지막 stage·기록 | 재진입 |
| --- | --- |
| prepare | ready reset 뒤 같은 attempt의 prepare. 중단된 이어받기 이동도 먼저 완결한다. |
| implement, 본 요청 있음 | 같은 attempt·round의 새 implement run에 복원 Prior와 Restart를 보낸다. |
| implement, 본 요청 없음, round 1 | packet을 다시 채워 implement를 시작한다. 대화·이월 예산은 초기화한다. |
| implement, 본 요청 없음, round ≥ 2 | round를 일으킨 gate·review를 같은 candidate로 다시 한다. 병합 tree·충돌 continuation이면 그 round의 implement를 다시 연다. 답·승인 chain은 위 예외를 따른다. |
| capture | `capture_sync` 의도가 있으면 §4.8의 새 capture run으로 완결한다. 그 밖에는 HEAD와 직전 candidate(없으면 base)를 비교해 commit됐으면 채택하고, 아니면 capture한다. 충돌 round는 새 head가 HEAD의 조상이고 MERGE_HEAD가 없고 dirty가 아닐 때만 commit됨으로 본다. |
| gate | 같은 candidate로 gate를 다시 실행한다. 실패하면 복원한 implementer 대화의 fix round다. |
| review | 현재 candidate·검사 입력에 맞는 성공 후보 gate를 먼저 고르고 없으면 같은 round의 gate부터 다시 실행한다. 선택한 gate 결과가 복원할 리뷰 대화의 첫 packet에 실린 결과와 같을 때만 판정 없이 끝난 연속 review 중 model_response가 있는 가장 최근 대화를 잇는다. 그 밖에는 현재 검사 결과를 넣은 새 review다. gate 정의가 없으면 gate 없이 대화를 잇는다. |
| merge·capture의 충돌 continue | base=새 head, candidate 비움, previous candidate를 기억하고 round+1 implement를 연다. |
| merge의 병합 tree continue | base·candidate를 continue에서 복원하고 round+1 implement를 연다. |
| merge (중첩 gate 포함), continue 없음·저장소 거부 질문 답변 | 기록 의도의 종류로 게시를 판정해 기록된 결과로 마친다. PR 미병합이면 열린 PR head=마지막 기록 commit이고 현재 main head=기록 head일 때 `code`로 `budgetCodeCommit`을 복원하고 병합·gate 없이 auto-merge를 다시 걸어 기다린다. 그 밖에는 §4.3-6을 처음부터 실행하며, 판정 오류는 게시 불명확으로 running과 자료를 유지한다. |

review 대화의 첫 item은 user message이며 `\nDiff: <base>..<candidate>\n`을 포함해야 한다. 아니면 task·attempt·run·사유를 WARN으로 남기고 Task reset 없이 새 packet으로 review한다. 같은 reviewer CacheKey `<goal>/<task>/a<n>/reviewer`, Prior·PriorTarget·Continued를 쓰고 첫 요청 전에 `continued_from` note를 남긴다. interrupted 종료 시 note를 result에도 옮긴다. 중단된 review는 앞의 findings·dispositions를 덮지 않는다. review용 Restart 본문은 “프로세스가 재시작됐다. 마지막 기록 뒤의 tool 호출은 실행되지 않았을 수 있다. 같은 diff의 리뷰를 이어서 하고 `submit_review`로 끝내라.”이며 provider 실패 첫 문장 교체도 같다. 예산 이월은 §7.6을 따른다.

run 순서 검사는 `captureWithoutGate`로 `gate: "absent"`가 저장된 capture → review를 round 1부터 허용한다. 표식 없는 gate 생략이나 근거 없는 merge 직행은 거부한다. worktree·소유 표식·브랜치 누락, event 파싱·run 순서 불일치로 복원할 수 없으면 시작 시에는 그 Task만 reset한다. 실행 중 ready 재진입의 provider·답 경로는 WARN 뒤 같은 attempt의 prepare로 간다. history는 provider 실패 run의 salvage를 전달하되 그 앞 실패 요약·gate 출력·findings를 provider 실패로 덮지 않는다.

시작 밖에서도 같은 복원 함수를 쓴다: provider 실패 뒤 `providerEntry`, 답·한도 승인 뒤 `answeredImplement`·`budgetLimit`, interrupted merge의 `pendingMerge`, 코드 예산 승인 뒤 `grantedLinesEntry`, 계약 1 paused 재시작이다. `sameAsInterrupted`는 interrupted와 provider 실패를 같은 순서 검사 대상으로 받는다. 이들은 새 attempt를 강제로 만드는 경로가 아니다.

사람의 답을 기다리는 blocked Task도 §4.3-2 Task worker의 범위다. implementer의 `ask_user` 뒤 Maestro가 사람에게 넘겨도 같은 원본과 비용 누계로 유지하며, 답·한도 승인·line 승인 뒤 새 implement run을 연 직후 합류한다. Task 닫기·사용자 정지는 다음 tick에 합류하고 다시 시작하지 않는다. worker는 `readWorkersActive`에 들지 않아 엔진 교체 대기를 막지 않는다(§15).

#### implement를 열기 전 head sync

이어 가는 implement의 첫 요청 전에 main head가 base와 다르면 worktree 상태부터 본다. pending merge·dirty이면 편집과 base를 유지한다. 깨끗하면 main head를 병합하고, 성공 시 base와 round ≥ 2의 candidate를 병합 commit으로 바꾼다. 충돌이면 abort하고 이전 base·편집을 유지한다. 병합 거부도 편집을 보존한다. 결과는 `head_sync{from,to,outcome,candidate}` note로 남긴다 (`same`·`merged`·`conflict`·`dirty`·`pending_merge`). 재진입은 note의 merged 결과와 HEAD를 대조해 적용한다. 동기화한 새 candidate에 성공 gate 기록이 없으면 무변경이어도 gate를 생략하지 않는다.

`same`은 안내하지 않고 나머지 결과는 결과별 고정 문구를 Restart·round 메시지에 덧붙인다. `merged`는 병합한 head·HEAD와 새 diff 기준을 알린다. `conflict`·`dirty`·`pending_merge`는 통합 head가 병합되지 않았고 base가 그대로라 그 사이 main에 들어간 선행 Task 변경이 worktree에 없을 수 있음을 알린다. 다시 prepare·동기화를 요청하지 말고 작업을 마쳐 submit하도록 안내한다. 엔진은 capture(무변경 병합 tree round면 merge)에서 그때의 통합 head를 반영하고 충돌하면 같은 attempt의 충돌 round를 열므로 선행 변경이 필요한 검사는 그 뒤 확인한다. `pending_merge`에는 충돌 표식을 풀어 진행 중인 병합을 먼저 마치고, 표식이 남으면 capture가 commit 전에 `conflict_unresolved` round로 돌려보낸다는 안내도 붙인다. 구현자가 선행 변경이 없다는 이유로 재-prepare를 묻지 않게 하기 위한 안내이며 병합·abort·base 유지 동작은 바꾸지 않는다.

#### 다음 prepare의 worktree 이어받기

확인 없이 지우지 않기 위해 새 worktree 생성 전에 다음 순서로 찾는다.

1. 현재 attempt의 앞선 prepare에서 `inherit_move` note가 있고 같은 journal의 `inherit_move_done`이 없는 이동 중 가장 큰 journal_run 하나.
2. 현재 attempt 번호 경로의 소유 worktree.
3. 이 Task의 다른 attempt run에 나온 경로 중 소유 worktree. 여러 개면 가장 큰 run id를 가진 번호를 쓰고 나머지 소유 자료를 정리한다.

기록한 마지막 commit은 최신 기록부터 capture candidate·sync된 implement candidate·병합 continue candidate·prepare inherited.head·prepare base에서 찾고 after_abort를 우선한다. worktree·소유 표식·git 등록이 일치하고, 기록 commit이 HEAD의 조상이며, dirty이거나 HEAD가 그 attempt base와 다를 때 이어받는다. 남은 변경은 carry commit한다. 번호가 다르면 먼저 `inherit_move{from,to,from_branch,to_branch,commit,journal_run}` note를 쓰고 브랜치 rename → worktree move → 소유 표식 교체 → attempt 출력 이동 순으로 옮긴다. 같은 번호면 제자리에서 쓴다.

중단된 이동은 등록·브랜치·소유 표식·출력 위치로 완료된 단계를 건너뛰어 완결한다. 양쪽 브랜치가 모두 있거나 모두 없는 등 판정 불가면 소유가 확인된 이름만 정리한다. 이동을 끝내거나 포기하면 `inherit_move_done{journal_run,outcome: inherited|abandoned}` note를 남겨 다시 고르지 않게 한다. 새 prepare가 note 전 다시 끊겨도 원래 journal을 찾는다.

이어받은 tree는 위 head sync로 main을 맞춘다. 충돌해도 abort 뒤 tree와 이전 base를 이어받고 첫 capture의 충돌 round에 맡긴다. prepare result에 `base_commit`, `inherited{attempt,head,conversation}`을 남긴다. 이어받지 못하면 사유를 WARN으로 남긴 뒤 소유 worktree·브랜치·출력을 지우고 새 base에서 만든다. salvage는 이 경우의 보조 입력이다.

대화는 실패 종류에 따라 결정한다. `merged_gate_failed`·`merge_raced`·`budget_exhausted`의 limit 실패는 본 요청이 있는 이전 implement 대화를 이어 `# Attempt <n>`으로 시작한다. context·입력 상한과 그 밖의 소모 실패는 새 대화다. 대화 복원만 실패해도 tree는 그대로 쓰고 새 대화를 시작한다. head sync의 전체 결과를 전달해 대화를 잇는 `# Attempt <n>` 안내와 새 대화 packet의 `Inherited worktree` 줄에 위와 같은 결과별 문구를 붙인다. 병합하지 못한 head와 다음 절차를 두 대화 경로 모두에서 알리기 위해서다. prepare의 base는 `merged`면 병합한 통합 head, 아니면 기록 base를 유지한다. 새 attempt는 round 1·새 예산이며 이전 findings는 참고용이다. 이어받은 tree가 있으므로 packet에 salvage 본문을 중복 주입하지 않는다. 비교 attempt는 이 절에서도 고정 base를 벗어나 sync하지 않는다.

구현 위치: `core/engine/restart.go`, `restart_runs.go`, `restart_order.go`, `restart_stages.go`, `conversation_events.go`, `head_sync.go`, `provider_entry.go`, `answer.go`, `inherit.go`·`inherit_move.go`.

### 4.8 round 종류와 코드 예산 대기

#### fix·무변경·병합 tree round

gate·review·병합 tree·원격 필수 검사 실패가 여는 보통 round는 `max_fix_rounds`에 센다. 무변경 fix도 한 round를 쓴다. gate가 연 round에서 변경 없이 submit하면 같은 candidate로 gate를 다시 한다. review가 연 round는 candidate와 검사 입력이 이 attempt의 성공 후보 gate 기록과 같을 때만 gate를 건너뛰고 dispositions를 담아 review로 간다. 검사 입력은 Task `checks` argv 목록, 정렬한 2a의 (production 파일, `check` argv) 목록, attempt base commit이며, 이 셋의 JSON SHA-256을 후보 gate result의 `checks_key`로 남겨 대조한다. key가 없거나 다르면 같은 candidate라도 gate를 다시 연다. 성공 gate를 재사용할 때는 일치하는 가장 최근 run의 출력과 원문 참조를 함께 선택한다. 리뷰 재진입과 첫 요청 전 중단된 review-fix implement의 재진입에도 같은 대조를 적용한다. 새 gate가 필요하거나 선택한 출력이 복원할 리뷰 대화의 첫 packet에 실린 출력과 다르면 예전 reviewer 대화를 잇지 않고 현재 근거로 새 리뷰를 시작한다. 재실행 gate는 review 뒤, 또는 요청 없는 fix implement에서 원래 review round로 돌아온 자리에 기록되며 반복 재시작에서도 같은 순서로 복원한다. head sync가 candidate·base를 바꾸거나 검사 argv·되돌릴 production 파일이 바뀌면 이 지름길은 쓸 수 없다.

병합 tree gate 실패는 아래 세 조건을 모두 만족할 때 같은 merge run·동일 tree에서 한 번만 새 gate run으로 재실행한다. main 경합으로 merge를 반복해도 재실행 허용량은 하나다.

1. 실패 명령 argv가 `go`, `test`로 시작하고 stdout·stderr가 잘리지 않았다.
2. 전체 출력에 `[build failed]`·`[setup failed]`가 없고, `FAIL<TAB>` 줄이 하나 이상이며 모두 `FAIL<TAB><import path><TAB><시간>` 형식이다. 단독 FAIL·테스트 개별 FAIL은 이 판정에 쓰지 않는다.
3. 병합 tree의 go.mod module로 모든 실패 패키지를 저장소 상대 디렉터리로 바꿀 수 있고 어느 디렉터리도 후보 diff의 파일을 담지 않는다. 하위 디렉터리까지 포함한다. 루트 패키지는 루트 파일 변경이 있으면 제외한다. go.mod·go.sum·theora.gate.json 변경도 재실행을 막는다.

재실행 전 `merged_gate_rerun{gate_run,packages}` note를 남긴다. 재실행도 실패하거나 대상이 아니면, 보통 round 상한 미만에서는 merge를 `merged_gate_failed`와 `continue{base:H,candidate:M,gate_run}`으로 닫고 같은 attempt·대화의 round+1 implement로 간다. Task는 running 그대로다. 첫 요청 전에 worktree를 M으로 ff-only 이동하며 이미 M 위에 있으면 유지한다. 판정 불가능한 HEAD는 internal_error다. Budget commit이 있으면 그것을 뺀 코드 병합 commit M을 넘긴다. 상한이면 attempt를 소모한다. 원격 필수 검사 실패도 같은 continuation 생성 함수와 round 상한을 쓰며 로컬 gate 정의가 없어도 같다. PR auto-merge 끄기·확인 뒤에 실패 gate run을 기록하고 `candidate`에는 게시 의도의 `code`를 넣는다. 무변경 submit도 한 round를 쓰며, 같은 commit을 다시 게시하면 push 없이 같은 원격 실패가 다음 round를 연다. 원격 검사를 재실행하는 별도 동작은 없고, 일시 실패의 재실행은 사람이 GitHub에서 요청한다. 다음 merge는 auto-merge를 다시 걸어 검사 통과 시 착륙을 기다린다.

그 round에서 변경이 있거나 충돌 commit을 채택했다면 capture sync → 후보 gate → review → merge다. 무변경으로 M을 유지하고 충돌 commit을 채택하지 않았으며 원래 후보 C와 현재 `checks_key`에 맞는 성공 후보 gate 기록이 남아 있으면 후보 gate·review를 생략하고 merge로 간다. capture result에 `skipped: "gate_review_unchanged_after_merged_gate"`를 기록한다. `mergedGateDue`를 유지하므로 H가 그대로여도 merge는 병합 tree gate를 다시 실행한다. 통과 기록이 없으면 후보 gate·review를 생략하지 않는다. 이 무변경 M의 capture sync는 통과 기록과 무관하게 merge에 맡긴다. continue 없이 중단된 merge는 이 지름길이 아니라 §4.3-6부터 다시 판정한다.

#### 충돌 round와 capture sync 완결

텍스트 충돌도 같은 worktree·대화에서 푼다. attempt당 충돌 round는 최대 2회이며 보통 round 수에는 세지 않는다. 세 번째는 `merge_conflict` 소모 실패다. 재시작 시 run 행의 failure·continue로 두 종류 round 수를 다시 센다.

`continue{kind:conflict,base:H,candidate:"",previous_base:B,previous_candidate:C,files,commits}`를 기록한 뒤 다음 implement에서 Task worktree에 H를 병합한다. HEAD=C·MERGE_HEAD 없음이면 병합하고, 이미 merge 중이면 그대로 둔다. C의 후손인 해결 commit은 잃지 않는다. 기록과 맞지 않는 HEAD는 internal_error다. 충돌이 남으면 파일·진입한 commit 목록과 두 변경 의도를 지키라는 round 메시지를 보낸다. 깨끗하게 병합되면 구현 없이 gate부터 갈 수 있다.

표식 검사는 줄 머리 `<<<<<<< ` → 정확히 `=======` → `>>>>>>> `인 세 줄 짝을 찾는다. 짝 밖의 Markdown 밑줄은 표식이 아니다. cached diff의 삭제되지 않은 모든 경로가 대상이라 이동한 파일도 잡으며 읽기 오류는 internal_error다. 남으면 capture를 `conflict_unresolved`, `continue.kind: conflict_unresolved`로 닫고 파일·줄 번호를 붙인 새 충돌 round를 연다. 해결 후 capture는 MERGE_HEAD가 있으면 빈 status에도 부모 둘인 commit을 만들고 H 대비 gate·review를 한다.

소모 실패의 abort 뒤에는 이전 base B·candidate C를 `after_abort{base,candidate}`에 남긴다. C는 H를 포함하지 않으므로 H를 base로 남기면 다음 sync가 잘못 생략된다. abort 뒤에도 staged blob에 표식이 남은 변경 경로만 HEAD로 되돌리고 표식 없는 편집은 유지한다.

`capture_sync` note 뒤 result 전에 중단되면 같은 round의 새 capture run이 의도를 다시 기록하고 상태로 완결한다. HEAD=C·MERGE_HEAD 있음이면 충돌 continue, HEAD가 C·H를 부모로 가진 병합 commit이면 succeeded와 synced result, HEAD=C·MERGE_HEAD 없음이면 sync를 다시 한다. 새 run의 첫 note 전 반복 중단도 같은 attempt·round의 연속 interrupted capture를 거슬러 원래 의도를 찾는다. 완료 capture·다른 stage·다른 round는 넘지 않는다. 이 경로에는 단순 HEAD 차이의 “이미 commit됨” 판정을 쓰지 않는다.

#### 코드 예산 대기

코드 예산 측정이 적용될 때 candidate gate·병합 tree 검사 전에 그 tree를 `MeasureLines`로 잰다. 상한은 그 시점 main의 예산과 이 Task 증가분의 합이다. `core_lines`·`core_package_lines`·`cmd_theora_lines` 초과는 엔진이 `line_grant{by:engine,reason:auto,over}` note로 승인한다. candidate는 현재 gate run, merged는 Merge 직후 Budget commit 전의 바깥 merge run에 쓴다. 이미 더한 증가분을 다시 승인하지 않는다. 예산 정책·수치의 정본은 §3이다.

`sqlite_tables`·`core_packages` 초과는 gate 명령을 실행하지 않고 `line_budget: <키> <측정>/<상한> …` blocked로 대기한다. attempt·round를 유지하고 막힌 gate result에 `line_budget{stage,commit,main,over}`를 남긴다. 승인은 그 run에 line_grant note를 쓰고 ready로 바꾼다. 증가분은 마지막 retry 뒤 모든 line_grant.over의 키별 합이다. candidate 대기는 gate부터, merged 대기는 현재 main에서 integration을 다시 만드는 merge부터 잇는다.

병합할 때 엔진이 증가분을 main 예산에 더한 `Budget <goal>/<task>` commit을 얹어 게시한다. candidate gate에는 그 상한 파일을 넘긴다 (§6). Task 자신이 `theora.budget.json`을 바꾸면 allowed에 있어도 submit·capture 모두 범위 위반이다. 따라서 병합 tree fix round로 넘기는 후보에는 Budget commit을 넣지 않는다.

구현 위치: `core/engine/round_stages.go`, `merge_continue.go`, `merge_gate.go`, `conflict.go`·`conflict_entry.go`·`conflict_markers.go`, `capture_sync.go`, `line_budget.go`·`line_merge.go`, `core/store/line_budget.go`.

### 4.9 Goal 사이 의존과 Goal review

#### 직접 선행과 그래프 갱신

deps의 Task id는 같은 Goal, `<goal>/<task>`는 다른 Goal을 가리킨다. 자기 Goal을 긴 형식으로 쓰거나 slug·조각 수가 맞지 않으면 `deps_format`이다. edge는 `Edge{GoalID,FromGoal,From,To}`로, GoalID·To가 후행이고 FromGoal·From이 선행이다. 빈 FromGoal은 GoalID와 같다. 같은 Goal에서는 누락·자기 의존·중복·사이클을 검증하고 교차 edge는 store에서 등록된 비예약 선행 Task인지 검증한다. 없는 선행은 오타와 구별할 수 없으므로 부분 등록 없이 `missing_dependency`로 거부한다.

같은 Goal·다른 Goal 모두 직접 선행 Task가 done이어야 준비된다. 없는 선행은 done으로 간주하지 않는다. 다른 독립 Task나 선행 Goal의 나머지 Task는 막지 않는다. closed 선행도 의존을 풀지 않으며 retry 뒤 done이 될 때까지 기다린다. `Ready`는 순수 계산으로 pending·ready 중 의존 완료를 고르고 seq → 의존 수 → Task id → Goal id 순으로 정렬한다. `DependenciesDone`이 pending→ready를 표현한다. 계약 1의 일반 admission에는 §4.10 요청 순서를 적용한다.

`goal update`는 기존 deps를 지울 수 없다. 기존 pending·blocked Task(goal-review 제외)에만 선행 추가를 허용한다. 자동 Goal review edge와 새 Task의 edge도 포함해 최종 edge를 쓴 같은 transaction에서 선행 방향을 거슬러 Goal 경계를 넘는 사이클을 검사하며 오류면 모두 rollback한다. 선행 추가가 실행 선택 snapshot을 넓히지는 않는다. 저장소의 `Edges(goal)`는 양쪽 Goal 관련 edge를 돌려주므로 엔진이 전체 그래프를 합칠 때 `edge.GoalID == goal.ID`인 것만 취해 중복하지 않는다. 저장·CLI 표시는 §5·§10을 참고한다.

#### Goal 전체 리뷰

`WithGoalReview`는 Task가 2개 이상이고 `goal-review`가 없으며 `theora-` 예약 Goal이 아닐 때 마지막 Task를 덧붙인다. 제목은 `Goal 전체 리뷰`, spec은 “이 Goal이 main에 넣은 변경 전체를 Goal의 목적·설계와 대조한 Goal 리뷰의 지적을 고친다.”다. deps는 다른 Task 전부, 등록 시 touches·allowed는 합집합이다. touches 50·allowed 100개를 넘으면 두 목록을 같은 깊이의 상위 접두로 줄여 포함 관계를 유지한다. 다른 Task의 allowed가 하나라도 비었으면 review allowed도 빈 목록이다.

그 Task의 의존과 설계 발행이 완료되면 시작 직전에 `designOnMain`으로 fetch한 main의 실제 설계 hash를 확인하고, 슬롯 밖에서 한 번에 하나, reviewer 사슬로 stage `goal_review`, attempt 0·round 0 run을 연다. 발행 표식이 같아도 main이 다르거나 fetch가 실패하면 그 Tick에는 시작하지 않는다. 성공한 리뷰 판정이 없는 실패·중단 run은 다음 실행 기회에 다시 열고 그동안 보통 attempt admission은 하지 않는다. `internal_error`의 `result.error`는 진단 기록이므로 재실행을 막지 않으며, 실행 중인 run과 성공 결과가 있는 run만 중복 시작을 막는다. `StartGoalReviewRun`의 transaction은 design hash가 인자 및 design_published와 같은지 확인해 고정한 설계를 반환한다. Goal review run이 하나라도 있으면 design 변경은 `design_fixed`로 거부한다. 이 리뷰 단계는 touches를 점유하지 않는다.

리뷰는 Goal의 목적·설계와 Task 사이의 빠짐·어긋남을 본다. 공유 `engine.MergeRange`는 최신 성공 merge result의 `expected_old`=H·`new`=N이 `Task.MergedCommit`과 일치하는 범위를 반환한다. 성공 merge run이 없으면 범위 없음, 범위가 잘못됐거나 일치하지 않으면 오류다. 무수정 PASS Goal review와 실제 게시 Task를 구별하기 위한 규칙이며, Goal review는 `goal-review`가 아닌 done Task에 범위가 없으면 오류로 다룬다. Task별 H..N 범위와 현재 main을 함께 보고, 중간에 섞인 다른 Goal 변경을 이 Goal의 연속 diff로 취급하지 않는다. 상세 packet·역할 기준은 §7·§12를 참고한다.

Goal review 결과를 저장할 때 verdict와 무관하게 `missed` 목록을 계산한다. 계산 중 Git·Store 조회 오류도 리뷰 실행 오류와 같은 실패 분류·run 종료·snapshot 정리 경계를 거치며, 판정이나 fix를 게시하지 않고 다음 실행 기회에 다시 리뷰한다. 각 blocking finding의 `file`을 바꾼 이 Goal의 Task별 H..N 범위 가운데 N이 다른 후보 N의 자손인 마지막 병합 Task를 고른다. packet을 만들 때 구한 범위·변경 파일을 실행 상태에 보관해 쓰며, run id·시작 순서로 병합 순서를 추정하지 않는다. 항목은 `{finding,task,review_run}`으로, finding은 원래 findings의 1부터 시작하는 번호, task는 같은 Goal의 Task id다. review_run은 그 Task의 `MergedCommit`을 만든 성공 merge run과 같은 attempt·실행 경계에서 병합 전에 마지막으로 통과한 독립 `review` succeeded run id이며, 없으면 0이다. Goal 밖 파일과 minor finding은 넣지 않고 blocking이 없으면 빈 목록 `[]`이다. 지적 자체·verdict·fix 흐름은 그대로 두며, 저장된 과거 결과에는 소급해서 채우지 않는다. 발견 시점에 통과 리뷰를 가리켜 사양 변경이나 나중의 넓어진 수정 범위를 결함으로 추정하지 않기 위한 포인터다.

changes_requested 결과를 run에 저장하기 전에 `goal-review` Task의 touches를 리뷰 지적(findings)의 File 목록으로 바꾼다. 현재 status·allowed 읽기와 빈 파일·allowed 밖 파일 거르기, 정렬·중복 제거·touches 저장은 같은 쓰기 transaction에서 수행하며, done Task는 바꾸지 않고 allowed도 유지한다. 거른 결과가 비거나 touches 상한을 넘으면 저장된 합집합을 유지하며 상위 접두로 축약하지 않는다. 축약은 allowed 밖 경로를 만들 수 있기 때문이다. fix 범위는 지적이 정하며, Goal 전체 변경 파일을 쓰면 상한을 넘어 넓은 등록 합집합이 남아 지적과 무관한 파일까지 잠글 수 있기 때문이다. touches는 스케줄 선언이므로 allowed 안이면서 touches 밖인 파일의 수정도 허용되며 다른 Task와의 충돌은 병합 시 충돌 round로 푼다.

pass는 구현 attempt·worktree·merge 없이 현재 main head를 merged_commit으로 바로 done 처리한다. `CompleteReviewedTask` 직전에 같은 위키 요청 저장과 착륙 확인 요청 판정(§4.3-6)을 거치며 요청은 성공한 `goal_review` run에 남긴다. 저장된 PASS를 재기동에서 마칠 때도 같은 경계를 지나므로 완료 전 중단으로 요청을 잃거나 중복하지 않는다. changes_requested result는 `{needs:"fix",findings,added_task,verdict,summary,missed}`이며 이제 `goal-review` Task가 보통 attempt로 admission된다. round 1 메시지에 `# Findings`를 넣고 dispositions를 필수로 받는다. attempt 2 이후도 같은 findings를 받고 재시작 시 Task review 판정이 대신하기 전까지 이전 findings로 유지한다. base와 같은 무변경 candidate도 모든 findings를 rejected로 덮었으면 `unchanged: true`로 gate·review에 간다. 수정한 후보는 보통 Task처럼 main에 게시된다.

구현 위치: `core/graph/spec.go`·`dag.go`·`ready.go`·`goal_review.go`, `core/store/goal_update.go`의 `checkPrerequisiteTarget`·`checkAdditionCycles`, `goal_review.go`, `core/engine/goal_review.go`·`scheduler.go`.

### 4.10 실행 제어 계약

#### 계약 1: 저장된 실행 선택

일반 Task의 실행 의도는 `Store.SelectExecution`과 같은 선택 쓰기 경계가 저장하고 엔진 admission이 읽는다. 조회·자동 자식 교체만으로 선택 집합을 넓히지 않으며 CLI 등록은 아래 자동시작 규칙을 따른다. 실행 전용 읽기는 일반 Goal·Task 조회와 분리해 지원 여부를 확인한다. 지원하지 않는 읽기 schema는 `ErrExecutionSchemaUnsupported`, 계약 1이 아닌 선택 쓰기는 `ErrExecutionContractInactive`다. Open 자체는 실행 계약을 활성화하지 않는다 (§5). 부모 냉기동·백업·원자적 활성화와 자동 교체는 §15를 참고한다.

요청은 scope(project/goal/task), action(start/stop/restart), target(프로젝트면 빈 값, 그 밖에 Goal 또는 goal/task), ExpectedGeneration이다. `restart`는 Task 범위만 받으며 Goal·프로젝트 범위는 변경 없이 거부한다. writer transaction을 시작할 때 권한을 얻은 뒤 계약·generation·등록 snapshot을 읽고 범위·선행 closure·선택·Task generation·Goal 최초 요청 순서·프로젝트 종료의 auto OFF와 `restart` 대상의 필요한 `Retry`를 함께 commit한다. stale generation과 전이·기록·generation 쓰기를 포함한 모든 실패는 전부 rollback한다. `CheckExecution`은 같은 snapshot으로 검증만 하며 막힘·선택·기록을 바꾸지 않는다.

- start와 Task 범위 restart는 요청 시점 범위의 일반 미완료 Task와 필요한 미완료 선행을 추가한다. stop은 지정 범위만 해제한다. 함께 켰던 선행이나 다른 후행을 자동으로 끄거나 다시 켜지 않는다. 비교·예약 내부 역할은 명시 target·선행 closure에서도 제외하며 done·closed를 되돌리지 않는다.
- 전체 시작 뒤 개별 종료는 유지한다. 다시 전체 start를 명시하면 그 시점의 개별 종료 대상도 포함하는 새 snapshot이다. 이후 CLI 등록·goal-review 선행 추가는 이미 선택한 snapshot을 넓히지 않는다. 대화 등록은 아래 규칙으로 새 Task와 필요한 선행을 별도로 시작한다.
- 성공 요청은 generation을 한 번 올려 대상 Task에도 기록한다. stale·동일 generation 재전송·동시 패자는 `ErrExecutionGeneration`과 현재 generation을 받고 아무것도 바꾸지 않는다. 최신 generation으로 자동 재시도하지 않는다. generation·최초 순서가 int64 한계면 `ErrExecutionSequenceFull`로 변경 없이 거부한다.
- 최초 start·restart로 선택된 Goal에만 최초 요청 순서를 한 번 부여한다. 동시에 새로 선택한 여러 Goal은 Goal seq 순이다. 중복 시작·종료·재시작이나 같은 Goal의 나중 Task는 기존 순서를 유지한다.
- 일반 후보는 Goal 우선순위가 있는 것부터 작은 순위 순으로, 같은 순위나 순위가 없으면 process continued 먼저 → 뒤쪽 사슬 길이가 큰 것 → Goal 최초 요청 순서 → Task seq 순으로 고른다. process continued는 running이고 `continued`에 있지만 active job이 없는 Task이며, 이 여부는 판단마다 메모리에서 계산하고 저장하지 않는다. paused는 이 키에 들지 않으며 더 높은 순위의 새 후보는 process continued보다 먼저 고른다. 사슬 길이는 끝나지 않은 후행으로 이어지는 가장 긴 경로의 Task 수이며 자기 자신은 세지 않고 다른 Goal의 후행도 포함한다. 끝나지 않은 Task는 done도 아니고 `closed: ` 사유의 blocked도 아닌 Task다. 같은 순위와 이어 가기 여부 안에서 긴 사슬을 먼저 푸는 것은 전체 작업을 빨리 끝내기 위해서다. 소요 시간은 추정하지 않는다. 비교 후보는 일반 후보 뒤에 둔다.
- 프로젝트별 Goal 우선순위 목록은 그 Goal의 끝나지 않은 Task와 끝나지 않은 전이 선행 전체에 순위를 준다. 공유 선행은 각 Goal 묶음에 모두 들며 실행 순위는 가장 높은 것을 받는다. 사용자가 고른 Goal을 먼저 끝내려면 다른 Goal의 선행도 먼저 풀어야 하기 때문이다. 순위는 실행 선택과 별개라 미선택 Task를 시작하지 않는다. 순서나 큐를 따로 저장하지 않고 자리 판단마다 현재 그래프·선택·목록에서 다시 계산하여 등록·추가·목록 변경을 반영한다. 선행 대기 중인 앞 Goal 때문에 독립적인 뒤 Goal까지 막지 않으며, active의 자리 양보는 §4.5의 순위 있는 실행 후보 조건으로만 판단한다.
- `SetGoalPriority`는 선택 쓰기와 같은 writer transaction에서 계약·expected generation을 확인한다. 알려진 일반 미완료 Goal만 중복 없이 받아 전체 순위를 비운 뒤 목록 순서를 저장하고 generation을 한 번 올린다. 실패는 전부 rollback한다. Goal이 done·closed가 되는 Task 전이는 같은 transaction에서 양의 순위를 지우고 generation을 한 번 올린다. 순위를 바꾸는 모든 쓰기가 generation을 올리므로 엔진이 판단 중 목록 변경을 알아챌 수 있고, 닫은 Goal을 다시 열어도 옛 순위는 돌아오지 않는다.
- `start`·`stop`은 status·attempt·blocked reason·기록을 바꾸지 않는다. `restart`는 같은 transaction의 같은 snapshot에서 대상 하나가 closed가 아닌 blocked일 때만 기존 `Retry`를 적용한다. 의존이 완료됐으면 ready, 남았으면 pending으로 바꾸고 attempt는 0으로 돌리며 그 Task의 최근 run에 `operator_action{by:"human",action:"retry"}`를 남긴다(기록할 run이 없으면 note 없음). 막히지 않은 대상은 상태·attempt를 유지한 채 start와 같이 선택만 저장하고, 함께 선택하는 선행의 막힘은 풀지 않는다. closed 대상은 `ErrExecutionTargetEnded`로 거부한다. 막힘 해제와 시작 요청이 갈라지지 않게 하되 일반 일괄 시작이 막힘을 풀지는 않기 위한 구분이다. 어떤 선택 요청도 job을 만들지 않는다. `ExecutionCandidates`는 선택된 pending·ready·paused에 의존 완료 조건을 적용하는 순수 함수이며 blocked를 우회하지 않는다. paused는 실제 dispatch 때만 `ExecutionStarted`로 기존 attempt를 잇는다.

사용자 종료는 선택 해제를 먼저 저장한 뒤 해당 job만 취소한다. worker 종료·그 run 임시 자료 정리를 확인할 때까지 running의 슬롯·touches를 유지한다. worktree·브랜치·대화·attempt·출력·사용량은 남기고 paused를 기록한다. 종료 도중 start는 최신 선택·generation만 기록하며 기존 job이 끝나기 전에 새 job을 띄우지 않는다. 늦은 lifecycle·run 결과는 선택·generation을 쓰지 않는다. 확정 게시가 있으면 done이며 게시 여부가 불명확하면 새 게시 없는 확인 경로로 판정하기 전까지 running과 자료를 유지한다. 중단·정리·기록 실패를 paused 성공으로 숨기지 않는다. 같은 프로세스의 paused 재시작은 §4.7을 재사용하며 전체 reset·integration 재생성·전체 임시 자료 삭제를 하지 않는다.

정지 확인에 기록된 PR 의도가 있으면 merge mutex 안의 짧은 확인 단계에서 §4.3-6-6의 auto-merge 끄기·확인을 먼저 한다. 성공 merge 결과가 이미 영속화돼 있으면 PR 안전 확인 뒤 그 결과의 범위와 commit으로 done을 마친다. H..H 무변경 성공은 PR이 열린 채 남을 수 있으므로 그 의도를 다시 미완료로 판정하지 않는다. 저장된 성공이 없는 경우에만 미병합과 꺼짐을 확인해 paused로 두며 PR은 열린 채 남는다. 끄기 직전 병합돼 fetch한 main에 포함되면 done이다. 대상 저장소 불일치·PR 호출 부재·끄기 실패·목록 잘림 가능성·main 포함 미확인을 미게시로 처리하지 않으며, 확인 오류로 running과 자료를 유지하고 새 게시 없이 다시 확인한다.

우선 후보를 위한 자리 양보도 사용자 종료와 같은 종료·정리·paused 경로를 쓰되 실행 선택은 유지한다. worktree·브랜치·대화·attempt를 남기므로 자리가 나면 선택된 paused Task는 같은 attempt로 다시 시작한다. 구현 단계는 이 자료로 이어 갈 수 있어 잃는 것이 provider 캐시뿐인 반면, gate·review·merge는 다시 실행하는 비용이 크거나 게시 중단이 안전하지 않으므로 양보 대상으로 삼지 않는다. 시작·보류·멈춤은 §4.5의 한 판단으로 정하며 새 Goal 등록이나 병렬 수 감소만으로는 멈추지 않는다.

attempt 0 Goal review도 소유 Task의 선택을 수집 시 확인해 Task·Goal·프로젝트 종료에 포함한다. 취소된 리뷰는 snapshot 정리 뒤 소유한 열린 run을 확인하면서 paused 전이와 interrupted 종료를 한 transaction에 기록한다. 실패하면 슬롯과 열린 run을 유지한다. 저장된 PASS는 선택 해제·수집 경합·재기동에도 done으로 마치고, findings는 선택됐을 때 기존 수정 경로로 간다. paused attempt 0 재시작은 선택·의존·중복 run을 transaction에서 재검사해 ready와 새 Goal review run을 함께 만들며 일반 implement attempt·worktree를 만들지 않는다.

자동시작은 `SetExecutionAutoStart`가 expected generation을 확인해 auto_start·명령 세대만 바꾼다. ON은 기존 Task를 소급 선택하지 않고 OFF는 기존 선택을 해제하지 않는다. 공개 AddGoal·AddGoalTx·UpdateGoal·UpdateGoalTx의 Task 삽입 transaction은 현재 auto를 읽어 새 일반 Task만 현재 세대로 선택하고 최초 Goal 순서를 부여한다. CLI·자동시작 등록은 선행·기존 Task·기존 goal-review의 선택을 넓히지 않고 Goal stopped 값으로 미래 등록을 막지 않는다. 대화 등록은 삽입 단계의 자동시작 선택 없이, Goal 쓰기와 같은 writer transaction 안에서 새 일반 Task(새 Goal의 자동 goal-review 포함)와 필요한 미완료 선행 closure를 Task 시작과 같은 선택 쓰기 한 번으로 시작한다. 자동시작 ON/OFF와 무관하게 명령 세대를 한 번 올리고 이번에 처음 선택된 Goal 전체에 Goal seq 순으로 최초 요청 순서를 부여하므로 선행이 미선택이라 멈추거나 자동시작에 따라 순서가 달라지지 않는다. 같은 id 갱신의 기존 Task·기존 goal-review는 새 Task의 선행일 때만 포함한다. 계약 0·예약 Goal·새 Task 없음이면 선택·세대를 바꾸지 않는다. 프로젝트 전체 종료는 선택 해제와 auto OFF를 함께 저장한다. 이후 전체 시작이 auto를 다시 켜지는 않는다.

비교는 프로젝트 선택에서 제외하고 비교 전용 Goal 시작·종료 어댑터가 비교 Task의 별도 선택만 갱신한다. 새 비교는 미선택으로 등록하며 프로젝트 auto에 끌려가지 않는다. 비교 종료는 arm 선택을 해제하므로 실행 중·process continued arm도 일반 Task 종료와 같이 취소해 paused로 두며, 비교 시작이 같은 attempt를 잇는다. paused arm만 남으면 Goal 닫기가 가능하다. 비교 내부 순서·그룹 슬롯·격리 규칙은 §4.5와 같다. 비-Task 역할을 프로젝트 종료로 일괄 취소하지 않는다. Maestro·tell은 유지하며 독립된 answer·retry·grant는 lifecycle만 바꾸고 선택을 추가하지 않는다. Task 범위 `restart`는 막힌 대상의 `Retry`와 선택 저장을 함께 수행한다. 사용자 종료 뒤 ready가 되어도 미선택 일반 Task는 admission하지 않는다.

구현 위치: `core/store/execution.go`·`execution_schema.go`·`goal_priority.go`·`goal_review.go`, `core/graph/execution.go`·`priority.go`, `core/engine/execution.go`·`task_stop.go`·`goal_review.go`. 명령·HTTP 경계는 §10·§18, 프로세스 시작 경계는 §15를 참고한다.

#### 계약 0 (구 부모)

계약 0은 `run_control` 한 행의 mode·target을 읽는다. mode는 stopped·running·until·draining이며 target은 until에서만 `<goal>` 또는 `<goal>/<task>`다. 행이 없으면 running으로 읽는다. `SetRunControl(c, from)`은 from=nil이면 upsert, 아니면 저장된 mode·target이 둘 다 일치할 때만 CAS한다. 없는 target은 `ErrControlTargetUnknown`, 이미 끝난 범위는 `ErrControlTargetDone`으로 거부한다.

until 범위 `graph.UpTo`는 target의 경계 seq 이하인 끝나지 않은 Task와 역방향 edge로 찾은 끝나지 않은 선행 전부다. 경계는 판정마다 target Task의 seq 또는 target Goal 소속 Task의 최대 seq로 계산한다. 경계 밖의 새 Task는 선행 closure에 들지 않는 한 포함하지 않는다. `scope`는 전체 범위, `LiveScope`는 stopped Goal의 running 아닌 Task를 뺀 범위다. stopped Goal은 새 attempt·Goal review를 막지만 진행 중 attempt는 끊지 않는다. 시작하지 않은 stopped Goal Task는 touches를 점유하지 않는다.

| mode | 새 attempt·Goal review | 이어 가기 | Maestro·curator·retro·check·wiki·설계 발행·위키 게시 | brief·designer |
| --- | --- | --- | --- | --- |
| running | 허용 | 허용 | 허용 | 허용 |
| until | live 안 | scope 안 | 허용 | 허용 |
| draining | 금지 | 범위와 무관하게 허용 | 금지 | 허용 |
| stopped | 금지 | 금지 | 금지 | 허용 |

허용된 continued를 신규 후보보다 앞에 두고 슬롯·touches로 함께 고른다. draining이 모든 이어 가기를 허용하는 이유는 프로세스 교체가 진행 중 attempt를 continued로 바꾸더라도 별도 attempt별 표시 없이 끝까지 마치게 하기 위해서다. until의 live가 비면 `until reached`, target이 없으면 `until target missing` 사유로 draining이 된다. draining에서 active·continued·Maestro·curator·Goal review가 모두 없으면 stopped(`drained`)가 된다. 자동 쓰기는 읽은 mode·target으로 CAS해 사람의 새 요청을 덮지 않으며 바뀌면 INFO `run control`을 남긴다. CAS가 실패하면 다음 판정에서 다시 읽는다.

줄 이동·종료는 active attempt를 끊지 않고 fix·충돌 round까지 끝내게 한다. 범위 밖 attempt가 실패해 ready가 되면 다시 시작하지 않는다. 즉시 중단은 긴급종료다. 완료 수집·로컬 main 전진·재빌드 판정은 mode와 무관하다. 계약 1의 일반 Task는 이 mode·target·Goal stopped를 admission 정본으로 쓰지 않는다.

구현 위치: `core/store/run_control.go`, `core/engine/run_control.go`, `core/graph/upto.go`.
