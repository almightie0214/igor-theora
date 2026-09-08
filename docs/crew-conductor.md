# 최소 Conductor의 Crew 계약

이 문서는 conflict 분석용 Crew 역할과 snapshot 소비 경계를 설명한다. Flow command admission,
Maestro policy 결정, Studio Tool 구현·dispatch는 이 설정 계약의 책임이 아니다.
역할 의미는 [bootstrap conflict 복구](maestro.md#bootstrap-integration-conflict-복구)를 따른다.

## Public boundary

- [`DefaultRoles`](../internal/crew/registry.go)는 `RoleConductor = "maestro-conductor"`,
  `OutputRepairProposal = "repair_proposal"`, `TendencyDeep`과
  `tool_call`/`structured_output` 요구를 제공한다. Agent/Profile은 caller가 명시적으로 등록한다.
- [`roles/maestro-conductor/agent.md`](../roles/maestro-conductor/agent.md)는 선택 Role loader로만
  로드한다. 공통 prompt나 Coordinator/staffing 역할을 추가하지 않는다.
- [`ResolveEffectiveTools`](../internal/crew/tools.go)는 설정 grant가 넓어도 Conductor를
  `incident.read`, `workspace.read`, `workspace.diff`, `repair.propose`로 제한한다.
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
    Profiles: []crew.AgentProfile{{
        ID: "conflict-analysis", Agent: "conflict-analyst", Role: crew.RoleConductor,
        Output: crew.OutputRepairProposal, Tendency: crew.TendencyDeep,
    }},
}
route := crew.RoleRoutePreference{
    Role: crew.RoleConductor, Provider: "configured-provider", Model: "configured-model",
    FixedAccount: "approved-account",
    Policy: crew.RoutePolicyReference{ID: "configured-policy", Revision: "exact-revision"},
}
```

Provider/model/account 값은 설정 예시이며 실제 model 선택이나 가용성 보장이 아니다.
신뢰한 caller가 contract, route, ProfileMaterial을 기존 `PublishCommand`에 넣고 저장한 뒤
Project/revision/config digest/profile과 요청 Tool 부분집합으로 resolve한다.
`CrewSnapshot.Material()`은 exact 계약 digest, 역할 모델 및 policy reference를 보존한다.
역할 route가 없으면 resolve가 실패하며 다른 역할의 모델로 fallback하지 않는다.
실행 성향은 숫자 step cap을 생성하지 않는다.

## 소비와 검증 경계

- Flow의 [`IntegrationConflictNotification`](../internal/flow/integration_conflict.go)은 입력 source다.
  Crew는 Flow 타입·table에 의존하지 않고 supplied opaque reference만 output 계약에 담는다.
  후속 Flow/Maestro 소비자는 모든 binding을 trusted source와 대조한다.
- Studio invocation/output validator는 아직 `repair_proposal` dispatch를 허용하지 않는다.
  신규 Tool broker나 별도 model loop를 조기 활성화하지 않았다. 후속 분석 Node 연결에서 기존
  Studio loop의 output 검증과 읽기 evidence 전달을 이 계약에 맞춰 연결해야 한다.
- [`conductor_test.go`](../internal/crew/conductor_test.go)는 실제 역할 파일·JSON 예시,
  snapshot publish/resolve/reopen, 명시적 route 누락 거부와 broad grant의 write/Graph 차단을 검증한다.
  [`repair_proposal_test.go`](../internal/crew/repair_proposal_test.go)는 다섯 action의 round trip과
  잘못된 binding 형식·알 수 없는 action 거부를 검증한다.
- Windows native focused command: `go test ./internal/crew -run "TestConductor|TestRepairProposal" -count=1`.
  구조 gate는 [공통 실행 계약](design/B3-B7-IMPLEMENTATION-PLAN.md#공통-검토와-merge-admission)을 따른다.
  다른 플랫폼 native 동작이나 실제 provider 실행 evidence로 확대하지 않는다.
