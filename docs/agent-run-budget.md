# Agent Run 진행과 예산 정책

> 상태: bootstrap부터 적용하는 runtime authority

이 문서는 Studio의 Agent Run이 NodeRun 또는 승인된 Room 요청을 수행할 때 행동 횟수, 자원 예산, 장기 실행과 무진전 상태를 어떻게 다루는지 정한다. 실행 출처와 manifest 기록 경계는 [Agent와 Studio Runtime](agents-and-runtime.md)이 정본이다.

핵심 원칙은 다음과 같다.

> **관리형 Agent Run은 스텝 수로 실행을 제한하지 않는다.**
>
> 작업은 행동 횟수나 무진전 관찰 구간 횟수가 많다는 이유로 중단하지 않는다. 무진전 관찰은 자연어 교정 내용으로 모델에 전달하고 같은 Run을 계속한다. 명시적인 자원이 소진되거나, 사용자가 취소하거나, 안전하게 계속할 수 없는 경우에는 해당 독립적인 조건에 따라 suspend 또는 종료한다.

## 1. 실행 단위

다음 단위를 혼동하지 않는다.

```text
실행 출처: NodeRun 또는 승인된 Room 요청
└─ Agent Run
   ├─ Model Invocation #1
   │  └─ ToolCall / ToolResult
   ├─ Model Invocation #2
   │  └─ ToolCall / ToolResult
   └─ Model Invocation #3
```

| 용어 | 의미 |
| --- | --- |
| **NodeRun** | Flow가 소유하는 하나의 Node 실행 시도 |
| **Agent Run** | Studio가 한 Agent에게 승인된 작업 요청을 수행시키는 전체 loop. NodeRun 또는 Room 요청 중 하나에 연결된다. |
| **Agent Step** | model output과 그에 따른 Tool 실행·결과 반영으로 이어지는 한 행동 주기 |
| **Model Invocation** | Studio가 provider model에 보내는 실제 HTTP 실행 한 번 |
| **ToolCall** | Model Invocation 중 Agent가 요청한 개별 Tool 실행 |

병렬 또는 async ToolCall 여러 개가 하나의 Agent Step 안에 존재할 수 있다. ToolCall 개수와 Agent Step 개수는 같은 값이 아니다.

## 2. 스텝 수는 실행 상한이 아니다

`MaxSteps` / `max_steps`와 동등한 실행 횟수 상한은 설정·admission·runtime 계약에서 제거한다. Studio, Provider Adapter, CLI와 Agent loop는 스텝 수 때문에 작업을 중단하거나 Tool을 제거하지 않는다.

스텝 수는 진행 표시·계량·무진전 관찰을 위한 telemetry로만 보존한다. 토큰 예산을 초과하면 감독 평가·교정·재배정을 수행하며, 사용자 취소·미정산 effect·별도로 명시한 자원 제약은 각자의 독립 조건으로 처리한다.

bounded probe를 이유로 일반 Run에 스텝 상한을 다시 추가하지 않는다. 진단은 필요한 요청과 자원 예산, 명시적인 취소 조건으로 한정한다.

## 3. Step은 관측값이다

Agent Step 수는 기본적으로 다음 용도로 사용한다.

```text
진행 표시
비용·token·latency 분석
Agent·Role·Skill별 효율 비교
반복 호출과 이상 징후 탐지
Improvement Analyst의 관찰 evidence
```

Step 수가 많다는 사실만으로 Agent Run을 실패시키지 않는다. 복잡한 구현은 repository 탐색, 다수의 Tool 결과, 반복 수정과 diff 재검토가 필요할 수 있다.

작업 완료 여부는 다음으로 판단한다.

```text
Role output contract
실행 요청의 요구 output
Agent의 structured terminal result
NodeRun 출처인 경우 Flow의 downstream admission
```

행동 횟수 자체가 완료 조건을 대신하지 않는다. Room 요청의 응답 완료를 Task/Goal 완료로 해석하지 않는다.

## 4. Progress Lease

반복을 관찰하는 기본 단위는 작은 `max_steps`가 아니라 **Progress Lease**의 관찰 구간이다.

Progress Lease는 Agent Run의 진전 관찰과 checkpoint 기록을 위한 구간이다. 실행 권한과 자원 예산은 기존 admission이 정한다. Studio가 기계적으로 관찰한 진전이 있으면 generation을 자동 갱신하며, 진전을 감지하지 못해도 교정 내용을 전달하고 다음 관찰 구간을 이어간다. Agent, 사용자, Crew, Flow 또는 Maestro의 매회 승인을 받지 않는다.

```text
Agent Run 시작
→ 실행 구간 부여
→ 진행 evidence 관찰
→ checkpoint 기록
→ 진전이 있으면 자동 갱신
→ 진전을 감지하지 못하면 자연어 교정 내용을 다음 요청에 넣고 계속 실행
```

실행 구간은 종료 한도가 아니라 checkpoint와 무진전 판정을 위한 관찰 단위다. 특정 step 숫자를 전역 상수로 고정하지 않고 Role, 실행 요청 성격과 실제 동작에 맞게 정책으로 정한다.

## 5. 기계적인 진전 신호

Studio는 최소한 다음 신호를 조합해 진전을 판정할 수 있다.

```text
새 source/file/range를 읽음
새로운 ToolResult 또는 외부 receipt를 획득함
worktree tree 또는 Artifact가 변경됨
새 오류 원인이나 구체적인 diagnostic을 획득함
구조화된 remaining-work 항목이 감소함
review finding이 처리되거나 상태가 바뀜
새 checkpoint 또는 handoff material을 제출함
이전과 다른 유효한 실행 경로를 시도함
```

단일 신호 하나가 항상 의미 있는 진전을 증명하지는 않는다. 예를 들어 같은 파일을 조금씩 반복해서 읽거나 무의미한 whitespace 변경을 만드는 것은 진전으로 인정하지 않는다.

## 6. 무진전 신호와 자연어 피드백

다음 패턴은 no-progress 후보다.

```text
같은 인자의 ToolCall 반복
같은 오류와 같은 복구 행동 반복
동일 source range를 계속 다시 읽음
worktree, Artifact와 remaining work 변화 없음
같은 계획·질문·설명을 되풀이함
provider failure class와 route가 바뀌지 않은 채 반복됨
```

이 신호는 실제 작업의 무진전을 확정하지 않는다. 무진전 구간이 반복됐다는 이유만으로 Agent Run을 중단하거나 Task 또는 Node를 실패시키지 않는다.

기본 대응 순서는 다음과 같다.

```text
1. Studio가 관찰 구간과 감지하지 못한 진전 신호를 checkpoint에 기록한다.
2. 최신 Tool 결과를 검토하고, 불필요한 반복이면 다른 source·검증·가설을 시도하라는 자연어 교정 내용을 만든다.
3. 실제로 유효한 작업이면 계속할 수 있음을 명시하고, 교정 내용을 Tool 결과 뒤의 user-role 메시지로 다음 모델 요청에 전달한다.
4. 같은 Agent Run에서 기존 Tool 권한과 자원 예산 아래 계속 실행한다. 다음 관찰 구간에도 진전이 감지되지 않으면 다시 안내하며 횟수만으로 중단하지 않는다.
```

Checkpoint는 기계적 실행 기록이며, 모델의 별도 보고를 계속 실행의 허가 조건으로 삼지 않는다. 모델의 자기 보고나 교정 문구 추가만으로 진전 generation을 갱신하지 않는다. 교정 문구는 저장된 checkpoint의 `Guidance`와 다음 요청의 실제 wire로 대조할 수 있다. terminal 응답이나 독립적인 중단 조건으로 다음 요청이 없으면 checkpoint 기록만으로 전달됐다고 판단하지 않는다.

NodeRun의 재시도·Agent 교체가 별도로 필요한 경우에는 Flow가 결정한다. Room 요청은 Studio의 승인된 Room protocol을 따르며, 무진전 관찰만으로 가짜 NodeRun이나 Task failure를 만들지 않는다.

외부 effect가 불명확한 경우에는 새 실행을 시작하지 않고 안전한 reconciliation 또는 사용자 판단을 기다린다.

## 7. 다른 예산과 중단 조건

### 제품 실행 설정

새 프로젝트의 실행 설정에는 숫자형 동시 작업 상한이나 작업 단계의 시간 제한을 두지 않는다. 토큰·비용 한도는 미지정이며 스텝 상한 설정도 없다.
Bridge의 `/api/settings/query`는 두 trusted Crew/Project ceiling과의 교집합을
`Defaults`로 반환한다. 자원 상한의 명시적 0도 그대로 반영한다.
조회는 승인이나 저장을 수행하지 않는다.
사용자가 기본값을 확인하고 저장하면 기존 Flow policy command가 provenance와
immutable receipt를 기록한다. 기존 프로젝트의 저장값은 기본값으로 덮어쓰지 않는다.

UI는 동시 작업 수나 시간 예산 필드를 제공하거나 전송하지 않는다. Flow와 Studio manifest에도 숫자형 작업 상한이나 시간 한도가 없다. 과거 저장 자료의 자동 변환·보정·정산은 수행하지 않는다. 누적 경과시간은 관측 evidence이며 admission, 강제 종료, 복구 가능 여부를 결정하지 않는다.

Codex OAuth model HTTP에는 전체 요청 시간 제한을 두지 않는다. 연결 10초, TLS handshake 10초, 응답 header 15초, stream의 30초 연속 무응답 감시와 사용자 취소는 유지한다. 승인 만료, lease, quota reset 및 정산 I/O의 개별 timeout은 각 owner의 안전·관측 조건이며 시간 예산이 아니다. Private continuation도 숨은 시간 상한을 추가하는 근거가 아니다. 비용과
입력·출력·추론 token 한도는 `InvocationBudgetStop`에서 전송을 차단하므로
지원되는 사용자 제한으로 제공하지 않는다. 권한 또는 저장된 설정에 이 차원의
한도가 있으면 UI는 저장된 설정·에이전트 권한 상한·프로젝트 권한 상한을 각각
검사해 실행 차단 원인과 출처, 관리자에게 변경을 요청할 행동을 표시한다.
관측된 구독 사용량은 AI 계정 화면에서 조회하며 보장된 비용 상한으로 표시하지 않는다.

### 실행 자원의 구분

Count-unbounded는 무제한 자원 사용을 뜻하지 않는다. Agent Run에는 필요에 따라 다음 예산과 제한을 둘 수 있다.

```text
input/output/reasoning token budget
금액 또는 provider quota budget
ToolCall 또는 특정 effect 횟수
연결 timeout·30초 연속 무응답 감시·승인 만료·Progress Lease
provider rate/usage limit
사용자 cancel과 실행 출처의 revoke
```

이들은 각자 다른 의미를 가지므로 하나의 `max_steps` 숫자로 합치지 않는다.

Context window의 수용 한도는 누적 token·비용 budget과 다른 제약이다. 진전 중이어도 요청이 창에 들어가지 않으면 전송하지 않는다. B4부터 [Context admission/resume 계약](context-and-compaction.md#b4-최소-context-admission과-resume)을 적용하며, checkpoint 저장만으로 동일한 oversized 요청이 재개 가능해졌다고 판단하지 않는다. 이 처리를 위해 C1/C2의 전체 검색·주입/Paging을 선행 구현하지 않는다.

## 8. 예산 소진의 의미

Token 또는 비용 예산이 소진됐다는 사실은 곧바로 의미적 작업 실패가 아니다.

가능한 결과는 다음과 같다.

```text
budget_exhausted
reason: token_limit | cost_limit
resumable: true | false
checkpoint: 현재 진행 상태
remaining_work: 남은 작업
```

NodeRun 출처에서는 Flow가 이 evidence를 보고 다음 중 하나를 결정한다.

```text
같은 Agent Lane의 작업 재개
같은 Node의 새 Agent Run
다른 Agent 또는 model route로 재실행
Node를 park
정상 정책 소진 후 Maestro Incident 생성
```

종료된 NodeRun 기록은 다시 running으로 바꾸지 않는다. 후속 NodeRun과 Agent Run의 identity 및 이전 checkpoint 연결은 Flow/Studio 계약을 따른다. Room 요청 출처의 budget exhaustion은 Studio가 요청 상태와 checkpoint로 보존한다. 어느 출처든 소진된 budget은 새 승인 없이 자동 충전하지 않는다.

같은 Start 안에서 Task 완료를 위한 자동 fresh 교체도 이 원칙을 따른다. Studio는 Flow가 봉인한 원 Node의 전체
Run lineage에서 cumulative account를 확인하며 workspace가 바뀌어도 사용량·승인·미정산
meter를 유지한다. 자동 복구의 새 Node·workspace 또는 다른 budget reference만으로 한도를 높이지 않는다.
원 실행에 account나 미계량 호출이 없음을 owner가 확인한 경우에만 빈 account를 만든다.
조회 불가·손상·소진은 원 실행 이력의 owner 근거로 보존한다. 수락된 다음 [명시적 Start](execution-recovery-contract.md#task-current-lifecycle과-명시적-start)는 새 WorkflowRun·Session·AgentRun과 새 예산 계정을 사용하며 이전 usage 자료의 존재를 시작 조건으로 요구하지 않는다. 같은 Start의 정상 loop·retry·Fix는 누적 예산을 유지한다. 같은 명령의 replay나 실행 중 별도 Start는 예산을 새로 만들지 않는다.
새 실행을 허용하기 위해 정산 상태를 보정하지 않는다.

예산 소진 시 Tool을 강제로 제거하고 미완성 상태에서 best-effort final answer만 작성하게 하는 것을 기본 동작으로 사용하지 않는다.

## 9. Role과 실행 제어

Crew Role은 직무 계약·Skill·출력과 필요한 model capability를 정의한다. 사용되지 않던
Tendency enum과 별도 Agent Profile은 없다. Flow의 업무 실행 범위와 Studio의
명시적 budget·Progress Lease가 실제 실행을 제어하며 숨은 step cap을 만들지 않는다.

## 10. 소유권

### Crew

```text
Role별 budget preference
Agent가 허용받을 수 있는 최대 자원 정책
```

### Flow

```text
현재 Node와 NodeRun의 전체 실행 budget
NodeRun의 retry/resume와 Agent 교체 정책
NodeRun budget exhaustion 뒤의 workflow 결정
```

### Studio

```text
Agent Step, Model Invocation, ToolCall, token, 비용과 시간 측정
Progress Lease 발급·기계적 갱신
checkpoint 요청과 no-progress detection
명시된 budget의 집행
Room 요청의 Project/Crew policy 범위 내 budget resolve와 suspend 기록
```

### Maestro

```text
Flow의 정상 budget/retry 정책이 소진된 incident
반복적인 무진전 또는 구조적 Task 결함의 재설계
기계적 merge로 해결되지 않은 integration conflict의 복구 지휘
```

Studio는 Node를 실패시키지 않고 normalized execution evidence를 Flow에 반환한다. Maestro는 일반 Agent Run의 step마다 개입하지 않는다. Room 요청 실행이 Flow의 budget·lifecycle을 별도로 복제하거나 우회하는 경로가 되어서는 안 된다.

Integration conflict는 의미적 판단이 필요한 별도 incident class이며 같은 입력의 retry를 먼저 소진할 필요가 없다. Review round, head-change 재준비와 conflict repair 횟수·자원 정책은 Flow의 명시적 template budget이다. Conductor/Fixer의 Agent Step에는 동일한 count-unbounded·Progress Lease 계약을 적용한다. 병렬 sibling Run의 budget을 한 Run의 오류나 소진 때문에 임의로 종료하거나 충전하지 않는다.

## 11. Run Manifest와 관측 기록

각 Agent Run의 Run Manifest와 실행 journal에는 최소한 다음을 기록한다. NodeRun 출처인 경우 해당 NodeRun reference를 함께 남긴다.

```text
Agent와 Role
execution origin과 scope
resolved budget 값과 출처
Agent Step 수
Model Invocation 수
ToolCall 수
Progress Lease generation
checkpoint references
no-progress observations와 corrective action
사용 token·비용·wall time
terminal 또는 suspend reason
resumability
```

설정은 immutable admission snapshot, 실행 중 관측값은 append-only evidence, 최종 집계는 terminal summary로 나눈다. 이 기록은 숨은 제한과 조기 종료를 탐지하고, 이후 Improvement Analyst가 실제 병목을 분석할 수 있게 한다.

## 12. Bootstrap 요구사항

첫 Studio Agent loop부터 다음을 만족해야 한다.

- 관리형 Implementer, Reviewer와 Fixer는 스텝 수로 실행을 제한하지 않는다.
- Studio와 Provider Adapter에 스텝 상한을 넣지 않는다.
- 명시적인 자원 예산과 출처를 Run Manifest에 기록한다.
- Agent Step 수를 telemetry로 남긴다.
- budget exhaustion을 의미적 `failed`와 구분한다.
- 최소한의 durable progress checkpoint와 resume seam을 둔다.
- no-progress 관찰은 자연어 교정 내용을 다음 모델 요청에 전달하며, 관찰 구간 횟수만으로 작업을 차단하지 않는다.
- Context admission 실패를 budget exhaustion이나 무조건 retry 가능한 provider 장애로 치환하지 않는다.

B4는 NodeRun 기반 loop부터 구현하며 Room 요청의 사용자-facing 실행은 C3 범위다. 위 실행·예산 불변은 출처가 추가되어도 유지한다.

### B4 명시 예산 구현 경계 (M5-T19)

Studio `beginLoop`의 execution admission은 Project/Goal/Task/Node immutable origin에서
accounting identity를 만든다. `studio_budget_accounts`의 head claim과 `studio_loops` intent는
같은 transaction에 기록한다. Lane, account, NodeRun attempt 또는 선택적인 `PreviousRun`을
바꾸거나 생략해도 allowance는 새로 생기지 않는다. 같은 Node의 분기는 한 allowance를
공유하고 실행 중 head가 있으면 실패 폐쇄한다. 독립 Node의 실행은 직렬화하지 않는다.
Manifest 저장 자체는 실행권 획득이 아니며 충돌하는 manifest도 execution admission에서 거절한다.

`PreviousRun`은 현재 head와 일치해야 하는 선택적인 consistency hint다. 정상 후속 Run은
durable 소비와 checkpoint를 자동으로 이어받는다. 한도 변경은 trusted Flow request의 새
`BudgetReference`가 필요하다. 승인 reference는 Project 내에서 한 scope와 한도 snapshot에
고정하며, 과거 승인 재사용은 거절한다. 새 승인의 수치는 **누적 총한도**이며 소비를 0으로
초기화하지 않는다. 이 경계는 기존 Flow의 trusted in-process 승인 계약을 소비하며 사용자
승인을 스스로 발급하지 않는다. Claim 또는 receipt가 미완료이면 재개를 차단한다. 예산 ledger
도입 전 실행 기록이 있는 scope 역시 과거 소비를 0으로 migration하지 않고 거절한다.

현재 budget의 호출 수와 invocation meter lineage는 일치해야 하며 checkpoint는 원본
Run을 명시해야 한다. Agent loop의 후속 Run이 새 step checkpoint 없이 종료되면 기존
checkpoint와 originating Run을 함께 보존한다. 새 작업 step이 기록된 경우에만 둘을 현재
Run의 checkpoint로 교체하며, zero-step terminal과 reopen은 출처를 바꾸지 않는다.
Bridge도 현재 Run의 progress가 step zero이면 originating Run이 있는 budget checkpoint를
Flow의 정산 checkpoint로 전달한다. Flow는 이 값을 보존해 승인된 후속 claim에 연결하며,
originating Run은 원 budget evidence에 유지한다. 현재 Run에 새 progress가 있으면 그것이 우선한다.
Codex production preparation은 현재 budget owner가 계승한 작업 checkpoint와 originating Run을
protected user context로 직렬화하고 RemainingWork도 이어받는다. 새 Run의 초기 progress나
provider-private payload를 이전 작업의 대용물로 사용하지 않는다.
누락된 계량 차원이나 checkpoint 출처를 구형 자료에서 추정하여
복원하지 않는다. 현재 형식에 맞지 않는 lineage는 변환 없이 거부한다. Admission replay는
원본 bytes와 정확히 일치해야 하며 누락 필드를 보정하는 호환 경로가 없다.

실행 이력 조회는 현재 account head의 실시간 누적 예산과 과거 Run의 종료 시점 예산을 구분한다.
후속 Run으로 head가 이동하면 과거 Run은 봉인된 `LoopResult.Budget`을 표시한다.
계정이나 종료 예산 근거가 없거나 identity가 다르면 조회 오류로 남기며 사용량을 0으로 채우거나 이력을 다시 쓰지 않는다.

현재 Codex 실행은 common invocation의 실제 usage만 기록한다. 누락 차원, private context,
비용과 미정산 효과의 불확실성을 로컬 estimate로 채우지 않는다. 입력 여유분은 Studio가 관측 창에서 계산하는 시스템 정책이며 checkpoint 크기나 원격 출력 상한이 아니다. Strict token/cost
보장이 필요한 admission은 현재 adapter가 충족하지 못하면 실행 전 거부한다. 외부 가격
관찰값의 source/snapshot과 내부 실행 계약 버전은 구분한다. Text adapter의 ChatUsage,
4096 framing/output-reserve 및 별도 누적 Chat meter 실행 경로는 제거했다.

## 13. 토큰 기반 진행 점검과 자동 예산 배분

구현·검증 추적: [#233](https://github.com/almightie0214/igor-theora/issues/233).

일반 프로젝트 실행(`LocalAPIConfig.Development`)은 구현·수정·독립 리뷰의 admission에 `AgentBinding.Budget.Allocation`과 `BudgetConductor`를 연결한다. 신뢰된 프로젝트 실행 설정과 Flow 실행 범위 승인 아래 최초 추산·배정 초과 평가·잔여량 자동 배분을 수행하며, 정책 reference는 `project-execution:<project>`로 고정한다. 배정 계정은 Studio가 인증된 업무 출처에서 정하므로 서로 다른 Task/단계의 소비를 합치지 않는다. Prepare·Gate·Publish의 기계적 실행에는 감독 모델을 호출하지 않는다.

새 업무 admission에서만 Flow가 고정된 Crew 명부의 `budget-conductor` Agent·Role을 선택하고 Studio가 그 프로필의 명시적 route와 Tool 없는 snapshot을 봉인한다. 감독 설정이 없으면 워커를 호출하지 않으며, 감독 없이 조용히 실행하지 않는다. 기존 업무의 재개·수정·복구는 이전 admission의 감독 snapshot과 배정 정책을 보존한다. 현재 감독 Agent가 제거되거나 변경돼도 frontier 구성에서 기존 업무를 차단하지 않으며, 새로운 Reviewer 업무에는 새 감독 설정이 필요하다. 정책·감독 snapshot은 immutable admission에, 실제 배정은 Flow의 append-only 원장에 남는다. 별도 host의 개별 binding은 명시적 감독 설정을 사용한다. 소프트 배정량은 현행 strict token/cost admission 제한을 해제하거나 Codex의 원격 상한으로 전송하지 않는다.

### 예산과 점검 단위

모델·옵션 지원 불가가 Studio의 비전송 거절과 정산된 Run 결과로 확정된 경우, 정식 Task 재개는 현재 승인된 Crew 설정의 감독 route를 사용할 수 있다. 기존 감독 route가 계속 지원되면 원 snapshot을 유지한다. 지원되지 않는 경우에만 이전 감독과 동일 Agent·Role·계약·Tool 권한이며 route 외 예산 필드와 Flow 배정 정책이 모두 같은 교정을 허용한다. 새 admission에 교정된 감독 snapshot을 봉인하고, 원 admission·assessment snapshot·배정 원장·누적 사용량·strict 상한·미정산 효과를 변경하지 않는다. 단순 재시작이나 다른 중단 원인은 감독 교체 권한이 아니다.

작업 단계(Project/Goal/Task/Node)의 누적 토큰 사용량을 기준으로 점검한다. 새로운 Invocation, 계정 교체, NodeRun 재시도와 Agent Run 재시작은 누적값을 초기화하지 않는다. 일반 작업에는 경과 시간만을 이유로 한 종료 한도를 두지 않는다.

최초 배정은 실행 시작 시 해당 단계의 목표·완료 조건과 실행 계획을 바탕으로 목표 달성까지 필요한 전체 토큰을 추산한 값이다. checkpoint를 미리 정해 토큰을 분할 배정하지 않으며 checkpoint별 예상 사용량이나 선형 소비 곡선을 만들지 않는다. 모든 작업에 같은 초기량을 지급하거나 일정량씩 반복 충전하지 않는다. 상위 Goal 전체의 잔여 작업을 각 Node에 중복 배정하지 않는다.

각 checkpoint에서 Studio는 정산된 실제 누적 사용량 U와 기배정 누적 총량 B를 비교한다. U <= B이면 사용량·잔여량만 기록하고 그대로 계속한다. 이 예산 정책 때문에 checkpoint마다 목표 분석, 진행 여부 판정, 잔여 필요량 추산 또는 추가 지급을 수행하지 않는다. 비교는 워커 모델에 맡기지 않으며, worker가 자기 사용량을 보고하도록 요구하는 대신 Studio의 provider 계량을 사용한다.

U > B일 때만 예산 초과 평가를 요청한다. 정확히 같은 U == B는 초과로 보지 않는다. 진행 중 원격 호출을 예산 경계만으로 취소하지 않으며 호출 단위 초과분은 실제 누적 사용량에 포함한다. 초과를 확인한 정산 경계에서는 추가 워커 호출을 보류하고, 현재 작업 상태의 평가·교정·예산 재산정을 먼저 수행한다. 이 보류는 사용자 승인 대기나 Task 실패가 아니며, 이미 발생한 효과의 정산을 차단하지 않는다. Context window와 별도로 명시한 엄격한 자원 상한은 독립적으로 집행한다. 기존 Progress Lease의 기계적 관찰·갱신, 사용자 취소와 안전 조건도 별개로 유지한다.

계량 토큰은 provider가 실제 보고한 input + output을 기본으로 제안한다. Codex의 reasoning은 output에, cached input은 input에 포함되므로 중복 합산하지 않는다. 각 차원의 관측 출처·포함 관계와 미보고 여부는 그대로 기록한다. 토큰 수가 미보고이면 0이나 로컬 추정치를 실제 소비로 저장하지 않고 기계적 진행 관찰을 계속한다. 실제 소비 계량과 앞으로 필요한 토큰의 추정치는 별도 필드로 관리한다.

### 예산 초과 시 체크포인트에서 목표까지의 잔여 예산 추산

Studio는 마지막으로 정산된 checkpoint와 그 이후 초과 확인 시점까지의 계량·작업 근거를 고정해 감독용 Conductor 평가에 전달한다. Conductor는 실제 워커와 분리된 감독 판단으로, 완료 내용·미완료 내용·검증 결과를 현재 목표의 완료 조건과 대조한다. 정상 전진인지 반복 오류인지 먼저 판단하고, 반복 오류라면 접근법을 교정한 뒤 수정된 계획을 기준으로 추산한다. 정상 진행과 교정 후 진행 모두 마지막 checkpoint에서 목표까지 남은 작업의 필요량을 재산정한다. 그 사이 이미 완료한 작업을 다시 예산에 넣지 않는다.

남은 조사·구현·검증·수정 작업마다 예상 모델 호출과 입력 문맥·출력 규모를 추산하고 해당 실행 및 유사 작업의 실제 소비로 보정한다. 파일 수나 진행률 하나만으로 선형 환산하지 않는다. 재검증이나 문맥 재구성이 실제로 필요하면 그 근거와 비용을 포함한다. 워커의 계획·설명은 평가 입력일 뿐 예산 초과 판정이나 증액 결정의 정본이 아니다.

미해결 오류와 교정된 계획을 반영한 잔여 필요량에 근거 있는 불확실성 여유를 더한다. 정확한 미래 토큰 수를 계산했다고 표현하지 않으며 추정 범위·가정·신뢰도와 여유의 근거를 남긴다. checkpoint마다 추정을 갱신하지 않으며, 다음 재산정도 갱신된 배정 총량을 초과했을 때 수행한다. 추정 기법과 보정 계수는 구현 전에 실제 사용량 자료로 검증한다.

```text
추가 배정량 = max(0, 누적 실사용량 + 추정 잔여 필요량 + 불확실성 여유 - 기배정 누적 총량)
새 배정 총량 = 기배정 누적 총량 + 추가 배정량
```

예를 들어 배정 총량 100,000에서 실사용 112,000으로 초과했고 잔여 필요량과 여유가 40,000이면 52,000을 추가해 새 총량을 152,000으로 만든다. 이미 소비한 초과분 12,000을 누락하거나 재시작으로 초기화하지 않는다. 목표가 완료됐으면 초과 사용을 기록하고 종료하며 추가 실행 예산을 지급하지 않는다.

점검 identity는 단계의 예산 계정·배정 ledger 위치·정산된 계량 위치를 기준으로 고정한다. 같은 초과 사건의 재처리·재접속에는 중복 지급하지 않되, 새로운 배정 뒤 다시 초과한 사건은 같은 작업 checkpoint를 참조하더라도 별도로 평가한다. 평가 중 실제 작업·계량 상태가 바뀌면 최신 정산 근거와 다시 대조한 뒤 한 번만 반영한다. 누적 실사용량이 미확정이면 초과 여부나 잔여 예산을 확정값으로 취급하지 않는다. 미보고를 0으로 메우거나 비교가 끝난 것처럼 증액하지 않으며 먼저 정산 또는 명시적인 불확실성 정책을 적용한다.

### 모델 재시도 차감 정책

로컬 reader 종료가 확인된 모델 응답을 포기하고 새 시도를 시작할 때, provider의 미보고 사용량은 `InvocationMeters`에서 unknown으로 유지한다. 엄격한 token/cost 제한이 있는 실행에는 자동 포기를 적용하지 않는다. 자동 감독 배정에는 원 호출의 저장된 `EstimatedInputTokens + ReserveTokens`를 호출당 한 번의 `ModelRetryCharges`로 차감한다. 이는 원격 실사용 추정·상한이나 과금 값이 아니라 명시적인 로컬 불확실성 차감 정책이다. 실제 소비 표본과 평균 추정에 섞지 않는다.

감독 비교값에는 호출별 `max(확인된 실제 토큰, 재시도 차감액)`을 반영하며, 실제 사용량이 미확정이면 차감액을 사용한다. 뒤늦은 사용량 확인으로 차감액을 낮춰 예산을 다시 채우지 않는다. 감독 evidence에는 원 호출·차감액·근거를 전달하고 meter digest에도 포함한다. 실패한 시도도 감독 예산을 소비하며 기존 초과 평가·교정·재배정 경로를 그대로 따른다.

workflow 감독 비교도 같은 정책 차감액을 사용하며 공개 input/output의 unknown 표시를 차감액으로 채우지 않는다. Studio는 정상 account 저장 transaction에서 해당 workflow의 현재 account projection을 다시 합산한다. 같은 identity는 현재 native account를 우선하며, 보존 source의 비교값은 exact source·native head에 묶인 인증된 원 summary에서만 계산한다. 합계 갱신은 원 meter·receipt·승인·다른 workflow를 변경하거나 누락된 근거를 복원하지 않는다. 계산 비용에는 현재 account 순회뿐 아니라 보존 source seal 해석, account·evidence 탐색과 summary의 meter 순회도 포함된다. 과거 invocation 저장 이력을 별도로 조회하지 않는다.

### 진행 판단과 후속 행동

1. 예산 초과를 감지한 Studio는 마지막 checkpoint 이후의 코드·산출물 변경, 검증 결과 변화, 새로 확인한 사실, 남은 일, 반복 오류와 시도한 접근을 모은다. Conductor는 이를 바탕으로 상태를 판단한다. 로그 문자열이 달라졌거나 워커가 진전했다고 말하는 것만으로 진전을 인정하지 않는다. 같은 테스트 실패도 새로운 원인 규명으로 이어졌다면 진전일 수 있다.
2. 정상 전진이라면 남은 계획을 유지하고, 반복 오류라면 먼저 구체적인 접근법 변경을 교정 내용으로 정한다. 두 경우 모두 마지막 checkpoint와 최신 완료 근거에서 목표까지의 필요량을 재산정한 뒤 사전에 허용된 자동 배분 정책으로 계산한 추가량을 발행한다. 사용자에게 매번 승인을 요구하지 않는다. 진전 자체를 지급 조건으로 삼거나 고정량을 충전하지 않는다.
3. 교정은 다음 워커 요청에 전달하며 이전 실패·접근 이력을 유지한다. 반복 횟수 하나만으로 실행을 종료하지 않는다. 새 예산을 초과하면 같은 절차를 다시 수행하되 이전 교정이 실제 적용됐는지와 효과를 함께 확인한다.
4. 실제 실행 문맥의 손상·이어가기 불가능 등 복구 근거가 있으면 Conductor의 복구 제안과 Studio의 checkpoint·미정산 effect 근거를 Flow에 반환한다. NodeRun의 재개·새 실행 결정은 Flow가 한다. 새 실행에도 기존 코드·누적 소비·실패 원인·교정 계획을 전달하여 같은 입력으로 맹목 재시작하지 않는다. 완료된 작업이나 파일을 초기화하지 않는다.
5. 같은 교정·복구가 유효하지 않거나 Task 구조·외부 권한 때문에 진행할 수 없으면 Maestro의 예외 조정으로 연결한다. 사용자 취소, 계정 quota, 미정산 호출과 명시적인 총자원 한도는 독립적으로 집행한다.

### 소유권과 기록

Crew는 역할의 예산 성향·허용 범위와 감독 Role 계약을 소유한다. Studio는 계량·checkpoint·실사용량 비교·초과 감지와 감독 요청 실행을 소유한다. Conductor는 워커와 분리된 감독 요청에서 최초 필요량 추산, 초과 시 상태 판단·교정·잔여 필요량 추산을 수행하며 자체 증액 권한이나 lifecycle writer가 아니다. Flow는 작업 단계의 자동 배분 정책·배정 기록·누적 총한도·재시도/재개를 소유한다. 실제 budget ledger 반영은 해당 owner의 command로 연결한다.

일상적인 초과 평가를 매번 Maestro incident로 만들지 않는다. 기존 Maestro Conductor의 예외 계약과 감독 요청의 Role/Executor 연결은 구현 시 분명히 구분하고, 정상 교정·복구로 진행할 수 없는 경우에만 Maestro의 예외 조정으로 연결한다. Studio나 Conductor가 Flow의 NodeRun을 직접 새로 만들거나 terminal 처리하지 않는다. 현재 자동 갱신 가능한 Progress Lease와 자원 한도 증가도 구분한다. 감독 평가 자체의 모델 사용량은 워커 사용량과 별도로 계량하고 감독 정책에 귀속시켜 자기 예산 초과 평가를 재귀적으로 호출하지 않는다.

잔여 작업을 위한 토큰 배정은 사전 승인된 Flow 정책 아래 현재 예산 owner가 발행한다. 배정 총량과 운영자가 명시한 별도 총자원 상한은 구분하며, 잔여 필요량 추정만으로 외부 상한이나 Tool 권한을 늘리지 않는다. 권한 근거가 없다면 자동으로 권한을 만들어내지 않는다. `BudgetSnapshot.Allocation`은 정책 reference·감독 계약 digest·선택적인 누적 자동 배정 상한을 고정한다. `flow_token_allocations`는 배정 위치·평가 입력·판정·추가량·누적 총량·원 NodeRun을 보존하며 admission이나 strict limit을 수정하지 않는다.

각 checkpoint에는 계량 위치·누적 실사용량·배정 총량·비교 결과를 기록한다. 초과 평가에는 별도로 점검 identity, 목표·완료 조건, 마지막 checkpoint와 이후 완료·잔여 작업, 초과분, 진전 근거, 반복 오류·과거 교정, 변경된 접근법, 잔여 필요량의 추정 근거·불확실성, 산출된 추가량·정책 근거와 원본 실행을 남긴다. 워커는 사용량 비교·초과 판정·증액 결정을 맡지 않는다. 이 설계에 별도 진단 화면은 포함하지 않는다.

### 런타임 연결과 정산 경계

- Crew의 `budget-conductor` / `token_assessment`는 Maestro의 `maestro-conductor`와 별도 역할이다. 명시적 역할 route와 contract snapshot을 사용하고, broad grant가 있어도 Tool은 0개다. Bridge는 해당 snapshot을 캡처하고 Studio에 Flow의 `TokenAllocation` / `AllocateTokens` command port만 연결한다.
- Studio는 첫 워커 reservation 전에 최초 추산을 실행한다. 이후 정산된 워커 호출의 input+output만 합산한다. 감독 호출은 `purpose=token_supervision`으로 같은 원본 usage journal에 별도 표시하고 워커 allowance에서 제외한다. 감독은 워커 loop에 진입하지 않으므로 재귀 평가가 없다. 명시된 strict token/cost admission 제한과 계정 quota·권한 검사는 감독 호출에도 적용된다. 시간 예산은 없으며 연결 timeout·30초 연속 무응답 감시·사용자 취소·lease·승인 만료는 별도 조건으로 유지한다.
- `studio_token_checks`는 비교를, `studio_token_assessments`는 고정된 작업·계량 입력과 과거 교정을, `studio_token_requests` / `studio_token_results`는 별도의 감독 요청과 결과를 보존한다. 감독 호출도 기존 selection·HTTP intent·response·effect settlement를 사용한다. selection만 저장되고 HTTP intent가 없는 중단은 같은 frozen assessment와 selection을 이어 사용하며 `not_dispatched`로 관측한다. Flow가 원 Run을 이미 닫은 뒤 owner recovery가 이 상태를 확인하면 원 result를 고치지 않고 누적 account를 승계한 정식 successor를 만든다. 원격 effect가 불명인 intent를 재전송하지 않는다. 감독 응답이나 private continuation은 워커 대화에 들어가지 않는다. Reviewer 단계의 감독 입력은 봉인된 packet의 base64 원문을 다시 직렬화하지 않고 일반 Reviewer와 같은 읽을 수 있는 무손실 보고서 projection을 사용한다. 모든 metric·finding·exception·미지 필드를 유지하며 admission digest와 원본 저장 bytes는 바꾸지 않는다.
- 누적 소비·실사용 표본·재시도 차감액과 현재 작업 지시는 별도 범위다. 감독의 `Results`·`ToolResults`·평가 `History` 및 워커와 감독에 주입하는 배정 `Plan`·`Correction`·`Recovery`는 현재 admission과 같은 Session·ContextKey의 명시적인 `ContextSourceRun` 계보에만 한정한다. 원 Task 입력에서 시작하는 fresh admission은 이전 실행을 회계로만 승계하며, 이후 같은 Run과 그 정상 continuation에서 생성한 진행·교정은 유지한다. 새 평가가 교정을 생략하면 현재 범위의 평가 이력에 있는 마지막 교정만 승계한다. 회계 원본·평가 기록·Flow 배정 receipt·저장된 요청 replay bytes는 수정하지 않는다. 모델 projection에서는 범위 밖 배정의 `Decision`과 `SourceRun`·`Event`·`Submission` 참조도 제외하고 누적 `Position`·`Total`·`Policy`만 유지한다. 감독 계약은 누적 소비·표본·재시도 차감액·배정 위치가 현재 진전이나 checkpoint continuation의 증거가 아님을 명시한다. 현재 범위의 진행 근거가 없으면 이미 admission된 WorkUnit의 Task·채택 artifact에서 잔여 작업을 추산하며, 제외된 옛 문맥의 부재를 손상으로 판단하지 않는다. 이후 같은 Run과 정상 continuation의 실제 진행·교정 및 현재 문맥 손상의 실제 근거는 계속 판단에 반영한다.
- `token_assessment`의 Request는 frozen assessment의 최상위 ID와 일치해야 한다. 불일치는 수락하지 않고 교정 문맥에 정확한 기대 ID와 History/호출 ID를 사용하지 말라는 안내를 전달한다. 원 응답 bytes는 보존하며 모델의 잘못된 Request를 현재 ID로 덮어쓰지 않는다.
- Studio는 새 DB와 기존 DB 모두에서 토큰 감독 table과 불변성 trigger를 같은 transaction 안에서 멱등적으로 생성한다. 감독 기록이 없는 상태는 정상이며 기존 실행·소비·계정·미정산 효과를 수정하거나 과거 평가를 만들어 채우지 않는다. 기존 table의 필수 구조가 잘못된 경우에는 자동 변환하지 않고 오류를 반환하며 해당 초기화 transaction을 rollback한다.
- 감독의 잔여 작업별 예상 호출 수와 input/output 크기를 사용한다. 인용한 비교 가능한 실제 invocation들의 차원별 평균을 호출당 추정의 하한으로 적용하고, 모델 추정과 큰 쪽을 선택한다. 없는 sample ID·중복 sample·완료 작업과 같은 ID의 잔여 작업·산술 overflow는 거절한다. 고정 보정 계수나 모든 작업에 같은 토큰량은 없다. 비교 가능한 sample이 없으면 계획 기반 추정과 명시한 가정·불확실성만 기록한다. 테스트 fixture의 계량으로 산식과 포함 관계를 검증하며 미래 소비의 정확도를 보장하지 않는다.
- 평가 중에는 기존 effect 정산을 계속한다. 지급 직전에 Studio writer fence 아래 작업·계량 digest를 다시 읽고, read transaction을 닫은 다음 Flow가 살아 있는 claim과 원장 위치를 확인해 기록한다. 변경된 입력은 새 사건으로 재평가한다. 같은 사건의 결과 유실에는 기존 배정을 재사용한다. 사용량 미보고·overflow는 원 meter와 accounting lineage에 보존하고, 미정산 effect와 별도로 판단한다. 실제 미정산 effect만 effect 정산 대기로 남는다.
- Role submission은 완료 판단의 입력이며 그 자체로 감독 판단을 덮지 않는다. 초과 평가가 `complete`이면 추가 실행 토큰 없이 제출을 반환한다. `advancing` / `repeated_error`이면 남은 작업을 재배정하고, Flow receipt에 묶인 `studio_token_continuations`를 보존한 뒤 같은 Run의 다음 워커 요청에 계획·교정을 전달한다. 이 receipt가 없는 임의의 완료 응답은 재개할 수 없다. `recovery_required`이면 제출을 성공으로 반환하지 않고 checkpoint·복구 설명·교정을 Flow에 전달한다. 감독의 완료 판단만 있고 Role submission은 없으면 Flow에 검증 필요 상태로 반환하며 산출물을 만들어내지 않는다. Flow는 자신의 배정 원장으로 복구 제안을 검증한 뒤 기존 retry budget과 effect 정책 안에서 새 NodeRun을 결정한다. 검증된 감독 복구는 원 작업 상태의 continuation이며 source 실행을 side-effect-free로 다시 분류하지 않는다. Flow 내부에서만 발급한 continuation 판단은 일반 replay 허가와 구분한다. strict limit을 충전하거나 실패 이력을 지우지 않으며 정상 복구 정책 소진만 기존 예외 경로에 연결한다.
- 재시작 시 현재 저장 계약을 검증한다. 일반적인 과거 개발 DB의 자동 migration·사용량 0 보정·미정산 자료 삭제는 하지 않는다. 실행 identity 전환에 한정된 사용자 승인 예외는 [보존 전환 계약](execution-recovery-contract.md#실행-identity와-데이터-보존형-구조-전환)을 따르며 누적 사용량과 원 예약을 보존한다.
- 감독 종료 결과를 저장할 때 평가 식별자를 계량 정산과 함께 보존한다. Flow는 이 식별자로 자신의 원장에 기록된 복구 결정을 검증한다. 다음 Run의 현재 종료 식별자는 비우되 이전 결과·checkpoint·교정 이력·누적 소비는 보존하여 과거 평가가 새 Run의 별도 자원 중단을 승인한 것처럼 재사용되지 않게 한다.

### 감독 응답의 형식 교정과 호출 재시도

감독 요청은 `Assessment`의 정확한 필드 타입과 JSON 예시를 명시한다. `Evidence`와
`Completed`는 문자열 배열이며 `Plan`, `Assumptions`, `Correction`, `Recovery` 등 설명 필드는
문자열이다. 모델의 배열·객체를 임의의 문자열이나 숫자로 변환하거나 원 응답을 덮어쓰지 않는다.

이미 수신·종료·정산된 감독 응답이 strict JSON/필드 검증에 실패하면 Studio가 같은 Run과
frozen assessment에 새 형식 교정 invocation을 연결한다. `studio_token_corrections`는 원 평가,
직전 invocation, 결정적인 다음 invocation identity와 형식 피드백을 append-only로 보존한다.
`studio_token_invocations`는 최초 호출과 후속 호출을 동일한 고정 Crew/request에 연결하는 조회다.
독립 table·view·trigger는 기존 DB에도 owner가 멱등 초기화하며 과거 row는 변환하지 않는다.

원 응답과 사용량은 그대로 남고, 응답이 불명인 HTTP intent만으로는 형식 교정이나 재전송을 허용하지 않는다.
다만 로컬 reader 종료와 원 executor 권한 종료가 확인된 미완료 감독 호출에는 일반 모델 호출과
같은 checkpoint retry disposition을 적용한다. 원 intent·응답·unknown 사용량과 원격 effect의
정산 근거는 보존하고 새 invocation을 같은 frozen assessment에 연결한다. 스트림 해석 실패도
이 경로로 재시도하며, 중간 저장 실패 뒤 재개할 때도 기존 HTTP intent를 다시 전송하지 않는다.
새 시도 연결은 owner가 원 evidence에 결합된 retry disposition을 확인한 뒤 기록한다.
엄격한 token/cost 상한, quota·자원 admission과 사용자 취소는 기존 경계를 유지한다. 미완결 Tool은
원 effect와 처리 disposition을 구분하여 관측하며 충돌 자원만 보호한다. 과거 model recovery wait는
현재 정책·capability·evidence로 재평가하고 이미 수락한 retry를 재과금하지 않는다. 구체적인
소비·재관측 규칙은 [공통 실행 재개](execution-resume.md)를 따른다.
감독 재시도 차감액은 원장에 보존하되 `token_supervision` 사용량과 마찬가지로 워커의 소비·표본·
work/meter digest에서 제외하여 감독 자체의 재시도가 평가 입력을 낡게 만들지 않도록 한다.
교정 요청 생성·응답·평가 저장 사이에 중단돼도 저장된 시도를 이어 사용하며, 원 호출을 다시
전송하지 않는다. 교정의 모든 호출은 `token_supervision`으로 계량하고 워커 사용량·private
continuation·대화에서 제외한다. 새 호출마다 기존 자원·quota·취소 경계를 검사하며 시도 횟수
상한을 만들지 않는다. 유효한 최종 평가만 원 assessment identity에 한 번 기록하고 Flow의
작업·계량 재검사와 배정 원장을 거치므로 형식 교정이나 재접속은 중복 토큰 지급 권한이 아니다.
필드 형태가 유효한 평가의 의미·산식 오류는 이 형식 교정과 구분해 기존 검증으로 거절한다.
