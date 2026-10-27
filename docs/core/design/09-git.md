## 9. Git 규칙 (`core/gitops`)

### 9.1 저장소와 실행 경계

Git·gh 실행의 경로 탐색은 이름을 받는 `gitops.Executable`이 소유하며 인자를 생략하면 Git을 찾는다. 프로세스 PATH에서 먼저 찾고 없으면 `RefreshPath` 뒤 다시 찾는다. `RefreshPath`는 Windows 레지스트리의 `HKLM\SYSTEM\CurrentControlSet\Control\Session Manager\Environment`와 `HKCU\Environment`의 Path를 환경 변수 확장 후 읽어, 자기 PATH에 없는 폴더만 뒤에 더한다. 기존 경로의 우선순위는 유지하며 실행 중 설치된 도구를 이후 자식도 찾게 한다. 실행 중인 UI·엔진도 다음 호출에서 설치를 감지하며 호스트는 참가 실패 프로젝트를 다음 갱신에 다시 시도한다. 탐색 실패 오류는 이름별 설치 안내를 담는다. Git은 현재 언어의 `winget install --id Git.Git -e --source winget`·`https://git-scm.com/download/win`, gh는 `winget install --id GitHub.cli -e --source winget` 뒤 `gh auth login`을 안내한다. Windows 밖은 PATH 탐색만 한다. `Open`은 찾은 Git의 `git --version`으로 2.36 이상인지 검사한다. `worktree list --porcelain -z`로 경로를 NUL 구분해 읽기 위한 최소 버전이다. PATH 결과가 `<root>/cmd/git.exe`이고 `<root>/mingw64/bin/git.exe`가 있으면 후자를 직접 실행해 래퍼 프로세스를 줄인다. 다른 설치 형태는 PATH 결과를 쓴다. 검증한 실행 경로는 Repo 사본도 공유한다.

프로젝트 경로는 물리 경로 기준 저장소 toplevel과 같아야 하고, `.git`은 디렉터리여야 하며 bare·linked worktree를 프로젝트 루트로 쓰지 않는다. `project.branch`가 존재해야 한다. worktree 경로가 200자를 넘으면 거부한다. upstream은 선택이고 프로젝트 참가 때 정한 upstream은 재참가 뒤 다시 읽는다.

engine은 소비자 정의 `Git` interface의 `Deps.Git`만 쓴다. 실제 어댑터는 `RepoGit{*gitops.Repo}`이며 `Bind(ctx,branch)`가 `WithBranch` 사본을 감싼다. `e.repo`는 Bind만 호출해 별도 저장소를 열거나 구체 타입 단언으로 우회하지 않는다. `WithBranch`는 경로·실행 파일·`refs`를 공유하고 branch만 바꾸며 이름과 head만 검사한다. 원본 branch는 바뀌지 않는다. `refNames`는 `check-ref-format refs/heads/<branch>`를 통과한 이름만 기억해 중복 프로세스를 줄이고 실패한 이름은 다시 검사한다.

모든 gitops Git 실행은 한 진입점에서 다음 보호 설정을 붙인다.

- `git -C <dir> -c core.hooksPath=<빈 임시 디렉터리> -c commit.gpgsign=false -c advice.detachedHead=false -c gc.auto=0 -c maintenance.auto=false -c core.fsmonitor=false ...`.
- 부모의 `GIT_*` 환경변수는 대소문자와 관계없이 제거하고 `GIT_TERMINAL_PROMPT=0`·`GIT_CONFIG_NOSYSTEM=1`과 호출에 필요한 `GIT_INDEX_FILE` 등을 설정한다. 상속된 저장소·index·config 지정이 작업 대상과 보호 설정을 바꾸지 못하게 한다. 네트워크 명령(fetch·push·ls-remote·clone)은 사용자 인증 설정을 읽도록 `GIT_CONFIG_NOSYSTEM=0`으로 덮는다. `GitHubRepo`의 `remote get-url` 두 조회도 같은 값을 명시해 system gitconfig의 URL 재작성을 실제 네트워크 명령과 똑같이 적용한다. 그 외 로컬 명령은 system 설정을 숨긴다. Git for Windows는 자격 관리자를 system gitconfig에 두므로 네트워크 명령은 이 설정이 필요하다.
- hooks·서명·fsmonitor·자동 정리가 실행 중 별도 프로그램이나 메타데이터 writer를 만들지 않게 한다. 자동 정리가 꺼져 있으므로 운영자는 엔진을 멈춘 동안 `git gc`로 객체를 정리한다.
- Git stderr는 원인 분류 직후 버리고 오류·로그에 원문을 넣지 않는다. filter 명령 등에 비밀이 포함될 수 있기 때문이다. 원인 이름은 `config_unreadable`·`permission_denied`·`worktree_incomplete`·`lock_held`·`object_missing`·`not_repository`·`unknown`이며 deadline·WaitDelay 초과는 `timeout`이다. 네트워크 명령은 여기에 `auth_failed`(인증 실패)·`repository_not_found`(저장소 없음)·`network_unreachable`(호스트 해석·접속 실패)를 더하며, 원인은 Git의 고정 진단 문구로만 고른다. 그래서 주소 오타와 인증 실패를 원문 없이 구별한다.

`Clone(ctx, address, target)`은 `git clone -- <address> <target>`을 대상의 부모 디렉터리에서 실행한다. Git이 대상을 직접 만들므로 없거나 빈 디렉터리에만 받으며, 원격 이름은 Git 기본값(`origin`)이다. 주소가 옵션·force 표식으로 시작하면 Git을 실행하기 전에 거부하고, 오류에는 주소와 stderr 원문을 싣지 않고 위의 원인 이름만 붙인다. `CloneBoundary(target)`는 같은 규칙의 실행 경계(대상의 부모 디렉터리)를 돌려주므로, 아직 저장소가 없는 대상을 검증하지 않고 clone을 실행할 수 있다.

`Remote(branch)`는 추적 ref가 아직 없어도 `branch.<b>.remote` 설정으로 원격 유무를 알려주고, `TrackingHead(remote, branch)`는 `refs/remotes/<remote>/<branch>`를 읽어 없으면 빈 값을 돌려준다. 둘 다 `Upstream`의 `@{upstream}` 해석에 기대지 않으므로, clone한 빈 원격을 "원격 있음·추적 ref 없음"으로 판별한다. `Fetch(ctx, remote, branch)`는 branch가 있으면 검증한 그 브랜치를 받고, 비어 있으면 `git fetch -- <remote>`로 원격의 설정된 refspec을 쓴다. 프로젝트 추가·갈음은 기존 clone의 빈 원격도 받아 온 뒤 로컬 unborn·추적 ref 없음이 같음을 판단해야 하므로, 아직 없는 브랜치를 명시해 fetch 실패를 일으키지 않는다.

구현: [Repo](../../../core/gitops/repo.go), [clone](../../../core/gitops/clone.go), [명령 실행](../../../core/gitops/command.go), [Git 어댑터](../../../core/engine/repo.go), [원격·추적 ref·push](../../../core/gitops/push.go).

### 9.2 저장소 공유 잠금

같은 Repo와 모든 WithBranch 사본은 `refs.lock` 하나를 공유한다. 로컬 Git은 읽기끼리 함께, 쓰기는 혼자 실행한다. 잠금 대기는 context 취소로 끊을 수 있고 쓰기 대기자가 있으면 새 읽기는 기다려 쓰기 굶주림을 막는다. 공유 config·refs·worktree 등록이 교체되는 중간 상태를 다른 로컬 명령이 읽지 않도록 하는 프로세스 안의 잠금이다. 다른 프로세스·agent가 따로 실행한 Git까지 잠그지는 않는다.

| 분류 | 하위 명령·인자 |
| --- | --- |
| 읽기 | `rev-parse`, `show`, `log`, `cat-file`, `ls-tree`, `for-each-ref`, `merge-base`, `rev-list`, `check-ref-format`, `--version` |
| 인자로 구분 | `diff --cached/--staged` 또는 두 revision 비교는 읽기, worktree 비교·`--no-index`·분류하지 못하는 옵션은 쓰기. `ls-files`는 index 조회 허용 옵션만 읽기이며 `-m`·`-o`·`-d` 등 worktree 비교는 쓰기. `config --get/--get-all/--list/--get-regexp`와 허용 조회 옵션은 읽기, 나머지는 쓰기 |
| 쓰기 | `worktree`, `branch`, `update-ref`, `commit`, `merge`, `reset`, `checkout`, `read-tree`, `add`, `tag`, `notes`, `stash`, `clean`, `apply`, `am`, `cherry-pick`, `revert`, `rm`, `mv`, `restore`, `switch`, `prune`, `gc`, `pack-refs`, `repack`, `maintenance`, `status`와 표 밖 명령 |
| 네트워크 | `fetch`, `push`, `ls-remote`, `clone`은 로컬 잠금 밖 |

worktree를 읽는 명령은 clean·process filter를 실행할 수 있으므로 filter 유무를 추측하지 않고 쓰기로 분류한다. `--textconv`·`--ext-diff`·`--filters` 요청도 쓰기다. 읽기로 분류된 diff·show·log에는 `--no-textconv --no-ext-diff`, 구분자가 없는 읽기 diff에는 `--`를 붙여 파일 이름을 revision으로 오인해 worktree filter를 돌리지 않게 한다. 읽기 환경은 `GIT_OPTIONAL_LOCKS=0`이다.

로컬 실행은 잠금 대기를 포함해 호출 context보다 길지 않은 2분 timeout, 프로세스는 `WaitDelay=5s`다. timeout은 오류로 돌려주며 gitops가 재시도로 덮지 않는다. 한 호출은 잠금 안에서 Git 프로세스 하나만 실행하며 잠금 승격·중첩 호출은 없다. 여러 명령의 원자적 흐름은 engine의 merge mutex 같은 상위 잠금이 맡는다. `Local`도 같은 분류·출력 상한을 쓰고 네트워크 하위 명령은 거부한다.

네트워크 대기로 로컬 조회 전체를 막지 않도록 fetch·push·ls-remote·clone은 잠금을 잡지 않는다. 대신 `-c fetch.writeCommitGraph=false -c fetch.bundleURI= -c fetch.recurseSubmodules=false`를 더해 공유 메타데이터 쓰기를 줄인다. fetch는 prune 없이, push는 upstream 설정 쓰기 없이 실행한다. remote-tracking ref·FETCH_HEAD 쓰기는 잠금 밖에 남는다. 네트워크 호출에는 로컬 2분 상한 대신 호출자의 context가 적용되므로 CLI는 Ctrl+C로, 콘솔은 대화상자의 [취소]로 clone·fetch를 끊는다.

구현: [clone·실행 환경](../../../core/gitops/clone.go), [명령 분류·잠금·보호 인자](../../../core/gitops/git_class.go), [실행 진입점](../../../core/gitops/repo.go), [원격·추적 ref·게시](../../../core/gitops/push.go).

### 9.3 소유 worktree와 후보

Task branch는 `theora/<goal>/<task>/a<n>`, 경로는 `.theora/worktrees/` 아래다. 생성은 `git worktree add -b <branch> <path> <base_commit>`이다. 생성 전에 `<path>.owner`를 배타 생성하고 branch명(detached면 빈 문자열)을 기록한다. Git 생성 실패에도 기록을 남겨 다음 정리가 소유권을 판단할 수 있게 한다. 등록된 worktree 안에서 명령을 실행하기 전 소유 검사(`ownedTree`)는 `rev-parse --show-toplevel`이 가리키는 실제 checkout과 요청 경로도 같은지 확인한다. 등록·owner가 남아 있어도 `.git` 연결이 없어 상위 사용자 저장소로 탐색되면 거부한다. 삭제는 기록·Git 등록이 일치하거나 등록·경로가 없음을 확인한 뒤 worktree와 소유 branch를 제거하고 마지막에 owner를 지운다. `git worktree remove --force <path>`는 Theora 소유 worktree 제거에만, `git branch -D`는 소유 `theora/` branch에만 쓴다. force push·`reset --hard`·`clean`으로 사용자 변경을 지우지 않는다.

엔진 소유 detached `build` worktree는 빌드 때 `CheckoutDetached`로 판정 head에 맞춘다. `.theora/worktrees` 바로 아래 경로, 빈 `.owner`와 detached 등록의 일치, 전체 commit id를 검증한 뒤 `checkout --force --detach <head>`와 `clean -ffdx`를 실행한다. 사용자 변경이 들어갈 자리가 아니므로 추적 파일 수정과 untracked·무시 파일을 모두 지우며 폴더 자체는 지우지 않는다. 두 명령은 §9.2의 쓰기이며 맞추기는 원자적이지 않다.

슬롯 밖 역할·빌드의 detached worktree 허용 이름은 `maestro`·`build`·`release`(Goal review 경로)·`designer`·`designer-<chat>`·`retro`·`check`(착륙 확인 경로)·`grade`(심판 실행 경로)·`wiki`(사서 쓰기 경로)다. chat은 1 이상 10진수이고 앞 0이 없다. integration도 전용 detached worktree이며 등록·owner 확인을 거친다. 회귀 검사 전용 detached worktree는 `.theora/tmp/run-<gate run>-gate-base`만 허용하며 run은 1 이상 10진수이고 앞 0이 없다. `AddWorktree`·`RemoveWorktree`가 같은 소유 표식·등록·실제 경로 검사를 사용하므로 시작 정리도 이 API로 지정 경로만 지운다. 다른 등록까지 지우는 `git worktree prune`은 사용하지 않는다.

capture는 `git add -A` 뒤 `Theora Implementer <theora@local>` 신원으로 `commit -q -F -`를 실행한다. 메시지는 submit.summary의 첫 줄(72 rune 초과면 71 rune + `…`)과 빈 줄 뒤 `Task: <goal>/<task>`, `Attempt: <n>`, `Round: <r>`다. fix round는 amend하지 않고 같은 branch에 새 commit을 쌓으며 마지막 commit이 candidate다.

engine은 stage 뒤 삭제되지 않은 경로의 staged blob에서 세 줄 짝의 충돌 표식을 확인한다. symlink는 링크 문자열만 읽고 gitlink는 제외한다. 표식이 남으면 commit하지 않고 conflict_unresolved round로 간다(§4). status가 비고 MERGE_HEAD도 없으면 empty_candidate다. pending merge면 tree가 직전 candidate와 같아도 부모 둘인 commit을 만든다.

`SubmitTree(ctx,worktree,base)`는 소유 Task worktree와 base 형식을 검사하고 Git이 알려 준 실제 index의 사본을 `.theora/` 아래 호출별 임시 index로 만든다. index가 없으면 빈 상태에서 시작하고 다른 읽기 오류는 거부한다. 임시 index에서 `add -A` → `write-tree` 후 `ChangedFiles(base,tree)`의 `--no-renames -z` 결과를 정렬·중복 제거한다. 실제 index·HEAD·branch·작업 파일·MERGE_HEAD는 바꾸지 않고 commit·ref도 만들지 않는다. 이미 stage된 무시 파일까지 capture와 같게 포함하려고 HEAD가 아닌 실제 index에서 시작한다. 정상·오류·취소 모두 임시 파일을 정리하고 정리 오류도 반환한다. snapshot부터 capture까지 같은 worktree의 writer는 엔진 흐름 하나이며 최종 리뷰는 실제 candidate를 다시 대조한다(범위 판정은 §3.5).

`RevertCommit(ctx,from,to,message)`는 착륙 범위 H=from·N=to의 역방향 commit R을 ref 없이 만든다. 호출별 임시 index에 H를 읽고 `theora.budget.json`·`docs/design/` 아래 항목을 모두 지운 뒤 N의 같은 항목으로 채워 `write-tree`·`commit-tree -p N`을 실행한다. 보호 경로는 N에서 삭제된 항목도 그대로 삭제된 상태로 두므로 코드 상한을 낮추거나 설계 기록을 되돌리지 않는다. 임시 index는 `.theora/` 아래에 만들고 정상·오류·취소에서 정리하며 정리 오류도 반환한다. 사용자 index·worktree·HEAD·ref는 바꾸지 않는다. 부모 N과 역방향 tree를 가진 commit이므로 생성 시 충돌이 없고, 그 뒤 main 변경과의 충돌은 기존 Task 병합 경로에서 처리한다 (§4.3).

`BaseCheckCommit(ctx,candidate,base,files)`는 후보 tree의 지정 production 파일만 attempt base의 blob으로 바꾼 commit을 ref 없이 만든다. `RevertCommit`과 같은 `.theora/` 아래 호출별 임시 index 경계에서 후보를 `read-tree`한 뒤 지정 경로를 index에서 지우고 base의 blob·mode를 채운다. base에 없던 파일은 삭제하고 후보에서 삭제된 파일도 base에 있으면 되살린다. 경로는 literal로 처리하고 디렉터리는 거부한다. 나머지 후보 파일(회귀 테스트 포함)은 그대로 유지하며 `write-tree`·`commit-tree -p candidate`로 끝낸다. 실제 index·worktree·HEAD·ref는 바꾸지 않고 정상·오류·취소에서 임시 index를 정리하며 정리 오류도 반환한다. 엔진은 이 commit을 위 임시 detached worktree에 꺼내 검사하므로 중단돼도 후보 파일을 복구할 필요가 없다 (§6).

salvage는 별도 임시 index에 `read-tree HEAD` → `add -A` → `diff --cached --binary <base>`를 실행해 patch 파일을 쓴다. 실제 index는 건드리지 않고 임시 파일은 정리한다. 파일 위치·run result 참조는 §5 참고.

소유 Task worktree에서 이어 가기·충돌 처리에 쓰는 Git API는 `FastForwardTask`, `MergeHead`, `ConflictFiles`, `PendingMerge`, `AbortMerge`, `UpstreamLog`, `StageFiles`, `CommitParents` 등이다. `merge --ff-only <M>`으로 병합 tree로 옮기고 reset하지 않는다. carry commit은 capture와 같은 신원, 메시지 `theora carry <goal>/<task> a<n>`이다. head 동기화는 깨끗한 worktree에서 `merge --no-ff --no-edit <head>`를 하며 충돌 round는 표식과 MERGE_HEAD를 남긴다. abort 뒤의 표식 변경 파일 정리는 `--literal-pathspecs restore --source=HEAD --staged --worktree -- <path>`로 경로를 한정한다. staged 내용은 `ls-files --stage -z`·`cat-file`로 읽고 upstream log는 50줄까지다.

Task당 worktree 하나를 round 사이에 유지한다. done 전이 뒤, 이어받지 않기로 판정했을 때, 또는 사람의 명시적 정리 때 제거한다. goal close·reset은 Task worktree를 지우지 않는다. attempt 번호 이동은 branch rename → worktree move(force 없이) → owner 교체 순서이며, 중단되면 다음 prepare가 기록과 등록을 대조해 남은 이동을 완결하거나 소유가 확인된 것만 정리한다. 이어받기 조건·round 전이는 §4 참고.

구현: [worktree](../../../core/gitops/worktree.go), [capture·salvage](../../../core/gitops/changes.go), [제출 tree](../../../core/gitops/submit_tree.go), [Task fast-forward](../../../core/gitops/task_forward.go), [병합 API](../../../core/gitops/merge_head.go), [detached 이름](../../../core/gitops/maestro.go).

### 9.4 통합 ref와 게시 형식

Task 통합 대상은 `project.branch` upstream의 remote-tracking head이며 upstream이 없으면 엔진 소유 `refs/theora/<branch>`다. `goalHead`는 저장된 tracking/ref만 읽고 fetch하지 않는다. fetch는 merge 각 시도와 설계 발행 앞, 설계가 있는 Goal의 실제 Task admission·Goal review 시작 앞에서 하며 엔진 push 성공은 remote-tracking ref도 움직인다. 로컬 모드의 따라잡기는 사용자 branch가 엔진 ref의 자손일 때 CAS로 하고, 갈라지면 상태·WARN을 알리면서 엔진 ref에서 진행한다. 병합·gate·검증 note·게시·결과 저장·done의 순서와 재진입은 §4.3-6 참고.

엔진 밖의 표시·시작 검사는 `IntegrationHead(ctx)`로 같은 선택 규칙의 통합 head를 읽는다. upstream을 조회마다 다시 읽으며 fetch하지 않는다. upstream이 없고 엔진 ref도 아직 없으면 엔진 초기화의 `resetMain`과 같은 로컬 브랜치 head를 돌려준다. upstream·ref 조회 오류는 ref 없음으로 다루지 않고 반환한다. 엔진 안의 `goalHead`는 참가 때 정한 upstream을 재참가까지 유지한다 (§9.1).

엔진의 원격 게시는 `PushCommit(remote,commit,branch)`다. remote는 비지 않아야 하고 commit은 40자 hex, branch는 check-ref-format을 통과하고 옵션·force 표식으로 시작하지 않아야 한다. 명령은 `git push -- <remote> <commit>:refs/heads/<branch>`이며 force하지 않는다. 로컬 게시 `CasRef`는 `refs/theora/*`만 대상으로 하고 항상 `update-ref --no-deref <ref> <commit> <expected_old>`를 쓴다(생성은 old를 0으로 채운다). `RefHead`는 commit으로 읽고 ref가 없으면 빈 값, symbolic ref면 지우고 다시 시작하라는 오류다. 사용자 branch의 update-ref CAS는 하지 않는다.

비교 결과는 전용 `CompareRef`로 `refs/theora-compare/<goal>/<task>`에 쓰고 읽는다. Goal·Task id는 각각 ref 이름 검사(`check-ref-format`)를 통과해야 하며 commit은 전체 id로 제한한다. 통합 ref인 `refs/theora/<branch>`와 접두 관계가 없는 공간이므로 어떤 프로젝트 브랜치와도 충돌하지 않는다. 완료 뒤에도 지우지 않고 같은 Task의 새 통과 candidate가 덮어쓴다. 비교는 main 게시가 아니라 별도 증거 보존이다.

PR 브랜치도 `PushCommit`으로 non-force 게시한다. `RemoteBranchHead(remote,branch)`는 `ls-remote -- <remote> refs/heads/<branch>`로 원격 head를 읽고 없으면 빈 값을 돌려준다. 재게시할 tree가 앞 PR head의 후손이 아니면 `JoinCommit(commit,prior)`으로 tree는 commit과 같고 부모는 commit·prior인 commit을 ref 없이 만든다. 두 입력은 전체 commit id이며, `commit-tree <commit>^{tree} -p <commit> -p <prior>`를 신원 `Theora <theora@local>`, 메시지 `Theora PR update`로 실행한다. 따라서 검사한 tree를 바꾸거나 force push하지 않고 이전 PR 이력을 잇는다. `FetchPullHead(remote,n)`는 양수 번호만 받아 `fetch -- <remote> refs/pull/<n>/head`로 객체를 확보하며 로컬 branch를 만들지 않는다.

`GitHubRepo(remote)`는 `remote get-url --all <remote>`와 `remote get-url --push --all <remote>`가 각각 한 줄이며 같은 주소일 때만 `HOST/OWNER/REPO`를 돌려준다. 주소 형식은 `https://`·`ssh://`·`git@host:owner/repo`이고 끝의 `.git`은 뗀다. 주소가 여러 개이거나 조회·push 대상이 다르거나 해석할 수 없으면 오류다. 두 조회는 네트워크 명령과 같은 설정 범위(system·global·local)를 읽어 `insteadOf`·`pushInsteadOf` 재작성 뒤의 실제 주소를 비교한다. push에만 재작성이 적용되어 조회 주소와 달라지면 거부하고, 양쪽이 같은 주소로 재작성되면 그 저장소를 반환한다. Git 조회와 게시, gh PR 호출을 같은 저장소에 묶기 위한 경계다. `remote get-url` 조회의 `--push` 옵션은 허용하지만 force push나 다른 명령의 push 인자 금지는 유지한다.

프로젝트 추가의 명시한 브랜치 선택은 `switch`·`switch -c`로 사용자 checkout을 전환하며 재검사 실패 때만 원래 HEAD로 되돌리고 방금 만든 브랜치를 `branch -d`한다 (§10.2). 이 명령들은 §9.2의 쓰기 잠금을 쓴다. 엔진의 로컬 branch 전진은 이 선택과 별개이며 게시 결정과 분리된 best-effort다. `AdvanceBranch(branch,commit,expectedOld)`는 자손인지 확인하고 `worktree list --porcelain -z`의 `branch refs/heads/<branch>`로 checkout을 찾는다. checkout의 HEAD가 expectedOld일 때만 `merge --ff-only`하며 깨끗함을 미리 status로 제한하지 않는다. Git이 겹치지 않는 사용자 변경은 유지한 채 전진할 수 있기 때문이다. checkout되지 않았으면 `ErrBranchNotCheckedOut`이며 branch를 만들거나 옮기지 않는다. engine은 head마다 WARN 한 번으로 알리고 이후 다시 시도한다. 실패는 Task done을 바꾸지 않는다. 사용자 checkout 변경을 지우거나 사용자 branch에 commit하지 않으며 전진을 위해 사람에게 묻지 않는다.

설계 발행은 `PrepareGoalDesign`으로 integration worktree를 준비하고 `docs/design/<goal>.md` 한 파일만 commit한다. 메시지는 `Design <goal-id>`와 빈 줄 뒤 `Design-Hash: <원문 sha256>`다. 이미 발행했는지는 통합 head에서 가장 최근의 정확한 `Design <goal-id>` 제목 commit의 hash만 본다. 파일 내용 비교나 더 오래된 같은 hash로 판단하지 않아 중간 Task의 파일 편집을 덮어쓰지 않는다. 이 commit은 별도 gate 없이 같은 merge mutex 안에서 따라잡기/fetch → commit → 게시한다. `push` 모드의 게시 대상은 엔진 ref CAS 또는 upstream non-force push다. `pr` 모드는 `theora/design/<goal>` 브랜치를 non-force 갱신하고 같은 제목의 PR을 이어 쓴다. 같은 hash인 열린 PR head는 `pullHead`로 확보한 뒤 재사용하며 `BEHIND`·`DIRTY`이거나 hash가 다르면 fresh main 위 새 설계 commit을 만들고 `JoinCommit`으로 이전 브랜치 head를 잇는다. 병합 가능 상태에서만 현재 head를 고정한 `MergePull`을 요청하고 auto-merge를 걸지 않는다. fetch한 main에 등록 hash가 확인되기 전에는 발행 완료가 아니다. 발행 표식과 무관한 admission 판정·미완료의 1분 재시도는 §4 참고.

위키의 Git 경계는 `WikiAt`·`WikiWorktree`·`CommitWiki`·`CherryPickWiki`·`WikiHistory`다. 읽기는 저장소 상대 경로를 키로 파일 종류(`file`·`symlink`·`other`)와 원문 바이트를 돌려준다. commit은 git tree mode로, 소유 detached `wiki` worktree는 Lstat과 Git index mode를 함께 읽어 종류를 판별하며 symlink의 대상 내용을 따라 읽지 않는다. `core.symlinks=false`로 Git symlink가 일반 파일로 checkout되어도 index의 symlink 종류를 유지한다. 내용 비교는 checkout 바이트를 써 줄바꿈 변환만으로 변경을 만들지 않으며, 이름·링크 대상 목록에서도 Git symlink를 일반 페이지로 세지 않는다. 위키가 없으면 빈 맵이고 조회 실패는 오류다. 형식과 `human/` 변경 검사는 호출자가 이 맵으로 하며 gitops는 agent를 import하지 않는다.

`CommitWiki`는 소유 `wiki` worktree의 검사된 `docs/wiki/` 변경만 `Theora Librarian <theora@local>` 신원으로 commit한다. 메시지는 `Wiki <run id>`와 빈 줄 뒤 `Wiki-Base: <읽은 main head>`, `Wiki-Goals: <Goal id, 공백 구분>`이다. 변경이 없어도 처리 표식이 필요하므로 빈 commit을 만든다. `docs/wiki/.gitignore`가 없을 때만 `.obsidian/` 한 줄을 만들고 기존 항목은 바꾸지 않는다. stage 뒤 변경 전·후 Git mode 중 일반 파일이나 삭제·추가의 빈 mode 이외의 것이 있으면 거부하여 symlink의 추가·수정·삭제를 commit하지 않는다. 위키 Markdown 페이지나 엔진의 `.gitignore`가 미추적 상태로 남아도 commit하지 않고 오류를 반환한다. 이 누락 검사는 폴더와 ignore 규칙의 출처에 관계없이 적용하며, Obsidian 설정 같은 비페이지 파일은 대상으로 삼지 않는다. ignore 규칙에 가려진 새 페이지를 누락한 채 처리 완료 표식을 만들지 않기 위해서이며, 기존 ignore 규칙을 바꾸거나 Obsidian 설정을 강제 추가하지 않는다. 다른 경로의 staged 변경은 commit에 넣지 않고 유지하며 사용자 branch를 움직이지 않는다. commit을 반환하기 전에 원본을 `refs/theora-wiki/<run id>`에 고정한다. 이 공간은 통합 ref와 PR branch와 겹치지 않으며, worktree 제거·정상 종료·reset·운영자의 Git GC와 무관하게 게시 원본을 도달 가능하게 유지한다. main의 trailer로 해당 Goal들이 모두 처리됐거나 `wiki_dropped`를 기록한 뒤에만 엔진이 `ReleaseWiki`로 이 ref를 지운다. 실패·중단 run의 ref도 정리하고, 정리 실패는 오류로 반환해 다음 판정에서 다시 시도한다. DB의 SHA 문자열이나 PR의 재작성된 head는 원본 객체의 수명을 대신하지 않는다.

위키 게시의 head 이동은 통합 worktree에서 주어진 새 head 위로 cherry-pick하는 3-way 병합으로 처리한다. 빈 commit과 trailer도 유지하고, 충돌은 `ErrMergeConflict`의 경로 목록으로 구별해 abort하며 다른 실행 오류와 섞지 않는다. 사람과 사서가 같은 줄을 바꾼 충돌을 덮어쓰거나 git의 rename 병합 규칙을 바꾸지 않는다. 처리 완료의 정본은 게시 대상 main head에서 닿는 `Wiki <run id>` commit의 `Wiki-Goals` 합집합이며 merge의 두 번째 부모도 포함한다. `WikiHistory`는 같은 이력에서 가장 최근 위키 commit의 `Wiki-Base`도 돌려준다. 아직 main에 닿지 않는 성공 run·열린 PR의 commit이나 다른 제목의 trailer는 처리 완료가 아니다. 따라서 게시 뒤 결과 저장 전에 중단돼도 git에서 판정할 수 있다.

엔진은 매 tick 설계 발행 다음에 같은 merge mutex 안에서 위키를 게시한다. 대상은 성공 run 가운데 처리 미완료 Goal을 담고 `wiki_dropped`가 없는 가장 최근 commit이다. fetch 또는 로컬 통합 ref 따라잡기 뒤 main의 trailer로 대상을 다시 판정하고 `CherryPickWiki`로 새 main 위 commit을 만든다. 직접 게시는 설계와 같은 `publishMain`의 upstream non-force push 또는 통합 ref CAS다. `pr` 모드는 run마다 `theora/wiki/<run id>` 브랜치를 써 지난 위키 PR이 branch별 조회 한도에 쌓이지 않게 한다. 설계 발행과 `branchPulls`·`pullHead`·`openPull` 경계를 공유하여 객체 확보·non-force 갱신·`JoinCommit`·PR 생성을 수행한다. 최종 게시 head는 push 전에 해당 run의 `wiki_head` note에 남긴다. 열린 PR이 이 head를 포함하고 `BEHIND`·`DIRTY`가 아니면 재사용하며, 아니면 fresh main 위로 원본 위키 commit을 다시 cherry-pick해 갱신한다. `CLEAN`일 때만 현재 head를 고정해 `MergePull`을 요청하고 auto-merge는 쓰지 않는다. PR 병합 요청의 성공도 main의 trailer 확인 전에는 완료가 아니다.

cherry-pick 충돌은 해당 run에 `wiki_dropped` note를 남겨 버리며 Goal들을 새 run 대상으로 돌려놓는다. 사람 파일을 다시 쓰거나 충돌을 모델에게 고치게 하지 않고, 실패 run으로도 세지 않는다. 그 밖의 조회·게시 오류와 열린 PR 대기는 1분 뒤 다시 판정하며 다른 Task를 막지 않는다. 게시 때 형식·이름·링크 재검사나 gate·독립 리뷰·모델 호출은 하지 않는다. 사람과의 동시 편집은 직접 cherry-pick과 PR 서버의 Git 3-way 병합 경계로 보호하며, 사람의 `human/` 이동에도 Git의 rename 처리를 그대로 따른다. 게시와 사람 commit이 겹쳐 생긴 이름·링크 어긋남은 다음 사서 run의 정리 목록이 다룬다.

Task 후보 diff에 `theora.budget.json`이 있으면 allowed·capture 검사에서 범위 위반이다. 엔진 승인 증가분은 병합 commit 위의 `Budget <goal>/<task>` commit, 본문 `Budget-Grant: <key> <old>→<new>`로 남긴다. 이것이 merged-tree gate·push 대상이다. fast 경로는 후보 위에 얹고 별도 merged-tree gate를 하지 않는다. 수정 round로 옮길 후보에서는 Budget commit을 빼서 Task가 상한 파일을 수정하지 않게 한다. 예산 판정은 §3, 병합 흐름은 §4 참고.

구현: [통합·CAS·전진](../../../core/gitops/integration.go), [원격 게시](../../../core/gitops/push.go), [설계 commit](../../../core/gitops/goal_branch.go), [Budget commit](../../../core/gitops/budget_commit.go), [엔진 통합 head](../../../core/engine/goal_branch.go), [로컬 전진](../../../core/engine/main_merge.go).

### 9.5 Hosting

프로젝트 참가 때 upstream이 있고 `gh auth status`가 0일 때만 Hosting을 연결한다. 공통 판정은 upstream 없음 `no_upstream`(안내 없음), gh 탐색 실패 `gh_missing`, 인증 확인 실패 `gh_login`, 켜짐(빈 이유)을 반환하며 Goal issue 사본 등록도 같은 판정을 쓴다. 시작 INFO 한 줄은 `upstream: <remote>|none; hosting: on|off; hosting_reason: <이유>`다. 인증 확인과 `GitHub`의 기본 실행 파일은 §9.1의 이름 기반 탐색으로 gh를 찾고 `GH_PROMPT_DISABLED=1`·`GH_NO_UPDATE_NOTIFIER=1`을 준다. 인증은 gh가 소유한다. 설치·로그인 뒤의 재참가 경계는 §15.1을 따른다. `GitHub.Repo`가 비어 있지 않으면 모든 호출에서 하위 명령 뒤에 `--repo <Repo>`를 붙인다. `Repository()`는 `GitHub.Repo` 값을 그대로 반환한다. 비어 있으면 gh의 기본 저장소를 쓰므로 기존 issue 사본 경로는 그대로다. 카드 정본·issue 사본과 실패 처리 규칙은 §19 참고.

`GitHub`는 issue 생성·편집·코멘트·닫기와 다음 PR 연산을 제공한다. 모든 호출은 argv·exit code·stdout·stderr의 `CommandResult` 기록을 돌려준다. 번호는 양수만 받고 head·base가 `-`로 시작하면 실행 전에 거부하며 생성 head는 `theora/` 아래여야 한다.

| 연산 | gh 하위 명령·결과 |
| --- | --- |
| `PullsForBranch(base,head)` | `pr list --base <base> --head <head> --state all --limit 100 --json number,url,state,headRefOid,mergeCommit,mergeStateStatus,autoMergeRequest,isCrossRepository`; 목록 개수가 한도에 닿으면 잘렸을 가능성도 돌려주므로 부재를 확정하지 않는다 |
| `CreatePull` | `pr create --base … --head … --title … --body-file …`; `/pull/<양수>` URL을 읽는다 |
| `AutoMerge(n,head)` | `pr merge <n> --auto --merge --match-head-commit <head>` |
| `DisableAutoMerge(n)` | `pr merge <n> --disable-auto` |
| `MergePull(n,head)` | `pr merge <n> --merge --match-head-commit <head>` |
| `RequiredChecks(n)` | `pr checks <n> --required --json name,bucket,link`; 정상 JSON이면 양수 exit code와 무관하게 bucket을 반환하되 취소·출력 잘림은 오류다 |
| `FailedLog(id)` | `run view <id> --log-failed`; 로그 출력 잘림은 오류 대신 잘림 여부로 반환한다 |

출력은 stdout·stderr 각각 512 KiB로 제한하며 로그 조회 외의 잘린 출력은 오류다. gh 오류에는 stderr 원문을 넣지 않는다. PR 어댑터의 연산은 엔진의 issue 사본 연결과 별개다. `project.landing: "pr"`인 프로젝트 참가 때는 upstream·gh 인증과 `GitHubRepo(upstream)`을 모두 확인해야 한다. 실패는 `errRunLandingHosting`을 감싼 이유 포함 오류 값으로 그 프로젝트의 참가만 거부하며 직접 push로 물러나지 않는다. 호스트는 참가 실패 때도 이 오류 값의 hosting 이유를 같은 프로젝트 상태 칸에 기록한다. 성공하면 조회·push 주소에서 얻은 명시 저장소의 `GitHub{ProjectPath, Repo}`를 `Deps.Pulls`에 연결한다. issue용 `Deps.Hosting`은 Repo 없이 gh 기본 저장소를 계속 쓰며, 기본 `push` 모드는 PR 어댑터를 연결하지 않는다. 이 선택은 참가 때 고정하므로 프로젝트 설정 파일이 바뀌면 호스트가 기존 엔진의 퇴장·합류를 마친 뒤 다시 참가시켜 적용한다(§11.6).

구현: [gh 실행](../../../core/gitops/hosting.go), [시작 조립](../../../cmd/theora/run.go).
