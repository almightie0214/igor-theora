# Studio runtime crash 검증과 M6 인계

Studio / Flow 검증 owner의 M5-T22 evidence다. 기존 fixture의 검증 범위와 M6 소비 경계를 연결하며 milestone 완료, 독립 review 또는 relay handoff 상태를 판정하지 않는다. 정본은 [B4 설계](M5-B4-STUDIO-RUNTIME.md#m5-t22), [공통 실행 계약](B3-B7-IMPLEMENTATION-PLAN.md#worker가-남길-인계), [로드맵](../bootstrap-roadmap.md#b4--studio-model-runtime)이다.

## Source identity와 실행 결과

- Task/base/HEAD: M5-T22 / `423d229845d56e98df4e40fcc24cad3dec85883c`.
- 검사한 source tree: `53952e64591e14740aabf031f81d9540b51647df`. Production/test source 변경 없이 이 문서만 추가한다. 최종 commit/tree identity와 독립 review는 relay가 확정한다.
- 환경: `go version go1.26.5 windows/amd64`, Windows native. Unix native 및 cross-compile은 이번 attempt에서 미수행이다.
- Evidence root: `C:/work/igor-theora/.relay/worker-sessions/M5-T22-423d229845d5/tmp/`. 아래 파일명은 이 root 기준이다. 임시 evidence의 보존/전달은 relay가 소유한다.

| 실행 명령 | 결과 | stdout / stderr |
| --- | --- | --- |
| `go test -json -count=1 ./...` | exit 0, 아래 skip 제외 | `tests.jsonl` / `tests.stderr` |
| `go vet ./...` | exit 0 | `vet.stdout` / `vet.stderr` |
| `go build ./...` | exit 0 | `build.stdout` / `build.stderr` |
| `go build -o <evidence-root>/structurecheck.exe ./cmd/structurecheck` | exit 0 | `structure-build.stdout` / `structure-build.stderr` |
| `<evidence-root>/structurecheck.exe -root .` | 원 tool result에 숫자 exit 없음: 확정 불가 | `structure.json` / `structure.stderr` |

모든 stderr는 0 bytes다. 구조 report는 `b0-structure-v1`, complete=true, 279 files / 1814 functions, soft 11 / hard 0 / blocking 0 / exception 1이다. 기존 source의 soft warning은 이 검증 작업에서 변경하거나 면제하지 않았다. 새 checker를 build한 후 직접 실행했으며 기존 binary의 report를 재사용하지 않았다.

SHA-256:

- `structurecheck.exe`: `d7295615b36b5c0c2ee0bbd4d972108f9f0004f8094bca44901ab5d4d4c612a2`
- `structure.json`: `c0fdab7ee3ce0cc70c69cbc8451d4080a04583f098095ad1151bda759b8dadf6`
- `tests.jsonl`: `b767b5c245423b067b6058d15713599fd679cfe17b5edddc81bb6d7872694b62`.

## 기존 fixture를 묶은 acceptance matrix

아래 test는 별도 mock acceptance engine을 만들지 않고 위 uncached 전체 실행에서 검증했다. HTTP 행은 실제 loopback socket을 사용하는 deterministic fixture이며 외부 provider inference가 아니다. Crash fixture는 durable 중간 상태/응답 유실을 재현하며 모든 OS crash timing을 검증했다는 뜻이 아니다.

| 경계 | 실제 fixture와 관찰 |
| --- | --- |
| reserve 전/후 interruption | [selection_test.go](../../internal/studio/selection_test.go)의 `TestSelectionBeforeReserveCrashAndFixedUnavailable`, `TestSelectionCrashReplayAndPinnedPolicy`: receipt 재대조, pinned policy, cursor 중복 전진 방지 |
| 전역 atomic reserve | [call_reservation_test.go](../../internal/flow/call_reservation_test.go)의 `TestCallReservationAtomicGlobal`, [call_route_test.go](../../internal/flow/call_route_test.go)의 `TestCallRouteGlobalLimitsAndReopen`: 공유 한도와 reopen |
| settle/quarantine | [call_settlement_test.go](../../internal/flow/call_settlement_test.go)의 `TestCallSettlementQuarantine`, `TestCallSettlementExactBindingAndDuplicate`, `TestCallSettlementRecoveryAndReopen`, `TestCallSettlementConcurrentRelease`: unknown hold, exact token, 단일 정산 |
| 최소 adapter 호출/완료 후 reopen | [dispatch_test.go](../../internal/studio/dispatch_test.go)의 `TestHTTPDispatchDurability`: DPAPI fixture credential, 실제 loopback POST 1회, canonical 완료 evidence, reopen 후 중복 전송 0회 |
| HTTP 전/후 실패 | [dispatch_safety_test.go](../../internal/studio/dispatch_safety_test.go)의 `TestHTTPDispatchFailureFences`: route/stale/credential/reservation에서 전송 0회, malformed/truncated/redirect에서 1회 후 replay/settle 거부 |
| Tool dispatch 전/후 result 유실 | [tool_effects_test.go](../../internal/studio/tool_effects_test.go)의 `TestToolEffectLostResult`, `TestProcessEffectReconciliation`: durable intent 후 reopen, file/process blind replay 금지, 동일 quarantine identity |
| Model → Tool → Model / checkpoint | [loop_integration_test.go](../../internal/studio/loop_integration_test.go)의 `TestAgentLoopModelToolModelReplay`, [progress_test.go](../../internal/studio/progress_test.go)의 `TestProgressLeaseLongRunAndRepetition`: 결과 replay와 50회 초과 진전 |
| context / budget reopen | [context_test.go](../../internal/studio/context_test.go)의 `TestContextReplayAndSourceReopen`, [continuation_test.go](../../internal/studio/continuation_test.go)의 `TestContextResumePreservesUnknownEffect`, [budget_final_test.go](../../internal/studio/budget_final_test.go)의 `TestBudgetKnownUnknownKnownAcrossRuns`: 원본 ref, unknown fence, known subtotal 보존 |
| Source/Tool/credential 비노출 | 위 context fixture의 foreign principal 거부, [tools_test.go](../../internal/studio/tools_test.go)의 `TestToolBroker` hidden Tool/foreign Lane 거부, [credentials_windows_test.go](../../internal/studio/credentials_windows_test.go)의 `TestCredentialWriteOnlyReopen`: serialization/environment/DB 평문 비노출 |
| Flow/Bridge fence와 Stop | [studio_runtime_test.go](../../internal/bridge/studio_runtime_test.go)의 `TestAgentAdmissionAndLateResult`, `TestProviderFailureRemainsNodeScoped`, `TestAgentStopDrainsBeforeStoreShutdown`, `TestNormalizedStudioResultPreservesFenceAndUnknown`: stale result와 unknown 정산, provider 장애의 Node scope |

## 미수행과 증거 한계

- **외부 OpenAI 실호출: 미수행, PASS 아님.** Secret/API key 변경·유료 호출·외부 전송을 승인받지 않았다. 지원 adapter `openai-chat-text-v1` / `gpt-4.1-2025-04-14`의 최소 호출은 loopback HTTP와 synthetic response로만 검증했다. [공식 protocol 근거와 fixture](../studio-provider-protocol.md)는 실서비스 가용성 evidence가 아니다. 승인된 환경에서 현재 credential, 실제 selection/reservation과 최소 envelope를 사용해 source-linked response/usage/settlement receipt를 별도로 확보해야 한다. Credential/raw body를 이 문서에 복사하지 않는다.
- **Windows symlink 검증: SKIP, PASS 아님.** 권한 부족으로 Studio `TestWorkspaceLinksAndCreateOnly`, Crew의 Role/Skill symlink escape 2개, structurecheck의 symlink/discovery 7개가 skip됐다. 전체 test exit 0은 이 경계를 증명하지 않는다. 권한을 가진 native 환경에서 해당 fixture를 재실행해야 한다.
- Maestro `TestKillRequestCannotEraseNaturalNonzeroWaitEvidence`도 skip됐다. 상세 사유는 JSON test output에 보존한다. Studio process/DPAPI/HTTP fixture는 skip되지 않았다.
- Unix native/compile-only evidence를 이번 Windows 실행으로 대체하지 않는다. 지원 프로필의 범위는 [process descendant evidence](studio-process-descendant-evidence.md)를 따른다. Trusted-local은 sandbox가 아니다.
- HTTP `stream:false`의 canonical evidence이며 provider SSE 지원 증거가 아니다. Source 비노출은 principal/Tool 경계의 권한 검사이지 승인된 provider 입력 전체를 비밀로 유지한다는 주장이 아니다.

## Claim 작업 자료 보완 evidence

M5-T25 base는 `e95a1f2d0ec1e7fc1c1457410e25bf46de04e82a`다. T22 direct gate의 원 숫자 exit는 확정할 수 없다. [T25 설계](M5-B4-STUDIO-RUNTIME.md#m5-t25)가 기록한 마감 reviewer의 fresh gate exit 0과 이번 보완 source의 fresh gate는 별도 evidence다.

- [Bridge canary](../../internal/bridge/claim_material_test.go) `TestClaimObjectiveContextCanary`: Flow publish → producer 정산 → consumer claim → Crew resolve → admission → Studio loop의 실제 local TLS HTTP body에서 `scripted graph`, `branch`, `left`를 검사한다. 최초 red는 serialized envelope의 Goal canary 누락이었다. Canned terminal response는 전송 내용의 증거로 사용하지 않는다.
- [Claim 인증](../../internal/bridge/claim_http_test.go): foreign Project, stale token, revision 변경, input 누락을 거부한다. HTTP transport는 test 안에서만 loopback으로 고정하며 외부 inference를 하지 않는다.
- [Studio 입력 원본](../../internal/studio/task_material_test.go): 큰 원본의 bounded projection 및 `source.read Source=input:<port>`를 통한 digest 일치, Tool authority, foreign Run/Lane 거부, admission 교체 거부, reopen의 receipt digest/projection/원본 불변을 확인한다. 과거 metadata-only admission은 readback 가능하지만 새로운 context/HTTP 실행 권한이 아니다.
- Repair 검증: `go test -p 1 -count=1 ./...`, `go vet ./...`, `go build -o <task-tmp>/ ./cmd/...`, fresh `structurecheck.exe -root .` 모두 exit 0. 관련 Bridge/Studio/Flow package도 `-count=1`로 통과했다. 이전 session의 resume checkpoint overflow는 harness 오류이며 source gate 실패나 성공의 증거로 사용하지 않는다.
- Evidence root: `C:/work/igor-theora/.relay/worker-sessions/M5-T25-e95a1f2d0ec1-repair-1/tmp/`. `red.log`는 canary 누락 exit 1, `focused.log`와 `tests.log`, `vet.log`는 이번 검증 결과다. Fresh 구조 report는 `structure.json`/`structure.stderr`, 명시 exit는 `gates.txt`, 최종 source hashes는 `source-hashes.txt`에 보존한다. Windows native 결과이며 외부 유료 inference, Unix native, 권한으로 skip된 경계는 PASS로 승격하지 않는다.

Review 보완에서는 Goal/Task objective를 identity가 아닌 nonblank 본문으로 검증한다. HTTP canary는 각각 256-byte를 넘고 줄바꿈과 앞뒤 공백이 있는 objective를 publish하고 실제 요청의 admission을 역직렬화하여 원문 일치를 검사한다. `review-red.log`는 admission `ErrConflict` 재현(exit 1), `review-green.log`와 `review-tests.log`는 focused/전체 test 통과(exit 0)다. `go vet ./...`, fresh command build 및 `review-structure.json`/`review-structure.stderr`의 구조 gate도 exit 0이다. 기존 storage/context capacity 경계는 유지한다.

M6는 Flow `ReadClaimMaterial`의 exact claim 자료만 Studio admission에 전달해야 한다. 큰 입력은 admission 원본과 2048-byte 이하 projection을 분리하고 같은 Run/Lane/Project와 `source.read` Tool authority 아래 bounded Offset/Limit으로 연다. 저장 bound 또는 보호 context capacity를 넘으면 실행하지 않는다. 과거 receipt를 새 자료로 rewrite하거나 metadata-only 과거 기록을 입력 전달 evidence로 취급하지 않는다.

## M6가 소비할 경계

1. [Bridge agent dispatch](../../internal/bridge/agent_dispatch.go)의 `AgentBinding`과 `agentRuntime.DispatchNext`는 immutable Flow request → Crew resolve → Studio admission/execute → normalized Flow settle을 연결한다. [agent_result.go](../../internal/bridge/agent_result.go)의 `normalizeAgentResult`를 우회해 Agent 문자열을 Flow 성공이나 Artifact 수락으로 변환하지 않는다.
2. [HTTP dispatch](../studio-http-dispatch.md)의 `DispatchCommand{Lane, Run, Selection, Input}`와 `DispatchPort`를 유지한다. 실제 예시는 `TestHTTPDispatchDurability`다. reservation 없는 HTTP, stale token, 결과 유실의 account 전환을 허용하지 않는다. `SettleDispatch`는 저장된 terminal evidence의 정산 재시도이지 HTTP 재전송이 아니다.
3. [Agent loop](../studio-agent-loop.md)의 `AgentExecutor.Execute` / `LoopCommand` / `LoopResult`를 Run 단위로 소비한다. 현재 budget/progress와 [실패 admission](../studio-failure-admission.md)을 함께 읽는다. 이전 Task 문서의 당시 미활성화 설명보다 현재 source와 후속 owner 계약을 우선한다.
4. `LoopResult`의 manifest/output digest, context view, invocation/ToolCall identity와 checkpoint를 보존한다. `Store.ToolEffects` / `ReconcileToolEffects` 및 Flow `SettleCall` / `ReconcileCall`의 exact binding을 사용한다. Unknown effect/usage를 timeout, 새 context 또는 NodeRun 종료로 해제하지 않는다.
5. 이번 검증은 임시 fixture만 만들었으며 production checkpoint/effect를 생성하거나 reconcile하지 않았다. M6는 Task worktree 할당, 실제 병렬 claim/dispatch, candidate 준비와 독립 review를 [M6 설계](M6-B5-PARALLEL-DEVELOPER-LOOP.md)에 따라 연결한다. 테스트 수준 Run 격리를 B5 전체 병렬 acceptance로 간주하지 않는다.

Room 사용자 dispatch, native provider harness, 일반 Paging/hybrid search, 추가 scheduler는 이 인계의 산출물이 아니다. 외부 실호출과 skip된 platform 경계의 증거 보완, 독립 review 및 milestone 마감 판단은 남아 있다.
