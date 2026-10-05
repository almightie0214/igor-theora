# Igor Theora

> **이거 써라.**

Igor Theora는 사용자와 여러 전문 Agent가 함께 목표를 설계하고, 그 결과를 내구성 있는 Graph로 실행하며, 실패 지점에서 이어서 진행하고, 반복되는 경험을 다음 개선 과제로 돌려보내는 **self-improving graph-loop harness**다.

이 저장소는 기존 Auto Relay, Igor-sir, Igor-Thrago를 직접 확장하는 저장소가 아니다. 세 프로젝트에서 검증된 실행·모델·도구·기억·복구 개념을 참고하되, 복잡해진 기존 lifecycle과 호환성을 이어받지 않고 새 구조로 시작한다.

현재 상태는 **self-hosting 실사용 복귀 검증**이다. 현재 우선순위와 전환 조건은 [Roadmap Issue #1](https://github.com/almightie0214/igor-theora/issues/1)을 따른다.

## 제품 구조

```text
OS service manager
└─ Maestro
   └─ Bridge
      ├─ Flow
      ├─ Crew
      ├─ Studio
      └─ Plugin Manager
```

| 구성 | 책임 |
| --- | --- |
| **Maestro** | Bridge process 기동·감시·재시작, stuck/exhausted incident 대응, 예외적인 Graph 재설계 |
| **Bridge** | Chat, Room, brainstorming, grilling, Goal·Task draft, 사용자 승인, UI/API |
| **Flow** | Goal·Task Graph·WorkflowRun, 등록 업무·결과 조건·현재 claim, Agent 선택·배정, retry/resume, integration과 merge 정책 |
| **Crew** | Agent, Role, 역할별 `agent.md`, Skill, Agent별 Tool authority의 등록·조회 |
| **Studio** | Room과 Agent Lane, context 구성, provider/model/account, 직접 HTTP model invocation, Tool·workspace·Git 실행 |
| **Plugin Manager** | marketplace·store·외부 Git repository에서 설치되는 외부 Plugin의 설치·권한·실행 관리 |

초기 구현에서는 Flow, Crew, Studio와 Plugin Manager를 Bridge process 안의 in-process module로 둔다. 책임과 저장소 writer는 분리하되, 처음부터 RPC와 분산 transaction 비용을 만들지는 않는다. Maestro만 Bridge와 운명을 공유하지 않는 별도 process다.

## 핵심 흐름

Task의 한 번의 전체 수행은 기존 WorkflowRun이다. Flow는 수행 전에 등록한 WorkUnit과
exact accepted 결과로 선후 관계·분기·병렬 합류·완료를 판단한다. Task 내부 Node/ExecutionGraph
진행 계층은 없다. Studio Session은 이어갈 문맥의 identity이며 같은 Run·purpose에 여러 문맥을
보존한다. 일반 fix와 같은 후보의 중단 review는 선택된 Session을 이어간다. 새 관점은 코드·
완료 근거·누적 회계를 보존하고 원 대화 자동 복사 없이 문맥별 CAS로 선택한다.
상세 계약은 [WorkflowRun 실행 모델](docs/graph-execution.md)과 [업무 배정과 Session](docs/work-session.md)을 따른다.

```text
Bridge Design Room
→ Brainstorm / Grill / Synthesize
→ Goal + Task Graph publish
→ Flow가 ready 업무 선택
→ Flow가 Crew 명부에서 Agent를 선택하고 claim과 함께 배정
→ Studio가 exact 배정의 context, Skill, Tool, model을 조립해 실행
→ Flow가 실행 종료를 관측한 뒤 업무 결과를 별도로 수락
→ Task별 worktree에서 병렬 구현하고 immutable 결과 생성
→ 준비된 Task부터 최신 integration head와 3-way candidate 준비
→ candidate의 structural gate와 독립 Review
→ 필요하면 Fix 또는 Maestro conflict 복구 뒤 재준비·재검토
→ Flow가 검증된 exact commit을 non-force로 게시
→ target ref 확인 후 다음 ready 업무 자동 시작
```

정상 retry 범위를 소진하거나 Graph 자체가 잘못된 경우에는 Maestro가 incident를 연다. 기계적인 merge로 해결되지 않은 conflict도 Maestro가 복구를 지휘하며, 해결 후보는 독립 review와 structural gate를 거쳐 Flow가 통합한다.

```text
A 반복 실패
→ A를 A′로 supersede

A → B 진행 중 누락된 선행 작업 발견
→ source-linked C와 C 결과를 소비하는 B 후속 업무 등록
```

진행 중인 B는 먼저 작업과 효과를 정산해 명시적으로 차단한다. Maestro Conductor의 완료
설계를 Flow가 원자적으로 적용하고 차단을 해제하면 C가 먼저 실행된다. B의 후속 업무는 원 결과·고정 입력을 보존하고 C의 결과를 추가 입력으로 받아
선택된 Session·workspace·checkpoint·누적 사용량을 이어간다. 각 owner의 완료 기록은
명시적 재실행의 continuation 판정과 effect-free 정산 근거다. 서버 재기동은 새 실행을 자동으로 시작하지 않는다. [제한된 선행 업무 복구](docs/flow-prerequisite-recovery.md)를 따른다.

## 설계 원칙

1. **Flow가 진행 정본을 소유한다.** Task 간 관계는 Task Graph, Task 수행은 WorkflowRun·등록 업무·accepted 결과로 확인한다. 원 실행 관측과 현재 업무 수락을 구분한다.
2. **실패는 가장 작은 경계에 귀속한다.** Model 호출 장애는 먼저 해당 실행의 관측이며, Goal이나 Task 전체를 즉시 폐기하지 않는다.
3. **원본과 기본 모델 문맥을 분리한다.** Room 대화, 실행 event와 Artifact provenance는 append-only 방향으로 보존하되, 매 Model Invocation에는 현재 작업에 필요한 source-linked projection만 넣는다. 이 상시 선별은 high-water에서 기존 활성 이력을 줄이는 compaction과 다르다.
4. **Agent는 직원이다.** Role은 직무 계약과 동일 Skill을 소유하고 Agent는 지속적인 정체성과 Tool authority를 가진다. Crew는 이 프로필을 등록·조회하고 Flow가 업무에 맞는 Agent를 배정한다. Studio는 최초 사용자/host 위임과 프로필 제한을 새 Tool admission과 실제 사용 경계에서 검증하며, 배정이나 프로필이 새 권한을 만들지는 않는다.
5. **Room은 provider-native session이 아니다.** 한 Room에 사용자와 복수 Agent가 참여하며, 각 Agent는 독립된 Lane을 가진다.
6. **Studio는 provider native harness를 사용하지 않는다.** 필요한 provider/model은 직접 HTTP adapter와 capability catalog로 지원한다.
7. **컴팩션은 기계적 Context Paging이다.** high-water에서 오래된 완결 segment를 page-out하고, 원본 위치와 provenance를 남긴다. 기본 문맥 선별이나 retrieval을 compaction으로 취급하지 않는다.
8. **Context retrieval은 상시 품질 계층이다.** context pressure와 무관하게 exact reference, Graph/Artifact lineage, FTS/BM25와 local embedding을 결합해 과거 결정·작업 학습·오류 대응 근거를 찾고 필요한 범위만 주입한다.
9. **자가개선 담당은 제작자가 아니다.** 반복되는 유용한 패턴과 실패·낭비를 관찰하고 Improvement Proposal, Goal·Task draft 또는 GitHub Issue로 올린다.
10. **Plugin은 외부 확장만 뜻한다.** 내부 provider adapter, Git service, SQLite store와 scheduler를 Plugin이라고 부르지 않는다.
11. **복잡도는 bootstrap부터 제한한다.** lifecycle writer를 중복시키지 않고, 파일·함수·분기 상한과 책임 단위 분리를 구조 gate로 강제한다.
12. **Agent 작업을 스텝 수로 제한하지 않는다.** 스텝 수는 telemetry이며, 토큰 예산과 Progress Lease의 기계적인 진전 관찰로 장기 실행을 관리한다.

## 초기 self-hosting 목표

첫 번째 실행 template은 Task별 병렬 구현과 준비된 후보의 순차 통합을 제공한다.

```text
Implement
→ Prepare Integration
├─ clean → Structural Gate → Review
│  ├─ pass → Publish → exact ref 확인 → 다음 Task
│  └─ changes_requested → Fix → Prepare / Gate / Review(next round)
└─ conflict → Maestro 복구 → Prepare / Gate / Review(next round)
```

Bootstrap 단계에서는 별도의 mandatory test/CI/acceptance pipeline을 요구하지 않는다. 다만 저장소 구조 정책은 첫 source부터 적용한다. 독립 Reviewer의 pass, structural complexity gate, reviewed tree identity, non-force integration과 remote confirmation을 통과하면 자동 merge하고 다음 Task를 시작한다. Validation이 필요하면 typed 업무와 required 결과 조건으로 등록하며 별도 실행 계층을 만들지 않는다.

B5부터 독립 Task는 각자 worktree에서 실제로 동시에 실행한다. B6는 target ref별 후보 준비·최종 리뷰·게시를 직렬화한다. 다른 Task의 구현 완료를 일괄 기다리지 않으며, conflict 복구 중에도 effect가 정산된 자원은 해제해 독립 작업을 진행한다. 상세 계약은 [Workflow integration](docs/graph-execution.md#integration)과 [Maestro conflict 복구](docs/maestro.md#integration-conflict-복구)를 따른다.

독립 Reviewer는 bootstrap의 정식 Review 업무로 실행하며 Implementer의 sub-agent가 아니다. Agent가 실행 중 증원·재위임을 요청하고 회사가 예산을 다시 배분하는 기능은 **B7 이후 확장**으로 분리한다. 최초 선임 포함 depth 3, 승인 예산에 따른 인원과 직접 보고 등의 설계는 [Agent 증원과 업무 위임](docs/agent-staffing-and-delegation.md)에 보존하되 첫 self-hosting 완료 조건에는 포함하지 않는다.

실행 시도는 Flow가 발급한 전역 유일 ExecutionID를 Studio와 공유하며 한 ID를 다른 executor가 이어받지 않는다. 재기동 후에는 기존 Start·복구 정책·누적 예산 안에서 새 ID를 사용한다. 원 효과와 사용량의 늦은 정산은 원 identity에 남긴다. [실행 identity와 보존 전환](docs/execution-recovery-contract.md#실행-identity와-데이터-보존형-구조-전환)이 정본이다.

관리형 Implementer, Reviewer와 Fixer는 스텝 수로 실행을 제한하지 않는다. 행동 횟수는 telemetry로만 기록하고, 진전하는 작업은 durable checkpoint와 Progress Lease 자동 갱신으로 이어간다. 토큰 예산 초과는 감독 평가·교정·재배정으로 처리하며, 명시적인 자원 소진은 의미적 실패와 구분해 resumable evidence로 남긴다.

새 코어의 초기 구현은 기존 Auto Relay를 외부 개발 harness로 사용할 수 있다. 새 Igor Theora가 자기 Task를 구현·리뷰·통합하고 다음 Task를 시작할 수 있게 되는 시점에 self-hosting으로 전환한다.

구현 순서와 완료 조건은 [Roadmap Issue #1](https://github.com/almightie0214/igor-theora/issues/1)에서 추적한다. 이 README에는 현재 Task, 완료 개수나 commit을 중복 기록하지 않는다. 과거 bootstrap 실행 근거는 [진행 현황](docs/handoff/STATUS.md)과 연결된 Issue·PR에서 조회한다.

## Windows 로컬 시작

Windows PowerShell 5.1에서 Git과 Go를 `PATH`에 두고, fresh clone 루트에서 다음 명령을 실행한다.

```powershell
powershell.exe -NoProfile -File .\scripts\start-theora.ps1
```

인자가 없으면 Theora checkout을 자체 프로젝트로 사용한다. 다른 현재 Git checkout을 초기화하려면 물리적 절대 경로와 Project identity를 둘 다 지정한다.

```powershell
powershell.exe -NoProfile -File .\scripts\start-theora.ps1 `
  -ProjectRoot 'C:\absolute\project' -Project 'project-identity'
```

첫 실행은 비밀이 없는 `.theora/config/api-config.json`과 별도의 bare target `.theora/data/integration.git`를 만들고, runtime·worktree·scratch·data를 `.theora/` 아래에 둔다. 설정은 한 번만 생성하며 기존 설정을 덮어쓰거나 target 잔여를 자동 채택·재 pin하지 않는다. Role 계약은 target과 별개인 Theora checkout에서 읽고 provider·account·model·effort·tier는 자동 선택하지 않는다. 일반 target의 bootstrap과 Crew 설정은 가능하지만, 후속 개발 실행은 현재 target에 `cmd/structurecheck`가 있어야 한다. 자세한 계약은 [로컬 운영 UI 서버](docs/local-ui-server.md)와 [supervised 개발 runtime](docs/supervised-development-runtime.md)을 따른다.

## 문서

- **[Phase 1 재기초 설계서](docs/core/DESIGN.md)** — `core/**`의 설계 authority. 작업 큐는 [TASKS](docs/core/TASKS.md), 리뷰 절차는 [REVIEW-PROTOCOL](docs/core/REVIEW-PROTOCOL.md).
- [문서 안내](docs/README.md)
- [용어와 소유권](docs/glossary-and-ownership.md)
- [전체 아키텍처](docs/architecture.md)
- [Code structure and complexity policy](docs/code-structure-policy.md)
- [Graph 실행 모델](docs/graph-execution.md)
- [Agent와 Studio Runtime](docs/agents-and-runtime.md)
- [Agent 증원과 업무 위임 — B7 이후 확장](docs/agent-staffing-and-delegation.md)
- [Agent Run 진행과 예산](docs/agent-run-budget.md)
- [Context 기록, 구성, 검색과 Paging](docs/context-and-compaction.md)
- [Bridge와 Goal 작성](docs/bridge-and-goal-authoring.md)
- [Maestro](docs/maestro.md)
- [자가개선](docs/self-improvement.md)
- [외부 Plugin](docs/plugins.md)
- [Bootstrap 로드맵](docs/bootstrap-roadmap.md)

저장소를 수정하는 Agent와 개발 세션은 루트 [`AGENTS.md`](AGENTS.md)를 먼저 따른다.

## 참고 계보

- [Auto Relay](https://github.com/almightie0214/Auto-Relay): queue, wave/member, worktree, review/fix, rotation, salvage와 integration의 행동 참고
- [Igor-sir](https://github.com/almightie0214/igor-sir): 직접 provider protocol, durable conversation ledger, compaction, Tool authority와 RPC 경계 참고
- [Igor-Thrago](https://github.com/almightie0214/igor-thrago): Role routing, 공용 Tool model, UI, Task Graph, worktree와 provenance 참고
- [zvec-grep](https://github.com/zvec-ai/zvec-grep): local-first FTS/BM25/vector hybrid retrieval과 embedding model 배포 방식 참고

이들은 새 제품의 runtime dependency나 호환성 정본이 아니다. Igor Theora의 현재 문서와 구현이 유일한 authority가 된다.
