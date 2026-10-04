# Igor Theora 문서 안내

이 디렉터리는 Igor Theora의 현재 설계 authority다. 기존 Auto Relay, Igor-sir와 Igor-Thrago의 문서나 구현이 충돌할 경우 이 저장소의 현재 문서가 우선한다.

저장소를 수정하는 모든 Agent와 development session은 먼저 루트 [`AGENTS.md`](../AGENTS.md)를 따른다.

개발 상태와 상위 Issue의 정본 링크는 [진행 안내](handoff/STATUS.md), 실행 순서는 [Task 큐](handoff/TASKS.md), 마감 절차는 [조율 계약](handoff/COORDINATION.md)을 확인한다. GitHub milestone은 생성·배정·동기화하지 않는다.

M5 리뷰 보완의 범위는 [M10](design/M10-PR133-REVIEW-REMEDIATION.md), 원 finding은 [목록](design/m5-review-findings.md), 당시 최종 판정·게시·마감 근거는 [M10-T13 인계](handoff/M10-T13-REVIEW.md)를 따른다. 다음 Task는 실행 큐의 첫 미완료 항목으로 확인한다.

## 읽는 순서

1. [용어와 소유권](glossary-and-ownership.md)
2. [전체 아키텍처](architecture.md)
3. [Code structure and complexity policy](code-structure-policy.md)
4. [Task Graph와 WorkflowRun 실행 모델](graph-execution.md)과 [실행 범위](execution-scopes.md)
5. [Agent와 Studio Runtime](agents-and-runtime.md)
6. [Provider 계정·역할별 모델·rotation](provider-accounts-and-rotation.md)
7. [Agent Run 진행과 예산](agent-run-budget.md)
8. [Context 기록, 구성, 검색과 Paging](context-and-compaction.md)
9. [Bridge와 Goal 작성](bridge-and-goal-authoring.md)
10. [운영 UI 설계](ui-design.md)와 [승인된 v2 목업](mockups/README.md)
11. [Maestro](maestro.md)
12. [자가개선](self-improvement.md)
13. [외부 Plugin](plugins.md)
14. [Bootstrap 로드맵](bootstrap-roadmap.md)

## 계약별 정본과 적용 시점

정의는 해당 owner 문서에서 관리하고 로드맵은 적용 시점을 연결한다. 같은 계약을 이슈·handoff·여러 설계 문서에서 독립적으로 재정의하지 않는다.

| 확인할 계약 | 정본 |
| --- | --- |
| 용어, writer, Room draft와 Flow Artifact의 구분 | [용어와 소유권](glossary-and-ownership.md) |
| Tool 권한과 실제 process 실행 프로필 | [실행 권한 경계](agents-and-runtime.md#실행-권한-경계) |
| 실제 provider/account route, 호출 원본·usage·failover와 정산 | [Studio 호출 경계](agents-and-runtime.md#실제-route와-호출-admission), [Provider 계정 설계](provider-accounts-and-rotation.md) |
| 역할별 model, 전역 multi-account/quota group과 provider별 rotation | [Provider 계정 설계](provider-accounts-and-rotation.md) |
| Admission snapshot, 실행 evidence와 terminal summary | [Run Manifest](agents-and-runtime.md#run-manifest) |
| WorkExecution/Room 요청 출처와 단일 Studio Agent loop | [Agent Run 실행 출처](agents-and-runtime.md#agent-run과-실행-출처) |
| 등록 업무·고정 실행 origin·단일 executor 실행권·required AND와 exact 후보 완료 | [WorkflowRun 실행 모델](graph-execution.md) |
| 문맥별 Session 선택 CAS·원 workspace/context/accounting 참조 | [업무 배정과 Session](work-session.md) |
| 공유 ExecutionID·신규 시도·원 receipt·late settlement·Stop·데이터 보존형 전환 | [단일 실행·복구 계약](execution-recovery-contract.md) |
| 직접 WorkExecution의 native provider composition | [Studio WorkExecution](studio-codex-noderun.md) |
| B7 이후 회사 증원 승인, 선임 포함 depth 3·예산에 따른 폭, 보고선과 독립 업무 | [Agent 증원과 업무 위임 — 후속 확장](agent-staffing-and-delegation.md) |
| B7 이후 C3-Gate: Goal 자체의 방향성·복잡도·계약 검토와 보완·완료 판정 | [Goal Completion Gate — 후속 계획](goal-completion-gate.md) |
| Count-unbounded, Progress Lease와 명시적 예산 | [Agent Run 예산](agent-run-budget.md) |
| 현재 context admission·원본 열람·resume/park | [Context 계약](context-and-compaction.md#현재-context-admission과-resume) |
| 결과·source-linked 후속 업무·required 완료 판정의 원자성 | [업무 결과와 후속 등록](graph-execution.md#b5-expansion과-완료-판정) |
| B5/B6 병렬 Task, 3-way 후보·최종 리뷰·non-force 게시 | [Integration](graph-execution.md#integration), [Task 병렬성](graph-execution.md#task-graph-병렬성) |
| Integration conflict의 common Investigation 복구와 검토된 해결 후보 게시 | [Maestro conflict 복구](maestro.md#integration-conflict-복구) |
| 전체/Goal/Task까지 범위, 선행 완료 때만 Task만, 병렬 admission fence | [Flow 실행 범위](execution-scopes.md) |
| 목록/Task Graph, 클릭 즉시 선택·상세, 대형 Graph·전체화면·설정 | [UI 설계](ui-design.md), [v2 목업](mockups/README.md) |
| 승인된 draft publish와 direct DB seed 금지 | [Bridge 입력 경계](bridge-and-goal-authoring.md#기존-task-직접-입력) |
| 어떤 milestone에서 구현·검증할 것인가 | [Milestone별 선행 계약](bootstrap-roadmap.md#milestone별-선행-계약) |

M2/B1·M3/B2의 현재 Task 경계는 유지한다. B4의 최소 context 안전 경계를 C1/C2 전체 구현과 혼동하지 않으며, B5의 동적 expansion이나 C3의 Room request dispatch를 M3에 앞당기지 않는다. 설계에 계약이 추가됐다는 사실은 그 기능의 구현 완료를 뜻하지 않는다.

Bootstrap은 B4/B5의 전역 multi-account·rotation·Studio 호출 원본, B5/B6의 실제 병렬 구현·개별 3-way 통합과 최소 Maestro conflict 복구를 포함한다. B6 뒤 B6-UI에서 최소 운영 UI·Flow 실행 범위를 연결하고 B7은 이를 사용한 self-hosting으로 확인한다. Full Design Room은 C3, 고급 화면 확장은 C8이며 UI 전체를 self-hosting 이후로 미루지 않는다.

독립 Reviewer는 정식 Review 업무로 유지하며 sub-agent 증원에 의존하지 않는다. 증원·재위임·추가 예산 배분·보고선과 위임 결과 조합은 B7 이후 별도 확장으로 편성한다. 해당 후속 설계를 이유로 B3–B7에 staffing 전용 schema, placeholder API나 acceptance를 추가하지 않는다.

Goal Completion Gate는 B7 이후 C3 다음의 C3-Gate에서 추가한다. Goal 사이의 별도 승인이 아니라 Goal 자체의 완료 조건을 확장하며, 현재 B2/B7 완료 규칙과 기존 Goal 이력은 변경하지 않는다. 새 template 적용·독립 검토·승인된 보완과 UI 구분은 [후속 계획](goal-completion-gate.md)을 따른다.

C4는 일반 incident 재설계, C5는 병렬 실행 정책의 고도화로 이어진다. 작업 큐의 현재 M2/M3 순서와 완료 표시는 이 설계 변경만으로 전진시키지 않는다.

## Structural complexity gate

Repository source의 구조 정책은 [`code-structure-policy.md`](code-structure-policy.md)가 정본이며, `cmd/structurecheck`가 이를 기계적으로 검사한다. Repository root에서 task의 임시 출력 경로에 checker를 build한 뒤 이번 build의 binary를 직접 실행한다.

Discovery는 `.git/**`와 repository root의 managed 실행 evidence 예약 영역 `.relay/**`를 제외한다. 이 영역에는 production source를 두지 않으며, 검사 대상 `.go` alias가 root `.relay/**` 안을 가리키면 discovery failure로 거부한다. `.gitignore` 전체를 적용하지 않으므로 그 밖의 Go source는 이름이나 추적 여부와 관계없이 검사한다.

```text
go build -o <task-tmp>/structurecheck[.exe] ./cmd/structurecheck
<task-tmp>/structurecheck[.exe] -root .
```

`[.exe]`는 Windows에서만 붙는다. Build 실패는 gate 준비 실패이므로 실행을 중단하고, 이전 binary로 fallback하지 않는다. `go run`은 child exit status를 그대로 전달하지 않으므로 자동화와 review evidence에는 사용하지 않는다.

Checker는 stdout에 BOM 없는 UTF-8, LF-terminated canonical JSON document 하나를 출력하고 diagnostic은 stderr에 쓴다. Report의 `policy_digest`는 checker에 포함된 실제 계산·상한·discovery·예외 규칙 source material의 SHA-256이며 (정의는 [정책 material](design/M1-B0-REPOSITORY-STRUCTURE-GATE.md#5-policy-material-digest)), `files`, `findings`, `exceptions`, `errors`는 빈 경우에도 array로 남는다. `summary.complete`는 operational failure 없이 판정을 완료했는지를 나타낸다. Exit status의 의미는 다음과 같다.

| Exit | 의미 |
| ---: | --- |
| `0` | 판정을 완료했고 exception되지 않은 hard violation이 없다. Soft warning이나 valid exception이 적용된 finding은 report에 남을 수 있다. |
| `1` | Parse failure, exception되지 않은 hard metric finding 또는 무효·stale exception 등 source/policy violation이 있다. |
| `2` | Invocation, discovery, manifest read/decode/schema 또는 internal failure로 판정을 완료하지 못했다. Report 출력이 가능한 경우 이미 수집한 finding을 보존한다. |

B1 이후의 production Go source도 이 command의 discovery 대상이며 checker가 repository 자기 source를 포함해 exit `0`이어야 한다. B1은 기존 Go module, `cmd/structurecheck`, `internal/structurecheck/report.go`와 `internal/structurecheck/metrics.go`의 versioned report/metric 계약, 선택적 `structure-exceptions.json` 계약과 exit status를 그대로 소비한다. Product lifecycle을 checker에 추가하거나 product package가 checker의 내부 구현에 의존하게 하지 않는다. 전체 명세와 fixture acceptance는 [M1 / B0 설계](design/M1-B0-REPOSITORY-STRUCTURE-GATE.md)에 있다.

## 구현 추적

- [Roadmap Issue #1](https://github.com/almightie0214/igor-theora/issues/1)
- 최초 구조 gate: [Issue #15](https://github.com/almightie0214/igor-theora/issues/15)
- Bootstrap critical path: Issue #15 뒤 Issues #2–#8과 로드맵의 B6-UI 연결
- Self-hosting 이후 context 확장: Issue #403 → #409 → #9
- 그 밖의 후속 확장: Issues #10–#14

## Milestone 명세

- [M1 / B0 — Repository authority와 structural complexity gate](design/M1-B0-REPOSITORY-STRUCTURE-GATE.md)
- [M2 / B1 — Maestro가 Bridge process를 기동하는 최소 Go skeleton](design/M2-B1-MAESTRO-BRIDGE-PROCESS-SKELETON.md)
- [B1 → B2 구현 인계와 보존할 검증](handoff/M2-B1-TO-B2.md)
- [M3 / B2 — Flow Graph kernel](design/M3-B2-FLOW-GRAPH-KERNEL.md)
- [B3–B7 Task 분해·공통 실행 계약](design/B3-B7-IMPLEMENTATION-PLAN.md)
- [M4 / B3 — Crew registry와 immutable 역할 설정](design/M4-B3-CREW-REGISTRY.md)
- [M5 / B4 — Studio 직접 HTTP runtime과 실행 안전 경계](design/M5-B4-STUDIO-RUNTIME.md)
- [M5 보완안 — 자체 OAuth 계정·공통 호출 계약과 provider별 adapter](design/M5-STUDIO-OAUTH-REMEDIATION.md)
- [M6 / B5 — 병렬 개발 실행과 검토할 integration candidate](design/M6-B5-PARALLEL-DEVELOPER-LOOP.md)
- [M7 / B6 — 검증된 후보 게시와 Maestro conflict 복구](design/M7-B6-INTEGRATION-AND-REPAIR.md)
- [M8 / B6-UI — 최소 운영 UI와 Flow 실행 범위](design/M8-B6-UI-OPERATIONS.md)
- [M9 / B7 — 운영 UI를 사용한 self-hosting cutover](design/M9-B7-SELF-HOSTING-CUTOVER.md)
- B6-UI 상세화 기준: [UI](ui-design.md), [Flow 실행 범위](execution-scopes.md), [계정·rotation](provider-accounts-and-rotation.md)
- C3-Gate 후속 계획: [Goal 완료 검토와 보완 루프](goal-completion-gate.md). B7 이후 적용하며 현재 Task의 완료 조건이 아니다.

구현 순서는 [Task queue](handoff/TASKS.md)로 관리한다. 각 worker와 Reviewer는 주입된 Task가 참조하는 milestone의 **Task별 완료 경계**를 적용한다. Milestone 전체 acceptance를 선행 Task의 완료 조건으로 당겨 적용하지 않는다. B3–B7은 M4–M9의 88개 Task로 분해했으며 B6-UI를 M8로 포함한다. 분해는 구현 완료나 실행 범위 확대 승인을 뜻하지 않는다.

## 문서 규칙

- 설계 문서는 현재 의도를 설명한다. 구현이 달라졌다면 문서를 먼저 또는 같은 변경에서 갱신한다.
- 실행 history, 실험 결과와 일회성 handoff를 normative 설계 문서에 섞지 않는다.
- 새로운 subsystem owner를 추가하기 전에 기존 Flow, Crew, Studio, Maestro, Bridge 또는 Plugin Manager에 귀속할 수 없는지 먼저 확인한다.
- 동일한 lifecycle을 여러 subsystem이 동시에 소유하지 않는다.
- source 구조는 [`code-structure-policy.md`](code-structure-policy.md)의 파일·함수·복잡도 budget과 owner 규칙을 bootstrap부터 따른다.
- managed Agent Run에는 스텝 상한이 없다. 스텝 수는 계량과 진행 관찰에만 사용한다.
- 대체된 Auto Relay, AR, Igor-sir, Igor-Thrago, ActorSession, Attempt와 Task 내부 Node/NodeRun/ExecutionGraph는 명시적 역사 provenance에서만 사용한다. 현재 실행 fallback이나 자동 migration 설명으로 사용하지 않는다.
- 내부 source는 Plugin이라고 부르지 않는다. Plugin은 외부에서 설치되는 확장만 의미한다.
- 계약 변경은 용어 정의, owner 문서와 로드맵의 관련 참조를 같은 변경에서 맞춘다.
- 이슈 요약만으로 정본의 안전 경계를 약화하지 않는다.
- 문서 정리만으로 relay-owned Task 완료 표시나 `CURRENT_STATE.md`를 전진시키지 않는다.
- 목업은 시각·상호작용 reference다. Demo model·계정·quota·상태 조작과 local simulator를 실제 실행 정본이나 검증 evidence로 취급하지 않는다.

## 현재 상태

현재 설계는 Task Graph를 유지하고 기존 WorkflowRun·직접 등록 업무·accepted 결과를 진행 정본으로 사용한다. 문서의 현재 계약은 실행 성공이나 rollout evidence가 아니다. 검증·review·integration 근거와 실제 개발 상태는 연결된 Issue·PR에서 확인한다.
