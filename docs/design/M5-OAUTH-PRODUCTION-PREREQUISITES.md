# M5-T38 production prerequisites

이 문서는 2026-09-07 차단 분석과 실행 분해의 historical evidence다. 현재 지원 정본은 [production 계약](../studio-codex-production.md), 로그인 절차는 [operator commands](../operator-account-commands.md)다. 아래 pending/constructor unavailable은 당시 baseline의 상태이지 현재 운영 지시가 아니다. 현재 T39 live PASS와 남은 M10 보완·coordinator 마감은 [M10 설계](M10-PR133-REVIEW-REMEDIATION.md)에 따른다.

당시 상태: 2026-09-07 승인된 T43–T46 실행 계약. 네 행을 원 T38 앞에 pending으로 등록한다.
원 M5-T38/T39는 pending이며 기존 실패 attempt를 성공으로 바꾸지 않는다.
`d821c3468d7b012869682724e547e7354f77b003`의 정본/구현과
`docs/handoff/TASKS.md`를 대조했다. 등록 직전 T43–T46이 미사용임을 재확인했다.
GitHub 대응은 T43 [#129](https://github.com/almightie0214/igor-theora/issues/129),
T44 [#130](https://github.com/almightie0214/igor-theora/issues/130),
T45 [#131](https://github.com/almightie0214/igor-theora/issues/131),
T46 [#132](https://github.com/almightie0214/igor-theora/issues/132)이며 모두 M5 milestone의 pending Task다.

## 당시 확인한 차단과 필요한 분리 (historical evidence)

T38 attempt `568ad298-3567-405b-bb16-5c6acff1d32d`는 선행 차단을 보고했다.
`NewCodexAcquisition`의 무조건 unavailable과 `ComposeInvocationContext`의
`context_evidence_unavailable` park는 당시 baseline의 source 동작이었다. Focused
profile/context tests의 PASS는 이 실패 폐쇄 동작을 검증한 것이며 production
성공 증거가 아니다. AR harness crash로 분류하지 않는다.

새 [identity-source evidence](../studio-codex-identity-source.md)는 공개
discovery/JWKS를 구할 수 있음을 증명한다. 반면 아래 연결 공백은 남아 있다:

| 경계 | base에서 확인한 상태 | 영향 |
| --- | --- | --- |
| acquisition | `codex_acquisition.go`: public constructor unavailable | 운영 command로 자체 grant를 얻을 수 없음 |
| catalog/quota | `codex_observation.go`: decoder, `recordCatalog`: private 저장 seam | 실제 계정 관측 수집 경로가 없음 |
| effort/tier | `CatalogRoute`에는 있으나 `InvocationRequest`/Codex wire까지 고정 연결되지 않음 | 모델/옵션 선택 검증과 actual wire가 일치해야 함 |
| context | `encoded_context.go`: encode 뒤 무조건 park | payload bytes는 token/window evidence가 아님 |
| loop composition | Bridge `agent_dispatch.go`가 legacy `Execute` 호출; `ExecuteNative` dispatch port는 caller가 제공 | 새 OAuth NodeRun 경로 미연결 |

기존 T26–T37는 좁은 선행 seam/fixture의 인계다. 모두 재구현하거나 완료
기록을 지우지 않고, 현재 T38에서 드러난 실제 누락만 보완한다. T38에 모든
관측/정책/codec/Bridge 결정을 몰아넣지 않도록 아래 순서를 제안한다.

```text
T37 → T43 fixed identity source → T44 acquisition/refresh composition
    → T45 observed catalog and exact wire route → T46 encoded capacity admission
    → T38 NodeRun composition and migration → T39 live evidence
```

## M5-T43 — 고정 OIDC discovery/JWKS identity source

담당은 Studio Codex identity adapter, 선행은 T37이다. 구현 후보 `d624299a42db276cd0399c35c3f22f5380185e2c`는
독립 Pro 리뷰와 root의 exact-tree admission 뒤 main에 ff-only 통합됐다. T43 새 AR worker는
[별도 인계](../handoff/M5-T43-RESUME.md)에 따라 실제 요구사항/검증/기존 리뷰 근거를 확인하고
자신의 정상 finish/review/bookkeeping 경로로 완료한다. 사용자 방향인 Thrago의 discovery→JWKS→RS256 방식은
Theora의 고정 destination, 엄격한 claim 검증, Studio activation에 맞춘다.

완료조건:

- 공개 discovery/issuer/JWKS/RS256 evidence를 exact source revision, 관찰 시각,
  digest로 남긴다. Arbitrary HTTPS `jwks_uri`, JWT URL, proxy/redirect를 거부한다.
- Code/refresh token을 쓰기 전에 bounded discovery와 key lookup을 완료한다.
  Fixture key injection은 package-private이며 운영 설정으로 노출하지 않는다.
- Signature/issuer/aud/azp/expiry/subject/workspace 검증, 두 계정 activation,
  wrong state, cancel, restart, refresh 회귀를 보존한다.
- Public-metadata probe와 synthetic signed-token 검증을 login/inference와 분리한다.
- Exact candidate의 독립 Pro 리뷰, fresh structure gate, tree identity를 인계한다.
  Root가 non-force integration/target ref를 확인하기 전에는 완료 admission이 아니다.

과거 invocation protocol revision을 변경하지 않고 별도 identity-source evidence
revision을 추가한다. Client-use 계약 또는 전체 production activation은 이 단위의
완료 주장에 포함하지 않는다.

## M5-T44 — 실제 acquisition/refresh 구성과 client 계약

담당은 Studio OAuth acquisition/refresh 및 Bridge 운영 composition, 선행은 T43이다.
먼저 [acquisition](../studio-codex-acquisition.md), [profile](../studio-codex-profile.md),
T28–T31 및 pinned official Codex login source를 읽는다.

산출물과 완료조건:

- Public client ID, redirect, scopes, token endpoint의 적용 가능한 기술 계약을
  고정한다. 공개 client 값의 존재와 Theora 자체 로그인 성공을 구분한다.
  별도의 Theora-specific client 등록이 실제 요구되는지 근거로 판단하고,
  단지 프로젝트 이름이 다르다는 이유만으로 불필요한 등록 절차를 만들지 않는다.
- 근거가 충족되면 public constructor, 최소 operator surface, shutdown/join과
  refresh preparation을 연결한다. Native auth import/API key/DB seed는 없다.
- Token response의 `token_type`, `expires_in`, ID token, refresh rotation의
  missing/null/empty 의미를 공식 source와 실제 contract로 확정한다. 코드의
  현재 mandatory 필드가 provider에서 보장되는지 확인하며 추정값을 넣지 않는다.
- 두 계정을 실제 운영 command로 만드는 fixture에서 재기동, 격리, shared quota,
  refresh winner 공유, reconnect/disable/logout 경합을 검증한다. Observation만으로
  `ready`를 만들지 않는다. Secret은 query/log/browser persistence에 없다.
- Package-private fixture key 주입만 사용하는 기존 테스트와 별도로 discovery→JWKS→token
  POST의 전체 연결을 deterministic fixture로 검증한다. Durable refresh claim 뒤 metadata
  실패는 실제 token POST 이전이어도 보수적인 unknown/reconnect를 유지한다. 이전 token의
  자동 retry나 claim 제거로 이를 조용히 복구하지 않는다.
- Inference route는 T46/T38 admission 이전에 열지 않는다. 사람이 필요한 단계는
  사용자가 Theora의 일회성 URL에서 provider 로그인/동의를 수행할 때다. 그때
  exact 실행 command와 목적을 전달하며 agent가 credential을 대신 읽지 않는다.

외부 contract가 실제로 불확정이면 source와 미확정 claim을 분리해 인계하고,
constructor의 무조건 unavailable을 근거 없이 지우지 않는다. 사용자 로그인만으로
catalog/context/output/composition 문제가 모두 해결된다고 보고하지 않는다.

## M5-T45 — 계정 catalog/quota 관측과 exact wire 선택

담당은 Studio observation/route/codec, 선행은 T44이다. 새 subsystem writer나
registry를 만들지 않는다. T32/T34의 decoder와 admission seam을 이어 쓴다.

산출물과 완료조건:

- Fixed catalog/quota URLs로 verified grant를 사용해 bounded HTTP 관측을 수집한다.
  Provider/auth/endpoint/principal/source/time/revision을 저장하고 account 변경·refresh
  경합 뒤의 실제 credential binding을 확인한다. Quota read는 Flow hold를 해제하지 않는다.
- Official `ModelInfo`의 model/effort/service tier와 context metadata를 보존한다.
  Missing 값에 reference의 defaults를 복사하지 않는다. Alias를 snapshot으로 표시하지 않는다.
- Crew route부터 selection/admission, common request, final Codex body까지 model,
  effort/tier/required capability와 revision을 고정한다. Unsupported 요구를 생략해
  성공시키지 않는다. Dispatch가 catalog의 model 존재만 검사하는 기존 seam을 보완한다.
- 현재 profile/protocol은 단일 계약이며 version별 실행·호환·자동 변환을 제공하지 않는다.
  과거 pending/running request를 새 protocol로 재전송하거나 원 receipt/hold를 재분류하지 않는다.
- Fixture로 stale/foreign catalog, 두 계정 격리, shared group, exact encoded effort/tier,
  auth generation/config 변경, unsupported native Tool capability를 검증한다.

Live entitlement가 없더라도 실제 wire shape와 실패 경계 fixture는 구현할 수 있다.
계정별 live catalog 성공은 수집한 경우만 별도 보고한다.

## M5-T46 — encoded context와 지원 가능한 output/budget admission

담당은 Studio context/budget 및 Codex encoding 계약, 선행은 T45이다. T25 protected
material과 T33/T37 accounting/private continuation을 보존한다.

산출물과 완료조건:

- 실제 model/endpoint의 context metadata, estimator 또는 provider count contract,
  output reserve를 출처별로 분리한다. Official catalog의 context fields와 effective
  input percentage는 조사할 수 있는 근거이지, missing 값을 채울 default가 아니다.
- Final wire의 schema, escaping, framing, private content 비용까지 포함하는 검증 가능한
  admission을 만든다. Encrypted material을 포함한 비용을 증명할 수 없는 조합은
  거부하거나 근거가 있는 지원 subset으로 제한한다. 단순 `len(body)`를 token으로 바꾸지 않는다.
- 원격 hard output/reasoning cap이나 actual monetary cap이 검증되지 않으면 해당
  조합을 거부한다. Uncapped request를 허용하더라도 context 수용 근거는 별도로 필요하다.
  Stream close를 remote 소비 종료/상한으로 취급하지 않고 unknown meter/hold를 보존한다.
- 공식 source의 local auto-compaction threshold나 Tool-result truncation은 remote
  max-output contract가 아니다. 공개 근거가 advisory뿐이면 그 한계를 명시한다.
  엄격한 기존 admission 요건을 바꿔야 한다면 실제 근거·보장 범위·실패 정산을 담은
  설계 변경을 별도 독립 리뷰에 포함한다. 무조건 park 제거는 완료가 아니다.
- Overflow, unchanged-view resume, foreign principal/private material, output policy 변경,
  protected objective/input/authority/unresolved Tool group, 누적 budget/unknown 보존을 검증한다.
- `ExecuteNative`가 dispatch 전후 exact request를 대조하므로 protected projection과
  continuation이 loop request와 durable request 사이에서 달라지지 않게 계약을 연결한다.
  검증되지 않은 request를 dispatch port에서 몰래 바꾸지 않는다.

실제 provider evidence로 충족할 수 없는 항목은 구체적인 missing contract와 안전한
지원 subset의 가능 여부를 root에 보고한다. 미실행을 PASS로 표시하지 않는다.

## 현재 T44–T46 구현 계약

현재 public API, 운영 command, exact observation/wire와 local estimate 지원 범위는 [production 계약](../studio-codex-production.md), token response source/retention 근거는 [client 계약](../studio-codex-client-contract.md)에 고정한다. T46은 별도 opt-in/ContextPolicy 경로가 아니다. 관측 window 기반 시스템 reserve를 사용하며 시간 한도 미지정을 허용한다. 별도로 명시한 시간 한도는 집행하고 percentage는 관측 metadata로만 남긴다. [보호 private reference](../studio-codex-private-continuation.md)는 정상 지원하지만 decoded contribution은 unknown이다. Envelope estimate는 원격 token/output/currency 보장이 아니며 해당 hard cap은 거부한다. 이 문서 수정은 queue 완료나 live acceptance를 대신하지 않는다.

## T38/T39 재개와 정상 완료 경로

T43–T46 뒤 원 T38의 완료조건은 그대로 적용한다. Bridge는 fresh Flow claim의
material/Crew authority와 OAuth route를 조립하고 Studio의 grant 준비→Flow reserve→
wire/context admission→actual pin→dispatch→native Tool loop→settlement를 연결한다.
Stop fences/drain, provider failure 격리, old Run/receipt readback과 original-identity
reconciliation, 두 계정 fixture를 확인한다. 새 execution에서 legacy API-key fallback은 닫는다.

Root는 idle 경계에서만 새 queue rows를 T38 앞에 넣고 `.md`로 끝나는 design link가
AR에서 실제 parse되는지 확인한다. 현재 worker는 root main/AR worktree/queue를 수정하지 않는다.
원 failed attempt/log/session은 보존한다. 외부 candidate를 받아들이는 과정과 AR의
새 worker attempt 정상 completion은 별개다. `relay.finish` 또는 declaration을 대신
작성하거나 기존 failure를 success로 덮지 않는다.

재시작이 필요하면 root가 실제 AR child runtime의 effective task checkpoint max=32000을
확인한다. npm source의 값이나 다른 runtime의 값만으로 확인했다고 하지 않는다.
제품 OAuth 차단 원인과 checkpoint 설정 문제를 섞지 않는다.

T39의 승인된 live 증거는 이미 PASS이며 반복 로그인·호출을 요구하지 않는다. 현재 순서는 M4→M10→M5 잔여 coordinator 마감→M6–M9다. 완료된 post-T25 전체 리뷰를 반복하지 않고 수정 delta와 finding을 검증하며, M10-T13에서 전체 보완과 연결부를 최종 통합 리뷰한다. Exact-tree fresh gate, reviewed tree identity, non-force integration과 target ref 확인은 유지한다. 실제 마감은 coordinator 소유이며 이 문서로 성공 처리하지 않는다.
