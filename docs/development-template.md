# 개발 template 계약

Flow의 `internal/flow/development.go`는 개발 stage의 현재 단일 port·outcome·completion 계약을 정의한다. 실행 Graph 생성, durable expansion, Studio executor 및 Git publish를 활성화하는 API가 아니다. 동작 정본은 [초기 개발 template](graph-execution.md#초기-개발-template)과 [B5 완료 판정](graph-execution.md#b5-expansion과-완료-판정)이다.

## Public boundary

- `DevelopmentContract(stage)`: 기존 Flow `Port`를 사용하는 현재 stage 계약을 새 값으로 반환한다. port type은 `flow.development.*`다. 기존 `Port` 형식이 요구하는 `Version: 1`은 유지하지만 별도 template revision 체계는 두지 않는다.
- `DecideDevelopmentResult(stage, SettleCommand)`: outcome과 output port/type/version/digest를 검증하는 순수 판정이다. `DevelopmentDecision.Next`는 의미상 후속 stage이며 claim 권한이 아니다.
- `DevelopmentStageContract.CompletionLeaf`: Publish만 해당한다. completion 성공의 증거가 아니라 향후 completion leaf의 자격이다.

예를 들어 `DevelopmentContract(DevelopmentReview)`로 입력 계약을 읽고, `DecideDevelopmentResult(DevelopmentReview, result)`로 검증한다. Review `pass`는 `Next: publish_integration`, `TaskState: parked`, `ParkReason: publish_unavailable`이다. unsupported stage와 malformed result는 error다. 계약 변경은 구현·호출부·테스트·문서를 함께 수정하고 Git으로 추적한다.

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
- Review pass와 주장된 `ref_confirmed`도 `publish_unavailable` park다. fake Publish success는 없다.
- Implement/clean/Gate pass의 `TaskActive`는 순수 계약의 중간 판정일 뿐 실행 가능성이나 Task 성공을 선언하지 않는다.
- 이 API는 payload의 Git identity, gate report, reviewer verdict를 인증하지 않는다. 해당 executor와 evidence validator, atomic result/expansion transaction을 연결하기 전에 일반 `Root.Settle`로 이 계약을 실행 Graph에 우회 등록해서는 안 된다. 일반 B2 Graph 동작은 변경하지 않았다.

다음 소비자는 workspace receipt와 immutable implementation Artifact를 이 port 계약에 맞춰 제공한다. Flow Artifact `Sources`에는 기존 project-scoped Artifact ID만 들어간다. Studio 외부 reference는 payload에 보존한다. Expansion identity와 source result digest의 durable 연결은 후속 expansion 작업 범위다. 실제 Git 게시와 exact-ref evidence를 검증하기 전에는 Publish completion을 활성화하지 않는다.

## 검증 근거

M6-T01 base는 `cd22603023b78273a245829a3bf60eaaaf475565`다. 변경은 `internal/flow/development.go`, `internal/flow/development_test.go`와 이 문서다. worker는 새 commit/head를 생성하지 않는다.

`go test ./internal/flow -run TestDevelopment -count=1`은 stage별 중간 결과의 비성공, park reason, 잘못된 outcome·port version·digest·누락 output, operational failure·unknown effect 거부 및 반환 계약의 독립성을 고정한다. Windows native 검증이며 외부 provider/Git publish effect는 발생시키지 않는다. 구조 검사 및 전체 suite 로그는 해당 relay attempt의 `paths.tmp`에 보존한다.
