# Code structure and complexity policy

> 상태: bootstrap부터 적용하는 repository authority

Igor Theora는 기존 Igor-Thrago에서 나타난 owner 난립과 연속 처리의 과도한 결합을 반복하지 않아야 한다. 이 정책의 목적은 작은 파일을 만드는 것이 아니라, **한 변경과 한 실패가 이해 가능한 책임 범위 안에 머무르게 하는 것**이다.

루트 [`AGENTS.md`](../AGENTS.md)는 모든 작업자가 읽는 짧은 계약이고, 이 문서는 수치·판정·예외의 정본이다.

## 1. 적용 범위

기본 적용 대상:

- 수기로 작성한 production Go source
- Bridge, Flow, Crew, Studio와 Maestro의 내부 package
- executable behavior를 가진 build·migration·code-generation source
- 외부 Plugin Manager와 Host의 production source

별도 취급:

- test source는 같은 구조 원칙을 따르되 파일 크기만 완화한다.
- Markdown과 정적 documentation에는 수치 상한을 적용하지 않는다.
- generated, vendored, fixture와 순수 static data는 좁은 예외가 될 수 있다.

이 정책은 bootstrap에서도 적용한다. 전체 test suite나 CI를 mandatory로 두지 않는 결정은 구조 복잡도 상한을 생략한다는 뜻이 아니다.

## 2. 수치 budget

### 2.1 파일

| 대상 | 권장 상한 | 하드 상한 |
| --- | ---: | ---: |
| 수기 production Go 파일 | 400 logical lines | 600 logical lines |
| 수기 Go test 파일 | 600 logical lines | 900 logical lines |

권장 상한을 넘으면 Reviewer가 다음을 확인한다.

- 파일이 하나의 명확한 책임을 유지하는가
- 분리하면 오히려 causal flow와 탐색성이 나빠지는가
- 다음 기능이 같은 파일에 계속 누적될 가능성이 없는가

하드 상한을 넘는 새 파일은 merge하지 않는다. 기존 파일이 하드 상한을 넘게 되는 변경도 동일하다.

### 2.2 함수와 메서드

| 항목 | 권장 상한 | 하드 상한 |
| --- | ---: | ---: |
| logical lines | 60 | 100 |
| cyclomatic complexity | — | 15 |
| nesting depth | — | 4 |

하드 상한 중 하나라도 넘으면 blocking violation이다.

긴 함수는 다음 책임 중 실제 경계가 있는 곳에서 분리한다.

```text
입력 정규화와 검증
순수 결정 또는 reducer
상태 persistence
provider·filesystem·Git·network 부수효과
result settlement
projection과 presentation
```

단순히 줄 수를 줄이기 위한 forwarding wrapper, 한 번만 호출되는 이름 없는 helper 연쇄와 순차 단계의 무의미한 파일 이동은 해결로 인정하지 않는다.

## 3. Logical line과 complexity 판정

기계적 checker의 기준은 Go parser/AST를 정본으로 한다.

### Logical lines

- declaration의 시작·끝 범위 안에서 빈 줄과 comment-only line을 제외한다.
- 문자열 literal 내부 줄은 source line으로 계산한다.
- 한 줄에 여러 statement를 넣어 line budget을 회피해도 statement/complexity 판정에서 드러나며, Reviewer는 이를 명시적으로 거부한다.

### Cyclomatic complexity

기본값 1에 다음 제어 분기마다 1을 더한다.

- `if`
- `for`와 `range`
- non-default `case`와 type-switch clause
- `&&`와 `||`의 독립 조건
- recovery 또는 outcome을 갈라놓는 명시적 branch

checker는 실제 계산·상한·discovery·예외 규칙 material의 SHA-256 `policy_digest`를 출력한다. 고정 계약 revision은 두지 않으며, 기준을 바꿔도 기존 결과를 조용히 재해석하지 않는다.

### Nesting depth

함수 body 안에서 다음 block의 최대 중첩을 계산한다.

- conditional
- loop
- switch/select clause
- function literal

단순 lexical block으로 숫자를 속이지 않는다. early return, typed dispatch와 책임 분리를 우선한다.

## 4. 수치보다 우선하는 구조 불변

### 4.1 한 lifecycle, 한 writer

아래는 현재 소유권 배치다. 정식 책임 재배치는 [AGENTS의 공통 판단 원칙과 변경 기준](../AGENTS.md#현재-소유권-배치와-변경-기준)을 따른다. 새 owner의 호출·정산 경로와 이전 writer 제거를 함께 검토하며, 기존 이름·배치와의 차이 자체를 위반으로 판정하지 않는다.

- Flow만 Goal·Task·Graph·Node·Edge·NodeRun lifecycle을 쓴다.
- Crew만 Agent·Role Contract·Skill·Tool Authority 정본을 쓴다.
- Studio만 Room·Agent Lane·Context View·Model Invocation 정본을 쓴다.
- Maestro만 Bridge process lifecycle과 exceptional incident orchestration을 지휘한다.

다른 owner의 table이나 store를 직접 수정하거나 책임 공백·중복 writer를 만드는 코드는 파일 크기와 무관하게 blocking violation이다. 연결은 command, query, result, receipt와 projection으로 한다. 문서의 owner 이름만 바꾸고 호출부·정산을 누락한 변경은 정식 책임 이전으로 인정하지 않는다.

### 4.2 결정과 실행 분리

다음은 가능한 한 별도 책임으로 유지한다.

```text
무엇을 할지 결정
현재 상태를 영속화
외부 effect 실행
effect 결과를 정산
사용자에게 표시
```

특히 provider retry, NodeRun continuation, Graph ready 계산과 integration admission은 부수효과 없는 결정 seam을 먼저 갖는다. Adapter나 executor가 각자 숨은 retry 정책을 소유하지 않는다.

### 4.3 Aggregate 크기 제한

다음 징후는 god object로 취급한다.

- 하나의 객체가 Flow와 Studio lifecycle을 동시에 변경한다.
- composition root가 실제 domain decision까지 수행한다.
- 한 manager가 provider, Room, Tool, Graph, worktree와 merge를 모두 안다.
- 정상 동작 한 번을 변경하려면 여러 owner 상태를 수동으로 맞춰야 한다.
- restart recovery가 여러 subsystem row를 일괄 terminal 처리한다.

이 경우 단순 파일 분할이 아니라 owner와 command/result 경계를 다시 설계한다.

### 4.4 잡동사니 package 금지

다음 이름은 그 자체로 금지하지 않지만, 명확한 단일 도메인 의미가 없으면 새 코드를 넣지 않는다.

```text
common
utils
helpers
manager
misc
shared
```

공유 여부가 아니라 책임의 의미를 package 이름으로 표현한다.

## 5. 파일 분리 기준

좋은 분리:

- 별도의 domain concept
- 순수 policy와 effect adapter
- persistence와 projection
- provider별 protocol adapter
- Graph node executor 종류
- 읽기 모델과 command 처리

나쁜 분리:

- `foo_part1.go`, `foo_part2.go`
- 한 함수를 line budget만 맞추려고 순서대로 잘라낸 파일
- state를 공유하는 작은 method를 여러 package에 흩뿌림
- 모든 호출을 그대로 전달하는 wrapper 계층
- 이름만 다른 manager를 연속으로 배치

파일 수보다 **변경 이유의 수**를 줄이는 것을 우선한다.

## 6. 기존 over-limit 코드 처리

새 greenfield code는 처음부터 하드 상한을 지킨다. 이후 historical code가 상한을 넘는 경우:

- 해당 파일에 unrelated 기능을 추가하지 않는다.
- 버그 수정처럼 즉시 필요한 좁은 변경은 전체 rewrite 없이 허용할 수 있지만, line·complexity를 더 악화시키지 않는다.
- 기능 추가가 필요하면 먼저 책임 추출 Task를 만들거나 같은 변경에서 분리한다.
- 단순 formatting으로 logical line 계산을 속이지 않는다.

## 7. 예외

자동 허용 가능한 예외:

- 표준 generated-code header가 있는 생성 결과
- vendored third-party source
- executable branch가 없는 큰 static catalog/schema/data
- test corpus와 fixture

수동 예외가 필요한 production logic은 다음을 모두 남겨야 한다.

```text
관련 Goal/Task 또는 GitHub Issue
상한을 넘겨야 하는 구체적 이유
대체 구조를 사용하지 않은 이유
예외 범위
제거 또는 재검토 조건
```

`complexity exception`이라는 문구만 적는 것은 유효하지 않다. Reviewer는 예외가 실제 단일 책임인지 확인하고, 자동 merge 기록에 예외 reference를 남긴다.

## 8. 역할별 책임

### Planner

- Task를 file-count가 아니라 owner와 visible behavior 단위로 나눈다.
- 한 Task가 Flow, Crew와 Studio의 핵심 lifecycle을 동시에 재설계하지 않게 한다.
- 예상되는 하드 상한 위반을 후속 cleanup으로 미루지 않는다.

### Implementer와 Fixer

- 관련 policy와 owner 문서를 먼저 읽는다.
- 구현 뒤 변경 파일의 budget과 responsibility를 확인한다.
- gate를 통과시키기 위해 의미 없는 wrapper나 파일만 추가하지 않는다.
- 이미 over-limit인 영역을 발견하면 현재 Task에 직접 필요한 조치와 별도 구조 Task를 구분한다.

### Reviewer

다음은 blocking finding이다.

- 하드 상한 위반
- lifecycle writer 중복
- cross-subsystem direct store/table mutation
- composition root 또는 manager에 domain responsibility 집중
- 결정·persistence·effect·presentation의 과도한 결합
- 숫자를 맞추기 위한 무의미한 분할
- 기존 over-limit 파일에 책임 추가
- 근거 없는 production exception
- 개발 완료 전 내부 계약 revision·버전별 호환 분기·migration의 불필요한 유지 또는 추가 ([단일 계약 원칙](../AGENTS.md#개발-완료-전-단일-계약))

권장 상한 초과는 자동 blocker가 아니지만, 분리하지 않는 이유가 diff와 책임에서 납득되어야 한다.

## 9. 기계적 gate

첫 source milestone M1 / B0에서 Go AST 기반 checker를 제공한다. M1-T01–T04는 discovery·metric·exception을 순차 구현하고, M1-T05는 CLI를 완성한다. 최소 출력:

```text
file path
logical lines
function name
function logical lines
cyclomatic complexity
nesting depth
soft warning / hard violation
exception reference
policy revision
```

원칙:

- 결과는 같은 source와 policy revision에서 결정적이다.
- source discovery는 `.git/**`, 검사 root가 아닌 디렉터리 중 `.git` 항목(파일 또는 디렉터리)이 있는 디렉터리 아래 전체(다른 저장소·추가 worktree·submodule), 검사 root 바로 아래의 로컬 자료 예약 영역인 `.relay/**`(Auto Relay 실행 자료), `.theora/**`(Theora 실행·작업 자료)를 제외하며 production source를 이 예약 영역에 배치하지 않는다. `.gitignore`나 넓은 임시 디렉터리 이름을 암묵적으로 적용하지 않는다.
- 검사 대상 `.go` file alias의 canonical target이 root 밖이거나 제외된 root `.relay/**` 또는 `.theora/**` 안이면 discovery failure로 거부한다. 일반 in-root alias와 중첩 `.relay`·`.theora` target은 허용한다. 예약 영역 자체를 검사 root로 지정하면 그 아래의 source는 정상 검사한다.
- generated/vendor/fixture 판정은 명시적이고 감사 가능하다.
- parse failure를 clean으로 취급하지 않는다.
- hard violation이 있으면 bootstrap integration을 막는다.
- soft warning은 Reviewer 입력에 포함한다.
- checker 자체도 같은 구조 정책을 따른다.

## 10. Bootstrap integration

초기 merge admission은 다음과 같다.

```text
independent Reviewer pass
+ structural complexity gate pass
+ reviewed exact tree identity
+ expected base/head
+ non-force integration
+ target ref confirmation
```

전체 test suite, CI, lint와 별도 acceptance engine은 여전히 mandatory가 아니다. 구조 gate는 품질 평가 전반을 대신하지 않으며, 새 실행 코어의 복잡도가 초기에 굳는 것을 막는 좁은 하드 제약이다.

T05 이전 큐 구간인 M1-T01–T04 및 보완 M1-T07에서는 [`AGENTS.md`](../AGENTS.md)의 동일한 수치 상한·소유권·분리 기준을 Implementer와 독립 Reviewer가 직접 검사하고 근거를 남긴다. 구조 기준은 완화하지 않으며, 아직 구현하지 않은 metric을 자동 검증했다고 주장하지 않는다. 이미 구현된 metric은 보조 검증에도 사용하며, 알려진 hard violation을 후속 gate 공개 Task로 미루지 않는다. M1-T05 자체의 integration부터 이번 tree로 build한 checker binary를 직접 실행해 hard violation 없음도 확인한다. M1-T06은 이 seam을 공개하는 Task이며 기계적 gate 적용을 그때까지 미루는 근거가 아니다.

## 11. 정책 변경

상한과 계산법은 경험에 따라 바뀔 수 있지만 다음을 지킨다.

- 개발 완료 전에는 현재 policy와 구현을 함께 수정하고 Git commit으로 변경을 추적한다. 새 내부 계약 revision, 이전 정책 실행 분기 또는 migration을 만드는 방식으로 변경하지 않는다. [저장소 단일 계약 원칙](../AGENTS.md#개발-완료-전-단일-계약)을 따른다.
- 이미 완료된 review 결과를 새 기준으로 소급해 성공·실패로 재분류하지 않는다.
- 완화는 실제 반복 evidence와 구조적 이유가 있어야 한다.
- 특정 큰 파일 하나를 통과시키기 위해 전역 상한을 올리지 않는다.
- Improvement Analyst는 변경 Proposal을 만들 수 있지만 정책을 직접 수정하지 않는다.
