---
description: worktree 사이에서 Go 컴파일 캐시를 공유하려고 -trimpath와 링크 시점 계약 루트(BuildSourceRoot)를 분리한 구조, config.GoBuildArgs의 판정 규칙과 호출 경로
---

# worktree 빌드 캐시 공유 (`worktree-build-cache`)

설계는 `docs/design/worktree-build-cache.md`, 정본 문장은 `docs/core/design/11-config.md` §11.1과 `06-gate.md`·`07-agent.md`·`15-engine.md`, 테스트 계약은 `docs/core/TESTS.md`의 `GoBuildArgs`·`Rebuild`다. 이 위키는 테스트를 실행하지 않았고 설계도 시간·디스크 절감률을 약속하지 않으므로 효과 크기는 확인하지 못했다.

## 왜 이렇게 나누었나

Go는 소스의 절대 경로가 다르면 같은 소스도 다른 컴파일 산출물로 본다. worktree마다 경로가 달라 같은 패키지를 반복해서 컴파일했고, Theora 바이너리는 또 `runtime.Caller`가 알려 주는 컴파일 경로로 자기 소스 checkout의 `roles/`·`AGENTS.md`를 찾았다. 그래서 컴파일 식별과 계약 출처가 같은 절대 경로에 묶여 있었다. 현재는 둘을 나눈다.

- 컴파일에는 `-trimpath`를 써서 경로를 산출물에서 뺀다. 같은 소스·Go 버전·빌드 조건이면 기존 `GOCACHE`를 그대로 공유한다. 소스나 빌드 의미가 다르면 Go가 다시 구별한다.
- 계약 루트는 링크 시점 문자열 `-X …/core/config.BuildSourceRoot=<실제 checkout>`으로 넣는다. 컴파일 상수나 생성 파일로 넣으면 캐시가 다시 경로별로 갈라지므로 링커 `-X`만 쓴다.

하지 않기로 한 것: 캐시 삭제·이동·상한·정리, 새 캐시 위치·서버·설정 파일, 범용 build wrapper나 shell 래퍼, 임의 스크립트 안의 Go 명령 추적, 테스트 생략·timeout 확대. 계약 파일 경로·우선순위·내장 계약 대체·개발 빌드(미주입)의 기존 동작은 보존한다.

## 계약 루트: `core/config/contracts.go`

`BuildSourceRoot`(초기화되지 않은 `string`)가 비어 있지 않으면 `sourceCheckout`이 그 값을 먼저 쓴다. 절대 경로만 인정하고 `filepath.Clean`한다. 상대 값은 유효한 소스 루트가 아니므로 빈 문자열을 돌려주고, 이어지는 `contractsRoot`가 기존대로 홈의 내장 계약 게시본(`<home>/contracts/<digest>`)으로 간다. 비어 있으면 기존 `runtime.Caller` 탐색(`checkoutOf`)이다. 소스 계약이 완전한지 판정(`completeContracts`)하고 불완전하면 내장 계약을 게시하는 일은 `contractsRoot`가 계속 소유한다. `DefaultRoles`·`DefaultHarness`가 같은 `sourceCheckout`을 쓰므로 두 계약은 같은 출처다. 대상 프로젝트의 cwd나 AGENTS.md를 새 출처로 삼지 않는다. 검사는 `core/config/bundled_contracts_test.go`·`contracts_test.go`가 `BuildSourceRoot`를 직접 바꾸어 한다.

## 명령 준비: `config.GoBuildArgs` (`core/config/go_build.go`)

`GoBuildArgs(dir, argv, env)`는 호출자가 넘긴 실행 디렉터리·argv·자식이 받을 전체 환경으로 준비된 argv 또는 오류만 돌려준다. config는 프로세스를 실행하지 않고, 호출자의 argv 슬라이스도 바꾸지 않는다(`TestGoBuildArgs`가 선언 불변과 반복 준비의 비중복을 모든 행에 단언한다).

대상 판정과 보존 규칙:

- `argv[0]`이 `go`/`go.exe`이고 실제 모듈 루트의 `go.mod`가 `github.com/almightie0214/igor-theora`(`goModule`)일 때만 바꾼다. 모듈 이름 판정은 공개 `IsTheoraModule`(따옴표 module 포함)이며 `goModuleRoot`가 symlink를 풀고 위로 올라가며 가장 가까운 `go.mod`를 읽어 이를 쓴다. 호스트의 Theora 저장소 규칙 판정도 같은 함수를 재사용한다([[roles-and-agent-loop]]). 다른 모듈·비Go 명령은 원본 그대로다.
- `build`·`test`·`run`·`vet`와, 컴파일 산출물을 요구하는 `list`(`-export`·`-compiled`가 켜진 경우, `goCompiles`)만 대상이다. `go env`·`version` 등은 그대로 둔다.
- `-C`는 하위 명령 앞이나 바로 뒤에 올 수 있다. `goBuildCommand`가 두 위치의 `-C dir`/`-C=dir`를 같은 `goBuildDir`로 해석해 명령 위치·옵션 시작 위치·실제 디렉터리를 돌려준다. 상대 `-C`는 직전 디렉터리 기준이며(`goInDir`) 비어 있거나 값이 없으면 오류다. 준비된 옵션은 `-C` 뒤(`argv[:start]` 다음)에 놓여 이동 옵션이 먼저 남는다.
- 조합 결과는 `-trimpath`(명시돼 있지 않을 때)와 `-ldflags=<기존 값 + -X BuildSourceRoot=<root>>`다. 기존 `-ldflags`의 `-X …BuildRevision=…` 등 다른 링크 옵션, 분리·등호 형식, 공백 경로를 보존한다(`goLinkArgs`·`goRootLink`·`goWords`). 패키지 인자·`-run`·`-count`·`-timeout`·`-race`·tags·`-o`는 건드리지 않는다. `-args`·`--`·`go run`의 프로그램 인자 뒤는 읽지 않는다.
- 상속 옵션은 지우지 않는다. `goBuildDefaults`가 `env`의 `GOFLAGS`, 없으면 `GOENV` 파일(또는 기본 사용자 설정 `go/env`)의 `GOFLAGS`를 읽고(`HOME` 등이 부모와 다르면 위치를 확정할 수 없어 오류), 그 옵션의 `-ldflags`·`-trimpath`를 새 조합에 반영한다.
- 안전하게 조합할 수 없으면 명시 오류로 빌드를 중단한다: 명시·상속 `-trimpath=false`, 이미 다른 값으로 지정된 `BuildSourceRoot`(`Go BuildSourceRoot conflicts with command directory`), 파싱 실패, 두 종류 따옴표를 모두 포함한 링커 인자, 불확정 `-C`. 경로를 비워 성공시키거나 사용자 옵션을 지워 진행하지 않는다.
- 같은 준비를 두 번 거쳐도 `BuildSourceRoot`가 한 번만 있다(이미 같은 root가 있으면 그대로 둔다).

`list`의 컴파일 여부는 순서가 중요하다. 상속 `GOFLAGS`를 먼저 적용하고 명시 argv가 덮어쓴 최종 `-export`·`-compiled` 값으로 `goCompiles`를 부른다. 명시 `false`로 끈 list는 원문을 반환한다. 이 순서를 명시 argv만으로 먼저 확정하면 `GOFLAGS`로 컴파일을 요청한 list가 준비를 우회한다 ([[review-lessons]]).

## 호출 경로

모든 소유 경로가 같은 함수를 부른다. 경로별 특수 파서나 예외는 없다.

| 경로 | 호출 위치 | 계약 루트가 되는 checkout |
| --- | --- | --- |
| 구현자 등 관리형 직접 `run` | `core/agent/task_command.go`의 `spec.Worktree`, 권한 판정 뒤 실행 전 | 그 Task worktree |
| 후보·병합 gate, Task checks, 2a base/candidate | `core/engine/gate_run.go`의 `prepareGateInput`·`prepareGateCommands` | 명령별 `CommandOptions.Dir`가 있으면 그 디렉터리, 없으면 gate root |
| native `theora gate` | `cmd/theora/gate.go`의 `runNativeGate`(affected 명령과 각 gate 명령) | 지정 프로젝트 |
| 자동 재빌드 | `core/engine/rebuild.go`의 `buildCommands` | 기존 `.theora/worktrees/build` |
| 수동 개발 빌드 | `docs/core/OPERATOR-BRIEF.md`의 명시 플래그 안내 | 그때 빌드하는 checkout |

- gate는 원래 argv로 영향 패키지 선택과 Task checks 포함 관계를 먼저 계획하고(`opts.Plan`), 계획이 돌려준 최종 명령에 다시 `prepareGateCommands`를 적용한다. 그래서 [[gate-reuse-and-task-checks]]의 중복 검사 제거와 이전 round 통과 패키지 재사용이 새 옵션 때문에 꺼지지 않는다. `GOFLAGS`·저장 Go 설정이 있으면 합치기를 거부하는 기존 보수적 판정(`goDefaultsKnown`)도 그대로다. 실행한 명령 기록은 준비된 실제 argv이고 합친 checks의 원래 argv와는 구별된다.
- 재빌드는 `-o <bin>.build`와 `BuildRevision` 링크를 유지한 채 `-trimpath`와 build checkout의 루트 링크를 더한다. 준비 오류는 빌드 실패다 ([[engine-process]]).
- `core/gate`는 언어를 모르는 실행기로 남는다. Go 모듈 판정과 argv 재작성은 gate에 넣지 않고 호출부(agent·engine·CLI)가 준비한 argv를 넘긴다. 이 때문에 의존 방향에 `agent → config`가 "직접 Go 명령의 `GoBuildArgs` 준비" 한 용도로만 추가됐다(`docs/core/design/02-dependencies.md`, `core/policy/source_contract_test.go`와 `contracts_test.go`의 `agent_config` 사례). 루트 패키지의 소스 계약은 계속 config만 import한다 ([[repo-map]]).

## 검증 위치

- `TestGoBuildArgs`(`core/config/go_build_test.go`): Theora/다른 모듈·비Go·비컴파일 명령, `-C` 앞/직후·상대·등호·다른 checkout·모듈 경계, list의 환경·저장 GOFLAGS·명시값 우선순위, 링크 보존·충돌 오류, 반복 준비, 저장 설정 파일 불변.
- `TestGoBuildPaths`(`core/agent/boundary_test.go`): 임시 폴더 두 개(공백 경로 포함)에 같은 소스 fixture를 두고 준비된 명령으로 실제 빌드한다. 같은 소스의 `go list -export` 산출물이 같고, 소스를 바꾸면 구별되며, 각 바이너리가 자기 `roles/`·`AGENTS.md`를 읽고, 계약이 빠지면 내장 계약을 쓴다. 속도·용량은 재지 않는다. 실제 프로세스를 띄우는 테스트 파일 목록은 늘리지 않았다.
- 경로별 연결은 기존 `RunTool`(`core/agent/contract_run_tool_test.go`), `GateChecks`·`GateCommand`(`core/engine/contract_gate_checks_test.go`, `cmd/theora/gate_build_test.go`), `Rebuild` 계약이 맡는다.

## 정책 검사의 `-trimpath` 후속

`-trimpath` 테스트 바이너리에는 기본 GOROOT가 없어 `core/policy`의 표준 import·시간 상수 검사가 영향을 받았다. 이를 `policyToolchainRoot`가 테스트 PATH 첫 `GOROOT/bin`에서 루트를 확인하도록 고쳤다. 자세한 내용은 [[gate-and-quality-rules]]의 "정책 검사의 도구체인 루트"에 있다.

## 확인하지 못한 것

- 실제 운영에서 캐시 재사용으로 얻은 시간·용량 이득과 자동 재빌드 뒤 바이너리의 계약 경로 관찰은 하지 못했다. 설계가 인용한 진단 수치(캐시 크기·worktree 경로 수)는 약속이 아니라 당시 관측이다.
- `-trimpath` 때문에 stack trace의 파일명이 모듈 경로로 보일 수 있다. 계약 탐색은 주입 루트를 쓴다.
- 설계의 `go -C`·옵션 형식 판정 전체를 줄 단위로 대조하지는 않았고 코드와 `TESTS.md`로 확인한 범위만 적었다.
