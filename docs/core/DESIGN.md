# Igor Theora Core — Phase 1 재기초 설계서

> **이 문서의 지위.** `core/**`와 `cmd/theora/**`에 대해 이 문서는 유일한 설계 authority다.
> 루트 `AGENTS.md`·`README.md`·`docs/*.md`의 내용이 이 문서와 충돌하면 Phase 1 범위에서는 이 문서가 우선한다.
> 이 문서를 바꾸는 유일한 방법은 이 문서를 수정하는 PR이다. 코드가 이 문서와 다르면 코드가 틀린 것이다.

## 0. 판정과 결정

### 0.1 2026-10-05 main(`1bc7bb6`)의 상태

| 항목 | 측정값 |
| --- | ---: |
| production Go | 99,641줄 / 1,657파일 / 11,490함수 |
| 테스트 Go | 112,543줄 (Windows 전용 33,453줄) |
| 문서 | 25,099줄 / 293파일 |
| 전체 커밋 중 `fix` | 94 / 183 |
| `go test ./...` 실패 (Linux) | 194건, 6개 패키지 |
| 같은 오류 문자열 `Studio command identity conflict`로 실패 | 129건 |
| `TestProcessAndSubsystemImportBoundaries` 위반 | 5건 (Studio→Flow, Studio→Crew 포함) |
| 마지막 PR 병합 이후 main 직접 push | 17커밋 (리뷰 없음) |

구현→gate→리뷰→main 통합 루프가 한 번도 끝까지 닫힌 적이 없다.

### 0.2 결정

기존 실행 코어(Flow·Studio·Bridge·Maestro, 약 9.3만 줄)를 폐기하고, 최소 루프 하나만 수행하는 새 코어를 예산 안에서 다시 세운다.
기존 코드는 import하지 않는다. 필요한 함수만 복사한다 (§2.2).

### 0.3 Phase 1의 유일한 목표

```text
Goal(JSON) 등록
→ 의존이 끝난 Task를 자동 선택
→ Implementer가 Task 전용 worktree에서 구현
→ 구조 gate + 프로젝트 검사(go build/vet/test)
→ 독립 Reviewer가 diff 검토
→ main에 non-force 통합
→ 다음 ready Task 자동 시작
```

완료 조건은 §14. 그 전까지 §1.3의 어떤 것도 구현하지 않는다.

### 0.4 Auto-Relay(`1424e60`)에서 가져온 것과 가져오지 않은 것

뼈대는 같다(Task별 worktree, relay가 커밋·전진, 읽기 전용 리뷰, fix 라운드 상한, 재기동 시 처음부터, 자동 push 없음). 추가로 가져온 것:

| 가져옴 | 출처 | 반영 위치 |
| --- | --- | --- |
| fix는 같은 worker 세션을 이어간다 (`fixer_resume.rs`) | 새 대화 대신 implement 대화에 findings를 이어 붙인다 | §4.3-4·5, §7.2 |
| fixer가 false positive를 근거와 함께 거절하고, 다음 리뷰는 이전 finding의 해결 여부부터 본다 (`packet.rs:106`) | `submit.dispositions`, round≥2 reviewer packet | §7.3, §7.7 |
| 버리기 전 salvage patch (`git::salvage_worktree`) | 실패한 attempt의 diff를 보존하고 다음 attempt의 입력으로 준다 (repair carry) | §4.3 attempt 실패 |
| `touches` write-set으로 겹치는 Task를 동시에 돌리지 않음 (`wave.rs`) | Task JSON의 선택 필드 `touches`, 스케줄링에만 사용 | §4.5, §10 |
| provider 장애는 Task 탓이 아니다 (`circuit_breaker.rs`는 provider 실패만 센다) | `provider_unavailable`은 attempt를 소모하지 않고 engine이 backoff | §4.4 |
| worker가 사람에게 질문하고 멈출 수 있음 (`parked:`) | `ask_user` tool → `needs_input` blocked, `theora task answer` | §4.4, §7.3, §10 |
| 커밋 메시지는 worker의 success 한 줄 (`commits.rs`) | candidate 커밋 제목 = `submit.summary` 첫 줄 | §9 |
| 선언 밖 파일 변경은 경고로 reviewer에게 보임 | `touches` 밖 변경 파일 목록을 reviewer packet에 | §7.7 |

가져오지 않는 것:

| 항목 | Auto-Relay | Phase 1 |
| --- | --- | --- |
| accept 경로의 빌드·테스트 | 없음. `verify_gate`는 라운드 소진 뒤와 3-way merge 뒤에만 (`production.rs:36`) | candidate와 병합 tree에서 항상 (§6) |
| Spill (`spill.rs`) | 라운드 소진 후 HEAD가 빌드·테스트·lint를 통과하면 통합하고, 남은 finding을 sidecar로 넘긴 후속 Task를 새 세션·새 worktree에서 실행. 리뷰가 timeout·usage limit으로 끝나지 못한 경우도 통합(`from_unreviewed_transient`) | 통합하지 않는다. attempt 실패 → 새 attempt가 salvage patch와 findings를 받는다 (§4.3). 새 세션·새 시선이라는 목적은 같다 |
| `TASK_MAX_STEPS = 300` (`recall_policy.rs:54`) | 스텝 상한 | 없음 (§7.6) |
| P0–P3, finding 1개면 `request_changes` | 네 단계 | blocking/minor. minor는 verdict에 무관 |
| markdown 큐, 의존 문법 없음, 학습 메뉴, rotation, staffing | — | DAG로 대체하거나 Phase 2 |

Theora 문서가 Auto-Relay 것으로 적어 온 "30초 연속 무응답 감시"는 Auto-Relay 코드에 없다. 이 설계는 provider idle read 120s만 둔다 (§8.2).

## 1. 범위

### 1.1 포함

- 단일 바이너리 `cmd/theora` (CLI, foreground 실행). UI·HTTP API 없음.
- provider는 Codex(ChatGPT 계정, Responses API) 하나. 로그인·refresh는 직접 한다 (§8.1).
- 역할은 `implementer`, `reviewer` 둘. 역할 정본은 `roles/implementer/agent.md`, `roles/reviewer/agent.md`이며 Phase 1에서 다시 쓴다.
- Task 병렬 실행(기본 2), 통합 직렬화.
- 실패 정책: attempt 재시도(기본 3회)와 round 상한 `max_fix_rounds`(attempt당 기본 2회. 최초 구현을 포함한 총 round 수로, 기본값은 최초 구현 1회와 수정 1회다), 초과 시 `blocked`. 사람이 `retry`한다.
- 프로세스 재기동 시 진행 중이던 Task는 **처음부터 다시** 한다. 재개(resume)하지 않는다.

### 1.2 명시적 단순화 (의도된 것이며 결함이 아니다)

| 기존 코어 | Phase 1 |
| --- | --- |
| checkpoint·resume·late settlement·receipt replay | 없음. 중단된 attempt는 폐기, worktree 삭제, Task는 `ready`로 복귀 |
| Maestro conflict repair·Investigation·Conductor | 없음. merge conflict는 attempt 실패. 다음 attempt는 새 main 위에서 시작하며 이전 diff를 힌트로 받는다 |
| Progress Lease·Context Paging·retrieval | 없음. 입력 상한 초과 시 가장 오래된 tool 출력부터 잘라낸다 (§7.5) |
| 전역 resource reservation·quota group·rotation | 없음. 계정 하나, 동시 Task 수 하나의 숫자 |
| DPAPI 보호 저장·JWKS 서명 검증·refresh rotation fence | 없음. 토큰은 0600 파일 하나. 로그인은 PKCE로 직접 한다 (§8.1) |
| 71개 테이블 | 5개 테이블 (§5) |
| Room·Lane·Design Room·Plugin | 없음 |

재개·정산·자동 복구는 순서상 뒤로 미룬 것이다. Phase 1은 "중단되면 처음부터 다시"를 채택하고, 재작업 비용이 측정된 지점에만 Phase 2에서 재개를 설계한다. Phase 1 코드는 그 확장점을 미리 두지 않는다.

### 1.3 Phase 2 이후로 미루는 것 (§16 밖의 PR에 들어오면 blocking)

Maestro 감시·자동 재빌드·재시작, 다중 계정, 재개(resume), compaction, conflict 자동 복구, Design Room, 자가개선 Analyst, Plugin, 역할 추가(fixer·conductor), 다중 프로젝트 동시 운영. (통합 브랜치의 upstream push는 §16.7에서 설계했다.)

읽기 전용 운영 UI·사용량 집계·두 번째 provider(Claude·xAI)는 Phase 2 1차로 §16에서 설계했다. 그 밖의 항목은 여전히 뒤이며, 재개와 compaction은 §16.2의 사용량 숫자가 쌓인 뒤 설계한다.

## 2. 저장소 배치와 의존 규칙

### 2.1 디렉터리

```text
cmd/theora/            CLI와 읽기 전용 UI(§16.1). engine·config·store·graph를 사용하고 실행 조립과 인증에 gitops·codex·claude를, `theora gate`(§16.6)에 gate를 직접 호출한다.
core/config/           설정 파일 로드·검증·기본값. 다른 core 패키지를 import하지 않는다.
core/graph/            Goal·Task·edge 모델, DAG 검증, ready 계산, 상태 전이. 순수 함수. sqlite 금지.
core/store/            SQLite open·schema·쿼리. graph 타입을 저장한다.
core/gitops/           worktree·candidate commit·merge·main 갱신. git CLI를 실행한다.
core/gate/             merge gate(§16.6) 명령 실행과 출력 캡처. 언어를 모른다.
core/codex/            인증 파일·refresh·OAuth bearer 스트리밍 클라이언트·SSE 프레임·OpenAI Responses 프로토콜(Codex·xAI)·CLI 자격 가져오기(§16.3). Provider 인터페이스의 구현.
core/claude/           Claude Messages 프로토콜의 인코딩·디코딩 hook과 preset. codex.Client 위에서 동작한다 (§16.4).
core/agent/            tool 집합, 프롬프트 조립, 모델 루프, 예산·무진전 감시.
core/engine/           스케줄러. attempt 수행, 단계 전이, merge 직렬화, 재기동 초기화.
core/policy/           이 문서의 기계적 규칙을 검사하는 테스트만 둔다 (§3.4).
theora.gate.json       이 저장소의 merge gate (§16.6). merge 조건은 `theora gate` exit 0이다.
```

패키지 수는 `core/` 아래 **10개 이하**다. §16.4의 `core/claude`로 10개가 찬다. 새 패키지가 필요하면 이 문서를 먼저 고친다.

### 2.2 import 규칙 (policy 테스트가 강제)

- `core/**`와 `cmd/theora/**`가 import할 수 있는 것: Go 표준 라이브러리, `modernc.org/sqlite`, `golang.org/x/sys`, `core/**`. `internal/structurecheck`는 import하지 않고 이 저장소의 gate가 binary(`go run ./cmd/structurecheck`)로만 실행한다 (§16.6).
- `internal/**`, `web/**`, 그 밖의 서드파티 모듈은 금지다. 새 의존을 넣으려면 이 문서를 고친다.
- `core/` 내부 허용 방향 (화살표 반대는 금지):

```text
cmd/theora → engine, config, store, graph, gitops, gate, codex, claude
engine     → graph, store, gitops, gate, codex, agent, config
agent      → codex, gate   (gate는 `run` tool의 프로세스 실행에만 쓴다)
claude     → codex         (타입·오류·Options·Frames만)
store      → graph
config, graph, gitops, gate, codex → (core 내부 import 없음)
```

- 기존 코드(`internal/**`)는 `git show legacy-core:<path>`로 읽는 참고 자료다. 복사한 함수에는 `// ported from legacy-core:<path>` 주석을 남긴다.

### 2.3 Phase 1 작업 브랜치

- 이 설계 PR은 `main`에 병합한다 (문서만).
- 이후 모든 Phase 1 PR은 `main`에서 만든 장기 브랜치 **`core/p1`** 을 base로 한다. Task 하나가 PR 하나다.
- **main의 기존 코어 수정은 2026-10-05부로 이미 중단됐다.** `core/p1` 진행 중 main에는 이 설계 PR 외의 커밋을 넣지 않는다. 현재 운영 중인 서버는 `legacy-core` 빌드를 계속 쓴다. 병행하면 `core/p1`→`main` 병합이 불가능해진다.
- `P1-T09`(실계정 수용) 완료 후 `core/p1`을 `main`에 non-force 병합한다.
- 폐기 전 main은 태그 `legacy-core`(= `1bc7bb63ab3637c171c07d96e9735d2a40cc8d5e`)로 고정한다.

## 3. 예산 (하드 상한, 초과 시 merge 금지)

### 3.1 코드 규모

| 대상 | 상한 |
| --- | ---: |
| `core/**` production logical lines 합계 | 15,000 |
| `core/<pkg>` 하나의 production logical lines | 3,000 |
| `cmd/theora/**` production logical lines | 1,200 (Phase 1은 800. §16.1에서 올린다) |
| `core/` 아래 패키지 수 | 10 |
| 파일 logical lines | 400 권장 / 600 하드 |
| 함수 logical lines | 60 권장 / 100 하드 |
| 함수 cyclomatic complexity | 15 |
| 함수 nesting depth | 4 |
| SQLite 테이블 수 | 5 |
| 서드파티 모듈 | 2 (`modernc.org/sqlite`, `golang.org/x/sys`) |

logical line의 정의와 파일·함수 상한은 기존 `cmd/structurecheck`의 것을 그대로 쓴다. 합계·패키지·테이블 상한은 `core/policy`가 검사한다.

### 3.2 코드 규칙

- **오류는 원인별로 구분한다.** 한 sentinel error를 서로 다른 원인 3곳 이상에서 반환하는 것은 금지다. 호출자가 분기해야 하는 원인은 각각 sentinel 또는 타입을 가지며, 그 밖의 오류는 `fmt.Errorf("<무엇을 하다가>: %w", err)`로 맥락을 붙인다. `ErrConflict`, `ErrUnavailable`, `ErrInternal` 같은 범용 이름은 금지다.
- **상태 전이는 한 곳에서.** Task 상태를 바꾸는 코드는 `core/graph`의 순수 전이 함수와 그것을 적용하는 `core/store`의 한 메서드뿐이다. engine은 전이 함수를 호출할 뿐 상태 문자열을 직접 쓰지 않는다.
- **동시성 원시는 셋뿐.** `sync.Mutex`, `context`, 채널. 전역 변수 상태 금지. goroutine은 engine과 process 출력 drain에서만 만든다.
- **시간은 주입한다.** `time.Now`·`time.Sleep` 직접 호출은 `core/engine`과 `core/agent`에서 금지이며 `Clock` 인터페이스를 받는다. 테스트는 가짜 시계를 쓴다.
- **플랫폼 분기는 process 종료에만.** `//go:build` 또는 `runtime.GOOS` 분기는 `core/gate/process_*.go`에서 자식 프로세스 그룹 시작·종료에만 허용한다. agent의 `run` tool도 이 코드를 쓴다. 유일한 추가 예외는 `cmd/theora/lock_unix.go`·`lock_windows.go`의 `run.lock` pid 생존 검사다(§10; 표준 라이브러리에 플랫폼 중립 생존 검사가 없다). 그 밖의 production·test 파일에서 금지다. **`_windows_test.go`·`_linux_test.go`는 금지**다. 모든 테스트는 Linux와 Windows 양쪽에서 통과해야 한다.
- **금지 어휘.** 식별자·파일명에 `recover`, `recovery`, `resume`, `settle`, `settlement`, `receipt`, `fence`, `proof`, `replay`, `quarantine`, `preserved`, `legacy`, `compat`, `v1`, `v2`, `manager`, `helper`, `util`, `common`을 쓰지 않는다. 재기동 초기화는 `reset`이라고 부른다.
- **interface는 소비자가 정의한다.** engine이 필요로 하는 `Provider`, `Git`, `Gate`는 engine이 정의하고 각 패키지가 구조체로 만족시킨다. 패키지 간 interface 수출 금지. 예외: `core/codex`의 `Provider`는 agent가 정의한다 (agent→codex 방향 유지).
- **설정은 한 파일.** `.theora/config/theora.json` 하나. 환경변수는 `THEORA_LIVE`(라이브 테스트 활성) 하나만 읽는다.
- **로그는 `log/slog` JSON** stderr 하나. 모든 로그 레코드에 `task`(있으면)·`run`(있으면, `runs.id` 정수)·`stage`(있으면) 속성을 붙인다.

### 3.3 테스트 규칙

- 패키지마다 테스트가 있다. `core/codex`·`core/gitops`·`core/gate`·`core/agent`·`core/engine`은 **network 없이** 돈다. 네트워크는 `THEORA_LIVE=1`일 때만, `core/codex`의 live smoke 테스트 하나에서만 쓴다.
- Git 테스트는 임시 디렉터리에 `git init`한 실제 저장소를 쓴다. git을 mock하지 않는다.
- Codex 테스트는 `httptest.Server`와 `core/codex/testdata/*.sse` 고정 fixture를 쓴다.
- engine 테스트는 scripted fake provider로 §4의 **모든 경로**를 end-to-end로 돈다 (목록은 `TASKS.md` P1-T07).
- 전체 `go test ./...`는 Linux에서 **3분**, Windows에서 **5분** 안에 끝나야 한다 (`-count=1`, 캐시 없이).
- `t.Skip`은 `THEORA_LIVE` 미설정 때의 live 테스트에서만 허용한다.

### 3.4 `core/policy` 가 기계적으로 검사하는 것

1. §2.2 import 허용 목록과 방향.
2. §3.1의 합계·패키지·`cmd/theora` 줄 수 (go/scanner로 주석·공백 제외 토큰이 있는 줄을 센다).
3. `core/store/schema.sql`의 `CREATE TABLE` 수 ≤ 5.
4. `core/**`에 `_windows_test.go`, `_linux_test.go`, `_darwin_test.go`가 없고, 테스트 파일에 `//go:build`가 없다.
5. §3.2 금지 어휘가 `core/**`·`cmd/theora/**`의 식별자·파일명에 없다 (go/ast 식별자 순회, 문자열 리터럴·주석은 제외, 부분 문자열 일치, 대소문자 무시; universe scope의 builtin `recover`는 제외).
6. `core/engine`·`core/agent`에 `time.Now(`·`time.Sleep(` 호출이 없다.
7. `go.mod`의 직접 의존이 `modernc.org/sqlite`, `golang.org/x/sys`의 부분집합이다.

## 4. 실행 모델

### 4.1 식별자

- Goal id, Task id는 사용자가 Goal JSON에 적는 slug다: `^[a-z0-9][a-z0-9-]{0,39}$`. Task id는 Goal 안에서 유일하다. 전역 참조는 `goal/task`.
- attempt는 Task 안에서 1부터 증가하는 정수. run의 id는 `runs.id` 정수(§5)이며 run 행을 열 때마다 새로 발급된다. 같은 `(goal, task, attempt, round, stage)` 조합이 여러 run을 가질 수 있다 (재기동 reset, `provider_unavailable`·`provider_rejected`·`needs_input` 뒤의 같은 attempt 재실행, 병합 tree gate). `goal/task/a<attempt>/<stage>[-r<round>]`는 `status`·`log`·로그의 **표시 라벨**이며 식별자가 아니다.

### 4.2 Task 상태

```text
pending  의존 Task 중 done이 아닌 것이 있다
ready    모든 의존이 done이다. 실행 대기
running  attempt 하나가 진행 중이다 (세부 stage는 현재 run이 가진다)
done     merged_commit이 있다
blocked  blocked_reason이 있다. 사람이 `theora task retry`로 ready로 돌린다 (의존이 아직 done이 아니면 pending)
```

전이 표 (이 표에 없는 전이는 금지다):

| from | to | 조건 |
| --- | --- | --- |
| pending | ready | 모든 의존이 done |
| ready | running | engine이 attempt를 시작 (동시 Task 수 < `max_parallel_tasks`) |
| running | done | merge 성공, `refs/heads/<branch>`가 merged_commit |
| running | ready | attempt 실패이고 attempt < `max_attempts`, 또는 재기동 reset |
| running | blocked | attempt 실패이고 attempt = `max_attempts`, `main_checkout_dirty`가 `dirty_wait_limit`를 넘김, 또는 `needs_input` |
| blocked | ready | 사람이 retry이고 모든 의존이 done (attempt 카운터는 0으로 돌아간다), 또는 `needs_input`에 answer (카운터 유지) |
| blocked | pending | 사람이 retry인데 done이 아닌 의존이 있다 (`goal close`로 닫힌 pending Task, §16.7). 카운터는 0 |
| pending·ready·blocked | blocked | 사람이 `theora goal close` (reason `closed: <사유>`, §16.7) |

Goal 상태는 파생값이다: 모든 Task done → `done`, done이 아닌 Task가 모두 `closed: ` reason의 blocked → `closed`(§16.7), blocked가 하나라도 → `blocked`, 그 외 `open`. 저장하지 않고 계산한다.

#### 순수 graph API의 전이 입력과 결과 (P1-T01 보완)

- `Task`와 `TaskRef`는 스케줄링에 필요한 `Touches []string`을 가진다. `TaskRef`는 `GoalID`, `ID`로 식별한다. edge의 `From`은 선행 Task, `To`는 의존하는 Task다.
- `Ready`는 검증된 그래프의 pending 또는 ready Task 중 모든 의존이 done인 것을 반환한다. 의존 수, Task id, Goal id 순으로 정렬한다. 상태를 직접 바꾸지 않는다. `Startable`은 이 순서대로 running 및 이미 선택한 Task와 touches가 겹치지 않는 부분집합을 반환한다. 슬롯 수 제한은 engine의 책임이다.
- P1-T01의 기존 일곱 이벤트만으로는 표의 pending→ready를 표현할 수 없으므로 `DependenciesDone` 이벤트를 추가한다. 호출자는 `Ready` 결과에 대해서만 이 이벤트를 보내며, `Event.AllDependenciesDone`으로 조건을 전달한다. `AttemptStarted`의 슬롯 확보와 `AttemptMerged`의 ref 확인도 호출자가 수행한다.
- `Event`는 `Kind`, `Failure`, `Commit`, `Question`, `MaxAttempts`, `AllDependenciesDone`을 가진 값이다. `MaxAttempts`는 `AttemptFailed` 때 필수인 양의 정수다. `Transition`은 기존 `From`, `To`, `Reason`, `Failure` 외에 결과 `Attempt`, `MergedCommit`을 담는다. `Reason`은 결과 blocked_reason이며 ready/running/done이면 빈 값이다. store는 이 결과를 한 메서드에서 적용한다.
- 초기 attempt는 0이다. 최초 `AttemptStarted`만 1로 만든다. 소모되는 실패는 다음 attempt 번호로 증가시키되, 이미 `MaxAttempts`이면 그 번호를 유지하고 blocked로 간다. 재시작·provider 장애·질문은 번호를 유지한다. `Retry`는 0, `Answer`는 기존 번호를 유지한다. `Answer`는 `needs_input: <질문>`으로 blocked된 Task에만 허용한다.
- `needs_input` 실패에는 비어 있지 않은 질문이 필요하며 `Reason`은 `needs_input: <질문>`이다. `DirtyWaitExceeded`의 Reason은 `main_checkout_dirty`다. 나머지 소모 실패로 blocked되면 Reason은 실패 enum 값이다. 알 수 없는 Failure와 빈 merge commit은 거부한다.

이 보완은 P1-T01 산출물에 빠진 전이 조건·결과 전달 계약을 명시한다. 상태 전이 표와 attempt 소모 정책은 그대로다.

### 4.3 attempt 절차

한 attempt는 아래 순서를 정확히 따른다. 각 stage는 `runs` 행 하나다. engine은 호출자가 §11에 따라 기본값을 적용한 `Limits`와 통합 브랜치를 받으며 기본값을 다시 정하지 않는다. 한도 값이 0 이하이거나 브랜치가 비어 있으면 reset에서 작업을 시작하기 전에 거부한다.

1. **prepare** — 통합 브랜치(`config.project.branch`, 기본 `main`)의 현재 head를 `base_commit`으로 읽는다. worktree `<project>/.theora/worktrees/<goal>--<task>--a<attempt>`를 브랜치 `theora/<goal>/<task>/a<attempt>`로 만든다.
2. **implement** (`role=implementer`, round 1) — §7의 루프. 모델은 `submit` tool을 호출해야 성공한다. agent가 오류 없이 반환했는데 필수 종료 결과가 없으면 방어적으로 attempt 실패 `no_submit`로 판정한다. 모델이 tool 없는 완료 응답만 연속 두 번 보내는 경우는 §7.2대로 `no_progress`이며 attempt를 소모한다. `TestE2ENoSubmitFailsAttempt`는 실제 완료 응답으로 이 실패를 검증하고, provider가 최종 실패 enum을 직접 주입하지 않는다.
3. **capture** — worktree에서 `git add -A && git commit`. `.gitignore`를 존중한다. round 1에서 변경이 없으면 attempt 실패 `empty_candidate`. fix round(round ≥ 2)에서 변경이 없으면 직전 `candidate_commit`을 그대로 쓰고 다음 단계로 간다 (§16.7). 결과가 `candidate_commit`.
4. **gate** (`role=gate`) — §6을 worktree에서 실행. 실패하면 **fix round**: round+1, 같은 worktree, **같은 implementer 대화를 이어서**(이전 round의 `items` 뒤에 gate 출력을 담은 user message를 붙인다) → 2로. round가 `max_fix_rounds`를 넘으면 attempt 실패 `gate_failed`.
   - `max_fix_rounds`는 최초 구현을 포함한 총 round 상한이다. 기본값 2는 최초 구현 1회와 수정 1회다.
   - round 메시지·reviewer packet·다음 attempt의 packet에 넣는 gate 출력은 UTF-8 경계를 지키며 표시문을 포함해 64 KiB로 제한한다. 초과분은 끝을 자르고 `[truncated N bytes]`로 버린 바이트 수를 표시한다. 원본 출력(§6의 캡처 상한 적용)은 해당 gate run의 명령별 `tool_result` events에만 저장한다. run result에는 명령별 argv·exit code·출력 잘림 여부, 해당 events 참조, 통과 여부와 이 제한된 출력 요약을 기록한다. 명령별 `output_event`는 해당 run의 `tool_result`를 seq 순으로 나열한 1부터 시작하는 순번이다. §5의 "출력 경로"는 파일을 중복 생성하지 않고 이 run의 events 참조로 구현한다.
5. **review** (`role=reviewer`) — §7의 루프, read-only tool, 입력에 `base_commit..candidate_commit` diff. `submit_review`로 끝난다. `changes_requested`면 fix round: 같은 implementer 대화에 findings를 붙여 이어 간다. implementer는 각 finding을 고치거나 **근거를 적어 거절**하고 `submit.dispositions`로 보고한다 → 2로. 다음 review는 새 reviewer 대화이되 packet에 이전 findings와 dispositions가 들어가며, 그 해결 여부를 먼저 판정한다. round 초과 시 attempt 실패 `review_rejected`. `pass`면 6으로.
6. **merge** — engine 전역 merge mutex 안에서:
   1. 통합 브랜치 head를 다시 읽는다. `base_commit`과 같으면 fast-forward 후보다.
   2. 다르면 integration worktree(`<project>/.theora/worktrees/integration`, detached)를 새 head로 checkout하고 `git merge --no-ff --no-commit <candidate>` 를 시도한다. conflict면 `git merge --abort`, attempt 실패 `merge_conflict`. 깨끗하면 commit하고 **gate를 병합 tree에서 다시 실행**한다 (review는 다시 하지 않는다). 이 gate는 `merge` run이 열린 채로 그 안에서 열고 닫는 **별도의 `gate` run**이며 `worktree`에 integration worktree 경로를 적는다. gate 실패면 attempt 실패 `merged_gate_failed`.
   3. 사용자의 주 checkout(`git worktree list`에서 `<branch>`를 체크아웃한 worktree)을 판정한다.
      - **체크아웃되어 있지 않음:** `git update-ref refs/heads/<branch> <new> <expected_old>` 로 CAS 갱신한다.
      - **체크아웃되어 있고 깨끗함**(`status --porcelain --untracked-files=no`가 빈 출력): 그 worktree에서 `git merge --ff-only <new>`를 실행한다. 실행 직전 head가 `expected_old`가 아니면 실행하지 않는다.
      - **체크아웃되어 있고 더러움:** ref를 갱신하지 않고 `main_checkout_dirty`로 **대기**한다. 대기는 attempt를 소모하지 않으며 `dirty_poll_interval`(기본 30s)마다 6-1부터 재시도하고 WARN 로그는 한 번만 남긴다 (같은 `merge` run에 `note` event 한 건). `dirty_wait_limit`(기본 24h) 초과 시 blocked.
   4. CAS 실패 또는 ff-only 실패(그 사이 head 이동)면 6-1로 최대 3회 돌아간다. 최초 시도와 재시도 3회를 합쳐 총 4회 시도하며, 네 번째 실패 시 attempt 실패 `merge_raced`다. 갱신 성공이 `merged_commit` 적용의 확인이며, 그 뒤 사용자가 head를 전진시켜도 이미 성공한 병합을 실패로 바꾸지 않는다.
   5. 6-1부터 6-4의 반복(CAS 재시도, dirty 대기 폴링)은 모두 **같은 `merge` run 안**이다. 한 attempt의 step 6 진입 한 번이 `merge` run 하나다. 반복마다 새로 실행하는 병합 tree gate만 6-2의 별도 `gate` run으로 기록한다.
7. **done** — `merged_commit` 기록, Task worktree 삭제, 의존 Task들의 pending→ready 재계산. 병합 뒤 worktree 삭제가 실패해도 Task는 `done`과 적용된 `merged_commit`을 기록한다. 정리 오류는 호출자에게 반환하고 engine 실행을 종료한다. 소유 worktree가 남은 상태를 숨기거나 같은 candidate를 다시 병합하지 않으며, 사용자가 정리 오류를 해결한 뒤 engine을 다시 실행한다.

attempt 실패 시:
1. salvage: worktree의 `base_commit` 대비 diff(untracked 포함, §9)를 `<project>/.theora/salvage/<goal>--<task>--a<attempt>.patch`에 쓴다.
2. worktree와 브랜치를 삭제한다. `blocked`로 가는 마지막 attempt의 worktree는 남긴다.
3. `tasks.attempt+1`, 상태 `ready`.
4. 다음 attempt의 `# Previous attempt`(§7.7)에 실패 종류, 마지막 `submit.summary`, salvage patch(최대 200 KiB), `gate_failed`면 마지막 gate 출력, `review_rejected`면 마지막 findings를 넣는다. patch는 입력일 뿐 자동 적용하지 않는다.
   - salvage patch가 없거나 읽을 수 없으면 `task`·원본 `run`·`stage` 속성이 있는 WARN을 남기고 patch만 빈 값으로 전달한다. 이 선택적 힌트의 부재는 prepare 실패나 attempt 소모 사유가 아니다.

### 4.4 run 실패 종류 (문자열 enum, 이 목록 밖의 값 금지)

`no_submit`, `empty_candidate`, `gate_failed`, `review_rejected`, `merge_conflict`, `merged_gate_failed`, `merge_raced`, `budget_exhausted`, `no_progress`, `provider_unavailable`, `provider_rejected`, `tool_denied`, `needs_input`, `interrupted`, `internal_error`.

attempt를 **소모하지 않는** 것: `interrupted`(재기동 reset), `main_checkout_dirty` 대기, `provider_unavailable`, `provider_rejected`, `needs_input`. provider 장애는 Task의 결함이 아니고, 질문은 실패가 아니다. 나머지는 소모한다.

- `provider_unavailable`: Task는 `ready`로 돌아가고 engine은 **새 attempt 시작을 `provider_backoff`만큼 멈춘다** (초기 1m, 연속 발생마다 2배, 최대 30m; 성공한 모델 응답이 있으면 초기화). 진행 중인 다른 attempt는 계속한다.
- `provider_rejected`(인증 실패 포함): §8.1의 로그인 안내 뒤 auth 파일이 바뀔 때까지 새 attempt를 시작하지 않는다.
- `needs_input`: implementer가 `ask_user`를 호출했다. Task는 `blocked`, `blocked_reason`은 `needs_input: <질문>`. 사용자가 `theora task answer <goal>/<task> <답>`을 주면 `ready`가 되고 다음 attempt의 packet에 `# Operator answer`가 들어간다. attempt 카운터는 그대로다.
  - 답은 가장 최근 `needs_input`으로 끝난 implement run에 `note` event로 append한 뒤 `Answer` 전이를 적용한다. payload는 `{"operator_answer":{"Question":"<질문>","Answer":"<답>"}}`이며 키 대소문자를 그대로 지킨다. 같은 run에 답이 여러 개면 마지막 event를 사용한다.
- `main_checkout_dirty` 대기 한도 초과: Task reason은 `main_checkout_dirty`, attempt는 유지한다. 이 사유는 run failure enum에 없으므로 merge run은 `internal_error`로 닫고 result의 `reason`에 `main_checkout_dirty`를 기록해 일반 내부 오류와 구분한다.

이 경로의 P1-T07 완료 조건 테스트 이름은 `TestE2EAskUserBlocksAndAnswerContinues`다. `TASKS.md` 7d의 `TestE2EAskUserBlocksAndAnswerResumes` 표기는 §3.2의 금지 식별자 규칙과 충돌하므로 이 이름으로 정정한다. 질문·답변 전달과 attempt 유지라는 검증 내용은 같다.

### 4.5 동시성

- `max_parallel_tasks`(기본 2)개의 attempt가 동시에 진행된다. 같은 Task의 attempt는 동시에 둘일 수 없다.
- `touches` 배제: Task의 `touches`(경로 접두 목록)가 `running`인 Task의 `touches`와 겹치면 시작하지 않는다. 겹침 = `/`로 정규화·소문자화한 접두 일치. `touches`가 없는 Task는 혼자만 실행한다(다른 running이 없을 때 시작, 실행 중에는 다른 Task가 시작하지 않음). 쓰기를 막지는 않는다. 밖의 변경은 reviewer packet에 표시된다(§7.7).
- merge(§4.3-6)는 전역 mutex로 직렬화한다. gate·implement·review는 Task 간 병렬이다.
- engine은 tick(`tick_interval`, 기본 5s)마다: reset 필요 여부 → ready 계산 → 빈 슬롯만큼 attempt 시작. tick 밖에서 상태를 바꾸지 않는다.
- Ctrl+C: 진행 중 모델 요청과 자식 프로세스를 취소하고(`SIGKILL`/`TerminateProcess` 프로세스 그룹) 열린 run을 `interrupted`로 닫은 뒤 종료한다. 종료 대기 상한 30s.

### 4.6 재기동 reset

`theora run` 시작 시 단 한 번: `status=running`인 모든 Task에 대해 열린 run 전부(merge 중이면 `merge` run과 그 안의 `gate` run)를 `interrupted`로 닫고, worktree·브랜치를 삭제하고, 상태를 `ready`로 바꾼다. attempt는 증가시키지 않는다. integration worktree는 삭제하고 다시 만든다. 그 밖의 어떤 복구도 하지 않는다.

## 5. 저장소 (SQLite)

파일: `<project>/.theora/data/core.sqlite3`. `PRAGMA journal_mode=WAL; foreign_keys=ON; busy_timeout=5000`. 연결은 하나(`SetMaxOpenConns(1)`). schema는 `core/store/schema.sql`에 두고 open 시 멱등 적용한다 (`CREATE TABLE IF NOT EXISTS`). migration은 없다. 예외 하나: `runs.cached_input_tokens`(§16.2)는 open 시 `PRAGMA table_info(runs)`에 없으면 `ALTER TABLE runs ADD COLUMN cached_input_tokens INTEGER NOT NULL DEFAULT 0`으로 추가한다. 여러 프로세스(`run`·`ui`)가 동시에 열어 `duplicate column name`이 나면 이미 추가된 것이므로 성공으로 본다. 그 밖의 schema 변경은 사용자가 DB 파일을 지운다 (Phase 1 데이터는 모두 Git에 있는 결과로 재현 가능하다).

```sql
CREATE TABLE IF NOT EXISTS goals (
  id TEXT PRIMARY KEY, title TEXT NOT NULL, spec TEXT NOT NULL,
  created_at TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS tasks (
  goal_id TEXT NOT NULL REFERENCES goals(id), id TEXT NOT NULL,
  title TEXT NOT NULL, spec TEXT NOT NULL,
  touches TEXT NOT NULL DEFAULT '[]',
  status TEXT NOT NULL CHECK (status IN ('pending','ready','running','done','blocked')),
  attempt INTEGER NOT NULL DEFAULT 0,
  blocked_reason TEXT, merged_commit TEXT,
  created_at TEXT NOT NULL, updated_at TEXT NOT NULL,
  PRIMARY KEY (goal_id, id));
CREATE TABLE IF NOT EXISTS task_edges (
  goal_id TEXT NOT NULL, from_task TEXT NOT NULL, to_task TEXT NOT NULL,
  PRIMARY KEY (goal_id, from_task, to_task),
  FOREIGN KEY (goal_id, from_task) REFERENCES tasks(goal_id, id),
  FOREIGN KEY (goal_id, to_task) REFERENCES tasks(goal_id, id));
CREATE TABLE IF NOT EXISTS runs (
  id INTEGER PRIMARY KEY AUTOINCREMENT, goal_id TEXT NOT NULL, task_id TEXT NOT NULL,
  attempt INTEGER NOT NULL, round INTEGER NOT NULL,
  stage TEXT NOT NULL CHECK (stage IN ('prepare','implement','capture','gate','review','merge')),
  status TEXT NOT NULL CHECK (status IN ('running','succeeded','failed','interrupted')),
  failure TEXT, started_at TEXT NOT NULL, finished_at TEXT,
  worktree TEXT, base_commit TEXT, candidate_commit TEXT, merged_commit TEXT,
  input_tokens INTEGER NOT NULL DEFAULT 0, output_tokens INTEGER NOT NULL DEFAULT 0,
  cached_input_tokens INTEGER NOT NULL DEFAULT 0,
  result TEXT,
  FOREIGN KEY (goal_id, task_id) REFERENCES tasks(goal_id, id));
CREATE TABLE IF NOT EXISTS events (
  seq INTEGER PRIMARY KEY AUTOINCREMENT, run_id INTEGER NOT NULL REFERENCES runs(id),
  at TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('model_request','model_response','tool_call','tool_result','note')),
  payload TEXT NOT NULL);
```

- `events`는 append-only다. UPDATE·DELETE 금지. 모델 요청·응답 원문(JSON), tool 호출·결과(출력은 §7.4 상한으로 잘라서)를 그대로 넣는다. 이것이 Phase 1의 유일한 실행 증거다.
- `tasks.touches`는 §4.5의 경로 접두 목록을 JSON 배열로 저장한다. 생략된 목록은 `[]`이며 Task를 다시 읽을 때도 유지한다. 이 컬럼이 없으면 등록 후 스케줄링에 필요한 `graph.Task.Touches`가 소실된다.
- `runs`에는 `(goal_id, task_id, attempt, round, stage)` 유일 제약을 두지 않는다 (§4.1). "가장 최근 run"은 `id`가 가장 큰 행이다. 시각 문자열로 순서를 정하지 않는다 (가짜 시계에서 같은 값이 나온다).
- `result`는 stage별 JSON: implement=`submit` 인자, review=`submit_review` 인자, gate=명령별 exit code와 출력 경로, merge=`{"heads_tried":[..],"expected_old":..,"new":..}` (6-5의 반복마다 읽은 head를 `heads_tried`에 쌓는다).
- 시각은 RFC3339 UTC 문자열.
- salvage patch는 DB가 아니라 `.theora/salvage/`의 파일이다 (크기 때문). 그 경로는 실패한 attempt의 마지막 run `result`에 기록한다.

## 6. Gate

gate 명령의 정의는 대상 프로젝트에 커밋된 `theora.gate.json`이다 (§16.6). 각 명령을 대상 tree(worktree 또는 integration worktree)를 cwd로, gate 파일의 `timeout`(기본 30m) 안에 순서대로 실행한다. 하나라도 exit≠0이면 gate 실패이며 **남은 명령은 실행하지 않는다**. 각 명령의 stdout·stderr는 각각 1 MiB까지 캡처하고 잘렸음을 표시한다. 출력은 `events`에 `tool_result`로 넣는다. 파일로 쓰지 않는다.

환경변수: `PATH`, `HOME`, `USERPROFILE`, `SystemRoot`, `LocalAppData`, `TEMP`, `TMP`, `TMPDIR`, `GOPATH`, `GOCACHE`, `GOMODCACHE`, `GOFLAGS`, `GOTOOLCHAIN`, `GOPROXY`, `HTTPS_PROXY`, `HTTP_PROXY`, `NO_PROXY`, `SSL_CERT_FILE`만 상속한다. 그 밖은 전달하지 않는다 (`LocalAppData`는 Windows go build cache 기본 경로 유도용). 자식은 프로세스 그룹(Unix `Setpgid`, Windows Job object 또는 `CREATE_NEW_PROCESS_GROUP`+tree kill)으로 시작하고 timeout·취소 시 그룹 전체를 종료한다.

## 7. Agent 루프

### 7.1 Provider 인터페이스

데이터 타입(`Request`, `Item`, `Response`, `Usage`)은 `core/codex`가 정의하고 import 없이 쓸 수 있게 둔다.
interface는 소비자인 `core/agent`가 정의하며 `codex.Client`가 구조적으로 만족한다. 테스트의 fake provider도 같은 interface를 만족한다.

```go
// core/agent
type Provider interface {
    // 한 번의 Responses API 호출. items는 지금까지의 전체 대화(입력)다. 스트림을 끝까지 읽고 돌려준다.
    Complete(ctx context.Context, req Request) (Response, error)
}
type Request struct { Model, Effort, Instructions string; Items []Item; Tools []ToolSpec }
type Item struct { Kind string /* message|function_call|function_call_output */; Role, Text, CallID, Name, Arguments, Output string }
type Response struct { Items []Item; Usage Usage; Status string /* completed|incomplete|failed */; Error string }
type Usage struct { Input, Output, CachedInput int }
```

### 7.2 루프

```text
items = prior가 있으면 그 items + [this round 메시지], 없으면 [task packet(user message)]
loop:
  if 예산 초과(§7.6) → run 실패 budget_exhausted
  resp = provider.Complete(instructions=role agent.md + tool 설명, items, tools)
  items += resp.Items
  usage 누적, events에 기록
  if resp.Status == failed → provider_rejected ; incomplete(길이 초과) → 마지막 assistant message를 버리고 "출력을 나눠서 tool을 호출하라"는 user message 추가, 1회만 허용 후 provider_rejected
  calls = resp.Items 중 function_call
  if calls 없음 → "submit 또는 tool을 호출하라" user message 추가 (연속 2회면 no_progress)
  for call in calls (순서대로, 병렬 없음):
     if call.Name == submit/submit_review/ask_user → 인자 검증 후 run 종료 (ask_user는 needs_input), 뒤의 call은 무시
     out = tool 실행 (§7.3) ; items += function_call_output(out)
  무진전 검사(§7.6)
```

스텝 수 상한은 없다. 매 요청은 전체 `items`를 보낸다 (stateless, `store:false`).

원래 응답은 `model_response` event에 그대로 남긴다. 다음 요청에 재사용하는 대화에서는 종료 tool 뒤에 무시한 `function_call`과 incomplete 응답에서 실행하지 않은 `function_call`을 제외한다. 실행하지 않은 호출을 응답 없는 상태로 provider에 되돌려 보내지 않는다. incomplete 때 마지막 assistant message를 버리는 범위도 그 응답 안으로 한정한다.

### 7.3 Tool

모든 경로 인자는 worktree 상대 경로다. 절대 경로, `..` 포함, symlink를 거쳐 worktree 밖으로 나가는 경로, `.git/`·`.theora/` 아래는 `tool_denied`로 거부하고 모델에게 거부 이유를 돌려준다 (run은 계속된다). 같은 run에서 `tool_denied`가 10회 누적되면 run 실패 `tool_denied`.

경로 경계 테스트는 실제 디렉터리 링크를 만든다. `os.Symlink`가 권한 부족으로 실패하는 Windows 환경에서는 junction 생성으로 같은 탈출 경계를 검사한다. 이 fixture 생성의 capability fallback만 §3.2의 플랫폼 분기 금지 예외이며, 런타임 경로 검증에는 플랫폼 분기를 추가하지 않는다.

| tool | 역할 | 인자 | 동작 |
| --- | --- | --- | --- |
| `read_file` | 둘 다 | `path`, `offset?`, `limit?` (줄 단위, limit 기본 400, 최대 2000) | 줄 번호 붙여 반환. 바이너리(NUL 포함)면 거부 |
| `list_dir` | 둘 다 | `path` | 1단계 항목, 디렉터리는 `/` 접미 |
| `search` | 둘 다 | `pattern`(Go regexp), `path?`, `glob?`, `max?`(기본 200) | 파일:줄:내용. `.gitignore`·`.git` 제외 |
| `write_file` | implementer | `path`, `content` | 생성·덮어쓰기. 상위 디렉터리 생성 |
| `edit_file` | implementer | `path`, `old`, `new` | `old`가 정확히 1회 등장할 때만 치환. 0회·2회 이상이면 거부 |
| `delete_file` | implementer | `path` | 파일만 삭제 |
| `run` | implementer | `argv` | `config.tools.run_allow`의 접두 argv와 일치할 때만 실행 (기본 `["go"]`, `["git","status"]`, `["git","diff"]`, `["git","log"]`). cwd=worktree, timeout 15m, stdout+stderr 합쳐 64 KiB, 마지막 `[exit N]` 줄은 잘림과 무관하게 보존 |
| `diff` | reviewer | 없음 | `git diff <base>..<candidate>` 전체. 512 KiB 초과분은 잘라내고 표시 |
| `submit` | implementer | `summary`(필수, 첫 줄 ≤72자), `tests_run`(문자열 배열), `dispositions?`: `[{finding: <index>, action ∈ {fixed,rejected}, reason}]` (fix round에서 findings가 있었으면 **필수**, 모든 finding에 하나씩), `notes?` | run 성공 |
| `ask_user` | implementer | `question`(필수, ≤2,000자), `context?` | spec이 모순되거나 결정이 사용자의 것일 때만. run 종료 `needs_input` |
| `submit_review` | reviewer | `verdict` ∈ {`pass`,`changes_requested`}, `findings`: `[{severity ∈ {blocking,minor}, file, line?, summary, reason}]`, `summary` | `changes_requested`는 blocking finding이 1개 이상일 때만 유효. 불일치면 거부하고 다시 요구 |

reviewer는 `run`이 없다. 테스트 실행은 gate의 책임이다 (`AGENTS.md`·Issue #466과 같은 결정).

### 7.4 출력 상한

tool 결과는 64 KiB(`run`·`search`·`read_file` 공통). `diff`는 512 KiB. 초과분은 끝을 잘라내고 `[truncated N bytes]`를 붙인다. events에는 잘린 결과를 저장한다.

`run`은 §6의 gate 프로세스 실행기를 사용한다. gate가 stdout·stderr 각 1 MiB에서 이미 잘랐다면 버린 전체 바이트 수는 알 수 없으므로 `[truncated at least N bytes]`로 확인 가능한 하한을 표시한다. 최종 tool 결과는 표시문을 포함해 64 KiB 이하다. 그 외 출력은 정확한 잘린 바이트 수를 표시한다. `run`은 `[exit N]` 줄(과 오류 줄)을 먼저 확보하고 그 앞의 출력만 자른다.

### 7.5 입력 상한과 축약

요청 직전 `items`의 총 문자 수가 `max_input_chars`(기본 400,000)를 넘으면, 가장 오래된 `function_call_output`부터 그 `Output`을 `[elided: N bytes of <tool> output]`로 바꾼다. 상한 아래로 내려올 때까지 반복한다. message 항목과 `function_call`은 바꾸지 않는다. 그래도 넘으면 run 실패 `budget_exhausted`. 이것이 Phase 1의 유일한 context 관리다.

### 7.6 예산과 무진전

- `max_total_tokens`(기본 1,000,000, run당 `Input − CachedInput + Output` 누적: 캐시에서 읽지 않은 입력과 출력. 캐시 적중이 입력의 90% 이상이라 전체 입력으로 세면 작은 Task도 끊긴다, 2026-10-06 P2 운영 관측)과 `max_run_duration`(기본 2h). 둘 중 하나라도 넘으면 `budget_exhausted`.
- 무진전: 직전 `no_progress_window`(기본 4)개의 tool 호출이 이름·인자 모두 동일하면 "같은 호출을 반복하고 있다. 다른 접근을 하거나 submit하라"는 user message를 1회 넣는다. 그 뒤 다시 같은 조건이면 `no_progress`.
- 스텝 수·tool 호출 수로는 실패시키지 않는다.

### 7.7 프롬프트 조립

- `instructions` = `roles/<role>/agent.md` 전문 + 고정 tool 사용 안내(코드에 상수). agent.md는 `config.project.role_contracts`(기본: Theora checkout의 `roles/`)에서 매 run마다 읽는다. 4,000자 미만이면 거부(계약 파일 손상 방지), 64 KiB 초과면 거부.
- 첫 user message(task packet), 이 순서와 제목으로:
  1. `# Goal` title, spec
  2. `# Task` id, title, spec, 의존 Task들의 title·merged_commit
  3. `# Repository` base_commit, 통합 브랜치, gate 명령, `run_allow`
  4. `# Previous attempt` (있으면) failure, 이전 summary, salvage patch, 마지막 gate 출력 또는 findings
  5. `# Operator answer` (있으면) 질문과 답
  6. `# Finish` "작업이 끝나면 `submit`을 호출한다. 결정이 사용자의 것이면 `ask_user`" / reviewer는 `submit_review`
- fix round는 새 packet이 아니라 같은 대화에 붙는 **round 메시지**다: `# Round <n>` 제목 아래 gate 출력 또는 findings(번호 붙임), 그리고 "각 finding을 고치거나 근거를 적어 거절하고 `submit.dispositions`에 전부 보고하라".
- reviewer packet의 `# Repository`에는 `base..candidate` diff 통계(`git diff --stat`), gate 결과 요약, 그리고 `touches` 밖에서 바뀐 파일 목록(있으면 `# Changes outside declared touches`)이 추가된다. implementer의 `submit` summary는 **`# Implementer claims`** 제목으로 넣되 "검증 대상이지 사실이 아니다"를 명시한다. round≥2에는 `# Prior findings` 아래 이전 findings와 dispositions를 번호 그대로 넣고 "해결 여부를 먼저 판정하라. 거절 사유가 타당하면 닫고, 아니면 같은 번호로 다시 올려라. 새 finding은 blocking만 올린다"를 붙인다.

## 8. Codex 클라이언트

### 8.1 인증 (자체 OAuth PKCE)

외부 CLI나 그 설정 파일에 의존하지 않는다. 이후 provider도 같다.

**저장.** `<project>/.theora/config/codex-auth.json` (0600, temp+rename 원자 교체): `{"access_token","refresh_token","id_token","account_id","expires_at"}`. 토큰 값은 로그·events·오류 문자열·stdout에 절대 넣지 않는다.

**로그인 (`theora login`).**

1. PKCE: `code_verifier` 32바이트 난수 base64url, `code_challenge` = base64url(SHA-256(verifier)), `state` 32바이트 난수 base64url.
2. `127.0.0.1:1455`에 HTTP 리스너를 연다 (redirect URI가 provider에 등록된 고정값이므로 포트는 고정이다. 사용 중이면 "1455 포트를 쓰는 프로세스를 종료하라"로 실패, exit 1). 리스너는 `/auth/callback`만 받고 다른 경로는 404.
3. 아래 URL을 stdout에 출력한다 (브라우저 자동 실행은 하지 않는다 — 플랫폼 분기 금지):
   `https://auth.openai.com/oauth/authorize?response_type=code&client_id=app_EMoamEEZ73f0CkXaXp7hrann&redirect_uri=http%3A%2F%2Flocalhost%3A1455%2Fauth%2Fcallback&scope=openid+profile+email+offline_access+api.connectors.read+api.connectors.invoke&code_challenge=<c>&code_challenge_method=S256&state=<s>&id_token_add_organizations=true&codex_cli_simplified_flow=true&originator=codex_cli_rs`
4. callback에서 `state` 불일치·`error` 파라미터·`code` 부재는 각각 구분된 오류로 실패한다. 성공 시 `POST https://auth.openai.com/oauth/token`, `application/x-www-form-urlencoded`: `grant_type=authorization_code&code=<code>&redirect_uri=http://localhost:1455/auth/callback&client_id=app_EMoamEEZ73f0CkXaXp7hrann&code_verifier=<v>`. 응답 JSON `access_token`, `refresh_token`, `id_token`, `expires_in`.
5. `account_id` = `id_token`(없으면 `access_token`) JWT payload의 `https://api.openai.com/auth`.`chatgpt_account_id`. 서명은 검증하지 않는다 (값 추출만). 비어 있으면 로그인 실패 `account_id_missing`.
6. 파일 저장 후 브라우저에는 "로그인 완료, 이 창을 닫으세요" 한 줄 HTML을 돌려주고 리스너를 닫는다. 전체 제한 시간 5분.
7. 위 파라미터는 `legacy-core:internal/studio/codex_profile.go`, `codex_exchange.go`, `codex_acquisition.go`와 igor-sir `src/bootstrap/codex-oauth.ts`에서 동일하게 확인된 값이다. 실제 provider가 거부하면 **설계를 고치고 PR에 응답 원문(토큰 제외)을 근거로 적는다.**
   - `originator`, `id_token_add_organizations`, `codex_cli_simplified_flow`는 OAuth 표준이 아니라 Codex CLI 전용 힌트다. 같은 `client_id`를 쓰므로 같은 집합을 보낸다. 빼는 실험은 하지 않는다.

**refresh.** 만료(`expires_at` 60s 전) 또는 응답 401 시 **1회**: `POST https://auth.openai.com/oauth/token`, JSON `{"grant_type":"refresh_token","client_id":"app_EMoamEEZ73f0CkXaXp7hrann","refresh_token":...}`. 성공 시 파일 교체. 실패 시 run 실패 `provider_rejected`이고 engine은 **새 attempt를 시작하지 않고** `theora login`을 안내하며 tick을 계속한다 (auth 파일 mtime이 바뀌면 재개).

**`theora logout`.** 파일을 삭제한다. provider 쪽 revoke는 하지 않는다.

### 8.2 요청

- `POST https://chatgpt.com/backend-api/codex/responses`
- 헤더: `Authorization: Bearer <access>`, `ChatGPT-Account-ID: <account_id>`, `Content-Type: application/json`, `Accept: text/event-stream`, `OpenAI-Beta: responses=experimental`, `Originator: codex_cli_rs`, `User-Agent: codex_cli_rs`, `session_id: <run id>`.
- 본문: `{"model","instructions","input":[items],"tools":[{"type":"function","name","description","parameters","strict":false}],"tool_choice":"auto","parallel_tool_calls":false,"reasoning":{"effort":<effort>,"summary":"auto"},"store":false,"stream":true,"include":["reasoning.encrypted_content"]}`.
  - Item 변환: message → `{"type":"message","role","content":[{"type":"input_text"|"output_text","text"}]}`, function_call → `{"type":"function_call","call_id","name","arguments"}`, function_call_output → `{"type":"function_call_output","call_id","output"}`. assistant가 돌려준 `reasoning` item은 `encrypted_content`와 함께 그대로 다음 요청에 되돌려 보낸다 (Item.Kind=`reasoning`, 원문 JSON 보존).
- HTTP client: timeout 없음 대신 `ctx` 취소, 응답 헤더 대기 60s, idle read 120s, redirect 금지, 프록시는 환경(`http.ProxyFromEnvironment`) 사용.
- SSE: `event:`/`data:` 줄 파싱. 처리 이벤트: `response.output_item.done`(item 수집), `response.completed`(usage: `input_tokens`, `output_tokens`, `input_tokens_details.cached_tokens`), `response.failed`(error.message), `response.incomplete`. 그 밖의 이벤트는 무시한다. `response.completed` 없이 스트림이 끝나면 `provider_unavailable`.
- 재시도: 연결 실패·408·429·5xx는 2,4,8,16,32s 지수 백오프로 최대 5회. `Retry-After`가 있으면 그 값(최대 120s). 그 뒤 `provider_unavailable`. 400·401(refresh 뒤)·403·404는 `provider_rejected`이며 재시도하지 않는다. 429 응답의 `x-codex-*`/`x-ratelimit-*` 헤더는 INFO 로그로 남긴다.
- 요청·응답 원문은 토큰을 제외하고 events에 저장한다.

### 8.3 모델 설정

`config.roles.<role>` = `{"model":"gpt-6.1-sol","effort":"high"}` 기본값. 코드는 값을 검증하지 않고 전달한다. provider가 모델을 거부하면 `provider_rejected`이며, 상태 코드와 오류 본문(토큰 제외)을 해당 run의 `note` event(`{"provider_error":"<메시지>"}`)와 WARN 로그에 남긴다. roles는 `theora run` 시작 시 읽으므로 모델을 바꾸면 재시작한다.

## 9. Git 규칙 (`core/gitops`)

- 시작 시 `git --version`으로 PATH의 git을 찾고 2.36 미만이면 거부한다. worktree 경로를 NUL 구분으로 읽는 `worktree list --porcelain -z`가 2.36부터 지원되기 때문이다.
- 모든 git 호출은 `git -C <dir> -c core.hooksPath=<빈 임시 디렉터리> -c commit.gpgsign=false -c advice.detachedHead=false ...`로 하고 환경에 `GIT_TERMINAL_PROMPT=0`, `GIT_CONFIG_NOSYSTEM=1`을 둔다. `--force`, `reset --hard`, `clean`, `push`는 어떤 경로에도 없다 (policy 테스트가 `core/gitops` 문자열 리터럴에서 검사한다).
- 부모 프로세스의 `GIT_*` 환경변수는 제거하고 위 두 변수 및 호출에 필요한 `GIT_INDEX_FILE`만 설정한다. 상속된 저장소·index·config 지정이 명시한 작업 대상과 보호 설정을 바꾸지 못하게 한다.
- 프로젝트 저장소 요건: `rev-parse --show-toplevel`이 config 경로와 같고(물리 경로 비교), bare가 아니며, 통합 브랜치가 존재한다.
- worktree 생성: `git worktree add -b <branch> <path> <base_commit>`. 삭제: `git worktree remove --force <path>`(이건 Theora 소유 worktree에만, 그리고 `--force`의 유일한 허용 지점이다) + `git branch -D <branch>`(Theora가 만든 `theora/` 접두 브랜치에만). policy 테스트의 `--force` 금지는 이 한 호출을 명시적 예외로 둔다.
- 생성 전에 `.theora/worktrees/<name>.owner`를 배타적으로 만들고 task 브랜치명(detached integration은 빈 문자열)을 기록한다. Git 생성 실패 시에도 남겨 재기동 정리에 사용하며, 정리는 이 기록과 Git 등록의 일치(또는 등록·경로 부재)를 확인한 뒤 수행한다. worktree와 소유 브랜치를 모두 제거한 뒤 기록을 지운다.
- capture: `git add -A` → `git -c user.name="Theora Implementer" -c user.email="theora@local" commit -q -F -` 메시지 = `<submit.summary 첫 줄, 72자 초과면 자르고 …>` + 빈 줄 + `Task: <goal>/<task>` + `Attempt: <n>` + `Round: <r>`. 커밋 전 `git status --porcelain`이 비어 있으면 `empty_candidate`. fix round의 capture는 같은 브랜치에 새 커밋을 쌓는다(amend 금지). candidate_commit은 마지막 커밋이다.
- salvage: 실패한 worktree에서 임시 index(`GIT_INDEX_FILE`)에 `add -A` 한 뒤 `diff --cached <base_commit>`을 patch 파일로 쓴다. worktree의 실제 index는 건드리지 않는다.
- 통합 브랜치 갱신은 §4.3-6의 순서만 허용된다. `update-ref`에는 항상 `<expected_old>`를 준다.
- `FastForwardCheckout(ctx, path, commit, expectedOld)`는 §4.3-6-3의 실행 직전 head 비교를 위해 `expectedOld`를 필수로 받는다. Task 목록의 세 인자 표기는 이 비교 입력을 누락했으므로 이 계약을 따른다. 불일치는 `ErrBranchMoved{Actual}`로 반환한다.
- 사용자 주 checkout 판정: `git worktree list --porcelain -z`에서 `branch refs/heads/<branch>`인 worktree. 깨끗함 = `git status --porcelain --untracked-files=no`가 빈 출력.
- Windows 경로 길이: worktree 경로가 200자를 넘으면 시작 시 거부한다.

## 10. CLI (`cmd/theora`)

```text
theora init [--project <dir>] [--branch main]   .theora/config/theora.json 생성 (있으면 거부). theora.gate.json이 없으면 초안을 쓴다 (§16.6)
theora login [--provider codex|claude|xai]      codex(기본)는 §8.1 PKCE 로그인. claude·xai는 §16.3의 CLI 자격 가져오기. 이미 로그인돼 있으면 덮어쓸지 묻지 않고 거부 (logout 먼저)
theora logout [--provider codex|claude|xai]     그 provider의 인증 파일 삭제
theora goal add <goal.json>                     Goal과 Task를 등록 (id 중복이면 거부, 부분 등록 없음)
theora run                                      foreground. 재기동 reset 후 tick 루프
theora status [goal]                            Goal/Task 표: id, status, attempt, 현재 stage, blocked_reason, merged_commit
theora log <goal>/<task> [--attempt n] [--run <id>] [--raw]   events를 시간순 텍스트로. <id>는 runs.id 정수. 각 run 머리에 id와 표시 라벨(§4.1)을 함께 적는다. --raw는 JSON 원문
theora task retry <goal>/<task>                 blocked → ready, 의존이 남았으면 pending (attempt 0부터)
theora task answer <goal>/<task> <text>         needs_input blocked → ready (attempt 유지). 답은 다음 attempt packet에 들어간다
theora goal update <goal.json>                  등록된 Goal과 그 Task의 title·spec을 고친다 (§16.7)
theora goal close <goal> <reason>               done이 아닌 Task를 `closed: <reason>`으로 닫는다 (§16.7)
theora usage [goal]                             Goal별(인자 없음) 또는 그 Goal의 Task별 토큰 집계 표 (§16.2)
theora ui                                       127.0.0.1:7470에 읽기 전용 상태 페이지 (§16.1). Ctrl+C로 종료
theora gate                                     현재 tree에서 theora.gate.json을 엔진과 같은 코드로 실행. exit 0 = merge 조건 통과 (§16.6)
theora version
```

- `theora run`은 프로젝트 디렉터리에 `.theora/data/run.lock`(O_EXCL + pid)을 잡는다. 이미 있으면 기록된 pid의 프로세스가 살아 있을 때만 거부하고, 죽었으면 stale로 보고 지운 뒤 한 번 다시 잡는다. pid를 읽을 수 없으면 거부한다. 종료 시 지운다. 인증 파일이 없으면 `theora login`을 안내하고 exit 1.
- 모든 명령은 cwd 또는 `--project`에서 `.theora/config/theora.json`을 찾는다.
- 종료 코드: 0 성공, 1 실행 실패, 2 인자·설정 오류.

Goal JSON:

```json
{
  "id": "g1", "title": "...", "spec": "markdown 본문",
  "tasks": [
    {"id": "t1", "title": "...", "spec": "...", "deps": [], "touches": ["core/graph/", "docs/core/TASKS.md"]},
    {"id": "t2", "title": "...", "spec": "...", "deps": ["t1"]}
  ]
}
```

검증: id 형식, 중복 없음, deps는 같은 Goal의 Task, DAG(사이클 금지), title 1–200자, spec 1–64 KiB, `touches`는 선택이며 각 항목은 상대 경로 접두(절대 경로·`..` 금지, 최대 50개).

## 11. 설정 파일 `.theora/config/theora.json`

```json
{
  "project": {"path": "<절대 경로>", "branch": "main", "role_contracts": "<Theora checkout의 roles 절대 경로>"},
  "roles": {"implementer": {"provider": "codex", "model": "gpt-6.1-sol", "effort": "high"}, "reviewer": {"provider": "codex", "model": "gpt-6.1-sol", "effort": "high"}},
  "limits": {"max_parallel_tasks": 2, "max_attempts": 3, "max_fix_rounds": 2,
             "max_total_tokens": 1000000, "max_run_duration": "2h", "max_input_chars": 400000,
             "no_progress_window": 4, "tick_interval": "5s", "dirty_poll_interval": "30s", "dirty_wait_limit": "24h",
             "provider_backoff_initial": "1m", "provider_backoff_max": "30m"},
  "tools": {"run_allow": [["go"],["git","status"],["git","diff"],["git","log"]], "run_timeout": "15m"}
}
```

모르는 키는 오류다 (`DisallowUnknownFields`). gate는 §16.6에 따라 프로젝트에 커밋된 `theora.gate.json`이며, 설정 파일에 `gate` 키가 있으면 "gate는 theora.gate.json으로 옮겨졌다"는 설정 오류다. 모든 키는 기본값이 있어 `init`이 전부 써 넣는다. `roles.<role>.provider`는 `codex`·`claude`·`xai` 중 하나이며 다른 값은 설정 오류(exit 2)다 (§16.3).

`project.path`의 기본값은 `init`의 cwd 또는 `--project`이며, 로드 시 생략되면 설정 파일 위치의 프로젝트 루트다. `project.role_contracts`는 §7.7대로 역할 파일들이 있는 Theora checkout의 `roles/`를 가리킨다. 로컬 빌드의 소스 경로에서 이 기본값을 구하며, 소스 절대 경로를 제거한 빌드는 `init`의 cwd(로드 시 프로젝트 루트)의 `roles/`를 사용한다. 바이너리를 소스 checkout 없이 옮겨 실행할 때에는 이 값을 실제 역할 디렉터리로 지정한다.

## 12. 역할 계약 (Phase 1에서 다시 쓴다)

- `roles/implementer/agent.md`: 목표·Task spec을 읽고, 필요한 파일만 읽고, 구현하고, `run`으로 자기가 쓰거나 바꾼 테스트(바꾼 패키지의 `go test`)를 돌린 뒤 `submit`한다. 포맷·vet·전체 테스트 같은 기계적 검사는 gate가 제출 직후 돌리고 실패 출력을 다음 round로 돌려주므로 implementer는 돌리지 않는다 (중복 실행이 시간과 입력 토큰을 썼다, 2026-10-06 P2 운영 관측). 하지 말 것: 범위 밖 파일 수정, `theora.gate.json` 수정(Task spec이 요구할 때 제외), `.theora`·`.git` 접근, 테스트 삭제·skip, 설계 문서 수정(Task spec이 요구할 때 제외). fix round에서는 gate 출력·findings를 먼저 해결한다.
- `roles/reviewer/agent.md`: diff를 읽고 Task spec·`docs/core/DESIGN.md`(대상 저장소가 Theora일 때)와 대조한다. blocking = 요구 미충족, 재현 가능한 결함, 예산·규칙 위반, 요구를 검증하지 않는 테스트, Task spec이 요구하지 않은 `theora.gate.json` 변경. minor는 verdict에 영향 없음. 실행 결과를 꾸미지 않는다. implementer의 summary는 주장이다.
- 두 파일 모두 4,000자 이상 16,000자 이하. 기존 `roles/fixer`, `roles/maestro-conductor`, `roles/budget-conductor`는 P1-T00에서 삭제한다.

## 13. 보안 경계 (Phase 1에서 지키는 것만)

- 모델이 닿을 수 있는 파일시스템은 자기 worktree뿐이다. `run`은 allowlist argv만, cwd는 worktree, 환경은 §6 목록만.
- 토큰은 자체 파일(`<provider>-auth.json`, 0600)과 메모리에만 있다. 로그·DB·오류 메시지·stdout에 없다. 로그인 callback 리스너는 127.0.0.1에만 바인드하고 로그인 동안만 산다. `theora ui`도 127.0.0.1에만 바인드하며 읽기만 한다 (§16.1).
- 외부 CLI 실행은 `theora login --provider claude`의 `claude --version` 한 번뿐이다 (§16.3). 실행 중에는 외부 CLI나 그 파일을 읽지 않는다.
- Theora는 사용자의 작업 tree를 수정하지 않는다 (§4.3-6-4의 `--ff-only` 제외).
- 외부로 나가는 네트워크는 provider별로 다음뿐이다: codex `chatgpt.com`·`auth.openai.com`, claude `api.anthropic.com`·`platform.claude.com`, xai `api.x.ai`·`auth.x.ai`. 그리고 통합 브랜치에 upstream이 설정돼 있을 때 그 remote로의 `git push`(§16.7).
- 이 경계 밖(샌드박스, 계정 분리, 권한 승인 UI)은 Phase 2다.

## 14. 완료 조건 (Phase 1)

1. `scripts/check.sh`(Linux)와 `scripts/check.ps1`(Windows)가 `core/p1` head에서 exit 0: build, vet, `go test ./... -count=1`, structurecheck exit 0, policy 테스트 (§16.6 이후로는 `theora gate` exit 0과 `go test ./core/policy/`).
2. `core/engine`의 오프라인 e2e 테스트가 `TASKS.md` P1-T07의 시나리오 전부를 통과한다.
3. `THEORA_LIVE=1`로 실제 Codex 계정에서 P1-T09의 Task가 `core/p1`에 병합되고, 그 run의 `events`가 `theora log`로 조회된다. 증거(명령, `theora status` 출력, merged commit hash, 토큰 사용량)를 PR에 남긴다.
4. `core/**` 합계가 15,000 logical lines 이하다.
5. 이 문서와 코드가 일치한다. 불일치가 있으면 둘 중 하나를 같은 PR에서 고친다.

## 15. 이 문서가 답하지 않는 것

- 모델 이름·effort 값의 유효성: 사용자의 계정과 Codex의 현재 카탈로그가 결정한다.
- OAuth 파라미터의 현재 유효성: `legacy-core`에서 2026-09-06 기준으로 관측된 값이며 provider가 바꾸면 §8.1-7에 따라 설계를 갱신한다.
- Windows 서명·Defender 오탐(#324): Phase 1 범위 밖. 바이너리는 사용자가 로컬에서 빌드한다.
- 운영 자동화·다중 프로젝트·재개·compaction: Phase 2 2차 이후 설계에서 다룬다. §16에 없는 확장점·interface·placeholder를 미리 두는 것은 금지다.

## 16. Phase 2 1차 — 읽기 전용 UI, 사용량, 두 번째 provider

범위는 `TASKS.md`의 P2-T01~P2-T04 넷이다. base는 `main`에서 분기한 `core/p2`이며 Theora 자신이 `docs/core/goals/p2-1.json`으로 실행한다. 넷이 병합되면 사용자가 §16.5의 사용 확인을 한 뒤 `core/p2`를 `main`에 병합한다. §14의 조건(check exit 0, `core/**` 15,000 이하, 문서·코드 일치)은 그대로다.

### 16.1 읽기 전용 UI (`theora ui`)

- `.theora/data/core.sqlite3`를 열고 `127.0.0.1:7470`에 `http.Server`를 띄운다. 포트는 고정이다 (§8.1-2와 같은 이유로 설정 키를 늘리지 않는다). 사용 중이면 "7470 포트를 쓰는 프로세스를 종료하라"로 exit 1. `run.lock`은 잡지 않는다 (`status`·`log`와 같다). ctx 취소(Ctrl+C)에 `Shutdown`한다.
- `Host` 헤더가 `127.0.0.1:7470`·`localhost:7470`이 아니면 403 (DNS rebinding으로 외부 페이지가 log를 읽지 못하게 한다). GET만 받는다. 다른 메서드는 405, 모르는 경로는 404, 모든 응답에 `Cache-Control: no-store`.
  - `/` → `cmd/theora/ui.html` (`embed`, `text/html; charset=utf-8`). 외부 자원 없음. JS·CSS는 파일 안에 inline.
  - `/status`, `/status/<goal>` → `theora status [goal]`과 **같은 텍스트** (`text/plain; charset=utf-8`). 같은 함수 `statusOutput`를 호출한다.
  - `/log/<goal>/<task>?attempt=n&run=id` → `theora log`와 같은 텍스트 (`--raw` 없음). `logOutput`를 호출한다. 인자가 틀리면 400.
  - `/run` → `running <pid>` 또는 `stopped`. `run.lock`의 pid와 `processAlive`로 판정한다.
  - `/usage`, `/usage/<goal>` → `theora usage [goal]`과 같은 텍스트 (§16.2, P2-T02에서 추가).
- 페이지는 5초마다 `/run`·`/status`를 가져와 표로 그린다. Task id는 링크이며 누르면 `/log/<goal>/<task>`를 `<pre>`에 보여 준다 (attempt·run 입력칸 둘). `/usage` 링크 하나. 꾸밈 없음.
- 상태를 바꾸는 경로는 없다. retry·answer는 CLI다.
- Go 코드는 `cmd/theora` 안이다. §3.1의 `cmd/theora` 상한을 800에서 1,200으로 올리며 `core/policy`의 값을 같은 PR에서 고친다. HTML은 logical line에 세지 않는다 (structurecheck는 `.go`만 본다).

### 16.2 사용량 (`theora usage`)

- `runs.cached_input_tokens` 컬럼(§5). `codex.Usage.CachedInput`은 이미 파싱되므로 engine→store 경로에 그대로 싣는다: `store.Usage{Input, Output, CachedInput}`, `FinishRun`이 저장하고 `Run.Usage`가 읽는다.
- 의미: `Input`은 provider가 보고한 전체 입력 토큰(캐시 적중 포함), `CachedInput`은 그중 캐시에서 읽은 토큰, `Output`은 출력 토큰. 단가는 없다 (구독 계정).
- `store.Usage(ctx, goal string) ([]UsageRow, error)`: `goal`이 비면 goal별, 있으면 그 Goal의 Task별 집계. 없는 Goal은 `status`와 같은 오류. `UsageRow{ID string; Runs, Failed, Input, Cached, Output int}`. `Runs`는 run 행 수, `Failed`는 `status='failed'` 수. `ID` 오름차순.
- `theora usage [goal]`: 열 `ID RUNS FAILED INPUT CACHED OUTPUT`과 마지막 `TOTAL` 행. `status`와 같은 tabwriter 형식.

### 16.3 provider 라우팅, CLI 자격 가져오기, xAI

**원칙.** Claude·xAI의 로그인 화면은 만들지 않는다. 각 CLI(`claude`, `grok`)가 구독 OAuth 로그인으로 저장한 자격을 `theora login --provider <p>`가 **한 번** 읽어 Theora 자체 파일로 복사하고, 이후 refresh는 Theora가 직접 한다. 이것이 §8.1 "외부 CLI나 그 설정 파일에 의존하지 않는다"의 유일한 예외이며 로그인 시점에 한정한다. 실행 중에는 외부 파일을 읽지 않는다. 값의 출처는 igor-sir `src/bootstrap/provider-auth.ts`·`src/bootstrap/auth.ts`·`src/providers/claude.ts`·`src/index.ts`(2026-10-06 관측)이며, provider가 거부하면 §8.1-7처럼 설계를 고치고 응답 원문(토큰 제외)을 PR에 적는다.

**자격 파일.** `<project>/.theora/config/<provider>-auth.json` (0600, temp+rename). 공통 필드 `provider`, `access_token`, `refresh_token`, `expires_at`(RFC3339). codex는 `id_token`·`account_id`를 더 갖는다 (§8.1). claude는 `user_agent`를 더 갖는다. `provider`가 빈 기존 파일은 codex로 읽는다. `account_id`는 codex에만, `user_agent`는 claude에만 필수다.

**가져오기 `theora login --provider claude`.**
- 원본 `$HOME/.claude/.credentials.json` (`os.UserHomeDir`). JSON `claudeAiOauth.accessToken`, `claudeAiOauth.refreshToken`, `claudeAiOauth.expiresAt`(epoch 밀리초). 파일이나 셋 중 하나라도 없으면 실패 `claude_credentials_missing` (안내: 먼저 `claude auth login`). macOS는 Keychain에 저장하므로 파일이 없다. 지원하지 않으며 같은 오류로 끝난다.
- `user_agent`: `claude --version`을 한 번 실행해 출력의 첫 `\d+\.\d+\.\d+`를 취하고 `claude-cli/<v> (external, cli)`로 만든다. 실행 실패·형식 불일치는 실패 `claude_version_unknown`.

**가져오기 `theora login --provider xai`.**
- 원본 `$HOME/.grok/auth.json`. 최상위 object의 값들 중 `key`(access)와 `refresh_token`이 비지 않은 문자열인 항목을 모아 `create_time`(RFC3339)이 가장 최신인 것을 고른다. `expires_at`은 RFC3339로 파싱하고 실패하면 지금 시각으로 둔다 (첫 요청에서 refresh). 파일이 없거나 항목이 없으면 실패 `xai_credentials_missing` (안내: 먼저 `grok login --oauth`).

둘 다 대상 파일이 이미 있으면 거부한다 (logout 먼저). `theora logout --provider <p>`는 그 파일만 지운다. `--provider` 기본값은 `codex`이며 codex는 §8.1 그대로다.

**refresh.** 시점은 §8.1과 같다 (만료 60s 전, 401 시 1회). 본문 필드는 셋 공통으로 `grant_type=refresh_token`, `refresh_token`, `client_id`. 응답 `access_token`, `refresh_token`(없으면 기존 유지), `expires_in`(없으면 3600).

| provider | token URL | client_id | 형식 |
| --- | --- | --- | --- |
| codex | `https://auth.openai.com/oauth/token` | `app_EMoamEEZ73f0CkXaXp7hrann` | JSON |
| claude | `https://platform.claude.com/v1/oauth/token` | `9d1c250a-e61b-44d9-88ed-5944d1962f5e` | JSON, 헤더 `User-Agent: <user_agent>` |
| xai | `https://auth.x.ai/oauth2/token` | `b1a00492-073a-47ea-816f-4c329264a828` | `application/x-www-form-urlencoded`, 헤더 `Accept: application/json` |

**클라이언트 구조.** `codex.Client`가 인증·refresh·재시도·SSE 프레임·오류 본문 scrub을 담당하고, 프로토콜은 `codex.Options`의 hook 셋으로 바꾼다.

```go
type Options struct {
    URL, TokenURL string
    Encode  func(Request) ([]byte, error)                 // nil이면 §8.2 본문
    Decode  func(io.Reader) (Response, error)             // nil이면 DecodeStream
    Headers func(run string) map[string]string            // Authorization·Content-Type·Accept는 Client가 항상 설정. nil이면 §8.2 헤더
    // Now, Wait, Logger, IdleTimeout은 그대로
}
func Frames(r io.Reader, fn func(event, data string) (terminal bool, err error)) error   // SSE 프레임 리더. DecodeStream과 claude가 쓴다
func CodexOptions(auth *Auth) Options   // §8.2 그대로 (ChatGPT-Account-ID, OpenAI-Beta, Originator, User-Agent, session_id)
func XAIOptions() Options               // 아래
```

`Request`에 `Provider string`이 생긴다 (본문에는 넣지 않는다. 라우팅용). 429 로그의 헤더 접두에 `anthropic-ratelimit-`를 더한다. 재시도 상태·백오프·Retry-After는 §8.2 그대로다.

**xAI 요청.** `POST https://api.x.ai/v1/responses`. 추가 헤더 없음. 본문은 §8.2와 같되 `include`를 보내지 않고, `tools`가 비면 `tool_choice`도 보내지 않는다 (xAI는 tools 없는 `tool_choice`를 400 `A tool_choice was set on the request but no tools were specified.`로 거부한다, 2026-10-06 live 관측). 응답의 `reasoning` item은 §8.2처럼 raw로 되돌려 보낸다. 모델 기본값은 두지 않는다 (사용자가 `roles`에 적는다. 예 `grok-4.5`).

**역할별 provider.** `config.roles.<role>.provider` (§11). engine `Role`에 `Provider`를 더하고 `agent.Spec.ProviderName` → `codex.Request.Provider`로 전달한다 (`Spec.Provider`는 기존 provider 인터페이스 필드라 이름을 달리한다). `cmd/theora`의 fileProvider는 provider마다 `{경로, mtime, *codex.Client}`를 갖고 `req.Provider`로 고른다. 자격 파일이 없으면 `ErrProviderRejected{Body: "not logged in to <provider>; run theora login --provider <provider>"}`. engine은 거부를 일으킨 요청의 provider(빈 값은 codex)를 기억하고, admission은 **그 provider의** 자격 파일 mtime이 바뀌면 재개한다 (다른 provider 파일의 refresh로 재개하지 않는다).

### 16.4 Claude provider (`core/claude`)

`core/claude`는 `codex.Options`를 돌려주는 preset 하나와 그 hook들이다. `core/codex`의 `Request`·`Response`·`Item`·`Usage`·`ToolSpec`·`Options`·오류·`Frames`만 쓴다.

**요청.** `POST https://api.anthropic.com/v1/messages`. 헤더: `anthropic-version: 2023-06-01`, `anthropic-beta: oauth-2025-04-20,claude-code-20250219`, `User-Agent: <자격 파일의 user_agent>`, `x-app: cli`. 본문:

```json
{"model": "<model>", "max_tokens": 64000, "stream": true,
 "system": [{"type": "text", "text": "You are Claude Code, Anthropic's official CLI for Claude."},
            {"type": "text", "text": "<instructions>", "cache_control": {"type": "ephemeral", "ttl": "1h"}}],
 "messages": [...],
 "tools": [{"name": "...", "description": "...", "input_schema": <parameters>}],
 "output_config": {"effort": "<effort>"},
 "thinking": {"type": "adaptive", "display": "summarized"}}
```

첫 system block의 문장은 OAuth 토큰이 요구하는 고정 문자열이다. `instructions`가 비면 둘째 block을 생략한다 (빈 text block의 `cache_control`은 400 `system.1: cache_control cannot be set for empty text blocks`로 거부된다, 2026-10-06 live 관측). `effort`가 비어 있으면 `output_config`를 생략한다.

Item → `messages` 변환:
- message(user) → `{"role":"user","content":[{"type":"text","text":...}]}`, message(assistant) → role `assistant`의 text block.
- function_call → assistant block `{"type":"tool_use","id":<CallID>,"name":<Name>,"input":<Arguments를 JSON object로>}`. `Arguments`가 유효한 JSON object가 아니면 `{}`.
- function_call_output → user block `{"type":"tool_result","tool_use_id":<CallID>,"content":<Output>}`.
- reasoning → assistant block에 `Raw`를 그대로 (thinking block의 `signature` 포함 재전송).
- 같은 role이 연속되면 content를 하나의 message로 합친다 (Messages API는 role 교대를 요구한다). 순서는 유지하되, user message 안에서는 `tool_result` block을 text block보다 앞에 둔다 (Messages API 요구. loop의 반복 경고가 병렬 tool 결과 사이에 들어올 수 있다). 결과는 Item 목록만으로 정해지므로 이전 요청의 prefix는 바뀌지 않는다.
- 마지막 message의 마지막 block에 `"cache_control": {"type": "ephemeral", "ttl": "1h"}`를 붙인다.

**응답 SSE.** 처리 이벤트: `message_start`(`message.usage`), `content_block_start`(`content_block.type` = `text`·`tool_use{id,name}`·`thinking`·`redacted_thinking`), `content_block_delta`(`delta.type` = `text_delta.text`, `input_json_delta.partial_json` 누적, `thinking_delta.thinking`, `signature_delta.signature`), `content_block_stop`(block 확정), `message_delta`(`delta.stop_reason`, `usage.output_tokens`), `message_stop`(종료), `error`(`error.type`·`error.message`, 종료). 그 밖은 무시. `message_stop`·`error` 없이 스트림이 끝나면 `provider_unavailable`.

Response 변환:
- text block → `Item{Kind: "message", Role: "assistant", Text}`. 빈 text는 버린다.
- tool_use → `Item{Kind: "function_call", CallID: id, Name, Arguments: 누적 JSON}` (비면 `{}`).
- thinking → `Item{Kind: "reasoning", Raw: {"type":"thinking","thinking":...,"signature":...}}`. `signature`가 빈 thinking(출력 상한으로 block 도중 끊김)은 다시 보낼 수 없으므로 버린다. redacted_thinking → `Raw: {"type":"redacted_thinking","data":...}`.
- Status: `end_turn`·`tool_use`·`stop_sequence` → `completed`, `max_tokens` → `incomplete`, `refusal` → `failed`(Error `refusal`), `error` 이벤트 → `error.type`이 `overloaded_error`·`api_error`면 `codex.ErrProviderUnavailable`(백오프 후 재시도. 스트림 중 과부하는 흔하고, `failed`면 engine이 인증 정지로 처리한다), 그 밖은 `failed`(Error = message).
- Usage: `Input = input_tokens + cache_read_input_tokens + cache_creation_input_tokens`, `CachedInput = cache_read_input_tokens`, `Output = output_tokens`. `message_delta`의 값이 `message_start`의 값을 덮어쓴다.

HTTP 오류 분류·재시도·scrub은 `codex.Client`가 §8.2대로 한다.

### 16.5 사용 확인 (P2-T04 뒤, main 병합 전)

`OPERATOR-BRIEF.md` 6절에 따라 운영 세션이 수행하고 `docs/core/acceptance/p2-1-evidence.md`에 남긴다. 브라우저 로그인이 필요한 항목만 사용자가 미리 해 둔다.

1. `scripts/check.ps1` exit 0 (§16.6 이후로는 `theora gate`).
2. `theora ui`를 열어 P2 Goal의 Task 넷이 `done`이고 각 Task의 log가 보인다.
3. `theora usage p2-first`가 Task 넷의 토큰을 보여 주고 `CACHED`가 0이 아니다.
4. 이미 있는 CLI 자격으로 `theora login --provider claude`·`--provider xai`가 성공하고, `THEORA_LIVE=1`로 `TestLiveSmokeClaude`·`TestLiveSmokeXAI`가 통과한다. CLI 자격이 없는 provider는 건너뛰고 그렇게 적는다. 거부되면 응답 원문(토큰 제외)을 적고 §16.3·§16.4를 고친 뒤 후속 Goal로 코드를 맞춘다.

### 16.6 merge gate (`theora.gate.json`)

P2 운영에서 gate(`config.gate.commands`)와 merge 조건(`scripts/check.ps1`)이 달라 gofmt 위반이 gate를 통과했다. 둘을 하나로 합친다. **merge 조건 = gate**이고, 정의는 대상 프로젝트에 커밋되어 버전 관리된다. Theora는 언어를 모른다. 언어별 차이는 각 프로젝트의 gate 파일이 진다.

**파일.** 대상 프로젝트 루트의 `theora.gate.json` (Git에 커밋한다. `.theora/` 아래가 아니다):

```json
{"commands": [["go","build","./..."], ["go","vet","./..."], ["go","test","./...","-count=1"]], "timeout": "30m"}
```

`commands`는 argv 배열의 배열이며 1개 이상, 각 argv는 비지 않는다. `timeout`은 선택(기본 30m). 모르는 키는 오류. 이 저장소의 파일은 위 세 명령에 `["go","run","./cmd/structurecheck","-root","."]`를 더한다.

**엔진이 읽는 버전.** gate는 후보 commit의 파일이 아니라 **통합 브랜치 쪽 commit의 파일**로 실행한다. 후보 worktree gate(§4.3-4)는 attempt의 `base_commit`, 병합 tree gate(§4.3-6-2)는 병합 대상인 새 head의 `theora.gate.json`을 `git show <commit>:theora.gate.json`으로 읽는다. 그래서 implementer의 diff가 gate를 약하게 바꿔도 자기 검사에는 적용되지 않는다. gate 파일 변경이 Task 범위인지는 reviewer가 판단한다 (§12). 파일이 없거나 형식이 틀리면 그 gate run은 실패하고 출력에 이유를 적는다. packet의 "Gate commands"(§7.7)도 base의 파일에서 온다.

**`theora run` 시작 검사.** 통합 브랜치 head에 유효한 `theora.gate.json`이 없으면 "theora.gate.json을 정의하라 (theora init이 초안을 쓴다)"로 exit 2.

**`theora gate`.** cwd 또는 `--project`의 **현재 tree**에 있는 `theora.gate.json`을 엔진 gate와 같은 `core/gate` 코드(같은 환경변수 allowlist·timeout·출력 상한)로 실행하고, 명령마다 argv·exit code·출력을 표준 출력에 쓴다. 모두 0이면 exit 0, 하나라도 실패하면 exit 1, 파일이 없거나 틀리면 exit 2. 사람이 merge 전에 돌리는 merge 조건이다. `.theora/config/theora.json`이 없어도 동작한다.

**`theora init`의 초안.** `theora.gate.json`이 이미 있으면 건드리지 않는다. 없으면 프로젝트 루트의 표지 파일로 초안을 쓰고 그 내용을 출력하며 "확인 후 커밋하라"고 안내한다. 여러 표지가 있으면 표의 위쪽 하나만 쓴다:

| 표지 | 초안 `commands` |
| --- | --- |
| `go.mod` | `go build ./...`, `go vet ./...`, `go test ./... -count=1` |
| `Cargo.toml` | `cargo build`, `cargo test` |
| `package.json` (`scripts.test`가 있을 때) | `npm test` |
| `pyproject.toml` | `pytest` |
| 해당 없음 | 쓰지 않는다. `run` 시작 검사가 안내한다 |

lint·format 검사는 프로젝트마다 도구가 달라 초안에 넣지 않는다. 표는 실제로 쓰는 언어가 생길 때 늘린다.

**gofmt.** `gofmt -l`은 위반이 있어도 exit 0이라 gate 명령으로 쓸 수 없다. 이 저장소는 `cmd/structurecheck`(`internal/structurecheck`)가 `go/format`으로 각 `.go` 파일을 포맷해 원문과 다르면 hard finding으로 보고한다 (`.theora`·`.relay`는 기존처럼 제외).

**지우는 것.** `config.gate`(§11), `theora structurecheck` 내부 명령과 `cmd/theora/structurecheck.go`, `scripts/check.ps1`·`check.sh`. `config.gate`와 `theora structurecheck`는 `p2-gate` Goal의 Task가 지운다. `scripts/check.*` 삭제와 merge 조건 문구 교체(AGENTS.md·REVIEW-PROTOCOL·IMPLEMENTER-BRIEF·TASKS.md 머리말·OPERATOR-BRIEF)는 `gate-cli`가 병합되어 `theora gate`가 생긴 뒤 운영 세션이 문서 커밋 하나로 한다 (그 전에는 지금 문구가 유효하다).

### 16.7 운영 개선 (P2 운영 관측)

P2 무인 운영에서 운영자가 손으로 메우거나 attempt를 버린 지점이다. 각 항목은 독립이다.

**1. 병합 뒤 upstream push.** merge(§4.3-6)가 `refs/heads/<branch>`를 갱신한 뒤, 통합 브랜치에 upstream이 설정돼 있으면(`git rev-parse --abbrev-ref <branch>@{upstream}` 성공) `git push <remote> <branch>`를 한다. 설정 키는 두지 않는다 (upstream이 곧 opt-in이다). push는 merge 단계(`core/engine/merge.go`) 안에서 ref 갱신이 성공한 뒤 **merge mutex를 놓고** 한다. push 결과는 merge run의 성공 여부와 Task의 done 전이에 영향이 없다: 실패하면 WARN 로그(`push failed`, remote·branch·git 종료 코드)만 남기고 다음 merge의 push가 따라잡는다. git stderr는 로그에 넣지 않는다 (scrub 대상이 아니어서 자격 정보가 섞일 수 있다). force push는 하지 않는다. 인증은 사용자의 git 설정(credential helper)을 그대로 쓴다. git 자식 환경은 기존 gitops 규칙을 따르되, push만 system gitconfig를 읽는다 (`GIT_CONFIG_NOSYSTEM` 해제 — Git for Windows의 credential manager가 거기 있다). 그래도 credential helper가 동작하지 않으면 push 실패로 남긴다.

**2. 변경 없는 fix round.** fix round(round ≥ 2)에서 implementer가 아무 파일도 바꾸지 않고 submit하면 `empty_candidate`로 attempt를 버리지 않는다. 직전 `candidate_commit`을 그대로 쓰고, 그 round를 일으킨 단계로 돌아간다: gate 실패로 시작된 round면 같은 후보로 gate를 다시 실행하고(일시 실패·flake 대응), review로 시작된 round면 dispositions를 담아 review로 간다 (implementer가 모든 finding을 근거와 함께 거절한 경우). round 수는 그대로 하나 쓴다. round 1의 무변경은 지금처럼 `empty_candidate`다. capture run은 `candidate_commit`에 직전 값을 적고 result에 `"unchanged": true`를 남긴다.

**3. `theora goal update <goal.json>`.** 등록된 Goal의 `title`·`spec`과, 파일에 있는 Task 중 이미 등록된 id의 `title`·`spec`을 고친다. Task 추가·삭제·`deps`·`touches` 변경은 거부한다 (새 Goal을 만든다). `running`인 Task의 spec은 진행 중인 attempt에 반영되지 않고 **다음 attempt의 packet부터** 쓰인다 (packet은 prepare에서 한 번 채워져 그 attempt의 모든 round·review가 재사용한다). `done` Task의 변경은 거부한다. 검증은 `goal add`와 같은 형식 규칙(§10)이다. 한 트랜잭션이며 부분 적용은 없다. 바뀐 항목 수를 출력한다.

**4. `theora log` 출력 크기.** text 출력(UI `/log` 포함)에서 `model_request`의 `Instructions`는 run마다 첫 요청에서만 전문을 쓰고, 이후 요청은 `instructions: same as first request (<n> chars)`로 줄인다. `Items`는 요청마다 직전 요청 뒤에 추가된 항목만 쓴다. `--raw`는 지금처럼 events 원문 그대로다. 저장 형식(events)은 바꾸지 않는다.

**5. `theora goal close <goal> <reason>`.** 쪼개거나 대체해 더 진행하지 않을 Goal을 닫는다. 그 Goal에 `running` Task가 있으면 거부한다. `done`이 아닌 Task(pending·ready·blocked)를 모두 blocked, reason `closed: <reason>`으로 바꾼다 (schema 변경 없음). Goal 상태는 §4.2대로 `closed`로 계산되고 `status`·UI에 그렇게 보인다. 닫힌 Task는 `task retry`로 다시 열 수 있다 (blocked → ready 기존 전이. 의존이 아직 done이 아니면 pending으로 돌아간다). engine은 closed reason의 blocked Task를 다른 blocked와 같이 다루며 시작하지 않는다.

**6. UI 테스트와 실제 포트.** `TestUICancellationStopsServer`·`TestUIRefusesBusyPort`가 실제 `127.0.0.1:7470`을 잡아, `theora run` 중 운영자가 `theora ui`를 띄워 두면 모든 gate가 실패했다. listen 주소를 `cmd/theora` 내부에서 주입하고(production은 고정 `127.0.0.1:7470`, 설정 키 없음) 두 테스트는 임시 포트(`127.0.0.1:0` 또는 미리 잡은 임의 포트)를 쓴다. 포트 사용 중 오류 문구는 실제로 쓰려던 포트 번호를 담는다 (production에서는 7470).

