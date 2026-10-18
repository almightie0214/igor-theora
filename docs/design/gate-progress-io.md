# Gate 진행 표시가 출력 수집을 막지 않는다

## 0. 근거와 결과
원래 Goal/Task는 console-behavior-checks/board-detail-tests다. 제공된 gate-6982-4와 gate-6990-4 기록에는 패키지 ok가 있지만 exec: WaitDelay expired before I/O complete로 전체 gate가 실패했고 구조 검사 완료 증거가 없다. 2026-10-18 운영자 보고: main 973d5ca31ecb에서 core/gate.Run을 부른 독립 probe의 자식은 ok\tprobe\t0.001s만 출력하고 exit 0, 자손 없음. Observe 지연 0은 passed=true, exit=0, 약 31ms; 패키지 완료 Observe에만 2초 지연이면 passed=false, exit=0, 약 2.029s, errors.Is(err, exec.ErrWaitDelay)=true였다. 이것은 운영자 실행 증거이며 이 Goal 등록자가 재현한 결과가 아니다. 실제 운영 DB 지연의 주체는 미계측이다. 현재 코드는 cappedOutput.Write → commandProgress.write/countLine → emit → Observe를 stdout 수집 경로에서 동기 호출하며 WaitDelay는 1초다.

## 1. 최소 변경 계약
DESIGN §2, §3.2·§3.3·§3.5, §6, §16.6 및 TASKS P1-T04를 따른다. 기존 gate.Run/RunCommand·commandProgress·cappedOutput·startProcess를 재사용한다. 표시 콜백 실행을 출력 수집의 대기 원인에서 분리한다. 새 일반 실행 계층·공개 API·패키지·의존성·전역 상태·플랫폼 분기·설정은 만들지 않는다. 동시성이 필요하면 §3.2가 이미 허용하는 process 출력 drain 범위에 한정하고 수명·종료·join을 명시한다. 그 범위를 벗어나는 예외는 승인 없이 넣지 않는다.
Observe 호출은 직렬이고 시작 → 패키지 진행 → 명령 Result 순서를 유지한다. Result는 Report.Commands 순서로 항목당 정확히 한 번, 최종 진행은 반환 전에 전달한다. 실행 중 진행도 계속 전달하며 cmd.Wait 뒤 일괄 전달만 하는 해법은 금지한다. 출력 수집이 느린 콜백을 기다리거나 콜백이 잡은 잠금을 기다리지 않게 한다. 무제한 출력 원문 복사나 방치되는 worker를 추가하지 않는다. nil Observe 동작과 affected/빈 선택/시작 실패 계약을 유지한다.
stdout/stderr 원문, 각각의 상한과 truncated 표시, 상한 이후 drain과 패키지 집계, nonzero·timeout·취소·시작 실패·자손의 출력 핸들 잔류 오류를 그대로 보존한다. WaitDelay 및 gate timeout·명령·선택 조건을 늘리거나 바꾸지 않는다. ErrWaitDelay를 삼키거나 exit 0/패키지 ok만으로 성공 처리하지 않는다. 영원히 반환하지 않는 임의 콜백을 강제로 중단하는 새 API는 범위 밖이다.
사용자 지시에 따라 docs/design/gate-progress.md §1.2~1.3의 stdout 복사 goroutine에서 Observe를 직접 부른다는 구현 설명만 이 분리 방식으로 정정한다. 기존 호출 순서·최종 결과·실행 중 표시 계약은 바꾸지 않는다. DESIGN §6의 표시가 실행·출력·판정을 바꾸지 않는다는 계약은 유지한다.

### 1.1 등록 구현: 출력 drain과 직렬 전달

`commandProgress.countLine`은 기존 집계·중복 제거를 그대로 수행하고, 새 패키지마다 값으로 복사한 `Progress`만 명령별 큐에 넣는다. 큐의 짧은 `sync.Mutex` 구간은 추가/꺼내기에만 쓰고 콜백 중에는 잡지 않는다. 용량 1 알림 채널은 중복 wake만 합치며 진행 스냅샷 자체는 버리지 않는다. 추가 원문 복사는 없고 큐 크기는 기존 `seen` 집합처럼 새 패키지 결과 수에 비례한다. 원문의 스트림별 상한과 4 KiB 줄 파서는 그대로다.

시작 콜백은 기존처럼 실행 전에 호출한다. Observe가 있을 때만 `commandProgress.wait`가 process 출력 drain 수명의 goroutine 하나에서 `cmd.Wait`와 기존 그룹 정리를 순서대로 실행한다. 실행 호출자는 완료 채널과 진행 알림을 함께 기다리며 큐를 꺼내 콜백을 직렬 호출한다. 따라서 콜백과 콜백이 잡은 외부 잠금은 출력 drain이나 그룹 정리를 막지 않는다. 완료를 반드시 join하고 남은 스냅샷을 모두 전달한 다음 기존 위치에서 Report 추가·Result 콜백을 실행한다. 시작 실패에는 goroutine을 만들지 않고, nil Observe/RunCommand는 직접 Wait·그룹 정리를 하는 기존 경로다. 이 goroutine은 §3.2의 process 출력 drain 범위이며 일반 실행 계층이나 별도 표시 worker가 아니다. 반환하지 않는 콜백을 강제 중단하지는 않는다.

## 2. Task progress-io
읽을 것: §0~1, DESIGN §2·§3.2·§3.3·§3.5·§6·§16.6, docs/core/TASKS.md P1-T04, docs/design/gate-progress.md §1~2, core/gate의 기존 구현·테스트, core/engine/stages.go gateEvents.observe(읽기만).
변경 허용 경로: core/gate/gate.go, core/gate/observe_test.go, core/gate/affected_test.go, core/gate/process_test.go, core/gate/gate_test.go, core/gate/command_test.go, docs/design/gate-progress.md, docs/design/gate-progress-io.md. 마지막 파일에 이 최소 설계와 검증 계약을 기록한다. 문서와 코드를 같은 Task에서 변경한다.
검증: TestGateObserveSlowExit는 실제 즉시 종료 자식과 패키지 완료 콜백 진입 동기화를 사용하고, 그 콜백만 기존 WaitDelay보다 오래 지연시킨다. 무지연 대조와 같은 stdout/stderr·exit·Passed를 확인하고 지연 사례가 수정 전 ErrWaitDelay로 실패하고 수정 후 성공하는 원문을 남긴다. 임의의 짧은 sleep 경쟁에만 의존하지 않는다. TestGateObserveOrderAndFinal은 여러 명령의 시작/패키지/Result 순서·비동시 호출·최종 전달·반환 뒤 추가 호출 없음과 누락 없음, nil observer 대조를 검사한다. TestGateObserveSlowFailures는 느린 콜백이 있어도 nonzero·timeout·취소가 실패이고 다음 명령이 실행되지 않음을 검사한다. TestGateDescendantOutputOpen은 직접 자식이 끝나도 자손이 stdout/stderr 핸들을 쥔 경우 기존 ErrWaitDelay가 오류로 남으며 자손이 정리되는 것을 검사한다. 기존 child-process fixture를 확장하고 임시 자손 수명은 테스트 실패에도 유한하게 한다. 기존 TestGateObserveProgress, TestGateObserveStreamsBeforeExit, TestOutputIsCappedAndMarked, TestStopsAtFirstFailure, TestTimeoutKillsProcessTree, TestCancelReturnsPromptly, TestExitErrorAndCanceledContext, TestInvalidCommandInputs, TestOutputLimitOptions, TestTimeoutAppliesToWholeList, affected 거부/실패 테스트는 삭제·skip·약화하지 않는다. 테스트에서 t.Helper()를 쓰지 않는다.
구현자는 고친/새 테스트와 기존 core/gate 테스트를 go test ./core/gate -count=1로 실행하고 수정 Go 파일에 gofmt, git diff --check, go run ./cmd/structurecheck -root core/gate를 실행한다. 전체 build/vet/전체 suite/전체 구조 검사는 엔진 gate가 한다. 독립 reviewer가 정상 성공과 실제 오류 보존, 콜백 수명·순서·출력 경합을 확인한다.

## 3. 착륙 뒤
운영자가 이 Goal을 시작하고, gate와 독립 리뷰를 거쳐 착륙한 뒤 실행 중 바이너리에 반영되었는지 확인하고 console-behavior-checks/board-detail-tests를 원래 조건으로 재개한다. 이 Goal은 기존 후보의 통과를 대신하지 않는다. 원래 Task는 전체 gate 정상 종료와 구조 검사 결과를 다시 확보해야 한다. DB·운영 설정·실행선택을 직접 바꾸지 않는다.