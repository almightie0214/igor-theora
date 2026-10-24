# 재빌드 폴더를 남겨 같은 자리에서 다시 빌드한다 (build-keep)

엔진의 자동 재빌드는 늘 소스 프로젝트의 `.theora/worktrees/build` 한 곳에서 빌드하고, 빌드가 끝나도 그 폴더를 지우지 않는다. 다음 빌드는 같은 폴더를 새 head로 맞춰 빌드한다. 엔진은 있는 build 폴더를 지우지 않는다. 그래서 재빌드된 바이너리가 기억하는 소스 checkout이 남고, 기본 역할 계약(`roles/`)과 하네스 계약(`AGENTS.md`)이 빈 값이나 엉뚱한 폴더가 되지 않는다.

## 0. 결과

사용자 요청(2026-10-25): one-engine 착륙 뒤 board-game이 엔진에 붙지 못한 원인(아래 관측)을 듣고 "항상 같은곳에 리빌드하게끔 하면 어때?", 장단점을 듣고 "응".

관측(2026-10-25):

- one-engine host-wire 착륙 뒤 엔진 하나가 igor-theora와 board-game을 맡으려 했으나 board-game은 `맡지 못함: project.harness_contract를 적어라`로 unavailable이었다. board-game 설정의 `project.harness_contract`가 빈 값이었다. 운영자가 `I:\project\igor-theora\AGENTS.md`를 손으로 적어 지금은 돈다.
- 빈 값의 원인: board-game은 자동 재빌드된 바이너리로 `project add`되었다. 재빌드는 `.theora/worktrees/build`에 detached worktree를 만들어 빌드하고 빌드가 끝나면 그 worktree를 지운다(`Engine.buildBinary`). 바이너리의 기본 소스 checkout은 컴파일 때의 소스 경로(`runtime.Caller`)로 정하고(`config.sourceCheckout`·`checkoutOf`), 그 폴더가 없으면 빈 값이다. 그래서 재빌드 바이너리의 `DefaultHarness()`는 빈 값이고, `DefaultRoles`는 `Parse` 기본에서 프로젝트의 `roles/`, `project add`에서 명령을 실행한 디렉터리의 `roles/`가 된다. `project add`는 이 기본값을 설정 파일에 그대로 적는다.
- 이 PC의 바이너리는 자동 재빌드로만 갱신되므로(in-place-binary) 지금 도는 바이너리도 소스 checkout을 모른다.
- 두 프로젝트의 설정은 지금 `I:\project\igor-theora\roles`·`I:\project\igor-theora\AGENTS.md`를 명시한다. 이 checkout은 다른 세션의 브랜치(`fix/assistant-name-label`)에 있을 수 있어 내용이 main과 다를 수 있다.

결과:

- **재빌드는 한 폴더에서 하고 그 폴더를 남긴다.** 빌드 엔진은 `<소스 프로젝트>/.theora/worktrees/build`가 이미 엔진 소유 detached worktree이면 그 폴더를 판정 head로 맞춘다(`checkout --force --detach <head>` 뒤 `clean -ffdx`). 그래서 추적 파일은 head와 같고 head에 없는 파일(무시 파일 포함)은 남지 않으며, 빌드 입력은 지금처럼 판정 head 그대로다. 폴더가 없으면 지금처럼 detached worktree를 만든다. 빌드가 성공하든 실패하든 폴더는 지우지 않는다.
- **엔진은 있는 build 폴더를 지우지 않는다.** 맞추기가 실패하면 폴더를 지우거나 다시 만들지 않고 지금과 같은 빌드 실패로 끝낸다(WARN `automatic rebuild failed`, 그 head는 다시 빌드하지 않고 다음 head가 다시 맞추기부터 시도한다). 지우고 다시 만드는 대체 경로는 두지 않는다. 다시 만들기가 실패하면 계약 파일이 없는 채로 남고, 그러면 다음 재기동에서 소스 프로젝트가 참가하지 못해(`project.harness_contract` 파일을 읽을 수 없다) 재빌드도 시작하지 못하기 때문이다. 폴더가 없을 때만(처음, 또는 밖에서 지워진 경우) 남은 등록·`.owner`를 정리하고 새로 만든다. 지울 계약이 이미 없으므로 잃는 것이 없다. 폴더를 지우지 않는다는 것은 폴더 내용을 실패 전 그대로 보존한다는 뜻이 아니다(아래 한계).
- **재빌드 바이너리의 기본 계약 경로는 그 폴더다.** 컴파일 때 소스 경로가 `<build>/core/config/config.go`이므로 `checkoutOf`가 그 폴더를 돌려주고, `DefaultRoles`는 `<build>/roles`, `DefaultHarness()`는 `<build>/AGENTS.md`다. `GOFLAGS=-trimpath`처럼 소스 경로를 지운 빌드는 지금처럼 소스 없는 빌드다. `config` 코드는 바꾸지 않고 `checkoutOf` 위의 틀린 주석만 고친다.
- **폴더 내용은 마지막으로 빌드한 head다(사용자 규칙 "단순한 방식 먼저, 안전장치는 문제가 보이면 그때"에 따라 받아들이는 한계).**
  - 앞선 빌드 A가 성공한 뒤 빌드 B가 실패하면 후보·실행 바이너리는 A인데 폴더는 B다. 부모가 이전 바이너리로 복귀한 경우도 같다. 다음 성공한 빌드가 다시 맞춘다. 계약은 글이고 B도 main에 착륙한 내용이므로 받아들인다.
  - 맞추는 동안 agent run이 계약을 읽으면 섞인 판본을 읽거나 파일이 잠깐 없을 수 있다. checkout은 두 head 사이에 바뀐 파일만 다시 쓰고 `clean`은 추적하지 않는 파일만 지우므로, 이 구간은 그 착륙이 `roles/`·`AGENTS.md`를 바꾼 경우에만 있다. 하네스를 못 읽으면 지금 규칙대로 WARN `harness instructions skipped` 뒤 하네스 없이 돌고, 역할 계약을 못 읽으면 그 run이 실패한다.
  - 맞추기는 원자적이지 않다. checkout은 파일을 하나씩 지우고 다시 쓰며, 그 도중 쓰기 실패·잠금·취소·timeout이 나면 폴더는 두 head가 섞이거나 계약 파일 일부가 빠진 채 남을 수 있다. checkout 뒤 `clean`만 실패하면 HEAD·추적 파일은 이미 새 head다. 그 빌드는 실패로 끝나고 다음 head의 맞추기가 다시 고친다. 그러나 그 전에 엔진이 다시 시작하면, 계약 파일이 빠진 경우 소스 프로젝트가 참가하지 못해 재빌드가 오지 않는다. 이것도 받아들이는 한계이며 아래 복구로 푼다.
  - 맞추기가 계속 실패하면(예: 손상·잠긴 worktree) 매 head마다 빌드 실패 WARN이 남고 바이너리 교체가 멈춘다. 운영자가 아래 복구로 푼다.
  - 판본 고정(바이너리별 폴더, 계약 내장)과 자동 복구는 두지 않는다. 위 경우가 실제 문제로 보이면 그때 다룬다.
- build 폴더는 이제 실행에 쓰는 자료이므로 손으로 지우지 않는다. 밖에서 지워지면 다음 빌드가 다시 만들기 전까지 기본 계약이 없다. 그사이 엔진이 다시 시작하면 소스 프로젝트가 참가하지 못해 그 빌드도 오지 않으므로, 아래 복구가 필요하다.
- 복구(운영자, 엔진을 멈춘 상태에서 소스 프로젝트 루트에서): ① `git worktree list --porcelain`으로 `.theora/worktrees/build` 등록을 확인하고, 등록이 있으면 `git worktree unlock .theora/worktrees/build`(잠겨 있지 않으면 오류는 무시) 뒤 `git worktree remove --force --force .theora/worktrees/build` ② 남은 `.theora/worktrees/build` 폴더와 `.theora/worktrees/build.owner`를 지우고 `git worktree prune` ③ `git worktree add --detach .theora/worktrees/build <main head>`와 빈 `.theora/worktrees/build.owner`를 만든다 ④ `build/AGENTS.md`와 `build/roles/`가 있는지 확인하고 엔진을 다시 시작한다. 이 폴더는 엔진 소유이므로 ①·②의 강제 삭제가 사용자 변경을 지우지 않는다. DESIGN §15.4에 이 절차를 적는다.

확인 방법:

- 리뷰 전 필수: `TestRebuild`(core/engine)의 `RebuildPublication`이 모든 결과(성공·빌드 실패·버전 불일치 등)에서 빌드 뒤 `.theora/worktrees/build`가 남아 있고 그 head가 빌드 head인지 확인한다(지금은 남아 있지 않은지 확인한다). 같은 fixture에서 두 번째 빌드를 다른 head로 하면, 폴더 자체가 첫 빌드 뒤의 그 폴더와 같고, 첫 빌드 뒤 넣어 둔 head에 없는 파일이 사라지며, 두 번째 head의 내용(`AGENTS.md` 포함)을 가진다. 폴더 동일성은 첫 빌드 직후 `os.Open`으로 연 디렉터리의 `File.Stat` 결과와 두 번째 빌드 뒤 `os.Stat` 결과를 `os.SameFile`로 비교한다(Windows의 `os.Stat`은 파일 ID를 늦게 읽으므로 경로 Stat 두 번으로는 비교하지 않는다. 지우고 다시 만드는 구현은 이 비교가 실패하거나, Windows에서는 열린 핸들 때문에 삭제가 실패해 빌드가 실패한다). 맞추기가 실패하는 fake에서는 빌드가 실패하고 같은 폴더가 남는다(내용 보존은 단언하지 않는다). 폴더가 없고 `.owner`만 남은 경우에는 새로 만든 뒤 빌드가 성공한다.
- 리뷰 전 필수: `TestOwnedWorktree`(core/gitops)가 새 함수를 실제 git으로 확인한다. 엔진 소유 detached worktree는 다른 head로 바뀌고, 추적 파일 수정과 untracked·무시 파일이 모두 사라진다. `.owner`가 없거나 task 브랜치 worktree이거나 `.theora/worktrees` 바로 아래가 아니거나 head가 커밋 id가 아니면 거절하고 폴더를 바꾸지 않는다.
- 착륙 뒤 운영자 관측(evidence `.theora/evidence/build-keep/`): 아래 운영자 단계마다 기록한다.

운영자 단계(착륙 뒤):

1. 착륙 커밋의 재빌드는 아직 옛 코드가 하므로 그 바이너리도 소스를 모른다. 다음 제품 변경이 main에 착륙해 새 코드가 재빌드·교체한 뒤 진행한다.
2. `I:\project\igor-theora\.theora\worktrees\build`가 남아 있고 그 HEAD가 실행 중인 바이너리 revision(`theora status`의 엔진 줄)과 같은지 본다. 임시 폴더에서 새 바이너리로 임시 프로젝트를 `project add`해 설정의 `role_contracts`·`harness_contract`가 그 폴더의 `roles`·`AGENTS.md`인지 본 뒤 `project remove`한다.
3. 2가 맞으면 igor-theora·board-game 설정에서 `role_contracts`·`harness_contract`를 지워 기본값(build 폴더)을 따르게 한다. 그 전에는 지우지 않는다(소스를 모르는 바이너리에서는 빈 하네스로 실행이 멈춘다).
4. 엔진은 프로젝트에 참가할 때만 설정을 읽으므로 UI의 엔진 정지·시작(`POST /engine/stop`·`/engine/start`)으로 두 프로젝트를 다시 참가시킨다. 두 프로젝트가 running이고, 다음 agent run들의 `contracts` 로그 뒤에 `harness instructions skipped` WARN이 없는지 본다.

## 1. 부족한 것

1. 자동 재빌드가 빌드 뒤 build worktree를 지워 재빌드 바이너리가 소스 checkout을 잃는다(`Engine.buildBinary`의 마지막 `removeTaskTree`).
2. 같은 폴더를 다시 쓰는 수단이 없다. 지금 빌드 시작은 남은 폴더를 지우고 새로 만든다(`removeTaskTree` 뒤 `AddWorktree`). gitops에는 엔진 소유 detached worktree를 다른 head로 맞추는 함수가 없다(`Merge`가 integration worktree 안에서만 `checkout --detach`를 쓴다).
3. 문서·주석이 빌드 뒤 폴더를 지운다고 적거나 재빌드 바이너리를 소스 없는 빌드의 예로 든다: DESIGN §15.4 재빌드 절차 1·3단계, §11.1 `role_contracts`·`harness_contract` 기본("빌드 당시 checkout이 지금 없는 빌드(엔진 자동 재빌드의 임시 worktree)"), TESTS.md `Rebuild`, `config.checkoutOf` 위 주석("Automatic rebuilds compile in worktrees that are removed after the build."). §9.3은 `clean`으로 변경을 지우지 않는다고만 적어 엔진 소유 build 폴더를 맞추는 일이 들어갈 자리가 없다.

## 2. 설계

- gitops에 `CheckoutDetached(ctx, path, head)`를 둔다. `treePath`로 `.theora/worktrees` 바로 아래인지, `ownedTree(path, "")`로 엔진 소유 detached worktree인지(`.owner` 내용이 빈 값) 확인하고 head는 `commitID`로 검사한다. 그다음 그 worktree에서 `checkout --force --detach <head>`, `clean -ffdx`를 실행한다. 두 명령은 §9.2 표의 쓰기다.
- 엔진 `Git` 인터페이스에 이 함수를 더하고 fake git도 구현한다(fake는 폴더 자체를 지우지 않고 그 안의 내용만 그 커밋의 파일로 바꾼다).
- `Engine.buildBinary`: 폴더가 있고 `.owner`가 있으면 `CheckoutDetached`, 실패하면 그 오류로 빌드 실패(폴더를 지우거나 다시 만들지 않는다). 폴더가 없으면 `removeTaskTree`(남은 등록·`.owner` 정리) 뒤 `AddWorktree`. 폴더는 있는데 `.owner`가 없으면 엔진 소유가 아니므로 지우지 않고 빌드 실패다. 빌드·게시 뒤의 `removeTaskTree`를 지운다. 게시(`publishBuild`)와 정리 컨텍스트는 그대로다. 실패 기록·재시도 규칙은 바꾸지 않는다.
- §15.4 재빌드 절차를 "판정 head로 `.theora/worktrees/build`를 맞춘다(있으면 그 자리에서 맞추고 실패하면 빌드 실패, 없으면 새로 만든다). 엔진은 있는 폴더를 지우지 않으며 폴더는 재빌드 바이너리의 소스 checkout이 된다. 폴더 내용은 마지막으로 맞추기를 시도한 head이며 맞추기 실패는 섞인 내용을 남길 수 있다"로 고치고 §0의 복구 절차를 적는다.
- §11.1의 두 기본 규칙에서 "엔진 자동 재빌드의 임시 worktree" 예를 지우고, 재빌드 바이너리의 기본 경로가 소스 프로젝트의 build 폴더이며 그 내용이 마지막으로 빌드한 head임을 적는다.
- §9.3에 "엔진 소유 detached `build` worktree는 빌드 때 `checkout --force`·`clean -ffdx`로 판정 head에 맞춘다. 사용자 변경이 들어갈 자리가 아니다"를 더한다.
- TESTS.md `Rebuild` 문장에 "빌드 폴더를 남기고 다음 빌드가 같은 폴더를 새 head로 맞춘다"를 더한다. `checkoutOf` 위 주석을 "Without the compile-time source tree the defaults are empty or project-relative."처럼 지금 동작으로 고친다.

## 3. 하지 않는 것

- 소스 경로를 `-ldflags`로 바이너리에 넣지 않는다. 그 경로(`I:\project\igor-theora`)는 다른 브랜치에 있을 수 있어 내용이 main과 다를 수 있다.
- 바이너리별 계약 폴더·계약 내장·읽기 잠금은 두지 않는다(§0의 한계).
- 기존 프로젝트 설정 값을 코드로 옮기지 않는다. 운영자 단계로 끝낸다.

## 4. Task

### keep-build-tree

부족한 것 1–3. 변경 허용 경로:

- `core/engine/rebuild.go`
- `core/engine/types.go`
- `core/engine/fake_git_test.go`
- `core/engine/contract_rebuild_worker_test.go`
- `core/gitops/worktree.go`
- `core/gitops/smoke_test.go`
- `core/config/config.go`
- `docs/core/design/09-git.md`
- `docs/core/design/11-config.md`
- `docs/core/design/15-engine.md`
- `docs/core/TESTS.md`

읽을 절: DESIGN §7.7, §9.2, §9.3, §11.1, §15.4. 완료 조건: `TestRebuild`(core/engine)와 `TestOwnedWorktree`(core/gitops)가 통과한다. 생산 코드는 약 35줄로 본다.
