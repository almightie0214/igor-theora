# 도구 없이 쓴 채팅 답을 그대로 답으로 받는다 (text-reply)

설계·비서 대화(designer)와 브리핑(briefer)에서 모델이 tool 호출 없이 글만 쓴 응답은 사람에게 하는 답이다. 엔진은 그 글을 버리고 `reply`를 다시 요구하지 않고, 그 글을 `reply`의 `text`로 받아 run을 끝낸다. 그래서 화면에 남는 답과 다음 턴 문맥에 들어가는 답이 모델이 실제로 쓴 글과 같다.

## 0. 결과

사용자 요청(2026-10-25, 이 운영 세션): "T-997도 72번 채팅방에서 분석했는데 대응이 안되네" → 원인 보고 뒤 "그렇게 해"(tool 호출 없이 쓴 채팅 답을 reply로 받는 수정 Goal 초안).

관측(2026-10-25, 비서 대화 72 `T-997 넘김 분석`):

- 첫 턴 run 11644의 마지막 본 응답 하나가 분석 전체와 지시 전문(`["theora","task","tell","landing-check/look-tool","…"]`)을 tool 호출 없는 assistant message로 썼다. 이 글은 `design_stream`의 commentary로만 흘렀다.
- 엔진은 `loop.calls`의 호출 없음 알림("이 응답에 tool 호출이 없다. 필요한 tool을 부르거나 `reply`로 끝내라.")을 넣었다. 모델은 `reply`에 요약만 쓰고 "지시 전문은 바로 앞 답에 그대로 적어 두었습니다"라고 했다.
- `design_turns.answer`에는 `reply` 글만 저장된다. 다음 턴의 `# Conversation`(DESIGN §20)도 그 답만 싣는다. 그래서 턴 438의 모델은 "앞서 드린 지시 전문이 이번 대화 기록에 없어서" 지시를 다시 썼다.
- 사람이 "응"이라고 답한 턴 439에서 모델이 다시 쓴 지시로 `run theora task tell`을 불렀다. 행동 판정은 이를 off_request 0.54로 막았다. Maestro는 아무것도 받지 못했다. 운영 세션이 그 argv를 직접 보냈다.
  - 판정기(`reviewAssistant`)는 현재 턴 글(`응`)과 실행할 행동만 받고 이전 답은 받지 않는다. 그래서 거절 이유는 확인하지 못했다. 사람이 본 적 없는 긴 문장이었다는 것은 추정이다.
  - 이 Goal은 답이 사라지고 다시 쓰이는 일을 없앤다. 짧은 동의 뒤의 행동 판정이 통과하는지는 보장하지 않으며 판정기는 바꾸지 않는다.
- 대화 71(`T-998 넘김 분석`)도 같은 식으로 전문이 사라졌다. 그때는 판정이 통과시켜서 보내졌다.
- 측정(같은 날, 프로젝트 DB의 설계·비서 run 430개, events 읽기 전용): tool 호출 없이 assistant 글만 있는 completed 본 응답이 45번 있었다. 45번 모두 사람에게 하는 마지막 답이었다.
  - 43번은 알림 뒤 다음 응답이 `reply` 하나였다. 그중 40번은 같은 답을 비슷한 길이로 한 번 더 썼고, 3번은 절반 아래 길이로 줄였다. 12번은 사라진 글을 "앞 답"·"위" 같은 말로 가리켰다.
  - 2번(대화 23의 run 8409)은 알림 뒤 tool을 다시 불렀다. 그때 알림은 `submit` 문구였고, 설계자가 이를 사람의 말로 오해한 경우다(notice-finish-tool의 관측). 두 글 모두 사람에게 하는 완성된 답이었다.
  - 글이 없는 completed 응답은 0번이었다.

결과:

- **글만 있는 응답이 답이다.** 종료 tool이 `reply` 하나인 역할(§7.3 표의 designer 대화·briefer)에서 completed 응답에 function_call이 없고 assistant message 글이 공백이 아니면, 엔진은 그 글을 `text`로 한 `reply`가 성공한 것으로 보고 run을 끝낸다. 결과는 지금 `reply` tool의 결과와 같다(`Result.Kind = "reply"`, `MaestroResult{Action: "reply", Text}`). 결정 카드(`decision`)와 초안 행동(`draft_action`)은 없다.
  - 한 응답에 assistant message가 여러 개면 순서대로 빈 줄 하나로 잇는다. thinking·reasoning 항목은 글에 넣지 않는다.
  - 그래서 엔진 알림이 들어가지 않고 `empty` 수도 늘지 않는다.
- **바뀌지 않는 것.**
  - 글이 없는(또는 공백뿐인) 호출 없는 응답은 지금처럼 엔진 알림을 넣는다. 연속 두 번이면 `no_progress`다.
  - implementer·reviewer·cause·curator·retro·checker·maestro는 지금 그대로다. 이 역할들의 종료 tool은 사람에게 하는 답이 아니거나(maestro의 `reply`는 판단 기록이다) `reply`가 아니다.
  - `incomplete`·`failed` 응답 처리, `reply` tool 경로와 그 검증, `design_stream`(글은 지금처럼 commentary로 흐른다), 엔진의 답 저장·문맥·재시작 이어 가기는 바꾸지 않는다. 엔진은 `Result`만 보므로 tool로 온 답과 글로 온 답을 구별하지 않는다.
- DESIGN §7.2의 호출 없는 응답 문단과 §7.3 표의 briefer·designer `reply` 행이 이 규칙을 적는다. TESTS.md `RunLimits` 줄도 고친다.

확인 방법:

- 리뷰 전 필수: `go test ./core/agent -run '^TestRunLimits$' -count=1` exit 0. 이 검사의 `BudgetAndNoProgress`에 `text` 경우를 더한다.
  - designer·briefer: 응답 하나(`message`/`assistant`, 글 "답입니다")로 run이 오류 없이 끝나고, `Result.Kind`가 `reply`, `Result.Maestro.Text`가 "답입니다", 요청 수가 1, 대화에 엔진 알림이 없다. assistant message 두 개("첫째", "둘째")인 응답은 `Text`가 "첫째\n\n둘째"다. 지금 코드에서는 이 경우가 실패한다. 알림 뒤 두 번째 요청에서 test provider의 응답이 소진되어(`queuedProvider.Complete`의 `response queue exhausted`) `internal_error`로 끝나기 때문이다.
  - implementer·maestro: 같은 글 응답 두 번으로 지금처럼 `no_progress`이고 엔진 알림이 하나다.
  - 공백뿐인 글의 designer 응답 두 번은 `no_progress`다.
  - 기존 `empty` 경우는 그대로 통과한다.
- 전체 검사는 gate가 한다.
- 착륙 뒤 운영자 관측(`.theora/evidence/text-reply/`): 엔진 재시작 뒤 다음 넘김 분석 대화 하나에서, 마지막 응답이 tool 없이 글로 끝났다면 그 글이 저장 답과 같고 그 run에 `tool 호출이 없다` 알림이 없는지 events로 확인한다. 같은 측정 스크립트로 착륙 뒤 설계 run의 글만 있는 응답 다음에 `reply` 응답이 오지 않는지 센다.

## 1. 부족한 것

1. 호출 없는 응답은 역할과 글 유무를 보지 않고 모두 진전 없음으로 본다(`loop.calls`). 그래서 designer·briefer가 글로 쓴 답이 결과에 들어가지 않는다. 화면 답과 다음 턴 문맥에서 빠지고, 같은 답을 `reply`로 다시 쓰는 출력 비용이 든다.
2. DESIGN §7.2·§7.3이 글로 쓴 답을 다루지 않는다. TESTS.md `RunLimits`도 이 경우를 적지 않는다.

## 2. 설계

- `core/agent/loop.go` `calls`: 호출이 하나도 없을 때 `l.empty++` 앞에서, 역할이 designer 또는 briefer이고(`finishTools`가 `` `reply` ``를 돌려주는 두 역할과 같은 집합) 응답 items의 assistant message 글을 이은 값이 공백이 아니면 `l.result.Kind = "reply"`, `l.result.Maestro = &MaestroResult{Action: "reply", Text: text}`로 두고 `true, nil`을 돌려준다. `calls`는 completed 응답에만 불리므로 상태 검사는 더하지 않는다. 대화 항목은 지금처럼 응답 그대로 둔다.
- `docs/core/design/07-agent.md`: §7.2 문단 "호출 없는 응답에는 …" 앞에 "종료 tool이 `reply` 하나인 역할(designer 대화·briefer)은 assistant 글이 있는 호출 없는 응답을 그 글의 `reply`로 끝낸다. 결정 카드·초안 행동은 없다. 모델이 사람에게 쓴 답을 버리면 화면·다음 문맥에서 빠지고 같은 답을 다시 쓰게 되기 때문이다. 그 밖의 역할과 글 없는 응답에는 …"으로 적는다. §7.3 표의 briefer·designer `reply` 행에 "호출 없는 글 응답도 같은 `reply`다(§7.2)"를 더한다.
- `docs/core/TESTS.md` `RunLimits` 줄: "… 무진전·거부 한도를 적용하고, reply 역할의 호출 없는 글 응답은 답으로 끝내며, provider 실패 …"로 고친다.

## 3. 하지 않는 것

- 역할 계약·skill의 "reply로 끝낸다" 안내는 그대로 둔다. 모델이 `reply`를 부르면 결정 카드·초안 행동을 쓸 수 있고, 글로 끝내도 이제 답이 버려지지 않는다.
- 작업 기록의 commentary와 답에 같은 글이 함께 보이는 것은 지금 `reply` 경로와 같아서 이 Goal에서 다루지 않는다.
- 이미 저장된 대화 71·72의 답은 고치지 않는다.

## 4. Task

### text-reply

부족한 것 1–2. 변경 허용 경로:

- `core/agent/loop.go`
- `core/agent/contract_run_limits_test.go`
- `docs/core/design/07-agent.md`
- `docs/core/TESTS.md`

읽을 절: DESIGN §7.2, §7.3 표, §20의 새 일반 입력 packet(`# Conversation`). 완료 조건: `TestRunLimits`(core/agent)가 통과한다. 생산 코드는 약 15줄로 본다.
