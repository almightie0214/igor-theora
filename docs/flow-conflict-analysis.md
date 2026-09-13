# Flow conflict 분석 admission

이 문서는 Maestro가 소비하는 Flow command, durable analysis identity와 query 경계를 설명한다.
설계 권한은 [Maestro bootstrap conflict 복구](maestro.md#bootstrap-integration-conflict-복구)에 있다.
Maestro incident 저장, repair 결정, Studio provider 실행과 Git mutation은 이 API의 책임이 아니다.

## 설정과 요청

[ConflictAnalysisPolicy](../internal/flow/conflict_analysis.go)는 신뢰한 graph publisher가
`DevelopmentGraphTemplate.ConflictAnalysis`에 고정한다. 기존 graph는 이 값이 없으므로 fail closed한다.

- `ExecutorKey`: composition이 Crew의 `maestro-conductor` profile로 resolve할 executor key.
- `BudgetReference`: 승인된 Project 분석 정책의 exact reference.
- `MaxAnalyses`: 해당 Task에서 admission할 서로 다른 conflict 분석 수. 재전송으로 보충되지 않는다.
- `Retry`: 기존 NodeRun retry 정책. 분석 admission 수와 Run retry 수는 별개다.

이 정책은 [Agent Run budget](agent-run-budget.md)의 `max_steps`를 설정하지 않는다.
Tool authority와 역할 모델은 [Crew Conductor snapshot](crew-conductor.md)에서 따로 검증한다.
Command가 executor, role, scope 확장 또는 새로운 예산 값을 선택할 수는 없다.

```go
receipt, err := root.RequestConflictAnalysis(ctx, flow.RequestConflictAnalysisCommand{
    Project: notification.Project, Goal: notification.Goal, Task: notification.Task,
    CommandID: durableCommandID, Notification: notification.Identity,
    Incident: durableMaestroIncidentID,
    SourceRevision: notification.Revision,
    ExpectedRevision: currentTask.Graph.Revision,
    BudgetReference: currentTask.Graph.Development.ConflictAnalysis.BudgetReference,
})
```

Fresh admission에는 초기화된 Flow runtime이 필요하다. 소비자는 incident와 원 요청을 자기 store에
보존한 뒤 요청한다. `SourceRevision`은 notification의 불변 revision이고 `ExpectedRevision`은
`QueryBundle(ctx, project, goal, 0)`에서 읽은 현재 Task execution revision이다.
Notification의 H는 conflict 당시 관측이며 현재 Git head 확인을 대신하지 않는다.

## 원자성과 거부 경계

[RequestConflictAnalysis](../internal/flow/conflict_analysis.go)는 다음을 한 transaction에 적용한다.

1. 저장된 notification의 Project/Goal/Task, source revision과 현재 execution revision을 대조한다.
2. source가 현재의 non-retired Prepare이며 동일 Run에서 park되어 있는지 확인한다.
3. 고정된 budget reference와 Task 분석 횟수, source branch의 Run/effect 정산을 검증한다.
4. 미정산 target intent, 해당 graph의 active/quarantined slot, stale target reservation을 거부한다.
5. 분석 Node, 기존 Publish completion으로 향하는 `RequiresSuccess` 대기 edge, 새 graph revision,
   Node/Task/Goal projection, notification ack, event와 admission/command receipt를 저장한다.

거부는 새 Node/Run을 만들지 않으며 원래 conflict park와 target 예약을 보존한다. 현재 구현은
같은 graph에 slot이 남아 있으면 보수적으로 거부한다. Unknown effect의 후속 정산이나 target 예약
해제는 별도 경계이며 acknowledgment로 우회하지 않는다. Claim 직전에도 source/effect를 재검증한다.
이때 안전 조건 불충족은 분석 후보만 제외하여 독립 ready 작업을 막지 않는다. 다른 후보가 없으면
`integration_wait`를 반환하며, DB·무결성 오류는 대기로 숨기지 않고 Claim 오류로 전파한다.

분석 identity는 versioned `commandDigest("conflict_analysis_node", [project, notification])`의 hex에
`/analysis`를 붙인다. `flow_conflict_analyses`는 notification별 단일 admission을 강제한다.
같은 command 또는 CommandID만 바뀐 동일 요청은 sealed receipt를 반환한다. Incident, revision,
budget 등 나머지 내용이 바뀌면 `ErrIdempotencyConflict`로 거부한다. 재전송은 runtime 초기화 전에도
가능하며 새 graph revision이나 Run 권한을 부여하지 않는다.

## 실행·결과 조회

[기존 Claim/DispatchReady](../internal/flow/claim.go)만 분석 Node를 실행할 수 있다. Admission은
직접 callback, provider 또는 별도 model loop를 호출하지 않는다. `ReadClaimMaterial`의
`Node.ConflictAnalysis`는 source notification 전체, incident, expected revision과 budget reference를
exact claim에 전달한다. 초기 `Publish`에 caller가 이 material을 위조하여 넣는 것은 거부한다.

Node contract는 outcome `analyzed`, output port/type `repair_proposal`, version `1`이다.
기존 `Settle`이 결과를 저장한다. Flow의 이 단계는 generic Artifact 무결성을 검증하며 제안 내용의
의미적 승인으로 해석하지 않는다. 신뢰한 Studio adapter는 Crew의 `ValidateRepairProposal`과
source binding을 검증해야 한다. 분석 Node 성공은 Task 성공이 아니며 기존 Publish completion
목록과 conflict source park를 보존한다.

```go
observation, err := root.QueryConflictAnalysis(ctx, project, notification.Identity)
// observation.Receipt: 동일 Node와 admission revision
// observation.State / AcceptedRun: 현재 projection
// observation.Proposal: 성공한 accepted Run의 digest-검증된 ClaimArtifact, 아니면 nil
```

[QueryConflictAnalysis](../internal/flow/conflict_analysis_query.go)는 reopen 직후 runtime 초기화 없이
동일 read transaction으로 scope/current projection/accepted payload를 읽는다. 다른 Project의
notification은 `ErrNotFound`다. 세부 frontier, retry, slot 상태는 기존 `QueryRuntime`으로 읽는다.

## 검증과 후속 소비 경계

M7-T15의 base는 `5e891c40beffe4a6f42e364f117956c72ce159fe`다. 변경 owner는
`internal/flow/conflict_analysis*.go`, graph canonicalization/validation, integration claim/schema다.
Worker는 commit/head를 만들지 않으며 최종 tree identity와 통합 판정은 relay가 기록한다.

- `go test ./internal/flow -run TestConflictAnalysis -count=1`: admission/replay, 동시 command,
  claim 중복 방지, Bridge reopen/recovery, stale scope/revision, 소진 budget, unknown effect/intent,
  forged initial material, accepted-result query와 Publish completion 보존.
- `TestConflictAnalysisAtomicRollback`: graph/node/event/ack/admission/command write 실패 rollback.
- `TestConflictAnalysisProcessCrash`: 실제 child process를 commit 전/후 종료하고 SQLite reopen으로
  partial write 부재와 응답 유실 replay를 확인한다.
- 구조 gate는 [공통 실행 계약](design/B3-B7-IMPLEMENTATION-PLAN.md#공통-검토와-merge-admission)을 따른다.
  Windows native 결과이며 다른 플랫폼 native 또는 실제 provider 실행을 의미하지 않는다.

로그는 relay session `M7-T15-5e891c40beff/tmp`의 `analysis-red.log`, `flow-test.log`,
`adjacent-test.log`, `vet.log`, `structure.json`, `structure.stderr`에 보존한다.

M7-T08은 이 command/query를 Maestro의 durable incident와 연결한다. Studio native loop는 현재
`repair_proposal`의 원 Role JSON을 보존하고 Bridge가 Crew 형식과 exact Flow source를 검증해
accepted proposal 정산에 연결한다. 일반 프로젝트의 Conductor binding 및 process peer 연결과
실제 provider 실행 완료는 별개의 근거가 필요하다. 후속 repair revision은 analysis의 Publish 대기 edge를
보존하거나 명시적으로 새 completion 경로에 연결해야 하며 과거 analysis 결과를 rewrite하지 않는다.
