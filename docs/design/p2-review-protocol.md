# 리뷰 증거·판정·범위를 기계가 읽게 한다 (p2-review-protocol)

이 파일이 이 Goal의 설계 정본이다.

## 0. 관측 (2026-10-10)

- **gate 증거가 head에 묶이지 않는다.** 이날 설계 PR 리뷰 여덟 번(#563 4회, #566 3회, #569 1회)의 판정이 모두 "로그 자체에는 head SHA가 없다"고 적었다. REVIEW-PROTOCOL §2는 "verdict에 출처와 head를 적는다"를 요구하지만 `theora gate`(`cmd/theora/gate.go` `gateCommand`)의 출력에는 revision이 없다.
- **이전 지적의 해결 여부가 구조로 남지 않는다.** §5는 "이전 finding의 해결 여부를 원래 번호로 먼저 판정"하라고 하고 reviewer packet도 "같은 번호로 다시 올려라"라고 쓴다(`core/agent/packet.go` `writeReviewContext`). 그러나 `submit_review`의 finding(`agent.Finding`: severity·file·line·summary·reason)에는 번호도 해결 여부도 없다. 그래서 "닫혔다"는 summary 문장으로만 알 수 있고, p2-goal-branch 7-1의 교훈 쌍은 닫힘 대신 "Task 병합 시점"으로 우회했다.
- **범위 검사가 사람 손이다.** 허용 경로는 spec의 산문이고 touches는 별도 목록이다. 이날 설계 리뷰 지적 17건 중 4건이 "허용 경로와 touches가 맞지 않는다"였고, Task 리뷰의 §3 범위 검사도 reviewer가 산문을 읽어 판정한다.
- **설계 리뷰가 여러 round를 돈다.** #563은 blocking 8 → 5 → 2 → 0. 큰 지적은 모두 같은 종류였다: 엔진 밖 행위자와의 경합(main 병합), 자기 자신을 바꾸는 엔진(반쯤 지어진 엔진, 재빌드 활성화), 지금 상태에서의 전환(과거 Goal, 옛 설정), 진행 중인 다른 Goal과의 상호작용. §4의 "설계 PR" 항목은 세 줄이고 이 넷을 묻지 않는다.
- **REVIEW-PROTOCOL이 흐름과 어긋난다.** release 리뷰·`gh pr merge`·"Goal 파일 `docs/core/goals/<goal>.json`"·"DESIGN 전체는 1,700줄"은 p2-goal-branch(G-82)·p2-design-split 뒤에는 맞지 않는다.

## 1. gate 출력의 head (`theora gate`)

`gateCommand`는 명령을 돌리기 전에 첫 줄로 `revision: <HEAD 40자> <clean|dirty>`를 쓴다. HEAD는 `git rev-parse HEAD`, 판정은 `git status --porcelain --untracked-files=all --ignore-submodules=none`이다 (사용자 설정 `status.showUntrackedFiles=no`가 미추적 소스를 숨기지 못하게 명시한다). 두 명령이 모두 exit 0이고 status 출력이 비었을 때만 clean이다. git이 없거나 저장소가 아니면 `revision: none`, 명령이 실패하면 `revision: unknown`이다 (빈 출력을 clean으로 보지 않는다). 그리고 마지막 줄로 같은 형식의 줄을 한 번 더 쓴다 (실행 중 worktree가 바뀌었으면 두 줄이 다르다). 엔진의 gate run은 이미 candidate commit을 run에 적으므로 바꾸지 않는다. REVIEW-PROTOCOL §2: 사람 쪽 gate 증거는 첫 줄과 끝줄의 revision이 리뷰하는 head와 같고 둘 다 clean일 때만 증거다 (`none`·`unknown`·`dirty`는 증거가 아니다).

## 2. 판정의 구조화 (`submit_review`)

1. **`prior`.** packet에 `# Prior findings`가 있으면 `submit_review`는 `prior` 배열을 반드시 낸다: 이전 finding 번호마다 정확히 한 항목 `{"finding": n, "resolved": true|false, "reason": "..."}`. 번호는 **직전 리뷰의 findings 목록 번호**다 (리뷰마다 1부터 다시 매긴다). 검사할 번호 집합은 엔진이 packet을 만들 때 넘긴 이전 findings의 개수(1..N)이며, 같은 절 아래의 dispositions 목록 번호를 텍스트에서 다시 세지 않는다 (`roundFindings`처럼 본문을 파싱하지 않고 `Spec`에 개수를 넘긴다). `validateReview`가 개수·번호·reason을 검사한다. `# Prior findings`가 없으면 `prior`는 빈 배열이다. **판정할 수 없으면**(근거가 diff·gate에 없다) `resolved:false`와 그 사유를 적는다 — 해결을 확인하지 못한 지적은 닫지 않는다.
2. **`reraises`.** 새 finding이 해결되지 않은 이전 finding을 다시 올리는 것이면 `reraises: n`(직전 리뷰의 그 번호)을 단다. `prior`에서 `resolved:false`인 번호는 정확히 한 새 finding의 `reraises`여야 한다 (해결 안 됐다고 하면서 다시 올리지 않거나, 해결됐다는 번호를 다시 올리는 것은 거부).
3. **저장.** review run result에 `prior`와 각 finding의 `reraises`가 그대로 남는다. 착륙의 Goal 리뷰(p2-goal-branch 4-3의 2)는 `core/release`가 packet(`text.go`)을 따로 만들고 result에 `Verdict`·`Findings`만 복사하므로(`run.go`), 같은 Task에서 그 packet의 `# Prior findings` 문구, land run result의 `prior`·`reraises` 복사, 그리고 **개수 전달**을 함께 바꾼다: 착륙 리뷰는 `core/release`의 `Run`이 이전 findings 개수를 들고 `Host.Review`를 부르고, engine의 adapter(`core/engine/release.go`)가 그 개수를 `agent.Spec`에 넣는다 (지금 adapter는 findings 없는 attempt로 Spec을 만든 뒤 packet 문자열만 바꾸므로, 그대로 두면 개수가 0이다). 엔진·콘솔·교훈은 이 값으로 "닫힘"을 안다. p2-goal-branch의 교훈 쌍(7-1)은 이 Goal 뒤에도 "Task 병합 때 fixed 쌍" 규칙을 유지한다 (닫힘 기반으로 바꾸는 것은 p2-retro 이후 측정해서 정한다).
4. **packet 문구.** `writeReviewContext`의 마지막 줄을 "각 이전 finding의 해결 여부를 `prior`에 적는다. 해결되지 않았으면 새 finding에 `reraises`로 다시 올린다. 새 finding은 blocking만 올린다"로 바꾼다. reviewer 역할 계약(`roles/reviewer/agent.md`)도 같은 문장으로 맞춘다.

## 3. 허용 경로의 구조화 (`allowed`)

1. **형식.** Goal JSON의 Task에 선택 필드 `allowed`(경로 접두 목록, touches와 같은 검증, 최대 100개)를 더한다. `tasks`에 컬럼 `allowed TEXT NOT NULL DEFAULT '[]'`(`ALTER TABLE ADD COLUMN`). 빈 목록은 "산문 spec으로만 판정"(지금과 같다)이다. **`goal update`**는 `allowed`를 바꿀 수 있다 (spec처럼 판정 기준이지 스케줄 선언이 아니다): 키가 없으면 저장값 유지, 빈 배열이면 지움, 값이 있으면 2항의 검사를 저장된 touches로 다시 한다. `done` Task의 변경은 지금처럼 거부한다. Maestro packet이 등록된 Goal을 JSON으로 다시 만들 때(`maestro_packet.go`) `allowed`도 넣는다.
2. **등록 검사.** `allowed`가 비어 있지 않으면 `touches`의 모든 항목이 `allowed`의 어떤 접두 안에 있어야 한다 (`graph.TouchesOverlap`과 같은 정규화). 아니면 `ParseGoalSpec`이 `touches_outside_allowed`(path `$.tasks[i].touches[j]`)로 거부한다.
3. **리뷰 packet.** `allowed`가 비어 있지 않으면 엔진은 base..candidate 변경 파일 중 `allowed` 밖의 것을 `# Changes outside allowed paths`로 packet에 넣고 "이 목록의 파일은 §3에 따라 blocking이다(spec이 명시적으로 허용했거나 DESIGN §3.5의 딸린 변경으로 submit `adjacent`에 적힌 경우만 예외)"를 붙인다. 파일마다 기계적으로 표시를 단다: `_test.go`면 `test`, `allowed`의 production 파일과 같은 디렉터리면 `same-dir`, 그 밖은 `other` (`other`는 §3.5가 덮지 않는다). 지금의 `# Changes outside declared touches`는 그대로 둔다 (스케줄 선언과의 차이는 정보일 뿐이다).
4. **엔진이 더하는 Task.** p2-goal-branch의 fix·sync Task와 교훈 쪽은 `allowed`를 두지 않는다 (산문 판정).
6. **딸린 변경 기록 (`adjacent`, DESIGN §3.5).** `submit`에 선택 배열 `adjacent`(`{"file", "rule": "1"|"2a"|"2b", "reason"}`, 최대 50개)를 더한다. `validateSubmit`은 형식만 본다 (file·reason 비지 않음, rule 값, file 중복 없음). `allowed`가 비어 있지 않으면 엔진은 review packet을 만들 때 3항의 목록 각 파일에 대조 결과를 단다: 항목이 없으면 `근거 없음`, `other`면 `§3.5 밖`, `same-dir`인데 rule이 `2a`·`2b`가 아니면 `§3.5 밖`, `test`인데 rule이 `1`·`2a`가 아니거나 `2a`인데 같은 디렉터리에 rule `2a`인 production 항목이 없으면 `§3.5 밖`(2a의 회귀 테스트는 고친 production 파일과 같은 디렉터리에 둔다), 그 밖은 `rule <n>: <reason>`. 대조는 기계 규칙이고, reviewer는 내용(1이 준비 부분만인지, 2a의 회귀 테스트가 수정 없이 실패하는지, 2b가 선언뿐인지)만 판정한다. `allowed`가 비어 있으면(산문 판정, 1항·4항) 기계 대조를 하지 않는다: packet에 `adjacent` 항목을 `# Adjacent changes`로 그대로 싣고 reviewer가 spec 산문과 §3.5로 판정한다 (touches를 허용 경로 대신 쓰지 않는다). 이 필드가 생기면 같은 Task가 기록 위치를 한 번에 바꾼다: DESIGN §3.5-4, implementer·reviewer 계약, REVIEW-PROTOCOL §3의 §3.5 문장, 3항의 packet 문구를 "submit `adjacent`에 적는다"로 (summary 기록은 엔진이 이 필드를 갖기 전의 임시 규칙이다).
5. **Goal 작성.** OPERATOR-BRIEF §2에 "허용 경로는 `allowed`에 목록으로 적는다. 설계 파일의 Task 단락이 같은 목록을 적는다"를 더한다.

## 4. REVIEW-PROTOCOL 개정

이 Goal의 마지막 Task가 `docs/core/REVIEW-PROTOCOL.md`와 `roles/reviewer/agent.md`를 다음에 맞게 고친다 (p2-goal-branch·p2-design-split이 병합된 뒤의 흐름 기준):

1. **§0 리뷰 종류.** Task 리뷰(base = Goal 브랜치 `goal/<goal>`, 입력 = Goal 카드와 Task spec·`allowed`), sync Task 리뷰(충돌 파일별 두 부모 diff, p2-goal-branch 4-5), Goal 리뷰(착륙 때 `merge-base(main, head)..head`, 이전 착륙의 `prior`), 설계 리뷰(Goal별 설계 파일과 Goal 카드). release 리뷰 행은 지운다.
2. **§1.** "DESIGN 전체는 1,700줄" 문장을 "DESIGN.md는 목차다. 필요한 절의 파일만 읽는다"로. Goal 카드의 출처를 `docs/core/goals/` 대신 packet(엔진)·`.theora/goals/` 또는 store(사람 쪽)로.
3. **§2.** 1절의 revision 줄 규칙.
4. **§3.** `allowed`가 있으면 `# Changes outside allowed paths`가 범위 판정이고, 없으면 지금처럼 산문. DESIGN §3.5 딸린 변경의 예외 문장(2026-10-11에 들어감)은 `task-allowed`가 바꾼 형태(`adjacent` 기록)로 유지한다.
5. **§4 설계 리뷰 체크리스트.** 다음 넷을 반드시 묻는다: (a) 엔진 밖 행위자(사람의 push, GitHub, 다른 세션)와의 경합에서 보장이 서버·저장소 수준에서 성립하는가, (b) 엔진이 자기 자신을 바꾸는 경우 중간 상태의 엔진이 실행되지 않는가(재빌드 시점, 활성화 확인), (c) 지금 운영 상태(진행 중 run, 과거 Goal, 옛 설정·파일)에서 새 규칙으로 넘어가는 절차가 있는가, (d) 진행 중이거나 등록된 다른 Goal의 spec·허용 경로·touches와 충돌하지 않는가.
6. **§5.** `prior`·`reraises`를 verdict 형식에 넣는다 (사람 쪽 판정도 "이전 finding 해결 여부" 표를 번호로 쓴다).
7. **§6.** 병합은 착륙(ff push, p2-goal-branch 4-3)이며 사람 쪽 설계 리뷰의 PASS 뒤 등록은 설계 담당자가 한다.

## 5. Task (Goal `p2-review-protocol`)

테스트는 운영 `.theora/`와 네트워크를 쓰지 않는다. §3.1 상한에 막히면 측정값으로 올린다 (p2-design-split 뒤에는 `theora.budget.json`, 그 전에는 `core/policy`의 상수와 DESIGN §3.1).

1. **`gate-revision`** (약 30줄) — 1절. 완료 조건 테스트: `TestGateCommandPrintsRevision`(첫 줄·끝줄 형식, 미추적 파일과 `status.showUntrackedFiles=no` 설정에서도 dirty, git 밖이면 `none`, status 실패면 `unknown`). 변경 허용 경로: `cmd/theora/gate.go`·`gate_test.go`. touches: `cmd/theora/gate.go`, `cmd/theora/gate_test.go`.
2. **`review-prior`** (약 160줄) — 2절. `agent.Review`에 `Prior`, `agent.Finding`에 `Reraises`(JSON `reraises`, 0이면 생략), `submit_review` schema, `validateReview`의 검사, packet 문구, review run result 저장, 역할 계약 문장. 완료 조건 테스트: `TestValidateReviewRequiresPrior`(prior finding이 있으면 번호마다 정확히 한 항목), `TestValidateReviewReraisesUnresolved`(unresolved는 정확히 한 reraises, resolved는 reraises 금지), `TestE2EReviewPriorStoredInRun`, `TestE2ELandReviewPriorStored`(engine adapter를 거친 착륙 재리뷰에서 Spec의 이전 findings 개수가 맞고, prior 없는 제출은 거부되며, land result에 prior·reraises가 남는다). 변경 허용 경로: `core/agent/types.go`·`schema.go`·`finish.go`·`packet.go`·`loop.go`(이전 findings 개수 전달)와 테스트, `core/engine/stages.go`와 테스트, 기존 engine 테스트의 리뷰 응답(`core/engine/fixture_test.go`의 `passReview` 등, `rounds_test.go`·`restart_review_test.go`처럼 이전 findings 뒤의 리뷰를 쓰는 테스트 — 응답에 `prior`를 더하는 것만), `core/release/run.go`·`text.go`·`host.go`(착륙 리뷰 packet·result·개수)와 테스트, `core/engine/release.go`(adapter가 개수를 Spec에 넣음)와 테스트, `roles/reviewer/agent.md`(prior 문장만). touches: `core/agent/`, `core/engine/stages.go`, `core/engine/release.go`, `core/engine/fixture_test.go`, `core/engine/rounds_test.go`, `core/engine/restart_review_test.go`, `core/engine/review_prior_test.go`, `core/release/run`, `core/release/text`, `core/release/host.go`, `roles/reviewer/agent.md`.
3. **`task-allowed`** (약 200줄) — 3절. `allowed` 형식·검증·저장, `touches_outside_allowed`, reviewer packet의 `# Changes outside allowed paths`, `adjacent`(3-6). 완료 조건 테스트: `TestGoalSpecAllowedCoversTouches`, `TestStoreTaskAllowedRoundTrip`, `TestTaskAllowedColumnAddedOnOldDB`, `TestE2EReviewPacketListsOutsideAllowed`(파일마다 `test`·`same-dir`·`other` 표시), `TestGoalUpdateAllowed`(키 없음 유지·빈 배열 지움·touches 밖이면 거부), `TestMaestroPacketIncludesAllowed`, `TestValidateSubmitAdjacent`(rule 값·빈 reason·중복 file 거부), `TestE2EReviewPacketMatchesAdjacent`(근거 없음·`§3.5 밖`·맞는 항목의 세 표시, 2a production과 같은 디렉터리의 2a 테스트는 맞음, 빈 `allowed`면 대조 없이 항목만). 변경 허용 경로: `core/graph/spec.go`·`model.go`와 테스트, `core/agent/types.go`·`schema.go`·`finish.go`(`adjacent`)와 테스트, `roles/implementer/agent.md`·`roles/reviewer/agent.md`(§3.5 기록 위치 문장만), `docs/core/REVIEW-PROTOCOL.md`(§3의 §3.5 문장만), DESIGN §3.5-4 문장, `core/store/schema.sql`·`store.go`·`tasks.go`·`goal_update.go`와 테스트, `core/engine/stages.go`·`maestro_packet.go`와 테스트, `core/agent/packet.go`, DESIGN의 §5 schema 블록과 §10 Goal JSON·`goal update` 문장 (p2-design-split 뒤이므로 `docs/core/design/`의 §5·§10 파일). touches: `core/graph/spec`, `core/graph/model.go`, `core/store/schema.sql`, `core/store/store.go`, `core/store/tasks`, `core/store/goal_update`, `core/engine/stages.go`, `core/engine/maestro_packet`, `core/engine/task_allowed_test.go`, `core/agent/packet.go`, `core/agent/types.go`, `core/agent/schema.go`, `core/agent/finish.go`, `roles/implementer/agent.md` (문서는 `limits.shared_paths`의 `docs/`라 넣지 않는다).
4. **`protocol-doc`** (deps `gate-revision`, `review-prior`, `task-allowed`, `p2-goal-branch/land-console`, `p2-design-split/design-split`. 문서만) — 4절 전체와 OPERATOR-BRIEF §2의 `allowed` 문장. 완료 조건: 4절 1~7이 REVIEW-PROTOCOL에 있고 `roles/reviewer/agent.md`가 그것과 모순되지 않는다. 변경 허용 경로: `docs/core/REVIEW-PROTOCOL.md`, `docs/core/OPERATOR-BRIEF.md`, `roles/reviewer/agent.md`. touches: `roles/reviewer/agent.md` (문서는 shared 경로).

1~3은 서로 의존하지 않는다 (2와 3은 `core/agent/packet.go`·`core/engine/stages.go`가 겹쳐 차례로 돈다).

**등록과 순서.** 이 Goal은 p2-goal-branch 전환 뒤, `p2-design-split`을 등록한 다음에 등록한다 (§17.47: 가리키는 Goal·Task가 먼저 등록돼 있어야 한다). 전환 뒤의 규칙(p2-goal-branch 5-2)으로 교차 의존이 있는 이 Goal은 **선행 Goal들이 모두 착륙할 때까지 Task 1~3도 시작하지 않는다** — 그래서 이 Goal 전체가 DESIGN이 나뉜 main에서 갈라진다.
