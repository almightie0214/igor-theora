# 실행 제어 경합 검사

## 0. 결과
기존 실행 제어 계약을 바꾸지 않고 SQLite fixture 경합과 제어 잠금 경계를 검증한다. 출처는 maestro-designer/escalate-to round 4·5의 SQLITE_BUSY와 round 5 old-command-transition/cli의 Access denied 기록이다. 단독 미재현은 수정 완료 증거가 아니다.

## 1. 설계
DESIGN §3.2·§3.3·§6·§17.5 및 docs/design/task-execution-parallel.md §5.4·§5.5를 따른다. projectionSQL의 연결에 store와 같은 연결별 busy_timeout(5000)을 적용하고 모든 물리 연결에서 유효함을 확인한다. 임의 sleep이나 재시도로 SQL 실패를 숨기지 않는다. 별도 연결의 writer 경합 회귀와 잘못된 SQL의 오류 전파를 검증한다.
잠금 오류의 원인은 잠금 파일을 잡을 때 만들고 놓을 때 지우는 방식이다. Windows에서는 다른 프로세스(대기자의 PID 읽기, 백신 등)가 파일을 연 순간 삭제가 공유 위반으로 실패하거나, 삭제 예정 상태로 남은 이름에 새로 만들 때 Access denied가 난다. 실제 운영에서도 콘솔이 잠금을 쥔 채 부모를 띄우면 부모가 곧바로 같은 잠금을 잡으므로 드물게 생길 수 있다.

사용자 결정(2026-10-16): `execution-control.lock`은 한 번 만들고 지우지 않는 고정 파일로 두고, 소유는 열린 파일의 OS 배타 잠금으로 한다(Windows `LockFileEx`, 그 밖 `flock`, 표준 `syscall`만; DESIGN §3.2 예외, §10). 소유 프로세스가 죽으면 OS가 풀므로 PID 판별은 쓰지 않는다. 잠금을 바로 얻지 못하면 100ms마다 다시 시도하고, 최대 5초의 취소 가능한 대기 뒤 기존 busy 오류로 끝난다. OS에 풀림 알림을 거는 대기는 쓰지 않는다. 살아 있는 소유자의 잠금을 훔치지 않고, 계약 전환과 옛 제어 효과가 직렬화되며, 취소·실제 파일 오류는 계속 전달된다. Access denied를 경합으로 치환하거나 무시하지 않는다. `run.lock`은 바꾸지 않는다. 새 goroutine·새 의존성은 쓰지 않는다. 일부러 넘겨주기를 반복해 겹침을 만드는 경합 테스트는 두지 않는다.

## 2. Task
sqlite-fixture: 변경 허용 경로는 cmd/theora/console_execution_view_test.go, cmd/theora/console_execution_test.go. 테스트 전용 연결 설정과 경합 회귀만 변경한다.
control-lock: 변경 허용 경로는 cmd/theora/execution_contract.go, cmd/theora/lock_unix.go, cmd/theora/lock_windows.go, cmd/theora/execution_boundary_test.go, cmd/theora/execution_contract_test.go. §1의 사용자 결정대로 잠금을 OS 파일 잠금과 100ms 폴링으로 바꾸고, 취소 전달과 기존 전환 검사를 유지한다. 두 Task 사이 기능 의존은 없다.

## 3. 검증
각 Task는 새 회귀가 이전 동작에서 실패함을 기록하고 변경한 집중 테스트·gofmt·구조 검사를 실행한다. 테스트는 t.Helper를 호출하지 않고 DESIGN §3.2 금지어를 식별자에 사용하지 않는다. 기존 단언·timeout을 줄이거나 완화하지 않고 테스트를 삭제·skip하지 않는다. 전체 build/vet/test와 gate, 독립 리뷰는 엔진이 담당한다. 실제 운영의 설정 조정이나 부모 재시작은 이 Goal에서 하지 않는다.