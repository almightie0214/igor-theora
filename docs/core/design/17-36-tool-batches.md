### 17.36 독립된 tool 호출은 한 응답에 묶는다

**§17.28 철회 반영 (2026-10-14).** 아래 방향 감독 역할·카드·점검 관련 설명과 당시 완료 조건은 이력이다. 현재 역할 카드는 일곱이며 끄기는 Curator·Retro에만 있다; 카드 배치·순서는 §17.26-4, 규칙 알림은 §17.28-7을 따른다.

**관측 (2026-10-10, `core.sqlite3`, implement 응답 중 function_call이 있는 것).** 요청은 이미 `parallel_tool_calls: true`(§8)지만 호출 하나뿐인 응답이 많다. 응답의 `Model` 기준으로 호출 하나뿐인 응답 비율·응답당 호출 수·run당 요청 수는 grok-4.7 49%·2.04·56.2 (run 51, 응답 2,868), gpt-6.1-sol 49%·3.10·20.5 (60, 1,232), gpt-6-luna 85%·1.41·50.8 (13, 661)이고, `Model`을 기록하기 전의 응답 7,233개는 84%·1.57이다. 왕복마다 대화 전체(평균 입력 67k~102k, 캐시 적중 95~98%)를 다시 보내고 2~7초가 든다. §7.6 예산은 캐시 입력을 세지 않으므로 이 비용은 예산에 거의 보이지 않지만 지연·캐시 입력 과금·provider 한도는 쓴다. 예: run 1596(p2-lessons `lessons-inject`)에서 `search` 1개 → `edit_file` 1개 → `edit_file` 5개 → `search` 1개 → `search` 1개 → `read_file` 1개가 각각 별도 응답이었다.

**결정.** 독립된 tool 호출은 한 응답에 묶는다. 현재 안내 위치는 `roles/tools.md`(공용 독립 호출 묶기)와 `roles/implementer/tools.md`(독립 edit 묶기)이며 §7.7의 파일 조립을 따른다 ([role-contracts-trim §0-4](../../design/role-contracts-trim.md#0-4-공용-tool-파일과-역할-고유-tool-d)). 고정 tool 안내 `toolInstructions`(implementer·reviewer 공통)에 `Put independent calls (several reads, searches or edits) in one response; they run in order.`를 넣었던 것은 당시 구현 이력이며, 그 상수는 role-contracts-trim에서 삭제했다. 실행 순서(§7.2의 순서대로·병렬 없음)와 종료 tool 뒤 호출을 무시하는 규칙은 그대로다. maestro·briefer·babysitter 안내는 바꾸지 않는다.

**설계 채팅 경계.** [chat-experience §6.1](../../design/chat-experience.md#61-안전-경계)의 optional boundary 검사에서 steer가 관측되면 현재 실행 중인 호출은 끝내고 결과를 기록하지만 배치의 나머지 호출은 실행·다음 대화 전송에서 제외한다. raw model_response는 바꾸지 않는다. 다른 역할의 배치 순서와 terminal 규칙은 그대로다.

**측정.** 운영 세션이 `.theora/evidence/batch-calls-20261010/calls_per_response.py`(읽기 전용)로 센다. 집단은 run의 `model_request`에 이 문장이 있는 implement run(`batch`)과 나머지(`before`)이고, 모델은 각 응답의 `Model`이다. 모델별 호출 하나뿐인 응답 비율, 응답당 호출 수, run당 요청 수, 평균 입력과 캐시 적중 비율을 출력한다. `batch` 집단이 implement run 30개 이상이 되면 위 관측과 같은 모델끼리 비교해 이 절에 적는다. 줄지 않으면 문장을 뺀다. 지연은 이 스크립트가 세지 않는다 (events `at`의 요청·응답 간격으로 따로 본다).

**측정 결과 (2026-10-13, `calls_per_response.py`).** `batch`에서 function_call 응답이 있는 고유 implement run은 456개다(모델별 run 수는 중복 포함). 같은 모델의 `before` → `batch`: gpt-6.1-sol(run 60 → 425)은 호출 하나뿐인 응답 49% → 39%, 응답당 호출 3.10 → 3.57, run당 요청 20.8 → 12.5, 평균 입력 91k → 82k. grok-4.7(51 → 8)은 49% → 48%, 2.04 → 2.10, 57.1 → 63.4로 표본이 적다. claude-opus-5-5(2 → 25)는 62% → 58%, 1.66 → 1.68. gpt-6-luna는 `batch` run이 없다. 표본이 가장 큰 gpt-6.1-sol에서 묶음이 늘었으므로 문장을 둔다. run당 요청 수 감소에는 그 사이의 다른 변경(Task 크기, §17.35 이후 packet)도 섞여 있어 이 문장만의 효과로 보지 않는다.

**당시 구현 순서와 범위 (이력: 삭제된 상수를 전제로 한 테스트 완료 조건 포함).** 상수 한 문장이고 §17.35의 Task와 겹치는 코드가 없으므로 §17.35 Goal 진행 중에 이 절의 PR이 함께 고친다 (절 순서의 예외). 문장 자체를 고정하는 테스트는 두지 않는다 (문장 수정만 막는다). 완료 조건(기존 테스트가 그대로 통과): `TestLoopEndsOnSubmitAndIgnoresLaterCalls`(한 응답의 여러 호출을 순서대로 실행하고 종료 tool 뒤는 무시), `TestLessonsAppendedToImplementerInstructions`(implementer·reviewer instructions가 `toolInstructions`로 끝나고 교훈은 그 뒤), `TestCodexBodyEnablesParallelToolCalls`(요청 본문의 `parallel_tool_calls: true`), 그리고 gate exit 0. 변경 허용 경로: `core/agent/loop.go`(`toolInstructions`만), `docs/core/DESIGN.md`(§17.36만).

