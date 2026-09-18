# 최소 Conductor의 Crew 계약

이 문서는 Conductor의 근거 조사·계획 역할과 snapshot 소비 경계를 설명한다. Flow command admission,
Maestro policy 결정, Studio Tool 구현·dispatch는 이 설정 계약의 책임이 아니다.
역할 의미는 [integration conflict 복구](maestro.md#integration-conflict-복구)를 따른다.

## Public boundary

- [`DefaultRoles`](../internal/crew/registry.go)는 `RoleConductor = "maestro-conductor"`,
  `OutputRepairProposal = "repair_proposal"`과
  `text`/`tool_call` 요구를 제공한다. Agent는 caller가 명시적으로 등록한다.
- [`roles/maestro-conductor/agent.md`](../roles/maestro-conductor/agent.md)는 선택 Role loader로만
  로드한다. 공통 prompt나 Coordinator/staffing 역할을 추가하지 않는다.
- [`ResolveEffectiveTools`](../internal/crew/tools.go)는 설정 grant가 넓어도 Conductor를
  `incident.read`, `source.read`, `workspace.read`, `workspace.diff`, `repair.propose`로 제한한다.
  등록 catalog·grant·네 scope 교집합과 deny가 계속 적용된다. `process.run`, write, Git,
  Graph mutation, Reviewer pass는 허용하지 않는다. Tool 노출 정책이지 OS sandbox 증명은 아니다.
- [`RepairProposal`, `RepairAction`, `ValidateRepairProposal`](../internal/crew/repair_proposal.go)는
  source notification, expected revision, target/H/C/merge-base, 원본 evidence reference와 effect
  관측에 묶인 structured advice다. 제안은 `reprepare`, `original_implementer_resume`,
  `isolated_fixer`, `park`, `user_decision` 중 하나이며 Flow command나 accepted Artifact가 아니다.
  형식 검증은 source authenticity·head freshness·scope·budget·effect 정산을 증명하지 않는다.

## 역할 모델 설정과 snapshot

[기존 Crew revision·route 설정](crew-registry.md#project-역할별-route-선호)과
[`Store.Resolve`](../internal/crew/snapshot.go)를 재사용한다. 예:

```go
registry := crew.Registry{
    Roles: crew.DefaultRoles(),
    Agents: []crew.Agent{{ID: "conflict-analyst", Role: crew.RoleConductor}},
}
route := crew.RoleRoutePreference{
    Role: crew.RoleConductor, Provider: "configured-provider", Model: "configured-model",
    Protocol: "codex-oauth", Effort: "high",
}
```

Provider/model/account 값은 설정 예시이며 실제 model 선택이나 가용성 보장이 아니다.
신뢰한 caller가 contract, route와 Agent의 ToolPolicy를 기존 `PublishCommand`에 넣고 저장한 뒤
Project/revision/config digest/Agent와 요청 Tool 부분집합으로 resolve한다.
`CrewSnapshot.Material()`은 exact 계약 digest, 역할 모델 및 policy reference를 보존한다.
역할 route가 없으면 resolve가 실패하며 다른 역할의 모델로 fallback하지 않는다.
Role 계약은 숫자 step cap을 생성하지 않는다.

## 소비와 검증 경계

- Flow의 common `InvestigationSource`가 Conductor의 입력 source이며 integration conflict는 그
  `Conflict` variant다. `IntegrationConflictNotification`은 그 source 안에 보존된 immutable domain
  evidence다. Crew는 Flow 타입·table에 의존하지 않고 supplied opaque reference만 output 계약에 담는다.
  후속 Flow/Maestro 소비자는 모든 binding을 trusted source와 대조한다.
- Studio의 기존 native invocation/loop는 `repair_proposal`을 받으며 Crew 정의의 top-level JSON을
  loop result의 `Submission`에 보존한다. Bridge는 normal Investigation claim과 Conductor Role/Crew
  형식에 맞춰 원 proposal payload를 Flow에 정산한다. 적용 시 Bridge는 current target head와 Studio
  lineage 같은 owner observation만 조합하고, Flow가 source/revision/H/C/merge-base/evidence/effect와
  policy/scope를 다시 검증한다. 잘못된 제안은 정산된 교정 대기이며 새 unknown effect로 만들지 않는다.
  별도 model loop나 write Tool은 추가하지 않는다. Maestro process peer는 common Investigation 요청을
  전달하고 Flow가 생성한 Investigation Node를 등록된 Conductor와 기존 dispatch에 연결한다.
  conflict/prerequisite binding은 immutable claim evidence만 전달하고 Tool은 0개이며 Task의 scratch 범위만 예약한다.
  일반 Investigation binding은 원 장애와 고정 입력을 공급하고 별도 scratch를 예약한다. Crew가 허용하면
  기존 `source.read`로 이 Run의 입력·Tool 원문만 조회한다. 계획 형식과 현재 owner 검증은
  [일반 업무 중단](maestro.md#일반-업무-중단)을 따른다.
  근거가 부족하면 제안에 한계를 남기며 파일을 읽었다고 주장하지 않는다. Conductor가 없으면 다른
  역할을 대체하지 않고 실패 사유와 동일한 Task scope를 가진 binding을 유지한다. Flow의 전체
  dependency-ready scope 검사를 통과한 뒤 해당 새 Run만 budget·모델·Tool 실행 전에 admission
  실패로 정산하여 독립 Task는 계속 claim할 수 있다. 이미 승인된 세션의 안전한 승계는 현재 Role
  조회 실패보다 먼저 기존 owner 경로로 확인한다. 실제 모델 Investigation·후속 Fix까지의
  자동 conflict 실행 성공은 별도의 실행 근거가 필요하다.
- [`conductor_test.go`](../internal/crew/conductor_test.go)는 실제 역할 파일·JSON 예시,
  snapshot publish/resolve/reopen, 명시적 route 누락 거부와 broad grant의 write/Graph 차단을 검증한다.
  [`repair_proposal_test.go`](../internal/crew/repair_proposal_test.go)는 다섯 action의 round trip과
  잘못된 binding 형식·알 수 없는 action 거부를 검증한다.
- Windows native focused command: `go test ./internal/crew -run "TestConductor|TestRepairProposal" -count=1`.
  구조 gate는 [공통 실행 계약](design/B3-B7-IMPLEMENTATION-PLAN.md#공통-검토와-merge-admission)을 따른다.
  다른 플랫폼 native 동작이나 실제 provider 실행 evidence로 확대하지 않는다.
