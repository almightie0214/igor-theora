# Provider 계정, 역할별 모델과 rotation

현재 일반 사용자 계정 화면은 [전역 로그인 계정 계약](studio-accounts.md#product-login-and-global-account-selection)을 따른다. 등록 폼·ID 입력·priority/rotation/호출 상한 편집 대신 로그인·다시 로그인·로그아웃을 제공하며, 아래 운영 정책은 시스템과 owner API의 책임이다.

> 상태: 현재 설계. B4에서 직접 model runtime에 연결하고 B5에서 병렬 검증한다. 운영 설정 UI는 B6-UI이며 M2/M3 완료 조건은 유지한다.

2026-09-06 방향 보완: provider 인증은 Studio가 직접 획득·보관·갱신하는 자체 OAuth 계정을 기준으로 한다. OpenAI, xAI, Anthropic과 이후 provider의 OAuth/HTTP 차이는 각각의 adapter가 처리하며 Studio는 Theora 공통 요청·응답·Tool 계약을 소비한다. Native CLI credential 파일·환경 변수 API key를 runtime fallback으로 읽지 않는다. 현재 구현과의 비교 및 M6 선행 보완은 [자체 OAuth 수정안](design/M5-STUDIO-OAUTH-REMEDIATION.md)을 따른다. OAuth 연결·갱신·최소 운영 command는 M6 전에, 전체 설정 화면은 M8에서 제공하는 방향이며 초기 실제 활성 provider는 Codex(OpenAI) 하나로 확정했고 세부 작업은 [M5-T26–T39](design/M5-STUDIO-OAUTH-TASKS.md)다. 다른 provider는 후속 활성화이며 현재 OAuth 구현 완료를 뜻하지 않는다. 아래의 소유권·공유 quota·rotation·effect safety 계약은 유지한다.

하나의 provider에 여러 승인된 계정을 등록하고 실제 모델·capability에 접근 가능한 계정을 선택한다. 정상 호출 사이의 부하 분산과 실패한 요청의 안전한 재시도는 다른 결정이다. Multi-account는 sub-agent 증원이 아니며 B7 이후로 미루지 않는다.

이 문서는 [Agent와 Studio Runtime](agents-and-runtime.md)의 route/manifest와 [Flow 호출 자원 계약](graph-execution.md#호출-route와-자원-예약)을 구체화한다. 화면은 [UI 설계](ui-design.md), 승인된 시각·동작 기준은 [v2 목업](mockups/README.md)을 따른다.

## 1. 소유권과 설정 범위

| 정본 | Owner |
| --- | --- |
| Agent/Role의 capability·권한·Profile과 Project별 역할 모델 선호의 revision | Crew |
| Provider/model catalog, 전역 account registry, credential reference, rotation policy와 route resolution·상태 evidence | Studio |
| Execution budget, retry/replay 결정, 공유 capacity/resource lease와 예약·해제 receipt | Flow |
| 설정 편집·검증 요청·승인 전달과 read projection | Bridge |

역할별 provider/model은 실제 route의 선호·제약이다. Crew가 provider HTTP를 실행하거나 실제 account의 가용성을 authoritative하게 저장하지 않는다. Studio는 Crew의 설정과 Project policy, model 접근 권한, data-transfer policy와 예산 안에서 resolve한다. Flow는 opaque resource identity로 자원을 예약하며 credential이나 provider wire를 알 필요가 없다.

새 execution manager, 계정별 Task scheduler 또는 UI 전용 capacity counter를 만들지 않는다. Project가 달라도 같은 account/quota identity는 Flow의 하나의 전역 capacity 정본을 공유한다.

## 2. Account와 quota identity

Account는 stable opaque ID, provider, 표시 이름, 활성 여부, 인증 상태, model/capability 접근 범위, priority, credential reference/revision을 가진다. 계정별 운영 동시성 상한과 공유 quota group을 명시한다.

Account ID, credential ID와 quota identity는 서로 다르다. 여러 키·alias가 같은 조직/workspace/model 등의 제한을 공유하는 경우 동일한 canonical resource key에 연결한다. Project 이름이나 API key 개수가 늘었다고 독립 quota가 생긴 것으로 해석하지 않는다. 실제 제한 단위는 adapter의 검증된 설정과 provider evidence로 식별한다.

필요한 provider/group/account/model capacity 차원은 Flow가 함께 검사·예약한다. 일부만 획득한 채 나머지를 기다리지 않는다. 실제 원격 제한을 확인할 수 없으면 UI에 `미보고`와 이유를 표시한다. 0, 무제한 또는 추정 잔여량으로 표시하지 않는다.

운영 동시성 상한, RPM/TPM, 원격 지출 한도와 사용자/NodeRun 예산을 구분한다. 관측한 remote quota에는 source, 관측 시각, 제한 scope와 reset/Retry-After를 남긴다. 오래된 관측을 최신 capacity 증명으로 사용하지 않는다.

## 3. 역할별 모델 배정

설정 → 역할별 모델에서 Implementer, 독립 Reviewer, Fixer, 최소 Maestro Conductor의 provider, model, 추론 수준과 속도를 직접 변경한다. 지원되는 조합은 검증 후 저장한다. 역할의 저장 계약에는 고정 계정·허용 계정 목록·계정별 catalog reference가 없다. 매 호출마다 전역 로그인 계정 중 모델·추론·속도·capability와 현재 인증·quota·용량 조건을 만족하는 후보를 Studio가 선택하고 전역 로테이션 정책을 적용한다. 프로젝트별 계정 연결도 없다.

잘못된 model ID, capability 불충족, 접근 권한 없음과 비활성 계정을 검증 가능한 오류로 표시한다. 확인되지 않은 모델을 지원한다고 표시하지 않는다. Mock의 모델 이름은 예시이며 runtime catalog를 대신하지 않는다.

설정 저장은 새 revision을 만든다. 역할/model 정책 변경은 기본적으로 이후 새 NodeRun admission부터 적용하고 이미 실행 중인 Run의 snapshot을 덮어쓰지 않는다. 현재 Run의 model을 바꿔야 하면 Flow의 명시적 repair/resume와 새 admission을 거친다. 전역 적격 account 선택은 매 호출마다 가능하며 그 사실을 invocation evidence에 남긴다.

계정 disable, credential 폐기나 권한 회수는 과거 snapshot이 허용했다는 이유로 무시하지 않는다. 새 dispatch 때 현재의 가용성·회수 상태를 다시 확인한다. 진행 중 호출의 identity와 사용량을 rewrite하지 않고 별도 cancel/reconciliation으로 처리한다.

## 4. Provider별 선택 정책

### 연속성 우선

초기 기본 정책이다. 같은 Agent Run/Lane의 직전 계정이 여전히 허용되고 가용하면 유지한다. 불가하면 전역 적격 계정의 다른 후보를 선택한다. 계정 선호는 예약 보장이 아니며 매 호출마다 capacity를 확보한다.

### 순차 분산

새 Model Invocation마다 가용 후보를 순차 선택한다. 진행 중인 호출의 계정은 바꾸지 않는다. Studio가 versioned selection receipt/cursor를 보존하고 Flow reservation과 연결한다. 중복 요청으로 cursor를 여러 번 전진시키지 않으며 예약 경쟁에서 진 경우 현재 가용성을 다시 조회한다. 원격 호출을 해야만 다음 후보를 찾는 retry loop를 만들지 않는다.

계정 선택 state와 capacity 정본은 다르다. 두 owner의 기록이 crash로 갈리면 reservation/selection identity로 재대조하며 같은 예약을 두 dispatch에 사용하지 않는다. 상세 B4 fixture에서 reserve 전후 crash를 검증한다.

### 여유 우선

Flow의 신뢰 가능한 현재 예약/용량에서 점유율이 낮은 계정을 우선한다. 동률은 priority와 stable identity로 결정한다. 미보고 provider quota를 알고 있는 것처럼 점수화하지 않는다. Snapshot 이후 경쟁으로 자리가 사라지면 새 예약 없이 호출하지 않는다.

계정 rotation은 역할 모델·추론·속도·권한을 바꾸지 않는다. 적격 전역 계정이 없으면 계정별 이유를 보존하고 해당 Task를 취소한다. 다른 provider/model로의 fallback은 별도의 명시적 정책 없이는 수행하지 않는다.

## 5. 호출 admission과 정산

```text
Crew/Project/NodeRun policy와 model capability 검증
→ Studio가 provider/model/account 후보 resolve
→ Flow가 실제 resource key의 capacity를 atomic reserve
→ origin/Run/invocation/dispatch/route/epoch/token binding 확인
→ Studio가 durable dispatch intent 기록 후 HTTP 전송
→ Studio가 응답·종료·usage/effect evidence 기록
→ Flow가 해당 예약과 결과를 정산
→ 허용된 다음 호출에서 계정 선택
```

동일 command 재전송은 같은 receipt를 반환한다. 같은 reservation으로 두 번째 dispatch를 시작하지 않는다. Flow의 NodeRun execution slot과 개별 원격 호출 slot, workspace/effect lease는 서로 다른 수명을 가진다.

원격 호출이 종료되고 로컬 Tool 실행을 기다리는 동안 provider slot은 반환한다. Timeout, stream 단절, lease 만료, NodeRun suspend만으로 원격 종료를 추정하지 않는다. 미확인 호출의 예약은 quarantine하고 trusted effect reconciliation 전에는 같은 작업의 replacement를 보내지 않는다.

다른 account/principal로 전환할 때 그 principal에 종속된 native continuation/cache lineage를 재사용하지 않는다. Room/Lane 원본과 fixed input에서 portable context를 구성하고 새 context admission을 거친다. 미정산 ToolCall과 effect identity를 보존하며 계정 교체나 context 재구성을 이유로 이미 수행한 Tool을 다시 실행하지 않는다.

## 6. 실패와 전환

| 관측된 사실 | 처리 |
| --- | --- |
| 정상 호출 종료와 다음 요청 | 선택 policy로 다음 호출 계정 결정 |
| 429와 실행되지 않았다는 trusted evidence | 확인된 제한 scope에 cooldown 적용. 공유 group 전체를 재검사하고 허용된 독립 자원만 새 예약 |
| 원격 quota/지출 한도 소진 | 해당 제한 scope를 제외. 다른 계정도 동일 사용자/Project/NodeRun 총예산 안에서만 사용 |
| 사용자/Project/NodeRun 예산 소진 | 계정 교체로 우회하지 않음. 새 승인 또는 park |
| 인증 실패 | 해당 account/credential을 인증 필요로 표시. 잘못된 키를 무한 순환하지 않음 |
| 잘못된 요청·미지원 model/capability | 계정 교체로 해결할 문제로 분류하지 않음. 입력·route 교정 또는 park |
| Provider 전체 장애 | 개별 계정 장애와 구분. 같은 provider의 모든 키를 반복 호출하지 않음 |
| Timeout·stream 단절·응답 유실 | 원격 종료를 추정하지 않음. 예약 보존/quarantine과 reconciliation 우선 |
| 가용 account/resource 없음 | 현재 후보의 즉시 대체 예약만 시도한 뒤 Task 취소. 계정별 원인과 보존 범위를 표시하고 명시적 Task 실행 요청만 재개 |

HTTP status 하나로 replay safety를 증명하지 않는다. Dispatch 상태, normalized error와 trusted adapter evidence를 함께 사용한다. 원격 거절 범위가 불확실하면 같은 group의 다른 키를 독립 자원이라고 낙관하지 않는다.

실패한 작업의 재시도 여부·backoff·회전 예산은 Flow의 명시적 정책이다. Studio는 허용된 다음 호출의 후보를 선택할 뿐 NodeRun 실패를 숨기는 자체 재시도 lifecycle을 만들지 않는다. 모든 계정이 불가해도 작은 숨은 step cap, 무제한 반복 또는 예산 자동 충전으로 처리하지 않는다.

Rotation은 승인된 자원의 선택이지 provider 이용 조건, 계정 정지, 공유 quota 또는 비용 승인을 우회하는 기능이 아니다.

## 7. Credential와 실행 이력

실제품 credential은 서버 측 보안 저장소 또는 OS credential facility에 보관한다. 비밀 입력은 write-only로 교체하고 조회 응답·prompt·Skill·Room Journal·일반 log·browser storage에는 노출하지 않는다. 설정과 manifest에는 opaque reference/revision만 남긴다.

Admission snapshot에는 role의 모델·추론·속도·capability 요구를 기록한다. Invocation evidence에는 실제 account/model/resource key, reservation ID, 선택·전환 이유, error class, cooldown 관측과 continuation 처리 결과를 append한다. 이미 진행 중인 호출의 binding을 설정 화면에서 교체하지 않는다.

미정산 호출이 있는 계정을 hard delete하거나 quota group을 즉시 옮기지 않는다. 먼저 새 호출 후보에서 제외하고 필요한 history/effect evidence를 보존한다. 현재 예약 이하로 capacity를 낮춰도 기존 호출이 사라졌다고 간주하지 않으며 추가 admission만 제한한다.

UI의 `계정 사용 중지`와 이미 진행 중 호출의 `취소`를 분리한다. Mock의 상태 초기화·응답 유실 해소 버튼은 실제 원격 종료 증거가 아니며 운영 제품의 관리자 성공 처리 기능으로 포팅하지 않는다.

## 8. 적용 시점과 acceptance

B3는 Crew의 역할·capability·설정 snapshot을 제공한다. B4는 전역 계정 registry, credential 참조, 선택 policy와 최초 HTTP 호출부터의 reserve/dispatch/settle을 구현한다. B5는 복수 Run과 공유 자원의 실제 경쟁·failover를 검증한다. B6-UI가 역할별 모델, 전역 계정과 provider별 rotation 설정을 노출한다. C3의 Room Request도 같은 자원 pool을 사용한다.

최소 acceptance:

1. 마지막 account/group slot의 동시 경쟁에서 하나만 예약하고 alias/다른 Project가 한도를 우회하지 않는다.
2. 사용 중인 A로 failover하려는 Run은 새 예약 없이 호출하지 않으며 A의 정산 뒤에만 진행한다.
3. 동일 reserve/release/selection receipt, stale token과 route mismatch가 추가 dispatch나 잘못된 해제를 만들지 않는다.
4. 429 cooldown이 관측된 scope에 적용되고 동일 group의 다른 키가 가용한 것으로 잘못 분류되지 않는다.
5. 응답 유실은 다른 계정에서 blind replay되지 않고 restart 뒤에도 미정산 예약이 보존된다.
6. 원격 종료 후 로컬 Tool 실행 중에는 provider slot이 반환된다.
7. 계정 전환 때 다른 principal의 continuation을 재사용하지 않고 Tool effect를 중복 실행하지 않는다.
8. Role/model 변경과 disable/credential revision 변경의 기존 Run·새 dispatch 적용 경계를 검증한다.
9. 적격 전역 계정이 없으면 Task를 취소하고 provider/model을 암묵적으로 변경하거나 계정 변화만으로 자동 재개하지 않는다.
10. 모든 계정 unavailable, 인증 실패, provider-wide failure, budget exhaustion을 각각의 이유로 표시한다.
11. 전역 registry/Flow lease/Studio selection을 reopen하고 dispatch 전후 crash를 identity 기반으로 정산한다.
12. UI에서 secret이 read-back되거나 local storage/log에 남지 않으며 mock 예시와 운영 evidence를 구분한다.

## 9. 목업과 실제 구현의 경계

승인된 v2는 외부 라이브러리·backend가 없는 시각/상호작용 reference다. 계정 등록·수정·사용 중지, 공유 group 동시성, 세 선택 policy와 정상 종료/429/인증 실패/응답 유실을 로컬로 시뮬레이션한다.

실제 API key 저장, provider 호출, quota 동기화, token refresh, 원격 종료 확인과 Git publish를 구현한 것이 아니다. 모델 ID·계정·상태·호출 수는 예시다. 실제 adapter의 protocol과 지원 모델은 구현 시 provider의 공식 문서·catalog·응답 evidence로 확인한다. 목업의 통과 결과를 production effect safety 검증으로 사용하지 않는다.

## 호출별 binding과 Task 취소 후 명시적 재개

통합 계약은 [전역 계정·실행 진단 설계](design/global-accounts-and-runtime-diagnostics.md)다.
Crew에는 계정 선택 제약과 관측 모델 설정을 보존하며 과거 rotation reference를 저장하지 않는다.
Studio는 새 호출 선택 transaction에서 현재 전역 정책과 출처를 읽고 cursor를 소비한다.
이미 확정한 동일 호출의 재전송은 저장된 선택 receipt를 반환한다. Run admission에는
로테이션 정책을 고정하지 않으며 바뀐 principal의 private continuation을 재사용하지 않는다.

정상 호출에는 quota 주기 조회나 15분 캐시 만료 검사를 두지 않는다. 현재 Run의 실제
429·quota 오류가 발생하면 그 응답에 대해 provider 사용량을 조회한다. 잔여량이 있으면
기존 재시도·정산 정책을 따르고, 소진이 확인되면 방금 조회한 계정의 결과를 재사용하면서
나머지 연결된 활성 계정의 사용량도 모두 갱신한 뒤 후보를 다시 평가한다. 과거에
소진된 계정도 갱신 대상이며 이벤트성 reset으로 잔여량이 확인되면 예정 reset 전에도
즉시 후보로 복귀한다. 정상 진행 중에는 이 조회를 반복하지 않는다.

조회 결과와 원 응답의 연결은 기존 관측 저장소에 보존하므로 같은 응답을 다시 읽거나
재시작해도 정상 조회를 반복하지 않는다. 현재 확인된 소진은 공유 group에 적용하며,
소진된 모든 window의 provider reset 시각이 지나면 다음 선택에서 사용을 다시 시도한다.
reset 시각이 없으면 임의 주기를 만들지 않고 `quota_reset_required`로 구분한다.
조회 실패는 `quota_observation_required`이며 소진으로 바꾸지 않는다. 전체 갱신 중
한 계정의 조회 실패는 계정별 진단에 남기고 다른 계정의 갱신은 계속한다.
과거 오류 자체는 영구 breaker가 아니며 미실행·사용량 0·Task 재개 권한도 만들지 않는다.
현재 계정을 확보하지 못하면 Flow는 기존 `cancelled` 결과와 Task hold를
원자적으로 기록한다. catalog·인증·quota·capacity·정산 변화는 hold를 풀지 않으며 사용자의
명시적 Task 실행 요청이 현재 claim·Crew·budget·계정 조건을 다시 검사한다.

### 체크포인트 이후 모델 시도의 재개

[공통 실행 재개](execution-resume.md#체크포인트-이후-미완결-모델-시도의-재개)의 `abandoned`는 로컬 호출 점유의 반환이며 provider 종료 확인이 아니다. HTTP 오류 단계와 무관하게 다음 durable progress checkpoint를 만들지 못한 작업 모델 시도의 intent·response·미확인 사용량을 보존하고, 새로운 요청은 새 invocation/dispatch와 현재 계정·claim admission으로 실행한다. 이미 완료된 Tool receipt는 재사용하며 실제 Tool/process/Git 효과가 미확인인 경우의 보류는 유지한다.
