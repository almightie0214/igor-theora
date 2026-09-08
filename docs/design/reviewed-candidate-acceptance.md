# 병렬 reviewed-candidate 통합 검증

이 문서는 [M6-T16](M6-B5-PARALLEL-DEVELOPER-LOOP.md#m6-t16)의 test-only 통합 evidence와 M7 소비 경계를 기록한다. 제품 scheduler 활성화, 독립 Reviewer PASS, milestone 마감, relay-owned handoff 갱신이나 publish 권한 부여가 아니다. 최종 독립 review·exact reviewed tree·통합·M6 마감은 relay/coordinator 소유다.

## Exact source와 선행 evidence

- Worker base/head: `44d47edddf54c7684b5aa2e0d839e99649de7597`.
- 입력 tree: `04d3f27b9cb336b04cb93ad19512e0267467daa9`.
- 변경: `internal/studio/developer_loop{,_graph,_candidate}_test.go`, `internal/studio/worktree_test.go`, 이 문서. Production source/API/schema 변경 없음. Worker는 commit하지 않으므로 최종 delta의 head/tree는 relay가 확정한다.
- [T17](m6-t17-isolation-evidence.md): base `3d4c0b0`, tree `402a079a`; Windows resource alias finding과 수정/회귀. T18 입력이 확인한 통합 경계 `504445f7`을 재사용한다.
- [T18](m6-result-expansion-review.md): base `d3f0aa7e`, tree `941b0fc7`; atomic settlement, sibling CAS/unknown effect·late result, process crash 근거. Production finding 없음.
- [T19](m6-candidate-review-fix-review.md): base `882b6d1e`, tree `f5665a94`; ambiguous gate JSON finding, exact gate reference와 이전 round pass 거부 회귀. 현재 history의 통합 commit은 `53137dc`다.
- [T15](parallel-provider-validation.md): 현재 base `44d47ed`의 exact shared-group reservation 집합 assertion과 실패 정산/reopen 보존. HTTP 429/401을 종료 증거로 승격하지 않는 제한을 유지한다.

위 문서들은 worker 근거다. 독립 review 승인 원본을 대신하지 않는다. 이번 세션에서 외부 review 도구나 GitHub API를 호출하지 않았으며 기존 전체 구현의 독립 PASS를 새로 주장하지 않는다.

## 새 연결부 fixture

[`TestDeveloperLoopReviewedCandidateHandoff`](../../internal/studio/developer_loop_test.go)는 실제 SQLite Flow와 Studio, 로컬 Git, 현재 repository checker를 연결한다. 테스트용 Graph 구성은 [graph fixture](../../internal/studio/developer_loop_graph_test.go), 후보/Gate/Review 조합은 [candidate fixture](../../internal/studio/developer_loop_candidate_test.go)에 있다.

1. `Root.Publish`로 같은 Goal의 독립 A/B와 둘의 success를 요구하는 D를 등록한다. Fixture seed는 specification/target/workspace/assignment port를 공급한다. Flow table에 직접 seed하지 않는다.
2. `Root.DispatchReady`가 두 Implement claim을 발급한다. 각 active executor가 별도 owned worktree의 같은 `source.txt`를 쓴 뒤 barrier에서 기다린다. 두 진입을 모두 확인한 상태에서 workspace 내용·Run identity를 검증하고 immutable C를 capture/settle한다. 단순 goroutine 생성이나 시간 추정으로 overlap을 판정하지 않는다.
3. Target H는 두 worktree의 base와 diverged다. Fixed target Artifact와 실제 ref의 H를 비교하고 Prepare는 fixed implementation payload를 읽는다. A는 실제 Git conflict로 source-linked evidence를 남겨 park하고 B는 clean merge 후보 M으로 전진한다. Conflict workspace를 재사용하지 않는다.
4. B의 M checkout에서 현재 checker source를 새로 build/direct-run한다. `ReadStructuralGate`의 pass만 Flow `ReviewGateEvidence`로 projection한다. 승인된 trusted-local Windows profile이며 OS sandbox로 주장하지 않는다.
5. `AdmitReviewer`는 별도 Room/Lane과 exact packet을 봉인한다. Flow의 fixed implementation과 packet의 C provenance, candidate/gate reference, H/M/tree를 대조한다. Structured `changes_requested`와 expansion을 `SettleDevelopment`로 atomic 수락한다.
6. DB를 실제 close/open하고 같은 accepted result를 replay하여 동일 receipt/expansion을 확인한다. 새 Fix Run은 Flow physical lease 아래 새 C를 만들고 새 Prepare/Gate/Review를 거친다. 이전/새 C, candidate, tree, gate가 모두 달라야 한다.
7. 새 Review pass는 `publish_unavailable`이다. 다시 DB를 close/open한 뒤 manifest와 verdict replay를 확인한다. A/B는 parked, D는 pending이고 Publish/D claim은 없어야 한다. Target ref는 H 그대로이며 retained M과 verdict tree/commit이 일치한다.

이 fixture의 assignment는 test seed이고 Fix executor와 structured verdict는 deterministic local fixture다. 실제 Agent가 finding을 판단/수정하거나 자동 scheduler가 Gate/Review를 호출했다는 증거가 아니다. 두 Fix authority 경로와 private Lane/usage 보존은 기존 `TestFix*`, 실제 Studio HTTP overlap·계정 경쟁은 `theora_fixture` Bridge 테스트를 함께 실행해 보완한다. 새 fixture의 정상 close/open은 강제 process crash와 구분하며, 강제 중단 전후 atomicity는 기존 Flow `TestDevelopmentSettlementProcessCrash`를 포함한 suite 근거다.

## 검증과 수정

Windows/amd64 native, local-only 실행이다. 모든 로그는 attempt `M6-T16-44d47edddf54`의 relay `paths.tmp`에 보존한다.

| 실행 | 결과 / 로그 |
| --- | --- |
| 기존 `TestReviewFixRoundRejectsPreviousCandidatePass`, `TestDevelopmentSettlementProcessCrash` | exit 0, `baseline.log` |
| 새 통합 fixture | exit 0, `integration.log`; 첫 fixture 실행은 seed를 순차 claim하여 Implement가 먼저 선택되는 오류를 발견했다. 두 seed claim을 먼저 고정하여 수정했으며 production red로 주장하지 않는다. |
| `go test -race ./internal/studio -run TestDeveloperLoopReviewedCandidateHandoff -count=1 -v` | exit 0, `integration-race.log`; C/H/M/tree와 candidate/gate/verdict digest를 출력한다. Git object와 DB는 test cleanup 대상인 ephemeral fixture이며 게시 가능한 제품 산출물이 아니다. |
| `go test ./internal/flow -count=1` | exit 0, `flow.log`; atomic crash, stale verdict, sibling revision/unknown-effect 회귀 포함 |
| `go test -tags theora_fixture ./internal/bridge -run "TestParallel\|TestFix" -count=1` | exit 0, `bridge-fixture.log`; synthetic OAuth transport, live provider 아님 |
| Studio `TestCandidate\|TestImplementation\|TestWorktree` | exit 0, `git-regression.log` |
| Studio `TestReview\|TestFix` | exit 0, `review-fix-regression.log` |
| Studio `TestStructuralGate` | exit 0, `gate-regression.log` |
| `go vet ./...` | exit 0, `vet.log` |
| fresh `go build -o <paths.tmp>/structurecheck.exe ./cmd/structurecheck` 뒤 direct-run `-root .` | exit 0, `structure.json`/`structure.stderr`; complete=true, hard/blocking 0, 기존 soft 22 |
| 변경 Go `gofmt -l`, `git diff --check` | 출력 없음 |

첫 Studio focused 실행은 긴 relay tmp 아래 기존 `worktreeFixture`의 `t.TempDir()`가 테스트 이름을 추가하여 Git의 `$GIT_DIR too big`로 실패했다. 기존 `candidateTempDir`의 짧은 create/cleanup 경로를 재사용하도록 두 할당을 수정했다. Repository tmp 경계를 벗어나지 않고 검증/ownership 조건을 그대로 유지한다. 이후 큰 focused 묶음은 누적 8분 제한에서 timeout했으므로 위 세 집합으로 나눠 모두 재실행했다. Timeout 중이던 candidate mutation 테스트도 마지막 집합에 포함해 통과했다. 전체 `go test ./...` 단일 실행 PASS로 표시하지 않는다.

첫 구조 gate의 새 테스트 함수 complexity hard 2건은 packet identity 검사와 publish fence 검사를 별도 책임으로 분리해 해소했다. Production abstraction이나 우회 exception을 추가하지 않았다.

## M7 소비 경계

M7의 trusted composition은 다음 public 자료를 인증하여 소비해야 한다. 다음 표는 현 API의 소비 안내이며 새 publication schema나 미연결 command를 추가하지 않는다.

| 자료 | 현재 symbol / 확인 |
| --- | --- |
| C | `ImplementationReference` → `ReadImplementation`: commit/tree/base, Task/Run provenance와 retained Git object |
| H/M | `CandidateReference` → `ReadCandidate`: target ref, expected H, M/tree, merge-base/strategy, implementation reference |
| Gate | `StructuralGateReference` → `ReadStructuralGate`: candidate/H/M/tree, 승인 scope, fresh build/check complete·exit, exact stdout/stderr |
| Review | `Store.Manifest`의 `ReviewerPacket`, Flow accepted `ReviewVerdict`/`SettleReceipt`: fixed input binding, gate digest, verdict와 result digest, graph revision/expansion identity |

Candidate workspace의 receipt는 Prepare provenance를 계속 보존한다. Gate 시점에는 terminal Prepare claim을 재사용하지 않고 현재 Gate claim이 동일 physical checkout과 scratch를 소유하는지 검증해야 한다. 새 테스트의 `executeDeveloperGate`가 이 연결을 명시한다.

M7은 target별 직렬화, expected-H 조건부 non-force publication, durable intent와 ref reconciliation, H 변경 시 재준비·재검토, conflict 복구 authority, exact ref 확인 뒤 Task completion/next claim을 연결해야 한다. 현재 Flow의 `publish_unavailable` park를 임의로 성공 처리하거나 fixture의 `settled`를 unknown effect reconciliation의 근거로 사용하면 안 된다. Gate create-only intent, conflict quarantine, remote unknown usage는 별도 정산 없이 재사용하지 않는다. M7 자동 진입 전에 coordinator가 M6 독립 마감을 확인한다.
