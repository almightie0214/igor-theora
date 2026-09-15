# AGENTS.md — Igor Theora repository contract

이 파일은 Igor Theora를 수정하는 모든 managed Agent와 direct development session이 먼저 따라야 하는 저장소 공통 계약이다. 역할별 `agent.md`와 Skill은 이 계약을 구체화할 수 있지만 약화하거나 우회할 수 없다.

상세하고 수치적인 구조 정본은 [`docs/code-structure-policy.md`](docs/code-structure-policy.md)이며, 장기 Agent 실행의 예산 정본은 [`docs/agent-run-budget.md`](docs/agent-run-budget.md)다.

## 지시문과 Task 입력

- 이 파일에는 모든 저장소 작업에 항상 적용해야 하고, 빠지면 실제 오류가 생기는 불변식만 둔다. 특정 역할·subsystem·작업 방식의 상세 절차는 해당 `agent.md`, Skill과 `docs/` 정본에서 필요할 때 읽으며 같은 설명을 이 파일에 복제하지 않는다.
- Task 명세는 [공통 Task 명세 골격](docs/bridge-and-goal-authoring.md#공통-task-명세-골격)의 목표·입력과 제약·기대 산출물·완료 조건·검증·범위 밖 항목을 사용한다. 항목을 적용할 수 없으면 억지 내용을 만들지 말고 이유를 적는다.
- 검증, 상태와 결정은 한 정본에 기록하고 다른 표면에는 링크한다. Agent의 계획이나 완료 주장은 owner의 receipt, 실제 source와 실행 evidence를 대신하지 않는다.

## 저장소 방향

- Igor Theora는 기존 Auto Relay, Igor-sir 또는 Igor-Thrago의 compatibility layer가 아니다.
- 현재 설계 authority는 `README.md`와 `docs/`다. 과거 프로젝트의 이름·schema·lifecycle을 새 정본처럼 복사하지 않는다.
- 새 abstraction, owner, manager와 generic framework는 현재 Task의 실제 동작에 필요할 때만 추가한다.
- 구현 전 관련 설계 문서와 현재 source를 확인하고, 설계 의미가 바뀌면 같은 변경에서 문서를 갱신한다.

## 개발 완료 전 단일 계약

- 사용자가 개발 완료와 외부 호환 계약의 필요성을 명시하기 전까지 내부 실행·요청·결과·저장 형식은 **현재 계약 하나**만 유지한다. Agent가 임의로 이 개발 단계의 종료를 선언하지 않는다.
- 내부 계약 변경에 `V1`/`V2`, `vN` 또는 새 계약 revision을 붙여 관리하지 않는다. 현재 구현·설정·fixture·테스트·문서를 함께 수정하고 변경 이력은 Git commit으로 추적한다.
- 구버전 실행 분기, legacy fallback, compatibility shim, dual read/write, 구형 schema 변환, upgrade/downgrade 및 버전 간 migration 코드를 추가하거나 유지하지 않는다. 기존 V1→V2 등을 위한 코드와 호환성 전용 테스트도 현재 계약 기준으로 제거·정리한다. 이름만 바꾸고 같은 분기를 남기는 것도 금지한다.
- 현재 schema의 신규 초기화는 허용하지만, 과거 개발용 데이터에 맞추기 위한 자동 변환·자동 보정은 구현하지 않는다. 계약 변경만을 근거로 기존 자료나 실제 미정산 외부 효과 상태를 삭제·초기화·성공 처리하지 않는다.
- 새 기능의 독립적인 table·index·trigger는 해당 subsystem owner가 기존 DB에도 멱등적으로 생성한다. 새 저장소가 없거나 비어 있다는 이유만으로 서비스 기동을 거부하지 않는다. 이는 현재 schema의 신규 초기화이며 기존 row의 변환·보정, 호환 실행 분기 또는 미정산 상태 초기화를 허용하는 규칙이 아니다.
- Git commit, 실행 ID/epoch, 동시성 CAS와 외부 provider가 제공하는 model/catalog 식별자는 계약 버전 관리와 구분한다. 이런 식별자를 내부 하위 호환 계층을 유지하는 근거로 사용하지 않는다.
- 현행 STATUS·acceptance·완료 판정은 현재 계약과 해당 source의 검증 결과를 기준으로 한다. 대체된 계약의 실패를 현재 실패로 누적하거나 계속 해결해야 할 항목으로 자동 유지하지 않는다. 필요한 과거 근거는 Git 이력 또는 당시 commit에 연결한 별도 자료로 남기며, 현행 문서에 상세 실패 원문을 계속 복제하지 않는다.
- 과거 테스트 실패 기록과 현재 실제로 남아 있는 미정산 호출·자원 상태는 구분한다. 후자는 현재 lifecycle owner가 관리할 상태이며, 구버전 실행 호환성을 유지할 이유는 아니다.

## 소유권 불변

- Flow만 Goal·Task·Graph·Node·Edge·NodeRun lifecycle을 변경한다.
- Crew만 Agent·Role Contract·Skill·Tool Authority 정본을 변경한다.
- Studio만 Room·Agent Lane·Context View·Model Invocation 실행 정본을 변경한다.
- Maestro만 Bridge process lifecycle과 exceptional incident orchestration을 지휘한다.
- Bridge와 Plugin은 위 subsystem의 정본 table을 직접 수정하지 않는다.
- 한 lifecycle에는 authoritative writer를 하나만 둔다. 다른 subsystem은 command, result, receipt 또는 projection으로 연결한다.

## 구조와 복잡도

수기 작성 production Go code의 기본 budget은 다음과 같다.

| 대상 | 권장 상한 | 하드 상한 |
| --- | ---: | ---: |
| 파일 logical lines | 400 | 600 |
| 함수·메서드 logical lines | 60 | 100 |
| 함수 cyclomatic complexity | — | 15 |
| 함수 nesting depth | — | 4 |

- 하드 상한을 넘는 새 코드나 증가분은 merge하지 않는다.
- 권장 상한을 넘으면 책임 단위 분리 또는 구체적인 유지 사유가 필요하다.
- 줄 수를 맞추기 위한 기계적 파일 분할, forwarding wrapper와 의미 없는 helper 추출은 허용하지 않는다.
- 결정, 상태 전이, persistence, 외부 부수효과와 presentation을 한 함수나 한 객체에 몰아넣지 않는다.
- `manager`, `common`, `utils`, `helpers` 같은 이름으로 관련 없는 책임을 모으지 않는다.
- 기존 over-limit 파일이 생긴 뒤에는 기능을 더 누적하지 말고, 해당 변경에서 줄이거나 선행 구조 Task를 만든다.
- generated·vendored code와 순수 fixture/static data만 좁은 예외가 될 수 있다. executable production logic의 예외는 관련 Issue, 이유와 제거 조건을 명시해야 한다.

## 역할별 적용

- Planner는 하드 상한을 넘길 가능성이 있는 작업을 소유권과 visible behavior 기준으로 나눈다.
- Implementer와 Fixer는 변경 뒤 구조 budget을 확인하고 위반을 숨기기 위해 파일만 쪼개지 않는다.

## Code Review Rules

- 현재 Task 명세·수용 조건, 현재 설계 정본과 exact candidate를 검토한다. 이전 candidate의 pass나 대체된 계약의 실패를 재사용하지 않는다.
- 불필요한 계약 revision·호환 분기·migration, 구조 hard 상한 위반, lifecycle owner 중복, god object, cross-subsystem direct write와 무의미한 분할은 blocking finding이다.
- 정확성이나 명시된 요구에 영향을 주는 재현 가능한 문제만 actionable finding으로 보고한다. 취향, 범위 밖 개선과 장래 아이디어는 blocking finding으로 만들지 않는다.
- 실행하지 않은 검사와 확인하지 않은 동작을 검증 근거로 주장하지 않는다. 구현자의 설명은 직접 대조할 입력이며 독립 evidence가 아니다.

## Agent Run 진행과 예산

- 관리형 Agent Run에는 `max_steps` 또는 동등한 실행 횟수 상한을 두지 않는다. 설정·admission·Provider Adapter 어느 층에서도 스텝 수로 실행을 차단하지 않는다.
- Agent Step 수는 기본적으로 telemetry와 무진전 탐지에 사용하며, 횟수가 많다는 이유만으로 진행 중인 작업을 실패시키지 않는다.
- 무한 반복은 작은 step cap이 아니라 기계적인 Progress Lease, checkpoint, token budget과 no-progress detection으로 제어한다.
- Progress Lease는 실제 진전이 관찰되면 Studio가 자동 갱신한다. 매 구간마다 Agent, 사용자, Flow 또는 Maestro의 허가를 받지 않는다.
- 무진전 관찰은 구체적인 자연어 교정 내용을 다음 모델 요청에 전달하는 데 사용한다. 무진전 구간 횟수만으로 Run을 중단하거나 checkpoint 제출을 계속 실행의 허가 조건으로 삼지 않는다. 명시적 자원 예산, 사용자 취소와 미정산 effect 등 독립적인 중단 조건은 유지한다.
- bounded probe도 스텝 상한을 런타임에 추가하는 근거로 사용하지 않는다. 필요한 진단은 명시적인 요청·예산·취소 조건으로 한정한다.
- budget exhaustion은 곧바로 의미적 작업 실패가 아니다. 현재 checkpoint와 remaining work를 가진 resumable 상태로 Flow에 반환할 수 있어야 한다.
- 스텝 수를 이유로 Tool을 제거하거나 미완성 상태에서 final answer를 강제하지 않는다.

## Bootstrap merge 정책

Bootstrap 동안 전체 test suite, CI와 별도 acceptance engine은 mandatory가 아니다. 그러나 구조 정책은 새 코어가 다시 거대한 절차형 코드로 굳는 것을 막는 저장소 계약이므로 예외가 아니다.

```text
independent Reviewer pass
+ structural complexity gate pass
+ reviewed tree identity
+ non-force integration
+ target ref confirmation
= bootstrap merge admission
```

기계적 checker를 만드는 T05 이전 큐 구간인 M1-T01–T04 및 보완 M1-T07에서는 Implementer와 독립 Reviewer가 이 문서와 상세 정책의 동일한 수치 상한·소유권·분리 기준을 직접 검사하고 근거를 남긴다. 이 구간은 검사 방법만 수동이며 구조 기준의 예외가 아니다.

현재 구조 gate의 stable command는 repository root에서 다음과 같다.

```text
go build -o <task-tmp>/structurecheck[.exe] ./cmd/structurecheck
<task-tmp>/structurecheck[.exe] -root .
```

`[.exe]`는 Windows에서만 붙인다. Build가 성공한 경우에만 그 binary를 직접 실행하며 이전 binary로 fallback하지 않는다. Exit `0`은 exception되지 않은 hard violation 없음, `1`은 source/policy violation, `2`는 판정을 완료하지 못한 invocation·operational failure를 뜻한다. Canonical JSON stdout과 diagnostic stderr를 모두 보존한다. 자세한 report와 exception 계약은 [`docs/code-structure-policy.md`](docs/code-structure-policy.md) 및 [문서 안내의 structural gate 절](docs/README.md#structural-complexity-gate)을 따른다.

## 로컬 작업 자료의 위치와 정리

- 직접 개발 세션이 만드는 실행 바이너리, 로컬 설정·DB, 임시 자료, 검증 evidence와 수동 Git worktree는 원본 저장소의 `.theora/` 아래에서 관리한다. 저장소 옆이나 드라이브 루트에 이슈별 폴더를 새로 만들지 않는다. `.relay/`는 Auto Relay의 관리 영역이며 Theora 로컬 관리 경로로 사용하지 않는다. Production source를 로컬 자료 예약 영역에 배치하지 않는다.
- `.theora/` 아래의 `runtime`, `config`, `data`, `worktrees`, `scratch`, `archive`를 용도별로 사용한다. Codex 앱과 AR 실행기가 직접 소유하는 기존 작업 경로는 해당 소유자의 경로 계약을 따른다.
- 완료된 수동 worktree는 main 반영 여부, 미커밋·미추적·ignored 자료와 사용 중인 실행을 확인한 뒤 Git 명령으로 제거한다. 남겨야 하는 자료는 `.theora/archive`에 보존한다. 다른 프로젝트의 작업 공간은 함께 정리하지 않는다.
- 보존 중인 DB·설정·receipt의 원래 경로와 identity는 과거 실행의 근거다. 폴더 정리를 이유로 이를 치환하거나 미정산 상태를 초기화·성공 처리하지 않는다. 보관 위치와 원래 위치의 대응을 남기고, 과거 실행 재개는 해당 lifecycle owner의 검증을 거친다.

## 개발 작업의 상태 기록과 마감

이 절은 저장소 개발 작업의 추적·마감 기록에 적용한다. 제품의 lifecycle 소유권과 README·docs의 설계 authority는 유지한다.

- 작업의 진행·완료 상태는 해당 GitHub Issue에, 코드 변경·리뷰·검증·머지 근거는 해당 PR에 한 번 기록하고 서로 연결한다. 같은 완료 근거를 별도 인계 문서·대응표로 다시 작성하는 것을 기본 절차로 요구하지 않는다.
- 현행 AR 실행에 필요한 `docs/handoff/TASKS.md`의 순서·체크는 기존 소유자가 반영한다. 이는 실행기에 필요한 최소 projection이며, 여러 진행률 문서를 함께 갱신할 의무를 뜻하지 않는다.
- README, STATUS, CURRENT_STATE, 로드맵, 설계 문서, 상위 이슈와 GitHub milestone에 완료 개수·진행률·현재 commit·개별 완료 상태를 수동으로 중복 복제하거나 동기화하지 않는다. 필요한 현황은 정본 링크 또는 자동 파생값으로 제공한다. 자동 집계가 없으면 링크만 사용하고 집계 기능 구현을 일반 Task의 마감 범위에 추가하지 않는다.
- 마일스톤·상위 체크리스트·중복 현황표의 갱신은 개발 완료 조건이 아니다. 기존 문서의 다중 표면 동기화·중복 마감 기록 요구는 이 절로 대체하며, 그 정리를 이유로 검증된 작업의 완료를 보류하지 않는다.
- 완료 상태 기록과 링크 갱신만으로 이미 검증된 구현의 테스트·Pro 리뷰를 반복하지 않는다.
- 이미 검증된 결과의 완료 개수·체크·다음 작업·근거 링크만 반영하는 행정적인 인계·상태 문서 변경에는 별도 독립 Reviewer 또는 Pro 리뷰를 요구하지 않는다. 작성자가 정본과 한 번 대조하면 충분하며, 이 기록을 위해 Bootstrap merge 정책의 independent Reviewer pass를 새로 요구하지 않는다.
- 위 행정 기록 예외는 코드·설계·동작·수용 조건·실행 순서·의존성을 바꾸는 변경에는 적용하지 않는다. 그런 변경의 검증과 기존 merge admission 요건은 유지한다.
- 사용자가 특정 보고서나 집계 갱신을 명시적으로 요청한 작업은 그 요청 범위만 수행한다. 일반 작업의 마감을 저장소 전체 상태 문서 정리로 확대하지 않는다.

## 정식 실행 경로와 검증 예산

- 실행·연결·통합·사용 흐름의 첫 검증은 현재 제품의 정식 파이프라인에 최소 작업을 넣어 수행한다. 정식 경로가 막히면 그 지점과 근거를 먼저 확인하며, 전체 조사·대규모 수정·종합 테스트를 앞세우지 않는다.
- 종합 검증을 위해 정식 기동·실행·역할·승인 경로를 대체하는 별도 runner나 임시 역할 계약을 만들지 않는다. 데이터·작업 저장소 격리와 단위·국소 회귀 fixture는 허용하지만 정식 파이프라인의 실행 성공을 대신하지 않는다.
- 수정 전에 제품 결함·환경 설정 오류·검증 코드 오류를 구분한다. Agent가 만든 검증 구성의 오류를 제품 수정의 근거로 사용하지 않으며, 막힌 지점의 최소 수정과 같은 정식 실행의 재검증을 넘어 승인 범위 밖의 subsystem 수정이나 새 실행 도구 개발로 연쇄 확대하지 않는다.
- 장시간·고비용 개발 작업은 제품 내부 Agent Run 예산과 별도로 작업 전체의 토큰 예산과 중단 조건을 착수 전에 명시한다. 작업 시간 상한은 두지 않는다. 경과시간은 계측하며 연결 timeout·30초 연속 무응답 감시·사용자 취소·lease·승인 만료는 작업 시간 예산과 구분해 유지한다. 토큰 예산 소진 시 기록과 남은 일을 보존해 보고하고, 사용자 승인 없이 예산을 늘리거나 작업을 계속하지 않는다.

## 금지하는 구조

- 하나의 application/runtime manager가 Graph, Agent, Room, provider, Tool, Git과 process lifecycle을 모두 조정하는 구조
- subsystem store나 table을 다른 subsystem package가 직접 update하는 구조
- provider 오류 하나를 Goal·Task 전체의 즉시 terminal로 확산하는 구조
- 모든 대화, Tool call과 로그를 Graph Node로 만드는 구조
- 역할별 계약과 Skill을 무시하고 거대한 공통 prompt를 모든 Agent에게 주입하는 구조
- 내부 service와 adapter를 Plugin이라고 부르는 구조
- 관리형 Agent Run의 스텝 수로 실행을 제한하거나 조기 종료하는 구조

작은 파일 자체가 목표는 아니다. **한 책임이 이해 가능한 크기로 유지되고, 실패와 변경의 영향 범위가 좁게 남는 것**이 목표다.
