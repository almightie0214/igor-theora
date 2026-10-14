# AGENTS.md — Igor Theora Phase 1

- 설계 정본은 [docs/core/DESIGN.md](docs/core/DESIGN.md)다. 구조 수치와 판정은 [docs/code-structure-policy.md](docs/code-structure-policy.md)를 따른다. 충돌하면 Phase 1 범위에서는 DESIGN이 우선한다.
- 새 Goal의 설계 초안은 `.theora/drafts/<goal-id>.md`에 쓰며 형식은 designer 계약과 같다(결과 → 부족한 것 → Task). 사용자 승인 뒤 Goal JSON의 선택 `design`(Markdown, 최대 256 KiB)으로 등록한다. 로컬 Goal 카드가 정본이고 엔진은 등록·갱신된 설계를 다음 tick에 main의 `Design <goal-id>` commit으로 발행한 뒤 Task를 시작한다 (별도 설계 PR 없음). `docs/design/`에 초안을 직접 두지 않는다. 발행 경로와 같은 추적되지 않는 파일은 로컬 main의 fast-forward를 막는다. 구현 전에 발행된 설계 파일의 Task 단락·지정 절, DESIGN의 지정 절과 §3(예산·규칙), 해당 Task, [IMPLEMENTER-BRIEF](docs/core/IMPLEMENTER-BRIEF.md)를 순서대로 읽는다. DESIGN 전체 읽기는 설계를 쓰는 세션의 몫이다 (attempt 하나가 995줄을 다 읽으면 약 10만 자다, DESIGN §12).
- Goal 하나는 로컬 Goal 카드와 GitHub issue 사본 하나다. Goal 브랜치는 만들지 않는다. Task는 main head를 base로 한 `theora/<goal>/<task>/a<n>`에서 구현·gate·독립 리뷰 뒤 main에 병합된다. 해당 Task의 변경 허용 경로만 수정하며 다음 Task를 미리 구현하지 않는다.
- `project.branch`는 `main`이고 Task의 base는 upstream의 remote-tracking main head다. `core/p1`·`core/p2`는 이전 흐름의 이력으로 남긴다. 사람이 `main`에 직접 push하여 절차를 우회하지 않는다. 예외는 엔진의 Task 병합·설계 commit이 main으로 non-force push하는 경우다 ([task-to-main §§2–3](docs/design/task-to-main.md)).
- merge 조건은 `theora gate`(또는 `go run ./cmd/theora gate`) exit 0 — 저장소 루트의 `theora.gate.json`을 실행한다(DESIGN §16.6) — 과 [REVIEW-PROTOCOL](docs/core/REVIEW-PROTOCOL.md)의 독립 리뷰 PASS다. 엔진이 검증된 Task를 main에 병합하며 done은 main에 들어간 상태다 ([OPERATOR-BRIEF](docs/core/OPERATOR-BRIEF.md) 6절, 사용자 병합 상시 위임 2026-10-07). Task가 2개 이상인 Goal에는 등록 때 마지막 `goal-review` Task를 덧붙인다. Goal review가 pass면 그 Task를 바로 done으로, 지적이 있으면 같은 Task의 round에서 수정·gate·독립 리뷰·main 병합한다. 충돌·병합 tree gate 실패도 해당 Task의 round가 풀며 다른 Task·Goal은 계속 진행한다.
- 기존 코어는 `legacy-core` 태그에 있다. 참고용으로 읽을 수 있지만 새 코어에서 import하지 않는다. 복사한 함수의 출처는 DESIGN §2.2에 따라 기록한다.
- 관리형 Agent Run에는 step cap을 두지 않는다. 예산과 무진전 정책은 [DESIGN §7.6](docs/core/design/07-agent.md#76-예산과-무진전)을 따른다.
- 검사 결과는 직접 실행한 원문으로 PR에 남긴다. 실행하지 않은 검사를 통과로 적지 않는다.
- 로컬 바이너리·임시 자료·검증 evidence는 `.theora/` 아래에 둔다. 운영 DB·설정·미정산 상태는 이 개발 작업에서 변경하지 않는다.
