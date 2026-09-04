# 외부 Plugin

> 상태: 초기 architecture authority

Igor Theora에서 `Plugin`은 외부 marketplace, Plugin store, Git repository 또는 third-party local package에서 설치되는 확장만 의미한다.

다음은 Plugin이 아니다.

```text
OpenAI/xAI/Anthropic Provider Adapter
Flow scheduler
Studio Workspace Service
Git executor
SQLite store
Context Resolver
내부 Tool broker
```

이들은 Igor Theora source 안의 service, adapter, executor 또는 store다.

## Plugin Manager

Plugin Manager는 사용자-facing subsystem 이름이다.

```text
검색
설치
삭제
업데이트
version pin
신뢰 상태
permission 검토
Project별 활성화
실행 상태와 오류
```

외부 Plugin의 실제 실행·격리 부품은 Plugin Manager 내부의 `Plugin Host`라고 부른다.

## Plugin 종류

### Tool Plugin

Agent에게 외부 서비스 Tool을 제공한다.

```text
GitHub
Slack
Jira
Gmail
Database
Cloud service
Browser automation
```

### Skill Pack Plugin

외부 Skill과 reference/resource 묶음을 Crew에 설치 후보로 제공한다.

```text
Kubernetes operations
React accessibility
AWS deployment
특정 framework conventions
```

설치된 Skill pack도 Crew의 trust와 Project activation을 통과해야 한다.

### Node Executor Plugin

Actor 없이 외부 시스템이 수행하는 Node executor를 제공한다.

```text
deploy
cloud build
data pipeline
external approval
issue synchronization
```

Node lifecycle은 여전히 Flow가 소유한다. Plugin은 execution result와 receipt만 반환한다.

### Connector Plugin

외부 data source의 read/write capability를 제공한다.

### UI Extension Plugin

Bridge의 특정 Artifact, Node 또는 외부 서비스에 대한 panel과 visualization을 제공한다.

### Graph Template Plugin

versioned Task/Execution Graph template 후보를 제공할 수 있다. 활성화와 expansion은 Flow가 검증한다.

## Provider는 기본적으로 Plugin이 아니다

Studio는 필요한 provider/model을 직접 HTTP Provider Adapter로 구현한다.

```text
OpenAI Adapter
xAI Adapter
Anthropic Adapter
Gemini Adapter
```

이는 provider-specific wire, streaming, ToolCall, usage, capability와 error normalization을 정확히 통제하기 위한 선택이다.

외부 Provider Plugin ABI는 초기 목표가 아니다. 훗날 hostile driver isolation이나 사용자 정의 enterprise gateway가 실제로 필요해질 때 별도 설계를 검토한다.

## 설치와 사용은 다르다

```text
Plugin installed
≠ Project enabled
≠ Agent allowed
≠ current NodeRun exposed
```

실제 Tool 또는 executor 사용은 다음 조건을 모두 통과해야 한다.

```text
Plugin 설치와 trust
∩ Project activation
∩ Plugin permission grant
∩ Agent Tool Authority
∩ Node execution scope
∩ Room visibility
= Effective capability
```

Plugin은 설치만으로 Agent 권한을 확대할 수 없다.

## Plugin manifest

외부 Plugin은 최소한 다음을 선언한다.

```text
identity and version
API compatibility
source and artifact digest
provided tools/skills/executors/UI extensions
filesystem permission
network permission
secret requirements
external mutation class
supported platforms
entry point and runtime
update/migration requirements
```

Manifest와 실제 package artifact의 digest가 맞아야 한다.

## Trust 상태

```text
trusted
quarantined
disabled
```

| 상태 | 수동 사용 | 자동 routing |
| --- | ---: | ---: |
| trusted | 가능 | 가능 |
| quarantined | 명시 선택 시만 | 불가 |
| disabled | 불가 | 불가 |

외부 source, signature, review와 실행 history에 따라 상태를 관리한다.

## Plugin Host

Plugin Host가 강제할 것:

```text
exact Plugin version
Project scope
filesystem/network permission
secret access
process identity
timeout and cancellation
input/output schema
result and effect receipt
resource limits
```

가능하면 out-of-process 실행을 기본으로 한다. in-process Plugin은 core crash와 authority widening 위험이 있으므로 trusted built artifact에만 제한적으로 허용한다.

## Plugin이 할 수 없는 일

Plugin은 직접 다음을 수행하지 않는다.

```text
Flow Graph DB update
Crew Agent/Skill/Tool Authority update
Studio Room/Context/Model Invocation update
Node succeeded/failed 결정
다음 Node 생성·claim
Agent 권한 확대
Skill 자동 publish
Maestro policy 변경
```

Plugin이 Graph를 바꾸고 싶다면 Graph Patch Proposal을 반환한다. Flow가 current revision, cycle, input/output contract와 authority를 검증한 뒤 적용한다.

Plugin이 Skill을 제공하면 Skill package candidate를 반환한다. Crew가 trust와 revision을 검증한 뒤 등록한다.

## Tool Plugin과 Studio

Plugin Tool은 Studio의 canonical Tool-call loop를 통해 호출된다.

```text
Model
→ canonical ToolCall
→ Agent Tool Authority 확인
→ Plugin Host invocation
→ Plugin result/effect receipt
→ canonical ToolResult
→ Model
```

Plugin-specific Tool schema와 result를 provider adapter마다 다시 구현하지 않는다.

외부 effect를 수행하는 Tool은 호출 전 durable intent와 idempotency identity를 가져야 한다. 실행 여부가 불명확하면 `effect_unknown`을 반환하고 자동 replay하지 않는다.

## Secret과 data transfer

Plugin secret은 Agent prompt, Room Journal, Graph, Skill 또는 general log에 들어가지 않는다.

```text
Agent/NodeRun
→ opaque credential reference
→ Plugin Host가 실행 직전에 secret resolve
```

Remote embedding, external search와 connector write처럼 Project data를 외부로 보내는 기능은 별도의 data-transfer permission을 요구한다.

## 업데이트

Plugin update는 이미 실행 중인 NodeRun에 영향을 주지 않는다.

```text
Plugin v1 in active Run
Plugin v2 installed
→ active Run은 v1 유지
→ future Run에서 v2 선택 가능
```

Run Manifest는 사용한 exact Plugin version과 digest를 기록한다.

새 version이 vector index, local data 또는 external state migration을 요구하면 side-by-side preparation과 atomic activation을 우선한다.

## 자가개선과 Plugin

Improvement Analyst는 반복되는 외부 연동을 관찰해 `plugin_candidate` Proposal을 만들 수 있다. 직접 Plugin을 구현하거나 설치하지 않는다.

```text
Plugin Candidate Proposal
→ Goal/Task
→ Plugin Author/Reviewer
→ package artifact
→ Plugin Manager 설치·승인
```

높은 권한의 Plugin은 사용자 승인을 기본으로 한다.

## 초기 구현 범위

Self-hosting 전에는 full marketplace를 구현하지 않는다.

첫 단계:

```text
Plugin manifest와 trust model 문서
local external package 설치 경로
Project activation
permission projection
Plugin Host process skeleton
GitHub Tool Plugin 한 개
```

후속:

```text
remote marketplace/store
signature와 supply-chain policy
automatic update
UI extension
external Node executor
Skill pack
```
