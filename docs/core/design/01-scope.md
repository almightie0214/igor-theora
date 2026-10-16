## 1. 범위

### 1.1 포함

- 단일 바이너리 `cmd/theora` (CLI, foreground 실행). UI·HTTP API 없음.
- provider는 Codex(ChatGPT 계정, Responses API) 하나. 로그인·refresh는 직접 한다 (§8.1).
- 역할은 `implementer`, `reviewer` 둘. 역할 정본은 `roles/implementer/agent.md`, `roles/reviewer/agent.md`이며 Phase 1에서 다시 쓴다.
- Task 병렬 실행(기본 2), 통합 직렬화.
- 실패 정책: attempt 재시도(기본 3회)와 round 상한 `max_fix_rounds`(attempt당 기본 2회. 최초 구현을 포함한 총 round 수로, 기본값은 최초 구현 1회와 수정 1회다), 초과 시 `blocked`. 사람이 `retry`한다.
- 프로세스 재기동 시 진행 중이던 Task는 runs·events·worktree만으로 이어 간다 (§17.2). 복원할 수 없으면 §4.6 reset으로 처음부터 다시 한다.

### 1.2 명시적 단순화 (의도된 것이며 결함이 아니다)

| 기존 코어 | Phase 1 |
| --- | --- |
| checkpoint·resume·late settlement·receipt replay | 별도 checkpoint·정산 상태 없음. 재시작은 기존 runs·events·worktree만으로 이어 가며(§17.2), 복원 실패는 §4.6 reset |
| Maestro conflict repair·Investigation·Conductor | 별도 역할 없음. 텍스트 충돌은 같은 attempt의 round로 푼다(§17.32). 3회째는 attempt 실패 |
| Progress Lease·Context Paging·retrieval | 역할 윈도우의 50%에서 checkpoint compaction과 `read_output` 되찾기 (§17.4). 문자 하드캡의 스텁은 마지막 방어선 (§7.5) |
| 전역 resource reservation·quota group·rotation | 없음. 계정 하나, 동시 Task 수 하나의 숫자 |
| DPAPI 보호 저장·JWKS 서명 검증·refresh rotation fence | 없음. 토큰은 0600 파일 하나. 로그인은 PKCE·device flow로 직접 한다 (§8.1·§17.12). refresh는 엔진 자식만 하므로 프로세스 간 lock이 없다 (§17.11-3) |
| 71개 테이블 | 5개 테이블 (§5. §17.11의 `quota-source`가 7로 올린다) |
| Room·Lane·Design Room·Plugin | 없음 |

Phase 1은 "중단되면 처음부터 다시"를 채택했다. 재작업 비용이 측정된 재시작 경로는 Phase 2 §17.2에서 기존 실행 기록만으로 이어 간다. 정산·그 밖의 자동 복구나 확장점은 추가하지 않는다.

### 1.3 Phase 2 이후로 미루는 것 (§16·§17의 해당 Task 밖에 들어오면 blocking)

§17.5의 Maestro는 세 번째 역할 `maestro`, §17.13의 `briefer`와 §17.35의 `curator`도 예외로 허용한다. (옛 방향 감독은 §17.28, 철회.) provider당 여러 계정과 자동 전환은 §17.14에서 설계했다. conflict 자동 복구, Design Room, 자가개선 Analyst, Plugin, 그 밖의 역할 추가(fixer·conductor)는 여전히 뒤로 미룬다. 등록 프로젝트별 Task 실행 제어는 [task-execution-parallel](../../design/task-execution-parallel.md)의 승인 범위로 포함한다. 각 프로젝트의 시작·종료·자동시작과 출처별 엔진 endpoint를 독립적으로 다루며, 프로젝트 사이 의존·숫자 우선순위·통합 실행 큐는 추가하지 않는다. (통합 브랜치의 upstream push는 §16.7에서 설계했다.)

읽기 전용 운영 UI·사용량 집계·두 번째 provider(Claude·xAI)는 Phase 2 1차로 §16에서 설계했다. 재시작 뒤 이어 가기는 §17.2의 계약을 따른다. compaction·Maestro 감시와 자동 재빌드·재시작은 §17.4·§17.5에서 순서대로 구현한다. 앞 절의 병합 전에는 뒤 절이나 그 확장점을 구현하지 않는다 (§17).

