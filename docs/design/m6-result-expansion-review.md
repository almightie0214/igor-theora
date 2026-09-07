# M6-T18 결과 정산·Graph 확장 연결부 점검

이 문서는 [M6-T18](M6-B5-PARALLEL-DEVELOPER-LOOP.md#m6-t18)의 worker source 점검과 회귀 검증 근거다. 독립 Reviewer PASS, GitHub Issue/PR 게시, merge admission 또는 다음 Task 진행 승인이 아니다. 독립 review와 git·queue·handoff는 relay가 소유한다.

## Exact 입력과 범위

- T17 선행 경계: `504445f7aac9aa7982b6847815eabdfe31ab8ff7`. 물리 resource alias 거부와 Run별 격리 계약을 유지하며 전체 T01–T05 리뷰는 반복하지 않았다.
- 점검 head/worker base: `d3f0aa7ec21e2ecb3eef23fc5527e403e294efef`.
- 입력 tree: `941b0fc7275a7f4166f753eb4a05218abf684c4c`.
- T06–T08 delta: 위 T17 commit부터 입력 head까지의 Flow expansion·정산·lineage 경계. 큐와 handoff 파일은 점검 입력에서 제외했다.
- 현재 규칙: [B5 expansion과 완료 판정](../graph-execution.md#b5-expansion과-완료-판정), [개발 template](../development-template.md), [개발 정산](../development-settlement.md).
- 이번 변경: `internal/flow/development_interlock_test.go`, `docs/development-settlement.md`, 이 점검 문서. Production source 변경은 없다. 최종 reviewed tree와 통합 identity는 relay가 확정한다.

## Source 점검 결과

| 경계 | 확인한 source와 evidence |
| --- | --- |
| 순수 계획·replacement | `PlanDevelopmentExpansion`, `developmentReplacement`, `validateDevelopmentReplacementBindings`: source-owned control closure와 전체 runtime dependency를 함께 검사하며 running/unknown-effect replacement를 거부한다. |
| 원자적 정산 | `settleFreshResult`, `persistDevelopmentRevision`, `developmentRevisionCAS`: Artifact/result, immutable revision, current projection, completion/event/receipt를 같은 transaction으로 반영한다. `TestDevelopmentSettlementRollback`과 `TestDevelopmentSettlementProcessCrash`가 rollback 및 lost-response replay를 고정한다. |
| Sibling CAS | `checkDevelopmentPreconditions`: snapshot-dependent 부분만 갱신하고 source delta를 비교한다. `TestDevelopmentSiblingConcurrentExpansion`, `TestDevelopmentSiblingRebaseRollbackAndReopenReplay`가 동시 revision과 재전송을 검증한다. |
| In-flight 권한 | `settlementLineage`, `sameRunBinding`, `sameNodeBinding`: intermediate revision까지 정의·권한을 비교하고 fixed input/policy를 확인한다. `TestDevelopmentSiblingBindingChangesRejectWithoutSettlement`가 변경 후 복원된 권한까지 거부한다. |
| Recovery·resume | `recoveryCandidates`, `resumeTarget`, `loadContinuation`: current projection과 원래 Run history를 구분한다. 기존 sibling recovery/resume 테스트와 새 interlock 테스트를 함께 실행했다. |
| Completion | `TestDevelopmentSettlementRoundsAndDownstreamFence`: round exhaustion, reopen 이후에도 Publish 및 downstream claim을 허용하지 않는다. |

확인된 production 결함은 없다. 문서 finding 하나를 수정했다: `docs/development-settlement.md`가 T08 이전의 nonterminal sibling history 임시 거부를 현재 제한으로 설명하고 있었다. 실제 lineage 수락·CAS 재계획·관측 변경 거부 규칙으로 갱신했다.

## 추가 연결부 회귀

- `TestDevelopmentSiblingUnknownEffectSurvivesExpansionAndReopen`: 같은 revision의 unknown-effect 관측 변경은 기존 plan을 거부한다. 순수 재계획 identity는 유지되며 독립 expansion 후 reopen에서도 quarantine과 봉인 result를 보존하고 독립 Fix만 claim한다.
- `TestDevelopmentSiblingLateResultCannotSettleResumedRun`: sibling revision 후 resume한 Run에서 과거 success를 거부하고 과거 suspension은 그대로 replay한다. 새 Run의 active slot·continuation을 보존하고 새 결과만 정산하며 Publish는 claim하지 않는다.
- 첫 focused 실행은 관측 변경 전 plan의 자동 수락을 기대하여 `ErrRevisionConflict`로 실패했다. Source의 명시적인 snapshot fence를 확인한 뒤 테스트를 거부→순수 재계획 검증으로 수정했다. 이를 production 결함이나 구현 red/green으로 기록하지 않는다.

## Windows native 검증

Attempt `M6-T18-d3f0aa7ec21e`의 relay `paths.tmp`에 출력을 보존했다.

| 실행 | 결과 | 로그 |
| --- | --- | --- |
| `go test ./internal/flow -run TestDevelopment -count=1` | exit 0 | `focused.log` |
| `go test -p 1 ./...` | exit 0, 전체 package 통과 | `suite.log` |
| `go vet ./...` | exit 0 | `vet.log` |
| `gofmt -l internal/flow/development_interlock_test.go` | 출력 없음 | 명령 결과 |
| `go build -o <task-tmp>/structurecheck.exe ./cmd/structurecheck` 후 fresh binary `-root .` | exit 0, complete, hard/blocking 0 | `structure.json`, `structure.stderr` |
| `git diff --check` | exit 0 | 명령 결과 |

구조 report의 기존 soft warning은 21개이며 이번 변경 파일의 finding은 없다. 다른 플랫폼 native/race 검증, 실제 provider/Git effect 및 후속 candidate/Gate/Review payload 인증은 이번 검증에 포함되지 않는다. Relay 독립 review에서는 이 delta와 영향 경계를 재검토하고 exact tree·non-force 통합·target ref 근거를 별도로 확정해야 한다.
