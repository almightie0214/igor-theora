# 실행 제어 경합 검사

## 0. 결과
기존 실행 제어 계약을 바꾸지 않고 SQLite fixture 경합과 제어 잠금 경계를 검증한다. 출처는 maestro-designer/escalate-to round 4·5의 SQLITE_BUSY와 round 5 old-command-transition/cli의 Access denied 기록이다. 단독 미재현은 수정 완료 증거가 아니다.

## 1. 설계
DESIGN §3.2·§3.3·§6·§17.5 및 docs/design/task-execution-parallel.md §5.4·§5.5를 따른다. projectionSQL의 연결에 store와 같은 연결별 busy_timeout(5000)을 적용하고 모든 물리 연결에서 유효함을 확인한다. 임의 sleep이나 재시도로 SQL 실패를 숨기지 않는다. 별도 연결의 writer 경합 회귀와 잘못된 SQL의 오류 전파를 검증한다.
잠금 오류는 별도로 원인을 좁힌다. 살아 있는 소유자의 잠금을 훔치지 않고, 계약 전환과 옛 제어 효과가 직렬화되며, 취소·실제 파일 오류는 계속 전달되어야 한다. 실제 경합을 증명하는 회귀가 있을 때만 기존 잠금 계약 내 최소 원인 수정을 한다. Access denied를 무조건 경합으로 치환하거나 무시하지 않는다. 플랫폼 분기·새 goroutine·새 의존성·설계 변경이 필요하면 구현을 멈추고 구체적 선택을 질문한다.

## 2. Task
sqlite-fixture: 변경 허용 경로는 cmd/theora/console_execution_view_test.go, cmd/theora/console_execution_test.go. 테스트 전용 연결 설정과 경합 회귀만 변경한다.
control-lock: 변경 허용 경로는 cmd/theora/execution_contract.go, cmd/theora/execution_boundary_test.go, cmd/theora/execution_contract_test.go. 기존 잠금 경계의 원인 조사·회귀와 입증된 최소 수정만 한다. 두 Task 사이 기능 의존은 없다.

## 3. 검증
각 Task는 새 회귀가 이전 동작에서 실패함을 기록하고 변경한 집중 테스트·gofmt·구조 검사를 실행한다. 테스트는 t.Helper를 호출하지 않고 DESIGN §3.2 금지어를 식별자에 사용하지 않는다. 기존 단언·timeout을 줄이거나 완화하지 않고 테스트를 삭제·skip하지 않는다. 전체 build/vet/test와 gate, 독립 리뷰는 엔진이 담당한다. 실제 운영의 설정 조정이나 부모 재시작은 이 Goal에서 하지 않는다.