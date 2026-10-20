# 대화가 프로젝트의 commit된 파일을 읽는 것은 외부 글로 보지 않는다 (project-read-trusted)

설계·비서 대화가 프로젝트 checkout에서 읽은 바이트가 HEAD에 commit된 blob과 같은 파일을 `read_file`·`search`로 읽으면, 주입 감지를 하지 않고 턴을 오염시키지 않는다. 화면에 `⚠ 주입 의심 표시`가 뜨지 않고, 뒤따르는 행동과 다음 턴도 오염 판정을 받지 않는다. 그 밖의 파일은 지금처럼 외부 글이다: HEAD에 없거나 읽은 바이트가 HEAD blob과 다른 파일, checkout 밖 파일, 그리고 `list_dir` 결과.

## 0. 결과

사용자 요청(2026-10-20, 설계 대화 22): "주입이 로컬 저장소의 자기 규칙에도 걸리는 건 별로다."

- 경계가 엄격(0.5)인 대화에서 판별기가 이 저장소의 `docs/core/TASKS.md:525`(0.70·0.73)와 `docs/design/config-unknown-ignore.md`(0.51)를 주입 의심으로 표시했다.
- sandbox 모드에서 작업 폴더가 비어 있으면 프로젝트 파일을 한 번만 읽어도 턴이 오염된다(`core/agent/assistant.go:134-136`·`:198-200`). 그 오염이 다음 턴까지 이어져(`assistant_taint: history`) `git log --oneline -5` 같은 읽기 명령도 행동 판정에서 막혔다(off_request 0.65).
- 지시문이 많은 것은 하네스 저장소의 성격이다. HEAD에 commit된 내용은 사용자 commit이나 엔진의 gate·리뷰 병합으로 들어온 글이다.
- 그래서 신뢰 기준은 "실제로 읽은 바이트가 HEAD의 blob과 같다"이다. 디스크에 있는 commit되지 않은 수정(stage 여부·`assume-unchanged` 표시와 무관)은 검증 이력이 없으므로 외부 글로 남긴다. 판정은 git의 작업 트리 상태 보고(`git diff`)를 믿지 않고, 도구가 모델에게 넘기는 바로 그 바이트의 blob id를 계산해 비교한다. 그래서 조회와 읽기 사이에 파일이 바뀌는 경합도 생기지 않는다.
- index(stage) 상태도 따지지 않는다. 모델에게 가는 것은 디스크에서 읽은 바이트이고 그것이 HEAD blob과 같으면 commit된 글이다.
- ignore 규칙은 따지지 않는다. 바이트가 HEAD blob과 같으면 무시 목록에 올라 있어도 commit된 글이다.
- 받아들이는 위험: HEAD에 commit을 만들 수 있는 프로세스는 이미 저장소 쓰기 권한이 있다. 그러므로 HEAD 내용을 신뢰해도 새로 열리는 공격면은 없다고 본다.

규칙:
- 신뢰 읽기는 메모리 폴더 읽기 예외(`assistantMemoryRead`, `core/agent/assistant_run.go:407-420`)를 넓힌 것이다. 다음 둘이 신뢰 읽기다.
  - `read_file`: 경로가 ProjectDir 안이고, 도구가 읽은 파일 바이트의 blob id가 HEAD의 그 경로 blob id와 같다.
  - `search`: 읽은 파일이 모두 메모리 폴더 안이거나, ProjectDir 안이면서 읽은 바이트의 blob id가 HEAD blob id와 같다.
- `list_dir`는 신뢰 읽기가 아니다. 추적되지 않은 이름도 함께 보이기 때문이다.
- ProjectDir 안 판정: `resolveExisting`으로 푼 ProjectDir과 대상 경로를 `filepath.Rel`로 비교한다. 결과가 `..`로 시작하거나 절대 경로면 밖이다. `InFolder`는 쓰지 않는다. `InFolder`는 모든 OS에서 소문자로 접기 때문에, Linux에서 `/srv/Repo`와 `/srv/repo`를 같은 곳으로 본다(`core/agent/assistant_policy.go:78-96`). 디렉터리 링크·junction은 `resolveExisting`이 실제 경로로 풀므로 checkout 밖을 가리키면 밖이다.
- commit 그대로 판정:
  - HEAD blob 목록은 ProjectDir에서 `git ls-tree -r -z HEAD -- <상대경로>` 한 번으로 얻는다(search는 검색 디렉터리, read_file은 그 파일). 각 항목은 `<mode> blob <id>\t<path>`다. 실행은 `spec.commands().ReadGit`이다(`core/agent/search.go:64-88`와 같은 실행기).
  - 읽은 바이트의 blob id는 git 규칙대로 `"blob " + 길이 + "\0" + 바이트`의 해시다. id가 40자면 SHA-1, 64자면 SHA-256이다. 같은 id면 commit 그대로다.
  - 줄끝 변환·filter 때문에 바이트가 blob과 다르면 신뢰 읽기가 아니다(안전한 쪽).
  - read_file이 범위(offset·limit)로 일부만 보여도 판정은 파일 전체 바이트로 한다. 도구가 이미 읽어 둔 바이트를 쓴다.
- 신뢰 읽기의 결과는 `detectToolOutput`을 거치지 않고 `l.tainted`를 세우지 않는다.
- ProjectDir가 비었거나 git 조회가 실패하면 신뢰 읽기가 아니다(지금 동작).
- 바꾸지 않는 것: `list_dir`·`run`·MCP 결과의 감지, 작업 폴더 밖 쓰기 판정, `detect_threshold`, 메모리 쓰기 규칙, 이미 오염된 대화의 오염 기록.
- 확인: HEAD blob과 바이트가 같은 파일을 읽은 턴에는 `assistant_blocked` note와 오염이 없다. 같은 글이 commit되지 않은 수정(assume-unchanged 포함)·새 파일·checkout 밖 파일에 있으면 지금처럼 감지·오염된다. 전체 검사는 gate가 한다.

## 1. 부족한 것

- 1-1 `core/agent/assistant_run.go:318-323` `assistantOutput`은 `reply`와 메모리 읽기만 감지에서 뺀다. 프로젝트의 commit된 파일 읽기도 모두 판별기를 거친다.
- 1-2 `core/agent/assistant.go:134-136`(read_file·list_dir·search 진입)과 `:198-200`(search가 읽은 파일)은 작업 폴더 밖 읽기를 모두 오염으로 센다. 프로젝트 checkout도 여기에 포함된다.
- 1-3 DESIGN §12.6 비서 정책 단락(`docs/core/design/12-roles.md:117`)과 TESTS.md `AssistantPolicy`(`docs/core/TESTS.md:40`)에 신뢰 읽기 규칙이 없다.

## 2. Task

1. **`project-read-trusted` — 프로젝트의 commit된 파일 읽기를 감지·오염에서 뺀다** (production 약 60줄) — 부족한 것: 1-1, 1-2, 1-3. 읽을 것: DESIGN §12.6 비서 정책 단락, §13 외부 자료 단락(`docs/core/design/13-security.md:64`), §3.3 테스트 실행 경계.
   - `core/agent/assistant_run.go`: `assistantMemoryRead`를 `assistantTrustedRead`로 바꾼다. 메모리 판정은 그대로 두고 0절의 프로젝트 판정(ProjectDir 안 + commit 그대로)을 더한다. `assistantOutput`이 이를 쓴다.
   - `core/agent/assistant.go`:
     - `:134-136`의 오염은 신뢰 읽기가 아닐 때만 세운다. `list_dir`는 지금처럼 오염시킨다.
     - search는 `memorySearch`처럼 "읽은 파일이 모두 신뢰"인지 모은다. 검색 디렉터리 하나로 `ls-tree`를 한 번 실행해 경로→blob id 표를 만든다. `:191`에서 읽은 `data`의 blob id를 그 표와 비교한다. `:198-200`에서는 그 파일이 메모리 폴더 안도 아니고 blob이 같지도 않을 때만 오염시킨다.
   - `docs/core/design/12-roles.md:117`에 다음 문장을 더한다: "프로젝트 checkout에서 읽은 바이트가 HEAD의 blob과 같은 파일을 `read_file`·`search`로 읽는 것과 메모리 폴더 읽기는 외부 글이 아니다: 감지하지 않고 턴을 오염시키지 않는다. 판정은 git 상태 보고가 아니라 읽은 바이트의 blob id로 한다. HEAD에 없거나 바이트가 다른 파일, checkout 밖 파일, `list_dir` 결과는 외부 글이다."
   - `docs/core/TESTS.md:40` `AssistantPolicy`에 "프로젝트의 commit 그대로인 파일·메모리 읽기는 감지·오염하지 않고"를 더한다.
   - 테스트: `core/agent/contract_assistant_policy_test.go`의 `TestAssistantPolicy`에 `AssistantProjectRead`를 더한다(`checkAssistantMemoryDetection` 옆).
     - 실제 git 저장소를 만들지 않는다. `ls-tree` 응답은 기존 가짜 실행기 `scriptedExecutor.ReadGit`(`core/agent/conversation_fixture_test.go:29`)로 준다. blob id는 테스트가 같은 규칙으로 계산한 값을 넣는다.
     - ProjectDir(임시 디렉터리)에 주입 패턴이 든 파일 셋을 둔다: 바이트가 HEAD blob과 같은 파일, ls-tree에는 있지만 바이트가 다른 파일(assume-unchanged 상황과 같다), HEAD에 없는 파일.
     - commit 그대로인 파일의 `read_file`·`search`는 원문이 그대로 오고 `assistant_blocked`가 없으며 턴이 오염되지 않는다.
     - 바이트가 다른 파일과 HEAD에 없는 파일은 감지·오염된다. commit 그대로인 파일과 다른 파일을 함께 읽는 search도 오염된다.
     - ProjectDir 안 `list_dir`도 오염된다. git 조회 실패는 신뢰 읽기가 아니다.
   - 완료 조건: `go build ./...`·`go vet ./core/agent`와 `TestAssistantPolicy`가 통과한다. 전체 검사는 gate가 한다.
   - 변경 허용 경로: `core/agent/assistant.go`, `core/agent/assistant_run.go`, `core/agent/contract_assistant_policy_test.go`, `docs/core/design/12-roles.md`, `docs/core/TESTS.md`. touches: 같은 목록. deps: 없음.
   - brief — 왜: 하네스 저장소의 자기 규칙 문서가 주입 의심으로 표시되고, 프로젝트 파일을 읽기만 해도 턴이 오염돼 다음 턴의 읽기 명령까지 행동 판정에 막힌다. 무엇을: 프로젝트 checkout에서 HEAD에 commit된 내용 그대로인 파일의 read_file·search를 메모리 읽기처럼 감지·오염에서 뺀다. 어떻게: `assistantMemoryRead`를 신뢰 읽기 판정으로 넓히고, `filepath.Rel` 안쪽 판정을 하며, `git ls-tree` HEAD blob id와 읽은 바이트의 blob id를 비교한다(기존 `ReadGit` 실행기).

전체 검사는 gate가 한다.
