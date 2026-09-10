# M9 실행 준비에서 확인한 연결부 보완

M9-T01의 준비 점검에서 실제 운영 실행에 필요한 연결부 누락을 확인했다. 원 Task는 [#103](https://github.com/almightie0214/igor-theora/issues/103), 기준 commit은 `82e9e6e3770b0b2abb458c0f3e4425261a41445d`, tree는 `953c0f5ddd0acf5fee26ecd83f60cedc47a4c152`다. [M8 마감 PR177](https://github.com/almightie0214/igor-theora/pull/177)의 UI/owner acceptance와 독립 판정을 재사용한다. 이번 점검은 M8 체크를 되돌리거나 B7 실사용을 fixture로 대체하는 절차가 아니다.

## 확인한 경계와 실행 순서

- `internal/flow/development.go`의 Review pass는 `publish_unavailable`로 park하며 `development_revision_store.go`도 Publish leaf를 계속 park한다. `internal/studio/integration_acceptance_test.go`의 `admitAcceptancePublish`는 이를 테스트 전용 SQL로 활성화한다. 운영 실행에는 Flow의 정상 command/settlement 경로가 필요하다.
- `internal/studio/integration_publish.go`는 candidate 객체가 전용 local bare target에 이미 존재할 것을 요구한다. 기존 fixture의 bare clone은 앞으로 생성될 candidate의 운영 object staging 경로가 아니다.
- `internal/studio/candidate.go`의 `validateCandidateCommand`는 H를 source repository의 `TargetRef`에서 읽지만 실제 publish는 별도 bare target ref를 갱신한다. 첫 게시 후 두 ref가 달라지므로 두 번째 candidate와 head-changed 재준비에는 실제 pinned target의 head 관측 및 필요한 객체 locality를 명시적으로 연결해야 한다.
- `internal/bridge/agent_dispatch.go`의 일반 model dispatch, `preparation.go`, `integration_publish.go`와 각 Studio executor는 존재하지만 전체 개발 stage의 실제 입력/결과를 잇는 운영 소비자가 없다. `parallel_command.go`는 명시된 한 wave만 실행한다.
- `internal/bridge/local_api_server.go`는 exclusive runtime을 열고 UI를 제공하지만 dispatch하지 않는다. `cmd/bridge/main.go`의 기존 운영 모드도 같은 runtime의 UI와 개발 실행을 함께 구동하지 않는다. 별도 프로세스로 같은 data directory를 동시에 여는 방식은 허용되지 않는다.

위 항목은 제품 source의 연결부 누락이며 AR/Igor harness crash가 아니다. 원 M9-T01 attempt, partial 준비 문서, salvage와 error receipt는 보존한다. M9-T01을 성공 처리하거나 같은 실패를 먼저 재시도하지 않는다.

실제 큐는 M11-T05 → T06 → T07 → T08 → 기존 미완료 M9-T01..T05다. 직접 선행은 아래에 명시한 준비 점검 및 보완 Task이며 **M9-T01 완료를 선행으로 요구하지 않는다**. T08에서 일단 정지한 뒤 coordinator가 독립 통합 리뷰와 운영 입력을 확인한다. Source 보완 후 M9-T01은 보존된 A/B/C/D/E 초안과 fallback 제안을 재사용하되 현재 source와 exact 실행 조건을 다시 대조한다.

## 공통 보존·검증

Flow만 Graph/Task/NodeRun/예약 lifecycle을, Crew만 역할·권한 정본을, Studio만 실행·Git effect evidence를 쓴다. Bridge는 검증된 command/result를 연결하며 새 scheduler 정책이나 별도 상태 정본을 만들지 않는다. Maestro process lifecycle은 유지한다. 하나의 host 객체에 정책 결정·모델 loop·Git·저장·presentation을 모으지 않는다.

각 Task는 원 실패를 보이는 focused 회귀와 수정 후 검증, 별도 독립 Reviewer, fresh 구조 checker build/직접 실행, exact reviewed tree, non-force 통합과 target-ref 확인을 따른다. Production Go 파일 400 권장/600 hard, 함수 60 권장/100 hard, complexity 15와 nesting 4 상한을 적용한다. 테스트용 직접 SQL 활성화를 운영 코드에 옮기지 않으며 source 준비 경로를 검증하는 acceptance는 정상 owner API만 사용한다. 기존 crash/fence 단위 fixture는 그 목적과 구분한다.

새 source 검증은 격리된 local Git/HTTP fixture로 수행한다. 실제 provider 계정·OAuth·credential 변경, 기존 live3 데이터 열기/변환/hold 해제, 승인 없는 자기 source live dispatch는 포함하지 않는다. 기존 계약에 없는 step cap, 무진전 횟수 종료, schema migration이나 하위 호환 실행 분기는 추가하지 않는다.

### M11-T05

**Flow의 검토 통과 Publish leaf 활성화** `{solo}`

대응 Issue: [#178](https://github.com/almightie0214/igor-theora/issues/178).

- Owner: Flow. 선행: 위 M9-T01 준비 점검의 source 확인.
- 범위: `development.go`, `development_revision_store.go`, `development_settle.go`, `review_settlement.go`, `integration_admission.go`와 필요한 Flow command/검증. 정확한 public command 형태는 기존 settlement/graph binding을 읽고 정하되 새 lifecycle owner는 두지 않는다.
- 검증된 Review/Gate/Candidate와 operator-pinned target의 준비 조건을 Flow 정상 경로로 연결한다. 준비된 현재 round의 Publish leaf만 claim 가능하게 한다. 단순 모델 `pass`, 임의 boolean이나 Task text만으로 mutation 권한을 부여하지 않는다. Target이 없거나 evidence가 불일치하면 명시적으로 park한다.
- 정상 owner API만으로 Publish → Implement/Prepare/Gate/Review settlement → Publish claim → `AdmitIntegration`에 도달하는 회귀를 먼저 만든다. 다른 Task/round/target, stale 또는 바뀐 tree, 일반 `Settle`/가짜 `ref_confirmed`, replay·reopen을 거부/대조한다. `MutationAllowed`는 fresh admission만 발급하며 `ConfirmIntegration` 전 Task 완료·후속 D claim은 금지한다.
- 기존 target capacity, scope/pause, unknown effect와 reservation 정산을 유지한다. Source 동작이 바뀌는 관련 현행 문서·fixture도 함께 갱신하되 과거 데이터 자동 보정은 하지 않는다.
- Focused: Flow development/review/integration/scope 관련 회귀와 publish 활성화 정상 경로; Bootstrap 전체 suite 반복은 요구하지 않는다.

### M11-T06

**Studio의 실제 local target 관측과 candidate 객체 staging** `{solo}`

대응 Issue: [#179](https://github.com/almightie0214/igor-theora/issues/179).

- Owner: Studio Git effect. 선행: M11-T05의 public readiness/admission 계약 확인; 실행은 직렬화한다.
- 범위: `candidate.go`의 target head 관측, `integration_publish.go`의 기존 검증, `IntegrationGitTarget`, candidate/implementation 보존 및 Git command 경계. Reference mutation과 object transport의 책임은 구분한다.
- Prepare의 H는 source의 같은 이름 ref가 아니라 operator-pinned 실제 publication target의 direct ref에서 읽고 exact 관측을 검증한다. Source와 target의 ref 동기화를 가정하거나 source main을 이동시키지 않는다. 관측한 H와 필요한 reachable objects를 source의 prepare checkout에서 사용할 수 있도록 명시적 local object transport/보존 경계를 둔다. Target 교체·관측 후 head 변경은 검증/재준비 경로로 반환한다.
- 승인된 physical source와 전용 bare target 사이에서 exact candidate M 및 필요한 reachable objects를 staging한다. Target key/path/ref와 candidate/tree를 신뢰된 설정·Artifact로 검증하고 모델 입력·환경의 임의 경로를 권한으로 받지 않는다. Network transport, credential fallback, refs 강제 이동 또는 자동 target 초기화를 넣지 않는다.
- Source/target의 동일 physical repository·worktree/alias·교체를 거부하고 staging 전후 대상 ref가 바뀌지 않음을 검증한다. 완료 시 target에서 exact commit/tree/object closure를 확인한다. 중단·부분 전송·동일 요청 재실행은 객체 존재만으로 Flow success나 ref publication을 만들지 않는다.
- 준비 시점에 없던 새 M을 target에 staging한 뒤 기존 expected-old non-force publication 및 read-only reconciliation으로 연결하는 local bare Git 회귀를 통과시킨다. 다른 target/tree, 누락 객체, symbolic ref와 기존 unknown publish fence를 검증한다.
- 서로 다른 source와 bare target을 사용하여 H0→M1 확인 뒤 두 번째 candidate가 실제 target H1=M1을 기준으로 준비·통합하는 연속 2회 회귀를 추가한다. Source의 기존 ref는 H0에 남아 있어도 정상 동작해야 한다. 외부 head 변경과 H가 source에 아직 없는 경우도 포함하고 stale source ref 재준비/반복 실패를 허용하지 않는다. 변경한 현재 준비 계약은 fixture·호출부·문서까지 함께 갱신하며 구형 입력 fallback은 두지 않는다.
- Focused: Studio candidate/integration Git 회귀 및 새 staging 경계. Existing publication mutation guard와 원 intent는 보존한다.

### M11-T07

**Bridge의 개발 stage executor와 owner 결과 연결** `{solo}`

대응 Issue: [#180](https://github.com/almightie0214/igor-theora/issues/180).

- Owner: Bridge composition; 실제 판정/상태는 Flow, 실행·Artifact는 Studio, 역할은 Crew. 선행: M11-T05, M11-T06.
- 범위: 기존 `agent_dispatch.go`, `implementation.go`, `preparation.go`, review/fix admission, integration publish/confirmation adapter를 소비하는 개발 stage 실행 경로. 일반 Agent dispatch를 성공 문자열만 바꿔 개발 stage로 가장하지 않는다.
- Stage별 입력/권한 조립, model stage 실행, deterministic Prepare/Gate 실행, 독립 Review/Fix, Publish/reconcile를 책임별로 분리한다. Trusted executor binding과 claim material에서만 workspace/target/Crew/output 계약을 결정한다. 전 단계 I/O를 한 거대 함수나 manager에 넣지 않는다.
- Implement/Fix는 할당·검증된 독립 worktree의 실제 commit/immutable Artifact를 만들고 `SettleDevelopment`에 전달한다. Prepare/Gate/Review는 exact C/H/M/tree와 gate report를 유지한다. Reviewer는 별도 Lane/역할로 후보 읽기만 하며 write/process 권한을 받지 않는다. Findings는 기존 Fix/round expansion 경로로 처리한다.
- Publish는 T06 object staging, fresh Flow admission의 한 번 소비, 기존 mutation executor, exact ref 조회 및 Flow confirmation을 연결한다. Head 변경은 기존 재준비 경로로, 응답 유실/unknown은 reconciliation으로 보내며 blind replay하지 않는다. 원 reservation/effect를 억지로 release하지 않는다.
- 최초 Prepare와 head-changed 재준비 모두 T06의 실제 pinned target H 관측·객체 준비를 소비한다. 이전 source ref나 과거 candidate의 H를 최신 target으로 대신하지 않는다. 서로 다른 repository에서 연속 두 Task가 통합될 때 다음 C/H/M lineage가 실제 target을 따른다는 회귀를 포함한다.
- Focused: 정상 owner commands와 local HTTP model fixture·실제 임시 Git으로 단일 개발 Task 전체 경로, findings→Fix→재검토, stale tree/head change, publish 응답 유실·재개를 검증한다. DB seed, 테스트 SQL 활성화, source prebuilt success receipt로 전체 경로를 통과시키지 않는다.

### M11-T08

**운영 UI와 계속 실행되는 개발 세션의 단일 runtime 연결** `{solo}`

운영 invocation·trusted 설정·candidate 승인과 재시작 경계는 [개발 세션](../development-session.md)을 따른다.

대응 Issue: [#181](https://github.com/almightie0214/igor-theora/issues/181).

- Owner: Bridge session/CLI composition와 Flow admission; Maestro lifecycle 경계 유지. 선행: M11-T07.
- 범위: `cmd/bridge`, `local_api_server.go`, 기존 runtime/parallel command 및 필요한 좁은 Flow wake/query 경계. UI 서버와 실행기를 같은 exclusive runtime에서 열고 운영자의 trusted configuration을 검증한다. 별도 scheduler 정본·전역 app manager를 만들지 않는다.
- 기존 Host/Origin/session/권한·CSP를 보존하고 session bearer는 trusted local channel로만 전달한다. URL·일반 log·disk config·browser storage에 넣지 않는다. UI의 설정/등록/범위 승인 command가 실제 실행 runtime의 owner 상태에 반영되어야 한다. CLI invocation, 잘못된 설정·중복 runtime·종료/drain을 검증한다.
- 기존 `Flow.DispatchProjectReady`가 ready/priority/scope/capacity를 판정하고 host는 accepted result/정상 owner 변경 뒤 다음 admission을 요청한다. 한 wave 전체 완료 barrier 없이 먼저 준비된 Task가 준비/검토/통합하며, exact integration 후 의존 D가 자동 시작한다. E는 승인 범위 밖으로 남는다. 무진전 busy-loop나 작은 숨은 step cap을 넣지 않는다.
- Pause/cancel/종료는 새 admission을 fence하고 active execution·HTTP 요청·effect 정산을 drain한 뒤 store/lease를 닫는다. Reopen은 기존 intent/checkpoint를 대조하고 mutation capability를 복원하지 않는다. Pending/unknown/quarantine을 보존한다.
- Focused: 실제 production entry point, native browser UI publish/scope/pause, local HTTP model fixture와 임시 local Git target으로 A/B/C 독립 worktree/Lane, 두 Run 이상 중첩, 조기 개별 통합, D 자동 시작/E 미시작, settings snapshot·restart/unknown 보존을 검증한다. Live provider/self-hosting PASS라고 표기하지 않는다.
- T05–T08 연결부를 독립 최종 리뷰하고 발견한 문제는 수정·재검토 후 인계한다. Coordinator는 해당 gate/tree/non-force/ref를 확인한 뒤 M9-T01을 재개한다.

## M9 실사용 승인과 준비

M6–M9 진행과 이번 제품 source 보완은 기존 사용자 지시 범위다. 별도 local target/worktree/scratch 경로 선정 및 변경 없는 preflight 등 되돌릴 수 있는 준비는 coordinator가 수행할 수 있다. Worker가 본 적 없다는 이유만으로 이미 확인된 M8 마감이나 일반 개발 권한을 다시 승인받지 않는다.

실제 B7 실행에서는 사용할 계정·지원 모델·최소 두 Run의 실제 capacity, 정확한 source/target/scope와 비용·시간·권한을 운영 입력으로 구체화한다. Budget field는 승인된 값 또는 현행 계약상 미지정 의미를 기록하며 모든 차원에 임의 숫자를 채우지 않는다. `MaxSteps` 미지정은 count-unbounded다. T39의 1계정/1Task read-only 실험 승인을 병렬 source write/process 승인으로 표현하지 않는다. Trusted-local profile의 실제 위험 고지·scope digest·ProcessApproval receipt는 실제 운영자 command로 발급하며 fixture 값을 복사하지 않는다.

필수 동의가 아직 없으면 source 보완과 검증 가능한 운영 준비를 먼저 끝내고, 검토 가능한 정확한 실행안을 마지막 승인 단계로 제시한다. 그 동안 live dispatch를 시작하거나 미정산 상태를 해제하지 않는다. M9-T01 준비 완료/후속 시작은 실제 준비 근거로 판정하며 이 편성 문서만으로 완료 처리하지 않는다.
