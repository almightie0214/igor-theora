---
description: 등록 Goal의 related_goals 목록의 저장·검증·생략 의미·goal show 내보내기와 설계자·설계 검토자 요청에 같은 관련 Goal 문맥이 들어가는 공용 조립 경계를 설명한다
---

# 관련 Goal 문맥 (related_goals)

`operator-handbook` Goal(`docs/design/operator-handbook.md` §7–§9)의 `goal-context`·`goal-context-review` 두 Task가 만든 결과다. 최근 40개 Goal 목록과 파일이 겹치는 열린 Task만으로는 "함께 책임을 확인해야 할 Goal"이 저장되지 않아, 상위 전체안과 다른 Goal의 책임을 설계 단계에서 놓칠 수 있었다. 그래서 Goal 카드에 같은 프로젝트의 기존 Goal id 목록 `related_goals`를 두고, 설계자와 설계 검토자가 같은 자료를 읽게 했다. 이 목록은 **문맥이지 deps가 아니다.** 실행 순서·선택·우선순위·슬롯·완료 상태에 영향을 주지 않고, 참조 대상의 사양·Task를 바꾸지 않으며, 역방향 쓰기나 재귀 확장도 없다. 새 표·그룹 id·자동 관련성 추정·UI 묶음 관리는 하지 않기로 했다.

## 저장과 형식

| 책임 | 위치 |
| --- | --- |
| 정본 열 `goals.related_goals TEXT NOT NULL DEFAULT '[]'` | `core/store/schema.sql` (열을 보충하는 코드는 없고 판본이 맞지 않으면 열기를 거부한다, [[storage-sqlite]]) |
| 형식 검사 | `core/graph/spec.go`의 `applyRelatedGoals`: 1–40자 소문자 slug, 자기 참조·중복 거부. patch의 `goal` 필드 허용은 `core/graph/goal_patch.go` |
| 대상 존재 검사 | `core/store/goal_related.go`의 `checkGoalRelated`: 같은 프로젝트의 등록된 비예약 Goal만 허용, 아니면 `related_goals_unknown` `SpecError`. 완료·닫힌 Goal도 참조할 수 있다 |
| 열 읽기 | `goalColumns`(`core/store/tasks.go`)·`scanGoal`(`core/store/seq.go`)이 `parseGoalRelated`로 같은 카드 파서를 거친다. 잘못 저장된 값은 빈 문맥이 아니라 오류다 |
| 변경 기록 | `core/store/goal_update.go`의 `update_goal` note가 `related_goals`의 변경 전·후를 남긴다 |

**생략과 `[]`의 구별**이 핵심 계약이다. 새 Goal에서 생략하면 빈 목록, `goal update` patch와 같은 id 초안의 등록에서 생략하면 저장값 유지, 명시 `[]`는 비움이다. 같은 id 초안 등록은 카드를 patch의 `goal`로 그대로 넘기므로(`core/store/design_goal.go`) 생략이 저장값 유지로 이어진다. 대상 검증이 실패하면 Goal·Task·edge·note가 함께 rollback된다. 열은 `schema.sql`의 `goals.related_goals TEXT NOT NULL DEFAULT '[]'` 정의에 있고, 읽기 전용 연결(`OpenReadOnly`)은 schema를 적용하지 않으며 `user_version`이 맞지 않으면 열기 자체를 거부한다([[storage-sqlite]]).

내보내기는 `cmd/theora/goal_show.go`의 `theora goal show <goal>`이 `related_goals`를 `summary` 바로 뒤에 저장 순서 그대로 항상 배열로 쓴다(빈 목록도 `[]`). 등록 Goal 정의 JSON을 만드는 `core/engine/goal_definition.go`의 `goalDefinition`도 목록을 싣는다. 정본 규칙은 `docs/core/design/05-storage.md`, `10-cli.md` §10.3–§10.4다.

## 설계자·설계 검토자에게 전달

한 함수 `Engine.designGoalContext`(`core/engine/design_goal_context.go`)가 후보 카드 본문을 읽어 문맥을 만든다. 두 소비자가 이 함수를 같이 쓴다.

- **설계자 요청**: `designMessage`(`core/engine/designer_packet.go`)가 `designLiveGoals`를 부르고, 이 함수가 `# Draft`(새 요청, 이어받기는 `##`) 아래 후보를 적은 뒤 후보마다 `# Related goals (<id> revision <n>)`를 붙이고 그 다음 `# Goals`를 쓴다. 새 요청과 이어받기가 같은 필드를 싣는다.
- **설계 검토 요청**: `designReviewPacket`(`core/engine/design_review.go`)의 `# Open tasks` 뒤 `# Related goals` 절이 검토할 후보 하나에 대해서만 같은 함수를 부른다 ([[deps-graph-width]]가 설명하는 packet 순서 안).

규칙:

- 후보에 `related_goals`가 있으면 같은 id 등록본보다 우선하고 명시 `[]`는 `없음`이다. 필드가 없는 같은 id 초안만 `Store.Goal`의 등록 목록을 상속한다. 등록된 적 없는 id(`ErrGoalNotFound`)는 빈 목록이며 다른 초안의 목록은 합치지 않는다.
- 관련 Goal마다 `Store.GoalCard`로 읽어 `writeDesignGoal`이 `G-<seq> <id> (<title>); status`, summary, spec, 설계 참조(등록 카드에 설계가 있으면 `있음 (theora goal show <id>로 현재 등록본 확인)`, 없으면 `없음`, `core/engine/design_goal_context.go`의 `writeDesignGoal`), 각 Task의 `<goal>/<task> <status> — <title>; deps […]`와 spec(막힌 사유 포함)을 쓴다. done·closed·최근 40개 밖·파일 비겹침이라는 이유로 거르지 않는다. 설계 전문과 과거 build 로그는 복사하지 않는다.
- 기존 `# Goals` 최근 목록과 `# Open tasks` 겹침 검사는 목적대로 그대로이며 이 문맥은 그 필터를 받지 않는다.
- 대상 누락·손상된 목록·조회 오류는 요청 오류로 올라가고 정상 빈 문맥으로 숨기지 않는다. 문맥 읽기는 사양·상태·실행 선택·선행을 바꾸지 않는다.
- 구현자·advisor 등 다른 runtime 역할 packet으로는 확대하지 않았다.

### 후보 선택의 경계 (L17514.0)

설계자 요청의 후보는 `designLiveGoals`가 `draft.Revision != draft.RegisteredRevision`인 초안만 한 번 골라 `# Draft`와 `# Related goals`가 같은 목록을 쓴다. 이전에는 초안의 `GoalID`(과거 등록 연결)를 "현재 revision이 등록됐다"로 읽어, 같은 대화에서 검토·등록한 뒤 새 판본을 저장하면 그 초안이 후보와 관련 문맥에서 빠졌다. 등록 writer는 Goal 연결과 `registered_run`을 남기고 이후 저장은 revision·본문만 바꾸므로 그 가정이 깨진다. 소유 경계인 `designLiveGoals`에서 고쳤고 형제인 `designDrafts`의 `GoalID` 필터도 제거했다. `core/engine/contract_chat_packet_test.go`·`contract_design_review_test.go`·`contract_designer_test.go`가 같은 대화의 검토·등록 r1→새 판본 저장→새 요청과 이어받기, 생략·변경·`[]`의 실제 검토자→revise 요청 일치를 확인하며 등록 이력은 바뀌지 않는다는 근거가 교훈 자료에 있다. 이 위키가 그 테스트를 다시 실행한 것은 아니다 ([[review-lessons]]).

## 설계 규칙

관련 문맥을 읽은 뒤 무엇을 대조하는지는 역할 계약이 소유한다: `roles/designer/agent.md`·`skills/draft.md`·`skills/sketch-review.md`, `docs/core/REVIEW-PROTOCOL.md` §4 네 번째 질문, `docs/core/design/12-roles.md` §12.6, `20-design-chat.md` §20.4. 요지는 상위 전체안·사용자 결과·관련 Goal의 책임과 완료된 공급 Task 계약을 먼저 대조하고, 충돌하면 현재 Goal을 키우거나 deps를 더하기 전에 양쪽 미완료 spec/design/deps의 공동 개정·제거를 검토하는 것이다. 사용자 승인은 필요성·책임 배분·순서 검증을 대신하지 않으며 사용자 소유 결정만 묻는다. 사람이 쓰는 체크리스트에는 [[operator-guides]]의 "전체안과 관련 책임" 항목으로 남아 있다.

## 확인하지 못한 것

- 설계는 지원 코드가 착륙하면 전체안의 책임 Goal id를 각 미완료 Goal의 `related_goals`로 저장하도록 했다(`docs/design/operator-handbook.md` "전체안과 함께 확인할 Goal"). 실제 운영 DB에 저장됐는지는 이 위키가 확인하지 못했다.
- 착륙 뒤 운영 관찰과 `.theora/evidence/operator-handbook/` 기록은 읽지 못했다.

관련: 설계 대화 흐름 [[design-chat]], Goal 등록·초안 저장 [[storage-sqlite]], 이 Goal의 사람 문서 정리 [[operator-guides]].
