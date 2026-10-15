# 설계 채팅 등록을 리뷰 통과 뒤 등록으로 한다 (register-review)

설계 채팅에서 사용자가 등록을 요청하면 리뷰어가 저장된 초안을 독립 리뷰하고, 지적이 있으면 설계자가 고쳐 다시 리뷰받으며, PASS한 판본만 엔진이 바로 Goal로 등록한다.

이 파일이 이 Goal의 설계 정본이다. 설계 채팅의 등록 절차([design-chat-flow §§4–5](design-chat-flow.md#4-등록삭제-요청에는-바로-제안한다))의 등록 부분을 대체한다. 초안 삭제의 확인 문구 절차는 그대로다.

## 0. 결과

**요청과 결정 (사용자, 2026-10-14).**
- 운영 세션: "초안 설계 하고, goal 등록해달라는 말을 들으면 그 때 리뷰어에게 리뷰받고 pass하고 등록까지 가져가는 수순이 맞아. 따로 리뷰해줘 라고 하지 않아도, 그렇게 해야돼. 필요하면 설계리뷰어를 별도로 놔도 좋아." 계기: 설계 채팅 #2의 `chat-compose`가 독립 리뷰 없이 확인 문구만으로 등록되었다.
- 설계 채팅 #3 (turn 17·19): 확인 문구를 다시 입력하게 하지 않는다. "명확한 자연어 승인 한 번으로 등록, 모호할 때만 질문"에 사용자가 "응. 그렇게 수정하고 싶어."라고 답했다. 같은 대화에서 초안 삭제 방식은 바꾸지 않기로 했다. 같은 대화의 한글 조합 입력 문제는 이 Goal이 아니다(9절).
- 운영 세션: 두 요구가 같은 등록 경로를 고치므로 한 설계로 묶는다 (사용자 선택 "제가 하나로 설계").

**관측할 결과.**
- 사용자가 저장된 초안에 등록을 분명히 요청하면 설계자는 확인 문구를 요구하지 않고 그 판본의 리뷰를 요청한다. 대화에 `설계 리뷰` 턴이 생기고 리뷰어 run이 그 판본을 리뷰한다.
- 리뷰가 `changes_requested`이면 대화에 `리뷰 지적 반영` 턴이 생긴다. 설계자는 지적을 고친 새 판본을 저장하고 다시 리뷰를 요청한다. 이 반복은 사용자의 추가 입력 없이 이어진다.
- 리뷰가 `pass`이면 엔진이 그 판본을 Goal로 한 번만 등록하고 대화는 등록됨(읽기 전용)이 된다. PASS하지 않은 판본은 채팅에서 등록되지 않는다.
- 다음 경우에는 반복이 멈추고 사용자 차례가 된다: 설계자가 사용자 결정이 필요한 지적을 물을 때, 지적을 받은 판본을 고치지 않고 다시 리뷰를 요청할 때, 리뷰어·설계자 run이 실패하거나 사용자가 정지할 때, 등록이 실패할 때.

**확인 방법.**
1. 테스트: 10절 각 Task의 완료 조건 테스트.
2. 착륙 뒤 운영 확인: 새 설계 대화에서 초안을 저장하고 "좋아, 등록하자"를 보낸다. (a) 설계자 답 뒤 `설계 리뷰` 턴이 생기고, 그 run의 stage가 `design_review`이며 reviewer 역할 모델이다. (b) 지적이 있었다면 `리뷰 지적 반영` 턴과 새 revision, 다음 `설계 리뷰` 턴이 이어진다. (c) 등록된 Goal의 카드가 PASS한 리뷰 run 결과의 revision 초안과 같다. 리뷰 시간은 기존 reviewer run 관측(p50 56초, p90 111초, [designer-chat.md:37](designer-chat.md))과 나란히 기록한다(설계 리뷰 시간은 관측이지 보장이 아니다).

## 1. 부족한 것

1-1. **등록 경로에 독립 리뷰가 없다.** 설계자의 등록 제안 뒤 engine은 확인 문구를 덧붙이기만 한다(`core/engine/designer.go:197–220`). 콘솔은 그 문구를 받으면 바로 Goal을 등록한다(`cmd/theora/console_design_decisions.go:52–72`). 채팅 안의 점검은 설계자의 자기 점검 `sketch-review`뿐이고, 이는 독립 리뷰 PASS가 아니라고 스스로 적는다(`roles/designer/skills/sketch-review.md:6,25`). 등록 요청에는 그 점검도 부르지 않는다(`roles/designer/agent.md:63`). 채팅 안 독립 리뷰는 처음부터 뒤로 미뤘다(`docs/design/designer-chat.md:205`). REVIEW-PROTOCOL은 등록 전 설계 리뷰 PASS를 요구하지만(`docs/core/REVIEW-PROTOCOL.md:13,131`) 채팅 경로는 이를 강제하지 않는다. 관측: `design_chats` 2(`chat-compose`)는 turn 15 제안 → turn 16 `등록 chat-compose r1`로 등록되었고 그 사이 reviewer run이 없다.

1-2. **등록에 확인 문구를 다시 입력해야 한다.** 설계자 계약이 등록을 사용자의 정확한 확인 문구로만 실행한다(`roles/designer/agent.md:73`, `docs/core/design/12-roles.md:11`). 콘솔은 `등록 <goal-id> r<n>` 형식을 가로채 처리한다(`cmd/theora/console_design_decisions.go:16–28`, `core/store/design_decisions.go:50–55,101–120`).

1-3. **엔진이 만드는 턴을 구별할 수 없다.** `design_turns`에는 사용자 메시지(`text`)와 답만 있고 종류 열이 없다(`core/store/seq.go:26–29`, `core/store/design_chats.go:332`). 화면은 모든 턴을 사용자 말풍선 + 답으로 그린다(`cmd/theora/console/design.js:47–48`).

1-4. **엔진은 Goal을 등록할 수 없다.** 등록 본체(issue 생성 최대 5회 + `AddGoal`)는 `cmd/theora`에 있다(`cmd/theora/goal_issue.go:123–151`, `cmd/theora/console_write.go:212–239`). engine의 `Hosting`에는 issue 생성이 없다(`core/engine/types.go:89–93`). `Deps`는 함수 값을 이미 주입받는다(`MeasureLines`, `BuildCommand`, `core/engine/types.go:124–154`).

1-5. **등록 표식은 콘솔 소유를 전제한다.** 콘솔은 메모리 집합에 없는 `registering_revision`을 죽은 UI가 남긴 것으로 보고 지운다(`cmd/theora/console_design.go:195–196`, `cmd/theora/console_design_decisions.go:33–41`). UI는 엔진과 다른 프로세스이고 엔진 재빌드로 교체되지 않는다(DESIGN §17.10). 그래서 엔진이 이 표식을 쓰면 옛 UI가 진행 중인 등록의 표식을 지울 수 있다.

1-6. **이어받기와 packet이 엔진 턴을 모른다.** 이어받기의 직전 턴은 id만으로 고른다(`core/engine/designer_continue.go:20–25`). 리뷰 턴이 끼면 설계자가 리뷰어 run의 대화를 이어 받는다. 새 packet은 모든 턴을 `## 사용자`/`## 설계자`로 적는다(`core/engine/designer_packet.go:33–50`).

1-7. **리뷰어 계약에 설계 리뷰 run이 없다.** 계약은 Task 리뷰와 Goal 리뷰만 다룬다(`roles/reviewer/agent.md:3,17–25`). 현재 15,987자(2026-10-14 측정)로 상한 16,000자에 닿아 있다(`docs/core/design/12-roles.md:12`, `core/agent/packet_test.go:121`).

1-8. **재시작이 리뷰 run과 엔진 등록을 모른다.** `resetDesigner`는 stage `design`의 running run만 정리한다(`core/engine/designer.go:244–258`).

1-9. **runs가 새 stage를 받지 않는다.** stage CHECK 목록에 `design_review`가 없다(`core/store/schema.sql:30`, `core/store/runs_rebuild.go:15`). attempt 0은 `design` 등 몇 stage만 허용한다(`core/store/runs.go:64`). 결과 선기록은 `stage='design'`만 갱신한다(`core/store/design_chats.go:177–183`). provider 인증 정지의 역할 대응에도 없다(`core/engine/provider.go:75,122`).

1-10. **설계자 packet의 Goal 목록에는 충돌 판단 자료가 없다.** `designGoals`는 최근 40개 Goal의 id·제목과 Task id·상태만 적는다(`core/engine/designer_packet.go:170–188`). touches·allowed·deps가 없고 40개 밖의 열린 Goal은 빠진다. 리뷰어는 운영 `.theora`를 읽을 수 없다(`roles/reviewer/agent.md:31`).

**재사용할 기존 동작.**
- 설계자 run 하나의 수명: pending 턴 선택(`core/store/design_chats.go:155–161`), run 연결(`core/engine/designer_stop.go:38–50`), 정지(`core/store/design_stops.go:18–39`, `core/engine/designer_stop.go:13–36`), 결과의 run 선기록(`core/engine/designer.go:137–141`).
- pending 턴이 있으면 새 입력·확인·초안 저장이 막힌다(`core/store/design_chats.go:98–100`, `core/store/design_decisions.go:102–104`). 옛 UI 바이너리도 같은 store 규칙을 쓴다. 리뷰가 도는 동안 사용자가 끼어들려면 정지한다.
- Task 밖 reviewer run: Goal review run(`core/engine/goal_review.go:117–140`)이 `agentSpec(…, "reviewer")`에 자체 packet을 주고 `result.Review`를 받는다. 이전 지적 수는 `Spec.PriorFindings`로 검증된다(`core/agent/finish.go:39`, `core/engine/stages.go:103`).
- 초안 제안 검증(`core/engine/designer.go:197–211`)과 `DesignTurn.DraftAction`(`core/store/design_decisions.go:36–48`).
- 새 stage 추가 방식: CHECK 목록이 다른 기존 DB는 열 때 `rebuildRuns`가 재구성한다(`core/store/runs_rebuild.go:24–55`).
- 등록 결과 문구와 경고 처리(`cmd/theora/console_design_decisions.go:76–109`).

## 2. 소유권과 정본

- **store**: 턴 종류, `design_review` stage, 턴 답과 다음 턴 생성의 원자성, 리뷰 등록 결과 기록, 등록된 카드 대조, 옛 등록 제안 무효화.
- **engine**: 리뷰 턴 처리(리뷰어 run, 결과 → 다음 턴 또는 등록), 등록 제안 → 리뷰 턴, 같은 판본 재리뷰 거부, 이어받기의 직전 설계자 턴 선택, 재시작 정리.
- **cmd/theora**: 등록 본체 함수를 engine `Deps`에 주입하고 콘솔과 공유한다. 콘솔에서 등록 확인 문구 경로를 지운다. 턴 종류를 그린다.
- **역할 계약**: 설계자는 등록 요청을 리뷰 요청으로 바꾸고 지적을 반영한다. 리뷰어는 설계 리뷰 run을 REVIEW-PROTOCOL 설계 리뷰 기준으로 판정한다.

설계 리뷰어는 별도 역할로 두지 않고 기존 `reviewer` 역할(설정·모델·계약)을 쓴다. 판정 기준이 이미 REVIEW-PROTOCOL 0절·4절의 설계 리뷰에 있고, 리뷰어 tool(`read_file`·`list_dir`·`search`·`submit_review`)로 충분하다. 새 테이블·tool·설정 키는 없다. `design_turns`에 열 하나, runs stage 값 하나를 더한다(5절).

엔진 등록은 `registering_revision` 표식을 쓰지 않는다. [chat-experience §6.2](chat-experience.md#62-독립-리뷰와-goal-등록)가 새 입력·등록 순서의 정본이다. 리뷰 중 큐/끼어들기는 수용하지만 이전 등록 제안보다 먼저 처리한다. PASS 뒤 등록 본체 직전에 writer transaction으로 `registering_turn_id`를 얻고, 잠금 이후 입력·정지는 등록 진행 오류로 거부한다. 옛 UI가 지우는 `registering_revision`과 분리한다.

DESIGN §5(05-storage)·§12(12-roles)·§17.11(17-11-console)과 REVIEW-PROTOCOL 0절·6절, designer-chat §4–5와 design-chat-flow §§4–5의 등록 문장은 이 Goal을 가리키게 한다.

## 3. 흐름

```
사용자 "등록하자" ─▶ 설계자 턴: reply + draft_action{register, r, id}
        engine: 제안 검증 ─▶ 답 저장 + `설계 리뷰` 턴 생성 (한 transaction)
`설계 리뷰` 턴 ─▶ 리뷰어 run (stage design_review)
   pass ─────────────▶ 등록 본체 → 답·등록됨 (끝)
   changes_requested ─▶ 답 저장 + `리뷰 지적 반영` 턴 생성 (한 transaction)
`리뷰 지적 반영` 턴 ─▶ 설계자 run: 고쳐 저장(r+1) + draft_action{register, r+1}
        engine: ─▶ 다음 `설계 리뷰` 턴 …
```

### 3.1 등록 요청

설계자는 저장된 초안에 대한 분명한 등록 요청에 파일을 다시 읽지 않고 `reply(text, draft_action{action:"register", revision, goal})`로 답한다(기존 제안 형식). 모호하면 되묻고 제안하지 않는다(기존). engine은 지금처럼 id·revision을 현재 초안과 대조한다(`core/engine/designer.go:204–211`). 일치하면 확인 문구를 덧붙이지 않는다. 답 끝에 `r<n> 설계 리뷰를 시작합니다. PASS하면 바로 등록하고, 지적이 있으면 설계자가 고친 뒤 다시 리뷰합니다.`를 붙인다. 같은 transaction에서 그 턴의 답과 `설계 리뷰` 턴을 저장한다(5.1). 이 경로의 register 제안은 store의 확인 대상이 되지 않는다. 최신 턴이 곧바로 리뷰 턴이 되고, 그 턴에는 제안이 없다.

**같은 판본 재리뷰 거부.** 이 대화의 가장 최근 리뷰 결과(5.2)가 같은 revision에 `changes_requested`이면 리뷰 턴을 만들지 않는다. 답 끝에 `초안 r<n>은 이미 리뷰 지적을 받았고 바뀌지 않아 다시 리뷰하지 않습니다. 지적을 고치거나 결정을 알려 주세요.`를 붙이고 제안은 남기지 않는다. 설계자가 지적에 동의하지 않을 때 리뷰어와 같은 판본을 두고 반복하는 것을 막는다. 동의하지 않으면 사용자가 정한다. 사용자의 결정은 초안 §0과 사용자 메시지로 다음 리뷰에 근거가 된다(4절).

초안 삭제 제안(`action:"delete"`)은 지금처럼 확인 문구를 덧붙이고 사용자의 `초안삭제 r<n>` 입력으로만 실행한다.

### 3.2 리뷰 턴 처리

engine은 pending 턴의 종류가 `review`이면 설계자 대신 리뷰어 run을 시작한다. 설계자와 같은 슬롯(`e.designer`, 한 번에 하나)과 같은 worktree(`.theora/worktrees/designer`, main head)를 쓴다. run은 design 의사 Task(`store.DesignGoal/DesignTask`)의 stage `design_review`이고 attempt는 0이며 턴에 연결한다(`linkDesigner`). 정지는 설계자 턴과 같다(등록 단계는 3.3).

1. 검토 대상은 리뷰 턴의 `source_turn_id`가 직접 가리키는 같은 chat의 designer/revise 턴의 `DraftAction`(register)이다. 생성 id로 직전 턴을 추정하지 않는다. NULL source인 옛 follow-up은 chat-experience §4의 일회성 백필을 완료하고, 확인 불가한 출처는 원문을 유지한 대기 오류로 자동 실행·등록에서 제외한다. 그것이 없거나 현재 초안의 id·revision과 다르면 리뷰하지 않는다. 턴을 `리뷰할 초안 r<n>이 지금 초안과 달라 리뷰하지 않았습니다.`로 실패 처리하고 run을 failed로 닫는다.
2. spec은 `agentSpec(…, "reviewer")`에 4절 packet, `PriorFindings` = 이전 지적 수, `OutputDir` 없음이다. 리뷰어 한도는 reviewer 설정 그대로다. run별 `ChatBoundary`는 새 입력에서 안전하게 종료하기 위한 검사이며 새 steering을 reviewer 판단 prompt에 주입하지 않는다. 입력은 다음 designer run에 전달하고 수정한 판본은 새 리뷰를 받는다.
3. 결과 `result.Review`를 run 결과 `{"revision":r,"goal":id,"review":{…}}`로 먼저 저장한다(`SetDesignRunResult`와 같은 순서).
4. 판정별 처리:
   - `changes_requested`: 리뷰 턴의 답(5.3 형식)과 `리뷰 지적 반영` 턴(5.4 text)을 한 transaction으로 저장한다.
   - `pass`: 3.3의 등록.
   - run 실패: `리뷰어가 답하지 못했습니다 (<kind>).` 한 줄로 턴을 실패 처리한다. 한도 초과는 `리뷰가 한도를 넘어 끊겼습니다. 다시 등록을 요청하면 리뷰를 새로 합니다.`이고, 정지는 기존 정지 표시다. 다음 턴은 만들지 않는다.

### 3.3 PASS 뒤 등록

1. `pass` 결과가 run에 저장된 뒤 `BeginDesignReviewRegistration`이 한 writer transaction에서 직접 source의 제안·현재 초안 판본·pending review/stop·unresolved choice·미처리 사용자 입력(일반 queued 포함)을 재검사하고 `registering_turn_id`를 설정한다. 먼저 수용된 입력이 있으면 이전 제안/PASS를 steered로 닫고 designer로 돌린다. 사용자 입력 claim도 남은 자동 review/revise를 닫아, 입력 처리 뒤 옛 제안을 재실행하지 않는다. 잠금을 얻은 뒤 transaction 밖에서 `Deps.RegisterGoal(ctx, card)`(6.3)를 대조한 초안 card로 한 번 부른다. 자동 재시도는 없다(issue 생성 재시도는 본체 안의 기존 5회다).
2. 등록 단계는 정지로 끊지 않는다. 호출 context는 `context.WithoutCancel`에 5분 상한을 둔다(본체의 issue 재시도 대기 48초와 gh 호출 다섯 번을 담는 값이며 측정값이 아니다). 등록을 시작한 뒤 도착한 정지는 등록 결과를 바꾸지 않는다.
3. store `FinishDesignReviewRegistration(chat, turn, run, goalID, answer, meta)`: 한 transaction에서 리뷰 턴에 답을 저장한다. 턴이 pending이거나 정지 표시만 있는 경우를 받으며, 정지 표시는 결과 답으로 바뀐다. 성공이면 대화의 `goal_id`·`registered_at`도 기록한다. 같은 transaction에서 그 대화에 남은 pending 턴을 모두 `Goal이 등록되어 이 메시지는 처리하지 않았습니다. 바뀐 점은 Goal 화면이나 goal update로 반영하세요.` 한 줄로 실패 처리한다. 답은 `설계 리뷰 r<n>: PASS. <요약>`에 기존 등록 문구를 붙인다. 성공은 `Goal <id>를 등록했습니다. [Goal 확인](/projects).`이고 뒤에 issue 경고로 대기 또는 main 발행 뒤 Task 시작이 온다. 실패는 `Goal을 등록하지 못했습니다: <원인> 다시 등록을 요청하면 리뷰부터 다시 합니다.`이다.

**등록 중 정지와 입력.** 새 store의 공통 admission은 `registering_turn_id` 이후 send/queue/steer/choice/stop을 `ErrDesignRegistering`으로 거부한다. 입력 수용과 등록 시작은 동일 SQLite writer 경계의 단일 승자다. 등록 결과 기록은 자기 잠금 아래 이루어지고 성공·실패 모두 같은 transaction에서 잠금을 해제한다. 옛 UI가 이미 남긴 정지/입력 이력의 등록 결과 우선 계약은 유지한다. 성공하면 위 3의 transaction이 미처리 메시지를 사유와 함께 닫고, 실패하면 보통 턴으로 처리한다. `PendingDesignTurn`은 등록 중/등록된 대화를 고르지 않는다.

### 3.4 지적 반영 턴

`리뷰 지적 반영` 턴은 보통 설계자 턴으로 처리한다. 지적은 직접 `source_turn_id`의 review에서 가져오고, 이어받기의 직전 designer 턴은 실제 `previous_turn_id` 실행 chain을 따른다. review run의 대화는 이어받지 않는다. 메시지는 턴 text(5.4)이며 이어받기의 `## Message`나 새 packet의 `# Message`로 들어간다. 설계자는 7.1의 규칙으로 고치고 다시 등록 제안을 낸다. 그러면 3.1이 다음 리뷰 턴을 만든다. 제안이 없으면 반복은 그 답에서 멈춘다.

### 3.5 반복의 끝

반복은 다음에서 끝난다: PASS 뒤 등록, 사용자 질문(제안 없는 답), 같은 판본 재리뷰 거부(3.1), run 실패·정지, 등록 실패. 횟수 상한은 두지 않는다(AGENTS.md: 관리형 run에 step cap 없음). 각 run은 자기 한도(설계자 턴 300,000 토큰·30분, reviewer 설정)를 그대로 받는다. 사용자는 등록 단계 전이면 어느 턴이든 정지할 수 있다.

### 3.6 재시작

`resetDesigner`는 stage `design_review`의 running run도 interrupted로 닫는다. pending 리뷰 턴은 재시작 뒤 리뷰를 처음부터 다시 한다. 단, 그 리뷰 턴의 run 결과가 이미 `pass`이면 등록 단계 중에 끊긴 것이다. 이때는 리뷰를 다시 하지 않고 다음을 한다. 정지 표시만 있는 리뷰 턴도 같다.
- 초안 revision이 run 결과의 revision과 같고, store `DesignCardRegistered(card)`가 참이면 등록된 것이다. `DesignCardRegistered`는 리뷰한 카드를 `graph.ParseGoalSpec`한 Goal의 id·title·summary·spec·design, 각 Task의 id·title·spec·touches·allowed·brief, 그리고 이 Goal의 Task가 선언한 의존 전체(Goal 안과 다른 Goal의 `<goal>/<task>` 모두)가 저장된 것과 모두 같을 때만 참이다. 저장된 의존은 `Store.Edges` 중 받는 쪽 Goal이 이 Goal인 것만 비교하며, 엔진이 덧붙인 `goal-review` Task와 그 의존만 제외한다. 이때는 `FinishDesignReviewRegistration`으로 `Goal <id> 등록을 재시작 뒤 확인했습니다. [Goal 확인](/projects).`를 남기고 등록됨으로 기록한다.
- 아니면 턴을 `등록 결과를 확인하지 못해 등록하지 않은 것으로 봅니다. 다시 등록을 요청하세요.`로 실패 처리한다. 같은 id의 다른 카드가 등록되어 있어도 성공으로 닫지 않는다. 자동으로 다시 등록하지 않는다.

옛 콘솔 흐름이 남긴 `registering_revision`과 처리중 답은 지금의 콘솔 정리가 그대로 맡는다(엔진은 이 표식을 쓰지 않는다).

## 4. 설계 리뷰 packet

engine이 만든다. 순서와 제목을 고정한다.

- `# Design review` — `REVIEW-PROTOCOL 0절의 설계 리뷰다. diff는 없다. 아래 판본만 판정한다.`와 `chat <id>, Goal <id>, 초안 r<n>, main <12자>`, `지금: <RFC3339>`.
- `# Design` — 초안 design Markdown 원문.
- `# Goal card` — design 키를 뺀 카드 JSON.
- `# Open tasks` — 엔진의 `goal-review`를 포함해 done·closed가 아닌 모든 Task(seq 제한 없음)를 적는다. REVIEW-PROTOCOL 4절 질문 4의 근거다.
  - Goal마다 `G-<seq> <id> (<title>)` 한 줄, Task마다 `<task> <status> — <title>; touches […]; allowed […]; deps […]`를 적는다.
  - 그 Task의 touches·allowed 중 하나가 초안 어느 Task의 touches·allowed와 경로 접두로 겹치거나, touches가 비어 있으면(전체를 막는 Task) store의 현재 spec 원문을 그 줄 아래에 싣는다. 발행된 설계 파일은 없거나 등록본보다 낡을 수 있으므로 근거로 삼지 않는다.
  - 겹치지 않는 Task는 한 줄만 적는다. 관측(2026-10-14): 열린 Task 33개의 spec 합계는 138,633자, 가장 긴 것은 60,047자다. 모두 싣지 않는 이유다.
- `# User messages` — 직접 source의 실제 `previous_turn_id` 실행 chain과 source 자체에서 종류 `''`(사용자)·`answer`(결정 답)만 실행 순서대로 시각과 함께 적는다. 결정 답에는 연결된 질문과 선택/free text 원문이 포함된다. 생성 id가 작은 queued/cancelled·미실행 입력과 첨부는 제외하고, source보다 id가 커도 먼저 실행한 결정 답은 포함한다. 첨부는 이름만 적는다. 설계자 packet의 대화 생략 규칙(`designConversation`, 200,000자)을 그대로 쓴다. 초안이 사용자 요청·결정을 따르는지(결과 기준) 판정하는 근거다.
- `# Designer reply` — 이 리뷰를 요청한 설계자 턴의 답 text(지적별 처리 주장). 주장이지 근거가 아니다.
- `# Prior findings` — 이 대화의 가장 최근 리뷰 결과가 `changes_requested`이면 그 지적 전체를 결과의 순서대로 1부터 번호를 매겨 적는다(severity·file·line·summary·reason). 없으면 절을 생략하고 `PriorFindings`는 0이다.

## 5. 저장소

### 5.1 턴 종류

`design_turns.kind TEXT NOT NULL DEFAULT ''`를 더한다(`schema.sql`과 `seq.go`의 열 추가 목록). 값은 `''`(사용자 입력과 기존 확인 턴), `review`, `revise`다. `DesignTurn.Kind`로 읽는다. `AddDesignTurn`과 확인 턴은 `''`이다.

`AnswerDesignTurnThen(ctx, turn, run, text, meta, at, next)`는 쓰기 lock 아래 한 transaction에서 다음을 한다. pending 턴에 답을 저장하고(`AnswerDesignTurn`과 같은 조건), `next`(`{Kind, Text}`)가 있으면 같은 대화에 pending 턴을 하나 넣는다. 답 저장이 0행이면(정지와 경합) 다음 턴을 넣지 않고 기존 오류를 돌려준다. `next.Kind`는 `review` 또는 `revise`만 받는다.

### 5.2 리뷰 run과 결과

runs stage CHECK 목록에 `design_review`를 더한다(`schema.sql`, `runs_rebuild.go`의 `runsNextSQL`; 기존 DB는 열 때 재구성된다). `checkRunStage`의 attempt 0 허용 목록과 `SetDesignRunResult`의 stage 조건에도 더한다. engine의 provider 인증 정지 대응에서 `design_review`는 reviewer 역할이다(`core/engine/provider.go:75,122`).

리뷰 run의 결과는 `runs.result`의 `{"revision","goal","review"}`다. 새 열은 없다. "가장 최근 리뷰 결과"는 이 대화의 `review` 턴 중 run 결과가 있는 가장 큰 id의 것이다.

### 5.3 리뷰 턴의 답

`설계 리뷰 r<n>: 수정 요청 — blocking <b>, minor <m>`로 시작한다. 다음 줄부터 지적마다 `<번호>. [<severity>] <file>[:<line>] — <summary>`와 reason을 쓰고, 끝에 `리뷰 요약: <summary>`를 쓴다. PASS의 답은 3.3이다.

### 5.4 지적 반영 턴의 text

첫 줄 `# Review findings`, 둘째 줄 `설계 리뷰 r<n> (run <id>)의 지적을 반영한다.`, 다음에 5.3과 같은 지적 목록과 요약이 온다. 사용자에게는 7.3처럼 짧게 보이고 모델에는 그대로 들어간다.

### 5.5 등록 기록과 옛 제안

- `FinishDesignReviewRegistration`은 3.3·3.6의 계약이다. `designChatForWrite`를 거치되, 대상 턴이 `review`이고 같은 대화이며 pending이거나 정지 표시만 있을 때만 쓴다. 대화가 이미 등록됨이면 오류다. 성공 기록과 남은 pending 턴 실패 처리는 같은 transaction이다.
- `PendingDesignTurn`은 등록된 대화(`goal_id` 있음)의 턴을 고르지 않는다.
- `DesignCardRegistered(card)`는 3.6의 대조다.
- `ExpireDesignRegisterProposals(at)`: 등록되지 않은 대화 중 최신 턴이 확인 자격(`designDecisionAction`과 같은 조건)이 있는 `register` 제안이고 그 revision이 현재 초안 revision과 같은 대화마다, 초안 내용은 그대로 두고 `draft_revision`만 1 올린다. 옛 확인 문구는 옛 UI와 새 UI 모두에서 `초안이 바뀌었습니다`로 거부된다(`core/store/design_decisions.go:113–114`). 이미 무효인 제안은 건드리지 않으므로 두 번 불러도 같은 결과다.

## 6. 엔진과 등록 본체

### 6.1 리뷰 턴 실행

`core/engine/design_review.go`가 3.2–3.3과 4절을 맡는다. `startDesigner`는 `turn.Kind == "review"`이면 이 경로로 보낸다. stage `design_review` run의 round는 그 stage run 수 + 1이다. `designContext`로 답한 모델·컨텍스트를 턴에 남긴다.

### 6.2 제안 처리

`designReplyProposal`의 register 분기는 3.1로 바뀌고, `finishDesignTurn`은 `AnswerDesignTurnThen`으로 리뷰 턴을 만든다. 이어받기의 직전 턴 선택(`designContinue`)은 `review`를 건너뛴다. 새 packet의 대화(`designPacket`)는 `review` 턴을 `## 설계 리뷰 요청`/`## 리뷰 결과`로, `revise` 턴을 `## 리뷰 지적`/`## 설계자`로 적는다. `resetDesigner`는 `ExpireDesignRegisterProposals`를 부른다(8절 전환).

### 6.3 등록 본체 주입

`engine.Deps.RegisterGoal func(context.Context, []byte) (warning string, err error)`를 더한다. `cmd/theora`는 `c.goal`의 본체(`graph.ParseGoalSpec` + `issueService(project, issues).register` + 오류 분류)를 `registerGoalCard`로 빼서 콘솔 `/goal/add`와 `run`의 `Deps`가 함께 쓴다. 중복 id는 `goalExistsError`, 경고는 문자열로 돌려준다. `RegisterGoal`이 nil이면 PASS 뒤 등록하지 않고 `엔진에 등록 기능이 없어 등록하지 않았습니다.`로 실패 처리한다(테스트·다른 조립에서 조용히 넘어가지 않게).

## 7. 역할 계약과 화면

### 7.1 설계자 (`roles/designer/agent.md`)

- 분명한 등록 요청에는 재조사·`sketch-review` 없이 `draft_action` register로 리뷰를 요청한다. 리뷰가 PASS하면 엔진이 바로 등록한다고 답에 적고 확인 문구를 안내하지 않는다. 모호하면 되묻는다.
- `# Review findings` 메시지에는 blocking 지적을 고쳐 `save_draft`한다(minor는 판단). 답에 지적 번호별 처리(고침/고치지 않은 이유)를 적고 새 revision으로 register 제안을 낸다. 지적이 §0 결과를 바꾸거나 사용자 선택(화면·문구·이름·비용)이 필요하면 고치지 않고 묻는다. 이때 제안은 없다. 동의하지 않는 지적도 근거와 함께 사용자에게 묻는다(엔진이 같은 판본 재리뷰를 거부한다).
- 리뷰 요청·리뷰 PASS·등록 성공을 구별한다. 등록 결과가 오기 전에는 등록했다고 말하지 않는다. 초안 삭제 문장은 그대로다.

### 7.2 리뷰어 (`roles/reviewer/agent.md`, REVIEW-PROTOCOL)

- 계약 첫 문장에 설계 리뷰 run을 더하고 `## Design review` 절을 둔다. 다음 내용이다.
  - `# Design review` packet은 REVIEW-PROTOCOL 0절 설계 리뷰다. diff·gate가 없고 `# Design`·`# Goal card`가 대상이다.
  - 4절 설계 리뷰 항목과 네 질문, OPERATOR-BRIEF 2절 체크리스트(금지어 없는 테스트 이름, 필요한 파일을 담은 허용 경로, 읽을 DESIGN 절)를 적용한다. 질문 4는 `# Open tasks`의 현재 store 정보(겹치는 Task의 spec 원문 포함)로 판단하고, 발행된 설계 파일은 등록본보다 낡을 수 있어 근거로 삼지 않는다.
  - `# User messages`와 §0 결과를 대조해 요청·결정에서 벗어난 설계를 blocking으로 본다. `# Designer reply`는 주장이다.
  - 이전 지적은 기존 `prior`·`reraises` 규칙을 따른다. PASS는 바로 등록으로 이어진다.
- 상한: 모든 역할 `agent.md`의 문자 수 상한을 16,000에서 18,000으로 올린다(12-roles 마지막 항목과 `TestRoleContractsLengthAndContent`). 근거는 리뷰어 계약 15,987자(2026-10-14)에 설계 리뷰 절 약 1,000–1,500자를 더해야 한다는 것이다. 하한 4,000은 그대로다.
- REVIEW-PROTOCOL 0절 설계 리뷰 행에 채팅 경로(reviewer run, `# Design review` packet)를 더한다. 6절 끝 문단에는 설계 채팅에서는 사용자의 등록 요청 뒤 reviewer run PASS로 엔진이 등록한다고 적는다. 사람 쪽(운영 세션) 설계 리뷰 절차는 그대로다.

### 7.3 화면 (`cmd/theora/console/design.js`, `console_design.go`)

- 턴 API에 `kind`를 더한다.
- `review`·`revise` 턴은 사용자 말풍선 대신 한 줄 시스템 표시(`설계 리뷰 · <goal> r<n>` / `리뷰 지적 반영 · r<n>`)로 그린다. 답·진행 표시·정지는 지금과 같다. `revise` 턴의 text 전체는 접어 둔다(리뷰 턴 답과 같은 내용).
- 콘솔에서 등록 확인 문구 경로를 지운다. `designConfirmationInput`은 `초안삭제 r<n>`만 가로챈다. store `BeginDesignDecision`의 register 분기, `completeDesignRegistration`, `designRegistering` 집합을 지운다. 옛 표식 정리(`CancelDesignRegistration`)는 옛 UI가 남긴 표식을 위해 둔다. `POST /design/register`는 계속 409이고 문구는 `등록은 대화에서 요청하면 설계 리뷰 PASS 뒤 진행됩니다`다.

## 8. 자기 변경과 전환

- **순서.** 엔진 자신을 바꾸는 Goal이라 각 Task 뒤 main이 동작해야 한다. 순서는 store → 리뷰 턴 실행 → 등록 → 계약 → 제안 전환 → 콘솔이다. 제안 전환(`review-request`) 전에는 리뷰 턴이 생기지 않으므로 앞 Task들의 새 경로는 운영에서 쓰이지 않는다.
- **엔진만 바뀐 상태의 안전.** 활성화는 기존 rebuild(로컬 main ff 뒤 엔진 재빌드)다. UI는 별도 프로세스라 사용자가 다시 띄울 때까지 옛 바이너리일 수 있다(DESIGN §17.10). 그래도 새 경로는 안전하다.
  - 엔진 등록은 `registering_revision`을 쓰지 않는다. 그래서 옛 UI의 표식 정리와 겹치지 않는다.
  - pending 리뷰 턴은 옛 store 코드에서도 입력·확인·초안 저장을 막는다.
  - 정지는 등록 단계 전까지만 효과가 있다(3.3).
  - 전환 전에 받은 register 제안은 새 엔진이 시작할 때 `ExpireDesignRegisterProposals`가 무효로 만든다. 그 확인 문구는 옛 UI에서도 리뷰 없이 등록되지 않는다(5.5).
  - 옛 UI에서 리뷰·반영 턴이 사용자 말풍선으로 보이는 것은 `review-console` 착륙과 UI 재시작까지의 표시 문제다.
- **운영 확인 순서.** `review-request` 착륙 뒤 운영 세션이 로컬 main을 ff하고 재빌드된 엔진의 revision을 확인한다. 그 시점에 확인 문구 제안이 남은 대화가 없는지(무효화 결과) 조회한다. `review-console` 착륙 뒤 사용자가 UI를 다시 띄우면 0절 운영 확인을 한다.
- **전환 경계.** 보장은 "새 엔진이 시작한 뒤 소비된 등록 확인은 없다"이다. 확인이 새 엔진 시작 전에 옛 UI에서 소비되었다면 그 등록은 옛 규칙의 사용자 확인이다. 이 경우 처리중 턴과 UI 메모리의 card가 이미 있어 무효화로 막을 수 없으므로 끝까지 간다(`core/store/design_decisions.go:86`, `cmd/theora/console_design_decisions.go:76–109`). 운영 세션은 이 경우를 줄이고 기록한다.
  - 활성화(로컬 main ff) 직전에 `registering_revision`이 있는 대화가 없는지 조회하고, 있으면 끝날 때까지 기다린다.
  - 활성화 뒤에는 무효화 시각 이후 만들어진 `등록 …` 확인 턴이 없는지 조회한다. 있으면 리뷰 없이 등록된 것으로 보고하고 그 Goal을 운영 세션이 설계 리뷰한다.
- **진행 중 대화.** 확인 문구 제안을 받아 둔 대화는 무효화 뒤 `초안이 바뀌었습니다 (r<n+1>)`가 된다. 사용자가 다시 "등록하자"를 보내면 리뷰 경로로 간다.
- **다른 Goal.**
  - `design-chat-flow`(done)의 등록 문장을 이 Goal이 대체한다.
  - 설계 채팅 #3의 초안 `chat-input-register` r1(등록 방식 + 한글 입력)은 등록 부분이 겹친다. 그 등록 부분은 이 Goal로 대체되고 한글 입력만 남는다.
  - 2026-10-14 조회 기준 열린 Goal `retro`의 Task들이 같은 파일을 고친다. `retro-run`은 `schema.sql`·`runs_rebuild.go`(새 stage)·`types.go`·`12-roles.md`를, `retro-cards`는 `designer.go`·`design_chats.go`·`roles/designer/agent.md`를 고친다. 기능 의존은 없다. 같은 파일은 touches 직렬화와 충돌 round가 처리한다. `retro-run`이 역할 계약을 하나 더하므로 상한 문장은 개수가 아니라 "모든 역할 `agent.md`"로 쓴다.

## 9. 하지 않는 것

1. 별도 설계 리뷰어 역할·설정 키·모델 선택. 기존 reviewer를 쓴다.
2. 반복 횟수 상한, 사용자의 지적 무시 승인(지적을 남긴 채 등록). 사용자 결정은 초안을 바꿔 새 판본으로 다시 리뷰받는다.
3. 리뷰어 대화를 판본 사이에 이어받기. 매 판본 새 packet과 `# Prior findings`로 리뷰한다.
4. 등록 실패 뒤 같은 판본의 PASS 재사용. 다시 요청하면 리뷰부터 한다.
5. 재시작 중 issue만 만들어지고 Goal이 저장되지 않은 경우의 issue 자동 닫기. 기존 등록 본체의 한계를 그대로 둔다.
6. 초안 삭제의 확인 문구 변경, 운영 세션(사람 쪽) 설계 리뷰·`theora goal add` 등록 절차 변경.
7. 설계 채팅 입력창의 한글 조합 끊김(설계 채팅 #3의 나머지 요청).
8. 리뷰 중 사용자 메시지 대기열. 끼어들려면 정지한다.
9. `# Open tasks`에 경로가 겹치지 않는 Task의 spec 원문까지 싣기(4절).

## 10. Task

크기는 예상 변경량이지 측정값이 아니다. 각 Task는 해당 경계만 고치며 의존 작업을 재구현하지 않는다. 테스트 결과는 실제 수행한 것으로만 기록한다.

1. **`review-turns` — 설계 턴에 종류와 리뷰 기록을 둔다** (약 290줄) — §5, §3.3, §3.6. 부족한 것: 1-3, 1-9의 store 쪽. 완료 조건 테스트:
   - `TestDesignTurnKind`: 기존 DB에 열 추가 뒤 기존 턴은 `''`이다. `AnswerDesignTurnThen`이 답과 `review`/`revise` 턴을 한 transaction으로 저장한다. 정지된 턴이면 0행 오류이고 다음 턴이 없다. 다른 kind 값은 거부한다. 새 턴이 pending이라 `AddDesignTurn`·`BeginDesignDecision`이 거부된다.
   - `TestDesignReviewStage`: 옛 CHECK 목록의 DB를 열면 재구성되고 기존 runs가 보존된다. attempt 0의 `design_review` run을 시작할 수 있다. `SetDesignRunResult`가 열린 `design_review` run에 결과를 쓴다.
   - `TestDesignReviewFinish`: pending `review` 턴과 정지 표시만 있는 `review` 턴에 결과 답·`goal_id`를 쓴다. 정지 표시는 답으로 바뀐다. `''`·`revise` 턴, 다른 대화, 이미 등록된 대화는 거부·무변경이다. 실패 답은 `goal_id` 없이 쓴다.
   - `TestDesignCardRegistered`: 같은 카드면 참이다. 같은 id·design에 다른 Task spec·allowed, 다른 Goal 안 deps, 다른 Goal 의존(`other/t1`)만 빠지거나 다른 경우, 다른 summary이면 거짓이다. 다른 Goal이 이 Goal을 기다리는 edge는 비교에 영향이 없다. Goal이 없으면 거짓이다.
   - `TestDesignRegisterProposalsExpire`: 최신 턴이 자격 있는 register 제안인 대화만 revision이 1 오르고 초안 내용은 같다. 그 확인 문구는 `ErrDesignDraftChanged`다. delete 제안·낡은 제안·등록된 대화와 이미 소비된 처리중 확인 턴(표식 포함)은 무변경이다. 두 번 불러도 같다.
   - `TestDesignRegisteredChatPending`: 등록 성공 기록이 같은 대화의 나중 pending 턴을 정해진 한 줄로 실패 처리한다. 다른 대화의 pending 턴은 그대로다. 등록된 대화에 pending 턴이 있어도 `PendingDesignTurn`이 고르지 않는다.

   변경 허용 경로: `core/store/design_reviews.go`, `core/store/design_reviews_test.go`, `core/store/design_chats.go`, `core/store/seq.go`, `core/store/schema.sql`, `core/store/runs.go`, `core/store/runs_rebuild.go`, `docs/core/design/05-storage.md`. touches: `core/store/design_reviews.go`, `core/store/design_chats.go`, `core/store/seq.go`, `core/store/schema.sql`, `core/store/runs.go`, `core/store/runs_rebuild.go`, `docs/core/design/05-storage.md`. deps: 없음.

brief — 왜: 엔진이 만드는 리뷰·반영 턴과 리뷰 run을 저장소가 구별하고 경합 없이 기록해야 한다. 무엇을: 턴 종류 열, `design_review` stage, 답과 다음 턴의 원자적 저장, 리뷰 등록 결과, 등록 카드 대조, 옛 등록 제안 무효화. 어떻게: 기존 쓰기 lock·조건부 update·열 추가 목록·runs 재구성을 쓰고 테이블은 늘리지 않는다.

2. **`review-run` — 리뷰 턴을 리뷰어 run으로 처리한다** (약 300줄) — §3.2, §3.6의 run 정리, §4, §5.2–5.4, §6.1. 부족한 것: 1-1의 리뷰 실행, 1-8의 run 쪽, 1-9의 engine 쪽, 1-10. 완료 조건 테스트:
   - `TestDesignReviewChanges`: store로 넣은 등록 제안 턴과 `review` 턴에서 scripted reviewer가 `changes_requested`를 낸다. run은 stage `design_review`·attempt 0이고 spec은 reviewer 역할이다. packet은 4절 순서의 제목과 다음을 담는다: 초안 원문, design 없는 카드, 40개 밖 Goal을 포함한 열린 Task의 touches·allowed·deps, 경로가 겹치거나 touches가 빈 열린 Task의 현재 spec(겹치지 않는 Task는 spec 없음), 사용자 메시지만(엔진 턴 제외), 요청 턴 답. 리뷰 턴 답은 5.3 형식이고 `revise` 턴 text는 5.4 형식이다. 등록은 없다.
   - `TestDesignReviewPrior`: 두 번째 리뷰의 packet에 첫 리뷰 지적이 1부터 번호와 함께 있고 `PriorFindings`가 그 수다. prior가 빠진 제출은 tool 오류 뒤 계속된다.
   - `TestDesignReviewStops`: 요청 턴에 제안이 없거나 revision이 다르면 정해진 실패 한 줄이고 다음 턴이 없다. reviewer 실패·한도는 정해진 실패 문구다. 정지는 정지 표시이고 다음 턴이 없다. 재시작하면 running `design_review` run은 interrupted이고, 결과 없는 pending 리뷰 턴은 다시 처리된다. provider 거부는 reviewer 역할로 인증 정지된다.

   PASS는 이 Task에서 `설계 리뷰 r<n>: PASS. <요약>` 답만 저장한다(등록은 `review-register`). 변경 허용 경로: `core/engine/design_review.go`, `core/engine/design_review_test.go`, `core/engine/designer.go`, `core/engine/provider.go`. touches: `core/engine/design_review.go`, `core/engine/designer.go`, `core/engine/provider.go`. deps: `review-turns`.

brief — 왜: 등록 전에 저장된 판본을 독립 리뷰어가 판정해야 한다. 무엇을: `review` 턴을 reviewer run으로 처리하고 지적이면 반영 턴을 만든다. 어떻게: 설계자 슬롯·worktree·정지·결과 선기록과 Goal review run의 reviewer spec·`PriorFindings` 검증을 그대로 쓰고, 다른 Goal 충돌 판단을 위한 열린 Task 목록을 packet에 싣는다.

3. **`review-register` — 리뷰 PASS 판본을 엔진이 등록한다** (약 260줄) — §3.3, §3.6의 등록 정리, §6.3. 부족한 것: 1-4, 1-5, 1-8의 등록 쪽. 완료 조건 테스트:
   - `TestDesignReviewRegisters`: PASS이면 `RegisterGoal`이 그 revision card로 정확히 한 번 불리고 Goal이 저장되며 대화가 등록됨이 된다. 답에 링크와 경고/발행 문구가 있다. `registering_revision`은 쓰지 않는다. 등록 오류·중복 id이면 실패 답이고 재호출이 없다. `RegisterGoal`이 nil이면 정해진 실패 문구다.
   - `TestDesignReviewRegisterStop`: 등록 본체를 채널로 붙잡은 동안 턴을 정지하고 새 메시지를 보낸다. 본체 context는 취소되지 않고, 그 메시지는 등록이 끝날 때까지 실행되지 않는다. 성공하면 리뷰 턴에 결과 답과 등록됨이 남고 그 메시지는 정해진 한 줄로 닫히며 pending 턴이 없다. 실패하면 그 메시지가 보통 설계자 턴으로 처리된다.
   - `TestDesignReviewRegisterReset`: 등록 본체를 붙잡은 동안 엔진을 끝낸다. 재시작의 `resetDesigner`는 `DesignCardRegistered`가 참이면 등록됨으로 마감하고, 거짓(다른 카드의 같은 id, 다른 Goal 의존만 다른 카드 포함)이면 실패 한 줄로 끝낸다. 자동 재등록과 리뷰 재실행은 없다.
   - `TestRegisterGoalCard`: 콘솔 `/goal/add`와 `Deps.RegisterGoal`이 같은 함수로 spec 오류·중복·issue 경고를 같게 돌려준다. fake issue host만 쓴다.

   변경 허용 경로: `core/engine/design_review.go`, `core/engine/design_review_register_test.go`, `core/engine/types.go`, `core/engine/designer.go`, `cmd/theora/run.go`, `cmd/theora/console_write.go`, `cmd/theora/goal_register_test.go`. touches: `core/engine/design_review.go`, `core/engine/types.go`, `core/engine/designer.go`, `cmd/theora/run.go`, `cmd/theora/console_write.go`. deps: `review-run`.

brief — 왜: PASS한 판본을 사용자 입력 없이 등록하려면 엔진이 기존 등록 본체를 불러야 한다. 무엇을: PASS → 등록 본체 한 번(정지로 끊지 않음) → 결과 저장, 재시작 정리. 어떻게: 등록 본체를 `registerGoalCard`로 빼서 콘솔과 `Deps.RegisterGoal` 주입이 공유한다. pending 리뷰 턴을 잠금으로 쓰고 `registering_revision`은 쓰지 않는다.

4. **`review-contracts` — 리뷰어가 설계 리뷰 run을 판정한다** (약 80줄) — §7.2. 부족한 것: 1-7. 완료 조건 테스트: `TestRoleContractsLengthAndContent`가 리뷰어 계약의 설계 리뷰 문장을 단언한다. 그 문장은 `# Design review` packet, diff·gate 없음, REVIEW-PROTOCOL 4절 네 질문과 OPERATOR-BRIEF 2절 체크리스트, `# Open tasks`의 현재 store 정보로 질문 4 판단(발행 파일은 근거 아님), `# User messages`·§0 대조, `# Designer reply`는 주장, PASS는 등록으로 이어짐이다. 모든 역할 계약은 4,000–18,000자 안에서 통과한다. 변경 허용 경로: `roles/reviewer/agent.md`, `core/agent/packet_test.go`, `docs/core/REVIEW-PROTOCOL.md`, `docs/core/design/12-roles.md`. touches: `roles/reviewer/agent.md`, `docs/core/REVIEW-PROTOCOL.md`, `docs/core/design/12-roles.md`. deps: 없음.

brief — 왜: 리뷰어 계약이 Task·Goal 리뷰만 알고 상한에 닿아 있다. 무엇을: 설계 리뷰 run 판정 기준과 프로토콜의 채팅 경로, 계약 상한 18,000. 어떻게: REVIEW-PROTOCOL의 기존 설계 리뷰 기준을 가리키는 짧은 절을 더한다.

5. **`review-request` — 등록 요청을 리뷰 요청으로 바꾼다** (약 290줄) — §3.1, §3.4, §6.2, §7.1, §8. 부족한 것: 1-1의 진입, 1-2, 1-6. 완료 조건 테스트:
   - `TestDesignRegisterRequestsReview`: 현재 초안과 맞는 register 제안이면 확인 문구 없이 정해진 시작 문구가 붙고 같은 transaction에서 `review` 턴이 생긴다. 그 제안은 확인 대상이 아니다(`BeginDesignDecision`이 `ErrDesignTurnPending`). 불일치 제안은 기존 오류 답이고 턴이 없다. delete 제안은 기존 확인 문구 그대로다. `resetDesigner`가 전환 전 register 제안을 무효화한다.
   - `TestDesignReviewSameRevision`: 가장 최근 리뷰가 같은 revision에 `changes_requested`이면 리뷰 턴이 없고 정해진 안내가 붙는다. 새 revision이면 리뷰 턴이 생긴다.
   - `TestDesignReviseContinues`: scripted 흐름으로 설계자 제안 → 리뷰 지적 → `revise` 턴의 설계자 run → 저장한 r+1 제안 → 두 번째 리뷰 PASS까지 간다. `revise` 턴의 설계자 run은 직전 설계자 run의 대화를 이어 받고(리뷰어 run 아님) `## Message`가 5.4 text다. 새 packet의 대화는 6.2 제목을 쓴다.
   - `TestDesignReplyProposal`·`TestConsoleDesignFlow` 갱신: 실제 엔진 경로에서 register 제안 답에 확인 문구가 없고 리뷰 턴이 생긴다. scripted reviewer PASS 뒤 Goal이 등록되고 대화가 등록됨이다.
   - `TestRoleContractsLengthAndContent`: 설계자 계약이 다음을 단언한다. 등록 요청을 리뷰 요청으로 내고 확인 문구를 안내하지 않는다. `# Review findings`를 처리하고, 결과 변경과 사용자 선택은 묻는다. 리뷰 요청과 등록 성공을 구별한다. 삭제 확인 문구와 재조사 금지는 유지한다.

   변경 허용 경로: `core/engine/designer.go`, `core/engine/designer_continue.go`, `core/engine/designer_packet.go`, `core/engine/design_review.go`, `core/engine/design_request_test.go`, `core/engine/designer_proposals_test.go`, `cmd/theora/console_design_test.go`, `roles/designer/agent.md`, `core/agent/packet_test.go`, `docs/core/design/12-roles.md`, `docs/design/designer-chat.md`, `docs/design/design-chat-flow.md`. touches: `core/engine/designer.go`, `core/engine/designer_continue.go`, `core/engine/designer_packet.go`, `roles/designer/agent.md`, `docs/core/design/12-roles.md`, `docs/design/designer-chat.md`, `docs/design/design-chat-flow.md`. deps: `review-register`, `review-contracts`.

brief — 왜: 사용자는 등록을 한 번 말하면 리뷰 PASS 뒤 등록까지 가기를 원하고 확인 문구를 다시 치지 않기를 원한다. 무엇을: register 제안이 리뷰 턴을 열고, 반영 턴의 설계자가 직전 설계자 대화를 이어 고치며, 같은 판본 재리뷰는 거부하고, 전환 전 제안은 무효화한다. 어떻게: 기존 제안 검증·이어받기·packet을 고치고 `AnswerDesignTurnThen`·`ExpireDesignRegisterProposals`를 쓴다.

6. **`review-console` — 리뷰 턴을 보여 주고 등록 확인 문구를 없앤다** (약 220줄) — §7.3. 부족한 것: 1-2의 콘솔 쪽, 1-3의 화면. 완료 조건 테스트:
   - `TestConsoleDesignReviewTurns`: 턴 API에 `kind`가 있다. 정적 자원이 `review`/`revise` 턴을 사용자 말풍선 없이 시스템 표시로 그리고 `revise` text를 접는 배선이다.
   - `TestConsoleDesignDecision` 갱신: `등록 <id> r<n>`은 확인으로 가로채지 않고 일반 턴으로 간다. `초안삭제 r<n>`은 기존대로 영속 삭제다. 옛 표식 정리는 남는다.
   - `TestConsoleDesignRegister`: `/design/register`는 409이고 새 문구다.

   변경 허용 경로: `cmd/theora/console_design.go`, `cmd/theora/console_design_decisions.go`, `cmd/theora/console_design_decisions_test.go`, `cmd/theora/console_design_test.go`, `cmd/theora/console/design.js`, `cmd/theora/console/console.css`, `core/store/design_decisions.go`, `core/store/design_decisions_test.go`, `core/engine/designer_proposals_test.go`, `docs/core/design/17-11-console.md`. touches: `cmd/theora/console_design.go`, `cmd/theora/console_design_decisions.go`, `cmd/theora/console/design.js`, `cmd/theora/console/console.css`, `core/store/design_decisions.go`, `docs/core/design/17-11-console.md`. deps: `review-request`.

brief — 왜: 리뷰·반영 턴이 사용자 말로 보이면 안 되고, 콘솔의 등록 확인 문구 경로는 더 쓰이지 않는다. 무엇을: 턴 종류 표시, 등록 확인 문구와 콘솔 등록 본체 제거. 어떻게: 턴 API에 kind를 더하고 삭제 확인 경로와 옛 표식 정리만 남긴다.
