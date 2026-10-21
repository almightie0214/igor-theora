# edit_file의 edits가 상위 path를 기본 경로로 받는다 (edit-batch-path)

_revision 2 (2026-10-21): r1 PASS의 minor 반영 — 채운 경로의 `{tmp}` 해석·표시와 거부 메시지 내용을 적는다._

## 0. 결과

사용자 요청(2026-10-21): edit-batch 착륙 뒤 딥시크 구현 run을 보니 `edits` 호출의 39%가 상위 `path`를 같이 보내 거부된다. "edit_file에서 edits와 상위 path를 같이 받도록 고쳐줘. 항목에 path가 없으면 상위 path를 쓰고, 둘 다 있으면 같을 때만 허용."

- `edit_file`이 `edits`와 함께 상위 `path`를 받는다. 상위 `path`가 있으면 항목의 `path`는 생략할 수 있고, 생략한 항목은 상위 `path`를 쓴다. 항목에 `path`가 있으면 상위 `path`와 바이트가 같을 때만 허용하고 다르면 아무것도 적용하지 않고 `tool_error:`다.
- 상위 `path`가 없으면 지금처럼 모든 항목에 `path`가 있어야 한다. `edits`와 상위 `old`·`new`를 같이 쓰는 것, 항목의 추가 키·null·문자열 아닌 값, 1~20개 밖은 지금처럼 `tool_error:`다. 단일 `path`·`old`·`new` 호출은 바뀌지 않는다.
- 적용 순서·결과 형식·예산·첫 실패에서 멈춤은 그대로다. 채운 경로는 항목에 직접 쓴 경로와 똑같이 해석·표시한다(`{tmp}/a`를 상위 `path`로 쓰면 결과 머리는 지금처럼 `a: …`).
- 거부 메시지는 새 규칙을 설명한다: 항목 path는 상위 `path`가 있으면 생략할 수 있다, 상위 `old`·`new`는 `edits`와 같이 쓸 수 없다, 항목 path가 상위 `path`와 다르다. 정확한 문구는 계약이 아니다.
- 콘솔 로그의 요약·상세도 항목 경로가 비면 상위 `path`를 보인다.
- 확인:
  1. `go test ./core/agent -run '^TestFileTools$' -count=1` exit 0. `sequential edits`에 상위 `path`와 path 없는 항목·같은 path 항목이 섞인 호출이 순서대로 적용되는 경우가, `edit arguments`에 상위 `path`와 다른 항목 path·상위 `path`와 `old`를 같이 쓴 경우(파일 불변 `tool_error:`)가 들어 있다. 지금 코드에서는 앞의 경우가 실패한다.
  2. `go test ./cmd/theora -run '^TestConsoleLog$/^ConsoleLogEventDetail$' -count=1` exit 0. `checkConsoleBatchLog`에 상위 `path`와 path 없는 항목을 쓴 호출의 상세·요약이 그 경로를 보이는 경우가 들어 있다.
  3. 전체 검사는 gate가 한다.

### 관측 (2026-10-21, main 1b001c3b)

- edit-batch 착륙(c514e84e) 뒤 딥시크 구현 run 8368~8425의 `edits` 호출 109건 중 42건이 `edit_file requires path/old/new or edits, exclusively`로 거부됐다. 22건은 상위 `path` + 항목 `{old,new}`, 20건은 상위와 항목 양쪽에 같은 `path`였다. 거부 뒤 올바른 형식으로 다시 보내는 왕복이 run마다 반복되고, 몇 번 뒤에는 단일 edit으로 돌아간다. 배열 호출 109건 중 102건이 한 파일짜리다.

## 1. 부족한 것

- `core/agent/schema.go`의 `editFileArguments`가 `path`와 `edits`를 배타로 검사하고 항목의 키 집합을 정확히 `path`·`old`·`new`로 요구한다. schema의 `edits.items` required도 `path old new`다.
- `core/agent/tools.go`의 `executeToolObserved`가 항목을 그대로 `fileBatch`에 넘겨 빈 항목 path를 채우지 않는다.
- `cmd/theora/console_log_summary.go`의 `consoleEditCounts`와 `cmd/theora/console_log_detail.go`의 `consoleCallDetail`이 항목 path만 읽는다.
- DESIGN §7.3 tool 표(`docs/core/design/07-agent.md`)와 `roles/implementer/tools.md`가 배타·항목 path 필수를 적는다.

## 2. Task

**`edit-path` — edits가 상위 path를 기본 경로로 받는다** — §0 전부.

- `editFileArguments`: `old`·`new`는 `edits`와 배타(지금 규칙), `path`는 `edits`가 있을 때 선택이다. 항목 키 집합은 `old`·`new` 또는 `path`·`old`·`new`이며, 항목에 `path`가 없으면 상위 `path`가 있어야 하고, 둘 다 있으면 같아야 한다. 다른 검사는 그대로다.
- schema: `edits.items` required를 `old new`로, 설명에 "path may be given once at the top level for all items"를 더한다.
- `executeToolObserved`: 항목 path가 비면 `args.Path`를 쓴다.
- 콘솔 요약·상세: 항목 path가 비면 상위 path.
- DESIGN §7.3 `edit_file` 칸과 `roles/implementer/tools.md` 첫 줄을 새 규칙으로 고친다.
- 변경 허용 경로: `core/agent/schema.go`, `core/agent/tools.go`, `core/agent/contract_file_tools_test.go`, `cmd/theora/console_log_summary.go`, `cmd/theora/console_log_detail.go`, `cmd/theora/console_log_join_contract_test.go`, `docs/core/design/07-agent.md`, `roles/implementer/tools.md`.
- 리뷰 전 필수 검사: `go test ./core/agent -run '^TestFileTools$' -count=1`, `go test ./cmd/theora -run '^TestConsoleLog$/^ConsoleLogEventDetail$' -count=1`. 전체 검사는 gate가 한다.
- 읽을 DESIGN 절: §7.3의 tool 표, §7.4의 결과 예산.
