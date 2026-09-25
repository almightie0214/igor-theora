---
title: Active Model Context Projection - Plan
type: feat
date: 2026-09-25
artifact_contract: ce-unified-plan/v1
product_contract_source: ce-plan-bootstrap
execution: code
---

# Active Model Context Projection - Plan

## Goal Capsule

- **Objective:** 장시간 Agent Run이 원본과 causal history를 안정적으로 보존하면서, 매 invocation의 현재 상태가 이전 동적 상태와 중복 누적되지 않게 한다.
- **Means:** 기존 원본 저장소를 유지하고 Studio의 다음 호출 구성 경계에서 source-linked active projection을 결정적으로 만든다. (KTD1, KTD2)
- **Authority:** GitHub issue #403과 `docs/context-and-compaction.md`가 제품 동작을 정한다. `AGENTS.md`와 `docs/code-structure-policy.md`가 소유권과 구조 상한을 정한다.
- **Execution profile:** Studio 내부 계약 하나를 직접 교체한다. 구형 형식용 분기, migration, Context Paging, 상시 retrieval을 추가하지 않는다.
- **Stop conditions:** 원본 receipt 또는 effect 상태를 보존하지 못하거나, unresolved Tool group을 분할하거나, 제외한 공개 원문을 private continuation이 다시 넣어야만 동작하는 설계가 드러나면 구현을 멈춘다.
- **Finish and ship:** Implementer가 구현과 국소 검증을 완료하고 독립 Reviewer와 구조 gate가 exact tree를 승인한 뒤 PR을 merge하고 #403을 정리한다.

---

## Product Contract

### Summary

Studio는 Model Invocation envelope을 `P / B / H / D`로 구성한다. Stable Prefix(P)는 가장 안정적이고, Protected Base(B)는 같은 Context View 동안 불변이다. History(H)는 완결 causal group의 bounded representation을 순서대로 append하며 compaction 전까지 기존 bytes가 불변이고, Dynamic State(D)는 호출마다 현재 작업 상태로 교체할 수 있다.
Room Journal, Tool receipt, Model Invocation evidence와 Artifact 원본은 기존 owner에 그대로 남고, 제외된 본문은 검증된 source reference로 다시 열 수 있다.

### Problem Frame

현재 `advanceInvocationInput`은 매 응답과 Tool 결과를 이전 `InvocationRequest.Content`에 append한다.
`composeProtected`도 과거 Tool effect를 모두 다시 주입한다.
그 결과 파일 읽기, 검색, 실패 명령과 테스트 출력이 완료된 뒤에도 후속 요청마다 반복되어 입력이 turn 수에 따라 증가한다.

### Requirements

**원본과 활성 문맥 분리**

- R1. Studio는 기존 HTTP evidence, Tool/process receipt, Room Journal과 Artifact 원본 bytes, digest, source identity와 접근 범위를 변경하거나 복제하지 않는다.
- R2. 모든 새 Model Invocation의 D는 현재 owner briefing, active-work decision/open question, checkpoint, remaining work와 unresolved Tool group을 포함하며 이전 D를 누적하지 않는다.
- R3. 완료된 큰 파일, 검색, 실패 명령과 테스트 출력은 원본 대신 source-linked bounded representation으로 한 번만 H에 들어간다.
- R4. H는 response-level multi-call group의 call/result 순서와 invocation identity를 유지해 append한다. 평상시 composition은 기존 H를 rewrite, reorder 또는 retire하지 않는다.

**근거 재열람과 소비자 동작**

- R5. active-work state나 recent suffix가 유지하는 retired Tool body의 projection은 origin Run, call, invocation, receipt/output digest, original size, truncation과 현재 source visibility로 검증한 exact-open 경로를 가진다.
- R6. exact-open 권한이 없는 소비자는 다음 판단에 필요한 bounded inline evidence를 받으며, 열 수 없는 reference만 받지 않는다.
- R7. 같은 projection을 반복 구성하거나 crash 후 재개해도 원본이나 projection 사본을 Journal과 receipt에 중복 저장하지 않는다.

**Provider 요청과 관측**

- R8. P는 가장 안정적인 instructions/Tool schema prefix이고 B는 같은 Context View 동안 불변이다. 평상시 composition은 이 안정성이나 cache lineage를 바꾸거나 compaction generation을 만들지 않는다.
- R9. provider-private continuation은 현재 active projection에 남은 공개 causal material에만 바인딩된다. retired 공개 원문을 암묵적으로 복원하지 않는다.
- R10. Studio는 projection 전 공개 항목·bytes, 최종 envelope 항목·bytes·추정 token과 가능한 provider input/cache usage를 구분해 기록한다.
- R11. projection으로 안전한 envelope를 만들 수 없거나 protected material만으로 한도를 넘으면 기존 `context_capacity_exceeded` park 경로를 사용한다.

### Acceptance Examples

- AE1. **Covers R2-R4.** 큰 `workspace.read`가 settle되면 완결 call/result group의 bounded representation이 H에 한 번 append되고 이후 평상시 composition에서 byte-identical하게 유지된다.
- AE2. **Covers R1, R5-R7.** retired body를 exact-open하면 저장 당시 digest와 일치하는 원본 범위를 얻으며, 반복 composition과 restart가 새 원본 row를 만들지 않는다.
- AE3. **Covers R2, R4, R11.** 한 응답의 여러 Tool call 중 하나가 unresolved이면 완결 전에는 D의 causal structure로 유지되고, 완결 후 H에 원자적으로 append되며, envelope이 수용할 수 없으면 호출하지 않고 park한다.
- AE4. **Covers R6.** `source.read`가 없는 Role은 필요한 bounded evidence를 inline으로 받으며 dead reference를 받지 않는다.
- AE5. **Covers R8-R10.** projection 전후 exact bytes와 추정 token은 별도 evidence로 남고, byte 감소를 실제 token 또는 비용 감소율로 기록하지 않는다.
- AE6. **Covers R7-R9.** crash replay는 저장된 projected head를 그대로 재사용하고, 새 turn recomposition은 stale private refs와 retired mappings를 제거한다.

### Scope Boundaries

**In scope**

- 모든 정식 Studio worker invocation의 기본 active projection
- file, process, failed command/test receipt의 source linkage와 bounded reopen
- append-prefix authorization, private replay, crash/reopen와 cross-Run continuation의 projection binding
- final-envelope 관측과 관련 설계 문서

**Deferred to Follow-Up Work**

- #409의 상시 Context 검색, ranking과 자동 주입
- #9의 high-water/low-water Context Paging과 Archive Segment publication

**Out of scope**

- #400의 실행 복구 자체, #255의 조회/UI 성능, 일반 예산 재배정 정책과 shell 환경 수정
- LLM 필수 요약, 새 Memory Manager service, 원본 삭제, 무조건적인 cache 비활성화와 step cap
- 과거 개발 데이터용 migration, compatibility shim과 계약 revision 분기

---

## Planning Contract

### Key Technical Decisions

- KTD1. **Projection은 다음 invocation 구성 직전에 수행한다.** `advanceInvocationInput`과 `codexCallComposer` 사이의 shared seam에서 이미 durable한 응답을 active suffix로 바꾸며 Tool 구현마다 truncation을 넣지 않는다. `internal/studio/agent_loop.go`, `internal/studio/codex_call_composition.go`, `internal/studio/encoded_context.go`의 현재 책임을 유지한다.
- KTD2. **원본 owner를 재사용한다.** `studio_http_*`, `studio_tool_calls`, `studio_process_calls`, Flow Artifact와 Room Journal을 source of truth로 두고 projection 전용 원본 저장소나 service를 추가하지 않는다.
- KTD3. **Envelope은 P/B/H/D 안정성 계층을 유지한다.** (session-settled: user-directed — chosen over 64 KiB always-on history eviction: ordinary composition must leave H stable and reserve page-out for #9) P가 가장 안정적이고 B는 같은 Context View 동안 불변이다. H에는 완결 response-level causal group의 source-linked bounded representation만 append하며 compaction 전까지 기존 bytes를 rewrite, reorder 또는 retire하지 않는다. D만 호출마다 변경할 수 있다. H의 oldest-first high-water→low-water page-out은 #9 Context Paging만 수행하며, 현재 envelope이 수용 불가하면 이 작업은 기존 capacity park를 사용한다.
- KTD4. **D는 매 invocation마다 현재 상태로 교체한다.** Goal/Task/Node의 현재 projection, owner briefing, checkpoint, remaining work와 unresolved Tool group을 조립하고 이전 D 항목은 제거한다. Agent는 stable runtime control인 `context.update`로 current decision, open question, next judgment와 필요한 source identity를 bounded structured state로 기록한다. Studio는 이를 D backing으로 영속화하며 arbitrary assistant prose나 LLM summary를 해석하지 않는다.
- KTD5. **request authorization은 source-bound projection을 검증한다.** 현재 Context View와 immutable receipt/evidence에 묶인 owner-produced projection만 이전 content를 줄일 수 있다. instructions, authority, route, Tool schema, output contract 또는 caller-fabricated history의 변경은 계속 거부한다.
- KTD6. **private continuation은 projection 이후 필터링한다.** active public source group에 필요한 private material과 native mappings만 유지한다. provider/principal/model/protocol, account/auth generation 또는 route가 바뀌면 continuation을 버리며 retired body를 다시 넣지 않는다.
- KTD7. **cross-Run lineage는 접근 후보일 뿐 권한이 아니다.** `PreviousRun` 연쇄는 origin 후보를 확인하는 데만 사용한다. owner-produced current Context View가 exact origin Run, call, digest, permitted range와 visibility scope를 묶고 origin/current execution scope, Crew source authority와 reviewer isolation의 교집합이 이를 허용할 때만 bounded exact-open 또는 inline disclosure를 허용한다.
- KTD8. **관측 수치를 다른 의미로 해석하지 않는다.** public pre-projection bytes, final encoded bytes, local token estimate와 provider-reported input/cache usage를 별도 필드로 기록한다. projection은 stable prefix/cache binding이나 compaction generation을 갱신하지 않는다.

### High-Level Technical Design

#### Data flow

```mermaid
flowchart TB
  O[Immutable HTTP, Tool, process and Artifact originals] --> H[H append bounded complete causal groups]
  W[Goal, Task, owner briefing, checkpoint and active work] --> D[D replace current state]
  U[Unresolved Tool groups] --> D
  H --> V[Projection validation and Context View binding]
  D --> V
  V --> C[Private continuation filtering]
  C --> E[Final provider envelope and observations]
```

#### Turn and recovery lifecycle

```mermaid
stateDiagram-v2
  [*] --> Consumed: response and receipts durable
  Consumed --> Projected: next turn composition
  Projected --> Ready: source and authority validation pass
  Projected --> Parked: protected context or causal group exceeds capacity
  Ready --> Dispatched
  Dispatched --> Consumed: next response settles
  Ready --> Replayed: crash before a new turn
  Replayed --> Ready: exact stored projected head
```

### Assumptions

- `context.update`는 active-work state를 바꾸는 유일한 Agent 입력이며 Studio가 current Context View와 함께 검증·영속화한다. 누락되거나 oversized인 protected active-work state는 조용히 버리지 않고 다음 composition을 park한다.
- 기본 bound는 repository의 기존 bounded excerpt 상수를 우선 재사용한다. 구현 중 기존 상수가 causal group 요구를 충족하지 못하면 같은 Studio policy에 하나의 명시적 bound만 둔다.
- 이 변경은 새 dependency를 필요로 하지 않는다.

### System-Wide Impact

- **Agent:** 반복 출력은 사라지지만 바로 다음 판단의 근거, unresolved effect와 작업 연속성은 유지된다.
- **Studio:** Context View authorization, private replay, continuation, receipt reopen와 invocation evidence가 같은 projection identity를 공유한다.
- **Flow/Bridge:** lifecycle writer는 바뀌지 않는다. 기존 owner briefing과 `PreviousRun` lineage를 read projection으로 제공한다.
- **Operations:** envelope 감소는 exact bytes와 provider usage로 관측하며 비용 절감률을 추정으로 확정하지 않는다.

### Risks and Mitigations

- **H의 평상시 변형:** prior H digest/order와 새 causal group append boundary를 검증해 rewrite, reorder와 retirement를 막는다.
- **현재 결정 또는 open question 유실:** explicit active-work checkpoint가 필요한 source identity를 보호하고 many-turn 회귀로 recent suffix 밖에서도 유지됨을 확인한다.
- **D 중복 누적 또는 미정산 effect 손실:** D identity별 replace를 검증하고 unresolved group을 보호하며 capacity 부족 시 park한다.
- **private replay의 숨은 재확장:** projection 이후 private refs/material/mappings를 필터링하고 retired-source replay를 실패시키는 회귀를 둔다.
- **cross-Run 권한 확대:** `PreviousRun` 연쇄, Context View source binding, 원본 digest와 current authority를 모두 검증하고 불확실하면 exact-open과 inline disclosure를 모두 거부한다.
- **구조 복잡도 증가:** projection decision, source reopen, private binding과 observation을 별도 책임으로 두고 구조 gate로 hard limit를 확인한다.

### Sources and Research

- `docs/context-and-compaction.md` — 원본, 기본 문맥 구성, retrieval과 Paging의 책임 분리
- `internal/studio/agent_loop.go` — 후속 turn 누적 경계
- `internal/studio/continuation.go`와 `internal/studio/encoded_context.go` — protected material과 Context View publication
- `internal/studio/tool_processing.go`, `internal/studio/tools.go`, `internal/studio/tool_process.go` — Tool receipt와 source reopen
- `internal/studio/codex_private_history.go`, `internal/studio/codex_private_resolve.go` — private replay의 현재 public-history binding
- GitHub issue #403 — 목표, 범위와 완료 조건

---

## Implementation Units

### U1. Define the active projection contract

- **Goal:** current invocation contract에 source-linked Tool projection과 composition observation을 정의한다.
- **Requirements:** R3-R6, R8, R10-R11
- **Dependencies:** none
- **Files:** `internal/studio/invocation.go`, `internal/studio/invocation_validation.go`, `internal/studio/context.go`, `internal/studio/active_projection_test.go`
- **Approach:** KTD3, KTD5와 KTD8에 따라 original output digest, origin Run, exact-open availability와 pre/post composition measures를 current structs에 추가한다. 단일 계약을 직접 갱신하고 version field나 compatibility decoder를 만들지 않는다.
- **Patterns to follow:** `TaskMaterial`의 digest/size/excerpt/exact-open projection과 `ContextObservation`의 dimension별 근거 표기
- **Test scenarios:**
  - 큰 settled Tool result가 bounded excerpt, digest, size와 source identity를 가진 projection으로 바뀐다.
  - malformed digest, caller-created origin Run과 call/result 순서 변경은 validation에서 거부된다.
  - 같은 입력을 두 번 project하면 byte-identical 결과와 같은 observation을 낸다.
- **Verification:** projection contract와 validation test가 original body를 복사하지 않고 source identity를 증명한다.

### U2. Reopen original Tool evidence safely

- **Goal:** file, process와 failed command/test output을 원본 owner에서 bounded하게 다시 읽는다.
- **Requirements:** R1, R5-R7
- **Dependencies:** U1
- **Files:** `internal/studio/tools.go`, `internal/studio/tool_process.go`, `internal/studio/tool_effects.go`, `internal/studio/context_payload_test.go`, `internal/studio/tool_process_test.go`
- **Approach:** KTD2와 KTD7에 따라 기존 receipt와 `source.read` authorization을 확장한다. `PreviousRun`은 origin 후보만 찾고 current Context View의 source binding과 origin/current authority 교집합을 별도로 검증한다. 권한이 없는 소비자는 origin bytes를 inline으로도 받지 않는다.
- **Patterns to follow:** `ToolContextMessage`, `nativeToolReceipt`, `protectedTaskAdmission`
- **Test scenarios:**
  - file result의 requested range가 stored digest와 일치하고 범위 밖 read는 거부된다.
  - process success, failure와 test log가 동일한 receipt identity로 bounded reopen된다.
  - same-lineage라도 current Context View에 bind되지 않았거나 authority/scope가 달라진 origin source는 exact-open과 inline disclosure 모두 거부된다.
  - `source.read`가 없는 Role은 필요한 excerpt를 inline으로 받고 unusable locator를 받지 않는다.
- **Verification:** original receipt bytes와 digest가 projection/reopen 전후에 바뀌지 않고 접근 범위가 확대되지 않는다.

### U6. Persist bounded active work state

- **Goal:** current decision, open question, next judgment와 필요한 source identity를 recent suffix와 독립적으로 보호한다.
- **Requirements:** R2-R3, R5, R7-R8, R11
- **Dependencies:** U1, U2
- **Files:** `internal/studio/native_loop_protocol.go`, `internal/studio/tools.go`, `internal/studio/active_work.go`, `internal/studio/active_work_test.go`, `internal/studio/codex_call_composition.go`
- **Approach:** KTD4와 KTD7에 따라 `context.update`를 stable runtime control로 정의한다. Studio는 current Context View와 admitted Run에 바인딩된 bounded state만 받아 atomic하게 교체하고, source identity마다 U2의 visibility 검증을 적용한다. Crew의 workspace/Tool effect authority와 Flow lifecycle에는 쓰지 않는다.
- **Test scenarios:**
  - decision과 open question이 recent suffix 밖으로 밀린 뒤에도 다음 invocation의 protected active-work state에 남는다.
  - update replay는 같은 state digest를 반환하고 Journal, Tool receipt 또는 effect row를 중복 생성하지 않는다.
  - fabricated source, stale Context View, changed Crew authority와 oversized state는 갱신을 거부하고 기존 state를 보존한다.
  - state가 필요한 protected bytes를 초과하면 Studio가 provider send 없이 park한다.
- **Verification:** named active-work tests가 explicit update, durable replay, source authorization과 fail-closed capacity를 증명한다.

### U3. Compose stable history and replace dynamic state

- **Goal:** P/B/H/D envelope에서 완결 bounded H를 안정적으로 append하고 D를 현재 상태로 교체한다.
- **Requirements:** R2-R4, R7-R8, R11
- **Dependencies:** U1, U2, U6
- **Files:** `internal/studio/agent_loop.go`, `internal/studio/continuation.go`, `internal/studio/codex_call_composition.go`, `internal/studio/encoded_context.go`, `internal/studio/active_projection_test.go`, `internal/studio/codex_context_windows_test.go`
- **Approach:** KTD1, KTD3과 KTD4에 따라 P를 가장 안정적인 prefix로 유지하고 B를 같은 Context View 동안 고정한다. 새로 완결된 response-level group만 source-linked bounded form으로 H 끝에 append하며 compaction 전까지 기존 H bytes/order를 유지한다. ActiveWork, owner briefing, checkpoint, remaining work와 unresolved group은 D identity로 매 invocation 재구성하며 이전 D를 제거한다. exact crash replay는 저장된 envelope을 그대로 재사용한다.
- **Execution note:** multi-turn characterization regression을 먼저 추가하고 shared seam을 변경한다.
- **Patterns to follow:** immutable Context View publication, `projectProtectedInvocation`, existing capacity park
- **Test scenarios:**
  - large read/search, failed command와 test output의 완결 group이 bounded representation으로 H에 한 번 append되고 여러 후속 composition에서 기존 H digest와 order가 바뀌지 않는다.
  - multi-call group의 하나가 unresolved이면 완결 전에는 D에 원자적으로 남고 완결 뒤 H 끝에 한 번 append된다.
  - ActiveWork와 owner briefing을 갱신한 여러 invocation에서 D identity별 항목은 하나씩만 존재하고 이전 값은 남지 않는다.
  - P/B/H/D를 합친 final envelope이 capacity를 넘으면 H를 retire하지 않고 provider send 없이 `context_capacity_exceeded`로 park한다.
- **Verification:** named loop/context tests가 D 비누적, H append 안정성, unresolved 전이와 capacity park를 함께 증명한다.

### U4. Bind continuation and recovery to the projection

- **Goal:** append-prefix와 full-history private replay 검증을 active projection identity 기준으로 교체한다.
- **Requirements:** R7-R9
- **Dependencies:** U1, U3
- **Files:** `internal/studio/codex_context_request.go`, `internal/studio/codex_private_history.go`, `internal/studio/codex_private_resolve.go`, `internal/studio/implementation_continuation_context.go`, `internal/studio/codex_private_replay_windows_test.go`, `internal/studio/context_rebase_windows_test.go`
- **Approach:** KTD5-KTD7에 따라 prior Context View, immutable dispatch/receipt와 retained source group을 검증한다. projection·selection 뒤 stale private refs/material/mappings를 제거하며 route/account/auth change와 cross-Run lineage를 명시적으로 처리한다.
- **Test scenarios:**
  - retained public source의 private material은 replay되고 retired source는 replay되지 않는다.
  - forged projection item, stale private ref와 mapping은 거부된다.
  - account/auth/route 변경은 private continuation을 drop하지만 portable projection은 유지한다.
  - crash before dispatch는 exact projected head를 재사용하고, 새 turn resume는 retired body를 복원하지 않는다.
  - authorized PreviousRun continuation은 bounded source reference를 유지하고 unrelated 또는 unbound lineage는 exact-open과 inline disclosure가 모두 거부된다.
- **Verification:** private replay와 resume tests가 excluded public content의 암묵적 재확장을 허용하지 않는다.

### U5. Record outcomes and update the current contract

- **Goal:** 최종 envelope 변화와 provider usage를 근거로 남기고 문서를 구현과 일치시킨다.
- **Requirements:** R8-R10
- **Dependencies:** U3, U4
- **Files:** `internal/studio/codex_encode.go`, `internal/studio/oauth_dispatch.go`, `internal/studio/oauth_dispatch_store.go`, `internal/studio/codex_capacity_test.go`, `internal/studio/codex_agent_windows_test.go`, `internal/bridge/node_run_production_fixture_test.go`, `docs/context-and-compaction.md`, `docs/studio-invocation-protocol.md`
- **Approach:** KTD8에 따라 public pre-projection, final encoded envelope, local estimate와 provider usage를 분리한다. stable prefix/cache binding은 기존 route/instruction/Tool material에서 결정하고 dynamic projection만으로 lineage를 바꾸지 않는다.
- **Test scenarios:**
  - focused production-path fixture가 큰 output을 여러 turn 생성하고 final envelope bytes가 bounded함을 기록한다.
  - stable instructions, Tool schemas, route/capability와 cache binding은 projection 전후 동일하다.
  - provider가 input/cache usage를 반환하면 관측값을 저장하고, 반환하지 않으면 unknown으로 유지한다.
  - repeated composition이 Journal, Tool receipt 또는 Context View 원본을 중복 생성하지 않는다.
- **Verification:** Studio/Bridge focused tests와 문서가 실제 current contract, measurements와 scope boundaries를 같은 의미로 설명한다.

---

## Verification Contract

전체 suite와 `go test ./...`는 실행하지 않는다.
각 diff 뒤 가장 좁은 named package/test를 먼저 실행하고 실패 또는 영향이 있을 때만 아래 인접 회귀로 넓힌다.

| Scope | Command | Done signal |
| --- | --- | --- |
| Projection, active work and source reopen | `go test ./internal/studio -run 'Test(ActiveInvocationProjection|ActiveWorkProjection|ActiveHistoryAppendStable|DynamicContextDoesNotAccumulate|ToolSourceReopensFileAndProcessEvidence|InvocationProjectionPreservesUnresolved|ToolResultTextPreservesExactBytes)$' -count=1` | bounded H append, D replacement, digest, exact-open와 unresolved group tests pass |
| Loop, private continuation and recovery | `go test ./internal/studio -run 'Test(CodexPrivateProjectionBinding|CodexAgentLoopUsesExactProtectedRequest|CodexPrivatePolicyActorToolToFinal|ContextRebaseAfterHistoryReplay)$' -count=1` | multi-turn, private replay, crash/reopen tests pass |
| Existing adjacent regressions | `go test ./internal/studio -run 'Test(InvocationTurnConsumesNativeToolResult|FlowInputProtectedUserWireOnResume|EncodedContextCountsSchemaEscapingAndPrivate)$' -count=1` | current invocation, protected input and encoding behavior remains valid |
| Production pipeline fixture | `go test ./internal/bridge -run 'TestProductionNodeRunCompactPrivateTerminal$' -tags theora_fixture -count=1` | minimum official NodeRun path completes with bounded context |
| Structural gate | build `./cmd/structurecheck` into `.theora/scratch/issue-403/structurecheck.exe`, then run it with `-root .` | exit 0, canonical JSON preserved, no hard violation |

Independent review must inspect the exact tested tree for lifecycle writer ownership, hard structure limits, causal group preservation, original-data safety and absence of compatibility branches.

---

## Definition of Done

- R1-R11 and AE1-AE6 are covered by implementation and named focused tests.
- Existing original request/response, Tool/process receipt, Journal and Artifact records remain readable with unchanged digest and effect state.
- Three or more turn fixture evidence shows complete causal groups append to H without later rewrite/reorder/retirement, while full original bodies stay outside the envelope.
- Repeated composition shows D is rebuilt from current ActiveWork/briefing/checkpoint/unresolved state and previous D does not accumulate.
- Private continuation, crash/reopen, route/account change and cross-Run lineage do not restore excluded public content.
- Final evidence distinguishes bytes, estimated tokens and provider-reported usage without claiming unsupported savings.
- `docs/context-and-compaction.md` and `docs/studio-invocation-protocol.md` describe the implemented single current contract and keep #9, #409, #288 boundaries explicit.
- Focused tests, production fixture and freshly built structural gate pass. No full suite is run.
- Independent Reviewer records a pass against the exact tested tree, the branch is pushed without force, the PR is merged, and GitHub issue #403 is closed with the PR and verification evidence linked once.
- Experimental or abandoned implementation code is removed from the final diff.
