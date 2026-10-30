# 종료형 질문 경로 제거를 새 작업으로 마친다

## 0. 결과와 사용자 결정

현재 통합 head에서 새 Task/worktree/대화로 종료형 질문 경로 제거를 구현한다. 기존 G-461 advisor의 완료 Task 14개와 T-1383의 미병합 후보/이력은 보존하고 새 작업에 후보·patch·대화를 자동 상속하지 않는다. 이미 main에 들어간 정상 기능을 기준으로 필요한 변경만 새로 작성한다.

사용자 원문(현재 대화): “그럼 T-1383 일단 멈추고 내 원래 의도대로 사양부터 바로잡아. 실패하면 롤백하고 새 Goal로 대응하는 거지, 그걸 대비한 영구 마이그레이션·호환 코드를 남기는 게 아니야.” 이어서 “됐어. 그건 차후에 개선하기로 하고, 일단 이 1383이나 빨리 끝내도록 하자. 지금 5회차까지 간 코드는 아무래도 땜빵질이 여럿 됐을수 있으니 아주 새로 가져가는게 나을수도 있겠어.”라고 지시했다. 이전 후보가 main에 미병합이며 새 Goal은 main의 새 작업본·대화에서 시작하고 완료 Task의 코드는 유지된다는 설명 후, 사용자는 “좋아. 그럼 그렇게 하자.”라고 교체·등록·진행을 승인했다. 이 인용과 아래 운영 선택을 구별한다.

운영 선택: 기존 advisor의 미완료 question-cutover와 goal-review는 정상 goal close로 새 Goal에 대체됨을 기록한다. 완료 Task의 정의·commit·검증은 바꾸지 않는다. 현재 살아 있는 operator-handbook/operator-guide의 advisor/goal-review 선행 하나는 이 Goal의 goal-review로 대체하여 막히지 않게 한다. 이미 닫힌 역사 Goal의 edge는 바꾸지 않는다. 원문 전달 시스템의 개선은 차후로 미룬다.

## 1. 부족한 것과 경계

원래 부족한 것은 질문 후 실행을 끝내던 경로가 새 비종료 입력과 병존한다는 점이다. 마지막 Task는 이 옛 생산/공개 전이/API/전용 실행 경로를 제거하는 작업이다. 새 질문·답 시스템, rollback 시스템, 구버전 지원 체계를 만드는 작업이 아니다. 기존 후보는 전환/복귀 보장을 사전에 만족시키려다 범위가 커졌으므로 이를 수리하는 방식으로 시작하지 않는다.

포함: 현행 ask_reviewer·wait_answer·tell·Task 대화 답과 공통 입력을 유지하며 ask_user 종료·새 needs_input 생산·공개 Answer 전이·task answer·/task/answer와 전용 호출/실행 경로를 제거한다. 저장된 원문·번호·연결과 현재 이력 조회를 보존하며 필요한 기존 최소 판독을 재사용한다. 정상 입력의 원자 저장·단일 전달·재시작·stop/선택/닫힘·실패 의미를 유지한다.

제외: 아직 일어나지 않은 전환/복귀 실패에 대비한 영구 이관·호환 코드/전용 trigger·백필·marker·추가 활성 비트·일회 도구·구판 교차검사, 구버전 재Open 뒤 새 답 쓰기·신구 UI/CLI 혼용 지원, 과거 질문의 새 답 자동 변환·구 실행 자동 재개 보장. “무이관 읽기/정상 입력 경계”라는 이름으로 같은 기능을 남기지 않는다. 실제 실패는 기존 rollback과 증거에 따른 새 Goal로 대응한다. 코드 rollback이 commit된 DB까지 되돌린다고 가정하지 않고 운영 자료를 직접 변경하지 않는다. 사용자 원문 접수의 권한 경계·예산/한도·조율자 제거·부모 실패 정책은 별도 책임이다.

## 2. Task

### remove-question — 현행 입력을 유지하며 종료형 질문 경로를 새로 제거한다

현행 비종료 입력을 유지하고 종료형 질문 경로를 제거한다. 읽기: 이 Goal 설계 전체, DESIGN §3·§4.2·§4.4·§4.7·§5.3·§7.3·§10.1·§10.4·§15.2·§18.6·§18.11·§20의 Task 답 접수 경계와 IMPLEMENTER-BRIEF.

현재 통합 head에서 엔진이 만든 새 Task/worktree/대화로 시작한다. advisor/question-cutover의 후보·patch·개발 도구·5회차 대화를 복사/적용/상속하지 않는다. 그 Task는 종료형 질문 경로 제거라는 결과의 출처일 뿐 새 구현의 base가 아니다. 이미 main에 병합된 advisor의 정상 입력/답 기능은 재사용한다.

작업: ask_user의 도구 노출·질문 후 종료, 새 needs_input 생산·공개 Answer 전이, task answer CLI·/task/answer API와 그 전용 호출/실행 경로를 제거한다. 현행 ask_reviewer·wait_answer·tell·Task 대화 답·공통 입력 큐의 정상 저장/전달/재시작·user_stop/선택/닫힘·오류/원자성을 유지한다. 기존 runs/events/task_inputs의 원문·번호·연결과 현재 이력 조회는 보존하고 필요한 기존 최소 판독을 재사용한다. 같은 원인의 기계 호출자·테스트 fixture·문서만 함께 정리한다. 불필요한 공통화·새 패키지·의존·플래그·상태는 추가하지 않는다. 최초 설계의 삭제 중심 작업으로 생산 코드 추가는 약 300줄 이내를 목표로 한다.

제외: 일회 전환/복귀 실패를 대비한 영구 이관·호환 경로/전용 trigger·백필·marker·활성 비트·변환 도구, 구버전 재Open 후 새 답 쓰기·신구 UI/CLI 혼용 지원·고정 구판 교차검사. 과거 자료 보존을 과거 실행의 새 답 자동 변환·자동 재개 보장으로 확대하지 않는다. 실제 실패는 기존 절차로 롤백하고 실제 증거에 따라 새 Goal로 수리한다. 프로그램 롤백을 DB 변경 취소로 가정하거나 운영 DB를 수정하지 않는다. 사용자 원문 전달/answer_task 개선·예산/한도·조율자 제거·부모 실패 정책은 이번 범위가 아니다.

완료: 기존 소유 계약 표에서 현행 단일 판본의 실제 입력/답 writer→저장→dispatch/본 요청→재시작의 원문·Task 귀속·중복 없는 전달·stop/선택/닫힘과 오류/rollback을 확인한다. 종료형 공개 경로 제거는 실제 도구/CLI/API/상태 전이 계약으로 확인하고 문서를 같은 현행 의미로 맞춘다. 정상 기능의 실패 단언이나 타 Goal 완료 변경은 약화하지 않는다. 현재 범위에 필요한 focused 검사부터 하고 전체 검사는 gate가 한다. checks는 []이며 기존의 중복된 전체 패키지/부분 재검사 argv를 새 필수 검사로 복제하지 않는다. 현재 후보 gate exit 0·독립 리뷰 PASS·엔진 병합은 그대로 유지한다. 이전 Task의 gate·리뷰·후보는 새 후보 증거가 아니다. 독립 리뷰에는 사용자 원문·새 출발 이유·원래 제거 결과와 현재 제외 범위를 함께 준다.

허용 경로·touches는 등록 필드를 따른다. 동일 원인의 직접 소비자가 목록 밖이면 DESIGN §3.5에 따라 record_decision으로 실제 이유를 기록하고 필요한 범위만 확장한다. 구현자는 commit/push/merge·운영 DB·설정·기존 후보를 직접 바꾸지 않는다.

allowed: ["core/agent/finish.go", "core/agent/loop.go", "core/agent/schema.go", "core/agent/maestro.go", "core/agent/types.go", "core/agent/packet.go", "core/agent/contract_agent_loop_test.go", "core/agent/contract_role_tools_test.go", "core/engine/answer.go", "core/engine/attempt.go", "core/engine/inherit.go", "core/engine/restart.go", "core/engine/reset.go", "core/engine/maestro_actions.go", "core/engine/maestro_packet.go", "core/engine/contract_answer_cache_test.go", "core/engine/contract_inherit_answer_test.go", "core/engine/stored_question_test.go", "core/graph/model.go", "core/graph/transition.go", "core/graph/contracts_test.go", "core/store/actions.go", "core/store/tasks.go", "core/store/runs.go", "core/store/retro_waits.go", "core/store/stored_question", "core/store/store.go", "core/store/contract_task_actions_test.go", "cmd/theora/main.go", "cmd/theora/tasks.go", "cmd/theora/ui.go", "cmd/theora/console_api.go", "cmd/theora/console_project_detail.go", "cmd/theora/contracts_test.go", "cmd/theora/ui_contract_test.go", "docs/core/design/04-execution.md", "docs/core/design/05-storage.md", "docs/core/design/07-agent.md", "docs/core/design/10-cli.md", "docs/core/design/18-console.md", "docs/core/TESTS.md", "core/store/human_question", "core/store/task_input", "core/store/maestro.go", "core/store/task_chat", "core/store/design_chats.go", "core/store/contract_task_chat", "core/engine/task_input", "core/engine/task_chat", "core/engine/answer_wait", "core/engine/contract_task_chat", "core/agent/task_answer", "cmd/theora/console_design.go", "cmd/theora/console_design_answers", "docs/core/design/15-engine.md", "docs/core/design/20-design-chat.md"]

touches: ["core/agent/finish.go", "core/agent/loop.go", "core/agent/schema.go", "core/agent/maestro.go", "core/agent/types.go", "core/agent/packet.go", "core/engine/answer.go", "core/engine/attempt.go", "core/engine/inherit.go", "core/engine/restart.go", "core/engine/reset.go", "core/engine/maestro_actions.go", "core/engine/maestro_packet.go", "core/graph/model.go", "core/graph/transition.go", "core/store/actions.go", "core/store/tasks.go", "core/store/runs.go", "core/store/retro_waits.go", "core/store/stored_question.go", "core/store/store.go", "cmd/theora/main.go", "cmd/theora/tasks.go", "cmd/theora/ui.go", "cmd/theora/console_api.go", "cmd/theora/console_project_detail.go", "docs/core/design/04-execution.md", "docs/core/design/05-storage.md", "docs/core/design/07-agent.md", "docs/core/design/10-cli.md", "docs/core/design/18-console.md", "core/store/human_question.go", "core/store/task_input.go", "core/store/maestro.go", "core/store/task_chat_answer.go", "core/engine/task_input.go", "core/engine/answer_wait.go", "docs/core/design/15-engine.md", "docs/core/design/20-design-chat.md"]

deps: []. checks: []. switch_on_merge: false. 이 Goal은 main의 완료 공급을 재사용하며 오래된 미완료 Task에 의존하지 않는다. 필수 동작 검증은 기존 소유 테스트에 두고 전체 검사는 gate가 한다. gate가 이미 맡는 전체 검사를 checks에 중복 등록하지 않는다.

### goal-review — 전체 결과와 기존 정상 기능의 정합성을 확인한다

선행은 remove-question이다. 새 구현의 main 병합 diff·현재 main을 위 최초 사용자 요청과 결과에 대조한다. 관련 advisor의 완료 Task가 제공한 현행 질문/답 기능은 실제 현재 source와 완료 Task의 병합 근거로 읽는다. 완료된 14개 Task를 다시 구현하거나 과거 의무를 되살리지 않는다. 이 Goal의 독립 최종 리뷰는 기존 advisor의 미완료 Goal 리뷰를 통과 처리하는 것이 아니다. 독립 리뷰가 문제를 찾으면 같은 goal-review Task의 정상 round로 수리·gate·독립 리뷰·엔진 병합한다. allowed·touches는 remove-question과 같은 등록 목록이다. checks: [].

## 3. 검증과 완료

현재 판본의 실제 정상 writer/입력 저장/실제 본 요청/재시작/정지·선택·닫힘과 자료 보존을 기존 소유 계약에서 focused 검사한다. 제거 대상은 실제 도구·CLI/API·전이 계약으로 검증하고 문서를 함께 맞춘다. 과거 바이너리 지원 검사는 요구하지 않는다. 후보 gate exit 0·독립 리뷰 PASS·엔진 병합과 최종 Goal review가 완료 조건이다. 이전 후보의 실패나 성공을 새 후보의 증거로 쓰지 않는다. 실제 설치·운영 성공은 별도 실제 관측 없이 주장하지 않는다.
