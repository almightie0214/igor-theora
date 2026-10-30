# 실패한 Task를 새 관점으로 이어 간다 (fresh-attempt)

소모 실패한 Task는 횟수로 막히지 않고 판단·기록을 거쳐 새 모델과 대화, 작은 선행, 필요한 사람 답으로 이어 간다.

## 0. 결과

원래 요청은 https://github.com/almightie0214/igor-theora/issues/945 의 10번 검토·초안 작성이다. 사양 변경이므로 defect_of는 없다. 사용자 결정과 결과는 유지한다. r4 검토의 직전 준비 판본 소비 경계 보완을 유지하고, r5 검토 run 14798의 지적 1에 따라 source 자격을 불완전한 stage 목록이 아닌 실제 소모 실패와 실행 소유 관계로 고친다. 선행 등록은 구현 완료가 아니며 이번 판본도 독립 검토 대상으로, 등록 승인이 아니다.

사용자 결정:
- 일반 Task는 설정된 구현 모델 사슬의 다음 항목으로 이동하고 마지막 뒤에는 첫 항목으로 순환한다. 단일 모델은 같은 모델의 새 대화로 계속한다.
- 일반 Task의 첫 순환에만 한 번, 받은편지함과 알림을 구독한 기기의 PWA 푸시로 알린다. 이후 순환은 작업 기록에 남긴다.
- 비교 arm은 고정 모델 사슬·base·계약을 유지하며 새 attempt·새 대화로 계속한다. 일반 모델 회전·분할·순환 알림을 적용하지 않는다.
- 원격 ref 변경 전용 감지는 미룬다. 새 감지기를 만들지 않고 free-commands의 자기 worktree 이상 경계를 따른다.

관찰할 결과:
1. 일반 소모 실패는 source failure run을 가진 판단 요청이 된다. continue는 다음 모델·새 attempt·새 대화, split은 같은 Goal의 작은 선행과 원 Task 최종 통합, human은 기존 Task 대화의 필요한 사람 답으로 이어진다. max_attempts blocked·공개 task retry가 필요 없다.
2. 처음 요청·실패 요약·gate 원문·findings·남은 작업·정상 tree·미전달 사람 지시는 보존하되 새 attempt에 이전 Conversation/Prior·PriorTarget·캐시 연속 상태를 넘기지 않는다. 같은 attempt의 수정 round·중단 재진입과 구별한다.
3. provider 장애·사용자 정지·사람 답 대기·게시 여부 불명확은 소모 실패가 아니다. 기존 round·무진전·인증·게시 확인·독립 검토와 캐시 비용 경계는 유지한다. 토큰/시간·코드 예산 폐지는 9번 소유이며 제거된 한도/승인을 보존 명목으로 복원하지 않는다.
4. 판단·결정 파일 완결·적용 사이 중단에도 source당 attempt 증가·분할·첫 순환 사건은 한 번이다. stop·close·정의 변경 뒤 오래된 판단은 선택을 켜지 않는다. 새 판본에서 직전 준비 판본으로 복귀해도 이 약속을 지킨다.
5. task reopen은 closed Task만 미선택으로 연다. 과거 selected closed도 새 유효 명시적 start 전에는 실행되지 않는다.

확인 방법:
- 검토 전 구현자가 임시 DB/HOME·가짜 Git/provider·주입 Clock·채널로 §9의 계약을 검사한다. DB 재개방·실제 요청 packet·후보·의존·원천 사건을 본다. 전체 검사는 기존 theora.gate.json이 하며 모든 checks는 []다. 테스트명은 구현 계획이지 통과 기록이 아니다. 이 대화에서는 테스트·빌드·gate를 실행하지 않았다.
- 판본 경계 검사는 attempt-return의 실제 소비 경계와 그 착륙본에 대응하는 고정 준비 fixture를 사용한다. next-attempt가 쓴 미확정/확정 미적용/적용 완료 자료를 준비 판본의 새 연결·reset·tick으로 처리하고 다시 새 판본으로 연다. 선행 merged_commit과 fixture/판독 동작의 대응을 검토 자료에 남긴다. 과거 바이너리를 실제 실행했다고 주장하지 않는다.
- 착륙 뒤 운영 세션이 격리 임시 프로젝트에서 모델 순환·단일 모델·첫 알림/두 번째 무알림·고정 비교 arm·분할 후 원 Task 통합·사람 대기/답 주입·stop 후 무단 시작 없음·reopen 후 명시적 start를 확인한다. revision·run/events·요청 모델·그래프와 확인/미확인을 .theora/evidence/fresh-attempt/에 남긴다. 운영 DB·자격·미정산 Task로 고장을 만들지 않는다.
- 받은편지함은 [UI 디자인 표준](../../docs/core/ui-design-standard.md)·[UI/UX 원칙](../../docs/core/uiux-principles.md)을 따른다. 착륙 뒤 운영 세션이 [REVIEW-PROTOCOL §8](../../docs/core/REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자)의 환경·캡처·확인/미확인을 기록한다. 폰 권한·실제 백그라운드 수신은 telegram-to-push의 사용자 착륙 뒤 확인을 재사용하며 미확인이다. 서비스 수용을 폰 수신 성공으로 쓰지 않는다.


이번 공동 개정은 전체안과 관련 Goal 책임을 기준으로 미완료 활성화/정리 순서를 고친다. 이미 done인 네 Task와 실행 중 attempt-return의 Task 정의·checks·경로·deps·후보는 그대로 보존한다. 새 Goal을 만들지 않으며 기존 결과·사용자 모델/알림 선택과 독립 검토·엔진 착륙을 유지한다.

### 전체안과 함께 확인할 Goal

상위 결과·분할의 기준은 https://github.com/almightie0214/igor-theora/issues/945 다. 2026-10-30 사용자는 전체 대조 보고서에 따라 새 Goal 없이 남은 사양·순서를 공동 수정하고, 완료 작업을 보존하도록 지시했다. 아래 목록은 함께 읽을 책임 문맥이며 실행 선행이나 새 실행 묶음이 아니다. 실제 등록 Goal·Task의 현재 사양을 읽고 이 전체 책임과 대조한다.

| 전체안 | 현재 Goal | 책임 |
|---|---|---|
| 1 | simplify-exec-control | 실행 선택·옛 계약 제거 |
| 2 | simplify-landing | upstream 착륙·로컬 origin |
| 3 | telegram-to-push | 알림 journal·기기별 전달·발신 |
| 4 | no-preempt | 빈자리 배정 |
| 5 | decide-and-record | 결정 기록·개발 도구/스킬 |
| 6 | advisor | 구현 중 판단·Task 입력·사람 답 대기 |
| 7 | escalate-chat | Task 대화·사람 답 접수 창구 |
| 8 | free-commands | Task 명령 승인 제거·실행 경계 |
| 9 | unbounded-runs | 시간/토큰·코드 예산 제거, PC 비용 정책 |
| 10 | fresh-attempt | 소모 실패 판단·다음 모델/대화·분할 |
| 11 | remove-coordinator | 조율자와 남은 한시 소비 제거 |
| 12 | operator-handbook | 최종 사용 안내와 공통 하네스 정리 |
| 13 | decision-view | 이미 기록된 결정/응답 관계의 조회·화면 |

closed로 대체된 fresh-perspective/no-run-limits/drop-maestro/operator-brief는 구현 대상이 아니며 각각 fresh-attempt/unbounded-runs/remove-coordinator/operator-handbook을 현재 소비자로 본다. 13번에서 이미 완료한 명시 원천·생산자·조회 보완은 5·6번에 다시 배정하지 않는다. 비용 판정/월 사건은 9번, 알림 전달은 3번, 실패 시도 전환은 10번, 조율자 제거는 11번이 소유한다. 이 Goal의 보존 문구로 다른 Goal이 제거한 기능을 다시 만들거나, 완료 Goal/Task를 수정·재구현하지 않는다. Task 결과의 이동·분할을 반영할 때 외부 소비자의 design/spec/deps를 함께 대조한다.

## 1. 부족한 것

현재 확인 HEAD는 ca0d91cfdd62f6b864b7c4ff7ccd0db1bc1bbe37이다. 이전 판본의 인용 경로는 commit 변경이 없음을 대조했고, capture 실행·오류 분류·충돌 소진과 DESIGN §4.3-3·§4.4를 직접 읽었다. 현재 코드와 발행된 선행 설계를 구별한다. Task 줄 수는 재사용 전제의 production 변경 추정이지 측정 diff가 아니다.

1-1. core/graph/transition.go:190–193·203–228은 MaxAttempts와 소모 실패의 자동 증가/blocked를 소유한다. core/engine/attempt.go:474–507은 실패 run 종료 뒤 outcome을 반환하고 core/engine/scheduler.go:418–442는 바로 전이한다. 담당: attempt-return의 준비, next-attempt의 전환, drop-attempt-limit의 잔여 제거.
1-2. 등록된 advisor는 살아 있는 구현 부모의 읽기 전용 자식과 ok/redirect/질문을 약속한다(docs/design/advisor.md:124–130). 종료한 실패 run의 선택·수명을 이미 지원한다고 할 수 없다. 담당: attempt-advice, attempt-return.
1-3. 결정은 events 정본·Markdown 렌더링과 실제 작성 run+call_id를 사용한다(docs/design/decide-and-record.md:39–43). source 실패와 같은 결정의 완결을 연결해야 한다. 담당: attempt-advice.
1-4. core/engine/inherit.go:356–379·393–401은 일부 실패의 대화를 잇고 compare.go:65–83은 일반 설정과 고정 arm을 구별한다. 단순 번호 증가로 다음 모델·새 대화를 보장하지 못한다. 담당: model-turn, attempt-return.
1-5. core/store/goal_update.go:436–444는 최종 검토 시작 뒤 추가를 거부한다. 일반 patch를 전역 완화하지 않는 실패 한정 분할이 필요하다. 담당: split-attempt.
1-6. core/store/tasks.go:260–268은 lifecycle만 쓰며 core/store/execution.go:87–118은 내부 retry와 선택·명령 세대를 소유한다. 공통 닫힘 취소 선택 정리·retry 우회 차단이 필요하다. 담당: attempt-return의 실패 우회 차단, reopen-task의 닫힘 취소. core/config/config.go:83–93의 MaxAttempts 선언은 새 흐름 뒤 제거한다. 담당: drop-attempt-limit.
1-7. 사람 결과는 세 범주/완성 세 줄 검증이며 답은 기존 질문·task_inputs에 원자 접수한다(docs/design/escalate-chat.md:99–109). 기술 실패를 새 질문 큐/사람 예외로 바꾸지 않는다. 담당: attempt-advice, attempt-return.
1-8. 선행 사람 질문은 기존 PWA 경계를 쓴다(docs/design/escalate-chat.md:113–115). 모델 순환은 질문이 아니므로 최초 순환 원천과 기존 journal 소비를 연결해야 한다. telegram-to-push 등록 카드의 §2–4·push-notices·notice-watch는 구현 완료로 간주하지 않는다. 담당: model-turn, cycle-notice.
1-9. reset은 restartAttempt가 없거나 오류면 graph.Reset으로 넘어가고(core/engine/reset.go:53–64), restartAttempt는 현재 stage들로 재진입을 고른다(core/engine/restart.go:68–121). 직전 판본이 새 실패 요청을 먼저 읽지 않으면 일반 구현으로 우회한다. DESIGN §5.2(docs/core/design/05-storage.md:233)·§15.2(docs/core/design/15-engine.md:38)는 직전 바이너리 복귀를 약속한다. 원인은 소비 준비를 저장 API/알림 준비와 동일시한 것이다. 담당: attempt-return, next-attempt.
1-10. Store.Open은 schema와 보충 변경을 설치한다(core/store/store.go:44–68). 실행 제어 조회는 기존 다섯 열만 검사한다(core/store/execution_schema.go:31–56). 복귀 판본도 신규 실패 생산 정책을 유지하도록 일회 활성 표식의 설치/판독을 먼저 준비해야 한다. 담당: attempt-return의 설치·양쪽 값 지원, next-attempt의 활성화, drop-attempt-limit의 비활성 분기 정리.
1-11. capture는 별도 run으로 실행된다(core/engine/round_stages.go:29–49). round 1 무변경은 ErrNothingToCommit을 반환하고(core/engine/stages.go:265–276), empty_candidate로 분류된다(core/engine/attempt.go:452–470). capture_sync의 충돌은 openConflict를 거치며(capture_sync.go:92–95) 상한 소진은 merge_conflict다(conflict.go:70–76). 일반 Git 오류는 internal_error다. 반면 유효 continuation은 같은 attempt round를 잇는다(docs/core/design/04-execution.md:101–105·169–175). 원인은 불완전한 stage 열거로 부모 자격을 정한 것이다. 담당: attempt-advice의 공통 소모 분류/소유 검증, attempt-return의 생산·누락 연결/재진입, next-attempt의 전체·판본 검사.

## 2. 선행·준비 판본·생산 전환

완료된 attempt-advice는 advisor/drop-question의 저장 질문 읽기 준비와 escalate-chat/chat-guidance의 human 범주/답 도구 계약을 소비했다. drop-question은 종료형 질문을 제거한 Task가 아니다. 실제 제거는 advisor/question-cutover 소유이며 이 비활성 실패 판단 준비에 그 제거 완료를 새 차단 조건으로 추가하지 않는다. decide-and-record의 결정/범위와 free-commands의 실행/자기 worktree 계약은 재사용한다. 완료된 Task 정의는 역사 기록으로 유지하고 이후 소비 설명은 이 실제 결과를 기준으로 한다.

준비는 완료된 attempt-advice → split-attempt와 model-turn → cycle-notice 두 가지다. 실행 중 attempt-return은 split-attempt·cycle-notice를 합류하는 현재 정의를 유지한다. next-attempt는 attempt-return과 unbounded-runs/drop-grants를 직접 선행으로 삼아, 준비된 실패 소비와 예산 승인 없는 context_overflow 분류가 실제 실행에 포함된 뒤 활성화한다. 그 뒤 reopen-task → drop-attempt-limit이다. 새 Goal이나 새 전체 리뷰 장벽은 없고 준비 중 실제 실패 정책·모델 회전·첫 순환 생산을 켜지 않는다.

attempt-return 판본에는 새 자료의 모든 소비와, 활성 상태에서 이어질 신규 실패의 생산/소비 코드가 들어 있다. 기존 run_control에 attempt_choices_active 열(0/1, 기본 0)을 설치한다. 이는 사용자 설정·일반 기능 플래그 체계·새 실행 계약 번호가 아니라 이 전환의 일회 저장 표식이다. 새 표는 없다. 준비 판본은 0에서 현재 소모 실패 정책을 유지하고, 1에서는 새 실패 정책을 끝까지 수행한다. 기존 실패 요청의 판독은 비트와 무관하게 일반 복원보다 우선한다. Open/냉기동/stop/reopen은 1을 0으로 돌리지 않고 읽기 전용 연결은 설치하지 않는다. 잘못된 값·조회 실패는 비활성으로 간주하지 않고 오류로 남긴다.

next-attempt는 새 소비 writer나 실패 분류를 처음 만들지 않는다. 준비된 공통 경계로 Engine 초기화에서 0→1을 원자 확정하고 과거 소진 실패를 연결한다. Store.Open/UI 조회나 운영 DB 수동 쓰기로 활성화하지 않는다. 편집 전 실제 Engine revision R에 직접 선행 attempt-return과 unbounded-runs/drop-grants의 실제 merged_commit이 모두 포함된 관측 원문을 확인한다. 원래 준비는 분할·모델·알림·reset/restart/admission·한 번 적용·사람 대기·capture source 검증을 제공하고, 9번은 no-grant/context_overflow 공통 실패 계약을 제공한다. 파일 head·선행 done은 대체 근거가 아니다. 미확인/미포함이면 ask_reviewer로 알리고 활성화하지 않는다.

활성 새 판본에서 빠르게 실패해 직전 준비 판본으로 복귀해도 그 판본은 저장된 1과 같은 형식을 읽어 미해결 판단부터 처리하고 뒤의 실패도 새 정책으로 생산한다. 다음 새 판본으로 돌아와도 재적용하지 않는다. 임의의 더 오래된 바이너리로 수동 다운그레이드는 지원하지 않는다. drop-attempt-limit은 활성 흐름 뒤 비활성 횟수 분기를 없애되 직전 지원 판독기가 읽는 열/값/사건 형식은 남긴다. 새 DB의 초기 0은 엔진 초기화가 1로 만든 뒤 admission한다.

## 3. 실패 요청·결정·재진입·한 번 적용

### 소모 분류·소유와 기록

실패 영속화·salvage·실패 stage 종료를 먼저 마친다. 실패 기록 오류와 publication_unknown은 판단 대기로 꾸미지 않는다. source 자격은 stage 이름의 허용 목록이 아니라 **실제 Task attempt 주 실행 계열에 속한 종료 run인지, 그 run이 attempt를 끝내는 소모 실패로 확정됐는지**로 정한다. core/graph의 소모 분류를 공통 경계로 재사용/추출하고 engine의 유효한 같은-attempt continuation 판정과 결합한다. 최초 생산·advisor 부모 검증·누락 요청 연결·reset/restart·과거 실패 유입이 같은 규칙을 쓴다. stage별로 소모 목록을 복제하지 않는다.

capture의 empty_candidate·충돌 round 상한 소진 merge_conflict·일반 Git 오류 internal_error도 해당 capture run을 source로 쓴다. prepare/implement/capture/gate/review/merge는 주 실행 run의 예시이지 검증용 폐쇄 목록이 아니다. 성공한 직전 implement나 임의의 다른 run으로 source를 대체하지 않는다. 다른 Task/attempt·lane/보조 역할 run·성공/미종료 run은 실패 부모로 쓰지 않는다.

provider 장애·interrupted·conflict_unresolved·사람 대기·게시 여부 불명확은 기존 비소모 경로다. 예산 정책 제거 전 준비 판본의 implement 한도/코드 예산 대기는 당시 의미와 과거 이력으로 읽고, 9번이 제거한 새 실패/승인을 다시 생산하지 않는다. next-attempt 이후 실제 context 초과는 9번의 context_overflow를 공통 소모 분류에서 읽는다. 유효 continuation으로 같은 attempt의 fix/conflict/병합 tree round를 잇는 결과도 새 판단 요청/attempt/모델 회전이 아니다. 단순 failure 문자열이나 continue 키 존재만으로 판단하지 않으며 소모 분류·source 소유·유효 continuation은 같은 원문 결과/events에서 확인한다.

기존 attempt job이 실패 후 판단까지 소유하며 주 실행 stage는 끝나도 슬롯·touches를 보유한다. 기존 advisor runner를 쓰며 새 Task 슬롯/worker는 없다. kind=failure에서만 parent_run을 위 자격을 만족하는 실제 source failure run으로 허용한다. 일반 구현 중 부모 검증은 완화하지 않는다. source·Task·attempt·정의 hash·대상 command_generation·요청 id는 엔진이 고정한다. 판단 대기 중 Task는 running이고 다음 구현을 열지 않는다. 모델을 DB transaction·stage/admission 잠금 안에서 기다리지 않으며 실패 기록용 30초 context를 판단 실행 context로 쓰지 않는다.

입력은 처음 사용자 요청·Goal/Task·선행·실패/실행 이력·검사 원문 참조·findings·salvage/소유 tree·구현 사슬/마지막 송신 대상·결정·미전달 입력이다. 검토자는 읽기 전용으로 선택만 제출하고 engine/store가 전이·분할을 검증한다.

기존 submit_advice의 실패 요청 결과는 continue/split/기존 human이다. continue는 원인·다음 접근, split은 작은 Task 사양·실제 deps·원 Task 통합 의무, human은 기존 category·need·reason·recommendation이다. 허용 action·source·빈 값·종류를 검증하고 오류는 같은 자식에서 보완한다. 정상 선택으로 위장하거나 새 상한으로 대신하지 않는다. 생산을 켜기 전에 모든 결과의 적용 소비가 준비된다.

유효 제출은 요청 하나에 최초 advisor run·실제 submit_advice call_id·내용을 묶고 5번 writer에 같은 실제 키로 기록한다. 같은 요청의 재처리는 원래 키/결정을 재사용하고 다른 내용은 충돌이다. events의 D<seq>가 정본이며 Task Markdown은 순서 렌더링이다. 파일 게시 실패면 효과를 적용하지 않고 동일 호출/reset 완결을 쓴다. 가짜 호출 id·별도 결정 정본은 없다. 실패 부모의 advisor 기록도 부모 Task의 결정/독립 검토 자료에 포함한다.

### 준비 판본이 소유하는 우선 판독

attempt-return은 reset·restartAttempt·같은 프로세스 stop/start·ready/paused admission에서 요청/결정/적용 note를 일반 stage 복원·graph.Reset·구현 dispatch보다 먼저 읽는다. 판독 결과의 없음과 읽기/해석 실패를 구별한다. 오류나 알 수 없는 상태에서 일반 복원으로 내려가지 않고 해당 Task의 자료/미해결 상태를 유지한다. 다른 독립 Task는 계속할 수 있다.

- 미확정: 저장 source/요청을 잇는다. 열린 자식은 기존 취소/join·interrupted 종료 뒤 미확정 부분만 다시 판단한다. 이전 구현 대화를 재개하거나 새 attempt를 임의 생성하지 않는다.
- 확정·미적용: 같은 결정과 파일 완결을 사용하며 재판정하지 않는다. 현재성 검증을 통과할 때 공통 적용 writer로 한 번 적용한다.
- 적용 완료: 저장된 다음 attempt/모델 계획 또는 분할 그래프를 사용한다. 번호·자식·edge·결정·첫 순환 사건을 다시 만들지 않는다.
- human 대기: 같은 질문/답 입력·고정 기한을 읽어 answer_wait로 잇는다. 이미 게시한 질문을 다시 게시하지 않는다.
- 활성 1에서 source 실패 종료와 요청 저장 사이 중단: capture를 포함해 위 공통 소모 분류·주 실행 소유 관계를 검증하여 누락 요청만 한 번 연결하고 일반 구현 복원을 우회한다. 같은-attempt continuation·비소모 결과를 누락 실패로 오인하지 않는다.

부모 job 정지·교체·종료가 자식까지 취소/합류하고 사용량은 검토자 계열이다. provider/인증 오류를 continue로 바꾸지 않는다. 선택 해제·닫힘·정의/세대 변경은 판독 후 적용/dispatch에서도 재확인한다. 냉기동에서 비운 선택을 켜지 않는다.

### 적용과 과거 실패

공통 store transaction이 미적용 source·결정 파일 완결·현재 정의/attempt/세대·선택·미완료/미닫힘을 확인한다. graph 사건으로 continue의 ready/다음 attempt 또는 split의 pending을 정하고 모델 계획·결정 연결·적용 note·필요한 첫 순환 사건을 함께 저장한다. 실패는 전부 rollback이다. 사용자 실행 명령/선택을 대신 발행하지 않는다.

오래된 판정은 적용하지 않는다. 실패 자체는 남겨 후속 유효 start/현재 정의에서 재판단할 수 있지만 임의 continue/질문을 만들지 않는다. 실제 dispatch는 슬롯·touches·의존·선택·설계 발행을 다시 확인한다.

과거 횟수 소진 blocked도 공통 규칙과 실제 source failure run으로만 식별하며 capture를 배제하거나 성공 implement로 대체하지 않는다. 미선택은 판단 job도 열지 않고 의존 미완료면 pending, 완료면 판단 재진입용 ready로 연결해 같은 attempt의 판단부터 admission한다. closed·질문·예산은 풀지 않는다. 조율자·6번 blocked 입력 소비·내부 Retry도 같은 source를 확인해 중복/우회를 막는다. 진행 중인 동일 원천 조율자는 취소·합류 뒤 인계하고 다른 Task는 유지한다.

## 4. 모델과 새 대화

continue 적용 시 현재 유효 구현 사슬을 snapshot한다. source attempt 마지막 refresh 아닌 본 응답의 송신 provider/model 바로 다음 항목을 고른다. served_model 표시는 기준이 아니다. 송신 전 소모 실패는 저장된 예정 첫 항목을 기준으로 하되 provider 장애 자체는 회전하지 않는다. 기준이 새 사슬에 없거나 옛 기록에 없으면 현재 첫 항목에서 시작해 설정/기준 변경으로 기록하고 순환으로 세지 않는다. 마지막 뒤 첫 항목·단일 모델은 순환이다. 사슬 없음은 setup/provider 대기이지 선택 소모나 사람 예외가 아니다.

사슬·기준/선택 인덱스·설정 판본·순환 여부를 저장해 재기동에서 재계산하지 않는다. 선택 인덱스부터 끝, 이어 처음부터 앞까지 회전해 새 attempt의 구현 역할에 준다. effort·service_tier·창·계정/인증 정책은 유지한다. 이 계획은 해당 attempt의 구현 round/재진입에서 고정하고 다음 continue가 새 설정을 읽는다. limits·도구·다른 역할의 기존 갱신은 고정하지 않는다.

새 attempt는 round 1·새 캐시 키이며 Conversation/Prior·PriorTarget·continued_from·캐시 유지 원본을 넘기지 않는다. 정상 tree의 carry·이동 journal·head sync·실패 이력 읽기는 재사용한다. tree를 이으면 patch를 중복 주입하지 않고 불가하면 salvage를 현재 통합 head의 보조 자료로 쓴다. 자기 worktree 이상 tree는 자동 삭제/carry/후보 채택/새 기대값 설정을 하지 않는다. 이전 attempt 개발 보조물도 자동 채택·공용 게시하지 않는다.

비교 arm의 소모 실패는 고정 메타 그대로 새 attempt·새 대화다. base·모델/fallback 순서·reviewer/grader·without·계약 digest·그룹/슬롯·검토/심판을 유지하며 split/일반 회전/순환 알림은 없다. provider·정지·대기와 구별한다. 새 후보는 일반/비교 모두 기존 capture→gate→독립 검토→해당 게시를 지난다.

## 5. 분할과 사람 답

분할 소비는 활성화 전 split-attempt에서 준비한다. 검증된 source 선택에 한정해 자식 추가·원 Task 통합 사양·기존/새 선행·자동 goal-review 의존·원 Task pending·적용 note를 같은 transaction으로 쓴다. 기존 patch parser·교차 사이클 검사를 재사용하고 일반 update 제한을 전역 완화하지 않는다. 원래 결과/완료 검사·기존 선행을 보존하고 자식의 필요한 선행도 명시한다. 원 Task를 closed로 완료 처리하지 않는다.

done 수정·중복 id·사이클·다른 Goal 추가·최종 검토 시작 뒤 추가·정의/세대 경합은 전체 rollback이다. 자식 선택은 현재 선택된 원 Task의 위임에 한정해 기존 선택/세대 writer로 함께 저장한다. stale stop 뒤 등록/선택하지 않고 다른 Task·과거 미선택 선행으로 넓히지 않는다. 최초 순서·우선순위는 유지한다. 미선택 자식만 만들어 영원히 기다리게 하지 않는다. 거부 이유를 같은 판단에 돌려 허용 선택을 받으며 자동 대체 Goal/close로 우회하지 않는다. 비교 분할은 거부한다.

human은 7번의 login/account/outcome·번역/번호 포함 완성 세 줄 각 120 Unicode rune·Task당 한 방을 그대로 쓴다. 기술 선택·검사 실패를 사람 몫으로 꾸미지 않는다. 게시로 설계자를 실행하거나 blocked로 바꾸지 않는다. 실패 뒤 부모 job도 6번의 동일 대기 기록/Clock·기본 20분·고정 기한·answer_wait 슬롯 반환·답 우선권을 쓰며 가짜 implement run/별도 타이머는 없다.

answer_task·상세 tell의 실제 답은 기존 질문 해소/원천/task_inputs transaction과 전달 순서를 따른다. 답 뒤 같은 실패의 후속 판단에 질문/답을 연결해 continue/split을 고른다. human 결과를 재게시하지 않으며 다음 실제 구현에도 답을 한 번 전달한다. user_stop·선택 해제·닫힘을 풀지 않고 출처·소비 표시를 유지한다.

## 6. 닫힘 취소와 설정 정리

task reopen <goal>/<task>는 closed 사유 blocked만 의존 완료면 ready, 아니면 pending, attempt 0으로 연다. run 없는 닫힘도 허용하고 done/running/paused/다른 blocked는 거부한다.

Store.Reopen과 공통 applyTransition/checkTransition은 명시적 Reopen과 함께 lifecycle·대상 execution_selected=0·프로젝트 세대 g+1·대상 command_generation=g+1·최근 run의 operator_action(reopen)을 한 transaction으로 쓴다. run 없음은 note만 생략한다. 이미 미선택이어도 세대를 갱신한다. overflow·동시 패자·중복·선택/세대/기록 실패는 전체 rollback하며 최신 세대로 재시도하지 않는다. 다른 Task의 상태·선택·세대, auto_start·최초 순서·우선순위는 유지한다. 공통 writer 경유도 선택 정리를 빠뜨리지 못한다.

과거 selected closed·ready/blocked에서 닫힘·선행 미완료·run 없는 닫힘을 처리한다. wake·재Open·reset·선행 완료만으로 실행하지 않고 새 유효 명시적 start 뒤에만 admission한다. stale start/판단은 선택을 되살리지 않는다.

공개 task retry는 이 Goal의 reopen-task/drop-attempt-limit 순서에서 없애고 reopen을 안내한다. 내부 Retry/restart가 소모 실패·closed를 0부터 돌리는 우회가 되지 않게 하며 남아 있는 비예산 막힘의 정책은 유지한다. 질문 도구/Answer의 제거는 6번 question-cutover 소유다. 이 Goal은 그 제거를 대신하거나, 이미 제거된 도구와 9번의 예산 승인/한도를 복원하지 않는다.

활성 흐름 뒤 max_attempts 선언·기본값·검증·전달·공통 전이 검증 잔여 필드와 비활성 횟수 분기를 제거한다. 운영 키 잔존은 기존 unknown-key 경고/버림으로 읽고 다른 설정을 유지한다. 활성 표식은 직전 지원 판본을 위해 남긴다. 운영 파일은 수정하지 않고 다른 이름의 상한을 만들지 않는다.

## 7. 첫 순환 알림

원천은 일반 continue가 마지막→처음으로 적용된 transaction의 model_cycle note다. 계획/거부에는 없다. source run·새 attempt·결정 seq·모델 snapshot·발생 시각을 담고 잠금 안에서 Task의 기존 첫 순환을 확인해 최초만 남긴다. Task 정체성은 프로젝트+Goal+Task이며 reopen/attempt 초기화도 이를 지우지 않는다. 두 번째 이후는 적용 이력만 남긴다. 단일 모델은 첫 새 attempt에 한 사건, 비교는 순환 없음이다.

원천 조회는 events 읽기만 한다. 새 알림 표/정본·가상 순환 백필은 없다. 받은편지함은 kind=model_cycle·고정 원천 seq key·출처/Task/시각·과거형 정보 안내와 Task 작업 기록 이동을 사용한다. 답/승인/예산 버튼은 없다. 숨김·모두 읽음·언어/제목 변경은 원천을 바꾸지 않고 기존 dismiss를 쓴다. 완료 뒤에도 사건은 유지한다.

PWA는 같은 원천을 프로젝트별 key/journal에 전체 활성 구독 대상으로 넣는다. 숨김과 발신 위치는 독립이다. journal 저장 실패는 기존 감시가 다시 읽고 key로 중복을 막는다. 서비스 수용 후 위치 저장 전 중단의 재전송 가능성과 worker tag는 선행 계약 그대로다. 한 번은 최초 사건/journal 약속이지 외부의 정확히 한 번 수신 보장이 아니다. 구독 이전은 baseline대로 소급하지 않는다. 조회/권한/발신 실패는 Task 실패가 아니다. 새 구독 화면/계정/외부 서비스는 없고 문구 영역은 notice다.

## 8. 제외와 지적 대응

새 원격 감지·행위자 추정·공유 ref 자동 원복·force push·이상 tree 자동 삭제/승인, 5·6·7번 재구현, 새 역할/모델 설정/질문 큐/worker/표, 자동 대체 Goal·예산/시간/토큰/round/무진전 폐지, 조율자 전체 삭제·Telegram 복원·결정 화면은 제외한다. 일회 활성 열을 일반 플래그 체계로 늘리지 않는다. 운영 DB/설정/자격/사용자 checkout·위키를 이 대화에서 바꾸지 않는다. 필수 검사/게시 확인/독립 검토를 약화하지 않는다.

r4 지적 1은 attempt-return의 전체 소비/활성 상태 지원과 next-attempt의 별도 전환·판본 왕복 검사로 설계 수준에서 해결됐다는 r5 검토 판정을 유지한다. 구현/검사 완료를 뜻하지 않는다.

r5 지적 1의 원인은 소모 여부 대신 불완전한 stage 열거로 부모를 검증한 것이다. stage 허용 목록을 버리고 주 실행 run의 소유·종료·공통 소모 분류·유효 continuation을 판별한다. capture의 empty_candidate/internal_error/상한 소진 merge_conflict와 같은 원인의 다른 주 실행 경로를 같은 경계로 처리한다. source를 성공 implement로 바꾸지 않는다. attempt-advice·attempt-return·next-attempt의 기존 계약 표에 입력 사례를 더하며 비소모·같은-attempt continuation 제외는 유지한다. 사용자 결과·Task 수·의존 순서는 바꾸지 않는다.

이번 공동 개정은 9번이 제거할 코드 예산을 이 Goal 최종 검토까지 보존하라는 충돌을 없앤다. 완료 네 Task와 진행 중 attempt-return의 Task 정의·후보는 보존한다. 다음 활성화와 횟수 정리는 9번의 실제 실패 계약을 소비하고, 캐시 비용·무진전·구조·provider·round·게시 확인·권한과 원래 판본 왕복 검증을 유지한다.

## 9. Task

width: tasks 8 chain 6 start 1 review-deps 3

위 width는 등록 카드와 core/graph/width.go의 정의에 따른 로컬 정적 대조이며 save_draft 실행 결과를 주장하지 않는다.

1. **`attempt-advice` — 실패 판단을 기존 자식 검토에 연결한다** (약 300줄). 읽기: 이 설계 §0–3·§5·§8–9, 선행 decide-and-record §2·advisor §5–6·escalate-chat §4, DESIGN §3·§4.3-3·§4.4·§5.3–5.4·§7.3·§7.7·§12.1. 부족: 1-2·1-3·1-7·1-11. 완료: TestAttemptAdvice는 임시 DB/가짜 provider로 종료 source의 자식·작성 run/call_id·D seq·Markdown 완결, 일반 부모 검증 불변·source/종류/빈 값 거부·제출 충돌·파일 실패/재처리·확정 후 중단·부모 취소/합류·사용량을 본다. 같은 계약 표에 capture의 empty_candidate/internal_error/상한 소진 merge_conflict를 넣어 실제 capture run이 parent/source임을 검사하고 성공 implement 대체·타 Task/attempt·보조 run·미종료/성공 run을 거부한다. 유효 같은-attempt continuation·비소모 실패는 요청하지 않는다. graph의 공통 소모 분류를 재사용/추출하며 stage별 목록을 복제하지 않는다. human 형식은 기존 표다. 생산은 활성화하지 않는다. 허용 경로: core/agent/advisor, core/agent/types.go, core/engine/advisor, core/engine/attempt_advice, core/engine/decisions.go, core/store/attempt_advice, core/store/decisions.go, core/store/attempt_ledger.go, core/store/human_question.go, core/graph/transition.go, core/graph/events_contract_test.go, roles/advisor/, docs/core/design/04-execution.md, docs/core/design/05-storage.md, docs/core/design/07-agent.md, docs/core/design/12-roles.md, docs/core/TESTS.md. touches: core/agent/advisor.go, core/agent/types.go, core/engine/advisor.go, core/engine/advisor_packet.go, core/engine/attempt_advice.go, core/engine/decisions.go, core/store/attempt_advice.go, core/store/decisions.go, core/store/attempt_ledger.go, core/store/human_question.go, core/graph/transition.go, roles/advisor/agent.md, roles/advisor/tools.md, docs/core/design/04-execution.md, docs/core/design/05-storage.md, docs/core/design/07-agent.md, docs/core/design/12-roles.md. deps: decide-and-record/goal-review, free-commands/goal-review, advisor/drop-question, escalate-chat/chat-guidance. checks: []. §4.4·§5.3–5.4·§7.3·§7.7·§12.1을 제자리 수정한다. brief — 이유: 실패 부모는 stage 목록이 아닌 소모 분류와 실행 소유로 판별해야 한다. 결과: capture도 실제 source에 속한 읽기 전용 선택과 한 결정으로 이어진다. 방법: 공통 소모 분류·기존 자식 runner·events writer를 쓴다.

규칙: fresh-attempt의 지정 절·DESIGN §3을 따른다. 실제 선행/base를 대조한다. 최초 생산·부모 검증·누락 연결·재진입은 공통 분류/소유/continuation 경계를 쓰고 stage 허용 목록을 새로 만들지 않는다. 일반 부모 검증은 유지한다. 새 역할/설정/표/worker는 없다. TESTS.md를 동기화하며 전체 검사는 gate가 한다. 운영 자료·예산 파일·gate 정의는 변경하지 않는다.

선행 소비 계약: advisor/drop-question의 저장 질문 읽기 준비와 chat-guidance의 human 범주/답 도구 안내 계약을 소비한 완료 기록이다. 실제 종료형 질문 제거는 advisor/question-cutover 소유이며 이 준비의 새 차단 조건이 아니다. decide-and-record의 확정 결정/범위 계약과 free-commands의 실행/자기 worktree 보호 전체 완료 경계는 기존대로 유지한다. 알림·회고 집계·앞선 두 Goal의 최종 리뷰 결과는 이 준비의 입력이 아니다.

2. **`model-turn` — 다음 attempt의 모델 순서를 고정한다** (약 220줄). 읽기: 이 설계 §0·§3–4·§7–9, DESIGN §3·§5.3·§8.4·§11.2·§15.5. 부족: 1-4·1-8의 원천. 완료: TestModelTurn은 두/세/단일 모델·마지막·실제 fallback 송신/served 차이·송신 전 실패·기준 삭제/미기록·설정 변경·재Open의 고정 요청 순서와 비교 메타 불변을 본다. TestFirstModelCycle은 최초 원천·두 번째 무생성·중복/rollback·reopen 후 유지·정지 판정의 무원천을 DB로 본다. 생산은 활성화하지 않는다. 허용 경로: core/engine/model_turn, core/engine/attempt.go, core/engine/compare.go, core/store/model_turn, docs/core/design/05-storage.md, docs/core/design/08-providers.md, docs/core/design/11-config.md, docs/core/design/15-engine.md, docs/core/TESTS.md. touches: core/engine/model_turn.go, core/engine/attempt.go, core/engine/compare.go, core/store/model_turn.go, docs/core/design/05-storage.md, docs/core/design/08-providers.md, docs/core/design/11-config.md, docs/core/design/15-engine.md. deps: 없음. checks: []. §5.3·§8.4·§11.2·§15.5를 제자리 수정한다. brief — 이유: 번호 증가만으로 모델이 바뀌지 않는다. 결과: 다음 모델과 첫 순환이 결정적으로 남는다. 방법: Role 해석·요청 경계·transaction을 쓴다.

규칙: fresh-attempt 지정 절·DESIGN §3을 따른다. 모델 계획만 고정하고 다른 설정 갱신·비교 메타를 바꾸지 않는다. 계약 테스트/TESTS.md를 동기화하며 전체 검사는 gate가 한다. 운영 자료·예산 파일·gate 정의는 변경하지 않는다.

준비 경계: 실제 실패 정책·모델 회전·첫 순환 사건 생산은 켜지 않는다. 준비 코드/저장 fixture와 후속 소비만 제공하고 next-attempt의 활성화를 앞당기지 않는다.

3. **`cycle-notice` — 첫 모델 순환을 받은편지함과 푸시로 알린다** (약 240줄). 읽기: 이 설계 §0·§2·§7–9, telegram-to-push §2–5·escalate-chat §5, DESIGN §3·§18.3·§19.2–19.3·§19.10–19.11, UI 디자인 표준·UI/UX 원칙·REVIEW-PROTOCOL §8. 부족: 1-8의 소비. 완료: TestCycleNotice는 임시 HOME/DB·기존 browser runner의 console_cycle_notice_test.mjs·가짜 push로 최초 한 행/journal·뒤 순환 무알림·프로젝트 분리·Task 이동·답/승인/예산 버튼 없음·숨김 비전이·재시작/언어 변경 동일 key·journal 실패 후 완결·baseline·발신 실패와 Task 독립을 본다. 생산은 활성화하지 않는다. 허용 경로: core/store/model_turn, core/store/design_notices, cmd/theora/cycle_notice, cmd/theora/console_cycle_notice_test.mjs, cmd/theora/console_browser_test.go, cmd/theora/console_inbox.go, cmd/theora/console_snapshot.go, cmd/theora/push_notices, cmd/theora/console/console.js.d/24-inbox.js, core/lang/, docs/core/design/18-console.md, docs/core/design/19-notify.md, docs/core/TESTS.md. touches: core/store/model_turn.go, core/store/design_notices.go, cmd/theora/cycle_notice.go, cmd/theora/console_inbox.go, cmd/theora/console_snapshot.go, cmd/theora/push_notices.go, cmd/theora/console/console.js.d/24-inbox.js, core/lang/en/notice.json, core/lang/ja/notice.json, core/lang/zh-Hans/notice.json, core/lang/zh-Hant/notice.json, docs/core/design/18-console.md, docs/core/design/19-notify.md. deps: model-turn, telegram-to-push/goal-review. checks: []. 문구 영역은 notice다. §18.3·§19.2–19.3·§19.11을 고치고 §19.10을 유지한다. 착륙 뒤 확인은 §0이다. brief — 이유: 순환 안내는 사람 질문이 아니다. 결과: Task 첫 순환만 안내한다. 방법: 같은 사건 key와 기존 journal/감시/렌더러를 쓴다.

규칙: fresh-attempt 지정 절·DESIGN §3·UI 두 정본을 따른다. notice 영역의 ko 외 언어 touches를 지키고 새 worker/설정/표/외부 서비스를 만들지 않는다. 모양 sweep 없이 착륙 뒤 §8 검수와 실제 폰 미확인을 구별한다. 전체 검사는 gate가 한다.

준비 경계: 실제 실패 정책·모델 회전·첫 순환 사건 생산은 켜지 않는다. 준비 코드/저장 fixture와 후속 소비만 제공하고 next-attempt의 활성화를 앞당기지 않는다.

4. **`split-attempt` — 실패한 Task를 작은 선행으로 나눈다** (약 270줄). 읽기: 이 설계 §0·§2–3·§5·§8–9, DESIGN §3·§4.2·§4.9–4.10·§5.3·§10.4·§12.1. 부족: 1-5·1-9의 분할 소비. 완료: TestAttemptSplit은 저장된 유효 실패 선택 fixture로 자식/원 Task pending·원래 완료 조건·기존/새 edge·자동 goal-review·자식 선택을 재Open 뒤 본다. 중복/id 충돌/사이클·done·최종 검토 시작·정의/세대/stop 경합은 전체 rollback이고 다른 Task 선택/순서를 유지한다. 비교 분할은 거부한다. 실생산/전체 실행은 next-attempt에서 켜며 여기서는 분할 writer와 적용 소비를 준비한다. 허용 경로: core/store/attempt_split, core/store/goal_update.go, core/store/goal_review.go, core/store/execution.go, core/store/tasks.go, core/graph/transition.go, core/graph/events_contract_test.go, core/engine/attempt_split, docs/core/design/04-execution.md, docs/core/design/05-storage.md, docs/core/design/10-cli.md, docs/core/design/12-roles.md, docs/core/TESTS.md. touches: core/store/attempt_split.go, core/store/goal_update.go, core/store/goal_review.go, core/store/execution.go, core/store/tasks.go, core/graph/transition.go, core/engine/attempt_split.go, docs/core/design/04-execution.md, docs/core/design/05-storage.md, docs/core/design/10-cli.md, docs/core/design/12-roles.md. deps: attempt-advice. checks: []. §4.2·§4.9–4.10·§5.3·§10.4·§12.1을 제자리 고친다. brief — 이유: 분할도 복귀 판본이 먼저 소비할 수 있어야 한다. 결과: 작은 선행과 원 Task 통합·선택이 원자 저장된다. 방법: source 한정 전이·patch/선택/사이클 writer를 쓴다.

규칙: fresh-attempt 지정 절·DESIGN §3을 따른다. 일반 갱신의 done/최종 검토 제한을 완화하지 않고 원래 결과·선행·통합 의무·다른 선택을 보존한다. 아직 생산을 켜지 않는다. TESTS.md를 동기화하고 전체 검사는 gate가 한다. 운영 자료·예산 파일·gate 정의는 변경하지 않는다.

준비 경계: 실제 실패 정책·모델 회전·첫 순환 사건 생산은 켜지 않는다. 준비 코드/저장 fixture와 후속 소비만 제공하고 next-attempt의 활성화를 앞당기지 않는다.

5. **`attempt-return` — 복귀 판본에 실패 판단 소비를 준비한다** (약 300줄). 읽기: 이 설계 §0–5·§7–9, DESIGN §3·§4.2·§4.3-3·§4.3-7·§4.4·§4.6–4.8·§5.1–5.4·§7.7·§12.4·§15.2·§15.4. 부족: 1-1·1-2·1-4·1-6·1-7의 공통 소비, 1-9·1-10·1-11의 준비. 완료: TestAttemptReturn은 임시 DB·가짜 provider/Clock으로 미확정·확정 미적용·적용 완료·파일 미완결·human 대기·source 종료/요청 누락·비교·split을 reset/restart/ready/paused 진입에서 먼저 처리함을 실제 요청과 DB로 검사한다. 같은 표에 capture의 empty_candidate/internal_error/상한 소진 merge_conflict를 넣어 실제 실패 capture source의 누락 요청 연결과 재진입·한 번 적용을 확인한다. 유효 같은-attempt continuation·비소모 결과는 새 요청/attempt/모델 회전으로 바꾸지 않는다. 읽기/해석 오류에서 graph.Reset/일반 구현으로 우회하지 않으며 stale 선택/정의·stop·냉기동을 풀지 않는다. TestAttemptMode는 기존 DB/동시 Open·기본 0·저장된 1 재Open·설치 실패 rollback·읽기 전용 비설치·잘못된 값 거부를 본다. 0에서는 기존 정책을 유지하고 1에서는 현재 미해결 선택과 뒤 신규 실패도 처리한다. 공통 적용/결정/attempt/자식/첫 알림은 중복되지 않고 다른 Task는 지속된다. 준비 착륙본 대응 fixture를 남기고 생산 비트는 켜지 않는다. 허용 경로: core/engine/attempt_return, core/engine/attempt_choice, core/engine/attempt_mode, core/engine/attempt_advice.go, core/engine/attempt.go, core/engine/scheduler.go, core/engine/reset.go, core/engine/restart.go, core/engine/inherit.go, core/engine/line_budget.go, core/engine/types.go, core/engine/maestro.go, core/engine/maestro_actions.go, core/engine/blocked_input.go, core/engine/answer_wait, core/engine/task_input, core/engine/contract_inherit_test.go, core/engine/contract_rounds_test.go, core/store/attempt_choice, core/store/attempt_mode, core/store/store.go, core/store/schema.sql, core/store/actions.go, core/store/tasks.go, core/store/pause_reason, core/graph/transition.go, core/graph/events_contract_test.go, docs/core/design/04-execution.md, docs/core/design/05-storage.md, docs/core/design/07-agent.md, docs/core/design/12-roles.md, docs/core/design/15-engine.md, docs/core/TESTS.md. touches: core/engine/attempt_return.go, core/engine/attempt_choice.go, core/engine/attempt_mode.go, core/engine/attempt_advice.go, core/engine/attempt.go, core/engine/scheduler.go, core/engine/reset.go, core/engine/restart.go, core/engine/inherit.go, core/engine/line_budget.go, core/engine/types.go, core/engine/maestro.go, core/engine/maestro_actions.go, core/engine/blocked_input.go, core/engine/answer_wait.go, core/store/attempt_choice.go, core/store/attempt_mode.go, core/store/store.go, core/store/schema.sql, core/store/actions.go, core/store/tasks.go, core/store/pause_reason.go, core/graph/transition.go, docs/core/design/04-execution.md, docs/core/design/05-storage.md, docs/core/design/07-agent.md, docs/core/design/12-roles.md, docs/core/design/15-engine.md. deps: split-attempt, cycle-notice. checks: []. 지정 DESIGN 절의 우선 판독·공통 소모 분류·소비/생산 준비·비트 양쪽 의미·취소/합류·직전 판본 읽기/쓰기를 제자리 고친다. brief — 이유: 새 저장 자료를 직전 바이너리가 일반 stage로 오해하면 안 된다. 결과: capture를 포함한 모든 소모 실패 상태를 준비 판본이 안전하게 잇는다. 방법: 공통 source 검증과 reset/restart/admission·graph/store를 먼저 연결한다.

규칙: fresh-attempt 지정 절·DESIGN §3을 따른다. 신규 생산/소비는 저장된 1을 처리할 만큼 준비하되 0→1은 수행하지 않는다. 최초 실패·누락 연결·reset/restart/admission은 공통 소모/소유/continuation 규칙을 쓰며 capture를 배제하지 않는다. 새 표/worker/설정 체계 없이 일회 열만 사용한다. 고정 준비 fixture/착륙본 대응과 TESTS.md를 남긴다. 전체 검사는 gate가 하고 운영 자료·예산 파일·gate 정의는 변경하지 않는다.

switch_on_merge: true. 후속은 이 Task의 병합 commit을 포함한 실제 엔진에서만 시작한다. 원래 R/C 관측 원문 제출 의무도 유지한다.

6. **`next-attempt` — 실패한 Task를 새 모델과 대화로 잇는다** (약 120줄). 읽기: 이 설계 §0–5·§7–9, DESIGN §3·§4.2·§4.3-3·§4.4·§5.2–5.3·§15.2. 부족: 1-1·1-9·1-10·1-11의 전환/전체 검사. 편집 전 실제 Engine R에 attempt-return과 unbounded-runs/drop-grants 각각의 실제 merged_commit 포함 원문을 확인한다. 완료: TestAttemptActivation은 새 판본 writer의 미확정/확정 미적용/적용 완료 자료를 고정 준비 fixture의 새 연결·reset/tick으로 읽고 다시 새 판본으로 연다. 기존 표에 capture의 empty_candidate/internal_error/상한 소진 merge_conflict를 넣어 capture 종료/요청 저장 틈·반복 중단에도 실제 source 보존·판단 유실/구현 우회/중복 없음과 복귀 뒤 새 실패 처리를 확인한다. 같은-attempt continuation·비소모는 새 요청/attempt가 아니다. continue/split/human·비교, 0→1 한 번·rollback·재시작·미선택/냉기동 보존·과거 소진 blocked도 검사한다. TestFreshAttempt는 첫 구현 무변경 submit→capture empty_candidate→해당 capture 부모의 판단→새 모델/대화·검사, 분할 자식→원 Task 통합, 사람 기한/답→판단→요청을 본다. source·fixture·merged C 대응을 제출하며 옛 바이너리 실행을 주장하지 않는다. 새 소비 writer를 여기서 처음 만들지 않는다. 허용 경로: core/engine/attempt_mode.go, core/engine/scheduler.go, core/engine/attempt_return, core/engine/contract_fresh_attempt_test.go, core/engine/attempt_activation_test.go, core/store/attempt_mode, docs/core/design/04-execution.md, docs/core/design/05-storage.md, docs/core/design/15-engine.md, docs/core/TESTS.md. touches: core/engine/attempt_mode.go, core/engine/scheduler.go, core/store/attempt_mode.go, docs/core/design/04-execution.md, docs/core/design/05-storage.md, docs/core/design/15-engine.md. deps: attempt-return, unbounded-runs/drop-grants. 소비 계약: 준비된 실패 source/판단/적용 우선 판독과 실제 실행의 no-grant/context_overflow 공통 실패 분류다. checks: []. §4.2·§4.4·§5.2–5.3·§15.2를 활성 상태 규칙으로 고친다. brief — 이유: 준비 판본이 설치되기 전에 생산하면 복귀가 자료를 잃는다. 결과: 실제 소모 source를 직전 판본도 처리하는 흐름을 켠다. 방법: 실행 포함 확인·일회 활성화·기존 계약 표의 판본 왕복 검사를 쓴다.

규칙: fresh-attempt 지정 절·DESIGN §3을 따른다. 생산은 준비 코드의 실제 Engine 포함 확인 뒤에만 켠다. 소비/공통 source 검증을 여기서 처음 만들지 않는다. capture 실패를 같은 기존 계약 표/판본 fixture에 넣고 source를 직전 성공 implement로 바꾸지 않는다. fixture/착륙본 대응·검사 원문과 TESTS.md를 남긴다. 전체 검사는 gate가 하며 운영 자료·예산 파일·gate 정의는 변경하지 않는다.

9번 계약 소비: 실제 context 초과는 drop-grants가 공통 소모 분류에 연결한 context_overflow를 사용한다. 새/과거 실패·한 번 처리·비소모/유효 continuation을 기존 표에서 확인하고 별도 실패 목록이나 예산 승인/토큰·시간·코드 예산을 재생성하지 않는다. 9번이 보존한 현재 MaxAttempts/retry는 이 Goal의 reopen-task/drop-attempt-limit 소유 순서로 제거한다. 완료된 attempt-advice의 drop-question 참조는 읽기 준비 결과이며 종료형 질문 제거 완료의 증거로 쓰지 않는다.

7. **`reopen-task` — 닫힌 Task 다시 열기를 별도 명령으로 남긴다** (약 260줄). 읽기: 이 설계 §0·§3·§6·§8–9, DESIGN §3·§4.2·§4.10·§5.3·§10.1·§10.4. 부족: 1-6의 닫힘 취소. 완료: TaskActions/TaskTransitions/TaskCommands 표로 closed만 ready/pending·attempt 0, run 없음·과거 selected closed·ready/blocked에서 닫힘의 선택 false·대상/프로젝트 세대 g+1·다른 Task 선택/세대·auto_start/최초 순서 유지·원자 note를 재Open 뒤 본다. 중복·동시 패자·소진·기록 실패는 rollback이다. TestTaskReopen은 wake/reset/선행 완료만으로 실행하지 않고 새 명시적 start 뒤에만 요청하며 stale start/판단은 무효, 다른 Task는 지속함을 본다. 공통 writer도 같은 선택 정리를 검사하며 범위 밖 restart는 유지한다. 허용 경로: core/graph/transition.go, core/graph/events_contract_test.go, core/store/actions.go, core/store/tasks.go, core/store/execution.go, core/store/contract_task_actions_test.go, core/store/contract_task_state_writer_test.go, core/store/contract_execution_commands_test.go, core/engine/contract_reopen_task_test.go, cmd/theora/main.go, cmd/theora/tasks.go, cmd/theora/tasks_contract_test.go, cmd/theora/seq_contract_test.go, cmd/theora/contracts_test.go, docs/core/design/04-execution.md, docs/core/design/05-storage.md, docs/core/design/10-cli.md, docs/core/OPERATOR-BRIEF.md, docs/core/TESTS.md, README.md. touches: core/graph/transition.go, core/store/actions.go, core/store/tasks.go, core/store/execution.go, cmd/theora/main.go, cmd/theora/tasks.go, docs/core/design/04-execution.md, docs/core/design/05-storage.md, docs/core/design/10-cli.md, docs/core/OPERATOR-BRIEF.md, README.md. deps: next-attempt. checks: []. §4.2·§4.10·§5.3·§10.1·§10.4와 관련 안내를 동기화한다. brief — 이유: closed도 저장된 실행 선택이 남을 수 있다. 결과: 미선택으로 열리고 새 start를 기다린다. 방법: 공통 transaction에 선택/세대/전이/기록을 함께 쓴다.

규칙: fresh-attempt 지정 절·DESIGN §3을 따른다. 선택 정리는 공통 writer에 두고 과거 selected closed·모든 허용 닫힘 취소를 처리하되 다른 Task·정상 실패 전이로 넓히지 않는다. 활성 표식/첫 순환을 초기화하지 않는다. 새 화면/버튼/번역 키는 없다. 전체 검사는 gate가 하며 운영 자료·예산 파일·gate 정의는 변경하지 않는다.

8. **`drop-attempt-limit` — attempt 횟수 설정과 전달을 걷어낸다** (삭제·수정 약 180줄). 읽기: 이 설계 §0·§2–4·§6·§8–9, DESIGN §3·§4.2·§4.4·§5.2·§11 머리 예제·§11.1·§11.3·§15.5. 부족: 1-1·1-6·1-10의 잔여 정리. 완료: ConfigParsing/SettingsReload 표로 max_attempts 잔존 파일이 unknown-key 경고 뒤 읽히고 다른 설정을 보존함을 본다. 공통 전이 검증·일반/비교 실패는 활성 계약을 유지한다. 비활성 횟수 분기를 지워도 초기 0은 엔진 활성화 뒤에만 admission하고, 저장된 1/사건을 직전 지원 fixture가 읽고 다시 새 판본으로 열어 중복 없이 잇는다. round·무진전·provider 대기는 유지한다. 허용 경로: core/config/config.go, core/config/contracts_test.go, core/config/files_contract_test.go, core/config/settings_contract_test.go, core/config/unknown_contract_test.go, core/engine/types.go, core/engine/attempt.go, core/engine/attempt_mode.go, core/engine/attempt_return, core/graph/transition.go, core/graph/events_contract_test.go, core/store/tasks.go, core/store/contract_task_state_writer_test.go, cmd/theora/run.go, cmd/theora/settings_reload_contract_test.go, docs/core/design/04-execution.md, docs/core/design/11-config.md, docs/core/TESTS.md, core/engine/limits.go. touches: core/config/config.go, core/engine/types.go, core/engine/attempt.go, core/engine/attempt_mode.go, core/graph/transition.go, core/store/tasks.go, cmd/theora/run.go, docs/core/design/04-execution.md, docs/core/design/11-config.md, core/engine/limits.go. deps: reopen-task. checks: []. §4.2·§4.4·§11 머리 예제·§11.3을 제자리 고친다. brief — 이유: 쓰지 않는 횟수 키/분기를 남기지 않는다. 결과: 횟수 상한 없는 실패 흐름과 실제 남는 round/무진전·구조·캐시 비용 경계를 쓴다. 방법: 기존 unknown-key 로드와 활성 초기화를 유지한다.

규칙: fresh-attempt 지정 절·DESIGN §3을 따른다. 횟수 설정/비활성 분기만 제거하고 직전 지원 판독기가 읽는 활성 열/값/사건은 남긴다. MaxFixRounds·provider·무진전·구조·캐시 비용을 유지한다. 코드 예산과 토큰/시간·승인 폐지는 unbounded-runs 소유이며 이미 제거된 기능/필드/파일을 복원하지 않는다. TESTS.md를 동기화하며 전체 검사는 gate가 한다. 운영 자료·예산 파일·gate 정의는 변경하지 않는다.

구조 분리 경로 갱신: 실제 소유 선언을 수정하는 `core/engine/limits.go`를 allowed/touches에 포함한다. 기존 파일에 남은 계약·상태·routing 책임의 경로는 유지한다. 결과·checks·deps·예산 정책은 바꾸지 않는다. 근거: feature-owned-files의 완료된 선언/쓰기 소유 분리와 path-audit-stage1·stage2의 실제 이동 심볼 대조.

실제 소유 경로: MaxAttempts 선언·설정 snapshot은 core/engine/limits.go와 기존 config/전달 경계에서 제거한다. 일반 failureEvent는 9번 drop-grants가 옮겨 보존한 기존 attempt 실패 소유점에서 횟수 전달만 걷는다. core/engine/line_budget.go와 제거된 예산 함수·파일을 다시 만들지 않는다. 등록 allowed/touches의 limits.go를 사용하며 남는 실패·같은-attempt continuation과 context_overflow 분류는 재사용한다.

