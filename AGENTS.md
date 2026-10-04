# AGENTS.md — Igor Theora repository contract

이 파일은 Igor Theora를 수정하는 모든 managed Agent와 direct development session이 먼저 따라야 하는 저장소 공통 계약이다. 역할별 `agent.md`와 Skill은 이 계약을 구체화하며 실행 중 임의로 무시하거나 우회하지 않는다. 맡긴 제품 변경에 필요한 공통 계약 자체의 정식 개정은 아래 공통 판단 원칙에 따라 수행한다.

상세하고 수치적인 구조 정본은 [`docs/code-structure-policy.md`](docs/code-structure-policy.md)이며, 장기 Agent 실행의 예산 정본은 [`docs/agent-run-budget.md`](docs/agent-run-budget.md)다.

## 지시문과 Task 입력

- 이 파일에는 모든 저장소 작업에 공통으로 필요한 판단 원칙과 현재 제품 계약을 둔다. 특정 역할·subsystem·작업 방식의 상세 절차는 해당 `agent.md`, Skill과 `docs/` 정본에서 필요할 때 읽으며 같은 설명을 이 파일에 복제하지 않는다.
- Task 명세는 [공통 Task 명세 골격](docs/bridge-and-goal-authoring.md#공통-task-명세-골격)의 목표·입력과 제약·기대 산출물·완료 조건·검증·범위 밖 항목을 사용한다. 항목을 적용할 수 없으면 억지 내용을 만들지 말고 이유를 적는다.
- Task의 완료 조건과 검증은 해당 lifecycle owner와 실행·검토 단계가 실제로 접근할 수 있는 근거에 맞춘다. 선행 Task 완료·admission·게시 순서처럼 Flow가 보장하는 사실을 Implementer·Reviewer의 산출물 판정 조건에 중복해서 넣지 않고 Goal/Flow 수용에서 확인한다.
- 검증, 상태와 결정은 한 정본에 기록하고 다른 표면에는 링크한다. Agent의 계획이나 완료 주장은 owner의 receipt, 실제 source와 실행 evidence를 대신하지 않는다.

## 저장소 방향

- Igor Theora는 기존 Auto Relay, Igor-sir 또는 Igor-Thrago의 compatibility layer가 아니다.
- 현재 설계 authority는 `README.md`와 `docs/`다. 과거 프로젝트의 이름·schema·lifecycle을 새 정본처럼 복사하지 않는다.
- 새 abstraction, owner, manager와 generic framework는 현재 Task의 실제 동작에 필요할 때만 추가한다.
- 구현 전 관련 설계 문서와 현재 source를 확인하고, 설계 의미가 바뀌면 같은 변경에서 문서를 갱신한다.

## 설계·구현·검토의 공통 판단 원칙

- 사용자 목표와 명시적 요구를 기준으로 변경 후 시스템 전체의 효용·정확성·안전성·복잡도·운영비용을 평가한다. 현행 계약·구조·제한의 보존 자체를 목표로 삼지 않는다. 이 문서와 설계 문서의 제품 규칙도 정식 변경 대상이며, 현행 계약과의 충돌만으로 대안을 제외하지 않는다.
- 현행 제한이 요구 달성을 막거나 우회 경로·복사·중복·특례를 요구하면 유지안과 수정·제거·통합안을 비교한다. 최초 수정량뿐 아니라 제거할 코드·예외, 유지할 경로 수, 후속 기능·검증·복구·운영 비용으로 양쪽의 선택을 정당화한다. 작은 diff나 큰 재설계 자체에 우선권을 주지 않으며, 이득이 작고 유지가 더 적절하면 유지한다.
- 사용자 목표와 이를 달성하는 설계 수단을 구분한다. 정보 열람 허용, 매 요청의 자동 주입, 판단 독립성은 별개로 평가한다. 원문 출처 추적이 반드시 다른 Run의 열람 금지를, 독립 검토가 반드시 구현자 설명의 차단을 요구한다고 가정하지 않는다.
- 채택안·이유·변경 또는 제거할 계약·유지할 성질·실제 미결 사항은 기존 Task·설계·PR의 해당 결정 위치에 간결히 남긴다. 구현 전 구조적 비교와 명시한 가정으로 결정할 수 있으며, 미측정 효과는 예상으로 표시하고 중요한 불확실성만 필요한 검증에 연결한다. 모든 대안의 구현·실험, 형식적인 대안 보고서나 관련 없는 전면 재설계를 의무로 만들지 않는다.
- 채택한 변경은 관련 코드·호출부·Role·문서·검증에 함께 반영하고 불필요해진 경로를 정리한다. 실패한 기존 테스트는 대체된 기대와 새 계약에서도 유지할 요구를 구분한다. 문서 수정만으로 타당성·구현 정확성·실행 성공을 입증했다고 보거나 검사를 통과하려고 기준을 낮추고 검증을 삭제하지 않는다.
- 계약 변경 검토와 현재 실행 권한을 구분한다. 배정 범위 안의 필요한 변경에 불필요한 별도 승인을 만들지 않되 사용자 명시 제약·업무 범위·실제 접근 및 실행 권한을 스스로 확대하지 않는다. 이 원칙만으로 구조 상한·예산·권한·복구 규칙이 변경되지는 않는다. 관련 계약에 영향 없는 오타·지역적 수정은 필요한 수정과 검증으로 끝낸다.

## 개발 완료 전 단일 계약

- 사용자가 개발 완료와 외부 호환 계약의 필요성을 명시하기 전까지 내부 실행·요청·결과·저장 형식은 **현재 계약 하나**만 유지한다. Agent가 임의로 이 개발 단계의 종료를 선언하지 않는다.
- 이는 계약을 변경하지 말라는 뜻이 아니라 채택한 새 계약으로 함께 전환하고 여러 내부 계약을 동시에 유지하지 말라는 뜻이다.
- 내부 계약 변경에 `V1`/`V2`, `vN` 또는 새 계약 revision을 붙여 관리하지 않는다. 현재 구현·설정·fixture·테스트·문서를 함께 수정하고 변경 이력은 Git commit으로 추적한다.
- 구버전 실행 분기, legacy fallback, compatibility shim, dual read/write, 구형 schema 변환, upgrade/downgrade 및 버전 간 migration 코드를 추가하거나 유지하지 않는다. 기존 V1→V2 등을 위한 코드와 호환성 전용 테스트도 현재 계약 기준으로 제거·정리한다. 이름만 바꾸고 같은 분기를 남기는 것도 금지한다.
- 사용자 승인에 따른 한정 예외: 실행 epoch·claim token·same-ID takeover 제거에 필요한 데이터 보존형 DB 구조 전환을 허용한다. 원 Project별 실행 ID와 기존 Studio ID의 연결, receipt 원문 bytes·digest, 미정산 예약과 정확한 FK를 보존한다. 전환은 owner의 원자적 경계에서 수행하며 실패 rollback·재개방·반복 적용을 복사본 또는 fixture로 먼저 검증한다. 범용 migration framework, 구형 실행 분기·이중 schema, 원 기록 보정·삭제·성공화는 허용하지 않는다. 운영 DB 적용은 검증된 통합 후보 보고 뒤 별도 배포 범위에서 수행한다. 상세 계약은 [단일 실행·복구 계약](docs/execution-recovery-contract.md#실행-identity와-데이터-보존형-구조-전환)을 따른다.
- 현재 schema의 신규 초기화는 허용하지만, 과거 개발용 데이터에 맞추기 위한 자동 변환·자동 보정은 구현하지 않는다. 계약 변경만을 근거로 기존 자료나 실제 미정산 외부 효과 상태를 삭제·초기화·성공 처리하지 않는다.
- 새 기능의 독립적인 table·index·trigger는 해당 subsystem owner가 기존 DB에도 멱등적으로 생성한다. 새 저장소가 없거나 비어 있다는 이유만으로 서비스 기동을 거부하지 않는다. 이는 현재 schema의 신규 초기화이며 기존 row의 변환·보정, 호환 실행 분기 또는 미정산 상태 초기화를 허용하는 규칙이 아니다.
- Git commit, 실행 ID/epoch, 동시성 CAS와 외부 provider가 제공하는 model/catalog 식별자는 계약 버전 관리와 구분한다. 이런 식별자를 내부 하위 호환 계층을 유지하는 근거로 사용하지 않는다.
- 현행 STATUS·acceptance·완료 판정은 현재 계약과 해당 source의 검증 결과를 기준으로 한다. 대체된 계약의 실패를 현재 실패로 누적하거나 계속 해결해야 할 항목으로 자동 유지하지 않는다. 필요한 과거 근거는 Git 이력 또는 당시 commit에 연결한 별도 자료로 남기며, 현행 문서에 상세 실패 원문을 계속 복제하지 않는다.
- 과거 테스트 실패 기록과 현재 실제로 남아 있는 미정산 호출·자원 상태는 구분한다. 후자는 현재 lifecycle owner가 관리할 상태이며, 구버전 실행 호환성을 유지할 이유는 아니다.

## 현재 소유권 배치와 변경 기준

다음은 현재 배치다. 책임 재배치도 공통 판단 원칙에 따른 설계 대상이며, 정식 변경에서는 새 owner와 호출·정산 경로를 함께 반영하고 이전 writer를 제거한다. 기존 이름·배치와의 차이 자체를 위반으로 보지 않되, 책임 공백·중복 writer나 다른 owner의 정본을 몰래 쓰는 우회는 허용하지 않는다.

- Flow만 Goal·Task·Task Graph·WorkflowRun·등록 업무의 진행과 결과 수락을 변경한다. 실행 origin은 불변으로 보존하고 현재 claim·의존 조건·필수 결과를 직접 관리한다.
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
- 설계 담당은 사용자 목표와 현재 설계 수단을 구분하고, 필요한 지점의 유지·변경·제거·통합안과 필요하면 기능 미도입을 비교해 채택안·이유·변경 계약·유지할 성질·미결 사항을 남긴다. 현행 허용 목록 때문에 목표를 축소하거나 설계 판단을 구현 담당에게 전부 넘기지 않는다. 별도 Planner Role이 없는 직접 개발·Task 작성에도 적용한다.
- Implementer와 Fixer는 변경 뒤 구조 budget을 확인하고 위반을 숨기기 위해 파일만 쪼개지 않는다.
- Implementer와 Fixer는 채택한 설계를 기존 코드에 맞춘 특례로 바꾸지 않는다. 전제 오류·누락된 영향·더 나은 대안이 실제 source에서 드러나면 근거와 함께 영향받은 결정만 재검토하고 같은 Task/PR에 남긴다. 리뷰 지적은 새 요구와 변경 목적에 대조하고, 옛 계약과 다르다는 이유만으로 의도된 변경을 되돌리지 않는다.

## Code Review Rules

- 현재 Task 명세·수용 조건, 채택한 계약 변경의 타당성과 exact candidate의 구현 정확성을 함께 검토한다. 설계에 적었다는 이유로 자동 통과시키거나 대체되는 옛 계약과 다르다는 이유만으로 반려하지 않는다. 이전 candidate의 pass나 대체된 계약의 실패를 재사용하지 않는다.
- 불필요한 계약 revision·호환 분기·migration, 적용되는 구조 hard 상한 위반, lifecycle 책임 공백·owner 중복, god object, 다른 owner 정본의 직접 수정과 무의미한 분할은 blocking finding이다. 정식 책임 이전과 무단 우회를 구분하며 계약 변경에 필요한 호출부·정산·문서·검증의 누락도 확인한다.
- blocking finding은 충족하지 못한 요구, 구체적인 실패 조건과 영향 또는 변경 후 검증 가능한 문제를 설명한다. 실제 외부 제약·사용자 명시 요구와 대체된 옛 문구를 구분하며, 문구만 바꿔 중복 writer·필수 근거 누락·데이터 손실 같은 결함을 정상화한 변경은 통과시키지 않는다.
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
