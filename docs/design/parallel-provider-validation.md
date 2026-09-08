# 병렬 provider 예약·실패 검증

M6-T15의 Flow/Studio 연결부 회귀 테스트와 검증 한계를 기록한다. 현재 동작의 정본은
[provider acceptance](../provider-accounts-and-rotation.md#8-적용-시점과-acceptance)이며,
이 문서는 retry 권한을 새로 정의하거나 milestone 완료를 선언하지 않는다.

## 검증 경계

| Fixture | 실제 owner와 검증 대상 |
| --- | --- |
| `TestParallelReservationLastSlotAcrossProjects` | Bridge reservation/dispatch port와 durable Flow를 사용한다. 두 Project가 같은 account 또는 alias의 공유 group 마지막 slot을 경쟁하고 하나만 예약한다. Busy account failover는 대기하며 원격 종료 정산 뒤 새 identity로만 예약된다. 중복 정산, late result, stale token, route mismatch는 successor 예약을 해제하지 못한다. 원격 hold 반환 뒤 local Tool unknown은 별도 NodeRun quarantine으로 유지된다. |
| `TestParallelSelectionReceiptUsesOneFlowReservation` | 실제 OAuth fixture 계정과 Crew admission에서 같은 Studio selection을 동시에 요청한다. Selection cursor, Studio reservation receipt와 Flow hold가 각각 하나이며 capacity가 중복 소비되지 않는다. |
| `TestParallelProviderFailureQuarantineAndReopen` | 두 NodeRun의 실제 HTTP 진입을 barrier로 겹친 뒤 429 + Retry-After, 401, 전송 후 응답 유실을 각각 주입한다. HTTP barrier 해제 전 reservation ID 두 개를 고정하고, 정산 직후·중복 정산 후·reopen 전후에 해당 공유 group의 `flow_call_holds`가 같은 두 ID를 정확히 보존하는지 직접 비교한다. Provider/model 한도의 포화나 account `Used` 값으로 group 보존을 추정하지 않는다. 동시/late settlement 재전송은 추가 HTTP나 replacement 예약을 만들지 않는다. |

Source:
[reservation fixture](../../internal/bridge/parallel_reservation_test.go),
[selection fixture](../../internal/bridge/parallel_selection_fixture_windows_test.go),
[failure fixture](../../internal/bridge/parallel_failure_fixture_windows_test.go).
기존 [병렬 실행 fixture](../../internal/bridge/agent_parallel_fixture_windows_test.go)의 sibling
cancel/result 격리와 [OAuth dispatch fixture](../../internal/studio/oauth_dispatch_windows_test.go)의
동일 dispatch 재전송·response/settlement crash 경계도 함께 유지한다.

## 실행과 evidence

Windows/amd64 native에서 실행한다. OAuth wire는 `theora_fixture`의 synthetic transport이며
실제 provider 호출이나 credential 변경은 하지 않는다. 다른 플랫폼 native 검증은 수행하지 않았다.

```text
go test ./internal/bridge -run TestParallelReservationLastSlotAcrossProjects -count=1
go test -tags theora_fixture ./internal/bridge -run TestParallel -count=10
go test -race -tags theora_fixture ./internal/bridge -run TestParallel -count=1
go test -tags theora_fixture ./internal/bridge -timeout 4m
go test ./internal/studio -run ^Test[A-M] -timeout 8m
go test ./internal/studio -run ^Test[N-Z] -timeout 8m
```

이 attempt의 relay `paths.tmp`에 `parallel-test.log`, `parallel-race.log`,
`bridge-fixture.log`, `studio-a-m.log`, `studio-n-z.log`를 보존한다.
`go test ./...`는 Studio 패키지 누적 실행 시간 때문에 5분/9분 제한을 초과했다.
다른 모든 패키지는 통과했고, Studio 전체 `Test` 집합은 위 두 분할 실행으로 통과했다.
Timeout 때 실행 중이던 `TestStructuralGateCandidateMutationDuringCheck`도 독립 재실행해 통과했다
(`gate-regression.log`). 전체 명령 단일 실행 PASS로 표시하지 않는다.

Fresh `go build -o <paths.tmp>/structurecheck.exe ./cmd/structurecheck` 성공 뒤 direct-run한
`structure.json`/`structure.stderr`는 exit 0, hard/blocking 0이다.
기존 soft 22건은 변경하지 않았고 새 fixture에는 finding이 없다.

### Review 수정 검증

공유 group hold만 삭제하는 임시 결함 주입에서 세 실패 시나리오 모두
`shared group reservation identities lost: total=0 matching=0`로 실패했다
(`review-group-red.log`). 결함 주입은 제거했으며 group의 exact reservation 집합 assertion만 남겼다.
수정 후 병렬 race 검사와 Bridge fixture 전체를 재실행한 결과는
`review-parallel-race.log`, `review-bridge-fixture.log`에 보존한다.
Fresh structural 결과는 `review-structure.json`/`review-structure.stderr`다.

## 후속 소비 시 유지할 한계

- [agentDispatchPort](../../internal/bridge/agent_http.go)는 trusted failure authorization을
  연결하지 않는다. [ClassifyDispatchFailure](../../internal/studio/failure.go)는 현재 HTTP
  오류만으로 no-execution이나 종료를 증명하지 않는다. 따라서 429/401 fixture는 **fail-closed
  quarantine 검증**이며 cooldown 만료나 credential 복구 뒤 자동 retry가 구현됐다는 증거가 아니다.
- Busy account에 대한 새 호출 admission 검증과, 실패한 요청의 replay 허용은 별개다.
  Failover 테스트의 `ended`는 trusted composition 입력 fixture다. HTTP status를 종료로 승격하지 않는다.
- Local Tool lifetime 테스트는 정산 port와 Tool quarantine port 연결을 검증한다.
  실제 느린 OS Tool 실행 중 timing을 측정하는 테스트로 해석하지 않는다.
- 원격 종료·usage·Tool effect의 trusted reconciliation 없이 다른 account에서 blind replay하지 않는다.
  Publish/Task completion과 M7 진입은 이 테스트의 산출물이 아니다.
