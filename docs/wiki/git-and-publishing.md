---
description: core/gitops의 Git 실행 보호, 소유 worktree, 통합 ref와 게시 방식, 설계·위키 commit 형식, hosting(gh) 경계를 설명한다
---

# Git 통합과 게시

정본은 `docs/core/design/09-git.md`(§9)다. 구현은 `core/gitops/`이고 엔진 쪽 어댑터는 `core/engine/repo.go`의 `RepoGit`이다. engine은 소비자 정의 `Git` interface만 쓴다 ([[repo-map]]).

## 실행 경계 (보호 설정)

- 모든 Git 실행은 한 진입점(`core/gitops/repo.go`·`command.go`)을 지나며 hooks 비활성, 서명 끔, `gc.auto=0`, fsmonitor 끔을 붙이고 부모의 `GIT_*` 환경을 지운다. 훅·서명·자동 정리가 별도 프로그램이나 메타데이터 writer를 만들지 않게 하기 위해서다. 그래서 운영자는 엔진을 멈춘 동안 `git gc`로 정리한다.
- Git stderr 원문은 로그에 넣지 않고 `lock_held`·`object_missing` 같은 원인 이름으로만 분류한다 (비밀 포함 가능성).
- 분류별 잠금(`git_class.go`): 읽기끼리는 함께, 쓰기는 혼자 실행하고 fetch·push·clone 등 네트워크 명령은 잠금 밖이다. 여러 명령의 원자적 흐름은 상위 잠금(엔진 merge mutex)이 맡는다.
- 실행 파일 탐색은 `gitops.Executable`이 소유한다. PATH에서 먼저 찾고 없으면 `RefreshPath`가 Windows 레지스트리의 시스템·사용자 Path를 다시 읽어 실행 중에 설치된 `git`·`gh`를 찾는다. 실패 오류에는 설치 안내가 들어간다 (`git_path_windows.go`, `git_path_other.go`, [[first-run-and-hosting]]). Git 2.36 이상이 필요하다.

## 소유 worktree와 후보

Task branch는 `theora/<goal>/<task>/a<n>`, 경로는 `<project>/.theora/worktrees/<goal>--<task>--a<n>`이다. 생성 전에 `<path>.owner`를 배타 생성해 소유를 기록하고, 삭제는 소유 기록·Git 등록이 일치할 때만 한다. `worktree remove --force`와 `branch -D`는 Theora 소유 대상에만 쓰며 사용자 변경을 force push·`reset --hard`·`clean`으로 지우지 않는다. 엔진 전용 worktree는 `build`, `integration`, `wiki`, `grade`다.

## 통합 ref와 게시

- 통합 대상은 `project.branch`의 upstream remote-tracking head이고, upstream이 없으면 엔진 소유 `refs/theora/<branch>`다 (`core/engine/goal_branch.go`의 `goalHead`). `goalHead`는 fetch하지 않고, fetch는 merge 시도·설계 발행 앞·실제 admission 앞에서 한다.
- 게시는 upstream이면 `git push -- <remote> <commit>:refs/heads/<branch>`(force 없음, `push.go`), 로컬이면 `CasRef`로 `refs/theora/*`만 `update-ref --no-deref <ref> <commit> <expected_old>`로 갱신한다. 사용자 branch는 CAS로 쓰지 않는다 (`integration.go`).
- 사용자 checkout의 전진(`AdvanceBranch`)은 best-effort ff-only다. checkout된 브랜치가 expectedOld일 때만 하며 실패해도 done을 취소하지 않고 사용자 변경을 지우지 않는다 (`core/engine/main_merge.go`).
- 비교 결과는 `refs/theora-compare/<goal>/<task>`(`compare_ref.go`)에 보존하며 main에 게시하지 않는다 ([[compare-ab]]).
- Budget 승인은 병합 commit 위의 `Budget <goal>/<task>` commit과 `Budget-Grant:` 본문으로 남긴다 (`budget_commit.go`, [[gate-and-quality-rules]]).

## 문서 commit 두 종류

| 종류 | 제목·trailer | 만드는 곳 |
| --- | --- | --- |
| 설계 발행 | `Design <goal-id>` + `Design-Hash: <원문 sha256>` | `gitops/goal_branch.go`, 엔진 `publishGoalDesign` |
| 위키 | `Wiki <run id>` + `Wiki-Base:`, `Wiki-Goals:` | `gitops/wiki.go`의 `CommitWiki` |

둘 다 gate·독립 리뷰 없이 같은 merge mutex 안에서 `publishMain`으로 직접 게시한다. 설계는 가장 최근 `Design <goal-id>` commit의 hash만 보고 발행 여부를 판정해 Task가 고친 설계를 되돌리지 않는다. 위키 처리 완료의 정본은 main에서 닿는 `Wiki` commit의 `Wiki-Goals` 합집합이다 ([[project-wiki]]).

## Hosting (gh)

hosting은 프로젝트 branch에 upstream이 있고 `gh auth status`가 성공할 때만 켜진다 (`cmd/theora/run.go`의 `runHosting`, `core/gitops/hosting.go`). 꺼진 이유(`no_upstream`·`gh_missing`·`gh_login`)는 홈 `run.state`에 남아 콘솔 처음 설정 안내가 쓴다. hosting은 Goal issue 사본과 PR 착륙에만 쓰이고 없어도 로컬 Goal이 정본이다. `GitHubRepo(remote)`는 조회·push 주소가 같은 한 줄일 때만 `HOST/OWNER/REPO`를 돌려준다.
