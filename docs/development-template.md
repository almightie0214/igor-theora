# 개발 template 계약

Flow의 `internal/flow/development.go`는 개발 stage의 현재 단일 port·outcome·completion 계약을 정의한다. 순수 stage 판정과 planner는 실행 권한을 부여하지 않는다. 명시적으로 개발 template을 고정한 Graph의 durable result/expansion은 [단일 transaction 경계](development-settlement.md)가 담당한다. Studio executor와 Git publish는 이 API로 활성화하지 않는다. 동작 정본은 [초기 개발 template](graph-execution.md#초기-개발-template)과 [B5 완료 판정](graph-execution.md#b5-expansion과-완료-판정)이다.

모든 development Graph는 신뢰된 Project의 `IntegrationGitTargetKey`를 필수로 고정한다. 빈 대상 등록과 과거 비게시 실행 분기는 없다. 일반 Graph와 resource-free Node는 이 개발 template 규칙과 구분한다.

## Public boundary

- `DevelopmentContract(stage)`: 기존 Flow `Port`를 사용하는 현재 stage 계약을 새 값으로 반환한다. port type은 `flow.development.*`다. `Port`는 이름과 content type으로 binding하며 고정 Version 필드는 두지 않는다. 순수 expansion도 이 현재 단일 계약을 사용하며 별도 template 계약 revision은 두지 않는다. 정책·구현·테스트를 함께 갱신한다.
- `DecideDevelopmentResult(stage, SettleCommand)`: outcome과 output port/type/digest를 검증하는 순수 판정이다. `DevelopmentDecision.Next`는 의미상 후속 stage이며 claim 권한이 아니다.
- `DevelopmentStageContract.CompletionLeaf`: Publish만 해당한다. completion 성공의 증거가 아니라 향후 completion leaf의 자격이다.

예를 들어 `DevelopmentContract(DevelopmentReview)`로 입력 계약을 읽고, `DecideDevelopmentResult(DevelopmentReview, result)`로 검증한다. Review `pass`는 `Next: publish_integration`, `TaskState: parked`, `ParkReason: integration_readiness_required`이다. unsupported stage와 malformed result는 error다. 계약 변경은 구현·호출부·테스트·문서를 함께 수정하고 Git으로 추적한다.

## Stage별 자료와 결과

아래 이름은 실제 port name이다. 모든 input은 필수 single binding이다.

| Stage | Input | Output | Outcome |
| --- | --- | --- | --- |
| Implement | specification, workspace | implementation | implemented |
| Prepare | implementation, target | preparation | clean, conflict |
| Gate | preparation | gate | gate_passed, gate_violation |
| Review | specification, implementation, preparation, gate | review | pass, changes_requested |
| Fix | assignment, implementation | implementation | fixed |
| Publish | preparation, gate, review | publication | ref_confirmed, head_changed |

`preparation_result`는 clean candidate 또는 conflict evidence를 담는 결과 port다. conflict에 candidate가 있다는 뜻이 아니다. Gate/Review도 실행 성공과 업무 판정을 구분하는 결과 port를 사용한다. operational failure와 unknown effect는 이 업무 outcome 경로에서 거부하며 기존 failure/effect owner에 남긴다.

Fix의 `fix_assignment`는 선택된 gate/review finding을 후속 expansion owner가 정규화할 입력이다. 서로 배타적인 Gate violation과 Review changes_requested를 AND로 연결하지 않는다. 기존 Graph AND/skip 및 branch completion 규칙은 수정하지 않았다.

## 실패 폐쇄와 다음 연결

- conflict는 `integration_conflict` park다.
- Gate violation, changes_requested, Fix 결과, head_changed는 후속 round가 아직 연결되지 않았으므로 `expansion_unavailable` park다.
- 순수 Review pass 결정은 `integration_readiness_required`로 Publish 준비를 요구한다. Target이 고정된 Graph의 실제 정산은 외부 candidate 근거를 검증하고 같은 transaction에서 readiness를 기록한다. 주장된 `ref_confirmed`는 exact-ref 확인을 대체하지 않으며 fake Publish success는 없다.
- Implement/clean/Gate pass의 `TaskActive`는 순수 계약의 중간 판정일 뿐 실행 가능성이나 Task 성공을 선언하지 않는다.
- 이 API는 payload의 Git identity, gate report, reviewer verdict를 인증하지 않는다. 개발 Graph는 `DevelopmentGraphTemplate`으로 소유권과 executor를 고정하고 `Root.SettleDevelopmentResult`로 workflow 계획과 성공 결과를 정산한다. 일반 `Root.Settle`은 해당 stage의 성공 결과를 거부하며 operational failure는 기존 failure 경계에 남긴다. 일반 B2 Graph 동작은 유지한다.

다음 소비자는 workspace receipt와 immutable implementation Artifact를 이 port 계약에 맞춰 제공한다. Flow Artifact `Sources`에는 기존 project-scoped Artifact ID만 들어간다. Studio 외부 reference는 payload에 보존한다. Expansion identity와 source result digest의 순수 연결은 아래 planner가 제공하며, durable 연결은 [result/expansion transaction](development-settlement.md)이 제공한다. 실제 Git 게시와 exact-ref evidence를 검증하기 전에는 Publish completion을 활성화하지 않는다.

## 순수 review round expansion

`internal/flow/development_expansion.go`의 `PlanDevelopmentExpansion(DevelopmentExpansionRequest)`는 완전한 `DevelopmentExpansionSnapshot`, source Node identity, 정규화한 `SettleCommand`로 다음 변경 계획을 계산한다. I/O나 mutable global state가 없으며 result 수락·Graph 게시·dispatch API가 아니다. 검증은 `development_expansion_validation.go`가 소유한다.

- Snapshot은 execution graph의 template control topology와 현재 state/effect/owner 관측이다. 기존 `ExecutionGraph`와 달리 Artifact `Consumes` binding이나 executor 권한을 담지 않으며 일반 `Root.Publish`에 넣을 수 없다. `DevelopmentExpansionNode.Stage`의 port 계약은 `DevelopmentContract`에서 읽는다.
- authoring 기본값은 `DevelopmentTemplatePolicy{MaxRounds: 15}`이며 예산 정책을 Graph에 고정한다. `MaxRounds`는 최초 round를 포함하며 NodeRun retry 예산과 별개다. `DevelopmentExpansionNode.BranchID`는 실제 branch 소유권 identity로 repair round 사이에 유지한다. 계약 버전이나 다른 template 선택자가 아니다. CAS용 `GraphRevision`은 그대로 유지한다. 운영 복구와 의미적 Review/Fix round의 분리는 [#323](https://github.com/almightie0214/igor-theora/issues/323)의 후속 수정 범위이며, 현재 기본값 15는 그 결함을 제거하지 않는 운용 여유다.
- `Identity`는 project, execution Graph ID, source Node와 BranchID, 기존 `canonicalResult`/`commandDigest("result", ...)`의 result digest, template policy로 결정한다. command 재전송 ID와 관측 Graph revision은 identity에 들어가지 않는다. 따라서 sibling revision CAS 후 재계획해도 같은 새 Node ID를 사용한다. 설치된 round의 중복 제출은 durable receipt owner가 먼저 처리해야 하며 planner는 ID 충돌을 거부한다.
- `changes_requested`와 `gate_violation`은 `Fix → Prepare → Gate → Review → Publish`의 새 round 및 typed `OnOutcome` control Edge를 만든다. Fix assignment는 해당 source finding의 정규화 입력이며, 서로 배타적인 Gate/Review 결과를 AND로 묶지 않는다. 실제 input Artifact binding과 Fixer 배정은 후속 owner의 책임이다.
- source의 전체 downstream closure가 같은 BranchID·round의 settled pending/parked branch일 때만 `ReplaceNodes`와 `ReplaceReason: template_replaced`를 낸다. Running, unknown/missing effect, terminal history, 다른 branch 소유권, sibling에서 들어오는 공유 AND dependency는 거부한다. 과거 NodeRun/result와 독립 sibling completion leaf를 유지한다.
- 생성된 round의 Fix `fixed` 결과는 동일 BranchID·round의 pending/settled Prepare로 향하는 typed `fixed` Edge가 있으면 추가 expansion 없이 `TaskActive`를 반환한다. 유효한 후속이 없으면 `expansion_unavailable` park를 유지한다. 다른 incoming AND dependency의 admission 판정은 바꾸지 않으며 독립 `DecideDevelopmentResult`도 기존 fail-closed 동작을 유지한다.
- source는 해당 Run의 running 또는 동일 digest가 봉인된 succeeded 상태여야 한다. outcome/output/type/digest, identity, topology/cycle, completion leaf와 생성 ID 충돌을 검사한다. 실패 시 부분 plan 없이 error를 반환한다. 실제 Run claim·권한·payload evidence 인증은 수행하지 않는다.
- Round exhaustion은 `round_exhausted`, merge conflict는 `integration_conflict`, 순수 Review pass 계획은 `integration_readiness_required`를 남긴다. 모두 source와 result digest로 findings/checkpoint evidence를 가리키며 기존 completion을 보존한다. 새 round의 Publish는 parked leaf로 설치한 뒤 동일한 Review 정산 transaction의 readiness 검증으로 준비를 해제한다. 계획 자체가 Task success나 publication 권한을 만들지 않는다.

소비 예시는 `internal/flow/development_expansion_test.go`의 `expansionFixture`와 `TestDevelopmentExpansionDeterministicRound`다. 결과의 `ExpectedRevision`·`SnapshotDigest`는 transaction 재검증 입력이고 `NextRevision`은 게시할 revision 번호다. `Root.SettleDevelopmentResult`는 exact replay를 먼저 반환하고 fresh source result/Artifact·evidence, stage input binding, Graph revision, replacement skip, completion/frontier, event/receipt를 **한 transaction**에 반영한다. 순수 `DevelopmentDecision`의 기존 `expansion_unavailable` fail-closed 동작은 유지한다. CAS 충돌은 계획 재계산 사유이지 Agent/Tool 재실행 사유가 아니다.

## 검증 근거

Review round 1의 P1/P2를 모두 반영했다. 새 template revision 필드·검증·digest namespace suffix를 제거하고 실제 `BranchID` 소유권으로 교체했다. `internal/flow/development_expansion_continuation_test.go`는 생성된 repair round의 Fix 결과를 다시 planner에 제출하여 추가 expansion 없이 진행하는지, 잘못된 stage/round/branch/edge/state/effect에서는 park하는지 고정한다. 수정 전 해당 정상 경로의 `expansion_unavailable` 실패를 `review-fix-red.log`에 보존했다. 수정 후 focused test, 전체 `go test -p 1 ./...`, `go vet ./...`, fresh 구조 검사(exit 0, hard/blocking 0, 변경 파일 soft 0)를 재실행했다. 같은 `paths.tmp`의 `review-fix-green.log`, `review-fix-suite.log`, `review-fix-vet.log`, `review-fix-structure.json`, `review-fix-structure.stderr`가 근거다.

M6-T06 base는 `504445f7aac9aa7982b6847815eabdfe31ab8ff7`이다. 추가 source는 `internal/flow/development_expansion.go`, `internal/flow/development_expansion_validation.go`, `internal/flow/development_expansion_test.go`이며 문서 변경은 이 정본이다. `go test ./internal/flow -run TestDevelopment -count=1`은 deterministic identity·입력 불변·Gate 전체 closure·다중 round·cycle·invalid output·exhaustion·unsafe replacement·sibling AND 격리·생성 ID 충돌을 검증한다.

Windows native에서 focused test, `go test -p 1 ./...`, `go vet ./...`, `gofmt` 및 fresh 구조 검사를 통과했다. 최초 `go test ./...`의 기존 `TestAgentLeaseSettlementRace`에서 deadline 실패가 발생했으며 해당 테스트 10회 재검증과 전체 suite 재실행은 통과했다. 로그는 relay attempt `M6-T06-504445f7aac9`의 `paths.tmp` 아래 `development-tests.log`, `go-test.log`, `lease-race-retest.log`, `go-test-serial.log`, `go-vet.log`, `structure.json`, `structure.stderr`에 보존한다. 구조 검사 exit 0, complete=true, hard/blocking=0이며 새 파일의 soft finding도 없다. 다른 플랫폼은 검증하지 않았다. DB mutation, provider/Git effect 및 durable expansion은 활성화하지 않았다.

M6-T01 base는 `cd22603023b78273a245829a3bf60eaaaf475565`다. 변경은 `internal/flow/development.go`, `internal/flow/development_test.go`와 이 문서다. worker는 새 commit/head를 생성하지 않는다.

`go test ./internal/flow -run TestDevelopment -count=1`은 stage별 중간 결과의 비성공, park reason, 잘못된 outcome·port type·digest·누락 output, operational failure·unknown effect 거부 및 반환 계약의 독립성을 고정한다. Windows native 검증이며 외부 provider/Git publish effect는 발생시키지 않는다. 구조 검사 및 전체 suite 로그는 해당 relay attempt의 `paths.tmp`에 보존한다.

ReviewVerdict와 FixAssignment도 하나의 현재 payload 형식만 사용하며 고정 Version field는 없다. Round·lineage·candidate binding·원본 digest와 producer Run 검증은 유지한다.

Review pass의 순수 판정은 게시 권한이 아니다. Flow가 같은 reserved Prepare/Gate/Review의 정확한 산출물과 producer를 검증한 뒤 Publish readiness를 같은 정산 transaction에 기록한다. 실제 non-force 반영과 target ref 확인이 완료되어야 Task가 성공한다.
