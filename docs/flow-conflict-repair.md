# Flow conflict repair 적용

이 문서는 `Root.ApplyConflictRepair`의 durable 적용 경계를 설명한다. 복구 방향의 authority는
[Maestro](maestro.md#bootstrap-integration-conflict-복구), 수정 실행의 authority는
[Fix admission](fix-assignment.md)에 있다. 이 API는 Git 실행·Studio admission·Task 성공을 대신하지 않는다.

## 입력과 인증

- Trusted graph publication이 `DevelopmentGraphTemplate.ConflictRepair`에 policy/scope/authority/budget
  reference, 허용 action, Task-wide `MaxRepairs`를 고정한다. 누락 policy는 실행을 거부한다.
  `DevelopmentTemplatePolicy.MaxRounds`도 별도로 적용한다. Agent step budget을 새로 만들지 않는다.
- [Maestro 결정](maestro-repair-decisions.md)의 `ConflictRepairCommand`를 그대로 전달한다.
  Flow는 `CommandID`와 `Digest`를 직접 재계산하고 source notification의 Project/Goal/Task/target,
  immutable source revision, 현재 execution revision, incident와 accepted analysis Run/Artifact/digest를
  transaction 안에서 대조한다. Model proposal 자체는 policy나 배정 권한이 아니다.
- `ExpectedHead`는 Studio가 관측하여 sender가 봉인한 exact OID다. Flow는 Git을 읽지 않는다.
  새 Prepare는 최신 H를 다시 읽고 새 Gate/Review를 거쳐야 하므로 이 필드는 게시 CAS 권한이 아니다.
- Source와 같은 branch의 모든 Run history, active Run, target의 미정산 intent, graph slot과 기존
  예약을 검사한다. Receipt 또는 Maestro acknowledgment가 effect settlement를 대신하지 않는다.

## Atomic delta와 replay

```go
receipt, err := root.ApplyConflictRepair(ctx, command)
```

`ConflictRepairReceipt`는 source `Notification`, `Action`, 새 `Revision`, 생성된 `Nodes`를 돌려준다.
새 Run은 이 호출이 아니라 기존 `Claim`/dispatch가 만든다.

- `reprepare`: 기존 implementation/target/specification producer를 유지하고 새 Prepare → Gate →
  Review → parked Publish를 연결한다. 기존 preparation/gate/review Artifact는 새 round에 재사용하지 않는다.
- `original_implementer_resume` / `isolated_fixer`: 앞에 Fix를 추가하고 Fix의 새 implementation output을
  Prepare와 Review에 연결한다. Source는 accepted Conductor이며 가짜 ReviewVerdict를 만들지 않는다.
- `park` / `user_decision`: accepted source를 인증하고 event/receipt만 저장한다. 기존 conflict park,
  completion, unknown effect와 예약을 그대로 유지한다. 실행 policy 부재나 effect 미정산 상태에서도
  비실행 결정은 기록할 수 있다.
- Node/Edge/completion, immutable graph revision, projection, event, `flow_conflict_repairs`와 command
  receipt는 한 transaction이다. Conflict당 한 semantic command만 적용하며 다른 digest의 재요청은
  `ErrIdempotencyConflict`다. Exact replay는 runtime 초기화 전 reopen에서도 저장된 receipt를 반환한다.
- 기존 terminal Run/result를 수정하지 않는다. 대체된 대기 descendant는 새 revision에서만 retired/skipped다.
  Publish는 계속 parked이며 repair나 analysis 성공을 Task 성공으로 해석하지 않는다.

## Conflict 배정과 다음 consumer

`Node.ConflictRepair`의 `ConflictRepairMaterial`은 exact command, conflict evidence, 원 implementation
Artifact와 digest를 고정한다. `Root.ReadConflictRepair`는 active Fix claim의 input과 이 고정 값을 인증한다.
`ConflictFixAssignment`의 `FixMode`/`FixLineage`는 기존 계약을 그대로 사용한다.

- `SourceRun`은 accepted Conductor Run, `PreviousNodeRun`과 `ImplementationDigest`는 conflict Prepare가
  실제 소비한 implementation의 producer와 digest다.
- `PreviousRun`은 Studio의 opaque identity다. Flow는 봉인하지만 Studio manifest를 열어 검증하지 않는다.
  Studio consumer는 exact predecessor NodeRun, Crew, Lane/workspace, checkpoint, terminal/effect와
  cumulative usage를 기존 admission과 loop-claim 경계에서 검증해야 한다. 새 budget으로 초기화하면 안 된다.
- Fix의 `assignment` input에는 accepted `repair_proposal`을 연결하되 배정 authority는
  `Node.ConflictRepair.Command.Assignment`에만 있다. Review 전용 `ReadFixAssignment`는 이 입력을 거부한다.
  Bridge는 conflict Node에 `ReadConflictRepair`를 적용하고 Studio `AdmitConflictFix`로 전달한다.
  [Conflict Fix 실행](conflict-fix-execution.md)은 별도 인증 material을 기존 Run/Lane admission에
  연결한다. Review 전용 constructor나 일반 admission으로 우회하지 않는다.
- Repair 적용은 기존 target 예약을 해제하거나 이관하지 않는다. M7-T12의 effect-aware 정산 전에는
  새 Prepare의 target admission이 기존 예약에 막힌다. 이를 회피하는 별도 예약 owner는 추가하지 않는다.

## 검증

`go test ./internal/flow -run TestConflictRepair -count=1`은 두 배정의 claim/reopen, 잘못된 source·revision·
reference·assignment, effect/intent, policy/budget/round, 동시 replay, SQL write 실패 rollback과 실제 child
process의 commit 전후 crash를 검증한다. 새 completion은 Publish이며 중복 claim은 두 Run을 만들지 않는다.

Windows native 검증 로그는 relay session `M7-T10-97fee58b3290/tmp`에 있다.
`repair-red.log`는 구현 전 undefined API 실패, `repair-focused.log`는 focused green이다.
최종 `go-test-final.log`는 `go test -p 1 ./... -timeout 20m` 통과이며 Studio는 동일 tree의
`studio-test.log`에서 969초 실행 후 통과한 cache를 사용했다. 초기 전체 실행은 Studio 기본 10분
suite timeout, 병렬 owner 실행은 기존 `TestAgentLeaseSettlementRace` deadline으로 실패했고
`owner-tests-serial.log`의 직렬 재실행은 통과했다. `go-vet.log`와 fresh-build `structure.json` /
`structure.err`는 각각 `go vet ./...`, `structurecheck -root .` exit 0이다. 다른 플랫폼 native나
실제 conflict 수정·Git 게시를 검증했다고 주장하지 않는다.

M7-T10 base는 `97fee58b32905b0ce048f58f8c275ba394aead24`이다. 변경 owner는
`internal/flow/conflict_repair*.go`, graph canonical/validation/revision wiring과 integration schema다.
최종 head/tree는 worker가 만들지 않고 relay가 기록한다.

관련 결정은 [Conflict repair ADR](adr/conflict-repair-decision.md)를 따른다.
