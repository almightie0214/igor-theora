# Igor Theora Core — Phase 1 재기초 설계서

> **이 문서의 지위.** `core/**`와 `cmd/theora/**`에 대해 이 문서는 유일한 설계 authority다.
> 루트 `AGENTS.md`·`README.md`·`docs/*.md`의 내용이 이 문서와 충돌하면 Phase 1 범위에서는 이 문서가 우선한다.
> 이 문서를 바꾸는 유일한 방법은 이 문서를 수정하는 PR이다. 코드가 이 문서와 다르면 코드가 틀린 것이다.

## 0. 판정과 결정

### 0.1 2026-10-05 main(`1bc7bb6`)의 상태

| 항목 | 측정값 |
| --- | ---: |
| production Go | 99,641줄 / 1,657파일 / 11,490함수 |
| 테스트 Go | 112,543줄 (Windows 전용 33,453줄) |
| 문서 | 25,099줄 / 293파일 |
| 전체 커밋 중 `fix` | 94 / 183 |
| `go test ./...` 실패 (Linux) | 194건, 6개 패키지 |
| 같은 오류 문자열 `Studio command identity conflict`로 실패 | 129건 |
| `TestProcessAndSubsystemImportBoundaries` 위반 | 5건 (Studio→Flow, Studio→Crew 포함) |
| 마지막 PR 병합 이후 main 직접 push | 17커밋 (리뷰 없음) |

구현→gate→리뷰→main 통합 루프가 한 번도 끝까지 닫힌 적이 없다.

### 0.2 결정

기존 실행 코어(Flow·Studio·Bridge·Maestro, 약 9.3만 줄)를 폐기하고, 최소 루프 하나만 수행하는 새 코어를 예산 안에서 다시 세운다.
기존 코드는 import하지 않는다. 필요한 함수만 복사한다 (§2.2).

### 0.3 Phase 1의 유일한 목표

```text
Goal(JSON) 등록
→ 의존이 끝난 Task를 자동 선택
→ Implementer가 Task 전용 worktree에서 구현
→ 구조 gate + 프로젝트 검사(go build/vet/test)
→ 독립 Reviewer가 diff 검토
→ main에 non-force 통합
→ 다음 ready Task 자동 시작
```

완료 조건은 §14. 그 전까지 §1.3의 어떤 것도 구현하지 않는다.

### 0.4 Auto-Relay(`1424e60`)에서 가져온 것과 가져오지 않은 것

뼈대는 같다(Task별 worktree, relay가 커밋·전진, 읽기 전용 리뷰, fix 라운드 상한, 재기동 시 처음부터, 자동 push 없음). 추가로 가져온 것:

| 가져옴 | 출처 | 반영 위치 |
| --- | --- | --- |
| fix는 같은 worker 세션을 이어간다 (`fixer_resume.rs`) | 새 대화 대신 implement 대화에 findings를 이어 붙인다 | §4.3-4·5, §7.2 |
| fixer가 false positive를 근거와 함께 거절하고, 다음 리뷰는 이전 finding의 해결 여부부터 본다 (`packet.rs:106`) | `submit.dispositions`, round≥2 reviewer packet | §7.3, §7.7 |
| 버리기 전 salvage patch (`git::salvage_worktree`) | 실패한 attempt의 diff를 보존하고 다음 attempt의 입력으로 준다 (repair carry) | §4.3 attempt 실패 |
| `touches` write-set으로 겹치는 Task를 동시에 돌리지 않음 (`wave.rs`) | Task JSON의 선택 필드 `touches`, 스케줄링에만 사용 | §4.5, §10 |
| provider 장애는 Task 탓이 아니다 (`circuit_breaker.rs`는 provider 실패만 센다) | `provider_unavailable`은 attempt를 소모하지 않고 engine이 backoff | §4.4 |
| worker가 사람에게 질문하고 멈출 수 있음 (`parked:`) | `ask_user` tool → `needs_input` blocked, `theora task answer` | §4.4, §7.3, §10 |
| 커밋 메시지는 worker의 success 한 줄 (`commits.rs`) | candidate 커밋 제목 = `submit.summary` 첫 줄 | §9 |
| 선언 밖 파일 변경은 경고로 reviewer에게 보임 | `touches` 밖 변경 파일 목록을 reviewer packet에 | §7.7 |

가져오지 않는 것:

| 항목 | Auto-Relay | Phase 1 |
| --- | --- | --- |
| accept 경로의 빌드·테스트 | 없음. `verify_gate`는 라운드 소진 뒤와 3-way merge 뒤에만 (`production.rs:36`) | candidate와 병합 tree에서 항상 (§6) |
| Spill (`spill.rs`) | 라운드 소진 후 HEAD가 빌드·테스트·lint를 통과하면 통합하고, 남은 finding을 sidecar로 넘긴 후속 Task를 새 세션·새 worktree에서 실행. 리뷰가 timeout·usage limit으로 끝나지 못한 경우도 통합(`from_unreviewed_transient`) | 통합하지 않는다. attempt 실패 → 새 attempt가 salvage patch와 findings를 받는다 (§4.3). 새 세션·새 시선이라는 목적은 같다 |
| `TASK_MAX_STEPS = 300` (`recall_policy.rs:54`) | 스텝 상한 | 없음 (§7.6) |
| P0–P3, finding 1개면 `request_changes` | 네 단계 | blocking/minor. minor는 verdict에 무관 |
| markdown 큐, 의존 문법 없음, 학습 메뉴, rotation, staffing | — | DAG로 대체하거나 Phase 2 |

Theora 문서가 Auto-Relay 것으로 적어 온 "30초 연속 무응답 감시"는 Auto-Relay 코드에 없다. 이 설계는 provider idle read 120s만 둔다 (§8.2).

