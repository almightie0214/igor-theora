# Agent Run 진행과 예산 정책

> 상태: bootstrap부터 적용하는 runtime authority

이 문서는 Studio의 Agent Run이 NodeRun 또는 승인된 Room 요청을 수행할 때 행동 횟수, 자원 예산, 장기 실행과 무진전 상태를 어떻게 다루는지 정한다. 실행 출처와 manifest 기록 경계는 [Agent와 Studio Runtime](agents-and-runtime.md)이 정본이다.

핵심 원칙은 다음과 같다.

> **관리형 Agent Run에는 작은 전역 기본 step cap을 두지 않는다.**
>
> 작업은 행동 횟수가 많다는 이유로 중단하지 않는다. 명시적인 자원이 소진되거나, 기계적으로 관찰 가능한 진전이 장기간 없거나, 안전하게 계속할 수 없는 경우에만 suspend 또는 종료한다.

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

## 2. 기본 step 정책

### 2.1 미지정은 count-unbounded다

관리형 Agent Run에서 `max_steps` 또는 동등한 count ceiling을 명시하지 않았다면 다음을 의미한다.

```text
count 기반 hard stop 없음
```

다음을 의미하지 않는다.

```text
기본 20 step
기본 50 step
adapter 내부의 임의 clamp
provider별 숨은 제한
```

Studio, Provider Adapter, CLI와 Agent loop 어느 층도 상위 정책에 없는 작은 기본값을 만들어서는 안 된다.

### 2.2 hard step cap은 opt-in이다

고정된 step cap은 bounded probe, 실험, 짧은 진단 또는 사용자가 명시한 작업처럼 횟수 제한 자체가 요구사항인 경우에만 사용한다.

명시적인 cap에는 반드시 다음 provenance가 남아야 한다.

```text
값
정책 출처
적용 대상 Agent Run
설정한 주체
설정 이유
```

Run Manifest의 admission snapshot에는 resolved cap과 출처를 기록한다. `unset`도 의미 있는 값으로 기록해 숨은 default가 없음을 확인할 수 있어야 한다.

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

무한 반복을 막는 기본 수단은 작은 `max_steps`가 아니라 **Progress Lease**다.

Progress Lease는 Agent Run이 일정 실행 구간 동안 작업할 권한이며, Studio가 기계적으로 관찰한 진전이 있으면 자동으로 갱신한다. Agent, 사용자, Crew, Flow 또는 Maestro의 매회 승인을 받지 않는다.

```text
Agent Run 시작
→ 실행 구간 부여
→ 진행 evidence 관찰
→ checkpoint 기록
→ 진전이 있으면 자동 갱신
→ 진전이 없으면 진단·교정·suspend 단계로 이동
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

## 6. 무진전 신호와 단계적 대응

다음 패턴은 no-progress 후보다.

```text
같은 인자의 ToolCall 반복
같은 오류와 같은 복구 행동 반복
동일 source range를 계속 다시 읽음
worktree, Artifact와 remaining work 변화 없음
같은 계획·질문·설명을 되풀이함
provider failure class와 route가 바뀌지 않은 채 반복됨
```

무진전이 감지되어도 즉시 Task 또는 Node를 실패시키지 않는다.

기본 대응 순서는 다음과 같다.

```text
1. Studio가 progress checkpoint를 요구한다.
2. Agent가 현재 상태, 확인한 사실과 다음 행동을 구조화해 제출한다.
3. 같은 Agent Run을 계속하거나 Context를 재구성한다.
4. 필요하면 실행 출처의 제어 경계를 통해 새 Agent Run 또는 다른 Agent로 전환한다.
5. NodeRun 출처에서 Flow의 정상 retry/resume 정책까지 소진되면 Maestro Incident로 승격한다.
```

NodeRun의 재시도·Agent 교체는 Flow가 결정한다. Room 요청은 Studio의 승인된 Room protocol에 따라 대기·suspend하고 Bridge에 상태를 보여주며, 이를 위해 가짜 NodeRun이나 Task failure를 만들지 않는다.

외부 effect가 불명확한 경우에는 새 실행을 시작하지 않고 안전한 reconciliation 또는 사용자 판단을 기다린다.

## 7. 다른 예산과 중단 조건

Count-unbounded는 무제한 자원 사용을 뜻하지 않는다. Agent Run에는 필요에 따라 다음 예산과 제한을 둘 수 있다.

```text
input/output/reasoning token budget
금액 또는 provider quota budget
wall-clock lease
ToolCall 또는 특정 effect 횟수
workspace/process timeout
provider rate/usage limit
no-progress policy
사용자 cancel과 실행 출처의 revoke
```

이들은 각자 다른 의미를 가지므로 하나의 `max_steps` 숫자로 합치지 않는다.

Context window의 수용 한도는 누적 token·비용 budget과 다른 제약이다. 진전 중이어도 요청이 창에 들어가지 않으면 전송하지 않는다. B4부터 [Context admission/resume 계약](context-and-compaction.md#b4-최소-context-admission과-resume)을 적용하며, checkpoint 저장만으로 동일한 oversized 요청이 재개 가능해졌다고 판단하지 않는다. 이 처리를 위해 C1/C2의 전체 Paging·검색을 선행 구현하지 않는다.

### 증원 승인과 budget revision

선임이 후임을 요청하면 Bridge의 회사 승인 경로에서 작업 분담과 전체 예산을 다시 산정한다. 단독 수행 기준의 고정 예산에 모든 후임 비용을 억지로 포함시키지 않는다. 증원·재위임 승인과 새 budget revision/배분은 Flow가 업무 expansion과 함께 검증·반영한다.

기사용 비용, 미정산 예약, 남은 선임·후임 업무와 전달·결과 검토·통합 비용을 반영하며 이전 소비를 초기화하지 않는다. 동시에 승인된 요청의 이중 배분을 막고 새로운 실행 예산은 승인된 admission 경계에서 적용한다. 같은 요청의 재전송이나 Run 교체로 인원·예산이 자동 증가하지 않는다.

최초 선임을 포함한 최대 depth 3은 명시적인 업무 위임 정책이다. Depth별 고정 인원 수는 없으며 회사가 승인 가능한 예산으로 배정 인원을 정한다. Agent Step count-unbounded와 provider/account/resource capacity는 각각 별도 계약으로 유지한다. 자세한 정본은 [Agent 증원과 업무 위임](agent-staffing-and-delegation.md)이다.

## 8. 예산 소진의 의미

Step, token, 비용 또는 시간 예산이 소진됐다는 사실은 곧바로 의미적 작업 실패가 아니다.

가능한 결과는 다음과 같다.

```text
budget_exhausted
reason: step_limit | token_limit | cost_limit | time_limit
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

예산 소진 시 Tool을 강제로 제거하고 미완성 상태에서 best-effort final answer만 작성하게 하는 것을 기본 동작으로 사용하지 않는다.

## 9. Role별 기본 성향

Crew의 Agent Profile은 숫자 cap보다 작업 성향을 정의한다.

| Role 성향 | 기본 의미 |
| --- | --- |
| **interactive** | 한 응답 또는 사용자 turn을 단위로 대기한다. Facilitator, Challenger에 적합하다. |
| **deep** | 충분한 조사와 검토를 허용하되 progress lease로 무진전을 감시한다. Reviewer에 적합하다. |
| **continuous** | 장기 구현과 반복 Tool 사용을 허용한다. Implementer, Fixer에 적합하다. |
| **bounded** | 명시적인 작은 probe·진단·실험에 사용한다. hard cap의 근거가 필요하다. |

이 성향은 정책 입력이며 숨은 step 숫자로 변환되어서는 안 된다.

## 10. 소유권

### Bridge

```text
증원 필요성과 Project policy 범위 내 예산 변경 승인 판단
필요 시 사용자 승인 연결
검증 가능한 승인 provenance를 Flow command로 전달
```

### Crew

```text
Agent Profile의 기본 실행 성향
Role별 budget preference
Agent가 허용받을 수 있는 최대 자원 정책
```

### Flow

```text
현재 Node와 NodeRun의 전체 실행 budget
승인된 Goal/Task 총예산, staffing budget revision과 Node별 배분/예약
NodeRun의 retry/resume와 Agent 교체 정책
NodeRun budget exhaustion 뒤의 workflow 결정
```

### Studio

```text
Agent Step, Model Invocation, ToolCall, token, 비용과 시간 측정
Progress Lease 발급·기계적 갱신
checkpoint 요청과 no-progress detection
명시된 budget의 집행
증원 비용·자원 견적과 각 Agent의 source-linked usage evidence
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
해당 시 staffing approval, root work/depth와 budget revision
execution tendency
resolved budget 값과 출처
step cap이 unset인지 여부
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

- 관리형 Implementer, Reviewer와 Fixer의 `max_steps` 미지정은 count-unbounded로 해석한다.
- Studio와 Provider Adapter에 작은 전역 기본 step cap을 넣지 않는다.
- 명시적 cap과 출처를 Run Manifest에 기록한다.
- Agent Step 수를 telemetry로 남긴다.
- budget exhaustion을 의미적 `failed`와 구분한다.
- 최소한의 durable progress checkpoint와 resume seam을 둔다.
- no-progress 정책이 정상적인 긴 작업을 횟수만으로 차단하지 않는다.
- Context admission 실패를 budget exhaustion이나 무조건 retry 가능한 provider 장애로 치환하지 않는다.

B4는 NodeRun 기반 loop부터 구현하며 Room 요청의 사용자-facing 실행은 C3 범위다. 위 실행·예산 불변은 출처가 추가되어도 유지한다.

이 정책은 긴 작업을 무조건 계속 돌리기 위한 것이 아니다. **진전하는 작업은 이어가고, 진전하지 않는 작업은 증거를 바탕으로 교정·전환·재설계하는 것**이 목적이다.
