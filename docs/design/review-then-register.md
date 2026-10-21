# 설계 리뷰 PASS 뒤 등록은 사람이 고른다 (review-then-register)

_revision 6 (2026-10-21): r5 반영 — 같은 판본 중복 등록 방지를 Go 등록 함수가 아니라 store의 SQLite 트리거 `design_draft_register_once` 하나에 둔다. 트리거는 새 바이너리가 open할 때 생기며 교체 전 엔진의 등록 UPDATE도 막으므로 혼합 버전 순서에 기대지 않는다(`design_turn_unread`와 같은 근거: 판정을 writer마다 두지 않는다). (revision 5: r4 반영 — 새 열(`registered_revision`)과 그 대체 규칙을 지웠다. steer가 run 결과를 덮는 것은 끝나지 않은 턴뿐(`core/store/design_delivery.go:57-63`)이고 준비는 끝난(`delivery='done'`) PASS 턴만이므로, 등록 판본은 옛 바이너리도 똑같이 쓰는 `registered_run`의 결과에서 읽는다. 전환 중 옛 writer와 섞여도 같은 값이다. (이전: r1 공유 등록 함수·PASS 재사용·카드 `review`·옛 판정 표시, r2 끝난 PASS만 준비·재시작 판정, r3 `좁게 해소`를 resolved 안의 분류로.)_

설계 대화는 "이 내용으로 설계하겠습니다" 확인 한 번 뒤 초안·리뷰·수정을 PASS까지 이어 가고, PASS에서 지적 대응표를 보이고 멈춘다. 등록은 대화 요청·초안 칸 버튼·알림 카드 버튼 중 하나로 사람이 고르며, PASS한 판본은 다시 리뷰하지 않는다.

## 0. 결과

사용자 요청(2026-10-21, 운영 세션):

- "초안 작성하기 전에 '이 내용으로 설계하겠습니다.' 라고 해서 확인 한 번 받고, 설계 -> 리뷰 까지 원큐에 끝내는게 좋겠어. 그다음에 등록은 다시 사용자 명시적 허용으로 등록. 리뷰까지 끝난, goal이 되는 설계 내용을 지금은 보지 못하는게 좀 아쉬워서 그래."
- "리뷰 PASS되고 나서, 그동안의 모든 지적사항들과 어떻게 대응했는지를 표로 작성해서 보고해줬으면 좋겠어. 그 표에는 '지적사항의 원인을 해결했는지', 혹은 '지적사항만 좁게 해소했는지' 써있었으면 해."
- "등록 버튼을 넣으면 토큰도 아끼고 좋을것 같아. 둘 다 가져갈 수 없을까?" — 계기: 등록을 잊고 몇 시간 뒤 대화로 "등록해"라고 하면 앞 대화 전체가 다시 캐시 쓰기로 들어간다.
- "PASS난 게 있으면 알림화면에 '채팅방 ㅇㅇㅇ에서 등록 준비가 된 설계가 있습니다.' 하고 뜨면서 등록 버튼이 있는것도 괜찮을 것 같네." "알림 카드는 등록 버튼을 누르면 바로 등록이 되고, 그 외 카드 부분을 누르면 대화로 이동하게끔."
- 목표(이번 범위 밖): 데이터가 쌓이면 설계 → 리뷰 → 등록을 한 번에 한다.

지금은 설계자가 "초안으로 작성할까요?"로 한 번, "등록할까요?"로 또 한 번 묻고, 등록 요청(`draft_action register`)이 리뷰를 시작해 PASS하면 엔진이 그 자리에서 등록한다(`core/engine/design_review.go:258`). 리뷰를 통과한 설계를 등록 전에 볼 시점이 없다.

바뀐 뒤:

1. **설계 확인 한 번.** grill이 끝나면 설계자는 결과와 확인 방법을 보이고 `이 내용으로 설계하겠습니다.`로 동의를 묻는다. 동의(일반 답이든 결정 카드 답이든)하면 같은 run에서 초안을 쓰고 save_draft 뒤 `draft_action review`로 끝낸다. 엔진은 리뷰 → 지적이면 revise → 다시 리뷰를 PASS까지 자동으로 잇는다(지금의 반복 규칙 그대로).
2. **PASS에서 멈춘다.** `review` 요청의 PASS는 Goal을 쓰지 않는다. 답은 `설계 리뷰 r<n>: PASS. <요약>`과 **지적 대응표**이고, 안내는 `r<n>은 등록 준비가 됐습니다. 등록 요청 전에는 등록하지 않습니다.`다. 사람은 초안 칸에서 PASS한 설계를 읽는다.
3. **지적 대응표.** 이 초안의 직전 PASS 뒤(없으면 처음부터) 이번 PASS까지의 리뷰 라운드에서 나온 지적 전부를 한 표로 보인다. 열은 `지적 | 심각도 | 내용 | 대응 | 원인`이고, `대응`과 `원인`은 다음 라운드 독립 리뷰어의 판정이다: 해결 기준은 지금 그대로(새 판본이 그 지적의 규칙을 어디에서도 더 위반하지 않음)이고, 해결된 지적을 그 위반을 낳은 방식·가정을 바꿔 고쳤으면 `원인 해결`, 그 방식은 그대로 두고 지적된 자리에 예외·덧댐으로 고쳤으면 `좁게 해소`다. 같은 위반이 다른 곳에 남으면 해결이 아니라 `미해결`(재지적)이다. 원인 판정이 없는 옛 기록은 추정하지 않고 `해결 (원인 판정 없음)`. PASS 라운드에 남은 minor는 `미해결 (PASS minor)`. 지적이 없었으면 `지적 없이 PASS`. 표는 엔진이 저장된 리뷰 결과로 만들며 모델을 부르지 않는다.
4. **등록 세 경로, 한 판정.** 초안의 현재 revision에 대해 이 대화의 그 초안 최신 리뷰 턴이 끝난 PASS이고 그 revision으로 등록한 적이 없으면 **등록 준비**다. 등록한 판본은 초안의 `registered_run`(등록을 실행한 PASS run)의 결과 revision이다.
   - 대화: 사람이 등록을 요청하면 설계자가 `draft_action register`를 낸다. 엔진은 지금처럼 review 턴을 만들되, 등록 준비인 판본이면 reviewer를 부르지 않고 그 PASS 결과를 재사용해 지금의 리뷰 턴 등록 경로(정지·steer·재시작 처리 포함)로 등록한다. 준비가 아니면 지금처럼 리뷰하고 PASS하면 등록한다.
   - 초안 칸: 등록 준비인 초안의 머리에 `등록` 버튼. 모델을 부르지 않는다.
   - 알림: `design_ready` 카드 `대화 <제목>에서 등록 준비가 된 설계가 있습니다.` `등록` 버튼은 바로 등록하고 카드의 나머지를 누르면 그 대화로 간다.
   - 같은 판본의 두 번째 등록은 store의 트리거가 Goal 쓰기와 같은 transaction에서 거부한다. 어느 경로·어느 바이너리 판이 먼저 등록해도 다른 쪽은 Goal을 다시 쓰지 않는다. 등록되거나 초안이 바뀌면 버튼과 카드는 사라진다.

하지 않는 것: PASS 즉시 자동 등록(데이터가 쌓인 뒤 별도 Goal), 등록 준비 Telegram 알림, Task 리뷰(구현 리뷰)의 원인/좁게 표시, 사람 쪽 `.theora/drafts` 등록 절차 변경.

확인 (1~4는 `리뷰 전 필수`, 담당 implementer, attempt worktree, 엔진 gate 원문이 증거. 2026-10-21 현재 main caf84554에서 각 명령 exit 0 확인. 전체 검사는 gate가 한다):

1. `go test ./core/agent -run '^(TestDesignerReply|TestSubmitContract)$' -count=1` exit 0 — `review`·`register` 행동만 받고, 설계 리뷰의 해결된 prior는 `fix`(`cause`·`symptom`)가 있어야 하며 Task 리뷰는 `fix` 없이도 받는다.
2. `go test ./core/engine -run '^(TestDesignRegistration|TestDraftRegister|TestDraftReviewHistory)$' -count=1` exit 0 — `review` 요청은 changes_requested → revise → PASS로 이어지고 PASS에서 Goal·초안 연결이 없으며 답에 대응표가 있다. 결정 카드 답 턴의 `review`는 리뷰를 시작하고 `register`는 거부된다. 끊긴 `review` PASS는 재시작 뒤 등록 안내 없이 끝난다. 등록 준비 판본의 `register`는 reviewer 호출 없이 등록하며, 콘솔이 먼저 등록한 판본은 리뷰 턴 등록이 Goal을 다시 쓰지 않는다.
3. `go test ./core/store -run '^TestDesignDrafts$' -count=1` exit 0 — 등록 준비는 최신 리뷰가 현재 revision의 PASS이고 그 revision으로 등록되지 않은 동안만이며, 등록 함수는 같은 revision의 두 번째 등록을 어느 경로든 거부한다.
4. `go test ./cmd/theora -run '^(TestConsoleDesign|TestConsoleInbox|TestConsoleChat|TestConsoleEngine)$' -count=1` exit 0 — `/design/register`가 등록 준비 판본을 등록하고 아니면 409이며, 초안 칸 버튼과 `design_ready` 카드가 준비일 때만 보이고 카드 안에 버튼이 중첩되지 않는다.
5. `착륙 뒤 운영 관찰`(운영자, 실제 콘솔): 새 대화에서 확인 한 번 뒤 PASS까지 가고 대응표가 보이며, 알림 카드의 `등록`으로 Goal이 생기고 카드가 사라진다. 스크린샷을 `.theora/evidence/review-then-register/`에 둔다.

## 1. 부족한 것

1. 리뷰 요청과 등록 요청이 한 행동이다. `draft_action`은 `register`만 받는다(`core/agent/designer.go:55`, `:142`; `core/store/design_decisions.go:31`; `core/store/design_fields.go:127`). PASS는 항상 등록이다(`core/engine/design_review.go:258-259`). 재시작은 끝나지 않은 PASS를 모두 등록 시도로 본다(`design_review.go:363-411`).
2. 결정 카드 답 턴은 모든 `draft_action`을 거부하고(`core/engine/designer.go:419-421`) 리뷰 출처도 일반·revise 턴만이다(`design_review.go:80`, `design_fields.go:127-130`). 카드로 "설계하겠습니다"에 동의하면 리뷰를 시작할 수 없다.
3. 설계자 계약이 "초안으로 작성할까요?"로 묻고(`roles/designer/agent.md:50`) 등록 요청에만 리뷰를 건다(`agent.md:114`, `tools.md:13`). revise는 늘 `register`를 낸다(`agent.md:116`). 리뷰어 계약은 PASS가 곧 등록이라고 적는다(`roles/reviewer/agent.md:23`).
4. 리뷰어의 prior 판정은 해결 여부·이유뿐이다(`core/agent/types.go:223-227`, `schema.go:67-70`). 설계 리뷰에서는 원인 해결과 좁은 해소를 구분하지 않는다(`roles/reviewer/agent.md:51` 마지막 문장). 저장된 옛 판정에는 원인 값이 없다.
5. PASS 답은 요약 한 줄이고(`design_review.go:261`, `:325`, `:328`, `:408`) 라운드별 지적을 모으는 함수가 없다(`designReviewLatest`는 최신 하나만, `:98-122`).
6. 이미 PASS한 판본의 등록 경로가 없고, 등록 함수는 현재 판본만 검사해 같은 판본을 두 번 쓸 수 있다(`core/store/design_reviews.go:187-203`). 어느 판본으로 등록했는지는 `registered_run`의 결과에만 있고, 그 run 결과는 끝나지 않은 턴이 steer되면 revision 없는 결과로 덮인다(`core/store/design_delivery.go:57-63`, `core/engine/designer.go:179-183`) — 등록 근거로 쓰려면 끝난 턴의 run만 등록에 쓰여야 한다. 재시작 확인은 `registered_run == 그 리뷰 run`만 성공으로 본다(`core/engine/design_review.go:404`). 리뷰 턴 등록은 review 턴·run·출처 제안을 요구한다(`:100`, `:144-160`). 등록 준비 판정이 없다.
7. 콘솔은 등록을 막는다. `/design/register`는 409다(`cmd/theora/console_design.go:308-320`). 초안 행에 준비 여부가 없고(`console_chat.go:15-26`) 화면은 Goal이 연결된 초안을 숨긴다(`console/design.js:361`, `18-console.md:222`). 받은편지함에 설계 행이 없다(`console_inbox.go:187-199`, `console/console.js:788-814`).
8. DESIGN·프로토콜·TESTS 문장: §20.5(`20-design-chat.md:91`, `:97`, `:101`), §20.6(`:107-126`), §20.9(`:152`), §20.10(`:177`, `:186`), §7 reply·submit_review 행과 prior 문단(`07-agent.md:67`, `:76`, `:82`), §12 설계 review(`12-roles.md:63`), §18 대화 화면(`18-console.md:222`), §19 받은편지함(`19-notify.md:15`, `:22-27`), REVIEW-PROTOCOL(`:134`), TESTS.md DesignerReply·SubmitContract·DesignRegistration·DraftRegister·DesignDrafts·ConsoleDesign·ConsoleInbox·ConsoleChat.

## 2. 설계

### 2.1 행동 둘 (Task `review-action`)

- `draft_action.action`은 `review`|`register`. schema enum·`parseDesignReply`·`designDraftAction`이 두 값을 받는다.
- 출처: review 턴의 출처는 일반·revise 턴(두 행동)과 결정 카드 `answer` 턴(`review`만)이다. `validDesignSource`·`designReviewSource`가 같은 규칙을 쓴다. `designChoiceResult`는 answer 턴의 `register`만 거부한다(카드 답은 등록 권한이 아니다). `checkReviewRegistrationSource`는 지금처럼 일반·revise 턴의 `register`만 받는다.
- `designReplyProposal`: 두 행동 모두 지금의 판본 일치 검사와 "바뀌지 않은 changes_requested 판본 재리뷰 거부"를 거친다. `review`의 안내는 `r<n> 설계 리뷰를 시작합니다. PASS하면 지적 대응을 보이고 등록 요청을 기다립니다.`, `register`는 지금 문구. `publishDesignTurn`은 두 행동 모두 review 턴을 만든다(`designer_continue.go:98`).
- `runDesignReview`는 출처 행동을 `designReviewResult`의 비공개 필드(`card`·`registering`과 같은 방식)로 넘긴다. `designReviewDraft`는 두 행동을 받는다.
- `finishDesignReview` PASS: 출처가 `register`면 지금의 `registerDesignReview`. `review`면 `AnswerDesignTurn`으로 답과 안내 `r<n>은 등록 준비가 됐습니다. 등록 요청 전에는 등록하지 않습니다.`. PASS 답 문자열은 PASS 멈춤·등록·재시작 세 곳이 함수 `designPassAnswer` 하나를 쓴다(대응표는 2.2가 이 함수에 더한다).
- revise 지시 본문(`# Review findings` 다음 줄)에 `반영한 판본은 draft_action <행동>으로 다시 제안한다.`를 더한다. 리뷰만 요청했으면 수정 뒤에도 리뷰만, 등록을 요청했으면 수정 뒤 PASS에서 등록이다.
- 재시작: `resetDesignRegistrations`는 끝나지 않은 PASS review 턴의 출처 행동을 `designReviewSource`로 읽는다. `register`만 지금처럼 등록 확인을 하고, `review`는 `FinishDesignReviewRegistration`으로 PASS 답과 준비 안내를 기록한다(등록·등록 실패 안내 없음).
- 설계자 계약(`roles/designer/agent.md`, `tools.md`):
  - 50행: 결과 문장과 확인을 보이고 `이 내용으로 설계하겠습니다.`로 끝내 동의를 묻는다(결정 카드로 물어도 된다). 다음 사용자 메시지·카드 답이 동의하면 같은 run에서 초안을 쓰고 save_draft 뒤 `reply(text, draft_action {action:"review"})`로 끝낸다. "초안 써줘"가 먼저 와도 결과를 먼저 보이고 묻는다(지금 규칙 유지).
  - 52·108행: 저장된 초안의 판본을 바꿔 저장했으면 `review`를 제안한다(사람이 등록을 요청한 턴이면 `register`).
  - 114행: 등록 요청에는 `register`. 엔진은 등록 준비인 판본을 리뷰 없이 등록하고, 아니면 리뷰 PASS 뒤 등록한다. 초안 칸·알림의 등록 버튼으로도 등록할 수 있다.
  - 116행: revise는 지시 본문이 적은 행동으로 다시 제안한다.
  - tools.md 13행: 두 행동의 의미, "review PASS는 등록이 아니다", 카드 답 턴에서는 `review`만.
- 리뷰어 계약(`roles/reviewer/agent.md:23`): "PASS leads directly to engine registration" → PASS는 그 판본을 등록 준비로 만들며 등록은 사람의 등록 요청(`register` 출처면 곧바로)으로만 한다.
- 규모: production 약 130줄(엔진 80·store 20·agent 10·계약·문서 별도).

### 2.2 원인 판정과 대응표 (Task `fix-table`)

- `PriorFinding`에 `Fix string json:"fix,omitempty"`. submit_review의 prior 항목 schema에 `fix` enum `["cause","symptom"]`(필수 아님)을 더하고 설명에 "design review: required when resolved"를 쓴다.
- `Spec.PriorFix bool`: 참이면 `validatePrior`가 resolved prior에 `fix`를 요구하고 unresolved prior의 `fix`는 거부한다. 거짓(Task·Goal 리뷰)이면 `fix`는 있어도 없어도 받고 판정에 쓰지 않는다. `runDesignReview`만 참으로 둔다.
- 리뷰어 계약(`roles/reviewer/agent.md:51`): 해결 판정은 지금 그대로다(설계 리뷰는 새 판본이 그 rule을 어디에서도 더 위반하지 않을 때만 resolved, 같은 위반이 다른 곳에 남거나 우회됐으면 unresolved·재지적). `fix`는 resolved 안의 분류다: 위반을 낳은 설계 방식·가정을 바꿔 고쳤으면 `cause`, 그 방식은 그대로 두고 지적된 자리에 예외·덧댐을 더해 고쳤으면 `symptom`. 분류가 해결 판정을 바꾸지 않는다. reason의 첫 문장은 설계자가 어떻게 대응했는지다.
- `designReviewRounds(ctx, turns, goal)`: 이 대화의 review 턴을 순서대로 보고 그 run 결과가 같은 초안 id인 것을 모은다. 재사용 결과(2.3의 `reused`)는 라운드로 세지 않는다. `designReviewLatest`는 이 목록의 마지막이다. 표 범위는 마지막 PASS 직전의 PASS 다음부터 마지막 PASS까지다.
- 표: changes_requested 라운드 k의 지적 n마다 한 행. `지적`=`r<판본>-<n>`, `심각도`, `내용`=summary, `대응`=다음 라운드 prior[n].reason, `원인`=`cause`→`원인 해결`, `symptom`→`좁게 해소`, resolved인데 `fix`가 비면 `해결 (원인 판정 없음)`, unresolved→`미해결 (r<판본'>-<m> 재지적)`(reraises로 찾음). 다음 라운드가 prior 없이 시작했으면(사람이 고친 뒤 새 리뷰) `대응`=`다음 리뷰가 판정하지 않음`. PASS 라운드의 minor는 `미해결 (PASS minor)`. 셀의 `|`·줄바꿈은 escape한다. 지적이 하나도 없으면 표 대신 `지적 없이 PASS`.
- `designPassAnswer`가 요약 뒤 빈 줄과 표를 붙인다. `register` 출처 PASS·재시작 답도 같은 표를 쓴다. 답(`design_turns.answer`)은 모델 내용을 정리한 결과이므로 §20.1의 분리 규칙에 맞는다.
- 규모: production 약 120줄.

### 2.3 PASS 판본 등록 (Task `register-passed`)

- 등록 판본(store, `core/store/design_reviews.go`): `designRegisteredRevision(tx, chat, goal) (int64, error)`는 초안의 `registered_run`이 있으면 그 run 결과의 `revision`, 없으면 0이다. 결과를 읽을 수 없으면(있어서는 안 되는 상태) 추정하지 않고 오류로 돌려 등록과 준비 판정이 그 초안에서 실패한다. 이 값이 믿을 만한 이유: `registered_run`이 되는 run은 등록을 commit한 리뷰 턴의 run이거나(그 턴은 commit 뒤 steer 결과로 덮이지 않는다: `BeginDesignReviewRegistration`이 steer를 commit 전에 같은 transaction에서 거른다) 콘솔 등록이 고른 **끝난**(`delivery='done'`, 오류 없음) PASS 턴의 run이다(`finishDesignSteered`는 `answer IS NULL`인 턴만 덮는다). 옛 바이너리도 같은 `registered_run`을 쓰므로 전환 순서와 무관하다. 새 열·보충은 없다.
- 중복 방지 하나(store, `core/store/design_fields.go`의 schema 보충 목록, `design_turn_unread` 옆): `CREATE TRIGGER IF NOT EXISTS design_draft_register_once BEFORE UPDATE OF registered_run ON design_drafts WHEN OLD.registered_run IS NOT NULL AND NEW.registered_run IS NOT OLD.registered_run AND (SELECT json_extract(result,'$.revision') FROM runs WHERE id=NEW.registered_run) IS (SELECT json_extract(result,'$.revision') FROM runs WHERE id=OLD.registered_run) BEGIN SELECT RAISE(ABORT,'design draft revision already registered'); END`. ABORT는 그 UPDATE 문장을 취소하고 오류를 돌려주며, 같은 transaction의 앞선 `writeDesignGoal`은 호출자의 기존 deferred rollback(`design_reviews.go:105`, `store.go:191`)이 되돌린다. 두 결과의 revision을 모두 읽을 수 없으면(`NULL IS NULL`) 역시 거부한다(추정하지 않음). `registerDesignDraft`는 이 abort를 `ErrDesignAlreadyRegistered`로 바꾸기만 하고 Go 쪽 중복 판정을 따로 두지 않는다. 쓰는 열은 지금 그대로(`goal_id`·`registered_at`·`registered_run`)다. 첫 등록(`OLD.registered_run IS NULL`)과 다른 판본의 등록은 지나간다. 트리거가 생기기 전에는 새 등록 경로를 쓰는 바이너리도 없다(같은 바이너리의 open이 만든다). 리뷰 턴 등록(`BeginDesignReviewRegistration`, 교체 전 바이너리 포함)과 아래 콘솔 등록이 모두 이 UPDATE를 지나므로 어느 쪽이 먼저 이겨도 같은 revision의 Goal 쓰기는 한 번이다. 엔진은 `ErrDesignAlreadyRegistered`를 `AnswerDesignTurn`으로 PASS 답과 안내 `r<n>은 이미 등록했습니다 (Goal <id>).`로 끝낸다(issue 동기화 없음).
- 등록 준비(store 새 파일 `core/store/design_ready.go`): `DesignReady(ctx) ([]DesignReadyDraft, error)`는 모든 대화의 초안 중 그 대화 review 턴의 run 결과(stage `design_review`, JSON `revision`·`goal`·`review.verdict`)에서 그 초안 id의 최신 결과가 현재 revision의 `pass`이고 그 review 턴이 끝났으며(`delivery='done'`, 오류 없음 — steered로 끝난 턴은 아니다) `designRegisteredRevision`이 현재 revision이 아닌 것(chat id·대화 제목·초안 id·제목·revision·PASS run)이다. 끝나지 않은 review 턴의 PASS는 아직 등록 경로가 진행 중일 수 있어 준비가 아니다.
- 콘솔 등록(store): `RegisterReadyDesign(ctx, chat, goal, revision, at) (card []byte, err error)`는 writer transaction 하나에서 같은 준비 판정을 다시 하고(아니면 `ErrDesignNotReady`, 판본 불일치는 `ErrDesignDraftChanged`) 대화의 `registering_turn_id`가 있으면(리뷰 턴 등록 진행 중) `ErrDesignNotReady`, 그 뒤 `registerDesignDraft(tx, chat, passRun, revision, goal, at)`이다.
- 대화 등록(엔진, `core/engine/design_review.go`): `register` 출처 review 턴의 `runDesignReview`는 reviewer 호출 전에 그 초안이 제안 revision으로 등록 준비이면(위 판정) agent를 부르지 않고 `designReviewResult{Revision, Goal, Review: 그 결과의 Review, Reused: 그 PASS run id}`를 이 run의 결과로 쓴다(usage 0). 이후는 지금의 `finishDesignReview` → `registerDesignReview` 경로 그대로이며 정지·steer·대기 입력 재검사, 출처 제안 대조, 재시작 확인을 모두 유지한다. 답은 `설계 리뷰 r<n>: PASS (run <id> 재사용).`이고 대응표는 원래 PASS 답에 있으므로 다시 붙이지 않는다. `designReplyProposal`의 `register` 안내는 준비 판본이면 `r<n>은 리뷰 PASS한 판본이라 다시 리뷰하지 않고 등록합니다.`다.
- 재시작 확인(`resetDesignRegistration`): 성공 판정을 `registered_run == turn.RunID`에서 "초안의 등록 판본(`DesignDraft.RegisteredRevision`, `DesignDrafts`가 같은 식으로 읽음)이 그 PASS의 revision"으로 바꾼다. 콘솔이 먼저 등록한 판본도 `Goal <id> 등록을 재시작 뒤 확인했습니다.`가 되고 `등록하지 않은 것으로 봅니다`를 남기지 않는다.
- 콘솔 `/design/register` `{chat, goal, revision}`(양수·Goal id 형식 검사, 64 KiB·same-origin 그대로): `RegisterReadyDesign` → `syncGoalIssue(ctx, c.project, c.issues, s, card)` → `connectProjectWake` → 200 `{goal, warning}`. `ErrDesignNotReady`·`ErrDesignDraftChanged`·`ErrDesignAlreadyRegistered`는 409 `등록 준비가 된 판본이 아닙니다. 대화를 다시 확인하세요.`, 없는 대화 404. 모델 호출이 없다. Goal의 설계 발행·Task admission은 엔진의 다음 tick이다(§4.3-1). issue 동기화 실패는 Goal을 되돌리지 않고 warning과 `theora goal issue <goal>` 안내다(지금 `/goal/add`와 같다).
- `GET /api/design/<chat>`의 drafts에 `ready`(bool)를 더한다(`DesignReady` 결과에서).
- 규모: production 약 195줄(store 90·엔진 45·콘솔 60).

### 2.4 버튼과 알림 카드 (Task `ready-buttons`)

- 초안 칸(`console/design.js`): 목록은 `!d.goal_id || d.ready`(등록된 초안도 새 판본이 PASS하면 다시 보인다). 선택 초안이 `ready`면 머리의 `design-copy` 옆에 `등록` 버튼. 누르면 `post('/design/register', {chat, goal, revision})`, 성공하면 다시 읽고 toast `Goal <id>를 등록했습니다.`(warning이 있으면 덧붙임), 실패는 기존 오류 표시.
- 받은편지함: `consoleActionInbox`가 `DesignReady`로 행 `{kind:"design_ready", id:"<chat>/<goal>", chat, goal, revision, title:<대화 제목>, text:"대화 <제목>에서 등록 준비가 된 설계가 있습니다.", key:"design-ready:<chat>/<goal>:r<revision>"}`을 더한다. 등록·판본 변경으로 준비가 아니면 다음 snapshot에서 빠진다. 감추기는 기존 dismiss다.
- `paintInbox`: `design_ready`는 `<button class="inbox-item" data-action="design-open" data-chat>`(제목·글)과 형제 `V.actionButton('등록','design-register', …)`(Task 막힘 행의 예산 승인과 같은 구조, 버튼 중첩 없음). `design-open`은 받은편지함을 닫고 `/design/<chat>`으로 이동, `design-register`는 위 POST 뒤 toast이며 카드는 다음 snapshot이 지운다. 종류 이름은 `설계 등록`.
- 규모: production 약 90줄(JS 60·Go 30).

## 3. Task

**`review-action` — 리뷰 요청과 등록 요청을 나눈다** — 부족한 것 1·2·3·8(§20.5·§20.6·§7·§12·REVIEW-PROTOCOL 문장), 설계 2.1.

- 변경 허용 경로: `core/agent/designer.go`, `core/agent/contract_designer_reply_test.go`, `core/store/design_decisions.go`, `core/store/design_fields.go`, `core/engine/designer.go`, `core/engine/designer_continue.go`, `core/engine/design_review.go`, `core/engine/contracts_test.go`, `core/engine/contract_design_review_test.go`, `roles/designer/agent.md`, `roles/designer/tools.md`, `roles/reviewer/agent.md`, `docs/core/design/20-design-chat.md`, `docs/core/design/07-agent.md`, `docs/core/design/12-roles.md`, `docs/core/REVIEW-PROTOCOL.md`, `docs/core/TESTS.md`.
- 테스트: `TestDesignerReply`에 `review` 행동 수용·그 밖 행동 거부 행. `TestDesignRegistration`에 `DesignReviewStopsAtPass`: `review` 제안 → changes_requested → revise 지시에 `draft_action review` 문장 → 새 판본 `review` → PASS이고 Goal 없음·초안 goal_id 없음·안내가 준비 문구. 같은 표에 결정 카드 answer 턴의 `review`는 review 턴을 만들고 `register`는 거부되는 행, 끊긴 `review` PASS를 재시작하면 등록 시도·등록 실패 안내 없이 PASS 답으로 끝나는 행.
- TESTS.md: DesignerReply에 "리뷰 요청과 등록 요청을 구별하고 카드 답은 리뷰만 요청할 수 있으며", DesignRegistration에 "리뷰만 요청한 PASS는 등록하지 않고".
- 리뷰 전 필수 검사: `go test ./core/agent -run '^TestDesignerReply$' -count=1`, `go test ./core/engine -run '^(TestDesignRegistration|TestDraftRegister|TestDraftReviewHistory)$' -count=1`. 전체 검사는 gate가 한다.
- 읽을 DESIGN 절: §20.5·§20.6, §7.3 reply 행, §12 설계 review, §3.3.

**`fix-table` — PASS 답에 지적 대응표를 붙인다** — 부족한 것 4·5·8, 설계 2.2. deps `review-action`.

- 변경 허용 경로: `core/agent/types.go`, `core/agent/schema.go`, `core/agent/finish.go`, `core/agent/contract_submit_contract_test.go`, `core/engine/design_review.go`, `core/engine/contracts_test.go`, `core/engine/contract_design_review_test.go`, `roles/reviewer/agent.md`, `docs/core/design/20-design-chat.md`, `docs/core/design/07-agent.md`, `docs/core/design/12-roles.md`, `docs/core/TESTS.md`.
- 테스트: `TestSubmitContract`에 `PriorFix` 참일 때 resolved prior의 `fix` 없음·잘못된 값·unresolved의 `fix` 거부와 `cause`·`symptom` 수용, 거짓일 때 `fix` 없이 수용 행. `TestDesignRegistration`에 `DesignReviewTable`: 두 라운드 지적(`cause`, `symptom`, `fix` 없는 resolved, unresolved 재지적) 뒤 minor 하나 남긴 PASS → 답 표의 행·`원인` 값·`|` escape, 지적 없는 PASS는 `지적 없이 PASS`.
- TESTS.md: SubmitContract에 "설계 리뷰의 해결된 이전 지적은 해결 기준과 별개로 원인 해결 여부를 갖고", DesignRegistration에 "PASS 답은 직전 PASS 뒤 모든 지적의 대응표를 보이며 원인 판정이 없는 기록을 추정하지 않고".
- 리뷰 전 필수 검사: `go test ./core/agent -run '^TestSubmitContract$' -count=1`, `go test ./core/engine -run '^(TestDesignRegistration|TestDraftReviewHistory)$' -count=1`. 전체 검사는 gate가 한다.
- 읽을 DESIGN 절: §20.6, §12 설계 review, §7.3 submit_review, §3.3.

**`register-passed` — PASS한 판본을 리뷰 없이 등록한다** — 부족한 것 6·7(API)·8, 설계 2.3. deps `review-action`.

- 변경 허용 경로: `core/store/design_ready.go`(새), `core/store/design_reviews.go`, `core/store/design_drafts.go`, `core/store/design_fields.go`, `core/store/contract_design_drafts_test.go`, `core/engine/design_review.go`, `core/engine/designer.go`, `core/engine/draft_register_test.go`, `core/engine/contracts_test.go`, `core/engine/contract_design_review_test.go`, `cmd/theora/console_design.go`, `cmd/theora/console_chat.go`, `cmd/theora/console_design_contract_test.go`, `cmd/theora/contracts_test.go`, `docs/core/design/05-storage.md`, `docs/core/design/20-design-chat.md`, `docs/core/TESTS.md`.
- 테스트: `TestDesignDrafts`에 트리거 표(이 Goal 전 방식의 등록 UPDATE — `registered_run`만 바꾸는 SQL — 로 같은 판본을 두 번째 등록하면 abort되고 같은 transaction의 Goal 쓰기도 남지 않음, 다른 판본·첫 등록은 지나감, 재open은 트리거를 중복 생성하지 않음)와 등록 판본 표(`registered_run` 결과의 revision으로 읽히고, 이 Goal 전 방식의 UPDATE로 `registered_run`만 쓴 등록 뒤 새 판본 저장·PASS는 준비가 되며, 결과를 읽을 수 없는 등록 행은 준비·등록이 오류)와 준비 판정 표(최신 리뷰가 끝난 현재 판본 PASS → 준비, 판본 변경·최신 지적·끝나지 않은 PASS 턴·steered로 끝난 턴·그 revision으로 등록됨·리뷰 턴 등록 중 → 아님)와 `RegisterReadyDesign`의 성공 한 번·두 번째 거부·판본 불일치 `ErrDesignDraftChanged`. `TestDraftRegister`에 콘솔 등록이 먼저 이긴 뒤 같은 revision의 리뷰 턴 등록이 Goal을 다시 쓰지 않고 `이미 등록` 안내로 끝나는 모드와, 재사용 결정 뒤 콘솔이 먼저 등록하고 답 저장 전 재시작하면 `재시작 뒤 확인` 안내로 끝나는 모드. `TestDesignRegistration`에 `DesignRegisterPassed`: 준비 판본의 `register`가 reviewer 호출 0으로 같은 리뷰 턴 경로에서 Goal을 만들고(재사용 run id 기록), 준비가 아니면 reviewer를 부른다. `TestConsoleDesign`의 `caseConsoleDesignRegisterLocks`를 바꿔 준비 판본 200·`goal`, 준비 아님 409, 잘못된 입력 400, drafts의 `ready`.
- TESTS.md: DesignDrafts에 "등록 준비는 그 초안의 최신 리뷰가 현재 판본 PASS이고 그 판본으로 등록되지 않은 동안만이고", DraftRegister에 "같은 판본은 어느 등록 경로로든 한 번만 Goal을 쓰며", ConsoleDesign에 "등록 준비인 판본을 모델 없이 등록하며".
- 리뷰 전 필수 검사: `go test ./core/store -run '^TestDesignDrafts$' -count=1`, `go test ./core/engine -run '^(TestDesignRegistration|TestDraftRegister)$' -count=1`, `go test ./cmd/theora -run '^TestConsoleDesign$' -count=1`. 전체 검사는 gate가 한다.
- 읽을 DESIGN 절: §20.6, §20.10, §5.1 schema 보충(`design_turn_unread` 행), §5.5 design_drafts, §4.3-1 설계 발행, §3.3.

**`ready-buttons` — 초안 칸과 알림에 등록 버튼을 둔다** — 부족한 것 7(화면·받은편지함)·8, 설계 2.4. deps `register-passed`.

- 변경 허용 경로: `cmd/theora/console/design.js`, `cmd/theora/console/console.js`, `cmd/theora/console_inbox.go`, `cmd/theora/console_inbox_contract_test.go`, `cmd/theora/contracts_test.go`, `cmd/theora/console_chat_test.mjs`, `cmd/theora/console_toast_test.mjs`, `docs/core/design/18-console.md`, `docs/core/design/19-notify.md`, `docs/core/design/20-design-chat.md`, `docs/core/TESTS.md`.
- 테스트: `TestConsoleInbox`에 `caseInboxShowsDesignReady`(준비 초안이 key와 함께 행이 되고, `/design/register` 뒤나 판본 변경 뒤 빠짐). `console_chat_test.mjs`의 초안 선택 테스트에 `ready` 초안의 `등록` 버튼과 POST 본문, 비준비 초안에는 버튼 없음, 등록된 초안도 `ready`면 목록에 보임. `console_toast_test.mjs`의 받은편지함 카드 테스트에 `design_ready` 카드: 카드 버튼 안에 버튼 없음, 형제 `등록` 버튼의 POST, 카드 클릭의 `/design/<chat>` 이동.
- TESTS.md: ConsoleInbox에 "등록 준비 설계", ConsoleChat에 "등록 준비 초안의 등록 버튼".
- 리뷰 전 필수 검사: `go test ./cmd/theora -run '^(TestConsoleInbox|TestConsoleChat|TestConsoleEngine)$' -count=1`. 전체 검사는 gate가 한다.
- 읽을 DESIGN 절: §18 대화 화면 문단, §19.1·§19.2, §20.9, §20.10, UI 디자인 표준의 버튼·카드, §3.3.

## 4. 운영 전환

- 엔진 자기 변경: 각 Task는 엔진이 동작하는 상태로 끝난다. `review-action`만 착륙한 동안에는 버튼이 없고 대화 등록은 지금처럼 리뷰 뒤 등록이다. 재빌드 전 시작한 `register` 리뷰는 그대로 PASS에서 등록한다. `fix-table` 전에 끝난 라운드는 원인 값이 없어 표에 `해결 (원인 판정 없음)`으로 보인다.
- 기존 데이터와 교체 전 엔진: 등록 판본은 옛 바이너리도 쓰는 `registered_run`에서 읽으므로 새 바이너리 open·교체 전 엔진의 등록·새 엔진 시작의 순서와 무관하다. 지금까지의 PASS는 모두 `register` 출처라 대부분 등록 판본이 그 PASS의 revision이다. 등록이 실패했거나 재시작 뒤 미확인으로 끝난 PASS가 현재 판본이면 착륙 뒤 등록 준비로 보인다. 의도한 결과다(다시 리뷰하지 않고 버튼으로 등록).
- 경합과 혼합 버전: 같은 판본의 두 번째 등록은 DB 트리거가 막으므로 콘솔 등록·리뷰 턴 등록·교체 전 엔진의 등록이 어떤 순서로 와도 Goal 쓰기는 한 번이다. 트리거는 새 바이너리(콘솔이든 엔진이든)가 처음 open할 때 생기고, 새 등록 경로는 그 바이너리에만 있으므로 트리거 없이 새 경로가 도는 순간은 없다. 교체 전 엔진이 막히면 그 리뷰 턴은 지금 코드대로 `Goal을 등록하지 못했습니다: design draft revision already registered` 안내로 끝난다(Goal은 이미 다른 경로로 등록됨). 콘솔 등록은 리뷰 턴 등록이 진행 중(`registering_turn_id`)이면 409다.
