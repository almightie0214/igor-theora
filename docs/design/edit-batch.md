# edit_file이 한 호출에 여러 치환을 순서대로 적용한다 (edit-batch)

_revision 7 (2026-10-21): r7 지적 반영 — DESIGN §3.5(`docs/core/design/03-budgets.md` 90행)의 "제출 전 점검은 allowed가 있는 implementer에만 연결한다"를 새 동작으로 고치고 그 파일을 변경 범위에 넣는다._
_revision 6 (2026-10-21): r6 지적 반영 — implementer run은 allowed가 비어도 submit 범위 callback을 연결해 `submit_files` note가 모든 submit에 남는다(`stages.go` 136행 조건 제거, allowed가 비면 범위 판정 없이 note만); 철회한 개행 규칙의 떠돌이 줄 2개를 마저 지운다._
_revision 5 (2026-10-21): r5 지적 반영 — edited는 capture 때 SubmitTree를 다시 부르지 않고 submit 때 `checkSubmitScope`가 같은 SubmitTree 결과를 `submit_files` note로 남긴 것을 쓴다(base가 구현 base이고 capture-sync merge 전이다). `paths` 읽기 집계는 이 Goal에서 뺀다(파일별 실패를 결과 글자로 구별해야 하는 같은 계열의 문제라 범위 밖, 알려진 공백으로 적는다). 철회한 개행 규칙의 잔재(확인 (4)·떠돌이 줄 2개)를 지운다._
_revision 4 (2026-10-21): r2-3·r3-1·r3-2의 공통 원인("관련 파일 집계가 tool 결과 글자로 적용 여부를 추정한다")을 제거 — edited는 worktree 변경 tree와 base의 diff(`SubmitTree`)에서 가져오고 tool 결과는 읽지 않는다. 그래서 필요 없어진 개행 금지·상태 문구 순서·사전 경로 검사 규칙은 뺀다. 같은 원인의 다른 증상인 `paths` 읽기 누락도 집계에서 고친다._
_revision 3 (2026-10-21): r2 지적 반영 — 항목 키 집합을 정확히 검사, 콘솔 로그 행 필드(`consoleCallFields`)도 `edits`를 읽음._
_revision 2 (2026-10-21): r1 지적 반영 — 예산은 적용 여부를 바꾸지 않고 결과 블록만 줄인다(§0), 단일 호출 필수 키·항목 안 null 거부를 명시, 콘솔 로그 요약·상세와 엔진 관련 파일 집계·TESTS.md FileTools 문구를 변경 범위에 넣는다._

## 0. 결과

사용자 요청(2026-10-21): 저렴한 모델이 응답마다 edit_file 하나씩 내는 습관 때문에 run이 길다. 호출 하나가 여러 치환을 받게 해 모델 왕복을 줄인다. 품질은 gate·review가 지금처럼 지킨다.

- `edit_file`이 `edits`(객체 배열, 1~20개, 각 객체는 `path`·`old`·`new` 문자열 필수)를 받는다. `path`·`old`·`new`와 `edits`는 하나만 쓴다. `edits`가 없으면 지금처럼 `path`·`old`·`new` 셋이 모두 있어야 한다(schema의 `required`를 비우는 대신 인자 검사가 이를 지킨다). 항목이 null이거나, 항목의 키 집합이 정확히 `path`·`old`·`new`가 아니거나(빠짐·추가 키·대소문자만 다른 키 모두), 값이 null이거나 문자열이 아니면 `tool_error:`다. 한 항목만 있는 `edits`도 유효하다.
- 항목은 배열 순서대로 하나씩 적용한다. 각 항목은 지금의 단일 치환과 같은 규칙이다: `old`가 그 시점의 파일 내용에 정확히 한 번 있어야 하고, 같은 파일의 앞 항목이 바꾼 내용 위에서 찾는다. 성공한 항목마다 지금의 단일 결과(치환 자리 앞뒤 5줄의 머리·번호 줄)를 돌려주고 항목 사이는 빈 줄 하나다. 블록 안에는 빈 줄이 없다(머리와 `N: ` 번호 줄뿐이다). 블록의 줄 번호는 그 항목 직후 기준이라 같은 파일의 뒤 항목이 줄을 더하거나 빼면 앞 블록의 번호는 현재와 다를 수 있다.
- 한 항목이 실패하면(0회·여러 번·없는 파일·바이너리·경계 거부) 그 자리에 `tool_error:`/`tool_denied:` 한 줄을 두고 뒤 항목은 적용하지 않으며 각각 `<path>: not applied` 한 줄이다. 앞 항목은 적용된 채 남는다. 이는 지금 응답마다 하나씩 보내다 중간에 실패했을 때와 같은 상태이며, 모델은 실패한 항목부터 다시 보내면 된다. 경계 거부는 지금처럼 run의 거부 횟수에 센다(결과 전체는 `tool_denied:` 접두가 아니지만 denied=true).
- 64 KiB 출력 예산은 적용 여부를 바꾸지 않고 결과 블록의 크기만 정한다. 예산은 `paths`와 같이 항목 순서대로 나누고 뒤 항목의 상태 줄 공간을 먼저 확보한다. 각 블록은 남은 예산 안에서 줄 경계로 멈추며 머리의 `showing a-b`가 실제 돌려준 범위다(앞뒤 5줄보다 짧을 수 있다). 남은 예산이 머리와 한 줄도 담지 못하면 그 항목은 적용한 뒤 `<path>: applied, result omitted (64 KiB reached)` 한 줄이다. 합산 결과는 64 KiB 이하다. 블록은 보통 11줄 안팎이라 20개여도 예산에 닿지 않고, 닿는 경우는 긴 줄 조각 때문이다.
- `{tmp}` 경로는 항목마다 지금 규칙대로 푼다. 항목의 범위 밖 쓰기·테스트 삭제 알림(§7.8)은 항목마다 지금의 단일 호출과 같이 관측하며 run당 규칙별 한 번이라는 규칙은 그대로다.
- `write_file`·`delete_file`, 단일 `path`·`old`·`new` 호출의 결과 형식, designer·PC 비서의 `edit_file`(`assistant.go`의 별도 schema·dispatch)은 바꾸지 않는다.
- 콘솔 로그: 호출 요약과 로그 행 필드(`path`·`removed`·`added`) 모두 `a.go, b.go · −12 +15줄`(항목 경로를 중복 없이 순서대로, 줄 수는 합산)이고 상세는 항목마다 `path` / `--- old` / `+++ new`를 빈 줄로 이어 보인다. 색 diff 행은 단일 호출에만 있고 `edits` 호출은 상세 텍스트로 본다. 결과 요약은 결과 어느 줄이든 `tool_error:`/`tool_denied:`로 시작하면 그 첫 줄을 실패 색으로 보인다(`paths` 결과의 자리 오류도 같이 실패 색이 된다).
- 엔진의 관련 파일 집계(§12.9 RelevantFiles)의 edited는 tool 호출이 아니라 실제 변경에서 온다: submit 때 범위 검사가 이미 부르는 `Git.SubmitTree(worktree, base)`의 files(worktree의 add -A tree와 구현 base의 diff)를 `submit_files` note로 implement run에 남기고, capture의 집계는 round 1 implement run의 마지막 `submit_files` note를 읽는다. 부분 적용된 `edits`, 단일 edit, write_file, delete_file, run이 고친 파일이 한 규칙으로 집계되고 tool 결과 글자를 해석하지 않는다. capture-sync 재개처럼 worktree에 통합 head의 변경이 들어온 뒤에도 영향이 없다(note는 merge 전에 남는다). submit 없이 끝난 attempt는 edited가 비어 있다. note는 allowed가 빈 Task의 submit에도 남는다(지금은 allowed가 있을 때만 범위 callback이 연결된다). read는 지금처럼 `read_file`의 최상위 `path`만 세며 `paths` 읽기는 이 Goal에서 세지 않는다(파일별 실패를 결과 글자로 구별해야 하므로 범위 밖, 알려진 공백).
- `roles/implementer/tools.md` 첫 줄 "Batch independent edits in one response."가 "여러 치환은 한 `edit_file` 호출의 `edits`에 순서대로 담아라"로 바뀐다.
- 확인: (1) 두 파일에 걸친 항목 3개(둘째는 첫째가 넣은 글을 `old`로 쓴다)가 순서대로 적용되고 결과가 블록 3개다, (2) 둘째 항목의 `old`가 0회이면 첫째는 적용·둘째는 `tool_error:` 한 줄·셋째는 `not applied` 한 줄이고 셋째 파일은 그대로다, (3) `.git/config` 항목은 `tool_denied:` 한 줄이고 호출의 denied가 참이다, (4) `edits`와 `path`를 함께 주거나, 빈 배열, 21개, `old`가 없는 항목, `new`가 null인 항목, null 항목, `NEW` 키가 더 있는 항목, 그리고 `edits` 없이 `new`가 빠진 단일 호출은 `tool_error:`이고 파일은 그대로다, (5) 각 줄 3,000바이트인 파일에 항목 20개를 적용하면 20개 모두 적용되고 뒤 항목은 `applied, result omitted` 한 줄이며 합산 결과가 64 KiB 이하다, (6) 콘솔 로그 API가 `edits` 호출을 (위 요약·상세 형식으로) 보이고 둘째 항목이 실패한 결과를 실패 색으로 보인다, (7) 관련 파일 집계가 첫 항목만 적용된 `edits` 호출에서 첫 파일만 edited로 세고, 결과 event 없이 파일만 바뀐 경우(run이 고친 파일)도 edited로 세며, submit 없이 끝난 attempt는 edited가 비어 있다.

### 관측 (2026-10-21, G-276 theora-compare-ds-grok-2 vs G-245, round 1 implement run, `.theora/data/core.sqlite3`)

- deepseek-v4.1-flash-fast는 6개 run 전부에서 한 응답에 `edit_file`을 2개 이상 넣은 적이 없다(G-245 p1에서 1번). grok-4.7은 p2의 edit 42개를 6개 응답에 넣었다. `roles/implementer/tools.md` 첫 줄의 "Batch independent edits in one response"는 deepseek에 효과가 없다.
- deepseek가 한 응답에 여럿 넣던 호출은 read_file·search뿐이었고 tool-steps(G-273)의 `paths`가 그것을 흡수해 p2는 269개 응답 전부 1호출(응답당 1.00)이 됐다. 요청에는 `parallel_tool_calls: true`가 간다(`core/codex/types.go` 261행).
- p2 coral-client의 edit 122개 중 90개가 같은 파일을 사이에 다른 호출 없이 연달아 고친 것이다(2개 13묶음, 3개 5, 4개 4, 6·7개 각 1, 10개 2). p3 quota-continue는 63개 중 33개다. edit 직후 `run`은 p2 29번, p3 28번뿐이라 대부분은 확인 뒤 다음 편집이 아니다.
- 옛 Studio에는 여러 파일·여러 hunk를 한 호출에 받는 `patch` tool이 있었고(#185 M11-T09, `internal/studio/tool_patch.go`의 `files[{path,operation,content,hunks[{old,new}]}]`) 2026-10-05 e6b95090 P1-T00에서 코어와 함께 지워졌다. 지금 `edit_file`은 `path`·`old`·`new` 한 쌍이다(`core/agent/schema.go` 38행, `core/agent/tools.go` `editTool` 407행). `editTool`은 파일을 쓴 뒤 `editOutput`으로 결과를 만들고(423행) `editOutput`은 `numberedOutput(…, toolOutputLimit)`로 고정 예산을 쓴다.
- `read_file`의 `paths`는 `executeToolObserved`(`tools.go` 64행)가 `readFiles`(222행)로 보내고, `readFiles`가 파일마다 `fileTool`을 부르며 64 KiB 예산을 순서대로 나누고 뒤 파일의 상태 줄 공간을 먼저 확보하며 오류를 그 자리의 한 줄로 바꾼다. `fileTool`(188행)은 호출마다 `{tmp}` 풀기·`checkedPath`·`rules.before/after`를 한다. `parseToolArguments`(99행)는 schema에 없는 최상위 인자와 최상위 null을 거부하고(124행) `required`를 검사하며(132행) `readFileArguments`(140행)가 `path`/`paths` 배타와 개수를 검사한다. 항목 안의 모르는 키는 `decodeArguments`의 `DisallowUnknownFields`(`finish.go` 75행)가 거부하지만 항목 안의 null 문자열은 빈 값으로 통과한다. `toolArguments`(29행)에 `Edits` 필드는 없다.
- 소비자: `cmd/theora/console_log_summary.go`의 `consoleToolArgs`(25행)는 `path`·`old`·`new`만 읽어 요약(86행)을 만들고 `consoleResultSummary`(229행)는 결과 첫 줄의 접두만 본다. `cmd/theora/console_log_detail.go`의 diff 행(168행)과 상세(195행)도 단일 `old`/`new`만 읽는다. `core/engine/relevant_used.go`의 `countRelevantTools`(179행)는 호출의 최상위 `path`만 읽어 edited·read를 만들므로 `edits`뿐 아니라 `paths` 읽기도 빠진다. `collectRelevantUsed`(108행)는 capture 시작 때(`capture_sync.go` 39행, 재개 분기와 통합 head merge(89행)보다 앞) round 1 implement run의 event로 집계한다. `checkSubmitScope`(`submit_scope.go` 17행)는 submit 때 `SubmitTree`를 부르고 범위 밖 파일이 있을 때만 notice를 만들며 files 자체는 남기지 않는다. note는 `writeNote(ctx, runID, map)`(`relevant.go` 79행)로 implement run의 event에 남길 수 있다. `stages.go` 136행은 `len(a.task.Allowed) > 0`일 때만 `CheckAdjacent`를 연결하고 `finish.go` 25행은 callback이 없으면 그대로 제출한다. `docs/core/design/03-budgets.md` 90행은 "제출 전 점검은 allowed가 있는 implementer에만 연결한다"고 적혀 있다. `contract_relevant_test.go`의 fixture(`relevantFixture` 40행 → `fixture_test.go` `oneTask` 288행)는 allowed가 빈 Task다. `Git.SubmitTree(worktree, base)`(`gitops/submit_tree.go` 15행, 엔진 Git 인터페이스 `types.go` 93행)는 실제 index를 바꾸지 않고 add -A tree와 base의 diff 파일 목록을 돌려주며 submit 범위 검사(`submit_scope.go` 17행)가 쓴다. 가짜 Git(`fake_git_test.go`)도 지원한다. `views.js`·`telegram_assistant.go`의 edit_file은 PC 비서 schema라 해당 없다(저장소 전체 grep으로 확인). `docs/core/TESTS.md` 25행의 FileTools 계약은 "단일 치환"이라고 적혀 있다.

## 1. 부족한 것

1. 호출 하나가 치환 하나라, 응답당 호출 하나인 모델은 치환 수만큼 모델 왕복을 쓴다.
2. 지시로 묶게 하는 방법은 측정상 효과가 없다. 도구가 묶음을 받으면 deepseek도 쓴다(`paths` p2 9회).
3. 관련 파일 집계가 tool 호출의 최상위 `path`에 묶여 있어 `edits` 호출의 변경을 보지 못한다(`paths` 읽기도 같은 이유로 빠지지만 이 Goal 밖이다).

## 2. Task

### edit-batch — edit_file이 edits 배열을 순서대로 적용한다

읽을 것: 본 설계 §0~2, DESIGN §7.3 "저장소 tool" 표와 §7.4·§7.8(`docs/core/design/07-agent.md`), §12.9(`docs/core/design/12-roles.md`), `roles/implementer/tools.md`.

- `core/agent/schema.go`: `edit_file` schema에 `edits`(array, items는 `path`·`old`·`new` 필수인 object, minItems 1, maxItems 20)를 더하고 `required`를 비운다. 설명에 "or edits (1-20 of path/old/new, applied in order, stops at the first failure)"를 더한다.
- `core/agent/tools.go`: `toolArguments`에 `Edits []toolEdit`(`toolEdit{Path, Old, New string}`). `parseToolArguments`에 `readFileArguments`와 같은 꼴의 `editFileArguments`: `edits`가 없으면 `path`·`old`·`new` 키가 모두 있어야 하고, 있으면 그 셋이 없어야 하며 1~20개이고, 각 항목을 `map[string]json.RawMessage`로 풀어 null 항목을 거부하고 키 집합이 정확히 `{path, old, new}`인지(길이 3과 세 키 존재) 확인하며 각 값이 JSON 문자열인지 검사한다. `decodeArguments`의 `DisallowUnknownFields`는 대소문자만 다른 키를 같은 필드로 받으므로 이 검사가 필요하다. `executeToolObserved`의 `paths` 분기 옆에 `edit_file`·`Edits != nil`이면 묶음 실행으로 보내는 분기를 더한다.
- `core/agent/tools.go`: `readFiles`를 `fileBatch(spec, name, items []toolArguments, rules)`로 일반화한다. 항목마다 `fileTool(spec, item, name, rules, budget)`을 부르고 예산 계산·뒤 항목 상태 줄 확보·구분 빈 줄은 같은 흐름이다. 차이는 둘이다: 상태 줄 문구가 `read_file`은 `not read (64 KiB reached)`, `edit_file`은 적용 뒤 `applied, result omitted (64 KiB reached)`이며, `edit_file`은 한 항목이 실패하면 그 뒤 항목을 적용하지 않고 `<path>: not applied`로 적는다(읽기는 지금처럼 계속한다). 예산이 다 되어도 `edit_file` 항목은 계속 적용하고 상태 줄만 남긴다. `readFiles` 호출 자리는 `fileBatch(spec, "read_file", …)`로 바꾼다. `fileTool`의 `budget`을 `editTool`→`editOutput`의 `numberedOutput`에 넘겨(지금은 `toolOutputLimit` 고정) 블록이 남은 예산 안에서 줄 경계로 끝나고 머리가 실제 범위를 말한다. 단일 호출은 `toolOutputLimit`를 넘기므로 결과가 바뀌지 않는다.
- `cmd/theora/console_log_summary.go`: `consoleToolArgs`에 `Edits []struct{ Path, Old, New string }`. `edits`의 경로 묶음·줄 수 합산을 한 함수로 두고 `consoleArgsSummary`의 `edit_file`과 `consoleCallFields`(311행)의 `edit_file` 분기가 함께 쓴다(행 필드 `path`는 이은 경로, `removed`·`added`는 합산). `consoleResultSummary`는 첫 줄 대신 어느 줄이든 `tool_error:`/`tool_denied:` 접두가 있으면 그 줄을 실패 색으로 돌려준다.
- `cmd/theora/console_log_detail.go`: diff 행 함수는 `edits` 호출에 nil을 돌려주고, `consoleCallDetail`의 `edit_file`은 `edits`면 항목마다 `path\n\n--- old\n…\n+++ new\n…`를 빈 줄 하나로 이어 돌려준다.
- `core/engine/stages.go` 136행: `len(a.task.Allowed) > 0` 조건을 지워 implementer run이 항상 `CheckAdjacent`를 연결한다.
- `core/engine/submit_scope.go` `checkSubmitScope`: `SubmitTree`가 성공하면 먼저 `e.writeNote(ctx, a.runID, map[string]any{"submit_files": files})`를 남기고(`relevantNote`가 쓰는 것과 같은 note 경로, 실패는 WARN), `a.task.Allowed`가 비면 범위 판정 없이 `"", nil`을 돌려준다(빈 allowed에 `CoversPath`를 적용하면 모든 파일이 범위 밖이 되므로). 매 submit마다 남기고 뒤 round의 note는 집계가 읽지 않는다.
- `core/engine/relevant_used.go`: `collectRelevantUsed`가 round 1 implement run의 event에서 마지막 `submit_files` note를 읽어 edited를 만든다(경로 정규화는 지금 185행과 같다). `countRelevantTools`는 read만 세며 `edit_file`·`write_file` 분기를 지운다. 결과 event의 접두 검사(`tool_error:`·`tool_denied:` 건너뛰기)는 read에만 남는다. capture에서 Git을 새로 부르지 않는다.
- `roles/implementer/tools.md`: 첫 줄을 §0대로 고치고 둘째 문단의 edit_file 설명에 `edits`의 순서 적용·첫 실패에서 중단·실패 항목부터 다시 보내기를 더한다.
- `docs/core/design/07-agent.md` §7.3 표의 `edit_file` 행에 `edits` 규칙(순서 적용, 첫 실패 중단, 항목별 결과, 예산)을, §7.4에 `edits`의 예산 분배 문장을 더한다. `docs/core/design/03-budgets.md` §3.5 90행의 "제출 전 점검은 allowed가 있는 implementer에만 연결한다"를 "제출 전 점검은 implementer run에 항상 연결한다. `SubmitTree`의 실제 변경 파일을 `submit_files` note로 남기고, 범위 대조는 allowed가 있을 때만 한다"로 고친다. `docs/core/design/12-roles.md` §12.9의 실제 사용 기록 문장에 edited가 submit 때 남긴 `submit_files`(worktree 변경 tree와 base의 diff)라는 한 문장을 더한다. `docs/core/TESTS.md` 25행 FileTools 문구의 "단일 치환"을 "치환(한 호출의 여러 치환은 순서대로 적용하고 첫 실패에서 멈춘다)"으로 고친다.
- 생산 변경 예상: Go 약 60~80줄(agent 55, console 20, engine −10 +14), 문서 약 14줄. 새 설정·표·의존성은 없다.

테스트(기존 계약 안에 사례로 더한다, 새 계약 없음):
- `core/agent/contract_file_tools_test.go` `TestFileTools`: §0 확인 (1)~(5). (3)은 worktree에 `.git/config`를 만들어 둔다. (4)의 잘못된 인자는 `checkFileToolRejectsBinaryAndBadArguments`의 read_file 표와 같은 꼴로 edit_file 표 한 벌을 더한다. (5)는 3,000바이트 줄 400개 파일에 서로 다른 줄을 고치는 항목 20개다.
- `cmd/theora/console_log_join_contract_test.go` `caseConsoleLogEventDetail`(`cmd/theora/contracts_test.go`의 `TestConsoleLog` 사례): 확인 (6).
- `core/engine/contract_relevant_test.go` `caseRelevantFilesUsageNote`(`core/engine/contracts_test.go`의 `TestRelevantFiles` 사례): 확인 (7). 지금 사례의 두 번째 implement stage(201~215행, 파일을 쓰지 않고 `write_file` event만 붙여 edited를 만드는 부분)는 실제 변경이 아니므로 지운다. 대신 provider 응답에 `edits` 호출(첫 항목 유효, 둘째 항목 `old` 0회)을 더하고, 기대값은 submit 때 가짜 Git tree 기준으로 둔다. submit 없이 끝나는 사례는 기존 실패 사례가 있으면 그 기대값을 빈 edited로 둔다.
- 기존 단일 치환·`{tmp}` 편집·앞뒤 5줄 결과 테스트는 그대로 통과해야 한다(단일 호출의 결과 형식은 바뀌지 않는다).

변경 허용 경로: `core/agent/tools.go`, `core/agent/schema.go`, `core/agent/contract_file_tools_test.go`, `cmd/theora/console_log_summary.go`, `cmd/theora/console_log_detail.go`, `cmd/theora/console_log_join_contract_test.go`, `core/engine/stages.go`, `core/engine/submit_scope.go`, `core/engine/relevant_used.go`, `core/engine/contract_relevant_test.go`, `roles/implementer/tools.md`, `docs/core/design/03-budgets.md`, `docs/core/design/07-agent.md`, `docs/core/design/12-roles.md`, `docs/core/TESTS.md`.

완료 조건: §0 확인 (1)~(7)이 테스트로 성립하고 gate exit 0.

## 3. 측정

착륙·재빌드 뒤 운영 세션이 deepseek implementer run(비교 재실행 또는 다음 run 10개)에서 `edit_file` 호출당 항목 수·run당 `edit_file` 호출 수·run당 model_request 수를 G-276(p2: edit 122회, 요청 269회; p3: 63회, 209회)과 비교해 이 절에 적는다.
