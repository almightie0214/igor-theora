# M5 — B4 Studio 직접 HTTP runtime과 실행 안전 경계

> 상태: 분해 완료 · 구현 대기. 선행: M4-T08 및 M4/B3 독립 마감.
>
> 실행 기준: [공통 Task 계약](B3-B7-IMPLEMENTATION-PLAN.md). 이 milestone의 22개 Task를 순서대로 수행한다.

## 목표와 완료 경계

Flow NodeRun 요청을 받아 Crew snapshot과 portable Lane을 구성하고 예약된 직접 HTTP·Tool loop를 실행한 뒤 source-linked evidence를 Flow에 반환한다.

최소 하나의 실제 provider adapter를 제공한다. Provider-native harness, 전체 Paging/hybrid search, Room request의 사용자-facing dispatch, 별도 Task scheduler와 staffing은 제외한다. Runtime 연결 전까지 미구현 안전 경계는 fail closed한다.

각 Task는 아래 자신의 완료 조건으로 검증한다. 마지막 Task는 앞선 산출물의 통합 evidence와 다음 milestone handoff를 제공한다. 구현 후 독립 마감 전까지 milestone 전체 완료로 표시하지 않는다.

## 설계 정본

- [agents-and-runtime.md#studio-책임](../agents-and-runtime.md#studio-책임)
- [graph-execution.md#호출-route와-자원-예약](../graph-execution.md#호출-route와-자원-예약)
- [provider-accounts-and-rotation.md](../provider-accounts-and-rotation.md)
- [context-and-compaction.md#b4-최소-context-admission과-resume](../context-and-compaction.md#b4-최소-context-admission과-resume)
- [agent-run-budget.md](../agent-run-budget.md)
- [design/M3-B2-FLOW-GRAPH-KERNEL.md#14-b3b4-handoff](../design/M3-B2-FLOW-GRAPH-KERNEL.md#14-b3b4-handoff)

## Task별 완료 경계

### M5-T01

**Process 실행 프로필의 지원 범위 확정**

- 담당: Studio.
- 선행: M4-T08 및 M4/B3 독립 마감.
- 먼저 읽기: [정본 절](../agents-and-runtime.md#실행-권한-경계)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: 실제 process executor 이전에 Windows/Unix 지원표, 실행 프로필 revision, 강제 수단·잔여 위험·검증 fixture를 문서화한다. Bootstrap trusted-local은 Project의 명시 승인 receipt를 요구한다.
- 완료 조건: 적대적 코드의 write 차단을 보장할 수 없는 프로필을 sandbox로 표시하지 않는다. 미선택/미지원은 거부하고 native 실행과 compile-only 증거를 구분한다. 후속 T11–T13은 이 지원표만 구현한다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M5-T02

**Room와 Agent Lane의 durable journal**

- 담당: Studio.
- 선행: M5-T01.
- 먼저 읽기: [정본 절](../agents-and-runtime.md#room)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: Studio-owned Room/Lane identity, append-only journal, shared/private visibility와 bounded query를 만든다.
- 완료 조건: 한 Room의 여러 Lane이 재시작 뒤 보존되고 private Lane이 다른 Agent 입력에 섞이지 않는다. Provider session ID를 Room identity로 쓰지 않는다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M5-T03

**Agent Run과 manifest admission**

- 담당: Studio.
- 선행: M5-T02.
- 먼저 읽기: [정본 절](../agents-and-runtime.md#run-manifest)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: NodeRun origin의 claim/input/Crew/profile/budget snapshot과 Agent Run identity를 저장한다. 실행 출처를 typed contract로 두되 Room dispatch는 구현하지 않는다.
- 완료 조건: 설정 revision이 이후 바뀌어도 admission은 불변이다. Flow store에 쓰지 않고 실제 invocation/usage는 별도 append-only evidence로 남긴다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M5-T04

**Model catalog와 provider protocol 경계**

- 담당: Studio.
- 선행: M5-T03.
- 먼저 읽기: [정본 절](../agents-and-runtime.md#provider-adapter와-model-catalog)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: 최소 provider 하나의 공식 protocol·지원 model/capability·context 한도·error/continuation 계약을 확인하고 adapter input/output 경계를 고정한다.
- 완료 조건: 공식 문서 revision과 fixture를 남기고 미지원 model/capability를 거부한다. 목업 이름을 지원 catalog로 하드코딩하거나 native CLI로 우회하지 않는다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M5-T05

**전역 account registry와 credential reference**

- 담당: Studio.
- 선행: M5-T04.
- 먼저 읽기: [정본 절](../provider-accounts-and-rotation.md#2-account와-quota-identity)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: Provider account·quota alias/group·운영 한도·활성/auth 상태를 저장한다. Server/OS secret facility에 credential을 write-only로 보관하고 opaque revision만 참조한다.
- 완료 조건: Reopen 후 identity가 유지되고 secret은 query/log/journal/일반 process environment에 없다. 미정산 account는 삭제·group 이동으로 evidence를 잃지 않는다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M5-T06

**실제 호출 resource의 atomic reservation**

- 담당: Flow.
- 선행: M5-T05.
- 먼저 읽기: [정본 절](../graph-execution.md#호출-route와-자원-예약)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: 기존 Flow lease를 확장해 opaque provider/group/account/model 차원을 전부 함께 reserve한다. Origin/Run/invocation/dispatch·epoch/token과 idempotent receipt를 묶는다.
- 완료 조건: 마지막 slot 경쟁에서 하나만 성공한다. Alias와 다른 Project가 공유 한도를 우회하지 못하고 일부 자원을 잡은 채 기다리지 않는다. 아직 HTTP는 전송하지 않는다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M5-T07

**호출 reservation 정산과 quarantine**

- 담당: Flow.
- 선행: M5-T06.
- 먼저 읽기: [정본 절](../provider-accounts-and-rotation.md#5-호출-admission과-정산)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: 예약 해제·중복 정산·미확인 effect quarantine·trusted reconciliation command를 구현한다. NodeRun slot과 호출 slot을 별도로 관리한다.
- 완료 조건: Lease 만료/timeout만으로 slot을 해제하지 않는다. Duplicate release·stale token이 다른 예약을 해제하지 않고 reopen 뒤 미정산 예약이 유지된다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M5-T08

**계정 선택 policy와 selection receipt**

- 담당: Studio.
- 선행: M5-T07.
- 먼저 읽기: [정본 절](../provider-accounts-and-rotation.md#4-provider별-선택-정책)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: Studio-owned provider별 rotation policy의 versioned publish/update/query command를 구현하고 caller 권한·expected revision·idempotent receipt를 검증한다. 연속성 우선·순차 분산·여유 우선·고정 계정의 선택과 versioned cursor/selection receipt를 Flow reservation에 연결한다.
- 완료 조건: 정책 revision의 저장/reopen·동일 command·stale update 거부를 검증한다. 정책 변경은 허용된 새 호출부터 적용하고 기존 Run의 routing 제약·현재 invocation binding을 덮어쓰지 않는다. 동률은 stable identity이며 중복 selection은 cursor를 한 번만 전진시킨다. Reserve 전후 crash는 identity로 재대조하고 고정 계정을 pool로 바꾸지 않는다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M5-T09

**Durable HTTP dispatch와 canonical stream**

- 담당: Studio.
- 선행: M5-T08.
- 먼저 읽기: [정본 절](../agents-and-runtime.md#실제-route와-호출-admission)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: T04 adapter를 실제 HTTP transport에 연결한다. Intent 기록 후 실제 route와 reservation binding/현재 credential 회수를 재검사하고 canonical stream·usage/effect evidence를 보존한다.
- 완료 조건: Reservation 없는 호출·route mismatch·동일 dispatch 중복을 거부한다. 정상 종료 evidence로만 Flow 정산을 요청하며 truncated/malformed stream을 성공으로 위조하지 않는다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M5-T10

**Tool broker와 bounded workspace I/O**

- 담당: Studio.
- 선행: M5-T09.
- 먼저 읽기: [정본 절](../agents-and-runtime.md#실행-권한-경계)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: Crew Effective Tool Set을 매 Tool dispatch에 검사하고 허용된 workspace read/write와 exact source reference 열람을 제공한다.
- 완료 조건: 직접 호출로 숨긴 Tool을 요청해도 거부한다. 경계 이탈·symlink·큰 output을 처리하고 ToolCall/Result identity·receipt를 보존한다. Process 실행은 T13 이후다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M5-T11

**승인 프로필의 process spawn과 identity**

- 담당: Studio.
- 선행: M5-T10.
- 먼저 읽기: [정본 절](../agents-and-runtime.md#실행-권한-경계)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: T01의 지원 프로필에서만 process를 시작하고 exact child·workspace·환경·stdio identity와 dispatch evidence를 보존한다. 외부 입력을 shell 문자열로 재조합하지 않는다.
- 완료 조건: 정상 종료와 spawn 실패에서 receipt/identity가 일치한다. Secret 상속·미지원/미승인 profile을 거부한다. Cancel/descendant 미완성 경로는 실패 폐쇄하고 T13 전에는 production Tool loop에 노출하지 않는다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M5-T12

**Process cancel·timeout·Wait의 단일 정산**

- 담당: Studio.
- 선행: M5-T11.
- 먼저 읽기: [정본 절](../agents-and-runtime.md#실행-권한-경계)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: 앞선 child identity에 cancel·timeout·자연 종료 경합과 단일 Wait, stdout/stderr drain을 연결한다. M2 supervisor와 별도인 Tool process 수명에 한정한다.
- 완료 조건: 종료 신호와 result publication 순서를 바꾼 fixture에서도 한 번 정산한다. Pipe 오류/자연 종료 evidence를 유실하지 않고 미확인 종료를 성공이나 자원 해제로 바꾸지 않는다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M5-T13

**Descendant 정리와 실행 프로필 우회 검증**

- 담당: Studio.
- 선행: M5-T12.
- 먼저 읽기: [정본 절](../agents-and-runtime.md#실행-권한-경계)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: 지원 platform의 process group/descendant 정리를 구현하고 child·workspace·DB/ref·credential 우회 fixture를 T01 보장 수준에 맞춰 검증한다.
- 완료 조건: 남아 있는 descendant가 있으면 effect_unknown으로 반환한다. Native/compile-only 증거를 구분하며 trusted-local은 승인/잔여 위험/제공 제한만 검증한다. 이 결과가 있어야 process Tool을 활성화한다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M5-T14

**Tool effect intent와 중단 후 reconciliation**

- 담당: Studio.
- 선행: M5-T13.
- 먼저 읽기: [정본 절](../design/M3-B2-FLOW-GRAPH-KERNEL.md#14-b3b4-handoff)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: File/process/Git effect의 durable dispatch identity와 receipt를 연결하고 restart의 미정산 effect를 확인한다. Task worktree 할당/후보 준비는 M6다.
- 완료 조건: Dispatch 직전/직후·result 유실에서 blind replay가 없다. Unknown effect는 Flow quarantine으로 반환하고 재전송이 두 번째 Tool 실행을 만들지 않는다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M5-T15

**Serialized context admission**

- 담당: Studio.
- 선행: M5-T14.
- 먼저 읽기: [정본 절](../context-and-compaction.md#b4-최소-context-admission과-resume)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: 정확한 provider envelope에 context 한도·output/reasoning reserve·estimator 여유를 적용한다. 큰 원본을 durable ref/digest와 bounded excerpt로 외부화한다.
- 완료 조건: Oversized Tool 원본을 다시 열 수 있고 Tool causal identity를 유지한다. 보호 대상만으로 초과하거나 provider가 한도 초과를 반환하면 같은 envelope를 재전송하지 않는다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M5-T16

**Portable continuation과 context park/resume**

- 담당: Studio.
- 선행: M5-T15.
- 먼저 읽기: [정본 절](../context-and-compaction.md#b4-최소-context-admission과-resume)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: Checkpoint·고정 계약·미정산 effect·원본 reference로 유효 View를 재구성하거나 context_capacity_exceeded evidence를 반환한다.
- 완료 조건: 새 View/허용 route 등 실질 변경 없는 resume를 거부한다. 다른 principal의 continuation을 재사용하지 않고 effect_unknown을 context 여유로 해제하지 않는다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M5-T17

**NodeRun 기반 단일 Agent Tool loop**

- 담당: Studio.
- 선행: M5-T16.
- 먼저 읽기: [정본 절](../agents-and-runtime.md#agent-run과-실행-출처)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: 준비된 admission/HTTP/Tool/context 경계로 한 Run의 반복 호출과 structured terminal output을 연결한다. Run별 context·workspace·cancel·receipt를 독립시킨다.
- 완료 조건: Model→Tool→Model 결과와 output contract를 검증한다. ToolResult를 중복 적용하지 않고 여러 Run을 전역 mutex로 직렬화하지 않는다. Graph scheduling은 Flow에 남긴다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M5-T18

**Progress checkpoint와 lease 자동 갱신**

- 담당: Studio.
- 선행: M5-T17.
- 먼저 읽기: [정본 절](../agent-run-budget.md#4-progress-lease)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: Step/Invocation/ToolCall telemetry, durable checkpoint와 기계적 진전·무진전 관찰을 연결한다. 유효 진전에서 lease를 자동 갱신한다.
- 완료 조건: 미지정 max_steps로 50회 이상 진전하는 fixture가 계속된다. 동일 행동 반복은 checkpoint/교정/suspend 경로로 가고 단순 whitespace 변경을 진전으로 신뢰하지 않는다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M5-T19

**명시 예산 집행과 resumable terminal evidence**

- 담당: Studio.
- 선행: M5-T18.
- 먼저 읽기: [정본 절](../agent-run-budget.md#8-예산-소진의-의미)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: Token·비용·시간·명시 step cap의 값/출처를 집행하고 budget_exhausted·remaining work·checkpoint·resumability를 summary로 반환한다.
- 완료 조건: 명시 cap과 unset을 구분하고 자동 충전하지 않는다. 소진 시 Tool 제거 후 가짜 완료를 강제하지 않으며 다음 Run은 과거 소비와 미정산 usage를 보존한다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M5-T20

**실패 분류와 허용된 account 전환**

- 담당: Studio.
- 선행: M5-T19.
- 먼저 읽기: [정본 절](../provider-accounts-and-rotation.md#6-실패와-전환)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: 429/cooldown·auth·잘못된 요청·provider-wide failure·응답 유실을 분류한다. Flow가 허용한 retry/resume에서만 새 selection/reservation을 수행한다.
- 완료 조건: 동일 group cooldown·고정 model/account·총예산을 우회하지 않는다. Timeout/응답 유실은 다른 계정의 blind replay가 아니라 reconciliation으로 간다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M5-T21

**Flow dispatch/result와 Bridge wiring**

- 담당: Flow / Bridge composition.
- 선행: M5-T20.
- 먼저 읽기: [정본 절](../design/M3-B2-FLOW-GRAPH-KERNEL.md#14-b3b4-handoff)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: Flow immutable request를 Crew resolve와 Studio executor에 연결하고 normalized result·Artifact reference를 Flow command로 정산한다.
- 완료 조건: Stale epoch/token의 late result가 현재 Run을 바꾸지 않는다. Stop은 admission 중지와 effect 정산을 거치며 개별 provider 장애가 Bridge/Goal terminal로 번지지 않는다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M5-T22

**B4 crash 경계와 runtime 인계**

- 담당: Studio / Flow 검증.
- 선행: M5-T21.
- 먼저 읽기: [정본 절](../bootstrap-roadmap.md#milestone별-선행-계약)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: 기존 fixture를 묶어 HTTP/Tool dispatch 전후, reserve/settle, checkpoint/reopen 및 실제 adapter의 최소 호출을 검증하고 M6용 handoff를 쓴다.
- 완료 조건: 실제 HTTP evidence와 local deterministic fixture를 구분한다. Source/Tool/credential 비노출·replay safety·구조 gate를 확인하며 미수행 platform/실호출은 PASS로 쓰지 않는다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.
