# 검사 중복을 없애고 gate 재사용을 복원한다 (gate-test-once)

각 검증 항목을 소유한 테스트에서 한 번 검사하고, engine 계약은 가짜 Git으로 검사하며, 무관한 패키지의 직전 round 통과 결과를 다시 사용한다.

## 0. 결과

사용자의 처음 요청은 T-1221 상태와 gate 부담 확인이었다. 이어 cmd/theora·core/engine의 장시간 테스트 원인과 검증 수준을 유지하는 개선을 요청했고, 조사 뒤 다음 방향으로 초안을 요청했다: **cmd/theora 테스트 최적화, engine의 실제 Git을 가짜로 대체, 이전 round에서 통과한 무관한 패키지 재사용 복원, 중복 테스트 전부 제거, 재발 방지**. 사용자는 이 초안에 대해 “검토하고 문제 없으면 등록까지”를 승인했다. 최종 판본의 독립 설계 PASS 뒤 네이티브 Goal 등록을 수행하며, 직접 구현이나 기존 운영 설정 변경은 승인 범위가 아니다.

사용자가 정한 방향과 그 구현 선택:

- cmd/theora·core/engine 및 그 검사 경로에서 같은 입력·관찰 약속·경계를 중복 검사하는 사례와 불필요한 반복 실행을 없앤다. 단순히 이름을 바꾸거나 공통 함수로 옮겨 같은 검사를 여러 번 실행하는 것은 완료가 아니다.
- engine 테스트는 기존 주입 Git과 가짜 구현을 쓴다. 실제 Git의 객체·checkout·CRLF·symlink·GC·process 의미는 core/gitops의 기존 실제 Git 스모크가 단독으로 소유한다. 이미 있는 검증을 또 옮겨 복제하지 않는다.
- gatetest를 제거하고 정확히 하나의 직접 `go test {affected}`로 돌아간다. 기존 gateSkipDefinition·gateSkipPlan 경로를 재사용하고 래퍼별 파서·별도 캐시를 만들지 않는다.
- build·vet·구조 검사·전체 영향 패키지 테스트·uicheck·독립 리뷰는 유지한다. `-count=1`, 패키지 timeout 45m, 전체 timeout 60m도 유지한다. 테스트 skip, 무조건 성공, timeout 확대, 실제 Git 보장 삭제로 시간을 줄이지 않는다.

착륙 뒤 관찰 가능한 결과:

1. 변경 전 검증 항목마다 최종 소유 테스트가 하나이며, 삭제·합친 모든 중복에 남은 검증 위치가 대응된다. 성공·거부·실패·취소·재시작·경합·서로 다른 공개 경계의 고유 검증은 유지한다. 입력을 바꾸면 다른 결과를 구별하는 표 사례는 중복으로 지우지 않는다.
2. core/engine의 `_test.go`에서 실제 Git 프로세스를 실행하거나 RepoGit·gitops의 실제 저장소를 생성하는 경로가 없다. 실제 Git 스모크는 core/gitops에 남고 그곳의 같은 검증도 한 번만 실행된다.
3. 후보 round A에서 패키지 P가 완전하게 통과한 뒤 같은 base의 round B가 무관한 Go 경로만 바꾸면 P는 재실행하지 않는다. 바뀐 패키지·그 역의존·이전 실패/미실행 패키지는 실행한다. 생략 근거의 run·diff·패키지가 reviewer와 로그에 남는다.
4. base 변경, 비-Go 변경, 불완전 출력, panic·timeout·build/setup 실패, 새 attempt·재시작에서는 기존 보수적 재검사 조건이 유지된다. 병합 tree는 새 tree에 필요한 gate를 실행한다. 서로 다른 tree의 검증은 중복으로 취급하지 않는다.
5. 같은 후보에서 gate의 전체 패키지 검사로 완전히 충족되는 Task checks는 한 번의 Go 검사로 충족하고 근거를 연결한다. 원문 argv를 실행하지 않았는데 실행했다고 기록하지 않는다. 의미가 다른 검사는 각각 실행한다.
6. 직접 Go 검사 대신 래퍼를 끼워 재사용이 꺼지거나 engine 테스트에 실제 Git 경로를 다시 넣으면 기존 정책/계약 검사가 실패한다. 새 별도 검사 프레임워크나 성능 timeout은 만들지 않는다.

확인 책임: 구현자는 바꾼 검증의 집중 검사와 항목 대응을 제출하고, 엔진은 후보 및 필요한 병합 tree의 gate를 실행하며, 독립 검토자는 처음 사용자 요청과 삭제 전후 검증 항목을 대조한다. 마지막 자동 goal-review가 전체 방향을 판정한다. 성능 관찰은 착륙 뒤 운영자가 같은 source·명령·호스트에서 실행 이력의 단계별 시간과 겹친 gate 수를 함께 기록한다. 이 초안은 개선 후 시간이나 절감률을 약속하지 않는다.

## 1. 부족한 것

1-1. `cmd/gatetest/main.go:65`는 나머지 패키지 뒤 cmd/theora를 실행한다. `theora.gate.json:7`이 이 도구를 부르는 반면 `core/engine/gate_skip.go:64`는 직접 go test 한 개만 허용한다. `docs/core/design/06-gate.md` §6.3은 이 때문에 통과 패키지 재사용과 무관한 실패 자동 재검사가 제외된다고 명시한다. 도구는 `d53e7e467`(2026-10-18)에서 도입됐다. 구현이 없어진 것이 아니라 저장소의 실제 gate 정의에서 기존 최적화에 도달하지 못한다.

1-2. `core/engine/contract_rebuild_worker_test.go:20`·`:79`는 11개 skip 입력마다 실제 Git 이력을 새로 만든다. 고정 source `fdce8d773a63`의 직접 측정에서 이 그룹은 67.24초였다. `core/engine/fake_git_contract_test.go:342`·`:748`의 fake/real 이중 실행, `contract_wiki_checkout_test.go:11`, `contract_wiki_symlink_test.go:34`, `contract_wiki_publish_gc_test.go:11`도 같은 원인인 실제 Git 준비·실행에 닿는다. 공통 호출 지점을 전부 정리해야 한다.

1-3. `core/policy/tests_test.go:89`의 exec 허용 목록은 engine의 `fake_git_contract_test.go`를 예외로 남긴다. `docs/core/TESTS.md`의 FakeGitContract와 DESIGN §3.3도 현재 실제/가짜 대조를 허용한다. 테스트 층의 책임과 강제 규칙을 함께 바꾸지 않으면 느린 경로가 다시 생긴다.

1-4. `cmd/theora/browser_contract_test.go:37`의 runConsoleScenarios는 발견한 시나리오를 각각 Node로 실행한다. `console_table_contract_test.go:13`은 호출마다 콘솔 자산을 펼쳐 쓴다. `console_design_models_test.go:125`·`:144`는 서버 입력 두 경우에도 큰 `console_route_design_source_test.mjs` 전체를 다시 실행한다. 부분 측정에서 navigationBrowser는 89.18초, executionBrowser는 33.98초, reviewer_start 두 경우는 합계 28.29초였다. 이들은 중복과 준비 비용의 조사 근거이며 cmd 전체 완료 시간은 아니다.

1-5. `cmd/theora/fixture_contract_test.go:30`은 HOME 공유 때문에 테스트 직렬 실행을 전제한다. `tasks_contract_test.go:258`의 projectStore와 `core/engine/fixture_test.go:217`의 newIssueFixture는 매번 실제 임시 DB를 준비한다. HOME 격리를 풀거나 테스트를 무작정 병렬화해서는 안 된다. 검증과 관계없는 준비·자산 펼치기·동일 요청/상태 시퀀스 반복을 소유 지점에서 줄여야 한다. DB가 주된 병목이라고 확정한 것은 아니다.

1-6. `core/engine/stages.go:475`는 gate 명령 뒤 Task checks를 붙이고, `gate_skip.go:82`와 DESIGN §6.4는 이를 이전 round 재사용에서 제외한다. T-1221 후보 gate #15895는 영향 패키지 검사 뒤 agent·graph·store·engine 전체를 다시 실행해 178.757초를 추가했다. 기존 literal checks·checks_key·reviewer 증거 계약을 함께 바꾸어 같은 후보의 포함 관계를 처리해야 한다.

1-7. `core/policy/tests_test.go:12`의 계약 1:1 검사는 최상위 이름 대응을 검사하지만 시나리오의 의미상 중복까지 판별하지 않는다. `docs/core/TESTS.md:7`은 등록 계약 테스트 삭제·개명을 명시적으로 요청할 것을 요구한다. 이 Goal은 중복 제거에 필요한 삭제·개명·계약 소유권 이전을 명시적으로 허용하되 고유 검증 항목은 보존한다.

근거: `.theora/evidence/t1221-status-20261029/observations.json`, `.theora/evidence/gate-cost-20261029/engine-valid.jsonl`·`engine-valid.result.json`·`engine-valid.cpu`, `cmd.jsonl`, `history-samples.json`. engine 전체 프로파일 실행은 exit 0, 244.03초였다. cmd 전체 측정은 사용자의 초안 전환 요청으로 중단했으므로 전체 통과로 보고하지 않는다. 최초 제한된 파일 접근 환경의 engine 측정도 실패/중단 자료로 구별한다. 운영 gate #15946은 테스트 18분 53초였고 다른 gate 최대 5개와 겹쳤다. 프로파일 수치와 운영 수치를 통제된 A/B 결과로 취급하지 않는다.

## 2. 테스트 소유권과 중복 제거

### 2.1 제거 기준

검증 항목은 공개 계약, 입력/상태, 관찰 결과와 실패 경계로 식별한다. 같은 약속을 같은 경계·입력에서 확인하는 반복만 합친다. 생산자 저장·소비자 행동·HTTP 응답처럼 경계가 다른 검증은 같은 이름이어도 별개다.

각 Task는 기존 위치, 검증 항목, 최종 소유 위치, 삭제/합침/이전 이유의 대응표 원문을 submit.summary에 직접 넣는다. Task reviewer는 전달된 원문을 주장으로 받고 실제 diff·소유 테스트·gate 결과에 대조한다. 관리형 구현자·reviewer가 접근할 수 없는 .theora 경로에 표를 쓰거나 그 경로만 증거로 제출하도록 요구하지 않는다. 운영자는 필요하면 수신한 summary를 로컬 .theora/evidence/gate-test-once/에 보관할 수 있다. 마지막 goal-review는 packet의 Task별 통합 diff와 TESTS.md의 최종 소유 위치를 대조하며 다른 Task의 숨은 임시 표를 직접 읽는 절차에 의존하지 않는다. 새 영구 manifest나 일반화한 의미 중복 판정기를 만들지 않는다. 해당 Task가 바꾸는 범위 전부를 읽고 중복 그룹별로 원인을 고친다. 제거한 assertion 수만 성과로 세지 않는다.

### 2.2 cmd/theora

- Go 테스트와 실행되는 `.mjs`를 함께 대조한다. 전체 시나리오를 import·호출해 부수적으로 되풀이하는 구조를 없애고, 서버 매개변수가 필요한 작은 사례만 별도 실행한다. 일반 시나리오는 한 소유 진입점에서 한 번 실행한다.
- 동일 번들 생성/파일 복사는 기존 fixture 생성 경계 안에서 공유한다. 공유 자산은 불변이어야 하고, 파일을 고치거나 HTTP 서버·HOME·localStorage·DOM·IndexedDB 상태를 바꾸는 사례는 독립 사본/컨텍스트를 쓴다. 공유 가능한지 확인되지 않은 mutable 상태는 공유하지 않는다.
- API·직접 함수·DOM이 같은 내부 분기를 중복 고정하면 그 관찰 약속의 경계 한 곳으로 합친다. 응답 검증, 저장 상태 검증, 접근성·키보드·IME 입력 분기를 실제로 구별하는 고유 검증은 남긴다.
- 테스트 개수·prefix·특정 예전 문자열을 유지하는 것 자체를 목표로 삼지 않는다. 계약을 대표하는 남은 테스트와 TESTS.md의 대응을 유지한다.

### 2.3 engine와 gitops

기존 newFakeGit·주입 Git을 사용하고 없는 동작만 현재 engine 계약에 필요한 범위로 보충한다. fake에 실제 Git 프로세스를 숨기지 않는다. RepoGit production 어댑터나 운영 Git 실행·안전 검사는 바꾸지 않는다.

FakeGitContract의 real/fake 쌍과 RebuildSkip의 실제 이력 생성, wiki checkout·symlink·GC 경로를 전부 분류한다. engine에는 조율·상태·오류 전달을 가짜 입력/반환값으로 확인하는 사례만 남긴다. 실제 객체 형식, 변환된 checkout과 객체 원문 차이, 링크 모드, GC 뒤 객체 접근 보장은 core/gitops의 기존 TestRepository·TestOwnedWorktree·TestTreeReads·TestBuildChanged 및 위키 스모크에 대조해 **빠진 항목만** 넣는다. 이미 있는 사례는 삭제한다. engine의 어댑터 호출·오류 전달은 주입 Git으로 관찰하고 실제 저장소 의미는 gitops가 소유한다. 테스트를 옮기려고 gitops에서 engine을 역으로 import하거나 공개 fake 패키지를 만들지 않는다. engine 전체 시나리오도 복사하지 않는다.

## 3. 직접 gate와 검증 결과 재사용

### 3.1 gate 정의

이 저장소의 gate는 build → vet → structurecheck → 직접 `go test {affected} -count=1 -timeout=45m` → uicheck 순서다. 기존 cheap 구조 검사를 테스트 앞으로 옮겨 구조 실패가 긴 테스트 뒤에 발견되는 낭비도 없앤다. uicheck는 마지막으로 유지한다. 선택기·실패/취소 판정·출력 상한·전체 deadline은 유지한다.

직접 검사로 전환하는 gate-direct가 DESIGN §3.3의 gate 명령·순서·공유 timeout 문단과 §6을 같은 Task에서 고친다. 선행 engine-git의 §3.3 변경은 실제 실행 예외와 테스트 층의 책임에 한정하며 gate 전환 문단을 앞당겨 바꾸지 않는다. gate 정의를 바꾸는 Task에서는 cmd/gatetest를 남겨 둔다. 그 Task의 후보·병합 gate는 아직 base/통합 head의 예전 정의를 읽기 때문이다. 새 직접 검사 정의가 통합된 후속 Task에서 도구와 전용 테스트·문서의 현행 안내를 삭제한다. 과거 Goal 설계 기록을 현재 동작처럼 다시 쓰지 않는다.

### 3.2 이전 round 통과 패키지

기존 gateSkipDefinition·gateSkipInput·gateSkipPlan, selector의 변경 패키지 역의존 확장과 opts.Packages 합집합을 그대로 사용한다. 같은 base·같은 프로세스에서 완전한 통과 기록이 있는 무관한 패키지만 생략한다. 바뀐 패키지의 통과 이력은 현재 diff 선택을 이길 수 없다. 실패/결과 없는 패키지는 계속 포함한다.

저장소의 실제 theora.gate.json을 읽어 이 경로가 활성화되는 계약 검사를 기존 TestGateDefinition에 넣고, 기존 TestGateFeedback에서 두 후보 round의 실제 선택 목록과 생략 근거를 확인한다. 단순히 gateSkipPlan 함수의 표 검사만 통과하는 것으로 끝내지 않는다. merge tree·새 base·재시작의 보수적 경계도 기존 사례로 확인한다.

### 3.3 같은 후보의 Task checks

직접 Go 검사 한 개가 있는 정의의 후보 gate에만 적용한다. 같은 cwd·후보·환경·빌드/실행 의미를 가진 checks를 gate 파일의 Go 검사 패키지 합집합에 편입해 한 번 검사한다. 기존 opts.Packages와 checks_key를 사용한다. explicit 패키지·기본 전체 검사 및 전체 검사에 포함됨을 확정할 수 있는 유효한 focused `-run` 등 **현재 중복 입력을 해석하는 최소 범위**만 처리한다. 셸/임의 도구·다른 cwd·race/tags/count/timeout/bench/args 등 의미나 실패 조건이 다르거나 해석을 확정하지 못하면 원문 checks를 별도로 실행한다. 서로 다른 검증을 중복으로 오판하지 않는다.

통합한 checks마다 원래 argv, 충족하는 실제 명령과 그 결과 원문을 같은 gate run에서 연결하고 reviewer가 원래 checks와 대조할 수 있게 한다. 새 DB 표·영구 캐시·래퍼는 만들지 않는다. 원문 argv가 별도 실행된 것처럼 exit 결과를 만들지 않으며 실제 검사 실패·시작 오류·잘린/불완전 출력은 통과 근거가 아니다. gate 정의 없음·병합 tree에는 이 후보 전용 합침을 적용하지 않는다.

동일 후보의 checks 변경은 기존 checks_key의 재검증 조건을 지킨다. 앞의 회귀 입증용 `[base]`/`[candidate]` 검사 쌍은 기대 exit와 tree가 다르므로 합치거나 생략하지 않는다. 이전 round의 무관한 통과와 현재 checks 편입이 만나도 새 checks로 요구된 패키지/검증이 빠지지 않게 한다.

check-once는 DESIGN §4.8·§6·§7.7·§12.6, docs/core/REVIEW-PROTOCOL.md §2, OPERATOR/IMPLEMENTER-BRIEF와 designer/implementer/reviewer 안내를 같은 Task에서 고친다. 이 정본들에서 “별도 실행된 checks”와 “같은 후보의 실제 검사로 충족된 checks”를 구별한다. 실제 원문과 연결되지 않은 수행 주장은 계속 금지한다.

## 4. 재발 방지

- 기존 TestExecAllowedFiles와 소스 검사 경계에서 engine의 os/exec 예외를 제거하고, engine 테스트의 실제 Git 어댑터 생성/우회 경로를 거부한다. 별도 검사 도구를 추가하지 않는다.
- 기존 TestGateDefinition·TestGateFeedback이 실제 저장소 정의와 두 round를 함께 검사한다. 직접 검사를 래퍼로 바꾸면 재사용 활성 조건 검사가 실패해야 한다.
- TestGateTaskChecks에서 포함 관계가 있는 checks의 실제 실행 횟수 1회, 추가 패키지 포함, 다른 옵션의 별도 실행, 실패/출력 부족, checks 변경·재시작·merge·회귀 검사 쌍을 구별한다. 같은 검증을 새 별도 top-level 테스트로 또 복제하지 않는다.
- cmd 시나리오는 일반 실행과 서버 전용 실행의 소유 진입점을 분리하고, 한 발견 목록에서 중복 등록을 거부한다. 입력이 다른 고유 서버 사례는 유지한다. 의미 중복은 소유권 대응표와 독립 리뷰로 판단하며 자동으로 완전 판별한다고 주장하지 않는다.
- docs/core/TESTS.md·DESIGN §3.3과 designer의 checks 작성 기준에 소유 경계와 중복 금지를 반영한다. 구현자는 집중 검사를 수행하되 이미 엔진 gate가 맡은 전체 기계 검사를 추가 실행하지 않는다.

## 5. 하지 않는 것

운영 DB·계정·설정·실행 선택·동시 gate 수를 변경하지 않는다. 전역 semaphore, 별도 캐시 서비스, 새 의존성, 공유 fake 공개 패키지, 새 테스트 DSL/registry, 임의 시간 상한을 만들지 않는다. 테스트 cache를 켜기 위해 -count=1을 없애지 않는다. 제품의 Git 동작·저장 내구성·접근성 보장을 바꾸지 않는다. 열린 advisor/question-guidance, unbounded-runs의 stages/packet/정책 변경, chat-standby/chat-dispatch와 겹치는 파일은 엔진의 touches 배제·병합 충돌 round로 조정한다. 파일이 겹친다는 이유만으로 새 선행을 만들지 않으며, 먼저 통합된 사용자 변경(규모/실행 한도 정책 변경 포함)을 옛 문장으로 되돌리지 않는다. 이 Goal의 gate·독립 리뷰·고유 검증 보존 요구는 유지한다. 같은 원인과 관계없는 저장소 전체 테스트 정리는 포함하지 않는다. 구현자 검증과 독립 후보 gate, 서로 다른 tree 검사는 같은 검사로 취급하지 않는다.

## 6. Task

width: tasks 6 chain 4 start 3 review-deps 0

모든 Task는 명시한 중복 테스트/계약의 삭제·개명·합침을 허용한다. 고유 검증 항목은 §2 대응표로 보존한다. 전체 검사는 gate가 한다. 이 초안의 Task checks는 모두 `[]`다. 새 중복 전체 검사를 등록하지 않으며 구현자의 변경 범위 집중 검증 의무는 유지한다. 아래 checks argv의 등록 전 선실행은 필요하지 않다.

### cmd-dom — 콘솔 시나리오 중복 실행을 없앤다

읽기: 이 설계 §0~2·§4, DESIGN §3.3·§6·§18. 부족: 1-4·1-5·1-7. production 약 0~80줄, 주 변경은 테스트. 일반 시나리오와 서버 전용 검증을 분리하고 같은 본문 재실행·불변 자산의 반복 펼치기를 제거한다. mutable fixture와 HOME 격리를 유지한다. 완료: 기존 TestConsoleNavigation·TestConsoleExecution·TestConsoleDesignRoomModels 및 관련 콘솔 계약에서 고유 검증 항목이 모두 남고 각 시나리오는 소유 진입점에서 한 번만 실행된다. script 발견과 실행 목록의 중복 거부를 기존 시나리오 계약 안에서 확인한다. 삭제 전후 대응표를 제출한다.

allowed: `cmd/theora/console_`, `cmd/theora/browser_contract_test.go`, `docs/core/TESTS.md`, `docs/core/design/03-budgets.md`. touches: `cmd/theora/console_table_contract_test.go`, `cmd/theora/console_design_models_test.go`, `cmd/theora/console_route_design_source_test.mjs`, `docs/core/design/03-budgets.md`. deps: 없음. checks: `[]`.

brief — 이유: 같은 큰 본문과 불변 자산 준비가 여러 진입점에서 반복된다. 결과: 고유 검증은 유지하고 반복 실행만 없앤다. 방법: 기존 Node 실행기와 독립 DOM/API fixture의 소유 경계를 정리한다.

### cmd-contracts — 명령 계약의 중복 검증을 합친다

읽기: 이 설계 §0~2·§4, DESIGN §3.3·§12.6·§18, TESTS.md의 cmd/theora 계약. 부족: 1-5·1-7. production 약 0~80줄, 주 변경은 테스트. Go API/직접 함수/fixture 검증을 계약별로 대조해 같은 경계·입력·결과의 중복만 단일 소유 테스트로 합친다. 각 요청 전에 같은 DB/프로젝트를 다시 만드는 불필요한 준비를 줄이고 저장·재Open·동시성 계약에 필요한 독립 DB는 유지한다. 완료: 기존 TestCLICommands·TestConsoleData·TestConsoleSettings·TestConsoleScreen 등 바뀐 계약의 고유 거부·지속 상태·경합 검증이 남고 중복 항목은 삭제되며 TESTS.md의 1:1 대응이 성립한다. 전체 cmd/theora 범위를 확인한 대응표를 제출한다.

allowed: `cmd/theora/`, `docs/core/TESTS.md`, `docs/core/design/03-budgets.md`. cmd/theora의 허용은 테스트와 테스트용 fixture 정리에 한정하며 제품 동작 변경은 금지한다. touches: `cmd/theora/contracts_test.go`, `cmd/theora/tasks_contract_test.go`, `cmd/theora/fixture_contract_test.go`, `docs/core/design/03-budgets.md`. deps: 없음. checks: `[]`.

brief — 이유: 같은 내부 분기와 준비를 여러 검증 경계에서 반복한다. 결과: 각 공개 약속의 필요한 검증만 남긴다. 방법: 기존 계약 표와 fixture를 정리하고 고유 저장·거부 경계는 소유 위치에 남긴다.

### engine-git — 엔진 검사를 가짜 Git으로 바꾼다

읽기: 이 설계 §0~2·§4, DESIGN §3.3·§9.4·§15.4, TESTS.md의 engine/gitops 계약. 부족: 1-2·1-3·1-7. production 약 0줄. 실제 Git 준비·실행의 공통 helper와 RebuildSkip·FakeGitContract·wiki checkout/symlink/GC의 모든 진입점을 가짜 입력으로 바꾼다. 실제 Git 고유 검증은 gitops 기존 스모크와 중복 제거 후 빠진 항목만 이전한다. FakeGitContract의 real/fake 이중 실행 계약은 제거하고 engine의 실제 조율 계약과 gitops의 실제 Git 계약이 각각 필요한 의미를 소유한다. 완료: 기존 TestRebuild·TestWikiPublish·Task 관련 engine 계약이 성공·충돌·거부·오류를 구별하며, core/engine에서 실제 Git을 생성/실행하는 경로가 없다. TestExecAllowedFiles의 engine 예외가 없어지고 우회 어댑터도 거부한다. core/gitops의 기존 관련 스모크와 대응표가 객체 형식·CRLF·symlink·GC 고유 보장을 확인한다.

allowed: `core/engine/`, `core/gitops/`, `core/policy/tests_test.go`, `core/policy/contracts_test.go`, `core/policy/source_contract_test.go`, `docs/core/TESTS.md`, `docs/core/design/03-budgets.md`. engine/gitops 허용은 테스트·fixture에 한정하며 production Git 동작을 바꾸지 않는다. touches: `core/engine/fake_git_contract_test.go`, `core/engine/contract_rebuild_worker_test.go`, `core/engine/contract_wiki_checkout_test.go`, `core/engine/contract_wiki_symlink_test.go`, `core/engine/contract_wiki_publish_gc_test.go`, `core/gitops/smoke_test.go`, `core/gitops/smoke_fixture_test.go`, `core/policy/tests_test.go`, `core/policy/contracts_test.go`, `docs/core/TESTS.md`, `docs/core/design/03-budgets.md`. deps: 없음. checks: `[]`.

brief — 이유: engine 시나리오가 실제 Git의 준비와 프로세스 비용까지 반복한다. 결과: 엔진은 가짜 Git, 실제 Git은 어댑터 스모크 한 곳에서 검증한다. 방법: 기존 주입 인터페이스·fake·실제 스모크를 재사용하고 engine의 실행 예외를 제거한다.

### gate-direct — 직접 Go 검사로 통과 패키지 재사용을 복원한다

읽기: 이 설계 §0·§1·§3.1~3.2·§4, DESIGN §4.8·§6. 부족: 1-1·1-3. production 약 0~80줄. 저장소 gate를 §3.1의 직접 검사로 바꾸고 기존 재사용 경로가 실제 정의에서 활성화됨을 확인한다. 이 Task에서는 gatetest를 삭제하지 않는다. 완료: 기존 TestGateDefinition·TestGateFeedback의 실제 정의/두 round 사례가 무관한 통과 패키지의 미실행, 변경·역의존·실패/결과 없음 패키지의 실행과 생략 근거를 구별한다. 기존 실패·불완전 출력·base 변경·비-Go 변경·merge·새 attempt 경계는 유지한다. DESIGN §3.3의 실제 gate 문단과 §6을 이 Task에서 함께 고치며 기존 gate 정의 검사도 맞춘다.

allowed: `theora.gate.json`, `core/engine/gate_skip.go`, `core/engine/contract_gate_`, `core/engine/contracts_test.go`, `cmd/theora/uicheck_contract_test.go`, `docs/core/design/06-gate.md`, `docs/core/design/03-budgets.md`. touches: `theora.gate.json`, `docs/core/design/06-gate.md`, `docs/core/design/03-budgets.md`. deps: `cmd-dom`, `cmd-contracts`, `engine-git` — 두 패키지의 중복/실제 Git 제거가 통합되어 함께 직접 검사해도 이전의 무거운 중복 경로를 다시 실행하지 않는 테스트 구성을 소비한다. checks: `[]`.

brief — 이유: 래퍼가 기존 Go 결과 재사용의 실제 진입을 막는다. 결과: 저장소 gate에서도 기존 재사용이 작동한다. 방법: 직접 Go 검사로 복귀하고 기존 선택·기록·실패 경계를 사용한다.

### check-once — 같은 후보의 겹치는 검사를 한 번 실행한다

읽기: 이 설계 §0·§1·§3.2~3.3·§4, DESIGN §4.8·§6·§7.7·§12.6. 부족: 1-6. production 약 150~300줄. 직접 Go gate와 의미상 포함 관계가 확정되는 Task checks를 기존 패키지 합집합으로 편입하고, 원래 checks와 실제 실행 명령/원문을 같은 run·후보에 연결한다. Task checks의 literal 별도 실행 전제와 패킷 설명, DESIGN §7.7 및 REVIEW-PROTOCOL §2의 실제 원문 대조 규칙을 이 Task에서 함께 고친다. 해석 불명·의미 다른 검사는 실행하며 회귀 입증 쌍은 유지한다. 완료: 기존 TestGateTaskChecks·TestGateFeedback이 겹치는 전체/focused 검사 1회, gate 밖 추가 패키지 포함, 다른 옵션의 별도 실행, 잘못된 입력·실패·잘린 출력의 비승격, checks 변경·재시작·무관한 이전 통과·merge·base/candidate 검사 쌍을 구별한다. 원문을 실행한 것처럼 꾸미지 않고 reviewer가 각 check의 실제 근거를 따라갈 수 있다.

allowed: `core/engine/stages.go`, `core/engine/gate_`, `core/engine/contract_gate_`, `core/engine/restart_stages.go`, `core/engine/packet`, `core/engine/contracts_test.go`, `core/agent/packet`, `roles/designer/skills/draft.md`, `roles/implementer/agent.md`, `roles/reviewer/agent.md`, `docs/core/IMPLEMENTER-BRIEF.md`, `docs/core/TESTS.md`, `docs/core/design/04-execution.md`, `docs/core/design/06-gate.md`, `docs/core/design/12-roles.md`, `docs/core/design/07-agent.md`, `docs/core/REVIEW-PROTOCOL.md`, `docs/core/OPERATOR-BRIEF.md`, `core/engine/head_sync.go`. touches: `core/engine/stages.go`, `core/engine/gate_checks.go`, `roles/designer/skills/draft.md`, `roles/implementer/agent.md`, `roles/reviewer/agent.md`, `docs/core/design/04-execution.md`, `docs/core/design/06-gate.md`, `docs/core/design/12-roles.md`, `docs/core/design/07-agent.md`, `docs/core/REVIEW-PROTOCOL.md`, `docs/core/OPERATOR-BRIEF.md`. deps: `gate-direct` — 직접 Go 검사 한 개와 native 재사용이 활성인 gate 계약을 소비한다. checks: `[]`. switch_on_merge: `true` — 후속이 합쳐진 checks 근거를 이해하는 실제 엔진에서 동작해야 한다.

brief — 이유: 같은 후보의 전체 패키지를 gate와 Task checks가 다시 검사한다. 결과: 보장되는 포함 관계만 한 번의 실행으로 충족하고 증거를 연결한다. 방법: 기존 패키지 합집합·checks_key·gate 원문 조회 경계를 사용한다.

### gate-tools — 검사 래퍼를 지우고 중복 방지 계약을 고정한다

읽기: 이 설계 전체, DESIGN §3.3·§4.8·§6·§12.6. 부족: 1-1·1-3·1-7. production 순감소. 새 직접 gate를 base로 사용하는 이 Task에서 cmd/gatetest와 전용 테스트·현행 안내를 삭제한다. 현재 문서/정책을 직접 Go 검사·테스트 단일 소유권·checks 실제 근거와 맞춘다. 완료: cmd/gatetest가 없어도 기존 TestGateDefinition·TestGateFeedback·TestGateTaskChecks·TestExecAllowedFiles·TestContractList·TestUICheck가 새 계약으로 동작하고, gate 정의의 래퍼 치환 및 engine 실제 Git 부활을 fixture로 넣으면 해당 기존 검사가 실패한다. 자기 삭제/합침의 대응표 원문을 submit.summary에 넣고 남은 고유 검증을 소유 테스트와 대조한다. 전체 Task의 교차 대조는 마지막 goal-review가 Task별 통합 diff·TESTS.md로 수행하며 다른 Task의 접근 불가능한 임시 자료 합치기를 구현자에게 요구하지 않는다. 전체 검사는 gate가 한다.

allowed: `cmd/gatetest/`, `core/policy/`, `core/engine/contract_gate_`, `core/engine/contracts_test.go`, `cmd/theora/uicheck_contract_test.go`, `roles/designer/skills/draft.md`, `docs/core/TESTS.md`, `docs/core/OPERATOR-BRIEF.md`, `docs/core/design/03-budgets.md`, `docs/core/design/06-gate.md`, `docs/core/design/12-roles.md`, `docs/core/design/02-dependencies.md`. touches: `cmd/gatetest/main.go`, `docs/core/TESTS.md`, `docs/core/OPERATOR-BRIEF.md`, `docs/core/design/03-budgets.md`, `docs/core/design/06-gate.md`, `docs/core/design/12-roles.md`, `docs/core/design/02-dependencies.md`. deps: `check-once` — 그 선행의 직접 gate 기반 checks 충족 계약과 switch_on_merge로 교체된 엔진을 소비하며, 따라서 예전 base가 요구하는 gatetest를 삭제하지 않는다. checks: `[]`.

brief — 이유: 죽은 도구와 옛 예외/안내가 남으면 같은 중복 경로가 다시 생긴다. 결과: 실제 gate와 소유권 규칙이 검사로 연결된다. 방법: 도구를 지우고 기존 계약/정책 검사에 재현 입력을 합친다.

여러 Task이므로 등록 시 엔진이 마지막 goal-review를 자동 추가한다. 초안 카드에는 직접 넣지 않는다. 등록에는 최종 Markdown·Goal 카드 판본에 대한 독립 설계 PASS와 네이티브 카드 검증이 필요하다. 파일 저장만으로 PASS·등록 성공을 주장하지 않는다.
