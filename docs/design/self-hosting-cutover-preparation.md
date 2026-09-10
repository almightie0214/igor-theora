# M9 운영 준비와 현재 입력

사용자 최신 지시는 “멈추고 M9 시작해”다. M11-T10–T12의 새 JavaScript runtime 확대는 취소하며 catalog client_version0.153.4와 완료된 T09의 기존 Tool 경로를 사용한다. 이 문서는 정상 owner 승인/게시/실행 receipt를 대신하지 않는다. T01 체크는 실제 준비 결과로 판정한다.

## Coordinator가 완료한 실제 준비

- 별도 root C:/work/igor-theora-selfhost의 source-a/source-b/source-c/source-d는 독립 physical repository다. 각각 clean detached baseline74440db39b18d702731d24e7274a052ef3dd0912/tree5f8c0cf782518b92a3973f3720e3b87a195e0c97이며 hardlink/alternates 및 origin remote가 없다. worktrees/a..d, scratch/a..d도 생성했다. Operational baseline은 이 준비 문서의 최신 commit과 구분한다.
- 공통 target C:/work/igor-theora-selfhost/target.git은 bare/등록 worktree 없음/direct refs/heads/self-hosting, Key self-hosting-local, physical Identity8cf22897:20000:1cf443다. Studio PinIntegrationGitTarget/ObserveIntegrationHead로 시작 OID74440db/tree5f8c0cf를 확인했다. Target 교체·자동 수선 금지.
- 신규 private data C:/work/igor-theora-selfhost/data는 현재 Windows 사용자와 SYSTEM ACL이다. 사용자가 정상 OAuth login을 완료했고 owner list로 계정1개/Auth ready를 확인했다. Operator는 정상 종료했다. 기존 live3/DB/credential을 열거나 복사하지 않았다. Opaque account/catalog/quota identity는 로컬 evidence에 보존하고 실행 전 coordinator가 정상 owner 경로로 갱신한다. 현재 configured concurrency0이며 아직 live inference는 없다.
- 사용자 지정 catalog0.153.4 요청에는 gpt-6-astra와 medium/high 포함 supported efforts가 존재한다. code_mode_only라는 client metadata만으로 provider HTTP function 호출 거부를 단정했던 판단은 철회한다. Theora 자체 capability 차단과 provider wire 지원은 구분해 기존 경로에서 필요한 최소 검증·수정만 수행한다. 근거 없이 capability를 열거나 다른 모델/새 runtime으로 대체하지 않는다.
- 기존 T09 read/write/patch/process·Review·exact local publication의 source/검증은 PR188을 재사용한다. 앞선 catalog 비교와 큰 suite를 반복하지 않는다. 취소 T10의 worktree/attempt/stopped 및 T01 원 error/salvage는 그대로 보존한다.

## 적용할 운영 입력과 남은 실행 경계

운영안은 Astra medium Implement/Fix와 high 독립 Reviewer/필요 Conductor, 최대3 동시 실행, AgentRun continuation lineage당1800000ms, Task 개발 round최대3, local reserve16000tokens, MaxSteps 미지정이다. 이 값은 새 runtime 확대가 아닌 기존 M9 실행안이다. Remote token/금액 hard cap을 보장하지 않으며 local wall은 Task/Goal 전체30분이라는 뜻이 아니다. 실행 지시·실제 설정·scope를 대조하고 account/model/capacity와 Crew/Flow budgets를 정상 owner command로 고정한다. 설정 숫자로 provider의 실제 중첩을 주장하지 않는다.

Coding process의 trusted-local-windows는 host user 권한이며 OS sandbox가 아니다. 사용자에게 고지한 동일 scope 안에서 실행하며 실제 workspace/Run 할당 뒤 coding ProcessApproval을 발급한다. Gate는 Prepare의 exact candidate/checkout/Go executable로 별도 승인한다. 이 미래 receipt를 T01에서 합성하지 않는다. 운영 동의가 적용되지 않는 추가 권한은 coordinator가 구체화한다. 아직 할당되지 않은 미래 receipt 부재만으로 문서 복구를 반복 실패시키지 않는다.

T01 worker는 아래 A/B/C/D/E·exact output·fallback과 이 실제 준비 입력을 대조해 이어간다. 외부 data/계정/운영 host는 coordinator 소유이므로 이미 생성한 경로를 재생성하거나 DB를 seed하지 않는다. 적용 가능한 입력으로 준비를 완료하고 실제 최소 미해결 조건만 정확한 근거와 함께 반환한다. Catalog/native function 지원의 최소 점검을 새 code-mode 구현 milestone로 확장하지 않는다.

운영 public entry는 docs/development-session.md의 DevelopmentSessionConfig와 같은 exclusive runtime UI/연속 실행기다. Bearer는 private pipe/browser memory로만 전달한다. 현재 local 준비 binary/source copies는74440db이므로 필요한 최소 source 변경이 통합된 뒤 coordinator가 baseline/설정과 대조해 운영 binary를 갱신한다. Live3·원 미정산 effects의 삭제/복사/hold 해제와 과거 데이터 migration은 금지한다.

로컬 근거: C:/work/igor-theora-selfhost/EXECUTION-PROPOSAL.md, evidence/physical-preflight.json, evidence/login-state.json, evidence/login-account-observation.jsonl 및 .relay/m6-coordinator/m9-catalog-diagnosis/diagnosis.json. Worker가 외부 경로에 접근할 수 없어도 이 coordinator 관측을 미할당/미로그인으로 되돌리지 않는다. 실제 owner command receipt는 T02 이후 실행 자료로 대조한다.

## 선정한 자기 source Task

Goal의 가치는 운영 UI에서 Task를 찾고 대기 원인과 Run 이력을 쉽게 파악하는 것이다. 새 scheduler·API·DB schema·dependency는 없다. A/B/C는 독립 pure helper와 focused test, D는 실제 제품 화면 wiring이다. 문서나 marker만으로 self-hosting을 증명하지 않는다.

입력 identity 제안은 Project `igor-theora`, Goal ID/Key `self-hosting-operations`, Task ID/Key `selfhost-a`부터 `selfhost-e`다. 현재 Flow에 등록되었다는 주장이 아니다. 기존 identity가 있으면 덮어쓰지 말고 원 receipt/payload를 대조한다.

### A — 복수 검색어 Task 검색

- Write set: `web/tasks-model.js`, `web/test-tasks.mjs`.
- Exact output: named export `taskMatchesQuery(item, query): boolean`. 문자열 `ID`, `Key`, `Objective`를 공백으로 합친 영역에서 공백으로 구분한 모든 nonempty query term이 대소문자 무시 substring으로 존재하는 AND 검색이다. 빈 query는 true, 앞뒤/연속 공백은 무시한다. 입력 불변, regex/HTML 해석 및 Unicode normalization 확대 없음.
- Acceptance: 단어 하나, 서로 다른 field의 두 단어, 불일치 단어, 빈 query, 한국어, regex 특수문자 literal. `node web/test-tasks.mjs`.
- `parseDraft`, `createAPI`, `TaskController`와 publish/replay authority는 보존한다. UI wiring은 D 소유다.

### B — 대기 원인의 비파괴 분류

- Write set: `web/task-graph-model.js`, `web/test-task-graph.mjs`.
- Exact output: named export `runtimeReasonGroups(runtime, task): { physical: string[], integration: string[], other: string[] }`. `task`는 Task ID다. 기존 `runtimeReasons`의 Task filtering·중복 제거·순서를 소비한다. `capacity_wait`, `resource_wait`, `slot_quarantined`는 physical, `integration_wait`는 integration, 나머지는 unknown code를 포함하여 other다. 각 code는 정확히 한 그룹에 한 번 나타난다.
- Acceptance: 세 그룹, unknown code, 중복 frontier/runtime code, 다른 Task 제외, 빈 reason. `node web/test-task-graph.mjs`.
- 원본 reason을 숨기거나 그룹으로 readiness를 추론하지 않는다. `relations`와 layout은 보존한다.

### C — 현재와 과거 Run 개수 요약

- Write set: `web/run-detail-model.js`, `web/test-run-detail.mjs`.
- Exact output: named export `runHistoryCounts(runs, projection): { total: number, current: number, historical: number, unknown: number }`. 입력은 중복 없는 해당 Task Run 목록이다. `projection.Flow.Status === 'ok'`이고 `Flow.Data.Runtime.Nodes[run.Node].LatestRun`이 nonempty일 때 exact `run.Run` 일치만 current, 나머지는 historical이다. Flow 관측 실패 또는 필요한 Data/Runtime/Node/LatestRun 누락은 unknown이다. 빈 목록은 모두 0이며 합계는 항상 total, 입력은 불변이다.
- Acceptance: 복수 Node, retry 이력, 빈 목록, missing LatestRun/Runtime, Flow 실패, 합계 불변성. `node web/test-run-detail.mjs`.
- 서버 전체 이력이 아닌 현재 조회 목록의 개수다. Run 상태로 성공/완료를 추론하지 않으며 pagination·selection fencing·기존 label 계약을 바꾸지 않는다.

### D — 운영 화면 연결

- 선행: A/B/C 각각의 **exact integration confirmation**. Implement 종료 또는 Reviewer pass만으로 시작하지 않는다.
- Write set: `web/tasks.js`, `web/task-graph.js`, `web/run-detail.js`, `web/test-task-browser.mjs`, `web/test-graph-browser.mjs`, `web/test-run-browser.mjs`.
- `tasks.js`의 local `matches`를 A로 연결하되 Goal이 일치하면 전체 Task를 표시하는 동작을 보존한다.
- `task-graph.js`의 inline 분류를 B로 교체한다. raw reason과 other를 표시하며 미보고를 대기 없음/실행 가능으로 바꾸지 않는다.
- `run-detail.js`에 현재 조회 목록의 current/historical/unknown count를 안내한다. Loading/error 때 이전 projection의 count를 최신으로 보이지 않는다. 기존 refresh 실패의 목록 비우기·오류 표시를 보존하며 오래된 목록을 복원하지 않는다. 과거 선택·retry/round·disabled 상태도 유지한다.
- A/B/C focused test와 affected browser surface에서 복수 검색어/Goal 일치, unknown reason, 불완전 Flow count, stale/error 표시와 과거 선택 보존을 검증한다. UI structure/style gate는 구현 worker 계약을 따른다.
- D의 trusted input은 각 publication Artifact ID/digest, producer Run, C/H/M/tree와 confirmation receipt다. D의 pinned base H에 각 M이 ancestor이며 위 export/test가 존재하는지 확인한다. 선행의 원본 C만 checkout하지 않는다. 누락되면 claim/dispatch를 막는다.

### E — 승인 범위 밖 후속

D 이후 `web/tasks.js`, `web/test-task-browser.mjs`에 검색 초기화 button과 input focus 복귀를 추가하는 실제 개선 후보다. Scope/선택은 초기화하지 않는다. E도 Flow에 등록하여 제외를 관찰하지만 이번 종료점은 D다. E 코드 변경·NodeRun claim·AgentRun dispatch는 금지한다.

### 독립성과 Graph 입력

A/B/C write set은 교집합이 없고 서로 신규 export를 import하지 않는다. 현재 baseline에 기존 세 module/test가 있으며 제안한 신규 export는 없다. D만 세 결과를 함께 소비한다. Source 독립성이 physical Git resource나 provider capacity 독립성을 뜻하지 않는다.

`GoalBundle.Edges`에는 `selfhost-a → selfhost-d`, `selfhost-b → selfhost-d`, `selfhost-c → selfhost-d`, `selfhost-d → selfhost-e`의 `requires_success` 네 개만 둔다. A/B/C 간 edge나 batch barrier는 없다. [TaskEdge](../../internal/flow/graph.go)에 artifact port가 없으므로 가짜 cross-Task `consumes`를 만들지 않는다. Exact publication lineage는 trusted task material로 전달한다.

[Development template](../development-template.md)의 실제 Implement/Prepare/Gate/Review/Publish completion을 가진 완전한 `PublishCommand`를 M9-T02의 UI draft에 사용한다. Fake success Node, DB seed, AR queue로 대체하지 않는다. `parseDraft` 통과와 Flow validation을 구분한다. `Mode: through_tasks`, `Endpoints: [{ Goal: self-hosting-operations, Task: selfhost-d }]`의 preview/approval membership은 A/B/C/D이고 E는 excluded여야 한다. Publish Graph revision/content digest, `ExpectedGraphs`, `CandidateDigest`/`PreviewDigest`, 최종 scope revision/membership을 exact 비교한다. Fix/Review expansion은 원래 범위에 남고 새 Task는 자동 포함되지 않는다.

## Fallback checkpoint와 단일 writer 소유권

전환 순서는 `Theora owns → paused/draining → reconciled checkpoint → released → AR owns`다. Unknown이 남으면 `paused/quarantined`에서 멈춘다. 이번 세션은 어느 전환도 수행하지 않았다.

1. UI `/api/flow/control`에 현재 control/scope revision으로 `Paused=true`를 제출하고 exact receipt를 보존한다. 응답 유실은 원 command/payload로 재확인한다. Pause는 새 admission fence이지 진행 중 실행의 종료 증거가 아니다.
2. `/api/flow/control/query`, scope/progress, `/api/execution/query`, `/api/development/query`에서 동일 Project/scope의 active/draining/quarantined 실행을 모은다. Run/AgentRun/Lane/worktree, epoch/dispatch identity, checkpoint/event cursor와 artifact digest를 보존한다. Host의 정상 종료 경로로 admission fence·실행 취소·HTTP 요청·effects를 join한 뒤 stores/lease를 닫는다.
3. 실제 child/descendant 종료·Wait·pipe drain·Tool/process/provider effect를 정산한다. Provider reservation/usage/call hold는 owner reconciliation 전까지 retained/quarantined다. Timeout, disconnect, parent exit나 scheduling release만으로 safe replay/0 hold를 주장하지 않는다.
4. Durable publish intent의 원 reservation/Run/target/H/M/tree를 사용해 `/api/development/reconcile` 또는 `bridge.ReconcileIntegrationIntent`로 read-only exact ref를 확인한다. Exact M/tree와 owner 정산 근거로만 Flow confirmation을 한다. H 그대로, 다른 commit, symbolic/missing ref, unknown은 미확정이며 blind publish/replay하지 않는다. Crash fence를 삭제하지 않는다. 재시작 ref 관측만으로 private workspace/unknown effect를 해제하지 않는다.
5. `flow.Root.SettleIntegrationReservation` receipt와 [정산 경계](../integration-reservation-settlement.md)를 확인한다. Target 예약 해제와 provider/workspace 정산은 별개다. `Released=true` 하나로 전체 writer 안전성을 인정하지 않는다. 모든 이관 resource가 settled, active writer/미확정 intent 없음, exact target ref 재확인이 필요하다.
6. Checkpoint에 source baseline, 현재 target OID/tree, 모든 C/H/M·gate/review/publication reference, scope/control/policy/Crew/rotation/profile revision, Run/effect/hold 목록, 미완료 Task와 budget 잔액을 기록한다. Query별 owner/시점을 남기고 비원자 관측을 단일 원자 snapshot으로 위장하지 않는다. Secret/bearer/private context는 제외한다.
7. Operator가 old host의 dispatch/재시작 차단과 owned process 종료·lease 해제를 확인한다. 작업 파일·Git objects·owner DB/history를 보존한다. AR은 exact ref/checkpoint를 재검증한 뒤 미완료 작업만 이어받으며 확인된 publication은 재실행하지 않는다. AR queue/commit/handoff mutation은 relay 소유다.
8. AR에서 Theora로 돌아갈 때도 동일 순서를 적용한다. 두 scheduler가 같은 target/worktree를 동시에 쓰지 않는다. Unknown이 해결되지 않은 resource는 quarantine을 유지하고 이관하지 않는다. Gate 중단 뒤 재개는 현재 reservation 조회·정산·fresh Prepare round 및 새 candidate 승인 절차를 따른다.

## Repair 대조와 focused 검증

이번 문서 검증의 source는 `c45aab42968eb4378ee027f28588bb12b1ed6d26`, tree는 `96506d910a32ace451620823244475a132482d8e`다. 운영 source copies의 `74440db` baseline과 구분한다. 과거 salvage의 A/B/C/D/E·exact output·fallback 의도는 현재 문서에 반영되어 있다. 과거의 target 미할당·미로그인·운영 host 부재 진단은 위 coordinator 준비 관측과 [현재 운영 entry](../development-session.md)로 대체되었으므로 복원하지 않는다. 외부 운영 경로를 이번 worker가 재관측했다는 뜻은 아니다.

- `node web/test-tasks.mjs`, `node web/test-task-graph.mjs`, `node web/test-run-detail.mjs`: Windows native PASS. 기존 model/controller 회귀이며 신규 A/B/C 구현이나 live acceptance의 증거는 아니다.
- 현재 source에서 세 신규 export가 없고 A/B/C write set이 서로 겹치지 않음을 확인했다. 기존 `runtimeReasons`, Run의 `LatestRun` 비교, Task 검색과 Graph inline 분류를 exact output 요구와 대조했다.
- Public boundary는 [DevelopmentSessionConfig](../../internal/bridge/session_config.go), [ReconcileIntegrationIntent](../../internal/bridge/integration_reconcile.go)와 기존 owner command/receipt다. 이번 변경은 준비 문서와 설계 연결 링크뿐이며 runtime/API/도구 권한을 변경하지 않는다.
- 문서-only이므로 새 동작의 red/green 및 code/UI gate는 적용하지 않는다. 상대 링크·anchor, source/test 경로, UTF-8/no BOM/newline과 `git diff --check`를 검증한다. 검증 출력은 이번 relay `paths.tmp`의 `docs-check.txt`에 보존한다.

T02 이후에는 coordinator가 위 운영 baseline/binary를 최종 통합 source와 대조하고 정상 owner 경로로 account/model/capacity·Crew/Flow budget·실제 Run별 profile approval과 publish/scope receipt를 고정한다. 이 미래 실행 receipt는 여기서 합성하지 않는다. 이번 worker는 live inference, 외부 data open/seed, target/ref mutation, profile 승인, owner 전환을 수행하지 않았다. 실제 병렬 실행·D 자동 시작·E 제외와 B7 판정은 후속 Task의 검증 경계로 남는다.
