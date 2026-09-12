# Agent 증원과 업무 위임

> 상태: B7 이후 확장을 위한 staffing/delegation 설계

Sub-agent는 회사가 승인한 위임 업무를 수행하는 Crew Agent다. 소속·권한·예산과 실행 수명은 공통 Project/Goal의 운영 경계에 두고, 특정 업무의 지휘·기본 보고선은 선임에게 둔다. 선임/후임은 해당 업무의 관계이며 Agent의 영구 계급이 아니다.

이 문서의 “회사”는 Bridge의 승인 경로, Flow의 업무·예산 정본, Crew의 Agent·권한과 Studio의 실행을 함께 가리킨다. 모든 lifecycle을 소유하는 새 root Agent나 manager를 추가하지 않는다.

## 0. 적용 시점과 독립 Reviewer

이 문서는 **B7 self-hosting cutover 이후** 별도로 구현할 확장의 계약이다. 증원 승인, Coordinator의 증원 판단, 재위임, staffing budget revision, 보고선과 위임 결과 조합은 B3–B7의 구현·완료 조건이 아니다. 기존 C1–C8과의 상대 순서는 후속 계획에서 정하며 이 문서만으로 현재 Task queue를 바꾸지 않는다.

Bootstrap의 Implementer, 독립 Reviewer, Fixer와 최소 conflict Conductor는 Flow template이 배정하는 정식 Node/NodeRun이다. Reviewer는 Implementer의 후임이 아니며 검토를 시작하기 위해 Staffing Request를 만들지 않는다. 독립 Review와 실제 병렬 Task 실행은 sub-agent 기능 없이 B5/B6부터 제공한다.

B4의 공통 실행·usage·checkpoint, B5의 병렬 실행과 atomic expansion, B6의 review/gate/publish 경계를 후속 구현에서 재사용한다. 이를 이유로 bootstrap에 staffing 전용 table, 빈 API, depth 필드나 위임 acceptance를 미리 추가하지 않는다. 아래 규칙은 증원 기능을 도입할 때 함께 구현·검증할 계약이며, 현재 기능이 구현되었다는 뜻이 아니다.

## 1. 소유권과 실행 단위

| 책임 | owner |
| --- | --- |
| 증원 필요성 검토와 Project policy 범위의 승인 결정 전달 | Bridge |
| 증원 요청/승인 receipt, 위임 관계, 업무 Graph와 budget revision/배분 | Flow |
| Agent/Role/Profile, 위임 가능 역할과 최대 Tool Authority | Crew |
| 비용·자원 견적, Run·Lane·문맥·Tool/workspace 실행과 usage evidence | Studio |
| 정상 정책으로 전진할 수 없는 incident의 복구 지휘 | Maestro |

승인된 후임 업무는 Flow의 별도 Node/NodeRun으로 실행하고, Studio는 기존 Agent Run loop를 사용한다. 후임의 execution origin은 자기 NodeRun이며 선임 Agent Run의 자식 실행으로 합성하지 않는다. 모든 Agent는 Crew에 등록된 역할과 권한으로 실행한다. 요청이 Agent 정체성·Role Skill 또는 Tool 권한을 새로 만들지 않는다.

Flow의 위임 관계 record는 root work, 요청한 work, 수행할 work, depth, 기본 보고 대상과 승인·예산 reference를 묶는다. 실제 실행 상태는 Node/NodeRun이 정본이며 위임 record에 별도 중복 실행 lifecycle을 만들지 않는다. 보고선은 dependency Edge와 구분한다.

이 문서의 work reference는 기존 Node와 그 continuation의 업무 lineage를 가리킨다. 최초 Node reference와 승인된 위임 identity를 계승하며 별도의 Work lifecycle owner를 추가하지 않는다. 하나의 업무가 여러 NodeRun/continuation으로 이어져도 같은 위임 depth를 유지한다.

후속 증원 milestone의 첫 적용 대상은 이미 publish된 같은 Project/Goal/Task의 업무다. Room 대화만 있는 경로에서 durable 증원이 필요하면 먼저 명시적인 Flow 업무로 publish한다. 모든 Chat turn이나 ToolCall을 Node로 바꾸지는 않는다. 일반 Room Request Agent Run 계약도 유지한다.

## 2. 증원 요청과 승인

선임은 후임을 직접 spawn하지 않고 증원 요청을 제출한다. 후임의 재위임도 같은 회사 승인 경로를 거친다.

```text
Agent가 증원 요청
→ Flow가 요청 identity와 원본 payload를 보존
→ Bridge가 필요성·업무 분리 가능성 검토
→ Crew/Studio의 역할 가용성·비용·실행 자원 견적
→ Bridge가 승인 / 범위 조정 / 거절 / 사용자 판단 선택
→ Flow가 승인 조건·budget·Graph를 검증하고 같은 transaction으로 반영
→ Crew resolve → Flow claim → Studio 실행
```

요청에는 최소한 다음을 포함한다.

- Project/Goal/Task, 현재 work/NodeRun, root work와 선행 위임 reference.
- Project-scoped request ID, canonical payload digest와 정책/Graph revision.
- 증원 이유, 나눌 업무, 필요한 역할·capability와 기대 output contract.
- 전달할 snapshot·source reference, 읽기/쓰기 scope와 기본 보고 대상.
- 요청 인원 또는 역할 구성안, 선임에게 남는 작업과 예상 조정·검토·통합 비용.
- 현재 budget revision과 이미 사용한 비용·미정산 예약에 대한 reference.

동일 request ID와 digest의 재전송은 기존 receipt를 반환한다. 다른 payload는 conflict다. Agent가 depth, approval 또는 budget reference를 문자열로 주장했다는 이유로 신뢰하지 않는다. Flow는 호출자의 실제 work/Run binding과 승인 provenance를 검증한다.

Bridge는 승인된 Project decision policy 안에서 자동 판단할 수 있다. 판단에 모델이 필요하면 Crew의 Coordinator 역할을 Studio에서 실행하고, 그 structured recommendation을 검증한 Bridge command로 전달한다. 모델 응답 자체를 예산·권한 승인으로 취급하거나 Bridge 전용 model/Tool loop를 만들지 않는다. 검토·견적에 필요한 실행은 사전에 허용된 운영 budget 안에서 Flow가 admit한다.

허용된 승인 범위를 넘으면 사용자 판단을 요청한다. 거절은 선임 업무의 자동 실패가 아니다. 선임은 기존 승인 범위에서 계속하거나 대기할 수 있으며 승인 전 후임 실행을 시작하지 않는다. 승인 대기를 숨은 매-step 승인 절차로 만들지 않는다.

## 3. Depth와 인원

위임 lineage의 최초 선임 업무는 **depth 1**이다. 최대 depth는 **3**이며 최초 선임을 포함해 세 단계다.

```text
depth 1: 선임 A
├─ depth 2: 후임 B
│  ├─ depth 3: 후임 D
│  └─ depth 3: 후임 E
└─ depth 2: 후임 C
   └─ depth 3: 후임 F
```

- Depth 1과 2의 Agent는 증원을 요청할 수 있다. Depth 3은 수행·보고할 수 있지만 depth 4 업무를 배정받게 할 수 없다.
- Flow가 승인된 root/선행 위임 lineage에서 depth를 계산한다. 요청자 제공 depth를 정본으로 쓰지 않는다.
- Role, Agent 또는 NodeRun 교체, retry/resume와 continuation 분할로 depth를 초기화하지 않는다.
- 선임 교체, 보고 대상 변경, 회사 직접 보고도 기존 위임 lineage/depth를 바꾸지 않는다.
- Depth를 줄이려고 같은 업무를 새 root나 다른 이름의 위임으로 재포장하지 않는다. 별도 root 업무는 명시적인 새 업무 승인 경계를 필요로 한다.
- Cycle, 잘못된 source/root와 depth 4 요청은 후임 Node, 배분·예약 또는 실행을 만들기 전에 거부한다.

**Depth별 또는 선임별 고정 인원 상한은 두지 않는다.** 회사가 역할별 비용, 남은 작업과 승인 가능한 전체 예산을 보고 실제 배정 인원을 결정한다. 같은 선임에 여러 후임을 붙일 수 있고 각 후임도 depth 범위 안에서 추가 증원을 요청할 수 있다.

승인 인원과 즉시 실행 가능한 동시성은 구분한다. Provider/account capacity와 실제 resource lease가 부족하면 승인된 업무는 대기한다. 예산이 늘어났다고 자원·권한 제한을 무시하지 않는다. 임의의 숨은 max-children 숫자로 승인된 폭을 다시 줄이지 않는다.

Depth 3은 이 저장소에서 사용자가 선택한 명시적 delegation policy다. Run Manifest에 resolved depth와 policy revision을 남기며 Agent Step의 count-unbounded 의미와 혼동하지 않는다.

## 4. 증원 시 예산 재산정

단독 수행을 기준으로 승인한 예산을 고정한 채 후임 비용까지 맞추게 하지 않는다. 회사는 증원을 승인할 때 전체 남은 비용을 다시 산정하고 필요한 증액과 역할별 배분을 함께 승인한다.

```text
새 총예산의 산정 근거
= 이미 사용한 비용
+ 실행 중 호출·effect의 미정산 예약
+ 남은 선임 작업
+ 후임 업무
+ 맥락 전달·결과 검토·통합
+ 필요한 여유분
```

겹치는 업무와 이미 확정된 예약을 중복 합산하지 않는다. Token, 비용, 시간과 concurrency는 각각의 의미를 유지한다. 견적은 예상치이며 완료를 보증하지 않는다.

- Flow는 Goal/Task의 승인된 총예산과 Node별 배분/예약의 정본을 관리한다. Studio는 실제 usage를 계량·집행하고 source-linked evidence를 반환한다.
- 승인된 새 budget revision은 이전 revision과 승인 주체·이유·scope를 참조한다. 기존 소비와 미정산 비용은 유지한다.
- 실행 설정이 바뀌면 안전한 checkpoint와 새 admission에서 적용한다. 과거 Run Manifest를 rewrite하거나 이전 Run 비용을 새 Run에서 없애지 않는다.
- 동시에 여러 증원 요청이 같은 예산 여유를 소비하지 않도록 expected budget revision과 기존 배분/예약을 transaction 안에서 재검증한다. 승인이 오래됐거나 한도를 만족하지 못하면 재견적/재승인 또는 대기로 반환한다.
- 승인 receipt는 실제 work와 배정 조건에 묶인다. 같은 승인으로 무관한 후임을 추가하거나 재위임 예산을 자동 생성하지 않는다.
- 추가 증원과 재위임 때에도 현재 전체 비용을 반영해 다시 판단한다. 승인 후 추가 실행은 새 한도 안에서 집행하며 무제한 증액을 기본으로 하지 않는다.
- 미사용 예약은 실행/effect 정산 뒤에만 해제한다. Unknown effect가 남은 비용·자원을 낙관적으로 회수하지 않는다.

이 경계는 승인 없는 증액을 막으면서 승인된 증원을 지원한다. 선임이나 후임의 Agent Step에 작은 숨은 기본 cap을 두지 않는다.

## 5. Graph와 결과 대기

증원은 실제 업무의 분해이므로 기존 개발 template의 versioned expansion을 확장한다. 회사 승인, budget revision, work/위임 관계, 새 Graph revision/completion과 event/receipt를 Flow의 같은 transaction에서 반영한다. 견적·모델·Tool 실행은 transaction 밖에서 수행하고, 반영 시 요청 digest와 current Graph/budget revision·scope를 다시 검증한다.

이미 실행 중인 선임 Node의 fixed input에 아직 존재하지 않는 후임 Artifact를 끼워 넣지 않는다. 필요한 경우 선임의 안전한 checkpoint를 NodeRun output으로 정산하고, 남은 작업과 결과 수락을 새 continuation Node로 나눈다. 같은 Agent Lane과 작업 lineage는 유지할 수 있다.

```text
선임 L0: 현재 작업 checkpoint
├─ 선임 L1: 남은 독립 작업
├─ 후임 J1: 승인된 위임 업무
└─ 후임 J2: 승인된 위임 업무

L1 + J1 + J2
→ 선임 L2: 필요한 결과 수락·조합
→ Prepare / Gate / Review / Publish
```

필요한 입력에는 명시적 AND/Artifact dependency를 사용한다. 위 그림은 source/checkpoint/approval에 맞춰 생성하는 업무 예시이며 모든 요청에 빈 L1이나 불필요한 Node를 강제하지 않는다. 회사의 승인 검토에 실제 Agent 업무가 필요할 때에는 별도의 Decision Node로 실행할 수 있다.

보고를 위해 실행 중인 선임과 후임 사이에 양방향 dependency나 Graph cycle을 만들지 않는다. 진행 보고와 메시지는 Studio journal/projection으로 전달한다. 선임이 승인 판단이나 결과를 기다릴 때에는 필요하면 안전한 checkpoint로 suspend하고 effect 정산 뒤 execution/provider slot을 반환한다. 모든 slot을 대기 중인 선임이 차지하여 Coordinator나 후임이 시작하지 못하는 deadlock을 만들지 않는다. Flow의 업무 claim과 Studio의 실제 호출 capacity를 구분한다. 실제 호출 route의 예약·failover·해제는 기존 [호출 자원 계약](graph-execution.md#호출-route와-자원-예약)을 그대로 따른다.

재위임은 같은 원칙으로 해당 work의 continuation과 결과 수락 경로를 확장한다. 다른 sibling의 유효한 실행 revision·결과는 보존한다. 필수 output, 실패 시 허용할 대안과 최종 completion leaf를 승인/expansion에 명시하며, 필요하지 않게 된 업무의 생략·취소도 Flow의 명시적인 command와 effect 정산을 따른다.

## 6. 문맥, 권한과 workspace

선임은 회사가 승인한 범위 안에서 후임에게 지시한다. 업무 목적·scope·역할·예산을 바꾸는 지시는 새 승인 경로를 거친다. 회사는 요청별로 조사/분석, 검토 또는 코드 수정에 적합한 역할과 권한을 선택할 수 있다.

후임의 Effective Tool Set은 자기 Crew authority, Project policy, 승인된 업무 scope, Room visibility와 활성 capability의 교집합이다. 선임과 다른 전문 Tool을 사용할 수 있어도 선임 자신의 권한이 확대되지는 않는다. Reviewer가 write 작업을 우회 위임해 독립성·read-only 계약을 깨뜨리는 것도 허용하지 않는다.

기본 work packet은 다음을 포함한다.

- 구체적인 목표·output contract·수정 가능한 범위와 이미 확정된 결정.
- 정확한 source snapshot, 필요한 파일·Artifact reference와 근거.
- 기본 보고 대상, 직접 보고 경로와 승인/budget reference.

전체 선임 대화나 다른 후임의 private Lane을 자동 복제하지 않는다. Studio는 별도 Agent Lane/Context View를 구성하고 해당 역할의 계약·Skill·visibility와 context admission을 적용한다. 추가 문맥은 필요한 source reference로 요청한다.

코드 수정 업무는 자기 worktree에서 수행한다. 미commit 변경을 포함한 전달용 snapshot을 immutable하게 고정하고 Flow가 수락한 producer output에 연결한다. 실행 중인 선임/동료 worktree를 공동 수정하지 않는다. B4의 실행 프로필·credential·descendant process 제한도 각 Run에 적용한다.

후임 결과는 Flow가 자기 NodeRun output으로 수락한 immutable Artifact다. 선임의 결과 수락/조합 단계는 기준 snapshot, 현재 선임 결과와 후임 결과를 확인해 별도 후보를 만든다. 코드 조합은 Studio internal executor의 명시된 workspace 범위에서 수행하며 충돌을 파일 덮어쓰기로 해결하지 않는다. 이 결과 조합은 main의 publish 권한을 부여하지 않는다.

후임마다 전체 독립 review/publish pipeline을 복제하지 않는다. 필요한 국소 확인과 선임의 결과 수락 뒤 최종 Task candidate가 기존 structural gate·독립 Reviewer·non-force publish를 거친다. 구현에 참여한 위임 lineage의 자체 검토를 최종 독립 Reviewer pass로 재사용하지 않는다.

## 7. 기본 보고와 회사 직접 보고

기본 업무 진행·결과는 지정된 선임에게 보고한다. 후임은 예산·권한 변경 필요, 선임의 장기 응답 불가, 지시와 승인 scope의 충돌 또는 업무 간 조정이 필요할 때 회사에 직접 보고할 수 있다. 선임의 허가가 직접 보고의 선행 조건은 아니다.

직접 보고는 Bridge의 승인/조정 경로로 전달한다. 보고 주체, work/NodeRun과 원본 event/result reference를 보존하고 같은 사실을 선임·회사 projection에서 볼 수 있게 한다. 보고할 때마다 서로 다른 완료 상태나 산출물 원본을 만들지 않는다. Visibility에 따라 보여 주는 범위는 제한할 수 있다.

회사의 승인 없는 증액·권한 확대가 직접 보고만으로 발생하지 않는다. 선임 교체와 보고 대상 변경도 Flow의 command/receipt로 남기며, 기존 결과와 depth lineage를 보존한다. 정상 증원·조정은 Bridge 경로이고 정책 소진·복구 불능은 Maestro incident 경로다.

## 8. 독립 실행 수명과 완료

선임 Run의 실패·중단·교체만으로 이미 승인된 후임을 자동 취소하지 않는다. Flow는 후임 업무의 scope, input과 budget이 계속 유효한지 확인하고 독립적으로 진행·대기·재배정할 수 있다. 선임이 없어도 결과는 회사의 정본과 연결된 journal에 남는다.

Task/Goal의 취소·권한 회수 또는 실제 input 무효화는 관련 업무에 적용한다. Flow가 대상과 이유를 결정하고 Studio가 각 Run의 Tool/effect·OS descendant를 정리한다. 업무 보고 관계를 OS process 부모/자식 관계와 동일하게 취급하지 않는다.

후임의 완료 보고는 Task 완료나 integration 승인이 아니다. 최종 candidate를 고정하기 전에 필수 위임 결과의 수락·조합과 effect 정산을 확인하고, 남은 증원 요청을 반영·거절·철회 중 하나로 정산한다. 이후 새 위임을 승인하려면 검토 candidate와 completion 경계를 명시적으로 재구성한다. Publish dispatch가 미정산이거나 Task가 terminal이면 늦은 승인으로 실행을 끼워 넣지 않는다.

Restart 때 request/approval/budget/위임·Graph receipt를 복구하고 각 NodeRun의 epoch/token과 effect safety를 검증한다. 이미 수락한 결과는 재사용하고 미확인 실행을 blind replay하지 않는다. 선임의 새 Run에 과거 Run의 late result를 덮어쓰지 않고 원본 result reference를 명시적으로 연결한다.

## 9. B7 이후 구현과 검증

별도 증원 milestone에서 다음 단위를 기존 owner에 연결한다. 번호는 해당 확장 안의 구현 순서이며 기존 B/C milestone의 번호나 완료 조건을 바꾸지 않는다.

| 단위 | 범위 |
| --- | --- |
| 1. 역할과 실행 준비 | Crew의 위임 가능한 역할·권한 정책과 Coordinator 계약, Studio의 정확한 work packet·비용 견적·usage evidence |
| 2. 승인과 배정 | Bridge 증원 승인·직접 보고 경로, Flow의 request/approval·budget revision·depth·위임 관계와 atomic 업무 expansion |
| 3. 결과와 복구 | 독립 NodeRun/Lane/workspace, 선임 중단 뒤 후임 진행, checkpoint/continuation과 AND 결과 수락, 미완료 위임·늦은 승인에 대한 publish 차단 |
| 4. 실제 실행 검증 | 승인된 증원·예산 재산정·depth 3 이내 재위임·결과 조합 및 최종 독립 review/gate/publish의 end-to-end evidence |
| 5. UI 연결 | Design Room이 제공되면 증원·직접 보고 UI/projection을 연결하며 별도 model/Tool loop를 만들지 않음 |

B7은 실제 병렬 Task, 독립 Review/Fix, 개별 통합과 다음 자기 Task 시작으로 검증한다. 위 증원 evidence를 B7 완료에 요구하지 않는다. 최소 command/projection부터 구현할 수 있으므로 전체 Design Room UI가 이 확장의 선행 조건인 것도 아니다.

후속 milestone의 최소 fixture:

1. 최초 선임 depth 1, 여러 depth 2 후임과 depth 3 재위임을 승인·실행하고 depth 4를 부수효과 없이 거부한다.
2. 보고 대상 변경·선임 교체·retry/resume·회사 직접 보고로 depth가 낮아지지 않는다.
3. Depth별 고정 인원 제한 없이 견적·승인 예산으로 배정하고, 실제 capacity가 부족하면 대기한다.
4. 승인 전 spawn 거부, 같은 요청/승인 재전송의 idempotency, stale scope/revision 및 위조 provenance 거부를 확인한다.
5. 단독 예산에서 증원 예산으로 증액하되 기사용·미정산 비용을 유지하고 동시 승인으로 배분을 초과하지 않는다.
6. 선임·후임·재위임 실행의 문맥/workspace를 분리하고 source packet·Tool authority를 검증한다.
7. 정상 보고와 회사 직접 보고가 같은 원본을 참조하며 선임 중단 뒤에도 유효한 후임이 진행하고 결과가 보존된다.
8. 재위임 expansion과 sibling result, budget 변경 checkpoint, 필수 결과 대기와 provider slot deadlock 방지를 확인한다.
9. 결과 조합, 최종 독립 리뷰와 publish admission을 검증하며 미완료 위임 또는 미정산 publish에 늦은 승인을 끼워 넣지 못한다.
10. Grant/Graph commit 전후 crash, 미확인 effect, 중복 result와 Task/Goal revoke를 검증한다.

효율은 후임의 usage뿐 아니라 선임의 전달·결과 검토·재작업, 승인 검토와 통합 비용까지 기록해 판단한다.
