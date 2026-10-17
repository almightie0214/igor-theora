# Phase 1 Task 큐

> 각 Task는 PR 하나다. base는 `core/p1`. 순서는 의존 관계가 허용하는 한 바꿀 수 있고, 의존이 없는 Task는 병렬로 진행할 수 있다.
> 모든 Task에 공통인 완료 조건: `theora gate` exit 0 (DESIGN §16.6. 그 전에 쓴 항목의 `scripts/check.*`는 `theora gate`로 읽는다), [`DESIGN.md`](DESIGN.md) §3 예산 준수, [`REVIEW-PROTOCOL.md`](REVIEW-PROTOCOL.md)의 `PASS`.
> "줄 수 가이드"는 production logical lines의 권장치다. 넘기면 PR에 사유를 적는다. 합계 15,000은 하드 상한이다.

| Task | 내용 | 의존 | 줄 수 가이드 |
| --- | --- | --- | ---: |
| P1-T00 | 브랜치 수술: 기존 코어 제거, 정책 테스트·검사 스크립트 | — | 0 (+ 테스트) |
| P1-T01 | `core/graph` 모델·DAG·상태 전이 | T00 | 600 |
| P1-T02 | `core/store` SQLite | T01 | 800 |
| P1-T03 | `core/gitops` | T00 | 1,200 |
| P1-T04 | `core/gate` | T00 | 700 |
| P1-T05 | `core/codex` (PKCE 로그인 포함) | T00 | 1,700 |
| P1-T06 | `core/agent` + 역할 계약 재작성 | T05 | 2,400 |
| P1-T07 | `core/engine` + 오프라인 e2e | T02 T03 T04 T06 | 2,400 |
| P1-T08 | `core/config` + `cmd/theora` | T07 | 1,100 |
| P1-T09 | 실계정 수용 | T08 | 0 |

---

## P1-T00 — 브랜치 수술

**목표.** `core/p1`에서 기존 코어를 제거하고, 이후 모든 PR이 통과해야 하는 기계 검사를 세운다. 이 PR 뒤로 `main`의 기존 코어 수정은 중단한다 (DESIGN §2.3).

**선행 (사용자 또는 구현자, 한 번).**

```bash
git tag -a legacy-core 1bc7bb63ab3637c171c07d96e9735d2a40cc8d5e -m "pre-refoundation core"
git push origin legacy-core
git checkout -b core/p1 main && git push -u origin core/p1
```

**삭제 (정확히 이 목록).**

- `internal/` 전체, 단 `internal/structurecheck/`는 남긴다.
- `cmd/bridge`, `cmd/maestro`, `cmd/theora-setup`, `cmd/theora-ui`. `cmd/structurecheck`는 남긴다.
- `web/` 전체.
- `scripts/*.ps1` 전체.
- `roles/fixer`, `roles/maestro-conductor`, `roles/budget-conductor`. `roles/implementer`, `roles/reviewer`는 남긴다 (T06에서 다시 쓴다).
- `docs/` 아래 전체, 단 `docs/core/`, `docs/code-structure-policy.md`, `docs/design/M1-B0-REPOSITORY-STRUCTURE-GATE.md`는 남긴다.

**추가·수정.**

- `go mod tidy`. 결과 `go.mod`의 직접 의존은 `modernc.org/sqlite`, `golang.org/x/sys`의 부분집합이어야 한다 (`go-isatty`는 사라진다). 아직 쓰는 코드가 없어 둘 다 사라져도 된다.
- `AGENTS.md`를 80줄 이하로 다시 쓴다. 내용: 저장소 정본은 `docs/core/DESIGN.md`와 `docs/code-structure-policy.md`; merge 조건은 `scripts/check` exit 0 + `REVIEW-PROTOCOL.md`의 PASS; main 직접 push 금지; 기존 코어는 태그 `legacy-core`에 있으며 import 금지. 기존 AGENTS.md의 Flow/Crew/Studio 소유권·Bootstrap merge·Agent Run 예산 절은 **삭제**한다 (단, "관리형 Agent Run에 step cap을 두지 않는다"는 한 문장은 DESIGN §7.6에 이미 있으므로 AGENTS에서 링크한다).
- `README.md`를 80줄 이하로 다시 쓴다: 한 문단 소개, Phase 1 루프 그림(DESIGN §0.3), 시작 방법은 "P1-T08 이후 `theora init`" 한 줄, 문서 링크 3개, 계보 링크(기존 README의 "참고 계보" 절은 유지).
- `docs/README.md`를 30줄 이하로: 읽는 순서 = DESIGN → TASKS → REVIEW-PROTOCOL → IMPLEMENTER-BRIEF → code-structure-policy.
- `docs/legacy.md` 신설 (20줄 이하): 태그 `legacy-core`, 삭제한 디렉터리 목록, "참고용 읽기는 `git show legacy-core:<path>`", 옛 Issue는 닫지 않고 라벨 `legacy`로 분류한다는 안내.
- `core/policy/doc.go` (패키지 주석만)와 `core/policy/policy_test.go`: DESIGN §3.4의 7개 검사 전부. 지금은 `core/`에 코드가 없으므로 모두 통과하되, 각 검사는 **고정 fixture로 실패하는 입력을 한 번씩 검증**한다 (예: 임시 디렉터리에 `_windows_test.go`를 만들어 검사 함수가 그것을 잡는지). 검사 함수는 경로를 인자로 받는 순수 함수로 두어 fixture 테스트가 가능하게 한다.
- `scripts/check.sh`, `scripts/check.ps1`: 순서대로 `gofmt -l`(출력 있으면 실패) → `go build ./...` → `go vet ./...` → `go test ./... -count=1` → structurecheck 빌드·실행(exit 전달) → `go test ./core/policy/ -count=1 -v` → `core/**` logical lines 합계 출력. 하나라도 실패하면 즉시 비0 종료. 두 스크립트의 동작은 같아야 한다.
- `.gitignore`에 `/.theora/`가 이미 있다. 유지.

**변경 허용 경로.** 위 삭제 목록, `AGENTS.md`, `README.md`, `docs/README.md`, `docs/legacy.md`, `core/policy/**`, `scripts/check.*`, `go.mod`, `go.sum`.

**완료 조건.**

1. `git ls-files internal cmd web roles docs scripts | sort`의 결과가 정확히: `cmd/structurecheck/**`, `internal/structurecheck/**`, `roles/implementer/agent.md`, `roles/reviewer/agent.md`, `docs/README.md`, `docs/legacy.md`, `docs/code-structure-policy.md`, `docs/design/M1-B0-REPOSITORY-STRUCTURE-GATE.md`, `docs/core/*.md`, `scripts/check.sh`, `scripts/check.ps1`.
2. `scripts/check.sh` exit 0 (Linux), `scripts/check.ps1` exit 0 (Windows, 구현자가 원문 첨부).
3. `git grep -nE 'internal/(flow|studio|bridge|crew|maestro)' -- ':!docs/legacy.md' ':!docs/core/DESIGN.md' ':!roles/' | grep -v 'legacy-core:'` 결과 없음. (`legacy-core:` 접두가 붙은 인용은 허용. `roles/`는 T06에서 다시 쓰므로 제외하며, T06의 완료 조건에 같은 grep을 `roles/` 포함으로 추가한다.)
4. `TestPolicyImports`, `TestPolicyLineBudget`, `TestPolicyTableCount`, `TestPolicyNoPlatformTests`, `TestPolicyForbiddenIdentifiers`, `TestPolicyNoDirectClock`, `TestPolicyModuleDependencies` 가 존재하고 각각 통과 입력과 실패 fixture를 둘 다 검증한다.

**범위 밖.** `core/` 아래 production 코드, 역할 계약 재작성, 새 문서.

---

## P1-T01 — `core/graph`

**목표.** Goal·Task·edge의 순수 모델과 상태 전이. sqlite·시간·I/O 없음.

**산출물.**

- 타입: `Goal{ID, Title, Spec}`, `Task{GoalID, ID, Title, Spec, Status, Attempt, BlockedReason, MergedCommit}`, `Edge{GoalID, From, To}`, `Status` 문자열 enum(§4.2), `Failure` 문자열 enum(§4.4).
- `ParseGoalSpec([]byte) (Goal, []Task, []Edge, error)`: §10의 JSON과 검증 규칙 전부. 오류는 어떤 규칙이 깨졌는지 구분되는 타입(`SpecError{Rule, Path}`).
- `Validate(tasks, edges) error`: DAG(사이클 검출, 사이클 경로를 오류에 포함), deps 존재, 중복.
- `Ready(tasks, edges) []TaskRef`: §4.2 pending→ready 조건을 만족하는 Task를 **결정적 순서**(deps 수 적은 순, 같으면 id 사전순)로.
- `Startable(ready []TaskRef, running []Task) []TaskRef`: §4.5의 `touches` 배제. `TouchesOverlap(a, b []string) bool`(정규화·접두 비교, 빈 목록 = 전체).
- `Transition{From, To Status; Reason string; Failure Failure}`와 `Next(task Task, ev Event) (Transition, error)`: §4.2 전이 표를 그대로 코드로. 표에 없는 조합은 `ErrTransitionNotAllowed`(어떤 from/to였는지 포함). `Event`는 `AttemptStarted`, `AttemptFailed{Failure}`, `AttemptMerged{Commit}`, `Reset`, `Retry`, `Answer`, `DirtyWaitExceeded` 일곱 가지. `AttemptFailed`의 attempt 소모 여부는 §4.4 표를 따른다.
- `GoalStatus(tasks) string` 파생값.

**변경 허용 경로.** `core/graph/**`, `docs/core/DESIGN.md`(설계 결함 수정만).

**완료 조건.**

1. `TestParseGoalSpecRejectsEachRule`: 테이블 테스트로 §10 검증 규칙 하나당 최소 1개의 거부 입력 (id 형식, 중복 id, 없는 dep, 자기 dep, 사이클 3노드, title 길이, spec 크기, 모르는 키, `touches`의 절대 경로·`..`·51개).
   `TestStartableExcludesOverlappingTouches`: 접두 겹침, 대소문자·`\\` 정규화, 빈 `touches`는 혼자 실행.
2. `TestValidateReportsCyclePath`: 사이클 오류에 경로가 들어 있다.
3. `TestReadyOrderIsDeterministic`: 같은 입력을 섞어 넣어도 같은 순서.
4. `TestNextCoversTransitionTable`: §4.2 표의 모든 허용 전이 + 금지 전이 표본 10개 이상.
5. `TestAttemptCountingRules`: `interrupted`·`provider_unavailable`·`provider_rejected`·`needs_input`·`Reset`은 attempt를 늘리지 않고, 다른 실패는 늘리며, `max_attempts`에서 blocked, `Retry`는 0으로 돌리고 `Answer`는 유지한다.
6. 패키지가 `database/sql`, `time`, `os`를 import하지 않는다.

**범위 밖.** 저장, 스케줄링.

---

## P1-T02 — `core/store`

**목표.** §5 schema와 그 위의 모든 읽기·쓰기. 다른 패키지는 SQL을 쓰지 않는다.

**산출물.**

- `core/store/schema.sql`(§5 그대로, embed), `Open(path) (*Store, error)`(디렉터리 생성, PRAGMA, 멱등 schema), `Close`.
- 쓰기: `AddGoal(ctx, Goal, []Task, []Edge)` 한 트랜잭션(중복이면 아무것도 쓰지 않음), `ApplyTransition(ctx, TaskRef, graph.Transition, now)` (상태·attempt·blocked_reason·merged_commit·updated_at를 전이에 따라 갱신하는 **유일한** Task 수정 경로), `StartRun(ctx, Run) (id int64, err error)`(id는 `runs.id`가 발급), `FinishRun(ctx, runID int64, status, failure, result, usage, finishedAt)`, `AppendEvent(ctx, runID int64, kind, payload, at)`.
- 읽기: `Goals`, `Tasks(goalID)`, `Task(ref)`, `Edges(goalID)`, `RunningTasks`, `OpenRuns(ref)`, `Runs(ref, attempt?)`(id 오름차순), `Events(runID)`, `LastRun(ref, stage)`(id가 가장 큰 행).
- `Store`에는 UPDATE/DELETE events 경로가 없다.

**변경 허용 경로.** `core/store/**`, `docs/core/DESIGN.md` §5(설계 결함 수정만).

**완료 조건.**

1. `TestOpenIsIdempotent`: 같은 파일을 두 번 열어도 schema 오류 없음. 테이블 수 5.
2. `TestAddGoalIsAtomic`: 두 번째 Task가 FK/중복으로 실패하면 Goal도 남지 않는다.
3. `TestApplyTransitionIsTheOnlyWriter`: 모든 상태 변화 테스트가 `ApplyTransition`을 거친다. 허용되지 않은 전이는 DB를 바꾸지 않는다.
4. `TestForeignKeysEnforced`: 없는 run에 event를 넣으면 실패.
5. `TestEventsAreAppendOnly`: 공개 API에 수정·삭제가 없음을 reflect로 확인 (메서드 이름에 `Update`/`Delete`/`Remove`가 `Event`와 함께 등장하지 않음) + 100개 append 후 seq 단조 증가.
6. `TestSchemaMatchesDesign`: `schema.sql`의 `CREATE TABLE` 문이 DESIGN §5의 코드 블록과 공백 정규화 후 동일하다 (문서를 읽어 비교).

**범위 밖.** migration, 백업, 다중 연결.

---

## P1-T03 — `core/gitops`

**목표.** §9의 git 조작 전부. 실제 git CLI만 사용.

**산출물.**

- `Open(ctx, projectPath, branch) (*Repo, error)`: §9의 요건 검사(git 버전, toplevel 일치, non-bare, 브랜치 존재, 경로 길이).
- `Head(ctx) (commit, error)`, `AddWorktree(ctx, path, branch, base)`, `RemoveWorktree(ctx, path, branch)`, `Capture(ctx, worktree, message) (commit, error)` (빈 변경이면 `ErrNothingToCommit`), `Salvage(ctx, worktree, base, patchPath) (bytes int, error)`(§9, 임시 index 사용), `ChangedFiles(ctx, base, head) ([]string, error)`, `Diff(ctx, base, head) ([]byte, truncated bool, error)`(상한 인자), `DiffStat`, `PrepareIntegration(ctx) (path, error)`(integration worktree 생성·재생성), `Merge(ctx, integrationPath, head, candidate) (merged commit, error)`(ff면 candidate 그대로, 아니면 `--no-ff` 커밋; conflict면 abort 후 `ErrMergeConflict{Files}`), `UpdateBranch(ctx, new, expectedOld) error`(CAS 실패는 `ErrBranchMoved{Actual}`), `PrimaryCheckout(ctx) (path string, checkedOut bool, clean bool, err error)`, `FastForwardCheckout(ctx, path, commit) error`.
- 모든 호출은 §9의 `-c` 옵션·환경을 공통 runner 하나로 적용한다. 출력 상한 1 MiB.

**변경 허용 경로.** `core/gitops/**`, `docs/core/DESIGN.md` §9(설계 결함 수정만).

**완료 조건.** 모든 테스트는 `t.TempDir()`에 `git init`한 실제 저장소를 쓴다.

1. `TestOpenRejectsBareLinkedAndWrongBranch`: bare 저장소, linked worktree 경로, 없는 브랜치 각각 거부.
2. `TestCaptureCommitsOnlyTrackedChanges`: `.gitignore`된 파일은 커밋되지 않고, 변경 없음은 `ErrNothingToCommit`. `TestSalvageIncludesUntrackedAndLeavesIndexUntouched`.
3. `TestMergeFastForwardAndNoFF`: head 불변이면 ff, 이동했으면 merge commit(부모 2개).
4. `TestMergeConflictAbortsCleanly`: conflict 후 integration worktree가 깨끗하고 `ErrMergeConflict.Files`에 파일명.
5. `TestUpdateBranchCAS`: expected_old 불일치 시 ref 불변, `ErrBranchMoved.Actual` 정확.
6. `TestPrimaryCheckoutDirtyDetection`: tracked 수정은 dirty, untracked만 있으면 clean.
7. `TestHooksAreDisabled`: 실패하는 `pre-commit`·`post-merge` hook을 심어도 Capture·Merge가 성공한다.
8. `TestNoForbiddenGitArguments`: 패키지 소스의 문자열 리터럴에 `--force`(단 `worktree remove --force` 1곳 제외), `reset`, `clean`, `push`가 없다.
9. Windows에서도 동일 테스트 통과 (구현자 첨부).

**범위 밖.** 원격 push, submodule, LFS, GPG.

---

## P1-T04 — `core/gate`

**목표.** §6. 명령 목록을 대상 디렉터리에서 실행하고 결과를 구조화한다.

**산출물.**

- `Run(ctx, dir string, commands [][]string, opts Options) (Report, error)`; `Report{Commands []CommandResult; Passed bool}`, `CommandResult{Argv, ExitCode, Stdout, Stderr []byte, StdoutTruncated, StderrTruncated bool, Duration}`.
- `Options{Timeout, OutputLimit, Env map[string]string}`; 환경은 §6 허용 목록만 상속.
- 프로세스 그룹 시작·종료: `process_unix.go`(`//go:build !windows`), `process_windows.go`. 이 두 파일이 §3.2가 허용하는 유일한 플랫폼 분기다. T06의 agent `run` tool은 이 패키지의 단일 명령 실행 함수 `RunCommand(ctx, dir, argv, Options) (CommandResult, error)`를 import해서 쓴다 (DESIGN §2.2 `agent → gate`). 프로세스 실행 코드는 저장소에 한 벌만 있다.
- `theora structurecheck`에 해당하는 내부 동작은 T08의 CLI가 구현하고 gate는 argv를 그대로 실행한다.

**변경 허용 경로.** `core/gate/**`.

**완료 조건.** 자식 프로세스는 테스트 바이너리 자신을 `-test.run=TestHelperProcess`로 재실행하는 표준 패턴으로 만든다 (플랫폼 분기 없이).

1. `TestStopsAtFirstFailure`: 두 번째 명령이 실패하면 세 번째는 실행되지 않는다(실행 흔적 파일로 확인).
2. `TestOutputIsCappedAndMarked`: 2 MiB 출력 → 1 MiB 저장, truncated 표시.
3. `TestTimeoutKillsProcessTree`: 손자 프로세스까지 종료된다(손자가 주기적으로 쓰는 파일이 더 이상 갱신되지 않음을 확인).
4. `TestEnvironmentIsFiltered`: 부모에 `SECRET=1`을 두고 자식에서 보이지 않음, `PATH`는 보임.
5. `TestCancelReturnsPromptly`: ctx 취소 후 2초 안에 반환.

**범위 밖.** 결과 저장(engine이 events에 넣는다), 명령 해석.

---

## P1-T05 — `core/codex`

**목표.** §8. PKCE 로그인, 인증 파일, refresh, Responses API 호출, SSE 디코드, usage. 외부 CLI·설정 파일 비의존.

**산출물.**

- 타입 `Request`, `Item`, `Response`, `Usage`, `ToolSpec` (§7.1). `reasoning` item은 원문 JSON을 `Item.Raw`에 보존해 다음 요청에 그대로 되돌려 보낸다.
- `LoadAuth(path) (*Auth, error)`: 자체 파일만. 없으면 `ErrNotLoggedIn`, 손상이면 `ErrAuthFileInvalid`.
- `Login(ctx, LoginOptions) (*Auth, error)`: §8.1 1–6. `LoginOptions{Path, Listen string(기본 "127.0.0.1:1455"), AuthorizeURL, TokenURL, Out io.Writer, Timeout}` — URL은 테스트에서 httptest로 바꿀 수 있어야 하므로 옵션이며 기본값은 §8.1의 상수. 오류는 `ErrPortInUse`, `ErrStateMismatch`, `ErrProviderDenied{Code}`, `ErrAccountIDMissing`, `ErrLoginTimeout`으로 구분.
- `AccountIDFromJWT(token string) (string, error)`: payload base64url 디코드 후 claim 추출. 서명 검증 없음.
- `(*Auth).Refresh(ctx, client)`: §8.1. 원자적 파일 교체.
- `Logout(path) error`.
- `NewClient(auth, opts) *Client`, `(*Client).Complete(ctx, Request) (Response, error)`: §8.2 요청 조립, SSE 파싱, 401→refresh 1회, 재시도 정책, 오류 분류(`ErrProviderUnavailable`, `ErrProviderRejected{Status, Body}`).
- `Redact(any) any`: 요청·응답을 events에 넣기 전 토큰 제거. (`Authorization` 헤더는 애초에 본문에 없으므로 본문 그대로, 헤더는 저장하지 않는다.)
- `testdata/*.sse`: 실제 형식의 고정 스트림 3종(텍스트 응답, function_call 1개, failed). 구현자는 `git show legacy-core:internal/studio/testdata/` 와 `codex_sse.go`를 참고하되 fixture는 §8.2의 이벤트 이름만 쓴다.

**변경 허용 경로.** `core/codex/**`, `docs/core/DESIGN.md` §8(설계 결함 수정만 — 특히 wire 형식이 실제와 다르면 **설계를 고치고 PR에 근거를 적는다**).

**완료 조건.** 네트워크 없음. `httptest.Server`.

1. `TestLoginPKCEFlow`: httptest로 authorize·token 서버를 세우고, 출력된 URL의 `code_challenge`가 verifier의 S256과 일치하며, 가짜 브라우저가 callback을 치면 token 서버가 받은 form이 §8.1-4와 일치하고 파일이 생성된다. `TestLoginRejectsStateMismatchAndProviderError`, `TestLoginFailsWhenPortBusy`, `TestLoginTimesOut`(가짜 시계 또는 짧은 Timeout 옵션). `TestAccountIDFromJWT`와 `TestLoadAuthRejectsCorruptFile`.
2. `TestRefreshRewritesFileAtomically`: refresh 실패 시 원본 파일 바이트가 그대로이고 임시 파일이 남지 않는다. 성공 시 새 토큰이 쓰여 있다. 권한은 `perm&0o077 == 0 || perm == 0o666`(Windows의 Go 기본값)을 만족한다 — 플랫폼 분기 없이 이 조건 하나로 검사한다.
3. `TestRequestBodyMatchesDesign`: 서버가 받은 JSON이 §8.2의 키·헤더를 정확히 가진다 (`store:false`, `stream:true`, `parallel_tool_calls:false`, 헤더 7개).
4. `TestDecodeStreamFixtures`: fixture 3종 → Items·Usage·Status 정확.
5. `TestRetryPolicy`: 429 두 번 뒤 200 → 성공, 5회 모두 503 → `ErrProviderUnavailable`, 400 → 즉시 `ErrProviderRejected`. 가짜 시계로 백오프 2,4,8,16,32 확인.
6. `TestUnauthorizedRefreshesOnce`: 401 → refresh → 재요청 성공; 두 번째 401은 `ErrProviderRejected`.
7. `TestStreamWithoutCompletedIsUnavailable`.
8. `TestLiveSmoke`: `THEORA_LIVE=1`일 때만, 실제 계정으로 "respond with the single word pong" 1회. 아니면 skip.
9. 로그·오류 문자열에 토큰이 없음을 `TestNoTokenInErrors`로 확인 (401 응답 오류 문자열과 로그인 실패 오류에 access_token·refresh_token·code 값이 포함되지 않음).

**범위 밖.** 다중 계정, 카탈로그 조회, quota 관측, 브라우저 자동 실행, provider 쪽 revoke.

---

## P1-T06 — `core/agent` + 역할 계약

**목표.** §7 루프와 tool, §12 역할 계약.

**산출물.**

- `Provider` interface(§7.1), `Run(ctx, Spec) (Result, error)`; `Spec{Role, Worktree, BaseCommit, CandidateCommit(reviewer), Instructions, Packet string, Prior *Conversation, RoundMessage string, Model, Effort, Limits, RunAllow [][]string, Clock, Provider, Sink}`; `Conversation{Items []codex.Item}`은 이전 round의 전체 대화이며 fix round에서 engine이 넘긴다. `Sink`는 events를 받을 콜백(`ModelRequest`, `ModelResponse`, `ToolCall`, `ToolResult`, `Note`) — store를 import하지 않는다.
- `Result{Kind: submit|submit_review|ask_user, Submit *Submit, Review *Review, Question *Question, Conversation Conversation, Usage}`; 실패는 `RunError{Failure string, Cause error}` — agent는 graph를 import하지 않으므로 문자열이고 engine이 변환한다.
- `Submit.Dispositions`는 round 메시지에 findings가 있었으면 전부 채워져야 하며 아니면 거부 후 재요구.
- tool 구현(§7.3 전부), 경로 검증(§7.3 첫 문단), 출력 상한(§7.4), 입력 축약(§7.5), 예산·무진전(§7.6), 패킷 조립 함수 `BuildPacket(PacketInput) string`(§7.7 제목·순서).
- `roles/implementer/agent.md`, `roles/reviewer/agent.md` 재작성(§12). 기존 내용은 참고만.

**변경 허용 경로.** `core/agent/**`, `roles/implementer/agent.md`, `roles/reviewer/agent.md`, `docs/core/DESIGN.md` §7·§12(설계 결함 수정만).

**완료 조건.** fake provider는 "다음에 돌려줄 Items"를 큐로 가진 구조체.

1. `TestLoopEndsOnSubmitAndIgnoresLaterCalls`, `TestLoopEndsOnAskUser`, `TestPriorAppendsRoundMessageToPriorItems`(이전 items가 보존되고 round 메시지가 마지막 user message), `TestSubmitInFixRoundRequiresAllDispositions`.
2. `TestPathEscapeIsDenied`: `..`, 절대 경로, worktree 밖을 가리키는 symlink, `.git/config`, `.theora/x` 각각 거부되고 run은 계속; 10회 누적 시 `tool_denied`.
3. `TestEditFileRequiresExactlyOneMatch`.
4. `TestRunToolHonorsAllowlistAndLimits`: `["go","version"]` 허용, `["rm","-rf"]` 거부, 출력 64 KiB 캡, timeout.
5. `TestReviewerHasNoWriteOrRunTools`: reviewer Spec으로 `write_file`·`run` 호출 시 "unknown tool".
6. `TestSubmitReviewConsistency`: `changes_requested` + blocking 0 → 거부 메시지 후 재요구.
7. `TestInputElisionOldestToolOutputFirst`: 상한 초과 시 가장 오래된 `function_call_output`부터 치환, message는 불변.
8. `TestBudgetAndNoProgress`: 토큰 초과 → `budget_exhausted`; 동일 호출 4회 → 교정 메시지 1회 → 다시 4회 → `no_progress`; 가짜 시계로 wall 초과.
9. `TestNoStepCap`: 500회 tool 호출 뒤 submit 해도 성공.
10. `TestPacketLayout`: §7.7 제목 6개가 순서대로, `# Previous attempt`의 salvage patch·gate 출력·findings, `# Operator answer`, reviewer의 `# Prior findings`·`# Changes outside declared touches`, round 메시지 형식.
11. `TestRoleContractsLengthAndContent`: 두 agent.md가 4,000–16,000자, implementer에 `submit`·`ask_user`·`dispositions`, reviewer에 `submit_review`·`blocking`·`Prior findings` 단어 포함.
12. `git grep -nE 'internal/(flow|studio|bridge|crew|maestro)' -- roles/ | grep -v 'legacy-core:'` 결과 없음.

**범위 밖.** 스케줄링, 저장, Codex 외 provider.

---

## P1-T07 — `core/engine` + 오프라인 e2e

**목표.** §4 전부. 그리고 Phase 1의 핵심 증거인 오프라인 end-to-end.

**산출물.**

- `New(deps Deps) *Engine`; `Deps{Store, Git, Gate, Provider, Clock, Limits, Roles, GateCommands, RoleContractsDir, Logger}` — `Git`·`Gate`는 engine이 정의한 interface(gitops·gate 구조체가 만족), `Provider`는 `agent.Provider`.
- `Reset(ctx)`(§4.6), `Run(ctx)`(tick 루프, ctx 취소 시 §4.5 종료), `Tick(ctx)`(테스트용 공개: 한 번의 tick).
- attempt 수행(§4.3 1–7)을 **단계별 함수**로 나눈다: `prepare`, `implement`, `capture`, `gate`, `review`, `merge`, `finish`. 각 단계는 run 행을 열고 닫는다. merge mutex, dirty 대기, CAS 재시도 3회.
- 실패→전이 변환표(§4.4→§4.2)는 한 함수.

**변경 허용 경로.** `core/engine/**`, `docs/core/DESIGN.md` §4(설계 결함 수정만).

**완료 조건.** 모든 시나리오는 가짜 Git(`fake_git_test.go`) + 실제 `core/store`·`core/gate` + scripted fake provider + 가짜 시계로 돈다. 실제 git E2E는 §3.3의 경계 대표뿐이다. gate 명령은 T04의 helper-process 패턴. 테스트 이름은 아래 그대로.

1. `TestE2EHappyPathSingleTask` — 구현(파일 1개 작성)→gate→review pass→ff merge→done. main 전진, worktree 삭제, 6개 stage의 run 행(정확히 6행, ff라 병합 tree gate 없음)과 events 존재.
2. `TestE2EDependencyOrder` — t1→t2. t2의 base_commit == t1의 merged_commit.
3. `TestE2EParallelTasksSerializedMerge` — 독립 2개 동시 실행, 두 번째 merge는 no-ff + merged tree gate 재실행. 두 번째 Task에는 `gate` run이 2행이며, 두 번째 것은 `worktree`가 integration 경로이고 id가 `merge` run보다 크며 그 `merge` run이 열린 동안 닫힌다.
4. `TestE2EGateFailureTriggersFixRound` — round 2 요청의 items가 round 1 대화를 포함하고 마지막 메시지에 gate 출력, round 2에서 통과. candidate 브랜치에 커밋 2개.
5. `TestE2EReviewRejectionThenPass`(round 2 reviewer packet에 `# Prior findings`와 dispositions, 거절된 finding이 닫힘)와 `TestE2ERoundsExhaustedConsumeAttempt`.
6. `TestE2EEmptyCandidateFailsAttempt`, `TestE2ENoSubmitFailsAttempt`.
7. `TestE2EMergeConflictRetriesOnNewBase` — 외부 커밋으로 충돌 유발, salvage patch 파일 생성, 다음 attempt 패킷의 `# Previous attempt`에 그 patch, 새 base에서 성공.
7b. `TestE2ETouchesPreventConcurrentStart` — 겹치는 `touches` 두 Task는 순차, `touches` 없는 Task는 혼자.
7c. `TestE2EProviderUnavailableBacksOffWithoutConsumingAttempt` — attempt 동일, 가짜 시계로 1m→2m→4m, 성공 후 초기화.
7d. `TestE2EAskUserBlocksAndAnswerContinues` — `needs_input` blocked, `Answer` 전이 후 packet에 `# Operator answer`, attempt 유지.
8. `TestE2EDirtyPrimaryCheckoutWaits` — ref 불변·WARN 1회·attempt 미소모, 정리 후 ff-only 적용.
9. `TestE2ERestartResetsRunningTask` — implement 도중 ctx 취소 → 재생성 → `interrupted` run, worktree 없음, attempt 동일, 이후 완료. 같은 attempt의 `prepare`·`implement` run이 서로 다른 id로 두 번 존재한다.
10. `TestE2EBudgetExhaustedCountsAsAttempt`, `TestE2ENoProgress`.
11. `TestE2EProviderAuthFailurePausesNewAttempts` — `provider_rejected`(refresh 실패) 뒤 새 attempt 없음, 로그 안내 1회.
12. `TestE2EInterruptKillsChildren` — gate가 잠든 자식을 돌리는 중 취소 → 30초 내 종료, 자식 종료.
13. `TestE2EAttemptsExhaustedBlocksAndRetryUnblocks` — blocked 후 마지막 worktree 보존, `Retry` 전이 후 attempt 0부터 재시작, 보존 worktree 삭제.
14. `TestE2EMaxParallelIsRespected` — 3개 ready, 한도 2 → 동시 running 최대 2.
15. 전체 engine 테스트가 Linux에서 90초 안에 끝난다.

**범위 밖.** CLI, 설정 파일, 실제 provider.

---

## P1-T08 — `core/config` + `cmd/theora`

**목표.** §10·§11. 사용자가 쓰는 유일한 표면.

**산출물.**

- `core/config`: `Default(projectPath, roleContracts) Config`, `Load(path) (Config, error)`(§11, 모르는 키 거부, duration 문자열 파싱, 각 값 범위 검증), `Save(path, Config)`(0600, 원자적).
- `cmd/theora`: §10의 명령 전부. `login`·`logout`은 `core/codex`를 직접 호출한다. `run`은 lock → store open → gitops open → auth load(실패 시 `theora login` 안내 후 exit 1) → engine Reset → Run. `structurecheck` 내부 명령. `status`·`log`는 store만 연다(실행 중에도 읽기 가능 — WAL).
- 종료 코드 규칙, slog JSON stderr, `--project` 플래그.

**변경 허용 경로.** `core/config/**`, `cmd/theora/**`, `README.md`의 "시작" 절, `docs/core/DESIGN.md` §10·§11(설계 결함 수정만). P1-T08의 실행 조립·인증 요구와 import 규칙 충돌을 해소하도록 사용자 승인으로 확장: DESIGN §2.1의 `cmd/theora` 설명 한 줄, §2.2의 `cmd/theora` 화살표 한 줄, `core/policy/source_test.go`의 CLI 허용 목록에 `gitops`·`codex`만 추가, `core/policy/policy_test.go`의 `command_direction` 금지 fixture 대상 변경(실패 검증 유지), 이 변경 허용 경로 항목. CLI의 `gate`·`agent` 직접 import는 허용하지 않는다.

**완료 조건.**

1. `TestConfigRoundTripAndUnknownKeyRejected`, `TestConfigDefaultsMatchDesign`(§11 블록과 비교).
2. `TestInitRefusesExistingConfig`, `TestGoalAddIsAllOrNothing`(JSON 하나에 잘못된 Task가 있으면 Goal도 없음), `TestTaskAnswerOnlyForNeedsInput`(다른 blocked 사유에는 거부).
3. `TestRunRefusesSecondInstance`(lock).
4. `TestStatusAndLogOutputs`: store에 심은 데이터로 표·로그 출력 스냅샷 비교.
5. `TestStructurecheckSubcommandPropagatesExit`: 임시 Go 모듈에 hard violation 파일을 심고 exit 1 전달.
6. `TestRunWithoutAuthExplainsLogin`: auth 파일 없음 → exit 1, stderr에 `theora login` 안내. `TestLoginRefusesWhenAlreadyLoggedIn`, `TestLogoutRemovesFile`.
7. `cmd/theora` logical lines ≤ 800.

**범위 밖.** UI, 데몬화, 원격.

---

## P1-T09 — 실계정 수용

**목표.** DESIGN §14-3. Theora가 Theora의 Task 하나를 끝까지 처리한 증거.

**절차 (Windows, 사용자 또는 구현자).**

1. `core/p1` head에서 `go build -o .theora/runtime/theora.exe ./cmd/theora`.
2. `theora init --branch core/p1` (프로젝트 = 이 checkout, role_contracts = 이 checkout), `theora login` (출력된 URL을 브라우저에서 열어 로그인).
3. Goal JSON `docs/core/acceptance/p1-t09.json`:
   - id `p1-acceptance`, Task `graph-self-dep-test`: "`core/graph`에 자기 자신을 dep으로 가진 Task를 `ParseGoalSpec`이 거부함을 검증하는 `TestParseGoalSpecRejectsSelfDependency`를 추가한다. production 코드는 바꾸지 않는다."
4. `theora goal add docs/core/acceptance/p1-t09.json`, `theora run`. 끝날 때까지 둔다.
5. `theora status`, `theora log p1-acceptance/graph-self-dep-test`, `git log core/p1 -3 --format='%H %an %s'` 출력을 `docs/core/acceptance/p1-t09-evidence.md`에 그대로 넣는다 (토큰·계정 id는 제외).
6. 이 PR은 `p1-t09.json`, `p1-t09-evidence.md`와 Theora가 만든 merge commit을 포함한 `core/p1` push로 구성된다 (사람이 코드를 고치지 않는다. Theora가 만든 테스트가 틀렸으면 그것이 결과이고, 원인을 분석해 해당 Task를 다시 연다).

**완료 조건.**

1. evidence에 Task 상태 `done`, merged_commit, implementer·reviewer run의 토큰 사용량, 총 소요 시간이 있다.
2. merged commit의 author가 `Theora Implementer`이고 `core/p1`에서 `scripts/check.ps1` exit 0.
3. attempt가 1이 아니었다면 각 실패의 `failure` 값과 원인 한 줄이 evidence에 있다.
4. 리뷰 세션은 evidence의 run id로 `theora log --raw`를 요청해 events 원문과 대조할 수 있어야 한다 (사용자가 DB 파일 또는 원문을 제공).

**범위 밖.** 두 번째 Goal, `main` 병합(이건 사용자가 PASS 뒤 수동으로 한다).

---

## P1-T10 — provider 거부 기록과 기본 모델

**목표.** P1-T09 수용(`docs/core/acceptance/p1-t09-evidence.md` "드러난 제품 문제" 1·2)에서 나온 결함 수정. provider 거부의 상태·본문이 events와 로그 어디에도 남지 않았고, 기본 모델 `gpt-5-codex`는 ChatGPT 계정에서 거부된다.

**산출물.**

- `core/agent`: `loop.complete`가 provider 오류를 받으면 (ctx가 취소되지 않은 한) 같은 run에 `note` event `{"provider_error":"<err.Error()>"}`를 남긴 뒤 원래 오류를 그대로 돌려준다. Sink 실패는 원래 오류를 가리지 않는다. `ErrProviderRejected.Error()`가 이미 HTTP 상태와 scrub된 본문을 담고 있으므로 새 event kind나 스키마 변경은 없다.
- `core/engine`: `pauseAuth`가 원인 오류를 받아 WARN에 `error` 속성으로 넣는다. 문구는 "provider rejected; fix auth (theora login) or roles model, then restart theora run" (기존 테스트가 `theora login` 문자열이 정확히 한 번 나오는지 센다). admission 재개 조건(auth 파일 mtime)은 바꾸지 않는다. roles는 시작 시 읽으므로 모델 변경은 어차피 재시작이다.
- 기본 모델 `gpt-5-codex` → `gpt-6.1-sol` (effort `high` 유지): `core/config/config.go` `Default`, `docs/core/DESIGN.md` §8.3·§11 JSON 블록, `core/codex/request_test.go` `TestLiveSmoke`의 모델 문자열.
- DESIGN §8.3 한 단락을 §3의 문안으로 교체.

**변경 허용 경로.** `core/agent/loop.go`·`core/agent/conversation_test.go`, `core/engine/provider.go`·`core/engine/attempt.go`(`pauseAuth` 호출부)·`core/engine/provider_test.go`, `core/config/config.go`, `core/codex/request_test.go`(모델 문자열만), `docs/core/DESIGN.md` §8.3·§11, `docs/core/TASKS.md`의 이 항목.

**완료 조건.**

1. `TestProviderErrorIsRecordedAsNote` (`core/agent`): 가짜 provider가 `&codex.ErrProviderRejected{Status: 400, Body: "<본문>"}`을 돌려주면 Sink에 kind `note`, payload에 `400`과 본문이 포함된 event가 정확히 한 건 오고, failure는 `provider_rejected`다. `codex.ErrProviderUnavailable`도 같은 방식으로 note가 남는다. Sink가 실패해도 반환 오류는 provider 오류다.
2. `TestE2EProviderAuthFailurePausesNewAttempts` (`core/engine`)에 WARN 로그가 거부 본문(`refresh failed`)을 포함한다는 assert를 추가한다. `theora login` 1회 assert는 유지.
3. 기존 `TestConfigDefaultsMatchDesign`이 `gpt-6.1-sol`로 통과한다.
4. 사용자 또는 구현자가 실계정으로 `THEORA_LIVE=1 go test ./core/codex -run TestLiveSmoke -count=1 -v`를 실행하고 통과 원문을 PR 본문 "검증"에 넣는다. 실행하지 않았으면 그렇게 적는다.
5. `scripts/check.ps1` exit 0.

**범위 밖.** 설정 hot-reload, 새 event kind, `theora.json` 변경을 admission 재개 신호로 쓰는 것, 모델 카탈로그 조회.

---

## P1-T11 — 운영 결함 세 건

**목표.** P1-T09 수용 evidence "드러난 제품 문제" 3·4·5. 수용 중 운영자가 손으로 메운 결함을 코드로 막는다.

**산출물.**

- `core/gate`: §6 환경 변수 allowlist에 `LocalAppData`를 추가한다. Windows go의 기본 build cache 경로가 `%LocalAppData%\go-build`라서 이것이 없으면 `go build`가 캐시를 찾지 못한다. README에는 아무것도 추가하지 않는다.
- `cmd/theora`: `run.lock` 획득이 `O_EXCL`로 실패하면 파일의 pid를 읽어 프로세스 생존을 검사한다. 죽었으면 파일을 지우고 **한 번만** 다시 잡는다. 살아 있거나 pid를 읽을 수 없으면 지금처럼 거부한다. 생존 검사는 빌드 태그 파일 둘: `!windows`는 `syscall.Kill(pid, 0)`(nil 또는 `EPERM`이면 생존), `windows`는 `syscall.OpenProcess(0x1000 /*PROCESS_QUERY_LIMITED_INFORMATION*/, false, pid)` + `GetExitCodeProcess`가 `259`(STILL_ACTIVE)일 때 생존. 표준 라이브러리만 쓴다.
- `core/agent` `runTool`: 출력 본문을 먼저 `toolOutputLimit - len(exit 줄 + 오류 줄)`로 자른 뒤 `[exit N]`(과 오류 줄)을 붙인다. 상한 64 KiB는 그대로다. 지금은 exit 줄을 붙인 다음 끝에서부터 자르므로 긴 출력에서 exit 상태가 사라진다.
- DESIGN §6(348행 allowlist), §7.3 `run` 행(405행)·§7.4(415행), §10(512행)을 §3의 문안으로 고친다.

**변경 허용 경로.** `core/gate/gate.go`·`core/gate/gate_test.go`, `cmd/theora/run.go`·새 파일 `cmd/theora/lock_unix.go`·`cmd/theora/lock_windows.go`·`cmd/theora/run_test.go`, `core/agent/tools.go`·`core/agent/tools_test.go`, `docs/core/DESIGN.md` §3.2(플랫폼 분기 예외 한 구절)·§6·§7.3·§7.4·§10, `docs/core/TASKS.md`의 이 항목.

**완료 조건.**

1. `TestEnvironmentIsFiltered` (`core/gate`)에 `LocalAppData`가 전달되고 다른 변수는 여전히 걸러지는 case를 추가한다.
2. `TestRunRefusesSecondInstance`는 lock에 `os.Getpid()`를 써서 "살아 있는 pid면 거부"를 검증하도록 고친다 (현재 `123`은 Windows에서 존재하지 않는 pid일 수 있어 새 로직에서 통과해 버린다).
3. `TestRunReplacesStaleLock` (`cmd/theora`): `exec.Command(os.Args[0], "-test.run=^$")`을 실행해 끝날 때까지 기다린 뒤 그 pid를 lock에 쓰고 `run`을 호출한다. lock을 지나 auth 부재로 exit 1·stderr에 `theora login`이 나오고, 종료 후 lock 파일이 없어야 한다. OS별 테스트 파일은 만들지 않는다.
4. `TestRunToolKeepsExitLineWhenTruncated` (`core/agent`): 64 KiB를 넘는 출력을 내는 allowlist 명령(`TestRunToolHonorsAllowlistAndLimits`의 fixture 재사용)에서 결과가 `[truncated N bytes]`와 `[exit N]` 줄을 모두 포함하고 전체 길이가 `toolOutputLimit` 이하다.
5. `cmd/theora` logical lines ≤ 800 (현재 597). `scripts/check.ps1` exit 0.

**범위 밖.** flock/LockFileEx 기반 lock, 64 KiB 상한 변경, README 수정, Linux에서의 GOCACHE 문제(없음).

---

## Phase 2 1차 Task 큐

> base는 `main`에서 분기한 **`core/p2`**. 설계는 [`DESIGN.md`](DESIGN.md) §16. 이 넷은 Theora 자신이 실행한다 ([`goals/p2-1.json`](goals/p2-1.json)). 넷 다 `cmd/theora`를 만지므로 **직렬**(T01→T02→T03→T04)이다. 운영은 [`OPERATOR-BRIEF.md`](OPERATOR-BRIEF.md)를 따른다.
> 공통 완료 조건은 Phase 1과 같다: `theora gate` exit 0 (§16.6 이전은 `scripts/check.ps1`), §3 예산, 독립 리뷰 `pass`. 구현자는 `docs/core/DESIGN.md` §16과 이 항목만 근거로 삼고, 그 밖의 설계 변경은 하지 않는다.

| Task | 내용 | 의존 | 줄 수 가이드 |
| --- | --- | --- | ---: |
| P2-T01 | `theora ui` 읽기 전용 상태 페이지 | — | 150 |
| P2-T02 | `runs.cached_input_tokens`, `theora usage` | T01 | 120 |
| P2-T03 | provider 라우팅, CLI 자격 가져오기, xAI | T02 | 450 |
| P2-T04 | `core/claude` Messages provider | T03 | 350 |

---

## P2-T01 — 읽기 전용 UI (`theora ui`)

**목표.** DESIGN §16.1. 실행 중인 Theora의 Goal/Task 상태와 run 로그를 브라우저에서 본다.

**산출물.**

- `cmd/theora/ui.go`: `theora ui` 명령. §16.1의 경로·응답·헤더. `http.Server`는 `127.0.0.1:7470`, ctx 취소 시 `Shutdown`. `/status`·`/log`는 기존 `statusOutput`·`logOutput`를 그대로 호출한다 (출력 형식 변경 없음). `/run`은 `run.lock`의 pid와 `processAlive`. 포트 사용 중이면 오류(exit 1)에 "7470" 포트 안내.
- `cmd/theora/ui.html`: `embed`. 외부 자원 없음, JS·CSS inline. 5초 폴링, Task id 링크 → `/log/...`를 `<pre>`에, attempt·run 입력칸, `/run` 상태 표시.
- `cmd/theora/main.go`: `ui` 명령 등록 (인자 0개, `--project`만 허용). 설정을 로드한 뒤 실행하며 `run.lock`은 잡지 않는다.
- `core/policy/budget_test.go`·`policy_test.go`: `cmd/theora` 상한 800 → 1,200 (오류 문구와 case 값 포함). DESIGN §3.1은 이미 1,200이다.
- `core/store/schema.sql`: `runs`에 `cached_input_tokens INTEGER NOT NULL DEFAULT 0` 한 줄. DESIGN §5가 이미 이 컬럼을 적고 있어 base에서 `TestSchemaMatchesDesign`이 실패하므로 여기서 맞춘다. 기존 DB migration·저장·집계는 T02다.

**변경 허용 경로.** `cmd/theora/ui.go`(새)·`ui.html`(새)·`ui_test.go`(새)·`main.go`·`main_test.go`, `core/policy/budget_test.go`·`policy_test.go`, `core/store/schema.sql`(위 한 줄만), `docs/core/TASKS.md`의 이 항목.

**완료 조건.**

1. `TestUIServesStatusLogAndRunState` (`cmd/theora`): 임시 프로젝트에 Goal/Task/run/event를 넣고 handler를 `httptest`로 띄워 검증한다. `/`는 `text/html`이고 `<title>`을 포함. `/status`·`/status/<goal>`은 `statusOutput`의 출력과 바이트 단위로 같고 Task id를 포함. `/log/<goal>/<task>`는 `logOutput`의 출력과 같고 run 표시 라벨을 포함. `/log/<goal>/<task>?attempt=0`은 400. `/run`은 `stopped`, `run.lock`에 `os.Getpid()`를 쓰면 `running <pid>`. `POST /status`는 405. `/nope`는 404. 모든 응답에 `Cache-Control: no-store`.
2. `TestUICancellationStopsServer` (`cmd/theora`): ctx 취소 뒤 `ui`가 반환하고 7470 포트를 다시 열 수 있다.
3. `TestUIRefusesBusyPort` (`cmd/theora`): 7470을 먼저 잡고 있으면 exit 1이고 오류 문구에 `7470`이 있다.
4. 기존 `TestArgumentsAndVersion`에 `ui`가 인자를 거부하는 case를 추가한다.
5. `cmd/theora` production logical lines ≤ 1,200. `scripts/check.ps1` exit 0.

**범위 밖.** 쓰기 동작(retry·answer), 인증, 포트 설정 키, push(WebSocket·SSE), 꾸밈, 사용량 표시(T02).

---

## P2-T02 — 사용량 집계 (`theora usage`)

**목표.** DESIGN §16.2. run별 cached 토큰을 저장하고 Goal/Task별 토큰 합계를 CLI와 UI에서 본다.

**산출물.**

- `core/store/schema.sql`의 `runs.cached_input_tokens` 컬럼은 T01이 추가했다. `store.go` `Open`: schema 적용 뒤 `PRAGMA table_info(runs)`에 컬럼이 없으면 `ALTER TABLE runs ADD COLUMN cached_input_tokens INTEGER NOT NULL DEFAULT 0` (§5).
- `core/store/runs.go`: `Usage{Input, Output, CachedInput}`. `FinishRun`이 저장하고 `Run.Usage`가 읽는다. `Store.Usage(ctx, goal string) ([]UsageRow, error)`와 `UsageRow`는 §16.2대로.
- `core/engine/stages.go`: `a.usage`에 `CachedInput`을 싣는다.
- `cmd/theora/output.go`: `usageOutput(ctx, s, args, out)`. 열 `ID RUNS FAILED INPUT CACHED OUTPUT`과 `TOTAL` 행, `status`와 같은 tabwriter 형식. `main.go`: `usage` 명령 (인자 0~1, `--project`만). `ui.go`: `/usage`·`/usage/<goal>` → 같은 텍스트. `ui.html`: `/usage` 링크 하나.

**변경 허용 경로.** `core/store/schema.sql`·`store.go`·`runs.go`·`runs_test.go`·`store_test.go`, `core/engine/stages.go`·`fixture_test.go`·새 테스트 파일 하나, `cmd/theora/output.go`·`output_test.go`·`main.go`·`main_test.go`·`ui.go`·`ui.html`·`ui_test.go`, `docs/core/TASKS.md`의 이 항목.

**완료 조건.**

1. `TestRunFinishRoundTrip` (`core/store`)에 `CachedInput` 왕복 assert를 추가한다.
2. `TestOpenAddsCachedColumnToOlderDatabase` (`core/store`): `Open` 뒤 `ALTER TABLE runs DROP COLUMN cached_input_tokens`로 옛 schema를 만들고 닫은 다음 다시 `Open`하면 컬럼이 있고 `FinishRun`이 성공한다. 세 번째 `Open`도 성공한다 (멱등).
3. `TestUsageAggregatesByGoalAndTask` (`core/store`): Goal 둘, run 여러 개(`succeeded`·`failed`·`running` 섞음)로 goal별·task별 `Input`·`Cached`·`Output`·`Runs`·`Failed`가 맞고 `ID` 오름차순이며, 없는 Goal은 오류다.
4. `TestE2ERecordsCachedInputTokens` (`core/engine`): fixture provider의 usage를 `{Input: 5, Output: 3, CachedInput: 2}`로 두고 happy path를 돌리면 implement run 행의 `Usage.CachedInput == 2`다.
5. `TestUsageOutput` (`cmd/theora`): Goal 인자 유무 두 경우의 열 머리·행·`TOTAL` 행. `TestUIServesStatusLogAndRunState`에 `/usage`와 `/usage/<goal>`이 `usageOutput`의 출력과 같다는 assert를 추가한다.
6. `scripts/check.ps1` exit 0. `core/store/schema.sql`의 `CREATE TABLE` 수는 5 그대로.

**범위 밖.** 단가·비용 계산, 기간 필터, rate-limit 헤더 저장, UI 그래프.

---

## P2-T03 — provider 라우팅, CLI 자격 가져오기, xAI

**목표.** DESIGN §16.3. 역할마다 `codex`·`claude`·`xai` 중 하나를 쓸 수 있게 하고, Claude·Grok CLI가 저장한 구독 OAuth 자격을 가져와 Theora가 직접 refresh한다. 이 Task는 xAI까지 동작시키고, Claude 프로토콜은 P2-T04다.

**산출물.**

- `core/config`: `Role.Provider` (`json:"provider"`, 기본 `codex`, 허용 `codex|claude|xai`, 그 외는 로드 오류). `Default`와 `TestConfigDefaultsMatchDesign`을 §11에 맞춘다.
- `core/codex`:
  - `Auth`에 `Provider`·`UserAgent`(json `provider`, `user_agent,omitempty`). `LoadAuth`는 `account_id`를 codex(또는 `provider` 빈 값)에만 요구한다. `Refresh`는 §16.3 표대로 provider별 token URL·client_id·본문 형식·헤더를 쓴다 (`Options.TokenURL`이 비면 provider 기본값).
  - `Options`에 `Encode`·`Decode`·`Headers` hook (§16.3). nil이면 Codex 기본 동작이라 기존 테스트는 그대로 통과한다. `Frames` 수출, `DecodeStream`은 `Frames` 위에서 동작. preset `CodexOptions(auth *Auth) Options`, `XAIOptions() Options`.
  - `Request.Provider string` (본문에 넣지 않는다).
  - 429 로그 헤더 접두에 `anthropic-ratelimit-` 추가.
  - `adopt.go`: `AdoptCLI(provider, home string, version func() (string, error)) (*Auth, error)` — §16.3 가져오기. 저장은 기존 `saveAuth`.
- `core/agent`: `Spec.ProviderName` → `codex.Request.Provider` (기존 `Spec.Provider` 인터페이스 필드는 그대로).
- `core/engine`: `Role.Provider`; `agent()`가 spec에 넣는다. `authTime`은 세 자격 파일 중 최신 mtime (§16.3).
- `cmd/theora`: `login`·`logout`에 `--provider` 플래그 (기본 `codex`). codex는 기존 PKCE, `claude`·`xai`는 `codex.AdoptCLI(provider, os.UserHomeDir(), <claude --version 실행>)`. `fileProvider`는 provider별 `{경로, mtime, *codex.Client}`를 갖고 `req.Provider`로 고르며 preset은 codex→`CodexOptions`, xai→`XAIOptions`, claude→P2-T04 전까지는 `ErrProviderRejected{Body: "claude provider is not available yet"}`. 자격 파일 없음은 §16.3의 문구.
- `README.md` 시작 절에 두 문단: 다른 provider는 `claude auth login` 또는 `grok login --oauth` 뒤 `theora login --provider claude|xai`; `theora.json`의 `roles.<role>.provider`·`model`을 바꾸고 `run`을 재시작.

**변경 허용 경로.** `core/config/config.go`·`config_test.go`, `core/codex/**`, `core/agent/types.go`·`loop.go`·`conversation_test.go`, `core/engine/types.go`·`stages.go`·`provider.go`·`provider_test.go`·`fixture_test.go`, `cmd/theora/main.go`·`run.go`·`main_test.go`·`run_test.go`, `README.md`의 "시작" 절, `docs/core/TASKS.md`의 이 항목.

**완료 조건.**

1. `TestConfigDefaultsMatchDesign`이 `provider: codex`로 통과하고, `TestConfigMissingKeysAndInvalidValues`에 `"provider": "openai"` 거부 case가 있다 (`core/config`).
2. `TestLoadAuthRequiresAccountIDOnlyForCodex` (`core/codex`): `provider`가 없는 기존 파일은 codex로 읽히며 `account_id`가 없으면 거부, `provider: claude`·`xai` 파일은 `account_id` 없이 읽힌다.
3. `TestRefreshUsesProviderEndpoint` (`core/codex`): `httptest`로 세 provider 각각 요청 경로·`client_id`·`Content-Type`(JSON/form)·claude의 `User-Agent`·xai의 `Accept`를 검증하고 파일이 갱신된다.
4. `TestXAIOptionsMatchDesign` (`core/codex`): xai 본문에 `include`가 없고 나머지 키는 §8.2와 같다. 요청 헤더에 `ChatGPT-Account-ID`·`OpenAI-Beta`·`Originator`·`session_id`가 없다. 기존 `TestRequestBodyMatchesDesign`은 codex preset으로 그대로 통과한다.
5. `TestAdoptCLICredentials` (`core/codex`): 임시 home에 `.claude/.credentials.json`과 `.grok/auth.json`(항목 둘, `create_time` 최신 선택)을 두고 각각 `<provider>-auth.json`이 0600·§16.3의 필드로 생긴다. 파일 없음·필드 없음·version 함수 실패가 각각 `claude_credentials_missing`·`xai_credentials_missing`·`claude_version_unknown`으로 끝나고, 대상 파일이 이미 있으면 거부한다. 이 테스트는 실제 CLI를 실행하지 않는다 (version은 주입).
6. `TestRoleProviderReachesRequest` (`core/engine`): reviewer를 `Provider: "xai"`로 두면 fake provider가 받은 review 요청의 `Request.Provider == "xai"`이고 implementer 요청은 `codex`다. `TestE2EProviderAuthFailurePausesNewAttempts`에 `xai-auth.json`의 mtime 변경으로도 재개된다는 assert를 추가한다.
7. `TestLoginProviderFlag` (`cmd/theora`): 임시 home의 `.grok/auth.json`으로 `login --provider xai`가 `xai-auth.json`을 만들고, `--provider nope`는 exit 2, `logout --provider xai`는 그 파일만 지운다. `TestRunRoutesByProvider` (`cmd/theora`): `fileProvider`가 `Request.Provider`별 파일을 읽고, 없는 provider면 §16.3 문구의 `ErrProviderRejected`를 돌려준다.
8. `TestLiveSmokeXAI` (`core/codex`): `THEORA_LIVE=1`이고 `xai-auth.json`이 있을 때만 실행. 구현자는 실행하지 않고 PR에 "실행하지 않음"으로 적는다. 사용자가 §16.5에서 돌린다.
9. `core/` 패키지 수 9, `core/codex` ≤ 3,000, `cmd/theora` ≤ 1,200, `scripts/check.ps1` exit 0.

**범위 밖.** Claude 프로토콜(T04), 자체 PKCE 로그인 화면, 모델 카탈로그 조회, 사용량 한도 헤더 해석, 다중 계정, macOS Keychain, provider 자동 전환(fallback).

---

## P2-T04 — Claude provider (`core/claude`)

**목표.** DESIGN §16.4. `roles.<role>.provider = "claude"`로 Claude 구독 OAuth 토큰과 Messages API를 쓴다.

**분할 구현 — P2-T04a (요청 인코딩과 preset).** 이 조각은 `core/claude`의 `Options(auth *codex.Auth) codex.Options` 중 URL·Headers·Encode와 `encode.go`만 구현한다. Decode는 nil로 두며 SSE 디코딩·cmd 라우팅 연결·HTTP 거부·live 테스트는 다음 조각에 남긴다. 완료 조건은 아래 1번의 `TestEncodeMessagesRequest` golden 비교와 6번(패키지 수 10 및 check)이다. 실계정 live 테스트는 실행하지 않고 그렇게 보고한다. 변경 경로는 `core/claude/**`, 이 항목, 그리고 아래 DESIGN §2.2 방향 두 항목과 허용·거부 fixture를 위한 `core/policy/source_test.go`·`policy_test.go`뿐이다. 다른 검사는 바꾸지 않는다.

**분할 구현 — P2-T04b (응답 디코딩과 연결).** `decode.go`는 `codex.Frames`로 Messages SSE를 읽어 text·tool_use·thinking·redacted_thinking, 종료 상태와 캐시 포함 usage를 변환한다. `Options.Decode`와 `fileProvider`의 claude preset을 연결한다. 아래 2~5번의 fixture·HTTP 헤더/거부·claude 라우팅·opt-in live smoke 테스트를 구현하며, 실계정 live 테스트는 구현자가 실행하지 않는다. 변경 경로는 `core/claude/**`, `cmd/theora/run.go`·`run_test.go`, 이 항목뿐이다.

**산출물.**

- `core/claude` (새 패키지): `Options(auth *codex.Auth) codex.Options` (URL·Headers·Encode·Decode). `encode.go`(Item → messages, 같은 role 병합, cache_control), `decode.go`(SSE → Response, `codex.Frames` 사용), `testdata/*.sse`. `core/codex`의 타입·오류·`Options`·`Frames`만 import한다.
- `cmd/theora/run.go`: `fileProvider`의 claude preset을 `claude.Options(auth)`로 연결한다 (T03의 "not available yet" 제거).
- `core/policy/source_test.go`: import 방향 목록에 DESIGN §2.2의 `core/claude → codex`와 `cmd/theora → claude`를 더한다. `policy_test.go`에 그 허용·거부 fixture. 검사를 줄이지 않는다.

**변경 허용 경로.** `core/claude/**`(새), `cmd/theora/run.go`·`run_test.go`, `core/policy/source_test.go`·`policy_test.go`(위 방향 목록만), `docs/core/TASKS.md`의 이 항목.

**완료 조건.**

1. `TestEncodeMessagesRequest` (`core/claude`): §16.4 본문과 golden 비교. system 두 block과 첫 block의 고정 문장·둘째 block의 `cache_control`, `tool_use`·`tool_result` 변환, 연속 같은 role 병합(순서 유지), reasoning `Raw` 보존, 마지막 block의 `cache_control`, `effort`가 비면 `output_config` 생략, `Arguments`가 JSON object가 아니면 `{}`, tools의 `input_schema`.
2. `TestDecodeMessagesFixtures` (`core/claude`): `testdata/text.sse`(completed, usage 합산과 `CachedInput`), `tool.sse`(`input_json_delta` 두 조각이 하나의 `Arguments`로), `thinking.sse`(`signature` 포함 `Raw`), `max_tokens.sse`(incomplete), `error.sse`(failed, Error = message), `truncated.sse`(`message_stop` 없음 → `codex.ErrProviderUnavailable`). 빈 text block은 Items에 없다.
3. `TestClaudeHeadersAndRejection` (`core/claude`): `httptest`로 헤더 네 개와 `Authorization`을 확인하고, 400 본문이 `*codex.ErrProviderRejected`로 오며 토큰이 본문·오류 문자열에 없다 (`codex.Client` 경유).
4. `TestRunRoutesByProvider` (`cmd/theora`)에 claude 자격 파일이 있으면 claude 클라이언트가 선택된다는 case를 추가한다.
5. `TestLiveSmokeClaude` (`core/claude`): `THEORA_LIVE=1`이고 `claude-auth.json`이 있을 때만 실행. 구현자는 실행하지 않고 그렇게 적는다.
6. `core/` 패키지 수 10, `core/claude` ≤ 3,000, `scripts/check.ps1` exit 0.

**범위 밖.** 이미지·문서 입력, `output_schema`, 사용량 한도 헤더 해석, 모델 기본값, provider 자동 전환.

---

## Phase 2 후보 (여기 적는 것은 약속이 아니다)

Maestro: `main` 변경 감지→빌드→교체 · 다중 프로젝트 · 재개: 측정으로 재작업 비용이 큰 단계(긴 implement)부터 · compaction: 측정으로 컨텍스트 상한에 닿는 Task가 확인된 뒤 · conflict 시 이전 diff 자동 재적용 시도 · Reviewer에 제한된 `run`(테스트 1회) · Goal 자연어 초안.

## Phase 2 2차 Task 큐

설계는 [`DESIGN.md`](DESIGN.md) §17이며 base는 `core/p2`다. 구현 순서는 **§17.1 → §17.2 → §17.3 → §17.4 → §17.5**다. 앞 절이 병합되기 전에 뒤 절을 구현하지 않는다. 입력 상한 Goal은 [`goals/p2-input-cap.json`](goals/p2-input-cap.json)이며, §17.1은 Codex 모델 카탈로그 읽기와 live 수용 확인 테스트(`codex-catalog`) 다음에 역할별 윈도우 해석(`context-tokens`)을 구현한다. 재개·UI 쓰기·compaction·Maestro는 이 Goal의 범위 밖이다.

**p2-restart — 재시작 뒤 진행 중 attempt를 이어 간다 (§17.2).** `p2-input-cap` 병합 뒤 시작하며 별도 attempt 상태를 저장하지 않는다. `continued-budget`은 `agent.Spec.Continued`의 첫 응답 입력 제외, `conversation-events`는 implement events의 대화 복원을 맡는다. 이를 의존하는 `restart-implement`은 시작 시 열린 run을 닫고 현재 attempt의 implement를 같은 attempt·round에서 이어 가며 예산을 이월한다. prepare·복원 실패는 §4.6 reset, capture·gate·review·merge 재진입은 다음 Task의 범위다. model_request가 없는 round 1은 packet을 다시 채우고, round ≥ 2는 이 Task에서 implement부터 다시 시작할 수 있다. 완료 조건: `TestE2ERestartContinuesImplement`, `TestE2ERestartFallsBackToReset`, `TestRestartCarriesBudget`. 변경 허용 경로: `core/engine/**`, attempt별 조회가 꼭 필요할 때만 `core/store/runs.go`·`events.go`, DESIGN §1.1·§1.2·§1.3·§4.6·§7.6·§15, 이 문서.

**store-actions — 운영자 쓰기를 store 트랜잭션으로 내린다 (§17.3).** `p2-restart`가 병합된 base에서 `Answer`·`Retry`를 SQLite 트랜잭션 하나로 구현하며, `CloseGoal`·`UpdateGoal`에 `by`를 더한다. 답과 전이, 의존 조회와 retry, 각 동작의 operator note는 함께 커밋하거나 모두 취소한다. CLI는 `by="human"`으로 호출하고 `task.lock`을 쓰지 않는다. 완료 조건: `TestStoreAnswerIsOneTransaction`, `TestStoreCloseGoalRefusesRunning`, `TestStoreWritesRecordBy`, 기존 CLI tasks 테스트. 변경 허용 경로: `core/store/**`, `cmd/theora/tasks.go`·`tasks_test.go`·`main.go`·`main_test.go`, `core/engine/`의 `CloseGoal`·`UpdateGoal` 호출 테스트, DESIGN §10·§17.3, 이 문서. UI POST는 다음 Task의 범위다.

**compaction-run — 트리거·checkpoint 실행·실패·예산 (§17.4-1·2, 기록과 예산).** `compaction-plan`과 `read_output` 병합 뒤 agent loop에서 역할의 `context_tokens` 50%를 마지막 실측 비율로 추정해 판정한다. 유효 실측이 없으면 판정하지 않으며 이어 가는 run에는 마지막 유효 대화 요청·응답의 실측을 넘긴다. low-water·checkpoint 상한도 그 비율로 환산하고 문자 상한·축약은 쓰지 않는다. 순수 planner의 제거 범위로 기계 필드와 tools 없는 delta 요청을 만들고 checkpoint를 merge한다. 실패는 `compaction_failed`로 attempt를 소모하고 salvage를 남긴다. delta와 첫 재독의 입력은 예산에서만 제외하며 usage는 전액이다. 재시작 이월·대화 복원은 delta event를 별도 요청으로 구분한다. 완료 조건: `TestCompactionTriggersAtHalfWindow`, `TestCheckpointMechanicalFields`, `TestCompactionFailureFailsRun`, `TestCompactionCostExcludedFromBudget`; planner 테스트 유지. 변경 허용 경로: `core/agent/**`, `core/engine/**`, `core/graph/**`, failure 검증이 필요한 `core/store/**`, DESIGN §1.2·§4.4·§7.5·§7.6·§17.4, 이 문서.

`context-tokens`의 완료 조건은 `TestContextTokensResolutionOrder`, `TestInputCapDerivedFromContextTokens`, `TestMaxInputCharsKeyRejected`, `TestCodexCatalogSetsContextTokens`이며 §17.1의 값 해석 순서와 역할 창 전달을 검증한다. `measured-ratio`는 `TestCompactionUsesMeasuredInput`, `TestCompactionPlanUsesMeasuredRatio`, `TestContinuationUsesPriorMeasure`, `TestNoElisionBeforeRequest`로 실측 판정·계획·이어받기와 출력 원문 유지를 검증한다. provider context 초과는 `TestContextOverflowIsBudgetExhausted`의 기존 경로다. 공통 완료 조건은 `theora gate` exit 0, DESIGN §3 예산, 독립 리뷰 `pass`다.

**events-compact — `theora events compact` 옛 요청 행 변환 (§17.6-2).** 의존: `request-refs-emit` (agent가 model_request를 참조 형식으로 기록, `494ff470e19a184779c08e957abbae439305588d`). run.lock이 있으면 DB를 열지 않고 exit 1. agent의 순수 함수가 기존 run의 요청들을 빌더로 변환하고 조립 결과를 원래 요청과 검증한다. store는 이 변환 함수를 받아 run을 순회하고 일치하는 run의 payload만 단일 트랜잭션으로 교체한다 (seq·kind·at 유지). 실패 run은 그대로 두고 stderr에 사유를 남기며 다음 run을 처리한다. 이미 참조 형식인 run은 건너뛴다. 끝에 VACUUM과 바꾼·건너뛴·실패 수·전후 파일 바이트를 출력하고, 실패가 있으면 exit 1, 아니면 0. 백업은 운영자 몫이다. engine은 얇은 수출 함수만 추가하고, 예산을 위해 RunRequestEvents의 본체를 agent로 옮기는 것은 허용한다. cmd/theora만 1,700줄로 올리며 core/<pkg> 3,000·합계 15,000은 유지한다. 완료 조건: `TestEventsCompactConvertsAndVerifies` (옛 run 둘의 변환·조립 일치·payload 축소, 불일치 run 불변과 exit 1, 두 번째 실행에서 변환된 run 건너뜀, run.lock 거부와 DB 불변); `cmd/theora` ≤ 1,700, `core/engine` ≤ 3,000. 변경 허용 경로: cmd/theora/**, core/store/events.go와 새 파일 하나·테스트, core/engine/conversation_events.go와 테스트, core/agent/request_refs.go·request_emit.go와 새 파일 하나·테스트, core/policy/budget_test.go·policy_test.go (cmd/theora 상한 값만), DESIGN §3.1 cmd/theora 행·§10·§17.6, 이 문서.

**merge-dirty-input — 병합 단계의 dirty checkout을 `needs_input`으로 돌린다 (§17.7).** Phase 2 2차의 §17.1~17.6이 모두 병합된 `core/p2`에서 시작한다. §4.3-6-3은 깨끗한지 보지 않고 ff-only를 먼저 시도하고, 거부되고 head가 여전히 `expected_old`일 때만(head가 움직였으면 6-4) merge run을 `needs_input`(reason `main_checkout_dirty`, `status --porcelain` 경로 목록, untracked 포함)으로 닫고 Task를 `blocked`로 둔다. `stash` 답(`by=human`만. store는 다른 `by`의 `stash`를 거부한다)은 주 checkout에서 `git stash push --include-untracked`(stash는 남김) 뒤 6-1부터, 그 밖의 답은 바로 6-1부터이며 §17.2의 merge 재진입으로 들어가 implement·review·gate를 다시 하지 않는다 (마지막 run 판정에서 `stage=maestro`는 제외). P1-T01·T02·T07의 `DirtyWaitExceeded`·dirty 대기 기록은 역사로 남긴다. `waitDirty`·`DirtyWaitExceeded`·`dirty_poll_interval`·`dirty_wait_limit`·관련 테스트 둘은 지우고, 두 키가 설정에 있으면 exit 2다. 완료 조건: `TestMergeFastForwardsNonOverlappingDirtyTree`, `TestMergeDirtyCheckoutAsksOperator`, `TestMergeAnswerStashThenFastForward`, `TestMergeAnswerRetriesFromMergeStage`, `TestConfigRejectsDirtyWaitKeys`. 변경 허용 경로: `core/engine/**`, `core/gitops/**`, `core/graph/**`, `core/config/**`, `core/store/**`(`Answer`가 merge run을 찾고 `stash`의 `by`를 검사한다), `cmd/theora/**`(설정 거부 메시지), `roles/maestro/agent.md`(blocked 절 한두 줄), `docs/core/DESIGN.md`(§4·§17.2·§17.7 정정만).

**engine-wake — tick을 깨우는 신호 (§17.8-1·2).** `merge-dirty-input` 병합 뒤. `Engine`의 버퍼 1 `wake` 채널 하나를 stage·Maestro·빌드 goroutine의 완료와 엔진 자신의 store 쓰기 직후 찌르고, `Run`은 wake·`tick_interval`(기본 60s)·ctx 중 먼저 오는 것을 기다린다. `theora run` 자식은 `127.0.0.1:7471`을 열어 접속 한 건을 wake 한 건으로 받고, 쓰기 명령(`task answer`·`retry`·`tell`, `goal add`·`update`·`close`)과 UI POST는 커밋 뒤 접속하고 닫는다 (접속 실패는 무시). 접속을 유지하는 클라이언트에는 tick마다 개행 바이트 하나(`\n`)를 쓴다. listen·접속 주소는 `cmd/theora` 내부에서 주입하고(production `127.0.0.1:7471`) 테스트는 임시 포트를 쓴다 (§17.8-2). §17.8-3(UI SSE)은 이 Task의 범위 밖이다. 완료 조건: `TestEngineWakesOnStageCompletion`, `TestWakePortTriggersTick`, `TestWritesConnectWakePort`, `TestWakePortInUseRefusesRun`. 변경 허용 경로: `core/engine/**`, `cmd/theora/**`, `core/config/**`(기본값), `docs/core/DESIGN.md`(§17.8 정정만).

**release-config — `project.release_branch`와 `theora run` 시작 검사 (§17.9 설정).** `p2-wake` 병합 뒤. `project.release_branch`(선택, 기본 빈 값)를 더하고 `project.branch`와 같으면 설정 오류다. §11 예시에 `"release_branch": ""`를 함께 넣는다 (`TestConfigDefaultsMatchDesign`). `theora run` 시작에서 값이 비어 있지 않으면 통합 브랜치 upstream(§16.7-1)과 `gh auth status` exit 0을 검사하고 없으면 문구에 명령(`git push -u <remote> <branch>`, `gh auth login`)을 담아 exit 2다. 검사 함수는 §16.7-6·§17.8-2처럼 `cmd/theora` 내부에서 주입하고 테스트는 실제 gh를 부르지 않는다. 완료 조건: `TestConfigReleaseBranchMustDifferFromBranch`, `TestRunRefusesReleaseWithoutUpstreamOrGh`. 변경 허용 경로: `core/config/**`, `cmd/theora/run.go`·`main.go`와 테스트, `docs/core/DESIGN.md`(§11 예시만).

**release-store — `release` stage와 release 조회 (§17.9 Release run).** `release-config`와 독립. `schema.sql`의 `runs.stage` CHECK에 `release`를 더하고, §17.5의 재구성 조건을 "`sqlite_master`의 `runs` 정의에 코드의 stage 목록 중 빠진 값이 있으면"(부분집합 검사)으로 일반화하고 동시 open의 성공 판정도 같은 검사로 바꾼다 (재구성 SQL·`runs_next`는 그대로). §5 블록을 같이 고친다. store 조회: 모든 Goal이 `done`·`closed`인지(§4.2 파생. Goal이 없으면 거짓), merge run id가 가장 큰 `done` Task, 가장 최근 release run과 Task별 release run 수, 주어진 접두(`fix-<pr>-`)로 등록된 Goal id 목록(fix Goal 번호·3개 상한용), `running`인 release run 목록(시작 시 `interrupted`로 닫기용), run 실패 종류 `release_failed` 수용(§4.4). 완료 조건: `TestRunsRebuildAddsReleaseStage`(옛 CHECK DB → 행 그대로, `release` 수용), 조회 테스트. 변경 허용 경로: `core/store/**`, `core/graph/**`(Goal 상태 파생 함수가 필요하면), `docs/core/DESIGN.md`(§5 블록만).

**release-hosting — gh 실행기, release용 git 명령, engine `Hosting` interface (§17.9 gh).** 독립. `core/gitops`에 `gh`를 git처럼 자식 프로세스로 부르는 구조체: `OpenPR(base, head)`(열린 PR의 number·url·isDraft, 없으면 없음), `CreatePR(base, head, title, bodyFile)`, `CommentPR(n, bodyFile)`, `PRHead(n)`, `ReadyPR(n)`, `MergePR(n)`(`mergeCommit.oid` 반환). 같은 Task가 gitops에 `Fetch(remote, branch)`·`MergeBase(a, b)`·`RevList(from, to)`와 release worktree(`.theora/worktrees/release`, Maestro worktree와 같은 코드) 생성·삭제를 더하고 engine `Git` interface를 확장한다. 프로세스 환경 상속 + `GH_PROMPT_DISABLED=1`·`GH_NO_UPDATE_NOTIFIER=1`, cwd는 프로젝트 루트, 실행 파일 이름은 구조체 필드(기본 `gh`). 호출마다 argv·exit·stdout·stderr를 돌려줘 engine이 events로 남긴다. engine은 소비자 interface `Hosting`을 `types.go`에 정의하고 `Deps`로 받는다 (연결은 `release-run`). 완료 조건: `TestHostingRunsGh`(임시 디렉터리에 `go build`한 가짜 gh가 argv를 기록하고 고정 JSON을 돌려준다; gh 없이 통과), `TestGitFetchMergeBaseRevList`(임시 저장소 둘). 변경 허용 경로: `core/gitops/**`, `core/engine/types.go`.

**release-review — release packet·PR 본문·코멘트·fix Goal 본문의 조립과 reviewer 계약 (§17.9-2·3·5·6).** `release-store` 뒤. 순수 함수로: `# Release`·`# Goals`·`# Repository`·`# Prior findings`·`# Finish`의 release packet(§7.7 순서), PR 본문(Goal별 Task·merged_commit 표, usage 행, gate exit code, head), REVIEW-PROTOCOL §5 형식의 코멘트(gate 실패용 포함, 64 KiB 발췌), fix Goal JSON(id `fix-<pr>-<n>`, Task `fix`, findings 또는 gate 발췌를 spec 상한 안에서). `roles/reviewer/agent.md`에 release review 절(packet의 `# Release`가 있으면 Task spec 대신 `# Goals`와 대조하고 PR 전체가 병합된다는 것을 전제로 판정; 16,000자 상한). 완료 조건: 각 조립 함수의 테스트(제목 순서, id 번호, 64 KiB 자름, Prior findings 번호 유지). 변경 허용 경로: `core/engine/**`(조립 파일), `core/agent/**`(packet 제목을 agent가 받는다면 그 부분만), `roles/reviewer/agent.md`.

**release-run — 시작 조건과 release run 절차 (§17.9 시작 조건·Release run·절차·결과).** `release-config`·`release-store`·`release-hosting`·`release-review` 뒤. tick의 완료 수거 직후 (a) done·closed Goal 집합이 늘었고 모두 done·closed, (b) 시작 시 `running`인 release run을 `interrupted`로 닫고 남은 release worktree를 지운 뒤 모든 Goal이 done·closed(`done` Task가 없으면 거짓; 직전 run이 같은 head의 `fix_limit`이면 건너뜀), (c) provider 실패로 끝난 release는 `canStart`가 풀리면 장애마다 한 번 → 추적되는 goroutine 하나(슬롯 밖, 종료 시 취소 30s, 끝나면 wake)에서 release run(stage `release`, 가장 최근 병합된 Task, 전용 release worktree를 head로, `base_commit` = merge-base)을 열고 0 `git push <remote> <branch>`·`git fetch <remote> <release>`·조상이면 `nothing_to_release` → 1 gate 자식 run → 2 PR 찾기·열기(draft는 병합 전 ready) → 3 reviewer 루프 → 4 verdict → 5 코멘트 → 6 fix Goal(3개 상한 → `fix_limit`) 또는 7 head 확인 뒤 `MergePR`(head가 다르면 `head_moved`). gh 호출은 run의 `tool_call`·`tool_result` events. gh·push·fetch 실패는 `release_failed`(push·fetch는 argv·exit code만 기록), 루프 실패는 기존 종류. push 성공은 `run.state.push_failed`를 지운다. `Hosting`을 `Deps`에 연결하고 `cmd/theora run`이 gitops 구조체를 넘긴다. `core/engine`이 3,500을 넘으면 §3.1을 4,000으로 올리고 `core/policy` 값을 같은 PR에서 고친다. 완료 조건: `TestE2EReleaseMergesOnPass`, `TestE2EReleaseRegistersFixGoal`, `TestReleaseGateFailureRegistersFixGoal`, `TestReleaseWaitsForOpenGoals`, `TestReleaseSkipsReleasedHead`, `TestReleaseHeadMovedSkipsMerge`, `TestReleaseFixLimit`, `TestReleaseRestartRedoes`, `TestReleaseGhFailureIsReleaseFailed`, `TestReleasePushesBeforePR`, `TestReleaseRetriesAfterProviderBackoff`. 변경 허용 경로: `core/engine/**`, `core/store/**`(조회 보완), `core/gitops/**`(보완), `core/config/**`, `core/graph/**`, `cmd/theora/run.go`·`main.go`와 테스트, `core/policy/budget_test.go`·`policy_test.go`(engine 상한 값만), `docs/core/DESIGN.md`(§3.1·§17.8-1·§17.9 정정만), 이 문서.

**release-status — `status`·UI의 `RELEASE` 절 (§17.9 상태 표시).** `release-run` 뒤. `MAESTRO` 절 앞에 `RELEASE` 절: 가장 최근 release run 한 줄(`PR #<n> <url>  <running | merged <12자> | fix goal <id> | head_moved | fix_limit | nothing_to_release | <failure>>  <finished_at, running이면 started_at>`)과 그 run이 등록한 fix Goal이 `done`이 아니면 `fix goal <id>  <상태>`. release run이 없으면 절을 생략한다. UI `/status`도 같다. 완료 조건: `TestStatusShowsRelease`(release run 없음 → 절 없음; 병합·fix Goal·실패 세 경우). 변경 허용 경로: `cmd/theora/output.go`·`ui.go`·`ui.html`과 테스트.

**rebuild-switch — 재빌드한 바이너리로의 교체를 다시 실행해야 하는 stage가 끝난 뒤로 미룬다 (§17.10).** `p2-release` 전부 병합 뒤 시작한다(같은 `core/engine/` 파일). 빌드가 끝나면 교체 대기에 들어가 새 attempt·Maestro·release는 시작하지 않고, 이미 시작한 attempt의 capture·gate·review·merge 사슬은 끝까지 보낸다. 모든 attempt 작업이 열린 implement run(`continued_from` 없는 round 1이거나 `model_request`가 있는) 안에 있고 Maestro·release 작업과 빌드가 없으며 마지막 빌드 시도 뒤 빌드 경로 변경이 없으면 교체한다(열린 implement는 `interrupted` → §17.2로 이어 감). 판정은 store의 `running` 행이 아니라 engine의 작업 상태로 한다(stage 사이의 틈도 마지막 stage로 재진입하므로). 대기 중 병합이 빌드 경로를 바꾸면 새 head로 다시 빌드해 교체는 한 번만 한다. 대기 30분이 지나면 지금처럼 바로 교체한다. 완료 조건: `TestRebuildWaitsForGateBeforeSwitch`, `TestRebuildPendingHoldsAdmission`, `TestRebuildPendingFinishesChain`, `TestRebuildPendingRebuildsOnNewHead`, `TestRebuildPendingWaitsBetweenStages`, `TestRebuildPendingReleaseAfterSwitch`, `TestRebuildPendingCap`, 기존 `TestRebuildTriggersOnCoreChange`·`TestRebuildStopsActiveRun`·`TestRebuildUsesProjectExecutor` 통과. 변경 허용 경로: `core/engine/`, `core/policy/`(engine 상한을 4,500으로 올릴 때만), `docs/core/DESIGN.md`(§3.1 상한을 올릴 때만).

**p2-console — 운영 콘솔, provider 한도, Telegram (§17.11).** Goal `docs/core/goals/p2-console.json`, Task 넷을 순서대로: `quota-source`(core/codex 한도 조회·세 provider의 응답 헤더 해석·refresh 저장 직전 확인(lock 없음), store `quotas`·`telegram_messages` 표, fileProvider의 헤더 반영과 wake) → `console-read`(새 콘솔 화면·SSE·GET API, `ui.html` 대체) → `console-write`(POST 경로, `config.SaveRoles`, 엔진 시작·정지·UI 재시작, provider 연결, 한도 새로고침) → `telegram`(연결·알림·답장·`/status`). 각 Task의 범위·완료 조건 테스트·변경 허용 경로는 DESIGN §17.11-8이 정본이다. 브라우저 동작은 Goal 완료 뒤 운영 세션이 실제 DB로 확인하고 evidence를 `.theora/`에 남긴다.

**p2-console-fix-1 — service_tier "default" = fast 끔.** Goal `docs/core/goals/p2-console-fix-1.json`, `p2-console` 바로 뒤(`p2-login` 앞)에 등록한다. Task 하나 `service-tier-default`: fast를 끈 상태를 빈 값 대신 `"default"`로 명시하고(요청 본문에는 넣지 않음, 상속 해제), SaveRoles·설정 토글이 이를 쓰며, 관련 DESIGN 문장(§8.2·§8.3·§11·§17.11-2·§17.11-6)을 같은 PR에서 고친다. 범위·완료 조건·변경 허용 경로는 Goal 파일의 Task spec이 정본이다 (DESIGN은 console-write가 §17.11-6을 고치는 중이라 이 Task가 함께 고친다).

**p2-login — Claude·xAI 직접 로그인과 CLI 버전 (§17.12).** Goal `docs/core/goals/p2-login.json`, `p2-console`·`p2-console-fix-1`이 끝난 뒤 등록한다. Task 하나 `provider-login`: Claude PKCE·xAI device flow 로그인(`theora login`과 UI `/provider/connect`), CLI 자격 복사(`AdoptCLI`)와 `claude --version` 삭제, GitHub release에서 CLI 버전을 하루 한 번 가져와 User-Agent 갱신. 범위·완료 조건·변경 허용 경로는 DESIGN §17.12가 정본이다. CLI 자격 없는 로그인과 live smoke는 Goal 뒤 운영 세션이 확인한다.

**p2-accounts — provider당 여러 계정과 자동 전환 (§17.14).** Goal `docs/core/goals/p2-accounts.json`, `p2-login` 뒤·`p2-briefer` 앞에 등록한다. Task 둘: `account-failover`(계정 파일·우선순위·추가/삭제, 소진·거부 시 같은 요청을 다음 계정으로, reasoning item 빼기, `accounts.state`, 계정별 한도) → `account-console`(설정 화면의 계정 목록·순서 바꾸기·계정 추가, 계정별 한도 카드). 범위·완료 조건·변경 허용 경로는 DESIGN §17.14-5가 정본이다.

**p2-briefer — Telegram 담당자 브리핑 (§17.13).** Goal `docs/core/goals/p2-briefer.json`, `p2-console`·`p2-login`·`p2-accounts` 뒤 등록한다. Task 하나 `briefer`: 새 역할 `briefer`(Maestro 설정 상속), `briefings` 표, 엔진의 brief run(읽기 tool과 `tell`, 종료 `reply`), Telegram 자유 텍스트를 브리핑 요청으로 받아 답장. 범위·완료 조건·변경 허용 경로는 DESIGN §17.13이 정본이다.

**p2-model-chain — 역할별 모델 목록과 자동 전환 (§17.15).** Goal `docs/core/goals/p2-model-chain.json`, `p2-accounts`·`p2-briefer`가 끝난 뒤 등록한다. Task 둘: `model-chain`(`roles.<role>` 배열과 상속·`SaveRoles`, 목록 최솟값 context window, `Request.Fallback`·`Response`의 provider·모델·계정, `fileProvider`의 모델 순서(계정 단위 상태 그대로), 모델 전환 뒤 reasoning 빼기와 첫 재독 예산 제외, 목록 provider 전부를 보는 auth pause) → `model-chain-console`(Role·모델 카드의 항목 목록과 상태 배지, 사용량 모델별 탭, 로그의 모델 표시). 범위·완료 조건·변경 허용 경로는 DESIGN §17.15-6이 정본이다.

**p2-provider-continue — provider 실패 뒤 같은 attempt를 잇는다 (§17.16).** Goal `docs/core/goals/p2-provider-continue.json`, `p2-model-chain`이 끝난 뒤 등록한다. Task 하나 `provider-continue`: `provider_unavailable`·`provider_rejected`로 끝난 run의 worktree·작업 출력을 남기고, backoff·auth pause가 풀리면 §17.2의 복원·재진입으로 같은 attempt·round를 잇는다. 잇지 못하면 prepare부터 하되 provider 실패 run의 salvage patch를 `# Previous attempt`에 넣는다. 범위·완료 조건·변경 허용 경로는 DESIGN §17.16이 정본이다.

**p2-compaction-format — checkpoint 요약 요청의 출력 형식 (§17.17).** Goal `docs/core/goals/p2-compaction-format.json`, 절 순서와 무관하게 지금 등록한다 (2026-10-08 사용자 결정). Task 하나 `checkpoint-format`: `codex.Request.OutputSchema`와 Responses 본문의 `text.format` json_schema(strict), compaction 요약 요청이 다섯 필드 스키마와 "# 요약할 기록" 입력 머리를 쓴다 (instructions 상수는 그대로). Claude 본문은 스키마를 보내지 않는다. 범위·완료 조건·변경 허용 경로는 DESIGN §17.17이 정본이다.

**p2-telegram-handover — Telegram은 Maestro가 넘긴 것만 묻는다 (§17.18).** Goal `docs/core/goals/p2-telegram-handover.json`, 절 순서와 무관하게 지금 등록한다 (2026-10-08 사용자 결정). Task 하나 `telegram-handover`: Telegram의 needs_input·blocked 알림을 그 Task가 Maestro escalate나 한도 도달로 사람에게 넘어간 뒤에만 보낸다. 범위·완료 조건·변경 허용 경로는 DESIGN §17.18이 정본이다.

**p2-followup-fixes — 운영 후속 결함 (§17.19).** Goal `docs/core/goals/p2-followup-fixes.json`, 절 순서와 무관하게 지금 등록한다 (2026-10-08 사용자 결정). Task 셋을 차례로(touches의 `core/policy/`): `provider-errors`(SSE failed `server_is_overloaded`·`server_error`는 5xx처럼 재시도 뒤 `provider_unavailable`, HTTP 400 모델 미지원은 `ErrModelUnsupported` → 계정 1시간 소진, auth pause 없음) → `agent-packet`(이전 attempt findings를 참고용으로 표시, findings 없는 round의 dispositions 오류 문구, implementer 계약 문장, 변경 없는 worktree의 `changed_files` `[]`) → `console-open-run`(`/api/log`의 `open`과 열린 run을 맨 뒤로, 로그 탭 강조). `status`의 `theora-briefer`는 재현되지 않아 바꾸지 않는다. 범위·완료 조건·변경 허용 경로는 DESIGN §17.19가 정본이다.

**p2-console-fixes — 콘솔 결함 (§17.20).** Goal `docs/core/goals/p2-console-fixes.json`, 절 순서와 무관하게 지금 등록한다 (2026-10-08 사용자 결정). Task 둘을 차례로(touches의 `cmd/theora/`·`core/policy/`): `console-inbox`(받은편지함의 Maestro escalate·한도 행은 §17.18 넘김이 지금 참인 blocked Task만, 결정 행은 done이 아닌 Task만. 판정은 새 `engine.TaskHandedOver` 한 곳이며 Telegram·브리핑 Inbox도 같이 쓴다) → `console-pages`(완료 행 전체로 상세 열기와 `/task/<goal>/<task>` 주소, `GET /usage`는 `Accept: text/html`이면 콘솔, 지난 access token은 "다음 사용 때 갱신", 상속 문구 "<역할> 설정을 따름", run 없는 `theora-briefer` 사용량 행 숨김). 범위·완료 조건·변경 허용 경로는 DESIGN §17.20이 정본이다.

**p2-release-progress — release 진행 표시 (§17.21).** Goal `docs/core/goals/p2-release-progress.json`, 절 순서와 무관하게 지금 등록한다 (2026-10-08 사용자 요청). Task 하나 `release-progress`: release run이 단계(`push`·`gate`·`pr`·`review`·`comment`·`merge`)마다 `note {"release_step"}`를 남기고, 콘솔은 모든 화면 위쪽 막대에 release 칩(단계·경과·결과), 프로젝트 화면 카드는 단계 표와 `PR 열기`·`로그 보기`, `theora status`는 `running <step>`, Telegram은 시작 알림 한 번과 결과별 문장. 범위·완료 조건·변경 허용 경로는 DESIGN §17.21이 정본이다.

**p2-attempt-continue — attempt 실패 뒤 worktree를 확인하고 잇는다 (§17.22).** Goal `docs/core/goals/p2-attempt-continue.json`, 절 순서와 무관하게 지금 등록한다 (2026-10-08 사용자 결정). 네 Task가 모두 `core/engine`을 바꾸므로 의존 사슬이다: `engine-test-flakes`(provider signal timeout·`git worktree` 128 원인 재현과 수정, fixture 임시 저장소 정리, worktree 오류의 stderr 첫 줄) → `merged-gate-rerun`(실패 패키지가 모두 후보 diff 밖이면 같은 merge run 안에서 병합 tree gate 한 번 재실행) → `merged-gate-continue`(병합 tree gate 실패를 같은 attempt의 fix round로: Task worktree를 병합 commit으로 옮기고 같은 대화를 잇는다) → `attempt-inherit`(attempt 소모 실패도 worktree를 남기고 다음 prepare가 이어받을지 판정, 대화를 이을지는 실패 종류별). 범위·완료 조건·변경 허용 경로는 DESIGN §17.22가 정본이다.

**p2-console-mockup — 콘솔을 참고 화면대로, G·T 번호 (§17.23·§17.24).** Goal `docs/core/goals/p2-console-mockup.json`, 절 순서와 무관하게 지금 등록한다 (2026-10-09 사용자 결정, p2-attempt-continue와 함께 진행). Task 넷을 차례로: `console-shell`(공통 토큰·글꼴·선 아이콘·배지·표·분할 상세 패널, 사이드바·위쪽 막대·받은편지함. `cmd/theora/console`만 바꾸므로 바로 시작할 수 있다) → `display-ids`(Goal·Task 번호 `G-n`·`T-n`, Goal 제목 40자와 `summary`, `status`·인자·Telegram·snapshot, 기존 goal 파일 제목 줄이기) → `console-board`(보드 한 표와 그룹 띠, 분할 상세, 완료, `T-n | 제목` 표기) → `console-pages`(프로젝트·사용량·설정). 범위·완료 조건·변경 허용 경로는 DESIGN §17.23·§17.24가 정본이다.

**p2-worktree-keep — attempt 실패 뒤 worktree 이어하기 (§17.22 재구성).** Goal `docs/core/goals/p2-worktree-keep.json` (2026-10-09 사용자 결정). `p2-attempt-continue`를 닫고 flake 재현·원인 규명(`engine-test-flakes`)을 뺀 세 Task를 다시 등록한다: `attempt-inherit`(attempt 소모 실패·needs_input도 worktree를 남기고 다음 prepare가 이어받기, answer 뒤 같은 attempt·round) → `merged-gate-rerun` → `merged-gate-continue`. `engine-test-flakes`는 다른 Goal이 끝난 뒤 관측된 flake 셋만의 좁은 Goal로 따로 설계한다. 범위·완료 조건·변경 허용 경로는 DESIGN §17.22가 정본이다.

**p2-console-polish — 콘솔 확인 뒤 결함 (§17.25).** Goal `docs/core/goals/p2-console-polish.json`, `p2-console-mockup` 뒤 실제 DB 확인(2026-10-09)에서 나온 결함 1~9를 고친다. Task 둘을 차례로(둘 다 `cmd/theora/console`): `console-data`(gate 명령 결과의 한 줄 요약, 프로젝트·사용량 Goal 순서를 seq로, `/api/settings`는 네트워크 없이 바로 응답하고 모델 후보는 새 `/api/settings/models`로 나중에) → `console-view`(24시간 로그 시각과 `stamp`, 640px 미만 표 칸 숨김, 완료 ID 칸·Provider 표 열 폭·`UI 종료` 제거, 한도 목록 스크롤 유지·아이콘 새로고침·카드 선택, 리셋 `4일 3시간 후 · 10/14 12:47`, 상세 패널 스크롤 하나·탭 줄의 `원본`·접히는 한 줄 입력). 범위·완료 조건·변경 허용 경로는 DESIGN §17.25가 정본이다.

**p2-console-tidy — 콘솔 위쪽 막대·엔진 버튼·Role 두 열 (§17.26).** Goal `docs/core/goals/p2-console-tidy.json`, `p2-console-polish` 확인 뒤 사용자 요청(2026-10-09). Task 하나 `console-tidy`: `nothing_to_release` release 칩과 실행 중 엔진 상태 표시 숨김, 엔진 시작·정지는 `저장되었습니다.` 없이 상태가 바뀔 때까지 1초마다 다시 받아 그림, 사용량 첫 탭 `계정별`, Role·모델 카드 두 열. 범위·완료 조건·변경 허용 경로는 DESIGN §17.26이 정본이다.

**p2-release-branch — release PR의 head는 전용 브랜치 (§17.27).** Goal `docs/core/goals/p2-release-branch.json`, 절 순서와 무관하게 지금 등록한다 (2026-10-08 사용자 결정). Task 하나 `release-branch`: release가 리뷰할 commit을 `theora-release`에 push(fast-forward, force 없음, 새 `gitops.PushCommit`)하고 PR을 `--head theora-release`로 연다. 통합 브랜치가 release 도중 움직여도 리뷰한 commit을 병합하고 새 커밋은 다음 release가 그 부분만 리뷰한다. 범위·완료 조건·변경 허용 경로는 DESIGN §17.27이 정본이다.

**p2-babysitter — 방향 감독 babysitter (§17.28).** Goal `docs/core/goals/p2-babysitter.json`, 절 순서와 무관하게 지금 등록한다 (2026-10-09 사용자 결정, Issue #405). Task 둘을 차례로: `babysit-agent`(implement run의 첫 쓰기·예산 1/3·2/3에 `Spec.Watch`를 동기로 부르고, 흔적(tool 호출 줄·engine 메시지·message text, reasoning 제외)과 worktree diff를 넘기며, 돌아온 text를 `# Direction check` user message로 붙인다. 실패는 fail-open. 다섯 번째 역할 `babysitter`의 tool `ok`·`nudge`와 계약, implementer 계약의 한 단락) → `babysit-engine`(`roles.babysitter` opt-in과 상속·`SaveRoles`, 예약 Goal `theora-babysitter`의 `stage='watch'` run, `watchPacket`, provider 격리와 30분 watch backoff(전역 admission은 바꾸지 않음), 시작 시 열린 watch run 정리, 설정 카드 다섯째와 사용량 탭). 완료 조건 테스트 이름과 변경 허용 경로는 §17.28-5.

**p2-log-view — Task 로그 줄 합치기·펼치기 (§17.29).** Goal `docs/core/goals/p2-log-view.json`, 절 순서와 무관하게 지금 등록한다 (2026-10-09 사용자 요청). Task 하나 `log-view`: 콘솔 Task 로그에서 `tool_call`과 짝 `tool_result`(`call_id`), `model_request`와 다음 `model_response`를 한 줄로 합치고 tool별 요약(`edit_file`은 `경로 · −a +b줄`)·결과 칸·걸린 시간을 보이며, 잘린 줄은 눌러서 `GET /api/log/<goal>/<task>?event=<seq>`의 본문을 펼친다. briefer 출력은 그대로. 완료 조건 테스트 이름과 변경 허용 경로는 §17.29-3.

**p2-stream-retry — 끊긴 응답 스트림 재시도 (§17.30).** Goal `docs/core/goals/p2-stream-retry.json`, 절 순서와 무관하게 지금 등록한다 (2026-10-09 사용자 결정). Task 하나 `stream-retry`: `Frames`가 읽기 오류·종료 이벤트 없는 EOF에 `ErrStreamBroken`(원인 문구 포함)을 돌려주고, `finishSend`가 그 오류를 overloaded failed와 같은 루프(2,4,8,16,32s, 최대 5회)로 같은 본문을 다시 보낸 뒤에만 `provider_unavailable`로 끝낸다. 완료 조건 테스트와 변경 허용 경로는 §17.30-1.

**p2-settings-select — 설정의 모델은 고르기만 한다 (§17.31).** Goal `docs/core/goals/p2-settings-select.json`, 절 순서와 무관하게 지금 등록한다 (2026-10-09 사용자 결정, §17.32보다 먼저). Task 둘을 차례로: `settings-models`(Claude `/v1/models` 조회, 모델 항목에 `context_tokens`, 저장 시 컨텍스트 창 검사 400, 설정 `models.shown`과 `SaveShownModels`·`POST /settings/models`) → `settings-select`(모델 `select` 하나와 provider 자동, 드래그로 순서 변경, 저장 버튼 없는 자동 저장과 409 재적재, `models.shown`으로 보일 모델을 고르는 카드와 `새 모델 갱신`, 독립 두 열). 완료 조건 테스트와 변경 허용 경로는 §17.31-4.

**p2-conflict-round — merge conflict는 같은 attempt의 round로 (§17.32).** Goal `docs/core/goals/p2-conflict-round.json`, §17.31 뒤에 등록한다 (2026-10-09 사용자 결정, run 1452 관측). Task 둘을 차례로: `conflict-round`(merge 6-2의 충돌을 Task worktree에 head를 병합해 표식을 남기고 같은 대화의 `# Merge conflict` round로, capture의 표식 검사 `conflict_unresolved`, 충돌 round는 `max_fix_rounds` 밖 attempt당 2회, 복원) → `head-sync`(재개·이어받기·capture 뒤 head를 먼저 병합: 깨끗하면 base 갱신과 6-2 gate 생략, 충돌이면 재개 때는 두고 capture 때는 바로 round). 완료 조건 테스트와 변경 허용 경로는 §17.32-5. `conflict-round`는 merge/capture continuation·표식 검사·충돌 round 두 회·재시작 복원·abort 후 base 선택을 구현한다. `conflict_unresolved` 저장 검증을 위해 사용자 승인으로 `core/store/runs.go`의 failure 목록과 `runs_test.go`의 해당 round-trip 검증만 추가한다. 재개·capture head sync는 다음 `head-sync` Task의 범위다.

**babysitter-remove — 방향 점검을 없애고 규칙 위반은 엔진이 즉시 알린다.** 정본 [babysitter-remove](../design/babysitter-remove.md) (§17.28-7, 2026-10-14 사용자 결정). `rule-notices`(허용 경로 밖 쓰기·기존 테스트 삭제 두 규칙, LLM 없음) → `remove-watch`(역할·새 watch run·예약 Goal 생성·설정 카드 제거, 옛 설정 무시/WARN/저장 소거, 옛 DB 행과 시작 시 interrupted 정리 유지, 리뷰어 충돌 의도 확인·일곱 카드·철회 문서) → `goal-review`. 운영 DB 확인·측정은 착륙 뒤 운영 세션이다. 옛 p2-babysitter Task 행은 이력이다.
