# Project 실행 설정 command

이 문서는 Flow의 실행 budget 설정 API와 소비 경계를 설명한다. 권한 소유권은
[Provider 설정](provider-accounts-and-rotation.md#1-소유권과-설정-범위), 행동 횟수와 budget 의미는
[Agent Run 정책](agent-run-budget.md)을 따른다. 별도 scheduler나 소비량 ledger를 정의하지 않는다.

## 저장·조회

- `flow.Root.UpdateExecutionPolicy(ctx, caller, command)`는 `ExpectedRevision` CAS로
  `ExecutionPolicyReceipt`를 저장한다. 최초 revision은 1이다.
- `ExecutionPolicyCaller`는 인증된 server composition이 공급한다. Project·operator·principal과
  Crew/Project budget 상한의 authority revision을 검증한다. client payload에서 caller를 decode하지 않는다.
- 같은 Project/command ID/principal/payload 재전송은 과거 receipt를 반환한다. 변경된 payload나
  principal은 `ErrIdempotencyConflict`, 새 command의 stale revision은 `ErrExecutionPolicyStale`다.
  권한 회수는 replay 전에도 검사한다. 과거 receipt 반환은 현재 budget 상한에 대한 새 승인이 아니다.
- `QueryExecutionPolicy(ctx, caller, project, revision)`은 승인 receipt를 읽는다. 0은 최신 조회이고
  반환 revision 0은 미승인이다. 특정 revision은 immutable history를 반환하며 없는 revision은
  `ErrNotFound`다. Query는 event·실행 상태를 쓰지 않는다.
- Receipt에는 principal, reason, authority revision, 두 budget 상한, 승인 limits와 content digest가 남는다.
  `flow_execution_policies`와 기존 `flow_receipts`/`flow_events`가 같은 transaction에서 commit된다.

예: 현재 receipt의 revision을 `UpdateExecutionPolicyCommand.ExpectedRevision`으로 보내고,
응답의 `Revision`과 `Digest`를 보관한다. 재접속 때 그 revision을 query하면 정확한 승인 내용을
대조할 수 있다. 최신 설정 확인에는 별도로 revision 0을 query한다.

## Budget 보존

`ExecutionBudget`의 네 자원 차원은 Studio `BudgetSnapshot`의 ceiling에 대응한다. `nil`은 미지정이고
명시적 0은 해당 자원 사용을 허용하지 않는다. 스텝 수는 계량값이며 예산 설정·차단 조건에 포함하지 않는다.
유한한 Crew 또는 Project 상한이 있으면 그 차원을 미지정으로 우회할 수 없다.

설정은 새 admission에 사용할 policy이며 balance나 충전 command가 아니다. Studio의 기존
`claimBudget`/`approveBudgetLimits`가 소비·미정산 usage·retry/Fix lineage를 소유한다. 설정 revision을
모든 Run의 `BudgetReference`로 복사하면 안 된다. 그 reference는 기존 accounting scope에 대한
명시적 새 승인이고 scope 간 재사용도 금지된다. Pricing과 이전 Run identity는 설정 payload가 아니다.

## 현재 구현 경계

설정 command/query는 budget 승인과 immutable history만 제공한다. 작업 admission은 dependency와 exact
resource/effect 충돌을 따르며 설정이나 runtime의 숫자형 작업 수를 사용하지 않는다. Bridge composition은
고정 policy를 provenance와 함께 Studio budget에 매핑하며 기존 Run snapshot·소비량을 변경하지 않는다.
최신 설정을 dispatch 시점에 다시 읽어 기존 Run에 덮어쓰면 안 된다.

검증은 `internal/flow/execution_policy_test.go`와 `execution_policy_safety_test.go`에 있다.
CAS·중복/경합·권한 거부·rollback·history/reopen과 budget provenance 보존을 검증한다.
