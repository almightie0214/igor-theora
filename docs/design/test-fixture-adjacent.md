# 콘솔 테스트 fixture도 §3.5 준비 변경으로 고친다 (test-fixture-adjacent)

## 0. 결과

사용자 요청(2026-10-22): "§3.5 규칙 1을 Go 테스트가 실행하는 .mjs/.js fixture까지 넓히는 Goal 초안을 써서 리뷰 받아 와."

계기: 2026-10-21~22에 같은 이유의 사람 넘김이 반복됐다. T-792(`table-unify/table-frame`)는 `console_board_columns_test.mjs`, T-794(`table-unify/detail-tables`)는 `console_project_route_test.mjs`의 준비 부분이 그 Task의 의도된 계약 변경으로 깨졌는데, DESIGN §3.5 규칙 1이 `_test.go`만 덮어 Maestro가 범위를 넓히지 못하고 사람에게 넘겼다. 콘솔 화면 검사는 대부분 Go 계약 테스트가 Node로 실행하는 `cmd/theora/*_test.mjs`로 옮겨져 있으므로(`browser_contract_test.go`의 `runConsoleBrowser`), 콘솔 계약을 바꾸는 Task마다 같은 질문이 생긴다.

결과로 바꿀 것:

- **§3.5 규칙 1의 "기존 테스트"는 `_test.go`와 Go 테스트가 실행하는 `_test.mjs`·`_test.js` 파일이다.** 이 Task의 의도된 계약 변경 때문에 실패하는 기존 테스트 파일은 패키지와 무관하게 준비(fixture·setup·입력·fake 응답·DOM 파서·선택자)만 묻지 않고 고친다. 단언·기대값·timeout은 spec이 그 동작을 바꾸는 경우가 아니면 바꾸지 않고 TESTS.md 계약 테스트를 지우거나 건너뛰지 않는다는 제한은 그대로다.
- **packet의 기계 분류도 같은 파일을 `test`로 본다.** `core/agent/packet.go`의 `outsideKind`는 정규화한 경로가 `_test.go`·`_test.mjs`·`_test.js`로 끝나면 `test`다. `packetProduction`도 이 세 접미사를 생산 파일로 세지 않는다. 그 밖의 분류(`same-dir`·`other`)와 rule 대조(`test`는 1 또는 같은 디렉터리 2a)는 바꾸지 않는다.
- 이름 규칙으로만 가른다. 테스트만 import하는 `restart_dom.mjs`·`rows_dom.mjs` 같은 보조 모듈은 이 규칙에 들지 않고 지금처럼 `other`다(필요한 Task가 allowed에 적는다). 실행 여부를 추적하는 분석은 하지 않는다.
- 같은 규칙을 읽는 역할 계약과 문서를 맞춘다: DESIGN §3.5 규칙 1, §7.7 분류 문장, implementer 계약의 §3.5 문단. reviewer 계약·REVIEW-PROTOCOL은 "기존 테스트"·`test` 분류로 이미 일반적으로 적혀 있어 고치지 않는다. Maestro 계약 (d)(ii)는 경로 확장 규칙이라 고치지 않는다.
- 확인:
  1. `go test ./core/agent -run '^TestPacket$' -count=1` exit 0. `TestPacket`에 새 시나리오를 더해, allowed가 `cmd/theora/console/views.js`인 packet에서 범위 밖 파일 `cmd/theora/console_x_test.mjs`(adjacent rule 1)가 `[test] — rule 1: <reason>`, `cmd/theora/y_test.js`(근거 없음)가 `[test] — 근거 없음`, `cmd/theora/rows_dom.mjs`가 `[other]`, `cmd/theora/console/table.js`가 `[same-dir]`, `core/a_test.go`가 `[test]`로 표시되는지 단언한다. 또 allowed가 `cmd/theora/console_x_test.mjs`·`cmd/theora/y_test.js`뿐인 packet에서 범위 밖 `cmd/theora/z.go`가 `[same-dir]`가 아니라 `[other]`인지 단언한다(테스트 파일은 생산 파일로 세지 않음).
  2. 착륙 뒤 운영자: 콘솔 계약을 바꾸는 다음 Task에서 기존 `_test.mjs` 준비 수정이 사람 넘김 없이 submit `adjacent` rule 1로 리뷰를 통과하는지 본다. gate가 아니다.
  3. 전체 검사는 gate가 한다.

## 1. 부족한 것

- 1-1. DESIGN §3.5 규칙 1(`docs/core/design/03-budgets.md:85`)이 "기존 `_test.go`"만 적는다.
- 1-2. `core/agent/packet.go:147` `outsideKind`와 `:160` `packetProduction`이 `_test.go` 접미사만 테스트로 본다. 그래서 `_test.mjs`는 `other`로 분류되어 rule 1이 `§3.5 밖`으로 표시된다.
- 1-3. DESIGN §7.7 분류 문장(`docs/core/design/07-agent.md:149`)이 "`_test.go` 파일이면 `test`"라고 적는다.
- 1-4. implementer 계약(`roles/implementer/agent.md:55`)이 "(1) An existing _test.go in any package"라고 적는다.
- 1-5. `TestPacket`(`core/agent/contract_packet_test.go`)에 범위 밖 파일 분류 시나리오가 없고, TESTS.md Packet 계약(`docs/core/TESTS.md:20`)이 분류를 적지 않는다.

## 2. Task

**`fixture-adjacent` — Go 테스트가 실행하는 _test.mjs·_test.js도 §3.5 테스트 준비 변경으로 고친다** — §0 전부. 부족한 것 1-1~1-5.

- `core/agent/packet.go`: 테스트 파일 판별을 `_test.go`·`_test.mjs`·`_test.js` 접미사 하나의 함수로 두고 `outsideKind`와 `packetProduction`이 그 함수를 쓴다. 다른 분류·대조 규칙은 바꾸지 않는다.
- `core/agent/contract_packet_test.go`: `TestPacket`에 §0 확인 1의 분류 시나리오를 더한다. 새 테스트 함수는 만들지 않는다.
- `docs/core/design/03-budgets.md` §3.5 규칙 1: "기존 `_test.go`"를 "기존 테스트 파일(`_test.go`와 Go 테스트가 실행하는 `_test.mjs`·`_test.js`)"로, 준비 예시에 "DOM 파서·선택자"를 더한다. 나머지 문장은 그대로다.
- `docs/core/design/07-agent.md` 149행: "`_test.go` 파일이면 `test`"를 "`_test.go`·`_test.mjs`·`_test.js` 파일이면 `test`"로 고친다.
- `roles/implementer/agent.md` 55행: "(1) An existing _test.go in any package"를 "(1) An existing test file in any package (_test.go, or a _test.mjs/_test.js run by a Go test)"로, 준비 예시에 "DOM parsing, selectors"를 더한다.
- `docs/core/TESTS.md` 20행 Packet 계약 끝에 "범위 밖 파일은 `_test.go`·`_test.mjs`·`_test.js`를 test로, allowed 생산 파일과 같은 디렉터리를 same-dir로, 나머지를 other로 분류해 §3.5 근거와 대조한다."를 더하고 근거 절에 §3.5를 더한다.
- 변경 허용 경로: `core/agent/packet.go`, `core/agent/contract_packet_test.go`, `docs/core/design/03-budgets.md`, `docs/core/design/07-agent.md`, `roles/implementer/agent.md`, `docs/core/TESTS.md`.
- touches: 위와 같다.
- 리뷰 전 필수 검사: `go test ./core/agent -run '^TestPacket$' -count=1`. 전체 검사는 gate가 한다.
- 읽을 DESIGN 절: §3.5(`03-budgets.md` 81~87행), §7.7의 범위 밖 분류(`07-agent.md` 145~151행), §3.3 테스트 규칙.
- deps: 없음.
- 엔진 자기 변경: packet 분류 한 함수만 바뀌므로 착륙·재빌드 전후 모두 엔진이 동작한다. 재빌드 전 시작한 리뷰는 옛 분류를 쓴다.

## 3. 착륙 뒤 운영자 확인

- §0 확인 2. 관찰은 `.theora/evidence/test-fixture-adjacent/`에 남긴다.
