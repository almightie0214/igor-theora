# 통합 후보·Review/Fix 연결부 점검

이 문서는 [M6-T19](M6-B5-PARALLEL-DEVELOPER-LOOP.md#m6-t19)의 worker source 점검·수정·검증 근거다. 독립 Reviewer PASS, GitHub Issue/PR 게시, merge admission 또는 후속 Task 진행 승인이 아니다. 독립 review·git·queue·handoff는 relay가 소유한다.

## Exact 입력과 범위

- Worker base/head: `882b6d1e591f4a12dcc46851502a2b9d35a20547`.
- 입력 tree: `f5665a9482e15d39f1fb35bfe2c82ae608c84f82`.
- T09–T14 delta 시작점: T18 `37fd68f`. 선행 [T17 격리 근거](m6-t17-isolation-evidence.md)와 [T18 결과·expansion 근거](m6-result-expansion-review.md)를 재사용한다. 앞 구간 전체 재검토나 queue/handoff 수정은 하지 않았다.
- 현재 규칙: [C/H/M 후보 계약](../graph-execution.md#b5-후보-준비와-최종-리뷰), [Reviewer](../agents-and-runtime.md#독립-reviewer), [gate executor](../structural-gate-executor.md), [verdict 수락](../review-verdict-acceptance.md), [Fix assignment](../fix-assignment.md), [continuation ADR](../adr/fix-continuation-lineage.md).
- 변경 경로: `internal/studio/structural_gate_evidence.go`, `internal/studio/structural_gate_report_test.go`, `internal/studio/reviewer_safety_test.go`, `internal/flow/review_round_binding_test.go`, `docs/structural-gate-executor.md`, 이 문서.
- 최종 reviewed head/tree와 non-force 통합·target-ref 확인은 relay가 확정한다. Worker의 읽기 전용 source 조사 sub-agent는 독립 승인 Reviewer가 아니다.

## Source 점검

| 경계 | 확인한 public/source boundary와 회귀 |
| --- | --- |
| C/H/M과 실제 merge | `PrepareCandidate`, `ReadCandidate`, `validateCandidateArtifact`가 retained implementation, merge-base·FF/no-op·부모·commit/tree를 검증한다. `TestCandidate*`가 실제 Git merge·rename·target alias·retention·변조를 검사한다. |
| Conflict/operational | `parseCandidateMerge`는 완전한 exit-1 conflict만 인정한다. `recordPreparationFailure`는 기본 operational/quarantined이며 `PrepareIntegrationArtifact`는 conflict만 typed output으로 반환한다. `TestPreparation*`와 기존 candidate failure 회귀를 실행했다. |
| Fresh gate | `ExecuteStructuralGate`는 create-only intent, 승인/lease, exact checkout, fresh build/direct-run과 process completeness를 검증한다. 오류도 receipt로 보존하므로 nil error만으로 pass를 판단하지 않는다. 아래 parser finding을 수정했다. |
| Reviewer authority | `AdmitReviewer`, `reviewerGate`, `reviewerScratch`가 exact candidate/gate를 묶고 private context를 제거한다. Broker는 Git object read만 허용하며 source write/process를 거부한다. 기존 `TestReviewer*`와 새 gate-reference replay 회귀를 실행했다. |
| Verdict/atomic result | `validateDevelopmentReview`는 claim의 fixed preparation/gate를 transaction에서 읽는다. `validateReviewVerdict`가 binding, hard-violation pass, malformed output을 거부한다. `SettleDevelopment`는 봉인 결과/expansion/replay를 원자적으로 처리한다. |
| Fix와 새 round | `ReadFixAssignment`는 accepted Review·branch round·동일 implementation을 확인한다. `AdmitFix`는 local continuation과 isolated Fixer Lane을 구분하며 terminal Run을 다시 열지 않는다. `resumeFix`, `admitFixReplacement`와 loop budget head fence는 checkpoint와 회계 lineage·unknown effect를 보존한다. `TestFix*`와 새 round binding 회귀를 실행했다. |

## Finding과 수정

### Gate JSON의 last-wins 해석

`classifyStructuralGate`가 일반 `json.Unmarshal`만 사용하여 중복 `complete`, case/Unicode alias 및 중복 `findings`의 마지막 값을 채택했다. 완전하지 않거나 hard finding이 있는 stdout을 마지막 필드가 덮으면 exit 0에서 pass가 될 수 있었다. Malformed UTF-8도 대체 문자로 수락했다.

`TestStructuralGateRejectsAmbiguousReport`의 다섯 case가 수정 전 모두 `pass <nil>`로 실패했다. 기존 `canonicalJSONObject`의 중복-key·UTF-8·깊이 검증을 재사용하고, checker schema의 lowercase ASCII key를 전체 JSON에서 확인한 뒤 report를 projection하도록 수정했다. 원본 stdout/soft detail과 receipt digest는 변경하지 않는다. 실제 trusted checker가 이런 report를 생성했다는 incident 근거는 없으며 parser의 fail-closed 결함으로 한정한다.

`TestReviewerGateEvidenceFailures/ambiguous_report`는 canonical outer receipt 안에 모호한 stdout이 들어 있어도 Reviewer admission이 거부되는 연결부를 고정한다. Candidate 코드 실행 자체를 hostile-code sandbox로 바꾸거나 executor reference의 trusted-composition 전제를 대체하지 않는다.

## 추가 연결부 회귀

- `TestReviewerReplayRejectsDifferentGateReference`: 같은 candidate와 동일 gate bytes/digest라도 path reference를 바꾸면 reopen 뒤 같은 Review Run에 재봉인할 수 없다. 기존 manifest는 그대로다.
- `TestReviewFixRoundRejectsPreviousCandidatePass`: Fix의 새 implementation → 새 Prepare → 새 Gate binding을 확인한다. Reopen 뒤 이전 candidate에 대한 schema-valid pass는 atomic rollback이며 새 binding만 수락한다. 새 verdict의 reopen replay는 같은 receipt이고 publish 전 Task는 parked, downstream은 pending이다.
- 두 테스트는 기존 안전 계약을 고정하는 회귀로 production red를 주장하지 않는다. Flow 회귀의 첫 실행은 reopen 뒤 runtime `Initialize` 누락으로 `runtime_unavailable`이었으며 fixture를 수정해 통과했다.

## Windows native 검증

Attempt `M6-T19-882b6d1e591f`의 relay `paths.tmp`에 출력을 보존했다.

| 실행 | 결과 | 로그 |
| --- | --- | --- |
| `go test ./internal/studio -run TestStructuralGateRejectsAmbiguousReport -count=1` | 수정 전 exit 1, 다섯 case red | `red.log` |
| Parser·Reviewer gate focused | exit 0 | `green.log` |
| Flow·Studio·Bridge의 Review/Fix/Development/Candidate/Preparation/StructuralGate focused | Studio·Bridge 통과, Flow fixture 초기화 누락 발견 | `focused.log` |
| `go test ./internal/flow -run "TestReview\|TestFix\|TestDevelopment" -count=1` | fixture 수정 후 exit 0 | `flow-focused.log` |
| `go test -p 1 ./...` | 전체 package 통과, 재호출 exit 0 확인 | `suite.log`, `suite-confirmed.log` |
| `go vet ./...` | exit 0 | `vet.log` |
| `go build -o <task-tmp>/structurecheck.exe ./cmd/structurecheck` 후 fresh binary `-root .` | exit 0, complete, hard/blocking 0, soft 22; 변경 파일 finding 없음 | `structure.json`, `structure.stderr` |
| 변경 Go 파일 `gofmt -l`, `git diff --check` | 출력 없음, exit 0 | 명령 결과 |

전체 suite의 첫 tool 호출은 timeout 시점에 exit가 확정되지 않아 정확한 자식 PID의 종료를 기다렸다. 모든 package의 통과를 확인한 뒤 캐시된 전체 명령을 다시 호출하여 exit 0을 확인했다. 미완료 test process는 남기지 않는다.

이번 증거는 Windows/amd64 native와 local fixture다. 다른 플랫폼 native/race, live provider, 자동 Gate/Reviewer scheduler composition 및 M7 publish는 검증하지 않았다. Flow fixed inputs와 Studio packet을 인증하여 연결할 trusted composition은 기존 문서의 비활성 경계 그대로이며 새로운 dispatch나 publish authority를 추가하지 않는다. Relay 독립 review는 이 delta와 영향 경계를 확인하고 통합 identity를 확정해야 한다.
