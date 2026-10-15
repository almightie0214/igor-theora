# 설계자 턴을 이어 받고 대화로 등록한다 (design-chat-flow)

설계자는 직전 설계자 턴의 대화와 조사를 이어 받아 답하고, 등록·삭제 요청에는 다시 조사하지 않는다. 등록은 리뷰 요청 뒤 PASS한 판본을 엔진이 등록하며, 삭제만 정확한 확인 문구로 초안을 비운다.

등록 경로는 [register-review §§3·6.2·7.1·8](register-review.md#31-등록-요청)이 대체하는 정본이다. 아래 원래 요청·관측·Task는 착륙 이력이며 등록 확인 문구의 근거가 아니다.

이 파일이 이 Goal의 설계 정본이다. 설계 채팅 #1(2026-10-13) 초안 r3/r4를 두 Goal로 나눈 뒤쪽이다. 화면·정지·읽는 위치·컨텍스트 표시는 Goal `design-chat-controls`가 맡는다.

## 0. 결과

**요청과 결정 (사용자, 2026-10-13).**
- 설계 채팅 #1: 등록과 삭제는 설계자와의 대화로 한다. 삭제는 초안만 지우고 대화·첨부는 남긴다. 등록 버튼은 필요 없다. 확인 문구는 설계자 제안대로 `등록 <goal-id> r<revision>` / `초안삭제 r<revision>`이고, 모호한 요청은 설계자가 되묻는다 ("모호하면 물어보겠지 뭐. 지금 이대로 진행하면 될것같은데").
- 운영 세션: 설계 턴이 생각보다 오래 걸린다. 원인 둘 — 턴마다 직전 턴에 읽은 파일을 처음부터 다시 읽는 것, "골 등록하자"에도 자기 검토(`sketch-review`)와 재조사를 도는 것 — 을 같은 초안에 넣고 Goal을 둘로 나눈다.

**관측할 결과.**
- 직전 턴이 끝난 대화에서 다음 턴의 run은 직전 run의 대화(마지막 본 요청 + 응답 + 짝이 맞는 tool 결과) 뒤에 이번 턴 메시지 하나를 붙여 시작한다. 같은 CacheKey(`design-chat:<chat>`)라 provider 캐시가 이어진다. 설계자는 그 사이 main에서 바뀌지 않은 파일을 다시 읽지 않아도 된다. 이번 턴 메시지(사용자 원문·첨부·base 변경·현재 초안)는 compaction에서 지워지지 않는다.
- "등록하자"·"지워줘" 같은 요청에 설계자는 다시 조사하거나 `sketch-review`를 부르지 않는다. 등록에는 리뷰 요청·PASS 뒤 등록을 안내하며 확인 문구는 없다. 삭제는 대상 id·revision·효과와 정확한 확인 문구를 답한다.
- 등록 제안은 답과 함께 리뷰 턴을 만든다. 지적 반영 턴은 리뷰어를 건너뛰어 직전 설계자 대화를 이어받고, 새 판본으로 리뷰를 요청한다. PASS 뒤 엔진이 등록한다. 삭제 확인 문구는 서버가 설계자 run 없이 초안만 지운다. 등록 버튼·확인 dialog는 없다.

**확인 방법.**
1. 테스트: 7절 각 Task의 완료 조건 테스트.
2. 착륙 뒤 운영 확인: 다음 설계 대화에서 둘째 턴 이후 run의 첫 본 요청(compaction 요청 제외) Items 수가 1보다 크고, `continued_from` note가 직전 턴의 run id다. 첫 본 응답의 `CachedInput`을 직전 run 마지막 요청의 `Input`과 나란히 기록한다(첫 요청 전 compaction이 없었던 경우)(캐시 적중은 provider 쪽이라 보장이 아니라 관측이다). "등록하자" 턴은 `skill` 호출 없이 리뷰를 요청하고, reviewer PASS 뒤 Goal이 등록된다 (register-review의 운영 확인으로 대체).

## 1. 부족한 것

1-1. **턴마다 새 대화.** `runDesigner`는 매 턴 `designPacket`으로 새 packet을 만들고 `agent.Run`에 Prior 없이 넘긴다(`core/engine/designer.go:118–121`). packet은 이전 턴의 사용자 메시지와 답 텍스트만 담고 그 턴의 tool 호출·결과는 담지 않는다(`core/engine/designer_packet.go:21–45`). 관측(`core.sqlite3`, 설계 채팅 #1): run 4303(turn 11)은 61번의 tool 호출 뒤 저장했다. 이어진 run 4307(turn 12, "골 등록하자")은 14:44:59–14:46:48 사이에 `core/engine/designer.go`, `cmd/theora/console_design.go`, `core/store/design_chats.go`, `docs/core/design/07-agent.md`, `core/agent/loop.go` 등 4303이 이미 읽은 파일을 다시 읽었다. turn 12는 13분(14:44:54–14:58:02) 걸렸다.

1-2. **등록 요청에 자기 검토.** 계약이 `sketch-review`를 "especially around review, registration"에 부르라 하고(`roles/designer/agent.md:63`), 등록 요청을 "a reason to check the draft"로 정한다(`roles/designer/agent.md:73`). run 4307은 첫 응답 직후 `sketch-review`를 불렀다(14:45:03).

1-3. **대화 확인 등록·초안 삭제가 없다.** 서버에 revision lock·공통 Goal 등록·완료 처리가 있지만 입력 확인을 처리하는 경로는 없다(`cmd/theora/console_design.go:266–329,129–174`). store는 저장·등록 메서드를 제공하지만 초안만 삭제하는 메서드는 없다(`core/store/design_chats.go:170–218`). designer reply는 text만 받는다(`core/agent/designer.go:18–47`). DESIGN도 등록을 사용자 버튼으로 한정한다(`docs/core/design/12-roles.md:11`). 등록 버튼 배선(`cmd/theora/console/design.js:95–96`)과 dialog(`cmd/theora/console/design.js:294–321`)가 있다.

1-4. **이어 가는 대화의 compaction 보호가 없다.** compaction은 첫 본 요청 전에도 돈다(`core/agent/loop.go:83–94`). 보호 대상은 `items[0]`과 종류별 최근 `# Round n`·`# Restart`·`# Operator answer`·`# Direction check` 메시지뿐이다(`core/agent/compaction.go:152–190`, DESIGN §17.4). 이어받기 메시지를 붙이면 이번 사용자 요청이 요약 대상이 될 수 있다. 보호 입력이 low-water를 넘으면 compaction이 실패한다(`core/agent/compaction.go:49–57`).

1-5. **G-137과의 경계.** G-137 `design-progress`가 턴과 run의 시작 때 연결(`SetDesignTurnRun`)을 맡는다(`docs/design/design-progress.md:39–44`). 이어받기는 직전 턴의 run id로 events를 읽으므로 그 연결 뒤에 시작한다.

**재사용할 기존 동작.**
- `conversationFromEvents`(`core/engine/conversation_events.go:21–56`)는 stage를 가리지 않고 마지막 본 `model_request` Items + 응답 Items + `call_id`로 짝지은 tool 결과를 만들며, compaction(delta) 요청·응답과 결과 없는 호출은 뺀다. review-continue가 같은 함수로 끊긴 review를 잇는다(`core/engine/restart_runs.go:316`).
- `agent.Run`은 `Prior`가 있으면 그 Items로 시작하고 `RoundMessage`를 user message로 붙인다(`core/agent/loop.go:55–62`). `Continued`면 첫 응답의 비캐시 입력을 토큰 예산에서 뺀다(`core/agent/loop.go:219`). target이 바뀐 응답도 같다.
- `continuationNote`(`core/engine/stages.go:224`)가 `continued_from` note를 남긴다.
- `Git.ChangedFiles(base, head)`(`core/engine/types.go:83`, `core/gitops/changes.go:111`)는 전체 목록 또는 오류를 돌려준다.
- `loop.message`는 text만 붙인다(`core/agent/loop.go:328`). 이미지는 처음 packet에만 실린다.
- 턴의 `context_window`에는 engine이 넘긴 창 값(지금은 최초 spec의 창, `core/engine/designer.go:122`)이 저장된다(`core/store/design_chats.go:163`). 이 값은 표시용이며 이어받기 판정에 쓰지 않는다(3.1-5).

## 2. 소유권과 정본

이어받기 판정과 메시지는 engine(`core/engine/designer_continue.go`), `# Turn` 보호는 agent compaction, 삭제 확인 소비는 store와 cmd/theora가 맡는다. 등록 제안 전환·리뷰·PASS 뒤 등록·답과 다음 턴의 원자성은 [register-review §2](register-review.md#2-소유권과-정본)의 소유권을 따른다. agent는 등록을 실행하지 않고 답에 리뷰 요청을 남긴다. 기존 Goal 등록·runs.result·events·SQLite 쓰기 lock·wake/SSE를 재사용한다.

designer-chat §3-3(packet)·§3-5·§4·§5-4와 DESIGN §5·§7.3·§12·§17.4·§17.11-5의 해당 항목은 이 Goal을 가리키게 한다. outcome-first §2–3의 초안 승인 게이트는 유지한다.

`design-chat-controls`와 같은 파일(`core/engine/designer.go`, `cmd/theora/console_design.go`, `cmd/theora/console/design.js`, `core/store/design_chats.go`)을 고친다. 기능 의존은 없고 엔진의 touches 직렬화와 main head base로 순서대로 들어간다. 등록 UI는 이 Goal이 소유한다. `design-chat-controls`는 등록 배선이 있으면 배치만 옮기고, 이 Goal이 먼저 지웠으면 다시 만들지 않는다. 새 HTTP 처리는 이 Goal의 파일 `cmd/theora/console_design_decisions.go`에 둔다.

## 3. 직전 턴을 이어 받는다

### 3.1 이어 가는 조건

이번 턴 T의 직전 턴 P는 실제 claim 때 확정한 `previous_turn_id` chain을 따라 찾는다. 생성 id는 실행 순서가 아니다. chain에서 kind가 review가 아니며 error가 `설계자가 답하지 못했습니다`로 시작하지 않는 마지막 실행 턴을 쓴다 ([chat-experience §4](chat-experience.md#4-저장-상태큐입력-api)). 실행하지 않은 queued/cancelled 행과 그 첨부는 fresh packet·이어받기 모두에서 제외한다. fresh packet은 chain의 실행 순서와 이번 입력의 첨부만 사용하고, 첨부 예산도 생성 id가 아니라 그 순서의 최신 턴부터 배분한다. revise의 독립 리뷰 결과는 직접 `source_turn_id`로 연결된 실행 review만 포함하며 그 run 대화는 이어받지 않는다. 다음을 모두 만족하면 이어 가고, 하나라도 아니면 지금처럼 새 packet으로 시작하며 WARN 한 줄(`design turn starts fresh`, chat·turn·prior run·reason)을 남긴다. reset하지 않는다.

1. P가 있고 `P.RunID > 0`이다. run 없는 확인 턴(5.2)은 실제 실행 chain과 마지막 designer 포인터를 바꾸지 않는다.
2. 실패 턴은 건너뛰고 마지막 정상 턴 P에서 이어 간다. P와 T 사이의 non-review 실패 턴은 `missed`로 모아 3.3 메시지에 표시한다. 실패 원인이 대화 자체일 수 있으므로 실패 턴의 run 대화는 쓰지 않는다. P가 없으면 새 packet이다. 답이 있거나, 한도 문구·정지 문구로 끝난 턴은 계속 P가 될 수 있다(그 run이 읽은 것은 유효하다).
3. P run의 events로 `conversationFromEvents`가 대화를 돌려준다(found).
4. provider 일치 조건은 삭제한다. provider·모델·계정이 바뀌어도 이어 가며, reasoning은 요청마다 대상 provider의 것만 남기는 keep 규칙을 따른다([designer-parallel §2.2](designer-parallel.md#22-reasoning은-대상-provider가-만든-것만-남긴다-keep)). `PriorTarget`은 P run의 마지막 본 응답(compaction delta 응답 제외) target 그대로다.
5. 복원한 대화에 3.3의 이어받기 메시지를 붙인 Items가 이번 spec의 `ContextTokens`에 들어간다. 판정은 기존 compaction 규칙의 두 단계다: (a) compaction 필요 여부와 상관없이 보호 입력 — `items[0]`·최신 `# Turn`·최신 완결 group·결과 없는 호출 group — 의 합이 low-water 안이다(`compactionFits`, `core/agent/compaction.go:49–57,83–85`). 지금 high-water 아래여도 tool 결과가 쌓이면 compaction이 돌고, 그때 보호 입력이 넘으면 반드시 실패하기 때문이다. (b) 지금 high-water 이상이면(`needsCompaction`과 같은 기준) `planCompaction`도 성공한다. agent는 이 판정을 `ContinuationFits(items, window) bool` 하나로 노출하고 engine은 요청 전에 부른다. 안 들어가면 새 packet이다. 새 packet은 창에 맞춰 첨부량을 다시 정한다(`core/engine/designer_packet.go:63–77`). 창 크기 비교나 턴에 저장된 `context_window`로 판정하지 않는다.
6. T의 이미지는 `designIncluded`가 고른 text가 아닌 첨부를 이어받기 메시지와 같은 user item의 `Images`(`RoundImages`)로 붙인다. 복원한 대화 items의 이미지와 이번 턴에 넣을 이미지의 합이 20개·15 MiB를 넘으면 새 packet으로 시작하고 WARN reason은 `images over request limit`이다. 새 packet은 기존처럼 오래된 이미지부터 뺀다. 이미지는 `inputChars`에 세지 않으므로 이 상한 판정은 조건 5와 별도로 한다.
7. base가 바뀌었는지는 `P.BaseCommit`과 이번 base를 비교해 정한다. P.BaseCommit이 비었으면 새 packet이다.

### 3.2 이어 가는 run의 spec

`Prior` = 복원한 대화, `PriorTarget` = P run의 마지막 응답 target(`lastResponseTarget`, 예산 판정용 — review-continue와 같다), `Continued` = true, `RoundMessage` = 3.3의 이어받기 메시지. CacheKey(`design-chat:<chat>`)·instructions·tools는 지금과 같다. 한도는 턴 상한(`designTurnTokens`·`designTurnDuration`) 그대로다. 턴마다 새 답이므로 이전 턴 사용량을 빼지 않는다. 대화의 200,000자 생략 규칙(`designConversation`)은 새 packet에만 쓰고, 이어 가는 대화의 크기는 기존 compaction이 다룬다(3.4의 보호 포함). run 시작 뒤 `continuationNote(P.RunID)`를 남긴다.

### 3.3 이어받기 메시지

첫 줄 제목은 `# Turn`이다(3.4가 이 제목으로 보호한다). 순서와 문구를 고정한다.

- `# Turn` — `지금: <RFC3339>`.
- `## Base` — P run의 BaseCommit과 이번 base가 같으면 `main 그대로 (<12자>)`. 다르면 `main <old 12자>..<new 12자>`와 `main이 바뀌었다. 직전 턴까지 읽은 파일은 지금과 다를 수 있으니, 초안에 인용하기 전에 다시 읽는다.` 한 줄이다. 바뀐 파일 목록은 보내지 않는다. 설계자가 초안 저장 전에 인용 파일을 다시 읽는다([designer-base-check](designer-base-check.md)).
- `## Draft` — 지금 packet의 `# Draft`와 같은 내용(revision과 카드 원문, 없으면 `아직 없음`). 매 턴 보낸다. 직전 대화의 `save_draft` 인자는 compaction이나 결과 없는 호출 제거로 사라질 수 있어(`core/engine/conversation_events.go:21–56`, `core/agent/compaction_run.go:99–111`) 대화 안의 초안을 근거로 삼지 않는다.
- `## Goals` — `designGoals` 그대로.
- `## 답하지 못한 메시지` — `missed`가 있을 때만 `## Message` 앞에 넣는다. predecessor chain의 실행 순으로 `- <턴 created_at RFC3339>: <text>`를 쓰고, 첨부가 있으면 그 줄 끝에 `(첨부 <n>개는 다시 보내지 않았다)`를 붙인다. 실패 턴의 첨부는 다시 보내지 않는다.
- `## Message` — T의 메시지 원문. T의 text 첨부는 지금 packet과 같은 형식과 상한(`designIncluded`)으로 붙인다. 선택된 이미지 첨부는 이 메시지와 같은 user item의 `Images`로 보낸다.
- `## Finish` — `designFinish` 본문 그대로.

### 3.4 compaction 보호

`compactionInstruction`에 `# Turn` 제목을 더한다. 기존 규칙대로 가장 최근 `# Turn` 메시지 하나만 보호되고 이전 턴의 `# Turn`은 요약 대상이다. DESIGN §17.4 보호 목록에 `# Turn`을 더한다. 다른 역할은 이 제목을 쓰지 않으므로 동작이 바뀌지 않는다.

**화면의 대화는 compaction과 무관하다 (사용자 결정, 2026-10-14).** compaction은 모델에 보내는 요청 Items만 줄인다. 사용자와 같이 보는 채팅창은 store의 `design_turns`(사용자 메시지·답·시각·error)와 `design_attachments`에서 그린다. compaction은 이 둘을 읽거나 쓰지 않고, 이어받기도 기존 표시 내용을 바꾸지 않는다(이번 턴의 답 저장 등 지금의 쓰기만 그대로다). 이어 가는 턴이 compaction을 겪어도 화면의 이전 턴·답·첨부는 그대로다. 새 packet으로 돌아가는 경우(3.1)에도 대화 원문은 store에서 다시 읽는다.

## 4. 등록·삭제 요청에는 바로 제안한다

`roles/designer/agent.md`를 고친다.
- `sketch-review`는 사용자가 점검을 요청했거나 이번 턴에 초안을 크게 고친 뒤에만 부른다. 등록·삭제 요청은 부를 이유가 아니다(`:63`의 "registration"을 뺀다).
- 등록·삭제 요청을 받으면 파일을 다시 읽거나 초안을 고치지 않고 바로 답한다. 등록은 `draft_action` register로 리뷰를 요청하고 PASS 뒤 엔진 등록을 안내한다. 확인 문구는 안내하지 않는다. 삭제는 대상 id·title·revision·효과(초안만 비움)와 정확한 확인 문구를 적는다. 리뷰 지적 메시지는 [register-review §7.1](register-review.md#71-설계자-rolesdesigneragentmd)을 따른다.
- 요청이 모호하면(어느 초안인지, 등록인지 삭제인지) 되묻는다.

## 5. 대화로 초안을 처리한다

### 5.1 제안

`reply(text, draft_action?)`의 선택 객체는 `{action:"register"|"delete", revision:<양수 정수>, goal:<초안 id>}`다. agent는 타입·enum·revision·goal을 검증하며 오류는 tool_error로 돌려주고 계속한다. 검증된 객체는 `MaestroResult.DraftAction`에 남기며 다른 역할 결과는 그대로다. engine은 실제 초안 revision·id와 대조한다. 불일치면 제안을 남기지 않고 명시 오류 답으로 끝낸다. 일치한 register에는 `r<n> 설계 리뷰를 시작합니다. PASS하면 바로 등록하고, 지적이 있으면 설계자가 고친 뒤 다시 리뷰합니다.`를 붙이고 답과 review 턴을 한 transaction으로 저장한다. 가장 최근 리뷰 결과가 같은 revision의 changes_requested이면 제안을 지우고 정해진 재리뷰 거부 안내로 멈춘다 ([register-review §3.1](register-review.md#31-등록-요청)). delete만 대상 제목/id/revision·효과·정확한 확인 문구를 붙인다. 제안 자체로 초안·Goal을 바꾸지 않으며 등록은 리뷰 PASS 뒤에만 한다.

기존 runs.result에 답과 제안을 선기록한다. register는 곧바로 최신 review 턴이 생겨 확인 대상이 아니다. delete는 자격 있는 `draft_action`을 노출한다. 계약은 리뷰 요청·PASS·등록 성공, 삭제 제안·사용자 확인·실행 결과를 구별하며 성공 전 등록/삭제했다고 말하지 못하게 한다. 모호한 요청은 대상과 의도를 다시 묻는다.

**제안 자격.** 제안은 턴에 답이 저장되었고(`answer` 있음) error가 비었으며 `turn.run_id`의 run 결과에 있을 때만 노출·소비한다. 정지·실패·답 저장 경합에서 진 턴은 run 결과에 제안이 있어도 노출하지 않고 확인은 409다. 엔진은 결과를 턴 답보다 먼저 run에 저장하므로(`core/engine/designer.go:124–144`, `core/engine/attempt.go:289–290`) run 결과만으로 판정하지 않는다.

### 5.2 실행과 경쟁

등록은 [register-review §§3·5·6](register-review.md#3-흐름)과 입력 경합의 정본 [chat-experience §6.2](chat-experience.md#62-독립-리뷰와-goal-등록)를 따른다. review/revise는 직접 source_turn_id를 기록하고, 리뷰 packet에는 source의 실제 실행 chain의 사용자 입력·결정 답만 포함한다. queued 입력이 남아 있어도 이전 제안/PASS를 등록하지 않고 designer로 돌리며 reviewer 판단에 새 지시를 주입하지 않는다. PASS 선기록 뒤 writer transaction이 stop·판본·결정·미처리 입력을 재검사해 registering_turn_id를 얻고 transaction 밖에서 등록 본체를 호출한다. 잠금 이후 send/queue/steer/choice/stop은 등록 진행 오류로 거부하며 registering_revision은 재사용하지 않는다. 결과와 잠금 해제는 함께 저장하고, 옛 정지/입력 이력에 대한 등록 결과 우선 처리는 유지한다. 지적이면 revise 턴으로 이어지고 같은 판본 재리뷰는 거부한다. 재시작은 전환 전 register 제안을 무효화하고, 저장된 PASS의 등록 결과를 내용 전체로 대조하되 출처 불명인 행은 등록하지 않고 자동 중복 등록도 하지 않는다.

삭제 확인 판정은 일반 턴 추가와 모델 검증보다 먼저 한다. 최신 턴에 자격 있는 delete 제안이 있고 현재 draft revision/id가 같으며 입력이 `초안삭제 r<revision>`와 정확히 같을 때만 실행한다. 앞뒤 공백 제거 외 추정은 없다. 확인 첨부는 400, 제안 없음·낡음·pending은 409·무변경이다. `BeginDesignDecision`은 쓰기 transaction에서 검사하고 초안만 비워 revision을 1 올리고 완료 확인 턴을 남긴다. 대화·기존 턴·첨부·title은 유지하며 이중 소비는 막는다. 옛 콘솔의 표식·처리중 답 정리는 [register-review §8](register-review.md#8-자기-변경과-전환)을 따른다.

### 5.3 배포 순서

Task마다 main이 동작해야 한다. 그래서 확인 소비(store `draft-decisions` → HTTP `chat-decisions`)를 먼저 넣는다. 이 단계에서는 제안을 만드는 쪽이 없으므로 기존 등록 버튼이 그대로 동작하고 확인 경로는 제안이 없어 409다. 그다음 `draft-proposals`가 agent·engine 제안, 계약의 확인 문구 안내, 등록 버튼·dialog 제거, `/design/register`의 revision만 보낸 요청 409를 한 번에 넣는다. 등록 본체는 공유 함수 하나다. 등록된 대화는 계속 읽기 전용이다.

## 6. 하지 않는 것

1. 턴 사이에 tool 결과를 따로 요약·캐시하는 새 저장소, 다른 provider로의 대화 변환. 3.1의 조건(작은 창은 3.1-5의 실제 입력 판정)을 통과하지 못하면 새 packet이다.
2. `save_draft`의 부분 수정 tool, Task spec을 설계 Task 단락에서 엔진이 채우는 것. 관측: run 4307은 오타 세 곳만 고친 r4를 다시 전체 저장하는 데 5분 걸렸다(r3 14:52:40 → r4 14:57:51, 32,500자). 출력 크기를 줄이는 후보로 따로 설계한다.
3. compaction 알고리즘·첨부 상한 변경. 3.4의 보호 제목 하나만 더한다.
4. 화면·정지·읽는 위치·컨텍스트 표시 — `design-chat-controls`.
5. 모델의 등록 실행 tool, 모호한 승인 추정, 삭제 확인 생략, 종료 뒤 자동 재등록. 분명한 등록 요청·리뷰 PASS 뒤 엔진 등록과 재시작 대조는 register-review가 맡는다.
6. 대화·첨부·등록 Goal 삭제.

## 7. Task

크기는 예상 변경량이지 측정값이 아니다. 각 Task는 해당 경계만 고치며 의존 작업을 재구현하지 않는다. 테스트 결과는 실제 수행한 것으로만 기록한다.

1. **`register-ask` — 등록 요청에 다시 조사하지 않는다** (약 30줄) — §4. 부족한 것: 1-2. 완료 조건 테스트: `TestRoleContractsLengthAndContent`의 designer 항목이 `sketch-review`를 등록 요청에 부르지 않는 문장과, 등록·삭제 요청에 다시 읽지 않고 대상·revision·효과로 답하며 등록 버튼을 안내하는 문장을 단언하고 4,000–16,000자 안에서 통과한다. 변경 허용 경로: `roles/designer/agent.md`, `core/agent/packet_test.go`. touches: `roles/designer/agent.md`. deps: 없음.

brief — 왜: "골 등록하자"에 자기 검토와 재조사가 돌아 13분이 걸렸다. 무엇을: 등록·삭제 요청에는 저장된 초안으로 바로 답한다. 어떻게: 계약의 두 문장(`:63`, `:73`)만 고친다.

2. **`turn-continue` — 직전 턴의 대화를 이어 받는다** (약 290줄) — §3. 부족한 것: 1-1, 1-4, 1-5. 완료 조건 테스트: `TestDesignerContinuesTurn`(scripted 두 턴, compaction 없음: 둘째 run 첫 요청 Items가 첫 run 마지막 본 요청 Items로 시작하고 끝 user message가 `# Turn`으로 시작하는 3.3 메시지이며 현재 초안 원문을 담음, CacheKey 같음, `continued_from` note가 첫 run id, 첫 응답의 비캐시 입력이 예산에 들지 않음), `TestDesignerContinueFresh`(P 없음·RunID 0·`설계자가 답하지 못했습니다` 오류·events 복원 실패·마지막 본 응답 provider 다름·T에 이미지·같은 창에서 큰 초안/첨부로 `ContinuationFits` 거짓 → 새 packet과 WARN이며 요청 전에 판정(compaction 실패 없음), 한도·정지 문구로 끝난 P는 이어 감, 본 응답 A 뒤 delta 응답 B로 끝난 P는 A 선택이면 이어 가고 B 선택이면 새 packet), `TestDesignerContinueBase`(base 같음 → `main 그대로`, 다름 → `main <old>..<new>`와 새 한 줄 문구, 바뀐 파일 이름 없음, 그 턴 동안 `ChangedFiles` 호출 0), `TestDesignerContinueDraft`(저장 commit 뒤 tool 결과 기록 전에 정지한 P 다음 턴도 현재 초안 원문을 받음, 초안 없음 → `아직 없음`), `TestContinuationFits`(high-water 미만·보호 입력 low-water 안 → 참, high-water 미만이지만 보호 입력 초과 → 거짓이고 같은 Items에 tool 결과를 더해 high-water에 닿으면 `planCompaction`이 실패함을 함께 확인, high-water 이상·planner 성공 → 참, high-water 이상·planner 실패 → 거짓), `TestCompactionProtectsTurn`(첫 요청 전 강제 compaction과 턴 도중 compaction 모두에서 최신 `# Turn` 메시지가 원문 그대로 남고 이전 `# Turn`은 제거 대상), `TestDesignerCompactionKeepsChat`(이어 가는 턴에서 compaction이 실제로 일어났음을 events로 확인하고, `DesignChat`이 돌려주는 이전 턴의 목록·순서·사용자 메시지·답·시각·error·첨부 메타데이터와 `DesignAttachments`의 첨부 바이트가 compaction 전과 같음). 변경 허용 경로: `core/engine/designer.go`, `core/engine/designer_continue.go`, `core/engine/designer_continue_test.go`, `core/engine/designer_packet.go`, `core/agent/compaction.go`, `core/agent/compaction_test.go`, `docs/core/design/17-04-compaction.md`, `docs/design/designer-chat.md`. touches: `core/engine/designer.go`, `core/engine/designer_continue.go`, `core/engine/designer_packet.go`, `core/agent/compaction.go`, `docs/core/design/17-04-compaction.md`, `docs/design/designer-chat.md`. deps: `design-progress/design-progress`.

brief — 왜: 턴마다 직전 턴이 읽은 파일을 다시 읽어 짧은 메시지에도 수 분이 걸린다. 무엇을: 직전 run의 대화에 이번 턴 메시지만 붙여 이어 가고 그 메시지는 compaction에서 지키며, 조건이 안 맞으면 지금 packet으로 시작한다. 어떻게: review-continue가 쓰는 `conversationFromEvents`·`lastResponseTarget`·`continuationNote`와 agent의 Prior·Continued를 그대로 쓰고 compaction 보호 제목 하나를 더한다.

3. **`draft-decisions` — 초안 확인을 한 번만 처리한다** (약 280줄) — §2, §5.1의 제안 자격, §5.2. 부족한 것: 1-3. 완료 조건 테스트: `TestDesignDecisionOnce`(최신 제안과 일치한 확인 하나만 소비, 동시 두 번째 확인과 낡은/없는 제안은 턴·revision 무변경), `TestDesignDecisionEligible`(run 결과에 제안이 있어도 턴에 답이 없거나 error가 있거나 다른 run id면 소비 거부·무변경), `TestDesignDecisionDelete`(draft만 비고 revision +1, 재open 후 대화·턴·첨부 바이트·title 유지), `TestDesignDecisionRegisterLock`(확인 턴과 등록 lock이 한 transaction, 반환 card가 확인 revision과 동일, pending/등록 중/등록됨 거부), `TestDesignDecisionFinish`(성공/실패 결과와 남은 표식·처리중 답의 마감을 영속 저장, 중간 종료·재open 후 자동 재실행 없음). 변경 허용 경로: `core/store/design_decisions.go`, `core/store/design_decisions_test.go`, `core/store/design_chats.go`, `core/store/design_chats_test.go`, `docs/core/design/05-storage.md`. touches: `core/store/design_decisions.go`, `core/store/design_chats.go`, `docs/core/design/05-storage.md`. deps: `design-progress/design-progress`.

brief — 왜: 낡은 초안·중복 확인·정지한 턴의 제안을 실행하면 안 된다. 무엇을: 자격 있는 확인의 일회성 소비·초안만 삭제·등록 revision lock·결과 저장. 어떻게: 기존 runs.result와 SQLite 쓰기 lock·등록 표식을 재사용하고 schema는 늘리지 않는다.

4. **`chat-decisions` — 대화 확인으로 초안을 처리한다** (약 270줄) — §2, §5.2, §5.3의 첫 단계. 부족한 것: 1-3. 완료 조건 테스트: `TestConsoleDesignDecision`(run 결과에 제안을 직접 넣은 턴에서 정확한 확인은 designer run·모델 조회 없이 처리 턴과 영속 삭제/Goal 등록, 일반 문장은 대화, 확인 첨부/다른 id/옛 revision/없는 제안/정지·실패 턴의 제안은 무변경 거부), `TestConsoleDesignDecisionLocks`(등록 본체를 채널로 붙잡은 동안 중복 확인/send/save/delete 거부, Goal design·Task가 확인 card와 동일), `TestConsoleDesignDecisionErrors`(중복 id/spec 오류/issue warning/연결 중단/남은 표식의 답과 lock을 재open 확인, 자동 재실행 없음), `TestConsoleDesignAPI`(자격 있는 턴만 draft_action 노출, 제안 무부작용, 기존 등록 버튼 경로 동작 유지). 변경 허용 경로: `cmd/theora/console_design.go`, `cmd/theora/console_design_decisions.go`, `cmd/theora/console_design_decisions_test.go`, `cmd/theora/console_design_test.go`, `docs/core/design/17-11-console.md`. touches: `cmd/theora/console_design.go`, `cmd/theora/console_design_decisions.go`, `docs/core/design/17-11-console.md`. deps: `draft-decisions`.

brief — 왜: 제안을 만들기 전에 확인을 안전하게 소비하는 경로가 있어야 한다. 무엇을: 확인 답과 영속 Goal/초안 상태를 맞춘다. 어떻게: store 결정·공통 Goal 등록·기존 집합/표식/오류 처리를 공유하고 등록 버튼은 아직 그대로 둔다.

5. **`draft-proposals` — 초안 동작을 답에 제안하고 버튼을 없앤다** (약 290줄) — §2, §4, §5.1, §5.3의 둘째 단계. 부족한 것: 1-3. 완료 조건 테스트: `TestDesignerDraftAction`(선택 객체가 종료 결과에 남고 없는 reply는 기존과 동일, 잘못된 enum/타입/revision/goal은 tool_error 후 계속), `TestDesignReplyProposal`(현재 draft와 맞는 제안만 run result·답에 남고 대상/효과/문구 포함, 불일치 오류, 제안만으로 Goal·draft 무변경, 제안 답 뒤 확인 문구 입력이 실제로 등록됨), `TestRoleContractsLengthAndContent`(제안과 사용자 확인 구별, 확인 문구 안내, 모호하면 되묻기·초안 게이트·읽기/쓰기 제한 유지, `register-ask`의 재조사 금지 문장 유지), `TestConsoleDesignRegister`(revision만 보낸 `/design/register` 409), `TestConsoleDesignNoRegisterButton`(정적 자원에 등록 버튼·dialog 배선이 없음). 변경 허용 경로: `core/agent/designer.go`, `core/agent/maestro.go`, `core/agent/designer_test.go`, `core/agent/packet_test.go`, `core/engine/designer.go`, `core/engine/designer_proposals_test.go`, `cmd/theora/console_design.go`, `cmd/theora/console_design_test.go`, `cmd/theora/console/design.js`, `roles/designer/agent.md`, `docs/core/design/07-agent.md`, `docs/core/design/12-roles.md`, `docs/design/designer-chat.md`. touches: `core/agent/designer.go`, `core/agent/maestro.go`, `core/engine/designer.go`, `cmd/theora/console_design.go`, `cmd/theora/console/design.js`, `roles/designer/agent.md`, `docs/core/design/07-agent.md`, `docs/core/design/12-roles.md`, `docs/design/designer-chat.md`. deps: `chat-decisions`, `register-ask`, `turn-continue`.

brief — 왜: 자연어 답만으로 실행 권한을 만들면 안 되고, 확인 경로가 준비된 뒤에야 버튼을 없앨 수 있다. 무엇을: 답에 검증된 제안만 남기고 계약을 확인 문구 안내로 바꾸며 등록 버튼·dialog를 없앤다. 어떻게: 기존 reply·MaestroResult 선택 필드를 쓰고 실행은 `chat-decisions`의 사용자 확인 경로에 남긴다.
