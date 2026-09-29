# Task 상태 표시 계약

이 문서는 [명시적 실행과 재실행](../execution-recovery-contract.md#task-current-lifecycle과-명시적-start)의 사용자 표시 계약이다. Flow가 current lifecycle, 실행 범위와 action의 정본이며 Bridge와 UI는 같은 owner snapshot을 표시한다.

## Current lifecycle

Task의 current lifecycle은 세 값뿐이다.

| owner 값 | 사용자 표시 | 판정 |
| --- | --- | --- |
| `registered` | 기본 chip 없음 | accepted completion이 없고 현재 유효한 실행의 active Run도 없음 |
| `running` | 실행 중 | current execution authority 아래 실제 active Run이 있음 |
| `completed` | 완료 | 현재 Graph와 accepted 결과로 Task 완료가 확정됨 |

내부 Graph의 `pending`, `active`, `parked`, `failed`, `skipped`와 Run의 `suspended`, `interrupted`는 dependency·retry·history 근거다. 이를 primary Task lifecycle로 노출하지 않는다. 오류, Stop, process 종료와 server 종료 뒤 미완료 Task는 `registered`다.

## Action과 실행 범위

- 과거 시도 없음: `시작`. Project에서는 `전체 시작`.
- current 실행 참조가 있음: `이어하기` 표시. 실제 Session/자료 가용성과 권한은 명시적 Start에서 확인한다.
- 과거 미완료 시도는 있지만 receipt가 없거나 stale: `새로 시작`.
- actual active Run: `정지`.
- accepted Start와 첫 claim 사이: lifecycle은 `registered`이고 Start·Stop을 모두 숨긴다.
- `completed`: 실행 action 없음.

현재 실행 범위는 lifecycle이 아니다. Task row와 Graph card에 배경과 테두리를 함께 사용하고 접근성 이름에 `현재 실행 범위에 포함`을 넣는다. 색을 제거해도 의미가 남아야 한다.

## 이력과 상세 근거

실행 종료 원인, Node/Run 상태, checkpoint, operation intent/receipt, usage와 effect uncertainty는 Task 상세와 실행 이력에 남긴다. `completion_source_required`, `execution_enabled`, `FreshEligible`, recovery wait 같은 내부 이유를 current lifecycle이나 새 Start 허가 상태로 사용하지 않는다.

Flow와 Studio의 관측은 별도 freshness를 유지한다. 조회 실패나 stale 근거로 `running`, `completed` 또는 continuation 가능을 만들어내지 않는다. Run 상세는 해당 시도의 실제 결과를 표시하며 현재 Task lifecycle로 덮어쓰지 않는다.

## 공통 projection

`/api/flow/tasks/query`와 `/api/execution/control/query`는 같은 Flow transaction 근거에서 lifecycle, current execution membership, action과 live running count를 만든다. Bridge는 owner receipt를 운반하고 UI는 eligibility나 scheduler 상태를 다시 계산하지 않는다. Project·Goal·Graph identity가 다르면 합성하지 않는다.

Task 상세의 stage progression은 내부 Graph/Run history를 계속 표시한다. 이는 current lifecycle이나 새 execution authority가 아니다.
