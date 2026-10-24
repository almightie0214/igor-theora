# 엔진 표시·시작 검사가 통합 head를 읽는다 (main-head-read)

`theora status`의 엔진 줄은 바이너리 revision을 엔진과 같은 규칙으로 고른 통합 head(upstream이면 remote-tracking `<remote>/<branch>`, 없으면 `refs/theora/<branch>`)와 비교한다. 실행 시작의 gate 정의 확인, Theora 규칙 표지 확인, Maestro의 touches 후보 목록도 같은 head를 읽는다. 로컬 `refs/heads/<branch>`는 엔진이 best-effort로만 앞당기는 사용자 브랜치이므로 이 판정들의 기준이 아니다.

## 0. 결과

사용자 요청(2026-10-25): 엔진 줄이 "main의 조상이 아님"을 내는 원인(아래 관측)을 듣고 "간단한 수정이네. 작성해."

관측(2026-10-25):

- 엔진은 origin/main head(a0408be7 등)로 빌드된 바이너리로 돌고 있다. 그런데 `theora status`의 엔진 줄은 `엔진: 켜짐 · 바이너리 a0408be779f7 · main의 조상이 아님`이다.
- 이 줄은 소스 프로젝트(`I:\project\igor-theora`) 저장소의 로컬 `refs/heads/main`(f18ee319, 2026-10-24 16:08의 `Budget ui-language/lang-cli`)과 비교한다(`engineFactsFromGit`이 `Repo.Head`를 씀). 이 checkout은 다른 세션의 브랜치에 있고, 로컬 main 전진은 checkout된 브랜치만 ff하므로(DESIGN §4) 로컬 main은 계속 멈춰 있다. 그래서 바이너리가 통합 head와 같아도 "조상이 아님"이 나온다.
- 같은 원인(설정 브랜치의 로컬 ref를 프로젝트의 main으로 읽음)이 세 곳 더 있다.
  - 실행 시작 gate 확인(`requireRunGate`)은 `Repo.Head`의 `theora.gate.json`을 읽는다. DESIGN §6은 "`theora run`은 통합 head의 정의"를 본다고 적는다. 로컬 main이 멈춰 있으면 통합 head의 정의가 바뀌어도 옛 정의로 시작을 판정한다.
  - Theora 규칙 표지(`attachLineBudget`)는 엔진 `Git.Head`의 tree에 `docs/core/REVIEW-PROTOCOL.md`가 있는지 본다. DESIGN §12는 "설정된 branch head tree"라고만 적는다.
  - Maestro가 `touches_required`로 거절된 Goal 추가에 붙이는 touches 후보(`maestroActions.goalSpecError`)는 설정 브랜치 Repo의 `Head` tree 파일 목록이다. 통합 head에 새로 생긴 파일이 후보에서 빠진다.
- 콘솔의 엔진 메뉴·프로젝트 표는 이 main 비교를 표시하지 않는다(`consoleEngineFromGit`은 `engineFactsFromGit`을 쓰지 않는다). 이 Goal은 콘솔 표시를 더하지 않는다.

결과:

- **통합 head를 한 함수로 읽는다.** gitops에 `IntegrationHead(ctx)`를 둔다. 설정 브랜치에 upstream이 있으면 `RemoteHead(remote, branch)`, 없으면 `RefHead(refs/theora/<branch>)`다. 엔진 ref가 아직 없으면(엔진이 그 프로젝트를 한 번도 맡지 않음) 엔진이 처음에 그 ref를 채울 값인 로컬 브랜치 head(`resetMain`)를 돌려준다. fetch하지 않는다.
- **CLI 엔진 줄의 비교 기준은 통합 head다.** 바이너리 revision·부모 revision의 ` = main`, ` · main보다 <n> commit 뒤, 빌드 대상 변경 있음|없음`, ` · main의 조상이 아님`, `부모 … 코드 바뀜 → run 재시작 필요`는 모두 소스 프로젝트의 통합 head와 비교한다. 문구는 그대로다. 선택 규칙은 바이너리 판정 head(§15.4의 goalHead)와 같다. 엔진은 시작 때 정한 upstream을 재시작까지 유지하고(§9.1) 이 함수는 매번 다시 읽으므로, 엔진 실행 중 upstream 설정을 바꾸면 엔진이 다시 시작할 때까지 두 기준이 다를 수 있다. 표시용이므로 받아들인다.
- **실행 시작 검사도 통합 head를 읽는다.** `requireRunGate`의 gate 정의, `attachLineBudget`의 `REVIEW-PROTOCOL.md` 표지는 통합 head tree에서 읽는다. 둘 다 엔진이 그 프로젝트의 엔진 ref를 채우기 전에 읽으므로 엔진 ref가 없을 때의 로컬 브랜치 대체가 필요하다. 조회 오류는 ref 없음으로 다루지 않고 오류다.
- **Maestro touches 후보는 엔진의 goalHead tree다.** 엔진 안이므로 새 함수가 아니라 기존 `goalHead`를 쓴다.
- 엔진 안의 goalHead는 바꾸지 않는다. 위 함수와 캐시만 다르고 규칙은 같다.
- 로컬 main 전진(§4)·Task worktree의 `Repo.Head` 사용(충돌·capture 재진입은 Task 브랜치 Repo)은 바꾸지 않는다.

확인 방법:

- 리뷰 전 필수: `TestRefPublication`(core/gitops)이 실제 git으로 `IntegrationHead`를 확인한다. upstream이 있으면 remote-tracking head를 돌려주고 로컬 브랜치를 다른 commit으로 둬도 영향이 없다. upstream이 없으면 `refs/theora/<branch>`를 돌려주고, 그 ref가 없으면 로컬 브랜치 head를 돌려준다.
- 리뷰 전 필수: `TestStatusOutput`(cmd/theora)의 statusGitCases가 stub의 통합 head로 비교한다. 로컬 head만 다른 값을 돌려주는 stub에서 결과가 통합 head 기준이다(로컬 head로 비교하는 구현이면 실패한다).
- 리뷰 전 필수: `TestGateCommand`(cmd/theora)의 gateGitCases가 통합 head에서 gate 정의를 읽는다. 로컬 head와 통합 head의 tree가 다른 stub에서, 통합 tree에만 잘못된 정의가 있으면 오류이고 로컬 tree에만 잘못된 정의가 있으면 INFO `gate: none` 로그로 시작을 허용한다(반환 오류만 비교하지 않는다).
- 리뷰 전 필수: `TestEngineHost`(cmd/theora)에 표지 행을 더한다. 로컬·통합 tree가 다른 git stub에서 통합 tree에만 `docs/core/REVIEW-PROTOCOL.md`가 있으면 `attachLineBudget` 뒤 `TheoraRules`가 참이고, 로컬 tree에만 있으면 거짓이다. 통합 head 조회 오류는 오류로 반환된다.
- 리뷰 전 필수: `TestMaestro`(core/engine)에 touches 후보 행을 더한다. 통합 head에만 있는 파일이 `touches_required` 오류의 후보에 나온다.
- 착륙 뒤 운영자 관측(evidence `.theora/evidence/main-head-read/`): `theora status`의 엔진 줄이 통합 head와 같은 바이너리에서 ` = main`, 뒤처진 경우 `main보다 <n> commit 뒤`를 낸다. igor-theora checkout이 다른 브랜치에 있어도 같다.

## 1. 부족한 것

1. 엔진 줄 비교가 소스 프로젝트의 로컬 `refs/heads/<branch>`를 쓴다(`engineFactsFromGit`의 `Repo.Head`, `statusRepository.Head`). DESIGN §10.5·§18의 엔진 관측, TESTS.md `StatusOutput`도 "로컬 main 비교"라고 적는다.
2. 실행 시작 gate 확인이 로컬 head를 읽어 DESIGN §6("통합 head의 정의")과 다르다(`requireRunGate`, `gateRepository.Head`).
3. Theora 규칙 표지가 로컬 head를 읽는다(`attachLineBudget`의 엔진 `Git.Head`). DESIGN §12 문장이 어느 head인지 적지 않는다.
4. Maestro touches 후보가 설정 브랜치 Repo의 `Head`를 읽는다(`maestroActions.goalSpecError`).
5. 통합 head를 엔진 밖에서 읽는 함수가 없다. 엔진의 goalHead는 엔진 상태(캐시한 upstream)에 묶여 있다.

## 2. 설계

- `core/gitops/goal_branch.go`에 `IntegrationHead(ctx)`를 둔다: `Upstream(ctx, r.branch)` → remote가 있으면 `RemoteHead`, 없으면 `RefHead("refs/theora/"+r.branch)`, 빈 값이면 `Head`.
- `cmd/theora/command_git.go`의 `statusRepository`·`gateRepository`에서 `Head`를 `IntegrationHead`로 바꾸고 `engineFactsFromGit`·`requireRunGate`가 그것을 쓴다. 테스트 stub(`readStub`)도 바꾼다.
- 엔진 `Git` 인터페이스(`core/engine/types.go`)에 `IntegrationHead`를 더하고(`Head`는 Task 브랜치 Repo의 head 읽기에 그대로 쓴다) `attachLineBudget`이 그것을 쓴다. fake git과 호스트 테스트 git(`hostGit`)도 구현한다.
- `maestroActions.goalSpecError`는 `a.engine.goalHead`로 head를 정하고 `deps.Git.BaseTreeFiles`로 후보를 만든다.
- DESIGN §10.5 엔진 줄 문단의 "로컬 `refs/heads/<project.branch>`"를 "통합 head(§9.4, 엔진의 판정 head와 같은 규칙)"로, "자동 재빌드의 판정 head와는 구별한다"를 "판정 head와 같은 선택 규칙이지만 upstream을 조회마다 다시 읽는다. 엔진은 시작 때 정한 upstream을 재시작까지 유지하므로(§9.1) 실행 중 upstream 설정을 바꾸면 엔진이 다시 시작할 때까지 두 기준이 다를 수 있다. 이 줄은 재빌드·재시작을 단정하지 않는다"로, "부모 revision 이후 로컬 main에서"를 "통합 head에서"로 고친다. §18 엔진 관측의 "표시용 로컬 main 비교"(CLI 비교 규칙의 참조), TESTS.md `StatusOutput`의 "로컬 main 비교"도 같이 고친다. TESTS.md에 새 행(표지, touches 후보)을 해당 계약 문장에 더한다. §12 표지 문장을 "통합 head tree"로, §9.4에 `IntegrationHead`(엔진 밖 읽기, goalHead와 같은 선택 규칙이지만 upstream을 매번 다시 읽음, fetch 없음, 엔진 ref가 없으면 로컬 브랜치, 조회 오류는 오류)를 적는다.

## 3. 하지 않는 것

- 표시를 위해 fetch하지 않는다. remote-tracking ref는 엔진의 fetch·push가 움직인다.
- 로컬 main 전진 규칙(checkout된 브랜치만 ff)은 바꾸지 않는다.
- 엔진 goalHead를 이 함수로 바꾸지 않는다(upstream 캐시 규칙 §9.1).
- 콘솔에 main 비교 표시를 더하지 않는다.
- `theora gate`·uicheck(현재 작업 tree), 충돌·capture의 Task 브랜치 head 읽기는 바꾸지 않는다.

## 4. Task

### head-read

부족한 것 1–5. 변경 허용 경로:

- `core/gitops/goal_branch.go`
- `core/gitops/smoke_test.go`
- `core/engine/types.go`
- `core/engine/fake_git_test.go`
- `core/engine/maestro_actions.go`
- `core/engine/contract_maestro_test.go`
- `core/engine/contracts_test.go`
- `cmd/theora/command_git.go`
- `cmd/theora/state.go`
- `cmd/theora/run.go`
- `cmd/theora/line_budget.go`
- `cmd/theora/git_read_contract_test.go`
- `cmd/theora/engine_host_contract_test.go`
- `docs/core/design/09-git.md`
- `docs/core/design/10-cli.md`
- `docs/core/design/12-roles.md`
- `docs/core/design/18-console.md`
- `docs/core/TESTS.md`

읽을 절: DESIGN §6, §9.1, §9.4, §10.5, §12, §15.4, §18. 완료 조건: `TestRefPublication`(core/gitops), `TestMaestro`(core/engine), `TestStatusOutput`·`TestGateCommand`·`TestEngineHost`(cmd/theora)가 통과한다. 생산 코드는 약 30줄로 본다.
