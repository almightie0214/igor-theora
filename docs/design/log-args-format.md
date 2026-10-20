# 로그 펼침에서 도구 인자를 JSON 대신 읽기 좋은 글로 보인다 (log-args-format)

## 0. 결과

사용자 요청(2026-10-20): Maestro `escalate` 행을 펼치면 인자가 들여쓴 JSON으로 나와 `reason`이 한 줄에 `\n` escape째 길게 이어진다. JSON이 아니라 형식을 갖춘 글로 보여야 한다.

- 로그 펼침(`/api/log/<goal>/<task>?event=<seq>`)에서 전용 표시가 없는 tool call(edit_file·write_file·run 외)은 인자 객체를 인자 순서대로 `키: 값` 줄로 보인다. 문자열 값은 escape 없이 원문 그대로이며 여러 줄 문자열은 `키:` 다음 줄부터 보인다. 문자열이 아닌 값은 들여쓴 JSON이다. 키 사이는 빈 줄 하나다.
- 인자가 JSON 객체가 아니거나 깨졌으면 지금처럼 원문(가능하면 들여쓴 JSON)이다. 정보는 잃지 않는다.
- 로그 행 요약에서 `escalate`는 `<to> · <reason 첫 줄>`이다. 다른 처음 보는 도구의 요약은 지금처럼 인자 원문이다.
- 확인: `escalate` 펼침이 `to: human`과 `reason:` 다음 줄의 여러 줄 원문을 보이고, `read_file` 펼침이 `path: a`이며, 객체가 아닌 인자는 원문이고, `escalate` 요약이 `human · <첫 줄>`이다.

### 관측 (2026-10-20, main 9ee6fb59)

- chat-unify/chat-run Maestro run 15:02:50 `escalate` 행: 요약 `{"to":"human","reason":"1. ...`, 펼침 `{\n  "to": "human",\n  "reason": "1. ... \n2. ..."\n}`로 reason 전체가 가로 스크롤 한 줄이었다.
- `consoleCallDetail`(`cmd/theora/console_log_detail.go`)의 default가 `consolePretty(raw)`(json.Indent)이고, `consoleArgsSummary`(`console_log_summary.go`)에 `escalate` 경우가 없어 원문 JSON이 요약이 된다.

## 1. 부족한 것

1. 펼침의 일반 tool call 인자가 JSON 문자열 escape로 보여 여러 줄 글을 읽을 수 없다.
2. `escalate` 행 요약이 인자 JSON 원문이다.

## 2. Task

### log-args-format — 일반 tool call 인자를 `키: 값` 글로 펼치고 escalate 요약을 붙인다

읽을 것: 본 설계 §0~2, DESIGN §18.6 "로그 전달과 표현"(`docs/core/design/18-console.md`)의 tool call/result 문단과 펼침 문단.

- `cmd/theora/console_log_detail.go` `consoleCallDetail`: `consoleToolArgs` 구조체 해독은 전용 표시가 있는 edit_file·write_file·run에서만 하고(그 셋의 해독 실패는 지금처럼 `consolePretty(raw)`), 그 밖의 도구는 구조체 해독 없이 곧바로 다음 규칙을 쓴다. 인자를 `json.Decoder` 토큰으로 최상위 객체 키 순서대로 읽어 각 값을 `json.RawMessage`로 받는다. 문자열이면 원문, 아니면 `consolePretty`. 한 줄 문자열은 `키: 값`, 여러 줄 문자열이나 여러 줄 JSON은 `키:\n값`, 키 사이는 `\n\n`. 최상위가 객체가 아니거나 해독이 실패하면 지금처럼 `consolePretty(raw)`다.
- `cmd/theora/console_log_summary.go`: `consoleToolArgs`에 `Reason string`을 더하고 `consoleArgsSummary`에 `case "escalate": text = args.To + " · " + reason 첫 줄`을 더한다.
- 생산 변경 예상: Go 약 20~30줄. 새 API·설정·저장은 없다.

테스트:
- `cmd/theora/console_log_join_contract_test.go` `testConsoleDetailText`의 표에서 `read_file` 기대값을 `path: a`로 바꾸고, `escalate`(`{"to":"human","reason":"1. a\n2. b"}` → `to: human\n\nreason:\n1. a\n2. b`)와 객체가 아닌 인자(`[1]` → `[\n  1\n]`) 사례와, `consoleToolArgs` 필드와 이름이 겹치지만 형이 다른 일반 도구 인자(`{"content":{"x":1},"text":"a\nb"}` → `content:\n{\n  "x": 1\n}\n\ntext:\na\nb`) 사례를 더한다. `cmd/theora/console_contract_test.go`의 요약 표(`submit_review` 사례가 있는 표)에 `escalate` 요약 `human · 1. a` 사례를 더한다. 새 테스트 함수와 TESTS.md 항목은 만들지 않는다(기존 ConsoleLog 계약 안).
- 전체 검사는 gate가 한다.

DESIGN (`docs/core/design/18-console.md` §18.6):
- tool call/result 문단의 "깨진 인자·알 수 없는 verdict·처음 보는 도구는 인자 원문을 남겨 정보를 잃지 않는다." 앞에 "`escalate`는 `<to> · <reason 첫 줄>`이다."를 더한다.
- 펼침 문단에 "전용 표시가 없는 tool call 인자 객체는 인자 순서대로 `키: 값` 줄로 보이며 문자열은 escape 없이, 여러 줄 값은 다음 줄부터 보인다. 문자열이 아닌 값은 들여쓴 JSON이고 객체가 아니거나 깨진 인자는 원문(가능하면 들여쓴 JSON)이다."를 더한다.

변경 허용 경로:
- `cmd/theora/console_log_detail.go`
- `cmd/theora/console_log_summary.go`
- `cmd/theora/console_log_join_contract_test.go`
- `cmd/theora/console_contract_test.go`
- `docs/core/design/18-console.md`

touches: `cmd/theora/console_log_detail.go`, `cmd/theora/console_log_summary.go`, `cmd/theora/console_log_join_contract_test.go`, `cmd/theora/console_contract_test.go`, `docs/core/design/18-console.md`. deps: 없음.
