# 관련 파일 집계의 read를 읽기 성공 note로 센다 (read-note)

_revision 2 (2026-10-21): r1 지적 반영 — 집계는 note의 키 존재로 판정한다(`submit_files`가 변경 없음일 때 `null`이어도 edited를 비운다; 원인은 encoder의 nil/빈 목록 구별에 기대는 것이라 키 존재 검사로 없앤다). 테스트는 최종 집계뿐 아니라 implement run의 `read_files` note 목록 자체를 단언해 추천 밖 파일(missing)의 오기록도 잡는다. edit-batch는 revision 7·G-279로 등록됐고(모든 submit에 `submit_files`), 행 번호는 main 3de44cc5 기준으로 고쳤다._

## 0. 결과

사용자 요청(2026-10-21): 관련 파일 집계(DESIGN §12.9 RelevantFiles)의 read가 tool-steps(G-273)로 생긴 `read_file` `paths` 읽기를 통째로 놓친다. 결과 글자를 파싱해 파일별 성공을 추정하는 방식은 쓰지 않는다(edit-batch 리뷰 r2~r5가 그 방식의 결함을 거듭 지적했다). 읽기를 실행한 쪽이 사실을 남기고 집계는 그것만 읽어 원인을 없앤다.

- implementer run의 `read_file`이 worktree 파일의 머리(`<path>: N lines, showing a-b`)를 돌려줄 때마다 그 호출이 돌려준 파일 목록을 run event에 note `{"read_files":["core/a.go","core/b.go"]}`로 남긴다. 단일 `path` 호출과 `paths` 호출이 같은 note다. 목록은 호출이 돌려준 순서이고 경로는 경계 검사가 푼 worktree 상대 해석 경로다(쓰기 알림이 쓰는 것과 같은 경로, §7.8). 빈 범위 `showing 0-0`도 머리를 돌려준 것이므로 들어간다.
- 들어가지 않는 것: `tool_error:`·`tool_denied:`(없는 파일·경계 밖·NUL)인 파일, `paths` 예산 부족으로 `<path>: not read (64 KiB reached)`가 된 파일, `{tmp}` 읽기. 한 호출에서 돌려준 파일이 없으면 note가 없다. 다른 역할(reviewer·maestro·retro·designer)은 note를 남기지 않는다. 집계가 implement run만 읽고 review run의 event를 늘리지 않기 위해서이며, `ruleState`의 쓰기 알림이 implementer에만 적용되는 것과 같은 규칙이다.
- note는 그 호출의 tool_result event 바로 뒤에 남는다(§7.8의 `watch` note와 같은 자리). 모델 대화에는 들어가지 않는다. 콘솔 로그는 다른 note와 같이 보이며 바꾸지 않는다.
- 관련 파일 집계의 read는 round 1 implement run의 `read_files` note 전체의 합집합이다. tool 호출 인자·결과 글자를 읽지 않으므로 `paths`·단일 `path`·이어 읽기(offset>1, 같은 파일 한 번)가 한 규칙으로 센다. edited는 edit-batch(G-279)가 모든 submit 때 남기는 `submit_files` note의 마지막 것이며, 두 note를 한 함수가 한 번의 event 순회로 읽는다. 판정은 note 객체에 그 키가 있는지로 한다: `submit_files` 키가 있으면 값이 `null`(`SubmitTree`가 변경 없음에 nil을 돌려준다)이든 빈 배열이든 edited를 비우고 그 목록으로 채운다. 그래서 변경 → 범위 안내 → 전부 되돌림 → 재제출이면 edited가 빈다. 경로는 두 note 모두 worktree 상대 `/` 경로라(`checkedPath`의 `rel`, `git diff --name-only -z`) 집계가 정규화하지 않는다. unused·missed 규칙은 그대로다.
- tool_result 저장 뒤 note 저장 전에 프로세스가 죽으면 그 호출의 읽기는 집계에 빠진다. `watch` note와 같은 창이며, §4.7의 `# Restart`가 마지막 tool의 실행 여부를 보장하지 않는 것과 같은 수준이다. 집계는 지표라 보정하지 않는다.
- 확인: (1) `paths: [src/f05.go, src/missing.go, src/f06.go]` 호출의 note가 `[src/f05.go, src/f06.go]`이고 집계 read에 f05·f06이 있다, (2) 70 KiB인 f07과 f08을 `paths`로 읽으면 note가 `[src/f07.go]`이고 f07은 read, f08은 unused다, (3) `{tmp}/src/f09.go`를 write_file로 만들고 read_file로 읽으면 note가 없고 f09는 unused다, (4) 기존대로 단일 `path` f00은 note `[src/f00.go]`와 read, `offset: -1`인 f03은 note 없이 unused다, (5) 마지막 `submit_files`가 `null`이면 edited가 빈다.

### 관측 (2026-10-21, main 3de44cc5, `.theora/data/core.sqlite3`, G-276 theora-compare-ds-grok-2 round 1 implement run)

- p2-deepseek(run 8215, coral/deepseek-v4.1-flash-fast): `read_file` 호출 중 `paths` 호출 9번·22개 파일. prepare가 추천한 11개 중 7개(`core/codex/auth.go`·`catalog.go`·`client.go`·`query.go`·`quota.go`, `core/claude/options.go`·`quota.go`)는 `paths`로만 읽혔고 단일 `path`로 읽힌 추천 파일은 2개(`cmd/theora/account_state.go`, `core/codex/options.go`)다. capture의 `relevant_files_used` read는 그 2개뿐이다. 같은 Task의 p2-grok(xai/grok-4.7)은 `paths` 호출 0번에 read 7개다. 나머지 4 Task(p1·p3)는 `paths` 호출이 없다.
- run 8215의 event는 model_request·model_response·tool_call·tool_result 각 269개이고 note는 없다(§7.8 쓰기 알림이 없었다).
- `countRelevantTools`(`core/engine/relevant_used.go` 161행)는 tool_call event를 call id로 모은 뒤 tool_result의 결과 접두(`tool_error:`·`tool_denied:`)로 호출 전체를 거르고, 호출 인자의 최상위 `path`가 비면 건너뛴다(182행). `paths` 호출은 `path`가 없어 전부 빠진다. `collectRelevantUsed`(110행)가 capture 시작(`capture_sync.go` 39행)에 round 1 implement run의 event로 부른다. 집계 결과의 소비자는 capture note와 `contract_relevant_test.go` `caseRelevantFilesUsageNote`뿐이다(저장소 grep; `docs/design/jev-usage.md`의 측정 스크립트는 `.theora/tmp` 사본이다).
- `executeToolObserved`(`core/agent/tools.go` 57행)는 `read_file`·`Paths != nil`이면 `readFiles(spec, paths)`(66행→251행)로 보내고, `readFiles`는 파일마다 `fileTool(spec, {Path}, "read_file", nil, budget)`(272행)을 부른다. rules를 nil로 넘기므로 지금은 어떤 규칙도 `paths` 읽기를 관측하지 않는다. 예산이 모자라면 `readTool`→`numberedOutput`(327행)이 `"", nil`을 돌려주고(353행 주석) `readFiles`가 `not read` 상태 줄로 바꾼다. 오류는 `toolFailure`로 그 자리 한 줄이다. 단일 `path`는 `fileTool(spec, args, call.Name, rules, toolOutputLimit)`(79행)→`readTool`이다.
- `fileTool`(186행)은 `{tmp}` 경로면 `rules = nil`로 두고, `checkedPath`(`paths.go` 16행)가 링크를 푼 worktree 상대 경로 `rel`을 돌려주며 그 뒤의 `path`가 그것이다. 쓰기 알림 `rules.after`(`rules.go` 37행)도 `filepath.ToSlash(path)`를 쓴다.
- `ruleState`(`rules.go` 22행)는 `notes []ruleNotice`를 모으고 `loop.finishCall`(`loop.go` 442행)이 tool_result event를 남긴 뒤 `ruleNotes()`(`rules.go` 104행)로 `{"watch": note}` Note event를 남긴다. engine의 Sink(`stages.go` 116행)는 kind를 그대로 `Store.AppendEvent`로 저장하고 events.kind CHECK에 `note`가 있다(§5). 집계는 이미 같은 run events의 note(`relevant_files`·`relevant_files_used`)를 읽는다.
- 콘솔 로그의 `consoleEventSummary`(`cmd/theora/console_log_summary.go` 387행)는 아는 키(`operator_action`·`line_grant`·`design_stream`) 밖의 note를 `briefer.EventSummary`로 보인다. `watch` note가 그렇게 보인다.
- edit-batch(revision 7, G-279 등록·설계 발행 3de44cc5): `readFiles`를 `fileBatch(spec, name, items, rules)`로 일반화해 `fileTool(spec, item, name, rules, budget)`을 부르고, implementer run은 allowed가 비어도 `CheckAdjacent`를 연결해 `checkSubmitScope`가 모든 submit에 `SubmitTree`의 files를 `submit_files` note로 남기며(변경 없음이면 `ChangedFiles`가 nil이라 `null`로 저장된다, `core/gitops/changes.go` 120행·`submit_tree.go` 56행), `collectRelevantUsed`가 마지막 `submit_files`를 `path.Clean` 정규화로 읽고 `countRelevantTools`는 read만 남긴다. 이 Goal은 그 위에서 쓴다.

## 1. 부족한 것

1. 집계가 tool 호출 인자(최상위 `path`)와 결과 접두를 해석해 읽기를 추정한다. 인자 모양이 바뀌면(`paths`) 집계가 깨지고, 결과 글자로 파일별 성공을 가리려면 edit-batch 리뷰가 지적한 결함(파일별 실패·예산 부족·경로 개행·상태 줄 절단)을 다시 만난다.
2. 읽기를 실제로 실행하고 성공 여부를 아는 자리(`fileTool`·`readTool`)가 그 사실을 어디에도 남기지 않는다.

## 2. Task

### read-note — read_file이 돌려준 파일을 note로 남기고 집계가 그것을 읽는다

읽을 것: 본 설계 §0~2, DESIGN §7.3 "저장소 tool" 표·§7.8(`docs/core/design/07-agent.md`), §12.9(`docs/core/design/12-roles.md`), edit-batch 설계의 집계 단락(`docs/design/edit-batch.md`).

- `core/agent/rules.go`: `ruleState`에 `read []string`. 메서드 `readFile(spec Spec, path string)`: `r == nil || spec.Role != "implementer"`면 아무것도 하지 않고, 아니면 `filepath.ToSlash(path)`를 `read`에 더한다. `ruleNotes()`는 기존 `watch` 루프 뒤에 `read`가 비어 있지 않으면 `emit(Note, map[string]any{"read_files": read})` 한 번을 하고 비운다. 같은 호출에서 `watch`와 `read_files`가 함께 나오는 경우는 없다(읽기는 쓰기 알림을 만들지 않는다).
- `core/agent/tools.go` `fileTool`의 `read_file` 분기: `readTool`이 오류 없이 비어 있지 않은 글을 돌려주면 `rules.readFile(spec, path)`를 부른다. `{tmp}` 읽기는 이 분기 앞에서 `rules`가 nil이 되어 자연히 빠진다. `fileBatch`(edit-batch)가 `fileTool`에 `rules`를 넘기는지 확인하고 nil이면 `rules`로 바꾼다. 그 밖의 `executeToolObserved` 분기·결과 형식은 바꾸지 않는다.
- `core/engine/relevant_used.go`: `countRelevantTools`를 note만 읽는 함수로 바꾼다. kind가 `note`인 event를 `map[string]json.RawMessage`로 풀어, `read_files` 키가 있으면 그 배열을 read 집합에 더하고, `submit_files` 키가 있으면 edited를 비운 뒤 그 배열로 채운다(`null`이면 빈 채로 둔다. 마지막 `submit_files`가 남는다는 edit-batch 규칙). Go의 JSON decoder는 키 부재와 `null`을 구별하지 못하므로 구조체 대신 키 존재로 판정한다. tool_call·tool_result 수집, call id 대응, 결과 접두 검사, 인자 파싱, 경로 정규화(`path.Clean`·`\` 치환, edit-batch가 `submit_files`에 남긴 것 포함)와 그 import(`codex`·`agent`·`path`·`strings`)를 지운다. 두 note의 경로는 이미 worktree 상대 `/` 경로다. edit-batch가 `collectRelevantUsed`에 `submit_files` 읽기를 따로 두었으면 이 함수로 합친다. capture에서 Git을 새로 부르지 않는 것은 그대로다.
- `docs/core/design/07-agent.md` §7.8: "allowed·test_deleted를 각각 run당 한 번 note에 남기고…" 문장 뒤에 한 문장: implementer의 `read_file`이 머리를 돌려준 worktree 파일은 호출마다 `read_files` note(해석 경로 목록)로 남기며 오류·거부·`not read`·`{tmp}` 읽기는 넣지 않고 모델에는 보내지 않는다. `docs/core/design/12-roles.md` §12.9: 실제 사용 기록 문장에 read의 출처(round 1 implement run의 `read_files` note 합집합, 인자·결과 글자 해석 없음)를 더한다. 지금 §12.9에는 `relevant_files_used`를 말하는 문장이 없으므로(TESTS.md RelevantFiles 계약이 §12.9를 가리킨다) edit-batch가 그 문장을 더하지 않았으면 이 Task가 read·edited·unused·missed를 한 문장으로 적는다.
- 생산 변경 예상: Go 약 +10 −25줄(agent +10, engine −25), 문서 2~3줄. 새 설정·표·의존성·tool 인자는 없다.

테스트(기존 계약 안에 사례로 더한다, 새 계약 없음):
- `core/engine/contract_relevant_test.go` `caseRelevantFilesUsageNote`(`TestRelevantFiles`의 사례, fixture 2층: 실제 worktree 파일·실제 agent 루프·가짜 provider): §0 확인 (1)~(5). 사례 시작에 `src/f07.go`를 2,200줄(각 32바이트, `package src` 뒤 주석 줄)로 다시 쓰고 commit·`moveMain`한 뒤 prepare한다. provider 응답에 `read_file {"paths":["src/f05.go","src/missing.go","src/f06.go"]}`, `read_file {"paths":["src/f07.go","src/f08.go"]}`, `write_file {"path":"{tmp}/src/f09.go","content":"package src"}`, `read_file {"path":"{tmp}/src/f09.go"}`를 더한다. 단언은 둘이다: (a) round 1 implement run의 note event 중 `read_files` 키가 있는 것의 목록이 순서대로 `[[src/f00.go], [src/f05.go, src/f06.go], [src/f07.go]]`와 같다(missing·f08·`{tmp}`·offset -1이 어디에도 없고 note 수가 정확히 셋), (b) capture의 `relevant_files_used`가 edit-batch가 정한 edited·missed 위에 read `[src/f00.go, src/f05.go, src/f06.go, src/f07.go]`이고 unused에서 f05·f06·f07을 빼고 f08·f09는 남긴다. (5)는 기존 사례 안에서 edit_file로 바꾼 파일을 같은 내용으로 되돌린 뒤 submit하는 흐름이 없으므로, 두 번째 submit을 더하지 않고 `countRelevantTools`의 입력 표 한 줄로 둔다: `{"submit_files":["src/f01.go"]}` 뒤 `{"submit_files":null}`인 note 둘을 주면 edited가 빈다. 별도 agent 계약은 두지 않는다. 단일 `path`·offset -1 사례는 지금 그대로다.

변경 허용 경로: `core/agent/rules.go`, `core/agent/tools.go`, `core/engine/relevant_used.go`, `core/engine/contract_relevant_test.go`, `docs/core/design/07-agent.md`, `docs/core/design/12-roles.md`.

완료 조건: §0 확인 (1)~(5)가 테스트로 성립하고 gate exit 0.

선행: G-279 edit-batch의 Task(`edit-batch/edit-batch`). `fileBatch`의 `rules` 인자와 `submit_files` note 위에서 쓴다.

## 3. 측정

착륙·재빌드 뒤 운영 세션이 deepseek implementer run 10개의 `relevant_files_used`에서 추천 파일 중 read 비율과 `paths`로만 읽힌 추천 파일 수를 §0 관측(p2-deepseek: 추천 11, read 2, `paths`로만 읽힌 추천 7)과 비교해 이 절에 적는다.
