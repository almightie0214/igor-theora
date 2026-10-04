# M5 — B4 Studio 직접 HTTP runtime과 실행 안전 경계

> 이 문서의 epoch/token·same-ID takeover·unknown durable hold 설명은 당시 설계 기록이다. 현재 실행권·물리 점유·보존 전환은 [단일 실행·복구 계약](../execution-recovery-contract.md)을 따른다. 당시 receipt와 검증 기록은 현재 candidate의 통과 근거가 아니다.

> 상태: 2026-09-08 coordinator 마감 · 46/46 완료. 승인된 T39 live와 post-T25 전체 리뷰를 재사용하고 [M10 최종 통합 검토·수정 검증·게시](../handoff/M10-T13-REVIEW.md)를 마쳤다. 기존 승인에 따라 다음 M6-T01부터 진행한다.
>
> 실행 기준: [공통 Task 계약](B3-B7-IMPLEMENTATION-PLAN.md)과 [큐](../handoff/TASKS.md). 기본 22개와 후속 T23–T46, 총 46개 Task의 기존 ID·완료·실행 이력을 유지한다. M4→M10→M5 마감은 완료했으며 과거 M5 구현을 다시 실행하지 않는다.

2026-09-06 추가 방향: M6 진입 전에 [Studio 자체 OAuth 계정·공통 호출 계약과 provider별 adapter 보완안](M5-STUDIO-OAUTH-REMEDIATION.md)을 [T26–T39 실행 계약](M5-STUDIO-OAUTH-TASKS.md)에 따라 구현·검증한다. 사용자 선택으로 초기 실제 활성 provider는 Codex(OpenAI)이며 다른 provider는 후속 활성화다. 기존 T25와 전체 M5 마감을 대체하지 않고 과거 구현·검증 범위를 OAuth 완료로 재해석하지 않는다.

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
- 선행: M4-T09 및 M4/B3 독립 마감.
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
- 산출물: Studio-owned provider별 rotation policy의 versioned publish/update/query command를 구현하고 caller 권한·expected revision·idempotent receipt를 검증한다. 연속성 우선·순차 분산·여유 우선 선택과 versioned cursor/selection receipt를 Flow reservation에 연결한다.
- 완료 조건: 정책 revision의 저장/reopen·동일 command·stale update 거부를 검증한다. 정책 변경은 허용된 새 호출부터 적용하고 기존 Run의 routing 제약·현재 invocation binding을 덮어쓰지 않는다. 동률은 stable identity이며 중복 selection은 cursor를 한 번만 전진시킨다. Reserve 전후 crash는 identity로 재대조하고 동일 호출의 계정 binding을 바꾸지 않는다.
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
- 완료 조건: 미지정 max_steps로 새로운 자료와 반복 자료 모두 50회 이상 실행할 수 있다. 진전이 감지되지 않으면 자연어 교정 내용을 Tool 결과 뒤의 다음 모델 요청에 전달하고 계속하며, 무진전 구간 횟수만으로 중단하지 않는다. 단순 whitespace 변경과 자기 보고를 진전으로 신뢰하지 않는다. 명시적 예산·사용자 취소·미정산 effect 경계는 유지한다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M5-T19

**명시 예산 집행과 resumable terminal evidence**

- 담당: Studio.
- 선행: M5-T18.
- 먼저 읽기: [정본 절](../agent-run-budget.md#8-예산-소진의-의미)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: Token·비용·시간·명시 step cap의 값/출처를 집행하고 budget_exhausted·remaining work·checkpoint·resumability를 summary로 반환한다.
- 완료 조건: 명시 cap과 unset을 구분하고 자동 충전하지 않는다. 소진 시 Tool 제거 후 가짜 완료를 강제하지 않으며 다음 Run은 과거 소비와 미정산 usage를 보존한다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M5-T23

**공통 framing 정책과 OutputDigest 계산의 소유 경계**

- 담당: Studio.
- 선행: M5-T19의 기능 후보 `fe0c8dab037c061c9e6673e2f9c11725551f60d4` 통합·완료.
- 성격: 사용자가 전달한 유지보수 개선 권고의 별도 후속 범위다. T19의 새 기능상 blocker나 전면 재작성으로 취급하지 않는다.
- 먼저 읽기: [예산 정본](../agent-run-budget.md), 실제 `context.go`, `budget.go`, `budget_meter.go`, `budget_settlement.go`, `loop_store.go` 및 output contract/replay fixture.
- 산출물: context/token/cost admission의 input framing 여유 `4096`을 단일한 명시 정책 기준으로 관리한다. 기존 단위와 보수적 계산 의미, 각 경계의 검증은 유지한다. 반환 결과와 저장/replay 결과의 `OutputDigest`가 하나의 canonical 계산 책임을 사용하게 한다.
- 경계: 관련 없는 책임을 common/utils/manager에 모으지 않는다. 단순 forwarding wrapper나 줄 수만 줄이는 분할을 하지 않는다. 호출 전 예상 소비, 호출 후 실제 초과, 미완료 응답의 정확한 누적 소진 판정은 서로 다른 검사로 유지한다.
- 완료 조건: JSON escape를 포함한 context/token/cost admission이 같은 framing 기준을 사용한다. 정상 output, 빈 findings와 필드 부재, output 없는 종료의 반환/저장/reopen replay digest와 canonical bytes가 일치한다. 기존 허가/범위 검사와 unsupported/unknown evidence 거부를 제거하지 않는다.
- 검증·인계: 필요한 기존 focused fixture를 재사용·보강하고 해당 package test/build, fresh 구조 checker build/direct run의 stdout JSON·stderr·exit와 source identity를 남긴다. 변경된 source에 독립 review를 적용한다. 비용·reasoning 계량 범위, provider·역할·history 지원 범위를 확대하지 않는다.

### M5-T24

**예산 관측·최종 결과 판정·저장의 책임 분리**

- 담당: Studio.
- 선행: M5-T23.
- 성격: 사용자의 최종 결과 경계 및 BudgetSummary 갱신 규칙 개선 권고를 처리한다. 기존 fe0 기능/evidence를 덮어쓰지 않는 별도 구조 개선 Task다.
- 먼저 읽기: [예산 정본](../agent-run-budget.md), `budget.go`의 `afterDispatch`/`exhaust`, `budget_settlement.go`의 `finishBudget`, `loop.go` 종료 defer와 현재 budget/meter/settlement/checkpoint fixture.
- 산출물: 실행·정산 관측의 수집, 명시적 우선순위에 따른 최종 outcome/Resumable/checkpoint 판정, 판정된 결과의 저장 경계를 구분한다. 호출 순서나 여러 defer의 후속 mutation에만 최종 의미가 의존하지 않게 한다. 여러 함수를 기계적으로 합치거나 거대 runtime manager를 만들지 않는다.
- 갱신 불변: `CostNanoUSD`는 알려진 subtotal, nullable `CostMicros`는 전체 누적 비용이 알려졌을 때의 파생 표현이다. `KnownReasoningTokens`와 nullable `ReasoningTokens`, dimension별 uncertainty도 같은 known/unknown 구분을 유지한다. 원본 관측·알려진 누적값·파생 표현의 갱신 지점을 제한하며 unknown을 0으로 바꾸지 않는다. 현재 Run 관측과 상속된 작업 checkpoint/origin을 구분한다.
- 경계: 호출 전 예상 소비 admission, 호출 후 actual overage, incomplete `OutputLimit`의 정확한 cumulative exhaustion은 의미가 다른 판정으로 유지한다. 저장 형식·추가 타입은 실제 불변에 필요한 최소치만 도입한다. 이미 통합한 fe0 및 실제 시작 cd0의 지원되는 정상 데이터/replay를 보존하며, 미통합 a830/e5의 잘못된 중간 datastore를 위한 일반 history repair/migration을 추가하지 않는다.
- 완료 조건: deadline과 settlement 실패의 우선순위, unknown effect, 정상 완료의 cap 정확 일치, incomplete OutputLimit 누적 소진, 현재/상속 checkpoint 보존을 검증한다. known → unknown, unknown 이후 새 known 관측, replay/reopen/후속 Run에서 누적 소비·checkpoint 계보 및 원 receipt bytes/digest가 보존된다. 기존 omission/fork/concurrent admission과 미정산 usage fence를 유지한다.
- 검증·인계: 기존 meaningful fixture를 중심으로 red/green과 관련 package 회귀, build 및 fresh 구조 gate를 확인하고 actual stdout/stderr/exit/source hashes를 인계한다. 변경 source의 독립 review를 받는다. 새 scheduler/provider/history repair와 T20–T22의 기능을 선행 구현하지 않는다.

### M5-T20

**실패 분류와 허용된 account 전환**

- 담당: Studio.
- 선행: M5-T24 (T19의 별도 구조 개선 후속 완료).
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

### M5-T25

**Claim에 묶인 작업 목표와 입력 Artifact를 실제 Agent context에 전달**

- 담당: Flow read boundary / Bridge composition / Studio admission·context. 세 책임의 정본 소유권을 유지한다.
- 선행: M5-T22. 독립 마감 후보 `3a102f2c649fe81ea32fb738c40aa8a9a69c4345`의 C-M5-01을 보완한다.
- 먼저 읽기: [Flow B4 handoff](../flow-kernel-boundary.md), [B4 context 계약](../context-and-compaction.md#b4-최소-context-admission과-resume), [보호 대상](../context-and-compaction.md#보호-대상), [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계), 현재 Flow claim·Artifact 저장, Bridge `admit`, Studio `ComposeContext`·`source.read` 및 admission replay 구현.
- 확인된 문제: Flow가 저장한 Goal/Task objective와 선행 Artifact payload가 claim의 metadata만 복사하는 Bridge→Studio 경로에서 빠진다. Context는 `ready`지만 실제 작업 내용이나 이를 읽을 수 있는 exact-open 경로가 없다. 재사용 Role 설명과 opaque ID를 구체적인 작업 입력으로 간주하지 않는다.
- Flow 산출물: exact claimed Project·Goal/Task/Node·graph revision·input binding에 묶인 immutable 실행 자료를 Flow 소유의 scoped read로 제공한다. Input identity/type/digest/provenance와 필요한 정의를 검증하고 bounded content 또는 실제 원본에 도달하는 exact-open 계약을 반환한다. 다른 Project의 Artifact 열거·임의 payload 조회, DB handle 노출, 다른 subsystem의 Flow SQL 접근이나 lifecycle write는 추가하지 않는다.
- Bridge 산출물: 해당 claim에서 읽은 자료와 Crew snapshot을 의도적인 Studio-owned contract로 admission에 묶는다. Latest graph, 호출자/model이 제공한 payload, 다른 Run의 자료로 대체하지 않는다. 필수 자료가 없거나 identity·digest·scope가 맞지 않으면 provider dispatch 전에 거부하거나 park한다.
- Studio 산출물: immutable admission에 묶인 작업 목표와 필요한 input projection을 protected context에 보존하고 실제 serialized provider envelope에 전달한다. 큰 원본은 stable digest와 bounded projection, 해당 Run/Lane/Project 및 Tool Authority로 허용된 exact-open 경로를 제공한다. Metadata-only 상태를 원본 전달 완료로 표시하지 않는다. 보호 자료만으로 context 한도를 넘거나 안전한 원본 접근을 제공할 수 없으면 기존 capacity 경계로 fail closed한다. Unknown effect와 누적 budget fence를 유지한다.
- 호환성: 지원되는 기존 cd0/fe0/current admission·terminal receipt의 원 bytes/digest와 readback/replay를 보존한다. 새 field/reference를 도입해도 과거 metadata-only receipt를 다시 쓰거나 과거 payload 전달의 증거로 승격하지 않는다. 과거 기록의 readback과 새 invocation 권한을 구분하며, 새 실행에 필요한 자료를 exact binding할 수 없으면 fail closed한다. 미통합 중간 후보 datastore를 위한 일반 history repair는 추가하지 않는다.
- 완료 조건: 실제 Flow publish→producer Artifact 정산→consumer claim→Crew resolve→Bridge admission→Studio loop의 local deterministic HTTP fixture에서 Goal/Task objective와 필요한 input 내용이 실제 요청에 도달함을 검사한다. 큰 입력은 bounded exact-open으로 원본/digest를 확인하고, canned final response만으로 입력 전달을 판정하지 않는다. Wrong Project/stale 또는 바뀐 claim·input binding, missing payload, admission 이후 입력 대체, 다른 Run/Lane의 source 접근을 거부한다. Reopen/후속 context에서도 고정 원본과 receipt 불변을 검증한다.
- 검증·인계: 기존 실패 재현의 canary 누락을 확인한 뒤 위 실제 envelope 회귀를 통과시키고, 관련 privacy/context/budget/reservation 회귀 및 새 exact-tree 구조 gate의 stdout/stderr/명시 exit를 보존한다. `studio-runtime-acceptance.md`에 새 source-linked 검증과 M6 소비 경계를 반영한다. T22 원 direct gate는 숫자 exit가 원본 tool result에 없어 확정할 수 없었음을 구분하고, 마감 reviewer의 명시적 fresh gate exit 0과 보완 후 gate를 별도 기록한다. 외부 유료 inference·Unix native·권한으로 skip된 경계를 PASS로 바꾸지 않는다.
- 제외: M6 scheduler·worktree allocator·전체 개발 E2E, Room 사용자 dispatch, native provider harness, 일반 paging/hybrid retrieval, 새 manager/framework/owner와 정책 상한 완화. 구현 크기가 책임별 구조 상한을 넘을 전망이면 실제 경계로 추가 분해를 요청하고 기계적으로 파일만 나누지 않는다.
- 마감: T25 이후 OAuth 보완과 전체 post-T25 리뷰는 완료했다. 현재 남은 범위는 [M10](M10-PR133-REVIEW-REMEDIATION.md)의 finding 수정 delta 국소 검증과 loop-F03 포함 전체 13건 보완의 최종 통합 Pro 리뷰·연결부·완료 조건 확인이다. [현재 조율](../handoff/COORDINATION.md)의 admission 뒤 coordinator가 M5를 마감하며 기존 전체 리뷰·승인된 live를 반복하거나 추가 마감 재승인을 요구하지 않는다.
