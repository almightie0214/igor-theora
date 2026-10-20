# 비서와 설계 대화를 한 대화로 합친다 (chat-unify)

모든 대화가 이름 있는 비서와의 일반 대화이며, 그 안에서 PC 작업·명령·초안 작성·Goal 등록을 제한 없이 하고, Telegram은 브리핑 창구이자 목록의 대화 하나다.

## 0. 결과

사용자 요청(2026-10-20): 비서 모드를 따로 두는 것이 불필요하다. 설계 대화를 일반 대화처럼 만들어 거기서 설계를 가져간다. 사용자 결정:

- Telegram은 설계가 아니라 상황을 브리핑받는 창구다. 간단한 대화는 가능해야 하므로 Telegram 세션을 대화 목록에 하나 둔다. 수동 압축·세션 초기화를 넣는다.
- 한 대화가 Goal 하나만 등록한다는 제한을 두지 않는다. 초안도 여러 개다. 다른 주제의 초안이 필요할 때 설계자가 "새 세션에서 할까요?"를 한 번 묻고, 사용자가 고르면 새 대화를 만든다.
- 설계자는 명령 도구를 갖는다. 비서가 하던 일을 전부 한다. 비서 설정의 작업 범위(모드·폴더)는 대화별 설정이다.
- 메모리는 전역이다. 모든 메모리를 넣지 않고 Jev로 필요한 주제만 골라 넣는다.
- 등록된 대화라는 상태는 없다. 대화 안에서 Goal을 등록한다. 초안은 지우지 않고 리비전만 올린다. 등록된 초안은 Goal 개요가 대신하므로 packet에서 뺀다.
- 비서의 이름·사진은 설계자에게 옮긴다. 설계 세션이 아니라 이름 있는 비서와 설계한다.
- worktree를 쓰지 않는다. 초안 생성은 로컬 main head를 읽으면 되고, 명령도 checkout에서 돌린다. 저장소 안 파일은 git이 되돌리고 저장소 밖 파일에는 worktree가 의미 없다.
- 대화 삭제를 둔다. 정리하고 싶을 때 쓴다.

결과(관찰 가능한 상태):

- `design_chats.kind='telegram'`이면 Telegram 대화, 그 밖의 값은 일반 대화다. `/assistant` 화면·`/api/assistant`·`AssistantChat` 단일 대화 조회·`kind<>'assistant'` 목록 필터·`runAssistant` 분기·`roles/assistant/`가 없다.
- 모든 대화의 run은 같은 tool 집합을 받는다: `read_file`·`list_dir`·`search`(절대 경로)·`write_file`·`edit_file`·`delete_file`·`run`·설정된 MCP 전부·`save_draft`·`update_card`·`reply(text, draft_action?, decision?)`·`skill`. 쓰기·실행·MCP 쓰기는 지금 비서 정책(규칙 deny > ask > allow, 행동 판정, 오염, 승인 카드, 되돌림)을 그대로 거친다.
- 대화마다 `mode`(sandbox/unrestricted)와 `folders`가 있다. 새 대화는 설정 `assistant.mode`·`assistant.folders`를 복사해 시작한다. 이름·사진·`detect_threshold`·규칙은 지금처럼 설정 `assistant` 키에 있고 모든 대화가 공유한다. 설정 키 이름·사진 파일·메모리 폴더 경로는 바꾸지 않는다.
- 대화의 다음 턴 문맥은 `# Chat` → `# Checkpoint`(있으면) → `# Conversation`(압축되지 않은 완료 턴의 사용자 글·첨부 이름·답만) → `# Draft`(goal_id 없는 초안 전부) → `# Goals` → `# Memory`(선택된 주제) → `# Turn`(이름·시각·모드·폴더·메모리 폴더·프로젝트 경로·`## Base`)이다. 이전 run의 tool 호출·결과를 잇지 않는다.
- 한 대화에 초안이 여럿이고 각 초안이 자기 `goal_id`를 가진다. `draft_action register`는 초안 단위로 독립 리뷰를 거쳐, PASS면 한 writer transaction 안에서 초안 revision을 확인하고 goal_id가 없으면 Goal을 추가, 있으면 갱신하며 초안에 goal_id를 연결한다. 등록 뒤에도 대화는 계속 입력을 받는다. `초안삭제 r<n>` 문구와 삭제 결정은 없다.
- 설계자의 결정 카드 option id `new-chat`을 사용자가 고르면 엔진이 새 대화를 만들고 그 질문을 낳은 사용자 글을 첫 입력으로 옮긴다.
- 대화 본문이 상한을 넘으면 오래된 완료 턴을 checkpoint로 접는다. 접힌 턴은 `design_turns.compacted_at`이 찍히고 다음 문맥에서 빠진다. Telegram `/compact`와 콘솔 메뉴는 완료 턴 전부를 접고, `/reset`은 완료 턴 전부에 표식만 찍고 checkpoint를 비운다. checkpoint는 run checkpoint와 같은 다섯 필드 JSON이며 같은 병합 규칙을 따르고 오염 여부를 함께 가진다.
- `MEMORY.md` 색인의 각 줄 description을 Jev 질문으로 판정해 p≥0.7인 주제 본문만 `# Memory`에 넣는다. Jev가 꺼져 있으면 색인만 넣는다.
- Telegram의 `/`로 시작하지 않는 일반 글은 `kind='telegram'` 대화의 입력이고 답은 Telegram으로 돌아온다. 그 대화는 콘솔 목록에도 보인다. 모든 대화의 승인 카드가 Telegram으로 온다.
- 콘솔에서 대화를 지울 수 있다. 실행 중인 턴이 있으면 409다. 삭제는 턴·첨부·초안을 지우고 Goal·run·events는 남긴다. Telegram 대화를 지우면 다음 Telegram 글이 새로 만든다.
- 설계 턴은 worktree를 만들지 않는다. `## Base`는 checkout HEAD와 미커밋 변경 건수를 적는다.
- 각 Task가 병합된 시점마다 빌드·테스트가 통과한다. store Task는 더하기만 하고, 옛 함수·오류 값은 마지막 소비자를 바꾸는 Task가 지운다.

확인:

- 리뷰 전 필수(implementer, 각 Task의 완료 조건 테스트): §10의 Task별 테스트와 `go test ./core/... ./cmd/... -count=1`. `cmd/theora/*.mjs` 가운데 Go contract test가 서버 주소·임시 모듈을 주는 fixture는 그 `go test`가 돌리므로 단독 `node --test cmd/theora/*.mjs`는 쓰지 않는다. Task가 단독 실행 `.mjs`를 만들면 그 파일만 `node --test`로 돈다. 증거는 gate 출력.
- 착륙 뒤 운영 관찰(사용자, 실제 콘솔·Telegram): (a) UI를 재시작한다. 설정 파일·사진·메모리 폴더는 그대로다. (b) 살아 있는 자료(2026-10-20 `core.sqlite3`): 대화 21개 중 `kind='assistant'` 1개는 일반 대화로 목록에 나타나니 지우거나 둔다. 옛 `draft` 열의 열린 초안 3개(대화 1 `design-chat-controls` r4, 3 `chat-input-register` r1, 8 `chat-dialogue` r2)는 모두 지난 설계라 새 초안 표로 옮기지 않으며 화면에서 사라진다. 등록된 대화 13개의 설계는 Goal에 있다. (c) Telegram에서 일반 글 한 번, `/compact`, `/reset`을 보내 답·접힘·초기화를 본다. (d) 한 대화에서 초안 둘을 만들어 하나를 등록한 뒤 대화를 이어 가고, 등록된 초안을 고쳐 다시 등록해 Goal 갱신이 반영되는지 본다. (e) 대화 하나를 지운다. 증거는 콘솔 화면 캡처와 `events`의 `memory_pick`·`compaction` note.

### 현재 코드 (main 5427a4b0)

비서와 설계 대화는 같은 design run 기계를 쓰지만 `kind=='assistant'` 분기로 갈린다. 아래 §1에서 인용한다.

## 1. 부족한 것

1-1. 비서가 대화 종류로 갈라져 있다. `core/store/schema.sql:81` `kind`, `core/store/assistant.go:26-56` `AssistantChat`이 `kind='assistant'` 단일 행을 찾거나 만든다. `core/store/design_chats.go:445` 목록이 `WHERE c.kind<>'assistant'`로 뺀다. `core/engine/designer.go:63-65`(assistant 턴 재시작은 `assistantInterrupted`로 실패), `:108-110`(worktree 없음), `:219-222`(`runAssistant`로 분기). `core/engine/assistant.go:39-87` `runAssistantTurn`은 `designSpec`에서 시작해 `Role="assistant"`, `Design=nil`, `AcceptsChoices=false`로 덮고 `openMCP(ctx,true)`를 연다. `cmd/theora/console_design.go:224` `designMessageConfirmation`도 kind를 본다. `core/store/assistant_asks.go:45` `assistantActiveSQL`과 `:55` `PendingAssistantAsks`가 `c.kind='assistant'`를 요구하고, `cmd/theora/telegram_assistant.go:141`이 후자를 송신 대상으로 쓴다.
1-2. tool 집합이 둘이다. `core/agent/schema.go:11-12` assistant = `assistantSchemas`(`core/agent/assistant.go:63-74`: read_file·list_dir·search·write_file·edit_file·delete_file·run·reply), `schema.go:29-30` designer = read_file·list_dir·search + `designerSchemas`(`core/agent/designer.go:65-77`: save_draft·update_card·reply). `core/agent/assistant_run.go:185-194` `executeAssistantOrChat`이 역할로 갈린다. 설계 대화 MCP는 읽기 전용만 노출한다(`core/engine/designer.go:243` `openDesignMCP(ctx,false)`). 설계 도구의 경로는 `core/agent/tools.go:152` `fileTool`이 `spec.Worktree`를 base로, `core/agent/paths.go:16` `checkedPath(worktree, name)`이 탈출을 막아 worktree 상대 경로로 강제한다.
1-3. 정책 범위가 전역 하나다. `core/config/assistant.go:14-20` `Assistant{Name, Mode, Folders, Rules, DetectThreshold}`, `:103-116` `SaveAssistantSettings`는 끄면 규칙까지 지운다. `core/config/config.go:175` `DisallowUnknownFields`라 설정 키를 바꾸면 옛 파일이 거부된다. 사진은 `.theora/data/assistant-avatar`(`cmd/theora/console_assistant_settings.go:72`). Low 라벨은 설정 저장 때 적용하며 `:152-157`이 이전 설정에서 빠진 폴더와 공용 tmp의 라벨을 해제한다. 대화별 폴더가 되면 한 대화의 저장이 다른 대화의 폴더를 해제할 수 있다.
1-4. 설계 턴이 worktree를 만든다. `core/engine/designer.go:25-27` `designTree`, `:223-226` `removeTaskTree` 뒤 `Git.AddWorktree(ctx, a.worktree, "", a.base)`, `:190-194` 턴 끝 제거, `:482-500` `resetDesignTrees`.
1-5. 문맥 규칙이 둘이다. 설계는 `core/engine/designer_continue.go:50-98` `designContinue`가 `previous_turn_id` chain으로 이전 run 대화(tool 결과 포함)를 잇고 안 맞으면 `designPacket`(`designer_packet.go:20-63`)을 새로 만든다. 비서는 `core/engine/assistant.go:160-176` `assistantContextTurns`가 사용자 글·답만 모으되 39,900 rune을 넘으면 오래된 턴을 말없이 버리고(`:189-200` "앞 대화 N턴 생략"), `:202-237` `assistantMessage`가 `# Conversation` → `# Memory`(MEMORY.md 앞 8,000 rune) → `# Turn`을 만든다. `# Draft`·`# Goals`는 비서에 없다. 시작 오염은 `:134-155` `assistantStartTaint`가 문맥에 남긴 턴의 run만 `AssistantTaintedRuns`로 본다. 문맥에서 빠진 턴의 오염은 사라진다.
1-6. 초안이 대화당 하나다. `schema.sql:83-84` `draft`·`draft_revision`, `core/store/design_chats.go:414-418` `DraftID`는 draft JSON의 `$.id`에서 뽑는다. `core/engine/designer_packet.go:105-110` `designDraft`가 그 하나를 매 턴 보낸다. 리뷰 이력도 대화 단위다: `core/engine/design_review.go:101` `designReviewLatest`는 대화의 마지막 리뷰를 돌려주고 `:90` `designReviewPrior`가 그 findings를 다음 리뷰에 넘기며, `core/engine/designer.go:388`은 revision만 비교해 같은 판본 재리뷰를 막는다.
1-7. 등록이 대화를 잠근다. `core/store/design_chats.go:204-231` `designChatForWrite`가 `GoalID != ""`이면 `ErrDesignChatRegistered`, 등록 중이면 `ErrDesignRegistering`을 돌려주고, `insertDesignTurn`(:146)·`saveDesignDraft`(:325)·`design_decisions.go:84`·`design_reviews.go:108`·`design_choices.go:34,90`·`design_stops.go:28`·`design_models.go:46`·`design_delivery.go:362`가 이를 쓴다. `design_delivery.go:233` `designDispatchCandidate`도 `c.goal_id IS NULL AND c.registering_revision IS NULL AND c.registering_turn_id IS NULL`을 요구한다. 등록 자체는 원자적이지 않다: `core/engine/design_review.go:330` `BeginDesignReviewRegistration`(`core/store/design_reviews.go:102-126`, revision·draft id CAS)이 통과한 뒤 `:343` 외부 `RegisterGoal`(`cmd/theora/console_write.go:277` `registerGoalCard` → issue 생성 → `AddGoal`)이 Goal을 쓰고, `:359` `FinishDesignReviewRegistration`(`design_reviews.go:166-208`)은 결과를 적고 열린 턴을 모두 실패시킨다(:200). `:416` `resetDesignRegistration`은 재시작 뒤 대화의 단일 draft와 비교한다. `UpdateGoal`(`core/store/goal_update.go:21`)은 `goal add`와 같은 JSON을 받지만 `:204`에서 저장된 Task가 하나라도 빠지면 `task_deleted`로 거부하고, 등록 때 자동으로 붙은 `goal-review`(`core/store/tasks.go:18`)는 초안 JSON에 없다. `UpdateGoal` 호출자는 Maestro(`core/engine/maestro_actions.go:104-116`)와 CLI(`cmd/theora/tasks.go:125`)뿐이다.
1-8. 초안 삭제 결정이 있다. `core/store/design_decisions.go:57-110` `BeginDesignDecision`은 `delete`만 받아 `draft=''`로 비우고(:96), `:48-53` `designConfirmation`이 `초안삭제 r<N>` 문구를 맞춘다. `core/engine/designer.go:394-396` `designReplyProposal`의 delete 분기가 안내를 만든다.
1-9. 세션을 나누는 길이 없다. 결정 카드는 있다: `core/agent/design_choice.go:12-54` `DesignChoice`, `core/store/design_choices.go:69-126` `AnswerDesignChoice`가 `kind='answer'` 턴을 만들고 `cmd/theora/console_design_choices.go:87`이 HTTP 진입이다. option id는 자유 문자열이고 엔진이 뜻을 두지 않는다.
1-10. 메모리가 비서 전용이고 통째로 들어간다. `core/engine/assistant.go:48` `.theora/assistant/memory`, `:207-212` MEMORY.md 8,000 rune. 선택 기계는 교훈 쪽에 있다: `core/engine/lessons.go:105` `pickLessons`, `:137` p≥0.7, `:164` `lessonScores`가 유형별 `codex.JudgeQuestion{ID, Instructions, True, False}`(`core/codex/judge.go:22`) 하나로 `e.judgeCall(…, "lessons", …)` → `Judge.Nouls`(`core/engine/relevant.go:16-18`)를 60초 안에 부르고, `core/engine/judge_input.go:140` state 6,000 rune, 판정 꺼짐은 `ErrJudgeOff`(`judge_usage.go:19`)로 12,000 rune fallback(`lessons.go:22`). `judge_usage.purpose` CHECK는 `docs/core/design/05-storage.md:74`의 다섯 값이다.
1-11. 대화 수준 압축이 없다. run 안 압축은 `core/agent/compaction_run.go:13` `compactionHighWater=0.5`, `:32` `needsCompaction`, `:39` `compactIfNeeded`, `:101` `checkpointRequest`(`CheckpointInstructions` :14, `checkpointOutputSchema` :19), `compaction.go:39` `planCompaction`, `compaction_run.go:124` `buildCompactedItems`로 loop에 묶여 있다. `CheckpointInstructions`는 `decisions`·`notes`를 증분, 나머지 셋을 활성 전체 목록, null을 갱신 없음으로 정의하고 `core/agent/checkpoint.go:195` `mergeCheckpoint`가 그 규칙(합집합·교체)으로 이전 값과 합친다. 비서는 39,900 rune 초과분을 버린다(1-5). 대기열은 answer·steer·ready를 queued보다 먼저 실행하므로(`design_delivery.go:236`) 턴 id 순서가 완료 순서가 아니다.
1-12. Telegram 분기가 비서 설정에 묶여 있다. `cmd/theora/telegram_brief.go:12-55` `briefRequest`가 `cfg.Assistant != nil`일 때 `assistantRequest`(`telegram_assistant.go:19-44`) → `AcceptAssistantTelegram`(`core/store/assistant.go:60-95`, request_id `tg:<chat>:<msg>`)을 부른다. 송신은 `telegram_notices.go:288` → `telegramAssistantNotices`(`telegram_assistant.go:124-162`, 키 `assistant-out:<turn>`·`assistant-ask:<run>:<seq>`·`assistant-blocked:<run>:<seq>`). `/compact`·`/reset` 명령이 없다(`telegram_poll.go:99-140`, 도움말 :216).
1-13. 콘솔이 둘이다. `cmd/theora/console_api.go:88,91` 경로 `/assistant`·`/design`·`/design/<id>`·`/settings/assistant`, `console_assistant.go:56-80` `/api/assistant`(승인·차단·되돌림 포함), `console_design.go:26-49` `/assistant/decide`·`/assistant/undo`, `console_assistant_settings.go:13-69` 설정 경로. `cmd/theora/console/design.js:275-294` `draw`가 assistant면 `/api/assistant`를 읽고 목록을 숨긴다. `views.js:817-825` `assistantSettings`(프로필·작업 범위·폴더·경계·규칙), `:154-165` `assistantTurn`(승인 카드·차단·되돌리기). 대화 삭제 UI·경로·store 함수가 없다.
1-14. 역할 계약이 둘이다. `roles/assistant/agent.md`·`tools.md`(절대 경로·메모리·되돌림·`reply(text)`), `roles/designer/agent.md`·`tools.md`(`tools.md:3` 도구 목록과 "no write_file, edit_file, run", `reply(text, draft_action?)`). 이름은 packet `이름: <name>` 줄뿐이다(`core/engine/assistant.go:213-216`).
1-15. DESIGN §5(`05-storage.md:85-100,158`), §7.3(`07-agent.md:80` "MCP와 PC 비서"), §11.5(`11-config.md:64-90`), §12.6·§12.10(`12-roles.md:105-111,175-181`), §13.5(`13-security.md:60`), §15.4(`15-engine.md:69-75`), §18.11(`18-console.md:233,251,273`), §19.5(`19-notify.md:85-89`), §20.1·§20.3·§20.4·§20.5·§20.10(`20-design-chat.md:9,49,72,99,174-186`)과 TESTS.md(:38,84,116,195,201,202,260,261,267)가 둘로 나뉜 현재 동작을 적고 있다.

재사용할 것: design run 기계(`startDesignTurn`→`openDesignTurn`→`runDesigner`), 비서 정책·판정·승인·되돌림 전부, 결정 카드, `UpdateGoal`, 교훈 선택의 Jev 호출 틀(`judgeCall`이 월 상한·401 중단을 맡는다), run checkpoint의 요청 상수·schema·`mergeCheckpoint`, `telegram_messages` 송신 키, `AssistantChat`의 조회 방식.

살아 있는 자료(§0 (b))에 옮길 초안이 없으므로 옛 열의 백필은 하지 않는다.

## 2. 대화 저장

- `design_chats` 추가 열: `mode TEXT NOT NULL DEFAULT 'sandbox'`, `folders TEXT NOT NULL DEFAULT '[]'`(JSON 배열), `checkpoint TEXT NOT NULL DEFAULT ''`(§6의 JSON), `checkpoint_tainted INTEGER NOT NULL DEFAULT 0`. `design_turns` 추가 열: `compacted_at TEXT`. §5.1 보충 표에 "없으면 추가, 중복 열 허용"으로 적는다. `draft`·`draft_revision`·`goal_id`·`registered_at`·`registering_revision`·`registering_turn_id` 열은 두되 조회·schema 문서에서 뺀다.
- 새 표 `design_drafts(chat_id INTEGER NOT NULL, id TEXT NOT NULL, title TEXT NOT NULL, revision INTEGER NOT NULL, body TEXT NOT NULL, goal_id TEXT, registered_at TEXT, registered_run INTEGER, updated_at TEXT NOT NULL, PRIMARY KEY(chat_id, id))`. `registered_run`은 마지막으로 Goal을 쓴 리뷰 run id다. `body`는 지금 `draft` JSON(설계 Markdown + Goal 카드)이다. `SaveDesignDraft(chat, id, body)`는 upsert하고 revision을 올린다. 같은 id가 다른 대화에 있으면 `save_draft`가 지금처럼 경고한다. `DesignDrafts(chat)`가 id 순 목록을 돌려준다.
- `designChatForWrite`는 잠금만 한다. `GoalID`·등록 중 검사를 빼고 `ErrDesignChatRegistered`·`ErrDesignRegistering`은 더 돌려주지 않는다. `designDispatchCandidate`에서 `c.goal_id IS NULL AND c.registering_revision IS NULL AND c.registering_turn_id IS NULL`을 뺀다. 두 오류 값 자체는 cmd/theora 소비자(`console_design_stop`)가 바뀌는 `chat-console`이 지운다.
- `kind='telegram'`: `TelegramChat(ctx)`는 `AssistantChat`과 같은 방식(읽기 먼저, 없을 때만 잠금 안에서 생성, 제목 `Telegram`)이다. `AcceptAssistantTelegram`은 `TelegramChat`을 쓴다. `assistantActiveSQL`·`PendingAssistantAsks`·`AssistantBlockedEvents`·`AssistantTaintedRuns`에서 `c.kind='assistant'` 조건을 뺀다(지금은 비서 대화만 ask를 만드니 동작이 같다). `DesignChats` 목록의 `kind<>'assistant'` 필터를 뺀다. `AssistantChat`은 `chat-telegram`이 마지막 소비자를 바꾼 뒤 지운다.
- `DeleteDesignChat(ctx, id)`: writer 잠금 안에서 run이 연결된 미완료 턴이 있으면 `ErrDesignChatRunning`. 아니면 `design_attachments`·`design_turns`·`design_drafts`·`design_chats` 행을 한 transaction에서 지운다. `events`·`runs`·`goals`는 남긴다.
- `SetDesignChatScope(ctx, id, mode, folders)`: `validateAssistant`의 mode·folders 검사(`core/config/assistant.go:37-66`)를 함수로 나눠 함께 쓴다. `AddDesignChat`은 설정 `assistant.mode`·`folders`(없으면 `DefaultAssistant()`)를 복사한다.
- `AddGoalTx(ctx, tx, …)`·`UpdateGoalTx(ctx, tx, data, by)`: 지금 `AddGoal`·`UpdateGoal` 본문을 tx를 받는 형태로 나누고 기존 메서드는 그것을 감싼다. §5의 등록 transaction이 쓴다.

## 3. 대화 run과 도구

- `runDesignWork`의 `assistant` 분기, `runAssistant`, `runAssistantTurn`을 없애고 한 경로로 합친다. `designSpec`이 `Role="designer"`, `Design`, `AcceptsChoices`, `Assistant{Policy, MemoryDir, UndoDir, ProjectDir, TmpDir, Executable, Ask, Review, Active, Tainted}`를 모두 채운다. 정책은 설정 `assistant`의 규칙·threshold(키가 없으면 `DefaultAssistant()`)와 대화의 `mode`·`folders`로 만든다. 메모리 폴더 `.theora/assistant/memory`는 지금처럼 `Policy.Folders`에 더한다.
- tool 집합은 §0의 목록 하나다. `schema.go`의 역할 분기와 `executeAssistantOrChat`을 없애고, `assistantCall`이 `save_draft`·`update_card`·`reply`·`skill`을 `designerCall`로 넘긴다. MCP는 모든 대화가 `openMCP(ctx,true)`로 전부 열고 쓰기는 지금 비서 규칙·판정을 거친다. `openDesignMCP`와 읽기 전용 노출 규칙(`core/agent/mcp.go` `all=false`)은 지운다.
- 경로는 모두 절대 경로다. `fileTool`의 worktree base·`checkedPath`는 설계 대화 경로에서 쓰지 않는다(Task worktree 도구는 그대로다). `run`의 기본 cwd는 프로젝트 checkout이다. `{tmp}` 전개는 없다.
- worktree를 만들지 않는다. `designTree`·`AddWorktree`·`removeTaskTree` 호출·`resetDesignTrees`를 지운다. `readWorkersActive`의 설계 job 집계와 교체 대기는 그대로 둔다(run을 기다리는 것이지 worktree가 아니다).
- 재시작·엔진 교체로 끊긴 턴은 run이 연결돼 있었으면 모든 대화에서 지금 비서 규칙대로 `assistantInterrupted` 문구로 실패시키고 다시 실행하지 않는다. 외부 행동이 두 번 일어나지 않게 하는 경계다. run 연결 전의 ready·queued 입력은 지금처럼 재시작 뒤 처리한다. 단 `review`·`compact` 턴은 외부 행동이 없으므로 지금 설계 턴처럼 다시 실행한다.
- 설계 리뷰 run(`runDesignReview`)은 그대로 읽기 도구만 쓴다.

## 4. 문맥과 packet

- `designContinue`·`designPrior`·`designBoundaryConversation`·`design_boundary` note를 지운다. 매 턴 `designPacket` 하나다. 순서는 §0대로 `# Chat` → `# Checkpoint` → `# Conversation` → `# Draft` → `# Goals` → `# Memory` → `# Turn`.
- `# Conversation`은 `compacted_at`이 비어 있는 완료 턴을 id 순으로, 블록은 지금 `assistantTurnBlock`(사용자 글·첨부 이름·답, 질문 카드는 질문과 답)이다. `notice`·오류 문구는 넣지 않는다. 답하지 못한 입력은 지금 `## 답하지 못한 메시지` 규칙을 유지한다.
- `# Checkpoint`는 `design_chats.checkpoint`의 다섯 필드를 `## decisions` … 목록으로 그린다(§6).
- `# Draft`는 `goal_id`가 없는 초안을 id 순으로 각각 `## <id> revision <n>` 아래 본문으로 넣는다. 없으면 `아직 없음`. 등록된 초안은 `# Goals`의 Goal 줄로만 보인다.
- `# Turn`은 `이름: <assistant.name>`, 현재 시각, `모드`, `지정 폴더`, `메모리 폴더`, `프로젝트 경로`, `## Base: <HEAD 12자>, 미커밋 변경 <n>건`(`git status --porcelain` 줄 수), `## Message`, 첨부, `## Finish`다. `git` 조회 실패는 `## Base: 확인 실패 (<이유>)`로 적고 턴을 막지 않는다.
- `# Chat` 머리의 `등록 전` 문구를 지운다.
- `# Conversation` 예산은 지금 비서의 39,900 rune이다. 넘으면 버리지 않고 §6의 자동 압축이 먼저 돈다. 첨부 본문·이미지 예산은 §20.4를 그대로 쓴다.
- 시작 오염은 `checkpoint_tainted` 또는 문맥에 든 턴 run의 오염이다(`assistantStartTaint`에 열 하나를 더 본다).
- CacheKey `design-chat:<chat>`과 300,000 토큰·30분 한도는 그대로다.

## 5. 초안·등록·새 대화

- `save_draft(design, goal)`는 §2 표에 `goal.id`로 저장한다. `reply.draft_action`은 `{action:"register", revision, goal}`만 받는다. `delete`를 지우고 `designConfirmation`·`BeginDesignDecision`·`designReplyProposal`의 delete 분기·`초안삭제` 안내를 없앤다.
- 리뷰 이력은 초안 id별이다. `designReviewLatest`·`designReviewPrior`·같은 판본 재리뷰 차단(`designer.go:388`)은 리뷰 결과의 `Goal`(초안 id)이 같은 run만 본다. 두 초안이 같은 revision 번호를 가져도 섞이지 않는다.
- register 제안은 지금처럼 `review` 턴을 만든다. review packet의 `# Design`·`# Goal card`는 그 초안 id의 현재 revision이다. 리뷰 run은 초안 id와 revision을 결과에 기록한다.
- 등록 transaction: `BeginDesignReviewRegistration`이 지금 하던 검사(정지·출처·결정 카드·대기 입력)에 더해 같은 writer transaction 안에서 다음을 한다. (1) `design_drafts`의 현재 revision이 리뷰한 revision과 같은지 확인한다. 다르면 `ErrDesignDraftChanged`이고 지금 문구대로 `FailDesignTurn`한다. (2) 초안의 `goal_id`가 비어 있으면 `AddGoalTx`, 있으면 저장된 Task 중 카드에 없는 Task(자동 `goal-review` 포함)를 저장값 그대로 카드에 덧붙인 JSON으로 `UpdateGoalTx(by="designer")`를 부른다. (3) 성공하면 같은 transaction에서 초안의 `goal_id`·`registered_at`·`registered_run`(이 리뷰 run id)을 채운다. `UpdateGoalTx`의 거부(`goal_completed`·`review_started`·`deps_changed` 등)는 transaction을 되돌리고 그 사유를 `notice`로 남긴다. 그 뒤 외부 `RegisterGoal` callback은 issue 생성(새 Goal) 또는 issue 본문·checklist 편집(갱신)만 하며(`issueService`의 Goal 쓰기 부분은 CLI `goal add`에만 남는다), 실패는 지금처럼 경고 `notice`로 남긴다. `theora goal issue <goal>`은 issue가 없으면 만들고 있으면 현재 등록본으로 본문·checklist를 다시 쓰도록 바꿔(`cmd/theora/goal_issue.go:195`의 번호만 출력하고 끝내는 분기를 편집으로), 생성·편집 실패 둘 다 이 명령이 뒤를 잇는다. `FinishDesignReviewRegistration`은 답·notice만 적고 열린 턴을 실패시키지 않는다. `resetDesignRegistration`은 초안의 `registered_run`이 그 PASS run id와 같은지로 결과를 확인한다. PASS 결과 저장과 Goal 쓰기 사이에 끊기면 `registered_run`이 다르므로 등록하지 않은 것으로 보고 지금 문구대로 다시 요청하게 한다.
- 새 대화: `reply.decision`의 option id가 `new-chat`이면 그 질문을 낳은 사용자 턴을 `source`로 둔다. `AnswerDesignChoice`가 `new-chat`을 받으면 같은 transaction에서 새 대화(제목은 그 사용자 글 첫 줄 60 rune, `mode`·`folders`는 원래 대화 값)를 만들고 그 사용자 글·첨부를 `ready` 입력으로 복사한 뒤, 원래 대화의 answer 턴에 `새 대화 <id>로 옮겼습니다`를 답으로 적는다. 다른 option은 지금과 같다. 설계자 계약에 "주제가 다르면 `new-chat` 옵션이 든 결정 카드로 한 번 묻는다. 거절하면 같은 대화에서 계속한다"를 적는다.
- `update_card`는 그대로다.

## 6. 대화 압축과 초기화

- 자동: 턴 시작 때 `# Conversation` 본문이 39,900 rune을 넘으면 압축을 먼저 돈다. 대상은 압축되지 않은 완료 턴 중 오래된 쪽부터 본문 합이 절반이 될 때까지의 턴이다(최신 완료 턴은 남긴다). 미완료 턴(ready·queued·steer·running)은 대상이 아니며 나중에 완료되면 문맥에 든다.
- 수동: Telegram `/compact`와 콘솔 대화 메뉴 "압축"은 압축되지 않은 완료 턴 전부가 대상이다.
- 압축 요청: `agent.ChatCheckpointRequest(spec, prior []byte, removed string)`을 새로 두어 `checkpointRequest`와 같은 `codex.Request`(`CheckpointInstructions`·`checkpointOutputSchema`·`checkpointInputHead`, provider·model은 대화 model snapshot)를 돌려준다. 입력의 `# 이전 checkpoint`는 `design_chats.checkpoint`의 다섯 필드, `# 제거되는 기록`은 대상 턴 블록이다. `CheckpointInstructions`는 바꾸지 않는다. 응답 JSON은 `mergeCheckpoint`의 다섯 필드 규칙(`decisions`·`notes` 합집합, 나머지 교체, null은 이전 값 유지)으로 이전 값과 합쳐 JSON 그대로 `checkpoint`에 저장한다. 대상 턴에 `compacted_at`을 찍고, 대상 턴 run 중 `AssistantTaintedRuns`가 참인 것이 있으면 `checkpoint_tainted=1`로 둔다(한 번 참이면 `/reset`까지 유지). events에 `compaction` note(`{chat, removed_turns, chars_before, chars_after, tainted}`)를 남긴다.
- 실패(provider 오류·JSON 불일치·입력이 줄지 않음)는 `compaction_failed` note를 남기고 그 턴은 압축 없이 진행한다. 자동 압축은 턴마다 한 번만 시도한다.
- `/reset`과 콘솔 "초기화": 압축되지 않은 완료 턴 전부에 `compacted_at`을 찍고 `checkpoint=''`, `checkpoint_tainted=0`으로 둔다. 턴·초안은 남는다. 화면 기록은 그대로 보인다.
- 압축 run은 대화 job 자리에서 stage `design`으로 돌고 turn kind는 `compact`다. 답은 `압축했습니다 (<n>턴)`이다.

## 7. 메모리 선택

- 메모리 폴더는 지금 `.theora/assistant/memory`다. `MEMORY.md`는 색인이며 각 줄은 `- [제목](파일.md) — <description>`이다. 주제 본문은 같은 폴더의 Markdown 파일이다. 설계자 계약에 "주제 파일 첫 줄은 description이고 색인 줄과 같게 유지한다. 모델이 쓰고 사람이 고친다"를 적는다.
- 턴 시작 때 `pickMemory`: 색인 줄마다 `codex.JudgeQuestion{ID:<파일>, Instructions:"이 주제가 지금 사용자 요청을 처리하는 데 필요한가: <description>", True:"필요하다", False:"필요하지 않다"}`를 만들고, state는 이번 사용자 글(질문 답이면 질문과 답)과 직전 답을 `buildJudgeInput`과 같은 6,000 rune 안에 넣어 `judgeCall(ctx, "memory", …)` → `Nouls` 한 번(60초)으로 받는다. 답이 없거나 0~1 밖인 주제는 오류로 보고 fallback한다. p≥0.7인 주제를 p 내림차순으로 본문 합 12,000 rune까지 `# Memory`에 `## <제목>` 아래 넣는다. 색인 줄은 항상 넣는다.
- Jev 꺼짐(`ErrJudgeOff`)·오류·주제 없음이면 색인 8,000 rune만 넣고 note에 사유를 적는다(교훈 선택의 `judge_off`·`judge_error`와 같은 형태). 월 상한·401 중단은 `judgeCall`이 지금처럼 맡는다.
- `judge_usage.purpose`에 `memory`를 더한다(§5.1 CHECK 재구성 행, `assistant_review` 때와 같은 방식). `events`에 `memory_pick` note(`{given:[파일…], scores, outcome}`)를 남긴다.
- 오염된 턴의 메모리 폴더 쓰기는 지금처럼 승인 카드다.

## 8. 설정·콘솔·Telegram·계약

- 설정: `assistant` 키와 `Assistant{Name, Mode, Folders, Rules, DetectThreshold}`는 그대로다. `mode`·`folders`의 뜻만 "새 대화의 기본값"이 된다. `SaveAssistantSettings`의 끄기(키 삭제)를 없앤다. 키가 없으면 `DefaultAssistant()`다. 사진 파일 `.theora/data/assistant-avatar`는 그대로다. 규칙은 지금처럼 성공한 "항상" 결정 뒤 저장한다.
- Low 라벨: 폴더 라벨의 기준은 "sandbox 모드인 모든 대화의 `folders` 합집합 + 설정 기본값 `assistant.folders`(기본 mode가 sandbox일 때) + 공용 tmp"다. 기본값이 늘 합집합에 들어 있으므로 기본값을 복사해 만든 새 대화는 생성 때 따로 라벨을 붙일 일이 없다. `SetDesignChatScope`·`DeleteDesignChat`·설정 기본값 저장 뒤 합집합을 다시 계산해 새로 든 폴더에 라벨을 붙이고 합집합에서 빠진 폴더만 해제한다. 실행 중인 run의 정책 snapshot은 보지 않는다(해제된 폴더 쓰기는 그 도구 호출이 오류로 끝나고 모델에게 보인다).
- 콘솔 경로: `/assistant`·`/api/assistant`·`/assistant/decide`·`/assistant/undo`·`/settings/assistant`(화면)을 지우고 `/design/decide`·`/design/undo`로 옮긴다. `/settings/assistant`·`/settings/assistant/rule`·`/settings/assistant/avatar[/delete]`·`/api/assistant/avatar` 쓰기·읽기 경로는 이름을 두고 본문에서 `enabled`를 뺀다. `/api/design/<id>`가 모든 대화에 `asks`·`blocked`·`undo`·`drafts`(id·title·revision·goal_id)·`mode`·`folders`·`checkpoint` 유무를 돌려준다. 새 쓰기 경로 `/design/delete`(`{chat}`, 실행 중 409), `/design/scope`(`{chat, mode, folders}`), `/design/compact`(`{chat}`), `/design/reset`(`{chat}`).
- 화면: 대화 목록에 Telegram 대화가 `Telegram` 배지로 보인다. 대화 화면 머리에 이름·사진, 메뉴에 설정(모드·폴더)·압축·초기화·삭제가 있다. 삭제는 dialog 확인 한 번이다. 승인 카드·차단·되돌리기는 모든 대화 턴에 지금 `assistantTurn`대로 그린다. 초안 칸은 열린 초안 목록과 선택한 초안 본문이다. 설정 탭의 비서 절은 "대화" 절이 되어 프로필(사진·이름)·새 대화 기본 범위(모드·폴더)·외부 글 경계·허락 규칙이 남고 켜기/끄기는 없다.
- Telegram: `briefRequest`의 비서 분기를 `cfg.Assistant` 조건 없이 `TelegramChat`으로 받는다. `/compact`·`/reset`을 `control` 분기 뒤에 둔다. 송신 키는 `assistant-out`·`assistant-ask`·`assistant-blocked` 그대로다(보낸 메시지 중복 방지 키이며 표시되지 않는다). 도움말에 두 명령을 더한다.
- 계약: `roles/assistant/`를 지운다. `roles/designer/agent.md`에 비서 `agent.md`의 "Authority and external content"·"Files and safe changes"·"Memory across turns"·"Theora operations" 절을 옮기고 "you do not implement, run checks, modify repository files" 문장을 "설계와 등록은 초안으로 하고, 그 밖의 PC 작업은 정책 안에서 직접 한다"로 바꾼다. `roles/designer/tools.md`에 비서 `tools.md`의 PC file tools·run·MCP 절을 옮기고 `tools.md:3`의 "no write_file, edit_file, run" 문장을 지운다. `reply(text, draft_action?, decision?)` 하나다. 이름은 packet `이름:` 줄로 받는다.
- DESIGN: 1-15의 절을 현재 동작으로 다시 쓴다. §12.10은 지우고 §12.6에 도구·정책·메모리·새 대화 카드를 적는다. §7.3 "MCP와 PC 비서"는 "대화 도구"로, §11.5는 기본 범위 뜻으로, §19.5는 Telegram 대화·`/compact`·`/reset`으로, §20은 초안 표·packet·압축·삭제·등록 transaction으로 고친다. TESTS.md의 비서 항목은 대화 항목으로 합치고 아래 Task의 테스트 계약을 더한다.

## 9. 하지 않는 것

1. embedding 기반 메모리 선택. Jev 호출이 무거워지는 주제 수가 실제로 나오면 그때 본다.
2. Goal 삭제. `goal close`는 행을 남기며, 닫힌 Goal 표시는 done 접기 규칙으로 충분하다.
3. 대화별 메모리. 메모리는 프로젝트 전역 하나다.
4. 대화 보관(archive)·검색. 삭제만 둔다.
5. 압축 요약 품질 측정과 임계값 조정. 지금 비서의 39,900 rune과 run 압축의 절반 규칙을 그대로 쓴다.
6. Telegram에서 초안·등록·결정 카드 조작. Telegram 대화는 글과 답만 오간다. 승인 카드는 지금처럼 온다.
7. 다른 저장소(project-add)의 대화. 같은 코드가 돌지만 이 Goal의 확인 범위는 Theora 프로젝트다.
8. `telegram_messages` 송신 키, 설정 키, 사진·메모리 경로의 이름 변경. 옛 `draft` 열의 백필.
9. 실행 중 run의 정책 snapshot을 보는 라벨 해제 보류.

## 10. Task

1. **`chat-store` — 초안 표·대화 설정·삭제·Telegram 조회를 store에 더한다** (약 300줄) — §2. 부족한 것: 1-1(store 조회 조건), 1-6(표), 1-7(store 잠금·dispatch·`AddGoalTx`·`UpdateGoalTx`), 1-13(삭제 store). 더하기와 조건 완화만 하며 기존 함수·오류 값을 지우지 않는다. 완료 조건 테스트: `TestDesignDrafts`(한 대화에 초안 둘 upsert·revision 증가·goal_id 독립, goal_id가 있는 대화에 turn insert·draft save·dispatch가 성공한다), `TestChatDelete`(run이 연결된 미완료 턴이 있으면 `ErrDesignChatRunning`, 없으면 턴·첨부·초안·대화 행이 없어지고 goals·runs·events는 남는다), `TestTelegramChatLookup`(있으면 commit 없이 읽고 없을 때만 잠금 안에서 하나 만든다, `kind='telegram'`, `PendingAssistantAsks`가 일반 대화의 ask도 돌려준다), `TestDesignChatScope`(mode·folders 검증 실패는 저장하지 않고 새 대화가 설정 기본값을 복사한다), `TestGoalWriteTx`(`AddGoalTx`·`UpdateGoalTx`가 바깥 transaction 되돌림에 함께 되돌려진다). 변경 허용 경로: `core/store/`, `docs/core/design/05-storage.md`, `docs/core/design/20-design-chat.md`, `docs/core/TESTS.md`. touches: `core/store/schema.sql`, `core/store/design_chats.go`, `core/store/design_delivery.go`, `core/store/assistant.go`, `core/store/assistant_asks.go`, `core/store/tasks.go`, `core/store/goal_update.go`, `core/store/judge_usage_rebuild.go`, `docs/core/design/05-storage.md`, `docs/core/design/20-design-chat.md`, `docs/core/TESTS.md`. deps: 없음.

   brief — 왜: 초안이 대화당 하나이고 등록이 대화와 dispatch를 잠그며 비서 대화가 kind로 갈라져 있고 삭제가 없다. 무엇을: `design_drafts` 표, 대화 `mode`·`folders`·`checkpoint`·`checkpoint_tainted`와 턴 `compacted_at` 열, 잠금 없는 `designChatForWrite`와 dispatch, `DeleteDesignChat`, `TelegramChat`, kind 조건 없는 ask 조회, `AddGoalTx`·`UpdateGoalTx`, `judge_usage` purpose `memory`. 어떻게: 지금 `AssistantChat` 조회 방식과 §5.1 보충 표 형식을 그대로 쓰고 기존 메서드는 tx 변형을 감싼다.

2. **`chat-run` — 모든 대화에 같은 도구·정책·packet을 준다** (약 320줄) — §3, §4. 부족한 것: 1-1(engine·agent), 1-2, 1-3(정책 조립), 1-4, 1-5, 1-14. 완료 조건 테스트: `TestChatTurn`(일반 대화 턴이 write_file·run·save_draft·reply를 한 run에서 쓰고 정책·승인 카드·되돌림이 지금 `TestAssistantTurn`의 사례대로 동작한다, run 연결 턴은 재시작 뒤 재실행되지 않고 review 턴은 재실행된다), `TestChatPacket`(packet 순서가 §4이고 `# Conversation`에 이전 run의 tool 결과·notice가 없으며 `# Draft`에 goal_id 없는 초안만 있고 `## Base`에 HEAD와 미커밋 건수가 있다. `# Checkpoint` 절·`compacted_at` 턴 제외·`checkpoint_tainted` 시작 오염은 store 조회가 `chat-checkpoint` touches라 그 Task가 검증한다), `TestDesignNoWorktree`(설계 턴 뒤 `.theora/worktrees/designer-*`가 생기지 않는다). 변경 허용 경로: `core/agent/`, `core/engine/`, `core/config/`, `roles/designer/`, `roles/assistant/`, `docs/core/design/07-agent.md`, `docs/core/design/11-config.md`, `docs/core/design/12-roles.md`, `docs/core/design/13-security.md`, `docs/core/design/15-engine.md`, `docs/core/design/20-design-chat.md`, `docs/core/TESTS.md`. touches: `core/agent/schema.go`, `core/agent/assistant.go`, `core/agent/assistant_run.go`, `core/agent/designer.go`, `core/agent/mcp.go`, `core/agent/loop.go`, `core/engine/designer.go`, `core/engine/designer_continue.go`, `core/engine/designer_packet.go`, `core/engine/assistant.go`, `core/engine/assistant_ask.go`, `core/config/assistant.go`, `roles/designer/agent.md`, `roles/designer/tools.md`, `docs/core/design/07-agent.md`, `docs/core/design/11-config.md`, `docs/core/design/12-roles.md`, `docs/core/design/13-security.md`, `docs/core/design/15-engine.md`, `docs/core/design/20-design-chat.md`, `docs/core/TESTS.md`. deps: chat-store.

   brief — 왜: 도구·정책·문맥·worktree가 대화 종류로 갈라져 있다. 무엇을: 한 tool 집합, 설정 규칙·threshold + 대화 `mode`·`folders`로 만든 정책, 사용자 글·답만 잇는 packet, worktree 없음, 끊긴 run 턴 재실행 금지, 합쳐진 designer 계약, `roles/assistant/` 삭제. 어떻게: `runAssistantTurn`의 조립을 `designSpec`에 합치고 `designContinue`와 worktree 코드를 지운다.

3. **`chat-register` — 초안 단위로 한 transaction에서 등록·갱신하고 새 대화 카드를 둔다** (약 260줄) — §5. 부족한 것: 1-6(리뷰 이력), 1-7(engine·등록 transaction), 1-8(engine), 1-9. 완료 조건 테스트: `TestDraftRegister`(PASS면 goal_id 없는 초안은 Goal 추가, 있는 초안은 갱신이 같은 transaction에서 일어나고 초안에 goal_id가 연결되며 대화가 계속 입력을 받는다, 자동 goal-review가 붙은 다중 Task Goal을 고쳐 다시 등록하면 성공한다, 리뷰 뒤 revision이 바뀌면 Goal을 쓰지 않고 notice를 남긴다, `UpdateGoalTx` 거부는 되돌려지고 사유가 notice에 있다, issue callback 실패는 Goal을 남기고 경고 notice를 남긴다, PASS 저장 뒤 Goal 쓰기 전에 끊기면 재시작 뒤 등록하지 않은 것으로 보고 Goal 쓰기 뒤에 끊기면 `registered_run`으로 성공을 확인한다), `TestGoalIssueSync`(`theora goal issue`가 issue가 있으면 현재 등록본으로 본문을 다시 쓴다), `TestDraftReviewHistory`(초안 A r1 CHANGES 뒤 초안 B r1 리뷰가 막히지 않고 A의 findings를 받지 않는다), `TestNewChatChoice`(option `new-chat` 답이 새 대화와 ready 입력을 만들고 원래 대화 answer 턴에 안내가 있다, 다른 option은 지금과 같다), `TestDesignDecisions`에서 delete 사례 제거. 변경 허용 경로: `core/engine/`, `core/store/`, `core/agent/designer.go`, `core/agent/design_choice.go`, `cmd/theora/console_design_choices.go`, `cmd/theora/console_write.go`, `cmd/theora/run.go`, `cmd/theora/goal_issue.go`, `roles/designer/`, `docs/core/design/20-design-chat.md`, `docs/core/TESTS.md`. touches: `core/engine/design_review.go`, `core/engine/designer.go`, `core/engine/types.go`, `core/store/design_reviews.go`, `core/store/design_choices.go`, `core/store/design_decisions.go`, `core/agent/designer.go`, `cmd/theora/console_write.go`, `cmd/theora/run.go`, `cmd/theora/goal_issue.go`, `roles/designer/agent.md`, `roles/designer/tools.md`, `docs/core/design/20-design-chat.md`, `docs/core/TESTS.md`. deps: chat-run.

   brief — 왜: 등록이 Goal 쓰기와 초안 검사가 따로 일어나고 대화를 끝내며 등록 뒤 갱신 길이 없고 리뷰 이력이 대화 단위이며 주제가 바뀌어도 한 대화에 쌓인다. 무엇을: 초안별 등록·갱신을 한 transaction으로(`registered_run` 기록), issue 생성·편집은 그 뒤에 `goal issue`가 잇고, 초안 id별 리뷰 이력, delete 제거, `new-chat` 결정 옵션. 어떻게: `BeginDesignReviewRegistration`에 `AddGoalTx`·`UpdateGoalTx`를 넣고 `RegisterGoal` callback을 issue 전용으로 줄이며 `AnswerDesignChoice`에 분기를 더한다.

4. **`chat-checkpoint` — 대화를 checkpoint로 접고 초기화한다** (약 240줄) — §6. 부족한 것: 1-11. 완료 조건 테스트: `TestChatCheckpoint`(39,900 rune 초과 대화가 턴 시작 때 절반까지 접혀 대상 턴에 `compacted_at`이 찍히고 다음 packet에 `# Checkpoint`와 남은 턴만 있다(`compacted_at` 턴 제외), `checkpoint_tainted=1`이면 시작 오염이다, 연속 두 번 압축해도 첫 압축의 decisions와 null 필드의 이전 값이 남는다, 오염된 턴을 접으면 `checkpoint_tainted=1`이고 다음 턴 메모리 쓰기가 승인 카드다, 완료되지 않은 queued 입력은 접히지 않고 나중에 완료되면 문맥에 든다, 수동 압축은 완료 턴 전부를 접는다, 실패는 `compaction_failed` note를 남기고 턴이 진행된다, `/reset`은 checkpoint와 오염을 비우고 표식만 찍으며 턴은 남는다), `TestChatCheckpointRequest`(`agent.ChatCheckpointRequest`가 `CheckpointRequest`로 판정되고 instructions가 `CheckpointInstructions`와 같다). 변경 허용 경로: `core/agent/`, `core/engine/`, `core/store/`, `docs/core/design/07-agent.md`, `docs/core/design/20-design-chat.md`, `docs/core/TESTS.md`. touches: `core/agent/compaction_run.go`, `core/agent/checkpoint.go`, `core/engine/designer.go`, `core/engine/designer_packet.go`, `core/engine/assistant.go`, `core/store/design_chats.go`, `docs/core/design/07-agent.md`, `docs/core/design/20-design-chat.md`, `docs/core/TESTS.md`. deps: chat-run.

   brief — 왜: 긴 대화가 오래된 턴을 말없이 버리고 그 턴의 오염도 사라진다. 무엇을: 자동·수동 압축으로 다섯 필드 checkpoint를 병합 저장, 턴별 표식, 오염 유지, 초기화. 어떻게: run 압축의 요청 상수·schema·`mergeCheckpoint` 규칙을 대화 턴 블록에 적용하는 `ChatCheckpointRequest` 하나를 더한다.

5. **`chat-memory` — 전역 메모리를 Jev로 골라 넣는다** (약 200줄) — §7. 부족한 것: 1-10. 완료 조건 테스트: `TestMemoryPick`(색인 세 줄 중 p≥0.7인 둘의 본문만 `# Memory`에 p 순으로 들어가고 색인은 늘 들어가며 `judge_usage.purpose='memory'` 행과 `memory_pick` note가 있다, 답이 없거나 범위 밖인 주제는 fallback이다, Jev 꺼짐은 색인 8,000 rune만 넣고 note에 `judge_off`가 있다, 12,000 rune 초과분은 잘린다). 변경 허용 경로: `core/engine/`, `core/store/`, `roles/designer/`, `docs/core/design/12-roles.md`, `docs/core/design/05-storage.md`, `docs/core/TESTS.md`. touches: `core/engine/memory_pick.go`, `core/engine/designer_packet.go`, `core/engine/assistant.go`, `roles/designer/agent.md`, `docs/core/design/12-roles.md`, `docs/core/design/05-storage.md`, `docs/core/TESTS.md`. deps: chat-run.

   brief — 왜: 메모리가 비서 전용이고 색인만 통째로 들어간다. 무엇을: 색인 description을 Jev로 판정해 맞는 주제 본문만 넣는다. 어떻게: `lessonScores`의 질문 구조·`judgeCall`·fallback 틀을 그대로 쓴다.

6. **`chat-console` — 콘솔을 한 대화 화면과 대화 설정으로 바꾼다** (약 320줄) — §8(설정·라벨·콘솔). 부족한 것: 1-3(설정·라벨), 1-13, 1-15(§18·§11). 이 Task가 `ErrDesignChatRegistered`·`ErrDesignRegistering`·`designMessageConfirmation`의 kind 분기·`/assistant` 경로를 지운다. 완료 조건 테스트: `TestConsoleChat`(`/api/design/<id>`에 asks·blocked·undo·drafts·mode·folders가 있고 `/assistant`·`/api/assistant` 경로가 404다, `/design/delete`가 실행 중 409·아니면 삭제, `/design/scope`가 검증 실패를 거부하고 성공 때 라벨을 적용한다, 같은 폴더를 쓰는 sandbox 대화 둘 중 하나가 폴더를 빼도 라벨이 남고 둘 다 빼면 해제된다, 아무 대화도 쓰지 않는 폴더를 기본값으로 저장하면 라벨이 붙고 그 뒤 만든 대화의 sandbox 쓰기가 성공한다, `/design/compact`·`/design/reset`이 §6 상태를 만든다, `/settings/assistant`가 `enabled`를 받지 않고 키 삭제를 하지 않는다), `TestAssistantAvatar` 유지, `node --test cmd/theora/console_chat_test.mjs`(목록의 Telegram 배지, 대화 메뉴 네 항목, 초안 목록 선택, 설정 탭 대화 절). 변경 허용 경로: `cmd/theora/`, `core/config/`, `core/store/design_chats.go`, `docs/core/design/18-console.md`, `docs/core/design/11-config.md`, `docs/core/TESTS.md`. touches: `cmd/theora/console_api.go`, `cmd/theora/console_design.go`, `cmd/theora/console_design_stop.go`, `cmd/theora/console_assistant.go`, `cmd/theora/console_assistant_settings.go`, `cmd/theora/console_settings.go`, `cmd/theora/console_write.go`, `cmd/theora/console/index.html`, `cmd/theora/console/console.js`, `cmd/theora/console/design.js`, `cmd/theora/console/views.js`, `core/config/assistant.go`, `core/store/design_chats.go`, `docs/core/design/18-console.md`, `docs/core/design/11-config.md`, `docs/core/TESTS.md`. deps: chat-register, chat-checkpoint, chat-memory.

   brief — 왜: 비서 화면·설정·API가 설계 화면과 따로 있고 삭제·압축·대화 설정 UI가 없으며 라벨 해제가 대화 하나 기준이다. 무엇을: 한 대화 화면(승인 카드·되돌림·초안 목록·메뉴), 켜기 없는 설정, 합집합 기준 라벨, `/design/delete|scope|compact|reset`. 어떻게: `consoleAssistantAPI`의 asks·blocked·undo 조립을 `/api/design/<id>`로 옮기고 `assistantLabels`를 합집합 입력으로 바꾼다.

7. **`chat-telegram` — Telegram 글을 Telegram 대화로 받고 압축·초기화 명령을 둔다** (약 150줄) — §8(Telegram). 부족한 것: 1-12, 1-15(§19). 이 Task가 `AssistantChat`과 그 테스트를 지운다. 완료 조건 테스트: `TestTelegramChat`(일반 글이 `kind='telegram'` 대화의 queue 입력이 되고 답이 `assistant-out` 키로 돌아온다, 일반 대화 run의 승인 요청이 카드로 송신되고 답장이 그 요청에 결정된다, `/compact`·`/reset`이 §6 상태를 만들고 결과 문구를 보낸다, 대화를 지운 뒤 다음 글이 새 대화를 만든다), `TestTelegramConversation` 유지. 변경 허용 경로: `cmd/theora/telegram_assistant.go`, `cmd/theora/telegram_brief.go`, `cmd/theora/telegram_poll.go`, `cmd/theora/telegram_notices.go`, `cmd/theora/telegram_assistant_contract_test.go`, `cmd/theora/contracts_test.go`, `core/store/assistant.go`, `core/store/contract_assistant_chat_test.go`, `docs/core/design/19-notify.md`, `docs/core/TESTS.md`. touches: `cmd/theora/telegram_assistant.go`, `cmd/theora/telegram_brief.go`, `cmd/theora/telegram_poll.go`, `cmd/theora/telegram_notices.go`, `core/store/assistant.go`, `docs/core/design/19-notify.md`, `docs/core/TESTS.md`. deps: chat-console.

   brief — 왜: Telegram 입력이 비서 설정 유무에 묶여 있고 압축·초기화 명령이 없다. 무엇을: `TelegramChat`으로 받는 일반 글, 모든 대화의 승인 카드, `/compact`·`/reset`, `AssistantChat` 삭제. 어떻게: `briefRequest`의 비서 분기와 `telegramAssistantNotices`를 그대로 두고 조회·명령만 바꾼다.

리뷰 전 필수 검사는 각 Task의 테스트와 `go test ./core/... ./cmd/... -count=1`이며, Go contract test가 준비를 주는 `.mjs` fixture는 그 안에서 돈다. 전체 검사는 gate가 한다. 착륙 뒤 운영 관찰(§0의 (a)~(e))은 사용자가 한다.
