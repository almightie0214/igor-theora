# Integration Git executor

이 문서는 Studio의 현재 게시 실행 경계와 Flow 소비 계약을 설명한다. Queue, intent admission, Task completion의 정본은 [Graph 실행](graph-execution.md#b6-게시와-복구)이며, 이 executor는 scheduling이나 completion을 구현하지 않는다.

## 호출과 identity

- Flow의 `Root.AdmitIntegration`이 durable intent를 commit한 직후 반환한 `IntegrationAdmission`만 `bridge.PublishAdmittedIntegration`에 전달한다. Query/replay의 `MutationAllowed=false`는 거부한다.
- Bridge는 전달받은 admission의 mutation flag를 I/O 전에 소비한다. Trusted caller는 admission을 복사하여 재실행하거나 flag를 복원하지 않는다. 이 내부 함수는 model Tool이나 외부 API가 아니다.
- Bridge는 reservation, target ref를 대조하고 `studio.PublishIntegrationCommand`로 변환한다. Studio는 retained candidate의 C/H/M, exact tree, Prepare provenance 및 H→M ancestry를 검증한다. Gate/verdict의 수락은 Flow의 기존 admission 책임이다.
- `IntegrationGitTarget.Key`는 Flow가 예약한 physical target key와 같아야 한다. Repository와 ref는 operator-pinned Studio 설정에서 해석하며 Task 문자열이나 mutable remote alias에서 가져오지 않는다.

## 현재 지원 범위

`Kind="local"`인 physical bare repository의 direct `refs/heads/*`만 게시한다. Target에는 exact M과 그 reachable objects가 이미 있어야 한다. Source와 target이 같은 bare object store를 사용하거나 사전 object staging이 끝난 구성이 대상이다. Target은 linked worktree registration이 없는 전용 bare 게시 저장소여야 한다. 기존 `worktrees` 경로는 비어 있는 디렉터리도 거부한다.

게시 executor는 Git common directory의 `worktrees` 경로에 exclusive regular file을 만들고 ref transaction이 끝날 때까지 유지한다. 기존 linked checkout이 있으면 획득이 실패하고, 보유 중에는 Git이 registration directory를 만들 수 없어 동시 checkout 부착도 실패한다. 정상 반환에서는 자신의 파일 identity를 확인한 뒤 해제한다. Crash나 fence 기록/해제 실패로 파일이 남으면 다음 게시를 실패 폐쇄하며 자동 제거하지 않는다. 파일에는 intent/reservation/Run/H/M만 기록하고 mutation authority는 저장하지 않는다. 남은 fence는 해당 intent의 effect를 확인한 후 운영자가 정산해야 한다.

Remote transport, 자동 object transfer, credential 선택은 아직 연결하지 않았으며 mutation 전에 실패 폐쇄한다. 일반 `ls-remote` 후 무조건 `push`나 `--force-with-lease`로 이 경계를 우회하지 않는다. Remote 지원에는 같은 transport transaction에서 expected-H를 보장하는 구현과 별도 검증이 필요하다.

## 실제 ref transaction

1. 사전 head read는 `head_changed` 진단용이다. CAS의 근거가 아니다.
2. `git update-ref --stdin`에 `option no-deref`, `update <ref> <M> <H>`, `prepare`를 보낸다. Git이 expected-H를 비교하고 ref lock을 획득한다.
3. Lock을 유지한 상태에서 target이 direct ref인지 검사한다. `--no-deref`만으로는 같은 H를 가리키는 symbolic ref의 교체를 막지 못한다.
4. Direct ref 확인 뒤 `commit`한다. 중도 오류에서는 stdin EOF로 transaction을 abort하고 자식 프로세스를 회수한다. No-op H=M도 이 경로를 생략하지 않는다.

Git ref lock을 준수하는 외부 writer를 대상으로 한다. 임의의 raw filesystem write를 하는 privileged host까지 격리하는 OS sandbox는 아니다. Hooks, inherited `GIT_*` repository overrides, replacement objects, lazy fetch는 기존 Studio Git runner 정책으로 차단한다. 새 merge tree는 계산하지 않는다.

## 반환 evidence와 후속 경계

`IntegrationPublishEvidence`는 intent/reservation, 원래 Publish Run identity, physical target, expected H와 M/tree, outcome/effect state, Git diagnostic을 보존한다.

- 검증 실패: `rejected / not_started`.
- 사전 head 불일치: `head_changed / not_started`.
- Ref transaction dispatch 후 오류: `unknown / unknown`. 자동 재시도하지 않는다.
- Commit 응답 수신: `update_acknowledged / unknown`, `RefConfirmed=false`.

성공 응답도 exact target ref 확인의 대체가 아니다. 아래 reconciliation으로 원래 intent와 실제 ref를 대조하며, Flow settlement 전에는 Task 완료·dependent admission·reservation release를 하지 않는다. 현재 Bridge dispatcher에는 이 helper를 자동 활성화하지 않는다.

## 응답 유실과 read-only reconciliation

`Root.QueryIntegrationIntent` 또는 admission replay에서 얻은 durable intent를 `bridge.ReconcileIntegrationIntent(ctx, intent, pinnedTarget)`에 전달한다. Bridge는 원래 reservation/target/ref를 대조하고 `studio.ReconcileIntegrationCommand`의 `IntegrationRefIntent`로 정규화한다. 이 command에는 mutation flag가 없으며 새 Run identity로 대체하지 않는다. 기존 Publish 응답이나 source workspace가 없어도 복구할 수 있다.

- `studio.ReconcileIntegration`은 local physical bare target에서 한 번의 ref enumeration으로 exact ref name/OID/direct-ref 상태를 관측한다. Exact M commit과 intent의 tree가 일치할 때만 `ref_confirmed / confirmed`, `RefConfirmed=true`, `ObservedHead=M`을 반환한다. No-op도 같은 검증을 거친다.
- H가 그대로이거나 M의 descendant가 같은 tree를 갖더라도 exact M 확인은 아니다. Ref 유실, symbolic ref, 잘못된 binding, 취소, Git 오류는 `parked / unknown`과 diagnostic을 반환한다. Caller는 evidence와 error를 함께 보존하고 해당 resource를 quarantine하며 blind replay하지 않는다.
- `Kind="remote"`는 local ref로 대신 확인하지 않는다. 현재 trusted remote observation transport가 없으므로 명시적으로 `parked / unknown`을 반환한다. Remote push/read/credential 경로는 여전히 비활성이다.
- Ref update 응답 또는 Flow result commit 전 crash에서 intent만으로 반복 관측할 수 있다. 남은 `worktrees` crash fence를 획득하거나 제거하지 않는다. 확인 evidence가 있어도 fence 정산은 별도이며 게시 안전 검증을 우회하지 않는다.
- Evidence는 원래 intent/reservation/Publish Run/target/H/M/tree를 보존한다. 이는 관측 시점의 ref 상태이지 외부 writer를 영구 차단하는 보장이 아니다. 후속 Flow settlement가 같은 intent에 한 번만 수락하고 Task completion/next admission을 결정한다.

## 검증

Windows native Git fixture를 `TestPublishIntegration*`에서 실행한다. Fast-forward, 3-way exact M, no-op, stale head, validation 뒤 direct/symbolic ref 경합, prepared lock 중 writer 차단, admission/tree/provenance 오류와 commit 응답 유실을 확인한다. `TestPublishAdmission*`은 Bridge의 flag 소비와 reservation/ref binding을 검증한다. 기존 `TestIntegrationIntent*`가 Flow의 durable admission/replay 규칙을 고정한다. `TestReconcileIntegration*`은 응답/result 유실 뒤 반복 확인, no-op, crash fence 보존, 같은 tree의 다른 commit 거부와 mutation 없는 unknown 반환을 확인한다. `TestReconcileIntent*`는 durable intent의 원래 Run 보존과 잘못된 reservation/target/ref 거부를 검증한다.
