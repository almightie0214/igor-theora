# 결정 기록을 콘솔에서 모아 본다 (decision-view)

프로젝트의 구현 결정을 읽기 전용 목록과 Task 상세의 별도 결정 탭에서 보고, 실제 기록으로 연결된 판정·응답·사람 넘김 대화를 따라간다.

## 0. 결과

원래 요청은 https://github.com/almightie0214/igor-theora/issues/945 의 13번 검토·초안 작성이다. 사용자는 화면 전용 Goal을 선택했고, 5·6·7번이 등록됐으므로 실제 선행 Task를 확인하도록 요청했다. Task 상세에는 개요의 구역 대신 **별도 결정 탭**을 추가하기로 했다. 사양 추가이며 착륙한 Task의 결함 수정이 아니므로 defect_of는 없다.

관찰 가능한 결과:
- Task 상세의 로그·개요·결정·Goal 중 결정에서 D번호별 상황·고른 것·근거·작성 실행·검토자(advisor) 판정·구현자 응답·연결 대화를 읽는다. 기본 탭은 로그이며 기존 탭 선택 기억을 유지한다.
- 주 내비의 결정 메뉴에서 한 프로젝트를 골라 모든 Goal·Task의 결정 이력을 한 표로 본다. 완료·닫힘·이전 attempt·lane 결정도 포함하고 Goal·판정 필터와 검색을 제공한다. 표에서 특정 결정을 열면 그 Task의 결정 탭에서 같은 D를 펼친다.
- D번호는 5번의 event seq 그대로다. 6번의 판정·응답과 7번의 대화를 원천 식별자로 연결하며, 같은 Task라는 이유나 가까운 시각만으로 다른 결정을 묶지 않는다. 미기록·진행 중·실패·연결 없음은 성공과 구별한다.
- 조회·검색·필터·펼침·탭 전환은 결정·질문·답·Task 상태를 쓰지 않는다. 답하거나 지시하는 기능을 추가하지 않는다.

선행은 G-460 decide-and-record, G-461 advisor와 G-462 escalate-chat의 현재 저장 계약을 읽어 확인한다. decision-read는 escalate-chat/answer-question을 직접 기다려 질문·Task 방·명시 답의 연결 reader를 소비한다. 그 선행 사슬로 필요한 결정/질문 저장 계약도 확보한다. 알림·회고 집계·역할 안내와 전체 Goal 리뷰를 이 조회 projection의 필수 입력으로 두지 않는다. 실제 base reader와 원천 식별자를 쓰며 등록 자체를 구현·검사 완료 증거로 간주하지 않는다.

검증 시점·담당·환경:
- 검토 전 자동 계약: 구현자가 임시 프로젝트 DB·임시 홈·읽기 전용 연결·가짜 입력으로 §6의 저장 조회/HTTP/DOM 계약을 구현한다. Node 실행은 기존 Go browser runner만 사용한다. 전체 검사는 gate가 한다. 기존 `theora.gate.json`을 유지하며 추가 checks는 모두 []다. 이번 설계 대화에서는 테스트·빌드·gate를 실행하지 않았다.
- 검토자는 원래 사용자 요청과 이 설계, 실제 base의 선행 소유점·후보 diff·gate 원문을 대조한다. 필요한 테스트를 없애거나 소스 문자열·px 단언으로 대신하지 않는다.
- 착륙 뒤 운영 관찰: 운영 세션이 신판본 UI와 격리된 결정 fixture 프로젝트에서 목록→특정 D→대화→뒤로, 필터/검색/페이지·긴 글·빈 목록·오류·실시간 판정 변경을 확인한다. [UI 디자인 표준](../../docs/core/ui-design-standard.md)의 모양과 [UI/UX 원칙](../../docs/core/uiux-principles.md)의 동작에 대조하고 [REVIEW-PROTOCOL §8](../../docs/core/REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자)에 따라 1440×900·1024×768·390×844 × 라이트/다크를 캡처한다. 환경·revision·캡처·확인/미확인 항목을 `.theora/evidence/decision-view/`에 남기고 사용자에게 보낸다. 실제 터치·IME·보조기기 사용감은 자동 확인과 구별해 미확인으로 남기며 검토 전 사람 검사로 요구하지 않는다. 현재 이 관찰은 미실행이다.

## 1. 부족한 것과 재사용할 근거

아래 인용은 이번 저장 전에 직접 읽었다. 확인한 main HEAD는 `6947a486415d79ac193a8816ecba7c4cf624e171`이며 status에는 요청과 무관한 `?? benchmarks/frontier/`가 있었다. 그 자료는 읽거나 변경하지 않았다.

1-1. 현재 화면/API 경로는 Task·로그·설계 대화를 제공하지만 결정 조회/화면은 없다(`cmd/theora/console_api.go:55–102`). 첫 화면의 읽기 연결은 등록 출처 해석·read-only 경계를 재사용할 수 있다(`cmd/theora/console_project_detail.go:14–43`). 담당: decision-api, decision-list.
1-2. Task 탭의 허용값과 표시/복사 분기는 log·goal·task에 고정돼 있다(`cmd/theora/console/console.js.d/14-panels.js:89–115`, `cmd/theora/console/index.html:78–79`). 현행 DESIGN과 동작 원칙도 세 탭을 명시한다(`docs/core/design/18-console.md:164–168`, `docs/core/uiux-principles.md:31–36`). 탭을 추가하면서 숨김·키보드·기억·복사 대상을 함께 맞춰야 한다. 담당: decision-tab.
1-3. 5번 등록 설계의 원천은 events note와 D<seq>이며 Task Markdown은 렌더링이다(`docs/design/decide-and-record.md:37–43`). 6번은 요청/결정 원천을 가진 task_inputs, 자식 판정, 관련 record_decision 응답을 약속한다(`docs/design/advisor.md:102–112,122–130`). 이들을 통합한 읽기 projection이 필요하다. 이는 선행 계약 확인이지 아직 없는 구현의 작동 관찰이 아니다. 담당: decision-read.
1-4. 7번 등록본 §2–§4의 Task 대화 연결은 design_chats.task_goal_id/task_id와 design_turns.task_question_seq이며 질문은 human_question 정본이다(이번 `theora goal show escalate-chat` 직접 확인). 현재 checkout schema의 runs/events에는 이력·parent_run이 있지만 Task 대화 연결은 아직 없다(`core/store/schema.sql:36–55,103–120`). 선행 이후 실제 소유 reader로 질문/대화를 연결해야 하고 새 표나 Markdown 재파서는 필요하지 않다. 담당: decision-read, decision-api.
1-5. SSE 표 변경에 따른 상세 재조회는 활성 탭을 구별하고 읽는 중 변경을 합쳐 다시 읽는다(`cmd/theora/console/console.js.d/70-screen.js:2–47`). 결정 탭·목록의 관련 표 무효화와 외부 출처 복귀 조회를 여기에 붙여야 한다. 담당: decision-tab, decision-list.
1-6. 목록 상세의 출처·주소·스크롤은 기존 라우팅이 소유하지만 from은 tasks/done 두 가지다(`cmd/theora/console/console.js.d/02-route.js:19–32,51–68`, `08-route-apply.js:11–18,35–53`). 검색·프로젝트 입력과 표 정렬 이벤트도 기존 화면을 전제로 한다(`68-events.js:56–75,134–135`). 새 목록에서 D를 연 뒤 뒤로 갔을 때 보드/작업 이력으로 바뀌지 않도록 같은 소유점을 확장한다. 담당: decision-list.
1-7. 공용 표가 열 폭·세 상태 정렬을 소유한다(`docs/core/design/18-console.md:111–119`). 작업 이력은 50행 페이지다(`cmd/theora/console_project_data.go:214–229`). 새 결정 표는 이 페이지 크기와 공용 틀을 재사용한다. 이는 기존 관례 재사용이며 성능 측정으로 정한 한도가 아니다. 전체 기록 수를 잘라 버리는 상한은 두지 않는다. 담당: decision-read, decision-list.

## 2. 원천과 읽기 소유권

`core/store/decision_view.go`는 콘솔용 결정 조회의 소유점이다. 5번의 `core/store/decisions.go`, 6번의 `human_question`·`task_input`과 확정 판정 기록, 7번의 `task_chat` 연결 reader를 실제 base에서 읽어 재사용한다. 이름·JSON을 이 설계에서 추측해 별도 정본으로 고정하지 않는다. 공개 조회 타입/메서드 추가는 이 Task가 명시 허용하되 공개 interface·새 패키지·표·열·view·인덱스·writer는 만들지 않는다. 등록 선행의 실제 계약이 연결에 필요한 정보를 제공하지 않으면 시각/본문 추론으로 우회하지 말고 차이를 보고한다.

한 프로젝트 안에서 목록과 상세는 동일한 투영 함수를 쓴다. 출처는 HTTP 계층이 붙이고 정체성은 `(project,goal,task,decision seq)`다. seq와 run/요청 식별자는 JSON에서 십진 문자열로 보내 JavaScript 정수 정밀도에 의존하지 않는다. D는 재번호를 붙이지 않는다.

목록 조회는 같은 읽기 transaction에서 행·전체 건수·Goal 후보를 계산한다. 완료/닫힘을 제외하지 않고 원천 부모 구현 run을 통해 lane의 실제 Goal/Task·attempt·round를 찾는다. 예약 자식 Goal 이름을 제품 Task로 노출하지 않는다. 필터는 페이지를 자르기 전에 적용한다. 기본 순서는 결정 seq 내림차순이고 결정 시각 동률도 이 순서로 정한다. 페이지당 50개이며 끝 이후 페이지는 빈 행과 정확한 total/page를 돌려준다. 전체 보존 개수 상한·자동 삭제·새 pagination 설정은 없다.

상세 투영은 상황·choice·reason·paths·작성 run/lane·attempt/round·시각, 원천 결정에 연결된 판정 요청과 확정 결과/오류 이력, 실제 연결된 구현자 응답, 질문과 대화 연결을 포함한다.
- 판정은 6번의 같은 원천 요청 수명과 확정 결과를 사용한다. 대기·실행 중·ok·redirect·실패·미기록을 구분한다. 목록 필터 값은 waiting/running/ok/redirect/error/unrecorded이며 상세에는 재시작에 따른 실패/재처리 이력도 남긴다. 가장 최근 시각의 임의 advisor run을 고르지 않는다.
- 구현자 응답은 원천 결정/지시 식별자로 실제 연결된 record_decision 등 명시 기록만 표시한다. 다음 모델 응답이 왔다는 이유로 반영 완료라 쓰지 않는다. 연결 응답이 없으면 미기록이고 원래 run을 읽는 길은 남긴다. 선택·거절 판단이나 관계를 LLM으로 만들지 않는다.
- 원천 결정에 연결된 질문이 있을 때만 사람 넘김 대화로 표시한다. 7번 방 연결과 대상 존재를 확인한다. 같은 Task 방만 존재하고 해당 D와 질문의 관계가 없으면 별도의 Task 대화 링크로 구별하고 이 결정의 넘김으로 표시하지 않는다. 방이 삭제됐으면 링크 없이 대화 없음으로 표시하고 새 방을 만들지 않는다.
- 원천의 인식 가능한 결정/판정 기록이 깨졌으면 식별 가능한 D와 오류를 보여 주거나 해당 조회 오류를 반환한다. 이를 빈 목록/ok로 바꾸지 않는다. 일반 note·설계 대화 선택 카드·다른 Task 기록을 결정으로 해석하지 않는다. Markdown 파일의 부재/내용 수정은 DB 결정 조회 결과를 바꾸지 않는다.

검색은 D번호·Goal/Task id/제목·상황·선택·근거·연결 판정 instruction·명시 응답의 대소문자 무시 부분 일치다. 원문을 실행하거나 SQL LIKE 와일드카드 의미로 사용하지 않고 쿼리를 바인딩한다. 새 검색 엔진·요약 생성·외부 전송은 없다. 검색·Goal·판정 필터의 교집합을 적용한다.

## 3. HTTP와 실패 경계

새 경로는 GET `/api/decisions`와 GET `/api/decision/<seq>`다. 공통 Host·Funnel·Sec-Fetch-Site·no-store 경계를 유지한다. `project`는 등록 출처 ID를 1회 받고 생략하면 시작 프로젝트다. 파일 경로·프로젝트 이름을 DB 경로로 받지 않는다. 기존 sources.resolve/open으로 선택한 프로젝트의 read-only Store만 열고 조회 뒤 닫는다. 엔진이 꺼져도 저장 자료를 읽는다. 지원하지 않는 선행 schema·조회 실패는 오류이며 read 중 Open/migration이나 빈 결과 대체를 하지 않는다.

`/api/decisions` 허용 query는 project·goal·task·verdict·q·page다. 각 키는 최대 1회, task는 goal과 함께, page는 양의 정수다. goal/task 형식은 기존 Task parser, verdict는 §2의 고정 값만 받는다. 모르는 키·중복·인코딩 오류·잘못된 값은 400이다. 유효한 필터의 결과 없음은 200 빈 rows, 없는 프로젝트는 기존 출처 오류 규칙을 따른다. 응답은 project·rows·total·page·goal_options다. rows는 목록에 필요한 요약과 원천 식별자이며 상세 전체를 중복 전송하지 않는다.

`/api/decision/<seq>`는 project 외 query를 거부하며 seq는 양의 십진 정수다. 해당 프로젝트의 실제 결정이 아니면 404이고 다른 이벤트/Task의 결과를 대신 돌려주지 않는다. 상세의 링크는 조회한 출처·원천 ID로 서버가 구성할 자료만 준다. 모델 본문의 임의 URL을 내부 대화 링크로 승격하지 않는다. POST/PUT/DELETE는 405와 Allow다. 두 GET은 events·입력 전달 표시·질문 해소·읽음·대화·상태를 쓰지 않는다.

`console_decisions.go`가 검증·출처 해석·store 호출·HTTP 응답을 맡고 `console_api.go`는 알려진 경로/dispatch만 연결한다. Task 일반 상세와 로그 응답에 모든 결정 본문을 끼워 넣지 않는다. DESIGN §18.2와 §18.6에 현행 HTTP/읽기 규칙을 같은 Task에서 적는다.

## 4. 화면·탐색·갱신

### Task 결정 탭

기존 탭 순서를 로그·개요·결정·Goal로 바꾼다. 결정의 내부 값은 decision이며 기본 로그·기존 저장 선택을 유지한다. 탭 버튼의 ARIA·화살표/Home/End 이동·선택 기억·패널 숨김·복사 대상을 함께 맞춘다. 새 탭 때문에 다른 패널이 동시에 보이거나 로그 원본 토글이 나타나지 않는다.

`54-decision-tab.js`와 `views.js.d/42-decisions.js`가 읽기 상태와 표현을 맡는다. 활성 Task의 결정을 페이지로 읽고 D번호·상황 요약·선택 요약·판정이 있는 한 줄 머리를 펼쳐 전문을 읽는다. 열기/Enter/Space로 D를 펼치며 원천·상황·고른 것·근거·판정·응답·대화 링크를 라벨과 함께 보인다. 긴 글은 읽는 본문으로 줄바꿈하고 카드 격자나 그림자를 더하지 않는다. 페이지를 바꾸어도 선택 D의 독립 상세는 읽을 수 있다. 직접 지정한 D가 현재 첫 페이지에 없어도 상세 API로 찾아 펼치며 다른 Task의 D면 안내하고 자동 이동하지 않는다.

탭 최초 진입·dirty 상태에서만 읽고 숨은 탭의 갱신은 dirty로 모은다. 원천 표 events/runs·선행 task_inputs·design_chats/design_turns의 기존 tables 신호를 소비한다. 상세/목록 요청은 출처·Task·D·주소·serial로 늦은 응답을 버리고 읽는 동안 온 무효화를 한 번 더 읽는다. 갱신 뒤 펼친 D·스크롤·포커스를 유지한다. 실패하면 이전 값과 마지막 확인 시각·실패를 함께 남기며 첫 조회 오류와 빈 기록을 구분하고 다시 읽기 동작을 둔다. 새 타이머·polling·worker는 없다.

### 프로젝트 결정 목록

`/decisions` 화면을 주 내비의 작업 이력 뒤에 두고 휴대폰에서는 기존 탐색 더 보기 메뉴에 둔다. 기존 layers 아이콘을 재사용하며 별도 아이콘 체계를 만들지 않는다. 헤더의 프로젝트 선택은 이 화면에서 전체 대신 프로젝트 선택 안내를 보인다. 메뉴 진입은 현재 고른 단일 프로젝트를 유지하고, 전체 범위에서 들어오면 시작 프로젝트를 기본으로 한다. 직접 URL에 출처가 없을 때도 시작 프로젝트이며, 잘못되거나 사라진 출처는 오류이지 다른 프로젝트로 조용히 바꾸지 않는다. 전체 프로젝트 합산은 하지 않는다.

`55-decision-list.js`가 onScreen 등록·페이지·필터·검색·그리기를 소유한다. 공용 table.js의 새 decisions 정의로 `D번호 / Goal / Task / 상황 / 선택 / 판정 / 시각`을 그린다. 남는 폭은 상황 열이 받고 각 셀은 한 줄로 비교한다. 모든 전문은 해당 D의 Task 탭에서 읽는다. 표의 기존 열 폭·경계·키보드·세 상태 정렬을 재사용하며 정렬은 받은 페이지의 DOM 정렬이다. 페이지 전체 기본 순서는 서버의 seq 내림차순이고 페이지 내 정렬임을 안내한다. 새 표 구현·독자적인 폭 계산은 없다.

Goal·판정은 머리 도구의 단일 선택 필터, 검색은 기존 헤더 검색을 사용한다. 필터/정렬은 프로젝트별 페이지 메모리이며 재그리기·상세 왕복에 유지하고 새로고침/프로젝트 변경 때 기본으로 돌아간다. 검색·페이지는 기존 목록 URL 관례를 따르고 검색/필터 변경은 첫 페이지로 간다. 프로젝트를 바꾸면 이전 응답을 버리고 필터·페이지·선택 D를 초기화한다. 데이터 자체가 없음과 필터 결과 없음은 다른 안내이며 후자에 필터 지우기를 둔다.

행 활성화와 Enter는 `/task/<goal>/<task>?source=<id>&from=decisions&decision=<seq>`에 목록 project/q/page 문맥을 보존해 들어간다. decision은 양의 십진 문자열이며 이 값이 있으면 결정 탭을 한 번 선택하고 그 D를 펼친다. from=decisions를 라우팅·Task 주소 생성·닫기·브라우저 뒤로·포커스 반환까지 같은 목록 종류로 처리한다. tasks의 넓은 주소 판정이 이를 먼저 가로채지 않게 한다. 목록 위 상세 분할·좁은 화면 전체 폭·inert는 기존 패널을 재사용한다. 닫기/뒤로는 같은 필터·페이지·스크롤과 연 D 행 포커스로 돌아간다. 다른 Task 열기·Goal 링크·로그 run 링크는 기존 의미를 유지한다.

화면 검색·프로젝트·페이지·정렬 이벤트가 작업 이력용 분기로 떨어지지 않도록 기존 `02-route.js`·`08-route-apply.js`·`68-events.js`의 소유 분기를 함께 맞춘다. 선택한 외부 프로젝트의 tables와 탭 복귀도 `70-screen.js`의 공통 요청 합침을 쓴다. 기능을 위해 전역 snapshot에 모든 결정 본문을 추가하지 않는다.

DESIGN 변경: decision-read는 §5.2·§5.4, decision-api는 §18.2·§18.6, decision-tab은 §18.3·§18.6와 UI/UX 원칙 2의 탭 순서, decision-list는 §18.3·§18.4·§18.6을 현재 규칙으로 고친다. 파일 안에서 해당 절을 바로 고치고 Goal 설계 링크로 현행 동작을 대신하지 않는다. 모양은 UI 디자인 표준 §3·§4·§5, 동작은 UI/UX 원칙 2·3·5·6·11–14를 따른다. 새 문구는 detail 영역에 두고 기존 공용 키는 그대로 재사용한다.

## 5. 제외

결정 기록·판정 실행·구현 응답 작성·사람 질문/답·방 생성·푸시 발신·대기/정지/실행 선택은 5·6·7번 소유이며 바꾸지 않는다. 원문 본문에서 D번호를 찾아 의미 관계를 추정하거나 미기록 응답을 자동 생성하지 않는다. Markdown을 별도 결정 정본으로 사용하지 않는다.

새 역할·도구·표·설정·worker·외부 서비스·임의 성능 상한·예산 증액·전체 프로젝트 합산·편집/삭제/승인 버튼·결정 통계·내보내기는 추가하지 않는다. 조율자 제거, 실패 후 새 관점, 예산 폐지는 다른 Goal 범위다. 위키는 읽기 근거이며 수정하지 않는다. 운영 DB·설정·자격·미정산 상태를 개발 검사에 쓰지 않는다.

이번 선행 조정은 사용자 요청에 따라 소비 계약만 남기는 운영 카드 수정이다. 진행 중/완료 Task와 조건부 후보의 범위·권한·완료 검사·checks는 바꾸지 않는다. 변경된 Task는 아래 직접 선행·소비 계약을 따른다.

## 6. Task

width: tasks 4 chain 4 start 0 review-deps 0

위 width는 등록 카드와 core/graph/width.go의 정의에 따른 로컬 정적 대조이며 save_draft 실행 결과를 주장하지 않는다.

**`decision-read` — 결정·판정·응답을 읽기 모델로 모은다** (약 280줄). 읽기: 이 설계 §0–§3·§5, DESIGN §3·§5.2·§5.4, decide-and-record §2, advisor §3·§5, escalate-chat §2–§4. 부족: 1-3·1-4·1-7의 조회. 완료 조건: TestDecisionView는 실제 임시 DB의 결정·부모/lane·여러 attempt·동일 시각·원천 판정/응답·질문/대화를 투영하고 무관한 note/다른 Task 제외, 미기록/실행 중/실패·깨진 원천·삭제된 방, 필터 교집합/검색 리터럴·50행 경계/끝 이후 페이지를 검사한다. 별도 연결 commit과 재Open 뒤 값, 조회 전후 원천 행/상태 불변, 여러 자료의 단일 snapshot도 확인한다. 허용 경로: core/store/decision_view.go, core/store/decision_view_test.go, docs/core/design/05-storage.md, docs/core/TESTS.md. touches: core/store/decision_view.go, docs/core/design/05-storage.md, docs/core/TESTS.md. deps: escalate-chat/answer-question. checks: []. DESIGN §5.2·§5.4를 고친다.

brief — 이유: 결정 파일·판정·대화의 정체성이 서로 다르다. 결과: 원천 식별자로 연결된 읽기 모델을 얻는다. 방법: 기존 store reader와 한 읽기 transaction을 재사용한다.

규칙: decision-view 설계 §0–§3·§5–§6 및 위 DESIGN 절(§3 포함)과 선행 설계 지정 절을 읽는다. 선행의 실제 base reader를 재사용하고 관계를 시각/본문으로 추정하지 않는다. 새 공개 조회 타입/메서드는 허용하되 새 공개 interface·패키지·표·열·view·인덱스·writer를 만들지 않는다. 원천 계약 차이는 보고한다. 필요한 계약만 TESTS.md에 등록하며 운영 자료·네트워크를 쓰지 않는다. 전체 검사는 gate가 한다.

선행 소비 계약: answer-question까지 착륙한 결정·질문·Task 방·명시 답의 원천 연결 reader를 소비한다. 역할 안내·푸시·회고 집계는 이 조회 projection의 입력이 아니다.

**`decision-api` — 출처별 결정 조회를 제공한다** (약 200줄). 읽기: 이 설계 §2–§3·§5, DESIGN §3·§5.2·§18.2·§18.6. 부족: 1-1의 API·1-4의 출처. 완료 조건: TestConsoleDecisionRead는 두 임시 프로젝트의 동명 Task/동일 D번호에서 정확한 출처, 엔진 없는 조회, 목록/상세와 일치하는 정체성, 알 수 없는 출처·D·잘못된/중복 query·다른 이벤트 seq·Host/Fetch-Site/Funnel·405·미지원 schema·조회 오류를 검사한다. GET 뒤 원천 결정/입력/대화/질문/Task 상태가 바뀌지 않음을 확인한다. 허용 경로: cmd/theora/console_decisions.go, cmd/theora/console_decisions_contract_test.go, cmd/theora/console_api.go, docs/core/design/18-console.md, docs/core/TESTS.md. touches: cmd/theora/console_decisions.go, cmd/theora/console_api.go, docs/core/design/18-console.md, docs/core/TESTS.md. deps: decision-read. checks: []. DESIGN §18.2·§18.6을 고친다.

brief — 이유: 표시가 프로젝트를 잘못 읽거나 쓰기를 유발하면 안 된다. 결과: 읽기 전용 목록·D 상세를 정확한 출처로 조회한다. 방법: 기존 출처 resolve/open·공통 HTTP 검증과 store projection을 연결한다.

규칙: decision-view 설계 §2–§3·§5–§6 및 위 DESIGN 절(§3 포함)을 읽고 해당 절을 같은 Task에서 고친다. read-only 출처 경계와 보안 검증을 유지하고 schema 보충·상태 변경·엔진 접속을 조회 조건으로 만들지 않는다. 실패를 빈 목록으로 바꾸지 않는다. 필요한 계약만 TESTS.md에 등록한다. 전체 검사는 gate가 한다.

**`decision-tab` — Task 상세에 결정 탭을 더한다** (Go 약 40줄·화면 약 260줄). 읽기: 이 설계 §0·§2–§5, DESIGN §3·§14.2·§18.3·§18.6, UI 디자인 표준 §3–§5, UI/UX 원칙 2·5·6·11–14. 부족: 1-2·1-5의 상세. 완료 조건: TestConsoleDecisionTab은 기존 Go browser runner로 console_decision_tab_test.mjs를 실행해 탭 키보드/기억/숨김·복사 대상, D 펼침과 전문/판정/응답/정확한 대화 링크, 빈/실패/다시 읽기, 출처/Task 전환의 지연 응답 폐기, 읽기 중 tables 재무효화·숨은 탭 복귀, 갱신 뒤 펼침/스크롤/포커스를 검사한다. 원본 로그와 기존 지시 초안은 유지한다. 허용 경로: cmd/theora/console/index.html, cmd/theora/console/console.js.d/14-panels.js, cmd/theora/console/console.js.d/50-detail.js, cmd/theora/console/console.js.d/54-decision-tab.js, cmd/theora/console/console.js.d/70-screen.js, cmd/theora/console/views.js.d/42-decisions.js, cmd/theora/console/console.css.d/15-decisions.css, cmd/theora/console_decision_tab_test.go, cmd/theora/console_decision_tab_test.mjs, core/lang/, docs/core/design/18-console.md, docs/core/uiux-principles.md, docs/core/TESTS.md. touches: cmd/theora/console/index.html, cmd/theora/console/console.js.d/14-panels.js, cmd/theora/console/console.js.d/50-detail.js, cmd/theora/console/console.js.d/54-decision-tab.js, cmd/theora/console/console.js.d/70-screen.js, cmd/theora/console/views.js.d/42-decisions.js, cmd/theora/console/console.css.d/15-decisions.css, core/lang/en/detail.json, core/lang/ja/detail.json, core/lang/zh-Hans/detail.json, core/lang/zh-Hant/detail.json, docs/core/design/18-console.md, docs/core/uiux-principles.md, docs/core/TESTS.md. deps: decision-api. checks: []. 새 문구 영역은 detail이다. DESIGN §18.3·§18.6와 UI/UX 원칙 2를 같은 Task에서 고친다. 착륙 뒤 화면 확인은 §0을 따른다.

brief — 이유: 로그에서 결정을 찾아 읽기는 어렵다. 결과: 특정 Task의 결정과 연결 이력을 별도 탭에서 읽는다. 방법: 기존 상세 탭·패널·표 변경 신호와 읽기 전용 API를 재사용한다.

규칙: decision-view 설계 §0·§2–§6 및 위 DESIGN 절(§3 포함)·UI 기준을 읽고 지정 현행 절을 고친다. 새 문구는 detail 영역, 기존 키는 재사용하며 원문은 번역/실행하지 않는다. Node 프로세스는 기존 console_browser_test.go의 runConsoleBrowser만 쓰고 테스트 파일에서 os/exec를 import하거나 스타일/px/뷰포트 sweep을 만들지 않는다. 전체 검사는 gate가 한다.

**`decision-list` — 프로젝트 결정을 표에서 찾아 연다** (Go 약 40줄·화면 약 290줄). 읽기: 이 설계 §0·§2–§5, DESIGN §3·§14.2·§18.2–§18.4·§18.6, UI 디자인 표준 §3–§5, UI/UX 원칙 2·3·5·6·11–14. 부족: 1-1의 메뉴·1-5의 목록·1-6·1-7의 표/탐색. 완료 조건: TestConsoleDecisionList는 기존 Go browser runner로 console_decision_list_test.mjs를 실행해 메뉴/직접 주소·단일 프로젝트, Goal/판정/검색의 교집합·필터 지우기·페이지, 페이지 내 세 상태 정렬, 특정 D 직접 열기(첫 페이지 밖 포함)·닫기/브라우저 뒤로의 같은 목록/포커스/스크롤, 외부 출처 전환·지연 응답/표 변경·숨은 페이지 복귀와 실패 표시를 검사한다. 다른 Task의 D는 자동 이동하지 않고 알려야 한다. TestConsolePages 기존 표에 새 shell 경로를 추가한다. 허용 경로: cmd/theora/console/index.html, cmd/theora/console/table.js, cmd/theora/console/console.js.d/02-route.js, cmd/theora/console/console.js.d/06-board-data.js, cmd/theora/console/console.js.d/08-route-apply.js, cmd/theora/console/console.js.d/32-view.js, cmd/theora/console/console.js.d/55-decision-list.js, cmd/theora/console/console.js.d/54-decision-tab.js, cmd/theora/console/console.js.d/68-events.js, cmd/theora/console/console.js.d/70-screen.js, cmd/theora/console/views.js.d/42-decisions.js, cmd/theora/console/console.css.d/15-decisions.css, cmd/theora/console_api.go, cmd/theora/console_pages_contract_test.go, cmd/theora/console_decision_list_test.go, cmd/theora/console_decision_list_test.mjs, core/lang/, docs/core/design/18-console.md, docs/core/TESTS.md. touches: cmd/theora/console/index.html, cmd/theora/console/table.js, cmd/theora/console/console.js.d/02-route.js, cmd/theora/console/console.js.d/06-board-data.js, cmd/theora/console/console.js.d/08-route-apply.js, cmd/theora/console/console.js.d/32-view.js, cmd/theora/console/console.js.d/55-decision-list.js, cmd/theora/console/console.js.d/54-decision-tab.js, cmd/theora/console/console.js.d/68-events.js, cmd/theora/console/console.js.d/70-screen.js, cmd/theora/console/views.js.d/42-decisions.js, cmd/theora/console/console.css.d/15-decisions.css, cmd/theora/console_api.go, core/lang/en/detail.json, core/lang/ja/detail.json, core/lang/zh-Hans/detail.json, core/lang/zh-Hant/detail.json, docs/core/design/18-console.md, docs/core/TESTS.md. deps: decision-tab. checks: []. 새 문구 영역은 detail이다. DESIGN §18.3·§18.4·§18.6을 같은 Task에서 고친다. 화면/뷰포트 sweep 테스트는 만들지 않고 착륙 뒤 §0의 관찰로 구분한다.

brief — 이유: 여러 Goal의 판단을 Task마다 열어 찾고 있다. 결과: 프로젝트의 결정을 검색·필터해 같은 D 상세로 왕복한다. 방법: 기존 onScreen·table.js·출처 선택·history·SSE 경계를 확장한다.

규칙: decision-view 설계 §0·§2–§6 및 위 DESIGN 절(§3 포함)·UI 기준을 읽고 지정 현행 절을 고친다. 새 문구는 detail 영역에 두고 기존 공용 키를 수정하지 않는다. read-only 화면을 답/승인 도구로 바꾸지 않는다. from=decisions와 decision query를 탐색의 같은 소유점에서 다루며 기존 보드/작업 이력/대화 왕복을 유지한다. Node는 기존 Go runner만 쓰고 모양 수치 자동 단언은 하지 않는다. 전체 검사는 gate가 한다.
