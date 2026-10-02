# 실행 projection과 재접속

Bridge의 현재 read-only 실행 조회 계약이다. 실행 승인, lifecycle 변경, scheduler 및 Maestro process health를 정의하지 않는다. 권한과 UI 상태의 정본은 [UI API 계약](ui-design.md#9-api-보안과-상태)이다.

`ExecutionProjection.Briefings`는 이 owner 조회들을 Task의 현재 NodeRun별로 연결한 bounded projection이다. Flow의 목표·현재 Graph·고정 input/Artifact·stop/effect, Crew revision, Studio의 manifest·loop/checkpoint·workspace·누적 usage와 Maestro 관측을 새 store 없이 참조한다. 병렬 sibling Run의 workspace·budget·중단은 섞지 않고 각각 source Run/AgentRun identity를 가진다. 작업자가 보고한 완료/다음 행동은 `ModelClaims`/`Reported`로 표시하고, accepted Artifact·owner interruption과 구분한다. briefing의 `Revalidation.ExecutionAuthority`는 항상 false이며 새 효과 전 현재 Graph, Crew 권한, workspace 소유권, effect와 budget admission을 다시 확인해야 한다.

이 상세 UI briefing 전체를 모델 요청에 주입하지 않는다. Studio가 Session의 이전 입력과 새
admitted 업무를 비교해 실제로 바뀐 업무·입력만 `owner_evidence_not_instructions`로 H 끝에
추가한다. 최초 목표는 B에 한 번 제공한다. 관측 시간·내부 revision·계량 세부사항의 변화는
그 자체로 새 모델 입력이 아니다.

현재 Task 화면은 `POST /api/execution/control/query`를 사용한다. Flow의 task current pointer,
workflow와 마지막 완료 단위, indexed active claim/미정산 operation 유무, Studio의 작은 budget
projection만 읽는다. 과거 Run 수나 transcript 길이가 조회/역직렬화 payload를 늘리지 않는다.
기존 DB에 새 current pointer가 없으면 `current_state_unavailable`을 반환하며 조회에서 과거
실행을 자동 변환하거나 후보를 찾지 않는다. 상세 Run/로그는 사용자가 여는 별도 이력 경로다.

## Public boundary

- `POST /api/execution/query`: `ExecutionProjectionRequest{Project, Goal, Limit, Cursor}`. 기존 `LocalAPI`의 session/Origin/Project 검사를 그대로 통과해야 한다. 이 경로는 owner state를 변경하지 않는 projection이다.
- `Limit`은 1–100이며 **event page** 크기다. Graph/Run의 제품 상한이 아니다.
- `flow.Root.QueryExecution`: 선택 Goal의 runtime/과거 Run, Project scope/policy/control, 공유 call resource 보유량과 Project event를 같은 read transaction에서 읽는다. `Runtime.Frontier`는 관측일 뿐 admission 허가가 아니다.
- `crew.Root.QueryCurrent`: 최신 설정 revision을 동일 owner transaction에서 조회한다. 기존 `Query`는 계속 exact revision을 요구한다.
- `studio.Store.QueryExecution`: Project의 immutable AgentRun/Lane/manifest digest와 invocation/usage evidence를 같은 owner snapshot에서 조회한다. 상세 admission의 claim token, private context와 host 경로는 반환하지 않는다.
- Studio 실행 항목은 공개 가능한 loop phase/cursor/checkpoint reference, 0과 unknown을 구별하는 누적·승인·remaining budget, opaque allocation identity와 실제 owned worktree의 base/HEAD/tree/dirty 관측을 제공한다. 일반 Project 조회는 live Git을 열지 않아 `owner_evidence_unavailable`일 수 있다. trusted incident composition이 source Run을 실제 관측하면 receipt 누락·손상, stale ownership, workspace path 누락, Git read 실패와 content read 실패를 구분한다. 성공한 순차 Git read는 `observed_non_atomic`, 상한 때문에 일부만 읽었으면 `observed_bounded`로 표시하고 content digest를 재검증 근거로 사용한다. 경로와 raw diff를 공개 projection에 넣지 않으며, 조사에 필요한 bounded checkpoint·status·diff는 기존 `source.read`가 열 수 있는 immutable Project source로 따로 봉인한다.
- `incident.ConflictIncidents.QueryProject`: Maestro의 semantic incident와 analysis Node identity를 조회한다. 명령이나 repair 권한은 반환하지 않는다.

Bridge는 Maestro를 직접 import하거나 DB를 열지 않는다. 신뢰된 host가 `LocalAPIConfig.MaestroQuery`에 read-only peer를 연결하고 `incident.Observation`을 `bridge.MaestroObservation`으로 매핑한다. Peer가 없으면 `unavailable`을 반환한다. 이것을 정상 process health나 incident 없음으로 해석하면 안 된다. 현재 기본 local server에는 Maestro peer transport가 연결되어 있지 않다.

## Snapshot과 cursor 적용

이 절의 cursor와 재조회는 `/api/execution/query`의 owner metadata용이다. Task 로그
본문을 다시 읽거나 dispatch 전체를 교체하지 않는다. 선택 Task의 로그는 아래의 별도
Studio snapshot/replay/stream 계약을 사용한다.

첫 요청 예시:

```json
{"Project":"project","Goal":"goal","Limit":100}
```

후속 요청은 응답의 `Cursor`를 **그대로** 같은 Project/Goal 요청에 포함한다. Cursor는 session bearer가 아니며, 재시작 후 새 인증 session에서도 사용할 수 있다.

1. 응답의 owner별 snapshot을 교체한다. 이 응답은 cross-owner atomic transaction이 아니라 revision vector다. Owner 간 상태 차이를 자체 lifecycle 판정으로 메우지 않는다.
2. `Events`는 invalidation/evidence identity다. Flow event의 원본 effect/command payload는 공개하지 않는다. `(Project, owner, Sequence)`로 중복을 제거하고 event를 실행 명령으로 replay하지 않는다.
3. `HighWater`는 해당 snapshot과 같은 transaction의 journal 상한이다. `Next`는 실제 반환한 마지막 event이며 `More`가 있으면 다음 page를 조회한다. Snapshot은 event page가 끝나기 전에도 더 최신일 수 있으므로 event를 snapshot 위에 lifecycle patch로 적용하지 않는다.
4. Snapshot revision은 content digest다. Event가 없는 scope/policy 변경도 다음 canonical 재조회에서 `Changed`로 검출한다. Flow의 단순 관측 시계 증가는 revision에 포함하지 않는다.
5. Owner 조회 실패 시 그 owner의 cursor를 전진시키지 않는다. `Data`는 없으며 `query_failed`, `Retryable`, 이전 revision이 있으면 `Stale`를 표시한다. Client가 보관한 이전 화면은 stale 표시 없이 재사용하면 안 된다. `not_found`와 연결되지 않은 `unavailable`도 정상 빈 snapshot과 구분한다.
6. Cursor가 owner journal 상한보다 앞서면 `Reset`과 0부터 다시 읽은 page를 반환한다. Project/Goal이 다른 cursor와 음수 cursor는 거부한다.
7. Client는 한 snapshot 요청씩 순서대로 적용하거나, 이전 요청의 늦은 응답을 폐기한다. Digest의 크기를 비교해 시간 순서를 추정하지 않는다. Snapshot 재조회가 정본이므로 disconnect 중 모든 event의 exactly-once 전달을 가정하지 않는다.
8. 각 owner의 `ObservedAt`과 revision은 서로 다른 시점이다. Briefing은 이를 원자 snapshot으로 합성하지 않으며, structured interruption의 wake 조건은 재조회 조건일 뿐 Tool/model 재실행 command가 아니다. 동일 cursor/revision 재조회와 늦은 event는 owner CAS를 우회하지 않는다.

조회는 Run/slot/receipt/epoch를 만들거나 unknown effect를 해제하지 않는다. Flow resource의 `Held`는 전체 runtime, `ProjectHeld`는 현재 Project, `Quarantined`는 격리 보유량이다. 다른 Project의 Run identity는 반환하지 않는다.

## UI metadata 구독과 화면 수명

기존 workspace owner가 `POST /api/project/changes/stream`에 `{Project}`로 연결하고 현재 보이는 화면의 canonical snapshot을 조회한다. 기존 POST stream의 bearer·Origin·Host·Project 검증을 사용한다. `ready`, `changed`, `server_closing`의 data는 모두 `{}`이며 command·effect·credential·다른 Project identity를 전달하지 않는다. Server가 owner subscription을 설치한 뒤 `ready`를 보내고, UI는 최초 연결과 재연결 모두 이 신호 뒤에 snapshot을 시작한다. 등록과 최초 조회 사이의 변경을 놓치지 않으며 event를 lifecycle patch나 command로 재생하지 않는다.

Flow·Crew·Studio의 관련 commit은 coarse dirty 신호를 발생시킨다. Owner 단위 신호이므로 공유 owner의 다른 Project commit도 현재 허용 Project의 재조회를 유발할 수 있다. Read-only query, rollback, unchanged receipt replay와 로그 text fragment는 metadata 신호를 발생시키지 않는다. 변경 없는 store와 정상 연결에서는 Task 목록·실행 제어·development·선택 상세·설정·sidebar 계정의 주기 metadata query가 **0회**다. Heartbeat comment는 owner snapshot을 읽지 않는다. 연결이 끊겼을 때의 1초 transport 재연결은 metadata polling이 아니며 `ready` 전에는 snapshot을 조회하지 않는다. 401/403은 자동 재연결을 멈추고 명시적 인증 갱신을 기다린다. Metadata snapshot 조회 실패는 즉시 기존 stale/error 표시를 유지한다. 정상 구독 중 transient transport 실패(응답 body 전송 실패 포함), HTTP 5xx 또는 owner part의 `query_failed` + `Retryable`만 기존 workspace 갱신 queue에서 1·2·4초 backoff로 최대 세 번 자동 재조회한다. 성공한 다른 owner 조회와 retry 자체의 queue 병합은 예산을 늘리지 않으며, 다음 dirty·focus·명시적 workspace 갱신은 새 예산을 시작한다. HTTP 4xx·잘못된 JSON은 자동 재조회하지 않는다. 예산 소진 뒤에는 다음 외부 갱신을 기다리며 정상 상태의 주기 query는 여전히 0회다. Command와 receipt 작업은 자동 재전송하지 않고, 선택 Task의 log snapshot/replay는 별도 로그 protocol을 유지한다.

`changed`, focus와 관련 로컬 동작은 같은 갱신 queue에 합친다. Query 중 변경은 dirty로 유지하여 완료 후 한 번 더 canonical snapshot을 조회한다. 모든 화면에서 sidebar 계정을 갱신한다. 작업·실행 기록에서는 Task 목록, 실행 제어, development와 열린 상세·선택 history도 갱신한다. History의 현재 작업 상태는 Task 목록의 실제 freshness가 current일 때만 표시한다. 설정에서는 현재 section의 owner를 다시 읽으며 기존 dirty draft와 revision 충돌 보호를 유지한다. Pending command는 query 성공으로 승인하거나 해제하지 않으며 명시적 원본 receipt 재확인 계약을 유지한다. 사용자가 시작한 OAuth login의 status command 확인은 별도 로그인 protocol이다.

Document 숨김과 pagehide는 project subscription 및 선택 Task의 로그 stream을 종료한다. BFCache 복귀와 visibility 복귀는 새 구독의 `ready` 뒤 fresh snapshot으로 재개한다. 인증 갱신은 이전 구독을 abort하고 generation으로 늦은 callback을 폐기한다. Snapshot backoff도 구독 종료·숨김·pagehide·인증 교체에서 취소하며, 늦게 끝난 이전 조회나 dispose/suspend된 상세 reader는 새 retry를 예약하지 못한다. 상세 닫기·다른 화면 이동은 해당 reader를 suspend하며 다른 Task 선택은 이전 reader를 dispose한다. `POST /api/run/logs/stream`은 선택 Task의 로그만 전달한다. 로그 fragment는 workspace metadata 재조회를 유발하지 않으며 metadata parser의 allowlist도 로그 parser와 분리한다.

## 선택 Task의 공개 로그 snapshot, replay와 stream

`POST /api/run/logs/query`는 `{Project, Goal, Task}`로 fresh snapshot을 시작한다.
Studio는 한 read cut에서 Project evidence high-water `S`, Task candidate keyset과 target
내용을 고정한다. Bridge는 Flow의 `TaskLineageReceipt`로 Project/Goal/Task와 current
execution Graph ID에 속한 전체 immutable revision의 허용 NodeRun을 대조하고, 각 Run의
원 Graph revision·Node identity에 연결된 AgentRun만 선택한다. Current Graph revision은
현재 stage 표시이지 로그 접근 경계가 아니다. Flow fact를 Studio journal에 복사하지 않는다. Snapshot page는 같은 `S`와
opaque paging position을 유지하며 current-state `QueryRunLog`를 다시 호출하지 않는다.

Snapshot paging이 끝나면 Bridge는 Project 구독을 등록하면서 high-water `H`를 원자적으로
잡고 lineage를 다시 검증한다. Studio durable replay로 `(S,H]`를 읽은 뒤
`ReadyThrough=H`를 반환한다. Snapshot 도중 새 Run, delta 또는 final response가 생겨도 이
순서로 누락 없이 합성된다. 재접속 query는 `{Project, Goal, Task, Scope, After}`로 마지막
완전 적용 위치 뒤를 replay하며, 허용 NodeRun lineage fingerprint가 달라지면 fresh snapshot이 필요하다.
Stage revision만 증가하고 lineage가 그대로면 scope는 유지된다. Studio candidate의 Graph
metadata가 비어 있어도 exact Flow NodeRun·Node binding으로 검증하며 wildcard로 취급하지
않는다. Metadata가 불일치한 candidate만 격리하고 `Owner=studio`와 안전한 cause를 반환해
다른 검증된 로그를 숨기지 않는다.

`POST /api/run/logs/stream`은 같은 bearer, exact Origin/Host와 Project fence 아래의
`application/json` 요청이다. 요청은 최초 `After` 또는 서버가 발급한 `Cursor` 중 하나만
포함한다. Stream cursor는 decimal evidence position과 scope를 현재 LocalAPI session에
봉인하므로 다른 session이나 Task에 재사용할 수 없다. Pre-header 인증·admission 실패는
HTTP status로, header 이후 상태는 JSON SSE event `batch`, `ready`, `scope_reset`,
`catch_up_required`, `server_closing`으로만 전달한다. `batch`는
`dispatch`/`item`/`call`/`record` stable target과 observation-kind allowlist만 포함한다.
Validated native Tool call은 Studio가 bounded category/action/subject/summary로 투영하며 receipt는
status만 갱신한다. Search query, source handle, command argv, file/patch body와 Tool result/error는
이 의미 필드의 입력이 아니다.

Studio commit-order publication과 subscriber queue는 byte-bounded다. 느리거나 끊긴
subscriber는 provider, Tool, Flow 또는 다른 subscriber를 막거나 취소하지 않으며 queue
초과 시 마지막 완전 cursor에서 durable replay한다. Browser는 complete JSON event와
decimal sequence를 검증한 뒤에만 cursor와 target을 갱신하고, target별 최신 sequence보다
오래된 replace와 이미 본 constituent를 거부한다. Text는 fragment identity로 append하고
item completion 때 한 번 Markdown으로 확정한다. Browser는 exact `Manifest.Lane.Agent`와 target의
first sequence로 Task-wide activity timeline을 만들며 같은 worker의 연속 조사를 stable bundle로
묶는다. 완료 Task의 같은 model/DOM은 유지되며 late Tool receipt·usage·recovery는 해당 target과
future grouping fence만 갱신한다. Execution metadata subscription 재조회는 current stage/revision 표시를
갱신하되 lineage scope 변경만 fresh log snapshot으로 연결하며 로그 본문 polling은 없다.

공개 journal과 전송에는 raw provider frame, credential, request/history instruction,
private continuation, reasoning, token-assessment body, raw Tool arguments/output/error,
provider·DB diagnostic 또는 미검증 구조화 JSON이 없다. 이 조회와 stream은 model context,
Crew Tool Authority, retry/resume, Flow acceptance와 effect 정산을 변경하지 않는다.
Public projection 또는 provider-invocation sink 실패는 그 invocation의 후속 public emission만
비활성화하고 canonical decode를 계속한다. Authoritative writer의 public companion insert 실패는
그 companion만 rollback하며 authoritative receipt와 이후 독립 public update를 바꾸지 않는다.

Frame→commit, LocalAPI loopback과 reducer→DOM p50/p95, workload 크기와 query timing은
exact-candidate 관찰 baseline으로 기록한다. 수치 자체는 merge threshold가 아니다. Payload와
subscriber byte safety cap 위반, 입력에 따른 무제한 retained-memory 증가, subscriber가 owner
실행을 막는 동작, body polling 재도입은 계속 실패로 판정한다.

## Studio dispatch evidence

Production `beginOAuthDispatch`는 HTTP 전에 `invocation` intent reference를, `saveDispatch`는 response reference를 해당 원본과 같은 transaction에서 기록한다. `saveOAuthMeter`는 실제 호출의 usage receipt와 `usage` reference를 함께 기록한다. Reference는 `dispatch/<dispatch-id>/intent`, `/response`, `/usage`이며 digest는 각각 원본 evidence/receipt의 SHA-256이다. 원본 OAuth content나 credential은 projection에 포함하지 않는다.

Intent만 있으면 response 미확정이며 성공이 아니다. `NoDispatch`는 response까지 있지만 usage event는 없다. Unknown response의 usage event도 소비 관측일 뿐 effect 성공이나 reservation 해제를 뜻하지 않는다. 저장 실패는 response·meter·projection을 함께 rollback한다. 이 연결 이전에 저장된 response를 query가 쓰기 backfill하지는 않는다. 기존 상세 owner evidence는 `DispatchEvidence`로 조회한다.

## 검증 경계

- Bridge: `TestExecutionProjectionReconnect`, `TestExecutionProjectionPaginationAndProjectFence`, `TestExecutionProjectionPartialFailureAndMaestro`.
- Flow: `TestExecutionQuerySnapshotHistoryAndCursor`와 기존 `QueryRuntime` lifecycle/보존 회귀.
- Studio: `TestExecutionQueryHistoryEvidenceReopen` — 실제 store reopen, 중복 evidence, Project 분리, 비밀 비노출. Windows native `TestExecutionProjectionActualDispatch`와 `TestExecutionProjectionResponseAtomicity`는 실제 local HTTP dispatch, 재접속 revision/cursor, response·meter rollback을 검증한다. `TestOAuthDispatchDurability`는 unknown/unauthorized/NoDispatch의 projection phase를 함께 검증한다.
- Task 로그: Studio의 named `TestRunLogSnapshot*`, `TestRunLogReplay*`,
  `TestRunLogSubscribersObserveCommitOrderAndLocalOverflow`; Bridge의 named
  `TestLocalAPILogSnapshot*`, `TestLocalAPIRunLogStream*`,
  `TestLocalAPIRunLogCursorSealsSessionAndScope`,
  `TestLocalAPIRunLogLoopbackReplayLatency`; Studio의
  `TestRunLogSnapshotSkipsUnrelatedBodiesAtScale`,
  `TestRunLogOneMiBEventReplaysAfterLiveQueueOverflow`; browser의
  `node web/test-run-detail.mjs`, `node web/test-run-log-stream.mjs`와 reader browser
  fixture. 전체 suite나 로그 본문 polling으로 대체하지 않는다.
- Maestro: `TestQueryProjectObservationReadOnly` — 실제 owner query와 immutable incident 보존.

UI의 표시/상세 로그 탭은 [Task 전체 작업 로그](../web/README.md#task-개요--진척--전체-작업-로그)에서 이 query와 exact Run 상세 owner query를 소비한다. Maestro peer transport 설치는 후속 surface다. 이 문서는 milestone 완료 판정이나 relay-owned handoff가 아니다.
