# Studio 단일 Agent 실행

Studio의 `AgentExecutor.ExecuteCodex`는 admitted NodeRun을 기존 HTTP·native Tool broker에 연결한다. Flow가 claim과 업무 lifecycle을, Studio가 원 context·응답·Tool 효과·progress·budget을 소유한다. 기준은 [Agent Run](agents-and-runtime.md#agent-run과-실행-출처)과 [공통 실행 재개](execution-resume.md)다.

## Public boundary

- `NewAgentExecutor(store, ExecutionAuthority)`와 `ExecuteCodex(ctx, LoopCommand, httpExecutor)`에 trusted composition이 Flow의 exact 배정·현재 claim guard와 Tool 권한을 제공한다. Provider 호출 lifecycle은 Studio operation journal이 소유한다.
- 원 manifest·Crew·workspace와 context를 복원하고, 새 invocation은 현재 선택·예산·encoded context admission을 거친다. 과거 완료 결과를 읽는 것은 새 Tool 실행권 발급과 다르다.
- native Tool call의 원 invocation/call identity를 보존한다. 새 효과 직전에 현재 권한과 해당 resource를 검사하며, `resource_protected` 거절은 충돌 없는 Tool을 선택하도록 다음 context에 전달한다.
- `LoopOutput`은 고정 Role 계약을 따른다. implementation/revised artifact의 모델 제출 뒤 실제 reference는 비모델 finalization owner가 발급한다. 모델 제출이 Flow Artifact 수락을 대신하지 않는다.
- `LoopResult`는 manifest/output digest, context view와 dispatch/ToolCall identity를 반환한다. 원 physical receipt와 미완결 Tool의 context 소비 기록은 구분한다.

## Durability와 제한

`studio_loops`의 Run·claim·cursor가 중복 실행과 stale writer를 막는다. 동일 완료 요청은 저장 결과를 반환한다. Crash 뒤 종료된 ID를 재활성화하지 않는다. Flow가 새 ID의 시도를 승인하고 원 checkpoint·receipt를 source로 연결한다. 살아 있는 원 executor의 capacity 대기는 유지하되 대기 후 Stop과 직렬화한 admission을 다시 검사한다. HTTP나 workspace I/O 동안 DB transaction lock을 유지하지 않는다. Caller 취소와 원 receipt 저장은 분리하며 이전 executor는 새 cursor를 쓸 수 없다.

Unknown HTTP/Tool effect는 성공으로 바꾸지 않는다. 미완결 model-only 시도는 현재 capability와 예산 정책 아래 원 소비를 포기하고 새 invocation으로 진행할 수 있다. Tool은 원 receipt를 보존하고 불변 consumption으로 중단 안내를 전달한다. 다음 context와 progress는 그 처리 기록을 재사용하며 실제 mutation은 별도 current resource guard를 통과해야 한다. 필수 원본 손상·저장 실패·명시적 예산·사용자 취소는 계속 차단한다. 스텝 수를 실행 상한으로 사용하지 않는다.

현재 실행 검증과 리뷰 근거는 [복구 이슈 #400](https://github.com/almightie0214/igor-theora/issues/400)의 연결 PR에서 확인한다. 과거 M5-T17의 제한과 실행 기록은 당시 Git 이력에 남는다.

## Progress checkpoint와 lease

`LoopCommand.Progress = ProgressPolicy{Revision, WindowSteps}`는 trusted Role/request composition이 명시하며 loop request에 불변 저장된다. 미지정/0 interval은 HTTP 전에 거부한다. Interval은 총 step cap이 아니다. 스텝 수는 실행 상한으로 사용하지 않는다.

`LoopResult.Progress`와 `Store.ProgressCheckpoint(ctx, lane, run, step)`는 Step/Invocation/ToolCall 수, exact invocation/call 및 context view, generation, 관찰 구간, no-progress action과 Agent report를 제공한다. 각 정상 행동 주기의 checkpoint는 `studio_progress`에 append-only로 저장한 뒤 다음 호출을 허용한다. 중단된 주기의 HTTP/Tool evidence는 기존 dispatch journal에 남으며 checkpoint가 없어도 blind replay하지 않는다.

성공한 workspace Tool의 새로운 whitespace-normalized material을 보수적으로 진전으로 인정한다. 이름/receipt identity 변화, 같은 결과, 실패, whitespace-only 변경 및 `source.read`로 기존 원본을 잘라 읽는 행동만으로는 갱신하지 않는다. `Truncated` 결과는 전체 material의 정규화된 새로움을 증명할 수 없어 갱신 근거에서 제외한다. 특히 leading whitespace가 byte prefix의 절단 위치를 바꾸어도 진전으로 세지 않는다. 이는 의미적 작업 완료 증명이 아니며 동일 내용의 새 파일이나 출력 한도를 넘는 유효 변경도 진전으로 인정하지 않을 수 있다. Artifact/review finding 등 아직 연결되지 않은 신호는 추측하지 않는다.

진전 구간은 generation을 자동 증가시킨다. 진전이 감지되지 않은 구간은 `correct` action과 자연어 `Guidance`를 checkpoint에 저장한다. Agent loop는 최신 Tool 결과 뒤에 같은 문구를 user-role 메시지로 추가해 다음 모델 요청에 전달한다. 문구는 관찰의 한계를 밝히고, 최신 결과와 남은 작업을 검토해 불필요한 반복이면 다른 source·검증·가설을 시도하되 유효한 작업은 계속하도록 안내한다. instructions나 Tool 권한은 변경하지 않는다.

방향 정보는 sparse advisory다. 초기 접근에는 run-fenced `OwnerBriefingEnvelope`를 한 번 구성하고,
진행 중에는 위 material correction 경계에서만 다음 invocation에 `Guidance`를 붙인다. 매 ToolCall마다
판단기를 호출하지 않으며 briefing/guidance는 Agent·Tool·권한·업무 결과를 선택하거나 정산할 수 없다.

실패한 Tool 결과도 최초 signature는 새 근거로 기록한다. 완전한 결과의 Tool 대상과 정규화한 실패 내용을 고정 크기 digest로 비교하고, 최근 16개 signature와 bounded 표시만 checkpoint에 보존한다. Truncated 결과는 같은 실패라고 단정하지 않는다. 같은 signature가 다시 나오면 중간 patch나 step 증가는 그 실패의 해소 근거가 아니며 `failure_correction` event를 공개 로그에 남긴다. 그 교정 뒤에도 같은 signature가 반복되면 횟수 기반 terminal로 끝내지 않고 즉시 `execution_investigation_required`로 기존 Flow Investigation·Maestro Conductor 경로에 연결한다. 원 Run의 checkpoint·누적 budget·effect는 기존 owner 정본에 남는다.

연속 무진전 횟수는 telemetry이며 `no_progress` 자동 종료 조건이 아니다. 매 관찰 구간마다 필요하면 교정 내용을 전달하고 같은 Run을 계속한다. `LeaseThroughStep`은 다음 관찰 경계이며 새 실행 권한이나 충전된 예산을 뜻하지 않는다. 자기 보고와 교정 문구 자체는 generation 갱신 근거가 아니며, 실제 새 material을 관찰하면 누적 횟수를 초기화한다. 별도의 checkpoint 제출 응답을 요구하지 않는다. Tool 결과와 함께 추가된 교정 메시지는 일반 invocation history이며 기존 context admission을 거친다. terminal 응답이나 자원 예산·취소·미정산 effect 때문에 다음 요청이 없으면 checkpoint의 교정 기록만으로 전달됐다고 주장하지 않는다.

현재 회귀는 `TestAgentLoopProgressAndRestart`에서 새로운 자료와 반복 자료 모두 62번째 invocation 완료 및 replay fence를, `TestCodexProgressGuidanceReachesWireAndRecovers`에서 production composition의 다음 wire·Tool 결과 순서·instructions/Tool 보존·reopen checkpoint·진전 회복을 검증한다. `TestAgentProgressGuidancePreservesStopControls`는 반복 중에도 명시적 예산과 사용자 취소가 적용됨을 검증한다. 이전 M5-T18의 자동 suspend 동작과 검증 기록은 commit `cd0b89a`의 역사적 근거이며 현행 완료 조건이 아니다.
