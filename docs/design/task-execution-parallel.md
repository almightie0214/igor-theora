# Task 중심으로 시작·종료를 정리한다 (task-execution-parallel)

사용자는 프로젝트 안의 Task·Goal·프로젝트 전체를 시작하거나 중단하고, 남겨 둔 작업 자료로 이어간다.

> 2026-10-15 범위 축소본. Goal 의존 묶음과 숫자 우선순위 설정·편집을 제외한다. 기존 화면 시안의 우선순위 입력도 채택하지 않는다. Goal 등록·구현·운영 상태 변경은 하지 않았다.
> G-176의 기능 계약을 보존한 병렬 재등록본이다. 저장·엔진 준비는 G-175 project-source 이후 시작하며, 프로젝트 API·표·배치를 소비하는 Task만 해당 산출물을 기다린다. 첫 Task는 실제 통합 head의 읽기 전용 store 계약을 대조하고, 최종 활성화 준비는 G-175 goal-review 완료를 기다린다. 의존선별 근거는 §9에 기록한다.

## 0. 결과

기본 조작은 **시작과 종료**다. Task 하나의 동작을 Goal·프로젝트 범위로 넓힌다. 이번에 남기는 기능은 다음과 같다.

- Task 시작·종료, Goal 전체 시작·종료, 프로젝트 전체 시작·종료.
- 중단 자료를 보존하는 paused와 명시적인 재시작.
- 먼저 시작을 요청한 Goal부터 선택하는 고정 순서. 설정·편집 UI는 없다.
- 합의한 자동시작: 기본 OFF, 새 등록만 포함, 프로젝트 전체 종료 시 OFF.
- G-175 이후 선택한 프로젝트로 정확히 조작을 전달하는 경계.

Goal 의존 묶음, 숫자 우선순위·기본값·편집·선행 전파·입력 제한, 큐 화면·자유 배치, 여기까지, 종료/강제종료 분리는 제외한다. 비교 재설계는 [별도 초안](comparison-task-controls.md)에 둔다. 기존 단순 Goal별 보기는 유지한다.

## 1. 부족한 것

아래는 이전 소스 조사에서 확인한 근거다. 테스트의 존재를 통과 증거로 취급하지 않는다.

1-1. **외부 프로젝트는 조회 전용이다.** docs/design/console-project-board.md:16, :36. cmd/theora/ui.go:32, cmd/theora/console_write.go:23, cmd/theora/console_lifecycle.go:68은 하나의 store·project·wake에 연결된다. 프로젝트별 실행 제어만 제한적으로 확장해야 한다.
1-2. **실행 대상이 전역 mode·target이다.** core/store/run_control.go:13, :70과 core/engine/run_control.go:24. Task별 실행 선택과 사용자 중단 의도가 필요하다.
1-3. **paused가 없다.** core/graph/model.go:58, core/store/schema.sql:17. core/engine/reset.go:43은 running만 복원하고 cmd/theora/console/views.js:147은 멈춘 running을 화면에서 추정한다.
1-4. **개별 cancel은 있으나 전체 종료에 사용된다.** core/engine/scheduler.go:244, :330. core/graph/transition.go:106, :183에서 interrupted가 ready로 돌아갈 수 있고 core/engine/run_control.go:27은 중단 Goal의 continued를 허용한다. cancel만 노출하면 다시 실행될 수 있다.
1-5. **보존·정리 기반은 재사용한다.** core/engine/attempt.go:426은 interrupted 작업을 보존한다. core/engine/stages.go:466은 gate temp를 defer로 정리하고 core/engine/run_temp.go:23은 재기동 잔여 temp를 지운다. core/engine/run_temp_test.go:23, core/engine/restart_test.go:20에 관련 검사가 있다. 전체 reset이나 성공 후 finish를 개별 종료에 그대로 호출하면 안 된다.
1-6. **현재 순서·명령·UI가 다르다.** core/graph/ready.go:38은 신규 Task 등록순, core/engine/run_control.go:142는 continued 우선이다. cmd/theora/console/console.js:203은 실행 중 전체 시작을 감춘다. cmd/theora/run_control.go:20, cmd/theora/telegram_poll.go:126은 stop/halt/until 계약이다. cmd/theora/parent.go:74, cmd/theora/console_lifecycle.go:115의 부모 시작이 개별 실행 범위를 덮지 않아야 한다.
1-7. **별도 실행 경계를 놓치면 안 된다.** core/engine/goal_review.go:27은 별도 Goal review를 다룬다. Maestro의 retry·answer 등이 사용자 중단을 우회하지 않아야 한다. cmd/theora/compare.go:167, core/engine/compare.go:105의 비교 자료는 프로젝트 제어에서 제외한다.

## 2. 시작·종료

| 조작 | 범위 |
| --- | --- |
| Task 시작 | 선택 Task와 필요한 미완료 선행 Task 전체 |
| Goal 전체 시작 | 요청 시점 소속 Task 전체와 필요한 미완료 선행 Task |
| 프로젝트 전체 시작 | 요청 시점 등록된 프로젝트 Task 전체. 비교·done·closed 제외 |
| Task 종료 | 선택한 Task만. 함께 시작한 선행 Task는 계속 |
| Goal 전체 종료 | 요청 시점 해당 Goal의 Task들만 |
| 프로젝트 전체 종료 | 해당 프로젝트 Task 전체. 자동시작도 OFF |

시작은 실행 대상을 추가한다. 기존 대상을 지우거나 중복 실행하지 않는다. 선택된 pending/ready와 명시적으로 재시작을 요청한 paused Task가 실행 후보가 된다. 필요한 선행은 기존 보드·그래프·상세에서 시각적으로 식별하게 하고 별도 확인 모달은 두지 않는다.

전체 시작 → 개별 종료 뒤에는 해당 대상이 계속 멈춰 있다. **다시 전체 시작**하면 그 시점 범위의 개별 종료도 해제한다. 일부가 실행 중이어도 전체 시작을 다시 누를 수 있어야 한다.

공유 선행을 종료해도 다른 후행이 필요로 한다는 이유로 다시 켜지 않는다. 미시작 후행은 pending으로 기다리고 실행 의도는 유지한다. 선행이 명시적으로 다시 시작돼 완료되면 선택된 후행이 진행한다. 자료가 있는 paused 후행을 pending으로 덮거나 done을 되돌리지는 않는다.

| 종료 대상 상태 | 결과 |
| --- | --- |
| running | 중단 요청 → 종료 중 → 실제 중단·정리 확인 후 paused |
| 선택된 pending/ready | 실행 대상 해제, 미시작 상태 유지 |
| paused | 자료·상태 유지. 재실행 대기 중이면 그 선택만 해제 |
| blocked | 실행 선택 해제, 질문·한도·실패 원인 유지 |
| done/closed | 되돌리지 않음 |

paused 재시작은 기존 자료로 이어갈 대상을 선택한다. 슬롯 대기 중에는 paused · 실행 대기로 표시하고 실제 실행 전에 running으로 부풀리지 않는다. 실제 중단 전에는 슬롯·touches 점유를 먼저 풀지 않는다.

종료 의도를 취소 신호보다 먼저 저장한다. 작업 공간·기록·대화·attempt·사용량을 보존하고 해당 run의 임시 자료만 정리한다. gate·리뷰·병합은 기존 단계별 재진입 규칙을 사용한다. 모든 단계가 정확히 중단 지점부터 재개된다고 약속하지 않는다.

종료 직후 시작해도 기존 job 종료 전에 같은 작업 공간에서 새 job을 띄우지 않는다. 늦은 중단 결과가 새 시작 의도를 덮지 않아야 한다. 확정된 병합은 done이며, 게시 결과가 불명확하면 확인 전 paused라고 단정하지 않는다. 중단·정리 실패는 표시하고 자료를 보존한다.

blocked 문제를 시작 버튼으로 우회하지 않는다. 답변·승인·retry가 상태를 바꿔도 사용자 종료 의도를 자동 해제하지 않는다. 설계 채팅·조회·사용자 브리핑·비교는 이 조작의 대상이 아니다.

## 3. 고정 실행 순서와 자동시작

**숫자 우선순위는 없다.** G5 시작 → 프로젝트 전체 시작에서 G5가 먼저 선택되도록 Goal의 최초 시작 요청 순서만 저장한다. G5의 미시작 후속 Task에도 적용한다. 종료·재시작·중복 시작은 순서를 바꾸지 않는다.

한 번의 전체 시작으로 처음 선택된 여러 Goal은 기존 Goal 등록순으로 요청 순서를 부여한다. 같은 Goal에서는 실행 가능한 Task의 기존 등록순을 따른다. 선택하지 않은 작업까지 실행시키지는 않는다.

Task 의존·슬롯·touches 조건을 먼저 만족해야 한다. 실행 가능한 후보 중 먼저 요청한 Goal을 우선하고 경합하지 않으면 병렬 진행한다. 앞선 후보가 선행 대기 중이면 독립적인 뒤 후보는 진행할 수 있다. 새 요청 때문에 이미 실행 중인 Task를 끊지 않는다. Goal 전체 완료를 새로운 직렬 장벽으로 추가하지 않는다.

요청 순서는 G5 우선 사례를 유지하기 위한 최소 상태다. 이것까지 없애고 기존 Task 등록순만 사용하면 같은 결과를 보장할 수 없다. 큐 화면이나 순서 편집 기능은 만들지 않는다.

자동시작은 프로젝트별 기본 OFF다. ON 이후 새로 등록한 프로젝트 Task만 대상으로 추가하며 비교 등록은 제외한다. 기존 작업은 소급 시작하지 않는다. 종료했던 Goal의 새 Task도 포함하되 중단된 선행이 필요하면 그 선행을 깨우지 않고 기다린다.

프로젝트 전체 종료는 대상 해제와 자동시작 OFF를 일관되게 저장한다. 이후 전체 시작은 현재 작업만 포함하며 자동시작을 다시 켜지 않는다. 자동시작 OFF 전환만으로는 이미 선택한 작업을 종료하지 않는다.

수동으로 엔진을 껐다 켜면 기존 작업은 대기한다. 자료·요청 순서·사용자 중단 상태를 보존한다. 명시적 시작을 위해 엔진을 띄운 경우 그 범위만 실행한다. 자동 재빌드·장애 복구는 기존 실행 의도를 유지하되 사용자 중단을 해제하지 않는다.

전체 시작과 등록의 동시성은 서버 저장 순서로 정한다. 이후 새 Task 때문에 기존 goal-review의 선행이 늘어도 snapshot 범위를 몰래 넓히지 않는다. 자동시작 OFF에서는 새 작업의 시작이 필요하다는 대기 사유를 표시한다.

## 4. 버튼 위치

G-175의 프로젝트 → 보기 전환 → 검색, 기존 Goal별 보기·상세·열 너비 저장을 재사용한다. 새 Goal 의존 묶음과 우선순위 입력은 추가하지 않는다.

| 위치 | 조작 |
| --- | --- |
| 단일 프로젝트 보드의 검색 아래 운영 줄 | 프로젝트명 + 전체 시작 · 전체 종료 · 자동시작 |
| 프로젝트 목록의 각 행 | 해당 프로젝트 전체 시작 · 전체 종료 |
| 기존 Goal 제목 줄·Goal 상세 상단 | 해당 Goal 전체 시작 · 전체 종료 |
| Task 표의 상태 옆·Task 상세 상단 | 해당 Task 시작 또는 종료 |
| 그래프 | 선택한 노드의 상세에서 Task 조작 |

Goal·프로젝트는 시작/종료를 하나의 토글로 합치지 않는다. 부분 중단 뒤 전체 시작을 다시 눌러야 하기 때문이다. Task는 선택 여부에 따라 조작을 표시하며 선택된 pending/ready/paused도 종료로 실행 대기에서 뺄 수 있게 한다.

전체 프로젝트 조회에 출처 불명의 일괄 조작을 두지 않는다. 검색으로 일부가 숨겨져도 프로젝트 전체의 범위는 변하지 않는다. 비교 화면에는 프로젝트 조작을 붙이지 않는다.

좁은 화면에서는 조작 줄을 감싸 배치하고 기존 표 정보·열 너비를 숨기거나 덮지 않는다. 조작에는 대상이 포함된 접근 가능한 이름과 focus 표시를 준다. 키보드·터치에서도 상세에서 선행 범위를 확인할 수 있어야 한다. paused는 별도 상태로 표시하고 실제 running 수에서 제외한다.

## 5. 구현 경계와 활성화

Task·Goal·프로젝트 명령은 응답에 포함된 해당 출처의 상태를 즉시 반영한다. 성공 뒤 Task 재조회·전체 새로고침·1초 종료 폴링을 하지 않는다. 요청 중 잠금은 같은 조작 대상에만 적용하며, 같은 프로젝트의 다른 조작은 접수하고 최신 응답 세대로 순서대로 전송한다. 정지 중인 Task만 실제 종료 확인까지 비활성화한다. 이후 상태는 실시간 알림으로 갱신하며 공유 UI의 다른 프로젝트도 보이는 목록·상세에 필요한 출처만 구독하고 숨김·이동·상세 닫기 때 연결을 해제한다. 늦은 명령 응답은 같은 세대라도 그 사이 반영한 서버 관측을 되돌리지 않는다.

### 5.1 저장·실행 계약

기존 표를 확장한다. tasks에는 실행 선택과 마지막 명령 세대, goals에는 최초 시작 요청 순서(미요청 0), run_control에는 계약 단계(0 준비/기존 동작, 1 새 동작), 자동시작, 명령 세대를 둔다. 새 표·패키지·설정 프레임워크는 만들지 않는다. 실제 열 이름은 Task 구현에서 하나로 확정하되 이 의미를 중복 저장하는 다른 정본은 만들지 않는다.

시작/종료는 expected generation을 검사한 transaction에서 범위·선행 집합·등록 시점·선택·최초 순서를 함께 확정한다. 동시·중복 요청이 attempt나 최초 순서를 중복 생성하지 않아야 한다. 자동시작과 Goal 추가/Task 추가는 같은 등록 transaction에서 적용한다. 종료 후 늦은 job 결과는 최신 실행 선택을 덮지 않는다. 다시 선택된 paused도 후보이며 실제 실행 전에 running으로 바꾸지 않는다.

기존 goalColumns/taskColumns를 무조건 새 열에 의존하게 만들어 G-175의 옛 프로젝트 읽기를 깨지 않는다. 실행 전용 필드 조회는 계약 지원을 먼저 확인한다. 조회 전용 경로는 생성·migration하지 않고, 옛 프로젝트는 기존 정보를 표시하면서 실행 제어 지원 여부를 구별한다.

goal-review는 저장 Task가 ready여도 별도 background run이 실제로 실행 중일 수 있다. 그 run의 소유 Task를 확인해 취소·paused·재시작을 처리한다. attempt 0의 읽기 리뷰를 일반 implement attempt로 잘못 시작하지 않는다. 완료 PASS가 이미 확정됐다면 done을 유지하고, findings는 기존 fix round 경로로 이어간다.

### 5.2 프로젝트별 전달

현재 wake는 모든 프로젝트가 127.0.0.1:7471을 공유한다(cmd/theora/wake.go:10, run.go:134). 새 계약은 각 자식이 127.0.0.1:0으로 bind한 실제 주소를 해당 프로젝트 runtime에 pid·정규화 경로와 함께 원자적으로 발행한다. 소비자는 명령·SSE 재연결마다 주소와 현재 run.lock pid·출처를 확인한다. 비loopback·다른 프로젝트·stale pid는 거부하고 7471이나 콘솔 시작 프로젝트로 fallback하지 않는다. 공개 --wake-at 옵션이 기존에 있다고 가정하지 않는다.

등록된 출처 ID를 서버에서 경로로 해석하며, 대상 DB·설정·wake·부모를 재사용한다. 프로세스가 없으면 지원하는 바이너리로 대상 엔진을 한 번만 띄운다. 새 부모 냉기동은 작업 대기이므로 기동 뒤 명령의 정확한 범위를 적용한다. 이미 구 부모가 살아 있으면 강제로 종료하거나 DB를 활성화하지 않고 재기동 필요를 표시한다. 비교·설계·다른 프로젝트를 끊지 않는다. 공유 UI의 7470 포트와 브라우저를 중복 생성하지 않는다.

기존 Host/Origin·JSON 크기·strict decoding 검증을 유지한다. G-175의 두 POST 경계는 아래 실행 API에 한해 등록된 외부 출처를 허용하며 계정·설정·Goal 편집 등 다른 쓰기는 계속 차단한다. 임의 경로를 클라이언트에서 받지 않는다.

### 5.3 비교와 비-Task 역할 보존

비교는 프로젝트 실행 선택 집합에서 제외한다. 그렇다고 기존 비교 시작 경로를 삭제하지 않는다. 계약 1에서는 기존 비교 전용 Goal 시작/종료 어댑터가 비교 Task의 별도 실행 선택만 갱신한다. 기존 비교 화면·모델 설정·그룹 전체 admission·진행 중 작업을 끝내는 비교 종료 의미는 이 Goal에서 재설계하지 않는다. 신규 비교는 기존 비교 시작 조작으로 실행 가능해야 한다. 신규 비교 등록은 미선택으로 두어 프로젝트 자동시작에 끌려가지 않게 한다. 이 좁은 어댑터 분리는 별도 비교카드 재설계의 선구현이 아니다.

비교도 같은 job 공간을 쓰는 동안 기존 슬롯·격리 조건을 유지하되 일반 프로젝트 요청 순서가 비교 자체의 내부 순서를 덮지 않게 한다. 프로젝트 전체 종료의 cancel 목록은 일반 프로젝트 Task와 해당 goal-review로 제한한다. 설계·조회·사용자 브리핑은 계속 사용할 수 있다. Maestro 등의 역할 전체를 끄지 않고 중단 Task의 자동 실행·재시작을 유발하는 경계만 막는다.

### 5.4 자체 재빌드 중 전환

준비 Task가 착륙할 때마다 엔진이 재빌드되므로 **계약 0에서는 기존 admission·명령·UI를 그대로 유지한다.** 새 저장 구조·연산·엔진 경로·화면은 테스트에서 계약 1로 검증하지만 준비 중 운영에서 활성화하지 않는다. 마지막 execution-activate Task만 활성화 가능한 코드 표시를 연결한다. 임의의 상시 사용자 설정 토글을 추가하지 않는다.

새 부모는 자식 실행 파일의 실행 계약 지원 정보를 읽어 지원하지 않는 자식이나 이전 바이너리로 자동 fallback하지 않는다. 새 계약 DB에 old child를 실행시키기 전에 거부하는 fake-launch 검사를 둔다. 구 부모 아래 자동 child 교체는 활성화를 시작할 수 없고 계약 0에서 이 Goal의 마지막 goal-review까지 계속 동작해야 한다.

모든 코드가 착륙한 뒤 **지원하는 부모를 직접 새로 띄운 냉기동**에서만 다음을 수행한다: 기존 부모/자식 잠금이 없음 확인 → 일관된 SQLite 백업을 .theora 아래 생성 → 저장 형식·지원 코드 확인 → 단일 transaction으로 계약 1 전환. 실패하면 rollback하고 작업은 실행하지 않는다. 일반 작업의 선택과 자동시작은 비운 대기로 시작하며, 열린 run·중단 자료는 기존 판별 경로로 보존하고 실제 interrupted 작업은 paused로 표시한다. 새 부모의 명시적 start 인자가 있으면 활성화 뒤 그 범위만 별도 명령으로 적용한다. 비교도 기존 수동 냉기동의 정지 의미를 유지하고, 이후 비교 전용 시작으로만 실행한다. 과거 최초 요청 순서는 기록이 없으면 추정하지 않고 다음 명시적 시작 때 부여한다.

이후 자동 자식 교체는 선택·명령 세대·자동시작을 유지한다. 사람의 수동 재기동은 기존 작업 대기 규칙을 적용한다. 구 콘솔의 옛 제어 경로는 활성화된 DB에 mode/target을 쓰지 못하도록 명확히 거부한다. 구 바이너리 수동 실행은 지원하지 않으며 운영 안내에 명시한다. 임의의 오래된 실행 파일까지 소급 수정할 수 있다고 주장하지 않는다. 운영 부모 재시작·백업·전환 확인은 착륙 뒤 운영 관찰이고, implementer는 실제 운영 DB를 직접 바꾸지 않는다.

### 5.5 명령·화면 계약

새 POST /execution은 출처 ID, scope(project/goal/task), action(start/stop/auto), target, expected generation을 받는다. auto는 project scope만 가능하다. 사용자 입력 오류·지원 안 됨·경합은 구별하고, 실제 중단 완료 전에 성공 완료 표시를 하지 않는다. 아직 준비 중이면 새 API를 노출하지 않거나 사용 불가로 응답한다. 모든 새 화면은 snapshot의 계약 지원 여부에 따라 표시한다.

계약 1 CLI start/stop [goal[/task]]는 명시한 범위이며 인자 없음은 프로젝트다. 기존 goal start/stop은 같은 일반 Goal 의미로 연결한다. --until, stop --now, Telegram /halt는 제거 안내를 반환하며 전체 시작으로 오해석하지 않는다. Telegram /run과 /stop은 연결된 프로젝트에만 새 의미로 적용한다. 계약 0에서는 기존 의미를 유지한다.

명령 후에는 대상 프로젝트의 최신 상태를 읽는다. 외부 프로젝트의 60초 polling만으로 중단 완료를 판단하지 않는다. 출처 변경·동시 요청·늦은 응답은 기존 serial 처리와 명령 세대로 걸러내고, 실패한 요청은 제어 옆에 남긴다. 기존 작업 정보·열 너비·로그 스크롤은 보존한다.

## 6. 완료 조건

| 번호 | 시나리오 | 확인할 결과 |
| --- | --- | --- |
| S01 | C 시작으로 A→B→C 선택 후 C만 종료 | 선행 포함 시작, C만 해제, A·B 계속 |
| S02 | G5 시작 → 전체 시작 | 실행 가능한 G5 작업부터, 나머지 자동 진행·독립 작업 병렬 |
| S03 | S02 뒤 G5 종료 → G5 시작 | 다른 Goal 계속, G5 자료·최초 요청 순서 유지 |
| S04 | 전체 시작 → 개별 종료 → 전체 시작 | 중단 대상 재포함, 중복 attempt 없음 |
| S05 | 구현/gate/리뷰/병합 중 개별 종료·재시작 | 해당 Task만 중단·자료 보존·단계별 재진입 |
| S06 | 공유 선행 종료 | 자동 재시작 없이 후행 대기, done 불변 |
| S07 | 종료와 병합 완료·즉시 재시작 경합 | 실제 done 유지, 같은 작업 공간 중복 job 없음 |
| S08 | 전체 시작 후 새 등록, 자동시작 OFF/ON | OFF는 미선택, ON은 새 작업만 포함, 기존 중단 유지 |
| S09 | 자동시작 ON → 프로젝트 전체 종료 → 새 등록 | 자동시작 OFF, 새 작업 미실행 |
| S10 | 종료했던 Goal에 새 Task 등록, 자동시작 ON | 새 작업만 포함, 중단 선행이 있으면 대기 |
| S11 | 수동 재기동 / 자동 재빌드·복구 | 수동은 대기, 자동은 의도 유지, 사용자 paused 보존 |
| S12 | 두 프로젝트에 같은 ID, 비교·설계 동시 실행 | 선택 프로젝트 Task만 제어, 다른 작업 무영향 |
| S13 | 일부만 중단된 화면·좁은 화면 | 전체 시작을 다시 누를 수 있고 조작 대상이 명확함 |

**리뷰 전 필수:** implementer가 임시 DB·fake provider·임시 Git으로 담당 시나리오를 검증하고 원문을 남긴다. 전체 검사는 gate가 한다. 임시 자료는 .theora/ 아래에 두고 운영 DB·설정을 시험에 쓰지 않는다.

**착륙 뒤 관찰:** 임시 프로젝트 두 개·별도 포트에서 S02~S04·S08~S13을 확인한다. 1440px·1024px·390px의 표·상세·키보드/터치와 paused 표시를 확인하고 .theora/evidence/task-execution-control/에 기록한다. 실행하지 않은 검사는 통과로 보고하지 않는다.

## 7. 하지 않는 것

숫자 우선순위·편집·선행 전파·입력 제약, Goal 의존 묶음·공유 순위·묶음 유지 정책, 큐 화면, 여기까지, 종료/강제종료 분리, 비교 재설계를 제외한다. 이전 관련 합의와 시안은 이번 범위 축소로 대체한다.

기존 단순 Goal별 그룹 표시와 Task 의존은 재사용한다. 새 dependency·UI 프레임워크·모든 프로젝트 일괄 조작·프로젝트 간 전역 스케줄러는 만들지 않는다.

## 8. Task

병렬 등록 계획이다. 첫 Task는 이미 구현된 G-175 project-source에 의존하며, 나머지 G-175 결과는 이를 사용하는 Task에서 기다린다. 모든 준비 Task는 계약 0의 운영 동작을 유지하고 마지막 activation 코드까지 테스트에서만 계약 1을 사용한다. 새 부모 냉기동으로만 실제 계약을 전환한다. production 줄 수는 추정이며 범위를 누락해 맞추지 않는다. 실제로 한 Task가 약 250줄을 크게 넘으면 경계를 나누도록 보고한다. 마지막 goal-review는 엔진이 자동 추가하므로 카드에 수동으로 넣지 않는다.

1. **execution-schema — 실행 선택과 중단 상태를 저장한다** (production 약 230줄) — 읽을 절: §2·§5.1·§5.4, DESIGN §3·§5. 부족한 것: 1-2·1-3.

G-175 project-source의 완료와 실제 통합 head의 읽기 전용 store 계약을 대조한다. G-175의 나머지 UI 완료는 기다리지 않는다. 기존 goalColumns/taskColumns를 새 열에 무조건 의존시키지 않고 옛 프로젝트의 조회를 보존한다. 기존 tables에 tasks 실행 선택, goals 최초 요청 순서, run_control의 자동시작/계약 단계와 명령 세대를 추가하고 paused CHECK 전환을 수행한다. 새 표·패키지는 만들지 않는다. 계약 단계 0에서는 기존 실행 경로·상태·등록 동작을 유지하고 실제 paused를 생성하지 않는다. 이후 Task가 같은 저장 계약을 사용하도록 읽기 타입과 순수 graph 전이를 준비한다. 보통 Task와 attempt 0의 슬롯 밖 goal-review의 상태를 구별할 수 있어야 한다.

리뷰 전 필수 완료 조건: TestExecutionSchema: 기존 행·FK·run 기록을 보존하고 두 동시 open과 rollback을 검사한다. TestExecutionPausedTransition: 사용자 중단과 재시작의 합법 전이, done 불변을 검사한다.

변경 허용 경로: core/store/execution_schema.go, core/store/execution_schema_test.go, core/store/schema.sql, core/store/store.go, core/store/tasks.go, core/store/seq.go, core/store/read.go, core/store/read_test.go, core/graph/model.go, core/graph/transition.go, core/graph/transition_test.go, docs/core/design/04-execution.md, docs/core/design/05-storage.md.

touches: core/store/execution_schema.go, core/graph/model.go, core/store/schema.sql. deps: console-project-board/project-source.

2. **execution-selection — 시작 범위와 요청 순서를 기록한다** (production 약 250줄) — 읽을 절: §2·§3·§5.1, DESIGN §3·§4·§5. 부족한 것: 1-2·1-6.

명시적 시작/종료의 범위 계산과 저장을 하나의 transaction으로 적용한다. 최초 실행 요청 순서는 Goal별로 한 번만 부여하고 전체 시작의 처음 선택된 Goal은 등록순으로 정한다. 요청 세대로 실제 중단 중 재시작·중복 재전송·늦은 결과를 구별한다. 숫자 우선순위와 큐를 추가하지 않는다. pending/ready와 명시적으로 선택된 paused가 후보이며 blocked 원인을 지우지 않는다. 계약 0의 운영 호출에서는 새 API를 공개하지 않고 fixture에서 검증한다.

리뷰 전 필수 완료 조건: TestExecutionSelection: 선행 closure, C만 종료, snapshot과 신규 등록 경합, 전체 재시작, 비교/내부 역할 제외를 검사한다. TestExecutionRequestOrder: G5 먼저 요청, 동일 요청 재전송, 종료/재시작, 동시 요청에서도 최초 순서 유지.

변경 허용 경로: core/store/execution.go, core/store/execution_test.go, core/store/tasks.go, core/store/seq.go, core/graph/execution.go, core/graph/execution_test.go, docs/core/design/04-execution.md.

touches: core/store/execution.go, core/graph/execution.go. deps: execution-schema.

3. **execution-admission — 선택한 작업만 순서대로 실행한다** (production 약 240줄) — 읽을 절: §2·§3·§5.1·§5.3, DESIGN §3·§4·§17.5. 부족한 것: 1-4·1-6·1-7.

계약 1의 후보 선택은 실행 의도와 최초 요청 순서를 사용하고 continued를 무조건 앞에 넣지 않는다. active 작업에는 선점하지 않는다. 계약 0에서는 기존 admission을 유지한다. 비교 후보는 §5.3의 별도 실행 의도를 사용하며 현 비교 그룹·짝 선택과 결과 처리를 유지한다. 일반 프로젝트 명령으로 비교 실행 선택을 변경하지 않는다. 부수 역할 전체를 끄지 않고 중단 Task를 재실행시키는 동작만 차단한다.

리뷰 전 필수 완료 조건: TestExecutionAdmission: G5→전체 시작, paused 후보와 신규 후보 순서, 슬롯·touches·의존을 검사한다. TestExecutionAncillaryIsolation: 사용자 종료가 자동 retry/answer로 해제되지 않고 설계·브리핑·비교에 영향 없음.

변경 허용 경로: core/engine/execution.go, core/engine/execution_test.go, core/engine/run_control.go, core/engine/scheduler.go, core/engine/types.go, core/engine/maestro.go, core/engine/maestro_actions.go, core/engine/compare.go, core/engine/compare_test.go, docs/core/design/04-execution.md, docs/core/design/17-05-maestro.md.

touches: core/engine/execution.go, core/engine/run_control.go. deps: execution-selection.

4. **task-stop — Task를 중단하고 같은 작업을 이어간다** (production 약 250줄) — 읽을 절: §2·§5.1, DESIGN §3·§4·§17.2·§17.22. 부족한 것: 1-4·1-5.

선택 해제 의도를 먼저 저장한 뒤 해당 job cancel만 호출한다. 실제 종료·정리 뒤 graph 전이로 paused를 기록한다. 작업이 남아 있으면 슬롯·touches를 풀지 않는다. 같은 엔진 프로세스 안에서 기존 복원 함수를 재사용해 이어가고 전체 reset/temp 삭제를 호출하지 않는다. 사용자 중단과 자동 교체를 구별하고 최신 명령을 늦은 결과로 덮지 않는다. 계약 0의 실행은 변경하지 않는다.

리뷰 전 필수 완료 조건: TestTaskStopStages: implement/gate/review/merge 중 중단·자료보존·동일 attempt 재시작을 검사한다. TestTaskStopLatestStart: 종료 중 시작과 늦은 결과, 동일 worktree 중복 job 금지. TestTaskStopPublishedMerge: 확정/불명확 게시를 확인한 뒤 done/paused 판정.

변경 허용 경로: core/engine/task_stop.go, core/engine/task_stop_test.go, core/engine/scheduler.go, core/engine/types.go, core/engine/attempt.go, core/engine/reset.go, core/engine/restart.go, core/engine/stages.go, core/engine/run_temp.go, core/engine/restart_test.go, core/engine/run_temp_test.go, docs/core/design/17-02-continuation.md, docs/core/design/17-22-worktree-continue.md.

touches: core/engine/task_stop.go, core/engine/scheduler.go. deps: execution-admission.

5. **goal-review-stop — Goal 리뷰도 Task 단위로 중단한다** (production 약 180줄) — 읽을 절: §2·§5.1·§5.3, DESIGN §3·§4·§17.2. 부족한 것: 1-7.

일반 e.active 밖의 Goal review run 소유 Task를 확인해 개별·Goal·프로젝트 종료에 포함한다. 단순 ready 선택 해제로 끝내지 않는다. 기존 review PASS→done과 findings→fix round 경로를 보존한다. 다른 Goal review·designer·briefer는 취소하지 않는다. 계약 0의 흐름은 유지한다.

리뷰 전 필수 완료 조건: TestGoalReviewTaskStop: 저장상 ready여도 실제 슬롯 밖 리뷰를 취소하고 paused 표시. TestGoalReviewStopRace: 늦은 PASS는 실제 완료 증거로 done, 중단 후 재시작은 일반 구현 attempt/worktree를 새로 만들지 않고 리뷰를 이어서 또는 재실행.

변경 허용 경로: core/engine/goal_review.go, core/engine/goal_review_test.go, core/engine/goal_review_restart_test.go, core/engine/background_jobs.go, core/engine/types.go, core/store/goal_review.go, core/store/goal_review_test.go, core/graph/transition.go, core/graph/transition_test.go, docs/core/design/04-execution.md.

touches: core/engine/goal_review.go, core/store/goal_review.go. deps: task-stop.

6. **registration-start — 새 등록에만 자동시작을 적용한다** (production 약 180줄) — 읽을 절: §3·§5.1, DESIGN §3·§5·§16. 부족한 것: 1-2·1-7.

계약 1에서 AddGoal/UpdateGoal 등 공통 저장 경계가 새 일반 Task만 선택한다. 프로젝트 전체 종료는 선택 해제와 auto OFF를 원자적으로 적용한다. Goal 종료를 미래 등록의 영구 차단으로 남기지 않는다. 비교·내부 합성 역할은 자동시작에서 제외한다. 비교는 기존 제어 어댑터로만 실행 의도를 바꾸며 현재 UI·짝 실행·완료 정의를 유지한다. 신규 비교는 명시적 기존 비교 시작으로 실행 가능하도록 준비한다.

리뷰 전 필수 완료 조건: TestExecutionAutoStart: OFF/ON 전환, 기존 Goal 새 Task, 내부 등록, 중단 선행, 전체 종료와 동시 등록을 검사한다. TestCompareControlIsolation: 신규 비교의 기존 명시적 시작 및 비교 종료는 유지하되 프로젝트 전체/자동시작에 미포함.

변경 허용 경로: core/store/execution.go, core/store/execution_test.go, core/store/tasks.go, core/store/goal_update.go, core/store/goal_update_test.go, core/store/goal_stop.go, core/engine/maestro_actions.go, cmd/theora/compare.go, cmd/theora/goal_stop.go, cmd/theora/console_compare.go, docs/core/design/05-storage.md.

touches: core/store/execution.go, core/store/tasks.go, core/store/goal_update.go. deps: execution-selection.

7. **project-wake — 프로젝트별 엔진 주소를 찾는다** (production 약 240줄) — 읽을 절: §5.2·§5.4, DESIGN §3·§10·§17.8·§17.11. 부족한 것: 1-1·1-6.

현재 7471 고정 wake를 계약 1에서 프로젝트별 실제 loopback endpoint로 바꾼다. runtime에 프로젝트 정규화 경로·자식 pid·실제 주소를 원자적으로 발행하고 소비자는 각 명령/재연결에서 검증해 읽는다. 고정 포트나 다른 프로젝트로 fallback하지 않는다. 명시적 테스트 주소 주입은 유지한다. 계약 0에서는 기존 주소/경로를 유지한다. 새 공개 --wake-at 옵션이 이미 있다고 가정하지 않는다. 기존 같은 디렉터리 wake 호출부를 이 경계로 연결한다.

리뷰 전 필수 완료 조건: TestProjectExecutionEndpoint: 임시 프로젝트 둘이 127.0.0.1:0에 독립 bind하고 주소·pid 일치, stale/다른 출처/비loopback 거부, 자식 교체 후 재조회. TestProjectWakeIsolation: 각 명령과 SSE 연결이 대상 엔진에만 전달.

변경 허용 경로: cmd/theora/wake.go, cmd/theora/wake_test.go, cmd/theora/run.go, cmd/theora/execution_endpoint.go, cmd/theora/execution_endpoint_test.go, cmd/theora/ui.go, cmd/theora/console_write.go, cmd/theora/console_lifecycle.go, cmd/theora/tasks.go, cmd/theora/goal_stop.go, cmd/theora/goal_issue.go, cmd/theora/telegram.go, cmd/theora/telegram_poll.go, cmd/theora/telegram_brief.go, cmd/theora/console_order.go, cmd/theora/console_provider.go, cmd/theora/console_settings.go, cmd/theora/quota_skip.go, cmd/theora/parent_ui.go, docs/core/design/17-08-wake.md, docs/core/design/17-11-console.md.

운영 승인(2026-10-16, project-wake 1차 needs_input): 기존 같은 디렉터리 wake 호출부인 cmd/theora/console_events.go, cmd/theora/run_control.go, cmd/theora/compare.go, cmd/theora/account_switch.go, cmd/theora/child_signals.go의 wake 연결 부분만 프로젝트별 endpoint 조회 경계로 연결하도록 allowed·touches에 더한다. 각 명령의 의미와 계약 0은 유지하고 새 API·활성화·부모 실행 제어는 선구현하지 않는다. 회귀 검사는 wake_test.go·execution_endpoint_test.go에 둔다.

touches: cmd/theora/wake.go, cmd/theora/run.go, cmd/theora/execution_endpoint.go, cmd/theora/console_events.go, cmd/theora/run_control.go, cmd/theora/compare.go, cmd/theora/account_switch.go, cmd/theora/child_signals.go. deps: execution-schema.

8. **parent-contract — 새 실행 계약의 기동 경계를 준비한다** (production 약 240줄) — 읽을 절: §3·§5.4, DESIGN §3·§10·§17.10·§17.11. 부족한 것: 1-6.

§5.4의 준비/활성 경계를 구현한다. 최종 activation 준비 전에는 새 부모도 계약0을 유지한다. 새로운 부모가 실행 파일의 지원 계약을 확인하고 호환하지 않는 child/fallback을 시작하지 않는 경계를 추가한다. 구 부모의 자동 자식 교체는 활성화를 못 한다. 자식이 남긴 활성 의도는 수동 새 부모의 전체 실행으로 해석하지 않는다. 공유 UI 포트를 다른 프로젝트 시작으로 중복 생성하지 않는다.

리뷰 전 필수 완료 조건: TestExecutionParentContract: 구 부모 아래 자동 child 교체는 계약0 유지, 지원 부모만 냉기동 전환. TestExecutionFallbackVersion: 활성 계약을 모르는 fallback 자식 거부. TestExecutionColdStart: 수동 기동 기존 작업 대기와 명시 범위 시작 구별.

변경 허용 경로: cmd/theora/parent.go, cmd/theora/parent_test.go, cmd/theora/parent_round2_test.go, cmd/theora/parent_ui.go, cmd/theora/parent_ui_test.go, cmd/theora/child_signals.go, cmd/theora/run.go, cmd/theora/main.go, cmd/theora/execution_contract.go, cmd/theora/execution_contract_test.go, core/store/execution_schema.go, core/store/execution_schema_test.go, docs/core/design/17-10-rebuild.md, docs/core/design/17-11-console.md.

운영 승인(2026-10-16, parent-contract round 3 리뷰 Finding 1): core/engine/reset.go를 allowed·touches에 더한다. 범위는 수동 냉기동에서 paused가 된 비교 Task의 열린 run을 기존 interruptOpenRuns 경로로 interrupted 종료(continued_from·output_only provenance 유지)하는 것뿐이다. paused Task를 RunningTasks나 running attempt 재진입/Reset 루프에 섞지 않고, Store에 종료 SQL을 복제하거나 새 공개 API·활성화 동작을 추가하지 않는다. 회귀 검사는 execution_contract_test.go의 TestExecutionColdStartComparison에 열린 implement run fixture로 둔다.

touches: cmd/theora/parent.go, cmd/theora/execution_contract.go, core/engine/reset.go. deps: project-wake.

9. **execution-api — 프로젝트 출처를 포함한 실행 API를 제공한다** (production 약 240줄) — 읽을 절: §2·§4·§5.2·§5.5, DESIGN §3·§13·§17.3·§17.11. 부족한 것: 1-1·1-6.

새 POST /execution API에 project source, scope(project/goal/task), action(start/stop/auto), target, expected generation을 엄격히 검사한다. auto는 project scope만 허용한다. 등록 출처로 대상 DB·설정·endpoint를 찾고 current project fallback은 하지 않는다. G-175의 두 쓰기 진입점에서 이 실행 API만 외부 허용하고 다른 외부 쓰기는 계속 거부한다. 계약0에서 공개 요청은 아직 사용 불가로 응답한다. 목표 엔진이 꺼져 있으면 저장한 범위를 보존한 채 해당 엔진만 띄운다.

리뷰 전 필수 완료 조건: TestConsoleExecutionScope: 등록 출처·같은 ID 프로젝트 격리·invalid scope/terminal/foreign 비교 거부·Origin/Host 검증. TestConsoleExecutionLaunch: 꺼진 대상 엔진만 단일 기동, 선택 범위 보존, 실패 후 의도·오류 표시.

변경 허용 경로: cmd/theora/console_execution.go, cmd/theora/console_execution_test.go, cmd/theora/console_projects.go, cmd/theora/console_project_data.go, cmd/theora/console_project_detail.go, cmd/theora/console_write.go, cmd/theora/console_lifecycle.go, cmd/theora/ui.go, core/store/execution.go, docs/core/design/17-03-ui-write.md, docs/core/design/17-11-console.md.

touches: cmd/theora/console_execution.go, cmd/theora/console_projects.go. deps: goal-review-stop, parent-contract, registration-start, console-project-board/project-detail.

10. **execution-cli — 명령과 Telegram의 실행 의미를 맞춘다** (production 약 200줄) — 읽을 절: §2·§3·§5.5, DESIGN §3·§10·§17.18. 부족한 것: 1-6.

계약1에서 start/stop [goal[/task]]는 해당 명시 범위를 뜻하며 인자 없음은 프로젝트다. 기존 goal start/stop도 새 일반 Goal 동작으로 연결한다. --until과 stop --now, /halt는 제거 안내와 오류/안내를 반환하고 기존까지/긴급별도동작을 실행하지 않는다. /run과 /stop은 연결 프로젝트에만 적용한다. 비교의 기존 전용 제어는 §5.3대로 별도 분기한다. 계약0 동안 기존 CLI/Telegram 의미는 유지한다.

리뷰 전 필수 완료 조건: TestExecutionCommandScopes: start/stop의 project·Goal·Task 명시 범위와 잘못된 인자 검사. TestExecutionRemovedCommands: --until/stop --now 및 /halt가 전체 시작으로 오해석되지 않음. TestExecutionTelegram: /run 현재 project snapshot 시작, /stop 즉시 Task 종료.

변경 허용 경로: cmd/theora/run_control.go, cmd/theora/run_control_test.go, cmd/theora/main.go, cmd/theora/main_test.go, cmd/theora/tasks.go, cmd/theora/goal_stop.go, cmd/theora/goal_stop_test.go, cmd/theora/telegram_poll.go, cmd/theora/telegram_poll_test.go, cmd/theora/telegram_status.go, cmd/theora/output.go, docs/core/design/10-cli.md, docs/core/design/17-18-telegram-handoff.md.

touches: cmd/theora/run_control.go, cmd/theora/main.go, cmd/theora/telegram_poll.go. deps: execution-api.

11. **execution-view — 실제 실행과 중단을 화면에 전달한다** (production 약 220줄) — 읽을 절: §2·§4·§5.5, DESIGN §3·§17.11. 부족한 것: 1-3·1-7.

snapshot·상세·CLI 집계에서 실행 선택·실제 active·paused·종료 중·명령 세대를 구별해 제공한다. 슬롯 밖 goal-review도 실제 소유 작업을 표시한다. 새 열이 없는 옛 프로젝트는 G-175 방식으로 조회하고 실행 제어 지원 안 됨을 반환한다. 조회로 migration하지 않는다. 명령 후 대상의 최신 상태를 읽고 늦은 응답이 다른 출처나 새 명령을 덮지 않게 한다. 계약 0의 projection은 기존 UI 계약을 유지한다.

리뷰 전 필수 완료 조건: TestExecutionProjection: paused를 running 수에서 제외하고 미선택·실행 대기·종료 중·슬롯 밖 Goal review를 구별한다. TestExecutionProjectionSource: 프로젝트 출처별 세대, 늦은 응답, 명령 후 최신 조회를 검증한다.

변경 허용 경로: cmd/theora/console_snapshot.go, cmd/theora/console_snapshot_test.go, cmd/theora/console_api.go, cmd/theora/console_project_data.go, cmd/theora/console_project_detail.go, cmd/theora/console_execution_view.go, cmd/theora/console_execution_view_test.go, cmd/theora/output.go, core/briefer/task.go, core/briefer/reads.go, core/graph/model.go, docs/core/design/17-11-console.md.

touches: cmd/theora/console_snapshot.go, cmd/theora/console_execution_view.go. deps: execution-api.

12. **task-controls — Task 시작과 종료 버튼을 배치한다** (production 약 220줄) — 읽을 절: §4·§5.5, DESIGN §3·§17.11·§17.24. 부족한 것: 1-3·1-6.

기존 상태 옆과 상세 상단에 Task 시작/종료를 배치한다. 숫자 우선순위·Goal 의존 묶음·큐 UI는 추가하지 않는다. 선행 범위는 기존 표·그래프·상세로 표시하고 확인 모달은 두지 않는다. G-175의 출처 키·늦은 응답 폐기·열 너비 유지를 재사용한다. 계약 1에서 새 UI를, 계약 0에서 기존 UI를 유지한다. 새 모듈은 static 허용 목록에 등록한다. fixture에서 desktop과 좁은 화면의 조작을 확인한다.

리뷰 전 필수 완료 조건: TestConsoleTaskExecution: paused·ready·pending 선택에 맞는 시작/종료, 종료 중, done의 조작 없음, Task 명령 출처를 검사한다. JS 동작 검사: 선행 범위와 키보드·터치 접근, until 제거, 행 클릭과 버튼 조작 분리.

변경 허용 경로: cmd/theora/console/execution.js, cmd/theora/console/console.js, cmd/theora/console/views.js, cmd/theora/console/console.css, cmd/theora/console/table.js, cmd/theora/console_api.go, cmd/theora/console_execution_test.go, cmd/theora/console_execution_test.mjs, docs/core/design/17-11-console.md, docs/core/design/17-24-console-layout.md.

touches: cmd/theora/console/execution.js, cmd/theora/console/views.js. deps: execution-cli, execution-view, console-project-board/table-sizing.

13. **project-controls — Goal과 프로젝트 전체 조작을 배치한다** (production 약 220줄) — 읽을 절: §3·§4·§5.5, DESIGN §3·§17.11·§17.24. 부족한 것: 1-1·1-6.

단일 프로젝트 검색 아래 운영 줄, 프로젝트 목록 행, 기존 Goal 제목과 상세에 전체 시작·전체 종료를 각각 둔다. 시작/종료를 토글 하나로 합치지 않는다. 자동시작 기본 OFF와 새 등록만 포함하는 의미를 표시한다. 전체 프로젝트·비교 화면에 출처 불명의 버튼을 두지 않는다. 기존 Goal별 그룹 외의 새 묶음·우선순위 입력은 없다. 계약 0 UI는 변경하지 않는다.

리뷰 전 필수 완료 조건: TestConsoleBulkExecution: 일부 paused가 있어도 전체 시작 재요청 가능, 전체 종료의 auto OFF, 검색과 실행 범위 분리, 전체 프로젝트 조회에 일괄 버튼 없음. 브라우저 fixture: 1440/1024/390px에서 표·상세 조작과 출처 일치.

변경 허용 경로: cmd/theora/console/execution.js, cmd/theora/console/console.js, cmd/theora/console/views.js, cmd/theora/console/index.html, cmd/theora/console/console.css, cmd/theora/console/table.js, cmd/theora/console_execution_test.go, cmd/theora/console_execution_test.mjs, docs/core/design/17-11-console.md, docs/core/design/17-24-console-layout.md.

touches: cmd/theora/console/execution.js, cmd/theora/console/index.html. deps: task-controls, console-project-board/sidebar-layout.

14. **execution-activate — 준비된 실행 계약을 한 번에 활성화한다** (production 약 120줄) — 읽을 절: §5.4·§6, DESIGN §1·§3·§10·§17.10·§17.11. 부족한 것: 1-2·1-3·1-6·1-7.

모든 준비 Task가 끝난 코드에서만 새 부모의 활성화 가능 표시를 연결한다. 구 부모 아래 자동 child 교체는 계약 0으로 이 Goal의 마지막 리뷰까지 진행 가능해야 한다. 새 부모 냉기동에서만 잠금·백업·지원 버전 검사 뒤 원자적으로 전환하고 프로젝트 작업은 대기한다. 실제 운영 부모 재시작은 착륙 뒤 운영 관찰로 남기며 이 Task가 운영 DB를 직접 바꾸지 않는다. 설계 정본의 옛 동작을 새 계약으로 바꾼다. 지원하지 않는 바이너리로 자동 fallback하지 않으며 새 자식 실패 시 자료를 보존하고 실패를 표시한다. DESIGN §1.3의 다중 프로젝트 동시 운영 보류 문장을 이번에 승인된 등록 프로젝트별 Task 실행 제어 범위로 갱신한다. 다른 보류 항목은 바꾸지 않는다.

리뷰 전 필수 완료 조건: TestExecutionActivation: 준비 중 기존 실행 유지, 지원 부모 냉기동만 계약 1 전환, 수동 기동의 선택 비움, 자동 child 교체의 선택 유지, 구 endpoint 거부, 비교 전용 제어 도달 가능, migration rollback을 검사한다. TestExecutionTwoProjects: 두 임시 프로젝트에서 S02~S12를 종단간 검증한다.

변경 허용 경로: cmd/theora/execution_contract.go, cmd/theora/execution_contract_test.go, cmd/theora/parent.go, cmd/theora/parent_test.go, core/store/execution_schema.go, core/store/execution_schema_test.go, docs/core/OPERATOR-BRIEF.md, docs/core/design/04-execution.md, docs/core/design/05-storage.md, docs/core/design/10-cli.md, docs/design/run-control.md, docs/design/goal-order.md, docs/design/console-project-board.md, docs/core/design/17-10-rebuild.md, docs/core/design/17-11-console.md, docs/core/design/01-scope.md.

운영 승인(2026-10-16, execution-activate 1차 needs_input): cmd/theora/console_lifecycle.go를 allowed·touches에 더한다. 범위는 계약 1에서 consoleControl.runControl의 /run/control·/engine/start mode/target 쓰기와 자식 시작을 409 + /execution 안내로 거부하는 것뿐이다(§5.4). 계약 0과 비교 전용 제어는 유지하고 회귀 검사는 execution_contract_test.go에 launcher 주입으로 실제 자식 실행 없이 둔다.

운영 승인(2026-10-16, execution-activate 2차 needs_input): cmd/theora/console_execution_test.mjs를 allowed·touches에 더한다. 범위는 TestConsoleBulkExecution의 전체 프로젝트 전환 대기(:213)에 #project-operations 안의 이전 bulk-execution 버튼 제거를 함께 기다리게 하는 것뿐이다. 원인은 applyRoute가 조회 전에 hidden만 세우고 버튼 DOM은 readBoard 완료 뒤 projectOperations가 비우는 경합이다(gate run 5799: comparison gained project controls). 기존 단언·기대값·timeout·실제 브라우저/DOM 검사와 console.js는 바꾸지 않는다. 수정 뒤 해당 테스트를 반복 실행해 원문을 남긴다.

운영 승인(2026-10-16, execution-activate 3차 needs_input, review run 5807 finding 2건): 새 파일 cmd/theora/execution_boundary_test.go를 allowed·touches에 더한다. 범위는 두 finding의 회귀 검사와 TestExecutionTwoProjects가 부르는 검증 단계·fixture 분리뿐이다: (1) 냉기동 지원 검사 도중 옛 /run/control·/engine/start 요청을 경합시켜 전환 뒤 409 + /execution 안내, DB mode/target·halt·launcher 무변경 확인, (2) runnable G5/G2를 함께 대기시킨 실제 dispatch 순서와 종료·재시작 뒤 최초 요청 순서 보존, 두 프로젝트의 같은 ID 작업을 동시에 실행한 채 한쪽 종료가 다른 쪽 provider/run을 유지하는지 확인. 기존 진입점과 단언은 유지하고 파일 상한(900)을 피하려고 삭제·압축하지 않는다. production 수정은 이미 허용된 파일 안에서 하고 새 dependency·공개 API·DB 표·플랫폼 분기를 더하지 않는다.

touches: cmd/theora/execution_contract.go, core/store/execution_schema.go, cmd/theora/console_lifecycle.go, cmd/theora/console_execution_test.mjs, cmd/theora/execution_boundary_test.go. deps: execution-admission, execution-api, execution-cli, execution-schema, execution-selection, execution-view, goal-review-stop, parent-contract, project-controls, project-wake, registration-start, task-controls, task-stop, console-project-board/goal-review.

등록과 실행 범위의 교체는 §9를 따른다. 기존 G-176에 허용된 작업 범위만 대체하고 부모를 재시작하지 않는다.

## 9. 의존성 판정과 병렬 실행

2026-10-15 사용자의 병렬 재구성 요청으로 G-176 task-execution-control의 미착수 구현 14개를 이 Goal로 옮긴다. 기능·완료 조건·허용 경로는 보존하며 G-175와 G-177의 진행 중 작업을 끊지 않는다. 기존 G-176은 대체 등록을 확인한 뒤 사유를 남겨 닫는다.

의존성 판정 기준은 다음과 같다. 각 의존선은 소비할 선행 산출물 또는 명시적인 최종 통합 검증 조건을 설명해야 한다. 선행 없이 현재 통합 head에서 해당 Task를 구현·검증할 수 있으면 의존선을 추가하지 않는다. 같은 파일·패키지·설계 문서를 수정한다는 이유, 등록 순서, 막연한 안전성은 deps의 근거가 아니다. 실제 수정 파일의 동시 점유는 touches로 처리하고, 부수 수정 가능 경로는 allowed에 둔다. 파일 충돌을 감추려고 touches에서 실제 수정 파일을 빼지 않는다. 독립 작업이 임시 가짜 구현이나 선구현을 요구한다면 그 작업은 독립이 아니다.

| 후속 Task | 선행 산출물 / 대기 이유 |
| --- | --- |
| execution-schema | G-175 project-source의 읽기 전용 store와 옛 DB 조회 계약. 나머지 표·사이드바는 소비하지 않는다. |
| execution-selection | execution-schema가 제공하는 실행 선택·명령 세대·상태 저장 형식. |
| execution-admission | execution-selection의 선택 집합·요청 순서. |
| task-stop | execution-admission이 연결한 실행 선택과 job admission 경계. |
| goal-review-stop | task-stop의 중단·재시작 처리에 슬롯 밖 리뷰를 연결. |
| registration-start | execution-selection의 선택 저장 연산을 신규 등록 transaction에 연결. |
| project-wake | execution-schema의 계약 단계 0/1 구분으로 기존 wake 동작을 보존. |
| parent-contract | project-wake의 프로젝트별 endpoint·자식 연결 계약. |
| execution-api | goal-review-stop의 중단 처리, registration-start의 자동시작 연산, parent-contract의 대상 기동 경계와 G-175 project-detail의 출처별 쓰기 거부 경계. |
| execution-cli | execution-api의 출처·범위·명령 계약을 CLI/Telegram에서 사용. |
| execution-view | execution-api의 명령 결과·세대와 조회 갱신 계약을 상태 projection에 연결. |
| task-controls | execution-view의 상태 projection, execution-cli의 기존 until 제거 계약, G-175 table-sizing의 표 열 너비 유지 계약. |
| project-controls | task-controls의 조작 모듈과 G-175 sidebar-layout의 최종 프로젝트/검색/운영 줄 배치. |
| execution-activate | 모든 준비 Task와 G-175 goal-review가 통과한 뒤에만 실행 계약 전환 가능 코드를 연결하는 최종 통합 조건. |

execution-schema 후 execution-selection과 project-wake를 병렬로 진행할 수 있고, execution-selection 후 execution-admission과 registration-start가 갈라진다. 실제 파일 점유가 겹치면 엔진이 해당 Task만 기다리게 한다. G-177은 이 Goal의 기능을 만들기 위한 선행 산출물이 아니므로 의존선을 추가하지 않는다. 두 Goal의 UI 연결 단계가 같은 파일을 수정할 때만 touches로 직렬화한다.

G-175의 남은 table-sizing·done-view·sidebar-layout 및 G-177 graph-spacing은 console.js·views.js·console.css·index.html 등의 실제 공통 수정 때문에 동시에 전부 실행할 수 없다. 이를 피하려고 구현을 불필요하게 나누거나 이미 실행 중인 Task의 touches를 축소하지 않는다. 병렬화의 실익은 이 UI 작업과 새 Goal의 저장·엔진 준비를 함께 진행하는 데 있다.

등록은 구현 완료가 아니다. 각 Task의 gate·독립 리뷰·엔진 병합과 마지막 Goal review는 기존과 같다. 등록과 실행은 별개다. 현재 until 경계는 그대로 유지하며, 사용자가 대체 Goal의 실행을 요청하면 다른 Goal이 끼지 않았음을 확인한 뒤 그 goal-review까지 옮긴다. 다른 운영 세션이 바꾼 실행 범위는 덮어쓰지 않는다. 부모 재시작·계약 1 활성화·운영 DB 직접 편집은 하지 않는다.
