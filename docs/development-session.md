# 운영 개발 세션

정식 운영 기동은 [Maestro supervised runtime](supervised-development-runtime.md)이다.
같은 개발 loop를 Maestro가 감시하는 Bridge의 기존 owner runtime에 연결한다.
아래 foreground 및 library entry point는 독립 host composition을 위한 경계다.

`cmd/bridge`의 foreground 개발 세션은 하나의 exclusive data lease와 같은 Flow/Crew/Studio runtime으로 local UI와 개발 stage를 실행한다. Maestro의 다른 process를 시작하거나 같은 data directory를 별도 UI process에서 열지 않는다.

```text
bridge --data-dir <private-data> --spawn-id <32-hex-id> --development-session-config <trusted-json> --session-channel <inherited-private-pipe-handle>
```

호출자는 OS의 private pipe를 만들고 쓰기 handle을 자식에게 상속한다. Windows는 handle 값, Unix는 file descriptor 값이다. 세션은 그 pipe에 `Origin`과 ephemeral `Bearer` JSON 한 건을 전달하며 일반 stdout에는 loopback Origin만 출력한다. stdin/stdout/stderr, disk file 및 console handle은 bearer 전달에 사용할 수 없다. 운영자는 받은 bearer를 UI의 현재 Project 연결에 입력한다. Browser memory에서만 사용하며 URL, 일반 log, config file, browser storage에 저장하지 않는다. Library embedder는 `StartDevelopmentSession`의 반환값을 같은 신뢰 경계로 전달한다.

## Trusted configuration

정확한 JSON 형식은 `internal/bridge/session_config.go`의 `DevelopmentSessionConfig`다. Secret·OAuth token은 포함하지 않는다.

일반 UI의 폴더 등록·최근 프로젝트·프로젝트별 실행 연결은 [프로젝트 폴더 계약](project-folders.md)을 따른다. 아래 `API.Development`는 초기 host 프로젝트의 설정이며 새 폴더 연결은 같은 owner runtime 안에서 검증된 설정과 기존 실행 경로를 연결한다.

일반 운영 UI의 프로젝트 실행은 `API.Development`에 source/root/target pin/toolchain을 한 번 설정한다. `theora-ui`와 `StartLocalAPI`가 이 설정을 기존 개발 세션에 연결하며, 이후 일반 등록된 Task의 입력과 stage binding을 현재 Crew Agent/Role에서 구성한다. 이 모드는 `Tasks`의 개별 binding과 함께 사용할 수 없다. 개별 executor를 명시적으로 구성하는 아래 `Tasks` 모드는 별도 host composition 용도이며, 두 binding 소스를 섞지 않는다.

세션의 admission loop는 Flow `QueryAdmissionWork`가 반환한 dependency-ready 항목만 후보별로 준비한다. 각 후보의 graph/input/assignment/continuation/scope/policy digest와 물리 resource 계획을 `ProjectClaimCommand.ExpectedWork`와 함께 제출하며, claim에서 달라졌으면 새 command identity로 다시 준비한다. 자원 점유와 retry deadline은 digest 변경이 아니라 `resource_wait`와 wake-up 시각으로 남는다. Flow는 current Crew revision에서 Agent를 선택하고 실행 시도별 claim과 함께 고정한다. 같은 시도의 준비된 호출은 exact 배정과 manifest를 복원하지만, 새 시도는 현재 가능한 Agent와 설정을 선택하면서 기존 Studio Session·업무 공간·누적 회계를 이어간다. 원 작성자 기록은 provenance와 독립 리뷰 배제에 남으며, 삭제되거나 사용할 수 없는 Agent를 새 실행의 필수 조건으로 삼지 않는다. Input/Prepare/Publish는 모델 직원을 선택하지 않고 Gate는 별도의 process principal만 고정·사용 시점에 재검사한다. 따라서 아직 ready가 아닌 Review/Fix 설정 오류가 현재 Implement 후보를 막지 않는다.

프로젝트 실행의 모델 호출은 Studio가 현재 계정·catalog·quota·credential과 NodeRun claim을 검사하고, 선택·intent·response·usage·effect evidence를 한 operation identity로 저장한다. Flow에는 호출 route나 hold를 초기화하지 않는다.

- `API`: Project, principal, authority revision, mutation/admin 권한, Crew/Project 실행 상한과 허용된 계정 목록. UI는 이 권한을 바꿀 수 없다.
- `Tasks`: 정확한 Goal/Task마다 stage별 `AgentBinding`, 절대 physical source `GitRepository`, Studio allocation root, 별도 scratch root, pinned `IntegrationGitTarget`, Go executable을 고정한다. Target pin은 `studio.PinIntegrationGitTarget`의 결과를 사용하며 시작할 때 현재 directory identity와 다시 대조한다. 대상 repository를 자동 생성하거나 교체된 pin을 자동 수선하지 않는다.
- `Stages`: Implement/Prepare/Gate/Review/Fix/Publish를 해당 Flow stage와 executor key에 명시적으로 연결한다. 한 Task의 stages는 같은 source/root/scratch/target을 사용한다. Flow는 새 모델 업무의 선택에 사용한 Crew revision/digest를 배정과 함께 고정한다. 동일 업무의 continuation/retry는 Flow 배정과 Studio WorkSession에서 이전 manifest의 정확한 Crew·workspace·Lane 및 누적 budget을 유지한다.
- `InputNode`, `InputExecutor`, `Specification`: 운영자가 제공한 개발 입력 producer다. 정확한 specification/workspace/target output 계약만 지원한다. 구현·검토·Gate·게시 evidence를 입력 설정으로 공급할 수 없다.
- `TriageExecutor`: Flow graph의 `Development.ReviewTriage`에 고정한 운영자 executor와 일치한다. Flow는 Review 실패마다 새 ordinary triage Node를 생성한다. Flow가 해당 round의 exact Review provenance와 입력을 인증하고 원 구현자에게 지적 검증·수정을 자동 배정한다. 지적별 처리 근거는 다음 독립 Reviewer에게 전달한다. Lineage·implementation digest·round는 owner 자료로 구성한다. 모델 Reviewer가 자신의 write 권한을 승인하지 않는다.

독립 Task는 같은 physical source repository와 host roots를 공유하고 Studio가 계획한 Task별 하위 worktree/scratch 영역에서 병렬 실행한다. Task별 clone은 필요하지 않다. Flow는 생성 전에 이 독립 영역을 예약하며 Studio는 해당 예약을 검증한 뒤 컨테이너와 Run별 할당을 생성한다. 같은 업무의 resume/Fix는 Studio WorkSession이 확인한 기존 workspace allocation과 scratch를 예약에 포함해 수정 파일을 보존한다.

공유 Git 효과는 `ExecutionResources.OperationKeys`에 허용 범위를 고정하고, 실제 workspace 준비·submission seal·비모델 commit/capture·candidate 준비·검사·게시 구간마다 Flow가 별도로 예약·정산한다. 이 목록은 즉시 쓰기 권한이나 Crew 권한 확대가 아니다. 임의 명령을 허용하는 trusted-local `process.run`도 실제 process 전체 수명 동안 repository 예약을 유지한다. 모델 호출이나 승인 대기는 repository를 점유하지 않는다. 실행 전 실패는 no-effect 근거로 정산하며, 실제 미정산 효과는 재시작 뒤에도 보존한다. 원 native receipt가 완료를 증명하면 같은 Run의 승계 claim이 그 digest로 Flow 정산을 이어간다. Gate 중단 확인은 기존 Studio sealed cleanup 근거에 해당 Gate operation만 함께 정산하며 다른 효과는 해제하지 않는다. Target별 finalization/Prepare/Gate/Review/Publish 순차 예약과 exact candidate 조건은 그대로 유지한다.

같은 repository key의 모든 blocker가 현재 claim·scope·자원 범위로 인증되는 live owner일 때만 기존 예약 경로에서 취소 가능한 대기를 한다. DB transaction과 admission lock은 기다리는 동안 유지하지 않는다. 하나라도 unknown·stale·보호 상태이면 대기로 바꾸거나 해제하지 않는다. Process 재검증은 같은 claim 전체가 아니라 현재 native call의 정확한 operation만 자기 예약으로 인정하며, 예약 후 실제 effect 전에 현재 실행 권한을 다시 확인한다.

## Admission, 승인, 종료

신규 Task에 선언된 bootstrap conflict repair policy가 있으면 최초 위임의 `Repair`에 전체 policy를
봉인하고 허용 action·최대 repair admission 수를 표시한다. 동일 Task 범위와 현재 Crew 권한·누적
예산 안의 repair만 자동 판단·전달한다. nil Repair는 생략하며 기존 repair 없는 Task의 scope digest를
바꾸지 않는다. 정책 추가·변경은 새 명시 위임을 요구하고 기존 Graph를 자동으로 rewrite하지 않는다.

등록과 scope/policy 승인은 UI의 기존 owner command를 사용한다. Owner 변경 또는 개별 실행 결과는 Flow runner를 깨워 현재 ready 후보를 다시 계산한다. 느린 형제 Run의 종료를 기다리지 않는다. 승인 범위 밖 Task는 시작하지 않는다. 실행 중 scope/설정을 바꾸어도 기존 manifest는 바뀌지 않는다.

초기 개발 단계의 코드 실행 권한은 전체 액세스(trusted-local)를 기본으로 한다. 작업별 허용 확인, 권한 유효 기간과 승인 미리보기 만료는 없다. 실행은 현재 PC 사용자 권한으로 수행하며, Flow의 작업 범위·자원 예약·취소와 토큰 예산, Crew 역할별 도구 계약은 유지한다. Studio가 현재 Task intent와 호스트 설정에 묶인 불변 실행 권한을 자동 기록하고 Run별 exact receipt를 파생한다. 기존 기록과 미정산 효과는 변경하거나 초기화하지 않는다.

Process와 Gate는 실제 Flow claim·경로 예약·Crew를 재검증한다. Gate는 candidate·checkout·scratch·Go 실행 경로를 고정한다. 같은 manifest의 재개는 기존 receipt를 재검사하며 새로운 Run에는 새로운 파생 receipt를 남긴다. 권한 대기용 승인 화면과 API는 제공하지 않는다.

실제 Gate hard violation은 정확한 Gate/candidate 근거에 묶인 deterministic triage를 설치한다. triage의 새 Gate-backed assignment가 정산될 때만 Fix successor와 다음 correction round를 설치한다. Review verdict나 이전 assignment를 위조하지 않으며 미정산 실행으로 방치하거나 quarantine으로 오인하지 않는다.

Session은 빈 frontier에서 owner 변경을 기다리며 Flow가 관측한 다음 retry 시각에만 timer를 설정한다. 기존 실행 경로는 새 claim 전에 원 workspace/Gate/Git operation과 receipt를 owner에게 재조회한다. 확정된 결과 회수와 Flow 확인은 현재 작업의 새 효과 실행권과 분리한다. 운영자가 외부 owner command를 적용한 embedder는 `/api/development/wake`로 재관측을 요청할 수 있다. `/api/development/query`는 현재 admission 오류와 마지막 실행 오류를 분리해 표시한다. 이 관측은 실행 상태 정본을 대체하지 않는다.

Crew Role 경로가 빠져 fresh claim의 Studio admission 전에 거절되면 Flow는 원 Run을 `crew_configuration_required`/`parked`로 보존하고 workspace operation이나 모델 호출을 만들지 않는다. 현재 Crew revision이 실제로 바뀐 뒤 정식 Task 실행 요청을 받으면 Flow가 원 결과와 scope/control을 확인하고 새 Run을 연다. 원 Run에 Studio admission이 없으므로 이를 모델 continuation으로 가장하지 않는다. 같은 Crew revision의 반복 요청은 재실행하지 않으며 새 Run의 결과가 확인되면 session의 이전 오류 표시는 지운다.

모델 전송 직전 최신 catalog에서 모델·옵션이 철회되면 Studio는 원 operation의 비전송 거절과 사유를 보존한다. 마지막 catalog나 현재 Crew Role 경로가 다시 지원을 증명한 뒤 정식 Task 실행 요청이 새 Run을 연다. 원 비전송 Run의 workspace·완료 Tool·누적 사용량은 보존하며, Role 경로를 바꿀 때는 같은 Agent·Role·Tool 권한·계약에서 모델 경로만 새로 선택한다. 같은 지원 불가 관측의 Task 실행 요청은 거절한다.

Pause는 새 admission만 막고 기존 실행을 drain한다. 종료는 admission을 fence하고 실행 취소·HTTP 요청·효과 정산을 join한 뒤 stores와 lease를 닫는다. 실제 미정산 호출/효과와 quarantine은 재시작 뒤에도 보존된다.

취소로 반환한 원 Studio executor는 새 Flow admission 없이 자신의 exact loop owner/cursor를 검증해 기존 waiting 관측을 기록한다. 이 늦은 receipt는 terminal 성공, unknown 효과 정산이나 재실행 허가가 아니다. Studio loop owner 또는 cursor가 바뀐 executor는 기록할 수 없고, 이후 실행은 Flow의 현재 복구·scope 계약을 별도로 충족해야 한다. 과거 executing row를 이 경로가 자동 보정하지 않는다.

명시적 Start는 같은 Goal·Task에서 새 WorkflowRun의 정상 구현→최종화→Prepare→Gate→Review→Publish 체인을 시작한다. `Checkpoints`의 Goal·Task·Reference는 `WorkPreservation.Commit` 또는 그 전체 작업 트리를 가리키는 ref를 선택한다. Bridge가 최초 수락 전에 해석한 정확한 commit은 Flow receipt와 workflow에 고정한다. `IndexCommit`이나 이전 디렉터리의 staging 상태를 복원하지 않고, Studio가 새 workspace와 정상 index를 만든다. checkpoint를 생략한 최초 Start도 게시 대상 head를 고정한 뒤 같은 등록 경로를 사용한다. 같은 명령의 replay는 ref 이동과 관계없이 최초 receipt를 반환한다.

새 Start는 새 WorkUnit·claim·Session·Lane·AgentRun과 예산 계정을 사용한다. 이전 문맥·loop·usage 자료의 존재는 시작 조건이 아니다. 원 workspace·index·기록과 unknown 효과는 보존하고, 늦은 receipt는 원 실행에만 정산한다. 공유 자원은 기존 exact local-release와 integration/ref 보호를 따른다. WorkflowRun마다 사적 workspace·scratch 할당 영역을 분리하므로 보존된 옛 claim의 경로를 재사용하거나 지우지 않는다. 한 Start 안의 정상 loop·retry·Fix는 기존 누적 예산을 유지한다.

`POST /api/development/wake`의 body는 `{ "Project": "..." }`다. 이 read-only signal은 owner 재관측을 요청하며 취소된 작업의 재시작, scope 변경이나 예산 확대를 승인하지 않는다. 조회 API와 briefing은 이 wake 자체도 호출하지 않는다.

workspace 할당 뒤 최초 모델 admission 전에 취소된 Implement/Fix와 deterministic Finalize·Prepare도 같은 규칙을 따른다. 원 파일·index·allocation receipt와 unknown 중단 결과를 유지하고, 명시적 현재 Task 실행 요청 전에는 남은 Git 효과나 다음 업무를 허용하지 않는다. 완료 receipt의 물리 효과 확인은 자동으로 기록할 수 있지만 후속 업무의 실행권은 아니다. 일시정지 뒤 unpause는 이전 요청을 다시 유효하게 만들지 않는다.

작업 상세의 **시작**·**이어하기**·**새로 시작**은 `/api/execution/control/preview`에서 current target inventory·hold generation·scope/Graph digest를 받고 같은 근거를 `/api/execution/control/start`에 제출한다. Flow는 현재 중단 source와 result digest를 start receipt에 함께 고정하고 Bridge는 current Crew/provider 준비 근거만 보탠다. Run/operation ID, Gate 증명이나 `BudgetReference`를 브라우저가 조합하지 않는다. receipt는 실행 성공이나 미정산 해제 증명이 아니며 blocker disposition을 함께 반환한다. 응답 유실은 exact command/payload만 재전송한다.

**중지**는 `/api/execution/control/stop`을 사용한다. Flow hold commit이 cancellation delivery보다 먼저이며, Project admission pause와 별도 조작이다. local 종료 확인과 과거 effect/usage certainty는 `/api/execution/control/query`에서 독립 상태로 관측한다.

게시 intent의 확인도 정식 wake/실행 경로가 원 intent와 configured target을 사용한다. Mutation capability를 재발급하지 않는다. 정상 Git executor의 종료·acknowledgement·exact ref 근거에 따라 정산하며, 재시작의 ref observation만으로 private workspace/unknown effect를 해제하지 않는다. 단계별 workspace/Gate 복구·integration 정산·재진입·checkpoint resume 공개 mutation endpoint는 제공하지 않는다.

Gate의 operational failure는 검사 실패와 effect 불확실성을 구분한다. Studio가 아직 실행에 진입하지 않았거나 실제 process 종료·후손 정리를 확인한 실패는 원 receipt와 이유를 보존한 `parked/settled`다. 취소·출력 불완전·checker 실패 자체는 `effect_unknown`의 근거가 아니다. Claim/receipt 저장 실패, 실제 종료·정리 미확인은 계속 unknown이다. Model loop가 이미 정산한 실패·예산 중단 결과도 adapter 오류만으로 unknown으로 덮지 않는다.

완료된 Gate receipt의 회수와 같은 Run의 결과 수락 재전송은 자동으로 진행한다. 실패한 검사를 새로 실행하는 경우에는 위 Task 실행 요청이 필요하다. 동일 설정의 결정적 실패를 wake마다 반복하지 않는다. Studio의 원 scratch intent/receipt·candidate·process/descendant 종료를 확인하고 Flow의 `ContinueOwnerGate`가 현재 source/result·Graph·scope/control·미정산 effect를 재검사한다. 원 구현을 입력으로 새 Prepare/Gate/독립 Review/Publish를 정상 scheduler에 등록하되 **semantic round와 repair budget을 증가시키지 않는다**. 새 Prepare가 현재 target head를 다시 관측하므로 이전 candidate/Gate/verdict를 새 성공으로 재사용하지 않는다. 취소된 원 Run과 result는 그대로 보존하고 새 논리적 시도만 생성한다. 미착수 승인 중단에는 실제 operation/receipt를 만들어내지 않는다.

Task 요구사항 amendment는 승인·적용과 다음 Start를 분리한다. 적용은 과거 실행 결과를 보존하고 새 Work를 만들며, 새 input은 Flow의 원본 Work 연결과 현재 executor·integration target 권한을 확인한다. 이전 후보가 잡고 있던 integration 예약은 원 Prepare 실행과 publish 효과 정산을 확인한 경우에만 같은 적용 transaction에서 해제한다. 미확정 intent나 quarantine은 적용을 막으며 실패·재전송은 예약 해제나 실행을 중복하지 않는다. Start는 요청을 받은 프로젝트의 development session에 연결한다.

## 검증 범위

`TestSessionProductionRefill`은 production `StartDevelopmentSession` entry point, 정상 Flow/Crew/Studio API, local HTTP model fixture와 임시 Git을 사용한다. `THEORA_SESSION_BROWSER=1`, `BROWSER_PATH`, `TASK_TMP`를 지정하면 같은 흐름의 등록·scope·Gate 승인을 native browser의 독립 컴포넌트 fixture로 수행한다. 개발 세션 fixture는 운영 설정 화면에 포함하지 않는다. Bearer는 browser driver stdin pipe로 전달하고 screenshot/evidence에는 기록하지 않는다. `TestDevelopmentSessionPrivateChannel`은 CLI adapter의 실제 pipe 전달, 중복 runtime 거부와 drain을 검사한다.

이는 local source/연결부 acceptance다. 실제 provider 계정의 live 실행 또는 self-hosting 성공을 뜻하지 않는다. M9 실사용의 계정·quota·source/target·비용 및 권한 승인은 별도로 구체화한다.
