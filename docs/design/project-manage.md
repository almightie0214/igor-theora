# 프로젝트를 이름으로 추가·제거·수정한다 (project-manage)

프로젝트는 이름과 디렉터리로 등록되고, 콘솔과 CLI에서 같은 절차로 추가(git이 없으면 새 저장소 또는 저장소 주소에서 가져오기)·제거(목록에서만)·이름 변경·디렉터리 갈음을 한다.

## 0. 결과

사용자 요청(2026-10-22, 프로젝트 추가 대화상자를 보며):

- "프로젝트 추가하는 팝업창이 영 이상한데."
- "프로젝트 이름을 넣고, 경로를 지정하고, 만약 경로에 git 정보가 없다면 init을 하거나 repo 주소를 받도록 해야 하는게 아닐까?"
- "프로젝트 추가/제거/수정(디렉토리 변경, 이름 수정 등)이 하나의 골이고, 단일콘솔로 여러 프로젝트를 관리할 수 있게 하는 골이 하나고." — 두 번째는 별도 Goal [console-all-projects](console-all-projects.md)다.
- 제거: "그게 맞아" — 목록에서만 뺀다. 프로젝트 디렉터리와 그 안의 `.theora/`는 건드리지 않는다.
- 디렉터리 변경: "'해당 이름의 프로젝트를 해당 디렉토리로 갈음한다.' 야. 내용이 같은지 보는게 아니야. 그 디렉토리에 .theora가 없으면 다시 init부터 가져가야 해. git도 마찬가지고."
- 브랜치: "브랜치는 항상 main이나 master지 뭐. 굳이 브랜치를? 우리 지금도 병합 브랜치 따로 안쓰잖아."

### 0.1 이뤄질 상태

1. **프로젝트는 이름을 가진다.** 홈 `~/.theora/projects.json`의 항목은 `{name, path, added_at}`이다. 이름은 비어 있지 않고 목록 안에서 대소문자를 무시하고 겹치지 않는다. 추가 때 이름을 주지 않으면 디렉터리 마지막 이름이다. 콘솔 프로젝트 표·보드 선택·사이드바가 이 이름을 보인다.
2. **추가에는 브랜치 입력이 없다.** 병합 브랜치는 이렇게 정한다.
   - 설정이 이미 있으면 그 설정의 `project.branch`가 병합 브랜치다. HEAD가 그 브랜치가 아니면 검증 실패다(지금 규칙).
   - 설정이 없고 저장소가 있으면 HEAD 브랜치다. `main` 또는 `master`가 아니거나 HEAD가 브랜치가 아니면(detached) 검증 실패다("main 또는 master를 checkout한 뒤 다시 실행").
   - `git init`이면 `main`이다.
   - clone이면 받아 온 기본 브랜치다. `main` 또는 `master`가 아니면 실패하고, 받아 온 디렉터리는 지우지 않은 채 그 사실을 알린다.
3. **git이 없는 경로는 두 갈래 중 하나로 시작한다.** 경로가 없거나 비어 있거나 `.git`이 없으면 `새 저장소`(`git init -b main`)나 `저장소 주소에서 가져오기`(주소를 받아 그 경로로 `git clone`) 중 하나를 고른다. 없는 경로는 `새 저장소`에서는 만들고 clone에서는 git이 만든다. clone은 빈 디렉터리이거나 없는 경로에만 허용한다. clone한 저장소는 원격을 가진 프로젝트가 되어, 엔진이 그 원격에 non-force push하고 `gh`가 인증돼 있으면 issue 사본을 만든다(DESIGN §9.4·§13.4의 기존 hosting 규칙).
   - **원격이 있는 프로젝트는 add가 끝나면 원격 브랜치가 add의 commit을 담는다.**
     - 규칙 하나: add가 commit을 만들어야 할 때는 로컬 브랜치가 원격과 같아야 한다. 로컬 head와 원격 추적 head가 다르면 exit 2다("원격과 맞춘 뒤 다시 실행"). 이미 upstream이 있던 저장소는 비교 전에 원격을 받아 온다(fetch). 방금 clone한 저장소는 clone이 받아 온 상태가 곧 원격이므로 받아 오지 않는다. 둘 다 없는 빈 원격(로컬 unborn, `origin/<branch>` 없음)은 같은 것으로 본다.
     - 같으면 작업 트리의 대상 파일이 원격의 것과 같으므로, 지금의 파일·commit 절차가 만든 commit을 그대로 non-force push한다. 사용자가 아직 올리지 않은 commit은 이 조건 때문에 섞일 수 없다.
     - 빈 원격(갓 만든 GitHub 저장소처럼 commit이 없는 저장소)이면 이 게시가 원격 브랜치를 처음 만든다. clone은 빈 저장소에서도 브랜치의 원격 설정(`branch.<b>.remote/merge`)을 쓰고, 비어 있던 원격 추적 ref는 이 push가 만든다. 따로 upstream을 설정할 일이 없다.
     - 쓸 파일이 없으면(이미 갖춘 저장소) 게시도 없으므로 이 조건을 보지 않는다. 로컬이 원격보다 뒤처져 있어도 추가된다.
   - 이유: 엔진은 원격이 있으면 원격 브랜치를 Task base로 쓴다. add의 commit이 로컬에만 있으면 로컬 브랜치가 원격보다 앞서 갈라지고, 빈 원격은 원격 추적 ref가 없어 엔진이 원격 브랜치를 찾지 못한다. 이것은 clone뿐 아니라 이미 원격이 있는 저장소를 add할 때도 지금 있는 결함이다.
4. **추가는 언제나 같은 절차다. 이미 있는 것은 두고, 없는 것만 만든다.** 디렉터리에 이미 git·`.gitignore` 항목·gate 파일·Theora 설정이 있으면 그것을 쓰고 새로 만들지 않는다. 없는 것만 만든다(git이 없으면 init/clone 선택). 검증(저장소·HEAD main/master·dirty)은 무엇이 이미 있든 늘 같다. 그래서 이미 쓰던 Theora 프로젝트를 추가해도, 다른 곳에서 옮겨 온 폴더로 갈음해도 같은 판단이다. 지금의 `이미 추가된 프로젝트` 실패는 목록에 같은 경로나 이름이 이미 있을 때만이다.
   - **프로젝트 경로의 정본은 설정 파일의 위치다.** `<프로젝트>/.theora/config/theora.json`이 있는 곳이 그 프로젝트다. 설정 안의 `project.path` 값은 쓰지도 믿지도 않는다. 지금은 파일 값이 위치를 덮어(`core/config/config.go:169-175`), 옮긴 폴더의 엔진이 옛 경로에서 돈다(`cmd/theora/main.go:233-245`). 위치 하나만 정본이면 폴더를 옮기거나 갈음해도 설정을 고칠 일이 없다.
   - **목록에 오른 프로젝트는 언제나 DB가 있다.** 추가(새로 만들 때와 목록에만 올릴 때)와 갈음은 목록에 쓰기 전에 그 프로젝트의 store를 한 번 열어 DB를 만든다(없으면 schema 생성, 있으면 기존 migration). 지금은 DB가 엔진 첫 실행 때에야 생겨, 콘솔이 "설정은 있고 DB는 없는" 등록 프로젝트를 오류 출처로 보이고 쓰기·엔진 시작을 거부한다. 그래서 등록 절차가 등록 상태를 끝까지 만든다.
5. **제거는 목록에서만 뺀다.** 디렉터리·`.theora/`·DB는 그대로 남고 다시 추가하면 이전 Goal 기록과 함께 돌아온다. 그 프로젝트에서 엔진이나 콘솔이 돌고 있으면 거부한다. 엔진은 기존 엔진 관측·실행 요청 신호로, 콘솔은 그 프로젝트의 살아 있는 `ui.pid`로 본다. CLI와 콘솔이 같은 신호를 본다. 도는 중에 목록에서 빠지면 그 프로세스가 쓰는 프로젝트를 콘솔이 더 이상 찾지 못하기 때문이다.
6. **이름 변경은 목록의 이름만 바꾼다.** 디렉터리·설정·Goal은 그대로이므로 엔진·콘솔이 돌고 있어도 된다.
7. **디렉터리 갈음은 "그 이름의 프로젝트를 이제 그 디렉터리로 본다"이다.** 두 디렉터리의 내용은 비교하지 않는다.
   - 새 디렉터리에 4의 추가 절차를 그대로 밟는다. 이미 있는 것은 두고 없는 것만 만든다(git이 없으면 init/clone도 고른다). 그 뒤 목록의 경로를 바꾼다.
   - 옛 디렉터리는 건드리지 않는다. Goal·Task 기록은 각 디렉터리의 `.theora/`에 있으므로, 갈음 뒤 그 이름으로 보이는 것은 새 디렉터리의 기록이다.
   - 제거와 같은 조건(옛 디렉터리에서 엔진·콘솔이 돌고 있음)에서는 거부한다. 새 경로가 다른 이름으로 이미 등록돼 있어도 거부한다.
8. **콘솔과 CLI가 같은 절차다.**
   - CLI 명령: `theora project add <path> [--name <이름>] [--clone <url>]`, `theora project remove <이름>`, `theora project rename <이름> <새 이름>`, `theora project path <이름> <path> [--clone <url>]`.
   - `project list`는 이름·경로·병합 브랜치·설정 존재를 보인다.
   - 콘솔의 `프로젝트 추가` 대화상자와 프로젝트 표의 행 동작(`이름 수정`·`디렉터리 바꾸기`·`제거`)은 이 함수들을 그대로 부른다.
9. **추가 대화상자는 누르기 전에 무슨 일이 일어날지 보인다.**
   - 칸은 `이름`과 `경로`다. 이름은 경로를 입력하면 마지막 폴더 이름으로 채우고, 사람이 고친 이름은 덮지 않는다.
   - 경로를 입력하면 상태 한 줄을 보인다: `폴더 없음`·`빈 폴더`·`git 없음`·`git 있음 · <브랜치>`·`Theora 프로젝트 · 목록에만 추가`.
   - git이 없는 상태에서만 `새 저장소 | 저장소 주소에서 가져오기` 선택과 주소 칸이 나온다.
   - [추가] 위에는 실제로 할 일을 한 줄로 적는다. 예: "`git init` · `.gitignore`·설정 생성 · main에 commit 1개".
   - 실패하면 대화상자는 입력을 유지하고 검증 실패 줄을 모두 보인다(지금 방식).

### 0.2 확인

- **리뷰 전 필수:** 각 Task에 적은 `go test` 명령이 exit 0이다. 검사는 동작만 본다. 등록·제거·이름 변경·갈음 뒤의 목록 파일 내용, 거부 조건별 실패와 목록 불변, 브랜치 자동 결정, 이미 설정이 있는 디렉터리의 목록 등록, clone 분기(cmd 쪽은 git 대역, 실제 clone은 `core/gitops` 스모크의 로컬 bare 저장소), 콘솔 경로가 같은 함수를 부르는지를 본다. 전체 검사는 gate가 한다.
- **착륙 뒤 운영 관찰(운영 세션, 필수 검사 아님):** 실제 콘솔(1440px)에서 다음을 보고 `.theora/evidence/project-manage/`에 캡처와 `projects.json`을 남긴다.
  1. 빈 임시 디렉터리를 `새 저장소`로 추가하면 새 행이 생긴다.
  2. 로컬 bare 저장소 주소를 `저장소 주소에서 가져오기`로 추가하면 새 행이 생긴다.
  3. 이름 수정·디렉터리 바꾸기(설정 없는 새 빈 디렉터리 → init 절차)·제거가 표에 반영된다.
  4. 착륙 직후 `theora project add I:\project\igor-theora`를 한 번 실행하면 이 저장소가 commit 없이(`commit: none`) 목록에 오른다.

## 1. 부족한 것

1-1. **목록에 이름이 없다.** `projectEntry`는 `path`·`branch`·`added_at`뿐이다(`cmd/theora/project.go:319-327`). 콘솔은 이름을 `filepath.Base(path)`로 만든다(`cmd/theora/console_projects.go:52`, `cmd/theora/console_snapshot.go:73`).

1-2. **목록은 더하기만 한다.**
- `projectRecord`는 잠금(`projects.json.lock` O_EXCL) 아래 같은 경로가 없을 때 끝에 더한다. 지우거나 고치는 함수가 없다(`cmd/theora/project.go:346-391`).
- 중복 판정이 서로 다르다. `projectRecord`는 경로 문자열을 그대로 비교하고, 콘솔은 `EvalSymlinks`로 정규화한 경로로 비교한다(`cmd/theora/console_projects.go:41-48,70-87`).

1-3. **브랜치는 입력이고 HEAD와 같아야 한다.** `--branch` 기본은 `main`이다(`cmd/theora/main.go:81,85,153`). HEAD가 다르면 실패한다(`cmd/theora/project.go:75-80`). 콘솔 대화상자에도 `브랜치` 칸이 있다(`cmd/theora/console/console.js:2451`).

1-4. **설정이 이미 있으면 무조건 실패한다.** `.theora/config/theora.json`이 있으면 `이미 추가된 프로젝트`로 exit 1이다(`cmd/theora/project.go:45-50`). 지금 홈 `projects.json` 자체가 없다(2026-10-22 운영 PC 관측). 그래서 이미 쓰고 있는 이 저장소는 목록에 올릴 방법이 없고, 콘솔 시작 프로젝트로 앞에 붙어서만 보인다(`cmd/theora/console_projects.go:40`).

1-5. **clone이 없다.**
- 저장소 코드에 `git clone` 호출이 없다.
- git 실행은 `Repo.LocalIndex` → `executeCommand` 한 경로다. hooks를 끄고 `GIT_*`를 지우며 `GIT_TERMINAL_PROMPT=0`, 2분 timeout, 저장소 잠금을 건다(`core/gitops/repo.go:186-197,296-343`).
- 네트워크 명령 분류는 `fetch|push|ls-remote`뿐이다(`core/gitops/git_class.go:85`).
- 자격 관리자를 쓰도록 system 설정을 되살리는 것은 push뿐이다(`core/gitops/push.go:39-41`).
- `Open`·`InspectProject`는 이미 있는 실제 디렉터리를 전제한다(`physicalPath`, `core/gitops/repo.go:69-72,100-103`).
- 실패 원인 분류 `gitCause`는 설정·권한·worktree·잠금·object·저장소 아님만 안다. 인증 실패·저장소 없음·접속 실패는 모두 `unknown`이 되어, 사용자가 주소 오타와 인증 실패를 구별할 수 없다(`core/gitops/git_class.go:249-265`).
- DESIGN §13.4는 git 네트워크 사용을 upstream fetch·push로만 적는다(`docs/core/design/13-security.md:53`).

1-6. **없는 경로는 추가할 수 없다.** `InspectProject`는 실제 디렉터리를 요구한다(`core/gitops/repo.go:100-122`).

1-7. **콘솔을 띄운 프로젝트는 목록에 없어도 보이지만, 이름을 저장할 곳이 없다.** 콘솔은 시작 프로젝트를 앞에 붙이고 경로로 중복을 지운다(`cmd/theora/console_projects.go:36-49`). 이 앞붙임은 목록 읽기가 실패해도 snapshot·SSE·쓰기 기본 대상(`Sources[0]`, `resolve("")`: `cmd/theora/console_snapshot.go:72`, `cmd/theora/console_projects.go:93`)이 자기 프로젝트를 잃지 않게 하는 장치이므로 유지한다. 지금 이 저장소처럼 목록에 없는 시작 프로젝트는 항목이 없어 이름을 바꿀 수 없다.

1-8. **제거·이름 변경·갈음의 콘솔 경로와 대화상자가 없다.**
- 쓰기 경로는 `/project/add`뿐이다(`cmd/theora/console_write.go:65-71,190-221`).
- 프로젝트 표는 `project, path, progress, running, pending, detail` 열이고 행 동작이 없다(`cmd/theora/console/table.js:18`, `cmd/theora/console/views.js:622-629`).
- 대화상자는 경로·브랜치 두 칸이다(`cmd/theora/console/console.js:2443-2468`).

1-9. **엔진 실행 여부를 볼 기존 신호는 있다.** 거부 조건은 이것들을 쓴다. 새 신호를 만들지 않는다.
- `consoleEngine`(run state와 부모 pid, `cmd/theora/console_snapshot.go:514-530`)
- `readExecutionEndpoint`(execution.json과 살아 있는 run.lock pid, 실행 요청으로 막 뜬 엔진도 여기서 보인다)
- 그 프로젝트에서 띄운 콘솔의 `ui.pid`(`cmd/theora/ui_lifecycle.go:34-40`)

콘솔만 아는 `c.project`로 거부 조건을 정하면 CLI가 같은 판단을 할 수 없다. 그래서 CLI와 콘솔이 둘 다 읽을 수 있는 이 파일 신호만 쓴다. 콘솔 메모리의 진행 중 실행 요청(`consoleControl.execution`)은 CLI가 볼 수 없으므로 쓰지 않는다.

이 판단은 한 함수 `projectBusy(path) (reason string)`가 맡는다. CLI·콘솔의 제거·갈음 거부와 콘솔 표 행의 비활성 이유가 모두 이 함수의 결과다. 화면이 판단을 따로 만들지 않는다.

1-10. **문서·계약이 지금 배치를 적는다.** DESIGN §10.1·§10.2(`docs/core/design/10-cli.md:11-12,47-57`), §18.8 프로젝트 문단·§18.11 `/project/add` 행(`docs/core/design/18-console.md:179,181,305`), TESTS.md `ProjectAdd`(`docs/core/TESTS.md:247`).

1-11. **추가가 DB를 만들지 않는다.** `projectCreate`는 설정·파일·commit만 만들고 store를 열지 않는다(`cmd/theora/project.go:132-176`). 콘솔은 DB 파일이 없으면 그 출처를 오류로 두고(`cmd/theora/console_projects.go:121-131`), 열기·사건 구독·실행 요청을 모두 거부한다(`console_projects.go:107-109`, `cmd/theora/console_events.go:170-172`, `cmd/theora/console_execution.go:188-209`). 새로 추가한 프로젝트는 엔진을 한 번 CLI로 돌리기 전까지 콘솔에서 쓸 수 없다. DB 생성은 `store.Open`의 몫이다(schema·추가형 migration).

1-12. **원격이 있는 저장소에서 add의 commit이 로컬에만 남는다.** `projectCommit`은 `refs/heads/<branch>`에 CAS로 게시할 뿐 push하지 않는다(`cmd/theora/project.go:239-294`). 원격이 있으면 엔진은 원격 브랜치를 base로 쓰므로(`core/engine/goal_branch.go:16-41`) add의 `.gitignore`·gate commit이 Task base에 없고, 로컬 브랜치는 원격보다 앞서 갈라진다. 빈 원격의 clone은 브랜치 원격 설정은 있지만 원격 추적 ref가 push 전에는 없어(`core/gitops/push.go:33`의 `@{upstream}` 해석 실패), 첫 게시가 있어야 원격을 가진 프로젝트로 돈다.

1-13. **프로젝트 위치가 두 곳에 기록된다.** 설정 파일 안의 `project.path`가 파일 위치에서 구한 루트를 덮는다(`core/config/config.go:169-175`). 검증은 절대 경로인지만 본다(`:289-297`). `dispatch`·`run`·콘솔 실행은 이 값으로 돈다(`cmd/theora/main.go:233-245`). 그래서 `.theora`째 옮긴 폴더는 옛 경로를 가리킨다.

## 2. 목록과 절차

1. **목록 형식.** `{"projects":[{"name","path","added_at"}]}`. 경로는 한 정규화 값을 목록·비교에 같이 쓰고, 설정에는 경로를 두지 않는다(0.1-4). 있는 경로는 검증이 쓰는 `physicalPath`(링크·junction을 푼 실제 경로, `core/gitops/repo.go:223`), 없는 경로는 `filepath.Clean`한 절대 경로다(생성 뒤에는 `physicalPath`로 다시 구해 쓴다). 지금은 목록·설정·검증이 각각 다른 값을 써서(`cmd/theora/project.go:34,298-299`, `cmd/theora/console_projects.go:70-87`) 같은 디렉터리가 다른 항목이 될 수 있다. `physicalPath`는 `core/gitops` 안의 함수이므로 cmd/theora가 쓸 수 있게 내보낸다. 모르는 키는 버린다. `name`이 없는 항목은 목록 형식 오류다(지금 목록 파일이 없으므로 옛 형식을 옮기는 코드는 두지 않는다). `branch` 키는 쓰지 않는다. 병합 브랜치의 정본은 그 프로젝트 설정의 `project.branch`이고, 목록이 사본을 들면 둘이 어긋난다. 콘솔 출처의 `branch`도 각 프로젝트 설정에서 읽는다(지금은 목록 값을 쓴다, `cmd/theora/console_projects.go:45-47,52`).
2. **쓰기 함수 하나.** `projectRegistryUpdate(func(*projectRegistry) error)`가 잠금 → 읽기 → 변경 → temp+rename을 하고, 성공하면 목록 변경 신호(`sendChange(..., ["projects"])`, 지금 add가 보내는 것, `cmd/theora/project.go:172`)를 보낸다. 추가·제거·이름 변경·갈음이 모두 이 함수를 쓰므로 CLI와 콘솔이 같은 신호를 보낸다(새 파일 `cmd/theora/project_registry.go`).
   - 목록 신호는 특정 프로젝트의 것이 아니라 목록 전체의 것이다. 지금 화면 변경 hub는 신호의 경로가 현재 출처에 있을 때만 화면에 전달한다(`cmd/theora/change_hub.go:45-62`). 그래서 제거된 경로나 갈음 전 경로로 보낸 신호가 버려진다. hub는 `projects`를 담은 신호를 경로와 상관없이 전달한다. 출처 목록을 다시 읽고 표를 다시 그리게 한다.
   - 이 잠금은 O_EXCL로 즉시 실패한다(`cmd/theora/project.go:355-358`). 그래서 잠금 안에서는 목록을 읽고 고치고 쓰는 일만 하고, git·파일 생성·네트워크는 잠금 밖에서 한다. 잠금 실패 오류에는 잠금 파일 경로를 적는다. 죽은 프로세스가 남긴 잠금을 사람이 지울 수 있게 하기 위해서다.
   - 잠금 경합·쓰기 실패: 추가는 지금처럼 WARN 뒤 성공이다. 프로젝트 파일은 이미 만들어졌고, 다시 추가하면 같은 절차가 이미 있는 것을 두고 목록만 쓴다(0.1-4). 나머지는 목록을 바꾸는 것이 전부이므로 실패다.
3. **추가 절차** (`projectAddWithGit`를 고쳐 쓴다). 새 프로젝트든 이미 쓰던 프로젝트든 이 순서 하나다. 단계마다 "이미 있으면 두고, 없으면 만든다"이다.
   1. **목록 중복.** 목록에 같은 경로나 이름이 있으면 `이미 추가된 프로젝트`로 exit 1이다. 이 사전 검사는 잠금 밖이므로 6에서 한 번 더 본다.
   2. **검증(로컬만, 쓰기·네트워크 없음).** 검증을 먼저 모두 하고, 통과한 뒤에만 쓴다. 지금의 검증 → 생성 순서(`cmd/theora/project.go:51-62,132-139`)를 지켜, 검증 실패가 사용자 디렉터리에 아무것도 남기지 않게 한다.
      - 경로가 있고 `.git`이 있으면 지금의 검증(§10.2: primary non-bare·toplevel·경로 길이·대상 파일 링크·dirty)과 브랜치 결정(0.1-2)이다. 설정이 이미 있어도 같다.
      - 무엇을 만들지 계획을 세운다: `projectPlan`(쓰기 없는 판정)이 `.gitignore` 줄·gate 파일 존재·표지·설정 존재를 보고 만들 대상 목록을 돌려준다. 지금 `projectFiles`(`cmd/theora/project.go:187-229`)는 판정과 쓰기를 한 함수에서 한다. 이를 계획과 적용으로 나누어, 3의 원격 조건, 3의 쓰기, 콘솔 inspect의 `actions`가 같은 계획을 쓴다.
      - `.git`이 없으면 clone 주소가 있으면 clone, 없으면 `새 저장소`(init)다. 지금의 자동 init(`cmd/theora/project.go:134-139`)과 같은 규칙이고, 대화상자의 선택은 clone 주소의 유무로 전달된다. 없는 경로는 부모가 실제 디렉터리인지와 통합 worktree 경로 길이만 본다.
      - `--clone`과 이미 있는 `.git`이 같이 오거나, 비어 있지 않은 디렉터리에 clone을 요청하면 검증 실패(exit 2)다.
      - 콘솔의 `/api/project/inspect`는 이 단계만 돌린 결과다(§4). 그래서 inspect는 네트워크를 타지 않는다.
   3. **만들기(없는 것만).**
      - 없는 경로를 만든다(`새 저장소`; clone은 git이 만든다).
      - `.git`이 없으면 clone(§3) 또는 `git init -b main`을 한다. 그 뒤 2단계 전체(저장소 검증과 `projectPlan`)를 다시 돌린다. clone은 받아 온 내용(`.gitignore` 줄·gate·표지)에 따라 계획이 달라지기 때문이다. 새로 만든 저장소에서는 검증 통과가 정상이다.
      - **원격 조건(0.1-3).** 계획에 commit할 파일이 있고 원격이 있으면 로컬 head == 원격 추적 head를 본다. 이미 upstream이 있던 저장소는 먼저 엔진이 쓰는 기존 `Fetch`로 받아 온다. remote 설정은 있는데 추적 ref가 아직 없으면(한 번도 받아 오지 않음) `Upstream`이 오류를 내므로(`core/gitops/push.go:33`), remote 설정만으로 원격 있음을 판정하고 받아 온 뒤 추적 ref를 읽는다. 방금 clone한 저장소는 받아 오지 않는다. 다르면 아무것도 쓰지 않고 exit 2다. 이미 있던 저장소는 이때까지 쓴 것이 없다.
      - 계획대로 `.gitignore` 항목·gate 초안을 만들고 commit한다(지금 규칙과 코드 그대로. 계획이 비면 `commit: none`). 원격 조건 덕분에 로컬 head가 곧 원격 head라, commit의 부모와 내용이 원격과 어긋나지 않는다.
   4. **게시.** 원격이 있고(upstream, 또는 clone한 `origin`) 3에서 commit을 만들었으면 다음 순서다.
      - 그 commit을 기존 `PushCommit`(`core/gitops/push.go:44`)으로 원격 브랜치에 non-force push한다. 거부되면(fetch와 push 사이에 원격이 움직임) exit 1이다("원격과 맞춘 뒤 다시 실행").
      - 그다음 로컬 브랜치를 지금의 CAS(`update-ref`, old는 검증 때의 head이고 unborn이면 0)로 그 commit에 맞추고, 대상 파일 index를 맞춘다(지금 코드, `cmd/theora/project.go:279-292`).
      - 이 단계는 설정 파일을 쓰기 전에 한다. 그래서 설정이 생겼다면 게시까지 끝난 것이다.
      - push가 거부되면 디스크에 쓴 대상 파일은 commit되지 않은 변경으로 남는다. 지금 로컬 CAS가 거부될 때와 같은 결과다. 다시 실행하면 dirty 검사가 그것을 알린다. 드문 경합이므로 되돌리기 장치를 따로 두지 않는다.
      - 원격이 없으면 지금처럼 로컬 CAS만 한다.
   5. **설정과 DB.** 설정이 없을 때만 쓴다(경로 없이, 0.1-4). 그다음 `store.Open`으로 DB를 만들거나 열고 닫는다(0.1-4). 실패하면 목록에 쓰지 않고 exit 1이다.
   6. **목록.** `projectRegistryUpdate` 안에서 1의 중복을 다시 본다. 그 사이 다른 추가가 같은 이름·경로를 먼저 썼으면, 파일은 이미 만들어졌으므로 §2.2대로 `목록: WARN 이미 있는 이름`을 남기고 성공한다.
4. **제거·이름 변경·갈음.** 대상은 이름으로 찾고 없으면 exit 2다.
   - 제거·갈음의 거부 조건(0.1-5)은 시작 전에 보고, 목록을 바꾸는 잠금 안에서 한 번 더 본다.
   - 갈음은 새 디렉터리에 추가 절차 2~5(`--clone` 포함)를 잠금 밖에서 밟는다. 설정이 이미 있어도 같은 절차다(0.1-4).
   - 그 뒤 잠금 안에서는 그 이름이 아직 옛 경로를 가리키는지, 새 경로가 다른 항목에 없는지 확인한 뒤 경로만 바꾼다.
   - 절차가 실패하거나 확인이 어긋나면 목록은 바뀌지 않는다. 이미 만든 새 디렉터리의 파일은 사용자의 것으로 남고, 출력이 그 경로를 알린다.
5. **콘솔 시작 프로젝트.** 시작 프로젝트 앞붙임과 경로 중복 제거, `Current: i == 0`은 그대로 둔다(1-7의 이유). 목록에 없는 시작 프로젝트의 이름은 폴더 이름이고, 이름을 바꾸려면 먼저 목록에 올린다. 목록에 있으면 앞붙임 항목도 목록의 이름을 쓴다. 지금 중복 항목에서 `Branch`만 뒤채우는 자리(`cmd/theora/console_projects.go:40-48`)에서 `Name`도 채우고, snapshot의 이름(`cmd/theora/console_snapshot.go:73`)도 그 값을 쓴다. 이 저장소는 착륙 뒤 운영자가 `theora project add I:\project\igor-theora`를 한 번 실행해 올린다. 추가가 이미 쓰던 프로젝트에도 같은 절차로 되므로(0.1-4) 자동 등록 코드는 두지 않는다. 콘솔이 떠 있는 동안에는 0.1-5의 거부(`ui.pid`)로 빠지지 않는다.

## 3. clone

- **소유.** clone은 git 실행 경계이므로 `core/gitops`의 `Clone(ctx, url, path)`가 맡는다. cmd/theora는 이 함수를 부르기만 하고, 그 테스트는 지금처럼 git 대역으로 분기·거부 순서·출력을 본다. 실제 clone은 `core/gitops` 스모크의 기존 계약 `ProjectInitialization`(clone도 프로젝트 초기화다)에 사례로 더한다. cmd/theora 테스트는 실제 Git을 부르지 않는다(§14.1).
- **실행.** `git clone -- <url> <path>`, cwd는 `<path>`의 부모 디렉터리다. 이미 있는 빈 `<path>`도 git이 받는다. 원격 이름은 git 기본(`origin`)이다.
- **실행 경계.** 네트워크 분류의 git 명령(fetch·push·ls-remote·clone)은 모두 같은 실행 환경이다. 저장소 잠금 밖에서, 자격 관리자를 쓰도록 system 설정을 되살리고(`GIT_CONFIG_NOSYSTEM`을 끔), `GIT_TERMINAL_PROMPT=0`이다. 지금은 system 설정 되살리기가 push에만 붙은 특례다(`core/gitops/push.go:39-41`, `pushEnvironment`). 그래서 fetch는 비공개 https 원격에서 자격을 얻지 못한다(`core/gitops/release.go:18-28`, `repo.go:304`). 이 특례를 없애고 `executeCommand`에서 "네트워크 분류면 system 설정을 쓴다"로 바꾼다. `git_class.go`의 네트워크 분류에 `clone`을 더한다. DESIGN §9.1의 "push만 …" 문장(`docs/core/design/09-git.md:14`)을 "네트워크 명령은 …"으로 고친다. 엔진의 fetch도 같은 규칙을 얻는다.
- **시간 상한.** 네트워크 명령은 지금처럼 자체 상한 없이 호출자 context를 따른다(`core/gitops/repo.go:320-329`). CLI는 Ctrl+C로, 콘솔은 대화상자의 [취소]가 요청을 끊으면(진행 중에도 [취소]는 살아 있고 fetch를 abort한다) 요청 context가 끝나 clone이 멈춘다. 지금 대화상자는 진행 중 [취소]를 막는다(`cmd/theora/console/console.js:2450,2457`). 측정 근거 없는 고정 timeout은 두지 않는다.
- **주소.** `https://`·`ssh://`·`git@host:path`·로컬 절대 경로만 받는다. `-`로 시작하면 git 실행 전에 거부한다.
- **오류.** 주소와 git stderr 원문은 오류에 싣지 않는다. 원인 이름만 붙인다. `gitCause`에 git의 고정 진단 문구로 고르는 `auth_failed`(인증 실패)·`repository_not_found`(저장소 없음)·`network_unreachable`(호스트 해석·접속 실패)를 더한다. 같은 분류를 쓰는 push·fetch도 이 이름을 얻는다. 문구는 구현자가 실제 git 출력으로 확인해 상수로 둔다.
- 끝난 뒤: 기본 브랜치를 읽어 0.1-2의 규칙을 적용하고 추가 절차를 잇는다. 빈 원격이면 HEAD가 가리키는 아직 없는 브랜치 이름이 기본 브랜치다(git이 원격의 HEAD 이름을 전한다). 첫 commit을 §2.3-4의 게시가 올리면 원격 추적 ref가 생긴다. 브랜치가 맞지 않거나 이후 절차가 실패하면, 받아 온 디렉터리를 지우지 않고 그 경로를 출력에 적는다. Theora는 사용자 디렉터리를 지우지 않는다(§13.1).
- **게시.** §2.3-4는 새 게시 함수를 만들지 않는다. 엔진 착륙이 쓰는 `PushCommit`(commit id src, non-force)과 지금의 로컬 CAS를 그대로 쓴다. 더하는 것은 만들기 단계 첫머리의 fetch와 head 비교뿐이다. 원인 이름은 clone과 같은 분류다.
- **검증 서명.** `InspectProject(ctx, path, branch)`는 branch를 먼저 받는다(`core/gitops/repo.go:100,118`). 브랜치를 HEAD에서 정하므로(0.1-2), HEAD 브랜치를 함께 돌려주는 서명으로 바꾼다. 이 변경은 브랜치 자동 결정을 하는 `project-registry`가 한다. 유일한 호출자 `inspectProjectGit`과 interface `projectRepository`가 `cmd/theora/command_git.go:10-12,31-32`에 있으므로 그 파일도 함께 바뀐다.
- **위치.** `Clone`은 새 파일 `core/gitops/clone.go`에 둔다. add 절차가 쓰는 git 경계 interface `projectRepository`(`cmd/theora/command_git.go:10-12`)에 clone·원격 추적 head 조회·fetch·게시 메서드를 더해, cmd/theora 테스트의 git 대역(`projectStub`, `cmd/theora/project_add_contract_test.go:22-45`)이 같은 interface로 가로챈다.
- DESIGN §13.4와 §9의 git 네트워크 사용 문장에 "project add·path의 clone, 게시 전 upstream fetch, 첫 commit 게시"를 더한다.

## 4. 콘솔

- **대화상자.** `프로젝트 추가`는 §0.1-9의 모양이다. 경로 상태 한 줄은 `GET /api/project/inspect?path=<절대 경로>`의 응답 `{state, branch?, actions, failures}`로 그린다.
  - 이 응답은 add 절차의 1·2단계(§2.3)를 쓰기 없이 그대로 돌린 결과다. 상태 줄과 실제 [추가]의 판단이 같은 함수에서 나오므로 어긋나지 않는다. HEAD 읽기도 add와 같은 §9 경계(`InspectProject`·`LocalIndex`)를 지난다.
  - `state`: `missing|empty|no_git|git|invalid`. 설정 유무는 상태가 아니라 표시다(`theora: true`이면 "설정 유지"). 상태는 §2.3 절차의 판정 그대로다.
    - `missing`·`empty`·`no_git`: `.git`이 없다. init/clone 선택이 보인다. 설정이 있어도 같다(0.1-4: 없는 것만 만든다).
    - `git`: 검증 통과.
    - `invalid`: 2단계 검증 실패(HEAD가 main·master 아님·detached·링크·toplevel·dirty·경로 길이)일 때만.
  - `actions`: 추가하면 할 일의 짧은 목록이다.
  - 아무것도 쓰지 않는다. `invalid`이면 `failures`에 검증 실패 줄을 싣는다. clone을 고르면 계획은 clone 뒤에 정해지므로 할 일 줄은 "clone 뒤 결정"이다.
  - 로컬 경로의 존재를 알려 주는 읽기이므로 §13.3의 민감 GET 목록에 넣는다(`Sec-Fetch-Site`가 있으면 same-origin·none만, `cmd/theora/console_api.go:154-156`). §18.11 읽기 표에 행을 더한다.
  - 입력이 바뀌면 300ms 뒤 한 번 부르고, 마지막 응답만 반영한다.
- **행 동작.** 프로젝트 표 상세 열에 `⋯` 메뉴를 두고 `이름 수정`·`디렉터리 바꾸기`·`제거`를 넣는다.
  - `이름 수정`은 이름 칸 하나다.
  - `디렉터리 바꾸기`는 추가 대화상자와 같은 경로 칸·상태 줄·init/clone 선택이다.
  - `제거`는 "목록에서만 뺍니다. 폴더와 기록은 남습니다." 확인 한 번이다.
  - 거부 조건에 걸리는 행(엔진·콘솔이 도는 프로젝트)은 `제거`·`디렉터리 바꾸기`를 비활성으로 두고 이유를 title로 보인다. 이유는 `/api/projects` 행의 `busy` 필드이고, `project-registry`의 `projectBusy`가 채운다. `이름 수정`은 늘 된다.
- **쓰기 경로.** CLI 명령과 1:1이며 같은 함수를 부른다. 표는 그 함수가 보내는 목록 변경 신호(§2.2)로 다시 그려진다.
  - `/project/add {name?, path, clone?}`
  - `/project/remove {name}`
  - `/project/rename {name, new_name}`
  - `/project/path {name, path, clone?}`
- **상태 코드.** 검증 실패·이미 있음·거부 조건은 400, 그 밖은 500이다. 성공 응답은 `{output}`이고 알림은 지금 add 요약 방식이다.
- **출처.** 목록 쓰기는 특정 프로젝트의 DB에 쓰지 않는다. 지금 공용 쓰기 경계의 규칙(현재 출처 지정은 지정 없음과 같고, 다른 출처 지정은 403, `cmd/theora/console_project_detail.go:110-131`)을 그대로 받으므로 이 Goal은 경계를 바꾸지 않는다. 브라우저가 늘 현재 출처를 붙여도(`cmd/theora/console/console.js:27,2328-2331`) 목록 쓰기는 그대로 된다. 다른 출처 쓰기를 여는 [console-all-projects](console-all-projects.md)가 그 경계를 바꿀 때 `/project/` 접두의 경로 전체를 출처 받는 대상에서 뺀다(그 Goal §2). 접두 규칙이므로, 이 Goal이 나중에 더하는 `/project/remove|rename|path`도 어느 순서로 착륙하든 그 경계를 고칠 필요가 없다.

## 5. 하지 않는 것

1. 콘솔에서 다른 프로젝트의 엔진·Goal·설정을 조작하는 것. [console-all-projects](console-all-projects.md)가 한다.
2. 옛 디렉터리의 Goal·Task 기록을 새 디렉터리로 옮기는 것. 갈음은 사용자가 말한 대로 "그 디렉터리로 본다"이다.
3. 디렉터리를 Theora가 직접 옮기거나 지우는 것.
4. main·master 밖의 병합 브랜치, 브랜치 선택 UI.
5. 이미 쓰던 local 모드 프로젝트에 나중에 원격을 연결하는 명령(예전 `project-git` 계획). 원격은 clone으로 시작한 프로젝트만 갖는다.
6. 브라우저 폴더 선택 창. 브라우저는 실제 절대 경로를 넘겨주지 않으므로 경로는 입력하고 서버가 상태를 보인다.

## 6. Task

1. **`project-path-location` — 프로젝트 경로를 설정 파일 위치로 정한다** (약 80줄) — §0.1-4 "프로젝트 경로의 정본". 부족한 것: 1-13. 완료 조건 테스트: `TestConfigParsing`.
   - 설정 파일에 `project.path`가 있어도 프로젝트 경로는 파일 위치에서 구한다. 키는 모르는 키처럼 경로별로 버린다.
   - 다른 위치로 복사한 설정 파일을 읽으면 새 위치가 프로젝트 경로다.
   - 설정 저장(writer)은 `project.path`를 쓰지 않는다.

   리뷰 전 필수 검사: `go test ./core/config -count=1`. 전체 검사는 gate가 한다. 읽을 DESIGN 절: §11.1, §11 `project` 키, §3.3. 변경 허용 경로: `core/config/`, `cmd/theora/project.go`, `docs/core/design/11-config.md`, `docs/core/TESTS.md`, `docs/core/design/10-cli.md`. touches: `core/config/config.go`, `cmd/theora/project.go`, `docs/core/design/11-config.md`, `docs/core/design/10-cli.md`. deps: 없음.

   brief — 왜: 프로젝트 위치가 설정 파일의 위치와 파일 안의 `project.path` 두 곳에 있어, 폴더를 옮기거나 갈음하면 엔진이 옛 경로에서 돈다. 무엇을: 위치 하나만 정본으로 둔다. 어떻게: `Parse`가 이미 하는 "생략하면 위치에서 구한다"를 언제나로 바꾸고, 그 키를 모르는 키 규칙(§11.1)으로 버린다. 이 저장소 설정의 `project.path`는 같은 위치라 동작이 바뀌지 않는다. 다음 설정 저장 때 키가 빠진다.

2. **`project-registry` — 프로젝트를 이름으로 목록에 올리고 고친다** (약 290줄) — §0.1-1·2·4~8, §2, §4 "출처". 부족한 것: 1-1, 1-2, 1-3, 1-4, 1-6(새 저장소의 없는 경로), 1-7, 1-9, 1-11, 1-10(§10, §18.11 `/project/add` 행). add의 입력 계약(이름 추가·브랜치 제거)은 이 Task가 CLI·`/project/add`·대화상자 칸까지 한 번에 바꾼다. 둘로 나누면 그 사이 main에서 콘솔이 없어진 `branch`를 보내기 때문이다. 대화상자는 칸만 `이름`·`경로`로 바꾸고, 상태 줄·init/clone 선택·행 동작은 `project-console-manage`다. 완료 조건 테스트: `TestProjectAdd`에 사례를 더한다.
   - 이름 기본값·중복 이름/경로 거부.
   - 브랜치 자동 결정: HEAD main·master 통과, 다른 브랜치 exit 2, init은 main.
   - 없는 경로의 새 저장소.
   - remove·rename·path 성공 뒤 목록 내용.
   - 거부 조건(엔진 관측·실행 요청·살아 있는 `ui.pid` 각각)에서 remove·path가 목록을 바꾸지 않고, rename은 된다.
   - 이미 Theora 설정·git·대상 파일이 있는 디렉터리의 추가는 파일·commit 없이 목록에 오른다. 설정은 있는데 `.git`이 없으면 clone 주소가 없으므로 init 뒤 오른다(설정은 그대로).
   - 추가·갈음 뒤 그 프로젝트에 DB가 있고, DB를 만들지 못하면 목록이 바뀌지 않는다.
   - 검증 실패가 없는 경로를 만들지 않는다.
   - 쓰기 없는 계획 `projectPlan`과 적용이 나뉘어, 계획을 두 번 세워도 파일이 바뀌지 않는다.
   - 콘솔 출처의 `branch`가 각 프로젝트 설정 값이다.
   - `/project/add`는 `{name?, path}`를 받고 `branch` 키는 400이다. 현재 출처를 붙인 요청(브라우저의 지금 동작)도 성공한다.
   - `/api/projects` 행의 `busy`가 `projectBusy`와 같은 이유를 싣는다.
   - 제거된 경로로 보낸 목록 변경 신호도 콘솔 표를 다시 그리게 한다(hub가 경로와 무관하게 전달).
   - `console_toolbar_test.mjs`: 대화상자가 `이름`·`경로`를 보낸다.
   - 갈음 대상에 설정이 없으면 init 절차 뒤 경로 갱신, 절차가 실패하면 목록 불변.
   - 새 명령의 잘못된 인자 수·모르는 플래그는 exit 2다.

   리뷰 전 필수 검사: `go test ./cmd/theora -run '^(TestProjectAdd|TestConsoleNavigation)$' -count=1`. 전체 검사는 gate가 한다. 읽을 DESIGN 절: §10.1·§10.2, §11 `project` 키, §5(store 열기), §13.1, §14.1(테스트가 실제 홈·Git을 부르지 않는 규칙), §18.11 쓰기 표, §3.3. 변경 허용 경로: `cmd/theora/project.go`, `cmd/theora/project_registry.go`, `cmd/theora/main.go`, `cmd/theora/console_projects.go`, `cmd/theora/console_project_data.go`, `cmd/theora/console_snapshot.go`, `cmd/theora/console_write.go`, `cmd/theora/console/console.js`, `core/gitops/repo.go`, `cmd/theora/project_add_contract_test.go`, `cmd/theora/console_toolbar_test.mjs`, `cmd/theora/console_project_route_test.mjs`, `docs/core/design/10-cli.md`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`, `README.md`, `cmd/theora/change_hub.go`, `cmd/theora/command_git.go`. touches: `cmd/theora/project.go`, `cmd/theora/project_registry.go`, `cmd/theora/main.go`, `cmd/theora/console_projects.go`, `cmd/theora/console_project_data.go`, `cmd/theora/console_snapshot.go`, `cmd/theora/console_write.go`, `cmd/theora/console/console.js`, `core/gitops/repo.go`, `README.md`, `docs/core/design/10-cli.md`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`, `cmd/theora/change_hub.go`, `cmd/theora/command_git.go`. deps: `project-path-location`.

   brief — 왜: 목록에 이름이 없고 더하기만 해서 제거·수정이 불가능하며, 브랜치 입력과 "설정이 있으면 실패" 때문에 이미 쓰는 프로젝트를 올릴 수 없다. 무엇을: 이름 있는 목록과 한 잠금 아래의 추가·제거·이름 변경·갈음, 자동 브랜치. 어떻게: 기존 `projectAddWithGit` 검증·파일·commit 절차와 `projects.json.lock`을 그대로 쓰고, 쓰기를 `projectRegistryUpdate` 하나로 모은다. 새 프로젝트와 이미 쓰던 프로젝트를 한 절차("있으면 두고 없으면 만든다")로 다루고, 거부 조건은 CLI·콘솔이 같이 읽는 파일 신호로 정하며, 등록 끝에 store를 열어 등록 상태를 완성한다.

3. **`project-clone` — 저장소 주소에서 프로젝트를 가져온다** (약 220줄) — §0.1-2·3, §2.3-5, §3. 부족한 것: 1-5, 1-12. 완료 조건 테스트:
   - `TestProjectAdd`(git 대역): 없는 경로·빈 디렉터리로 `Clone`을 부르고, 받아 온 기본 브랜치가 설정의 `project.branch`가 된다. 기본 브랜치가 `trunk`이면 exit 2, 받아 온 디렉터리 유지, 목록 불변이다. 비어 있지 않은 디렉터리·이미 `.git`·`-`로 시작하는 주소는 `Clone`을 부르기 전에 거부한다. `project path --clone`도 같은 절차다. 실패 출력에 주소·stderr 원문이 없고 원인 이름만 있다.
   - `TestProjectAdd`(git 대역):
     - 이미 upstream이 있던 저장소에서 쓸 파일이 있으면 `Fetch` 뒤 로컬 head와 원격 추적 head를 비교한다. 다르면(로컬이 앞섬·뒤처짐·갈라짐) 아무것도 쓰지 않고 exit 2다.
     - 방금 clone한 저장소는 `Fetch`를 부르지 않는다. 빈 원격 clone(로컬 unborn, 원격 추적 없음)은 같음으로 보고 진행한다.
     - 같으면 commit → `PushCommit` → 로컬 CAS → 설정 순서이고, push된 commit의 부모가 그 head다.
     - push가 거부되면 exit 1이고 설정·목록이 없다.
     - 빈 원격(로컬 unborn, 원격 추적 없음)이면 게시가 원격 브랜치를 만든다. upstream 설정 호출은 없다.
     - 쓸 파일이 없으면 로컬이 원격보다 뒤처져 있어도 fetch·비교·push 없이 목록에 오른다.
     - 원격이 없으면 push를 부르지 않는다.
   - `TestProjectInitialization`(`core/gitops/smoke_test.go`, 실제 Git): 테스트 `t.TempDir()`의 bare 저장소를 로컬 절대 경로 주소로 쓴다.
     - commit이 있는 bare 저장소를 `Clone`하면 기본 브랜치와 upstream이 있다.
     - 빈 bare 저장소를 `Clone`하고 첫 commit을 게시하면 원격 브랜치와 upstream이 생긴다.
     - 없는 저장소 주소는 `repository_not_found`다.
   - `TestGitSafety`(`core/gitops`): 네트워크 분류 명령(fetch·push·clone)은 system 설정을 쓰는 환경이고, 로컬 명령은 지금처럼 쓰지 않는다.

   리뷰 전 필수 검사: `go test ./cmd/theora -run '^TestProjectAdd$' -count=1`. `core/gitops`의 `TestProjectInitialization`은 gate의 affected 검사가 돌린다(이 설계 세션 환경에서는 `core/gitops` 임시 디렉터리가 ELOOP로 실패해 등록 전 확인을 못 하므로 필수에 넣지 않는다). 전체 검사는 gate가 한다. 읽을 DESIGN 절: §9(git 실행 경계·네트워크 명령·원인 이름), §13.1·§13.4, §10.2, §14.1. 변경 허용 경로: `cmd/theora/project.go`, `cmd/theora/project_registry.go`, `cmd/theora/main.go`, `cmd/theora/command_git.go`, `core/gitops/`, `cmd/theora/project_add_contract_test.go`, `docs/core/design/09-git.md`, `docs/core/design/13-security.md`, `docs/core/design/10-cli.md`, `docs/core/TESTS.md`. touches: `cmd/theora/project.go`, `cmd/theora/main.go`, `cmd/theora/command_git.go`, `core/gitops/clone.go`, `core/gitops/git_class.go`, `docs/core/design/09-git.md`, `docs/core/design/13-security.md`, `docs/core/TESTS.md`, `core/gitops/repo.go`, `core/gitops/push.go`. deps: `project-registry`.

   brief — 왜: git이 없는 경로에서 사용자가 원격 저장소로 시작할 길이 없고, 원격이 있는 저장소에서는 add의 commit이 로컬에만 남아 원격과 갈라진다. 무엇을: 주소를 받아 clone하고 추가 절차를 잇고, 원격이 있으면 add의 commit을 게시한다. 어떻게: clone을 `core/gitops`의 `Clone`으로 두어 git 실행 경계가 소유하게 하고, push의 네트워크 실행 규칙(잠금 밖·자격 관리자·prompt 끔)을 그대로 쓴다. 게시는 "commit을 만들 때는 로컬이 원격과 같아야 한다" 한 규칙으로 지금의 파일·commit·CAS 코드를 그대로 쓰고, 엔진 착륙과 같은 `PushCommit`으로 올린다. 사용자 commit이 섞일 수 없다. 원인 이름 분류에 인증·저장소 없음·접속 실패를 더해, 원문 없이도 사용자가 이유를 안다.

4. **`project-console-manage` — 콘솔에서 프로젝트를 추가·제거·수정한다** (약 280줄) — §0.1-8·9, §4. 부족한 것: 1-8, 1-10(§18). 완료 조건 테스트:
   - `TestProjectAdd` 콘솔 사례: `/project/add {clone}`·`/project/remove`·`/project/rename`·`/project/path`가 CLI와 같은 함수를 부르고(대역), 400 사례(검증 실패 줄 포함·모르는 키·상대 경로)와 거부 조건을 낸다. `/api/project/inspect`는 add 검증 단계와 같은 판단(같은 입력에서 [추가]가 실패하면 `failures`가 같은 줄, `actions`는 add의 `projectPlan`과 같음)을 주고, 아무 파일도 쓰지 않으며 `Fetch`를 부르지 않는다.
   - `TestHTTPBoundary`: 새 쓰기 경로의 외부 Origin 거부, `/api/project/inspect`의 `Sec-Fetch-Site: cross-site` 403.
   - `TestConsoleNavigation`(`console_toolbar_test.mjs`):
     - 대화상자의 이름 자동 채움(사람이 고친 뒤 덮지 않음).
     - 상태 줄과 git 없음일 때만 init/clone 선택.
     - clone 선택 시 주소 필수.
     - 실패 때 입력 유지.
     - 행 메뉴의 세 동작과 비활성 이유.
     - 제거 확인.
     - 진행 중 [취소]가 요청을 abort하고 대화상자를 닫는다.
     - 설정은 있고 `.git`이 없는 경로가 `no_git`(init/clone 선택)으로 보인다.

   리뷰 전 필수 검사: `go test ./cmd/theora -run '^(TestProjectAdd|TestHTTPBoundary|TestConsoleNavigation)$' -count=1`. 전체 검사는 gate가 한다. 읽을 DESIGN 절: §18.2, §18.4 만들기·대화상자, §18.8 프로젝트 문단, §18.11 읽기·쓰기 표, §13.3 민감 GET, UI 디자인 표준의 대화상자·메뉴 절, §3.3. 변경 허용 경로: `cmd/theora/console_write.go`, `cmd/theora/console_api.go`, `cmd/theora/project.go`, `cmd/theora/project_registry.go`, `docs/core/design/13-security.md`, `cmd/theora/console/console.js`, `cmd/theora/console/views.js`, `cmd/theora/console/table.js`, `cmd/theora/console/console.css`, `cmd/theora/project_add_contract_test.go`, `cmd/theora/console_write_contract_test.go`, `cmd/theora/console_toolbar_test.mjs`, `cmd/theora/console_project_route_test.mjs`, `cmd/theora/contracts_test.go`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`. touches: `cmd/theora/console_write.go`, `cmd/theora/console_api.go`, `cmd/theora/console/console.js`, `cmd/theora/console/views.js`, `docs/core/design/18-console.md`, `docs/core/design/13-security.md`. deps: `project-registry`, `project-clone`.

   brief — 왜: 지금 대화상자는 CLI 인자를 옮긴 두 칸이라 무슨 일이 일어날지 모르고, 제거·수정 경로가 없다. 무엇을: 이름·경로·상태 줄·init/clone 선택과 행 동작. 어떻게: `project-registry`·`project-clone`의 함수를 CLI와 1:1로 부르는 쓰기 경로를 둔다. inspect는 add 검증을 쓰기 없이 돌린 결과이고, 행 비활성 이유는 `project-registry`의 `busy` 필드다. 판단을 화면에서 다시 만들지 않으며, 기존 대화상자 틀·알림 방식을 쓴다.
