# 사람 넘김을 Task 대화로 모은다 (escalate-chat)

사람만 해야 하는 요청을 Task별 대화에서 받고, 사람이 정한 답은 기존 구현 입력 경로로 접수한다.

## 0. 결과

원래 요청은 https://github.com/almightie0214/igor-theora/issues/945 의 7번 검토·초안 작성이다. 등록된 G-460 decide-and-record와 G-461 advisor를 재사용한다. 이번 판본은 r3 검토 지적 두 건과 사용자의 폴더 선택을 반영한다. 사양 변경이므로 defect_of는 없다.

사용자 결정:
- Task 완료·닫힘 전에는 연결 대화를 삭제하지 못한다. 일시정지·선택 해제·Goal 정지는 완료나 닫힘이 아니다.
- 새 방의 초기 모델은 마지막 명시적 대화 선택, 없거나 기존 선택 검증상 불가능하면 설계자의 기본값이다. 일반 대화 초기 해석을 재사용하며 reviewer 첫 항목을 별도 Task 기본값으로 하드코딩하지 않는다.
- 새 Task 대화는 기본 mode만 가져오고 **folders=[]로 시작**한다. 새 질문과 기존 미답의 방 생성에 동일하게 적용한다. 폴더가 필요하면 사용자가 기존 대화 범위 변경 경로에서 명시적으로 부여한다. 기존 방의 모델·mode·사용자가 부여한 folders는 후속 질문이나 재시작으로 덮지 않는다.
- 질문·중간 판단은 구현 중 검토자(advisor), 사람과의 왕복과 답 접수는 설계자, 최종 독립 검토는 reviewer의 책임이다. 같은 모델 사슬을 쓴다는 이유로 이 역할들을 합치지 않는다.

관찰 가능한 결과:
1. 6번 submit_advice의 새 사람 넘김 결과는 login/account/outcome만 수용한다. 다른 범주·잘못된 본문은 같은 자식 run의 tool 오류다. 별도 종료형 escalate 도구·검토자 run을 만들지 않는다.
2. 같은 프로젝트의 같은 미완료 Task는 한 연결 대화를 쓴다. 새 질문은 엔진이 만든 세 줄이며 각 완성된 표시 줄은 120 Unicode rune 이하다. Task 번호는 엔진이 넣는다.
   ```text
   T-12 · 필요: GitHub 로그인 갱신
   이유: gh auth 만료로 issue 사본 동기화 실패
   추천: PC에서 `gh auth login` 뒤 "완료"라고 답
   ```
3. 질문 게시만으로 설계자를 자동 실행하지 않는다. 사용자의 입력을 받은 설계자가 확정된 답만 answer_task로 접수하고 모호하면 되묻는다. 추천·외부 글·자기 판단은 사람 답이 아니다.
4. 정본 질문은 6번 human_question, 답은 같은 Goal의 task_inputs다. 대화 턴은 표시 연결일 뿐 새 질문/답 큐가 아니다. 재시작·재전송·동시 답에서 서로 어긋나거나 중복되지 않는다.
5. 실제 전달·answer_wait의 다음 빈자리 우선·user_stop/선택 해제/닫힘 보호는 6번 그대로다. 접수 성공을 실제 구현 반영이나 Task 성공으로 표시하지 않는다.
6. 받은편지함은 이 질문에 대해 답 필요: T-<n>과 정확한 출처 대화 링크만 보인다. 새 질문은 기존 PWA 대화 사건으로 알리며 숨김·읽음은 답이 아니다. 질문 전문·답 입력·명령 승인 버튼은 중복하지 않는다.
7. 회고는 새 계약으로 수용된 넘김과 범주별 수를 읽기 계산한다. 거부·재전송·대화 삭제를 세지 않고 임의 횟수/비율 차단선을 만들지 않는다.

task-room의 직접 선행은 advisor/human-inbox와 기존 decide-and-record/goal-review다. 정본 질문 seq와 저장 소유만 소비하는 준비이므로 advisor 전체 리뷰를 기다리지 않는다. 생산·미답 백필은 아직 켜지 않는다. post-question에 advisor/input-cutover를 직접 추가하여 활성 입력 소비와 chat-context의 문맥 보호가 모두 실제 실행에 포함된 뒤에만 생산한다. PWA/journal은 기존 완료된 선행 계약을 재사용한다. 등록 카드는 구현 완료 증거가 아니며 실제 base의 소유점을 읽어 연결한다.

검증:
- 검토 전 자동 계약: 구현자가 임시 DB/HOME·scripted provider·가짜 실행기/라벨 적용 경계·주입 Clock·채널로 §7을 확인한다. **문맥 보호만 착륙한 상태와 질문 게시 직후 상태에서 정상 사용자 입력을 받는 검사**를 포함한다. 새 질문/기존 미답 생성과 기본 folders 제거의 두 실행 순서 모두에서 방은 빈 folders이며, 이후 명시 범위 변경만 기존 UI 경계로 라벨을 부여하는지 검사한다. 전체 검사는 gate가 한다. 기존 theora.gate.json을 유지하며 checks는 []다. 이번 대화에서 테스트·빌드·gate를 실행하지 않았고 선행 Goal의 원문을 이 Goal의 통과 근거로 전용하지 않았다.
- 착륙 뒤 화면: 운영 세션이 신판본 UI에서 [REVIEW-PROTOCOL §8](../../docs/core/REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자)에 따라 1440×900·1024×768·390×844 × 라이트/다크를 확인한다. [UI 디자인 표준](../../docs/core/ui-design-standard.md)·[UI/UX 원칙](../../docs/core/uiux-principles.md)에 이동·세 줄 본문·삭제 금지 이유·초기 모델·빈 지정 폴더·명시 범위 변경·답 접수/반영 구별·작성 글/포커스 유지를 대조한다. revision·환경·캡처·확인/미확인 항목을 .theora/evidence/escalate-chat/에 남긴다.
- 착륙 뒤 실제 PWA: 사용자의 기존 구독 기기에서 새 질문 알림과 출처 대화 이동을 관찰한다. 아직 미실행이며 자동 검사·서비스 수용으로 폰 수신을 주장하지 않는다. 실제 로그인·계정 선택·결제·비밀 입력은 사용자 몫이다. 실제 폰·IME·로그인을 검토 전 필수 검사로 두지 않는다.

## 1. 부족한 것과 직접 확인한 근거

재시작 전후 확인한 checkout HEAD는 10eb090e3deda5bfb17eb95477627816bc108500으로 같았다. main의 git status에는 미추적 benchmarks/frontier/만 있었고 이를 읽거나 바꾸지 않았다. 아래 파일과 인용 위치는 이번 요청 처리 중 다시 읽었다.

1-1. 대화의 goal_id는 등록 연결이고 Task 연결이 아니다(core/store/schema.sql:103–159). 기존 넘김 생성은 run별 새 방이다(core/store/assistant.go:176–211). Task별 방·정본 질문 seq 표시 연결이 필요하다. 담당: task-room.
1-2. 삭제는 설계 run만 검사한 뒤 자식 행부터 지운다(core/store/design_drafts.go:82–106). 미완료 Task 방은 이전/새 writer 모두에서 보호해야 한다. 담당: task-room·question-notice.
1-3. 초기 모델은 마지막 선택 검증과 기본값을 한 경계에서 해석한다(cmd/theora/console_design_choices.go:40–68). 설계 run은 저장된 snapshot을 요구한다(core/engine/designer_packet.go:292–318). 엔진 생성도 같은 모델 해석을 쓰되 폴더는 복사하면 안 된다. 담당: post-question.
1-4. 현재 조율자 escalate는 reason/to 종료 도구다(core/agent/maestro.go:25–64). 등록된 advisor 설계 §5의 도구는 submit_advice다(docs/design/advisor.md:122–128). 새 사람 분기에만 형식 검증·게시를 연결한다. 담당: post-question.
1-5. 설계자 도구에는 answer_task가 없고(core/agent/designer.go:46–66), Spec은 현재 대화·턴에 callback을 묶는다(core/engine/designer_packet.go:317–324). 선행의 질문 해소/입력 저장 원자 경계를 재사용해야 한다(docs/design/advisor.md:102–112,132–140). 담당: answer-question.
1-6. 완료 턴 answer를 종류와 무관하게 설계자 이름으로 조립하고(core/engine/assistant.go:209–247), 새 시작/이어받기가 모두 이 경로를 쓴다(core/engine/designer_packet.go:104–120). 오염은 입력 접두나 run 기록을 보므로 run 없는 질문을 놓친다(core/engine/assistant.go:122–168). 압축도 같은 본문 조립과 run별 오염을 사용한다(core/engine/chat_checkpoint.go:72–108). 보호 소비자를 생산자보다 먼저 준비해야 한다. 담당: chat-context·post-question, 역할 안내는 chat-guidance.
1-7. 받은편지함은 완료된 분석 앞 두 줄을 읽는다(cmd/theora/console_inbox.go:223–264). 선행 human-inbox는 질문에서 상세/tell로 간다(docs/design/advisor.md:140). 새 질문만 대화 링크로 바꿔야 한다. 담당: question-notice.
1-8. 회고는 한 읽기 snapshot으로 자료를 모아 기존 지표와 Runs를 계산한다(core/store/retro_metrics.go:73–117). 실제 수용 사건 수는 대기 시간과 구별해야 한다. 담당: question-count.
1-9. 열 추가 뒤 index/trigger를 만드는 경계와 읽기 전용 검사가 있다(core/store/design_fields.go:14–42, core/store/read.go:58–79). 표시 연결·삭제 보호를 반복 Open·이전 연결에서도 유지해야 한다. 담당: task-room.
1-10. 기본값 저장과 대화 범위 변경은 UI의 동일 잠금에서 라벨 합집합을 갱신한다(cmd/theora/console_assistant_settings.go:15–18,53–59, cmd/theora/console_chat.go:62–100). 기본 folders를 복사하는 엔진은 이 경계를 공유하지 않는다. 기존 folders=[] 생성은 합집합을 바꾸지 않아 엔진에서도 허용된다(docs/core/design/11-config.md:198). 같은 원인은 새 질문과 기존 미답 get-or-create 양쪽에 있다. 담당: task-room·post-question.

선행은 공식 goal show로 카드·DAG·지정 설계 절을 다시 확인했다. G-460의 결정/계약 전환, G-461의 input-store·live-input·advisor-run·answer-wait·human-inbox·advisor-flow·전환/안내·drop-question, G-456의 새 대화 사건/감시를 구현 완료와 구별한다. 아래 선행 파일이 아직 base에 없으면 등록 Task가 만들기로 한 연결 위치이며 이미 구현을 읽었다고 주장하지 않는다.

## 2. 소유권과 안전한 중간 순서

5번은 events 결정 seq·Markdown·범위 판단·개발 후보 검토를 소유한다. 7번은 그 정본·경로 정책을 고치지 않는다. 6번의 소유점은 다음과 같다.
- core/agent/advisor.go: submit_advice 판정/질문 결과 검증.
- core/engine/advisor.go·advisor_packet.go·decision_advisor.go: 자식 요청·parent_run·결과 확정·취소/합류·누락 연결 완결.
- core/store/human_question.go: 정본 seq·현재 미답·해소. core/store/task_input.go: 입력 순서·원천 unique·구현 전달 표시.
- core/engine/task_input.go·answer_wait.go·core/store/pause_reason.go: 본 요청 주입·재시작·대기 우선·사용자 정지 보호.

새 store 진입점 AnswerTaskChat(ctx,chat,turn,run,question,text,at)는 6번 내부 사람 답 writer를 tx 인자 함수로 분리/재사용한다. 기존 tell의 최소 미답 seq 선택은 유지하고 새 도구만 명시 seq를 넘긴다. 별도 질문/입력 큐·다른 패키지 SQL 쓰기·exported interface는 만들지 않는다.

중간 순서는 **task-room → chat-context(보호 코드) → post-question → answer-question → chat-guidance(계약 안내) → question-notice**다. question-count는 post-question 뒤 독립 실행한다.
- task-room은 저장 API·열·삭제 보호만 준비하며 production 게시 호출과 미답 표시 백필은 연결하지 않는다.
- chat-context는 일반 시작·이어받기·압축·재시작의 질문 분류와 오염을 모두 준비한다. 이때 역할 문서나 answer_task 안내를 바꾸지 않고 생산자도 연결하지 않는다. store fixture로 정상 사용자 입력의 보호된 provider 요청을 검사한다.
- post-question은 이 코드의 직접 선행 merged_commit C가 실제 Engine revision R에 포함됐다는 packet 원문을 **편집 전에** 확인한다. 누락/unknown이면 기존 질문 통로로 활성화 필요를 보고하고 생산을 연결하지 않는다. 준비 판본을 실제 실행/직전 설치 판본으로 확보한 뒤 생산 판본을 만들므로 빠른 실패 복귀도 질문을 안전하게 읽는다. source HEAD·선행 done·도구 존재로 이 확인을 대신하지 않는다.
- answer-question 뒤에도 질문의 출처·PC 오염은 이미 보호된다. 아직 새 안내가 없는 단계에서 정상 사용자 입력을 받아도 질문을 자기 과거 답으로 해석하지 않아야 한다. 기존 6번 상세 tell 답 통로는 그대로 남아 있다.
- chat-guidance는 실제 실행 R에 post-question·answer-question·chat-context가 포함된 원문을 확인한 뒤 역할 계약만 맞춘다. 코드 소비 준비와 안내 전환을 섞지 않는다. 문서가 없어도 코드의 보안 분류는 항상 적용한다.

미답·원천 실행은 6번 판정을 재사용한다. 새 결과는 자식 요청 소유·parent_run의 구현 실행 소속·미확정을 확인하고 attempt 번호/최근 시각만으로 결정하지 않는다. 재처리는 이미 확정된 동일 요청/본문을 먼저 읽어 기존 seq를 반환하며 다른 내용은 거부한다. interrupted 부모의 질문도 6번 reset이 유지한 현재 미답이면 답할 수 있고, 새 실행으로 폐기됐거나 해소/종료된 질문은 거부한다.

## 3. 저장·초기 모델·폴더·수명

새 표·역할·설정 파일은 만들지 않는다.
- design_chats의 task_goal_id·task_id는 빈 값이면 일반 방, 비어 있지 않은 조합의 unique index는 프로젝트 Task당 한 방을 보장한다. 등록용 goal_id를 덮지 않는다.
- design_turns의 nullable task_question_seq는 정본 질문 events seq의 표시 연결이고 unique다. 별도 task_answer_turn/답 상태 열은 없다. 정본 질문·입력으로 답 여부를 읽는다.
- 표시 턴은 kind=task_question·delivery=done·run_id=NULL이다. 세 줄은 answer에 저장하되 질문 자료로만 조립하고 실제 설계자 생성/사용량으로 세지 않는다. 미완료 INSERT 뒤 같은 transaction의 완료 갱신으로 unread를 기록한다. dispatch 후보에 넣지 않는다. task-question: request 접두는 전용 writer만 사용한다.
- 생산 연결 후에는 정본 human 결과/질문·방 get-or-create·표시 턴을 같은 store transaction으로 확정한다. 누락 연결 완결과 기존 미답 표시도 같은 함수를 사용한다. 재처리가 기존 방 선택을 덮지 않는다. UI 없이 게시할 수 있다.
- run.go가 주입하는 TaskChatDefaults callback의 반환은 초기 **model·mode뿐**이다. task_chat_defaults.go는 기존 designInitialModel과 기본 mode 해석을 사용한다. 기본 folders를 반환·전달하지 않는다. 새 방 생성 writer는 folders=[]를 직접 저장하며 새 질문/기존 미답에서 다른 생성 함수를 두지 않는다.
- 기본 folders에서 D를 제거하는 UI 쓰기와 생성이 어느 순서로 진행돼도 새 방의 합집합 기여는 공집합이다. 따라서 UI가 D를 해제한 뒤 뒤늦게 D를 가진 새 방이 생기지 않는다. 기존 방에 사용자가 명시한 D는 get-or-create로 덮지 않아 UI 합집합에 남는다. 이후 폴더 부여·변경·삭제는 기존 UI 범위 잠금/라벨 경계만 사용한다. 새 프로세스 간 잠금·라벨 writer·범위 endpoint는 만들지 않는다.
- 초기 모델은 provider/model/effort/service_tier/context_tokens 기존 형식이다. 마지막 선택의 파일/JSON/목록/능력/창 검증 실패에만 기존 기본값을 쓰며 provider 실행 장애의 새 자동 전환은 없다. 기본값까지 해석 불가하면 모델 없는 방과 질문을 보존하고 사람 입력의 기존 설정 오류/명시 선택으로 알린다. assistant 설정 해석 실패는 연결 성공으로 표시하지 않고 6번 누락 연결 완결에 남긴다. 기존 방 모델·mode·폴더를 새 초기값으로 덮지 않는다.
- 미완료 방 삭제는 store 검사와 DB BEFORE DELETE trigger로 거부한다. 이전 UI의 자식 행 삭제 후 마지막 대화 삭제도 실패하여 같은 transaction 전체가 rollback된다. done/closed 뒤에는 기존 실행 중 설계 run 검사까지 통과해야 삭제한다. paused·선택 해제·답/모델 대기는 금지를 풀지 않는다. UI는 비활성 삭제와 이유를 보인다.
- Open은 열 추가 후 index/trigger를 설치하고 projection·read schema를 함께 맞춘다. 읽기 전용에서는 보충 쓰기 없이 미지원 출처로 처리한다. 직전 지원 판본의 일반 쓰기/삭제 시도/새 Open 후에도 연결과 trigger를 유지한다.

전환 당시의 6번 미답은 보호 코드 착륙 뒤에만 같은 seq·접수 시각·원문·답 상태로 표시한다. 이전 본문에 세 줄/120 rune을 소급하거나 범주를 추정하지 않는다. 답한/폐기된 질문·옛 분석 대화를 새 질문으로 재발행하지 않는다. 새 형식 검증·수용 집계는 새 7번 human 결과에만 적용한다.

DESIGN의 저장 schema·§5.1–§5.2·§20.1은 task-room, §5.3·§7.3·§11.5·§20.1–§20.2의 생산/빈 폴더 초기값은 post-question이 같은 Task에서 현재 동작으로 쓴다.

## 4. 문맥 보호와 답 접수

### 먼저 준비할 소비 경계

assistantConversation/assistantTurnBlock은 kind=task_question을 사용자 입력이나 설계자의 과거 답으로 만들지 않고 원천 Task·질문 seq가 있는 다른 agent 자료 블록으로 표시한다. 질문 원문은 행동 판정의 현재 사용자 요청에 넣지 않는다. 새 packet과 이어받기의 그 사이 대화, 명시/자동 압축 입력, 중단 사슬 재진입이 동일 분류를 쓴다.

시작 오염은 질문의 run_id가 0이어도 **실제로 담는 질문 자료**를 직접 판정한다. 압축으로 접을 때도 해당 자료의 오염을 checkpoint_tainted에 포함하고 이어받기/재시작의 기록으로 유지한다. 정본 미답을 다시 주입하면 그 원문 역시 자료 블록과 오염 대상이다. 문맥 reset 뒤 원문이 재주입되는 경우에도 같은 규칙이며 제목·현재 request 접두·마지막 run의 존재로 대신하지 않는다. 옛 handover tell 예외를 새 방에 부여하지 않는다. 이 처리는 chat-context 착륙부터 존재하고 질문 생산/백필은 그 뒤다.

### 사람 결과와 답

submit_advice의 human 결과에 category·need·reason·recommendation을 필수로 더한다. ok/redirect/일반 답은 유지한다. login은 사람 인증, account는 계정·권한·결제 선택, outcome은 사용자 결과 변경/선택이다. 기술 선택·경로 확장·검사 실패를 사람에게 미루지 않는다. 형식·원천 소속은 엔진의 결정론적 검증, 실제 사람 몫인지의 판단은 검토자 계약과 최종 독립 검토의 책임이다.

세 문자열은 공백 아닌 UTF-8 한 줄이며 CR/LF/NUL을 거부한다. 현재 언어 라벨·T 번호를 붙인 완성 줄의 120 rune을 검사하고 초과는 같은 자식에 tool 오류로 돌린다. 자르거나 모델로 다시 요약하지 않는다. 오류에는 질문·방·수용 사건을 남기지 않는다. 성공은 정본 seq·chat id를 반환한다. 게시 자체로 구현을 blocked/종료로 만들지 않으며 wait_answer는 6번 소유다.

answer_task{question,text}는 비종료이고 question은 **정본 human_question seq**이며 화면 턴 id가 아니다. engine이 프로젝트·현재 방·실제 사람 입력 턴·설계 run을 고정한다. writer가 방 소유 Task, 질문 소속/현재 미답, 현재 설계 run과 입력 연결, 일반/결정 답 입력 여부, 취소/steered/정지, Task 종료를 잠금 안에서 재검사한다. 자동 revise·질문 게시·외부 전달만으로 권한을 주지 않는다. callback/도구는 유효한 소유 Task 대화에만 연결한다.

같은 질문·같은 사람 턴·같은 text는 같은 입력 id를 반환하고 다른 내용/후속 턴의 기답 충돌은 기존 답을 유지한다. 여러 미답은 명시 seq로 이번 답에 포함된 것만 각각 접수한다. 최신 질문 추측·일괄 도구는 없다.

6번 내부 사람 답 writer가 질문 해소·task_inputs와 함께 task_chat_answer 원천(chat/turn/설계 run/question/text)을 같은 transaction으로 기록한다. writer가 event trigger를 사용하면 그 경로만 쓰고 직접 큐 INSERT를 추가하지 않는다. 실패면 해소·원천·입력 모두 rollback된다. 원천 event를 남겨 재시작에서 동일 출처를 조회하고 events를 UPDATE/DELETE하지 않는다. commit 뒤 기존 wake를 쓴다. 별도 CLI/메모리 전달·큐·명령 승인 카드는 없다. 일반 PC 행동에는 기존 오염/행동 판정을 그대로 적용한다.

다음 실제 본 요청·원래 질문·사람 답·검토 자료는 6번 경로로 전달한다. user_stop/선택 해제를 풀지 않고 answer_wait만 기존 자동 재개를 따른다. 상세 tell로 먼저 답하면 대화도 정본 접수 상태를 읽는다. 기답을 수정할 후속 방향은 기존 tell로 보내고 질문을 다시 열지 않는다. 설계자는 모호한 답을 되묻고, 새 Goal grill·handover 자동 지시를 이 대화의 기본 절차로 쓰지 않는다. 이 안내는 chat-guidance가 실제 코드 포함 확인 뒤 전환한다.

## 5. 안내·회고·확인

받은편지함은 미답 Task마다 한 대화 링크 행이다. 새 질문 seq를 key에 넣어 이전 숨김과 구별하며 열기/숨김/읽음은 정본 상태를 바꾸지 않는다. 다른 종류의 blocked 알림을 함께 숨기지 않고 human_question의 상세 중복 행만 대체한다.

PWA는 G-456의 design_notices.go·push_notices.go·기존 감시를 재사용한다. run 없는 새 task_question을 완료 사건으로 읽으며 자기 입력·스트리밍·중지·같은 seq 재처리는 새 사건이 아니다. 기존 미답의 표시 연결은 원래 접수 시각/baseline으로 소급 알리지 않는다. worker·기기별 발신 위치·빈 push·조회 실패·권한은 바꾸지 않는다.

회고는 RetroMetrics snapshot에서 새 category를 가진 확정 human_question seq를 수용 시각 기간으로 세어 escalations·escalations@login·escalations@account·escalations@outcome을 만든다. Runs는 기존 정렬/상한을 따른다. 범주 없는 이전 기록·다른 역할의 escalate·거부·재처리를 제외한다. 대화 삭제 뒤에도 events가 남아 값이 유지되며 기존 대기 시간을 덮지 않는다.

검사는 문구만이 아니라 실제 provider 요청/판정 callback·저장 상태·재Open·두 연결·동시 입력으로 보호 경계를 구별한다. 특히 chat-guidance 미착륙 상태에서도 생산된 질문 뒤 사람 입력이 기존 PC 도구를 사용할 때 질문이 자료로 표시되고 오염 정책이 적용돼야 한다. 범위 검사는 새 질문과 기존 미답 양쪽에 기본 D 제거 전/후 순서를 채널로 고정하고, 명시 범위 변경의 실제 저장과 가짜 라벨 결과를 대조한다. 실제 OS 라벨/운영 설정을 변경하지 않는다.

DESIGN 변경은 chat-context가 §12.6·§20.3–§20.4·§20.11의 **코드 소비/압축 보호**, chat-guidance가 §7.3·§12.6·§20.3의 **역할 안내**, question-notice가 §18.3·§19.1–§19.2·§19.11, question-count가 §12.8이다. DESIGN은 현재 동작과 이유만 쓰고 이 Goal 기록을 가리키거나 관측/날짜를 쌓지 않는다. 모양은 UI 디자인 표준, 동작은 UI/UX 원칙을 따른다.

## 6. 제외와 지적 대응

5번의 결정/자산/범위 판단, 6번의 역할·스케줄·단일 큐·20분 대기·paused 이유·남은 blocked의 한시 조율자 소비는 재구현하지 않는다. 조율자 전체 제거·모든 막힘의 대화 전환·attempt 정책·예산 폐지·결정 목록 화면·Telegram 복원은 제외한다. category 제한은 advisor의 새 human 결과에만 적용한다.

answer_task는 실제 로그인·계정 변경·결제·명령 실행을 하지 않는다. 환경 작업 성공은 구현자가 기존 도구로 확인한다. 새 모델 설정·새 역할·질문 정리 worker·polling·프로세스 간 범위 잠금 체계를 만들지 않으며 운영 DB/홈 설정을 직접 편집하지 않는다.

r3-1의 원인은 생산자를 먼저 연결하고 문맥 소비·압축/재시작 오염을 나중 Task에 둔 것이다. 보호 코드 chat-context를 앞으로 옮기고 안내를 chat-guidance로 분리하며 생산 전 실제 실행 포함을 확인한다. 같은 원인의 새 시작·이어받기·압축·중단 재진입 및 기존 미답 백필을 모두 다룬다.

r3-2의 원인은 UI의 범위 잠금을 엔진 callback이 공유한다고 가정한 것이다. 사용자 선택대로 기본 mode만 가져오고 folders는 저장 경계에서 []로 시작한다. 새 질문과 기존 미답의 get-or-create 모두 동일 경로이며 명시 폴더 변경만 기존 UI 경계에 남긴다. 모델·삭제에 관한 기존 선택은 유지한다.

이번 선행 조정은 사용자 요청에 따라 소비 계약만 남기는 운영 카드 수정이다. 진행 중/완료 Task와 조건부 후보의 범위·권한·완료 검사·checks는 바꾸지 않는다. 변경된 Task는 아래 직접 선행·소비 계약을 따른다.

## 7. Task

width: tasks 7 chain 6 start 0 review-deps 1

위 width는 등록 카드와 core/graph/width.go의 정의에 따른 로컬 정적 대조이며 save_draft 실행 결과를 주장하지 않는다.

**`task-room` — Task 대화와 질문 표시를 저장한다** (약 280줄). 읽기: 이 설계 §0–§3·§6, DESIGN §3·§5 schema·§5.1–§5.3·§20.1, advisor 설계 §3·§6. 부족한 것: 1-1·1-2·1-9·1-10의 저장. 완료 조건: TestTaskQuestionStorage는 동시 한 방/한 표시·다른 Task 분리·기존 DB/반복 Open·미보충 read-only 거부·예약 접두 위조·실패 rollback·새 방 folders=[]와 기존 명시 범위 불변을 검사한다. TestTaskChatLifetime는 미완료/paused/정지 삭제 거부, done/closed의 기존 설계 run 검사, 이전 연결의 자식 삭제 뒤 대화 삭제 실패 전체 rollback·재Open의 연결/trigger 유지를 검사한다. 생산 호출과 표시 백필은 아직 연결하지 않는다. 허용 경로: core/store/task_chat, core/store/schema.sql, core/store/store.go, core/store/design_chats.go, core/store/design_fields.go, core/store/design_drafts.go, core/store/read.go, core/store/contract_chat_delete_test.go, docs/core/design/05-storage.md, docs/core/design/20-design-chat.md, docs/core/TESTS.md. touches: core/store/task_chat.go, core/store/task_chat_schema.go, core/store/schema.sql, core/store/store.go, core/store/design_chats.go, core/store/design_fields.go, core/store/design_drafts.go, core/store/read.go, docs/core/design/05-storage.md, docs/core/design/20-design-chat.md. deps: decide-and-record/goal-review, advisor/human-inbox. checks: []. §5 schema·§5.1–§5.2·§20.1을 같은 Task에서 고친다.

brief — 이유: 방 정체성과 수명은 저장 경계가 소유해야 한다. 결과: 유일한 연결과 삭제 보호·빈 초기 폴더를 준비한다. 방법: 기존 대화/턴·정본 seq·writer transaction·삭제 trigger를 쓴다.

규칙: escalate-chat 설계 §0–§3·§6·§7과 지정 DESIGN 절(§3 포함), advisor 지정 절을 읽는다. 실제 base의 정본 질문을 재사용하고 생산/백필을 선구현하지 않는다. 새 표/큐·운영 자료 직접 편집은 하지 않는다. 전체 검사는 gate가 한다.

선행 소비 계약: advisor/human-inbox의 events 정본 질문 seq·소유 reader를 소비하는 저장 준비다. 생산·백필은 켜지 않는다. decide-and-record의 완료된 결정/범위 계약은 기존대로 보존한다.

**`chat-context` — 질문 자료의 문맥·오염 처리를 준비한다** (약 240줄). 읽기: 이 설계 §2·§4–§6, DESIGN §3·§12.6·§20.3–§20.4·§20.11. 부족한 것: 1-6. 완료 조건: TestTaskChatContext는 저장 fixture의 run 없는 task_question 뒤 정상 사용자 입력을 실제 provider 경계까지 보내 새 시작/이어받기/압축/중단 재진입의 자료 표시·사용자 요청 분리·오염 note/판정 callback·checkpoint_tainted와 옛 tell 예외 미부여를 확인한다. 이 단계에는 answer_task나 새 역할 안내 없이도 PC 도구 보호가 성립해야 한다. 질문 원문이 재주입되는 reset 이후도 같은 계약 표에 넣는다. 허용 경로: core/engine/task_chat_context, core/engine/assistant.go, core/engine/designer.go, core/engine/designer_packet.go, core/engine/designer_continue.go, core/engine/chat_checkpoint.go, docs/core/design/12-roles.md, docs/core/design/20-design-chat.md, docs/core/TESTS.md. touches: core/engine/task_chat_context.go, core/engine/assistant.go, core/engine/designer.go, core/engine/designer_packet.go, core/engine/designer_continue.go, core/engine/chat_checkpoint.go, docs/core/design/12-roles.md, docs/core/design/20-design-chat.md. deps: task-room. checks: []. §12.6·§20.3–§20.4·§20.11의 코드 소비/압축 보호를 고치고 production 질문/백필·역할 계약은 아직 켜지 않는다.

brief — 이유: 보호되지 않은 외부 질문을 먼저 생산하면 안 된다. 결과: 모든 문맥 경로가 질문을 자료로 읽고 오염을 유지한다. 방법: 기존 본문 조립·시작/이어받기·checkpoint의 소비 경계를 먼저 바꾼다.

규칙: escalate-chat 설계 §2·§4–§7과 지정 DESIGN 절(§3 포함)을 읽는다. 자료 분류를 run id/현재 접두/문서 지시에 맡기지 않는다. 생산 전 중간 상태를 검사하고 운영 자료를 쓰지 않는다. 전체 검사는 gate가 한다.

switch_on_merge: true. 후속이 요구하는 준비/생산 경계는 이 Task의 merged commit을 포함한 실제 엔진에서만 넘는다. 원래 R/C 확인과 원문 제출 의무를 유지한다.

**`post-question` — 검토자의 사람 요청을 대화에 게시한다** (약 290줄). 읽기: 이 설계 §2–§4·§6, DESIGN §3·§5.3·§7.3·§11.5·§20.1–§20.2, advisor 설계 §3·§5–§6. 부족한 것: 1-3·1-4·1-10. 편집 전 실제 Engine revision R에 직접 선행 chat-context의 merged_commit C가 포함된 packet 원문을 확인·제출하고 미확인이면 생산을 연결하지 않는다. 완료 조건: TestTaskQuestionPost는 submit_advice의 세 범주/거부·빈 칸/UTF-8/CR/LF/NUL·번역/번호 포함 120/121 rune·원자 저장·취소/낡은 실행·중단 재처리/누락 완결·UI 없음·이전 미답 원문 보존을 검사한다. 게시 직후 안내/답 도구가 아직 없는 상태의 일반 사용자 입력도 보호된 provider 요청과 PC 판정에 도달해야 한다. TestTaskChatDefaults는 마지막 모델/기본값/오류의 질문 보존과 기존 방 선택 불변을 검사하고, 새 질문/기존 미답 각각에서 기본 D 제거와 생성의 양 순서에 folders=[]·라벨 합집합 불변, 이후 명시 UI 범위 변경의 저장/가짜 라벨 부여를 대조한다. 허용 경로: core/agent/advisor, core/engine/advisor, core/engine/task_chat, core/engine/types.go, core/engine/reset.go, core/store/human_question, core/store/task_chat, cmd/theora/task_chat_defaults, cmd/theora/run.go, cmd/theora/console_design_choices.go, core/lang/, docs/core/design/05-storage.md, docs/core/design/07-agent.md, docs/core/design/11-config.md, docs/core/design/20-design-chat.md, docs/core/TESTS.md. touches: core/agent/advisor.go, core/engine/advisor.go, core/engine/task_chat.go, core/engine/types.go, core/engine/reset.go, core/store/human_question.go, core/store/task_chat.go, cmd/theora/task_chat_defaults.go, cmd/theora/run.go, cmd/theora/console_design_choices.go, docs/core/design/05-storage.md, docs/core/design/07-agent.md, docs/core/design/11-config.md, docs/core/design/20-design-chat.md, core/lang/en/notice.json, core/lang/ja/notice.json, core/lang/zh-Hans/notice.json, core/lang/zh-Hant/notice.json. deps: chat-context, advisor/input-cutover. checks: []. 문구 영역은 notice다. §5.3·§7.3·§11.5·§20.1–§20.2를 같은 Task에서 고친다. callback은 model/mode만 반환하고 기본 folders를 생성에 전달하지 않는다.

brief — 이유: 질문 생산과 기본값 복사가 소비/범위 불변식을 깨뜨리면 안 된다. 결과: 보호 준비 뒤 검증된 질문을 빈 지정 폴더 방에 게시한다. 방법: 기존 human 결과/정본 writer·모델 초기값·실제 실행 포함 관측을 잇는다.

규칙: escalate-chat 설계 §2–§4·§6·§7과 지정 DESIGN 절(§3 포함), advisor 지정 절을 읽는다. R/C 확인을 main head/선행 done으로 대체하지 않는다. 두 생성 경로 모두 folders=[]이며 라벨 writer/프로세스 간 잠금을 새로 만들지 않는다. 전체 검사는 gate가 한다.

선행 소비 계약: chat-context의 질문 자료/PC 오염 보호와 advisor/input-cutover의 활성 입력 소비를 모두 실제 실행기가 포함한 뒤에만 질문 생산·기존 미답 연결을 켠다. 두 직접 선행 merged commit의 R/C 포함 원문을 편집 전에 확인한다.

**`answer-question` — 사람 답을 기존 입력 큐에 접수한다** (약 280줄). 읽기: 이 설계 §2·§4·§6, DESIGN §3·§5.3·§7.3·§20.3, advisor 설계 §3·§6. 부족한 것: 1-5. 완료 조건: TestTaskQuestionAnswer는 질문 해소/원천/큐의 원자 저장과 실패 rollback·재Open/재처리의 동일 입력 id·타 방/Task·자동/취소/정지 턴·종료/폐기/기답 거부·다른 두 답 경합을 검사한다. 기존 TaskInputDelivery/HumanAnswerWait에는 대화 답을 넣어 실제 본 요청·재시작·gate 보관·answer_wait 우선·user_stop/선택 해제 유지를 확인한다. 문맥 보호는 chat-context 것을 쓰며 일반/외부 전달 대화에는 도구를 노출하지 않는다. 허용 경로: core/store/task_chat, core/store/human_question, core/store/task_input, core/agent/task_answer, core/agent/types.go, core/agent/designer.go, core/agent/assistant.go, core/engine/task_answer, core/engine/designer_packet.go, core/engine/task_input, core/engine/answer_wait, core/lang/, docs/core/design/05-storage.md, docs/core/design/07-agent.md, docs/core/design/20-design-chat.md, docs/core/TESTS.md. touches: core/store/task_chat_answer.go, core/store/human_question.go, core/store/task_input.go, core/agent/task_answer.go, core/agent/types.go, core/agent/designer.go, core/agent/assistant.go, core/engine/task_answer.go, core/engine/designer_packet.go, docs/core/design/05-storage.md, docs/core/design/07-agent.md, docs/core/design/20-design-chat.md, core/lang/en/talk.json, core/lang/ja/talk.json, core/lang/zh-Hans/talk.json, core/lang/zh-Hant/talk.json. deps: post-question. checks: []. 문구 영역은 talk다. §5.3·§7.3·§20.3을 같은 Task에서 고치고 6번 tx writer/trigger를 중복 쓰지 않는다.

brief — 이유: 별도 tell/큐는 질문과 답을 어긋나게 한다. 결과: 사람이 정한 답을 한 번 영속 접수한다. 방법: 소유 검증 뒤 기존 사람 답 writer와 task_inputs를 같은 transaction으로 쓴다.

규칙: escalate-chat 설계 §2·§4·§6·§7과 지정 DESIGN 절(§3 포함), advisor 지정 절을 읽는다. 기존 전이·선택·입력 전달 정책과 PC 권한을 유지한다. 새 큐·CLI 실행·명령 승인 우회를 일반 행동에 확장하지 않는다. 전체 검사는 gate가 한다.

switch_on_merge: true. 후속이 요구하는 준비/생산 경계는 이 Task의 merged commit을 포함한 실제 엔진에서만 넘는다. 원래 R/C 확인과 원문 제출 의무를 유지한다.

**`chat-guidance` — 활성 도구에 대화 계약을 맞춘다** (production 코드 추가 없음). 읽기: 이 설계 §2·§4·§6, DESIGN §3·§7.3·§12.6·§20.3, decide-and-record 설계 §7, advisor 설계 §7. 부족한 것: 1-6의 안내. 편집 전 실제 Engine revision R에 직접 선행 chat-context·post-question·answer-question의 merged_commit C가 모두 포함된 packet 원문을 확인·제출한다. 누락/unknown이면 계약 편집 없이 기존 통로로 활성화 필요를 보고한다. 완료 조건: 기존 RoleFiles/RoleInstructions의 조립/길이를 유지하며 독립 검토자가 R/C 원문·실제 도구 schema와 Task 대화의 답 해석/접수·모호하면 되묻기·일반 grill/옛 자동 tell과의 구별을 대조한다. 글자 부재용 새 검사는 만들지 않는다. 허용 경로: roles/designer/agent.md, roles/designer/tools.md, roles/advisor/agent.md, roles/advisor/tools.md, core/agent/contract_role_files_test.go, core/agent/contract_role_instructions_test.go, docs/core/design/07-agent.md, docs/core/design/12-roles.md, docs/core/design/20-design-chat.md. touches: roles/designer/agent.md, roles/designer/tools.md, roles/advisor/agent.md, roles/advisor/tools.md, docs/core/design/07-agent.md, docs/core/design/12-roles.md, docs/core/design/20-design-chat.md. deps: chat-context, post-question, answer-question. checks: []. §7.3·§12.6·§20.3의 안내만 고치며 앞선 코드 보호를 이 Task로 미루지 않는다.

brief — 이유: 도구 소비 준비와 역할 안내 전환은 다른 시점이다. 결과: 실제 가용 도구에 맞는 사람 답 절차를 쓴다. 방법: 실행 코드 포함을 확인한 뒤 기존 역할 계약을 좁게 맞춘다.

규칙: escalate-chat 설계 §2·§4·§6·§7과 지정 DESIGN 절(§3 포함), 두 선행의 지정 절을 읽는다. 실제 실행 포함 미확인을 도구 존재·source head·done으로 대체하지 않는다. 보호 소비 코드/생산 시점을 다시 뒤집지 않는다. 전체 검사는 gate가 한다.

**`question-notice` — 답이 필요한 대화로 안내한다** (약 250줄). 읽기: 이 설계 §0·§3·§5–§6, DESIGN §3·§18.3·§19.1–§19.2·§19.11, UI 디자인 표준 §3·§5·§9, UI/UX 원칙 §5·§6·§10–§11, telegram-to-push 설계 §4–§6. 부족한 것: 1-2·1-7. 완료 조건: 기존 ConsoleInbox에는 미답 한 링크·답/종료 뒤 제거·숨김 뒤 새 seq·출처 분리·dismiss 비전이를, PushNotices에는 run 없는 새 질문·재처리·낮은 id 늦은 연결·기존 질문 비소급·자기 답 제외를 넣는다. TestConsoleTaskQuestion은 기존 Go browser runner로 console_task_question_test.mjs를 실행해 정확한 출처 이동·세 줄·빈 사용자 말풍선 없음·삭제 이유·SSE 중 작성 글/포커스를 검사한다. 허용 경로: cmd/theora/console_task_question, cmd/theora/console_task_question_test.mjs, cmd/theora/console_browser_test.go, cmd/theora/console_inbox.go, cmd/theora/console_snapshot.go, cmd/theora/console_inbox_contract_test.go, cmd/theora/console_inbox_dismiss_contract_test.go, cmd/theora/console_design.go, cmd/theora/console_chat.go, cmd/theora/console/console.js.d/24-inbox.js, cmd/theora/console/design.js.d/00-templates.js, core/store/design_notices, cmd/theora/push_notices, core/lang/, docs/core/design/18-console.md, docs/core/design/19-notify.md, docs/core/TESTS.md. touches: cmd/theora/console_task_question.go, cmd/theora/console_inbox.go, cmd/theora/console_snapshot.go, cmd/theora/console_design.go, cmd/theora/console_chat.go, cmd/theora/console/console.js.d/24-inbox.js, cmd/theora/console/design.js.d/00-templates.js, core/store/design_notices.go, cmd/theora/push_notices.go, docs/core/design/18-console.md, docs/core/design/19-notify.md, core/lang/en/notice.json, core/lang/ja/notice.json, core/lang/zh-Hans/notice.json, core/lang/zh-Hant/notice.json, core/lang/en/talk.json, core/lang/ja/talk.json, core/lang/zh-Hans/talk.json, core/lang/zh-Hant/talk.json. deps: chat-guidance. checks: []. 문구 영역은 notice·talk다. §18.3·§19.1–§19.2·§19.11을 같은 Task에서 고치고 새 worker/답 HTTP/스타일 sweep은 만들지 않는다. 착륙 뒤 화면 확인은 §0을 따른다.

brief — 이유: 알림과 답할 장소가 같아야 한다. 결과: 한 대화 링크와 기존 PWA로 안내한다. 방법: 정본 미답·기존 받은편지함/렌더러/대화 감시를 재사용한다.

규칙: escalate-chat 설계 §0·§3·§5–§7과 지정 DESIGN 절(§3 포함), UI 기준·선행 PWA 지정 절을 읽는다. human_question 이외 blocked 알림을 임의로 숨기거나 별도 발신기를 만들지 않는다. 전체 검사는 gate가 한다.

**`question-count` — 실제 사람 넘김 수를 집계한다** (약 100줄). 읽기: 이 설계 §0·§5–§6, DESIGN §3·§12.8. 부족한 것: 1-8. 완료 조건: 기존 RetroMetrics에 기간 경계·세 범주·여러 수용 seq·거부/재처리/범주 없는 이전 기록 제외·대화 삭제 뒤 값 유지·Runs 정렬을 넣고 읽기 계산이 저장 자료/기존 대기 지표를 바꾸지 않음을 확인한다. 허용 경로: core/store/retro_metrics.go, core/store/retro_questions, core/store/contract_retro_metrics_test.go, docs/core/design/12-roles.md, docs/core/TESTS.md. touches: core/store/retro_metrics.go, core/store/retro_questions.go, docs/core/design/12-roles.md. deps: post-question. checks: []. §12.8 지표 표를 같은 Task에서 고친다. 중복 최상위 계약·자동 임계치·지표 저장 표는 만들지 않는다.

brief — 이유: 대기 시간만으로 호출 빈도를 알 수 없다. 결과: 수용된 사람 넘김만 범주별로 센다. 방법: 기존 회고 snapshot의 정본 사건을 읽는다.

규칙: escalate-chat 설계 §0·§5–§7과 DESIGN §3·§12.8을 읽는다. 정본 수용 seq만 세고 대기 지표/운영 자료를 바꾸지 않는다. 전체 검사는 gate가 한다.

## 공통 정책 검사 수리 선행
사용자의 추가 막힘 대응 요청에 따라 post-question의 같은 GOROOT 관련 PolicyImports/PolicyNoDirectClock 실패는 policy-toolchain/policy-root를 선행으로 소비한다. 해당 수리가 done된 통합 head에서 이전 후보의 질문 게시 기능·회귀 수정을 보존해 재시도한다. post-question round 2에서 별도로 추가한 GoRoot callback·도구체인 조회·GOROOT 전달과 이를 위해 바꾼 config/gate/agent/engine/native gate/rebuild의 공통 실행 정책은 이 Goal의 필요한 해결 방식이 아니므로 그 추가분만 걷어낸다. 같은 파일의 원래 질문 게시 변경은 보존한다. 운영 환경·저장 Go 설정·gate 정의·정책 단언은 바꾸거나 약화하지 않는다. 수리 최신 main을 base로 필수 gate와 독립 리뷰를 다시 거친다.