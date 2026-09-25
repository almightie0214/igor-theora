# 자가개선

> 상태: 초기 architecture authority

Igor Theora의 자가개선은 시스템이 자기 source, Skill, 계약과 Graph를 무제한으로 직접 변경하는 기능이 아니다.

자가개선의 첫 책임자는 **Improvement Analyst**다.

> Improvement Analyst는 관찰하고, 진단하고, 분석하고, 다음 개선 과제를 제안한다. 직접 구현하거나 정본을 변경하지 않는다.

## 관찰 대상

Improvement Analyst는 Flow, Crew와 Studio가 남긴 실행 evidence를 읽는다.

### Flow evidence

```text
Goal과 Task 진행
Node/Edge/NodeRun history
retry/resume와 incident
Artifact lineage
review/fix round
integration과 merge outcome
Graph Revision
```

### Crew evidence

```text
사용된 Agent와 Role
Role Contract revision
Skill 조합
Tool Authority
Agent 설정
```

### Studio evidence

```text
Room과 Agent Lane
Context retrieval source
Model Invocation
provider/model/account
Tool calls and receipts
token, latency and cache usage
compaction and retrieval behavior
```

Analyst는 private content나 secret을 무제한으로 보는 superuser가 아니다. 전용 read policy와 redacted projection을 사용한다.

## 산출물

Improvement Analyst가 만드는 정식 산출물은 `Improvement Proposal`이다.

```text
Observation
- 무엇이 반복되거나 비효율적이었는가

Evidence
- 어떤 Goal, Task, NodeRun, Agent, Skill과 Tool에서 확인됐는가

Diagnosis
- 원인이 무엇이라고 보는가

Category
- new_skill
- improve_skill
- improve_role_contract
- improve_tool
- improve_model_routing
- improve_context_policy
- improve_graph_template
- improve_runtime
- plugin_candidate

Expected Benefit
- 시간, token, review finding, retry, 품질 또는 사용자 경험

Suggested Goal / Tasks
- 실제 구현을 위한 초안
```

Proposal은 Artifact이며 source evidence와 digest를 가진다.

## Proposal 경로

### Goal/Task Intake

```text
Improvement Proposal
→ Bridge Improvement Inbox
→ 필요하면 Design Room에서 brainstorm/grill
→ Goal Draft와 Task Graph Draft
→ 사용자 또는 trusted policy publish
→ 일반 Flow 실행
```

### GitHub Issue

```text
Improvement Proposal
→ 외부 GitHub Plugin
→ Issue 생성
```

Issue 생성도 Agent의 Tool Authority와 Project policy 안에서만 가능하다. GitHub Issue는 제품 내부 Goal/Task 정본이 아니며 나중에 import 또는 수동 선택할 수 있다.

## 반복 패턴 분류

### Pattern Mining

여러 번 재사용되는 **유용한 수행 패턴**을 찾는다.

```text
반복되는 탐색 순서
반복되는 Tool 조합
매번 재발견하는 repository 규칙
반복되는 변환·검토·migration 절차
```

결과는 `new_skill` 또는 `improve_skill` Proposal이 될 수 있다.

중요한 기준:

> Skill 생성의 출발점은 실패가 아니라 반복적으로 쓰이는 유용한 방법이다.

실패 여부는 Skill 후보의 유용성·완성도 판단에 참고할 수 있지만 discovery의 필수 조건은 아니다.

### Failure Analysis

반복되는 실패, 낭비와 병목을 분석한다.

```text
동일 Role에서 반복 finding
같은 ToolCall 형태의 오류
Context retrieval 누락
model routing의 반복 실패
Graph topology의 dead-end
integration conflict 반복
```

결과는 반드시 새 Skill일 필요가 없다.

```text
기존 Skill 수정
Role Contract 수정
Tool schema/설명 수정
model routing 수정
Context policy 수정
Graph template 수정
runtime source 변경
```

### Flow Mining

여러 Goal에서 반복되는 execution subgraph를 발견한다.

```text
Implement → Review → Security Review → Integrate
Research → Challenge → Decision
Migration → Backfill → Cutover
```

결과는 versioned Graph Template Proposal이다.

### Plugin Candidate Mining

동일한 외부 서비스 연동을 여러 Goal에서 반복 구현한다면 외부 Plugin 후보로 제안할 수 있다.

## Skill 제작은 일반 workflow다

Improvement Analyst는 Skill 파일을 직접 만들지 않는다.

```text
반복 패턴 발견
→ Skill 제작 Goal/Task
→ Skill Author Agent
→ Skill Reviewer
→ Crew Skill Registry에 새 revision publish
```

Skill 제작도 일반 Graph의 구현·리뷰·통합 과정을 따른다.

기존 Skill을 in-place 수정하지 않는다.

```text
code-review@1
→ code-review@2
```

이미 실행 중인 NodeRun은 당시 고정한 revision을 유지한다.

## 계약과 routing 개선

Role Contract, Agent 설정, model routing과 Context policy도 새 revision으로 배포한다.

```text
proposal
→ 구현 Artifact
→ 독립 Review
→ publish
→ future NodeRun에서 선택
```

개선 전후 효과를 비교할 수 있도록 각 NodeRun의 Run Manifest와 outcome을 남긴다.

## 측정

자가개선은 “더 나아진 것 같다”는 자기 보고만으로 성공하지 않는다.

관찰 가능한 지표 예:

```text
review finding count and severity
fix/re-review round count
NodeRun retry count
merge success rate
incident rate
time to first useful Artifact
total wall time
input/output/cached tokens
retrieval precision proxies
context.search follow-up count
Tool error rate
user correction frequency
```

Metric은 Goal과 Role에 따라 해석한다. 비용 감소가 품질 저하를 자동 정당화하지 않는다.

## 적용 위험도

### 낮은 위험

```text
Skill 설명과 절차 개선
Skill trigger 개선
Context search metadata 보강
Project knowledge 추가
```

정책상 독립 Review 뒤 자동 publish할 수 있다.

### 중간 위험

```text
Role Contract 수정
model routing 변경
Graph Template 변경
retry budget 변경
Context ranking policy 변경
```

전문 Reviewer와 제한된 trial/canary를 권장한다.

### 높은 위험

```text
Tool Authority 확대
외부 Plugin 설치
secret/network permission 추가
integration/merge 정책 변경
Maestro restart/repair authority 변경
자가개선 Actor 자신의 권한 변경
```

사용자 승인 또는 명시적인 trusted policy가 필요하다.

## 자기 권한 확대 금지

Improvement Analyst는 다음을 직접 할 수 없다.

```text
자기 Tool Authority 변경
Crew registry publish
Graph revision 적용
Plugin 설치
source 수정
main merge
Maestro policy 변경
```

오직 Proposal과 허용된 external Issue만 제출한다.

## 분석 trigger

초기에는 정기적인 idle 분석과 명시적 사용자 요청으로 충분하다.

```text
N개의 terminal NodeRun 뒤
Goal 완료 뒤
Incident 해결 뒤
사용자가 “개선점 분석” 요청
시스템 idle window
```

실시간 모든 event마다 LLM을 호출하지 않는다. 기계적인 aggregation이 먼저 후보를 만들고, 충분한 evidence가 쌓인 경우에만 Analyst를 실행한다.

## Context와 source

Analyst가 받는 것은 전체 raw history가 아니라 source-linked evidence bundle이다.

```text
metric aggregate
대표 NodeRun
Role/Skill/Tool/model revision
관련 Room/Artifact segment
counterexample
```

필요하면 `context.search`, 공통 `source.read`, Graph query와 Artifact read projection으로 원본을 확장한다. 자동 retrieval과 명시 검색은 같은 Project 권한·source 검증을 사용한다.

일반 self-improvement Proposal과 별개로 Implementer/Fixer의 선택적 `learning_candidates`는 현재 작업의 bounded evidence에 묶인다. 독립 Reviewer의 후보별 accept/reject/needs_evidence 뒤 Flow가 비차단 Project knowledge로 발행하거나 철회하며, code verdict와 lesson 판단은 서로를 대신하지 않는다.

## 초기 구현 범위

첫 버전:

```text
terminal NodeRun metric projection
manual Improvement Analyst 실행
structured Improvement Proposal
Bridge Improvement Inbox
Goal/Task draft 생성 또는 GitHub Issue 제출
```

후속:

```text
automatic pattern candidate detection
Skill/Flow mining
before/after cohort analysis
trial/canary policy
Proposal prioritization
```
