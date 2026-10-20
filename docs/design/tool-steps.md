# 구현 tool이 한 걸음에 파일 전체·여러 파일·편집 결과를 돌려준다 (tool-steps)

_revision 4 (2026-10-20): r3 지적 반영 — `roles/implementer/tools.md`·`roles/reviewer/tools.md`의 read_output 기본값 200 문구를 함께 고친다._
_revision 3 (2026-10-20): r2 지적 반영 — `paths` 합산 결과도 64 KiB 예산을 파일 순서대로 나눠 마지막 파일의 머리말이 실제 범위와 같다; assistant 설명·임시 경로 테스트 기대값 추가._

## 0. 결과

사용자 요청(2026-10-20): 저렴한 모델로도 작업이 빨리 끝나야 한다. 품질은 gate·review가 지금처럼 지킨다.

- `read_file`의 `limit` 기본값이 2,000(최대와 같다)이다. limit 없이 부르면 파일을 통째로 받는다. 출력 상한 64 KiB(§7.4)는 그대로다. 잘릴 때는 지금 `read_output`처럼 줄 단위로 멈추고 머리의 `N lines, showing a-b`가 실제로 돌려준 범위를 말하므로, b+1부터 이어 읽으면 빠지는 줄이 없다. 한 줄이 상한보다 길면 `read_output`과 같이 조각으로 나눈다. `read_output`의 기본값도 2,000이다. PC 비서·designer의 `read_file`(`assistant.go`)은 같은 `readTool`을 쓰므로 같은 기본값을 받는다.
- `read_file`이 `paths`(문자열 배열, 1~20개)를 받는다. `path`와 `paths`는 하나만 쓰며 `paths`에는 offset·limit을 붙이지 못한다. 결과는 파일마다 지금의 머리와 번호 붙은 줄이고, 파일 사이는 빈 줄 하나다. 한 파일의 오류(없음·경계 밖·NUL)는 그 파일 자리에 `tool_error:`/`tool_denied:` 한 줄로 두고 나머지는 읽는다. 경계 거부는 지금처럼 run의 거부 횟수에 센다. 64 KiB 예산은 파일 순서대로 나눈다: 각 파일은 남은 예산 안에서 줄 단위로 멈추고 그 머리가 실제 범위를 말한다. 남은 예산이 머리와 한 줄도 담지 못하면 남은 파일은 `<path>: not read (64 KiB reached)` 한 줄씩이다. 합산 결과는 항상 64 KiB 이하라 뒤의 바이트 자르기가 일어나지 않는다.
- `edit_file`이 성공하면 `ok` 대신 바뀐 자리를 돌려준다. 새 글이 들어간 첫 줄 앞 5줄부터 마지막 줄 뒤 5줄까지를 `read_file`과 같은 머리·번호 형식으로 준다. 편집 뒤 확인 읽기를 한 걸음 줄이기 위한 것이다.
- `roles/tools.md`의 read_file 안내가 새 기본값과 `paths`를 말하고, "관련 줄만 읽어라" 대신 "파일은 통째로 한 번에 읽고, 함께 볼 파일은 `paths`로 한 번에 읽어라"고 말한다.
- 확인: (1) limit 없는 `read_file`이 800줄(각 40바이트 이하) 파일을 전부 돌려주고, 64 KiB를 넘는 파일은 줄 경계에서 멈추며 머리의 b가 마지막으로 돌려준 줄 번호다, (2) `paths: [a, b, 없는 파일]`이 a·b의 번호 줄과 셋째 자리의 `tool_error:` 한 줄을 한 결과로 돌려주고, 각 1,000줄(40바이트)인 `paths: [a, b, c]`는 a 전체, b의 머리 `showing 1-k`가 실제 돌려준 마지막 줄 k와 같고 줄 중간에서 끊기지 않으며, c는 `not read` 한 줄이다, (3) `edit_file` 결과가 치환 자리 앞뒤 5줄의 번호 줄이다, (4) `path`·`paths`를 함께 주거나 `paths`에 limit을 주면 `tool_error:`다.

### 관측 (2026-10-20, main 2c52c8cf, `.theora/data/core.sqlite3` 10-18 이후 implement run)

- 긴 implement run 8개(chat-run·action-judge·chat-store·choice-multi·goal-update-diff·chat-console)의 시간은 모델 응답 대기 82%, tool 실행 13%(거의 전부 `run`), 나머지 5%다. run 하나가 model_request 300~550개를 쓴다.
- deepseek-v4.1-flash-fast는 응답당 tool 호출 1.21개(단일 호출 79%)이고 run당 21분, gpt-6.1-sol은 2.92개(54%)에 5.4분이다. review changes_requested(17% vs 21%)·gate 실패(4% vs 14%)는 deepseek가 낮거나 같다. 문제는 품질이 아니라 걸음 수다.
- 위 8개 run의 `read_file` 820회 중 540회가 offset>1의 이어 읽기, 파일 365개 중 83개를 3번 이상 읽었고 한 파일을 25번 읽었다. 이어지는 호출 쌍은 `read_file→read_file` 366, `edit_file→edit_file` 352, `search→read_file` 205, `edit_file→read_file` 130이다.
- 같은 argv의 `run`을 쓰기 없이 바로 반복한 경우는 4,771회 중 2회다. run 결과 캐시는 넣지 않는다.
- production `.go` 파일 최대 22 KB, `console.js` 184 KB, `console.css` 90 KB. Go 파일은 64 KiB에 통째로 들어가고 JS·CSS는 머리의 범위로 이어 읽는다.
- `readTool`은 `numberedText`(`core/agent/tools.go` 287행)로 머리와 줄을 만들고 그 뒤 `clipOutput`이 바이트 꼬리만 잘라, 잘린 결과의 머리 `showing a-b`가 실제 범위와 다를 수 있다. `read_output`은 `numberedOutput`(264행)을 쓰며 그 함수가 기본값 200을 따로 정하고 바이트 상한에서 줄 단위로 멈춰 머리를 실제 범위로 쓴다. `editTool`은 치환 뒤 `"ok"`만 돌려준다. `toolArguments`(`tools.go` 29행)는 `path` 하나만 받고 `parseToolArguments`는 schema에 없는 인자를 거부한다.

## 1. 부족한 것

1. limit 없는 읽기가 200줄에서 끊겨 같은 파일을 여러 걸음에 나눠 읽는다.
2. 파일 여럿을 보려면 걸음 수만큼 모델 왕복이 든다. §17.36의 "한 응답에 묶어라"는 지시는 모델 습관에 맡기는 것이라 저렴한 모델에서 효과가 없다(단일 호출 79%).
3. 편집 뒤 결과를 보려면 다시 읽어야 한다.

## 2. Task

### tool-steps — read_file이 통째로·여럿을 읽고 edit_file이 바뀐 자리를 돌려준다

읽을 것: 본 설계 §0~2, DESIGN §7.3 "저장소 tool" 표와 §7.4(`docs/core/design/07-agent.md`), `roles/tools.md`.

- `core/agent/tools.go`: `numberedOutput`에 바이트 예산 인자를 더한다(기존 호출은 `toolOutputLimit`). `readTool`이 `numberedText` 대신 `numberedOutput(path, text, offset, limit, budget)`을 써서 예산 안에서 줄 단위로 멈추고 머리를 실제 범위로 쓴다(장문 줄의 조각 나누기도 같이 따라온다). 기본 limit은 `numberedOutput` 한 곳에서 200 → 2000이고 `numberedText`는 인자 검증만 남아 기본값 분기를 지운다. `schema.go`의 `read_file`·`read_output` 설명과 `assistant.go` 67행의 설명("defaults to 200")을 2000으로 고친다.
- `core/agent/schema.go`·`core/agent/tools.go`: `read_file` schema에 `paths`(array of string)를 더하고 `required`에서 `path`를 뺀다. `toolArguments`(`tools.go`)에 `Paths []string`. `fileTool` 앞에서 `path`·`paths` 배타, `paths` 1~20개, `paths`와 offset/limit 동시 지정 거부를 검사한다. `paths`는 파일마다 `checkedPath`→`readTool(…, 남은 예산)`을 돌고 오류는 그 자리의 한 줄로 바꾸며, 남은 예산이 머리+한 줄 미만이면 그 파일부터 `not read` 한 줄로 적는다. 경계 거부는 `pathDenial`로 돌려 지금의 거부 횟수에 센다(결과 전체는 성공이지만 denied=true).
- `core/agent/tools.go` `editTool`: 치환 뒤 새 내용에서 치환 시작 줄·끝 줄을 세어 앞뒤 5줄을 `numberedOutput(path, …)`로 돌려준다. `fileTool`의 `edit_file` 분기가 그 문자열을 결과로 쓴다. `write_file`·`delete_file`은 `ok` 그대로다.
- `roles/tools.md`: read_file 문단을 §0대로 고친다. `roles/implementer/tools.md` 7행과 `roles/reviewer/tools.md` 3행의 read_output `default 200`을 2000으로 고친다(`addSharedTools`가 실제 instructions에 넣는 문구다). 그 밖의 역할 계약은 바꾸지 않는다.
- `docs/core/design/07-agent.md` §7.3 표의 `read_file`·`edit_file` 행, §7.4의 "read_file·diff는 꼬리를 자른다"와 read_output 기본값 문구를 현행으로 고친다(read_file도 줄 단위로 멈춘다).
- 생산 변경 예상: Go 약 50~70줄, 문서 약 10줄. 새 설정·표·의존성은 없다.

테스트(`docs/core/TESTS.md`의 FileTools 계약 안에 사례로 더한다, 새 계약 없음):
- `core/agent/contract_file_tools_test.go` `TestFileTools`: §0 확인 (1)~(4). (1)의 잘림 사례는 70 KiB 파일 하나다. (2)는 두 파일과 없는 파일, 그리고 `.git` 경로 하나를 섞어 denied가 참인지 본다.
- `core/agent/contract_output_references_test.go` `TestOutputReferences`: read_output 기본값 사례가 있으면 2000으로 고친다.
- `core/agent/contract_run_temporary_paths_test.go` 35행: `{tmp}` edit_file 기대값 `ok`를 새 결과(앞뒤 5줄)로 고친다.

변경 허용 경로: `core/agent/tools.go`, `core/agent/schema.go`, `core/agent/assistant.go`, `core/agent/contract_file_tools_test.go`, `core/agent/contract_role_tools_test.go`, `core/agent/contract_output_references_test.go`, `core/agent/contract_run_temporary_paths_test.go`, `roles/tools.md`, `roles/implementer/tools.md`, `roles/reviewer/tools.md`, `docs/core/design/07-agent.md`.

완료 조건: §0 확인 (1)~(4)가 테스트로 성립하고 gate exit 0.

## 3. 측정

착륙·재빌드 뒤 운영 세션이 deepseek implementer run 10개를 모아 run당 model_request 수·read_file 이어 읽기 비율·시간을 §0 관측과 비교해 이 절에 적는다. 그 결과가 다음 설계(`delegate-lanes`)의 lane 수 결정 근거다.
