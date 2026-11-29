---
description: Goal 카드 입력과 등록·갱신·닫기, 설계 대화·결정 카드·초안·독립 설계 검토와 그 수정·자동 중단 규칙, Goal 대화의 사람 답 접수, 비교 Goal과 되돌림 Goal
---

# Goal 설계 대화와 등록

Goal은 사용자가 정한 결과이고 로컬 Goal 카드가 정본이다. GitHub issue는 사본이다. 카드의 검증은 `core/graph/spec.go`의 `ParseNewGoalSpec`(새 카드)·`ParseDraftGoalSpec`(초안)·`ParseGoalSpec`(기등록 카드 전체)이 하고([[Task-생명주기]]), 저장은 `core/store`의 `AddGoal`(한 트랜잭션)이 한다([[저장소-Store]]). 번호 체계 전체는 [[번호-정본-식별자]]다.

## 등록 경로 두 개

1. **설계 대화(기본).** 콘솔에서 프로젝트를 고르고 설계자(`designer`)와 대화한다. 설계자가 `save_draft`로 설계 Markdown과 Goal 카드를 저장한다(revision 증가). 독립 검토자가 제안된 판본을 설계 리뷰하고, PASS 뒤에 사람이 등록을 요청한 경우에만 등록한다(검토 통과 뒤 엔진이 낸 등록 카드에서 등록을 고르는 것도 요청이다). 설계 검토 PASS만으로는 등록하거나 실행하지 않는다. 카드 최상위 `id`가 기등록 `G-<n>`이면 새 Goal 등록이 아니라 그 Goal의 갱신이다. 등록 전 초안은 번호 대신 대화 안 순번 `D-<k>`로 식별한다 → [[번호-정본-식별자#설계 초안은 대화 안 순번 D-<k>]]. 새 Goal을 처음 등록하면 그 설계 대화가 조건부로 그 Goal의 대화(Goal 대화)가 된다 → [[Goal-대화#Goal 대화는 어떻게 생기나]].
2. **CLI JSON.** `theora goal add <goal.json>`이 같은 카드 형식을 직접 등록한다. 대화의 독립 설계 검토는 거치지 않지만 구현 뒤 gate·독립 검토는 같다(`README.md`).

새 Goal 카드 필드는 `title`(1–40자, 언어 검사 없음), `spec`, `summary`, `defect_of`(`G-<n>/T-<m>`), `related_goals`(`["G-<n>", ...]`), `design`, `tasks`(1개 이상)이고, 엔진이 등록 때 `G-<n>`과 `T-<m>`을 붙이므로 Goal·Task의 `id`는 거부한다(`ParseNewGoalSpec`). 기등록 Goal의 카드 출력과 수정 초안만 최상위 `id`(`G-<n>`)와 기존 Task `id`(`T-<m>`)를 가진다. Task 필드는 `title`, `spec`, `deps`(같은 카드 Task는 1-based 순번 문자열, 기등록 Task는 `G-<n>/T-<m>`), `touches`(1–50), `allowed`(touches를 포함해야 함), `brief`, `checks`(argv 8개 이하)다 → [[번호-정본-식별자#카드에서 번호를 쓰는 규칙]]. 모르는 키와 중복 키는 거부한다. `design`은 크기 상한이 없다 — `applyDesign`(`core/graph/spec.go`)은 문자열로 읽기만 하고 길이로 거부하지 않는다. 콘솔 `/goal/add`의 요청 본문은 16 MiB까지 받는다(`consoleGoalAddWriteRoutes`, `cmd/theora/console_goal_write.go`). HTTP 경계의 본문 상한은 남겨 무한 본문은 읽지 않는다. 모델 입력 예산은 카드 상한이 아니라 각 packet이 따로 정한다(설계 대화의 `designTextBudget` 등). id·title·spec·touches 같은 다른 필드의 길이 상한은 그대로다. 설계(`design`)는 Goal 카드의 열이며 저장소에 발행하지 않는다 — 그래서 사서 packet이 Goal 설계 전문을 카드에서 읽는다([[위키-파이프라인]]).

## 등록 전 gate 실행 파일 확인

새 Goal을 등록하는 다섯 진입점은 저장 전에 `engine.CheckGateRunnable`([[Gate와-검사#등록 때 실행 파일 확인]])을 부른다. 찾지 못한 실행 파일이 있으면(`ErrGateUnrunnable`) 아무것도 저장하지 않고 등록 표식도 자동 시작도 생기지 않는다.

| 진입점 | 호출 위치 | 거부 방식 |
| --- | --- | --- |
| `theora goal add` | `cmd/theora/tasks.go`의 `addGoalFromGit`, `ParseGoalSpec` 성공 뒤 `AddGoal` 전 | exit 2 |
| 콘솔 `/goal/add` | `cmd/theora/console_goal_write.go`의 `registerGoalCard` → `goal` | 400 |
| 설계 대화(검토 PASS 뒤 엔진) | `core/engine/design_review.go`의 `registerDesignReview`, `designPassAnswer` 뒤 `BeginDesignReviewRegistration` 전, `e.deps.ProjectPath` 기준 | 답은 남기고 turn Notice에 "Goal을 등록하지 못했습니다: …" |
| 설계 화면·받은편지함 등록 버튼 `/design/register` | `cmd/theora/console_design.go`의 `designRegister`, 입력 검사 뒤 `RegisterReadyDesign` 전 | 400 |
| 설계 대화의 등록 카드에서 `go` | `cmd/theora/console_design_choices.go`의 `designChoiceAnswer`, 카드 검사 뒤 `AnswerDesignChoice` 전 | 400, 카드는 대기 중으로 남음 |

- 설계 대화의 같은 호출이 Goal 갱신 등록도 덮는다. 버튼 쪽은 등록 준비 상태 초안을 그대로 둔다 — gate를 고친 뒤 같은 버튼으로 다시 등록할 수 있다.
- 이 검사 밖에 두는 것: `compare add`, `goal revert`, CLI `goal update`. revert는 이미 등록됐던 카드이고, compare는 별도 흐름이며, update는 기존 Goal의 부분 갱신이기 때문이다(`docs/core/DESIGN.md` §10 `goal add` 아래 설명).
- 테스트 자리: `cmd/theora/goal_gate_test.go`(CLI·콘솔), `cmd/theora/console_design_contract_test.go`(등록 버튼), `core/engine/draft_register_test.go`(설계 대화).

## 갱신·닫기·되돌림

- `goal update <patch.json>`은 바꿀 부분만 받는다(`ParseGoalPatch`). done Task 변경, Goal review 시작 뒤 설계 변경, cycle을 거부한다(`core/store/goal_update.go`). 패치는 최상위 `id: "G-<n>"`, `update[]`는 `id: "T-<m>"`, `add[]`는 `id` 없이 받는다. `add_deps`는 done·Goal 검토 Task(`GoalReview`)·비교 Task가 아니면 running·ready·paused Task에도 받으며 엔진이 선행을 담지 못한 attempt를 끝낸다(`drop_deps`는 여전히 pending·blocked만) → [[실행-중-선행-추가]].
- `goal close`는 미완료 Task를 닫는다(blocked `closed:`). running Task가 있거나 done이 아닌 Task에 열린 run(Goal 검토 Task 포함)이 있으면 거부하며(먼저 stop), done은 그대로 둔다. 성공한 close는 그 Goal의 웹 사본을 지운다 → [[웹-읽기-도구#사본 정리]]. `task reopen`으로 닫힘을 취소한다.
- `goal revert`는 착륙한 Goal을 되돌리는 Goal(Task의 `reverts` 열)을 등록한다. 대상 Goal 상태(`graph.GoalStatus`)는 `done`이거나 `closed`여야 한다. 남은 Task를 `goal close`로 닫고 버린 Goal도 이미 착륙한 Task는 되돌릴 수 있어야 하기 때문이다. `open`·`blocked`·실행 중이면 DB에 쓰지 않고 "완료되거나 닫힌 Goal만 되돌릴 수 있습니다"로 거절한다(`core/lang/*/cli.json`에 4개 언어 번역). 되돌림 Task는 병합 범위(`engine.MergeRange`)가 있는 Task에만 생기고 닫힌 Task는 범위가 없어 건너뛰므로, 닫힌 Goal에 착륙한 Task가 없거나 되돌릴 변경이 없으면 "되돌릴 변경이 없습니다"로 거절한다. 의존 Goal 확인(`revertDependents`: 열린 의존 Goal이면 거절)·카드 모양(`revertCard`)·정렬·등록 뒤 시작은 `done`과 `closed`에 같다. 되돌림 Task는 대상 범위를 되돌린 commit으로 시작한다(`cmd/theora/goal_revert.go`의 `goalRevert`·`revertLandings`, `core/engine/goal_revert.go`). 테스트 자리: `cmd/theora/goal_revert_contract_test.go`(`caseGoalRevertClosed`).
- 콘솔 Goal 개요의 "Goal 되돌리기" 버튼(`web/src/screens/detail/GoalTab.tsx`의 `GoalCommand`·`web/src/screens/workspace/GoalActions.tsx`)은 `done`이거나, done Task가 하나 이상인 `closed`에서만 보인다. done Task가 무변경으로 끝나 되돌릴 범위가 없을 수 있으므로 버튼은 판정하지 않고, 눌렀을 때 서버(`goalRevert`)의 거절 문구가 토스트로 나온다. 되돌릴 변경의 판정은 서버 한 곳이 한다(`web/src/screens/detail/GoalTab.test.tsx`).
- `compare add`는 비교 Goal(`goals.compare`)을 등록한다. 계획에는 영문 `id`가 없고 줄바꿈 없는 1–40자 `title`을 받으며 보고서는 `/compare/report/G-<n>`이다. 같은 Task를 서로 다른 모델·계약(arm)으로 돌려 grader가 채점한다. 비교 Task는 `Compare` 메타(`compareMeta`: 원본, pair, base, arm, 역할 셋)를 갖고 touches 겹침으로 막히지 않으며 분할하지 않는다(`core/engine/compare.go`, `grade.go`, `cmd/theora/compare.go`).
- 카드의 `defect_of`는 이 Goal이 고치는 결함의 원 Goal이고 `related_goals`는 함께 읽을 문맥일 뿐 실행 선행이 아니다.

## 설계 대화의 실행

- 대화·턴·초안·첨부는 `design_*` 표에 있다. 입력은 send·queue·steer이고 `request_id`로 멱등이다. steer는 도구 경계에서만 반영되고 stop은 provider 요청만 취소한다.
- 설계자 run은 슬롯 밖 예약 Task(`store.DesignGoal`/`DesignTask`, 둘 다 `-1`, [[번호-정본-식별자#예약 내부 행은 음수 seq]])이며 대화당 job 하나다(`core/engine/designer.go`의 `startDesigner`, `designers`). 슬롯 한도를 쓰지 않으므로 Task 병렬 한도와 무관하게 대화가 진행된다. 대화를 이어 갈 때는 이전 run의 대화를 이어 붙이지만(`designer_continue.go`), 직전 실행의 캐시가 이미 식었으면(응답 기록 시각에서 5분, TTL 없는 provider는 제외) 이어 붙이지 않고 checkpoint·대화 글·초안으로 새로 시작한다. 판정은 이어 받기용 문맥을 만들기 전과 만든 뒤 두 번이다 → [[캐시-유지-갱신#식은 캐시는 이어 받지 않는다]]. 문맥이 커지면 checkpoint로 압축한다(`chat_checkpoint.go`).
- 설계 리뷰는 `design_review` 단계의 reviewer run이다(`core/engine/design_review.go`). 검토할 초안 revision이 지금 초안과 다르면 검토하지 않는다(`designReviewMismatch`). 지적이면 설계자가 고쳐 다시 리뷰받는다. 같은 판본의 PASS는 등록 때 재사용한다(`reuseDesignReview`). 검토 턴은 설계자 대화를 이어 쓰지 않으므로 그 동안에도 설계자 대화의 캐시 유지 갱신이 계속 돈다(`runDesignWork`가 review 턴에서 `stopChatCache`를 부르지 않는다) → [[캐시-유지-갱신]].
- 설계 검토 지적의 수정 방식과 자동 수정의 중단 규칙은 아래 "설계 검토 지적은 원인부터 고치고 같은 지적이 되풀이되면 멈춘다" 절에 있다.
- 결정 카드(질문 1–4개, 추천 포함)는 선택지 답을 원자적으로 저장하고, 대기 중인 카드가 있는 대화에 사용자 메시지가 접수되면 같은 쓰기에서 그 카드를 닫는다(`core/store/design_choices.go`, `core/store/design_chats.go`). 아래 "결정 카드와 덧붙인 글" 절. 다른 주제는 새 대화로, 다른 프로젝트의 일은 `forward_chat`으로 넘긴다(`designer_forward.go`).
- 진행 표시는 `/api/design/stream/<chat>` SSE이다([[콘솔]]).

## 설계 검토 지적은 원인부터 고치고 같은 지적이 되풀이되면 멈춘다

설계 검토가 `changes_requested`이면 엔진이 설계자에게 자동 `revise` 턴을 이어 붙인다. 이 턴의 프롬프트는 지적 번호별 땜질 대신 원인부터 고치게 하고, 자동 수정은 지적 개수가 아니라 같은 막는 지적(`blocking`)이 되풀이될 때만 멈춘다. 이전에는 `blocking` 수가 직전 검토보다 줄지 않으면 멈췄다. 그래서 앞 지적이 해결되고 새 지적 하나만 나온 판(1 → 1)도 멈췄고, 사람이 "지적 내용이 다르면 진전인데 왜 멈췄나"라고 물어 규칙을 바꿨다. 판 수 상한은 두지 않는다. 매번 새 지적만 나와 계속 도는 경우는 사람이 대화의 검토 표를 보고 끼어든다. 근거 코드는 `core/engine/design_review.go`(`runDesignReview`·`finishDesignReview`)와 `core/engine/design_review_answer.go`다.

### 원인부터 고치게 하는 프롬프트와 패킷

- `designRevisePrompt`는 `# Review findings` 본문의 앞 세 줄(머리, `반영한 판본은 draft_action <action>으로 다시 제안한다.`, `설계 검토 r<rev> (run <id>)의 지적을 반영한다.`)을 그대로 두고 그 아래에 `designReviseGuidance`(공통 원인 묶기 → 한 문장 찾기 기준으로 전수 점검 → 주인 구조에서 수정 → `reply`에 원인·주인·찾기 기준·찾은 자리·처리)를 싣는다. 세 줄을 바꾸지 않는 이유는 콘솔(`web/src/screens/chat/turns/format.ts`의 `reviseRevision`)이 `설계 검토 r<N> (run <id>)` 줄을 파싱하기 때문이다.
- `designReviewPacket`은 이전 지적이 있을 때 `# Prior findings` 아래에 `designPriorGuidance`를 덧붙인다. `# Designer reply`의 주장은 검증 대상이며 `# Design` 전 절과 `# Goal card` 전 Task에 대조하고 해결 기준은 검토자 계약의 `Prior findings and dispositions`(`증상만 막음` 포함)를 따른다는 안내다.
- 설계자·검토자 계약 문장은 [[결함-원인-찾기#설계 대화에도 같은 순서를 쓴다]]에 있다. 새 도구 필드나 설계 전용 `cause` 판정기는 만들지 않았다.

### 수렴 판정과 중단

- 검토 결과가 `changes_requested`일 때 `finishDesignReviewResult`가 `applyDesignReviewConvergence`(`core/engine/design_review_answer.go`)를 부른다. 판정은 검토자가 남기는 `Finding.Reraises`(`core/agent/review.go`)를 따라가는 사슬이다. Task 리뷰의 되풀이 판정과 같은 규칙이며 `blockingFinding`(`core/engine/attempt_loop.go`)을 그대로 쓴다 → [[맴돌기-판정]].
- 사슬은 판 세 개가 필요하다. 이번 검토(R)의 요청 출처가 자동 수정 턴(`request.Kind == "revise"`)이어야 하고, 그 `revise`를 만든 직전 `review` 턴(P)과, P의 출처 `revise`를 만든 그 앞 `review` 턴(PP)을 `designReviewParent`가 `DesignDelivery.SourceTurnID`와 `designDeliveryAt`로 찾는다. 세 판 모두 같은 초안(`D-<k>`)의 `changes_requested`이고 재사용(`Reused`)이 아니어야 한다(`decodeDesignReviewResult`). P의 출처도 자동 수정이어야 하므로 P가 사람 입력 뒤 첫 검토이면 판정하지 않는다. PP의 출처는 따지지 않는다.
- R의 blocking 지적 i가 P의 blocking 지적 j를 `reraises`하고, j가 PP의 blocking 지적 k를 `reraises`하면 `r<PP>-k → r<P>-j → r<R>-i`가 되풀이 사슬이다. 세 지적의 심각도는 `blockingFinding`이 직접 확인한다(검토자 응답 검증은 번호만 보므로 앞 minor를 blocking으로 다시 올리는 응답도 들어온다). 사슬이 하나라도 있으면 `designReviewResult.Stalled`가 참이고 사슬 이름 목록이 `StalledChains`(`runs.result`의 `stalled_chains`, 번호와 화살표만 담아 언어와 무관)에 남는다. 개수 비교와 `prev_blocking`·`blocking` 필드는 없다. 앞 지적이 해결되고 새 지적만 나온 판, 한 번만 다시 올린 판은 이어진다.
- 판정은 저장된 run 결과와 delivery만 읽으므로 재시작해도 같다.
- `finishDesignReview`는 `Stalled`이면 다음 `revise`를 만들지 않고 `meta.Notice`에 `designReviewStalledNotice`의 안내(`r%d 설계 검토에서 같은 지적이 두 번 연달아 해결되지 않아(r1-1 → r2-1 → r3-1) 자동 수정을 멈췄습니다. …`, 사슬 이름은 `, `로 잇고 번역은 `core/lang/*/talk.json`)를 담아 `AnswerDesignTurnThen`으로 턴을 정상 완료한다. `FailDesignTurn`을 쓰지 않으므로 입력창과 대기열은 잠기지 않고, 완료된 턴의 `DisplayAnswer()`로 기존 미읽음 배지·Web Push가 나간다([[Web-Push-알림]]).
- **사람이 이어 가는 길(fail-open).** 사람 메시지(`Kind == ""`)나 결정 카드 답(`Kind == "answer"`)에서 설계자가 새 판본을 제안한 검토 턴은 `request.Kind != "revise"`라 판정하지 않고(`designReviewParent`가 빈 값을 돌려준다), 그 다음 자동 수정 검토도 P의 출처가 사람 입력이라 판정하지 않는다. 사슬은 세 번째 검토부터 성립하므로 새 수렴 구간에서 지적마다 자동 수정 두 판의 기회를 얻는다. 사슬의 PP가 사람 입력 뒤 첫 검토인 것은 허용되고, 사슬의 가운데 판 P가 사람 입력 뒤 검토이면 멈추지 않는다. 검토자 패킷의 `# Prior findings`는 `designReviewPriorAndRuns`가 같은 초안의 직전 `changes_requested` 지적을 그대로 전달해 원인 해결 검증은 이어진다.
- 임계값 설정 키는 없는 고정 규칙이다. 추가 모델·Git 호출은 없고 이미 읽은 run 결과 map과 delivery 목록에서 PP 결과 JSON 하나를 더 해석한다.
- 구조 검사의 파일 줄 수 상한 때문에 이 보조 함수들은 `design_review.go`가 아니라 `design_review_answer.go`에 있다(`docs/core/DESIGN.md`의 파일 크기 규칙).

### 멈춘 검토는 받은편지함에 올라온다

- `Store.DesignStalled`(`core/store/design_ready.go`)는 읽기 전용 단일 쿼리로(`DesignStalledDraft.Chains`는 같은 쿼리에서 `$.stalled_chains`를 읽는다) 다음을 모두 만족하는 초안만 돌려준다: 초안별 최신 `design_review` 턴이 정상 완료(`delivery='done'`, `error=''`)이고, 그 결과의 `revision`이 지금 초안 판본이며 `verdict`가 `changes_requested`이고 `stalled`가 참이며, 그 검토 턴 뒤에 취소되지 않은 `''`·`answer`·`revise`·`review` 턴이 없다. `task_question`이나 `compact` 같은 무관한 턴은 알림을 지우지 않는다. 대화 제목은 Goal 연결 대화면 Goal 제목(`goalRoomTitleSQL`), 아니면 `c.title`이다. DB 표·열은 바뀌지 않았다.
- `consoleActionInbox`(`cmd/theora/console_inbox.go`)가 행마다 `kind: design_stalled`(`id`는 `<chat>/<turn>`, `chat`, `revision`, `at`, `key`는 `design-stalled:<chat>/<turn>`)을 더한다. `design_ask`처럼 `goal` 없이 정수 id만 싣는다. 숨기기는 기존 `inbox-dismissed.json` 키만 쓰므로 대화·초안 상태를 바꾸지 않고, 사람이 입력하면 `NOT EXISTS` 조건이 즉시 행을 지우며, 나중 검토에서 또 멈추면 턴 id가 달라 새 키로 다시 뜬다.
- 화면: `web/src/screens/inbox/model.ts`가 종류 이름 `검토 멈춤`을 붙이고 `design_stalled`도 `/design/<chat>`로 연결한다. 즉시 실행 버튼은 없고 행 링크로 대화를 열어 지적과 방향을 보게 한다. 작업 공간은 `web/src/screens/workspace/model.ts`의 기존 알림 분류(`goal` 없이 `chat`만 가진 알림은 Goal 연결 대화면 그 Goal, 아니면 대화 항목)를 그대로 써서 `답이 필요함` 그룹에 올리고, `GoalList.tsx`의 `meta()`는 `design_stalled`를 진행 수(`item.progress`)·`design_ready`·`design_ask`보다 먼저 검사해 `검토 멈춤`을 가리지 않는다. 처음에는 이 검사가 뒤에 있어 Goal에 연결된 항목에서 라벨이 가려졌고 리뷰에서 고쳤다(`web/src/screens/workspace/WorkspaceDrafts.test.tsx`가 공존 케이스를 확인한다). 문구(`대화 %s의 설계 검토 r%d에서 같은 지적이 두 번 연달아 해결되지 않아(%s) 자동 수정을 멈췄습니다.`)는 `consoleActionInbox`가 사슬 이름을 넣어 만들고 번역은 `core/lang/*/notice.json`에 있다. 착륙 전에 개수만 담고 멈춘 옛 run(`prev_blocking`만 있는 결과)은 변환하지 않으므로 그 행은 사슬 칸이 빈 채 보이고 사람이 메시지를 보내거나 숨기면 사라진다.
- 테스트 자리: `core/engine/contract_design_review_convergence_test.go`(`TestDesignReviewConvergence`: 앞 지적이 풀린 판·한 번만 미해결인 판은 지속, 두 번 연달아 미해결이면 중단, minor로 시작한 사슬은 중단하지 않음, 사람 입력 뒤 재개), `core/store/contract_design_drafts_test.go`(`TestDesignStalled`), `cmd/theora/console_inbox_contract_test.go`(`stalled` 하위 테스트), `web/src/screens/inbox/InboxScreen.test.tsx`, `web/src/screens/workspace/WorkspaceDrafts.test.tsx`·`model.test.ts`. 규칙 한 줄은 `docs/core/DESIGN.md` 설계 대화 절에 있다. 이 위키는 착륙 뒤 실제 대화에서 중단·복귀를 관찰하거나 화면을 캡처한 결과를 읽지 못했다.

## Goal 대화의 사람 답은 답글이 결론 날 때 접수한다

구현자가 `wait_answer`로 사람의 답을 기다릴 때 그 질문은 Task의 Goal 대화에 올라온다([[Goal-대화]]). 이 대화에서 사람 답은 설계자가 더 물을 것 없이 답글을 끝낼 때에만 Task 입력이 된다. 이전에는 비종료 도구 `answer_task`가 호출 즉시 입력을 넣어 Task를 깨웠고, 그 뒤 같은 턴이 결정 카드로 끝나도 Task는 이미 그 답으로 진행했다. 사용자는 카드가 열린 대화가 이어진다고 여겼으므로 "대화에서 결론이 난 뒤에 Task를 움직이는 것"이 맞다고 정했다. 지금 구조는 이렇다.

- **접수 자리는 `reply`의 `task_answers`다.** 항목은 `{question, text}`(정본 질문 seq와 설계자 해석. `text`는 사람 원문이 아니며 원문은 엔진이 원천 대화와 따로 잇는다 → [[사람-답-원문과-해석]])이고 도구 `answer_task`는 없다. schema에는 접수가 열린 run에만 `task_answers`가 실린다(`core/agent/designer.go`의 `designerSchemas`). 접수가 열리는 조건은 `bindTaskAnswer`(`core/engine/task_answer.go`)가 정한다: Goal에 연결된 대화(`DesignChat.GoalID`), 사람 입력 턴(`kind`가 비었거나 `answer`)으로 이번 run이 실행 중인 턴, 외부 입력이 아닌 턴(`untrustedInput`), 그리고 그 Goal에 끝나지 않은 Task(done도 `closed:`도 아님)의 열린 질문이 하나 이상(`Store.GoalHasOpenQuestions`). 열리면 `Spec.CheckTaskAnswers`를 묶는다.
- **답글 검증은 agent에서, 쓰기는 한 번이다.** `parseDesignReply`·`parseTaskAnswers`(`core/agent/task_answer.go`)는 열리지 않은 run의 `task_answers`, 잘못된 항목·중복 질문, `decision` 또는 `draft_action`과의 동행을 tool_error로 돌려 모델이 다시 `reply`하게 한다. 통과한 항목은 `Store.CheckTaskAnswers`(`core/store/task_chat_answer.go`, 읽기 전용)로 확인한다. 대화의 Goal은 `taskAnswerGoal`이 `design_chats.goal_id`에서 읽고, 답마다 `taskAnswerQuestion`이 질문 seq의 `human_questions` 행이 그 Goal 것인지·다른 입력이 이미 답했는지·끝나지 않은 Task의 현재 열린 질문인지 보며 Task는 그 행에서 얻는다. 그래서 한 대화에서 같은 Goal의 여러 Task 질문에 한 답글로 답할 수 있다. 이 확인은 모델이 사람에게 접수 못 한 까닭을 말하게 하는 안내용이고, 진짜 쓰기는 `publishDesignTurn`(`core/engine/designer_continue.go`)이 `DesignTurnMeta.TaskAnswers`에 실어 `Store.AnswerDesignTurnThen`(`core/store/design_reviews.go`)에 넘길 때 같은 검사를 트랜잭션 안에서 반복하며(`insertTaskAnswers`) 답마다 그 질문의 Task에 입력(`human_answer`)을 넣고 턴 완료와 함께 커밋한다. 하나라도 실패하면 둘 다 없다. `Wake`는 커밋 뒤에 한다.
- **카드·후속 검토를 싣는 답글은 접수하지 못한다.** `checkDesignReply`가 답 목록이 `meta.Decision`이나 후속 턴(`next`, 검토·등록 제안)과 함께 오면 거절하므로, agent 검증을 지나친 조합도 입력을 만들지 못한다. 카드로 끝난 턴에서는 Task 입력이 생기지 않고 구현자는 계속 답을 기다린다. 사용자가 카드에 답하거나 글을 보낸 다음 턴의 `reply`가 `task_answers`를 보내면 그때 접수되어 Task가 다시 움직인다.
- **steer·중단·검토 턴은 입력이 없다.** steer로 끝나는 턴은 `publishDesignTurn`이 `meta.TaskAnswers`를 비우고 `AnswerDesignTurnThen`의 steer 갈래(`finishDesignSteered`)로 입력 없이 끝낸다. 검토(`review`) 턴과 엔진이 만드는 턴은 답 목록을 싣지 않으며 `FinishDesignReviewRegistration`은 답 목록이 있으면 거절한다.
- **글로만 되묻는 답글은 엔진이 가리지 않는다.** 엔진이 막는 것은 카드·`draft_action`과 같은 답글뿐이다. 카드 없이 글로 되묻는 답글에서 접수하지 않는 일은 설계자 규칙(`roles/designer/agent.md`의 "Goal 대화에서 사람 답 접수" 절, `roles/designer/tools.md`)이 맡는다: 더 물을 것이 남으면 접수 없이 먼저 묻고, 접수한 답글에는 Task가 그 답으로 다시 진행한다고 적는다. 글의 뜻을 모델로 검사하는 장치는 없다.
- **바뀌지 않은 것.** 사람이 직접 보내는 `theora task tell`·Task 상세 작성란의 답은 지금처럼 바로 접수된다. 구현자의 답 대기 기한(설정값, 기본 20분)과 `answer_wait` 재개 규칙, 접수 상태 줄은 그대로다 → [[Task-입력-표시]], [[Task-생명주기]]. 규칙 한 줄은 `docs/core/DESIGN.md`의 설계 대화 절(§20)에 있다.

테스트 자리: `core/agent/task_answer_test.go`(`TestTaskAnswerTool`: 도구 목록에 `answer_task` 없음, schema 노출 조건, 거절 조합), `core/store/task_chat_answer_test.go`(한 번의 쓰기·롤백·steer·카드 동행 거절), `core/engine/task_chat_context_test.go`(일반 대화·질문 없는 Goal 대화·전달 대화에서 `task_answers` 노출 범위), `core/engine/task_answer_test.go`·`core/engine/answer_wait_test.go`(카드로 끝난 턴은 입력이 없고 구현자가 계속 기다림). 이 위키는 착륙 뒤 실제 대화로 확인한 결과를 읽지 못했다.

## 결정 카드와 덧붙인 글

카드 답은 질문마다 선택지 하나와 덧붙인 글(선택)이다. 글은 고른 선택지 아래의 글 칸에서만 받고 첨부는 받지 않는다. 첨부와 일반 글은 대화 화면 아래의 기본 입력칸이 맡는다. 카드 안에 `직접 입력` 라디오는 없고, 카드가 대기 중이어도 기본 입력칸은 잠기지 않는다. 사용자 결정은 둘이다. 하나는 "입력칸에 쓰면 모든 질문 카드를 무시하고 그냥 대화가 되게 하자"(입력칸의 글을 카드의 직접 입력 답으로 받는 설계는 버려졌다)이고, 다른 하나는 선택지마다 덧붙일 글을 다시 두고 초안 작성·수정 여부와 Goal 등록 여부도 카드로 묻는 것이다(Goal choice-notes-asks의 설계). 카드 종류는 일반·`draft`·`revise`·`register` 넷이다.

### 서버: 메시지를 접수하는 쓰기가 카드를 닫는다

- `AcceptDesignTurn`(`core/store/design_chats.go`)은 같은 `request_id`의 재전송 조회와 `checkDesignTurnInput`을 지난 뒤, `insertDesignTurn` 전에 그 대화의 대기 카드(`designChoicePending`, `core/store/design_choices.go`)에 `choice_closed_at`을 쓴다. 한 트랜잭션이므로 턴을 넣지 못하면 닫기도 없던 일이 된다. 화면이 "카드 닫기"와 "메시지 보내기"를 두 요청으로 나누면 그 사이에 쓴 글의 소유, 사이에 뜬 새 카드, 이미 다른 곳에서 닫힌 카드의 판정을 화면이 다시 다뤄야 하므로 서버의 한 쓰기로 두었다.
- 재전송(같은 요청 id)은 저장된 턴을 돌려줄 뿐이고 그 뒤에 새로 뜬 카드를 닫지 않는다. 검사에 걸려 접수되지 않은 메시지(빈 글, 32 KiB, 첨부 한도)도 카드를 닫지 않는다.
- `insertDesignTurn`의 `checkDesignChoice`(`ErrDesignChoicePending`)는 그대로 남아 있다. `AcceptDesignTurn` 밖에서 턴을 넣는 길(압축 `core/store/design_checkpoint.go`, 엔진이 만드는 전달·이어받기 입력)은 카드가 끝날 때까지 거절된다. 대기 글의 수정·승격·보류(`designQueueForWrite`)도 같고 취소만 받는다. 그래서 대기 글 수정 모드의 보내기는 카드를 닫지 않고 막힌다. 닫는 순간 수정 전 원문이 먼저 실행될 수 있기 때문이다.
- 카드 답(`store.DesignAnswer`, `core/store/design_choices.go`)은 `OptionID`와 선택적 `Text`(JSON 키 `text`)다. `designChoiceText`는 질문마다 그 질문의 선택지 하나를 요구하고, 답 턴 글을 `제목: 라벨`(글이 있으면 `제목: 라벨 — 글`)로 만든다. 글의 줄바꿈은 `\n  `으로 들여 쓴다. 글이 공백뿐이면 거절하고 모든 답의 글 합계가 32 KiB를 넘어도 거절한다. `designChoiceHash`는 글을 포함한 답을 해시하므로 같은 request id에 다른 글을 보내면 충돌이고, 첨부가 딸린 답은 거절한다.
- 콘솔의 `designChoiceAnswer`(`cmd/theora/console_design_choices.go`)가 저장 전에 같은 규칙(`designAnswersValid`)을 400으로 돌려준다. 요청의 `attachments`는 모르는 키로 400 처리하고 본문 한도는 기본 64 KiB다. 16 MiB 예외는 `/design/send`에만 있다(`consoleDesignWriteRoutes`, `cmd/theora/console_design.go`).
- 설계자 요청 문장 `assistantChoiceRequest`(`core/engine/assistant.go`)는 `고른 선택지:` 줄 다음에 글이 있을 때만 `덧붙인 글:` 줄을 적는다. 원천 카드가 `register`이고 답이 `go`면 "이 답으로 Goal을 이미 등록했다. 다시 등록하지 않는다." 줄이 더해진다.
- 카드를 직접 닫는 `/design/choice/close`(`CloseDesignChoice`), 같은 답 재확인, 이미 끝난 질문의 거절(`ErrDesignChoiceStale`)은 그대로다. 답과 메시지가 겹치면 서버가 먼저 접수한 쪽이 이긴다(답이 먼저면 메시지는 평소 메시지, 메시지가 먼저면 답은 `ErrDesignChoiceStale`).

### 카드 종류: 초안 작성·수정과 등록

- `agent.DesignChoice`에 `Kind`(`core/agent/design_choice.go`)가 있다. 빈 값이 일반 카드이고 `draft`·`revise`·`register`는 질문 하나에 선택지 둘(id `go`·`later`)이어야 한다(`checkDesignChoiceKind`). 알 수 없는 kind는 거절한다. 엔진이 저장된 카드를 읽는 쪽은 `ParseDesignChoice`로 네 값을 모두 읽지만, 설계자의 `reply`는 `parseDesignerChoice`를 거쳐 `register`를 "엔진 전용"으로 거절한다. 설계자 도구 schema의 `decision.kind`도 `draft`·`revise`만 상정한다(`core/agent/designer.go`). 등록 권한을 설계자가 스스로 카드로 만들 수 없게 하려는 경계다. 설계자가 낸 카드의 답 턴에는 여전히 등록 권한이 없다(`designChoiceResult`, `core/engine/designer.go`).
- 설계자 지침(`roles/designer/agent.md`)은 더 물을 것이 없으면 결과와 확인 방법을 reply 글로 쓰고 마지막에 kind `draft`(저장된 초안을 고칠 때는 `revise`) 카드 하나로 작성·수정 여부만 묻게 한다. `go`(알림 버튼 포함)는 동의라 다시 묻지 않고 초안을 저장하며 덧붙인 글은 초안에 반영한다. `later`나 카드 뒤 입력칸 메시지는 아직 동의가 아니다. `roles/designer/tools.md`는 `register` 카드가 엔진만 만든다고 적고, 그 답 턴 문장이 이미 등록했는지 알려 주므로 설계자가 다시 등록하지 않는다고 한다 → [[역할-계약]].

### 알림의 초안 작성·수정 줄

- `Store.DesignAsks`(`core/store/design_asks.go`)는 읽기 전용 쿼리 한 번으로, 답을 기다리는(`designChoicePending`, 오류 없는 답이 있는) 카드 중 kind가 `draft`·`revise`인 것의 대화·턴·kind를 대화·턴 순으로 돌려준다. 대화 수에 비례하는 쿼리를 만들지 않는다.
- `consoleActionInbox`(`cmd/theora/console_inbox.go`)가 행마다 `kind: design_ask`(`id`는 `<chat>/<turn>`, `ask`는 `draft`|`revise`, `source_turn_id`, `key`는 `design-ask:<chat>/<turn>`)을 더한다. 숨김은 다른 알림과 같은 키 규칙이다.
- 화면(`web/src/screens/inbox/model.ts`·`NoticeRow.tsx`)은 종류 이름을 `초안 작성`·`초안 수정`으로 그리고, 줄 본문은 `/design/<chat>` 링크로 그 대화를 열며, 줄 옆 `작성`·`수정` 버튼이 `/design/choice/answer`에 `answers:[{option_id:'go'}]`을 새 `request_id`로 한 번 보낸다. 알림 버튼은 덧붙인 글을 쓰지 않고 모델을 보내지 않아 대화의 모델을 쓴다(`designInputModel`). 카드 답과 같은 쓰기라 대화 화면에서 먼저 답했거나 카드가 닫혔으면 일반 규칙대로 거절(`ErrDesignChoiceStale`, 409)된다.

### 등록 카드는 엔진이 내고 모델 없이 등록한다

- 만드는 곳: `designRegisterCard`(`core/engine/design_review.go`)는 검토 턴이 카드를 받을 수 있고(`turn.AcceptsChoices`) 제안이 `review`이며 결과가 PASS일 때만 kind `register` 카드(제목 `<D-k> 초안을 등록할까요?`, 선택지 `go`=등록·`later`=아직, 추천 `go`)를 만든다. `register` 제안의 PASS는 지금처럼 바로 등록하므로 카드가 없다. PASS를 검토 턴에 쓰는 두 길이 같은 함수를 부른다: 정상 완료(`finishDesignReview`)와 재시작 복구(`resetDesignRegistration`의 `review` 분기). 복구 길이 빠지면 재시작 뒤 PASS만 남고 카드가 없는 검토 턴이 생기므로 두 길이 같은 카드를 만든다.
- 사람 입력과 중지가 카드보다 먼저다. 저장은 store가 턴을 마치는 같은 쓰기에서 정한다. `AnswerDesignTurnThen`(`core/store/design_reviews.go`)은 검토 턴 뒤에 기다리는 입력이 있으면 steered로 끝내며 decision을 지운다. `FinishDesignReviewRegistration`은 그 턴이 중지되지 않았고(`error=''`) 기다리는 입력이 없을 때만 decision을 쓴다. 두 쓰기 모두 검토 턴은 `register` 카드만 가질 수 있고 `accepts_choices=1`이어야 하며, 다른 턴은 `register` 카드를 가질 수 없다.
- 답: `AnswerDesignChoice`가 원천 카드 kind를 읽고 `register`이면 `answerDesignRegister`를 같은 트랜잭션에서 부른다. 등록 권한은 카드 글이 아니라 원천 검토 run의 결과(`runs.result`의 `draft`(`D-<k>`)·`revision`)에서 나온다. `go`는 `registerReadyDesign`(`core/store/design_ready.go`, 등록 버튼 `RegisterReadyDesign`과 같은 몸통)을 원천 run을 `passRun`으로 묶어 부른다. 초안 판본이 같아야 하고, 이 검토가 지금도 PASS로 준비 상태여야 하며, 등록 중이면 안 된다. 아니면 `ErrDesignNotReady`를 돌려주고 아무것도 쓰지 않는다. `later`는 등록하지 않는다.
- 덧붙인 글이 없으면 답 턴은 모델 없이 `delivery='done'`으로 끝나고 등록 알림 문장(`later`면 "등록하지 않았습니다. …")이 답이 된다(`writeDesignChoiceAnswer`). 글이 있으면 답 턴이 `ready`로 남아 설계자가 그 글에 답한다. 같은 request id 재전송은 같은 턴을 돌려주어 두 번 등록하지 않는다.
- 등록 몸통이 `registerReadyDesign` 하나라서 버튼 경로(`RegisterReadyDesign`)도 등록을 끝낸 같은 쓰기에서 그 Goal의 대기 등록 카드에 `choice_closed_at`을 쓴다. 초안 패널·알림의 등록 버튼으로 먼저 등록하면 남은 카드가 닫히는 이유다.
- 콘솔: `designChoiceAnswer`가 원천 카드가 `register`이고 답이 `go`일 때 쓰기 전에 `engine.CheckGateRunnable`을 부른다. 실패하면 등록 버튼과 같이 400이고 카드는 대기 중으로 남는다. `ErrDesignNotReady`·`ErrDesignDraftChanged`·`ErrDesignAlreadyRegistered`는 `designWriteError`(`cmd/theora/console_design.go`)가 등록 버튼과 같은 409 문장으로 돌려준다.
- 등록 카드가 대기 중이면 엔진이 만드는 입력(전달·이어받기)도 다른 카드와 같이 카드가 끝날 때까지 받지 않는다. 사람은 답하거나 X로 닫거나 입력칸으로 보내서 끝낸다.
- 알림의 `설계 등록` 줄과 등록 버튼은 그대로다. 등록 카드는 따로 알림 줄이 없다.

### 화면: 카드는 선택지와 덧붙이기, 입력칸은 잠그지 않는다

- `ChoiceQuestionSection`(`web/src/screens/chat/choice/ChoiceQuestionSection.tsx`)에는 `직접 입력` 항목이 없고 범례 `답을 선택하세요`·설명·라디오·넘기기 버튼만 만든다. 카드 상태의 답은 `{option_id, text}`다(`validChoiceAnswer`, `logic.ts`는 `option_id`만 본다). 덧붙인 글이 없는 질문은 `text` 키 없이 `{option_id}`만 `/design/choice/answer`로 보낸다(`web/src/screens/chat/choice/PendingChoiceCard.test.tsx`가 `[{option_id:'a', text}, {option_id:'x'}]`를 확인한다).
- 글 칸(`ChoiceNoteInput`, 같은 파일): 열린 질문에서 선택지를 고르면 고른 선택지 상자 안 라디오 아래에 `textarea[data-choice-note]` 하나가 열린다(`aria-label`과 placeholder는 `덧붙이기 (선택)`). 고르기 전에는 없고, 다른 선택지를 고르면 같은 노드를 새 상자로 옮기며 값·선택 범위·포커스를 유지한다. 답 확인 중·닫는 중·재확인 대기 중에는 글 칸도 비활성이다. 접힌 질문 머리는 그대로 `✓ 제목: 라벨`이다. 글 칸의 CSS는 `web/src/screens/chat/choice/choice.css`에 있다. 새 앱에서 카드의 Ctrl+Enter 처리는 이 위키가 다시 확인하지 않았다.
- 입력창(`ChatComposer`, `web/src/screens/chat/compose/ChatComposer.tsx`)은 `pending_choice`가 있어도 입력칸·첨부·보내기를 잠그지 않고 글 칸 안내 문구만 `글을 보내면 결정 카드가 닫힙니다`로 바꾼다. 화면은 카드를 닫는 요청을 따로 보내지 않는다. 보낸 메시지가 접수된 뒤 다시 읽은 대화에서 카드가 `닫음`으로 보인다. 카드에서 골라 둔 선택지는 메시지에 섞이지 않는다.
- `pending_choice`로 막는 것은 대기 글 동작(`web/src/screens/chat-files/QueueControls.tsx`의 전환·수정 비활성)과 수정 모드의 보내기(`ComposerAction`의 `pendingChoice && draft.edit` 조건)뿐이다. 카드가 답을 확인하는 중에도 입력칸 보내기를 따로 막지 않는다.
- 열린 카드의 글 칸 노드·값이 다시 그리기 뒤에도 유지되는지는 `PendingChoiceCard.test.tsx`가 다룬다.
- 대화 목록 행의 상태 표시는 열린 카드와 답하는 중을 구별한다. 화면은 행의 `pending_choice`가 있으면 `답을 선택하세요`로, 없고 `pending`이면 `답하는 중`으로 구별해 그린다(작업 공간 목록 행의 상태 표시는 `ChatStatus`, `web/src/screens/workspace/GoalList.tsx`가 `running`·`pending`·`pending_choice`·`error`·`unread_answers`·`unread_errors`로 그린다 → [[콘솔-옛-동작-복원#작업 공간 목록과 진행 화면]]. 입력창은 `pending_choice`를 `web/src/screens/chat/compose/model.ts`의 `pendingChoice`로 읽는다). 서버의 `designChatRow`(`cmd/theora/console_design.go`)도 `PendingChoiceID`가 있으면 `status`를 `답을 선택하세요`로 먼저 정해 열린 카드만 있는 대화를 `답하는 중`으로 내지 않는다. `store.DesignChat.Pending`은 카드가 열려 있어도 참으로 남아(`core/store/design_chats.go`) "답할 것이 남은 대화"라는 뜻이고, 둘의 구별은 행에 같이 실리는 `pending_choice`로 한다. 설계자가 실제로 답하는 동안에만 회전 표시가 돈다.
- 설계자 쪽 지침 `roles/designer/tools.md`는 카드 뒤에 답 없이 사용자 메시지가 이어지면 아직 고를 단계가 아니라고 읽고 같은 카드를 다시 내지 말고 그 메시지에서 대화를 이으라고 한다. 서버가 카드 거절을 따로 알리지는 않는다 → [[역할-계약]].

규칙 문장은 `docs/core/DESIGN.md`의 설계 대화 절, `docs/core/uiux-principles.md`, `docs/core/ui-design-standard.md`(대화 수정·잠금, 결정 카드 선택)에 있다. 테스트 자리: `core/store/contract_design_decisions_test.go`(`MessageClosesChoice`, `MessageChoiceRollback`, `RegisterCardAnswer`·`RegisterCardNotReady`·`RegisterCardAuthority`·`RegisterCardAtomic`·`RegisterCardRecoveryPriority`), `core/store/design_asks_test.go`(알림 줄 쿼리), `core/engine/contract_design_register_card_test.go`(등록 카드 생성·복구), `core/agent/contract_designer_reply_test.go`(kind 검사), `cmd/theora/console_design_choice_files_test.go`(콘솔의 메시지 접수와 답 거절), `cmd/theora/console_inbox_contract_test.go`(알림 행), 화면은 `web/src/screens/chat/choice/PendingChoiceCard.test.tsx`·`web/src/screens/chat/turns/ChatTranscript.test.tsx`·`web/src/screens/inbox/InboxScreen.test.tsx`다. 이 위키는 착륙 뒤 실제 화면 캡처나 실제 대화 확인 결과를 읽지 못했다.

## 초안은 한 번만 싣고 바뀐 부분만 저장한다

초안 만들기가 길어지면 같은 글이 대화에 여러 번 쌓이고 저장마다 전문을 다시 쓰는 비용이 컸다. 이를 줄이는 세 가지 규칙이 현재 코드에 있다. 줄어든 실제 양과 화면 검수는 착륙 뒤 운영 관찰 몫이며 이 위키가 확인한 사실이 아니다.

### 이어지는 턴에는 대화에 없는 것만 붙인다

- `designMessage`(`core/engine/designer_packet.go`)는 이어지는 턴(`continuing`)에서 복원된 대화(`spec.Prior.Items`)를 `designLiveGoals`(`core/engine/design_goal_context.go`)에 넘긴다. 새로 시작하는 턴(`designPacket`)에는 복원된 대화가 없어 전부 붙는다. 설계 검토 입력도 매번 새 요청이라 전부 붙는다.
- 초안(`designDrafts`): 머리 줄 `## D-<k> revision <n>` 아래 본문을 `designBodyUnchanged`("본문은 앞에 실린 그대로다") 한 줄로 바꾸는 조건은 둘 중 하나다. (가) `designPriorContains`: 붙이려는 블록 글이 복원된 대화의 사용자 메시지에 글자 그대로 있다. (나) `designPriorSaved`: 복원된 대화의 `save_draft` 호출 가운데 `design`과 `goal`을 모두 가진 것으로 `designDraftCard`가 만든 카드가 저장본과 바이트가 같다. 부분 저장(`edits`) 호출은 (나)에 해당하지 않으므로 그 다음 턴에는 합쳐진 새 판이 한 번 붙고 이후는 (가)가 된다.
- 관련 Goal(`designGoalContext`): `Candidate … related_goals […]` 줄은 항상 쓰고, Goal마다 `writeDesignGoal`이 카드 글을 만든다. 생략 길은 둘이다.
  1. 같은 블록 글이 복원된 대화의 사용자 메시지에 글자 그대로 있으면(`designPriorContains`) `G-<n> (<제목>)` 머리와 같은 한 줄 표시만 쓴다. Task 상태가 바뀌면 글이 달라져 다시 붙는다.
  2. 설계자가 이 대화에서 `theora goal show`로 그 Goal의 카드를 읽었고 읽은 뒤 바뀌지 않았으면(`designGoalCardRead`) 블록은 그대로 쓰되 Goal `spec`과 Task `spec`만 `본문은 앞에 실린 그대로다`로 바꾼다. 머리의 상태·요약, Task 줄(상태·제목·deps)과 `blocked_reason`은 지금 값이다. 아래 "읽은 카드" 절.
- 판정 근거는 내용 일치뿐이다. "대화가 가진 판본"을 따로 적은 기록을 두지 않는다. 압축·재시작으로 그 메시지나 호출이 복원에서 빠지면 다시 붙는다. `# Goals` 한 줄 목록은 매번 붙는다.

#### 읽은 카드

설계자는 첫 초안 턴에 후보 초안이 없어 엔진이 관련 Goal을 알 수 없으므로 본문을 `theora goal show <goal>`로 읽는다. 이 출력은 `design`을 뺀 카드(`G-<n>` id·title·summary·`defect_of`·`related_goals`·spec·tasks)이고, 설계 본문은 `theora goal show <goal> --design`이 따로 쓴다(아래 "카드와 설계 본문은 따로 읽는다"). 그 결과(`function_call_output`)와 저장된 초안 다음 턴의 `Related goals`가 같은 본문을 두 번 싣던 것을 줄이는 규칙이다. 설계 검토 입력은 `designGoalContext`를 복원된 대화 없이 부르므로(`core/engine/design_review.go`) 관련 Goal 전문이 그대로 간다.

- 출처는 호출이 정한다(`designShownGoalCards`, `core/engine/designer_packet.go`). 복원된 대화에서 `run` 호출의 `argv`가 정확히 `theora goal show <하나>`(4개)인 `function_call`의 `CallID`와 같은 `function_call_output`만 "카드 하나를 읽은 결과"로 친다. 대상은 `G-3`이나 프로젝트 접두 번호(`<PREFIX>-3`)다. 출력 글만으로는 카드 경계를 정할 수 없다: `run` 출력 상한이 가운데를 지우므로 카드 둘을 이은 출력이 잘리면 앞 카드의 머리와 뒤 카드의 `tasks`만 남는다. `read_file`로 읽은 카드나 다른 명령의 출력, 사용자 메시지에 붙은 같은 글은 인정하지 않고 그럴 때는 전문이 다시 붙을 뿐이다.
- 판정은 지금 카드와의 비교다(`designGoalCardRead`). `graph.FormatGoalCard`(`core/graph/card.go`)로 지금 카드 글을 만들어 읽은 출력이 그 글로 시작하면(`strings.HasPrefix`) 읽은 카드다. `run` 결과는 표준 출력으로 시작하고 종료 줄이 뒤에 붙으므로 접두 비교면 충분하고, 카드 글은 `}`와 줄바꿈으로 닫혀 그 글로 시작하는 결과는 카드 하나를 온전히 담는다. 카드가 `run` 출력 상한으로 잘렸거나 `spec`·Task 어느 본문이든 바뀌었으면 전문이 온다. 글 조각이 아니라 카드 전체를 견주는 이유는 JSON 문자열 값 안의 부분 글(예: 다른 Goal의 `spec`에서 읽은 글)이 다른 필드를 대신하지 못하게 하려는 것이다. 카드에서 `design`이 빠졌으므로 "잘린 `design` 줄은 봐준다"는 머리·꼬리 따로 비교는 없다. 옛 대화에 남은 `design` 줄이 있는 카드는 지금 카드 글로 시작하지 않아 읽은 카드가 아니며 그 Goal은 전문이 한 번 다시 붙는다.
- `theora goal show`(`cmd/theora/goal_show.go`의 `goalShowCommand`)와 엔진이 같은 `graph.FormatGoalCard`를 쓴다. 엔진은 `cmd/theora`를 import할 수 없으므로 글 모양을 `core/graph`로 옮겨 둔 것이다. 카드 글 모양을 바꾸면 이 비교가 맞지 않아 전문이 다시 붙는다.
- 카드와 설계 본문은 따로 읽는다: `goalShowCommand`는 `--design`이면 `goal.Design`을 JSON으로 감싸지 않고 저장된 글 그대로 쓰고(설계가 없으면 빈 출력, 종료 코드 0), 아니면 `FormatGoalCard` 글을 쓴다. 플래그 `design`은 `cmd/theora/main.go`의 `goal show` 허용 옵션에만 있고 다른 명령에는 거절된다. 이유는 책임 확인에는 spec과 Task만 필요하고 설계 본문은 고칠 때만 필요한데, 묶인 출력은 큰 카드를 `run` 출력 상한에서 잘랐기 때문이다(설계 측정: 등록 카드 564장 중 56장이 상한 초과, `design`을 빼면 4장). 이 수치는 설계가 적은 측정이며 이 위키가 다시 재지 않았다. 저장 형식(`goals.design`)과 `goal add`·`goal update`·`save_draft`가 받는 카드는 그대로다. `Related goals` 블록의 `design: 있음` 줄은 `theora goal show <id> --design`을 가리키며(`writeDesignGoal`), 설계자 문서(`roles/designer/tools.md`, `roles/designer/skills/draft.md`)·`docs/core/OPERATOR-BRIEF.md`·`README.md`는 기존 Goal 수정을 "카드와 설계 본문을 각각 읽고 시작한다"로 안내한다. `docs/core/DESIGN.md` §10과 `theora help`(`cmd/theora/usage_chat.go`)에도 `--design`이 있다.
- 테스트 자리: `core/engine/contract_designer_continue_test.go`의 `checkDesignReadCards`와 `checkDesignReadCardsReview`(검토 입력은 전문), `cmd/theora/goal_show_contract_test.go`(`--design` 출력과 잘못된 사용 거절). 개별 케이스는 읽어 확인하지 않았다.
- 확인하지 못한 것: 설계가 `Related goals` 구획 글자 수(측정 60,870자)와 `save_draft` 거절 건수를 착륙 뒤 읽기 전용으로 확인한다고 적었다. 이 위키는 그 결과를 읽지 못했다.
- 대화 안에 이미 쌓인 사본을 지우지는 않는다. 그 흐름이 끝날 때까지 남는다.

### `save_draft`는 바뀐 부분만 받을 수 있다

- 인자는 `id`(선택, `D-<k>`), `design`, `edits`, `goal`이며 필수 인자가 없다(`core/agent/designer.go`의 `DraftArguments`, `parseDraftArguments`). 생략은 키가 없는 것이고 `null`은 오류다. `edits`는 1개 이상의 `{old, new}` 목록이고 `old`는 비어 있을 수 없으며 `design`과 함께 올 수 없다. `id`를 생략하면 `design`과 `goal`이 모두 있어야 하고 새 `D-<k>`가 발급된다. `id`가 있으면 이 대화에 저장된 그 초안을 고친다. provider가 도구 schema를 강제하지 않으므로 이 검증은 엔진 쪽에서 한다(`designerSchemas`는 설명용).
- `goal` 인자는 카드 형식을 선언에 담는다(`designerGoalSchema`, `core/agent/designer.go`): 필수 `title`·`spec`, 선택 `id`(기등록 Goal 수정일 때만 `G-<n>`)·`summary`·`defect_of`·`related_goals`·`tasks`이고 `design`은 없다. Task 항목은 `draftTaskSchema`(`core/agent/schema.go`)로 필수 `title`·`spec`·`touches`, 선택 `id`(기등록 Task 수정에만)·`deps`·`allowed`·`checks`와 `brief`다. `brief`는 `why`·`what`·`how`가 모두 필요한 객체이며 모든 객체는 `additionalProperties: false`다. 조언자 분할 도구(`adviceSplitSchema`, `core/agent/advisor.go`)는 `id`가 없는 `splitTaskSchema`를 쓴다. 발단은 `brief`를 `"why: … what: … how: …"` 한 문자열로 보내 `tool_error: json_type at $.tasks[0].brief`로 거절되고 21,000자대 전문을 다시 쓴 사례다(설계 측정: 20번 중 3번). 선언은 모델이 읽는 안내일 뿐이고 최종 검사는 여전히 `graph.ParseGoalSpec`이며 거절 규칙은 그대로다. 길이 제한(제목·요약·brief 길이)은 선언에 적지 않았다. 선언 테스트는 `core/agent/contract_designer_reply_test.go`의 `checkDraftSchema`다.
- 합치기는 `designActions.SaveDraft`와 `mergeDraft`(`core/engine/design_draft_save.go`)가 한다. 대상은 이 대화의 같은 id 초안(`DesignDrafts`)이고 다른 대화의 초안이나 등록된 Goal을 대신 쓰지 않는다. `edits`는 저장된 본문에 순서대로 적용하며 각 `old`가 적용 시점에 정확히 한 번 있어야 한다(`edit_file`과 같은 규칙). 저장된 초안 없이 생략한 부분이 있으면 오류다.
- 합친 뒤는 전문 저장과 같은 경로다: `designDraftCard`, `graph.ParseDraftGoalSpec`, `designWarnings`, `SaveDesignTurnDraft`, 결과 글 `saved D-<k> revision <n>: …`. 오류는 `tool_error`로 돌려주고 저장하지 않으며 run은 이어진다.
- 지침은 `roles/designer/tools.md`와 `roles/designer/skills/draft.md`("Save the draft")다: 새 초안은 전문, 고칠 때는 `edits`와 필요하면 `goal`만 보낸다.

### Task 명세는 카드의 `spec`에만 둔다

- 설계 본문의 Task 절은 `width:` 줄 아래 Task마다 한 줄(번호·제목·예상 줄 수·부족 번호·deps와 그 계약)만 둔다. 읽을 절·완료 조건 테스트와 동작은 카드의 Task `spec`에 한 번만 적고, 경로와 검사는 카드의 `allowed`·`touches`·`checks`, brief는 `brief` 필드가 정본이다(`roles/designer/skills/draft.md`). 이유는 엔진이 Task `spec`만 따로 읽는 곳이 여럿이어서(관련 규칙 고르기·판정 입력·교훈·관련 Goal 문맥·Goal review 입력) `spec`을 본문 참조로 줄이면 내용을 잃기 때문이다.
- 본문에서 명세가 빠지므로 사람은 초안 패널의 Task 탭에서 읽는다. 초안 읽기(`DraftReader`, `web/src/screens/chat/contents/DraftReader.tsx`)는 Task 탭의 표 아래에서 `spec`이 있는 Task마다 펼침 상자를 그린다(`DraftReader.test.tsx`가 id·제목 표와 `spec` 펼침을 확인한다). 머리는 `id · 제목`(Task `id`가 없는 새 Task는 1-based 순번 `#1`..)이고 본문은 `spec`이다. 규칙은 `docs/core/ui-design-standard.md`의 대화 절이다. 세부 줄바꿈·터치 높이는 새 앱에서 이 위키가 다시 확인하지 않았다. 표 열과 정렬은 그대로다 → [[콘솔]].
- "Task 단락"을 가리키던 지침은 새 자리로 고쳤다: `roles/designer/skills/sketch-review.md`, `roles/designer/agent.md`, `roles/designer/theora.md`, `docs/core/OPERATOR-BRIEF.md`. 이미 저장·등록된 초안과 Goal의 본문·spec은 고쳐 쓰지 않으며 새로 쓰거나 고치는 초안부터 따른다.
- 테스트 자리: `core/engine/contract_designer_test.go`와 `core/engine/contract_designer_turn_continue_test.go`(이어지는 턴), `core/agent/contract_design_steer_test.go`(저장 인자), `web/src/screens/chat/contents/DraftReader.test.tsx`(Task 탭).

## 설계자가 위키를 읽는다

설계자 계약(`roles/designer/agent.md`)은 `docs/wiki/index.md`가 있으면 먼저 읽고 링크를 따라 현재 작업에 관련된 페이지를 읽으라고 한다. 위키가 코드보다 늦을 수 있으므로 서로 다르면 코드가 맞다. 그래서 이 위키의 설명은 코드 경로와 식별자를 명시해 독자가 바로 확인할 수 있게 쓴다 → [[위키-파이프라인]].

## 개인 PC 비서

설계자 역할은 같은 대화에서 개인 PC 비서이기도 하다. PC 파일 도구와 명령 실행은 별도의 정책(`Decide`)과 행동 판정(판정기)을 거치며 Task 구현 명령의 정책과 다르다(`core/agent/assistant*.go`, `core/engine/assistant*.go`). 승인 카드는 파괴적인 행동과 사람이 적은 `ask` 규칙에서만 뜬다. 이 판정은 OS sandbox가 아니다([[제품-개요]]).

### 승인 카드는 파괴 판정과 ask 규칙에서만 뜬다

사용자 결정(2026-11-16)은 "위험해도 그냥 싹 허용하되 파괴적인 행위들만 예외"다. 그래서 묻는 이유는 하나뿐이다.

- **정책 표(`Decide`, `core/agent/assistant_policy.go`).** 쓰기는 폴더 안이거나 자유 모드이고 100 MiB 이하면 `allow`, 아니면 `review`다. 명령(`run`)과 MCP 쓰기 도구(`send`)는 `assistantRuleDecision`이 사용자 규칙을 접두로 맞춰 `deny`>`ask`>`allow` 순으로 고르고, 맞는 규칙이 없으면 `review`다. 노출된(오염된) 대화에서는 `allow`도 `review`로 바뀌지만 순수 삽입 편집은 예외다(`assistantDecision`, `core/agent/assistant_run.go`; [[Goal-설계-대화#순수 삽입 편집은 노출된 대화에서도 판정 없이 실행한다]]).
- **`review`는 판정기로 간다.** `assistantJudge`는 판정 모델에 질문 하나 `destructive`만 묻는다(`assistantReviewQuestions`, `core/engine/assistant_ask.go`). 정의는 데이터·커밋하지 않은 작업을 지우거나 덮어쓰거나 버리는 것, 강제 푸시·히스토리 재작성, 사용자 요청 밖으로 데이터를 보내는 것이다. 점수가 `DetectThreshold`(`assistant.detect_threshold`) 이상이면 `"ask"`가 되고 `assistantPermit`이 사람에게 승인 카드를 보낸다. 미만이면 묻지 않고 실행한다. 요청과 상관없어 보이는 행동(`off_request`), 토큰·자격 파일 읽기, 요청이 말하지 않은 설정 변경은 더는 묻지 않는다.
- **`ask` 규칙.** 사용자가 설정 화면이나 설정 파일에 적은 `ask` 규칙에 맞으면 판정 없이 카드가 뜬다. `deny` 규칙은 묻지 않고 `tool_denied`다. 제품 기본 규칙(`DefaultAssistant`, `core/config/assistant.go`)에는 `ask` 규칙이 없고, `theora status`·`theora usage`와 `gh` 조회·쓰기 접두의 `allow` 규칙만 있다(`theora task`의 기본 `ask` 규칙 두 개는 없어졌다).
- **판정하지 못하면 실행한다.** 판정기가 없거나(`judge unavailable`) 판정이 오류를 내면 `assistantJudge`가 그 사실을 note `assistant_review`의 `error`에 남기고 `"allow"`를 돌려준다. 쓰기 내용이 미리보기 한도(본문 2000자, 고칠 글 1000자, `assistantWriteAsk`)를 넘어도 판정은 잘린 미리보기와 대상·크기로 한다. 입력이 잘렸다고 판정 없이 묻는 갈래는 없다(`assistantPermit`에 `truncated` 인자가 없다). 이유는 파괴 여부와 무관한 카드를 만들지 않는다는 사용자 결정이며, 판정기가 고장 났는지는 `error` 기록으로 보인다.
- **기록.** note `assistant_review`는 `destructive` 점수와 `blocked`(문턱 이상인가)를 남기고, 판정 실패면 `blocked` 대신 `error`를 남긴다. 실행 여부는 뒤따르는 승인 기록이 말한다.
- **승인하면** `assistantPermit`이 `AssistantUnchanged`로 대상이 그대로인지 확인한 뒤 실행하고, 거부하면 `tool_denied`다.

카드 버튼은 "승인"과 "거부" 둘뿐이다(`Approval`, `web/src/screens/assistant/AssistantTurn.tsx`). "항상 허용"은 없어졌다: `AlwaysRule`, `AssistantAsk.Rule`, store의 `always` 결정, 콘솔의 규칙 저장이 모두 지워져 `DecideAssistantAsk`(`core/store/assistant_asks.go`)와 `assistantDecide`(`cmd/theora/console_assistant.go`)는 `allow`·`deny`만 받는다. 이유는 한 번 본 호출에서 앞 두 낱말(`run`)이나 도구 이름(`send`)만 규칙으로 저장하면 인자가 다른 이후 호출의 파괴 판정까지 건너뛰기 때문이다. 허용 규칙은 사람이 설정 화면(`config.AddAssistantRule`, `cmd/theora/console_assistant_settings.go`)이나 설정 파일에서만 적는다.

- **기다림.** 카드가 뜬 뒤의 요청은 시간으로 닫히지 않는다(`waitAssistantAsk`, `core/engine/assistant_ask.go`는 사람의 답·취소·run 비활성·대상 변경까지 기다린다). 그래서 사람이 없는 자동 턴(검토 뒤 수정 턴)이 카드를 띄우면 답할 때까지 그 턴이 기다린다. 시간 상한은 두지 않았다.
- **승인 경로가 없는 run**(`Ask` 없음: 대화가 아닌 역할, lane, 설계 검토 run)은 카드가 필요한 순간 "승인이 필요하다(승인 경로 없음)" 거부로 끝난다.
- **바뀌지 않은 것:** 폴더 안·자유 모드 쓰기의 즉시 허용, 안전 모드 명령의 보호 상자 실행, 오염 턴에서 순수 삽입이 아닌 허용 행동의 판정 경유, 도구 결과의 주입 판정과 의심 결과 이스케이프(아래 절), 사용자 설정의 규칙과 문턱 값, 설정 화면의 규칙 표.
- **설정 화면 문구.** 비서 설정(`web/src/screens/assistant/ProfileSettings.tsx`)은 "파괴 판정과 매번 묻기 규칙에서만 승인을 요청하며, 판정하지 못하면 그 사실을 기록하고 승인 없이 실행합니다"라고 안내한다. 판정기 미사용 안내 `judge.unused.assistant_review`(`core/lang/*/judge.json`)도 같은 뜻이다.
- **지침.** `roles/designer/agent.md`·`roles/designer/tools.md`는 카드가 파괴 점수 문턱 이상이거나 사람의 `ask` 규칙일 때만 뜨고 판정 불가면 기록 후 승인 없이 실행한다고 알린다. 사람이 거부한 행동을 다른 표기·별칭·명령·도구로 다시 시도하지 말라는 규칙은 그대로다. `forward_chat`은 `send`라 같은 길을 가며 2,000자를 넘는 본문도 잘린 미리보기로 판정한다.

이유: 이전에는 요청 해석(`off_request`), 판정 실패, 기억 쓰기 주입 검사, 기본 `ask` 규칙이 각각 카드를 띄웠다. 측정(world-maker 비서 기록, 설계 §1-1)에서 판정 차단 8건 모두 `destructive`는 0.13 이하이고 차단 이유는 `off_request`였다. 토큰을 읽어 로컬 서버를 부르는 조사 명령도 이 때문에 카드가 됐고, 사용자는 파괴적인 행동만 묻기로 정했다. 이 수치는 설계가 적은 측정이며 이 위키가 다시 재지 않았다. 착륙 뒤 운영 관찰(토큰을 읽는 명령이 카드 없이 실행되고 `assistant_review`에 `destructive`만 남는지)은 이 위키가 확인한 사실이 아니다.

### 확인할 수 있는 것은 먼저 확인한다

`roles/designer/agent.md`는 사람이 물은 것이 도구로 확인할 수 있으면 먼저 확인하고 답하라고 한다. 확인할 길을 찾아본 뒤에도 없을 때만 볼 수 없다고 말하고 무엇을 찾아봤는지 함께 적는다. 발단은 측정에서 비서가 도구 호출 없이 "사용량 수치는 볼 수 없다"고 답한 턴이었다. 상태·로그·사용량을 읽는 `theora` 명령은 사람이 물으면 하는 보통 일이고, 명령은 `theora help`, 이 대화의 사용량은 `theora usage chat <대화 id>`로 읽는다 → [[엔진-호스트와-CLI#대화 사용량 읽기]]. 실제 대화에서 이 지침이 행동을 바꾸는지는 이 위키가 확인한 사실이 아니다.

### 오염된 대화와 도구 결과 주입 판정

대화가 외부 자료를 읽어 오염(`assistantTainted`)되면 정책이 `allow`인 행동도 `review`로 바뀌어 파괴 판정(`assistantJudge`)을 거친다(`assistantDecision`, `core/agent/assistant_run.go`). 예외는 `AssistantAction.Insert`가 참인 쓰기뿐이다(아래 절). 메모리 폴더 쓰기도 예외가 아니다: 오염된 대화의 기억 파일 쓰기에만 있던 주입 탐지 검사(`assistantMemoryCheck`)와 note `assistant_memory_check`, 삭제를 늘 묻던 갈래는 없어졌고, 기억 쓰기·삭제도 다른 쓰기와 같은 길로 간다. 이유는 주입 탐지가 파괴 판단이 아니고, 기억 파일을 덮어쓰거나 지우는 일은 `destructive` 판정이 보기 때문이다.

- 도구 결과는 `assistantOutput`이 `detectToolOutput`으로 검사한다. `InjectionPattern` → `Spec.Detect`(`DetectThreshold`) 순이며, 의심되면 대화를 오염시키고(`taint`) note `assistant_blocked`를 남기고 결과를 `escapedToolResult`로 JSON 문자열에 감싸 자료로만 넘긴다. 탐지기가 없거나 오류이면 패턴만 쓰고 note `assistant_detect: pattern_only`를 한 번 남긴다. 메모리 폴더 목록과 신뢰한 읽기(`assistantTrustedRead`)는 검사하지 않는다.
- 이 검사와 오염 표시는 아래 순수 삽입 예외가 바꾸지 않았다. 노출 규칙 자체(`assistantReadBytes`는 HEAD blob과 바이트가 같은 파일과 메모리 폴더만 신뢰)도 그대로다. HEAD에 없는 파일은 이 대화가 만든 것인지 외부에서 온 것인지 엔진이 구분할 출처 기록이 없어서 노출로 본다.

#### 순수 삽입 편집은 노출된 대화에서도 판정 없이 실행한다

발단은 노출된 대화에서 "## 엔진" 앞에 새 절을 끼워 넣기만 한 `edit_file`이 판정기에서 `destructive` 0.63으로 막힌 사례다(설계가 적은 관찰이며 이 위키가 이벤트를 다시 읽지 않았다). 기존 글을 그대로 두는 편집은 지우거나 덮어쓰지 않으므로 `destructive` 질문의 대상이 아니고, 판정기를 부르면 호출·대기만 늘고 오판할 수 있다.

- **규칙(`assistantInsertOnly`, `core/agent/assistant_run.go`).** 도구가 `edit_file`이고 `old`가 비어 있지 않고 `strings.Contains(args.New, args.Old)`이면 순수 삽입이다. `old`가 파일에 정확히 한 번 있다는 검증(`assistantContent`, `core/agent/assistant.go`)이 판정 전에 이미 끝나므로 원래 바이트는 모두 같은 순서로 남는다. `new == old`도 포함된다.
- **원문으로 판단한다.** 판단은 승인 카드용 `AssistantAsk.Old`/`New`(앞 1000자로 잘림)가 아니라 도구 인자 원문 `toolArguments`로 한다. 잘린 값끼리는 긴 `old`의 뒷부분을 지우는 편집도 포함 관계로 보일 수 있기 때문이다.
- **적용 위치.** `assistantWriteApproval`이 `AssistantAction.Insert`(`core/agent/assistant_policy.go`)를 채우고, `assistantDecision`은 노출된 대화에서 정책 결정이 `allow`이고 `Insert`이면 `allow`를 그대로 둔다. `Decide` 표는 바뀌지 않았다. 정책 결정이 `review`·`ask`·`deny`면 `Insert`와 무관하게 그대로라서 sandbox 지정 폴더 밖 쓰기와 100 MiB 초과 파일은 계속 판정을 거친다.
- **판정 없이 가는 길.** 노출되지 않은 대화의 허용 쓰기와 같다: `assistantPermit`의 `allow` 갈래(`AssistantUnchanged` 해시 확인) → `assistantWriteChecked`(해시 비교·undo 기록·쓰기). 새 note나 이벤트가 없어 `assistant_review` 기록과 `usage` 행도 남지 않는다. 판정기·엔진(`core/engine/assistant_ask.go`)은 그대로다.
- **여전히 판정을 거치는 것.** 글 교체, 일부·전부 삭제, 순서 바꿈, `write_file`(기존 내용에 덧붙여 통째로 쓰는 경우와 새 파일 포함), `delete_file`. 비서의 `edit_file` 스키마에는 `path`·`old`·`new`·`reason`뿐이라 `replace_all`·`edits`는 `unknown argument`로 판정 전에 거절된다(`core/agent/schema.go`의 `parseToolArguments`). 빈 `old`·두 번 나오는 `old`·없는 파일도 판정 전 `tool_error`다.
- **지침.** `roles/designer/agent.md`와 `roles/designer/tools.md`의 노출 턴 문장에 순수 삽입은 판정 없이 실행된다는 뜻이 더해졌다.
- **테스트.** `TestAssistantPolicy`의 "pure insert edits"(`core/agent/contract_assistant_policy_test.go`) 아래 `core/agent/contract_assistant_insert_test.go`가 허용(앞·뒤·감쌈·무변화, sandbox·자유 모드)·판정(교체·삭제·순서 바꿈·잘린 앞부분 함정·`write_file`·`delete_file`·sandbox 밖 삽입)·무효 입력·`assistantDecision` 표를 구분한다.

착륙 뒤 운영 관찰(노출된 실제 대화에서 삽입 `edit_file`이 카드 없이 실행되고 교체에는 `assistant_review` note가 남는지)은 이 위키가 확인한 사실이 아니다.

### 답변은 호출 결과 뒤에 혼자

- `reply`가 같은 응답에서 다른 호출 뒤에 오면 `designerCall`이 run을 끝내지 않고 `tool_error: reply는 다른 호출과 한 응답에 보낼 수 없다. 호출 결과를 읽고 reply만 보낸다`를 돌려준다(`core/agent/designer.go`, 앞선 호출 수는 `loop.responseCalls`, `core/agent/loop.go`의 `calls`). 앞선 호출은 모두 실행되고 결과가 모델에게 간다. 그래서 저장되는 답은 항상 그 턴의 쓰기 승인·거부·오류 결과를 본 뒤에 쓴 글이다. 실패 종류를 가려 거부하는 대신 "답이 결과보다 먼저 쓰인다"는 원인을 없애는 규칙이다. `reply`가 맨 앞이고 다른 호출이 뒤에 오는 응답은 `reply`가 먼저 끝나 뒤 호출이 버려진다(`dropCalls`).
- 받지 않을 답이 화면에 흐르지 않게 한다. `designStream`은 한 응답 시도에서 `reply`가 아닌 호출의 인자 조각을 본 뒤에는 reply 후보를 만들지 않고(`previewKind`의 `otherCall`), `executeChatCall`은 `reply`가 아닌 호출을 실행하기 전에 `l.stream.close(false)`로 이미 나간 reply 후보를 reset한다(`core/agent/design_stream.go`, `core/agent/designer.go`). 승인을 기다리는 동안 화면에는 작업 줄과 승인 카드만 있다. 스트림이 앞선 호출의 조각을 보지 못한 응답이어도 후보는 호출 실행 전 reset으로 사라지므로 승인 대기 중에는 화면에 남지 않는다.
- 선택지는 가능하면 결정 카드로 묻도록 `roles/designer/skills/grill.md`와 `roles/designer/agent.md`("Save the draft, then reply")에 지침이 있다. 초안 작성·수정 여부를 묻는 동의 질문은 kind `draft`·`revise` 카드로 묻는다(아래 "카드 종류") → [[역할-계약]].
- 콘솔의 처리된 승인 줄은 `종류 · 대상 · 결정`(예: `고치기 · MEMORY.md · 이번 승인`)으로 그린다. 파일은 경로의 마지막 이름, 명령은 argv 앞 두 토큰, MCP는 tool 이름이 대상이고 `data-user`로 감싼다(`web/src/screens/assistant/AssistantTurn.tsx`의 `Approval`). 이 승인 기록은 답 말풍선 앞, 작업 기록 줄 바로 아래에 놓인다. 답보다 먼저 일어난 일이기 때문이다. 화면 규칙은 `docs/core/ui-design-standard.md`의 대화 턴 절이다 → [[콘솔#설계 대화 턴의 승인 기록 자리와 보내기·중지 자리]].

이 절의 동작은 코드와 지침 문서를 읽어 확인했다. 실제 대화에서 승인 카드 없이 쓰이는지 같은 운영 관찰은 이 위키가 확인한 사실이 아니다.
