# 개발 결과와 expansion transaction

Flow의 개발 Graph 결과 수락·revision 게시·projection 원자성을 설명한다. 의미 규칙은 [B5 expansion 정본](graph-execution.md#b5-expansion과-완료-판정), port와 순수 계획은 [개발 template 계약](development-template.md)이 소유한다. 이 경계는 Git/model/Tool 실행, Reviewer payload 인증, Fixer 배정 또는 target ref 게시를 수행하지 않는다.

## Owner boundary

- `ExecutionGraph.Development *DevelopmentGraphTemplate`: 개발 Graph의 opt-in이다. `Policy`, stage별 `Executors`와 `DevelopmentNodeBinding{ID, Stage, Round, BranchID, Retired}`를 immutable definition/digest에 포함한다. 없는 Graph의 canonical JSON과 정적 B2 검증은 유지한다.
- `Root.Publish`: stage의 전체 input/output/outcome과 executor/retry policy, planner와 동일한 control-only topology를 검증한다. `Consumes`만으로 연결하여 non-Publish leaf를 숨긴 Graph는 실행 전에 거부한다. 최초 round만 허용하고 Publish projection은 처음부터 parked다. 실행 후 일반 static replacement는 계속 `ErrRevisionLocked`다.
- `developmentDefinition`과 `CompleteDevelopment*Result`: stage·Role·입출력·outcome 의미와 Review/Gate/Agent typed 결과를 한 workflow 경계에서 해석한다. provider wire와 Git 실행은 다루지 않는다.
- `Root.SettleDevelopmentResult(ctx, result, assignment)`: replay receipt를 먼저 확인하고 fresh 결과일 때만 현재 DB의 Graph·Node·Run/effect 관측으로 `PlanDevelopmentExpansion`과 `DevelopmentWorkflowApplication`을 호출한다. result, 새 Node의 `Consumes` binding, Graph 변경과 receipt를 같은 kernel transaction에서 수락한다. caller가 snapshot·다음 stage·binding을 공급하지 않는다.
- `Root.PlanDevelopment`와 `Root.SettleDevelopment`: 순수 계획·잘못된 plan/binding·CAS를 직접 검증하는 read-only/low-level adversarial test seam이다. 정상 Bridge 실행 경로는 사용하지 않는다.
- `SettleReceipt.Expansion`: 수락된 plan과 identity/result digest/expected revision/snapshot digest를 보존한다. 기존 command/result receipt와 append-only expansion event가 같은 commit에 들어간다.
- `SettleCommand.ReviewIntegration` / `SettleReceipt.Readiness`: target이 고정된 Graph의 Review pass는 검증된 외부 candidate 근거를 필수로 전달한다. Flow가 같은 branch/round의 후속 Publish를 결정하고 readiness를 결과와 같은 transaction에 기록한다. 별도 readiness 호출은 없다.

정상 호출과 replay 예시는 `internal/flow/development_workflow_test.go`의 `TestDevelopmentWorkflowSettlementReplayDoesNotConsumeAnotherRound`다. seed producer는 fixture의 context/assignment Artifact 공급자일 뿐 실제 Reviewer 인증이나 Fixer 배정 구현이 아니다. 제품 호출자는 승인된 executor에서 정규화한 `fix_assignment`와 그 source evidence를 공급해야 한다.

## 원자성과 실패 폐쇄

`settle_transaction.go`의 `settleFreshResult`는 하나의 `sql.Tx`에서 다음을 처리한다.

1. ExecutionID/current execution/current revision, call settlement와 result 계약 검증.
2. 현재 snapshot으로 plan 재계산, expected revision/snapshot digest 및 전체 plan 일치 검증.
3. 기존 Artifact 검증·저장, source Run/result/checkpoint와 slot 정산.
4. 새 execution 및 task Graph revision 게시. source 정산 이후 projection을 새 revision으로 복사하고 새 Node, `skipped(template_replaced)`, 새 completion을 설치.
5. Review pass의 candidate·producer·예약 binding 검증과 Publish readiness 저장. 외부 조회는 transaction 전에 완료되어야 한다.
6. park/skip/Task·Goal/frontier 판정, event와 command/result/expansion/readiness receipt 저장.

오류는 모든 쓰기를 rollback한다. 외부 effect callback은 없다. Reader와 Claim은 commit 전 또는 이후 snapshot만 읽는다. 과거 Graph·Run revision/fixed input/policy/result를 수정하지 않으며 retired Node 정의도 삭제하지 않는다. 순수 planner가 보지 않는 `Consumes`와 일반 Node를 경유하는 control Edge도 실제 Graph에서 검사한다. Replacement 밖으로 나가는 모든 dependency와 source 외부에서 들어오는 control dependency를 거부하여 다른 branch를 generic skip propagation으로 제거하지 않는다. 외부 Artifact context producer의 기존 binding 계약은 유지한다.

같은 command와 같은 result의 다른 command 재전송은 현재 실행권 또는 최신 revision 검사와 workflow 계획보다 먼저 봉인 receipt를 반환한다. plan이 오래되었거나 없어도 이미 수락한 결과에 새 round/event를 만들지 않는다. 다른 result digest는 `ErrIdempotencyConflict`다. 같은 revision에서 effect/state 관측만 달라진 low-level test plan은 `ErrRevisionConflict`로 거부한다. fresh 결과의 sibling revision 변경은 아래 lineage 검증을 거쳐 transaction 안에서 재계획하며 Agent/Tool을 재실행하지 않는다.

Review pass, conflict, round exhaustion과 Publish acknowledgement는 성공 completion이 아니다. Publish는 readiness 검증 전까지 parked이며 Review 정산 transaction 안에서만 준비 대기를 해제한다. Generic `Root.Settle`은 개발 stage 성공 결과를 expansion 없이 저장할 수 없다. operational failure/unknown effect는 기존 failure/quarantine 경계를 사용한다. Retired leaf 예외는 개발 template에만 적용하며 일반 AND/skip와 B2 completion은 바꾸지 않는다.

## Sibling revision과 in-flight lineage

`settlementLineage`는 claim revision부터 현재까지 모든 immutable bundle의 digest·연속성과 해당 Run의 Node 정의, incoming Edge, task/goal objective, 개발 branch·executor·policy를 검증한다. 현재 input Artifact binding과 저장된 fixed input/policy도 같아야 한다. 중간 revision에서 권한을 바꿨다가 되돌려도 `ErrStaleRun`이며 result/effect 쓰기 전에 거부한다.

`checkDevelopmentPreconditions`는 이전 execution revision의 plan을 현재 snapshot으로 재계산한다. Source-owned delta와 Artifact binding ID는 유지하고 snapshot precondition·revision·sibling completion leaf만 갱신한다. 독립 sibling의 running·retry·parked history 자체는 거부 사유가 아니다. Run의 claim revision은 고정하고 현재 Node projection만 갱신하며, recovery·resume·continuation도 revision을 가로질러 해당 Run의 history를 찾는다.

Unknown-effect sibling은 새 revision과 reopen 뒤에도 quarantine된다. 그 branch를 대체하거나 재실행하지 않고 독립 branch만 진행할 수 있다. 새 Run을 resume한 뒤 과거 result를 재전송해도 봉인 receipt만 반환하며 현재 Run의 slot을 해제하지 않는다.

## 현재 연결 한계

Candidate/Gate/Review 외부 근거 인증과 실행은 [Bridge 개발 stage composition](bridge-development-execution.md)이 기존 Studio executor를 연결한다. Flow workflow가 typed payload 의미와 다음 변경안을 정하고 kernel이 고정 producer 입력을 대조한다. Publish 활성화는 Review의 `SettleDevelopmentResult` transaction, Task 성공은 exact-ref evidence를 검증하는 `ConfirmIntegration`만 수행한다. Confirmed Fix assignment는 별도 trusted producer가 공급하며 Bridge가 자동 triage 권한을 만들지 않는다.

## 검증

M6-T07 base: `64432430eff176b9dcfec8425150fc9542104b86`. Windows native에서 다음을 수행한다.

- `go test ./internal/flow -run TestDevelopment -count=1`: 순수 계획, 단일 transaction, invalid plan/binding/Artifact rollback, stale observation, sealed replay, concurrent settle/claim, 다중 round exhaustion과 downstream fence.
- `TestDevelopmentSettlementProcessCrash`: 별도 test process를 commit 직전/직후 `os.Exit`로 종료한다. SQLite reopen 후 각각 전체 rollback과 lost-response receipt replay를 검증한다. 실제 provider/Git effect는 없다.
- `go test -p 1 ./...`, `go vet ./...`, 변경 Go 파일 `gofmt` 및 fresh `structurecheck`.

로그는 relay가 지정한 attempt `paths.tmp`의 `red.log`, `focused.log`, `suite.log`, `vet.log`, `structure.json`, `structure.stderr`에 보존한다. 다른 플랫폼 검증이나 relay 소유 독립 review·commit·통합 완료를 뜻하지 않는다.
