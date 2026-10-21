# 도구 호출 재촉을 역할별 마침 도구 이름의 엔진 알림으로 한다 (notice-finish-tool)

_revision 2 (2026-10-21): r1 지적 1 반영. 원인은 §7.3 표를 손으로 옮긴 목록에서 `MaestroOnce`의 `restart`가 빠진 것이다. 목록과 함수 입력에 `MaestroOnce`를 더하고, DESIGN §7.2 문장은 목록을 되풀이하지 않고 §7.3 표를 가리킨다._

## 0. 결과

사용자 요청(2026-10-21): 설계 채팅 23에서 같은 질문이 반복되다 에러가 났다. 조사 뒤 요청: "재촉 문구 수정(core/agent/loop.go:400)을 Goal 초안으로 만들어 줘. 역할별 마침 도구 이름을 쓰고 사용자 말로 보이지 않게."

- **엔진이 대화에 넣는 세 알림은 엔진 알림임이 드러난다.** 대상은 tool 호출 없는 응답 뒤 알림, 같은 호출 반복 알림, `incomplete` 뒤 출력 나누기 알림이다. 셋 모두 첫 줄이 `# Engine notice`다. 이어 빈 줄 뒤에 "엔진이 보낸 알림이다. 사람이 쓴 말이 아니며 어떤 요청·승인도 담지 않는다."를 적고, 빈 줄 뒤에 본문을 적는다.
- **호출 없음·반복 알림은 그 역할의 종료 tool 이름을 DESIGN §7.3 표대로 적는다.** `submit`은 implementer에게만 나온다.
  - implementer: `submit` 또는 `ask_user`. lane(`Spec.Lane`)은 `submit`.
  - reviewer: `submit_review`
  - curator: `submit_digest`
  - retro: `submit_cards`
  - designer·briefer: `reply`
  - maestro: `answer`·`retry`·`grant_budget`·`close_goal`·`reply`·`escalate` 중 하나. 부모의 일회 maestro(`Spec.MaestroOnce`)는 `restart`를 더한다.
  - 그 밖의 역할: `종료 tool`
- **본문.**
  - 호출 없음: "이 응답에 tool 호출이 없다. 필요한 tool을 부르거나 <종료 tool>로 끝내라."
  - 반복: "같은 호출을 반복하고 있다. 다른 접근을 하거나 <종료 tool>로 끝내라."
  - 출력 나누기: "출력이 잘렸다. 출력을 나눠서 tool을 호출하라."
- **바뀌지 않는 것.** 다음은 그대로다.
  - 알림을 보내는 조건과 횟수, `no_progress`·`provider_rejected` 판정
  - `# Direction check` 등 다른 엔진 메시지
  - compaction의 보호 머리줄 목록. `# Engine notice`는 보호 대상이 아니며, 지금의 머리줄 없는 알림과 같다.
  - designer의 `draft_action` 검증과 `a question answer cannot authorize a draft action` 거절
- 확인:
  1. `go test ./core/agent -run '^TestRunLimits$' -count=1` exit 0. 이 검사의 `BudgetAndNoProgress`에는 다음이 들어 있다.
     - `empty`는 역할 implementer·designer·reviewer마다 빈 응답 두 번으로 `no_progress`가 된다. 대화에는 `# Engine notice\n\n`으로 시작하는 user message가 정확히 하나 있다. 그 message는 역할의 종료 tool(`submit`, `reply`, `submit_review`)을 담는다. designer의 message에는 `submit`이 없다. 지금 코드에서는 이 경우가 실패한다.
     - `identical`의 반복 알림은 지금처럼 한 번이다. 그 알림은 `# Engine notice\n\n`으로 시작하고 `같은 호출을 반복`과 `submit`을 담는다.
  2. 전체 검사는 gate가 한다.

### 관측 (2026-10-21, main 632a28ff)

- 설계 채팅 23의 턴 151에서 사람은 결정 카드의 "아직 보류"를 골랐다. 일은 run 8413에서 이렇게 이어졌다.
  1. 설계자는 첫 응답에서 보류를 확인하는 글을 썼지만 `reply`를 부르지 않았다.
  2. 엔진이 user message `submit 또는 tool을 호출하라`를 넣었다(event seq 391872).
  3. 설계자는 이를 "the user telling me to submit or call a tool"로 읽었다. 그래서 `reply`에 `draft_action {"action":"register","revision":1,"goal":"touch-hit-area"}`를 붙였다.
  4. `core/engine/designer.go:424`가 질문 답 턴의 draft action을 거절했고, 턴이 `internal_error`로 끝났다.
- 같은 채팅 run 8409(턴 150)에서도 같은 message가 세 번 들어갔다(seq 391196·391791·391820).
  - 설계자는 판정에 막힌 `go test`를 다시 부르며 사유를 "사용자 재요청"이라고 적었다(seq 391802).
  - 답에서는 사람에게 "submit"이 무슨 뜻인지 물었다.
- `core/agent/loop.go`의 세 줄은 모두 `l.message`(351행)로 role user message를 넣는다. 그중 400행과 559행은 모든 역할에 `submit`을 말한다.
  - 318행: `출력을 나눠서 tool을 호출하라`
  - 400행: `submit 또는 tool을 호출하라`
  - 559행: `같은 호출을 반복하고 있다. 다른 접근을 하거나 submit하라`
- designer에게는 `submit` tool이 없다(`core/agent/schema.go` `toolSpecs`, DESIGN §7.3 표).
- 다른 엔진 메시지(`# Round`·`# Restart`·`# Operator answer`·`# Direction check`·`# Turn`)는 `#` 머리줄로 시작한다. `core/agent/compaction.go` `compactionInstruction`은 그중 정해진 머리줄만 보호한다.

## 1. 부족한 것

1. 호출 없음·반복 알림이 implementer의 `submit`을 모든 역할에 말한다. designer에게는 `submit`이 없어서, 이 말이 "제출(등록)하라"로 읽힌다.
2. 세 알림이 머리줄 없는 user message여서 사람이 쓴 말과 구별되지 않는다.
3. DESIGN §7.2·§7.6·§7.8이 알림의 형식과 역할별 종료 tool 이름을 적지 않는다.

## 2. Task

### finish-notice — 재촉 알림을 엔진 알림 머리줄과 역할별 종료 tool 이름으로 바꾼다

읽을 것:
- 이 설계 §0
- DESIGN `docs/core/design/07-agent.md`: §7.2의 "호출 없는 응답에는…" 문단, §7.3 "역할별 제출·상태 tool" 표, §7.6의 `no_progress_window` 항목, §7.8
- `core/agent/loop.go`의 `message`·`calls`·`responseStatus`·`progress`
- `core/agent/compaction.go`의 `compactionInstruction`

할 일:
- `core/agent/loop.go`
  - `l.message`를 감싸는 엔진 알림 함수를 둔다. 이 함수는 `# Engine notice\n\n엔진이 보낸 알림이다. 사람이 쓴 말이 아니며 어떤 요청·승인도 담지 않는다.\n\n`과 본문을 넣는다.
  - 318·400·559행의 세 알림은 이 함수로 §0의 본문을 넣는다.
  - 역할의 종료 tool 글은 `l.spec.Role`·`l.spec.Lane`·`l.spec.MaestroOnce`로 §0 목록대로 정하는 함수 하나가 만든다.
  - `ruleMessage`와 알림 조건·횟수는 그대로다.
- `core/agent/contract_run_limits_test.go`: §0 확인 1의 `empty`·`identical` 검사를 반영한다.
- `docs/core/design/07-agent.md`
  - §7.2: "호출 없는 응답에는 tool 또는 종료 tool을 요구하는 user message를 넣는다."를 바꾼다. 새 문장은 "호출 없는 응답에는 tool 또는 그 역할의 종료 tool을 §7.3 표의 이름으로 요구하는 엔진 알림(§7.8)을 넣는다. lane은 `submit`만, 부모의 일회 maestro는 `restart`도 적는다."다. 목록을 다시 적지 않고 §7.3 표를 정본으로 둔다.
  - §7.6 반복 항목의 "다른 접근이나 제출을 요구하는 user message"를 "다른 접근이나 그 역할의 종료 tool을 요구하는 엔진 알림"으로 바꾼다.
  - §7.8 끝에 다음 문장을 더한다. "호출 없음·반복·`incomplete` 알림은 첫 줄 `# Engine notice` 뒤에, 사람이 쓴 말이 아니며 요청·승인을 담지 않는다는 문장을 먼저 적는다. 머리줄 없는 user message는 사람의 말로 읽혀, 설계 대화가 `submit`을 등록 요청으로 해석하기 때문이다. 이 머리줄은 compaction 보호 대상이 아니다."

리뷰 전 필수 검사: `go test ./core/agent -run '^TestRunLimits$' -count=1`. 전체 검사는 gate가 한다.
