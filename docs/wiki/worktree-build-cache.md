---
description: worktree 사이에서 Go 컴파일 캐시를 공유하려고 gate 환경의 GOFLAGS 기본값 -trimpath와 재빌드 링크 시점 계약 루트(BuildSourceRoot)를 분리한 구조와 호출 경로
---

# worktree 빌드 캐시 공유 (`worktree-build-cache`, `go-build-env`)

처음 설계는 `docs/design/worktree-build-cache.md`였고 현재 모양은 정리 Goal `cleanup-engine`의 `go-build-env`가 만들었다. 정본 문장은 `docs/core/design/11-config.md` §11.1과 `06-gate.md`·`07-agent.md`·`15-engine.md`, 테스트 계약은 `docs/core/TESTS.md`다. 이 위키는 테스트를 실행하지 않았고 설계도 시간·디스크 절감률을 약속하지 않으므로 효과 크기는 확인하지 못했다. `docs/design/cleanup-engine.md`는 저장소에서 읽지 못해 아래는 현재 코드에서 확인한 사실이다.

## 왜 이렇게 나누었나

Go는 소스의 절대 경로가 다르면 같은 소스도 다른 컴파일 산출물로 본다. worktree마다 경로가 달라 같은 패키지를 반복해서 컴파일했고, Theora 바이너리는 또 `runtime.Caller`가 알려 주는 컴파일 경로로 자기 소스 checkout의 `roles/`·`AGENTS.md`를 찾았다. 그래서 컴파일 식별과 계약 출처가 같은 절대 경로에 묶여 있었다. 현재는 둘을 나눈다.

- **컴파일 쪽은 환경 기본값 하나다.** 자식 프로세스 환경을 만드는 `gate.Environment`가 `GOFLAGS`를 `-trimpath`로 채운다. 경로를 산출물에서 빼므로 같은 소스·Go 버전·빌드 조건이면 기존 `GOCACHE`를 그대로 공유하고, 소스나 빌드 의미가 다르면 Go가 다시 구별한다.
- **계약 루트는 자동 재빌드에서만 링크 시점 문자열로 넣는다.** `-X …/core/config.BuildSourceRoot=<빌드 checkout>`이다. 컴파일 상수나 생성 파일로 넣으면 캐시가 다시 경로별로 갈라지므로 링커 `-X`만 쓴다.

하지 않기로 한 것: 캐시 삭제·이동·상한·정리, 새 캐시 위치·서버·설정 파일, 범용 build wrapper나 shell 래퍼, 임의 스크립트 안의 Go 명령 추적, 테스트 생략·timeout 확대, 그리고 호출부마다 Go 명령 argv를 다시 쓰는 준비 함수다. 이전에는 `config.GoBuildArgs`가 Theora 모듈의 직접 `build`·`test`·`run`·`vet`·컴파일 `list`를 골라 `-trimpath`와 루트 링크를 argv에 조합했고 `-C`·`GOFLAGS`·충돌 오류 규칙과 `agent → config` 의존이 따라왔다. 이 함수와 호출이 모두 지워졌고(저장소 전체 검색에서 `GoBuildArgs`가 코드에 남지 않음) 위 환경 기본값 한 곳이 같은 목적을 맡는다. 계약 파일 경로·우선순위·내장 계약 대체의 기존 동작은 그대로다.

## 컴파일: `gate.Environment`의 `GOFLAGS` 기본값 (`core/gate/gate.go`)

`Environment(overrides)`는 닫힌 이름 목록(`GOPATH GOCACHE GOMODCACHE GOFLAGS GOTOOLCHAIN GOPROXY …`)만 자식에게 넘긴다. 각 이름은 호출자 `overrides` → 호스트 환경 순으로 값을 찾고, `GOFLAGS`만 둘 다 없을 때 `-trimpath`를 넣는다. 값이 있으면 빈 문자열도 존중한다. 호스트가 `GOFLAGS=-race`를 두었거나 호출자가 `GOFLAGS=""`를 명시하면 기본값이 끼어들지 않는다. 이 다섯 경우(없음·호스트 값·빈 호스트 값·호출자 값·빈 호출자 값)를 `core/gate/contracts_test.go`의 `checkGoFlagsDefault`(`TestGateEnvironment`의 `GOFLAGS default`)가 고정한다.

`gate.Run`이 만드는 모든 명령이 이 함수를 지나므로 호출 경로마다 특수 코드가 없다.

| 경로 | 위치 | 비고 |
| --- | --- | --- |
| 구현자 등 관리형 직접 `run` | `core/agent/task_command.go`의 `runTool` → `runCommandTool` | argv는 그대로, `TaskEnv` 환경(`core/gate/task_env.go`)도 `Environment`를 거침 |
| 후보·병합 gate, Task checks, 2a base/candidate | `core/engine/gate_run.go` | 명령별 `CommandOptions`, argv 재작성 없음 |
| native `theora gate` | `cmd/theora/gate.go`의 `runNativeGate` | 같은 실행기 |

`core/gate`는 언어를 모르는 실행기로 남고 Go 모듈 판정이나 argv 재작성이 없다. 그래서 `core/agent`는 `core/config`를 import하지 않는다. 의존 방향표 `allowedCoreImport`(`core/policy/source_contract_test.go`)의 `core/agent` 허용 목록은 `codex`·`gate`·`gitops`이고 `contracts_test.go`의 `agent_config` 사례는 `forbidden import`를 기대한다.

gate의 Task checks 편입 판정(`goDefaultsKnown`, `core/engine/gate_checks.go`)은 이 기본값과 맞물린다. 환경의 `GOFLAGS`가 비어 있거나 정확히 `-trimpath`면 기본값 상태로 보고, 다른 값이면 합치기를 거부하는 기존 보수적 규칙이다 ([[gate-reuse-and-task-checks]]).

## 계약 루트: `core/config/contracts.go`

`BuildSourceRoot`(초기화되지 않은 `string`)가 비어 있지 않으면 `sourceCheckout`이 그 값을 먼저 쓴다. 절대 경로만 인정하고 `filepath.Clean`한다. 상대 값은 유효한 소스 루트가 아니므로 빈 문자열을 돌려주고, 이어지는 `contractsRoot`가 홈의 내장 계약 게시본(`<home>/contracts/<digest>`)으로 간다. 비어 있으면 `runtime.Caller` 탐색(`checkoutOf`)이며 이 함수는 절대 경로가 아니면 빈 문자열을 돌려준다. 소스 계약이 완전한지 판정(`completeContracts`)하고 불완전하면 내장 계약을 게시하는 일은 `contractsRoot`가 소유한다. `DefaultRoles`·`DefaultHarness`가 같은 `sourceCheckout`을 쓰므로 두 계약은 같은 출처다. 대상 프로젝트의 cwd나 AGENTS.md를 새 출처로 삼지 않는다. 검사는 `core/config/bundled_contracts_test.go`·`contracts_test.go`가 `BuildSourceRoot`를 직접 바꾸어 한다.

`-trimpath`로 컴파일한 바이너리는 `runtime.Caller`가 절대 경로를 주지 않을 것으로 읽히므로 gate 등이 만든 바이너리는 루트 링크가 없으면 내장 계약 게시본으로 간다. 이 추론은 코드 읽기에서 따라간 결과이고 실제 `-trimpath` 바이너리로 확인하지 못했다.

## 자동 재빌드: 고정 argv (`core/engine/rebuild.go`)

`buildCommands`는 빌드 worktree(`.theora/worktrees/build`)의 실제 경로(`filepath.EvalSymlinks`)를 구해 다음 argv를 직접 만든다: `go build -trimpath -o <bin>.build -ldflags "-X …/core/engine.BuildRevision=<head> -X \"…/core/config.BuildSourceRoot=<root>\"" ./cmd/theora`. 이어 `<bin>.build version` 출력에 head가 있어야 한다. 이 argv는 어떤 준비 함수도 거치지 않으므로 `-trimpath`와 루트 링크가 호출부에 직접 적혀 있다. 이 경로만이 `BuildSourceRoot`를 링크한다. 준비 오류라는 개념이 없어졌고 빌드 실패는 명령 실패나 `version` 불일치뿐이다 ([[engine-process]]). `core/engine/contract_rebuild_worker_test.go`가 기대 argv와 `checkPreparedArgv`(`contract_gate_checks_test.go`)로 `-trimpath`·루트 링크 한 번을 단언한다.

## 검증 위치

- `TestGateEnvironment`(`core/gate/contracts_test.go`): 닫힌 이름 목록, 호출자 덮어쓰기, `GOFLAGS` 기본값 다섯 경우.
- `TestIsTheoraModule`(`core/config/go_build_test.go`): `go.mod` 내용이 Theora module인지의 판정(따옴표 module·다른 module·module 줄 없음). `core/config/go_build.go`에는 이 함수와 상수 `goModule`만 남았고 파일 이름만 옛 역할을 닮았다. 호스트의 Theora 저장소 규칙 판정이 같은 함수를 쓴다([[roles-and-agent-loop]]).
- `contract_gate_checks_test.go`의 `checkInheritedGoFlags`·`checkSavedGoFlags`: 상속·저장된 Go 설정이 있으면 Task checks를 합치지 않는다.
- 재빌드 argv: `contract_rebuild_worker_test.go` (`Rebuild` 계약).

## 확인하지 못한 것

- 실제 운영에서 캐시 재사용으로 얻은 시간·용량 이득과 자동 재빌드 뒤 바이너리의 계약 경로 관찰은 하지 못했다.
- `-trimpath` 때문에 stack trace의 파일명이 모듈 경로로 보일 수 있다. 재빌드 바이너리의 계약 탐색은 주입 루트를 쓴다.
- `GoBuildArgs`가 있던 시절의 `TestGoBuildPaths`(두 임시 폴더에서 같은 소스를 빌드해 산출물 동일성을 보던 검사)는 `core/agent/boundary_test.go`에서 검색되지 않는다. 같은 소스·다른 경로의 캐시 공유를 직접 단언하는 테스트가 지금 있는지는 확인하지 못했다.
- 정책 검사의 `-trimpath` 후속(`policyToolchainRoot`)은 [[gate-and-quality-rules]]의 "정책 검사의 도구체인 루트"에 있다.
