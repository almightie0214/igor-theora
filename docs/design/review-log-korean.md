# 리뷰 도구 행과 판정 글을 한국어로 한다 (review-log-korean)

Task 로그에서 리뷰어·구현자가 부르는 read_output·diff·submit_review·skill 호출이 JSON 원문 대신 한국어 칩과 `동작 · 대상` 한 줄로 보이고, 리뷰어의 판정 글은 한국어로 쓰인다.

## 0. 결과

**원래 요청.** Task 로그에서 `read_output {"call_id": "gate-7589-4"}`, `submit_review {"verdict": "pass", "summary": "I'm passing this candid…` 처럼 JSON이 그대로 나오는 것이 형식 누락인지 묻고(첨부 스크린샷), 리뷰 summary가 영어로 쓰이는 것도 해결할 방법을 물었다.

**사람의 결정.**
- 형식 누락으로 보고 고친다. 칩·문장은 제안한 기본안대로 한다: read_output=`출력`, diff=`비교`, submit_review=`판정`, skill=`스킬`.
- 언어는 리뷰어 계약에 한국어 규칙을 넣는 방법으로, 이 Goal에 함께 넣는다(선택 `contract`). 도구가 한글 없는 summary를 거부하는 방법과 구현자 summary·commit 제목을 한국어로 바꾸는 방법은 고르지 않았다.

**결과(관찰 가능한 상태).**
- Task 로그(Task 리뷰·Goal review·설계 리뷰 run 포함)의 네 도구 행은 다음과 같이 보인다.

| 도구 | 칩(색) | 행 문장 |
| --- | --- | --- |
| read_output | 출력(읽기 색) | `출력 · gate-7589-4`, offset·limit이 있으면 `출력 · gate-7589-4:1-200` |
| diff | 비교(읽기 색) | `비교 · base..candidate`, from·to·path가 있으면 `비교 · a1..b2 · x.go` |
| submit_review | 판정(제출 색) | `통과 · <summary 첫 줄>` / `변경 요청 · blocking 2 · <summary 첫 줄>` |
| skill | 스킬(읽기 색) | `스킬 · grill` |

- 인자가 깨졌거나 처음 보는 도구는 지금처럼 인자 원문을 보인다. 펼침 원문은 바뀌지 않는다.
- 리뷰어의 submit_review summary와 각 finding의 summary·reason은 한국어로 쓰인다. 코드 식별자·경로·명령·인용 원문은 원래 모양 그대로 둔다.

**확인 방법.**
1. 리뷰 전 필수 — `log-tool-labels` 구현자, 로컬 worktree. `go test ./cmd/theora -run 'TestConsoleLog|TestConsoleNavigation' -count=1`가 통과해야 한다. 이 명령은 서버 요약 표의 네 도구·원문 fallback 줄과 브라우저 칩·문장을 확인한다. 실행한 명령과 exit를 submit summary에 남긴다.
2. 리뷰 전 필수 — `reviewer-korean` 구현자, 로컬 worktree. `go test ./core/agent -run TestRoleFiles -count=1`가 통과해야 한다. 리뷰어 계약에 한국어 규칙 문장이 있고 길이 범위를 지키는지 확인한다. 명령과 exit를 submit summary에 남긴다.
3. 착륙 뒤 운영 관찰 — 운영자(사용자), 실제 콘솔(`theora ui`). 착륙 뒤 리뷰가 있었던 Task 로그 화면을 [REVIEW-PROTOCOL §8](../../docs/core/REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자)에 따라 본다. 네 도구 행에 `{"call_id"…` 같은 원문이 없고 칩이 출력·비교·판정·스킬인지 확인한다. 증거는 화면 캡처를 설계 대화나 회고에 붙인다.
4. 착륙 뒤 운영 관찰 — 운영자, 실제 콘솔. `reviewer-korean` 착륙 뒤 처음 끝난 리뷰 run들의 `판정` 행과 펼친 findings가 한국어인지 본다. 계약 규칙은 모델에게 주는 지시이므로 자동 테스트로는 확인할 수 없다. 영어가 계속되면 거부 규칙을 새 Goal로 다룬다. 증거는 해당 Task 로그 주소다.

## 1. 부족한 것

1-1. 서버의 도구 행 요약에 네 도구가 없다.
- 관찰: `cmd/theora/console_log_summary.go:62-94`의 `consoleArgsSummary` switch는 read_file·list_dir·delete_file·search·write_file·edit_file·run·submit·ask_user만 다룬다. 다른 이름은 인자 원문 `text`를 그대로 돌려준다(`:54-59`, `:94`).
- 관찰: 인자 구조 `consoleToolArgs`(`:25-29`)에는 `call_id`·`from`·`to`·`verdict`·`findings`·`name`을 받을 필드가 없다.
- 관찰: 리뷰어 도구 목록은 `core/agent/schema.go:20-25`·`:35-36`(read_output·diff·submit_review)이고, skill은 `core/agent/skills.go:305`다.
- 관찰: 현재 요약 표 테스트(`cmd/theora/console_contract_test.go:24-34`)에는 read_file만 있다.
- 재사용: read_file의 범위 표기(`:64-75`)와 원문 fallback(`:57`, `:94`)을 그대로 쓴다.

1-2. 브라우저의 칩 이름·색과 문장 머리에 네 도구가 없다.
- 관찰: `cmd/theora/console/views.js:506-515`의 `eventChip`은 이름표에 없는 label을 영어 그대로 쓰고 일반 `tool` 색을 쓴다.
- 관찰: `cmd/theora/console/console.js:1857-1860`의 `logSentence`도 동작 이름·mono 대상 목록에 네 도구가 없다.
- 관찰: 칩 색 테스트 표(`cmd/theora/console_project_route_test.mjs:877-880`)에도 없다.

1-3. DESIGN §18.6에 네 도구의 행 형식이 없다.
- 관찰: `docs/core/design/18-console.md:113`은 "읽기·검색·수정·쓰기·명령" 형식만 정한다.
- 기준: UI 표준 §5.14(`docs/core/ui-design-standard.md:277-278`)는 문장을 `동작 · 대상 · 결과`로 정한다. UI/UX 원칙 4·5(`docs/core/uiux-principles.md:54`, `:60`)는 행에 동작·대상·결과만 두고 원문은 펼쳐야 보이게 한다.

1-4. 리뷰어 계약에 출력 언어 규칙이 없다.
- 관찰: `roles/reviewer/agent.md:61-65`는 summary·finding의 내용 규칙만 정한다.
- 비교: 설계자(`roles/designer/agent.md:3`), retro(`roles/retro/agent.md:29`), 비서(`roles/assistant/agent.md:3`)는 한국어 출력을 지시한다.

1-5. DESIGN §12.3에 리뷰어 판정 글의 언어가 없다.
- 관찰: `docs/core/design/12-roles.md:47`은 리뷰어를 읽기 전용 독립 판정자로만 정한다.

1-6. 역할 계약 테스트가 리뷰어 언어 규칙을 보지 않는다.
- 관찰: `core/agent/contract_role_files_test.go:81-105`의 reviewer 문구 목록에 언어 문장이 없다.
- 관찰: 길이 검사는 4,000–20,000자다(`:38-39`).
- 계약: RoleFiles(`docs/core/TESTS.md:18`)가 "역할별 … 규칙"을 지키는 기존 계약이므로, 그 표에 한 줄을 더한다.

## 2. 도구 행 요약 (서버)

- `consoleToolArgs`에 `CallID`(`json:"call_id"`), `From`, `To`, `Verdict`, `Name`, `Findings []struct{ Severity string }`를 더한다. `consoleCallSummary`의 label은 지금처럼 도구 이름이다.
- `consoleArgsSummary` case를 더한다.
  - `read_output`: `call_id`. offset·limit이 있으면 read_file과 같은 `:<시작>-<끝>`을 붙인다. 계산은 기존 read_file 코드를 함께 쓴다.
  - `diff`: `<from 또는 base>..<to 또는 candidate>`. path가 있으면 ` · <path>`를 붙인다.
  - `submit_review`
    - pass: `통과`.
    - changes_requested: `변경 요청 · blocking <severity가 blocking인 finding 수>`.
    - 둘 다 summary 첫 줄이 비어 있지 않으면 ` · <첫 줄>`을 붙인다.
    - verdict가 이 두 값이 아니면 원문 `text`를 그대로 둔다.
  - `skill`: `name`.
- 인자 JSON이 구조에 맞지 않으면(`:56-58`) 지금처럼 원문이다. 160자 자르기와 펼침 원문(§18.6)은 바꾸지 않는다.

## 3. 칩과 문장 (브라우저)

- `eventChip`의 tone은 다음과 같이 정한다.
  - read_output·diff·skill: `read`.
  - submit_review: `submit`.
  - `e.tone==='error'`가 우선하는 기존 규칙은 유지한다.
- `eventChip` 이름표에 `read_output:'출력'`, `diff:'비교'`, `skill:'스킬'`, `submit_review:'판정'`을 더한다.
- `logSentence`의 동작 이름에 read_output=`출력`, diff=`비교`, skill=`스킬`을 더하고, 이 셋의 대상은 mono로 쓴다.
- submit_review는 문장 머리를 붙이지 않는다. 서버 문장이 이미 `통과 · …`로 시작하고, 칩이 `판정`이기 때문이다.
- 색은 UI 표준의 로그 종류 별칭(`kind-read`·`kind-submit`, `docs/core/ui-design-standard.md:58`, `:67`)을 그대로 쓴다. 새 색·토큰은 만들지 않는다.
- DESIGN §18.6 `docs/core/design/18-console.md:113` 문장을 그 자리에서 고쳐 네 도구의 형식을 적는다.
  - 출력 읽기는 call id와 범위를 보인다.
  - 비교는 범위와 경로를 보인다.
  - 판정은 결과·blocking 수·summary 첫 줄을 보인다.
  - 스킬은 이름을 보인다.
  - 처음 보는 도구는 인자 원문을 보인다.

## 4. 리뷰어 판정 글의 언어

- `roles/reviewer/agent.md`의 "Submit a consistent verdict" 절(`:63-65` 부근)에 다음 문장을 더한다: "Write the review summary and each finding's summary and reason in Korean; keep code identifiers, paths, commands and quoted source text unchanged." Task·Goal·설계 리뷰 모두에 적용된다.
- DESIGN §12.3 `docs/core/design/12-roles.md:47` 단락에 "판정 summary와 finding의 summary·reason은 한국어로 쓰고 식별자·경로·명령·인용 원문은 그대로 둔다"를 그 자리에서 더한다.
- RoleFiles reviewer 문구 목록에 위 영어 문장을 한 줄 더한다. 계약 길이는 4,000–20,000자 안이어야 한다.
- 도구 검증(`core/agent/finish.go`의 submit_review 처리)은 바꾸지 않는다.

## 5. 하지 않는 것

- 한글이 없는 submit_review summary를 도구가 거부하지 않는다.
- 구현자 submit summary와 commit 제목의 언어는 바꾸지 않는다.
- 처음 보는 도구(MCP 등)의 원문 fallback을 없애지 않는다.
- 설계 대화 진행 표시(`cmd/theora/console/design.js:424-425`)의 도구 이름표는 이 Goal의 대상이 아니다.
- `views.js:514`와 `console.js:1857`에 따로 있는 두 이름표를 하나로 합치지 않는다.
- 도구 결과 쪽 요약(`consoleResultSummary`)과 submit_review의 `review submitted` 결과 문구는 바꾸지 않는다.

## 6. Task

1. **`log-tool-labels` — 리뷰어 도구 호출 행을 한국어 요약으로 한다** (약 90줄) — 2절, 3절. 부족한 것: 1-1, 1-2, 1-3. 완료 조건 테스트: `TestConsoleLog/ConsoleLogSummaries` 표(`cmd/theora/console_contract_test.go`)에 줄을 더해 label·text를 확인한다 — read_output `{"call_id":"gate-7589-4"}`→`gate-7589-4`, offset 1·limit 200→`gate-7589-4:1-200`; diff `{}`→`base..candidate`, from `a1`·to `b2`·path `x.go`→`a1..b2 · x.go`; submit_review pass·summary `ok`→`통과 · ok`, changes_requested·blocking 2·minor 1·summary `bad`→`변경 요청 · blocking 2 · bad`; skill `{"name":"grill"}`→`grill`; verdict가 `maybe`인 submit_review와 모르는 도구 `mystery`는 인자 원문 그대로. `TestConsoleNavigation/navigationBrowser`의 `checkLog`에서는 칩 표(`cmd/theora/console_project_route_test.mjs:877`)에 read_output·diff·skill→`kind-read`, submit_review→`kind-submit`와 칩 글자 출력·비교·스킬·판정을 더하고, loadLog의 read_output 행 하나가 `출력 · gate-1-2` 문장으로 그려지는지 확인한다. 변경 허용 경로: `cmd/theora/console_log_summary.go`, `cmd/theora/console/views.js`, `cmd/theora/console/console.js`, `cmd/theora/console_contract_test.go`, `cmd/theora/console_project_route_test.mjs`, `docs/core/design/18-console.md`. touches: `cmd/theora/console_log_summary.go`, `cmd/theora/console/views.js`, `cmd/theora/console/console.js`, `docs/core/design/18-console.md`. deps: 없음.

   brief — 왜: 리뷰어 도구는 요약 switch와 칩 이름표에 없어서 JSON 원문과 영어 이름으로 보이고, 로그 행이 동작·대상을 알려 주지 못한다. 무엇을: 네 도구 행이 출력·비교·판정·스킬 칩과 짧은 대상 문장으로 보이고, 깨진 인자나 처음 보는 도구는 지금처럼 원문으로 남는다. 어떻게: 기존 `consoleArgsSummary` switch·read_file 범위 표기·원문 fallback과 `eventChip`·`logSentence` 이름표를 넓히고 §18.6 문장을 같은 Task에서 고친다.

2. **`reviewer-korean` — 리뷰어 판정 글을 한국어로 한다** (약 15줄) — 4절. 부족한 것: 1-4, 1-5, 1-6. 완료 조건 테스트: `TestRoleFiles/RoleContractsLengthAndContent`의 reviewer 문구 목록(`core/agent/contract_role_files_test.go:81-105`)에 "Write the review summary and each finding's summary and reason in Korean; keep code identifiers, paths, commands and quoted source text unchanged."를 더한다. 이 문장을 뺀 계약에서는 실패하고, 계약 길이 4,000–20,000자 검사는 그대로 통과해야 한다. 변경 허용 경로: `roles/reviewer/agent.md`, `docs/core/design/12-roles.md`, `core/agent/contract_role_files_test.go`. touches: `roles/reviewer/agent.md`, `docs/core/design/12-roles.md`. deps: 없음.

   brief — 왜: 리뷰어 계약에 언어 규칙이 없어서 판정 summary와 findings가 영어로 쓰이고, 사람이 로그·받은편지함·설계 리뷰 결과에서 영어를 읽게 된다. 무엇을: 리뷰어가 summary와 finding의 summary·reason을 한국어로 쓰고 식별자·경로·명령은 원문으로 둔다. 어떻게: 설계자·retro 계약의 언어 문장과 같은 방식으로 리뷰어 계약에 한 문장을 더하고, DESIGN §12.3을 같은 Task에서 고치며, 기존 RoleFiles 문구 목록으로 확인한다.
