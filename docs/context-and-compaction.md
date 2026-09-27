# Context 기록, 구성, 검색과 Paging

> 상태: 초기 architecture authority

Studio의 Context Runtime은 원본 기록, 기본 활성 문맥, 검색·주입과 pressure-triggered Paging을 서로 다른 책임으로 관리한다.

핵심 원칙:

> 원본은 모두 보존하되 기본 Model Invocation에는 현재 작업에 필요한 projection만 넣는다. 검색·주입은 작업 품질을 위해 상시 동작할 수 있고, Paging만 context pressure에서 기존 활성 문맥을 page-out하는 컴팩션이다.

컴팩션은 Crew, Flow, Maestro, Agent 또는 사용자의 실행별 승인을 받지 않는다. Studio가 미리 정해진 policy에 따라 단독으로 수행한다.

## 서로 다른 세 경로

| 경로 | 목적 | trigger | 결과 |
| --- | --- | --- | --- |
| **기본 문맥 구성** | 보존 원본과 모델 입력을 분리해 반복 파일 내용·완료 출력·이미 반영된 작업 기록의 상시 누적을 막는다 | 모든 Model Invocation | 현재 작업에 필요한 source-linked projection |
| **검색·주입** | 과거 작업의 결정·노하우·같은 오류의 대응 근거 등 관련 자료를 찾아 판단 품질을 높인다 | 현재 작업과의 관련성 | bounded retrieved context와 provenance |
| **Context Paging** | provider-native compaction에 맡기지 않고 context window pressure를 기계적으로 해소한다 | high-water 도달 | 완결 causal segment를 page-out한 새 Context View |

기본 문맥 구성과 검색·주입은 compaction generation을 만들지 않는다. 둘은 stable prefix와 cache lineage를 유지하고 동적인 context 영역만 구성한다. Paging은 이미 활성 문맥에 들어온 이력을 context pressure 때문에 줄이는 유일한 경로이며, 그 page-out View 전환과 provider-private continuation 재판정을 소유한다.

## 구성 요소

```text
Room Journal과 owner source
├─ 기본 문맥 선별 ───────────────┐
├─ Context Resolver ─ retrieval ─┼─ Context Composer → Model Invocation
└─ Context Pager ─ Context View ─┘
```

| 구성 | 책임 |
| --- | --- |
| **Room Journal** | 원본 message, event, decision, Tool receipt와 Artifact reference 보존 |
| **Context View** | 특정 Agent Lane의 현재 portable projection과 Paging revision |
| **Context Pager** | high-water에서 오래된 완결 segment를 low-water까지 기계적으로 page-out |
| **Context Resolver** | Paging 여부와 무관하게 허용된 원본·Artifact·knowledge에서 현재 작업과 관련된 자료를 기계적으로 검색·선택 |
| **Context Composer** | stable prefix, 필요한 기본 작업 문맥, retrieval과 최근 대화를 provider request로 조립 |
| **Semantic Enrichment** | embedding, label 또는 optional reranking으로 검색 index를 보강 |

NodeRun 출처에서는 Goal·Task·Node를 작업 문맥으로 사용하고, Room 요청 출처에서는 승인된 request와 shared decision을 사용한다. Context를 구성하려고 존재하지 않는 Goal이나 Node를 만들지 않는다.

## 원본 기록과 기본 활성 문맥

Room Journal, Tool receipt, Model Invocation evidence와 Artifact는 원본과 provenance를 보존한다. 보존 대상이라는 이유만으로 매 요청의 활성 문맥에 원문 전체를 반복해서 넣지는 않는다.

기본 문맥은 모든 invocation에서 현재 작업에 필요한 자료만 source-linked projection으로 구성한다.

```text
항상 유지
- runtime protocol, Role Contract와 Tool Authority
- 현재 Goal / Task / Node 또는 Room request
- 현재 결정, open question, checkpoint와 remaining work
- unresolved ToolCall group과 미정산 effect identity

필요한 범위만 유지
- 현재 판단에 직접 필요한 Tool 결과 excerpt
- 변경 파일과 검증 결과의 identity, digest와 bounded evidence
- 최근 대화와 진행 중인 causal segment

원본에만 보존
- 이미 반영된 전체 파일 본문
- 반복 검색·열람 결과
- 완료되어 현재 판단에 필요하지 않은 명령·테스트 상세 출력
```

Tool 결과는 바로 다음 판단에 필요한 내용과 call/result 인과 관계를 전달하되, 완료된 원문 전체를 이후 모든 요청에 자동 누적하지 않는다. 모델이 현재 workspace나 exact source를 다시 읽을 수 있으면 작업한 코드 전체를 대화 사본으로 유지하지 않는다. Tool 없는 소비자에게 필요한 판단 근거는 bounded projection으로 직접 제공한다.

이 선별은 high-water를 기다리지 않으며 기존 활성 이력을 page-out하지 않는다. 같은 원본을 다시 펼칠 수 있도록 stable identity, digest, 접근 범위와 exact-open 경로를 보존한다. 기본 문맥의 변경은 stable prefix 앞부분을 rewrite하거나 새 cache lineage를 만들지 않는다. Provider-private continuation은 별도의 request binding으로 검증하며, 제외한 원문을 암묵적으로 다시 넣는 continuation을 캐시 보존 명목으로 재사용하지 않는다.

### 현재 기본 활성 projection 계약

현재 요청은 안정성 순서대로 P/B/H/D 영역으로 구성한다. P는 admitted
provider/principal/model/protocol, stable instructions, Tool schemas와 request format이다.
B는 해당 Context View에 묶인 protected work context이며 그 View 안에서 immutable이다.
H는 append-only causal history라서 ordinary composition은 기존 bytes를 rewrite, reorder 또는
retire하지 않는다. D는 invocation마다 다시 만드는 동적 projection이며 이전 D를 다음 요청에
누적하지 않는다. 원본 receipt, Journal과 Artifact는 이 과정에서 복제하거나 수정하지 않는다.

현재 Context View와 dispatch evidence의 `ContextObservation`은 projection 전 공개
item/decoded bytes, projection 후 공개 item/decoded bytes, 최종 serialized envelope bytes와
로컬 input-token estimate를 별도 차원으로 보존한다. before/after 수치는 H 표현의 조립
경계를 관측하며 byte 감소 목표가 아니다. `StablePrefixDigest`는 현재 Codex request의
instructions, Tool schemas와 D/H input을 제외한 request-format fields에 묶이고,
`CacheBindingDigest`는 그 digest와 admitted provider/principal/model/protocol 및
route/capability revision에 묶인다. 동적 projection만 바뀌면 두 binding은 유지되며
compaction generation을 만들지 않는다.

Provider가 보고한 input/cache usage는 dispatch response의 nullable `InvocationUsage`에만
기록한다. 반환되지 않은 dimension은 unknown으로 남고 로컬 estimate나 zero로 채우지 않는다.
공개 byte 감소는 encoded byte, 실제 token 또는 비용 감소율의 증거가 아니다.

현재 `context.update`는 전체 목록을 교체하지 않는다. Agent가 `expected_state_revision`과
decision add/replace/revoke, question add/resolve/reopen 및 observed state, target-specific
verification, unverified, remaining work, pending input, pin, required source의 bounded delta를
보내면 Studio가 현재 head와 accepted-state revision을 함께 CAS한다. 생략한 항목은 유지하고,
내용이 A→B→A로 돌아와도 수락된 delta마다 새 revision을 발급한다. 제안, 수락된 결정,
관측 상태, 검증 결과와 미검증 범위는 서로 다른 범주로 남는다.

Studio는 current state와 #371의 sealed summary/claim/evidence/unverified, durable owner receipt를
기계적으로 골라 non-authoritative bounded Work Trail을 만든다. 같은 제출의 limitation·partial·
omitted 정보는 claim과 함께 유지하고, coverage를 의미적 증명으로 승격하지 않는다. Trail과
#409 retrieval은 새 invocation마다 교체하며 H에 누적하지 않는다. 정확한 공개 원문과 page-out
archive는 공통 `source.read`로 현재 authority와 byte range를 다시 검사해 연다.

ordinary composition 자체는 Paging generation을 바꾸지 않는다. 비교 가능한 catalog
`auto_compact_token_limit`의 token unit과 final-envelope inclusion 근거가 있을 때만 high-water를
사용하고, low-water는 기존 `min(ceil(window/8), 16000)` headroom을 high-water 아래에 한 번
적용한다. 근거가 없으면 automatic Paging을 추측하지 않고 hard admission/park만 사용한다.

prior Run의 H source를 다시 열 때 `PreviousRun`은 후보 lineage일 뿐 권한이 아니다. 현재
work continuation과 origin/current Context View의 exact projection binding, execution scope,
Crew `source.read` authority와 Reviewer isolation을 함께 검증한 경우에만 typed `origin_run`으로
bounded range를 연다. 어느 조건이든 불명확하면 prior bytes를 inline fallback으로도 공개하지
않는다.

## 현재 context admission과 resume

NodeRun 직접 model loop는 #409 retrieval과 #9 high-water/low-water Paging을 같은
`ComposeInvocationContext`/Context head 경계에서 사용한다. 사용자-facing Room dispatch는
여전히 #10/C3이며, 현재 구현 증거는 Room 실행 성공을 뜻하지 않는다.

1. **요청 전 admission:** 정확한 serialized envelope를 기준으로 model context 한도, output/reasoning reserve와 estimator의 불확실성 여유를 함께 검사한다. Context 한도를 넘는 것으로 알려진 요청은 전송하지 않는다. Provider가 실제 한도 초과를 반환해도 같은 envelope의 일반 retry로 반복하지 않는다.
2. **큰 payload의 외부화:** Tool output과 Artifact 본문은 inline budget 안에서만 주입한다. 큰 원본은 durable reference, digest와 exact-open 경로로 보존하고 bounded excerpt와 provenance를 전달한다. Tool call/result identity와 causal group은 유지한다. 원본 없이 조용히 잘라 버리는 truncation으로 해결하지 않는다.
3. **안전한 Paging 또는 park:** 비교 가능한 high-water에 도달하면 oldest completed dispatch-level causal prefix만 제거한다. 현재 state, pending/pin, newest completed group, unresolved call/result와 `effect_unknown`은 보호한다. 완결 group 제거가 없거나 최종 envelope가 줄지 않거나 high-water/hard admission을 만족하지 못하면 park하며 같은 입력의 no-progress attempt를 새 generation으로 반복하지 않는다.
4. **명시적 evidence:** 구성 실패는 `parked`와 `reason: context_capacity_exceeded`로 반환하며 View/route/policy reference, 크기 관측, checkpoint, remaining work와 재개에 필요한 변경을 남긴다. 이는 Node 의미적 failure도, 누적 비용·token budget exhaustion도 아니다. 실제 재개 조건을 충족하지 못하면 `resumable: true`라고 표시하지 않는다.

NodeRun 출처에서는 Flow가 이 evidence를 받아 park/resume를 결정한다. 새 send는 최초 호출,
follow-up, restart/resume와 새 invocation 모두 같은 final-envelope/Paging 검사를 거치며 no-send
reservation을 정산한 뒤 fresh selection을 사용한다. 이미 committed dispatch는 재구성하거나
현재 index를 다시 조회하지 않고 저장된 exact request만 replay한다. accepted-state revision,
Paging generation 또는 head가 response consumption·제출 sealing 전에 바뀌면 stale response는
evidence로 보존하되 Tool이나 final로 소비하지 않는다.

Context 재구성은 미정산 Tool effect를 취소하거나 replay-safe로 승격하지 않는다. `effect_unknown`이 있으면 effect reconciliation이 먼저이며, context 여유가 생겨도 그 제약은 유지된다. private continuation과 native mapping은 최종 retained public history에서 다시 만들며, page-out된 bytes를 재도입하거나 accounting basis가 비교 불가능한 continuation은 재사용하지 않는다.

현재 fixture는 oversized Tool 결과의 원본 재열람, 보호 대상만으로 한도 초과, 반복 generation,
stale candidate/response, 변경 없는 resume 거부, unresolved Tool identity 보존과
Implementer→finalize/Prepare/Gate→별도 Reviewer의 exact candidate/source 읽기를 포함한다.
이는 scripted provider/NodeRun evidence이며 live provider 또는 #10 Room dispatch 증거가 아니다.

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

현재 Codex policy는 admitted catalog의 context window, system reserve와 provider-observed
auto-compact threshold를 사용한다. threshold의 unit이 token이고 inclusion basis가 Studio의
final encoded envelope estimator와 비교 가능할 때만 다음 값을 만든다.

```text
high-water trigger
low-water target
admission reserve
maximum retrieved-context budget
recent suffix budget
```

Provider usage와 local estimate는 서로 다른 관측이다. admission과 Paging은 새 send 직전의
exact serialized envelope에 대한 로컬 estimate를 사용하고 provider usage가 없다고 이를 actual
usage로 부르지 않는다. opaque private continuation이 비교에서 빠지면 automatic Paging은 unavailable이다.

### 보호 대상

다음은 원칙적으로 page-out하지 않는다.

```text
Runtime protocol envelope
Agent identity와 Role Contract
Agent Tool Authority와 Effective Tool Set
현재 Goal / Task / Node 또는 Room request
현재 input Artifact의 identity와 필요한 작업 projection
확정 Decision과 Open Question의 현재 작업 projection
현재 execution control
unresolved ToolCall group
명시적으로 pinned된 segment
최근 대화 suffix
```

이미 구조화된 Goal, Task, Node, Decision과 Artifact를 대화 요약에서 재구성하지 않는다. owner의 exact projection을 protected context로 가져온다.

보호하는 사실과 매 요청에 펼치는 원문 크기는 다르다. 큰 Artifact와 근거 원문은 stable identity/type/digest, 필요한 structured fields와 bounded source range를 주입하고 본문은 exact-open으로 읽을 수 있다. 이 선택은 source-linked projection이며 LLM summary로 원본을 대체하는 것이 아니다.

Role Contract, authority, 현재 요청의 필수 제약과 unresolved Tool group의 control/identity는 크기를 맞추려고 조용히 버리지 않는다. Tool 결과 본문을 외부화해도 group의 call/result 관계와 미정산 상태는 보호한다. 최소 보호 envelope와 reserve만으로 한도를 넘거나 과도한 pin 때문에 안전한 View를 만들 수 없으면 admission을 거부하고 필요한 변경을 기록한다.

### Causal segment

메시지 하나씩 자르지 않고 완결된 causal segment 단위로 page-out한다.

```text
Assistant ToolCall A, B
→ ToolResult A
→ ToolResult B
```

이 묶음은 하나의 segment다. 아직 결과가 없는 ToolCall, orphan result 또는 effect_unknown group은 active Context View에 유지한다.

### Archive Segment

page-out된 범위에는 immutable public `InvocationContent`의 typed range manifest를 남긴다.

```text
segment identity
Project / Lane / Agent Run
predecessor Context View와 Paging generation
portable item start/end
canonical content digest와 encoded byte 수
stable `context-archive-*` source identity
```

Archive는 retired text를 복사한 새 원본 저장소가 아니다. manifest가 가리키는 canonical public
content를 `source.read`가 같은 Run/Lane/Project와 bounded offset/limit로 다시 열며 Reviewer와
foreign Run에는 archive handle을 공개하지 않는다. Project-readable #409 source는 별도 공통
handle로 Reviewer가 다시 읽을 수 있다. raw wire, grant, credential, private reference와 보호-private
material은 archive source가 아니다.

## Atomic publication

컴팩션은 side candidate를 만든 뒤 Context View만 atomic하게 교체한다.

```text
1. current View head, accepted-state revision, history/pending/pin/effect cutoff와 loop fence 고정
2. writer lock 밖에서 page-out candidate와 final portable envelope 생성
3. protected prefix, causal group, high/low-water, hard admission과 private binding 검증
4. 짧은 transaction에서 모든 fence 재검사
5. archive metadata, successor View, generation+1과 head switch를 함께 publish
6. 실패하면 current View와 원본 유지; 같은 attempt identity의 no-progress는 재발행하지 않음
```

컴팩션이 필요한데 안전한 candidate를 만들 수 없다면 oversized provider request를 보내지 않고 해당 Model Invocation admission을 중단한다. 이 실패는 Studio의 context admission evidence로 위 admission 계약처럼 반환하며, 컴팩션 자체에 외부 승인 절차를 추가하지 않는다. 예산·권한·route를 바꾸는 별도 복구 행동은 각 owner의 기존 승인 정책을 따른다.

## Context Resolver

Context Resolver는 Paging의 복구 전용 구성 요소가 아니다. context window에 여유가 있어도 현재 작업의 품질을 높일 관련 근거가 있으면 동작한다. page-out된 Archive Segment뿐 아니라 접근이 허용된 Room/Run 원본, Artifact lineage, Project knowledge와 검증된 작업 학습을 같은 provenance 계약 아래 검색한다. 다른 owner의 정본은 Studio가 복제하거나 수정하지 않고 허용된 read projection으로 소비한다.

Resolver의 authoritative path는 기계적이다. 검색 결과가 필요한지는 현재 작업과의 관련성으로 결정하며 high-water나 compaction generation을 trigger로 사용하지 않는다.

### 후보 검색 우선순위

```text
1. exact reference
   - 현재 실행 요청과 Artifact가 직접 참조한 source

2. Graph and Artifact lineage
   - 현재 input을 만든 결정·실행·대화

3. Room and Agent Lane continuity
   - 같은 Agent의 직전 작업과 shared Board

4. structured metadata
   - Role, file path, Tool, Task key, participant

5. lexical retrieval
   - SQLite FTS / BM25
```

먼저 접근 가능한 corpus를 결정하고 그 안에서만 검색한다.

```text
Agent visibility
∩ Project boundary
∩ Room sharing policy
∩ Reviewer isolation
= searchable segments
```

### 초기 retrieval

초기 Resolver는 다음을 결합한다.

```text
exact reference
Graph/Artifact lineage
SQLite FTS/BM25
token cost
duplication penalty
```

결과는 owner가 발행한 Project-readable projection의 source-linked original segment 또는 독립 검토를 거쳐 Flow가 발행한 lesson의 exact 본문이다. 검색 시점의 즉석 summary로 원문을 대체하지 않으며 lesson은 원 source와 counterevidence를 계속 참조한다.

검색 결과는 기존 활성 문맥과 중복되지 않는 bounded range만 invocation의 untrusted retrieval 영역 D에 넣는다. 첫 호출과 새 후속 호출마다 D를 다시 선정하고 이전 D는 H/Journal에 누적하지 않는다. 최종 serialized request를 다시 측정한 뒤 selected와 actual included range를 구분해 기록한다. 검색·주입 자체는 Context View를 page-out하거나 compaction revision을 만들지 않는다. Provider-private continuation은 retrieval이 포함된 실제 request와의 binding을 별도로 검증한다.

자동 retrieval이 놓친 문맥을 Agent가 직접 찾을 수 있도록 공통 read Tool을 제공할 수 있다.

```text
context.search
source.read
```

Tool도 Agent의 visibility와 Tool Authority를 지킨다. B4의 bounded 원본 열람은 이 전체 hybrid search 구현을 요구하지 않는다.

## 후속 semantic enrichment

초기 현재 계약은 vector dependency 없이 exact/lineage/metadata/FTS로 동작한다. Local embedding, usefulness boost와 생성형 reranking은 별도 비교에서 추가 효과가 확인된 뒤 도입한다.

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
- Goal / Task / Node 또는 승인된 Room request
- Decision / Open Question
- input Artifact references and execution scope

Retrieved Original Context
- selected original ranges와 knowledge Artifact의 source references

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

앞의 세 단계는 retrieval budget 조정이며 compaction이 아니다. 마지막 단계만 Context Pager가 수행하며, high-water 정책과 atomic View publication 계약을 따른다.

Role Contract, Tool authority, 현재 요청의 필수 제약과 unresolved Tool group은 제거하지 않는다. 그래도 envelope가 들어가지 않으면 위 admission 실패 경로를 따른다.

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

Prefix caching은 Studio의 provider/context 최적화다. cache hit 여부가 의미적 결과를 바꾸면 안 된다. 기본 문맥 선별과 검색·주입은 compaction이 아니므로 stable prefix나 cache lineage를 새로 만들지 않고 동적 suffix만 구성한다.

가능한 한 안정된 정보부터 prefix에 둔다.

```text
runtime protocol
Agent and Role Contract
stable Skills
stable Tool schemas
```

다음은 뒤쪽에 둔다.

```text
현재 실행 요청의 input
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

Context Paging도 가능하면 stable prefix를 유지하고 뒤쪽 retrieval/recent 영역만 교체한다. Paging으로 portable projection을 교체하거나 model/provider 또는 prefix digest가 바뀌면 잘못된 native continuation과 cache lineage를 보수적으로 무효화한다. 기본 문맥 선별이나 retrieval 실행만을 이유로 stable prefix나 cache lineage를 교체하지 않는다.

Model Invocation에는 input/cached tokens, cache boundary/key digest와 lineage를 기록해 비용과 효율을 분석할 수 있게 한다.

## 기존 Igor-sir에서 계승할 원칙

- append-only conversation ledger
- 활성 대화는 projection
- 현재 작업에 필요한 기본 문맥만 조립
- context pressure와 무관한 상시 retrieval·주입
- repeatable high-water → low-water compaction
- exact serialized envelope estimation
- causal Tool group 단위 retirement
- unresolved group 보호
- original과 provider-native artifact 보존
- source record range와 provenance
- off-side candidate와 atomic publication
- rollback/recovery 가능한 compaction revision

세 책임은 서로 다른 trigger와 성공 기준을 가진다. 기본 문맥 구성은 반복 입력 감소, retrieval·주입은 관련 근거 활용과 작업 품질, Paging은 context pressure에서의 안전한 View 전환으로 검증한다.

Paging에서 변경하는 부분:

```text
기존: retired transcript를 별도 model이 semantic checkpoint로 요약
신규: retired original을 Archive Segment로 page-out하고 hybrid retrieval로 exact page-in
```

Semantic summary는 선택적 index enrichment일 뿐 Model Invocation admission을 막는 critical path가 아니다.

## System context headroom

일반 역할 설정과 invocation 요청에는 수동 reserve 값이 없다. Crew는 모델·effort와
계정별 catalog observation reference를 immutable route에 고정한다. Studio는 그 관측의
`Window`를 사용하고, 그것이 없으면 관측된 `MaxWindow`를 사용한다. 둘 다 없으면 창을
추정하지 않는다. 둘 다 있을 때 Window가 MaxWindow보다 크면 판정 불가다.

현재 실행 정책은 `reserve = min(ceil(window / 8), 16000)`이다. 1/8은 입력 추정의
불확실성과 다음 응답에 공간을 남기기 위한 로컬 정책 선택이며 provider의 보장이 아니다.
작은 모델에서는 비례해서 줄여 고정 16000 때문에 실행이 막히는 것을 피한다. 128000
이상 창에서는 기존 운영 여유분인 16000을 유지한다. 예를 들어 4096 창은 512를 남긴다.
브라우저는 수동 입력이나 숨은 기본값을 보내지 않으며 별도 manager는 없다.

지원 창은 2부터 2^31 tokens까지다. 2 창의 reserve는 1이며 실제 최소 envelope가
입력 한도를 넘으면 context_capacity_exceeded가 된다. 창 누락·범위 밖·서로 모순되는
관측은 unavailable(판정 불가)이고, 유효 창에서 최종 escaped JSON 추정치가
`window-reserve`와 같으면 허용하며 크면 context_capacity_exceeded다. 기존 framing과
wire byte 한도 검사는 유지한다. EffectiveInputPercent는 필수 근거가 아니며 누락을 채우지 않는다.

Studio의 ContextObservation은 `Policy=codex-serialized-system-reserve`,
`ReserveSource=system_window_eighth_capped_16000`, ContextTokens, ReserveTokens,
EstimatedInputTokens와 EnvelopeBytes를 기존 실행 evidence 경로에 남긴다. 요청의
RouteRevision이 원 catalog observation을 가리킨다. 이것은 원격 max output tokens,
누적 token/cost budget, checkpoint 크기 또는 step cap이 아니다. Private decoded context는
계속 unknown이며 strict budget 보장을 로컬 추정으로 대신하지 않는다.

같은 Run은 고정된 catalog reference를 계속 사용하며 매 전송 전에 freshness·binding과
최종 envelope를 다시 검사한다. 새 관측은 기존 Run의 창을 덮어쓰지 않는다. 만료되거나
누락된 관측으로는 전송하지 않으며 새 설정/새 admission에서 새 관측을 선택해야 한다.
정상 재개도 새 Flow claim/admission과 기존 budget/checkpoint/effect 정산 경계를 따른다.
현재 route 형식 밖의 필드가 있는 실행 snapshot은 변환 없이 거절한다. 기존 admission,
응답과 미정산 effect는 rewrite·초기화하지 않으며 과거 실행 증거는 당시 source와 함께 보존한다.
