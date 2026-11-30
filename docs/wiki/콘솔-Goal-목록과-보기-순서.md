---
description: 옆 막대로 옮겨 온 Goal 목록의 구성(전체 프로젝트 모습, 5개 제한과 group 주소, 펼친 프로젝트만 읽기), 보기 순서·펼침·칸 폭의 저장, 휴대폰 첫 화면
---

# 콘솔 Goal 목록과 보기 순서

Goal 목록은 작업 공간 화면 안의 칸이 아니라 옆 막대의 한 부분이다. 메뉴 칸과 목록 칸이 따로 폭을 차지하던 옛 구조를 하나로 합친 것이고(Goal G-624), 틀은 [[콘솔-셸-옆-막대와-머리-줄]], 화면 안쪽의 진행·대화 칸은 [[콘솔]]과 [[콘솔-옛-동작-복원#작업 공간 목록과 진행 화면]]에 있다. 배치 규칙의 정본은 `docs/core/console-ux.md` §3·§3.1이다.

## 주인과 소비자

- **목록 부품은 한 곳이다.** `GoalList`(`web/src/screens/workspace/GoalList.tsx`)가 행·묶음·전체 프로젝트 모습을 그린다. 옆 막대(`SidebarGoalList`)와 휴대폰 첫 화면(`WorkspaceScreen.tsx`)이 같은 부품을 부른다.
- **옆 막대 쪽 껍데기.** `SidebarGoalList`는 `useWorkspaceList(address.project)`로 요약을 읽고, 주소에서 현재 대상을 정해(`routedTarget` — 명시된 주소만 푼다) 표시한다. 행을 누르면 `rememberTarget` 뒤 `href`(`web/src/screens/workspace/navigation.ts`)로 이동한다. 영역은 `role="region"`·접근 이름 `Goal 목록`이다. 기본 선택(`/`에서 마지막으로 본 Goal)은 작업 공간 화면의 `useSelection`이 그대로 맡으므로, 주소에 대상이 없을 때는 옆 막대에 현재 표시가 없다.
- **PC에서 `WorkspaceLayout`(`web/src/screens/workspace/WorkspaceLayout.tsx`)은 목록 칸을 그리지 않는다.** `phone`(760 미만)일 때만 `list`를 `Goal 목록` 영역으로 그린다.
- 행 구성은 옛 목록과 같다: 상태 점, 번호, 제목, 진행·상태 말(`itemMeta`), 대화 행의 안 읽은 답·답하는 중·오류(`ChatStatus`).

## 프로젝트 하나를 골랐을 때

묶음 순서는 **답이 필요함 → 진행 중 → 설계 중 → 최근 끝남 → 미확인**이다(`listGroups`). 한 묶음은 `GROUP_LIMIT` 5개까지만 보이고 넘치면 `n개 더 보기`가 묶음 전체 목록을 연다. 진행 중 묶음은 저장된 보기 순서로 놓는다(`orderByKeys`, `goalOrderFor`).

## 전체 프로젝트일 때

`AllProjectsList`가 그린다. 어느 프로젝트의 행인지 구별되지 않던 문제(번호 없는 대화 행 포함)를 풀려는 모양이다.

- **"답이 필요함"만 프로젝트를 가로질러 맨 위에 모은다.** 행 오른쪽 끝에 그 프로젝트의 Goal 접두 칩(`workspace-project-chip`, `ProjectPrefixText`)을 붙이고 번호 없는 대화 행에도 붙는다.
- **그 아래는 프로젝트마다 접히는 줄 하나다.** `ProjectGroupRow`: 이름과 `진행 n`(진행 중도 설계 중도 없으면 `조용함`). 펼치면 그 프로젝트의 진행 중 Goal(5개 제한)과 `설계 중 n`·`최근 끝남 n` 링크가 나온다(`ProjectGroupItems`).
- **펼침 기본값과 저장.** 처음에는 실행 중인 Goal(`status`가 `running`·`open`이고 `goal.stopped`가 아님, `projectHasRunningGoal`)이 있는 프로젝트만 펼친다. 첫 snapshot이 도착할 때 한 번 정하고(`latchInitialExpanded`) 사용자가 바꾼 펼침은 `localStorage` `workspace:project-expanded`에 저장해 기본값보다 앞선다(`web/src/screens/workspace/projectExpand.ts`, `summary.tsx`의 `setProjectExpanded`).
- **미확인 묶음**은 프로젝트 줄 아래에 있다. "작업 이력에서 더 보기"와 "최근 활동 미확인"은 목록 아래 그대로다.

## 묶음 전체 목록 주소

`n개 더 보기`와 프로젝트 줄의 `설계 중 n`·`최근 끝남 n`, 접힌 옆 막대의 프로젝트 칩은 `/`에 `group` query를 더한 주소를 연다: `/?project=<id>&group=<attention|active|designing|recent|unresolved>`(`groupHref`). `readAddress`(`web/src/app/address.ts`)는 경로가 `/`이고 목록 화면도 `notice`도 아닐 때만 `group`을 읽는다. 그래서 기존 주소의 뜻은 바뀌지 않는다.

- 본문에는 `GroupTable`(`web/src/screens/workspace/GroupTable.tsx`)이 표로 그린다. 번호·제목으로 찾을 수 있고(좁으면 단추로 접힌 대화상자), 전체 프로젝트면 프로젝트 칸이 있다.
- 방문한 묶음 표는 `WorkspaceScreen`의 `groupEntries`로 남겨 `ReloadActivity`의 hidden으로 보존한다(Goal 화면이 `entries`로 남는 것과 같은 방식).
- "최근 끝남" 전체 목록은 모든 프로젝트의 끝난 Goal을 읽는 범위를 연다(`useWorkspaceList(address.project, address.group === 'recent')`의 `includeAllFinished`).

## 끝난 Goal 읽기는 필요한 프로젝트만

옆 막대에 목록이 오면서 모든 화면에서 목록이 마운트되므로 읽기가 늘 수 있다. 새 API·새 반복 요청은 만들지 않았고, **어느 프로젝트를 읽나**만 좁혔다(DESIGN §16).

- `useWorkspaceList`(`web/src/screens/workspace/summary.tsx`)가 소비자마다 "끝난 읽기 범위"를 등록한다(`registerFinishedScope`). 프로젝트 하나를 골랐으면 그 프로젝트, 전체 프로젝트면 **펼친 프로젝트만**(`expandedProjectIds`), `group=recent` 전체 목록은 `all`이다. 여러 소비자의 범위는 합집합이다(`updateScopeKey`).
- `FinishedSync`가 그 합집합을 `useWorkspaceFinishedReads`(`web/src/screens/workspace/finished.ts`)의 `activeIds`로 넘긴다. 범위 밖 프로젝트는 읽기를 멈추되(`active: isActive(id)`) 이미 받은 결과는 `loaded`에 남겨, 찾기 창이 새 읽기 없이 쓴다([[콘솔-셸-옆-막대와-머리-줄#찾기 창]]).
- **다시 읽는 신호는 그대로다.** 머리(`/api/project-board?finished=1`)는 `finished.rev`가 바뀔 때, 이력(`/api/project-done?view=goals…`)은 `finished.rev`나 그 프로젝트의 `tasks`·`goals`·`projects` 표 신호가 바뀔 때 다시 읽고 실패한 읽기는 다음 신호에 다시 읽는다. 이력에는 열린 Goal의 끝난 Task도 들어가서 끝난 Goal이 그대로여도 이력은 바뀐다. `web/src/screens/workspace/finished.test.tsx`가 rev가 같을 때의 이력 다시 읽기와 실패 회복을 지킨다. 읽을 프로젝트를 좁히는 코드는 이 신호 규칙을 고치지 않는다.
- 옆 막대의 접힌 모습(프로젝트 칩, 칩 점)은 요약 모델(`selectCollapsedProjects`)만 읽는다.

## 보기 순서

- **무엇을 바꾸나.** 전체 프로젝트 목록의 프로젝트 줄끼리(`groupId: 'projects'`), 한 프로젝트 안의 진행 중 Goal끼리(`goals:<project>`). 같은 `groupId`끼리만 놓인다.
- **어떻게.** 정밀 포인터는 줄 끌기(5px 넘게 움직이면 시작), 키보드는 `Alt+↑/↓`(`reorderMoveDelta`). 손가락 기기(`(hover: none), (pointer: coarse)`)는 줄을 끌지 않고 44×44 `순서 이동` 손잡이(`ReorderHandle`)에서만 시작한다(`canStartWorkspaceDrag`). 드래그 직후의 누름은 `consumeDragged`가 삼킨다. 코드는 `web/src/screens/workspace/reorder.ts`의 `useWorkspaceReorder`다.
- **전체 목록 표에서도.** 진행 중 묶음 표(`GroupTable`)는 열 정렬 중이거나 검색 중이면 순서 이동을 멈춘다(`canReorder`). 전체 프로젝트면 프로젝트 순서 → 프로젝트 안 Goal 순서로 놓는다(`orderActiveGroupItems`).
- **보기 순서일 뿐이다.** Goal 실행 우선순위(`/execution/priority`)와 무관하다. 운영자 결정이다("목록일 뿐이라고 생각되기 쉬우니 보기 순서로만").
- **저장.** 이 브라우저의 `localStorage`에 프로젝트 순서 하나(`workspace:order:projects`)와 프로젝트마다 Goal 순서(`workspace:order:goals:<project>`)를 JSON 배열로 둔다(`viewOrder.ts`의 `PROJECT_ORDER_KEY`·`goalOrderKey`). 읽을 때 `mergeOrder`가 저장한 뒤 새로 생긴 것은 뒤에 붙이고 없어진 것은 뺀다. 저장이 막힌 환경은 `writePreference`가 실패를 삼키고 요약 저장소(`WorkspaceSummaryStore.order`)가 메모리에 들고 있어 이번 화면에서만 유지된다. 기기 사이 같은 순서와 서버 저장은 하지 않는다(범위 밖).

## 대화 칸 폭

진행 칸과 대화 칸 사이 폭은 1100 이상(`wide`)에서만 조절한다(`ResponsivePanes.tsx`). 대화 칸 기본 460, 범위 340–760이고 진행 칸 최소 240을 지키도록 컨테이너 폭에 맞춰 상한을 좁힌다(`chatWidthRange`, `web/src/screens/workspace/paneWidth.ts`). 분리선(`role="separator"`, 접근 이름 `대화 칸 폭 조절`)을 끌거나 초점을 두고 `←`/`→`(20씩)·`Home`·`End`로 바꾸며 `workspace:chat-width`에 저장한다. 1100 미만에서는 분리선이 숨고 진행 | 대화 탭이 나온다.

## 휴대폰

- 첫 화면(`/`, 대상 없음)은 같은 `GoalList`를 본문에 그린다. 옛 `WorkspaceLayout`의 목록 우선 규칙을 다시 쓴 것이다. Goal·대화를 누르면 그 화면(탭 진행 | 대화)으로 가고 `뒤로`는 목록 같은 자리로 초점을 돌려준다(`opener`). 목록 의도는 history 항목의 `theoraWorkspaceList` 상태로 기억해 선호값과 섞이지 않는다(`useSelection`의 `back`).
- 이 화면의 목록은 `WorkspaceScreen`이 쓰는 모델(`useWorkspaceList`)을 쓰고, 서랍 안의 목록은 서랍이 열려 있을 때만 마운트한다(`MobileNavigation`의 `isOpen &&`).

## 테스트와 확인하지 못한 것

`SidebarGoalList.test.tsx`, `AllProjectsList.test.tsx`, `ViewOrder.test.tsx`, `ResponsivePanes.test.tsx`, `PhoneWorkspace.test.tsx`, `WorkspaceLayout.test.tsx`, `finished.test.tsx`(모두 `web/src/screens/workspace/`)와 `web/e2e/workspace.spec.ts`가 이 규칙을 지킨다. 이 위키를 쓰며 실행하지 않았다. 설계의 "설계 중 184개" 같은 관측은 운영자 초안의 값이며 이 위키가 다시 세지 않았다. 초안을 읽다 폭을 바꿔도 읽던 곳 유지(회고 카드 R4278.1)는 이 Goal 밖이다.
