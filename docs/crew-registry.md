# Crew identity와 순수 설정 검증

이 문서는 Crew의 현재 public 설정 경계와 검증 evidence를 설명한다. 저장, admission snapshot, Tool 권한 집행과 실행은 이 경계에서 수행하지 않는다. 역할 의미는 [Agent와 Studio Runtime](agents-and-runtime.md#role과-agent), 실행 성향은 [예산 정책](agent-run-budget.md#9-role별-기본-성향)을 따른다.

## Public boundary

[`internal/crew/registry.go`](../internal/crew/registry.go)의 `Registry`는 `Role`, `Agent`, `AgentProfile` 목록을 가진 caller-owned 값이다. `RoleID`, `AgentID`, `ProfileID`는 각각 별도 identity namespace다. 동일 Role에 여러 Agent와 Profile을 연결할 수 있고 한 Agent에 여러 Profile을 연결할 수 있다.

`ValidateRegistry(Registry) error`는 입력 순서대로 첫 오류를 반환한다. 빈 identity, 공백·control character, 종류별 중복 identity, 없는 reference, Agent/Profile Role 불일치, Role/Profile output 불일치, 알 수 없는 output·실행 성향과 중복·빈 capability를 거부한다. 입력을 정규화하거나 수정하지 않는다. 빈 registry는 허용한다.

`DefaultRoles()`는 매번 독립된 값과 capability slice를 반환한다.

| RoleID | OutputContract | ExecutionTendency |
| --- | --- | --- |
| `implementer` | `implementation_result` | `continuous` |
| `reviewer` | `findings_and_verdict` | `deep` |
| `fixer` | `revised_artifact` | `continuous` |

세 기본 Role은 `tool_call`, `structured_output` model capability를 요구한다. Profile의 `RequiredCapabilities`는 Role 요구사항에 추가되는 요구이며 대체 목록이나 Tool grant가 아니다. 실제 model 지원 여부는 Studio catalog 소비 시 확인한다. `interactive`, `deep`, `continuous`, `bounded`는 정책 입력이다. `bounded`도 숫자 cap을 만들지 않으며 실제 제한과 provenance 검증은 admission의 책임이다.

소비 예시:

```go
registry := crew.Registry{
    Roles: crew.DefaultRoles(),
    Agents: []crew.Agent{{ID: "general-reviewer", Role: crew.RoleReviewer}},
    Profiles: []crew.AgentProfile{{
        ID: "general-review", Agent: "general-reviewer", Role: crew.RoleReviewer,
        Output: crew.OutputReview, Tendency: crew.TendencyDeep,
    }},
}
err := crew.ValidateRegistry(registry)
```

## 구현 evidence와 후속 경계

- Task: `M4-T01`; base/head at implementation: `0ae0bbb8d376070ee94208fc057a8ccc4f40f0e2`. Worker는 commit하지 않으므로 최종 tree identity는 relay가 기록한다.
- 변경 경로: `internal/crew/registry.go`, `internal/crew/registry_test.go`, 이 문서.
- Windows native focused RED: `go test ./internal/crew` — public symbol 미정의로 exit 1. 구현 후 동일 command exit 0.
- Windows native GREEN: `go test ./...`, `go vet ./...`, `gofmt -l internal/crew`(출력 없음), `git diff --check` — exit 0.
- 구조 gate: `go build -o <paths.tmp>/structurecheck.exe ./cmd/structurecheck`, `<paths.tmp>/structurecheck.exe -root .` — exit 0. stdout: `C:/work/igor-theora/.relay/worker-sessions/M4-T01-0ae0bbb8d376/tmp/structure-report.json`; stderr: 같은 directory의 `structure-stderr.txt`.
- Regression은 동일 Role 다중 Profile/Agent, 중복 identity, invalid reference/contract, 순수성, 독립 default slice와 네 실행 성향의 보존을 검증한다. 다른 platform 검증은 수행하지 않았다.
- 현재 revision/digest, durable state, checkpoint/effect와 runtime dispatch는 없다. `M4-T02`는 이 순수 검증을 소비해 Crew-owned Project 설정 revision 저장·재열람, canonical digest와 idempotent receipt를 구현한다. Tool 계산, contract/Skill loading과 immutable snapshot resolve는 각각 후속 Task 범위다.
