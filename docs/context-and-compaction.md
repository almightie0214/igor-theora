# Context, 컴팩션과 검색

> 상태: 초기 architecture authority

Studio의 Context Runtime은 모델의 context window를 확보하고, 필요한 과거 원본을 현재 작업에 맞춰 다시 주입한다.

핵심 원칙:

> 컴팩션은 요약해서 잊는 작업이 아니라, 원본을 page-out하고 필요할 때 exact source를 page-in하는 기계적 작업이다.

컴팩션은 Crew, Flow, Maestro, Agent 또는 사용자의 실행별 승인을 받지 않는다. Studio가 미리 정해진 policy에 따라 단독으로 수행한다.

## 구성 요소

```text
Room Journal
→ Context Pager
→ Archive Segments + Context View
→ Context Resolver
→ Context Composer
→ Model Invocation
```

| 구성 | 책임 |
| --- | --- |
| **Room Journal** | 원본 message, event, decision, Tool receipt와 Artifact reference 보존 |
| **Context View** | 특정 Agent Lane이 현재 model에 전달할 portable projection |
| **Context Pager** | high-water에서 오래된 완결 segment를 low-water까지 기계적으로 page-out |
| **Context Resolver** | 현재 Goal·Task·Node와 대화에 관련된 archive 원본을 기계적으로 검색·선택 |
| **Context Composer** | 계약, Skill, Tool, protected state, retrieval과 최근 대화를 provider request로 조립 |
| **Semantic Enrichment** | embedding, label 또는 optional reranking으로 검색 index를 보강 |

## Room Journal

Room Journal은 append-only 방향의 원본 정본이다.

```text
user message
Agent message
shared decision
open question
Artifact reference
ToolCall and ToolResult
Agent progress
Graph reference
Room membership/protocol event
```

컴팩션은 Room Journal의 원본을 삭제하거나 rewrite하지 않는다. 큰 Tool output, image, provider-native artifact는 content-addressed blob으로 외부화하고 Journal에는 digest와 위치를 남길 수 있다.

Bridge UI는 Journal을 페이지네이션해서 보여준다. 인간에게 보이는 과거 대화를 줄이기 위해 컴팩션하지 않는다. context window를 사용하는 Agent Lane의 Context View만 컴팩션한다.

## Agent Lane별 Context View

같은 Room에서도 Agent와 model마다 context window와 접근 범위가 다르다.

```text
Room R1
├─ Room Journal
├─ Facilitator Context View
├─ Challenger Context View
├─ Architect Context View
├─ Implementer Context View
└─ Reviewer Context View
```

따라서 compaction generation과 trigger는 Room 전체가 아니라 Agent Lane의 Context View별로 관리한다.

```text
Implementer / 200K model / 170K served
→ compaction required

Challenger / 1M model / 80K served
→ no compaction
```

## Context Pager

Context Pager는 완전히 기계적이다. 모델을 호출해 무엇을 버릴지 또는 무엇을 요약할지 묻지 않는다.

```text
Model Invocation admission 전
→ exact served envelope estimate
→ high-water 확인
→ protected context 고정
→ 오래된 완결 causal segment 선택
→ low-water까지 page-out
→ 새 Context View atomic publish
```

### High-water와 low-water

각 model capability와 project policy에 따라 다음을 설정한다.

```text
high-water trigger
low-water target
admission reserve
maximum retrieved-context budget
recent suffix budget
```

실제 provider turn의 served context usage가 있으면 이를 우선하고, 시작·resume 직전에는 exact serialized envelope estimator를 사용한다.

### 보호 대상

다음은 원칙적으로 page-out하지 않는다.

```text
Runtime protocol envelope
Agent identity와 Role Contract
Agent Tool Authority와 Effective Tool Set
현재 Goal / Task / Node
현재 input Artifact
확정 Decision과 Open Question
현재 NodeRun control
unresolved ToolCall group
명시적으로 pinned된 segment
최근 대화 suffix
```

이미 구조화된 Goal, Task, Node, Decision과 Artifact를 대화 요약에서 재구성하지 않는다. owner의 exact projection을 protected context로 가져온다.

### Causal segment

메시지 하나씩 자르지 않고 완결된 causal segment 단위로 page-out한다.

```text
Assistant ToolCall A, B
→ ToolResult A
→ ToolResult B
```

이 묶음은 하나의 segment다. 아직 결과가 없는 ToolCall, orphan result 또는 effect_unknown group은 active Context View에 유지한다.

### Archive Segment

page-out된 범위에는 최소한 다음을 남긴다.

```text
segment identity
Room and visibility scope
Agent Lane 또는 shared 범위
journal revision
start/end sequence
message identities
content digest
participants and message kinds
Goal / Task / Node / NodeRun references
Artifact references
Tool call identities
created time range
token estimate
```

물리 파일의 line number만 identity로 쓰지 않는다. file rotation, database migration과 blob externalization 뒤에도 안정적인 `journal revision + sequence range + digest`로 원본을 찾을 수 있어야 한다.

## Atomic publication

컴팩션은 side candidate를 만든 뒤 Context View만 atomic하게 교체한다.

```text
1. current View revision 고정
2. 새 page-out plan 생성
3. protected prefix와 causal group 검증
4. low-water와 reserve 확인
5. archive metadata와 새 View를 transaction으로 publish
6. 실패하면 current View 유지
```

컴팩션이 필요한데 안전한 candidate를 만들 수 없다면 oversized provider request를 보내지 않고 해당 Model Invocation admission을 중단한다. 이 실패는 Studio 내부의 단일 runtime failure이며 외부 승인 절차를 시작하지 않는다.

## Context Resolver

Context Resolver의 authoritative path는 기계적이다.

### 후보 검색 우선순위

```text
1. exact reference
   - 현재 Goal, Task, Node와 Artifact가 직접 참조한 segment

2. Graph and Artifact lineage
   - 현재 input을 만든 결정·실행·대화

3. Room and Agent Lane continuity
   - 같은 Agent의 직전 작업과 shared Board

4. structured metadata
   - Role, file path, Tool, Task key, participant

5. lexical retrieval
   - SQLite FTS / BM25

6. vector retrieval
   - local embedding

7. recency and prior usefulness
```

먼저 접근 가능한 corpus를 결정하고 그 안에서만 검색한다.

```text
Agent visibility
∩ Project boundary
∩ Room sharing policy
∩ Reviewer isolation
= searchable segments
```

vector similarity가 Tool 권한이나 private Lane 접근을 확대할 수 없다.

### Hybrid retrieval

초기 Resolver는 다음을 결합한다.

```text
exact reference
Graph/Artifact lineage
SQLite FTS/BM25
local vector search
recency
token cost
duplication penalty
```

결과는 source-linked original segment다. 모델이 만든 새로운 summary를 원본 대신 주입하지 않는다.

자동 retrieval이 놓친 문맥을 Agent가 직접 찾을 수 있도록 공통 read Tool을 제공할 수 있다.

```text
context.search
context.open
context.around
artifact.open
```

Tool도 Agent의 visibility와 Tool Authority를 지킨다.

## Local embedding

Igor Theora는 zvec-grep과 비슷한 local-first 설치 경험을 참고한다.

```text
제품 설치
→ embedding runtime과 model catalog 준비
→ 최초 index 또는 설정 시 작은 local model 다운로드
→ local cache에 보관
→ exact model/index generation 고정
```

기본 원칙:

- 한국어·영어·source code를 다루므로 작은 multilingual model로 시작한다.
- embedding model이 준비되지 않았거나 실패해도 exact reference와 FTS로 계속 동작한다.
- remote embedding은 명시적 데이터 전송 승인 없이는 사용하지 않는다.
- vector space가 다른 model을 같은 index에 섞지 않는다.
- model, dimension, metric 또는 chunker가 바뀌면 새 index generation을 옆에서 build한 뒤 atomic switch한다.

Index가 기록할 것:

```text
embedding model identity and revision/digest
runtime revision
dimensions and metric
chunker revision
source journal cutoff
index generation
build status
```

처음에는 Room/문서/코드를 하나의 multilingual index로 다룰 수 있다. 실제 검색 품질 문제를 관찰한 뒤 code-specialized index 분리를 검토한다.

## Semantic Advisor

생성형 model reranker는 필수 경로가 아니다.

```text
mechanical Resolver 후보
→ optional semantic reranking
→ 기계적인 visibility/token filter
```

Semantic Advisor가 실패하면 기계적 ranking을 그대로 사용한다. Advisor는 다음을 할 수 없다.

```text
접근권한 확대
protected context 제거
후보 corpus 밖 기록 열람
컴팩션 성공/실패 결정
원본을 자기 summary로 대체
```

Embedding도 model을 사용하지만 deterministic index generation에 묶인 search feature로 취급한다. 생성형 LLM의 자유 판단과 구분한다.

## Context Composer

최종 provider envelope는 기계적으로 구성한다.

```text
Stable Prefix
- runtime protocol
- Agent identity
- Role Contract
- stable common/Role Skill
- stable Tool schemas

Protected Work Context
- Goal / Task / Node
- Decision / Open Question
- input Artifact and execution scope

Retrieved Original Context
- selected Archive Segments with source references

Recent Context
- active Room/Agent Lane suffix

Current Input
- 현재 사용자 또는 Graph 요청
```

Token budget을 넘으면 다음 순서로 줄인다.

```text
중복 retrieval 제거
낮은 score retrieval 제거
retrieval range 축소
오래된 recent suffix 추가 page-out
```

Role Contract, Tool authority, current Goal/Task/Node와 unresolved Tool group은 제거하지 않는다.

## Retrieval provenance

주입된 원본은 다음 metadata와 함께 기록한다.

```text
source segment ID
journal sequence range
source digest
selection reasons and score components
injected Model Invocation
actual token estimate
```

retrieved copy는 Room Journal의 새 원본 메시지로 다시 쌓지 않는다. 모델이 그 내용을 바탕으로 새 메시지, Decision 또는 Artifact를 만들었을 때만 새로운 결과를 Journal에 기록한다.

## Prefix caching

Prefix caching은 Studio의 provider/context 최적화다. cache hit 여부가 의미적 결과를 바꾸면 안 된다.

가능한 한 안정된 정보부터 prefix에 둔다.

```text
runtime protocol
Agent and Role Contract
stable Skills
stable Tool schemas
```

다음은 뒤쪽에 둔다.

```text
Goal/Task/Node input
retrieved context
recent dialogue
current input and Tool results
```

cache lineage는 최소한 다음에 묶인다.

```text
provider / principal or account / model
protocol revision
Role Contract digest
stable Skill digest
Tool schema digest
request-format revision
```

Context Paging은 가능하면 stable prefix를 유지하고 뒤쪽 retrieval/recent 영역만 교체한다. portable projection rewrite, model/provider 변경 또는 prefix digest 변경 시 잘못된 native continuation과 cache lineage를 보수적으로 무효화한다.

Model Invocation에는 input/cached tokens, cache boundary/key digest와 lineage를 기록해 비용과 효율을 분석할 수 있게 한다.

## 기존 Igor-sir에서 계승할 원칙

- append-only conversation ledger
- 활성 대화는 projection
- repeatable high-water → low-water compaction
- exact serialized envelope estimation
- causal Tool group 단위 retirement
- unresolved group 보호
- original과 provider-native artifact 보존
- source record range와 provenance
- off-side candidate와 atomic publication
- rollback/recovery 가능한 compaction revision

변경하는 부분:

```text
기존: retired transcript를 별도 model이 semantic checkpoint로 요약
신규: retired original을 Archive Segment로 page-out하고 hybrid retrieval로 exact page-in
```

Semantic summary는 선택적 index enrichment일 뿐 Model Invocation admission을 막는 critical path가 아니다.
