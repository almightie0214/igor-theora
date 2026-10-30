# 중단한 PC 입력 변경을 textarea로 되돌린다 (undo-pc-entry)

## 0. 결과

사용자는 G497/T1388의 UX를 닫고 나중에 다시 설계하기로 했으며, 그 준비인 T1387 코드도 제품에서 되돌리라고 명시했다. 현재 제품의 PC 전용 contenteditable와 그 동기화/선택/조합 처리를 제거하고 원래 textarea 사용으로 복귀한다. 기존 완료 이력과 이후 다른 Goal 변경은 보존한다. 실제 다른 Goal이 이 편집 표면을 요구한다는 등록 의존은 확인되지 않았다.

이것은 새 기능이나 UX Goal이 아니라 명시된 되돌림을 수행할 단일 정리 작업이다. 닫힌 G497은 등록본 수정이 금지되고 `goal revert`도 Goal 전체 done만 받으므로 기존 닫힌 Task를 억지로 재개하거나 main에 직접 revert하지 않는다. 이 한 건은 사용자의 최신 되돌림 지시를 정상 gate·독립 리뷰로 수행하기 위한 범위다. defect_of는 비운다: T1387의 원래 약속 위반이 아니라 후속 작업 취소에 따른 사양 변경이다.

## 1. 부족한 것

1. T1387이 만든 PC 표면과 동기화 helper가 아직 실제 템플릿·입력/모델·첨부·선택/전송에서 활성 사용된다.
2. 그 표현을 위한 테스트/fixture·현행 문서도 제품과 함께 회수해야 한다.
3. 이후 제스처 기능과 공통 fixture·TESTS.md의 추가 계약은 보존해야 한다.

## 2. 방법과 범위

원래 착륙 delta를 읽어 지금 base에 역적용한다. 저장소 이력을 다시 쓰지 않고 기존 정상 commit 위의 제거 변경으로 남긴다. 새 Editor나 adapter를 만들지 않는다. 세부 작업과 검증은 아래 단일 Task에 모두 적는다. 관련 Goal은 bottom-line-compose(원천), gesture-workbench(후속 제스처 보존)이며 실행 선행은 완료 원천 Task 하나만 둔다.

## 3. 하지 않는 것

새 UX·마지막 줄 분할 구현, 새 Goal 분할, 이력/상태 DB 변경, 완료 Task 정의 변경, 사용자 초안 삭제, 위키/자격/예산 파일 수정, gate·독립 리뷰 면제는 하지 않는다.

## 4. Task

**textarea — T-1387 준비 변경을 회수한다**. 읽기: 이 Goal 설계 전체, DESIGN §3·§18.4·§20.9, UI 디자인 표준 §5.7·§5.10, UI/UX 원칙의 입력·조합·키보드 계약. 사용자 원 요청은 중단한 bottom-line-compose의 T-1387도 제품 코드에서 되돌리라는 것이다. 새 UX를 구현하거나 원래 T-1388 배치를 재개하지 않는다.

대상은 bottom-line-compose/plain-entry(T-1387)의 실제 착륙 범위 579d733d21116f3d88df760ca7dd3e6471486ac6..27033853576ff6a89f0d28a73fe3e371d8bf1276다. `git diff`로 이 delta와 현재 base의 후속 변경을 읽고 그 효과만 현재 tree에서 제거한다. 직접 git revert/commit/push로 엔진을 우회하지 않는다. PC 전용 contenteditable 표면과 pcContents/pcSelection·동기화·포커스/조합 바인딩을 없애고 기존 textarea와 기존 두 행 배치·value/선택/저장/전송 경계로 복귀한다. 13-pc-entry.js를 지우고 원래 소비자들의 호출·템플릿·CSS·fixture·문서를 같은 원인에서 함께 되돌린다. disabled/inert/no-op 껍데기·나중을 위한 입력 모드 분기·새 이력/편집기 계층은 남기지 않는다.

그 뒤 착륙한 제스처 기능·취소 뒤 포커스/선택 복원과 그 단언은 유지한다. 원래 변경 파일 전체를 옛 판본으로 덮어쓰지 말고 이후 수정된 docs/core/TESTS.md의 다른 계약과 지금 필요한 generic DOM fixture 동작을 보존한다. rows_dom.mjs의 setSelectionRange(direction) 등 공통 시험 도구가 현재 제스처 테스트에도 쓰이면 textarea에 필요한 부분만 남기고 PC 편집 표면 전용 모사는 제거한다. 실제 후속 호출 경로가 다른 파일에 있으면 record_decision에 원인·경로를 남겨 필요한 범위만 확장한다.

완료 조건: 현재 production 템플릿에서 PC/비PC 모두 원래 textarea가 실제 활성 입력이고 별도 design-pc-text 요소·선택 offset 변환 소비가 없어야 한다. TestConsoleChat/ChatDOM과 원래 변경한 existing navigation/row/Task-question/restart fixture 계약에서 입력·Unicode·공백/끝 개행·선택/포커스·잠금·IME중 무전송·이미지 paste/첨부·저장 복원·실제 전송이 유지됨을 확인한다. TestConsoleMouseGestures의 제스처 새로고침 취소 후 원래 textarea의 focus/selectionDirection 보존도 실제 기존 표로 검사한다. 기존 필요한 검사를 삭제/skip하거나 PC라는 이유로 실행을 비워 통과시키지 않는다. 사용자에게 새로운 실기 검수/환경 선택을 배정하지 않는다. 전체 검사는 gate가 한다.

DESIGN §20.9, UI 디자인 표준·UI/UX 원칙의 현재 입력 표면 설명과 TESTS.md를 같은 Task에서 textarea 현행 계약으로 맞춘다. 과거 Goal 설계·완료 기록·commit·사용자 초안/첨부/DB·위키는 변경/삭제하지 않는다. G497은 닫힌 채 유지하고, 이 Goal은 되돌림 한 건 뒤 done으로 끝낸다. 이후 UX 재설계는 별도 요청 전까지 하지 않는다.

허용 경로: cmd/theora/console/console.css.d/38-design.css, cmd/theora/console/design.js.d/00-templates.js, cmd/theora/console/design.js.d/12-panels.js, cmd/theora/console/design.js.d/13-pc-entry.js, cmd/theora/console/design.js.d/14-draw.js, cmd/theora/console/design.js.d/24-models.js, cmd/theora/console/design.js.d/26-files.js, cmd/theora/console/design.js.d/28-choice.js, cmd/theora/console/design.js.d/30-send.js, cmd/theora/console_chat_test.mjs, cmd/theora/console_dom_fixture.mjs, cmd/theora/console_route_design_source_test.mjs, cmd/theora/console_rows_test.mjs, cmd/theora/console_task_question_test.mjs, cmd/theora/restart_dom.mjs, cmd/theora/rows_dom.mjs, docs/core/TESTS.md, docs/core/design/20-design-chat.md, docs/core/ui-design-standard.md, docs/core/uiux-principles.md, cmd/theora/console_mouse_gestures_test.mjs.
touches: cmd/theora/console/console.css.d/38-design.css, cmd/theora/console/design.js.d/00-templates.js, cmd/theora/console/design.js.d/12-panels.js, cmd/theora/console/design.js.d/13-pc-entry.js, cmd/theora/console/design.js.d/14-draw.js, cmd/theora/console/design.js.d/24-models.js, cmd/theora/console/design.js.d/26-files.js, cmd/theora/console/design.js.d/28-choice.js, cmd/theora/console/design.js.d/30-send.js, cmd/theora/console_chat_test.mjs, cmd/theora/console_dom_fixture.mjs, cmd/theora/console_route_design_source_test.mjs, cmd/theora/console_rows_test.mjs, cmd/theora/console_task_question_test.mjs, cmd/theora/restart_dom.mjs, cmd/theora/rows_dom.mjs, docs/core/TESTS.md, docs/core/design/20-design-chat.md, docs/core/ui-design-standard.md, docs/core/uiux-principles.md.
deps: bottom-line-compose/plain-entry — 회수할 실제 delta의 완료 원천. checks: [].
brief — 이유: 취소된 UX의 준비 코드가 제품에 남아 복잡성과 편집 표면을 늘린다. 결과: 기존 textarea로 돌아가며 후속 제스처·저장/전송은 유지한다. 방법: T-1387 착륙 delta만 역적용하고 실제 소비자·fixture·현행 문서를 함께 정리한다.

되돌림의 touches는 엔진 기본 되돌림 카드처럼 실제 delta의 시험 fixture까지 포함한 20개 파일을 명시한다. 확실히 수정할 원래 fixture의 동시 쓰기도 보호하기 위한 것이며 검사 확대나 새 범위 추가가 아니다.
