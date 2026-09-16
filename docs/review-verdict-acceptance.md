# Flow structured Review verdict 수락

이 문서는 Flow의 [`ReviewVerdict`](../internal/flow/review_verdict.go) payload와 [`SettleDevelopmentResult`](../internal/flow/development_settle.go)의 atomic 수락 경계를 설명한다. 독립성은 [Reviewer 정본](agents-and-runtime.md#독립-reviewer), Studio 입력은 [Reviewer packet](reviewer-packet.md), graph/result transaction은 [development settlement](development-settlement.md)가 소유한다. Provider dispatch, Fixer 배정과 publish는 이 계약의 책임이 아니다.

## 신뢰 경계와 입력

Review claim의 `preparation`·`gate`는 이미 저장된 Flow Artifact binding이다. Settlement는 현재 Run lineage를 검증한 뒤 그 fixed input을 같은 transaction에서 읽고 digest·producer·type·version을 확인한다. Reviewer가 제출한 path로 외부 파일을 읽거나, 제출된 gate outcome을 authority로 사용하지 않는다.

- `preparation_result`는 기존 Bridge `PreparationArtifact`의 clean envelope다. `Candidate`가 있어야 하며 conflict는 거부한다.
- `gate_report` payload는 `ReviewGateEvidence{Binding, Outcome}`다. `Binding`은 `Candidate` object/digest, `Head`, `Commit`, `Tree`, `Gate` path/digest를 포함한다. `Outcome`은 `pass` 또는 `hard_violation`이다.
- 신뢰된 gate executor composition은 Studio의 exact gate receipt와 canonical report·exit consistency를 인증한 뒤 이 payload를 생산해야 한다. Flow는 Studio의 filesystem이나 table을 직접 조회하지 않는다. `operational_failure`를 successful gate evidence로 정규화할 수 없다.
- Candidate reference는 preparation과 gate에서 같아야 한다. Head/commit/tree는 gate가 인증한 exact Git object ID이며 verdict와 바이트 단위로 같아야 한다. SHA-1·SHA-256 lowercase full object ID를 허용한다.

`ReviewCandidateReference`와 `ReviewGateReference`는 Studio reference의 직렬화 형태를 소비하는 Flow-owned value다. 외부 reference를 Flow Artifact `Sources`로 쓰지 않는다. [Bridge 개발 executor](bridge-development-execution.md)는 Studio packet의 exact binding과 fixed Flow inputs를 대조한 뒤 이 payload 계약으로 정산한다. Flow 자체는 Gate/Reviewer를 dispatch하거나 Studio filesystem을 읽지 않는다. 기존 opaque gate payload는 Review 수락에서 실패 폐쇄된다.

## Structured output

`flow.development.review_result`, version `1`의 payload는 다음 Go value를 JSON으로 직렬화한 형태다. JSON field 이름은 exported Go field 이름이다.

```go
flow.ReviewVerdict{
    Version: 1,
    Binding: fixedGate.Binding,
    Verdict: flow.DevelopmentChangesRequested,
    Findings: []flow.ReviewFinding{{
        ID: "finding-1", Severity: "P1",
        Path: "internal/flow/example.go", StartLine: 10, EndLine: 14,
        Summary: "Reject stale evidence",
        Detail: "Validate the fixed candidate binding before accepting success.",
    }},
}
```

`SettleCommand.Outcome`은 payload의 `Verdict`와 같아야 한다. `pass`는 gate pass와 빈 배열 `Findings: []`를 요구한다. `changes_requested`는 최소 하나의 finding을 요구하며 hard violation evidence도 소비할 수 있다. Finding은 고유 ID, `P0`–`P3`, literal repository-relative path, 1-based inclusive line range, 비어 있지 않은 summary·detail을 갖는다. Path의 traversal·absolute path·Git metadata reference는 거부한다. Source path의 실제 존재 여부나 finding의 사실성은 이 schema validator가 증명하지 않으며 독립 Reviewer와 후속 Fix 검증이 소유한다.

잘못된 enum/version, 누락·null findings, unknown field, duplicate/case-alias JSON key, trailing JSON, malformed UTF-8, 과도한 중첩과 기존 1 MiB Artifact 한도 초과를 거부한다. Payload digest는 기존 `ArtifactOutput` 검증을 그대로 따른다.

## 원자성·재전송·완료

검증은 result·Artifact·revision·completion·event·receipt의 기존 단일 transaction 안에서 어떤 success write보다 먼저 실행된다. Invalid verdict나 binding은 전체 rollback이며 Run과 slot을 남겨 오류를 정산할 수 있게 한다. Operational failure·cancel·unknown effect는 기존 failure owner를 거치고 Review pass로 변환하지 않는다.

정상 verdict 수락은 Review NodeRun의 실행 성공이다. `changes_requested`는 기존 expansion을 요청한다. Target이 고정된 Graph의 `pass`는 Bridge가 먼저 검증한 retained candidate·gate·implementation과 pinned target 근거를 함께 요구한다. Flow가 Review 결과와 Publish readiness를 한 transaction에 기록하며 별도 후속 callback은 없다. 개발 Task와 후속 Task는 publish 확인 없이 완료·claim되지 않는다. 같은 accepted result는 restart/reopen 뒤에도 readiness를 포함한 봉인 receipt를 반환하고, outcome·payload·candidate 근거를 바꾸거나 새 result로 같은 terminal Run을 덮어쓰려 하면 기존 idempotency fence가 거부한다.

## 검증

```text
go test ./internal/flow -run "TestReview|TestDevelopment" -count=1
go test ./...
go vet ./...
```

Focused fixture는 malformed verdict, 다른 candidate/head/commit/tree/gate, hard violation pass, finding schema, JSON ambiguity, atomic rollback, 여러 review round와 sibling 결과, crash/reopen replay, sealed result 불변성과 publish 전 park를 검증한다. 기존 구조 gate는 task tmp에 새로 build한 `cmd/structurecheck` binary를 direct-run한다. 이 검증은 Flow의 Windows native 실행이며 live provider dispatch나 M7 publish를 수행하지 않는다.
