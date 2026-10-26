# 새 대화로 옮길 때 설계자 답도 넘긴다 (new-chat-carry)

결정 카드에서 `new-chat`을 고르면, 새 대화가 원래 사용자 글·첨부와 카드가 붙은 설계자 답을 첫 완료 턴으로 옮겨 받고 카드 답을 첫 입력으로 처리한다. 그래서 새 대화는 원래 대화를 다시 조사하지 않고 그 정리에서 바로 이어 간다.

## 0. 결과

**원래 요청.** "새 세션에서 새로운 주제를 가져가는데 보내야 할 데이터를 잘못 보내고 있는 것 같아." 첨부 화면을 보면, 넘김 분석 대화에서 사용자가 "tell은 내가 할게. 새 대화에서 설계 개정 진행해."라고 했고, 설계자는 새 대화에서 할 일(대상 Goal, 고칠 곳, 바뀌지 않는 것)을 정리한 답에 `new-chat` 카드를 붙였다. 사용자가 `새 대화로`를 골랐는데 새 대화 87은 사용자 글 한 줄만 받았다. 그래서 "원래 대화 내용을 볼 수 없다"고 한 뒤 main을 6분 16초 동안 다시 조사해 방향을 직접 정했다.

**사람의 결정.**
- 넘길 것: 카드가 붙은 설계자 답 전문과, 지금처럼 사용자 글·첨부. 원래 대화의 첫 입력·첨부(handover.md 등)는 넘기지 않는다.
- 오염: 새 대화는 오염 없이 시작한다. 사용자가 읽고 고른 답이므로 다른 agent의 글로 보지 않는다.
- 넣는 방식(설계 리뷰 r1 뒤): 첨부가 아니라 원래 사용자 글·답을 새 대화의 첫 완료 턴으로 옮긴다. 첨부는 text 예산을 넘으면 본문이 빠지지만, 대화 문맥은 말없이 버리지 않고 넘치면 압축하기 때문이다.

**결과(관찰 가능한 상태).** `new-chat`을 고르면 새 대화는 두 턴으로 시작한다.
- 첫 턴(완료): 원인 사용자 글·첨부, 카드가 붙은 설계자 답 전문, 그 결정 카드. 실행 없이 옮긴 턴이다.
- 둘째 턴(ready): 사용자의 카드 답(질문·고른 선택지·덧붙인 글·첨부). 첫 턴의 카드에 대한 답이다.

새 대화의 첫 설계자 run은 packet의 `# Conversation`에서 옮긴 사용자 글과 설계자 답 전문을 받는다. `## Message`에서는 카드 답을 받는다. 오염 없이 시작하고, 행동 판정은 원래 대화와 같이 질문·고른 선택지를 사용자 요청으로 본다. 화면에서는 새 대화 첫머리에 옮긴 사용자 글·설계자 답·답한 카드가 보인다. 설계자 계약은 `new-chat` 카드를 내는 답을 새 대화가 그 답만 읽고 이어 갈 수 있게 쓰라고 정한다. 이 Goal은 착륙한 Task의 약속이 깨진 결함이 아니라 §20.5 사양을 바꾸는 것이므로 `defect_of`를 두지 않는다.

**검사.**
- 리뷰 전 필수(implementer, attempt worktree):
  - `go test ./core/store -run TestNewChatChoice -count=1`: 새 대화의 두 턴 내용·순서·연결(둘째 턴의 source가 첫 턴)·첨부, 빈 request_id, 재요청에도 중복 없음, 실패하면 모두 남지 않음을 본다.
  - `go test ./core/engine -run TestChatPacket -count=1`: 옮긴 대화의 첫 실제 provider 요청에 옮긴 사용자 글·설계자 답이 Conversation으로, 카드 답이 Message로 들어 있는지, run에 `assistant_taint` note가 없는지 본다.
- 착륙 뒤 운영자 관측(사용자, 엔진 재기동 뒤 콘솔, REVIEW-PROTOCOL §8 화면 검수, evidence `.theora/evidence/new-chat-carry/` 화면 캡처): 어떤 대화에서 설계자가 할 일을 정리한 답에 `new-chat` 카드를 붙이게 하고 `새 대화로`를 고른다. 새 대화 첫머리에 옮긴 사용자 글·설계자 답·답한 카드가 보이는지 확인한다. 새 대화의 첫 답이 그 정리를 근거로 말하고 "원래 대화를 볼 수 없다"고 하지 않는지 확인한다.

## 1. 현재와의 차이

1-1. `new-chat` 답은 원인 사용자 턴의 글(`core/store/design_choice_chat.go:27-30`, `:45`)과 첨부(`:53`)만 새 대화의 ready 입력으로 복사한다. 카드가 붙은 턴(`source`)의 `answer`·`decision`과 사용자의 카드 답 턴은 옮기지 않는다. 그래서 사용자 글이 "새 대화에서 진행해" 같은 짧은 가리킴이면, 해야 할 일의 내용이 넘어가지 않는다.
1-2. DESIGN §20.5(`docs/core/design/20-design-chat.md:156`)는 "원인 사용자 턴의 글·첨부를 새 대화의 ready 입력으로 복사"하고 "답 턴에 덧붙인 첨부는 원래 대화의 답 턴에 남는다"고 정한다.
1-3. 설계자 계약 `roles/designer/agent.md:122`, `roles/designer/tools.md:21`, DESIGN §12.6(`docs/core/design/12-roles.md:151`)은 새 주제에서 `new-chat` 카드로 한 번 묻는 것만 말한다. 새 대화가 무엇을 받는지는 적혀 있지 않다. 이번 사례에서 설계자는 "새 대화에서 처음 할 일은 이렇습니다"라고 쓰며 그 답이 넘어간다고 기대했다.
1-4. TESTS.md의 `NewChatChoice`(`docs/core/TESTS.md:244`)는 "사용자 글·첨부·범위를 옮긴다"는 문장이다. `core/store/design_choice_chat_test.go:85-94`는 새 대화 턴이 하나이고 첨부가 `memo.txt` 하나인지만 단언한다. `ChatPacket`(`TESTS.md:139`, `core/engine/contract_chat_packet_test.go:18-82`)에는 옮긴 대화의 packet을 보는 줄이 없다.

재사용할 것(관찰):
- 새 packet의 Conversation은 압축되지 않은 완료 턴(`Complete()`: 답·notice·오류 중 하나가 있음, `core/store/design_chats.go:69-71`)의 사용자 글·첨부 이름·답·결정 카드를 넣는다(`core/engine/assistant.go:178-200`). 실행(run) 여부는 보지 않는다. 39,900 rune을 넘으면 먼저 자동 압축하고, 오래된 글을 말없이 버리지 않는다(DESIGN §20.4 `20-design-chat.md:124`). 반면 첨부 본문은 text 예산을 넘으면 이름만 간다(`designer_packet.go:179-222`, §20.4 `:128`). 그래서 답은 첨부가 아니라 완료 턴으로 옮긴다.
- 카드 답 턴의 행동 판정 요청은 같은 대화의 `source_turn_id` 턴의 `decision`과 답 턴의 `answers`로 만든다(`core/engine/assistant.go:60-120`). 첫 턴에 카드를, 둘째 턴에 `answers`·`source_turn_id`를 옮기면 이 경로를 그대로 쓴다.
- 시작 오염은 이번 턴 request_id의 접두(`handover:`·`forward:`)로만 정한다(`core/engine/assistant.go:122-144`). 옮긴 두 턴에 request_id를 두지 않으면 오염 없이 시작한다. 이 경로는 바꾸지 않는다.
- 실행 없이 답을 가진 done 턴은 이미 있다. 원래 대화의 `새 대화 <id>로 옮겼습니다` 답 턴이 그렇다(`design_choice_chat.go:56`).
- 새 대화의 `last_design_turn_id`는 비어 있으므로 둘째 턴은 이어받을 직전 run이 없다. 그래서 첫 run은 새 packet으로 시작한다(§20.4 이어받기 조건, `design_delivery.go:282`).

## 2. 흐름

`finishDesignChoice`(`core/store/design_choice_chat.go`)의 같은 writer transaction 안에서 다음 순서로 처리한다. origin은 지금처럼 source에서 `source_turn_id`를 거슬러 올라가 찾은 첫 일반·answer 턴이다. 보통은 source 자신이다.

1. 지금처럼 새 대화를 만든다. 제목은 origin 글 첫 줄 60 rune이고 mode·folders는 원래 대화를 따르며 모델은 답 입력의 모델이다.
2. 첫 턴(옮긴 턴)을 넣는다: kind 일반, 글 = origin 글, `answer` = source의 답, `decision` = source의 결정 카드, `accepts_choices` = origin 값, delivery `done`, `answered_at` = 지금. run·request_id·notice는 두지 않는다. origin 첨부를 이 턴에 복사한다.
3. 둘째 턴(ready)을 넣는다: kind `answer`, `source_turn_id` = 첫 턴, 글·`answers`·`accepts_choices` = 원래 대화의 카드 답 턴 값, delivery `ready`. request_id는 두지 않는다. 카드 답 턴의 첨부를 이 턴에 복사한다.
4. 지금처럼 원래 대화의 카드 답 턴을 `새 대화 <id>로 옮겼습니다`·done으로 닫는다. 원래 대화의 턴과 첨부는 그대로 둔다.

- 어느 단계든 실패하면 transaction 전체를 되돌린다. 새 대화·턴·첨부가 남지 않고 카드는 미답으로 남는다(지금과 같음).
- request-id 재요청은 `designRequestTurn`이 먼저 기존 답 턴을 돌려주므로 `finishDesignChoice`에 닿지 않는다. 대화·턴·첨부가 중복되지 않는다(지금과 같음).
- 둘째 턴이 답한 카드는 첫 턴의 카드다. 첫 턴의 카드는 둘째 턴이 있으므로 미답 카드로 입력을 잠그지 않는다(`designChoicePending`, `design_choices.go:22`).
- 화면은 기존 그리기를 그대로 쓴다. 첫 턴은 사용자 글·첨부, 설계자 답, 답한 카드로 보이고 둘째 턴의 전달 상태는 답한 카드의 메타 줄에 보인다(§20.5 `:154`). 콘솔 코드는 바꾸지 않는다.

## 3. 모델 문맥·판정·오염

- 첫 run의 새 packet은 첫 턴을 `# Conversation`에 사용자 글·첨부 이름·설계자 답·결정 카드로 넣고, 둘째 턴 글을 `## Message`로 넣는다. 첫 턴 첨부 본문은 지금처럼 Attachments 예산으로 고른다. 답 본문은 Conversation 예산을 따르며, 넘치면 §20.11 자동 압축이 checkpoint로 접는다.
- 행동 판정의 사용자 요청은 둘째 턴이 answer 턴이므로 첫 턴의 카드와 둘째 턴의 `answers`로 만든다. 원래 대화와 같다.
- answer 턴이므로 `draft_action register`는 지금처럼 거부한다. 등록은 이후 사용자의 일반 입력으로만 요청한다.
- 둘째 턴에 request_id가 없으므로 첫 run은 오염 없이 시작한다(사람의 결정).

## 4. 설계자 계약

- `roles/designer/agent.md:122`와 `roles/designer/tools.md:21`의 `new-chat` 문장에 다음을 더한다. "The new chat starts with the person's message and attachments and this reply, copied as its first completed turn, then the person's card answer; write the reply carrying a `new-chat` card so the new chat can continue from it alone."
- DESIGN §12.6(`12-roles.md:151`)의 같은 문장도 그 자리에서 고친다.
- §20.5 문단은 두 턴 복사·연결·첨부·오염 없음을 현재 동작으로 다시 쓴다. "답 턴에 덧붙인 첨부는 원래 대화의 답 턴에 남는다"는 "원래 대화에도 남고 새 대화의 둘째 턴에 복사한다"로 바꾼다.

## 5. 제외

5-1. 원래 대화의 첫 입력·첨부(handover.md 등)나 그 밖의 이전 턴은 넘기지 않는다(사람의 결정).
5-2. 새 대화 제목은 지금처럼 origin 글 첫 줄 60 rune이다. "tell은 내가 할게…" 같은 제목이 나오는 문제는 고치지 않는다.
5-3. 설계자가 넘길 글을 따로 쓰는 reply 필드나 카드 칸은 만들지 않는다.
5-4. `forward_chat`·다른 프로젝트로 보내기의 형식과 오염 규칙은 바꾸지 않는다.
5-5. 새 대화 87처럼 이미 만들어진 대화를 고쳐 채우지 않는다.
5-6. 옮긴 첫 턴의 메타 줄(실행 없음)을 위한 별도 표시는 만들지 않는다. 기존 실행 없는 done 턴과 같이 그린다.

## 6. Task

1. **`carry-reply` — 새 대화에 원래 답과 카드 답을 옮긴다** (~110) — 이 설계 §0~§4, DESIGN §3, §12.6, §20.4, §20.5, REVIEW-PROTOCOL §8. 차이: 1-1, 1-2, 1-3, 1-4. 완료 조건 테스트:
   - `TestNewChatChoice`의 new-chat 행: 카드 답에 첨부 하나를 덧붙여 보낸다. 새 대화 턴은 둘이다.
     - 첫 턴: 일반 kind, done, 글 = origin 글, 답 = `어디서 할까요`, decision = 원래 카드, 첨부 = [`memo.txt`], request_id 빈 값.
     - 둘째 턴: kind `answer`, ready, `source_turn_id` = 첫 턴 id, 글·answers = 원래 카드 답 턴과 같음, 첨부 = 덧붙인 파일, request_id 빈 값.
     - 원래 대화는 카드 답 턴이 `새 대화 <id>로 옮겼습니다`·done이다.
     - 같은 request-id 재요청 뒤에도 대화 둘, 새 대화 턴 둘, 첨부 둘이다.
     - 기존 rollback 행(대화 하나, 카드 미답)과 stay 행은 그대로 통과한다.
   - `TestChatPacket`에 하위 테스트를 더한다: origin 글 `original task`, 설계자 답 `PLAN-BODY`와 new-chat 카드가 있는 대화에서 new-chat을 답하고 tick한다. 새 대화 run의 실제 provider 요청 글에 다음이 있다.
     - Conversation의 `사용자: original task`와 `비서: PLAN-BODY`
     - `## Message\n<카드 답 글>`
     - 그 run의 events에 `assistant_taint` note가 없다.
   - TESTS.md `NewChatChoice` 문장: "new-chat 선택은 원인 사용자 글·첨부와 카드가 붙은 설계자 답·카드를 새 대화의 완료 턴으로, 카드 답·첨부를 그 카드에 대한 ready 답 턴으로 범위와 함께 옮기고 원래 답 턴에 안내하며 재요청은 중복 생성하지 않는다."
   - TESTS.md `ChatPacket` 문장에 "new-chat으로 옮긴 대화의 첫 packet은 옮긴 사용자 글·설계자 답을 Conversation에, 카드 답을 Message에 담고 오염 없이 시작한다"를 더한다.

   checks: `["go","test","./core/store","-run","TestNewChatChoice","-count=1"]`, `["go","test","./core/engine","-run","TestChatPacket","-count=1"]`. 변경 허용 경로: `core/store/design_choice_chat.go`, `core/store/design_choice_chat_test.go`, `core/engine/contract_chat_packet_test.go`, `docs/core/design/20-design-chat.md`, `docs/core/design/12-roles.md`, `docs/core/TESTS.md`, `roles/designer/agent.md`, `roles/designer/tools.md`. touches: `core/store/design_choice_chat.go`, `docs/core/design/20-design-chat.md`, `docs/core/design/12-roles.md`, `docs/core/TESTS.md`, `roles/designer/agent.md`, `roles/designer/tools.md`. deps: 없음.

   brief — why: `new-chat`이 사용자 글만 옮겨서, 설계자가 정리한 할 일이 새 대화에 닿지 않는다. what: 새 대화가 원래 사용자 글·설계자 답·카드를 완료 턴으로, 카드 답을 ready 턴으로 받아 첫 packet의 Conversation에서 답 전문을 읽고 오염 없이 시작한다. how: `finishDesignChoice`의 기존 transaction 안에서 origin·source·카드 답 턴의 값과 첨부를 두 턴으로 복사하고, 기존 Conversation 조립과 answer 턴 판정 경로를 그대로 쓴다.
