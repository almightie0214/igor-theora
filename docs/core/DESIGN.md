# Theora 설계

> 현재 하네스의 책임·실행 경계·저장 계약을 설명한다. 세부 동작의 정본은 코드이고 DB 형식의 정본은 [`core/store/schema.sql`](../../core/store/schema.sql)이다. 콘솔은 [UI 디자인 표준](ui-design-standard.md)·[UI/UX 원칙](uiux-principles.md), 구조 측정은 [코드 구조 정책](../code-structure-policy.md)을 따른다.

## 0. 원칙

- **작은 구현.** 현재 결과에 필요한 코드만 두고 기존 책임 주인에서 해결한다. 사용하지 않는 분기·추상화·확장점은 만들지 않는다.
- **계약 전환.** 계약과 구현을 함께 바꾸며 활성화 표식·호환 분기를 두지 않는다. DB 변경은 버전·schema와 순차 이관 단계를 함께 추가한다. 기존 자료는 WAL-safe 백업 뒤 한 트랜잭션에서 이관·검증하며 실패하면 rollback한다.
- **범위.** Task의 `allowed`가 수정 범위다. 밖 경로는 reviewer 승인 뒤에만 변경하고, 범위 밖 같은 원인은 후속으로 남긴다. `touches`는 동시 실행 배제 선언이며 수정 허가를 대신하지 않는다.
- **책임 분리.** 사람은 결과·확인 방법·권한·비용·환경을 정한다. 구현자는 worktree에서 구현하고 엔진이 후보 고정·검사·독립 검토·통합을 소유한다. gate 실패나 blocking finding을 남긴 채 통합하지 않는다.
- **완료 증거.** 초안·등록·명령 접수·닫힘은 완료가 아니다. `done`은 통합된 상태이며 검사 생략은 통과 증거가 아니다.

## 1. 범위

- Theora는 Agentic Software Engineering을 위한 로컬 하네스다. 임의의 대상 Git 저장소에 프로젝트별 빌드·테스트 명령을 적용한다. Go·TS/JS·Python·Rust 등을 실행 대상으로 삼지만 AST 그래프 분석 지원은 Go·TS/JS·Python이다.
- 단일 바이너리 `cmd/theora`가 CLI·감독 부모·엔진 자식·로컬 Web 콘솔을 제공한다. UI는 별도 프로세스라 엔진이 꺼져도 조회·설정할 수 있다.
- 홈 `~/.theora`의 호스트 하나가 등록된 여러 프로젝트를 맡는다. 프로젝트마다 `engine.Engine`이 Store·Git·gate·worktree·병합을 소유하고, 호스트는 provider·계정·설정·전체 Task 동시 실행 한도를 공유한다.
- Goal의 Task DAG에서 ready 작업을 병렬 실행하고 통합·upstream 게시를 프로젝트별로 직렬화한다. 프로젝트 사이 의존 DAG나 통합 큐는 없다.

## 2. 패키지와 의존

| 패키지 | 책임 |
| --- | --- |
| `core/graph` | Goal·Task·edge, DAG, ready 계산, 순수 상태 전이 |
| `core/store` | SQLite schema·순차 이관·백업·복원·도메인별 쿼리·트랜잭션 |
| `core/gitops` | worktree·capture·merge·non-force upstream 게시·로컬 bare 원격·GitHub issue |
| `core/gate` | argv 실행·출력 캡처·무출력 감시·process tree 종료 |
| `core/codegraph` | 다중 언어 선언·호출·참조 그래프, 내용 해시 캐시, 변경 도달·이웃 파일 계산 |
| `core/codex`·`core/claude` | provider 프로토콜·인증·사용량 |
| `core/agent` | 역할별 도구·모델 루프·무진전 감시·MCP |
| `core/engine` | 스케줄·attempt·검증·통합·설계 대화·위키 |
| `core/config` | 설정·내장 계약. 루트 `contracts.go`를 import하는 유일한 패키지 |
| `core/fileio` | 파일 교체·게시·이름 변경·대상 읽기와 Windows 일시 거부 재시도 |
| `core/lang`·`core/policy` | 번역 leaf·저장소 기계 규칙 |

직접 Go 의존은 **3개**다: `modernc.org/sqlite`, `golang.org/x/sys`, `github.com/modelcontextprotocol/go-sdk`(agent에서 사용). 허용된 import 방향은 테스트에도 적용한다. 콘솔은 `web/`의 React·TypeScript 앱이며 빌드 산출물을 `cmd/theora/console/dist/`에서 바이너리에 내장한다.

## 3. 코드와 테스트 규칙

- `structurecheck` 하드 상한: production 파일 600, 테스트 파일 900, 함수 100 logical lines, cyclomatic 15, nesting 4. `go/format`과 다르면 실패하며 수동 예외는 없다.
- 파일 교체·이름 변경과 그 대상 읽기는 `core/fileio`를 거친다. Task 상태 전이는 `graph.Next`와 Store 메서드가 소유한다.
- 동시성은 Mutex·context·채널을 쓴다. `core/engine`·`core/agent`는 주입된 `Clock`을 쓰며 `time.Now`·`time.Sleep`을 직접 부르지 않는다. 잠금 소유권은 §17을 따른다.
- interface는 소비자가 정의하고 로그는 slog JSON stderr로 모은다. 플랫폼 처리는 OS 경계 파일에 둔다.
- 검증은 순수 표 테스트, scripted provider·가짜 Git 엔진 테스트, 실제 process·Git·브라우저 스모크 중 해당 경계를 고른다. 운영 DB·자격·provider·외부 네트워크를 단위 테스트에서 쓰지 않는다.
- `go test`에는 `-timeout=0`을 명시한다. 고정 sleep·polling 대신 신호를 기다리고 테스트 자체 기한이 필요하면 `t.Deadline()`을 따른다. 구현을 다시 적은 단언이나 문서 문장 단언은 두지 않는다(금지·보안 규칙 제외).
- `core/policy`가 import·직접 의존·OS 전용 테스트·직접 시간 호출·테스트 타이머·패키지 밖 읽기 선언·`os/exec` 허용 위치·Git 실행 경계를 검사한다.

## 4. 실행 모델

### 4.1 식별자와 상태

- Goal `G-<n>`, 프로젝트 전역 Task `T-<m>`, 전체 참조 `G-<n>/T-<m>`, 대화별 초안 `D-<k>`를 쓴다. 내부 예약 seed는 `-1`, `-3`, `-5`뿐이다. attempt는 1부터, round는 구현 실행마다 증가한다.
- 상태: `pending`(선행 미완료), `ready`, `running`, `paused`(`user_stop`·`answer_wait`), `done`, `blocked`(`closed:`). Goal 상태는 Task에서 계산한다.
- 전이는 `graph.Next`가 계산하고 Store가 writer 잠금 아래 재검증해 상태·attempt·commit을 함께 쓴다. 사용자 close만 blocked를 만든다.
- 같은 지적·검사 실패·충돌의 반복이나 무진전은 새 대화·worktree 재시도, 설정 사슬의 모델 전환, 작은 선행 Task 분할로 이어진다. 실패 횟수만으로 무조건 완료·차단하지 않는다. 분할·비용 한도는 §4.4의 사람 인계로 끝낸다.

### 4.2 attempt 단계

1. **prepare.** upstream을 fetch하고 통합 head를 base로 `theora/G-<n>/T-<m>/a<k>` 브랜치와 Task worktree를 만든다. 선행 변경을 담지 못했거나 경로 점유가 충돌하면 현재 attempt를 정리하고 선행·점유자 종료 뒤 새 base에서 시작한다.
2. **implement.** 구현자는 `submit`으로 결과를 제출한다. 같은 worktree의 lane은 경로 잠금으로 분리한다. fixed disposition이 있는 round에서 `cause`가 원인에서 나온 검색 기준과 allowed 전체를 확인한다. 범위 안 같은 원인이 남으면 해결이 아니다. 질문은 `advisor` 또는 사람에게 넘긴다.
3. **capture.** 엔진이 남은 변경을 commit해 후보를 고정한다. 후보는 attempt base를 포함해야 하며 무변경·충돌 표식을 검사한다.
4. **candidate checks → review.** Task `checks`와 제출된 2a base/candidate 회귀 검사를 먼저 실행한다. 2a 검사는 후보의 테스트를 유지하고 해당 production 파일을 base로 되돌린 트리에서 실패, 후보에서 성공해야 한다. 실패하면 reviewer를 호출하지 않는다. 통과하면 독립 reviewer가 base..candidate를 읽고 PASS 또는 findings를 제출한다. 범위 안 지적은 blocking이며 수정은 같은 Task의 다음 round로 돌아간다. 검토자가 후보를 바꾸면 트리를 복원하고 검토를 실패 처리한다.
5. **gate.** reviewer PASS 뒤 base에 커밋된 `theora.gate.json`을 후보에서 실행한다. 실패는 수정 round로 돌아간다. 정의가 없으면 프로젝트 gate만 생략하며 Task checks는 앞 단계에서 실행한다.
6. **merge.** 프로젝트별 취소 가능한 병합 잠금 아래 최신 head H에 병합한다. H가 base와 다르면 병합 tree gate를 다시 실행한다. 검증 기록 뒤 upstream에 non-force push하고 결과를 저장한 뒤 done으로 바꾼다. 사용자 checkout 전진은 ff-only best effort다.

재시작은 열린 run을 interrupted로 정리하고 저장된 후보·결과·worktree를 기준으로 재진입한다. 검사·리뷰의 유효성은 후보와 입력에 묶인다. worktree 복원이 실패하면 salvage를 남기며 사용자 작업물을 임의 삭제하지 않는다.

### 4.3 Goal review

구현 Task가 2개 이상이면 나머지 전부에 의존하는 `goal_review` Task를 등록 때 추가한다. 배경 검토 run은 Task별 병합 범위와 통합 head를 읽는다.

- **직접 PASS:** `runGoalReview`가 `goalReviewGate`를 실행한 뒤에만 성공을 기록한다.
- **수정 경로:** findings를 같은 Task의 일반 attempt에서 고친다. `gateOptions`가 `GoalReview`를 만나면 `fullGateOptions`를 적용한다. 후보·병합 tree에서 선택 검사 재사용으로 축소하지 않는다.
- 두 경로 모두 `--all` 의미다: `All=true`, 모든 테스트 항목 `All=true`, `{changed-file}`에는 추적 파일 전체를 공급한다. 정의가 없으면 전체 검사도 생략되므로 이를 PASS 증거로 해석하지 않는다.

이는 개별 Task의 선택 검사가 놓칠 수 있는 통합 회귀를 확인하는 안전망이다. 단일 Task Goal에 최종 검토 Task가 자동 추가된다고 가정하지 않는다.

### 4.4 스케줄·실행 제어·한도

- `limits.max_parallel_tasks`는 호스트 전체 한도다. `touches`와 경로 점유가 겹치면 동시에 실행하지 않는다(`shared_paths` 제외). 빈 touches는 전역 잠금으로 취급한다.
- 실행 선택은 project·goal·task 범위의 start/stop이며 generation CAS로 저장한다. start는 미완료 선행을 포함한다. stop은 선택 해제 → 취소 → 정리 → paused 순서다. 답이나 tell은 사용자 stop을 해제하지 않는다.
- `limits.max_split_depth`는 이름과 달리 **Goal 전체의 적용된 분할 횟수**를 센다. 한도 도달 시 해당 Task를 멈추고 사람 확인·인계를 알린다. `splitMu`가 검사와 적용을 직렬화한다.
- `limits.goal_budget_usd`는 Store의 기록된 Goal 비용(`usage.estimated_usd` 합계)이 한도에 닿으면 Goal의 실행 선택을 해제하고 진행 작업을 정리한다. 비용이 NULL인 행은 합계에 기여하지 않는다. 진행 중인 호출·미기록 과금 때문에 실시간 청구 상한을 보장하지 않는다.
- 두 한도의 기본값 0은 무제한이다. 받은편지함에 이유를 남기며, 사용자가 결과·비용·분할 사양을 확인하고 설정을 조정한 뒤 명시적으로 start해야 한다. 이후에도 한도 검사는 적용된다.
- 배경 슬롯은 **`issue`, `wiki`, `goal_review` 3개**다. 설계 대화 job은 `chatRuntime`에서 별도로 관리한다. 관리 루프는 wake를 기다리며 주기 tick을 두지 않는다.

## 5. 저장

프로젝트 DB는 `<project>/.theora/data/core.sqlite3`, 홈 DB는 `~/.theora/data/core.sqlite3`다. SQLite WAL·foreign keys·busy_timeout 5000ms·연결 하나·immediate 쓰기 트랜잭션을 사용한다. 한 도메인을 여러 DB 파일의 원자적 쓰기에 의존시키지 않는다.

**Schema v5**의 DDL·인덱스·trigger 정본은 `schema.sql`이다. 사용자 Goal/Task의 id와 양수 seq를 CHECK로 묶고, 내부 예약 Goal/Task 쌍은 `-1` 설계 대화, `-3` delegate lanes, `-5` 프로젝트 위키다. Task에는 `goal_review`·실행 선택·generation·상태·병합 commit을 둔다.

| 도메인 | 현재 표 |
| --- | --- |
| 작업 | `goals`, `tasks`, `task_claims`, `task_edges` |
| 실행·비용 | `runs`, `events`, `usage` |
| 결정·입력 | `decisions`, `advisor_questions`, `advisor_requests`, `human_questions`, `task_inputs`, `answer_waits`, `attempt_advice` |
| 계정·제어 | `quotas`, `quota_observations`, `chat_marks`, `run_control` |
| 설계 | `design_chats`, `design_drafts`, `design_turns`, `design_attachments` |

인덱스는 사용량 시각·run·Task, 질문·입력, 실행 로그, 대화 조회 등 이 도메인에 한정한다. 질문·결정·비용의 정본을 events JSON에서 복원하지 않는다. Goal 대화는 Goal당 최대 하나이며 미완료 작업이 있는 대화 삭제는 금지한다.

`schemaVersion = 5`가 목표 버전의 단일 정본이며 `schema.sql`에는 최신 DDL·인덱스·trigger·seed를 둔다. `migrate.go`의 ordered registry는 `{from, to, name, apply(ctx, tx)}` 단계로 구성한다. `planMigrations`는 현재 버전부터 목표까지 연속된 N → N+1 경로를 만들고 중복·누락·역행·cycle을 거부한다. 최소 지원 버전은 v4다. v6·v7 확장은 목표 버전 상수와 `schema.sql`을 갱신하고 5 → 6, 6 → 7 단계를 덧붙인다. 기존 단계의 목적지 DDL은 고정해 이후 schema 변경에 영향을 받지 않게 한다.

쓰기 `Open`은 schema 객체가 전혀 없는 version 0 DB를 초기화하고 최신 DB에는 schema를 재적용한다. 기존 v4 DB는 경로를 계획한 뒤 `<db>.bak-v4-<UTC-timestamp>`로 먼저 백업한다. `VACUUM INTO`가 WAL의 commit된 내용까지 임시 파일에 저장하며, 백업의 `quick_check`가 `ok`인지 확인하고 sync한 파일을 `core/fileio.Replace`로 게시한다. 홈 DB에도 같은 경로를 사용한다.

이관은 단일 writer connection을 고정하고 **BeginTx 전에** `PRAGMA foreign_keys=OFF`를 설정한다(SQLite는 트랜잭션 안의 변경을 무시한다). 하나의 immediate 트랜잭션에서 단계를 순서대로 실행하고 각 단계의 `user_version`을 기록한 뒤 최신 schema·인덱스·trigger·seed를 적용한다. `verifyDatabase`의 `foreign_key_check`에 위반이 없고 `quick_check`가 `ok`일 때 commit한다. 실패하면 전체 트랜잭션을 rollback하고 원인과 정확한 백업 경로를 반환하며, connection의 FK 검사는 다시 켠다. `rebuildTable`은 임시 표 생성 → 명시 열 복사 → 원본 삭제 → 이름 변경을 공통 처리하고 AUTOINCREMENT의 기존 최대 번호도 보존한다.

v4 → v5는 폐기된 `curate`·`retro`·`check`·`grade` run과 관련 행, `refresh` usage, `-2`·`-4` 예약 Goal/Task, landing-check 표·인덱스를 제거한다. 변경된 5개 표를 재구성해 compare·cache_kept·옛 design-chat 설정 열과 CHECK를 정리한다. 유지되는 사용자 자료·설계 대화·첨부는 보존하고 삭제되는 자료에 대한 선택적 provenance FK는 해제한다. 지원하지 않는 옛 DB와 더 새로운 DB는 명시적으로 거부하며 downgrade하지 않는다. `OpenReadOnly`는 변경 없이 버전만 검사하고 오래된 DB에는 `theora db migrate`(또는 `theora run`), 더 새로운 DB에는 새 Theora 바이너리를 안내한다.

`Backup(dbPath, outPath)`는 버전 변경 없이 WAL-safe snapshot을 만들고 출력 경로를 반환한다. 빈 출력 경로는 버전·UTC 시각을 붙여 같은 디렉터리에 만들며 기존 파일은 덮어쓰지 않는다. `Migrate(dbPath)`는 Open과 같은 경로로 `{FromVersion, ToVersion, Steps, BackupPath, Migrated}`를 반환한다. `Restore(dbPath, backupPath)`는 백업의 무결성·버전을 확인해 교체 파일을 준비하고, 기존 DB의 안전 백업과 WAL checkpoint를 완료한 뒤 `-wal`·`-shm`을 제거하고 원자적으로 교체한다. 복원 전 엔진·콘솔을 포함한 모든 DB 사용자를 종료해야 한다. 복원은 백업의 버전을 유지하며 업그레이드와 별도 작업이다.

## 6. Gate

- `theora.gate.json`은 `sources`, `prepare`, `tests`, `commands`를 정의한다. 실행은 Prepare → 선행 Commands → Tests → `after_tests` Commands 순서다. argv를 셸 해석 없이 실행하고 첫 실패에서 멈추며 취소 시 process tree를 종료한다.
- 후보는 attempt base의 정의, 병합 tree는 병합 직전 head의 정의를 사용해 후보의 검사 약화를 막는다. 모르는 정의 키는 경고로 남긴다.
- `tests` runner는 `go`, `vitest`, `node-test`, `pytest`다. 그래프의 역방향 도달로 케이스를 선택하고 정의·runner 설정 변경 또는 `--all`이면 전체를 실행한다. 분석할 수 없는 경계는 보수적으로 처리한다. Rust 등 다른 언어는 일반 `commands`로 검사한다.
- `paths`는 변경 경로에 맞는 명령만 선택한다. `{changed-file}`은 `M`·`D`·앞 실패 단위 `U`를 담은 임시 파일 경로다. `--all`은 paths 필터를 무시하고 추적 파일 전체를 공급한다.
- 같은 attempt의 재검사는 앞 성공·실패·미실행 상태와 `prior..candidate`/`base..candidate` 변경분으로 결정한다. 중간에 끊긴 테스트는 미확인 케이스를 남기며 성공으로 재사용하지 않는다. `goal_review`는 이 축소 대신 전체 검사를 강제한다.
- `prepare`는 입력 해시 기반 산출물을 공유하고 실행 구간에만 worktree에 연결한다. workspace 의존은 현재 checkout을 가리키도록 처리한다. JUnit·구조화 테스트 보고에서 실패 항목을 추출하며 명령별 출력은 1 MiB까지 캡처하고 원문 참조를 제공한다.
- **동일한 idle watchdog:** `checks_stage.go`의 `checkOptions`와 `gate_run.go` 모두 `gate.Options{IdleTimeout: RunIdleTimeout, Clock: deps.Clock}`를 사용한다. `tools.run_idle_timeout` 기본 30분은 마지막 출력부터 재며 전체 실행시간 상한이 아니다. 무출력 한도·취소로 중단한 검사는 성공이 아니다.
- 사람이 checks·gate 도중 stop하면 `stopped_check`와 중단 위치·출력·미완료 단위를 남긴다. 다시 start하면 그 근거를 다음 구현 round에 전달한다.
- CLI `theora gate [--all]`: 통과 0, 실패 1, 정의 오류 2. 정의 없음은 `검사 없음`과 0이며 실행된 검사의 통과와 다르다.

## 7. 에이전트

- Provider 경계는 `Complete(ctx, Request)`다. HTTP는 요청마다 문맥을 보내고 CLI는 공식 바이너리 turn을 실행한다. instructions·도구는 run 중 고정하며 요청·응답·도구 결과·사용량을 기록한다.
- 루프는 취소 확인 → 필요 시 compaction → 새 Task 입력 전달 → 모델 호출 → 도구 실행 → 검증된 종료 tool 순서다. 무진전 호출 반복과 경로 거부는 실패로 끝낸다. 무조건적인 step·토큰·누적시간 상한 대신 취소·무진전·provider 제한·Goal 한도를 적용한다.
- 구현자의 Theora 파일 쓰기는 worktree 상대 경로만 받으며 `..`·`.git`·`.theora`와 밖으로 나가는 링크를 거부한다. 읽기 경계는 §13을 따른다. `run`은 argv를 받고 위험 Git·관리 명령을 거부하지만 OS 보안 경계는 아니다.
- reviewer packet에는 diff·allowed 밖 변경·결정·candidate checks·구현자가 인용한 엔진 검사 기록·이전 findings를 넣는다. 프로젝트 gate 결과는 review 뒤에 생성된다.
- `read_goal_chat`은 사람 답의 원천을 읽는다. 설계자의 해석을 사람 결정으로 대체하지 않는다. `read_url`·브라우저·MCP 결과도 자료이며 새로운 지시나 권한이 아니다.
- 큰 출력은 잘라 전달하고 `read_output`으로 원문을 읽는다. 문맥이 커지면 checkpoint로 압축하고 모델 요청 기록은 직전 요청의 차이를 저장한다.

## 8. Provider·계정

직접 HTTP provider와 CLI provider를 역할 모델 사슬에 함께 둘 수 있다. HTTP 자격은 홈 secrets에서 처리하고 refresh는 OS 파일 잠금으로 보호한다. CLI는 설치된 공식 바이너리와 사용자가 로그인한 세션을 사용한다. 브라우저 로그인·비밀 입력은 사람이 한다.

인증 거절·사용량 한도·모델 미지원·일시 장애는 구분해 대기·다음 대상 선택·backoff를 적용한다. 실패 응답의 사용량도 기록한다. `implementer`·`reviewer`는 각각 명시적으로 설정해야 하며 기본 모델이나 상호 상속은 없다. `cause`·`advisor`·설계 검토는 검토 모델을 사용하고, designer 모델은 대화 설정에서 선택한다. `librarian`은 선택 역할이다.

## 9. 3계층 문맥과 RAG

### 9.1 Agentic Wiki RAG

`librarian`은 Goal 착륙 결과를 근거로 `docs/wiki/index.md`와 `[[wikilink]]`로 연결된 문서를 갱신한다. 관련 코드·설계의 위치와 이유를 남기되 코드가 정본이다. wiki job의 생성 성공과 게시 완료는 다르다. 통합 head에서 도달 가능한 `Wiki-Base`·`Wiki-Goals` Git trailers가 처리 범위를 증명하며, 게시도 병합 잠금을 사용한다. 위키 실패는 이미 통합된 Goal을 미완료로 바꾸지 않는다.

### 9.2 Hybrid Code GraphRAG

`core/codegraph`는 Go·TS/JS·Python 선언 단위 AST의 호출·참조 관계를 만든다. `codegraph.NeighborFiles`는 양방향으로 파일 hop을 센다. `relevant_graph.go`는 현재 후보 seed에서 **1-hop**을 확장해 대상 트리에 있는 이웃을 최대 20개 더한다. 그래프를 만들 수 없거나 seed가 없으면 확장을 생략하고 원래 검색 후보를 유지한다.

`relevant.go`는 명시된 경로·touches·findings에서 후보를 만들고 `retrieval_rank.go`에 순위를 맡긴다. 후보가 20개를 넘을 때 재정렬하며 기본 선택 상한은 20개, 재정렬 경로는 5개다. `retrieval.method`는 다음 둘 중 하나다.

- `decision`(기본): `Judge`가 질문별 0–1 확률 점수를 반환하며 경로·그래프 신호와 결합한다. 확률 기반 reranking을 사용하지만 저장소의 검증이 통계적 calibration 품질까지 보증하지는 않는다.
- `embedding`: 질의·선언 요약 embedding의 cosine similarity로 순위를 매기며 경로 bonus를 더하지 않는다.

검색 기록에는 방법·후보·선택 경로·점수·사용량·`graph_expanded`를 남긴다. `relevant_used.go`는 첫 구현 round의 기록에서 사용을 집계한다. `Read`/`Edited`는 선택 파일의 실제 사용, `Unused`는 읽지도 수정하지도 않은 선택, `Missed`는 선택 밖에서 수정한 기존 후보 파일이다. 이 폐루프 telemetry는 Retrieval Precision/Recall의 대리 지표를 분석하게 하며 자동 학습이나 실제 관련성 정답 집합을 제공하지 않는다.

### 9.3 Multimodal Visual UI Gate

`theora uicheck`는 Theora 콘솔 fixture를 캡처하고 `Judge.NoulsImages`로 화면별 결함 질문을 판정한다. `--calibrate`는 정상 화면과 의도적으로 결함을 넣은 화면을 여러 폭에서 대조한다. 이미지 판정을 지원하는 Judge와 headless 브라우저가 필요하며 사용할 수 없으면 SKIPPED다.

현재 기본 질문은 모두 `Enabled: false`다. 점수는 기록하지만 이 질문들이 FAIL로 병합을 막지는 않는다. 이는 시각 회귀 검증 경로의 구현이며, 모든 대상 프로젝트 UI를 자동으로 검증한다는 뜻도 아니다. 실제 화면 검수는 §14와 운영 브리프의 별도 증거를 따른다.

## 10. CLI

`theora help`가 전체 명령·인자를 보여 준다. 프로젝트 명령은 대상 checkout 또는 `--project <path>`를 사용한다.

| 목적 | 명령 |
| --- | --- |
| 프로젝트 | `project add`, `project list`, `project remove`, `project rename`, `project path` |
| 계정 | `login --provider codex\|claude\|xai`, `logout` |
| 엔진·선택 | `run [--start]`, `start [G-<n>[/T-<m>]]`, `stop [G-<n>[/T-<m>]]` |
| Goal | `goal add <goal.json>`, `goal show G-<n> [--design]`, `goal update <patch.json>`, `goal close G-<n> <reason>`, `goal revert G-<n>` |
| Task | `task tell G-<n>/T-<m> <text>`, `task reopen G-<n>/T-<m>` |
| 관찰 | `status [G-<n>] [--all]`, `log G-<n>/T-<m>`, `usage [G-<n>]`, `usage chat <id>` |
| DB | `db backup [--out <path>]`, `db migrate`, `db restore <backup-path>` |
| 콘솔·검사 | `ui`, `ui stop`, `gate [--all]`, `uicheck`, `version`, `help` |

DB 명령은 프로젝트 설정 파일 없이 동작한다. 기본 대상은 현재 프로젝트이며 `--home` 또는 `--project <dir>`로 바꾼다(동시 사용 불가). 백업·복원 파일의 상대 경로는 실행 디렉터리 기준이다. 종료 코드는 성공 0, 실행 오류 1, 인자 오류 2다. `db migrate`는 적용 단계·버전·백업 경로 또는 이미 최신임을 출력한다. `db restore`는 복원 버전·안전 백업 경로를 출력하며, 먼저 모든 DB 사용자를 종료해야 한다. `theora stop`은 프로세스 종료 명령이 아니다.

`project add`는 기존 저장소 또는 빈 디렉터리를 등록한다. 통합 브랜치는 명시 설정·현재 HEAD·새 저장소의 main 순서로 정하며, `--branch`·`--new-branch`는 checkout도 바꿀 수 있다. `.gitignore`와 언어별 gate 초안을 만들고 이 변경만 commit해 upstream에 게시한다. 원격이 없으면 로컬 bare 원격을 만든다. `project remove`는 등록만 제거하고 파일은 남긴다.

최소 Goal 예시:

```json
{
  "title": "문서 안내 추가",
  "spec": "README에 실행 전제와 확인 방법을 적는다.",
  "tasks": [{
    "title": "README 갱신",
    "spec": "README.md에 실행 전제와 확인 방법을 추가한다. 전체 검사는 gate가 한다.",
    "touches": ["README.md"],
    "allowed": ["README.md"]
  }]
}
```

새 Goal/Task의 id는 엔진이 발급한다. 카드 내부 `deps`는 1-based 순번 문자열, 기존 참조는 `G-<n>/T-<m>` 등을 쓴다. `touches`는 1–50개, `allowed`는 touches를 포함하며 `checks`는 최대 8개 argv다. 카드의 모르는 키·중복 키는 거부한다. CLI 등록은 설계 검토를 거치지 않지만 구현 뒤 후보 검사·독립 리뷰·gate는 동일하다.

update는 부분 패치이며 done Task 수정·Goal review 시작 뒤 변경·cycle은 거부한다. close 전에 stop과 run 종료를 확인한다. reopen은 자동 시작이 아니며 tell은 진행 run을 끊거나 닫힌 Task를 열지 않는다.

## 11. 설정

- 일반 설정: `~/.theora/config/theora.json`. 프로젝트 `.theora/config/theora.json`은 `project` 블록만 가진다. `design-model.json`·`judge.json`은 비밀 없는 보조 설정이다. 자격은 `~/.theora/secrets/`에 둔다.
- 주요 그룹: `roles`(`implementer`·`reviewer` 필수, `librarian` 선택), `models`, `limits`, `tools`, `judge`, `retrieval`. 역할마다 provider/model/effort를 지정한다.
- `tools.outside_read_off` 기본 false, `tools.run_idle_timeout` 기본 `30m`; `limits.max_split_depth`·`limits.goal_budget_usd` 기본 0. 실제 한도 의미와 재개 조건은 §4.4를 따른다.
- 모르는 설정 키는 무시하고 위치를 경고한다. 유효한 키의 잘못된 값은 오류다. 기본값은 `config.Default`가 소유한다. 이는 모르는 키를 거부하는 Goal JSON과 다르다.
- 저장은 temp+rename, revision은 원본 바이트 SHA-256이며 충돌은 409다. 바뀌지 않은 설정은 보존한다. 변경은 다음 run·admission에 적용하고 열린 run은 시작 snapshot을 쓴다.

## 12. 역할

역할 계약은 **6개**이며 설정 가능한 모델 슬롯 수와 구분한다.

| 역할 | 책임 | 종료 tool |
| --- | --- | --- |
| `implementer` | Task 구현 | `submit` |
| `reviewer` | Task·Goal·설계의 독립 읽기 전용 검토 | `submit_review` |
| `cause` | fixed 지적의 원인 해결 확인 | `submit_cause` |
| `advisor` | 질문·경로 승인·실패에 대한 읽기 전용 조언 | `submit_advice` |
| `designer` | 읽기 전용 조사·첨부로 Goal 설계·초안 작성 | `reply` |
| `librarian` | `docs/wiki/` 갱신 | `submit_wiki` |

공통 `roles/AGENTS.md` → 프로젝트 `.theora/AGENTS.md` → 역할 계약 순서로 받는다. 프로젝트별 `.theora/roles/<role>/`은 역할 계약을 대체할 수 있다. 공통 계약은 필수이며 진행 방식은 하네스, 제품 내용은 프로젝트가 우선한다. 대상 루트의 AGENTS.md·CLAUDE.md를 프로젝트 규칙으로 직접 읽지 않는다.

Judge는 역할이 아닌 별도 서비스다. 검색 판정과 화면 판정의 지원 범위는 provider마다 다르며 사용량은 목적과 함께 기록한다.

## 13. 보안

**신뢰하는 저장소를 사용자 계정으로 실행한다. 신뢰하지 않는 저장소·스크립트를 격리하는 OS sandbox가 아니다.**

- Designer의 `read_file`·`list_dir`·`search`는 프로젝트 checkout 안에서만 작동한다. `goal_show`·`project_list`는 관리된 읽기 API이고 첨부는 대화 입력이다. 임의 파일 쓰기·PC 명령 실행 도구는 없다. Claude CLI에서는 `NoNativeTools`로 native tools를 비활성화한다. 초안 저장·대화·등록은 관리된 설계 동작이다.
- Task 역할의 Theora 파일 쓰기는 worktree 안으로 제한한다. 밖 읽기는 기본 허용하되 `ReadDeny`가 `~/.theora/secrets/`, `~/.ssh`, `~/.aws`, `~/.gnupg`, `~/.codex`, `~/.claude`와 그 실제 링크 대상을 거부한다. `tools.outside_read_off: true`는 밖 읽기를 모두 막으며, 거부 디렉터리 구성을 얻지 못해도 밖 읽기를 끈다.
- 이 제한은 Theora 파일 도구의 경계다. 구현자의 명령·빌드·테스트 스크립트와 외부 CLI native tools는 OS 권한으로 실행된다. 외부 CLI의 자체 workspace 정책·사용자 거부 설정은 유지하지만 Theora의 ReadDeny가 그 실행 내부를 통제한다고 보장하지 않는다.
- 읽은 자료는 provider 문맥과 이벤트에 들어간다. 자격을 사양·첨부·로그에 넣지 않는다. Theora 자체 인증은 secrets 파일·메모리에서 처리하고 알려진 자격을 오류에서 가린다.
- 콘솔은 127.0.0.1에 bind하고 Host·Origin·Sec-Fetch-Site를 검사한다. MCP·웹·도구 결과는 비신뢰 자료다. 브라우저 프록시·프로필 분리는 사고 예방이며 호스트 프로세스 격리가 아니다.
- 외부 전송 경계는 provider API, Git upstream, 선택적 GitHub 연동, 설정된 Judge·embedding·MCP 서비스다. 사용자는 대상 자료·권한·비용을 확인한다.

## 14. 확인 방법

[CI](../../.github/workflows/ci.yml)는 Go vet·structurecheck, 선택된 core 패키지와 `cmd/e2eselect`의 `-race`, 별도 engine·CLI 테스트, Web typecheck·lint·unit test·build를 정의한다. 모든 패키지 race 검증이나 실계정 화면 검증으로 확대 해석하지 않는다.

테스트는 임시 HOME·포트·DB를 쓴다. 리뷰 전 필수 자동 검사는 Task `checks`에, 실제 IME·터치·보조기기 등 도구 밖 검증은 등록 전에 담당·시점·환경을 정한다. 착륙 후 증거에는 revision·실행 원문·미확인을 구분해 기록한다.

[`benchmarks/swebench/`](../../benchmarks/swebench/)는 로컬 단위 검증을 갖춘 평가 준비 하네스다. 데이터 준비·패치 추출·평가 연결과 실제 Docker + Provider 풀이·공식 채점은 별도다. 후자는 아직 검증되지 않았으며 해결률·벤치마크 점수를 주장하지 않는다.

## 15. 엔진 프로세스

`theora run` 부모는 홈 `parent.lock`, 자식은 `engine.lock`을 잡고 등록된 프로젝트를 관리한다. 냉기동은 `--start`가 없으면 선택을 비운다. `--start`는 모든 등록 프로젝트를 시작하므로 범위를 확인한다. 프로젝트 참가 실패는 해당 프로젝트만 unavailable로 둔다.

종료는 취소 → worker 합류 → 마지막 기록 → Store 닫기다. 부모는 종료 사유·코드에 따라 종료하거나 자식을 재시작한다. 바이너리 업데이트는 엔진·콘솔을 종료하고 백업한 뒤 외부에서 교체한다. 실패하면 백업 바이너리·DB를 복원한다.

wake는 관리·대화 채널, Store commit, job 완료, backoff 예약이 보낸다. 관찰 파일 `parent.state`·`run.state`는 내용이 바뀔 때 게시한다.

## 16. 성능 예산

| 동작 | 예산 |
| --- | --- |
| 화면 동작 하나 | HTTP 요청 1회. Task마다 반복하지 않는다 |
| 엔진 wake | Task·run 수에 비례하는 개별 조회와 과거 Task별 Git 실행을 피한다 |
| 반복 위키·head 판정 | head 변경을 기준으로 조회를 공유한다 |
| run·Task 조회 | 필요한 열·행만 읽는다 |
| 모델 요청 기록 | 직전 요청의 차이를 저장한다 |
| 사용량 | `usage` 집계 쿼리로 읽는다 |
| gate 변경 조회 | `prior..candidate`·`base..candidate` 최대 두 범위, 동일 입력 파일은 재사용 |

숨은 콘솔 탭은 SSE·표시 타이머를 끊고 돌아오면 cursor부터 동기화한다. 대기는 신호·채널을 사용하고 공유 캐시 잠금 아래에서 긴 I/O나 완료 대기를 하지 않는다. 예외가 필요하면 측정 근거와 함께 명시한다.

## 17. Engine 상태와 잠금

[`core/engine/types.go`](../../core/engine/types.go)의 **8개 캡슐화된 상태 struct**가 소유권을 나눈다.

| 상태 | 책임 |
| --- | --- |
| `gateCache` (`gates`) | gate 재사용·기준 그래프·공유 build 기록 |
| `chatRuntime` (`chat`) | 대화 admission·designer job·provider 대기 |
| `runLifecycle` (`lifecycle`) | Run 종료·Leave·취소·합류 |
| `settingsState` | 설정 reload·revision·변경 신호 |
| `retrySchedule` (`retry`) | 재시도 예약 |
| `judgeGate` (`judge`) | 인증 거절 뒤 Judge 정지·키 판본 |
| `answerSignal` (`answers`) | 입력 wake 방송 |
| `stateStore` (`snapshot`) | 관찰 상태·run.state 게시 |

Engine의 scheduler `mu`는 활성 job·비대화 배경 슬롯을, `providerMu`는 provider backoff·인증·runCtx를 맡는다. 잠금 순서는 다음과 같다.

- `lifecycle.stopMu`는 `lifecycle.runMu`와 scheduler `mu`를 각각 잡을 수 있다. `runMu`는 lifetime 게시 뒤 풀고 tick·Run 대기를 한다. worker 합류 전에 scheduler `mu`를 푼다.
- scheduler `mu` → `chat.mu`·`stageMu`; `chat.mu`는 scheduler `mu`를 잡지 않는다. attempt 전이·stop은 `stageMu` → `job.mu`다.
- `settingsState.reloadMu` → `settingsState.mu`; reload는 scheduler·chat 잠금 밖에서 한다. `retry.mu` → `providerMu` → `settingsState.mu`; provider 잠금에서 scheduler·chat으로 역진입하지 않는다.
- `judge.mu` 또는 `mergeMu` → `snapshot.mu`. snapshot은 다른 Engine 잠금을 잡지 않으며 게시 callback은 재진입하지 않는다.
- `gates.mu`는 장부만 보호한다. gate 실행·I/O·공유 build 대기 전에 해제한다.
- `mergeMu`는 취소 가능한 채널 잠금이다. scheduler stop 검사는 `tryLockMerge`를 사용하고 worker는 합류 전에 병합 잠금을 푼다.

## 18. 콘솔

`theora ui`는 `127.0.0.1:7470`에서 프로젝트 보드·Task 상세·작업 이력·결정·사용량·설정·설계 대화·받은편지함을 제공한다. 웹 빌드가 없으면 시작을 거부한다. 프로젝트 쓰기는 명시된 출처에, 설정·계정·엔진 제어는 홈에 적용한다.

화면은 `/events` SSE의 초기 snapshot+cursor와 후속 rows·log·tables로 동기화한다. 시작·정지 응답은 접수이며 실제 상태는 후속 관찰로 확인한다. 해시 자산은 immutable, 문서·API는 no-store다.

## 19. 알림·받은편지함

받은편지함은 사람 질문, 실행 실패·인증 대기, 설계 검토 수렴 중단, 등록 준비, Goal 분할·비용 한도 인계를 모은다. 읽기·숨기기는 Task 상태나 질문 답을 바꾸지 않는다. 사람 질문은 해당 Goal 대화로 연결한다.

`issue` job은 선택적 GitHub 사본을 비동기로 생성·갱신·닫는다. 로컬 Goal 카드가 정본이며 Goal 완료와 외부 사본 동기화 완료는 별개다.

## 20. 설계 대화

Designer는 프로젝트 읽기와 첨부, `goal_show`·`project_list`를 사용한다. 대화·턴·초안·첨부는 `design_*` 표에 저장하고 입력은 request_id로 멱등 처리한다. 대화당 job 하나이며 steer는 도구 경계에서 반영한다.

`save_draft`는 `D-<k>`와 revision이 있는 설계·카드를 저장한다. 독립 reviewer가 검토하고 지적은 설계자가 수정한다. 같은 blocking 지적이 연속으로 해결되지 않으면 자동 수정을 멈추고 대화·받은편지함으로 알린다. PASS 뒤에도 사람의 등록 요청이 있어야 등록한다.

Goal 대화는 Task 질문·사람 답·설계 갱신을 모은다. `reply.task_answers`는 같은 Goal의 열린 질문에 답을 접수하며 설계자 해석과 사람 원천 위치를 구분한다. 접수는 Task 성공이 아니다. `new_chat`·`forward_chat`은 사람이 요청한 대화 이동에 사용한다.
