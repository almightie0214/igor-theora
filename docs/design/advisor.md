# 구현 중 판단과 지시를 한 경로로 모은다 (advisor)

구현자는 결정을 기록하고 계속 일하며 검토자(`advisor`)의 답·방향 지시·사람 답·tell을 한 영속 입력 경로로 받는다. 남겨 둔 막힘의 답만 조율자가 같은 경로에서 처리한다.

## 0. 결과

요청은 https://github.com/almightie0214/igor-theora/issues/945 의 6번 검토·초안이다. 사양 변경이므로 defect_of는 없다.

사용자 결정: 5번과 분리해 6번을 먼저 설계하고, 7번 전에는 받은편지함 질문+task tell 답변을 쓴다. 추가로 조율자 제거 전까지 남는 막힘에만 조율자 처리 예외를 둔다. 일반 지시·구현 중 답은 구현자로 직접 가며 예산/시도 상한 등 남아 있는 blocked의 사람 답만 조율자가 처리한다. 5번은 등록된 G-460 decide-and-record이며 실제 decision-record·scope-by-decision·asset-guidance 계약을 확인했다. 설정 항목명은 사용자가 제안한 **답변 대기 제한 시간**을 채택한다. 사람 답을 기다리는 경우에만 적용한다는 설명을 함께 둔다. 기본 20분과 기존 동작은 바꾸지 않는다.

착륙 뒤 결과:
1. 확정한 결정마다 reviewer 모델 사슬의 읽기 전용 자식 run이 ok 또는 redirect를 남긴다. 중간 diff 감독은 없다.
2. ask_reviewer는 요청 id를 바로 반환하고 구현자는 다른 일을 계속한다. 답은 다음 본 요청의 user message로 전달한다. 사람만 할 수 있는 일은 받은편지함에 남긴다.
3. 답·지시·tell은 Task 입력 순서 하나를 쓴다. 구현 run이 없으면 다음 구현 첫 요청에 전달하며 round·새 attempt·재시작에도 대화에 중복 추가하거나 유실하지 않는다. 기존 조율자 사람 넘김/한도 도달의 답은 같은 입력을 조율자가 재판단하여 Retry·BudgetGrant·등록 내용 수정 등 기존 동작으로 막힘을 해소하고 그 답은 다음 구현에도 전달한다.
4. wait_answer의 사람 답은 기본 20분(limits.human_wait)까지 슬롯을 유지한다. 기한 뒤 합류·정리를 마치고 paused/answer_wait로 자리를 놓는다. 답이 오면 실행 선택·선행·touches·슬롯 조건 아래 다음 빈자리를 일반 우선순위보다 먼저 얻되 다른 Task를 끊지 않는다.
5. user_stop·선택 해제·닫힘은 답으로 취소하지 않는다. 재시작은 질문·기한·attempt·round·worktree를 유지한다.
6. submit은 진행 중 검토자를 합류하고 미전달 지시를 전달한 뒤 수용한다. 구현자는 redirect를 근거와 함께 거절할 수 있고 최종 독립 검토자가 원 지시·응답·실패를 함께 본다.
7. 종료형 ask_user·needs_input 생성·Answer 전이·task answer 실행 경로를 제거한다. 과거 질문·답·tell의 원문·번호·이력 조회와 현행 입력 전달을 보존하되 과거 실행의 새 답 자동 변환·재개 보장을 추가하지 않는다. 다른 Goal이 소유한 정책 변경을 되돌리지 않는다 (§14).
8. 현재 판본의 정상 입력·기록 보존을 검증한다. 실패하면 기존 절차로 롤백하고 실제 증거에 따라 새 Goal로 보완한다. 이를 대비한 영구 마이그레이션·구버전 호환 코드는 남기지 않으며 구버전 재Open/새 쓰기·혼용·복귀 성공의 사전 증명을 남은 Task의 조건으로 두지 않는다 (§14).

확인: 검토 전 필수 자동 검사는 각 Task checks와 기존 theora.gate.json의 후보 gate다. 임시 DB/홈·scripted provider·가짜 시계·채널을 사용하고 저장 결과·재Open·경합을 확인한다. 전체 검사는 gate가 한다.

**등록 기준 실행 확인 — 실행 원문 포함:** 아래는 설계자가 이전에 직접 실행한 도구 결과이며 이번 수정에서 공식 명령 `["theora","log","theora-designer/designer","--run","14625","--raw"]`로 다시 조회했다(log 조회 exit 0). r3의 요약과 별도 대화 참조만으로는 검토 입력에 근거가 전달되지 않았으므로, 이제 argv·cwd·call_id·출력·exit를 이 절에 직접 싣는다. 검토자는 아래 본문 자체로 대조할 수 있으며 과거 출력 id를 자신의 read_output에서 조회할 수 있다고 가정하지 않는다. 이번 턴에는 검사를 재실행하지 않았다.

공통 cwd: `I:\project\igor-theora`.

검사 전 HEAD — argv `["git","rev-parse","HEAD"]`, call_id `call_80895616ae8344ffb8a10079159a1ddd`:
```text
909ca159f2d810d4a5267be901708fc2c5aa8136

[exit 0]
```

첫 검사 — argv `["go","test","./core/agent","./core/graph","./core/store","./core/engine","-count=1"]`, call_id `call_30cc7b6c5c2040369f142a112def5925`:
```text
ok  	github.com/almightie0214/igor-theora/core/agent	6.113s
ok  	github.com/almightie0214/igor-theora/core/graph	0.047s
ok  	github.com/almightie0214/igor-theora/core/store	17.104s
ok  	github.com/almightie0214/igor-theora/core/engine	90.767s

[exit 0]
```

둘째 검사 — argv `["go","test","./core/config","./cmd/theora","-run","^(TestConfigParsing|TestConsoleSettings|TestConsoleInbox)$","-count=1"]`, call_id `call_43ea2d85439044ff8a6c422fb916eeed`:
```text
ok  	github.com/almightie0214/igor-theora/core/config	0.529s
ok  	github.com/almightie0214/igor-theora/cmd/theora	78.744s

[exit 0]
```

검사 후 HEAD — argv `["git","rev-parse","HEAD"]`, call_id `call_9a70199dda454d9aab08aa4f7cc92f8d`:
```text
909ca159f2d810d4a5267be901708fc2c5aa8136

[exit 0]
```

今回 수정에서도 같은 cwd에서 `["git","branch","--show-current"]`는 아래 원문이었다.
```text
main

[exit 0]
```
저장 직전 다시 실행한 `["git","rev-parse","HEAD"]`의 원문:
```text
909ca159f2d810d4a5267be901708fc2c5aa8136

[exit 0]
```
따라서 기준 실행 전후와 이번 저장 직전 main HEAD는 같다. 이 근거는 checks의 기준 실행 확인이며 전체 gate나 아직 없는 후보/새 테스트의 통과 증거가 아니다. r2의 context canceled 실행은 중단 기록으로 남고 성공으로 소급 표시하지 않는다. 현재 추적 파일 변경은 없으며 `git status --short`에는 요청과 무관한 `?? benchmarks/frontier/`만 있다. 이 자료는 수정하거나 검사 근거로 쓰지 않았다.

착륙 뒤 운영 관찰은 운영자 담당·미실행이다. 현재 판본과 임시 프로젝트에서 정상 tell·Task 답 전달, blocked 사람 넘김→tell→재판단→선택된 구현 재개, answer_wait와 user_stop 경합, 설정 저장을 확인한다. 과거 UI/CLI 혼용과 복귀 판본의 새 쓰기 지원은 관찰·완료 조건이 아니며 실제 실패는 §14의 롤백·후속 Goal로 다룬다. 모양은 [UI 디자인 표준](../../docs/core/ui-design-standard.md), 동작은 [UI/UX 원칙](../../docs/core/uiux-principles.md)을 따르고 [REVIEW-PROTOCOL §8](../../docs/core/REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자)에 따라 1440×900·1024×768·390×844 × 라이트/다크를 캡처한다. 환경·실행 revision·입력/질문 id·원문·상태·미확인 항목을 .theora/evidence/advisor/에 남긴다. 실제 20분 수동 대기·IME를 검토 전 필수로 요구하지 않는다. 등록 준비 지적의 두 항목인 기준 검사와 설정 항목명 결정은 위와 같이 완료했고, 기준 실행 원문도 이번 검토 입력에 포함한다.

## 1. 부족한 것

이 절은 등록 당시의 문제 분해다. 완료 Task가 해결한 준비/전환 문제를 남은 question-cutover의 새 의무로 다시 적용하지 않는다. 현재 미완료 범위는 §14를 따른다.

1-1. 질문이 실행을 끝낸다(core/agent/finish.go:54–68). 종료형 질문의 비동기 대체와 마지막 제거가 필요하다. 담당: advisor-flow, drop-question.
1-2. Tell은 최신 run의 operator_message에 쓰고 run이 없으면 거부한다(core/store/maestro.go:20–44). events도 run_id가 필수다(core/store/schema.sql:51–55). 첫 run 전 입력과 기존 writer 연결이 필요하다. 담당: input-store, live-input.
1-3. Task 입력 hook은 없고 submit·lane·설계 대화 hook만 있다(core/agent/types.go:174–189). 담당: live-input.
1-4. parent_run은 있지만 advisor stage는 없다(core/store/schema.sql:36–50). 담당: advisor-run.
1-5. paused 이유 열이 없고(core/store/schema.sql:25–29), 현행 paused는 사용자 정지다(docs/core/design/04-execution.md:19–43). 일반 우선순위를 이어가기 여부보다 먼저 비교한다(core/engine/execution.go:67–82). 담당: pause-reason, answer-wait.
1-6. human_wait가 limits에 없다(core/config/config.go:83–94). 담당: human-setting.
1-7. 받은편지함 질문은 조율자의 blocked 넘김 뒤에만 보인다(cmd/theora/console_inbox.go:63–83). 담당: human-inbox.
1-8. 자동 조율자는 막힘 뒤 성공한 판단이 있으면 다시 열리지 않는다(core/engine/maestro.go:27–43). tell 트리거만 없애면 남는 blocked 답의 소비자가 없다. 담당: blocked-reply.
1-9. UI는 엔진과 별개로 살아 있고(docs/core/design/15-engine.md:139), 그 바이너리의 Store.Open으로 쓴다(cmd/theora/console_project_detail.go:123–132). 기존 event 쓰기를 새 표로 옮기기만 하면 성공한 구 tell이 유실된다. 담당: input-store, input-cutover.
1-10. 방향 감독 금지(docs/core/design/01-scope.md:17), needs_input/Answer 전이(docs/core/design/04-execution.md:34–45), 조율자의 answer 지시(roles/maestro/agent.md:22–33), 구현자의 ask_user 지시(docs/core/IMPLEMENTER-BRIEF.md:18,27), 필수 확인의 ask_user 안내(docs/core/design/14-checks.md:37)가 남는다. 범위 승인 문장도 docs/core/design/03-budgets.md:96–100, docs/core/REVIEW-PROTOCOL.md:57–59에 있다. 담당: advisor-run·input-cutover·question-guidance·drop-question. 경로 승인 정책 자체는 등록된 5번 소유이며 이 Goal이 중복 구현하지 않는다.

재사용: parent_run·reviewer 사슬·graph.Next/store writer·실행 선택·slot/touches·Clock/wake·캐시 비용 경계를 쓴다. docs/core/design/05-storage.md:194의 runs 재구성은 trigger/view 원문을 같은 transaction에서 복원하므로 입력 연결 trigger도 그 경계를 따른다. 위 인용은 이번 저장 전 다시 읽었다. Task 줄 수는 분할 추정이지 측정한 diff나 이슈의 줄 수 보장이 아니다.

## 2. 현재 선행·소유권·변경 경계

현재 등록된 완료 Task와 원래 deps는 보존한다. input-store·advisor-flow·input-cutover·question-guidance·drop-question·question-entry·decision-input이 제공한 현재 정상 기능은 재사용하며 그 당시 준비/활성화/복귀 검사를 다시 수행할 새 의무로 만들지 않는다. 완료 Task의 당시 순서와 계약은 §10·§12의 이력이다.

남은 question-cutover의 결과는 현행 비종료 입력 경로를 유지하며 종료형 질문 도구·공개 API·전용 경로를 제거하는 것이다. 과거 자료의 원문과 현재 이력 조회는 보존한다. 이미 제공된 최소 읽기·정상 소비 소유점을 재사용하며 이관·백필·marker·별도 호환 경로를 늘리지 않는다. 새 판본이 쓴 자료를 구버전으로 다시 열고 새 답까지 쓰는 자동 호환을 자료 보존에서 추론하지 않는다.

현재 실행에 실제로 필요한 선행 포함 판단은 기존 Engine revision·switch_on_merge 경계를 사용한다. 직전 설치/자동 복귀 대상의 수집·고정 지원 판본 제공·후보 산출물의 구판 소비/새 쓰기 교차 검사는 question-cutover의 선행·제출·완료 조건에서 제외한다. 실패하면 기존 롤백과 실제 실패 증거의 새 Goal로 대응한다. 사용자 원문과 구체적 코드·검증 경계는 §14가 정한다.

## 3. 현행 입력 저장의 한 경계

Task별 task_inputs 한 표는 입력 id·kind(tell/advisor_answer/redirect/human_answer)·본문·생성 시각·원천 event seq/결정/질문·작성 run·구현 전달 run·조율자 처리 run을 저장한다. 첫 run 전 입력 때문에 필요하며 events의 run 외래키를 완화하거나 가짜 run을 만들지 않는다. Task별 순서는 입력 id이고 개수/보존 기간 상한은 두지 않는다.

시작한 Task의 새 Tell도 기존 operator_message event를 원문으로 쓰고, events INSERT trigger가 같은 transaction에서 task_inputs에 연결한다. source_event는 unique다. 새 writer가 event와 큐를 각각 쓰지 않는다. 현행 판본의 정상 연결·재Open이 같은 원자 저장 경계를 사용한다. 구버전 Open이 이 정의를 바꾸는 상황의 새 지원 코드를 요구하지 않는다. 첫 run 전 tell만 활성 판본 writer가 Task 큐에 직접 쓴다. 비활성 준비 기간에는 미시작 tell의 기존 거부 의미를 유지한다.

완료된 input-store/input-cutover가 설치한 입력 연결·처리 위치·활성 상태는 현재 자료로 보존한다. 남은 Task는 새 설치 이관·백필·과거 처리 위치 재계산을 추가하지 않는다. 현재 writer의 원자 저장·중복 방지·실패 rollback을 유지하며 원문 event를 UPDATE/DELETE하지 않는다. 구버전 늦은 쓰기를 수용할 영구 전환 코드를 추가하는 요구는 §14에 따라 제외한다.

자식 결과와 답 입력 생성은 한 transaction이고 같은 원천 요청을 중복 게시하지 않는다. agent는 첫/다음 본 요청 앞에 미전달 입력을 user message로 넣는다. 요청 event와 구현 전달 표시는 한 transaction이며 실패면 송신하지 않는다. 요청 저장 뒤 송신 전 중단은 복원 대화의 기존 메시지를 사용한다. 대화 append 한 번의 약속이지 provider/외부 효과의 정확히 한 번 실행 보장은 아니다. Refresh·compaction delta는 전달로 세지 않는다.

provider/도구를 입력 도착으로 취소하지 않는다. 자식은 부모 Conversation/Sink를 쓰지 않는다. gate/review/merge 중에는 다음 구현까지 보관하고 tell 때문에 수정 round를 강제하지 않는다. 구현 없이 done이면 기록만 남기고 다시 열지 않는다. submit 수용 직전 미전달 입력이 있으면 비종료로 한 턴 더 돌린다. 수용 뒤 입력은 다음 구현에 남긴다.

## 4. 남는 막힘의 한시 소비

활성 입력의 조율자 대상은 closed가 아닌 기존 blocked 막힘으로 한정한다. 구현 중 질문·answer_wait·일반 대기 지시를 조율자에게 보내지 않는다. 현재 막힘의 사람 넘김/한도 사건과 입력 id를 연결해 공통 큐에서 재판단을 시작한다. 성공한 옛 판단 때문에 새 답을 가리지 않으며 같은 입력을 동시에 둘이 처리하지 않는다. 조율자 자동 판단·한 tell 실패 횟수·권한은 기존 정책을 유지한다.

조율자 packet에 입력 id·사람 답·현재 막힘·원래 Goal/Task·필요 이력을 넣는다. Retry/BudgetGrant/UpdateGoal/Close 등 기존 action을 쓰고 도구의 상태·권한 검증은 유지한다. 조율자의 질문 Answer는 제거한다. 사양 수정이 필요하면 등록본을 먼저 바꾸고 이유를 남긴 뒤 Retry나 해당 grant를 한다. tell 자체가 승인·예산 증가·새 결과를 허락하지 않는다.

조율자 처리 표시는 구현 전달 표시와 별개다. 처리 성공/상태 action과 입력 id 연결을 같은 transaction으로 남겨 재시작에서 같은 답의 action을 반복하지 않는다. 실행 전 중단은 같은 입력으로 재판단하고 성공 action 뒤 종료 기록 전 중단은 저장한 action으로 완결한다. 처리한 답은 다음 구현에도 한 번 전달하여 결정 내용이 사라지지 않게 한다. grant는 같은 attempt, Retry는 기존 새 시도 의미를 따른다. 실행 선택을 켜지 않고 done/closed를 열지 않는다. 중간에 막힘 원인이 바뀌었으면 옛 질문의 답을 새 원인의 승인으로 쓰지 않고 일반 구현 입력으로 남긴다.

## 5. advisor와 결정·질문

advisor는 reviewer 사슬을 쓰는 읽기 전용 역할이며 별도 모델 설정 행은 없다. 표시에는 기존 검토자 역할명을 쓴다. roles/advisor/agent.md·tools.md에 자기 책임·위키 읽기·기존 계약 출처/길이를 두고 reviewer/cause 계약을 복제하지 않는다. 도구는 read_file/list_dir/search/read_output과 종료 submit_advice다. diff 중간 감시·쓰기·명령·Task 분할/Goal 변경 권한은 없다.

예약 자식의 stage advisor와 parent_run=원천 구현 run으로 저장하고 같은 소유자 요청은 확정 순으로 처리하되 부모는 계속한다. 별도 Task 슬롯이 아니다. 원래 사용자 요청이 담긴 Goal 설계·Task spec·적용 DESIGN·결정/질문·관련 답을 입력으로 준다. 결정은 ok 또는 공백 아닌 redirect instruction, 질문은 상황 요약+해결 방법 또는 사람이 해야 할 일+이유다. 빈 값·틀린 요청 id·판정 종류가 맞지 않는 제출은 같은 자식에서 보완한다.

모델/인증/backoff는 reviewer 사슬, 비교는 고정 reviewer 사슬을 쓴다. stage는 schema와 재구성 SQL에 함께 추가하고 사용량은 reviewer 계열에 귀속한다. 부모 정지·교체·종료는 취소/합류와 행 종료를 마친다. reset은 열린 자식을 interrupted로 닫고 미확정 요청만 다시 처리한다. 확정 결과는 재판정하지 않고 누락된 입력 연결만 완결한다. 판정 실패를 ok로 바꾸거나 조율자에게 우회하지 않으며 오류 입력과 최종 검토 자료로 남긴다.

submit은 진행 중 요청을 합류하고 새 답/redirect가 있으면 다음 턴을 거친다. 미답 사람 질문은 wait_answer와 같은 대기다. redirect는 finding/승인이 아니며 구현자가 반영하거나 관련 record_decision에 거절 근거를 남길 수 있다. 원 지시·응답·오류를 최종 reviewer packet에 함께 준다. lane은 기존처럼 질문·사람 대기 없이 부모에게 보고한다. 5번 lane 결정은 같은 확인 경계와 lane 종료 합류를 쓰고 닫힌 lane의 지시는 원천을 밝혀 부모에게 전달한다.

## 6. 대기·화면·기존 질문

tasks.pause_reason은 user_stop/answer_wait, paused 아니면 빈 값이다. graph.Next와 store writer가 상태·이유·대기 기록을 함께 소유한다. 기존 paused는 user_stop으로 읽고 새 열 없는 읽기 전용 연결은 쓰지 않고 기본 이유로 읽는다. 구 실행 선택 writer의 stop도 저장된 선택/세대를 확인하여 answer_wait 자동 시작을 막는다.

wait_answer는 도착한 입력을 바로 돌려주거나 남은 요청을 기다리며 요청이 없으면 오류다. 검토자 실행만 남으면 사람 기한을 쓰지 않는다. 사람 답만 남고 도구·lane·검토자가 합류한 때 wait id/시작/기한을 저장한다. 기본 20분은 이슈의 값이고 limits.human_wait는 양수 duration이며 새 대기의 값을 고정한다. 재시작/반복 wait가 기한을 늘리지 않는다. 기한 뒤 구현을 답 대기 반환으로 닫고 정리 후 paused/answer_wait로 슬롯을 반환한다. 실패나 새 attempt로 세지 않는다.

답 저장·질문 해소·wake를 연결한다. answer_wait의 답 도착 입력 순으로 일반 우선순위 앞에 두되 선택·선행·touches·provider·슬롯을 통과해야 실제 dispatch한다. 그전까지 paused이며 우선권은 dispatch에서만 소비한다. 답/기한/stop 경합에서 최신 선택/이유를 다시 확인하며 user_stop·선택 해제·닫힘을 답으로 풀지 않는다. 냉기동의 비운 선택도 켜지 않는다. 기존 TTL/비용 예산 캐시 유지와 Clock/wake를 쓰고 polling을 더하지 않는다.

human_question은 질문 seq 사건 키로 받은편지함에 보이고 running/answer_wait라도 조율자 넘김을 요구하지 않는다. 질문·이유·출처를 읽고 Task 상세로 간다. dismiss는 상태를 안 바꾼다. 상세의 기존 작성란은 paused·대기·gate/review/merge에도 tell을 제공하며 받은편지함 별도 입력란은 없다. 미답 advisor 사람 질문이 여럿이면 가장 작은 seq에 연결하고 연결 대상을 표시한다. 없고 기존 blocked 사건이면 §4, 그 밖은 일반 지시다. 출처가 다른 동명 Task에 붙이지 않는다.

실행 설정의 항목명은 **답변 대기 제한 시간**이다. 사람 답 대기에만 적용된다는 설명을 둔다. 기본 20m의 양수 duration이고 상한이나 0=무한 의미는 추가하지 않는다. 기존 자동 저장·초안/포커스 유지·오류/409·다른 값 보존을 따른다. 언어 영역은 설정 settings, 질문/대기 notice·detail이다.

기존 needs_input 원문·번호·답 기록과 현재 이력 조회를 보존한다. 현재 기능에 필요한 기존 최소 판독은 재사용하되 과거 질문을 새 입력으로 자동 변환하거나 구 실행을 자동 재개할 영구 코드를 요구하지 않는다. 실제 이어가기 실패는 §14의 후속 Goal로 다룬다.

## 7. 활성 계약의 전체 소유 범위

5번 scope-by-decision이 DESIGN §3.5의 경로 제출 정책을, asset-guidance가 구현자·검토자·원인 판정·조율자·하네스·두 브리프·REVIEW-PROTOCOL의 범위 승인 가정을 바꾼다. 이 Goal은 그 뒤 질문/답 도구와 사람 판단 통로만 바꾸며 경로 사전 승인을 되살리지 않는다.

question-guidance는 roles/maestro/agent.md의 answer/needs_input 지시까지 포함한다. roles/implementer의 agent/theora/tools·roles/reviewer/agent.md·roles/tools.md·roles/designer/skills/draft.md와 docs/core/IMPLEMENTER-BRIEF.md·OPERATOR-BRIEF.md·REVIEW-PROTOCOL.md·DESIGN §3.5/§3.6의 잔여 질문 참조·§12.1/§12.2/§12.4/§12.6·§14.3를 함께 대조한다. 사용자 소유 판단과 필수 확인 불가/시점 모순은 ask_reviewer, 답뿐이면 wait_answer로 맞춘다. 필수 확인의 면제나 사후 이동은 허용하지 않는다. 원인 판정/검토자의 읽기 전용 제한과 과거 도구 이름의 이력 표시는 유지한다. 실제 스키마·실행 R/C 관측·문서 의미를 독립 검토자가 대조하고 단순 문자열 부재 검사를 추가하지 않는다.

마지막 question-cutover가 ask_user 노출/종료·needs_input 생성·Answer 전이·task answer 및 /task/answer·질문 전용 재진입을 제거한다. §4의 공통 큐 기반 조율자 blocked 소비는 제거하지 않는다. 한도 승인·provider·round·캐시·5번 범위 판단은 유지한다.

## 8. 검증과 지적 대응

r1 지적 1은 blocked-reply의 공통 큐 소비·원자 action·구현 전달 분리와 blocked→tell→재판단/재개 검사로, 지적 2는 input-store의 event 원자 연결/백필과 input-cutover의 준비 판본 전환으로, 지적 3은 5번 실제 소유권/선행과 question-guidance의 문서 범위로 대응했으며 r2 검토에서 해결 판정을 받았다.

r2 등록 준비 지적 중 설정 항목명은 사용자 제안으로 확정했다. 기준 검사 실행 확인은 r3에 요약만 넣어 독립 확인이 불가능했고 r3 지적 1로 남았다. 원인은 설계자가 실행을 확인한 사실과 검토자가 읽을 수 있는 원문 전달을 같게 취급한 데 있다. 이번 판본은 §0에 공식 log로 조회한 두 실행의 정확한 argv·cwd·call_id·출력 원문·exit와 실행 전후 HEAD 원문, 이번 저장 직전 HEAD 원문을 직접 포함한다. 따라서 별도 대화나 검토자에게 없는 출력 저장소 접근을 요구하지 않는다. 검사를 새로 돌렸다고 주장하지 않고 기존 성공 실행을 조회해 전달했다. 중단을 성공으로 바꾸거나 확인 조건을 삭제해 면제하지 않는다. 동작·Task 경계·deps는 유지하며 증거 전달만 보완했다. §1-5의 우선순위 설명은 이번에 읽은 현재 코드에 맞게 사실 표현만 바로잡았다.

현재 정상 동작이 없으면 실패하는 검사만 둔다. 저장은 실제 임시 DB·현행 writer의 서로 다른 연결·재Open, 실행은 scripted provider/가짜 시계/채널, UI는 기존 Go/DOM 경계다. 구 writer의 Open/새 쓰기·복귀 판본 교차 검사는 남은 Task의 요구가 아니다 (§14). 새 실제 프로세스·sleep·polling·모양 단언은 없다. 후보 gate가 checks를 후보 revision에 묶고 미실행/중단은 통과로 쓰지 않는다. 누적 원인 수정이 결과를 바꾸면 구현하지 않고 결정권자에게 올린다.

## 9. 제외

5번 결정/개발 보조물 구현, 7번 전용 사람 대화·answer_task·푸시/category 제한, 10번 새 실패 정책·모델 교체/분할, 13번 결정 화면은 제외한다. 조율자 전체 제거·예산 폐지·Telegram/승인 명령 제거를 중복 구현하지 않는다. 새 패키지/외부 의존·일반 기능 플래그 체계·새 실행 계약 번호·임의 구 바이너리 수동 다운그레이드·운영 자료 직접 변경도 제외한다.

## 10. Task

아래 완료 Task의 정의·추정·checks는 당시 이력으로 보존한다. 남은 question-cutover·goal-review의 현행 범위와 우선 조건은 §14이며 과거 준비/복귀 지원 문장은 현재 의무가 아니다.

기존 9개 id는 유지하고 blocked-reply·input-cutover·question-guidance를 추가한 12개 Task다. 모든 Task는 이 설계의 지정 절·§8–§10과 DESIGN §3을 읽고 바꾸는 정본 절을 같은 Task에서 현행 동작/이유로 고친다. 경로 접두는 같은 기능의 production/테스트에 한정한다. 전체 검사는 gate가 한다. goal-review는 엔진이 덧붙인다.

1. **input-store — 입력과 구 event 쓰기를 함께 저장한다** (~290줄). 읽기: §2·§3, DESIGN §3·§5.1–§5.4·§15.6. 부족: 1-2·1-9. 완료: TestTaskInputStorage에서 run 전 입력·원천 unique·구 writer의 별도 열린 연결/재Open 쓰기·백필과 새 쓰기 경합·trigger/백필 실패 rollback·이미 처리한/미소비 구 기록을 검사한다. run_control.task_inputs_active=0과 큐/trigger를 준비하고 생산자 의미는 유지한다. 허용: core/store/schema.sql, core/store/store.go, core/store/task_input, docs/core/design/05-storage.md, docs/core/TESTS.md. touches: core/store/schema.sql, core/store/store.go, core/store/task_input.go, docs/core/design/05-storage.md. deps: decide-and-record/asset-guidance, simplify-exec-control/goal-review. checks: [["go","test","./core/agent","./core/graph","./core/store","./core/engine","-count=1"]].

brief — 이유: 구 writer 성공 뒤 유실을 막는다. 결과: 원문 event와 입력 큐가 원자 연결된다. 방법: store trigger·원천 unique·잠금 아래 백필을 쓴다.

2. **live-input — 지시를 다음 구현 턴에 전달한다** (~280줄). 읽기: §2·§3, DESIGN §3·§5.3·§7.2·§7.7·§10.4·§12.4. 부족: 1-2·1-3. 완료: TestTaskInputDelivery에서 실행 중/첫 run 전/paused/gate/review/merge/새 attempt 입력 순서·요청 전후 중단·요청/소비 rollback·저장 실패 무송신을 검사한다. 준비 비트 0은 기존 동작, 1은 직접 전달이다. 기존 blocked tell은 다음 Task 준비 전 제거하지 않는다. 허용: core/agent/types.go, core/agent/loop.go, core/agent/task_input, core/engine/stages.go, core/engine/task_input, core/store/maestro.go, core/store/task_input, core/store/contract_task_actions_test.go, docs/core/design/05-storage.md, docs/core/design/07-agent.md, docs/core/design/10-cli.md, docs/core/TESTS.md. touches: core/agent/types.go, core/agent/loop.go, core/agent/task_input.go, core/engine/stages.go, core/engine/task_input.go, core/store/maestro.go, core/store/task_input.go, docs/core/design/05-storage.md, docs/core/design/07-agent.md, docs/core/design/10-cli.md. deps: input-store. checks: [["go","test","./core/agent","./core/graph","./core/store","./core/engine","-count=1"]].

brief — 이유: 일반 지시가 조율자로 돌아간다. 결과: 다음 구현 요청에 한 번 추가된다. 방법: 본 요청과 전달 표시를 같은 transaction으로 묶는다.

3. **blocked-reply — 남은 막힘의 답을 조율자가 처리한다** (~220줄). 읽기: §3·§4, DESIGN §3·§4.2·§5.3·§12.4. 부족: 1-8. 완료: TestBlockedInput에서 review_rejected 막힘/사람 넘김/조율자 한도→tell→재판단→Retry 또는 grant→선택된 구현의 답 수신, action 전/후 중단·늦은 답/원인 변경·선택 해제·닫힘·중복 wake를 검사한다. TestMaestro의 일반 tell 경유 기대만 바꾼다. 허용: core/engine/maestro.go, core/engine/maestro_tell.go, core/engine/maestro_packet.go, core/engine/maestro_actions.go, core/engine/blocked_input, core/engine/contract_maestro_test.go, core/store/task_input, core/store/maestro_actions.go, core/store/actions.go, core/store/budget.go, core/store/goal_update.go, docs/core/design/04-execution.md, docs/core/design/05-storage.md, docs/core/design/12-roles.md, docs/core/TESTS.md. touches: core/engine/maestro.go, core/engine/maestro_tell.go, core/engine/maestro_packet.go, core/engine/maestro_actions.go, core/engine/blocked_input.go, core/store/task_input.go, core/store/maestro_actions.go, core/store/actions.go, core/store/budget.go, core/store/goal_update.go, docs/core/design/04-execution.md, docs/core/design/05-storage.md, docs/core/design/12-roles.md. deps: live-input. checks: [["go","test","./core/agent","./core/graph","./core/store","./core/engine","-count=1"]].

brief — 이유: 다음 구현이 없는 blocked 답도 소비해야 한다. 결과: 남은 막힘만 조율자가 풀고 답은 구현에도 남는다. 방법: 같은 큐의 조율자 처리와 구현 전달을 구별한다.

4. **advisor-run — 결정·질문을 자식 검토로 판단한다** (~300줄). 읽기: §5, DESIGN §3·§1.2·§4.3-2·§5.1·§7.3·§7.7·§12.1. 부족: 1-4·1-10 감독 원칙. 완료: TestAdvisorRun·TestRoleTools·TestRoleFiles에서 판정 종류/거부 입력·비교 reviewer 사슬·자식 id/사용량·부모 취소/합류·결과 저장 뒤 중단을 검사한다. 생산자는 준비 상태다. 허용: core/agent/loop.go, core/agent/types.go, core/agent/schema.go, core/agent/maestro.go, core/agent/skills.go, core/agent/advisor, core/agent/contract_role_files_test.go, core/agent/contract_role_tools_test.go, core/engine/advisor, core/engine/stages.go, core/engine/compare.go, core/engine/provider.go, core/store/schema.sql, core/store/runs_rebuild.go, core/store/runs.go, core/store/attempt_ledger.go, roles/advisor/, docs/core/design/01-scope.md, docs/core/design/04-execution.md, docs/core/design/05-storage.md, docs/core/design/07-agent.md, docs/core/design/12-roles.md, docs/core/TESTS.md. touches: core/agent/loop.go, core/agent/types.go, core/agent/schema.go, core/agent/maestro.go, core/agent/skills.go, core/agent/advisor.go, core/engine/advisor.go, core/engine/advisor_packet.go, core/engine/stages.go, core/engine/compare.go, core/engine/provider.go, core/store/schema.sql, core/store/runs_rebuild.go, core/store/runs.go, core/store/attempt_ledger.go, roles/advisor/agent.md, roles/advisor/tools.md, docs/core/design/01-scope.md, docs/core/design/04-execution.md, docs/core/design/05-storage.md, docs/core/design/07-agent.md, docs/core/design/12-roles.md. deps: input-store. checks: [["go","test","./core/agent","./core/graph","./core/store","./core/engine","-count=1"]].

brief — 이유: 구현 중 판단의 자식 소유가 필요하다. 결과: 읽기 전용 판단이 부모와 병행한다. 방법: parent_run·reviewer 사슬·자기 역할 계약을 쓴다.

5. **pause-reason — 일시정지의 이유를 분리한다** (~250줄). 읽기: §6, DESIGN §3·§4.2·§4.10·§5.1·§5.3. 부족: 1-5 상태. 완료: TestTaskTransitions·TestTaskStateWriter·TestTaskPauseReason에서 이유별 전이·기존 paused·열 없는 읽기 전용 DB·동시 Open·구 선택 writer stop·답 경합을 검사한다. 허용: core/graph/model.go, core/graph/transition.go, core/graph/contracts_test.go, core/store/schema.sql, core/store/pause_reason, core/store/store.go, core/store/tasks.go, core/store/read.go, core/store/console.go, core/store/execution.go, core/store/contract_task_state_writer_test.go, docs/core/design/04-execution.md, docs/core/design/05-storage.md, docs/core/TESTS.md. touches: core/graph/model.go, core/graph/transition.go, core/store/schema.sql, core/store/pause_reason.go, core/store/store.go, core/store/tasks.go, core/store/read.go, core/store/console.go, core/store/execution.go, docs/core/design/04-execution.md, docs/core/design/05-storage.md. deps: input-store. checks: [["go","test","./core/agent","./core/graph","./core/store","./core/engine","-count=1"]].

brief — 이유: 답 대기가 사용자 정지와 섞이면 안 된다. 결과: 답이 user_stop을 풀지 않는다. 방법: graph 전이와 store 이유 저장을 결합한다.

6. **human-setting — 사람 답 대기 시간을 설정한다** (~180줄). 읽기: §6, DESIGN §3·§11.1·§11.3·§18.9, UI 표준 §3·§5, UI/UX 원칙 §5·§8. 부족: 1-6. 완료: TestConfigParsing·TestConsoleSettings에서 기본 20m·양수 duration/실패 입력·자동 저장/실패/409·다른 값/초안 보존을 검사한다. 항목명은 답변 대기 제한 시간이고 사람 답에만 적용된다는 설명을 둔다. 영역은 settings다. 허용: core/config/config.go, core/config/limits.go, core/config/contracts_test.go, core/config/settings_contract_test.go, core/engine/types.go, cmd/theora/run.go, cmd/theora/console_settings.go, cmd/theora/console_write.go, cmd/theora/console_write_contract_test.go, cmd/theora/console_route_settings_test.mjs, cmd/theora/console/console.js.d/34-settings.js, cmd/theora/console/console.js.d/56-settings-save.js, cmd/theora/console/views.js.d/36-compare.js, core/lang/, docs/core/design/11-config.md, docs/core/design/18-console.md, docs/core/TESTS.md. touches: core/config/config.go, core/config/limits.go, core/engine/types.go, cmd/theora/run.go, cmd/theora/console_settings.go, cmd/theora/console_write.go, cmd/theora/console/console.js.d/34-settings.js, cmd/theora/console/console.js.d/56-settings-save.js, cmd/theora/console/views.js.d/36-compare.js, core/lang/en/settings.json, core/lang/ja/settings.json, core/lang/zh-Hans/settings.json, core/lang/zh-Hant/settings.json, docs/core/design/11-config.md, docs/core/design/18-console.md. deps: input-store. checks: [["go","test","./core/config","./cmd/theora","-run","^(TestConfigParsing|TestConsoleSettings|TestConsoleInbox)$","-count=1"]].

brief — 이유: 사람 대기 정책을 설정할 곳이 없다. 결과: 양수 시간을 저장해 새 대기에 적용한다. 방법: 기존 limits와 자동 저장 폼을 확장한다.

7. **answer-wait — 사람 답 대기 뒤 자리를 내준다** (~300줄). 읽기: §3·§5·§6, DESIGN §3·§4.2·§4.3-2·§4.5–§4.7·§7.2·§15.3·§15.4. 부족: 1-5 실행. 완료: TestHumanAnswerWait·TestTaskStop·TestRestart에서 기한 전 점유/합류 뒤 반납·검토자 대기 구별·답/stop/기한 경합·재시작 기한·답 후보 선취/조건 차단·중복 dispatch를 검사한다. 허용: core/agent/types.go, core/agent/answer_wait, core/engine/answer_wait, core/engine/types.go, core/engine/attempt.go, core/engine/scheduler.go, core/engine/execution.go, core/engine/task_stop.go, core/engine/reset.go, core/engine/restart.go, core/engine/cache_refresh.go, core/engine/advisor, core/engine/contract_task_stop_test.go, core/engine/contract_restart_test.go, core/store/pause_reason, core/store/task_input, docs/core/design/04-execution.md, docs/core/design/07-agent.md, docs/core/design/15-engine.md, docs/core/TESTS.md. touches: core/agent/types.go, core/agent/answer_wait.go, core/engine/answer_wait.go, core/engine/types.go, core/engine/attempt.go, core/engine/scheduler.go, core/engine/execution.go, core/engine/task_stop.go, core/engine/reset.go, core/engine/restart.go, core/engine/cache_refresh.go, core/engine/advisor.go, core/store/pause_reason.go, core/store/task_input.go, docs/core/design/04-execution.md, docs/core/design/07-agent.md, docs/core/design/15-engine.md. deps: live-input, advisor-run, pause-reason, human-setting, no-preempt/vacant-slots. checks: [["go","test","./core/agent","./core/graph","./core/store","./core/engine","-count=1"]].

brief — 이유: 답뿐인 대기가 슬롯을 붙잡는다. 결과: 기한 뒤 놓고 답이 온 Task가 다음 빈자리를 먼저 얻는다. 방법: 합류·Clock wake·graph·admission을 쓴다.

8. **human-inbox — 받은편지함 질문을 지시로 답한다** (~220줄). 읽기: §4·§6, DESIGN §3·§18.2·§18.5·§18.6·§19.1–§19.3, UI 표준 §3·§5, UI/UX 원칙 §5·§7·§10. 부족: 1-7. 완료: TestConsoleInbox·TestHumanQuestionInput에서 running/paused 질문·출처별 id·dismiss 비전이·상세 이동·질문/기존 blocked/일반 tell 연결·user_stop 뒤 저장을 검사한다. 영역은 notice·detail이다. 허용: core/store/human_question, core/store/task_input, cmd/theora/console_inbox.go, cmd/theora/console_snapshot.go, cmd/theora/console_inbox_contract_test.go, cmd/theora/console_inbox_dismiss_contract_test.go, cmd/theora/console/console.js.d/24-inbox.js, cmd/theora/console/console.js.d/50-detail.js, cmd/theora/console/views.js.d/16-board.js, core/lang/, docs/core/design/18-console.md, docs/core/design/19-notify.md, docs/core/TESTS.md. touches: core/store/human_question.go, core/store/task_input.go, cmd/theora/console_inbox.go, cmd/theora/console_snapshot.go, cmd/theora/console/console.js.d/24-inbox.js, cmd/theora/console/console.js.d/50-detail.js, cmd/theora/console/views.js.d/16-board.js, core/lang/en/notice.json, core/lang/ja/notice.json, core/lang/zh-Hans/notice.json, core/lang/zh-Hant/notice.json, core/lang/en/detail.json, core/lang/ja/detail.json, core/lang/zh-Hans/detail.json, core/lang/zh-Hant/detail.json, docs/core/design/18-console.md, docs/core/design/19-notify.md. deps: answer-wait, telegram-to-push/goal-review. checks: [["go","test","./core/agent","./core/graph","./core/store","./core/engine","-count=1"],["go","test","./core/config","./cmd/theora","-run","^(TestConfigParsing|TestConsoleSettings|TestConsoleInbox)$","-count=1"]].

brief — 이유: blocked 아닌 질문에도 답 길이 필요하다. 결과: 받은편지함에서 상세 tell로 답한다. 방법: 출처·사건 키·기존 작성란을 재사용한다.

9. **advisor-flow — 결정과 질문을 구현 흐름에 연결한다** (~280줄). 읽기: §2–§6, DESIGN §3·§4.3-2·§7.2·§7.3·§7.7·§12.2·§12.3. 부족: 1-1 대체·1-4 연결. 완료: TestAdvisorFlow에서 D seq 확정/요청 연결 중단·ask_reviewer 뒤 다른 작업·지연 답·wait/submit 합류·redirect 응답/최종 검토 입력·lane 합류를 검사한다. 비트 0/1의 생산자 선택도 확인한다. 허용: core/agent/types.go, core/agent/schema.go, core/agent/maestro.go, core/agent/loop.go, core/agent/finish.go, core/agent/advisor, core/agent/answer_wait, core/agent/packet.go, core/engine/decision_advisor, core/engine/advisor, core/engine/decisions.go, core/engine/task_input, core/engine/stages.go, core/engine/lanes.go, core/store/decisions.go, core/store/human_question, core/store/task_input, docs/core/design/04-execution.md, docs/core/design/07-agent.md, docs/core/design/12-roles.md, docs/core/TESTS.md. touches: core/agent/types.go, core/agent/schema.go, core/agent/maestro.go, core/agent/loop.go, core/agent/finish.go, core/agent/advisor.go, core/agent/answer_wait.go, core/agent/packet.go, core/engine/decision_advisor.go, core/engine/advisor.go, core/engine/advisor_packet.go, core/engine/decisions.go, core/engine/task_input.go, core/engine/stages.go, core/engine/lanes.go, core/store/decisions.go, core/store/human_question.go, core/store/task_input.go, docs/core/design/04-execution.md, docs/core/design/07-agent.md, docs/core/design/12-roles.md. deps: human-inbox, blocked-reply. checks: [["go","test","./core/agent","./core/graph","./core/store","./core/engine","-count=1"]].

brief — 이유: 준비 부품을 실제 결정/질문에 연결해야 한다. 결과: 결정과 질문이 같은 입력으로 돌아온다. 방법: 5번 확정 event와 기존 submit·lane 합류를 쓴다.

10. **input-cutover — 준비된 입력 경로를 활성화한다** (~130줄). 읽기: §2·§3, DESIGN §3·§5.1–§5.3·§15.2·§15.4·§15.6. 부족: 1-9 전환. 편집 전 실제 실행 R에 직접 선행 advisor-flow C 포함을 확인한다. 없으면 전환 코드를 진행하지 않는다. 완료: TestInputCutover에서 준비 기간 원래 동작·활성화와 구 writer 동시 쓰기·준비 판본 소비자로 복귀·새/구 연결 재Open·phase transaction 실패·미소비/소진 기록 구별을 임시 DB로 확인한다. 실행 R/C 확인 원문도 제출한다. 허용: core/engine/input_cutover, core/engine/scheduler.go, core/engine/reset.go, core/store/task_input, core/store/store.go, docs/core/design/01-scope.md, docs/core/design/04-execution.md, docs/core/design/05-storage.md, docs/core/design/12-roles.md, docs/core/design/15-engine.md, docs/core/TESTS.md. touches: core/engine/input_cutover.go, core/engine/scheduler.go, core/engine/reset.go, core/store/task_input.go, core/store/store.go, docs/core/design/01-scope.md, docs/core/design/04-execution.md, docs/core/design/05-storage.md, docs/core/design/12-roles.md, docs/core/design/15-engine.md. deps: advisor-flow. checks: [["go","test","./core/agent","./core/graph","./core/store","./core/engine","-count=1"]].

brief — 이유: 엔진·UI·복귀 판본은 동시에 바뀌지 않는다. 결과: 지원 준비 판본 뒤에만 새 의미를 켠다. 방법: 실제 실행 포함 확인과 store의 원자 활성화를 쓴다.

11. **question-guidance — 활성 질문 도구에 계약을 맞춘다** (production 추가 없음). 읽기: §2·§7, DESIGN §3·§7.3·§12.1·§12.2·§12.4·§12.6·§14.3·§15.4. 부족: 1-10 활성 지시. 편집 전 실제 실행 R에 input-cutover C 포함을 확인한다. 완료: TestRoleFiles·TestRoleInstructions와 독립 검토에서 실제 가용 스키마·R/C 원문·§7의 모든 직접 소비 문장을 대조한다. 새 글자 부재 검사는 만들지 않는다. 허용: roles/implementer/agent.md, roles/implementer/theora.md, roles/implementer/tools.md, roles/reviewer/agent.md, roles/maestro/agent.md, roles/tools.md, roles/designer/skills/draft.md, core/agent/contract_role_files_test.go, core/agent/contract_role_instructions_test.go, docs/core/IMPLEMENTER-BRIEF.md, docs/core/OPERATOR-BRIEF.md, docs/core/REVIEW-PROTOCOL.md, docs/core/design/03-budgets.md, docs/core/design/07-agent.md, docs/core/design/12-roles.md, docs/core/design/14-checks.md. touches: roles/implementer/agent.md, roles/implementer/theora.md, roles/implementer/tools.md, roles/reviewer/agent.md, roles/maestro/agent.md, roles/tools.md, roles/designer/skills/draft.md, docs/core/IMPLEMENTER-BRIEF.md, docs/core/OPERATOR-BRIEF.md, docs/core/REVIEW-PROTOCOL.md, docs/core/design/03-budgets.md, docs/core/design/07-agent.md, docs/core/design/12-roles.md, docs/core/design/14-checks.md. deps: input-cutover. checks: [["go","test","./core/agent","./core/graph","./core/store","./core/engine","-count=1"]].

brief — 이유: 없는 도구를 활성 계약이 요구하면 안 된다. 결과: 모든 직접 지시와 필수 확인 경로가 같은 도구를 쓴다. 방법: 실행 포함 확인 뒤 5번 범위 정책을 유지하며 질문 문장만 맞춘다.

12. **drop-question — 저장 질문 읽기 지원 판본을 준비한다** (~200줄). 원래 사용자 결과인 종료형 질문 제거·열린 질문/답 보존·직전 판본 복귀 후 소비를 유지한다. 읽기: docs/design/advisor.md §2–§7·§11, DESIGN §3·§4.2·§4.4·§4.7·§5.3·§7.3·§15.4·§18.6.
원인: 기존 설계는 새 입력 경로의 준비만 앞세우고, 마지막 Task에서 바꾸는 저장 질문 표현과 답 연결을 직전 실행/복귀 판본의 소비자가 읽는 준비를 빠뜨렸다. 같은 Task의 후보 코드로 이미 실행 중인 직전 바이너리를 고칠 수 없다.
결과: 후속 question-cutover가 만들 저장 질문·답·전환 표식의 표현을 읽고 답을 소비할 지원을 먼저 갖춘다. 질문 목록/답 연결, 구현 입력 전달, answer_wait 재개와 남는 조율자 blocked 답 소비의 같은 원인을 함께 고친다. 저장 표현·소유자는 기존 events/task_inputs를 재사용한다. 새 저장 정본·일반 호환 계층을 추가하지 않는다.
이 단계는 생산자 전환·기존 저장 질문의 실제 이관·종료형 질문 코드 제거를 하지 않는다. 현재 사용 중인 질문/답 경로와 선택·기한·attempt·round·worktree, 닫힌 Task 및 원문 이력은 유지한다. 기존 attempt의 후보 변경은 보존하되 제거/이관 부분은 후속 단계가 소유하며 이 단계 제출물에는 준비 코드만 남긴다.
완료: TestStoredQuestionReader에서 실제 임시 DB와 서로 다른 연결로 후속이 쓰는 열린/답한/닫힌 질문 표현·구 writer tell·동시 답/stop·재Open·준비 판본의 구현 및 남는 blocked 답 소비를 검증한다. TestStoredQuestion과 공유할 저장 표현/fixture를 같은 소유 지점에서 유지한다. 이번 준비만 설치돼도 기존 동작이 가동되어야 한다. switch_on_merge=true로 엔진 교체 경계를 만든다. gate·독립 리뷰 PASS와 엔진 병합을 거친다. 전체 검사는 gate가 한다. checks는 기존 drop-question의 두 명령을 유지한다.
허용 경로는 원 drop-question의 경로와 등록 카드에 추가한 읽기/답 소비 소유 경로다. 추가 이유는 저장 질문·답의 읽기·연결·재개와 실제 교체 경계를 같은 원인에서 수정하기 위해서다. 필요한 추가 경로는 record_decision에 이유를 기록한다. 예산·권한·독립 검토·기존 단언을 약화하지 않는다.
허용: core/agent/finish.go, core/agent/loop.go, core/agent/schema.go, core/agent/maestro.go, core/agent/types.go, core/agent/packet.go, core/agent/contract_agent_loop_test.go, core/agent/contract_role_tools_test.go, core/engine/answer.go, core/engine/attempt.go, core/engine/inherit.go, core/engine/restart.go, core/engine/reset.go, core/engine/maestro_actions.go, core/engine/maestro_packet.go, core/engine/contract_answer_cache_test.go, core/engine/contract_inherit_answer_test.go, core/engine/stored_question_test.go, core/graph/model.go, core/graph/transition.go, core/graph/contracts_test.go, core/store/actions.go, core/store/tasks.go, core/store/runs.go, core/store/retro_waits.go, core/store/stored_question, core/store/store.go, core/store/contract_task_actions_test.go, cmd/theora/main.go, cmd/theora/tasks.go, cmd/theora/ui.go, cmd/theora/console_api.go, cmd/theora/console_project_detail.go, cmd/theora/contracts_test.go, cmd/theora/ui_contract_test.go, docs/core/design/04-execution.md, docs/core/design/05-storage.md, docs/core/design/07-agent.md, docs/core/design/10-cli.md, docs/core/design/18-console.md, docs/core/TESTS.md, core/store/human_question, core/store/task_input, core/engine/task_input, core/engine/answer_wait, docs/core/design/15-engine.md.
touches: core/store/human_question.go, core/store/task_input.go, core/store/stored_question.go, core/engine/task_input.go, core/engine/answer_wait.go, core/engine/maestro_packet.go, docs/core/design/04-execution.md, docs/core/design/05-storage.md, docs/core/design/15-engine.md.
deps: free-commands/goal-review, question-guidance. checks: [["go","test","./core/agent","./core/graph","./core/store","./core/engine","-count=1"],["go","test","./core/config","./cmd/theora","-run","^(TestConfigParsing|TestConsoleSettings|TestConsoleInbox)$","-count=1"]].

**question-cutover — 현행 입력 경로를 유지하고 종료형 질문 경로를 제거한다**

읽기: advisor 설계 §0·§2–§7·§11·§14, DESIGN §3·§4.2·§4.4·§4.7·§5.3·§7.3·§10.1·§10.4·§15.2·§18.6·§18.11과 IMPLEMENTER-BRIEF. 완료된 question-entry/기존 준비 Task는 당시 증거로 읽고 그 복귀 검증을 현재 의무로 다시 적용하지 않는다.

사용자 원문: “그럼 T-1383 일단 멈추고 내 원래 의도대로 사양부터 바로잡아. 실패하면 롤백하고 새 Goal로 대응하는 거지, 그걸 대비한 영구 마이그레이션·호환 코드를 남기는 게 아니야.” 후속 원문: “응. 아무리 생각해도 이상해.  이 태스크가 이렇게 오래 걸려야 할 게 아니란 말이지. 경계를 확실하게 잡고 새로 가져가는게 좋겠어.” 정본은 설계 §14다. 과거 입력·검토자 답·결정에 남은 “복귀 보장 유지” 해석보다 이 현재 사용자 결정이 우선한다.

원인: 일회 마이그레이션 영구 탑재 반대와 실패 후 롤백·후속 수리 방침을 전달하면서 에이전트가 복귀 보장의 사전 충족을 계속 요구했다. 이 요구가 구버전 재Open 뒤 새 답 쓰기·신구 writer 혼용까지 영구 지원해야 한다는 후보/검증 확대로 이어졌다. 이번 사양은 그 방향을 바로잡으며 새 실패 정책이나 사용자 원문 전달 시스템까지 구현하지 않는다.

결과와 포함 범위:
1. 현재 비종료 ask_reviewer·wait_answer·tell·Task 대화 답과 공통 입력 큐·현재 정상 실행을 유지하면서 ask_user 종료·새 needs_input 생산·공개 Answer 전이·task answer CLI·/task/answer 및 그 전용 실행 경로를 제거한다.
2. 저장된 runs/events/task_inputs의 원문·번호·연결과 현재 이력 조회를 보존한다. 필요한 기존 최소 판독을 재사용하고 설치/Open/reset에서 이관·백필·marker·가짜 기한·원시 상태 변환을 새로 만들지 않는다. 과거 기록 보존을 과거 질문에 대한 새 답 자동 변환·구 실행 자동 재개의 영구 보장으로 확대하지 않는다.
3. 기존 후보를 통째로 유지·완성하는 전제를 버리고 현재 통합 head와 이 사양으로 필요한 변경만 다시 산정한다. 구버전 새 쓰기 지원을 위해 추가한 stored_question_answer/rawQuestionInputSQL, 구 Open을 피하는 분리 trigger와 교차 판본 writer 도구/검사를 재검토하여 이 요구에만 필요한 부분을 제거한다. 현재 정상 기능과 공유하는 코드는 실제 현재 호출·원자성·오류 경계를 확인하여 그 기능을 유지하는 최소 경계로 정리한다. 이전 수정에서 파생된 같은 원인의 테스트 준비·문서도 함께 정리한다.

제외: 일회 실패를 사전에 대비하는 영구 마이그레이션·호환 코드/별도 경로/전용 trigger·표식·활성 비트·백필·일회 도구, 고정 이전 판본의 Open/재Open/새 Tell/대화 답/dispatch 교차 검사, 새 엔진·구 UI/CLI 혼용 유지, 지원 직전 설치/자동 복귀 대상 관측·준비 판본 제공을 완료 조건으로 요구하는 것. “무이관”, “원자 접수”, “정상 입력 경계”라는 이름으로 이 지원을 되살리지 않는다. 사용자 원문 접수 시스템 수리·예산/한도·조율자 제거·부모 실패 정책은 별도 책임이다.

실패 대응: 실제 업데이트·사용 실패가 발생하면 기존 절차로 롤백하고, 실제 revision·증상·원문 증거를 근거로 새 수정 Goal에서 부족한 부분을 수리한다. 기존 replace-Goal 등 정상 경계를 재사용하고 이 Task에 실패 대비 기능을 추가하지 않는다. 프로그램 롤백을 DB 변경 취소로 가정하거나 자료 삭제·운영 DB 직접 수정을 허용하지 않는다. 아직 없는 실패의 해결·구버전 지원을 미리 필수로 만들지 않는다.

완료 조건:
- 현행 단일 판본의 실제 정상 writer→입력 저장/답 연결→dispatch/본 요청→재시작 흐름에서 원문·소유 Task·단일 전달·user_stop/미선택/닫힘과 원자 rollback/실패 전파를 기존 소유 계약 표로 확인한다. 과거 자료의 원문·번호·이력 조회는 유지하고 종료형 공개 경로가 제거됐는지 실제 도구/CLI/API 계약과 대조한다.
- 현재 기능에 필요한 코드만 남았는지 후보의 추가 production·테스트·개발 자산을 처음 요청과 대조한다. 과거 전환/복귀 시나리오만을 위해 생긴 영구 코드·조건은 남기지 않는다. 해당 지원 제거에 딸린 fixture/문서만 수정하고 현행 기능의 실패 단언·타 Goal 완료 변경을 되돌리지 않는다.
- 직전 리뷰 F1은 구버전 재Open/신구 혼용 지원을 필수로 한 근거를 §14로 대체하여 처리한다. 재현 사실은 보존하되 그 이유만으로 영구 수리를 요구하지 않는다. 현재 판본에서도 발생하는 별도 결함은 실제 입력·공통 원인을 입증한다. F2의 문서·코드 일치는 유지한다. 독립 리뷰에는 사용자 원문과 현재 §14, 각 이전 지적의 처리 근거를 함께 준다.
- 기존 checks는 Task 카드 그대로 유지한다. 전체 검사는 gate가 한다. gate·독립 리뷰 PASS·엔진 병합을 우회하지 않는다. 이전 후보의 통과·실패를 새 범위의 검증으로 소급하지 않는다.

allowed·touches·deps·checks는 등록 카드의 기존 목록을 유지한다. 같은 원인의 필수 경로 확장은 실제 이유를 record_decision에 기록하되 복귀/호환 지원을 다시 도입할 근거로 사용하지 않는다. 완료된 drop-question·question-entry·decision-input 등 Task의 정의·commit·통과 기록은 바꾸지 않는다.

현재 T-1383의 user_stop·실행 미선택과 기존 attempt/round/worktree/후보/events/inputs를 보존한다. 이번 정정은 사양 변경이며 구현 완료·실제 롤백 성공·새 실행·재개 승인이 아니다. 사용자가 후속 실행을 지시하기 전에는 시작·Retry·강제 reset·후보 폐기를 하지 않는다.


allowed: core/agent/finish.go, core/agent/loop.go, core/agent/schema.go, core/agent/maestro.go, core/agent/types.go, core/agent/packet.go, core/agent/contract_agent_loop_test.go, core/agent/contract_role_tools_test.go, core/engine/answer.go, core/engine/attempt.go, core/engine/inherit.go, core/engine/restart.go, core/engine/reset.go, core/engine/maestro_actions.go, core/engine/maestro_packet.go, core/engine/contract_answer_cache_test.go, core/engine/contract_inherit_answer_test.go, core/engine/stored_question_test.go, core/graph/model.go, core/graph/transition.go, core/graph/contracts_test.go, core/store/actions.go, core/store/tasks.go, core/store/runs.go, core/store/retro_waits.go, core/store/stored_question, core/store/store.go, core/store/contract_task_actions_test.go, cmd/theora/main.go, cmd/theora/tasks.go, cmd/theora/ui.go, cmd/theora/console_api.go, cmd/theora/console_project_detail.go, cmd/theora/contracts_test.go, cmd/theora/ui_contract_test.go, docs/core/design/04-execution.md, docs/core/design/05-storage.md, docs/core/design/07-agent.md, docs/core/design/10-cli.md, docs/core/design/18-console.md, docs/core/TESTS.md, core/store/human_question, core/store/task_input, core/store/maestro.go, core/store/task_chat, core/store/design_chats.go, core/store/contract_task_chat, core/engine/task_input, core/engine/task_chat, core/engine/answer_wait, core/engine/contract_task_chat, core/agent/task_answer, cmd/theora/console_design.go, cmd/theora/console_design_answers, docs/core/design/15-engine.md, docs/core/design/20-design-chat.md

touches: core/agent/finish.go, core/agent/loop.go, core/agent/schema.go, core/agent/maestro.go, core/agent/types.go, core/agent/packet.go, core/engine/answer.go, core/engine/attempt.go, core/engine/inherit.go, core/engine/restart.go, core/engine/reset.go, core/engine/maestro_actions.go, core/engine/maestro_packet.go, core/graph/model.go, core/graph/transition.go, core/store/actions.go, core/store/tasks.go, core/store/runs.go, core/store/retro_waits.go, core/store/stored_question.go, core/store/store.go, cmd/theora/main.go, cmd/theora/tasks.go, cmd/theora/ui.go, cmd/theora/console_api.go, cmd/theora/console_project_detail.go, docs/core/design/04-execution.md, docs/core/design/05-storage.md, docs/core/design/07-agent.md, docs/core/design/10-cli.md, docs/core/design/18-console.md, core/store/human_question.go, core/store/task_input.go, core/store/maestro.go, core/store/task_chat_answer.go, core/engine/task_input.go, core/engine/answer_wait.go, docs/core/design/15-engine.md, docs/core/design/20-design-chat.md

deps: advisor/drop-question. checks: [["go", "test", "./core/agent", "./core/graph", "./core/store", "./core/engine", "-count=1"], ["go", "test", "./core/config", "./cmd/theora", "-run", "^(TestConfigParsing|TestConsoleSettings|TestConsoleInbox)$", "-count=1"]]

실제 실행 판본 경계: `advisor-flow`, `input-cutover`의 Task 카드에 switch_on_merge=true를 둔다. 후속 Task의 원래 R/C 실행 포함 확인 및 관측 원문 제출 의무를 유지하고 소스 HEAD·선행 done만으로 대신하지 않는다. 결과·완료 조건·검사·권한·선행 순서는 유지한다.

## 공통 gate 수리 선행
사용자의 막힌 Task 확인·대응 요청에 따라 -trimpath의 도구체인 루트 누락은 별도 policy-toolchain/policy-root Task에서 고친다. 이 선행이 done된 통합 head에서 기존 후보 변경을 보존해 재시도한다. 원래 제품 범위·단언·gate·독립 리뷰는 유지한다. advisor/question-guidance, usage-analysis/quota-analysis, usage-analysis/usage-surface는 이 선행을 소비한다.


## 11. 남은 질문 정리의 현재 방법

현재 비종료 질문/입력 기능을 유지하고 종료형 공개 생산·전용 실행 경로를 제거한다. 원문·번호·이력 조회는 보존하고 필요한 기존 판독을 재사용한다. 영구 이관·호환 처리를 새로 만들거나 전환/복귀 시나리오만을 위해 유지하지 않는다. 기존 후보에서 그런 목적으로 추가한 부분은 현재 정상 기능과의 공유 관계를 확인하여 제거한다. 현재 기능의 저장·전달·오류·중단 의미는 유지한다.

실제 실패 시 기존 절차로 롤백하고 그 증거로 새 Goal에서 수리한다. 구버전 재Open 후 새 쓰기·준비 판본 복귀 소비·신구 혼용의 사전 보장은 완료 조건이 아니다. 상세 경계·사용자 원문·리뷰 처리와 중지 상태는 §14를 따른다.

완료된 drop-question의 정의·commit·검증과 현재 Task의 후보·attempt·round·worktree·과거 기록은 보존한다. 이번 정정으로 과거 구현 결과를 성공/실패로 다시 쓰거나 별도 실행을 시작하지 않는다.

## 전체안과 함께 확인할 Goal

상위 결과와 책임 분할은 https://github.com/almightie0214/igor-theora/issues/945 이다. 2026-10-30 사용자는 완료 작업과 기존 Goal id를 보존하고 남은 사양·선행을 공동 수정하며, 등록 때 함께 확인할 Goal을 명시하도록 지시했다. 이 단락은 실행 선행을 추가하지 않는다.

책임: simplify-landing=upstream 착륙, simplify-exec-control=실행 선택, no-preempt=빈자리 배정, free-commands=Task 명령 승인 제거, telegram-to-push=알림 전송·구독·journal, decide-and-record=결정/개발 자산 기록, advisor=구현 중 판단·입력·대기, escalate-chat=사람 답 대화 접수, unbounded-runs=토큰/시간·규모 예산 폐지와 Jev 비용 정책, fresh-attempt=실패 뒤 모델/대화·분할·attempt 정책, decision-view=결정 조회·표시, remove-coordinator=남은 조율자 제거, operator-handbook=사람 규칙·등록 설계 문맥.

같이 확인할 현재 Goal id: simplify-landing, simplify-exec-control, no-preempt, free-commands, telegram-to-push, decide-and-record, advisor, escalate-chat, unbounded-runs, fresh-attempt, decision-view, remove-coordinator, operator-handbook.

완료 Task는 당시 계약의 착륙 증거로 읽으며 정의·commit·검증을 바꾸지 않는다. 예산 보존 같은 중간 계약을 전체안보다 우선시하여 뒤의 제거 Goal을 막지 않는다. 후속이 실제 소비하는 계약만 deps로 둔다. 단순한 파일 겹침·등록 순서·문맥 묶음은 deps가 아니다. 원본 fresh-perspective/no-run-limits/drop-maestro/operator-brief는 닫힌 역사이며 활성 대체 Goal로 작업을 중복 등록하지 않는다.

related_goals 지원 코드가 착륙하면 이 명시 목록 중 자기 자신을 뺀 id를 각 미완료 Goal의 관련 문맥으로 저장한다. 완료 Goal의 필드는 수정하지 않는다. 그 전에도 이 전체 책임표를 읽고 사양을 공동 대조한다.


## 12. 완료된 question-entry의 실행 재진입 수리 이력

이 절은 완료된 question-entry의 당시 계약과 증거를 보존한다. 과거 직전 판본 복귀/교차검사·진행 순서는 현재 question-cutover의 의무가 아니며 §14가 이를 대체한다. 완료 Task의 정의와 통과 기록은 바꾸지 않는다.

사용자의 T-1383 대응 요청에 따라 기존 결과와 round 보존 보장을 유지하며 소비 수리를 종료형 생산자 제거보다 먼저 제공한다. 원인은 저장 형식 읽기 준비와 실행 재진입 준비를 동일하게 본 가정이다. 이미 완료된 drop-question은 당시 기록대로 두고 정의·commit·통과 판정을 바꾸지 않는다.

**question-entry — 저장 질문 답의 같은 round 재진입을 먼저 수리한다**

읽기: advisor 설계 §0·§2·§11·§12, DESIGN §3·§4.2·§4.3·§4.7·§15.4와 IMPLEMENTER-BRIEF. 사용자의 최초 결과는 기존 질문과 답·실행 신원을 보존하며 종료형 질문 경로를 제거하는 것이다. 2026-10-30 사용자의 T-1383 대응 요청에 따라 완료 조건을 낮추지 않고 필요한 소비 수리를 먼저 제공한다.

원인: 저장 질문/답을 읽는 준비와 정상 실행 재진입의 준비를 동일시했다. 현재 answer.go:answeredImplement/answeredNeedsInput은 raw needs_input의 implement 원천만 선택하고 restart_stages.go:storedMergeEntry는 marker가 있는 merge만 처리한다. 따라서 marker 없는 merge의 operator_answer+Ready 또는 그 뒤 implement 중단 이력이 정상 Ready/reset 진입에서 prepare로 떨어져 round 2가 1로 바뀔 수 있다. 같은 원천 선택·순서·대화 연결 원인을 정상 Ready와 reset, 첫 요청 전/후 반복 중단에서 함께 고친다. 보고된 고정 직전 판본 fixture의 실패와 실제 운영 실패는 구별한다.

범위: 종료형 생산자·공개 API와 현재 writer를 유지한 채 기존 raw implement/merge 질문의 정상 답을 소비하는 최소 읽기·재진입 수리만 한다. 실제 원천 run/event, 같은 attempt/round, worktree와 본 요청 답의 한 번 전달을 유지한다. 질문 merge run을 구현 대화의 continued_from으로 쓰지 않고 실제 같은-round implement 사이 연결과 merge 질문 원천을 구별한다. 같은 원인의 진입 선택·순서 검사·요청 조립 경계를 함께 대조하고 기존 함수에 통합한다. 원천을 확인할 수 없는 일반 기록의 prepare 경로를 무조건 없애지 않는다. 새 이관/백필/marker/활성 비트/별도 호환 계층, run/event 재작성, round 숫자 덮어쓰기, 전달 전 delivered 표시는 금지한다. 운영 DB·자격·설정은 검사하거나 변경하지 않는다. 예산 제거·정책 변경과 종료형 질문 제거는 이 Task가 맡지 않는다. 기존 question-cutover worktree·후보·attempt·round를 건드리지 않고 독립 Task worktree에서 구현한다.

완료: 기존 TestStoredQuestionReader·TestAnswerContinuation·TestRestart 계약 표를 확장한다. marker를 미리 심지 않은 raw implement/merge, 특히 round 2에 정상 writer로 commit된 operator_answer+Ready를 임시 DB에서 정상 Ready dispatch→실제 본 요청 저장→재Open/reset까지 실행한다. 첫 요청 전/후 중단과 반복 재시작에서 실제 source 신원·attempt·round·worktree·답 원문과 중복 없는 전달을 확인한다. 다른 Task/attempt/round 답과 잘못 연결하지 않고 user_stop·미선택·닫힘을 답으로 풀지 않으며 오류/rollback을 보존한다. 함수 하나만 직접 호출한 결과로 전체 dispatch를 대신하지 않는다. 기존 생산자/질문/답 경로와 일반 prepare도 계속 가동되어야 한다. 기존 cutover 후보 코드로 이전 소비자를 대신하거나 검사 단언을 삭제하지 않는다. 합성 cutpoint와 실제 후보 writer 산출물 검사는 구별한다. 이 Task의 새 소비 판본 검증과 question-cutover의 실제 후보 저장 산출물 복귀 검증은 서로 대체하지 않는다.

switch_on_merge=true. 엔진 gate·독립 리뷰 PASS·병합·실제 실행 포함 뒤에만 question-cutover의 전환을 허용한다. 독립 리뷰에는 사용자 최초 결과와 위 원인·형제 경로를 함께 준다. 전체 검사는 gate가 한다. checks: []. 허용 경로와 touches는 등록 필드와 아래 설계 §12의 목록을 따른다. 필요한 범위 확장은 이유를 record_decision에 남긴다.

allowed: core/engine/answer.go, core/engine/restart.go, core/engine/restart_order.go, core/engine/restart_stages.go, core/engine/restart_runs.go, core/engine/reset.go, core/engine/inherit.go, core/engine/task_input.go, core/engine/contract_answer_cache_test.go, core/engine/contract_restart_test.go, core/engine/contract_restart_stages_test.go, core/engine/contract_inherit_answer_test.go, core/engine/stored_question_test.go, core/engine/stored_question, docs/core/design/04-execution.md, docs/core/design/15-engine.md, docs/core/TESTS.md

touches: core/engine/answer.go, core/engine/restart_stages.go, core/engine/contract_answer_cache_test.go, core/engine/stored_question_test.go, docs/core/design/04-execution.md, docs/core/design/15-engine.md, docs/core/TESTS.md

deps: advisor/drop-question. checks: []. switch_on_merge: true.

현재 question-cutover는 사용자 stop으로 중지 상태를 유지한다. 위 완료 Task의 제공 사실만으로 재개하지 않는다. 기존 후보·attempt·round·worktree·이력과 자동 goal-review deps는 유지하고 §14의 정정 사양만 정상 goal update로 반영한다. 과거 복귀 판본 확인·정상 tell 해제로 대기를 풀라는 절차를 현재 재개 지시로 사용하지 않는다.

## 13. 결정 참조의 질문 답과 입력 거부 수리

사용자 요청 원문: “그 오류의 원인을 해결하는 태스크를 하나 넣자.” 앞선 요청은 T-1383 반복 오류의 도입 경위와 전체 개선 완료 뒤 소멸 여부를 조사하는 것이었다. 이번 추가는 그 원인을 하나의 구현 Task로 고치도록 한 등록 지시다. 결정-view 기능 완료 뒤에도 참조 생산·입력·오류 경계 수리가 필요하며, decision-view 설계의 현재 책임 경계대로 advisor가 소유한다. 완료된 decision-sources/producers/history와 모든 기존 advisor Task의 정의·검증·후보를 보존한다. 기존 question-cutover의 실행을 중단하거나 deps·상태·선택을 원시 변경하지 않는다. 최종 goal-review는 엔진의 새 Task 포함 규칙을 따른다.

직접 확인한 부족: core/store/decision_links.go:76–102는 질문 검토자 answer를 입력 출처에서 제외한다. core/store/decision_links_test.go:338은 이를 명시 거부한다. core/store/task_input_delivery.go:61–74는 그 판독 결과로 모델 입력의 D 표기를 정한다. core/agent/decision.go:41–44 및 advisor.go:53–56은 콜백의 의미 거부도 치명 오류로 반환한다. 두 실제 실패 run17528/17530의 입력365/391과 원 질문932347/933970은 원 D932200/933821을 명시했지만 공통 판독은 둘 다 0이었다. 기존 예외 처리가 아닌 이 공통 경계를 수정한다.

결정: 명시 D에 연결된 정상 질문의 검토자 answer도 정확한 원천 검증 아래 후속 판단 입력으로 인정하며, 호출자가 수정할 수 있는 참조 거부는 비종료로 전달한다. 사람만 할 수 있는 승인과 실제 저장/게시/취소 오류는 유지한다. 이 원인 수리의 선택은 화면·비용·권한 확대나 모든 question 답의 추론 연결을 허용하지 않는다.

상위 전체안은 기존 문맥표의 issue945와 13개 관련 Goal이다. decision-view는 완료된 조회/명시 참조 공급, decide-and-record는 완료된 결정 writer 공급, advisor는 현행 생산·입력·대기 계약을 소유한다. fresh-attempt의 새 실패 처리·unbounded-runs의 한도 제거·remove-coordinator의 역할 제거와 겹치는 책임을 구현하지 않는다. 관련 등록본과 남은 Task28개를 대조했으며 이 공통 참조/비종료 수리를 공급하는 미완료 Task는 없다. 새 Task는 그 공백만 담당한다.

제외: T-1383의 역사 질문 무이관·직전 판본 검증 자체, 예산/한도 정책, 새 retry·실패 판단·역할/설정/표/열/worker, 운영 DB/events/자격 수정, 과거 실패를 성공으로 변경, UI 개발, 사용자에게 동일한 부모 자료 재요청. 추가 인가·환경·사람 수동 검증은 요구하지 않는다. 구현 완료는 임시 fixture·후보 gate·독립 리뷰·엔진 병합으로 판단하고 실제 실행 포함은 기존 Engine revision 관측으로 별도 확인한다.

### 13.1 추가 Task

**decision-input — 결정 참조의 질문 답과 입력 거부를 바로잡는다** (production 약 200줄, 최대 약 300줄 안의 원인 수리).

읽기: advisor 설계 §0·§2·§13, decision-view 설계 §2·§6의 완료된 공급 계약, DESIGN §3·§5.3–§5.4·§7.3·§7.7·§12.2·§15.4와 IMPLEMENTER-BRIEF. 사용자의 최초 요청은 T-1383의 반복 오류가 기존인지 이번 개선에서 생겼는지와 개선 완료 후 사라지는지 확인하는 것이었고, 이번 요청 원문은 “그 오류의 원인을 해결하는 태스크를 하나 넣자.”이다.

원인: decision-view/decision-sources는 D의 판정 지시와 연결 질문을 거친 사람 답만 source_input으로 인정한다. 그러나 ask_reviewer(source_decision=D)의 정상 질문에 대한 검토자 answer도 구현자가 받은 확정 입력이며, 이를 후속 판단의 출처로 쓰려 하면 decisionInputSourceSQL이 question의 advisor_answer를 제외한다. 실제 입력365/D932200 및 입력391/D933821의 원천 질문에는 D가 명시돼 있고 답이 전달됐지만 source_input 판독은 0이다. 동시에 store의 의미 검증 거부를 실제 저장 장애와 같은 error로 콜백→agent에 전파해 구현자가 오류를 읽고 바로잡기 전에 internal_error로 실행 전체가 끝난다. 도구 안내·입력 투영은 이 차이를 일관되게 드러내지 않는다. T-1383 run17528·17530이 같은 원인으로 실패했다. 기존 결정/질문 기록·검토자 결과 writer·공통 입력 투영과 참조 판독을 재사용하여 원인을 고치며 입력 번호별 예외를 만들지 않는다.

결과와 범위:
1. 같은 Task의 실제 원 D에 명시 연결된 advisor_question → 정확한 advisor_request(kind=question, id, body, parent) → 확정된 해당 자식의 검토자 answer → 실제 advisor_result 원천 event와 전달된 task_input으로 이어지는 출처를 확인하면 후속 record_decision의 source_decision/source_input으로 인정한다. 새 표·열·이관·백필·추론 연결 없이 기존 원천 사슬을 판독한다. 숫자 request_id만으로 D를 추정하지 않는다. 입력의 source_decision 열이 NULL이어도 질문 note의 명시 D와 실제 자식/결과/입력 신원을 검증해 연결한다. 기존 D 판정 지시·연결 질문의 사람 답과 함께 공통 판독·입력 투영·과거 이력 조회가 같은 판정을 쓰고, 부모/lane/이전 attempt의 기존 소유 계약을 유지한다. 일반 tell·무참조 질문·다른 D/Task·미전달 답·위조 종류/본문/부모/원천·실패/미확정 자식은 성공 연결하지 않는다. answer를 사람 승인으로 승격하지 않는다.
2. 잘못된 참조·소유 불일치·허용되지 않는 입력처럼 호출자가 바로잡을 수 있는 의미 검증 거부를 식별 가능하게 보존해 record_decision과 ask_reviewer의 같은 참조 소유 경로에서 비종료 tool_error로 돌려준다. 거부 시 결정·질문·advisor 자식·입력·게시 파일에 부분 쓰기가 없어야 하고 구현자는 같은 run/attempt/round/worktree와 대화를 유지한 채 설명을 읽고 올바른 호출을 할 수 있어야 한다. 실제 DB/SQL·취소·파일 게시·검토자 요청 저장 실패는 기존 오류·중단/실패 의미를 유지한다. 오류 문자열 비교, 모든 오류 삼키기, 자동 재시도·참조 자동 삭제·임의 D 선택으로 통과시키지 않는다. 이미 commit한 기록의 게시/연결 실패를 입력 거부로 바꾸지 않으며 기존 멱등·rollback을 유지한다.
3. 도구 schema 설명·구현자 계약·DESIGN을 같은 경계로 정리한다. source_decision은 실제 D, source_input은 그 D에 대해 정상 생산·전달된 입력이며 원천 연결이 없는 입력을 추측하지 않도록 한다. 과거 거부의 테스트를 전부 완화하지 않고 명시 연결된 검토자 question answer만 새 긍정 계약으로 바꾼다. 현재 T-1383의 후보·attempt·round·worktree·과거 events/inputs를 재작성하거나 초기화하지 않는다. 등록·구현이 이미 반복 실행을 수리했다고 주장하지 않는다.

완료 조건과 검증:
- 기존 TestDecisionSources·TestTaskInputDelivery·TestDecisionHistory 표에서 정상 writer의 명시 D 질문과 검토자 answer 입력을 실제 생산·전달한 뒤 후속 D 기록, 정본 참조·입력 본문 D/id·이력 응답 연결·재Open·멱등과 원 D/질문/답 불변을 확인한다. 같은 의미의 부모/lane·이전 attempt 경로를 기존 소유 계약에 맞춰 대조한다. 무참조 질문·다른 D/Task·미전달 입력·잘못된 종류/본문/부모/원천과 rollback은 계속 거부·불변을 단언한다. 실제 과거 기록은 읽기 근거로만 쓰며 운영 DB/자격에 테스트하지 않는다.
- 기존 TestDecisionRecord·TestAdvisorFlow·TestDecisionProducers 표의 실제 agent/engine loop에서 정상 writer가 만든 질문 답으로 후속 판단을 기록하는 전체 경로를 검사한다. 별도 행에서 잘못된 decision/question 참조 호출 → 다음 본 요청의 tool_error → 같은 run 안의 올바른 호출 → submit을 확인하고, 거부 전후의 영속 상태·advisor 자식 수·게시 파일과 attempt/round/worktree가 변하지 않음을 확인한다. 입력을 덜어내는 모델 프롬프트만으로 수리를 대신하지 않는다.
- 같은 callback 경계에 DB/SQL·게시·advisor 요청 저장 실패와 취소를 주입해 비종료 입력 거부로 오분류되지 않음을 검사한다. 저장 거부·후속 게시 실패·commit 뒤 연결 실패를 구별하고 재Open/재처리의 멱등을 유지한다. 기존 TestDecisionRecord의 storage failure 전파 단언을 보존·확장한다.
- 전체 검사는 gate가 한다. checks: []. 필수 검증은 위 소유 테스트에 두고 후보 gate·독립 리뷰 PASS·엔진 병합을 유지한다. 독립 리뷰에는 사용자 최초 요청, 두 실제 실패의 원천 신원, 원인과 형제 경로를 함께 제공한다.

허용 경로: core/store/decision_links.go, core/store/decisions.go, core/store/advisor_flow.go, core/store/task_input_delivery.go, core/store/decision_history.go, core/store/decision_links_test.go, core/store/task_input_delivery_test.go, core/store/decision_history_test.go, core/agent/decision.go, core/agent/advisor.go, core/agent/types.go, core/agent/contract_decision_record_test.go, core/agent/advisor_flow_test.go, core/engine/decisions.go, core/engine/decision_advisor.go, core/engine/decision_producers_test.go, core/engine/contract_decision_record_test.go, roles/implementer/agent.md, roles/implementer/tools.md, docs/core/design/05-storage.md, docs/core/design/07-agent.md, docs/core/design/12-roles.md, docs/core/TESTS.md.
touches: core/store/decision_links.go, core/store/task_input_delivery.go, core/agent/decision.go, core/agent/advisor.go, core/engine/decisions.go, core/engine/decision_advisor.go, roles/implementer/agent.md, roles/implementer/tools.md, docs/core/design/05-storage.md, docs/core/design/07-agent.md, docs/core/design/12-roles.md, docs/core/TESTS.md.
deps: decision-view/decision-producers. 소비 계약: 이 완료 Task와 그 선행 decision-sources가 제공한 참조 필드, RecordDecisionQuestion, 공통 입력 원천 판독, agent/engine 콜백·구현자 도구 계약이다. 완료된 공급 Task를 재수행하거나 정의·통과 기록을 바꾸지 않는다. question-cutover는 이 수리 API의 선행 공급자가 아니므로 파일 겹침만으로 deps에 넣지 않는다.
checks: []. switch_on_merge: true. 새 비종료 거부/참조 계약을 현재 후속 실행에 제공하기 위해 정상 엔진 교체 경계를 사용한다. 부모 수동 재시작·운영 설정 변경·예산 변경·gate 우회·T-1383 강제 재시도는 하지 않는다.

brief — 이유: 정상 질문 답의 출처가 빠지고 입력 거부가 전체 실행 종료로 번져 같은 시도가 반복된다. 결과: 실제 출처가 있는 질문 답을 기록하고 호출 오류를 같은 실행에서 바로잡는다. 방법: 기존 store 원천 판독·입력 투영과 agent/engine 오류 경계를 함께 고친다.

규칙: advisor §13과 위 DESIGN 절·사용자 최초 요청을 읽는다. 원인 공유 경로를 함께 고치고 새 참조 시스템/활성 비트/호환 계층·일회 보정·모든 오류 완화는 만들지 않는다. 정책 제거·조율자 제거는 기존 Goal 소유이며 그 기능을 복원하지 않는다. 필요한 같은 Goal 경로 확장은 이유를 record_decision으로 기록하고 현재 사용자 결과와 대조한다. 구현·gate·독립 리뷰·엔진 병합의 완료와 실제 실행 포함을 구분한다.


## 14. 사용자 원문에 따른 현재 범위와 실패 대응

### 14.1 결정의 원문·출처·적용 범위

출처는 이 사양을 정정하도록 요청한 현재 사용자 대화다. 사용자 원문은 다음과 같다.

> 그럼 T-1383 일단 멈추고 내 원래 의도대로 사양부터 바로잡아. 실패하면 롤백하고 새 Goal로 대응하는 거지, 그걸 대비한 영구 마이그레이션·호환 코드를 남기는 게 아니야.

이어진 사용자 원문:

> 응. 아무리 생각해도 이상해.  이 태스크가 이렇게 오래 걸려야 할 게 아니란 말이지.
> 경계를 확실하게 잡고 새로 가져가는게 좋겠어.

앞선 실제 사용자 원문(design turn 902·903)은 각각 “그 한 번의 마이그레이션을 위해 마이그레이션용 코드를 작성하는건 반대야. 영원히 쓰레기를 들고 다니는것과 같아.”, “업데이트에 실패해서 이전 프로그램으로 돌아가면 롤백하고 모자란 부분을 채워넣으면 된다고 봐.”였다. task input 229·230은 원문에 에이전트 해석이 더해진 전달본이며 그 부가 해석은 사용자 결정이 아니다. 특히 “복귀 보장 제거는 결정되지 않았다”는 해석으로 이번 명시적 결정을 무효화하지 않는다.

적용 범위는 advisor의 남은 question-cutover와 goal-review다. 완료 Task의 정의·commit·검증은 당시 이력으로 보존한다. 아래 현재 경계는 설계의 과거 준비·복귀 검증 문장, 이전 Task 입력·검토자 답·구현 결정이 남은 작업에 부과한 상충 조건을 대체한다. 새 사용자 동의 없이 “자료 보존”을 “구버전으로 다시 열고 새 답을 쓰는 동작까지 영구 지원”으로 확대하지 않는다.

### 14.2 이번 변경의 결과와 코드 경계

현재 사용하는 비종료 ask_reviewer·wait_answer·tell·Task 대화 답과 공통 입력 경로를 유지하고, 더 이상 제공하지 않는 ask_user 종료 도구·새 needs_input 생산·공개 Answer 전이·task answer CLI 및 /task/answer와 그 전용 실행 경로를 정리한다. 과거 events/runs/task_inputs의 원문·번호·연결과 현재 사용하는 이력 조회를 보존하며 설치/Open/reset에 이관·백필·marker 복제·원시 상태 재작성을 추가하지 않는다.

기존 데이터가 남는다는 사실만으로 그 과거 형식의 새 쓰기·재개를 새 제품 기능으로 만들지 않는다. 이미 현재 기능에 쓰이는 공통 입력·질문 판독과 원자 저장은 재사용한다. 현재 단일 판본의 정상 입력 저장·전달·재시작에 필요한 처리와 과거 이력의 최소 판독만 본 Task 범위다. 과거 질문의 자동 답 변환·구 실행 자동 재개·신구 writer 상호 교체 지원은 자료 보존에서 파생되는 요구가 아니다. 실제 이어가기 문제가 발생하면 그 증거를 가지고 별도 수정 Goal에서 다룬다.

구버전 재Open·복귀 뒤의 새 Tell/대화 답을 지원하기 위한 영구 변환·호환 경로, 전용 트리거·활성 비트·준비 판본·분기·백필·일회 스크립트·교차 판본 검증 도구를 추가하거나 유지하지 않는다. 이름을 “무이관 읽기”, “정상 입력 경계”, “원자 접수”로 바꾸어 같은 지원을 남겨도 범위 밖이다. 후보의 stored_question_answer/rawQuestionInputSQL와 구 Open의 덮어쓰기를 피하기 위한 분리 트리거·교차 판본 writer 검사 등은 이 원칙으로 재검토한다. 현대 Task 대화 등 현재 기능의 공통 코드가 섞여 있으면 그 정상 기능을 보존하는 최소 소유 경계로 정리하며 이름만 보고 통째로 지우지 않는다.

기존 후보와 테스트가 정답이라는 전제를 버리고, 다음 구현의 현재 통합 head와 이 사양으로 변경 범위를 다시 산정한다. 후보 중 현재 정상 기능·제거·이력 보존으로 설명되는 부분만 채택한다. 과거 실패 대비 요구 때문에 추가한 제품 코드·개발 도구·검증 조건은 걷어낸다. 다른 Goal의 완료 변경과 현재 기능의 오류·취소·원자성 검사는 유지한다. 코드 수정은 엔진의 Task 절차가 맡으며 이번 사양 정정 작업에서 후보를 직접 편집하거나 폐기하지 않는다.

### 14.3 실패는 발생한 뒤 롤백과 새 Goal로 대응

업데이트 또는 실제 사용에서 실패하면 현재의 정상 정지·롤백 절차로 이전 프로그램으로 돌아가고, 실제 실패 revision·증상·원문 증거와 필요한 자료를 확인하여 부족한 부분을 별도 새 Goal로 수리한다. 기존 빠른 실패의 replace-Goal 등 정상 실패 대응을 재사용하며, 이 Task에서 그 정책·부모·DB 복구 기능을 새로 만들지 않는다. 실패 가능성만으로 지원 판본 준비·구버전 새 쓰기 지원·복귀 성공의 사전 증명·새 관측 장치·구버전 호환 검사를 필수로 만들지 않는다.

프로그램 복귀가 이미 commit된 DB 변경까지 자동 취소한다고 가정하지 않는다. 이 문장은 운영 DB·events·원문 삭제/수정이나 데이터 손실을 허용하는 것이 아니다. 실제 데이터 문제가 확인되면 필요한 처리를 증거와 함께 후속 Goal에서 구체화한다. 아직 일어나지 않은 실패의 해결 코드를 미리 영구 탑재하라는 뜻으로 해석하지 않는다.

새 엔진과 구 UI/CLI의 혼용 역시 구버전 지원 의무로 되살리지 않는다. 이 Task의 현재 입력 계약과 판정 대상은 같은 현행 판본이며, 과거 바이너리의 알려진 동작을 바꾸거나 신구 혼용을 유지할 영구 코드가 필요하다는 이유로 완료를 막지 않는다. 혼용을 실제로 지원해야 하는 새 요구가 있으면 그때 별도 사용자 결정과 Goal로 다룬다.

### 14.4 검증·리뷰·운영 상태

현재 판본에서 현행 질문/답의 원자 저장·한 번 전달·실제 요청 조립·재시작·user_stop/선택/닫힘, 필요한 이력 조회와 종료형 공개 경로 제거를 기존 계약 표로 검증한다. 과거 writer Open/재Open/복귀 후 새 답 쓰기 및 고정 지원 소비 판본의 교차 실행은 완료 조건에서 제외한다. 이를 위해 늘어난 전용 검사·fixture 보정·개발 자산도 현재 범위에 필요한지 다시 판단하며 불필요한 것은 제거한다. 현재 기능의 rollback/실패 전파·자료 무변경 단언과 원래 checks·gate·독립 리뷰는 약화하지 않는다. 전체 검사는 gate가 한다.

직전 review 17566의 F1은 재현 사실과 사양상 조치 의무를 구별한다. 구 Open 뒤 새 답 쓰기/신구 혼용 지원 자체를 필수로 삼은 근거는 본 사용자 결정으로 철회되므로 그 시나리오만으로 영구 호환 수리를 요구하지 않는다. 현재 판본의 정상 입력에도 결함이 남는다면 실제 현재 입력·영향·공통 원인을 별도로 입증하여 판단한다. F2의 현행 문서·코드 일치 요구는 유지하며 이번 범위대로 정리한다. 독립 검토자는 이전 findings의 처리와 현재 후보를 원문 요청·§14에 대조한다. 미실행 검사를 성공으로 쓰거나 과거 실패를 바꾸지 않는다.

T-1383은 사용자 요청으로 중지한 상태를 유지한다. 이번 정정은 실행 재개·제출·PASS·병합 승인이 아니다. 기존 attempt·round·worktree·후보·과거 events/inputs·완료 Task를 보존하며 원시 DB 쓰기·Retry·강제 reset·후보 삭제·자동 재시작으로 “새 출발”을 만들지 않는다. 재개 또는 새 실행의 선택은 이 사양을 기준으로 후속 지시에서 정한다. 원문 전달의 권한 경계를 고치는 별도 제품 변경도 이번 Task에 끼워 넣지 않는다.
