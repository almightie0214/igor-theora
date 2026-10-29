# worktree 사이에서 빌드 캐시를 공유한다 (worktree-build-cache)

같은 소스와 빌드 조건의 worktree는 Go 컴파일 결과를 공유하고, 각 바이너리는 지금과 같은 실제 소스 경로의 계약 파일을 읽는다.

## 0. 결과

사용자는 실행 정체 원인과 131GiB Go 캐시의 원인을 확인한 뒤, worktree 간 캐시를 재사용하면서 기존 계약 파일 경로를 유지하는 방법의 검토를 요청했다. 검토 결과인 **컴파일 -trimpath + 링크 시점 계약 루트 주입**에 이어 “측정은 할 필요 없고, 초안 작성하자”고 요청했다. 이 문서는 그 방향의 설계 초안과 미등록 Goal 카드다. 등록·구현·운영 설정 변경은 이 초안 작성 권한에 포함하지 않는다.

사용자 결정:

- 선택한 방식은 -trimpath와 링크 문자열 주입이다. 같은 경로로 빌드를 직렬화하거나 계약 경로를 공용 main으로 고정하지 않는다.
- 추가 성능 측정·벤치마크·절감률 목표는 두지 않는다. 정확성을 확인하는 기능 회귀와 기존 gate·독립 리뷰는 유지한다.
- 기존 계약 파일 경로·우선순위·내장 계약 대체·개발 빌드의 미주입 동작을 보존한다.

완료 후 관찰 가능한 결과:

1. 같은 모듈·소스·Go 버전·빌드 조건이면 worktree 절대 경로만 다른 패키지는 같은 Go 캐시 산출물을 사용한다. 소스나 빌드 의미가 달라지면 Go가 다시 구별한다. 테스트 자체를 건너뛰지 않는다.
2. 각 바이너리의 기본 roles/와 AGENTS.md는 그 바이너리를 빌드한 실제 Theora checkout을 가리킨다. 자동 재빌드는 기존 .theora/worktrees/build를 사용한다. 명시한 프로젝트 계약과 .theora 계약 우선순위는 유지된다.
3. 직접 관리하는 Go 명령에서 구현자 run, 후보/병합 gate, Task checks와 2a 검사, native theora gate, 자동 재빌드의 준비 규칙이 일치한다. 다른 대상 프로젝트·다른 언어 명령의 의미는 바뀌지 않는다.
4. 기존 gate 검사 포함 관계·통과 패키지 재사용·필수 검사·timeout·후보 revision 근거와 독립 리뷰 조건이 유지된다.

검증은 구현자가 임시 fixture를 쓰는 기존 계약과 새 기능 계약을 소유하고 엔진이 후보 및 필요한 병합 tree의 gate를 소유한다. 마지막 자동 goal-review는 처음 요청과 §2~§4의 전체 경계를 대조한다. 시간·디스크 양 측정이나 실제 운영 DB 검사는 완료 조건에 넣지 않는다. 초안 작성 중 새 검사는 실행하지 않았다.

## 1. 부족한 것

근거를 다시 확인한 통합 head: 3af09262619d3d6abc48f4bc03f2fe8591a9c77b. 구현자는 그때의 통합 source와 다시 대조한다.

1-1. core/config/contracts.go:37의 sourceCheckout은 runtime.Caller의 컴파일 파일명만으로 소스 루트를 찾는다. -trimpath를 쓰면 절대 경로를 잃는다. 같은 파일 :71·:90의 contractsRoot와 completeContracts는 완전한 소스 계약 우선·내장 계약 게시를 이미 소유하므로 재사용한다.

1-2. core/config/bundled_contracts_test.go:76은 완전한 컴파일 소스 checkout의 기본 경로를 검증한다. 앞선 조사에서 `go test -trimpath ./core/config -run '^TestBundledContracts$' -count=1`은 이 사례의 `complete compile-time checkout was not used`로 실패했다. -trimpath만 더하는 변경은 기존 경로 보존을 충족하지 않는다.

1-3. core/agent/task_command.go:94와 core/agent/tools.go:491은 구현 명령을 기존 실행기로 보내며, core/engine/gate_run.go:15·:61과 cmd/theora/gate.go:22·:48은 엔진/native gate의 서로 다른 조립 경계다. 한 경로만 바꾸면 같은 패키지가 두 빌드 정책의 캐시에 남는다.

1-4. core/engine/rebuild.go:485·:493은 기존 고정 build worktree에서 BuildRevision을 -X로 넣어 빌드한다. 이 문자열을 보존하면서 계약 루트 링크값을 더해야 하며, 계약 루트를 컴파일 상수로 넣으면 캐시 분리를 다시 만든다.

1-5. docs/core/design/02-dependencies.md:17은 gate가 프로젝트 언어를 모르는 실행기임을 정한다. core/policy/source_contract_test.go:245의 agent 허용 방향에는 config가 없다. 공통 정책을 config에 두고 직접 명령 소비자가 쓰려면 이 좁은 의존 방향을 설계와 검사에 함께 반영해야 한다. 새 패키지·실행 hook·Go 실행 래퍼는 필요하지 않다.

1-6. core/engine/gate_checks.go:32는 알려진 테스트 인자만 포함 관계로 판정하고 :241은 GOFLAGS 또는 저장 Go 설정이 있으면 합치기를 보수적으로 거부한다. 빌드 옵션을 전역 GOFLAGS에 넣거나 raw 검사 인자를 먼저 바꾸면 최근의 중복 검사 제거가 꺼질 수 있다. 기존 raw 계획과 실제 실행 인자의 소유를 함께 고쳐야 한다.

1-7. docs/core/design/03-budgets.md §3.3은 실제 프로세스를 네 파일로 한정하고 core/agent/boundary_test.go의 목적을 링크·MCP 경계로 정한다. 이 Goal의 실제 빌드 연결 검사는 그 파일의 관리형 명령 경계로 목적을 명시적으로 보충하며 새 실행 파일 예외를 만들지 않는다.

기존 조사 자료: C:/work/igor-theora/.theora/probes/cache-path-review-20261029/result.json과 같은 폴더의 build.log. 작은 격리 실험에서 다른 경로의 동일 소스는 -trimpath+루트 주입 뒤 같은 라이브러리 캐시를 사용했고 각 바이너리는 자기 계약 파일을 읽었다. 이 자료는 이 PC의 참고 자료이며 없어도 구현을 막지 않는다. 실제 Theora의 시간·용량 개선을 입증한 자료로 취급하지 않는다. 캐시 131.7GiB와 worktree 경로 217개의 95.6GiB는 당시 진단 관측이며 절감량 약속이 아니다.

## 2. 컴파일과 계약 출처를 분리한다

### 2.1 계약 루트

core/config가 링크 문자열 BuildSourceRoot와 기존 sourceCheckout을 소유한다. 비어 있지 않은 주입값은 절대 경로만 인정해 정리한 루트로 사용한다. 잘못된 상대 주입값은 유효한 소스 루트로 인정하지 않고 기존 내장 계약 경로로 간다. 주입값이 비어 있으면 기존 runtime.Caller 탐색을 그대로 쓴다. 루트가 없거나 계약이 불완전한 경우의 게시·오류 처리는 contractsRoot에 남긴다. 대상 프로젝트의 cwd나 AGENTS.md를 새 대체 출처로 삼지 않는다.

### 2.2 명령 준비

core/config/go_build.go에 하나의 작은 명령 준비 함수를 둔다. 호출부가 넘긴 실행 디렉터리와 argv를 대상으로, 실제 모듈 루트의 go.mod가 Theora 모듈 `github.com/almightie0214/igor-theora`인 경우의 직접 Go 컴파일 명령(build·test·run·vet·컴파일 산출물을 요청하는 list)에만 -trimpath와 `-X github.com/almightie0214/igor-theora/core/config.BuildSourceRoot=<실제 소스 루트>`를 조합한다. 지원하는 `go -C`는 이동한 실제 디렉터리를 기준으로 판정한다. 다른 모듈·비Go 명령·컴파일하지 않는 go env/version 등의 명령은 원래 인자를 유지한다.

- 디렉터리를 변경하거나 checkout을 맞추지 않는다. 기존 GOCACHE를 공유하며 새 캐시 위치·캐시 서버·보관 설정을 만들지 않는다.
- 루트는 각 명령의 실제 checkout이다. candidate, integration, 2a base, 자동 build를 서로 대신 쓰지 않는다.
- 기존 -ldflags의 BuildRevision과 다른 링크 옵션을 보존하고 루트 값만 추가한다. -ldflags의 분리/등호 형식, 공백이 있는 경로를 처리한다. 같은 준비를 두 번 거쳐도 옵션을 중복 추가하지 않는다.
- 기존 패키지 인자·선택식·-run·-count·timeout·-race·tags·출력 경로를 보존한다. argv는 shell 문자열로 바꾸지 않는다.
- 프로세스 환경·저장 Go 설정을 쓰거나 GOFLAGS를 덮어쓰지 않는다. 상속/저장된 옵션이 있으면 그 의미를 보존한다. 주입할 옵션과 충돌해 안전하게 조합할 수 없거나 명령의 실제 디렉터리를 확정할 수 없으면 해당 Theora 빌드를 명시적인 오류로 중단한다. 경로를 비워 성공시키거나 사용자 옵션을 지워 진행하지 않는다.
- 함수는 준비할 argv 또는 오류만 돌려준다. config에서 프로세스를 실행하지 않는다. 상속 옵션의 유효값 확인이 필요하면 기존 호출부의 실행 경계에서 Go 자체의 조회를 사용하고 실행할 정책을 확정한 뒤 같은 함수에 전달한다. 새 shell/범용 플래그 파서를 만들지 않는다. 정확한 Go 문법 조합 방법은 구현자가 표준 도구·현재 입력 범위에 맞춰 정하되 이 계약을 축소하지 않는다.

공통 원인은 “컴파일 식별과 계약 출처가 같은 절대 경로에 묶임”이다. 공통 함수와 모든 호출부를 함께 고치며 특정 Task 경로만 예외 처리하지 않는다.

### 2.3 소유와 의존

```mermaid
flowchart TB
    A[agent의 직접 run] --> C[config의 Go 명령 준비]
    B[engine와 CLI의 gate 조립] --> C
    D[engine 자동 재빌드] --> C
    C --> E[기존 gate 실행기]
    E --> F[경로를 뺀 컴파일 캐시]
    E --> G[계약 루트를 넣은 링크]
    G --> H[각 checkout의 기존 계약 파일]
```

새 라이브러리·패키지·실행 hook 없이 기존 config에 두고, agent→config 방향을 이 명령 준비 호출 용도로만 허용한다. gate에는 Go 모듈 판정·Theora 식별·argv 재작성 정책을 넣지 않는다. 소스 계약을 담은 루트 패키지는 계속 config만 import한다.

## 3. 모든 소유 호출 경로에 적용한다

| 경로 | 정책을 적용하는 소유 지점 | 계약 루트 |
| --- | --- | --- |
| 구현자 등 관리형 직접 run | core/agent/task_command.go, 검증 뒤 실행 전 | 실제 Go 명령의 Theora checkout |
| 후보 gate·Task checks | core/engine/gate_run.go의 계획 뒤 실행 argv 조립 | 후보 checkout |
| 2a base/candidate | 기존 CommandOptions.Dir로 구분해 각 argv 준비 | 각각 base 또는 candidate checkout |
| 병합 tree gate | 기존 integration 실행 argv 조립 | integration checkout |
| native theora gate | cmd/theora/gate.go의 affected와 명령 준비 | 지정 프로젝트 checkout |
| 자동 재빌드 | core/engine/rebuild.go의 기존 buildCommands | 기존 build checkout |
| 수동 개발 빌드 | OPERATOR-BRIEF의 명시 Go 플래그 안내 | 그때 빌드하는 checkout |

raw gate 정의와 Task checks로 현재의 영향 패키지 선택·검사 포함 관계를 먼저 판단하고, 최종 실행 명령에 공통 빌드 정책을 적용한다. opts.Plan이 되돌리는 명령과 affected 선택 명령도 빠뜨리지 않는다. 2a의 실제 Dir는 명령별로 반영한다. 선언된 checks와 실제 argv가 다르면 기존 보고에서 둘을 구분한다. 원문 그대로 실행하지 않은 명령을 그대로 실행했다고 적지 않는다. 임의의 추가 build flag를 무시하거나 알 수 없는 설정을 동일한 검사로 승격하지 않는다.

같은 후보·같은 root·같은 빌드 의미의 검사만 기존 규칙대로 포함시킬 수 있다. 이전 round 재사용의 base·변경 경로·완전한 통과 출력·실패/중단/새 attempt 경계는 유지한다. 새 옵션 적용으로 이 경로가 꺼지거나, 반대로 다른 빌드 의미를 합치면 실패하는 회귀를 기존 GateChecks·gate skip 계약에 둔다.

## 4. 기능 검증과 완료 판정

성능 측정은 하지 않는다. 시간·용량·컴파일 횟수의 수치 목표를 만들지 않는다. 기능별 소유 검사는 다음과 같다.

- **BundledContracts와 설정 계약:** 주입 루트, 미주입 동작, 없는/상대/불완전 루트, 공백 경로, roles와 harness의 동일 출처, 기존 명시 설정과 .theora 우선순위.
- **GoBuildArgs(새 계약):** Theora/다른 모듈·비Go·비컴파일 명령, -C의 실제 root, 지원 인자 형식과 공백, BuildRevision·기존 링크 옵션 보존, 충돌 오류, 반복 준비의 비중복. 선언 argv를 훼손하지 않는 것을 검사한다.
- **GoBuildPaths(새 계약, core/agent/boundary_test.go 한 곳):** 임시 폴더 두 개에 같은 Theora 계약 관련 source fixture를 두고 명령 준비를 거쳐 실제 빌드한다. 실제 config 코드의 루트 주입과 같은 컴파일 산출물의 공유 식별을 확인하고 각 바이너리가 자기 roles/·AGENTS.md를 선택하는지 검사한다. 소스를 달리하면 산출물이 구별되고 계약이 빠지면 기존 내장 계약을 사용해야 한다. 공백 경로를 포함한다. 필요한 실제 소스 부분과 내장 계약은 후보 checkout에서 임시 fixture로 복사하며 운영 DB·자격·프로젝트 설정을 가져오지 않는다. 시험용 초기 소스는 두 곳에서 같게 유지한다. 이 검사는 속도·디스크량을 재지 않는다.
- **기존 RunTool·GateChecks·GateCommand·Rebuild:** 각 경로의 실제 argv·root, 다른 프로젝트 격리, base/candidate 분리, opts.Plan 뒤 적용, 실제 명령 기록, BuildRevision 유지, checks 포함 관계·통과 패키지 재사용 및 기존 보수적 거부.
- **Imports와 계약 목록:** agent→config 외 다른 방향은 늘리지 않고, 새 계약은 TESTS.md와 1:1로 대응한다. 실제 실행 테스트의 허용 파일 목록은 유지한다.

새 표 사례는 소유 테스트에서 한 번씩만 검사한다. Go 자체를 재구현한 대역이나 같은 명령을 여러 소유 테스트에서 반복 실행하는 검증은 만들지 않는다. 전체 검사는 기존 gate가 하고, 병합은 gate exit 0과 독립 리뷰 PASS를 모두 요구한다. 마지막 자동 goal-review는 두 Task의 계약 연결과 적용 누락을 확인한다.

checks는 두 Task 모두 []다. 초안 시점에 새 필수 argv를 검증하지 않았으므로 등록 전 통과했다고 주장하지 않는다. 추가 필수 argv를 넣으려면 등록 전 실제 main에서 그대로 실행해 exit 0을 확인하고 문서와 카드에 함께 넣어야 한다. 이 초안은 추가 성능 측정을 그 선행으로 요구하지 않는다.

## 5. 제외와 한계

캐시 삭제·이동·용량 상한·주기 정리, 운영 DB/설정/부모 프로세스 변경, 자동 Task 재시도·선택 변경, Task 수·병렬도 조정, 테스트 생략·timeout 확대·gate 약화, 새 dependency·범용 build wrapper·새 Go 설정 파일·캐시 서버는 포함하지 않는다. 개발자가 임의 shell·스크립트 안에서 부르는 Go 명령을 추적하거나 운영체제의 모든 Go 빌드를 가로채지 않는다.

소스 변경과 빌드 옵션 차이의 새 산출물, 바이너리별 링크 결과는 계속 생긴다. 기존 캐시는 이 변경만으로 삭제되지 않는다. -trimpath 때문에 디버그 파일명/stack trace는 모듈 경로로 표시될 수 있지만 계약 탐색에는 주입 루트를 사용한다. 절감률·Task 시간 단축·최종 캐시 용량을 약속하지 않는다.

## 6. Task

width: tasks 2 chain 2 start 1 review-deps 0

### 1. `contract-root` — 계약 루트를 링크 시점에 지정한다

규모: production 약 40줄. 읽기: 이 설계 §0~§3, DESIGN §3·§11.1·§15.4. 부족한 것: 1-1·1-2.

core/config/contracts.go에 링크 시점 문자열 BuildSourceRoot를 두고 sourceCheckout이 비어 있지 않은 주입값을 먼저 사용하게 한다. 주입값은 절대 경로만 소스 루트로 인정한다. 비어 있으면 기존 runtime.Caller 경로 탐색을 유지하고, 유효한 소스 루트가 없거나 계약 파일이 불완전하면 기존 contractsRoot의 내장 계약 게시를 그대로 쓴다. DefaultRoles와 DefaultHarness가 같은 루트를 사용하고, 프로젝트의 명시 경로와 .theora 계약 우선순위를 바꾸지 않는다. 새 변수는 초기화되지 않은 문자열 또는 문자열 상수로만 선언하여 Go 링커 -X가 설정할 수 있게 한다. 실제 경로를 Go 상수·생성 파일로 컴파일하지 않는다. 기존 TestBundledContracts의 표에 주입된 절대 경로·공백 경로·빈 주입값·상대 주입값·없어진 루트·불완전한 계약·명시 설정 유지 사례를 소유 경계에 맞춰 보강한다. 단독 착륙 뒤 기존 빌드와 엔진이 계속 동작해야 한다. 전체 검사는 gate가 한다.

완료 조건 테스트: 기존 TestBundledContracts와 설정 계약: 주입 경로 우선, 미주입 개발 빌드의 기존 경로, 불완전 소스의 기존 내장 계약, 명시 경로 유지.

checks: `[]`.

allowed: `core/config/contracts.go`, `core/config/bundled_contracts_test.go`, `core/config/contracts_test.go`, `docs/core/design/11-config.md`, `docs/core/TESTS.md`.

touches: `core/config/contracts.go`, `docs/core/design/11-config.md`, `docs/core/TESTS.md`.

deps: 없음. switch_on_merge: false.

brief — 이유: runtime.Caller가 계약 출처와 컴파일 경로를 결합한다. 결과: 경로를 지운 빌드도 실제 소스 계약 경로를 유지한다. 방법: 기존 sourceCheckout과 contractsRoot 사이의 출처 선택만 확장한다.

### 2. `shared-compile` — worktree 사이에서 컴파일 결과를 공유한다

규모: production 약 250~300줄. 읽기: 이 설계 §0~§5, DESIGN §2.2·§3.3·§6.1~§6.6·§7.3·§11.1·§15.4. 부족한 것: 1-3~1-7.

core/config/go_build.go의 작은 명령 준비 함수 하나에서 Theora 소스의 직접 Go 빌드 명령에 -trimpath와 BuildSourceRoot 링크값을 조합한다. 이 설계 §2의 대상 판정·인자 보존·충돌 처리와 §3의 호출 경로 표를 모두 따른다. core/gate에 Go 판정이나 자동 argv 변환을 넣지 않고, agent·engine·CLI의 호출부에서 준비한 실제 argv를 기존 실행기로 넘긴다. agent가 이 함수만 공유하도록 agent→config 의존을 DESIGN §2.2와 core/policy의 허용 방향에 함께 추가한다. 후보/병합 gate와 native theora gate의 affected 명령·파일 명령·독립 Task checks·2a base/candidate 검사, 구현자의 run, 자동 재빌드가 같은 준비 함수를 쓰게 한다. 각 명령의 실제 Dir를 루트 선택에 반영하고, 자동 재빌드는 기존 build worktree와 BuildRevision 링크값을 보존한다. raw 검사 계획으로 기존 checks 포함 관계와 영향 패키지를 판정한 뒤 실행 argv를 준비하여 중복 검사 제거·이전 round 통과 패키지 재사용을 보존한다. 다른 root·서로 다른 빌드 의미의 검사는 합치지 않는다. 선언 argv와 실제 실행 argv의 차이를 기존 gate 결과·combined_checks 근거에서 구분하고, 실행하지 않은 원문을 실행했다고 기록하지 않는다. 기존 GOFLAGS가 비어 있지 않거나 저장된 Go 설정이 있으면 기존 보수적 checks 판정을 유지하며, 설정을 고쳐 최적화 조건을 만들지 않는다. TestGoBuildArgs의 표와 기존 RunTool·GateChecks·GateCommand·Rebuild·Imports 계약에 §4 사례를 배치한다. 단 한 번의 실제 빌드 연결 검사는 기존 core/agent/boundary_test.go의 TestGoBuildPaths가 맡고 DESIGN §3.3의 해당 파일 목적을 명시적으로 보충한다. 허용된 실제 실행 파일 목록은 늘리지 않는다. 테스트는 임시 소스·임시 홈과 기능 단언만 사용하며 시간·용량·절감률을 재측정하지 않는다. OPERATOR-BRIEF의 수동 개발 빌드 안내에도 동일한 명시 플래그와 실제 소스 루트 지정을 반영한다. 전체 검사는 gate가 한다.

완료 조건 테스트: TestGoBuildArgs, TestGoBuildPaths; 기존 RunTool·GateChecks·GateCommand·Rebuild·BundledContracts·Imports: §4의 적용 경계·캐시 식별·계약 경로·인자 보존·검사 재사용.

checks: `[]`.

allowed: `core/config/go_build`, `core/agent/task_command.go`, `core/agent/contract_run_tool_test.go`, `core/agent/boundary_test.go`, `core/engine/gate_run.go`, `core/engine/gate_checks.go`, `core/engine/gate_skip.go`, `core/engine/rebuild.go`, `core/engine/contract_gate_checks_test.go`, `core/engine/contract_gate_affected_test.go`, `core/engine/contract_gate_repository_test.go`, `core/engine/contract_gate_skip_test.go`, `core/engine/contract_rebuild_worker_test.go`, `cmd/theora/gate.go`, `cmd/theora/contracts_test.go`, `core/policy/source_contract_test.go`, `core/policy/contracts_test.go`, `docs/core/design/02-dependencies.md`, `docs/core/design/03-budgets.md`, `docs/core/design/06-gate.md`, `docs/core/design/07-agent.md`, `docs/core/design/11-config.md`, `docs/core/design/15-engine.md`, `docs/core/OPERATOR-BRIEF.md`, `docs/core/TESTS.md`.

touches: `core/config/go_build.go`, `core/agent/task_command.go`, `core/engine/gate_run.go`, `core/engine/gate_checks.go`, `core/engine/gate_skip.go`, `core/engine/rebuild.go`, `cmd/theora/gate.go`, `core/policy/source_contract_test.go`, `docs/core/design/02-dependencies.md`, `docs/core/design/03-budgets.md`, `docs/core/design/06-gate.md`, `docs/core/design/07-agent.md`, `docs/core/design/11-config.md`, `docs/core/design/15-engine.md`, `docs/core/OPERATOR-BRIEF.md`, `docs/core/TESTS.md`.

deps: `contract-root` — main에 착륙한 BuildSourceRoot 주입과 기존 계약 탐색 동작을 소비한다. 실행 바이너리의 새 동작을 선행으로 요구하지 않으므로 switch_on_merge는 false다.

brief — 이유: 서로 다른 worktree에서 경로만 달라져도 같은 패키지를 다시 컴파일한다. 결과: 변하지 않은 패키지는 공유하고 바이너리는 자기 소스의 계약을 읽는다. 방법: config의 한 명령 준비 함수를 언어 정책을 소유한 호출부에서 재사용한다.

Task가 둘이므로 등록할 때 엔진이 마지막 goal-review를 자동으로 덧붙인다. 초안 카드에는 넣지 않는다. 첫 Task는 링크 입력만 추가해 기존 엔진을 유지하고, 둘째 Task가 빌드 준비를 연결한다. 실제 운영 활성화·재빌드는 엔진의 기존 Goal 완료 절차를 따른다.
