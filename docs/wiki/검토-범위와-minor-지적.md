---
description: Task·Goal 검토에서 검토 범위 안 파일의 지적은 minor일 수 없다는 규칙, 범위 계산 위치, submit_review 검사, 삭제·이름 변경 점검의 현재 구조와 이유
---

# 검토 범위와 minor 지적

reviewer의 `submit_review`는 지적(finding)마다 `severity`를 `blocking` 또는 `minor`로 받는다. 이 페이지는 두 값을 어떻게 가르는지, 그 규칙을 누가 어디서 검사하는지 설명한다. 단계 흐름은 [[Attempt-단계와-병합]], 종료 tool의 위치는 [[에이전트-루프]]와 [[역할-계약]]에 있다.

## 규칙과 이유

- **검토 범위 안 파일의 지적은 minor일 수 없다.** Task 검토와 Goal 검토에서 범위 안의 결함은 작아도 blocking이고 같은 Task의 수정 round에서 고친다. 구현자가 근거를 들어 거절한 것을 검토자가 받아들이면 통과할 수 있다(`roles/reviewer/agent.md`의 "What deserves a finding").
- **minor는 범위 밖 파일에 대한 후속 지적에만 쓴다.** 바꿀 것이 없는 관찰은 지적이 아니라 요약(`summary`)에 적는다.
- **설계 검토는 그대로다.** 설계 검토에는 범위가 없으므로 minor는 통과를 막지 않는 지적이다.

이유: 예전에는 통과한 검토의 minor를 고칠 Task가 생기지 않아, 그 Task의 allowed 경로 안에서 지적된 결함이 main에 남았다. 엔진은 `changes_requested`일 때만 수정 round를 열기 때문이다. 작은 결함을 어느 쪽에 둘지 검토자 판단에 맡기지 않고 파일 위치라는 데이터로 정하게 했다. 대가로 minor가 있던 Task마다 구현·검토 round가 늘 수 있다(`docs/core/DESIGN.md` §4.2 review 단계). 이 설계는 이미 main에 남은 minor를 되찾아 고치는 일, 이미 PASS한 후보의 재판정, 지적 다툼을 위한 새 장치를 하지 않는다. 다툼은 거절 disposition과 되풀이 판정(같은 blocking 지적이 두 번 연속 해결되지 않으면 attempt를 끝냄, [[맴돌기-판정]])이 맡는다.

## 검토 범위는 어떻게 정해지나

범위는 그 검토의 allowed 경로와 그 검토가 보는 diff에서 실제로 바뀐 파일의 합이다. 승인받아 allowed 밖에서 바꾼 파일도 든다. 범위에 든다는 것이 그 파일을 고칠 권한을 주지는 않는다. allowed 밖 수정은 여전히 경로 확장 승인이 필요하다.

| 검토 | allowed | 바뀐 파일 |
| --- | --- | --- |
| Task 검토 | `a.task.Allowed` | `reviewPacket`이 읽은 `ChangedFiles` → `attemptState.reviewFiles` |
| Goal 검토 | `goal-review` Task의 allowed | `runGoalReview`가 Task 병합 범위(`goalReviewMerge.Files`)를 모은 `reviewFiles`, 곧 게시된 Goal review 색인 파일의 `# Changed files` 재료 |
| 비교 채점 | 그 arm Task의 allowed | `gradePacket`이 `reviewPacket`을 불러 채운 `reviewFiles` |
| 설계 검토 | 없음 | 없음 — 범위 함수를 싣지 않아 검사가 모두 꺼진다 |

비교 채점은 `agentSpecWith`의 reviewer 경로를 그대로 쓰므로 `core/engine/grade.go`에 따로 범위 코드가 없다. allowed가 빈 Task는 바뀐 파일만이 범위다. `goal-review`의 allowed는 Goal Task들의 allowed에서 만들어지며 비어 있을 수 있고, 그때도 색인 파일의 `# Changed files`가 범위를 준다.

Goal 검토 packet은 `goal-review` Task의 allowed가 있으면 `goalReviewPacket`(`core/engine/goal_review.go`)이 Task packet과 같은 `Allowed paths:` 줄로 싣는다. 비면 줄을 싣지 않는다. 그래서 검토자는 제출 전에 범위를 알 수 있다.

## 코드 구조

- `core/agent/types.go`의 `Spec.ReviewScope func(file string) (bool, error)`가 범위 판정 함수다. 구현자용 `AllowedPath`와 뜻이 달라 따로 둔다.
- `core/engine/stages.go`의 `agentSpecWith`가 reviewer 역할이고 `design_review` 단계가 아닐 때만 `reviewScope(a.task.Allowed, a.reviewFiles)`를 싣는다. 이 함수는 `graph.RelativePrefix`로 저장소 상대 경로인지 확인하고 `graph.CoversPath`로 범위를 비교한다.
- 경로 규칙은 `core/graph/spec.go`에 있다. `RelativePrefix`는 allowed를 등록할 때 쓰는 규칙을 export한 것이고, `CoversPath`는 역슬래시·대소문자·`./`를 정규화해 비교한다. `core/agent`는 `core/graph`를 import할 수 없으므로(import 방향은 [[패키지-지도]]) 두 판정을 엔진이 만든 함수 안에서 한다.
- `core/agent/finish.go`의 `finishReview`가 `validateReview` 뒤에 `Spec.ReviewScope`가 있으면 `validateReviewScope`를 돌린다. 거부는 `submit_review rejected: ...` 오류 문자열이며 run은 이어진다. 거부 문구는 두 길을 알려 준다: 고쳐야 하면 blocking으로 올리고, 바꿀 것이 없으면 지적에서 빼고 요약에 적는다.
- `file`이 비었거나 절대 경로·드라이브 문자·`..` 탈출이면 거부한다. 아직 없는 파일의 예상 경로는 받아들인다. diff 전체에 대한 지적은 책임 있는 파일 하나에 적는다.
- `Spec.ReviewScope`가 `nil`이면(설계 검토 등) 이 검사가 없다.
- `core/agent/schema.go`의 `submit_review` 도구 설명에 "범위 안 지적은 blocking, file은 저장소 상대 경로"가 한 구절로 들어 있다.

## 삭제·이름 변경 점검

`roles/reviewer/agent.md`의 점검 목록에는 삭제 항목이 있다. diff가 함수·타입·표·열·설정 키·개념을 지우거나 이름을 바꾸면 검토자는 그 이름을 저장소 전체(코드, 테스트, 스크립트, 문서, 역할 계약과 skill; 자동 작성되는 `docs/wiki/`는 제외)에서 찾는다. 그 삭제로 새로 깨진 소비자와 마지막 호출자를 잃은 선언은 파일 위치와 무관하게 이 diff의 결함이라 blocking이다. 전부터 다른 곳에 있던 같은 원인도 검토 범위 안이면 지금 같은 지적에 모두 적어 blocking이고, 범위 밖의 기존 같은 원인만 minor 후속이다 → [[결함-원인-찾기]]. 경로 밖 파일을 고칠 때는 Scope 절의 기존 규칙(승인)을 따른다. 이 항목은 계약 문장이고 엔진이 검사하지는 않는다. 근거는 Goal 검토가 Task 검토의 놓침으로 기록한 호출 없는 선언과 지운 표를 구독하던 화면 코드 사례였다.

## 테스트가 보는 것

- `core/agent/contract_submit_contract_test.go`의 `checkReviewScope`(`TestSubmitContract`): 범위 안 minor 거부, 범위 밖 통과, 범위 함수 없음 통과, 잘못된 file 거부, 정규화된 경로 판정.
- `core/engine/review_current_task_test.go`의 `TestReviewCurrentTask`: allowed 안·바뀐 allowed 밖·정규화된 경로의 minor+pass 거부와 수정 round 개시, 바뀌지 않은 allowed 밖 minor 통과, 잘못된 `file` 거부.
- Goal 검토는 `core/engine/contract_goal_review_test.go`(`Allowed paths:` 줄의 유무와 범위 안 minor 거부)가 본다. 비교 채점은 `core/engine/contract_compare_test.go`가 범위 안 minor+pass를 거부당한 채점자의 재제출을 본다. 지적 필드 사본과 교훈 쌍·놓침 기록을 확인하던 `contract_goal_issue_test.go`·`contract_lessons_pairs_test.go`의 fixture는 minor를 범위 밖 파일(`follow-up.txt`)에 대한 후속 지적으로 두어 이 규칙과 부딪치지 않는다.

## 아직 확인하지 못한 것

Goal 설계는 이 엔진 바이너리가 뜬 뒤 Task 검토가 20건 쌓이면 통과한 검토의 범위 안 minor가 0건인지, attempt당 검토 round 수가 얼마나 늘었는지 확인하도록 했다. 그 측정 결과는 이 위키가 읽은 자료에 없다.
