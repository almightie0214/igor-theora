# 사람이 '응'만 하던 막힘을 Maestro와 엔진이 푼다 (self-grant)

막힌 Task가 사람에게 넘어오는 것은 사람이 소유한 결정(결과·화면·비용·환경·권한)일 때뿐이다. Goal 결과를 그대로 따르는 경로 확장은 Maestro가 스스로 승인하고, head를 병합하지 못한 이어 가기·이어받기는 엔진이 구현자에게 그 사실과 다음 절차를 알려 구현자가 다시 prepare를 묻지 않는다.

## 0. 결과

사용자 요청(2026-10-25): "그리고 지금 중간에 막히면 채팅 열어서 대응하는데, 간혹 내가 꼭 '응' 하고 대답을 해야만 할 때가 있는것 같더라? 그것도 자동화 하고싶어." 원인 설명 뒤 Maestro 권한 범위로 "DESIGN 동기화+원인 자리"를 골랐다(새 패키지·공개 계약·화면·결과 변경은 계속 사람에게).

관측(운영 DB, 넘김 분석 대화 7개 전부): 각 대화에서 사람의 첫 결정은 모두 비서 권고안을 그대로 보내라는 승인이었다("응"·"보내"·"일단 그냥 보내자."). chat 65에는 그 뒤 엔진 재시작 때문의 재시도 요청이 한 번 더 있다.

- 4건(T-972 lang-log, T-963 lang-board, T-970 lang-api, T-983 host-wire): 구현자가 리뷰 지적을 고치려고 DESIGN 장(`docs/core/design/18-console.md`, `03-budgets.md`·`04-execution.md`·`11-config.md`)의 문장 한두 개를 Goal이 이미 정한 동작에 맞추게 해 달라고 물었다. Maestro는 매번 "Task 허용 경로·설계 경로 목록에 없고 §3.5도 아니어서 제가 경로를 늘릴 수 없다"며 넘겼다. T-983에서는 "DESIGN 인덱스의 touches 포함도 충족하지 않는다"고 적었다.
- 1건(T-982 host-core): 리뷰 지적의 원인이 기존 패키지 `core/engine`의 `CanSwitch`(`rebuild.go`)에 있었고, 구현자가 그 파일과 회귀 테스트 추가를 물었다. Maestro는 "§3.5의 같은 패키지 딸린 변경에도 해당하지 않는다"며 넘겼다.
- 2건(T-965 lang-settings): head sync note가 implement에서 `dirty` 3개(run 11327·11406·11407), 이어받는 prepare에서 `conflict` 2개(run 11412·11417)였다. 구현자는 packet의 `base_commit`이 선행 `lang-chat` 병합 commit을 포함하지 않는 것을 보고 "통합 head로 다시 prepare/sync해 달라"고 두 번 물었다. Maestro는 retry를 두 번 쓰고 사람에게 넘겼으며, 사람이 "그대로 submit하면 capture가 병합하고 충돌이면 충돌 round"라고 알려 준 뒤에야 풀렸다.

결과:

- **Goal 결과를 따르는 경로 확장은 Maestro가 승인한다.** Maestro 계약의 스스로 판단 (a)·(d)를 다음으로 넓힌다. Maestro는 `update_goal`로 allowed·touches에 더한 뒤 answer하며 escalate하지 않는다.
  - (a) `docs/core/design/` 아래 DESIGN 장의 문장이 이 Task가 바꾸는 동작에 대해 Goal 설계·등록된 결과나 다른 DESIGN 규칙과 어긋나고, 그 문장을 맞추는 것이 Goal 범위 안이면 그 장 파일을 더한다. answer 첫 줄에 맞출 문장(절)을 적고 Task는 그 문장만 고친다. 지금의 "`docs/core/DESIGN.md`가 touches에 있을 때"라는 조건은 없앤다. DESIGN이 장 파일로 나뉜 뒤 `DESIGN.md`는 인덱스라 이 조건이 거의 성립하지 않아 (a)가 사실상 쓰이지 않았다.
  - (d)(iii) 이 Task의 gate 실패·리뷰 지적의 원인이 Task 경로 밖의 기존 패키지에 있는 기존 production 파일에 있고(AGENTS.md 원인 규칙), 그 수정이 Goal 결과·공개 API·CLI·HTTP 계약·화면·비용·환경·권한을 바꾸지 않으면 그 파일과 그 패키지의 기존 테스트 파일을 더한다. 같은 패키지 파일은 지금처럼 §3.5가 덮는다.
  - 경로 승인은 경로만 승인한다. 변경 자체에 DESIGN §3.2 예외(플랫폼 분기·goroutine·의존성 등)나 사람 소유 결정(결과·공개 계약·화면·비용·환경·권한)이 들면 경로와 무관하게 escalate한다. 설계에 없는 새 패키지·디렉터리도 지금처럼 escalate한다. 이미 Goal 설계 Task 단락에 적힌 새 패키지는 지금의 (d)(i)대로 승인한다.
  - 기록은 등록본 Task의 allowed·touches, `update_goal` note(`changed`·`before`), answer 첫 줄(더한 경로와 근거)이다. Goal 설계 파일은 다시 쓰지 않는다. 설계 파일은 결과·방식의 정본이고 경로 목록은 등록 때의 계획이다. 경로 하나마다 Maestro가 수백 줄 설계 전체를 다시 쓰게 하면 출력 비용이 크고 Goal review 시작 뒤에는 design 변경이 거부되어 같은 승인을 못 하게 된다. 지금의 (d)(i)·(ii) 승인도 설계 파일을 고치지 않는다. DESIGN §3.5-5의 "규칙 밖 승인은 Goal 설계에 적는다"는 구현자·사람의 규칙 밖 승인 규칙으로 두고, Maestro 경로 승인의 기록은 위 셋이라고 같은 절에 한 문장으로 적는다.
- **head를 병합하지 못한 이어 가기·이어받기를 구현자에게 알린다.** head sync 결과가 `same`이 아니면 결과마다 고정 문구 하나를 implementer에게 보낸다. `merged`는 지금 문구 그대로다. 병합하지 못한 세 결과는 공통으로 다음을 알린다: 통합 head `<to>`가 이 worktree에 병합되지 않았다(결과 이름). base는 `<from>` 그대로라 그 사이 main에 들어간 선행 Task 변경은 worktree에 없을 수 있다. 다시 prepare·동기화를 요청하지 말고 작업을 마쳐 submit하라. 엔진이 capture(무변경 병합 tree round면 merge)에서 그때의 통합 head를 반영하고, 충돌하면 같은 attempt의 충돌 round를 연다. 선행 변경이 필요한 검사는 그 뒤 확인한다. `pending_merge`에는 한 문장을 더한다: 진행 중인 병합이 있으니 충돌 표식을 풀어 그 병합을 먼저 마친다(표식이 남으면 capture가 commit 전에 `conflict_unresolved` round로 돌려보낸다). 이 안내는 DESIGN §4.3-3·§4.8의 지금 동작을 그대로 설명하며 엔진 동작은 바꾸지 않는다. 같은 attempt 이어 가기의 Restart·round 메시지, 대화를 잇는 `# Attempt n` 안내, 새 대화로 이어받는 packet의 `Inherited worktree` 줄이 모두 이 문구를 받는다.

확인:

- 리뷰 전 필수(Task별 §4): `go test ./core/agent -run '^TestRoleFiles$' -count=1`, `go test ./core/engine -run '^(TestHeadSynchronization|TestAttemptInheritance)$' -count=1`. 설계자가 origin/main 3a3e3caa에서 둘 다 exit 0을 확인했다. 전체 검사는 gate가 한다.
- 착륙 뒤 운영 관찰(운영자): 두 Task가 모두 main에 들어가고 `theora status` 엔진 줄·`run.state`의 실행 바이너리 판본이 `unmerged-notice` 병합 commit을 포함한 뒤부터 센다(역할 계약은 run마다 다시 읽지만 엔진 문구는 바이너리 교체 뒤 적용된다). 그 뒤 넘김 10건에서 경로 확장(DESIGN 동기화·원인 자리)과 head sync 재-prepare 질문이 사람 넘김으로 오지 않는지 받은편지함·넘김 분석 대화로 본다. Maestro가 그런 확장을 승인한 run의 answer 첫 줄에 더한 경로와 근거가 있는지 확인한다.

## 1. 부족한 것

- Maestro 계약(`roles/maestro/agent.md`) 스스로 판단 (a)는 `docs/core/DESIGN.md`가 touches에 있을 때만 성립한다. DESIGN 장 파일의 문장과 Goal 결과가 어긋날 때 승인할 자리가 없다.
- 같은 계약 (d)는 (i) 설계 Task 단락의 경로 목록, (ii) touches 패키지 안의 파일만 덮는다. 원인이 다른 기존 패키지에 있을 때 승인할 자리가 없다. 계약은 escalate 목록 끝의 "Never quietly broaden paths beyond case (d) or §3.5"로 끝난다.
- DESIGN §12.4는 경로 확장을 누가 판단하는지 적지 않는다. OPERATOR-BRIEF §4의 "범위 안 경로 확장을 직접 승인"이 가리킬 정본 문장이 없다.
- `core/engine/head_sync.go`의 `syncOpeningImplement`는 `merged`일 때만 `headSyncText`를 `a.feedback`에 붙인다. 다른 결과는 note에만 남는다.
- 이어받기는 `mergeIfMoved`(`inherit_move.go`)가 note를 쓰고 `merged bool`만 돌려준다. `finishAdopt`·`bindTalk`·`attemptNotice`(`inherit.go`)는 그 bool만 받아 병합하지 못한 결과를 모른다. 새 대화 경로의 `markInheritedPacket`은 HEAD·base만 적는다. 그래서 `conflict`·`dirty`·`pending_merge`는 구현자에게 전달되지 않는다. 같은 원인(결과를 bool로 줄여 전달)이 이 세 자리 모두에 있다.

## 2. 설계

### 2.1 Maestro 경로 판단 (Task `path-grant`)

- `roles/maestro/agent.md`의 스스로 판단 (a)를 §0의 (a)로 바꾸고 (d)에 (iii)을 더한다. "Cases (i) and (ii) take precedence over the general escalation list below"는 "(a) and (i)–(iii) decide the path question ahead of the escalation list below; they approve paths only, and a DESIGN §3.2 exception or a human-owned decision in the change itself still escalates"로 바꾼다. 기록 규칙(§0, 설계 파일은 다시 쓰지 않음)을 한 문장으로 둔다. escalate 목록의 "Never quietly broaden paths beyond case (d) or §3.5"는 "beyond cases (a), (d) or §3.5"로 맞춘다. answer 첫 줄에 더한 경로와 근거(설계 절·DESIGN 문장·원인 위치)를 적는 지금 규칙을 (a)·(iii)에도 그대로 쓴다. 계약 길이는 §12.1의 agent.md 상한 안이다(지금 약 15,300자).
- DESIGN §3.5-5에 "Maestro의 경로 승인(§12.4)은 등록본 allowed·touches·`update_goal` note·answer가 기록이며 Goal 설계 파일을 다시 쓰지 않는다"를 한 문장으로 더한다.
- DESIGN §12.4 「스스로 판단하고 사람에게 넘기기」에 현재 동작과 이유를 한 단락으로 적는다. Maestro는 경로 확장을 스스로 판단한다. Goal 설계 Task 단락의 경로, touches 패키지 안의 파일, Goal 설계·결과나 다른 DESIGN 규칙과 어긋난 DESIGN 장 문장의 동기화, gate 실패·리뷰 지적의 원인이 있는 기존 패키지의 기존 파일이 대상이다. 경로 승인은 경로만 승인하며 설계에 없는 새 패키지·디렉터리, §3.2 예외, 결과·공개 계약·화면·비용·환경·권한을 바꾸는 변경은 escalate한다. 기록은 §3.5-5의 Maestro 문장을 따른다. 이유는 사람이 매번 같은 승인을 하던 범위를 판단자에게 두어 넘김을 사람 소유 결정으로 좁히는 것이다.
- `core/agent/contract_role_files_test.go`의 `TestRoleFiles` maestro 필수 구절에 새 (a)·(iii)의 핵심 구절을 더하고, 옛 조건 "when docs/core/DESIGN.md is in the Task's touches"를 금지 구절(`!`)로 둔다.
- implementer 계약과 DESIGN §3.5는 바꾸지 않는다. 구현자는 지금처럼 §3.5 밖 경로를 needs_input으로 묻고, 그 질문은 사람이 아니라 Maestro에게 간다.

### 2.2 병합하지 못한 head 안내 (Task `unmerged-notice`)

- `headSyncText(note)`가 `same`이 아닌 모든 결과를 문구 하나로 만든다. `merged`는 지금 문구, `conflict`·`dirty`는 §0의 공통 안내, `pending_merge`는 공통 안내에 병합을 먼저 마치라는 문장을 더한 것이다. `same`은 빈 문자열이다.
- `syncOpeningImplement`는 결과와 무관하게 `headSyncText`가 빈 문자열이 아니면 `a.feedback`에 붙인다. base·candidate 갱신은 지금처럼 `merged`일 때만 한다.
- 이어받기는 bool 대신 head sync note를 전달한다. `mergeIfMoved`가 note를 돌려주고 `finishAdopt`·`bindTalk`·`attemptNotice`·`markInheritedPacket`이 그 note로 같은 `headSyncText`를 쓴다. 병합한 head(`incorporated`)는 note에서 정한다(`merged`면 `to`, 아니면 기록 base). 이동 경로(`completeMove`·이동 함수)도 같은 반환을 쓴다.
- DESIGN §4.7 「implement를 열기 전 head sync」와 「다음 prepare의 worktree 이어받기」에 이 안내를 현재 동작과 이유(구현자가 선행 변경이 없다고 재-prepare를 묻지 않게)로 적는다. TESTS.md의 HeadSynchronization·AttemptInheritance 줄에 병합하지 못한 head 안내를 더한다.
- 테스트: `caseRestartSyncConflictLeavesWorktree`의 세 결과마다 implement 첫 요청(또는 `a.feedback`)에 병합되지 않은 head와 submit 안내가 있고 `merged` 문구는 없는지 단언한다. `TestAttemptInheritance`에 이어받은 tree의 head sync가 `conflict`인 행을 더한다. `bindTalk`의 두 갈래를 각각 본다: 새 대화(`gate_failed` 등 `keepsTalk` 거짓)는 첫 요청 packet의 `Inherited worktree` 줄에, 대화를 잇는 실패(`merge_raced` 또는 `budget_exhausted` 한도 실패)는 `# Attempt n` 안내에 같은 안내가 있고, 두 경우 모두 prepare result의 `base_commit`이 기록 base인지 본다. 한 갈래만 고치면 다른 행이 실패한다.

## 3. 하지 않는 것

- 넘김 분석 대화가 사람 대신 답하거나 보내지 않는다. 사람의 권한을 비서에게 넘기는 것이어서 사용자가 고른 방향(원인 제거)과 다르다.
- 엔진이 Maestro의 경로 확장을 기계적으로 검증하는 장치를 더하지 않는다. 지금도 경로 판단은 계약 규칙이며, 승인 근거는 answer 첫 줄과 독립 리뷰가 본다.
- head sync 동작(병합·abort·base 유지·capture_sync·충돌 round)은 바꾸지 않는다. 안내 문구만 더한다.
- Maestro packet에 head sync 결과를 더하지 않는다. 구현자가 묻지 않게 되면 Maestro에게 오지 않는다.

## 4. Task

### path-grant

제목: Goal 결과를 따르는 경로 확장을 Maestro가 승인하게 한다.

§2.1을 구현한다. 읽을 DESIGN 절: §3.5, §12.1, §12.4. 리뷰 전 필수 검사: `go test ./core/agent -run '^TestRoleFiles$' -count=1`. 전체 검사는 gate가 한다.

허용 경로: `roles/maestro/agent.md`, `docs/core/design/03-budgets.md`, `docs/core/design/12-roles.md`, `core/agent/contract_role_files_test.go`.

### unmerged-notice

제목: head를 병합하지 못한 이어 가기·이어받기를 구현자에게 알린다.

§2.2를 구현한다. 엔진은 Task 병합 뒤에도 동작해야 한다(문구 추가와 내부 반환형 변경뿐). 읽을 DESIGN 절: §4.3-3, §4.7, §4.8. 리뷰 전 필수 검사: `go test ./core/engine -run '^(TestHeadSynchronization|TestAttemptInheritance)$' -count=1`. 전체 검사는 gate가 한다.

허용 경로: `core/engine/head_sync.go`, `core/engine/inherit.go`, `core/engine/inherit_move.go`, `core/engine/contract_head_sync_test.go`, `core/engine/contract_inherit_test.go`, `core/engine/contracts_test.go`, `docs/core/design/04-execution.md`, `docs/core/TESTS.md`.
