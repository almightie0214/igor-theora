# M4 — B3 Crew registry와 immutable 역할 설정

> 상태: T09 보완과 전체 독립 마감 완료(2026-09-06). 선행 M3는 T11 보완을 포함해 마감됐다. [마감 근거와 현재 단계](../handoff/STATUS.md)를 따른다.
>
> 실행 기준: [공통 Task 계약](B3-B7-IMPLEMENTATION-PLAN.md). 최초 8개 Task와 아래 누적 마감 보완 Task를 표시 순서대로 수행한다.

## 목표와 완료 경계

Crew가 역할 계약·Skill·Tool 권한·역할 모델 선호를 revision에 묶어 resolve하고 Studio가 소비할 immutable admission material을 반환한다.

Crew만 설정을 쓴다. Provider 호출·실제 route/usage·Room·process 실행은 M5다. Coordinator, staffing schema, 위임 depth/예산/승인 API는 B7 이후이며 이번에 placeholder를 만들지 않는다.

각 Task는 아래 자신의 완료 조건으로 검증한다. 마지막 Task는 앞선 산출물의 통합 evidence와 다음 milestone handoff를 제공한다. 구현 후 독립 마감 전까지 milestone 전체 완료로 표시하지 않는다.

## 설계 정본

- [agents-and-runtime.md#crew-책임](../agents-and-runtime.md#crew-책임)
- [agents-and-runtime.md#run-manifest](../agents-and-runtime.md#run-manifest)
- [provider-accounts-and-rotation.md#1-소유권과-설정-범위](../provider-accounts-and-rotation.md#1-소유권과-설정-범위)

## Task별 완료 경계

### M4-T01

**Role와 Agent Profile 검증**

- 담당: Crew.
- 선행: M3-T09 및 M3/B2 독립 마감.
- 먼저 읽기: [정본 절](../agents-and-runtime.md#role과-agent)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: Role/Agent/Profile identity, 역할별 output·capability·실행 성향과 순수 검증을 구현한다. Implementer/Reviewer/Fixer 기본 계약을 정의한다.
- 완료 조건: 같은 Role의 여러 Profile을 허용하고 잘못된 reference·중복 identity를 거부한다. 실행 성향을 숨은 step cap으로 변환하지 않는다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M4-T02

**Crew 설정 revision의 저장과 재열람**

- 담당: Crew.
- 선행: M4-T01.
- 먼저 읽기: [정본 절](../agents-and-runtime.md#crew-책임)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: Crew-owned schema와 versioned 설정 publish/query를 만든다. Project 범위, canonical digest와 idempotent command receipt를 보존한다.
- 완료 조건: 실제 file DB reopen·rollback에서 이전 revision을 열람할 수 있다. 같은 command/다른 payload와 미래 schema를 partial write 없이 거부한다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M4-T03

**역할별 agent.md의 bounded loading**

- 담당: Crew.
- 선행: M4-T02.
- 먼저 읽기: [정본 절](../agents-and-runtime.md#역할별-agentmd)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: 허용된 repository 경계의 역할 계약을 UTF-8·크기 제한으로 읽고 exact content/digest와 provenance를 설정 revision에 고정한다.
- 완료 조건: 선택한 Role 계약만 로드한다. 누락·경계 이탈·oversize를 명시적으로 거부하고 원본 파일 변경이 과거 snapshot을 바꾸지 않는다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M4-T04

**Skill reference와 본문 resolve**

- 담당: Crew.
- 선행: M4-T03.
- 먼저 읽기: [정본 절](../agents-and-runtime.md#skill)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: Common/Role/Agent/Project Skill reference의 명시적 적용 순서, metadata와 필요한 bounded body를 resolve한다.
- 완료 조건: 중복·충돌·missing reference를 결정적으로 처리한다. Skill script를 실행하거나 Skill 지시로 Tool Authority를 확대하지 않는다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M4-T05

**Effective Tool Set의 순수 판정**

- 담당: Crew.
- 선행: M4-T04.
- 먼저 읽기: [정본 절](../agents-and-runtime.md#tool-authority)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: Agent 권한, Project/Node scope와 explicit deny를 교집합으로 계산하고 Studio broker용 immutable 허용 목록을 반환한다.
- 완료 조건: Reviewer write Tool, deny된 Tool과 미등록 Tool이 빠짐을 table fixture로 확인한다. Tool 비노출을 OS 격리라고 주장하지 않는다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M4-T06

**Project 역할별 route 선호 설정**

- 담당: Crew.
- 선행: M4-T05.
- 먼저 읽기: [정본 절](../provider-accounts-and-rotation.md#3-역할별-모델-배정)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: 역할의 provider/model/capability, 승인 pool 또는 고정 account reference와 policy revision을 저장한다. 실제 가용성은 저장하지 않는다.
- 완료 조건: 설정 수정은 새 revision이다. 상충하는 pool/고정 제약을 거부하고 기존 admission material은 유지한다. Catalog 접근 검증 연결은 M5·M8에서 소비한다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M4-T07

**Immutable Crew snapshot resolve**

- 담당: Crew.
- 선행: M4-T06.
- 먼저 읽기: [정본 절](../agents-and-runtime.md#admission-snapshot)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: Role/Profile·계약·Skill·Tool·route 선호의 exact revision/digest를 하나의 resolve 결과로 제공한다. 실행 evidence를 섞지 않는다.
- 완료 조건: 동일 입력/revision의 결과 digest가 같고 설정 변경 뒤에도 이전 내용을 재현한다. Foreign Project나 확대된 authority 요청을 거부한다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

### M4-T08

**Crew composition과 B4 인계**

- 담당: Bridge composition / Crew.
- 선행: M4-T07.
- 먼저 읽기: [정본 절](../agents-and-runtime.md#crew-책임)와 [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md#task-실행-경계).
- 산출물: Bridge initialize/shutdown에 Crew public 경계를 연결하고 역할별 resolve 시나리오와 후속 소비 interface를 인계한다.
- 완료 조건: Crew-owned SQL이 밖으로 새지 않고 M2 process/B3 reopen smoke와 구조 gate를 통과한다. M5가 소비할 실제 symbol·snapshot 예시를 handoff에 기록한다.
- 인계: 위 산출물의 실제 public boundary·identity와 focused 검증 결과를 다음 Task에 연결한다. [인계 형식](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계)을 따른다.

## 누적 마감 보완

최초 M4-T01–T08의 고정 범위 `0ae0bbb8d376070ee94208fc057a8ccc4f40f0e2` → `ae89528943dd5927cc6e911966f59a77bd4b516a`에 대한 독립 리뷰에서 공유 Contract/Skill reader의 Unix FIFO 교체 경합 F01을 확인했다. 이는 T03/T04의 regular-file bounded loading 경계 보완이다. 이미 완료된 Task 기록은 보존하며 T09를 M5 앞에서 수행한다. 새 material delta의 독립 검토·구조 gate·reviewed tree identity와 target ref 확인 뒤에 milestone을 승인한다.

### M4-T09

**Contract/Skill reader의 Unix FIFO 교체 경합 방지**

- 담당: Crew의 공유 filesystem reader.
- 선행: M4-T08 및 누적 마감 F01.
- 먼저 읽기: 이 문서의 T03/T04, [공통 실행·구조 계약](B3-B7-IMPLEMENTATION-PLAN.md), [Crew registry의 계약·Skill loading 경계](../crew-registry.md), 실제 `internal/crew/contracts.go`의 `readBoundedText`와 `skills.go`의 caller.
- 확인된 경로: `root.Stat(path)`에서 regular file 확인 → 같은 repository entry가 writer 없는 FIFO로 교체 → blocking `root.Open(path)`이 상대 endpoint를 기다림. 그 뒤의 descriptor `Stat`과 `LimitReader`에는 도달하지 못한다. Root confinement 이탈, FIFO 내용 수락, Tool grant나 실제 Studio 실행 결함으로 확대 해석하지 않는다. Source/OS 계약으로 확인했으며 초기 리뷰 호스트에서는 Unix native 재현을 수행하지 않았다.
- 산출물: 기존 지원 Unix 범위에서 root-confined descriptor를 FIFO peer 대기 없이 얻고 그 descriptor의 regular-file 여부를 authoritative하게 확인하는 최소 open 경계를 만든다. 플랫폼별 flag/helper가 필요하면 해당 OS 책임으로 좁게 분리하고 Windows 동작을 명시적으로 유지한다.
- 보존: `os.Root` 경로 confinement, selected-only loading, descriptor regular-file 재검사, UTF-8·64 KiB 초과 거부, exact bytes/digest/provenance, 모든 오류의 handle cleanup. Stat만 재시도하거나 blocking open을 취소되지 않는 goroutine으로 옮겨 완료를 꾸미지 않는다. 임의 process/wall/Agent step cap이나 generic filesystem manager를 추가하지 않는다.
- 완료 조건: 정상 regular file을 검사한 직후 FIFO로 교체하는 결정적 schedule에서 writer endpoint 없이 prompt typed/error rejection을 확인한다. 정적인 FIFO 거부와 Role 계약/선택 Skill 두 caller를 포함한다. 동기화 seam은 test 전용으로 유지하고 fixture는 test-owned resource와 bounded cleanup을 사용해 멈춘 goroutine/child를 남기지 않는다.
- 회귀: 정상 UTF-8·정확한 size boundary·oversize·invalid UTF-8·누락·경로 이탈·선택되지 않은 Skill 무 I/O, snapshot/receipt 재현과 Windows native loader 동작을 유지한다. 수정하지 않은 registry/Tool/route authority를 다시 설계하지 않는다.
- 검증 evidence: 지원하는 실행 환경에서 Unix FIFO 회귀를 native로 실행하고, 해당 환경이 없으면 테스트 source와 compile-only 결과·미실행 한계를 분리해 기록한다. 전체 Go test/command build와 fresh checker build/direct run의 stdout JSON·stderr·exit 및 검증 source hash를 task tmp에 남긴다. 이전 gate binary로 fallback하지 않는다. 환경 부재를 native 성공으로 기록하거나 사용자의 요청 없이 VM/WSL을 설치하지 않는다.
- 인계: 실제 reader 경계와 플랫폼 한계를 `docs/crew-registry.md`에 반영한다. 조율은 독립 fix-verification 및 M4 전체 완료를 재확인한 뒤 M5를 시작하며 worker는 queue/handoff 완료 표식을 변경하지 않는다.
