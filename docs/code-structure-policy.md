# Code structure and complexity policy

이 문서는 DESIGN §3의 부속 정본으로 구조 측정·판정·예외 계약을 정한다. 목적은 작은 파일 자체가 아니라 **한 변경과 한 실패가 이해 가능한 책임 범위 안에 머무르게 하는 것**이다. 파일·함수 상한 수치는 [DESIGN §3.1](core/design/03-budgets.md#31-코드-규모)에만 둔다.

## 1. 적용 범위

구조 검사기는 검사 root 아래 Go source를 대상으로 한다. 수기 production과 executable behavior를 가진 build·code-generation source에도 같은 원칙을 적용한다. Go test는 파일 크기만 완화하고 함수·복잡도·중첩 기준은 production과 같다. Markdown·정적 documentation에는 수치 상한을 적용하지 않는다. generated·vendor·fixture·순수 static data의 좁은 예외는 §7을 따른다.

## 2. 수치 budget과 분리

수치는 DESIGN §3.1을 따른다. 권장 상한을 넘으면 reviewer는 파일이 하나의 명확한 책임인지, 분리가 오히려 인과 흐름·탐색성을 해치는지, 다음 기능이 같은 파일에 계속 누적될지를 본다. 하드 상한 중 하나라도 넘으면 blocking이다. 새 파일뿐 아니라 기존 파일이 상한을 넘게 되는 변경도 같다. 수동 예외는 §7의 정확한 대상에만 적용한다.

긴 함수는 입력 정규화·검증, 순수 결정, 상태 저장, provider·filesystem·Git·network effect, 결과 반영, projection·presentation 같은 실제 책임 경계에서 나눈다. 줄 수만 줄이는 forwarding wrapper, 한 번만 호출되는 무의미한 함수 연쇄, 순차 단계의 파일 이동은 해결이 아니다.

## 3. Logical line과 complexity 판정

Go token과 parser/AST를 정본으로 하며 구현은 `internal/structurecheck/metrics.go`·`complexity.go`다.

### Logical lines

- 파일은 package·import·declaration을 포함하여 comment가 아닌 Go token이 있는 서로 다른 물리 줄 수다. 빈 줄·comment-only 줄은 제외하고 코드와 주석이 함께 있는 줄은 센다.
- 여러 줄 문자열 literal이 덮는 줄은 비었거나 주석처럼 보여도 센다.
- 함수·메서드는 선언 시작부터 body 끝까지 같은 규칙으로 센다. 함수 리터럴도 별도 record를 만들고 enclosing symbol·물리 위치로 안정된 identity를 부여한다.
- 한 줄에 여러 statement를 넣어도 한 logical line이지만 reviewer는 packing으로 budget을 회피하는 변경을 거부한다.

### Cyclomatic complexity

각 함수·메서드·함수 리터럴은 기본값 1에서 시작한다. `if`, `for`·`range`, non-default expression/type-switch `case`, non-default `select` communication clause, `&&`·`||` 각각에 1을 더한다. `switch`·`select` 자체, `default`·`else`·`break`·`continue`는 별도 가산하지 않는다. 중첩 함수 리터럴 내부 분기는 그 리터럴에만 귀속하여 바깥 함수에 중복 합산하지 않는다. AST에 드러나지 않는 의미상의 결정 분기는 reviewer가 판단한다.

### Nesting depth

함수 body의 root depth는 0이다. `if`·`else` body, `for`·`range`, switch/type-switch `case`, select communication clause, 함수 리터럴에 진입할 때 깊이를 하나 더한다. `else if`는 같은 level의 다음 `if`이고 switch/select container와 clause를 이중 계산하지 않는다. 보통 lexical block은 세지 않는다. 함수 리터럴은 바깥 함수에서 한 중첩 construct로 보되 자체 metric은 새 root에서 계산한다. early return·typed dispatch·책임 분리를 우선하고 숫자를 속이는 block을 만들지 않는다.

## 4. 수치보다 우선하는 구조 불변

### 4.1 한 lifecycle, 한 writer

Task 상태 전이는 `core/graph` 순수 함수와 이를 적용하는 `core/store` 한 메서드가 소유한다 (DESIGN §3.2). 다른 컴포넌트가 table을 직접 고치거나 중복 writer를 만드는 것은 파일 크기와 무관하게 blocking이다. 책임 이전은 호출부·결과 반영·이전 writer 제거를 함께 검토한다. 이름·파일만 바꾸는 것으로 책임이 옮겨지지 않는다.

### 4.2 결정과 실행 분리

무엇을 할지 결정, 상태 저장, 외부 effect 실행, 결과 반영, 사용자 표시는 가능한 한 별도 책임으로 유지한다. provider retry·ready 계산·통합 진입 판정은 부수효과 없는 결정 경계를 먼저 갖는다. adapter나 executor가 숨은 retry 정책을 각자 소유하지 않는다. 결정이 순수하면 실패 정책을 실제 process·network 없이 검사할 수 있다.

### 4.3 Aggregate 크기 제한

composition root가 domain decision까지 수행하거나, 한 객체가 provider·tool·graph·worktree·merge를 모두 소유하거나, 한 동작에 여러 소유자의 상태를 수동으로 맞춰야 하면 단순 파일 분할이 아니라 소유권·호출·결과 경계를 다시 본다. 재시작 초기화가 무관한 subsystem 행을 일괄 종료하는 구조도 같은 징후다.

### 4.4 잡동사니 package 금지

공유 여부가 아니라 책임 의미로 package 이름을 정한다. 식별자·파일명의 금지 어휘는 DESIGN §3.2를 따른다. 명확한 단일 도메인 의미 없는 잡동사니 package에 새 코드를 넣지 않는다.

## 5. 파일 분리 기준

좋은 분리:

- 별도의 domain concept
- 순수 policy와 effect adapter
- persistence와 projection
- provider별 protocol adapter
- Task 실행 단계
- 읽기 모델과 command 처리

나쁜 분리:

- `foo_part1.go`, `foo_part2.go`
- 한 함수를 line budget만 맞추려고 순서대로 잘라낸 파일
- state를 공유하는 작은 method를 여러 package에 흩뿌림
- 모든 호출을 그대로 전달하는 wrapper 계층
- 이름만 다른 소유자를 연속으로 배치

파일 수보다 **변경 이유의 수**를 줄이는 것을 우선한다.

기능 하나를 더하거나 고치는 변경은 그 기능 파일만 고친다. 기능마다 고쳐야 하는 중앙 목록은 측정으로 효과가 확인된 것부터 기능 등록으로 바꾼다. 묶음은 조각을 이름순으로 이어 붙인 한 원문이다(DESIGN §18.1).

## 6. 이미 상한을 넘은 코드

새 코드는 처음부터 하드 상한을 지킨다. 상한을 넘은 파일을 다룰 때:

- 해당 파일에 unrelated 기능을 추가하지 않는다.
- 버그 수정처럼 즉시 필요한 좁은 변경은 전체 rewrite 없이 허용할 수 있지만, line·complexity를 더 악화시키지 않는다. 기계적 하드 판정은 §7의 유효한 예외 없이 면제되지 않는다.
- 기능 추가가 필요하면 먼저 책임 추출 Task를 만들거나 같은 변경에서 분리한다.
- 단순 formatting으로 logical line 계산을 속이지 않는다.

## 7. 예외

자동 예외는 다음 셋뿐이다.

| kind | 판정 |
| --- | --- |
| `generated` | package 선언 앞의 표준 `// Code generated … DO NOT EDIT.` header |
| `vendor` | root 상대 경로의 정확한 `vendor` segment |
| `fixture` | root 상대 경로의 정확한 `testdata` segment |

자동 분류된 파일은 parse·metric 없이 exception inventory에 경로·kind·근거를 남긴다. `fixtures`·`samples`·`data` 같은 이름이나 branch 없는 큰 catalog를 자동 예외로 보지 않는다. path/header 읽기·판정 실패는 예외로 추정하지 않고 fail closed한다. 포맷 검사는 metric 예외와 독립적이다.

수동 예외는 root의 선택적 `structure-exceptions.json` 하나로 선언한다. source comment·CLI flag·directory glob로 우회하지 않는다. manifest는 현재 `policy_digest`와 `entries`를 가지며 모르는 키·중복 JSON 키·여러 JSON 값·잘못된 형식은 거부한다. 파일이 없으면 수동 예외가 없는 것이다. manifest symlink도 root 밖으로 나갈 수 없다.

각 entry의 계약:

- `path`는 root 상대 slash 형식의 정확한 Go 파일 경로다. directory·glob를 받지 않는다.
- `metrics`는 `file.logical_lines`·`function.logical_lines`·`function.cyclomatic_complexity`·`function.nesting_depth` 중 적용할 항목을 열거한다. blanket 예외는 없다.
- 함수 metric에는 정확한 이름 있는 함수·메서드 `symbol`이 필요하다. 파일 metric에는 symbol을 쓰지 않고 함수 리터럴 identity는 예외 대상으로 삼지 않는다.
- `kind: fixture`·`static_data`는 `reason`·`review_when`, `production`은 `issue`·`reason`·`alternatives`·`review_when`이 필수다. production kind는 테스트에 적용하지 않는다. `static_data`에 함수 선언·함수 리터럴·제어 분기가 있으면 거부한다.
- digest 불일치·중복 대상·없는 경로·kind 불일치·모르는 metric·더 이상 finding에 대응하지 않는 낡은 항목은 blocking이다. 자동 분류 항목을 manifest에 중복 선언하지 않는다.
- 수동 예외는 정상 parse·측정 후 지정한 path·named symbol·metric의 finding에만 적용한다. 원래 측정값·finding·exception reference는 숨기지 않는다. 지정하지 않은 다른 hard finding과 parse·포맷 실패는 계속 막는다.

문구만 `complexity exception`이라고 적는 것은 유효하지 않다. reviewer는 실제 단일 책임과 대체 구조를 쓰지 않은 이유, 재검토 조건을 확인한다. 예외는 측정을 지우는 수단이 아니라 검토 범위를 정확히 기록하는 수단이다.

## 8. 역할별 책임

### 설계자

- Task를 file-count가 아니라 owner와 visible behavior 단위로 나눈다.
- 한 Task가 여러 핵심 lifecycle을 동시에 재설계하지 않게 한다.
- 예상되는 하드 상한 위반을 후속 cleanup으로 미루지 않는다.

### Implementer

- 관련 policy와 owner 문서를 먼저 읽는다.
- 구현 뒤 변경 파일의 budget과 responsibility를 확인한다.
- gate를 통과시키기 위해 의미 없는 wrapper나 파일만 추가하지 않는다.
- 이미 over-limit인 영역을 발견하면 현재 Task에 직접 필요한 조치와 별도 구조 Task를 구분한다.

### Reviewer

다음은 blocking finding이다.

- 하드 상한 위반
- lifecycle writer 중복
- 다른 컴포넌트의 직접 store/table 변경
- composition root에 domain responsibility 집중
- 결정·persistence·effect·presentation의 과도한 결합
- 숫자를 맞추기 위한 무의미한 분할
- 기존 over-limit 파일에 책임 추가
- 근거 없는 production exception
- 개발 완료 전 내부 계약 revision·버전별 호환 분기·migration의 불필요한 유지 또는 추가 (DESIGN §0)

권장 상한 초과는 자동 blocker가 아니지만, 분리하지 않는 이유가 diff와 책임에서 납득되어야 한다.

## 9. 기계적 gate

CLI는 `cmd/structurecheck`, 구현은 `internal/structurecheck`다. `-root`(기본 `.`)·`-files`만 제공하고 위치 인자는 invocation 실패다. `-files`는 파일별 측정 출력만 바꾸며 기준·판정·exit에는 영향이 없다. 검사는 읽기 전용이고 stdout에는 canonical JSON 하나, 진단은 stderr로 분리한다.

### Source discovery

- root 아래 regular `.go`를 재귀적으로 찾는다. build tag·OS·architecture suffix와 무관하게 검사한다.
- `.git/**`, root가 아닌 디렉터리 중 `.git` 항목(파일 또는 디렉터리)이 있는 디렉터리 아래 전체, root 바로 아래 로컬 자료 예약 영역 `.relay/**`·`.theora/**`를 제외한다. 이 예약 영역에는 production source를 배치하지 않는다. `.gitignore`·hidden directory·넓은 임시 이름을 암묵적 제외로 쓰지 않는다.
- directory symlink는 따라가지 않는다. 파일 alias의 canonical target이 root 밖 또는 제외된 root `.relay`·`.theora` 안이면 discovery failure다. 일반 in-root alias와 중첩 `.relay`·`.theora` target은 허용한다. 예약 영역 자체를 root로 지정하면 그 안 source는 검사한다.
- parse 실패를 clean으로 보지 않고 다른 파일은 가능한 범위에서 계속 분석한다. `go/format`한 바이트와 원문이 다르면 hard finding으로 남기고 metric도 유지한다. 포맷을 자동 수정하지 않는다.

### 판정과 출력

직접 실행한 checker binary의 exit 계약은 다음과 같다. 실패 전까지 수집한 측정·finding·예외는 판정 실패에도 버리지 않는다.

| exit | 뜻 |
| ---: | --- |
| 0 | 판정 완료, 예외 아닌 hard finding 없음. soft warning은 있어도 된다. |
| 1 | parse·포맷·예외 아닌 hard metric·의미상 무효 또는 낡은 예외 항목 같은 source/policy 위반. |
| 2 | invocation·root/source discovery·manifest 읽기/JSON 형식·내부 실패로 판정 미완료. |

우선순위는 `2 > 1 > 0`이다. `go run`은 자식 exit 1과 2를 그대로 전달하지 않으므로 이를 구분하는 호출자는 직접 binary를 쓴다. 저장소 Task gate는 `go run ./cmd/structurecheck -root .`의 0/비0만 본다. hard 위반(포맷 포함)은 Task gate를 막는다. soft warning은 reviewer가 책임 경계를 판단할 입력이며 checker 자체에도 같은 구조 정책을 적용한다.

JSON top-level은 `policy_digest`·`root`·`summary`·`findings`·`exceptions`·`errors`이고 `files`는 `-files`일 때만 있다. 경로는 root 상대 slash이며 root는 `.`이다. 빈 collection은 `[]`, 파일·함수·finding·예외는 안정 정렬한다. UTF-8·LF로 출력하고 시각·호스트·절대 경로·벽시계 duration을 넣지 않는다. 같은 source·manifest·정책 material은 같은 stdout 바이트와 exit를 만든다.

`policy_digest`는 embed한 정책 소스 아홉 개(`automatic.go`·`check.go`·`complexity.go`·`discovery.go`·`exceptions.go`·`manifest.go`·`manifest_json.go`·`metrics.go`·`parse.go`)를 파일명순으로 정렬하여 `이름 + NUL + CRLF를 LF로 정규화한 소스 + NUL`을 이어 붙인 SHA-256 lowercase hex다. 별도 revision 번호나 digest별 실행 분기는 없다. 보고서 표현·테스트는 측정 정책 material에 넣지 않는다.

## 11. 정책 변경

상한과 계산법은 경험에 따라 바뀔 수 있지만 다음을 지킨다.

- 개발 완료 전에는 현재 policy와 구현을 함께 수정하고 Git commit으로 변경을 추적한다. 새 내부 계약 revision, 이전 정책 실행 분기 또는 migration을 만드는 방식으로 변경하지 않는다 (DESIGN §0).
- 이미 완료된 review 결과를 새 기준으로 소급해 성공·실패로 재분류하지 않는다.
- 완화는 실제 반복 evidence와 구조적 이유가 있어야 한다.
- 특정 큰 파일 하나를 통과시키기 위해 전역 상한을 올리지 않는다.

구조 gate는 동작 검사·독립 리뷰를 대신하지 않는 좁은 하드 제약이다.
