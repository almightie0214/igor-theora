# AGENTS.md — Igor Theora Phase 1

- 설계 정본은 [docs/core/DESIGN.md](docs/core/DESIGN.md)다. 구조 수치와 판정은 [docs/code-structure-policy.md](docs/code-structure-policy.md)를 따른다. 충돌하면 Phase 1 범위에서는 DESIGN이 우선한다.
- 구현 전에 DESIGN에서 Task spec이 가리키는 절과 §3(예산·규칙), [TASKS](docs/core/TASKS.md)의 해당 Task, [IMPLEMENTER-BRIEF](docs/core/IMPLEMENTER-BRIEF.md)를 순서대로 읽는다. DESIGN 전체 읽기는 설계를 쓰는 세션의 몫이다 (attempt 하나가 995줄을 다 읽으면 약 10만 자다, DESIGN §12).
- Task 하나가 PR 하나다. 해당 Task의 변경 허용 경로만 수정하며 다음 Task를 미리 구현하지 않는다.
- Phase 1 PR의 base는 `core/p1`, Phase 2 1차(DESIGN §16, TASKS P2-T01~T04)는 `core/p2`다. `main` 직접 push는 금지한다.
- merge 조건은 `theora gate`(또는 `go run ./cmd/theora gate`) exit 0 — 저장소 루트의 `theora.gate.json`을 실행한다(DESIGN §16.6) — 과 최신 head에 대한 [REVIEW-PROTOCOL](docs/core/REVIEW-PROTOCOL.md)의 PASS다. 병합은 [OPERATOR-BRIEF](docs/core/OPERATOR-BRIEF.md) 6절대로 한다: PR을 쓴 세션이 아닌 새 컨텍스트가 리뷰하고, PASS면 세션이 병합한다 (사용자 상시 위임, 2026-10-07). `core/p2` → `main`은 `project.release_branch`가 설정되면 DESIGN §17.9의 release(엔진의 head gate·reviewer run·PR 코멘트·병합)가 한다.
- 기존 코어는 `legacy-core` 태그에 있다. 참고용으로 읽을 수 있지만 새 코어에서 import하지 않는다. 복사한 함수의 출처는 DESIGN §2.2에 따라 기록한다.
- 관리형 Agent Run에는 step cap을 두지 않는다. 예산과 무진전 정책은 [DESIGN §7.6](docs/core/DESIGN.md#76-예산과-무진전)을 따른다.
- 검사 결과는 직접 실행한 원문으로 PR에 남긴다. 실행하지 않은 검사를 통과로 적지 않는다.
- 로컬 바이너리·임시 자료·검증 evidence는 `.theora/` 아래에 둔다. 운영 DB·설정·미정산 상태는 이 개발 작업에서 변경하지 않는다.
