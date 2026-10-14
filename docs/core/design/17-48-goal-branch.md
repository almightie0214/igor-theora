### 17.48 Goal 브랜치와 main 착륙 → `docs/design/p2-goal-branch.md`

> [task-to-main](../../design/task-to-main.md)으로 대체(2·4·5절). 아래 요지는 이전 흐름의 이력이며 현재 Task 병합·Goal review·완료는 task-to-main을 따른다.

설계는 [docs/design/p2-goal-branch.md](../../design/p2-goal-branch.md)가 정본이다 (Goal `p2-goal-branch`). 요지: 통합 브랜치와 release run을 없애고, Goal마다 `main`에서 갈라진 `goal/<goal-id>` 브랜치에서 Task를 병합한 뒤 착륙 worker가 한 번에 하나씩 main과 동기화·gate·Goal review를 거쳐 Goal당 PR 하나로 병합한다. 교훈은 저장소 밖 `.theora/lessons/`로 옮긴다. **이 절부터 새 Goal의 설계는 DESIGN.md에 절을 더하지 않고 Goal별 파일 `docs/design/<goal-id>.md`로 둔다** (초안은 `.theora/drafts/<goal-id>.md`에 쓰고, 이 경로에는 등록된 설계를 엔진이 발행한다) (절 번호 충돌과 이 파일의 크기 때문. 기존 규칙을 바꾸면 그 Goal이 해당 문장을 고친다).
