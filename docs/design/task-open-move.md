# 목록 밖에서 연 Task는 Task 화면으로 옮겨 연다 (task-open-move)

대화·설정·사용량 화면에서 알림 등으로 Task를 열면, Task 주소로 화면을 옮겨서 그 화면에서 상세를 연다. 주소만 `/task/…`로 바뀌고 원래 화면이 남는 일이 없어진다. 그래서 응답 중인 대화에서 알림의 Task를 눌러도 `Cannot read properties of null (reading 'done')` 오류가 나지 않는다.

## 0. 결과

사용자 요청(2026-10-23): 콘솔에 `Cannot read properties of null (reading 'done')` toast가 떠서 원인을 물었다. 원인 설명을 들은 뒤 "이 원인으로 수정 초안을 써줘"라고 했다.

관측(2026-10-23, main e85aa979, 운영 콘솔을 브라우저 패널에서 열어 재현):

- 응답 중인 대화 `/design/58`을 연 채 알림의 Task 항목(`cross-chat-goal-edit/goal-review`)을 눌렀다. 주소는 `/task/cross-chat-goal-edit/goal-review?source=…&from=tasks`로 바뀌었지만 `.design-layout`은 그대로 남았다. 약 20초 뒤 다음 갱신에서 위 toast가 떴다.
- 원인:
  - 알림 Task 버튼은 `data-task`다. 클릭 처리기는 이 버튼을 `navigate`가 아닌 `openTask`로 바로 연다.
  - `openTask`는 주소만 push하고 `state.source`를 Task의 출처로 바꾼다. `applyRoute`는 부르지 않으므로 `screen`·`route`는 대화로 남는다.
  - 그 뒤 갱신이 대화를 다시 그릴 때 유효성 검사는 옛 `route`만 보고 통과한다. 그래서 `mountStream`이 새 스트림을 만든다.
  - 스트림 유효성(`streamActive` → `currentChat`)은 실제 주소 `location.pathname`을 본다. 주소가 `/task/…`라서 스트림이 만들어지자마자 닫히고 `stream=null`이 된다. 바로 다음 줄의 `stream.done`에서 오류가 난다.

결과:

- Task 상세는 목록 화면(Task 보드·작업 이력·프로젝트·비교) 위에서만 연다. DESIGN §18의 "상세를 덮고 있던 목록으로 돌아온다"가 전제하는 배치가 이것이다.
- 목록이 아닌 화면(대화·설정·사용량)에서 Task를 열면 `navigate`로 그 Task 주소(`from=tasks`)로 화면을 옮긴다. 화면·`route`·`state.source`·주소가 함께 바뀌므로 대화 화면이 남아 바뀐 주소와 `state.source`로 다시 그려지는 일이 없다. 대화 화면을 떠나면 대화 스트림은 지금처럼 닫힌다.
- 브라우저 뒤로 가기로 원래 대화나 설정 화면으로 돌아온다. 설정을 떠날 때의 저장 확인(`leaveSettings`)도 `navigate`가 지금처럼 거친다.
- 목록 화면에서 Task를 여는 동작(상세 분할, 같은 history 항목 갱신, 닫기와 뒤로 가기)은 바꾸지 않는다.

확인 방법:

- 리뷰 전 필수: 콘솔 화면 테스트가 대화 화면 `/design/1`에서 알림의 Task 항목을 누른 뒤 아래를 확인한다.
  - 주소가 `/task/<goal>/<task>`다.
  - 화면이 Task 보드로 바뀌었다. 테스트 fixture의 대화 스텁에는 `.design-layout`이 없으므로, 그것이 없다는 것만으로 판정하지 않는다. 화면 이름과 보드 내용으로 확인한다.
  - 상세 제목이 그 Task다.
  - 브라우저 뒤로 가기로 `/design/1` 대화가 다시 그려진다.
  - 같은 검사에서 Task 보드 위의 알림 Task 클릭은 지금처럼 화면을 바꾸지 않고 상세만 연다.
- 착륙 뒤 운영 관찰(운영자): 응답 중인 대화에서 알림의 Task를 누르면 Task 보드로 옮겨 상세가 열리고, toast가 뜨지 않는다.

## 1. 부족한 것

1. `openTask`(console.js.d/50-detail.js)는 지금 화면이 무엇이든 주소를 push하고 `state.source`를 바꾼다. 그런데 화면은 그대로 둔다. 알림 Task 버튼과 `data-goal-open` 링크가 모두 이 함수로 연다(console.js.d/68-events.js의 문서 click 처리기). 그래서 목록이 아닌 화면에서는 화면과 주소가 어긋난다. 대화 화면은 다시 그릴 때 `state.source`로 출처를 정하고 스트림·진행 표시의 유효성은 주소로 판단하므로, 이 어긋남이 오류로 드러난다.
2. DESIGN §18의 상세 문단(docs/core/design/18-console.md, "상세는 목록을 밀어 분할하며"로 시작)이 목록이 아닌 화면에서 Task를 열 때의 동작을 정하지 않는다.

## 2. 설계

- 분기는 Task를 여는 모든 경로가 거치는 `openTask` 한 곳에 둔다. 주소를 바꾸는 호출(`changeURL`)이고 지금 화면이 목록 화면이 아니면, `navigate(taskAddress(key))`로 옮기고 끝낸다. 옮긴 뒤 Task 보드의 `routeDetail`이 그 Task를 연다. 이것은 Task 주소를 직접 열 때와 같은 경로다.
- 목록 화면인지는 화면 등록 정보의 `list` 플래그(`screenByName(screen)?.list`)로 정한다. 지금 `list: true`인 화면(tasks·done·projects·compare)이 상세를 덮는 목록과 정확히 같다. 새 플래그나 화면 이름 목록을 더하지 않는다.
- 대화 화면에서 Goal로 가는 링크(`data-design-goal`)가 이미 `navigate`로 프로젝트 화면으로 옮기는 방식이다. 이번 수정도 같은 방식을 따른다.

## 3. 하지 않는 것

- 대화 화면 위에 Task 상세를 띄우는 배치는 만들지 않는다. 그러려면 대화의 출처·현재 대화 판단을 주소와 `state.source`에서 떼어내야 한다. 그것은 별도 설계다.
- `mountStream`에 null 검사를 덧대지 않는다. 화면과 주소가 맞으면 새 스트림이 만들어지자마자 닫힐 수 없다.

## 4. Task

### task-open-move

부족한 것 1·2. 변경 허용 경로:

- `cmd/theora/console/console.js.d/50-detail.js`
- `cmd/theora/console_route_inbox_test.mjs`
- `docs/core/design/18-console.md`
- `docs/core/TESTS.md`(ConsoleNavigation 계약 문장)

읽을 절: DESIGN §18 상세 문단과 라우팅. 완료 조건: §0 확인 방법의 콘솔 화면 테스트가 통과한다. 전체 검사는 gate가 한다.
