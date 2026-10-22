# 파일 읽기 실패가 다음 호출에서 바로 풀리게 한다 (read-miss)

## 0. 결과

**원래 요청 (사용자, 2026-10-22)**
- T-826 리뷰 run 로그 캡처(`read_file failed: The system cannot find the file specified.` 두 줄, `paths requires 1 through 20 files and no offset or limit` 한 줄)를 보고: "여기서만의 문제는 아닌것 같아. 파일 읽기를 실패하는걸 꽤 본 것 같은데, 왜 저러는거야?"
- 원인 설명을 듣고: "64건 뿐이라 그대로 둬도 되는게 아니라 문제가 있으면 그냥 고쳐버리자고."
- 설계 리뷰 중: "지적사항은 항상 원인을 파악해서 근본적으로 해결하도록 해. 지적사항만 좁게 수정하는건 안좋아."

**계기 (직접 잰 관찰, 2026-10-22 운영 DB `events`, run 5152 이후 = 2026-10-15 이후)**
- read_file 호출 중 결과에 `tool_error`가 든 비율: review 409/5,821(7.0%), goal_review 51/837(6.1%), design_review 17/311(5.5%), implement 449/16,623(2.7%). 오류 종류는 not found 707건, paths+offset/limit 거부 64건이 대부분이다.
- not found는 모델이 경로를 짐작한 것이다. 자주 나온 없는 경로: 루트 `DESIGN.md`, `docs/core/design/01-overview.md`·`03-rules.md`·`01-principles.md`·`01-purpose.md`·`03-budget.md`·`03-code.md`. 실제 이름은 `01-scope.md`·`03-budgets.md`다.
  - 원인 1 — 문서가 실제 경로를 주지 않는다. 리뷰어 계약(`roles/reviewer/theora.md`)은 "DESIGN.md is an index to docs/core/design/"라고 쓰고, `docs/core/REVIEW-PROTOCOL.md` 4행·`docs/core/OPERATOR-BRIEF.md` 17행은 `DESIGN.md`를 문서 기준 상대 링크로 가리킨다. 모델은 이를 저장소 루트 `DESIGN.md`로 읽는다. 절 번호(§3)만 보고 파일 이름을 짓는다.
  - 원인 2 — 실패 결과가 고칠 정보를 주지 않는다. `core/agent/tools.go`의 `toolFailure`가 `os.PathError`에서 경로를 떼어 `read_file failed: The system cannot find the file specified.`만 남긴다. paths 배치에서는 어느 파일이 없는지 순서로만 알 수 있고, 맞는 이름도 알 수 없어 다음 호출도 짐작이다.
- paths+limit 거부의 원인은 스키마와 검사가 어긋난 것이다. 스키마는 `paths` 옆에 `offset`·`limit`을 그대로 광고하고 금지는 설명 문장에만 있다(`core/agent/schema.go` 19행). T-826 run 9226은 `{"paths":[4개],"limit":2000}`을 보냈고 거부된 뒤 같은 4개를 limit 없이 다시 보냈다. 한 번에 왕복 1회와 그때까지의 입력(27k~41k 토큰)이 더 든다.
- 콘솔 로그가 일부 실패를 전체 실패처럼 보이는 원인은 엔진이 항목별 결과를 기록하지 않아 화면이 출력 글자만 보기 때문이다. 결과 요약은 첫 `tool_error` 줄을 그대로 쓰고(`cmd/theora/console_log_summary.go`의 `consoleResultSummary`), 호출 요약은 `paths`를 읽지 않아 대상이 비거나 `:1-2000`만 남는다(`consoleArgsSummary`). T-826 첫 행은 4개 중 3개를 읽었는데 대상 없이 실패 문장만 보였다. 출력 글자에서 배치 구조를 다시 추론하면 파일 본문·run 출력과 구별할 수 없다(설계 리뷰 r1~r3에서 반례가 계속 나왔다). 그래서 항목 수와 실패 수는 그것을 아는 엔진이 기록한다.
- `list_dir` 순서가 정해져 있지 않다(`listTool`은 `ReadDir(-1)` 순서 그대로). 모델에게 주는 목록과 오류 안의 목록이 플랫폼마다 다를 수 있다.

**결과 (관찰할 상태)**
- **역할 문서가 실제 경로를 쓴다.** `roles/reviewer/theora.md`는 `docs/core/DESIGN.md`라고 쓰고, `docs/core/REVIEW-PROTOCOL.md` 4행·33행과 `docs/core/OPERATOR-BRIEF.md` 17행은 표시 글자를 `docs/core/DESIGN.md`로 쓴다(링크 대상은 그대로). REVIEW-PROTOCOL 33행에 "절 §N의 파일 이름은 `docs/core/DESIGN.md` 목차에 있다. 이름을 짐작하지 말고 목차나 `list_dir docs/core/design`으로 확인한다"를 더한다.
- **없는 경로는 이름과 고칠 곳을 함께 알린다.** read_file·list_dir·edit_file·delete_file가 대상이 없어서 실패하면 결과 한 줄이 `tool_error: not found: <경로>; <dir> has <이름 배열>`이다. 경로·dir·이름은 모두 JSON 문자열로 쓴다(`encoding/json`, HTML 이스케이프 없음). 그래서 쉼표·따옴표·제어 문자가 든 이름도 한 줄로 남고, 목록의 경계가 분명하다. `<경로>`는 인자로 받은 글자 그대로다. `<dir>`은 대상의 가장 가까운 존재하는 상위 **디렉터리**(작업 루트 상대, `/` 구분, `/`로 끝남, 루트는 `./`)다. `<이름 배열>`은 그 디렉터리의 list_dir 이름 목록(아래 정렬 규칙, 디렉터리는 `/` 붙임)을 이름 단위로 앞 100개까지 담은 JSON 배열이고, 더 있으면 뒤에 ` and <N> more`를 붙인다. 예: `tool_error: not found: "docs/core/design/03-rules.md"; "docs/core/design/" has ["00-principles.md","01-scope.md","02-dependencies.md","03-budgets.md",…]`. `{tmp}` 경로는 run 임시 디렉터리를 루트로 같은 형식이며 dir 앞에 `{tmp}/`를 붙인다. 상위 디렉터리를 찾거나 목록을 읽다가 실패하면(예: Linux에서 탐색만 되고 읽기가 안 되는 디렉터리) `; … has …` 부분 없이 `tool_error: not found: <경로>`만 남긴다. 안내는 원래 not-found 판정을 바꾸지 않는 덧붙임이므로 결과는 그대로 tool_error이고 tool_denied 횟수에 세지 않는다. 다른 오류(경계 거부·바이너리·인자 오류·권한)와 write_file의 문장은 바꾸지 않는다.
- **list_dir는 이름 바이트 순이고 한 줄에 한 이름이다.** 이름 목록(디렉터리는 `/` 붙임)을 바이트 순으로 정렬한다. 제어 문자(`unicode.IsControl`)가 든 이름은 그 줄을 JSON 문자열로 써서 줄바꿈이 든 이름이 두 줄로 갈라지지 않게 한다. 나머지 이름은 지금처럼 그대로다. 오류 안내의 이름 배열도 같은 이름 목록(문자열 결합 전)에서 만든다.
- **paths에도 offset·limit을 쓴다.** read_file의 `paths`와 함께 준 `offset`·`limit`은 각 파일에 같은 값으로 적용한다. 범위 검사(`offset` 음수, `limit` 음수·2,000 초과)는 단일 path와 같고 실패는 그 파일 자리의 `tool_error` 한 줄이다. 스키마 설명도 같은 규칙을 쓴다. `path`·`paths` 배타, 1–20개, 64 KiB 나누기 규칙은 그대로다.
- **엔진이 배치 결과의 항목 수와 실패 수를 기록한다.** read_file `paths`·edit_file `edits` 호출의 `tool_result` event payload에 `"items":<항목 수>,"failed":<tool_error·tool_denied로 끝난 항목 수>`를 더한다(`not applied`·`not read` 항목은 실패가 아니다). 단일 호출과 다른 tool의 payload는 그대로다. 모델에게 보내는 function_call_output 본문과 대화 복원(`EventItems`)은 바뀌지 않는다.
- **콘솔 로그는 기록된 값만 읽는다.** 결과 요약은 payload의 `failed`가 1 이상이고 `items`보다 작으면 `실패 <failed>/<items> · <첫 tool_error·tool_denied 줄>`(tone error)이다. 그 밖(필드가 없는 결과, 전부 실패, 실패 없음)은 지금 규칙 그대로이며 출력 글자에서 배치 구조를 추론하지 않는다. read_file 호출 행 대상은 `paths`가 있으면 edit_file 배치와 같은 방식으로 중복 없는 경로를 `, `로 잇고, offset·limit이 있으면 지금의 범위 표기를 붙인다.

**확인 방법**
- **리뷰 전 필수** (담당: Task 구현자, 환경: attempt worktree의 엔진 candidate gate)
  - 명령: `go test ./core/agent -run '^(TestFileTools|TestAgentLoop)$' -count=1`, `go test ./cmd/theora -run '^TestConsoleLog$' -count=1` exit 0. designer가 2026-10-22 main 9194e110에서 `TestFileTools`·`TestConsoleLog`를 그대로 실행해 둘 다 exit 0을 확인했다.
  - 단언할 내용:
    1. FileTools: worktree에 `docs/b.md`·`docs/a/`·`docs/x, y.md`가 있을 때 `read_file {"path":"docs/c.md"}` → 정확히 `tool_error: not found: "docs/c.md"; "docs/" has ["a/","b.md","x, y.md"]`. 중첩 누락 `{"path":"docs/q/y/z.md"}` → `; "docs/" has ["a/","b.md","x, y.md"]`, 상위가 모두 없는 `{"path":"q/y.md"}` → `; "./" has [`로 루트 목록. `{tmp}/q/r.md`(run 임시 디렉터리에 `p.md`) → `tool_error: not found: "{tmp}/q/r.md"; "{tmp}/" has ["p.md"]`. `edit_file`·`delete_file`·`list_dir`의 없는 대상도 같은 형식. 기존 배치 표(`paths: a, b, missing`)의 셋째 항목이 `tool_error: not found: "missing"; "./" has [`로 시작하고 줄바꿈이 없다. 101개 이름의 디렉터리는 `] and 1 more`로 끝나고 배열 원소는 100개다. `list_dir`는 만든 순서와 무관하게 바이트 순이다. 제어 문자 이름은 Windows에서 만들 수 없으므로 list_dir 줄 표시는 그 줄을 만드는 함수에 `c\nd`를 넣어 `"c\nd"`(JSON 문자열)가 나오는지, `b.md`는 그대로인지 표로 확인한다. 모든 글자는 Windows·Linux gate에서 같다. 목록 읽기 실패 시 안내를 빼는 분기는 양쪽 플랫폼에서 같은 fixture를 만들 수 없어(§3.2 플랫폼 분기 금지) 테스트하지 않고 리뷰가 코드로 확인한다.
    2. FileTools: `read_file {"paths":["a","b"],"offset":2,"limit":1}`이 두 파일 각각 `showing 2-2`다. 잘못된 인자 표의 `{"paths":["text"],"limit":0}`·`{"paths":["text"],"offset":0}` 두 줄을 빼고 `{"paths":["text"],"limit":2001}`을 넣는다(결과가 `tool_error: `로 시작).
    3. AgentLoop: 한 run에서 `read_file {"paths":["a","missing"]}`과 `edit_file` 두 항목 중 첫 항목 실패를 호출하면 저장된 `tool_result` payload가 각각 `items 2, failed 1`이고, 단일 `read_file {"path":"a"}`의 payload에는 `items`·`failed` 키가 없다. 모델 요청에 실린 function_call_output은 지금과 같다.
    4. ConsoleLog(`caseConsoleLogSummaries`·`checkConsoleBatchLog` 표): 호출 `read_file {"paths":["a.md","b.md","a.md"]}` 대상 `a.md, b.md`, `{"paths":["a.md"],"limit":50}` → `a.md:1-50`. 결과 `{"output":"a.md: 1 lines, showing 1-1\n1: x\n\ntool_error: not found: \"b.md\"; \"./\" has [\"a.md\"]","items":2,"failed":1}` → `실패 1/2 · tool_error: not found: "b.md"; "./" has ["a.md"]`, tone error. `checkConsoleBatchLog`의 기존 두 edit 결과 행은 `items 4, failed 2` → `실패 2/4 · <failure>`, `items 3, failed 1` → `실패 1/3 · <denied>`로 바꾸고, 필드 없는 같은 출력은 지금 글자(`<failure>`)·tone 그대로인 행을 둔다. `items 2, failed 2`는 지금 규칙(첫 오류 줄). 결과 행의 tone도 비교한다.
  - 전체 검사는 gate가 한다.
- **착륙 뒤 운영 관찰** (담당: 운영자, 환경: 새 판본 엔진·콘솔): 착륙 뒤 run의 read_file not found 비율을 같은 질의로 다시 재고, 짐작 실패 뒤 다음 호출이 맞는 이름을 여는지 본다. 배치 읽기 일부 실패 행이 `실패 E/N`으로 보이는지 본다.

## 1. 부족한 것

- 1-1. 역할 문서가 `DESIGN.md`를 루트 경로처럼 쓴다(`roles/reviewer/theora.md`, `docs/core/REVIEW-PROTOCOL.md` 4·33행, `docs/core/OPERATOR-BRIEF.md` 17행).
- 1-2. not found 결과에 경로와 근처 이름이 없다(`core/agent/tools.go`의 `toolFailure`·`fileTool`). list_dir 순서가 정해져 있지 않다(`listTool`).
- 1-3. 스키마가 광고하는 paths+offset/limit을 검사가 거부한다(`core/agent/schema.go`의 `readFileArguments`, 19행 설명; `executeToolObserved`가 paths 항목에 offset·limit을 넘기지 않는다).
- 1-4. 배치 결과의 항목·실패 수가 기록되지 않는다(`fileBatch`·`executeToolObserved`·`loop.finishCall`).
- 1-5. 콘솔 로그가 paths 대상을 안 보이고 일부 실패를 전체 실패 문장으로 보인다(`cmd/theora/console_log_summary.go`).
- 1-6. DESIGN §7.3 표(`docs/core/design/07-agent.md` 47·48행)의 "paths에는 offset·limit을 붙이지 못한다"와 list_dir 순서·없는 경로 오류 규칙, §7.4 결과 기록, §18.6 로그(`docs/core/design/18-console.md` 132행)가 지금 동작을 적는다.

## 2. Task

**`read-miss` — 파일 읽기 실패가 다음 호출에서 바로 풀리게 한다** — §0 전부. 부족한 것 1-1~1-6.

- `roles/reviewer/theora.md`, `docs/core/REVIEW-PROTOCOL.md`, `docs/core/OPERATOR-BRIEF.md`: §0의 문구.
- `core/agent/tools.go`:
  - `listTool`을 정렬한 이름 목록을 돌려주는 부분과 그 목록을 줄로 쓰는 부분(제어 문자가 든 이름은 JSON 문자열)으로 나누고, list_dir는 줄 결과를 쓴다.
  - `fileTool`이 인자로 받은 경로를 처음에 기억하고, read_file·list_dir·edit_file·delete_file 결과 오류가 `errors.Is(err, fs.ErrNotExist)`이면 §0 형식의 오류로 바꾼다(`os.PathError`로 감싸지 않아 `toolFailure`가 경로를 떼지 않는다). 가까운 상위 디렉터리는 `checkedPath`가 준 OS 형식 상대 경로에서 `filepath.Dir`로 올라가며 같은 `os.Root`의 Stat이 디렉터리인 첫 곳이고(표시는 `filepath.ToSlash`), 이름 배열은 위 이름 목록으로 만든다. 상위 탐색·목록 읽기가 실패하면 안내 없이 `not found: <경로>`다.
  - `executeToolObserved`는 paths 항목마다 `Offset`·`Limit`을 함께 넘기고, `fileBatch`가 센 항목 수·실패 수를 함께 돌려준다(`executeTool`은 지금 반환값 그대로).
- `core/agent/loop.go`: `finishCall`이 배치 호출이면 tool_result event payload에 `items`·`failed`를 더한다. 대화에 붙이는 `codex.Item`과 `pauseCalls`의 `name` 보존은 그대로다.
- `core/agent/schema.go`: `readFileArguments`에서 paths의 offset·limit 금지를 빼고(1–20개 검사는 유지) 19행 설명을 "Use path or paths (1-20 files); offset and limit apply to each file."로 바꾼다.
- `cmd/theora/console_log_summary.go`: `consoleToolArgs`에 `Paths []string`을 더해 호출 대상을 만들고, `consoleResultSummary`가 payload의 `items`·`failed`로 §0의 결과 글자를 만든다.
- `docs/core/design/07-agent.md`: §7.3 read_file 행의 "paths에는 offset·limit을 붙이지 못한다"를 "paths와 함께 준 offset·limit은 파일마다 같은 값으로 적용한다"로, list_dir 행에 "이름 바이트 순, 제어 문자가 든 이름은 JSON 문자열 줄"을 더하고, 경로 규칙 단락(35행)에 "대상이 없으면 결과는 `not found: <인자 경로>; <가장 가까운 존재 상위 디렉터리> has <list_dir 이름 최대 100개 배열>`이며 값은 JSON 문자열이다. 안내를 만들 수 없으면 `; … has …`를 뺀다"를 더한다. §7.4 출력 예산 단락(96행)에 "read_file paths·edit_file edits의 tool_result event에는 `items`·`failed`(tool_error·tool_denied 항목 수)를 남기며 모델에 보내는 결과는 같다"를 더한다.
- `docs/core/design/18-console.md` §18.6(132행): "읽기·검색은 대상/범위" 뒤에 "(read_file paths는 중복 없는 경로 목록), 배치 결과에 일부 실패가 기록돼 있으면 `실패 failed/items`와 첫 오류 줄"을 더한다.
- 테스트: `core/agent/contract_file_tools_test.go`의 `TestFileTools` 안에 §0 단언 1·2, `core/agent/contract_agent_loop_test.go`의 `TestAgentLoop` 안에 단언 3, `cmd/theora/console_contract_test.go`의 `caseConsoleLogSummaries`와 `cmd/theora/console_log_join_contract_test.go`의 `checkConsoleBatchLog` 표에 단언 4를 넣는다. `finishCall` 인자가 바뀌면 `core/agent/contract_tool_output_valid_utf8_test.go`의 호출을 맞춘다. 새 테스트 파일·새 Go 테스트 함수·TESTS.md 계약 줄은 만들지 않는다(FileTools "읽기 실패를 숨기지 않는다", AgentLoop의 기록, ConsoleLog "호출·결과" 계약 안이다).
- 변경 허용 경로: `roles/reviewer/theora.md`, `docs/core/REVIEW-PROTOCOL.md`, `docs/core/OPERATOR-BRIEF.md`, `core/agent/tools.go`, `core/agent/loop.go`, `core/agent/schema.go`, `core/agent/contract_file_tools_test.go`, `core/agent/contract_agent_loop_test.go`, `core/agent/contract_tool_output_valid_utf8_test.go`, `cmd/theora/console_log_summary.go`, `cmd/theora/console_contract_test.go`, `cmd/theora/console_log_join_contract_test.go`, `docs/core/design/07-agent.md`, `docs/core/design/18-console.md`.
- touches: 위와 같다.
- 리뷰 전 필수 검사: `go test ./core/agent -run '^(TestFileTools|TestAgentLoop)$' -count=1`, `go test ./cmd/theora -run '^TestConsoleLog$' -count=1`. 전체 검사는 gate가 한다.
- 읽을 DESIGN 절: §7.3 도구 표와 경로 규칙, §7.4 출력 예산, §18.6 로그, §3.3 테스트 규칙.
