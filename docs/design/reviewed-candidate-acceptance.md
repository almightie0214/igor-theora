# 리뷰된 후보의 통합 검증

현재 개발 Graph는 Project Git 통합 대상을 필수로 갖는다. 과거 target-less B5 경로의 비게시 handoff는 지원하지 않는다. 일반 Graph와 resource-free Node는 유지한다. 과거 검증 기록은 Git 이력에 남는다.

## 정식 경로

정식 제품 경로의 검증은 Bridge의 `TestProjectDevelopmentAuthoringPipeline`과 `TestDevelopmentFullTask`가 담당한다. 전자는 일반 Task 등록·scope 승인부터 시작하며 후자는 구현 결과 → Prepare → 현재 repository checker → 독립 Review → non-force 게시·target ref 확인을 검증한다. Windows의 `theora_fixture` 테스트는 HTTP를 synthetic transport로 대체하며 실계정 성공 증거가 아니다.

## Owner 경계의 회귀

`TestDeveloperLoopReviewedPublicationReady`는 SQLite Flow/Studio, 실제 로컬 Git과 현재 checker를 연결한다. 두 Implement는 서로 다른 worktree에서 동시에 실행한다. A의 conflict는 원본 참조와 정규화 evidence 및 source artifact를 보존해 Flow에 정산하며, Flow가 보존된 effect와 intent를 검사한 뒤 scheduling reservation만 해제한다. Studio의 conflict workspace 격리와 원본은 유지된다. B는 같은 대상의 예약을 얻어 새 Prepare/Gate/Review를 거친다.

B의 changes_requested 뒤에는 원 구현자의 Fix 결과로 새 candidate·gate·review를 만든다. 새 pass와 재시작 뒤 exact manifest/result replay를 검증한다. Publish가 reserved readiness로 열릴 수 있지만 Task/후속 업무의 성공이나 Git mutation 권한을 대신하지 않는다. 이 fixture의 executor와 verdict는 deterministic local 자료이며 실제 모델이 finding을 판단했다는 증거가 아니다.

`TestIntegrationAcceptanceReviewedTreeAfterLostResult`는 같은 현재 계약에서 정확한 검증 candidate를 non-force로 반영하고, 응답 유실 뒤 durable intent와 target ref를 조회해 정산한다. 확인 전에는 downstream Task가 완료되지 않으며, 재전송이 새 mutation 권한을 발급하지 않아야 한다.

## 보존해야 하는 증거

- Implementation: commit/tree/base와 Task/Run provenance, retained Git object.
- Candidate: target pin, 준비 시점 head, merge commit/tree, merge base/strategy와 implementation reference.
- Gate: exact candidate/head/commit/tree, 승인 scope, fresh build/check 결과와 원 stdout/stderr.
- Review: 고정 입력·candidate·gate digest에 묶인 verdict와 immutable Studio manifest/Flow receipt.
- Publication: 검증된 exact commit의 non-force 반영과 target ref 확인, durable intent의 미정산 여부.

재개·동시 정산·unknown effect 보존은 Flow의 현재 Implement sibling 및 integration 회귀로 확인한다. 동일 target의 Review를 병렬로 실행하거나 별도 비게시 실행 계약을 만들어 검증하지 않는다. 구조 gate는 루트 AGENTS와 수치 정책을 동일하게 적용한다.
