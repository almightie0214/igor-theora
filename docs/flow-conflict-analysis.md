# Flow conflict 조사 — common Investigation

Integration conflict는 별도 analysis lifecycle이 아니라 Flow의 **common Investigation** source다.
이 문서는 conflict evidence가 common Investigation으로 들어가고 Conductor 결과가 어떻게 인증되는지 설명한다.

## Source 생성

Target-managed Prepare가 정규화된 Git conflict를 반환하면 Flow settlement transaction은 같은 commit에서
다음을 수행한다.

1. 원 Prepare Run/result와 `IntegrationConflictNotification`을 immutable history로 저장한다.
2. `InvestigationSource.Conflict`를 `flow_investigations`에 저장한다.
3. conflict receipt를 source identity에 맞춰 seal한다.
4. target effect가 settled임이 증명되면 기존 integration reservation을 release한다.
5. target effect가 unknown이면 reservation/quarantine을 그대로 유지한다.
6. 원 Prepare/Task는 성공으로 바꾸지 않고 parked/incomplete 상태를 유지한다.

Notification의 H/C/merge-base/reference bytes와 digest는 source evidence다. 이후 현재 Git head가 바뀌어도
그 원본을 rewrite하지 않는다.

`QueryIntegrationConflicts`는 이 durable history를 읽는 query일 뿐 두 번째 consumer가 아니다.
별도 acknowledgment 명령은 없다.

## Investigation admission과 실행

Conflict도 일반 source와 동일하게 `RequestInvestigation` → normal `Claim` → Studio Conductor loop →
`repair_proposal` Artifact 순서를 따른다. Node에는 `Investigation` material만 있고 conflict 전용 analysis
Node kind는 없다.

`ConflictAnalysisPolicy`는 이 경로의 policy 값으로 남는다.

- `InvestigateStops`: conflict source를 조사 대상으로 허용하는지 정한다.
- `ExecutorKey`: common Investigation executor를 고정한다.
- `BudgetReference`, `MaxAnalyses`, `Retry`: 기존 Flow budget/retry fence다.

이 policy는 별도 scheduler나 progress table을 만들지 않는다. Crew가 Conductor Role/Tool authority를,
Studio가 model/context/tool/workspace execution을 계속 소유한다.

실패하거나 소진된 analysis의 exact 결과도 현재 owner 관측에 남긴다. `MaxAnalyses`와
retry allowance는 유지하지만, 이것만으로 선택한 Task의 완료 의도를 버리지 않는다.
Maestro는 [완료 경로 복구](execution-recovery-contract.md#task-완료-의도와-단일-start)를
재평가하며 안전한 작업에는 새 Conductor 호출 없이 continuation/fresh 결정을 전달할 수 있다.
accepted implementation·publication과 unknown effect는 기존 conflict/integration owner의
검증·정산을 우회하지 않는다.

## Proposal과 적용 전 인증

Conductor 제출은 일반 `InvestigationPlan`이며 conflict에 대해서만 bounded `Conflict.Action`을 가진다.
모델은 Graph ID, raw delta, 새 권한이나 publish authority를 정하지 않는다.

Flow `ApplyInvestigation`은 exact accepted analysis Run/proposal Artifact/digest와 source result를 대조한다.
Conflict plan에서는 추가로 현재 graph/policy/scope/effect와 action을 검증한다. Bridge는 Flow가 직접 읽을
수 없는 현재 target head와 Studio implementation/workspace provenance를 typed owner proof로 조합할 뿐,
단계를 선택하거나 progress를 기록하지 않는다.

Unsafe/stale proof는 공통 `revise_plan` 결정으로 fail closed한다. 같은 accepted command의 replay는 기존
common command receipt/decision을 반환하고 Graph를 다시 만들지 않는다.

## 보존해야 할 경계

- moved head: Fix action은 stale source head에 적용하지 않는다. `reprepare`는 다음 fresh Prepare가 현재 H를
  다시 읽는 조건으로 허용할 수 있다.
- unknown target effect: 조사/계획이 이를 settled로 바꾸거나 reservation을 풀지 않는다.
- bad source/revision/evidence/authority: 새 repair branch를 만들지 않고 common replan/stop으로 남긴다.
- analysis 성공: 원 conflict Task 성공이나 Publish 권한이 아니다.
- restart: common Investigation source/proposal/decision과 기존 Run receipt를 재사용한다. 전용 conflict
  analysis runner를 선택하지 않는다.

## 회귀 근거

- `TestConflictInvestigationUsesCommonAnalysis`
- `TestIntegrationConflictRollback`
- `TestIntegrationConflictCommonReceiptIsSealedWithSource`
- `TestInvestigationConflictUnsafeFixReplansWithoutGraphMutation`
- `TestInvestigationConflictPolicyAndEffectFencesReplan`
- `TestInvestigationConflictApplyRollsBackGraphWhenDecisionWriteFails`
- `TestInvestigationApplyStorageFailureAndReopenReplay`

Legacy `RequestConflictAnalysis`, `QueryConflictAnalysis`, `Node.ConflictAnalysis`와
`flow_conflict_analyses`는 현재 contract에 없다.
