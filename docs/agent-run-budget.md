# Agent Run 진행과 예산 정책

> 상태: bootstrap부터 적용하는 runtime authority

이 문서는 Studio의 Agent Run이 NodeRun 또는 승인된 Room 요청을 수행할 때 행동 횟수, 자원 예산, 장기 실행과 무진전 상태를 어떻게 다루는지 정한다. 실행 출처와 manifest 기록 경계는 [Agent와 Studio Runtime](agents-and-runtime.md)이 정본이다.

핵심 원칙은 다음과 같다.

> **관리형 Agent Run에는 작은 전역 기본 step cap을 두지 않는다.**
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

새 프로젝트의 실행 설정 초안은 동시 작업 1개, 각 작업 단계의 누적 실행 시간
1시간을 기본으로 한다. `max_steps`와 토큰·비용 한도는 미지정이다.
Bridge의 `/api/settings/query`는 두 trusted Crew/Project ceiling과의 교집합을
`Defaults`로 반환한다. 상한의 명시적 0이나 횟수 제한도 그대로 반영하며 작은
숨은 step cap을 만들지 않는다. 조회는 승인이나 저장을 수행하지 않는다.
사용자가 기본값을 확인하고 저장하면 기존 Flow policy command가 provenance와
immutable receipt를 기록한다. 기존 프로젝트의 저장값은 기본값으로 덮어쓰지 않는다.

UI에서 동시 작업 수와 시간만 선택한다. 시간은 기본값 사용 또는 직접 제한으로
구분하며, 직접 제한의 빈 입력은 오류이고 0은 실행 금지다. 초·분·시간의 소수는
정수 밀리초로 정확히 표현할 수 있을 때만 변환한다. 동시 작업·시간 기본값 버튼은
표시된 두 설정만 바꾸는 저장 전 초안 변경이다. 기존 횟수·토큰·비용 제한은 0을
포함해 유지하며 기존 소비·checkpoint·미정산 effect를 수정하지 않는다.
저장 변경은 새 admission부터 적용되고 각 실행 binding의 더 낮은 한도는 유지된다.

현재 Codex OAuth adapter는 시간·명시적 횟수 한도만 집행한다. 비용과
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
wall-clock lease
ToolCall 또는 특정 effect 횟수
workspace/process timeout
provider rate/usage limit
사용자 cancel과 실행 출처의 revoke
```

이들은 각자 다른 의미를 가지므로 하나의 `max_steps` 숫자로 합치지 않는다.

Context window의 수용 한도는 누적 token·비용 budget과 다른 제약이다. 진전 중이어도 요청이 창에 들어가지 않으면 전송하지 않는다. B4부터 [Context admission/resume 계약](context-and-compaction.md#b4-최소-context-admission과-resume)을 적용하며, checkpoint 저장만으로 동일한 oversized 요청이 재개 가능해졌다고 판단하지 않는다. 이 처리를 위해 C1/C2의 전체 Paging·검색을 선행 구현하지 않는다.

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

### Crew

```text
Agent Profile의 기본 실행 성향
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
Run을 명시해야 한다. Native loop의 후속 Run이 새 step checkpoint 없이 종료되면 기존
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

현재 Codex 실행은 common invocation의 실제 usage만 기록한다. 누락 차원, private context,
비용과 미정산 효과의 불확실성을 로컬 estimate로 채우지 않는다. 입력 여유분은 Studio가 관측 창에서 계산하는 시스템 정책이며 checkpoint 크기나 원격 출력 상한이 아니다. Strict token/cost
보장이 필요한 admission은 현재 adapter가 충족하지 못하면 실행 전 거부한다. 외부 가격
관찰값의 source/snapshot과 내부 실행 계약 버전은 구분한다. Text adapter의 ChatUsage,
4096 framing/output-reserve 및 별도 누적 Chat meter 실행 경로는 제거했다.
