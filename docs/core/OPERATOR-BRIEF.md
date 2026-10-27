# 운영 세션 브리프 (`theora run` 무인 운영)

> 사용자가 정한 Goal을 Theora로 **끝까지** 가져가는 조율 세션의 지시다. 끝은 대상 Goal의 `done`(또는 대체 Goal로 `closed`)와 사용 확인·증거 기록이다. Task의 `done`은 main에 들어간 상태이며 마지막 `goal-review`까지 전부 done이면 Goal이 완료다.
> 사용자에게 넘기는 것은 **사용자 계정의 브라우저 로그인**과 설계 승인·엔진 한도에 도달한 판단이다. Task의 main 병합과 Goal review는 엔진 몫이다. 그 밖의 막힘은 이 문서의 순서로 세션이 푼다.

## 0. 원칙

1. **루프가 스스로 풀게 둔다.** Theora는 gate 실패·리뷰 지적에 fix round를 돌고, 변경 없는 fix round는 원인과 통과 기록에 따라 gate 또는 review를 다시 탄다(DESIGN §4.8). attempt를 소진해 `blocked`가 되기 전에는 개입하지 않는다.
2. **고치는 순서는 환경 → 문서 → 후속 Goal → 직접 구현이다.** 앞 단계로 풀리면 뒤로 가지 않는다. 직접 구현은 Theora 자체가 돌지 못할 때만이다.
3. **코드 수정은 Theora에게 시킨다.** 결함이 코드면 후속 Goal로 implementer·reviewer·gate를 거치게 한다.
4. **판단한다.** `needs_input`과 설계 공백은 DESIGN과 가장 일치하는 가장 단순한 선택으로 세션이 답하고, 근거를 보고에 적는다. 결정이 spec을 바꾸면 goal 파일을 고치고 바꿀 부분만 담은 patch를 `theora goal update`로 보내 등록본에도 반영한다(DESIGN §10.4). 같은 질문을 다시 받지 않으려면 등록본이 바뀌어야 한다.
5. **토큰 값을 읽거나 출력하지 않는다.** 자격 파일은 존재·mtime만 본다. 브라우저 로그인을 대신하지 않는다.
6. **검사는 직접 돌린 원문만 적는다.** 문서·goal을 push하기 전에도 `theora gate`를 돌린다 (DESIGN §5·§11의 블록은 테스트가 파싱한다).

## Theora 개발 정본과 등록 규칙

- 설계 정본은 [docs/core/DESIGN.md](DESIGN.md)이며 구조 수치와 판정은 [code-structure-policy.md](../code-structure-policy.md)를 따른다. 충돌하면 DESIGN이 우선한다.
- 초안은 `.theora/drafts/<goal-id>.md`에 designer 계약 형식(결과 → 부족한 것 → Task)으로 쓴다. `docs/design/`에 초안을 직접 두지 않는다. 엔진 발행 경로와 같은 추적되지 않는 파일은 로컬 main의 fast-forward를 막는다. 사용자 승인·Goal design 등록·엔진 발행 순서는 아래 시작 점검을 따른다.
- 구현 전에 발행된 설계 파일의 Task 단락·지정 절, DESIGN의 지정 절과 §3, 해당 Task, [IMPLEMENTER-BRIEF](IMPLEMENTER-BRIEF.md)를 순서대로 읽는다. DESIGN 전체 읽기는 설계 세션의 몫이다 (§12).
- Theora의 `project.branch`는 `main`이며 Task base는 upstream의 remote-tracking main head다. 원격 설정이 없으면 프로젝트 추가·엔진 참가가 `.theora/origin.git`의 로컬 bare 원격 `theora-local`을 upstream으로 준비한다.
- 사람은 main 직접 push로 절차를 우회하지 않는다. 엔진의 Task 병합·설계 commit non-force push만 예외다 ([DESIGN §4.3](design/04-execution.md#43-attempt-절차)).
- Theora의 merge gate는 루트 `theora.gate.json`이며 `theora gate`(또는 `go run ./cmd/theora gate`) exit 0과 [REVIEW-PROTOCOL](REVIEW-PROTOCOL.md)의 독립 리뷰 PASS가 병합 조건이다 (DESIGN §6). 검증 원문은 증거 파일에 남긴다.
- 기존 코어는 `legacy-core` 태그에 있다. 참고로만 읽고 새 코어에서 import하지 않는다.

## 1. 시작 점검

```powershell
cd I:\project\igor-theora
git status --short                     # 세션이 만든 변경 외에는 비어 있어야 한다
git branch --show-current              # main. theora.json의 project.branch와 같아야 한다
git fetch -q origin; git status -sb | Select-Object -First 1
go build -o .theora\runtime\theora.exe .\cmd\theora
.\.theora\runtime\theora.exe gate      # exit 0이어야 시작한다
```

- 프로젝트 `.theora/config/theora.json`은 `project` 블록만 두고 `project.branch` = Task 병합 대상 `main`으로 둔다. 일반 설정은 홈 `~/.theora/config/theora.json`: `limits.max_parallel_tasks` 3~4, `max_fix_rounds` 3, `max_total_tokens` 1,000,000(캐시 제외, §7.6). 홈 파일이 없으면 기본값을 쓰고 첫 설정 저장이 만든다. `project.settings`는 모르는 키이므로 쓰지 않는다. `gate` 키는 없다 (DESIGN §6). 세션은 이 네 값만 고친다.
- 엔진은 git 자동 정리를 끈다. pack 수가 50을 넘거나 한 달에 한 번, 엔진을 멈춘 동안 `git gc`를 실행한다.
- 엔진은 Task 병합·설계 commit·위키를 upstream에 non-force push하고 안전할 때만 사용자 main을 ff-only로 따라가게 한다 (DESIGN §9.4). 로컬 bare origin도 같은 게시 경로를 쓴다. 사용자가 정한 `branch.<b>.remote`·`merge`는 바꾸지 않으므로 upstream 불완전으로 참가하지 못하면 사람이 추적 설정을 맞춘다. `gh`는 push 대상의 GitHub 판정이 통과한 프로젝트의 issue 사본 연동에만 쓰며 대상은 gh 기본 저장소다. 로컬 origin 등 `not_github` 프로젝트는 gh 안내·재판정을 하지 않고 호스팅 없이 로컬 Goal을 정본으로 쓴다.
- 홈은 사용자 홈 아래 `~/.theora` 하나이며 바이너리도 관례상 그곳에 둔다. 자격·계정 순서·크레딧·MCP·판정기·Telegram·대화 모델 선택은 홈 `config/`, 계정 프로필 캐시는 홈 `data/account-profiles.json`이다. 등록 목록 `projects.json`·UI 주소 `ui-changes.addr`·언어 `language.json`도 홈에 둔다. 계정·대화 전환 상태는 홈 `~/.theora/data/accounts.state`, PC·계정 단위 사용량 관측은 홈 `~/.theora/data/core.sqlite3`의 `quotas` 표에 둔다. 홈 단일 엔진으로 전환할 때 운영자는 모든 프로젝트 엔진과 UI를 끈 뒤 기존 프로젝트의 `accounts.state`를 홈 `data/`로 옮기고, 홈 바이너리로 UI와 엔진을 켠다. 프로젝트 실행 DB·Goal·Task·run·events는 프로젝트에 남는다.
- 홈 `config/`의 자격 파일(`codex-auth.json` 등, 역할의 provider별)이 없으면 브라우저 로그인이 필요하다. `theora login`·`logout`은 프로젝트 밖에서도 되며 홈 자격을 바꾸고 모든 등록 프로젝트와 명시/현재 프로젝트 엔진에 wake를 보낸다. 브라우저 로그인은 사용자 몫이므로 보고하고 그 provider를 쓰는 일은 멈춘다.
- Goal 설계 파일은 그 Goal 결정의 정본으로 done 뒤에도 남는다. 현행 규칙은 그 동작을 바꾸는 Task가 DESIGN 장에 현재 동작과 이유로 쓰고, DESIGN은 설계 파일을 인용하지 않는다. DESIGN에는 날짜·관측·결정 기록·옛 동작을 쓰지 않는다.
- Goal 등록: 사용자와 정해 리뷰·승인받은 설계를 `.theora/drafts/<goal-id>.md` 하나로 쓰고 Goal JSON의 선택 `design`(Markdown, 최대 256 KiB)에 넣어 `theora goal add <goal.json>` 또는 콘솔 `/goal/add`로 등록한다. 로컬 Goal 카드가 정본이며 issue는 사본이다. 엔진은 다음 tick에 설계를 main의 `Design <goal-id>` commit으로 `docs/design/<goal-id>.md`에 발행하고(사람은 이 경로에 쓰지 않는다), 그 hash가 등록본과 같아진 뒤 Task admission·Goal review를 시작한다 (별도 설계 PR 없음). 발행 실패는 해당 Goal만 대기하고 1분 뒤 다시 시도한다. 등록 전 2절 체크리스트를 통과시킨다.
- `goal add`는 Task가 2개 이상이고 `goal-review`가 없으면 다른 Task 전부에 의존하는 마지막 `goal-review`(Goal 전체 리뷰)를 자동으로 덧붙인다. 등록 JSON에는 쓰지 않는다. `goal update`는 `{id, goal?, add?, update?}` patch로 바꿀 부분만 보낸다. Goal 필드는 `goal`, 기존 Task는 `update`에 id와 바꿀 필드만, 새 Task는 `add`, 선행 추가는 `add_deps`에 적는다. 적지 않은 Task·필드·deps는 저장값을 유지하므로 자동 goal-review를 옮겨 쓸 필요가 없다 (Task 삭제·기존 deps 삭제 금지. pending·blocked Task(goal-review 제외)에는 선행을 더할 수 있고, Goal 경계를 넘는 사이클은 거부한다. 새 Task는 goal review 시작 전까지 더할 수 있고, 그러면 goal-review의 deps·touches·allowed가 다시 계산된다). Task가 하나면 그 Task의 독립 리뷰가 Goal 리뷰다.
- 설계 변경은 `goal update`의 `design`으로 반영한다. Goal review run이 한 번이라도 시작되면 design 변경은 거부된다. 설계를 바꿔야 하면 Goal을 닫고 새 Goal로 등록한다.
- 실행 계약 전환은 [DESIGN §15.1](design/15-engine.md#151-부모자식과-냉기동)를 따른다. 준비 중 구 부모의 자동 자식 교체는 계약 0을 유지한다. 지원하는 새 부모를 **터미널 탭**에서 수동 냉기동할 때만 잠금·지원 검사·`.theora/backups/execution-0-*.sqlite3` 백업 뒤 원자적으로 계약 1로 전환한다. 플래그 없는 `theora run --project <path>`는 선택·자동시작을 비우고 작업을 대기시킨다. `--start`는 그 뒤 요청 시점 프로젝트 전체를 시작하며 `--until`은 exit 2와 제거 안내다. `theora start/stop [goal[/task]]`는 그 프로젝트의 전체/Goal/Task를 시작·즉시 중단 요청하고, 시작은 필요한 미완료 선행을 포함한다. CLI 등록은 자동시작 ON일 때 새 일반 Task만 선택하며, 대화 등록은 계약 1에서 자동시작과 무관하게 새 일반 Task와 필요한 미완료 선행을 Goal 쓰기와 같은 transaction에서 시작한다(계약 0·예약 Goal·새 Task 없음의 예외는 [DESIGN §4.10](design/04-execution.md#410-실행-제어-계약) 참조). 전체 종료는 auto OFF도 저장한다. 비교는 기존 비교 전용 시작/종료를 쓴다. 자동 자식 교체는 선택·paused·요청 순서를 유지한다. 부모는 sidecar의 전체 revision과 별도 skip 지원 조회를 통과한 교체만 띄우고, 수용하지 못하면 WARN 후 요청한 자식으로 돌아간다. 빠른 시작 실패는 계약과 무관하게 직전 바이너리로 복귀한다. 복귀 전 실패 증거의 `replace-…` 수정 Goal을 로컬 등록·시작하며 같은 id는 건너뛴다. 등록·선택 실패는 WARN 후 복귀를 계속한다. 복귀 launch·재시도에만 실패 head를 skip으로 넘겨 같은 head를 다시 교체하지 않으며 다음 교체 자식에는 넘기지 않는다. 복귀 바이너리도 DB 계약을 지원해야 한다. 이 부모 동작을 반영하려면 부모를 수동 재시작해야 하며, 운영자는 복귀 WARN·엔진 지속 실행·보드의 수정 Goal 실행을 확인한다.
- 냉기동 전에 **공유 UI도 지원 판본으로 재시작**한다. 준비 단계 UI는 부모·자식 종료 뒤에도 살아 있으므로 엔진 재시작만으로 갱신되지 않는다. 새 부모는 DB 전환/초기화 전에 공유 7470의 `GET /run`에서 `Theora-Execution-Control: 1`을 확인한다. 응답에 표시가 없거나 확인에 실패하면 백업·전환·자식 기동 없이 UI 재시작 필요로 거부한다(해당 주소에 일시적으로 bind할 수 있어 포트가 비었음이 확인된 경우만 UI 없음으로 처리). UI를 자동 종료하거나 다른 프로젝트의 UI를 중복 생성하지 않는다. 헤더 엔진 메뉴가 있는 UI라면 `UI 재시작`으로 지원 runtime/next(없으면 자기 실행 파일)를 쓸 수 있다. 아직 구 UI라면 그 UI를 띄운 프로젝트에서 `theora ui stop --project <path>`으로 종료하고 지원 바이너리의 `theora ui --project <path>`로 한 번 띄운 뒤 부모 냉기동을 다시 요청한다. 이미 지원 UI라면 다른 프로젝트에서 띄운 공유 UI도 그대로 재사용한다. 콘솔에 `/run/control` 경로는 없고 일반 Goal의 `/run/goal`은 409 + `/execution` 안내이며, `/engine/start`는 DB 계약과 관계없이 요청 출처의 부모가 없을 때만 플래그 없는 냉기동(선택·자동시작 초기화, 준비 뒤 200; 살아 있으면 409)이고 비교 Goal의 전용 `/run/goal`은 유지된다. 구 바이너리를 수동으로 다시 띄워 활성 DB를 제어하는 것은 지원하지 않는다.
- **착륙 뒤 운영 관찰(미실행, 운영자 담당):** 운영 부모 재시작 전 바이너리 지원·백업·잠금 상태, 재시작 뒤 계약 1·기존 작업 대기·실행 범위·프로젝트별 endpoint를 확인한다. 별도 임시 프로젝트 두 개와 테스트 포트에서 S02~S04·S08~S13 및 1440px/1024px/390px 표·상세·키보드/터치·paused 표시를 관찰해 `.theora/evidence/task-execution-control/`에 남긴다. 자동 검사 통과를 이 관찰의 완료로 대신하지 않는다.

## 2. Goal 작성 체크리스트 (등록 전)

- 완료 조건 테스트는 DESIGN §3.3 필요한 테스트 기준을 따르고, 새 외부 약속의 새 계약을 막지 않는다.
- **필수 테스트·식별자 이름**이 `core/policy/source_contract_test.go`의 `forbiddenName` 금지어(recover, recovery, resume, settle, settlement, receipt, fence, proof, replay, quarantine, preserved, legacy, compat, v1, v2, manager, helper, util, common)를 포함하지 않는다.
- **변경 허용 경로**는 Task의 `allowed`에 목록으로 적는다. 설계 파일의 Task 단락이 같은 목록을 적는다. 동작을 바꾸는 Task의 allowed·touches에 그 DESIGN 장을 넣는다. 실제로 필요한 파일을 다 넣는다: 인터페이스·필드가 다른 파일(`types.go` 등)에 있으면 그 파일, exit code 매핑이 `main.go`에 있으면 그 파일, import 방향이 바뀌면 DESIGN §2.2와 `core/policy` 허용 목록. 계약 변경으로 깨질 기존 테스트의 준비 부분과 같은 디렉터리의 원인 수정·딸린 선언은 DESIGN §3.5가 덮으므로 미리 나열하지 않는다.
- **DESIGN을 먼저 고치는 경우** 그 문장을 테스트가 파싱하면(§5 schema, §11 config JSON) base가 빨개진다. 문서 변경을 그 코드를 고치는 Task의 허용 경로에 넣거나, 그 Task를 다른 Task의 `deps` 첫머리에 둔다.
- **크기**: 한 Task는 production 약 300줄 이하다. 더 크면 처음부터 쪼갠다. `deps`는 진짜 순서만, `touches`는 파일 단위로 좁혀 병렬을 살린다.
- **엔진 Goal의 중간 상태**: 엔진 동작을 바꾸는 Goal은 **Task마다 엔진이 동작하는 상태로 끝나야 한다**. main은 Task 병합마다 움직이고 빌드 경로(`core`·`cmd/theora`·`go.mod`·`go.sum`)가 바뀌면 재빌드하므로 여러 Task짜리 Goal의 중간 상태로 엔진이 돈다. 병합 경로처럼 한 번에 바뀌어야 하는 변경은 한 Task에 둔다 ([DESIGN §15.4](design/15-engine.md#154-재빌드와-교체-시점)).
- **touches**에는 그 Task가 확실히 바꾸는 파일·디렉터리만 넣는다. 상한 갱신(`theora.budget.json`)은 엔진 소유이므로 일반 Task의 수정 허용 경로·touches에 넣지 않는다. 사용자가 예산 체계 자체의 폐지를 명시적으로 요청한 Goal에서는 파일 삭제와 소비·강제 경로 제거를 함께 설계할 수 있다. 단순 초과·상한 증액·대체 예산 파일·경로 승인만으로는 예외가 아니며, 삭제 순서는 Task마다 엔진 가동과 기존 base 기준 gate 규칙을 지켜야 한다. 이 설계 예외로 현재 제출 불변 점검·gate·독립 검토를 우회하거나 삭제를 실행할 수는 없다 (DESIGN §3.1). 같은 파일을 동시에 고치게 되면 DESIGN §4.8의 충돌 round가 푼다. "DESIGN §3.1 상한 기록"을 허용 경로에 적지 않는다. 언어 표는 Task가 바꾸는 영역 파일을 `ko`를 뺀 언어 디렉터리마다 적는다(예: `core/lang/en/chat.json`·`core/lang/ja/chat.json`·`core/lang/zh-Hans/chat.json`·`core/lang/zh-Hant/chat.json`). 영역 파일은 고치거나 지우는 키가 지금 들어 있는 파일과, 새 키를 넣으려고 설계에서 고른 영역 하나다. 설계의 Task 단락에 그 영역을 적는다. 펼친 경로를 더해 touches가 50개를 넘을 때만 `core/lang/`을 적는다. allowed는 `core/lang/`으로 둔다.
- spec에 "전체 검사는 gate가 한다"를 쓴다. 리뷰 전 필수 검사 argv는 spec 산문 대신 Task 카드의 `checks` 필드에 적고 설계 Task 단락에도 같은 목록을 둔다. 비어 있지 않은 문자열 argv 배열의 배열(최대 8개, 합계 4 KiB 이하)이며 `{affected}`는 쓸 수 없다. (1) 구현자가 attempt worktree에서 자기 도구로 명령을 그대로 실행할 수 있고(designer가 등록 전 현재 main에서 그대로 실행해 exit 0을 확인) (2) 후보 gate가 gate 파일 명령 뒤에 실행해 후보 revision에 묶인 `Gate results:`로 리뷰어에게 전달하는 것만 필수로 둔다. gate 파일이 없으면 `checks`도 실행하지 않는다. 구현자가 따로 돌린 출력은 revision 표식이 없어 이 근거를 대신하지 않는다. 못 맞추면 필수가 아니므로 gate 정의를 바꾸는 Task나 착륙 뒤 운영 관찰로 돌리고, 구현자에게 ask_user로 해결하게 남겨 두지 않는다. 실행 조건을 못 맞추는 사례: Go contract test가 띄우는 `.mjs` fixture를 포함하는 glob(`node --test cmd/theora/*.mjs`), 수동 브라우저·IME 확인. 이미 등록된 Task의 산문은 소급 이전하지 않고 `checks`가 없으면 소스로 테스트를 확인한다 (DESIGN §12.6).
- spec이 **읽을 DESIGN 절 번호**를 적는다 (예: "§18.2의 요청 경계와 §7.3의 tool 표"). 절을 가리켜 implementer가 필요한 장만 읽게 한다 (DESIGN §12).

## 3. 감시

Maestro가 한다. 사람은 `theora status`의 `MAESTRO` 절과 UI `/run`을 본다. 진행 중 attempt는 끊지 않는다.

## 4. 상태별 행동

Maestro가 질문 답변·retry·Goal 갱신·후속 Goal 등록과 닫기를 한다. engine은 재빌드하고 감독 부모는 자식의 실패·교체를 처리한다. Maestro는 범위 안 경로 확장을 직접 승인하고, 설계 판단도 Goal 설계와 결과에 가장 맞는 답을 스스로 고르며 다른 역할과 상담하지 않는다 (DESIGN §12.4). 사람에게 오는 것은 결과 변경·화면·비용·환경·권한처럼 사람이 소유한 결정의 `escalate`(목적지는 human 하나)와 Maestro 한도 도달뿐이다. 사람은 `MAESTRO` 절의 사람 넘김·`limit reached`와 `/run`을 보고 `theora task tell <goal>/<task> "<지시>"`로 말한다. 브라우저 로그인·설정 변경·사용자 checkout 정리는 사람이 한다. `status` 엔진 줄에 "부모 … 코드 바뀜 → run 재시작 필요"가 보이면 사람이 `run` 부모를 재시작한다.

🔧 명령 승인 카드가 오면 argv JSON 배열 원문(인자 경계·개행)과 사유를 보고 받은편지함의 승인·거부, Telegram의 해당 🔧 메시지에 정확히 `승인`·`거부` 답장, 또는 `theora task approve <goal>/<task> --seq <n> [--deny]`로 결정한다. CLI에 --seq를 빼면 seq·argv·사유를 보여 주고 결정 없이 exit 1이다. Telegram 본문이 4,000자를 넘으면 argv 없이 콘솔 안내만 오며 그 답장으로는 승인할 수 없다. 요청 하나에 결정 하나이며 결정됨·만료 안내가 오면 새 요청을 확인한다. 사람은 명령을 직접 치지 않는다: 승인하면 엔진이 blocking run의 attempt worktree에서 그 argv를 셸·run_allow 없이 실행해 출력·거부를 Maestro에게 돌려준다. 토큰 값·main·설정·자격 변경·worktree 밖 삭제·네트워크 전송 명령은 거부한다. 결과 기록 전 엔진이 재시작되면 다시 실행될 수 있다 ([DESIGN §12.4](design/12-roles.md#124-maestro)).

## 5. 후속 Goal

Maestro가 한다. 사람은 `MAESTRO` 절과 `/run`을 보고 `task tell`로 지시한다. 모든 Task가 `done`이면 사람은 6절의 사용 확인과 마무리를 한다.

## 6. 사용 확인과 마무리

> Task는 main에서 구현하고 후보 gate·독립 리뷰 뒤 main에 병합된다. 엔진은 fetch → 필요하면 병합 tree gate → 검증 기록 → non-force push → 성공한 merge run 결과 저장 → done 순서를 지킨다 ([DESIGN §4.3-6](design/04-execution.md#43-6-merge)). 충돌·병합 tree gate 실패는 해당 Task의 round가 푼다. 여러 Task짜리 Goal은 마지막 `goal-review`에서 전체 목적·설계와 Task 간 정합성을 검토한다. 2~5는 사람의 주기 확인이며 Task 병합 조건이 아니다.

1. `theora gate` exit 0. 원문을 증거에 넣는다.
2. `theora ui`를 터미널 탭에서 띄우고 브라우저로 `http://127.0.0.1:7470/`: Task 표·log 하나·`/usage`를 확인하고 스크린샷.
3. `theora usage <goal>` 원문. 캐시 적중이 0이면 사용량 경로 결함 후보다.
4. provider 거부는 run에 기록된 상태·본문으로 확인하고, 문서와 다르면 현재 동작에 맞춰 DESIGN을 고친다. 코드 결함이면 후속 Goal로 다룬다.
5. 증거 경로 `.theora/evidence/<goal>/`: 환경, 결과 요약, `status`, 사용량, 개입 기록, 결정, 드러난 제품 문제, 넘긴 것.
6. 콘솔 Goal 카드의 issue 링크·Task 진행과 `theora status`의 Task 상태를 확인한다. `goal-review`를 포함한 모든 Task의 done과 Goal `done`으로 완료를 확인한다. 마지막 Task 뒤 엔진이 issue를 닫으며, `issue_close_failed` 안내가 있으면 사람이 직접 닫는다.
7. **새 컨텍스트의 reviewer**가 [REVIEW-PROTOCOL](REVIEW-PROTOCOL.md)대로 리뷰한다. 리뷰 독립성은 계정이 아니라 컨텍스트다. 마지막 `goal-review`는 슬롯 밖 Goal review run이 먼저 돈다. pass면 attempt·worktree·merge 없이 바로 done이고, 지적이면 그 Task의 round 1 `# Findings`부터 수정·gate·독립 리뷰·main 병합한다. 충돌·gate 실패·리뷰 지적은 해당 Task의 round가 풀며 다른 Task·Goal은 계속 진행한다. 한도 도달은 사람이 확인한다.
8. 사용자의 병합 **상시 위임**은 유지한다. 설계 발행·Task의 main 병합·Goal review는 엔진 몫이다. 사람이 직접 main에 push하거나 PR을 먼저 병합하여 gate·리뷰를 우회하지 않는다. 엔진이 막히면 상태와 원인을 8절에 적는다.

## 7. 하지 않는 것

토큰 값 읽기·출력, 브라우저 로그인 대행, 사용자 데이터·stash·worktree·DB·salvage 삭제, `main` 직접 push(엔진의 Task 병합·설계 commit non-force push만 예외), force push, `events` 수정, 같은 원인으로 `retry` 3회, 5절 밖의 코드 수정, 1절의 네 값 밖의 설정 변경.

## 8. 보고 (사용자가 돌아왔을 때)

```text
## 결과
<issue 링크와 Goal 완료·Task main 병합 여부, 또는 어디서 멈췄는지 한 줄>
## 상태
<theora status 원문>
## 개입 기록 (시각순)
- <시각> <task> <관측> → <명령 또는 커밋> → <결과>
## 세션이 내린 결정
- <task>: <질문 또는 공백> → <결정> (근거)
## 사용량
<theora usage 원문>
## 사용자 몫으로 남은 것
- <브라우저 로그인·병합 등, 없으면 "없음">
```
