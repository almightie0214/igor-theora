---
description: Goal deps 그래프의 폭 수치(width 줄)를 초안 저장·설계 검토·goal add에서 보이는 방식, 불필요한 선행을 가려내는 계약, drop_deps로 pending 선행을 지우는 경로를 설명한다
---

# deps 그래프의 폭과 선행 삭제

`deps-width` Goal(`docs/design/deps-width.md`)의 결과다. 발단은 Goal 13개를 대화에서 하나씩 초안·검토·등록했더니 거의 직렬인 그래프가 된 일이다. 그래서 엔진은 **수치를 보여 주는 것까지만** 하고, deps를 바꾸는 판단은 설계 대화와 독립 설계 검토에 둔다. 엔진이 모델로 deps를 다시 판정하는 자동 재계획, 별도 deps 검토 역할·run은 하지 않기로 했다. 착륙 뒤 운영 관찰(일직선 초안의 경고, 실제 `goal update`로 선행을 지운 뒤의 `theora goal show`)은 이 위키가 확인하지 못했다.

## 폭 계산 — `core/graph/width.go`

`GraphWidth(goal, tasks, edges)`는 등록 전 Goal 하나의 그래프에서 `Width{Tasks, Chain, Start, ReviewDeps}`를 순수하게 계산한다.

- `Tasks`: `goal-review`를 뺀 Task 수. `Start`: 어떤 edge의 `To`도 아닌 Task 수(즉 deps가 없는 Task).
- `Chain`: 같은 Goal 안 edge(`edge.SourceGoal() == goal`)만 남기고 기존 `ChainLengths`(`core/graph/priority.go`)의 최댓값 + 1. 다른 Goal edge는 사슬에 세지 않는다.
- `ReviewDeps`: 다른 Goal의 `goal-review`를 가리키는 교차 edge 수.
- `Warn()`은 `Tasks >= 2 && Chain == Tasks`(일직선) 또는 `ReviewDeps > 0`. `String()`은 `width: tasks %d chain %d start %d review-deps %d`이며 번역하지 않는 고정 영문이다.

엔진 스케줄링은 바뀌지 않았다. 이 함수는 표시용이다. 테스트는 `core/graph/contracts_test.go`의 `GraphWidthCountsChainStartAndReviewDeps`다.

## 수치가 보이는 세 자리

| 자리 | 코드 | 모양 |
| --- | --- | --- |
| 초안 저장 결과 | `core/engine/designer.go`의 `SaveDraft` | `saved revision <n>: <id> tasks … edges …` 다음 줄에 width 줄. `Warn()`이면 `warning: ` 접두. 그 뒤에 기존 `designWarnings` 경고가 이어진다 |
| 설계 검토 packet | `core/engine/design_review.go`의 `designReviewPacket` | `# Graph width` 절: `Goal <id>, 초안 r<revision> (엔진 계산)`과 같은 모양의 줄 |
| `theora goal add` | `cmd/theora/tasks.go`의 `addGoalFromGit` | 등록 성공 뒤 stderr에 `Goal <id> width: …`, `Warn()`이면 `WARN ` 접두 |

- **검토 packet에 별도 절을 둔 이유.** 설계 검토자는 설계자의 주장이 아니라 엔진이 계산한 수치를 써야 한다. 처음 구현은 `save_draft` 결과만 설계자에게 보이고 검토 packet에는 설계 Markdown과 답만 넘겨서 검토자가 쓸 줄이 없었다([[review-lessons]]의 L15716.0). 지금은 `designReviewPacket`이 고정된 `chat.Draft`(저장 카드)를 `ParseGoalSpec`으로 읽어 `GraphWidth`를 다시 계산하므로 설계 Markdown에 적힌 값과 달라도 packet의 줄이 이긴다. 검토 요청의 `review`/`register` 출처와 수정 뒤 재검토가 모두 이 함수를 거친다. 같은 판본의 PASS 재사용은 새 검토자 요청이 없어 해당하지 않는다.
- **`goal add`에서만 stderr에 쓰는 이유.** 등록의 `register`(`cmd/theora/goal_issue.go`)는 CLI뿐 아니라 콘솔 `/goal/add`와 `goal revert`도 쓰므로 거기에 쓰면 콘솔 응답과 revert 출력에도 섞인다. 그래서 CLI 전용 `stderr` 인자를 가진 `addGoalFromGit`에만 두었다. 종료 코드와 등록 결과는 그대로이고 콘솔 응답에는 이 줄이 없다.
- 설계자의 `roles/designer/skills/draft.md`는 설계 Markdown의 Task 절 머리에 같은 줄을 적고 `save_draft` 결과와 다르면 초안을 고치게 한다(예: 이 Goal의 설계 §6은 `width: tasks 3 chain 1 start 3 review-deps 0`).

## 선행(dep)의 기준 — 계약 문장

선행이 "순서가 안전해 보여서" 늘어나는 것을 막으려고 역할 계약에 반대 방향 기준을 넣었다. 네 자리가 같은 기준을 말한다.

1. `roles/designer/skills/draft.md`의 deps 항목
2. `roles/designer/skills/sketch-review.md`의 "Which deps can be removed?"
3. `docs/core/REVIEW-PROTOCOL.md` §0 표·§4 설계 검토의 **다섯째 질문**("지울 수 있는 선행이 있는가")
4. `roles/reviewer/agent.md`의 "For question 5"와 `roles/reviewer/theora.md`의 "five questions"

기준: 선행은 후행이 호출·import·읽는 계약(함수·스키마·파일·DESIGN 문장)을 선행 Task가 main에 넣을 때만 달고, Task 단락에 그 계약을 적는다. 파일 겹침은 이유가 아니다(touches 배제와 충돌 round가 푼다). 교차 Goal 선행은 그 Goal의 `goal-review`가 아니라 계약을 착륙시키는 Task를 가리키고, Goal 전체 완료가 필요하면(문서 Goal 등) 그 이유를 적는다. 계약도 이유도 없는 선행은 blocking이고, 이름 붙은 선행은 남긴다. 사슬 길이가 Task 수와 같거나 `review-deps`가 0이 아닌 것은 어디를 다시 볼지 가리키는 **신호**일 뿐 그 자체로 blocking이 아니다. 이 문장들은 `core/agent/contract_role_files_test.go`의 `TestRoleFiles`가 고정하며, 옛 "네 질문"·"For question 4, use" 문구는 금지 목록에 있다. 교차 `goal-review` 선행을 등록 거부로 만들지 않고 경고로 둔 것은 문서 Goal 같은 정당한 경우가 있기 때문이다.

## 선행 삭제 — `drop_deps`

예전에는 `goal update`가 선행을 더할 수만 있어, 과하게 등록된 그래프를 풀려면 Goal을 닫고 다시 등록해야 했다.

- **patch 형식**: `core/graph/goal_patch.go`의 `parsePatchTasks`가 `update` 항목에 `drop_deps`를 허용하고, `validatePatchDeps`로 `add_deps`와 같은 형식을 검사한다. 같은 항목이 `add_deps`와 `drop_deps`에 모두 있으면 `deps_format`(`validatePatchDrops`).
- **삭제 단계**: `core/store/goal_update.go`의 갱신이 `mergeGoalPatch` 앞에서 `core/store/goal_update_drop.go`의 `dropGoalEdges`를 부른다. 대상 Task가 `checkPrerequisiteTarget`을 통과해야(goal-review가 아니고 pending 또는 blocked) 하며, 저장 edge가 정확히 한 줄 지워져야 한다. 위반(없는 edge, goal-review·ready·running·done 대상)은 `deps_changed`이고 오류 위치는 `$.update[j].drop_deps[i]`다. 삭제는 같은 transaction 안이라 이어지는 합침·`Validate` 재검증이 최종 그래프를 보고, 실패하면 모든 변경이 rollback된다. 삭제는 사이클을 만들 수 없지만 같은 patch의 `add_deps`는 기존 사이클 검사를 받는다.
- **`update_goal` note**: 선행이 바뀐 Task(추가만이든 삭제든)마다 `before.task.deps`에 변경 전 전체 목록, `changed.task.deps`에 변경 뒤 최종 목록을 적는다(`goalDependencyChanges`, `recordGoalUpdate`). 옛 "추가분만" 모양은 사라졌다.
- **실행 쪽 영향 없음**: 실행 선택 snapshot·우선순위·running Task는 건드리지 않는다. 사용자 쓰기 뒤 엔진 wake와 다음 Tick의 `Ready`가 새 그래프를 반영한다 (`docs/core/design/04-execution.md` §4.9, `10-cli.md` §10.4).
- **지운 선행의 계약이 main에 없으면?** 막는 장치는 없다. 그 Task의 구현과 독립 검토가 잡는다는 것이 DESIGN §4.9의 서술이다.

### 같은 id 초안 등록의 규칙

`core/store/design_goal.go`의 `designTaskDeps`가 기존 Task의 초안 `deps`를 patch로 바꾼다. 초안에 있고 저장에 없으면 `add_deps`, **초안 deps가 비어 있지 않을 때만** 저장에 있고 초안에 없는 것을 `drop_deps`로 보낸다. deps가 비었거나 Task를 생략하면 저장값을 유지한다. 위험은 운영자가 나중에 `add_deps`로 더한 선행을 옛 초안 재등록이 지울 수 있다는 점이며, 설계가 이를 감수했다. 완화는 `draft.md`·`roles/designer/agent.md`·`tools.md`가 기존 Goal 수정은 `theora goal show` 카드에서 시작하게 하고, `designWarnings`의 갱신 경고 문구(`registering this draft updates it (omitted Tasks and deps stay; a nonempty deps list replaces that Task's deps)`)가 같은 규칙을 알리는 것이다. 흐름 전체는 [[design-chat]]의 "초안 → 리뷰 → 등록"에 있다.

## 하지 않은 것

콘솔 `/goal/add` 응답·`goal revert` 출력·보드 그래프에 폭 표시, Task 삭제, done·running Task의 선행 변경, 자동 goal-review edge 변경, 이미 등록된 #945 Goal들의 실제 deps 정리(착륙 뒤 운영자가 `goal update`로 한다), `limits.max_parallel_tasks` 값 변경은 이 Goal의 범위 밖이다.

관련: 설계 대화·검토 흐름 [[design-chat]], 선행이 ready 계산에 쓰이는 방식 [[task-lifecycle]], 역할 계약 파일 [[roles-and-agent-loop]], 저장 표 [[storage-sqlite]].
