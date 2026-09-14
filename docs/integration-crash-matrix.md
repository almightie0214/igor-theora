# B6 통합·conflict crash matrix와 M8 소비 경계

M7-T14의 검증 evidence다. 현재 동작의 정본은 [게시 API](integration-publish.md), [conflict repair](flow-conflict-repair.md), [예약 정산](integration-reservation-settlement.md)이다. 이 문서는 milestone 완료 판정, relay handoff 상태 갱신 또는 production 자동 게시 활성화가 아니다.

## 변경 identity와 실행 환경

- Base/head: `df46b261657893d2d14a317228dc040bb4241b5d`.
- Base tree: `1e80530a6655b1dd071dc59b8696e41ede37c2bf`.
- 변경: `internal/studio/integration_acceptance_test.go`, 이 문서, `docs/inbox/publish-crash-fixtures-need-effectful-claims.md`.
- Worker는 commit/index를 변경하지 않는다. 변경 후 exact reviewed tree와 integration ref는 relay가 확정한다.
- Windows/amd64 native Go·SQLite·Git 및 실제 structurecheck build/실행. 외부 provider/model 호출, remote push, 다른 OS native 실행은 하지 않았다.
- 로그 기준 디렉터리: `C:/work/igor-theora/.relay/worker-sessions/M7-T14-df46b2616578/tmp`.

## 통합 fixture

[`TestIntegrationAcceptanceReviewedTreeAfterLostResult`](../internal/studio/integration_acceptance_test.go)는 기존 developer loop fixture를 재사용한다.

1. A/B의 구현 실행 구간을 중첩시키고 별도 worktree에서 immutable implementation을 캡처한다.
2. A에서 실제 Git conflict를 발생시켜 park한다. B는 실제 Prepare, 새 structural checker build/gate, 독립 Reviewer manifest와 deterministic pass verdict를 통과한다.
3. B의 exact candidate/gate/review binding으로 Flow durable intent를 만든다. 다른 tree와 replay mutation 권한은 거부한다.
4. H와 B 구현 commit에 서로 다른 메시지를 사용하고 그 차이를 검사하여 같은 timestamp 초에도 identity가 겹치지 않게 한다. 사전 staging된 전용 local bare target에서 게시 직전 ref=H 및 M≠H를 assert한 뒤 Studio expected-H transaction으로 exact M을 게시한다. 실제 ref의 commit/tree와 prepared/gated/reviewed binding을 대조하고 H→M ancestry를 확인한다.
5. Git 응답을 Flow에 정산하지 않고 DB를 닫고 다시 연다. Git 변경 전후 및 reopen 뒤 D가 claim되지 않는다. 원래 unknown intent만으로 read-only reconciliation한다.
6. 동일/다른 command ID confirmation을 반복해도 B만 완료되고 A는 parked다. D는 정확히 한 번 claim된다.

Review round 1 수정 후 `review-r1-green.log`의 첫 native 실행에서 기록한 실제 identity:

```text
C=8065c56c4e80ec05ea71ca73334dd4313cad0151
H=e34be3d66f40b8ae59226eedb08ecdd92d83a183
M=21a9ff4d40cd32a2986d5567f6b87894f7145f71
tree=16b0e4f3f993d6e9f94421ccdfef13489b5d736d
candidate digest=f0e71dd13f857c4a96bf233ceea6ac884a91bd709e20d2b1c1d5a05625eca414
gate digest=15154861c52c7da2dbfba03378d524f1a491f8deae96aacf45bdba8c9f541ea6
intent=74f2bdc5833d7df0c64222cce55967975940b4458735ece66881a9da37bdaa08
```

Git commit timestamp 때문에 재실행 OID는 달라질 수 있다. 테스트는 고정 OID 대신 해당 실행에서 나온 binding을 비교한다. Same-content candidate를 H=M이라고 추정하지 않으며 strict no-op은 아래 별도 fixture가 검증한다.

## Crash·안전성 matrix

모든 행은 아래 전체 패키지 분할 실행에 포함된다. 각 owner의 기존 fixture를 연결된 evidence로 사용하며, 하나의 production process에서 전 경로가 자동 실행됐다고 주장하지 않는다.

| 경계 | 실제 테스트 symbol / source | 고정하는 결과 |
| --- | --- | --- |
| 개별 준비 순서·restart | `TestIntegrationQueueDurableReadinessOrder`, [queue](../internal/flow/integration_queue_test.go) | event 순서 보존, 다른 구현 전체 완료를 기다리지 않는 예약 |
| Review 중 H 변화 | `TestPublishIntegrationExpectedOldRace`, [Git](../internal/studio/integration_publish_test.go); `TestIntegrationHeadChangeSameTreeRequiresNewHeadReview`, [Flow](../internal/flow/integration_head_change_safety_test.go) | 같은 tree라도 새 H에 Prepare/Gate/Review 필요; 이전 pass 거부, downstream pending |
| head-change 정산 crash | `TestIntegrationHeadChangeReceiptFailureRollsBackAllWrites`, `TestIntegrationHeadChangeConcurrentDuplicateCreatesOneRound`, 같은 Flow source | 부분 revision/receipt 및 무한 중복 round 금지 |
| 실제 non-force ref | `TestPublishIntegrationExactCandidate`, `TestPublishIntegrationCASBoundary`, `TestPublishIntegrationPreparedLockFencesWriter`, [Git](../internal/studio/integration_publish_test.go) | exact M, expected-old/direct-ref lock, 외부 writer fail closed |
| 게시 응답 유실 | `TestPublishIntegrationLostAcknowledgement`, 같은 Git source; `TestReconcileIntegrationLostResult`, [reconcile](../internal/studio/integration_reconcile_test.go) | commit dispatch 후 EOF; 응답 없이 intent만으로 반복 ref 확인 |
| 미확인 effect·crash fence | `TestReconcileIntegrationUnknownNeverReplays`, `TestReconcileIntegrationCrashFenceIsPreserved`, 같은 reconcile source | remote/다른 commit·tree/취소는 unknown; mutation·fence 자동 제거 없음 |
| 자동 진단·Maestro/Bridge reopen | `TestMaestroConflictBridgeAndMaestroRestart`, [composition](../internal/flow/maestro_conflict_integration_test.go) | Flow commit 응답 유실 후 같은 incident/analysis Node·단일 Run; typed policy 결정은 Task 완료 아님 |
| analysis crash | `TestConflictAnalysisProcessCrash`, [crash](../internal/flow/conflict_analysis_crash_test.go) | subprocess commit 전후 crash/replay, 중복 analysis claim 금지 |
| repair 재전송·crash | `TestConflictRepairReprepareAtomicReplay`, [repair](../internal/flow/conflict_repair_test.go); `TestConflictRepairProcessCrash`, [crash](../internal/flow/conflict_repair_crash_test.go) | reopen과 subprocess commit 전후 crash에서 하나의 receipt/repair claim |
| 두 수정 배정·실제 해결 | `TestConflictFixActualResolutionAndFreshCandidate`, [Studio](../internal/studio/conflict_fix_git_test.go) | 원 Lane 새 Run / 독립 Fixer workspace, 실제 충돌 해결·새 C·최신 H 재준비·기존 terminal 유지 |
| 해결 뒤 재검토 | `TestConflictRepairFixedCandidateKeepsReviewAndPublishFences`, [Flow](../internal/flow/conflict_repair_candidate_test.go); `TestDeveloperLoopReviewedPublicationReady`, [Studio](../internal/studio/developer_loop_test.go) | 새 candidate/gate/review, private resolver Lane을 review 권한으로 쓰지 않음 |
| conflict 중 같은 target sibling | `TestIntegrationReleaseConflictAllowsIndependentTask`, [release](../internal/flow/integration_release_test.go) | descendant/effect 정산 후 예약 해제; 독립 Task만 전진 |
| strict no-op·next | `TestIntegrationConfirmationNoopAndConcurrentReplay`, [confirmation](../internal/flow/integration_confirmation_test.go); `TestPublishIntegrationExactCandidate`/`TestReconcileIntegrationLostResult`의 `no-op` | H=M도 gate/review/ref 확인과 단일 정산 필요 |
| confirmation 직전 rollback·late Run | `TestIntegrationConfirmationRollback`, `TestIntegrationConfirmationAfterRecoveryPreservesRun`, 같은 confirmation source | 부분 완료/예약 해제/후속 ready 금지; 원래 terminal 결과 보존 |

## 검증 실행 결과

`go test ./... -count=1` 첫 실행은 `go-test.log`에 실패를 보존했다. 기존 `TestAgentLeaseSettlementRace`의 1초 deadline 경합과 Studio suite 기본 10분 timeout이 발생했다. 아래는 동일 source에서 모든 패키지/Studio 테스트 이름을 빠짐없이 분할하여 재실행한 결과다. 재실행에서 실패 테스트를 제외하거나 timeout/assertion을 완화하지 않았다.

```text
go test ./cmd/... ./internal/bridge ./internal/bridgewire ./internal/crew ./internal/flow ./internal/maestro/... ./internal/structurecheck -p 1 -count=1
go test ./internal/studio -run "^Test[A-F]" -count=1 -v
go test ./internal/studio -run "^Test[G-P]" -count=1 -v
go test ./internal/studio -run "^Test[Q-Z]" -count=1 -v
go vet ./...
```

- `core-test.log`, `studio-af.log`, `studio-gp.log`, `studio-qz.log`: 모두 exit 0.
- `vet.log`: exit 0.
- 최종 fixture 단순화 뒤 `go test ./internal/studio -run "^TestIntegrationAcceptance" -count=1 -v`: `acceptance-final.log`, exit 0. 구조 gate도 최종 source로 재실행했다.
- `baseline.log`: 기존 `TestDeveloperLoopReviewedCandidateHandoff` 변경 전 exit 0.
- `structurecheck.exe`를 `go build -o <tmp>/structurecheck.exe ./cmd/structurecheck` 성공 뒤 직접 `-root .` 실행: exit 0. `structure.json`, `structure.stderr`에 보존한다. Report complete, hard/blocking 0; 기존 soft warning은 완료 판정을 대신하지 않는다.
- Go formatting 및 `git diff --check` 확인. Rust/UI 변경이 없어 해당 gate는 비대상.

### Review round 1 재검증

P2 finding을 수락했다. 기존 H/C가 같은 parent/tree/metadata를 가지면 같은 초에 C=H가 되어 응답 유실 검증이 no-op으로 통과할 수 있었다. 서로 다른 commit 메시지와 게시 직전 ref=H, M≠H assertion으로 시간 의존성을 제거했다. Production 및 공통 fixture는 변경하지 않았다.

- 메시지 차이 assertion만 먼저 추가한 `review-r1-red.log`: 예상 실패, `target and implementation commit identities depend on timestamps` (exit 1).
- 수정 뒤 `go test ./internal/studio -run "^TestIntegrationAcceptanceReviewedTreeAfterLostResult$" -count=3 -v`: `review-r1-green.log`, 세 번 모두 통과 (exit 0).
- `go test ./internal/studio -run "^Test(PublishIntegration|ReconcileIntegration|DeveloperLoopReviewedCandidateHandoff)" -count=1`: `review-r1-regression.log`, strict no-op을 포함한 관련 회귀 통과 (exit 0).
- `go vet ./...`: `review-r1-vet.log`, exit 0. 새로 build한 checker의 `-root .` 실행: `review-r1-structure.json`/`review-r1-structure.stderr`, complete, blocking 0, exit 0.
- 수정 범위가 단일 test fixture와 이 문서이므로 이 round는 위 targeted 검증을 사용했다. 앞 절의 전체 분할 suite 결과는 review 수정 전 source의 결과다.

## M8에 연결할 실제 API와 제한

- Flow: `Root.QueryIntegrationQueue`, `Root.QueryIntegrationIntent`, `Root.QueryIntegrationConflicts`, `Root.RequestConflictAnalysis`, `Root.QueryConflictAnalysis`, `Root.ApplyConflictRepair`, `Root.ConfirmIntegration`을 기존 receipt/revision/digest 계약으로 소비한다.
- Studio/Bridge: `PublishAdmittedIntegration`은 fresh admission 한 번만, `ReconcileIntegrationIntent`는 원래 intent/Run으로만 호출한다. `IntegrationConfirmationCommand`가 trusted evidence를 정규화한다. UI는 이 내부 trust 경계를 직접 노출하거나 임의 ref/tree 성공을 제출하지 않는다.
- Conflict query/incident와 process health를 구분한다. Parked Task, quarantine된 resource, integration reservation, candidate/gate/review/ref evidence를 서로 다른 상태로 표시한다.
- Production Publish leaf는 여전히 `publish_unavailable`이다. 이 fixture의 test-only DB activation은 운영 API가 아니다. Local bare pinned target/object staging, executor dispatch, confirmation 정산을 묶는 활성화는 별도 wiring이 필요하다. Remote publish/observation transport와 credential은 비활성이다.
- Review 뒤 추가 Fix round는 기존 예약의 정산/reentry 절차를 생략할 수 없다. 단순 developer helper로 다음 Prepare를 claim하는 것을 운영 복구로 간주하지 않는다.
- 전체 conflict 자동 진단→실제 수정→게시를 live model로 수행한 evidence는 없다. 기존 typed analysis/policy·repair crash fixture, 실제 Git resolver·재검토 fixture, 새 게시/reopen composition의 합성 검증이다. M8 전체 완료/독립 마감 또는 M9 self-hosting cutover를 이 결과만으로 주장하지 않는다.
- UI scope preview/승인/claim fencing, 초기 입력의 Flow publish command, 모델·계정 설정과 운영 화면은 [M8 설계](design/M8-B6-UI-OPERATIONS.md)의 후속 범위다. 이 작업은 queue/handoff 상태를 전진시키지 않는다.
