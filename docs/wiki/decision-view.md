---
description: 결정의 명시 원천 연결, 읽기 전용 조회와 콘솔 목록·상세 탐색의 책임을 설명한다
---

# 결정 기록의 연결과 콘솔 조회

`docs/design/decision-view.md`는 사람이 기술 판단의 상황·선택·이유와 후속 방향을 확인하도록 결정 화면과 원천 기록을 함께 보완하기로 했다. 같은 Task나 시각, 비슷한 본문만으로 관계를 추론하지 않는다. 응답 기록이나 사람 답의 접수는 구현 반영 완료 또는 승인을 뜻하지 않는다. 결과·비용·환경·권한 등의 사람 결정 경계는 유지된다. 기존 기록과 파일 게시의 기본 구조는 [[implementation-decisions]], 질문의 전달은 [[task-question-chat]]을 본다.

## 생산과 명시 연결

- `core/agent/decision.go`의 `record_decision`은 상황·선택·이유와 선택 경로 외에 `source_decision`, `source_input`을 받는다. `core/agent/advisor.go`의 별도 `ReviewQuestion`과 `ask_reviewer`도 선택 `source_decision`을 받는다. 참조는 선행 0 없는 양의 int64 십진 문자열이며 생략할 수 있다. 빈 값·null·숫자형·범위 초과 등은 비종료 인자 오류다. `source_input`만 단독으로 쓸 수 없다. `validateDecisionReferences`는 JSON 디코더와 같은 Unicode 대소문자 접기 `EqualFold`로 필드 이름을 검사한다.
- `core/engine/decisions.go`의 `bindDecision`은 부모와 lane의 참조를 숫자로 바꾸어 run·Task 문맥과 함께 저장하고 Markdown에도 남긴다. `core/engine/decision_advisor.go`의 `bindProducers`는 부모 질문을 `RecordDecisionQuestion`으로 기록하고 검토 요청을 연결한다. lane에 질문 권한을 새로 부여하지 않는다.
- `core/store/decisions.go`는 `Decision`을 `decisions` 표에 저장하고 `Seq`는 그 행의 `id`다([[domain-tables]]). `core/store/decision_links.go`는 원 D가 실제 결정이고 같은 Goal·Task에 속하는지, 입력이 전달됐고 그 D의 판정 지시 또는 연결 질문의 사람 답인지 검증한다. 다른 attempt나 부모·lane 간의 같은 Task 참조는 가능하다. 검증과 기록은 같은 transaction이며 동일 run/call_id의 재처리는 참조를 포함한 내용이 같아야 멱등이다. `core/store/advisor_questions.go`의 `RecordDecisionQuestion`도 같은 원천 검증을 쓰고 `advisor_questions` 행을 저장한다(예전의 참조 없는 `RecordAdvisorQuestion`은 없다).
- `core/store/task_input_delivery.go`는 공통 입력 투영 뒤 `decisionInputSource`로 명시 원천을 확인하여 일반 부모·lane 지시와 연결된 사람 답에 D와 입력 ID를 전달한다. 기록 없는 과거 관계를 새로 만들거나 입력 전달만으로 반영 성공을 기록하지 않는다.

## 조회와 API

`core/store/decision_view.go`의 `DecisionList`와 `DecisionDetail`은 각각 읽기 transaction에서 같은 `projectDecision` 투영을 사용한다. `core/store/decision_history.go`가 직접 연결된 응답·질문·검토 이력과 사람 질문·답을 찾는다. 질문 표시가 실제 Task 방에서 완료된 경우에만 chat/turn 신원을 제공한다. 방이 없어도 정본 질문과 답은 읽는다. 원천 신원이 깨지거나 조회가 실패하면 빈 연결로 숨기지 않는다. 연결 없는 기록은 `unrecorded`/`unlinked`로 남는다.

상세의 `source_decision`·`source_input`, `responses`, `questions`와 사람 답의 ID는 십진 문자열이다. 직접 후속 결정은 seq 순서이며 `response_status`는 기록 존재만 나타낸다. 목록은 Goal·Task·판정·검색의 교집합, seq 내림차순과 50개 페이지를 쓴다. 검색에는 직접 응답의 상황·선택·이유도 포함된다. 목록과 상세는 완료·이전 attempt·lane의 보존 기록도 읽는다.

`cmd/theora/console_decisions.go`의 `consoleDecisionRoutes`가 GET `/decisions` shell, `/api/decisions`, `/api/decision/<seq>`를 소유한다. `consoleDecisionRead`는 지정 출처를 별도 읽기 전용 Store로 열어 기존 투영에 프로젝트 신원을 붙인다. 상세는 `project`만, 목록은 `goal`, `task`, `verdict`, `q`, `page`도 받으며 중복·알 수 없는 query를 거부한다. 출처별 경계와 공통 보안 처리는 [[console-ui]], [[console-route-contract]]를 본다. 조회·검색·펼침은 질문 해소, 읽음 표시, 입력 전달이나 Task 상태 변경을 위한 쓰기가 아니다.

## 화면과 왕복

`cmd/theora/console/console.js.d/54-decision-tab.js`는 Task 상세의 결정 탭을 소유한다. 목록과 펼친 D 상세를 읽고 원천·검토·응답·질문과 답을 보여 준다. 특정 D 주소는 목록의 첫 페이지 밖이어도 상세를 요청하며 출처·Goal·Task가 다르면 해당 Task의 결정으로 표시하지 않는다. `views.js.d/42-decisions.js`가 표현을 맡는다. 일반 Task 대화와 실제 연결 질문의 대화는 구별한다.

`55-decision-list.js`는 단일 프로젝트 결정 목록, Goal·판정 필터, 검색·페이지와 받은 페이지 내 정렬을 관리한다. `02-route.js`의 `taskAddress`와 `50-detail.js`의 `openTask`는 명시적으로 전달된 D만 주소에 넣는다. `returnSeq`는 목록 복귀 포커스용이지 일반 Task 탐색에 물려줄 D가 아니다. 목록에서 상세를 열고 닫거나 뒤로 갈 때 검색·필터·페이지와 위치를 보존한다. 공용 표는 `cmd/theora/console/table.js`를 쓴다.

`70-screen.js`의 변경 신호는 재조회 신호다. 상세는 dirty와 serial·주소·선택 신원을 사용해 읽기 중 변경을 다시 읽고 늦은 응답을 버린다. `54-decision-tab.js`는 탭·상세·문서가 숨겨졌을 때 DOM 측정과 교체를 미루고 `14-panels.js`에서 다시 보일 때 그린다. 목록은 `checkVisibility()`로 실제 표시 여부를 확인해 숨은 목록의 0 오프셋으로 보관 위치를 덮지 않는다. `table.js`의 표 위치 관찰도 같은 가시성 경계를 둔다. 성공과 실패의 보관 결과를 다시 표시하면서 스크롤과 포커스를 지키기 위한 경계다.

## 검증 범위와 주의

`cmd/theora/console_decisions_contract_test.go`의 `TestConsoleDecisionRead`는 두 출처에 실제 미답 질문과 unread Task 턴을 준비하고 목록·상세 전후 원천 행과 질문 상태를 비교한다. `core/store/decision_history_test.go`, `core/agent/contract_decision_record_test.go`, `cmd/theora/console/console_decision_tab_test.mjs`, `cmd/theora/console/console_decision_list_test.mjs`는 각각 연결·입력 검증·탭·목록 계약의 근거다. 리뷰 교훈의 실행 결과는 자료의 보고이며 이 위키는 검사를 다시 실행하지 않았다. 실제 운영 UI 판본과 착륙 뒤 브라우저·터치·접근성 관찰 결과는 확인하지 못했다. 관련된 깨진 가정은 [[review-lessons]]에 정리한다.
