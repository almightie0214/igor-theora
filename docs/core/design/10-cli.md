## 10. CLI (`cmd/theora`)

**실행 계약 활성화:** 새 지원 부모의 수동 냉기동은 잠금·지원 검사·백업 뒤 계약 1을 원자적으로 활성화하고 선택·자동시작을 비운다 (§17.10). 구 부모 아래 자동 자식 교체는 계약 0을 유지하며 전환하지 않는다. 아래 명령 표는 계약 1 기준이며 계약 0의 옛 명령은 [run-control](../../design/run-control.md)의 계약 0 기록을 따른다. 계약 1은 지원 부모의 냉기동 전환 뒤에만 사용한다 ([task-execution-parallel §5.4–5.5](../../design/task-execution-parallel.md)). 계약 1에서는 `start/stop [goal[/task]]`의 인자 없음이 해당 프로젝트 전체, Goal 인자가 해당 Goal 전체, Task 인자가 해당 Task다. 시작은 요청 시점 범위와 필요한 미완료 선행을 추가하며, 종료는 명시 범위만 즉시 중단 요청한다. `goal start/stop`도 일반 Goal에는 같은 의미이고 비교 Goal만 기존 전용 시작/종료(진행 중 작업은 완료)를 유지한다. 비교는 일반 프로젝트 범위에서 제외한다.

계약 1의 `run --until`·`stop --now`는 제거 안내와 exit 2를 반환하며 실행 선택·긴급종료 파일을 바꾸지 않는다. `run --start`는 현재 프로젝트 전체 시작이다. CLI는 출처·세대·기동·wake를 `/execution`과 같은 경계로 처리하고 목표 엔진만 기동한다. 결과는 명령 세대와 **요청 접수**이며 종료·정리 완료를 뜻하지 않는다. 계약 0의 등록 순서 경계·drain·긴급종료 의미는 전환 전까지 그대로다.

```text
theora project add <path> [--branch main]       경로를 검증하고 git·초기 commit·.gitignore·설정을 만든다 (설정이 있으면 거부). 표지가 있을 때만 gate 초안을 생성·commit한다
theora project list                            홈 .theora/projects.json의 path·branch·theora.json 존재 여부를 한 줄씩 출력한다
theora login [--provider codex|claude|xai]      codex(기본)는 §8.1 PKCE 로그인. claude는 PKCE, xai는 device flow 직접 로그인 (§17.12). URL을 stdout에 쓰고 xai는 코드도 쓴다. 이미 연결돼 있어도 다음 계정을 추가한다 (§17.14-1). --account는 받지 않는다
theora logout [--provider codex|claude|xai] [--account <key>]  그 계정의 인증 파일을 지우고 목록에서 뺀다. --account 기본값은 <provider>. 표시 파일은 남긴다 (§17.14-1)
theora goal add <goal.json>                     Goal과 Task를 등록 (id 중복이면 거부, 부분 등록 없음; Task 2개 이상이고 goal-review가 없으면 마지막 리뷰 Task와 전부에 대한 의존을 덧붙임)
theora compare add <plan.json>                  원 Task의 병합 attempt base에서 arm별 비교 Goal 등록, issue·goal-review·병합 없음 (docs/design/model-compare.md §2-4)
theora goal stop <goal>                         일반 Goal은 stop <goal>과 같은 즉시 중단 요청. 비교 Goal은 새 arm을 막고 진행 중 작업은 끝까지
theora goal start <goal>                        일반 Goal은 start <goal>과 같은 범위·선행 선택. 비교 Goal은 기존 비교 전용 시작
theora goal issue <goal>                        issue 사본이 없으면 생성(12초 간격 최대 5번), 있으면 번호 출력
theora run [--start]                            foreground 감독 부모. 기본은 선택·자동시작 비움과 대기, --start는 초기화 뒤 프로젝트 전체 시작
theora start [<goal>[/<task>]]                   요청 시점 프로젝트 전체/Goal/Task와 필요한 미완료 선행을 선택
theora stop [<goal>[/<task>]]                    명시 범위만 선택 해제·즉시 중단 요청. 프로젝트 전체는 자동시작도 OFF
theora status [goal] [--all]                    기본은 끝나지 않은 Goal의 Goal/Task 표와 숨긴 개수, 둘째 줄은 엔진 상태·바이너리와 main 비교. 지정 Goal은 완료돼도 표시, --all은 전체. 표: NO(G-n·T-n), id, status, attempt, 현재 stage, blocked_reason(80 rune), merged_commit(12자). 끝에 RELEASE·MAESTRO 절 (§17.9·§17.5, status-view)
theora log <goal>/<task> [--attempt n] [--run <id>] [--raw]   events를 시간순 텍스트로. <id>는 runs.id 정수. 각 run 머리에 id와 표시 라벨(§4.1)을 함께 적는다. --raw는 JSON 원문
theora events compact [--project <path>]         기존 model_request를 run 단위로 검증·참조 형식 변환 후 VACUUM (§17.6-2)
theora task retry <goal>/<task>                 blocked → ready, 의존이 남았으면 pending (attempt 0부터)
theora task answer <goal>/<task> <text>         needs_input blocked → ready (attempt 유지). 답은 다음 attempt packet에 들어간다
theora task approve <goal>/<task> --seq <n> [--deny]  표시한 요청 note seq 하나를 승인·거부 (아래)
theora task tell <goal>/<task> <text>           최신 run에 사람의 operator_message note. 상태 전이 없이 Maestro에게 지시 (§17.5)
theora goal update <goal.json>                  등록된 Goal과 그 Task의 title·spec·allowed·touches를 고치고 Task를 더한다 (§16.7)
theora goal close <goal> <reason>               done이 아닌 Task를 `closed: <reason>`으로 닫는다 (§16.7)
theora usage [goal]                             Goal별(인자 없음) 또는 그 Goal의 Task별 토큰 집계 표 (§16.2)
theora retro metrics [--since 7d|36h] [--json]    store 운영 지표. 기본 최근 7일, 끝은 현재 시각. JSON 또는 이름순 이름·값·근거 run 표 (docs/design/retro.md §2)
theora retro attempts [--since 7d|36h] [--json]   attempt별 모델·라운드·결과·토큰·시간·Task 특징 표. 기본 최근 7일, JSON 또는 첫 run 시작순 표 (docs/design/attempt-ledger.md §2-2·2-3)
theora ui                                       127.0.0.1:7470에 운영 콘솔과 Telegram (§16.1·§17.11). 엔진과 별개 프로세스. Ctrl+C로 종료
theora ui stop                                  떠 있는 UI를 끝낸다 (POST /ui/stop. 연결은 됐는데 응답이 없거나 2xx 뒤에도 살아 있으면 ui.pid kill. 연결 거부·2xx 아닌 응답이면 kill 없이 exit 1. §17.11-1)
theora gate                                     현재 tree에서 theora.gate.json을 엔진과 같은 코드로 실행. exit 0 = merge 조건 통과 (§16.6)
theora version
```

- `theora run`의 자식이 프로젝트 디렉터리에 `.theora/data/run.lock`(O_EXCL + 자식 pid)을 잡는다. engine·Reset·§17.2 재개는 자식의 것이다. 새 부모는 냉기동 제어 초기화 동안 같은 lock을 배타 소유하고 부모 신원을 발행한 뒤 자식 실행 전에 해제한다. 이미 있으면 기록된 pid의 프로세스가 살아 있을 때만 거부하고, 죽었으면 stale로 보고 지운 뒤 한 번 다시 잡는다. pid를 읽을 수 없으면 거부한다. 종료 시 지운다. 역할마다 목록 provider 중 하나라도 client를 만들 수 있으면 시작한다 (§17.15-3); 빠진 provider는 INFO로 남기고, 목록 전체에 인증이 없으면 `theora login`을 안내하고 exit 1. `project.release_branch`가 있으면 통합 브랜치의 upstream과 `gh auth status`를 검사하고 없으면 exit 2다 (§17.9).
- `project add`는 절대 경로로 정규화한 `<path>`의 디렉터리·primary non-bare 저장소·toplevel·통합 worktree 경로 200자 이하·HEAD 브랜치를 검증하고 실패를 모두 출력해 exit 2다. 다른 브랜치에 checkout돼 있으면 지정 브랜치로 checkout한 뒤 다시 실행하도록 안내한다. git이 없으면 `git init -b <branch>`하며 원격·upstream은 요구하지 않는다. `.gitignore` 끝에 `.theora/`를 추가한다 (공백을 뗀 `.theora/`·`/.theora/` 줄은 유지). gate 파일이 없으면 표지에 따라 §16.6의 초안을 생성하고, 표지가 없으면 파일을 만들지 않고 gate 없음·직접 commit 안내와 README 형식 링크를 출력한다.
- 초기 파일 commit은 `.theora/tmp`의 임시 index로 head tree(없으면 empty)를 읽고 대상 파일만 더해 `commit-tree`로 만든다. `Theora project add` 메시지와 `Theora <theora@local>` identity를 쓰며 `update-ref --no-deref refs/heads/<branch> <new> <old>` CAS로 게시한다. 거부되면 안내와 exit 1이다. 사용자 index의 다른 staged 파일·작업 변경은 그대로 둔다. `.gitignore`·`theora.gate.json`에 추적 변경이나 새 staged 파일이 있으면 파일·설정을 만들기 전에 exit 2로 거부한다 (추적되지 않은 기존 파일은 허용). 게시 뒤 해당 브랜치가 checkout돼 있으면 대상 파일의 index 항목만 `reset -q -- <files>`로 맞춘다. unborn이면 `.gitignore`를 고치지 않았어도 첫 commit을 만들며, 기존 head에 쓸 파일이 없으면 `commit: none`이다.
- 설정은 기본값으로 만들고 `project.path`·`branch`·`role_contracts = DefaultRoles`·`harness_contract = DefaultHarness`를 쓴다. 홈 `.theora/projects.json`에는 `projects` 배열의 `path`·`branch`·RFC3339 `added_at`을 임시 파일과 rename으로 기록하며 같은 path는 기존 항목을 유지한다. 목록 읽기부터 rename까지 `projects.json.lock`(O_EXCL)으로 배타 처리한다. 잠금 경합·홈 조회·쓰기 실패는 WARN으로만 출력하고 add는 성공한다. `project list`에서 목록 파일이 없으면 `추가된 프로젝트 없음`과 exit 0이다. add 요약은 쓴 파일 `+`, 둔 파일 `· … (kept)`, `gate: 초안|없음`, `git: initialized|already a repo`, `commit: <12자>|none`, `목록: 기록됨|WARN …` 순서이며 끝에 `.theora/AGENTS.md`·`.theora/roles/<role>/agent.md`의 프로젝트 계약 안내를 출력한다. 계약 파일은 복사하지 않는다. 기존 설정이 있으면 `이미 추가된 프로젝트`로 exit 1이다. `init` 명령·별칭은 없다.
- 모든 명령은 cwd 또는 `--project`에서 `.theora/config/theora.json`을 찾는다. 예외: `project add`·`project list`·`version`·`gate`는 설정을 필요로 하지 않는다. `events compact`는 cwd 또는 `--project`의 `.theora/data/core.sqlite3`를 직접 열며, DB가 없으면 새로 만들지 않고 exit 1이다.
- `events compact`는 `.theora/data/run.lock`이 있으면 pid의 생존 여부와 무관하게 `theora run이 실행 중이다` 오류로 exit 1이며 DB를 열지 않는다. 요청 변환·검증 실패는 `run <id>: <사유>`를 stderr에 쓰고 그 run은 그대로 둔 채 다음 run을 처리한다. 끝에 VACUUM 뒤 바꾼·건너뛴·실패 run 수와 전후 파일 바이트(각각 WAL checkpoint 뒤 main DB 파일)를 출력한다. 실패 run이나 실행 오류가 있으면 exit 1, 아니면 0, 인자 오류는 2다. 실행 전 백업은 운영자의 몫이며 명령은 백업을 만들지 않는다.
- 계약 1의 `start`·`stop`은 출처별 `/execution` 경계를 사용하며 필요하면 지원 부모를 대기 상태로 기동한 뒤 의도를 저장하고 해당 endpoint로 wake한다. 다음의 옛 `controlRun`·긴급종료 설명은 계약 0에만 적용한다: `start`·`stop`은 살아 있는 엔진 자식이 필요하며 실행 상태 행을 compare-and-set한 뒤 wake한다. 성공 stdout은 `실행 상태: <이름>` 한 줄이다. `status`도 이 줄로 시작한다: 정지·실행 중·여기까지 실행 중 (`<target>`)·종료 중. 엔진 꺼짐·target 없음·범위 끝남·긴급종료 시간 초과는 exit 1, 인자 오류는 exit 2다. `stop --now`는 정지를 먼저 저장하고 `runtime/halt`를 쓰며, 자식 pid 변경·엔진 running(재시작 중 아님)·실행 상태 stopped가 모두 참일 때 완료한다. 시간 초과는 `긴급종료가 아직 끝나지 않았습니다 (자식 pid <n>)`로 알린다.
- 냉기동과 계약 0 CLI·Telegram 및 옛 `/run/control`·`/engine/start` 처리는 `.theora/data/execution-control.lock`을 공유한다. 이 파일은 한 번 만들고 지우지 않으며, 소유는 열린 파일의 OS 배타 잠금이다(§3.2 예외; 소유 프로세스가 죽으면 OS가 푼다, pid 판별 없음). 지우고 다시 만들면 Windows에서 다른 프로세스가 연 핸들 때문에 삭제·생성이 실패하기 때문이다(사용자 결정 2026-10-16). 자식이 소유하는 `run.lock`과 달리 살아 있는 자식의 제어 요청에도 잡을 수 있다. 잠금을 바로 얻지 못하면 100ms마다 다시 시도하며 최대 5초의 취소 가능한 대기 뒤 busy로 끝난다. 잠금 안에서 계약을 다시 확인하며, 옛 제어의 쓰기·halt·기동 또는 냉기동의 백업·전환·부모 신원 발행이 끝날 때까지 소유한다. 실패·종료 때 잠금을 풀고 닫는다.
- 새 지원 `run` 부모는 첫 자식 전에 §17.10의 냉기동 제어를 한 번 적용한다. --until은 전환·선택 변경 전에 exit 2와 `start [goal[/task]]` 안내로 거부한다. --start는 초기화 뒤 별도 프로젝트 시작 명령이며 자식은 초기화하거나 범위를 추가하지 않는다. 남은 runtime/halt는 지운다. store·백업·전환 실패는 exit 1로 자식을 띄우지 않고 자료를 유지한다. 자동 자식 교체(exit 3)·실패 재시도는 선택·자동시작·세대를 유지한다.
- 종료 코드: 0 성공, 1 실행 실패, 2 인자·설정 오류, 3 재빌드 뒤 교체 요청 (자식이 부모에게만 쓴다, §17.5).
- `task answer`·`task retry`·`task tell`·`goal close`·`goal update`는 인자 처리 뒤 각각 `store.Answer`·`Retry`·`Tell`·`CloseGoal`·`UpdateGoal`을 `by="human"`으로 부른다. 의존 조회·전이·operator note 기록은 store의 SQLite 트랜잭션 하나이며 (§17.3), 별도의 `.theora/data/task.lock`은 쓰지 않는다 (삭제). `run.lock`은 그대로다.
- `task approve`는 `store.ApproveRun(ref, seq, !deny, "human")`으로 결정하고 성공 뒤 wake한다. `--seq` 없이 부르면 결정 없는 요청의 seq·argv JSON 배열 원문·사유만 출력하고 결정 없이 exit 1이다. 사람은 출력한 seq를 명시해서 승인하며, 그 사이 새 요청이 생겨도 그 seq 이외의 요청을 승인하지 않는다. `--deny`는 거부다. 결정됨·만료 등 store 오류는 exit 1이며, 승인 자체는 실행 완료를 뜻하지 않는다 ([approved-run §2.2](../../design/approved-run.md#22-승인)).
- `task tell`은 공백뿐인 text·run이 없는 Task를 거부한다. `running`을 포함한 모든 Task 상태에서 지시를 기록하며 진행 중 attempt를 끊지 않는다. UI `POST /task/tell`은 `task`, `text` form으로 같은 동작을 하고 answer 폼의 Tell 버튼에서 보낸다 (§17.3의 Origin·형식 검사·오류 코드).
- `status`와 UI `/status`의 둘째 줄은 콘솔과 같은 판정으로 엔진 켜짐/꺼짐과 바이너리 revision(12자)을 표시한다. 켜져 있으면 로컬 main과 같음·몇 commit 뒤인지·빌드 대상 변경 유무·main의 조상이 아닌지를 보인다. revision이 없으면 `바이너리 기록 없음`, git 비교 실패는 한 줄 오류로 보이고 status는 실패하지 않는다. 부모 revision 이후 main에서 부모 코드(`cmd/theora/parent*.go`, 테스트 제외)가 바뀌었을 때만 `부모 … 코드 바뀜 → run 재시작 필요` 꼬리를 붙인다. `MAESTRO` 절은 `run.state`에서 `binary_revision`·`parent`·null·빈 객체/배열을 뺀 항목을 한 줄씩 표시한다. 이어서 최신 Maestro run의 `reply`·`escalate` 답 첫 줄과, 그 run의 마지막 event보다 뒤에 기록된 `limit reached`를 표시한다 (§17.5). 기본은 done·closed Task의 notice를 빼고 `--all`은 전체 기록이다 (running Task의 tell 답은 기본에도 남는다, [status-view](../../design/status-view.md)). 표시할 항목이 없으면 절을 생략한다. 그 앞의 `RELEASE` 절(§17.9)은 가장 최근 release run 한 줄과 아직 `done`이 아닌 fix Goal을 보이며 release run이 없으면 생략한다.

Goal JSON:

```json
{
  "id": "g1", "title": "...", "summary": "제목 밖의 설명", "spec": "markdown 본문",
  "design": "markdown 설계",
  "tasks": [
    {"id": "t1", "title": "...", "spec": "...", "deps": [], "touches": ["core/graph/", "docs/core/TASKS.md"], "allowed": ["core/graph/", "docs/core/TASKS.md"],
     "brief": {"why": "이 Task가 필요한 이유", "what": "바꾸는 동작", "how": "구현 방법"}},
    {"id": "t2", "title": "...", "spec": "...", "deps": ["t1"]}
  ]
}
```

검증: id 형식, 중복 없음, deps는 같은 Goal의 Task id 또는 등록된 다른 Goal의 `<goal>/<task>`(§17.47), DAG(사이클 금지), Goal title 1–40자(rune), Task title 1–200자, summary는 선택이며 0–200자·줄바꿈 없음(없으면 빈 문자열; update에서는 키가 없으면 저장값 유지, 빈 문자열이면 지움), design은 선택이며 Markdown 문자열, 최대 256 KiB(없으면 빈 문자열; update에서는 키가 없으면 저장값 유지, 빈 문자열이면 지움), spec 1–64 KiB, `touches`는 필수(1~50개)이며 각 항목은 상대 경로 접두(절대 경로·`..` 금지). Task의 `allowed`는 선택 경로 접두 목록(최대 100개, touches와 같은 경로 검증)이며 비어 있지 않으면 touches의 모든 항목을 포함해야 한다(`touches_outside_allowed`). 빈 목록은 spec 산문으로 판정한다. `goal update`는 allowed 키가 없으면 저장값 유지, 빈 배열이면 지우며, 새 touches로 포함 검사를 다시 한다. done Task의 변경과 착륙한 Goal(`landed_commit`이 비어 있지 않음)의 `goal update`는 거부한다.
`goal update`는 등록된 Task를 모두 포함해야 하고 Task 삭제·기존 deps 삭제는 거부한다. pending·blocked Task(goal-review 제외)에는 선행을 더할 수 있고, Goal 경계를 넘는 사이클은 거부한다 (prerequisite-add). 새 Task끼리는 서로 의존할 수 있고 cross-goal deps는 등록 여부를 검사한다. Goal review run이 한 번이라도 시작되면 Task 추가는 거부한다. 새 Task는 미완료 goal-review 앞에 들어가며 그 의존과 touches·allowed는 모든 Task의 최종 값(생략한 allowed는 저장값)으로 다시 계산한다. goal-review가 없던 Goal이 Task 둘 이상이 되면 `goal add`처럼 goal-review를 덧붙인다. 파일의 goal-review deps는 생략해도 되며 새 Task에 대한 edge는 엔진이 더한다. 자동 edge까지 합친 최종 Goal 그래프를 검사한다. 같은 트랜잭션에서 최종 edge를 쓴 뒤, 모든 새 edge(자동 goal-review edge 포함)의 선행 쪽으로 저장된 deps를 교차 Goal까지 거꾸로 따라 의존하는 Task에 닿으면 cycle로 거부하고 전체를 롤백한다. 사이클이 아니면 다른 Goal의 끝난 Task에 의존하는 선행도 허용한다.

Task `brief`는 선택 객체이며 `why`·`what`·`how` 셋 모두 필수, 각각 1–400 rune·줄바꿈 없음·인라인 Markdown 허용, 다른 키는 거부한다. 없거나 `null`이면 설명 없음; update에서는 키가 없으면 저장값 유지, `null`이면 지움.

