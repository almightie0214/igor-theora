# 호출 reservation 정산 구현 증거

> 이 문서의 epoch/token·same-ID takeover·unknown durable hold 설명은 당시 설계 기록이다. 현재 실행권·물리 점유·보존 전환은 [단일 실행·복구 계약](../execution-recovery-contract.md)을 따른다. 당시 receipt와 검증 기록은 현재 candidate의 통과 근거가 아니다.

Flow의 호출 정산 public boundary와 검증 기록이다. 동작 정본은 [호출 admission과 정산](../provider-accounts-and-rotation.md#5-호출-admission과-정산)이다. HTTP transport 및 사용자-facing dispatch는 포함하지 않는다.

## 변경 경계

- Task: M5-T07, base `61e4e53bda84497438ec964a4eb41b466fef2260`. Head는 worker가 변경하지 않는다.
- `internal/flow/call_settlement.go`: `SettleCallCommand`, `CallSettlementReceipt`, `Root.SettleCall`, `Root.ReconcileCall`.
- `internal/flow/call_schema.sql`: additive `flow_call_states`; 기존 예약은 state row가 없으면 active로 해석한다. Reservation binding과 invocation/dispatch identity는 삭제하지 않는다.
- `internal/flow/call_reservation.go`: 같은 NodeRun의 quarantine을 다른 account로 우회하지 못한다.
- `internal/flow/recovery.go`, `internal/flow/settle.go`: 미정산 호출이 있으면 NodeRun 정책만으로 종료를 추정하지 않는다.
- `internal/flow/call_settlement_test.go`: exact binding, duplicate/concurrent release, evidence conflict, timeout, reopen, independent slot 검증.

## 소비 예시와 authority

Trusted Studio executor는 원래 `CallReservationReceipt`를 `SettleCallCommand.Reservation`에 넣고 unique `CommandID`, durable `EvidenceRef`, normalized `Outcome`을 전달한다. `CallTerminated` 또는 `CallNotDispatched`만 호출 hold를 반환한다. Timeout/응답 유실은 `CallEffectUnknown`으로 보존한다.

Quarantine 이후 release는 trusted server composition 전용 `ReconcileCall`로만 수행한다. 이 API는 모델/Tool/사용자 입력에 노출하지 않는다. EvidenceRef 문자열 자체가 원격 종료를 증명하지 않으며, 호출 전 trusted adapter/reconciler가 원본을 검증해야 한다. 현재 runtime epoch가 아니라 원래 예약의 Project/Run/AgentRun/invocation/dispatch/route/epoch/token 전체를 대조하므로 restart 뒤 이전 호출을 정산할 수 있다.

Command digest는 Flow의 기존 `commandDigest`를 사용하며 operation, normalized command, reconciliation 구분을 포함한다. Receipt와 event는 hold 변경과 같은 transaction에 기록된다. 동일 command는 원래 receipt를 반환하며 새 dispatch 허가가 아니다.

호출 release는 NodeRun execution slot을 바꾸지 않는다. Recovery로 생긴 NodeRun quarantine의 별도 해제/재시도 권한과 실제 HTTP evidence 생성은 이 명령이 제공하지 않는다. 다음 account selection/HTTP wiring은 이 경계를 소비하되 blind replay하지 않아야 한다.

## 검증

Windows native에서 수행했다. 실제 provider HTTP 호출 및 다른 플랫폼 실행은 미수행이다.

- Red: `go test ./internal/flow -run TestCallSettlement -count=1`에서 미구현 command/symbol 실패 확인.
- Green: focused Flow suite, `go test ./...`, `go vet ./...` 통과.
- `gofmt` 적용, `git diff --check` 통과.
- `go build -o <task-tmp>/structurecheck.exe ./cmd/structurecheck` 후 `structurecheck.exe -root .`: exit 0, blocking/hard 0, 기존 soft warning 5.
- Evidence: relay session `M5-T07-61e4e53bda84/tmp/`의 `tests.log`, `structure.json`, `structure.stderr`. 구조 gate에서 추가된 복잡도 초과는 `settleRunCalls`로 호출 안전성 검증을 분리해 제거했다.

현재 모델 재시도는 `abandoned` disposition도 지원한다. trusted Studio가 닫힌 모델 스트림의 소비 포기를 기록한 경우 Flow가 원래 reservation의 로컬 hold를 반환한다. 이는 원격 종료 확인과 별개이며 [현재 실행 재개 계약](../execution-resume.md)을 따른다.
