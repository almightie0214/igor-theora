# 엔진 안내를 답과 따로 저장해 모델 문맥에서 뺀다 (engine-notice-context)

설계·비서 대화에서 엔진이 화면용으로 덧붙이는 안내(끼어들기 반영, 등록 리뷰 시작, 초안 삭제 확인, 제안 불일치, 등록 결과)는 지금 모델 답과 같은 `design_turns.answer` 칸에 섞여 저장된다. 그래서 다음 턴의 새 packet 대화 기록, 등록 리뷰의 `# Designer reply`, 비서의 이전 대화에 엔진 문구가 모델의 말처럼 들어간다. 안내를 별도 칸에 저장하고 화면·Telegram 표시에서만 답 뒤에 붙인다.

이 파일이 이 Goal의 설계 정본이다. 오류 문구(`turn.Error`)를 문맥에서 빼는 일은 `chat-model`(`chat-model-store`)이 하고, 이 Goal은 그 뒤에 답 칸의 안내를 뺀다. 한 번만 필요한 전환을 위한 코드는 두지 않는다. 기존 행은 착륙 때 운영 세션이 실제 자료를 확인하고 한 번 처리한다.

## 0. 결과

사용자 결정(2026-10-19, 설계 대화): 엔진 안내는 채팅창 표시용이며 어떤 모델 문맥에도 넣지 않는다.

결과(착륙 뒤 참이어야 하는 것):
1. **저장.** `design_turns`에 `notice TEXT NOT NULL DEFAULT ''`가 있다. `answer`는 모델이 낸 내용만 담는다(설계자·비서 reply 원문, 리뷰어 판정·요약·지적을 엔진이 정리한 리뷰 결과 포함). 엔진이 상태나 다음 행동을 알리는 문구는 `notice`에 저장한다: 끼어들기 반영 안내, 등록 리뷰 시작·재리뷰 거절 안내, 초안 삭제 확인 안내, 제안 불일치 안내, 등록 결과(성공·실패·등록 기능 없음·재시작 뒤 확인) 안내.
2. **끼어든 턴과 완료 판정.** 끼어들기로 끝난 입력(`delivery='steered'`)은 답이 빈 문자열이고 안내가 `추가 지시를 반영해 이어서 진행합니다.`다. 지금 "답 또는 오류가 있으면 끝난 턴"으로 보는 곳은 모두 "답·안내·오류 중 하나라도 있으면 끝난 턴"으로 본다(정지 턴을 허용하는 기존 예외는 그대로다).
3. **표시.** `GET /api/design/<chat>`·`/api/assistant` 턴의 `answer`와 Telegram 비서 답은 표시용으로 답, 빈 줄, 안내 순서로 합친 값이다(둘 중 하나가 비면 다른 하나만). 그래서 콘솔 화면 JS는 바꾸지 않고 지금과 같은 문구가 보인다. 두 경우만 달라진다: 제안 불일치 턴은 전에는 안내가 모델 답을 대신했고 이제 모델 답 뒤에 안내가 보인다. 재시작 뒤 등록 결과를 확인한 리뷰 턴은 전에는 등록 안내만 보였고 이제 `설계 리뷰 r<n>: PASS. <요약>` 뒤에 등록 안내가 보인다(리뷰 턴의 답은 언제나 리뷰 결과다).
4. **문맥.** 새로 시작하는 설계 packet의 `# Conversation`, 등록 리뷰 packet의 `# Designer reply`, 비서의 이전 대화에는 `answer`만 들어가고 `notice`는 들어가지 않는다. 답이 빈 완료 턴(끼어든 턴)은 `chat-model`이 답 없는 입력에 쓰는 형식과 같이 요청 절(제목·글·첨부 이름)만 넣는다. 이어 가기(provider 대화를 잇는 경로)는 저장 답이 아니라 직전 run의 요청 기록(events)을 쓴다. 착륙 뒤 새로 만들어지는 요청 기록에는 안내가 없으므로 새 대화와 착륙 뒤 새로 시작한 사슬은 깨끗하다. 착륙 전에 안내가 섞인 packet으로 만든 요청 기록을 잇는 대화는 그 기록이 남는 한 옛 안내를 문맥에 지니며, 코드로 고치지 않고 아래 운영 확인으로 다룬다.
5. 그 밖의 대화 흐름·상태 전이·화면 동작은 바꾸지 않는다.

착륙 때 운영 세션 확인(코드 없음):
- 재빌드 뒤 새 바이너리가 칸을 더하면 등록 전 대화(등록된 대화는 읽기 전용이라 문맥에 다시 쓰이지 않는다)의 기존 행을 본다. 2026-10-19 조회(읽기 전용): 등록 전 설계 대화 4개·비서 1개에서 답이 `추가 지시를 반영해 이어서 진행합니다.`인 행 1건, 다른 안내가 섞인 답 0건. 착륙 때 같은 조회를 다시 하고, 안내만 있는 행은 전체를 `notice`로 옮기고, 안내가 덧붙은 행은 실제 생성 형식(§1의 각 문구)과 내용을 보고 나눈다. 운영 DB 변경은 그때 사용자 승인을 받는다.
- 같은 때 등록 전 설계 대화마다 마지막 설계 run의 요청 기록(events)에 안내 문구가 있는지 조회한다. 2026-10-19: 대화 3(초안 삭제 확인 안내)·대화 8(끼어들기 안내). 남아 있으면 사용자에게 알려 그 대화를 계속 쓸지(옛 안내가 이어 가기 문맥에 남는다) 새 대화로 옮길지 정하게 한다.
- 설계 대화에서 진행 중에 `지금 끼어들기`로 보낸 뒤, 다음 run의 요청 기록(events)에 `추가 지시를 반영해`가 없는지, 화면에는 지금처럼 보이는지 확인해 `.theora/evidence/engine-notice-context/`에 남긴다.

## 1. 부족한 것

근거는 main `5e47f0fb` 기준이다.

- 1-1 안내를 둘 칸이 없다: `core/store/schema.sql:107`의 `design_turns`는 `answer` 하나뿐이고, `core/store/design_chats.go:33` `DesignTurn`·`:55` `DesignTurnMeta`에 안내 필드가 없으며, `core/store/seq.go:28` 근처의 "없으면 추가" 열 목록에도 없다.
- 1-2 끼어들기 안내가 답으로 저장된다: `core/store/design_delivery.go:21` `DesignSteeredText`를 `:57` `finishDesignSteered`와 `:283`(review·revise 정리)이 `answer`에 쓰고, `core/engine/designer_continue.go:23` `designSteeredResult`·`:36` `publishDesignTurn`이 같은 문구를 답으로 넘긴다(`core/engine/designer.go:174`·`:246`, `core/engine/design_review.go:64`, `core/engine/assistant.go:74`에서 사용).
- 1-3 설계자 답에 안내를 덧붙이거나 바꿔 넣는다: `core/engine/designer.go:359`(제안 불일치가 답을 대체), `:368`(재리뷰 거절), `:371`(등록 리뷰 시작), `:376`(삭제 확인 문구)이 `result.Text`를 고치고, `designer_continue.go:45`가 그 값을 답으로 저장한다.
- 1-4 등록 결과가 리뷰 답에 붙는다: `core/engine/design_review.go:282`~`:297`(등록 기능 없음·실패·성공·issue 경고)은 PASS 요약 뒤에 안내를 이어, `:361`·`:369`(재시작 뒤 확인)는 PASS 요약 없이 안내만 `FinishDesignReviewRegistration`(`core/store/design_reviews.go:156`)에 답으로 넘긴다.
- 1-5 문맥 조립이 답 칸을 그대로 쓴다: `core/engine/designer_packet.go:39`(답·오류가 비면 건너뜀)·`:77` `designConversationBlock`, `core/engine/design_review.go:167` `# Designer reply`, `core/engine/assistant.go:112`~`:115` `assistantConversation`.
- 1-6 답 문자열로 완료를 판정하거나 표시하는 곳: `core/store/design_reviews.go:20` `checkDesignReply`(빈 답 거부), `core/engine/design_review.go:348`(재시작 때 미완료 PASS 리뷰 찾기: 답이 비었고 오류가 없거나 정지인 리뷰), `core/engine/designer_packet.go:39`(답·오류가 비면 대화 기록에서 건너뜀), `cmd/theora/console_assistant.go:212`(되돌릴 턴 찾기), 표시는 `cmd/theora/console_design.go:161`(턴 행)과 `cmd/theora/telegram_assistant.go:123`(Telegram 비서 답).
- 1-7 문서: DESIGN §5(`design_turns` 정의 `docs/core/design/05-storage.md:107`, 열 추가 표 `:151`~`:153`), §12.10(비서 이전 대화 `docs/core/design/12-roles.md:185`), §20.4(Conversation), §20.5(삭제 확인을 답에 붙임), §20.6(리뷰 시작 안내를 답에 붙임, 등록 결과), §20.7(끼어들기 상태 답), §20.10(턴 `answer`의 뜻).

## 2. 변경

- **칸**: `schema.sql`의 `design_turns`와 `seq.go`의 열 추가 목록에 `notice TEXT NOT NULL DEFAULT ''`를 더한다. `DesignTurn.Notice`를 읽고, `DesignTurnMeta.Notice`를 답을 쓰는 store 함수(`AnswerDesignTurnThen`·`FinishDesignReviewRegistration`)가 같은 UPDATE에서 `notice`로 쓴다. `checkDesignReply`는 답과 안내가 모두 비었을 때만 거부한다.
- **끼어들기**: `finishDesignSteered`와 review·revise 정리는 `answer=''`, `notice=DesignSteeredText`로 쓴다. 엔진이 끼어들기로 끝내는 경로(`designSteeredResult`, `publishDesignTurn`의 steered 분기)는 빈 답과 `meta.Notice=DesignSteeredText`를 넘긴다.
- **설계자 안내**: `designReplyProposal`은 `result.Text`를 고치지 않고 안내 문자열을 돌려주며, 호출 쪽이 그것을 `meta.Notice`로 저장되게 한다(현재 `runDesignTurn`에서 부르는 위치를 `publishDesignTurn` 쪽으로 옮겨도 된다; 제안 검사·`DraftAction` 정리 순서는 유지). 제안 불일치도 모델 답을 지우지 않고 안내만 넣는다.
- **등록 결과**: `registerDesignReview`·`resetDesignRegistration`은 답에 `설계 리뷰 r<n>: PASS. <요약>`만 두고 등록 결과 문구를 안내로 넘긴다(재시작 경로도 같은 답을 쓴다).
- **완료 판정**: 결과 2의 규칙을 한 곳의 판정(예: `DesignTurn`의 끝남 메서드)으로 두고, `design_review.go:348`의 재시작 검색(정지 예외 유지), `designPacket`의 대화 기록 포함, `console_assistant.go:212`이 그것을 쓴다.
- **표시**: store에 `DesignTurn`의 표시 문자열(답, 빈 줄, 안내) 메서드 하나를 두고 `console_design.go`의 턴 행 `answer`와 `telegram_assistant.go`가 쓴다. 화면 JS는 바꾸지 않는다.
- **문맥**: `designPacket`은 결과 2의 완료 판정으로 대화 기록 포함을 정한다. `designConversationBlock`과 `assistantConversation`은 `answer`만 쓰고, 답이 빈 완료 턴은 요청 절만 쓴다(`chat-model-store`가 답 없는 입력에 쓰는 형식을 그대로 쓴다). `# Designer reply`는 `answer`만 쓴다(칸이 나뉘면 자동으로 그렇게 된다).
- **문서**: §5의 `design_turns` 정의와 열 추가 표에 `notice`를, §20.1에 "답은 모델 내용, 안내는 표시 전용이며 모델 문맥에 넣지 않는다"는 규칙과 이유를, §20.4·§12.10에 문맥은 답만 쓴다는 문장을, §20.5·§20.6·§20.7의 "답에 붙인다/상태 답"을 안내 칸 기록으로, §20.10의 턴 `answer`를 표시용 합친 값으로 고친다.

## 3. 하지 않는 것

- 오류 문구를 문맥에서 빼는 일과 답 없는 입력의 판정은 `chat-model`이 한다. 이 Goal은 그 형식을 다시 정하지 않는다.
- API에 `notice` 필드를 따로 내거나 화면에서 안내를 다르게 꾸미지 않는다. 필요해지면 따로 한다.
- 결정 카드 처리 문구(`core/store/design_decisions.go:31`·`:32`)와 등록 뒤 남은 입력의 결과는 run 없는 턴이거나 등록된 대화라 설계 문맥에 들어가지 않으므로 그대로 둔다. 진행 표시·스트림·Maestro·Task 쪽 안내는 다루지 않는다.
- 기존 행을 고치는 전환 코드는 두지 않는다(§0의 운영 확인).
- 테스트: 새 계약을 만들지 않고 기존 `DesignTurns`(store), `DesignConversation`·`DesignRegistration`(engine), `ConsoleDesign`·`TelegramConversation`(cmd/theora) 계약의 단언을 바꾸거나 보탠다. 패키지 줄 상한(`core/policy/tests_test.go`)은 올리지 않고 기존 단언 교체로 맞춘다(TESTS.md 규칙상 상한 인상은 같은 diff의 계약 추가와 그 이름의 테스트가 있을 때만이며, 이 Goal은 새 계약을 만들지 않는다). 전체 검사는 gate가 한다.

## 4. Task

1. **`engine-notice-context` — 엔진 안내를 답과 따로 저장해 모델 문맥에서 뺀다** (production 약 80~150줄). 읽기: 이 설계 §0~3, DESIGN §5의 `design_turns`와 열 추가 표, §12.10, §20.1·§20.4~§20.7·§20.10, DESIGN §3(§3.5). 부족한 것: 1-1~1-7. 결과: 1~5. 완료 조건: 끼어든 턴·등록 리뷰 시작 안내가 있는 턴·삭제 확인 턴·등록 실패 리뷰 턴이 있는 대화에서 새 설계 packet, 등록 리뷰 packet, 비서 이전 대화에 안내 문구가 없고(끼어든 턴의 사용자 글은 있음), 같은 턴의 API `answer`·Telegram 문구는 답과 안내를 합친 값임을 기존 계약 테스트가 검사한다. 리뷰 전 필수 검사: `go test ./core/store -run 'Design|Assistant' -count=1`, `go test ./core/engine -run 'Design|Assistant' -count=1`, `go test ./cmd/theora -run 'ConsoleDesign|ConsoleAssistant|Telegram' -count=1`. 변경 허용 경로: `core/store/`, `core/engine/designer.go`, `core/engine/designer_continue.go`, `core/engine/designer_packet.go`, `core/engine/design_review.go`, `core/engine/assistant.go`, `core/engine/contract_design`(접두어, `contract_designer_*` 포함), `core/engine/contract_assistant`(접두어), `cmd/theora/console_design.go`, `cmd/theora/console_assistant.go`, `cmd/theora/telegram_assistant.go`, `cmd/theora/console_design`(접두어 테스트), `cmd/theora/console_assistant`(접두어 테스트), `cmd/theora/telegram_assistant_contract_test.go`, `docs/core/design/05-storage.md`, `docs/core/design/12-roles.md`, `docs/core/design/20-design-chat.md`, `docs/core/TESTS.md`, `core/policy/tests_test.go`. touches: `core/store/schema.sql`, `core/store/seq.go`, `core/store/design_chats.go`, `core/store/design_delivery.go`, `core/store/design_reviews.go`, `core/engine/designer.go`, `core/engine/designer_continue.go`, `core/engine/designer_packet.go`, `core/engine/design_review.go`, `core/engine/assistant.go`, `cmd/theora/console_design.go`, `cmd/theora/console_assistant.go`, `cmd/theora/telegram_assistant.go`, `docs/core/design/05-storage.md`, `docs/core/design/12-roles.md`, `docs/core/design/20-design-chat.md`. deps: `chat-model/chat-model-store`(같은 문맥 조립 함수의 답 없는 입력 형식을 먼저 정한다). 등록은 `chat-model` 등록 뒤에 한다.
