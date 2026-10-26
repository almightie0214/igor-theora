# 화면의 리뷰를 검토로, Goal 리뷰를 Goal 최종 검토로 부른다 (review-terms)

사람이 보는 글에서 검토 활동을 "리뷰"라고 부르던 곳을 "검토"로 바꾼다. 설계 리뷰는 "설계 검토", Goal 리뷰는 "Goal 최종 검토"다. 화면 역할명 "검토자"(G-429)와 활동어가 같은 낱말이 된다.

## 0. 결과

사용자 결정(2026-10-26, 운영 세션, 원문): 용어 혼재 지적과 G-429 `screen-terms` 등록 뒤, 활동어 리뷰/검토를 물었을 때 "설계 리뷰는 설계 검토로 가고 골 리뷰는 골 최종 검토 가 낫겠어."

지금의 동작(코드 확인, origin/main `f645b5b4`):

- 설계 대화의 검토 턴 글은 엔진이 한국어 고정 글로 저장한다: 검토 요청 턴 `설계 리뷰 · <goal> r<n>`(`designer_continue.go`), 답 첫 줄 `설계 리뷰 r<n>: 수정 요청 — blocking …`·`설계 리뷰 r<n>: PASS.`·`설계 리뷰 r<n>: PASS (run <id> 재사용).`(`design_review.go`), 검토 반영 턴 글 `설계 리뷰 r<n> (run <id>)의 지적을 반영한다.`(`design_review.go`, `turnRequest`가 `^설계 리뷰 (r\d+) \(run \d+\)`로 판본을 읽는다). 콘솔 `design.js.d/00-templates.js`의 `reviewText`(다섯 꼴)·`turnRequest`(반영 턴의 판본 추출)가 이 저장 글의 머리를 정규식으로 읽어 언어 표 글(`설계 리뷰 …` 키)로 보인다. 머리 밖의 본문(답 본문의 `**리뷰 요약**`·대응표의 `다음 리뷰가 판정하지 않음`·반영 턴 상세의 `V.sourceBox(turn.text)`)과 안내·오류는 저장 원문 그대로 보인다(`thread`, `DesignTurn.DisplayAnswer`). 엔진 Go 코드·Telegram(`telegramAssistantText`)·모델 문맥(`assistantTurnBlock`)은 이 글을 비교·해석하지 않는다(검색 확인). DESIGN §20.1은 "판정·파싱에 쓰는 리뷰 턴 머리(`설계 리뷰 …`)"를 원문으로 두고 화면에서 번역한다고 적는다. 저장된 대화 턴은 영구 기록이라 지금 형식의 턴이 계속 남는다.
- 언어 표를 거치는 리뷰 글(엔진이 그때의 언어로 써서 저장하거나 화면이 바로 보이는 것): `리뷰할 초안 r%d이 지금 초안과 달라 리뷰하지 않았습니다.`, `r%d 설계 리뷰를 시작합니다…`(두 가지), `r%d은 리뷰 PASS한 판본이라 다시 리뷰하지 않고 등록합니다.`, `리뷰가 한도를 넘어 끊겼습니다…`, `초안 r%d은 이미 리뷰 지적을 받았고…`, `**리뷰 요약**`, `다음 리뷰가 판정하지 않음`(design_review.go·design_review_answer.go·designer.go), 콘솔 `리뷰 지적 반영 · {0}`·`리뷰 지적 보기`. (언어 표에만 남은 `…도구 실행·리뷰 대기로…` 키는 쓰는 곳이 없다.) (`리뷰어가 답하지 못했습니다`는 G-429가 `검토자가 …`로 바꾼다.)
- Goal 검토: 콘솔 단계 이름 `goal_review: t('Goal 리뷰')`(`12-names.js`), 등록 때 덧붙는 Task 제목 `Goal 전체 리뷰`(`core/store/tasks.go`·`goal_update.go`가 `graph.WithGoalReview`에 넘김, Task 행에 저장). 운영 store의 열린 goal-review Task 11개가 이 저장 제목을 갖는다(2026-10-26 조회).
- Task spec 안의 "리뷰 전 필수 검사"(설계 초안·`child_start.go`가 쓰는 spec 본문)와 REVIEW-PROTOCOL·DESIGN의 과정 이름 "설계 리뷰"는 agent·개발 문서의 글이다.

결과(착륙 뒤 참이어야 하는 것):

1. **설계 검토 글.** 엔진은 새 검토 턴과 답을 `설계 검토 · <goal> r<n>`, `설계 검토 r<n>: 수정 요청 — …`, `설계 검토 r<n>: PASS.`, `설계 검토 r<n>: PASS (run <id> 재사용).`, `설계 검토 r<n> (run <id>)의 지적을 반영한다.`로 저장한다. 콘솔의 머리 해석(`reviewText` 다섯 꼴, `turnRequest`의 판본 추출)은 저장 기록의 두 꼴(`설계 리뷰`·`설계 검토`)을 모두 읽어 같은 언어 표 글(`설계 검토 …` 키)로 보인다. 그래서 착륙 전 대화의 검토 턴도 머리(요청 줄·결과 첫 줄·반영 턴 머리)는 `설계 검토`로 보이고 판본 추출도 된다. 머리 밖의 저장 본문(옛 답 본문·옛 반영 상세·옛 안내·오류)은 기록 원문이라 그대로 보인다. 저장된 옛 턴은 고치지 않으며, 사용자·모델이 쓴 본문을 치환하지 않는다.
2. **언어 표 글.** 위 목록의 "리뷰"는 모두 "검토"(`검토할 초안…`, `r%d 설계 검토를 시작합니다…`, `검토 PASS한 판본…`, `검토가 한도를 넘어…`, `검토 지적`, `검토 요약`, `다음 검토가 판정하지 않음`, `검토 지적 반영 · {0}`, `검토 지적 보기`)다. 쓰는 곳 없는 `…리뷰 대기로…` 키는 언어 표에서 지운다. 다른 언어 표도 같은 키로 옮긴다(영어 review 낱말은 그대로 가능).
3. **Goal 최종 검토.** 단계 이름 `goal_review`는 `Goal 최종 검토`, 새로 등록하는 Goal의 goal-review Task 제목도 `Goal 최종 검토`(언어 표)다. Task id `goal-review`와 단계 값 `goal_review`는 그대로다.
4. 바꾸지 않는 것: Task spec 본문의 "리뷰 전 필수 검사" 같은 작성 글, REVIEW-PROTOCOL·DESIGN·역할 계약의 과정 이름, 코드 식별자, 저장된 옛 턴·Task 행.

전환(운영자 1회, 전환 코드 없음): 착륙 뒤 열린 goal-review Task의 저장 제목 `Goal 전체 리뷰`를 `theora goal update`로 `Goal 최종 검토`로 바꾼다(조회 결과를 `.theora/evidence/review-terms/`에 둔다). 닫힌·완료된 Task의 제목은 기록으로 둔다.

확인(운영자, 착륙 뒤):

- 한국어 콘솔에서 새 검토 턴은 머리·본문·안내 모두 "검토"로, 옛 검토 턴은 머리가 `설계 검토 …`로 보이고(옛 본문은 원문), 보드·상세의 단계와 열린 goal-review 제목이 `Goal 최종 검토`로 보인다.

## 1. 부족한 것

1-1. 같은 활동을 화면에서 "리뷰"와 "검토"로 섞어 부르고, Goal 검토 이름이 사용자가 정한 "Goal 최종 검토"가 아니다.

## 2. 변경 (`review-display`)

- `core/engine/design_review.go`·`design_review_answer.go`·`designer.go`·`designer_continue.go`: 저장 글과 언어 표 키.
- `core/store/tasks.go`·`core/store/goal_update.go`: goal-review 제목 키.
- 콘솔 `design.js.d/00-templates.js`(`reviewText`·`turnRequest`의 정규식과 키), `views.js.d/12-names.js`(`goal_review`).
- `core/lang/` 다섯 언어 표.
- DESIGN: 화면 글을 정한 문장만 고친다(전체 검색으로 확인): §20.1의 저장 머리 문장(새 머리는 `설계 검토 …`, 화면은 옛 `설계 리뷰 …` 머리도 읽고 머리 밖 본문은 원문), §4.1의 goal-review 기본 제목 `Goal 전체 리뷰`(저장 제목은 언어 전환으로 바꾸지 않는다는 문장은 그대로), §4의 `#### Goal 전체 리뷰` 절 제목과 그 안의 제목 문장, §20.6의 검토 안내·답·반영 턴 글(`r<n> 설계 리뷰를 시작합니다…`, `리뷰할 초안…`, `r<n>은 리뷰 PASS한 판본…`, `설계 리뷰 r<n>: 수정 요청 …`, `**리뷰 요약**`, `설계 리뷰 r<n> (run <id>)의 지적을 반영한다.`, `설계 리뷰 r<n>: PASS. …`, `리뷰가 한도를 넘어…`, `다음 리뷰가 판정하지 않음`, `설계 리뷰 r<n>: PASS (run <id> 재사용).`)과 콘솔이 옛 꼴도 읽는다는 문장. TESTS.md의 해당 문장. 과정을 가리키는 "리뷰"(Task 리뷰·Goal 리뷰·설계 리뷰 과정, 리뷰 지적 등 설명 문장)는 그대로다.

## 3. 하지 않는 것

- 저장된 옛 턴 글·Task 행을 고치는 전환 코드(옛 턴은 화면이 두 꼴을 읽고, 열린 goal-review 제목은 운영자 1회 갱신).
- 개발 문서·역할 계약·Task spec의 "리뷰" 낱말 정리.

## 4. Task

Task 하나라 `goal-review`는 붙지 않는다.

1. **`review-display` — 화면의 리뷰를 검토로, Goal 리뷰를 Goal 최종 검토로 보인다** (production 약 40줄, 언어 표 별도). 선행: `screen-terms/terms-display`(같은 `design_review.go`·언어 표·DESIGN을 고친다). 읽기: 이 설계 §0~3, DESIGN §20.1 저장 원문과 화면 번역, §4.1 식별자(goal-review 제목), §4 Goal 전체 리뷰 절, §18 단계 이름·설계 대화 화면, §20.6 독립 리뷰와 등록(검토 턴·답·안내). 코드: `core/engine/design_review.go`, `core/engine/design_review_answer.go`, `core/engine/designer.go`, `core/engine/designer_continue.go`, `core/store/tasks.go`, `core/store/goal_update.go`, `core/graph/goal_review.go`의 `WithGoalReview`, `cmd/theora/console/design.js.d/00-templates.js`의 `reviewText`·`turnRequest`, `cmd/theora/console/views.js.d/12-names.js`. 부족한 것: 1-1. 완료 조건: §0 결과 1~4가 반영되고, `TestDesignRegistration`·`TestDraftRegister`·`TestDraftReviewHistory`의 기대 저장 글·안내가 `설계 검토 …`·`검토 …`인 사례가, `TestLanguageTalk`(`Korean title`·`languageTalkRegistration`)에 등록으로 생긴 goal-review Task 제목이 `Goal 최종 검토`인 사례가, `TestGoalUpdate`에 Task 하나인 Goal에 Task를 더해 처음 생기는 goal-review(`extendGoalReview`)의 제목이 `Goal 최종 검토`인 사례가, `TestLanguageChat`(`console_language_chat_test.mjs`)에 머리 다섯 꼴(요청 `· g r1`, 수정 요청, PASS, 재사용 PASS, `(run <id>)`)과 첫 줄이 `# Review findings`인 여러 줄 `kind='revise'` 턴을 옛 꼴·새 꼴로 각각 두어 한국어 화면에서 머리가 모두 `설계 검토 …`로, 영어 화면에서 영어 표 글로 보이고 반영 턴의 판본이 두 꼴 모두에서 추출되는 사례가, `TestConsoleNavigation`(상세·보드 경로)·`TestConsoleExecution`에 단계 이름 `Goal 최종 검토`가 보이는 사례가 있다. 리뷰 전 필수 검사: `go test ./core/engine -run '^(TestDesignRegistration|TestDraftRegister|TestDraftReviewHistory|TestLanguageTalk)$' -count=1`, `go test ./core/store -run '^TestGoalUpdate$' -count=1`, `go test ./cmd/theora -run '^(TestLanguageChat|TestConsoleNavigation|TestConsoleExecution)$' -count=1`. 변경 허용 경로: `core/engine/design_review.go`, `core/engine/design_review_answer.go`, `core/engine/designer.go`, `core/engine/designer_continue.go`, `core/engine/contract_design_review_test.go`, `core/engine/contract_design_review_register_test.go`, `core/engine/draft_register_test.go`, `core/engine/language_talk_contract_test.go`, `core/store/tasks.go`, `core/store/goal_update.go`, `core/store/contract_goal_update_test.go`, `cmd/theora/console/design.js.d/00-templates.js`, `cmd/theora/console/views.js.d/12-names.js`, `cmd/theora/console_language_chat_test.mjs`, `cmd/theora/console_board_columns_test.mjs`, `cmd/theora/console_route_detail_test.mjs`, `cmd/theora/console_route_done_time_test.mjs`, `core/lang/`, `docs/core/design/04-execution.md`, `docs/core/design/18-console.md`, `docs/core/design/20-design-chat.md`, `docs/core/TESTS.md`.
