# Exact candidate structural gate executor

이 문서는 Studio의 [`ExecuteStructuralGate`](../internal/studio/structural_gate.go) 소비 경계와 검증 근거를 설명한다. 구조 기준은 [구조 정책](code-structure-policy.md#9-기계적-gate), 실행 권한은 [Process 프로필 ADR](decisions/process-execution-profiles.md)이 정본이다. Reviewer 배정, Flow 결과 정산과 target ref publish는 이 executor의 책임이 아니다.

## 입력과 실행

- `StructuralGateCommand`는 `CandidateReference`, Prepare의 `WorktreeReceipt`, `ExecutionScope`, 승인된 absolute `GoExecutable`을 받는다.
- `StructuralGateScopeDigest(command)`로 candidate·workspace·scratch·toolchain path·profile을 묶고 `Store.ApproveProcess`의 직접 승인 또는 `Store.AuthorizeDelegatedProcess`의 파생 receipt를 scope에 연결한다. 모델의 자기 승인이나 과거 성공을 승인으로 사용하지 않는다.
- `StructuralGateAuthority.Current`는 신뢰된 internal executor에 대한 현재 Project 권한을 검사한다. Reviewer의 process deny를 우회하는 Tool API가 아니다. `Lease.Validate`는 candidate와 scratch의 현재 Flow lease 및 미정산 effect quarantine을 검사한다. 호출자는 실행 전 구간에서 lease를 유지한다.
- Scratch는 source/repository/common-dir과 별도인 승인된 task tmp다. `structural-gate` slot을 create-only로 예약하고 `intent.json`을 sync한 뒤 실행한다. 기존 slot은 성공·실패·crash 여부와 무관하게 재실행하지 않는다. 봉인 결과는 `ReadStructuralGate`로 읽고, 새 실행에는 새로 승인된 scratch가 필요하다.
- M의 checkout에서 `go build -mod=readonly -o <slot>/structurecheck[.exe] ./cmd/structurecheck`를 실행한다. Go user config, ambient Go flags/workspace, 자동 toolchain 다운로드와 dependency network fetch는 끈다. Cache/temp는 slot 내부이며 CGO는 비활성이다. Checker가 offline build되지 않으면 operational failure다.
- Build exit 0과 종료·descendant cleanup·완전한 출력이 확인된 경우에만 생성 binary를 `-root .`로 direct-run한다. 이전 binary fallback은 없다. 실행 환경은 명시적으로 구성하며 일반 Process Tool의 빈 환경과 출력 cap은 유지한다.

## Exact tree와 evidence

### Task 범위 위임 owner

운영자는 `Store.DelegateProcess`에서 Project/Goal/Task와 intent digest, repository, workspace/scratch root, absolute Go 실행 경로, 허용 종류(`gate`, `process`), profile/risk/policy, 명시 만료를 한 번 승인할 수 있다. `Target`은 승인 당시 integration 설정의 intent binding이며 target ref를 변경할 권한을 부여하지 않는다. 동일 command는 같은 불변 receipt를 반환하며 현재 head를 교체하려면 `Expected` CAS가 일치해야 한다.

신뢰된 composition은 현재 Flow claim과 실제 경로 예약을 검사한 뒤 운영자 identity 인수 없이 `AuthorizeDelegatedProcess`를 호출한다. Gate 요청은 실제 `StructuralGateCommand`를 전달하며 owner가 command digest, 저장소, Go 경로, Goal/Task 및 물리 경로를 위임 범위와 대조한다. Gate Crew는 implementer/fixer로 제한한다. 일반 process는 Crew의 `process.run` 권한을 별도로 요구하고 Reviewer를 거부하며, 파생 승인에 고정한 Run/Task/Crew가 Agent admission과 같아야 한다. 다른 Run의 continuation은 현재 claim에 대한 새 파생 승인을 받아야 한다.

Gate scratch는 candidate worktree와 Git common storage에서 분리한다. 저장소 내부 경로는 host 예약 영역인 `.theora/scratch/<task-or-run>`만 허용하며, physical path·Flow lease·delegated scope 검증과 create-only slot 규칙을 그대로 적용한다. 일반 source 하위 경로를 scratch로 채택하지 않는다.

한 Task 위임은 범위 안의 후속 candidate에 새 exact receipt를 발급할 수 있다. 각 receipt는 부모 위임, 실제 Run/Crew/경로와 exact scope digest를 보존한다. 폐기·대체·만료된 부모는 파생 승인 admission과 Gate dispatch에서도 거부하며 이전 위임으로 fallback하지 않는다. 이 위임은 trusted-local의 파일·credential 격리 부재를 바꾸지 않고, 이미 시작한 effect를 종료·성공 처리하지 않는다. Bridge의 최초 승인 UI와 자동 소비 연결은 [개발 세션](development-session.md#admission-승인-종료)을 따른다.

`ReadCandidate`의 C/H/M provenance와 Prepare workspace ownership을 검사한다. Build 전, checker 실행 전, checker 종료 후 clean checkout과 literal Git blob byte를 검증한다. Ignored/untracked 변경, hidden index flag, source symlink, checkout filter로 변환된 byte는 실패 폐쇄한다. Binary digest도 실행 전후 비교한다. 이 검사는 trusted-local 코드의 적대적 동시 변경을 격리하는 sandbox가 아니며 exclusive lease·신뢰 코드 승인 전제를 대체하지 않는다.

`StructuralGateReference{Path, Digest}`는 create-only `receipt.json`의 SHA-256 identity다. `ReadStructuralGate(reference)`는 digest와 canonical artifact encoding을 검증한다. Artifact에는 다음을 보존한다.

- Candidate reference, H/M commit/tree, command와 Project approval snapshot.
- Build/check 각각의 executable/digest, stdout·stderr 원본, exit, cancel/Wait/drain/descendant evidence.
- `pass`, `hard_violation`, `operational_failure` 구분, policy revision과 soft warning 수.
- Review가 소비할 전체 checker JSON은 `artifact.Check.Stdout`에 있다. Soft finding을 축약하거나 삭제하지 않는다.

Checker JSON은 전체 깊이에서 중복 key와 malformed UTF-8을 거부하고, schema의 lowercase ASCII field name만 허용하여 decoder의 case/Unicode alias가 finding을 덮어쓰지 못하게 한다. 검증은 원본 stdout을 변경하지 않으며 추가 report detail과 soft finding은 그대로 보존한다.

Exit 0/1은 완전한 report와 blocking finding 수가 일치해야 각각 pass/violation이 된다. Exit 2·잘못된 JSON·summary 모순·출력 truncation·cleanup 불확실성·candidate 변경은 operational failure다. Gate report에는 각 stream당 32 MiB의 별도 bounded cap을 적용하며 기존 Tool의 32 KiB 제한은 바꾸지 않는다. 불완전한 검사를 Task 성공으로 정산하지 않는다. Effect 정산은 별도로 판단한다. 미기동(PID 없음), 또는 종료·후손 정리·drain이 확인된 process만 정산하며 취소나 report 오류는 성공 판정 없이 새 시도를 허용하는 중단 근거다. Receipt 저장 실패 또는 intent만 남은 crash와 cleanup 미확인은 reconciliation 대상이다.

Literal byte 검사는 Git object format에 맞는 blob header와 파일 bytes를 직접 hash한다. `ls-tree`로 얻은 exact object ID와 비교하며 파일마다 Git subprocess를 만들지 않는다. SHA-1/SHA-256, regular file·physical parent 확인을 유지하고 context 취소를 byte 불일치로 표시하지 않는다. `ConfirmStructuralGateStopped`는 configured scratch의 봉인 receipt와 intent·candidate·approval binding을 읽으며 과거 결과를 재실행하거나 수정하지 않는다.

## 소비 예와 검증 근거

M6-T12의 Reviewer packet은 반환된 reference를 보존하고 `ReadStructuralGate` 결과의 candidate/tree와 Review 대상을 일치시킨 뒤 `Check.Stdout` 전체를 입력으로 전달한다. 실행 오류 receipt도 버리지 않는다. Gate 실행 성공은 개발 Task 완료가 아니며 publish는 아직 연결하지 않는다.

원 `ReviewerPacket.Report.Stdout`은 byte 단위로 그대로 보존한다. 모델 컨텍스트에서는 전체 보고서의 반복되는 파일·함수 metric field 이름을 column 목록으로 한 번 표현하고 각 값을 배열로 전달한다. 모든 파일, 함수, position, metric, finding, exception과 추가 field를 유지하는 무손실 표현이며 크기가 줄지 않으면 원 표현을 쓴다. 추가 field가 있는 metric record는 named object로 그대로 전달한다. 고정 컨텍스트에 반복 field 이름을 중복 주입해 작은 변경의 Review를 막는 문제를 해결하며 context limit·모델·역할·도구 권한을 변경하지 않는다.

M6-T11 base는 `da7812e3a68f1c90c09faba128143e1256e4e9b2`다. 최종 head/tree와 독립 review·통합 receipt는 relay가 소유한다.

Windows/amd64 native 검증:

- `TestStructuralGate*`: 실제 candidate checker의 fresh build/direct-run, 32 KiB 초과 report, soft/hard/operational 구분, build 실패와 stale binary, 승인·취소·crash slot, candidate 변경, evidence 변조, 환경 canary, 불완전한 process/report 거부.
- `TestCandidate*`: 기존 Prepare/retention/conflict 회귀.
- Studio의 나머지 테스트는 기존 Git workspace fixture를 제외한 별도 실행에서 통과했다. 기존 Process의 환경·Job·cancel·출력·descendant 검증을 포함한다.
- `go vet ./internal/studio`, fresh `go build` 후 checker direct-run, `gofmt`와 `git diff --check`.

Checker 실행 단계에 도달해야 하는 테스트는 `requireStructuralGateCheckerExecution`으로 Windows/amd64에 한정한다. Linux/amd64의 `settleProcessGroup`은 정상 build 종료에도 descendant escape 가능성을 배제하지 못하므로 Gate는 `operational_failure`와 `ToolEffectUnknown`을 보존하고 checker를 실행하지 않는다. `TestStructuralGateLinuxBuildRemainsFailClosed`는 build exit 0, descendant 불확실성, checker 미실행, candidate binding과 slot 재실행 거부를 검증한다. Build 실패·승인 거부 테스트는 두 지원 플랫폼에서 실행하며 순수 report/process evidence 검증에는 플랫폼 제한을 두지 않는다.

이번 Windows 세션에서 Linux/amd64는 `go test -c` compile-only이며 Linux 전용 테스트의 native PASS나 활성화 근거가 아니다. Review round 1의 P2는 테스트 실행 범위 오류로 수용했으며 production descendant 종료 evidence 조건은 변경하지 않았다. 재검증 evidence는 relay tmp의 `review-r1-tests.txt`(Windows Gate·process-group 회귀), `review-r1-linux.test`(Linux compile-only), `review-r1-structure.json`과 `review-r1-structure-stderr.txt`(fresh 구조 검사)다.

Attempt evidence는 relay tmp의 `gate-focused.txt`, `gate-final.txt`, `process-focused.txt`, `studio-regression.txt`, `structure-report.json`, `structure-stderr.txt`에 있다. 전체 suite 단일 실행은 PASS라고 주장하지 않는다. 기존 긴 이름의 Implementation/Worktree fixture는 주입된 tmp에서 Git for Windows의 `$GIT_DIR too big` 제한을 만난다. 같은 tmp의 drive alias는 일반 Process fixture의 Git ancestor 거부를 피하지만 Git worktree의 physical identity가 달라지므로 candidate fixture에는 쓰지 않았다. 이 환경 제한 때문에 기존 검증의 안전 조건을 완화하지 않았다.
