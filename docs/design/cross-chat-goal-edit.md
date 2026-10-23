# 다른 대화가 등록한 Goal을 고칠 수 있게 한다 (cross-chat-goal-edit)

어느 대화에서든 이미 등록된 Goal과 같은 id로 초안을 저장해 리뷰를 거쳐 등록하면 새 Goal을 추가하지 않고 그 Goal을 갱신한다. 설계자는 `theora goal show <goal>`로 현재 카드를 읽고 이어서 고친다.

## 0. 결과

**원래 요청.** A 대화에서 B 대화가 등록한 Goal을 수정할 수 있게 하고 싶다.

**사람이 정한 것.**
- 고칠 Goal은 같은 id로 초안을 저장해 지정한다. 화면 변경은 없다.
- 두 대화가 번갈아 고치면 마지막 등록이 이긴다. 판본을 비교해 거부하지 않는다.
- 설계자가 현재 카드를 보도록 읽기 전용 `theora goal show <goal>`을 더한다.

**결과(관찰 가능한 상태).**
- 등록된 Goal X와 같은 id의 초안을 어느 대화에서든 리뷰 PASS 뒤 등록하면 Goal X가 갱신된다. 새 Goal은 생기지 않는다. 갱신 규칙은 지금 같은 대화에서 재등록할 때와 같다. 카드에서 빠진 Task와 의존은 그대로 남는다. 완료된 Goal이나 Goal review를 시작한 Goal의 거부 사유도 같다.
- 등록한 대화의 초안만 Goal X에 연결된다. 다른 대화의 초안 행(판본·본문·연결·등록 run)과 대화 기록은 바뀌지 않는다.
- 다른 Goal 변경보다 먼저 저장·PASS한 초안도, 다시 저장하거나 리뷰하지 않고 나중에 등록하면 그 내용이 이긴다. 이미 등록한 같은 판본을 다시 등록하는 것은 지금처럼 거부된다.
- 예약·비교 Goal(`theora-` 접두)은 초안으로 갱신되지 않는다. 지금처럼 등록이 실패한다.
- `theora goal show <goal>`은 저장된 Goal을 `theora goal add` 입력 형식의 JSON으로 출력한다. DB는 읽기 전용 연결로만 열어 DB 생성·schema 보충·run model 보충을 포함해 아무것도 쓰지 않는다. DB가 없거나 schema가 읽기를 지원하지 않으면 출력 없이 실패하고 파일·표를 만들지 않는다.

**확인 방법.**
- 리뷰 전 필수 — 소유: 구현자. 환경: attempt worktree. 증거: 엔진이 기록한 후보 gate(affected 패키지 테스트). 다음 계약 테스트가 후보 revision에서 통과해야 한다.
  - `go test ./core/store -run ^TestDesignDrafts$ -count=1`: 다른 대화의 갱신, 먼저 PASS한 초안의 나중 등록 우선과 같은 판본 재등록 거부, 완료 Goal 거부, `theora-` Goal 거부(§8 Task 1).
  - `go test ./core/engine -run ^TestChatTurn$ -count=1`: save_draft 경고(§8 Task 1).
  - `go test ./cmd/theora -run ^TestGoalCommands$ -count=1`: `goal show` 출력·거부와 읽기 전용(없는 DB 미생성, 지원하지 않는 schema 불변)(§8 Task 2).
  - 설계자가 이 세 명령을 현재 main(2026-10-23 확인)에서 실행해 모두 exit 0을 봤다. 새 하위 사례는 아직 없다.
- 착륙 뒤 운영 관찰 — 소유: 사용자. 환경: 실제 콘솔. 결과: 한 대화가 등록한 Goal을 다른 대화에서 `theora goal show`로 읽고, 같은 id 초안을 등록한다. 보드의 제목·Task가 바뀌고 다른 대화의 초안 칸은 그대로인지 확인한다. 증거: 그 Goal 로그에 남은 `Goal 갱신`(update_goal) note의 changed·before.

## 1. 부족한 것

1-1. 등록 쓰기는 초안에 연결된 Goal이 없으면 항상 새 Goal을 추가한다(`core/store/design_goal.go:17-18`). 연결은 `registerDesignDraft`가 자기 대화의 초안 행에서만 읽는다(`core/store/design_reviews.go:204`, `:214`). 연결이 `(chat_id,id)` 행마다 따로 있어서(`core/store/design_drafts.go:39-43`) 다른 대화의 같은 id 초안은 연결이 비어 있다. 그 결과 `AddGoalTx`의 id 중복으로 실패하고 `UpdateGoalTx` 경로(`design_goal.go:20-24`)로 가지 않는다. 콘솔 직접 등록(`core/store/design_ready.go:99`)과 리뷰 뒤 등록(`core/store/design_reviews.go:133`)이 모두 이 함수를 쓰므로 고칠 곳은 한 군데다.
1-2. 지금은 추가만 하므로 `theora-` 접두 Goal과 같은 id도 중복 오류로 막힌다. 예약 Goal은 `core/store/design_chats.go:14`의 `reservedGoals`, 비교 Goal은 `cmd/theora/console_compare.go:151`의 `theora-compare-`다. 갱신 경로를 열면 이 Goal들이 초안으로 바뀔 수 있으므로 같은 경계를 규칙으로 두어야 한다(제안).
1-3. save_draft 경고는 `warning: Goal <id> is already registered`뿐이다(`core/engine/designer.go:550-551`). 등록하면 그 Goal이 갱신된다는 사실을 알려 주지 않는다.
1-4. DESIGN은 갱신을 같은 대화의 연결된 초안으로만 적는다. §20.5 `docs/core/design/20-design-chat.md:95`, `:97`, §20.6 `:130`, `:138`, §20.9 `:172`가 해당한다.
1-5. 저장된 카드를 읽는 명령이 없다. Goal 명령은 add·update·close·issue·stop·start뿐이다(`cmd/theora/main.go:160`, `cmd/theora/tasks.go:32-56`, `docs/core/design/10-cli.md:18-26`). 설계자 packet의 Goals에는 id·제목·Task 상태만 들어간다(`docs/core/design/20-design-chat.md:82`). 그래서 Task spec·touches·allowed·brief·deps를 정확히 이어 고칠 수 없다.
1-6. 설계자 계약은 id 충돌을 피하고 기존 Goal을 덮지 말라고 한다(`roles/designer/agent.md:92`). 갱신은 연결된 초안에서만 된다고 적혀 있다(`roles/designer/agent.md:118`, `roles/designer/tools.md:15`).
1-7. 계약 목록 문장에 새 약속이 없다. `docs/core/TESTS.md:208`(DesignDrafts), `:124`(ChatTurn), `:252`(GoalCommands)가 해당한다.
1-8. 기존 DB 명령 경로는 읽기 명령에도 쓰기 연결을 쓴다. `databaseCommand`는 명령 분기 전에 `store.Open`을 부른다(`cmd/theora/tasks.go:17-18`). `store.Open`은 DB 디렉터리를 만들고(`core/store/store.go:36`) schema와 열 보충을 적용하며(`:47-61`) 열 때마다 최근 종료 run의 빈 model을 채운다(`:127-133`). 그래서 `goal show`를 이 경로에 넣으면 읽기 전용 약속을 지킬 수 없다.

재사용할 기존 동작(관찰):
- `designGoalUpdate`는 카드를 patch로 바꾼다. 빠진 Task·deps를 지우지 않고 저장에 없는 deps만 `add_deps`로 보낸다(`core/store/design_goal.go:28-78`).
- `UpdateGoalTx`는 완료 Goal(`core/store/goal_land.go:29`)과 Goal review 시작 뒤 추가(`core/store/goal_update.go:422`)를 거부한다.
- 등록 준비는 PASS run의 판본이 그 초안의 등록 판본과 다를 때다(`core/store/design_ready.go:56-63`). Goal 변경 시각을 보지 않으므로 다른 대화의 갱신 뒤에도 먼저 PASS한 미등록 판본은 준비로 남는다. 같은 판본을 다시 등록하면 `ErrDesignNotReady`다(`:96-97`).
- `store.OpenReadOnly`는 있는 일반 파일만 `mode=ro`·`query_only`로 열고, 없는 파일은 만들지 않고 실패하며, 필요한 열이 없으면 `ErrReadSchemaUnsupported`로 닫는다(`core/store/read.go:16-56`, DESIGN §5.2 `docs/core/design/05-storage.md:202`). 콘솔 출처 조회가 이미 이것을 쓴다(`cmd/theora/console_projects.go:128`). 읽기 schema는 goalColumns·taskColumns(brief·allowed 포함)·task_edges를 검사한다(`core/store/read.go:59-62`).
- 읽기에는 `Store.Goal`(`core/store/seq.go:160`), `Store.Tasks`(`core/store/tasks.go:164`), `Store.Edges`(`core/store/tasks.go:290`), `Store.Goals`(예약 Goal 제외, `core/store/tasks.go:273`), `resolveGoalArg`(`cmd/theora/seq.go:67`)를 쓴다. 모두 SELECT만 한다.

## 2. 등록 대상 판정 (core/store)

1. `writeDesignGoal`은 카드를 `ParseGoalSpec`으로 검사한 뒤 같은 transaction에서 카드 id의 Goal 행이 있는지 본다. 행이 있고 id가 `theora-`로 시작하지 않으면 `designGoalUpdate` → `UpdateGoalTx(by="designer")`로 갱신한다. 그 밖에는 `AddGoalTx`로 추가한다. 초안 행의 `goal_id` 인자로 경로를 고르지 않는다. 초안 id와 카드 id는 같으므로, 연결된 초안은 지금과 같이 갱신된다.
2. `theora-` 판정은 store의 함수 하나에 둔다. 경고(§3)도 그 함수를 쓴다. 예약 Goal(`reservedGoals`)과 비교 Goal 모두 이 접두다.
3. 성공하면 기존 UPDATE(`design_reviews.go:217`)가 **등록한 대화의 초안 행**에만 goal_id·registered_at·registered_run을 기록한다. 다른 대화의 행은 읽지도 쓰지도 않는다.
4. 동시 등록은 writer transaction이 직렬화한다. 먼저 끝난 등록이 Goal을 만들면 뒤의 등록은 그 행을 보고 갱신한다. 판본·변경 시각 비교는 하지 않는다(마지막 등록이 이김). 등록 준비 판정(§20.6)도 바꾸지 않으므로, 다른 대화가 Goal을 바꾸기 전에 PASS한 미등록 판본은 다시 저장·리뷰하지 않아도 등록할 수 있고 그 값이 최종값이 된다. 같은 판본의 두 번째 등록은 기존 준비 판정과 `design_draft_register_once`로 거부된다. 덮인 값은 `update_goal` note의 before에 남는다(§10.4).
5. 실패 경로는 그대로다. `goal_completed`·`review_started`·`deps_changed`·`done_task_changed` 거부와 `design_draft_register_once` abort는 Goal 쓰기와 초안 연결을 함께 되돌리고 사유를 기존 안내로 남긴다(§20.6). `theora-` 접두 id는 추가 경로로 가서 지금처럼 id 중복으로 실패한다.

## 3. save_draft 경고 (core/engine)

`designWarnings`(`designer.go:539`)가 `Store.Goals`에서 등록된 같은 id를 찾으면 다음과 같이 경고한다. `Store.Goals`는 예약 Goal을 빼므로 `theora-` 경고는 비교 Goal에만 나온다.
- 갱신 가능한 id: `warning: Goal <id> is already registered; registering this draft updates it (omitted Tasks and deps stay)`.
- `theora-` 접두: `warning: Goal <id> is already registered and cannot be updated by a draft`.

다른 대화의 같은 id 초안 경고(`designer.go:597-618`)와 미등록 선행 경고는 그대로다.

## 4. `theora goal show <goal>` (cmd/theora)

1. 인자는 하나이고 플래그는 `--project`만 받는다(`flagAllowed` 기본값, `main.go:226`). Goal 인자는 `resolveGoalArg`로 slug 또는 프로젝트 접두 번호를 받는다(§10.1). §10.1의 접두 번호를 받는 명령 목록에 `goal show`를 더한다.
2. 연결 경계: `dispatch`가 `config.Load` 뒤, `databaseWithCompare`(`main.go:269`)에 닿기 전에 `goal show`를 새 파일 `cmd/theora/goal_show.go`의 함수로 보낸다. 이 함수는 `<project>/.theora/data/core.sqlite3`를 `store.OpenReadOnly`로만 연다. `databaseCommand`와 `store.Open`을 거치지 않으며, 이 명령 경로에서 쓰기 opener를 부르지 않는다. `cmd/theora/tasks.go`는 바꾸지 않는다.
3. 열기 실패: DB 파일이 없으면 `OpenReadOnly`의 오류로 exit 1이다. `.theora/data` 디렉터리와 DB 파일을 만들지 않는다. 필요한 열이 없으면 `ErrReadSchemaUnsupported`를 담은 오류로 exit 1이며 schema를 보충하지 않는다. 두 경우 모두 stdout은 비어 있다.
4. 해석한 id가 `Store.Goals` 목록(예약 Goal 제외)에 없으면 `unknown goal <입력>`과 exit 2로 끝나며 stdout은 비어 있다. 번호 인자 오류는 기존 규칙을 따른다.
5. stdout에 JSON object 하나를 2칸 들여쓰기와 끝 줄바꿈으로 쓴다.
   - 키 순서는 `id, title, summary, spec, design, tasks`다.
   - Task는 표시 번호(seq) 순서이고 키는 `id, title, spec, deps, touches`, 값이 있을 때만 `allowed`, 저장된 brief가 있을 때만 `brief`(저장 원문 object)다.
   - `deps`는 그 Task가 받는 edge다. 같은 Goal은 Task id, 다른 Goal은 `<goal>/<task>`이며 정렬해서 쓴다. 자동 `goal-review`도 저장된 그대로 포함한다.
   - 출력은 `ParseGoalSpec`을 통과하는 §10.3 형식이다.
6. 엔진을 깨우지 않는다. 연결은 함수가 끝날 때 닫는다.

## 5. 설계자 계약과 문서

- `roles/designer/agent.md:92`, `:118`과 `roles/designer/tools.md:15`를 다음 내용으로 바꾼다.
  - 기존 Goal을 고치는 요청이면 `theora goal show <goal>`로 현재 카드를 읽고 그 카드에서 시작한다.
  - 같은 id 초안의 등록은 어느 대화에서든 그 Goal을 갱신한다.
  - 빠진 Task·deps는 남는다. done Task 변경과 Goal review 시작 뒤 추가는 거부된다. `goal-review`는 카드에서 빼도 남는다.
  - 새 Goal을 의도했다면 등록된 id와 겹치지 않게 한다.
- DESIGN은 해당 Task가 현재 동작으로 고쳐 쓴다.
  - Task 1: §20.5(`20-design-chat.md:95`, `:97`), §20.6(`:130`, `:138`), §20.9(`:172`).
  - Task 2: §10.1 표와 접두 번호 명령 목록(`10-cli.md:18-26`, `:48`), §10.4.
- `docs/core/TESTS.md`의 DesignDrafts·ChatTurn(Task 1)과 GoalCommands(Task 2) 문장에 새 약속을 더한다. 새 top-level Test는 만들지 않고 기존 계약 테스트의 하위 사례로 더한다(§3.3).

## 6. 경계

- 이 Goal은 store·engine·CLI·역할 계약만 바꾼다. 콘솔 화면과 HTTP 경로는 바꾸지 않는다.
- 새 표·열·역할·도구를 더하지 않는다. 갱신 판정은 등록 transaction 안의 행 존재와 고정된 `theora-` 접두 규칙뿐이다.
- `goal show`의 읽기 전용은 기존 `store.OpenReadOnly`(DESIGN §5.2)로 지킨다. 새 opener나 store 읽기 함수를 더하지 않는다.

## 7. 하지 않는 것

7-1. 오래된 초안 등록 거부(판본·변경 시각 비교). 사람이 마지막 등록 우선을 골랐다.
7-2. 콘솔의 `Goal 가져오기` 화면·API와 `goal show`의 HTTP 경로.
7-3. Task 삭제·기존 deps 삭제. 지금의 `goal update` 규칙(§10.4)을 그대로 따른다.
7-4. 다른 대화의 초안 행 갱신, 다른 대화로의 알림이나 연결 표시.
7-5. 설계자 packet의 Goals 절에 카드 본문 싣기.
7-6. 예약·비교(`theora-`) Goal을 초안으로 고치는 경로.
7-7. `status`·`log` 등 다른 읽기 명령을 읽기 전용 연결로 옮기는 일. 지금 `store.Open`을 쓰는 것은 이 Goal에서 고치지 않는다.

## 8. Task

1. **`same-id-update` — 같은 id 초안 등록을 기존 Goal 갱신으로 한다** (약 200줄) — §2·§3·§5. 부족한 것: 1-1, 1-2, 1-3, 1-4, 1-7(DesignDrafts·ChatTurn 문장).
   - 완료 조건 테스트: `TestDesignDrafts`의 새 하위 사례 `CrossChatUpdate`가 아래 순서로 (a)~(d)를 단언한다.
     - (a) 대화 B가 Goal `g`(Task `a`)를 revision 1로 PASS 뒤 등록한다. 이어 B가 제목을 `B2`로 바꾼 revision 2를 저장하고 PASS만 받는다(등록하지 않음). 그 뒤 대화 A가 같은 id로 제목을 `A`로 바꾸고 Task `b`만 담은 초안을 PASS 뒤 `RegisterReadyDesign`으로 등록한다. 등록은 성공한다. Goal `g`의 제목은 `A`이고 Task는 `a`(저장값 그대로)·`b`·자동 `goal-review`다. A 초안 행은 goal_id=`g`, registered_run=A의 PASS run이다. B 초안 행의 revision(2)·body·goal_id·registered_run(B revision 1의 PASS run)은 A 등록 전과 같다.
     - (b) B가 revision 2를 다시 저장하거나 리뷰하지 않고 그 PASS로 `RegisterReadyDesign`(B, `g`, 2)을 부르면 성공하고, Goal 제목은 `B2`, Task `b`는 남는다. A 초안 행은 바뀌지 않는다. 같은 호출을 한 번 더 하면 `ErrDesignNotReady`로 거부되고 Goal 행은 바뀌지 않는다.
     - (c) 모든 Task가 done인 Goal `h`에 대한 A 초안 등록은 `goal_completed` SpecError로 거부된다. Goal `h`, 그 Task, A 초안 행(goal_id 빈 값, registered_run NULL)은 바뀌지 않는다.
     - (d) id가 예약 Goal `theora-designer`인 초안의 등록은 실패하고 그 Goal 행은 바뀌지 않는다.
     - `TestChatTurn`의 `DraftCollision`에는 등록된 Goal `sample`이 있을 때 save_draft 결과가 `registering this draft updates it`를 포함하는 사례를 더한다.
   - 변경 허용 경로: core/store/design_goal.go, core/store/design_reviews.go, core/store/contract_design_drafts_test.go, core/engine/designer.go, core/engine/contract_designer_test.go, docs/core/design/20-design-chat.md, docs/core/TESTS.md.
   - touches: core/store/design_goal.go, core/store/design_reviews.go, core/engine/designer.go, docs/core/design/20-design-chat.md, docs/core/TESTS.md.
   - deps: 없음.

   brief — 왜: 등록 경로가 연결 없는 초안을 항상 추가해 다른 대화에서 같은 Goal을 고칠 수 없다. 무엇을: 같은 id의 등록된 일반 Goal이 있으면 어느 대화의 초안이든 그 Goal을 갱신하고, 먼저 PASS한 초안도 나중에 등록하면 이기며, 경고로 알린다. 어떻게: writeDesignGoal이 transaction 안에서 Goal 행과 `theora-` 접두를 보고 기존 designGoalUpdate·UpdateGoalTx 또는 AddGoalTx를 고르고, 등록 준비 판정은 바꾸지 않는다.

2. **`goal-show` — 등록된 Goal 카드를 읽기 전용으로 출력한다** (약 230줄) — §4·§5. 부족한 것: 1-5, 1-6, 1-7(GoalCommands 문장), 1-8.
   - 완료 조건 테스트: `TestGoalCommands`의 새 하위 사례 `GoalShowPrintsCard`와 `GoalShowReadOnly`가 아래를 단언한다.
     - `GoalShowPrintsCard` 준비: 교차 선행 `other/x`·allowed·brief·summary·design이 있는 두 Task Goal `g`를 등록한다.
     - `theora goal show g`와 `theora goal show <접두>-<seq>`는 모두 exit 0이고 stdout이 같다.
     - 그 출력은 `graph.ParseGoalSpec`을 통과한다. Goal의 title·summary·spec·design과 Task의 seq 순서·title·spec·deps(같은 Goal은 id, 다른 Goal은 `<goal>/<task>`)·touches·allowed·brief가 저장값과 같다. allowed·brief가 없는 Task에는 그 키가 없다.
     - 없는 slug와 예약 Goal `theora-designer`는 exit 2이고 stdout이 비어 있다. 인자 0개·2개도 exit 2다.
     - 실행 전후 goals·tasks·task_edges 행과 events 수가 같다.
     - `GoalShowReadOnly` (쓰기 opener를 쓰면 실패하는 사례): ① 설정은 있고 `.theora/data/core.sqlite3`가 없는 프로젝트에서 `theora goal show g`는 exit 1·빈 stdout이고, 실행 뒤 그 DB 파일이 없다. ② `CREATE TABLE goals(id TEXT)` 하나만 있는 DB 파일에서는 exit 1이고 오류가 `ErrReadSchemaUnsupported`를 담으며 stdout이 비어 있고, 실행 전후 `sqlite_master`의 이름 목록이 같다.
   - 변경 허용 경로: cmd/theora/goal_show.go, cmd/theora/goal_show_contract_test.go, cmd/theora/contracts_test.go, cmd/theora/main.go, docs/core/design/10-cli.md, docs/core/TESTS.md, roles/designer/agent.md, roles/designer/tools.md.
   - touches: cmd/theora/goal_show.go, cmd/theora/main.go, docs/core/design/10-cli.md, docs/core/TESTS.md, roles/designer/agent.md, roles/designer/tools.md.
   - deps: same-id-update.

   brief — 왜: 설계자가 기존 Goal의 Task spec·경로·deps를 볼 수 없어 갱신 카드에서 내용이 빠지거나 바뀌고, 기존 DB 명령 경로는 읽기에도 DB를 만들고 schema를 보충한다. 무엇을: `theora goal show`가 저장 카드를 goal add 형식 JSON으로 출력하되 아무것도 쓰지 않고, 설계자 계약이 이를 써서 같은 id로 갱신하게 한다. 어떻게: dispatch가 databaseCommand 전에 goal show를 분기해 store.OpenReadOnly로 열고 resolveGoalArg·Store.Goals·Goal·Tasks·Edges로 읽어 출력하며 역할 계약 문장을 고친다.
