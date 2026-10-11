## 9. Git 규칙 (`core/gitops`)

- 시작 시 `git --version`으로 PATH의 git을 찾고 2.36 미만이면 거부한다. worktree 경로를 NUL 구분으로 읽는 `worktree list --porcelain -z`가 2.36부터 지원되기 때문이다.
- 모든 git 호출은 `git -C <dir> -c core.hooksPath=<빈 임시 디렉터리> -c commit.gpgsign=false -c advice.detachedHead=false ...`로 하고 환경에 `GIT_TERMINAL_PROMPT=0`, `GIT_CONFIG_NOSYSTEM=1`을 둔다. `--force`, `reset --hard`, `clean`, `push`는 어떤 경로에도 없다 (policy 테스트가 `core/gitops` 문자열 리터럴에서 검사한다).
- 부모 프로세스의 `GIT_*` 환경변수는 제거하고 위 두 변수 및 호출에 필요한 `GIT_INDEX_FILE`만 설정한다. 상속된 저장소·index·config 지정이 명시한 작업 대상과 보호 설정을 바꾸지 못하게 한다.
- 프로젝트 저장소 요건: `rev-parse --show-toplevel`이 config 경로와 같고(물리 경로 비교), bare가 아니며, 통합 브랜치가 존재한다.
- worktree 생성: `git worktree add -b <branch> <path> <base_commit>`. 삭제: `git worktree remove --force <path>`(이건 Theora 소유 worktree에만, 그리고 `--force`의 유일한 허용 지점이다) + `git branch -D <branch>`(Theora가 만든 `theora/` 접두 브랜치에만). policy 테스트의 `--force` 금지는 이 한 호출을 명시적 예외로 둔다.
- 생성 전에 `.theora/worktrees/<name>.owner`를 배타적으로 만들고 task 브랜치명(detached integration은 빈 문자열)을 기록한다. Git 생성 실패 시에도 남겨 재기동 정리에 사용하며, 정리는 이 기록과 Git 등록의 일치(또는 등록·경로 부재)를 확인한 뒤 수행한다. worktree와 소유 브랜치를 모두 제거한 뒤 기록을 지운다.
- capture: `git add -A` → `git -c user.name="Theora Implementer" -c user.email="theora@local" commit -q -F -` 메시지 = `<submit.summary 첫 줄, 72자 초과면 자르고 …>` + 빈 줄 + `Task: <goal>/<task>` + `Attempt: <n>` + `Round: <r>`. `git add -A` 뒤 engine은 cached diff의 삭제되지 않은 경로의 staged blob에서 세 줄 짝의 충돌 표식을 검사한다 (symlink는 링크 문자열만, gitlink는 제외; worktree 밖 대상은 읽지 않는다). 남으면 커밋 없이 `conflict_unresolved` round로 간다 (§17.32-1). 커밋 전 `git status --porcelain`이 비어 있고 `MERGE_HEAD`도 없으면 `empty_candidate`다. `MERGE_HEAD`가 있으면 tree가 직전 candidate와 같아도 부모 둘인 commit을 만든다. fix round의 capture는 같은 브랜치에 새 커밋을 쌓는다(amend 금지). candidate_commit은 마지막 커밋이다.
- salvage: 실패한 worktree에서 임시 index(`GIT_INDEX_FILE`)에 `add -A` 한 뒤 `diff --cached <base_commit>`을 patch 파일로 쓴다. worktree의 실제 index는 건드리지 않는다.
- 소유 Task worktree에서만 (§17.22): `git merge --ff-only <M>`(병합 tree로 옮기기), carry commit(capture와 같은 신원, 메시지 `theora carry <goal>/<task> a<n>`), `git merge --no-ff --no-edit <head>`와 `git merge --abort`(이어받기와 §17.32의 충돌 round; 충돌 round는 표식과 `MERGE_HEAD`를 남긴다), `git diff --name-only --diff-filter=U`·`git diff --name-only --cached`(충돌 파일·표식 검사), `git --literal-pathspecs ls-files --stage -z -- <path>`·`git cat-file -s <object>`·`git cat-file blob <object>`(staged 내용·종류 검사), `git --literal-pathspecs restore --source=HEAD --staged --worktree -- <path>`(abort 뒤 표식이 남은 변경 파일만 버리기), `git log --oneline <from>..<to>` 50줄(충돌 메시지), `git rev-parse --verify MERGE_HEAD`(진행 중 병합 판정), `git branch -m <theora/…> <theora/…>`, `git worktree move <소유 경로> <소유 경로>`(`--force` 없이). `reset --hard`는 여전히 없다.
- 병합 실패 시 루트 `theora.budget.json`의 양쪽이 다섯 키의 양의 정수 객체이면 ours 순서·두 칸 들여쓰기로 키별 max를 stage하고 병합 commit 본문에 각 키의 두 값을 `budget: max(...)`로 기록하며, 다른 충돌은 그대로 abort하고 Task 충돌 round·sync prepare에서도 같은 자동 해소를 적용한다.
- 통합 브랜치 갱신은 §4.3-6의 순서만 허용된다. `update-ref`에는 항상 `<expected_old>`를 준다.
- `FastForwardCheckout(ctx, path, commit, expectedOld)`는 §4.3-6-3의 실행 직전 head 비교를 위해 `expectedOld`를 필수로 받는다. Task 목록의 세 인자 표기는 이 비교 입력을 누락했으므로 이 계약을 따른다. 불일치는 `ErrBranchMoved{Actual}`로 반환한다.
- 사용자 주 checkout 판정: `git worktree list --porcelain -z`에서 `branch refs/heads/<branch>`인 worktree. 깨끗함 = `git status --porcelain --untracked-files=no`가 빈 출력.
- Windows 경로 길이: worktree 경로가 200자를 넘으면 시작 시 거부한다.

