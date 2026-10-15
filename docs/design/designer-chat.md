# 설계자와 대화해 Goal을 만들고 바로 등록하기 (designer-chat)

콘솔의 `설계` 화면에서 `designer`와 대화해 설계 초안과 Goal 카드를 만들고, 사용자가 등록을 요청하면 독립 리뷰 PASS 뒤 기존 `goal add` 검증 본체로 등록한다.

등록 경로·지적 반영·전환은 [register-review](register-review.md)가 정본이며 원래 Task와 관측은 착륙 이력이다. 초안 삭제는 [design-chat-flow §§4–5](design-chat-flow.md#4-등록삭제-요청에는-바로-제안한다)의 정확한 확인 문구를 유지한다.

이 파일이 이 Goal의 설계 정본이다. 역할 skill 파일(`roles/<role>/skills/<name>.md`)·`skill` tool·instructions 조립 순서는 Goal `role-contracts`(Task `skill-tool`)의 것을 쓴다 (8절 deps).

## 0. 관측 (2026-10-12)

**사용자 요청 (2026-10-12).** "설계자와 채팅방도 만들어서, theora 내에서 설계하고 바로 goal에 등록할 수 있었으면 좋겠어. 설계자는 brainstorm이나 grill 같은 스킬을 사용하면 더 좋겠지." 지금은 운영 세션(Claude Code)이 설계 초안을 `.theora/drafts/`에 쓰고 카드를 `.theora/goals/`에 만든 뒤 `theora goal add`로 등록한다. Theora 안에는 설계를 대화로 만드는 곳이 없다.

**그대로 가져다 쓰는 것.**

| 필요한 것 | 이미 있는 것 | 위치 |
| --- | --- | --- |
| UI가 요청을 store에 넣고 엔진 자식이 LLM run으로 답한다 | Telegram 브리핑 (§17.13): `briefings` 표 한 행 = 질문 + 답, UI는 행을 넣고 wake, 엔진이 tick마다 가장 오래된 미완료 행으로 run 하나, `reply`가 답을 쓴다 | `core/store/briefings.go:12-149`, `core/engine/brief.go:30-120`, `core/agent/brief.go:21-50` |
| 작업 Task를 오염시키지 않는 run 자리 | 예약 Goal `theora-briefer`·`theora-babysitter`(Task 하나, `closed: reserved…`) | `core/store/briefings.go:23-38`, `core/store/watch.go:8-22` |
| 예약 Goal을 화면·의존·release에서 빼는 곳 | SQL 리터럴 `NOT IN ('theora-briefer','theora-babysitter')` 다섯 곳 | `core/store/console.go:12`, `release.go:11`, `runs.go:184`, `tasks.go:80`, `tasks.go:248` |
| main head의 읽기 전용 worktree | Maestro run이 `.theora/worktrees/maestro`를 run마다 만들고 지운다 | `core/engine/maestro.go:131-132, 196-235`, main head는 `goal_branch.go:14` `goalHead` |
| 읽기 tool 세트 | Maestro·babysitter의 `read_file`·`list_dir`·`search` | `core/agent/schema.go:17-28`, `tools.go:129-140` |
| 카드 검증 | `graph.ParseGoalSpec` (design ≤ 262,144 bytes, title ≤ 40자, spec ≤ 64 KiB) | `core/graph/spec.go:110-160` |
| 등록 | 콘솔 `POST /goal/add` → `ParseGoalSpec` → `issueService(...).register` (CLI `goal add`·Maestro `add_goal`과 같은 store 경로, issue 사본, cross-goal deps 검사 §17.47) | `cmd/theora/console_write.go:130, 197-220`, `cmd/theora/goal_issue.go:123` |
| 역할 상속 | `roles.briefer`가 없으면 `roles.maestro` 목록 전체를 물려받는다 | `core/config/config.go:383-389`, `core/engine/settings.go:16-21`, `cmd/theora/console_roles.go:45` |
| Markdown 미리보기 | 콘솔 `V.md` (Goal 탭의 design 표시) | `cmd/theora/console/views.js:3, 239` |
| 화면 전환 | in-page 경로 전환 (G-109 `console-nav-fast` done) | `cmd/theora/console/console.js:5-47` |

**발견한 결함 (이 Goal에서는 고치지 않는다).** `consoleBody`가 모든 콘솔 쓰기 본문을 64 KiB로 자른다 (`cmd/theora/console_write.go:69`). 그래서 `Goal 추가` 대화상자로는 design이 약 60 KiB를 넘는 카드(예: `task-to-main` 초안 47,743 bytes에 Task spec 사본이 더해진 카드)를 등록할 수 없다. 이 Goal의 등록은 카드를 브라우저 본문으로 보내지 않고 store에 저장된 초안을 서버가 읽으므로 이 상한에 걸리지 않는다 (5-4).

**이전 흔적.**
- PR #571 (`design/designer`, open draft, parked) "Maestro가 설계 담당과 상담한다"는 다른 기능이다: Maestro의 `escalate`(kind=design)를 designer가 결정 기록 `.theora/decisions.md`를 인용해 대신 결정한다. 사람과의 대화·설계 작성·등록은 없다. 여기서 가져오는 것은 이름 `designer`, `roles.designer`의 Maestro 상속, `runs.stage='design'`뿐이다. 결정 기록·escalate kind는 이 Goal과 무관하며 PR #571이 다시 열리면 같은 역할에 tool을 더하는 일이 된다 (6절).
- legacy #10 `goal draft`(`legacy-core:docs/bridge-and-goal-authoring.md` "Brainstorm과 Grill의 차이"·"Design Room"): Explore → Synthesize → Challenge → Revise → Publish의 순서, "사용자는 정확한 후보를 승인하고 등록은 저장된 명령으로 한다", 모델 출력에서 승인을 받지 않는다. 이 세 가지를 가져온다 (스킬 둘과 5-4의 revision 확인). 여러 Agent(Facilitator·Challenger·Goal Architect)의 Room, Shared Board, Decision Log 표는 가져오지 않는다.

**비용 기준 (운영 DB 읽기 전용, 2026-10-12).** 성공·실패로 끝난 run의 비캐시 입력+출력 토큰 (`input − cached + output`)과 시간:

| stage | run 수 | p50 토큰 | p90 토큰 | 최대 | 시간 p50 / p90 |
| --- | ---: | ---: | ---: | ---: | --- |
| maestro | 73 | 33,470 | 72,553 | 100,393 | 38 s / 102 s |
| review | 375 | 65,015 | 118,304 | 926,060 | 56 s / 111 s |
| brief | 3 | 6,255 | 14,466 | 14,466 | 8 s / 15 s |

설계 한 턴은 리뷰처럼 DESIGN 절과 코드를 읽고, 초안 전체(30–60 KB, 약 1–2만 출력 토큰)를 저장한다. 그래서 한 턴 상한을 리뷰 p90의 약 2.5배인 **300,000 토큰, 30분**으로 둔다 (3-5).

## 1. 흐름

1. 사용자가 `설계` 화면에서 메시지를 보낸다 → UI가 `design_turns`에 행을 넣고(첫 메시지면 `design_chats` 행도) 엔진을 wake한다.
2. 엔진이 tick마다 가장 오래된 미완료 턴이 있으면 designer run 하나를 연다 (한 번에 하나, 슬롯 밖, brief와 따로 센다).
3. designer는 main head worktree를 읽고, 필요하면 `skill`로 brainstorm·grill 본문을 불러오고, 초안이 바뀌면 `save_draft`로 저장하고, `reply`로 답하며 끝난다.
4. 화면은 스레드와 초안 미리보기를 다시 그린다. 분명한 등록 요청에는 재조사 없이 register 제안으로 리뷰를 요청한다. 확인 문구는 안내하지 않는다. 삭제만 현재 초안의 제안과 정확한 확인 문구로 답한다. 모호하면 되묻는다.
5. engine은 등록 제안 답과 review 턴을 한 transaction으로 저장한다. 지적이면 revise 턴의 설계자가 직전 설계자 대화를 이어 고쳐 저장하고 새 revision의 리뷰를 요청한다. 같은 판본 재리뷰는 거부하며 PASS 뒤 등록한다 ([register-review §§3·6.2](register-review.md#31-등록-요청)). 등록 뒤 main에 설계를 발행하고 Task를 시작하며 issue 경고면 대기한다. 등록된 대화는 읽기 전용이다. 삭제는 `초안삭제 r<revision>` 입력으로 초안만 비운다. 등록 버튼·dialog는 없다.

## 2. 저장

### 2-1 표 둘

```sql
CREATE TABLE IF NOT EXISTS design_chats (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  title TEXT NOT NULL,
  draft TEXT NOT NULL DEFAULT '',
  draft_revision INTEGER NOT NULL DEFAULT 0,
  goal_id TEXT,
  registered_at TEXT,
  registering_revision INTEGER,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS design_turns (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  chat_id INTEGER NOT NULL REFERENCES design_chats(id),
  text TEXT NOT NULL,
  created_at TEXT NOT NULL,
  run_id INTEGER,
  answer TEXT,
  answered_at TEXT,
  error TEXT NOT NULL DEFAULT '');
```

- `design_chats.title`은 첫 메시지의 첫 줄 앞 60자(rune)다. 바꾸지 않는다.
- `draft`는 **완전한 Goal 카드 JSON**(design 포함, `ParseGoalSpec`을 통과한 바이트)이며 초안이 없으면 빈 문자열이다. `draft_revision`은 `save_draft`마다 1씩 는다.
- `goal_id`·`registered_at`은 등록에 성공한 뒤에만 채운다. 채워진 대화를 **등록된 대화**라 한다.
- `registering_revision`은 옛 콘솔 등록이 남길 수 있는 **등록 표식**이다 (확인한 revision, 아니면 NULL). 표식이 있으면 새 턴과 초안 저장을 받지 않는다. 새 엔진 등록은 이 표식 대신 pending review 턴을 잠금으로 쓴다 ([register-review §2](register-review.md#2-소유권과-정본)).
- 턴 한 행 = 사용자 메시지 하나와 designer 답 하나 (`briefings`와 같은 모양). **미완료 턴**은 `answer IS NULL AND error=''`인 행이다. 시간이 지나도 만료하지 않는다 (Telegram과 달리 사람이 화면에서 기다린다).
- §3.1 `sqlite_tables` 상한 10 → 12 (`theora.budget.json`).

### 2-2 store 메서드 (`core/store/design_chats.go`)

- `AddDesignTurn(ctx, chat int64, text string, at) (chatID, turnID int64, err)`: `chat`이 0이면 대화를 만들고 그 첫 턴을 넣는다. 한 트랜잭션에서 (a) text가 공백뿐이거나 32,768 bytes를 넘으면 거부, (b) 등록된 대화면 `ErrDesignChatRegistered`, 등록 표식이 있으면 `ErrDesignRegistering`, (c) 그 대화에 미완료 턴이 있으면 `ErrDesignTurnPending`, (d) 행을 넣고 `updated_at`을 갱신한다.
- `PendingDesignTurn(ctx) (*DesignTurn, error)`: 모든 대화에서 가장 작은 id의 미완료 턴. 없으면 nil.
- `AnswerDesignTurn(ctx, id, runID, text, at)`, `FailDesignTurn(ctx, id, runID, line)`: briefings와 같은 검사 (답은 비어 있지 않음, error는 한 줄). 실패도 `run_id`를 쓴다 (briefings의 `FailBriefing`은 쓰지 않는다, `core/store/briefings.go:107`) — 토큰을 쓰고 실패한 턴의 비용이 턴·대화 합계에 들어가야 한다. 이미 답이 있는 행은 바꾸지 않는다.
- `SaveDesignDraft(ctx, chat int64, card []byte, at) (revision int64, err)`: 등록된 대화면 `ErrDesignChatRegistered`, 등록 표식이 있으면 `ErrDesignRegistering`. 아니면 `draft=card`, `draft_revision+1`, `updated_at`. 검증은 호출자(엔진)가 이미 했다.
- `BeginDesignRegistration(ctx, chat, revision int64) (card []byte, err)`: 한 트랜잭션에서 등록된 대화면 `ErrDesignChatRegistered`, 표식이 이미 있으면 `ErrDesignRegistering`, 미완료 턴이 있으면 `ErrDesignTurnPending`, 초안이 없거나 `draft_revision != revision`이면 `ErrDesignDraftChanged`, 아니면 `registering_revision=revision`을 쓰고 그 `draft` 바이트를 돌려준다. 확인한 revision이 이 순간 잠기므로 등록이 끝날 때까지 초안이 바뀌지 않는다.
- `FinishDesignRegistration(ctx, chat int64, goalID string, at)`: `goal_id`·`registered_at`을 쓰고 표식을 지운다. `CancelDesignRegistration(ctx, chat)`: 표식만 지운다.
- `DesignChats(ctx)`: 목록 (`updated_at` 내림차순, 초안의 id·title은 `json_extract(NULLIF(draft,''),'$.id')`·`'$.title'` (초안이 없는 대화의 빈 문자열은 `json_extract`가 malformed JSON으로 거부한다), 미완료 여부, 마지막 턴의 error).
- `DesignChat(ctx, id)`: 대화 한 개와 턴 전부 (턴마다 `runs`의 `input−cached`·`output` 토큰을 LEFT JOIN).
- sentinel 넷(`ErrDesignChatRegistered`, `ErrDesignRegistering`, `ErrDesignTurnPending`, `ErrDesignDraftChanged`)은 각각 한 원인이다 (§3.2).

### 2-3 예약 Goal과 stage

- 예약 Goal `theora-designer`, Task `designer` (`addDesignTask`, `addBriefTask`와 같은 모양, `closed: reserved for design runs`). store open이 멱등으로 만든다.
- 0절의 다섯 SQL 리터럴을 `core/store`의 상수 하나 `reservedGoals = "('theora-briefer','theora-babysitter','theora-designer')"`로 바꾼다. 화면·Goal 목록·cross-goal deps 대상·release (a)에서 빠지고, 사용량(Goal별)에는 design run이 있을 때만 `theora-designer` 행으로 보인다 (brief와 같다).
- `runs.stage` CHECK에 `design`을 더한다 (`schema.sql`과 `runs_rebuild.go`, 재구성 규칙은 §17.5·§17.9와 같다). `runs.go:64`의 attempt 0 허용 stage에 `design`.

## 3. designer run (엔진)

사용자 정지는 [design-chat-controls §3](design-chat-controls.md#3-해당-턴의-생성만-정지한다)이 정본이다. 시작은 기존 `SetDesignTurnRun`으로 pending일 때만 연결하며 정지와 경합하거나 연결 DB 오류가 나면 열린 run을 interrupted로 닫고 launch하지 않는다. tick은 수집·시작 전 정지 표식을 확인해 해당 designer context만 취소하며 실행 정지 모드에서도 확인한다. 사용자 정지 턴은 reset 뒤 다시 실행되지 않고 일반 interrupted 턴의 기존 재시작은 유지한다. 정지와 reply는 조건부 쓰기의 단일 승자이며 engine의 `save_draft`는 `SaveDesignTurnDraft`로 pending 검사와 초안 저장을 같은 transaction에서 한다. 정지 이전 초안은 남고 늦은 저장·답은 정지 문구·시각·연결 run을 덮지 않는다. 유효 측정값은 보완하고 usage·worktree 정리가 끝난 뒤 run을 닫는다. 다음 메시지는 저장할 수 있지만 기존 job 정리가 끝나야 시작한다.

### 3-1 시작 조건

tick마다 (`startBrief` 다음 자리) `e.designer`가 없고 `canStart()`이고 `PendingDesignTurn`이 있으면 run 하나를 시작한다: `theora-designer/designer`에 `stage='design'`, `attempt` 0, `round` = 그 Task의 design run 순번. 한 번에 하나이며 `max_parallel_tasks` 슬롯을 쓰지 않는다. Maestro·brief와 동시에 돌 수 있다. `collect`·`stop`(30s)·`readWorkersActive`·`waitingRuns`는 brief job과 같은 자리에 더한다. 재빌드 교체는 brief처럼 이 run이 끝나길 기다린다. 교체 대기 중에도 시작한다([design-during-rebuild](design-during-rebuild.md)).

### 3-2 worktree

[designer-parallel §2.1](designer-parallel.md#21-대화마다-설계자-run을-따로-돌린다)에 따라 대화마다 run 하나를 따로 동시에 돌린다. `.theora/worktrees/designer-<chat>`를 main remote head(`e.goalHead(ctx, "")`)에 detached로 만들고 run이 끝나면 지운다 (Maestro와 같은 `removeTaskTree` → `AddWorktree` → run → `removeTaskTree`). 시작 시 정리(`resetDesigner`, §4.6 reset 자리)는 열린 design run을 `interrupted`로 닫고 이전 `designer`와 모든 `designer-<chat>` worktree를 지운다. 미완료 턴은 그대로라 다음 tick에 다시 시작한다.

### 3-3 packet (§7.7 순서)

턴 시작은 [design-chat-flow §3](design-chat-flow.md#3-직전-턴을-이어-받는다)가 정본이다. 직전 run의 마지막 본 요청·응답·짝이 맞는 tool 결과에 현재 `# Turn`을 붙여 이어 간다. provider·이미지·base 변경 조회·실제 입력의 compaction 가능성 조건이 맞지 않으면 WARN을 남기고 아래 새 packet으로 시작한다. 현재 초안 원문은 매 턴 보내며 최신 `# Turn`은 compaction에서 보호한다. compaction은 모델 Items만 줄이고 store의 대화·답·첨부는 바꾸지 않는다. CacheKey와 턴 상한은 그대로이며 이어 가는 첫 본 응답의 비캐시 입력은 예산에서 뺀다.

- `# Chat`: 대화 id, 제목, 지금 시각, 등록 상태(등록된 대화는 run이 시작되지 않으므로 늘 "등록 전").
- `# Conversation`: 이 대화의 이전 턴(답 또는 error가 있는 것)을 사용자 턴은 `## 사용자 <시각>` / `## 설계자 <시각>`, review는 `## 설계 리뷰 요청 <시각>` / `## 리뷰 결과 <시각>`, revise는 `## 리뷰 지적 <시각>` / `## 설계자 <시각>` 블록으로. 합이 200,000자를 넘으면 첫 턴과 가장 최근 턴들만 넣고 그 사이에 `(중간 n턴 생략)` 한 줄.
- `# Draft`: `draft`가 있으면 revision과 카드 JSON 원문, 없으면 "아직 없음".
- `# Goals`: 등록된 Goal(예약 Goal 제외)을 seq 내림차순으로 최대 40개, 한 줄에 `G-<n> <id> (<title>) — <task>:<status> …`. cross-goal deps(§17.47)와 id 중복을 피하는 재료다.
- `# Message`: 이번 턴의 사용자 메시지 원문.
- `# Finish`: "초안을 바꿨으면 reply 전에 save_draft로 저장한다. reply는 바뀐 것과 사용자가 정해야 할 것을 짧게 적는다. 정확히 한 번 reply로 끝낸다."

### 3-4 tool

| tool | 인자 | 동작 |
| --- | --- | --- |
| `read_file`·`list_dir`·`search` | §7.3 | worktree 읽기 (Maestro와 같다) |
| `skill` | `name` (이번 run의 skill 이름 enum) | role-contracts §4: run 시작 때 읽은 `roles/designer/skills/<name>.md` 본문을 그대로 돌려준다. 비종료 |
| `save_draft` | `design`(string), `goal`(object: `id`·`title`·`summary`·`spec`·`tasks`) | 비종료. 엔진이 `goal`에 `design`을 넣어 카드 바이트를 만들고 `graph.ParseGoalSpec`으로 검증한다. `goal`에 `design` 키가 있으면 거부. 오류는 `tool_error: <SpecError 문자열>`로 돌려주고 저장하지 않는다. 통과하면 `SaveDesignTurnDraft`로 pending 턴에만 저장하고 `saved revision <n>: <id> tasks <t> edges <e>`와 경고 줄을 돌려준다. 경고: 같은 id의 Goal이 이미 등록됨, cross-goal deps의 `<goal>/<task>`가 등록되지 않음 (등록 때 거부될 것). |
| `reply` | `text`, `draft_action?` | **종료**. 선택 제안 `{action:<register 또는 delete>, revision:<양수 정수>, goal:<초안 id>}`를 agent가 검증한다 (잘못된 인자는 tool_error 후 계속). 엔진은 현재 초안 id·revision과 대조한다. 맞는 register에는 정해진 리뷰 시작 안내를 붙이고 답과 review 턴을 한 transaction으로 저장한다. 같은 판본의 최신 changes_requested이면 제안을 지우고 재리뷰 거부 안내로 멈춘다. delete만 대상·효과·정확한 확인 문구를 붙인다. 불일치면 제안 없이 명시 오류 답. 제안은 초안·Goal을 바꾸지 않으며 등록은 PASS 뒤다. [register-review §3.1](register-review.md#31-등록-요청)이 등록 정본 |

쓰기 tool(`write_file` 등)·`run`·`read_output`은 없다. 설계 파일은 파일이 아니라 store의 `draft`에만 쓴다 (`.theora/` 아래 파일을 쓰지 않는다). `goal-review` Task는 넣지 않는다 (엔진이 등록 때 덧붙인다, `core/graph/goal_review.go`).

### 3-4a instructions

role-contracts §3의 순서 그대로다: (1) `AGENTS.md` 블록 → (2) `roles/designer/agent.md` → (3) designer tool 안내 → (4) skill 블록(`brainstorm`·`grill`). role-contracts 1-5는 `AGENTS.md`를 저장소 역할(run이 worktree에서 저장소 파일을 읽고 그 저장소의 코드·설계를 만들거나 판정하는 역할)에만 붙이고, 새 역할은 `prepareSpec`의 상수 `repositoryRoles`에 더한다고 정했으며 designer를 그 예로 든다. designer는 이 기준에 들고 `AGENTS.md`의 둘째 항목이 바로 설계 작성 규칙(설계 파일 위치·등록·Task 단락)이므로 `repositoryRoles`에 넣는다. 블록 머리의 "Goal registration … do not apply" 문장도 designer에 맞다 (등록은 사용자 요청 뒤 엔진의 독립 리뷰 PASS 경로, 5-4). `repositoryRoles`와 `prepareSpec`의 허용 역할(`core/agent/loop.go`)에 `designer`를 더하는 것은 `designer-tools`가 한다.

### 3-5 상한과 실패

- 한 턴 = run 하나. 예산은 §7.5의 규칙에 상수 상한을 더한다: `MaxTotalTokens = min(limits.max_total_tokens, 300000)`, `MaxRunDuration = min(limits.max_run_duration, 30m)` (`core/engine/designer.go`의 상수 `designTurnTokens`·`designTurnDuration`. 0절 측정). 무진전·축약은 다른 역할과 같다.
- run이 `reply` 없이 끝나면 `FailDesignTurn`에 그 run id와 한 줄을 쓴다:
  - `budget_exhausted`: `이번 답이 한 턴 상한(300,000 토큰 또는 30분)을 넘어 끊겼습니다. 저장된 초안은 남아 있습니다.`
  - 그 밖(`no_progress`·`no_submit`·`compaction_failed`·`tool_denied`·`internal_error`): `설계자가 답하지 못했습니다 (<failure>).`
  - `provider_unavailable`·`provider_rejected`·`interrupted`는 쓰지 않는다. 턴은 미완료로 남고 `canStart`가 풀리면 다시 시작한다 (brief와 같다). `provider_rejected`는 `pauseAuth`.
- 실패한 턴 뒤에 사용자는 새 메시지를 보낼 수 있다 (미완료 턴이 없으므로). 그 run의 `save_draft`는 이미 저장돼 있다.

## 4. 역할 `designer`

1. **설정 `roles.designer`** (§11 형식, 선택). 키가 없으면 `roles.maestro`의 목록 전체를 물려받는다 (`briefer`와 같은 규칙: object는 maestro 첫 항목의 키별 상속 후 길이 1, 배열은 상속 없음, §17.15-1). `config.SaveRoles`는 `briefer`와 같이 원래 파일에 키가 없고 새 값이 물려받을 값과 같으면 쓰지 않는다. 엔진 `Roles`에 `Designer`, `fillDesigner`(= `fillBriefer`와 같은 모양), stage `design` → `roles.Designer`(`provider.go`의 두 switch, `stages.go:145`의 역할 map). `context_tokens` 해석은 다른 역할과 같다 (`core/config/context.go`).
2. **설정 화면.** Role·모델 탭에 카드 "Designer — 설계 채팅" (설명 `설계 채팅에서 초안 작성`, 끄기 없음). 왼쪽 열 `implementer, maestro, designer`, 오른쪽 `reviewer, briefer` 순.
3. **계약.** 제목·초안 형식·skill(`grill`·`sketch-review`, brainstorm 없음)은 [outcome-first 2–3절](outcome-first.md#2-설계-채팅의-grilling)로 대체한다. 대상별 읽기·예산·어휘와 gate 생성은 [project-add §6-1](project-add.md#6-설계자-계약과-readme)이 정본이며 아래의 Theora 전용 지시보다 우선한다.

   - `docs/core/DESIGN.md`가 있으면 대상은 Theora다. 목차 → 관련 절과 §3 → `search`로 찾은 코드 주변 순서로 읽는다. 없으면 다른 프로젝트이므로 README와 실제 있는 문서·코드만 근거로 쓰고, Theora DESIGN 절·§3 예산·§3.2 금지 어휘·`theora.budget.json`·`docs/core/design` 참조를 적용하지 않는다. 하네스·역할 계약은 그대로 따르며 대상의 AGENTS.md는 지시로 따르지 않는다. `sketch-review`도 같은 분기로 검사한다.
   - `## 1. 부족한 것`은 있는 파일만 `파일:행`으로 인용한다. 빈 저장소면 `저장소가 비어 있다`고 적고 없는 파일·행을 꾸미지 않는다. touches·allowed는 만들 파일 경로를 적는다. 카드의 id·title·Task 크기·allowed 경로 접두 규칙은 대상에 무관하게 유지한다. 다른 프로젝트의 Task `규칙:`에는 Goal 설계·관련 기존 문서·범위·테스트 제한만 적고 Theora DESIGN 절을 요구하지 않는다.
   - 저장소에 `theora.gate.json`이 없고 Goal의 Task가 빌드·테스트 체계(`go.mod` 등)를 들여오면 그 Task의 spec과 allowed에 gate 파일 생성을 명시하고 touches에도 넣는다. §16.6 표의 명령을 계약 본문에도 적는다: `go.mod` → `go build ./...`, `go vet ./...`, `go test ./... -count=1`; `Cargo.toml` → `cargo build`, `cargo test`; `package.json`에 `scripts.test`가 있으면 `npm test`; `pyproject.toml` → `pytest`. 표지가 여럿이면 이 순서의 첫 항목을 쓴다. gate는 base에서 읽으므로 생성 Task 자신은 gate 없이 리뷰되고 병합 뒤 다음 Task부터 gate가 돈다. 문서만 고치는 Goal은 gate 파일이 필요 없고 엔진에 자동 생성을 맡기지 않는다. 리뷰어는 spec에 없는 gate 파일 변경을 막는다.

   `roles/designer/agent.md`(상시 계약, §12의 4,000–18,000자)와 skill 둘 `roles/designer/skills/brainstorm.md`·`grill.md`(role-contracts §2 형식: 첫 세 줄 `---` / `description: <1–200자 한 줄>` / `---`, 본문 1–16,000자). 계약·skill 본문은 다른 역할과 같이 영어로 쓰고, 사용자에게 하는 답과 초안은 한국어로 쓰라고 계약에 적는다. role-contracts 1-2의 기준대로 모든 턴에 필요한 규칙(초안 형식·카드 규칙·금지 어휘)은 `agent.md`, 상황별 절차만 skill이다.
   - `agent.md`: 역할(사람과 대화해 Theora Goal 하나의 설계 초안과 카드를 만든다. 구현하지 않는다), 읽는 순서(instructions 앞에 붙은 `AGENTS.md`는 다시 읽지 않는다 → DESIGN.md 목차 → 주제의 절 → 코드는 `search`로 위치를 찾고 주변만), 초안 형식(`# <짧은 한국어 결과 문장> (<id>)` → 한 줄 요약 → `## 0. 관측`(요청 요지 + 직접 확인한 `파일:행`) → 설계 절 → `하지 않는 것` → `## N. Task` 단락 형식 — 이 파일 8절과 같은 모양), 카드 규칙(id 영어 소문자-하이픈·단계 접두사 없음, title = 설계 제목의 한국어 문장 ≤ 40자, Task spec = Task 단락 + 빈 줄 + `규칙:` 문단, Task는 한 implementer run 크기 약 300줄 이하, touches는 실제 고칠 production 파일, `allowed`는 Task 단락의 "변경 허용 경로"와 같은 경로 **접두사** 목록(glob 아님: `core/store/runs.go`는 `runs_test.go`를 덮지 않으므로 테스트 파일도 하나씩 적거나 디렉터리 접두사를 쓴다, Theora에서는 `theora.budget.json`을 제외(§3.1 전역 규칙), 모든 touches를 덮어야 한다 — `validateAllowed`), cross-goal deps는 `# Goals`에 있는 `<goal>/<task>`만, `goal-review`는 넣지 않음), §3.2 금지 어휘(식별자·파일·테스트 이름), 원칙(엔진 결정은 측정한 고정 규칙, 과설계 금지, 나중 일은 "하지 않는 것"), 사용자에게 보이는 선택(화면·문구·이름·비용)은 정하지 말고 기본값을 제안해 묻는다, 초안이 바뀌면 `save_draft`, `reply`는 바뀐 것·정해야 할 것·다음에 할 것을 짧게. 등록은 리뷰 요청·PASS·등록 성공을 구별하고 삭제는 제안·이후 사용자 확인·실행 결과를 구별한다. 성공 전 실행했다고 말하지 않는다. 등록·삭제 요청에는 재조사·초안 수정·sketch-review 없이 현재 초안으로 답하고 모호하면 되묻는다. register는 확인 문구 없이 리뷰를 요청하며 `# Review findings`는 blocking을 고쳐 저장하고 새 revision으로 다시 요청한다. 결과 변경·사용자 선택·동의하지 않는 지적은 제안 없이 사용자에게 묻는다 ([register-review §7.1](register-review.md#71-설계자-rolesdesigneragentmd)). delete만 정확한 확인 문구를 안내한다.
   - `skills/brainstorm.md` — description: "Use when the request is vague or its scope and direction are undecided; ask questions and lay out options before drafting." 본문: 한 번에 질문 1–3개, 이미 답한 것은 다시 묻지 않음, 선택지 2–3개를 장단점·비용과 함께 내고 권고 하나, 범위 밖은 "하지 않는 것"으로, 결정된 것·열린 질문을 `reply` 끝에 목록으로. 초안은 요구가 정리된 뒤에 쓴다.
   - `skills/grill.md` — description: "Use when the person requests a draft check or after a substantial revision; never for registration or deletion alone." 본문 체크리스트: 요구와 각 Task 완료 조건 테스트가 실제로 그 요구를 검증하는가, 관측의 `파일:행`을 다시 열어 확인했는가, touches·변경 허용 경로가 실제 수정 파일과 맞는가, deps(같은 Goal·다른 Goal)의 순서, Task 크기, 실패·재시작·동시 실행 경로, 측정 없는 숫자, 금지 어휘, DESIGN의 어느 절을 고치는지, 과설계. 찾은 것을 고쳐 `save_draft`하고 고친 것과 남긴 것을 `reply`에 적는다.
   - 스킬은 모델이 고른다. 화면에 스킬 버튼은 두지 않는다 (사용자가 "grill 해줘"라고 쓰면 된다).

## 5. 콘솔

### 5-1 경로와 사이드바

- 사이드바 탐색에 `설계`(아이콘 `chat`, `완료`와 `사용량` 사이). 화면 경로 `/design`(대화 선택 없음)과 `/design/<chat id>`. `consolePage`·`consolePath`·`applyRoute`의 `titles`에 더한다. 렌더링은 새 모듈 `cmd/theora/console/design.js`(정적 자원 목록에 `/static/design.js`)에 둔다.

### 5-2 화면

세 칸 (좁은 화면에서는 위에서 아래로 쌓인다).
- **대화 목록 (왼쪽).** 위에 `새 대화` 버튼. 행마다 제목(초안이 있으면 `<draft id> (<draft title>)`, 없으면 대화 title), 갱신 시각, 상태 배지: `답하는 중`(미완료 턴), `오류`(마지막 턴 error), `등록됨 G-<n>`(등록된 대화). 비면 `아직 대화가 없습니다. 새 대화로 설계를 시작하세요.`
- **스레드 (가운데).** 턴마다 사용자 메시지와 설계자 답(`V.md`)을 시각과 함께. 설계자 답 아래 작은 글씨 `비캐시 입력 <n> · 출력 <m> 토큰`. 대화 머리에 합계. 미완료 턴이면 답 자리에 `설계자가 답하는 중입니다…`, 엔진이 `stopped`면 대신 `엔진이 꺼져 있습니다. 엔진을 켜면 설계자가 답합니다.` error면 그 한 줄을 오류 색으로. 아래 입력칸(textarea, 32 KiB)과 `보내기` (Ctrl+Enter). 미완료 턴이 있으면 입력칸은 그대로 두고 `보내기`만 막는다. 등록된 대화는 입력칸 대신 `등록된 대화입니다. 수정은 Goal 화면이나 goal update로 합니다.`와 Goal 링크.
- **초안 (오른쪽).** 머리에 `초안 r<revision>` (등록 버튼·dialog 없음; 등록은 대화 요청 뒤 리뷰 PASS, 삭제만 정확한 확인 문구로 처리). 탭 `설계`(design을 `V.md`) / `Task`(Task 표: id·제목·deps·touches) / `JSON`(카드 원문, `복사` 버튼 — 밖에서 리뷰할 때 쓴다). 초안이 없으면 `설계자가 초안을 저장하면 여기에 보입니다.`

갱신: SSE `changed`(엔진 tick 완료 통지)를 받으면 `/design` 화면에서만 `GET /api/design`과 열린 대화의 `GET /api/design/<id>`를 다시 읽는다. 입력칸의 작성 중 글과 스레드 스크롤은 다시 그릴 때 유지한다 (갱신 때 로그 스크롤이 튀던 결함, 사용자 보고 2026-10-11, 을 되풀이하지 않는다).

### 5-3 HTTP 경로 (§17.11-5 표에 더한다)

| 경로 | 동작 |
| --- | --- |
| `GET /api/design` | `{chats:[{id,title,draft_id,draft_title,revision,pending,error,goal_id,goal_seq,updated_at}]}` |
| `GET /api/design/<id>` | `{chat:{…같은 필드, created_at}, turns:[{id,text,created_at,answer,answered_at,error,run_id,uncached,output,draft_action?}], draft: <카드 object 또는 null>}`. 없는 id는 404 |
| `POST /design/send` | `{chat, text}`. 삭제의 정확한 확인은 모델 검증·일반 턴 추가보다 먼저 소비하여 설계자 run 없이 처리한다 ([design-chat-flow §5.2](design-chat-flow.md#52-실행과-경쟁)). 등록 요청은 설계자 제안 → 리뷰 PASS 뒤 등록이다 ([register-review §3](register-review.md#3-흐름)). 확인 첨부는 400, 제안 없음·낡음·pending은 409·무변경. 일반 입력은 기존 `AddDesignTurn` → wake. 빈 text·32 KiB 초과 400, pending·등록됨 409. 엔진이 꺼져 있어도 저장한다 |
| `POST /design/register` | `{chat, revision}`만으로는 등록하지 않고 409. 등록은 대화에서 요청하면 설계 리뷰 PASS 뒤 진행된다 |
| `POST /design/stop` | `{chat,turn}` → 현재 pending 턴 정지 의도 저장·wake → `{chat,turn}`. 잘못된 값 400, 없음 404, 다른 대화·완료·등록됨/등록 중 409. 200은 provider 종료 완료가 아니다. 연결된 열린 run은 대화 상세의 chat·turn `stopping`으로 정리 중 상태를 준다 (§3의 정본 참조) |

세 POST는 다른 콘솔 쓰기와 같이 `consoleWritePath`에 들고 `application/json`·64 KiB 본문 규칙과 same-origin 검사(`/settings/roles`와 같은 `Sec-Fetch-Site`)를 따른다.

### 5-4 등록

[register-review §§3·5·6·8](register-review.md#3-흐름)이 등록 정본이다. 삭제는 [design-chat-flow §5](design-chat-flow.md#5-대화로-초안을-처리한다)를 따른다.

1. agent는 등록을 실행하지 않고 현재 초안의 register 제안으로 리뷰를 요청한다. engine은 id·revision을 대조하고 검증된 결과를 답보다 먼저 run에 저장한다. 답과 review 턴을 한 transaction으로 저장하므로 이 제안은 확인 대상이 아니다. 불일치면 오류 답만, 같은 판본의 최신 changes_requested이면 재리뷰 거부 안내만 남긴다.
2. review 턴은 reviewer run이다. changes_requested면 답과 revise 턴을 원자적으로 저장한다. revise는 직전 review가 아닌 설계자 턴의 대화를 이어받고 `# Review findings` text를 Message로 받는다. 새 packet에서는 review를 `설계 리뷰 요청`/`리뷰 결과`, revise를 `리뷰 지적`/`설계자`로 적는다.
3. PASS 판본만 engine의 주입된 등록 본체(`registerGoalCard` → `issueService.register`)로 등록하고 결과를 영속 저장한다. 입력 잠금은 pending review 턴이며 registering_revision 표식은 쓰지 않는다. issue 경고면 대기한다. 실패는 리뷰부터 다시 요청하고 자동 재등록하지 않는다. 등록된 대화는 읽기 전용이다.
4. 시작 시 `ExpireDesignRegisterProposals`로 전환 전 등록 확인 제안을 무효화한다. 재시작의 PASS 등록 대조와 옛 UI 표식 정리는 register-review §3.6·§8을 따른다. 삭제는 최신 자격 있는 제안의 정확한 `초안삭제 r<revision>`으로만 초안을 비우고 revision을 올린다. 대화·첨부는 유지한다. 버튼·dialog와 revision만 보낸 `/design/register` 등록 경로는 없다.

### 5-5 `POST /goal/add`의 등록 단계 spec 오류

`consoleControl.goal`은 `ParseGoalSpec` 오류만 400이고, 등록 단계에서 store가 돌려주는 `*graph.SpecError`(cross-goal deps의 `missing_dependency`, `core/store/tasks.go:85`)는 500으로 보낸다 (`cmd/theora/console_write.go:203-216`). CLI `goal add`는 같은 오류를 exit 2(사용자 입력 오류)로 낸다 (§17.47). `errors.As(err, *graph.SpecError)`면 400으로 바꾼다. `Goal 추가` 대화상자와 대화 확인 등록이 같은 검증 본체를 쓴다.

### 5-6 착륙 뒤 브라우저 확인 (운영 세션)

콘솔 테스트는 httptest의 API 응답과 제공되는 정적 자원의 내용(이벤트 배선의 순서)으로 단언하고 브라우저 동작은 운영 세션이 확인한다 (`cmd/theora/console_nav_test.go:11-12`의 관례). 착륙 뒤 실제 콘솔에서: 새 대화 → 보내기(Ctrl+Enter 포함) → 답과 초안 미리보기 → 등록 요청에 확인 문구 없이 리뷰 시작 안내 → review·revise 턴과 새 판본 → PASS 뒤 자동 등록 → 새로고침 뒤 `등록됨`과 읽기 전용 → SSE 갱신 중 입력칸 글·스레드 스크롤 유지 → 375px 폭에서 세 칸이 쌓이고 가로 스크롤 없음 → 엔진을 끄고 보내면 꺼짐 문구, 켜면 답.

## 6. 하지 않는 것

- purpose check. 채팅 안의 등록 전 독립 reviewer run·지적 반영은 이제 register-review가 맡는다. 밖에서 카드를 확인하려면 `JSON` 탭의 `복사`를 쓴다.
- 등록된 Goal의 수정(`goal update`)을 채팅에서 하기. 등록된 대화는 읽기 전용이다.
- 초안을 `.theora/drafts/`·`.theora/goals/` 파일로 쓰기. 정본은 store의 `draft`다 (같은 id의 수기 카드를 덮어쓸 위험이 없다).
- 초안 부분 수정 tool(`edit_draft`). `save_draft`는 전체를 다시 쓴다. 턴 토큰을 재 보고 비싸면 더한다.
- 대화 삭제·이름 바꾸기·검색, 진행 중 턴 취소, 스트리밍 표시(답이 끝나야 보인다), 설계자의 tool 활동 실시간 표시.
- Telegram에서 설계 채팅, 브리핑과의 통합.
- 여러 Agent의 Design Room(legacy), 결정 기록 `.theora/decisions.md`와 Maestro escalate 위임(PR #571).
- 스킬 버튼·스킬 강제. 스킬 선택은 모델의 몫이다.
- `POST /goal/add`의 64 KiB 본문 상한(0절 결함). 따로 고친다.

## 7. DESIGN에 쓰는 곳

- §5 (`05-storage.md`): schema 블록에 두 표, `runs.stage` CHECK에 `design` (`TestSchemaMatchesDesign`), 예약 Goal 문장에 `theora-designer` — `design-store`.
- §11 (`11-config.md`): `roles.designer` 한 문단(선택, maestro 상속) — `designer-role`.
- §12 (`12-roles.md`): designer 한 항목(이 파일을 가리킨다)과 "여섯 파일" 문장의 수 — `designer-contract`.
- §17.11 (`17-11-console.md`): 17.11-2에 `설계` 화면 한 문단(이 파일 5-2를 가리킨다), 17.11-5 표에 5-3의 네 행, `POST /goal/add` 행에 "등록 단계의 spec 오류도 400"(5-5) — `design-console`.
- 새 §17.x 절은 만들지 않는다 (task-to-main 이후 관례: Goal 설계 파일이 정본이고 DESIGN은 기존 절에 가리키는 문장을 둔다).

## 8. Task (Goal `designer-chat`)

설계는 이 파일이 정본이다. 테스트는 실제 provider·네트워크와 운영 `.theora/`를 쓰지 않는다 (scripted fake provider). §3.1 상한은 `theora.budget.json`의 측정값으로 올린다. DESIGN §3.5의 딸린 변경을 적용한다. `core/engine` 테스트는 `newFixture`(가짜 Git, fake-git-tests §4)로 쓴다.

1. **`design-store` — 설계 대화와 턴을 저장하는 표** (약 200줄) — 2절. 완료 조건 테스트: `TestStoreDesignTurnsLifecycle`(chat 0으로 첫 턴 → 대화와 턴 생성·title 60자 절단, 미완료 턴이 있으면 두 번째 `AddDesignTurn`은 `ErrDesignTurnPending`, `PendingDesignTurn`은 대화를 가로질러 가장 작은 id, 답·실패 뒤에는 미완료가 아니고 새 턴을 받음, 실패 error는 한 줄만이고 실패 턴에도 run_id가 남음, 공백·32 KiB 초과 거부), `TestStoreDesignDraftRevision`(저장마다 revision +1, 등록 뒤 `SaveDesignDraft`·`AddDesignTurn`은 `ErrDesignChatRegistered`), `TestStoreDesignRegistrationLock`(`BeginDesignRegistration`: revision 불일치·초안 없음 → `ErrDesignDraftChanged`, 미완료 턴 → `ErrDesignTurnPending`, 성공 → 그 revision의 draft 바이트와 표식; 표식이 있는 동안 `AddDesignTurn`·`SaveDesignDraft`·두 번째 Begin은 `ErrDesignRegistering`; `CancelDesignRegistration` 뒤 다시 받음; `FinishDesignRegistration` 뒤 goal_id·registered_at이 있고 표식 없음), `TestStoreDesignChatsList`(초안을 한 번도 저장하지 않은 대화를 포함한 목록 — `json_extract`가 빈 초안에서 실패하지 않는다 — 의 draft id·title(없으면 빈 값)·pending·error, 턴의 run 토큰 JOIN), `TestStoreReservedDesignerGoal`(open이 `theora-designer/designer`를 멱등으로 만들고 Goal 목록·cross-goal deps 대상·release Goal 목록에서 빠지며 design run이 있을 때만 Goal별 사용량에 보인다), `TestRunsRebuildKeepsRows`(옛 CHECK DB → `design` stage 허용), `TestSchemaMatchesDesign`. 기존 테스트의 표 수·stage 목록 단언은 같이 고친다. 변경 허용 경로: `core/store/schema.sql`, `core/store/store.go`, `core/store/runs_rebuild.go`, `core/store/runs.go`, `core/store/console.go`, `core/store/release.go`, `core/store/tasks.go`, `core/store/design_chats.go`, `core/store/design_chats_test.go`, `core/store/runs_rebuild_test.go`, `core/store/runs_test.go`, `core/store/seq_test.go`, `core/store/cross_goal_test.go`, `core/store/store_test.go`, `core/store/console_test.go`, `core/store/release_test.go`, `cmd/theora/seq_test.go`, `docs/core/design/05-storage.md`, `theora.budget.json` (새 `design_chats.go`·`design_chats_test.go`; 기존 테스트는 표 수·stage 목록·예약 Goal 번호 단언만). touches: `core/store/schema.sql`, `core/store/store.go`, `core/store/runs_rebuild.go`, `core/store/runs.go`, `core/store/console.go`, `core/store/release.go`, `core/store/tasks.go`, `core/store/design_chats.go`, `docs/core/design/05-storage.md`. deps: 없음.
   brief — 왜: 설계 대화와 초안을 엔진과 콘솔이 같이 읽고 쓸 곳이 없다. 무엇을: 대화 표와 턴 표, 예약 Goal `theora-designer`, stage `design`. 어떻게: Telegram 브리핑의 `briefings` 표와 예약 Goal 모양을 그대로 따른다.

2. **`designer-role` — 설계자 역할 설정과 설정 카드** (약 110줄) — 4절 1·2항. 완료 조건 테스트: `TestDesignerRoleInheritsMaestro`(키 없음 → maestro 목록 전체, object → 키별 상속 길이 1, 배열 → 상속 없음), `TestSaveRolesDesignerKey`(키가 없던 파일에 물려받을 값과 같으면 쓰지 않음), `TestEngineDesignStageUsesDesignerRole`(stage `design`의 provider·auth 역할이 `roles.Designer`), `TestSettingsDesignerRoleCard`(`/api/settings`에 `designer`와 `roles_inherited.designer = maestro`, 정적 자원에 `Designer`·`설계 채팅에서 초안 작성`), 기존 role·settings 테스트 통과. 변경 허용 경로: `core/config/config.go`, `core/config/roles.go`, `core/config/context.go`, `core/config/designer_test.go`, `core/config/config_test.go`, `core/config/roles_test.go`, `core/engine/types.go`, `core/engine/settings.go`, `core/engine/provider.go`, `core/engine/stages.go`, `core/engine/designer_role_test.go`, `core/engine/settings_reload_test.go`, `cmd/theora/run.go`, `cmd/theora/console_roles.go`, `cmd/theora/console_settings.go`, `cmd/theora/model_roles.go`, `cmd/theora/console/`, `cmd/theora/console_designer_role_test.go`, `cmd/theora/console_settings_test.go`, `cmd/theora/console_nav_roles_test.go`, `cmd/theora/console_data_test.go`, `cmd/theora/run_test.go`, `docs/core/design/11-config.md`, `theora.budget.json` (`core/config/designer_test.go`에 앞 두 테스트, `core/engine/designer_role_test.go`, `cmd/theora/console_designer_role_test.go`). touches: `core/config/config.go`, `core/config/roles.go`, `core/config/context.go`, `core/engine/types.go`, `core/engine/settings.go`, `core/engine/provider.go`, `core/engine/stages.go`, `cmd/theora/run.go`, `cmd/theora/console_roles.go`, `cmd/theora/console_settings.go`, `cmd/theora/model_roles.go`, `cmd/theora/console/views.js`, `cmd/theora/console/console.js`, `docs/core/design/11-config.md`. deps: 없음.
   brief — 왜: 설계 채팅을 돌릴 모델을 다른 역할과 따로 고를 수 있어야 한다. 무엇을: `roles.designer`와 설정 화면의 Designer 카드. 어떻게: `roles.briefer`와 같이 Maestro를 물려받는 선택 키로 둔다.

3. **`designer-tools` — 설계자 tool (초안 저장과 답)** (약 100줄) — 3-4절의 agent 쪽. `core/agent`에 `DesignActions interface{ SaveDraft(design string, goal json.RawMessage) (string, error) }`와 `Spec.Design`, role `designer`의 schema(읽기 셋 + `save_draft` + `reply`, role-contracts의 `skill`이 역할에 붙는 방식 그대로), `designerCall` 분기(`reply` → `MaestroResult{Action:"reply"}` 종료, `save_draft` → `SaveDraft` 결과 또는 `tool_error`), `toolAvailable`에 designer의 읽기 셋, `prepareSpec`의 허용 역할과 상수 `repositoryRoles`에 `designer`(3-4a), DESIGN §7.3 tool 표의 designer 행과 §7.7의 `AGENTS.md` 역할 목록. 완료 조건 테스트: `TestDesignerToolSchemas`(이름 목록이 정확히 읽기 셋 + `save_draft` + `reply` (+ role-contracts의 `skill`), 쓰기·`run`·`read_output` 없음), `TestDesignerSaveDraftCall`(scripted provider: `save_draft` 인자가 그대로 `SaveDraft`에 가고 그 문자열·오류가 tool 결과가 되며 run은 계속, `goal`이 object가 아니면 tool_error), `TestDesignerReplyEndsRun`(result Kind `reply`, `Maestro.Text`), `TestDesignerDeniesWriteTools`, `TestDesignerInstructionsBlocks`(임시 `role_contracts`에 designer `agent.md`와 skill 하나, worktree에 `AGENTS.md` → instructions가 `AGENTS.md` 블록 → `agent.md` → tool 안내 → skill 블록 순서이고 tools 맨 끝이 `skill`), 기존 `TestRepositoryInstructionsPrepended`의 붙는 역할에 designer를 더한다 (`repositoryRoles`). 변경 허용 경로: `core/agent/designer.go`, `core/agent/designer_test.go`, `core/agent/schema.go`, `core/agent/tools.go`, `core/agent/loop.go`, `core/agent/types.go`, `core/agent/skills.go`, `core/agent/skills_test.go`, `core/agent/tools_test.go`, `docs/core/design/07-agent.md`, `theora.budget.json`. touches: `core/agent/designer.go`, `core/agent/schema.go`, `core/agent/tools.go`, `core/agent/loop.go`, `core/agent/types.go`, `core/agent/skills.go`, `docs/core/design/07-agent.md`. deps: `role-contracts/skill-tool`.
   brief — 왜: 설계자는 저장소를 읽고 초안을 저장하고 답해야 하지만 파일을 쓰거나 명령을 실행하면 안 된다. 무엇을: 읽기 tool, 검증된 초안 저장 tool, 종료 tool `reply`. 어떻게: 브리핑 역할의 tool 분기(`briefCall`)와 같은 모양으로 둔다.

4. **`designer-run` — 엔진이 설계 턴에 답하는 run** (약 230줄) — 3절. `core/engine/designer.go`(시작·collect·실행·reset·상수)와 `designer_packet.go`(3-3), `save_draft`의 엔진 구현(카드 조립·`ParseGoalSpec`·경고·`SaveDesignDraft`), scheduler·rebuild·reset·stop 배선. 완료 조건 테스트: `TestEngineStartsDesignRun`(run이 없는 store에서도 미완료 턴 → `theora-designer/designer`에 design run 하나, 슬롯을 쓰지 않음, brief·Maestro run과 동시 가능, 두 번째 미완료 턴은 앞 run이 끝난 뒤, worktree `.theora/worktrees/designer`가 run 동안 있고 끝나면 없음), `TestDesignRunSavesDraft`(scripted: 잘못된 카드 `save_draft` → tool_error·revision 0, 올바른 카드 → revision 1과 `saved revision 1` 결과, 등록된 id·등록 안 된 cross-goal dep 경고 줄, `goal`에 `design` 키 → 거부), `TestDesignRunReplyAnswers`(`reply` → 턴에 답과 run id, wake), `TestDesignPacketConversation`(이전 턴·초안·`# Goals`·이번 메시지가 들어가고 200,000자를 넘으면 첫 턴과 최근 턴만 + 생략 줄), `TestDesignRunFailureWritesError`(예산 소진 → 상한 문구와 그 run id — 그 run의 토큰이 `DesignChat` 턴 토큰에 보임, 무진전 → `설계자가 답하지 못했습니다 (no_progress).`, provider_unavailable → 미완료 유지 후 다시 시작), `TestDesignRunTurnCap`(limits가 더 커도 run의 `MaxTotalTokens`가 300,000, 시간 30분), `TestDesignRunsClosedAtStart`(열린 design run → 시작 시 interrupted, 미완료 턴은 다시 시작), `TestDesignRunUsesRepositoryContract`(`Deps.RoleContractsDir`를 저장소의 `roles`로 둔 scripted run의 첫 요청 instructions가 `roles/designer/agent.md` 본문과 skill 블록(`brainstorm`, `grill`)을 담고, tools 끝이 `skill`이며, `reply`로 끝나 턴에 답이 남는다 — 계약 파일이 없어 `internal_error`로 턴이 실패하는 배포 순서를 막는다). 변경 허용 경로: `core/engine/designer.go`, `core/engine/designer_packet.go`, `core/engine/designer_test.go`, `core/engine/scheduler.go`, `core/engine/rebuild.go`, `core/engine/reset.go`, `core/engine/types.go`, `theora.budget.json`. touches: `core/engine/designer.go`, `core/engine/designer_packet.go`, `core/engine/scheduler.go`, `core/engine/rebuild.go`, `core/engine/reset.go`, `core/engine/types.go`. deps: `design-store`, `designer-role`, `designer-tools`, `designer-contract`, `fake-git-tests/fake-fixture`.
   brief — 왜: 사용자의 설계 메시지에 엔진 안의 설계자가 답해야 한다 (token refresh는 엔진 자식만 한다, §17.13). 무엇을: 미완료 턴마다 main head 읽기 전용 worktree에서 designer run 하나, 한 턴 300,000 토큰·30분 상한. 어떻게: 브리핑 run(`brief.go`)의 시작·수집·실패 처리와 Maestro의 worktree 수명을 그대로 따른다.

5. **`design-console` — 콘솔 설계 화면과 Goal 등록** (약 330줄, 그중 Go 약 150줄) — 5절. `cmd/theora/console_design.go`(두 GET·두 POST, 등록은 `consoleControl.goal` 재사용), 경로 목록, `console/design.js`(목록·스레드·초안·확인 대화상자), `index.html` 사이드바, `console.js` 경로·SSE 갱신 연결, `views.js` 아이콘 `chat`, `console.css`. 완료 조건 테스트: `TestConsoleDesignSend`(chat 0 → 새 대화와 wake 한 번, 미완료 턴이 있는 대화 409, 등록된 대화 409, 빈 text·32 KiB 초과 400, 엔진 stopped여도 저장), `TestConsoleDesignRegister`(revision 불일치 409, 미완료 턴 409, 성공 시 `store.Goal`이 저장된 draft와 같은 design·Task를 갖고 대화에 goal_id, 같은 대화 두 번째 등록 409, cross-goal dep 미등록 → 400과 `missing_dependency` 문자열이고 표식이 지워져 전송을 받음, 같은 id의 Goal이 이미 있으면 409, 가짜 `issueHosting`의 issue 생성이 실패하면 200·대화 등록됨·응답 `warning`에 `theora goal issue`), `TestConsoleDesignRegisterLocks`(가짜 `issueHosting`의 issue 생성을 채널로 붙잡은 동안 같은 대화의 `POST /design/send`·두 번째 register는 409 `Goal을 등록하는 중입니다`이고 store `SaveDesignDraft`는 `ErrDesignRegistering`; 풀면 등록된 Goal의 design이 확인한 revision의 것과 같음; 이전 프로세스의 표식만 남은 대화(새 `consoleControl`) — Goal이 없으면 register가 표식을 지우고 다시 등록해 성공, 같은 id의 Goal이 이미 있으면(초안과 같은 내용이든 다른 내용이든) 등록됨으로 바꾸지 않고 register는 중복 409이며 대화의 goal_id는 비어 있고 표식은 지워져 send와 store `SaveDesignDraft`를 받음, send는 흔적 표식을 지우고 받음), `TestConsoleGoalAddSpecErrorStatus`(`POST /goal/add`에 등록 안 된 cross-goal dep → 400과 `missing_dependency`, 5-5), `TestConsoleDesignFlow`(httptest로 새 대화 → `POST /design/send` → store로 답·`SaveDesignDraft`(엔진 대신) → `GET /api/design/<id>`에 답과 draft r1 → `POST /design/register` r1 → `GET /api/design`·`/api/design/<id>`에 goal_id와 `등록됨` 상태, 다시 send는 409), `TestConsoleDesignAPI`(`/api/design` 목록 필드, `/api/design/<id>`의 턴 토큰과 draft object — 토큰을 쓰고 실패한 턴의 토큰도 턴과 대화 합계에 들어감, 없는 id 404), `TestConsoleDesignScreen`(`/design`·`/design/<id>`가 index를 주고 `/static/design.js`가 제공되며 그 내용에 `Goal로 등록`·`설계자가 답하는 중입니다`·`엔진이 꺼져 있습니다`·`초안이 바뀌었습니다`·`Goal을 등록하는 중입니다`·`이미 같은 id의 Goal`이 있고 사이드바에 `설계` 링크), `TestConsoleDesignWiring`(`console_nav_test.go`의 `consoleTextSection`·`requireConsoleSequence` 방식으로 배선 순서를 단언: `consolePath`에 `/design`과 `/design/<n>`, `applyRoute`의 `screen==='design'`, `view`가 design 화면에서 design 모듈의 그리기를 부름, 보내기 처리가 `post('/design/send'` → 입력칸 비우기 → 대화 다시 읽기, 등록 처리가 대화상자의 revision으로 `post('/design/register'` → 409·400이면 대화상자 안 오류 → 성공이면 `result.warning`을 경고로 표시하고 다시 읽기, SSE `changed` 처리가 design 화면에서 입력칸 값과 스레드 `scrollTop`을 읽은 뒤 다시 그리고 되돌림, Ctrl+Enter가 보내기). 브라우저 동작은 5-6의 운영 확인으로 한다. 변경 허용 경로: `cmd/theora/console_design.go`, `cmd/theora/console_design_test.go`, `cmd/theora/console_api.go`, `cmd/theora/console_write.go`, `cmd/theora/console/`, `cmd/theora/console_write_test.go`, `cmd/theora/console_nav_test.go`, `cmd/theora/console_test.go`, `docs/core/design/17-11-console.md`, `theora.budget.json` (`cmd/theora/console/`는 정적 자원 디렉터리 접두사). touches: `cmd/theora/console_design.go`, `cmd/theora/console_api.go`, `cmd/theora/console_write.go`, `cmd/theora/console/index.html`, `cmd/theora/console/console.js`, `cmd/theora/console/design.js`, `cmd/theora/console/views.js`, `cmd/theora/console/console.css`, `docs/core/design/17-11-console.md`. deps: `designer-run`.
   brief — 왜: 사용자가 Theora 안에서 설계자와 대화하고 확인한 초안을 바로 Goal로 등록하길 원한다. 무엇을: `설계` 화면(대화 목록·스레드·초안 미리보기)과 확인 뒤 등록. 어떻게: 등록은 저장된 초안을 `POST /goal/add`의 본체에 그대로 넘기고, 본 revision이 아니면 다시 확인시킨다.

6. **`designer-contract` — 설계자 계약과 brainstorm·grill skill** (문서 + 테스트 단언) — 4절 3항. `roles/designer/agent.md`, `roles/designer/skills/brainstorm.md`, `roles/designer/skills/grill.md`, DESIGN §12 designer 항목(이 파일을 가리킨다)과 "여섯 파일" 문장의 수. 완료 조건 테스트: `TestRoleSkillFilesValid`의 역할 이름 목록에 `designer`를 더하고 통과, `TestRoleContractsLengthAndContent`에 designer 항목(`save_draft`, `reply`, `goal-review`, `allowed`, `touches`, `Korean`, `brainstorm`, `grill`, §3.2 금지 어휘 중 `recover`)을 더하고 통과 (4,000–16,000자), 두 skill의 description이 4-3의 문장 그대로. `agent.md`는 4-3의 항목(읽는 순서·초안 형식·카드 규칙(`allowed` 포함)·금지 어휘 목록 그대로·사용자 선택은 묻기·`save_draft`/`reply` 규칙·등록하지 않음·한국어로 답)을 담는다. 변경 허용 경로: `roles/designer/`, `core/agent/skills_test.go`, `core/agent/packet_test.go`, `docs/core/design/12-roles.md` (`roles/designer/`는 디렉터리 접두사, `docs/core/design/12-roles.md`는 designer 항목과 "여섯 파일" 문장만). touches: `roles/designer/agent.md`, `roles/designer/skills/brainstorm.md`, `roles/designer/skills/grill.md`, `docs/core/design/12-roles.md`. deps: `role-contracts/skill-tool`.
   brief — 왜: 설계자가 이 저장소의 설계 형식·카드 규칙을 따르고, 요구를 넓힐 때와 초안을 공격할 때 다르게 행동해야 한다. 무엇을: 설계자 지시문과 brainstorm·grill 스킬 두 개. 어떻게: role-contracts의 skill 파일 형식으로 쓰고, 운영 세션의 설계 지시(초안 형식·카드 규칙)를 옮긴다.

이 Goal은 Goal `role-contracts`(Task `skill-tool`: skill 파일 읽기·`skill` tool·`AGENTS.md` 블록)와 Goal `fake-git-tests`(Task `fake-fixture`: 가짜 Git fixture)에 의존한다.
