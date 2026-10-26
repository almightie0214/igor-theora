# A/B 비교로 도구·계약·리뷰어 효과를 판정한다 (compare-ab)

지금의 비교(`theora compare add`)는 완료된 Task를 원래 구현이 시작된 커밋에서 arm마다 다시 돌리지만, arm이 바꿀 수 있는 것은 구현 모델 사슬 하나다. 이 Goal은 arm이 리뷰어 모델·구현자 도구·역할 계약도 바꾸게 하고, 모든 비교에 두 arm 밖의 고정 심판을 두며, 보고서가 결과·비용·쌍 비교를 구체적으로 보이게 한다.

## 0. 결과

사용자 결정(2026-10-26, 운영 세션). 출발점은 "lane을 띄우는 게 확실히 좋았는지 판단할 방법"이었다. 결정 순서:

1. 쌓인 기록만으로는 선택 편향이 남는다. 같은 Task를 주면 모델은 매번 같은 선택을 하므로, A/B는 사용 여부가 아니라 도구가 있느냐 없느냐로 갈라야 한다. → arm마다 줄 도구를 정할 수 있어야 한다.
2. 도구 외에 구현자 계약도 arm마다 바꿀 수 있게 한다.
3. 리뷰어 설정도 arm마다 바꿀 수 있어야 한다. 구현 모델을 같게 두고 리뷰어만 바꿔 어느 쪽이 더 잘 돌아가는지 본다. 리뷰어는 깐깐하기만 해서 좋은 것이 아니고, 같은 지적이라도 현상을 짚는지 원인을 짚는지에 따라 다음 대응이 달라지므로, 리뷰어는 같은 diff를 다시 리뷰하는 방식이 아니라 파이프라인 전체로 비교한다.
4. 보고서에 판정을 더하는 김에 모든 A/B 보고서를 구체적으로 업그레이드한다.
5. 지금 비교를 만들어 돌리지는 않는다.

측정(`.theora/evidence/compare-ab/lanes-task-20261026.txt`, 같은 폴더의 `lanes_task.py`, 프로젝트 DB 읽기 전용): 2026-10-22 이후 sol(`codex/gpt-6.1-sol`)만 구현한 완료 Task 148개를 최종 병합 diff 크기로 묶었다. lane은 부모 implement run의 자식 중 stage implement인 run이다(원인 판정 자식 run은 세지 않는다). 같은 크기에서 lane을 쓴 Task가 더 느리고 비쌌다(중앙값, 토큰은 lane·리뷰 포함 입력).

| 변경 줄 수 | lane | Task 수 | 한 번에 끝남 | Task 전체 시간 | 입력 토큰 |
| --- | --- | --- | --- | --- | --- |
| 100~300 | 씀 | 34 | 19 | 26.7분 | 6.9M |
| 100~300 | 안 씀 | 11 | 7 | 16.4분 | 2.3M |
| 100 미만 | 씀 | 18 | 6 | 32.0분 | 13.0M |
| 100 미만 | 안 씀 | 22 | 18 | 12.5분 | 1.7M |

이 차이가 lane 때문인지, lane을 고른 Task가 원래 더 어려웠기 때문인지(선택 편향 가설)는 기록으로 가를 수 없다. 같은 Task를 도구 유무로 다시 돌리는 비교가 필요하며, 지금 비교에는 그 장치가 없다.

결과(착륙 뒤 참이어야 하는 것):

1. 비교 plan의 arm은 구현 모델 사슬과 함께 리뷰어 모델 사슬, 구현자에게서 뺄 도구, 역할 계약 폴더를 정한다. 리뷰어를 적지 않은 arm은 등록 시점 실행 설정의 리뷰어로 고정된다. 비교 attempt 안의 모든 run(구현·lane·리뷰·원인 판정)과 인증 일시정지가 그 arm의 설정을 쓰고, harness `AGENTS.md`는 바뀌지 않는다.
2. 모든 비교는 심판 모델 사슬 하나를 정한다. 리뷰를 통과해 done이 된 arm 결과마다 엔진이 슬롯 밖에서 심판 리뷰를 한 번 돌린다. 심판은 모든 arm에 같고 어떤 arm의 구현·리뷰어 모델과도 다르며, 실행 설정의 리뷰어 계약으로 이전 지적 없이 처음 보는 리뷰를 한다. 심판은 arm의 상태·결과·비용·시간을 바꾸지 않고 따로 기록된다.
3. 비교 보고서(콘솔 화면과 `/api/compare/report/<id>` JSON)가 arm 구성, 결과(자기 리뷰 통과·심판 통과·심판 blocking·r1 통과·round·질문·실패 종류·findings·원인 판정 미해결), 비용·시간(단계별 토큰과 캐시 적중·단계별 시간·lane·변경 줄), 기준 arm 대비 쌍 비교(심판 우세·같음·열세, round·시간·토큰의 중앙 차, 토큰 합 비율)를 보인다. 심판 토큰은 arm 비용과 따로 보인다. 모델 교체용 고정 안내 기준과 `rule`은 없어진다.
4. 콘솔 비교 만들기 대화상자가 arm별 리뷰어·뺄 도구·계약 폴더와 비교의 심판을 받는다.
5. DESIGN과 TESTS가 위를 현재 동작으로 적는다.

확인:

- 리뷰 전 필수 검사는 Task마다 §4에 적는다. 전체 검사는 gate가 한다.
- 착륙 뒤 운영 관찰(운영 세션, 미실행): 콘솔 `/compare/report/harness-1`(심판 이전의 완료된 비교)과 비교 만들기 대화상자를 열어 새 표가 그려지고 없는 값이 `–`인지 스크린샷으로 `.theora/evidence/compare-ab/`에 남긴다. 실제 비교(예: delegate 있음/없음)의 등록·시작은 사용자가 정한다. 이 Goal은 비교를 등록하지 않는다.

## 1. 부족한 것

- 1-1 arm이 구현 모델 사슬만 정한다. `cmd/theora/compare.go`의 `comparePlan.Arms` 값은 implementer 역할 목록 하나이고 Task 메타(`compareTaskMeta`, 엔진의 `compareMeta`)에는 `Role` 하나만 있다.
- 1-2 attempt 안의 run 설정이 한 자리에서 정해지지 않는다. 모델은 `attemptModel`(구현만 메타 사용)·`attemptProvider`·`fail`의 인증 일시정지(`pauseAuth`에 구현만 메타 전달)·`cause_check.go`의 `causeSpec`(`agentModel` 직접 사용)이 각자 고른다. spec도 `agentSpec`과 `causeSpec`이 따로 조립한다. 계약은 `agent.Spec.ContractPath`가 역할 계약과 `AGENTS.md`를 같은 `ProjectContracts` 루트로 찾고, skills 검사(`readSkills`·`readSelectedSkill`)는 그 루트를 다시 직접 쓴다. 도구는 보이는 목록(`specTools`)과 실제 호출 처리(`loop.executeCall`·`implementerCall`, `tools.go`의 `executeTextTool`과 `toolAvailable`)가 역할만으로 따로 판정한다. 그래서 arm 값을 일부 자리에만 넣으면 원인 판정·harness·호출 경로가 다른 설정으로 돈다.
- 1-3 통과 판정이 arm 자신의 리뷰어에 묶여 있다. 비교 Task의 done은 그 arm 리뷰의 pass(`ReviewPassed`)다. 리뷰어가 arm마다 다르면 passed·r1 PASS는 서로 다른 기준이 되고, 리뷰어가 같아도 통과한 결과끼리의 결함 차이는 보이지 않는다. 두 arm 밖에서 결과를 판정하는 run이 없다.
- 1-4 장부(`store.AttemptRow`)에 lane 수·원인 판정 결과·최종 변경 크기가 없고, 원인 판정 run의 토큰은 Implement에 더해진다(`AttemptLedger`의 자식 run 귀속). 리뷰어를 바꾼 비교에서 리뷰 쪽 비용이 구현 쪽으로 섞인다.
- 1-5 보고서 요약(`compareSummaries`)은 implement 토큰·rounds·wall·findings만 집계하고, 장부에 있는 review·기타 토큰, 캐시, 단계별 시간, 질문 수, 실패 종류(Outcome)를 보이지 않는다. arm별 합·평균뿐이라 같은 Task끼리의 차이도 없다. `compareRule`과 화면의 고정 기준(20쌍·15%p·절반)은 r1 PASS율 차와 implement 토큰만 보므로, 리뷰어를 바꾸면 기준이 맞지 않고 리뷰 비용이 빠져 틀린 결론으로 이끈다.
- 1-6 콘솔 만들기 대화상자(`compareDialog`·`compareArm`·`comparePlan`)는 arm당 구현 모델·강도·fast만 받는다.
- 1-7 비교 arm Task가 원 Task의 `checks`를 잃는다(`compareCard`가 복제 필드를 손으로 고른다). 원래 요구한 검증 없이 돈 파이프라인끼리 비교하게 된다.

## 2. 변경

### 2.1 비교 plan과 메타

arm 값은 역할 목록이 아니라 객체다. 예:

```json
{"id":"lanes-off",
 "grader":[{"provider":"claude","model":"claude-opus-5-5","effort":"high"}],
 "arms":{
  "a":{"implementer":[{"provider":"codex","model":"gpt-6.1-sol","effort":"high"}]},
  "b":{"implementer":[{"provider":"codex","model":"gpt-6.1-sol","effort":"high"}],"without":["delegate"]}},
 "tasks":["sample/first"]}
```

- `implementer`(필수)·`reviewer`(선택)는 지금 arm 값과 같은 역할 목록이며 같은 검증(`config.Parse`의 역할 목록 규칙, `resolveRoleList`)을 지난다. `reviewer`가 없으면 등록 시점 실행 설정의 리뷰어를 같은 방식으로 해석해 메타에 고정한다.
- `without`(선택)은 구현자 tool 이름의 중복 없는 목록이다. 허용 값은 implementer tool 목록의 이름 중 `submit`을 뺀 것이며, 검증은 agent 패키지가 내보내는 같은 목록을 읽는다.
- `contracts`(선택)는 프로젝트 루트 기준 상대 폴더이며 그 아래 `roles/<role>/`에 `implementer`·`reviewer`·`cause` 중 하나 이상의 역할 계약을 둔다. 각 역할 폴더는 프로젝트 계약과 같은 검사(`projectContractPath`·`checkProjectContract`)를 지난다. 등록은 그 역할 폴더들의 (상대 경로, 내용) 목록으로 sha256을 계산해 `.theora/compare/contracts/<sha256>/roles/<role>/`에 둔다. 같은 경로가 이미 있으면 그대로 쓰고, 없으면 임시 폴더에 쓴 뒤 이름을 바꿔 게시한다. 복사본은 내용으로 식별되므로 등록이 실패해도 지우지 않으며, 같은 id의 동시 등록이 서로의 복사본을 건드리지 않는다. 메타에는 sha256만 둔다.
- `grader`(필수)는 역할 목록이다. 심판 사슬의 어떤 provider/model도 어떤 arm의 implementer·reviewer 사슬에 있으면 거부한다(자기 결과·자기 리뷰를 심판하지 않게 하는 것이 심판의 이유다).
- 모르는 키는 지금처럼 거부한다. 슬롯·id·Task 규칙은 그대로다.
- arm Task 복제: 지금 `compareCard`는 원 Task의 `spec`·`touches`·`allowed`·`brief`만 손으로 골라 옮겨 `checks`(리뷰 전 필수 검사, 후보 gate와 packet이 쓴다)가 빠진다. 복제는 원 Task의 작업과 수용 조건을 정하는 저장 필드 전부(`spec`·`touches`·`allowed`·`brief`·`checks`·`reverts`)를 저장 바이트 그대로 옮기고, 식별·순서·상태 필드(id·title·deps·seq·status·attempt·blocked_reason·merged_commit·compare)만 새로 정한다. `graph.Task`의 필드마다 복제인지 새로 정함인지를 분류하는 계약 테스트를 두어, 새 필드가 분류 없이 생기면 실패하게 한다. CLI와 콘솔은 같은 `addComparePlan`을 지나므로 이 한 자리에서 고친다.

Task 메타(`compareTaskMeta`·`compareMeta`, DESIGN §5의 `tasks.compare`)는 `role`(구현) 옆에 `reviewer`·`grader`(해석된 Role), `without`, `contracts`(sha256, 없으면 빈 값)를 담는다. 엔진은 `reviewer`·`grader`가 없는 메타를 비교 attempt로 시작하지 않는다(`readCompare` 거부).

비교 결과 보존: 비교 candidate는 main에 병합되지 않고, done 처리(`applyCompleted` 뒤 `finish`)는 Task worktree와 브랜치를 지운다. 그래서 비교 attempt는 `ReviewPassed`를 돌려주기 전에 `refs/theora-compare/<goal>/<task>`를 통과 candidate로 쓴다. 이 이름 공간은 통합 ref(`refs/theora/<branch>`, `checkTheoraRef`)와 접두 관계가 없어 어떤 `project.branch`와도 충돌하지 않는다. 쓰기·읽기는 gitops의 전용 함수 하나가 하며 Goal·Task id가 ref 이름 규칙(`check-ref-format`)을 통과해야 한다. ref는 지우지 않는다(비교 결과의 증거이며 같은 Task의 새 attempt가 덮어쓴다). grader 메타를 쓰기 시작하는 Task가 보존도 함께 넣으므로, 심판이 아직 없는 판본에서 끝난 arm도 나중에 심판할 수 있다. 열린 비교 Goal은 지금 없으며(`theora-compare-ds-2`는 닫힘), 닫힌 비교의 보고서는 없는 필드를 `–`로 그린다.

### 2.2 arm 설정의 적용은 한 자리

- 엔진에서 attempt의 역할 run 설정(모델, 역할 계약 루트, 뺄 tool)을 정하는 함수를 하나로 둔다. 비교 attempt면 implementer·lane은 메타 `role`, reviewer·cause는 메타 `reviewer`를 쓰고, 계약 복사본에 그 역할 폴더가 있으면 그 루트를, implementer와 lane이면 `without`을 돌려준다. 보통 attempt는 지금 값이다. `agentSpec`·`causeSpec`·lane spec과 모델만 쓰는 `attemptProvider`·`fail`의 인증 일시정지가 모두 이 함수를 지난다. `causeSpec`이 따로 조립하던 공통 필드도 같은 조립을 쓴다.
- 계약: `agent.Spec`에 arm 역할 계약 루트를 두고, `Spec.ContractPath`는 `roles/<role>` 해석에서만 그 루트를 프로젝트 계약보다 먼저 본다. `AGENTS.md` 해석은 지금 규칙 그대로다. `ContractPath`가 고른 루트를 함께 돌려주고, skills 검사는 `ProjectContracts`를 다시 쓰지 않고 그 루트를 쓴다. `ContractSources` 등 `ContractPath`의 다른 호출도 같은 반환을 쓴다.
- 도구: `agent.Spec`에 뺄 tool 이름을 둔다. 요청 틀(`RequestFrame`)이 고정한 tool 목록이 보이는 목록이자 호출 허용 목록이다. `specTools`가 뺄 이름을 목록에서 빼고, `executeCall`은 고정 목록에 없는 이름의 호출을 역할별 처리 전에 목록에 없는 tool 호출로 거절한다. 역할별 경로(`implementerCall`·`executeTextTool`)는 이 검사 뒤에만 닿는다. `delegate`를 빼면 엔진은 `Spec.Delegate`도 두지 않는다.

### 2.3 심판 run

- 심판은 arm attempt의 stage가 아니라 done이 된 비교 Task에 대한 슬롯 밖 run이다. arm attempt는 지금처럼 리뷰 pass에서 `ReviewPassed`로 끝나고(구현 캐시 유지도 지금처럼 끝난다), 심판의 실패·중단·재시작은 arm의 상태·attempt·비용에 닿지 않는다.
- 대상: Task의 `merged_commit`을 §2.1의 보존 ref로 확인한 뒤 펼친다. ref가 없거나 다른 commit이면 grade는 실패로 기록하고 다시 대기하지 않는다.
- 대기: 메타에 `grader`가 있는 done 비교 Task 중 성공한 grade run이 없고 interrupted가 아닌 실패 grade run이 2개 미만인 것. 착륙 확인(`PendingChecks`)과 같은 대기 규칙이다. 한 번에 하나만 돌리며 착륙 확인처럼 ancillary 조건과 background job으로 시작한다. 엔진의 background job 칸은 지금 수집(`scheduler.go`)·읽기 확인·재빌드 대기(`rebuild.go`의 `readWorkersActive`·`waitingRuns`)가 각자 손으로 열거한다. 이 목록을 엔진의 칸 목록 하나로 모으고 grade 칸을 그 목록에 둔다. 그래서 종료 취소·합류(§15.2), 완료 수거, 안전 교체의 대기(§15.4)가 grade를 착륙 확인과 같이 다룬다. 엔진 재시작이 열린 grade run을 interrupted로 닫으면 다시 대기에 든다. 성공한 run이 기록이므로 중복 실행하지 않는다.
- 실행: run은 그 비교 Task의 현재 attempt에 stage `grade`로 기록하고, `.theora/worktrees/grade`에 Task의 `merged_commit`(통과 candidate)을 detached로 펼친다. reviewer 역할 spec이며 모델은 메타 `grader`, 계약은 실행 설정의 리뷰어 계약(arm 루트와 `without` 없음), packet은 round 1 리뷰와 같은 Task·`base..merged_commit`이고 이전 지적·dispositions·원인 판정이 없다. 결과는 `submit_review` 결과에 엔진이 센 변경 줄 수(`lines`: base..candidate numstat의 추가+삭제)를 더한 run result다. provider 거부의 인증 일시정지는 착륙 확인과 같다.
- stage 목록: `runs.stage` CHECK와 코드의 stage 목록에 `grade`를 더한다(기존 DB는 05-storage의 CHECK 재구성 규칙). grade는 측정 run이다: Task의 현재 stage·실행 표시·attempt 결과·시간·retro 지표·issue 알림에 들지 않고, 사용량(usage·model_usage)에는 든다. Jev용 `judge_usage`에는 쓰지 않는다. stage 이름을 열거하는 모든 자리를 같은 Task에서 이 규칙으로 분류한다. 지금 그런 자리의 예: `runs.go`의 attempt 규칙, `schema.sql`·`runs_rebuild.go`의 CHECK, `provider.go`의 리뷰어 stage, `store/console.go`의 현재 stage 제외, `retro_runs.go`의 분류, `attempt_ledger.go`, 콘솔 `12-names.js`의 stage 이름(`심판`).

### 2.4 attempt 장부

`store.AttemptRow`에 다음을 더한다: 심판 verdict(`grade`, 없으면 빈 값)·blocking 수·변경 줄 수(`grade_lines`), 심판 사용량(`Grade` Usage, Implement·Review·Other에 넣지 않음), lane run 수(자식 stage implement), 원인 판정한 fixed 번호 수와 그중 미해결 수(자식 stage review의 prior). 원인 판정 run의 토큰은 Implement가 아니라 Review에 더한다(lane 토큰은 지금처럼 Implement). grade run은 실행 경계·Outcome·시간·FirstRun·LastRun에 들지 않는다. `retro attempts` 표·JSON과 §10.7의 귀속 문장을 이에 맞춘다.

### 2.5 비교 보고서

JSON(`consoleCompareReport`)과 화면은 다음 넷과 쌍 결과이며 `rule`과 고정 안내 문장은 지운다. 표 정의는 `console/table.js`의 `tables`가 소유한다.

- arm 구성 `compare-arms`: arm / 구현 / 리뷰어 / 뺀 도구 / 계약(sha 앞 8자). 심판 모델은 보고서 머리에 둔다.
- 결과 `compare-summary`: arm / 시도 / passed / 심판 pass / 심판 blocking 합 / r1 PASS / round 평균 / 질문 합 / 실패(outcome별 개수) / findings 합 / 원인 미해결(미해결/판정). 모수는 지금처럼 장부의 끝난 실행 행이다. 심판이 없는 실행(blocked, 심판 실패·대기)은 심판 pass 모수에 들고 통과로 세지 않는다.
- 비용·시간 `compare-cost`: arm / 구현·리뷰·기타 각각 uncached·output / 캐시 적중(`(input − uncached) / input`, §18.8 사용량 표와 같은 식, 입력 0이면 –) / 구현·리뷰·gate 시간 평균 / wall 평균 / lane 합 / 변경 줄 중앙값(`grade_lines`가 있는 행만) / 심판 토큰(uncached·output, 측정 비용으로 따로).
- 쌍 비교 `compare-paired`: 사전순 첫 arm이 기준이다. 다른 arm마다 두 arm의 현재 attempt 마지막 실행이 모두 끝난 쌍만 센다. 열은 arm / 쌍 수 / 심판 우세·같음·열세(pass > changes_requested > 심판 없음) / round 중앙 차 / wall 중앙 차 / 토큰 중앙 차(uncached 입력+출력, 구현·리뷰·기타 합, 심판 제외) / 토큰 합 비율(arm 합 ÷ 기준 합, 기준이 0이면 null). 차는 arm − 기준이다.
- 쌍 결과 `compare-pairs` 셀은 자기 결과·심판 verdict(blocking 수)·round·토큰(쌍 비교와 같은 정의)·wall을 보인다.

목록의 결과 열은 arm마다 `passed/n · 심판 pass`를 보인다. 표 틀·정렬·폭 저장은 §18.4·§18.8의 지금 규칙을 따른다.

### 2.6 만들기 대화상자

- 머리에 심판 모델 선택(필수, 지금 arm 모델 선택과 같은 부품).
- arm마다 지금 구현 모델·강도·fast에 더해 리뷰어 모델 선택(비우면 실행 설정 리뷰어), 뺄 도구 체크(목록은 서버 검증과 같은 목록을 서버 응답으로 받는다), 계약 폴더 입력(선택).
- 등록은 지금처럼 CLI와 같은 함수(`addComparePlan`)를 쓰고 서버 검증 오류를 대화상자에 보인다. 리뷰어·심판 항목도 구현 항목과 같은 모델 검사(`checkDesignModel`)를 지난다.

## 3. 하지 않는 것

- 같은 diff를 두 리뷰어에게 다시 리뷰시키는 장치. 사용자는 리뷰어를 파이프라인 전체로 비교하기로 했다.
- 심판 판정으로 arm 결과를 바꾸거나 심판에 원래 착륙한 구현을 참조로 주는 것.
- 통계 검정·유의성 표시와 판정 문장. 보고서는 쌍 수와 우세·열세, 중앙 차만 보인다.
- packet 항목 끄기, 압축·cache TTL 같은 실행 설정의 arm별 덮어쓰기.
- 계약 원본이 등록 뒤 바뀌었는지 감지하는 장치와 계약 복사본 정리. arm은 내용 해시의 복사본을 쓴다.
- 비교 시작·종료·닫기 동작 변경, 비용 금액 추정.
- 실제 비교의 등록·시작(사용자 몫).

## 4. Task

순서는 arm-apply → arm-plan → grade-run → compare-report이고 마지막에 goal-review가 붙는다. 각 Task가 끝난 상태에서 엔진과 콘솔 만들기·보고서가 동작한다: arm-apply는 메타의 새 필드를 읽어 적용만 하고(아직 쓰는 쪽이 없어 동작은 그대로), arm-plan이 plan 형식·대화상자·메타 쓰기·`readCompare`의 필수 검사·비교 결과 보존 ref를 함께 바꾸며, grade-run은 심판을 돌려 장부에 기록하고, compare-report가 보고서를 바꾼다. 콘솔 문구는 `core/lang`의 네 번역 표에 함께 더한다(TESTS LanguageTables). 열린 Task(ready·running·pending)와 겹치는 touches(등록 직전 DB에서 계산): `arm-apply` — `core/agent/loop.go`: project-wiki/goal-review, project-wiki/librarian-role, screen-terms/terms-display, task-mcp/task-mcp-run; `core/agent/types.go`: gh-default/gh-guide, gh-default/goal-review, project-wiki/goal-review, project-wiki/librarian-role, task-mcp/task-mcp-run; `core/engine/stages.go`: project-wiki/goal-review, project-wiki/librarian-role, task-mcp/task-mcp-run; `core/engine/types.go`: first-run-setup/goal-review, first-run-setup/roles-empty, judge-choice/goal-review, project-wiki/goal-review, project-wiki/librarian-role, project-wiki/wiki-run; `docs/core/TESTS.md`: assistant-name/name-display, chat-register-start/register-start, first-run-setup/goal-review, first-run-setup/roles-empty, gh-default/gh-guide, gh-default/goal-review, handover-autosend/auto-tell, judge-choice/goal-review, judge-choice/judge-card, new-chat-topic/goal-review, new-chat-topic/new-chat-answer, new-chat-topic/new-chat-tool, own-window/goal-review, own-window/window-host, own-window/window-titlebar, review-terms/review-display, screen-terms/terms-display, task-mcp/task-mcp-run; `docs/core/design/04-execution.md`: chat-register-start/register-start, project-wiki/goal-review, project-wiki/wiki-publish, project-wiki/wiki-run, review-terms/review-display; `docs/core/design/05-storage.md`: card-close-tidy/choice-close, card-close-tidy/goal-review, project-wiki/goal-review, project-wiki/wiki-run; `docs/core/design/07-agent.md`: gh-default/gh-guide, gh-default/goal-review, new-chat-topic/goal-review, new-chat-topic/new-chat-tool, project-wiki/goal-review, project-wiki/librarian-role, task-mcp/task-mcp-run; `docs/core/design/12-roles.md`: assistant-name/name-display, handover-autosend/auto-tell, judge-choice/goal-review, new-chat-topic/goal-review, new-chat-topic/new-chat-answer, new-chat-topic/new-chat-tool, project-wiki/goal-review, project-wiki/librarian-role, project-wiki/wiki-publish, project-wiki/wiki-run, screen-terms/terms-display / `arm-plan` — `core/agent/schema.go`: project-wiki/goal-review, project-wiki/librarian-role; `core/engine/types.go`: first-run-setup/goal-review, first-run-setup/roles-empty, judge-choice/goal-review, project-wiki/goal-review, project-wiki/librarian-role, project-wiki/wiki-run; `docs/core/TESTS.md`: assistant-name/name-display, chat-register-start/register-start, first-run-setup/goal-review, first-run-setup/roles-empty, gh-default/gh-guide, gh-default/goal-review, handover-autosend/auto-tell, judge-choice/goal-review, judge-choice/judge-card, new-chat-topic/goal-review, new-chat-topic/new-chat-answer, new-chat-topic/new-chat-tool, own-window/goal-review, own-window/window-host, own-window/window-titlebar, review-terms/review-display, screen-terms/terms-display, task-mcp/task-mcp-run; `docs/core/design/04-execution.md`: chat-register-start/register-start, project-wiki/goal-review, project-wiki/wiki-publish, project-wiki/wiki-run, review-terms/review-display; `docs/core/design/05-storage.md`: card-close-tidy/choice-close, card-close-tidy/goal-review, project-wiki/goal-review, project-wiki/wiki-run; `docs/core/design/09-git.md`: first-run-setup/goal-review, gh-default/gh-guide, gh-default/goal-review, project-wiki/goal-review, project-wiki/wiki-commit, project-wiki/wiki-publish, project-wiki/wiki-run; `docs/core/design/10-cli.md`: first-run-setup/goal-review, own-window/goal-review, own-window/window-host; `docs/core/design/12-roles.md`: assistant-name/name-display, handover-autosend/auto-tell, judge-choice/goal-review, new-chat-topic/goal-review, new-chat-topic/new-chat-answer, new-chat-topic/new-chat-tool, project-wiki/goal-review, project-wiki/librarian-role, project-wiki/wiki-publish, project-wiki/wiki-run, screen-terms/terms-display; `docs/core/design/18-console.md`: assistant-name/name-display, card-close-tidy/choice-close, card-close-tidy/choice-mark, card-close-tidy/goal-review, first-run-setup/goal-review, first-run-setup/roles-empty, gh-default/gh-guide, gh-default/goal-review, judge-choice/goal-review, judge-choice/judge-card, own-window/goal-review, own-window/window-host, own-window/window-titlebar, project-wiki/goal-review, project-wiki/librarian-role, review-terms/review-display, sample-color-pick/goal-review, sample-color-pick/part-menu, sample-color-pick/pick-link, sample-color-pick/sample-parts, screen-terms/terms-display, task-mcp/task-mcp-run / `grade-run` — `cmd/theora/console/views.js.d/12-names.js`: project-wiki/goal-review, project-wiki/librarian-role, review-terms/review-display; `core/engine/check.go`: project-wiki/goal-review, project-wiki/wiki-run; `core/engine/provider.go`: first-run-setup/goal-review, first-run-setup/roles-empty, project-wiki/goal-review, project-wiki/wiki-run; `core/engine/rebuild.go`: project-wiki/goal-review, project-wiki/wiki-run; `core/engine/reset.go`: project-wiki/goal-review, project-wiki/wiki-run; `core/engine/scheduler.go`: project-wiki/goal-review, project-wiki/wiki-publish, project-wiki/wiki-run; `core/engine/stages.go`: project-wiki/goal-review, project-wiki/librarian-role, task-mcp/task-mcp-run; `core/engine/types.go`: first-run-setup/goal-review, first-run-setup/roles-empty, judge-choice/goal-review, project-wiki/goal-review, project-wiki/librarian-role, project-wiki/wiki-run; `core/store/schema.sql`: card-close-tidy/choice-close, card-close-tidy/goal-review; `docs/core/TESTS.md`: assistant-name/name-display, chat-register-start/register-start, first-run-setup/goal-review, first-run-setup/roles-empty, gh-default/gh-guide, gh-default/goal-review, handover-autosend/auto-tell, judge-choice/goal-review, judge-choice/judge-card, new-chat-topic/goal-review, new-chat-topic/new-chat-answer, new-chat-topic/new-chat-tool, own-window/goal-review, own-window/window-host, own-window/window-titlebar, review-terms/review-display, screen-terms/terms-display, task-mcp/task-mcp-run; `docs/core/design/04-execution.md`: chat-register-start/register-start, project-wiki/goal-review, project-wiki/wiki-publish, project-wiki/wiki-run, review-terms/review-display; `docs/core/design/05-storage.md`: card-close-tidy/choice-close, card-close-tidy/goal-review, project-wiki/goal-review, project-wiki/wiki-run; `docs/core/design/10-cli.md`: first-run-setup/goal-review, own-window/goal-review, own-window/window-host; `docs/core/design/12-roles.md`: assistant-name/name-display, handover-autosend/auto-tell, judge-choice/goal-review, new-chat-topic/goal-review, new-chat-topic/new-chat-answer, new-chat-topic/new-chat-tool, project-wiki/goal-review, project-wiki/librarian-role, project-wiki/wiki-publish, project-wiki/wiki-run, screen-terms/terms-display; `docs/core/design/15-engine.md`: first-run-setup/goal-review, first-run-setup/roles-empty, gh-default/gh-guide, gh-default/goal-review, judge-choice/goal-review, project-wiki/goal-review, project-wiki/wiki-publish, project-wiki/wiki-run / `compare-report` — `docs/core/TESTS.md`: assistant-name/name-display, chat-register-start/register-start, first-run-setup/goal-review, first-run-setup/roles-empty, gh-default/gh-guide, gh-default/goal-review, handover-autosend/auto-tell, judge-choice/goal-review, judge-choice/judge-card, new-chat-topic/goal-review, new-chat-topic/new-chat-answer, new-chat-topic/new-chat-tool, own-window/goal-review, own-window/window-host, own-window/window-titlebar, review-terms/review-display, screen-terms/terms-display, task-mcp/task-mcp-run; `docs/core/design/18-console.md`: assistant-name/name-display, card-close-tidy/choice-close, card-close-tidy/choice-mark, card-close-tidy/goal-review, first-run-setup/goal-review, first-run-setup/roles-empty, gh-default/gh-guide, gh-default/goal-review, judge-choice/goal-review, judge-choice/judge-card, own-window/goal-review, own-window/window-host, own-window/window-titlebar, project-wiki/goal-review, project-wiki/librarian-role, review-terms/review-display, sample-color-pick/goal-review, sample-color-pick/part-menu, sample-color-pick/pick-link, sample-color-pick/sample-parts, screen-terms/terms-display, task-mcp/task-mcp-run. 같은 파일을 함께 고치면 §4.8의 충돌 round가 푼다.

1. **`arm-apply` — attempt의 역할 run이 arm 설정을 한 자리에서 받는다.** deps 없음. 예상 production 약 200줄. 읽기: 이 설계 §0~3·§2.1의 메타·§2.2, DESIGN §4의 비교 문단, §5의 `tasks.compare`, §7.2·§7.3, §12.1. 부족한 것: 1-2와 1-1의 메타 부분. 완료 조건: 메타의 `reviewer`·`without`·`contracts`가 §2.2대로 implementer·lane·reviewer·cause run과 인증 일시정지에 적용되고, harness는 바뀌지 않으며, 고정 tool 목록 밖 호출은 거절되고, DESIGN·TESTS가 이를 적는다. 리뷰 전 필수 검사: `go test ./core/engine -run '^TestComparison$' -count=1`. 전체 검사는 gate가 한다. 변경 허용 경로: `core/engine/compare.go`, `core/engine/stages.go`, `core/engine/cause_check.go`, `core/engine/attempt.go`, `core/engine/lanes.go`, `core/engine/types.go`, `core/engine/contract_compare_test.go`, `core/engine/contracts_test.go`, `core/agent/skills.go`, `core/agent/maestro.go`, `core/agent/loop.go`, `core/agent/types.go`, `core/agent/contract_role_tools_test.go`, `core/agent/contracts_test.go`, `docs/core/design/04-execution.md`, `docs/core/design/05-storage.md`, `docs/core/design/07-agent.md`, `docs/core/design/12-roles.md`, `docs/core/TESTS.md`.
2. **`arm-plan` — 비교 plan과 대화상자가 리뷰어·도구·계약·심판을 받는다.** deps: arm-apply. 예상 production 약 290줄. 읽기: 이 설계 §0~3·§2.1·§2.6, DESIGN §4의 비교 문단·§4.3-6, §5의 `tasks.compare`, §9.4(엔진 소유 ref), §10.7, §12.1, §18.8의 비교 만들기. 부족한 것: 1-1·1-6·1-7. 완료 조건: §2.1 plan 형식·검증·계약 복사본·arm Task 복제(필드 분류 테스트 포함)·메타 쓰기와 `readCompare`의 필수 검사, 비교 결과 보존 ref, §2.6 대화상자가 동작하고 DESIGN·TESTS가 이를 적는다. grader는 메타에 저장만 한다. 리뷰 전 필수 검사: `go test ./cmd/theora -run '^TestComparisonViews$' -count=1`, `go test ./core/engine -run '^TestComparison$' -count=1`. 전체 검사는 gate가 한다. 변경 허용 경로: `cmd/theora/compare.go`, `cmd/theora/compare_contract_test.go`, `cmd/theora/console_compare.go`, `cmd/theora/console_compare_contract_test.go`, `cmd/theora/contracts_test.go`, `cmd/theora/console/console.js.d/60-compare.js`, `cmd/theora/console/views.js.d/36-compare.js`, `core/engine/compare.go`, `core/engine/attempt.go`, `core/engine/types.go`, `core/engine/contract_compare_test.go`, `core/gitops/compare_ref.go`, `core/gitops/safety_contract_test.go`, `core/agent/schema.go`, `core/lang/`, `docs/core/design/04-execution.md`, `docs/core/design/05-storage.md`, `docs/core/design/09-git.md`, `docs/core/design/10-cli.md`, `docs/core/design/12-roles.md`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`.
3. **`grade-run` — done이 된 arm 결과를 고정 심판이 슬롯 밖에서 판정한다.** deps: arm-plan. 예상 production 약 300줄. 읽기: 이 설계 §0~3·§2.3·§2.4, DESIGN §4의 착륙 확인·비교 문단과 §4.7(reset의 슬롯 밖 run), §5의 stage CHECK 재구성·`runs.parent_run`·장부, §10.7, §15.2·§15.4. 부족한 것: 1-3·1-4. 완료 조건: §2.3 심판 run(대기·실행·저장·stage 분류·이름)과 §2.4 장부 필드·귀속이 동작하고 DESIGN·TESTS가 이를 적는다. 리뷰 전 필수 검사: `go test ./core/engine -run '^TestComparison$' -count=1`, `go test ./core/store -run '^TestRetroMetrics$' -count=1`. 전체 검사는 gate가 한다. 변경 허용 경로: `core/engine/grade.go`, `core/engine/scheduler.go`, `core/engine/types.go`, `core/engine/check.go`, `core/engine/rebuild.go`, `core/engine/stages.go`, `core/engine/provider.go`, `core/engine/reset.go`, `core/engine/contract_compare_test.go`, `core/engine/contracts_test.go`, `core/store/grade.go`, `core/store/schema.sql`, `core/store/runs.go`, `core/store/runs_rebuild.go`, `core/store/console.go`, `core/store/retro_runs.go`, `core/store/attempt_ledger.go`, `core/store/contract_retro_metrics_test.go`, `cmd/theora/retro.go`, `cmd/theora/retro_contract_test.go`, `cmd/theora/issue_notice.go`, `cmd/theora/console/views.js.d/12-names.js`, `core/lang/`, `docs/core/design/04-execution.md`, `docs/core/design/05-storage.md`, `docs/core/design/10-cli.md`, `docs/core/design/12-roles.md`, `docs/core/design/15-engine.md`, `docs/core/TESTS.md`.
4. **`compare-report` — 비교 보고서가 결과·비용·쌍 비교를 보인다.** deps: grade-run. 예상 production 약 280줄. 읽기: 이 설계 §0~3·§2.5, DESIGN §18.4(표 틀)·§18.8의 사용량 표와 비교. 부족한 것: 1-5. 완료 조건: §2.5의 JSON·네 표·쌍 셀·목록 결과 열이 동작하고 `rule`·고정 안내가 없으며 DESIGN·TESTS가 이를 적는다. 리뷰 전 필수 검사: `go test ./cmd/theora -run '^TestComparisonViews$' -count=1`. 전체 검사는 gate가 한다. 변경 허용 경로: `cmd/theora/compare_projection.go`, `cmd/theora/compare_projection_contract_test.go`, `cmd/theora/console_compare_report.go`, `cmd/theora/console_compare_list.go`, `cmd/theora/console_compare_contract_test.go`, `cmd/theora/contracts_test.go`, `cmd/theora/console/views.js.d/36-compare.js`, `cmd/theora/console/console.js.d/60-compare.js`, `cmd/theora/console/table.js`, `core/lang/`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`.

설계자 확인: 위 리뷰 전 필수 검사를 적힌 argv 그대로 2026-10-26 main `b4c73a14`에서 실행해 모두 exit 0이었다(`ok …/cmd/theora 1.992s`, `ok …/core/engine 2.169s`, `ok …/core/store 6.684s`).
