---
description: Theora가 무엇을 하는 도구인지, Goal에서 main 병합까지의 큰 흐름과 설계 원칙을 한곳에 정리한다
---

# 프로젝트 개요

Theora(저장소 이름 igor-theora)는 Git 저장소의 변경 작업을 구현·검사·독립 리뷰·재작업·통합 브랜치 반영까지 사람 대신 계속 진행시키는 **로컬 실행기**다. 사용자는 Goal(결과·확인 방법·Task 목록)을 정하고 질문에 답한다. 검사 실패와 리뷰 지적에 따른 수정 반복은 엔진이 한다. 근거는 `README.md`, `docs/core/DESIGN.md`와 그 하위 장(`docs/core/design/`)이다.

## 큰 흐름

1. **Goal 등록.** 콘솔 설계 채팅 또는 `theora goal add goal.json`으로 Goal과 Task DAG를 등록한다 ([[design-chat]]).
2. **선택과 실행.** 의존이 끝난 Task만 후보가 되며 사용자가 시작을 선택한 범위만 실제로 돈다. Task마다 전용 worktree에서 implementer가 구현한다 ([[task-lifecycle]]).
3. **검사.** 후보를 만들면 엔진이 별도로 적어 둔 Task `checks` 같은 후보 전용 검사를 먼저 돌리고 통과하면 독립 리뷰를 부른다. 대상 프로젝트의 `theora.gate.json`(전체 검사)은 리뷰 PASS 뒤에 후보 tree에서 돌고, 정의가 없으면 이 gate만 생략한다 ([[gate-and-quality-rules]], [[gate-reuse-and-task-checks]]).
4. **독립 리뷰.** reviewer가 `base..candidate` diff를 읽는다. 지적이면 같은 implementer 대화에서 수정 round를 돈다 ([[roles-and-agent-loop]]).
5. **병합·게시.** 엔진이 통합 head와 병합하고 필요하면 병합 tree를 다시 검사한 뒤 upstream에 non-force push한다. 위키 게시도 같은 길이다. 등록된 Goal 설계는 main에 문서로 발행하지 않는다. upstream이 없는 프로젝트는 참가·`project add` 때 엔진이 만든 로컬 bare origin(`.theora/origin.git`)이 upstream이 된다 ([[git-and-publishing]]).
6. **마무리.** Task가 둘 이상인 Goal은 마지막에 Goal 리뷰(`goal-review` Task, 화면 이름은 "Goal 최종 검토")를 거친다. Goal이 done이 되면 착륙 확인 요청과 위키 요청이 남는다 ([[mcp-and-landing-check]], [[project-wiki]]).

## 설계 원칙 (왜 이렇게 나뉘었나)

- **설계 정본은 DESIGN 하나.** `core/**`·`cmd/theora/**`의 현행 규칙은 `docs/core/DESIGN.md`가 정본이고 충돌하면 DESIGN이 우선한다. DESIGN에는 현재 동작과 이유만 적고 변경 경위는 git에 둔다 (예전에는 `docs/design/<goal>.md`도 있었으나 완료된 설계 문서는 저장소에서 지워졌다) (`docs/core/design/00-principles.md`).
- **엔진이 병합한다.** 구현 에이전트는 스스로 commit·merge·push하지 않는다. 검토한 후보와 통합되는 변경이 어긋나지 않도록 candidate gate와 병합 tree gate를 구분한다.
- **작게 구현한다.** 같은 결과면 더 적은 코드와 기존 코드 재사용을 고른다. 개발 완료 전에는 내부 계약 revision이나 버전별 호환 분기를 두지 않는다.
- **원인에서 고친다.** 결함은 그것을 가능하게 한 깨진 가정과 같은 원인을 공유하는 형제 경로까지 함께 고친다 (`AGENTS.md`). 이 원칙의 실제 사례는 [[review-lessons]]에 있다.
- **상태 전이는 한 곳.** Task 상태는 순수 함수 `core/graph.Next`가 정하고 `core/store`가 적용한다. 다른 곳이 표를 직접 고치지 않는다 ([[task-lifecycle]], [[storage-sqlite]]).
- **신뢰 경계.** 모델의 파일 도구는 worktree 밖을 읽고 쓰지 못하지만 구현 명령은 허용 목록 없이 사용자 계정 권한으로 돈다. 엔진은 직접적인 Git·gh·theora 오조작만 예방하고(악의적 우회를 막는 보호가 아니다) 샌드박스가 없으므로 신뢰하는 저장소에서만 쓴다 ([[implementer-commands]]) (`README.md` 신뢰 경계, DESIGN §13).

## 하지 않는 것

LLM 방향 감독 역할, 충돌 해소 전용 역할·자동 rebase, 전역 자원 스케줄러, Plugin 체계, 프로젝트 사이 의존·통합 실행 큐는 두지 않는다 (`docs/core/design/01-scope.md` §1.2·§1.3). Windows 바이너리 서명도 범위 밖이다.

## 어디서 이어 읽나

저장소 배치와 의존 방향은 [[repo-map]], 프로세스 구조는 [[engine-process]], 화면은 [[console-ui]], 최근 Goal이 바꾼 것은 [[recent-goals]]에 있다. 운영자 관점은 `docs/core/OPERATOR-BRIEF.md`, 리뷰 절차는 `docs/core/REVIEW-PROTOCOL.md`가 정본이다. 사람 안내 문서의 책임 분리는 [[operator-guides]]에 있다.
