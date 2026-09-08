# Crew identity와 순수 설정 검증

이 문서는 Crew의 현재 public 설정·revision 저장 경계와 검증 evidence를 설명한다. immutable admission snapshot과 Bridge lifecycle 소비는 [Crew runtime 경계](crew-runtime.md)를 따른다. 실제 Tool 권한 집행과 실행은 이 경계에서 수행하지 않는다. 역할 의미는 [Agent와 Studio Runtime](agents-and-runtime.md#role과-agent), 실행 성향은 [예산 정책](agent-run-budget.md#9-role별-기본-성향)을 따른다.

## Public boundary

[`internal/crew/registry.go`](../internal/crew/registry.go)의 `Registry`는 `Role`, `Agent`, `AgentProfile` 목록을 가진 caller-owned 값이다. `RoleID`, `AgentID`, `ProfileID`는 각각 별도 identity namespace다. 동일 Role에 여러 Agent와 Profile을 연결할 수 있고 한 Agent에 여러 Profile을 연결할 수 있다.

`ValidateRegistry(Registry) error`는 입력 순서대로 첫 오류를 반환한다. 빈 identity, invalid UTF-8, 공백·control character, 종류별 중복 identity, 없는 reference, Agent/Profile Role 불일치, Role/Profile output 불일치, 알 수 없는 output·실행 성향과 중복·빈 capability를 거부한다. 입력을 정규화하거나 수정하지 않는다. 빈 registry는 허용한다.

`DefaultRoles()`는 매번 독립된 값과 capability slice를 반환한다.

| RoleID | OutputContract | ExecutionTendency |
| --- | --- | --- |
| `implementer` | `implementation_result` | `continuous` |
| `reviewer` | `findings_and_verdict` | `deep` |
| `fixer` | `revised_artifact` | `continuous` |
| `maestro-conductor` | `repair_proposal` | `deep` |

최소 Conductor의 계약·권한 상한·모델 reference와 소비 경계는 [Conductor Crew 계약](crew-conductor.md)을 따른다.

네 기본 Role은 `tool_call`, `structured_output` model capability를 요구한다. Profile의 `RequiredCapabilities`는 Role 요구사항에 추가되는 요구이며 대체 목록이나 Tool grant가 아니다. 실제 model 지원 여부는 Studio catalog 소비 시 확인한다. `interactive`, `deep`, `continuous`, `bounded`는 정책 입력이다. `bounded`도 숫자 cap을 만들지 않으며 실제 제한과 provenance 검증은 admission의 책임이다.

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

[`OpenStore`](../internal/crew/store.go)는 caller 소유 `*sql.DB`를 빌리고 닫지 않는다. caller는 DB lifetime과 exclusive directory ownership을 보장한다. Crew SQL은 [`schema.sql`](../internal/crew/schema.sql)에만 정의하며 `crew_schema`, `crew_revisions`, `crew_receipts`를 소유한다. 전역 SQLite `user_version`이나 다른 subsystem table을 변경하지 않는다. Bridge는 [Crew runtime 경계](crew-runtime.md)를 통해 이 저장소를 초기화한다.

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
- runtime dispatch와 external effect는 없다. 아래 bounded contract loading을 추가했으며 admission material 전체라고 주장하지 않는다.

## 선택 Role 계약 snapshot

[`LoadRoleContracts(repository, roles)`](../internal/crew/contracts.go)는 명시한 Role의 `roles/<role>/agent.md`만 읽는다. caller가 신뢰하는 repository root를 제공하며 `os.Root`가 symlink·rename을 포함한 root 이탈을 막는다. Role은 단일 path component여야 한다. 누락, 중복 Role, 비정규 파일, invalid UTF-8, `MaxRoleContractBytes`(64 KiB) 초과는 오류이며 부분 결과를 반환하지 않는다. 줄바꿈·BOM·공백은 정규화하지 않는다.

`RoleContract`는 `Role`, absolute `Repository`, repository-relative `Path`, exact `Content`, content SHA-256 `Digest`를 보존한다. provenance는 로드 시 지정한 출처이며 Git revision이나 파일의 원자적 일관성 증명이 아니다. 신뢰한 caller가 로드 결과를 publish하며 자연어 계약이 Tool 권한을 부여하지 않는다.

```go
contracts, err := crew.LoadRoleContracts(repository, []crew.RoleID{crew.RoleReviewer})
// err 확인 후, 재시도에도 같은 contracts 값을 사용한다.
revision, err := store.Publish(ctx, crew.PublishCommand{
    Project: "project-a", Command: "review-contract",
    SchemaVersion: crew.ConfigSchemaVersion, ExpectedRevision: 0,
    Registry: registry, Contracts: contracts,
})
// revision.Contracts는 원본 파일 없이도 Query로 재현한다.
```

Publish/Query는 등록된 Role reference, 중복, provenance 형식, UTF-8·크기·digest를 검증한다. Contracts는 Role 순으로 canonical 정렬하며 내용과 provenance 모두 revision/receipt digest에 포함한다. 선택되지 않은 Role 계약은 요구하지 않는다. 빈 Contracts는 JSON에서 생략하여 기존 schema 1 content와 receipt digest를 유지한다. 원본 변경 후 새로 로드한 값은 새 command/revision으로 publish한다. 재시도 중 재로드하면 같은 command/다른 payload로 거부될 수 있다.

## 공유 text reader의 descriptor 경계

Role 계약과 선택 Skill은 [`readBoundedText` → `openTextFile`](../internal/crew/contracts.go)을 공유한다. pathname `Stat`을 신뢰하는 사전 검사는 없다. `os.Root.OpenFile`로 root confinement을 유지하고, 열린 descriptor의 `Stat`으로 regular file만 수락한다. 비정규 파일은 `errors.Is(err, crew.ErrNotRegularFile)`로 판별하며 caller의 contract/Skill 문맥도 보존한다. 검사 실패 시 descriptor를 닫고, 성공한 descriptor는 bounded read 종료 시 닫는다.

- [Unix flags](../internal/crew/text_open_unix.go)는 `O_RDONLY | O_NONBLOCK`이다. writer 없는 FIFO로 entry가 교체되어도 open이 peer를 기다리지 않으며 descriptor 검사에서 거부한다. regular file의 읽기 의미는 유지한다. 이는 FIFO peer 대기 방지이지 모든 filesystem I/O의 wall-time 상한이나 원자적 content snapshot 보장이 아니다.
- [Windows 및 non-Unix flags](../internal/crew/text_open_other.go)는 기존 `os.Root.Open`과 같은 `O_RDONLY`다. Windows 동작에 Unix flag를 전달하지 않는다.
- selected-only loading, UTF-8, 정확한 64 KiB 경계, 초과 거부와 exact digest/provenance·snapshot/receipt 계약은 변하지 않는다. Tool/route authority와 Store schema는 수정하지 않는다.

### FIFO 보완 검증 evidence

Task `M4-T09`, base `537777c4dc81c6e491baf1c7677a5754c5c31902`. 최종 tree identity와 독립 fix-verification은 relay 소유다.

- [`TestTextFIFO`](../internal/crew/contracts_fifo_test.go)는 test-only schedule에서 regular pathname을 확인한 직후 writer 없는 FIFO로 교체하고 `openTextFile`의 typed rejection을 확인한다. Role·선택 Skill의 정적 FIFO 거부, 부분 결과 없음과 선택되지 않은 FIFO 무 I/O도 검사한다. production synchronization hook은 없다. 부모 소유 temporary directory와 deadline이 있는 child process를 사용하며 timeout 시 해당 child를 kill하고 Wait로 회수한다.
- RED는 Linux test cross-compile의 새 symbol 미정의(exit 1)다. Unix native RED/GREEN은 수행하지 않았다. 이 Windows 호스트의 WSL은 설치되지 않았으며 설치·외부 실행을 시도하지 않았다.
- Windows native GREEN: `go test ./internal/crew -run "Test(Text|RoleContract|Skill)" -v`, `go test ./...`, `go build ./cmd/...`, `go vet ./...`, `gofmt -l internal/crew`(출력 없음), `git diff --check`. 기존 symlink escape fixture는 권한에 따라 skip되므로 native confinement 전체 검증으로 확대하지 않는다.
- Linux/Darwin/FreeBSD amd64에서 `CGO_ENABLED=0 GOOS=<os> GOARCH=amd64 go test -c -o <paths.tmp>/crew-<os>.test ./internal/crew` 성공. 이는 compile-only이며 Unix FIFO native 성공 증거가 아니다. 다른 Unix 대상은 미검증이다.
- fresh checker: `go build -o <paths.tmp>/structurecheck.exe ./cmd/structurecheck` 성공 후 해당 binary의 `-root .` 직접 실행 exit 0. 이전 binary fallback은 없다.
- evidence root: `C:/work/igor-theora/.relay/worker-sessions/M4-T09-537777c4dc81/tmp`. `red.txt`, `focused.txt`, `go-test.*`, `go-build.*`, `go-vet.*`, `checker-build.*`, `structure.*`, `compile-<os>.*`에 결과를 보존했다. `*.stdout`/`*.stderr`/`*.exit`는 각 gate의 출력·진단·exit이며 `structure.stdout`은 JSON이다. `source-hashes.txt`는 Crew와 checker source의 SHA-256이다. Unix native 실행은 가능한 후속 검증 환경에서 확인해야 한다.

## 계약 loading 검증 evidence

- Task `M4-T03`, base `6c3f79c7b3dd9e71f296012580b3683222fac3a3`; 최종 tree identity는 relay 소유다.
- 변경: `internal/crew/{contracts.go,contracts_test.go,revision.go,publish.go}`, 이 문서.
- Windows native RED: `go test ./internal/crew` — 새 symbol 미정의 exit 1. GREEN: focused `TestRoleContract*`, `go test ./...`, `go vet ./...`, `gofmt -l internal/crew`, `git diff --check`.
- Regression: 선택 Role만 로드, exact UTF-8/CRLF·digest·provenance, 누락·경계 이탈·oversize·invalid UTF-8·중복·잘못된 snapshot 거부, file DB reopen과 receipt replay, 변경 계약의 새 revision.
- Windows symlink escape test는 symlink 생성 권한 부족으로 skip했다. 다른 플랫폼 native 검증은 미수행이다.
- 구조 gate exit 0: `go build -o <paths.tmp>/structurecheck.exe ./cmd/structurecheck`, `<paths.tmp>/structurecheck.exe -root .`. stdout: `C:/work/igor-theora/.relay/worker-sessions/M4-T03-6c3f79c7b3dd/tmp/structure-report.json`; diagnostic: 같은 directory의 `structure-stderr.txt`.
- Provider 실행은 비활성이며 Bridge wiring은 [Crew runtime 경계](crew-runtime.md)에 연결되어 있다. Skill reference/body resolve는 아래 경계가 제공하며 이 loader는 Skill script를 실행하지 않는다.

## Skill metadata와 선택 본문 resolve

[`ResolveSkills(repository, catalog, refs, selected)`](../internal/crew/skills.go)는 `SkillResolution{Catalog, Bodies}`를 반환한다. 신뢰한 caller가 해당 Role/Agent/Project에 적용 가능한 `SkillReferences`를 제공한다. 이 함수는 Project identity admission이나 Tool 판정을 대신하지 않는다.

- `SkillReference{ID, Revision}`은 opaque exact revision이다. catalog metadata는 `Description`, `Triggers`, `RequiredCapabilities`, repository-relative `Path`, exact body SHA-256 `BodyDigest`를 가진다. 이름은 `ID`다. mutable latest lookup이나 frontmatter 추론은 하지 않는다.
- 적용 순서는 **Common → Role → Agent → Project**, 각 목록 내부는 입력 순서다. 같은 exact reference는 최초 위치에 병합한다. 같은 ID의 다른 revision은 override하지 않고 거부한다. catalog의 exact reference 중복은 내용이 같아도 거부하며 모든 reference는 catalog에 존재해야 한다. 실패는 입력 순서대로 결정하며 부분 결과를 반환하지 않는다.
- metadata는 detached copy다. 선택 reference는 적용 catalog의 부분집합이어야 한다. 중복 선택은 병합하고 본문 출력 순서는 catalog 순서를 따른다. 선택이 없으면 repository를 열지 않는다. 전체 catalog metadata는 검증하지만 선택되지 않은 본문은 존재 여부도 검사하지 않는다.
- 선택 본문만 기존 Role 계약과 공유하는 `os.Root` bounded reader로 읽는다. portable relative path, regular file, UTF-8, `MaxSkillBodyBytes=64 KiB`와 digest 일치를 요구한다. `SkillBody`는 exact content/digest, reference, absolute repository와 relative path를 보존한다. 같은 revision의 파일 내용이 바뀌면 오류다.
- script/resource와 자연어 지시는 실행·해석하지 않는다. capability는 요구사항이지 Tool grant가 아니다. Tool Authority를 입력받거나 확대하는 출력은 없다.

```go
resolved, err := crew.ResolveSkills(repository, catalog, crew.SkillReferences{
    Common: commonRefs, Role: roleRefs, Agent: agentRefs, Project: projectRefs,
}, selectedRefs)
// err 확인 후 resolved.Catalog는 초기 context catalog,
// resolved.Bodies는 명시적으로 선택한 exact 본문으로 소비한다.
```

Skill resolve 결과는 현재 caller-owned 값이며 Store schema를 바꾸지 않는다. 통합 revision/admission snapshot 저장·재현은 `M4-T07` 경계다. 지연 로드 caller는 metadata의 exact revision/digest를 유지하며 원본 변경을 조용히 수용하지 않는다. Provider 실행은 비활성이며 Bridge composition은 [Crew runtime 경계](crew-runtime.md), Effective Tool Set 순수 판정은 아래 경계가 제공한다.

## Effective Tool Set 순수 판정

[`ResolveEffectiveTools`](../internal/crew/tools.go)는 신뢰한 caller가 선택한 Role, 등록 Tool catalog, `ToolAuthority`와 `ToolScopes`를 받아 `EffectiveToolSet`을 반환한다. `Common ∪ Role ∪ Agent` grant에서 authority/scope `Deny`를 제외하고 `Project ∩ RoomVisibility ∩ Origin ∩ ActiveCapabilities`로 좁힌다. `Origin`은 Node execution scope 또는 승인된 Room request scope다. `ActiveCapabilities`는 model capability 문자열이 아니라 활성 Tool ID 목록이다.

- 모든 scope는 명시적 allowlist다. nil/empty는 권한 없음이며 wildcard나 암묵적 unrestricted를 제공하지 않는다. 중복 grant는 병합하고 미등록 Tool reference는 제외한다. 잘못된 identity와 catalog 중복은 부분 결과 없이 거부한다.
- Reviewer는 설정이 더 넓어도 `workspace.read`, `workspace.diff`, `review.submit`만 후보가 된다. 이 세 Tool도 모든 grant/scope/deny 검사를 통과해야 한다. write와 `process.run`은 노출하지 않는다.
- 결과는 lexical 순이며 내부 slice는 비공개다. `Tools()`는 detached copy, `Allows(ToolID)`는 broker 판정용 조회다. 입력이나 반환 목록을 수정해도 기존 결과는 변하지 않고 zero value는 deny-all이다.
- caller는 Role/Agent/Project와 exact revision의 binding 및 catalog의 신뢰성을 보장한다. catalog에는 Agent-facing 등록 Tool만 넣고 Flow internal integration executor를 넣지 않는다. 이 함수는 인증, revision 저장, broker dispatch, OS 격리를 수행하지 않는다. Tool 비노출은 shell/child process의 효과 차단을 증명하지 않는다. [실행 권한 경계](agents-and-runtime.md#실행-권한-경계)는 별도 Studio 책임이다.

```go
allowed, err := crew.ResolveEffectiveTools(crew.RoleReviewer, registeredTools,
    crew.ToolAuthority{Common: commonTools, Role: reviewerTools, Agent: agentTools, Deny: agentDeny},
    crew.ToolScopes{Project: projectTools, RoomVisibility: visibleTools,
        Origin: nodeTools, ActiveCapabilities: enabledTools, Deny: scopeDeny})
// err 확인 후 allowed.Tools()를 노출 목록으로 소비하고,
// broker는 직접 호출에서도 allowed.Allows(toolID)를 확인한다.
```

### Tool 판정 검증 evidence

- Task `M4-T05`, base/head at implementation `d8863afa7c5da6d7aa0e33bc0a11dbc518e6d842`. 최종 tree identity와 integration은 relay 소유다.
- 변경: `internal/crew/{tools.go,tools_test.go}`, 이 문서. Store schema/revision은 변경하지 않았다. 통합 snapshot 고정은 `M4-T07`, 실제 broker 집행은 M5가 소비한다.
- Windows native RED: `go test ./internal/crew -run TestEffectiveTools` — 새 public symbol 미정의 exit 1. GREEN: 같은 focused test(`-v`), `go test ./...`, `go vet ./...`, `gofmt -l internal/crew`(출력 없음), `git diff --check`.
- Table fixture는 Reviewer write/process 제외, 세 grant union, authority/scope deny 우선, 네 scope 각각의 축소, 누락 scope deny-all, scope의 권한 확대 방지, 미등록 제외를 검증한다. 별도 fixture는 불변성·zero value·invalid input을 검증한다. 다른 플랫폼 native/compile-only 검증은 미수행이다.
- 구조 gate build 및 `structurecheck.exe -root .` exit 0. stdout: `C:/work/igor-theora/.relay/worker-sessions/M4-T05-d8863afa7c5d/tmp/structure-report.json`; diagnostic: 같은 directory의 `structure-stderr.txt`. 외부 effect와 runtime dispatch는 활성화하지 않았다.

## Project 역할별 route 선호

[`RoleRoutePreference`, `RoutePolicyReference`, `AccountID`, `ValidateRoutePreferences`](../internal/crew/routes.go)는 Project 역할별 provider/model, 추가 capability 요구, 승인 account pool 또는 고정 account, exact policy ID/revision을 표현한다. `PublishCommand.Routes`로 전체 설정을 publish하고 `ConfigRevision.Routes`로 exact revision을 재열람한다. policy/account는 Studio의 opaque reference이며 credential·실제 가용성·선택 cursor를 저장하지 않는다.

```go
routes := []crew.RoleRoutePreference{{
    Role: crew.RoleReviewer, Provider: "provider-id", Model: "model-id",
    RequiredCapabilities: []crew.Capability{"tool_call"},
    ApprovedPool: []crew.AccountID{"approved-account-a", "approved-account-b"},
    Policy: crew.RoutePolicyReference{ID: "selection-policy", Revision: "v1"},
}}
// 기존 PublishCommand의 Routes에 넣고 새 Command/ExpectedRevision으로 저장한다.
// 고정 계정은 ApprovedPool을 비우고 FixedAccount를 지정한다.
```

- Role당 하나만 허용하며 미등록 Role, 빈/invalid identity, 중복 capability/account, pool과 고정 account의 동시 지정 또는 둘 다 누락을 거부한다. 부분 설정을 위해 route 없는 Role은 허용하지만 소비자는 이를 암묵적 default/fallback으로 해석하지 않는다.
- 승인 pool은 신뢰한 Project 설정 writer가 제공하는 명시적 부분집합이다. 전역 account 전체를 뜻하는 wildcard는 없다. Studio는 M5·M8 소비 시 model/capability 지원, account/provider binding, 접근 권한 및 현재 회수 상태를 별도로 검증해야 한다. 로컬 형식 검증 성공은 catalog 지원 증명이 아니다.
- capability는 Role/Profile 요구에 추가되며 권한을 부여하거나 기존 요구를 대체하지 않는다. 고정 account가 불가해도 이 설정은 pool/provider/model fallback을 허용하지 않는다.
- Role·capability·pool은 detached copy로 정렬하고 content/receipt digest에 포함한다. 빈 `Routes`는 JSON에서 생략하여 기존 schema 1 digest를 유지한다. query도 route 유효성을 검사한다. 설정 수정은 새 revision이며 기존 반환값·저장 revision을 덮어쓰지 않는다. 통합 immutable admission resolve는 `M4-T07` 범위다.

### Route 검증 evidence

- Task `M4-T06`, base/head at implementation `33447b4bcffbb8dc9ae704c3594be4149b5cc5ce`; 최종 tree identity는 relay 소유다.
- 변경: `internal/crew/{routes.go,routes_test.go,revision.go,publish.go}`, 이 문서.
- Windows native RED: `go test ./internal/crew -run TestRoute` — 미정의 symbol로 exit 1. GREEN: focused test, `go test ./...`, `go vet ./...`, `gofmt -l internal/crew`, `git diff --check`.
- Regression: pool→고정 account/model/policy 수정의 새 revision, 과거 material·file DB reopen·detached 값, canonical receipt replay, 같은 command/다른 payload 거부, invalid 설정의 revision/receipt 무기록, foreign Project 조회 거부, 빈 route 호환성.
- 구조 gate: build 및 `structurecheck.exe -root .` exit 0. report는 `C:/work/igor-theora/.relay/worker-sessions/M4-T06-33447b4bcffb/tmp/structure-report.json`, diagnostic은 같은 directory의 `structure-stderr.txt`. 다른 플랫폼 검증은 미수행이며 external effect·runtime dispatch는 활성화하지 않았다.

## Skill 검증 evidence

- Task `M4-T04`, base `4fcca10d55f1d7e4005e051c1b1000dd10e3d966`; 최종 tree identity와 integration은 relay 소유다.
- 변경: `internal/crew/{skills.go,skills_test.go,contracts.go}`, 이 문서.
- Windows native RED: `go test ./internal/crew` — 새 symbol 미정의 exit 1. GREEN: `go test ./internal/crew -run TestSkill -v`, `go test ./...`, `go vet ./...`, `gofmt -l internal/crew`(출력 없음), `git diff --check`.
- Regression: 네 scope 순서, reference 병합/충돌/missing, catalog 중복, 선택 범위 이탈, metadata-only 무 I/O, exact CRLF/UTF-8/digest/provenance, detached 값, 파일 변경 거부, 누락·절대경로·상위경로·oversize·invalid UTF-8 거부. Windows symlink escape는 생성 권한 부족으로 skip; 다른 플랫폼은 미수행이다.
- 구조 gate: build와 `structurecheck.exe -root .` exit 0. report: `C:/work/igor-theora/.relay/worker-sessions/M4-T04-4fcca10d55f1/tmp/structure-report.json`, diagnostic: 같은 directory의 `structure-stderr.txt`. 기존 Flow soft warning 5건 외 새 finding은 없다.
