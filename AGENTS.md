# AGENTS.md — Igor Theora Phase 1

- 설계 정본은 [docs/core/DESIGN.md](docs/core/DESIGN.md)다. 구조 수치와 판정은 [docs/code-structure-policy.md](docs/code-structure-policy.md)를 따른다. 충돌하면 Phase 1 범위에서는 DESIGN이 우선한다.
- 새 Goal의 설계는 `docs/design/<goal-id>.md`이며 사용자 승인 뒤 Goal JSON의 선택 `design`(Markdown, 최대 256 KiB)으로 등록한다. 로컬 Goal 카드가 정본이고 설계 파일은 Goal 브랜치의 commit으로 구현과 같은 PR에 들어간다 (별도 설계 PR 없음). 구현 전에 해당 설계 파일의 Task 단락·지정 절, DESIGN의 지정 절과 §3(예산·규칙), 해당 Task, [IMPLEMENTER-BRIEF](docs/core/IMPLEMENTER-BRIEF.md)를 순서대로 읽는다. DESIGN 전체 읽기는 설계를 쓰는 세션의 몫이다 (attempt 하나가 995줄을 다 읽으면 약 10만 자다, DESIGN §12).
- Goal 하나가 `goal/<goal-id>` 브랜치 하나와 GitHub issue 사본 하나다. Task는 `theora/<goal>/<task>/a<n>`에서 구현·gate·독립 리뷰 뒤 같은 Goal 브랜치에 병합된다. 해당 Task의 변경 허용 경로만 수정하며 다음 Task를 미리 구현하지 않는다.
- 전환 뒤 `project.branch`는 `main`이고 Task의 base는 `goal/<goal-id>`다. `core/p1`·`core/p2`는 이전 흐름의 이력으로 남긴다. `main` 직접 push는 금지하며, 예외는 엔진 착륙 worker가 동기화·head gate·Goal 리뷰를 통과한 head를 force 없이 ff push하는 경우뿐이다 ([p2-goal-branch §4](docs/design/p2-goal-branch.md)). 이 Goal 자체는 전환 전 `core/p2` → release 흐름으로 구현한다.
- merge 조건은 `theora gate`(또는 `go run ./cmd/theora gate`) exit 0 — 저장소 루트의 `theora.gate.json`을 실행한다(DESIGN §16.6) — 과 [REVIEW-PROTOCOL](docs/core/REVIEW-PROTOCOL.md)의 독립 리뷰 PASS다. 엔진이 Task를 Goal 브랜치에 병합하고, Goal의 Task가 모두 done이면 한 번에 하나씩 main 동기화·head gate·필요한 Goal 리뷰 뒤 착륙시킨다 ([OPERATOR-BRIEF](docs/core/OPERATOR-BRIEF.md) 6절, 사용자 병합 상시 위임 2026-10-07). 충돌·gate 실패·리뷰 지적은 같은 Goal의 sync·fix Task가 풀며 다른 Goal은 계속 진행한다.
- 기존 코어는 `legacy-core` 태그에 있다. 참고용으로 읽을 수 있지만 새 코어에서 import하지 않는다. 복사한 함수의 출처는 DESIGN §2.2에 따라 기록한다.
- 관리형 Agent Run에는 step cap을 두지 않는다. 예산과 무진전 정책은 [DESIGN §7.6](docs/core/design/07-agent.md#76-예산과-무진전)을 따른다.
- 검사 결과는 직접 실행한 원문으로 PR에 남긴다. 실행하지 않은 검사를 통과로 적지 않는다.
- 로컬 바이너리·임시 자료·검증 evidence는 `.theora/` 아래에 둔다. 운영 DB·설정·미정산 상태는 이 개발 작업에서 변경하지 않는다.
