# M5 OAuth 보완 — 실행 Task 계약

> 정본 방향: [비교·수정안](M5-STUDIO-OAUTH-REMEDIATION.md). 사용자 선택(2026-09-06): M6 전에 실제 활성화하는 provider는 Codex(OpenAI) 하나다. xAI·Anthropic·기타 provider의 계정 연결과 활성화는 후속 작업이다.
> M5-T25 이후 T26–T39와 [T40 binding 보완](M5-OAUTH-BINDING-REMEDIATION.md) 및 [T41 provider identity 보완](M5-PROVIDER-IDENTITY-REMEDIATION.md)을 큐 표시 순서(T26–T32 → T40 → T33–T34 → T41 → T42 → T35–T39)대로 수행한다. 아래 Task의 개별 완료는 M5 전체 승인이나 M6 시작을 뜻하지 않는다. 사용자 지시(2026-09-06)에 따라 계획·큐·GitHub 정리를 origin/main에 먼저 반영한 뒤 실행하며, 최신 사용자 지시에 따라 coordinator가 전체 독립 리뷰와 지적사항 수정을 완료하면 추가 재승인 없이 등록된 다음 마일스톤으로 진행한다.

## 공통 실행 경계

- [AGENTS.md](../../AGENTS.md), [구조 정책](../code-structure-policy.md), [Agent budget](../agent-run-budget.md), [공통 Task 계약](B3-B7-IMPLEMENTATION-PLAN.md)을 따른다. 구현 전에 자신의 관련 source와 설계 정본을 읽는다.
- Flow는 호출 capacity·claim·retry/replay·NodeRun, Crew는 Role/Tool authority, Studio는 계정·grant·invocation·Lane·context 정본을 소유한다. Bridge는 인증된 운영 command와 composition을 연결한다. Adapter는 provider protocol을 변환하며 다른 subsystem table을 쓰지 않는다.
- 새 production route의 활성화는 T38에서 한다. 그 전에는 완성된 명시적 경계와 fixture로 검증하고 미완성 조합은 unavailable로 둔다. 임시 metadata ready, DB seed, API key/native credential 또는 text Tool fallback으로 새 OAuth 경로를 성공시켜서는 안 된다.
- Codex는 첫 실제 OAuth/HTTP adapter다. 다른 하나 이상의 provider에서 출처가 고정된 **다른 실제 wire shape** fixture를 가져와 공통 의미와 capability 차이를 검증한다. 이는 test-only conformance이며 두 번째 production provider의 지원·로그인·live 성공을 뜻하지 않는다. Native 이름만 바꾼 복제 fixture는 근거가 아니다.
- 과거 cd0/fe0/T25/current admission, dispatch, Tool·budget·terminal receipt의 bytes/digest와 unresolved identity를 보존한다. 과거 API-key 실행을 OAuth로 자동 변환하거나 다시 전송하지 않는다. Readback/reconciliation과 새 실행 권한을 구분한다.
- 각 Task는 관련 실패 경로의 focused regression과 새 exact-tree 구조 gate를 남긴다. Build 성공 후 새 `structurecheck.exe -root .`만 실행하고 stdout JSON/stderr/명시 exit를 보존한다. Soft 상한 증가에는 책임별 유지 근거를 남긴다. 테스트 파일 상한도 상세 정책을 따른다. 근거 없이 통과한 전체 suite를 반복하지 않는다.
- 별도 manager, generic framework/registry, RPC 서버, scheduler, M6 worktree allocator, M8 전체 계정 UI를 추가하지 않는다. 실제 구현 크기가 hard 상한을 넘을 전망이면 책임과 visible behavior 기준의 추가 Task 분해를 요청한다.

## Task별 완료 경계

### M5-T26

**Codex OAuth와 HTTP 지원 프로필을 검증된 계약으로 고정**

- 담당: Studio provider protocol. 선행: T25.
- 먼저 읽기: 수정안 §2·§5·§6·§8 및 현재 `catalog.go`, `protocol.go`, `credentials.go`, `dispatch.go`, `budget_meter.go`.
- 산출물: Codex OAuth client/authorize/token/redirect/scopes, principal 검증, endpoint/header, model/effort/tier, native Tool/terminal/usage/output bound의 profile revision과 evidence를 고정한다. 공식 근거와 고정 reference source, 관찰 시점·미검증 사항을 구분한다. 지원되지 않은 사실을 static model 이름이나 추정값으로 채우지 않는다.
- 완료 조건: endpoint/redirect/header를 model input이나 환경 proxy가 바꾸지 못한다. 지원 여부와 unknown이 구별되고, 보장할 수 없는 capability/hard budget 조합은 unavailable이다. Reference의 과거 live 기록을 현재 OAuth 성공으로 승격하지 않는다. 실제 사용자 로그인은 이 Task에서 요구하지 않는다.
- 인계: 허용 프로필·검증 fixture·미확정 외부 계약을 이후 adapter/account Task에 전달한다. 다른 provider는 conformance fixture 출처와 의미 비교만 기록한다.

### M5-T27

**Provider와 독립적인 Invocation·Tool 계약 및 canonical identity**

- 담당: Studio invocation protocol. 선행: T26.
- 먼저 읽기: 수정안 §4·§5, 현재 `protocol*`, `dispatch_schema.sql`, `loop_protocol.go`, Crew output contract.
- 산출물: versioned InvocationRequest/Event/Result, ordered typed content, Studio ToolCall/Result, terminal/effect/usage의 분리된 의미와 canonical serialization·digest를 구현한다. Provider-native call/item ID는 provider+invocation에 묶인 내부 mapping이며 전역 실행 identity가 아니다.
- 완료 조건: partial arguments/중복·누락 identity/잘못된 event 순서·알 수 없는 effect를 검증한다. Public content와 scoped private continuation을 구분한다. 두 provider의 출처가 있는 서로 다른 text/Tool/terminal/usage fixture와 기대 common 의미를 연결하고 차이·unknown을 보존한다. OpenAI Responses schema나 일반 text JSON 지시를 공통 loop 정본으로 삼지 않는다.
- 인계: codec/HTTP/Tool/context가 소비할 실제 typed boundary와 versioned fixture. 별도 plugin registry나 모든 미래 capability 구현은 제외한다.

### M5-T28

**Studio 자체 OAuth grant 저장과 계정 identity 불변**

- 담당: Studio account persistence. 선행: T27.
- 먼저 읽기: 수정안 §6, `accounts*`, `credentials*`, `accounts_schema.sql`, admission/account replay fixture.
- 산출물: stable local AccountID, verified principal/workspace, AuthGeneration, CredentialRevision과 configuration revision을 분리한다. 불변 credential metadata와 폐기 가능한 protected grant payload를 분리하고 Windows DPAPI 저장·old→new migration/readback을 제공한다.
- 완료 조건: 새 OAuth ready 전이는 trusted verified grant activation으로만 가능하다. 두 계정·principal 중복/바꿔치기 거부, 원자 activation, reopen, 기존 bytes/digest와 unresolved account reference를 검증한다. Secret은 공개 query/journal/log/일반 process environment에 없다. Native credential 파일과 API-key 환경 변수를 읽지 않고 non-Windows 보호 backend 미구현은 unavailable이다.
- 인계: acquisition/refresh/회수가 사용하는 작은 account command·receipt. SQLite page/WAL/backup 물리 소거를 보장한다고 주장하지 않는다.

### M5-T29

**Codex 자체 OAuth acquisition과 검증된 계정 활성화**

- 담당: Studio OAuth lifecycle / Codex protocol adapter. 선행: T28.
- 먼저 읽기: 수정안 §5·§6와 T26 profile, T28 grant command.
- 산출물: PKCE/state/single-use attempt, URL 공개 전 callback listener bind, 제한된 callback/token/OIDC 검증과 취소·timeout·restart 경계를 구현한다. OAuth wire와 principal 검증은 Codex adapter에 두고 activation은 Studio command로 원자 처리한다.
- 완료 조건: 정상 두 계정 acquisition fixture, wrong state/issuer/audience/azp/expiry/subject/workspace, callback 중복, consumed code replay, 취소/실패/재시작을 검증한다. 실패한 재연결은 기존 grant를 덮어쓰지 않는다. ID-token identity 기한과 access expiry를 혼동하지 않는다. 실제 provider flow의 계약 범위 안에서 검증하며 모든 provider에 OIDC/loopback을 강제하지 않는다.
- 인계: 운영자가 호출할 begin/status/cancel/verified completion boundary. Login URL/state/verifier/code/token은 영속 로그·브라우저 저장에 넣지 않으며 공개 attempt ID/안전한 상태만 재조회한다.

### M5-T30

**인증된 운영자의 최소 계정 연결·조회 command**

- 담당: Bridge operator surface / Studio command composition. 선행: T29.
- 먼저 읽기: 수정안 §6·§9, Bridge의 현재 실행/설정·인증 경계와 T29 command.
- 산출물: 최소 운영 surface로 자체 연결 시작·진행 조회·취소, 계정 목록/이름 변경 및 선택 계정/workspace의 안전한 표시를 제공한다. Remote/headless 지원 범위와 session/운영자 인증·same-origin·request idempotency를 명시한다.
- 완료 조건: 인증되지 않은 조작, 다른 attempt 탈취, cross-origin 재사용, 중복 command, secret query 노출을 거부한다. 사용자가 실제 provider 화면에서 로그인할 수 있는 경로를 fixture 수준에서 확인한다. 수동 DB seed/ready 변경과 모델 Tool을 관리 경로로 사용하지 않는다.
- 인계: T31 계정 회수와 T39 실제 로그인에 연결할 운영 명령. 전체 M8 계정 화면이나 provider cookie/credential import는 제외한다.

### M5-T31

**갱신·재연결·연결 해제의 경합과 unknown rotation 보존**

- 담당: Studio grant lifecycle / Codex refresh wire. 선행: T30.
- 먼저 읽기: 수정안 §6·§7, T28 grant revision/폐기 계약, 기존 selection·credential binding.
- 산출물: account별 in-process single-flight와 durable refresh claim, auth generation/principal/old revision CAS, rotated grant 원자 저장을 연결한다. 운영 중지·재연결·연결 해제와 secret payload 폐기를 명시적 command로 연결한다.
- 완료 조건: concurrent refresh winner 공유, CAS loser, missing/null/empty refresh token의 profile별 의미, logout/disable/reconnect 뒤 late refresh와 principal 변경을 검증한다. 응답 유실/수신 후 commit 전 crash는 refresh_unknown으로 남고 TTL만으로 원 token을 재교환하지 않는다. 실패한 재연결은 기존 grant를 보존하고 회수된 계정을 되살리지 않는다. AccountID/history/Flow hold를 삭제하지 않는다.
- 인계: selection 전에 사용할 grant preparation과 전송 직전의 actual revision binding. Token 교환은 inference reservation을 소비하지 않고 독립 bounded I/O/evidence를 갖는다. 모델 호출의 숨은 재전송은 하지 않는다.

### M5-T32

**Codex catalog·quota 관측과 공통 route admission**

- 담당: Studio catalog/selection / Codex observation adapter. 선행: T31.
- 먼저 읽기: 수정안 §8, T26 profile, 현재 `catalog.go`, `selection*`, Flow reservation port.
- 산출물: provider/auth/endpoint별 model·effort·tier·capability evidence를 source/time/revision과 함께 저장하고 구현된 capability와 교집합으로 admission한다. Quota window/reset/principal scope와 concurrency headroom을 구분한다.
- 완료 조건: unsupported model/effort/tier·오래되거나 잘못된 source scope를 거부하고 snapshot 없는 alias를 immutable model이라고 표시하지 않는다. Shared verified principal/workspace는 canonical quota group을 공유한다. Quota 관측은 Flow의 atomic capacity 예약/hold를 대체하거나 해제하지 않는다. Refresh/config revision과 기존 Run의 고정 route를 혼동하지 않는다.
- 인계: revision이 고정된 route/capability 선택 및 quota projection. 다른 provider endpoint/model 경로는 활성화하지 않는다.

### M5-T33

**공통 usage의 의미와 OAuth 실행 budget 집행**

- 담당: Studio accounting/budget / provider meter. 선행: T40(기존 T32 포함).
- 먼저 읽기: 수정안 §4·§8, `budget*`, `meter.go`, 현재 T19/T23/T24 회귀와 Run budget 정본.
- 산출물: input/output/cache/reasoning의 단위·포함 관계·source와 dimension별 known/unknown을 공통 meter에 보존한다. 구독 quota, 실제 금전 비용, 명시적 API 등가 추정을 구별한다. Profile별 output bound와 hard-cap admission을 연결한다.
- 완료 조건: OAuth에 API USD/token 단가를 실청구액으로 적용하지 않는다. Actual cost 근거가 없는 monetary hard cap은 거부하며 미보고 meter를 0으로 채우지 않는다. Known→unknown→known, 후속 Run/reopen, account/provider 전환에서도 누적 소비·unknown history·checkpoint·receipt가 보존된다. Remote 상한을 보장할 수 없는 cap을 로컬 stream 종료로 충족했다고 추정하지 않는다. Unset max_steps는 count-unbounded다.
- 인계: actual wire admission과 terminal settlement가 사용하는 budget boundary. T24의 관측·판정·persistence 분리와 정상 완료 cap 정확 일치를 유지한다.

### M5-T34

**Codex request encoding과 SSE의 공통 event 변환**

- 담당: Codex protocol codec / Studio 공통 계약. 선행: T33.
- 먼저 읽기: 수정안 §4·§5·§7, T26 profile와 T27 fixture/schema.
- 산출물: common request/Tool 정의·결과를 Codex wire로 encode하고 ordered text/Tool/usage/terminal을 공통 event/result로 decode한다. Common request digest와 실제 body digest를 분리한다. Provider-private material은 scoped reference로 보존한다.
- 완료 조건: 실제 Codex fixture의 fragmented/multiline SSE, arguments 조립, 복수 item, 잘린/malformed frame, duplicate/missing native identity, 실패와 meter 누락을 검증한다. EOF/[DONE]/text delta만으로 completion을 만들지 않는다. 두 번째 provider의 다른 실제 wire shape를 test-only conformance 경로로 같은 common 의미에 매핑해 capability/unknown 차이를 검증한다. 두 번째 provider를 production으로 등록하지 않는다.
- 인계: I/O와 persistence를 포함하지 않는 provider codec 및 bounded parser 계약. Unknown event 허용 범위는 profile 근거를 가지며 무조건 무시하지 않는다.

### M5-T35

**OAuth HTTP dispatch·canonical evidence·Flow 정산**

- 담당: Studio dispatch persistence / Codex bounded transport / Flow command port. 선행: T42(기존 T34/T41 포함).
- 먼저 읽기: 수정안 §5·§7, 기존 durable intent/response/SettleDispatch, Flow call reserve/settle/quarantine.
- 산출물: 준비된 grant의 auth generation/actual credential revision, common/wire digest, exact selection/reservation을 intent에 묶고 현재 권한을 재검사한 뒤 전송한다. Canonical ordered evidence와 terminal을 저장하고 normalized command로 Flow 정산을 요청한다.
- 완료 조건: no-reservation/stale/route·body mismatch는 전송 전에 거부한다. Durable no-dispatch 증거가 있는 abort와 전송 가능성이 있는 unknown을 구별한다. Header/idle/read/event/전체 수집량·cancel/close/join과 저장/정산 crash를 검증한다. Redirect/proxy 상속/transport retry·401 뒤 숨은 refresh 재전송을 금지한다. Duplicate/reopen은 원 HTTP를 다시 실행하지 않는다.
- 인계: common invocation executor와 evidence receipt. Stream activity는 Progress Lease 갱신이나 remote 소비 종료 증거가 아니다.

### M5-T36

**공통 native Tool 요청과 역할별 Agent 결과 loop**

- 담당: Studio Agent loop / Tool broker. 선행: T35.
- 먼저 읽기: 수정안 §4·§7, Crew effective Tool authority/output contract, 기존 Tool intent/result/effect 및 progress loop.
- 산출물: provider 분기 없는 공통 ToolCall 소비와 native ToolResult 역변환을 기존 broker에 연결한다. 초기 실행은 순차이며 partial arguments/불충분한 terminal/effect evidence에서는 Tool을 실행하지 않는다. 역할 최종 제출은 별도 contract로 검증한다.
- 완료 조건: local HTTP Model→읽기 Tool→native 결과→역할 제출을 검증한다. 일반 답변의 Tool 예제 text를 실행하지 않는다. 권한 없는/숨긴 Tool, schema 불일치, 중복/restart, unknown effect, 순서/identity 혼동을 거부한다. 두 번째 provider conformance fixture도 같은 loop 의미를 소비한다. 진전하는 50회 초과 Run과 no-progress 경계를 유지한다.
- 인계: 공통 Tool/Agent 결과 boundary. Provider가 로컬 Tool을 직접 실행하거나 loop에 vendor switch를 누적하지 않는다.

### M5-T37

**실제 encoded context·private continuation·resume 경계**

- 담당: Studio context/continuation / provider encoding contract. 선행: T36.
- 먼저 읽기: 수정안 §4·§7·§8, T25 material, T33 budget, T34 codec와 context 정본.
- 산출물: 최종 wire의 Tool schema/escaping/framing/private material을 포함해 context 및 budget admission을 평가한다. Portable history와 provider-private continuation을 분리하고 principal/model/protocol binding 아래에서만 재사용한다.
- 완료 조건: T25 objective/input/exact-open과 Crew authority/unresolved Tool group을 protected context로 유지한다. Overflow·동일 view 재개, foreign principal/provider/private material, unsupported effort/output bound를 거부한다. Provider 전환은 허용된 portable context로 새 admission하며 unknown effect나 누적 budget을 초기화하지 않는다. Room/Lane ID는 remote session/response와 독립이다.
- 인계: 공통 source-linked context와 exact encoded request identity. 전체 paging/hybrid나 private reasoning의 일반 text/log 노출은 제외한다.

### M5-T38

**Production NodeRun OAuth composition과 기존 상태 보존**

- 담당: Bridge composition / Studio public runtime / Crew route contract. 선행: T37.
- 먼저 읽기: 수정안 §7·§10, T25 Bridge input wiring, 현재 Flow claim lease·stop·normalized result와 account/dispatch migration.
- 산출물: 실제 NodeRun에서 자체 OAuth grant preparation→고정 selection/Flow reserve→wire admission→actual credential pin→dispatch/Tool/context→settlement를 연결한다. 새 production 실행은 Codex OAuth route를 명시하고 API-key/native credential fallback을 닫는다.
- 완료 조건: 임시 DB seed 없이 운영 command로 연결된 두 계정 fixture의 재기동/선택/격리·shared quota와 refresh/selection 경합을 검증한다. Old account/Run/receipt readback 및 원 identity의 reconciliation은 보존한다. 기존 running/pending protocol을 덮어쓰거나 old API-key 요청을 OAuth로 재전송하지 않는다. Stop은 신규 admission을 막고 효과 정산을 drain하며 개별 provider 실패가 Goal/Bridge terminal로 번지지 않는다.
- 인계: 실제 runtime 구성과 as-built 지원표, M8 계정 UI가 소비할 최소 command. 미활성 provider는 unavailable이다.

### M5-T39

**Codex 자체 로그인·실호출 evidence와 M5 마감 인계**

- 담당: Studio/Flow runtime 검증 / 운영자 연결은 사용자 / 마감은 coordinator와 독립 Reviewer. 선행: T38.
- 먼저 읽기: 수정안 §9·§10, 전체 OAuth Task acceptance, `studio-runtime-acceptance.md` 및 기존 검증 한계.
- 산출물: 승인된 Codex OAuth 계정의 사용자 로그인→재시작→직접 HTTP→공통 읽기 Tool loop→정산을 source-linked evidence로 검증한다. 두 계정 등록/격리, auth lifecycle와 실패/재연결 경계를 fixture·live로 구분한다. 실제 live 호출 범위는 연결된 사용자와 검증 목적에 맞게 제한하고 secret/raw identity를 공개 산출물에 복사하지 않는다.
- 완료 조건: 수동 DB seed/ready 변조·native credential/API key·다른 provider fallback 없이 작동한다. Actual wire/common digest, provider terminal·known/unknown meter·Flow receipt를 보존한다. Live login이나 환경이 준비되지 않으면 필요한 사용자 행동과 remaining work를 남기고 마감을 보류한다. 미실행/skip/unknown을 PASS나 fake completion으로 바꾸지 않는다. xAI/Anthropic live 활성화는 요구하지 않는다.
- 인계: account/runtime/provider/meter 정본, migration/as-built 지원표, source/test/report hashes 및 실제 검증/미수행을 갱신한다. Full suite는 필요한 최종 통합 범위에서 한 번 실행하고 fresh exact-tree gate를 보존한다. [승인된 T39 live](m5-t39-live-acceptance.md)와 post-T25 누적 변경의 전체 독립 리뷰는 완료했다. 전체 리뷰의 exact base/head와 판정은 [finding 정본](m5-review-findings.md)에 보존하며 기존 290파일 전체 리뷰와 승인된 live를 반복하지 않는다. 남은 개별 검증은 수정 delta·관련 finding에 한정하고, [M10-T13](M10-PR133-REVIEW-REMEDIATION.md#m10-t13)에서 loop-F03 포함 전체 13건 보완과 연결부·M5 완료 조건을 최종 exact commit/tree로 독립 Pro 통합 리뷰한 뒤 coordinator에 마감을 인계한다. 추가 confirmed finding은 보완 Task 또는 승인된 외주로 해결한다.
- 종료 경계: AR은 T39에서 멈춘다. Coordinator가 실제 live evidence와 독립 Reviewer, 구조 gate, reviewed tree identity, non-force integration 및 target ref confirmation을 확인하고 전체 M5 리뷰 지적사항까지 해결한 뒤 마감한다. 최신 사용자는 이후 등록된 M6 진행도 승인했으므로 추가 마감 재승인을 요구하지 않고 다음 마일스톤을 진행한다. T39 worker가 전체 마일스톤 승인·후속 시작을 대신하지 않는다.

## 제안 단위와 정식 Task 대응

| 수정안 | 정식 Task |
| --- | --- |
| O1 공통 계약·프로필 | T26–T27 |
| O2 자체 OAuth·운영 연결 | T28–T30 |
| O3 갱신·회수 | T31 |
| O4 catalog·usage·budget | T32–T33 |
| O5 adapter·evidence 정산 | T34–T35 |
| O6 공통 Tool·context | T36–T37 |
| O7 production composition·migration | T38 |
| O8 live 검증·독립 마감 | T39 |
