# Studio 실패 후 호출 admission

Studio는 [실패와 전환 정본](provider-accounts-and-rotation.md#6-실패와-전환)에 따라 관측 분류와 후보 검사를 소유한다. Retry scheduler, cooldown 시계, reconciliation 및 총예산 승인은 Flow 소유다.

## Public boundary

- `ClassifyDispatchFailure(DispatchEvidence)`는 normalized outcome을 group cooldown, credential authentication_required, invocation correct_input, provider backoff 또는 reconciliation으로 분류한다. 현재 adapter의 HTTP error는 실행되지 않았다는 증거가 아니므로 모두 reconciliation을 요구한다. Status만으로 예약을 해제하지 않는다.
- `ReservationPort.AuthorizeFailure`와 `DispatchPort.AuthorizeFailure`는 trusted composition callback이다. `FailureAdmission`의 저장된 이전 evidence, 현재 command, 고정된 candidate route, credential revision을 검증한다. Model 입력에서 callback을 만들지 않는다.
- Callback은 현재 Flow retry/resume 승인, epoch/token, effect·usage 정산과 누적 budget을 먼저 확인한다. 승인 없는 전송은 거절하며 Nil은 실패 폐쇄다. 정상 호출에는 quota 사전 조회나 캐시 만료 검사를 하지 않는다. 현재 Run의 실제 제한 응답이 있으면 예약 이전 선택 단계에서 사용량을 조회하고, 소진이 확인되면 연결된 모든 활성 계정을 갱신한 뒤 후보를 평가한다. 전송 직전에는 원격 조회 없이 저장된 확인 결과만 검사한다. 소진, 조회 불가와 reset 미보고를 각각 `quota_unavailable`, `quota_observation_required`, `quota_reset_required`로 구분한다. 과거 오류는 영구 차단·효과 정산·새 전송 권한이 아니다.
- 후보 검사, 실제 Reserve 직전, HTTP 전송 직전에 journal을 다시 확인한다. 같은 NodeRun의 다른 Agent Run과 동일 provider/group/credential의 다른 Run도 해당 실패 경계를 적용한다. 원 receipt bytes를 변경하거나 실패 이력을 삭제하지 않는다.
- HTTP 전송 직전 선택 계정의 quota가 바뀌면 현재 reservation을 `not_dispatched`로 정산한 뒤 같은 Run에서 다시 선택한다. 허용된 독립 group이 없으면 `quota_unavailable` 대기로 남는다.
- 독립 group만 허용되어도 admission의 fixed model/account와 approved pool은 그대로다. Context/budget admission은 기존 Agent loop가 수행하며 여기서 예산을 충전하거나 Tool을 replay하지 않는다.

## 검증 evidence — M5-T20

Base: `bba202428062b5570f940bdeecdcf59dca1435ae`. 변경 경로는 `internal/studio/failure.go`, `failure_test.go`, `selection.go`, `selection_candidates.go`, `dispatch.go` 및 이 문서다.

`TestFailureFencesFreshSelectionAfterReopen`은 여섯 실패 class에서 새 invocation이 Reserve에 도달하던 red를 확인한 뒤, reopen 후 승인 없는 replacement 거부와 trusted 승인 경로를 검증한다. `TestFailureClassificationDoesNotAuthorizeReplay`와 `TestFailureScopeIsolation`은 status와 replay 권한의 분리, 공유 alias 및 credential revision을 고정한다.

Windows native에서 `go test ./...`, `go vet ./...`, `go build ./...` 통과. Fresh `go build -o <task-tmp>/structurecheck.exe ./cmd/structurecheck` 후 direct `structurecheck.exe -root .` exit 0. stdout은 task tmp의 `structure.json`, stderr는 `structure.stderr`다. 구조 결과는 complete=true, blocking/hard=0이며 기존 soft warning 11개다. 변경 source의 SHA-256은 task tmp의 `source-hashes.txt`에 보존했다. 실제 provider 호출 및 다른 platform 실행은 수행하지 않았다.

T21 composition은 위 callback을 실제 Flow 승인·정산 command에 연결해야 한다. 현재 production callback이 없는 실패 후 전환은 의도적으로 활성화되지 않는다. HTTP 거절의 trusted non-execution 증명은 현재 adapter가 제공하지 않으므로 자동 release/retry는 없다. 외부 독립 review와 commit/통합은 relay 소유다.
