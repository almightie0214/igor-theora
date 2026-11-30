# Theora 설계

> **이 문서의 지위.** DESIGN은 `core/**`·`cmd/theora/**`가 향하는 목표 구조를 적은 짧은 문서다. 코드와 한 줄씩 맞추는 명세가 아니다.
> 세부 동작의 정본은 코드이고, DB 형식의 정본은 [`core/store/schema.sql`](../../core/store/schema.sql)이다.
> 목표가 바뀔 때만 고치며 날짜·이력·Goal 설계 링크·제거된 개념을 적지 않는다. 콘솔 모양은 [UI 디자인 표준](ui-design-standard.md), 화면 동작은 [UI/UX 원칙](uiux-principles.md), 구조 측정은 [코드 구조 정책](../code-structure-policy.md)을 따른다.

## 0. 원칙

- **작은 구현.** 결과가 같으면 코드가 적은 쪽, 기존 코드 재사용, 삭제를 고른다. 쓰지 않는 분기·필드·interface·확장점·placeholder를 미리 두지 않는다. API와 상태는 기존 소유 컴포넌트에 둔다.
- **호환 코드 없음.** 내부 계약은 판본을 두지 않고 계약과 구현을 함께 고친다. 활성화 표식(`*_active`)·호환 분기·직전 바이너리 복귀·옛 자료나 옛 설정의 판독·Open 때 ALTER·재구성·backfill을 두지 않는다. 계약을 나란히 두면 모든 호출자와 재진입의 조합이 늘어나기 때문이다.
- **변경과 실패.** DB 형식 변경은 `schema.sql`을 고치고, 기존 DB는 바이너리 밖 일회성 스크립트로 옮기거나 초기화한다. 업데이트가 실패하면 백업을 복원한다.
- **범위.** Task는 allowed 경로 안에서 끝난다. 계획 밖 경로는 reviewer가 승인할 때만 바꾸고, 같은 원인이 Task 밖에 남으면 후속으로 남긴다. 전환은 한 Task 안에서 끝내거나 Goal 전체로 착륙한다.
- **실행과 검토의 경계.** Task마다 worktree를 두고 엔진이 capture·gate·독립 리뷰·통합을 소유한다. 구현 에이전트는 commit·merge·push하지 않는다. gate 실패나 blocking finding을 남긴 채 통합하지 않는다.
- **멈춤.** 사용자 stop은 실행을 일시정지한다. 실행 중인 Task가 선행을 담지 못한 attempt 위에 있거나 요청 경로가 다른 실행 중 Task의 경로와 겹치면 엔진이 그 attempt를 끝내고 상대가 끝난 뒤 새 attempt로 시작한다. 엔진이 Task를 blocked로 만드는 길은 사용자 close 하나다.

## 1. 범위

- 단일 바이너리 `cmd/theora`가 CLI, 감독 부모·엔진 자식, 127.0.0.1 콘솔을 제공한다. UI는 별도 프로세스라 엔진이 꺼져도 조회·설정이 된다.
- 홈 `~/.theora`의 엔진 프로세스 하나가 등록된 모든 프로젝트를 맡는다. 프로젝트마다 `engine.Engine`이 Store·Git·gate·worktree·병합을 소유하고, 호스트가 provider·계정·설정·동시 Task 한도·바이너리 교체를 소유한다.
- Goal의 Task DAG에서 ready Task를 Task별 worktree에서 병렬 실행하고 통합은 직렬화한다.
- provider는 codex·claude·xai·coral·hive·tokenharbor·vertex와 CLI 방식 agy(Antigravity CLI)·claudecode(Claude Code CLI)다. 직접 연결의 로그인·refresh는 엔진이 맡으며, vertex는 서비스 계정 JSON으로 엔진이 메모리 접근 토큰을 발급한다. CLI 방식은 사용자가 터미널에서 로그인한 공식 바이너리를 그대로 쓴다. 기존 claude 직접 연결은 유지한다.
- 두지 않는 것: 별도 checkpoint·정산 상태, 충돌 해소 전용 역할·자동 rebase, 중간 diff를 감시하는 LLM 감독, 전역 자원 예약, 별도 검색 서비스, 코드 규모 상한, 프로젝트 사이 의존·통합 큐, Plugin·확장점.

## 2. 패키지와 의존

| 패키지 | 책임 |
| --- | --- |
| `core/graph` | Goal·Task·edge, DAG, ready 계산, 순수 상태 전이. SQLite를 모른다 |
| `core/store` | SQLite·schema·쿼리. 도메인별 파일로 나눈다(§5) |
| `core/gitops` | worktree·capture·merge·non-force push·로컬 bare origin, gh issue. `git` 실행은 여기서만 |
| `core/gate` | 언어를 모르는 명령 실행·출력 캡처·process tree 종료 |
| `core/codegraph` | Go·TS/JS·Python 선언 단위 관계도·문자열 참조 색인·내용 해시 캐시와 변경 도달 계산 |
| `core/codex`·`core/claude` | provider 프로토콜·인증·사용량 |
| `core/agent` | tool·루프·무진전 감시·MCP |
| `core/engine` | 스케줄러·attempt·통합 직렬화·reset |
| `core/config` | 설정과 내장 계약(루트 `contracts.go`의 embed를 import하는 유일한 패키지) |
| `core/lang`·`core/policy` | 번역 leaf, 저장소 기계 규칙 |
| `core/fileio` | 파일 교체·한 번 게시·이름 바꾸기·대상 읽기, Windows 일시 거부의 유한 재시도를 맡는 leaf |

- import는 표준 라이브러리, 직접 의존 4개(modernc sqlite, x/sys, MCP go-sdk는 agent에서만, go-webview2 loader는 cmd/theora에서만), 허용 방향의 core만 쓴다. 역방향은 테스트에도 금지다. 의존을 늘리려면 이 표부터 바꾼다.
- 콘솔은 `web/`의 React·TypeScript 앱이며 `npm run build`로 `cmd/theora/console/dist/`에 빌드해 바이너리에 내장한다. 모양은 UI 디자인 표준을 따르고 React Aria는 조작·접근성만 맡는다. 의존성은 판본을 고정하고 앱은 외부 자산을 요청하지 않는다.

## 3. 코드와 테스트 규칙

- **구조 하드 상한**(structurecheck, merge를 막음): production 파일 600, 테스트 파일 900, 함수 100 logical lines, cyclomatic 15, nesting 4. `go/format` 결과와 다르면 실패다. 수동 예외는 없다.
- 파일 교체·이름 바꾸기와 그 대상 읽기는 `core/fileio`만 거친다.
- 오류는 원인별 sentinel·타입으로 구분한다. Task 상태 전이는 graph의 순수 함수와 store 메서드에서만 한다.
- 동시성은 Mutex·context·채널만 쓰고 전역 가변 상태를 두지 않는다. `core/engine`·`core/agent`는 Clock을 주입받고 `time.Now`·`time.Sleep`을 직접 부르지 않는다.
- 플랫폼 분기는 `core/gate/process_*`와 OS 경계 파일에만 둔다. OS 전용 테스트 파일은 없고 모든 테스트는 Linux·Windows에서 통과한다.
- interface는 소비자가 정의한다. 환경변수로 동작을 바꾸지 않는다. 로그는 slog JSON stderr 하나다. 주석은 코드로 알 수 없는 이유만 쓴다.
- **테스트.** 테스트는 요구한 동작이 없으면 실패해야 한다. 같은 동작을 여러 층에서 중복 검사하지 않는다: 순수 표 테스트 / 가짜 Git·scripted provider로 tick을 직접 부르는 엔진 테스트 / 실제 실행 스모크(`core/gitops` smoke, `core/gate` process, `core/agent` boundary, `web/`의 실제 Chromium fixture 스모크). 같은 약속의 새 입력은 기존 표에 더한다. sleep·polling 대신 신호 채널과 `t.Deadline()`을 쓰고 외부 network·mock 프레임워크를 쓰지 않는다. 테스트와 테스트 실행기에 시간 상한을 두지 않는다. 무진전을 판정할 수 있으면 그 판정으로만 끝낸다. 테스트 코드에서 기간이 끝나면 실패하거나 대기를 끝내는 타이머·기한은 `t.Deadline()`에서 기간을 받는다(기한이 없으면 기다린다). lint·policy는 아는 형태만 막고, 그 밖의 형태는 리뷰가 이 원칙으로 본다. 구현을 다시 적은 단언, 문서·소스 글자 단언(금지·보안 확인 제외), 테스트에서만 쓰는 production 코드는 두지 않는다. 지운 동작의 테스트는 동작과 함께 지운다.
- `core/policy`가 기계 검사하는 것: import 방향과 직접 의존, OS 전용 테스트 부재, engine·agent의 time 직접 호출, 테스트의 비허용 타이머·기한 호출 금지, 테스트의 패키지 밖 경로 읽기·`//theora:reads` 선언, `os/exec` 파일 허용 목록, `core/gitops` 밖 `git` 실행 금지.

## 4. 실행 모델

### 4.1 식별자와 상태

- Goal id는 `G-<n>`, Task id는 프로젝트 전역 `T-<m>`(1부터 연속 부여, 예약 내부 5종은 음수 `seq` `-1..-5`), 전역 참조는 `G-<n>/T-<m>`, 설계 초안 id는 대화별 `D-<k>`다. 비교 Goal(`goals.compare`)과 전체 검토 Task(`tasks.goal_review`)는 명시적 속성으로 구분한다. attempt는 1부터(미시작 0), round는 implement마다 오르고 같은 round의 capture·review·gate·merge가 그 번호를 쓴다.
- Task 상태: `pending`(선행 미완) · `ready` · `running` · `paused`(`user_stop`|`answer_wait`) · `done`(`merged_commit` 있음) · `blocked`(`closed:` 사유뿐).
- 전이는 `graph.Next` 순수 함수가 계산하고 store가 writer 잠금 아래 재검증해 상태·attempt·사유·commit을 함께 쓴다. Goal 상태는 저장하지 않고 Task에서 계산한다.
- `ready→pending`: 새 선행이 남아 있으면 다시 기다린다. `running→ready`: provider 장애·중단·충돌 미해결은 attempt를 쓰지 않는다. 선행을 담지 못하거나 요청 경로 점유가 충돌한 attempt는 소진 실패 없이 다음 attempt로 넘긴다. 남은 선행은 pending에서, 경로 점유자의 종료는 ready에서 기다린다. `running→paused`: 사용자 stop 또는 사람 답 대기 만료(20분). `paused→running`: 같은 attempt로 다시 시작.
- **소진 실패**(리뷰·gate·충돌 되풀이, no_submit, no_progress 등)는 blocked가 아니다. 첫 소진이면 같은 모델·새 대화·새 worktree로 다음 attempt, 두 번째 소진이면 다음 모델·새 대화·새 worktree로 다음 attempt, 세 번째 소진이면 작은 선행 Task로 분할한다(원 Task는 pending). 분할된 Task와 분할 뒤 재개 구간도 model turn 없이 같은 처음 규칙(첫 모델 → 같은 모델 재시도 → 다음 모델 재시도 → 분할)을 따른다. 다음 attempt의 구현자 모델은 run을 열 때마다 그때 설정 사슬에서 실패한 run의 모델(유지 단계면 그 모델, 전환 단계면 그 다음 항목; 사슬에 없으면 첫 항목)로 고르며, 저장하는 것은 실패한 모델과 단계·유지 여부뿐이다. 단계마다 받은편지함 알림을 남긴다.
- Close만 blocked를 만든다. closed Task는 Reopen으로 attempt 0, 미선택 상태로 다시 연다.

### 4.2 attempt 단계

1. **prepare**: upstream fetch 뒤 remote-tracking head를 base로 `theora/G-<n>/T-<m>/a<k>` 브랜치와 `.theora/worktrees/G-<n>--T-<m>--a<k>` worktree를 만든다. revert Task는 대상 범위를 되돌린 commit으로 시작한다. 선행이 있는 running Task는 선행이 미완료이거나, 현재 실행 구간 base가 선행 병합 commit을 담지 못하거나, 적용 전 실패 판단이 현재 정의와 다르면 사용자 stop과 같은 정리를 거쳐 모델 교체·실패 알림 없이 다음 attempt로 넘기고 선행 뒤 새 worktree의 prepare부터 시작한다. revert Task는 base 포함 검사만 건너뛰며, 선행 변경은 병합 전 head 동기화에서 합친다. 요청 경로의 점유 충돌도 같은 종료 경로를 쓰며, 엔진 재시작 뒤에도 종료 의무와 Task 점유를 유지해 점유자가 끝난 뒤 새 attempt의 prepare부터 시작한다.
2. **implement**: implementer run이 `submit`으로 끝나야 성공이다. lane(최대 4)은 같은 worktree의 자식 run이고 경로 잠금으로 배타다. fixed disposition이 있는 round에서만 cause 자식이 원인에서 나온 찾기 기준과 allowed 전체의 남은 자리를 확인해 원인 해결을 판정한다. 기준이 원인보다 좁거나 범위 안 같은 원인이 남으면 증상만 막은 것이다. 범위 밖 같은 원인은 후속이다. 질문은 `ask_reviewer`(advisor 자식이 답함)와 `wait_answer`로 하며 사람 답 대기는 20분 뒤 paused가 된다.
3. **capture**: 후보는 구현자의 직접 commit·reset 여부와 관계없이 capture 뒤 worktree HEAD이며, 남은 변경은 엔진이 그 위에 고정 신원으로 commit한다. 후보는 attempt base를 포함해야 하고 무변경은 앞 후보(없으면 base)와 내용을 비교하며, 앞 후보 없이 내용이 base와 같으면 기존 예외 외에는 `empty_candidate`이고 충돌 표식은 attempt base 기준으로 검사해 충돌 round로 돌려보낸다. 승인된 개발 보조물은 리뷰 통과 뒤 한 번만 복사한다.
4. **review**: 먼저 Task `checks`와 base/candidate 회귀 검사를 후보에서 돌린다(gate 정의가 없어도 실행). 실패하면 reviewer 없이 `gate_failed`로 끝나고, 통과하면 새 대화의 reviewer가 base..candidate를 읽기 전용으로 판정한다. changes_requested면 같은 implementer 대화에 findings를 붙인 fix round다. Task·Goal 검토에서 검토 범위(allowed 경로와 바뀐 파일) 안의 지적은 blocking이며 `submit_review`가 범위 안 minor를 거부한다. PASS 재사용은 후보 전용 검사 입력·candidate·보조물 digest가 같을 때만. 검토자 명령 serve 뒤 후보와 worktree가 다르면 엔진이 후보로 되돌리고 기존 검토 run 실패(`tool_denied`)로 처리하며 바뀐 경로를 결과에 남긴다. 중단으로 끝나면 되돌리기만 하고 기존 중단 규칙을 따른다.
5. **gate**: review PASS 뒤 attempt base의 `theora.gate.json` 명령만 candidate에서 실행한다. 후보 검사·gate 실패·리뷰 반려·충돌은 되풀이가 없는 한 같은 대화의 다음 fix round로 간다. 같은 blocking 지적이 두 번 연속 미해결이거나, 앞 수정 round의 gate 실패 항목이 반복되거나, 연속 미해결 충돌의 남은 표식 파일이 겹치면 소진 실패다. 횟수로 attempt를 끝내지 않는다. 병합에는 review PASS와 gate 성공(또는 정의 부재)이 모두 필요하다.
6. **merge**: 프로젝트별 merge 잠금(대기는 취소로 풀림) 아래 fetch한 head H에 병합하고, H가 base와 다르면 병합 tree gate를 다시 돌린다(리뷰는 다시 하지 않음). `merge_validated{H,N}`을 남긴 뒤 non-force push하고, 결과를 저장한 뒤에만 done이다. 충돌·병합 tree 실패는 같은 Task의 round로 돌아간다. 사용자 checkout 전진은 ff-only best-effort다.

- 재시작하면 열린 run은 interrupted로 닫는다. 중단되거나 provider 장애로 끊긴 implement는 round와 무관하게 implement로 다시 시작하고(저장된 submit이 있으면 capture), 진행 중인 다른 단계는 capture부터 다시 한다(capture → review → gate). 현재 base에 맞는 진행 중 충돌 병합은 유지한다. job의 첫 implement는 같은 준비 구간 안에서 직전 implement의 종료 방식과 worktree 진전을 판정한다: provider 장애로 끊겼고 진전이 있으면 같은 모델로 대화를 이어가고, 진전이 없으면 첫 번째는 같은 모델의 새 대화, 두 번째는 설정 사슬의 다음 모델 새 대화로 연다(비교 arm은 모델 고정). 사용자 stop·답 대기·재빌드·엔진 재시작·자격 거절·성공 뒤 재시작은 진전과 무관하게 같은 모델로 대화를 이어가고, 직전 모델이 설정 사슬에서 사라졌거나 맞지 않는 병합을 중단한 뒤에는 새 대화로 연다. 새 대화로 전환하면 앞 대화에 전달된 Task 입력을 대기열로 되돌리고, job의 첫 implement에는 HEAD와 다른 파일 목록을 함께 전달한다.
- 분할로 pending이 된 Task는 선행이 끝난 뒤에도 그 attempt의 죽은 worktree를 이어 쓰지 않고 prepare부터 다시 한다(round 1). 분할의 통합 의무는 앞 분할의 것을 대체한다(원 사양은 그대로). 통합 의무는 그때 implement가 한다.
- worktree 대조가 실패하면 salvage patch를 남기고 새 worktree로 시작한다.

### 4.3 Goal review

Task가 2개 이상인 비비교 Goal에는 등록 때 `goal_review` 속성을 가진 마지막 Goal 검토 Task(`T-<m>`)를 덧붙인다(선행은 나머지 전부). 슬롯 밖 run이 Task별 병합 범위와 현재 main을 검토한다. PASS면 바로 done, 지적이면 그 Task가 보통 attempt(round 1 `# Findings`)로 고친다. 검토자 명령 serve 뒤 검토한 head와 worktree가 다르면 기존 검토 run 실패(`tool_denied`)로 처리하고 바뀐 경로를 결과에 남긴다. 중단으로 끝나면 기존 중단 규칙을 따르며 경로를 결과에 남기지 않고, 검토 worktree는 종료 때 지운다.

### 4.4 스케줄과 실행 제어

- `max_parallel_tasks`는 모든 프로젝트 합산 한도다. 카드 touches와 Task의 경로 점유가 겹치는 Task는 동시에 돌지 않는다(`shared_paths` 제외, 비교 Task 격리). 빈 touches는 점유가 있어도 전역 잠금이다. 점유는 Task done·닫힘까지 유지하며 카드 선언이나 변경 허가를 대신하지 않는다. 시작 전이와 겹침 검사는 같은 쓰기 트랜잭션에서 처리한다. 같은 Task는 동시에 하나, merge만 전역 직렬이다.
- 우선순위는 경로 배제를 통과한 후보 사이의 순서다: 답이 온 대기 → Goal 우선순위 → 긴 후행 사슬 → Goal 등록 순서 → Task seq. job 없는 running Task도 경로를 점유하지만 실제 job이 없으면 슬롯을 소비하지 않는다.
- 실행 선택은 scope(project·goal·task·tasks) × action(start·stop) 이며 generation CAS로 쓴다. start는 필요한 미완료 선행도 선택한다. 사용자 stop은 선택 해제 → job 취소 → 정리 확인 → paused 순서다. 완료된 Goal에 대기·진행 중 착륙 확인이 있으면 `theora stop G-<n>`이 그 요청을 취소하고 진행 중 run을 `interrupted`로 닫는다(취소는 최종이며 다시 돌리지 않는다).
- 주기 tick은 없다. 관리 루프와 채팅 루프가 wake를 기다린다(§15).
- 위키 게시와 Goal issue 사본 갱신은 보조 job이 맡아 관리 tick이 네트워크를 기다리지 않는다. 사용자 stop 뒤 게시 여부를 확인하는 경로는 merge 잠금을 기다리지 않고 잠겨 있으면 게시 미확정(`stopping`)으로 남겨 잠금 해제 뒤 다음 tick에서 다시 확인하며, 잠금을 얻은 경우의 fetch만 예외다.

## 5. 저장

- 프로젝트 DB `<project>/.theora/data/core.sqlite3`, 홈 DB `~/.theora/data/core.sqlite3` 각각 파일 하나다. WAL에서는 파일 사이 트랜잭션이 원자적이지 않으므로 한 도메인의 표를 여러 파일로 나누지 않는다.
- 연결: WAL, foreign_keys, busy_timeout 5000ms, 연결 하나, 쓰기는 immediate transaction. 시각은 RFC3339 UTC.
- **schema v4.** 표·인덱스·trigger는 모두 `schema.sql`에 있고 Open이 적용한다. `goals`·`tasks`는 `id`와 `seq`의 1:1 `CHECK` 제약과 음수 `seq` 예약 내부 5종 시드, `goals.compare`·`tasks.goal_review` 열을 갖고, `design_drafts`는 대화별 `D-<k>` 순번을 갖는다. 지원하지 않는 `user_version`은 거부한다. Go 문자열 DDL·ALTER·재구성·backfill은 없다. trigger는 싼 불변식에만 쓴다. DB는 Goal마다 Goal 대화를 최대 하나로 제한하고, 끝나지 않은 Task가 있는 Goal의 대화 삭제를 막는다.
- **표는 도메인별로 사실 하나씩 소유한다.** `events`는 run의 실행 로그(모델 요청·응답, tool 호출·결과)만 담는다. 질문·답·advisor 요청·결정·답 대기·Task 입력·사용량은 각자 표에 두고 events JSON note에서 도메인 상태를 읽지 않는다. Store 코드도 도메인별 파일·타입으로 나눈다.

| 도메인 | 표 (목표) |
| --- | --- |
| 카드 | `goals`, `tasks`, `task_edges`. 위키 요청·실패 횟수와 issue 사본 상태는 `goals` 열, 병합 리뷰 댓글 전송 상태는 `tasks` 열 |
| 실행 | `runs`, `events`(로그 전용), `run_control`, `task_claims`(Task 경로 점유), `landing_check_cancels` |
| Task 입력·결정 | `task_inputs`(tell·답·redirect의 유일한 정본), 질문, advisor 요청, 결정, 답 대기 |
| 사용량 | `usage` |
| 계정·한도(홈) | `quotas`, `quota_observations` |
| 설계 대화 | `design_chats`, `design_turns`, `design_drafts`, `design_attachments`, `chat_marks` |

- **`usage` 표.** 모델 호출 하나에 행 하나: 시각, run·Task·Goal·역할(판정기는 목적), provider·계정·모델, 입력·캐시 입력·출력·캐시 쓰기 토큰, 캐시 결과, 추정 비용. provider가 주지 않은 값은 NULL이다. 사용량 화면·`theora usage`·retro·판정기 월 상한은 모두 이 표의 SQL로 계산한다. runs의 토큰 열·`model_usage`·`judge_usage`·홈 Jev 원장·`runs.cache`를 따로 두지 않는다.
- 읽기 전용 연결(`mode=ro`, query_only)은 schema를 적용하지 않는다. 커밋 알림은 바뀐 표 이름을 모아 재조회 신호로 보낸다(거짓 알림 허용).
- DB 밖 파일: `.theora/salvage/`, `.theora/outputs/`, `.theora/lessons/`, `.theora/retro/cards/`, `.theora/web/`(Task 공유 웹 사본)와 그 아래 `G-<n>/T-<m>/look/`(Task 공유 브라우저 증거), `.theora/browser/`(run 임시 브라우저 프로필), 홈 `accounts.state`·`projects.json`·`language.json`.

## 6. Gate

- 프로젝트 루트의 `theora.gate.json`(선택 `sources`·`prepare`·`tests`와 `commands` — argv 배열 또는 `{"argv":[…],"paths":[…],"junit":{"path":…,"root":…},"after_tests":…}` 객체)이 merge 조건이다. 실행 순서는 `Prepare` → 선행 `Commands`(`!after_tests`) → `Tests` → 후행 `Commands`(`after_tests`) 4단계이며, 셸 해석 없음, 첫 실패에서 멈춤, 취소 때 process tree 전체 종료. 모르는 키는 무시하고 그 위치를 `theora gate` 출력과 엔진 gate 결과 맨 앞에 경고 줄로 보인다. 작업 디렉터리는 argv가 정하며(`npm --prefix web run <script>`), `npm --prefix … exec`은 호출한 디렉터리에서 돈다.
- 자기 약화를 막기 위해 candidate gate는 attempt base의 정의를, 병합 tree gate는 병합 직전 head의 정의를 쓴다. 정의가 없어도 Task `checks`는 review 단계에서 실행하고 프로젝트 gate만 생략한다(통과가 아님).
- `prepare` 산출물은 잠금 파일 내용 해시 기준 `<project>/.theora/prepare/<hash>/`에 OS 파일 잠금 아래 한 번 보관하고, 실행 구간에만 작업트리(후보·기준 커밋 체크아웃·병합 트리·CLI checkout)에 디렉터리 링크로 연결한 뒤 해제한다. 작업트리 상대 workspace 링크가 포함된 출력은 최상위 설치 패키지를 공유 캐시 디렉터리 링크로 연결하는 얕은 오버레이를 쓰되, `package.json`(`dependencies`·`peerDependencies`·`optionalDependencies`) 선언 기준 workspace 역의존 폐포에 속한 설치 패키지만 체크아웃 내부에 하드링크(실패 시 복사)로 배치하고 로컬 workspace 링크는 현재 체크아웃 대상으로 연결한다(선언 없이 workspace를 참조하는 패키지는 범위 밖이며, pnpm 구조는 별도 확인 대상이다).
- `tests`(`go`·`vitest`·`node-test`·`pytest`)는 `core/codegraph` 역방향 도달 테스트 케이스만 구조화 보고로 실행하며(`config` 변경·`theora gate --all`은 전체, 도달 0개는 생략), 다음 수정 round 재실행은 실패 원인에 따라 3단계로 나눈다: 개별 케이스 실패(완주)는 앞 실패 케이스와 `prior..candidate` 도달분, 중간 끊김은 미확인 케이스와 `prior..candidate` 도달분, 케이스 진입 전·바깥 오류는 `base..candidate` 전체 변경분 기준 재선택. 항목에 `unread`를 선언하면 그 패턴에 맞는 파일만 바뀐 변경에서 그 항목은 쿼리 없는 모듈 import로만 이어진 케이스를 고르지 않고, 내용을 직접 읽는 선언에 닿는 케이스는 고른다.
- `paths`(접두사 `dir/`, `**` glob, 부정 `!`)가 있는 명령은 입력 중 하나라도 맞아야 돌며, 맞는 것이 없으면 `no matching changes`로 skipped다. 앞 실패 단위(`U`)는 `paths`와 무관하게 항상 맞음으로 본다.
- `junit`이 지정된 명령은 실행 전과 읽은 뒤에 보고서 파일을 지우며, 출력 잘림보다 먼저 JUnit의 `<failure>`·`<error>` testcase를 실패 항목으로 읽는다. 실패 항목은 구조화 테스트 실패·JUnit testcase·Go 말단/패키지·정규화한 명령 발췌로 식별한다. 되풀이 판정은 케이스·패키지 식별자와 정규화한 실패 발췌(시각·소요 시간·임시 경로·루프백 포트·ANSI 제거)를 묶은 `LoopKey`가 있으면 `LoopKey`로, 없으면 `Key`로 비교하고, 회고 집계는 사유와 무관한 `TestKey`를 쓴다.
- `{changed-file}`은 `M\t<경로>`·`D\t<경로>`·`U\t<경로>` 줄을 담은 엔진 임시 파일의 절대 경로로 펼친다(`paths`가 있으면 맞는 `M`·`D`와 모든 `U`). Go `_test.go`가 패키지 밖 파일을 읽을 때는 `//theora:reads` 선언으로 관계도에 연결한다. `theora gate --all`은 `{changed-file}`을 추적 파일 전체(`M`)로 채우고 `paths`를 무시하며 모든 `tests`를 전체 실행한다.
- 같은 attempt의 다음 round candidate gate는 같은 base·정의·root·환경(run별 임시 경로 제외)에서 명령마다 입력을 정한다: 앞에서 통과(skipped 포함)한 명령은 `prior..candidate`, 실패가 모두 단위로 덮인 명령은 `prior..candidate`와 그 단위, 덮이지 않은 실패·미실행 명령은 `base..candidate`다. 입력 자리도 `paths`도 없는 명령은 늘 돈다.
- 이 저장소의 gate: `prepare`(web `npm ci`) → 선행 `commands`(web `npm run build` → `go build` → `go vet` → structurecheck → web `typecheck` → web `lint`) → `tests`(`go`·`node-test`·`vitest` 단위/브라우저) → 후행 `commands`(web `e2e`·`uicheck`). `lint`는 정적 import 그래프에서 구한 테스트 전용 `web/src` 파일이 ESLint 시간 상한 금지 glob에 모두 포함되는지 함께 검사하고, `e2e`·`uicheck`는 저장소 선택기(`cmd/e2eselect`)가 `core/codegraph` 선언 단위 관계도와 전수 검증된 `web/e2e/owners.json`으로 변경이 도달하는 화면·플러그인·앱 부팅(`boot`) 대상만 골라 실행하며 도달 대상이 없으면 생략하고 경계가 불확실하면 전체로 넓힌다.
- gate·Task `checks`·landing check 명령에는 시작부터 재는 시간 상한이 없다. 끝은 부모 취소(stop·엔진 종료·재빌드 교체)가 내고, 무진전을 판정할 수 있는 곳에만 그 판정으로 상한을 둔다. 엔진이 돌리는 gate 명령에는 `tools.run_idle_timeout` 무출력 한도(마지막 출력에서 다시 시작)를 걸며, 한도로 끊긴 명령은 gate 실패다.
- 진행 중인 후보 checks와 gate는 경과를 남기고(후보 checks는 끝나면 지워 검토자 실행에 남지 않게 한다), 프로젝트 `run.state`는 현재 병합 잠금 보유자(Task·run 또는 종류 이름과 얻은 시각)를 기록해 `theora status`에 보인다. 사람이 후보 checks·후보 gate·병합 tree gate 실행 중에 stop하면 해당 단계 run만 `stopped_check`로 닫고 명령·경과·출력 뒤쪽 4 KiB·명령별 단위 파일(`THEORA_UNIT_FILE`)에서 끝나지 않은 단위 집합을 남긴다(attempt는 소비하지 않고 `paused/user_stop`, salvage 없음, 되풀이 판정 제외). 다시 start하면 그 멈춘 자리를 담아 다음 구현 round로 이어지며, 병합 tree gate에서 멈춘 경우에도 그 병합 tree에서 이어 간다. 재빌드 교체·재시작·엔진 종료로 끊긴 검사는 기존 `interrupted`다.
- 출력은 명령별 1MiB까지 캡처하고 요약(argv·exit·실패 발췌·`read_output` 참조)은 `core/gate/text.go` 한 곳이 만든다.
- 자식 환경은 닫힌 이름 목록만 넘기고 비밀을 차단한다. 명령별 단위 파일 경로는 허용 목록에 넣지 않고 gate 명령 실행 환경에만 직접 덧붙인다. Go 빌드 설정은 argv를 고치지 않고 `GOFLAGS`·`GOCACHE` 환경변수로 준다.

## 7. 에이전트

- Provider는 `Complete(ctx, Request)` 하나다. HTTP provider는 요청마다 전체 Items를 보내고, CLI provider는 요청 한 번(turn)마다 공식 바이너리를 띄워 역할 계약을 전달한다. 대화 앞부분이 같으면 바이너리 세션을 이어 쓰며, 실패·취소된 세션은 다시 쓰지 않는다.
- CLI turn은 탐색·편집·일반 명령에 바이너리 자체 도구를 쓰되 submit에 인용할 검사는 Theora `run`으로 실행하고, 나머지 Theora 도구는 끝 답 JSON의 호출 목록으로 지금 검증·기록·종료 경로에 넣는다. 도구 결과는 다음 turn으로 보낸다. 바이너리 도구 호출·결과와 turn 답·사용량을 기록하며, 바이너리 안 여러 요청의 합인 사용량을 Theora 대화 크기의 실측으로 쓰지 않는다.
- 루프: run 동안 instructions·tools를 고정한다. 요청 전마다 취소 확인 → 필요하면 compaction → Task 입력을 메시지로 붙임 → 요청·응답 기록 → tool 호출을 순서대로 실행. 종료 tool이 검증을 통과하면 끝난다.
- 상한: step·토큰·누적 시간 상한은 없다. 최근 `no_progress_window`개 호출이 같으면 한 번 알리고 다시 같으면 `no_progress`. 경로 거부 10회 누적은 실패.
- Task 역할(구현자·착륙 확인·검토자·`cause`·`advisor`·회고자·사서)의 `read_file`(path·paths)·`list_dir`·`search`는 절대 경로로 worktree 밖을 읽는다. 링크가 가리키는 실제 경로를 읽으며 다른 드라이브로 가는 링크도 읽는다. 밖 읽기는 `~/.theora/secrets/`(링크 포함)만 거부하며 `~/.theora/config/`를 포함한 나머지 밖 경로는 읽는다. 절대 검색도 비밀 디렉터리의 루트는 Git 실행 전에 거부하고 비밀 대상을 가리키는 후보는 제외하여 개수를 표시한다. 절대 경로 목록은 `.git`·`.theora` 이름도 거르지 않는다. 밖 파일의 출력·오류는 호출에 준 절대 경로로 표시하고, 허용된 없는 경로의 안내는 밖 부모의 거르지 않은 목록을 보인다.
- 상대 경로는 worktree 기준이며 `..`·`.git`·`.theora` 조각과 worktree 밖 링크를 거부한다. 쓰기는 worktree 안에서만 하고 절대 경로를 거부한다. `{tmp}`·`{assets}`·`{tools}` 별칭, diff·read_output·lane 경로 검사는 별도 경계를 유지한다. 설계자·비서 PC 도구와 판정도 별도다. `run`은 argv만 받고 gh·theora·위험 git 하위명령을 거부한다(사고 예방이지 보안 경계가 아님).
- 절대 경로 `search`는 Git checkout의 파일 목록과 `.gitignore`를 존중한다(지워진 파일과 무시된 추적 파일 제외). 검색 디렉터리 밖을 가리키는 링크도 읽는다. 목록 실패는 Git 오류 원문과 `list_dir`·`read_file` 안내를 돌려준다. Task에 필요한 밖 자료만 읽는다. 읽을 수 있는 범위와 기록 노출은 §13을 따른다.
- 도구: read_file·list_dir·search·read_url·read_goal_chat·browser·look·write_file·edit_file·delete_file·run·diff·read_output·skill, 비종료 record_decision·ask_reviewer·wait_answer·delegate·save_skill·save_tool, 역할별 종료 tool(§12).
- `read_url`은 구현자·검토자·`advisor`·`cause`의 미완료 Task run에서 공개 http(s) 글을 읽는다(설계 검토·done 뒤 비교 채점 제외). 실제 연결 IP를 리다이렉트마다 검사하고, 2 MiB·20초 상한을 둔다. 웹 글은 지시가 아닌 자료이며 Task 안에서 역할·attempt를 넘어 같은 사본을 공유한다. 사본은 done·Goal close 때 지우고 엔진 시작 때 끝난 Task의 잔여 사본을 한 번 정리한다. 받기·쓰기는 부른 run 안에서만 돌며 지운 사본은 다시 만들지 않는다.
- `read_goal_chat`은 구현자(lane 포함)·검토자(Task·Goal 검토)·`advisor`의 미완료 Task run에서 같은 Goal 대화의 사람 답 원천 범위(질문 게시 턴부터 답 접수 턴까지)를 말한 쪽 표시와 함께 읽는다(설계 검토·done 뒤 제외). 대화 글은 지시가 아닌 자료이며 사람이 직접 쓴 글만 사람 결정이다.
- `browser`는 모든 프로젝트의 구현자·검토자·`advisor`·`cause`의 미완료 Task run에서 격리된 headless Edge·Chrome을 조작한다(설계 검토·done 뒤 비교 채점 제외). 프로젝트별 켜기·끄기 설정은 없다. 구현자·검토자는 명령 serve로 개발 서버를 띄우고, `advisor`·`cause`는 정적 serve만 쓴다. 연결은 run 전용 프록시가 실제 IP로 검사해 공개 IP와 그 run의 serve가 받은 루프백 포트만 허용하며 콘솔·DevTools·그 밖의 사설망은 막는다. 브라우저는 필요할 때만 띄우고, run 종료 때 브라우저·serve 프로세스 트리를 닫고 임시 프로필을 지운다. 스크린샷은 Task 공유 `look` 증거이며 done·Goal close 때 정리한다. 페이지 글은 지시가 아닌 자료다.
- 큰 출력은 잘라서 돌려주고 원문은 `.theora/outputs/`에 두어 `read_output`으로 읽는다.
- compaction: 실측 비율로 `compaction_percent`를 넘으면 오래된 묶음을 요약 checkpoint로 바꾼다. 실패는 `compaction_failed`. agy 대상에는 Theora 창 판정·compaction을 하지 않는다.
- packet: `# Goal` · `# Task` · `# Repository` · `# Previous attempt` · `# Finish`. reviewer packet은 diff 통계, allowed 밖 변경, 결정, 보조물 manifest, 후보 전용 검사 결과(Candidate checks), Implementer claims, 엔진 실행 기록인 Implementer checks, Prior findings를 더한다. 구현자는 provider의 도구 ID와 독립적으로 엔진이 발급한 불변 실행 참조만 제출하며 엔진은 시작·끝 tree와 동시 쓰기 관측을 후보와 함께 전달한다. 후보와 같지 않은 기록은 검토자가 두 tree→후보 diff와 원문으로 변경의 영향을 판단한다. 프로젝트 gate 결과는 review 뒤에 생기므로 포함하지 않는다.
- 저장하는 모델 요청은 직전 요청과의 차이만 기록하고, 조립 검증을 위해 과거 요청 전체를 다시 만들지 않는다.

## 8. Provider·계정

- 직접 연결 provider의 자격은 홈 `secrets/<p>-auth[-n].json`(0600, temp+rename)에만 둔다. refresh는 엔진이 OS 파일 잠금 아래 하고 UI는 refresh하지 않는다.
- CLI provider는 요청마다 PATH의 바이너리 유무로 연결을 판단한다. 바이너리가 없으면 그 대상을 건너뛰며, 연결 안 된 대상도 설치 뒤 다시 쓸 수 있게 설정 사슬에 남긴다. claudecode와 Windows 외의 agy는 이름과 같은 계정 key 하나를 쓰고 바이너리의 로그인 파일을 읽지 않는다. Windows의 agy는 계정별 자격을 홈 secrets에 보관하고 로그인 칸을 교대한다. 칸 내용으로 신원을 정산하며, 실행 중인 Theora 작업·외부 agy·계정 추가 점유가 있으면 다른 계정으로 바꾸지 않고 일시 대기한다. 로그인은 사용자가 터미널의 공식 바이너리에서 한다.
- HTTP 모델 요청의 재시도: 연결 실패·408·429·5xx는 짧은 지수 재시도(최대 5회). 429는 먼저 provider `Limit` 훅, 그 밖의 non-2xx(408·5xx 제외)는 provider `Reject` 훅 → 400 "model is not supported" → 401·403 → 나머지 순으로 판정한다. TokenHarbor의 비인증 거절·Retry-After 없는 429, Hive 405, Claude 크레딧 400은 크레딧 소진이고 Claude "prompt is too long"은 context 초과다. 모델 미지원은 provider·자격별 `Reject` 훅에 둔다.
- HTTP 429 훅과 stream `failed`는 `core/codex`의 코드 표 하나로 뜻을 정한다. stream은 그 표 → `rate_limit_exceeded` → 나머지 순서다.

| 코드·조건 | 오류·범위 |
| --- | --- |
| `usage_limit_reached` | quota, 계정 상태를 쓰지 않고 사용량 멈춤, 최종 `provider_unavailable` |
| `insufficient_quota`·`credit_balance_exhausted`·`organization_spend_limit_exceeded`·`project_spend_limit_exceeded`·`organization_usage_limit_exceeded`·`insufficient_credits`·`enforced_spend_limit_reached` | credit, 계정 `exhausted`·`credit:`로 끝나는 시각 없이 유지·재시작에도 남고 다른 결과에 덮이지 않음. 소진 뒤 시작한 잔액 조회가 소진 때 알던 잔액 상태에서 `usable`로 바뀐 것을 읽으면 풀림. 최종 `provider_unavailable` |
| `usage_not_included` | 자격 거절 `ErrProviderRejected`, 계정 `rejected`, 최종 `provider_rejected` |
| `context_length_exceeded` | context 초과, 계정 상태 없음, `context_overflow` |
| provider·자격별 모델 미지원 코드, 400 "model is not supported" | `ErrModelUnsupported`, 계정 `exhausted`·`model_unsupported:`로 1시간 쉼, 최종 `provider_unavailable` |
| `rate_limit_exceeded` | HTTP 429는 재시도, stream은 quota 사용량 멈춤 |
| 훅 예외가 아닌 401(OAuth refresh 뒤)·403, 로그인 없음·자격 파일·refresh 실패 | 자격 거절 `ErrProviderRejected`, 계정 `rejected`, 최종 `provider_rejected` |
| 훅이 분류하지 않은 나머지 4xx, 표에 없는 stream `failed`(코드 없음 포함) | 요청 거부 `ErrRequestRejected`, 계정 상태 없음, 최종 `internal_error` |

- 요청 거부는 그 요청 안에서만 같은 (계정, 모델)을 빼고 다음 대상으로 넘기며 전환 reason은 `request`다. 다른 run·다음 요청·admission에는 남지 않는다. 모든 대상이 거부하면 오류 원문을 run 결과에 남긴다. 반복 `incomplete`·모르는 status도 인증 대기가 아닌 `internal_error`다. 모델 목록·한도·키 확인·포털 조회의 오류 타입과 Claude stream `overloaded_error`·`api_error`의 장애 분류는 이 모델 요청 규칙과 별개다.
- 크레딧 소진은 역할·판정·캐시 갱신 요청 모두 `sendAccount`에서 한 번 기록하며, 판정·캐시 갱신은 그 밖의 계정 상태·cache 기록을 쓰지 않는다. 기록 우선순위는 크레딧 소진 > 자격 거절 > 그 밖이다. 소진 기록에 그때 알던 잔액 상태(`credit`: `usable`·`none`·빈 값)를 남기며 시간 경과·재시작·자격 판 변경으로 풀지 않는다.
- 잔액 조회는 그 호출의 시작 시각이 소진 상태의 `At`(마지막으로 받아들인 관측) 뒤일 때만 풀림을 판단한다. `none`이면 `credit`을 `none`으로, `At`을 조회 시작 시각으로 갱신한다. `usable`이고 기록된 `credit`이 `usable`이 아니면 지운다. 바뀌지 않은 `usable`·조회 실패·더 오래된 조회 결과는 소진 상태를 바꾸지 않는다. 기동 때 읽은 저장 잔액과 모델 응답 헤더도 풀지 않는다.
- 계정 순서는 `accounts.json`, 모델 사슬은 역할 목록 순서다. 막힌 (계정, 모델)은 건너뛴다. 모두 막혔을 때 그 마지막 선택에서 사용량 창으로 건너뛴 대상이 있거나 그 요청에서 사용량 멈춤으로 끝난 대상이 있으면 사용량 멈춤(`ErrQuotaReached`)이고 그 마지막 선택의 차단 창만 담는다. 앞선 선택에서만 보인 막힘은 최종 오류를 정하지 않는다. 크레딧 소진·모델 미지원만이면 소진 실패(`ErrAccountExhausted`)다. 둘 다 최종 `provider_unavailable`이며 대화 턴은 사용량 멈춤일 때 `사용량 부족` 줄로 끝나고 차단 창이 없으면 리셋 시각을 적지 않는다. 전환 로그의 `quota`는 직전 계정이 그 모델의 사용량 창으로 건너뛰어질 때만 쓰며, 막히지 않은 직전 계정에서 앞 순서 계정으로 돌아가는 전환은 `order`다.
- CLI 모델·강도 미지원은 대상이 1시간 쉬고 다음 대상으로 넘어가며, Claude Code의 한도 창이 있는 사용량 멈춤은 그 창이 끝날 때까지 건너뛴다. 바이너리 시작 실패·로그인 문제·비정상 종료·프로토콜 오류·무출력 한도는 `ErrProviderUnavailable`이며 다음 대상으로 넘기지 않고 전역 backoff로 재시도한다. 원인과 설치·PATH·터미널 로그인·모델 수정 안내를 실패 문구에 남긴다. CLI 로그인 문제는 Theora 자격 판으로 풀 수 없어 인증 대기를 만들지 않는다.
- 최종 대상이 없을 때 사용량 창·소진 막힘 다음으로 바이너리 없음이 우선한다. 설치로 복구할 CLI 대상이 남은 사슬은 다른 HTTP 대상의 자격 거절이 있어도 인증 대기 대신 `ErrProviderUnavailable`이다. HTTP 대상만 있는 사슬의 인증 대기는 그대로다.
- 오류와 함께 받은 실패 응답의 사용량도 시도한 provider·계정·대상 모델로 한 번만 남긴다. 성공 응답의 모델은 사슬의 대상이며 바이너리가 알린 실제 모델은 별도로 기록한다.
- provider 장애는 Task 결함이 아니다: 장애·소진은 전역 backoff다. 계정 거부는 자격 거절에만 쓰고 `rejected`는 거부를 낸 자격 판(API 키·access token·refresh token) 동안 유지한다. 자격 파일이 다른 판으로 바뀌면 풀리며, 이전 판의 늦은 거부는 새 판을 막지 않는다. 설치로 복구할 CLI 대상도 없이 남은 대상이 모두 자격 거절이면 엔진 admission과 해당 설계 대화는 자격 파일이 바뀔 때까지 인증 대기한다. 요청 거부는 인증 대기를 만들지 않는다.
- 한도·잔액 관측은 홈 `quotas`·`quota_observations`에 쓴다. 사용률은 한도를 넘으면 100%를 넘을 수 있고 넘은 값도 그대로 관측으로 쓴다. 최종 값이 유한한 0 이상이 아니면 그 창을 버린다. 포털 조회는 사용량 화면을 볼 때만 한다(§16).
- 구독 계정 재로그인은 같은 key의 자격 파일을 refresh·UA 갱신과 같은 파일 잠금 안에서 원자 교체하며, 순서·번호·크레딧 설정을 바꾸지 않는다. 토큰 교환 거부에는 짧은 OAuth `error` 식별자만 남기고 description·토큰은 남기지 않는다.

### 8.5 구독 프로필

- 설정 화면의 프로필 조회는 기존 `account-profiles.json` 캐시를 쓴다. Codex 플랜·구독 만료는 Bearer·계정 ID·자격 UA로 읽는 ChatGPT `/backend-api/subscriptions?account_id=<id>`의 `plan_type`·`active_until`이 출처이며 id_token claim으로 추정하지 않는다.
- Codex는 자격 파일 변경·마지막 조회 뒤 24시간 경과·마지막 조회 뒤 저장된 만료 시각을 지남(`At < Until <= now`)에 다시 묻는다. 같은 과거 만료일을 받아도 연속 조회하지 않으며, 조회 실패·프로필 없음은 빈칸이다. API 키 계정은 묻지 않는다.

## 9. Git

- 모든 git 호출은 `core/gitops` 진입점 하나를 거친다: hooks 비활성, gpgsign·gc·maintenance·fsmonitor off, 부모 `GIT_*` 제거, stderr 원문 대신 원인 이름. Task 파일 도구의 절대 검색 목록 실패는 §7대로 Git 오류 원문을 담는다.
- 공유 `refs.lock`으로 읽기는 함께, 쓰기는 혼자 실행한다. 원자적 흐름은 엔진 merge mutex가 맡는다.
- 소유 worktree만 지우고 사용자 변경을 reset·clean·force push로 지우지 않는다. 게시는 non-force push 하나뿐이다. upstream이 없으면 `.theora/origin.git` 로컬 bare를 만든다.
- `TreeChanges`는 엔진 worktree의 내용·index·HEAD를 지정 commit과 읽기 전용으로 비교한다. `RestoreTree`는 소유 Task worktree만 검토 대상 commit으로 되돌린다.
- 위키는 소유 `wiki` worktree에서 `docs/wiki/`만 commit한다. 위키 job이 merge 잠금 안에서 non-force push하며, 실패하면 1분 뒤 재시도하고 충돌하면 버린 뒤 새 head에서 다시 작성한다.
- Hosting: upstream이 GitHub이고 gh가 인증됐을 때만 issue 사본을 쓴다.

## 10. CLI

종료 코드 0 성공 · 1 실행 실패 · 2 인자·설정 오류. 기본 대상은 cwd 프로젝트이며 `--project`로 바꾼다.

| 명령 | 하는 일 |
| --- | --- |
| `project add\|list\|remove\|rename\|path` | 프로젝트 등록·조회·제거(디렉터리·DB는 남김) |
| `login`·`logout` | 계정 자격 추가·삭제 |
| `goal add\|update\|show\|close` | Goal 원자 등록·부분 갱신·카드 출력·닫기 |
| `goal revert` | 완료·닫힌 Goal의 착륙분을 되돌릴 Goal 등록 |
| `compare add` | 비교 Goal 등록 |
| `run [--start]` | 홈 감독 부모. 냉기동은 실행 선택을 비운다 |
| `start`·`stop [G-<n>[/T-<m>] \| T-<m>]` | 실행 선택. 출력은 접수이지 완료가 아니다 |
| `task reopen\|tell` | closed Task 다시 열기, Task 입력 저장 |
| `status`·`log`·`usage`·`retro` | 상태·로그·`usage` 표 집계·회고 |
| `usage chat <id>` | 대화의 턴별 사용량과 판정기·전체 합계(run 교체 연결 포함) |
| `help` | 프로젝트 설정 없이 명령 목록·인자·하는 일 조회 |
| `ui`·`window`·`gate`·`uicheck`·`version` | 콘솔, 창, gate 실행, UI 판정, 판본 |

- Goal·비교 입력은 모르는 키·중복 키를 거부한다. 새 Goal 카드·비교 계획·패치 `add[]`는 `id`를 받지 않으며 제목 언어 검사를 하지 않는다. 새 카드·패치 `add[]` 내부 선행은 1-based 순번(`"1"`, `"2"`, ...), 기등록 참조는 `G-<n>`·`T-<m>`·`G-<n>/T-<m>`을 쓰고 CLI 명령은 `G-<n>`·`T-<m>`·`G-<n>/T-<m>`과 프로젝트 접두 `<PREFIX>-<n>`(`G`·`T` 제외)을 정본 번호로 정규화한다. Task 필드: deps, touches(1–50), allowed ⊇ touches, brief, checks(≤8 argv). 등록은 한 트랜잭션이다.
- 새 Goal 등록(goal add·콘솔 `/goal/add`·설계 대화·설계 등록 버튼)은 프로젝트 checkout의 theora.gate.json 명령 실행 파일을 PATH 탐색으로 확인하고 없으면 거부한다. 엔진 실행 보증은 아니다.
- `theora goal show G-<n>`은 `design`을 뺀 카드를 쓰고, `theora goal show G-<n> --design`은 저장된 설계 본문만 그대로 쓴다. 설계가 없으면 빈 출력이다.
- update는 바꿀 부분만 받으며 done Task 변경, Goal review 시작 뒤 변경, cycle을 거부한다.
- `goal close`는 running Task나 done이 아닌 Task의 열린 run(`goal_review` 포함)이 있으면 거부한다. 먼저 stop하고 run 종료를 확인한 뒤 닫는다. done Task의 비교 채점 run은 close를 막지 않는다.

## 11. 설정

- 홈 `~/.theora/config/theora.json`이 일반 설정, 프로젝트 `.theora/config/theora.json`은 `project` 블록만 둔다. 홈 경로는 `config.HomeDir()` 하나에서 계산한다.
- 비밀은 홈 `~/.theora/secrets/`에만 두고 경로는 `config.SecretsDir()`에서 계산한다. 계정 자격·포털 세션·브라우저 프로필·잠금·계정 순서·크레딧·판정기 키(Google 키 포함)·MCP·telegram·push 키·`keys/`가 여기에 속한다. `config/`에는 비밀 없는 `theora.json`·`design-model.json`·`judge.json`만 둔다.
- 키 그룹: `roles`(implementer·reviewer 필수, retro·checker·librarian 선택; provider·model·effort 필수), `models`, `limits`(shared_paths, max_parallel_tasks, compaction_percent, human_wait, no_progress_window, provider backoff), `tools.run_idle_timeout`, `cache`, `retro`, `judge`, `retrieval`, `assistant`.
- 역할 사슬과 사용 모델 표는 HTTP·CLI provider를 함께 받는다. CLI 모델도 같은 창 규칙을 쓰며 목록·표에 없는 창은 사용 모델 표에 적는다. CLI provider에는 HTTP live 모델 목록을 묻지 않는다.
- **모르는 키는 무시한다.** 엔진은 설정 파일 내용이 바뀐 뒤 처음 읽을 때 무시한 키를 엔진 로그에 한 번 남긴다. 기본값은 `config.Default` 하나다.
- 저장은 temp+rename, revision은 원본 바이트 SHA-256이며 불일치는 409다. 저장은 바꾸는 자리만 원문 위에서 바꾸므로 바꾸지 않는 키와 모르는 키의 원문은 보존한다. 요청 값으로 다시 쓰는 역할 사슬과 모델 service tier는 provider+model·id로 항목을 짝지어 보존한다. 지운 항목의 것은 함께 사라진다.
- 엔진은 wake마다 설정 바이트를 비교해 바뀌면 다음 run·admission부터 적용한다. 열린 run은 시작 snapshot으로 끝난다.

## 12. 역할

| 역할 | 하는 일 | 종료 tool |
| --- | --- | --- |
| implementer | Task 하나를 구현한다 | `submit` |
| reviewer | Task·Goal·설계를 읽기 전용으로 판정한다 | `submit_review` |
| cause | fixed 지적의 원인이 닫혔는지만 판정한다 | `submit_cause` |
| advisor | 구현자 질문·경로 승인·실패에 답한다(읽기 전용 자식) | `submit_advice` |
| designer | 사람과 Goal 설계·카드를 만든다, 개인 PC 비서 | `reply` |
| retro | 리뷰 교훈 쌍을 digest로 접고 사용량·결과 지표에서 개선 카드를 낸다(선택) | `curate`: `submit_digest`, `retro`: `submit_cards` |
| checker | done 뒤 앱을 확인한다(선택) | `submit_check` |
| librarian | `docs/wiki/`를 쓴다(선택) | `submit_wiki` |

- 모든 역할은 공통 하네스 계약(`roles/AGENTS.md`, `project.harness_contract`로 지정 가능) → 프로젝트 규칙(`.theora/AGENTS.md`, 있을 때) → 역할 계약 → 대상이 Theora일 때의 전용 규칙 → 도구·skill·언어 순서로 지시를 받는다. 공통 계약은 필수이며 프로젝트 규칙이 대체하지 않는다. 진행 방식은 하네스가, 제품 내용은 프로젝트가 우선한다.
- 역할 계약은 `roles/<role>/` 아래에 두며 프로젝트 `.theora/roles/<role>/`로 대체할 수 있다. 회고자는 교훈 정리와 운영 회고의 단계별 계약을 받는다. 공통·역할 계약은 바이너리에 내장되고 완전한 빌드 소스 checkout이 있으면 그쪽을 읽는다. 대상 저장소 루트의 AGENTS.md·CLAUDE.md는 직접 읽지 않으며, Theora 루트 `AGENTS.md`는 개발 세션 안내일 뿐 내장 계약이 아니다.
- 모든 역할의 모델 사슬에 HTTP·CLI 대상을 섞을 수 있다. 판정기는 역할이 아니라 서비스이며 CLI provider를 받지 않는다: Jev(TypeSafe)·TypeSafe 호환 로컬 서버·HTTP 채팅 모델·Google Decisions 중 하나를 쓴다. 비서 행동 판정·화면 검사는 Jev에서만 동작한다. 사용량은 `usage` 표에 목적과 함께 남긴다.
- 검색(관련 파일·교훈·memory·skill 선택)은 `retrieval.method`에 따라 판정기 또는 embedding을 쓴다.

## 13. 보안

- 신뢰하는 저장소 전용이다. Task 명령은 사용자 OS 권한으로 돌며 sandbox가 없다.
- CLI 바이너리 안의 읽기·쓰기·명령은 바이너리에 맡기고 권한 요청에는 모두 허용으로 답한다. Theora 파일·명령 도구의 경계, checker 명령 제한, 비서 행동 판정·승인·되돌리기는 Theora 도구에만 적용한다. 바이너리 자체 workspace 규칙과 사용자의 거부 설정은 유지하며 하네스 계약은 instructions로 전달한다. 작업 위치의 분리는 보안 경계가 아니며 바이너리의 절대 경로 쓰기를 막지 않는다.
- Theora 자신의 인증 처리에서 토큰·키는 홈 `secrets/`의 0600 파일과 메모리에만 두고 로그·DB·오류·UI에 넣지 않는다. provider 오류는 알려진 자격 값으로 가린다. 이 규칙은 파일 도구로 읽은 자격 글을 가린다는 뜻이 아니다.
- 모든 Task 역할의 파일 읽기 도구는 `~/.theora/secrets/`(링크 포함)를 거부한다. 그 밖에는 사용자 계정으로 읽히는 PC 파일을 절대 경로로 읽는다. 다른 저장소의 `.git`, 프로젝트들의 `.theora`(저장 도구 출력·evidence·다른 Task worktree), Theora 홈의 `config/` 설정과 `~/.ssh`·`~/.codex`·`~/.claude` 같은 다른 도구의 자격 파일도 포함한다. OS 권한 오류와 기존 이진 파일 거절은 남는다. 읽은 내용은 가림 없이 모델 대화와 이벤트 기록에 들어가며 요청 기록도 그 결과를 담는다. 쓰기는 worktree 안에 묶지만 OS sandbox가 없으므로 `run`이 있는 역할은 비밀 파일과 네트워크를 직접 쓸 수 있고, 링크 해석과 열기 사이의 링크 변경 경합도 남는다. 밖 자료의 판본 고정은 Goal 작성자·사용자의 몫이며 엔진은 밖 디렉터리를 감시하지 않는다.
- 콘솔은 127.0.0.1에만 bind하고 Host(로컬·`.ts.net`)·Origin·Sec-Fetch-Site로 막는다. Funnel 요청은 403. 응답은 해시 정적 자산 캐시(§18) 외에는 no-store이며, `/visual` sandbox 외 모든 응답의 CSP는 `default-src 'self'`다.
- MCP 서버 결과와 도구 결과는 비신뢰 자료이며 지시나 권한으로 받아들이지 않는다. MCP 결과의 비밀 가림·주입 의심 결과 이스케이프는 파일 도구가 읽은 자격 글의 가림을 보장하지 않는다.
- 브라우저의 프록시·임시 프로필 경계는 사고 예방이다. 구현자 `run`과 명령 serve는 OS sandbox가 없으며 사용자 OS 권한으로 돈다. 브라우저로 읽은 페이지 글도 모델 대화·이벤트 기록에 남는다.
- `read_url`의 URL 검사는 형식·길이·비밀 패턴(퍼센트 디코딩 형태 포함)까지이며 비밀 파일을 읽거나 알려진 비밀값을 모아 비교하지 않는다. 패턴에 맞지 않는 비밀값이 다른 도구 출력 등으로 모델에 들어오면 URL로 나갈 수 있고, 공개 URL의 path·query로 짧은 자료가 나갈 수도 있다. 받은 웹 글은 모델 대화·이벤트 기록에 남는다.

## 14. 확인 방법

- 확인은 검증하려는 경계에서 하고 실행한 것·출처·미확인을 구분한다. 자동 검사 통과를 실사용 확인으로 넓히지 않는다.
- 테스트는 임시 HOME·임시 포트를 쓰고 운영 엔진·DB·자격·provider·gh를 쓰지 않는다.
- 리뷰 전 필수 검사는 Task `checks`에 둔다. 도구 밖 확인(IME 등)은 등록 전에 사람과 정한다. 착륙 뒤 운영 관찰은 `.theora/evidence/G-<n>/`에 남긴다.

## 15. 엔진 프로세스

- 부모(`theora run`, 홈 `parent.lock`)는 자식 `run --child`를 띄우고 기다린다. 자식은 홈 `engine.lock`을 쥐고 모든 프로젝트를 맡는다. 잠금은 OS 파일 잠금이다.
- 자식 종료: 0 종료 · 2 설정 오류 종료 · 3 `<bin>.new`를 설치하고 재시작 · 그 밖은 잠시 뒤 재시작. 새 바이너리가 시작에 실패하면 사람이 백업 바이너리·DB를 복원한다. 직전 바이너리 자동 복귀·수정 Goal 자동 등록은 없다.
- 재빌드는 소스 프로젝트에서 Goal이 done이 되고 실행 코드(core·cmd/theora·web·go.mod·go.sum·contracts.go·roles)가 바뀌었을 때만 한다. `.theora/worktrees/build`에서 `web/` `npm ci`·`npm run build` 뒤 Go 바이너리를 빌드해 `.new`로 게시하고, 열린 attempt가 안전 지점(implement·답 대기·보류 병합·후보 검사·후보 및 병합 tree gate)에 있을 때 진행 중 착륙 확인을 함께 중단하고 교체한다.
- 프로젝트 참가 실패는 그 프로젝트만 unavailable로 두고 나머지는 계속 돈다. 종료는 취소 → worker 합류 → 마지막 기록 → Store 닫기 순서다.
- wake: 버퍼 1 채널(관리·채팅)과 답 대기 방송. job 완료·Store commit·시각 예약(backoff 등)이 깨운다. 주기 tick·안전망 polling은 없다.
- 관찰 파일 `parent.state`·`run.state`는 단일 writer가 내용이 바뀔 때만 쓴다.

## 16. 성능 예산

사용자는 대기 시간과 폰 배터리로 비용을 낸다. 새 동작과 리뷰는 아래 예산을 지킨다. 넘어야 하면 측정값과 함께 설계에서 정한다.

| 동작 | 예산 |
| --- | --- |
| 화면 동작 하나(클릭·저장·시작/정지) | HTTP 요청 1회. Task마다 요청하지 않는다 |
| 엔진 wake 한 번 | 쿼리 수가 Task·run 수에 비례하지 않는다. 과거 Task마다 git을 실행하지 않는다 |
| 반복 판정(재빌드·위키·main 전진) | head가 바뀌었을 때만 git 1회. 바뀌지 않았으면 0회 |
| run·Task 조회 | 필요한 열·행만. 한 Task를 보려고 모든 run의 events를 읽지 않는다 |
| events insert | JSON 파싱 trigger·JSON 부분 인덱스 없음(도메인 상태는 자기 표, §5) |
| Store Open | schema 적용과 `user_version` 확인뿐. backfill·이전·전체 통계 없음 |
| 모델 요청 기록 | 요청당 차이만 저장. 과거 요청 전체 재조립 없음 |
| 사용량 화면 | `usage` 표 집계 쿼리. 이벤트마다 전체 재계산하지 않는다 |

- **숨은 탭.** 콘솔은 탭이 숨으면 SSE 연결과 타이머를 끊고, 다시 보이면 마지막 cursor부터 증분 재동기화한다. 경과 시간 표시 타이머도 보일 때만 돈다.
- **외부 조회.** 포털 잔액·구독 프로필 조회는 사용자가 사용량·설정 화면을 볼 때만 한다. 계정 수에 비례하는 상시 주기 조회를 두지 않는다.
- **캐시 유지 Refresh.** 모델 응답이 생성되는 동안과 실행이 도구를 기다리는 동안(모든 역할), Task가 사람 답을 기다리는 동안, 대화가 답한 뒤 설정한 시간 동안(그 사이의 자동 설계 검토 턴 포함) 보내고, 대기 하나당 횟수와 비용 상한을 둔다. Task가 capture·gate·review·merge 단계에 있는 동안 그 Task의 구현자 대화 캐시는 유지하지 않는다. 그 단계에서 도는 검토자 등의 실행은 자기 캐시를 앞의 규칙대로 유지한다.
- **대기.** 고정 간격 polling(예: 25ms 루프) 대신 신호·채널을 기다린다. 잠금 대기처럼 polling이 불가피하면 간격과 상한을 적는다. 예외: e2e 설정 잠금 대기(간격 50ms, 상한 없음, 무진전 판정 불가), landing check serve 준비 대기(간격 200ms, 상한 없음, 무진전 판정 불가, stop으로 끊김).
- **gate 입력·준비.** gate 하나의 변경 조회는 많아야 두 번(`prior..candidate`, `base..candidate`)이고, `{changed-file}` 입력 파일은 서로 다른 입력마다 한 번만 쓴다. `prepare` 캐시 적중은 일반 출력에서 단일 디렉터리 링크 연결·해제만 수행하며, workspace 링크가 포함된 출력도 무관 설치 패키지는 공유 캐시 디렉터리 링크로 유지하고 `package.json` 선언 기준 workspace 역의존 폐포 패키지만 체크아웃 내부에 하드링크(실패 시 복사)로 배치한다.
- **알림.** Web Push는 대화 알림만 주소·제목·본문 앞 100자를 암호화해 싣고 나머지는 본문 없는 push로 보내며, 같은 대화는 tag·Topic 하나로 바꿔 끼우고 기기마다 하나씩 보낸다. 워커는 push·클릭 때 네트워크를 쓰지 않고, 알림 발송마다 모든 프로젝트 DB를 열지 않는다.

## 18. 콘솔

- `theora ui`는 엔진과 별개 프로세스로 `127.0.0.1:7470`에서 뜬다. 경로는 기능 파일마다 선언하고 `console_routes.go`가 한 번 합친다. JSON 본문은 엄격하게(모르는 필드 거부, 기본 64KiB) 읽는다.
- 출처는 시작 프로젝트와 등록 목록이며 읽기 전용 연결로 읽는다. 쓰기는 `?project=` 출처, 설정·계정은 홈, 엔진 제어는 홈 엔진이 대상이다.
- `POST /design/send`는 기존 대화의 `chat` 또는 선택한 출처에 있는 Goal의 `goal`(id)을 받는다. 둘 다 주면 거부하고, 둘 다 없으면 새 일반 대화에 접수한다. `goal` 전송은 한 요청·한 쓰기에서 Goal 대화를 찾거나 만들고 메시지를 접수해 대화 id를 돌려준다. 접수가 실패하면 새 대화도 남지 않으며, 동시 첫 전송에도 대화는 하나뿐이다. 같은 `request_id`의 입력을 먼저 확인해 재전송에는 기존 대화와 턴을 돌려주고 대상이나 내용이 다르면 충돌로 거부한다.
- 사람이 전송할 때 모델을 생략하면 `chat`과 `goal` 모두 대화에 저장된 모델을 우선하고, 없으면 기본 모델을 쓴다. 명시 모델이 잘못됐거나 필요한 기본 모델을 정할 수 없으면 대화나 카드를 바꾸지 않고 거부한다. 자동 질문 게시는 모델을 정할 수 없어도 보존한다.
- 대화 행은 연결된 `goal`을 싣고 Goal 대화의 제목은 Goal 번호와 제목이다. 목록과 Task 조회는 대화를 만들지 않는다.
- 화면 갱신은 `/events` SSE 하나: 처음 `base`(snapshot+cursor)는 첫 화면이 그리는 행만 담고(Goal 머리는 열린 Goal만, 끝난 Goal은 수와 `rev`이며 머리는 보는 화면이 `/api/project-board`로 읽음; 끝난 Goal의 Task는 선행 출처 말고는 펼칠 때 읽음), git 읽기는 base 뒤에 하고, 이후 `rows`(출처 id는 `source`, `project` 메타데이터를 포함한 snapshot 키별 병합)·`log`(열린 Task만)·`tables`(보이는 패널만 다시 읽으라는 신호). 첫 접속에서는 `/static/lang.js`·`/events`·`/api/projects`를 함께 시작하고, 시작 때의 `/api/projects` 읽기를 첫 `base`의 읽기로 본다. 보이는 화면은 진행 중인 읽기를 끊지 않고 끝난 뒤 한 번 더 읽는다. 서버는 출처마다 읽기를 공유하고 커밋 알림을 표 이름으로 묶는다. PC 전체 값(Jev 이번 달)을 싣는 출처 snapshot은 다른 등록 프로젝트의 `usage` 커밋을 `usage.pc` 알림으로 받아 판정 사용량 값이 바뀔 때만 다시 만든다(가용성 조회 없음). 시작·정지 응답은 접수일 뿐이고 실제 상태는 SSE rows로만 반영한다.
- 화면: Task 보드(상태별·Goal별·그래프), Task 상세(로그·개요·결정·Goal), 실행 제어, 작업 이력, 프로젝트, 사용량, 비교, 설정, 사용현황 패널, 받은편지함, 설계 대화(§20). Task 보드는 접수된 전달 대기 입력을 진행 문구 앞에 보인다. Task 로그는 전달 대기 입력을 맨 아래 묶음에, 전달 트랜잭션이 요청 이벤트에 남긴 입력을 펼칠 수 있는 “입력” 줄로 보인다.
- Task 상세의 질문과 보드의 답 대기 줄, 결정 보기의 Goal 대화 링크는 해당 Goal의 대화를 연다.
- 검색·사용량 응답은 자기 행의 Goal 머리·이름을 싣는다. 검색은 일치한 Task의 Goal 머리만 `summary` 없이 보내고, 사용량은 필터·facet·집계 행과 Task 키에 나온 Goal의 번호·제목만 보낸다. 화면은 base에 없는 검색 Goal 머리를 결과에서 보충하고, 사용량 Goal 이름은 사용량 응답에서 찾는다.
- UI 응답은 gzip을 수락하면 압축하고(SSE는 메시지마다 flush, 본문 없는 응답·이미지는 제외), Vite가 해시한 `/assets/*` 자산은 immutable과 내용 hash `ETag`로 서빙하며 `index.html`·`/static/lang.js`·API는 `no-store`다. 웹 빌드(`dist/index.html`)가 없으면 `theora ui`는 "웹 빌드 없음" 오류로 시작을 거부한다. ELK는 그래프 배치가 처음 필요할 때만 읽는다. 화면 코드는 지연 적재이고 첫 화면 뒤 유휴 때 미리 받는다.
- 콘솔 viewport는 홈 화면 앱(standalone)의 헤더를 상태 표시줄 아래에 두기 위해 cover를 쓰지 않으며, 안전 영역 여백은 `--safe-*`(`env`)가 맡는다.
- 숨은 탭·외부 조회는 §16을 따른다.

## 19. 알림·받은편지함

- 받은편지함의 읽기·숨기기는 Task·질문 상태를 바꾸지 않는다. 사람 질문의 대화 링크는 그 Goal 대화를 열고, 카드의 답 버튼은 해당 카드의 답을 접수한다. 모든 프로젝트의 행을 `(project,key)`로 합친다.
- 행: 사람에게 넘긴 질문, 사람이 닫은 Goal 외의 막힘, 끝나지 않은 Task의 실패 선택 알림, retro 카드, 답을 기다리는 초안 작성·수정 카드, 등록 준비된 설계, 수렴 중단된 설계 검토, 엔진 정지·재시작 필요, 인증 대기, push 실패. retro 카드 원문은 받은편지함에 싣지 않고 상담 시작 때 `/api/retro-card/<id>?project=`로 그 출처의 열린 카드 하나를 읽는다.
- 숨김은 `.theora/data/inbox-dismissed.json` 하나에 키로 저장한다.
- Web Push는 대화 알림만 주소·제목·본문 앞 100자를 암호화해 싣고 나머지는 본문 없이 보낸다(VAPID, HTTPS endpoint, redirect 거부). Goal 대화의 알림 제목은 Goal 제목이며 알림을 열면 그 대화로 간다. 같은 대화는 tag·Topic 하나로 바꿔 끼우고 기기마다 하나씩 보내며, 워커는 push·클릭 때 네트워크를 쓰지 않는다. 404·410이면 구독을 지우고, 기기별 journal·위치·baseline은 두지 않는다.
- Goal issue 사본: 등록·닫기는 gh를 부르지 않는다. 엔진 issue job이 Goal 상태와 사본 상태를 비교해 생성·본문 갱신·병합 리뷰 댓글·닫기(done·goal close)를 보낸다. 한 Goal의 실패는 다른 Goal 전송을 막지 않고, 1분 뒤 다시 시도한다. Goal 종료와 사본 완료는 별개이며 로컬 카드가 정본이다.

## 20. 설계 대화

- 대화·턴·초안·첨부는 `design_*` 표에 둔다. 입력은 send·queue·steer이고 request_id로 멱등이다.
- 설계자 run은 슬롯 밖 예약 Task이며 대화당 job 하나다. steer는 도구 경계에서만 반영하고 stop은 provider 요청만 취소한다.
- 설계 대화가 Goal을 처음 등록할 때, 그 대화가 어느 Goal에도 연결되지 않았고 그 Goal에 연결된 대화도 없다면 등록과 같은 쓰기에서 연결한다. 같은 대화에서 다른 Goal을 등록하거나 다른 대화에서 기존 Goal을 갱신해도 연결은 바뀌지 않는다. 대화 없는 Goal에는 사람에게 묻는 첫 Task 질문이 게시되거나 `goal`을 대상으로 첫 메시지가 접수될 때 대화가 생긴다. Goal에 `done`도 `closed:`도 아닌 Task가 남아 있으면 대화를 지울 수 없다.
- 구현자가 사람에게 묻는 질문은 질문 기록과 같은 쓰기에서 해당 Goal 대화의 `task_question` 턴으로 게시한다. 질문마다 표시 턴은 하나다. 설계자는 이 대화의 Goal 제목·요약, Task와 상태, 열린 질문을 문맥으로 받는다. 질문 턴이 있는 대화의 PC 동작은 기존 오염 판정 규칙을 따른다.
- 설계자는 Goal 대화의 사람 입력 턴에서 그 Goal에 열린 질문이 있을 때 `reply`의 `task_answers`로 답을 접수할 수 있다. 질문 번호로 Task를 찾고 그 Goal에서 끝나지 않은 Task의 열린 질문에만 질문당 답 입력 하나를 저장한다. 접수한 글은 설계자 해석이며 Task 역할에는 해석 칸과 원천 위치로 전달하고 사람 원문은 `read_goal_chat`으로 읽는다. 여러 Task에 대한 답도 턴 완료와 같은 쓰기로 접수하며 결정 카드나 `draft_action`을 싣는 답글에는 답을 담지 않는다. CLI·Task 상세의 tell은 그대로다.
- 사람이 초안을 요청하면 설계자가 `save_draft`로 설계 Markdown과 Goal 카드를 저장한다(대화별 `D-<k>` 발급, revision 증가, width 줄). 설계의 정본은 Goal 카드의 `design`이며 저장소에 발행하지 않는다.
- 제안된 판본(`draft: "D-<k>"`)은 독립 reviewer가 설계 리뷰한다. 지적이면 설계자가 공통 원인부터 고쳐 다시 리뷰받되, 연속 자동 수정 검토에서 같은 blocking 지적이 두 판 연달아 해결되지 않으면 자동 수정을 멈추고 대화 안내와 받은편지함으로 사람에게 알린다. 사람이 새 메시지나 답을 보내면 이전 지적 판정을 유지한 채 새 수렴 구간으로 이어 간다. PASS 뒤에는 사람이 등록을 요청한 경우에만 등록한다. 등록 카드에서 등록을 고른 것도 사람의 등록 요청이다. 새 Goal 카드는 등록 때 `G-<n>`·`T-<m>`을 부여받고, 기등록 `G-<n>`을 적은 초안 등록은 기존 Goal 갱신이다.
- 결정 카드(질문 1–4개, 추천 포함)는 답을 원자적으로 저장하며, 카드 답은 질문마다 선택지 하나와 덧붙인 글(선택)이다. 초안 작성·수정 카드는 설계자가 내고, 검토 통과 뒤 등록 카드는 엔진이 낸다. 카드가 대기 중인 대화에 사용자 메시지가 접수되면 같은 쓰기에서 그 카드를 닫는다. 대기 글의 수정·승격·보류와 엔진이 만드는 입력은 카드가 끝날 때까지 받지 않는다(대기 글 취소는 받는다). 다른 주제는 새 대화로, 다른 프로젝트 일은 `forward_chat`으로 넘긴다.
- 진행 표시는 `/api/design/stream/<chat>` SSE이며 §16의 숨은 탭 규칙을 따른다. 문맥이 커지면 checkpoint로 압축한다.
- 턴은 직전 실행의 대화를 이어 받고, TTL 5분인 대화에서 그 실행이 보낸 요청이 모두 응답을 받은 지 5분이 지났으면 대화 글·checkpoint·초안에서 새로 시작한다.
