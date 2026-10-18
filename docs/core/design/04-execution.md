## 4. 실행 모델

### 4.1 식별자

- Goal id, Task id는 사용자가 Goal JSON에 적는 slug다: `^[a-z0-9][a-z0-9-]{0,39}$`. Task id는 Goal 안에서 유일하다. 전역 참조는 `goal/task`.
- attempt는 Task 안에서 1부터 증가하는 정수. run의 id는 `runs.id` 정수(§5)이며 run 행을 열 때마다 새로 발급된다. 같은 `(goal, task, attempt, round, stage)` 조합이 여러 run을 가질 수 있다 (재기동 reset, `provider_unavailable`·`provider_rejected`·`needs_input` 뒤의 같은 attempt 재실행, 병합 tree gate). `goal/task/a<attempt>/<stage>[-r<round>]`는 `status`·`log`·로그의 **표시 라벨**이며 식별자가 아니다.

### 4.2 Task 상태

```text
pending  의존 Task 중 done이 아닌 것이 있다
ready    모든 의존이 done이다. 실행 대기
running  attempt 하나가 진행 중이다 (세부 stage는 현재 run이 가진다)
done     merged_commit이 있다 (보통 Task는 main에 병합, goal-review pass는 현재 main head, 비교 Task는 리뷰를 통과한 candidate이며 main에 없다)
blocked  blocked_reason이 있다. 사람이 `theora task retry`로 ready로 돌린다 (의존이 아직 done이 아니면 pending)
paused   계약 1에서 실제 중단·정리 확인 뒤 자료를 유지하며 대기한다 (단순 선택 해제와 다름)
```

전이 표 (이 표에 없는 전이는 금지다):

| from | to | 조건 |
| --- | --- | --- |
| pending | ready | 모든 의존이 done |
| ready | running | engine이 attempt를 시작 (동시 Task 수 < `max_parallel_tasks`) |
| running | done | 통합 head 게시 확인(remote push 또는 로컬 엔진 ref CAS)과 성공한 merge run 결과 저장 뒤 merged_commit 기록 |
| running | done | 비교 Task의 리뷰 PASS (`ReviewPassed`), 통과한 candidate commit을 merged_commit으로 기록 (main에 없다) |
| ready | done | goal-review Task의 Goal review pass (`ReviewPassed`), 현재 통합 head(remote-tracking main 또는 `refs/theora/<branch>`)를 merged_commit으로 기록 |
| running | ready | attempt 실패이고 attempt < `max_attempts`, 또는 재기동 reset |
| running | blocked | attempt 실패이고 attempt = `max_attempts`, 또는 `needs_input` (§4.4) |
| blocked | ready | 사람이 retry이고 모든 의존이 done (attempt 카운터는 0으로 돌아간다), 또는 `needs_input`에 answer (카운터 유지) |
| blocked | pending | 사람이 retry인데 done이 아닌 의존이 있다 (`goal close`로 닫힌 pending Task, §16.7). 카운터는 0 |
| pending·ready·blocked·paused | blocked | 사람이 `theora goal close` (reason `closed: <사유>`, attempt 유지, done 불변·running 포함 Goal 거부, §16.7) |
| running | paused | 계약 1의 사용자 종료 뒤 실제 중단·정리 확인 (`UserStopped`), attempt 유지 |
| ready | paused | 계약 1의 attempt 0 goal-review가 실행 중인 별도 run을 소유하며 중단·정리 확인 |
| paused | running | 계약 1의 보통 attempt 실제 재시작 (`ExecutionStarted`), 의존 완료·양의 attempt 유지 |
| paused | ready | 계약 1의 attempt 0 goal-review 재시작, 의존 완료·별도 리뷰 경로 유지 |

[task-execution-parallel §§2·5](../../design/task-execution-parallel.md#2-시작종료)의 실행 계약: 기존 이벤트·계약 0은 paused를 만들지 않는다. 새 순수 이벤트 `UserStopped`는 실제 종료·정리 확인 후 보통 running Task를 paused로 바꾸며 attempt를 유지한다. `goal-review`의 attempt 0은 저장 상태 ready에서도 실행 중인 슬롯 밖 run을 소유할 수 있다. 이 경우 `GoalReviewRunning` 확인을 전달한 UserStopped만 paused를 허용한다. `ExecutionStarted`는 선택 버튼이 아니라 의존 완료·실제 dispatch 시점의 이벤트다. paused 보통 Task는 기존 양의 attempt로 running, attempt 0 goal-review는 ready로 돌아가 별도 리뷰 경로를 쓴다. 선택 대기 중에는 paused를 그대로 유지한다. pending/ready/blocked의 선택 해제는 상태를 바꾸지 않고 done/closed는 이 이벤트로 되돌리지 않는다. store의 기존 전이 writer는 계약 1과 실제 리뷰 run 소유를 확인한 경우에만 새 전이를 허용한다. 계약 1의 슬롯 밖 Goal review는 소유 Task의 저장된 실행 선택을 수집 시 확인해 개별·Goal·프로젝트 종료에 포함한다. 취소된 리뷰는 snapshot 정리 뒤 열린 run의 소유 증거를 확인하면서 paused 전이와 interrupted 종료를 같은 transaction으로 기록한다. 정리·기록 실패 시 paused를 확정하지 않고 슬롯과 열린 run을 유지하며 오류를 반환한다. 이미 저장된 PASS는 선택 해제나 수집 경합·재기동에도 done으로 마치며, findings는 선택된 때 기존 fix round로 진행한다. paused attempt 0 재시작은 선택·의존·중복 run을 transaction에서 다시 확인해 ready와 새 Goal review run을 함께 만들고 일반 구현 attempt/worktree를 만들지 않는다. 다른 Goal review·designer·briefer 및 계약 0의 제어 흐름은 바꾸지 않는다. 모든 준비가 끝난 바이너리의 지원 부모 냉기동만 §17.10의 잠금·백업·원자적 전환으로 계약 1을 활성화한다. 구 부모의 자동 자식 교체는 계약 0을 유지한다.

Goal 상태는 파생값이다: 모든 Task done → `done`, done이 아닌 Task가 모두 `closed: ` reason의 blocked → `closed`(§16.7), blocked가 하나라도 → `blocked`, 그 외 `open`. 저장하지 않고 계산한다.

#### 순수 graph API의 전이 입력과 결과 (P1-T01 보완)

- `Task`와 `TaskRef`는 스케줄링에 필요한 `Touches []string`을 가진다. `TaskRef`는 `GoalID`, `ID`로 식별한다. edge의 `From`은 선행 Task(Goal은 `FromGoal`), `To`는 의존하는 Task(Goal은 `GoalID`)다.
- `Ready`는 검증된 그래프의 pending 또는 ready Task 중 모든 의존이 done인 것을 반환한다 (의존은 다른 Goal의 Task일 수 있다, §17.47). seq, 의존 수, Task id, Goal id 순으로 정렬한다 (goal-order 2-1). 상태를 직접 바꾸지 않는다. `Startable`은 이 순서대로 running 및 이미 선택한 Task와 touches가 겹치지 않는 부분집합을 반환한다. 슬롯 수 제한은 engine의 책임이다.
- P1-T01의 기존 일곱 이벤트만으로는 표의 pending→ready를 표현할 수 없으므로 `DependenciesDone` 이벤트를 추가한다. 호출자는 `Ready` 결과에 대해서만 이 이벤트를 보내며, `Event.AllDependenciesDone`으로 조건을 전달한다. `AttemptStarted`의 슬롯 확보와 `AttemptMerged`의 ref 확인도 호출자가 수행한다.
- `Event`는 `Kind`, `Failure`, `Commit`, `Question`, `MaxAttempts`, `AllDependenciesDone`을 가진 값이다. `MaxAttempts`는 `AttemptFailed` 때 필수인 양의 정수다. `Transition`은 기존 `From`, `To`, `Reason`, `Failure` 외에 결과 `Attempt`, `MergedCommit`을 담는다. `Reason`은 결과 blocked_reason이며 ready/running/done이면 빈 값이다. store는 이 결과를 한 메서드에서 적용한다.
- 초기 attempt는 0이다. 최초 `AttemptStarted`만 1로 만든다. 소모되는 실패는 다음 attempt 번호로 증가시키되, 이미 `MaxAttempts`이면 그 번호를 유지하고 blocked로 간다. 재시작·provider 장애·질문은 번호를 유지한다. `Retry`는 0, `Answer`는 기존 번호를 유지한다. `Answer`는 `needs_input: <질문>`으로 blocked된 Task에만 허용한다.
- `needs_input` 실패에는 비어 있지 않은 질문이 필요하며 `Reason`은 `needs_input: <질문>`이다. 나머지 소모 실패로 blocked되면 Reason은 실패 enum 값이다. 알 수 없는 Failure와 빈 merge commit은 거부한다.

이 보완은 P1-T01 산출물에 빠진 전이 조건·결과 전달 계약을 명시한다. 상태 전이 표와 attempt 소모 정책은 그대로다.

#### 실행 선택과 요청 순서

`Store.SelectExecution`은 계약 1의 CLI·HTTP 실행 의도를 저장한다. 엔진 admission은 이 선택을 읽으며 단순 등록·조회·자식 교체는 현재 선택 집합을 넓히지 않는다. 자동시작 ON도 새 일반 Task의 등록에만 적용한다. 계약 0/없는 control 행은 `ErrExecutionContractInactive`, 옛 읽기 schema는 `ErrExecutionSchemaUnsupported`로 거부한다. 기존 mode/target과 보드 조회 열은 바꾸지 않는다.

- 입력은 scope(project/goal/task), action(start/stop), target(프로젝트는 빈 값, Goal id 또는 goal/task), ExpectedGeneration이다. transaction의 첫 쓰기로 SQLite writer 권한을 얻은 뒤 계약·현재 generation·등록 snapshot을 읽는다. 범위·선행 closure·선택·Task generation·Goal 최초 요청 순서·프로젝트 종료의 auto OFF를 함께 commit한다. 실패는 전부 rollback한다.
- start는 요청 시점의 일반 프로젝트 Task와 필요한 미완료 선행을 추가한다. stop은 지정 범위만 해제한다. 비교와 예약 내부 역할은 명시적 target과 선행 closure에서도 제외하고 done/closed는 변경하지 않는다. 등록이나 goal-review의 선행 추가는 이미 선택한 snapshot을 넓히지 않는다. 다시 전체 start를 요청하면 그 시점의 개별 종료 대상도 다시 포함한다.
- 요청은 현재 generation과 일치해야 한다. 성공은 generation을 한 번 증가시키고 대상 Task에 기록한다. 동일 ExpectedGeneration의 재전송·동시 패자는 `ErrExecutionGeneration`과 현재 generation을 받아 아무것도 변경하지 않는다. 자동으로 최신 generation에 재시도하지 않는다. 같은 내용을 새 generation으로 명시적으로 요청하면 새로운 snapshot이다. generation/최초 순서가 int64 한계에 닿으면 변경 없이 `ErrExecutionSequenceFull`이다.
- 최초 start에서 선택된 Goal에만 최초 요청 순서를 한 번 부여한다. 여러 새 Goal은 Goal seq 등록순이다. G5 start 뒤 전체 start, 종료/재시작, 중복 요청은 기존 최초 순서를 유지하며 같은 Goal의 나중 Task에도 이 순서가 적용된다. 숫자 우선순위나 별도 큐는 아니다.
- 선택 연산은 status·attempt·blocked_reason·기록을 바꾸거나 job을 만들지 않는다. 종료 중 start는 최신 선택/generation만 기록하며 실제 job 종료 전 running을 풀지 않는다. 기존 lifecycle writer와 늦은 run 종료는 선택/generation을 쓰지 않으므로 최신 시작 의도를 지우지 않는다. 실제 사용자 취소는 해당 job의 종료·run 임시 자료 정리를 확인한 뒤 paused로 기록한다. 순수 `ExecutionCandidates`는 선택된 pending/ready/paused에 의존 완료 조건을 적용하고 blocked를 우회하지 않으며 입력 상태를 바꾸지 않는다. 계약 1 admission은 일반 Task의 최초 Goal 요청 순서, 같은 Goal의 Task 등록순을 사용한다. paused와 process continued를 신규 후보보다 무조건 앞세우지 않으며 슬롯·touches·의존 조건은 그대로다. paused는 실제 dispatch 때만 `ExecutionStarted`로 기존 attempt를 잇고, active는 선점하지 않는다.

### 4.3 attempt 절차

한 attempt는 아래 순서를 정확히 따른다. 각 stage는 `runs` 행 하나다. engine은 호출자가 §11에 따라 기본값을 적용한 `Limits`와 main (`project.branch`)을 받으며 기본값을 다시 정하지 않는다. 한도 값이 0 이하이거나 브랜치가 비어 있으면 reset에서 작업을 시작하기 전에 거부한다.

1. **prepare** — 비교 Task는 `compare.base`를 attempt 전체의 main head로 쓴다. 보통 Task는 `project.branch` upstream의 remote-tracking main head를 `base_commit`으로 읽는다. upstream이 없으면 통합 head는 엔진 소유 `refs/theora/<branch>`다 (사용자의 로컬 `<branch>`가 아니다). Goal 브랜치는 만들지 않는다. 등록·갱신된 비어 있지 않은 설계는 admission 전에 통합 head에 `Design <goal>` commit으로 게시(remote push 또는 엔진 ref CAS)하고 원문 SHA-256을 `design_published`에 기록한다. 본문의 `Design-Hash`가 이미 발행한 값을 확인하며 Task가 수정한 설계 파일을 되돌리지 않는다. 발행 실패는 해당 Goal만 보류하고 1분 뒤 스스로 깨워 재시도한다. 빈 설계는 commit 없이 admission한다. issue는 사본이므로 번호가 0이어도 Task를 시작하며, Goal 대기는 설계 발행 여부만 본다. 등록 시 upstream이 있고 `gh auth status`가 성공할 때만 issue를 만든다. hosting off이면 시도·대기·경고 없이 issue 0으로 등록하고, on에서 5회 실패해도 "issue 없이 진행한다. 나중에 `theora goal issue <id>`로 만든다" 경고 뒤 등록·진행한다. worktree `<project>/.theora/worktrees/<goal>--<task>--a<attempt>`를 브랜치 `theora/<goal>/<task>/a<attempt>`로 만든다.
2. **implement** (`role=implementer`, round 1) — §7의 루프. 모델은 `submit` tool을 호출해야 성공한다. agent가 오류 없이 반환했는데 필수 종료 결과가 없으면 방어적으로 attempt 실패 `no_submit`로 판정한다. 모델이 tool 없는 완료 응답만 연속 두 번 보내는 경우는 §7.2대로 `no_progress`이며 attempt를 소모한다. `TestE2ENoSubmitFailsAttempt`는 실제 완료 응답으로 이 실패를 검증하고, provider가 최종 실패 enum을 직접 주입하지 않는다.
3. **capture** — worktree에서 `git add -A && git commit`. `.gitignore`를 존중한다. round 1에서 변경이 없으면 attempt 실패 `empty_candidate`. 이어받은 attempt의 round 1은 예외다: 변경이 없고 worktree HEAD가 base와 다르면 그 HEAD가 candidate다 (§17.22-4). 같으면 `empty_candidate`다. fix round(round ≥ 2)에서 변경이 없으면 직전 `candidate_commit`을 그대로 쓰고 다음 단계로 간다 (§16.7). 결과가 `candidate_commit`. `MERGE_HEAD`가 있으면 빈 status에도 부모 둘인 commit을 만든다. 커밋 전 cached diff의 삭제되지 않은 모든 경로에서 표식의 세 줄 짝을 검사하며, 남으면 capture를 `conflict_unresolved`로 닫고 같은 대화의 충돌 round를 연다 (§17.32-1). 커밋 직후 gate 전에 remote-tracking main head가 base와 다르면 capture run에 `capture_sync` note를 먼저 쓰고 그 head를 Task worktree에 병합한다 (§17.32-2). 깨끗하면 result의 `synced{base,candidate}`로 base·candidate를 갱신하고 최종 tree를 gate·review한다. 충돌이면 그 capture run을 `merge_conflict` + `continue.kind:conflict`로 닫고 바로 round+1 implement를 연다.
   비교 attempt에서는 head가 고정 base와 같으므로 capture 동기화가 없다.
4. **gate** (`role=gate`) — §6을 worktree에서 실행. attempt base에 `theora.gate.json`이 없으면 gate run 없이 5로 가고 capture 결과에 `gate: "absent"`를 남긴다. 다른 읽기 오류는 오류이며, 파일이 있으면 파싱 실패·빈 commands도 gate run에서 실패한다. 실패하면 **fix round**: round+1, 같은 worktree, **같은 implementer 대화를 이어서**(이전 round의 `items` 뒤에 gate 출력을 담은 user message를 붙인다) → 2로. round가 `max_fix_rounds`를 넘으면 attempt 실패 `gate_failed`.
   - `max_fix_rounds`는 최초 구현을 포함한 보통 round 수의 상한이다. 기본값 2는 최초 구현 1회와 수정 1회다. 충돌 round는 여기에 세지 않고 attempt당 2회까지이며, 재시작 뒤에는 run 행에서 다시 센다 (§17.32-1). 이 절의 round 상한 비교는 모두 보통 round 수로 한다.
   - round 메시지·reviewer packet·다음 attempt의 packet·병합 tree round와 run result `output`에는 명령별 한 줄 요약(argv·exit code·stdout/stderr 바이트 수·`read_output "gate-<run>-<n>"`)을 넣는다. 건너뛴 명령과 gate 앞 오류도 문장을 남긴다. 실패 명령만 표시문 포함 16 KiB 이하의 발췌를 붙인다: `go test`는 FAIL 블록과 이어지는 들여쓴 assertion, FAIL 줄, panic부터 두 번째 빈 줄 전까지, 패키지 머리·컴파일 오류·build failed 줄을 원래 순서로 뽑고, 없으면 꼬리 규칙을 쓴다. 뽑은 줄은 표시문 자리를 확보한 뒤 앞에서부터 줄 단위로 싣고 `[N more lines; read_output "gate-<run>-<n>"]`로 생략을 알린다. 그 밖의 출력은 상한 안이면 전부, 넘으면 UTF-8 경계의 끝부분과 `[first N bytes omitted; read_output "gate-<run>-<n>"]`를 싣는다. 요약 전체를 64 KiB 위치에서 다시 자르지 않는다. 원본 출력(§6의 캡처 상한 적용)은 해당 gate run의 명령별 `tool_result` events에만 저장한다. run result에는 명령별 argv·exit code·출력 잘림 여부, 해당 events 참조, 통과 여부와 요약을 기록한다. 명령별 `output_event`는 해당 run의 `tool_result`를 seq 순으로 나열한 1부터 시작하는 순번이다. §5의 "출력 경로"는 파일을 중복 생성하지 않고 이 run의 events 참조로 구현한다.
5. **review** (`role=reviewer`) — §7의 루프, read-only tool, 입력에 `base_commit..candidate_commit` diff. `submit_review`로 끝난다. `changes_requested`면 fix round: 같은 implementer 대화에 findings를 붙여 이어 간다. implementer는 각 finding을 고치거나 **근거를 적어 거절**하고 `submit.dispositions`로 보고한다 → 2로. 다음 review는 새 reviewer 대화이되 packet에 이전 findings와 dispositions가 들어가며, 그 해결 여부를 먼저 판정한다. round 초과 시 attempt 실패 `review_rejected`. `pass`면 6으로.
   비교 Task는 merge run을 열지 않고 `ReviewPassed`(리뷰를 통과한 candidate commit)로 7로 간다.
6. **merge** — engine 전역 merge mutex 안에서:
   1. upstream이 있으면 fetch하고 remote-tracking main head H를 다시 읽는다. 없으면 사용자 `<branch>`가 엔진 ref의 자손일 때 CAS로 따라잡은 뒤 `refs/theora/<branch>`의 H를 읽는다. 갈라짐은 `run.state.local_main_diverged: {local, theora}`와 WARN 한 번으로 알리고 엔진 ref에서 계속하며, 풀리면 항목을 지운다. `base_commit`과 같으면 fast-forward 후보다. capture sync 뒤 head가 그대로면 이미 이 round에서 candidate의 gate를 통과했으므로 6-2의 병합 tree gate run은 열지 않는다. 다만 `mergedGateDue`는 그대로 유지한다. 이전 `merge_validated`의 N이 main에 포함되면 재병합 없이 그 H..N을 결과로 쓴다 (재시작도 같다). 무변경 후보가 이미 main에 있고 `mergedGateDue`가 아니면 H..H로 끝낸다.
   2. 다르면 integration worktree(`<project>/.theora/worktrees/integration`, detached)를 새 head로 checkout하고 `git merge --no-ff --no-commit <candidate>` 를 시도한다. conflict면 abort 전에 충돌 파일 목록을 읽고 `git merge --abort`한다. attempt의 충돌 round가 2 미만이면 merge run을 `merge_conflict` + `continue.kind:conflict`로 닫고 같은 대화의 round+1 implement 안에서 Task worktree에 head를 병합해 표식을 남긴다 (§17.32-1). 세 번째는 attempt 실패 `merge_conflict`다. 깨끗하면 commit하고 **gate를 병합 tree에서 다시 실행**한다 (review는 다시 하지 않는다). 병합 대상 head H에 gate 파일이 없으면 이 gate와 재실행 run을 열지 않고 merge 결과에 `gate: "absent"`를 남긴다 (fast-forward·게시 재확인·무변경 경로도 같은 표식). 파일이 있을 때 이 gate는 `merge` run이 열린 채로 그 안에서 열고 닫는 **별도의 `gate` run**이며 `worktree`에 integration worktree 경로를 적는다. gate가 실패하면 §17.22-1의 조건(실패 패키지가 모두 후보 diff 밖)에서 같은 merge run 안에서 한 번 다시 실행하고, 그래도 실패하면 round가 `max_fix_rounds`보다 작을 때 attempt를 소모하지 않고 Task worktree를 병합 tree로 옮겨 같은 attempt의 fix round로 간다 (§17.22-2). round 상한이면 attempt 실패 `merged_gate_failed`.
   3. push 전에 `merge_validated:{head:H,commit:N}` note를 쓰고 mutex 안에서 N을 remote main에 non-force push한다. upstream이 없으면 `refs/theora/<branch>`를 H에서 N으로 원자 CAS한다. 사용자 브랜치 ref를 먼저 갱신하지 않는다. push 성공 또는 fetch로 확인된 게시 뒤 성공한 merge run result에 H..N을 영속화한 다음 Task를 done으로 전이한다. 결과 쓰기 실패는 `interrupted` + `publication_unknown`이며 attempt·worktree를 보존하고 재진입 시 게시 기록으로 마친다.
   4. push 실패 뒤 fetch해 N의 포함을 확인한다. 로컬 모드는 fetch 대신 따라잡기·엔진 ref 조회, push 거부 대신 CAS 거부로 같은 네 번 한도를 쓰며 `push_failed`·`push_error`는 쓰지 않는다. 확인되면 H..N으로 성공한다. main이 전진했고 N이 없으면 6-1로 최대 3회 돌아가 병합·gate를 다시 한다. 최초 시도와 재시도 3회를 합쳐 총 4회이며 마지막 fetch에도 N이 없으면 `merge_raced`다. fetch 실패는 `interrupted` + `publication_unknown`으로 attempt를 유지한다. 네트워크·인증 등 다른 push 실패도 같은 네 번의 한도 안에서 재시도하고 exit code를 `push_error`에 남긴다. 게시된 N 뒤 main이 전진해도 결과 N을 바꾸지 않는다.
   5. 반복은 모두 **같은 `merge` run 안**이다. 반복마다 병합 tree gate만 별도 `gate` run으로 기록한다. 로컬 main 전진은 engine의 best-effort 작업이며 wake 때 확인한다 (git 오류는 1분 뒤 스스로 깨워 재시도): 로컬 `<branch>`가 checkout돼 있을 때만 실행 직전 head를 비교한 ff-only다. checkout돼 있지 않으면 전진·생성 없이 head마다 WARN 한 번이며 다시 checkout하면 다음 tick에 재시도한다. `update-ref` CAS는 엔진 ref(`refs/theora/*`)에만 쓰며 항상 `--no-deref`와 `<expected_old>`를 준다. dirty·head 이동·전진 불가는 WARN만 남기고 Task의 done을 취소하지 않으며 stash 질문을 하지 않는다.
7. **done** — `merged_commit` 기록, Task worktree 삭제, 의존 Task들의 pending→ready 재계산. 병합 뒤 worktree 삭제가 실패해도 Task는 `done`과 적용된 `merged_commit`을 기록한다. 정리 오류는 호출자에게 반환하고 engine 실행을 종료한다. 소유 worktree가 남은 상태를 숨기거나 같은 candidate를 다시 병합하지 않으며, 사용자가 정리 오류를 해결한 뒤 engine을 다시 실행한다.

attempt 실패 시 (충돌 round·소모하지 않는 실패는 제외):
0. Task worktree에 `MERGE_HEAD`가 있으면 salvage 전에 `git merge --abort`한다. 실패 run result의 `after_abort`에 `continue.previous_base`와 `previous_candidate`를 기록하며 base·마지막 commit의 복원과 이어받기 판정은 이 값을 우선한다 (§17.32-1).
1. salvage: worktree의 `base_commit` 대비 diff(untracked 포함, §9)를 `<project>/.theora/salvage/<goal>--<task>--a<attempt>.patch`에 쓴다. salvage는 보조 자료다.
2. worktree·브랜치·작업 출력을 지우지 않는다 (§17.22-3). 다음 attempt의 prepare가 이어받을 수 있는지 먼저 판정하고, 이어받지 않을 때만 지운다 (§17.22-4). `provider_unavailable`·`provider_rejected`는 attempt 실패가 아니며 같은 attempt를 잇는다 (§17.16).
3. `tasks.attempt+1`, 상태 `ready`.
4. 다음 attempt의 `# Previous attempt`(§7.7)에 실패 종류, 마지막 `submit.summary`, salvage patch(최대 200 KiB), `gate_failed`면 마지막 gate 출력, `review_rejected`면 마지막 findings를 넣는다. patch는 입력일 뿐 자동 적용하지 않는다.
   - salvage patch가 없거나 읽을 수 없으면 `task`·원본 `run`·`stage` 속성이 있는 WARN을 남기고 patch만 빈 값으로 전달한다. 이 선택적 힌트의 부재는 prepare 실패나 attempt 소모 사유가 아니다.

### 4.4 run 실패 종류 (문자열 enum, 이 목록 밖의 값 금지)

`no_submit`, `empty_candidate`, `gate_failed`, `review_rejected`, `merge_conflict`, `conflict_unresolved`, `merged_gate_failed`, `merge_raced`, `budget_exhausted`, `compaction_failed`, `no_progress`, `provider_unavailable`, `provider_rejected`, `tool_denied`, `needs_input`, `interrupted`, `internal_error`. 옛 DB의 `release_failed` 행은 그대로 두되 새 run에는 쓰지 않는다.

`internal_error`로 끝난 run의 결과에는 원인 오류 `error`(2,000자까지)가 남고, Task stage는 엔진 로그에 WARN `stage failed`를 남긴다.

attempt를 **소모하지 않는** 것: `interrupted`(재기동 reset), `provider_unavailable`, `provider_rejected`, `needs_input`, `continue`가 있는 `merge_conflict`·`conflict_unresolved`(같은 attempt의 충돌 round, §17.32-1), 그리고 보통 round 수가 `max_fix_rounds`보다 작을 때의 `merged_gate_failed`(같은 attempt의 fix round, §17.22-2). provider 장애는 Task의 결함이 아니고, 질문은 실패가 아니다. 나머지는 소모한다. 소모해도 worktree는 지우지 않고 다음 attempt가 이어받을지 판정한다 (§17.22-3·4).

- `provider_unavailable`: Task는 `ready`로 돌아가고 engine은 **새 attempt 시작을 `provider_backoff`만큼 멈춘다** (초기 1m, 연속 발생마다 2배, 최대 30m; 성공한 모델 응답이 있으면 초기화). 진행 중인 다른 attempt는 계속한다. worktree·브랜치·작업 출력은 남고, backoff가 풀리면 같은 attempt를 §17.16으로 잇는다.
- `provider_rejected`(인증 실패 포함): §8.1의 로그인 안내 뒤 auth 파일이 바뀔 때까지 새 attempt를 시작하지 않는다. worktree·브랜치·작업 출력은 남고, 대기가 풀리면 같은 attempt를 §17.16으로 잇는다. 로그인 안 됨·refresh 실패·그 밖의 400·401·403·404·다른 code의 failed 응답만 여기 남는다. SSE `server_is_overloaded`·`server_error`와 HTTP 400 `model is not supported`는 `provider_unavailable`다 (§8.2, §17.19-1).
- `budget_exhausted`: 토큰·시간·입력 상한 초과뿐 아니라 provider의 컨텍스트 초과도 포함한다. Codex의 HTTP 200 SSE `response.failed`에 `error.code`가 `context_length_exceeded`인 경우와 Claude의 HTTP 400 본문에 `prompt is too long`이 있는 경우다. attempt를 소모하며, 단 implement의 토큰·시간 한도(`Budget: "limit"`)는 attempt를 소모하지 않고 budget blocked가 된다 (§7.6). 인증 관측·admission 정지를 하지 않는다 (다른 Task는 계속).
- `compaction_failed`: §17.4의 planner·delta schema·checkpoint 상한·축약 결과 검증 실패. 재시도나 조용한 절삭 없이 run을 실패시키고, 다른 run 실패처럼 attempt를 소모하고 salvage를 저장한다. delta 요청의 provider 오류는 `provider_unavailable`·`provider_rejected` 등 기존 요청 분류를 따른다.
- `needs_input`: implementer가 `ask_user`를 호출했다. Task는 `blocked`, `blocked_reason`은 `needs_input: <질문>`. 사용자가 `theora task answer <goal>/<task> <답>`을 주면 `ready`가 되고 attempt 카운터는 그대로다. implement의 `needs_input`은 worktree·브랜치·작업 출력을 지우지 않고, 답을 받은 뒤 같은 attempt·round의 implement를 §17.2 복원으로 잇는다 (답이 RoundMessage다, §17.22-9). 잇지 못하면 prepare(§17.22-4의 이어받기 판정)부터 하고 packet에 `# Operator answer`가 들어간다.
  - 답은 가장 최근 `needs_input`으로 닫힌 run(implement 또는 merge, §17.7-4)에 `note` event로 append한 뒤 `Answer` 전이를 적용한다. payload는 `{"operator_answer":{"Question":"<질문>","Answer":"<답>"}}`이며 키 대소문자를 그대로 지킨다. 같은 run에 답이 여러 개면 마지막 event를 사용한다.
- 로컬 main 전진 실패는 attempt 실패가 아니다: merge의 게시·결과 저장·done은 유지하고 engine이 WARN 뒤 git 오류는 1분 뒤 스스로 깨워 전진을 다시 시도한다. checkout되지 않은 main·갈라짐은 사람이 풀어야 하므로 재시도를 예약하지 않는다.
- 마지막 Task의 durable `done` 뒤 Goal의 모든 Task가 `done`이면 같은 Goal의 issue를 닫는다. merge 완료와 `goal-review` pass 모두 이 후처리를 쓴다. Hosting이 nil이거나 Goal issue가 0이면 편집·코멘트·닫기를 경고 없이 건너뛴다. 닫기 실패는 Task 실패가 아니며 해당 마지막 Task run에 `issue_close_failed` note를 남기고 콘솔 Goal 카드·Telegram에 직접 닫기 안내를 한다. stderr 원문은 남기지 않으며 재시도하지 않는다. Goal 변경 금지는 `landed_commit`이 아니라 Task가 모두 `done` 또는 `closed`인 상태로 판정한다.

이 경로의 P1-T07 완료 조건 테스트 이름은 `TestE2EAskUserBlocksAndAnswerContinues`다. `TASKS.md` 7d의 `TestE2EAskUserBlocksAndAnswerResumes` 표기는 §3.2의 금지 식별자 규칙과 충돌하므로 이 이름으로 정정한다. 질문·답변 전달과 attempt 유지라는 검증 내용은 같다.

### 4.5 동시성

- `max_parallel_tasks`(기본 2)개의 attempt가 동시에 진행된다. 같은 Task의 attempt는 동시에 둘일 수 없다.
- `touches` 배제: Task의 `touches`(경로 접두 목록)에서 `limits.shared_paths` 접두 안의 항목을 뺀 배타 경로가 `running`인 Task의 배타 경로와 겹치면 시작하지 않는다. 겹침 = `/`로 정규화·소문자화한 접두 일치. 선언이 전부 shared인 Task는 다른 Task를 막지 않고 막히지도 않는다. 지난 기록의 빈 touches 행만 혼자 실행한다(다른 running이 없을 때 시작, 실행 중에는 다른 Task가 시작하지 않음). 새 Task는 touches가 필수다. 쓰기를 막지는 않는다. 밖의 변경은 reviewer packet에 표시된다(§7.7).
- 비교 Task(`Compare != ""`, `TaskRef.Isolated`)는 경로 배제를 양방향으로 건너뛴다. 같은 Task의 중복 실행 금지는 그대로다. 같은 `Pair`의 ready arm들은 남은 슬롯이 그 수 이상일 때만 같은 tick에 모두 시작하며 부족하면 뒤 후보를 계속 본다. 실행 범위 필터가 ready arm 하나라도 제외하면 쌍 전체를 보류한다. 이미 running·done·blocked인 구성원은 세지 않아 a2는 홀로 시작할 수 있다.
- 점유 = `running` Task에서 멈춘 attempt(`continued`에 있고 `active`에 없음)를 뺀 것. 계약 0은 허용된 이어 가기를 새 attempt 앞에 두고 한 번의 슬롯·touches 판정으로 고른다 (run-control 2-3). 계약 1은 일반 Task의 실행 선택·최초 요청 순서를 사용하며 continued도 같은 순서에 넣는다.
- 계약 1의 비교 후보는 비교 Task 행의 별도 실행 선택을 읽는다. 그룹 dispatch 직전 generation 전후가 같은 선택 판단으로 ready arm 전체를 승인하거나 보류한다. 승인 뒤 arm 사이에 비교 종료가 와도 그 그룹은 모두 시작하여 끝내며 이후 그룹은 보류한다. 일반 프로젝트 선택·종료는 그 행을 바꾸지 않는다. 비교 내부 continued·pair 순서, 그룹 전체 슬롯 판정, 격리·결과 처리는 유지하며 비교 종료는 이미 시작한 arm을 process continued까지 끝내는 의미다. 기존 비교 전용 Goal 시작/종료 어댑터는 비교 Task의 별도 선택만 갱신한다. 신규 비교는 선택 0으로 등록하며 기존 비교 전용 시작 뒤에만 admission한다. 비-Task 역할은 프로젝트 실행 선택으로 일괄 중단하지 않는다.
- merge(§4.3-6)는 전역 mutex로 직렬화한다. gate·implement·review는 Task 간 병렬이다.
- engine은 시작 때 한 번, 이후에는 §17.8의 wake로만 깨어나 tick을 실행한다 (주기 타이머 없음): reset 필요 여부 → 완료 결과 수집 → 실행 상태 확인(run-control 2절) → 로컬 main 전진·main head 확인·재빌드(§17.5, auth pause 중에도 확인)·교체 판정(§17.10) → 설계 발행 확인(task-to-main §3)·ready 계산 → goal-review Task의 Goal review 시작 조건 확인(task-to-main §4, 슬롯 밖에서 한 번에 하나) → brief·Maestro 시작 조건 확인(§17.13·§17.5, attempt 슬롯 밖에서 각각 한 번에 하나) → 빈 슬롯만큼 attempt 시작. Maestro의 store Actions 결과는 다음 tick에 읽는다.
- 엔진 작업은 주기 tick에 기대지 않고 자기 시각에 wake를 예약한다: 회고 카드 실패는 카드별 5분, Goal 설계 발행 실패는 Goal별 1분, 로컬 main 전진·재빌드 판단의 git 오류는 종류별 1분이며 기한 전 다른 wake에는 재시도하지 않는다. 예약은 worker가 아닌 Run ctx에 속하고 엔진 종료 때 취소된다. 재빌드 교체 대기 시작은 3분 상한에, 회고 일정은 `retroPlan`의 다음 시각에 깨운다 (설정 변경 시 재계산, off면 예약 없음). 빌드 명령 실패는 기존대로 다음 head에서만 다시 시도한다. 모든 merge 잠금 해제 경로는 잠금을 놓은 뒤 wake하여 미룬 설계 발행·curator 시작을 다시 확인한다.
- Ctrl+C: 진행 중 모델 요청과 자식 프로세스를 취소하고(`SIGKILL`/`TerminateProcess` 프로세스 그룹) 열린 run을 `interrupted`로 닫은 뒤 종료한다. 종료 대기 상한 30s.
- 기존 일곱 백그라운드 슬롯의 내부 수명 소유권은 [focused-reading §2](../../design/focused-reading.md#2-엔진-작업-수명을-한곳에-둔다)를 따른다. `background_jobs.go`의 `backgroundJob`·공유 수집·결과를 유지하는 종료 대기는 기존 슬롯과 tick 잠금 아래에서 동작하며, 시작 정책·역할별 DB 처리·상태 전이·종료 상한·§4.6 reset은 바꾸지 않는다.

### 4.6 재기동 reset

upstream 모드는 시작 시 판정해 캐시하고 재시작 때만 바뀐다. 로컬 모드는 reset에서 `refs/theora/<branch>`가 없으면 `<branch>` head로 CAS 생성한다 (생성만 0으로 채운 old). symbolic ref면 지우고 다시 시작하라는 안내와 exit 2이며 사용자 브랜치를 따라 쓰지 않는다.

`theora run` 시작 시 단 한 번: `status=running`인 모든 Task의 열린 run 전부(merge 중이면 `merge` run과 그 안의 `gate` run)를 먼저 `interrupted`로 닫고 §17.2의 재진입을 판정한다. 이어 가는 Task는 reset 전이 없이 `running`으로 남고 기존 worktree·브랜치를 쓴다. reset 대상은 상태를 `ready`로 바꾸며 attempt는 증가시키지 않는다. worktree·브랜치는 지우지 않고 다음 prepare의 이어받기 판정에 맡긴다 (§17.22-3·4). 복원 실패는 task·attempt·사유를 WARN으로 남기고 그 Task만 reset한다. integration worktree는 항상 삭제하고 다시 만든다. 계약 0의 이어 가기는 실행 mode가 허락하고 슬롯이 있을 때 시작한다 (run-control 2-3). 계약 1의 수동 부모 냉기동은 먼저 선택·자동시작을 비우므로 일반 작업은 대기하며, 자동 자식 교체는 선택·paused·요청 순서를 유지한다. 냉기동으로 paused가 된 비교의 열린 run도 interrupted로 닫아 provenance를 유지하고 비교 전용 시작까지 대기한다.

