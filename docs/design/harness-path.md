# 하네스 파일이 없으면 run이 시작하지 않는다 (harness-path)

_revision 2 (2026-10-21): r1 반영 — 새 오류를 설정 오류(exit 2)로 분류, `rolesFromSource` 분리, 프로젝트 override 행과 `harness_file` 의미, `project add` 결과, -trimpath 근거 수정._

## 0. 결과

사용자 요청(2026-10-21): "코드 고치는 Goal도 설계해줘." 계기: run.log에 2026-10-15 04:27부터 모든 agent run(implementer·reviewer·designer)에 `harness instructions skipped` WARN이 찍혔다(2026-10-21 17시 기준 1,433건). 이유는 둘이 겹친 것이다.

1. `config.DefaultHarness()`·`DefaultRoles()`는 `sourceCheckout()`이 `runtime.Caller(0)`로 얻은 **컴파일 시점** 소스 경로에서 checkout 루트를 만든다. 자동 재빌드(`core/engine/rebuild.go` `buildBinary`)는 `.theora/worktrees/build`에 worktree를 만들어 빌드하고 곧 지우므로, 재빌드한 모든 바이너리의 기본 하네스 경로는 존재하지 않는 `<project>/.theora/worktrees/build/AGENTS.md`다. 이 저장소의 `theora.json`에는 `project.harness_contract`가 없어(2026-10-21에 사용자가 추가) 이 기본값이 쓰였다. G-164 project-add의 harness-contract Task(commit 939c954a, 2026-10-15 04:17)가 이 출처 규칙을 들여온 뒤 첫 재빌드 교체(04:26) 직후부터다.
2. 그 경로가 없어도 아무것도 멈추지 않는다. run 시작의 `logContractSources`(`cmd/theora/run.go`)는 경로가 **빈 문자열**일 때만 `project.harness_contract를 적어라`로 거부하고, agent run의 `readRepositoryInstructions`(`core/agent/skills.go`)는 출처가 "project"일 때만 오류이고 출처 "theora"는 WARN 뒤 하네스 없이 진행한다(§12.1에 그렇게 적혀 있다).

결과로 바꿀 것:

- **기본 경로는 실제로 있는 checkout만 가리킨다.** `sourceCheckout()`이 만든 루트가 존재하는 디렉터리가 아니면 빈 값이다. 그러면 `DefaultHarness()`는 빈 값(§11 "소스 경로가 없는 빌드"와 같은 취급), `DefaultRoles()`는 지금처럼 `<project>/roles`다. 재빌드 바이너리가 `theora.json`에서 키를 생략한 프로젝트를 돌리면 기존 `project.harness_contract를 적어라` 거부가 실제로 걸린다.
- **선택된 Theora 하네스 파일을 읽을 수 없으면 run이 시작하지 않는다.** `logContractSources`가 출처 "theora"(프로젝트 `.theora/AGENTS.md`가 없을 때)이고 경로가 비어 있지 않으면 그 파일이 일반 파일이고 열리는지 보고, 아니면 `project.harness_contract 파일을 읽을 수 없다: <경로>: <원인>`으로 끝낸다. 이 오류는 `errRunHarnessMissing`처럼 설정 오류라 `runConfigurationError`가 참이고 자식은 exit 2(부모가 재시도하지 않는다). 프로젝트 `.theora/AGENTS.md`가 있으면(출처 "project") 설정 경로는 보지 않고 그 파일의 검사는 지금처럼 `ContractPath`가 한다. run 중에 파일이 사라지는 경우의 per-run WARN(§12.1)은 그대로 둔다.
- 재빌드 명령에 `-trimpath`를 더하는 것(§15.4 §2항)은 하지 않는다: 재빌드 바이너리에서는 같은 효과(빈 기본값)를 내지만 크래시 덤프의 절대 소스 경로를 잃고, 존재 확인은 어차피 필요하다(사용자가 다른 checkout에서 빌드한 뒤 지운 경우). 재빌드가 checkout 경로를 `-ldflags -X`로 박아 기본값을 **맞게** 만드는 것도 하지 않는다: 이 저장소는 키를 명시했고, 다른 프로젝트는 §11대로 키를 적는다. 필요가 생기면 그때 설계한다.
- `project add`의 결과: `initialize`(`cmd/theora/project.go`)는 `Default(project, DefaultRoles(cwd))`를 그대로 저장하므로, 빌드 당시 checkout이 없는 바이너리로 추가한 프로젝트의 설정은 `harness_contract: ""`와 `role_contracts: <명령을 실행한 디렉터리>/roles`가 된다. 그 프로젝트의 run은 키를 적거나 `.theora/AGENTS.md`를 두기 전까지 `project.harness_contract를 적어라`로 시작하지 않는다. §11이 이미 "소스 경로가 없는 빌드"에 같은 결과를 적고 있고, 지워진 worktree 경로를 조용히 저장하는 지금보다 낫다. `project add`의 기본값 산출은 이 Goal에서 바꾸지 않는다.
- 확인:
  1. `go test ./core/config -run '^TestHarnessConfiguration$' -count=1` exit 0. 표에 `core/config/config.go`가 있는 임시 checkout 루트는 `checkoutOf`가 그대로 돌려주고, 없는 디렉터리와 상대 경로는 빈 값이며, `rolesFromSource(project, "")`가 `<project>/roles`이고 `rolesFromSource(project, root)`가 `<root>/roles`이며, `harnessFromSource("")`가 빈 값인 경우가 있다.
  2. `go test ./cmd/theora -run '^TestEngineParent$' -count=1` exit 0. 표에 선택된 Theora 하네스 경로가 없는 파일·디렉터리이면 `logContractSources`가 경로가 든 오류를 돌려주고 `runConfigurationError`가 참이며, 읽을 수 있는 파일이면 nil이고 로그에 `harness=theora`와 그 경로의 `harness_file`이 남고, 프로젝트 `.theora/AGENTS.md`가 있으면 설정 경로가 없는 파일이어도 nil이고 `harness=project`·`harness_file`이 프로젝트 파일이며, 빈 경로에 프로젝트 파일도 없으면 `errRunHarnessMissing`인 경우가 있다.
  3. 착륙·재빌드 뒤 새 run의 run.log에 `harness instructions skipped`가 없고 `contracts … harness=theora`만 남는다(운영자 확인, gate 아님).
  4. 전체 검사는 gate가 한다.

## 1. 부족한 것

- `core/config/config.go` `sourceCheckout()`: 존재 확인이 없다. 테스트 가능한 순수 함수가 없어 `runtime.Caller` 결과를 주입할 수 없고, `DefaultRoles`의 빈 루트 분기도 컴파일 경로에 묶여 있어 검사할 수 없다.
- `cmd/theora/run.go` `logContractSources()`: 빈 경로만 거부한다. 테스트가 없다(TESTS.md의 어느 계약에도 run 시작 하네스 검사가 없고 `errRunHarnessMissing`의 exit 2 분류도 검사되지 않는다).
- DESIGN §11(`11-config.md` 25·27행): "소스 절대 경로를 제거한 빌드"만 빈 값으로 적는다. §12.1(`12-roles.md` 13행 둘째 글머리): 설정된 Theora 하네스의 읽기 오류를 생략으로만 적는다. TESTS.md `HarnessConfiguration`·`EngineParent` 문장에 이 검사가 없다.

## 2. Task

**`checkout-stat` — 기본 하네스 경로를 확인하고 없는 하네스에 run을 거부한다** — §0 전부.

- `core/config/config.go`: `sourceCheckout()`을 `checkoutOf(source string) string`(절대 경로가 아니면 빈 값, `filepath.Dir(source)/../..`를 Clean한 뒤 `os.Stat`이 디렉터리가 아니면 빈 값)로 나누고 `sourceCheckout()`은 `runtime.Caller(0)`의 결과를 넘긴다. `DefaultRoles(project)`는 `rolesFromSource(project, sourceCheckout())`(루트가 비면 `<project>/roles`, 아니면 `<root>/roles`)를 부르고 `DefaultHarness()`는 지금처럼 `harnessFromSource(sourceCheckout())`다. 주석은 "컴파일 시점 경로는 지워진 빌드 worktree일 수 있다"를 한 줄로 적는다.
- `cmd/theora/run.go`: `var errRunHarnessUnreadable = errors.New("project.harness_contract 파일을 읽을 수 없다")`를 `errRunHarnessMissing` 옆에 두고 `runConfigurationError`에 더한다(`main.go`는 고치지 않는다). `logContractSources`는 `sources["harness"] == "theora"`이고 `project.HarnessContract != ""`이면 `os.Stat`으로 일반 파일인지 보고 `os.Open`·`Close`로 열리는지 본다. 실패는 `fmt.Errorf("%w: %s: %v", errRunHarnessUnreadable, path, err)`이며 `errRunHarnessMissing`과 같은 자리에서 돌려준다. 로그 `contracts` 속성에 `harness_file`로 선택된 파일(출처 "project"면 `<project>/.theora/AGENTS.md`, "theora"면 설정 경로)을 더한다.
- `core/config/contracts_test.go`: `TestHarnessConfiguration`에 `ConfigDefaultPathsRequireCheckout` 검사를 더한다. 임시 디렉터리에 `core/config/config.go`를 만든 뒤 그 파일 경로로 `checkoutOf`가 루트를 돌려주고, 없는 경로·상대 경로는 빈 값이며, `rolesFromSource(project, "")`가 `<project>/roles`, `rolesFromSource(project, root)`가 `<root>/roles`, `harnessFromSource("")`가 빈 값인 표.
- `cmd/theora/contracts_test.go`: `TestEngineParent`에 `RunHarnessFile` 검사를 더한다. 임시 프로젝트에서 `logContractSources(config.Project{Path, RoleContracts: <빈 임시 roles 디렉터리>, HarnessContract: <값>}, logger)`를 표로 부른다(로그는 버퍼 handler로 받는다): 없는 파일 → 오류에 경로 포함·`runConfigurationError` 참, 디렉터리 → 같음, 읽을 수 있는 파일 → nil·로그 `harness=theora`·`harness_file=<경로>`, 프로젝트 `.theora/AGENTS.md` 있음 + 설정 경로 없는 파일 → nil·`harness=project`·`harness_file=<프로젝트 파일>`, 빈 값·프로젝트 파일 없음 → `errRunHarnessMissing`. `ContractSources`는 역할 디렉터리의 존재를 보지 않으므로 빈 roles 디렉터리로 된다.
- `docs/core/design/11-config.md` 25행: `project.role_contracts` 문장을 "소스 절대 경로를 제거한 빌드와 빌드 당시 checkout이 지금 없는 빌드(엔진 자동 재빌드의 임시 worktree)는 `Parse` 기본이 프로젝트의 `roles/`, `project add`가 명령을 실행한 디렉터리의 `roles/`다"로. 27행: `DefaultHarness()` 문장에 같은 조건으로 빈 값, 그리고 "run 시작에 harness 경로도 프로젝트 파일도 없거나, 프로젝트 파일이 없어 선택된 설정 harness 파일이 일반 파일이 아니거나 읽을 수 없으면 설정 오류로 실패한다(자식 exit 2)"로 고친다.
- `docs/core/design/12-roles.md` 13행 둘째 글머리: "설정된 Theora 하네스의 읽기 오류도 생략하지만" 앞에 "run 시작이 설정된 하네스 파일을 검사하므로(§11)" 를 두어 per-run 생략이 실행 중 사라진 경우임을 적는다.
- `docs/core/TESTS.md`: `HarnessConfiguration` 문장에 "기본 경로는 존재하는 소스 checkout만 가리키며"를, `EngineParent` 문장에 "선택된 Theora 하네스 파일을 읽을 수 없으면 설정 오류로 시작하지 않고"를 더한다.
- 변경 허용 경로: `core/config/config.go`, `core/config/contracts_test.go`, `cmd/theora/run.go`, `cmd/theora/contracts_test.go`, `docs/core/design/11-config.md`, `docs/core/design/12-roles.md`, `docs/core/TESTS.md`.
- 리뷰 전 필수 검사: `go test ./core/config -run '^TestHarnessConfiguration$' -count=1`, `go test ./cmd/theora -run '^TestEngineParent$' -count=1`. 전체 검사는 gate가 한다.
- 읽을 DESIGN 절: §11 설정(`project.*` 기본값), §12.1 출처와 대체, §15.4 재빌드(빌드 worktree 수명), §3.3 테스트 규칙.

## 3. 착륙 뒤 운영자 확인

- 재빌드 뒤 run.log의 `contracts` 줄에 `harness_file=I:\project\igor-theora\AGENTS.md`가 있고 이후 run에 `harness instructions skipped`가 없다.
- 이 저장소 `theora.json`의 `project.harness_contract`는 2026-10-21에 추가했다(백업 `theora.json.bak-pre-harness-20261021`). 지우면 run이 `project.harness_contract를 적어라`로 시작하지 않는 것이 맞는 동작이다.
