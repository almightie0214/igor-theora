# M1 — B0 Repository authority와 structural complexity gate

> 상태: implementation-ready (`M1`, Roadmap `B0`)
>
> 추적: [Roadmap #1](https://github.com/almightie0214/igor-theora/issues/1), [Issue #15](https://github.com/almightie0214/igor-theora/issues/15)
>
> 선행 milestone: 없음
>
> 후속 milestone: B1 process skeleton

## 1. Goal

B1의 product runtime source가 생기기 전에 Igor Theora repository의 구조 정책을 기계적으로 집행하는 최소 Go checker를 만든다.

완료 시 repository root에서 하나의 안정된 command로 다음을 확인할 수 있어야 한다.

```text
source discovery와 parse
→ file/function logical lines
→ cyclomatic complexity와 nesting depth
→ exception 검증
→ deterministic report
→ hard violation이면 nonzero exit
```

이 milestone은 [`code-structure-policy.md`](../code-structure-policy.md)의 수치·예외 정책을 실행 가능한 gate로 옮긴다. lifecycle owner 중복, cross-subsystem direct write, god object와 의미 없는 파일 분할은 수치 checker가 해결했다고 주장하지 않으며 독립 Reviewer의 blocking 항목으로 남긴다.

## 2. B0와 B1의 경계

B0가 만드는 production code는 structural checker뿐이다.

- B0는 module path `github.com/almightie0214/igor-theora`의 `go.mod`를 만들고 checker command와 내부 분석 package를 추가한다.
- B1은 같은 module에 `maestro`와 `bridge` binary, process wiring과 Flow/Crew/Studio boundary skeleton을 추가한다.
- B0는 Bridge, Flow, Crew, Studio, Maestro의 runtime package나 placeholder interface를 미리 만들지 않는다.
- B0는 external Auto Relay source를 수정하지 않는다. Auto Relay는 B0 command의 stdout, stderr와 exit status를 그대로 capture할 수 있으면 충분하다.
- reviewed tree identity binding과 automatic integration admission은 B6의 책임이다. B0는 그 입력으로 사용할 결정적 결과만 제공한다.

따라서 Roadmap과 Issues #15/#2에 함께 적힌 “Go module”은 B0가 최초 module을 만들고 B1이 product binary layout을 완성하는 것으로 해석한다.

## 3. Stable command contract

Repository root에서 checker를 task tmp에 build한 뒤 **그 binary를 직접 실행**하는 것을 자동화의 정식 seam으로 제공한다.

```text
go build -o <task-tmp>/structurecheck[.exe] ./cmd/structurecheck
<task-tmp>/structurecheck[.exe] -root .
```

`[.exe]`는 Windows에서만 붙는 suffix다. Build가 성공한 경우에만 이번 build의 binary를 실행한다. Build 실패는 checker 판정과 구분되는 gate 준비 실패이며 merge를 차단한다. 이전 binary로 fallback하지 않는다.

`go run ./cmd/structurecheck -root .`는 사람의 간편 확인용으로 사용할 수 있지만 정식 exit-code interface가 아니다. `go run`은 child binary의 exit status를 그대로 전달하지 않으므로 exit `1`과 `2`를 구별하는 Relay와 test는 direct binary를 사용한다. 아래 exit contract는 checker binary에 적용된다.

- `-root` 기본값은 현재 directory다. 출력에는 absolute root를 넣지 않고 `.` 기준 slash-normalized relative path만 쓴다.
- threshold나 ignore rule을 바꾸는 CLI flag는 제공하지 않는다. 호출자가 gate를 약화할 수 없어야 한다.
- stdout에는 canonical JSON document 하나만 쓰고 diagnostic은 stderr로 분리한다.
- 정상 report는 BOM 없는 UTF-8과 LF newline을 사용한다.

Exit contract:

| code | 의미 |
| ---: | --- |
| `0` | hard violation 없음. soft warning은 있을 수 있다. |
| `1` | parse failure, exception되지 않은 hard metric violation, semantic하게 무효·stale인 exception entry 등 source/policy violation이 있다. |
| `2` | 잘못된 invocation, root/manifest 읽기 실패, manifest JSON decode·지원하지 않는 schema 또는 checker internal failure로 판정을 완료하지 못했다. |

어떤 실패도 clean 결과로 바꾸지 않는다. 가능한 경우 exit `2`도 JSON error envelope를 남기며, 최소한 stderr에 실패 경계를 표시한다.

여러 종류의 결과가 동시에 수집되면 exit 우선순위는 `2 > 1 > 0`이다.

- 판정을 완결하지 못한 operational/config/internal failure가 하나라도 있으면 이미 수집한 hard finding의 존재와 무관하게 `2`다.
- 판정이 완결됐고 exception되지 않은 hard finding이 하나라도 있으면 `1`이다.
- 판정이 완결됐고 soft warning만 있거나 finding이 없으면 `0`이다.

Exit 선택은 report 내용을 줄이지 않는다. Checker는 실패 전까지 수집한 file, finding과 exception inventory를 모두 보존한다.

## 4. Source set과 분류

### 4.1 Discovery

Checker는 `-root` 아래 regular `.go` 파일을 재귀적으로 찾는다.

- `.git/**`는 source tree가 아니므로 discovery에서 제외한다.
- 검사 root 바로 아래 `.relay/**`는 managed Agent Run의 과거 source 복사본과 실행 evidence 영역으로 예약하여 discovery에서 제외하고 production source를 배치하지 않는다. 중첩된 `.relay` 이름은 자동 제외하지 않는다.
- directory symlink를 따라가지 않는다. file symlink는 canonical target이 root 밖이거나 제외된 root `.relay/**` 안이면 fail closed한다. 일반 in-root file alias와 중첩 `.relay` target은 허용한다.
- build tag, OS 또는 architecture suffix와 무관하게 모든 Go source를 검사한다. 현재 host에서 build되지 않는 파일도 구조 정책을 피할 수 없다.
- `_test.go`는 test source로 분류하고 완화된 file limit만 적용한다. 함수 limit, complexity와 nesting limit은 production과 같다.
- `.gitignore`를 discovery 규칙으로 해석하지 않으며 hidden directory, `tmp`, `build` 또는 임의 이름을 자동 ignore하지 않는다.
- 발견한 path는 slash-normalized relative path로 정렬한 뒤 분석한다.

### 4.2 자동 exception 분류

다음만 path/header로 자동 분류할 수 있다.

| kind | 판정 |
| --- | --- |
| `generated` | Go 표준 `Code generated … DO NOT EDIT.` header가 package declaration 앞에 존재한다. |
| `vendor` | relative path에 정확한 `vendor` segment가 있다. |
| `fixture` | relative path에 정확한 `testdata` segment가 있다. |

자동 exception으로 분류된 파일은 Go parse와 metric 계산 대상에서 제외하고 report의 exception inventory에 `path`, `kind`, 판정 근거만 남긴다. 자동 exception은 file 전체에 적용되며 metric finding을 만들지 않는다. `fixtures`, `samples`, `data` 같은 이름은 자동 exception이 아니다.

자동 분류에 필요한 path/header를 읽거나 판정할 수 없으면 exception으로 추정하지 않고 fail closed한다.

자동 exception이 아닌 `.go` 파일은 먼저 parse한다. parse failure는 `parse` hard finding이며 다른 파일의 분석을 가능한 범위에서 계속한다.

## 5. Policy material digest

모든 report는 실제 정책 material의 SHA-256인 `policy_digest`를 포함한다. `internal/structurecheck/policy.go`는 automatic.go, check.go, complexity.go, discovery.go, exceptions.go, manifest.go, manifest_json.go, metrics.go, parse.go를 빌드에 포함한다. 이 material은 AST logical-line·complexity·nesting 계산, soft/hard bounds, discovery 제외·경로 규칙과 예외 입력·적용 규칙의 실제 구현이다. 파일명을 사전순으로 정렬하고 각 파일의 `이름 + NUL + CRLF를 LF로 정규화한 소스 + NUL`을 연결한 bytes를 SHA-256하여 lowercase hex 64자리로 표시한다. 계산법이나 규칙이 바뀌면 digest도 달라지며, 새 계약 revision이나 과거 digest별 reader는 두지 않는다. 기존 보고서는 원 bytes와 당시 digest를 보존하며 재해석하지 않는다.

### 5.1 Logical lines

텍스트 line 수가 아니라 Go token과 AST source range를 사용한다.

- file logical lines는 package clause, import와 declaration을 포함해 comment가 아닌 Go token이 존재하는 서로 다른 physical line 수다.
- 빈 line과 comment-only line은 제외한다. code와 comment가 함께 있는 line은 한 line으로 센다.
- multi-line string literal이 덮는 각 physical line은 내용이 비어 있거나 comment처럼 보여도 센다.
- 한 line의 여러 statement는 한 logical line으로만 세지만, Reviewer는 packing으로 budget을 피하는 변경을 거부한다.
- named function과 method는 declaration 시작부터 body 끝까지 같은 규칙으로 센다.
- function literal도 별도 function record를 만들고 enclosing symbol과 source position으로 안정된 identity를 부여한다.

Function literal identity는 report 안에서 record와 finding을 연결하기 위한 값일 뿐 수동 `production` exception의 `symbol`로 사용할 수 없다. Hard limit를 넘은 function literal은 named 책임으로 추출하거나 구조를 바꿔야 한다.

### 5.2 Cyclomatic complexity

각 named function, method와 function literal은 base `1`에서 시작하며 다음 AST마다 `1`을 더한다.

- `if`
- `for`, `range`
- non-default expression/type-switch `case`
- non-default `select` communication clause
- `&&`, `||` 각각

`switch`/`select` statement 자체, `default`, `else`, `break`와 `continue`는 별도로 더하지 않는다. nested function literal 내부 branch는 그 literal에 귀속하고 enclosing function에 중복 합산하지 않는다.

복구·outcome 의미가 있지만 위 AST로 드러나지 않는 semantic branch는 Reviewer가 판단한다.

### 5.3 Nesting depth

Function body의 root depth는 `0`이다. 다음 body 또는 clause에 진입할 때 `1`을 더하고 최대값을 기록한다.

- `if`와 `else` body. `else if`는 같은 level의 다음 `if`로 취급한다.
- `for`, `range`
- expression/type switch의 `case` clause
- `select` communication clause
- function literal

`switch`/`select` container와 clause를 이중 계산하지 않고 ordinary lexical block은 세지 않는다. Function literal은 enclosing function에서 한 nested construct로 보되, literal 자체의 metric은 새 function root에서 다시 계산한다.

## 6. Limit과 finding

상한은 [`code-structure-policy.md`](../code-structure-policy.md#2-수치-budget)의 정본과 일치해야 한다.

| metric | soft warning | hard violation |
| --- | ---: | ---: |
| production file logical lines | `> 400` | `> 600` |
| test file logical lines | `> 600` | `> 900` |
| function logical lines | `> 60` | `> 100` |
| cyclomatic complexity | 없음 | `> 15` |
| nesting depth | 없음 | `> 4` |

상한과 같은 값은 통과하며 상한을 초과할 때만 finding이다. Hard limit를 초과한 metric은 soft finding을 중복 생성하지 않고 hard finding 하나로 나타낸다.

Soft warning은 기계적 merge 차단 조건이 아니다. Reviewer는 해당 파일·함수가 단일 책임을 유지하는지와 분리 비용을 검토하고, 통과시키는 경우 warning identity와 유지 근거를 review finding 또는 structured review result에 남긴다. 이 판단은 canonical report에서 warning을 제거하지 않는다.

각 finding은 최소한 다음을 가진다.

```text
path
source position
function identity (file finding이면 없음)
metric
observed value
soft/hard limit
severity
exception status/reference
policy revision
```

## 7. 수동 exception contract

자동 exception 밖의 예외는 repository root의 선택적 `structure-exceptions.json`으로만 선언한다. CLI flag, source comment 또는 directory glob로 우회하지 않는다.

```json
{
  "policy_digest": "<현재 checker가 출력한 64자리 SHA-256>",
  "entries": [
    {
      "path": "internal/example/catalog.go",
      "kind": "static_data",
      "metrics": ["file.logical_lines"],
      "reason": "branch 없는 정적 protocol catalog",
      "review_when": "catalog generator가 도입될 때"
    },
    {
      "path": "internal/example/legacy.go",
      "symbol": "runCandidate",
      "kind": "production",
      "metrics": ["function.cyclomatic_complexity"],
      "issue": "#123",
      "reason": "구체적인 유지 이유",
      "alternatives": "대체 구조를 쓰지 않은 이유",
      "review_when": "제거 또는 재검토 조건"
    }
  ]
}
```

규칙:

- `path`는 root-relative exact file path만 허용한다. directory와 glob exception은 거부한다.
- `metrics`는 실제 metric key를 열거한다. blanket exception은 허용하지 않는다.
- Function metric exception에는 report가 사용하는 exact named function 또는 method `symbol` identity가 필요하다. File metric entry에는 `symbol`을 쓰지 않으며 function literal identity는 `production` exception target으로 거부한다.
- `fixture`와 `static_data`에는 `reason`, `review_when`이 필요하다.
- `static_data` file에 function declaration, function literal 또는 control-flow branch가 있으면 exception을 거부한다.
- `production`에는 `issue`, `reason`, `alternatives`, `review_when`이 모두 필요하다.
- manifest revision 불일치, 중복 entry, 존재하지 않는 path, 분류와 맞지 않는 kind, 알려지지 않은 metric과 더 이상 finding에 대응하지 않는 stale entry는 report에 blocking finding으로 남긴다.
- 수동 exception은 파일을 정상적으로 parse·분석해 모든 metric record와 finding을 만든 뒤 지정된 path, named symbol과 metric의 finding에만 적용한다.
- exception은 원래 측정값을 숨기지 않는다. Finding 또는 exception inventory에 observed value와 reference를 계속 표시하며, 지정하지 않은 다른 hard finding은 merge를 계속 차단한다.
- 자동 generated/vendor/testdata 분류는 manifest에 중복 선언하지 않는다.

초기 repository에는 수동 exception이 없으므로 빈 manifest를 만들 필요가 없다.

## 8. Result와 deterministic JSON report

JSON result의 최소 top-level shape는 다음과 같다.

```json
{
  "policy_digest": "<현재 checker가 출력한 64자리 SHA-256>",
  "root": ".",
  "summary": {},
  "findings": [],
  "exceptions": []
}
```

파일별 측정은 `-files`일 때만 출력한다 (gate 출력이 64 KiB 요약에 들어가도록, 2026-10-06). 출력만 바꾸며 판정·상한·exit code에는 영향이 없으므로 §3의 threshold나 ignore rule을 바꾸는 flag는 없다는 규칙과 충돌하지 않는다.

- timestamp, host name, absolute path, map iteration order와 wall-clock duration을 canonical stdout에 넣지 않는다.
- `files`는 path, function record는 source position과 identity, `findings`는 path/position/metric, `exceptions`는 path/kind 순으로 안정 정렬한다.
- 모든 collection은 빈 경우에도 빈 array로 출력한다.
- 같은 bytes의 source, exception manifest와 policy revision은 같은 canonical stdout과 exit code를 만든다.
- report schema와 policy revision은 서로 다른 값이다. Formatter shape 변경과 metric 의미 변경을 구분한다.

Soft warning을 포함한 complete report는 독립 Reviewer 입력에 첨부할 수 있어야 한다. B0에서는 provider 호출이나 Reviewer prompt 조립을 구현하지 않는다.

## 9. 구현 구조 제약

- `cmd/structurecheck`는 argument parsing, JSON 출력과 exit mapping만 담당하는 얇은 composition root다.
- discovery, parsing, metric 계산, exception validation과 rendering은 변경 이유가 다른 package/file 책임으로 분리한다.
- 판정은 먼저 typed result로 만들고 filesystem/CLI effect와 섞지 않는다.
- Go standard library로 구현한다. B0 요구에 필요하지 않은 framework나 analyzer dependency를 추가하지 않는다.
- `manager`, `common`, `utils`, `helpers` package를 만들지 않는다.
- checker source와 test source 자체도 동일한 file/function budget을 지킨다.
- limit를 맞추기 위한 forwarding wrapper나 `part1`/`part2` 분할을 허용하지 않는다.

정확한 file 개수와 private symbol 이름은 구현자가 정할 수 있지만 위 책임 경계와 command contract는 바꾸지 않는다.

## 10. Failure와 safety

- unreadable file, invalid UTF-8, parser error와 invalid manifest를 skip하지 않는다.
- 한 file의 parse/metric failure 때문에 이미 수집 가능한 다른 finding을 버리지 않는다.
- checker는 source, manifest 또는 Git state를 수정하지 않는 read-only command다.
- repository 밖 symlink target이나 path traversal manifest entry를 읽지 않는다.
- panic은 정상 user-facing 판정이 아니다. Recover 가능한 입력 오류는 typed result/error로 반환한다.
- exception은 pass/fail을 바꿀 수 있으므로 manifest 내용 전체가 review 대상이며 Git에 versioned되어야 한다.

## 11. Acceptance criteria

B0는 다음이 모두 확인되면 완료다.

1. `go test ./...`가 checker의 targeted unit/integration fixture를 통과한다. 이는 B0 구현 검증이며 bootstrap 전체에 영구 mandatory test pipeline을 추가한다는 뜻이 아니다.
2. Production/test file과 function logical-line boundary의 `soft limit`, `soft limit + 1`, `hard limit`, `hard limit + 1` fixture가 pass/warn/hard 기대값을 고정한다. Soft warning만 있는 결과는 exit `0`이면서 report에 warning을 유지한다.
3. Blank/comment-only/code+comment/multi-line string/multiple-statements fixture가 logical-line contract를 고정한다.
4. `if`, loop, switch/type-switch/select clause와 `&&`/`||` fixture가 complexity contract를 고정한다.
5. `else if`, clause, loop와 function literal 조합 fixture가 nesting contract를 고정한다.
6. Build된 checker binary를 직접 실행해 parse failure가 exit `1`과 file-position finding을 만들며 clean으로 보고되지 않음을 확인한다. Hard finding과 판정 미완결 failure를 함께 가진 fixture는 모든 finding을 보존하면서 exit `2`가 `1`보다 우선함을 고정한다. Clean/soft-only, hard, invalid invocation fixture의 OS exit status가 각각 `0`, `1`, `2`인지 검증하며 `go run`의 exit로 대신하지 않는다.
7. Generated, vendor와 testdata는 parse 불가능한 내용이어도 자동 exception inventory에만 기록되며 metric finding을 만들지 않는다. Manual fixture/static-data/production exception은 분석 뒤 지정 metric에만 적용되고, 미지정 hard finding·stale entry·function literal을 가리키는 production exception은 차단됨을 검증한다.
8. 같은 fixture를 반복 실행한 JSON stdout이 byte-identical하다.
9. Windows path separator와 무관하게 report path가 slash-normalized relative path다.
10. Checker를 Igor Theora repository 자체에 실행했을 때 hard violation 없이 종료하고 자기 source도 report에 포함한다.
11. [`AGENTS.md`](../../AGENTS.md)와 문서 안내에 stable command가 기록되어 B1 worker와 Reviewer가 발견할 수 있다.
12. 전체 test suite, CI, lint framework, acceptance engine 또는 Auto Relay 내부 변경이 B0 merge admission에 새 mandatory dependency로 추가되지 않는다.

## 12. B1 handoff

B1은 다음 durable output만 소비한다.

- 이미 초기화된 Go module
- `cmd/structurecheck` stable command
- versioned metric/report schema
- exception manifest contract
- hard violation을 구분하는 exit code
- Reviewer에게 전달 가능한 soft warning과 exception inventory

B1의 모든 새 production Go source는 구현 중 command를 실행하고 hard ceiling을 넘지 않아야 한다. B1이 structural checker 내부에 product lifecycle을 추가하거나 checker가 B1 package를 import하게 만들지 않는다.

## 13. Task decomposition

모든 Task는 앞 Task의 typed output을 소비하므로 초기 B0에서는 순차 실행한다. 각 Task의 targeted test는 가장 작은 failing fixture를 먼저 고정한 뒤 구현한다.

§11은 milestone 전체 완료 조건이다. 개별 Task는 아래 완료 경계와 해당 기능의 fixture만 충족하면 된다. 후속 Task의 기능이 아직 없다는 이유로 현재 Task의 범위를 확대하거나 완료를 거절하지 않는다. 각 Task는 자기 변경과 기존 test가 통과하는 build 가능한 tree를 남긴다.

구조 gate의 전환 경계는 다음과 같다. T05 이전 큐 구간인 T01–T04 및 보완 T07은 Implementer와 독립 Reviewer가 동일한 수치 상한·소유권·의미 있는 책임 분리 기준을 직접 검사하고 근거를 남긴다. 아직 없는 checker 기능은 요구하지 않지만 구조 기준 자체를 면제하지 않는다. T05 자체의 integration부터 해당 candidate tree로 checker를 build하고 binary를 직접 실행한 gate 결과도 필수다. T06의 계약 공개까지 기계적 gate 적용을 미루지 않는다. 모든 구간에서 독립 Reviewer pass, reviewed tree identity, non-force integration과 target ref 확인은 유지한다. 실행 순서는 ID 숫자가 아니라 아래 목록과 TASKS.md의 큐 순서이며, 보완 T07은 T04 뒤·T05 앞에 둔다.

- `M1-T01` — Go module, deterministic `.go` discovery와 fail-closed parse result를 만든다. §2, §3, §4, §9 `{solo}`
- `M1-T02` — production/test/file/function logical-line metric과 soft/hard boundary를 구현한다. §5.1, §6, §11.2–3 `{solo}`
- `M1-T03` — function/method/literal cyclomatic complexity와 nesting depth를 구현한다. §5.2–3, §6, §11.4–5 `{solo}`
- `M1-T04` — 자동 분류와 exact-path manual exception manifest 검증·감사 inventory를 구현한다. §4.2, §7, §10, §11.7 `{solo}`
- `M1-T07` — 선행 테스트 callback의 확인된 구조 위반 C-002를 기존 검증 의미를 보존하며 해소한다. §16 `{solo}`
- `M1-T05` — canonical JSON renderer, policy/schema revision과 direct binary exit mapping을 완성한다. §3, §8, §10, §11.6·8–9 `{solo}`
- `M1-T06` — build/direct-run gate seam을 repository 계약에 publish하고 checker self-dogfood와 B1 handoff를 검증한다. §9, §11.10–12, §12 `{solo}`
- `M1-T08` — top-level ValueSpec의 Type 안에 있는 function literal 누락 C-003을 고치고 direct binary로 검증한다. §17 `{solo}`
- `M1-T09` — `//line` directive가 parse diagnostic의 실제 위치와 canonical path를 바꾸는 C-004를 고치고 direct binary로 검증한다. §17 `{solo}`

### Task별 완료 경계

| Task | 이번 Task의 산출물과 검증 | 후속 Task에 남기는 것 |
| --- | --- | --- |
| M1-T01 | Go module, 정렬된 discovery, 일반 source의 typed parse result/error와 경로 안전성 fixture. 자동 exception 분류를 끼울 경계를 유지한다. | 자동 분류의 실제 적용은 T04, metric은 T02–03, 최종 JSON/exit는 T05다. §4 전체를 먼저 완성하지 않는다. |
| M1-T02 | Parsed source의 file/function logical lines와 threshold finding. §11.2–3을 typed result로 검증한다. | OS exit와 JSON byte comparison은 T05다. |
| M1-T03 | Function/method/literal complexity·nesting record와 §11.4–5 fixture. | Exception 적용과 report formatting은 T04–05다. |
| M1-T04 | Parse 전 자동 분류, parse 후 수동 exception 검증, metric을 숨기지 않는 inventory와 §11.7 fixture. | Canonical stdout과 OS exit는 T05다. |
| M1-T07 | §16의 구조 위반을 해소하고 기존 boundary·finding identity 검증을 보존한다. 실제 metric pipeline과 독립 수동 집계로 확인한다. | CLI 완성은 T05, 전체 acceptance 공개는 T06이다. |
| M1-T05 | 전체 pipeline을 연결한 CLI, canonical report와 direct binary exit `0/1/2`. §11.6·8–9와 build 실패 시 실행 금지를 확인한다. | 계약 공개와 repository 전체 self-dogfood는 T06이다. |
| M1-T06 | §11 전체를 확인하고 direct build/run seam을 AGENTS.md·문서 안내에 공개한다. B1이 사용할 산출물 위치와 명령을 명시한다. | Product runtime은 B1이다. |
| M1-T08 | §17 C-003의 유효 Go fixture를 누락·중복 없이 분석하고 literal hard finding 및 exit 1을 확인한다. | C-004는 T09, B1은 M1 전체 재검토 뒤다. |
| M1-T09 | §17 C-004의 parse 위치를 physical source 기준으로 복원하고 canonical 진단·exit 1을 확인한다. | M1 누적 재검토와 B1 진입 판단은 조율 경계에서 수행한다. |

## 14. Non-goals

- code behavior의 포괄적 correctness 증명
- lifecycle owner와 architecture quality의 자동 판정
- full lint framework, CI service 또는 별도 acceptance engine
- arbitrary language analyzer
- source rewriting 또는 자동 refactor
- 기존 Auto Relay, Igor-sir 또는 Igor-Thrago source 검사
- B1의 process skeleton, SQLite, logging 또는 health protocol
- reviewed Git tree identity, merge, push와 remote confirmation
- user-configurable threshold와 broad ignore mechanism

## 15. Risk notes

- **Metric drift:** policy revision과 boundary fixture를 함께 고정하고 계산 변경 시 revision을 올린다.
- **Exception이 우회로가 되는 위험:** exact file/metric만 허용하고 stale·invalid entry를 blocking으로 만든다.
- **Checker 자체가 첫 monolith가 되는 위험:** CLI, typed decision, filesystem discovery, metrics와 renderer의 변경 이유를 분리하고 self-dogfood한다.
- **B0/B1 scope 중복:** B0는 checker module만 만들고 product binary와 runtime ownership은 B1에 남긴다.

## 16. M1-T07 — 선행 테스트 구조 위반 보완

조율 finding C-002는 commit `21eb4e56e84938ca1a94e18673ec7d33643917cb`의 실제 metric pipeline과 별도 AST 분기 집계로 재현됐다.

| 대상 | Cyclomatic complexity / hard limit | 독립 집계 |
| --- | --- | --- |
| `internal/structurecheck/metrics_test.go`, `TestLogicalLineFileThresholdBoundaries`의 literal (27:20) | 16 / 15 | base 1 + if 8 + `||` 7 |
| 같은 파일, `TestLogicalLineFunctionThresholdBoundaries`의 literal (72:46) | 17 / 15 | base 1 + if 7 + `||` 9 |
| `internal/structurecheck/complexity_test.go`, `TestComplexityAndNestingHardBoundaries`의 literal (151:20) | 16 / 15 | base 1 + if 9 + `||` 6 |

위치는 재현 commit 기준이며 구현자는 현재 source에서 identity를 확인한다. 문자열 fixture의 복잡도가 아니라 실행되는 test assertion callback의 위반이므로 fixture 예외 대상이 아니다. Test 함수에도 production과 동일한 complexity 상한이 적용된다. 알려진 위반은 T06까지 미루지 않는다.

범위와 완료 조건:

- 세 callback의 검증 책임을 의미 있게 정리하여 각각 complexity ≤15를 만족시킨다. 예를 들어 기대하는 metric/finding contract를 명시적으로 구성해 비교하거나 독립된 검증 책임을 분리할 수 있다.
- 기존 production/test/function boundary, soft/hard 비중복, identity·position·path·limit·revision 검증과 fixture를 유지한다. 판정 의미나 수치 상한을 변경하지 않는다.
- 예외 추가, ignore 확대, statement packing, 의미 없는 forwarding wrapper로 위반을 숨기지 않는다. 새 production abstraction은 필요하지 않다.
- `go test ./...`를 통과하고, 현재 source에 대한 `Discover → ParseSources → AnalyzeMetrics`와 영향받은 함수/literal의 독립 수동 집계로 결과를 확인한다. T04의 자동 exception 분류 경계를 적용한다.
- 모든 기존 구조 budget을 유지하고 새 hard violation을 만들지 않는다. CLI 이전의 진단 utility·overlay 등은 저장소 밖 task temp에 두고 진단 방법과 실제 측정값을 리뷰 evidence로 남긴다.
- 기존 완료 Task의 기록을 수정하지 않는다. T07은 T04를 소비하고 T05보다 먼저 통합한다. T05 direct binary gate와 T06 acceptance·handoff는 그대로 유지한다.

## 17. M1 전체 검토 보완 — T08, T09

기준 commit `0d99ae68ed7b1dfdd9d3675175bb54bd8330de84`, tree `50e6112b4ceea53b580f10a67832696a958cadf2`의 M1 누적 source 검토에서 두 계약 위반을 독립 재현했다. 기존 완료 Task의 기록은 유지하고 T08 → T09를 M2보다 먼저 실행한다. 두 Task 모두 현재 CLI를 해당 tree에서 새로 build한 뒤 direct structural gate를 통과해야 한다. 기존 metric revision의 명시된 의미를 구현에 맞추는 bug fix이며 상한·예외·ignore·정책 revision으로 우회하지 않는다.

### C-003 / M1-T08 — ValueSpec Type 내부 literal 누락

- 위치: `internal/structurecheck/metrics.go`의 `functionVisitor.Visit`, top-level `*ast.ValueSpec` 처리(검토 tree의 188행 부근).
- 근거: `Values`만 직접 walk하고 `nil`을 반환하여 `Type` subtree를 건너뛴다. `var hidden [len([1]func(){func(){ /* 순차 if 15개 */ }})]int`는 실제 Go compile을 통과하지만 checker가 function 0, finding 0, exit 0으로 통과시킨다.
- 영향: 모든 function literal을 별도 record로 분석해야 하는 §5.1–2 위반이며 complexity hard limit를 우회한다.
- 수정 범위: Type과 initializer subtree의 literal을 누락·중복 없이 발견하고 enclosing declaration 및 실제 위치에 기반한 안정된 identity를 부여한다. 기존 initializer·nested literal·method identity를 유지한다. 새 범용 AST framework는 필요하지 않다.
- 완료 조건: 유효 Go fixture의 literal record가 한 번 존재하고, CC 16 hard finding과 direct binary exit 1을 확인한다. 복수 이름을 공유하는 선언 및 Type과 initializer를 함께 가진 경우에도 중복·누락이 없고 반복 report가 결정적이어야 한다. 관련 metric/identity fixture와 `go test ./...`, repository self-check를 통과한다.

### C-004 / M1-T09 — line directive의 parse 위치·진단 오염

- 위치: `internal/structurecheck/parse.go`의 `parseFailure`(검토 tree의 75행 부근).
- 근거: 3줄짜리 `bad.go`에 `package sample`, `//line C:\outside.go:900`, `func broken( {`를 순서대로 넣으면 `path: bad.go`에 line 900/column 0을 결합하고 message에는 directive의 absolute path를 출력한다. 실제 오류는 line 3/column 14다.
- 영향: source-position finding이 존재하지 않는 위치를 가리키며 canonical report의 root-relative diagnostic 계약을 위반한다.
- 수정 범위: parser error의 source offset과 실제 file의 위치 정보를 사용해 unadjusted physical line/column을 복원한다. Canonical diagnostic은 실제 root-relative source 위치와 오류 내용을 사용하고 directive가 지정한 가상 absolute filename·line을 섞지 않는다. 오류 내용을 없애거나 parse failure를 clean으로 바꾸지 않는다.
- 완료 조건: 위 fixture에서 `bad.go`의 line 3/column 14와 exit 1을 검증하고 stdout에 `C:\outside.go:900`이 나오지 않음을 확인한다. line/column을 함께 지정한 directive, 일반 parse error, 다른 정상 source와 함께 분석하는 경우도 기존 동작을 유지하며 결과가 결정적이어야 한다. 관련 parse/report fixture, `go test ./...`, repository direct self-check를 통과한다.

예외 manifest의 `policy_digest`는 실행 중 checker의 현재 material digest와 정확히 일치해야 한다. Studio는 보고서의 digest 형식과 summary·finding 일관성을 검증하고 raw stdout을 보존해 Reviewer에 전달한다. 후보에 정책 변경이 포함될 수 있으므로 Studio host에 컴파일된 정책 값과 비교해 후보의 정책을 대체하지 않는다.
