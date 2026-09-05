# Crew identity와 순수 설정 검증

이 문서는 Crew의 현재 public 설정·revision 저장 경계와 검증 evidence를 설명한다. admission snapshot, Tool 권한 집행과 실행은 이 경계에서 수행하지 않는다. 역할 의미는 [Agent와 Studio Runtime](agents-and-runtime.md#role과-agent), 실행 성향은 [예산 정책](agent-run-budget.md#9-role별-기본-성향)을 따른다.

## Public boundary

[`internal/crew/registry.go`](../internal/crew/registry.go)의 `Registry`는 `Role`, `Agent`, `AgentProfile` 목록을 가진 caller-owned 값이다. `RoleID`, `AgentID`, `ProfileID`는 각각 별도 identity namespace다. 동일 Role에 여러 Agent와 Profile을 연결할 수 있고 한 Agent에 여러 Profile을 연결할 수 있다.

`ValidateRegistry(Registry) error`는 입력 순서대로 첫 오류를 반환한다. 빈 identity, invalid UTF-8, 공백·control character, 종류별 중복 identity, 없는 reference, Agent/Profile Role 불일치, Role/Profile output 불일치, 알 수 없는 output·실행 성향과 중복·빈 capability를 거부한다. 입력을 정규화하거나 수정하지 않는다. 빈 registry는 허용한다.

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
- `M4-T01`의 순수 검증은 아래 저장 경계에서도 사용한다. Tool 계산, contract/Skill loading과 immutable snapshot resolve는 각각 후속 Task 범위다.

## Project 설정 revision 저장

[`OpenStore`](../internal/crew/store.go)는 caller 소유 `*sql.DB`를 빌리고 닫지 않는다. caller는 DB lifetime과 exclusive directory ownership을 보장한다. Crew SQL은 [`schema.sql`](../internal/crew/schema.sql)에만 정의하며 `crew_schema`, `crew_revisions`, `crew_receipts`를 소유한다. 전역 SQLite `user_version`이나 다른 subsystem table을 변경하지 않는다. Bridge wiring은 아직 활성화하지 않는다.

[`PublishCommand`, `ConfigRevision`](../internal/crew/revision.go)와 [`Store.Publish`, `Store.Query`](../internal/crew/publish.go)가 public boundary다. `ProjectKey`별 revision은 1부터 증가한다. `ExpectedRevision`은 처음에는 0이며 stale publish는 `ErrRevisionConflict`다. 삭제·덮어쓰기 없이 exact revision을 조회하고 없는 Project/revision은 `sql.ErrNoRows`다.

```go
store, err := crew.OpenStore(ctx, db) // err 확인 후 사용
revision, err := store.Publish(ctx, crew.PublishCommand{
    Project: "project-a", Command: "configure-reviewer",
    SchemaVersion: crew.ConfigSchemaVersion, ExpectedRevision: 0,
    Registry: registry,
})
old, err := store.Query(ctx, "project-a", revision.Revision)
```

`ConfigSchemaVersion=1`. Entity는 identity 순, capability는 lexical 순으로 deep-copy 정렬하며 nil/empty 목록은 같은 JSON 배열이다. `Digest`는 `Project`, `SchemaVersion`, `Registry` 필드 순서의 Go JSON에 대한 SHA-256이다. revision과 command는 content digest에 들어가지 않는다. receipt payload digest에는 canonical Registry를 포함한 command 전체가 들어가므로 expected revision 변경도 다른 payload다. 동일 Project/Command 재시도는 최초 결과를 반환하며 다른 payload는 `ErrCommandConflict`다. content와 receipt는 한 transaction에서 commit한다. commit 결과가 불명확하면 같은 command로 재시도한다.

미래 또는 지원하지 않는 설정/DB schema는 `ErrUnsupportedSchema`로 거부한다. DB schema는 open뿐 아니라 publish/query transaction에서도 검사한다. query는 저장된 content digest, Project/schema binding과 Registry 유효성을 확인한다. 반환값은 detached value다.

## 저장 검증 evidence

- Task: `M4-T02`; base/head at implementation: `eb75344462305b7719e7e7fbbd7eecd313ce79fb`. 최종 tree identity와 integration은 relay 소유다.
- 변경 경로: `internal/crew/{revision.go,store.go,publish.go,schema.sql,store_test.go,revision_test.go}`, 이 문서.
- Windows native RED: `go test ./internal/crew` — 새 public symbol 미정의로 exit 1. 이후 GREEN: `go test ./...`, `go vet ./...`, `git diff --check`, `gofmt -l internal/crew`(출력 없음).
- focused regression: 실제 file DB reopen, 과거 revision·receipt replay, Project 분리, canonical 정렬, detached 값, invalid reference, stale revision, 같은 command/다른 payload, 미래 schema 거부, receipt INSERT trigger 실패 후 revision rollback.
- 구조 gate: `go build -o <paths.tmp>/structurecheck.exe ./cmd/structurecheck` 및 `<paths.tmp>/structurecheck.exe -root .` — exit 0. report: `C:/work/igor-theora/.relay/worker-sessions/M4-T02-eb7534446230/tmp/structure-report.json`, diagnostic: 같은 directory의 `structure-stderr.txt`. 다른 플랫폼은 미수행이다.
- runtime dispatch와 external effect는 없다. 다음 `M4-T03`은 bounded contract loading과 exact content/provenance 고정을 추가한다. 현재 저장 내용은 Role/Agent/Profile 설정뿐이며 admission material 전체라고 주장하지 않는다.
