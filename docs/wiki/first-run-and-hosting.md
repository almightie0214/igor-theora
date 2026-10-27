---
description: 처음 사용자가 Git·계정 없이 시작해 역할을 채우는 과정(Git 설치 안내, 빈 역할 기본값, 통합 브랜치 선택)과 gh 하나로 하는 GitHub 작업·설치 안내를 설명한다
---

# 처음 실행과 hosting(gh)

두 Goal(`first-run-setup`, `gh-default`)의 결과다. 설계는 `docs/design/first-run-setup.md`, `docs/design/gh-default.md`이며 현행 규칙은 DESIGN §9.1·§10.2·§11.2·§15.1·§15.5다. 이 페이지는 아래에 적은 코드 위치를 직접 확인한 부분과 설계 문서에만 있는 부분을 구분한다.

## Git이 없을 때

- 모든 production `git` 실행은 `core/gitops`의 `Executable`(이름을 받는 탐색)을 지난다. PATH에서 못 찾으면 `RefreshPath`가 Windows 레지스트리의 시스템·사용자 Path를 다시 읽어 자기 PATH에 없는 폴더만 뒤에 붙인 뒤 다시 찾는다 (`core/gitops/repo.go`, `git_path_windows.go`). 그래서 이미 떠 있는 UI·엔진도 설치 뒤 다음 호출에서 Git을 찾고, 엔진 호스트는 참가에 실패했던 프로젝트를 다음 갱신에 다시 참가시킨다 ([[engine-process]]).
- 오류에는 `winget install --id Git.Git -e --source winget`과 `https://git-scm.com/download/win` 설치 안내가 현재 언어로 들어간다. 앱 실행(`cmd/theora/app_launch.go`)은 안내 창을 띄우고 설치를 2초마다 다시 확인해 이어 시작하는 것이 설계 결과다. `core/policy`의 검사가 `core/gitops` 밖의 직접 `git` 실행을 막는다고 설계는 적었다. 창의 동작은 이 위키가 직접 실행해 확인하지 못했다.

## 역할 기본값이 비어 있다

`config.Default`는 `roles`를 채우지 않는다 (`core/config/config.go`). 홈 설정에 roles가 없으면 필수 네 역할(implementer·reviewer·maestro·briefer)이 모두 미설정이고 특정 provider를 요구하지 않는다. 역할 항목에서 provider·model·effort를 생략하면 설정 오류이며 빠진 필드 이름을 말한다. 상속은 Maestro←Implementer, Briefer←Maestro뿐이고 reviewer는 상속하지 않는다 ([[config-and-home]]).

- 연결된 계정이 하나도 없는 provider의 항목은 엔진 실행 판에서 빠지고(`fileProvider`가 연결 여부를 답함), 남은 항목이 없으면 오류가 아니라 **미설정**이다. 이름은 같아도 "계정 없음"과 "창 모름"은 다른 상태다.
- 엔진은 미설정 역할이 있어도 시작하고 admission만 새 실행을 열지 않는다. 빠진 역할 이름 목록을 홈 `run.state`의 `setup_needed`에 바뀔 때만 기록하며 열린 run은 건드리지 않는다. 로그인·로그아웃만으로도 설정 판본이 바뀌어 다음 admission에서 다시 푼다 ([[engine-process]]의 공유 설정 판본).
- 콘솔은 `setup_needed`를 snapshot의 엔진 행으로 받아(`cmd/theora/console_snapshot.go`) 받은편지함 맨 위에 "처음 설정" 항목을 보인다. 순서는 ① 프로바이더 계정 추가(`/settings/accounts`) → ② 역할별 모델 설정(`/settings/roles`)이며 모두 채워지면 사라진다 ([[console-ui]]).
- 요청이 인증 거부되면 `authPaused`로 새 실행을 멈추고 자격 파일 시각이 바뀔 때만 푼다. 설정 판본 변경 뒤 재시도 규칙은 별도 Goal(`auth-version-retry`)의 몫으로 이 Goal에서 뺐다 (`docs/design/first-run-setup.md`).
- README의 "프로젝트 add의 기본 역할은 모두 codex" 서술은 이 변경 이전의 설명이다 ([[config-and-home]]).

## 통합 브랜치 선택

프로젝트 추가(콘솔 대화상자와 `theora project add --branch <이름> [--new-branch]`)는 기존 저장소에서 로컬 브랜치를 고르거나 새 이름으로 현재 HEAD에서 만든다. 순서는 입력 검증(`git check-ref-format --branch`) → `git switch`/`switch -c` → 전환된 checkout에서 `projectSetup` 전체 재검사 → 실패하면 원래 HEAD로 되돌리고 방금 만든 브랜치를 `branch -d` 후 아무것도 쓰지 않고 오류를 보인다 (DESIGN §9.4·§10.2). 저장소가 없거나 비었으면 `git init -b <이름>`(기본 `main`)이고 main·master 제한은 없다. 호스트는 참가 때 프로젝트 설정 파일 바이트를 기억하고 갱신마다 다시 읽어 달라졌으면 퇴장 후 재참가시킨다. 그래서 목록에서 빠졌다 바로 다시 추가돼 제거를 못 봤어도 엔진은 새 통합 브랜치로 돈다.

## GitHub 작업은 gh 하나

- 엔진의 원격 작업은 `core/gitops/hosting.go`의 `GitHub`(gh CLI)다. hosting은 push 대상이 GitHub 저장소로 확인되고 `gh auth status`가 성공할 때만 켜지며(`cmd/theora/run.go`의 `hostingEnabled`·`runHosting`), 이유를 `no_upstream`·`not_github`·`gh_missing`·`gh_login`·켜짐으로 구분해 시작 로그 한 줄과 호스트 상태 행(`hosting_reason`)에 남긴다. 판정은 `GitHubRepo` 성공을 gh 확인보다 먼저 보므로 로컬 origin 프로젝트처럼 GitHub와 무관한 프로젝트는 `not_github`가 되고 gh 안내를 띄우지 않는다. 엔진이 만든 로컬 origin 때문에 upstream은 참가한 프로젝트에 늘 있다([[git-and-publishing]]). 이유가 `gh_missing`·`gh_login`이면 "처음 설정"에 gh 설치(`winget install --id GitHub.cli -e --source winget`)·`gh auth login` 단계와 "다시 확인" 버튼이 보인다.
- "다시 확인"은 콘솔 쓰기 `/engine/wake`(`console_write.go`)가 등록 프로젝트에 기존 홈 wake를 보내 위 hosting 재판정을 요청한다. 호스트는 갱신마다 `gh_missing`·`gh_login`인 참가 프로젝트만 다시 판정하고 켜지면 퇴장·재참가 경로로 새 Hosting을 적용한다. 켜진 프로젝트와 `no_upstream`·`not_github`는 다시 판정하지 않는다. gh 단계의 이름은 PR 착륙이 없어진 뒤 `GitHub 작업(issue 사본)에 gh (선택)`이다(`cmd/theora/console/console.js.d/24-inbox.js`).
- 새 설치의 비서 기본 규칙(`config.DefaultAssistant`, `core/config/assistant.go`)은 조회 묶음(예: `gh status`, `gh issue list|view|status`)과 일반 쓰기 묶음(issue/PR 생성·댓글·수정·닫기, 리뷰·ready, run rerun·cancel, workflow run)의 **끝 명령**만 allow한다. 규칙 판정은 argv 앞부분 비교라 상위 그룹을 통째로 허용하면 `gh api -X DELETE`나 별칭이 묻지 않고 통과하기 때문이다. 나열하지 않은 `gh pr merge`, `gh api`, 로컬 쓰기, 자격 출력(`config get oauth_token`)은 모두 판정(Jev가 아니면 승인 요청)을 거친다. 받아들인 위험은 허용한 쓰기 명령의 `--body-file`로 로컬 파일 내용이 올라갈 수 있다는 점이다 (설계 결정).
- 실행 중 설치한 도구를 비서·implementer의 `run` 명령도 찾도록 `core/agent`의 명령 실행기는 실행 파일 없음이면 `RefreshPath` 뒤 한 번 다시 실행한다 (설계 결과, 구현 세부는 확인하지 않았다).
