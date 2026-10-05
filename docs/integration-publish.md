# Integration Git executor

이 문서는 Studio의 현재 게시 실행 경계와 Flow 소비 계약을 설명한다. Queue, intent admission, Task completion의 정본은 [Graph 실행](graph-execution.md#b6-게시와-복구)이며, 이 executor는 scheduling이나 completion을 구현하지 않는다.

## Flow Publish readiness

Integration target이 고정된 Graph의 Review pass는 `SettleDevelopmentResult` 한 transaction에서 workflow 계획, 결과 정산과 Publish readiness를 함께 기록한다. 단순 모델 `pass`나 Task text는 Publish claim 권한이 아니다. Bridge는 retained Studio candidate·gate·implementation과 operator-pinned physical target/ref를 먼저 검증하고 정규화한 `SettleCommand.ReviewIntegration`을 결과와 함께 전달한다. Flow를 호출하기 전에 외부 조회를 끝내며 transaction 안에서는 Git·filesystem 작업을 수행하지 않는다.

- Flow가 현재 Review source와 같은 branch/round에서 그 Review 결과를 소비하는 Publish completion leaf를 선택하고 current revision·durable reservation을 고정한다. Bridge가 Graph나 queue를 순회해 후속 노드를 결정하지 않는다. 별도 `ReadyIntegration` 호출은 없다.
- Flow는 예약 owner와 accepted Prepare/Gate/Review producer, exact preparation/gate 입력, candidate/H/M/tree와 pass verdict를 같은 transaction에서 대조한다. 근거 누락·불일치·다른 round·잘못된 successor를 거부하면 Review 정산도 함께 rollback한다. Target이 없는 Graph에는 게시 readiness를 만들지 않는다.
- 성공하면 Review 결과·readiness receipt·pending leaf/Task projection을 원자적으로 저장한다. `SettleReceipt.Readiness`와 별도 readiness event는 같은 commit에 속한다. 이 receipt에는 `MutationAllowed`가 없으며 scope/pause/capacity/target 예약을 우회하지 않는다. 실제 실행은 기존 `Claim`을 통과해야 한다.
- 같은 result/command replay는 runtime 재초기화 전에도 원래 receipt만 반환하며 consumed/retired leaf를 다시 열지 않는다. 외부 근거도 result digest에 포함되므로 다른 candidate/ref로 replay할 수 없다. Commit 후 응답 유실·재시작에서도 Publish는 기존 scope 안에서 다음 admission 대상이며 Review 모델 재실행이나 단발성 callback을 요구하지 않는다. `AdmitIntegration`은 readiness에 고정한 candidate/ref/C와 실제 claim inputs를 다시 대조한다. `ConfirmIntegration` 전에는 Task 성공과 dependent claim을 허용하지 않는다.
- Intent 생성 전의 안전한 `retryable_failure / settled / ReplaySideEffectFree`는 기존 retry 정책을 따른다. Sibling graph revision은 durable readiness와 같은 round 예약이 유효한 pending Publish의 retry 대기를 보존한다. `reason` 문자열은 권한 근거가 아니며, unknown-effect/retired leaf를 readiness receipt로 다시 열지 않는다.
- 준비되지 않은 기존 데이터의 자동 보정은 없다. 정산 전 조회 실패나 미정산 호출은 성공으로 바꾸지 않는다. Readiness 저장은 실제 Git 게시 성공이 아니며, 기존 세션 dispatch와 Studio executor가 별도로 실행한다.

## 호출과 identity

- Flow의 `Root.AdmitIntegration`이 durable intent를 commit한 직후 반환한 `IntegrationAdmission`만 `bridge.PublishAdmittedIntegration`에 전달한다. Query/replay의 `MutationAllowed=false`는 거부한다.
- Bridge는 전달받은 admission의 mutation flag를 I/O 전에 소비한다. Trusted caller는 admission을 복사하여 재실행하거나 flag를 복원하지 않는다. 이 내부 함수는 model Tool이나 외부 API가 아니다.
- Bridge는 reservation, target ref를 대조하고 `studio.PublishIntegrationCommand`로 변환한다. Studio는 retained candidate의 C/H/M, exact tree, Prepare provenance 및 H→M ancestry를 검증한다. Gate/verdict의 수락은 Flow의 기존 admission 책임이다.
- `IntegrationGitTarget.RepositoryRefKey`는 Flow가 예약한 `IntegrationGitTargetKey`와 같아야 한다. `GitRepository`와 `BranchRef`는 operator-pinned Studio 설정에서 해석하며 Task 문자열이나 mutable remote alias에서 가져오지 않는다.

## 현재 지원 범위

`Kind="local"`인 physical 원본 checkout 또는 bare repository의 direct `refs/heads/*`를 게시한다. 원본 checkout과 source는 exact 같은 경로일 수 있다. 별도 bare target은 다른 physical repository여야 한다. Linked source worktree, symlink/junction alias, 경로 alias와 교체된 target을 거부한다. Bare target은 linked worktree registration이 없어야 하며 기존 `worktrees` 경로는 비어 있는 디렉터리도 거부한다. Exact M과 reachable objects는 아래 staging API로 게시 전에 준비한다.

Bare 게시 executor는 Git common directory의 `worktrees` 경로에 exclusive regular file을 만들고 ref transaction이 끝날 때까지 유지한다. 기존 linked checkout이 있으면 획득이 실패하고, 보유 중에는 Git이 registration directory를 만들 수 없어 동시 checkout 부착도 실패한다. 정상 반환에서는 자신의 파일 identity를 확인한 뒤 해제한다. Crash나 fence 기록/해제 실패로 파일이 남으면 다음 게시를 실패 폐쇄하며 자동 제거하지 않는다. 파일에는 intent/reservation/Run/H/M만 기록하고 mutation authority는 저장하지 않는다. 남은 fence는 해당 intent의 effect를 확인한 후 운영자가 정산해야 한다.

Remote transport, 자동 target 초기화, credential 선택은 지원하지 않으며 mutation 전에 실패 폐쇄한다. 일반 `ls-remote` 후 무조건 `push`나 `--force-with-lease`로 이 경계를 우회하지 않는다. Remote 지원에는 같은 transport transaction에서 expected-H를 보장하는 구현과 별도 검증이 필요하다.

## 실제 target H와 local object staging

1. Trusted composition은 운영자가 승인한 exact physical path/ref/key로 `PinIntegrationGitTarget`을 호출한다. 반환된 `IntegrationGitTarget.Identity`는 filesystem directory identity이며 설정에 보존하여 reopen에서도 재사용한다. 교체된 경로를 자동 re-pin하지 않는다. 모델 입력·환경 변수·Git remote alias는 경로 권한이 아니다.
2. Target preparation reservation 아래 `ObserveIntegrationHead`로 실제 direct ref의 H를 읽는다. `CandidateCommand.IntegrationGitTarget`에 같은 pin을, `Workspace.BaseCommit`에 관측한 exact H를 넣는다. `IntegrationBranchRef`도 pin의 `BranchRef`와 일치해야 한다. 구형 source-ref 입력 fallback은 없다.
3. `PrepareCandidate`는 source·target physical binding과 H를 검증하고 workspace lease 확인 뒤 H의 complete reachable objects를 target에서 source로 가져온다. Exact 같은 repository이면 object closure를 검증하고 전송을 생략한다. 전송 전후 H·physical identity를 대조한다. H가 source에 없어도 정상이며 Prepare는 source main을 움직이지 않는다. 새 Prepare checkout에서 기존 Git merge 정책으로 M을 계산하고, 완료 전에 실제 target을 재검증한다. Head 변경은 error/재준비 경로이며 같은 미완료 Run을 reset하지 않는다.
4. `CandidateArtifact`에는 기존 C/H/M/tree/provenance와 함께 source physical identity 및 전체 target pin이 봉인된다. `StageIntegrationCandidate`는 이 Artifact와 trusted source/target 설정을 대조하고 exact M을 target으로 전송한다. 호출자는 target 예약·source lease를 보유하고 직렬화한다. 전후 direct ref가 H 그대로인지 확인하고 target의 exact commit/tree/object closure를 검증한다.
5. 전송은 `pack-objects --stdout --revs`와 `index-pack --stdin --strict --keep` 사이의 local OS pipe만 사용한다. Remote protocol·fetch·refspec·credential 경로가 없고 어느 ref도 이동하지 않는다. Shallow/promisor/alternate object store와 object/pack directory alias를 거부한다. Fsynced kept pack은 checkout/ref 생성 전 GC에서도 객체를 보존한다. 자동 keep 삭제·GC cleanup API는 없다.
6. 중단·부분 pack·재실행은 객체만 남길 수 있다. Staging 성공·객체 존재는 Flow success, publication, `MutationAllowed` 또는 unknown fence 해제의 근거가 아니다. 최초 Publish는 fresh admission을 사용한다. 응답 유실은 먼저 read-only reconciliation으로 분류하며, expected H일 때만 아래의 현재 권한 검사와 같은 intent의 expected-old transaction을 사용한다. Staging도 기존 unknown `worktrees` fence를 우회하지 않는다.

이 API는 trusted local executor 경계이며 object transport 자체는 Flow admission이나 완료 판정을 수행하지 않는다. Filesystem identity와 전후 관측은 교체·변경을 검출하지만 privileged raw filesystem writer를 막는 sandbox나 외부 writer에 대한 영구 lock은 아니다. Ref publication의 최종 경합은 아래 Git CAS가 처리한다.

## 실제 ref transaction

1. 사전 head read는 `head_changed` 진단용이다. CAS의 근거가 아니다.
2. `git update-ref --stdin`에 `option no-deref`, `update <ref> <M> <H>`, `prepare`를 보낸다. Git이 expected-H를 비교하고 ref lock을 획득한다.
3. Lock을 유지한 상태에서 target이 direct ref인지 검사한다. `--no-deref`만으로는 같은 H를 가리키는 symbolic ref의 교체를 막지 못한다.
4. Direct ref 확인 뒤 현재 Flow operation 권한을 다시 검사하고 `commit`한다. 재시도는 원 intent와 현재 Start/scope/hold/resource 권한을 재검사한다. 중도 오류에서는 stdin EOF로 transaction을 abort하고 자식 프로세스를 회수한다. No-op H=M도 이 경로를 생략하지 않는다.

Git ref lock을 준수하는 외부 writer를 대상으로 한다. 임의의 raw filesystem write를 하는 privileged host까지 격리하는 OS sandbox는 아니다. Hooks, inherited `GIT_*` repository overrides, replacement objects, lazy fetch는 기존 Studio Git runner 정책으로 차단한다. 새 merge tree는 계산하지 않는다.

## 반환 evidence와 후속 경계

`IntegrationPublishEvidence`는 intent/reservation, 원래 Publish Run identity, physical target, expected H와 M/tree, outcome/effect state, Git diagnostic을 보존한다.

- 검증 실패: `rejected / not_started`.
- 사전 head 불일치: `head_changed / not_started`.
- Ref transaction dispatch 후 오류: `unknown / unknown`. 자동 재시도하지 않는다.
- Commit 응답 수신: `update_acknowledged / unknown`, `RefConfirmed=false`.

성공 응답도 exact target ref 확인의 대체가 아니다. 아래 reconciliation으로 원래 intent와 실제 ref를 대조하며, Flow의 exact 확인 수락 전에는 Task 완료·dependent admission을 허용하지 않는다. Retired round의 scheduling reservation은 실제 writer 종료 뒤 별도 owner release 경로로 해제할 수 있으며 게시 성공을 뜻하지 않는다.

## 응답 유실과 read-only reconciliation

`Root.QueryIntegrationIntent` 또는 admission replay에서 얻은 durable intent를 `bridge.ReconcileIntegrationIntent(ctx, intent, pinnedTarget)`에 전달한다. Bridge는 원래 reservation/target/ref를 대조하고 `studio.ReconcileIntegrationCommand`의 `IntegrationRefIntent`로 정규화한다. 이 command에는 mutation flag가 없으며 새 Run identity로 대체하지 않는다. 기존 Publish 응답이나 source workspace가 없어도 복구할 수 있다.

- `studio.ReconcileIntegration`은 local physical target에서 한 번의 ref enumeration으로 exact ref name/OID/direct-ref 상태를 관측한다. Exact M commit과 intent의 tree가 일치할 때만 `ref_confirmed / confirmed`, `RefConfirmed=true`, `ObservedHead=M`을 반환한다. No-op도 같은 검증을 거친다.
- Exact H는 `expected_head / unknown`, H/M과 다른 commit은 같은 tree여도 `ref_conflict / unknown`이다. 이 관측은 최초 dispatch의 `not_started` 증거가 아니다. Ref 유실, symbolic ref, 잘못된 binding, 취소, Git 오류는 `parked / unknown`과 diagnostic을 반환한다. Caller는 evidence와 error를 함께 보존하며 blind replay하지 않는다. 원 unknown 자체는 durable target lock이 아니며 실제 live writer와 현재 round의 queue 조정은 유지한다.
- `Kind="remote"`는 local ref로 대신 확인하지 않는다. 현재 trusted remote observation transport가 없으므로 명시적으로 `parked / unknown`을 반환한다. Remote push/read/credential 경로는 여전히 비활성이다.
- Ref update 응답 또는 Flow result commit 전 crash에서 intent만으로 반복 관측할 수 있다. 남은 `worktrees` crash fence를 획득하거나 제거하지 않는다. 확인 evidence가 있어도 fence 정산은 별도이며 게시 안전 검증을 우회하지 않는다.
- Evidence는 원래 intent/reservation/Publish Run/target/H/M/tree를 보존한다. 이는 관측 시점의 ref 상태이지 외부 writer를 영구 차단하는 보장이 아니다. 후속 Flow settlement가 같은 intent에 한 번만 수락하고 Task completion/next admission을 결정한다.

현재 Start 안에서 `PrepareIntegrationRetry`는 원 intent·예약·Publish operation과 현재 scope/hold/retained resources를 대조한다. Intent 직후 operation 저장 전 중단도 원 claim과 자원을 확인해 같은 operation으로 복구한다. `RetryIntegration`은 H를 다시 관측하고 `ValidateIntegrationRetry`를 통과한 뒤 같은 H→M CAS만 실행한다. 검증과 commit 사이 ref 변화는 Git expected-old 검사가 막는다. 성공 응답 후에도 exact M/tree를 재확인하며, joined retry의 publish operation만 정산하고 다른 호출·효과·사용량은 보존한다.

현재 round의 publication 복구는 원 Publish intent를 보존한다. Retired round의 unknown만으로 새 Start의 작업을 막거나 target을 영구 예약하지 않는다. 결정적 Publish에 Studio Session이나 operation 기록이 없다는 사실만으로 복원 불가를 판정하지 않는다. Start는 이 source를 effect owner에게 맡기며, 현재 실행 권한을 가진 runner가 먼저 원 intent를 재관측·정산한다.

Foreign ref는 Studio의 exclusive publication fence 아래 재관측해 `ReconcileIntegrationConflict`로 전달한다. Flow는 원 terminal result를 덮어쓰지 않고 conflict evidence, 새 Prepare→Gate→Review→Publish chain과 queue transfer를 한 transaction에 기록한다. 원 reviewed tree/pass는 새 candidate의 승인으로 재사용하지 않는다. Retired round는 실제 writer join 뒤 기존 scheduling release 경로를 사용한다. M 게시 응답을 잃은 뒤 ref가 N으로 전진해도 원 unknown을 성공으로 고치거나 N을 되돌리지 않는다. 관측 실패를 다른 Task의 독립 실행을 막는 전역 오류로 바꾸지 않는다.

## Flow의 확인 정산과 next admission

Trusted composition은 `bridge.IntegrationConfirmationCommand(commandID, intent, evidence)`로 Studio의 `ref_confirmed / confirmed`만 정규화한 뒤 `flow.Root.ConfirmIntegration`에 전달한다. `update_acknowledged`, unknown, 다른 origin/target/H/M/tree 또는 exact M이 아닌 observation은 거부한다. 이 경계는 model Tool이나 외부 API가 아니다.

- Flow는 durable intent의 원래 Project/ExecutionID, reservation, reviewed candidate binding을 대조한다. Admission 당시 Prepare/Gate/Review 검증을 거친 intent가 필수이며 H=M인 no-op도 예외가 없다. Generic `Settle`/`SettleDevelopment`의 `ref_confirmed` 주장은 확인 정산을 대신하지 않는다.
- `flow_integration_settlements`의 intent별 단일 `ref_confirmed` receipt, publication Artifact, 현재 completion leaf, dependent ready projection/event와 target 예약 해제를 한 transaction에 반영한다. 실제 후속 실행은 기존 `Claim`의 dependency/resource/command receipt 경계를 통과한다.
- 같은 command 또는 다른 command ID의 동일 confirmation은 원래 receipt를 반환한다. Commit 응답 유실 뒤 재전송해도 publication Artifact·completion·next Run을 복제하지 않는다. 기존 `head_changed` 정산은 confirmation으로 교체하지 않는다. 신규 초기화는 현재 `internal/flow/integration_schema.sql`만 사용하며 구형 schema 자동 변환은 제공하지 않는다. 기존 자료나 미정산 effect를 삭제·초기화하지 않는다.
- Restart 뒤 원래 Run이 `interrupted`/parked여도 terminal result를 고치지 않고 별도 effect acceptance로 현재 leaf를 정산한다. 살아 있는 원래 Run은 `interrupted`로 revoke한다. 새 Run이 생겼거나 lineage/완료 leaf/예약이 바뀌었다면 이전 confirmation을 붙이지 않고 실패 폐쇄한다. 이미 `failed`/`skipped`인 leaf도 거부하여 전파된 dependent skip을 부분 성공으로 덮어쓰지 않는다. Query의 intent state는 `ref_confirmed`가 된다.
- Ref 확인은 private workspace cleanup이나 provider 종료의 증거가 아니다. 관련 resource와 Studio operation evidence는 보존하고 Run revoke와 같은 transaction에서 미정산 호출도 `quarantined`로 남긴다. 이후 호출 정산은 원 Studio operation의 trusted evidence가 필요하며 target-only Git reservation만 해제한다. Studio crash fence도 자동 제거하지 않는다.

Bridge 개발 dispatcher는 위 원자 Review 정산과 pinned target 설정·실제 executor dispatch를 연결한다. `TestIntegrationAcceptanceReviewedTreeAfterLostResult`도 Review 결과와 readiness를 함께 정산하며 테스트 SQL로 leaf를 열지 않는다. Maestro의 개발 세션 기동 연결은 별도의 제품 entry point 경계다.

## 검증

`TestCandidateUsesActualTargetAndStagesNewMerge`는 target에만 있는 외부 H, 생성 전 target에 없던 M의 staging, H0→M1→M2의 연속 게시·exact reconciliation과 source ref H0 보존을 검증한다. `TestIntegrationStaging*`, `TestIntegrationGitTargetReplacementAndSourceAlias`, `TestIntegrationTransportMissingObjectsAndPartialPack`, `TestCandidateHeadChangesAfterObservation`은 pin/binding 오류, 교체·linked alias, 취소·부분 pack·누락 객체, 외부 head 변경 및 unknown fence를 검증한다.

Windows native Git fixture를 `TestPublishIntegration*`에서 실행한다. Fast-forward, 3-way exact M, no-op, stale head, validation 뒤 direct/symbolic ref 경합, prepared lock 중 writer 차단, admission/tree/provenance 오류와 commit 응답 유실을 확인한다. `TestPublishAdmission*`은 Bridge의 flag 소비와 reservation/ref binding을 검증한다. 기존 `TestIntegrationIntent*`가 Flow의 durable admission/replay 규칙을 고정한다. `TestReconcileIntegration*`은 응답/result 유실 뒤 반복 확인, no-op, crash fence 보존, 같은 tree의 다른 commit 거부와 mutation 없는 unknown 반환을 확인한다. `TestReconcileIntent*`는 durable intent의 원래 Run 보존과 잘못된 reservation/target/ref 거부를 검증한다. Flow/Bridge의 `TestIntegrationConfirmation*`은 next 조기 claim 금지, no-op의 전체 stage 검증, 동시 중복·reopen·receipt 직전 rollback, 원래 terminal result 보존, 새 Run/forged evidence 거부, private quarantine 보존, fatal failure 전파 뒤 confirmation 거부 및 outstanding call의 quarantine/reconciliation을 검증한다.

#447에서 exact H를 영구 unknown으로 남기던 기대는 같은 intent의 안전한 재시도로 대체된다. 제품 회귀는 원 intent 재시도 뒤 후속 Task의 finalization과, ref 자체가 없는 경우 원 의무·무재전송·다른 Task의 current 상태 조회를 구분한다. 같은 target이 없는 새 worktree 실행까지 안전하다고 가정하지 않는다.

## 원본 Project branch 통합

#464는 별도 bare 게시 뒤 수동 반영하는 경로 대신 기존 Publish의 target을 등록된 원본 Project checkout/branch로 직접 pin한다. 새 setup과 폴더 연결은 원본 경로를 사용한다. 기존 bare executor는 명시적으로 pin한 독립 저장소용으로 유지하며 중간 게시 단계나 별도 완료 ledger를 추가하지 않는다. Flow의 admission·reservation·intent·exact confirmation과 Maestro conflict 경로는 그대로다.

원본 checkout 게시도 H→M ancestry와 exact reviewed tree를 검증한다. 원본 `.git/theora-integration.lock`으로 게시를 직렬화하고 기존 expected-H ref transaction을 prepare한 뒤 (Git은 current branch와 HEAD를 함께 잠근다) 현재 권한을 재검사한다. index.lock도 checkout 검증부터 ref commit 응답까지 유지한다. Private 임시 index로 checkout을 계산하고 실제 index를 교체하되 index.lock은 유지하므로 HEAD보다 먼저 파일을 바꾸는 `git switch`도 차단한다. HEAD가 pin한 branch일 때만 Git `read-tree --no-sparse-checkout -m -u H M`으로 index와 작업 트리를 적용하고 ref를 commit한다. 새 merge tree나 commit 메시지를 만들지 않는다. 다른 branch는 아래 보호된 복귀를 먼저 거치며, tracked dirty/staged 상태, skip-worktree/assume-unchanged index는 거부하며 Git read-tree가 ignored 파일은 덮어쓸 수 있으므로 exclude 없는 untracked 목록과 candidate 추가 경로의 중첩을 먼저 검사해 거부한다. Task의 linked worktree는 그대로 유지한다. Git lock을 무시하는 raw filesystem writer에 대한 sandbox는 아니다.

취소·I/O 오류가 checkout과 ref commit 사이에 나면 일부 checkout 효과와 H가 남을 수 있다. 자동 rollback/reset하지 않으며 unknown을 보존한다. 재관측이 H여도 dirty 상태이면 같은 intent 재시도가 거부되어 owner 정산이 필요하다. M 응답 유실은 기존 read-only reconciliation과 Flow의 멱등 confirmation으로 완료한다. 프로세스 crash가 남긴 owner fence/ref/HEAD lock도 자동 제거하지 않는다. Ref M의 확인은 사용자가 이후에 만든 checkout 변경을 지울 권한이 아니다.

기존 운영 설정과 실행 candidate의 target pin은 자동 전환하지 않는다. 별도 배포에서 현재 `ProjectDevelopmentConfig.IntegrationGitTarget`을 등록된 `GitRepository`/원본 full branch ref에 대해 `PinIntegrationGitTarget`으로 생성한 pin으로 설정한다. 기존 intent·candidate는 봉인된 원래 target을 유지하며 재해석하거나 DB에서 보정하지 않는다. 통합 완료는 그 작업에 고정된 target의 exact M 확인으로 판정하므로 원본 main을 요구하는 새 작업은 원본 target으로 시작해야 한다.

## 저장 브랜치 복귀와 main 재준비

Publish는 intent admission 전에 현재 operation 권한 아래 저장된 branch로 복귀한다. Studio는 원본 checkout fence와 실제 index.lock을 유지하고 private index로 `git switch --no-guess --no-overwrite-ignore`를 실행한다. Git hooks는 비활성화한다. Dirty/staged, assume-unchanged/skip-worktree, ignored/untracked 장애물과 다른 checkout의 branch 점유를 강제로 해제하지 않는다. Admission 뒤에도 ref transaction 전에 같은 조건을 다시 검사한다.

다른 checkout이 저장 branch를 점유하여 switch를 거절했고 HEAD/index/작업 트리가 변하지 않았음을 Studio가 확인한 경우만 `main_fallback`을 요청한다. Flow는 원래 readiness의 exact candidate, 예약과 intent 미생성을 대조하고 해당 시도에 새 Prepare → Gate → 독립 Review → Publish를 원자적으로 설치한다. 기존 `head_changed`는 같은 ref의 H 변화만 나타내며 이 결과로 위장하지 않는다. 새 시도와 그 후속 복구의 `MainIntegration` lineage만 같은 physical pin의 `refs/heads/main`을 선택한다. 원 Project 설정, 이전 후보·Gate·Review·intent는 불변이다. 새 Prepare가 main의 현재 H를 읽으며 예전 판정을 이전하지 않는다. 첫 main Prepare가 Gate 전에 충돌하면 기존 저장 branch의 현재 유효한 Task grant를 먼저 검증하고 Studio DevelopmentAccess로 exact main scope를 발급한다. Ref 외 scope 차이, 누락·철회된 grant와 변경된 권한 정책은 허용하지 않는다.

Queue key는 이 설정의 직렬 통합 lane으로 유지한다. Main fallback도 같은 lane의 예약을 새 Prepare에 넘기므로 저장 branch와 main 시도가 겹쳐 실행되지 않는다. Key는 ref 선택 권한이 아니며 exact branch는 owner-selected 시도와 Studio candidate·readiness·intent에서 대조한다. 전역 target 교체나 범용 rebind/migration 없이 기존 정산·Git CAS·physical checkout fence를 재사용하는 선택이다.

이미 main인 시도는 다시 main fallback하지 않는다. Dirty/lock/취소/identity 오류와 부분 checkout 가능성이 있는 일반 오류는 fallback의 근거가 아니며 미정산 상태와 파일을 보존한다. Main 자체가 없으면 현재 실행을 park한다. 실제 Prepare merge conflict만 기존 Maestro Investigation에 전달한다. 복구 정책이 허용한 명시적인 conflict `abandon`은 현재 head·source·scope·정산 완료를 검증한 뒤 기존 Flow projection으로 해당 Task 실행을 실패 종결한다. 원 Run/result/receipt는 삭제하거나 성공으로 바꾸지 않는다. 일반 `observe`/`user_decision`은 종결로 해석하지 않는다. 기존 운영 정책을 DB에서 자동 보정하지 않는다.