# 구조 검사가 자기 worktree만 읽는다 (structure-own-tree)

`cmd/structurecheck`의 source discovery가 검사 root 아래에 있는 다른 저장소·추가 worktree(하위 디렉터리에 `.git` 항목이 있는 곳)를 읽지 않게 한다. 그러면 사람이 메인 checkout에서 돌리는 `theora gate`가 다른 세션의 worktree 파일 때문에 실패하지 않는다.

이 파일이 이 Goal의 설계 정본이다.

## 0. 결과

**관측 (운영 세션, 2026-10-16, main d04948e1).**
- 메인 checkout(`I:\project\igor-theora`)에서 `go run ./cmd/theora gate`가 exit 1이다. 실패한 명령은 `theora.gate.json`의 마지막 명령 `go run ./cmd/structurecheck -root .`이다.
- `Discover`(`internal/structurecheck/discovery.go:43-87`)는 `filepath.WalkDir`로 root 아래 모든 `.go`를 읽고, 이름이 `.git`인 디렉터리와 root 바로 아래 `.relay`·`.theora`만 건너뛴다.
- 그래서 저장소 안 `.claude/worktrees/*`에 있는 다른 Claude 세션의 git worktree 13개(각각 `.git` 파일이 있는 추가 worktree)까지 읽는다. 이 경로는 `.git/info/exclude`로 git에서만 가려져 있다. hard finding은 `.claude/worktrees/vibrant-dubinsky-3c1e40/.theora/probe-chain/main.go`의 gofmt 위반 하나이고, soft 경고 638건도 대부분 이 worktree들의 중복 사본이다.
- 엔진의 Task gate는 `.theora/wt/…`의 깨끗한 worktree에서 돌아 영향이 없다. 사람이 메인 checkout에서 돌리는 gate만 깨진다.

**사용자 결정 (2026-10-16).** 각 gate는 자기 worktree만 본다.
- 규칙: 걸을 때 root가 아닌 디렉터리 안에 `.git` 항목(파일 = 추가 worktree·submodule, 디렉터리 = 저장소)이 있으면 그 디렉터리 전체를 건너뛴다.
- 이름 목록(`.claude` 등)을 더하거나 `git ls-files`로 바꾸지 않는다. worktree가 어디에 생기든 막히고, Go 도구가 자기 `go.mod`가 있는 하위 모듈을 `./...`에서 빼는 경계와 같은 모양이다.
- 기존 `.git` 디렉터리 건너뛰기, root 바로 아래 `.relay`·`.theora` 건너뛰기, symlink 규칙은 그대로 둔다.

**결과.**
1. `Discover(root)`는 root가 아닌 디렉터리 `d`에 `d/.git` 항목이 있으면(종류 무관, `os.Lstat` 성공) `d` 아래를 읽지 않는다. root 자체에 `.git`이 있어도 root는 건너뛰지 않는다 (worktree root에서 검사하는 엔진 Task gate가 지금처럼 돈다).
2. `d/.git`의 존재를 확인하다 "없음" 밖의 오류가 나면 지금의 다른 discovery 실패처럼 `*DiscoveryError`(Path는 `d`의 root 상대 slash 경로)로 돌려준다. 오류를 삼키거나 그 디렉터리를 조용히 읽거나 건너뛰지 않는다.
3. `docs/code-structure-policy.md`의 source discovery 원칙 문장이 이 제외를 적는다.
4. 착륙 뒤 메인 checkout(main = 착륙 commit)에서 `go run ./cmd/structurecheck -root .`과 `go run ./cmd/theora gate`가 exit 0이다.

**범위 밖.** 검사 대상 `.go` file symlink의 target 규칙은 바꾸지 않는다 (root 안 일반 alias는 target이 하위 저장소 안이어도 지금처럼 허용). `.gitignore`·`.git/info/exclude`는 읽지 않는다. `theora.gate.json`은 바꾸지 않는다.

**확인 방법.** 완료 조건 테스트(§2), Task gate exit 0, 착륙 뒤 운영 세션이 메인 checkout에서 위 결과 4의 두 명령을 돌려 exit 0 원문을 남긴다.

## 1. 부족한 것

1. `Discover`의 WalkDir 콜백이 디렉터리에서 이름(`.git`)과 root 상대 예약 경로(`.relay`·`.theora`)만 보고, 그 디렉터리가 다른 저장소·worktree의 root인지 보지 않는다.
2. 하위 저장소를 건너뛰는지 확인하는 테스트가 없다. 기존 테스트는 root `.git` 디렉터리 안의 파일만 제외를 확인한다(`source_test.go:52`).
3. `docs/code-structure-policy.md:254`의 discovery 원칙은 `.git/**`와 root `.relay`·`.theora`만 제외 대상으로 적는다. `docs/core/design/16-phase2-first.md:147` gofmt 단락의 "(`.theora`·`.relay`는 기존처럼 제외)"도 같은 범위만 적는다.

## 2. Task

### skip-nested-repos — 하위 저장소·worktree를 discovery에서 건너뛴다

읽을 것: 본 설계 §0·§1, `docs/code-structure-policy.md` 250-257행(source discovery 원칙), DESIGN §16의 gofmt 단락(`docs/core/design/16-phase2-first.md:147`), DESIGN §3, `internal/structurecheck/discovery.go`, `internal/structurecheck/source_test.go`·`format_test.go`.

구현:
- WalkDir 콜백의 디렉터리 분기에서 `path != canonicalRoot`이면, 기존 이름·예약 경로 검사 다음에 `os.Lstat(filepath.Join(path, ".git"))`를 본다. 성공이면 `filepath.SkipDir`, `errors.Is(err, fs.ErrNotExist)`면 계속 걷는다, 그 밖의 오류면 `discoveryError(canonicalRoot, path, "stat nested git", err)`를 돌려준다.
- `Discover`의 doc 주석을 새 제외 규칙에 맞게 고친다.
- `docs/code-structure-policy.md`의 discovery 원칙 문장에 "검사 root가 아닌 디렉터리 중 `.git` 항목(파일 또는 디렉터리)이 있는 디렉터리 아래 전체(다른 저장소·추가 worktree·submodule)"를 제외 대상으로 더한다. `16-phase2-first.md:147`의 괄호도 같은 뜻으로 맞춘다(선택).
- production 변경은 십여 줄이다. 전체 검사는 gate가 한다. implementer는 `go test ./internal/structurecheck/`와 `go run ./cmd/structurecheck -root internal/structurecheck`만 돌린다.

완료 조건 테스트 `TestCheckSkipsNestedRepositories` (`internal/structurecheck/format_test.go`):
- 임시 root에 `.git` 파일(`gitdir: elsewhere`)을 두고, gofmt 위반 `.go`를 다음 네 곳에 둔다: `plain/bad.go`, `linked/bad.go`와 `linked/.git` **파일**, `repo/bad.go`와 `repo/.git/HEAD`(`.git` **디렉터리**), `deep/a/bad.go`와 `deep/a/.git` 파일. 그리고 gofmt를 지킨 `deep/ok.go`를 둔다.
- `Check(root)`의 `Failures`가 정확히 `plain/bad.go`의 gofmt 하나이고, `OperationalFailures`가 비어 있다. `Discover(root)` 경로 목록은 `deep/ok.go`, `plain/bad.go`다 (root의 `.git` 파일 때문에 root가 건너뛰어지지 않는다).
- `Discover(filepath.Join(root, "linked"))`는 `bad.go`를 돌려준다 (검사 root 자신은 `.git`이 있어도 읽는다).
- 기존 `TestDiscover*`·`TestReportsUnformattedGoFile`은 그대로 통과한다.

변경 허용 경로:
- `internal/structurecheck/discovery.go`
- `internal/structurecheck/source_test.go`
- `internal/structurecheck/format_test.go`
- `docs/code-structure-policy.md`
- `docs/core/design/16-phase2-first.md`

touches: `internal/structurecheck/discovery.go`, `internal/structurecheck/format_test.go`, `docs/code-structure-policy.md`. deps: 없음.

brief — 왜: 메인 checkout gate가 저장소 안에 있는 다른 세션의 git worktree 파일 때문에 실패한다. 무엇을: structurecheck discovery가 하위 저장소·worktree(`.git` 항목이 있는 하위 디렉터리)를 건너뛰게 한다. 어떻게: WalkDir 디렉터리 분기에서 root가 아닌 디렉터리의 `.git`을 `Lstat`해 있으면 `SkipDir`, 없음 밖의 오류는 `DiscoveryError`로 돌리고, 정책 문서 문장을 맞춘다.

## 3. 설계 리뷰 네 질문

1. 엔진 밖 행위자: discovery는 읽기 전용이다. 걷는 도중 다른 세션이 worktree를 만들거나 지우면 그 디렉터리를 건너뛰거나(`.git`이 보임) 읽는다(아직 없음). 지금도 걷는 도중 파일 변경에 대해 같은 보장(그 순간의 디렉터리 상태)만 있다.
2. 엔진 자기 수정: `internal/structurecheck`·`cmd/structurecheck`는 엔진 바이너리 빌드 대상(`core`·`cmd/theora`·`go.mod`·`go.sum`)이 아니고, gate가 candidate tree에서 `go run`으로 돌린다. 재빌드·중간 상태 엔진 문제가 없다.
3. 전환: 운영 상태·설정·DB를 바꾸지 않는다. 엔진 Task gate는 worktree root에서 돌아 결과가 같다 (root 아래에 `.git` 항목이 있는 하위 디렉터리가 없다). 메인 checkout은 착륙 뒤 main을 fast-forward하면 바로 적용된다.
4. 다른 Goal: 열린 Goal은 G-192 ui-standard(`docs/core/` 문서·`roles/designer/agent.md`)와 G-193 console-standard(`cmd/theora/console/`)다. `internal/structurecheck`·`docs/code-structure-policy.md`·`16-phase2-first.md`와 겹치지 않는다.
