# Prepare conflict와 실패 evidence

이 문서는 Studio Prepare executor의 실패 산출물과 Bridge 소비 경계를 설명한다. 정책 정본은
[Conflict와 Maestro](graph-execution.md#conflict와-maestro)이며, 예약 해제·effect 정산·Maestro repair·publish는 이 executor의 권한이 아니다.

## Public boundary

- `studio.PrepareCandidate`는 clean 결과만 `CandidateReference`로 반환한다. 입력은 [실제 target H와 local object staging](integration-publish.md#실제-target-h와-local-object-staging)의 operator-pinned target과 exact 관측 H를 사용한다. Source의 같은 이름 ref는 H의 정본이 아니다.
- `studio.PreparationFailure`는 보존이 끝난 실패의 `Evidence`와 별도 `PreparationFailureReference`를 가진 error다.
  `Kind`는 `integration_conflict` 또는 `operational_failure`이며 `Effect`는 `quarantined`다.
- `studio.ReadPreparationFailure`는 exact command/intent에 묶인 local receipt를 읽는다.
  `studio.ReadPreparationFailureReference`는 승인된 repository와 content-addressed reference만으로 읽는다.
- `bridge.PrepareIntegrationArtifact`는 Flow Run/claim identity와 input Artifact source를 검사한다.
  conflict이면 `DevelopmentConflict`와 `preparation` output을 반환한다. payload에는 conflict reference만 있고
  candidate·claim token·local workspace receipt가 없다. Operational failure는 output 없이 error로 반환한다.

Bridge는 result를 settle하거나 Flow table에 쓰지 않는다. `DevelopmentConflict`는 기존 Flow contract의
`integration_conflict` park를 선택하지만, 호출자가 effect reconciliation을 마치기 전에 `settled`를 만들거나
workspace/target 예약을 해제하는 근거가 아니다. 같은 Prepare Run은 failure receipt 유무와 관계없이
미완료 intent를 자동 replay하지 않는다. 재진입은 기존 정산 owner와 새 Prepare Run 경계를 따른다.

## Evidence와 보존

Git `merge-tree --write-tree -z`의 exit 1과 완전한 machine-readable conflict records가 함께 있어야 conflict다.
취소·비정상 exit·잘린 출력은 operational failure다. 경로와 stdout/stderr는 byte 배열로 보존하여 공백·탭·개행·
비 UTF-8 경로를 변형하지 않는다. Stage mode/object/path, conflict message, H/C, merge bases, implementation
reference, strategy, Git version과 preparation/workspace lineage를 함께 보존한다.

Failure는 `refs/studio/preparation-failures/<digest>`에 create-only로 pin한다. Diagnostic graph는 H/C 및
conflict tree와 stage blob을 GC root 아래 보존하며 checkout하거나 valid candidate로 제출하지 않는다.
Local `failure.json`은 reference만 담고 `intent.json`을 대체하지 않는다. 부분 기록이나 retention 실패는
성공 evidence를 만들지 않으며 workspace를 quarantine 상태로 남긴다. Cancellation 뒤 retention만 최대
30초의 local context로 수행하고 merge를 재실행하지 않는다. 자동 pin release API는 없다.

## 검증 경계

`internal/studio/candidate_failure_test.go`는 실제 content conflict, GC, Git index lock 오류, retry 차단,
부분 receipt, digest/pin 변조와 byte-preserving parser를 검증한다. 기존 candidate tests는 clean merge,
rename, FF, no-op 및 target ref 불변을 계속 검증한다. `internal/bridge/preparation_test.go`는 Flow park
선택과 operational error의 business outcome 차단을 검증한다.

현재 연결은 trusted local executor API다. 자동 dispatch, 실제 effect settlement, Maestro incident/repair와
publish는 활성화하지 않는다. Failure reference만으로 Task 성공 또는 후속 claim을 허용하지 않는다.
