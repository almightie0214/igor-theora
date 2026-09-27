# Bridge 개발 stage 실행

Bridge의 개발 executor composition과 정상 owner API 연결을 설명한다. Flow가 Graph·claim·reservation·완료를, Crew가 역할·Tool 권한을, Studio가 model·Git 실행과 immutable evidence를 소유한다. 계속 실행되는 운영 UI/session loop와 자동 triage는 이 경계의 책임이 아니다.

## 입력과 실행

[`AgentBinding.Development`](../internal/bridge/development_dispatch.go)의 `DevelopmentBinding`은 trusted executor 설정이다. `Stage`는 현재 claim의 immutable development node binding과 같아야 한다. 일반 model output의 outcome 문자열을 개발 성공으로 바꾸지 않는다. `DispatchNext`와 `DispatchReady`는 기존 claim lease renewal 및 runtime stop/drain을 공유한다.

운영 세션은 전체 GoalBundle의 모든 stage binding을 미리 조립하지 않는다. Flow의 공통 `WorkRequirement` 후보 하나에서 현재 Node/stage, 원 payload, 배정·continuation과 target key를 읽어 해당 executor 하나의 host 설정·Studio resource 계획을 만든다. 새 모델 업무와 Gate principal에만 고정 Crew revision을 붙이고 claim은 같은 `WorkRequirement` digest를 재검증한다. 기존 Studio admission이 있으면 최신 Crew 선택보다 원 snapshot 복원을 우선한다.

- `GitRepository`는 승인된 physical source checkout, `IntegrationGitTarget`은 `PinIntegrationGitTarget`으로 고정한 별도 local bare target이다. Bridge는 이 둘과 pin identity를 먼저 검증한 뒤 없는 `WorktreeRoot`·`ScratchRoot`만 멱등 생성하고 physical path를 재검증한다. `WorktreeRoot`는 Studio 전용 할당 공간이다. Flow resource claim은 해당 write path와 source object-store effect key인 `GitRepository`를 포함한다. Publish는 추가로 `IntegrationGitTarget.RepositoryRefKey` effect key를 요구한다.
- Implement는 `PrepareImplementationHead`로 실제 target head와 필요한 objects를 관측·import하고 독립 worktree를 할당한다. Source ref는 이동하지 않는다. 따라서 연속 Task의 base가 오래된 source main으로 돌아가지 않는다.
- Implement/Fix의 모델은 Crew가 허용한 native Tool로 작업한다. `workspace.patch`는 기존 파일의 여러 hunk와 여러 파일 생성/수정/삭제를 한 호출로 처리한다. `process.run`은 `ProcessTools` 설정과 trusted `BindProcess`가 제공한 정상 operator approval·실행 scope·현재 lease를 요구한다. 일반 명령마다 새 승인을 요구하지 않으며 Reviewer에는 두 권한을 부여하지 않는다. [Tool 계약과 trusted-local 제한](studio-tools.md)을 따른다. 모델은 summary와 필요한 finding disposition만 제출하며 ImplementationReference를 만들지 않는다. Studio가 terminal submission·Tool 정산·prospective Git tree를 봉인하면 Flow가 workspace 보호를 `finalize_implementation` Node에 인계한다. 그 비모델 Node가 create-only commit intent를 정산하고 immutable implementation을 보존한 뒤에만 Prepare가 열린다.
- Prepare는 claim의 `implementation` reference와 `target` key를 읽는다. `target` payload는 pinned `IntegrationGitTarget.RepositoryRefKey`의 JSON string이다. 과거 H를 입력으로 재사용하지 않고 매번 실제 target H를 관측한다. T06의 object transport·candidate 검증·conflict evidence를 그대로 소비한다.
- Gate는 trusted `Gate` command와 현재 operator 승인 callback `GateCurrent`를 요구한다. Candidate는 claim preparation과 같아야 하고 checkout·scratch는 현재 Gate claim의 lease로 검증한다. Prepare ownership provenance와 Gate의 active lease를 혼동하지 않는다. Studio가 fresh checker를 build/direct-run하며 exact report를 Flow `ReviewGateEvidence`로 전달한다.
- Review는 `AdmitReviewer`로 별도 Lane을 만들고 exact C/H/M/tree, gate report, Task objective와 specification Artifact를 봉인한다. `SourcePaths`는 trusted 선택이며 workspace write/process를 허용하지 않는다. Bridge는 packet binding과 `DevelopmentReviewSubmission`만 전달하고 Flow workflow가 `LoopOutput`의 `pass`/`fail`을 `pass`/`changes_requested`로 해석한다. 각 finding string은 strict JSON `flow.ReviewFinding`이며 duplicate/unknown fields, malformed/path-invalid findings를 permissive decode로 지우지 않는다.

## Coding process 승인

초기 개발 단계의 코드 실행 권한은 전체 액세스(trusted-local)를 기본으로 한다. 작업별 허용 확인, 권한 유효 기간과 승인 미리보기 만료는 없다. 실행은 현재 PC 사용자 권한으로 수행하며, Flow의 작업 범위·자원 예약·취소와 토큰 예산, Crew 역할별 도구 계약은 유지한다. Studio가 현재 Task intent와 호스트 설정에 묶인 불변 실행 권한을 자동 기록하고 Run별 exact receipt를 파생한다. 기존 기록과 미정산 효과는 변경하거나 초기화하지 않는다. 서버의 process/Gate binding이 Flow claim 검증 뒤 Studio `DevelopmentAccess`를 호출하므로 브라우저의 권한 발급 요청 없이 실행된다.

## Findings와 expansion

Review/Gate finding과 conflict Fix action의 source settlement는 Flow가 deterministic triage를 설치한다. Bridge triage executor는 exact source와 implementation provenance를 `PrepareFixAssignment`로 인증하고 sealed assignment 결과만 제출한다. Flow가 그 assignment Artifact와 `Round+1` Fix successor를 같은 transaction에서 수락하며 Bridge는 다음 Node나 `Consumes` lineage를 계산하지 않는다. 자동 severity→권한 추론이나 Reviewer 자신의 assignment 승인은 없다. Gate violation은 Gate-backed assignment를 사용하며 Review verdict를 위조하지 않는다.

Fix admission은 기존 `ReadFixAssignment`와 `AdmitFix`를 사용한다. `FixPreviousLane`은 trusted predecessor fence다. Local finding은 기존 Crew/Lane/workspace를 유지하고 `Workspace` ownership receipt를 현재 lease로 검증한다. Structural/context/repeated finding은 Fixer 역할과 새 독립 worktree/Lane을 사용한다. `CaptureFixImplementation`은 ownership receipt를 바꾸지 않고 새 Artifact의 provenance만 현재 admitted Fix Run에 묶는다. Budget account·unknown effect·private continuation 규칙은 기존 Fix owner가 유지한다. Isolated Fix의 재개·대체 시도는 Flow가 인증한 `ContinuationRun`/`ReplacedRuns` manifest와 supplied `Workspace` receipt로 이전 checkout을 선택하며 새 checkout을 할당하지 않는다. Studio는 모델 호출 전에 allocation receipt와 실제 Git registration을 다시 검증한다. Capture는 fixed implementation Artifact의 predecessor provenance/owner 및 commit ancestry를 확인하므로 최초 allocation Base로 되돌린 checkout을 새 Fix로 수락하지 않는다.

계정 선택·예약에서 현재 계정을 확보하지 못하면 Studio는 `account_unavailable` 비전송 진단과 계정별 blocker를 보존하고 Bridge는 Flow의 기존 `cancelled` 결과와 Task hold를 한 transaction으로 연결한다. 후속 Task 실행 요청은 현재 Crew·권한·budget·workspace·effect fence를 확인한 뒤 기존 workspace와 완료 Tool 근거를 보존한 새 Run을 만든다. account auth·catalog·quota·capacity는 새 Run의 Studio selection에서 다시 검사한다. 동일 Agent·Role 계약·Tool 권한에서 Route만 바뀐 Crew 자료만 허용하며 원 모델 호출은 재전송하지 않는다.

일반 admission, session 계획과 Fix workspace 재사용은 모두 Bridge의 단일 Flow→Studio 변환과 Studio `CaptureNodeRunRequest` 검증을 통과한다. Identity와 graph/input/policy JSON, 원 input payload·digest·source 및 continuation 자료를 보존하며 payload/checkpoint를 표시용 문자열로 재인코딩하지 않는다. Studio DTO가 소비하지 않는 Flow resource·integration 권한은 변환하지 않는다. 잘못된 Node/binding/payload 자료는 workspace 선택 전 `ErrConflict`로 거부한다.

Commit metadata는 checkout의 sibling slot에 기록된다. 현재 claim은 checkout뿐 아니라 그 allocation metadata 경로(예: `filepath.Dir(Workspace.Path)`)도 포함해야 한다. `CommitImplementation`은 첫 intent 생성 전에 metadata slot lease를 별도로 검증하며 checkout-only lease를 parent 쓰기 권한으로 확대하지 않는다.

## 모델 admission 이전 worktree 할당 복구

Windows에서 `git worktree add`는 checkout child의 `GIT_DIR`에 입력 경로와 `/.git`을
붙인다. Git for Windows의 `setup_explicit_git_dir`는 `core.longpaths`와 별도로
이 문자열을 220바이트로 제한한다. Studio는 저장소 기준 상대 경로 인자를 사용하며
receipt·Flow 예약의 절대 물리 경로, Task/Run identity와 branch는 바꾸지 않는다.
상대 경로도 한계를 넘으면 intent·branch 생성 전에 명시적으로 거부한다.

정식 `DispatchNext`/session dispatch와 `/api/development/wake`는 Flow의
`PendingExecutionOperations` 및 `ReadExecutionOperationSource`로 원 `workspace`
operation과 현재 source를 조회한다. Studio `ObserveWorkspaceOperation`은 admission과
allocation intent/receipt를 분리해 확인한다. 원 intent에 기록된
base/branch/path, configured source와 실제 Git 등록을 대조한다. Branch만 있으면
그 branch가 원 base를 가리키고 다른 checkout에 사용되지 않을 때 같은 위치에서
할당을 완료한다. 이미 등록된 checkout은 owner lock·back pointer·branch·index를
검증해 파일과 index를 보존하고 receipt만 완성한다. Foreign/live workspace,
손상된 기록·index, 다른 operation 또는 미정산 호출은 그대로 거부한다.

Git 복구 중에는 기존 Task 자원과 source operation 예약을 유지한다. Studio receipt를
확인한 Flow가 기존 command/operation receipt에 근거를 기록하고 해당 slot 해제와
같은 Node의 pending 전환을 원자적으로 수행한다. 원 실패 결과·intent·branch·파일을
덮어쓰거나 no-effect로 바꾸지 않는다. 다음 claim의 `ReplacedRuns`로 원 receipt를
찾아 같은 workspace를 사용하며, 새 model admission과 구현 산출물은 새 claim에
귀속한다. 최초 model admission 전 실패였으므로 이전 Lane이나 호출을 만들지 않는다.
후속 claim이 원 workspace를 여는 중 또는 admission 전에 다시 실패해도 원 allocation과
현재 정산할 operation의 Run을 구분한다. 봉인된 predecessor와 기존 확인 receipt로 원
workspace를 확인하며 새 할당을 만들지 않는다. 당시 workspace operation이 이미 settled여도
현재 Run의 quarantine과 admission 부재를 확인한 뒤에만 정산한다. Fix의 retained workspace도
원 assignment/allocation을 확인하며 같은 operation ID를 직접 재실행해 보호를 우회하지 않는다.
모델 admission 전 취소와 deterministic Finalize·Prepare 취소를 원 unknown 결과의
`Reason: cancelled`로 보존한다. 취소된 작업의 남은 Git 효과와 후속 workflow를 여는
정산은 현재 Task의 명시적 실행 요청을 요구한다. 이미 완료된 receipt의 물리 효과 확인은
자동으로 기록할 수 있지만, 그 확인만으로 취소된 Node를 성공 처리하거나 후속 업무를 열지 않는다.
원 allocation receipt가 존재하거나 project wake·unpause가 발생한 것만으로 재개하지 않는다.
Studio admission이 이미 존재하는 중단은 workspace만 정산해 새 Run을 여는 대상이 아니다.
현재 admission 관측은 원 workspace acknowledgement를 덮어쓰지 않으며, 해당 작업의 원
manifest·결과·자원 보호를 유지한 채 모델 owner의 근거 확인을 요구한다. 이 거절 때문에
독립 Task의 일반 admission까지 중단하지 않는다.
Pause·scope·budget·target 통합 fence는 계속 적용된다. `ReconcileWorkspaceOperation`의
실제 효과 직전 기존 Flow recovery lease와 현재 Crew를 다시 검사한다. 완료 receipt 조회와
새 mutation의 허가를 혼동하지 않는다. Git 완료 후 Flow commit 실패도 기존 reservation을
남긴 채 같은 owner receipt로 정산한다. 별도 복구 DB, clone, migration은 없다.
이후 Graph effect 조회와 통합 자원 정산도 원 result digest에 일치하는 확인 receipt를
참조한다. 정산된 과거 할당을 다시 unknown으로 누적하거나 빈 자원을 no-effect로 추정하지 않는다.
원 Agent의 권한 철회·역할 변경은 그 operation의 보호를 유지하는 거절이다. 저장소 조회나
원본 손상 오류와 구분하며, 이 거절만으로 독립 Agent·Task의 정상 admission까지 중단하지 않는다.
인증된 native Git 실패 receipt의 재생도 해당 operation의 거절로 분류한다. 설정이 바뀌었어도
실패한 command를 다시 실행하지 않으며, 기록된 실패 때문에 독립 Task의 admission을 막지 않는다.
현재 context·파일 조회·새 실행의 infrastructure 오류는 이 분류로 숨기지 않는다.

## Publish와 재개

Review pass 정산 전에 Studio candidate·gate·implementation과 configured target 근거를 확보하고 `SettleCommand.ReviewIntegration`으로 전달한다. Flow가 같은 branch/round의 Publish leaf와 reservation을 선택·검증하고 Review 결과와 readiness를 한 transaction에 기록한다. 정산 이후 별도의 Graph·queue 조회나 readiness callback은 없다. 이 준비는 mutation 권한이 아니다. Publish는 새 `AdmitIntegration`의 capability를 한 번 소비하고 Studio `ExecuteIntegration`에서 object staging→expected-old non-force ref update를 수행한다. Target/tree/pin 불일치나 staging 실패를 성공으로 정산하지 않는다.

Staging 중 H 변경은 아직 ref writer를 호출하지 않은 Studio executor의 `not_started` evidence로만 기존 head-changed expansion에 전달한다. 새 Prepare는 실제 target H를 다시 관측하고 새 Gate/Review를 거친다. Ref writer 호출 뒤 unknown/error는 head-changed로 추측하지 않는다.

Update acknowledgement는 완료가 아니다. `ReconcileIntegrationIntent`로 exact ref/tree를 읽고 `IntegrationConfirmationCommand`→Flow `ConfirmIntegration`이 성공해야 Task가 완료된다. 게시 intent의 응답 유실·reopen은 [기존 admission의 publication 확인](../internal/bridge/development_publication_recovery.go)이 원 intent와 pinned target으로 read-only reconciliation을 수행한다. 사용자가 별도 intent ID를 골라 단계 API를 호출하지 않는다. 과거 capability를 복원하거나 workspace/target reservation을 강제로 release하지 않는다. Review의 외부 근거 조회 실패는 성공 정산 전에 반환하며 readiness 저장 실패는 Review 정산까지 rollback한다. Review commit 이후에는 재시작한 session의 기존 admission loop가 준비된 Publish를 이어받고 Review를 다시 실행하지 않는다. 미정산 실행 복구를 이 readiness로 우회하지 않는다.

Gate의 이미 완료된 receipt는 현재 approval·process 재실행 전에 원 identity로 회수한다. 실제 pass 뒤 Flow 정산이 유실되어 원 Run에 unknown 중단 결과가 남은 경우에도 `AcceptExecutionOperationResult`가 그 결과를 보존한 별도 owner acceptance로 원 producer의 Gate Artifact와 후속 Review를 연결한다.

실제 `hard_violation`도 같은 owner acceptance로 회수한다. Flow는 원 Gate 보고서에 묶인 pending triage를 설치하고, 새 Gate-backed assignment가 정산될 때만 Fix successor를 연다. 결과와 assignment receipt는 각각 exact replay되며 중단 Run의 원 result·claim은 변경하지 않는다. 공개 Run 상세는 별도로 수락된 repair 보고서를 함께 표시한다. 검사를 재실행하거나 실패 receipt를 pass로 바꾸지 않고, 다른 미정산 효과가 없을 때만 해당 격리 slot을 해제한다.

운영 오류나 미착수 검사를 새로 실행하려면 [정식 Task 실행 요청](development-session.md)이 필요하다. Flow `ContinueOwnerGate`는 원 구현을 보존한 새 Prepare/Gate/Review/Publish를 같은 semantic round에 등록한다. 원 Gate 결과나 누적 budget을 초기화하지 않으며, 취소된 원 Run은 그대로 남는다. Bridge는 원 owner 증명을 연결하고 다음 단계와 재개 수락은 Flow가 결정한다.

## 검증

Windows local HTTP model fixture와 실제 임시 Git을 사용하는 회귀:

```text
go test -tags theora_fixture ./internal/bridge -run TestDevelopment -count=1
go test ./internal/bridge ./internal/flow ./internal/studio -count=1
go vet -tags theora_fixture ./internal/bridge ./internal/flow ./internal/studio
```

전체 Task, local/isolated Fix와 재검토, stale checkout·scratch lease, 실제 target 외부 변경 후 재준비, lost publish response·reopen reconciliation, 서로 다른 source/target에서 연속 두 Task의 base/H lineage를 검증한다. Fixture는 정상 Publish/claim/settlement/approval API를 사용하며 DB seed·SQL lifecycle 활성화·prebuilt implementation success receipt를 사용하지 않는다. 이는 live provider/self-hosting PASS나 relay 소유 독립 review·Git 통합 완료를 뜻하지 않는다.
