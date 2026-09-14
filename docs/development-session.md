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

일반 운영 UI의 프로젝트 실행은 `API.Development`에 source/root/target pin/toolchain을 한 번 설정한다. `theora-ui`와 `StartLocalAPI`가 이 설정을 기존 개발 세션에 연결하며, 이후 일반 등록된 Task의 입력과 stage binding을 현재 Crew Agent/Role에서 구성한다. 이 모드는 `Tasks`의 개별 binding과 함께 사용할 수 없다. 개별 executor를 명시적으로 구성하는 아래 `Tasks` 모드는 별도 host composition 용도이며, 두 binding 소스를 섞지 않는다.

세션의 admission loop는 Flow `QueryAdmissionWork`가 반환한 dependency-ready 항목만 후보별로 준비한다. 각 후보의 graph/input/assignment/continuation/scope/policy digest와 물리 resource 계획을 `ProjectClaimCommand.ExpectedWork`와 함께 제출하며, claim에서 달라졌으면 새 command identity로 다시 준비한다. 자원 점유와 retry deadline은 digest 변경이 아니라 `resource_wait`와 wake-up 시각으로 남는다. Retained Studio session을 먼저 조회하고, 없는 모델 업무만 준비 당시의 exact Crew revision과 직원 선택을 고정한다. Input/Prepare/Publish는 모델 직원을 선택하지 않고 Gate는 별도의 process principal만 고정·사용 시점에 재검사한다. 따라서 아직 ready가 아닌 Review/Fix 설정 오류가 현재 Implement 후보를 막지 않는다.

프로젝트 실행은 현재 사용 가능한 계정과 저장된 역할 모델의 호출 경로를 Flow의 `EnsureCallRoute`로 신규 초기화한다. 누락된 provider/group/model 자원의 기본 capacity는 host NodeRun capacity, account 자원은 Studio가 보유한 concurrency를 사용한다. 기존에 등록된 전역 capacity와 미정산 예약은 변경하지 않는다. 계정이나 모델을 선택하는 권한과 실제 호출 예약은 기존 owner에서 다시 검사한다.

- `API`: Project, principal, authority revision, mutation/admin 권한, Crew/Project 실행 상한과 허용된 계정 목록. UI는 이 권한을 바꿀 수 없다.
- `Capacity`: 명시적인 Flow NodeRun 동시성. 모델 계정의 실제 call capacity와 별개다. `CallRoutes`는 운영자가 승인한 provider/group/account/model별 `flow.CallRoute` 및 `CallLimits`를 Flow 정상 설정 command로 적용한다. 비어 있으면 기존 owner 설정을 재사용하며 숨은 provider capacity를 만들지 않는다.
- `Tasks`: 정확한 Goal/Task마다 stage별 `AgentBinding`, 절대 physical source `GitRepository`, Studio allocation root, 별도 scratch root, pinned `IntegrationGitTarget`, Go executable을 고정한다. Target pin은 `studio.PinIntegrationGitTarget`의 결과를 사용하며 시작할 때 현재 directory identity와 다시 대조한다. 대상 repository를 자동 생성하거나 교체된 pin을 자동 수선하지 않는다.
- `Stages`: Implement/Prepare/Gate/Review/Fix/Publish를 해당 Flow stage와 executor key에 명시적으로 연결한다. 한 Task의 stages는 같은 source/root/scratch/target을 사용한다. Crew는 새 admission마다 현재 revision/digest를 고정한다. 동일 업무의 continuation/retry는 Flow 배정과 Studio WorkSession에서 이전 manifest의 정확한 Crew·workspace·Lane 및 누적 budget을 유지한다.
- `InputNode`, `InputExecutor`, `Specification`: 운영자가 제공한 개발 입력 producer다. 정확한 specification/workspace/target output 계약만 지원한다. 구현·검토·Gate·게시 evidence를 입력 설정으로 공급할 수 없다.
- `TriageExecutor`: Flow graph의 `Development.ReviewTriage`에 고정한 운영자 executor와 일치한다. Flow는 Review 실패마다 새 ordinary triage Node를 생성한다. Flow가 해당 round의 exact Review provenance와 입력을 인증하고 원 구현자에게 지적 검증·수정을 자동 배정한다. 지적별 처리 근거는 다음 독립 Reviewer에게 전달한다. Lineage·implementation digest·round는 owner 자료로 구성한다. 모델 Reviewer가 자신의 write 권한을 승인하지 않는다.

독립 Task는 같은 physical source repository와 host roots를 공유하고 Studio가 계획한 Task별 하위 worktree/scratch 영역에서 병렬 실행한다. Task별 clone은 필요하지 않다. Flow는 생성 전에 이 독립 영역을 예약하며 Studio는 해당 예약을 검증한 뒤 컨테이너와 Run별 할당을 생성한다. 같은 업무의 resume/Fix는 Studio WorkSession이 확인한 기존 workspace allocation과 scratch를 예약에 포함해 수정 파일을 보존한다.

공유 Git 효과는 `ExecutionResources.OperationKeys`에 허용 범위를 고정하고, 실제 workspace 준비·commit/capture·candidate 준비·검사·게시 구간마다 Flow가 별도로 예약·정산한다. 이 목록은 즉시 쓰기 권한이나 Crew 권한 확대가 아니다. 임의 명령을 허용하는 trusted-local `process.run`도 실제 process 전체 수명 동안 repository 예약을 유지한다. 모델 호출이나 승인 대기는 repository를 점유하지 않는다. 실행 전 실패는 no-effect 근거로 정산하며, 실제 미정산 효과는 재시작 뒤에도 보존한다. 원 native receipt가 완료를 증명하면 같은 Run의 승계 claim이 그 digest로 Flow 정산을 이어간다. Gate 중단 확인은 기존 Studio sealed cleanup 근거에 해당 Gate operation만 함께 정산하며 다른 효과는 해제하지 않는다. Target별 Prepare/Gate/Review/Publish 순차 예약과 exact candidate 조건은 그대로 유지한다.

## Admission, 승인, 종료

신규 Task에 선언된 bootstrap conflict repair policy가 있으면 최초 위임의 `Repair`에 전체 policy를
봉인하고 허용 action·최대 repair admission 수를 표시한다. 동일 Task 범위와 현재 Crew 권한·누적
예산 안의 repair만 자동 판단·전달한다. nil Repair는 생략하며 기존 repair 없는 Task의 scope digest를
바꾸지 않는다. 정책 추가·변경은 새 명시 위임을 요구하고 기존 Graph를 자동으로 rewrite하지 않는다.

등록과 scope/policy 승인은 UI의 기존 owner command를 사용한다. Session host는 owner 변경 또는 개별 실행 결과마다 `Flow.DispatchProjectReady`를 다시 요청한다. 느린 형제 Run의 전체 wave 종료를 기다리지 않는다. 승인 범위 밖 Task는 시작하지 않는다. 실행 중 scope/설정을 바꾸어도 기존 manifest는 바뀌지 않는다.

최초 실행 범위 미리보기에는 포함할 Task의 실행 위임이 표시된다. 운영자는 서버가 구성한 repository, workspace/scratch root, Go 실행 경로, 허용 종류, 위험과 유효 기간을 확인하고 Task별 위임을 승인한다. `/api/development/delegation/preview`는 Task 실행 전에도 사용할 수 있고, `/api/development/permission/approve`가 명시 ACK를 받아 Studio의 불변 위임을 발급한다. 브라우저나 모델에서 경로·위험·승인자 정보를 받지 않는다. Flow scope 승인과 Studio 위임은 각각의 owner command이며 한쪽의 성공이 다른 쪽의 성공을 뜻하지 않는다.

Process와 Gate는 현재 Task intent와 호스트 설정, 실제 Flow claim·경로 예약·Crew를 검증하고 같은 위임에서 Run별 exact approval을 파생한다. Gate는 실제 candidate, checkout, scratch와 Go 실행 경로의 digest를 고정하므로 같은 위임 안에서도 후보별 검증 근거가 따로 남는다. 허용 기간·범위 안의 후속 candidate나 명령에는 운영자 재승인을 요구하지 않는다. 위임이 없거나 변경·폐기·만료되면 권한을 기다리고, scope가 달라진 최초 승인 패널은 재확인을 표시한다. 기다리는 동안 claim lease를 자동 갱신하며 작은 step cap으로 중단하지 않는다. 위임 회수는 이미 시작된 효과의 종료·정산을 대신하지 않는다.

새 Flow Run의 이어서 실행은 같은 workspace/scratch/profile과 Studio 업무 lineage를 유지하고 새 Run/Crew에 묶인 파생 approval을 받는다. 같은 manifest의 중단 후 재개는 기존 receipt를 재검사한다. 최초 승인과 실행 중 권한 패널은 별도 복구 슬롯에 미확정 command를 보존하므로 한 화면의 갱신이 다른 화면의 승인 결과 유실을 덮지 않는다.

실제 Gate hard violation에 별도의 trusted assignment producer가 구성되지 않았으면 자동 수정을 시작하지 않는다. 정확한 Gate/candidate 근거를 `GateRepairCheckpoint`에 남긴 `parked/settled` 상태이며 Run 상세의 `RemainingWork`와 `GateReport`로 조회할 수 있다. Review verdict나 assignment를 위조하지 않고, operator의 독립적인 repair 승인 뒤 기존 reservation 정산·fresh-round 재진입 경계를 사용한다. 미정산 실행으로 방치하거나 quarantine으로 오인하지 않는다.

Session은 빈 frontier에서 owner 변경을 기다리며 Flow가 관측한 다음 retry 시각에만 timer를 설정한다. 운영자가 외부 owner command를 적용한 embedder는 `/api/development/wake`로 재관측을 요청할 수 있다. `/api/development/query`는 현재 admission 오류와 마지막 실행 오류를 분리해 표시한다. 이 관측은 실행 상태 정본을 대체하지 않는다.

Pause는 새 admission만 막고 기존 실행을 drain한다. 종료는 admission을 fence하고 실행 취소·HTTP 요청·효과 정산을 join한 뒤 stores와 lease를 닫는다. 실제 미정산 호출/효과와 quarantine은 재시작 뒤에도 보존된다.

- `/api/development/resume`: 최신 settled parked/budget checkpoint의 명시적 Flow continuation. 새 budget 근거는 누적 소비를 초기화하지 않는다. 자동 crash replay의 side-effect-free 조건은 별개로 유지한다.
- Prepare/Gate/Review/Publish는 오래된 checkpoint로 resume하지 않는다. 승인 대기 중 정상 종료한 Gate도 `/api/development/integration/query`로 현재 reservation/revision을 조회하고, `integration/settle` 및 `integration/reenter`에 정확한 `SettleIntegrationReservationCommand`와 `ReenterIntegrationCommand`를 제출해 새 Prepare round로 들어간다. 새 candidate의 exact approval은 유효한 Task 위임에서 파생한다. Owner가 unknown을 발견하면 release/reentry를 거부한다.
- `/api/development/reconcile`: 기존 intent와 configured target의 read-only ref 확인만 수행한다. mutation capability를 재발급하지 않는다. 정상 fresh Git executor가 종료·acknowledgement·exact ref를 확인한 경우에만 그 executor의 local resources를 settled로 정산하고 publication을 확인한다. 재시작의 ref observation만으로 private workspace/unknown effect를 해제하지 않는다.

Gate의 operational failure는 검사 실패와 effect 불확실성을 구분한다. Studio가 아직 실행에 진입하지 않았거나 실제 process 종료·후손 정리를 확인한 실패는 원 receipt와 이유를 보존한 `parked/settled`다. 취소·출력 불완전·checker 실패 자체는 `effect_unknown`의 근거가 아니다. 기존 slot이나 receipt 저장 실패, 실제 종료·정리 미확인은 계속 unknown이다. Model loop가 이미 정산한 실패·예산 중단 결과도 adapter 오류만으로 unknown으로 덮지 않는다.

작업 상세의 **실패한 검사 다시 시작**은 원 구현을 보존하고 기존 reservation 정산과 fresh-round 재진입을 연결한다. 이미 봉인된 unknown Gate에는 먼저 `/api/development/gate/confirm-stopped`가 Studio의 원 scratch intent/receipt, candidate·approval·configured toolchain을 확인한다. Flow는 원 result digest와 현재 설정/원 claim/retained resource의 동일 범위를 대조하고 별도 confirmation을 기록한다. 원 결과는 수정하지 않는다. 미확인 호출이나 범위 불일치가 있으면 해제하지 않는다. 이 동작은 같은 scope와 허용 round 수를 사용하며 예산·역할·모델 설정을 늘리거나 바꾸지 않는다. HTTP 응답 유실은 동일 정산·재진입 command로 확인한다.

## 검증 범위

`TestSessionProductionRefill`은 production `StartDevelopmentSession` entry point, 정상 Flow/Crew/Studio API, local HTTP model fixture와 임시 Git을 사용한다. `THEORA_SESSION_BROWSER=1`, `BROWSER_PATH`, `TASK_TMP`를 지정하면 같은 흐름의 등록·scope·Gate 승인을 native browser의 독립 컴포넌트 fixture로 수행한다. 개발 세션 fixture는 운영 설정 화면에 포함하지 않는다. Bearer는 browser driver stdin pipe로 전달하고 screenshot/evidence에는 기록하지 않는다. `TestDevelopmentSessionPrivateChannel`은 CLI adapter의 실제 pipe 전달, 중복 runtime 거부와 drain을 검사한다.

이는 local source/연결부 acceptance다. 실제 provider 계정의 live 실행 또는 self-hosting 성공을 뜻하지 않는다. M9 실사용의 계정·capacity·source/target·비용 및 권한 승인은 별도로 구체화한다.
