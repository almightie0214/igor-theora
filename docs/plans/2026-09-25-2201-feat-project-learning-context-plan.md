---
title: Project Learning and Invocation Context - Plan
type: feat
date: 2026-09-25
deepened: 2026-09-25
artifact_contract: ce-unified-plan/v1
product_contract_source: ce-plan-bootstrap
execution: code
---

# Project Learning and Invocation Context - Plan

## Goal Capsule

- **Objective:** Agent가 실제 작업에서 검증한 조건부 교훈을 다음 관련 작업에서 다시 찾아 쓰고, 무관하거나 권한 없는 자료는 전달받지 않는다.
- **Means:** 기존 제출·독립 Review·Flow command·Studio context composition을 잇는 작은 학습 및 retrieval 경로를 추가한다. 별도 Memory 서비스는 만들지 않는다. (KTD1–KTD8)
- **Authority:** 현재 사용자 요청, Flow Task 계약, Crew Role/Tool authority, effect settlement가 과거 lesson보다 우선한다. Flow는 lesson lifecycle, Crew는 권한, Studio는 source 검색과 Model Invocation, Bridge는 owner 간 projection을 소유한다.
- **Execution profile:** U1부터 U6까지 순서대로 구현하고 각 diff가 닿은 package와 test name만 검증한다. 저장소 전체 test suite는 실행하지 않는다.
- **Stop conditions:** source 공유 범위를 default-deny로 표현할 수 없거나, final request evidence를 재현할 수 없거나, owner 정본을 다른 subsystem이 직접 써야만 하는 설계가 드러나면 구현을 멈추고 해당 단위의 설계를 재검토한다.
- **Shipping owner:** 이 계획을 실행하는 Codex가 구현, 국소 검증, 구조 gate, 독립 review, PR, merge와 Issue #409 정리를 완료한다.

---

## Product Contract

### Summary

실제 Implementer/Fixer 제출에서 선택적 학습 후보를 받고, 독립 Reviewer의 후보별 판단을 거쳐 Flow가 Project knowledge로 발행하거나 철회한다. Studio는 허용된 원문, Artifact lineage와 발행 lesson을 하나의 Resolver로 검색하고 현재 Model Invocation에 필요한 본문만 주입한다. 각 단계는 정확한 source와 invocation identity로 관측하되 기존 작업 완료를 막지 않는다.

### Problem Frame

현재 Theora는 원문 보존, same-Run 및 continuation `source.read`, exact candidate Review, 첫 호출과 후속 호출의 context 조립을 갖고 있다. 그러나 이전 작업에서 확인한 짧은 교훈을 발행하고, exact ID 없이 관련 근거를 찾고, 실제 provider request에 전달했는지 증명하는 수직 경로는 없다. 같은 조사와 실수를 반복하지 않으려면 원문을 lesson으로 대체하지 않으면서 이 경로를 연결해야 한다.

### Requirements

**후보·검토·발행**

- R1. Implementer와 Fixer는 기존 terminal submission에 0–3개의 bounded `learning_candidates`를 선택적으로 제출할 수 있어야 한다.
- R2. 잘못된 선택 section은 진단 후 제외하되 유효한 core submission과 기존 필수 결과를 무효화하지 않아야 한다.
- R3. 각 후보는 `lesson`, `when`, `action`, `limits`, evidence와 counterevidence를 포함하고 owner가 발급한 source identity와 candidate digest에 묶여야 한다. 후보와 lesson은 모든 evidence/counterevidence 중 가장 좁은 current visibility를 상속한다.
- R4. 독립 Reviewer는 코드 verdict와 별도로 후보마다 `accept`, `reject`, `needs_evidence`를 판단하며, 후보 또는 evidence set이 바뀌면 이전 판단을 재사용하지 않아야 한다.
- R5. Flow는 accepted candidate를 Project knowledge로 멱등 발행하고 철회·대체를 기록해야 한다. 학습 실패나 지연은 이미 수락된 코드 작업과 다음 ready Task의 barrier가 아니어야 한다.

**검색·원문 권한**

- R6. `context.search`와 자동 retrieval은 같은 authorization, candidate selection과 ranking을 사용하고 caller filter는 허용 범위를 좁히기만 해야 한다.
- R7. `source.read`는 server-side opaque handle record의 exact revision, authorized projection digest와 typed half-open range를 매번 검증해야 한다. continuation read의 기존 private binding은 유지한다.
- R8. 허용 corpus는 current same-Project trust policy가 Project-readable로 발급한 Room/Run projection, Flow Artifact lineage와 published lesson으로 제한한다. credential, provider-private material, explicitly confidential source와 다른 Project는 ID·본문·점수·개수·거부 원인도 노출하지 않아야 한다.
- R9. Resolver는 exact reference, lineage, metadata와 SQLite FTS로 동작해야 한다. vector, 생성형 reranker 또는 강제 top-K 없이 빈 결과와 degraded 상태를 구분해야 한다.

**호출별 전달·재현**

- R10. 첫 호출과 새 후속 호출 모두에서 관련 lesson과 bounded 원문 본문이 final provider request의 D 영역에 들어가야 한다. handle이나 제목만 전달한 상태를 포함 성공으로 기록하지 않아야 한다.
- R11. Retrieval D는 이전 H/Journal에 누적되지 않고 실제 source projection와 range로 중복 제거되어야 한다. protected P/B/H와 필수 입력은 항상 우선해야 한다.
- R12. 최종 envelope는 D를 포함한 상태로 다시 측정해야 한다. optional retrieval은 최대 4,096 estimated input tokens와 실제 잔여 capacity 중 작은 범위 안에서 축소하거나 제외해야 한다.
- R13. 미전송 prepared request는 HTTP intent transaction 안에서 current source authorization epoch와 projection identity를 재검사해야 한다. Flow revoke의 deny epoch가 intent보다 먼저 설치되면 no-send, intent가 먼저 commit되면 replay는 저장된 exact request bytes를 사용해야 한다.

**관측·효과 분리**

- R14. `selected`, `included`, `opened`, `reported_used`, `outcome_linked`, `miss`는 서로 다른 receipt로 저장하고 replay가 credit을 늘리지 않아야 한다.
- R15. `reported_used`와 miss는 실제 included range 또는 authorized read receipt를 참조할 때만 인정해야 한다. 사용 보고와 outcome 연결은 품질 인과나 독립 evidence를 자동으로 증명하지 않는다.
- R16. 발행 lesson과 source body는 untrusted quoted evidence일 뿐 Tool, instruction, 승인, publish, verdict, test success 또는 effect reconciliation 권한을 부여하지 않아야 한다.
- R17. 역할 계약, Tool authority, 설계 문서와 focused regression evidence가 실제 코드와 같은 계약을 설명해야 한다.

### Key Decisions

- **하나의 현재 계약만 유지한다.** 내부 V1/V2, compatibility read/write, 과거 데이터 migration을 만들지 않는다. Governs R1–R17.
- **학습은 기존 실행의 부가 결과다.** 별도 추출 모델이나 상주 Agent 없이 실제 final submission과 독립 Review를 사용한다. Governs R1–R5.
- **기계적 retrieval을 먼저 제공한다.** exact/lineage/metadata/FTS baseline이 충분하며 vector와 생성형 ranking은 후속 측정 전까지 제외한다. Governs R6, R9–R12.
- **읽기 허용과 자동 주입, 판단, 실행 권한을 분리한다.** 자료를 볼 수 있어도 그것이 verdict나 effect authority가 되지 않는다. Governs R6–R8, R16.
- **전체 suite를 실행하지 않는다.** 각 diff가 변경한 package와 test name, fresh structural gate만 실행한다. Governs R17.

### Key Flows

- F1. **Candidate to knowledge:** 실제 submission → optional candidate 검증 → 독립 candidate Review → Flow publish receipt → Studio index projection.
- F2. **Search to delivery:** current task anchors → authorized Resolver → bounded pack → final request encode/admission → dispatch evidence.
- F3. **Use and miss:** included/read source → optional usage report → outcome link 또는 qualified miss → idempotent observation.
- F4. **Correction:** counterevidence 또는 policy change → Flow revoke/replace → Studio stale projection 제외 → 새 invocation만 재선정.

### Acceptance Examples

| ID | Scenario | Expected result |
| --- | --- | --- |
| AE1 | 작업 A가 verified evidence로 후보를 제출한다 | exact source와 candidate digest에 묶인 후보만 Review 대상이 된다. |
| AE2 | 코드 Review는 pass지만 lesson 근거가 부족하다 | 코드는 진행되고 lesson은 `needs_evidence`로 자동 corpus에서 제외된다. |
| AE3 | 실패·취소 Run의 관측을 후속 학습 작업이 읽는다 | 실패를 성공으로 바꾸지 않고 당시 관측 범위의 후보를 만들 수 있다. |
| AE4 | 관련 작업 B가 정상 context 여유에서 시작한다 | exact ID 없이 관련 lesson/원문 본문이 첫 actual request에 포함된다. |
| AE5 | 같은 Project의 무관한 작업 C가 시작한다 | 과거 작업·교훈 retrieval은 비어 있고, 후보 출처용 현재 Run work scope만 허용된다. |
| AE6 | 사용자가 원문 두 개를 명시 입력한다 | 두 입력은 optional ranking에 밀리지 않고 필수 문맥으로 남는다. |
| AE7 | 같은 Project shared source와 private/foreign source가 함께 있다 | shared만 검색·열람되고 금지 source의 존재도 누출되지 않는다. |
| AE8 | Reviewer가 구현 설명을 검색한다 | 설명은 claim으로 제공되고 exact candidate tree 검증과 verdict는 독립이다. |
| AE9 | 과거 lesson이 현재 승인된 변경 목표와 충돌한다 | 현재 목표가 보호되고 lesson은 역사적 근거로만 표시된다. |
| AE10 | 한 source의 앞 range가 H에 있고 뒤 range만 필요하다 | 실제 range dedup으로 필요한 뒤 range만 D에 들어간다. |
| AE11 | 다음 호출에도 같은 근거가 필요하다 | 새 D로 재구성되지만 H/Journal에는 주입 사본이 쌓이지 않는다. |
| AE12 | Tool-less 또는 작은-context 소비자가 자료를 받는다 | bounded 본문을 직접 받고 optional 범위만 줄어든다. |
| AE13 | FTS가 비어 있거나 손상되고 source 권한이 철회된다 | 공개 응답은 `degraded`, `no_hit`, `not_available`만 구분하고 owner 진단만 내부 denial 원인을 보존한다. |
| AE14 | send-intent 뒤 crash가 나고 새 lesson이 발행된다 | replay는 당시 exact request를 보내고 새 invocation만 새 lesson을 본다. |
| AE15 | 당시 빠진 자료를 나중에 유용하게 읽는다 | 입력·stage 변화가 없는 조건에서만 miss candidate가 남는다. |
| AE16 | replay 또는 lesson echo가 반복된다 | publication, use credit와 독립 evidence가 중복 증가하지 않는다. |
| AE17 | index 또는 publish가 지연된다 | 원 Task와 다음 ready Task는 정상 진행하고 enrichment만 재시도된다. |

### Scope Boundaries

**In scope**

- NodeRun 기반 Implementer/Fixer/Reviewer의 후보·검토·발행 수직 경로.
- shared Journal/public Studio evidence, Flow Artifact lineage와 published lesson의 authorized search/read.
- 첫/후속 Model Invocation의 D pack, exact replay와 여섯 observation receipt.

### Deferred to Follow-Up Work

- Local embedding/vector retrieval, usefulness boost와 ranking 정책 실험.
- Cross-project knowledge distribution, dashboard, broad pattern mining과 Skill conversion.
- 전체 과거 backfill, 자동 정책 최적화와 Jev 연동.

**Outside this product change**

- 별도 Memory Manager process/MCP server, 범용 event bus/queue/scheduler와 전담 상주 Memory Agent.
- Room-origin Agent 실행, 임시 NodeRun 생성 또는 C3 기능 선행.
- credential/provider-private material 공개, lesson 기반 권한 상승, Studio의 Flow/Crew 정본 직접 수정.

---

## Planning Contract

### Key Technical Decisions

- KTD1. **Optional sidecar decode:** canonical top-level JSON에서 named optional section을 byte/item cap 아래 분리한 뒤 기존 strict core decoder를 그대로 실행한다. Optional 진단은 response digest에 묶고 malformed payload 원문은 저장하지 않는다. (R1–R4, R14)
- KTD2. **Flow-owned knowledge receipts:** Flow review settlement transaction이 Project, candidate, evidence set, Reviewer decision과 policy digest에 묶인 `knowledge_reconcile_pending` receipt를 함께 남기고 별도 Flow command가 이를 멱등 publish/revoke한다. 게시 뒤 evidence authorization이 사라지면 Bridge가 다음 authority epoch의 Studio deny를 먼저 설치하고 Flow가 같은 expected generation에서 authoritative revoke를 기록한다. Synchronous publication은 원 작업을 막고, Bridge-owned queue는 writer 경계를 깨며, `flow_artifacts` 재사용은 revoke lifecycle과 맞지 않아 제외한다. (R3–R5)
- KTD3. **Opaque historical source handles:** Tool에는 추측 불가능한 opaque ID만 노출하고 server-side record가 Project/caller scope, source kind, immutable revision, authorized projection digest, allowed half-open range/unit과 authorization epoch를 보존한다. Reviewer는 historical shared/public kind만 열 수 있고 `input:`, same-Run/continuation Tool evidence와 private continuation은 계속 거부한다. (R6–R8)
- KTD4. **Default-deny Project-readable projections:** 기존 Journal `shared`는 Room-scoped로 유지한다. Studio는 normal work source kind와 current same-Project trust policy가 허용한 Room/Run record에 별도 Project-readable projection을 발급하며, legacy lane-private 명칭만으로 일반 기록을 배제하지 않는다. Explicitly confidential Journal, full provider wire, credentials와 mutable workspace는 projection과 파생 lesson 모두에서 제외한다. (R3, R7–R9)
- KTD5. **One authorization-first Resolver:** current authorization snapshot으로 허용 document ID와 projection을 만든 뒤 그 집합 안에서만 exact/lineage/metadata/FTS match, ordering, score, cutoff와 limit을 계산한다. 현재 Run의 work scope는 claim 본문 없이 Run/manifest/scope digest만 담고 다른 Run의 `context.search`에서 제외한다. FTS는 source head transaction에서 lineage row만 갱신하고 Resolver는 영속 FTS의 일치 row만 current head와 다시 결합한다. (R6–R10)
- KTD6. **Typed replaceable untrusted D pack:** retrieval item을 Studio-owned quoted-evidence kind와 bounded canonical envelope로 encode하고 후속 composition에서 이전 D를 제거한 뒤 현재 pack을 붙인다. D는 system/assistant/tool role, instructions, Tool definitions 또는 output contract에 매핑되지 않으며 중복은 projection identity와 overlapping delivered range로 판단한다. (R10–R12, R16)
- KTD7. **Owner-driven revoke and send-intent fence:** Flow는 pending revoke epoch를 먼저 기록하고 Bridge가 Studio에 deny epoch 설치를 멱등 command한다. Studio acknowledgement 뒤 Flow가 authoritative revoke를 commit한다. HTTP intent transaction은 설치된 deny epoch와 모든 projection identity를 검증하며, deny가 먼저면 no-send, intent가 먼저면 `DispatchEvidence.OAuth.Request`의 exact bytes만 replay한다. (R13)
- KTD8. **Append-only non-causal observations:** `selected`는 preparation, `included`는 exact HTTP intent, `opened`는 authorized read, `reported_used`는 sealed submission transaction에 각각 기록한다. `outcome_linked`와 `miss`는 owner receipt를 참조하는 별도 멱등 projection이며 replay identity는 invocation, projection와 range를 포함한다. (R14–R16)

### High-Level Technical Design

```mermaid
flowchart TB
  S[Implementer or Fixer submission] --> V[Studio strict core plus optional candidate validation]
  V --> R[Independent Reviewer code verdict plus candidate decisions]
  R --> F[Flow knowledge publish revoke receipts]
  F --> P[Bridge bounded owner projection]
  J[Studio shared and public sources] --> X[Studio authorized Resolver and FTS read model]
  P --> X
  X --> D[Per invocation D pack]
  D --> C[First or follow up context composition]
  C --> E[Final encode capacity and send intent]
  E --> O[Selected included opened reported_used outcome_linked miss receipts]
```

```mermaid
stateDiagram-v2
  [*] --> Candidate
  Candidate --> Unreviewed: missing or invalid review
  Candidate --> NeedsEvidence: needs_evidence
  Candidate --> Rejected: reject
  Candidate --> Published: accept plus Flow policy
  Published --> Revoked: correction counterevidence or policy change
  Published --> Replaced: reviewed replacement
  Unreviewed --> Published: later exact review
  NeedsEvidence --> Published: new evidence plus new review
```

### Sequencing

U1 fixes the wire and sealed candidate identity before any lifecycle or search code depends on it. U2 adds independent judgments and the Flow lifecycle. U3 builds authorized handles and one Resolver against owner projections. U4 attaches that Resolver to both invocation composition paths. U5 records observations only after the inclusion and replay boundaries are stable. U6 proves the vertical path and aligns contracts.

### Risks and Mitigations

- **Private source leakage:** rank only an authorized allowlist and revalidate each handle before read or inclusion. Denied sources never enter result counts or diagnostics.
- **Optional field weakens core validation:** detach only named bounded fields from already canonical JSON and pass the remainder through the unchanged strict decoder.
- **Knowledge publication blocks work:** persist code settlement first and reconcile learning from sealed receipts without rerunning model, Tool, test or finalizer effects.
- **Stale D survives revocation:** reauthorize before first send-intent. Past committed requests remain immutable evidence and new invocations exclude revoked sources.
- **Context grows across turns:** replace typed D wholesale and keep it out of append-only Journal and protected H.
- **FTS becomes authority:** treat it as a derived candidate index and resolve every hit through the current owner projection.

### System-Wide Impact

| Owner or boundary | Authoritative change | Preserved boundary |
| --- | --- | --- |
| Flow | Candidate decision, pending reconcile, pending deny epoch, publish/revoke receipt와 bounded knowledge query | Code settlement와 next-ready 계산은 learning reconcile을 기다리지 않는다. |
| Crew | 새 admission snapshot에 Reviewer `context.search`와 historical `source.read` authority를 부여한다 | Running Run에 hot-add하지 않고 write/process/publish authority를 늘리지 않는다. |
| Studio | Opaque handle records, authorized-only Resolver/FTS, D pack, invocation과 observation receipt를 소유한다 | Flow/Crew table을 쓰지 않고 private continuation, Paging generation과 provider-private replay를 바꾸지 않는다. |
| Bridge | Flow projection을 Studio index command로 바꾸고 pending reconcile과 revoke deny acknowledgement를 재시도한다 | 자체 queue/table이나 판단 정본을 만들지 않는다. |
| Send-intent boundary | Flow pending deny → Studio deny epoch → handle projection/range → D wire item → HTTP intent를 하나의 ordering contract로 묶는다 | Deny 전 crash는 published 상태로 복구하고 deny acknowledgement 뒤 crash는 Flow revoke를 완결한다. Committed intent는 과거 exact request evidence를 유지한다. |
| Public diagnostics | `no_hit`, `degraded`, `not_available`만 bounded category로 공개한다 | Denied source의 존재, 수, 점수, handle field와 내부 원인은 노출하지 않는다. |

Flow, Crew와 Studio는 서로 직접 import하지 않고 Bridge가 typed command/query/projection을 조립한다. 새 production logic은 책임명 기반 파일에 두고 이미 큰 orchestration 함수에는 좁은 호출만 추가한다. 구조 기준은 파일 400/600 logical lines, 함수 60/100, complexity 15와 nesting 4를 그대로 적용한다.

### Sources and Research

- Issue #409 is the product specification and defines U1–U4, A1–A17 and the explicit non-goals.
- `internal/studio/loop_protocol.go`, `submission_processing.go`, `implementation_submission.go` define the strict output and sealed submission path.
- `internal/studio/tool_source.go`, `journal.go`, `reviewer.go`, `internal/crew/default_registry.go`, `tools.go` define current read and Reviewer authority.
- `internal/studio/encoded_context.go`, `codex_call_composition.go`, `dispatch_store.go`, `invocation_replay.go` define first/follow-up composition and replay.
- `internal/flow/development_workflow.go`, `settle_store.go`, `run_detail.go` define result settlement, Artifact lineage and bounded Flow projection.
- No applicable `docs/solutions/` learning or configured Compound Pack exists.

---

## Implementation Units

### U1. Capture bounded learning candidates without weakening core submissions

- **Goal:** Add candidate and usage sidecars to actual Implementer/Fixer output and seal valid candidates to existing submission evidence.
- **Requirements:** R1–R3, R14–R16; AE1, AE3, AE16.
- **Dependencies:** None.
- **Files:** Modify `internal/studio/submission_processing.go`, `internal/studio/loop_protocol.go`, `internal/studio/implementation_submission.go`, `internal/studio/loop_output_test.go`, `internal/studio/implementation_submission_test.go`, `roles/implementer/agent.md`, `roles/fixer/agent.md`; add responsibility-named Studio candidate validation/persistence files and focused tests.
- **Approach:** Implement KTD1. Owner-issued identity is added after model decode from the sealed Run, response and evidence receipts. Unknown core fields, duplicate keys and invalid core contracts keep the current failure behavior.
- **Execution note:** Start with failing tests that distinguish invalid core JSON from an invalid optional section.
- **Patterns to follow:** `decodeRoleSubmission`, `roleSubmissionSchema`, `SealImplementationSubmission`, self-digested receipts and `CREATE TABLE IF NOT EXISTS` feature initialization.
- **Test scenarios:**
  - No candidate field preserves the current canonical `LoopOutput` and submission receipt.
  - One valid candidate with existing evidence is sealed with owner IDs and stable digest.
  - Malformed, oversized or more-than-three candidates produce a bounded diagnostic while the valid core result remains usable.
  - Forged source handles exclude and diagnose the affected optional candidate while the valid core submission remains usable.
  - Duplicate top-level keys and invalid core fields still reject the complete submission.
  - Candidate text derived from confidential or credential-bearing evidence cannot enter Reviewer input, Project knowledge, search excerpts or D packs.
  - Replay of the same response returns the same candidate identity and does not create another row.
- **Verification:** Focused Studio tests prove the red/green boundary and the sealed result can be reopened without mutable workspace reads.

### U2. Add independent candidate review and Flow knowledge lifecycle

- **Goal:** Carry exact candidates into the existing Reviewer and let Flow publish, retain or revoke lessons independently of code settlement.
- **Requirements:** R4, R5, R16; AE2, AE3, AE8, AE16, AE17.
- **Dependencies:** U1.
- **Files:** Modify `internal/studio/reviewer.go`, `internal/studio/reviewer_context.go`, Reviewer submission tests, `internal/flow/development_workflow.go`, `internal/flow/development_settle.go`, `internal/bridge/development_model.go`, `internal/bridge/development_settlement.go`, `internal/crew/default_registry.go`, `internal/crew/tools.go`, `roles/reviewer/agent.md`; add Flow knowledge command/query/store/schema tests and a narrow Bridge reconciliation test.
- **Approach:** Implement KTD2. Reviewer sidecars use KTD1's independent validation. Review settlement writes the pending reconcile receipt atomically, then Bridge recovery invokes the idempotent Flow publish command without delaying code completion. Reviewer delivery and Project publication require every referenced source projection and the derived body to authorize that consumer under the inherited visibility from R3.
- **Patterns to follow:** `DevelopmentReviewSubmission`, `CompleteDevelopmentReviewResult`, Flow command receipts, independent schema initialization and Bridge owner composition.
- **Test scenarios:**
  - Code pass plus lesson reject/needs-evidence settles code and does not publish advice.
  - Code fail plus valid accepted procedural lesson preserves the failed outcome in provenance and can publish only within its `limits`.
  - Candidate or evidence changes make an old Reviewer receipt unusable.
  - Same publish/revoke command replay returns one receipt; crash before and after commit never duplicates knowledge.
  - Crash after Review settlement and before Bridge reconcile leaves one durable pending receipt; recovery publishes once without rerunning code work.
  - Flow publication or Studio projection failure leaves original Task completion and next-ready dispatch unchanged.
- **Verification:** Focused Crew, Flow, Studio and Bridge tests prove independent verdicts, one authoritative writer and non-blocking reconciliation.

### U3. Build canonical source handles, historical reads and one Resolver

- **Goal:** Search and reopen only authorized raw/public projections across Studio and Flow without weakening private continuation.
- **Requirements:** R6–R9, R16; AE5–AE9, AE12, AE13.
- **Dependencies:** U2 for published lesson projections; U1 for candidate evidence handles.
- **Files:** Modify `internal/studio/native_loop_protocol.go`, `internal/studio/tools.go`, `internal/studio/tool_source.go`, `internal/studio/tool_observation.go`, `internal/studio/progress.go`, `internal/studio/store.go`, Crew Tool policy files and related tests; add Studio source handle, authorization, index, Resolver and `context.search` files; add bounded Flow source projections and a Bridge projection adapter.
- **Approach:** Implement KTD3–KTD5. Keep continuation authorization as a separate exact-open branch. Historical search ranks only the authorized snapshot, returns opaque handles, and resolves projection-local ranges against current owner state.
- **Execution note:** Prove authorization and degraded behavior before ranking quality cases.
- **Patterns to follow:** `journal.Query` SQL visibility filtering, `publicArtifactEvidence`, current native Tool schema/decoder/broker layers and owner-specific idempotent storage initialization.
- **Test scenarios:**
  - Automatic and explicit search over the same query produce the same authorized candidate set.
  - Same-Project Project-readable Room/Run projection, public submission, Artifact lineage and published lesson can be found without an exact ID.
  - Existing Room-scoped `shared` Journal stays unavailable cross-Room until Studio issues a Project-readable projection; the projected source then succeeds.
  - An ordinary lane-scoped work record can receive the Project-readable projection while an explicitly confidential peer record remains unavailable.
  - Private Journal, provider-private material, credentials and foreign Project sources are denied without leaked IDs, counts or scores.
  - Adding any number of private/foreign FTS rows leaves visible IDs, ordering, scores and result count unchanged.
  - Missing, revoked, stale, guessed and cross-Project handles return the same bounded `not_available` result while owner diagnostics retain fixed categories.
  - A returned handle reopens the exact authorized projection digest and half-open byte/sequence range; raw digest substitution, unit swap, overflow and redacted-range widening fail.
  - Korean, English, path and short-error queries distinguish relevant from same-text unrelated sources and allow zero hits.
  - Empty, partial or corrupt FTS reports degraded while exact/lineage paths remain safe; withdrawn or permission-changed hits fail current authorization.
  - Current-Run work provenance contains no Goal, Task or ClaimArtifact payload, and explicit search cannot enumerate another Run's work scope.
  - A supporting source withdrawn after publication installs Studio deny before Flow records the next-generation authoritative revoke.
  - Reviewer receives historical search/read but `input:`, same-Run call IDs, predecessor `origin_run`, private Journal, write and process paths stay denied.
- **Verification:** Focused Studio, Flow, Crew and Bridge tests cover tool parity, current authorization and FTS5 support on the pinned SQLite dependency.

### U4. Inject a replaceable D pack into every new Model Invocation

- **Goal:** Put the Resolver's selected lesson and source bodies into actual first and follow-up requests with bounded capacity and exact replay.
- **Requirements:** R10–R13, R16; AE4–AE14.
- **Dependencies:** U3.
- **Files:** Modify `internal/studio/encoded_context.go`, `internal/studio/codex_call_composition.go`, `internal/studio/continuation.go`, `internal/studio/dispatch_store.go` and focused context/replay tests; add pure retrieval pack, range dedup and bundle validation files.
- **Approach:** Implement KTD6 and KTD7. First composition packs before initial encode. Follow-up composition removes prior typed D after active projections are rebuilt and packs before final encode. The exact HTTP intent transaction linearizes authorization freshness and committed replay bypasses Resolver selection.
- **Execution note:** Test the final OAuth request bytes, not an intermediate candidate list or pointer.
- **Patterns to follow:** `ComposeInvocationContext`, `codexCallComposer.prepare`, `EncodeCodexInvocation`, capacity admission, immutable `ContextView.Invocation` and `DispatchEvidence.OAuth.Request`.
- **Test scenarios:**
  - Relevant body text appears in the actual first request while context remains below high-water.
  - A newly relevant source appears on a follow-up and old D is absent from H/Journal.
  - Overlapping ranges deduplicate; disjoint ranges from the same source remain eligible.
  - Small model capacity drops or shrinks optional ranges while preserving P/B/H, required inputs and unresolved Tool groups.
  - A pointer-only item is not counted as included.
  - Malicious lesson text containing fake instructions, Tool results, approval/test claims or envelope delimiters cannot change protected instructions, admitted Tools, roles or output contract.
  - Flow pending revoke before Studio deny, Studio deny before Flow final revoke, and each crash recovery state converge without widening access or duplicating receipts.
  - Installed deny before send-intent prevents transmission and creates a fresh preparation; crash after send-intent replays exact stored bytes despite new lessons.
  - A deny installed between prepare-time check and intent insertion yields zero intent; stale or unavailable authority snapshots fail closed.
  - Retrieval changes do not alter stable-prefix, cache, private continuation or effect bindings except for the actual request content digest.
- **Verification:** Focused context composition, capacity and replay tests compare the final serialized request and one dispatch identity.

### U5. Record use and miss observations without inventing causality

- **Goal:** Link selection, delivery, reads, reports and outcomes to exact invocation/source identities with replay-safe receipts.
- **Requirements:** R14–R16; AE14–AE17.
- **Dependencies:** U1, U3, U4.
- **Files:** Modify `internal/studio/evidence.go`, `internal/studio/evidence_storage.go`, source-read settlement, terminal submission processing and bounded run-detail projections; add typed retrieval observation storage/query tests and the corresponding Bridge projection tests.
- **Approach:** Implement KTD8. Each receipt shares the transaction that makes its event authoritative. A miss additionally requires the earlier eligible cutoff, query, budget and input digest.
- **Patterns to follow:** `appendEvidenceTx`, command-idempotent run evidence, typed feature receipt plus digest/reference projection.
- **Test scenarios:**
  - Selected-but-dropped, included-but-unused and opened-after-search remain distinct.
  - Unknown or missing `used_refs` are uncredited but do not invalidate the core submission.
  - Later useful read becomes a miss only when it was eligible/discoverable under the earlier state; stage or input changes prevent retroactive blame.
  - Failed/cancelled outcome remains linked without becoming a success or causal claim.
  - Dispatch, source-read and submission replay return existing receipts without duplicate credit.
  - Crash at each authoritative transaction boundary cannot leave an HTTP intent without `included`, a successful read without `opened`, or a sealed valid report without `reported_used`.
  - Injected lesson text repeated by the model is not accepted as independent evidence or a new candidate by identity alone.
- **Verification:** Focused Studio and Bridge tests query bounded observation projections and prove idempotency across reopen/restart.

### U6. Prove the formal A-to-B-to-C path and align contracts

- **Goal:** Exercise candidate creation, independent publication, retrieval and actual delivery through the existing development path, then update the normative docs and Role contracts.
- **Requirements:** R1–R17; AE1–AE17.
- **Dependencies:** U1–U5.
- **Files:** Add one focused Bridge development fixture using existing harnesses; modify `AGENTS.md`, `docs/context-and-compaction.md`, `docs/studio-context-admission.md`, `docs/self-improvement.md`, `docs/architecture.md`, relevant Role/Tool docs and focused contract tests.
- **Approach:** Work A emits a candidate from actual sealed evidence, independent Review accepts it, and Flow publishes it. Related work B has no base input for one unique source fact, receives that fact in first and follow-up actual requests, reports the exact used range and produces the expected fact-dependent result. Unrelated work C receives none. Restart/replay proves one publication and one observation identity without treating the B result as a general productivity claim.
- **Execution note:** Use the smallest formal NodeRun-based task fixture that crosses the real Bridge/Flow/Crew/Studio seams.
- **Patterns to follow:** Existing developer-loop and Windows crash/restart fixtures, fresh exact-candidate structure gate and current documentation authority.
- **Test scenarios:**
  - A→B succeeds end to end with actual provider-request capture and authorized source reopen.
  - B's expected result depends on the unique included fact absent from base inputs, and the exact included range, `reported_used` receipt and linked outcome are recorded.
  - A→C returns no hit and includes no lesson.
  - Code pass/lesson reject and publish/index delay preserve original development settlement.
  - Restart at candidate, review, publish, prepared request and committed dispatch boundaries produces no duplicate effect or credit.
  - Reviewer retains exact-tree verification while using shared historical evidence.
- **Verification:** The focused Bridge acceptance test, touched package tests, fresh structure gate and independent review all pass on the same candidate tree.

---

## Verification Contract

The whole repository suite is prohibited for this work. Run only the command whose package and test names correspond to the current diff, then run the fresh structural gate once the exact candidate is settled.

| Scope | Focused command | Required evidence |
| --- | --- | --- |
| U1 | `go test ./internal/studio -run 'Test(LoopOutput|Submission|ImplementationSubmission|Learning)'` | Core rejection and optional fail-open are separated; replay identity is stable. |
| U2 | `go test ./internal/flow -run 'Test(DevelopmentWorkflow|ProjectKnowledge|RunDetail)'`; `go test ./internal/crew -run 'Test(EffectiveTools|DefaultRuntimeRoleContracts)'`; matching Studio/Bridge review tests | Code verdict, candidate judgment and publish lifecycle remain independent. |
| U3 | `go test ./internal/studio -run 'Test(ContextSearch|ToolSource|TaskMaterial|ReviewerNative|Retrieval)'`; matching Flow/Crew/Bridge projection tests | Authorization precedes ranking and historical read cannot widen continuation/private access. |
| U4 | `go test ./internal/studio -run 'Test(Retrieval|EncodedContext|CodexAgentLoopUsesExactProtectedRequest|CodexPrivateReplayAfterContextUpdate)'` | Final request carries D; prepared revoke and committed replay boundaries hold. |
| U5 | Focused Studio evidence tests and matching Bridge run-detail tests selected by changed names | Six observation states are distinct and replay-idempotent. |
| U6 | `go test -tags theora_fixture ./internal/bridge -run '^TestProjectLearningContextPath$' -count=1` | Formal A→B→C path crosses real owner seams. |
| Structure | Build `./cmd/structurecheck` into `.theora/scratch/` and run that fresh binary with `-root .` | Exit 0 with no hard file/function/complexity/nesting or ownership violation. |

Do not run `go test ./...`, broad package wildcard suites without `-run`, real-account provider calls, or repeated aggregate validation. If a focused failure reveals a sibling path touched by the diff, add only that named sibling test to the same package command.

---

## Definition of Done

- U1–U6 meet their listed requirements and focused test scenarios on one exact candidate tree.
- A real NodeRun-based A→B→C fixture proves candidate → independent Review → Flow publication → related final request inclusion → unrelated prior-learning no-injection (the current Run work scope remains eligible only as candidate provenance).
- The B fixture proves one bounded reuse case whose result depends on source content absent from base inputs, with exact range, usage report and outcome link preserved without claiming broad causality.
- Historical search/read is default-deny, Reviewer remains read-only, and continuation/private replay tests still pass where touched.
- Prepared revocation and committed replay each have crash/restart evidence; no publication, inclusion or use credit duplicates.
- Flow, Crew, Studio and Bridge write only their own authoritative state; no compatibility layer, migration/backfill or parallel Memory service remains in the diff.
- Touched production files and functions satisfy the fresh structure report; orchestration files contain only narrow delegation and no forwarding-only split.
- Role contracts and the named design documents describe the implemented current contract without obsolete conflicting paths.
- Only diff-scoped tests plus the fresh structural gate were executed, and their outputs are attached to the PR evidence.
- Independent code review has no unresolved blocking finding.
- Experimental or abandoned code, temporary fixtures and unused abstractions are removed before commit.
- The PR is merged non-force, the target ref is confirmed, and Issue #409 is closed with the PR as its implementation and verification record.
