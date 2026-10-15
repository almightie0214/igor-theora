# 테스트 fixture가 git 없이 설정만 만든다 (project-add-fixtures)

cmd/theora 테스트의 공용 fixture(`projectStore`, `gitProject` 등)가 `theora project add` 대신 예전 `theora init`처럼 설정 파일과 gate 초안만 쓴다. 테스트 임시 폴더는 다시 gate가 준 TMP(Defender 제외 경로)를 쓴다. `project add` 자체를 검사하는 테스트만 실제 명령을 부르고, 그중 자기 `.git`이 없는 폴더는 저장소 밖 캐시 폴더에서 만든다. production 코드는 바꾸지 않는다.

이 파일이 이 Goal의 설계 정본이다.

## 0. 결과

**요청 (운영자, 2026-10-15).** gate 실패가 시간 초과 때문인지 조사해 달라는 요청이었다. 원인이 코드면 테스트·fixture 수정 Goal로 고친다. gate 동시성을 줄이는 방향은 쓰지 않는다. 조사 근거는 `.theora/evidence/gate-slowdown-20261015/README.md`에 있다. 사용자 결정: fixture는 git 없이 설정만 만든다("그렇게 고치는게 낫겠다").

**project-add의 후속이다.** 원인은 G-164 project-add의 Task `project-add-command`(89fe502b, 359f59af)다. 그 Goal은 goal-review(T-431)까지 끝나 Task를 더할 수 없으므로(task-add 설계 §0: goal review run이 시작된 Goal은 `review_started`로 거부), project-add-doc처럼 후속 Goal로 고친다.

**원칙.** G-116 fake-git-tests가 정한 DESIGN §3.3 둘째 항과 같다: git의 결과는 실제 git으로 증명하고, git 결과가 필요 없는 준비 단계는 git을 부르지 않는다. 당시 cmd/theora 테스트는 git을 부르지 않는 `theora init` 뒤 저장소를 읽기만 해서 대상에서 빠졌다(`docs/design/fake-git-tests.md` 90행, 그때 cmd/theora 23–25 s). project-add가 fixture를 `project add`로 바꾸면서 이 전제가 깨졌다.

**관측할 결과.**
- 지금: 같은 gate 안 cmd/theora/engine 패키지 시간 비율이 89fe502b 전 31회 중앙값 0.68(0.55–0.96)에서 뒤 12회 1.71(1.63–1.83)이 됐다. 도약은 89fe502b 한 커밋에서 일어났다(gate 5118 → 5126: cmd/theora 320 → 541 s, engine 333 → 332 s). 10-15 02:52Z 이후 cmd/theora는 25분 제한에 걸린다.
- 바뀐 뒤: `configProject`·`projectStore`의 설정 준비는 git을 0회 부른다(지금은 빈 폴더의 `project add`가 약 12회, 기존 저장소에서 약 17회, git 한 번에 프로세스 2개). `gitProject`는 원래의 저장소 준비 명령(init, initial commit, gate commit)만 남는다. 단독 gate의 비율이 1.0 아래로 돌아간다. 테스트가 `%LocalAppData%\theora-tests-*`를 만들지 않는다.
- 바뀌지 않는 것: `project add`의 동작과 그 검사들(project_test.go 19개, main_test.go의 ProjectAdd 테스트들)은 그대로 통과한다. production 파일(`cmd/theora/*.go` 중 `_test.go`가 아닌 것, `core/`)은 diff에 없다.

**확인 방법.**
1. 테스트: 3절의 완료 조건.
2. 착륙 뒤 운영 확인: 재부팅 뒤(시스템 쪽 느려짐 요인을 제외한 상태) 단독 gate 3회에서 cmd/theora/engine 비율이 1.0 이하인지 `gates.py`로 본다. 재부팅 전후로 `kernel-leak-probe.ps1`도 실행해 남긴다.

## 1. 부족한 것

1-1. **공용 fixture가 `project add`를 부른다.** `cmd/theora/tasks_test.go` `projectStore`(17–30행)는 빈 `t.TempDir()`에 `invoke(t, dir, "project", "add", dir)`를 부른다. 89fe502b 이전에는 `invoke(t, dir, "init")`였고, `init`은 `initialize(a, cwd)`와 `draftGate(a.project, out)`만 실행해 git을 부르지 않았다(cd5a38e7 `cmd/theora/main.go` 209–214행). 지금 `project add`(`cmd/theora/project.go` `projectAdd` 39행~, `projectCreate`, `projectCommit`)는 빈 폴더에서 `InspectProject`(rev-parse, --version, check-ref-format)와 init, show-ref, read-tree, update-index, write-tree, commit-tree, update-ref, symbolic-ref, reset을 부른다. `projectStore` 직접 호출은 148곳이고, 그 위에 `writeConsole`(`console_write_test.go` 35행, 호출 96곳)이 `projectStore`를 부른다. `cmd/theora/run_test.go` `gitProject`(38–50행, 호출 35곳)도 같은 변경을 받았고, 이미 저장소라 검사 git이 더 붙는다. 별도 HOME을 지정하지 않은 `project add` 호출은 TestMain이 정한 공유 HOME의 `projects.json`에 기록을 시도한다(`projectHome`을 쓰는 project_test.go는 HOME을 따로 격리하고, 기록 잠금 실패는 경고다: `project.go` 163행).

1-2. **cmd/theora에는 직렬 top-level 테스트가 168개 있다**(HEAD의 top-level 테스트 547개 중, cd5a38e7 149, 89fe502b 160). fixture 비용이 그대로 벽시계 시간에 더해진다. 타임아웃 순간 cmd/theora에서 도는 테스트는 1–3개였다(5199, 5211).

1-3. **테스트 임시 폴더가 Defender 제외 경로 밖이다.** `cmd/theora/console_profile_test.go` `TestMain`(15–42행)은 359f59af부터 `os.UserCacheDir()` 아래 `theora-tests-*`를 만들고 HOME, USERPROFILE, TMPDIR, TMP, TEMP를 모두 그 폴더로 바꾼다. 그래서 패키지 안의 모든 `t.TempDir()`, `buildChild`의 `go build` 작업 폴더가 C:로 간다. gate의 TMP(`.theora/tmp/run-N-gate`)는 Defender 제외 경로지만 이 폴더는 아니다. 10-15 조사 때 `theora-tests-*` 폴더 368개가 남아 있었다(357개는 빈 폴더, 11개는 타임아웃으로 죽은 테스트의 임시 저장소). 사용자 요청으로 같은 날 모두 지웠다. 이렇게 바꾼 이유는 주석대로 "빈 폴더 프로젝트가 checkout의 저장소를 물려받지 않게" 하려는 것이었다. gate TMP는 메인 checkout 안이라 `.git`이 없는 폴더에서 `git rev-parse`가 부모 저장소를 찾는다. 이게 필요한 것은 자기 `.git`이 없는 폴더에 실제 `project add`를 부르는 테스트뿐이다. `core/gitops/repo_test.go` `TestInspectProjectWithoutCommit`(14행~)은 그 한 테스트만 캐시 폴더를 쓴다. gitops는 `GIT_*` 환경 변수를 걸러내므로(`core/gitops/repo.go` `gitEnvironment` 267행) `GIT_CEILING_DIRECTORIES`로는 막을 수 없다.

## 2. 설계

**fixture 도우미 (새 `cmd/theora/project_fixture_test.go`).**
- `configProject(t *testing.T, dir string)`: 예전 `init`과 같다. `initialize(arguments{project: dir, branch: "main"}, dir)`와 `draftGate(dir, io.Discard)`를 부르고 오류면 `t.Fatal`이다. git과 프로젝트 목록을 건드리지 않는다. `arguments`에 필요한 다른 필드가 있으면 `parseArguments([]string{"project", "add", dir}, dir)`의 결과를 쓴다(실제 명령과 같은 기본값을 얻는다).
- `outsideRepoDir(t *testing.T) string`: `os.UserCacheDir()` 아래 `os.MkdirTemp(cache, "theora-project-")`로 만들고 `t.Cleanup`에서 `os.RemoveAll`을 한다(오류는 `t.Error`). `TestInspectProjectWithoutCommit`과 같은 방식이다. 자기 `.git`이 없는 폴더에 실제 `project add`를 부르는 테스트만 쓴다.

**fixture 교체.**
- `projectStore`: `invoke(t, dir, "project", "add", dir)` 대신 `configProject(t, dir)`를 쓴다. 폴더는 `t.TempDir()` 그대로다.
- `gitProject`: 같은 자리의 `invoke(...)`를 `configProject(t, dir)`로 바꾼다. git init, 빈 initial 커밋, gate 커밋은 그대로다(cd5a38e7과 같은 모양).
- fixture 폴더에 실제 저장소가 필요한 테스트는 `project add`로 만들지 않고 그 테스트(또는 `gitProject`)가 `gitTest`로 직접 `git init`한다. 운영 세션과 설계 리뷰의 정적 확인에서 fixture가 자동으로 만든 저장소에 의존하는 기존 단언은 발견하지 못했다. snapshot 경로(`console_snapshot.go` 51행, `console_links.go` 21행)는 폴더에 `.git`이 있으면 git을 부르는데, 설정 전용 fixture에서는 `.git` 부재 검사에서 반환하므로 테스트가 깨지는 것이 아니다. 구현자는 `go test ./cmd/theora`로 확인한다.
- `project add`가 주제가 아닌 테스트가 준비 단계로만 부르는 `invoke(t, X, "project", "add", X)`도 `configProject`로 바꾼다. 지금 알려진 곳은 `account_login_test.go` 153·190·289행, `main_test.go` 131행 `TestLoginProviderFlag`다. 구현자는 `grep '"project", "add"' cmd/theora/*_test.go`로 전체를 확인한다. 테스트가 `project add`의 결과(출력, 커밋, `.gitignore`, 목록)를 단언하면 실제 명령으로 남긴다.

**실제 `project add`를 부르는 테스트.** `project_test.go` 전체, `main_test.go`의 `TestProjectAddRefusesExisting`·`TestProjectAddRejectsBlankFlags`, `gate_test.go` 310행, `judge_test.go` `TestProjectAddOmitsJudge`, `console_babysitter_test.go` `TestProjectAddBabysitterOff`, `console_model_save_test.go` `TestProjectAddShownModels`다. 대상 폴더에 자기 `.git`이 없으면 `t.TempDir()` 대신 `outsideRepoDir(t)`를 쓴다. 설계 리뷰가 찾은, TMP만 되돌리면 부모 checkout을 찾아 실패할 테스트(모두 이 범위): `TestProjectAddDoesNotCopyContracts`(project_test.go 152), `TestProjectAddRegistryContention`(233·249·260), `TestProjectAddConcurrentRegistry`(266·276), `TestProjectAddEmptyDirectory`(320), `TestProjectListRegistry`(619·646, `home unavailable` 포함), `TestProjectAddRefusesExisting`(main_test.go 39), `TestProjectAddDraftsGateFile`의 모든 경우(gate_test.go 287·310), `TestProjectAddOmitsJudge`, `TestProjectAddBabysitterOff`, `TestProjectAddShownModels`. 이미 `git init`한 폴더(`projectRepo`, `gitProject` 계열)는 gate TMP 안에 그대로 둔다. 부모 저장소 거부를 검사하는 `TestProjectAddRefusesParentRepo`는 의도대로 부모 저장소 아래 폴더를 쓴다.

**TestMain.** 359f59af 이전(89fe502b) 모양으로 돌린다. HOME과 USERPROFILE만 `os.MkdirTemp("", "theora-test-home-")`로 바꾸고 TMPDIR·TMP·TEMP는 건드리지 않는다. 시작 때 `os.TempDir()` 값을 테스트 파일 변수 `startTemp`에 담는다(값은 TestMain만 쓴다. `childBuilds`처럼 테스트 전용이다).

**바꾸지 않는 것.** `cmd/theora/project.go`와 다른 production 파일, gitops, gate 설정(`theora.gate.json`)과 gate 동시성, 고정 대기 시간(awaitSignal 등).

## 3. Task

1. **`fixture-no-git` — 공용 fixture를 설정만 쓰게 하고 테스트 임시 폴더를 gate TMP로 돌린다** — 2절. 완료 조건:
   - `TestProjectFixturesWithoutGit` (새 `project_fixture_test.go`):
     - (`no-git`) `t.Parallel()` 없이(top-level 직렬 테스트), `t.Setenv("PATH", t.TempDir())`로 git을 찾을 수 없게 한 상태에서 `projectStore(t)`와 `configProject(t, <go.mod만 있는 t.TempDir()>)`가 성공한다. 설정 준비 구간에 git 호출이 0회라는 증거다(git을 부르면 실행 파일을 못 찾아 실패한다).
     - (`store`) `projectStore(t)`의 폴더에 `.theora/config/theora.json`이 있고 `.git`이 없다. `projectRegistryRead()`로 읽은 공유 목록에 이 폴더 경로가 없다(목록 전체가 비었거나 불변이라고 단언하지 않는다. 병렬 테스트가 같은 목록을 쓴다).
     - (`gate-draft`) `go.mod`가 있는 `t.TempDir()`에 `configProject`를 부르면 `theora.gate.json`이 생기고 `.git`은 없다(`draftGate`가 실제로 불렸다는 증거. 표식 없는 폴더에서는 `draftGate`가 파일을 만들지 않는다: `gate.go` 181행).
     - (`git`) `gitProject(t)`의 폴더에서 `git rev-list --count HEAD`가 2이고 `git log --format=%s`에 `Theora project add`가 없다.
     - (`outside`) `outsideRepoDir(t)` 폴더에서 `git -C <dir> rev-parse --show-toplevel`이 실패한다(부모 저장소가 없다).
   - `TestTestTempIsInherited` (같은 파일): `os.TempDir()`가 `startTemp`와 같고 `os.UserCacheDir()` 아래 `theora-tests-`로 시작하는 경로가 아니다.
   - `project_test.go`, `main_test.go`, `gate_test.go`, `judge_test.go`, `console_babysitter_test.go`, `console_model_save_test.go`, `account_login_test.go`의 기존 테스트가 단언을 바꾸지 않고 통과한다. 이들은 TMP가 메인 checkout 안(`.theora/tmp/run-N-*`)인 상태로 실행된다. 구현 worktree와 gate 모두 그렇다.
   - `go test ./cmd/theora -count=1`이 통과한다. 구현자는 같은 worktree의 착수 전 기준과 패키지 시간을 실행 원문으로 보고에 남긴다(비교용, 합격 기준 아님).
   - 변경 허용 경로: 새 `cmd/theora/project_fixture_test.go`, `cmd/theora/console_profile_test.go`, `cmd/theora/tasks_test.go`, `cmd/theora/run_test.go`, `cmd/theora/project_test.go`, `cmd/theora/main_test.go`, `cmd/theora/account_login_test.go`, `cmd/theora/gate_test.go`, `cmd/theora/judge_test.go`, `cmd/theora/console_babysitter_test.go`, `cmd/theora/console_model_save_test.go`. touches: 같은 열한 경로. grep으로 다른 `_test.go` 준비 단계 호출이 더 나오면 그 파일을 추가하되 `_test.go`만 허용한다.

Task가 하나라 goal-review는 붙지 않는다.

## 4. 이 Goal 밖 (운영자 판단)

- **시스템 쪽 느려짐.** 단독 gate의 engine 패키지가 uptime을 따라 72 s(10-14 13Z)에서 515 s(10-15 02:36Z)로 늘었다. 프로세스 생성마다 커널 객체가 쌓인다: Token 1.69M(3.5 GB), File 6.43M(2.45 GB), Event 3.67M. Event는 `MTKBTSVC`(MediaTek 블루투스 서비스)가 핸들 3.62M으로 쥐고 있다. 느려짐과의 인과는 증명하지 못했다. 재부팅하고 probe와 단독 gate 시간을 비교해 판정하고, MTKBTSVC 중지·드라이버 정리는 운영자가 정한다(시스템 설정).
- cmd/theora 직렬 테스트 168개를 병렬로 바꾸는 일. 이 Goal이 착륙한 뒤 다시 재고 정한다.
