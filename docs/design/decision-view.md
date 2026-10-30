# 결정 기록을 콘솔에서 모아 본다 (decision-view)

결정별 상황·선택·근거와 실제로 연결된 검토 지시·구현 응답·사람 질문·답을 읽어, 사람이 나중에 방향이 정해진 과정을 확인한다.

## 0. 결과

원래 요청은 이슈 https://github.com/almightie0214/igor-theora/issues/945 의 결정 기록 화면이다. 사용자는 대화 142에서 A안을 선택했다: 화면 전용이라는 기존 방법 제한보다 D별 연결 이력 요구를 유지하고 원천 기록·조회 계약 보완을 선행한다. 목적은 구현자가 기술 판단을 진행한 뒤 사람이 어떤 판단과 후속 응답을 거쳐 방향이 정해졌는지 확인하는 것이다. 결과·화면·비용·환경·권한의 사람 결정 경계는 유지한다. 이번 수정은 기존 G-463의 사양 확장이고 defect_of는 지정하지 않는다.

관찰 가능한 결과:
- Task 상세에 로그·개요·결정·Goal 순서의 결정 탭을 두고 기본 로그·탭 기억을 유지한다. D별 상황·선택·근거·작성 run/attempt/round/lane·검토 이력·명시 응답·질문·사람 답을 읽는다. 응답 기록을 반영 완료나 승인으로 표시하지 않는다.
- 프로젝트 결정 목록에서 Goal·판정·검색으로 완료·닫힘·이전 attempt·lane을 포함한 보존 기록을 찾고 특정 D의 탭으로 왕복한다.
- 실제 원천 참조로만 연결한다. 같은 Task·시각·본문·입력 전달 여부로 관계나 구현 완료를 추론하지 않는다. 참조 없는 과거 자료는 그대로 남기지만 새 연결 fixture에서도 미기록만 보여 주는 구현은 완료가 아니다.
- 화면의 조회·펼침·검색·탭 이동은 결정·질문·답·대화·상태를 쓰지 않는다. 원천 생산자만 필요한 명시 참조를 기록한다.

기존 done decision-read/decision-api와 자동 goal-review는 카드에서 생략하여 유지한다. 새 원천 저장·생산자·조회/API Task를 배정하고 decision-tab의 선행을 바꾼다. 구현자가 보존했다고 보고한 UI worktree를 버리거나 A/B 선택·재prepare·동기화를 해결책으로 다시 요구하지 않는다. 등록·의존 변경이 blocked 해제나 base 갱신을 실행했다고 간주하지 않는다. 실제 착륙·합류·재진입은 엔진의 기존 절차를 따른다.

검증 시점·담당·환경·근거:
- 검토 전 자동 계약: 각 구현자가 임시 홈·임시 프로젝트 DB와 별도 읽기 연결, scripted provider·가짜 Git, 기존 Go browser runner의 DOM fixture로 §6의 저장/재열기·생산자·조회/HTTP·화면 동작을 검증한다. 전체 검사는 기존 theora.gate.json의 gate가 한다. checks는 모두 []이며 중복 전체 검사나 사람 브라우저 조작을 필수 argv로 넣지 않는다. 이 설계 대화에서는 테스트·빌드·gate를 실행하지 않았다.
- 착륙 인계: 선행 summary에 실제 후보 revision·확정 writer/reader·JSON 필드와 소유 위치·검증별 원문 참조를 적는다. 미래 병합 hash는 만들지 않는다. 최종 merged_commit은 기존 직접 선행 packet으로 전달한다. producer의 switch_on_merge=true는 후속이 새 도구·기본 역할 계약으로 실행돼야 하기 때문이다. 후속은 # Engine revision의 포함 판정과 실제 source의 reader를 대조하며 unknown/not_included를 성공으로 쓰지 않는다. API source 착륙과 별도 운영 UI 판본 반영도 구별한다.
- 독립 검토자는 원래 요청·A 선택과 실제 후보 diff·원천 신원·gate 원문을 함께 읽는다. 설계 검토 PASS는 등록이나 코드 검사 완료가 아니다.
- 착륙 뒤 운영 세션이 신판본 UI와 격리 fixture 프로젝트에서 목록→D→질문 대화→뒤로, 검색/필터/페이지, 긴 글·오류·빈 목록·연결 없는 과거 기록·새 연결 도착·포커스/스크롤 유지를 확인한다. [UI 디자인 표준](../../docs/core/ui-design-standard.md) §3–§5의 모양과 [UI/UX 원칙](../../docs/core/uiux-principles.md) 2·3·5·6·11–14의 동작, [REVIEW-PROTOCOL §8](../../docs/core/REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자)을 따른다. 1440×900·1024×768·390×844 × 라이트/다크 캡처와 실제 엔진/UI revision·관찰/미확인을 .theora/evidence/decision-view/에 남겨 사용자에게 보낸다. 실제 터치·IME·보조기기는 자동 검증과 구별한다. 현재 운영 관찰은 미실행이다.

## 1. 부족한 것과 재사용 근거

이번 저장 전에 아래 인용을 직접 다시 읽었다. checkout HEAD는 4ef00eb021a4d3bdd9abd090115a458e2f782a48로 확인했다. theora goal show decision-view로 현행 등록 카드를 다시 확인했다. read/API done·tab blocked·list/goal-review pending은 이번 packet의 상태 자료이며 등록·착륙 실행의 증거가 아니다. 운영 바이너리 판본과 UI worktree는 이번에 직접 확인하지 않았다.

1-1. 관계가 생산 계약에 없는 것이 공통 원인이다. agent.Decision에는 상황·선택·근거·경로만 있고(core/agent/decision.go:13–23), store.Decision도 응답 원천 참조가 없다(core/store/decisions.go:14–27). bindDecision도 그 필드만 전달한다(core/engine/decisions.go:17–35). 담당: decision-sources, decision-producers.
1-2. 질문 writer는 질문·call_id·context를 멱등 기록하지만 D 참조가 없고(core/store/advisor_flow.go:13–64), 생산자도 그 값만 넘긴다(core/engine/decision_advisor.go:42–48). 기존 정본 질문·표시 transaction은 재사용한다(core/store/task_chat.go:18–45,75–88). 담당: decision-sources, decision-producers, decision-history.
1-3. DecisionView에는 연결 자료 없이 상태와 일반 TaskChat만 있으며(core/store/decision_view.go:51–64), 두 상태는 고정이고 Task 방만 찾는다(같은 파일:198–200). 검색도 명시 응답을 읽지 않는다(같은 파일:142–150). 현행 문서도 이 제한을 적는다(docs/core/design/05-storage.md:325). 담당: decision-history.
1-4. 기존 읽기 transaction과 HTTP 출처 경계는 재사용한다(core/store/decision_view.go:66–107, cmd/theora/console_decisions.go:19–22,52–87). 상세 DTO가 DecisionView를 포함하므로 별도 endpoint·중복 DTO가 필요하지 않다. 담당: decision-history.
1-5. task_inputs의 기존 source_decision/source_question과 원천 결과 연결을 재사용한다(core/store/advisor.go:223–246). 입력 투영의 D 표시는 lane 지시에만 있다(core/store/task_input_delivery.go:20–36). 입력 id는 실제 모델 요청에 전달된다(core/agent/task_input.go:16–35). 사람 답은 별도 설계 run에서도 source_question으로 연결된다(core/store/task_chat_answer.go:43–58,100–108). 일반 부모·lane·사람 답에서 같은 신원을 보존해야 한다. 담당: decision-sources, decision-producers, decision-history.
1-6. 상세는 세 탭·복사 대상을 전제로 하고(cmd/theora/console/console.js.d/14-panels.js:89–115), SSE는 보이는 패널과 읽기 중 재무효화를 합친다(cmd/theora/console/console.js.d/70-screen.js:2–47). 담당: decision-tab.
1-7. 목록 왕복은 tasks/done 문맥을 만든다(cmd/theora/console/console.js.d/02-route.js:54–71). 결정 목록을 같은 소유점에 연결하고 공용 표를 재사용해야 한다(docs/core/design/18-console.md:155–166). 담당: decision-list.
1-8. 기존 runtimePacket이 직접 선행 merged_commit과 실제 BinaryRevision의 포함 판정을 제공한다(core/engine/runtime_packet.go:24–68). 새 전달 도구 대신 이를 소비한다. 담당: decision-producers, decision-tab. 새 Task 추가 뒤 자동 검토 범위 갱신과 done 변경 금지도 기존 writer가 소유한다(core/store/goal_update.go:432–487,490–505).
1-9. 결정 기능의 서버 주소는 consoleDecisionRoutes가 소유하지만 아직 두 API뿐이다(cmd/theora/console_decisions.go:24–28). 이미 consoleRoutes에서 합성하므로 중앙 목록 추가가 필요하지 않다(cmd/theora/console_routes.go:36–48). 공통 console_api.go는 shell 선언을 소비하는 renderer 경계이지 주소 소유자가 아니다(cmd/theora/console_api.go:13–15,37–49). DESIGN §18.2도 shell의 기능별 소유를 정한다(docs/core/design/18-console.md:26–28). /decisions 직접 진입은 이 기능 선언에서 보완한다. 직접 주소 검증은 현재 TestConsoleNavigation의 ConsoleTaskAddress 사례가 소유한다(cmd/theora/contracts_test.go:440–445, cmd/theora/console_pages_contract_test.go:9–36). 담당: decision-list.

## 2. 명시 원천 저장

기존 events note를 확장하고 새 표·열·인덱스·별도 연결 정본은 만들지 않는다. D는 기존 decision event seq다.

store.Decision에 선택 SourceDecision/SourceInput을 추가한다. JSON의 source_decision/source_input은 양의 정수이고 부재는 키 생략이다. 후속 응답은 RecordDecision으로 새 D를 기록하면서 원 D와 특정 지시/사람 답의 task_inputs.id를 명시한다. source_input은 source_decision 없이 허용하지 않는다. 원 D와 과거 events는 수정하지 않는다. 앞서 존재하는 D만 가리키므로 참조 사슬은 순환하지 않는다.

기존 writer transaction에서 원 D가 실제 결정이며 실제 소유 Goal/Task가 같은지 검사한다. 같은 Task의 다른 run/attempt·parent/lane 사이 명시 참조는 허용한다. source_input은 같은 Task의 전달된 입력이고 해당 D의 판정 지시 또는 명시 연결 질문을 거친 사람 답이어야 한다. request_id의 숫자만 보고 decision/question 종류를 섞거나 질문 seq를 D로 오인하지 않는다. 없는 사건·다른 Task·비결정·다른 D/미전달 입력·잘못된 참조는 쓰기 없이 거부한다. 같은 run/call_id는 참조까지 같은 내용일 때만 같은 seq이며 참조 변경도 충돌이다. 검증·기록은 한 transaction이고 실패는 rollback한다. 기존 비참조 JSON 직렬화와 멱등 재처리를 유지한다.

기존 RecordAdvisorQuestion의 서명을 유지하고 같은 내부 writer를 쓰는 RecordDecisionQuestion을 추가한다. 새 메서드는 source_decision을 선택 note 필드로 저장한다. 두 경로는 같은 소유·참조·call_id 검증을 사용하며 무참조 질문은 기존 형태다. 연결은 D ← advisor_question.source_decision ← advisor_request(id=질문 seq, kind=question, 정확한 body/parent) ← 해당 자식의 human_question ← 표시 턴/사람 답이다. 기존 질문 확정·방 생성·표시·답 접수/전달의 writer·trigger·현재 실행 판정은 바꾸지 않는다.

공통 taskInputProjection은 일반 부모/lane 판정 입력과 명시 연결 질문의 사람 답에서 D와 입력 id를 일관되게 전달한다. 연결 없는 입력은 기존 본문을 유지한다. source_input 검증과 입력 투영이 같은 명시 원천 판정을 재사용한다. 모델 요청 본문 재파싱·새 전달 표시·활성 비트/질문 해소 SQL·대기 기한/상태 변경은 없다. 과거 참조를 표시한다고 현재 미답이나 실행을 되살리지 않는다.

## 3. 생산자와 조회/API

### 생산자

record_decision의 선택 source_decision/source_input과 ask_reviewer의 선택 source_decision은 선행 0 없는 양의 int64 범위 십진 문자열이다. 명시 빈 문자열·null·숫자형·음수·범위 초과는 비종료 인자 오류이며 생략은 기존 호출이다. agent.Decision과 별도 ReviewQuestion 및 Spec.AskReviewer를 확장해 잔존 ask_user용 Question 타입·스키마·의미와 분리한다. 엔진이 문자열을 검증·변환하고 run/Task/시각은 기존 바인딩·Clock에서 붙인다.

부모/lane record_decision의 참조를 모두 보존한다. lane에 질문 권한을 추가하지 않으며 부모가 lane D의 지시에 응답할 수 있다. 기존 비종료 기록·파일 게시·검토자 연결을 유지한다. 기본 구현자 계약은 특정 D의 후속 판단/질문에 source_decision을, 특정 입력을 반영/거절한 응답에는 source_input도 남기도록 안내한다. 모든 출력에 결정을 강제하거나 자동 응답·반영 성공을 생성하지 않는다. Markdown 렌더링과 독립 검토 자료에도 D/입력 참조를 남긴다. 새 도구·기본 계약을 후속 실행이 받아야 하므로 producer만 switch_on_merge=true다.

### 조회와 JSON

기존 DecisionList/DecisionDetail의 동일 투영·한 읽기 transaction을 유지한다. core/store/decision_history.go가 좁은 원천 연결 조회를 소유하고 decision_view.go가 호출한다. 과거 이력을 현재 미답 전용 reader로 자르지 않고 명시 seq·종류·body·parent·실제 Task로 읽는다. 새 상세 JSON은 다음과 같다. 식별자는 모두 십진 문자열, 배열은 빈 배열로도 제공한다.
- source_decision/source_input: 이 D가 응답일 때 들어오는 원천. 없으면 키 생략.
- responses: 이 D를 직접 가리키는 후속 결정의 seq/run_id/at/situation/choice/reason/source_input. seq 오름차순으로 모두 읽고 각 응답 D도 상세로 연다.
- questions: 이 D를 가리키는 질문의 seq/run_id/question/context와 advice 배열. advice는 해당 질문에 정확히 연결된 검토 실행의 run_id/request_id/status/result/instruction 등 기존 이력을 유지한다. human 결과에는 선택 human_question을 붙인다.
- human_question: 정본 seq/body/at, 실제 완료 표시가 있을 때만 chat_id/turn_id, answers 배열(input_id/source_event/body/at). answers는 기존 kind=human_answer·source_question으로 읽어 대화 답과 상세 tell 답, 별도 설계 run의 답도 포함한다. 접수와 구현 반영을 구별한다.
- response_status는 responses가 있으면 recorded, 없으면 unrecorded다. question_status는 questions가 있으면 linked, 없으면 unlinked다. 실행 중/answer/human/실패는 해당 advice의 상태다. 전체 결정의 기존 판정 필터 값은 유지한다.

성공 human 결과의 정본·인식 가능한 참조가 깨졌거나 SQL/취소가 실패하면 조회 오류다. 부재를 성공으로 만들거나 오류를 빈 연결로 숨기지 않는다. 방/표시가 삭제 또는 누락됐으면 정본 질문·답을 읽되 링크만 생략한다. 일반 TaskChat/task_chat과 D 관련 대화는 구별한다. 관계 없는 과거 기록은 정상 unrecorded/unlinked로 남는다. 검색은 기존 범위에 responses의 situation/choice/reason을 더한 대소문자 무시 리터럴 부분 일치다. 교집합·seq 내림차순·기존 50행 페이지·정확한 total/goal_options와 목록/상세 일관성을 유지한다. 페이지 크기는 기존 계약이며 새 성능 측정값이 아니다.

GET /api/decisions 및 /api/decision/<seq>의 경로·query 검증·Host/Fetch-Site/Funnel/no-store·등록 출처 read-only 경계는 유지한다. 기존 DecisionView embedding으로 새 JSON을 전달하며 불필요한 endpoint·capability·중복 DTO는 만들지 않는다. HTTP 테스트는 실제 원천 writer로 만든 두 임시 프로젝트의 동명 Task/동일 D에서 새 필드·출처·무쓰기·오류를 확인한다. 기존 embedding으로 충분하면 console_decisions.go는 수정하지 않는다.

## 4. 화면·탐색·착륙 인계

54-decision-tab.js와 views.js.d/42-decisions.js가 기존 패널·본문 Markdown/escape·스크롤을 사용한다. D의 한 줄 머리를 펼쳐 원천·상황·선택·근거·검토·응답·질문/답을 읽고 source_input과 D를 함께 보인다. 관련 대화는 실제 서버 chat/turn 신원으로 기존 방 탐색을 사용하며 질문 seq를 함께 표시한다. 본문 URL을 내부 링크로 승격하지 않는다. 일반 Task 대화와 라벨을 구별하고 보이는 결정 전문을 복사하며 숨은 로그/원본 토글은 드러내지 않는다.

최초 진입·dirty에서 조회하고 events/runs/task_inputs/design_chats/design_turns 신호를 기존 readPanels로 합친다. 숨은 탭은 dirty, 읽는 중 재무효화는 재조회다. 출처·Task·D·주소·serial로 늦은 응답을 버리고 펼침·스크롤·포커스를 유지한다. 첫 읽기 실패·빈 기록·이전 값의 갱신 실패와 마지막 확인 시각·다시 읽기를 구별한다. 새 polling·타이머는 없다.

목록은 기존 합의대로 주 내비 작업 이력 뒤 /decisions, 휴대폰 더 보기, 기존 layers 아이콘이다. decision-list가 cmd/theora/console_decisions.go의 기존 consoleDecisionRoutes에 GET /decisions의 shell 선언을 추가한다. 이미 합성된 기능 선언과 공통 index.html renderer를 소비하며 console_api.go나 console_routes.go에 주소별 예외·중앙 목록을 추가하지 않는다. 직접 진입·새로고침의 shell 본문·보안 헤더·메서드는 기존 주소 계약 검사에 포함한다.

단일 프로젝트만 읽고 전체 범위 진입은 시작 프로젝트를 기본으로 한다. 잘못되거나 사라진 출처를 다른 출처로 바꾸지 않는다. 공용 table.js의 D번호/Goal/Task/상황/선택/판정/시각 표에서 상황 열이 남는 폭을 받는다. 폭·키보드·세 상태 정렬을 재사용하며 받은 페이지 내 정렬임을 안내한다. 검색·Goal/판정 교집합·페이지·필터 지우기·데이터 없음/필터 결과 없음을 제공한다. 검색/필터 변경은 첫 페이지, 프로젝트 변경은 필터/선택/페이지 초기화다. 임시 필터/정렬은 프로젝트별 페이지 메모리, 검색/페이지는 기존 URL 관례다.

행/Enter는 /task/<goal>/<task>?source=<id>&from=decisions&decision=<seq>로 D를 연다. 첫 페이지 밖도 상세 API로 열고 다른 Task의 D면 안내하며 자동 이동하지 않는다. from=decisions를 라우팅·주소·닫기·뒤로·포커스 반환에서 같은 종류로 다뤄 검색/필터/페이지/스크롤/행 포커스를 보존한다. 기존 보드·이력·Goal/로그 탐색은 유지한다.

새 저장 계약을 쓰는 producer와 읽는 history는 서로를 소비하지 않으므로 둘 사이에 서술 순서·파일 겹침만의 deps는 없다. decision-tab의 최종 직접 deps는 decision-producers와 decision-history다. 완료된 decision-api의 직접 edge는 그 API를 확장·검증한 decision-history 소비로 대체한다. 두 done Task와 자동 goal-review는 생략하여 유지하고 엔진이 새 Task의 전체 검토 범위를 갱신한다. decision-list는 실제 탭의 특정 D/왕복 계약을 소비하므로 탭 의존을 유지한다.

후속은 실제 선행 merged_commit·producer의 Engine revision 포함 판정·착륙 source reader/필드를 대조해 보존 UI에 연결한다. 선행은 후보 검증·필드 위치를 summary로, 엔진은 병합 commit을 packet으로 제공한다. 새 인계 상태·도구·임의 재prepare는 만들지 않는다. 설계 저장/검토는 배정·착륙·Task 재시작의 실행이 아니다.

DESIGN 동기화: sources가 §5.2 입력 투영·§5.3 writer·§5.4 원천을, producers가 §7.3 도구·§7.7 결정 자료·§12.2 응답 계약을, history가 §5.2·§5.4 조회와 §18.6 상세 JSON을 같은 Task에서 고친다. tab은 §18.3·§18.6와 UI/UX 원칙 2, list는 §18.2의 결정 shell·§18.3·§18.4·§18.6를 고친다. 현행 동작과 이유만 쓰며 날짜·이력·Goal 설계 링크로 대신하지 않는다.

## 5. 제외

추론·자동 사람 답·과거 events 재작성·입력 전달만으로 반영 성공 표시, 새 정본/표/열/인덱스/역할/설정/worker/외부 서비스·전체 프로젝트 합산·편집/승인/삭제·통계/내보내기는 제외한다. 명시 참조 추가 외에 판정 정책·질문 게시/답 접수·현재 실행/활성 비트·대기 기한·Task 전이·재시작/병합은 바꾸지 않는다. 조율자 제거·한도/예산 폐지·실패 후 새 관점은 다른 Goal이다. theora.budget.json은 수정 허용/ touches에 넣지 않는다. 운영 DB·설정·자격·보존 worktree·사용자 미추적 자료·위키를 수정/삭제하지 않는다.

## 6. Task

width: tasks 5 chain 4 start 1 review-deps 0

카드는 새 Task 세 개와 미완료 UI 두 개만 포함한다. done decision-read/decision-api와 자동 goal-review는 생략하여 유지한다. 경로는 수정/생성 계획이며 모든 Task의 전체 검사는 gate가 한다.

**`decision-sources` — 결정 응답과 질문의 원천을 기록한다** (production 약 280줄). 읽기: 이 설계 §0–§3·§5–§6, DESIGN §3·§5.2–§5.4. 부족: 1-1·1-2·1-5. 완료 조건: TestDecisionSources는 실제 임시 DB에서 명시 D/입력 참조의 저장·같은 호출 멱등/참조 변경 충돌·다른 Task/비결정/없는 참조/다른 D 또는 미전달 입력 거부·같은 Task의 parent/lane/이전 attempt 참조·별도 연결 commit/재Open·실패 rollback을 검사한다. 기존 TaskInputDelivery에 일반 부모/lane 지시와 연결 질문의 사람 답에서 D/입력 신원·전달 표식/질문 해소/원문 불변 사례를 추가한다. 허용 경로: core/store/decisions.go, core/store/advisor_flow.go, core/store/decision_links.go, core/store/task_input_delivery.go, core/store/decision_links_test.go, core/store/task_input_delivery_test.go, docs/core/design/05-storage.md, docs/core/TESTS.md. touches: core/store/decisions.go, core/store/advisor_flow.go, core/store/decision_links.go, core/store/task_input_delivery.go, docs/core/design/05-storage.md, docs/core/TESTS.md. deps: 없음. checks: []. RecordAdvisorQuestion의 기존 서명을 유지하고 §2의 RecordDecisionQuestion과 공통 내부 검증을 제공한다. DESIGN §5.2·§5.3·§5.4를 고친다.

brief — 이유: 관계를 생산할 때 기록하지 않으면 화면이 확정할 수 없다. 결과: 같은 Task의 D·입력에 명시 연결된 영속 응답/질문을 얻는다. 방법: 기존 event writer transaction과 공통 입력 투영을 확장한다.

규칙: decision-view 설계 §0–§3·§5–§6과 DESIGN §3·§5.2–§5.4를 읽는다. 응답·질문·일반 부모/lane 입력의 같은 원인을 함께 처리한다. 새 표/열/인덱스·과거 event 변경·활성 비트/현재 질문/상태 전이는 바꾸지 않는다. 필요한 공개 필드/RecordDecisionQuestion만 추가하고 기존 무참조 호출·JSON·멱등을 유지한다. 임시 자료로 검사한다. 전체 검사는 gate가 한다.

**`decision-producers` — 후속 판단과 질문에 D 참조를 붙인다** (production 약 260줄). 읽기: 이 설계 §0–§3·§5–§6, DESIGN §3·§5.3–§5.4·§7.3·§7.7·§12.2·§15.4. 부족: 1-1·1-2·1-5·1-8. 완료 조건: agent의 TestDecisionRecord/TestAdvisorFlow에 선택 십진 문자열 참조의 schema/콜백 보존·잘못된 값의 비종료 거부·생략 호출을 추가한다. engine의 TestDecisionProducers는 scripted provider·임시 DB로 부모/lane 응답·관련 질문·사람 답에 대한 후속 응답을 실제 생산해 원천/입력 신원·중단 뒤 동일 호출의 동일 seq·Markdown/검토 자료의 참조를 확인한다. 허용 경로: core/agent/decision.go, core/agent/advisor.go, core/agent/schema.go, core/agent/types.go, core/agent/contract_decision_record_test.go, core/agent/advisor_flow_test.go, core/engine/decisions.go, core/engine/decision_advisor.go, core/engine/decision_producers_test.go, roles/implementer/agent.md, roles/implementer/tools.md, docs/core/design/07-agent.md, docs/core/design/12-roles.md, docs/core/TESTS.md. touches: core/agent/decision.go, core/agent/advisor.go, core/agent/schema.go, core/agent/types.go, core/engine/decisions.go, core/engine/decision_advisor.go, roles/implementer/agent.md, roles/implementer/tools.md, docs/core/design/07-agent.md, docs/core/design/12-roles.md, docs/core/TESTS.md. deps: decision-sources. 소비 계약: store.Decision 참조 필드·RecordDecisionQuestion·입력의 D 신원. checks: []. switch_on_merge: true. 후속이 새 도구/기본 역할 계약으로 실행되도록 기존 교체를 사용한다. DESIGN §7.3·§7.7·§12.2를 고친다. summary에 실제 후보 revision·필드 위치·검증 원문을 적고 최종 병합 hash는 엔진 packet으로 전달한다.

brief — 이유: 저장 지원만 있어서는 실제 연결이 생산되지 않는다. 결과: 구현자가 명시 참조를 사용하는 도구와 기본 계약을 받는다. 방법: 기존 schema·바인딩·결정 렌더링·역할 안내를 연결한다.

규칙: decision-view 설계 §0–§3·§5–§6과 DESIGN §3·§5.3–§5.4·§7.3·§7.7·§12.2·§15.4를 읽는다. 별도 ReviewQuestion과 Spec.AskReviewer로 ask_user용 Question을 변경하지 않는다. callback 준비 변경은 §3.5를 따르며 단언은 약화하지 않는다. 부모/lane 기록·렌더링·독립 검토 자료를 함께 맞추고 lane 질문 권한·새 도구/역할/자동 응답을 추가하지 않는다. 전체 검사는 gate가 한다.

**`decision-history` — 결정별 응답과 질문을 조회로 잇는다** (production 약 290줄). 읽기: 이 설계 §0–§5, DESIGN §3·§5.2–§5.4·§18.2·§18.6·§20.3. 부족: 1-2·1-3·1-4·1-5. 완료 조건: TestDecisionHistory는 실제 원천 writer의 여러 D·응답·질문·검토 이력·표시/삭제 방·대화/상세 tell 답에서 직접 연결·seq 순서·십진 신원·검색·이전 attempt 이력·무참조 과거 자료를 검사한다. 다른 Task/D·동일 시각/본문·일반 방 제외, 별도 commit/재Open·한 snapshot·조회 전후 원천/상태 불변·깨진 참조/SQL 오류를 확인한다. 기존 TestDecisionView/TestConsoleDecisionRead를 확장해 두 임시 출처의 새 JSON과 기존 필터/페이지/404/보안·read-only 계약을 검사한다. 허용 경로: core/store/decision_view.go, core/store/decision_history.go, core/store/decision_history_test.go, core/store/decision_view_test.go, cmd/theora/console_decisions.go, cmd/theora/console_decisions_contract_test.go, docs/core/design/05-storage.md, docs/core/design/18-console.md, docs/core/TESTS.md. touches: core/store/decision_view.go, core/store/decision_history.go, docs/core/design/05-storage.md, docs/core/design/18-console.md, docs/core/TESTS.md. deps: decision-sources. 소비 계약: 저장된 source_decision/source_input·RecordDecisionQuestion 원문·입력의 참조 판정. checks: []. done read/API 카드는 변경하지 않는다. 저장 계약만 소비하므로 producer 의존은 없다. DESIGN §5.2·§5.4·§18.6을 고친다. 기존 embedding으로 충분하면 console_decisions.go는 수정하지 않는다. summary에 실제 후보 revision·DecisionList/DecisionDetail·확정 JSON/소유 위치·검증 원문을 적는다.

brief — 이유: 현재 조회는 연결 여부를 고정해 실제 기록을 표시하지 못한다. 결과: D별 명시 응답·질문·사람 답을 같은 출처 API에서 읽는다. 방법: 기존 읽기 transaction·투영·HTTP embedding을 확장한다.

규칙: decision-view 설계 §0–§5와 DESIGN §3·§5.2–§5.4·§18.2·§18.6·§20.3을 읽는다. 종류/body/부모/실제 Task를 확인하고 현재 미답 reader로 과거를 자르지 않는다. 답은 source_question으로 읽어 별도 설계 run도 포함한다. 새 표/열/endpoint/보충 writer·추론 연결·일반 방 승격은 금지한다. 검색/페이지/상세는 동일 투영이며 필요한 공개 조회 타입만 추가한다. 전체 검사는 gate가 한다.

**`decision-tab` — Task 상세에 결정 탭을 더한다** (Go 약 40줄·화면 약 260줄). 읽기: 이 설계 §0–§6, DESIGN §3·§14.2·§18.3·§18.6·§7.7·§15.4, UI 디자인 표준 §3–§5, UI/UX 원칙 2·5·6·11–14. 부족: 1-6·1-8. 완료 조건: TestConsoleDecisionTab은 기존 Go runner로 console_decision_tab_test.mjs를 실행해 탭 키보드/기억/숨김/복사·D 펼침/전문/판정/여러 응답/질문/사람 답·관련 대화와 별도 Task 대화 구별·빈/실패/다시 읽기·지연 응답 폐기·읽기 중 tables 재무효화/숨은 탭 복귀·갱신 뒤 펼침/스크롤/포커스를 검사한다. 원본 로그·지시 초안은 유지하며 실제 선행 필드와 새 연결 fixture로 검증한다. 허용 경로: cmd/theora/console/index.html, cmd/theora/console/console.js.d/14-panels.js, cmd/theora/console/console.js.d/50-detail.js, cmd/theora/console/console.js.d/54-decision-tab.js, cmd/theora/console/console.js.d/70-screen.js, cmd/theora/console/views.js.d/42-decisions.js, cmd/theora/console/console.css.d/15-decisions.css, cmd/theora/console_decision_tab_test.go, cmd/theora/console_decision_tab_test.mjs, core/lang/, docs/core/design/18-console.md, docs/core/uiux-principles.md, docs/core/TESTS.md. touches: cmd/theora/console/index.html, cmd/theora/console/console.js.d/14-panels.js, cmd/theora/console/console.js.d/50-detail.js, cmd/theora/console/console.js.d/54-decision-tab.js, cmd/theora/console/console.js.d/70-screen.js, cmd/theora/console/views.js.d/42-decisions.js, cmd/theora/console/console.css.d/15-decisions.css, core/lang/en/detail.json, core/lang/ja/detail.json, core/lang/zh-Hans/detail.json, core/lang/zh-Hant/detail.json, docs/core/design/18-console.md, docs/core/uiux-principles.md, docs/core/TESTS.md. deps: decision-producers, decision-history. 소비 계약: 실제 명시 참조 생산/새 기본 도구 계약과 DecisionDetail의 responses/questions·답/대화 신원. checks: []. 새 문구 영역은 detail이다. DESIGN §18.3·§18.6와 UI/UX 원칙 2를 고친다. 착륙 뒤 확인은 §0을 따른다.

brief — 이유: 로그만으로 판단과 후속 방향을 찾기 어렵다. 결과: Task의 결정과 명시 연결 이력을 별도 탭에서 읽는다. 방법: 보존 UI를 기존 상세 패널·읽기 API·표 변경 신호에 연결한다.

규칙: decision-view 설계 §0–§6과 DESIGN §3·§14.2·§18.3·§18.6·§7.7·§15.4 및 UI 기준을 읽는다. A 재질문/미기록만으로 완료 대체를 하지 않는다. 실제 선행 merged_commit/Engine revision·reader를 대조하고 기존 보존 작업을 정상 엔진 합류·재진입으로 이어 간다. 임의 재prepare/worktree 삭제는 하지 않는다. 새 문구는 detail, 원문은 번역/실행하지 않는다. Node는 runConsoleBrowser만 쓰고 os/exec·스타일/px/뷰포트 sweep을 추가하지 않는다. 전체 검사는 gate가 한다.

**`decision-list` — 프로젝트 결정을 표에서 찾아 연다** (Go 약 40줄·화면 약 290줄). 읽기: 이 설계 §0·§3–§6, DESIGN §3·§14.2·§18.2–§18.4·§18.6, UI 디자인 표준 §3–§5, UI/UX 원칙 2·3·5·6·11–14. 부족: 1-7·1-9. 완료 조건: TestConsoleDecisionList는 기존 Go runner로 console_decision_list_test.mjs를 실행해 메뉴/직접 주소/단일 프로젝트·Goal/판정/응답 포함 검색 교집합/필터 지우기/페이지·페이지 내 세 상태 정렬·첫 페이지 밖 특정 D 열기·닫기/뒤로의 동일 목록/포커스/스크롤·외부 출처 전환/지연 응답/표 변경/숨은 페이지 복귀/실패 표시를 검사한다. 다른 Task D는 안내하고 자동 이동하지 않는다. TestConsoleNavigation의 ConsoleTaskAddress 사례에 /decisions 직접 주소의 shell 본문·CSP/no-store·POST 405/Allow: GET 검증을 추가한다. cmd/theora/console_decisions.go의 기존 consoleDecisionRoutes가 GET /decisions의 shell 선언을 소유한다. 공통 console_api.go와 console_routes.go는 수정하지 않는다. 허용 경로: cmd/theora/console/index.html, cmd/theora/console/table.js, cmd/theora/console/console.js.d/02-route.js, cmd/theora/console/console.js.d/06-board-data.js, cmd/theora/console/console.js.d/08-route-apply.js, cmd/theora/console/console.js.d/32-view.js, cmd/theora/console/console.js.d/55-decision-list.js, cmd/theora/console/console.js.d/54-decision-tab.js, cmd/theora/console/console.js.d/68-events.js, cmd/theora/console/console.js.d/70-screen.js, cmd/theora/console/views.js.d/42-decisions.js, cmd/theora/console/console.css.d/15-decisions.css, cmd/theora/console_decisions.go, cmd/theora/console_pages_contract_test.go, cmd/theora/console_decision_list_test.go, cmd/theora/console_decision_list_test.mjs, core/lang/, docs/core/design/18-console.md, docs/core/TESTS.md. touches: cmd/theora/console/index.html, cmd/theora/console/table.js, cmd/theora/console/console.js.d/02-route.js, cmd/theora/console/console.js.d/06-board-data.js, cmd/theora/console/console.js.d/08-route-apply.js, cmd/theora/console/console.js.d/32-view.js, cmd/theora/console/console.js.d/55-decision-list.js, cmd/theora/console/console.js.d/54-decision-tab.js, cmd/theora/console/console.js.d/68-events.js, cmd/theora/console/console.js.d/70-screen.js, cmd/theora/console/views.js.d/42-decisions.js, cmd/theora/console/console.css.d/15-decisions.css, cmd/theora/console_decisions.go, core/lang/en/detail.json, core/lang/ja/detail.json, core/lang/zh-Hans/detail.json, core/lang/zh-Hant/detail.json, docs/core/design/18-console.md, docs/core/TESTS.md. deps: decision-tab. 소비 계약: 특정 D의 탭 열기/펼침과 목록 왕복 문맥. checks: []. 새 문구 영역은 detail이다. DESIGN §18.2의 결정 shell·§18.3·§18.4·§18.6을 고친다. 착륙 뒤 관찰은 §0이다.

brief — 이유: 여러 Goal의 판단을 Task마다 열어 찾고 있다. 결과: 프로젝트 결정을 검색·필터해 같은 D 상세로 왕복한다. 방법: 결정 기능의 shell 선언과 기존 onScreen·table.js·출처·history·SSE를 연결한다.

규칙: decision-view 설계 §0·§3–§6과 DESIGN §3·§14.2·§18.2–§18.4·§18.6 및 UI 기준을 읽는다. /decisions는 기존 consoleDecisionRoutes에 shell로 선언하며 공통 처리부에 주소별 예외를 추가하지 않는다. 새 문구는 detail이며 기존 공용 키를 수정하지 않는다. 읽기 화면에 답/승인 기능을 추가하지 않는다. from=decisions와 decision query를 같은 탐색 소유점에 연결해 기존 보드/이력/대화 왕복을 유지한다. Node는 기존 Go runner만 쓰고 모양 수치 단언은 하지 않는다. 전체 검사는 gate가 한다.

## 남은 작업의 책임 경계

이미 완료한 decision-sources/decision-producers/decision-history와 탭은 재구현하거나 다른 Goal에 다시 배정하지 않는다. 남은 decision-list는 완성된 원천 reader와 탭 탐색만 소비한다. 결정 기록·질문 생산 인터페이스 유지 책임은 decide-and-record/advisor의 실제 소유 경계다. 대기·입력 전달·판정 정책과 알림 비용 생산을 화면 Goal로 가져오지 않는다.

## 전체안과 함께 확인할 Goal

상위 결과와 책임 분할은 https://github.com/almightie0214/igor-theora/issues/945 이다. 2026-10-30 사용자는 완료 작업과 기존 Goal id를 보존하고 남은 사양·선행을 공동 수정하며, 등록 때 함께 확인할 Goal을 명시하도록 지시했다. 이 단락은 실행 선행을 추가하지 않는다.

책임: simplify-landing=upstream 착륙, simplify-exec-control=실행 선택, no-preempt=빈자리 배정, free-commands=Task 명령 승인 제거, telegram-to-push=알림 전송·구독·journal, decide-and-record=결정/개발 자산 기록, advisor=구현 중 판단·입력·대기, escalate-chat=사람 답 대화 접수, unbounded-runs=토큰/시간·규모 예산 폐지와 Jev 비용 정책, fresh-attempt=실패 뒤 모델/대화·분할·attempt 정책, decision-view=결정 조회·표시, remove-coordinator=남은 조율자 제거, operator-handbook=사람 규칙·등록 설계 문맥.

같이 확인할 현재 Goal id: simplify-landing, simplify-exec-control, no-preempt, free-commands, telegram-to-push, decide-and-record, advisor, escalate-chat, unbounded-runs, fresh-attempt, decision-view, remove-coordinator, operator-handbook.

완료 Task는 당시 계약의 착륙 증거로 읽으며 정의·commit·검증을 바꾸지 않는다. 예산 보존 같은 중간 계약을 전체안보다 우선시하여 뒤의 제거 Goal을 막지 않는다. 후속이 실제 소비하는 계약만 deps로 둔다. 단순한 파일 겹침·등록 순서·문맥 묶음은 deps가 아니다. 원본 fresh-perspective/no-run-limits/drop-maestro/operator-brief는 닫힌 역사이며 활성 대체 Goal로 작업을 중복 등록하지 않는다.

related_goals 지원 코드가 착륙하면 이 명시 목록 중 자기 자신을 뺀 id를 각 미완료 Goal의 관련 문맥으로 저장한다. 완료 Goal의 필드는 수정하지 않는다. 그 전에도 이 전체 책임표를 읽고 사양을 공동 대조한다.
