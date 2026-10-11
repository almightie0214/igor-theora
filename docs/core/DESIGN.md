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

§17.5의 Maestro는 세 번째 역할 `maestro`, §17.13의 `briefer`와 §17.28의 `babysitter`, §17.35의 `curator`도 예외로 허용한다. provider당 여러 계정과 자동 전환은 §17.14에서 설계했다. conflict 자동 복구, Design Room, 자가개선 Analyst, Plugin, 그 밖의 역할 추가(fixer·conductor), 다중 프로젝트 동시 운영은 여전히 뒤로 미룬다. 다중 프로젝트는 하기로 했지만 급하지 않아 나중에 설계한다 (2026-10-07 사용자 결정. §17.11의 화면은 목록 구조로 미리 만든다). (통합 브랜치의 upstream push는 §16.7에서 설계했다.)

읽기 전용 운영 UI·사용량 집계·두 번째 provider(Claude·xAI)는 Phase 2 1차로 §16에서 설계했다. 재시작 뒤 이어 가기는 §17.2의 계약을 따른다. compaction·Maestro 감시와 자동 재빌드·재시작은 §17.4·§17.5에서 순서대로 구현한다. 앞 절의 병합 전에는 뒤 절이나 그 확장점을 구현하지 않는다 (§17).

## 2. 저장소 배치와 의존 규칙

### 2.1 디렉터리

```text
cmd/theora/            CLI와 읽기 전용 UI(§16.1). engine·config·store·graph를 사용하고 실행 조립과 인증에 gitops·codex·claude를, `theora gate`(§16.6)에 gate를 직접 호출한다.
core/config/           설정 파일 로드·검증·기본값. 다른 core 패키지를 import하지 않는다.
core/graph/            Goal·Task·edge 모델, DAG 검증, ready 계산, 상태 전이. 순수 함수. sqlite 금지.
core/store/            SQLite open·schema·쿼리. graph 타입을 저장한다.
core/gitops/           worktree·candidate commit·merge·main 갱신. git CLI를 실행한다. release PR은 gh CLI로 연다 (§17.9).
core/gate/             merge gate(§16.6) 명령 실행과 출력 캡처. 언어를 모른다.
core/codex/            인증 파일·refresh·OAuth PKCE·device 로그인·CLI 버전 조회(§17.12)·bearer 스트리밍 클라이언트·SSE 프레임·OpenAI Responses 프로토콜(Codex·xAI)·System One 판정 클라이언트(§17.35-3). Provider 인터페이스의 구현.
core/claude/           Claude Messages 프로토콜의 인코딩·디코딩 hook과 preset. codex.Client 위에서 동작한다 (§16.4).
core/agent/            tool 집합, 프롬프트 조립, 모델 루프, 예산·무진전 감시.
core/engine/           스케줄러. attempt 수행, 단계 전이, merge 직렬화, 재기동 초기화.
core/briefer/          briefer의 읽기 tool·packet·로그 요약 (§17.43).
core/release/          release 흐름·packet·PR 본문·코멘트·fix Goal 문안 (§17.43·§17.45).
core/policy/           이 문서의 기계적 규칙을 검사하는 테스트만 둔다 (§3.4).
roles/implementer/     구현 역할 계약 agent.md (§12).
roles/reviewer/        독립 리뷰 역할 계약 agent.md (§12).
roles/maestro/         읽기 전용 운영·조율 역할 계약 agent.md (§12, §17.5).
roles/babysitter/      implement run 방향 감독 역할 계약 agent.md (§12, §17.28).
roles/curator/         theora.lessons.md 갱신 역할 계약 agent.md (§12, §17.35-4).
theora.gate.json       이 저장소의 merge gate (§16.6). merge 조건은 `theora gate` exit 0이다.
theora.lessons.md      과거 리뷰에서 반복된 실패 방식의 교훈. implementer instructions 끝에 붙는다 (§17.35-1).
```

패키지 수 상한은 §3.1에 있고, 새 패키지는 설계 절이 경계를 정한 뒤 올린다.

### 2.2 import 규칙 (policy 테스트가 강제)

- `core/**`와 `cmd/theora/**`가 import할 수 있는 것: Go 표준 라이브러리, `modernc.org/sqlite`, `golang.org/x/sys`, `core/**`. `internal/structurecheck`는 import하지 않고 이 저장소의 gate가 binary(`go run ./cmd/structurecheck`)로만 실행한다 (§16.6).
- `internal/**`, `web/**`, 그 밖의 서드파티 모듈은 금지다. 새 의존을 넣으려면 이 문서를 고친다.
- `core/` 내부 허용 방향 (화살표 반대는 금지):

```text
cmd/theora → engine, config, store, graph, gitops, gate, codex, claude, briefer
engine     → graph, store, gitops, gate, codex, agent, config, briefer, release
briefer    → codex, gate, graph, store
release    → agent, gate, gitops, graph, store
agent      → codex, gate   (gate는 `run` tool의 프로세스 실행에만 쓴다)
claude     → codex         (타입·오류·Options·Frames만)
store      → graph
config, graph, gitops, gate, codex → (core 내부 import 없음)
```

- 기존 코드(`internal/**`)는 `git show legacy-core:<path>`로 읽는 참고 자료다. 복사한 함수에는 `// ported from legacy-core:<path>` 주석을 남긴다.

### 2.3 Phase 1 작업 브랜치

- 이 설계 PR은 `main`에 병합한다 (문서만).
- 이후 모든 Phase 1 PR은 `main`에서 만든 장기 브랜치 **`core/p1`** 을 base로 한다. Task 하나가 PR 하나다.
- **main의 기존 코어 수정은 2026-10-05부로 이미 중단됐다.** `core/p1` 진행 중 main에는 이 설계 PR 외의 커밋을 넣지 않는다. 현재 운영 중인 서버는 `legacy-core` 빌드를 계속 쓴다. 병행하면 `core/p1`→`main` 병합이 불가능해진다.
- `P1-T09`(실계정 수용) 완료 후 `core/p1`을 `main`에 non-force 병합한다.
- 폐기 전 main은 태그 `legacy-core`(= `1bc7bb63ab3637c171c07d96e9735d2a40cc8d5e`)로 고정한다.

## 3. 예산 (하드 상한, 초과 시 merge 금지)

### 3.1 코드 규모

| 대상 | 상한 |
| --- | ---: |
| `cmd/theora/**` production logical lines | 7,774 (land-gate-switch: engineLimits의 land_gate 전달 포함 측정 7,774. 이전 상한 7,773. land-console: 착륙 PR 조회의 tool_result에서 URL 읽기 포함 측정 7,773. 이전 상한 7,767. land-console: Goal 착륙 상태·단계·PR/issue 링크, LANDING status·Telegram 착륙 알림 포함 측정 7,767. 이전 상한 7,496. §17.46 settings-reload 포함 측정 7,496. 이전 상한 7,438. §17.47 교차 Goal 의존 포함 측정 7,438. 이전 상한 7,376. §17.44 judge-toggle. 호출마다 토글·키를 읽는 판정, `judge.json`·키 삭제 쓰기, 꺼짐·키 없음 상태 포함 측정 7,376. 이전 상한 7,296. §17.42 judge-key. 설정 화면의 Jev 키 확인·저장(`POST /judge/key`)과 `/api/settings`의 `judge` 포함 측정 7,296. 이전 상한 7,247. §17.39 quota-poll-credits. tick마다 건너뛰는 계정 10분 조회(자격 파일 있는 계정만, 조회 없으면 wake 없음)·`POST /provider/credits`·`/api/settings`의 `credits`·설정 JSON 쓰기 공유 포함 측정 7,247. 이전 상한 7,128. §17.35 curator. 실행 역할 해석과 설정 Curator 카드 포함 측정 7,128. 이전 상한 7,123. §17.39 quota-skip. 사용량 창 건너뛰기·`credits.json` 읽기·즉시 조회·(계정, 모델) 시도 단위·메모리 사본 포함 측정 7,123. 이전 상한 6,940. §17.40 account-profile. Claude·xAI 프로필 조회·캐시·직렬화·취소·월 갱신일 계산 포함 측정 6,940. 이전 상한 6,791. §17.38 merge-gate-view. 병합 tree gate를 merge 행의 `gates`에 접기·카드 단계 merge 포함 측정 6,791. 이전 상한 6,761. §17.35 judge-usage. `theora usage`·콘솔 사용량의 Jev 행·열, 사이드바 Jev 줄 포함 측정 6,761. 이전 상한 6,656. §17.35 relevant-files. judge 키 시작 검사·자격 파일 읽기·클라이언트 전달 포함 측정 6,656. 이전 상한 6,616. §17.34-1 model-windows. 세 provider 카탈로그 보관·병합·조회 전 provider 검증 포함 측정 6,616. 이전 상한 6,586. 설정 모델 목록의 토큰 만료 재조회. 측정 6,586. 이전 상한 6,544. §17.32-5 head-sync. 콘솔 충돌 run 머리줄 포함 측정 6,544. 이전 상한 6,537. §17.33 log-model. 측정 6,537. 이전 상한 6,483. §17.31-4 settings-models. 측정 6,483. 이전 상한 6,360. §17.28-5 babysit-engine. 측정 6,344. 이전 상한 6,320. §17.29 Task 로그 요약·단일 event 본문. 측정 6,320. 이전 상한 6,000. §17.25 Goal 순서·설정 모델 후보 경로. 측정 5,842. 이전 상한 5,848. §17.23 표시 번호와 summary. 측정한 필요 상한; 이전 상한 5,710. §17.21 release 진행 표시의 단계 note·칩·status·Telegram. 측정한 필요 상한; 이전 상한 5,580. §17.15-5 이후 console·provider 페이지의 측정 합계. 이전 상한 5,506. §17.15-5 모델 목록 설정·상속 API, 모델별 event 사용량과 로그 표시. 측정한 필요 상한; 이전 상한 5,412. §17.15-1~5 목록별 context window·시작 검사, 모델 전환·Tried 사용량·reasoning 처리와 관측. 측정한 필요 상한; 이전 상한 5,243. §17.14-4 계정별 설정·한도 API, 로그인 오류 관측과 계정 순서·삭제 쓰기. 측정한 필요 상한; 이전 상한 5,061. §17.14 계정별 한도 새로고침의 직접 계정 조회·파일별 순회. 측정한 필요 상한; 이전 상한 5,039. §17.14-2 같은 요청의 소진·거부 계정 전환과 관측, 늦은 결과의 거부 유지와 cooldown 중 시작. 측정한 필요 상한; 이전 상한 4,914. accounts.state와 CacheKey별 reasoning 처리의 이전 상한 4,762. 계정별 Auth·Client와 요청 순서 선택의 이전 상한 4,734. §17.14-1 계정 로그인·로그아웃. 이전 상한 4,600. §17.11 telegram: 연결·polling·알림·답장·상태와 부모의 UI 시작. console-write는 3,600, console-read는 3,000, Phase 1은 800, §16.1은 1,200, §17.5는 1,500, §17.6-2는 1,700, §17.9는 2,000) |
| `core/**` production logical lines 합계 | 22,290 (land-gate-switch: 설정·착륙 gate 명령 생략·candidate worktree 유지·저장된 skipped의 착륙 완료 포함 측정 22,290. worktree 유지 정정 전 측정 22,287. 이전 상한 22,267. keep-design-file·pr-reentry 통합 후 측정 22,267. 상속된 Design commit 제외 후 upstream 조회를 생략하는 판정 포함, 이전 통합 상한 22,252. pr-reentry: 같은 base/head의 열린 PR 조회·번호 저장 뒤 착륙 재진입 포함 독립 측정 22,119, 이전 상한 22,110. keep-design-file: 운영자 답변에 따른 Goal Design commit 검사·분기점 내용 복원·새 설계 파일 삭제 포함 독립 측정 22,258, 이전 독립 측정 22,243. 이전 상한 22,169 (첫 시도), 원래 상한 22,110. 착륙 재시작 gate 결과 재확인 포함 측정 22,110. 이전 상한 22,068. 설계 담당 승인 2026-10-11. lessons-pairs: 로컬 교훈 쌍·기록 순서·경로 선택·prepare snapshot 포함 측정 22,068. 이전 상한 21,766. land-publish: issue 사본·draft PR·Task review 코멘트·PR 상태 확인과 승인된 번호 저장 메서드 포함 측정 21,766. 이전 상한 21,479. land-tasks: sync attempt의 첫 implement 요청·Task 추가의 영속 기록과 reset 완결 포함 측정 21,479. 이전 상한 21,307. land-tasks: fix·sync Task, 두 부모 diff, findings 전달·review 생략·fix 한도 포함 측정 21,307. 이전 상한 20,919. goal-branch·landed-deps 병합 뒤 측정 20,919. 이전 상한 20,894. landed-deps 분기: Goal 전체의 교차 의존 착륙 대기·GoalDisplay 포함 측정 20,560. 초기 Goal base upstream 부재·조회 오류 거부 포함 측정 20,894. 이전 상한 20,891. OS symlink 권한 없는 checkout의 Git link 경로 거부 포함 측정 20,891. 이전 상한 20,872. Goal 초기 head 완성 뒤 공개·링크 경로 안전 쓰기 포함 측정 20,872. 이전 상한 20,840. Goal 브랜치 생성·Task 경로·push -u 포함 측정 20,840. 이전 상한 20,535. Goal 카드 컬럼·design·AddTask 포함 측정 20,535. 이전 상한 20,407. 시작 시 release 브랜치 upstream이 있을 때만 전진하는 측정 20,407. 이전 상한 20,394. 재빌드 head를 release 브랜치로 두는 판정·전진·revision 파일 포함 측정 20,394. 이전 상한 20,087. §17.46 settings-reload 포함 측정 20,087. 이전 상한 20,000. §17.45 release 흐름 분할 뒤 측정 20,000. 이전 상한 19,883. §17.47 교차 Goal 의존과 §17.43 Task 2 병합 뒤 측정 19,883. 이전 통합 상한 19,732; Task 2 병합 전 교차 의존 측정 19,874. §17.43 Task 2 release 문안·gate Text 분할 뒤 측정 19,732. 이전 상한 19,723. §17.43 Task 1 briefer 분할 뒤 측정 19,723. 이전 상한 19,707. §17.44 judge-toggle. 판정 준비 확인·키 변경 시 401 정지 해제 포함 측정 19,707. 이전 상한 19,663. §17.41 repo-reuse. ref 이름 기억·`WithBranch`·engine 저장소 한 번 열기 포함 측정 19,663. 이전 상한 19,614. §17.35 curator. `roles.curator`·`Choice`·curator Goal 수집·spec·tick 밖 등록·역할 선택 포함, quota-skip 병합 뒤 측정 19,614. 이전 상한 19,052. §17.39 quota-skip. `ErrQuotaReached`·429 헤더 누적·`CreditState`·Claude 모르는 창 포함 측정 19,052. 이전 상한 18,932. §17.35 judge-usage. 다음 자식 시작 시 `judge_unauthorized` 지우기 포함 측정 18,932. 이전 상한 18,918. §17.35 judge-usage. `judge_usage` 기록·합계, 월 상한·401 정지, 상태 코드 구분 포함 측정 18,918. 이전 상한 18,729. §17.35 relevant-files. 판정 클라이언트·base tree 목록·선언 요약·prepare 선택·capture 사용 기록 포함 측정 18,729. 이전 상한 18,146. §17.35 lessons-inject. 교훈 읽기·붙이기 포함 측정 18,146. 이전 상한 18,089. §17.34-1 model-windows. 세 provider 창 파싱 포함 측정 18,089. 이전 상한 18,083. §17.32-5 head-sync. 반복 중단 복원 포함 측정 18,083. 이전 상한 17,740. §17.32-5 conflict-round. staged blob 검사·abort 뒤 표식 제거 포함 측정 17,740. 이전 상한 17,160. §17.31-4 settings-models. 측정 17,160. 이전 상한 17,100. §17.28-5 babysit-engine. 측정 17,098. 이전 상한 16,923. §17.30 끊긴 응답 스트림 재시도. 측정 16,923. 이전 상한 16,901. §17.29 Task별 event 한 개 읽기. 측정 16,901. 이전 상한 16,900. §17.28-5 babysit-agent. 측정 16,881. 이전 상한 16,700. §17.22-2 병합 tree fix round·복원. 측정 16,556. 이전 상한 16,400. §17.22-1 병합 gate 재실행. 측정 16,356. 이전 상한 16,205. §17.23 표시 번호와 summary. 측정한 필요 상한; 이전 상한 16,100. §17.22 attempt 이어받기. 측정 16,035. 이전 상한 16,000) |
| `core/<pkg>` 하나의 production logical lines | 8,150 (lessons-pairs: 로컬 교훈 쌍·경로 선택·prepare snapshot 포함 engine 측정 8,150. 이전 상한 7,848. land-publish Hosting 선언 포함 engine 측정 7,848. 이전 상한 7,846. land-tasks: sync attempt의 첫 implement 요청·Task 추가의 영속 기록 포함 engine 측정 7,846. 이전 상한 7,821. land-tasks 착륙 Task 생성·packet 연결·Maestro 받은편지함 포함 engine 측정 7,821. 이전 상한 7,599. land-flow 착륙 adapter 포함 engine 측정 7,599. 이전 상한 7,589. goal-branch·landed-deps 병합 뒤 engine 측정 7,582; 상한 7,589 유지. landed-deps 분기: scheduler의 Goal 착륙 상태 전달 포함 engine 측정 7,441. Goal 브랜치 생성·Task 경로·push -u 포함 engine 측정 7,589. 이전 상한 7,433. 재빌드 head를 release 브랜치로 두는 판정·전진·revision 파일 포함 engine 측정 7,433. 이전 상한 7,315. §17.46 settings-reload 포함 engine 측정 7,315. 이전 상한 7,235. §17.45 release 흐름 분할 뒤 engine 측정 7,235. 이전 상한 7,705. §17.47 교차 Goal 의존과 §17.43 Task 2 병합 뒤 engine 측정 7,705. 이전 통합 상한 7,692; Task 2 병합 전 교차 의존 측정 7,904. §17.43 Task 2 release 문안·gate Text 분할 뒤 engine 측정 7,692. 이전 상한 7,891. §17.43 Task 1 briefer 분할 뒤 engine 측정 7,891. 이전 상한 8,321. §17.44 judge-toggle. engine 측정 8,321. 이전 상한 8,277. §17.41 repo-reuse. engine 저장소 한 번 열기(`e.repo`) 포함 engine 측정 8,277. 이전 상한 8,261. §17.35 curator. finding 수집·spec 조립·후보 유형 판정·tick 밖 등록·curator 역할 선택 포함 engine 측정 8,261. 이전 상한 7,769. §17.35 judge-usage. 다음 자식 시작 시 `judge_unauthorized` 지우기 포함 engine 측정 7,769. 이전 상한 7,755. §17.35 judge-usage. 판정 사용량 기록·월 상한·401 정지 포함 engine 측정 7,755. 이전 상한 7,660. §17.35 relevant-files. 관련 파일 선택·packet 재조립·tool 사용 기록 포함 engine 측정 7,660. 이전 상한 7,277. §17.35 lessons-inject. 교훈 읽기 포함 engine 측정 7,277. 이전 상한 7,225. §17.32-5 head-sync. 반복 중단 복원 포함 engine 측정 7,225. 이전 상한 6,896. §17.32-5 conflict-round. engine 측정 6,896. 이전 상한 6,500. §17.28-5 babysit-engine. engine 측정 6,452. 이전 상한 6,400. §17.25-2 명령 결과 요약. engine 측정 6,269, console-data 구현 6,304. 이전 상한 6,300. §17.22-2 병합 tree fix round·복원. engine 측정 6,228. 이전 상한 6,100. §17.22-1 병합 gate 재실행. 이전 상한 6,000. §17.22 attempt 이어받기. 측정 5,907. 이전 상한 5,800. §17.13 briefer의 읽기 tool·packet·run을 포함한다. 이전 상한 4,500. Phase 1·2 1차는 3,000, §17.6은 3,500) |
| `core/` 아래 패키지 수 | 12 (§17.43 Task 2. 이전 상한 11. §17.43 Task 1. 이전 상한 10) |
| 파일 logical lines | 400 권장 / 600 하드 |
| 함수 logical lines | 60 권장 / 100 하드 |
| 함수 cyclomatic complexity | 15 |
| 함수 nesting depth | 4 |
| SQLite 테이블 수 | 9 (§17.35 judge-usage `judge_usage`. 이전 상한 8) |
| 서드파티 모듈 | 2 (`modernc.org/sqlite`, `golang.org/x/sys`) |

logical line의 정의와 파일·함수 상한은 기존 `cmd/structurecheck`의 것을 그대로 쓴다. 합계·패키지·테이블 상한은 `core/policy`가 검사한다.

### 3.2 코드 규칙

- **오류는 원인별로 구분한다.** 한 sentinel error를 서로 다른 원인 3곳 이상에서 반환하는 것은 금지다. 호출자가 분기해야 하는 원인은 각각 sentinel 또는 타입을 가지며, 그 밖의 오류는 `fmt.Errorf("<무엇을 하다가>: %w", err)`로 맥락을 붙인다. `ErrConflict`, `ErrUnavailable`, `ErrInternal` 같은 범용 이름은 금지다.
- **상태 전이는 한 곳에서.** Task 상태를 바꾸는 코드는 `core/graph`의 순수 전이 함수와 그것을 적용하는 `core/store`의 한 메서드뿐이다. engine은 전이 함수를 호출할 뿐 상태 문자열을 직접 쓰지 않는다.
- **동시성 원시는 셋뿐.** `sync.Mutex`, `context`, 채널. 전역 변수 상태 금지. goroutine은 engine과 process 출력 drain에서만 만든다. 예외: `theora ui`(§17.11)의 HTTP 서버·SSE·wake 접속 유지·Telegram polling·Telegram 알림 판정·로그인·시작한 엔진의 `Wait`, `theora run` 자식의 한도 새로고침 조회 하나(§17.11-3), `theora run` 부모가 띄운 UI의 `Wait` 하나(§17.11-1).
- **시간은 주입한다.** `time.Now`·`time.Sleep` 직접 호출은 `core/engine`·`core/agent`·`core/briefer`·`core/release`에서 금지이며 `Clock` 인터페이스를 받는다. 테스트는 가짜 시계를 쓴다.
- **플랫폼 분기는 process 종료에만.** `//go:build` 또는 `runtime.GOOS` 분기는 `core/gate/process_*.go`에서 자식 프로세스 그룹 시작·종료에만 허용한다. agent의 `run` tool도 이 코드를 쓴다. 유일한 추가 예외는 `cmd/theora/lock_unix.go`·`lock_windows.go`의 pid 생존 검사(`run.lock`, §17.11의 `parent.pid`·`ui.pid`)다(§10; 표준 라이브러리에 플랫폼 중립 생존 검사가 없다). 그 밖의 production·test 파일에서 금지다. **`_windows_test.go`·`_linux_test.go`는 금지**다. 모든 테스트는 Linux와 Windows 양쪽에서 통과해야 한다.
- **금지 어휘.** 식별자·파일명에 `recover`, `recovery`, `resume`, `settle`, `settlement`, `receipt`, `fence`, `proof`, `replay`, `quarantine`, `preserved`, `legacy`, `compat`, `v1`, `v2`, `manager`, `helper`, `util`, `common`을 쓰지 않는다. 재기동 초기화는 `reset`이라고 부른다.
- **interface는 소비자가 정의한다.** engine이 필요로 하는 `Provider`, `Git`, `Gate`는 engine이 정의하고 각 패키지가 구조체로 만족시킨다. 패키지 간 interface 수출 금지. 예외: `core/codex`의 `Provider`는 agent가 정의한다 (agent→codex 방향 유지). 분할한 흐름 패키지(`core/release`, 뒤의 maestro)가 engine에서 필요로 하는 `Host`는 그 패키지가 정의하고 engine이 어댑터로 만족한다. import는 `engine → <패키지>` 한 방향이다.
- **설정은 한 파일.** `.theora/config/theora.json` 하나. 비밀은 설정이 아니라 자격 파일이다: `<provider>-auth.json`(§17.14의 `<provider>-auth-<n>.json` 포함)과 §17.11의 `telegram.json`·§17.35-3의 `typesafe-auth.json`. 예외로 §17.14의 계정 우선순위 `accounts.json`은 실행 중 바로 적용되는 계정 목록이라 따로 둔다. 같은 이유로 §17.39-2의 provider별 크레딧 사용 설정 `credits.json`과 §17.44의 Jev 켜기·끄기 `judge.json`도 따로 둔다. 환경변수는 `THEORA_LIVE`(라이브 테스트 활성) 하나만 읽는다.
- **로그는 `log/slog` JSON** stderr 하나. 모든 로그 레코드에 `task`(있으면)·`run`(있으면, `runs.id` 정수)·`stage`(있으면) 속성을 붙인다.

### 3.3 테스트 규칙

- 패키지마다 테스트가 있다. `core/codex`·`core/gitops`·`core/gate`·`core/agent`·`core/engine`은 **network 없이** 돈다. 네트워크는 `THEORA_LIVE=1`일 때만, `core/codex`의 live smoke 테스트 하나에서만 쓴다.
- Git 테스트는 임시 디렉터리에 `git init`한 실제 저장소를 쓴다. git을 mock하지 않는다.
- Codex 테스트는 `httptest.Server`와 `core/codex/testdata/*.sse` 고정 fixture를 쓴다.
- engine 테스트는 scripted fake provider로 §4의 **모든 경로**를 end-to-end로 돈다 (목록은 `TASKS.md` P1-T07).
- 전체 `go test ./...`는 `-count=1`(캐시 없이)로 패키지마다 **25분** 안에 끝나야 한다 (`theora.gate.json`의 `-timeout=25m`, §16.6). 이전 목표(Linux 3분, Windows 5분)는 Windows에서 `core/engine` 하나가 단독 641초(2026-10-10, 병렬 테스트 320개, 테스트 합 2,531초)로 넘었고, 상한에 막히면 상한을 올린다는 사용자 규칙에 따라 측정값으로 올린다. 테스트를 빠르게 하는 일은 별도 주제다.
- `t.Skip`은 `THEORA_LIVE` 미설정 때의 live 테스트에서만 허용한다.

### 3.4 `core/policy` 가 기계적으로 검사하는 것

1. §2.2 import 허용 목록과 방향.
2. §3.1의 합계·패키지·`cmd/theora` 줄 수 (go/scanner로 주석·공백 제외 토큰이 있는 줄을 센다).
3. `core/store/schema.sql`의 `CREATE TABLE` 수 ≤ 8.
4. `core/**`에 `_windows_test.go`, `_linux_test.go`, `_darwin_test.go`가 없고, 테스트 파일에 `//go:build`가 없다.
5. §3.2 금지 어휘가 `core/**`·`cmd/theora/**`의 식별자·파일명에 없다 (go/ast 식별자 순회, 문자열 리터럴·주석은 제외, 부분 문자열 일치, 대소문자 무시; universe scope의 builtin `recover`는 제외).
6. `core/engine`·`core/agent`·`core/briefer`·`core/release`에 `time.Now(`·`time.Sleep(` 호출이 없다.
7. `go.mod`의 직접 의존이 `modernc.org/sqlite`, `golang.org/x/sys`의 부분집합이다.

### 3.5 딸린 변경 (사용자 결정 2026-10-11)

Task spec의 변경 허용 경로는 계획한 변경의 목록이다. 구현 중에 드러나는 다음 두 종류는 묻지 않고 고친다. 이전에는 매번 needs_input → Maestro escalate → 운영자 승인을 거쳤다 (2026-10-11까지 implement run의 needs_input 35건 중 약 16건이 이 두 종류였다. G-82 `goal-branch` 한 Task에서만 네 번).

1. **테스트 준비.** 이 Task의 의도된 계약 변경 때문에 실패하는 기존 `_test.go`는 패키지와 관계없이 준비 부분(fixture·setup·테스트 입력·fake 응답)만 고친다. 단언·기대값·timeout은 spec이 그 동작을 바꾸는 경우가 아니면 바꾸지 않고, 테스트를 지우거나 건너뛰지 않는다.
2. **같은 패키지의 production.** 변경 허용 경로에 있는 production 파일과 같은 디렉터리의 production 파일은 다음 때만 고친다. (a) 이 Task의 gate 실패나 review finding의 원인이 그 파일에 있다고 확인했고, 수정이 없으면 실패하는 회귀 테스트를 함께 넣는다. (b) 허용된 변경에 기계적으로 딸린 선언이다 (타입 필드, enum·검증 값, schema 설명 문자열).
3. **제한.** 이 규칙으로 새 공개 API·전역 상태·goroutine·플랫폼 분기·의존성·재시도·오류 무시·fallback을 넣지 않는다 (§3.2는 그대로다). 다른 패키지의 production, 설계 계약을 바꾸는 변경, 운영 데이터는 지금처럼 묻는다.
4. **기록과 판정.** implementer는 submit `summary`의 본문(첫 줄 뒤)에 파일마다 `adjacent 1|2a|2b: <근거>`를 적는다 (reviewer packet의 `# Implementer claims`에는 summary만 실린다. `notes`는 reviewer에게 가지 않는다). reviewer는 허용 경로 밖 파일이 이 근거와 1~3에 맞으면 범위 위반으로 보지 않고, 근거가 없거나 규칙 밖이면 blocking으로 올린다. Maestro는 이 두 종류의 needs_input을 escalate하지 않고 규칙대로 진행하라고 answer한다.
5. **정본.** 규칙 안의 사례는 설계 파일에 따로 적지 않는다. 규칙 밖의 승인만 그 Goal의 설계 파일에 적는다 (Goal 브랜치 뒤에는 `goal update`의 `design`으로, p2-goal-branch 3-1).

## 4. 실행 모델

### 4.1 식별자

- Goal id, Task id는 사용자가 Goal JSON에 적는 slug다: `^[a-z0-9][a-z0-9-]{0,39}$`. Task id는 Goal 안에서 유일하다. 전역 참조는 `goal/task`.
- attempt는 Task 안에서 1부터 증가하는 정수. run의 id는 `runs.id` 정수(§5)이며 run 행을 열 때마다 새로 발급된다. 같은 `(goal, task, attempt, round, stage)` 조합이 여러 run을 가질 수 있다 (재기동 reset, `provider_unavailable`·`provider_rejected`·`needs_input` 뒤의 같은 attempt 재실행, 병합 tree gate). `goal/task/a<attempt>/<stage>[-r<round>]`는 `status`·`log`·로그의 **표시 라벨**이며 식별자가 아니다.

### 4.2 Task 상태

```text
pending  의존 Task 중 done이 아닌 것이 있다
ready    모든 의존이 done이다. 실행 대기
running  attempt 하나가 진행 중이다 (세부 stage는 현재 run이 가진다)
done     merged_commit이 있다
blocked  blocked_reason이 있다. 사람이 `theora task retry`로 ready로 돌린다 (의존이 아직 done이 아니면 pending)
```

전이 표 (이 표에 없는 전이는 금지다):

| from | to | 조건 |
| --- | --- | --- |
| pending | ready | 모든 의존이 done |
| ready | running | engine이 attempt를 시작 (동시 Task 수 < `max_parallel_tasks`) |
| running | done | merge 성공, `refs/heads/<branch>`가 merged_commit |
| running | ready | attempt 실패이고 attempt < `max_attempts`, 또는 재기동 reset |
| running | blocked | attempt 실패이고 attempt = `max_attempts`, 또는 `needs_input` (§4.4; 병합 단계의 `main_checkout_dirty`도 §17.7의 `needs_input`이다) |
| blocked | ready | 사람이 retry이고 모든 의존이 done (attempt 카운터는 0으로 돌아간다), 또는 `needs_input`에 answer (카운터 유지) |
| blocked | pending | 사람이 retry인데 done이 아닌 의존이 있다 (`goal close`로 닫힌 pending Task, §16.7). 카운터는 0 |
| pending·ready·blocked | blocked | 사람이 `theora goal close` (reason `closed: <사유>`, §16.7) |

Goal 상태는 파생값이다: 모든 Task done → `done`, done이 아닌 Task가 모두 `closed: ` reason의 blocked → `closed`(§16.7), blocked가 하나라도 → `blocked`, 그 외 `open`. 저장하지 않고 계산한다.

#### 순수 graph API의 전이 입력과 결과 (P1-T01 보완)

- `Task`와 `TaskRef`는 스케줄링에 필요한 `Touches []string`을 가진다. `TaskRef`는 `GoalID`, `ID`로 식별한다. edge의 `From`은 선행 Task(Goal은 `FromGoal`), `To`는 의존하는 Task(Goal은 `GoalID`)다.
- `Ready`는 검증된 그래프의 pending 또는 ready Task 중 모든 의존이 done인 것을 반환한다 (의존은 다른 Goal의 Task일 수 있다, §17.47). 의존 수, Task id, Goal id 순으로 정렬한다. 상태를 직접 바꾸지 않는다. `Startable`은 이 순서대로 running 및 이미 선택한 Task와 touches가 겹치지 않는 부분집합을 반환한다. 슬롯 수 제한은 engine의 책임이다.
- P1-T01의 기존 일곱 이벤트만으로는 표의 pending→ready를 표현할 수 없으므로 `DependenciesDone` 이벤트를 추가한다. 호출자는 `Ready` 결과에 대해서만 이 이벤트를 보내며, `Event.AllDependenciesDone`으로 조건을 전달한다. `AttemptStarted`의 슬롯 확보와 `AttemptMerged`의 ref 확인도 호출자가 수행한다.
- `Event`는 `Kind`, `Failure`, `Commit`, `Question`, `MaxAttempts`, `AllDependenciesDone`을 가진 값이다. `MaxAttempts`는 `AttemptFailed` 때 필수인 양의 정수다. `Transition`은 기존 `From`, `To`, `Reason`, `Failure` 외에 결과 `Attempt`, `MergedCommit`을 담는다. `Reason`은 결과 blocked_reason이며 ready/running/done이면 빈 값이다. store는 이 결과를 한 메서드에서 적용한다.
- 초기 attempt는 0이다. 최초 `AttemptStarted`만 1로 만든다. 소모되는 실패는 다음 attempt 번호로 증가시키되, 이미 `MaxAttempts`이면 그 번호를 유지하고 blocked로 간다. 재시작·provider 장애·질문은 번호를 유지한다. `Retry`는 0, `Answer`는 기존 번호를 유지한다. `Answer`는 `needs_input: <질문>`으로 blocked된 Task에만 허용한다.
- `needs_input` 실패에는 비어 있지 않은 질문이 필요하며 `Reason`은 `needs_input: <질문>`이다. 나머지 소모 실패로 blocked되면 Reason은 실패 enum 값이다. 알 수 없는 Failure와 빈 merge commit은 거부한다.

이 보완은 P1-T01 산출물에 빠진 전이 조건·결과 전달 계약을 명시한다. 상태 전이 표와 attempt 소모 정책은 그대로다.

### 4.3 attempt 절차

한 attempt는 아래 순서를 정확히 따른다. 각 stage는 `runs` 행 하나다. engine은 호출자가 §11에 따라 기본값을 적용한 `Limits`와 통합 브랜치를 받으며 기본값을 다시 정하지 않는다. 한도 값이 0 이하이거나 브랜치가 비어 있으면 reset에서 작업을 시작하기 전에 거부한다.

1. **prepare** — Goal 브랜치 `goal/<goal>`의 head를 `base_commit`으로 읽는다. 없으면 `project.branch`의 upstream remote를 fetch한 뒤 그 remote-tracking head에서 만든다 (로컬 `project.branch`가 아니다. upstream이 없거나 조회·fetch·remote-tracking head 읽기에 실패하면 prepare 오류이며 Goal ref를 만들지 않는다). 선행 Goal의 `landed_commit`이 그 head의 조상이 아니면 prepare는 `internal_error`다. `goals.design`이 비어 있지 않으면 merge mutex 안에서 integration worktree에 `docs/design/<goal>.md`를 메시지 `Design <goal>`로 그 브랜치의 첫 commit으로 둔다. 비어 있으면 commit을 만들지 않는다. worktree `<project>/.theora/worktrees/<goal>--<task>--a<attempt>`를 브랜치 `theora/<goal>/<task>/a<attempt>`로 만든다.
2. **implement** (`role=implementer`, round 1) — §7의 루프. 모델은 `submit` tool을 호출해야 성공한다. agent가 오류 없이 반환했는데 필수 종료 결과가 없으면 방어적으로 attempt 실패 `no_submit`로 판정한다. 모델이 tool 없는 완료 응답만 연속 두 번 보내는 경우는 §7.2대로 `no_progress`이며 attempt를 소모한다. `TestE2ENoSubmitFailsAttempt`는 실제 완료 응답으로 이 실패를 검증하고, provider가 최종 실패 enum을 직접 주입하지 않는다.
3. **capture** — worktree에서 `git add -A && git commit`. `.gitignore`를 존중한다. round 1에서 변경이 없으면 attempt 실패 `empty_candidate`. 이어받은 attempt의 round 1은 예외다: 변경이 없고 worktree HEAD가 base와 다르면 그 HEAD가 candidate다 (§17.22-4). 같으면 `empty_candidate`다. fix round(round ≥ 2)에서 변경이 없으면 직전 `candidate_commit`을 그대로 쓰고 다음 단계로 간다 (§16.7). 결과가 `candidate_commit`. `MERGE_HEAD`가 있으면 빈 status에도 부모 둘인 commit을 만든다. 커밋 전 cached diff의 삭제되지 않은 모든 경로에서 표식의 세 줄 짝을 검사하며, 남으면 capture를 `conflict_unresolved`로 닫고 같은 대화의 충돌 round를 연다 (§17.32-1). 커밋 직후 gate 전에 통합 head가 base와 다르면 capture run에 `capture_sync` note를 먼저 쓰고 그 head를 Task worktree에 병합한다 (§17.32-2). 깨끗하면 result의 `synced{base,candidate}`로 base·candidate를 갱신하고 최종 tree를 gate·review한다. 충돌이면 그 capture run을 `merge_conflict` + `continue.kind:conflict`로 닫고 바로 round+1 implement를 연다.
4. **gate** (`role=gate`) — §6을 worktree에서 실행. 실패하면 **fix round**: round+1, 같은 worktree, **같은 implementer 대화를 이어서**(이전 round의 `items` 뒤에 gate 출력을 담은 user message를 붙인다) → 2로. round가 `max_fix_rounds`를 넘으면 attempt 실패 `gate_failed`.
   - `max_fix_rounds`는 최초 구현을 포함한 보통 round 수의 상한이다. 기본값 2는 최초 구현 1회와 수정 1회다. 충돌 round는 여기에 세지 않고 attempt당 2회까지이며, 재시작 뒤에는 run 행에서 다시 센다 (§17.32-1). 이 절의 round 상한 비교는 모두 보통 round 수로 한다.
   - round 메시지·reviewer packet·다음 attempt의 packet에 넣는 gate 출력은 UTF-8 경계를 지키며 표시문을 포함해 64 KiB로 제한한다. 초과분은 끝을 자르고 `[truncated N bytes]`로 버린 바이트 수를 표시한다. 원본 출력(§6의 캡처 상한 적용)은 해당 gate run의 명령별 `tool_result` events에만 저장한다. run result에는 명령별 argv·exit code·출력 잘림 여부, 해당 events 참조, 통과 여부와 이 제한된 출력 요약을 기록한다. 명령별 `output_event`는 해당 run의 `tool_result`를 seq 순으로 나열한 1부터 시작하는 순번이다. §5의 "출력 경로"는 파일을 중복 생성하지 않고 이 run의 events 참조로 구현한다.
5. **review** (`role=reviewer`) — §7의 루프, read-only tool, 입력에 `base_commit..candidate_commit` diff. `submit_review`로 끝난다. `changes_requested`면 fix round: 같은 implementer 대화에 findings를 붙여 이어 간다. implementer는 각 finding을 고치거나 **근거를 적어 거절**하고 `submit.dispositions`로 보고한다 → 2로. 다음 review는 새 reviewer 대화이되 packet에 이전 findings와 dispositions가 들어가며, 그 해결 여부를 먼저 판정한다. round 초과 시 attempt 실패 `review_rejected`. `pass`면 6으로.
6. **merge** — engine 전역 merge mutex 안에서:
   1. Goal 브랜치 `goal/<goal>` head를 다시 읽는다. `base_commit`과 같으면 fast-forward 후보다. capture sync 뒤 head가 그대로면 이미 이 round에서 candidate의 gate를 통과했으므로 6-2의 병합 tree gate run은 열지 않는다.
   2. 다르면 integration worktree(`<project>/.theora/worktrees/integration`, detached)를 새 head로 checkout하고 `git merge --no-ff --no-commit <candidate>` 를 시도한다. conflict면 abort 전에 충돌 파일 목록을 읽고 `git merge --abort`한다. attempt의 충돌 round가 2 미만이면 merge run을 `merge_conflict` + `continue.kind:conflict`로 닫고 같은 대화의 round+1 implement 안에서 Task worktree에 head를 병합해 표식을 남긴다 (§17.32-1). 세 번째는 attempt 실패 `merge_conflict`다. 깨끗하면 commit하고 **gate를 병합 tree에서 다시 실행**한다 (review는 다시 하지 않는다). 이 gate는 `merge` run이 열린 채로 그 안에서 열고 닫는 **별도의 `gate` run**이며 `worktree`에 integration worktree 경로를 적는다. gate가 실패하면 §17.22-1의 조건(실패 패키지가 모두 후보 diff 밖)에서 같은 merge run 안에서 한 번 다시 실행하고, 그래도 실패하면 round가 `max_fix_rounds`보다 작을 때 attempt를 소모하지 않고 Task worktree를 병합 tree로 옮겨 같은 attempt의 fix round로 간다 (§17.22-2). round 상한이면 attempt 실패 `merged_gate_failed`.
   3. Goal 브랜치 갱신은 그 브랜치를 체크아웃하지 않으므로 항상 `update-ref` CAS다. 아래 주 checkout 판정은 `project.branch`에만 적용한다. 사용자의 주 checkout(`git worktree list`에서 `<branch>`를 체크아웃한 worktree)을 판정한다.
      - **체크아웃되어 있지 않음:** `git update-ref refs/heads/<branch> <new> <expected_old>` 로 CAS 갱신한다.
      - **체크아웃되어 있음:** 그 worktree에서 `git merge --ff-only <new>`를 실행한다. 실행 직전 head가 `expected_old`가 아니면 실행하지 않는다. 깨끗한지 미리 보지 않는다: git은 사용자의 수정 파일과 병합이 바꾸는 파일이 겹칠 때만 거부한다.
      - **ff-only가 거부됐고 head가 여전히 `expected_old`임:** `main_checkout_dirty`다 (git은 추적 파일의 수정뿐 아니라 untracked 파일이 덮어써질 때도 거부한다). 기다리지 않고 §17.7대로 사용자에게 묻는다 (`needs_input`, attempt 유지). 거부됐고 head가 움직였으면 6-4다.
   4. CAS 실패 또는 ff-only 실패(그 사이 head 이동)면 6-1로 최대 3회 돌아간다. 최초 시도와 재시도 3회를 합쳐 총 4회 시도하며, 네 번째 실패 시 attempt 실패 `merge_raced`다. 갱신 성공이 `merged_commit` 적용의 확인이며, 그 뒤 사용자가 head를 전진시켜도 이미 성공한 병합을 실패로 바꾸지 않는다.
   5. 6-1부터 6-4의 반복(CAS 재시도)은 모두 **같은 `merge` run 안**이다. 한 attempt의 step 6 진입 한 번이 `merge` run 하나다. 반복마다 새로 실행하는 병합 tree gate만 6-2의 별도 `gate` run으로 기록한다.
7. **done** — `merged_commit` 기록, Task worktree 삭제, 의존 Task들의 pending→ready 재계산. 병합 뒤 worktree 삭제가 실패해도 Task는 `done`과 적용된 `merged_commit`을 기록한다. 정리 오류는 호출자에게 반환하고 engine 실행을 종료한다. 소유 worktree가 남은 상태를 숨기거나 같은 candidate를 다시 병합하지 않으며, 사용자가 정리 오류를 해결한 뒤 engine을 다시 실행한다.

attempt 실패 시 (충돌 round·소모하지 않는 실패는 제외):
0. Task worktree에 `MERGE_HEAD`가 있으면 salvage 전에 `git merge --abort`한다. 실패 run result의 `after_abort`에 `continue.previous_base`와 `previous_candidate`를 기록하며 base·마지막 commit의 복원과 이어받기 판정은 이 값을 우선한다 (§17.32-1).
1. salvage: worktree의 `base_commit` 대비 diff(untracked 포함, §9)를 `<project>/.theora/salvage/<goal>--<task>--a<attempt>.patch`에 쓴다. salvage는 보조 자료다.
2. worktree·브랜치·작업 출력을 지우지 않는다 (§17.22-3). 다음 attempt의 prepare가 이어받을 수 있는지 먼저 판정하고, 이어받지 않을 때만 지운다 (§17.22-4). `provider_unavailable`·`provider_rejected`는 attempt 실패가 아니며 같은 attempt를 잇는다 (§17.16).
3. `tasks.attempt+1`, 상태 `ready`.
4. 다음 attempt의 `# Previous attempt`(§7.7)에 실패 종류, 마지막 `submit.summary`, salvage patch(최대 200 KiB), `gate_failed`면 마지막 gate 출력, `review_rejected`면 마지막 findings를 넣는다. patch는 입력일 뿐 자동 적용하지 않는다.
   - salvage patch가 없거나 읽을 수 없으면 `task`·원본 `run`·`stage` 속성이 있는 WARN을 남기고 patch만 빈 값으로 전달한다. 이 선택적 힌트의 부재는 prepare 실패나 attempt 소모 사유가 아니다.

### 4.4 run 실패 종류 (문자열 enum, 이 목록 밖의 값 금지)

`no_submit`, `empty_candidate`, `gate_failed`, `review_rejected`, `merge_conflict`, `conflict_unresolved`, `merged_gate_failed`, `merge_raced`, `budget_exhausted`, `compaction_failed`, `no_progress`, `provider_unavailable`, `provider_rejected`, `tool_denied`, `needs_input`, `interrupted`, `internal_error`, `release_failed`.

attempt를 **소모하지 않는** 것: `interrupted`(재기동 reset), `provider_unavailable`, `provider_rejected`, `needs_input`, `continue`가 있는 `merge_conflict`·`conflict_unresolved`(같은 attempt의 충돌 round, §17.32-1), 그리고 보통 round 수가 `max_fix_rounds`보다 작을 때의 `merged_gate_failed`(같은 attempt의 fix round, §17.22-2). provider 장애는 Task의 결함이 아니고, 질문은 실패가 아니다. 나머지는 소모한다 (`release_failed`는 release run과 p2-goal-branch의 land run에 쓰이며 attempt 개념 밖이다). 소모해도 worktree는 지우지 않고 다음 attempt가 이어받을지 판정한다 (§17.22-3·4).

- `provider_unavailable`: Task는 `ready`로 돌아가고 engine은 **새 attempt 시작을 `provider_backoff`만큼 멈춘다** (초기 1m, 연속 발생마다 2배, 최대 30m; 성공한 모델 응답이 있으면 초기화). 진행 중인 다른 attempt는 계속한다. worktree·브랜치·작업 출력은 남고, backoff가 풀리면 같은 attempt를 §17.16으로 잇는다.
- `provider_rejected`(인증 실패 포함): §8.1의 로그인 안내 뒤 auth 파일이 바뀔 때까지 새 attempt를 시작하지 않는다. worktree·브랜치·작업 출력은 남고, 대기가 풀리면 같은 attempt를 §17.16으로 잇는다. 로그인 안 됨·refresh 실패·그 밖의 400·401·403·404·다른 code의 failed 응답만 여기 남는다. SSE `server_is_overloaded`·`server_error`와 HTTP 400 `model is not supported`는 `provider_unavailable`다 (§8.2, §17.19-1).
- `budget_exhausted`: 토큰·시간·입력 상한 초과뿐 아니라 provider의 컨텍스트 초과도 포함한다. Codex의 HTTP 200 SSE `response.failed`에 `error.code`가 `context_length_exceeded`인 경우와 Claude의 HTTP 400 본문에 `prompt is too long`이 있는 경우다. attempt를 소모하며 인증 관측·admission 정지를 하지 않는다 (다른 Task는 계속).
- `compaction_failed`: §17.4의 planner·delta schema·checkpoint 상한·축약 결과 검증 실패. 재시도나 조용한 절삭 없이 run을 실패시키고, 다른 run 실패처럼 attempt를 소모하고 salvage를 저장한다. delta 요청의 provider 오류는 `provider_unavailable`·`provider_rejected` 등 기존 요청 분류를 따른다.
- `needs_input`: implementer가 `ask_user`를 호출했다. Task는 `blocked`, `blocked_reason`은 `needs_input: <질문>`. 사용자가 `theora task answer <goal>/<task> <답>`을 주면 `ready`가 되고 attempt 카운터는 그대로다. implement의 `needs_input`은 worktree·브랜치·작업 출력을 지우지 않고, 답을 받은 뒤 같은 attempt·round의 implement를 §17.2 복원으로 잇는다 (답이 RoundMessage다, §17.22-9). 잇지 못하면 prepare(§17.22-4의 이어받기 판정)부터 하고 packet에 `# Operator answer`가 들어간다.
  - 답은 가장 최근 `needs_input`으로 닫힌 run(implement 또는 merge, §17.7-4)에 `note` event로 append한 뒤 `Answer` 전이를 적용한다. payload는 `{"operator_answer":{"Question":"<질문>","Answer":"<답>"}}`이며 키 대소문자를 그대로 지킨다. 같은 run에 답이 여러 개면 마지막 event를 사용한다.
- `main_checkout_dirty`: 병합 6-3에서 사용자의 주 checkout이 ff-only를 막았다. §17.7의 `needs_input`이며 attempt는 유지한다. merge run은 `needs_input`으로 닫고 result의 `reason`에 `main_checkout_dirty`를 적는다.
- `release_failed`: p2-goal-branch의 land run에도 쓰인다. §17.9의 release run에서 gh 호출 또는 0단계의 git push·fetch가 실패했다 (인증 만료, 네트워크, remote 직접 push, 병합 거부). Task 상태·attempt와 무관하다 (Task는 이미 `done`이다). 재시도 루프 없이 다음 release 조건에서 다시 한다.

이 경로의 P1-T07 완료 조건 테스트 이름은 `TestE2EAskUserBlocksAndAnswerContinues`다. `TASKS.md` 7d의 `TestE2EAskUserBlocksAndAnswerResumes` 표기는 §3.2의 금지 식별자 규칙과 충돌하므로 이 이름으로 정정한다. 질문·답변 전달과 attempt 유지라는 검증 내용은 같다.

### 4.5 동시성

- `max_parallel_tasks`(기본 2)개의 attempt가 동시에 진행된다. 같은 Task의 attempt는 동시에 둘일 수 없다.
- `touches` 배제: Task의 `touches`(경로 접두 목록)가 `running`인 Task의 `touches`와 겹치면 시작하지 않는다. 겹침 = `/`로 정규화·소문자화한 접두 일치. `touches`가 없는 Task는 혼자만 실행한다(다른 running이 없을 때 시작, 실행 중에는 다른 Task가 시작하지 않음). 쓰기를 막지는 않는다. 밖의 변경은 reviewer packet에 표시된다(§7.7).
- merge(§4.3-6)는 전역 mutex로 직렬화한다. gate·implement·review는 Task 간 병렬이다.
- engine은 tick(§17.8의 wake 신호 또는 `tick_interval`, 기본 60s)마다: reset 필요 여부 → 완료 결과 수집 → 통합 head 확인·재빌드(§17.5, auth pause 중에도 확인)·교체 판정(§17.10) → ready 계산 → Maestro 시작 조건 확인(§17.5, attempt 슬롯 밖에서 한 번에 하나) → release 시작 조건 확인(§17.9, 슬롯 밖에서 한 번에 하나) → 빈 슬롯만큼 attempt 시작. Maestro의 store Actions 결과는 다음 tick에 읽는다.
- Ctrl+C: 진행 중 모델 요청과 자식 프로세스를 취소하고(`SIGKILL`/`TerminateProcess` 프로세스 그룹) 열린 run을 `interrupted`로 닫은 뒤 종료한다. 종료 대기 상한 30s.

### 4.6 재기동 reset

`theora run` 시작 시 단 한 번: `status=running`인 모든 Task의 열린 run 전부(merge 중이면 `merge` run과 그 안의 `gate` run)를 먼저 `interrupted`로 닫고 §17.2의 재진입을 판정한다. 이어 가는 Task는 reset 전이 없이 `running`으로 남고 기존 worktree·브랜치를 쓴다. reset 대상은 상태를 `ready`로 바꾸며 attempt는 증가시키지 않는다. worktree·브랜치는 지우지 않고 다음 prepare의 이어받기 판정에 맡긴다 (§17.22-3·4). 복원 실패는 task·attempt·사유를 WARN으로 남기고 그 Task만 reset한다. integration worktree는 항상 삭제하고 다시 만든다.

## 5. 저장소 (SQLite)

파일: `<project>/.theora/data/core.sqlite3`. `PRAGMA journal_mode=WAL; foreign_keys=ON; busy_timeout=5000`. 연결은 하나(`SetMaxOpenConns(1)`). schema는 `core/store/schema.sql`에 두고 open 시 멱등 적용한다 (`CREATE TABLE IF NOT EXISTS`). migration은 없다. 예외는 다섯이다. 첫째: `runs.cached_input_tokens`(§16.2)는 open 시 `PRAGMA table_info(runs)`에 없으면 `ALTER TABLE runs ADD COLUMN cached_input_tokens INTEGER NOT NULL DEFAULT 0`으로 추가한다. 여러 프로세스(`run`·`ui`)가 동시에 열어 `duplicate column name`이 나면 이미 추가된 것이므로 성공으로 본다. 둘째 예외: `runs.stage` CHECK에 stage를 더한다 (`maestro` §17.5, `release` §17.9, `brief` §17.13, `watch` §17.28). open 시 `sqlite_master`의 `runs` 정의의 CHECK stage 목록에 코드의 stage 목록 중 빠진 값이 있으면 (부분집합 검사. 옛 바이너리가 새 stage를 다시 빼지 않는다) `PRAGMA foreign_keys=OFF` → 트랜잭션(`runs_next`를 새 정의로 생성, `INSERT … SELECT * FROM runs`, `DROP TABLE runs`, `ALTER TABLE runs_next RENAME TO runs`, 기존 인덱스 재생성) → `foreign_keys=ON`으로 한 번 재구성한다. 행·id·events 참조와 AUTOINCREMENT의 다음 id를 유지하며, §16.2에서 컬럼이 뒤에 추가되어 순서가 달라도 이름에 맞춰 복사한다. 동시 open 충돌 뒤 다시 읽어 코드의 stage 목록이 모두 있으면 성공으로 본다. 재구성 SQL은 `schema.sql`이 아니라 `core/store`의 Go 문자열 상수다 (§3.4-3은 `schema.sql`의 `CREATE TABLE`만 센다). 셋째는 `goals.summary`·`goals.seq`·`tasks.seq` (§17.23)다. open 시 `PRAGMA table_info`에 없으면 `ALTER TABLE goals ADD COLUMN summary TEXT NOT NULL DEFAULT ''`, `ALTER TABLE goals ADD COLUMN seq INTEGER`, `ALTER TABLE tasks ADD COLUMN seq INTEGER`를 실행하며 `duplicate column name`은 성공으로 본다. 다른 읽기 전에 쓰기 lock을 잡은 `BEGIN IMMEDIATE` 트랜잭션 하나에서 `seq IS NULL` 행을 현재 최댓값 뒤부터 Goal은 `(created_at, rowid)`, Task는 `(Goal seq, created_at, rowid)` 순으로 채우고 `CREATE UNIQUE INDEX IF NOT EXISTS goals_seq ON goals(seq)`·`tasks_seq ON tasks(seq)`를 만든다 (채움과 이 인덱스는 `schema.sql` 밖). 번호는 지우거나 다시 쓰지 않는다. 넷째는 `task_edges.from_goal`(§17.47)이다: open 시 `PRAGMA table_info(task_edges)`에 `from_goal`이 없으면 둘째 예외와 같은 재구성(`task_edges_next`에 `from_goal=goal_id`로 복사 → DROP → RENAME, `foreign_keys=OFF` 안에서)을 하고, 동시 open 충돌 뒤 다시 읽어 컬럼이 있으면 성공으로 본다. 다섯째는 `goals.design`·`goals.issue`·`goals.pr`·`goals.landed_commit`(p2-goal-branch 3-1)이다. open 시 `PRAGMA table_info(goals)`에 없으면 `ALTER TABLE goals ADD COLUMN design TEXT NOT NULL DEFAULT ''`, `ALTER TABLE goals ADD COLUMN issue INTEGER NOT NULL DEFAULT 0`, `ALTER TABLE goals ADD COLUMN pr INTEGER NOT NULL DEFAULT 0`, `ALTER TABLE goals ADD COLUMN landed_commit TEXT NOT NULL DEFAULT ''`를 실행하며 `duplicate column name`은 성공으로 본다. 그 밖의 schema 변경은 사용자가 DB 파일을 지운다 (Phase 1 데이터는 모두 Git에 있는 결과로 재현 가능하다). 인덱스는 예외가 아니라 테이블과 같은 멱등 적용이다: `schema.sql`의 `CREATE INDEX IF NOT EXISTS`로 `runs(goal_id, task_id)`와 `events(run_id, kind)` 둘을 둔다 (2026-10-06 관측: events 957MB·22,893행에서 `status`의 Maestro 조회(§17.5 상태 표시)가 Task마다 events를 훑어 2.99초였고 `/status`가 UI 첫 화면을 몇 초 비웠다. 두 인덱스로 0.01초 미만. [p2-second-evidence](acceptance/p2-second-evidence.md) 4). §3.4-3은 `CREATE TABLE`만 세므로 영향이 없다.

```sql
CREATE TABLE IF NOT EXISTS goals (
  id TEXT PRIMARY KEY, title TEXT NOT NULL, spec TEXT NOT NULL,
  summary TEXT NOT NULL DEFAULT '',
  design TEXT NOT NULL DEFAULT '',
  issue INTEGER NOT NULL DEFAULT 0,
  pr INTEGER NOT NULL DEFAULT 0,
  landed_commit TEXT NOT NULL DEFAULT '',
  seq INTEGER,
  created_at TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS tasks (
  goal_id TEXT NOT NULL REFERENCES goals(id), id TEXT NOT NULL,
  title TEXT NOT NULL, spec TEXT NOT NULL,
  touches TEXT NOT NULL DEFAULT '[]',
  status TEXT NOT NULL CHECK (status IN ('pending','ready','running','done','blocked')),
  attempt INTEGER NOT NULL DEFAULT 0,
  blocked_reason TEXT, merged_commit TEXT,
  seq INTEGER,
  created_at TEXT NOT NULL, updated_at TEXT NOT NULL,
  PRIMARY KEY (goal_id, id));
CREATE TABLE IF NOT EXISTS task_edges (
  goal_id TEXT NOT NULL, from_goal TEXT NOT NULL, from_task TEXT NOT NULL, to_task TEXT NOT NULL,
  PRIMARY KEY (goal_id, from_goal, from_task, to_task),
  FOREIGN KEY (from_goal, from_task) REFERENCES tasks(goal_id, id),
  FOREIGN KEY (goal_id, to_task) REFERENCES tasks(goal_id, id));
CREATE TABLE IF NOT EXISTS runs (
  id INTEGER PRIMARY KEY AUTOINCREMENT, goal_id TEXT NOT NULL, task_id TEXT NOT NULL,
  attempt INTEGER NOT NULL, round INTEGER NOT NULL,
  stage TEXT NOT NULL CHECK (stage IN ('prepare','implement','capture','gate','review','merge','maestro','release','brief','watch','land','curate')),
  status TEXT NOT NULL CHECK (status IN ('running','succeeded','failed','interrupted')),
  failure TEXT, started_at TEXT NOT NULL, finished_at TEXT,
  worktree TEXT, base_commit TEXT, candidate_commit TEXT, merged_commit TEXT,
  input_tokens INTEGER NOT NULL DEFAULT 0, output_tokens INTEGER NOT NULL DEFAULT 0,
  cached_input_tokens INTEGER NOT NULL DEFAULT 0,
  result TEXT,
  FOREIGN KEY (goal_id, task_id) REFERENCES tasks(goal_id, id));
CREATE TABLE IF NOT EXISTS events (
  seq INTEGER PRIMARY KEY AUTOINCREMENT, run_id INTEGER NOT NULL REFERENCES runs(id),
  at TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('model_request','model_response','tool_call','tool_result','note')),
  payload TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS quotas (
  provider TEXT PRIMARY KEY, observed_at TEXT,
  plan TEXT NOT NULL DEFAULT '', credits TEXT NOT NULL DEFAULT '',
  windows TEXT NOT NULL DEFAULT '[]', error TEXT NOT NULL DEFAULT '', error_at TEXT,
  credit_state TEXT NOT NULL DEFAULT '');
CREATE TABLE IF NOT EXISTS telegram_messages (
  key TEXT PRIMARY KEY, chat_id INTEGER NOT NULL, message_id INTEGER NOT NULL,
  goal_id TEXT, task_id TEXT, sent_at TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS briefings (
  id INTEGER PRIMARY KEY AUTOINCREMENT, chat_id INTEGER NOT NULL, message_id INTEGER NOT NULL,
  text TEXT NOT NULL, created_at TEXT NOT NULL, run_id INTEGER, answer TEXT,
  answered_at TEXT, sent_at TEXT, error TEXT NOT NULL DEFAULT '', UNIQUE (chat_id, message_id));
CREATE TABLE IF NOT EXISTS judge_usage (
  id INTEGER PRIMARY KEY AUTOINCREMENT, at TEXT NOT NULL,
  purpose TEXT NOT NULL CHECK (purpose IN ('relevant_files','curator')),
  goal_id TEXT NOT NULL, task_id TEXT NOT NULL, run_id INTEGER, model TEXT NOT NULL,
  requests INTEGER NOT NULL, input_tokens INTEGER NOT NULL, output_tokens INTEGER NOT NULL,
  error TEXT NOT NULL DEFAULT '');
```

- `judge_usage`는 판정 요청(§17.35-3)마다 한 행이다: 관련 파일 고르기는 prepare run 하나에 한 행(`run_id`는 그 prepare run), curator 후보 유형은 등록하는 Goal 하나에 한 행이다. 실패한 요청도 `error`와 함께 쓰고, 이번 달(UTC)의 입력 토큰 합이 `judge.monthly_usd_cap` 판정과 사용량 표시의 근거다.
- `events`는 append-only다. UPDATE·DELETE 금지(§17.6-2의 기존 요청 행 변환만 예외). 모델 요청은 §17.6-1의 참조 형식(`Keep`·`Append`, 첫 요청·변경 때의 `Instructions`·`Tools`)으로 넣고, 응답 원문(JSON)과 tool 호출·결과(출력은 §7.4 상한으로 잘라서)는 그대로 넣는다. 이것이 Phase 1의 유일한 실행 증거다.
- `tasks.touches`는 §4.5의 경로 접두 목록을 JSON 배열로 저장한다. 생략된 목록은 `[]`이며 Task를 다시 읽을 때도 유지한다. 이 컬럼이 없으면 등록 후 스케줄링에 필요한 `graph.Task.Touches`가 소실된다.
- `runs`에는 `(goal_id, task_id, attempt, round, stage)` 유일 제약을 두지 않는다 (§4.1). "가장 최근 run"은 `id`가 가장 큰 행이다. 시각 문자열로 순서를 정하지 않는다 (가짜 시계에서 같은 값이 나온다).
- `result`는 stage별 JSON: implement=`submit` 인자, review=`submit_review` 인자, gate=명령별 exit code와 출력 경로, merge=`{"heads_tried":[..],"expected_old":..,"new":..}` (6-5의 반복마다 읽은 head를 `heads_tried`에 쌓는다).
- 시각은 RFC3339 UTC 문자열.
- salvage patch는 DB가 아니라 `.theora/salvage/`의 파일이다 (크기 때문). 그 경로는 실패한 attempt의 마지막 run `result`에 기록한다.

## 6. Gate

gate 명령의 정의는 대상 프로젝트에 커밋된 `theora.gate.json`이다 (§16.6). 각 명령을 대상 tree(worktree 또는 integration worktree)를 cwd로, gate 파일의 `timeout`(기본 30m) 안에 순서대로 실행한다. 하나라도 exit≠0이면 gate 실패이며 **남은 명령은 실행하지 않는다**. 각 명령의 stdout·stderr는 각각 1 MiB까지 캡처하고 잘렸음을 표시한다. 출력은 `events`에 `tool_result`로 넣는다. 파일로 쓰지 않는다.

환경변수: `PATH`, `HOME`, `USERPROFILE`, `SystemRoot`, `LocalAppData`, `TEMP`, `TMP`, `TMPDIR`, `GOPATH`, `GOCACHE`, `GOMODCACHE`, `GOFLAGS`, `GOTOOLCHAIN`, `GOPROXY`, `HTTPS_PROXY`, `HTTP_PROXY`, `NO_PROXY`, `SSL_CERT_FILE`만 상속한다. 그 밖은 전달하지 않는다 (`LocalAppData`는 Windows go build cache 기본 경로 유도용). 자식은 프로세스 그룹(Unix `Setpgid`, Windows Job object 또는 `CREATE_NEW_PROCESS_GROUP`+tree kill)으로 시작하고 timeout·취소 시 그룹 전체를 종료한다.

## 7. Agent 루프

### 7.1 Provider 인터페이스

데이터 타입(`Request`, `Item`, `Response`, `Usage`)은 `core/codex`가 정의하고 import 없이 쓸 수 있게 둔다.
interface는 소비자인 `core/agent`가 정의하며 `codex.Client`가 구조적으로 만족한다. 테스트의 fake provider도 같은 interface를 만족한다.

```go
// core/agent
type Provider interface {
    // 한 번의 Responses API 호출. items는 지금까지의 전체 대화(입력)다. 스트림을 끝까지 읽고 돌려준다.
    Complete(ctx context.Context, req Request) (Response, error)
}
type Request struct { Model, Effort, Instructions string; Items []Item; Tools []ToolSpec }
type Item struct { Kind string /* message|function_call|function_call_output */; Role, Text, CallID, Name, Arguments, Output string }
type Response struct { Items []Item; Usage Usage; Status string /* completed|incomplete|failed */; Error string }
type Usage struct { Input, Output, CachedInput int }
```

### 7.2 루프

```text
items = prior가 있으면 그 items + [this round 메시지], 없으면 [task packet(user message)]
loop:
  if 예산 초과(§7.6) → run 실패 budget_exhausted
  implement run의 미결 방향 점검(§17.28-2)을 동기로 실행; nudge는 # Direction check user message 추가 (compaction 전)
  resp = provider.Complete(instructions=role agent.md + tool 설명, items, tools)
  items += resp.Items
  usage 누적, events에 기록
  if resp.Status == failed → provider_rejected (server_is_overloaded·server_error는 §8.2에서 재시도 뒤 provider_unavailable. context_length_exceeded는 budget_exhausted) ; incomplete(길이 초과) → 마지막 assistant message를 버리고 "출력을 나눠서 tool을 호출하라"는 user message 추가, 1회만 허용 후 provider_rejected
  calls = resp.Items 중 function_call
  if calls 없음 → "submit 또는 tool을 호출하라" user message 추가 (연속 2회면 no_progress)
  for call in calls (순서대로, 병렬 없음):
     if call.Name == submit/ask_user → 미결 방향 점검(§17.28-2); nudge면 tool_error 출력과 # Direction check를 붙이고 다음 요청 (뒤의 call 무시)
     if call.Name == submit/submit_review/ask_user/ok/nudge → 인자 검증 후 run 종료 (ask_user는 needs_input), 뒤의 call은 무시
     out = tool 실행 (§7.3) ; items += function_call_output(out)
  무진전 검사(§7.6)
```

스텝 수 상한은 없다. 매 요청은 전체 `items`를 보낸다 (stateless, `store:false`).

원래 응답은 `model_response` event에 그대로 남긴다. 다음 요청에 재사용하는 대화에서는 종료 tool 뒤에 무시한 `function_call`과 incomplete 응답에서 실행하지 않은 `function_call`을 제외한다. 실행하지 않은 호출을 응답 없는 상태로 provider에 되돌려 보내지 않는다. incomplete 때 마지막 assistant message를 버리는 범위도 그 응답 안으로 한정한다.

### 7.3 Tool

모든 경로 인자는 worktree 상대 경로다. 절대 경로, `..` 포함, symlink를 거쳐 worktree 밖으로 나가는 경로, `.git/`·`.theora/` 아래는 `tool_denied`로 거부하고 모델에게 거부 이유를 돌려준다 (run은 계속된다). 같은 run에서 `tool_denied`가 10회 누적되면 run 실패 `tool_denied`.

경로 경계 테스트는 실제 디렉터리 링크를 만든다. `os.Symlink`가 권한 부족으로 실패하는 Windows 환경에서는 junction 생성으로 같은 탈출 경계를 검사한다. 이 fixture 생성의 capability fallback만 §3.2의 플랫폼 분기 금지 예외이며, 런타임 경로 검증에는 플랫폼 분기를 추가하지 않는다.

| tool | 역할 | 인자 | 동작 |
| --- | --- | --- | --- |
| `read_file` | 둘 다 | `path`, `offset?`, `limit?` (줄 단위, limit 기본 200, 최대 2000) | 첫 줄에 `<path>: <전체 줄 수> lines, showing <a>-<b>`, 이어 줄 번호 붙여 반환. 표시할 줄이 없으면 범위 `0-0`. 바이너리(NUL 포함)면 거부 |
| `read_output` | 둘 다 | `call_id`, `offset?`, `limit?` (줄 단위, limit 기본 200, 최대 2000) | 같은 Task의 모든 run에서 `tool_result` 원문을 찾아 `read_file`처럼 머리줄과 줄 번호를 붙여 반환 (§17.4). 모르는 `call_id`는 tool 오류 |
| `list_dir` | 둘 다 | `path` | 1단계 항목, 디렉터리는 `/` 접미 |
| `search` | 둘 다 | `pattern`(Go regexp), `path?`, `glob?`, `max?`(기본 200) | 파일:줄:내용. `.gitignore`·`.git` 제외 |
| `write_file` | implementer | `path`, `content` | 생성·덮어쓰기. 상위 디렉터리 생성 |
| `edit_file` | implementer | `path`, `old`, `new` | `old`가 정확히 1회 등장할 때만 치환. 0회·2회 이상이면 거부 |
| `delete_file` | implementer | `path` | 파일만 삭제 |
| `run` | implementer | `argv` | `config.tools.run_allow`의 접두 argv와 일치할 때만 실행 (기본 `["go"]`, `["git","status"]`, `["git","diff"]`, `["git","log"]`). cwd=worktree, timeout 15m, stdout+stderr 합쳐 64 KiB, 마지막 `[exit N]` 줄은 잘림과 무관하게 보존 |
| `diff` | reviewer | 없음 | `git diff <base>..<candidate>` 전체. 512 KiB 초과분은 잘라내고 표시 |
| `submit` | implementer | `summary`(필수, 첫 줄 ≤72자), `tests_run`(문자열 배열), `dispositions?`: `[{finding: <index>, action ∈ {fixed,rejected}, reason}]` (fix round에서 findings가 있었으면 **필수**, 모든 finding에 하나씩), `notes?` | run 성공 |
| `ask_user` | implementer | `question`(필수, ≤2,000자), `context?` | spec이 모순되거나 결정이 사용자의 것일 때만. run 종료 `needs_input` |
| `submit_review` | reviewer | `verdict` ∈ {`pass`,`changes_requested`}, `findings`: `[{severity ∈ {blocking,minor}, file, line?, summary, reason}]`, `summary` | `changes_requested`는 blocking finding이 1개 이상일 때만 유효. 불일치면 거부하고 다시 요구 |

reviewer는 `run`이 없다. 테스트 실행은 gate의 책임이다 (`AGENTS.md`·Issue #466과 같은 결정).

### 7.4 출력 상한

tool 결과는 64 KiB(`run`·`search`·`read_file` 공통). `diff`는 512 KiB. `run`·`search`는 초과 시 표시문을 제외한 보존 바이트를 머리 1/4 + 꼬리 3/4로 나누고 잘린 자리에 `[truncated N bytes]`를 넣는다. UTF-8 문자 경계를 지키므로 보존량은 소폭 줄 수 있다. `read_file`·`diff`는 지금처럼 끝을 잘라내고 `[truncated N bytes]`를 붙인다. events에는 잘린 결과를 저장한다.

`run`은 §6의 gate 프로세스 실행기를 사용한다. gate가 stdout·stderr 각 1 MiB에서 이미 잘랐다면 버린 전체 바이트 수는 알 수 없으므로 `[truncated at least N bytes]`로 확인 가능한 하한을 표시한다. 최종 tool 결과는 표시문을 포함해 64 KiB 이하다. 그 외 출력은 정확한 잘린 바이트 수를 표시한다. `run`은 `[exit N]` 줄(과 오류 줄)을 먼저 확보하고 그 앞의 출력만 자른다. attempt worktree가 있으면 잘림과 별개로 실행기가 준 stdout·stderr를 합친 전체 출력(stream당 1 MiB 상한까지)을 `.theora/outputs/<goal>--<task>--a<attempt>/<call_id>.txt`에 쓴다 (§17.6-3). 파일을 쓴 잘린 결과는 표시문 안에 `; full output: read_output "<call_id>"`를 덧붙이며 이 안내도 64 KiB에 포함한다. `read_output`은 파일이 있으면 그 전체 출력에서 줄 단위 offset·limit으로 읽고, 없으면 events의 잘린 결과를 읽는다. 파일 쓰기가 실패하면 결과는 그대로 두고 WARN 한 번만 남긴다.

### 7.5 입력 상한과 축약

compaction 전까지 `items`는 append-only다 (§17.4). 요청 직전 직전 응답의 `Usage.Input` 또는 `inputChars / 2.4`가 역할의 `context_tokens` 50% 이상이면 checkpoint compaction을 한 번 실행한다. 같은 응답 관측은 다시 arm하지 않으며 delta 응답의 Input은 트리거가 아니다. packet·보호 group과 유지 suffix는 그대로 두고, 제거한 group으로 만든 delta와 기계 필드를 merge한 `# Checkpoint`를 packet 바로 뒤에 넣는다. low-water 25%, checkpoint 상한 5%, 환산 2.4는 고정 상수다. compaction 실패는 `compaction_failed`이며 계속 진행하지 않는다.

그 뒤 `items`의 총 문자 수가 역할별 문자 상한(`context_tokens × 2.4`, §17.1)을 넘을 때만 마지막 방어선으로 가장 오래된 `function_call_output`부터 그 `Output`을 `[elided: N bytes of <tool> output; <args 머리 80자>; read_output "<call_id>"]`로 바꾼다. 상한 아래로 내려올 때까지 반복한다. message 항목과 `function_call`은 바꾸지 않는다. 기존 항목 변경은 compaction과 이 예외 경로뿐이다. 그래도 넘으면 run 실패 `budget_exhausted`.

### 7.6 예산과 무진전

- `max_total_tokens`(기본 1,000,000, run당 `Input − CachedInput + Output` 누적: 캐시에서 읽지 않은 입력과 출력. §17.15의 provider·모델·계정 전환 뒤 첫 응답은 비캐시 입력을 제외하고 출력만 더하며, 전환 전 failed 시도의 `Tried` 사용량은 예산에는 더하지 않는다 (usage는 모두 전액). 캐시 적중이 입력의 90% 이상이라 전체 입력으로 세면 작은 Task도 끊긴다, 2026-10-06 P2 운영 관측)과 `max_run_duration`(기본 2h). 둘 중 하나라도 넘으면 `budget_exhausted`.
- 재시작 뒤 이어 가는 implement run의 한도는 같은 attempt·round의 앞선 implement run들이 쓴 토큰·시간을 뺀 값이다 (§17.2). provider 실패 뒤 같은 attempt를 잇는 run도 같다 (§17.16). 이어 간 run의 첫 응답 비캐시 입력은 재독 비용이므로 예산에서 제외하되 usage는 전액 기록한다. 남은 한도가 0 이하면 새 run을 즉시 `budget_exhausted`로 닫는다.
- compaction delta 요청과 compaction 뒤 첫 응답의 비캐시 입력도 재독 비용이므로 예산에서 제외한다 (§17.4). 출력은 모두 더하고 events·runs의 usage는 전액 기록한다. §17.2 예산 이월도 delta 요청·응답을 구분해 같은 제외를 적용한다. 대화 복원은 delta 요청을 대화 snapshot으로 사용하지 않는다 (다음 본 요청 전 중단되면 직전 본 대화를 쓴다).
- 무진전: 직전 `no_progress_window`(기본 4)개의 tool 호출이 이름·인자 모두 동일하면 "같은 호출을 반복하고 있다. 다른 접근을 하거나 submit하라"는 user message를 1회 넣는다. 그 뒤 다시 같은 조건이면 `no_progress`.
- 스텝 수·tool 호출 수로는 실패시키지 않는다.

### 7.7 프롬프트 조립

- `instructions` = `roles/<role>/agent.md` 전문 + 고정 tool 사용 안내(코드에 상수). implementer는 그 뒤에 빈 줄과 attempt의 prepare base에 커밋된 `theora.lessons.md`의 첫 줄을 뺀 본문을 붙인다 (있고 형식이 맞을 때, §17.35-1). agent.md는 `config.project.role_contracts`(기본: Theora checkout의 `roles/`)에서 매 run마다 읽는다. 4,000자 미만이면 거부(계약 파일 손상 방지), 64 KiB 초과면 거부.
- 첫 user message(task packet), 이 순서와 제목으로:
  1. `# Goal` title, spec
  2. `# Task` id, title, spec, 의존 Task들의 title·merged_commit
  3. `# Repository` base_commit, 통합 브랜치, gate 명령, `run_allow`
  4. `# Relevant files` (judge가 켜진 새 implement 대화의 round 1만, §17.35-2) 후보 상위 10개의 경로와 선언 머리. 본문 없이 prepare base에서 고른다.
  5. `# Previous attempt` (있으면) failure, 이전 summary, salvage patch, 마지막 gate 출력 또는 findings. 이어받은 worktree의 새 대화(§17.22-5)는 salvage 본문 대신 `Inherited worktree: yes (HEAD <12자>, base <12자>)`를 넣는다. findings 머리줄은 `Last findings (reference only; not findings of this round. If this round's RoundMessage has no "# Findings" section, submit.dispositions is []):`이고 목록은 `n. <json>`이다. 이것은 이번 round의 `# Findings`가 아니다
  6. `# Operator answer` (있으면) 질문과 답
  7. `# Finish` "작업이 끝나면 `submit`을 호출한다. 결정이 사용자의 것이면 `ask_user`" / reviewer는 `submit_review`
- fix round는 새 packet이 아니라 같은 대화에 붙는 **round 메시지**다: `# Round <n>` 제목 아래 gate 출력 또는 findings(번호 붙임), 그리고 "각 finding을 고치거나 근거를 적어 거절하고 `submit.dispositions`에 전부 보고하라".
- implement run의 방향 점검(§17.28-2)이 text를 돌려주면 다음 요청 전에 user message `# Direction check` + 빈 줄 + text를 붙인다. finding이 아니며 `dispositions`에 넣지 않고 무진전 판정을 초기화하지 않는다.
- reviewer packet의 `# Repository`에는 `base..candidate` diff 통계(`git diff --stat`), gate 결과 요약, 그리고 `touches` 밖에서 바뀐 파일 목록(있으면 `# Changes outside declared touches`)이 추가된다. implementer의 `submit` summary는 **`# Implementer claims`** 제목으로 넣되 "검증 대상이지 사실이 아니다"를 명시한다. round≥2에는 `# Prior findings` 아래 이전 findings와 dispositions를 번호 그대로 넣고 "해결 여부를 먼저 판정하라. 거절 사유가 타당하면 닫고, 아니면 같은 번호로 다시 올려라. 새 finding은 blocking만 올린다"를 붙인다.

## 8. Codex 클라이언트

### 8.1 인증 (자체 OAuth PKCE)

외부 CLI나 그 설정 파일에 의존하지 않는다. 이후 provider도 같다.

**저장.** `<project>/.theora/config/codex-auth.json` (0600, temp+rename 원자 교체): `{"access_token","refresh_token","id_token","account_id","expires_at"}`. 토큰 값은 로그·events·오류 문자열·stdout에 절대 넣지 않는다.

**로그인 (`theora login`).**

1. PKCE: `code_verifier` 32바이트 난수 base64url, `code_challenge` = base64url(SHA-256(verifier)), `state` 32바이트 난수 base64url.
2. `127.0.0.1:1455`에 HTTP 리스너를 연다 (redirect URI가 provider에 등록된 고정값이므로 포트는 고정이다. 사용 중이면 "1455 포트를 쓰는 프로세스를 종료하라"로 실패, exit 1). 리스너는 `/auth/callback`만 받고 다른 경로는 404.
3. 아래 URL을 stdout에 출력한다 (브라우저 자동 실행은 하지 않는다 — 플랫폼 분기 금지):
   `https://auth.openai.com/oauth/authorize?response_type=code&client_id=app_EMoamEEZ73f0CkXaXp7hrann&redirect_uri=http%3A%2F%2Flocalhost%3A1455%2Fauth%2Fcallback&scope=openid+profile+email+offline_access+api.connectors.read+api.connectors.invoke&code_challenge=<c>&code_challenge_method=S256&state=<s>&id_token_add_organizations=true&codex_cli_simplified_flow=true&originator=codex_cli_rs`
4. callback에서 `state` 불일치·`error` 파라미터·`code` 부재는 각각 구분된 오류로 실패한다. 성공 시 `POST https://auth.openai.com/oauth/token`, `application/x-www-form-urlencoded`: `grant_type=authorization_code&code=<code>&redirect_uri=http://localhost:1455/auth/callback&client_id=app_EMoamEEZ73f0CkXaXp7hrann&code_verifier=<v>`. 응답 JSON `access_token`, `refresh_token`, `id_token`, `expires_in`.
5. `account_id` = `id_token`(없으면 `access_token`) JWT payload의 `https://api.openai.com/auth`.`chatgpt_account_id`. 서명은 검증하지 않는다 (값 추출만). 비어 있으면 로그인 실패 `account_id_missing`.
6. 파일 저장 후 브라우저에는 "로그인 완료, 이 창을 닫으세요" 한 줄 HTML을 돌려주고 리스너를 닫는다. 전체 제한 시간 5분.
7. 위 파라미터는 `legacy-core:internal/studio/codex_profile.go`, `codex_exchange.go`, `codex_acquisition.go`와 igor-sir `src/bootstrap/codex-oauth.ts`에서 동일하게 확인된 값이다. 실제 provider가 거부하면 **설계를 고치고 PR에 응답 원문(토큰 제외)을 근거로 적는다.**
   - `originator`, `id_token_add_organizations`, `codex_cli_simplified_flow`는 OAuth 표준이 아니라 Codex CLI 전용 힌트다. 같은 `client_id`를 쓰므로 같은 집합을 보낸다. 빼는 실험은 하지 않는다.

**refresh.** 만료(`expires_at` 60s 전) 또는 응답 401 시 **1회**: `POST https://auth.openai.com/oauth/token`, JSON `{"grant_type":"refresh_token","client_id":"app_EMoamEEZ73f0CkXaXp7hrann","refresh_token":...}`. 성공 시 파일 교체. 실패 시 run 실패 `provider_rejected`이고 engine은 **새 attempt를 시작하지 않고** `theora login`을 안내하며 tick을 계속한다 (auth 파일 mtime이 바뀌면 재개).

**`theora logout`.** 파일을 삭제한다. provider 쪽 revoke는 하지 않는다.

### 8.2 요청

- `POST https://chatgpt.com/backend-api/codex/responses`
- 헤더: `Authorization: Bearer <access>`, `ChatGPT-Account-ID: <account_id>`, `Content-Type: application/json`, `Accept: text/event-stream`, `OpenAI-Beta: responses=experimental`, `Originator: codex_cli_rs`, `User-Agent: codex_cli_rs`, `session_id: <CacheKey>` (빈 CacheKey는 run id).
- 본문: `{"model","instructions","input":[items],"tools":[{"type":"function","name","description","parameters","strict":false}],"tool_choice":"auto","parallel_tool_calls":true,"prompt_cache_key":<CacheKey>,"reasoning":{"effort":<effort>,"summary":"auto"},"store":false,"stream":true,"include":["reasoning.encrypted_content"]}`.
  - `agent.Spec.CacheKey`를 `codex.Request.CacheKey`로 전달한다. engine이 `<goal>/<task>/a<attempt>/implementer` 또는 `<goal>/<task>/a<attempt>/reviewer`로 채워 같은 attempt·역할의 모든 round·재시작 뒤 이어 간 run에서 같은 값을 쓴다. 헤더 `session_id`와 본문 `prompt_cache_key`는 같은 값이며 CacheKey가 비면 둘 다 RunID다. xAI도 본문 `prompt_cache_key`와 `parallel_tool_calls:true`를 보낸다.
  - `service_tier`는 `roles.<role>.service_tier`가 빈 값·`"default"` 이외일 때만 본문에 넣는다. 빈 값과 `"default"`는 모두 fast 끔이며 키 자체를 생략한다. `"default"`는 OpenAI API의 표준 등급 이름이지만 Codex 백엔드 수용 여부는 확인하지 않았으므로 보내지 않는다. `"priority"` 등 그 밖의 값은 그대로 보내며 xAI 본문에는 넣지 않는다.
  - `Request.OutputSchema`가 비어 있지 않으면 `"text":{"format":{"type":"json_schema","name":"output","schema":<OutputSchema>,"strict":true}}`를 더한다 (xAI도 같다. §17.17).
  - Item 변환: message → `{"type":"message","role","content":[{"type":"input_text"|"output_text","text"}]}`, function_call → `{"type":"function_call","call_id","name","arguments"}`, function_call_output → `{"type":"function_call_output","call_id","output"}`. assistant가 돌려준 `reasoning` item은 `encrypted_content`와 함께 그대로 다음 요청에 되돌려 보낸다 (Item.Kind=`reasoning`, 원문 JSON 보존).
- HTTP client: timeout 없음 대신 `ctx` 취소, 응답 헤더 대기 60s, idle read 120s, redirect 금지, 프록시는 환경(`http.ProxyFromEnvironment`) 사용.
- SSE: `event:`/`data:` 줄 파싱. 처리 이벤트: `response.output_item.done`(item 수집), `response.completed`(usage: `input_tokens`, `output_tokens`, `input_tokens_details.cached_tokens`), `response.failed`(error.code와 error.message를 각각 Response.ErrorCode·Error에 저장), `response.incomplete`. `event:`가 없으면 data의 `type`으로 이벤트를 판정한다. 그 밖의 이벤트는 무시한다. completed·failed·incomplete 종료 이벤트 없이 스트림이 끝나거나 읽기 오류로 끊기면 `ErrStreamBroken`(Unwrap은 `ErrProviderUnavailable`)이며 아래 재시도 뒤에만 `provider_unavailable`로 끝낸다 (§17.30). HTTP 200의 failed 응답 중 `error.code == context_length_exceeded`는 agent loop가 `budget_exhausted`로 분류하며 engine은 인증 실패로 관측하거나 admission을 멈추지 않는다. `error.code`가 `server_is_overloaded` 또는 `server_error`면 아래 408·5xx와 같은 재시도 루프로 같은 본문을 다시 보내고, 한도에 닿으면 그 응답의 Status·Items·Usage를 버린 빈 `Response`와 `ErrProviderUnavailable`(문구에 code와 scrub한 message)이다. 다른 failed 응답은 `provider_rejected`다.
- 재시도: 연결 실패·408·429·5xx와 SSE failed `server_is_overloaded`·`server_error`, 열린 스트림의 끊김 `ErrStreamBroken`은 같은 본문을 2,4,8,16,32s 지수 백오프로 최대 5회 다시 보낸다. 끊긴 스트림은 부분 items·usage를 버리고 INFO `model stream broken; retrying`(run, try, delay, scrub한 cause)을 남긴다. ctx 취소는 재시도 없이 ctx 오류다 (§17.30). 끊긴 스트림을 제외하고 `Retry-After`가 있으면 그 값(최대 120s). 그 뒤 마지막 실패가 429면 `ErrAccountExhausted{Until: zero}`(Unwrap은 `provider_unavailable`), 408·5xx·연결 실패·과부하 failed·끊긴 스트림이면 `provider_unavailable`(끊긴 스트림의 최종 오류는 `ErrStreamBroken`을 감싸지 않는다). 400·401(refresh 뒤)·403·404는 `provider_rejected`이며 재시도하지 않는다. 예외: HTTP 400 본문에 `model is not supported`가 있으면 `ErrModelUnsupported{Status, Body}`(Body는 scrub한 본문, Unwrap은 `ErrProviderUnavailable`, `ErrProviderRejected` 아님)이며 재시도하지 않는다. 429는 본문을 64KiB까지 읽어 `Options.Limit`에 넘긴다. hook이 오류를 주면 재시도 없이 그 오류로 끝나고, hook이 없거나 nil을 주면 백오프를 유지한다(판정은 §17.14-3). 오류 본문은 기존 비밀 제거 경로를 쓴다. 429 응답의 `x-codex-*`/`x-ratelimit-*` 헤더는 INFO 로그로 남긴다.
- 요청·응답 원문은 토큰을 제외하고 events에 저장한다.

### 8.3 모델 설정

`config.roles.<role>`은 provider·model·effort object 또는 우선순위 배열(§17.15-1)이며 기본값은 `{"provider":"codex","model":"gpt-6.1-sol","effort":"high"}` 길이 1 목록이다. 항목마다 자기 effort·service_tier를 전달하고 소진·거부일 때 다음 항목으로 같은 요청을 보낸다. 코드는 값을 검증하지 않고 전달한다. provider가 모델을 거부하면 `provider_rejected`이며, 상태 코드와 오류 본문(토큰 제외)을 해당 run의 `note` event(`{"provider_error":"<메시지>"}`)와 WARN 로그에 남긴다. roles·limits·tools는 실행 중에도 다시 읽어 다음 run부터 쓴다 (§17.46).

`roles.<role>.service_tier`는 선택 문자열이며 기본값은 빈 값(미전송)이다. **fast 끔 = default**: 명시해서 끌 때는 `"service_tier":"default"`로 설정한다. 기존 파일의 명시적 빈 문자열 `""`도 같은 뜻이다. 둘 다 provider 요청에서는 키를 생략하며 모든 provider에 허용한다. 그 밖의 값은 Codex 역할에만 허용하고, 값 자체를 검증하거나 변환하지 않고 그대로 전달하며 잘못된 값은 provider가 400으로 거부한다. **fast = priority**: Fast 등급을 쓰려면 `"service_tier":"priority"`로 설정한다 (`"fast"`를 보내는 것이 아니다).

**관측 (2026-10-06 운영 세션, `gpt-6.1-sol`, effort high).** Codex 카탈로그의 해당 모델은 `service_tiers [{"id":"priority","name":"Fast","description":"2x speed, increased usage"}]`를 제공했다. Responses 본문 `"service_tier":"priority"`는 `completed`였으며 출력 약 800토큰에 14.7s·18.8s, 미지정은 24.8s·32.7s였다. `"service_tier":"fast"`는 HTTP 400 `{"detail":"Unsupported service_tier: fast"}`로 거부됐다. 응답의 `service_tier` 표시는 priority 지정과 미지정 모두 `"default"`였으므로 그 표시만으로 요청 등급의 적용 여부를 판단하지 않는다. 사용자는 Codex 구독 기간 안에 `gpt-6.1-sol` high를 Fast 등급으로 쓰기로 결정했다.

## 9. Git 규칙 (`core/gitops`)

- 시작 시 `git --version`으로 PATH의 git을 찾고 2.36 미만이면 거부한다. worktree 경로를 NUL 구분으로 읽는 `worktree list --porcelain -z`가 2.36부터 지원되기 때문이다.
- 모든 git 호출은 `git -C <dir> -c core.hooksPath=<빈 임시 디렉터리> -c commit.gpgsign=false -c advice.detachedHead=false ...`로 하고 환경에 `GIT_TERMINAL_PROMPT=0`, `GIT_CONFIG_NOSYSTEM=1`을 둔다. `--force`, `reset --hard`, `clean`, `push`는 어떤 경로에도 없다 (policy 테스트가 `core/gitops` 문자열 리터럴에서 검사한다).
- 부모 프로세스의 `GIT_*` 환경변수는 제거하고 위 두 변수 및 호출에 필요한 `GIT_INDEX_FILE`만 설정한다. 상속된 저장소·index·config 지정이 명시한 작업 대상과 보호 설정을 바꾸지 못하게 한다.
- 프로젝트 저장소 요건: `rev-parse --show-toplevel`이 config 경로와 같고(물리 경로 비교), bare가 아니며, 통합 브랜치가 존재한다.
- worktree 생성: `git worktree add -b <branch> <path> <base_commit>`. 삭제: `git worktree remove --force <path>`(이건 Theora 소유 worktree에만, 그리고 `--force`의 유일한 허용 지점이다) + `git branch -D <branch>`(Theora가 만든 `theora/` 접두 브랜치에만). policy 테스트의 `--force` 금지는 이 한 호출을 명시적 예외로 둔다.
- 생성 전에 `.theora/worktrees/<name>.owner`를 배타적으로 만들고 task 브랜치명(detached integration은 빈 문자열)을 기록한다. Git 생성 실패 시에도 남겨 재기동 정리에 사용하며, 정리는 이 기록과 Git 등록의 일치(또는 등록·경로 부재)를 확인한 뒤 수행한다. worktree와 소유 브랜치를 모두 제거한 뒤 기록을 지운다.
- capture: `git add -A` → `git -c user.name="Theora Implementer" -c user.email="theora@local" commit -q -F -` 메시지 = `<submit.summary 첫 줄, 72자 초과면 자르고 …>` + 빈 줄 + `Task: <goal>/<task>` + `Attempt: <n>` + `Round: <r>`. `git add -A` 뒤 engine은 cached diff의 삭제되지 않은 경로의 staged blob에서 세 줄 짝의 충돌 표식을 검사한다 (symlink는 링크 문자열만, gitlink는 제외; worktree 밖 대상은 읽지 않는다). 남으면 커밋 없이 `conflict_unresolved` round로 간다 (§17.32-1). 커밋 전 `git status --porcelain`이 비어 있고 `MERGE_HEAD`도 없으면 `empty_candidate`다. `MERGE_HEAD`가 있으면 tree가 직전 candidate와 같아도 부모 둘인 commit을 만든다. fix round의 capture는 같은 브랜치에 새 커밋을 쌓는다(amend 금지). candidate_commit은 마지막 커밋이다.
- salvage: 실패한 worktree에서 임시 index(`GIT_INDEX_FILE`)에 `add -A` 한 뒤 `diff --cached <base_commit>`을 patch 파일로 쓴다. worktree의 실제 index는 건드리지 않는다.
- 소유 Task worktree에서만 (§17.22): `git merge --ff-only <M>`(병합 tree로 옮기기), carry commit(capture와 같은 신원, 메시지 `theora carry <goal>/<task> a<n>`), `git merge --no-ff --no-edit <head>`와 `git merge --abort`(이어받기와 §17.32의 충돌 round; 충돌 round는 표식과 `MERGE_HEAD`를 남긴다), `git diff --name-only --diff-filter=U`·`git diff --name-only --cached`(충돌 파일·표식 검사), `git --literal-pathspecs ls-files --stage -z -- <path>`·`git cat-file -s <object>`·`git cat-file blob <object>`(staged 내용·종류 검사), `git --literal-pathspecs restore --source=HEAD --staged --worktree -- <path>`(abort 뒤 표식이 남은 변경 파일만 버리기), `git log --oneline <from>..<to>` 50줄(충돌 메시지), `git rev-parse --verify MERGE_HEAD`(진행 중 병합 판정), `git branch -m <theora/…> <theora/…>`, `git worktree move <소유 경로> <소유 경로>`(`--force` 없이). `reset --hard`는 여전히 없다.
- 통합 브랜치 갱신은 §4.3-6의 순서만 허용된다. `update-ref`에는 항상 `<expected_old>`를 준다.
- `FastForwardCheckout(ctx, path, commit, expectedOld)`는 §4.3-6-3의 실행 직전 head 비교를 위해 `expectedOld`를 필수로 받는다. Task 목록의 세 인자 표기는 이 비교 입력을 누락했으므로 이 계약을 따른다. 불일치는 `ErrBranchMoved{Actual}`로 반환한다.
- 사용자 주 checkout 판정: `git worktree list --porcelain -z`에서 `branch refs/heads/<branch>`인 worktree. 깨끗함 = `git status --porcelain --untracked-files=no`가 빈 출력.
- Windows 경로 길이: worktree 경로가 200자를 넘으면 시작 시 거부한다.

## 10. CLI (`cmd/theora`)

```text
theora init [--project <dir>] [--branch main]   .theora/config/theora.json 생성 (있으면 거부). theora.gate.json이 없으면 초안을 쓴다 (§16.6)
theora login [--provider codex|claude|xai]      codex(기본)는 §8.1 PKCE 로그인. claude는 PKCE, xai는 device flow 직접 로그인 (§17.12). URL을 stdout에 쓰고 xai는 코드도 쓴다. 이미 연결돼 있어도 다음 계정을 추가한다 (§17.14-1). --account는 받지 않는다
theora logout [--provider codex|claude|xai] [--account <key>]  그 계정의 인증 파일을 지우고 목록에서 뺀다. --account 기본값은 <provider>. 표시 파일은 남긴다 (§17.14-1)
theora goal add <goal.json>                     Goal과 Task를 등록 (id 중복이면 거부, 부분 등록 없음)
theora run                                      foreground 감독 부모. 자식이 재기동 reset 후 tick 루프 (§17.5)
theora status [goal]                            Goal/Task 표: NO(G-n·T-n), id, status, attempt, 현재 stage, blocked_reason, merged_commit. 끝에 RELEASE·MAESTRO 절 (§17.9·§17.5)
theora log <goal>/<task> [--attempt n] [--run <id>] [--raw]   events를 시간순 텍스트로. <id>는 runs.id 정수. 각 run 머리에 id와 표시 라벨(§4.1)을 함께 적는다. --raw는 JSON 원문
theora events compact [--project <path>]         기존 model_request를 run 단위로 검증·참조 형식 변환 후 VACUUM (§17.6-2)
theora task retry <goal>/<task>                 blocked → ready, 의존이 남았으면 pending (attempt 0부터)
theora task answer <goal>/<task> <text>         needs_input blocked → ready (attempt 유지). 답은 다음 attempt packet에 들어간다
theora task tell <goal>/<task> <text>           최신 run에 사람의 operator_message note. 상태 전이 없이 Maestro에게 지시 (§17.5)
theora goal update <goal.json>                  등록된 Goal과 그 Task의 title·spec을 고친다 (§16.7)
theora goal close <goal> <reason>               done이 아닌 Task를 `closed: <reason>`으로 닫는다 (§16.7)
theora usage [goal]                             Goal별(인자 없음) 또는 그 Goal의 Task별 토큰 집계 표 (§16.2)
theora ui                                       127.0.0.1:7470에 운영 콘솔과 Telegram (§16.1·§17.11). 엔진과 별개 프로세스. Ctrl+C로 종료
theora ui stop                                  떠 있는 UI를 끝낸다 (POST /ui/stop. 연결은 됐는데 응답이 없거나 2xx 뒤에도 살아 있으면 ui.pid kill. 연결 거부·2xx 아닌 응답이면 kill 없이 exit 1. §17.11-1)
theora gate                                     현재 tree에서 theora.gate.json을 엔진과 같은 코드로 실행. exit 0 = merge 조건 통과 (§16.6)
theora version
```

- `theora run`의 자식이 프로젝트 디렉터리에 `.theora/data/run.lock`(O_EXCL + 자식 pid)을 잡는다. engine·Reset·§17.2 재개는 자식의 것이며 부모는 lock을 잡지 않는다. 이미 있으면 기록된 pid의 프로세스가 살아 있을 때만 거부하고, 죽었으면 stale로 보고 지운 뒤 한 번 다시 잡는다. pid를 읽을 수 없으면 거부한다. 종료 시 지운다. 역할마다 목록 provider 중 하나라도 client를 만들 수 있으면 시작한다 (§17.15-3); 빠진 provider는 INFO로 남기고, 목록 전체에 인증이 없으면 `theora login`을 안내하고 exit 1. `project.release_branch`가 있으면 통합 브랜치의 upstream과 `gh auth status`를 검사하고 없으면 exit 2다 (§17.9).
- 모든 명령은 cwd 또는 `--project`에서 `.theora/config/theora.json`을 찾는다. 예외: `events compact`는 cwd 또는 `--project`의 `.theora/data/core.sqlite3`를 직접 열며, DB가 없으면 새로 만들지 않고 exit 1이다.
- `events compact`는 `.theora/data/run.lock`이 있으면 pid의 생존 여부와 무관하게 `theora run이 실행 중이다` 오류로 exit 1이며 DB를 열지 않는다. 요청 변환·검증 실패는 `run <id>: <사유>`를 stderr에 쓰고 그 run은 그대로 둔 채 다음 run을 처리한다. 끝에 VACUUM 뒤 바꾼·건너뛴·실패 run 수와 전후 파일 바이트(각각 WAL checkpoint 뒤 main DB 파일)를 출력한다. 실패 run이나 실행 오류가 있으면 exit 1, 아니면 0, 인자 오류는 2다. 실행 전 백업은 운영자의 몫이며 명령은 백업을 만들지 않는다.
- 종료 코드: 0 성공, 1 실행 실패, 2 인자·설정 오류, 3 재빌드 뒤 교체 요청 (자식이 부모에게만 쓴다, §17.5).
- `task answer`·`task retry`·`task tell`·`goal close`·`goal update`는 인자 처리 뒤 각각 `store.Answer`·`Retry`·`Tell`·`CloseGoal`·`UpdateGoal`을 `by="human"`으로 부른다. 의존 조회·전이·operator note 기록은 store의 SQLite 트랜잭션 하나이며 (§17.3), 별도의 `.theora/data/task.lock`은 쓰지 않는다 (삭제). `run.lock`은 그대로다.
- `task tell`은 공백뿐인 text·run이 없는 Task를 거부한다. `running`을 포함한 모든 Task 상태에서 지시를 기록하며 진행 중 attempt를 끊지 않는다. UI `POST /task/tell`은 `task`, `text` form으로 같은 동작을 하고 answer 폼의 Tell 버튼에서 보낸다 (§17.3의 Origin·형식 검사·오류 코드).
- `status`와 UI `/status`의 `MAESTRO` 절은 `run.state`의 null 아닌 항목을 한 줄씩, 부모 revision이 통합 head와 다르면 `부모 바이너리 revision ≠ head`를 표시한다. 이어서 최신 Maestro run의 `reply`·`escalate` 답 첫 줄과, 그 run의 마지막 event보다 뒤에 기록된 `limit reached`를 표시한다 (§17.5). 표시할 항목이 없으면 절을 생략한다. 그 앞의 `RELEASE` 절(§17.9)은 가장 최근 release run 한 줄과 아직 `done`이 아닌 fix Goal을 보이며 release run이 없으면 생략한다.

Goal JSON:

```json
{
  "id": "g1", "title": "...", "summary": "제목 밖의 설명", "spec": "markdown 본문",
  "design": "markdown 설계",
  "tasks": [
    {"id": "t1", "title": "...", "spec": "...", "deps": [], "touches": ["core/graph/", "docs/core/TASKS.md"]},
    {"id": "t2", "title": "...", "spec": "...", "deps": ["t1"]}
  ]
}
```

검증: id 형식, 중복 없음, deps는 같은 Goal의 Task id 또는 등록된 다른 Goal의 `<goal>/<task>`(§17.47), DAG(사이클 금지), Goal title 1–40자(rune), Task title 1–200자, summary는 선택이며 0–200자·줄바꿈 없음(없으면 빈 문자열; update에서는 키가 없으면 저장값 유지, 빈 문자열이면 지움), design은 선택이며 Markdown 문자열, 최대 256 KiB(없으면 빈 문자열; update에서는 키가 없으면 저장값 유지, 빈 문자열이면 지움), spec 1–64 KiB, `touches`는 선택이며 각 항목은 상대 경로 접두(절대 경로·`..` 금지, 최대 50개). 착륙한 Goal(`landed_commit`이 비어 있지 않음)의 `goal update`는 거부한다.

## 11. 설정 파일 `.theora/config/theora.json`

```json
{
  "project": {"path": "<절대 경로>", "branch": "main", "role_contracts": "<Theora checkout의 roles 절대 경로>"},
  "roles": {"implementer": [{"provider": "codex", "model": "gpt-6.1-sol", "effort": "high"}], "reviewer": {"provider": "codex", "model": "gpt-6.1-sol", "effort": "high"}, "maestro": {"provider": "codex", "model": "gpt-6.1-sol", "effort": "high"}, "briefer": {"provider": "codex", "model": "gpt-6.1-sol", "effort": "high"}},
  "models": {"shown": []},
  "limits": {"land_gate": true, "max_parallel_tasks": 2, "max_attempts": 3, "max_fix_rounds": 2,
             "max_total_tokens": 1000000, "max_run_duration": "2h",
             "no_progress_window": 4, "tick_interval": "60s",
             "provider_backoff_initial": "1m", "provider_backoff_max": "30m"},
  "tools": {"run_allow": [["go"],["git","status"],["git","diff"],["git","log"]], "run_timeout": "15m"}
}
```

opt-in 예: `"babysitter": {"provider": "codex", "model": "gpt-6-astra", "effort": "high"}`. `roles.babysitter` 키가 없으면 꺼짐이며 `Default()`·`init`은 이 키를 쓰지 않는다. object는 Maestro 첫 항목의 키별 상속 후 길이 1, 배열은 상속 없음이다 (§17.28).

opt-in 예: 최상위 `"judge": {"provider": "typesafe", "model": "jev-latest"}`. `judge` 키가 없으면 이 기본값으로 켜져 있으며(§17.44) `Default()`·`init`은 쓰지 않는다. 끄기는 설정 화면 토글(`judge.json`)이다. 선택 `url`은 같은 System One 프로토콜의 다른 절대 http·https URL이다. 자격 파일과 시작 검사는 §17.35-3을 따른다.

opt-in 예: `"curator": {"provider": "codex", "model": "gpt-6.1-sol", "effort": "high"}`. `roles.curator` 키가 없으면 꺼짐(교훈 갱신 Goal을 만들지 않음)이며 `Default()`·`init`은 이 키를 쓰지 않는다. object는 Maestro 첫 항목의 키별 상속 후 길이 1, 배열은 상속 없음이다 (§17.35-4).

`models.shown`은 콘솔에 보일 `<provider>:<id>` 배열이며 키 없음·빈 배열은 전부 보임이다 (§17.31). 모르는 provider 접두·빈 id는 설정 오류이며 `Default()`·`init`은 빈 배열을 쓴다. 실행 모델 선택에는 영향이 없다.

`roles.<role>`은 object(길이 1) 또는 비어 있지 않은 배열이다 (§17.15-1). 배열 순서는 우선순위이고 항목의 provider·model·effort는 필수이며 상속하지 않는다. 같은 (provider, model) 중복, 빈 배열, 배열 항목의 빈 필수 값은 exit 2다. Maestro ← Implementer, Briefer ← Maestro에서 키 없음은 목록 전체 상속, object는 부모 첫 항목의 키별 상속(길이 1), 배열은 상속 없음이다. service_tier·context_tokens 검증은 항목마다 적용하고 실행 시 윈도우는 항목별 해석의 최솟값이다.

모르는 키는 오류다 (`DisallowUnknownFields`). gate는 §16.6에 따라 프로젝트에 커밋된 `theora.gate.json`이며, 설정 파일에 `gate` 키가 있으면 "gate는 theora.gate.json으로 옮겨졌다"는 설정 오류다. `roles.babysitter`·`roles.curator`·`judge`를 제외한 모든 키는 기본값이 있어 `init`이 전부 써 넣는다. `roles.<role>.provider`는 `codex`·`claude`·`xai` 중 하나이며 다른 값은 설정 오류(exit 2)다 (§16.3).

`roles.<role>.service_tier`는 선택 문자열이며 기본값은 빈 값이다. `"default"`는 fast 끔이며 빈 값과 마찬가지로 요청 본문 키를 보내지 않는다. claude·xai 역할에도 빈 값·`"default"`는 허용한다. 그 밖의 값은 Codex 역할에만 설정할 수 있고 claude·xai 역할에 있으면 "roles.<role>.service_tier는 codex provider에만 쓴다"는 설정 오류다. 그 밖의 값 자체는 검증하지 않고 전달한다 (§8.3). 예: `{"provider":"codex","model":"gpt-6.1-sol","effort":"high","service_tier":"priority"}`. Maestro ← Implementer(§17.5), 이후 Briefer ← Maestro(§17.13)의 키별 상속에서 `"default"`와 기존 파일의 명시적 빈 문자열 `""`는 모두 상속 해제다. 키가 없을 때만 물려받으며 로드는 빈 문자열을 `"default"`로 바꾸지 않는다. 역할마다 다른 값을 쓸 수 있으며 `theora run` 시작 INFO("role context window")에 함께 남긴다.

`roles.<role>.context_tokens`는 선택 정수이며 0 또는 생략은 미설정, 음수는 설정 오류다. 역할 예시의 모델은 `theora run` 시작 시(§17.46으로 다시 읽을 때도) 설정 → Codex 카탈로그 → 모델 표 순으로 윈도우를 해석한다 (§17.1). 직접 지정할 때는 예를 들어 `{"provider":"codex","model":"gpt-6.1-sol","effort":"high","context_tokens":1050000}`로 쓴다. 표에 없는 모델도 설정 로드는 통과하며, 실행에 필요한 윈도우를 얻지 못할 때만 exit 2다. `limits.max_input_chars`가 있으면 "limits.max_input_chars는 roles.<role>.context_tokens로 옮겨졌다"는 설정 오류다.

`project.path`의 기본값은 `init`의 cwd 또는 `--project`이며, 로드 시 생략되면 설정 파일 위치의 프로젝트 루트다. `project.role_contracts`는 §7.7대로 역할 파일들이 있는 Theora checkout의 `roles/`를 가리킨다. 로컬 빌드의 소스 경로에서 이 기본값을 구하며, 소스 절대 경로를 제거한 빌드는 `init`의 cwd(로드 시 프로젝트 루트)의 `roles/`를 사용한다. 바이너리를 소스 checkout 없이 옮겨 실행할 때에는 이 값을 실제 역할 디렉터리로 지정한다.

`limits.land_gate`는 bool이며 기본값은 `true`다. `false`면 다음 land run부터 착륙 gate 명령 실행을 건너뛰고 result의 `gate`를 `"skipped"`로 기록한다. 착륙 worktree는 Goal review가 읽을 정확한 candidate로 지금처럼 만든다. sync·Goal review·ff push와 Task gate는 그대로다 ([p2-land-gate-switch](../design/p2-land-gate-switch.md)).

`project`·`judge` 밖의 키는 저장하면 실행 중인 자식이 다음 tick에 바꿔 든다 (§17.46).

## 12. 역할 계약 (Phase 1에서 다시 쓴다)

- `roles/implementer/agent.md`: 목표·Task spec을 읽고, 필요한 파일만 읽고, 구현하고, `run`으로 자기가 쓰거나 바꾼 테스트(바꾼 패키지의 `go test`)를 돌린 뒤 `submit`한다. 포맷·vet·전체 테스트 같은 기계적 검사는 gate가 제출 직후 돌리고 실패 출력을 다음 round로 돌려주므로 implementer는 돌리지 않는다 (중복 실행이 시간과 입력 토큰을 썼다, 2026-10-06 P2 운영 관측). 계약은 §3.2의 금지 어휘 목록과 `code-structure-policy.md`의 하드 상한(production 파일 600·테스트 파일 900 logical lines, 함수 100 logical lines, cyclomatic complexity 15, nesting depth 4)을 숫자 그대로 적고, 바꾼 패키지에 `go run ./cmd/structurecheck -root <dir>`를 돌리라고 한다 (2026-10-06 P2 운영에서 gate 실패 10건 중 9건이 `t.Helper()`의 `helper`와 복잡도 15 초과였다. [p2-ops-evidence](acceptance/p2-ops-evidence.md)). 하지 말 것: 범위 밖 파일 수정, `theora.gate.json` 수정(Task spec이 요구할 때 제외), `.theora`·`.git` 접근, 테스트 삭제·skip, 설계 문서 수정(Task spec이 요구할 때 제외). fix round에서는 gate 출력·findings를 먼저 해결한다.
- `roles/reviewer/agent.md`: 리뷰 시작 시 worktree에 `docs/core/REVIEW-PROTOCOL.md`가 있으면(대상 저장소가 Theora) 그것을 읽고 따른다: 0절의 리뷰 종류(Task·설계 PR·release)와 수용 기준, 1~4절의 읽는 순서·기계 검사·범위 검사·적대적 읽기 체크리스트, 5절의 verdict 규칙. 셸 명령과 PR 게시는 사람 리뷰어 몫이고 reviewer run은 packet의 gate 결과를 증거로 `submit_review`한다. diff가 프로토콜이나 이 계약을 바꾸면 base 판본으로 판정한다. 프로토콜이 없으면 다른 프로젝트이므로 그 저장소의 지시(AGENTS.md 등)와 계약의 체크리스트를 따르고 Theora의 DESIGN·예산·금지 어휘를 적용하지 않는다. 계약은 체크리스트(설계 대조, 오류 처리, 동시성, Git, 파일시스템, 재기동, 운영 엔진과의 동거, 테스트 품질, 예산, 단순화)를 요약해 적는다. diff를 읽고 Task spec·spec이 가리키는 `docs/core/DESIGN.md`의 절과 §3·§1.2·§1.3(대상 저장소가 Theora일 때)과 대조한다. blocking = 요구 미충족, 재현 가능한 결함, 예산·규칙 위반, 요구를 검증하지 않는 테스트, Task spec이 요구하지 않은 `theora.gate.json` 변경. minor는 verdict에 영향 없음. 실행 결과를 꾸미지 않는다. implementer의 summary는 주장이다.
- `roles/maestro/agent.md`: §17.5의 운영 판단 역할이다. 고치는 순서는 환경 → 문서 → 후속 Goal이며 파일을 쓰거나 명령을 실행하지 않는다. 등록본 변경은 `update_goal` 뒤 `answer`, 반복 예산 소진은 진행 중이면 예산 증액 `escalate`, 같은 지점에서 맴돌 때만 쪼갠 `add_goal` 뒤 `close_goal`, flake는 견고성 Goal 뒤 `retry`로 처리한다. 사용자 결정·환경 문제는 `escalate`, DESIGN·TASKS와 충돌하는 사람 지시만 `reply`로 되묻는다. Goal에 금지어·허용 경로 체크리스트를 적용하고 토큰 값을 다루지 않는다.
- 세 역할은 `search`로 위치를 찾고 그 주변만 읽는다. DESIGN은 Task spec이 가리키는 절과 §3만 읽고 처음부터 끝까지 읽지 않는다 (2026-10-06 관측: §17.2~17.5 Goal의 implement run 29개 중 Task 첫 attempt 12개가 995줄 전체를 읽어 run당 약 10만 자, implement run 읽기 312만 자 중 139만 자가 DESIGN이었다. reviewer run 22개는 §3과 대상 절만 읽어 run당 약 1.9만 자). Goal spec은 그래서 절 번호를 적는다 (`OPERATOR-BRIEF.md` 2절). 전체 읽기는 200줄 이하 파일만. 이미 읽은 범위를 다시 읽지 않는다. 서로 의존하지 않는 읽기·검색은 한 응답에 여러 호출로 낸다. implementer·reviewer는 checkpoint 뒤 지워진 tool 출력을 `read_output`으로 되찾는다 (§17.4-6). Maestro의 읽기 tool은 `read_file`·`list_dir`·`search`뿐이다 (§17.5).
- `roles/briefer/agent.md`: §17.13의 Telegram 담당자다. 읽기와 원문 지시 전달만 하며 사실·Task id·시각을 그대로 보고하고 `reply`로 끝낸다.
- `roles/babysitter/agent.md`: §17.28-1의 네 질문(전제의 근거·Task에 필요한 범위·반례 뒤 같은 접근·완료 기준 변질)과 세 원칙(크기만으로 지적하지 않음·주장과 관측 구분·근거 없으면 ok)으로 방향만 조언한다. 읽기 tool 뒤 `ok` 또는 2,000자 이하 `nudge`로 끝낸다. implementer 계약에는 §17.28-2의 `# Direction check` 대응 단락을 둔다.
- `roles/curator/agent.md`: §17.35-4의 교훈 갱신 역할이다. spec의 모든 finding을 `theora.lessons.md`의 유형 하나에 대응시키고(기타 없음), 기존 유형을 다듬어 담을 수 있으면 새 유형을 만들지 않으며, 합치거나 이름을 바꾸면 사라지는 id를 `- Merged:` 줄에 누적하고, 재발이면 Don't·Fix를 고친다. submit summary에 대응표 `n → 유형`, 재발 목록, 새 유형과 가장 가까운 기존 유형의 차이를 적는다. tool은 implementer와 같고 `theora.lessons.md` 밖은 바꾸지 않는다.
- 여섯 파일 모두 4,000자 이상 16,000자 이하. 기존 `roles/fixer`, `roles/maestro-conductor`, `roles/budget-conductor`는 P1-T00에서 삭제한다.

## 13. 보안 경계 (Phase 1에서 지키는 것만)

- 모델이 닿을 수 있는 파일시스템은 자기 worktree뿐이다. `run`은 allowlist argv만, cwd는 worktree, 환경은 §6 목록만.
- 토큰은 자체 파일(`<provider>-auth.json`, 0600)과 메모리에만 있다. 로그·DB·오류 메시지·stdout에 없다. 로그인 callback 리스너는 127.0.0.1에만 바인드하고 로그인 동안만 산다. `theora ui`도 127.0.0.1에만 바인드한다. UI가 쓰는 것은 CLI가 하는 answer·retry·goal close·tell(§17.3)과 §17.11의 Goal 추가·설정 `roles`·`models.shown`·provider 연결·해제·엔진 시작·정지·Telegram 설정 파일·§17.42의 `typesafe-auth.json`·§17.44의 `judge.json`이다. Telegram 봇 토큰은 `.theora/config/telegram.json`(0600)과 메모리에만 있고, provider 토큰과 같은 규칙을 따른다 (UI 응답에도 없다).
- 외부로 나가는 네트워크에 §17.11이 더하는 것: 한도 조회 `GET https://chatgpt.com/backend-api/wham/usage`·`GET https://api.anthropic.com/api/oauth/usage`(기존 허용 host)·`GET https://cli-chat-proxy.grok.com/v1/billing?format=credits`(새로고침 버튼일 때만, 엔진 자식), 모델 후보 `GET https://api.x.ai/v1/models`·`GET https://api.anthropic.com/v1/models?limit=100`(§17.31, 기존 허용 host), Telegram `api.telegram.org`(설정 파일이 있을 때만). §17.12가 더하는 것: CLI 버전 `GET https://api.github.com/repos/<repo>/releases/latest`(하루 한 번과 로그인 때), xAI device 로그인의 `auth.x.ai`(기존 host)와 `accounts.x.ai`(브라우저만).
- 외부 CLI 실행은 `project.release_branch`가 설정된 프로젝트에서 `theora run`의 release가 부르는 `gh`(auth status·pr list·create·comment·view·ready·merge, §17.9)뿐이다. 로그인은 외부 CLI나 그 자격 파일을 읽지 않는다 (§17.12).
- Theora는 사용자의 작업 tree를 수정하지 않는다 (§4.3-6-4의 `--ff-only` 제외).
- 외부로 나가는 네트워크는 provider별로 다음뿐이다: codex `chatgpt.com`·`auth.openai.com`, claude `api.anthropic.com`·`platform.claude.com`·`claude.com`(브라우저), xai `api.x.ai`·`auth.x.ai`·`cli-chat-proxy.grok.com`(한도 조회)·`accounts.x.ai`(브라우저만). CLI 버전은 `api.github.com` release 조회(§17.12)다. Codex 모델 카탈로그 `GET https://chatgpt.com/backend-api/codex/models?client_version=0.159.0`(§17.1)도 기존 허용 host인 `chatgpt.com`을 쓴다. 그리고 통합 브랜치에 upstream이 설정돼 있을 때 그 remote로의 `git push`(§16.7). release가 있으면 같은 remote로의 `git fetch`와 `gh`가 접속하는 GitHub(§17.9).
- `judge`를 켜면 관련 파일 선택을 위해 `api.typesafe.ai`(또는 설정의 `judge.url`)로 Task spec 첫 6,000 rune과 base tree 후보의 경로·선언 머리만 보낸다 (§17.35-2·3). `roles.curator`도 있으면 curator Goal의 후보 유형을 위해 review·release finding의 `file`·`summary`·reason 첫 1,200 rune과 통합 브랜치 head `theora.lessons.md`의 유형별 When·Don't를 보낸다 (§17.35-4. reason에는 reviewer가 인용한 코드·출력 발췌가 있을 수 있다). 그 밖의 본문·초기값·literal·diff·log·worktree 내용은 보내지 않는다. 키를 넣고 토글을 켜 두는 것이 이 전송의 동의이며 (§17.44), 키는 `typesafe-auth.json`과 메모리에만 둔다.
- 이 경계 밖(샌드박스, 계정 분리, 권한 승인 UI)은 Phase 2다.

## 14. 완료 조건 (Phase 1)

1. `scripts/check.sh`(Linux)와 `scripts/check.ps1`(Windows)가 `core/p1` head에서 exit 0: build, vet, `go test ./... -count=1`, structurecheck exit 0, policy 테스트 (§16.6 이후로는 `theora gate` exit 0과 `go test ./core/policy/`).
2. `core/engine`의 오프라인 e2e 테스트가 `TASKS.md` P1-T07의 시나리오 전부를 통과한다.
3. `THEORA_LIVE=1`로 실제 Codex 계정에서 P1-T09의 Task가 `core/p1`에 병합되고, 그 run의 `events`가 `theora log`로 조회된다. 증거(명령, `theora status` 출력, merged commit hash, 토큰 사용량)를 PR에 남긴다.
4. `core/**` 합계가 15,000 logical lines 이하다.
5. 이 문서와 코드가 일치한다. 불일치가 있으면 둘 중 하나를 같은 PR에서 고친다.

## 15. 이 문서가 답하지 않는 것

- 모델 이름·effort 값의 유효성: 사용자의 계정과 Codex의 현재 카탈로그가 결정한다.
- OAuth 파라미터의 현재 유효성: `legacy-core`에서 2026-09-06 기준으로 관측된 값이며 provider가 바꾸면 §8.1-7에 따라 설계를 갱신한다.
- Windows 서명·Defender 오탐(#324): Phase 1 범위 밖. 바이너리는 사용자가 로컬에서 빌드한다.
- 재시작 뒤 이어 가기는 §17.2에서 실행 기록만으로 다룬다. compaction·Maestro 운영 자동화는 §17.4·§17.5의 순서로, Goal 완료 뒤 release는 §17.9에서 다룬다. 다중 프로젝트와 그 밖의 운영 자동화는 여전히 범위 밖이다. §16·§17의 해당 Task가 요구하지 않는 확장점·interface·placeholder를 미리 두는 것은 금지다.

## 16. Phase 2 1차 — 읽기 전용 UI, 사용량, 두 번째 provider

범위는 `TASKS.md`의 P2-T01~P2-T04 넷이다. base는 `main`에서 분기한 `core/p2`이며 Theora 자신이 `docs/core/goals/p2-1.json`으로 실행한다. 넷이 병합되면 사용자가 §16.5의 사용 확인을 한 뒤 `core/p2`를 `main`에 병합한다. §14의 조건(check exit 0, `core/**` 15,000 이하, 문서·코드 일치)은 그대로다.

### 16.1 읽기 전용 UI (`theora ui`)

> p2-goal-branch §8 표시: Goal 카드에 착륙 단계(sync·gate·review·merge)와 PR·issue 링크를 보이며 헤더 release 칩은 제거한다. 텍스트 `/status`도 CLI와 같은 LANDING 절(착륙 중·대기 Goal과 단계)을 쓴다.

- `.theora/data/core.sqlite3`를 열고 `127.0.0.1:7470`에 `http.Server`를 띄운다. 포트는 고정이다 (§8.1-2와 같은 이유로 설정 키를 늘리지 않는다). 사용 중이면 "7470 포트를 쓰는 프로세스를 종료하라"로 exit 1. `run.lock`은 잡지 않는다 (`status`·`log`와 같다). ctx 취소(Ctrl+C)에 `Shutdown`한다.
- `Host` 헤더가 `127.0.0.1:7470`·`localhost:7470`이 아니면 403 (DNS rebinding으로 외부 페이지가 log를 읽지 못하게 한다). §17.3·§17.5·§17.11-5의 쓰기 경로는 POST, 그 밖은 GET만 받는다. 다른 메서드는 405(`Allow`에 허용 메서드), 모르는 경로는 404, 모든 응답에 `Cache-Control: no-store`.
  - `/` → `cmd/theora/console/index.html` (`embed`, `text/html; charset=utf-8`). 외부 자원 없음. JS·CSS는 `/static/`에서 제공한다 (§17.11-2). 아래 텍스트 경로는 남는다.
  - `/status`, `/status/<goal>` → `theora status [goal]`과 **같은 텍스트** (`text/plain; charset=utf-8`). 같은 함수 `statusOutput`를 호출한다.
  - `/log/<goal>/<task>?attempt=n&run=id` → `theora log`와 같은 텍스트 (`--raw` 없음). `logOutput`를 호출한다. 인자가 틀리면 400.
  - `/run` → `running <pid>` 또는 `stopped`. `run.lock`의 pid와 `processAlive`로 판정한다.
  - `/usage` → `Accept`에 `text/html`이 있으면 `index.html`(사용량 화면), 없으면 `theora usage`와 같은 텍스트. 두 응답 모두 `Vary: Accept` (§17.20-3). `/usage/<goal>` → `theora usage <goal>`과 같은 텍스트 (§16.2).
- 페이지는 §17.11-2의 운영 콘솔이다. `/events`의 SSE로 `/api/snapshot`·`/api/quotas`를 갱신하며, SSE가 끊긴 동안만 60초 polling을 한다. Task 상세의 원본 토글은 `/log/<goal>/<task>` 텍스트를 보여 준다.
- 운영자 쓰기의 네 POST 경로(answer·retry·goal close·tell)와 위조 방지·폼은 §17.3을 따른다.
- Go 코드는 `cmd/theora` 안이다. §3.1의 `cmd/theora` 상한을 800에서 1,200으로 올리며 `core/policy`의 값을 같은 PR에서 고친다. HTML은 logical line에 세지 않는다 (structurecheck는 `.go`만 본다).

### 16.2 사용량 (`theora usage`)

- `runs.cached_input_tokens` 컬럼(§5). `codex.Usage.CachedInput`은 이미 파싱되므로 engine→store 경로에 그대로 싣는다: `store.Usage{Input, Output, CachedInput}`, `FinishRun`이 저장하고 `Run.Usage`가 읽는다.
- 의미: `Input`은 provider가 보고한 전체 입력 토큰(캐시 적중 포함), `CachedInput`은 그중 캐시에서 읽은 토큰, `Output`은 출력 토큰. 단가는 없다 (구독 계정).
- `store.Usage(ctx, goal string) ([]UsageRow, error)`: `goal`이 비면 goal별, 있으면 그 Goal의 Task별 집계. 없는 Goal은 `status`와 같은 오류. `UsageRow{ID string; Runs, Failed, Input, Cached, Output int}`. `Runs`는 run 행 수, `Failed`는 `status='failed'` 수. `ID` 오름차순.
- `theora usage [goal]`: 열 `ID RUNS FAILED INPUT CACHED OUTPUT`과 마지막 `TOTAL` 행. `status`와 같은 tabwriter 형식.
- **Jev (§17.35-3).** Jev가 활성(§17.44: 토글이 켜져 있고 키 또는 `judge.url`이 있음)이거나 `judge_usage` 행이 있으면 마지막 열 `JEV(EST)`(그 Goal·Task의 `judge_usage` 입력 토큰으로 낸 추정 비용 `$0.0000`)을 더하고, 표 뒤에 `Jev (TypeSafe)` 표(`today (UTC)`·`month (UTC)`·`all` 행의 요청 수·입력·출력·추정 비용, 상한이 있으면 `monthly cap` 줄, `status`(§17.44의 `꺼짐`·`키 없음` 포함), 잔액 대신 `https://console.typesafe.ai/usage` 링크)를 쓴다. 둘 다 없으면 출력은 위와 같다.

### 16.3 provider 라우팅, 직접 로그인, xAI

**원칙.** 외부 CLI나 그 설정 파일에 의존하지 않는다. Codex·Claude는 PKCE, xAI는 device flow로 직접 로그인한다 (§8.1·§17.12). Theora 자체 자격 파일에 저장하고 이후 refresh도 Theora가 직접 한다. provider가 거부하면 §8.1-7처럼 설계를 고치고 응답 원문(토큰 제외)을 PR에 적는다.

**자격 파일.** `<project>/.theora/config/<provider>-auth.json` (0600, temp+rename). 공통 필드 `provider`, `access_token`, `refresh_token`, `expires_at`(RFC3339). codex는 `id_token`·`account_id`를 더 갖는다 (§8.1). claude는 `user_agent`와 선택적 `account_id`를, xai는 `id_token`·`account_id`를 더 갖는다 (§17.12). `provider`가 빈 기존 파일은 codex로 읽는다. `account_id`는 codex에만, `user_agent`는 claude에만 필수다. 기존 자체 자격 파일은 그대로 쓴다.

**로그인 `theora login --provider claude`.** §17.12의 PKCE로 브라우저 승인·JSON token 교환을 한다. `account_id`는 응답의 `account.uuid`(없으면 빈 값), `user_agent`는 GitHub 최신 CLI 버전과 바닥 버전 중 큰 값이다. GitHub 실패는 로그인을 막지 않는다.

**로그인 `theora login --provider xai`.** §17.12의 device flow로 URL과 코드를 표시하고 token endpoint를 polling한다. `account_id`는 `id_token` payload의 `sub`이며 서명 검증 없이 추출만 한다. CLI 설치나 기존 CLI 자격은 필요 없다.

둘 다 이미 연결돼 있어도 다음 계정을 추가한다 (§17.14-1. 임시 파일에 받은 뒤 번호를 확보하고 목록 맨 뒤에 둔다). `theora logout --provider <p> [--account <key>]`는 그 계정만 지운다 (기본 key는 `<p>`. 표시 파일은 남긴다). `--provider` 기본값은 `codex`이며 codex는 §8.1 그대로다.

**refresh.** 시점은 §8.1과 같다 (만료 60s 전, 401 시 1회). 본문 필드는 셋 공통으로 `grant_type=refresh_token`, `refresh_token`, `client_id`. 응답 `access_token`, `refresh_token`(없으면 기존 유지), `expires_in`(없으면 3600).

| provider | token URL | client_id | 형식 |
| --- | --- | --- | --- |
| codex | `https://auth.openai.com/oauth/token` | `app_EMoamEEZ73f0CkXaXp7hrann` | JSON |
| claude | `https://platform.claude.com/v1/oauth/token` | `9d1c250a-e61b-44d9-88ed-5944d1962f5e` | JSON, 헤더 `User-Agent: <user_agent>` |
| xai | `https://auth.x.ai/oauth2/token` | `b1a00492-073a-47ea-816f-4c329264a828` | `application/x-www-form-urlencoded`, 헤더 `Accept: application/json` |

**클라이언트 구조.** `codex.Client`가 인증·refresh·재시도·SSE 프레임·오류 본문 scrub을 담당하고, 프로토콜은 `codex.Options`의 hook 셋으로 바꾼다.

```go
type Options struct {
    URL, TokenURL string
    Encode  func(Request) ([]byte, error)                 // nil이면 §8.2 본문
    Decode  func(io.Reader) (Response, error)             // nil이면 DecodeStream
    Headers func(run string) map[string]string            // Authorization·Content-Type·Accept는 Client가 항상 설정. nil이면 §8.2 헤더
    // Now, Wait, Logger, IdleTimeout은 그대로
}
func Frames(r io.Reader, fn func(event, data string) (terminal bool, err error)) error   // SSE 프레임 리더. DecodeStream과 claude가 쓴다
func CodexOptions(auth *Auth) Options   // §8.2 그대로 (ChatGPT-Account-ID, OpenAI-Beta, Originator, User-Agent, session_id)
func XAIOptions() Options               // 아래
```

`Request`에 `Provider string`이 생긴다 (본문에는 넣지 않는다. 라우팅용). 429 로그의 헤더 접두에 `anthropic-ratelimit-`를 더한다. 재시도 상태·백오프·Retry-After는 §8.2 그대로다.

**xAI 요청.** `POST https://api.x.ai/v1/responses`. 추가 헤더 없음. 본문은 §8.2와 같되 `include`를 보내지 않고, `tools`가 비면 `tool_choice`도 보내지 않는다 (xAI는 tools 없는 `tool_choice`를 400 `A tool_choice was set on the request but no tools were specified.`로 거부한다, 2026-10-06 live 관측). 응답의 `reasoning` item은 §8.2처럼 raw로 되돌려 보낸다. 모델 기본값은 두지 않는다 (사용자가 `roles`에 적는다. 예 `grok-4.5`).

**역할별 provider.** `config.roles.<role>.provider` (§11). engine `Role`에 `Provider`를 더하고 `agent.Spec.ProviderName` → `codex.Request.Provider`로 전달한다 (`Spec.Provider`는 기존 provider 인터페이스 필드라 이름을 달리한다). `cmd/theora`의 fileProvider는 계정 key마다 `{경로, mtime, *codex.Auth, *codex.Client}`를 자식 수명 동안 유지한다. `req.Provider`(빈 값은 codex)의 순서상 첫 쓸 수 있는 계정(auth 파일 존재·cooldown 경과·거부되지 않음)을 요청마다 고르며, `accounts.json`은 mtime 변경 때만 다시 파싱하고 파일 추가·삭제는 다음 요청에 반영한다 (§17.14-1). mtime 변경은 같은 `Auth.Reload`로 처리하며 모델·한도·UA는 같은 계정 객체를 쓴다. 시작 검사도 같은 선택을 쓰므로 첫 파일 없이 번호 계정만 있어도 시작할 수 있다. 복원된 소진 상태로 쓸 계정이 없을 때의 `ErrAccountExhausted`는 시작 실패가 아니라 이후 `Complete`의 backoff로 처리한다. 소진·거부 오류와 context 초과 이외의 SSE failed 응답은 §17.14-2대로 같은 요청을 다음 계정으로 보낸다. 남은 소진 계정이 있으면 가장 이른 `Until`의 `ErrAccountExhausted`, 없으면 이번 마지막 거부 오류·failed 응답을 그대로 돌려준다. 시도할 계정이 없으면 `ErrProviderRejected{Body: "not logged in to <provider>; run theora login --provider <provider>"}`다. ctx 취소·컨텍스트 초과·모델 요청의 5xx·연결 실패·기타 오류는 전환하지 않는다. §17.15의 목록 항목 순서 × 해당 provider 계정 순서로 확장한다. `Request.Fallback`은 events에 넣지 않으며 응답의 provider·모델·계정과 전환 전 SSE failed의 `Tried` 사용량은 남긴다. engine은 거부를 일으킨 역할을 기억하고, admission은 **그 역할 목록의 모든 provider**의 기본 auth 파일과 번호 auth 파일(n ≥ 2)의 mtime 최댓값(`authTime`)이 바뀌면 재개한다. 새 번호 계정 추가도 이 값에 반영된다 (목록 밖 provider 파일·표시 파일·로그인 임시 파일은 무관하다).

### 16.4 Claude provider (`core/claude`)

`core/claude`는 `codex.Options`를 돌려주는 preset 하나와 그 hook들이다. `core/codex`의 `Request`·`Response`·`Item`·`Usage`·`ToolSpec`·`Options`·오류·`Frames`만 쓴다.

**요청.** `POST https://api.anthropic.com/v1/messages`. 헤더: `anthropic-version: 2023-06-01`, `anthropic-beta: oauth-2025-04-20,claude-code-20250219`, `User-Agent: <자격 파일의 user_agent>`, `x-app: cli`. 본문:

```json
{"model": "<model>", "max_tokens": 64000, "stream": true,
 "system": [{"type": "text", "text": "You are Claude Code, Anthropic's official CLI for Claude."},
            {"type": "text", "text": "<instructions>", "cache_control": {"type": "ephemeral", "ttl": "1h"}}],
 "messages": [...],
 "tools": [{"name": "...", "description": "...", "input_schema": <parameters>}],
 "output_config": {"effort": "<effort>"},
 "thinking": {"type": "adaptive", "display": "summarized"}}
```

첫 system block의 문장은 OAuth 토큰이 요구하는 고정 문자열이다. `instructions`가 비면 둘째 block을 생략한다 (빈 text block의 `cache_control`은 400 `system.1: cache_control cannot be set for empty text blocks`로 거부된다, 2026-10-06 live 관측). `effort`가 비어 있으면 `output_config`를 생략한다.

Item → `messages` 변환:
- message(user) → `{"role":"user","content":[{"type":"text","text":...}]}`, message(assistant) → role `assistant`의 text block.
- function_call → assistant block `{"type":"tool_use","id":<CallID>,"name":<Name>,"input":<Arguments를 JSON object로>}`. `Arguments`가 유효한 JSON object가 아니면 `{}`.
- function_call_output → user block `{"type":"tool_result","tool_use_id":<CallID>,"content":<Output>}`.
- reasoning → assistant block에 `Raw`를 그대로 (thinking block의 `signature` 포함 재전송).
- 같은 role이 연속되면 content를 하나의 message로 합친다 (Messages API는 role 교대를 요구한다). 순서는 유지하되, user message 안에서는 `tool_result` block을 text block보다 앞에 둔다 (Messages API 요구. loop의 반복 경고가 병렬 tool 결과 사이에 들어올 수 있다). 결과는 Item 목록만으로 정해지므로 이전 요청의 prefix는 바뀌지 않는다.
- packet(`items[0]`의 user message)의 마지막 block과 마지막 message의 마지막 block에 `"cache_control": {"type": "ephemeral", "ttl": "1h"}`를 붙인다. packet 경계는 같은 role의 checkpoint 등과 합친 뒤에도 packet block 자체에 남는다. system·packet·마지막 message의 셋이며 같은 block이면 중복하지 않아 상한 4 안이다. compaction 뒤에도 instructions·packet prefix를 캐시에서 읽을 수 있다.

**응답 SSE.** 처리 이벤트: `message_start`(`message.usage`), `content_block_start`(`content_block.type` = `text`·`tool_use{id,name}`·`thinking`·`redacted_thinking`), `content_block_delta`(`delta.type` = `text_delta.text`, `input_json_delta.partial_json` 누적, `thinking_delta.thinking`, `signature_delta.signature`), `content_block_stop`(block 확정), `message_delta`(`delta.stop_reason`, `usage.output_tokens`), `message_stop`(종료), `error`(`error.type`·`error.message`, 종료). 그 밖은 무시. `message_stop`·`error` 없이 스트림이 끝나면 `provider_unavailable`.

Response 변환:
- text block → `Item{Kind: "message", Role: "assistant", Text}`. 빈 text는 버린다.
- tool_use → `Item{Kind: "function_call", CallID: id, Name, Arguments: 누적 JSON}` (비면 `{}`).
- thinking → `Item{Kind: "reasoning", Raw: {"type":"thinking","thinking":...,"signature":...}}`. `signature`가 빈 thinking(출력 상한으로 block 도중 끊김)은 다시 보낼 수 없으므로 버린다. redacted_thinking → `Raw: {"type":"redacted_thinking","data":...}`.
- Status: `end_turn`·`tool_use`·`stop_sequence` → `completed`, `max_tokens` → `incomplete`, `refusal` → `failed`(Error `refusal`), `error` 이벤트 → `error.type`이 `overloaded_error`·`api_error`면 `codex.ErrProviderUnavailable`(백오프 후 재시도. 스트림 중 과부하는 흔하고, `failed`면 engine이 인증 정지로 처리한다), 그 밖은 `failed`(Error = message).
- Usage: `Input = input_tokens + cache_read_input_tokens + cache_creation_input_tokens`, `CachedInput = cache_read_input_tokens`, `Output = output_tokens`. `message_delta`의 값이 `message_start`의 값을 덮어쓴다.

HTTP 오류 분류·재시도·scrub은 `codex.Client`가 §8.2대로 한다. 예외: Claude HTTP 400 본문에 `prompt is too long`이 있으면 컨텍스트 초과로 분류하고 재시도하지 않는다. agent loop의 run 실패는 `budget_exhausted`이며 attempt를 소모하되 engine은 인증 관측·admission 정지를 하지 않는다. 다른 400은 그대로 `provider_rejected`다. 본문에 `model is not supported`가 있으면 §8.2의 `ErrModelUnsupported`다.

### 16.5 사용 확인 (P2-T04 뒤, main 병합 전)

`OPERATOR-BRIEF.md` 6절에 따라 운영 세션이 수행하고 `docs/core/acceptance/p2-1-evidence.md`에 남긴다. 브라우저 로그인이 필요한 항목만 사용자가 미리 해 둔다.

1. `scripts/check.ps1` exit 0 (§16.6 이후로는 `theora gate`).
2. `theora ui`를 열어 P2 Goal의 Task 넷이 `done`이고 각 Task의 log가 보인다.
3. `theora usage p2-first`가 Task 넷의 토큰을 보여 주고 `CACHED`가 0이 아니다.
4. CLI 자격 없이 직접 로그인으로 `theora login --provider claude`·`--provider xai`가 성공하고(§17.12, 브라우저 승인은 사용자), `THEORA_LIVE=1`로 `TestLiveSmokeClaude`·`TestLiveSmokeXAI`가 통과한다. 거부되면 응답 원문(토큰 제외)을 적고 §16.3·§16.4를 고친 뒤 후속 Goal로 코드를 맞춘다.

### 16.6 merge gate (`theora.gate.json`)

P2 운영에서 gate(`config.gate.commands`)와 merge 조건(`scripts/check.ps1`)이 달라 gofmt 위반이 gate를 통과했다. 둘을 하나로 합친다. **merge 조건 = gate**이고, 정의는 대상 프로젝트에 커밋되어 버전 관리된다. Theora는 언어를 모른다. 언어별 차이는 각 프로젝트의 gate 파일이 진다.

**파일.** 대상 프로젝트 루트의 `theora.gate.json` (Git에 커밋한다. `.theora/` 아래가 아니다):

```json
{"commands": [["go","build","./..."], ["go","vet","./..."], ["go","test","./...","-count=1"]], "timeout": "30m"}
```

`commands`는 argv 배열의 배열이며 1개 이상, 각 argv는 비지 않는다. `timeout`은 선택(기본 30m). 모르는 키는 오류. 이 저장소의 파일은 위 세 명령에 `["go","run","./cmd/structurecheck","-root","."]`를 더한다. 그리고 `go test`에 `-timeout=25m`을 준다: `go test`의 패키지별 기본 제한 10분을 `core/engine`(병렬 테스트 320개, 2026-10-10 단독 측정 641초)이 넘어 엔진 gate run 1630이 실패했다. 전체 상한은 파일의 `timeout` 30m 그대로다.

**엔진이 읽는 버전.** gate는 후보 commit의 파일이 아니라 **통합 브랜치 쪽 commit의 파일**로 실행한다. 후보 worktree gate(§4.3-4)는 attempt의 `base_commit`, 병합 tree gate(§4.3-6-2)는 병합 대상인 새 head의 `theora.gate.json`을 `git show <commit>:theora.gate.json`으로 읽는다. 그래서 implementer의 diff가 gate를 약하게 바꿔도 자기 검사에는 적용되지 않는다. gate 파일 변경이 Task 범위인지는 reviewer가 판단한다 (§12). 파일이 없거나 형식이 틀리면 그 gate run은 실패하고 출력에 이유를 적는다. packet의 "Gate commands"(§7.7)도 base의 파일에서 온다.

**`theora run` 시작 검사.** 통합 브랜치 head에 유효한 `theora.gate.json`이 없으면 "theora.gate.json을 정의하라 (theora init이 초안을 쓴다)"로 exit 2.

**`theora gate`.** cwd 또는 `--project`의 **현재 tree**에 있는 `theora.gate.json`을 엔진 gate와 같은 `core/gate` 코드(같은 환경변수 allowlist·timeout·출력 상한)로 실행하고, 명령마다 argv·exit code·출력을 표준 출력에 쓴다. 모두 0이면 exit 0, 하나라도 실패하면 exit 1, 파일이 없거나 틀리면 exit 2. 사람이 merge 전에 돌리는 merge 조건이다. `.theora/config/theora.json`이 없어도 동작한다.

**`theora init`의 초안.** `theora.gate.json`이 이미 있으면 건드리지 않는다. 없으면 프로젝트 루트의 표지 파일로 초안을 쓰고 그 내용을 출력하며 "확인 후 커밋하라"고 안내한다. 여러 표지가 있으면 표의 위쪽 하나만 쓴다:

| 표지 | 초안 `commands` |
| --- | --- |
| `go.mod` | `go build ./...`, `go vet ./...`, `go test ./... -count=1` |
| `Cargo.toml` | `cargo build`, `cargo test` |
| `package.json` (`scripts.test`가 있을 때) | `npm test` |
| `pyproject.toml` | `pytest` |
| 해당 없음 | 쓰지 않는다. `run` 시작 검사가 안내한다 |

lint·format 검사는 프로젝트마다 도구가 달라 초안에 넣지 않는다. 표는 실제로 쓰는 언어가 생길 때 늘린다.

**gofmt.** `gofmt -l`은 위반이 있어도 exit 0이라 gate 명령으로 쓸 수 없다. 이 저장소는 `cmd/structurecheck`(`internal/structurecheck`)가 `go/format`으로 각 `.go` 파일을 포맷해 원문과 다르면 hard finding으로 보고한다 (`.theora`·`.relay`는 기존처럼 제외).

**지우는 것.** `config.gate`(§11), `theora structurecheck` 내부 명령과 `cmd/theora/structurecheck.go`, `scripts/check.ps1`·`check.sh`. `config.gate`와 `theora structurecheck`는 `p2-gate` Goal의 Task가 지운다. `scripts/check.*` 삭제와 merge 조건 문구 교체(AGENTS.md·REVIEW-PROTOCOL·IMPLEMENTER-BRIEF·TASKS.md 머리말·OPERATOR-BRIEF)는 `gate-cli`가 병합되어 `theora gate`가 생긴 뒤 운영 세션이 문서 커밋 하나로 한다 (그 전에는 지금 문구가 유효하다).

### 16.7 운영 개선 (P2 운영 관측)

P2 무인 운영에서 운영자가 손으로 메우거나 attempt를 버린 지점이다. 각 항목은 독립이다.

**1. 병합 뒤 upstream push.** merge(§4.3-6)가 `refs/heads/goal/<goal>`을 갱신한 뒤, `project.branch`에 upstream이 설정돼 있으면(`git rev-parse --abbrev-ref <project.branch>@{upstream}` 성공) `git push -- <remote> goal/<goal>`만 실행하며 Goal 브랜치의 upstream은 생성·수정하지 않는다. 설정 키는 두지 않는다 (upstream이 곧 opt-in이다). push는 merge 단계(`core/engine/merge.go`) 안에서 ref 갱신이 성공한 뒤 **merge mutex를 놓고** 한다. push 결과는 merge run의 성공 여부와 Task의 done 전이에 영향이 없다: 실패하면 WARN 로그(`push failed`, remote·branch·git 종료 코드)만 남기고 다음 merge의 push가 따라잡는다. git stderr는 로그에 넣지 않는다 (scrub 대상이 아니어서 자격 정보가 섞일 수 있다). force push는 하지 않는다. 인증은 사용자의 git 설정(credential helper)을 그대로 쓴다. git 자식 환경은 기존 gitops 규칙을 따르되, push만 system gitconfig를 읽는다 (`GIT_CONFIG_NOSYSTEM` 해제 — Git for Windows의 credential manager가 거기 있다). 그래도 credential helper가 동작하지 않으면 push 실패로 남긴다.

**2. 변경 없는 fix round.** fix round(round ≥ 2)에서 implementer가 아무 파일도 바꾸지 않고 submit하면 `empty_candidate`로 attempt를 버리지 않는다. 직전 `candidate_commit`을 그대로 쓰고, 그 round를 일으킨 단계로 돌아간다: gate 실패로 시작된 round면 같은 후보로 gate를 다시 실행하고(일시 실패·flake 대응), review로 시작된 round면 dispositions를 담아 review로 간다 (implementer가 모든 finding을 근거와 함께 거절한 경우). round 수는 그대로 하나 쓴다. round 1의 무변경은 지금처럼 `empty_candidate`다. capture run은 `candidate_commit`에 직전 값을 적고 result에 `"unchanged": true`를 남긴다.

**3. `theora goal update <goal.json>`.** 등록된 Goal의 `title`·`spec`과, 파일에 있는 Task 중 이미 등록된 id의 `title`·`spec`을 고친다. Task 추가·삭제·`deps`·`touches` 변경은 거부한다 (새 Goal을 만든다). `running`인 Task의 spec은 진행 중인 attempt에 반영되지 않고 **다음 attempt의 packet부터** 쓰인다 (packet은 prepare에서 한 번 채워져 그 attempt의 모든 round·review가 재사용한다). `done` Task의 변경은 거부한다. 검증은 `goal add`와 같은 형식 규칙(§10)이다. 한 트랜잭션이며 부분 적용은 없다. 바뀐 항목 수를 출력한다.

**4. `theora log` 출력 크기.** text 출력(UI `/log` 포함)에서 `model_request`의 `Instructions`는 run마다 첫 요청에서만 전문을 쓰고, 이후 요청은 `instructions: same as first request (<n> chars)`로 줄인다. `Items`는 요청마다 직전 요청 뒤에 추가된 항목만 쓴다. `--raw`는 지금처럼 events 원문 그대로다. 저장 형식(events)은 §17.6-1의 참조 형식으로 대체하고, 읽을 때는 같은 절의 조립 함수로 요청을 펼친다.

**5. `theora goal close <goal> <reason>`.** 쪼개거나 대체해 더 진행하지 않을 Goal을 닫는다. 그 Goal에 `running` Task가 있으면 거부한다. `done`이 아닌 Task(pending·ready·blocked)를 모두 blocked, reason `closed: <reason>`으로 바꾼다 (schema 변경 없음). Goal 상태는 §4.2대로 `closed`로 계산되고 `status`·UI에 그렇게 보인다. 닫힌 Task는 `task retry`로 다시 열 수 있다 (blocked → ready 기존 전이. 의존이 아직 done이 아니면 pending으로 돌아간다). engine은 closed reason의 blocked Task를 다른 blocked와 같이 다루며 시작하지 않는다.

**6. UI 테스트와 실제 포트.** `TestUICancellationStopsServer`·`TestUIRefusesBusyPort`가 실제 `127.0.0.1:7470`을 잡아, `theora run` 중 운영자가 `theora ui`를 띄워 두면 모든 gate가 실패했다. listen 주소를 `cmd/theora` 내부에서 주입하고(production은 고정 `127.0.0.1:7470`, 설정 키 없음) 두 테스트는 임시 포트(`127.0.0.1:0` 또는 미리 잡은 임의 포트)를 쓴다. 포트 사용 중 오류 문구는 실제로 쓰려던 포트 번호를 담는다 (production에서는 7470).

## 17. Phase 2 2차

> 절 순서가 설계·구현 순서다 (2026-10-06 사용자 결정). 앞 절이 병합되기 전에 뒤 절을 구현하지 않는다. 각 절은 완료 조건 테스트 이름과 변경 허용 경로를 갖는다. 코드가 파싱하는 블록(§5 schema, §11 config JSON)과 §1~§16의 문장은 그 절을 구현하는 Task의 PR에서 함께 고친다.

범위 밖 (§1.3에 남는다): conflict 자동 복구, Design Room, 자가개선 Analyst, Plugin, 역할 추가(§17.5의 `maestro`, §17.13의 `briefer`, §17.28의 `babysitter`, §17.35의 `curator` 제외), 다중 프로젝트 동시 운영. 다중 계정은 §17.14에서 설계했다. 절 순서의 예외: §17.14(`p2-accounts`)는 §17.12(`p2-login`) 뒤, §17.13(`p2-briefer`) 앞에 구현한다 (2026-10-07 사용자 요청, 계정 만료 대응). §17.15(`p2-model-chain`)는 §17.14와 §17.13이 끝난 뒤 구현한다. §17.16(`p2-provider-continue`)은 §17.15가 끝난 뒤 구현한다. §17.17(`p2-compaction-format`)·§17.18(`p2-telegram-handover`)·§17.19(`p2-followup-fixes`)·§17.20(`p2-console-fixes`)·§17.21(`p2-release-progress`)·§17.22(`p2-attempt-continue`)·§17.27(`p2-release-branch`)는 순서와 무관하게 지금 구현한다 (2026-10-08 사용자 결정). §17.28(`p2-babysitter`)·§17.29(`p2-log-view`)·§17.30(`p2-stream-retry`)·§17.31(`p2-settings-select`)·§17.32(`p2-conflict-round`)·§17.33(`p2-log-model`)도 같다 (2026-10-09 사용자 결정. §17.31 뒤에 §17.32). §17.34(`p2-role-picker`)도 같다 (2026-10-10).

### 17.1 입력 상한

**관측 (2026-10-06, `core.sqlite3`).** `max_input_chars` 400,000자에서 요청당 입력은 최대 106,395 토큰이었다. 사용 모델의 컨텍스트 윈도우(약 1M 토큰)의 1할이다. agent run 108개 중 72개(67%)에서 §7.5 축약이 일어났고 축약된 요청은 1,922건이다. 입력 5만 토큰을 넘는 요청 1,093건에서 요청 payload 길이 / 응답 `Usage.Input`은 평균 3.51, 최소 2.88이다 (payload는 JSON escape와 instructions를 포함하므로 §7.5가 세는 문자 수보다 크다).

**변경.** 상한을 고정값이 아니라 **역할의 모델이 가진 컨텍스트 윈도우**에서 유도한다. `roles.<role>.context_tokens`(§11)가 그 윈도우(토큰)이며, 기본값은 `core/config`의 표에서 모델 이름으로 채운다: `gpt-6.1-sol` 1,050,000, `grok-4.7` 500,000, 접두 `claude-opus-` 1,000,000 (2026-10-06 사용자 확인값. 표는 실제로 쓰는 모델이 생길 때 늘린다). 값을 정하는 시점은 **`theora run` 시작**이며(설정 로드가 아니다. `status`·`usage`·`ui`·`gate`는 이 값이 필요 없고 로드는 통과한다), 목록의 항목마다 이 순서로 처음 얻는 값을 쓰고 역할에는 최솟값을 채택한다 (§17.15-1): (1) 설정의 `roles.<role>.context_tokens`, (2) provider가 codex면 아래 카탈로그의 `max_context_window`, (3) 코드의 표, (4) 없으면 exit 2 ("모델 <m>의 context_tokens를 roles.<role>에 적어라"). 설정값이 있으면 카탈로그·표보다 우선한다. 역할의 문자 상한 = `context_tokens × 2.4` (`gpt-6.1-sol`이면 2,520,000자). 계수의 근거는 §7.5가 세는 것과 같은 기준인 **events의 `model_request.Items` 문자 수 / 응답 `Usage.Input`** 이다: 입력 5만 토큰 초과 1,099건에서 최소 2.48·p1 2.59·p10 2.78·p50 3.16 (2026-10-06. 위 관측의 1,093건은 같은 조건을 §17.1 초안 시점의 DB(agent run 108개)에서 센 것이고, 이 1,099건은 §17.4 시점의 DB(117개)에서 센 것이다). payload 길이 기준의 2.88은 instructions·JSON escape를 포함해 더 크므로 쓰지 않는다. 2.4는 관측 최소 아래라 문자 상한이 실제 윈도우를 넘기지 않는다. 상한은 문자 수로 남긴다 (요청 전에 토큰을 셀 tokenizer가 없다). `limits.max_input_chars` 키는 지운다 (있으면 "roles.<role>.context_tokens로 옮겨졌다"는 설정 오류). 축약 규칙(§7.5)은 이 절에서 바꾸지 않는다 (§17.4).

- `context_tokens`는 정수이며 0은 미설정, 음수는 설정 오류다. 채택한 값과 출처(`config|catalog|table`), 역할의 최솟값을 목록 항목마다 INFO로 남긴다. 목록에 Codex 항목이 있고 자격이 있으면 시작 시 카탈로그를 한 번 읽고 (자격 없으면 표), 실패는 WARN 없이 INFO 한 줄 후 표로 간다.
- §11의 설정 JSON 블록은 테스트가 파싱하므로 이 문서 변경과 `core/config`(표·검증·기본값), `core/agent`의 `Limits.MaxInputChars`를 채우는 engine 코드를 한 Task에서 바꾼다. `agent.Limits`는 그대로 문자 수를 받는다 (역할별로 engine이 계산해 넘긴다).
- 같은 값을 §17.4의 compaction 수위(윈도우의 50%)가 쓴다. 상한과 수위가 한 숫자에서 나오므로 서로 어긋나지 않는다.
- 이 절의 Task가 §1.3·§15의 "재개·compaction·Maestro는 뒤로 미룬다 / 확장점 금지" 문장을 §17을 가리키게 먼저 고친다 (§17.2~17.5의 PR이 그 문장과 충돌하지 않도록). 변경 허용 경로: `core/config/`, `core/engine/`(역할별 문자 상한 계산), `core/codex/`(카탈로그 읽기), `cmd/theora/run.go`, `docs/core/DESIGN.md`(§1.3, §7.5, §11, §13, §15), `docs/core/TASKS.md`.
- **카탈로그 (위 순서의 2).** `theora run` 시작 시 `GET https://chatgpt.com/backend-api/codex/models?client_version=0.159.0`(legacy-core의 `catalog_observation.go`와 같은 값. 헤더는 §8.2의 `Authorization`·`ChatGPT-Account-ID`·`Originator`·`User-Agent`. §13 허용 host, 토큰은 Bearer로만)을 한 번 읽어 역할 모델의 `max_context_window`가 있으면 그것을 쓰고 INFO로 남긴다. GET 전에 만료 60s 이내의 자격을 §8.1과 같은 규칙으로 refresh한다. 카탈로그 GET 자체는 재시도·backoff하지 않는다. 없거나 실패하면 (3)으로 간다. legacy bridge DB의 2026-09-28 관측에서 gpt-5.6-sol·gpt-6-astra 계열은 `context_window` 272,000·`max_context_window` 872,000이었고 `gpt-6.1-sol`은 아직 없었다. 2026-10-06 실측: 카탈로그에 `gpt-6.1-sol`이 있고 `context_window` 272,000·`max_context_window` 872,000이다 (gpt-6·gpt-5.6 계열도 같고 `gpt-5.5`만 272,000/272,000). 그래서 codex 역할의 `gpt-6.1-sol`은 카탈로그 값 **872,000**을 쓴다 (문자 상한 2,092,800, §17.4 수위 436,000). 표의 1,050,000은 카탈로그를 읽지 못했을 때만 쓰인다.
- **구현 전 live 확인 (2026-10-06 실측, `gpt-6.1-sol`, effort low, 운영 세션의 scratch probe).** 단일 user message 입력에서 `Usage.Input` 321,713·645,113·919,513 토큰은 모두 `completed`였고, 약 968,000 토큰(3,212,890자)은 **HTTP 200 스트림의 `response.failed`** 로 거부됐다: `error.code` `context_length_exceeded`, `error.message` "Your input exceeds the context window of this model. Please adjust your input and try again." (400이 아니다. 같은 응답의 `truncation`은 `disabled`, `prompt_cache_key`는 `session_id` 헤더 값과 같았다). 그래서 실제 수용 상한은 919K~968K 사이이며 카탈로그의 872,000은 그 아래라 안전하다. 272K에서 막히지 않으므로 `context_window`로 내려가지 않는다. `THEORA_LIVE=1` `TestLiveCodexAdmission`은 이 확인을 재현한다: 약 300K·600K 토큰은 `completed`여야 하고, 약 900K 토큰은 결과(status, `error.code`)를 `t.Log`로 남기며 실패로 보지 않는다 (비캐시 입력 약 1.8M 토큰 1회).
- 비용: 입력이 커지면 캐시를 놓친 요청 하나의 비캐시 입력도 커져 `max_total_tokens`(§7.6)에 빨리 닿을 수 있다. 변경 뒤 첫 Goal에서 `budget_exhausted` 수와 run당 비캐시 입력을 변경 전과 비교해 이 절에 적는다. **측정 (2026-10-06, [p2-second-evidence](acceptance/p2-second-evidence.md)).** implement run의 `budget_exhausted`는 변경 전 91개 중 10, 변경 뒤 23개 중 0이고, run당 비캐시 입력 평균은 772,753 → 95,969(§17.4 뒤 80,014)다. 변경 전 비용의 꼬리는 문맥 크기가 아니라 §7.5 축약이 앞쪽 item을 바꿔 prefix cache를 통째로 놓친 요청이었다 (restart-implement a1: 요청 8개가 비캐시 1,018,794 중 865,814).

**완료 조건.** `TestContextTokensResolutionOrder`(설정 → 카탈로그 → 표 → exit 2. 표의 세 모델과 접두 일치. 표에 없는 모델은 설정 로드는 통과하고 `run` 시작에서만 거부), `TestInputCapDerivedFromContextTokens`(카탈로그 없이 표 값으로 `gpt-6.1-sol` → 2,520,000자 이하 입력은 축약되지 않고 2,520,001자는 축약된다), `TestMaxInputCharsKeyRejected`, `TestCodexCatalogSetsContextTokens`(fixture 카탈로그 → `max_context_window` 채택, 실패 시 표), `TestLiveCodexAdmission`(`THEORA_LIVE`).

### 17.2 재개와 예산 이월

**관측 (2026-10-06, `core.sqlite3`).** 성공한 implement run 57개는 평균 3.7분·최대 9.8분, 비캐시 입력+출력 평균 528k·최대 3.6M 토큰이다. 지금까지 `interrupted` run은 2개(운영자 재빌드, 각 1.6분·약 72k)뿐이지만 §4.6은 그 attempt 전체를 처음부터 다시 했다. §17.5가 들어오면 `core/**`·`cmd/theora/**`를 바꾼 병합마다 run이 재시작되므로(2일간 merge 31회, 동시 attempt 최대 4) 재시작 비용은 "병합당 진행 중 attempt 전부"가 된다. 재개는 그 비용을 없애기 위한 것이다.

**원칙.** attempt 상태를 새로 저장하지 않는다. 지금 `runs`·`events`·worktree에 있는 것만으로 복원한다. 복원할 수 없으면 §4.6대로 reset한다 (attempt 소모 없음). 재개는 **`theora run` 시작 시** 한 번이며, 그 밖의 시점에 run을 이어 붙이는 경로는 §17.7-4(답을 받은 `ready` Task의 merge 재진입), §17.16(provider 실패 뒤 같은 attempt 재진입), §17.22-9(답을 받은 `ready` Task의 implement 재진입) 셋이다.

**중단 시 남는 것.** Ctrl+C·§17.5의 재시작은 열린 run을 `interrupted`로 닫고(§4.5) Task는 `running`으로 둔다. 프로세스가 죽으면 run은 `running`으로 남는다. 두 경우 모두 worktree·브랜치·`.owner`는 남는다 (`fail`은 `interrupted`에서 worktree를 지우지 않는다). 시작 시 먼저 §4.6처럼 열린 run 전부를 `interrupted`로 닫은 뒤 아래 재진입을 판정한다.

**복원 재료.** 현재 attempt(`tasks.attempt`)의 run 행에서 `stage=maestro`를 제외한 뒤: `base_commit`(prepare, §17.22-2·§17.32-1의 `continue`가 있으면 그 base), `candidate_commit`(마지막 capture 또는 §17.22-2의 merge `continue` candidate — merge 결과는 중첩 gate 검사 뒤 적용; `continue.kind:conflict`·`conflict_unresolved`면 비우고 `previous_candidate`를 기억한다). run result의 `after_abort`가 있으면 그 base·candidate가 `continue`보다 우선한다. `head_sync` note의 outcome이 `merged`면 worktree HEAD와 대조하고 그 `to`·`candidate`로 복원한다. capture result의 `synced`도 base·candidate를 갱신한다. round(가장 최근 run의 `round`; 마지막 merge·capture에 충돌 `continue`가 있거나 merge에 병합 tree `continue`가 있으면 round+1), 마지막 gate 출력·findings·dispositions(gate·review·implement run의 `result`), 질문·답(§4.4의 `note`). worktree 경로·브랜치는 attempt 번호로 결정된다 (§4.3-1). implementer 대화는 가장 최근 implement run의 events에서 복원한다:
1. 그 run의 마지막 `model_request`의 `Items` (요청 직전의 전체 대화. §7.5 축약·§17.4 compaction이 반영된 상태).
2. 그 뒤의 `model_response`가 있으면 그 `Items`를 붙인다.
3. 그 뒤의 `tool_result`를 `call_id`로 짝지어 붙인다. 결과가 없는 `function_call`은 제외한다 (§7.2의 incomplete 처리와 같은 규칙. 실행되지 않은 호출을 응답 없이 되돌려 보내지 않는다. 모델은 필요하면 다시 호출한다).
4. 끝에 user message `# Restart`를 붙인다: "프로세스가 재시작됐다. 마지막 기록 뒤의 tool 호출은 실행되지 않았을 수 있다. worktree는 그대로다. `git status`·`git diff`로 확인하고 계속하라." 이 메시지는 §7.2의 RoundMessage 자리에 들어가며 implement 도중 중단을 이어 갈 때만 보낸다. gate·review를 다시 실행한 뒤 fix round로 들어가는 경우(아래 표)는 `# Round n`만 보낸다 (복원한 대화 위에 새 round가 열리는 것이지 중단된 round를 잇는 것이 아니다). 둘을 함께 보내는 경우는 없다. 단, review-fix를 이어 가는 `# Restart` 메시지에는 submit의 disposition 의무 검증을 위해 현재 findings 본문을 함께 붙인다 (`# Round n` 제목은 붙이지 않는다).
implement를 이어 열기 직전에는 §17.32-2의 head sync를 한다. 깨끗하면 새 run의 `base_commit`과 round ≥ 2의 candidate를 갱신하고 `# Restart`에 sync 문장을 붙인다. dirty·pending merge·충돌은 편집과 이전 base를 그대로 둔다. 변경 없는 capture에서 gate 생략은 이 attempt의 같은 candidate에 succeeded gate run이 있을 때만 허용한다. sync된 candidate의 요청 없는 implement는 gate 전 review로 되돌아가지 않고 같은 round를 다시 열어 그 candidate를 gate한다.

`model_request`가 없는 implement run은 대화가 없는 것이다 (아래 표). `continued_from`만 있는 연속 run들도 요청이 없다면 모두 건너뛰어 이 판정을 하며, round 1은 대화와 이월 예산을 초기화하고 round ≥ 2는 그 round를 일으킨 gate·review부터 다시 실행한다.

**재진입 (현재 attempt의 가장 최근 run 기준).**

| 가장 최근 run | 재진입 |
| --- | --- |
| prepare | §4.6 reset (`ready`, attempt 유지). worktree는 지우지 않고 다음 prepare가 §17.22-4로 판정한다 (이어받기 도중 중단이면 그 완결 포함) |
| implement, `model_request` 있음 | 같은 attempt·round의 **새 implement run**(새 `runs.id`)을 복원한 대화를 Prior로 시작한다. result에 `"continued_from": <이전 run id>` |
| implement, `model_request` 없음, round 1 | packet을 다시 채우고(§7.7. prepare의 history와 같은 코드) implement를 처음부터 |
| implement, `model_request` 없음, round ≥ 2 | 그 round를 일으킨 stage부터: 직전 run이 gate면 같은 candidate로 gate 재실행, review면 review 재실행 (아래 두 행). 충돌 continuation이 연 round면 병합·대화·RoundMessage를 result에서 복원하고 round+1 implement로 간다 (§17.32-1) |
| capture | `capture_sync` note가 있는 interrupted run은 §17.32-2대로 같은 round의 새 capture run을 열어 worktree 상태로 durable result(`continue` 또는 `synced`)를 기록한다. 이 경우 아래 HEAD 차이 판정을 쓰지 않는다. 그 밖에는 worktree HEAD가 직전 `candidate_commit`(없으면 `base_commit`)과 다르면 커밋은 이미 됐다 → HEAD를 candidate로 삼고 gate로. 같으면 capture를 다시 한다. 충돌 round에서는 H가 HEAD의 조상이고 `MERGE_HEAD`가 없을 때만 커밋됨이다; 남은 편집은 capture한다. `conflict_unresolved`로 닫힌 capture면 같은 대화·표식 메시지로 round+1 implement를 연다 (§17.32-1) |
| gate (attempt 안) | 같은 candidate로 gate를 다시 실행한다. 실패하면 fix round이며 implementer 대화는 가장 최근 implement run에서 복원한다 |
| review | 새 reviewer 대화로 review를 다시 한다 (reviewer는 원래 매 round 새 대화다). packet의 `# Prior findings`는 이전 review run의 `result`와 implement run `result`의 dispositions에서 채운다 |
| merge·capture, `merge_conflict` + `continue.kind:conflict` | base=H·candidate 비움·previous_candidate=C로 복원하고 round+1 implement를 연다. 첫 요청 전 HEAD=C·`MERGE_HEAD` 없음이면 H 병합, 있으면 그대로; 요청이 있던 implement는 §17.2대로 대화를 잇는다 (§17.32-1) |
| merge (안의 gate 포함) | `git merge-base --is-ancestor <candidate> <branch>`가 참이면 병합은 이미 적용됐다 → `merged_commit` = 현재 통합 브랜치 head로 `AttemptMerged`. 거짓이면 §4.3-6을 6-1부터 다시 한다 (integration worktree는 §4.6대로 다시 만든다) |

복원 실패(worktree 또는 `.owner`가 없음, 브랜치가 없음, events를 읽거나 파싱할 수 없음, run 행이 §4.3 순서와 맞지 않음)는 WARN(`task`·`attempt`·사유)을 남기고 그 Task만 §4.6 reset이다. 다른 attempt 번호의 worktree는 prepare가 이어받을지 판정하고 이어받지 않을 때만 지운다 (§17.22-4). §17.16의 복원 실패는 reset이 아니라 같은 attempt의 prepare다.

**예산 이월.** §7.6의 예산은 run 단위다. 이어 가는 implement run은 같은 `(attempt, round)`의 앞선 implement run들이 쓴 만큼을 뺀 한도로 시작한다: `MaxTotalTokens − Σ(Input − CachedInput + Output)`, `MaxRunDuration − Σ(마지막 agent 실행 event(`model_request`·`model_response`·`tool_call`·`tool_result`)의 at − started_at)`. 합은 **`model_response` events의 `Usage`** 로 계산하되 provider·모델·계정이 직전 응답(앞 run의 마지막 응답 포함)과 다르면 비캐시 입력을 Σ에서 뺀다 (§17.15-4). 세 값이 없는 이전 event는 비교하지 않고, `Tried`와 `provider_tried` note는 usage 전용이라 Σ에 넣지 않는다. 이어 가는 run의 `PriorTarget`은 Prior를 만든 run의 마지막 응답의 세 값이다 (재시작·fix round 모두). `runs` 컬럼은 프로세스가 죽은 run에서 0이다. 기존 규칙에 따라 앞선 run 중 이어 간 run(`continued_from`이 있는 run)의 첫 응답 `Input − CachedInput`은 아래 규칙대로 그 run의 예산에서도 빠졌으므로 Σ에서도 뺀다 (두 번째 재시작이 첫 재독을 다시 부담하지 않는다). 단, 재시작 뒤 첫 요청은 복원한 대화 전체를 다시 읽고, 캐시가 식었으면 그 입력은 전부 비캐시다 (관측: 같은 프로세스 안에서 gate 뒤 round 2를 이어 간 첫 요청의 비캐시 입력이 p50 66k·p90 80k·최대 97k 토큰, 22건). 이 재독은 Task 탓이 아니므로 **이어 가는 run의 첫 응답은 `Output`만 예산에 더한다** (`Input − CachedInput`은 더하지 않는다. 캐시가 살아 있으면 어차피 0에 가깝다). 사용량 기록(events·`runs` 컬럼·§16.2)은 전액 그대로다. `agent.Spec`에 `Continued bool`을 두고 loop가 첫 응답에서만 이렇게 센다 (§17.4의 compaction 재독도 같은 규칙을 쓴다). 남은 한도가 0 이하면 새 run을 열고 즉시 `budget_exhausted`로 닫는다 (attempt 소모. 정직한 결과다). gate·review·merge는 이월하지 않는다 (reviewer 대화는 새로 시작하고 gate는 자기 timeout이 있다).

**바뀌지 않는 것.** attempt 번호(§4.1), `interrupted`가 attempt를 소모하지 않음(§4.4), 재기동 시 integration worktree 재생성(§4.6), `history`가 `interrupted` run을 `# Previous attempt`에서 건너뜀, provider backoff·auth pause가 메모리에만 있어 재시작 시 초기화되는 것. packet은 prepare에서 한 번 채운다는 §16.7-3의 문장은 재진입 시 다시 채우는 경우(`model_request` 없는 implement, review)에 한해 예외이며, 그때는 `goal update`로 바뀐 spec이 쓰인다. provider 실패 run의 history 처리는 §17.16-3이다.

**§17.5와의 계약.** 재시작하는 쪽이 할 일은 (1) 진행 중 engine을 ctx 취소로 멈추고 30s 안에 돌아오길 기다린 뒤 (2) `run.lock`을 놓고 (3) 같은 인자로 `theora run`을 다시 시작하는 것뿐이다. 재개는 새 프로세스의 시작 절차가 한다. 다른 신호·파일·명령은 없다. 이 절의 테스트에는 §17.2 안의 재시작(프로세스 교체 없이 engine을 멈추고 같은 store로 다시 `Run`)으로 충분하다.

**완료 조건.** `TestE2ERestartContinuesImplement`(implement 도중 중단 → 새 run이 복원 대화와 `# Restart`로 시작, worktree 유지, 한도가 줄어 있음), `TestE2ERestartRedoesGate`, `TestE2ERestartSkipsAppliedMerge`, `TestE2ERestartFallsBackToReset`(worktree 없음 → §4.6), `TestConversationFromEventsDropsUnansweredCalls`, `TestRestartCarriesBudget`(이월 뒤 한도 0 이하 → 즉시 `budget_exhausted`), `TestContinuedRunSkipsFirstInput`(첫 응답의 비캐시 입력은 예산에 안 들고 usage에는 든다). 변경 허용 경로: `core/engine/`, `core/agent/`(`Spec.Continued`와 budget), `core/store/runs.go`·`events.go`(attempt별 run·event 조회가 필요하면), `docs/core/DESIGN.md`(§1.1 마지막 항목, §1.2 표 첫 행, §1.3, §4.6, §7.6, §15의 "재개" 문장을 이 절을 가리키게 고친다), `docs/core/TASKS.md`. 식별자에 `resume`·`recover`·`replay`·`preserved`를 쓰지 않는다 (§3.2).

### 17.3 UI 쓰기 동작

**구현 전 (base `core/p2` 2026-10-06).** `task answer`·`task retry`의 본체는 store가 아니라 `cmd/theora/tasks.go`다: `.theora/data/task.lock`(O_EXCL, 프로세스 간) → retry면 `store.DependenciesDone` 조회 → `graph.Next` → answer면 `note` event append → `ApplyTransition`. note와 전이는 별도 호출이며 파일 lock이 둘을 묶는다 (`2dbb082c` 기준). `goal close`(§16.7-5)는 이미 `core/store/goal_close.go`의 `CloseGoal(ctx, goal, reason) (int, error)`가 **단일 트랜잭션**으로 있고 `cmd/theora/tasks.go`가 부른다. `goal update`도 `store.UpdateGoal(ctx, data)` 한 트랜잭션이다. engine은 자기 전이에 `task.lock`을 잡지 않으며 store의 `ApplyTransition`이 트랜잭션 안에서 전이를 다시 검증하므로 다른 프로세스의 쓰기와는 이미 공존한다.

**동작 계층을 store로 내린다.** answer·retry를 `core/store`의 메서드로 옮겨 각각 **SQLite 트랜잭션 하나**로 만들고, 기존 `CloseGoal`·`UpdateGoal`에는 호출자 표시 `by`를 더한다. CLI·UI·§17.5 Maestro(engine 안)가 같은 넷을 부른다. `now`는 store가 `time.Now`로 잡는다 (§3.2의 시계 주입 금지는 engine·agent에만 걸린다. 기존 `CloseGoal`과 같다).

```go
func (s *Store) Answer(ctx, ref graph.TaskRef, text, by string) error        // 새 메서드. needs_input blocked만. operator_answer note + Answer 전이를 한 트랜잭션에
func (s *Store) Retry(ctx, ref graph.TaskRef, by string) error               // 새 메서드. blocked → ready(의존이 남았으면 pending, §4.2), attempt 0. 의존 조회도 같은 트랜잭션 안. operator_action note 포함
func (s *Store) CloseGoal(ctx, goal, reason, by string) (int, error)         // 기존 메서드에 by를 더한다. running Task가 있으면 거부. 바꾼 Task 수
func (s *Store) UpdateGoal(ctx, data []byte, by string) (int, error)        // 기존 메서드에 by를 더한다 (§16.7-3)
```

검증은 지금과 같다 (`graph.Next`가 전이를, store가 트랜잭션 안에서 다시). 빈 답·빈 사유·빈 `by`는 인자 오류다. `by`는 `human` 또는 `maestro`뿐이다. `task.lock`은 트랜잭션이 대신하므로 **지운다**. `cmd/theora/tasks.go`는 인자 처리와 종료 코드만 남는다 (인자 오류 2, 전이 거부·그 밖 1. 지금과 같다).

**요청.** `theora ui`는 GET에 더해 아래 세 경로와 §17.5의 `/task/tell`에 POST를 받는다. 본문은 `application/x-www-form-urlencoded`, 응답은 `text/plain`.

| 경로 | 필드 | 성공 |
| --- | --- | --- |
| `POST /task/answer` | `task`=`<goal>/<task>`, `text` | 200 `ok` |
| `POST /task/retry` | `task` | 200 `ok` |
| `POST /goal/close` | `goal`, `reason` | 200 `closed <n> tasks` |

오류: 인자·형식 오류 400, store가 전이를 거부(blocked가 아님, needs_input이 아님, running Task가 있음, 없는 Task) 409, 그 밖 500. 본문은 오류 문자열 한 줄이다. 쓰기 경로에 GET은 405(`Allow: POST`), 다른 경로에 POST는 지금처럼 405(`Allow: GET`).

**위조 방지.** 기존 Host 검사(§16.1)에 더해, POST에 `Origin` 헤더가 있으면 `http://127.0.0.1:7470` 또는 `http://localhost:7470`이어야 한다. 아니면 403. 브라우저는 POST에 항상 `Origin`을 보내므로 다른 사이트의 form·fetch는 여기서 막힌다 (`Origin: null`도 막힌다). `Origin`이 없는 요청(curl 등 로컬 비브라우저)은 허용한다. 같은 사용자가 CLI로 할 수 있는 일이다. `Content-Type`이 위 형식이 아니면 400. 세션·토큰·쿠키는 두지 않는다. 바인드는 여전히 127.0.0.1만이다. §13의 "`theora ui`는 읽기만 한다"를 "CLI가 하는 answer·retry·goal close·tell 네 동작만 쓴다"로 고친다.

**페이지.** 상태 표는 5초마다 다시 그려지므로(§16.7 관측 5) 입력 폼을 표 밖에 둔다: 표 아래 폼 하나(`task` 입력칸 — 표의 Task id를 누르면 채워진다 —, `text` textarea, `Answer`·`Retry` 버튼)와 `goal`·`reason`·`Close` 폼 하나. 동작 뒤 응답 본문을 폼 옆에 쓰고 즉시 `poll()`한다. 꾸밈 없음. (§17.11-2의 상세 패널이 이 폼을 대체한다. 네 POST 경로와 위조 방지는 그대로다.)

**동시 `theora run`.** 바뀌는 것이 없다. engine은 tick마다 DB를 다시 읽으므로 answer·retry로 `ready`가 된 Task는 다음 tick에 시작된다 (§17.8이 쓰기 뒤 wake를 보내 그 tick을 바로 당긴다). `running` Task에는 어떤 동작도 전이 표(§4.2)가 거부한다.

**기록.** 사람의 지시는 `events`에 남아야 한다 (§5: events가 유일한 실행 증거다). `Answer`는 지금처럼 `operator_answer` note를 남기고(engine이 읽는다), `Retry`·`CloseGoal`·`UpdateGoal`은 영향받는 각 Task의 가장 최근 run에 `note` `{"operator_action":{"by":<by 인자>,"action":"retry"|"close_goal"|"update_goal","reason"|"changed":..}}`를 같은 트랜잭션 안에서 append한다. `Answer`의 `operator_answer` payload에도 `by`를 더한다 (engine의 `operatorAnswer`는 `Question`·`Answer`만 읽으므로 호환된다). run이 하나도 없는 Task(시작 전)는 note를 받을 곳이 없으므로 `tasks` 행의 변경 자체가 기록이다. `by`는 호출자가 준다 (CLI·UI는 `human`, §17.5 Maestro는 `maestro`). `theora log`는 이 note를 다른 note처럼 보인다. `UpdateGoal`의 `changed`는 변경된 레코드의 새 `title`·`spec`을 `goal`·`task` 객체로 담는다. Goal 레코드 변경은 그 Goal의 모든 Task에 영향을 주며, Task만 바꾸면 바뀐 Task에만 기록한다. 변경 없는 update는 note도 남기지 않는다.

**완료 조건.** `TestStoreAnswerIsOneTransaction`(note 없이 전이만 남는 경우가 없다), `TestStoreCloseGoalRefusesRunning`(기존 동작 유지 + `by` note), `TestStoreWritesRecordBy`(넷 모두 note에 `by`), `TestUIAnswerRetryClosePost`(CLI와 같은 결과·같은 오류 문구), `TestUIRejectsForeignOrigin`(403), `TestUIWriteNeedsPost`(GET → 405), 기존 `TestUIServesStatusLogAndRunState`의 405 단언 유지. 변경 허용 경로: `core/store/`, `cmd/theora/tasks.go`·`ui.go`·`ui.html`·`ui_test.go`·`main.go`, `docs/core/DESIGN.md`(§10, §13, §16.1의 "상태를 바꾸는 경로는 없다"), `docs/core/TASKS.md`. `cmd/theora`는 지금 약 1,015줄이며 tasks.go가 줄고 ui.go가 늘어 1,200 안에 들어야 한다.

### 17.4 축약 개선 (§7.5)

**§7.5가 하는 일.** 요청 직전 대화(`items`)의 총 문자 수가 `max_input_chars`를 넘으면 가장 오래된 `function_call_output`부터 `Output`을 `[elided: N bytes of <tool> output]`로 바꾼다. Theora 자체 로직(`core/agent` `elideInput`)이며 provider 기능이 아니다. 정보를 버릴 뿐 "무엇이 있었는지"도 남기지 않으므로 모델은 지운 파일을 다시 읽는다.

**관측 (2026-10-06, `core.sqlite3`, implement·review run 117개, 요청 3,215건).** 요청은 `gpt-5-codex` 1건을 빼면 전부 Codex `gpt-6.1-sol`이다. Claude·xAI는 live smoke 외에 implement·review run이 없어 아래 수치는 Codex만의 것이다. 축약된 요청 2,057건(64%). provider가 서버 쪽에서 입력을 줄인 징후는 없다: 요청 payload 길이 / 응답 `Input`이 최소 2.77·p10 2.93·p50 3.23(축약 요청), 최소 2.82·p50 3.73(무축약)으로 안정적이라 보낸 전부가 세어졌다 (서버가 잘랐다면 이 비율이 치솟는다. 이 비율은 절삭 판정용이며 상한 계수는 §17.1의 Items 기준 2.4다). §8.2 본문은 `truncation`을 보내지 않으므로 Responses 기본값 `disabled`(초과 시 400)이고, §16.4의 Claude 본문에도 절삭·compaction 옵션이 없다. 요청 단위 캐시 적중(`CachedInput / Input`)은 **무축약 0.916(1,157건, 평균 입력 29k 토큰), 축약 0.952(2,057건, 평균 51k)** 다. §17 초안의 가설(축약 지점이 밀려 prefix가 캐시를 놓친다)은 요청 단위에서도 확인되지 않았다. run당 요청 수 p50 18·p90 66·최대 91, 대화 항목 수 p50 68·p90 151·최대 196. 축약은 `max_input_chars` 400k(≈100k 토큰, 최대 입력 106,395)에서 일어났다.

**출처.** 세 설계를 비교해 장치를 골랐다 (2026-10-06).
- igor-sir `main`의 2026-07-17 원안(`src/compaction.ts` 256줄): 직전 응답 usage로 계측, 1단계 **제자리 스텁**(`[compacted 12.4KB] bash: cargo test`처럼 도구명·크기·머리 80자, 모델 호출 0), 2단계 자유 요약(fail-open). 근거는 auto-relay 실측(세션 컨텍스트 15K→349K, 150K~350K 구간의 출력 병리, 부피의 지배 성분은 오래된 tool_result).
- igor-sir `codex/archive-rpc-current-20260803`의 2026-07-29 repeatable checkpoint(`docs/design/IG18-CONTEXT-COMPACTION.md`, 1,558줄): 완결 causal group 단위 제거, provenance로 보호, **구조화 checkpoint delta**(11개 필드, strict schema)를 이전 checkpoint와 merge(결정·제약은 합집합, 상태·blocker·남은 일은 교체), 완료 효과는 모델 텍스트가 아니라 tool receipt에서 기계 생성, **fail-closed**, append-only ledger와 복구 CLI, A/B 평가 corpus. 9월의 `astra-compaction-780k`는 872K 윈도우 모델에 high-water 780K·checkpoint 50K를 두었다 ("다음 입력·도구 결과·출력에 92K를 남긴다").
- Theora `legacy-core`의 Context Paging(`docs/context-and-compaction.md`): 요약 없이 완결 group의 가장 오래된 prefix를 보관 manifest로 page-out하고 모델이 `source.read`로 되찾는다. 큰 tool 결과는 상시 2 KB 발췌 + exact-open 참조. 측정값은 없었다.

**비용 모델 (2026-10-06 사용자 확인).** 캐시 적중 입력도 요금이 있다 (쌀 뿐이다). 줄여야 할 순서는 비캐시 입력, 캐시 포함 전체 입력(= 요청 수 × 그 시점 문맥), 출력이다. p2-ops implement는 요청 396개에 전체 입력 19.6M·비캐시 1.2M·요청당 평균 문맥 49.5k였고, 문맥을 가장 많이 차지한 것은 `read_file` 115회 943k자였다. 그래서 이 절의 장치는 셋 다 비용 지렛대다: compaction은 요청당 문맥을, 병렬 호출은 요청 수를, 되찾기는 다시 읽는 양을 줄인다. `store:true`(서버 측 대화 상태)는 청구 토큰을 줄이지 않고 events 기반 복원(§17.2)과 provider 균일성을 깨므로 쓰지 않는다 (§8.2 `store:false` 유지).

**결정.** §7.5를 세 장치로 바꾼다. 요약 대신 되찾기만 두는 legacy 방식은 택하지 않는다 (Theora의 tool 결과는 worktree를 다시 읽으면 되는 것이 대부분이라 보관소가 필요 없고, 결정·열린 문제는 되찾기로 복원되지 않는다). 대신 되찾기는 tool 하나로 얻는다.

**1. 계측.** 트리거는 문자 수가 아니라 **직전 응답의 `Usage.Input`**(provider가 센 서빙 컨텍스트. Codex는 `input_tokens` 전체, Claude는 §16.4대로 세 입력 합)이다. 응답마다 기록해 두고 다음 요청 전에 판정한다. 수위는 역할의 `context_tokens`(§17.1)의 **50%** 다 (`gpt-6.1-sol` 525,000, `grok-4.7` 250,000, Opus 500,000). 두 조건 중 하나면 compaction한다: (a) 직전 응답 `Input ≥ 0.5 × context_tokens`, (b) 요청 직전 `inputChars / 2.4 ≥ 0.5 × context_tokens` (b는 run의 첫 요청과, 직전 응답 뒤 tool 결과가 붙어 커진 경우를 잡는다. 보수 환산이라 실제보다 먼저 걸린다). 출력·reasoning 토큰은 세지 않는다. low-water는 윈도우의 **25%**(compaction 뒤 raw로 남는 양. `gpt-6.1-sol` 262,500), checkpoint 상한은 윈도우의 5%(토큰 환산 2.4자. `gpt-6.1-sol` 52,500). 세 비율은 상수이며 설정 키가 아니다. 90%에서 한 번보다 50%에서 두 번을 택한 이유(2026-10-06): 의도(packet)는 어느 수위든 보호되고, delta는 매번 원문에서만 만들어 기계 merge하므로 횟수가 늘어도 손실이 누적되지 않으며, 구간이 짧을수록 결정 하나당 요약 충실도가 높고, 요청당 캐시 입력은 수위에 비례해 비용도 싸다. 실제 비교는 A/B 도구(자가개선 단계)가 생기면 90/45 대 50/25로 한다. §17.1의 문자 상한(`context_tokens × 2.4`)은 그대로 마지막 하드캡이다.

**2. 2단계 compaction (checkpoint).** 1의 조건이 되면 다음 요청 전에 한 번 실행한다. 같은 관측으로 두 번 arm되지 않는다. planner는 **순수 함수** `planCompaction(items, window) (plan, error)`이고 요약 요청은 주입된 함수로 받는다 (아래 A/B 평가를 나중에 붙이기 위해서다).
- **보호.** `items[0]`(packet), 종류별 가장 최근 `# Round n`·`# Restart`·`# Operator answer`·`# Direction check` 메시지(engine이 넣은 user message. 그보다 오래된 round 메시지는 제거 대상), 결과가 없는 `function_call`이 든 group, 가장 최근 완결 group, 이전 `# Checkpoint` 메시지(merge 재료로 쓰고 새 것으로 교체). 메시지에 provenance 필드를 두지 않고 engine이 넣는 메시지의 제목(`# `로 시작)으로 가른다. loop가 넣는 안내문("submit 또는 tool을 호출하라" 등)은 보호하지 않는다.
- **단위.** causal group = 응답 하나의 items(reasoning·message·function_call)와 그 `function_call_output`들. group을 가르지 않는다 (5의 병렬 호출로 group 하나에 호출이 여럿일 수 있다).
- **범위.** 보호 대상을 뺀 나머지 중 **가장 오래된 완결 group부터** 제거하며, 남는 것(보호 + 유지 suffix)의 `chars/2.4 + checkpoint 상한`이 low-water 이하가 되는 가장 작은 제거로 멈춘다. 제거할 group이 없거나 보호 대상만으로 low-water를 넘으면 compaction 실패(아래).
- **checkpoint 메시지.** `items[0]` 바로 뒤에 user message `# Checkpoint` 하나. JSON이며 두 부분이다.
  - **기계 생성 (agent가 직접).** `changed_files`: worktree에서 `git status --porcelain`과 `git diff --stat <base_commit>`(§7.3 `diff`가 쓰는 `readGit`). 둘 다 비면 빈 배열 `[]`, 하나라도 있으면 두 출력을 그 순서로 담는다(빈 쪽도 자리를 지킨다). `commands`: 제거된 group의 `run` 호출마다 `{call_id, argv, exit}`(`[exit N]` 줄에서). `rounds`: 제거된 `# Round n` 메시지마다 `{round, kind: gate|review, passed|findings 수}`. `retired_outputs`: 제거된 모든 tool 호출의 `{call_id, tool, args 머리 80자, bytes}` (되찾기 locator. legacy의 archive 목록에 해당). `generation`: 몇 번째 checkpoint인지.
  - **모델 생성 (delta).** 같은 role·provider·model·effort로 **별도 요청 하나**, tools 없음, instructions는 코드 상수: "제거되는 기록에서 다음 필드의 **증분**만 JSON으로 적어라: `decisions`(내린 결정과 거절한 선택), `open_findings`(아직 안 고친 gate 실패·finding), `blockers`, `remaining_work`, `notes`(파일·심볼 경로 등 다시 찾기 어려운 사실). 바꾼 파일과 실행 결과는 적지 말라 (런타임이 만든다). 갱신 없는 필드는 null, 비우려면 빈 배열". 입력은 제거되는 items를 텍스트로 직렬화한 user message 하나(`reasoning`의 `Raw` 제외, 이전 checkpoint 제외). 응답 text를 JSON으로 파싱하며 모르는 필드·`changed_files` 등 기계 필드는 거부한다. 요청의 출력 스키마·입력 머리는 §17.17이다.
  - **merge.** 이전 checkpoint가 있으면 `decisions`·`notes`는 중복 제거 합집합, `open_findings`·`blockers`·`remaining_work`는 delta가 null이 아니면 교체. `commands`·`rounds`·`retired_outputs`는 이어 붙인다 (checkpoint의 5% 문자 상한을 넘으면 세 목록에서 오래된 항목부터 접어 생략 개수만 남긴다. 모델 필드와 changed_files만으로 상한을 넘으면 실패한다).
- **결과.** `items = [items[0], # Checkpoint, 유지 suffix...]`. 제거된 reasoning item은 사라진다 (유지 suffix의 것은 그대로).
- **실패 = run 실패 `compaction_failed`** (§4.4 enum에 추가. attempt 소모, salvage 저장. igor-sir 2세대의 fail-closed와 같다. 조용히 절삭해 계속 가지 않는다). 실패 사유: 제거할 group 없음, 보호 대상만으로 초과, 요약 응답이 incomplete(출력 상한 포함) 또는 schema 불일치, checkpoint가 상한 초과, 결과가 줄지 않음. 요약 요청의 provider 오류는 다른 요청과 같다 (`provider_unavailable`·`provider_rejected`). 재시도는 없다 (사용자 결정 2026-10-06: 실패면 멈춘다). 별도로, provider가 **컨텍스트 초과**를 돌려주면(Codex는 400이 아니라 HTTP 200 스트림의 `response.failed`에 `error.code` `context_length_exceeded`(§17.1 실측. 지금 §8.2의 SSE 처리는 `error.message`만 읽으므로 `error.code`도 읽어 `Response`에 담는다), Claude는 400 본문 "prompt is too long"(미실측. 문서상의 문자열)) 지금의 §8.2·§16.4는 그것을 `provider_rejected`로 보아 engine이 인증 실패처럼 admission을 멈춘다. 이것을 run 실패 `budget_exhausted`로 분류한다 (attempt 소모, 다른 Task는 계속). 이 분류는 compaction 유무와 무관한 결함 수정이며 첫 Task에 넣는다.

**3. 1단계 스텁 (지금의 elision, 마지막 방어선).** compaction 뒤에도, 또는 compaction이 아직 arm되지 않았는데 `inputChars`가 §17.1의 문자 상한을 넘으면 지금처럼 가장 오래된 `function_call_output`부터 바꾸되 스텁에 "무엇이 있었는지"를 남긴다: `[elided: N bytes of <tool> output; <args 머리 80자>; read_output "<call_id>"]`. 그래도 넘으면 `budget_exhausted` (지금과 같다).

**4. 되찾기 tool `read_output`.** 둘 다 역할. 인자 `call_id`, `offset?`, `limit?`(줄 단위, `read_file`과 같은 기본·상한). checkpoint의 `retired_outputs`나 1단계 스텁에 적힌 `call_id`의 **`events`에 저장된 `tool_result` 원문**(§7.4 상한이 적용된 것)을 돌려준다. 같은 Task의 모든 run에서 찾는다 (§17.2 재개 뒤 이전 run의 것도). 모르는 `call_id`는 거부. `agent.Spec`의 콜백 `ReadOutput(callID) (string, error)`을 engine이 store 조회로 채운다 (agent → store import 금지 유지). legacy의 `source.read`가 하던 일을 보관소 없이 `events`로 한다.

**5. 병렬 tool 호출.** §8.2 본문의 `parallel_tool_calls`를 `false`에서 **`true`** 로 바꾼다 (xAI 본문도 같다. Claude는 원래 응답당 여러 `tool_use`를 낸다). §7.2 루프는 이미 응답의 호출을 순서대로 실행하고 종료 tool 뒤의 호출을 무시하므로 바뀌는 코드는 본문 한 필드다. 효과는 요청 수 감소이며 캐시 포함 전체 입력이 그만큼 줄고, 직전 응답의 reasoning·호출 항목이 요청마다 새로 들어가는 비캐시 몫도 호출 수만큼 나뉜다. 쓰기 호출이 섞여도 순서 실행이라 의미는 같다. §17.4의 group 정의(응답 하나 = group 하나)는 이미 다중 호출을 전제한다.

**6. 부분 읽기와 출력 꼬리.** 관측(2026-10-06, implement·review run 117개): `read_file` 1,163회·8.7MB로 tool 출력의 절반이고(`run` 525회·3.7MB, `search` 262회·1.0MB), 73%가 이미 `offset`·`limit`를 쓰지만 `limit` 2000(= 사실상 전체 읽기)이 28회, 같은 파일을 한 run에서 다시 읽은 것이 139회, 상한에 잘린 tool 결과가 127건이다. 세 가지를 바꾼다.
- `read_file` 결과 첫 줄에 `<path>: <전체 줄 수> lines, showing <a>-<b>`를 붙인다. 모델이 파일 크기를 알고 범위를 고르게 한다. 기본 `limit`를 400에서 **200**으로 내린다 (출력 p50 4.4KB ≈ 100줄). 최대 2,000은 그대로다.
- 역할 계약(§12 두 파일): "`search`로 위치를 찾고 그 주변만 읽는다. 전체 읽기는 200줄 이하 파일만. 이미 읽은 범위를 다시 읽지 않는다. 서로 의존하지 않는 읽기·검색은 한 응답에 여러 호출로 낸다 (5의 병렬 호출. 요청 하나로 끝난다). checkpoint 뒤 지워진 tool 출력은 `read_output`으로 되찾는다". 다중 범위 인자는 두지 않는다 (병렬 호출이 같은 효과를 낸다).
- §7.4의 `run`·`search` 잘림을 **머리 1/4 + 꼬리 3/4**로 바꾼다 (지금은 꼬리를 잘라 `[exit N]`만 남긴다. `go test`의 FAIL과 요약은 끝에 있어 모델이 실패를 못 보고 다시 돌린다). 잘린 자리에 `[truncated N bytes]`를 넣는다. `diff`는 지금처럼 끝을 자른다 (순서가 의미다).

**7. prefix cache 유지 (사용자 원칙 2026-10-06).** 첫째, compaction 전까지 prefix cache는 깨지지 않는다. 둘째, compaction 뒤에도 가능한 만큼 유지한다.
- **compaction 전까지 `items`는 append-only다.** 기존 항목을 바꾸는 것은 compaction뿐이다. 지금 허용되는 변경 중 마지막 응답 안의 제거(§7.2의 incomplete·종료 tool 뒤 호출 제거)는 꼬리라 prefix를 깨지 않으므로 그대로다. §7.5 스텁(3)은 기존 항목을 바꾸지만 compaction이 50%에서 먼저 돌므로 compaction을 못 돈 예외 경로에서만 실행된다. `instructions`·tool 목록은 run 안에서 바이트가 같다 (지금도 그렇다).
- **캐시 키를 attempt 단위로 고정한다.** 지금 Codex 요청의 `session_id` 헤더는 `runs.id`라 round·재개마다 바뀌어 provider가 캐시를 다른 곳에서 찾을 수 있다 (round 2 첫 요청의 비캐시 입력 p50 66k·max 97k의 유력한 원인. §17.2 관측). `agent.Spec.CacheKey` = `<goal>/<task>/a<attempt>/<role>`을 두고 §8.2 헤더 `session_id`와 본문 `prompt_cache_key`에 같은 값을 보낸다 (xAI 본문도 같다. Claude는 내용 기준이라 키가 없다). 같은 attempt·같은 역할의 모든 round·재개 run이 같은 키를 쓴다. reviewer는 instructions·대화가 다른 prefix 계열이라 `/reviewer`로 갈라지고, Maestro run은 `<goal>/<task>/maestro`다.
- **compaction 뒤 packet까지의 prefix는 그대로다.** checkpoint는 `items[0]` 뒤에 들어가므로 `instructions`·tools·packet은 바이트가 같다. Codex는 자동 prefix 일치로 그만큼 적중한다. Claude(§16.4)는 경계가 있는 prefix만 재사용하므로 **packet 메시지의 마지막 block에도 `cache_control`을 둔다** (system, packet, 마지막 message의 셋. 상한 4). compaction 뒤 첫 요청은 instructions+packet만 적중하고 나머지는 새로 쓴다 (감수하며, 그 비캐시 입력은 예산에서 뺀다. 아래).
- 측정: round 2 첫 요청과 재개 첫 요청의 비캐시 입력(키 고정 전후), compaction 뒤 첫 요청의 `CachedInput`(packet 길이 이상이어야 한다).

**기록과 예산.** 요약 요청·응답은 같은 run의 `model_request`·`model_response` event이고, 그 앞에 `note` `{"compaction":{"generation":n,"removed_items":..,"input_before":<직전 Input>,"chars_after":..,"checkpoint":<JSON>}}`를 남긴다. 직전 `model_request`에 compaction 전 items 전체가 있으므로 복구 자료는 따로 두지 않는다 (`theora log`로 본다). usage는 run에 전액 합산되나(§16.2 변경 없음), **요약 요청의 비캐시 입력과 compaction 뒤 첫 응답의 비캐시 입력은 §7.6 예산에 더하지 않는다** (§17.2의 재시작 재독과 같은 규칙. 둘 다 Task 탓이 아닌 재독이다. 출력은 더한다). Claude provider의 prefix cache는 checkpoint 지점부터 다시 쌓인다 (감수한다). 재개(§17.2)는 영향받지 않는다.

**가져오지 않은 것 (지금은).** igor-sir의 **A/B 평가 corpus**는 자가개선 Analyst(§1.3) 단계에서 필요해지므로 그때 붙인다. 그래서 planner를 순수 함수로, 요약 요청을 주입으로 둔다 — corpus를 events의 `model_request`에서 만들어 두 planner를 같은 입력으로 돌릴 수 있게. 복구 CLI는 다음 attempt의 salvage가 대신한다. legacy의 보관 manifest·generation chain·park은 events와 `compaction_failed`가 대신한다. 메시지 provenance 필드는 제목으로 충분하다.

**측정.** 이 절이 병합된 뒤 첫 Goal(implement run 20개 이상)의 events로 아래를 재어 이 절에 적고 수위(50%·25%·5%)를 조정한다. SQL로 구하며 CLI는 늘리지 않는다.
- run당 compaction 횟수, 요약 요청의 토큰, `compaction_failed` 수와 사유, 1단계 스텁이 실행된 요청 수, 입력 초과 `budget_exhausted` 수.
- 요청 수, 요청당 `CachedInput / Input`, 비캐시 입력과 캐시 포함 전체 입력의 run당 합 (compaction·병렬 호출 전후. p2-ops 기준값: 요청 396, 전체 19.6M, 비캐시 1.2M).
- `read_file` 바이트와 호출 수의 run당 합, `limit` 2000 호출 수, 같은 파일 재독 수, 잘린 `run` 결과 수 (기준값은 위 관측).
- `read_output` 호출 수와 그중 checkpoint 뒤에 같은 경로를 `read_file`로 다시 읽은 횟수.
- Claude·xAI를 implement에 쓰는 첫 Goal에서 provider별로 반복한다.

**완료 조건.** `TestCompactionTriggersAtHalfWindow`(직전 Input 또는 chars 추정이 50% 이상 → 다음 요청 전 1회, 재arm 없음. 윈도우별 세 값), `TestCompactionKeepsCallPairs`, `TestPlanCompactionIsPure`(같은 items·window → 같은 plan, 부작용 없음), `TestCompactionProtectsPacketAndLatestRound`, `TestCheckpointMechanicalFields`(changed_files·commands·retired_outputs가 git과 tool 결과에서 나오고 모델 delta의 같은 키는 거부), `TestCompactionMergesCheckpoints`(합집합·교체·null 규칙), `TestCompactionFailureFailsRun`(`compaction_failed`, salvage, attempt 소모), `TestCompactionCostExcludedFromBudget`, `TestElisionStubKeepsHead`, `TestReadOutputReturnsRetiredResult`(이전 run의 것 포함, 모르는 id 거부), `TestCodexBodyEnablesParallelToolCalls`, `TestContextOverflowIsBudgetExhausted`(Codex·Claude 400 본문 fixture → `budget_exhausted`, admission 정지 없음), `TestReadFileHeaderAndDefaultLimit`, `TestRunOutputKeepsTail`, `TestItemsAppendOnlyUntilCompaction`(compaction 전 요청들의 `model_request` Items가 서로 prefix), `TestCodexCacheKeyStablePerAttempt`(round·재개 run의 `session_id`·`prompt_cache_key`가 같다), `TestClaudePacketCacheBreakpoint`. 변경 허용 경로: `core/agent/`, `core/engine/`(`ReadOutput` 콜백, `compaction_failed` 처리), `core/store/events.go`(`call_id`로 `tool_result` 조회), `core/codex/`·`core/claude/`(본문 필드, 400 분류), `roles/implementer/agent.md`·`roles/reviewer/agent.md`, `core/graph/`(failure enum), `docs/core/DESIGN.md`(§4.4 enum·분류, §7.3 tool 표와 `read_file` 기본값, §7.4 잘림 규칙, §7.5 본문, §7.6 예산 제외 규칙, §8.2 `parallel_tool_calls`·`session_id`·`prompt_cache_key`와 400 분류, §16.4 cache_control 위치, §16.4 오류 분류, §1.2 표의 "Context Paging" 행), `docs/core/TASKS.md`. Task는 셋 이상으로 쪼갠다: 병렬 호출·캐시 키·400 분류·부분 읽기·출력 꼬리, 스텁·`read_output`·계측, checkpoint·merge·실패 처리.

### 17.5 Maestro

`OPERATOR-BRIEF.md` 3~5절(감시, 상태별 행동, 후속 Goal)과 4절의 "run 프로세스 종료 → 재시작"을 `theora run` 안으로 옮기고, 사람이 Maestro에게 말을 거는 통로를 둔다. 6절 중 사용 확인·증거 파일과 브라우저 로그인은 사람의 몫으로 남고, `main` PR·리뷰·병합은 §17.9의 release가 한다. 설정 변경(`max_parallel_tasks`, `roles.*.model`)도 사람이 한다 (Maestro는 설정 파일을 쓰지 않는다).

**판단 주체.** 읽고 판단해야 하는 것은 **세 번째 역할 `maestro`**(모델)이고, 그 밖은 engine·`cmd/theora`의 규칙이다. §1.3의 "역할 추가" 금지는 이 역할에 한해 푼다.

| 관측 | 주체 |
| --- | --- |
| `needs_input` | maestro 역할. §17.7의 `main_checkout_dirty` 질문도 `needs_input`이며 Maestro는 답하지 않고(`stash`는 사람만, §17.7-3) 필요한 정리를 적어 `escalate`만 한다 (자동 재시도 루프 없음) |
| 그 밖의 `blocked` (attempt 소진 전부. `closed: `는 제외) | maestro 역할. 고칠 수 없는 것은 무엇을 해야 하는지 적어 `escalate`한다 |
| 사람의 `task tell` (아래) | maestro 역할 |
| `provider_unavailable` backoff, `provider_rejected` 인증 대기, `push failed`, engine 종료 오류 | 규칙. 지금처럼 처리하고 `run.state`에 적어 `status`·UI에 보인다 (아래 "상태 표시") |
| 통합 브랜치에 `core/**`·`cmd/theora/**`·`go.mod`·`go.sum` 변경이 병합됨 | 규칙: 재빌드·재시작 |
| engine 프로세스 종료(panic, 종료 오류) | 규칙: 감독 프로세스가 다시 띄운다. 10분 안에 3회 연속이면 **부모가 Maestro에게 묻는다** (아래) |

**Maestro 재량 (사용자 결정 2026-10-07 저녁).** needs_input을 사람에게 넘기는 일을 줄인다. 2026-10-07의 두 escalate 중 `console-write`(SaveRoles와 상속 규칙 충돌)는 Maestro가 implementer 제안대로 답해도 결과가 같았고, `quota-source`(refresh lock)는 implementer의 우회안(guard 파일·플랫폼 예외)이 아니라 설계 변경(UI가 refresh하지 않음)이 답이었다. 그래서 다음은 Maestro가 직접 `answer`(필요하면 먼저 `update_goal`)한다: (a) DESIGN·TASKS 규칙끼리 충돌하고 Task 범위 안의 가장 단순한 수정으로 풀릴 때. 그 Task의 touches에 `docs/core/DESIGN.md`가 있으면 `update_goal`로 충돌한 절을 변경 허용 경로에 더해 같은 PR에서 고치게 한다. (b) 일을 쪼개는 대신 크기 상한을 올릴 때 (touches에 `core/policy/`가 있을 때. 2026-10-07 사용자 결정 "상한을 올리지 쪼개지 않는다"). (c) 이름·문구·경계 사례 같은 구현 세부. 계속 `escalate`하는 것: §3.2 규칙의 예외(플랫폼 분기, goroutine, 새 의존성), touches를 크게 벗어나는 경로·새 파일, 사용자에게 보이는 동작·화면 선택, 비용(모델·effort·service tier), 인증·보안, 그리고 제안된 패치가 더 깊은 설계 문제를 우회하는 경우(우회안을 승인하지 않고 그 아래의 선택을 올린다). Maestro의 `answer`는 첫 줄을 결정 한 문장으로 쓰고, 사람은 받은편지함·Telegram의 "🧭 Maestro 결정"(§17.11-2·17.11-4)으로 사후에 보고 이의가 있으면 `task tell`로 뒤집는다. 역할 계약 `roles/maestro/agent.md`가 같은 목록을 갖는다.

**Maestro run.** Task 하나에 대한 `runs` 행이며 `stage='maestro'`, `attempt`는 Task의 현재 attempt (`retry` 뒤 0인 경우도 그대로), `round`는 그 Task의 몇 번째 Maestro run인지(1부터). §5의 `runs.stage` CHECK에 `maestro`를 더한다. CHECK는 ALTER로 바꿀 수 없으므로 open 시 `sqlite_master`의 `runs` 정의에 코드의 stage 목록 중 빠진 값이 있으면 한 번 재구성한다 (`PRAGMA foreign_keys=OFF` → 트랜잭션: 새 정의로 `runs_next` 생성, `INSERT … SELECT * FROM runs`, `DROP TABLE runs`, `ALTER TABLE runs_next RENAME TO runs` → `foreign_keys=ON`). `run`·`ui`가 동시에 열어 충돌하면 다시 읽어 코드의 stage 목록이 모두 있으면 성공으로 본다. 재구성 SQL은 `schema.sql`이 아니라 Go 문자열 상수(`core/store`)에 둔다 (§3.4-3은 `schema.sql`의 `CREATE TABLE`만 센다. `schema.sql`의 `runs` 정의 자체는 새 CHECK로 고친다). §16.2의 컬럼 추가에 이은 두 번째 예외이며, §17.9가 같은 재구성으로 `release`를 더한다 (조건은 코드의 stage 목록 중 CHECK에 빠진 값이 있을 때). events는 그 run에 그대로 쌓인다 (모델 요청·응답·tool). `theora log`·`usage`·UI는 바뀌지 않고 이 run을 다른 run처럼 보인다.

**시작 조건 (tick마다. Maestro run은 한 번에 하나이며 `max_parallel_tasks` 슬롯을 쓰지 않는다).** 다음 중 하나인 Task. 여럿이면 가장 오래 기다린 것부터.
- **자동.** `blocked`이고 reason이 `closed: `로 시작하지 않으며, blocked를 일으킨 run 뒤에 **종료 tool로 끝난(`succeeded`) Maestro run이 없는** 것 (= 아직 판단하지 않은 blocked). 한 Task의 자동 Maestro run은 **5회**까지다 (상수). 시작 시 각 Maestro run의 첫 note에 `{"maestro_trigger":{"kind":"automatic"|"message"|"parent","message_seq":<seq 또는 0>}}`를 남기고 automatic만 센다. 사람의 tell과 부모 질의는 자동 횟수를 쓰지 않는다. tell 실패 상한에 도달해도 자동 조건은 별도로 평가한다. 여섯 번째 조건이 되면 blocked를 일으킨 run에 `note` `{"maestro":"limit reached"}`를 남기고 사람 몫으로 둔다. Maestro run이 `provider_unavailable`·`provider_rejected`·`interrupted`로 끝나면 §4.4대로 Task 탓이 아니므로 5회에 세지 않고 조건도 그대로 참이며, engine의 backoff·auth pause(`canStart`)가 풀리면 다음 tick에 다시 시작한다. 그 밖의 실패(`budget_exhausted`·`compaction_failed`·`no_progress`·`tool_denied`·`internal_error`)는 5회에 세고 조건은 참으로 남아 다음 tick에 다시 시작한다.
- **사람이 말을 건 경우.** 그 Task의 가장 최근 run에 `operator_message` note(아래)가 있고 그 뒤에 **`succeeded`로 끝난 Maestro run이 없는** 것. 자동 경로와 같이 `provider_unavailable`·`provider_rejected`·`interrupted`로 끝난 Maestro run은 세지 않고 조건을 유지하며 `canStart`가 풀린 뒤 다시 시작한다. 그 밖의 실패(`budget_exhausted`·`compaction_failed`·`no_progress`·`tool_denied`·`internal_error`)는 **같은 `operator_message` note 뒤 3회**까지만 다시 시작하며, 세 번째 실패 뒤에는 그 note가 있는 run에 `note` `{"maestro":"limit reached"}`를 남기고 조건을 끈다 (사람 몫. `MAESTRO` 절에 보인다). Task 상태는 가리지 않는다 (`running`이어도 Maestro는 `update_goal`·`add_goal`·`reply`·`escalate`를 할 수 있다). 성공한 답의 횟수에는 제한이 없다 (사람이 말을 걸 때마다 답한다). 실패의 상한은 위와 같다.

**사람 → Maestro.** `theora task tell <goal>/<task> <text>`와 UI `POST /task/tell`(`task`, `text`. §17.3의 형식·검사와 같다)은 그 Task의 가장 최근 run에 `note` `{"operator_message":{"by":"human","text":"<text>"}}`를 append한다 (`task answer`의 note와 같은 경로. 전이는 없다). 이것이 지시의 기록이며 `theora log`에 다른 note처럼 보이고 Maestro packet에 들어간다. run이 하나도 없는 Task는 거부한다 ("아직 시작하지 않은 Task는 `goal update`로 spec을 고친다"). Maestro의 답은 아래 `reply` tool이며 run `result`에 남고 `status`의 `MAESTRO` 절과 `theora log`에 보인다. 이것이 조율 통로다: "이 Task는 둘로 쪼개라", "이 finding은 거절해도 된다", "다음 attempt 전에 spec을 이렇게 고쳐라" 같은 지시를 사람이 적고 Maestro가 tool로 실행한다. 진행 중 attempt를 끊는 동작은 없다 (`max_run_duration`이 끝낸다).

**store 조회.** `OperatorMessages(ctx, ref)`는 Task의 `operator_message` note들을 `at`, 동률이면 `events.seq` 순으로 반환한다 (`Event`의 seq·run id·시각·payload 포함). `MaestroRuns(ctx, ref)`는 Maestro run 결과 이력을 id 순으로, `LastSucceededMaestroRun(ctx, ref)`는 가장 큰 id의 succeeded Maestro run을 반환한다 (없으면 `ErrRunNotFound`). `CountMaestroRuns(ctx, ref, failures...)`는 failure 인자가 없으면 전체 Maestro run 수, 있으면 그 종류들의 합을 센다. 빈 failure 문자열은 failure 없는 run을 뜻한다. `MaestroLimitSeq(ctx, ref)`는 `{"maestro":"limit reached"}` note의 가장 큰 `events.seq`를 반환하며 없으면 0이다. `Tell(ctx, ref, text, by)`는 다른 사람 동작과 같이 빈 text(공백만인 경우 포함)와 `human`·`maestro` 밖의 by를 거부하고, Task와 최신 run 조회 및 note append를 한 트랜잭션에 둔다. Task·run 상태는 바꾸지 않는다.

**읽기 대상.** 통합 브랜치 head의 detached worktree `<project>/.theora/worktrees/maestro` (run마다 만들고 끝나면 지운다. integration worktree와 같은 gitops 코드). tool은 `read_file`·`list_dir`·`search`(§7.3의 "둘 다" 열)와 아래 Maestro 전용 tool이다. `run`·쓰기 tool은 없다. 실패한 attempt의 상태는 worktree가 아니라 packet의 salvage patch로 본다.

**Maestro tool.** `agent`가 정의하는 `Actions` 인터페이스를 engine이 만족시키며 본체는 §17.3의 store 메서드다. 메서드는 `Answer(text string) error`, `Retry() error`, `CloseGoal(reason string) error`, `AddGoal(data []byte) error`, `UpdateGoal(data []byte) error`다. `data`는 tool 인자 전체가 아니라 `goal` JSON object이며 engine이 Task·Goal 범위와 실행 context를 가진다. `agent.Spec.Actions`로 전달하고 `Spec.MaestroOnce`가 참인 Maestro run만 `restart` 종료 tool을 더한다. `restart`·`reply`·`escalate`는 Actions를 호출하지 않는다. 성공한 종료 결과는 `Result.Maestro`의 `action`과 `text` 또는 `reason`이며 `Result.Kind`는 tool 이름이다.

| tool | 인자 | 동작 |
| --- | --- | --- |
| `answer` | `text` | `store.Answer`. **종료** |
| `retry` | 없음 | `store.Retry`. 같은 Task에 Maestro가 이미 2회 retry했으면 거부하고 이유를 돌려준다 (브리프 4절 "최대 2회"). **종료** |
| `close_goal` | `reason` | 자기 Goal을 `store.CloseGoal`. **종료** |
| `reply` | `text` | 사람에게 보내는 답. 아무것도 바꾸지 않는다. result에 기록. **종료** |
| `escalate` | `reason` | 사람이 해야 할 일. 아무것도 바꾸지 않는다. result에 기록. **종료** |
| `add_goal` | `goal`(Goal JSON object, §10 형식) | `goal add`와 같은 검증·등록. 오류는 tool 결과로 돌려준다. 비종료 |
| `update_goal` | `goal` | 자기 Goal에 대해 §16.7-3과 같다. 비종료 |

종료 tool 뒤의 호출은 §7.2대로 무시한다. result는 종료 tool의 인자(`{"action":"answer","text":..}` 등)다. 예산·무진전·축약은 다른 역할과 같다 (§7.5·§7.6). 상태를 바꾸는 다섯 동작은 CLI가 하는 것과 같은 store 호출이며 engine은 다음 tick에 그 결과를 읽는다. store가 거부하면(예: `running` Task에 `retry`) 거부 이유가 tool 결과로 돌아가고 run은 계속된다.

**packet (§7.7의 순서를 따른다).** `# Goal`(title, spec, 등록된 Goal JSON 전체. `update_goal`·`add_goal`의 재료), `# Task`(id, title, spec, status, attempt, blocked_reason), `# History`(이 Task의 run 목록: attempt/round/stage/status/failure, implement `submit.summary`들. 최근 3 attempt), `# Last failure`(질문+context, 또는 마지막 gate 출력 ≤64 KiB, 또는 findings와 dispositions, 또는 `budget_exhausted`의 토큰·시간. blocked가 아니면 생략), `# Salvage`(patch ≤200 KiB, 있으면), `# Usage`(이 Task의 `theora usage` 행), `# Operator messages`(이 Task의 `operator_message` note 전부, 시각순. 가장 최근 것이 이번 run의 이유면 그렇게 표시), `# Maestro so far`(이 Task의 이전 Maestro run result들), `# Finish`("정확히 하나의 종료 tool을 호출한다. 사람의 메시지에는 `reply` 또는 그 메시지가 요구한 동작으로 답한다").

**역할 계약 `roles/maestro/agent.md`** (4,000~16,000자, §12). 브리프 0·4·5절을 모델에게 쓴 것이다: 고치는 순서 환경 → 문서 → 후속 Goal. 코드·문서 수정은 후속 Goal로 Theora에게 시킨다 (Maestro는 파일을 쓰지 않는다). 예외는 위 'Maestro 재량' (a)다: 진행 중인 Task의 touches에 DESIGN.md가 있으면 `update_goal`로 충돌한 절을 그 Task의 변경 허용 경로에 더해 현재 Task가 고치게 한다. 같은 질문을 다시 받지 않으려면 `update_goal`로 등록본을 바꾼 뒤 `answer`한다. `budget_exhausted`는 attempt들의 진행을 비교한다: salvage가 커지고 매번 다른 곳에서 끊겼으면(일이 앞으로 가다 예산이 다했으면) 쪼개지 않고 예산 증액(`limits.max_total_tokens`·`max_run_duration`, 쓴 양과 남은 일)을 `escalate`한다 (비용은 사용자 결정. 2026-10-07 p2-accounts/account-failover가 진행 중에 Task 9개로 쪼개진 관측, 사용자 "예산을 추가하면 되는 게 아니었나"). 같은 지점에서 맴돌 때만 Task가 run 예산보다 크다고 보고 쪼갠 Goal을 `add_goal`하고 원래 Goal을 `close_goal`한다. flake로 보이면(바꾸지 않은 패키지의 테스트 실패) 견고성 후속 Goal을 넣고 `retry`한다. 결정이 사용자의 것(DESIGN 범위 변경, 제품 선택, 비용)이거나 환경(자격, 도구, 설정, 사용자의 checkout)이면 무엇을 해야 하는지 적어 `escalate`한다. 사람의 메시지는 지시이며 DESIGN·TASKS와 충돌할 때만 `reply`로 되묻는다. 금지어(§3.2)·허용 경로 체크리스트(브리프 2절)를 Goal에 적용한다. 토큰 값을 다루지 않는다.

**감독 프로세스.** `theora run`은 **부모**가 되어 같은 바이너리를 `theora run --child <같은 인자>`로 띄우고 기다린다. engine·`run.lock`(pid는 자식)·Reset·재개(§17.2)는 전부 자식의 것이다. 부모는 자식의 stderr를 pipe로 받아 자기 stderr에 그대로 쓰면서 마지막 64 KiB를 메모리에 남긴다 (아래 Maestro 질의의 재료). 부모가 하는 일은 자식의 종료 코드를 보는 것과, 아래 한 경우에 Maestro run 하나를 직접 도는 것뿐이다.

| 자식 종료 | 부모 |
| --- | --- |
| 0 (Ctrl+C 등 정상 종료) | exit 0 |
| 2 (인자·설정 오류) | 부모도 exit 2. 재시작·Maestro 질의 없음. 새 바이너리 교체 직후에는 아래 되돌림을 먼저 적용한다 |
| 3 (재빌드 뒤 교체 요청) | `<project>/.theora/runtime/next`에 적힌 경로의 바이너리로 자식을 다시 띄운다. 교체 요청(exit 3)은 새 경로로 계속 교체한다. 교체한 바이너리가 10s 안에 정상 종료(0)·교체 요청(3) 이외의 코드로 죽으면 **직전 바이너리**로 되돌려 띄우고 WARN. 되돌린 바이너리가 같은 next 경로로 다시 교체를 요청하면 부모는 exit 1 (같은 실패 바이너리의 무한 재빌드 방지). next는 절대 경로이며 symlink를 해석한 실제 대상도 `.theora/runtime` 안의 파일이어야 한다 |
| 그 밖 (panic, 종료 오류) | 10s 뒤 같은 바이너리로 다시 띄운다. 10분 안에 3회 연속이면 **부모가 Maestro run 하나를 돈다** (아래). Maestro가 `restart`하면 횟수를 0으로 하고 다시 띄우고, `escalate`하면 부모가 exit 1. 한 시간에 세 번째 질의가 되면 묻지 않고 exit 1 (상수) |

부모는 자식을 §6의 실행기(새 프로세스 그룹·Job)가 아니라 **보통의 `os/exec`** 로 같은 콘솔·같은 프로세스 그룹에 띄운다. 그래서 부모가 Ctrl+C를 받으면 자식도 같은 신호를 받고, 부모는 자식이 끝나길 기다리고 다시 띄우지 않는다 (부모는 자식에게 신호를 보내지 않는다. 플랫폼 분기 없음). 자식의 stdout·stdin은 상속하고 stderr만 pipe다. 부모 코드는 바뀌는 일이 드물고 자식이 교체되어도 부모는 옛 바이너리로 남는다. 부모 코드가 바뀌면 사람이 재시작한다 (`status`의 `MAESTRO` 절에 "부모 바이너리 revision ≠ head"를 보인다). `theora run --child`는 사람이 직접 쓰지 않는다 (usage에 적지 않는다).

**부모가 묻는 Maestro run.** Maestro는 보통 자식 engine 안에서 돌지만 자식이 계속 죽을 때는 자식이 없다. 그래서 engine이 `MaestroOnce(ctx, Deps, Trigger) error`를 수출하고 부모(`cmd/theora`)가 `run`과 같은 `Deps`로 그것을 부른다 (`cmd/theora → engine`은 허용 방향이다. agent를 직접 import하지 않는다). `Trigger`는 `{Task graph.TaskRef, Stderr string, Exits []int}`이며 Task는 **죽을 때 열려 있던 run의 Task**(여럿이면 가장 최근 run의 것), 없으면 가장 최근 run의 Task다 (Maestro run은 Task에 매달려야 한다, §5). packet은 보통 Maestro run과 같되 `# Last failure` 대신 `# Engine failure`(종료 코드들, stderr 마지막 64 KiB, 열려 있던 run 목록)가 들어가고, 같은 내용을 그 run의 `note` `{"engine_failure":..}`로도 남긴다. tool은 보통 Maestro tool에 **`restart`**(종료. 자식을 다시 띄운다)가 더해지고 `answer`·`retry`는 그대로다. 예상되는 판단: 특정 Task의 attempt가 engine을 죽이면 그 Goal을 `close_goal`하고 결함 수정 Goal을 `add_goal`한 뒤 `restart`, 원인을 알 수 없으면 `escalate`. 성공한 종료는 engine의 `ErrMaestroResult{Action, Text, Reason}`로 돌려주며 호출자는 `errors.As`로 실행 실패와 구분한다 (`agent` import 없이 모든 종료 tool을 알 수 있다). 이 run이 실패하면(provider 장애 등) 부모는 exit 1이다 (사람 몫). 질의 중 Ctrl+C이면 부모는 exit 0이다. CLI가 죽은 자식의 run.state 관측 snapshot을 Deps로 전달하며 MaestroOnce는 binary_revision·auth_paused·push_failed를 유지하고 변경된 관측만 갱신한다. `MaestroOnce`는 유효한 Deps로 시작한 질의의 비결정 오류를 돌려주기 전에 `run.state`의 `last_restart.at`에 시각, `last_restart.reason`에 실패 종류와 사유를 적는다. 이 종료 관측값은 재시작하지 못한 경우에도 남으며, `auth_paused`가 있으면 함께 유지한다.

**재빌드·재시작 (engine 규칙).** 조건: 자식 바이너리의 빌드 revision(`debug.ReadBuildInfo`의 `vcs.revision`)이 프로젝트 저장소의 commit이고(= 운영 대상이 Theora 자신일 때만), 통합 브랜치 head가 그와 다르며, `git diff --name-only <revision> <head> -- core cmd/theora go.mod go.sum`이 비어 있지 않을 때. tick마다 head만 읽고(`rev-parse`) 바뀌었을 때 diff를 본다. 절차:
1. detached worktree `<project>/.theora/worktrees/build`를 head로 만들고 §6의 실행기로 `go build -o <project>/.theora/runtime/theora-<head 12자><현재 실행 파일의 확장자> ./cmd/theora`(timeout 10m, §6 환경변수)를 돈다. 빌드는 engine이 추적하는 별도 작업 하나로 돌며 tick의 mutex를 잡지 않는다. 빌드 중에는 대상 head를 유지하고, 교체한 자식이 시작한 뒤 최신 head와 다시 비교한다. 빌드 중에도 완료 수집·Maestro action·admission은 계속되고, 종료 시 빌드를 취소해 다른 작업과 같은 30s 정지 한도 안에 기다린다. 실패하면 그 head에 대해 WARN 한 번과 계속 운영. 다음 head에서 다시 시도.
2. 새 바이너리로 `version`을 한 번 실행해 exit 0을 확인한다. 실패하면 1과 같다.
3. engine이 `Run`에서 `ErrRestartInto{Binary}`를 돌려준다. 그 전에 §4.5의 Ctrl+C와 같은 정지(진행 중 run `interrupted`, 30s)를 한다. 언제 돌려주는지(교체 시점)는 §17.10이 정한다: 다시 실행해야 하는 stage가 열려 있으면 끝날 때까지 기다린다.
4. 자식(`cmd/theora`)이 `run.lock`을 지우고 경로를 `.theora/runtime/next`에 쓴 뒤 **exit 3**한다. 부모가 새 바이너리로 자식을 띄우고 새 자식은 §17.2로 재개한다. `go build`는 §13의 "외부 CLI" 예외가 아니다 (gate·`run` tool과 같은 실행기로 도는 프로젝트 명령이다).
`vcs.revision`이 없는 빌드(`-buildvcs=false`)나 revision이 저장소에 없는 경우 재빌드는 꺼지고 INFO 한 번을 남긴다.

**상태 표시.** 두 가지를 더한다.
- `<project>/.theora/data/run.state` (JSON, temp+rename). 자식 engine이 바뀔 때마다 쓴다: `{"binary_revision", "auth_paused": {"provider", "since"} | null, "push_failed": {"since", "count"} | null, "last_restart": {"at", "reason"} | null}` (`last_restart`는 첫 재시작 전까지 null이다. 2026-10-06 운영에서 `{"at":"0001-01-01T00:00:00Z","reason":""}`로 보였다, [p2-second-evidence](acceptance/p2-second-evidence.md) 2). 부모는 자식 재시작 횟수(`restarts`)·마지막 종료 코드(`last_exit`)·부모 빌드 revision(`binary_revision`)·자기 `pid`(§17.11-1. 끝날 때 파일의 pid가 자기 것이면 0)를 같은 파일의 `"parent"` 키에 쓴다. 부모는 다음 자식을 띄우기 전마다 `.theora/runtime/stop`을 확인한다(§17.11-1). CLI가 이 관측 snapshot을 자식 engine의 Deps로 전달하여 자식의 상태 갱신에도 남긴다. 읽기 전용 관측값이며 engine은 이 파일을 읽지 않는다.
- `theora status`(UI `/status`) 끝의 `MAESTRO` 절: (1) `run.state`의 null이 아닌 항목 한 줄씩, (2) 가장 최근 Maestro run이 `reply`·`escalate`로 끝난 Task를 `<goal>/<task>  <action>: <첫 줄>`로, (3) `{"maestro":"limit reached"}` note가 그 Task의 가장 최근 Maestro run의 마지막 event보다 뒤에 있는(`events.seq` 기준. note는 blocked를 일으킨 옛 run에 붙으므로 run id 순이 아니다) Task를 `<goal>/<task>  limit reached`로. 셋 다 없으면 절을 쓰지 않는다. 사람이 돌아와서 볼 곳은 이 절과 `/run`이다.

**설정.** `roles.maestro`(`provider`·`model`·`effort`). 기본값은 코드의 표가 아니라 **같은 설정 파일의 `roles.implementer`** 다: `roles.maestro`가 없으면 implementer의 목록 전체를 쓰고, object면 implementer 첫 항목의 다섯 값(`provider`·`model`·`effort`·`context_tokens`·`service_tier`)에서 적은 키만 덮어 길이 1로 만든다. 배열이면 항목별 필수 키를 직접 적으며 아무것도 상속하지 않는다 (§17.15-1) (2026-10-06 운영: xai만 쓰는 설정이 maestro 때문에 codex 자격을 요구했다, [p2-second-evidence](acceptance/p2-second-evidence.md) 3). `theora init`이 쓰는 기본 파일은 §11대로 세 역할을 다 적는다. 선택 `context_tokens`와 `service_tier`도 §11·§17.1의 다른 역할과 같은 검증·해석을 따른다. §11의 JSON 블록은 테스트가 파싱하므로 `core/config` 기본값과 같은 Task에서 바꾼다. 그 밖의 키는 늘리지 않는다 (5회·2회·3회·10s·10분은 상수).

**바뀌는 문장.** §1.3(Maestro·역할 추가), §2.1(`roles/maestro`), §4.5(tick이 하는 일에 Maestro 시작·head 확인), §5(stage CHECK와 재구성 예외), §10(`run --child`는 적지 않고 `task tell`·`status` 출력을 적는다, `run.lock` pid가 자식, 종료 코드에 3 = 교체 요청(`--child`가 부모에게만 쓴다)), §11(`roles.maestro`), §12(역할 셋), §13(Maestro는 store와 Goal 등록만 쓴다. 파일·네트워크 추가 없음). `OPERATOR-BRIEF.md`는 3~5절을 "Maestro가 한다. 사람은 `MAESTRO` 절과 `/run`을 보고 `task tell`로 지시한다"로 줄인다.

**완료 조건.** `TestE2EMaestroAnswersQuestion`(needs_input → Maestro run → `answer` → 다음 attempt packet에 `# Operator answer`), `TestE2EMaestroSplitsAndCloses`(`add_goal`+`close_goal`), `TestE2EMaestroRetryCap`(3번째 retry 거부), `TestE2EMaestroRunLimit`(6번째 자동 run은 note만), `TestE2EMaestroRepliesToTell`(`running` Task에 tell → note가 log에 보임 → Maestro run → `reply` → `MAESTRO` 절), `TestTellFailureLimit`(같은 tell 뒤 실패 셋 → `limit reached` note → 조건 꺼짐), `TestMaestroOnceRecordsEngineFailure`(`MaestroOnce` → stderr note와 `restart`/`escalate` result), `TestRunsRebuildKeepsRows`(옛 CHECK의 DB를 열면 행이 그대로이고 `maestro` stage가 들어간다), `TestRebuildTriggersOnCoreChange`(head 이동 + core 변경 → `ErrRestartInto`. docs만 변경 → 없음), `TestRunParentSwitchesBinaryOnExit3`·`TestRunParentAsksMaestroAfterThreeFailures`(임시 디렉터리에 `go build`한 작은 프로그램을 자식으로, scripted provider가 `restart`·`escalate`를 답한다), `TestRunStateShowsAuthPause`. 변경 허용 경로: `core/engine/`, `core/gate/`(부모와 재빌드가 공유하는 교체 바이너리 경계 검증), `core/agent/`(`Actions`, maestro tool schema·종료 처리), `core/store/`(schema 재구성, Maestro 조회), `core/config/`, `cmd/theora/`(`run.go`·`main.go`·`output.go`·`tasks.go`·`ui.go`·`ui.html`과 테스트), `roles/maestro/agent.md`, `core/policy/`(`cmd/theora` 상한이 1,200을 넘으면 1,500으로 올리고 같은 PR에서 값을 고친다), `docs/core/DESIGN.md`, `docs/core/OPERATOR-BRIEF.md`, `docs/core/TASKS.md`. §17.2와 §17.3이 먼저 병합돼 있어야 한다. Task는 넷 이상으로 쪼갠다: schema·store, agent tool·역할 계약, engine 시작 조건·packet·`MaestroOnce`, 감독 프로세스·재빌드·`run.state`·`status`.

### 17.6 요청 기록의 참조 형식과 작업 중 전체 출력

**관측 (2026-10-06, `core.sqlite3` 1.11 GB).** `model_request` event 5,296건이 916 MB(82%)다. 요청마다 그 시점까지의 대화 전체(`Items`, 바이트의 92.6%)와 `Instructions`(5.9%)·`Tools`(1.5%)를 다시 저장하므로 run의 저장량이 요청 수의 제곱으로 는다 (최대 run 하나 44 MB). `Items` 바이트의 72%는 `function_call_output`, 9%는 `function_call`, 9%는 `reasoning`으로, 모두 같은 run의 `tool_result`·`model_response` event에 이미 있다. 직전 요청과 공유하지 않는 앞부분을 가진 요청은 8건뿐이다 (옛 §7.5 축약). 같은 시점 igor-sir(`codex/archive-rpc-current-20260803`)는 요청 원문을 저장하지 않고 메시지를 append-only ledger에 차분으로 한 번 + 세션 스냅샷 한 번 저장했다 (`~/.igor` 1.1 GB, 3개월·84,346 commit). 별도로 `run` tool 결과는 §7.4에서 48회 잘렸고(버린 양 p50 134 KB) 그중 33회는 바로 다음 호출이 다시 `run`이었다: 모델이 잘린 가운데를 볼 수 없어 명령을 다시 돌렸다.

**1. `model_request`의 참조 형식 (모든 run).** payload는 지금의 `codex.Request` JSON에서 `Items`를 빼고 아래를 둔다. 이것이 `events`의 유일한 요청 형식이다.
- `Keep`: 같은 run의 직전 `model_request`를 조립한 Items 중 앞에서 그대로 쓰는 개수. run의 첫 요청은 0.
- `Append`: 그 뒤에 붙는 항목 목록. 각 항목은 셋 중 하나다: `{"response": r, "index": i}`(같은 run의 r번째(0부터) `model_response`의 `Items[i]`), `{"tool_result": "<call_id>"}`(같은 run의 그 `call_id` `tool_result`의 `function_call_output`), `{"item": <원문 item>}`(그 밖: engine·loop의 user message, §17.2로 복원한 이전 run의 항목, §7.5 스텁, `# Checkpoint`). 원문과 같은 내용이 참조 대상에 있으면 반드시 참조를 쓴다.
- `Instructions`·`Tools`: run의 첫 요청과 값이 직전 요청과 다를 때만 넣는다. 없으면 직전 값이다.
- 그 밖의 필드(`Model`·`Effort`·`RunID`·`CacheKey`·`ServiceTier`)는 지금처럼 매번 넣는다 (작다).
- 조립은 `core/agent`의 순수 함수 하나다 (import 방향 §2.2: store는 codex를 모른다): 한 run의 events(kind·payload, seq 순)를 받아 n번째 요청의 `codex.Request`(Items·Instructions·Tools 포함)를 돌려준다. agent는 쓰기 전 검증에, engine은 읽기에 쓰고 `cmd/theora`는 engine이 수출하는 함수를 거친다. 옛 형식(`Items`가 있는) 행도 그대로 읽는다. 참조 대상이 없거나 `Keep`이 직전 길이를 넘으면 오류다. 전체 대화가 필요한 곳은 모두 이 함수를 쓴다: §17.2 복원(`conversationFromEvents`), §17.4 compaction 기록, `theora log`(text는 지금처럼 차분을 보이고, `--raw`는 저장된 event 그대로), UI `/log`, 이후 §17.4의 A/B corpus.
- 직렬화 검사: agent는 요청을 보낸 뒤가 아니라 **provider 호출과 event 기록 전에** 참조 형식을 만들고, 지금까지의 같은 run events와 새 payload를 조립하여 실제 provider 요청의 JSON(Items·Instructions·Tools 포함)과 바이트 단위로 비교한다. 조립 오류나 불일치면 `Keep: 0`·전부 원문 `{"item": ..}`인 `Append`·Instructions·Tools 전문으로 대신하고 다시 검사한다. 원문도 일치하지 않으면 기록 오류로 멈춘다 (조용한 불일치 금지). 보내는 요청 자체와 `tool_call` event는 그대로 둔다. 요약 요청도 같은 형식이며, §17.2로 이어 간 run의 첫 요청은 이전 run 항목을 원문으로 쓴다.
- §16.7-4의 "저장 형식(events)은 바꾸지 않는다"는 이 절로 대체된다. events는 지우지 않는다는 전제(§5)가 참조의 근거다.

**2. 기존 행 변환 `theora events compact [--project <path>]`.** `<project>/.theora/data/run.lock`이 없을 때만(있으면 `theora run이 실행 중이다`, exit 1) 옛 형식(`Items`가 있는) `model_request`를 run마다 1의 빌더로 변환한다. 새 payload로 그 run의 모든 요청을 조립해 원래 Items·Instructions·Tools와 같은지 먼저 확인하고, 같으면 run의 모든 model_request payload만 한 트랜잭션으로 바꾼다 (seq·kind·at은 그대로). 다르면 그 run을 바꾸지 않고 `run <id>: <사유>`를 stderr에 남긴 채 다음 run으로 간다. 끝에 `VACUUM`. 바꾼·건너뛴·실패 run 수와 전후 파일 바이트를 출력한다. 이미 새 형식인 run은 건너뛴다. 실패 run이 있으면 exit 1, 없으면 0이다. 실행 전 백업은 운영자가 한다 (명령은 백업하지 않는다, §10).

배치 (운영 세션 결정 2026-10-07): 변환·검증은 `core/agent.CompactRequests`의 순수 함수이며 `BuildRequestRefs`와 `AssembleRequests`를 쓴다. run 순회·run 단위 payload 교체 트랜잭션·VACUUM·파일 크기는 store가 변환 함수를 인자로 받아 처리한다. engine은 store.Event를 agent.EventRecord로 바꾸는 얇은 수출 함수로 연결하고 cmd/theora는 engine·store만 부른다. engine의 3,500줄 예산을 유지하기 위해 `RunRequestEvents`의 참조 펼치기 본체도 agent로 옮기며 engine은 감싼다. cmd/theora 예산은 1,500에서 1,700으로 올린다 (§3.1); core 패키지 상한은 2026-10-07 사용자 결정으로 3,500으로 올리며 합계 상한은 유지한다.

**3. 작업 중 `run` 전체 출력.** `run` tool은 §7.4 잘림과 별개로 전체 출력(stdout·stderr 합친 그대로, §6 실행기의 stream당 1 MiB 상한까지)을 `<project>/.theora/outputs/<goal>--<task>--a<attempt>/<call_id>.txt`에 쓴다. 잘린 경우 tool 결과의 `[truncated N bytes]` 표시에 `; full output: read_output "<call_id>"`를 덧붙인다. `read_output`(§17.4-4)은 그 call_id의 파일이 있으면 파일을, 없으면 지금처럼 events의 `tool_result`를 offset·limit(줄 단위)로 돌려준다. 디렉터리는 병합이 확인된 뒤 `finish`에서만 지운다. `fail`과 §4.6 reset은 지우지 않는다 (§17.22-3·9). prepare는 이어받지 않을 때만 이전 디렉터리를 지우고, 이어받으면 새 attempt 번호로 옮긴다. §17.2·§17.16으로 이어 가는 attempt는 지우지 않는다. 경로는 `agent.Spec.OutputDir`로 engine이 넘기며 reviewer·maestro도 attempt worktree를 쓰는 run이면 같은 디렉터리를 받는다. attempt worktree가 없는 maestro run 등은 OutputDir를 비워 두고 파일을 쓰지 않는다. 파일 쓰기 실패는 tool 결과를 바꾸지 않고 WARN 한 번을 남긴다 (잘린 결과만 남는다). 파일은 events가 아니며 attempt가 끝나면 남지 않는다 (완료된 run의 기록은 1의 events다).

**완료 조건.** `TestRequestRefsRoundTrip`(scripted run의 모든 요청이 참조 형식으로 저장되고 조립 결과가 보낸 요청과 같다. 병렬 호출·§7.5 스텁·compaction 뒤 `# Checkpoint`·§17.2로 이어 간 run의 첫 요청 포함), `TestRequestRefsFallBackToInline`(조립이 다르면 원문), `TestRequestRefsSmall`(요청 50개 run의 `model_request` 바이트 합이 같은 run의 옛 형식 대비 1/10 이하), `TestEventsCompactConvertsAndVerifies`(옛 형식 DB → 변환 → 조립 일치, 불일치 run은 그대로, 재실행은 건너뜀, `run.lock` 있으면 거부), `TestRunFullOutputReadable`(64 KiB를 넘는 `run` 출력의 가운데를 `read_output`으로 읽는다), `TestAttemptOutputsRemoved`(attempt가 끝나면 디렉터리가 없다, 이어 가는 attempt는 남는다), 기존 §17.2·§17.4 테스트 통과. 변경 허용 경로: `core/agent/`, `core/store/`, `core/engine/`, `cmd/theora/`(`events compact`, log), `docs/core/DESIGN.md`(§5, §7.4, §10, §16.7-4, §17.6), `docs/core/TASKS.md`.

### 17.7 병합 단계의 dirty checkout은 묻는다

**관측 (2026-10-07).** §4.3-6-3의 "더러우면 대기"는 사용자의 주 checkout에 커밋 안 된 변경이 남아 있는 동안 merge run을 최대 24시간 조용히 세워 둔다. 그동안 Task 상태는 `running` 그대로라 `theora status`·UI에 사유가 보이지 않고, 흔적은 WARN 한 줄과 `note` event 한 건뿐이다. 뒤이어 merge 단계에 오는 Task들도 같은 이유로 멈추므로 통합 브랜치 전체가 적체된다. 사용자가 작업하다 잊으면 하루를 잃는다. 또 지금 판정은 `status --porcelain`이 비어 있지 않으면 무조건 멈추는데, git의 `merge --ff-only`는 사용자의 수정 파일과 병합이 바꾸는 파일이 **겹칠 때만** 거부한다. 겹치지 않는 변경(예: docs를 고치는 중에 `core/engine`이 병합됨)까지 막을 이유가 없다.

**변경.** 엔진이 멈춘 이유가 사용자의 행동이면 `needs_input`으로 사용자에게 돌려준다. `ask_user`(§4.4)와 같은 경로다.

1. **6-3은 ff-only를 먼저 시도한다.** 체크아웃되어 있으면 깨끗한지 보지 않고 `git merge --ff-only <new>`를 실행한다 (head가 `expected_old`인지 확인은 그대로). 성공이면 끝이다. 거부됐고 head가 여전히 `expected_old`면 `main_checkout_dirty`다 (git은 추적 파일의 수정뿐 아니라 untracked 파일이 덮어써질 때도 거부하므로 `status`로 가르지 않는다). 거부됐고 head가 움직였으면 6-4다.
2. **묻는다.** merge run을 `needs_input`으로 닫고 (result `reason`: `main_checkout_dirty`, `files`: `status --porcelain` 경로 목록, untracked 포함), Task는 `blocked`, `blocked_reason`은 `needs_input: main checkout dirty: <경로 목록>. 정리한 뒤 아무 답이나, 또는 stash`다. attempt는 유지한다. 대기·폴링·WARN·`dirty_poll_interval`·`dirty_wait_limit`·`DirtyWaitExceeded` 전이는 지운다. 설정 파일에 두 키가 있으면 §17.1의 `max_input_chars`처럼 거부한다 ("limits.dirty_poll_interval·dirty_wait_limit는 지운다", exit 2). §11의 예시에서 두 키를 지우는 것은 `merge-dirty-input` Task가 코드와 함께 한다 (`TestConfigDefaultsMatchDesign`이 §11을 기본값과 비교한다).
3. **답은 두 가지뿐이다.** `theora task answer`(UI 폼 포함, §17.3)의 답이 공백을 뗀 소문자로 `stash`면 엔진이 주 checkout에서 `git stash push --include-untracked --message "theora <goal>/<task> a<attempt>"`를 한 뒤 6-1부터 다시 한다 (untracked도 넣는다: 추적 파일 수정이든 untracked 충돌이든 한 명령으로 풀리고 사용자 파일은 stash에 남는다). stash는 그대로 둔다: 사용자가 `git stash pop`으로 되돌린다. `stash`는 `by=human`인 답에서만 받는다: store는 `by`가 `human`이 아닌 `stash` 답을 거부한다 ("stash는 사람만 답할 수 있다"). Maestro는 이 질문에 `escalate`만 한다 (§17.5). 그 밖의 답은 "정리했다"로 보고 stash 없이 6-1부터 다시 한다. 여전히 더럽고 겹치면 2를 다시 한다 (새 질문, attempt 유지). 사용자의 변경을 지우는 명령(`reset --hard`, `checkout -- .`)과 사용자 브랜치에 커밋하는 명령은 엔진에 두지 않는다.
4. **재개는 merge부터다.** `Answer` 전이는 attempt 번호를 유지한다 (`Retry`는 0으로 돌려 implement부터 다시 한다). 엔진은 `ready`가 된 Task를 시작할 때 현재 attempt의 가장 최근 **merge** run이 `needs_input`으로 닫혔고, 그 뒤에 `stage=maestro`(§17.5의 자동 Maestro run이 그 뒤에 열린다)와 그 merge run 안에서 연 §4.3-6-2의 `gate` run(worktree가 integration worktree) 말고 다른 run이 없으면 §17.2의 merge 재진입(`entry = "merge"`, `merge-base --is-ancestor` 확인 뒤 6-1)으로 들어간다. implement·capture·gate·review는 다시 하지 않는다. 답은 §4.4(가장 최근 `needs_input`으로 닫힌 run)대로 그 merge run에 `operator_answer` note로 남고, 엔진은 거기서 `stash` 여부를 읽는다. 이것이 §17.2의 "시작 시 한 번" 밖에서 run을 이어 붙이는 경로이며, §17.16이 두 번째, §17.22-9가 세 번째다.

**완료 조건.** `TestMergeFastForwardsNonOverlappingDirtyTree`(수정 파일이 겹치지 않으면 묻지 않고 병합), `TestMergeDirtyCheckoutAsksOperator`(겹치면 `needs_input`, attempt·worktree 유지, 브랜치 전진 없음, 질문에 경로 목록), `TestMergeAnswerStashThenFastForward`(`stash` 답 → stash 한 건이 남고 ff 성공, implement run이 새로 열리지 않음), `TestMergeAnswerRetriesFromMergeStage`(그 밖의 답 → 6-1부터, 다른 stage run 없음; 통합 head가 움직여 6-2 gate run이 merge run 안에 있는 경우를 포함), `TestConfigRejectsDirtyWaitKeys`. 기존 `TestE2EDirtyPrimaryCheckoutWaits`·`TestE2EDirtyWaitLimitBlocksWithoutConsumingAttempt`는 지운다.

### 17.8 tick을 깨우는 신호

**관측 (2026-10-07).** 엔진은 `tick_interval`(5s)마다 DB를 읽어 완료 결과를 수거하고 새 attempt를 시작한다. stage goroutine·Maestro·재빌드의 결과는 채널에 있지만 엔진은 그 채널을 기다리지 않고 tick마다 비차단으로 들여다본다. `task answer`·`retry`·`tell`·`goal` 명령과 `theora ui`는 별도 프로세스에서 SQLite에 쓰고 끝나며, 엔진은 다음 tick에야 본다. UI 페이지는 5초마다 `/status`를 다시 가져온다. 비용은 작지만(idle tick은 SQLite 읽기 두어 건) 완료 뒤 최대 5초를 그냥 흘리고, 외부 쓰기도 평균 2.5초 늦게 반영된다. 반대로 주기 tick을 아예 없앨 수는 없다: 사용자가 git을 직접 만진 것(§17.5 재빌드의 head 확인)은 알려 주는 쪽이 없다.

**변경.** 데이터 경로는 지금처럼 SQLite 하나다 (별도 메시지 버스·프로토콜·페이로드를 두지 않는다). 더하는 것은 "읽어라"는 한 비트 신호 둘이다.

1. **엔진 안의 wake.** `Engine`에 버퍼 1인 `wake chan struct{}` 하나. stage job·Maestro·빌드·release(§17.9) goroutine은 `done`에 결과를 넣은 직후, 엔진 자신의 store 쓰기(Maestro Actions)는 커밋 직후 `select { case wake <- struct{}{}: default: }`로 한 번 찌른다. `Run`의 대기는 `wake`·`tick_interval` 타이머·ctx 셋 중 먼저 오는 것이다. `Tick`의 내용은 바뀌지 않는다. `provider_backoff`(§4.4)의 만료도 wake다: backoff를 걸 때 그 길이의 타이머를 두고 만료 시 wake를 찌른다. `tick_interval` 기본값은 60s로 올린다: 이제 외부 git 변경을 잡는 안전망일 뿐이다. §11의 예시 값은 `engine-wake` Task가 코드와 함께 고친다.
2. **프로세스 밖에서 오는 wake.** `theora run`의 자식이 `127.0.0.1:7471`을 연다 (포트 고정, §16.1의 7470과 같은 이유). 접속 한 건이 신호 한 건이다: 쓰기 명령(`task answer`·`retry`·`tell`, `goal add`·`update`·`close`, UI의 POST 경로)은 store 커밋 뒤 접속하고 바로 닫는다. 접속 실패(엔진 꺼짐)는 무시하고 명령은 성공이다. 엔진은 접속을 받으면 `wake`를 찌른다. 재빌드 뒤 새 자식이 같은 포트를 다시 연다. 7471이 이미 사용 중이면 `theora run`은 "7471 포트를 쓰는 프로세스를 종료하라"로 exit 1 (문구는 실제로 쓰려던 포트 번호를 담는다). listen 주소는 §16.7-6처럼 `cmd/theora` 내부에서 주입한다: production은 고정 `127.0.0.1:7471`(설정 키 없음), 테스트는 `127.0.0.1:0`(또는 미리 잡은 임의 포트). 쓰기 명령·UI가 접속하는 주소도 같은 방식으로 주입하며 테스트는 production 포트를 열지 않는다.
3. **엔진이 보내는 wake.** 접속을 닫지 않고 유지하는 클라이언트에는 엔진이 `Tick` 하나가 끝날 때마다 바이트 하나(`\n`)를 쓴다 (쓰기 실패면 그 접속을 닫는다). `theora ui`는 이 접속을 하나 유지하고 바이트를 받으면 브라우저에 SSE(`GET /events`, `text/event-stream`, 데이터 없는 `event: changed`)로 전달한다. 페이지는 `changed`를 받으면 `/run`·`/status`를 다시 가져오고, 5초 polling은 60초 fallback으로 바꾼다. 엔진이 꺼져 있으면 `theora ui`는 10초마다 재접속을 시도한다. 이 항목은 대시보드 Task와 함께 구현해도 된다; 1·2가 먼저다. (엔진 쪽 바이트 쓰기는 `engine-wake`에 들어갔다. UI 쪽은 §17.11-1의 `console-read`가 구현하며, 페이지가 다시 가져오는 것은 `/api/snapshot`이다.)

**차후: Telegram.** (§17.11-4가 설계했다. 아래는 당시의 메모다.) 같은 구조의 어댑터 하나로 충분하다: 3의 접속으로 wake를 받아 새 `needs_input` Task를 봇 API `sendMessage`로 보내고, `getUpdates` long polling으로 받은 답장(질문 메시지에 대한 reply)을 `store.Answer(by="human")`로 쓴 뒤 2로 엔진을 깨운다. 라이브러리 없이 `net/http`·`encoding/json`이며, 보낸 메시지와 Task의 대응은 SQLite 표 하나다. 이 절의 1·2가 병합되기 전에는 설계하지 않는다.

**완료 조건.** `TestEngineWakesOnStageCompletion`(scripted stage 완료 뒤 다음 tick이 `tick_interval` 전에 온다), `TestWakePortTriggersTick`(임시 포트 접속 한 건이 tick을 당긴다), `TestWritesConnectWakePort`(answer·retry·tell·goal 명령과 UI POST가 커밋 뒤 주입된 임시 포트에 접속한다; 포트가 닫혀 있어도 exit 0), `TestWakePortInUseRefusesRun`(미리 잡은 임의 포트로 검증, 오류 문구에 그 포트 번호). 넷 다 7471을 열지 않는다. 3은 §17.11의 `TestConsoleEventsStreamOnWake`.

### 17.9 Goal 완료 뒤 release (통합 브랜치 → release 브랜치 PR)

> p2-goal-branch로 대체됨: [설계 정본](../design/p2-goal-branch.md).

**관측 (2026-10-07, GitHub).** `core/p2` → `main` PR은 이틀 동안 여섯 건(#484·#486·#488·#490·#493·#494)이며 전부 운영 세션이 손으로 열고, 새 컨텍스트의 서브에이전트가 [REVIEW-PROTOCOL](REVIEW-PROTOCOL.md)대로 리뷰하고, PASS면 세션이 병합했다 (사용자 상시 위임, OPERATOR-BRIEF 6-8). 열어서 병합까지 각각 1~2시간이었고 그동안 세션 하나가 붙어 있었다. Goal의 마지막 Task가 `done`이 돼도 엔진은 아무것도 하지 않으며, 사람이 `status`를 보고 알아차릴 때까지 통합 브랜치는 기다린다. 이 마무리에서 판단이 필요한 단계는 리뷰 하나이고 나머지(gate, PR 열기, 코멘트, 병합, 지적 사항을 후속 Goal로 만들기)는 전부 명령이다.

**변경.** Goal이 끝나면 엔진이 release를 한다: 통합 브랜치 head의 gate → PR(열려 있으면 재사용) → reviewer run → PR 코멘트 → `pass`면 병합, 아니면 findings를 담은 fix Goal 등록. Maestro는 쓰지 않는다 (판단은 reviewer 하나, 나머지는 규칙). 사람에게 남는 것은 OPERATOR-BRIEF 6-2~6-5의 UI·사용량·증거 파일이며 병합 조건이 아니다.

**설정.** `project.release_branch` (선택 문자열, 기본 빈 값 = release 없음). `project.branch`와 같으면 설정 오류다. `release_branch`가 비어 있지 않으면 `project.branch`와 `project.release_branch` 모두 `theora-release`일 수 없다 ("theora-release는 release PR head 전용 브랜치다"). `theora-release`는 release PR head 전용 상수이며 설정 키는 없다. §11 예시에 `"release_branch": ""`를 더하는 것은 `release-config` Task가 코드와 함께 한다 (`TestConfigDefaultsMatchDesign`). `theora run` 시작 시 `release_branch`가 비어 있지 않으면 둘을 검사한다: (1) 통합 브랜치에 upstream이 있어야 한다 (§16.7-1. 없으면 "release에는 upstream이 필요하다: git push -u <remote> <branch>", exit 2). (2) `gh auth status`가 exit 0이어야 한다 (gh가 없거나 실패면 "gh auth login", exit 2). `status`·`usage`·`ui`·`gate`는 검사하지 않는다. 그 밖의 키는 없다 (아래 6의 3개는 상수).

**시작 조건 (tick의 완료 수거 직후. release는 한 번에 하나이며 `max_parallel_tasks` 슬롯을 쓰지 않는다. 폴링 없음).**
- **(a)** 이 tick에서 `done`·`closed`(§4.2 파생)인 Goal의 집합이 직전 tick보다 늘었고 (메모리 비교. 시작 시 첫 집합은 비교 없이 기억만 한다), 등록된 Goal이 하나 이상이며 **모두** `done`·`closed`다. Task의 merge가 그 Goal의 마지막이었을 때와 사람이 `goal close`로 남은 Goal을 닫았을 때가 여기 해당한다. 진행 중인 Goal(`open`·`blocked`)이 하나라도 있으면 release하지 않는다: PR은 통합 브랜치 전체의 diff이므로 Goal의 절반만 들어간 PR을 만들지 않고, release가 만든 fix Goal이 `done`이 될 때까지 두 번째 release가 겹치지 않는다. `blocked`는 §17.5의 Maestro가 풀거나 사람이 `retry`·`answer`·`goal close`한다.
- **(b)** `theora run` 시작 시 한 번: 먼저 열린(`running`) release run을 §4.6의 reset처럼 `interrupted`로 닫고 `<project>/.theora/worktrees/release`가 남아 있으면 지운 뒤 (release run은 `done` Task에 매달려 §4.6의 Task 기준 reset에 들어오지 않는다. §17.5의 Maestro run·worktree와 같은 별도 처리), 그 뒤 등록된 Goal이 하나 이상이며 모두 `done`·`closed`면 release한다. (a)·(b) 모두 `done` Task(= run을 매달 Task)가 하나도 없으면 — 전부 병합 전에 닫힌 경우 — 조건은 거짓이고 INFO 한 줄이다. 아래 0의 조상 검사가 멱등을 보장하므로 중단·실패·`release_branch`를 뒤늦게 설정한 경우를 모두 덮는다. 단, 가장 최근 release run의 `head`가 현재 head와 같고 result가 `fix_limit`이면 (b)를 건너뛴다 (재시작마다 같은 리뷰·코멘트를 반복하지 않는다).
- **(c)** 가장 최근 release run이 `provider_unavailable`·`provider_rejected`로 끝났고 그 뒤 release run이 없으면, §17.5의 Maestro처럼 backoff·auth pause(`canStart`)가 풀린 다음 tick에 (b)와 같은 판정으로 다시 한다 (provider 장애마다 한 번. Maestro와 같다. provider 장애는 release 탓이 아니다).
- 조건이 참이면 release 작업 하나를 §17.5의 빌드처럼 엔진이 추적하는 별도 goroutine으로 시작한다 (tick mutex 밖, 종료 시 취소하고 30s 안에 기다린다). push·fetch를 포함한 네트워크 작업은 전부 그 goroutine의 run 안에서 한다 (tick 안에서 네트워크를 기다리지 않는다. §16.7-1이 push를 merge mutex 밖으로 뺀 것과 같은 이유). 끝나면 wake(§17.8). 로컬 `<release>` 브랜치 ref는 건드리지 않는다. 비교와 diff는 항상 `<remote>/<release>`다.
- 재빌드 교체 대기 중에는 release를 시작하지 않는다. 교체 뒤 새 자식의 (b)가 판정한다 (§17.10-2).
- release 중에도 admission은 계속된다. 통합 브랜치가 release 도중 움직여도 7은 리뷰한 `theora-release` head를 병합하고, 그 사이의 커밋은 다음 (a)가 다시 한다.

**Release run.** `runs` 행 하나, `stage='release'`, 역할은 reviewer. Task는 **`done`인 Task 중 merge run id가 가장 큰 것**(가장 최근에 병합된 Task. Maestro run처럼 run은 Task에 매달린다, §5), `attempt`는 그 Task의 attempt, `round`는 그 Task의 몇 번째 release run인지(1부터). `worktree`는 전용 detached worktree `<project>/.theora/worktrees/release`(run마다 남은 것을 지우고 head로 만들며 끝나면 지운다. §17.5 Maestro worktree와 같은 gitops 코드. integration worktree는 쓰지 않는다: release 중에도 계속되는 병합(§4.3-6-2)이 그것을 checkout한다), `base_commit` = `git merge-base <remote>/<release> <head>`, `candidate_commit` = head. §5의 `runs.stage` CHECK에 `release`를 더하며, §17.5의 재구성 조건 "`'maestro'`가 없으면"을 "코드의 stage 목록 중 CHECK에 빠진 값이 있으면"으로 일반화한다 (부분집합 검사: `release` 전의 바이너리로 띄운 `ui`나 §17.5의 되돌린 바이너리가 `release`를 다시 빼지 않는다) (같은 재구성 SQL, 같은 동시 open 규칙. §17.5의 "마지막 예외" 문장은 이 일반화로 대체한다. §5 블록은 `release-store` Task가 고친다). gh 호출은 argv·exit code·stdout·stderr를, 0의 git push·fetch는 argv·exit code만(§16.7-1: git stderr는 scrub 대상이 아니라 자격 정보가 섞일 수 있어 기록하지 않는다) 이 run의 `tool_call`·`tool_result` events로 남긴다 (gate run의 명령 기록과 같다. events가 유일한 증거다, §5. `gh auth status`는 run 밖의 시작 검사라 기록하지 않는다).

절차 (한 run 안, 순서대로):
0. **push·fetch.** `<remote>`는 통합 브랜치 upstream의 remote다. `git push <remote> <branch>`(§16.7-1과 같은 규칙·환경. 이미 같으면 no-op. 거부되면 `release_failed`: 누군가 remote에 직접 push한 것이고 사람 몫이다) 뒤 `git fetch <remote> <release>`. `git merge-base --is-ancestor <head> <remote>/<release>`가 참이면 release할 것이 없다: result `nothing_to_release`로 성공 종료한다 (1 이후 없음). release할 것이 있으면 `git push -- <remote> <head>:refs/heads/theora-release`를 한다 (같은 환경, force 없음. 로컬 `theora-release` ref는 만들지 않는다). 거부되면 `release_failed`다. 두 push·fetch는 argv·exit code만 기록한다. 전용 브랜치 push가 선행하고 7의 `headRefOid`·`--match-head-commit` 검사가 지키므로 PR·review·병합 판정이 같은 head를 본다 (§16.7-1의 통합 브랜치 push 실패가 남아 있어도 여기서 따라잡으며, 그 push가 성공하면 §16.7-1처럼 `run.state.push_failed`를 지운다).
1. **gate.** head에서 §4.3-6-2와 같은 별도 `gate` run을 release run 안에서 열고 닫는다 (release worktree에서, gate 파일은 head의 것, §16.6). 사람이 통합 브랜치에 직접 병합한 커밋(설계 PR)은 Theora의 gate를 거치지 않았으므로 head 전체를 다시 검사한다. 이것이 AGENTS.md의 merge 조건 "head에서 `theora gate` exit 0"이다. 실패면 2 뒤 5·6으로 간다 (review 없음).
2. **PR.** `gh pr list --base <release> --head theora-release --state open --json number,url,isDraft`로 열린 PR을 찾고, 없으면 `gh pr create --base <release> --head theora-release --title <제목> --body-file <파일>`로 연다. 제목 = release run의 Task가 속한 Goal의 title. 본문 = `git rev-list <remote>/<release>..<head>`에 `merged_commit`이 들어 있는 Task들을 Goal별로 묶은 표(Goal id·title, Task id·merged_commit 12자), 그 Goal들의 `theora usage` 행(§16.2), gate 명령별 exit code, head. 이미 있는 PR의 제목·본문은 바꾸지 않는다 (5의 코멘트가 이번 round의 기록이다). draft면 7 직전에 `gh pr ready <n>`.
3. **review.** reviewer 역할의 §7 루프를 release run 안에서 돈다. tool은 Task review와 같다 (`read_file`·`list_dir`·`search`·`diff`·`submit_review`. `diff`는 `base_commit..candidate_commit`이므로 그대로 release 브랜치 대비 three-dot diff이며 512 KiB 상한도 같다). packet(§7.7 순서): `# Release`(PR 번호·URL, release 브랜치와 `<remote>/<release>` commit, head, "이 PR이 그대로 release 브랜치에 병합된다"), `# Goals`(2의 표에 든 Goal마다 title·spec과 각 Task의 id·title·spec·merged_commit. reviewer는 Task spec 대신 이것과 대조한다. 별도 상한은 없고 §7.5가 건다), `# Repository`(diff --stat, 1의 gate 요약, 통합 브랜치), `# Prior findings`(같은 PR의 직전 release run이 `changes_requested`였으면 그 findings를 번호 그대로, 그 fix Goal의 implement `submit.summary`를 `# Implementer claims`로. "해결 여부를 먼저 판정하라"는 §7.7 문장 그대로), `# Finish`. 예산·축약·compaction은 다른 review run과 같다.
4. **verdict.** `pass` = blocking finding 0 (minor만 허용, `submit_review` schema 그대로). `changes_requested`면 5 뒤 6으로.
5. **코멘트.** 결과를 REVIEW-PROTOCOL §5의 형식(`## Verdict: PASS | CHANGES_REQUESTED`, 기계 검사 = gate 명령별 exit code, Blocking findings, Minor, 범위 = 포함된 Goal 목록)으로 `gh pr comment <n> --body-file`에 남긴다. 1의 gate 실패도 같은 형식으로 `CHANGES_REQUESTED`와 출력 발췌(§4.3-4의 64 KiB 제한본)를 남긴다. 사람의 리뷰와 같은 자리에 같은 모양으로 남는 것이 목적이다.
6. **fix Goal (gate 실패 또는 `changes_requested`).** 접두 `fix-<PR 번호>-`로 등록된 Goal이 이미 **3개**면(상수. 사람이 같은 접두로 등록한 것도 센다) 등록하지 않고 result에 `fix_limit`, 코멘트 끝에 "fix limit reached" 한 줄을 남긴다 (사람 몫. `RELEASE` 절에 보인다). 아니면 Goal 하나를 `goal add`와 같은 검증(§10)으로 등록한다: id `fix-<PR 번호>-<n>` (n = 접두 `fix-<PR 번호>-`로 등록된 Goal이 없는 가장 작은 양수. PR 번호가 기준이라 fix Goal의 Task가 가장 최근 병합이 되어도 같은 PR의 수가 세어지고, id는 늘 40자 안이다), title `release fix <n>: PR #<번호>`, spec = PR URL, 이번 release의 head, 포함된 Goal id 목록, "findings를 통합 브랜치에서 고친다. 읽을 DESIGN 절은 finding이 가리키는 파일이 속한 절과 §3이다". Task는 하나: id `fix`, title `blocking findings를 고친다`, spec = 번호 붙인 findings(severity·file·line·summary·reason) 또는 gate 출력 발췌(spec 상한 64 KiB 안에 들도록 머리글 뒤에서 자른다), `deps`·`touches` 없음(혼자 실행, §4.5). result에 `fix_goal`. 등록의 기록은 Goal 자체와 이 result다 (`AddGoal`에는 `by`가 없다). 이 Goal이 `done`이 되면 (a)가 다시 참이 되어 같은 PR에 1~7을 다시 한다 (packet에 `# Prior findings`). fix Goal의 Task가 `blocked`가 되면 §17.5의 Maestro가 다룬다.
7. **병합 (`pass`).** `gh pr view <n> --json headRefOid`가 head와 같을 때만 (REVIEW-PROTOCOL §6: 리뷰한 head 뒤에 커밋이 없다) `gh pr merge <n> --merge --match-head-commit <head>`(merge commit, 브랜치 삭제 없음. 검사 뒤 직접 push가 끼어도 기대 head가 다르면 GitHub가 거부하며 `release_failed`다). `merged_commit` = `gh pr view <n> --json mergeCommit`. 다르면 병합하지 않고 result `head_moved`로 성공 종료한다 (`theora-release`에 직접 push한 경우. 통합 브랜치만 움직이면 리뷰한 head를 병합하고 그 사이의 커밋은 다음 (a)가 리뷰한다). release 브랜치를 통합 브랜치에 되merge하지 않는다 (release 브랜치에만 있는 커밋은 다음 PR의 diff에 들어오지 않고 GitHub가 병합 commit에서 합친다. conflict면 아래 `release_failed`).

**결과와 실패.** result는 `{"pr": n, "url", "head", "gate": "pass"|"fail", "verdict": "pass"|"changes_requested"|null, "merged_commit"|"fix_goal"|"head_moved"|"fix_limit"|"nothing_to_release"}`. `succeeded`는 병합·fix Goal 등록·`head_moved`·`fix_limit`·`nothing_to_release` 다섯이다. gh 호출 실패와 0의 push·fetch 실패(exit ≠ 0: 인증 만료, 네트워크, remote 직접 push, 병합 거부 — conflict·branch protection)는 새 실패 종류 **`release_failed`**(§4.4에 더한다. Task 상태·attempt와 무관하다: Task는 이미 `done`이다). reviewer 루프의 실패는 §4.4의 기존 종류 그대로(`budget_exhausted`·`no_progress`·`provider_unavailable` 등)이고 역시 Task 상태·attempt를 바꾸지 않으며(Maestro run과 같다) `provider_unavailable`·`provider_rejected`는 Task run처럼 backoff·auth pause를 건다. 어느 실패든 재시도 루프는 없다: 다음 (a), provider 장애면 (c), 또는 재시작의 (b)에서 다시 한다. Ctrl+C·재시작은 run을 `interrupted`로 닫고 (b)가 다시 한다 (0의 조상 검사와 PR 재사용으로 멱등. gate·review는 다시 돈다). 프로세스가 죽어 `running`으로 남은 release run도 (b)가 먼저 닫는다.

**gh.** `core/gitops`가 git처럼 자식 프로세스로 실행한다 (실행 파일 `gh` 하나, PATH에서 찾는다. 설정·자격은 gh 자신의 것이라 프로세스 환경을 상속하되 `GH_PROMPT_DISABLED=1`·`GH_NO_UPDATE_NOTIFIER=1`을 더한다). cwd는 프로젝트 루트다 (gh가 remote로 저장소를 정한다). engine이 정의하는 소비자 interface `Hosting`(`OpenPR`·`CreatePR`·`CommentPR`·`PRHead`·`ReadyPR`·`MergePR(ctx, n int, head string)`)을 gitops의 구조체가 만족시키고 (§3.2), `MergePR`은 40자 소문자 hex head를 검사하고 `--match-head-commit <head>`로 병합한다. release가 쓰는 git 명령 `push`(기존 §16.7-1)·`PushCommit(ctx, remote, commit, branch string)`(`git push -- <remote> <commit>:refs/heads/<branch>`, §17.27-2의 입력 검사·환경, force 없음)·`fetch <remote> <branch>`·`merge-base <a> <b>`·`rev-list <a>..<b>`도 gitops의 메서드이며 engine의 `Git` interface에 더한다. engine 테스트는 fake로, gitops 테스트는 임시 디렉터리에 `go build`한 작은 프로그램을 `gh` 자리에 꽂아 gh 없이 돈다 (gh를 설치하지 않은 환경에서도 `go test ./...`가 통과한다). §2.1의 gitops 설명과 §13의 외부 CLI·외부 네트워크 문장을 이 절이 고친다. §13 "Theora는 사용자의 작업 tree를 수정하지 않는다"는 그대로다 (fetch는 remote-tracking ref만 갱신한다).

**상태 표시.** `theora status`(UI `/status`)의 `MAESTRO` 절 앞에 `RELEASE` 절: (1) 가장 최근 release run 한 줄 `PR #<n> <url>  <running <step> | merged <commit 12자> | fix goal <id> | head_moved | fix_limit | nothing_to_release | <failure>>  <finished_at, running이면 started_at>` (PR 번호·URL은 2에 이르기 전이면 비어 있다. step이 없으면 칸은 `running`. §17.21-4) (2) 그 run이 등록한 fix Goal이 `done`이 아니면 `fix goal <id>  <Goal 상태>`. release run이 하나도 없으면 절을 쓰지 않는다. `run.state`는 0의 push 성공이 `push_failed`를 지우는 것 말고 바뀌지 않는다.

**예산.** `core/engine`은 2026-10-07 기준 약 3,100줄(비공백 production 줄. logical lines는 `core/policy`가 센다)이고 이 절은 약 400줄을 더한다. 3,500을 넘으면 `release-run` Task가 §3.1의 `core/<pkg>` 상한을 4,000으로 올리고 `core/policy`의 값을 같은 PR에서 고친다 (2026-10-07 사용자 결정: 상한을 올리지 쪼개지 않는다). `core/` 패키지 수 10은 그대로다 (gh는 gitops에 둔다).

**바뀌는 문장.** 이 설계 PR이 고친다: §2.1(gitops), §4.4(`release_failed`), §4.5(tick 목록), §5 산문(재구성 조건), §10(`run` 시작 검사, `status`의 `RELEASE` 절), §13(외부 CLI·네트워크), §15, §17.5("마지막 예외"와 6절 문장), §17.8-1(wake 원천에 release), `OPERATOR-BRIEF.md` 6절(`release_branch`가 있으면 6-1·6-6·6-7·6-8은 §17.9가 한다. 6-2~6-5는 사람의 주기 확인이며 병합 조건이 아니다), `AGENTS.md`·`REVIEW-PROTOCOL.md` 6절(통합 브랜치 → `main` 병합은 §17.9의 release가 한다). 코드가 파싱하는 §5 schema 블록과 §11 설정 블록은 각각 `release-store`·`release-config` Task가 고친다.

**완료 조건.** `TestConfigReleaseBranchMustDifferFromBranch`, `TestRunRefusesReleaseWithoutUpstreamOrGh`(둘 다 exit 2, 문구에 명령), `TestRunsRebuildAddsReleaseStage`(`maestro`는 있고 `release`는 없는 옛 CHECK의 DB → 행 그대로, `release` stage 수용), `TestHostingRunsGh`(가짜 gh 프로그램으로 여섯 호출의 argv와 JSON 해석. `mergeCommit`은 `{"oid":…}`), `TestGitFetchMergeBaseRevList`(임시 저장소 둘로 fetch·merge-base·rev-list), `TestE2EReleaseMergesOnPass`(마지막 Task `done` → release run 안에 gate run → fake Hosting에 PR 생성·`Verdict: PASS` 코멘트·head로 merge → result `merged_commit`, packet에 `# Release`·`# Goals`), `TestE2EReleaseRegistersFixGoal`(`changes_requested` → `fix-<pr>-1`의 Task spec에 findings, 병합 없음 → fix Goal `done` → 두 번째 release가 같은 PR에 `# Prior findings`를 넣고 병합), `TestReleaseGateFailureRegistersFixGoal`(review 없이 gate 출력이 spec에), `TestReleaseWaitsForOpenGoals`(`open` Goal이 하나 있으면 run 없음), `TestReleaseSkipsReleasedHead`(head가 `<remote>/<release>`의 조상이면 result `nothing_to_release`, PR·gate 없음), `TestReleasePushesBeforePR`(remote가 뒤처져 있으면 push 뒤 PR; push 거부 → `release_failed`), `TestReleaseHeadMovedSkipsMerge`, `TestReleaseFixLimit`(접두 `fix-<pr>-` Goal 셋 뒤 네 번째는 `fix_limit`, 등록 없음; 같은 head로 재시작하면 (b)가 release run을 열지 않는다), `TestReleaseRetriesAfterProviderBackoff`(reviewer 루프가 `provider_unavailable`로 끝남 → backoff 해제 뒤 새 release run), `TestReleaseRestartRedoes`(`running`으로 남은 release run → 시작 시 `interrupted`로 닫히고 새 release run; (a) 없이 모든 Goal이 `done`인 시작도 release한다), `TestReleaseGhFailureIsReleaseFailed`, `TestStatusShowsRelease`. 변경 허용 경로: `core/config/`, `core/store/`(schema·재구성·조회), `core/gitops/`(gh, fetch·merge-base·rev-list, release worktree — `maestroPath`의 허용 basename에 `release`), `core/engine/`, `core/agent/`(release packet 제목을 agent의 packet 조립이 받는다면 그 부분만), `core/graph/`(Goal 상태 파생이 필요하면), `cmd/theora/`(`run.go`·`main.go`·`output.go`·`ui.go`·`ui.html`과 테스트), `roles/reviewer/agent.md`(release review 절. 16,000자 상한), `core/policy/`(engine 상한), `docs/core/DESIGN.md`(§3.1, §5, §11, §17.9 정정), `docs/core/TASKS.md`. §17.7·§17.8이 먼저 병합돼 있어야 한다. Task는 여섯이다: `release-config`, `release-store`, `release-hosting`, `release-review`(packet·코멘트·PR 본문·fix Goal 본문의 순수 조립과 reviewer 계약), `release-run`(시작 조건·run·절차·`Hosting` 연결), `release-status`.

### 17.10 재빌드와 교체 시점 분리

> **바뀜 (2026-10-10):** `project.release_branch`가 있으면 재빌드 판정 head는 로컬 release 브랜치다 — [docs/design/p2-rebuild-main.md](../design/p2-rebuild-main.md)가 정본이다.

**관측 (2026-10-07, p2-release 운영 로그).** §17.5의 재빌드는 빌드가 끝난 tick에 바로 `ErrRestartInto`를 돌려주고, 그때 열려 있던 run을 전부 `interrupted`로 닫는다. 09:26:24에 `release-hosting`이 병합되자 head `ff9ca971`의 빌드가 09:28:25에 끝났다. 그 순간 다른 Task(`release-store`)의 gate run 674(09:27:34 시작)가 끊겼고, 새 자식이 run 675로 같은 gate를 처음부터 다시 돌렸다(1분 48초). §17.2의 재진입 표는 gate·review를 이어 가지 않고 다시 실행한다(성공으로 닫힌 직후에 끊겨도 그렇다). 그래서 이 단계들을 끊으면 그만큼을 통째로 잃는다. 반면 implement는 대화를 복원해 이어 가므로 끊어도 잃는 것은 재독 한 번이다. 재빌드할지는 병합 diff가 정한다(`core`·`cmd/theora`·`go.mod`·`go.sum`). 이 Goal의 Task 여섯 개는 `touches`가 전부 이 경로에 걸려서, 시작 전 예측(`touches`)으로는 고를 것이 없다. 실제로 고를 수 있는 것은 빌드 시점이 아니라 **교체 시점**이다.

**변경.** 빌드는 지금처럼 head가 바뀌자마자 한다. 끝난 바이너리로의 **교체**는 다시 실행해야 하는 stage가 하나도 열려 있지 않을 때 한다. 교체 대기 동안의 규칙(§17.5 절차 3을 대체한다):

1. **교체 대기 진입.** §17.5 절차 2까지 통과한 바이너리가 생기면 engine은 `ErrRestartInto`를 바로 돌려주지 않는다. 바이너리 경로와 그 head, 진입 시각을 메모리에 들고 교체 대기에 들어가며 INFO 한 줄을 남긴다(`rebuild ready; waiting`, head, 기다리는 run id 목록).
2. **대기 중 시작하지 않는 것.** 새 attempt(prepare), 시작 시 재진입을 기다리는 attempt(§17.2), Maestro run(§17.5), release run(§17.9). 이들은 교체 뒤 새 자식이 시작 조건을 다시 판정한다. 대기에 들어가면 교체는 반드시 온다(4 또는 6의 상한). 그래서 대기 중 보류한 release는 새 자식의 §17.9 (b)가 판정하고, 대기 중 (a)·(c)는 판정하지 않는다. **빌드 중**(대기 전)에는 아무것도 보류하지 않는다: 빌드가 실패하면 교체가 없고, 한 번만 참인 §17.9 (a)·(b)를 보류하면 다시 오지 않는다. 빌드 중에 시작한 Maestro·release run은 대기에 들어가면 4가 기다리는 작업이다 (release는 gate·review 한 번이라 보통 6의 상한 안에 끝난다). 대기 중에도 완료 수집·병합·store Actions·wake는 그대로다.
3. **대기 중 계속하는 것.** 이미 시작한 attempt는 막지 않는다. capture→gate→review→merge 사슬은 끝까지 가고, implement가 끝난 attempt도 그대로 사슬에 들어간다(§17.2 표에서 implement 직후에 끊으면 implement를 다시 연다). gate·review 실패로 열리는 fix round implement도 그대로 시작한다. 이것은 교체 때 끊겨도 이어 간다.
4. **교체 조건 (tick마다 완료 수집 뒤. 대기에 들어간 그 tick에도 판정한다).** 판정은 store의 `running` 행이 아니라 engine이 추적하는 작업으로 한다: stage가 run을 닫은 뒤 다음 stage의 run을 열기 전의 틈에도 §17.2는 마지막 stage로 재진입하므로(성공으로 닫힌 gate·review도 다시 실행, prepare 뒤는 §4.6 reset) 그 틈은 안전하지 않다. attempt 작업마다 마지막으로 연 run의 stage·id와 그 run이 열려 있는지를 mutex 아래 둔다 (run을 닫아도 다음 run을 열 때까지 지우지 않는다). 다음이 모두 참이면 지금의 §17.5 절차 3(§4.5의 정지, 열린 implement run `interrupted`)과 4를 한다:
   - 모든 attempt 작업이 **열린** implement run 안에 있고, 그 run이 `continued_from` 없는 round 1이거나 `model_request`를 하나 이상 남겼다 (§17.2 표에서 이 경우만 이어 간다. 이어 간 round 1 run이 첫 요청 전에 끊기면 앞 run의 대화를 버린다. 닫힌 implement는 다시 열리고, 요청 없는 round ≥ 2 implement는 그 round를 일으킨 gate·review를 다시 실행한다).
   - Maestro 작업과 release 작업이 없다.
   - 빌드가 진행 중이 아니고, 마지막 빌드 시도(성공·실패) 뒤로 통합 브랜치에 빌드 경로 변경이 없다 (5).
   교체하는 바이너리는 대기 중 마지막으로 성공한 빌드이며 `last_restart.reason`에는 그 바이너리의 head를 적는다. 대기 중 attempt가 implement에 들어가거나 첫 요청을 남겨도 wake는 없으므로(§17.8-1은 작업 완료만 깨운다) 판정은 다음 tick(최대 `tick_interval`)에 된다. 그동안 늦어지는 것은 교체와 admission뿐이다.
5. **빌드 중·대기 중 head가 다시 움직이면.** 빌드 중이나 대기 중의 병합(3의 사슬)이 마지막 빌드 시도의 head 대비 `core`·`cmd/theora`·`go.mod`·`go.sum`을 바꾸면 새 head로 §17.5 절차 1~2를 다시 한다 (대기는 유지한다. 빌드 중이면 4는 거짓이다). 성공하면 그 바이너리로 바꿔 든다. 실패하면 §17.5대로 WARN을 남기고 들고 있던 바이너리를 그대로 쓴다: 실패한 head도 "마지막 빌드 시도"이므로 4의 셋째 조건은 다시 참이 될 수 있다 (옛 head의 바이너리라도 실행 중인 것보다 새롭다. 빌드 실패 기록은 메모리에만 있으므로 새 자식은 그 head를 한 번 다시 빌드한다). 빌드 경로를 바꾸지 않은 병합(문서 등)은 다시 빌드하지 않는다. 대기 중 병합마다 교체를 한 번씩 하지 않고 마지막 head로 한 번만 교체하는 것이 목적이다.
6. **대기 상한.** 대기 진입 뒤 **30분**(상수)이 지나면 4의 조건과 무관하게 교체한다. 열린 run은 지금처럼 `interrupted`가 되고 §17.2가 다시 실행한다. 대기 중에는 새 attempt가 시작하지 않으므로 대기는 진행 중인 사슬의 길이로 끝나지만, review 한 번(`max_run_duration`)이나 이어서 끝나는 implement들 때문에 길어질 수 있어 상한을 둔다. 상한에 걸리면 INFO 대신 WARN.
7. **종료.** 대기 중 Ctrl+C는 지금과 같다(§4.5, 교체 없이 exit). 대기 상태는 메모리에만 있다. 재시작한 자식은 §17.5대로 자기 revision과 head를 다시 비교한다.

**바뀌지 않는 것.** 빌드 조건·빌드 절차·`version` 확인(§17.5 절차 1~2), exit 3과 부모의 교체(§17.5 절차 4, 부모 표), §17.2의 재진입 표, `touches` 배제(§4.5). 대기 상태는 `run.state`·`status`에 더하지 않는다(1의 INFO 줄과 `/run`의 열린 run으로 충분하다).

**예산.** `core/engine`에 약 80줄. §17.9의 `release-run`이 상한을 4,000으로 올린 뒤에도 넘으면 이 Task가 §3.1의 `core/<pkg>` 상한을 4,500으로 올리고 `core/policy`의 값을 같은 PR에서 고친다(2026-10-07 사용자 결정: 상한을 올리지 쪼개지 않는다).

**바뀌는 문장.** 이 설계 PR이 고친다: §4.5 tick 목록(재빌드 뒤 "교체 판정"), §17.5 절차 3(이 절을 가리킨다), §17.9 시작 조건(교체 대기 중 보류는 §17.10-2).

**완료 조건.** `TestRebuildWaitsForGateBeforeSwitch`(빌드 완료 시 다른 Task의 gate run이 열려 있음 → `ErrRestartInto` 없음, gate가 끝난 다음 tick에 교체, 같은 때 열린 implement run은 `interrupted`), `TestRebuildPendingHoldsAdmission`(대기 중 ready Task·재진입 대기 attempt·Maestro 시작 조건이 참이어도 run이 열리지 않음), `TestRebuildPendingReleaseAfterSwitch`(마지막 Task의 병합이 core를 바꿈 → 빌드 중에는 release run이 그 tick에 열림; 대기 중 모든 Goal이 done이 됨 → release run 없음 → 교체 뒤 새 Engine의 시작에서 release run이 열림; 빌드 실패 → 대기 없이 지금처럼 release), `TestRebuildPendingFinishesChain`(대기 중 implement가 끝난 attempt가 capture·gate·review·merge까지 간 뒤 교체), `TestRebuildPendingRebuildsOnNewHead`(대기 중 병합이 core를 바꿈 → 새 head로 다시 빌드 → 교체 한 번, `next`의 경로는 새 head의 바이너리; docs만 바뀐 병합 → 다시 빌드하지 않음; 새 head 빌드 실패 → 들고 있던 바이너리로 교체), `TestRebuildPendingWaitsBetweenStages`(gate run이 성공으로 닫히고 review run이 열리기 전의 tick, implement run이 닫히고 capture가 열리기 전의 tick, 요청 없는 round 2 implement → 모두 교체 없음), `TestRebuildPendingCap`(30분 뒤 열린 gate run이 있어도 교체, run은 `interrupted`). 기존 `TestRebuildTriggersOnCoreChange`·`TestRebuildStopsActiveRun`·`TestRebuildUsesProjectExecutor`(열린 run이 4를 만족하거나 없으면 대기에 들어간 그 tick에 교체)는 그대로 통과한다. 변경 허용 경로: `core/engine/`, `core/policy/`(engine 상한), `docs/core/DESIGN.md`(§3.1 상한을 올릴 때만). §17.9가 먼저 병합돼 있어야 한다(`release-run`과 같은 `core/engine/` 파일을 바꾼다). Task는 하나: `rebuild-switch`.

### 17.11 운영 콘솔, provider 한도, Telegram

**관측 (2026-10-07).**
- **지금 UI.** §16.1의 `/`는 `status`의 텍스트 표 전체(closed Goal의 superseded Task까지 80여 줄)와 Task id 입력 폼이다. 실행 중인 Task가 끝난 Task 사이에 묻히고, log는 `/log` 원문이 `<pre>`에 그대로 나온다. 사용자 평가: "UI나 대시보드라고 부르기도 민망한 수준".
- **`codex/console-ui` 브랜치** (70a290b0, base 07e8d044, 17파일 +1,886). 사용자가 따로 시킨 콘솔이다. 이 절의 재료로만 쓰며 병합하지 않는다. core/p2 위에서는 충돌 4파일과 `uiHandler` 인자 수 변경으로 빌드가 실패하고, cmd/theora가 2,114줄이 된다. 설정 저장은 `config.Load` 결과를 통째로 `config.Save`해서 기본값(특히 `runtime.Caller`로 정한 `project.role_contracts` 절대경로)을 파일에 박고 maestro의 implementer 상속을 끊는다. 실제 DB로 띄우면 closed Goal의 Task 8개가 Blocked 맨 위에 오고, log 패널은 implementer 지시문 원문으로 시작한다. 실행·Goal 추가·로그인 버튼은 CLI 명령을 알려 주는 대화상자이고, 계정 카드는 늘 "한도 정보 없음"이다. 쓸 만한 것: 레이아웃·CSS(다크 테마, 접히는 사이드바, 오른쪽 상세 패널), `esc()`·`textContent`로 일관된 이스케이프, 요청 순서 번호, 입력 중 폼 보존, store의 `LatestTaskRuns`·`StageUsage` SQL.
- **참고 화면.** 사용자가 준 스크린샷 7장(`.theora/console-ref/1~7.png`, 저장소 밖). 구현 모델은 이미지를 읽지 못하므로 아래 17.11-2가 글로 옮긴 정본이다.
- **provider 한도의 출처 (2026-10-07 live probe, 세 provider 모두 구독 OAuth).**
  - Codex: 응답 헤더에는 `x-codex-plan-type`·`x-codex-primary-reset-at` 등만 있고 **사용률 헤더가 없다** (legacy-core가 읽던 `x-codex-primary-used-percent`는 더 오지 않는다). `GET https://chatgpt.com/backend-api/wham/usage`(헤더 `Authorization: Bearer`, `ChatGPT-Account-ID`, `User-Agent`·`Originator`는 `codex_cli_rs`)가 200 JSON을 준다: `plan_type`, `rate_limit.{allowed,limit_reached}`, `rate_limit.primary_window`·`secondary_window`(각각 `null` 또는 `{used_percent, limit_window_seconds, reset_after_seconds, reset_at(unix 초)}`), `credits.{has_credits,unlimited,balance(문자열)}`. 관측값: primary 604800초(주간) 88%, secondary `null`. 출처: legacy-core `internal/studio/catalog_observation.go`의 `codexQuotaSource`.
  - Claude: `GET https://api.anthropic.com/api/oauth/usage`(헤더 `Authorization: Bearer`, `anthropic-beta: oauth-2025-04-20`, `User-Agent`는 auth 파일의 `user_agent`)가 200 JSON을 준다. 쓰는 필드는 `limits[]`의 `{kind(session|weekly_all|weekly_scoped|…), percent(0~100 수), severity(normal|warning|…), resets_at(RFC3339), scope(null 또는 {model:{display_name}})}`뿐이다. 관측값: session 9%, weekly_all 49%, weekly_scoped(Fable) 82% warning. 그 밖의 필드(`five_hour`·`seven_day`·코드명 키들·`extra_usage`·`spend`)는 읽지 않는다. 응답 헤더 `anthropic-ratelimit-unified-{5h,7d}-{utilization(0~1),reset}`도 있지만 모델별 주간 한도가 없어 쓰지 않는다.
  - xAI: 사용량 엔드포인트가 없다 (`/v1/usage`·`/v1/rate-limits`·`/v1/subscription` 404, `/v1/api-key` 401). SuperGrok의 주간 사용량 풀은 grok.com 설정 화면에서만 보인다. 응답 헤더 `x-ratelimit-{limit,remaining}-{requests,tokens}`(관측: 8,300 요청, 53,000,000 토큰, 남은 값 = 한도)만 있다. `/v1/models` 응답에는 이 헤더가 없다.
- **provider 한도의 출처 재관측 (2026-10-07 오후, 운영 세션. 위 항목과 다른 것만).** 요청마다 "pong" 한 단어 응답, token refresh 요청은 transport에서 막고 auth 파일은 바꾸지 않았다.
  - Codex 응답 헤더(`chatgpt.com/backend-api/codex/responses`, 200)에 사용률이 **온다**: `x-codex-primary-used-percent: 1`, `x-codex-primary-window-minutes: 10080`, `x-codex-primary-reset-at: <unix 초>`, `x-codex-primary-reset-after-seconds`, `x-codex-secondary-used-percent: 0`·`-window-minutes: 0`·`-reset-at:`(빈 값), `x-codex-plan-type: pro`, `x-codex-credits-{balance,has-credits,unlimited}`(`62372.5615070000`, `True`, `False`). 오전 관측과 다르다. 서버가 헤더를 넣다 빼다 할 수 있으므로 빠진 응답은 "변화 없음"으로 다룬다.
  - Claude 응답 헤더(`/v1/messages`, 200): `anthropic-ratelimit-unified-5h-{utilization,reset,status}`·`-7d-{…}`(utilization 0~1, reset unix 초, status `allowed`). **Fable 요청에만** `anthropic-ratelimit-unified-7d_oi-{utilization,reset,status,surpassed-threshold}`가 더 온다 (관측 0.82, `allowed_warning`, 0.75). 같은 시각 `oauth/usage`의 `weekly_scoped`(`scope.model.display_name: "Fable"`)가 82% `warning`이고 resets_at이 같다. `claude-opus-5-5`·`claude-sonnet-4-6` 요청에는 `7d_oi`가 없다. 헤더 이름에 모델 이름은 없다.
  - Claude의 User-Agent 버전: auth 파일의 `claude-cli/2.1.231 (external, cli)`로 `claude-fable-5-1`을 요청하면 400 `Claude Code 2.1.231 does not support this model; version 2.1.251 or newer is required`. 메모리에서만 `2.1.292`로 바꾸면 200. 지금은 버전이 `theora login` 때 `claude --version`으로 한 번 정해지므로 새 모델을 쓰려면 CLI 업데이트와 재로그인이 필요하다. `https://api.github.com/repos/anthropics/claude-code/releases/latest`의 `tag_name`(`v2.1.292`)은 저장소 `CHANGELOG.md` 첫 항목·npm `@anthropic-ai/claude-code` latest와 같다. Codex는 `User-Agent: codex_cli_rs`(버전 없음)로 응답·`wham/usage` 모두 200이다 (`openai/codex` release `rust-v0.160.1`). xAI는 `api.x.ai`·아래 billing 모두 버전 헤더 없이 200이고, `xai-org/grok-build` 저장소에는 release가 없다.
  - xAI 주간 사용량: grok CLI의 `/usage`(Usage limit 탭)가 부르는 `GET https://cli-chat-proxy.grok.com/v1/billing?format=credits`(헤더 `Authorization: Bearer <xai access token>`만)가 200 JSON을 준다: `config.creditUsagePercent`(0~100 수, 관측 1.0), `config.currentPeriod.{type(USAGE_PERIOD_TYPE_WEEKLY),start,end(RFC3339)}`, `config.productUsage[{product,usagePercent?}]`, `config.onDemandCap`·`onDemandUsed`·`prepaidBalance`(`{val}`), `isUnifiedBillingUser`, `billingPeriodStart`·`End`. plan 이름은 없다 (grok TUI의 `SuperGrok`은 이 응답 밖에서 온다). 쿼리 없는 `/v1/billing`은 월 단위 종량제 이력이며 쓰지 않는다.

**사용자 결정 (2026-10-07).**
1. 처음에는 PC에서만 본다 (바인드는 지금처럼 127.0.0.1). 밖에서의 상황 확인은 Telegram으로 한다.
2. `theora ui`는 엔진과 **별개 프로세스**로 남는다. 엔진의 재빌드 교체·재시작·정지 중에도 UI가 떠 있어야 하기 때문이다. Telegram도 같은 프로세스에서 돈다.
3. 설정 편집은 UI에서 한다 ("UI로 쓰다가 설정 바꾸려고 CLI를 여는 불편한 짓은 하지 않는다"). Role·모델 편집에 fast mode(`service_tier: priority`)를 포함한다. 엔진 시작·정지, provider 연결·해제, Goal 추가도 UI에서 한다.
4. 한도는 Codex·Claude·xAI 셋 다 보인다. 출처가 없는 값(절대 토큰 한도, 청구일, 달러 비용)은 만들지 않는다. (오후 결정 8로 xAI 주간 풀은 billing 조회에서 온다.)
5. Telegram은 `/status` 조회와 알림 셋: needs_input 질문(답장이 곧 answer), Task blocked·Maestro escalate, Goal Task 완료·착륙 시작과 결과 (p2-goal-branch §8). needs_input·blocked는 Maestro가 사람에게 넘긴 뒤에만 보낸다 (§17.18). 한도 경고 알림은 넣지 않는다.
6. 여러 프로젝트·provider당 여러 계정은 **나중에** 한다 (급하지 않다. 여러 계정은 같은 날 저녁 §17.14로 설계했다). 이번에는 프로젝트 하나·provider당 계정 하나이되, 화면은 목록 구조(사이드바 프로젝트 목록, provider별 계정 카드 목록)로 만들어 항목만 늘리면 되게 한다.
7. `codex/console-ui`는 병합하지 않고 재료로 쓴다. Merge gate·환경·GitHub·위험 구역 설정 탭은 넣지 않는다.
8. (오후) 매 tick마다 provider에 사용량을 요청하지 않는다. 한도는 평소 **엔진이 받은 provider 응답 헤더**로 갱신하고, 한도 카드의 **새로고침 버튼**을 누르면 엔진이 provider마다 조회를 한 번 한다. 어느 쪽이든 엔진이 store에 쓰고 그 결과가 화면까지 와서 갱신된다. `theora ui`는 provider에 한도 요청을 보내지 않는다.
9. (오후) token refresh는 엔진만 한다. 그래서 프로세스 간 refresh lock(`<auth>.lock`)은 두지 않는다 (quota-source attempt 1의 review가 지적한 stale lock 삭제 경합과 그것을 막으려던 guard 파일·플랫폼 예외 요청이 함께 사라진다).
10. (오후) CLI 버전을 User-Agent로 요구하는 provider는 그 CLI의 GitHub release에서 하루 한 번 버전을 가져온다. 재로그인하지 않는다 (§17.12).
11. (오후) Claude·xAI 로그인도 Theora가 CLI와 같은 OAuth 흐름으로 직접 한다. CLI가 없는 PC에서도 된다 (§17.12).
12. (저녁) UI와 엔진(부모·자식)의 수명은 결정 2대로 별개다. 다만 `theora run` 부모는 시작할 때 살아 있는 UI가 없으면 UI 하나를 띄운다 (아래 17.11-1 '부모가 띄우는 UI'). 그래서 어느 쪽으로 시작해도 UI가 뜨고, 같은 콘솔이므로 그 터미널의 Ctrl+C면 함께 끝난다. 엔진 정지·`UI 재시작` 버튼·`UI 종료`는 17.11-1 그대로다. 부모가 엔진과 UI를 모두 감독하는 안(대기 상태, `start`·`quit` 파일, UI 자동 교체, `theora stop`)은 검토했으나 부모 로직이 늘어 채택하지 않았다 (부모는 핫 교체되지 않는다, §17.5). 구현은 `telegram` Task가 한다.

#### 17.11-1 프로세스와 신호

- **`theora ui`가 운영 창구다.** `127.0.0.1:7470`(§16.1)의 HTTP와 Telegram long polling(17.11-4)을 한 프로세스에서 돌린다. 엔진(`theora run`)이 없어도 뜨고, 엔진이 재빌드로 자식을 바꾸거나 멈춰도 계속 산다.
- **엔진 신호.** `theora ui`는 §17.8-3대로 `127.0.0.1:7471`(주입 주소)에 접속을 하나 유지한다. 바이트를 받거나 접속이 새로 성립하면(엔진이 막 떴다) "바뀜"으로 보고 SSE 구독자 전원과 Telegram 알림 판정에 알린다. 접속이 끊기면 "엔진 신호 없음"을 알리고 10초마다 재접속한다.
- **엔진 상태.** 부모(`theora run`)는 `run.state`의 `parent`에 자기 `pid`를 더 쓴다 (`parentState.PID`). `runParent`는 두 번째 부모 거부 검사(아래)를 통과한 뒤 defer를 걸고, 모든 반환 경로에서 파일의 `parent.pid`가 **자기 pid일 때만** 0으로 다시 쓴다 (`ui.pid`와 같은 규칙. 먼저 끝난 다른 부모가 살아 있는 부모의 pid를 지우지 않게). 강제 종료된 부모가 남긴 pid는 `run.lock`의 자식 pid와 같은 알려진 한계다 (pid 재사용 시 잘못 살아 있다고 볼 수 있다). 부모가 살아 있어도 자식이 없는 때가 있다: 교체 사이, `failures.retry`의 대기, 부모의 Maestro 질의(수 분). 그래서 상태는 둘로 판정한다: 부모 pid나 `run.lock`의 자식 pid 중 하나라도 `processAlive`면 `running`이고, 부모만 살아 있으면 화면에 "재시작 중"으로 보인다. 둘 다 죽었으면 `stopped`. §16.1의 텍스트 경로 `/run`은 CLI와 같은 결과를 위해 지금처럼 자식만 본다 (콘솔의 판정은 `/api/snapshot`의 `engine.state`).
- **SSE.** `GET /events`는 `text/event-stream`이다. 연결 직후와 바뀔 때마다 데이터 없는 `event: changed`를, 7471 접속이 끊기거나 이어질 때 `event: engine`을 보낸다. 30초마다 주석 줄(`: keepalive`)을 쓴다. 7471 접속이 없는 동안("엔진 신호 없음")은 60초마다 `event: changed`를 보낸다: 자식 없이 부모가 도는 Maestro 질의의 store 쓰기(한도 헤더 포함)처럼 wake를 보낼 곳이 없는 쓰기도 화면에 오게 한다 (store 읽기만 일으킨다). 페이지는 두 event에 `/api/snapshot`을 다시 가져온다. polling은 SSE가 끊긴 동안의 60초 fallback과, 엔진 시작·정지 요청이 성공한 뒤 상태가 바뀔 때까지 최대 30초 동안의 1초 다시 받기(§17.26-2)뿐이다. 브라우저 `EventSource`가 스스로 재접속하므로 UI 재시작(아래) 뒤에도 페이지는 그대로다.
- **엔진 시작.** `POST /engine/start`: 부모 pid나 자식 pid 중 하나라도 살아 있으면 409. 아니면 UI 자신의 실행 파일(`os.Executable`)로 `run --project <path>`를 시작한다. stdout·stderr는 `.theora/runtime/run.log`에 append(0600)하고 stdin은 없다. 프로세스 그룹 플래그는 두지 않는다 (§3.2 플랫폼 분기 금지). 그래서 UI를 띄운 터미널의 Ctrl+C는 엔진에도 간다. 화면의 `엔진 정지` 버튼 툴팁에 이것을 한 줄로 적는다. 시작한 프로세스를 `Wait`하는 goroutine 하나가 종료 코드를 로그에 남기고 "바뀜"을 알린다. UI가 먼저 끝나도 엔진은 계속 돈다.
- **엔진 정지.** `POST /engine/stop`: 부모와 자식이 모두 죽었으면 409 (부모만 살아 있어도 받는다). `.theora/runtime/stop` 파일을 만들고 7471에 접속했다 닫는다. 자식은 wake를 받을 때와 tick마다 이 파일을 보고, 있으면 자기 실행 ctx를 취소한다. 이후는 Ctrl+C와 같다 (§4.5: 열린 run은 `interrupted`, implement는 §17.2로 이어 간다). 자식이 exit 0으로 끝나면 부모도 0으로 끝난다 (`parentExit`). 부모는 다음 자식을 띄우기 전(교체·재시도·Maestro 질의 뒤)마다 `stop` 파일을 보고, 있으면 지우고 exit 0. 부모는 첫 자식을 띄우기 전에 **자기 시작 시각보다 오래된** `stop` 파일만 지운다 (파일 ModTime을 `runParent` 시작 때의 `opts.clock.Now()`와 비교한다. 테스트는 `os.Chtimes`로 mtime을 맞춘다. 시작 직후 누른 정지가 사라지지 않게, 그보다 새 파일은 첫 자식 전에 확인되어 exit 0). 부모는 시작할 때 `run.state`의 `parent.pid`가 자기가 아니고 살아 있으면 "이미 실행 중인 theora run(pid <n>). theora가 아니면 .theora/data/run.state의 parent.pid를 0으로 고친 뒤 다시 실행하라"로 exit 1 한다 (두 번째 부모가 pid·stop 파일을 덮지 않게). 교체 대기(§17.10) 중의 정지도 같다.
- **부모가 띄우는 UI (결정 12).** `runParent`는 두 번째 부모 거부 검사를 통과한 뒤, 첫 자식을 띄우기 전에 한 번 UI가 살아 있는지 본다: `ui.pid`가 있고 그 pid가 `processAlive`이고 7470 `GET /run`이 응답하면 산 것이다. 아니면 첫 자식과 같은 실행 파일로 `ui --project <path>`를 보통 `os/exec`로 띄운다 (프로세스 그룹 플래그 없음, 같은 콘솔. stdout·stderr는 `.theora/runtime/ui.log`에 append(0600), stdin 없음). 실패하면 WARN 한 줄이고 엔진은 그대로 띄운다. 띄운 프로세스를 `Wait`하는 goroutine 하나가 종료 코드를 로그에 남긴다 (§3.2 예외). 부모는 그 뒤 UI에 관여하지 않는다: 자식 교체·재시도 때 다시 확인하지 않고, 부모가 끝나도 UI를 끄지 않는다 (같은 콘솔의 Ctrl+C는 UI에도 간다. 엔진만 끄는 것은 `엔진 정지`, 새 바이너리는 `UI 재시작`). UI가 `엔진 시작`으로 띄운 부모는 UI가 살아 있으므로 띄우지 않는다. 7470 주소·`ui.pid` 경로·실행기는 테스트에서 주입한다.
- **UI 재시작.** 다음이 모두 참이면 화면이 "새 버전 있음"과 `UI 재시작` 버튼을 보인다: 엔진이 `running`, `run.state`의 `binary_revision`(실행 중 자식)이 UI의 `engine.BinaryRevision()`과 다름, UI의 revision이 자식 revision의 조상(`git merge-base --is-ancestor <ui> <child>`, 프로젝트 저장소에서. 실패하거나 아니면 버튼 없음. 손으로 더 새로 빌드한 UI가 옛 바이너리로 내려가지 않게), `.theora/runtime/next`가 가리키는 파일이 있음. `POST /ui/restart`: 응답을 보낸 뒤 listener와 Telegram polling을 닫고, 자기 `ui.pid`를 지운 뒤 `next`의 바이너리로 같은 인자의 `ui`를 시작한 뒤 exit 0. 새 UI의 stdout·stderr는 `.theora/runtime/ui.log`에 append한다. 옛 UI가 `ui.pid`를 지운 뒤 새 UI가 listen할 때까지(최대 5초) `theora ui stop`은 "실행 중인 UI 없음"으로 끝난다 (알려진 한계). 새 UI는 production 주소 7470의 listen이 실패하면 5초 동안 200ms 간격으로 다시 시도한다 (테스트는 주입 주소를 쓴다). 재시작한 UI에는 터미널 Ctrl+C가 닿지 않으므로 설정 화면 맨 아래에 `UI 종료`(`POST /ui/stop`: 응답 뒤 정상 종료)를 두고, CLI `theora ui stop`도 둔다 (2026-10-07 사용자 요청). `theora ui`는 listen에 성공하면 `.theora/runtime/ui.pid`(0600, pid)를 쓰고, 끝날 때 파일 내용이 자기 pid일 때만 지운다 (재시작한 새 UI의 파일을 지우지 않게). `theora ui stop`: (1) `ui.pid`를 읽는다. 없거나 그 pid가 죽어 있으면 "실행 중인 UI 없음"으로 exit 1 (남은 파일은 지운다). (2) 7470에 `POST /ui/stop`(본문 `{}`, `Content-Type: application/json`, Origin 없음)을 보낸다. **연결이 거부되면**(7470에 아무도 없음) kill하지 않는다: `ui.pid`는 죽은 UI가 남긴 것이고 그 pid는 다른 프로세스에 재사용됐을 수 있으므로, 파일을 지우고 "실행 중인 UI 없음"으로 exit 1. (3) 2xx 응답을 받고 5초 안에 pid 프로세스가 끝나면 exit 0. (4) 7470이 연결을 받았는데 5초 안에 응답이 없거나, **2xx** 응답 뒤 5초가 지나도 pid가 살아 있으면 `os.Process.Kill`로 끝내고 파일을 지운 뒤 exit 0 (플랫폼 분기 없음). 2xx가 아닌 응답이면 7470은 UI가 아니므로 kill하지 않고 그 응답을 보이며 exit 1. 남는 한계: 죽은 UI가 남긴 `ui.pid`의 pid가 재사용됐는데 7470을 다른 프로그램이 잡고 연결만 받고 응답하지 않으면 그 pid를 끝낼 수 있다. 7470 주소와 `ui.pid` 경로는 테스트에서 주입한다.

#### 17.11-2 화면

정적 자원은 `cmd/theora/console/`의 `index.html`·`console.css`·`console.js`(필요하면 `views.js`)이며 embed한다. 외부 자원은 없고 CSP는 `default-src 'self'`(`codex/console-ui`의 헤더 그대로)다. `/`가 이 콘솔이다. 기존 `ui.html`은 지운다. §16.1의 텍스트 경로(`/status`·`/log`·`/run`·`/usage/<goal>`)는 CLI와 같은 결과를 내는 경로로 남는다. `GET /usage`는 `Accept`에 `text/html`이 있으면 같은 `index.html`을, 없으면 텍스트를 주며 둘 다 `Vary: Accept`다 (§17.20-3). `/tasks`·`/done`·`/projects`·`/usage`·`/usage-view`·`/settings`·`/settings/<tab>`(tab은 `accounts`·`roles`·`notify`)·`GET /task/<goal>/<task>`(`taskReference`로 유효한 두 이름. 그 밖은 404, GET이 아니면 405 `Allow: GET`)은 같은 `index.html`을 주고 JS가 경로로 화면을 고른다. 사이드바 사용량 링크는 `/usage`이고 `/usage`·`/usage-view`는 사용량 화면이다. 정적 자원은 `/static/console.css`·`/static/console.js`(그리고 있으면 `/static/views.js`)이며 그 밖의 `/static/` 경로는 404다. `codex/console-ui`의 `console.css`·`views.js`·`console.js`는 복사해서 고쳐 써도 된다. 복사하면 PR 설명에 출처 커밋(70a290b0)을 적는다.

**공통 틀 (스크린샷 1·7).** 왼쪽 사이드바(접으면 아이콘만): 로고 "Theora / 로컬 콘솔", 탐색(프로젝트·Task 보드·완료·사용량·설정), "프로젝트" 목록(지금은 현재 프로젝트 하나: 이름 첫 글자 아바타, 이름, 통합 브랜치), 맨 아래 **한도 카드**(17.11-3)와 "로컬 사용자". 위쪽 막대: 화면 제목, 필터, 상태 카운터 `Blocked n · Running n · Ready n · Pending n · 완료 n →`, 엔진 상태와 버튼(`엔진 시작`, 실행 중이면 `엔진 정지`. 부모는 살아 있고 자식이 바뀌는 동안은 "재시작 중"), `UI 재시작`(조건부), 테마 전환, **알림 종**(받은편지함 개수 배지). 다크 테마와 좁은 화면(사이드바 자동 접힘)을 지원한다. 데이터가 없으면 빈 상태 문구다. 샘플 데이터는 넣지 않는다.

**받은편지함 (알림 종).** 사람이 볼 것만 모은다: needs_input Task(질문 본문), needs_input이 아닌 blocked Task(사유), Maestro `escalate`·한도 알림(그 Task가 `TaskHandedOver`일 때만, §17.20-1)과 needs_input에 대한 Maestro `answer`("🧭 Maestro 결정", 답의 첫 줄과 Task. Task가 `done`이 아닐 때만. §17.5 Maestro 재량. `telegram` Task가 더한다)(`store.MaestroNotices`. `console-read`가 `MaestroNotice`에 escalate를 낸 maestro run의 `RunID`와 한도 note의 `LimitSeq`를 더한다), `run.state`의 `auth_paused`·`push_failed`. Task 항목을 누르면 해당 Task 상세가 열린다. 착륙 단계와 결과는 Goal 카드에서 보고, 과거 release 결과는 받은편지함에 넣지 않는다. auth_paused는 설정의 Provider 계정 탭으로 가며, push_failed는 문구만 보인다. closed Goal의 Task는 넣지 않는다.

**Task 보드 (스크린샷 1·4).**
- 필터: Goal 선택(closed·done Goal 제외), 검색(id·제목·spec). 프로젝트 선택은 하나뿐이라 넣지 않는다.
- 상태 그룹 순서는 `Blocked → Running → Ready → Pending`(사람이 볼 것이 위)이며 그룹은 접힌다. `done` Task와 **closed Goal의 Task는 보드에 없다** (`완료 n →`가 완료 화면으로 간다).
- 열: Goal(제목·id) / Task id / 제목 / 상태 배지와 보조 문구 / attempt / touches / 갱신(상대 시각, `updated_at`). 보조 문구: blocked는 `!` 표시와 사유 첫 줄(needs_input이면 질문 첫 줄), running은 `<stage> · r<round>`, pending은 `대기: <미완료 선행 Task id들>`, ready는 `다음 선택 예정`.
- 행을 누르면 오른쪽 **상세 패널**: Goal·Task id, 제목, 상태 배지, `attempt n`, 동작 버튼(blocked면 `재시도`, needs_input이면 `답변`, running이면 `지시`(§17.5 tell)), 확대·닫기. `Goal 닫기`는 개요 탭 안에 둔다. 탭 둘:
  - **로그**: run마다 머리줄 `run <id> <goal>/<task>/a<attempt>/<stage>-r<round> [<status>]`, 그 아래 event 한 줄씩 `시각 · [kind 칩] · 요약`. 오른쪽 위 `원본` 토글은 지금의 `/log` 텍스트를 보인다. 요약 규칙은 `/api/log`(17.11-5)가 정한다. 받은 행마다 그 run의 section을 (이미 있어도) 로그 상자 끝으로 옮겨 DOM 순서가 API 순서를 따르게 하고, `open`이면 section에 class `run-open`(머리줄은 accent 왼쪽 막대와 굵은 글씨)을 둔다. 새 event는 `changed` 때 `after`로 받아 끝에 붙이고, 맨 아래를 보고 있으면 따라 내려간다.
  - **개요**: spec(원문, 접힘), 선행·후행 Task, touches, merged_commit, run 표(id·attempt·round·stage·status·failure·시작·종료·uncached 입력·출력), `Goal 닫기`.
- 답변·지시·Goal 닫기 입력창은 SSE 갱신과 무관하게 보존된다 (보드는 바뀐 행만 다시 그린다).

**완료.** done Task 목록(검색, 50개씩 페이지). 열: Goal / Task / 제목 / attempt / merged_commit(12자) / 완료 시각. closed Goal의 done Task도 보이며 Goal 이름 옆에 `closed` 배지를 단다.

**프로젝트 (스크린샷 5).** 왼쪽 표에 프로젝트 한 행(이름, 경로, 진행 `done/전체` %, 실행 수, 대기 수). 오른쪽 상세에 Goal 표(제목·id, 상태 배지 `open|blocked|landing|landed|closed`, 진행 n/m). Goal 카드에 착륙 단계 `sync`·`gate`·`review`·`merge`, PR·issue 링크와 착륙 run의 Task 로그 링크를 보인다 (p2-goal-branch §8). 위쪽 `Goal 추가` 버튼은 선택 `design`(Markdown, 최대 256 KiB)을 포함한 Goal JSON 대화상자이며 `POST /goal/add`로 `theora goal add`와 같은 검증·저장을 한다. `새 프로젝트`와 별도 release 카드는 넣지 않는다.

**사용량 (스크린샷 6).** 탭 넷 `Goal별 / 역할별 / 계정별 / 모델별`. 위쪽 요약은 사용자의 비용 지표 순서대로 **uncached 입력**(= input − cached) · 전체 입력(캐시 포함) · 출력 · run 수다. Goal별·역할별 표의 열도 같은 순서이며 막대는 uncached 입력 기준이다. 역할별은 run의 stage별 집계(`store.StageUsage`)다. 계정별은 provider 그룹(Codex·Claude·xAI)마다 계정 한 행: 창별 막대(라벨 칩 `5h`·`1주`·`1주 · Fable` 등, 사용률 %), 리셋까지 남은 시간. 오른쪽 상세에 플랜, credits 잔액(Codex), 각 창의 리셋 시각, 관측 시각("n분 전"), 마지막 조회 오류. 절대 토큰 한도·청구일·달러는 없다. 연결 안 된 provider는 "연결 안 됨"과 설정 화면 링크. 모델별은 `store.ModelUsage`로 `model_response`의 Provider·Model별 사용량과 해당 event의 `Tried`, `provider_tried` note의 시도를 합한다. `Tried`가 배열이 아니면(JSON null 포함) 항목이 없다. 모델이 없는 이전 응답은 `기록 전`이며 응답 수에는 넣지 않는다. 모델별 표·요약은 uncached 입력 · 전체 입력 · 출력 · 응답 수(모델이 있는 응답 event와 Tried 항목 수)이고 run 수·실패 열은 없다 (§17.15-5). 기간 선택은 넣지 않는다 (전체 누적). Jev가 활성이거나 사용 기록이 있으면(§17.35-3·§17.44) 모든 탭의 표 아래에 `Jev (TypeSafe)` 표(오늘·이번 달(UTC)·전체의 요청·입력·출력·추정 비용, 상한·상태, 잔액 대신 TypeSafe 콘솔 링크)를 두고 Goal별 표에 `Jev (추정)` 열을 더한다 (`/api/usage`의 `judge`와 행의 `jev`). 사이드바 한도 목록의 계정 카드 뒤에 `Jev` 줄(`/api/snapshot`의 `judge`: 이번 달 추정 비용, 상한이 있으면 `/ $<cap>`과 비율, 상태 `정상`·`한도 도달`·`인증 오류 (HTTP 401)`·`꺼짐`·`키 없음`, 콘솔 링크)을 둔다. 인증 오류는 엔진 자식이 `run.state`의 `judge_unauthorized`에 적고 키가 바뀌어 다시 판정하거나(§17.44) 다음 자식이 시작하며 지운다.

**설정 (스크린샷 2·3).** 왼쪽 탭: `Provider 계정 / Role·모델 / 알림`.
- **Provider 계정**: §17.14-4대로 provider 그룹마다 우선순위 계정 행(순번·표시 이름·key·상태 배지·토큰 만료, codex 구독 만료와 경고색), `↑`·`↓`·해당 계정 `연결 해제`, 그룹 아래 `계정 추가`와 `login_error`를 보인다. 그룹들 아래 `Jev (TypeSafe)` 카드에서 판정 모델 API 키를 넣는다 (§17.42).
- **Role·모델**: 역할 카드 다섯(Implementer "Task worktree에서 구현", Reviewer "독립 diff 검토", Maestro "Goal 조정", Briefer "Telegram 브리핑", Babysitter "방향 감독"). 맨 위 전체 폭의 **보일 모델** 카드에서 provider별 후보 체크와 `새 모델 갱신`을 제공한다 (§17.31-2b). 역할 항목은 provider별 optgroup으로 묶은 모델 select 하나이며 provider는 선택값에서 정한다. 목록에 없는 설정 모델도 `(목록에 없음)`으로 고를 수 있다. Babysitter의 빈 값 `끄기`는 키를 지운다. effort 단계 슬라이더(codex `low·medium·high·xhigh`, claude `low·medium·high`, xai `low·high`; 지금 값이 목록에 없으면 단계 추가), **fast mode 토글**(codex만 활성. 켜면 `priority`, 끄면 `default`; 빈 문자열도 끔. 서버의 저장 표현 규칙은 17.11-6 그대로), 고급 `context_tokens`(0 = 자동, 창 미확인 모델은 필수), `↑`·`↓`·`삭제`(마지막 하나는 삭제 없음)를 둔다. `모델 추가`는 빈 항목을 열고 선택 전에는 저장하지 않는다. 표시 줄을 pointer로 끌어 순서를 바꿀 수 있고 ↑↓는 키보드용으로 남긴다 (§17.31-2). 행의 provider 계정이 모두 소진이면 `한도 소진 · <가장 이른 until>까지`, 모두 거부면 `거부됨`, 그 밖은 배지가 없다 (`accounts.state`; 지난 until은 소진으로 보지 않는다). 키 없는 역할은 `<물려준 역할> 설정을 따름`이며 직접 바꾸면 상속을 끊고, 바꾸지 않은 상속 역할은 새 부모 목록을 따라 보이고 저장한다 (§17.15-5). 파일 경로 `.theora/config/theora.json`과 카드 머리의 "변경은 다음 theora run 시작부터 적용" 문구. 저장 버튼 없이 변경마다 300ms debounce·단일 요청 큐로 자동 저장하고 200이면 revision과 `저장됨 HH:MM:SS`만 바꾼다. 409는 대기 변경을 버리고 파일을 다시 읽으며 400은 항목 아래 오류를 보인다 (§17.31-2). 두 열은 독립이다 (§17.26-4).
- **알림**: Telegram 봇 토큰 입력과 `확인`, 연결 대기 중인 chat 표시와 `이 chat 연결`, 연결된 chat 이름, `테스트 메시지`, `연결 해제` (17.11-4).

#### 17.11-3 provider 한도

**표현.** `core/codex`에:

```go
type Quota struct {
	Plan        string        // codex plan_type. 없으면 ""
	Credits     string        // codex credits.balance 원문. 없거나 unlimited면 ""
	CreditState string        // "usable"|"none"|""(모름). §17.39-2
	Windows     []QuotaWindow
}
type QuotaWindow struct {
	Label       string    // "5h", "1주", "1주 · Fable", "요청", "토큰"
	UsedPercent float64   // 0~100
	ResetsAt    time.Time // 모르면 zero
	Severity    string    // claude의 severity("normal"|"warning"|…). 그 밖은 ""
}
func (c *Client) Quota(ctx context.Context) (Quota, error) // Options.QuotaURL이 비면 ErrQuotaUnsupported
```

`Options`에 `QuotaURL`(조회 주소)과 `QuotaFromHeaders func(http.Header, string) (Quota, bool)`(응답 헤더 해석. 두 번째 인자는 요청 모델 id. nil이면 하지 않는다)를 더한다. `Client.Complete`는 2xx와 429 응답마다 hook을 부르고, 이번 호출에서 읽은 값을 창 라벨·필드별로 누적해(같은 라벨·필드는 나중 관측이 이기고 다른 라벨은 남는다, `MergeQuota`와 같은 규칙) 최종 결과(성공 또는 오류와 함께 돌려주는 `Response`)의 `Response.Quota`(`*Quota`)에 담는다. 429의 처리는 §17.39-3이다. hook은 헤더에 실제로 든 창만 돌려주고 없는 창을 만들지 않는다. 헤더가 빠진 응답은 "변화 없음"이다 (재관측의 Codex처럼 서버가 헤더를 넣다 뺄 수 있다).

**응답 헤더 (평소 갱신, 결정 8).** 2026-10-07 오후 재관측의 이름 그대로다.
- Codex (`CodexOptions`): `primary`·`secondary`마다, `x-codex-<p>-used-percent`가 0~100 수이고 `x-codex-<p>-window-minutes`가 0보다 큰 정수일 때만 창 하나. 라벨은 분으로 정한다: 300 → `5h`, 10080 → `1주`, 그 밖은 `<시간>h`. `ResetsAt`은 `x-codex-<p>-reset-at`(unix 초. 비었거나 틀리면 zero). `Plan`은 `x-codex-plan-type`, `Credits`는 `x-codex-credits-unlimited`가 `True`가 아니면 `x-codex-credits-balance` 원문. `CreditState`는 §17.39-2. 창이 하나도 없고 `CreditState`도 없으면 `false`.
- Claude (`claude.Options`): `anthropic-ratelimit-unified-<k>-utilization`(0~1 수)이 있는 `k`마다 창 하나. `5h` → `5h`, `7d` → `1주`, `7d_oi` → `1주 · Fable`(Fable 요청에만 오며 `oauth/usage`의 `weekly_scoped` Fable 창과 같은 값이다. 헤더 이름에 모델 이름이 없으므로 라벨은 이 표가 정한다), 그 밖의 `k`는 그 요청 모델 전용 창 `<k> · <요청 모델 id>`(§17.39-1). `UsedPercent` = utilization × 100, `ResetsAt` = `-reset`(unix 초), `Severity` = `-status`가 `allowed`면 `normal`, `allowed_warning`이면 `warning`, 그 밖은 원문. `CreditState`는 `-overage-status`(§17.39-2).
- xAI (`XAIOptions`): `x-ratelimit-limit-requests`·`x-ratelimit-remaining-requests` 짝과 `-tokens` 짝이 각각 정수이고 limit > 0이면 창 하나씩(`요청`, `토큰`, `UsedPercent = 100 × (1 − remaining/limit)`, `ResetsAt` zero).

**조회 (새로고침 버튼, 결정 8).** `Client.Quota`:
- Codex (`QuotaURL` = `https://chatgpt.com/backend-api/wham/usage`): `primary_window`·`secondary_window` 중 null이 아닌 것마다 창 하나. 라벨은 `limit_window_seconds`로 정한다: 18000 → `5h`, 604800 → `1주`, 그 밖은 `<시간>h`. `ResetsAt`은 `reset_at`. `used_percent`가 0~100 밖이면 그 창은 버린다. `Plan` = `plan_type`, `Credits` = `credits.unlimited`가 거짓이면 `credits.balance`.
- Claude (`QuotaURL` = `https://api.anthropic.com/api/oauth/usage`): `limits[]`마다 창 하나. 라벨은 kind로 정한다: `session` → `5h`, `weekly_all` → `1주`, `weekly_scoped` → `1주 · <scope.model.display_name>`(없으면 `1주 · 모델`), 그 밖은 kind 원문. `percent`·`resets_at`·`severity`를 옮긴다.
- xAI (`QuotaURL` = `https://cli-chat-proxy.grok.com/v1/billing?format=credits`): `config.creditUsagePercent`가 0~100 수면 창 하나. 라벨은 `config.currentPeriod.type`이 `USAGE_PERIOD_TYPE_WEEKLY`면 `1주`, 그 밖은 type 원문. `ResetsAt` = `config.currentPeriod.end`(RFC3339). `Plan`·`Credits`는 "". 요청·토큰 창은 헤더에서만 온다.
- 조회 요청은 `Client`의 기존 인증 경로(만료면 refresh, 401이면 한 번 refresh 뒤 재시도, 오류 본문 scrub)를 쓴다. 응답 본문은 64KiB까지 읽는다. JSON 형식이 다르면 `ErrQuotaFormat`.

**저장.** store 새 표 `quotas(provider TEXT PRIMARY KEY, observed_at TEXT, plan TEXT NOT NULL DEFAULT '', credits TEXT NOT NULL DEFAULT '', windows TEXT NOT NULL DEFAULT '[]', error TEXT NOT NULL DEFAULT '', error_at TEXT)`, §17.39-2가 `credit_state TEXT NOT NULL DEFAULT ''`를 더했다 (기존 DB는 열 때 더한다). §17.14에서는 아래 API의 `provider` 인자와 이 열에 실제 계정 key(`codex`, `codex-2` 등)를 쓴다. 기존 행은 첫 계정의 값이다.
- `SaveQuota(ctx, provider, q, at)` (조회 결과): plan·credits·windows를 통째로 바꾸고 `observed_at`을 쓰고 오류를 비운다. `credit_state`는 비어 있지 않을 때만 바꾼다.
- `MergeQuota(ctx, provider, q, at) (bool, error)` (헤더): q의 창마다 같은 라벨의 창을 바꾸거나 더하고 다른 라벨의 창은 남긴다 (xAI의 `1주`는 조회에서, `요청`·`토큰`은 헤더에서 온다. Claude의 `1주 · Fable`은 Fable이 아닌 요청 동안 마지막 값으로 남는다). plan·credits·`credit_state`는 비어 있지 않을 때만 바꾼다. 오류는 건드리지 않는다. 창(라벨·UsedPercent·ResetsAt·Severity)·plan·credits·`credit_state` 중 하나라도 바뀌었으면 `observed_at`을 쓰고 `true`, 아니면 아무것도 쓰지 않고 `false` (매 응답마다 쓰지 않는다. 헤더로 갱신된 provider의 관측 시각은 "마지막으로 값이 바뀐 때"다).
- `SaveQuotaError(ctx, provider, msg, at)`: 오류와 `error_at`만 바꾸고 마지막 값은 남긴다. `Quotas(ctx)`는 provider 순 목록이다.

**누가 언제 쓰나.** 셋 다 엔진 자식(`theora run --child`)이 쓴다. `theora ui`는 `quotas`를 읽기만 하고 provider에 한도 요청을 보내지 않는다.
- **헤더.** `fileProvider.Complete`가 `Response.Quota`가 nil이 아니면 그 요청을 보낸 계정 key로 `MergeQuota`하고, `true`면 주입된 wake 주소(§17.8-2. production은 자기 자신의 7471)에 접속하고 닫는다. 엔진이 그 wake로 tick을 하나 돌고 끝에 `\n`을 쓰므로(§17.8-3) UI가 SSE `changed`를 보내고 페이지가 다시 읽는다. 저장·접속 실패는 WARN 한 줄이며 요청 결과에는 영향이 없다. 부모의 Maestro 질의(자식 없음)도 같은 코드를 지나며 접속 실패는 무시된다.
- **새로고침.** UI `POST /quota/refresh`(본문 `{}`): 엔진이 `stopped`(17.11-1의 판정)면 409 `{"error":"엔진이 꺼져 있다"}`. 아니면 `.theora/runtime/quota`(빈 파일, 0600)를 만들고 7471에 접속한 뒤 `{}`. 자식은 `stop` 파일을 보는 자리(wake를 받을 때와 tick마다, 17.11-1)에서 이 파일도 보고, 있으면 지운 뒤 조회 작업이 돌고 있지 않을 때만 goroutine 하나로 시작한다 (돌고 있으면 그 작업이 요청을 덮는다). 작업은 auth 파일이 있는 계정마다 차례로 그 계정의 기존 `Client.Quota`(계정당 15초 ctx)를 부른다. 모델 요청용 계정 선택(cooldown·거부 상태)과 무관하며 삭제된 계정은 건너뛴다. 성공은 해당 key로 `SaveQuota`, 실패는 같은 key로 `SaveQuotaError`(scrub한 오류 한 줄, 마지막 성공 값 유지)를 쓴 뒤 끝에 wake 주소에 한 번 접속한다. 자식의 실행 ctx(정지·교체)가 취소되면 함께 멈추며, 엔진의 종료 대기는 이 goroutine도 기다린다. 부모가 자식을 바꾸는 동안 만든 파일은 새 자식이 처음 볼 때 처리된다.
- 주기 조회는 §17.39-4가 정한다 (건너뛰는 창이 있는 계정만 10분마다). 그 밖에 엔진이 어떤 provider를 쓰지 않는 동안 그 값은 마지막 관측 시각과 함께 남는다.

**refresh는 엔진만 한다 (결정 9).** token refresh(만료 60초 전, 401 시 한 번. §8.1)는 `Client`로 요청하는 엔진 자식만 한다 (부모의 Maestro 질의는 자식이 없을 때만 돈다, §17.5). `theora ui`가 auth 파일로 하는 일은 읽기(연결 상태·만료 시각), 아래 모델 후보 조회(refresh 없음), 로그인 저장·`Logout`뿐이다. 그래서 프로세스 간 lock은 없다. 프로세스 안에서는 **계정 key당 `Auth` 객체가 엔진 자식의 수명 동안 하나**이고 refresh·파일 다시 읽기·§17.12의 UA 갱신이 모두 그 `Auth`의 mutex 하나로 직렬화된다: `fileProvider`는 계정마다 `Auth`·`Client`를 처음 한 번만 만든다. 계정 객체 생성·Reload는 계정별 mutex로 직렬화하고, provider mutex는 순서 캐시와 계정 객체 목록에만 쓴다. 모델·한도·UA의 요청 I/O는 provider mutex 밖에서 한다. auth 파일의 mtime이 바뀌면(자기 refresh 저장, UI의 새 로그인) 새 객체를 만들지 않고 `Auth.Reload`가 mutex 안에서 파일 값을 받아들인다 (진행 중인 refresh가 있으면 그것이 끝난 뒤. 그 refresh의 저장은 아래 저장 직전 확인이 버린다). 파일이 없으면 `client`는 지금처럼 not logged in이며 객체는 남는다 (다시 연결되면 `Reload`). `Options`가 auth에서 만든 값(codex의 account id 헤더, claude의 User-Agent)은 요청마다 `Auth`의 현재 값을 읽는다. 모델 요청·새로고침 조회·UA 갱신은 모두 이 `Client`를 쓴다. 남는 경합은 UI의 로그인·연결 해제와 엔진의 refresh가 겹치는 경우 하나이며 저장 직전 확인으로 줄인다: `Auth.Refresh`는 새 token을 저장하기 직전 파일을 다시 읽어, 파일이 없으면(연결 해제) 저장하지 않고 `ErrNotLoggedIn`을 감싼 `ErrProviderRejected`로 끝내고(`ErrProviderRejected`에 원인 필드와 `Unwrap`을 더한다. 해제한 파일을 refresh가 다시 만들지 않게), 파일의 `refresh_token`이 이번 교환에 쓴 값과 다르면(그 사이 새 로그인) 저장하지 않고 파일의 값을 메모리에 받아들인다. 확인과 rename 사이의 짧은 틈은 알려진 한계다 (사람의 연결 동작과 겹칠 때만이며 다시 연결하면 풀린다).

**UI의 모델 후보 조회.** `/api/settings`의 모델 후보(`Client.Catalog`, `Client.ModelIDs`)가 UI가 provider에 보내는 유일한 요청이다. `Options.NoRefresh`를 더한다: 참이면 `Client`는 만료가 임박해도, 401을 받아도 refresh하지 않고 새 sentinel `ErrTokenExpired`로 끝난다. UI는 이 옵션으로 `Client`를 만들고, 실패하면 후보 없이 입력칸만 보인다 (17.11-2). `GET /api/settings/models`가 `ErrTokenExpired`를 받고 엔진이 실행 중이면 "계정 정보 새로고침"과 같은 `quota` 신호를 쓰고 wake한 뒤 그 provider의 인증 파일이 바뀌기를 최대 10초 기다려 한 번 다시 조회한다. refresh는 여전히 엔진만 한다 (2026-10-10, 쓰지 않는 provider의 토큰이 만료돼 Claude·xAI 후보가 비던 문제).

**CLI 자격 가져오기의 경로.** 지금 `codex.AdoptCLI`는 cwd 기준 경로에 쓰므로 `theora login`이 `os.Chdir`한다(`cmd/theora/run.go`). 동시 핸들러가 있는 UI에서는 쓸 수 없으므로 `AdoptCLI`가 대상 auth 파일 경로를 인자로 받게 바꾸고 `Chdir`을 지운다 (`quota-source`). `AdoptCLI` 자체는 §17.12의 `provider-login`이 지운다.

**xAI 모델 후보.** `core/codex`에 `func (c *Client) ModelIDs(ctx) ([]string, error)`를 둔다: `Options.ModelsURL`(xAI만 `https://api.x.ai/v1/models`)의 `data[].id`. 인증 경로는 `Quota`와 같다 (`quota-source`). Codex 후보는 기존 `Client.Catalog`의 키다.

**한도 카드 (사이드바 맨 아래, 스크린샷 1·7).** 접힌 상태는 선택한 provider 한 장이다: `<Provider> · <account_id 앞부분>`, 사용률이 가장 높은 창의 %와 라벨 칩. 누르면 provider별 카드 목록이 펼쳐진다: 카드마다 연결 점, 계정, 대표 창 라벨·%, 막대, 리셋까지 남은 시간, 나머지 창 줄들(`1주 49%` 등), 관측 시각("n분 전")과 마지막 조회 오류. severity가 normal이 아니거나 80% 이상이면 막대를 경고색으로 그린다. 선택은 표시 대상만 바꾸며 `localStorage`에 기억한다 (실패해도 화면은 그려진다). 접힌 사이드바에서는 같은 목록을 popover로 띄운다. 목록 머리에 **`새로고침` 버튼**이 있다: 엔진이 `stopped`면 비활성(툴팁 "엔진이 꺼져 있음"). 누르면 `POST /quota/refresh` 뒤 버튼을 진행 표시로 바꾸고, `/api/quotas`에서 어느 provider의 `observed_at`·`error_at`이 누른 시각 뒤가 되거나 30초가 지나면 되돌린다. 페이지는 SSE `changed`마다 `/api/snapshot`과 함께 `/api/quotas`도 다시 가져온다 (store 읽기뿐이다). 사용량 화면의 계정별 탭도 같은 값이다.

#### 17.11-4 Telegram

**설정 파일.** `.theora/config/telegram.json` (0600): `{"token": "<봇 토큰>", "chat_id": <정수, 0 = 미연결>, "chat_title": "<표시용>"}`. 봇 토큰은 비밀이므로 `theora.json`에 넣지 않는다 (`<provider>-auth.json`과 같은 취급, §13). 이 파일은 UI의 알림 탭(`POST /telegram/*`)만 쓴다. 파일이 없으면 Telegram은 꺼져 있다.

**연결 절차.** (1) 사용자가 @BotFather에서 만든 토큰을 붙여 넣고 `확인` → UI가 `getMe`로 검증하고 파일에 저장한다(`chat_id` 0). (2) 사용자가 봇에게 아무 메시지나 보낸다. polling이 개인 chat(`chat.type == "private"`)의 메시지를 받으면 화면에 "연결 대기: <이름> (@username)"을 보인다 (메모리에만 둔다). (3) `이 chat 연결` → 파일에 `chat_id`·`chat_title`을 쓴다. 그 뒤 그 chat 말고는 어떤 update에도 응답하지 않는다. 연결 직후 알림 대상 중 지금 참인 것은 보낸 것으로 기록만 하고 보내지 않는다 (지난 사건이 한꺼번에 오지 않게). 단 `input:`(needs_input)은 기록하지 않고 바로 보낸다: 답장할 메시지가 있어야 답할 수 있다.

**polling.** `theora ui` 안 goroutine 하나가 `getUpdates`(`timeout=50`, `offset` = 마지막 update_id+1, `allowed_updates=["message"]`)를 돈다. offset은 메모리에만 있다. UI가 재시작하면 Telegram이 확인 안 된 update를 다시 주지만, 답장은 store 전이가 거부하므로 두 번 적용되지 않는다. 네트워크 오류는 5초부터 2배씩 최대 5분 간격으로 다시 시도한다. 401이면 멈추고 알림 탭에 "토큰 거부"를 보인다. HTTP는 `net/http`·`encoding/json`만 쓰고, 토큰이 든 URL은 로그·오류 문구에서 `<token>`으로 가린다.

**알림 대상과 중복 방지.** UI가 "바뀜"을 받을 때와 60초마다 store를 읽어 아래 키를 만든다. `telegram_messages`에 없는 키만 보낸다. closed Goal의 Task는 대상이 아니다. 보내기에 실패하면 기록하지 않고 다음 판정에서 다시 시도한다.

| 대상 | 키 | 메시지 |
| --- | --- | --- |
| needs_input Task (Maestro가 넘긴 뒤, §17.18) | `input:<goal>/<task>:<마지막 run id>` | `❓ T-<n> | <제목>` + 질문 원문(3,500자까지) + "이 메시지에 답장하면 답변으로 기록됩니다". `reply_markup`은 `force_reply` |
| 그 밖의 blocked Task (Maestro가 넘긴 뒤, §17.18) | `blocked:<goal>/<task>:<attempt>:<blocked_reason의 sha256 앞 12자>` | `⛔ T-<n> | <제목>` + 사유 |
| Maestro escalate | `maestro:<goal>/<task>:<maestro run id>` | `🧭 <goal>/<task>` + escalate 사유 |
| Maestro 한도 도달 | `limit:<goal>/<task>:<limit note의 event seq>` | `🧭 <goal>/<task> Maestro 한도 도달` |
| Maestro 결정 (needs_input에 대한 `answer`, §17.5 Maestro 재량) | `decision:<goal>/<task>:<maestro run id>` | `🧭 Maestro 결정 T-<n> | <제목>` + 답 원문(1,500자까지) + "이의가 있으면 UI의 지시(tell)로 알려 주세요" |
| Goal 완료 | `goal:<goal>` (`graph.GoalStatus`가 done이고 closed 아님) | `✅ G-<n> | <제목> 완료 (<n> Tasks)` |
| 착륙 시작 (release 대체) | `land-start:<run id>` (running land run에 `gate` note가 있음) | `🚀 착륙 시작 G-<n> | <Goal title> PR #<pr>` + `goal/<goal> → <project.branch>` + `진행은 콘솔 Goal 카드에 보입니다` |
| 착륙 결과 (release 대체) | `land:<run id>` (닫힌 land run. `interrupted`는 보내지 않는다) | 착륙 완료·같은 Goal fix/sync Task 등록 뒤 다시 착륙·수정 한도·실패의 문장 + PR URL(있을 때). 기존 release 키는 과거 기록용이다 |

**표 `telegram_messages`.** `(key TEXT PRIMARY KEY, chat_id INTEGER NOT NULL, message_id INTEGER NOT NULL, goal_id TEXT, task_id TEXT, sent_at TEXT NOT NULL)`. 연결 직후의 "기록만"은 `message_id` 0이다. 다른 chat을 연결해도 행은 지우지 않는다 (키는 사건 단위라 다시 보내지 않는다. 다시 연결하기 전 옛 chat으로 보낸 질문은 새 chat에 다시 오지 않으며 UI나 `/status`로 답한다).

**받는 것.**
- **답장.** `(chat_id, reply_to_message.message_id)`가 `input:` 키 행의 `(chat_id, message_id)`이면 `store.Answer(ref, text, "human")` 뒤 7471에 접속(wake)하고 "답변을 기록했습니다"로 답한다. 전이가 거부되면 "이미 처리됨: <오류 한 줄>". 다른 메시지에 대한 답장은 §17.13의 브리핑 요청으로 받는다.
- **`/status`.** 한 메시지로 보낸다: 엔진 `running|stopped`(+ auth_paused·push_failed가 있으면 그 줄), Running Task들(`<goal>/<task> <stage> r<round> <경과>`), 받은편지함 개수와 needs_input 목록(Task id + 질문 첫 줄), 한도(provider마다 창 라벨·%·리셋까지 남은 시간·관측 시각. `quotas` 표를 읽기만 한다), LANDING의 착륙 대기·진행 Goal과 단계. 4,000자를 넘으면 목록을 자르고 `… 외 n개`.
- **`/help`.** 위 두 가지와 브리핑 요청 설명. 그 밖의 텍스트는 §17.13의 브리핑 요청으로 받는다.

#### 17.11-5 HTTP 경로

GET은 §16.1의 Host 검사를, POST는 §17.3의 Host·Origin 검사를 그대로 받는다. 외부 요청을 일으킬 수 있는 GET(`/api/settings/models`의 모델 후보)은 `Sec-Fetch-Site` 헤더가 있으면 `same-origin`·`none`이어야 한다 (아니면 403. 다른 사이트의 `<img>`가 조회를 일으키지 못하게). 새 POST의 본문은 `application/json`(64KiB 상한, 모르는 필드 거부)이고, 기존 네 경로(`/task/answer`·`/task/retry`·`/task/tell`·`/goal/close`)는 form 그대로다. 새 경로의 오류 응답은 `{"error": "<한 줄>"}`이며 상태 코드는 §17.3 규칙(인자 400, 전이 거부·상태 충돌 409, 그 밖 500)을 따른다. store를 바꾸는 쓰기는 성공 뒤 7471에 접속한다 (§17.8-2).

| 경로 | 내용 |
| --- | --- |
| `GET /api/snapshot` | `{project:{name,path,branch,release_branch}, engine:{state,pid,revision,ui_revision,next_ready,restarts,last_exit,auth_paused,push_failed}, counts:{blocked,running,ready,pending,done}, goals:[{id,title,status,closed,done,total,pr,issue,pr_url,issue_url,landed_commit,landing:{state,step,steps,text,run,task,started_at,finished_at}}], tasks:[…], inbox:[{kind,goal,task,title,text,at,url}], release:{run,pr,url,state,detail,at} 또는 null}`. `release`는 과거 release 기록용이며 현재 화면은 Goal별 `landing`을 쓴다 (land_step note 순서의 steps와 마지막 step, running의 finished_at은 null). Goal status는 `landing`·`landed`를 포함한다. `release.state`는 §17.9 상태 표시의 결과 칸(`running`·`merged`·`fix_goal`·`head_moved`·`fix_limit`·`nothing_to_release`·`failed`)이고 `detail`은 merged commit 12자·fix Goal id·failure 중 해당 값이다. `tasks`는 done이 아니고 closed Goal이 아닌 Task: `{goal,id,title,status,attempt,blocked_reason,touches,deps:[미완료 선행 id],stage,round,updated_at}` (`stage`·`round`는 running일 때 열린 run의 값). |
| `GET /api/done?q=&page=` | 완료 화면 행과 전체 개수. |
| `GET /api/task/<goal>/<task>` | Task 전체 필드, spec, 선행·후행, runs(개요 탭 열). |
| `GET /api/log/<goal>/<task>?attempt=&run=&after=` | `[{run,header,open,events:[{seq,at,kind,label,text}]}]`. `open`은 run status가 `running`이면 true다. 행은 닫힌 run을 id 순으로 두고 그 뒤 열린 run을 id 순으로 둔다 (§17.19-3). `after`·`attempt`·`run`, header, event 요약은 그대로다. `after`(event seq)가 있으면 그 뒤 event만. 요약 규칙: `model_request` → label `요청`, text `items <n>개`. `model_response` → `응답`, `<provider>/<model>@<account key> in <input> / cached <cached> / out <output>` + 첫 message text 200자. provider·model·account 중 빠진 값이 있는 이전 event에는 접두어를 붙이지 않는다. `theora log`도 비원본 응답 줄의 payload 앞에 같은 접두어를 붙이며 원본은 그대로다. `tool_call` → 도구 이름, 인자 원문 160자. `tool_result` → `결과`, 첫 줄 160자 + 전체 길이. `note` → payload 최상위 키 이름(예 `needs_input`, `operator_answer`, `operator_action`)이 label이고, text는 그 값에서 사람이 읽을 부분(질문·답·사유. 없으면 JSON 160자). 자르기는 rune 경계이며 끝에 `…`. |
| `GET /api/usage?by=goal\|stage\|model` | goal·stage 행 `{id,runs,failed,uncached,input,cached,output}`과 합계. model은 `{id: "<provider>/<model>" 또는 "기록 전",responses,uncached,input,cached,output}`과 합계이며 event·Tried 사용량과 응답 수를 합한다. Tried가 배열이 아니면 항목이 없다 (§17.15-5). |
| `GET /api/quotas` | `quotas` 표·auth 파일·`accounts.state`만 읽어 `[{provider,key,name,rank,state,until,connected,account,plan,credits,windows,observed_at,error,error_at}]`. provider는 원래 provider 이름이며 key는 계정 key다. 연결된 계정은 우선순위 순서다 (§17.14-4). token은 내보내지 않으며 provider에 요청하지 않는다 (17.11-3). |
| `GET /api/settings` | `{roles, roles_inherited, revision, accounts:[{provider,key,rank,name,account_id,connected,expires_at,subscription_until,state,until,reason,error}], login_error:{provider,message,at} 또는 null, models:{codex:[{id,context_tokens,listed}],claude:[…],xai:[…]}, models_shown:[…], telegram:{configured,chat_title,pending,error}}`. roles의 각 역할은 상속을 적용한 배열이며 roles_inherited는 파일에 키가 없는 역할만 `{역할: 물려준 역할}`로 알린다 (같은 목록을 명시한 역할은 제외). accounts는 우선순위 순서이며 상태·구독은 §17.14-4다. login_error는 UI 프로세스의 마지막 로그인 실패다. models는 네트워크 없이 보관 목록·설정값을 합치며 창은 표·보관 카탈로그로 채운다. 조회 전 listed는 모두 false이고 status는 없다. models_shown은 설정 배열 그대로다 (§17.31). 토큰은 어떤 형태로도 내보내지 않는다. |
| `GET /api/settings/models` | `{codex:[{id,context_tokens,listed}],claude:[…],xai:[…],status:{codex:{ok,error?},claude:{ok,error?},xai:{ok,error?}}`. 세 provider를 차례로 조회(각 10초·NoRefresh)하고 설정 모델을 합친다. 실패는 설정값만·listed false와 scrub한 한 줄 사유. 성공한 빈 목록도 ok true. 마지막 Codex 카탈로그와 목록은 프로세스 메모리에 보관한다 (§17.31). |
| `GET /events` | 17.11-1의 SSE. |
| `GET /`, 화면 경로, `/static/*` | 17.11-2의 경로 목록. 그 밖은 404. |
| `POST /settings/roles` | `{revision, roles}` (네 역할 각각 비어 있지 않은 배열) → 17.11-6·17.15-1의 `config.SaveRoles` (길이 1 object, 2 이상 배열; 키 없는 상속 역할은 부모 목록과 같으면 키 생략). 잘못된 배열이나 항목의 컨텍스트 창 해석 실패는 400과 파일 불변. 창은 설정값 → 보관 Codex 카탈로그(없으면 각 10초 상한으로 한 번 조회, 실패는 nil) → 표 순이며 오류는 `roles.<role>[<n>]: <model>의 context_tokens가 필요하다` (§17.31). 성공 `{revision}`, revision 불일치 409. |
| `POST /settings/models` | `{revision, shown:["<provider>:<id>",…]}` → `config.SaveShownModels`, 성공 `{revision}`, revision 불일치 409, 잘못된 항목 400과 파일 불변. Host·Origin·Sec-Fetch-Site 검사는 `/settings/roles`와 같다 (§17.31). |
| `POST /provider/connect` | `{provider}`. codex·claude: `codex.Login`을 goroutine으로 시작하고(codex는 127.0.0.1:1455, claude는 127.0.0.1:0 callback, 5분 제한) authorize URL을 `{url}`로 돌려준다. xai: `codex.LoginDevice`를 goroutine으로 시작해 `{url, code}`를 돌려준다 (§17.12). 페이지는 URL을 새 탭으로 열고 xai 코드를 보인다. 로그인이 끝나면 "바뀜"을 알린다. 이미 연결돼 있어도 새 계정을 추가한다 (§17.14-1). 진행 중인 로그인이 있으면 409. 비동기 실패(중복 계정 포함)는 login_error에 남기고 changed로 알린다. |
| `POST /quota/refresh` | `{}` → 엔진이 `stopped`면 409, 아니면 `.theora/runtime/quota`를 만들고 wake (17.11-3 '새로고침'). |
| `POST /provider/disconnect` | `{provider,account}`. account 필수, provider/key 검증 후 CLI와 같은 계정 삭제 경로(§17.14-1). 잘못된 계정은 400. |
| `POST /provider/order` | `{provider,accounts:[key…]}`. 현존하는 해당 provider key 집합의 정확한 순열만 받는다. 잘못된 입력은 400과 파일 불변, 성공은 0600 `accounts.json` 쓰기와 wake (§17.14-4). |
| `POST /goal/add` | Goal JSON 원문 → `theora goal add`와 같은 검증과 `store.AddGoal`. |
| `POST /engine/start`, `/engine/stop`, `/ui/restart`, `/ui/stop` | 17.11-1. |
| `POST /telegram/token` | `{token}` → `getMe` 검증 뒤 저장(`chat_id` 0). |
| `POST /telegram/bind` | `{chat_id}` → 연결 대기 chat과 같을 때만 저장. |
| `POST /telegram/test` | 연결된 chat에 "Theora 테스트" 전송. |
| `POST /telegram/unbind` | 파일 삭제. |

#### 17.11-6 설정 저장 (`roles`·`models`)

`core/config`에 `func SaveRoles(path string, roles Roles, revision string) (string, error)`와 sentinel `ErrConfigChanged`를 둔다. revision은 파일 원본 바이트의 sha256 hex다. 절차: (1) 파일을 읽어 revision을 비교한다 (다르면 `ErrConfigChanged`). (2) 최상위 object를 `map[string]json.RawMessage`로 읽어 `roles`만 `{implementer, reviewer, maestro, briefer, babysitter}`로 바꾼다. `babysitter`는 opt-in이므로 빈 값이면 키를 지우고, 비어 있지 않으면 Maestro와 같아도 항상 쓴다 (§17.28). 길이 1은 object, 2 이상은 배열이다 (§17.15-1). 배열 항목은 받은 값을 그대로 쓰고 빈 `service_tier`·0 `context_tokens`는 생략한다. object는 `provider`·`model`·`effort`, 빈 값·`"default"` 이외의 `service_tier`, 0이 아닌 `context_tokens`를 쓴다. 원래 파일에 `roles.maestro` 키가 없고 새 maestro 목록이 새 implementer 목록과 같으면 maestro 키를 쓰지 않는다 (§17.5의 implementer 상속을 유지한다). 이 저장 비교에서 `service_tier`의 빈 값·`"default"`는 같은 fast 끔이다. 예외: Maestro의 선택값이 Implementer와 다를 때 상속을 끊어야 하므로, Maestro의 fast 끔은 Implementer의 `service_tier`가 빈 값·`"default"` 이외일 때만 `"service_tier": "default"`로 명시해서 쓴다 (빈 문자열을 새로 쓰지 않는다). Maestro의 0 `context_tokens`는 Implementer 값이 0이 아닌 경우에만 `"context_tokens": 0`으로 명시한다. object의 선택값 명시는 부모의 첫 항목과 비교한다. `Load`는 키 없는 역할에 목록 전체, object에 첫 항목의 빠진 키만 상속하고 배열에는 상속하지 않는다. object의 명시한 `"default"`·빈 값·0은 상속 해제다. provider 요청에는 빈 값·`"default"`인 `service_tier`를 보내지 않는다. 이후 §17.13의 briefer에도 같은 규칙을 적용한다. 다른 키의 원문은 그대로다 (기본값을 파일에 박지 않는다. 키 순서는 Go의 map 정렬을 따른다). (3) 같은 디렉터리의 임시 파일(0600)에 쓰고 `Load`로 검증한다. 실패하면 임시 파일을 지우고 `Load`의 오류를 돌려준다 (UI는 400). (4) rename으로 바꾸고 새 revision을 돌려준다. 같은 프로세스 안의 동시 저장은 mutex로 직렬화한다. 엔진은 설정을 시작 때만 읽으므로 실행 중인 엔진에는 다음 시작이나 재빌드 교체 때 적용된다. 화면 문구는 "변경은 다음 theora run 시작부터 적용"이다 (§17.31-2).

`SaveShownModels(path string, shown []string, revision string) (string, error)`도 같은 mutex·revision 비교(`ErrConfigChanged`)·최상위 RawMessage 치환·임시 파일 검증·rename을 쓰며 `models` 키만 바꾼다 (§17.31). 다른 키 원문과 배열 순서는 그대로다. UI는 저장 버튼 없이 roles와 models 변경을 같은 300ms debounce·직렬화 큐로 보낸다. 응답 revision을 먼저 반영하고 다음 요청을 보내며 200에서는 화면을 재적재하지 않는다. 409는 타이머·대기 변경을 비우고 `/api/settings`로 파일 정본을 다시 그리며, 400은 항목 아래 문구를 보인다 (§17.31-2).

#### 17.11-7 예산과 바뀌는 문장

- §3.1의 `cmd/theora` 상한을 2,000에서 **3,000**으로 올린다 (지금 1,821. 콘솔 API·엔진 제어·Telegram·설정·한도 조회). SQLite 테이블 수 상한을 5에서 **7**로 올린다 (`quotas`, `telegram_messages`). `core/policy`의 표 수는 `quota-source`가, `cmd/theora` 상한은 `console-read`가 같은 PR에서 고친다. JS·CSS·HTML은 logical line에 세지 않는다 (§16.1). 뒤 Task에서 3,000을 넘으면 그 Task가 상한을 올리고 `core/policy`와 §3.1을 같은 PR에서 고친다 (사용자 결정: 상한을 올리지 쪼개지 않는다). 그래서 `console-write`·`telegram`의 변경 허용 경로에도 `core/policy/**`(cmd 상한만)와 §3.1이 있다.
- 이 설계 PR이 고친다: §1.3의 여러 프로젝트·여러 계정 문장(이 절의 결정 6), §10 CLI 표의 `theora ui` 설명, §13(UI가 쓰는 것과 비밀 파일 `telegram.json`), §16.1의 `/` 설명과 "꾸밈 없음", §17.3의 페이지 단락(이 절이 대체), §17.8-3의 "대시보드 Task와 함께"(`console-read`가 구현)와 §17.8의 "차후: Telegram", §3.2의 "설정은 한 파일"·goroutine 문장(예외), §17.5의 `run.state` 설명(`parent.pid`, stop 파일 확인), §13의 `claude --version`(UI 연결도 부른다).
- 바뀌지 않는 것: 엔진의 실행 규칙, §16.1의 텍스트 경로, CLI 명령(`theora ui stop` 추가 외), 127.0.0.1 바인드.

#### 17.11-8 Task (Goal `p2-console`, 순서대로)

1. **`quota-source`** — `core/codex`의 `Quota`·`QuotaWindow`·`Client.Quota`·`Response.Quota`, `Options`의 `QuotaURL`·`QuotaFromHeaders`·`NoRefresh`, `CodexOptions`·`claude.Options`·`XAIOptions`의 조회 주소와 헤더 해석(17.11-3의 세 표), `ErrQuotaUnsupported`·`ErrQuotaFormat`·`ErrTokenExpired`, `Auth.Refresh`의 저장 직전 확인(17.11-3 'refresh는 엔진만 한다'. lock 없음), `Client.ModelIDs`, `AdoptCLI`의 경로 인자. `core/store`의 `quotas`·`telegram_messages` 표 생성과 `SaveQuota`·`MergeQuota`·`SaveQuotaError`·`Quotas`. `fileProvider.Complete`의 `MergeQuota`와 바뀌었을 때의 wake 접속(주입 주소). 완료 조건: `TestCodexQuotaDecodesWhamUsage`(primary 주간 88%, secondary null, credits), `TestClaudeQuotaDecodesLimits`(session·weekly_all·weekly_scoped(Fable)·severity), `TestXAIQuotaDecodesBilling`(weekly 창, end가 ResetsAt, 형식이 다르면 `ErrQuotaFormat`), `TestCodexQuotaFromHeaders`(primary 1주, window 0인 secondary 없음, plan·credits, 헤더 없음 → false), `TestClaudeQuotaFromHeaders`(5h·1주, `7d_oi` → `1주 · Fable`, status → severity), `TestXAIQuotaFromHeaders`(요청·토큰 창, 짝이 빠지면 그 창 없음), `TestQuotaRefreshesOnce`(401 → refresh → 재시도 한 번), `TestNoRefreshClientReturnsTokenExpired`(만료 임박·401 모두 token 요청 없음), `TestRefreshSkipsSaveAfterLogout`(교환 뒤 파일이 없으면 저장하지 않고 `ErrNotLoggedIn`), `TestRefreshAdoptsNewerLogin`(교환 뒤 파일의 refresh_token이 다르면 저장하지 않고 파일 값 사용), `TestStoreMergeQuotaKeepsOtherWindows`(라벨별 교체, 같은 값이면 false이고 observed_at 그대로), `TestStoreQuotaKeepsLastGoodOnError`, `TestFileProviderMergesQuotaAndWakes`(가짜 provider 응답 헤더 → `quotas` 갱신과 주입 wake 주소 접속 한 번, 같은 값 두 번째 응답은 접속 없음), `TestFileProviderKeepsOneAuth`(자기 refresh 저장 뒤와 새 로그인 파일 뒤 모두 `client`가 같은 `Auth`를 돌려주고 새 로그인 값이 반영된다. 새 로그인 전에 시작한 요청의 늦은 401과 새 요청의 401이 겹쳐도 token 요청은 한 번이며 새 refresh_token으로 한다. 동시 요청 둘이 만료를 만나도 token 요청은 한 번), `TestAdoptCLIWritesGivenPath`(cwd를 바꾸지 않음), `TestXAIModelIDs`. fixture JSON·헤더는 이 절의 관측 이름 그대로이며 실제 계정 값(account_id·email·user_id)은 넣지 않는다. 변경 허용 경로: `core/codex/**`, `core/claude/**`, `core/store/**`, `core/policy/**`(표 수), `cmd/theora/run.go`·`run_test.go`(fileProvider, login의 Chdir 제거), `docs/core/DESIGN.md`(§3.1·§3.4·§5 표 목록만).
2. **`console-read`** — `cmd/theora/console/` 정적 자원과 17.11-2의 모든 화면(쓰기 버튼은 자리만 두고 동작은 3), 17.11-1의 SSE와 7471 유지 접속, 17.11-5의 GET 경로, `ui.html` 삭제와 `/` 교체. 완료 조건: `TestConsoleSnapshotHidesClosedAndDone`, `TestConsoleSnapshotInboxKinds`(needs_input·blocked·maestro·release·auth_paused), `TestConsoleTaskDepsAndStage`(pending의 미완료 선행, running의 stage·round), `TestConsoleLogSummaries`(kind별 요약, rune 경계 자르기, `after`), `TestConsoleUsageUncachedFirst`, `TestConsoleQuotasReadStoreOnly`(`/api/quotas`가 `quotas` 행과 auth 파일 존재만으로 응답하고 provider 요청이 없다), `TestConsoleEventsStreamOnWake`(임시 wake 포트의 `\n` → `event: changed`, 접속 끊김 → `event: engine`, 접속이 없는 동안 가짜 시계 60초마다 `event: changed`), `TestConsoleRoutesAndHeaders`(경로 allowlist, 405, 404, CSP, Host 403, 외부 조회 GET의 `Sec-Fetch-Site: cross-site` 403). 기존 테스트: `TestUIServesStatusLogAndRunState`·`TestUIRejectsForeignHost`의 `/` 단언은 콘솔 `index.html`(제목, `/static/console.css`·`/static/console.js` 참조)로 바꾸고 텍스트 경로 단언은 유지한다. `ui.html`을 직접 보는 `TestUIPageSeparatesReleaseFromTaskRows`는 지우며 그 역할은 `TestConsoleSnapshotInboxKinds`의 release 경우가 맡는다. 변경 허용 경로: `cmd/theora/**`, `core/store/**`(읽기 쿼리만. `MaestroNotice`의 `RunID`·`LimitSeq` 포함), `core/policy/**`(cmd 상한만), `docs/core/DESIGN.md`(§3.1·§16.1만).
3. **`console-write`** — 17.11-5의 POST 경로(Telegram 제외), 17.11-6의 `config.SaveRoles`, 17.11-1의 엔진 시작·정지·UI 재시작(자식의 `stop` 파일 확인, 부모의 시작 전 삭제), 17.11-3의 한도 새로고침(`POST /quota/refresh`, 자식의 `quota` 파일 확인과 조회 goroutine), 화면의 쓰기 동작(답변·재시도·지시·Goal 닫기·Goal 추가·Role·모델 저장·fast mode·provider 연결·해제·한도 새로고침). 완료 조건: `TestSaveRolesKeepsOtherKeys`(기본값을 쓰지 않고 다른 키 원문 유지. maestro 키가 없던 파일에 implementer와 같은 maestro → 키 없음, 다른 값 → 키 씀), `TestSaveRolesRevisionConflict`, `TestSaveRolesInvalidLeavesFile`(claude에 service_tier → 오류, 파일 그대로), `TestConsoleEngineStartStop`(가짜 실행기: 실행 중이면 start 409, stop은 파일 생성 + wake. 부모 pid만 살아 있으면 start 409·stop 허용·상태 "재시작 중"), `TestRunParentStopsBeforeNextChild`(stop 파일이 있으면 다음 자식을 띄우지 않고 exit 0), `TestRunParentClearsPIDOnExit`(정지·오류·ctx 취소 모두 `parent.pid` 0), `TestRunParentRefusesSecondParent`(살아 있는 다른 `parent.pid` → exit 1, pid·stop 파일 그대로. 거부된 부모가 끝나도 첫 부모의 pid는 그대로), `TestRunChildStopsOnStopFile`(stop 파일 + wake → 자식 exit 0, 부모 종료), `TestRunParentClearsStaleStopFile`(부모 시작 전 파일만 지우고 시작 뒤 파일은 정지로 따른다), `TestUIStopCommand`(정상 종료 요청, 연결은 받고 응답 없는 UI는 kill, 2xx가 아닌 응답이면 kill 없이 exit 1, ui.pid 없음·죽은 pid는 exit 1, listener 없이 `ui.pid`가 살아 있는 관계없는 하위 프로세스를 가리킴 → 죽이지 않고 exit 1), `TestConsoleQuotaRefreshNeedsEngine`(stopped → 409이고 파일 없음, running → `quota` 파일 생성과 wake 접속), `TestRunChildQuotaRefresh`(`quota` 파일 + wake → 가짜 조회기가 auth 파일 있는 provider마다 한 번, 성공은 `SaveQuota`·실패는 `SaveQuotaError`, 파일 삭제, 끝에 wake 접속 한 번. 조회 중 두 번째 요청은 작업을 하나 더 시작하지 않는다. ctx 취소에 멈춘다), `TestConsoleProviderConnectConflict`, `TestConsoleGoalAddMatchesCLI`, `TestConsoleWritesRejectForeignOrigin`. 변경 허용 경로: `cmd/theora/**`(부모의 `pid`·stop 확인 포함), `core/config/**`, `core/policy/**`(cmd 상한만), `docs/core/DESIGN.md`(§3.1·§10·§11·§13·§16.1·§17.5만).
4. **`telegram`** — 17.11-4 전부와 알림 탭의 동작, 그리고 17.11-1의 '부모가 띄우는 UI'(결정 12). Telegram API는 `cmd/theora` 안에서 주입한 base URL(production `https://api.telegram.org`)로 부르고 테스트는 `httptest.Server`를 쓴다. 완료 조건: `TestTelegramBindOnlyPendingPrivateChat`, `TestTelegramIgnoresOtherChats`, `TestTelegramSeedsWithoutSending`(연결 직후 기존 대상은 기록만), `TestTelegramNotifiesOnce`(같은 키 두 번 판정 → 한 번 전송, 실패는 기록 없음), `TestTelegramReplyAnswersTask`(답장 → `Answer(by=human)` + wake, 두 번째 답장 → "이미 처리됨"), `TestTelegramStatusMessage`(4,000자 자르기 포함), `TestTelegramTokenNeverLogged`(오류·로그에 토큰 없음), `TestTelegramBackoff`, `TestTelegramNotifiesMaestroDecision`(needs_input에서 Maestro run이 `answer`로 끝남 → `decision:` 키로 한 번 전송, 받은편지함에 "Maestro 결정" 항목, escalate·retry로 끝난 run은 대상 아님. `store.MaestroNotices`가 answer도 돌려준다), `TestRunParentStartsUIWhenAbsent`(주입 실행기·주소: UI 없음 → 첫 자식과 같은 실행 파일로 `ui --project` 한 번, `ui.pid` 살아 있고 `/run` 응답 → 띄우지 않음, 실행 실패 → WARN 뒤 자식은 뜸, 자식 교체·부모 종료 때 UI에 아무것도 하지 않음). 변경 허용 경로: `cmd/theora/**`, `core/store/**`(`telegram_messages` 메서드, `MaestroNotices`·`MaestroNotice`가 needs_input에 대한 answer를 돌려주는 변경과 그 테스트), `core/policy/**`(cmd 상한만), `docs/core/DESIGN.md`(§3.1·§13만).

`console-read`·`console-write`의 브라우저 동작은 Go 테스트가 보지 못한다. Goal이 끝나면 운영 세션이 실제 DB로 `theora ui`를 띄워 화면별로 확인하고 evidence를 `.theora/`에 남긴다. 고칠 것이 있으면 `p2-console-fix-<n>` Goal로 낸다.

### 17.12 Claude·xAI 직접 로그인과 CLI 버전

**관측 (2026-10-07 오후, 운영 세션).**
- 지금 Claude·xAI 로그인은 CLI 자격 복사뿐이다 (§16.3). `claude`·`grok` CLI가 없는 PC에서는 `theora login --provider claude|xai`가 `claude_credentials_missing`·`xai_credentials_missing`으로 끝난다. 복사한 token은 CLI와 같은 계열이라 한쪽의 refresh가 다른 쪽의 refresh token을 회전시킬 수 있다.
- Claude CLI 2.1.292(`~/.local/bin/claude.exe`)의 OAuth 설정 문자열: `CLAUDE_AI_AUTHORIZE_URL: "https://claude.com/cai/oauth/authorize"`, `TOKEN_URL: "https://platform.claude.com/v1/oauth/token"`, `CLIENT_ID: "9d1c250a-e61b-44d9-88ed-5944d1962f5e"`, `CLAUDEAI_SUCCESS_URL: "https://platform.claude.com/oauth/code/success?app=claude-code"`. authorize URL은 `code=true`, `client_id`, `response_type=code`, `redirect_uri=http://localhost:<port>/callback`, `scope`, `code_challenge`(S256), `state` 순서로 만든다. claude.ai 로그인의 scope는 `org:create_api_key user:profile user:inference user:sessions:claude_code user:mcp_servers user:file_upload`다. token 교환은 JSON `{grant_type:"authorization_code", code, redirect_uri, client_id, code_verifier, state}`, `Content-Type: application/json`이다.
- grok CLI(`~/.grok/bin/grok.exe`)는 device flow를 먼저 쓰고(`/oauth2/device/code`, 404면 loopback PKCE로 내려간다) `https://auth.x.ai/.well-known/openid-configuration`이 endpoint를 준다: `device_authorization_endpoint: https://auth.x.ai/oauth2/device/code`, `token_endpoint: https://auth.x.ai/oauth2/token`, grant `urn:ietf:params:oauth:grant-type:device_code`. client id는 `~/.grok/auth.json`의 `oidc_client_id`(`b1a00492-073a-47ea-816f-4c329264a828`)이고, 지금 grok token의 scope는 `openid profile email offline_access grok-cli:access api:access conversations:read conversations:write workspaces:read workspaces:write`다.
- 실제 로그인 (scratchpad probe, token은 출력·저장하지 않고 버림): Claude는 위 값 그대로 브라우저 승인 → callback → 교환 200, `expires_in` 28800, 받은 scope `user:file_upload user:inference user:mcp_servers user:profile user:sessions:claude_code`(`org:create_api_key`는 빠진다), 응답에 `account`·`organization` object. xAI는 form `client_id`, `scope=openid profile email offline_access grok-cli:access api:access`로 device code 200(`user_code`, `verification_uri_complete: https://accounts.x.ai/oauth2/device?user_code=…`, `expires_in` 1800, `interval` 5) → 브라우저 승인 → token 200, `expires_in` 21600, `id_token` 포함, 받은 scope는 요청과 같다. client id·token URL은 §16.3 refresh 표와 같다.
- CLI 버전: §17.11의 재관측 그대로다. Claude만 User-Agent의 버전을 검사하며(새 모델은 최소 버전), GitHub `anthropics/claude-code`의 `releases/latest` `tag_name`이 최신 버전이다.

**변경.**
1. **로그인.** `theora login --provider claude`와 UI `POST /provider/connect`(claude)는 위 Claude 값으로 PKCE를 한다. `codex.Login`을 provider별 설정(authorize URL, 추가 파라미터, scope, redirect, 교환 형식, 성공 redirect)을 받게 일반화하며 codex 값은 §8.1 그대로다. Claude는 `127.0.0.1:0`에 listen하고 redirect URI는 `http://localhost:<그 포트>/callback`이다 (Claude CLI와 같다. codex의 고정 1455와 달리 포트 충돌이 없다). callback 성공이면 브라우저를 성공 URL로 302한다. `account_id`는 교환 응답 `account.uuid`(없으면 빈 값. claude는 필수가 아니다).
2. **device flow.** `codex.LoginDevice(ctx, opts) (*Auth, error)`를 둔다: device code 요청 → `verification_uri_complete`와 `user_code`를 `opts.Show`로 넘김 → `interval`(5초 미만이면 5초)마다 token 요청. `authorization_pending`은 계속, `slow_down`은 간격 +5초, `access_denied`·`expired_token`은 구분된 오류, `expires_in`(없으면 10분)이 지나면 시간 초과. `theora login --provider xai`는 URL과 코드를 stdout에 쓰고, UI `POST /provider/connect`(xai)는 goroutine으로 시작해 `{url, code}`를 돌려주며 페이지가 URL을 새 탭으로 열고 코드를 보인다. 끝나면 "바뀜". `account_id`는 `id_token` payload의 `sub`(서명 검증 없이 추출만).
3. **자격 복사 삭제.** `codex.AdoptCLI`·`ErrClaudeCredentialsMissing`·`ErrClaudeVersionUnknown`·`ErrXAICredentialsMissing`과 `claude --version` 실행을 지운다. 이미 있는 auth 파일은 형식이 같으므로 그대로 쓴다 (다시 로그인할 필요 없다).
4. **CLI 버전.** `core/codex`에 표 하나: provider → (GitHub 저장소, tag 접두어, 바닥 버전, UA 형식). 지금 행은 claude 하나(`anthropics/claude-code`, `v`, `2.1.292`, `claude-cli/<v> (external, cli)`)다. codex(`openai/codex`, `rust-v`)·xai(공개 release 없음)는 버전을 검사하지 않으므로 행이 없다. provider가 버전으로 거부하기 시작하면 행을 더한다. `LatestCLIVersion(ctx, provider)`는 `GET https://api.github.com/repos/<repo>/releases/latest`(헤더 `Accept: application/vnd.github+json`, 인증 없음, 10초, 본문 64KiB)의 `tag_name`에서 접두어를 떼고 `^\d+\.\d+\.\d+$`이어야 한다 (아니면 오류).
   - 로그인 때 UA 버전 = max(바닥, `LatestCLIVersion`). 조회 실패면 바닥 버전이며 로그인은 성공한다.
   - 엔진 자식의 `fileProvider`는 행이 있는 provider의 `Client`를 처음 만들 때와 그 뒤 24시간마다(마지막 확인 시각은 메모리) 그 요청 경로에서 `LatestCLIVersion`을 부른다. 결과가 auth의 UA 버전보다 높을 때만 `Auth.SetUserAgent`가 auth 파일의 `user_agent`를 바꿔 저장한다 (refresh와 같은 `Auth` mutex·저장 직전 확인. 버전은 내리지 않는다). 실패는 INFO 한 줄이고 지금 UA를 쓴다. `claude.Options`의 `User-Agent` 헤더는 요청마다 auth의 현재 값을 읽는다 (지금은 Options를 만들 때 한 번 읽는다).
5. **바뀌는 문장.** §2.1의 `core/codex` 설명, §10의 `theora login` 줄, §13(외부 CLI 실행은 `gh`뿐, 네트워크에 `api.github.com`의 release 조회와 `accounts.x.ai`(브라우저만)·`cli-chat-proxy.grok.com`(§17.11-3 xAI 조회)), §16.3(원칙·가져오기 두 항목을 이 절의 로그인으로 대체, refresh 표는 그대로), §16.5의 4(CLI 자격 → 직접 로그인), §17.11-5의 `/provider/connect` 행. 이 설계 PR은 §1.2 표의 로그인 칸, §13 네트워크 목록, §16.3·§10에 이 절을 가리키는 문장만 고치고, 나머지 문장은 `provider-login`이 코드와 함께 고친다.

**Task (Goal `p2-login`, `p2-console`이 끝난 뒤 등록한다).** `provider-login` 하나. `p2-console`의 `console-write`가 만든 `/provider/connect`의 claude·xai 경로를 이 절의 로그인으로 바꾸므로 그 뒤에 한다.
- 범위: 변경 1~4, `theora login`의 출력(Claude는 URL, xAI는 URL과 코드), UI `/provider/connect`의 claude·xai, 5의 문장.
- 완료 조건: `TestClaudeLoginPKCEFlow`(가짜 authorize·token 서버: URL 파라미터의 `code=true`·scope·localhost redirect, JSON 교환 본문의 `state`·`code_verifier`, 저장된 파일의 `user_agent`), `TestClaudeLoginStateMismatch`, `TestXAIDeviceLoginFlow`(pending 두 번 뒤 성공, `slow_down`이 간격을 늘림, `id_token`의 `sub`가 account_id), `TestXAIDeviceLoginDeniedAndExpired`, `TestLatestCLIVersion`(접두어 제거, 형식이 틀린 tag 거부, 64KiB 상한), `TestLoginUsesFloorWhenGitHubFails`, `TestFileProviderUpdatesUserAgentDaily`(가짜 시계: 첫 Client 생성 때 확인, 24시간 안에는 다시 확인하지 않음, 낮은 버전은 무시, 파일의 `user_agent` 갱신), `TestClaudeOptionsReadsCurrentUserAgent`, `TestConsoleProviderConnectXAIReturnsCode`. `AdoptCLI` 테스트는 지운다. 테스트는 실제 provider·GitHub 네트워크를 쓰지 않는다 (주입한 URL과 `httptest.Server`).
- 변경 허용 경로: `core/codex/**`, `core/claude/**`, `cmd/theora/**`, `docs/core/DESIGN.md`(§2.1·§10·§13·§16.3·§16.5·§17.11-5·§17.12만).
- 운영 확인(Goal 뒤 운영 세션): CLI 자격 없이 `theora login --provider claude`·`--provider xai`가 성공하고 `THEORA_LIVE=1`로 `TestLiveSmokeClaude`·`TestLiveSmokeXAI`가 통과한다. 브라우저 승인은 사용자가 한다.

### 17.13 Telegram 담당자 (브리핑)

**사용자 결정 (2026-10-07 저녁).** Telegram과 Theora 사이에 담당자 하나를 두어 "지금 어떤 상황인지"를 자연어로 브리핑하게 한다. (1) 담당자는 **새 역할 `briefer`**다 (Maestro와 모델·effort를 따로 정한다). (2) 권한은 **읽기와 지시 전달까지**다: 상태·log·사용량·한도를 읽고, 대화로 받은 지시를 해당 Task의 `tell`(§17.5)로 남길 수 있다. answer·retry·Goal close 같은 전이는 하지 않는다 (지금처럼 ❓ 질문에 답장하거나 UI에서 한다). (3) 브리핑은 **물어볼 때만** 한다: 정해진 시각 요약이나 알림 대체는 없다.

**왜 엔진 안의 run인가.** 담당자는 provider를 부르는 LLM이다. token refresh는 엔진 자식만 한다 (§17.11-3, 결정 9). 그래서 담당자는 `theora ui` 안에서 돌지 않고 Maestro run처럼 엔진 자식의 run이다. UI는 요청을 store에 넣고 wake하며, 답이 store에 생기면 Telegram으로 보낸다. 사용량·log는 다른 run과 같이 남는다.

**역할 설정.** `roles.briefer`(§11 형식, 선택). 키가 없으면 `roles.maestro`(그것도 없으면 implementer, §17.5)의 목록 전체를 물려받는다. object는 maestro 첫 항목의 키별 상속 후 길이 1이며, 배열은 상속 없이 필수 값을 직접 적는다 (§17.15-1). `config.SaveRoles`(§17.11-6)는 `briefer` 키도 같은 규칙으로 다룬다: 원래 파일에 키가 없고 새 값이 물려받을 값과 같으면 쓰지 않는다. 설정 화면 Role·모델에 네 번째 카드 "Briefer — Telegram 브리핑", 다섯째 "Babysitter — 방향 감독"(provider를 비우면 끄기, §17.28). 역할 계약 `roles/briefer/agent.md`(§12의 4,000~16,000자): 사실만 짧게, 숫자·Task id·시각을 그대로, 모르는 것은 모른다고, 지시는 사용자 문장을 고치지 않고 `tell`로 전달하고 전달했다고 말한다, 추측으로 원인을 단정하지 않는다.

**표 `briefings`.** `(id INTEGER PRIMARY KEY AUTOINCREMENT, chat_id INTEGER NOT NULL, message_id INTEGER NOT NULL, text TEXT NOT NULL, created_at TEXT NOT NULL, run_id INTEGER, answer TEXT, answered_at TEXT, sent_at TEXT, error TEXT NOT NULL DEFAULT '', UNIQUE (chat_id, message_id))`. `AddBriefing`은 같은 `(chat_id, message_id)`가 이미 있으면 새 행을 만들지 않고 `false`를 돌려준다 (UI 재시작 뒤 Telegram이 확인 안 된 update를 다시 주므로, §17.11-4. 중복이면 wake도 답도 하지 않는다). **미완료 행**은 `answer`가 없고 `error`가 비었고 만든 지 10분이 지나지 않은 행이다. SQLite 테이블 수 상한을 7에서 **8**로 올린다 (§3.1·§3.4·`core/policy`).

**받는 것 (§17.11-4의 "그 밖의 텍스트에는 `/help` 안내"와 "다른 메시지에 대한 답장" 규칙을 대체한다).** 연결된 chat의 메시지 중 명령(`/status`·`/help`)도 아니고 ❓ 질문(`input:` 키 행)에 대한 답장도 아닌 텍스트(다른 메시지에 대한 답장 포함)가 브리핑 요청이다. `/status`는 지금처럼 고정 텍스트(LLM 없음, 비용 없음)로 남는다.
- 엔진이 `stopped`(§17.11-1)면 행을 만들지 않고 "엔진이 꺼져 있어 담당자가 없습니다" + `/status` 텍스트로 바로 답한다.
- 아니면 `briefings` 행을 만들고 7471에 접속한다. 같은 chat에 미완료 행이 이미 3개면 "앞의 질문을 처리 중입니다"로 답하고 행을 만들지 않는다.
- 알림 판정(§17.11-4의 "바뀜"과 60초)에서 `answer`나 `error`가 있고 `sent_at`이 없는 행을 그 메시지에 대한 답장(`reply_to_message_id`)으로 보내고 `sent_at`을 쓴다 (4,000자를 넘으면 자른다). 보내기 실패면 쓰지 않고 다음 판정에서 다시 한다. 행을 만든 뒤 10분이 지나도 답이 없으면 "담당자가 답하지 못했습니다(시간 초과)"를 보내고 `error`·`sent_at`을 쓴다 (엔진이 그 뒤에 답을 써도 보내지 않는다: `sent_at`이 있는 행은 다시 보내지 않는다). 전송 성공 뒤 `sent_at`을 쓰기 전에 UI가 죽으면 같은 답이 한 번 더 갈 수 있다 (알려진 한계, 알림과 같다).

**briefer run (엔진).** tick마다 가장 오래된 미완료 행이 있고 briefer 역할의 provider가 `canStart`면 run 하나를 시작한다. 한 번에 하나이며 `max_parallel_tasks` 슬롯을 쓰지 않고 Maestro run과 따로 센다. stage `brief`(§5 CHECK에 더한다. 재구성 규칙은 §17.9와 같다). run은 Task에 매달려야 하지만 (§5 외래 키) 작업 Task에 매달면 그 Task의 "가장 최근 run"을 보는 판정(Maestro 시작 조건, `status`의 현재 stage, §17.2 재진입)이 오염된다. 그래서 **예약 Goal `theora-briefer`**(Task `briefer` 하나)에만 매단다. store open이 멱등으로 만든다: 없으면 Goal과 Task를 넣고 `CloseGoal`과 같은 모양으로 Task를 `blocked`, reason `closed: reserved for brief runs`로 둔다 (`closed: `이므로 Maestro·알림·보드·`status`·release (a)의 "진행 중 Goal"에서 이미 빠진다. 사용자가 이 id로 `goal add`하면 중복으로 거부된다). `status`·`/api/snapshot`·`/api/done`·Goal 목록은 이 Goal을 표시하지 않고, 사용량(Goal별)에는 brief run이 있을 때만 `theora-briefer` 행으로 보인다 (run이 없으면 뺀다. §17.20-6. `theora usage theora-briefer`의 Task별 0 행은 그대로다). brief run의 `attempt`는 0, `round`는 그 Task의 brief run 순번이다. worktree는 없다 (파일을 읽지 않는다). 작업 Task의 run 목록·log에는 brief run이 없다.
- **시작 시 정리.** 엔진 자식이 시작할 때 (§4.6 reset과 같은 자리) 열린(`running`) brief run을 `interrupted`로 닫는다. 그 행은 미완료면 다음 tick에 다시 시작한다.
- **packet** (§7.7 순서): `# Briefing`(질문 원문, 지금 시각), `# Snapshot`(`statusOutput`과 같은 텍스트에서 done·closed 줄을 뺀 것, 받은편지함 목록(Maestro `escalate`·한도는 넘겨진 blocked Task만, `answer`는 done이 아닐 때만. §17.20-1), `quotas`, 마지막 release 한 줄, 엔진 상태와 `run.state`의 auth_paused·push_failed), `# Conversation`(같은 chat의 최근 24시간 `briefings` 중 답이 있는 마지막 10개의 질문·답, 각 1,000자까지), `# Finish`. 상한은 §7.5가 건다.
- **tool** (모두 읽기이며 `tell`만 기록): `task(ref)` → Task 필드·spec 첫 2,000자·선행·후행·runs 표(§17.11-5 `/api/task`와 같은 내용). `log(ref, limit)` → 가장 최근 attempt의 event 요약 `limit`개(기본 30, 최대 100. `/api/log`의 요약 규칙). `usage(goal?)` → `theora usage [goal]` 텍스트. `tell(ref, text)` → `store.TellOnce(ref, text, "human", key)`: §17.5의 `Tell`과 같은 note에 payload `via: "telegram"`, `key: "briefing:<briefings.id>"`를 더하되, 같은 트랜잭션에서 그 Task에 같은 `key`의 `operator_message` note가 이미 있으면 새 note를 쓰지 않고 "이미 전달됨"을 돌려준다 (run이 `tell` 뒤 `reply` 전에 provider 장애·재시작으로 끝나 같은 요청을 새 run이 다시 처리해도 지시는 Task당 한 번이다). `text`는 사용자의 지시 문장이며 run이 없는 Task는 store가 거부하고 그 이유를 tool 결과로 돌려준다. 한 요청의 `tell`은 서로 다른 Task 3개까지. `reply(text)` → **종료**. result `{"action":"reply","text":..}`이며 엔진이 `briefings.answer`·`answered_at`·`run_id`를 쓰고 wake한다.
- run이 `reply` 없이 끝나면(예산·무진전·그 밖의 실패) `briefings.error`에 실패 종류 한 줄을 쓰고 wake한다. `provider_unavailable`·`provider_rejected`·`interrupted`는 쓰지 않고 행을 남겨 10분 안이면 다시 시작한다 (Maestro와 같다).
- 사용량 화면의 역할별 탭에 `brief`가 따로 보인다 (`store.StageUsage`).

**바뀌지 않는 것.** 알림 다섯 종류와 키, ❓ 답장이 answer가 되는 것, `/status` 고정 텍스트, Maestro의 시작 조건 (brief run은 작업 Task에 매달리지 않는다. briefer의 `tell`은 사람의 `tell`과 같으므로 Maestro가 그 Task를 맡는다).

**Task (Goal `p2-briefer`. `p2-console`·`p2-login`·`p2-accounts`(§17.14) 뒤 등록한다. 셋과 touches가 겹친다).** `briefer` 하나.
- 범위: `roles.briefer`와 상속, `SaveRoles`의 `briefer` 키, `roles/briefer/agent.md`, 예약 Goal `theora-briefer`와 표시 제외, 시작 시 열린 brief run 정리, `briefings` 표와 store 메서드(`AddBriefing`·`PendingBriefing`·`AnswerBriefing`·`FailBriefing`·`UnsentBriefings`·`MarkBriefingSent`·`RecentBriefings`, `TellOnce`), stage `brief`와 engine의 briefer run(packet·tool), Telegram 수신의 브리핑 요청과 답 전송, 설정 화면 네 번째 카드, 테이블 상한 8.
- 완료 조건: `TestBrieferRoleInheritsMaestro`, `TestSaveRolesBrieferKey`(키가 없던 파일에 물려받을 값과 같으면 쓰지 않음), `TestStoreBriefingsLifecycle`(추가·같은 (chat_id, message_id) 두 번째 추가는 false·대기 조회·답·실패·보낼 것·보냄 표시, 10분 지난 행과 error 행은 미완료에서 빠짐), `TestEngineStartsBriefRun`(run이 하나도 없는 store에서도 대기 행 → brief run 하나가 `theora-briefer/briefer`에 매달림, 슬롯을 쓰지 않음, Maestro run과 동시 가능, 작업 Task의 Maestro 조건·`status` stage가 바뀌지 않음, 예약 Goal이 `status`·snapshot에 없음), `TestBriefRunReplyAnswers`(scripted provider: `task`·`log` 호출 뒤 `reply` → 행에 답과 run id, wake), `TestBriefRunTellRecordsOperatorMessage`(`tell` → `operator_message` note `by: human`, `via: telegram`, `key`. 4번째 Task의 `tell`은 거부. `tell` 뒤 provider_unavailable로 끝난 run을 같은 요청으로 다시 돌려 같은 Task에 `tell`해도 note는 하나), `TestBriefRunFailureWritesError`(예산 소진 → error, provider_unavailable → 행 유지), `TestTelegramFreeTextCreatesBriefing`(엔진 running → 행 + wake, stopped → 행 없이 고정 답, 미완료 3개면 거절, error·시간 초과 행이 있어도 새 요청은 받음, 행 저장 직후 엔진이 멈춰 wake가 실패해도 10분 뒤 시간 초과 답장, 같은 update 재수신은 행·wake·답 없음, ❓ 아닌 메시지에 대한 답장도 요청), `TestTelegramSendsBriefingAnswer`(답장으로 한 번 전송, 실패는 sent_at 없음, 10분 시간 초과 문구, 시간 초과 뒤 늦게 온 답은 보내지 않음), `TestBriefRunsClosedAtStart`(열린 brief run → 시작 시 interrupted, 미완료 행은 다시 시작). 기존 테스트의 stage 목록·표 수 단언은 같이 고친다. 테스트는 실제 provider·Telegram 네트워크와 운영 `.theora/`를 쓰지 않는다.
- 변경 허용 경로: `core/agent/**`, `core/engine/**`, `core/store/**`, `core/config/**`, `core/policy/**`(표 수와, 패키지·cmd 상한을 넘을 때의 상한. §17.11-7과 같은 규칙), `cmd/theora/**`, `roles/briefer/**`, `docs/core/DESIGN.md`(§3.1·§3.4·§5·§11·§12·§17.11-4·§17.13만).
- 운영 확인(Goal 뒤 운영 세션): 실제 봇으로 "지금 어때?"에 브리핑이 오고, "<task>는 이렇게 고쳐라"가 그 Task의 `tell`로 남아 Maestro가 받는다.

### 17.14 provider당 여러 계정과 자동 전환

**관측 (2026-10-07 저녁, 운영 세션).**
- **Codex 구독 만료.** 운영 `codex-auth.json`의 `id_token` payload `https://api.openai.com/auth`에 `chatgpt_plan_type`(`pro`)·`chatgpt_subscription_active_until`(`2026-10-07T11:18:10+00:00`)이 있다 (`email`도 있다). 그 21초 뒤인 11:18:31Z에 implement 요청(`gpt-6-astra`)이 HTTP 400 `{"detail":"The 'gpt-6-astra' model is not supported when using Codex with a ChatGPT account."}`로 거부되어 run 783이 `provider_rejected`로 끝났고 엔진은 codex auth pause가 됐다 (attempt는 그대로). access token(`expires_at` 10-16)과 refresh는 유효했다. 그러니까 구독 만료는 401·429가 아니라 **400 모델 거부**로 온다.
- **지금 동작.** provider당 auth 파일 하나(`<provider>-auth.json`)이며 연결돼 있으면 새 로그인을 거부한다 (§16.3, §17.11-5). 한도 소진은 429 → 5회 재시도(§8.2) → `provider_unavailable` → admission 백오프(§4.4, 최대 30분)이고, 주간 한도라면 리셋까지 같은 계정을 계속 두드린다.
- **한도 소진의 응답 형식은 이 저장소에서 관측한 적이 없다.** Codex CLI(codex-rs)는 429 본문 `{"error":{"type":"usage_limit_reached","resets_at":<unix 초>,…}}`와 `"type":"usage_not_included"`(구독에 Codex가 없음)를 구분한다. legacy-core fixture `internal/studio/dispatch_quota_windows_test.go`도 같은 `usage_limit_reached` 본문을 쓴다. Claude는 Claude Code가 읽는 `anthropic-ratelimit-unified-status: rejected`와 `anthropic-ratelimit-unified-reset`(unix 초)을 쓴다 (§17.11 재관측의 `anthropic-ratelimit-unified-*`와 같은 계열이며 `rejected` 값은 관측하지 않았다). xAI는 알려진 형식이 없다. 이 절은 이 형식들을 쓰되, 형식이 다르더라도 17.14-3의 fallback으로 넘어가게 한다. 실제 소진 응답을 처음 만나면 운영 세션이 원문(토큰 제외)을 이 항목에 적는다.

**사용자 결정 (2026-10-07 저녁).**
1. provider마다 계정을 여러 개 등록할 수 있고, 계정에는 우선순위가 있다.
2. 쓰던 계정이 한도 소진으로 실패하면 다음 우선순위 계정으로 **같은 작업을 이어서** 진행한다. (운영 세션 판단: 위 관측대로 구독 만료가 400 거부로 오므로 거부도 다음 계정으로 넘긴다. 모든 계정이 거부하면 지금처럼 auth pause다.)
3. 여러 프로젝트는 이 절에 넣지 않는다 (§1.3).

#### 17.14-1 계정과 파일

- **계정 key.** `<provider>`(파일 `<provider>-auth.json`)와 `<provider>-<n>`(n ≥ 2, 파일 `<provider>-auth-<n>.json`). 지금의 파일이 그대로 첫 계정이다 (옮기거나 다시 로그인하지 않는다). 파일 형식은 §16.3·§17.12 그대로이며 선택 필드 `email`을 더한다: codex·xai는 `id_token` payload의 `email`, claude는 교환 응답의 `account.email_address`. 없으면 빈 값이다. 표시 이름은 `email` → `account_id` → key 순으로 처음 비어 있지 않은 것이다. `email`이 없는 기존 codex 파일은 읽을 때 `id_token`에서 꺼낸다.
- **우선순위.** `.theora/config/accounts.json` (0600, temp+rename): `{"codex":["codex-2","codex"],"claude":["claude"]}`. provider마다 key를 우선순위 순서로 나열한다. 비밀은 아니지만 `theora.json`에 넣지 않는다: 엔진은 설정을 시작 때만 읽지만(§17.11-6) 순서는 실행 중에 바로 적용돼야 하고, 계정 추가·삭제와 함께 바뀐다 (§3.2 "설정은 한 파일"의 예외로 적는다). 읽는 규칙: 파일이 없거나 provider 키가 없으면 그 provider의 auth 파일을 n 순(`<provider>`가 1)으로 놓는다. 목록의 key 중 auth 파일이 없는 것은 건너뛰고, 목록에 없는 auth 파일은 n 순으로 뒤에 붙인다. 형식이 틀리면 WARN 한 줄을 남기고 파일이 없는 것처럼 읽는다. 쓰기는 읽고 고쳐 rename하며 lock은 없다 (§17.11 결정 9). CLI 로그인과 UI 순서 변경이 겹치면 나중 쓰기가 이기지만, 읽는 규칙이 목록에 없는 auth 파일을 뒤에 붙이므로 계정이 사라지지는 않고 순서만 되돌아갈 수 있다 (알려진 한계).
- **key는 다시 쓰지 않는다.** 번호 n을 쓴 적이 있다는 표시로 빈 파일 `<provider>-auth.used`(n = 1)·`<provider>-auth-<n>.used`를 둔다. 로그인이 번호를 정할 때 만들고 연결 해제해도 지우지 않는다. 그래서 같은 key에 다른 계정이나 다시 한 로그인이 들어오는 일이 없고, 삭제한 계정의 메모리 상태·`accounts.state`·`quotas` 행·진행 중이던 요청의 늦은 결과는 새 계정에 붙지 않는다. 표시 파일 없이 이미 있던 `<provider>-auth.json`은 파일이 있으므로 1을 쓴 것으로 본다. 연결 해제는 auth 파일을 지우기 **전에** 그 key의 표시 파일을 만든다 (있으면 그대로). 그래서 표시 파일 없이 있던 첫 계정을 지운 뒤에도 번호 1은 다시 쓰이지 않는다.
- **추가.** `theora login --provider <p>`와 UI `계정 추가`(`POST /provider/connect`)는 이미 연결돼 있어도 거부하지 않는다. 절차: (1) 로그인 결과를 임시 파일 `.theora/config/login-<난수>.tmp`(0600)에 저장한다 (`codex.Login`·`LoginDevice`가 받는 경로. 엔진은 `*-auth*.json`만 보므로 이 파일을 읽지 않는다). (2) 같은 provider의 다른 계정과 `account_id`(둘 다 비어 있지 않을 때)나 `email`(둘 다 비어 있지 않을 때)이 같으면 임시 파일을 지우고 `account_already_registered: <표시 이름>`으로 실패한다. (3) n = 1 + (그 provider의 auth 파일·표시 파일 번호 중 최댓값, 없으면 0)으로 정하고 그 번호의 표시 파일을 `O_CREATE|O_EXCL`로 만든다. 이미 있으면 n + 1로 다시 한다 (CLI와 UI가 동시에 로그인해도 같은 번호를 쓰지 않는다). (4) 임시 파일을 그 key의 auth 파일 이름으로 rename하고 `accounts.json`의 그 provider 목록 **맨 뒤**에 더한다 (새 계정은 예비 계정이다. 앞으로 올리는 것은 UI에서 한다). (2)와 (3) 사이에 같은 계정이 동시에 두 번 로그인되는 경우는 알려진 한계다 (두 key가 같은 한도를 쓸 뿐이며 하나를 연결 해제하면 된다). 실패한 로그인의 임시 파일은 지운다.
- **삭제.** `theora logout --provider <p> [--account <key>]`(기본 key는 `<provider>`)와 UI `연결 해제`(`POST /provider/disconnect`의 `account`)는 그 auth 파일을 지우고 목록에서 뺀다. 표시 파일은 남긴다.
- **순서 바꾸기**는 UI만 한다 (17.14-4). CLI는 두지 않는다.

#### 17.14-2 전환 (엔진 자식의 `fileProvider`)

- **계정 상태.** `fileProvider`는 계정마다 `Auth`·`Client` 하나(§17.11-3의 provider당 `Auth` 하나가 계정당 하나가 된다)와 메모리 상태 둘을 갖는다: `exhausted_until`(시각)과 `rejected`(참·거짓). 상태는 `fileProvider`의 mutex 안에서 바꾸고, 요청은 mutex 밖에서 보낸다. 시계는 주입한다. key는 다시 쓰이지 않으므로(17.14-1) 늦게 도착한 결과는 그 요청을 보낸 계정의 상태만 바꾼다.
- **고르기.** 요청마다 `accounts.json`(mtime이 바뀌었을 때만 다시 읽는다)의 순서대로 **쓸 수 있는** 첫 계정을 고른다. 쓸 수 있다 = auth 파일이 있고, `exhausted_until`이 지났고, `rejected`가 아니고, 사용량 창이 그 모델을 막지 않는다(§17.39-3). `rejected`는 엔진 자식이 다시 시작할 때만 지워진다 (같은 key에 다시 로그인하는 경로는 없다. 다시 로그인하면 새 key다).
- **결과.**
  - 성공: 그 계정이 그 provider의 `active`다.
  - 사용량 때문에 끝난 시도(`ErrQuotaReached`, 아래 사용량 SSE failed): §17.39-3. `accounts.state`를 바꾸지 않고 그 (계정, 모델) 또는 일시적 거절이면 이번 `Complete`의 그 계정만 시도한 것으로 둔 채 다음 계정·항목으로 **같은 요청**을 보낸다.
  - `ErrProviderRejected`(모든 상태 코드, refresh 실패 — refresh의 5xx·연결 실패도 지금 이 오류다 — 파일 없음·형식 오류 포함): `rejected`로 두고 다음 계정으로 같은 요청을 보낸다. `ErrModelUnsupported`(HTTP 400 본문 `model is not supported`)는 거부가 아니다. 그 계정의 소진으로 둔다: `exhausted_until` = 지금 + 1시간, `accounts.state`의 `state` `exhausted`, `reason` `model_unsupported: <본문>`(200자), WARN `provider model unsupported`(provider, account, model, 본문 첫 200자). 다음 계정·다음 항목으로 같은 요청을 보내고, 1시간 뒤 그 계정을 다시 시도한다 (§17.19-1). 그 밖의 요청 자체가 틀린 400이면 다음 계정도 거부하므로 결국 모든 계정이 거부가 되고 지금처럼 auth pause다. 사용자가 설정을 고치고 엔진을 다시 시작하면 메모리의 `rejected`는 사라진다 (아래 `accounts.state`는 거부를 되살리지 않는다).
  - 오류 없이 돌아온 응답 중 `Status == "failed"`이고 `ErrorCode`가 `context_length_exceeded`가 아닌 것(SSE `response.failed`): engine이 auth pause로 관측하는 조건(§16.3, `core/engine/provider.go`)과 같으므로 계정 문제로 다룬다. `ErrorCode`가 `usage_limit_reached`·`rate_limit_exceeded`·`insufficient_quota`면 사용량 정지(§17.39-3. 조회 후 판단하며 `failed`인 채로 돌려주지 않는다), 그 밖이면 거부로 두고 다음 계정으로 같은 요청을 보낸다. 다음 계정이 응답하면 engine은 그 응답만 보므로 pause하지 않는다.
  - 그 밖의 오류(`ErrContextOverflow`, 모델 요청의 5xx·연결 실패로 끝난 `ErrProviderUnavailable`, ctx 취소)와 `context_length_exceeded` 응답: 그대로 돌려준다. 다른 계정으로 바꿔도 낫지 않는다.
- **쓸 수 있는 계정이 없으면** 하나라도 사용량(§17.39-3) 또는 모델 미지원으로 막힌 대상이 있을 때 아는 가장 이른 시각(건너뛰게 한 창의 리셋과 `exhausted_until` 중. 일시적 거절만이면 zero)을 담은 `ErrAccountExhausted`를 돌려준다 (agent loop는 `provider_unavailable`로 분류하고 §4.4의 백오프). 아니면 이번 `Complete`의 마지막 결과(`ErrProviderRejected` 또는 failed 응답)를 그대로 돌려주고, 이번에 아무 계정도 시도하지 못했으면 `not logged in` `ErrProviderRejected`다 (auth pause). 한 번의 `Complete`에서 같은 계정을 두 번 쓰지 않는다. 단 사용량으로 끝난 시도는 그 (계정, 모델)만 시도한 것으로 두어 같은 계정을 목록의 다른 모델에 다시 쓸 수 있다 (§17.39-3).
- **auth pause 해제.** engine의 `authTime`(§16.3)은 역할 목록의 모든 provider의 auth 파일(`<provider>-auth.json`과 `<provider>-auth-*.json`) mtime 중 가장 늦은 값이다 (§17.15-3). 그래서 계정을 더하면(새 key) 풀린다.
- **같은 run을 이어 가기.** 전환은 `fileProvider.Complete` 안에서 일어나므로 agent loop와 run은 그대로이고 그 요청만 다른 계정으로 간다 (prompt cache는 계정마다 따로이므로 전환 직후 요청은 cache miss다). Codex·xAI의 `reasoning` item(`encrypted_content`)은 그것을 만든 계정의 조직 밖에서 풀리지 않을 수 있다 (관측 아님). 그래서 `fileProvider`는 CacheKey(비면 RunID)마다 마지막으로 쓴 계정과 "전환됨" 여부를 기억하고 `accounts.state`의 `cache_keys`에 남긴다 (엔진이 다시 시작해도 §17.2로 이어 간 run은 events에서 옛 계정의 reasoning item을 되살리므로 기록이 재시작을 넘어야 한다). 같은 CacheKey의 요청이 기록과 다른 계정 또는 다른 모델로 가면 그 CacheKey를 전환됨으로 바꾼다. `cache_keys`에는 `model`도 쓰고, model이 없는 기존 기록은 기록 없음으로 본다 (§17.15-4). 기록이 없는데(이 기능 전에 시작한 run, 7일이 지나 버린 기록) 요청에 `reasoning` item이 있으면 그 item을 만든 계정을 알 수 없으므로 보수적으로 전환됨으로 기록한다. 기록이 없고 reasoning item도 없으면(attempt의 첫 요청) 지금 계정을 기록한다. 전환된 CacheKey의 codex·xai 요청에서는 `Kind == "reasoning"` item을 모두 빼고 보낸다 (그 CacheKey의 남은 요청 동안. events에 남는 요청 원문은 agent loop의 것 그대로다). Claude 대상은 전환 여부와 관계없이 다른 provider의 reasoning만 빼고, Raw.type이 `thinking`·`redacted_thinking`인 자기 block은 그대로 둔다 (§17.15 관측). 다른 계정이 그것을 거부하면 위 거부 규칙대로 다음 계정으로 가거나 auth pause가 되며, 운영 세션이 원문을 이 절에 적고 고친다.
- **기록.** 전환마다 INFO `provider account switch`(provider, from, to, reason `exhausted`·`rejected`·`quota`(§17.39-3), 거부 본문의 scrub한 첫 200자)를 남기고 `accounts.state`(아래)를 쓴 뒤 wake 주소에 접속한다 (§17.11-3의 한도 저장 뒤 wake와 같다). Telegram 알림은 없다 (§17.11 결정 5의 한도 경고 제외와 같은 이유).
- **`accounts.state`.** `.theora/data/accounts.state` (0600, temp+rename): `{"accounts":{"<key>":{"state":"active"|"exhausted"|"rejected","until":"<RFC3339, exhausted만>","reason":"<한 줄>","at":"<RFC3339>"}},"cache_keys":{"<CacheKey>":{"account":"<key>","model":"<model>","switched":<bool>,"at":"<RFC3339>"}}}`. `fileProvider`가 계정 상태가 바뀌거나 CacheKey 기록이 새로 생기거나 바뀔 때만 쓴다 (run마다 첫 요청에 한 번, 전환 때 한 번). 쓸 때 `at`이 7일보다 오래된 `cache_keys` 항목은 버린다. 엔진 자식이 시작할 때 이 파일을 읽어 `until`이 아직 지나지 않은 `exhausted` 중 `reason`이 `model_unsupported: `로 시작하는 것(§17.39-3. 사용량은 `quotas` 표가 재시작을 넘는다)과 `cache_keys` 전부를 되살리고(재빌드 교체마다 막힌 계정을 다시 두드리지 않고, 이어 간 run의 전환 기록을 잃지 않게) 나머지 계정 항목은 버린 뒤 다시 쓴다. UI는 읽기만 한다. 쓰기 실패는 WARN 한 줄이며 전환에는 영향이 없다.

#### 17.14-3 한도 소진 판정 (`core/codex`)

- `type ErrAccountExhausted struct { Until time.Time; Body string }`. `Unwrap`은 `ErrProviderUnavailable`이다 (전환할 계정이 없을 때 agent loop의 분류가 지금과 같다). `Body`는 scrub한 응답 본문이다. §17.39-3 뒤로는 `fileProvider`가 쓸 수 있는 대상이 없을 때만 만든다. 429의 사용량 정지는 `ErrQuotaReached{Quota, Body}`(`Unwrap`은 `ErrProviderUnavailable`)다.
- `Options.Limit func(h http.Header, body []byte) error`. `Client.complete`가 429를 받으면 본문을 64KiB까지 읽어 hook에 넘긴다. hook이 오류를 돌려주거나 그 429의 헤더 창 중 `UsedPercent` ≥ 100인 것이 있으면 재시도 없이 끝난다 (§17.39-3). 아니면 지금처럼 백오프 재시도다.
  - Codex(`CodexOptions`): 본문 `error.type`이 `usage_limit_reached`면 `ErrQuotaReached`(창은 그 429의 헤더). `usage_not_included`면 `ErrProviderRejected{Status: 429}`다 (그 계정의 구독에 Codex가 없다. 다시 로그인하기 전에는 낫지 않는다).
  - Claude·xAI: hook 없음. 헤더 창의 100%가 사용량 정지다 (§17.39 관측의 Fable 429는 `unified-status: rejected`이지만 판단은 창으로 한다).
- 429로 재시도 한도(§8.2의 5회)에 닿으면 다른 실패와 같이 `ErrProviderUnavailable`이다 (`ErrAccountExhausted{Until: zero}` fallback은 §17.39-3이 없앴다). 오류와 함께 돌려주는 `Response.Quota`는 그동안의 429 헤더 누적값이다.

#### 17.14-4 한도와 화면

- **한도는 계정별이다 (§17.11-3).** `quotas.provider` 열에 계정 key를 쓴다 (`codex`, `codex-2`. schema는 그대로이고 기존 행은 첫 계정의 것이다). 응답 헤더의 `MergeQuota`는 그 요청을 보낸 계정 key로, 새로고침 조회는 auth 파일이 있는 계정마다 한다.
- **`GET /api/settings`의 `accounts`**: 우선순위 순서로 `[{provider, key, rank, name, account_id, connected, expires_at, subscription_until, state, until, reason}]`. `subscription_until`은 codex `id_token`의 `chatgpt_subscription_active_until`(없으면 빈 값). `state`·`until`·`reason`은 `accounts.state`에서 온다 (없으면 빈 값). `login_error`: UI 프로세스가 기억하는 마지막 로그인 실패 `{provider, message, at}`(중복 계정 포함. 메모리에만 있다). token은 어떤 형태로도 내보내지 않는다.
- **`GET /api/quotas`**: 행마다 `key`·`name`·`rank`(우선순위 순번)·`state`(`accounts.state`의 값, 없으면 빈 값)를 더한다 (`provider`는 provider 이름 그대로). 사이드바는 SSE `changed`마다 이것만 다시 가져오므로 `사용 중` 계정을 여기서 안다 (`/api/settings`는 모델 후보 조회가 있어 매번 부르지 않는다).
- **`POST /provider/connect`** `{provider}`: 연결돼 있어도 새 계정을 더한다 (17.14-1). 진행 중인 로그인이 있으면 409는 그대로다. 로그인 goroutine의 실패는 `login_error`에 남기고 "바뀜"을 알린다.
- **`POST /provider/disconnect`** `{provider, account}`: `account`는 필수다.
- **`POST /provider/order`** `{provider, accounts:[key…]}`: 그 provider의 지금 key 집합과 같은 원소의 순열이어야 한다 (아니면 400). `accounts.json`을 쓰고 wake한다. 엔진은 다음 요청부터 따른다.
- **설정 → Provider 계정**: provider 그룹마다 우선순위 순서의 계정 행. 순번, 표시 이름, 상태 배지(`사용 중`, `한도 소진 · <리셋 시각>까지`, `거부됨 · <사유 첫 줄>`, 그 밖은 `대기`), token 만료 시각, codex의 `구독 만료 <시각>`(지났으면 경고색), `↑`·`↓`(order), `연결 해제`. 그룹 아래 `계정 추가`(connect). `login_error`가 있으면 그룹 아래 한 줄.
- **한도 카드**(사이드바): 카드가 계정마다 하나다. 접힌 상태는 고른 provider의 `사용 중` 계정(없으면 첫 계정)이다. 사용량 화면의 계정별 탭도 계정마다 한 행이다.
- **바뀌지 않는 것**: 받은편지함의 auth_paused 문구, Telegram 알림, 사용량 집계(runs에는 계정이 없다), refresh 규칙(계정마다 `Auth` 하나, §17.11-3), 역할별 provider 선택.

#### 17.14-5 Task (Goal `p2-accounts`)

`p2-login`이 끝난 뒤, `p2-briefer`보다 먼저 등록한다 (`cmd/theora`·`core/codex` touches가 겹친다). §1.3의 다중 계정 문장, §10의 `login`·`logout` 줄, §16.3의 "이미 있으면 거부" 문장, §17.11 결정 6은 이 설계 PR이 이 절을 가리키게 고친다.

1. **`account-failover`** — 17.14-1(파일·순서·표시 파일·임시 파일로 로그인한 뒤 번호 확보·삭제, CLI `login`·`logout --account`), 17.14-2(`fileProvider`의 계정별 `Auth`·고르기·전환(오류와 SSE failed 응답)·reasoning 빼기·기록·`accounts.state`의 계정 상태와 `cache_keys`, engine `authTime`), 17.14-3, 17.14-4의 한도 계정 key. 완료 조건: `TestAccountOrderFromFileAndSlots`(파일 없음 → n 순, 없는 key 건너뜀, 빠진 파일은 뒤에, 형식 오류 → n 순), `TestLoginAddsNextAccount`(`codex-auth.json`이 있으면 `codex-auth-2.json`과 표시 파일, 목록 맨 뒤. 같은 `account_id`면 임시 파일 삭제와 `account_already_registered`. 가장 큰 번호의 계정을 연결 해제한 뒤 로그인해도 그 번호를 다시 쓰지 않음. 다른 프로세스가 먼저 만든 표시 파일이 있으면 다음 번호), `TestLogoutAccountRemovesFileAndOrder`(표시 파일 없이 있던 `codex-auth.json`을 연결 해제한 뒤 로그인하면 `codex-2`), `TestCodexUsageLimitIsExhausted`(`usage_limit_reached` → `Until`=`resets_at`, 재시도 없음. `usage_not_included` → `ErrProviderRejected` 429), `TestClaudeUnifiedRejectedIsExhausted`, `TestRateLimitRetryLimitIsExhausted`(429 여섯 번 → `ErrAccountExhausted` zero이고 `errors.Is(err, ErrProviderUnavailable)`. 503 여섯 번 → `ErrProviderUnavailable`이고 `ErrAccountExhausted` 아님), `TestFileProviderSwitchesOnExhausted`(A 소진 → 같은 요청이 B로 성공, 다음 요청은 바로 B, 가짜 시계로 `Until`이 지나면 다시 A), `TestFileProviderSwitchesOnRejected`(A 400 → B, 그 뒤 요청도 B. 새 `fileProvider`(재시작)에서는 다시 A부터), `TestFileProviderSwitchesOnFailedStream`(A의 SSE failed `usage_limit_reached` → 소진, 다른 code → 거부, 둘 다 같은 요청이 B로 가고 B의 응답이 돌아온다. `context_length_exceeded`는 전환 없음. B도 failed면 그 응답 그대로), `TestFileProviderNoUsableAccount`(소진+거부 → 가장 이른 `Until`의 `ErrAccountExhausted`, 모두 거부 → 마지막 `ErrProviderRejected`, 모델 요청의 5xx `ErrProviderUnavailable`은 전환 없음), `TestFileProviderDropsReasoningAfterSwitch`(codex: 전환된 CacheKey의 요청에 reasoning item 없음, 다른 CacheKey는 그대로. claude: 그대로. `accounts.state`의 `cache_keys`로 새 `fileProvider`가 B를 기록한 CacheKey를 A로 보내면 그 요청부터 reasoning 없음, 이미 전환됨인 CacheKey도 그대로 뺌. 기록 없는 CacheKey의 첫 요청에 reasoning item이 있으면 빼고 전환됨으로 기록, reasoning이 없으면 계정만 기록), `TestFileProviderFollowsOrderFile`(순서 파일을 바꾸면 다음 요청부터 새 첫 계정), `TestAccountsStateFile`(전환 때 쓰기와 wake 접속, 자식 시작 때 지나지 않은 `exhausted`와 `cache_keys`만 되살림, 7일 지난 `cache_keys` 항목은 쓸 때 버림), `TestAuthTimeWatchesAllAccountFiles`(engine: 새 `codex-auth-2.json`이 pause를 푼다), `TestQuotaPerAccount`(헤더 `MergeQuota`와 새로고침 조회가 계정 key로). 기존 테스트의 "이미 로그인돼 있으면 거부" 단언은 계정 추가로 바꾼다. 테스트는 실제 provider 네트워크와 운영 `.theora/`를 쓰지 않는다. 변경 허용 경로: `core/codex/**`, `core/claude/**`, `core/engine/**`(`authTime`만), `cmd/theora/**`(console 정적 자원 제외), `core/policy/**`(cmd 상한만), `docs/core/DESIGN.md`(§3.1·§3.2·§8.2·§10·§16.3·§17.11-3·§17.14만).
2. **`account-console`** (선행 `account-failover`) — 17.14-4의 API와 화면. 완료 조건: `TestConsoleSettingsListsAccounts`(우선순위 순서, `accounts.state`의 상태, `id_token`의 `subscription_until`, token 값 없음), `TestConsoleProviderConnectAddsAccount`(연결돼 있어도 새 계정, 진행 중 로그인 409, 중복 계정 → `login_error`), `TestConsoleProviderOrder`(순열이 아니면 400이고 파일 그대로, 맞으면 파일과 wake), `TestConsoleProviderDisconnectAccount`(`account` 없음 400), `TestConsoleQuotasPerAccount`(계정 key·이름·순번·상태). 변경 허용 경로: `cmd/theora/**`, `core/policy/**`(cmd 상한만), `docs/core/DESIGN.md`(§3.1·§17.11-2·§17.11-5·§17.14만).
실행 분할(2026-10-08): 원본 두 Task의 제품 계약은 그대로 두고, 큰 `account-failover` 재시도 대신 계정 파일·로그인, 계정별 요청 객체, 전환·상태, 소진 판정, engine `authTime`, 계정별 한도, 설정·계정 API, `account-view`(정적 화면과 asset/render/route 테스트)의 좁은 실행 단위로 완료한다. `account-view`의 `TestConsoleAccountRows`·`TestConsoleAccountQuotaCards`는 httptest의 실제 API 응답·POST 처리·SSE 경로와 제공되는 JS의 필드·action·조회 경로 참조를 검증한다. 외부 JS 런타임은 쓰지 않으며 실제 브라우저 화면과 두 계정의 운영 확인을 이 테스트로 대체하지 않는다. `p2-login` 뒤·`p2-briefer` 앞 순서와 위 완료 조건을 유지한다.

- 운영 확인(Goal 뒤 운영 세션): Codex 계정 둘을 연결하고 우선순위를 바꿔 요청이 따라가는지, 첫 계정이 거부될 때 다음 계정으로 같은 run이 이어지는지 본다. 실제 소진·거부 전환을 만나면 응답 원문(토큰 제외)과 reasoning item을 뺀 요청의 결과를 17.14 관측에 적는다.

### 17.15 역할별 모델 목록과 자동 전환

**관측 (2026-10-07 저녁, 운영 세션).**
- 역할마다 모델이 하나다. 한 provider의 사용량이 다 되면 운영 세션이 `.theora/config/theora.json`의 `roles`를 손으로 바꾸고 엔진을 다시 시작했다. 같은 날 `roles.maestro`에 `provider`를 적지 않아 implementer의 `xai`를 물려받은 설정 오류도 있었다 (§17.5의 키별 상속).
- `runs`에는 모델 열이 없다. `model_request` event의 payload에는 agent loop가 요청한 `Model`이 있고 `model_response`에는 provider·모델이 없다.
- §17.14는 같은 provider 안에서 계정을 바꾼다. 다른 모델·provider로 넘기는 경로는 없다.
- **provider를 넘나드는 대화 (live probe, 운영 자격, effort high, tool `lookup`을 한 번에 하나씩 세 번 부르는 과제).** Responses provider(Codex `gpt-6-luna`, xAI `grok-4.7`)와 Claude(`claude-sonnet-5-5`, thinking `adaptive`) 사이에서 A→Claude, Claude→A→Claude, A→Claude→A를 각각 Codex·xAI로 돌렸다. 대화는 요청마다 전체를 보내므로(`store:false`. session id·`prompt_cache_key`는 캐시 라우팅용이고 서버에 대화가 남지 않는다) 모델이 바뀌어도 이어진다. 결과: (1) A의 `reasoning` item을 그대로 Claude에 보내면 400 `messages.1.content.0: Input tag 'reasoning' found using 'type' does not match any of the expected tags: …`로 거부된다. (2) 다른 provider의 reasoning을 빼면 모든 방향이 `completed`였다. 마지막 assistant 차례가 A의 tool 호출(Claude thinking 없음)이어도 Claude는 받아들였고, Claude는 앞서 자기가 만든 thinking block을 그대로 받았다 (Claude→A→Claude). A는 중간에 Claude 차례가 있어도 자기 reasoning을 남긴 요청과 뺀 요청 모두 받았다. Codex `call_…`, xAI `call-<uuid>-<n>`, Claude `toolu_…` 호출 id는 서로 그대로 통했다. 다른 provider의 tool 호출은 `core/claude`의 function_call↔tool_use 변환으로 충분하다.

**사용자 결정 (2026-10-07 저녁).**
1. 역할마다 모델 목록(provider·모델·effort·service_tier)을 우선순위 순서로 둔다. 앞 모델을 쓸 수 없으면 다음 모델로 **같은 요청**을 보내고, 앞 모델을 다시 쓸 수 있게 되면 앞 모델로 돌아온다. implementer의 목록은 xAI `grok-4.7` high → Codex `gpt-6-luna` high → Codex `gpt-6.1-sol` high이며 Codex는 `service_tier` `"default"`(fast 끔)다. grok과 luna가 둘 다 괜찮으면 grok을 먼저 쓰고 grok 사용량이 다 되면 luna로 넘긴다 (luna가 더 싸다). 둘 다 품질이 낮으면 sol이 implementer를 맡는다. 이 품질 판단은 사람·운영 세션이 설정으로 바꾼다.
2. 계정과 모델: 계정 aId1 → aId2는 사용량 fallback(§17.14), 모델 aModel1 → bModel1은 모델 fallback이다. bModel1을 쓰는 계정은 b provider 계정(bId1, bId2)의 우선순위로 고른다. 그래서 한 모델의 provider 계정을 우선순위대로 다 쓴 뒤 다음 모델로 간다.
3. 소진뿐 아니라 거부(구독 만료의 400 모델 거부, 로그인 안 됨, refresh 실패)도 다음 모델로 넘긴다. 모든 모델이 거부하면 지금처럼 auth pause다.
4. 소진은 오류를 받고 판정한다 (§17.14-3). 한도 헤더·조회 값(§17.11-3)으로 미리 건너뛰지 않는다. 리셋 시각은 바뀔 수 있다. 사용량 판단은 §17.39가 바꿨다.
5. 설정은 역할 값을 목록으로 쓴다. 기존 object는 길이 1 목록으로 읽는다.
6. 소진·거부 상태는 §17.14대로 **계정 단위**다. 한 계정이 어느 모델에서 소진·거부되면 그 계정을 목록의 다른 모델에도 쓰지 않고 바로 다음 계정으로 간다. 2026-10-07의 400 모델 거부(§17.14 관측)는 플랜이 pro에서 free로 바뀌어 그 계정이 모델 접근 권한을 잃은 것이며, 이런 일은 드물다. 그래서 같은 계정으로 다른 모델을 하나씩 시도하기보다 다음 계정으로 넘기는 편이 낫다. 사용량 판단은 §17.39가 바꿨다.

#### 17.15-1 설정

- `roles.<role>`은 §11의 object 또는 그 object의 배열(길이 ≥ 1)이다. object는 길이 1 배열과 같고 배열 순서가 우선순위다. 예:

  ```json
  "implementer": [
    {"provider": "xai", "model": "grok-4.7", "effort": "high"},
    {"provider": "codex", "model": "gpt-6-luna", "effort": "high", "service_tier": "default"},
    {"provider": "codex", "model": "gpt-6.1-sol", "effort": "high", "service_tier": "default"}
  ]
  ```
- 설정 오류(exit 2): 빈 배열, 배열 항목의 `provider`·`model`·`effort` 중 빈 값(배열 항목은 상속하지 않는다), 한 목록에 같은 (provider, model)이 두 번. 항목마다 §11의 `service_tier`·`context_tokens` 규칙을 적용한다.
- **상속 (§17.5·§17.13).** 키가 없는 역할은 물려줄 역할의 **목록 전체**를 물려받는다. object로 적은 역할은 지금처럼 물려줄 역할의 **첫 항목**에서 적지 않은 키만 받고, 결과는 길이 1이다 (fallback을 물려받지 않는다). 배열로 적은 역할은 아무것도 물려받지 않는다.
- **context window (§17.1).** 항목마다 §17.1 순서(설정 → 카탈로그 → 표 → exit 2)로 정하고, 역할의 값은 그중 **가장 작은 값**이다. 그래서 대화가 목록의 어느 모델로 가도 그 모델의 윈도우에 들어간다. 문자 상한과 §17.4 compaction 수위도 이 값에서 나온다. `theora run` 시작 INFO("role context window")는 항목마다 남기고 채택한 최솟값을 함께 적는다.
- **`SaveRoles` (§17.11-6).** 길이 1이면 지금처럼 object로, 2 이상이면 배열로 쓴다. 원래 파일에 그 역할 키가 없고 새 목록이 물려받을 목록과 같으면 키를 쓰지 않는다. object로 쓸 때 `service_tier`·`context_tokens`를 명시하는 규칙은 물려줄 역할의 첫 항목과 비교한다. 배열 항목은 받은 값을 그대로 쓴다 (빈 `service_tier`·0 `context_tokens`는 쓰지 않는다).

#### 17.15-2 전달

- `core/codex`에 `type Target struct{ Provider, Model, Effort, ServiceTier string }`를 두고 `Request`에 `Fallback []Target`을 더한다 (`json:"-"`. events의 요청 원문에는 넣지 않는다). 요청의 `Provider`·`Model`·`Effort`·`ServiceTier`가 목록의 첫 항목이고 `Fallback`이 나머지다. engine `Role`과 `agent.Spec`에 `Fallback`을 더하고 loop가 요청에 넣는다 (compaction 요청 포함). engine `Role.ContextTokens`는 위 최솟값이다.
- `Response`에 `Provider`, `Model`, `Account string`을 더한다. 응답을 만든 항목의 provider·모델과 계정 key(§17.14-1)이며 `fileProvider`가 채운다 (`Client.Complete`는 비워 둔다). `model_response` event가 이 값을 담으므로 어느 모델·계정이 처리했는지 events에 남는다.
- `Response`에 `Tried []Tried`도 더한다: `type Tried struct{ Provider, Model, Account, ErrorCode string; Usage Usage }`. 한 `Complete` 안에서 전환 전에 응답(SSE failed)을 받은 시도마다 하나이며, 그 시도의 `Items`는 담지 않는다 (대화·§17.2 복원에 들어가지 않는다). 오류로 끝난 시도(429·400 등)는 사용량이 없으므로 넣지 않는다. agent loop는 `Tried`의 `Usage`를 run 사용량(`runs` 컬럼·`Result.Usage`)에 더하고 예산에는 더하지 않는다 (§17.14·이 절의 전환은 Task 탓이 아니다). 실패 응답을 그대로 돌려줄 때(전환할 곳이 없음)는 지금처럼 그 응답 자신의 `Usage`다. 최종 결과가 오류(뒤 시도의 HTTP 400·5xx, 모두 소진의 `ErrAccountExhausted` 등)여도 `fileProvider`는 그때까지의 `Tried`를 오류와 함께 돌려준다 (`Response{Tried}`, err). agent loop는 일반 요청과 compaction 요청 모두에서 오류일 때도 `Tried`의 `Usage`를 run 사용량에 더하고, `Tried`가 비어 있지 않으면 `note` `{"provider_tried":[…]}`를 남긴다 (`model_response`는 남기지 않는다. 응답이 없는 요청에 `model_response`를 쓰면 §17.2 복원·예산 이월이 응답으로 센다).

#### 17.15-3 고르기 (엔진 자식의 `fileProvider`)

§17.14-2를 다음처럼 넓힌다.
- 한 `Complete` 안에서 목록 항목을 순서대로 본다. 항목마다 그 provider의 계정을 `accounts.json` 순서로 보고, **쓸 수 있는** 첫 계정에 그 항목의 모델·effort·service_tier로 요청을 보낸다. 결과 처리(성공, `ErrQuotaReached`·사용량 SSE failed(§17.39-3), `ErrProviderRejected`, 그 밖의 SSE failed 응답, 그 밖의 오류)는 §17.14-2와 같다. 사용량·모델 미지원·거부면 같은 항목의 다음 계정으로 같은 요청을 보내고, 그 항목에 쓸 수 있는 계정이 더 없으면 **다음 항목**으로 넘어간다. 그 밖의 오류(`ErrContextOverflow`, 모델 요청의 5xx·연결 실패, ctx 취소)와 `context_length_exceeded` 응답은 다음 항목으로 넘기지 않고 그대로 돌려준다.
- **상태는 계정마다 둔다 (결정 6).** §17.14-2의 `exhausted_until`(모델 미지원)·`rejected`는 계정 key 단위 그대로다. 앞 항목에서 모델 미지원·거부로 표시된 계정은 뒤 항목에서도 쓸 수 없다 (예: `gpt-6-luna@codex`가 거부되면 같은 요청은 `gpt-6-luna@codex-2`로 간다. `codex-2`도 거부되면 codex 계정이 모두 막혔으므로 `gpt-6.1-sol`은 시도하지 않고 목록이 끝난다). 사용량은 계정 상태가 아니다: 창이 적용되는 (계정, 모델)만 건너뛰고, 사용량으로 끝난 시도는 그 (계정, 모델)만 시도한 것으로 둔다 (§17.39-3).
- **앞 모델로 돌아오기.** 요청마다 목록 첫 항목부터 보므로, 앞 항목을 막던 것이 풀리면 다음 요청은 다시 앞 항목으로 간다. 사용량은 창의 `ResetsAt`이 지나거나 새 응답·조회가 100% 미만을 주면 풀린다 (§17.39-3). 모델 미지원의 `exhausted_until`은 지금 + 1시간이다 (§17.19-1). `rejected`는 §17.14-2대로 엔진 자식이 다시 시작할 때만 지워진다.
- **쓸 수 있는 것이 없으면** §17.14-2의 규칙을 목록 전체에 적용한다. 대상 중 하나라도 사용량 또는 모델 미지원으로 막혔으면 아는 가장 이른 시각(없으면 zero)을 담은 `ErrAccountExhausted`를 돌려준다 (`provider_unavailable` 백오프). 없으면 이번 `Complete`의 마지막 결과(거부 또는 failed 응답 → auth pause)를 돌려준다. 아무것도 시도하지 못했으면 첫 항목 provider의 `not logged in` `ErrProviderRejected`다. 한 `Complete`에서 같은 계정을 두 번 쓰지 않는다 (사용량으로 끝난 시도는 같은 (계정, 모델)을 두 번 쓰지 않는다).
- **auth pause 해제.** engine의 auth pause(§16.3·§17.14-2)는 그 역할 목록에 든 **모든 provider**의 auth 파일 mtime 중 가장 늦은 값을 본다.
- **시작 검사.** 지금 `theora run`(`assembleRunDeps`)은 역할 provider마다 `fileProvider.client`를 만들어 보고 자격 파일이 없으면 시작하지 않는다. 이를 역할마다 "목록의 provider 중 하나라도 `client`를 만들 수 있으면 통과"로 바꾼다 (첫 항목 provider의 자격이 없어도 둘째 항목으로 일한다. 셋 다 없으면 지금과 같은 오류). 빠진 provider는 INFO 한 줄로 남긴다. Codex 카탈로그(§17.1)는 codex 자격이 있을 때만 읽고 없으면 표로 간다 (지금 규칙 그대로).

#### 17.15-4 같은 run을 이어 가기

- 전환은 `fileProvider.Complete` 안에서 일어나므로 agent loop·run·attempt는 그대로이고, 대화(Items)는 다음 모델로 그대로 넘어간다. codex·xai는 같은 Responses 형식(message·function_call·function_call_output)이라 변환이 없고, Claude와는 `core/claude`가 function_call↔tool_use로 바꾼다 (관측 (2)).
- **reasoning item.** §17.14-2의 CacheKey 기록에 `model`을 더한다 (`accounts.state`의 `cache_keys.<CacheKey>.model`). 같은 CacheKey의 요청이 기록과 다른 계정 **또는 다른 모델**로 가면 그 CacheKey는 전환됨이고, 남은 요청에서 `reasoning` item을 뺀다 (다른 모델·provider의 `encrypted_content`는 풀리지 않는다). 규칙은 대상 provider로 나눈다. **codex·xai 대상**: 전환됨인 CacheKey에서만 `reasoning` item을 모두 뺀다 (§17.14-2 그대로. 전환되지 않은 요청은 §8.2대로 자기 reasoning을 그대로 되돌려 보낸다. 다른 provider의 item은 전환이 있었을 때만 대화에 들어오므로 전환됨이 곧 그 경우다). **claude 대상**: 전환 여부와 관계없이 다른 provider의 reasoning(`Raw.type`이 `thinking`·`redacted_thinking`이 아닌 것)만 빼고 Claude의 `thinking`·`redacted_thinking`은 남긴다 (관측 (1)·(2). Claude는 다른 provider의 reasoning을 400으로 거부하고, 자기 thinking은 사이에 다른 provider 차례가 있어도 받는다). `model`이 없는 기존 기록은 기록 없음과 같게 다룬다 (요청에 reasoning item이 있으면 전환됨이다).
- **캐시와 예산.** prompt cache는 provider·모델·계정마다 따로이므로 전환 뒤 첫 요청은 대화 전체를 비캐시로 다시 읽는다. §17.2의 재시작 재독과 같은 이유로 이 비용은 Task 탓이 아니다. 그래서 응답의 `Provider`·`Model`·`Account`가 **직전 응답**과 다르면 그 응답의 `Input − CachedInput`을 예산에 더하지 않는다 (`Output`은 더한다. 사용량 기록은 전액 그대로다). §17.14의 계정 전환에도 같은 규칙을 적용한다. 직전 응답은 같은 run의 앞 응답이고, run의 첫 응답이면 `Prior` 대화를 만든 implement run(같은 CacheKey)의 마지막 `model_response`다. engine은 `Prior`를 넘길 때 그 세 값을 `agent.Spec.PriorTarget`(`codex.TargetAccount`의 Provider·Model·Account. 요청 `Target`에는 계정이 없고 응답 비교용 값에만 둔다. 없으면 빈 값 = 비교하지 않음)으로 함께 넘긴다 (§17.2 재개와 fix round 둘 다). §17.2의 예산 이월(`implementSpent`)도 events에서 같은 판정을 한다: attempt·round의 implement run들을 id 순으로 보며 `model_response`의 세 값을 앞 응답(앞 run의 마지막 응답 포함)과 비교하고, 다르면 그 응답의 `Input − CachedInput`을 Σ에서 뺀다 (`Continued` 첫 응답·compaction 규칙은 그대로). 세 값이 없는 이전 event는 비교하지 않는다 (지금처럼 센다).
- **effort.** 항목마다 자기 `effort`를 보낸다 (xai는 `low`·`high`, codex는 `low`~`xhigh`. §8.3대로 값은 검증하지 않고 전달한다).
- **context window.** 역할 값이 목록의 최솟값이므로 전환 뒤에도 입력이 그 모델의 윈도우를 넘지 않는다.

#### 17.15-5 기록과 화면

- **log.** 모델이 바뀔 때마다 INFO `provider model switch`(run, cache_key, from·to `<provider>/<model>@<account key>`, reason `exhausted`·`rejected`·`quota`(§17.39-3), 거부 본문을 scrub한 첫 200자)를 남긴다. 계정만 바뀐 경우는 §17.14-2의 `provider account switch`다. 둘 다 `accounts.state`를 쓰고 wake한다.
- **`accounts.state`.** 계정 상태의 형식과 규칙은 §17.14-2 그대로이며, `cache_keys` 항목에 `model`만 더한다 (17.15-4).
- **`theora log`와 콘솔 로그.** `model_response` 요약 앞에 `<provider>/<model>@<account key>`를 붙인다 (§17.11-5의 요약 규칙. 세 값이 없는 이전 event에는 붙이지 않는다).
- **사용량.** 사용량 화면에 네 번째 탭 `모델별`을 더한다. `model_response` event의 `Provider`·`Model`별, 그리고 그 event와 `provider_tried` note의 `Tried` 배열 항목별로 (`Tried`가 JSON null이거나 배열이 아니면 항목이 없다) uncached 입력·전체 입력·출력·응답 수를 합해 보이며(`store.ModelUsage`), `Model`이 없는 이전 event는 `기록 전` 한 행이다. `runs`와 `theora usage` CLI는 바꾸지 않는다.
- **설정 → Role·모델 (§17.11-2).** 역할 카드마다 항목 목록을 보인다. 행마다 지금 카드의 provider·모델·effort·fast mode·고급(`context_tokens`)이 있고 `↑`·`↓`·`삭제`(하나만 남으면 삭제 없음)가 붙는다. 카드 아래 `모델 추가`는 마지막 항목을 복사한 행을 더한다. 행의 상태 배지는 `accounts.state`에서 정한다: 그 provider의 계정이 모두 소진이면 `한도 소진 · <가장 이른 until>까지`, 모두 거부면 `거부됨`, 그 밖은 배지가 없다. 상속 중인 역할(키 없음)은 "<물려준 역할> 설정을 따름"으로 보이며, 바꾸면 그 역할의 목록을 쓴다. **API.** `GET /api/settings`의 `roles.<role>`은 늘 배열(상속을 적용한 값)이고, 새 키 `roles_inherited`가 파일에 키가 없는 역할을 `{"<role>":"<물려준 역할>"}`로 알린다 (명시적으로 같은 목록을 적은 역할과 구분한다). `POST /settings/roles`는 `{revision, roles}`의 각 역할을 배열로 받는다 (저장 형식은 17.15-1의 `SaveRoles`가 정한다. 상속 중인 역할을 바꾸지 않았으면 물려받는 목록 그대로 보내며 `SaveRoles`가 키를 쓰지 않는다). 사용량은 `GET /api/usage?by=model`(§17.11-5의 `by`에 `model`을 더한다)이며 행은 `{id: "<provider>/<model>"|"기록 전", responses, uncached, input, cached, output}`과 합계다 (`responses`는 `Model`이 있는 `model_response` event 수와 `Tried` 항목 수의 합이다. 최종 응답이 없는 요청은 `provider_tried` note의 항목만 세므로 중복이 없다. run 수가 아니므로 `runs` 열이 없다).

#### 17.15-6 Task (Goal `p2-model-chain`)

`p2-accounts`·`p2-briefer`가 끝난 뒤 등록한다 (`core/config`·`core/engine`·`core/agent`·`core/codex`·`cmd/theora` touches가 겹친다). 이 설계 PR은 §17 머리말의 순서 예외와 이 절만 고친다. §11·§16.3·§17.1·§17.5·§17.11·§17.13·§17.14의 문장은 아래 Task가 코드와 함께 고친다.

1. **`model-chain`** — 17.15-1(화면 제외), 17.15-2, 17.15-3, 17.15-4, 17.15-5의 log·`accounts.state`의 `cache_keys.model`. 완료 조건: `TestRolesListFormat`(object = 길이 1, 배열 순서 유지, 빈 배열·항목의 빈 provider·같은 (provider, model) 두 번은 설정 오류, claude가 섞인 목록은 통과), `TestRolesListInheritance`(키 없는 maestro는 implementer 목록 전체, object maestro는 첫 항목에서 키별로 받아 길이 1, 배열 maestro는 상속 없음. briefer ← maestro도 같다), `TestSaveRolesWritesList`(길이 1은 object, 2 이상은 배열, 키 없던 maestro가 implementer 목록과 같으면 쓰지 않음, 다른 키 원문 유지), `TestRoleContextTokensIsListMinimum`(grok 500,000과 카탈로그 872,000 → 500,000, INFO 항목별), `TestFileProviderFallsToNextModel`(A provider 계정 둘이 모두 소진 → 같은 요청이 B 항목으로 가고 본문의 model·effort·service_tier가 B의 값, `Response`의 `Provider`·`Model`·`Account`가 B), `TestFileProviderNextModelUsesAccountOrder`(B 모델에서 b1 소진 → b2), `TestFileProviderReturnsToFirstModel`(가짜 시계: `Until`이 지나면 다음 요청이 A, `Until`이 2시간 뒤여도 1시간 뒤에 A를 다시 시도하고 또 소진이면 B), `TestFileProviderRejectedAccountSkipsLaterModels`(luna@codex 400 거부 → 같은 요청이 luna@codex-2로 성공. codex·codex-2 모두 luna에서 거부 → sol 요청 없이 목록 끝), `TestFileProviderRejectedFallsToNextModel`(A not logged in → B. 모두 거부 → 마지막 거부. 모델 요청의 5xx와 `context_length_exceeded`는 다음 항목으로 넘기지 않음), `TestFileProviderDropsReasoningOnModelSwitch`(같은 계정에서 모델만 바뀌어도 reasoning item을 뺌. claude 대상 요청은 전환 여부와 관계없이 Responses reasoning만 빼고 Claude thinking은 남김. 전환되지 않은 codex·xai 요청은 자기 reasoning item을 그대로 보냄. `model` 없는 `cache_keys` 항목과 reasoning item이 있는 요청 → 뺌), `TestModelSwitchSkipsFirstInputInBudget`(agent: 직전 응답과 `Model` 또는 `Account`가 다르면 그 응답의 `Input − CachedInput`은 예산에 들지 않고 usage에는 듦), `TestAuthPauseWatchesListProviders`(engine: 목록 둘째 provider의 auth 파일 변경이 pause를 푼다), `TestRunStartsWithSecondProviderOnly`(첫 항목 provider의 자격 파일 없이 둘째 provider 자격만으로 시작하고 요청이 둘째로 감. 목록 provider 모두 없으면 지금 오류), `TestPriorTargetSwitchSkipsInputAcrossRuns`(fix round의 새 implement run 첫 응답이 앞 run의 마지막 응답과 모델이 다르면 입력 제외. `implementSpent`가 재시작 뒤 같은 제외를 재현해 한도가 줄지 않음), `TestTriedUsageCounted`(A의 SSE failed 응답(사용량 있음) → B 성공: `Response.Tried`에 A, run 사용량은 A+B, 예산은 B만, 대화에 A의 Items 없음. A failed → B HTTP 400, 그리고 A failed → 모두 소진의 `ErrAccountExhausted`: 오류와 함께 `Tried`가 오고 run 사용량에 A가 들며 `provider_tried` note 하나, `model_response` 없음. compaction 요청도 같다), `TestRequestEventOmitsFallback`(`model_request` event에 `Fallback` 없음, `model_response` event에 `Provider`·`Model`·`Account`). 테스트는 실제 provider 네트워크와 운영 `.theora/`를 쓰지 않는다. 변경 허용 경로: `core/codex/**`, `core/claude/**`, `core/config/**`, `core/agent/**`, `core/engine/**`, `cmd/theora/**`(console 정적 자원 제외), `core/policy/**`(패키지·cmd 상한을 넘을 때의 상한만), `docs/core/DESIGN.md`(§3.1·§7.6·§8.3·§10·§11·§16.3·§17.1·§17.2·§17.5·§17.11-6·§17.13·§17.14-2·§17.15만).
2. **`model-chain-console`** (선행 `model-chain`) — 17.15-5의 화면: Role·모델 카드 목록, `/api/settings`·`POST /settings/roles`의 배열, 항목 상태 배지, 사용량 `모델별` 탭과 `store.ModelUsage`, 로그 요약의 모델. 완료 조건: `TestConsoleSettingsRolesList`(GET의 `roles.<role>`은 배열, `roles_inherited`는 키 없는 역할만이고 같은 목록을 명시한 역할은 없음, POST 배열 저장이 17.15-1의 `SaveRoles` 규칙을 따름), `TestConsoleRoleEntryState`(`accounts.state`에서 소진·거부 배지와 가장 이른 until), `TestStoreModelUsage`(Provider·Model별 합과 `model_response`·`provider_tried` note의 `Tried` 포함, 세 값이 없는 event는 `기록 전`), `TestConsoleUsageByModel`(`/api/usage?by=model`의 `responses` 열과 합계), `TestConsoleLogShowsResponseModel`. 변경 허용 경로: `cmd/theora/**`, `core/store/**`(`ModelUsage` 읽기 쿼리만), `core/policy/**`(cmd 상한만), `docs/core/DESIGN.md`(§3.1·§17.11-2·§17.11-5·§17.15만).
- 운영 확인(Goal 뒤 운영 세션): 설정을 17.15-1의 예처럼 바꾸고 엔진을 다시 시작한 뒤 `role context window` INFO를 본다. 실제로 grok이 소진되면 `provider model switch` INFO, luna가 이어받은 run의 events(`Model`), 리셋 뒤 grok으로 돌아오는지를 이 절의 관측에 적는다.

### 17.16 provider 실패 뒤 같은 attempt를 잇는다

**관측 (2026-10-07, `p2-accounts-split/account-order`).** run 828(review r1)이 `review_rejected`, 이어진 run 829(implement r2)가 3.5분 뒤 `provider_unavailable`(`read stream frame`)로 끝났다. §4.4대로 attempt는 1로 남았지만 `fail`이 worktree와 작업 출력(§17.6)을 지웠고, 1분 backoff 뒤 run 830이 같은 base에서 prepare r1을 다시 열어 run 831이 implement r1부터 다시 했다 (8분). 그때 packet의 `# Previous attempt`에는 828의 summary·findings만 있고 salvage patch는 비어 있었다. 829가 저장한 `.theora/salvage/p2-accounts-split--account-order--a1.patch`(26 KiB, 7파일, r1 candidate와 r2의 일부 수정)는 `history`가 provider 실패 run을 통째로 건너뛰어(`readHistoryRun`) 쓰이지 않았다. 지금까지 provider 실패는 implement에서 4건(unavailable 2, rejected 2)이지만 §17.14·§17.15의 계정·모델 전환은 소진을 `provider_unavailable` backoff로 넘기므로 늘어난다. provider 실패는 Task 탓이 아닌데(§4.4) 그 attempt가 이미 한 일(candidate·round·대화·출력)을 버린다.

**규칙.**
1. **남긴다.** `provider_unavailable`·`provider_rejected`로 끝난 run의 `fail`은 `interrupted`처럼 Task worktree·브랜치·`.owner`와 attempt 작업 출력(§17.6-3)을 지우지 않는다. salvage patch는 지금처럼 쓴다 (아래 3의 fallback 입력). Task 상태(`ready`)·attempt·backoff·auth pause는 §4.4 그대로다.
2. **잇는다.** `ready` Task를 시작할 때(`start`, `canStart`가 참일 때만) 현재 attempt의 가장 최근 run(`stage=maestro` 제외)이 `provider_unavailable`·`provider_rejected`면 prepare 대신 §17.2의 복원과 재진입 표를 그대로 쓴다: 같은 attempt·round, implement면 복원한 대화로 새 implement run(`continued_from`, §17.2 예산 이월과 첫 응답 `Output`만 규칙), review면 review 재실행, capture·gate는 표대로. implement를 이어 열기 직전 §17.32-2의 head sync를 하고, 깨끗하면 base·candidate와 run의 `base_commit`을 갱신하며 `# Restart`에 sync 문장을 붙인다 (dirty·pending merge·충돌이면 이전 값과 편집을 유지하고 note에 outcome을 기록한다). §17.7-4(`answeredMerge`)에 이은 두 번째 비시작 시점 재진입이다. implement를 이을 때 RoundMessage 자리의 `# Restart` 본문은 "provider 요청이 실패해 run이 끝났다(<failure>). 마지막 기록 뒤의 tool 호출은 실행되지 않았을 수 있다. worktree는 그대로다. `git status`·`git diff`로 확인하고 계속하라."이다 (review-fix면 §17.2처럼 현재 findings 본문을 붙인다). §17.2의 순서 검사(`checkImplementOrder`)와 결과 읽기(`applyAttemptResult`)는 provider 실패로 닫힌 run을 `interrupted`로 닫힌 run과 같이 받는다: 판정 없이 끝난 review run은 앞 review의 findings와 implement의 dispositions를 바꾸지 않으므로, 다시 하는 review의 `# Prior findings`는 실패 전과 같다. 본 요청(`model_request`)이 하나도 없는 implement run(첫 요청 전 실패. §17.4의 delta 요청은 대화가 아니다)은 §17.2 표의 `model_request` 없음 행을 그대로 따른다: round 1은 packet을 다시 채워 처음부터, round ≥ 2는 그 round를 일으킨 gate·review를 다시 하고 이월 예산 없이 같은 round 번호로 implement를 연다. 잃는 것은 대화가 없는 run뿐이므로 이 경우만 "같은 대화"의 예외이며 새 규칙을 두지 않는다.
3. **잇지 못하면.** 복원 실패(§17.2의 사유)는 WARN(`task`·`attempt`·사유)을 남기고 같은 attempt의 prepare부터 한다. prepare는 남은 worktree를 §17.22-4대로 판정해 이어받을 수 있으면 그대로 쓰고(같은 번호라 옮기지 않는다. 대화는 새로 시작한다) 아니면 지운다. 이때 `history`는 provider 실패 run의 salvage patch를 쓴다: `interrupted`·`provider_unavailable`·`provider_rejected` run은 failure 종류·summary·gate 출력·findings를 바꾸지 않고, provider 실패 run의 `salvage_patch`만 그 앞의 값을 대신한다. 앞선 실패가 없으면 `# Previous attempt`의 Failure는 그 provider 실패 종류다 (salvage만 넘기기 위해서다. 다음 attempt로 세지 않는다).
4. **바뀌지 않는 것.** Maestro·release·brief run의 provider 실패 처리(§17.5·§17.9·§17.13), 시작 시 재개(§17.2. `running` Task만 본다). attempt를 소모하는 실패의 worktree는 §17.22-3부터 지우지 않고 다음 attempt가 이어받을지 판정한다 (병합 tree gate 실패는 §17.22-2로 같은 attempt를 잇는다). 이 절의 이어하기와 §17.22는 같은 복원 코드(§17.2)를 쓴다. `ready`로 worktree를 남긴 Task의 Goal이 닫히면 그 worktree는 `blocked` Task의 마지막 worktree(§4.3-2)처럼 남는다 (정리는 운영자 몫, 지금과 같다).

**Task (Goal `p2-provider-continue`, 하나 `provider-continue`).** §17.15(`p2-model-chain`)가 끝난 뒤 등록한다 (같은 `core/engine/`). 완료 조건: `TestE2EProviderFailureContinuesImplement`(implement r2 도중 scripted provider가 `provider_unavailable` → worktree·출력 유지, backoff 동안 run 없음, 뒤의 새 implement run이 같은 attempt·round 2·`continued_from`·복원 대화와 provider `# Restart` 본문·현재 findings로 시작하고 한도가 이월됨), `TestE2EProviderRejectedContinuesAfterAuth`(`provider_rejected` → auth 파일이 바뀐 뒤 같은 attempt를 잇는다), `TestProviderFailureInReviewRedoesReview`(r1 `changes_requested` → r2 implement → r2 review의 provider 실패 → 같은 candidate로 review만 다시, 그 packet의 `# Prior findings`가 r1 findings와 r2 dispositions)`, `TestProviderFailureBeforeFirstRequestFollowsTable`(round 2 implement가 첫 본 요청 전에 provider 실패 → 그 round를 일으킨 review를 다시 하고 round 2 implement를 이월 예산 없이 연다; round 1이면 packet을 다시 채워 처음부터), `TestProviderFailureFallbackCarriesSalvage`(worktree가 없어 복원 실패 → prepare, packet의 Failure·findings는 앞선 `review_rejected`의 것이고 salvage는 provider 실패 run의 것; 앞선 실패가 없으면 Failure가 `provider_unavailable`), `TestAttemptFailureStillRemovesTree`(`gate_failed`는 지금처럼 worktree·출력 삭제). 기존 restart 테스트는 그대로 통과해야 한다. 테스트는 실제 provider 네트워크와 운영 `.theora/`를 쓰지 않는다. 변경 허용 경로: `core/engine/**`, `core/policy/**`(engine 상한을 넘을 때의 상한만. 사용자 결정: 상한을 올리지 쪼개지 않는다), `docs/core/DESIGN.md`(§3.1, §4.3 attempt 실패 2, §4.4의 `provider_unavailable`·`provider_rejected` 항목, §7.6 예산 이월 문장, §17.2 원칙·재진입 표 아래 문장·바뀌지 않는 것, §17.6-3 출력 디렉터리 삭제 시점, §17.7-4(비시작 재진입이 merge 하나라는 전제가 있는 문장), §17.16만).

### 17.17 checkpoint 요약 요청의 출력 형식

**관측 (2026-10-07~08, implementer `grok-4.7` high).** grok-4.7의 compaction 7번 중 2번이 `compaction_failed`였다: `p2-accounts/account-failover` a1(run 814)과 `p2-accounts-split/limit-errors` a1(run 847). 둘 다 그 attempt의 첫 compaction이었고, 요약 요청(§17.4-2의 delta 요청: tools 없음, instructions 224자, 제거되는 items를 직렬화한 user message 하나)에 JSON 대신 작업을 이어 가는 문장으로 답했다 (run 847: "retry limit 문자열 단언은 없다. 429 한도 판정과 fallback을 구현한다. 먼저 오류 타입과 Limit hook부터 넣는다.", status `completed`). §17.4-2대로 파싱이 실패해 attempt를 하나씩 소모했다. 같은 모델의 나머지 5번은 성공했다. 요청이 출력 형식을 강제하지 않고, 입력이 "요약할 자료"가 아니라 "이어 갈 대화"처럼 보이기 때문이다. context window(500K, §17.1 표)는 알고 있었다.

**probe (2026-10-08, `NoRefresh` 임시 테스트, 증거 `.theora/review/compaction-format-probe.log`).** 같은 형태의 요청에 아래 `text.format`을 붙여 xAI `grok-4.7`(`https://api.x.ai/v1/responses`)과 Codex `gpt-6-luna`(`chatgpt.com/backend-api/codex/responses`)에 한 번씩 보냈다. 둘 다 status `completed`이고 다섯 키를 모두 가진 스키마대로의 JSON 객체 하나를 돌려줬다 (갱신 없는 필드는 `null`). Claude는 확인하지 않았다 (지금 Claude 역할이 없다).

**규칙.**
1. **출력 스키마.** `codex.Request`에 `OutputSchema json.RawMessage`를 더한다 (events의 `model_request`에는 그대로 남는다). 비어 있지 않으면 Responses 본문(§8.2, Codex·xAI 같다)에 `"text":{"format":{"type":"json_schema","name":"output","schema":<OutputSchema>,"strict":true}}`를 넣는다. 비어 있으면 본문은 지금과 같다 (`text` 키 없음). Claude 본문(§16.4)은 `OutputSchema`를 보내지 않는다 (아래 2만 적용된다).
2. **요약 요청.** §17.4-2의 delta 요청이 `OutputSchema`로 다음 스키마를 보낸다: `{"type":"object","additionalProperties":false,"required":["decisions","open_findings","blockers","remaining_work","notes"],"properties":{<다섯 키 각각>:{"type":["array","null"],"items":{"type":"string"}}}}`. instructions 코드 상수 `CheckpointInstructions`는 **바꾸지 않는다**: engine이 저장된 요청을 이 상수와의 완전 일치로 delta 요청으로 판별해 대화 복원(`core/engine/conversation_events.go`)과 예산 이월(`core/engine/restart_runs.go`)에서 뺀다. 상수를 바꾸면 갱신 전에 기록된 delta 요청이 작업 대화로 복원된다. 요약 자료라는 틀은 입력에만 둔다: user message는 직렬화한 items 앞에 머리 "# 요약할 기록
너는 대화 기록 요약기다. 아래는 제거되는 대화 기록이며 이어 갈 대화가 아니라 요약할 자료다. 작업을 이어 가지 말고 tool을 부르지 말고 instructions의 JSON 객체 하나만 출력하라.

"을 붙인다. 응답 파싱(§17.4-2: 모르는 필드·기계 필드 거부, `null`은 갱신 없음)과 실패 규칙(`compaction_failed`, 재시도 없음)은 그대로다.
3. **바뀌지 않는 것.** compaction 트리거·planner·보호 규칙·기계 필드·merge(§17.4), 일반 요청의 본문, 예산 규칙(§17.4 기록과 예산).

**Task (Goal `p2-compaction-format`, 하나 `checkpoint-format`).** §17 머리의 절 순서와 무관하게 지금 등록한다 (2026-10-08 사용자 결정: implementer `grok-4.7`의 `compaction_failed` 대응). touches가 겹치는 진행 중 Task가 끝난 뒤 engine이 시작한다. 완료 조건: `TestResponsesBodyOutputSchema`(Codex·xAI 본문: `OutputSchema`가 있으면 위 `text.format`이 그대로, 없으면 `text` 키 없음. 기존 `TestRequestBodyMatchesDesign`은 그대로 통과), `TestClaudeBodyOmitsOutputSchema`, `TestCheckpointRequestFormat`(요약 요청의 `OutputSchema`가 다섯 키 required·`additionalProperties:false`·`["array","null"]` 문자열 배열, instructions가 기존 `CheckpointInstructions` 그대로, user message가 머리로 시작), `TestCheckpointProseResponseFails`(스키마를 무시한 문장 응답 → `compaction_failed`, 지금 동작 유지). 테스트는 실제 provider 네트워크와 운영 `.theora/`를 쓰지 않는다. 변경 허용 경로: `core/codex/types.go`와 그 테스트, `core/claude/`의 테스트, `core/agent/compaction_run.go`·`core/agent/checkpoint.go`와 그 테스트.

### 17.18 Telegram은 Maestro가 넘긴 것만 묻는다

**관측 (2026-10-08 11:03, `p2-model-chain/model-chain-console` a2).** implementer가 needs_input("submit이 dispositions를 거절한다. 엔진이 기대하는 형식이 다른가")을 냈다. §17.11-4대로 Telegram이 질문을 바로 보냈고 같은 때 자동 Maestro run(976)이 시작했다. 사용자가 37초 뒤 답장("그건 나도 모르지")해 Task가 `ready`가 되었고, Maestro의 정답(`dispositions: []`, `core/agent/finish.go`의 `roundFindings`는 현재 round의 `# Findings`만 센다)은 `running -> ready` 전이 거부로 기록되지 않았다. 엔진 내부 형식처럼 Maestro(§17.5 Maestro 재량)가 답할 질문이 사람에게 먼저 갔다.

**사용자 결정 (2026-10-08).** 문제는 Maestro가 먼저 처리한다. Maestro가 풀지 못해 사람에게 넘긴 것만 사람에게 묻는다. 운영 세션이 있으면 그것도 먼저 보수적으로 정하고 결과를 보고한다 (운영 절차, 코드 밖).

**규칙.**
1. **넘김.** Task가 사람에게 넘어간 것은 그 Task의 blocked를 일으킨 run 뒤에 `escalate`로 끝난 Maestro run이 있거나, 그 run에 Maestro 한도 note(`{"maestro":"limit reached"}`, §17.5)가 있을 때다. blocked를 일으킨 run은 엔진이 한도 note를 붙이는 run과 같은 정의다(`core/engine/maestro.go`의 `maestroBlockingRun`: maestro가 아니고 failure가 있는 가장 최근 run, 단 `merged_gate_failed`인 내부 gate run이면 같은 attempt·round의 바깥 merge run). 엔진의 함수를 내보내 그대로 쓴다. `MaestroNotice.RunID`는 escalate한 Maestro run의 id이고 한도 note가 붙은 run의 id가 아니다. 뒤에 같은 Task가 새 run으로 다시 blocked되면 넘김은 그 run을 기준으로 다시 판정한다.
2. **Telegram 알림 표(§17.11-4)의 needs_input Task·그 밖의 blocked Task 두 행은 1이 참일 때만 보낸다.** 키와 본문 형식, ❓ 답장이 answer가 되는 것은 그대로다. Maestro escalate·한도·결정, Goal 완료, release 행은 바뀌지 않는다. Maestro가 `answer`로 푼 needs_input은 사람에게 묻지 않고 지금처럼 "🧭 Maestro 결정"만 보낸다. `retry`로 푼 Task는 Task 알림 없이 진행한다 (결정 알림은 `answer` 전용이다, §17.11-4).
3. **바뀌지 않는 것.** UI 받은편지함(§17.11)은 지금처럼 needs_input·blocked를 바로 보인다 (사람이 볼 때만 보는 화면이다). 연결 직후의 "기록만"(seed), 키 중복 방지, closed Goal 제외, `/status`, 브리핑(§17.13).

**Task (Goal `p2-telegram-handover`, 하나 `telegram-handover`).** §17 머리의 절 순서와 무관하게 지금 등록한다 (2026-10-08 사용자 결정). 완료 조건: `TestTelegramWaitsForMaestroHandover`(needs_input Task: Maestro run 없음 → 보내지 않음, Maestro가 `answer`로 끝남 → ❓ 없이 결정 알림만, `escalate`로 끝남 → ❓ 질문을 보내고 그 답장이 answer가 됨. 그 밖의 blocked Task: Maestro run 없음 → 보내지 않음, `retry` → 보내지 않음, `escalate` → ⛔), `TestTelegramSendsOnMaestroLimit`(한도 note가 있으면 넘긴 것으로 본다. `merged_gate_failed`면 note가 바깥 merge run에 있는 경우를 포함한다). 기존 Telegram 테스트 중 needs_input·blocked를 바로 보낸다고 단언하는 것은 Maestro escalate run을 만들고 단언하도록 고친다. 테스트는 실제 Telegram·provider 네트워크와 운영 `.theora/`를 쓰지 않는다. 변경 허용 경로: `cmd/theora/telegram_notices.go`와 `cmd/theora`의 Telegram 테스트, `core/engine/maestro.go`(`maestroBlockingRun`을 내보내는 것만)와 그 호출부, `core/store/maestro_status.go`와 그 테스트(넘김 판정에 필요한 조회만).

### 17.19 운영 후속 결함 (오류 분류, round 1 findings, 열린 run, changed_files)

**관측 (2026-10-07~08, 운영 세션).**
1. **일시적 과부하가 auth pause가 됐다.** 2026-10-07T17:15:17Z(10-08 02:15 KST) review run 890(`p2-accounts-split/account-client` a1 r1)의 마지막 응답이 SSE `response.failed`였다: `model_response` `{"Status":"failed","Error":"Our servers are currently overloaded. Please try again later.","ErrorCode":"server_is_overloaded","Usage":{"Input":0,"Output":0,"CachedInput":0}}` (`theora log p2-accounts-split/account-client`). §8.2대로 context 초과가 아닌 failed는 `provider_rejected`라 agent loop가 run을 그렇게 끝냈고(`core/agent/loop.go` `responseStatus`), engine `observedProvider`(`core/engine/provider.go`)가 auth pause(`run.state` auth_paused codex)를 걸어 새 attempt가 멈췄다. 운영 세션이 엔진을 다시 시작해 풀었다. 지금 코드에서는 `fileProvider`의 `accountOutcome`(`cmd/theora/account_switch.go`)도 같은 응답을 계정 `rejected`로 표시해 엔진 자식이 다시 시작할 때까지 그 계정을 쓰지 않는다.
2. **모델 미지원 400이 auth pause가 됐다.** 2026-10-07T11:18:31Z run 783의 HTTP 400 `{"detail":"The 'gpt-6-astra' model is not supported when using Codex with a ChatGPT account."}`(§17.14 관측, 플랜이 pro에서 free로 바뀜)가 `ErrProviderRejected` → `provider_rejected` → auth pause였다. token과 refresh는 유효했으므로 인증 문제가 아니다. auth pause는 auth 파일이 바뀌어야 풀리는데, 플랜이 돌아오는 것은 파일을 바꾸지 않는다.
3. **`status`의 예약 Goal.** `theora-briefer`가 `status`에 보인다는 보고를 74c2a5aa 기준으로 다시 봤다: `store.Goals`가 이 Goal을 빼고(`core/store/tasks.go`), 운영 바이너리의 `theora status`에 없으며 `theora status theora-briefer`는 `goal "theora-briefer" not found`다. `TestBriefGoalHiddenFromConsole`(`cmd/theora`)이 이미 단언한다. `theora usage`의 Goal별 표에는 §17.13대로 `theora-briefer` 행이 보인다 (보고된 것은 이것으로 본다). **바꾸지 않는다.**
4. **이전 attempt의 findings를 disposition 대상으로 오해했다.** 2026-10-08 `p2-model-chain/model-chain-console` a2 implement r1(run 975, `grok-4.7`)의 packet `# Previous attempt`에 a1의 `Last findings:` 목록이 있었다. implementer는 submit에 그 번호의 dispositions를 넣었고 `dispositions must cover every finding exactly once`로 네 번 거절된 뒤 needs_input을 냈다. `core/agent/finish.go`의 `roundFindings`는 현재 round message의 `# Findings`만 세므로 round 1(새 attempt 포함)의 dispositions는 `[]`여야 한다. 오류 문구도 원인을 말하지 않는다.
5. **열린 run이 위에 묻힌다.** 2026-10-08 11:25 콘솔 로그 탭에서 `model-chain-console`의 implement run 978(running)보다 이미 끝난 Maestro run 979가 아래에 있었다. 로그는 run id 순으로 section을 붙이고 맨 아래를 따라가므로(§17.11-2) 끝난 run이 화면 끝에 보여 Task가 멈춘 것처럼 보였다 (사용자가 멈춘 줄 알았다).
6. **`changed_files`가 `["",""]`.** 2026-10-07 `p2-accounts/account-failover` a1·a2의 첫 checkpoint는 파일을 바꾸기 전이라 `git status --porcelain`과 `git diff --stat <base>`가 둘 다 비었고, 기계 필드가 빈 문자열 두 개였다 (`core/agent/checkpoint_fields.go`는 두 출력을 그대로 담는다).

#### 17.19-1 provider 오류 분류 (`core/codex`, `fileProvider`)

1. **일시적 failed 응답은 5xx와 같다.** `Client`가 받은 SSE `response.failed`의 `error.code`가 `server_is_overloaded`(관측) 또는 `server_error`(Responses API의 서버 오류 code)면, §8.2의 408·5xx와 같은 재시도 루프로 같은 본문을 다시 보낸다 (2,4,8,16,32s, 최대 5회). 열린 스트림의 끊김 `ErrStreamBroken`도 이 루프를 공유하는 세 번째 경우이며, 부분 items·usage를 버리고 재시도 뒤에만 빈 `Response{}`와 `ErrProviderUnavailable`로 끝낸다 (§17.30). 한도에 닿으면 빈 `Response{}`와 `ErrProviderUnavailable`(오류 문구에 code와 scrub한 message)이다. 그 failed 응답은 `Status`·`Items`·`Usage` 모두 버린다 (관측 Usage 0. `Status`가 `failed`로 남으면 engine `observedProvider`가 오류와 별개로 auth pause를 건다). 그래서 agent loop는 `provider_unavailable`(§4.4 backoff, §17.16으로 같은 attempt를 잇는다)로 끝내고, engine은 auth pause를 걸지 않으며, `fileProvider`는 §17.14-2의 "그 밖의 오류"로 계정을 바꾸지 않고 상태도 쓰지 않은 채 그대로 돌려준다 (provider 장애는 계정을 바꿔도 낫지 않는다). 다른 code의 failed 응답은 지금 규칙 그대로다 (§8.2·§17.14-2).
2. **모델 미지원은 인증 실패가 아니다.** `codex`에 `type ErrModelUnsupported struct{ Status int; Body string }`를 두고 `Unwrap`은 `ErrProviderUnavailable`이다 (`ErrProviderRejected`가 아니다). `Client`의 HTTP 400 응답 본문에 `model is not supported`가 있으면 재시도 없이 이 오류다 (Body는 scrub한 본문. Claude의 `prompt is too long` 판정과 같은 자리). 다른 400·401·403·404는 지금처럼 `ErrProviderRejected`다.
3. **`fileProvider`.** `accountOutcome`은 `ErrModelUnsupported`를 그 계정의 **소진**으로 다룬다: `exhausted_until` = 지금 + 1시간(§17.14-2. §17.39-3 뒤로 `exhausted`는 모델 미지원에만 남는다), `accounts.state`의 `state` `exhausted`, `reason` `model_unsupported: <본문>`(§17.14-2의 200자 규칙). 상태가 계정 단위인 것(§17.15 결정 6: 플랜이 바뀌어 모델 권한을 잃은 계정은 다음 계정으로 넘긴다), 같은 요청을 다음 계정·다음 항목으로 보내는 것, 쓸 수 있는 계정이 없으면 가장 이른 `Until`의 `ErrAccountExhausted`(`provider_unavailable` backoff)인 것, 1시간 뒤 그 계정을 다시 시도하는 것은 §17.14-2·§17.15-3의 규칙이다. 표시할 때마다 WARN `provider model unsupported`(provider, account, model, 본문 첫 200자) 한 줄을 남긴다. 설정 화면 배지는 `한도 소진 · <until>까지`로 보인다 (알려진 차이. 사유는 `accounts.state`의 `reason`에 있다).
4. **결과.** auth pause(§4.4 `provider_rejected`)는 로그인 안 됨·refresh 실패·그 밖의 400·401·403·404·다른 code의 failed 응답에만 남는다. 모델 이름 오타처럼 설정이 틀린 경우도 이제 auth pause가 아니라 1시간 간격의 재시도·backoff와 WARN이 된다 (설정을 고치고 엔진을 다시 시작하는 것은 같다).

#### 17.19-2 round 1 findings (`core/agent`, `roles/implementer`)

1. **packet.** `# Previous attempt`의 `Last findings:` 줄을 `Last findings (reference only; not findings of this round. If this round's RoundMessage has no "# Findings" section, submit.dispositions is []):`로 바꾼다. 목록 형식(`n. <json>`)은 그대로다.
2. **submit 검증.** `validateSubmit`에서 현재 round message에 `# Findings`가 없는데(`roundFindings`가 빈 목록) dispositions가 있으면 오류 문구를 `this round has no "# Findings" section; submit dispositions as []`로 한다. 판정 규칙(findings 없는 round는 빈 dispositions만 받음, findings가 있으면 번호마다 하나)은 그대로다.
3. **역할 계약.** `roles/implementer/agent.md`의 Previous attempt 문단에 "Previous attempt findings are context, not findings of this round; a round whose RoundMessage has no `# Findings` section takes `dispositions: []`; landing fix Tasks can have findings in round 1 of every attempt."를 더한다.

#### 17.19-3 열린 run (`/api/log`, 콘솔 로그 탭)

1. **API.** `GET /api/log`(§17.11-5)의 run 행에 `open`(bool, run status가 `running`)을 더한다. 행 순서는 열린 run을 맨 뒤로 둔다: 닫힌 run을 id 순으로, 그 뒤 열린 run을 id 순으로. `after`·`attempt`·`run` 인자, `header`, event 요약, 원본 `/log` 텍스트와 `theora log`는 바꾸지 않는다.
2. **화면.** 로그 탭은 받은 행마다 그 run의 section을 (이미 있어도) 로그 상자 끝으로 옮겨 붙여 DOM 순서가 API 순서를 따르게 하고, `open`이면 section에 class `run-open`을 둔다 (아니면 뗀다). `run-open`의 머리줄은 accent 색 왼쪽 막대와 굵은 글씨로 구분한다. 그래서 진행 중인 run이 맨 아래(로그가 따라 내려가는 자리)에 강조되어 보이고, 끝나면 강조가 빠지고 다음 갱신에서 닫힌 run의 id 순서 자리로 옮겨진다. 개요 탭의 run 표는 그대로다.

#### 17.19-4 `changed_files` (`core/agent` checkpoint 기계 필드)

`checkpointMechanical`은 `git status --porcelain`과 `git diff --stat <base>` 출력이 **둘 다** 비면 `changed_files`를 빈 배열 `[]`로 둔다. 하나라도 있으면 지금처럼 두 출력을 그 순서로 담는다 (`["", "<stat>"]`처럼 빈 쪽도 자리를 지킨다).

#### 17.19-5 Task (Goal `p2-followup-fixes`)

§17 머리의 절 순서와 무관하게 지금 등록한다 (2026-10-08 사용자 결정). 세 Task는 코드 파일이 겹치지 않지만 `core/policy` 상한과 `docs/core/DESIGN.md`를 고칠 수 있으므로 touches에 둘을 함께 두어 차례로 진행한다. touches는 각 Task의 변경 허용 경로(테스트 포함)를 모두 적는다. 테스트는 실제 provider 네트워크와 운영 `.theora/`를 쓰지 않는다. JS 실행 테스트(Node)는 쓰지 않는다 (2026-10-08 사용자 결정): 콘솔은 httptest의 API 응답과 제공되는 정적 자원의 내용으로 단언한다.

1. **`provider-errors`** — 17.19-1. 완료 조건: `TestOverloadedFailedStreamRetries`(codex: 첫 응답 SSE failed `server_is_overloaded` → 같은 본문을 다시 보내 두 번째 completed가 돌아옴. 여섯 번 모두 failed `server_is_overloaded` 또는 `server_error` → 빈 `Response`(Status 빈 값)와 `errors.Is(err, ErrProviderUnavailable)`이고 `ErrProviderRejected` 아님. 다른 code의 failed는 재시도 없이 응답 그대로), `TestModelUnsupportedIsNotRejected`(codex: 400 본문 `{"detail":"The 'm' model is not supported when using Codex with a ChatGPT account."}` → `ErrModelUnsupported`, `errors.Is(err, ErrProviderUnavailable)`, `ErrProviderRejected` 아님, 재시도 없음. 다른 400 → `ErrProviderRejected`), `TestFileProviderModelUnsupportedSwitches`(A 계정 모델 미지원 → 같은 요청이 B 계정으로 성공, `accounts.state`의 A가 `exhausted`·until 1시간 뒤·reason이 `model_unsupported:`로 시작, WARN 한 줄. 계정이 하나면 `ErrAccountExhausted`, 가짜 시계로 1시간 뒤 다시 A를 시도. 과부하로 끝난 `ErrProviderUnavailable`은 계정을 바꾸지 않고 상태도 쓰지 않음), `TestEngineTransientProviderErrorsDoNotPauseAuth`(engine: scripted provider의 `ErrModelUnsupported`와 과부하 `ErrProviderUnavailable` → backoff가 걸리고 auth pause·`run.state` auth_paused 없음. 다른 code의 failed 응답과 `ErrProviderRejected`는 지금처럼 auth pause). 기존 테스트는 그대로 통과해야 한다. 변경 허용 경로: `core/codex/**`, `cmd/theora/account_switch.go`와 `cmd/theora`의 account 테스트(`account_*_test.go`), `core/engine/provider_errors_test.go`(새 파일), `core/policy/**`(상한만. 사용자 결정: 상한을 올리지 쪼개지 않는다), `docs/core/DESIGN.md`(§4.4의 `provider_rejected` 항목, §7 loop 의사코드의 failed 줄, §8.2의 SSE·재시도 문단, §16.4의 HTTP 오류 분류 문장, §17.14-2의 거부 항목, §17.19만).
2. **`agent-packet`** — 17.19-2, 17.19-4. 완료 조건: `TestPreviousFindingsAreReference`(packet의 `# Previous attempt`가 새 `Last findings (reference only; …):` 줄과 번호 목록을 담음), `TestSubmitWithoutRoundFindingsTakesEmptyDispositions`(`# Findings` 없는 round 1 message: dispositions `[]`는 통과, 하나라도 있으면 새 오류 문구. findings가 있는 round의 규칙은 그대로), `TestCheckpointChangedFilesEmpty`(변경 없는 worktree → `changed_files` `[]`. 커밋만 있고 status가 빈 worktree → 두 자리 `["", "<stat>"]`), `roles/implementer/agent.md`의 새 문장. 변경 허용 경로: `core/agent/packet.go`·`core/agent/finish.go`·`core/agent/checkpoint_fields.go`, 테스트 `core/agent/packet_test.go`·`core/agent/finish_test.go`(새 파일)·`core/agent/checkpoint_fields_test.go`(새 파일)·`core/agent/compaction_run_test.go`(`changed_files` 단언), `roles/implementer/agent.md`, `core/policy/**`(상한만), `docs/core/DESIGN.md`(§7.7 packet 목록의 Previous attempt 줄, §17.4 기계 생성 `changed_files` 문장, §17.19만).
3. **`console-open-run`** — 17.19-3. 완료 조건: `TestConsoleLogOpenRunLast`(httptest: running implement run과 그 뒤 id의 끝난 maestro run → 응답 순서가 maestro, implement이고 implement만 `open: true`. 둘 다 끝나면 id 순. `after` 인자가 있어도 같은 순서), `TestConsoleLogOpenRunAssets`(제공되는 `/static/console.js`가 `run-open` class와 `open` 필드를 쓰고 section을 다시 붙이며, `/static/console.css`에 `.run-open` 규칙이 있음). 기존 `/api/log` 테스트는 순서·필드 추가에 맞춰 고친 뒤 통과. 변경 허용 경로: `cmd/theora/console_log.go`, `/api/log`를 단언하는 테스트 `cmd/theora/console_log_test.go`·`console_test.go`·`console_models_test.go`, `cmd/theora/console/console.js`·`console.css`, `core/policy/**`(상한만), `docs/core/DESIGN.md`(§17.11-2 로그 탭 문장, §17.11-5 `/api/log` 행, §17.19만).

- 운영 확인(Goal 뒤 운영 세션): 콘솔 로그 탭에서 진행 중 run이 맨 아래에 강조되는지 실제 DB로 본다. 과부하·모델 미지원을 다시 만나면 `provider_unavailable` backoff와 WARN·`accounts.state` 사유를 이 절의 관측에 적는다.

### 17.20 콘솔 결함 (받은편지함, 완료 Task 상세, `/usage`, 토큰 만료 표시, 문구, 예약 Goal 사용량)

**관측 (2026-10-08, 운영 세션의 콘솔 확인).** 실제 DB와 UI 바이너리 5c5e37dd로 확인했다 (근거 `.theora/evidence/console-20261008/README.md`와 스크린샷).
1. **받은편지함이 끝난 일을 계속 보인다.** `/api/snapshot`의 `inbox` 다섯 행이 모두 이미 done인 Task였다: Maestro `escalate` 넷(`p2-accounts-split/account-view` run 936, `p2-console/console-write` 763, `p2-console/quota-source` 727, `p2-release/release-status` 700)과 2026-10-06의 "🧭 Maestro 결정" 하나(`p2-request-refs/events-compact` 603). "알림 5"도 이 개수다. `consoleMaestroInbox`(`cmd/theora/console_snapshot.go`)는 `store.MaestroNotices`(Task마다 가장 최근 Maestro run 하나)를 Task 상태와 무관하게 넣는다. Telegram `/status`의 "받은편지함 n개"(같은 `consoleSnapshot`)와 브리핑 packet의 Inbox(`core/engine/brief_packet.go`, 같은 목록을 따로 만든다)도 같은 행을 센다.
2. **끝난 Task의 로그를 열 수 없다.** 완료 표에서 Task id 버튼만 `data-task`를 가져 상세가 열리고, 행의 다른 칸을 누르면 아무 일도 없다 (보드 행은 `tr[data-task]`라 어디를 눌러도 열린다). `/task/<goal>/<task>` 주소는 404다 (`uiKnownPath`에 없다). 상세 패널·`/api/task`·`/api/log`는 done Task도 연다 (확인: `p2-followup-fixes/provider-errors`의 run 1020부터).
3. **`GET /usage`가 텍스트다.** 사이드바의 사용량은 `/usage-view`이고 `/usage`는 §16.1의 텍스트(`theora usage`와 같음)라, 주소창에 `/usage`를 치면 콘솔 대신 평문 표가 나온다.
4. **claude 계정 카드가 지난 시각의 "토큰 만료"와 "● 연결됨"을 같이 보인다.** `expires_at`은 access token의 만료다. auth 파일은 refresh token이 있어야 유효하므로(`codex.LoadAuth`) 연결된 계정은 다음 요청 때 갱신되지만, 화면은 만료된 계정처럼 읽힌다.
5. **문구.** 상속 표시가 `"<role>을 따름"`이라 `maestro을 따름`·`reviewer을 따름`이 된다 (`views.js` `roleCards`, `console.js` `rolesDirty`).
6. **사용량 Goal별의 예약 Goal.** brief run이 하나도 없는데도 `theora-briefer` 행(모두 0)이 보인다. `store.Usage`가 `goals` LEFT JOIN `runs`라 run 없는 Goal도 행이 된다.

#### 17.20-1 받은편지함의 Maestro 행

1. **넘김 판정을 한 곳에 둔다.** `core/engine`에 `func TaskHandedOver(ctx context.Context, s *store.Store, task graph.Task) (bool, error)`를 둔다: `task.Status`가 `blocked`이고 `BlockedReason`이 `closed: `로 시작하지 않으며, `s.MaestroHandedOver(ctx, MaestroBlockingRun(runs))`(runs는 `s.Runs(ctx, ref, nil)`)가 참이면 참이다. 쓰는 것은 `task`의 `GoalID`·`ID`·`Status`·`BlockedReason`뿐이다. §17.18-1의 넘김 정의 그대로이며 Telegram의 `telegramTaskNotices`도 이 함수를 쓰도록 바꾼다 (동작은 같다. closed Goal 판정은 호출부에 남는다).
2. **콘솔 받은편지함.** Maestro `escalate`·한도 행(`kind` `maestro`)은 그 Task가 `TaskHandedOver`일 때만 넣는다. "🧭 Maestro 결정" 행(`kind` `decision`, `answer`)은 그 Task가 `done`이 아닐 때만 넣는다. 그래서 사람이 답했거나(`answer` → `ready`), 재시도됐거나(`retry`), 끝났거나(`done`), 같은 Task가 새 run으로 다시 blocked되어 아직 Maestro가 보지 않은 escalate는 빠진다. 행의 필드·문구·순서와 Task 행(needs_input·blocked는 바로 보인다, §17.18-3), closed Goal 제외, release·auth_paused·push_failed 행은 그대로다. 알림 종의 개수와 Telegram `/status`의 "받은편지함 n개"는 `consoleSnapshot`을 쓰므로 같이 맞는다.
3. **브리핑 packet.** `briefStatus`(packet `# Snapshot`)의 Inbox에 넣는 Maestro 줄도 2와 같은 규칙을 따른다 (`answer`는 done이 아닐 때, `escalate`·한도는 `TaskHandedOver`일 때). 줄 형식은 그대로다.
4. **바뀌지 않는 것.** `store.MaestroNotices`(Task마다 가장 최근 Maestro run 하나. Telegram 키와 `theora status`가 쓴다), Telegram 알림(키로 한 번 보내는 사건 알림이고 보낸 것을 지우지 않는다. Maestro escalate·한도·결정 알림은 지금처럼 run이 끝날 때 보낸다), `theora status`의 `MAESTRO` 절(Task별 마지막 Maestro 결과의 기록이다).

#### 17.20-2 완료 Task의 상세와 주소

1. **완료 표의 행.** `doneTable`의 행을 보드 행과 같이 `<tr data-task="<goal>/<task>" tabindex="0" role="button">`로 둔다. 행 어디를 누르거나 Enter를 누르면 상세(로그·개요)가 열린다 (기존 click·keydown 처리가 `[data-task]`·`tr[data-task]`를 본다). Task id 버튼과 선행·후행 링크는 그대로다.
2. **Task 주소.** `GET /task/<goal>/<task>`(두 이름이 `taskReference`로 유효할 때)는 `index.html`을 준다 (`consolePage`). 이름이 틀리거나 마디 수가 다르면 404, GET이 아니면 405(`Allow: GET`)다. 두 마디인 쓰기 경로(`/task/answer`·`/task/tell`·`/task/retry`)와는 마디 수로 갈린다.
3. **화면.** 경로가 `/task/`로 시작하면 화면은 Task 보드이고, 첫 갱신 뒤 그 Task의 상세를 연다 (done Task도 같다). 상세를 열면 `history.replaceState`로 주소를 `/task/<goal>/<task>`로 바꾸고, 닫으면 처음 화면의 경로(처음이 `/task/…`였으면 `/tasks`)로 되돌린다. 화면은 다시 그리지 않으며 주소를 다시 열면 보드와 그 상세가 뜬다.

#### 17.20-3 `/usage`

`GET /usage`(goal 없음)는 요청의 `Accept` 헤더에 `text/html`이 있으면 `index.html`(사용량 화면)을, 없으면 지금처럼 `theora usage`와 같은 텍스트를 준다. 두 응답 모두 `Vary: Accept`를 붙인다. 브라우저 주소창은 `text/html`을 보내고 `curl`·`fetch`의 기본값(`*/*`)은 텍스트를 받는다. `/usage/<goal>`·`/status`·`/log`·`/run`은 그대로 텍스트다 (§16.1). 사이드바의 사용량 링크는 `/usage`로 바꾸고, `/usage-view`는 같은 화면을 주는 경로로 남는다. `console.js`는 두 경로를 모두 사용량 화면으로 고른다.

#### 17.20-4 토큰 만료 표시

설정 → Provider 계정 카드의 `토큰 만료 <시각>` 줄은, `expires_at`이 지났으면 `토큰 만료됨 · 다음 사용 때 갱신 (<시각>)`으로 보인다 (warning class 없음). 연결된 auth 파일에는 refresh token이 있으므로 다음 요청이 갱신한다. 갱신이 실패하면 지금처럼 `accounts.state`가 `rejected`가 되어 `거부됨` 배지가 보인다 (§17.14-2). 0 시각(`0001-…`)은 만료로 보지 않는다. 지나지 않았으면 지금 줄 그대로다. 한도 카드(`quotaDetails`)는 토큰 만료를 보이지 않으므로 바뀌지 않는다.

#### 17.20-5 상속 문구

상속 중인 역할 표시는 `<물려준 역할> 설정을 따름`이다 (`views.js` `roleCards`와 `console.js` `rolesDirty` 둘 다. 영어 역할 이름 뒤 조사를 고르지 않도록 "설정"을 붙인다). §17.15-5의 문장도 같이 고친다.

#### 17.20-6 사용량의 예약 Goal

`store.Usage(ctx, "")`(Goal별)는 run이 하나도 없는 `theora-briefer`·`theora-babysitter` 행을 뺀다 (`HAVING g.id NOT IN ('theora-briefer','theora-babysitter') OR COUNT(r.id)>0`). brief·watch run이 있으면 §17.13·§17.28대로 해당 행이 보인다 (실제 사용량이며 역할별 `brief`·`watch`와 합계가 맞는다). `theora usage`, `/usage` 텍스트, `/api/usage?by=goal`이 모두 이 함수라 같이 바뀐다. `theora usage theora-briefer`·`theora usage theora-babysitter`(Task별)와 다른 Goal의 0 행은 그대로다.

#### 17.20-7 Task (Goal `p2-console-fixes`)

§17 머리의 절 순서와 무관하게 지금 등록한다 (2026-10-08 사용자 결정). 두 Task는 `cmd/theora/`·`core/policy/`·`docs/core/DESIGN.md`가 겹치므로 touches로 차례로 진행한다. touches는 각 Task의 변경 허용 경로(테스트 포함)를 모두 적는다. 테스트는 실제 provider·Telegram 네트워크와 운영 `.theora/`를 쓰지 않는다. JS 실행 테스트(Node·브라우저)는 쓰지 않는다 (2026-10-08 사용자 결정): httptest의 API 응답과 제공되는 정적 자원의 내용으로 단언한다.

1. **`console-inbox`** — 17.20-1. 완료 조건: `TestTaskHandedOver`(core/engine: blocked Task에 실패한 implement run 뒤 `escalate`로 끝난 Maestro run → 참. escalate가 blocked를 일으킨 run보다 앞이면 거짓. blocked가 아님·`closed: `·run 없음 → 거짓. blocking run의 한도 note → 참이고 `merged_gate_failed` gate run이면 바깥 merge run의 note → 참), `TestConsoleInboxDropsResolvedMaestro`(httptest `/api/snapshot`: needs_input Task + 실패한 implement run + escalate → `needs_input`과 `maestro` 두 행. answer로 `ready`가 되면 `maestro` 행 없음. 다시 needs_input으로 blocked되고 Maestro run이 아직 없으면 `needs_input` 행만. 한도 note → `maestro` 행 "limit reached". needs_input에 대한 Maestro `answer` → `decision` 행이 Task가 done이 아닐 동안만. done Task의 escalate·결정 → 행 없음. `inbox` 길이로 단언), `TestBriefInboxDropsResolvedMaestro`(core/engine 브리핑 packet의 Inbox: done Task의 escalate·answer 줄 없음, 넘겨진 blocked Task의 escalate 줄 있음). 기존 `TestConsoleSnapshotInboxKinds`는 Maestro run 앞에 실패한 implement run을 두도록 고친 뒤 통과. Telegram 테스트는 그대로 통과. 변경 허용 경로: `core/engine/maestro.go`(`TaskHandedOver` 추가만), `core/engine/brief_packet.go`, 테스트 `core/engine/maestro_inbox_test.go`(새 파일)·`core/engine/brief_packet_test.go`, `cmd/theora/console_snapshot.go`·`cmd/theora/telegram_notices.go`(`TaskHandedOver`를 쓰는 것만), 테스트 `cmd/theora/console_snapshot_test.go`·`cmd/theora/console_inbox_test.go`(새 파일), `core/policy/**`(상한만. 사용자 결정: 상한을 올리지 쪼개지 않는다), `docs/core/DESIGN.md`(§17.11-2 받은편지함 문단, §17.13 packet 줄, §17.20만).
2. **`console-pages`** — 17.20-2~6. 완료 조건: `TestConsoleTaskAddress`(httptest: `GET /task/g/t` → 200 `index.html`, CSP·`no-store`. `/task/g`·`/task/g/t/x`·`taskReference`가 거부하는 이름 → 404. `POST /task/g/t` → 405 `Allow: GET`. `/task/answer` GET은 지금처럼 405 `Allow: POST`. 제공되는 `/static/console.js`가 `/task/` 경로를 보드로 고르고 `history.replaceState`를 쓰며, `/static/views.js`의 `doneTable` 행이 `data-task`·`tabindex="0"`·`role="button"`을 가짐), `TestUIUsageAcceptsHTML`(`GET /usage`에 `Accept: text/html,…` → `index.html`, 없거나 `*/*` → `usageOutput`과 같은 텍스트, 둘 다 `Vary: Accept`. `/usage/g`는 `text/html`이어도 텍스트. `index.html` 사이드바가 `href="/usage"`, `/usage-view`는 200 `index.html`, `console.js`가 두 경로를 usage로 고름), `TestConsoleAccountTokenExpiry`(제공되는 `views.js`의 `accountRow`가 지난 `expires_at`에 `다음 사용 때 갱신`을 쓰고 `0001` 시각을 만료로 보지 않음), `TestConsoleRoleInheritedText`(`views.js`·`console.js`에 `설정을 따름`이 있고 `'을 따름'` 문자열이 없음), `TestUsageHidesIdleBriefGoal`(core/store: brief run 없음 → Goal별에 `theora-briefer` 행 없음, brief run 하나 → 행 있음, `Usage(ctx, "theora-briefer")`는 그대로). 기존 테스트 중 0인 `theora-briefer` 행이나 `을 따름`·`토큰 만료 ${esc(stamp(a.expires_at))}` 문자열을 단언하는 것은 새 규칙에 맞춰 고친 뒤 통과. 변경 허용 경로: `cmd/theora/console_api.go`·`cmd/theora/ui.go`, `cmd/theora/console/index.html`·`console.js`·`views.js`, 테스트 `cmd/theora/console_test.go`·`console_view_test.go`·`console_models_test.go`·`console_account_test.go`·`ui_test.go`·`output_test.go`·`console_pages_test.go`(새 파일), `core/store/runs.go`(`Usage`의 Goal별 쿼리만)와 테스트 `core/store/runs_test.go`·`core/store/briefings_test.go`, `core/policy/**`(상한만), `docs/core/DESIGN.md`(§16.1의 `/usage` 줄, §17.11-2의 경로 문단, §17.13의 사용량 문장, §17.15-5의 상속 문장, §17.20만).

- 운영 확인(Goal 뒤 운영 세션): 실제 DB로 받은편지함이 넘겨진 blocked Task만 보이는지, 완료 행과 `/task/<goal>/<task>`로 끝난 Task의 로그가 열리는지, 주소창의 `/usage`가 콘솔인지, claude 계정 카드의 문구를 본다. §17.19의 열린 run 강조도 실행 중 Task가 있을 때 같이 본다.

### 17.21 release 진행 표시

> p2-goal-branch로 대체됨: [설계 정본](../design/p2-goal-branch.md) §8. 현재 표시는 Goal 카드의 착륙 단계(sync·gate·review·merge)와 PR·issue 링크다 (헤더 release 칩 없음). status의 RELEASE는 LANDING(착륙 중·대기 Goal과 단계)으로 바뀌며 Telegram은 gate note 뒤 `land-start:<run id>`로 시작을 한 번, 닫힌 run의 `land:<run id>`로 착륙·같은 Goal fix/sync Task 추가·수정 한도·실패를 알린다 (interrupted는 보내지 않는다). 아래 release 표시 문장은 이력이다.

**관측 (2026-10-08, 첫 실제 release).** `project.release_branch: "main"`으로 처음 돈 release run 1047(PR #511, `core/p2` → `main`, Task `p2-console-fixes/console-pages`에 매달림)은 08:21에 시작해 08:33에도 reviewer 루프를 돌고 있었다 (14,209줄 diff, compaction 한 번). 그동안 사용자가 볼 수 있던 것:
1. **콘솔.** 기본 화면인 Task 보드는 `Running 0`이고 위쪽 카운터에도 release가 없다. release를 보이는 곳은 프로젝트 화면 맨 아래 카드(`releaseCard`) 하나이며 거기도 `running` 배지 한 개다: 어느 단계인지(push·gate·PR·리뷰·코멘트·병합), 얼마나 됐는지, 로그가 어디 있는지 없다. release run의 로그는 그 Task(`/task/p2-console-fixes/console-pages`)의 상세에 이미 나오지만(`/api/log`가 run 1047 `release-r1 [running]`을 준다) 그리로 가는 길이 없다. 받은편지함은 끝난 뒤의 `fix_goal`·`head_moved`·`fix_limit`·실패만 받는다 (§17.11-2. 사람이 할 일이 있을 때만이라 맞다).
2. **`theora status`.** `RELEASE` 절이 `PR #511 <url>  running  <started_at>` 한 줄이다. 단계가 없다.
3. **Telegram.** `release:<run id>`는 닫힌 release run만 보낸다 (§17.11-4). 시작은 알리지 않고, 끝 메시지도 `PR #511 <url>  merged <commit>  <시각>`처럼 상태 표시 줄 그대로다.

그래서 사용자는 GitHub에서 PR이 열린 것을 본 것 말고는 release가 돌고 있는지 알 수 없었다 (사용자: "github에 가지 않고서는 되고있는지 아닌지 알 수가 없어").

**변경.** 엔진이 release의 단계 경계를 run의 event로 남기고, 콘솔은 모든 화면의 위쪽 막대에 release 칩을 보이며, 프로젝트 화면의 카드는 단계 표로 바꾼다. Telegram은 시작을 한 번 알리고 끝 메시지를 결과별 문장으로 바꾼다. `theora status`의 줄에 단계를 더한다. store schema·release 절차(§17.9의 0~7)·결과 JSON은 바꾸지 않는다.

#### 17.21-1 단계 event (`core/engine`)

release run은 각 단계를 시작하기 직전에 같은 run에 `note` event `{"release_step":"<step>"}`를 남긴다 (`AppendEvent`. 실패하면 그 오류가 release run의 오류다). 단계와 위치(§17.9 절차 번호):

| step | 위치 |
| --- | --- |
| `push` | 0의 `releasePublish` 직전 (push·fetch·조상 검사) |
| `gate` | 1의 `releaseGate` 직전 (`nothing_to_release`면 여기 오지 않는다) |
| `pr` | 2의 `releasePR` 직전 |
| `review` | 3의 `releaseReview` 안, gate가 통과했을 때 reviewer 루프 직전 (gate 실패면 review가 없으므로 남지 않는다) |
| `comment` | 5의 `CommentPR` 직전 (`releaseFinish` 처음. 6의 fix Goal 등록도 이 단계다) |
| `merge` | 7의 `releaseMerge` 처음 (`pass`일 때만) |

note는 실제로 시작한 단계만 기록한다. 다른 note 읽기(`reset.go`·`restart_order.go`·`merge_answer.go`·브리핑 로그)는 모르는 키를 무시하므로 바뀌지 않는다.

#### 17.21-2 콘솔 snapshot의 `release`

`consoleRelease`(`cmd/theora/console_snapshot.go`)가 지금 행(`run`·`pr`·`url`·`state`·`detail`·`at`·`text`)에 더한다:
- `steps`: 그 run의 `release_step` note 값들 (event 순서, 중복 없음). `step`: 그중 마지막 (없으면 `""`).
- `started_at`(run의 `started_at`), `finished_at`(running이면 `null`), `goal`·`task`(run이 매달린 Task. 로그 링크용).
- `fix_status`: 결과에 `fix_goal`이 있으면 그 Goal의 `graph.GoalStatus`, 없으면 `""`.
- `state`: 지금 값(`running`·`merged`·`fix_goal`·`failed`·`head_moved`·`fix_limit`·`nothing_to_release`)에 `interrupted`를 더한다. 지금은 interrupted run이 `failure=interrupted`라 `consoleRelease`가 `state=failed`로 만든다. run status가 `interrupted`인지를 일반 failure보다 먼저 판정해 `state=interrupted`(`detail` 빈 값)로 바꾼다 (`releaseOutcome`의 문자열은 그대로 `interrupted`).
- `text`: running이면 `PR #<n> <url>  running <step>` (step이 비면 `running`). 나머지는 그대로. Telegram `/status`의 "마지막 release 한 줄"(§17.11-4)이 이 `text`라 같이 바뀐다.

steps를 읽는 함수 하나를 snapshot·`theora status`·Telegram이 같이 쓴다.

#### 17.21-3 콘솔 화면

**위쪽 막대의 release 칩 (모든 화면).** 엔진 상태(`#engine`) 앞에 칩 자리 `id="release-chip"`. 보이는 조건: `release.state`가 `running`이거나, `fix_status`가 `open`·`blocked`이거나, `finished_at`이 24시간 안이다. 그 밖(또는 `release`가 null)이면 비운다. 문구는 아래 표이며 `<n>`은 PR 번호(없으면 `#<n>` 생략), `<경과>`는 `started_at`부터 지금까지(60분 미만은 `m분`, 이상은 `h시간 m분`), `<시각>`은 `relative(finished_at)`다. 칩을 누르면 프로젝트 화면의 release 카드(`/projects#release`)로 간다. 카드는 snapshot을 받은 뒤 그려지므로, 화면을 그린 직후 `location.hash`가 `#release`이고 카드가 있으면 `scrollIntoView`한다 (처음 그릴 때 한 번. 이미 프로젝트 화면이면 칩 클릭이 바로 스크롤한다).

| state | 칩 문구 | 색 |
| --- | --- | --- |
| `running` | `Release #<n> · <단계 이름> · <경과>` | accent, 앞의 점이 깜빡임 (`prefers-reduced-motion: reduce`면 깜빡이지 않는다) |
| `fix_goal`, fix_status `open`·`blocked` | `Release #<n> · 수정 중 <fix goal id>` | accent (blocked면 warning) |
| `fix_goal`, 그 밖 | `Release #<n> · 수정 끝, 다시 release 대기 · <시각>` | 보통 |
| `merged` | `Release #<n> · <release 브랜치>에 병합됨 · <시각>` | success |
| `head_moved` | `Release #<n> · head가 바뀌어 다음 release가 다시 리뷰 · <시각>` | 보통 |
| `fix_limit` | `Release #<n> · 수정 한도 — 확인 필요 · <시각>` | warning |
| `nothing_to_release` | 칩 없음 (§17.26-1). 프로젝트 카드 문구는 `Release · 보낼 변경 없음 · <시각>` | 보통 |
| `failed` | `Release #<n> · 실패 <detail> · <시각>` | warning |
| `interrupted` | `Release #<n> · 중단됨, 엔진 재시작 때 다시 함 · <시각>` | 보통 |

단계 이름: `push` 브랜치 올리는 중, `gate` gate 검사 중, `pr` PR 준비 중, `review` 리뷰 중, `comment` 리뷰 결과 기록 중, `merge` 병합 중, `""` 시작 중. 칩은 snapshot 갱신마다 다시 그리고, running이면 경과를 위해 60초마다도 다시 그린다 (snapshot을 다시 받지 않는다).

**프로젝트 화면의 release 카드.** `releaseCard`를 바꾼다. 카드는 `id="release"`. 제목 `Release #<n>`과 `<통합 브랜치> → <release 브랜치>` (`project.branch`·`project.release_branch`), 칩과 같은 상태 문구, 그리고 단계 여섯 줄(위 단계 이름, 17.21-1 표 순서). 각 줄의 표시: `steps`에 있고 `step`이 아니면 `✓`. `step`이면 running일 때 `●`(현재), 끝났을 때 `failed`·`interrupted`면 `✕` 아니면 `✓`. `steps`에 없으면 `step`보다 앞 순서는 `—`(건너뜀), 뒤는 `○`. 그 아래 링크 둘: `PR 열기`(URL이 `^https?://`일 때, 새 탭, `noopener noreferrer`)와 `로그 보기`(`/task/<goal>/<task>`. §17.20-2가 그 Task의 상세를 열고 로그에 release run이 있다). 시작 시각(`stamp(started_at)`), 끝났으면 끝 시각, fix Goal이 있으면 `fix goal <id>`와 `fix_status` 배지. `release`가 null이면 지금처럼 카드를 그리지 않는다.

받은편지함 규칙(§17.11-2, §17.20-1), Task 보드, 상태 카운터는 바꾸지 않는다.

#### 17.21-4 `theora status`

`RELEASE` 절의 첫 줄에서 running이면 상태 칸이 `running <step>`이다 (step이 비면 `running`). 나머지 형식은 §17.9 그대로다.

#### 17.21-5 Telegram

§17.11-4의 알림 대상에 한 줄을 더하고 release 결과 메시지를 바꾼다.

| 대상 | 키 | 메시지 |
| --- | --- | --- |
| release 시작 (running release run에 `gate` note가 있음. 조상 검사에서 `nothing_to_release`로 끝나는 run은 알리지 않는다) | `release-start:<run id>` | `🚀 Release 시작 <통합 브랜치> → <release 브랜치>` + 줄바꿈 + `진행은 콘솔 위쪽 막대와 프로젝트 화면에 보입니다` |
| release 결과 (닫힌 release run. `interrupted`는 보내지 않는다: 재시작의 (b)가 새 run을 연다) | `release:<run id>` (그대로) | 아래 결과별 문장 + 줄바꿈 + PR URL (있을 때) |

결과별 문장: `merged` → `✅ Release PR #<n> <release 브랜치>에 병합 (<commit 12자>)`, `fix_goal` → `🔧 Release PR #<n> 리뷰 지적 — 수정 Goal <id> 등록, 끝나면 다시 release`, `fix_limit` → `⛔ Release PR #<n> 수정 한도(3) 도달 — 사람 확인 필요`, `head_moved` → `↻ Release PR #<n> head가 바뀌어 병합하지 않음 — 다음 release가 다시 리뷰`, `nothing_to_release` → `Release 보낼 변경 없음`, 실패 → `⚠️ Release 실패 <failure>` (PR이 있으면 뒤에 ` PR #<n>`). 연결 직후의 "기록만"(§17.11-4) 규칙은 두 키 모두에 그대로다. 브랜치 이름은 UI가 읽은 설정(`project.branch`·`project.release_branch`)이다.

#### 17.21-6 바뀌는 문장과 예산

이 절의 Task가 고친다: §17.9 "상태 표시" 문단(running의 step), §17.11-2 공통 틀의 위쪽 막대 문장(release 칩)과 프로젝트 문단(release 카드), §17.11-4 알림 표(release 두 줄). `cmd/theora`·`core/engine`의 logical lines가 §3.1 상한을 넘으면 같은 PR에서 상한을 올리고 `core/policy`의 값을 고친다 (2026-10-07 사용자 결정: 상한을 올리지 쪼개지 않는다).

#### 17.21-7 Task (Goal `p2-release-progress`)

절 순서와 무관하게 지금 등록한다 (2026-10-08 사용자 요청). Task 하나 **`release-progress`**. 테스트는 실제 gh·provider·Telegram 네트워크와 운영 `.theora/`를 쓰지 않는다. JS 실행 테스트(Node·브라우저)는 쓰지 않는다 (2026-10-08 사용자 결정): httptest의 API 응답과 제공되는 정적 자원의 내용으로 단언한다.

완료 조건: `TestReleaseRecordsSteps`(core/engine, 기존 release e2e fixture로: `pass` → note 순서 `push,gate,pr,review,comment,merge`. `changes_requested` → `push,gate,pr,review,comment`이고 `merge` 없음. gate 실패 → `push,gate,pr,comment`. 조상 검사로 `nothing_to_release` → `push`만), `TestConsoleReleaseProgress`(httptest `/api/snapshot`: running release run에 `push`·`gate` note → `state` running, `step` gate, `steps` [push gate], `started_at`, `finished_at` null, `goal`·`task`, `text`가 `running gate`로 끝남. 닫힌 run의 결과 `fix_goal` → `fix_status`가 그 Goal의 상태. `interrupted` run → state `interrupted`), `TestConsoleReleaseChipAssets`(제공되는 `index.html`에 `id="release-chip"` 칩 자리가 있고 `id="release"`는 없음, `views.js`의 `releaseCard`가 `id="release"`, `views.js`에 단계 이름 여섯과 `수정 중`·`병합됨`·`로그 보기`·`/task/`·`/projects#release`, `console.js`가 60초 다시 그리기와 `#release` 해시의 `scrollIntoView`를 하고 `console.css`에 `prefers-reduced-motion`), `TestStatusShowsReleaseStep`(`theora status`의 RELEASE 줄이 running이면 `running review`, note가 없으면 `running`), `TestTelegramReleaseNotices`(running run에 `gate` note → `release-start:<id>` 한 번, `push`만 있는 running run → 없음. 닫힌 run의 결과별 문장 여섯과 PR URL 줄, `interrupted` → `release:` 알림 없음). 기존 release·status·telegram 테스트 중 바뀐 문구를 단언하는 것은 새 문구에 맞춰 고친 뒤 통과.

변경 허용 경로: `core/engine/release_run.go`와 테스트 `core/engine/release_test.go`·`core/engine/release_step_test.go`(새 파일)·`core/engine/release_boundary_test.go`(`TestReleaseFetchFailure`만), `cmd/theora/console_snapshot.go`·`cmd/theora/output.go`·`cmd/theora/telegram_notices.go`, `cmd/theora/console/index.html`·`console.js`·`views.js`·`console.css`, 테스트 `cmd/theora/release_status_test.go`·`cmd/theora/release_test.go`·`cmd/theora/console_snapshot_test.go`·`cmd/theora/console_view_test.go`·`cmd/theora/telegram_notices_test.go`·`cmd/theora/telegram_status_test.go`·`cmd/theora/telegram_test.go`·`cmd/theora/console_release_test.go`(새 파일), `core/policy/**`(상한만), `docs/core/DESIGN.md`(17.21-6의 문장과 §17.21만).

- 운영 확인(Goal 뒤 운영 세션): 이 Goal이 끝나면 §17.9 (a)가 release를 시작하므로, 그 release가 도는 동안 Task 보드 위쪽 막대의 칩이 단계와 경과를 보이는지, 칩 → 프로젝트 화면 카드의 단계 표와 `로그 보기`가 release run 로그를 여는지, Telegram에 시작·결과 메시지가 오는지 본다. 근거는 `.theora/evidence/`에 남긴다.

### 17.22 attempt 실패 뒤 worktree를 확인하고 잇는다 (병합 tree gate 포함)

**관측 (2026-10-08, `p2-release-progress/release-progress`).** a1의 implement(run 1077) → gate r1(1079) 통과 → review r1(1080) `pass` → merge(1081). 통합 head가 base `64c1f289`에서 `5fcad134`(PR #514 병합)로 움직여 §4.3-6-2의 병합 tree gate(run 1082)가 돌았고 `go test ./... -count=1`이 exit 1로 끝났다. 실패는 `core/engine`의 `TestRebuildPendingRebuildsOnNewHead/merged_core` 하나(62.63s, `fixture_test.go:388: provider signal timeout`, 패키지 163.6s)였고 나머지 패키지는 모두 `ok`였다. 후보(17파일)는 `core/engine/release_run.go`와 release 테스트를 바꿨지만 rebuild 경로와는 무관했다. 그런데 `merged_gate_failed`는 attempt를 소모하므로 `fail`이 salvage patch를 쓰고 worktree·브랜치·작업 출력을 지웠고, a2(run 1083 prepare)가 새 base에서 처음부터 다시 시작했다 (리뷰까지 통과한 작업과 implementer 대화를 버렸다). 같은 종류의 `core/engine` 테스트 flake가 하나 더 있다: `TestBriefRunTellRecordsOperatorMessage`의 `git worktree: exit status 128`(테스트 setup, 2026-10-08 한 번). PR #511 리뷰의 비차단 지적대로 `core/engine` 테스트는 실행마다 `theora-fixture-*` 임시 저장소를 남긴다 (2026-10-08 개발 PC에 29개).

사용자 결정 (2026-10-08): "이어하기". 병합 tree gate 실패는 attempt를 소모하지 않고 같은 attempt를 잇는다. 그리고 문제의 뿌리는 `merged_gate_failed` 하나가 아니라 attempt가 실패하면 확인 없이 worktree를 지우는 것이다 (사용자: "확인된 게 없는데 worktree를 지우는 것부터가 잘못됐다. 거기서 가져올 수 있는 게 있는지 확인부터 하고 지워야 한다."). salvage patch는 보조 자료로 남기고, 다음 attempt가 이전 worktree를 이어받을 수 있는지 먼저 판정한다.

#### 17.22-1 병합 tree gate의 무관한 실패는 한 번 다시 돌린다

병합 tree gate(§4.3-6-2)가 실패하고 아래 셋을 모두 만족하면, 같은 `merge` run 안에서 같은 integration worktree·같은 병합 commit으로 gate를 한 번 더 실행한다. 재실행은 새 `gate` run이다 (§4.3-6-2의 병합 tree gate run과 같은 모양). merge run 하나에 한 번뿐이다: 6-4의 CAS 재시도로 head가 바뀌어 6-2를 다시 해도 합쳐 한 번이다.

1. 실패한 명령(§6: 첫 exit≠0에서 멈추므로 하나)의 argv가 `go`, `test`로 시작하고 stdout·stderr가 잘리지 않았다.
2. 그 명령의 stdout·stderr 전체 어디에도 `[build failed]`·`[setup failed]`가 없고, `FAIL<TAB>`로 시작하는 줄이 하나 이상이며 그 모두가 정확히 `FAIL<TAB><import path><TAB><시간>` 형식이다 (`go test`의 패키지 실패 요약. build·setup 실패는 `FAIL<TAB><pkg> [build failed]`처럼 공백으로 붙으므로 이 형식이 아니다). 형식이 다른 `FAIL<TAB>` 줄이 하나라도 있으면 해석하지 못한 실패로 보고 재실행하지 않는다. 단독 `FAIL` 줄과 `--- FAIL:` 줄은 판정에 쓰지 않는다.
3. 병합 tree의 `go.mod` 첫 `module` 줄로 모든 실패 import path를 저장소 상대 디렉터리로 바꿀 수 있고(접두가 다르면 재실행하지 않는다), 어느 실패 패키지 디렉터리도 후보 diff(`git diff --name-only <base_commit> <candidate_commit>`, attempt의 현재 base·candidate)의 파일을 담지 않는다. 담는다는 것은 파일 경로가 그 디렉터리 아래(하위 디렉터리 포함)라는 뜻이다. 모듈 루트 패키지는 루트 디렉터리의 파일이 하나라도 바뀌었으면 건드린 것이다. 후보 diff에 `go.mod`·`go.sum`·`theora.gate.json`이 있으면 재실행하지 않는다.

재실행 전에 merge run에 `note` `{"merged_gate_rerun":{"gate_run":<실패한 gate run id>,"packages":["<저장소 상대 디렉터리>", …]}}`를 남긴다. 재실행이 통과하면 그 병합 commit으로 6-3을 한다. 재실행도 실패하면 재실행의 출력으로 17.22-2를 한다. 판정은 문자열·경로 검사이며 모델을 쓰지 않는다. gate 명령이 Go가 아닌 대상 프로젝트는 1에서 걸러져 재실행하지 않는다.

위 관측은 후보가 `core/engine`(`release_run.go`)을 바꿨으므로 재실행 대상이 아니다. 이 경우는 17.22-2가 받는다: implementer가 무관함을 근거와 함께 보고하고 그대로 submit하면 gate·review를 다시 거쳐 병합한다.

#### 17.22-2 병합 tree gate 실패는 같은 attempt의 fix round다

17.22-1 뒤에도 병합 tree gate가 실패했고 merge run의 round가 `max_fix_rounds`보다 작으면 attempt를 소모하지 않고 같은 attempt의 fix round로 간다. round가 상한이면 지금처럼 attempt 실패 `merged_gate_failed`이며 17.22-3 이하를 따른다.

1. **기록한다 (merge run 안, worktree는 건드리지 않는다).** 실패한(재실행했으면 재실행한) 병합 tree의 병합 commit을 `M`, 그때의 통합 head를 `H`라 한다 (`M`의 부모는 `H`와 candidate). merge run result에 `"continue":{"base":"<H>","candidate":"<M>","gate_run":<그 병합 tree gate run id>}`를 적는다. result는 run을 닫을 때 쓰이므로 `continue`가 있으면 그 merge run은 닫힌 것이다. 중단돼 `continue` 없이 `interrupted`로 닫힌 merge run은 §17.2 표의 merge 행대로 6-1부터 다시 한다 (worktree를 건드리지 않았으므로 그대로 안전하다).
   - **Task worktree를 `M`으로 옮긴다 (round+1 implement run 안, 첫 요청 전).** worktree HEAD의 조상에 `M`이 있으면(같음 포함) 그대로 둔다 (이미 옮겼거나 implementer가 그 위에 커밋했다). HEAD가 이전 candidate면 `git merge --ff-only M` (`M`이 candidate를 부모로 가지므로 항상 fast-forward이며 잃는 것이 없다. `reset --hard`는 쓰지 않는다, §9). 그 밖이면 그 implement run은 `internal_error`로 실패한다.
2. **merge run은 `merged_gate_failed`로 닫는다** (안의 gate run도 지금처럼). Task는 `running`, attempt는 그대로이고 Task 전이는 없다. attempt 상태는 `base_commit` = `H`, `candidate_commit` = `M`, round+1이며 그 뒤 run 행의 `base_commit`·`candidate_commit` 열은 새 값이다. implementer 대화는 같은 대화를 이어 간다 (§4.3-4의 gate fix round와 같다. 새 round라 예산 이월은 없다).
3. **RoundMessage.** `# Round <n>` 다음에 `# Merged tree` 절: "통합 브랜치가 `<이전 base 12자>`에서 `<H 12자>`로 움직였고 엔진이 그 head를 이 worktree에 병합했다 (HEAD `<M 12자>`). 병합한 tree의 gate가 실패했다(아래 출력). 후보가 원인이면 고친다. 후보가 건드리지 않은 곳의 실패(flake 등)면 고치지 말고 `submit.summary`에 근거(실패한 테스트·패키지, 후보 diff와 무관한 이유)를 적어 그대로 submit한다. 이제 diff의 기준 `base_commit`은 `<H>`다." 그 뒤 `# Gate output`(병합 tree gate 출력, §4.3-4의 64 KiB 제한). findings·dispositions는 gate fix round와 같다 (packet의 Prior findings 없음, 앞 dispositions 유지).
4. **그 뒤는 보통 round다.** implement → capture(변경이 없으면 `M`이 candidate. §4.3-3의 fix round 규칙) → gate(Task worktree, 즉 병합된 tree) → review(`H..candidate`, 새 reviewer 대화. reviewer packet의 `base_commit`은 `H`) → merge(head가 여전히 `H`면 fast-forward 후보, 움직였으면 다시 6-2와 17.22-1·2).
5. **복원 (§17.2·§17.7-4·§17.16).** 현재 attempt의 run을 차례로 읽을 때 `continue`가 있는 `merged_gate_failed` merge run의 결과는 그 안의 gate run 검사 뒤에 적용해 base·candidate를 `H`·`M`으로 바꾼다. 순서 검사는 그런 merge run 다음의 round+1 implement를 받는다 (gate·review 실패 뒤 implement와 같은 자리). 복원한 대화의 첫 user message(packet)의 `base_commit`은 그 대화를 만든 attempt의 prepare 값으로 검사한다 (대화는 고쳐 쓰지 않는다). 재진입: (a) 가장 최근 run(중첩 gate run 제외)이 `continue`가 있는 merge run이면 merge를 다시 하지 않고 round+1 implement를 연다: 1의 worktree 옮기기를 하고, 대화는 가장 최근 implement run에서 복원하며, RoundMessage는 3의 `# Merged tree`를 그 merge run의 `continue`와 `gate_run` result의 출력으로 다시 만든다. (b) 그 round+1 implement run에 본 요청(`model_request`)이 없으면(§17.2 표의 "model_request 없음, round ≥ 2" 행. §17.16의 첫 요청 전 provider 실패 포함) 그 round를 일으킨 stage가 이 merge run이므로 (a)와 같이 한다. merge·gate·review를 다시 하지 않으며, 다시 병합 tree를 검사 없이 fast-forward하는 경로는 없다 (다음 merge는 그 round의 gate·review를 지난 candidate로만 열린다). (c) `model_request`가 있으면 §17.2의 implement 행대로 잇는다 (1의 worktree 옮기기가 HEAD를 확인한다).

#### 17.22-3 attempt를 소모하는 실패도 worktree를 지우지 않는다

`provider_*`·`interrupted`·`needs_input`(§17.22-9) 밖의 실패(§4.4의 attempt 소모 실패 전부. `merged_gate_failed`는 17.22-2의 round 상한일 때만 여기 온다)에서 `fail`은 salvage patch를 지금처럼 쓰고 run을 닫은 뒤 Task worktree·브랜치·`.owner`·attempt 작업 출력(§17.6-3)을 **남긴다**. Task 전이(`ready` + attempt+1, 마지막이면 `blocked`)·salvage·`# Previous attempt`의 재료는 지금 그대로다. implementer 대화는 events에 이미 있다 (지우지 않는다).

지우는 때는 셋뿐이다: Task `done`(§4.3-7, 지금과 같다), 17.22-4의 판정이 "이어받지 않음"으로 끝난 뒤(그 prepare가 지운다), 사람이 지울 때(`goal close`로 닫힌 Task의 worktree는 §4.3-2·§17.16-4처럼 남고 정리는 운영자 몫이다. 엔진이 Goal close에 지우지는 않는다). §4.6 reset도 worktree를 지우지 않고 다음 prepare의 판정에 맡긴다. 한 Task의 worktree는 언제나 많아야 하나다 (이어받기는 옮기는 것이다).

#### 17.22-4 다음 attempt의 prepare는 먼저 이어받을 수 있는지 판정한다

prepare(§4.3-1)는 history(§7.7)를 읽은 뒤, 새 worktree를 만들기 전에 이 Task의 이전 worktree를 찾는다. 지금 열린 prepare run 자신은 보지 않는다. 찾는 순서:
- (a) 현재 attempt 번호의 앞선 prepare run 전부(지금 prepare 제외)에서 `inherit_move` note를 모으고, 같은 `journal_run`의 `inherit_move_done` note가 이 attempt의 어느 run에도 없는 것을 **종결되지 않은 이동**으로 본다. 그중 `journal_run`이 가장 큰 것 하나를 골라(나머지는 그것보다 앞선 시도라 고르지 않는다) 그 note의 출발·도착으로 아래 "중단된 이동의 완결"을 한다. 완결하던 prepare가 note를 남기기 전에 또 중단돼도 원래 journal은 종결되지 않았으므로 다음 prepare가 찾는다.
- (b) 현재 attempt 번호의 경로에 소유 worktree(`.owner`)가 있으면 그것이다 (같은 번호. §17.16-3의 복원 실패 뒤, `task retry` 뒤 같은 번호, §4.6 reset 뒤). 옮기지 않는다.
- (c) 이 Task의 run 행(`stage=maestro` 제외)에 나온 attempt 번호 중 현재 번호가 아닌 것으로 §4.3-1 경로를 계산해 소유 worktree가 디스크에 남은 것. 하나면 그것, 둘 이상이면(17.22-3 이전에 남은 `blocked` worktree 등) 가장 큰 run id를 가진 번호를 쓰고 나머지는 지운다 (WARN). `task retry`로 카운터가 0으로 돌아간 뒤의 attempt 1도 이렇게 앞 번호를 찾는다.

찾은 worktree의 "기록한 마지막 commit"은 그 번호의 run 중 가장 큰 run id부터 거슬러 처음 나오는 기록이다 (`after_abort`의 candidate·base는 같은 run의 `continue`보다 우선한다): capture의 candidate, sync된 implement의 candidate, 17.22-2의 `continue` candidate, prepare의 `inherited.head`, prepare의 base 순. (a)는 note의 `commit`이다. 아래를 모두 만족하면 **이어받는다**:

1. worktree·`.owner`가 있고 git에 그 경로가 그 브랜치로 등록되어 있다 (기존 소유 검사).
2. 기록한 마지막 commit이 worktree HEAD의 조상이다 (같음 포함).
3. 남길 것이 있다: `git status --porcelain`(untracked 포함)이 비어 있지 않거나 HEAD가 그 attempt의 base와 다르다.

이어받는 절차 (prepare run 안, 순서대로. 한 단계라도 실패하면 이어받지 않는다):
0. 번호가 다르면 옮기기 전에 그 prepare run에 `note` `{"inherit_move":{"from":<이전 attempt>,"to":<새 attempt>,"from_branch":"…","to_branch":"…","commit":"<기록한 마지막 commit>","journal_run":<처음 이 note를 쓴 prepare run id>}}`를 남긴다 (중단 뒤 완결의 근거). 이동을 끝내든(이어받음) 포기하든(이어받지 않음) prepare는 끝에 `{"inherit_move_done":{"journal_run":<id>,"outcome":"inherited"|"abandoned"}}` note를 자기 run에 남긴다. (a)로 앞 run의 이동을 완결하는 prepare도 끝에 그 `journal_run`으로 `inherit_move_done`을 자기 run에 남긴다. 종결된 journal은 다시 고르지 않는다 (닫힌 run의 result는 고쳐 쓰지 않으므로 종결은 note로만 기록한다).
1. 남은 변경을 커밋한다: 그 worktree에서 capture와 같은 신원으로 `git add -A && git commit`(`.gitignore` 존중), 메시지 `theora carry <goal>/<task> a<이전 attempt>`. 변경이 없으면 건너뛴다.
2. 옮긴다 (번호가 다를 때만, 이 순서로): `git branch -m <이전 브랜치> <새 브랜치>`(worktree의 HEAD도 새 이름을 따른다) → `git worktree move <이전 경로> <새 경로>`(`--force` 없이) → 새 `.owner`(내용: 새 브랜치)를 쓰고 이전 `.owner`를 지운다 → attempt 작업 출력 디렉터리를 새 번호로 옮긴다.

**중단된 이동의 완결.** (a)에서는 각 단계를 상태로 판정해 이미 된 것은 건너뛰고 남은 것만 한다: 브랜치는 `from_branch`만 있으면 rename, `to_branch`만 있으면 됨. worktree 등록은 이전 경로면 move, 새 경로면 됨. `.owner`는 새 것이 없으면 쓰고 이전 것이 있으면 지운다 (등록·브랜치가 새 것과 일치할 때만). 출력 디렉터리는 이전 것만 있으면 옮기고 둘 다 있으면 이전 것을 지운다. 브랜치가 둘 다 있거나 둘 다 없음, 경로가 둘 다 등록되었거나 어디에도 없음처럼 판정할 수 없으면 이어받지 않고, 소유가 확인되는 이름(`theora/` 브랜치, 등록과 일치하는 경로)만 지운다. gitops의 소유 검사(`treeRegistration`)는 이 이동 중간 상태를 읽어 판정할 수 있어야 한다.
3. 통합 head를 맞춘다 (§17.32-2): 통합 브랜치 head가 이전 attempt의 base(17.22-2를 거쳤으면 `H`, `after_abort`가 있으면 그 `base`)와 같으면 base는 그대로다. 다르면 pending merge·dirty를 먼저 판정해 편집을 보존하고, 깨끗한 worktree에서만 `git merge --no-ff --no-edit <head>`를 한다. 깨끗하면 base는 그 head다. conflict면 `git merge --abort` 뒤 **이어받되 병합하지 않고 base는 이전 값**이다. 병합 거부도 편집과 이전 base를 유지한다. 어느 쪽이든 prepare run에 `head_sync` note를 쓰고, 대화를 잇는 `# Attempt`에는 깨끗한 병합의 sync 문장을 붙인다. 충돌은 첫 capture 뒤 충돌 round가 받는다.
4. prepare run result에 `base_commit`(위의 base), `"inherited":{"attempt":<이전 attempt>,"head":"<worktree HEAD>","conversation":<이어 가는 implement run id, 새 대화면 0>}`을 적는다. `inherited`가 있는 result가 이동 완료의 기록이다.

이어받지 않으면(조건이나 절차 실패) 그 이유를 WARN(`task`·`attempt`·사유)으로 남기고 지금처럼 이전 worktree·브랜치·출력을 지운 뒤 새 base에서 새 worktree를 만든다. 이때 `# Previous attempt`의 salvage patch가 fallback이다 (지금 방식). `empty_candidate`로 끝난 attempt는 3에서 걸러진다.

**round 1 capture.** 이어받은 attempt의 round 1 capture에서 새 변경이 없으면 worktree HEAD가 base와 다를 때 그 HEAD가 candidate다 (fix round의 "직전 candidate 그대로"와 같다). 같으면 `empty_candidate`다.

#### 17.22-5 대화를 이을지는 실패 종류가 정한다

이어받은 attempt의 round 1 implement는 아래 표를 따른다. "이어 감"은 이전 attempt의 가장 최근 `model_request`가 있는 implement run에서 §17.2의 방법(같은 코드)으로 대화를 복원해 Prior로 쓰는 것이다 (새 attempt라 예산은 새로 시작하고, 첫 응답은 §17.2처럼 `Output`만 예산에 든다). 복원할 implement run이 없거나 복원이 실패하면 "새 대화"로 한다 (WARN. 이어받은 worktree는 그대로 쓴다).

| 이전 attempt의 실패 | 대화 |
| --- | --- |
| `merged_gate_failed`(round 상한), `merge_raced` | 이어 감 |
| `budget_exhausted` (토큰·시간 상한) | 이어 감 |
| `budget_exhausted` (provider 컨텍스트 초과 또는 입력 상한, §4.4·§17.1) | 새 대화 |
| `gate_failed`(round 상한), `review_rejected`, `no_progress`, `no_submit`, `compaction_failed`, `tool_denied`, `merge_conflict`(충돌 round 한도 초과), `internal_error` | 새 대화 |

`budget_exhausted`의 두 행을 가르려고 run result에 `"budget":"limit"` 또는 `"budget":"context"`를 적는다 (`core/agent`의 `RunError`가 원인을 구분해 준다. 지금은 컨텍스트 초과·입력 상한·토큰·시간 상한이 모두 같은 failure다). 값이 없는 옛 run은 "새 대화"다.

- **이어 갈 때** RoundMessage 자리의 메시지는 `# Attempt <n>`: "앞 attempt가 `<failure>`로 끝났다. 엔진이 그 worktree를 이어받았다 (HEAD `<12자>`, base `<12자>`). `git status`·`git diff <base>`로 확인하고 계속하라." (통합 head를 병합했으면 그 사실을 한 문장 더한다.) 뒤에 실패의 근거를 붙인다: gate·병합 tree gate 출력은 `# Gate output`(§4.3-4의 64 KiB 제한), 앞 attempt의 마지막 findings는 `# Previous findings`(참고 자료. `# Findings` 제목이 아니므로 dispositions 의무가 없고 submit dispositions는 `[]`다. round 1의 규칙과 같다). 이 attempt의 round 번호는 1부터다.
- **새 대화일 때** packet은 지금처럼 prepare에서 채우고, `# Previous attempt`(§7.7)에 `Inherited worktree: yes (HEAD <12자>, base <12자>)` 줄을 더하며 salvage patch 본문은 넣지 않는다 ("변경은 이미 worktree에 있다"). Failure·summary·gate 출력·findings는 지금 그대로다.

#### 17.22-6 engine 테스트 flake와 임시 저장소

테스트의 단언은 약화하지 않는다. 대기 상한을 늘리는 것만으로 끝내지 않고 원인을 재현해 고친다.

1. **`provider signal timeout`·`engine condition timed out`.** fixture의 대기는 실제 wall-clock 상한이다: `awaitSignal`(가짜 provider·gate가 닫는 채널), `until`(`engine condition timed out`), `waitMergedGate`는 p2-fix-8(`engine-until-wait`, 2026-10-06)에서 20~25s → 60s로 올렸다. 운영 세션의 부하 재현(2026-10-08, `5fcad134`에서 `go test ./core/engine/ -count=1` 두 개를 동시에 3회): 5회 통과(191~229s), 1회 `TestE2EMergeRacesStayInOneRun/3`·`/4`가 63.6s·65.3s에 `fixture_test.go:321: engine condition timed out`. prepare~review는 8s였고, 그 뒤 병합 tree gate run마다 테스트 바이너리를 `TestHelperProcess` 자식으로 띄우는 데 11~14s가 걸려 네 번째 gate 도중 60s가 다 됐다 (신호 유실이 아니라 부하에 따른 지연. Windows에서 큰 테스트 바이너리의 자식 기동이 느리다). 원래 실패한 `TestRebuildPendingRebuildsOnNewHead/merged_core`는 그 6회와 이 PR 작성 중 단독 반복(`-count=40`, 10분 동안 실패 없음)에서 재현되지 않았다. 그러나 `newWaitingBuild`(`rebuild_pending_test.go`)는 한 tick 뒤 "t2 implement 진입"과 "t1 gate 진입"(gate 경로가 `g1--t1--a1`일 때만 닫힌다)을 기다리므로, t1 attempt 1이 어떤 이유로든 실패하면 신호가 영영 오지 않는 구조적 위험도 있다. 고칠 것 (단언은 그대로):
   - 대기 판정을 전체 wall-clock 예산이 아니라 **진행이 멈춘 시간**으로 한다: fixture의 run 행·events·Task 상태가 마지막으로 바뀐 뒤 일정 시간(예: 60s) 변화가 없을 때만 실패한다. 전체 상한은 `go test`의 `-timeout`에 맡긴다.
   - 반복되는 gate·병합 tree gate처럼 결과만 필요한 곳은 자식 프로세스 대신 in-process 가짜 gate를 쓴다 (자식 프로세스 gate를 검증하는 테스트는 그대로 둔다).
   - attempt 번호에 묶인 신호 조건(`g1--t1--a1`)을 없애거나, attempt가 실패해 신호가 올 수 없게 되면 즉시 실패하고 그 run의 failure를 보인다 (지연과 구분한다).
   - 무거운 e2e의 `t.Parallel` 동시 실행 수를 제한할 필요가 있으면 제한한다 (부하 재현으로 판단).
   - 대기 함수(`awaitSignal`·`awaitAttempt`·`awaitBuild`·`awaitClockWait`·`until`·`waitJobs`·`waitMergedGate` 등)는 실패할 때 어느 대기인지(이름·호출 위치. `t.Helper` 금지라 호출 위치가 안 보인다), 그 fixture의 run 행(stage·status·failure)과 엔진 로그(`f.log`)를 메시지에 남긴다.
   부하 재현(`go test ./core/engine -count=1`을 두 개 동시에 여러 번, 또는 `go test ./... -count=1`과 동시에)으로 고치기 전 실패와 고친 뒤 통과를 확인한다.
2. **`git worktree: exit status 128`.** brief·Maestro·release·build는 고정된 detached 경로(`gitops.maestroPath`)를 지운 직후 다시 만들 수 있고, `TestBriefRunTellRecordsOperatorMessage`는 brief run 두 번을 연달아 돌린다. 재현으로 원인(같은 경로 재생성, 남은 `.git/worktrees/<name>` 등록, Windows 삭제 지연 등)을 확인하고 고친다. 진단을 위해 gitops는 `worktree` 하위 명령의 실패에 한해 오류 문자열에 stderr 첫 줄(최대 200 bytes)을 붙인다 (`worktree`는 remote를 쓰지 않아 자격 정보가 없다. 다른 git 명령은 지금처럼 stderr를 오류에 넣지 않는다).
3. **임시 저장소 정리.** `core/engine`의 `TestMain`은 template을 만들고 지우는 함수 하나를 거친다: `m.Run()` 뒤 template 디렉터리를 지우고 그 exit code로 끝나며, template 초기화가 중간에 실패하면 만든 디렉터리를 지운 뒤 실패를 보고한다.
4. **`cmd/theora`의 `TestE2EMaestroRepliesToTell`.** 이 설계 PR의 gate(stress 실행과 동시)에서 `tell_test.go:112: no reply`·`tell_test.go:70: context deadline exceeded`(33.78s)로 한 번 실패했고 단독 실행(`-count=3`)은 통과했다. `context.WithTimeout(…, 30*time.Second)` 하나가 테스트 전체를 묶는 같은 부하 의존이다. 1과 같은 방식(진행이 멈춘 시간, 실패 시 상태 출력)으로 고친다.

#### 17.22-7 바뀌는 문장과 예산

이 설계 PR이 고친 문장: §4.3-6-2의 `merged_gate_failed` 문장, §4.3 "attempt 실패 시" 1·2, §4.4의 attempt 소모 문단, §4.6 reset, §9의 소유 Task worktree 명령, §17.2 재진입 표의 prepare 행과 복원 실패 문단의 마지막 문장, §17.16의 3·4, §17 머리의 절 순서 예외, §4.4의 `needs_input` 항목, §17.2 원칙의 비시작 재진입 목록, §17.7-4의 마지막 문장(17.22-9). 구현 Task는 이 절과 어긋나는 나머지 문장(§4.3-3 round 1 capture, §7.7 `# Previous attempt`, §17.6-3 출력 삭제 시점)을 같은 PR에서 고친다. `core/engine`·`core/gitops`·`core/agent`의 logical lines가 §3.1 상한을 넘으면 같은 PR에서 상한을 올리고 `core/policy`의 값을 고친다 (2026-10-07 사용자 결정: 상한을 올리지 쪼개지 않는다).

#### 17.22-8 Task (Goal `p2-worktree-keep`, 처음 등록은 `p2-attempt-continue`)

**재구성 (2026-10-09 사용자 결정).** 처음에는 Goal `p2-attempt-continue`로 네 Task를 `engine-test-flakes → merged-gate-rerun → merged-gate-continue → attempt-inherit` 사슬로 등록했다 (2026-10-08). 그런데 flake 재현·원인 규명(17.22-6)은 이 절의 목적(확인 없이 worktree를 지우지 않고 잇는다)과 다른 일이고, 사슬 맨 앞에서 두 번의 attempt 순환(a1 review 상한, a2 gate 상한, a3 review 거부 → Maestro retry) 동안 뒤 Task를 막았다. 리뷰가 끝이 열린 "원인 규명"을 `core/gitops`의 경로 동일성 판정까지 넓혔고, attempt가 실패할 때마다 worktree가 지워져 salvage patch로 다시 시작했다. 그래서 `p2-attempt-continue`는 닫고(`goal close`), 아래 세 Task를 새 Goal `p2-worktree-keep`으로 `attempt-inherit → merged-gate-rerun → merged-gate-continue` 순서로 다시 등록한다 (worktree를 남기고 잇는 것이 먼저 들어가야 뒤 Task와 나중의 flake Goal이 attempt 실패에도 작업을 잃지 않는다). `engine-test-flakes`(17.22-6)는 등록하지 않고 미룬다: 다른 Goal이 끝난 뒤 관측된 flake 셋(fixture provider signal timeout, `git worktree` exit 128, fixture 임시 저장소 누수)만, "고친 뒤 재현 명령이 통과"를 완료 조건으로 하는 좁은 Goal로 따로 설계한다. 세 Task가 모두 `core/engine`을 바꾸므로 의존 사슬이다. 테스트는 실제 provider·gh 네트워크와 운영 `.theora/`를 쓰지 않는다.

- (미룸) **`engine-test-flakes`** (17.22-6, 위 재구성 문단). 이 항목의 완료 조건은 처음 등록 때의 것이며 나중 flake Goal의 재료다. 완료 조건: 17.22-6-1·2·4의 원인과 재현 근거(명령과 출력 원문)를 submit summary에 적고, 고친 뒤 같은 재현 명령이 실패 없이 끝난 출력을 남긴다. `TestFixtureTemplateRemoved`(17.22-6-3의 함수가 run 뒤와 초기화 실패 뒤에 디렉터리를 남기지 않음), `TestWorktreeErrorNamesStderr`(core/gitops: 이미 등록된 경로에 `worktree add`가 실패하면 오류에 stderr 첫 줄이 들어가고, 다른 git 명령의 오류에는 stderr가 없다). 기존 테스트의 단언은 그대로 통과. 변경 허용 경로: `core/engine/*_test.go`, `core/engine/**`(17.22-6-1·2의 원인이 production이면 그 수정만), `core/gitops/**`, `cmd/theora/tell_test.go`, `core/policy/**`(상한만), `docs/core/DESIGN.md`(§3.1 상한, §17.22-6만).
1. **`attempt-inherit`** (17.22-3~5·9, 첫 Task). 17.22-2가 아직 없으므로 이 Task 시점의 `merged_gate_failed`는 지금처럼 곧바로 attempt 소모 실패로 오며 17.22-3·5의 같은 처리(worktree 유지, 대화는 이어 감)를 받는다. 17.22-4의 "17.22-2의 H"는 continue 기록이 없으면 이전 attempt의 base다. 뒤의 `merged-gate-continue`가 이 동작과 테스트를 깨지 않아야 한다. 완료 조건: `TestAttemptFailureKeepsTree`(`gate_failed` 상한 → worktree·브랜치·출력이 남고 salvage도 있음), `TestE2ENextAttemptInheritsTree`(`review_rejected` 상한 → a2 prepare가 a1 worktree를 a2로 옮기고 남은 변경을 carry commit, 새 대화 packet에 `Inherited worktree`가 있고 salvage 본문은 없음, 변경 없는 submit은 HEAD를 candidate로 써서 이어짐), `TestInheritMergesMovedHead`(통합 head가 움직였으면 병합하고 base가 새 head. conflict면 이어받지 않고 지운 뒤 새 worktree와 WARN), `TestInheritContinuesConversation`(`budget_exhausted` limit → a2 implement가 a1 대화를 Prior로 `# Attempt 2` 메시지와 시작. context → 새 대화), `TestInheritRejectsMismatchedHead`(기록한 commit이 HEAD의 조상이 아니면 이어받지 않음), `TestRetryInheritsBlockedTree`(`blocked` 뒤 `task retry` → attempt 1이 마지막 worktree를 이어받음), `TestResetKeepsTreeForPrepare`(§4.6 reset 뒤 worktree가 남고 다음 prepare가 판정), `TestInheritFindsPreviousTree`(지금 열린 prepare 자신과 앞서 중단된 같은 번호 prepare를 이전 worktree로 착각하지 않음, 남은 worktree가 둘이면 가장 최근 것을 쓰고 나머지를 지움), `TestInheritMoveCompletesAfterInterrupt`(note 뒤, branch rename 뒤, worktree move 뒤, `.owner` 교체 뒤, 출력 이동 뒤 각각 중단 → 다음 prepare가 완결해 이어받음. 판정할 수 없는 상태 → 이어받지 않고 소유 이름만 지움. 완결이나 포기 뒤 다시 prepare에 들어가도(예: 새 worktree를 만든 뒤 §17.16-3 복원 실패) 종결된 과거 journal을 고르지 않고 지금 worktree를 (b)로 판정함. P의 이동 중단 → Q가 run을 연 직후 note 전에 중단 → R이 P의 journal로 완결. 완결 도중 다시 중단 → 그다음 prepare가 이어서 완결), `TestInheritReviewFixAfterBudget`(review-fix round에서 `budget_exhausted` limit → 다음 attempt가 대화를 잇고 `# Previous findings`가 있으며 dispositions `[]` submit이 받아짐), `TestAnswerContinuesAttempt`(round 2 implement가 `ask_user` → worktree·출력이 남음 → answer 뒤 prepare 없이 같은 attempt·round 2의 새 implement run이 `continued_from`·복원 대화·`# Operator answer` 메시지·현재 findings로 시작하고 한도가 이월됨. round 1이면 dispositions `[]` submit이 받아짐), `TestAnswerFallbackInheritsTree`(복원 실패 → prepare가 같은 번호 worktree를 이어받고 packet에 `# Operator answer`), `TestAnswerSurvivesInterruptBeforeRequest`(answer로 연 round 2 implement가 첫 요청 전 재시작 또는 provider 실패로 끝남 → 다음 implement run이 다시 `# Operator answer`·현재 findings·이월 예산으로 시작하고 gate·review를 다시 하지 않음). §17.16의 `TestAttemptFailureStillRemovesTree`는 이 절에 맞게 고치거나 지운다. 변경 허용 경로: `core/engine/**`, `core/gitops/**`, `core/agent/**`(`budget` 원인 구분과 packet 줄), `core/policy/**`(상한만), `docs/core/DESIGN.md`(§3.1 상한, §4.3-3, §7.7, §17.6-3, §17.22-3~5·9).
2. **`merged-gate-rerun`** (17.22-1, 의존 1). 완료 조건: `TestMergedGateRerunsUntouchedPackage`(실패 패키지가 후보 diff 밖 → 같은 merge run 안에 gate run 둘과 `merged_gate_rerun` note, 재실행 통과면 병합), `TestMergedGateNoRerunForTouchedPackage`(후보가 그 패키지 디렉터리 아래 파일을 바꿈 → 재실행 없음), `TestMergedGateNoRerunForBuildFailure`(`[build failed]`, 테스트 실패와 `[build failed]`가 섞인 출력, 형식이 다른 `FAIL<TAB>` 줄, Go가 아닌 명령, 잘린 출력, `go.mod` 변경 각각 재실행 없음), `TestMergedGateRerunOncePerMerge`(CAS 재시도로 6-2를 두 번 해도 재실행은 한 번). 변경 허용 경로: `core/engine/**`, `core/gitops/**`(필요한 읽기만), `core/policy/**`(상한만), `docs/core/DESIGN.md`(§3.1 상한, §17.22-1만).
3. **`merged-gate-continue`** (17.22-2, 의존 2). 완료 조건: `TestE2EMergedGateFailureContinuesAttempt`(review pass 뒤 통합 head가 움직이고 병합 tree gate 실패 → merge run `merged_gate_failed`와 `continue`, attempt 1 그대로, Task worktree HEAD가 `M`, 같은 대화로 implement r2가 `# Merged tree`·새 base·gate 출력으로 시작, 변경 없이 submit하면 candidate `M`으로 gate·review(base `H`)·merge가 이어져 done), `TestMergedGateFailureAtRoundCapConsumesAttempt`(round = `max_fix_rounds`면 attempt 실패 `merged_gate_failed`), `TestRestartAfterMergedGateContinue`(implement r2 도중 재시작 → base `H`·candidate `M`으로 복원해 이어 감. `continue`를 쓴 merge run 직후 재시작과 r2 implement의 첫 요청 전 중단 → merge를 다시 하지 않고 r2 implement가 `# Merged tree`로 열리며, worktree가 `M`으로 옮겨지고, 그 뒤 gate·review를 거쳐서만 병합된다. `continue` 없이 중단된 merge run → 6-1부터), `TestProviderFailureAfterMergedGateContinue`(r2 implement의 provider 실패 → §17.16 재진입이 같은 base·candidate로 잇는다. 첫 요청 전 provider 실패면 r2 implement를 다시 열고 gate·review를 건너뛰지 않는다). 변경 허용 경로: `core/engine/**`, `core/gitops/**`(Task worktree를 commit으로 옮기는 함수), `core/agent/packet.go`(RoundMessage 절이 필요하면), `core/policy/**`(상한만), `docs/core/DESIGN.md`(§3.1 상한, §17.22-2, §17.2의 복원 재료 문장).

#### 17.22-9 답을 받은 implement는 같은 attempt·round를 잇는다

**관측 (2026-10-09 00:15, 운영 세션).** `p2-attempt-continue/engine-test-flakes` a2가 round 2 implement 중 `ask_user`(`needs_input`) → Maestro escalate → 운영자 answer → run 1112 prepare r1, 1113 implement r1로 새 worktree에서 다시 시작했다. a2 round 1~2의 작업은 salvage patch로만 넘어갔다. 지금 `fail`은 `needs_input`에서 작업 출력(§17.6-3)을 지우고 worktree·브랜치는 `blocked` Task의 마지막 worktree로 남기지만, answer 뒤 시작은 prepare부터이고 prepare(`removePriorTrees`)가 그 worktree를 지운다. 답은 packet의 `# Operator answer`로만 간다. 질문은 실패가 아니다(§4.4). 사용자 원칙(17.22 머리)대로 잇는다.

1. **남긴다.** implement run이 `needs_input`으로 끝나면 `fail`은 `interrupted`·provider 실패처럼 Task worktree·브랜치·`.owner`·attempt 작업 출력을 지우지 않는다 (salvage patch는 지금처럼 쓴다). Task 전이(`blocked`, `needs_input: <질문>`, attempt 유지)는 그대로다. merge의 `needs_input`(§17.7)은 지금도 worktree를 남기며 바뀌지 않는다.
2. **잇는다.** `ready` Task를 시작할 때(`start`, `canStart`가 참일 때만) 현재 attempt의 가장 최근 run(`stage=maestro` 제외)이 `needs_input`으로 닫힌 **implement** run이고 그 run에 `operator_answer` note(§4.4)가 있으면, prepare 대신 §17.2의 복원으로 같은 attempt·round의 새 implement run(`continued_from`, §17.2 예산 이월과 첫 응답 `Output`만 규칙)을 연다. 복원한 대화의 `ask_user` 호출과 그 결과(`core/agent`가 기록하는 `operator answer required` tool result)는 정상 쌍이라 그대로 두고, 실제로 결과가 없는 호출만 §17.2-3대로 뺀다. RoundMessage 자리의 메시지는 `# Operator answer`: "질문: <질문>\n답: <답>\nworktree는 그대로다. 답을 반영해 계속하라." (§17.2처럼 review-fix round면 현재 findings 본문을 붙여 disposition 의무를 유지한다. round 1이면 findings가 없으므로 dispositions는 `[]`다.) 답 note가 여러 개면 마지막 것(§4.4). §17.7-4(merge 재진입)·§17.16(provider 재진입)과 판정 순서가 겹치지 않는다: 가장 최근 run의 stage·failure가 다르다.
   - **첫 요청 전에 끊긴 경우.** 이렇게 연 implement run이 본 요청(`model_request`) 없이 끝나면(재시작 `interrupted`, 첫 요청 전 provider 실패, 프로세스 종료) 그 run과 `continued_from`으로 이어진 같은 round의 요청 없는 implement run들을 거슬러 답을 받은 `needs_input` implement run을 찾고, 2를 그대로 다시 한다 (같은 대화·같은 `# Operator answer` 메시지·현재 findings·이월 예산). §17.2 표의 "`model_request` 없음, round ≥ 2" 행(그 round를 일으킨 gate·review 재실행)과 §17.16의 같은 행은 이 경우에 쓰지 않는다. 그 run에 본 요청이 있으면 답은 이미 대화에 있으므로 §17.2의 implement 행(`# Restart`)대로 잇는다.
3. **잇지 못하면.** 복원 실패(§17.2의 사유)는 WARN(`task`·`attempt`·사유)을 남기고 같은 attempt의 prepare부터 한다. prepare는 남은 worktree를 17.22-4의 (b)로 판정해 이어받을 수 있으면 그대로 쓰고(새 대화) 아니면 지운다. packet의 `# Operator answer`는 지금처럼 들어간다.
4. **바뀌지 않는 것.** `Retry`(카운터 0, implement부터), Maestro의 `answer`·`escalate` 경로, `stash` 답(§17.7-3), store의 `Answer` 전이. 이 재진입은 answer가 `by`가 누구든(human·maestro) 같다.

### 17.23 Goal·Task 표시 번호와 짧은 Goal 제목

**관측 (2026-10-09).** Goal·Task는 slug(`p2-attempt-continue`, `engine-test-flakes`)와 긴 제목으로만 보인다. Goal 제목은 범위 나열이 붙어 한 줄을 넘는다 (예: "attempt 실패 뒤 worktree를 확인하고 잇는다: engine flake 수정, 병합 tree gate 재실행·같은 attempt fix round, 다음 attempt의 worktree 이어받기 (§17.22)"). `docs/core/goals/` 41개 중 8개가 60자를 넘고 중앙값은 44자다. 사람이 Task를 가리킬 짧은 이름이 없다.

사용자 결정 (2026-10-09): Goal은 `G-<n>`, Task는 `T-<n>` 번호를 앞에 붙이고 `T-45 | <제목>`처럼 번호와 제목을 함께 보인다. Task 번호는 Goal마다 다시 세지 않고 전체에서 하나의 번호열이다. Goal 제목은 결과를 말하는 짧은 한 구절로 하고 범위 나열은 설명(`summary`)으로 뺀다. 기존 Goal 제목도 줄인다. 절 순서와 무관하게 §17.24와 함께 지금 등록한다.

#### 17.23-1 번호

- **저장.** `goals.seq`, `tasks.seq` (정수, 1부터, 각 표 안에서 유일). DB가 프로젝트마다 하나이므로(§5) 번호도 프로젝트마다 따로 센다. 다중 프로젝트 화면(§1.3, 나중 설계)에서 프로젝트를 구분하는 표기는 그때 정한다. slug `id`는 그대로 키다. 브랜치·worktree 경로·goal 파일·Telegram 키·`/task/<goal>/<task>` 주소·로그 머리줄(§4.1 표시 라벨)은 바꾸지 않는다.
- **부여.** `store.AddGoal`의 트랜잭션 안에서 Goal INSERT가 번호 `COALESCE(MAX(seq),0)+1`을 같은 문장(`INSERT … SELECT`)으로 정한다. 트랜잭션의 첫 쓰기 문장이 쓰기 lock을 잡으므로 `ui`의 `POST /goal/add`와 엔진의 Maestro `add_goal`이 겹쳐도 같은 번호가 나오지 않는다. Task는 Goal JSON의 `tasks` 순서대로 같은 방식으로 하나씩 받는다. 번호는 다시 쓰지 않는다 (Goal close·Task retry·`goal update`에도 그대로). Maestro `add_goal`, release fix Goal(§17.9), 예약 Goal `theora-briefer`(§17.13)도 같은 경로라 번호를 받는다. 새 DB에서는 `Open`이 만드는 예약 Goal이 `G-1`·`T-1`을 먼저 받으므로 사람이 등록한 첫 Goal은 `G-2`부터다 (예약 Goal은 지금처럼 화면에 보이지 않는다).
- **schema 예외 (§5의 셋째).** open 시 `PRAGMA table_info(goals)`·`table_info(tasks)`에 `seq`가 없으면 `ALTER TABLE … ADD COLUMN seq INTEGER`를 한다 (§16.2처럼 `duplicate column name`은 성공). 이어서 쓰기 트랜잭션 하나에서 `seq IS NULL`인 행만 채운다 (최댓값·대상 행을 읽기 전에 쓰기 lock을 먼저 잡는다. 예: `BEGIN IMMEDIATE`. 읽은 뒤 쓰기로 바꾸면 동시 opener의 전환이 실패할 수 있다): Goal은 `(created_at, rowid)` 순, Task는 (그 Goal의 `seq`, `created_at`, `rowid`) 순으로, 각 표의 현재 최댓값 뒤부터. 그 뒤 `CREATE UNIQUE INDEX IF NOT EXISTS goals_seq ON goals(seq)`와 `tasks_seq ON tasks(seq)`. 두 프로세스가 동시에 열어도 두 번째는 채울 행이 없다. `goals.summary`(17.23-2)도 같은 방식으로 `TEXT NOT NULL DEFAULT ''` 컬럼을 더한다. `schema.sql`의 `CREATE TABLE`에도 두 컬럼을 적어 새 DB는 처음부터 갖는다. 테이블 수는 그대로다.
- **표기.** `G-<n>`, `T-<n>` (대문자, 0 채움 없음). 번호와 제목을 한 줄에 함께 쓸 때는 `T-45 | <제목>`. 표에서는 번호 열과 제목 열을 따로 둔다.
- **CLI.** `status`의 표는 맨 앞에 `NO` 열(`G-19`·`T-45`)을 두고 기존 `ID`(slug) 열은 그대로 둔다. `<goal>`을 받는 인자(`status`, `usage`, `goal close`)는 `G-<n>`도, `<goal>/<task>`를 받는 인자(`log`, `task retry|answer|tell`)는 `T-<n>`도 받는다 (대소문자 무시). 없는 번호는 `unknown goal G-<n>`·`unknown task T-<n>`으로 exit 2. 해석은 store의 `GoalBySeq`·`TaskBySeq` 한 곳이다. **우선순위:** `<goal>` 인자가 기존 Goal slug와 정확히 같으면 slug다 (예전 slug `g-7`이 있을 수 있다). 아니고 `G-<n>` 형식(대소문자 무시)이면 번호다. `T-<n>`은 `/`가 없으므로 `<goal>/<task>`와 겹치지 않는다. slug 우선 규칙만 두고 `g-<n>` 모양의 id를 금지하지는 않는다 (기존 Goal의 `goal update`·`update_goal`이 같은 파서를 거친다).
- **Telegram (§17.11-4).** 메시지의 `<goal>/<task> <제목>`을 `T-<n> | <제목>`으로, Goal 완료를 `✅ G-<n> | <제목> 완료 (<n> Tasks)`로, `/status`의 Running·needs_input 줄의 Task 표기를 `T-<n>`으로 바꾼다. 키는 그대로다 (다시 보내지 않는다). 브리핑(§17.13) packet은 이번에 바꾸지 않는다.
- **콘솔.** `/api/snapshot`·`/api/task`·`/api/done`의 Goal·Task 항목에 `seq`, Goal에 `summary`를 더한다. 선행·후행 목록(`deps`·`before`·`after`)은 slug 그대로 두고, `/api/task`는 그 Task의 선행·후행 각각을 `{goal, id, seq, title, status}`로 담은 `related` 목록을 더한다 (snapshot은 done·closed Task를 빼므로 완료된 선행도 번호와 제목으로 보이게). 화면 표기는 §17.24가 정한다.

#### 17.23-2 짧은 Goal 제목과 설명

- Goal JSON(§10)에 선택 필드 `summary`(0–200자, 줄바꿈 없음)를 더한다. Goal `title`은 1–40자(rune)로 줄인다. Task `title`은 1–200자 그대로다. 검증은 `graph.ParseGoalSpec` 한 곳이므로 `goal add`·`POST /goal/add`·Maestro `add_goal`·`update_goal`·`goal update`가 모두 따른다. 이미 저장된 긴 제목은 읽을 때 다시 검증하지 않는다.
- `goal update`·Maestro `update_goal`은 `summary`도 고친다. JSON에 `summary` 키가 없으면 저장된 값을 그대로 두고, 빈 문자열이면 지운다 (Maestro packet의 등록 Goal JSON에는 summary가 없으므로 Task spec만 고친 `update_goal`이 설명을 지우지 않는다).
- **제목 규칙.** 결과를 말하는 한 구절. 범위 나열과 쌍점 뒤 목록은 쓰지 않고, 절 번호는 괄호로 끝에 둔다 (예: `attempt 실패 후 작업 이어하기 (§17.22)`). 나열은 `summary`로. `roles/maestro/agent.md`의 Goal 작성 문단에 이 규칙과 40자 상한을 적는다. release fix Goal 제목 `release fix <n>: PR #<pr>`은 이미 맞다.
- **기존 Goal.** 구현 Task가 `docs/core/goals/*.json`의 40자 넘는 Goal 제목을 이 규칙대로 줄이고 원래 제목을 `summary`로 옮긴다 (40자 이하인 제목은 그대로 두고 `summary`도 넣지 않는다). 병합 뒤 운영 세션이 등록된 Goal마다 `theora goal update <파일>`로 DB에 반영한다 (파일이 없는 Goal은 그대로 둔다).

#### 17.23-3 완료 조건과 변경 허용 경로

Task `display-ids` (§17.24의 `console-shell` 뒤). 완료 조건: `TestGoalSeqAssignedInOrder`(새 DB에서 예약 Goal이 `G-1`·`T-1`, 이어서 Goal 둘·Task 다섯 등록 → `G-2`·`G-3`, Task는 JSON 순서대로 `T-2`~`T-6`, 다시 open·close·retry·update 뒤에도 번호 그대로), `TestSeqArgumentPrefersSlug`(slug `g-7`인 옛 Goal과 seq 7인 다른 Goal이 함께 있을 때 `goal close g-7`·`status g-7`은 slug Goal, `G-7`이 아닌 번호 인자는 번호 Goal.), `TestSeqColumnsAddedToOldDB`(seq·summary 없는 옛 schema DB를 열면 컬럼이 생기고 `(created_at, rowid)` 순으로 채워지며 두 번째 open은 바꾸지 않음, 같은 DB를 두 store가 동시에 열면 두 Open이 모두 성공하고 번호가 겹치지 않음), `TestGoalTitleLimit`(41자 제목 거부, 40자 통과, `summary` 201자 거부·줄바꿈 거부), `TestGoalUpdateKeepsSummary`(`summary` 키 없는 update는 저장된 값 유지, 빈 문자열은 지움), `TestStatusShowsSeq`(`status` 첫 열 `G-n`·`T-n`), `TestSeqArguments`(`status G-1`·`log T-2`·`task retry T-3`이 slug 인자와 같은 결과, 없는 번호 exit 2), `TestTelegramUsesSeq`(needs_input·Goal 완료 메시지 문구, 키는 그대로), `TestSnapshotCarriesSeq`(`/api/snapshot`·`/api/task`·`/api/done`의 `seq`, Goal `summary`, `/api/task`의 `related`에 done 선행 Task의 seq·제목). `goal update` 기존 테스트는 summary를 포함해 통과. 변경 허용 경로: `core/graph/**`, `core/store/**`, `cmd/theora/*.go`, `roles/maestro/agent.md`, `docs/core/goals/*.json`(제목·summary만), `core/policy/**`(상한만), `docs/core/DESIGN.md`(§3.1 상한, §5 schema 블록과 예외 문단, §10 Goal JSON·`status` 줄, §17.11-4 메시지 표, §17.23). console 자산(`cmd/theora/console/`)은 바꾸지 않는다.

### 17.24 콘솔을 참고 화면에 맞춘다

**관측 (2026-10-08, 운영 세션).** §17.11-2의 기능은 다 있지만 생김새가 참고 화면(`.theora/console-ref/1~7.png`, 1440×900)과 많이 다르다: 상태마다 따로인 카드와 큰 여백, 글자 아이콘(◈ ▤ ✓), 작은 회색 카운터, 덮는 drawer식 상세, 4열 그리드의 큰 역할 폼. 차이 목록과 지금 화면 캡처는 `.theora/evidence/console-mockup-gap/`에 있다.

사용자 결정 (2026-10-09): 지금 데이터로 그릴 수 있는 것만 참고 화면대로 맞춘다. 여러 프로젝트 목록·전환, `새 프로젝트`, GitHub 계정·Merge gate·환경·위험 구역 설정, 기간 선택, 달러 비용·청구일, 샘플 데이터는 넣지 않는다. 구현 모델은 이미지를 읽지 못하므로 아래 글이 정본이다. 기능·경로·API는 §17.11-2·§17.20·§17.21 그대로이며 이 절은 배치와 생김새만 바꾼다 (§17.23의 번호 표기를 더한다).

#### 17.24-1 공통 생김새

- **토큰.** `:root`에 CSS 변수로 둔다. 밝은 테마: 배경 `#ffffff`, 보조 배경(사이드바·그룹 띠·표 머리) `#f7f7f8`, 선 `#e6e6ea`, 글자 `#1c1c1f`, 흐린 글자 `#8b8d98`, accent `#5b5bd6`(선택 행 배경 `#eeeefc`). 상태 색(배지 배경 / 점·글자): pending `#f1f1f3`/`#8b8d98`, ready `#e8f0fe`/`#3b7cf0`, running `#efedfd`/`#6e56cf`, blocked `#fdeced`/`#e5484d`, done·성공 `#e8f6ee`/`#2f9e5e`, 경고(한도 80% 이상) `#f5a524`. 어두운 테마는 같은 이름의 변수를 바꾼다 (배경 `#111113`, 보조 `#18181b`, 선 `#2a2a30`, 글자 `#ededef`, 흐린 글자 `#8b8d98`, accent `#7c7cf0`, 상태 배지 배경은 같은 색의 어두운 반투명). 테마 선택은 지금처럼 기억한다.
- **글꼴.** 본문 `"Pretendard", "Inter", "Segoe UI", "Malgun Gothic", system-ui, sans-serif` 13px, 표 머리 12px 흐린 글자. 번호·slug·경로·touches·commit·로그는 고정폭 `"JetBrains Mono", "Cascadia Mono", Consolas, monospace` 12px. 글꼴 파일을 받거나 넣지 않는다 (설치된 것만).
- **아이콘.** 선 아이콘 16px(`stroke: currentColor`, 두께 1.5)을 인라인 SVG로 JS에 둔다: 폴더(프로젝트), 세로 칸 셋(Task 보드), 체크(완료), 꺾은선(사용량), 톱니(설정), 사이드바 접기, 달(테마), 종(알림), 확대, 닫기, 새로고침. 외부 URL(글꼴·아이콘·스크립트)은 자산 어디에도 없다.
- **배지.** 둥근 알약(높이 20px, 좌우 8px, 12px 글자)에 앞 점 6px. 상태 문자열은 영어 그대로 (`pending`, `blocked` …).
- **버튼.** 기본은 테두리 버튼(배경색 바탕, 선 색 테두리, 높이 30px, 둥근 6px), 화면의 주 동작 하나만 accent 채움 버튼. 아이콘 버튼은 30×30 테두리 버튼.
- **표.** 행 높이 46px, 행 사이 선 하나, 머리는 보조 배경 12px 흐린 글자. 그룹 띠(보조 배경, `▾`/`▸`, 점, 그룹 이름 굵게, 개수 흐린 글자)가 같은 표 안에서 행 묶음을 접는다. 넘치는 칸은 말줄임(`…`)과 `title` 속성. 선택 행은 accent 연한 배경.
- **상대 시각.** `23m 전`, `1h 9m 전`, `2일 전`. 절대 시각은 `title`에.
- **오른쪽 상세 패널.** 표 오른쪽에 붙는 분할 패널(폭은 본문의 48%, 최소 520px, 왼쪽 경계선). 표는 좁아지며 덮이지 않는다. 패널 머리: 위 줄에 맥락(점 + 이름 + 고정폭 번호), 그 아래 제목 16px 굵게, 그 아래 배지 줄. 오른쪽 위에 확대(패널이 본문 전체)·닫기 아이콘 버튼. 탭은 밑줄형(선택 탭은 accent 2px 밑줄과 굵은 글자). 폭 900px 미만에서는 패널이 본문을 덮는다.

#### 17.24-2 틀 (사이드바·위쪽 막대)

- **사이드바 (펼침 240px).** 위: accent 정사각 로고 배지 `T`(28px, 둥근 8px) + `Theora` 굵게 / `로컬 콘솔` 흐린 글자, 오른쪽에 접기 아이콘 버튼. `탐색` 흐린 라벨 아래 아이콘+이름 메뉴 다섯(선택은 accent 연한 배경과 accent 글자). `프로젝트` 흐린 라벨 아래 현재 프로젝트 한 줄(이름 첫 글자 색 배지 20px + 이름, 누르면 프로젝트 화면). 아래쪽에 한도 카드(§17.11-3. 접힌 카드: 연결 점 + `<Provider> · <계정>`, 굵은 % + 창 라벨 칩. 펼치면 계정 카드 목록: 계정, 창 칩, %, 막대, 값이 있으면 `42.00M / 80.00M`, 리셋까지 남은 시간), 맨 아래 사용자 블록(원형 배지 + `로컬 사용자`).
- **사이드바 (접힘 56px).** 로고 배지, 펼침 버튼, 아이콘 메뉴(이름은 `title`), 아래 한도 점 하나(누르면 popover로 계정 카드 목록), 사용자 배지. 폭 1100px 미만에서는 자동으로 접힌다.
- **위쪽 막대 (높이 46px, 아래 선).** 왼쪽부터: 화면 제목 15px 굵게, (Task 보드만) Goal 선택(`select`, 항목 `G-<n> | <제목>`)과 검색, 상태 카운터(색 점 + 이름 + 굵은 수: `Blocked`·`Running`·`Ready`·`Pending`, 0도 보임) 뒤에 accent 글자 `완료 n →`. 오른쪽: release 칩(§17.21-3), 엔진 상태(점 + `stopped`/`재시작 중`. 실행 중이면 숨김, §17.26-2), `CLI status` 테두리 버튼(`/status`를 새 탭), 테마 아이콘 버튼, 종 아이콘 버튼(받은편지함 수 배지), 엔진이 멈췄으면 accent 채움 `엔진 시작`, 돌고 있으면 테두리 `엔진 정지`. `UI 재시작`은 조건이 참일 때만 테두리 버튼. 좁아도 한 줄을 유지하고 카운터부터 줄인다 (점과 수만 남김).
- **받은편지함.** 종을 누르면 오른쪽 위 popover(폭 380px, 최대 높이 60vh 스크롤): 항목마다 종류 표시(❓ 질문·⛔ blocked·🧭 Maestro·🚀 release·⚠ 계정), 굵은 `T-<n> | <제목>`(Task 항목), 흐린 본문 첫 두 줄, 상대 시각. 빈 상태는 `볼 것이 없습니다`. 항목 동작은 §17.11-2 그대로다.

#### 17.24-3 Task 보드·상세·완료

- **보드 표 (참고 화면 1).** 하나의 표, 그룹 띠 `Blocked → Running → Ready → Pending`(§17.11-2 순서, 빈 그룹은 숨김). 열: `Goal`(첫 줄 Goal 제목, 둘째 줄 고정폭 흐린 `G-<n>`; 폭 180px) / `ID`(고정폭 `T-<n>`, 64px) / `제목`(굵게) / `상태`(배지 + 흐린 보조 문구 §17.11-2. blocked는 배지 앞 붉은 `!` 원) / `Attempt` / `Touches`(고정폭 흐린, 쉼표로 이어 말줄임) / `갱신`(상대 시각). pending 보조 문구의 선행 Task는 `대기: T-3, T-4`.
- **상세 (참고 화면 4).** 행을 누르면 17.24-1의 분할 패널. 표는 `Goal`·`ID`·`제목`·`상태` 열만 남긴다. 머리: 맥락 줄 `● G-<n> · <Goal 제목>`, 제목 `T-<n> | <제목>`, 배지 줄(상태 배지 + 고정폭 `attempt 3` 칩), 오른쪽에 `재시도` 테두리 버튼(조건은 §17.11-2 그대로). `답변`·`지시`는 배지 줄 아래 접히는 입력 칸에 있다 (§17.25-8). 탭 `로그 / 개요`.
  - **로그.** 선 테두리 상자(보조 배경, 둥근 8px) 안 고정폭 12px. run 머리줄은 굵게(§17.11-2 형식, 열린 run은 accent 왼쪽 막대). event 줄은 `시각(흐림) [kind 칩] 요약`. kind 칩은 연한 배경 고정폭 11px: `stage_start` 파랑, `model_request`·`model_response` accent, `tool_call`·`tool_result` 회색, `note` 청록, `needs_input`·실패 빨강. `원본` 테두리 작은 버튼(켜면 accent)은 로그 탭일 때 탭 줄 오른쪽 끝에 있다 (§17.25-8).
  - **개요.** 키-값 줄(흐린 키 120px): `Task` slug(`<goal>/<task>` 고정폭, 브랜치·worktree 이름의 근거), 선행·후행(`T-<n> | <제목>`, 누르면 그 Task 상세), touches, merged_commit, spec(접힘, 펼치면 원문 고정폭). 그 아래 run 표(§17.11-2 열). 맨 아래 `Goal 닫기`는 붉은 테두리 버튼.
- **완료.** 같은 표 생김새. 열: `Goal`(제목 + `G-<n>`, closed면 `closed` 배지) / `ID` / `제목` / `Attempt` / `Commit`(고정폭 12자) / `완료`(상대 시각). 검색과 50개씩 페이지(아래 `이전`·`다음` 테두리 버튼과 `1–50 / 120`). 행을 누르면 보드와 같은 상세 패널.

#### 17.24-4 프로젝트·사용량·설정

- **프로젝트 (참고 화면 5).** 위쪽 막대 제목 옆에 흐린 요약 `Goal n · 실행 n · 대기 n`, 오른쪽 `Goal 추가` 테두리 버튼(새 프로젝트 버튼 없음). 왼쪽 표: `프로젝트`(색 점 + 이름) / `경로`(고정폭) / `진행`(`9/14` + 흐린 `64%`) / `실행` / `대기`. 첫 행이 선택된 채로 오른쪽 패널이 열려 있다: 맥락 줄(점 + 이름), 제목(이름), 배지 줄(엔진 상태 배지 + `9/14` 칩), 탭 `목표 / 개요`. 목표 탭: Goal 표 `Goal`(첫 줄 `G-<n> | <제목>` 굵게, 둘째 줄 흐린 `summary`, 비었으면 slug) / `상태`(`open` accent·`done` 초록·`closed` 회색 배지) / `진행`(`4/7`), 그 아래 release 카드(§17.21-3, `id="release"`, 테두리 카드). 개요 탭: 키-값(경로, 통합 브랜치, release 브랜치, 설정 파일 경로).
- **사용량 (참고 화면 6).** 위쪽 막대: 제목, 분절 버튼(`Goal별 / 역할별 / 계정별 / 모델별`. 계정별은 §17.37에서 설정 Provider 계정 표로 옮겼다, 회색 틀 안 선택 칸 배경색), 흐린 요약 한 줄(§17.11-2 지표 순서 `uncached 입력 · 전체 입력 · 출력 · run n`, 모델별은 `응답 n`). 기간 선택·달러 없음.
  - Goal별·역할별·모델별: 같은 표 생김새. Goal별 첫 열은 `G-<n> | <제목>`. 막대는 행 안 얇은 accent 막대(높이 6px).
  - 계정별: provider 그룹 띠(색 점 + `Codex`·`Claude`·`xAI` + 계정 수). 계정 행: `계정`(첫 줄 표시 이름, 둘째 줄 고정폭 흐린 key) / `사용량`(창마다 한 줄: 창 칩 `5h`·`1주`, 막대(80% 이상이거나 severity가 normal이 아니면 경고색), 굵은 %, 값이 있으면 흐린 `42.00M / 80.00M`) / `리셋`(창 칩 + `3h 12m 후`). 계정 없는 provider는 흐린 한 줄 `계정 없음 · theora login --provider <p>`(고정폭)과 설정 링크. 행을 누르면 오른쪽 패널: 맥락 줄 `<Provider> · <plan>`, 제목 계정 이름, 탭 하나 `분석`. 창마다 `쿼터 · <라벨>` + 오른쪽 큰 굵은 %, 막대, 흐린 값 줄. 그 아래 키-값(플랜, credits(Codex), `리셋 · <라벨>` = `3h 12m 후 · 2026-10-07 02:58`, 관측 시각, 마지막 조회 오류). 청구일은 없다.
- **설정 (참고 화면 2·3).** 사이드바 오른쪽에 둘째 메뉴 열(폭 200px, 오른쪽 선): `Provider 계정 / Role·모델 / 알림`. 본문 머리: 탭 제목 15px 굵게, 그 아래 고정폭 흐린 설정 파일 경로와 "실행 중인 엔진에는 다음 시작이나 재빌드 교체 때 적용", 오른쪽에 `저장`(바뀐 것이 있을 때만 켜지는 accent 채움).
  - **Provider 계정.** provider 그룹 띠(점 + 이름, 오른쪽에 accent 채움 `계정 추가`). 표: `계정`(첫 줄 표시 이름, 둘째 줄 고정폭 key) / `상세`(상태 배지, 토큰 만료·구독 만료 흐린 글자, 경고색 규칙 §17.14-4) / 동작(↑·↓ 아이콘 버튼, 붉은 테두리 `연결 해제`). `login_error`는 그룹 띠 아래 붉은 글자 한 줄.
  - **Role·모델.** 역할 카드는 테두리·둥근 10px이며 설정 본문 900px 이상이면 두 열, 미만이면 세로 한 열(카드 폭 최대 560px)이다 (§17.26-4). 카드 머리: 역할 이름 굵게 + 흐린 설명(§17.11-2 문구), 상속이면 흐린 `<역할> 설정을 따름`. 목록 항목 한 줄씩: fast mode면 ⚡ 아이콘, 모델 이름 버튼(16px 굵게 + ` ›`, 아래 흐린 provider), effort 슬라이더(accent, 왼쪽에 현재 단계 이름 accent 글자, 예 `High`), 소진·거부 배지(§17.11-2). 모델 이름을 누르면 그 항목 아래에 편집 칸이 펼쳐진다: provider 선택, 모델 입력과 후보, fast mode 토글, 접힌 `고급`(`context_tokens`), `↑`·`↓`·`삭제`. 카드 아래 흐린 글자 버튼 `+ 모델 추가`. 동작·저장 규칙은 §17.11-2·17.11-6 그대로다.
  - **알림.** 같은 카드 생김새로 §17.11-2의 Telegram 항목.

#### 17.24-5 완료 조건과 변경 허용 경로

Node 기반 브라우저 테스트는 쓰지 않는다 (2026-10-08 사용자 결정). 각 Task는 Go `httptest`로 API·HTML 구조와 정적 자산 문자열을 검사한다. Goal이 끝나면 운영 세션이 실제 DB로 1440×900 밝은·어두운 테마와 좁은 화면(390px)을 참고 화면과 비교해 `.theora/evidence/console-mockup-20261009/`에 캡처를 남기고, 어긋난 것은 후속으로 고친다.

1. **`console-shell`** (17.24-1·2). 완료 조건: `TestConsoleAssetsOffline`(console 자산에 `http://`·`https://`·`@import`·외부 `url(` 참조 없음), `TestConsoleThemeTokens`(console.css `:root`에 17.24-1의 변수들이 있고 어두운 테마 블록이 같은 이름을 다시 정의), `TestConsoleShellMarkup`(index.html·views.js에 메뉴 다섯·접기 버튼·한도 카드·카운터 넷·`href="/status"`의 `CLI status`·종 버튼이 있고, 글자 아이콘 ◈ ▤ ▥ ⚙가 자산에 없음). 기존 console 테스트는 그대로 통과 (셀렉터가 바뀌면 같은 PR에서 테스트를 맞춘다). 변경 허용 경로: `cmd/theora/console/**`, `cmd/theora/console*_test.go`.
2. **`display-ids`** (§17.23, 의존 1). 17.23-3.
3. **`console-board`** (17.24-3, 의존 2). 완료 조건: `TestConsoleLabelsUseSeq`(views.js에 `taskLabel`·`goalLabel` 함수가 있고 보드·상세·완료·받은편지함·Goal 선택이 Task·Goal 표기를 이 둘로만 만든다 — 자산 문자열 검사: `<goal>/<task> ` 형태의 표기 조립이 없음), `TestDetailOverviewShowsSlug`(개요 탭이 slug 줄을 그린다 — 자산 문자열과 `/api/snapshot` Task 항목의 `goal`·`id`), `TestBoardTableMarkup`(보드가 하나의 `table`과 그룹 띠 행 `tr.group`으로 그려지고 상태별 카드 클래스가 자산에 없음). 변경 허용 경로: `cmd/theora/console/**`, `cmd/theora/console*.go`, `cmd/theora/console*_test.go`.
4. **`console-pages`** (17.24-4, 의존 3). 완료 조건: `TestProjectsGoalRowsShowSummary`(프로젝트 Goal 표가 `summary`를 쓰고 비었으면 slug — 자산 문자열과 API), `TestUsageAccountPanelFields`(계정 패널이 `/api/quotas`의 플랜·credits·리셋·관측·오류를 그리고 `청구일` 문자열이 자산에 없음), `TestSettingsSecondNav`(설정 둘째 메뉴 셋이 있고 `GitHub 계정`·`Merge gate`·`위험 구역` 문자열이 자산에 없음). 기존 설정 저장 테스트는 그대로 통과. 변경 허용 경로: `cmd/theora/console/**`, `cmd/theora/console*.go`, `cmd/theora/console*_test.go`.

### 17.25 콘솔 확인 뒤 결함 (2026-10-09)

**관측 (2026-10-09, `p2-console-mockup` 뒤 실제 DB 확인).** 캡처와 목록은 `.theora/evidence/console-mockup-20261009/README.md`(1~9)다. (1) 로그 시각 칸이 `오후 5:00:40`으로 두 줄로 꺾인다. (2) gate 명령의 `tool_result` event 요약이 날 JSON이다: 엔진은 `gate.CommandResult`를 그대로 직렬화하고(`Argv`·`ExitCode`·`Stdout`·`Stderr`·`Duration`, `Stdout`은 `[]byte`라 base64) `engine.BriefEventSummary`는 소문자 `stdout`만 찾으므로 payload 전체를 자른다. (release의 git·gh 기록은 소문자 `argv`·`exit_code`·문자열 `stdout`이라 해당하지 않는다.) (3) 프로젝트 화면 Goal 표와 사용량 Goal별 탭이 slug 순이다 (`store.Goals`의 `ORDER BY id`). (4) 설정을 처음 열거나 메뉴를 바꾸면 5~10초 빈 화면이다: `/api/settings`가 응답 전에 codex·xai 모델 후보를 네트워크로 차례로 묻는다(각 10초 상한). (5) 390px에서 완료 표의 `제목` 칸이 폭 0으로 접히고 머리가 `Attempt`와 겹친다. (6) 완료 표 ID 칸이 테두리 버튼(`taskLink`)으로 그려진다, Provider 계정 그룹 표들의 열 폭이 서로 다르다, Provider 계정 맨 아래 `UI 종료` 버튼이 남아 있다. 사용자 추가 (7) 사이드바 한도 목록을 펼쳐 내려 두면 SSE `changed`마다 `quotas()`가 `#quota-card` 전체를 다시 그려 스크롤이 맨 위로 돌아간다. (8) 한도 목록의 새로고침은 글자 없는 아이콘 버튼으로, 따로 있는 `<provider> 선택` 버튼은 없애고 계정 카드를 누르면 그 계정이 선택된다. (9) 리셋 표시는 남은 시간 `4일 3시간 후`와 절대 시각 `10/14 12:47`을 함께 보인다.

기능·경로는 §17.11-2·§17.24 그대로이며 아래만 바꾼다. 상대 시각 규칙(§17.24-1)은 리셋 표시(17.25-6)를 빼고 그대로다.

#### 17.25-1 시각 표기

- `views.js`에 `clock(at)` = 지역 시각 24시간 `HH:MM:SS`(두 자리 0 채움)와 `stamp(at)` = `YYYY-MM-DD HH:MM`(24시간, 0001·빈 값은 `—`)을 둔다. `Intl`·`toLocale*String`으로 시각을 만들지 않는다 (숫자 천 단위 구분의 `toLocaleString`은 그대로).
- 로그 event 줄의 시각은 `clock`, `title`은 `stamp`. 시각 칸은 `white-space: nowrap`, 고정폭.

#### 17.25-2 명령 결과 요약

- `engine.BriefEventSummary`의 `tool_result`가 payload 최상위에 `Argv`(문자열 배열)와 `ExitCode`(정수)를 함께 가지면 명령 결과로 본다: 글은 `<argv를 공백으로 이은 것> · exit <n>`에 `Duration`(나노초 정수)이 0보다 크면 ` · <time.Duration.Round(time.Second).String()>`(예 `go test ./... · exit 0 · 2m3s`), 160자에서 자른다. label은 exit 0이면 `결과`, 아니면 `실패`. `Stdout`·`Stderr`는 요약에 넣지 않는다 (`원본` 보기와 gate 출력 파일에 있다). 그 밖의 `tool_result`(agent tool의 `output`·`stdout` 등)는 지금 그대로다. 콘솔과 briefer 로그 tool이 같은 함수를 쓰므로 둘 다 바뀐다.
- `views.js eventChip`은 label `실패`도 오류 색으로 칠한다.

#### 17.25-3 Goal 순서

- `/api/snapshot`의 `goals`는 열린 Goal(상태가 `done`·`closed`가 아닌 것)이 먼저, 그 안과 나머지 안에서 각각 `seq` 큰 것(최근)부터. `seq`가 0이면 각 묶음 맨 뒤 slug 순. 프로젝트 Goal 표·보드 Goal 선택은 이 순서를 그대로 쓴다. `tasks` 순서와 `store.Goals`(CLI `status`가 쓰는 slug 순)는 바꾸지 않는다.
- `/api/usage?by=goal`의 `rows`도 같은 순서다. 목록에 없는 id(예약 Goal 등)는 맨 뒤 slug 순. `total`은 그대로.

#### 17.25-4 설정의 모델 후보는 나중에 채운다

- `/api/settings`는 네트워크를 쓰지 않는다: `models`는 provider마다 보관 목록과 지금 설정된 역할 모델을 합쳐(중복 없음, 정렬) `{id,context_tokens,listed}`로 돌려준다. 창은 표와 보관 Codex 카탈로그이며 조회 전 listed는 전부 false다. `c.models`를 부르지 않고 `status`도 없다. `models_shown`은 설정 배열 그대로다 (§17.31).
- 새 `GET /api/settings/models`(GET 허용 경로·`Sec-Fetch-Site` 검사는 `/api/settings`와 같고, `ui.go`에서 `/api/settings`처럼 `control`의 handler로 보내 주입된 `c.models`를 쓴다): `{"codex":[{id,context_tokens,listed}],"claude":[…],"xai":[…],"status":{codex:{ok,error?},claude:{ok,error?},xai:{ok,error?}}`. codex·claude·xai 후보 조회(`c.models`)는 차례로 하고(goroutine을 더하지 않는다, §3.2) 각 10초 상한·NoRefresh는 그대로, 결과에 설정된 역할 모델을 합쳐 정렬한다. 실패는 설정값만 남기고 listed false와 scrub한 한 줄 사유를 보낸다. 성공한 빈 목록은 ok true다. Codex 카탈로그와 목록은 프로세스 메모리에 마지막 것만 보관한다 (§17.31). 화면은 이 응답을 기다리지 않으므로 느려도 빈 화면이 되지 않는다.
- `console.js`: 설정은 `/api/settings`만 받아 바로 그린다. Role·모델 탭이면 그린 뒤 `/api/settings/models`를 페이지당 한 번 받아 `state.settings.models`에 넣고 각 항목의 `datalist`만 후보의 `.id`로 다시 채운다 (입력값·편집 중인 카드·저장 버튼 상태는 건드리지 않는다). §17.31의 선택형 화면에서는 `새 모델 갱신` 버튼으로 이 페이지당 한 번 규칙을 명시적으로 다시 실행한다. 실패하면 조용히 설정된 모델만 남긴다. Provider 계정·알림 탭은 후보를 받지 않는다.

#### 17.25-5 좁은 화면과 작은 결함

- 폭 640px 미만(`@media (width < 640px)`): 완료 표는 `ID`·`제목`·`완료`만, 보드 표는 `ID`·`제목`·`상태`만 보인다. 숨길 칸(머리와 칸 모두)에 `narrow-hide` 클래스를 붙인다. `제목` 칸은 최소 폭 120px, 표는 가로로 넘치지 않는다.
- 완료 표 ID 칸은 보드처럼 고정폭 흐린 글자(`clipped(taskLabel(t,false))`)이며 버튼이 아니다 (행 전체가 상세를 연다).
- Provider 계정 그룹 표는 같은 열 폭: `table-layout: fixed`, `계정` 34%, `동작` 200px, `상세`는 나머지.
- 설정 본문의 `<hr>`와 `UI 종료` 버튼을 없앤다 (`POST /ui/stop` 경로는 그대로).

#### 17.25-6 한도 목록 (사이드바)

- **스크롤 유지.** `quotas()`는 새 HTML이 직전에 그린 것과 같으면 DOM을 건드리지 않는다. 다르면 `#quota-list`의 `scrollTop`과 펼침 상태를 기억했다가 다시 그린 뒤 되돌린다. 접힌 사이드바의 popover도 같다.
- **새로고침.** `#quota-list` 머리 오른쪽의 30×30 아이콘 버튼(`icons.refresh`, 글자 없음, `aria-label`·`title` `한도 새로고침`). 조회 중에는 `disabled`·`aria-busy="true"`·`title` `조회 중…`이고 아이콘이 돈다 (`prefers-reduced-motion: reduce`면 돌지 않음). 엔진이 꺼져 있으면 지금처럼 `disabled`·`엔진이 꺼져 있음`.
- **선택.** `<provider> 선택` 버튼을 없앤다. 계정 카드는 `data-quota="<계정 key>"`이고 누르거나 Enter·Space를 누르면(`tabindex="0" role="button"`) 그 계정이 접힌 카드에 보이는 계정이 된다 (`localStorage` `quota`에 key). 선택된 카드는 accent 테두리. 카드 안 링크(`계정 연결 설정 →`)는 링크로 동작한다. `quotaChoice(rows, choice)`는 key가 같은 행, 없으면 choice를 provider로 보고 지금 규칙(연결된 active 계정, 첫 계정), 그것도 없으면 첫 행이다 (예전에 provider를 기억한 값도 그대로 쓴다).
- **리셋 표시.** `views.js resetText(at)` = `<남은 시간> 후 · <MM/DD HH:MM>`. 남은 시간은 1일 이상이면 `n일 n시간`(시간 0이면 `n일`), 1시간 이상이면 `n시간 n분`(분 0이면 `n시간`), 그 아래는 `n분`(1분 미만은 `1분 이내`). 이미 지났으면 `리셋 지남 · <MM/DD HH:MM>`, 값이 없으면(0001·빈 값) `—`. 사이드바 창 줄(`quotaWindows`, 계정 카드도 이것으로 창을 그린다), 사용량 계정별 표의 `리셋` 칸, 계정 패널의 `리셋 · <라벨>` 값이 모두 이것을 쓴다. 계정 카드의 창별 `<라벨> 리셋 <절대 시각>` 줄은 창 줄과 겹치므로 없앤다.

#### 17.25-7 완료 조건과 변경 허용 경로

Node 기반 브라우저 테스트는 쓰지 않는다 (2026-10-08 사용자 결정). Go `httptest`의 API 응답과 제공되는 정적 자원 문자열로 단언한다. Goal이 끝나면 운영 세션이 새 바이너리의 UI로 1440×900 밝은·어두운 테마와 390px에서 1~9를 다시 확인하고 캡처를 `.theora/evidence/`에 남긴다.

1. **`console-data`** (17.25-2·3·4). 완료 조건: `TestBriefEventSummaryCommand`(`core/engine`: `gate.CommandResult`를 `json.Marshal`한 payload — `Stdout`에 여러 줄 — 의 label `결과`와 글 `go test ./... · exit 0 · 2m3s`, ExitCode 1이면 label `실패`, `Duration`이 0이면 ` · exit 0`에서 끝남, 글에 stdout 내용과 base64가 없음, 기존 agent `tool_result` 요약은 그대로), `TestConsoleGoalOrder`(차례로 등록한 Goal 넷 — 첫째 done, 둘째 open, 셋째 closed, 넷째 open — 으로 `/api/snapshot` `goals`가 넷째·둘째·셋째·첫째, `/api/usage?by=goal` `rows`가 같은 순서), `TestConsoleSettingsSkipsModels`(`c.models`가 불리면 실패하는 함수로 `/api/settings`가 설정된 모델만 돌려줌, `/api/settings/models`는 `c.models` 결과와 설정 모델을 합쳐 돌려줌, `console.js`에 `/api/settings/models`가 있음). `/api/settings`의 `models`가 후보를 담는다고 단언하던 기존 테스트는 새 경로로 옮긴다. 변경 허용 경로: `core/engine/brief_log.go`, `core/engine/brief_log_test.go`(새 파일 가능), `cmd/theora/console*.go`, `cmd/theora/ui.go`(`/api/settings/models`를 `control`로 보내는 줄만), `cmd/theora/telegram_settings.go`, `cmd/theora/console/console.js`·`views.js`(17.25-2의 `eventChip`, 17.25-4의 받기만), `cmd/theora/console*_test.go`, `cmd/theora/telegram*_test.go`.
2. **`console-view`** (17.25-1·5·6·8, 의존 1). 완료 조건: `TestConsoleClockFormat`(자산에 `toLocaleTimeString`·`toLocaleDateString`이 없고 `views.js`가 `clock`·`stamp`를 `getHours`·`padStart`로 만들며 로그 줄이 `V.clock(`을 씀, `console.css`의 로그 시각 규칙에 `nowrap`), `TestConsoleNarrowTables`(`console.css`에 `@media (width < 640px)`의 `narrow-hide` 숨김, `doneTable`·`boardTable`·`taskRow`의 Goal·Attempt·Commit·Touches·갱신 칸에 `narrow-hide`가 있고 완료 칸에는 없음), `TestConsoleSmallFixes`(`doneTable`이 `taskLink`를 쓰지 않음, `provider-table`에 `table-layout:fixed`, 자산에 `UI 종료` 없음), `TestQuotaListControls`(자산에 ` 선택</button>` 없음, 새로고침 버튼에 `aria-label="한도 새로고침"`이 있고 버튼 안에 글자 없음, 계정 카드에 `data-quota=`와 `tabindex="0"`, `quotas()`에 직전 HTML 비교와 `scrollTop` 되돌림), `TestQuotaResetText`(`views.js`에 `export function resetText`와 `일`·`시간`·`분`·`리셋 지남`, `quotaWindows`·`accountUsage`·`accountPanel`이 `resetText(`를 쓰고 `quotaDetails`는 창을 `quotaWindows(`로만 그리며 창별 `리셋 ${esc(stamp(` 줄이 없음, 자산에 `리셋 ${relative(` 꼴이 없음), `TestDetailPanelLayout`(`console.css`의 `#detail` 규칙에 `overflow:hidden`과 세로 flex, `#detail-log` 규칙에 `flex:1`과 `overflow:auto`, `#detail`·`#detail-log`·`#detail-overview`·`#detail.expanded` 규칙(900px 미만 미디어 규칙 안 포함)에 `calc(100vh`가 없음 — 설정 화면 등 다른 규칙은 검사하지 않는다, 자산에 `id="log-tools"`가 없음, `index.html`의 탭 `nav` 안에 `id="raw"`, `console.js`가 탭 전환 때 `raw` 버튼의 `hidden`을 바꿈, 상세 머리에 `<details id="task-compose"`와 그 안 `.compose-row`에 `task-message`와 `answer`·`tell` 동작 버튼, `localStorage`의 `compose`). 기존 console 테스트는 셀렉터가 바뀌면 같은 PR에서 맞춘 뒤 통과. 변경 허용 경로: `cmd/theora/console/**`, `cmd/theora/console*_test.go`.

#### 17.25-8 Task 상세 패널 배치 (사용자 추가, 2026-10-09)

**관측.** 상세 패널(`#detail`)이 통째로 스크롤되고(`overflow:auto`) 그 안의 로그 상자(`#detail-log`, `max-height: calc(100vh - 290px)`)도 스크롤해 오른쪽에 스크롤 막대가 둘 생긴다. `원본` 버튼이 탭 줄 아래 따로 한 줄을 차지하고, `답변 · 지시` 입력칸은 배지 줄의 `지시`·`답변` 버튼과 떨어져 큰 칸으로 늘 펼쳐져 있다.

- **스크롤 하나.** `#detail`은 높이가 본문에 맞는 세로 flex이고 자신은 스크롤하지 않는다(`overflow: hidden`). 머리(맥락·제목·배지 줄), 입력 칸, 탭 줄은 고정이고, 보이는 탭 본문(`#detail-log` 또는 `#detail-overview`)만 `flex: 1; min-height: 0; overflow: auto`로 남은 높이를 채운다. `calc(100vh …)` 높이 계산은 없앤다. 확대·900px 미만 덮기에서도 같다. 로그의 "맨 아래면 따라가기" 규칙(§17.11-2)은 `#detail-log` 기준 그대로다.
- **`원본`은 탭 줄 오른쪽.** `#raw` 버튼을 탭 줄(`#detail nav`) 안 오른쪽 끝으로 옮기고 따로 있던 `#log-tools` 줄은 없앤다. `로그` 탭일 때만 보이고 `개요` 탭이면 `hidden`. 동작(켜면 accent, `aria-pressed`)은 그대로다.
- **입력 한 줄과 접기.** 답변·지시 입력은 배지 줄 아래 `<details id="task-compose">` 한 칸이다. `summary`는 `답변 · 지시`(흐린 글자, `▸`/`▾`). 펼치면 한 줄(`.compose-row`, flex): 왼쪽 `textarea#task-message`(`flex: 1`, 2줄 높이, 세로 크기 조절만), 오른쪽에 그 Task에서 쓸 수 있는 보내기 버튼 — needs_input blocked면 accent 채움 `답변`, running이면 테두리 `지시` (조건은 §17.11-2 그대로). `재시도`는 텍스트가 필요 없으므로 배지 줄 오른쪽에 남는다. 쓸 수 있는 보내기 동작이 없고 입력이 비었으면 `#task-compose`를 숨긴다. 처음 상세를 열 때 `답변`을 쓸 수 있으면 펼친 채, 아니면 직전 펼침 상태(`localStorage` `compose`, 없으면 접힘)로 연다. SSE 갱신은 `#task-compose`·`textarea` 노드와 입력 중인 글, 펼침 상태를 바꾸지 않는다 (지금 `task-message` 규칙과 같다).

### 17.26 콘솔 정리 (위쪽 막대·엔진 버튼·사용량 기본 탭·Role 두 열)

**사용자 요청 (2026-10-09, `p2-console-polish` 확인 뒤).** (1) release할 것이 없을 때 위쪽 막대의 `Release · 보낼 변경 없음` 칩은 필요 없다. (2) 위쪽 막대의 `● running`도 필요 없다. (3) `엔진 정지`·`엔진 시작`을 누르면 `저장되었습니다.`가 뜨고, 버튼과 상태는 페이지를 새로고침해야 바뀐다 — 문구 없이 화면이 스스로 바뀌어야 한다. (4) 사용량은 `계정별` 탭이 기본이다. (5) 설정 Role·모델은 카드를 한 열로 쌓아 오른쪽이 비므로 두 열로 놓는다.

**원인 (3).** `writeAction`은 `ui-stop`·`ui-restart`가 아닌 모든 동작 뒤에 `저장되었습니다.`를 쓴다. 엔진 정지는 신호 파일을 쓰고 바로 200을 돌려주며, 시작은 자식 프로세스를 띄우자마자 200이다. 그 직후 `refresh()`의 snapshot은 아직 이전 상태이고, 엔진 상태가 실제로 바뀌는 때는 UI의 wake 연결 감시(재시도 10초·대체 60초) 뒤의 SSE `engine`에 달려 있어 바로 다시 그려지지 않는다.

#### 17.26-1 release 칩

- `views.js releaseChip`은 `state`가 `nothing_to_release`이면 `null`이다 (칩을 숨긴다). 다른 상태와 24시간 규칙(§17.21-3)은 그대로다. 프로젝트 화면 release 카드는 지금처럼 그린다.

#### 17.26-2 엔진 상태와 버튼

- 위쪽 막대 `#engine`은 엔진이 `running`이고 `restarting`이 아니면 비우고 숨긴다. `stopped`·`재시작 중`은 지금처럼 점과 글자로 보인다. 지금 상태 글자에 있던 `title`(revision·UI·restarts·last exit·pid)은 엔진 동작 버튼(`엔진 정지`/`엔진 시작`)의 `title` 앞쪽으로 옮긴다 (Ctrl+C 안내 문장은 그 뒤에 그대로).
- `engine-start`·`engine-stop`은 성공해도 `#notice`에 아무것도 쓰지 않는다 (실패는 지금처럼 오류 문구). 다른 동작의 `저장되었습니다.`는 그대로다.
- 요청이 성공하면 버튼을 `disabled`로 두고 글자를 `시작 중…`/`정지 중…`로 바꾼 뒤, 1초마다 `refresh()`로 snapshot을 다시 받아 엔진 상태가 목표(`engine-start`면 `state` `running`이고 `restarting` 아님, `engine-stop`이면 `stopped`)가 되면 멈추고 그 snapshot으로 버튼·상태를 그린다. 30초 안에 되지 않으면 멈추고 그때 snapshot대로 그린다 (`#notice`에 `엔진 상태가 아직 바뀌지 않았습니다`). 기다리는 중 SSE 갱신이 버튼을 다시 그려도 `시작 중…`/`정지 중…` 표시를 유지한다 (`state.enginePending`).

#### 17.26-3 사용량 기본 탭

- `/usage` 첫 화면은 `계정별` 탭이다 (`state.usage` 처음 값 `account`. §17.37에서 계정별 탭을 없애 처음 값은 `goal`). 다른 탭으로 바꾸는 동작과 위쪽 요약(`/api/usage?by=goal`의 합계)은 그대로다.

#### 17.26-4 Role·모델 두 열

- `.settings-body`를 container(`container-type: inline-size`)로 두고, 본문 폭이 900px 이상이면(`@container (width >= 900px)`) `.role-grid`는 flex 행과 독립 `.role-col` 두 열(각 열 `display:flex; flex-direction:column; gap:16px; flex:1 1 0; min-width:0`, 전체 최대 폭 1,136px, 간격 16px, 카드 위쪽 정렬)이다. 왼쪽은 Implementer·Maestro, 오른쪽은 Reviewer·Briefer이고 Babysitter는 렌더할 때 예상 높이(카드마다 2 + 모델 줄 수)가 낮은 열의 아래에 붙는다(같으면 왼쪽). 렌더 사이에는 열이 고정이라 한쪽을 펼쳐도 다른 쪽은 움직이지 않는다. 그보다 좁으면 `.role-col { display: contents }`로 wrapper를 없애고 한 열 grid(최대 560px)에 카드 order 1~5로 Implementer·Reviewer·Maestro·Briefer·Babysitter를 놓는다 (§17.31-2). 보일 모델 카드는 `.role-grid` 밖 위의 전체 폭 카드다. 1440×900에서 본문은 약 950px라 두 열이 된다 (사이드바 240px·설정 메뉴 200px).

#### 17.26-5 완료 조건과 변경 허용 경로

Node 기반 브라우저 테스트는 쓰지 않는다 (2026-10-08 사용자 결정). Goal이 끝나면 운영 세션이 새 UI로 1~5를 실제로 확인한다.

1. **`console-tidy`** (17.26-1~4). 완료 조건: `TestConsoleTopBarQuiet`(`views.js releaseChip`/`releaseShown`이 `nothing_to_release`를 숨기는 분기를 가짐, `console.js header`가 running·재시작 아님일 때 `#engine`을 숨기고 revision `title`을 엔진 버튼에 둠), `TestConsoleEngineActionWaits`(`console.js`에 `enginePending`, `시작 중…`·`정지 중…`, 1초 간격 다시 받기와 30초 상한, `engine-start`·`engine-stop`에서 `저장되었습니다.`를 쓰지 않는 분기, 목표 판정 — start는 `state==='running'`이고 `!restarting`, stop은 `state==='stopped'` — 이 한 함수에 있고 도달·시간 초과 두 경우 모두 `enginePending`을 지우는 분기, `header`가 `enginePending`이 있으면 버튼을 `disabled`와 pending 글자로 그리는 분기), `TestConsoleUsageDefaultAccount`(`console.js` 처음 상태에 `usage:'account'`), `TestRoleGridTwoColumns`(`console.css`에 `.settings-body`의 `container-type:inline-size`, `@container (width >= 900px)` 안 `.role-grid`의 `repeat(2,minmax(0,1fr))` 두 열 규칙, 그 밖의 한 열 `max-width:560px` 규칙). 기존 테스트(`console_mockup_test.go`의 `.role-grid` 문자열 등)는 새 규칙에 맞춰 고친 뒤 통과. 변경 허용 경로: `cmd/theora/console/**`, `cmd/theora/console*_test.go`.

### 17.27 release PR의 head는 전용 브랜치다

> p2-goal-branch로 대체됨: [설계 정본](../design/p2-goal-branch.md).

**관측 (2026-10-08, 코드 확인).** §17.9의 release PR은 통합 브랜치 자체를 head로 연다 (`gh pr create --base <release> --head <branch>`, `core/engine/release_run.go` `releasePR`). Task 병합은 §16.7-1에 따라 곧바로 `<remote>/<branch>`를 push하므로, release가 시작된 뒤 다른 Goal의 Task가 병합되면 PR head가 움직이고 7의 `headRefOid` 검사가 `head_moved`로 끝난다. 리뷰가 `pass`였어도 그 리뷰는 버려지고, 다음 (a)의 release는 `merge-base(<remote>/<release>, head)..head` 전체 — 이미 `pass`를 받은 부분까지 — 를 다시 리뷰한다. 첫 실제 release(PR #511)의 diff는 14,209줄이었고 reviewer run 하나가 10분 이상 걸렸다. Task가 이어서 병합되는 동안에는 이것이 반복될 수 있고 release가 끝내 병합되지 못할 수도 있다. 반대로 release 리뷰가 끝날 때 다른 Task가 아직 구현 중이면 head가 그대로라 병합되며, 그 Task는 다음 release가 자기 커밋만 리뷰한다 — 낭비는 병합이 release 도중에 끼어들 때만 생긴다.

**변경.** release는 리뷰할 commit(`candidate_commit` = head)을 전용 브랜치 **`theora-release`**(상수. 설정 키 없음)에 push하고 PR을 `--head theora-release`로 연다. 통합 브랜치가 release 도중 움직여도 PR head는 리뷰한 commit 그대로이므로 7은 그 commit을 병합하고, 그 사이에 들어온 커밋은 다음 (a)의 release가 그 부분만 리뷰한다 (base = 새 `<remote>/<release>`와의 merge-base). `head_moved`는 누군가 `theora-release`에 직접 push한 경우에만 남는다. 시작 조건(a)·(b)·(c), 리뷰 범위, fix Goal, 결과 JSON, schema는 바꾸지 않는다.

#### 17.27-1 절차의 바뀐 단계 (§17.9 번호)

§17.9 절차는 0 push·fetch → 1 gate → 2 PR → 3 review → 4 verdict → 5 코멘트 → 6 fix Goal → 7 병합이다. 바뀌는 것은 0·2·7뿐이고 1·3~6은 그대로다 (§17.21의 단계 note 여섯 `push`·`gate`·`pr`·`review`·`comment`·`merge`는 이 0·1·2·3·5·7에 대응한다. 4는 판정이라 시간이 들지 않고 6은 `comment` 단계 안에서 한다).

- **0.** 지금의 `git push <remote> <branch>` → `git fetch <remote> <release>` → 조상 검사(`nothing_to_release`면 끝) 다음에 `git push -- <remote> <head>:refs/heads/theora-release`를 더한다 (§16.7-1과 같은 환경. force 없음). 통합 브랜치는 앞으로만 자라므로 `theora-release`의 이전 tip은 새 head의 조상이고 push는 fast-forward다. GitHub가 병합 뒤 head 브랜치를 지웠으면 새로 만든다. 거부되면(사람이 `theora-release`를 고쳤거나 통합 브랜치를 force-push한 경우) `release_failed`다 (사람 몫). 기록은 다른 git push처럼 argv·exit code만이다.
- **2.** `gh pr list --base <release> --head theora-release …`·`gh pr create --base <release> --head theora-release …`. 제목·본문 규칙은 그대로다.
- **7.** `headRefOid` == head 검사는 그대로다 (이제 다른 것은 `theora-release`에 대한 직접 push뿐이며 결과는 지금처럼 `head_moved`다). 그 검사와 병합 사이에 직접 push가 끼는 경쟁을 막도록 병합을 `gh pr merge <n> --merge --match-head-commit <head>`로 한다 (GitHub가 PR head가 그 SHA가 아니면 병합을 거부한다. 거부는 다른 gh 실패처럼 `release_failed`). `Hosting.MergePR`은 기대 head를 인자로 받는다: `MergePR(ctx, n int, head string)`.

로컬 `theora-release` ref는 만들지 않는다 (commit을 remote ref로 바로 push한다). §17.9의 "로컬 `<release>` 브랜치 ref는 건드리지 않는다"도 그대로다.

#### 17.27-2 gitops와 설정

`func (r *Repo) PushCommit(ctx context.Context, remote, commit, branch string) error`: `remote`가 비면 오류, `commit`이 40자 소문자 hex가 아니면 오류, `branch`가 `-`·`+`로 시작하거나 `git check-ref-format refs/heads/<branch>`가 실패하면 오류. 그 뒤 지역 변수 `refspec := commit + ":refs/heads/" + branch`로 `git push -- <remote> <refspec>`를 `pushEnvironment`로 실행한다 (`Push`와 같은 구조). engine의 `Git` interface에 더한다. `core/gitops/safety_test.go`의 `pushArgument`(허용되는 push 호출의 AST 검사)는 마지막 인자로 식별자 `branch`와 함께 `refspec`도 받는다 (force 표시는 여전히 금지. `TestNoForbiddenGitArguments` 그대로 통과).

`GitHub.MergePR(ctx, n, head)`는 `gh pr merge <n> --merge --match-head-commit <head>` 뒤 지금처럼 `gh pr view <n> --json mergeCommit`이다 (`head`가 40자 소문자 hex가 아니면 gh 실행 없이 오류).

**설정 검사.** `project.release_branch`가 비어 있지 않으면 `project.branch`와 `project.release_branch` 모두 `theora-release`일 수 없다 (설정 오류 "theora-release는 release PR head 전용 브랜치다"). 통합 브랜치가 그 이름이면 Task push가 PR head를 움직이고, release 브랜치가 그 이름이면 0의 push가 gate·review 전에 배포 대상을 바꾼다.

#### 17.27-3 전환

이 절의 Goal이 병합되기 전에 열린 `<branch>` head의 release PR(지금 #511)은 새 목록 조회에 걸리지 않는다. 새 바이너리의 첫 release가 `theora-release` PR을 열면, 운영 세션이 옛 PR에 "superseded by #<새 번호>" 코멘트를 남기고 닫는다 (한 번뿐인 일이라 코드로 두지 않는다). fix Goal 개수(`fix-<PR 번호>-` 접두)는 새 PR 번호로 다시 센다.

#### 17.27-4 바뀌는 문장과 예산

이 절의 Task가 고친다: §17.9 시작 조건의 마지막 문장("release 중에도 admission은 계속된다…"를 "통합 브랜치가 release 도중 움직여도 7은 리뷰한 `theora-release` head를 병합하고, 그 사이의 커밋은 다음 (a)가 다시 한다"로), §17.9의 절차 0·2·7, "gh" 문단의 `Git` interface 목록과 `Hosting.MergePR`, "설정" 문단(`theora-release` 금지). `core/engine`·`core/gitops`의 logical lines가 §3.1 상한을 넘으면 같은 PR에서 상한을 올리고 `core/policy`의 값을 고친다 (2026-10-07 사용자 결정: 상한을 올리지 쪼개지 않는다).

#### 17.27-5 Task (Goal `p2-release-branch`)

절 순서와 무관하게 지금 등록한다 (2026-10-08 사용자 결정). Task 하나 **`release-branch`**. `core/engine/release_run.go`를 바꾸는 다른 Goal과는 touches로 차례로 진행한다. 테스트는 실제 gh·GitHub와 운영 `.theora/`를 쓰지 않는다.

완료 조건: `TestGitPushCommitToBranch`(core/gitops, 임시 bare remote: 없는 `theora-release`에 commit push → 생성, 자식 commit push → fast-forward, 조상이 아닌 commit push → 오류, 40자 hex가 아닌 commit·`-`로 시작하는 branch·빈 remote → git 실행 없이 오류), `TestE2EReleasePRFromReleaseBranch`(core/engine fake: release 한 번에 `PushCommit(remote, head, "theora-release")`가 fetch·조상 검사 뒤 gate 전에 한 번, fake Hosting의 `OpenPR`·`CreatePR` head 인자가 `theora-release`, 조상 검사로 `nothing_to_release`면 `PushCommit` 없음, `PushCommit` 거부 → `release_failed`이고 PR·gate 없음), `TestReleaseMergesReviewedHeadAfterBranchMoves`(core/engine: reviewer 루프 도중 통합 브랜치에 다른 Task가 병합되어 head가 바뀌어도 fake `PRHead`가 리뷰한 commit을 돌려주면 result `merged_commit`이고 fake `MergePR`이 받은 head가 리뷰한 commit, `head_moved` 아님. fake `PRHead`가 다른 commit이면 지금처럼 `head_moved`이고 `MergePR` 호출 없음), `TestHostingMergeMatchesHead`(core/gitops 가짜 gh: `MergePR(ctx, 42, <sha>)`의 argv가 `pr merge 42 --merge --match-head-commit <sha>` 뒤 `pr view 42 --json mergeCommit`, hex가 아닌 head → gh 실행 없이 오류), `TestConfigRejectsReleaseHeadBranch`(core/config: release_branch가 있을 때 branch 또는 release_branch가 `theora-release`면 오류, release_branch가 비면 branch `theora-release`도 허용), `TestNoForbiddenGitArguments`(기존, `refspec` 허용 뒤 통과). 기존 release 테스트 중 PR head 인자나 push 순서를 단언하는 것은 새 절차에 맞춰 고친 뒤 통과.

변경 허용 경로: `core/gitops/push.go`·`core/gitops/hosting.go`와 테스트 `core/gitops/push_test.go`·`core/gitops/hosting_test.go`·`core/gitops/safety_test.go`(`pushArgument`만), `core/config/config.go`(설정 검사만)와 테스트 `core/config/release_test.go`, `core/engine/release_run.go`·`core/engine/types.go`(`Git`·`Hosting` interface), 테스트 `core/engine/fixture_test.go`(fake Git)·`core/engine/release_fixture_test.go`·`core/engine/release_test.go`·`core/engine/release_boundary_test.go`·`core/engine/release_step_test.go`·`core/engine/release_branch_test.go`(새 파일), `core/policy/**`(상한만), `docs/core/DESIGN.md`(17.27-4의 문장과 §17.27만).

- 운영 확인(Goal 뒤 운영 세션): 다음 release가 `theora-release → <release>` PR을 열었는지, 17.27-3대로 옛 PR을 닫았는지, release 도중 Task 병합이 있었다면 그 release가 리뷰한 commit을 병합했는지(`head_moved` 아님) 본다. 근거는 `.theora/evidence/`에 남긴다.

### 17.28 방향 감독 (babysitter): implement run 도중 흔적과 diff를 읽고 한 마디 한다

**배경 (Issue #405, 2026-10-09 사용자 결정으로 설계).** 지금 implement run을 보는 눈은 둘뿐이고 둘 다 늦다. reviewer는 submit 뒤의 diff를 보고, Maestro는 `blocked`·`tell`일 때만 돈다. 기계적으로는 열심히 진행하지만 spec이 요구하지 않는 범용 엔진·새 상태 모델·설정 화면을 만들거나, 확인하지 않은 API·제약을 사실로 놓고 그 위에 쌓거나, 반례가 나왔는데 같은 접근을 반복하거나, 완료 기준을 자기 편하게 바꾸는 run은 submit까지 아무도 돌려세우지 않는다 (p2-ops implement 하나가 요청 396개·전체 입력 19.6M이었다, §17.4). 이 절은 run 도중 **세 번 이하**의 짧은 점검으로 그런 방향을 되돌릴 기회를 만든다. 완성된 결과의 사후 리뷰(reviewer)와 막힌 Task의 복구(Maestro)를 대체하지 않는다.

**사용자 결정 (2026-10-09).** (1) 시점은 첫 쓰기와 run 예산의 33%·66%다. (2) 점검 동안 implementer는 기다린다 (동기). (3) 권한은 조언뿐이다: `ok` 또는 `nudge`. 중단·실패·전이는 없다.

#### 17.28-1 역할 `babysitter`

다섯 번째 역할이며 §1.3·§17 머리의 "역할 추가" 금지는 이 역할에 한해 푼다 (`maestro`·`briefer`와 같은 예외). `roles/babysitter/agent.md`(4,000~16,000자, §12). Maestro 계약은 16,000자에 닿아 있어 거기에 얹지 않는다.

- **설정 `roles.babysitter`** (§11 형식, 선택). **키가 없으면 감독은 꺼진다** (opt-in. briefer와 다르다: 비용이 드는 새 run이므로 설정한 사람만 켠다). 키가 있으면 object는 `roles.maestro`(그것도 없으면 implementer, §17.5) 첫 항목의 키별 상속 후 길이 1, 배열은 상속 없이 필수 값을 직접 적는다 (§17.15-1·§17.13과 같은 규칙). `config.SaveRoles`(§17.11-6)는 `babysitter` 키를 다른 역할과 **다르게** 다룬다: 비어 있지 않은 값은 물려받을 값(maestro)과 같아도 **항상 쓴다** (§17.11-6의 "물려받을 값과 같으면 쓰지 않는다" 규칙을 적용하면 켠 것이 사라진다), **빈 값으로 저장하면 키를 지운다** (끄기). 설정 화면 Role·모델 카드는 다섯째(`babysitter`)이며 "끄기"는 카드의 provider를 비우는 것이다.
- **읽는 것.** implementer의 worktree(§7.3 `read_file`·`list_dir`·`search`, 같은 경로 경계). implementer는 점검 동안 멈춰 있으므로(17.28-3) 읽기는 안전하다. `run`·쓰기 tool·`read_output`은 없다.
- **종료 tool.** `ok`(인자 없음. 아무것도 바꾸지 않는다), `nudge`(`text`, ≤2,000자. implementer에게 보내는 한 마디). 둘 다 종료 tool이며 §7.2대로 뒤의 호출은 무시한다. result는 `{"action":"ok"}` 또는 `{"action":"nudge","text":..}`.
- **계약 `roles/babysitter/agent.md`.** #405의 네 질문이 전부다: (a) 현재 접근의 핵심 전제를 실제 코드·tool 결과가 뒷받침하는가 (존재하지 않는 API·확인하지 않은 제약을 사실로 쓰고 있지 않은가), (b) 새 작업·추상화·파일이 Task spec 달성에 필요한가 (별도 개선이나 막연한 미래 요구를 끌어오지 않았는가), (c) 반례(실패한 test·gate 출력·finding)가 나왔는데 같은 접근을 반복하는가, (d) 원래 문제 대신 테스트·완료 기준을 자기에게 편하게 바꾸고 있지 않은가. 원칙 셋을 계약에 쓴다. **변경이 크다는 것은 사유가 아니다** (근거와 대안 비교가 있는 재설계는 둔다). **주장과 관측을 가른다** (implementer의 message·summary는 주장이고 diff·tool 결과·읽은 코드가 근거다. 주장이 판정을 가르면 tool로 코드를 읽어 확인한다). **근거가 없으면 `ok`다** (의심만으로 nudge하지 않는다. nudge는 무엇을 봤는지(파일·호출·diff 줄), 그것이 spec의 어느 문장과 어긋나는지, 무엇을 확인하거나 바꾸라는지 세 가지를 담고 새 요구를 만들지 않는다). DESIGN은 Task spec이 가리키는 절만 읽는다 (§12). 같은 run의 이전 `# Direction check`(17.28-2의 흔적에 들어 있다)를 반복하지 않는다.

#### 17.28-2 시점과 재료 (`core/agent`)

implement run에서만 (reviewer·maestro·briefer·`MaestroOnce`·compaction delta 요청에는 없다). `agent.Spec.Watch func(ctx context.Context, trigger, trace string) (string, error)`가 nil이면(역할 미설정) 아무것도 하지 않는다.

- **시점.** §7.2 루프의 각 반복 머리, `budget` 검사 다음·compaction 전에 판정한다. 세 조건이 각각 **run마다 한 번**이다 (이어 간 run(§17.2·§17.16)·fix round run도 자기 run 안에서만 센다. 복원한 대화의 호출은 세지 않는다).
  1. `first_write`: 이 run에서 `write_file`·`edit_file`·`delete_file` 중 하나가 처음 실행된 뒤 (거부된 호출은 세지 않는다).
  2. `budget_33`: §7.6의 누적(`Input − CachedInput + Output`)이 `max_total_tokens`(이어 간 run은 남은 한도)의 1/3 이상.
  3. `budget_66`: 2/3 이상.
  같은 반복에서 둘 이상이 참이면 점검은 한 번이고 trigger는 쉼표로 잇는다 (`first_write,budget_33`). 쓰기 없이 끝나는 run은 2·3만, 짧은 run은 1만 받는다. run당 최대 3회.
  **종료 tool 앞의 미결 점검.** 같은 응답에 쓰기와 `submit`(또는 `ask_user`)이 함께 오면 다음 반복 머리가 없다. 그래서 §7.2의 `calls` 처리에서 종료 tool에 닿았을 때 위 조건 중 아직 하지 않은 것이 참이면 **종료 tool을 받아들이기 전에** 같은 점검을 한 번 한다 (trigger는 같다). `ok`(또는 실패)면 종료 tool을 지금처럼 받아들인다. `nudge`면 종료 tool을 받아들이지 않고 그 `function_call`에 `function_call_output` `tool_error: direction check pending; read the # Direction check message, then adjust or submit again`을 붙인 뒤 `# Direction check`를 붙이고 다음 요청으로 간다 (호출은 답을 받았으므로 대화는 유효하다, §7.2). 그 run에서 그 trigger는 소진됐으므로 다시 온 `submit`은 바로 받아들인다. 종료 tool 뒤의 호출 무시 규칙은 그대로다.
- **흔적 `trace`.** agent가 만든다 (items의 형식을 agent가 소유한다). packet(`items[0]`)을 뺀 대화를 순서대로 한 줄씩: tool 호출은 `<n>. <tool>(<인자 머리 120자>) → <결과 머리 80자 또는 [N bytes]>`, engine이 넣은 user message(`# Round`·`# Checkpoint`·`# Operator answer`·`# Restart`·`# Direction check`)는 제목과 본문 (`# Checkpoint`는 8 KiB까지), assistant `message` text는 전문(항목당 2,000자까지). `reasoning`은 넣지 않는다 (Codex는 암호화돼 있고 Claude·xAI도 쓰지 않는다. 판정 재료는 행동과 결과다). 전체가 64 KiB를 넘으면 **가장 오래된 줄부터** 접고 첫 줄에 `[N earlier lines omitted]`를 둔다 (checkpoint가 있으면 그 전 기록은 이미 요약돼 있다).
- **변경 `changes`.** agent가 worktree에서 만든다 (§17.4 checkpoint의 `changed_files`와 같은 `readGit`): `git status --porcelain`, `git diff --stat <base_commit>`, `git diff <base_commit>` 본문. 본문은 64 KiB까지이며 넘으면 끝을 잘라 `[truncated N bytes]` (§7.3 `diff`와 같은 규칙. 순서가 의미다). `trace` 끝에 `# Changes` 제목으로 붙여 하나의 `trace` 문자열로 넘긴다.
- **결과.** `Watch`가 돌려준 text가 비어 있지 않으면 대화 끝에 user message **`# Direction check`** + 빈 줄 + text를 붙이고 다음 요청으로 간다. 비어 있으면 아무것도 붙이지 않는다. 어느 쪽이든 implement run에 `note` `{"watch":{"trigger":"<trigger>","nudged":true|false}}`를 남긴다 (text는 다음 `model_request`에 있으므로 note에 중복하지 않는다).
- **실패는 run을 실패시키지 않는다 (fail-open).** `Watch`가 오류를 돌려주면 WARN(`task`·`run`·`trigger`·사유) 한 줄과 note `{"watch":{"trigger":..,"error":"<사유>"}}`를 남기고 그 반복을 계속한다 (compaction의 fail-closed와 반대다. 조언이 없다고 구현을 멈추지 않는다). 예외는 run 자체의 취소다: 부모 ctx가 끝났으면(Ctrl+C·교체·`max_run_duration`) `interrupted`·`budget_exhausted` 등 §7.2의 기존 판정 그대로다.
- **§17.4 보호.** compaction은 종류별 가장 최근 `# Direction check`를 보호 목록에 더한다 (`# Round`·`# Restart`·`# Operator answer`와 같은 자리). 더 오래된 것은 제거 대상이며 checkpoint delta의 `decisions`가 받아 적는다.
- **무진전·예산.** `# Direction check`는 §7.6 무진전 판정을 초기화하지 않는다. 점검 run의 토큰은 implement run의 예산에 더하지 않는다 (별도 run이다, 17.28-3).
- **implementer 계약 (`roles/implementer/agent.md`, 16,000자 안).** 한 단락을 더한다: "`# Direction check`는 네 흔적과 diff를 그 시점에 읽은 감독의 한 마디다. finding이 아니며 `dispositions`에 넣지 않는다. 지적이 맞으면 방향을 바꾸고, 아니면 왜 현재 방향이 맞는지 한두 문장으로 적고 계속한다. 이것 때문에 멈추거나 `ask_user`하지 않는다 (spec의 실제 모순을 드러낸 경우만 예외)."

#### 17.28-3 점검 run (`core/engine`)

engine이 `Spec.Watch`를 채운다. 호출은 implement run의 attempt goroutine 안에서 **동기로** 일어나며(implementer는 돌아올 때까지 기다린다) tick의 mutex를 잡지 않는다. 동시 점검 수는 동시 implement run 수를 넘지 않는다 (슬롯을 따로 쓰지 않는다. Maestro·brief·release와 따로 센다).

- **run 행.** `stage='watch'`(§5 CHECK에 더한다. 재구성 규칙은 §17.9와 같다). brief run처럼 작업 Task에 매달지 않고 **예약 Goal `theora-babysitter`**(Task `babysitter` 하나, §17.13의 `theora-briefer`와 같은 멱등 생성·`closed: reserved for watch runs`·표시 제외 규칙)에 매단다. 이유는 §17.13과 같다: 작업 Task의 "가장 최근 run"을 보는 판정(§17.2 재진입·§17.16·§17.22 이어받기·Maestro 시작 조건·`status`의 현재 stage)이 `maestro`를 문자열로 제외하는 자리가 스무 곳이라, 거기에 `watch`를 더하는 대신 attempt 밖에 둔다. `attempt`는 0, `round`는 그 Task의 watch run 순번, `worktree`는 implementer의 worktree 경로(기록용. 만들지도 지우지도 않는다), `base_commit`은 implement run의 base. 점검 run의 첫 `note`는 `{"watch_of":{"run":<implement run id>,"task":"<goal>/<task>","trigger":"<trigger>"}}`다 (작업 Task와의 연결은 이 note와 implement run의 `watch` note 둘이다). 사용량은 Goal별 사용량에 `theora-babysitter` 행으로(run이 있을 때만, §17.20-6), 역할별 탭에 `watch`로 보인다 (`store.StageUsage`). 작업 Task의 run 목록·log에는 점검 run이 없고 note와 다음 `model_request`의 `# Direction check`만 보인다.
- **시작 조건과 provider 격리.** `roles.babysitter`가 있고 아래 **watch backoff** 중이 아닐 때만 run을 연다. 아니면 run 없이 `("", nil)`을 돌려주고 implement run에 note `{"watch":{"trigger":..,"skipped":"<failure>"}}`를 남긴다 (조언을 기다리느라 implementer를 세우지 않는다). 점검 run의 provider 실패는 **engine의 admission 상태를 건드리지 않는다**: `Spec.Provider`는 다른 stage의 `observedProvider`(요청 실패를 engine 전역 `authPaused`·`backoff`에 반영한다)가 아니라 `Deps.Provider` 그대로이고, `pauseAuth`·`stopForAuth`를 부르지 않는다 (조언 역할의 장애가 건강한 implementer provider의 새 Task 시작을 막아서는 안 된다). 대신 engine은 메모리에 `watchBackoffUntil`(시각)과 사유 하나를 둔다: 점검 run이 `provider_unavailable`·`provider_rejected`로 끝나면 지금부터 **30분**(상수) 동안 모든 점검을 건너뛰고 WARN 한 줄(`provider`·사유·해제 시각)을 남긴다. 그 밖의 실패(`budget_exhausted`·`no_progress` 등)는 backoff를 만들지 않는다. 재시작하면 backoff는 사라진다. `run.state`·`status`에는 더하지 않는다 (note와 WARN으로 충분하다).
- **packet (§7.7 순서).** `# Goal`(title, spec), `# Task`(id, title, spec, `touches`, attempt, round), `# Trigger`(trigger와 "이 점검은 run당 최대 3회 중 몇 번째"), `# Trace`(17.28-2의 trace. `# Changes`를 포함한다), `# Finish`("근거 있는 이탈이면 `nudge`, 아니면 `ok`"). packet 조립은 engine의 순수 함수(`watchPacket`)다.
- **Spec.** 역할 `babysitter`, `CacheKey` = `<goal>/<task>/a<attempt>/babysitter`, tools는 17.28-1, `Limits`는 역할 기본값에 **`MaxRunDuration` 10분**(상수. implementer가 기다리는 시간의 상한)·`MaxTotalTokens`는 설정값. `Actions`는 없다 (상태를 바꾸지 않는다). `OutputDir`는 implement run의 것(§17.6. 읽기 tool만이라 쓰지 않는다).
- **결과.** `ok` → `("", nil)`. `nudge` → `(text, nil)`. 종료 tool 없이 끝난 run(`budget_exhausted`·`no_progress`·`no_submit`·`compaction_failed`·`provider_*`·`tool_denied`)은 그 failure로 닫고 `("", err)`를 돌려준다 (agent가 17.28-2의 fail-open으로 처리한다). `provider_unavailable`·`provider_rejected`는 위 watch backoff만 세운다 (`pauseAuth` 없음). ctx 취소면 `interrupted`로 닫고 ctx 오류를 돌려준다.
- **재기동 (§4.6 자리).** 엔진 자식이 시작할 때 `running`인 watch run을 `interrupted`로 닫는다 (`resetBrief`와 같다). implement run의 §17.2 복원은 바뀌지 않는다: 점검 중 끊기면 implement run의 마지막 `model_request`로 복원되고(nudge는 아직 요청에 없다), 복원한 run은 자기 run의 trigger를 다시 센다 (같은 조건이 다시 오면 다시 점검한다. 감수한다).
- **§17.10 교체 대기.** 점검 run은 engine이 따로 추적하는 작업이 아니다. implement run이 열려 있다는 판정(§17.10-4)이 그대로 적용되며, 교체가 implement run을 끊으면 ctx 취소로 점검 run도 `interrupted`가 된다.
- **§13.** babysitter가 닿는 파일시스템은 implementer의 worktree뿐이고(읽기), 네트워크·외부 CLI는 더하지 않는다.

#### 17.28-4 바뀌는 문장과 예산

이 절의 Task가 고친다: §1.3·§17 머리(역할 추가 예외에 `babysitter`), §2.1(`roles/babysitter/`), §5(CHECK에 `watch`), §7.2(루프 의사코드에 점검 단계 한 줄), §7.7(engine이 넣는 메시지에 `# Direction check`), §11(기본값 JSON 블록은 바꾸지 않는다 — `config_test`가 `Default()`와 글자 단위로 비교하고 `init`이 그것을 쓴다. 블록 뒤에 opt-in 예시 한 줄 `"babysitter": {"provider": "codex", "model": "gpt-6-astra", "effort": "high"}`과 "없으면 꺼짐" 문장을 더한다), §12(다섯 파일, babysitter 한 줄), §17.4(보호 목록), §17.11-6(`SaveRoles`의 `babysitter` 키와 끄기), §17.13(설정 화면 카드 다섯째), §17.20-6(`theora-babysitter` 행).

예산: `core/agent` 약 100줄(trigger 상태 셋, trace·changes 조립, callback·메시지·note, 역할·tool schema), `core/engine` 약 160줄(예약 Goal, 점검 run, packet, 시작 조건, reset), `core/config`·`core/store` 약 30줄, `cmd/theora` 약 30줄(설정 카드·사용량 탭 이름). §3.1 상한을 넘으면 같은 PR에서 올리고 `core/policy`의 값을 고친다 (2026-10-07 사용자 결정: 상한을 올리지 쪼개지 않는다). 예상: `core/engine` 6,400 → 6,600, `core/**` 합계 16,700 → 17,100.

**측정 (이 절이 병합된 뒤 첫 두 Goal, 운영 세션).** events로 센다: implement run당 점검 수와 trigger 분포, `nudge` 비율, nudge 뒤 implementer가 방향을 바꿨는지(다음 10개 호출의 파일·명령이 nudge가 가리킨 것인지)와 거절한 비율, 점검 run의 토큰·시간(implementer 대기 시간), 점검 실패·건너뜀 수. nudge가 reviewer finding을 줄였는지는 같은 Task의 review round 1 findings 수로 본다. 결과를 이 절에 적고 시점(첫 쓰기·33%·66%)과 상한 3회를 조정한다.

#### 17.28-5 Task (Goal `p2-babysitter`)

절 순서와 무관하게 지금 등록한다 (2026-10-09 사용자 결정). Task 둘을 차례로 (둘 다 `core/policy`와 DESIGN을 고칠 수 있어 의존 사슬). 테스트는 실제 provider 네트워크와 운영 `.theora/`를 쓰지 않는다.

1. **`babysit-agent`** (17.28-1의 역할·tool·계약, 17.28-2 전부). 완료 조건: `TestWatchTriggersOnFirstWriteAndBudgetThirds`(scripted provider: 두 번째 응답의 `edit_file` 뒤 다음 요청 전에 `Watch`가 trigger `first_write`로 한 번, 누적이 1/3·2/3를 넘는 반복에서 `budget_33`·`budget_66`으로 각 한 번, 그 뒤 없음. 거부된 `write_file`은 세지 않음. 같은 반복에 둘이 참이면 한 번에 `first_write,budget_33`. 같은 응답에 `write_file`과 `submit`이 함께 오면 submit을 받아들이기 전에 `first_write` 점검이 한 번 있고, `nudge`면 submit은 `tool_error`로 거절되고 `# Direction check` 뒤 다음 요청이 가며 그 다음 `submit`은 바로 받아들여짐, `ok`면 submit이 그대로 받아들여짐. reviewer·maestro·briefer run과 `Watch` nil에서는 호출 없음. 이어 간 run(`Continued`)은 복원한 대화의 쓰기를 세지 않음), `TestWatchNudgeAppendsDirectionCheck`(`Watch`가 text를 돌려주면 다음 `model_request`의 마지막 item이 `# Direction check` user message이고 note `{"watch":{"trigger","nudged":true}}`; 빈 문자열이면 item 없음·`nudged:false`), `TestWatchFailureDoesNotFailRun`(`Watch` 오류 → WARN·note `error`, run은 submit까지 감. 부모 ctx 취소 중의 오류는 `interrupted`), `TestWatchTraceOmitsReasoningAndFoldsOldest`(trace에 reasoning 없음, tool 줄 형식, engine 메시지 전문, 64 KiB 초과 시 오래된 줄부터 접고 머리줄 개수, 끝에 `# Changes`의 status·stat·diff), `TestCompactionProtectsLatestDirectionCheck`(가장 최근 것은 남고 더 오래된 것은 제거 대상), `TestBabysitterEndsWithOkOrNudge`(역할 `babysitter`: `ok` → result action ok, `nudge` text 2,000자 초과는 tool 오류, 쓰기 tool·`run`·`read_output` 호출은 모르는 tool로 거부, `.git`·`.theora` 경로 거부). `roles/babysitter/agent.md`(17.28-1의 네 질문·세 원칙)와 implementer 계약의 한 단락(§12의 글자 수 안)을 이 Task가 쓴다.
   - 변경 허용 경로: `core/agent/**`, `roles/babysitter/**`, `roles/implementer/agent.md`, `core/policy/**`(상한만), `docs/core/DESIGN.md`(§7.2·§7.7·§12·§17.4의 17.28-4 문장, §3.1의 측정한 상한 변경, §17.28만).
2. **`babysit-engine`** (17.28-1의 설정·저장·카드, 17.28-3 전부). 완료 조건: `TestBabysitterRoleOptIn`(core/config: 키 없음 → `Roles.Babysitter`가 비어 있고 engine `Spec.Watch` nil; object → maestro 첫 항목 상속 후 길이 1; 배열 → 그대로), `TestSaveRolesBabysitterKey`(키가 없던 파일에 값을 쓰면 생기고 — maestro와 같은 값이어도 — 빈 값으로 저장하면 키가 사라짐; `Default()`와 `init`이 쓰는 파일에는 키가 없고 그 설정으로 engine의 `Spec.Watch`는 nil), `TestRunsRebuildAddsWatchStage`(`brief`까지 있는 옛 CHECK의 DB → 행 그대로, `watch` 수용), `TestE2EWatchRunDuringImplement`(core/engine fake: implement run의 두 번째 응답이 `write_file` → `theora-babysitter/babysitter`에 `stage='watch'` run 하나(attempt 0, round 1, 첫 note `watch_of`에 implement run id·trigger), packet에 `# Goal`·`# Task`(touches 포함)·`# Trigger`·`# Trace`(그 `write_file` 줄과 `# Changes`의 diff) → babysitter가 `nudge` → implement run의 다음 `model_request` 끝에 `# Direction check`; `ok`면 없음. 점검 run의 usage가 `theora-babysitter`에만 더해지고 implement run의 예산 판정에 들어가지 않음. 점검 중 implement run의 다음 요청이 없음(동기)), `TestWatchProviderFailureIsScoped`(점검 run이 `provider_rejected`로 끝남 → engine `authPaused` 거짓·`startAfter` 그대로이고 다른 ready Task가 다음 tick에 시작함, WARN 한 줄, 그 뒤 30분 안의 점검은 run 없이 note `skipped:"provider_rejected"`, 가짜 시계 30분 뒤 다시 run을 염; `provider_unavailable`도 같음), `TestWatchRunDurationCap`(가짜 시계 10분 → `budget_exhausted`로 닫히고 implement는 계속), `TestResetClosesOpenWatchRun`(시작 시 `running` watch run → `interrupted`, implement run의 복원은 그대로), `TestConsoleSettingsBabysitterCard`(httptest: 설정 snapshot에 다섯째 역할, 비우면 저장 뒤 키 없음; `console.js`가 다섯째 카드를 그림), `TestUsageShowsWatchStage`(`StageUsage`에 `watch`, Goal별에 run이 있을 때만 `theora-babysitter`).
   - 변경 허용 경로: `core/engine/**`, `core/config/**`, `core/store/**`, `cmd/theora/**`, `core/policy/**`(표 수·상한), `docs/core/DESIGN.md`(§1.3·§2.1·§5·§11·§17 머리·§17.11-6·§17.13·§17.20-6의 17.28-4 문장, §3.1의 측정한 상한 변경, §17.28만), `docs/core/TASKS.md`.
- 운영 확인(Goal 뒤 운영 세션): `.theora/config/theora.json`에 `roles.babysitter`(astra high default)를 넣고 재빌드·재시작한 뒤 첫 Goal에서 점검 run·`# Direction check`·note를 실제 DB로 보고 17.28-4의 측정을 시작한다. 근거는 `.theora/evidence/`에 남긴다.

### 17.29 Task 로그: 호출과 결과를 한 줄로, 잘린 줄은 눌러서 펼친다

**사용자 요청 (2026-10-09, 콘솔 Task 로그 화면).** 로그가 불친절하고 화면이 별로다. (1) 잘린 줄은 눌러서 전부 볼 수 있어야 한다. (2) `결과`를 따로 줄로 빼지 않고 호출과 합쳐서 본다.

**지금 (`ea87dc2f`).** `cmd/theora/console_log.go consoleEvent`는 `engine.BriefEventSummary`(briefer의 log tool과 공유)로 event마다 `label`·`text` 한 쌍을 만들고, `console.js loadLog`가 event 하나를 `.event` 한 줄로 그린다. 그래서 (a) `tool_call`과 짝 `tool_result`가 두 줄이고 결과 줄은 `ok · 2자`처럼 뜻이 없다. (b) `edit_file` 호출은 인자 JSON 머리 160자(`{"path":…,"old":"\treturn done…`)라 무엇을 바꿨는지 읽히지 않는다. (c) `model_request`(`items 85개`)와 `model_response`(`codex/gpt-6.1-sol@codex in 53066 / cached 51584 / out 163`)도 두 줄이다. (d) 160자에서 자른 원문을 볼 방법은 Task 전체의 `원문` 토글뿐이다. agent run의 event payload는 짝을 지을 값을 이미 갖는다: agent tool의 `tool_call`·`tool_result`는 모두 `call_id`를 갖고(`core/agent/loop.go`), `model_request` 다음 `model_response`는 같은 run에서 차례로 온다. gate 명령 결과(`gate.CommandResult`, `Argv`·`ExitCode`·`Duration`)는 짝 호출과 `call_id` 없이 `tool_result` 하나로 온다(`core/engine/stages.go`). release 명령은 `call_id` 없는 `tool_call`(`{"argv":[…]}`)과 바로 뒤 `tool_result`(`argv`·`exit_code`, git이 아니면 `stdout`·`stderr`, duration 없음) 한 쌍으로 온다(`core/engine/release_run.go releaseRecords`). agent `run` tool의 결과는 구조화되지 않은 `output` 문자열이고 끝에 `[exit N]` 줄(오류가 있으면 그 다음 줄)이 붙는다(`core/agent/tools.go runTool`). 거부·오류는 `tool_denied:`·`tool_error:`로 시작한다. run 하나의 payload 합은 수백 KB~수 MB라(관측: run 1415 290 KB) 처음 응답에 원문을 다 싣지 않는다.

#### 17.29-1 줄 합치기

- **tool 줄.** `consoleEvent`는 `call_id`가 비어 있지 않은 `tool_call`·`tool_result`에 `call`(=`call_id`)을 싣는다 (없으면 `call`을 싣지 않는다). `tool_call` 줄의 `label`은 tool 이름, `text`는 tool별 요약이다: `read_file`·`list_dir`·`delete_file` → 경로(`read_file`에 줄 범위 인자가 있으면 `경로:시작-끝`), `search` → 패턴(경로가 있으면 `패턴 · 경로`), `write_file` → `경로 · N줄`, `edit_file` → `경로 · −a +b줄`(`old`·`new`의 줄 수), `run` → argv를 공백으로 이은 것, `submit` → summary 머리, `ask_user` → 질문, 그 밖 → 인자 JSON. `tool_result`는 `result`(짧은 결과)와 `tone`(`ok`·`error`)을 싣는다: gate 명령 결과(`Argv`·`ExitCode`) → 지금처럼 label `결과`/`실패`와 `argv · exit N · 12s`(exit ≠ 0이면 `error`), release 명령 결과(`argv`·`exit_code`) → `exit N`(N ≠ 0이면 `error`, duration은 없으니 붙이지 않는다), 출력이 `tool_error:`·`tool_denied:`로 시작하면 첫 줄 120자·`error`, 출력의 마지막 줄들에 `[exit N]` 줄이 있으면(agent `run`) `exit N · K줄`(N ≠ 0이면 `error`, 그 뒤 오류 줄이 있으면 `error`), 그 밖에 출력이 한 줄 60자 이하면 그 줄, 아니면 `N줄 · M자`. 모든 `text`·`result`는 지금처럼 rune 경계에서 160자 이하다.
- (§17.33이 이 항목과 아래 "화면"의 모델 줄 짝짓기, 17.29-2 "화면"의 모델 줄 잇기를 대신한다.)
- **모델 줄.** `model_request`는 `label` `모델`, `text` `대화 N개`(지금 items 계산 그대로). `model_response`는 `model`(provider/model@account 전체, `title`용)과 `text` `<model> · 입력 53,066 (캐시 97%) · 출력 163`(천 단위 쉼표, 캐시 비율은 `CachedInput/Input` 반올림 정수 %), message text가 있으면 ` · ` 뒤에 첫 줄을 붙인다.
- **화면 (`console.js`).** `tool_call` 줄은 `data-call`을 갖고 결과 칸이 `실행 중…`이다 (run이 끝났으면 `—`). 같은 run 구역에서 `data-call`이 같은 `tool_result`가 오면 새 줄을 만들지 않고 그 줄의 결과 칸을 `result`로 채우고 `tone`이 `error`면 줄의 칩을 `kind-error`로 바꾼다. `call` 없는 `tool_result`가 같은 구역의 바로 앞 줄인 `call` 없는 `tool_call` 줄(release)의 결과 칸이 비어 있으면 그 줄에 붙는다. 그 밖에 `call`이 없거나 짝 호출 줄이 없으면 단독 줄이다 (gate 명령 결과는 지금처럼 `결과`/`실패` 칩과 argv). 짝이 없다는 것만으로 `error`가 아니다: 단독 줄도 붙은 줄도 색은 위 `tone`(exit ≠ 0·`tool_error:`·`tool_denied:`)만으로 정한다. `model_request` 줄은 `응답 대기…`를 달고, 같은 구역의 다음 `model_response`가 짝 없는 가장 최근 모델 줄을 채운다 (`text`를 응답의 것으로 바꾸고 걸린 시간 `· 8초`를 붙인다. 시간은 두 event `at`의 차). 증분 받기(`after`)는 그대로이며 짝은 이미 그린 줄에서 찾으므로 호출과 결과가 다른 받기에 와도 같다. 열 배치는 지금 `.event` grid(시각·칩·내용)이고 결과는 내용 칸 끝에 회색으로 붙는다.
- briefer의 log tool(`core/engine/brief_reads.go`)은 지금 출력 그대로다. `BriefEventSummary`의 동작은 바꾸지 않는다 (콘솔은 새 요약을 `cmd/theora`에 둔다).

#### 17.29-2 펼치기

- **API.** `GET /api/log/<goal>/<task>?event=<seq>` → `{"seq":N,"kind":"…","text":"…"}`. `event`는 `after`·`attempt`·`run`과 함께 쓰지 않는다 (같이 오면 400). seq의 event가 그 Task의 run에 속하지 않으면 404다. store에 seq와 Task로 event 하나를 읽는 메서드를 둔다 (run의 Task를 함께 확인한다).
- **본문 (`consoleEventDetail`, 순수 함수).** `tool_call`: `edit_file` → 경로, 빈 줄, `--- old`와 old 전문, `+++ new`와 new 전문. `write_file` → 경로와 content 전문. `run` → argv(공백 연결). 그 밖 → 들여쓴 인자 JSON. `tool_result`: gate 명령 결과는 argv·exit·duration 한 줄 뒤 stdout·stderr, release 명령 결과는 argv·exit 한 줄 뒤 stdout·stderr(있을 때), 아니면 output 전문. `model_request`: Model·Effort·CacheKey 한 줄, `대화 N개 (유지 K · 추가 A)`, `Append`의 세 형식 가운데 `{item:…}`의 message는 role과 text 전문, 그 밖 inline item은 type 한 줄, `{response,index}`는 `[응답 #response item index]`, `{tool_result:…}`는 `[tool_result call_…]` 한 줄이다. 옛 형식 `Items`(전체 목록)는 같은 규칙을 각 item에 적용한다. 참조가 가리키는 다른 event의 text는 읽지 않는다 (본문은 event 하나로 만든다). `model_response`: provider/model@account, Tried, Usage 세 값, message text 전문, function_call 이름 목록 (reasoning은 넣지 않는다). `note`·그 밖: 들여쓴 payload JSON. 본문은 200,000자에서 자르고 `… N자 더 (원문 보기)`를 붙인다.
- **화면.** 줄에 `more`가 참이면(요약이 잘렸거나 kind가 `tool_call`·`tool_result`·`model_request`·`model_response`) 줄 앞에 ▸가 있고 줄은 `role="button"`·`tabindex="0"`·`aria-expanded`다. 클릭·Enter·Space로 줄 아래(grid 전체 폭)에 `.event-detail` `<pre>`(`white-space:pre-wrap`, `max-height:480px`, 넘치면 세로 스크롤)를 연다. 합친 tool 줄은 호출 seq와 결과 seq의 본문을 함께 받아 `── 결과 ──` 구분 줄로 이어 보이고, 모델 줄도 요청·응답 둘을 같은 방식으로 잇는다. 받은 본문은 event seq별로 줄에 두고 다시 누르면 접는다. 받는 중에는 `불러오는 중…`, 실패하면 그 자리에 오류 문구다. 증분 받기는 열린 본문의 이미 받은 부분을 다시 그리지 않는다. 다만 본문이 열린 줄에 짝(결과·응답)이 나중에 붙으면 그 짝 seq의 본문만 받아 구분 줄 뒤에 덧붙인다 (펼침 상태와 스크롤 위치는 그대로). 접힌 줄은 다음에 펼칠 때 받지 않은 seq만 받는다. `원문` 토글은 그대로다.

#### 17.29-3 완료 조건과 변경 허용 경로

Node 기반 브라우저 테스트는 쓰지 않는다 (2026-10-08 사용자 결정). Goal이 끝나면 운영 세션이 새 UI로 진행 중 Task와 끝난 Task의 로그를 실제로 확인한다. 확인 순서에 "결과가 오기 전 실행 중인 `run` 줄을 펼친 채 두고, 결과가 붙으면 본문에 `── 결과 ──`와 출력이 덧붙는지"를 넣는다.

1. **`log-view`** (17.29-1~2). 완료 조건: `TestConsoleLogToolSummaries`(`consoleEvent`가 `tool_call` `edit_file`에 `call`과 `경로 · −a +b줄`, `read_file`·`search`·`run`·`write_file` 요약, `tool_result`에 `call`·`result`·`tone` — agent `run` 출력(`…
[exit 1]`)은 `exit 1 · K줄`·`error`이고 `[exit 0]`은 `ok`, `tool_error:`·`tool_denied:` 출력은 `error`, gate 명령 결과(`Argv`·`ExitCode` 1)는 `call` 없이 `실패`·argv·`error`이고 `ExitCode` 0은 `결과`·`ok`, release 명령 결과(`{"argv":["git","push"],"exit_code":1}`)는 `exit 1`·`error`이고 `exit_code` 0은 `ok`, 한 줄 출력은 그 줄, 여러 줄은 `N줄 · M자`, `call_id`가 빈 event는 `call` 없음 — 을 싣고, `model_response`가 `입력 53,066 (캐시 97%) · 출력 163` 형식과 `model`을 싣는다), `TestConsoleLogEventDetail`(`?event=`가 `edit_file` old·new 전문과 160자를 넘는 `tool_result` 전문을 `…` 없이 돌려주고, release 명령 결과의 argv·exit·stdout·stderr, `model_request`의 `Append` 세 형식(`{item}` message text 전문, `{response,index}`·`{tool_result}` 한 줄 참조)과 `Items` 형식을 본문에 그리며, 다른 Task의 seq는 404, `after`와 함께면 400, 정수가 아니면 400), `TestConsoleLogRowsJoin`(`console.js`가 `data-call`로 결과 칸을 채우는 분기, `call` 없는 결과를 바로 앞 `call` 없는 호출 줄에 붙이는 분기와 짝 없을 때 단독 줄(색은 `tone`만으로), 모델 줄 짝짓기와 걸린 시간, `aria-expanded` 토글·Enter/Space·`?event=` 받기·seq별 본문 재사용과 열린 줄에 짝이 붙으면 그 seq만 받아 덧붙이는 분기, `console.css`에 `.event-detail`의 `max-height:480px`). 기존 `TestConsoleLogSummaries`·`TestConsoleLogRuneBoundaries`는 새 요약에 맞춰 고친 뒤 통과하고 briefer 테스트는 고치지 않고 통과. 변경 허용 경로: `cmd/theora/console/**`, `cmd/theora/console*.go`, `cmd/theora/console*_test.go`, `core/store/**`(event 한 개 읽기), `core/policy/**`(§3.1 상한만), `docs/core/DESIGN.md`(§17.29, §3.1의 측정한 상한 변경만). §3.1 상한(`cmd/theora`·`core` 생산 줄 수)을 넘으면 쪼개지 않고 같은 PR에서 측정값으로 상한을 올린다.

### 17.30 끊긴 응답 스트림은 같은 요청을 다시 보낸다

**관측 (2026-10-09 20:26:21 KST, `p2-babysitter/babysit-engine` run 1426).** implement r1이 테스트를 전부 통과하고 submit 직전에 §17.4 compaction 요약 요청을 보냈다. HTTP 200으로 열린 SSE 스트림이 종료 이벤트 전에 끊겨 `core/codex/stream.go`의 `Frames`가 `read stream frame: provider_unavailable`을 돌려줬고, run은 그 자리에서 `provider_unavailable`로 닫혔다. §8.2의 재시도는 연결 실패·408·429·5xx·SSE failed `server_is_overloaded`·`server_error`만 다루고, **일단 열린 스트림이 도중에 끊기는 경우**(`read stream frame`, `stream ended without a terminal event`)는 `finishSend`가 `readResponse`의 오류를 그대로 돌려준다 (`client.go`). 그래서 몇 초짜리 네트워크 끊김 하나가 run 실패 → engine backoff(1분부터) → §17.16 복원 → compaction 재시도로 이어진다. 이번에는 touches가 겹치는 다른 Task(`p2-log-view`)가 그 사이에 들어와 T-131이 더 오래 기다렸다. 사용자 결정 (2026-10-09): 이런 짧은 오류는 run을 끊지 말고 몇 번 다시 보낸다.

**규칙 (`core/codex` `Client`).**
1. `Frames`는 두 경우에 **`ErrStreamBroken`**(sentinel, `Unwrap`은 `ErrProviderUnavailable`)을 돌려준다: 읽기 오류(`read stream frame: <scan 오류 문구>: %w`. 지금 버리는 `scan.Err()`의 문구를 함께 적어 데드라인 초과와 연결 리셋을 구분할 수 있게 한다), 종료 이벤트 없는 EOF(`stream ended without a terminal event: %w`). `DecodeStream`과 `core/claude`의 `decodeStream`(같은 `Frames`를 쓴다)은 그대로 전달한다. **문구는 `readResponse`가 scrub한다**: HTTP 본문 reader의 오류에는 상대가 보낸 텍스트(잘못된 trailer 등)가 섞일 수 있으므로, `readResponse`는 `errors.Is(err, ErrStreamBroken)`인 오류를 `fmt.Errorf("%s: %w", scrub(err.Error(), secrets...), ErrStreamBroken)`로 다시 싸서 돌려준다 (`result.Error`를 `safeBody`로 지우는 것과 같은 자리·같은 비밀 목록. sentinel 일치는 유지된다). 이 문구만 로그·events(`provider_error` note)에 들어간다.
2. `finishSend`는 `readResponse`의 오류가 `errors.Is(err, ErrStreamBroken)`이면 §8.2의 overloaded failed와 **같은 재시도 루프**로 같은 본문을 다시 보낸다 (`retryOverloaded`와 같은 2,4,8,16,32s·최대 5회·`Retry-After` 없음·`Wait`는 ctx를 따른다). 다시 보내기 전에 INFO 한 줄 `model stream broken; retrying`(`run`, `try`(1~5), `delay`, `cause` = 1의 scrub한 문구)을 남긴다 (`retryOverloaded`에는 지금 로그가 없다. 이 절은 끊긴 스트림에만 더한다). 끊긴 시도에서 받은 부분 items·usage는 버린다 (부분 items는 아직 agent에 닿지 않았으므로 tool이 두 번 실행되지 않는다. 종료 이벤트가 없었으므로 usage도 없다. 같은 본문 재전송의 안전성은 §7.2의 "매 요청은 전체 items를 보낸다"에서 온다: 서버 쪽 상태에 기대지 않는다). 한도에 닿으면 빈 `Response{}`와 `fmt.Errorf("model request retry limit (stream broken): %v: %w", lastErr, ErrProviderUnavailable)`이다: `errors.Is(err, ErrProviderUnavailable)`은 참, `errors.As(err, *ErrProviderRejected)`는 거짓, `errors.Is(err, ErrStreamBroken)`은 거짓(`%v`라 sentinel이 풀린다. engine `observedProvider`·fileProvider는 `ErrProviderUnavailable`만 본다). engine은 지금처럼 backoff만 건다.
3. ctx 취소(§4.5 Ctrl+C·교체·`max_run_duration`)는 재시도 없이 ctx 오류다 (`readResponse`가 이미 그렇게 한다).
4. 바뀌지 않는 것: 종료 이벤트가 온 응답(`completed`·`failed`·`incomplete`)의 처리, 408·429·5xx·연결 실패의 루프와 한도 판정, `context_length_exceeded`(§4.4), `ErrModelUnsupported`, `fileProvider`의 계정·모델 전환(§17.14-2·§17.15-3: 이 오류는 "그 밖의 오류"이며 Client 안에서 재시도가 끝난 뒤에만 보인다), agent loop·engine (오류 종류가 같으므로 코드가 바뀌지 않는다). **세 provider 모두에 적용된다.** xAI는 같은 `Client`·`DecodeStream`을 쓰고, Claude(`core/claude`)는 자기 `decodeStream`이 `codex.Frames`를 쓰며 같은 `codex.Client`로 보낸다 (`core/claude/options.go`). provider 분기는 두지 않는다 (Claude의 끊긴 스트림도 같은 짧은 오류다). `core/claude`의 코드는 바뀌지 않는다.

**바뀌는 문장.** 이 절의 Task가 고친다: §8.2 "재시도" 문단(끊긴 스트림을 재시도 목록에 더하고 `ErrStreamBroken`을 적는다), §8.2 SSE 문단의 "종료 이벤트 없이 스트림이 끝나면 `provider_unavailable`"(재시도 뒤에), §17.19-1의 1(같은 루프를 공유하는 세 번째 경우).

**예산.** `core/codex` production logical lines 22줄 증가. §17.29가 병합된 base의 `core/**` 합계·상한 16,901에서 이 Task 구현 뒤 측정 16,923으로 늘었다. §3.1과 `core/policy` 상한을 측정값 16,923으로 올린다 (2026-10-07 사용자 결정: 상한을 올리지 쪼개지 않는다).

#### 17.30-1 Task (Goal `p2-stream-retry`)

절 순서와 무관하게 지금 등록한다 (2026-10-09 사용자 결정). Task 하나 **`stream-retry`**. 테스트는 실제 provider 네트워크를 쓰지 않는다 (`httptest` 서버가 본문을 중간에 닫는다).

완료 조건: `TestBrokenStreamRetries`(core/codex, httptest: 첫 응답이 200으로 `response.output_item.done` 하나를 보낸 뒤 종료 이벤트 없이 본문을 닫음 → 같은 본문이 다시 전송되고 두 번째 응답의 `completed`가 그대로 돌아오며 첫 시도의 item은 결과에 없음, 그 사이 INFO `model stream broken; retrying`이 `try` 1·`delay` 2s로 한 번; 여섯 번 모두 끊기면 빈 `Response`와 `errors.Is(err, ErrProviderUnavailable)` 참·`errors.As(err, *ErrProviderRejected)` 거짓·문구에 `stream broken`; 가짜 `Wait`가 2,4,8,16,32s를 받음; 대기 중 ctx 취소면 ctx 오류와 추가 전송 없음), `TestClaudeBrokenStreamRetries`(**`core/claude`의 테스트**다 — §2.2는 `codex → claude` import를 테스트에서도 금지하므로 `core/codex`에서 `claude.Options`를 쓸 수 없다. httptest: Messages SSE가 `message_stop` 전에 끊김 → 같은 본문 재전송 뒤 두 번째 응답이 돌아옴. `core/claude`의 production 코드는 바꾸지 않는다), `TestStreamErrorKeepsCause`(`Frames`에 읽기 오류를 내는 reader → 오류 문구에 그 reader의 오류 문구가 있고 `errors.Is(err, ErrStreamBroken)`·`errors.Is(err, ErrProviderUnavailable)`; 종료 이벤트 없는 EOF도 `ErrStreamBroken`), `TestStreamErrorIsScrubbed`(두 단언을 나눈다. (a) `readResponse`를 직접: 본문 reader가 현재 access token 문자열이 든 오류를 내면 돌아온 오류 문구에 토큰이 없고 scrub 표식이 있으며 `errors.Is(err, ErrStreamBroken)`은 **유지**된다 — 이것은 `finishSend`가 소비하기 전의 내부 계약이다. (b) `Client.Complete`를 httptest로: 여섯 응답 모두 토큰이 든 잘못된 chunked trailer로 끝남 → INFO `cause` 다섯 줄과 최종 오류 문구에 토큰이 없고, `errors.Is(err, ErrProviderUnavailable)` 참·`errors.Is(err, ErrStreamBroken)` 거짓(규칙 2의 최종 형태)), `TestTerminalFailedStreamIsNotRetried`(`response.failed` `code: invalid_model` 같은 비일시 code → 요청 한 번, `Wait` 호출 없음, 돌아온 `Response`는 Status `failed`·ErrorCode 그대로이고 오류는 nil. 그 뒤의 분류는 지금처럼 agent loop·fileProvider의 몫이다). 기존 `TestStreamWithoutCompletedIsUnavailable`(종료 이벤트 없는 스트림이 곧바로 unavailable임을 단언)과 `TestStreamIdleTimeoutAndCancellation`은 새 규칙(재시도 뒤 unavailable, ctx 취소는 즉시)에 맞게 고친 뒤 통과하고, `TestOverloadedFailedStreamRetries`는 그대로 통과한다.

변경 허용 경로: `core/codex/**`, `core/claude/*_test.go`(`TestClaudeBrokenStreamRetries`만. production 코드와 import 방향은 그대로), `core/policy/**`(상한만), `docs/core/DESIGN.md`(§8.2·§17.19-1의 위 문장, §3.1의 측정한 상한 변경, §17.30만).

- 운영 확인(Goal 뒤 운영 세션): 다음에 `model stream broken; retrying` INFO가 보이면 같은 run의 다음 `model_response`가 이어지는지(run이 끊기지 않음) 본다. INFO의 `cause`(데드라인·리셋)를 §17.19 관측에 적는다.

### 17.31 설정의 모델은 고르기만 한다 (목록 선택, provider 자동, 자동 저장, 독립 두 열)

**사용자 결정 (2026-10-09 밤, 콘솔 확인 뒤).** (1) 모델 이름을 손으로 치지 않는다. 오타는 `theora run`을 세운다. 세 provider의 모델을 **한 목록**으로 보이고 고르면 provider는 안에서 정해진다. provider 선택 칸은 없앤다. (2) Claude 목록이 비어 있다. 채운다. (3) 설정 화면의 `저장` 버튼은 없앤다. 고르면 바로 저장한다. (4) Role 카드 두 열에서 한쪽 카드를 펼치면 다른 열의 카드가 밀린다. 열의 높이를 독립시킨다. (5) (추가) 세 provider의 모델을 다 보이면 너무 많다. **보일 모델을 고르는 설정**을 하나 두고, 거기서 **새 모델 갱신**도 한다. (6) (추가) 역할의 모델 순서(= §17.15 우선순위)를 **드래그로** 바꾼다. grok을 먼저 쓰고 싶을 때 ↑↓로 두 항목을 맞바꾸는 것은 번거롭다. §17.32(충돌 round)보다 먼저 한다.

#### 17.31-1 모델 목록 (`/api/settings/models`)

- **Claude 후보.** `GET https://api.anthropic.com/v1/models?limit=100`(§13 허용 host)의 `data[].id`. 헤더는 `claude.Options`의 Messages 요청과 같다 (`Authorization: Bearer`, `anthropic-version`, `anthropic-beta: oauth-2025-04-20`, User-Agent). 2026-10-09 운영 토큰으로 확인: 200, 14개 (`claude-haiku-5-5`, `claude-sonnet-5-5`, `claude-opus-5-5`, `claude-fable-5-1`, `claude-opus-5`, `claude-sonnet-5`, `claude-fable-5`, `claude-opus-4-8` …). 구현은 xAI와 같다: `claude.Options`에 `ModelsURL`을 두고 기존 `codex.Client.ModelIDs`(§17.11-3 "xAI 모델 후보")가 그 URL과 Options의 헤더로 읽는다. `consoleSettingsModels`의 provider 목록에 `claude`를 더한다 (§17.25-4의 "claude는 설정된 역할 모델만"을 대체한다). 10초 상한·`NoRefresh`·차례 조회·실패 시 설정값만은 그대로다.
- **항목 형식.** 이름 배열이 아니라 `{"codex":[{"id":"gpt-6.1-sol","context_tokens":1050000,"listed":true}, …], "claude":[…], "xai":[…]}`. `context_tokens`는 §17.1의 순서로 지금 알 수 있는 값이다: codex는 카탈로그 `max_context_window`(이 조회가 이미 카탈로그를 읽는다), 그 밖은 `core/config`의 표(`ResolveContextTokens`에 `Role{Provider, Model}`과 nil 카탈로그로 묻는다). 모르면 0. `listed`는 provider 목록이 그 id를 돌려줬는가다. 설정된 역할 모델은 지금처럼 합쳐 넣되 목록에 없던 것은 `listed:false`(창은 같은 규칙)이며, 목록 조회에 실패한 provider도 설정값 항목은 `listed:false`로 남긴다. **조회 결과는 provider마다 따로 적는다**: 응답 최상위에 `"status":{"codex":{"ok":true},"claude":{"ok":false,"error":"<scrub한 한 줄>"},"xai":{"ok":true}}`. `ok:true`는 그 provider의 목록 요청이 성공했다는 뜻이며 빈 목록(`data: []`)도 `ok:true`다. 자격 파일 없음·만료·네트워크·HTTP 오류는 `ok:false`와 사유다 (지금 `consoleModels`는 오류를 버리는데, 돌려주도록 바꾼다). 설정된 모델이 없는 provider도 `status`에는 늘 있다. **카탈로그 보관 (§17.34-1 대체).** 이 조회가 받은 세 provider의 창(`id → 창`)을 콘솔 프로세스 메모리에 합쳐 둔다. provider마다 받았는지와 마지막 성공 카탈로그를 따로 보관한다 (성공한 빈 카탈로그도 받은 것이다). 성공은 그 provider의 카탈로그만 바꾸며, 실패는 마지막 성공 창을 유지한다. 역할 저장은 아직 카탈로그를 받지 않은 provider만 요청당 한 번씩 받는다 (아래 저장 검사가 쓴다. 파일로 쓰지 않는다).
- **`/api/settings`의 `models`**(네트워크 없음, §17.25-4)도 같은 항목 형식이다 (창은 표와 보관한 카탈로그, `listed`는 보관한 목록 기준이며 아직 조회 전이면 전부 `false`). `status`는 `/api/settings/models`에만 있다 (`/api/settings`는 조회하지 않으므로 없다).

#### 17.31-2 화면: 선택형 모델, provider 자동, 자동 저장

- **모델 칸.** (§17.34-2가 화면을 대체한다: `<select>` 대신 모델 이름 버튼이 여는 `.model-menu` 목록이며 provider 그룹·`(목록에 없음)`·babysitter `끄기`·value 규칙은 아래와 같다.) 각 항목의 `Provider` select와 `모델` 입력칸을 **`<select name="model">` 하나**로 바꾼다. `<optgroup label="Codex|Claude|xAI">`로 provider별로 묶고 option value는 `<provider>:<id>`, 표시는 `id`다. 지금 설정된 값이 목록에 없으면(`listed:false`. 조회 실패·내려간 모델) 그 provider 그룹에 `id (목록에 없음)`으로 둔다 (고를 수는 있다. 저장하면 지금과 같다). babysitter 카드의 첫 option은 `끄기`(value 빈 값)이며 고르면 §17.28의 끄기(키 삭제)다. 모델을 고르면 provider는 value에서 나오고, 표시 줄의 `<small>`(provider 이름)·effort 단계·fast 토글 활성(§17.11-2)이 그 provider에 맞게 바뀐다. `+ 모델 추가`로 생긴 빈 항목은 모델을 고르기 전까지 저장하지 않는다 (아래).
- **컨텍스트 창을 모르는 모델.** 17.31-1의 `context_tokens`가 0인 모델을 고르면 항목 줄 아래에 `context_tokens` 칸을 필수로 표시하고(§17.34-2. 예전 자리는 `고급`이었다. 붉은 테두리, 안내 "이 모델의 컨텍스트 창을 모른다. 토큰 수를 적어야 엔진이 시작된다"), 0인 동안은 **저장하지 않는다**. 값을 적으면 저장한다. 서버도 같은 검사를 한다: `POST /settings/roles`는 항목마다 `ResolveContextTokens`를 **§17.1과 같은 순서**(설정값 → codex 카탈로그 → 표)로 묻고, 실패하면 400 `roles.<role>[<n>]: <model>의 context_tokens가 필요하다`를 돌려주고 파일을 쓰지 않는다. 카탈로그는 17.31-1이 보관한 것이며, 아직 없으면(이 프로세스에서 목록 조회 전) 그 자리에서 한 번 받는다 (10초 상한, 실패하면 nil로 진행). 그래서 카탈로그에 있는 codex 모델(`gpt-6-astra` 등)은 `context_tokens` 0으로도 저장된다 (§17.1의 `run` 시작 거부를 저장 시점으로 앞당기되 같은 판정이다. 지금은 손으로 친 이름이 그대로 저장돼 다음 `theora run`이 exit 2였다). 화면의 "창 미확인" 판정도 같은 값(`context_tokens` 0)에서 나오므로 둘은 일치한다.
- **자동 저장.** `저장` 버튼(`#save-roles`)과 `rolesDirty`·`settingsDirty`의 저장 대기 상태를 없앤다. 다음 사건마다 300ms 안에 같은 사건이 또 오지 않으면 지금의 `roles` 쓰기(`POST /settings/roles`, 전체 roles + `revision`)를 보낸다: 모델 select `change`, effort 슬라이더 `change`(드래그 중 `input`은 표시만), fast 토글, `context_tokens` `change`, ↑·↓·삭제, `+ 모델 추가` 뒤 모델을 고른 때. 보내는 동안 다음 변경은 모아 두었다가 응답 뒤 한 번 더 보낸다 (동시 요청 없음). 응답 200이면 `revision`을 바꾸고 카드 머리 오른쪽에 흐린 `저장됨 HH:MM:SS`를 쓴다. **409**(`ErrConfigChanged`, 다른 곳에서 파일이 바뀜)면 `/api/settings`를 다시 받아 카드를 다시 그리고 알림 줄에 "설정 파일이 다른 곳에서 바뀌어 다시 불러왔다"를 쓴다 (내 변경은 버린다. 파일이 정본이다). 400이면 그 항목 아래에 서버 문구를 붉게 쓰고 화면 상태는 둔다 (다음 변경이 다시 저장을 시도한다). 쓰기 중 화면을 떠나도 보낸 요청은 끝난다. "변경은 다음 `theora run` 시작부터 적용" 문구는 두지 않는다 (§17.34-2가 없앴다. 역할 설정을 시작 때 읽는 것은 §17.1 그대로다). **지금 흐름에서 바뀌어야 하는 것** (구현 주의): `post`는 HTTP 상태를 버리지 말고 돌려준다 (409 분기의 근거); 보내는 요청은 한 번에 하나이며 응답의 `revision`을 먼저 반영한 뒤 모아 둔 변경을 보낸다; 200 뒤에 `refresh(true)`로 설정 화면을 다시 그리지 않는다 (지금의 `roles` 쓰기 뒤 재적재는 편집 중인 카드를 지운다. 계정·Telegram 동작의 재적재는 그대로); 409 재적재 전에 debounce 타이머와 모아 둔 변경을 비운다; `settingsDirty`는 저장 대기가 아니라 재적재 무효화에만 남는다.
- **드래그로 순서 바꾸기 (사용자 결정 2026-10-09 밤: ghost가 마우스를 따라오고 목록이 마우스 위치에 따라 움직여야 한다).** HTML 표준 drag and drop은 쓰지 않는다 (브라우저가 그리는 정지 ghost, 끌어다 놓기 전까지 목록이 움직이지 않음, 터치 미지원). **pointer 이벤트**로 직접 구현한다 (라이브러리 없음, §3.1).
  1. **시작.** 항목의 표시 줄(`.model-line`)에서 `pointerdown` 뒤 포인터가 **6px** 이상 움직이면 드래그다. **손잡이는 표시 줄 전체이며 모델 이름 버튼(`.model-name`)을 포함한다** (이름을 잡고 끄는 것이 자연스럽다). 제외는 effort 슬라이더(`[name=effort]`와 그 label)와 떠 있는 모델 목록(`.model-menu`, §17.34-2) 안뿐이다. 6px 전에 떼면 지금처럼 클릭이다 (`.model-name`이면 목록 열기). **실제 드래그가 일어난 뒤의 `click`은 한 번 무시한다** (`pointerup` 뒤 이어지는 `click`을 `dragged` 플래그로 삼켜 펼치기가 열리지 않게 한다. 기존 `.model-name` 펼치기 처리는 그대로 두고 이 플래그만 본다). 시작 요소에 `setPointerCapture`. `touch-action: none`을 `.model-line`에 둔다 (터치에서도 같은 코드가 돈다. §17.31의 ↑↓는 키보드용으로 남는다).
  2. **ghost.** 끌리는 `.role-entry`를 `cloneNode(true)`한 **ghost**를 `document.body`에 `position: fixed; pointer-events: none; width: 원래 폭; opacity: .9; box-shadow`로 붙이고, `pointermove`마다 포인터 위치에서 처음 잡은 offset만큼 떨어진 자리로 `transform: translate(x, y)`로 옮긴다 (마우스를 따라온다). 원래 항목은 자리에 남되 **placeholder**(같은 높이의 빈 칸, 점선 테두리)로 바뀐다.
  3. **목록이 따라 움직인다.** `pointermove`마다 같은 카드 `.role-entries`의 다른 항목들 중 포인터 y가 그 항목의 세로 중앙을 넘은 것을 찾아 placeholder를 그 앞·뒤로 **즉시 DOM에서 옮긴다** (`insertBefore`). 항목들에 `transition: transform .12s`를 두어 밀리는 것이 보인다 (FLIP: 옮기기 전 위치를 재고 옮긴 뒤 `translateY` 차이를 넣었다가 다음 프레임에 0으로). 카드 밖으로 나가면 placeholder는 마지막 자리에 머문다 (다른 카드로는 옮기지 않는다).
  4. **놓기.** `pointerup`(또는 `pointercancel`)에 ghost를 지우고 원래 항목을 placeholder 자리에 되돌린다. 순서가 바뀌었으면 `card.dataset.edited='true'`를 **먼저** 두고(상속 카드(Maestro·Briefer)는 편집 표시가 없으면 `readRoles()`가 DOM 순서 대신 부모 목록을 쓴다 — 이것이 없으면 드래그 결과가 저장되지 않는다) `data-index`·↑↓의 disabled를 다시 매긴 뒤 17.31-2의 자동 저장 함수를 부른다. 바뀌지 않았으면 아무것도 보내지 않는다. 드래그 중 창을 벗어나거나 `pointercancel`이 오면 원래 순서로 되돌린다. **드래그 중에는 저장 payload를 모으지 않는다**: `readRoles()`는 DOM 순서를 읽으므로, 드래그가 시작되면 `state.dragging`을 두고 17.31-2의 자동 저장 함수는 그동안 보내지 않고 변경만 모아 둔다 (debounce 타이머가 드래그 중 만료되면 보내지 않고 대기로 남긴다). 놓거나 취소해 DOM 순서가 확정(바뀜 또는 복귀)된 뒤에야 모아 둔 변경과 함께 한 번 보낸다. 그래서 다른 변경의 300ms 타이머가 드래그 도중 만료돼도 임시 순서가 저장되지 않는다.
  5. **접근성.** ↑·↓ 버튼은 그대로 둔다. 드래그 중 `aria-grabbed`는 쓰지 않고(폐기된 속성) 표시 줄에 `aria-roledescription="드래그로 순서 변경"`만 둔다.
- **독립 두 열.** §17.26-4의 `.role-grid` 두 열 grid는 같은 행의 카드 높이를 묶는다 (Briefer를 펼치면 Babysitter가 내려간다). 900px 이상에서 `.role-grid`를 **flex 행 안의 `.role-col` 둘**로 바꾼다: 각 열은 `display:flex; flex-direction:column; gap:16px; flex:1 1 0; min-width:0`이며 왼쪽 열에 Implementer·Maestro, 오른쪽 열에 Reviewer·Briefer(순서 고정)이고, Babysitter는 렌더할 때 예상 높이(카드마다 2 + 모델 줄 수)가 낮은 열의 아래로 간다(같으면 왼쪽). 한 열의 카드가 펼쳐져도 다른 열은 움직이지 않는다. 좁은 화면(container 폭 900px 미만, §17.26-4와 같은 기준)은 `.role-col { display: contents }`로 두 열 wrapper를 없애 카드 다섯이 `.role-grid` 한 열 grid의 형제가 되게 하고, 카드의 `order`(Implementer 1·Reviewer 2·Maestro 3·Briefer 4·Babysitter 5)로 순서를 맞춘다. 보일 모델 카드(17.31-2b)는 `.role-grid` 밖 위에 있어 두 경우 모두 맨 위다. 최대 폭 1,136px·간격 16px·카드 위쪽 정렬은 그대로다.

#### 17.31-2b 보일 모델 고르기와 새 모델 갱신

- **설정.** `theora.json`에 최상위 키 **`models`**: `{"shown": ["codex:gpt-6.1-sol", "codex:gpt-6-astra", "xai:grok-4.7", "claude:claude-opus-5-5"]}`. 항목은 `<provider>:<id>`이며 순서는 의미 없다(화면은 provider 그룹 안에서 id 정렬). **키가 없거나 `shown`이 비면 "전부 보임"**이다 (지금 파일이 그대로 돌아간다). `Default()`와 `init`은 `"models": {"shown": []}`를 쓴다 (§11 블록과 `config_test`의 `Default()` 비교를 같은 Task가 고친다). 모르는 provider 접두·빈 id는 설정 오류다. 엔진은 이 키를 읽기만 하고 쓰지 않는다 (역할 선택·실행에 영향 없음. 순전히 콘솔 표시용).
- **저장.** `core/config`에 `SaveShownModels(path string, shown []string, revision string) (string, error)` — `SaveRoles`와 같은 revision 비교(`ErrConfigChanged`)·`map[string]json.RawMessage` 최상위 치환·temp+rename이며 `models` 키만 바꾼다. 콘솔 `POST /settings/models` `{revision, shown:[…]}` → 200 `{revision}`, 409, 400 (쓰기 허용 경로·`Sec-Fetch-Site` 검사는 `/settings/roles`와 같다).
- **화면.** Role·모델 탭 맨 위에 카드 **"보일 모델"** 하나 (§17.34-3이 `사용 모델 · N개 ▾` 드롭다운 `.shown-menu`로 대체한다. 아래 그룹·상태 문구·저장·갱신 규칙은 그 패널 안에서 그대로다) (두 열 밖, 전체 폭). provider 그룹(Codex·Claude·xAI) 안에 후보마다 체크박스와 id. 그룹 머리의 표시는 17.31-1의 `status`로 가른다: `ok:false`면 흐린 `목록을 받지 못함 · 설정값만`과 사유(툴팁), `ok:true`인데 후보가 없으면 `이 provider의 모델 없음`, `/api/settings`만 받은 상태(조회 전)면 `목록 받는 중…`. 체크를 바꾸면 17.31-2의 자동 저장과 같은 debounce로 `POST /settings/models`를 보낸다 (roles 저장과 같은 직렬화 큐를 쓴다. 200·409·400 처리도 같다). 지금 어느 역할에 설정된 모델은 체크를 끌 수 없다(비활성 체크박스, 툴팁 "역할에 설정됨"). 카드 머리 오른쪽에 **`새 모델 갱신`** 테두리 버튼: `state.models`를 비우고 `/api/settings/models`를 다시 받아(§17.25-4의 페이지당 한 번 규칙의 예외. 조회는 provider당 10초 상한이므로 버튼은 누른 뒤 `갱신 중…`으로 잠근다) 카드와 아래 역할 select들을 다시 채운다. 이번 응답에 처음 나타난 id(직전 `state.models`에 없던 것)에는 `새 모델` 배지를 붙인다 (메모리뿐. 페이지를 떠나면 사라진다). 체크하지 않은 새 모델은 역할 select에 나타나지 않는다.
- **역할 select의 후보 = `shown` ∪ 지금 설정된 역할 모델.** `shown`이 비면 전부. 설정된 모델이 `shown`에 없어도 그 항목에는 보인다(17.31-2의 `(목록에 없음)`과 별개로 그냥 보인다). `끄기`(babysitter)는 늘 있다.
- **17.31-1의 `/api/settings`에 `models_shown`(설정의 배열 그대로)을 더한다.** `/api/settings/models` 응답은 바뀌지 않는다 (후보 전부).

#### 17.31-3 바뀌는 문장과 예산

이 절의 Task가 고친다: §11(JSON 블록에 `"models": {"shown": []}`와 설명 한 줄. `init`이 쓴다), §17.11-2 "Role·모델" 항목(provider 선택·입력칸 → 선택형 모델과 자동 저장, 카드 다섯, 보일 모델 카드), §17.11-5의 `/api/settings`·`/api/settings/models` 행(항목 형식, `models_shown`)과 `POST /settings/models` 행, §17.11-6(저장 버튼 없음은 UI 문장만. `SaveRoles` 규칙은 그대로. `SaveShownModels` 한 줄), §17.25-4(claude도 조회, 항목 형식, `새 모델 갱신` 예외), §17.26-4(두 열을 이 절로). `core/claude/options.go`의 `ModelsURL` 한 줄과 §13의 네트워크 목록(`api.anthropic.com`의 `/v1/models` GET 추가. host는 이미 허용).

예산: `cmd/theora` Go 약 110줄(모델 항목 형식·claude 조회·카탈로그 보관·저장 검사·`/settings/models`), `core/config` 약 40줄(`models` 키·검증·`SaveShownModels`), `console.js`·`views.js`·`console.css`(§3.1 밖), `core/claude` 1줄. `cmd/theora`는 지금 상한 6,360·측정 6,344라 **넘을 것이다**: 같은 PR에서 측정값으로 올리고 `core/policy`의 값과 §3.1의 표를 고친다 (두 Task 모두 §3.1의 측정한 상한 변경이 허용 경로다). `core/**` 합계도 같다.

#### 17.31-4 Task (Goal `p2-settings-select`)

절 순서와 무관하게 지금 등록한다 (2026-10-09 사용자 결정). Task 둘을 차례로 (둘 다 `cmd/theora`). Node 기반 브라우저 테스트는 쓰지 않는다 (2026-10-08 사용자 결정). JS·CSS는 Go 테스트가 제공 파일의 문자열을 단언한다 (§17.26-5와 같은 방식). 테스트는 실제 provider 네트워크와 운영 `.theora/`를 쓰지 않는다.

1. **`settings-models`** (17.31-1, 17.31-2의 서버 검사, 17.31-2b의 설정·저장·`models_shown`). 응답 형식이 바뀌므로 **지금의 소비자도 이 Task가 맞춘다**: `views.js roleEntry`의 datalist와 `console.js`의 datalist 채우기(§17.25-4)가 항목의 `.id`를 읽게 한다 (화면 재설계는 2가 한다. 이 Task 뒤에도 설정 화면은 지금 모양으로 동작해야 한다). 완료 조건: `TestConsoleModelItemsReadID`(제공되는 `views.js`·`console.js`가 후보를 `.id`로 읽고 `[object Object]`가 될 경로가 없음 — 소스 문자열 단언), `TestShownModelsConfig`(core/config: 키 없음·빈 배열 → 빈 `Shown`과 로드 성공, `Default()`·`init` 파일에 `"models": {"shown": []}`, 모르는 접두 `foo:x`·빈 id는 설정 오류, `SaveShownModels`가 `models` 키만 바꾸고 다른 키·순서를 보존하며 revision 불일치는 `ErrConfigChanged`), `TestConsoleShownModelsWrite`(httptest: `POST /settings/models` 200 → 파일의 `models.shown`과 새 `revision`, 옛 revision → 409, 잘못된 항목 → 400; `/api/settings`에 `models_shown`), `TestSettingsModelsIncludeClaude`(httptest 서버를 `ModelsURL`로 주입: 요청 헤더에 `Authorization: Bearer`·`anthropic-version`·`anthropic-beta`가 있고 `data[].id`가 `claude` 항목으로 돌아옴. 서버 오류·만료 자격이면 설정된 역할 모델만), `TestSettingsModelsCarryContextTokens`(codex 항목은 fixture 카탈로그의 `max_context_window`, `grok-4.7`·`claude-opus-*`는 표 값, 모르는 모델은 0. `/api/settings`의 `models`도 같은 형식), `TestRolesSaveRejectsUnknownWindow`(`claude-sonnet-5-5`에 `context_tokens` 0 → 400·문구에 role·index·model, 파일 불변; 같은 모델에 200000이면 200; 표에 있는 모델은 0이어도 200; fixture 카탈로그에만 있는 codex 모델(`gpt-6-astra`)은 보관한 카탈로그로 0이어도 200이고 보관이 없으면 주입된 조회로 한 번 받은 뒤 200), `TestSettingsModelsListedFlag`(provider가 돌려준 id는 `listed:true`, 설정에만 있는 같은 id·같은 창의 항목은 `listed:false`, 조회 실패 provider의 설정값은 `listed:false`), `TestSettingsModelsStatus`(성공한 빈 목록 `data: []` → `status.<p>.ok:true`와 빈 배열; 자격 없음·HTTP 500·만료 → `ok:false`와 scrub한 사유, 설정된 모델이 없는 provider도 `status`에 있음; `/api/settings`에는 `status` 없음). 기존 `console_models_test.go`의 0-창 fixture는 새 판정에 맞게 고치되 상속 단언은 유지한다.
   - 변경 허용 경로: `cmd/theora/*.go`(콘솔 설정·쓰기·테스트), `cmd/theora/console/views.js`·`console.js`(후보 `.id` 읽기만), `core/config/**`, `core/claude/options.go`, `core/claude/*_test.go`, `core/policy/**`(상한만), `docs/core/DESIGN.md`(§11·§13·§17.11-5·§17.11-6·§17.25-4의 17.31-3 문장, §3.1의 측정한 상한 변경, §17.31만).
2. **`settings-select`** (17.31-2의 화면, 17.31-2 독립 두 열, 17.31-2b의 카드·갱신). 완료 조건: `TestConsoleShownModelsCard`(`views.js`가 두 열 위에 `보일 모델` 카드를 그리고 provider 그룹마다 후보 체크박스(설정된 모델은 `disabled`), 그룹 머리 세 분기(`status.ok:false` → `목록을 받지 못함 · 설정값만`과 사유 툴팁, `ok:true`+빈 후보 → `이 provider의 모델 없음`, `status` 없음 → `목록 받는 중…`), `새 모델 갱신` 버튼; 역할 select의 option이 `shown` ∪ 설정된 모델이고 `shown`이 비면 전부), `TestConsoleModelsRefresh`(`console.js`에 체크 변경이 `/settings/models`를 같은 debounce·큐로 부르는 분기, 갱신 버튼이 `state.models`를 비우고 `/api/settings/models`를 다시 받아 카드·select를 다시 채우며 버튼을 `갱신 중…`으로 잠그고, 직전 목록에 없던 id에 `새 모델` 배지를 붙이는 분기), `TestConsoleRoleSelectOnly`(제공되는 `views.js` 소스 문자열 단언: `roleEntry` 템플릿에 `<select name="model">`과 provider별 `<optgroup>`이 있고 `name="provider"`·`<input name="model"`·`datalist`가 파일 어디에도 없음; option value가 `<provider>:<id>` 형식; `(목록에 없음)` 분기가 `listed`를 본다; babysitter 첫 option 빈 값 `끄기`; **`settings` 템플릿을 포함해 `views.js`·`console.js` 어디에도 `save-roles` 문자열이 없음** — 지금 버튼은 `settings`가 그리고 `console.js`는 `$('save-roles')`로 참조한다), `TestConsoleRolesAutosave`(제공되는 `console.js` 소스 문자열 단언: `rolesDirty` 참조가 없고, 모델 `change`·effort `change`·fast·`context_tokens`·↑↓·삭제에서 300ms debounce 뒤 `/settings/roles`를 부르는 함수 하나를 쓰며, `post`가 HTTP 상태를 돌려주고, 보내는 중 변경은 큐에 모였다가 응답의 `revision` 반영 뒤 한 번 더 보내며(동시 요청 없음), 200 분기가 설정 화면 재적재(`refresh(true)`)를 부르지 않고 `저장됨` 시각만 쓰며, 409 분기가 타이머·큐를 비운 뒤 `/api/settings`를 다시 받고 알림 문구를 쓰고, 400 분기가 항목 아래에 문구를 쓰며, `context_tokens` 0인 미확인 모델에서는 저장 함수를 부르지 않고, 계정·Telegram 동작의 재적재 호출은 그대로 있음), `TestConsoleRoleColumnsIndependent`(`console.css`의 900px 이상 규칙이 `.role-col`에 `flex-direction: column`을 주고 `.role-grid`에 `grid-template-columns: repeat(2`가 없음; 900px 미만 규칙이 `.role-col { display: contents }`와 카드 `order` 1~5를 줌; `views.js roleCards`가 `.role-col` 둘에 Implementer·Maestro / Reviewer·Briefer 순으로 넣고 Babysitter를 `(height(left)<=height(right)?left:right).push('babysitter')`로 붙이며 각 카드에 `data-role`별 order class가 있음), `TestConsoleUnknownWindowMarksRequired`(`console.js`가 `context_tokens` 0인 선택에서 `고급`을 열고 입력에 `required` 표식 class를 붙이는 분기를 가짐), `TestConsoleRoleDragReorder`(제공되는 소스 문자열 단언: `views.js roleEntry`의 `.model-line`에 `aria-roledescription`이 있고 `draggable=`·`dragstart`·`dragover`·`ondrop`은 `views.js`·`console.js` 어디에도 없음; `console.js`에 `pointerdown`·`pointermove`·`pointerup`·`pointercancel` 처리와 `setPointerCapture`, 6px 문턱, `cloneNode(true)`로 만든 ghost를 `position: fixed`·`pointer-events: none`으로 `document.body`에 붙여 `transform`으로 옮기는 코드, placeholder를 `insertBefore`로 세로 중앙 기준으로 옮기는 코드, FLIP용 `translateY` 적용, `.model-edit`·effort 슬라이더 안에서 시작한 드래그를 무시하되 `.model-name`에서는 시작하는 분기, 실제 드래그 뒤 이어지는 `click`을 한 번 삼키는 `dragged` 플래그, 드래그 중(`state.dragging`) 자동 저장 함수가 보내지 않고 대기로 남기며 놓기·취소 뒤 한 번 보내는 분기, 놓을 때 순서가 바뀐 경우에만 `dataset.edited='true'` → `data-index`·↑↓ 재부여 → 자동 저장 함수 호출 **이 순서로** 부르는 drop 처리, `pointercancel`에서 원래 순서 복귀 뒤 대기 중 변경 전송, 다른 카드로의 이동 없음; ↑·↓ 버튼은 남아 있음; `console.css`에 `.model-line { touch-action: none }`, ghost·placeholder 규칙, 항목 `transition: transform`). 기존 `TestConsoleSettingsBabysitterCard`·`TestConsoleModelsLazy`(이름이 다르면 §17.25-4의 지연 조회를 단언하는 기존 테스트)·`TestConsoleEngineActionWaits`는 새 화면에 맞게 고친 뒤 통과한다.
   - 변경 허용 경로: `cmd/theora/console/console.js`·`views.js`·`console.css`, `cmd/theora/*_test.go`, `cmd/theora/console_settings.go`(응답 필드가 더 필요할 때만), `core/policy/**`(상한만), `docs/core/DESIGN.md`(§17.11-2·§17.11-6·§17.26-4의 17.31-3 문장, §3.1의 측정한 상한 변경, §17.31만).
- 운영 확인(Goal 뒤 운영 세션): UI 재시작 뒤 Role·모델 탭에서 Claude 그룹이 보이고, Babysitter 카드에서 `gpt-6-astra`를 고르면 `저장됨`이 뜨고 `theora.json`에 `roles.babysitter`가 생기며, `끄기`를 고르면 키가 사라지는지, `claude-fable-5-1`을 고르면 `context_tokens`를 요구하는지, Briefer를 펼쳐도 Babysitter가 움직이지 않는지 1440×900에서 본다. 근거는 `.theora/evidence/`에 남긴다.

### 17.32 merge conflict는 같은 attempt의 round로 푼다 (head sync 포함)

**관측 (2026-10-09 21:05 KST, `p2-babysitter/babysit-engine` a1 merge run 1452).** implement·gate·review를 통과한 후보가 merge 6-2에서 `merge_conflict`로 끝났다. a1의 base는 8c9525b6이었고 그 사이 통합 브랜치에 `p2-log-view`의 Task 병합과 설계 PR #527·#528이 들어와 일곱 파일이 겹쳤다 (`docs/core/DESIGN.md`, `docs/core/TASKS.md`, `core/policy` 테스트 둘, 콘솔 `console.js`·`views.js`·`console_models_test.go`). 다섯은 Task 간 충돌이고 둘은 사람의 설계 PR이다. 더 중요한 것은 시점이다: T-131은 provider 실패로 `ready`가 됐다가 T-132 병합 직후(11:49:12Z)에 §17.16으로 **옛 base 위에서** 재개됐다. 충돌은 그때 이미 확정됐고 16분 뒤 merge에서 발견됐다. §1.2·§4.3의 규칙대로 attempt가 실패해 a2가 salvage patch로 처음부터 다시 구현했다 (a1 implement 16분·비캐시 395k, a2 재구현 13분 + gate·review 반복). 사용자 결정 (2026-10-09): patch로 재구현하는 것은 토큰보다 시간이 아깝다. 충돌을 그 자리에서 풀고 같은 attempt를 잇는다.

**원칙.** 텍스트 충돌은 의미 충돌(병합 tree gate 실패, §17.22-2)과 같은 등급이다: 같은 worktree·같은 대화에서 round 하나로 푼다. attempt·salvage·새 대화는 쓰지 않는다. 그리고 충돌을 **가장 이른 시점**(재개·capture)에 드러내 review 뒤에 터지는 빈도를 줄인다. review 중 head가 움직이는 경합은 남지만(사람의 설계 PR 등) 그때도 같은 round로 끝난다.

#### 17.32-1 충돌 round (merge 6-2를 바꾼다)

6-2에서 integration worktree의 `git merge --no-ff --no-commit <candidate>`가 conflict면 지금처럼 `git merge --abort`한다 (integration worktree는 늘 깨끗하다). 그 다음이 바뀐다. 이 attempt의 **충돌 round 수가 2 미만**(상수. 아래 "한도")이면:

1. **먼저 기록한다 (worktree는 건드리지 않는다. §17.22-2-1과 같은 순서).** abort 전에 integration worktree에서 충돌 파일 목록(`git diff --name-only --diff-filter=U`)을 읽는다. merge run result에 `"continue":{"kind":"conflict","base":"<H>","candidate":"","previous_base":"<B>","previous_candidate":"<C>","files":["<경로>", …],"commits":["<12자> <제목>", …]}`를 적는다 (`H` = 지금 읽은 통합 head, `B` = 이 merge 직전의 base(= `C`가 실제로 포함한 마지막 통합 commit), `C` = 이 merge의 candidate, `commits`는 `git log --oneline <B>..<H>`의 50줄까지). merge run은 **`merge_conflict`로 닫되** `continue`가 있으면 attempt를 소모하지 않는다 (§17.22-2의 `merged_gate_failed`와 같은 규칙. §4.4의 "attempt를 소모하지 않는 것" 목록에 "`continue`가 있는 `merge_conflict`"를 더한다). Task는 `running`, attempt 그대로, 전이 없음. attempt 상태는 `base_commit` = `H`, `candidate_commit`은 비움, round+1. 중단돼 `continue` 없이 `interrupted`로 닫힌 merge run은 §17.2 표의 merge 행대로 6-1부터 다시 한다 (worktree를 건드리지 않았으므로 안전하다).
2. **Task worktree에 head를 병합한다 (round+1 implement run 안, 첫 요청 전. §17.22-2-1의 worktree 옮기기와 같은 자리).** worktree에 `MERGE_HEAD`가 없고 HEAD가 `C`면 `git merge --no-ff --no-edit <H>`를 실행한다. 충돌이 나면(같은 두 commit이므로 integration과 같은 파일에서 난다) 그대로 둔다: 표식이 든 파일과 `MERGE_HEAD`가 worktree에 남는다. `MERGE_HEAD`가 이미 있고 HEAD가 `C`면(중단 뒤 재진입) 그대로 쓴다. 그 밖(HEAD가 `C`도 아니고 `C` 위의 커밋도 아님)이면 그 implement run은 `internal_error`다. (병합이 깨끗하게 끝나면 — 이론상 integration과 결과가 같아야 하므로 드물다 — 그 병합 commit을 candidate로 두고 implement 없이 gate부터 간다. 이 round는 충돌 round로 센다.)
3. **RoundMessage.** `# Round <n>` 다음에 `# Merge conflict` 절: "통합 브랜치가 `<이전 base 12자>`에서 `<H 12자>`로 움직였고 엔진이 그 head를 이 worktree에 병합하려 했으나 아래 파일에서 충돌했다. worktree에는 git 충돌 표식(`<<<<<<<`, `=======`, `>>>>>>>`)이 남아 있다. 각 파일의 표식을 풀어 두 변경의 의도를 모두 지켜라. 그 사이 들어온 커밋은 아래와 같다. 다 풀면 자기가 바꾼 패키지의 테스트를 돌리고 `submit`하라. 이제 diff의 기준 `base_commit`은 `<H>`다." 그 뒤 `# Conflict files`(목록)와 `# Upstream commits`(`commits`). findings·dispositions는 gate fix round와 같다 (`# Findings` 없음, dispositions `[]`). 같은 implementer 대화를 이어 간다. 새 round라 예산 이월은 없다.
4. **capture.** `git add -A` 뒤 **`MERGE_HEAD`가 있으면 status가 비어 있어도 commit한다** (`core/gitops` `Capture`의 `ErrNothingToCommit` 판정 앞에 둔다. 해소 결과가 `C`의 tree와 같아도 `H`를 부모로 넣는 병합 commit이 필요하다). commit은 부모가 둘(`C`, `H`)이고 그것이 새 candidate다. 커밋 전에 **표식 검사**를 한다: 대상은 `git diff --name-only --cached`의 모든 파일(삭제된 경로는 건너뛴다. 옮겨진 파일도 잡힌다)이고, 판정은 줄 머리 `<<<<<<< `로 시작해 `=======` 한 줄을 지나 `>>>>>>> `로 끝나는 **세 줄의 짝**이 있는가다 (상태 기계. 짝 밖의 `=======` 한 줄 — Markdown 밑줄 등 원래 있던 내용 — 은 표식이 아니다. 읽기 오류는 `internal_error`). 하나라도 있으면 커밋하지 않고 capture run을 새 failure **`conflict_unresolved`**(§4.4에 더한다. attempt를 소모하지 않는다)로 닫은 뒤 round+1 implement를 연다: RoundMessage는 `# Round <n>` + `# Conflict markers left`(남은 파일·줄 번호 목록, "표식을 전부 지우고 다시 submit하라"). 이것도 충돌 round로 센다. 이 capture result에는 `continue.kind:conflict_unresolved`와 현재 base·빈 candidate·이전 base·이전 candidate·남은 파일 및 줄 번호를 기록하여 같은 복원 경로에서 RoundMessage를 재생성한다. Go 파일의 표식은 gate가 잡겠지만 문서·JSON의 표식은 잡지 못하므로 이 검사가 필요하다. 이 검사는 순수 함수(파일 내용 → 남은 줄 번호)다.
5. **그 뒤는 보통 round다.** gate(Task worktree = 병합된 tree) → review(`H..candidate`, 새 reviewer 대화. 병합 commit의 `H` 대비 diff는 Task의 변경과 충돌 해소뿐이다. reviewer packet의 `# Repository`에 "이 후보는 통합 head `<H>`를 병합한 뒤의 것이며 round <n>은 충돌 해소였다" 한 줄과 `# Conflict files`를 더한다) → merge(head가 여전히 `H`면 fast-forward 후보, 움직였으면 다시 6-2. 또 충돌이면 한도 안에서 다시 1부터).

**한도.** 충돌 round(1~4의 `conflict`·`conflict_unresolved`)는 **`max_fix_rounds`에 세지 않는다** (기본값 2는 최초 구현 + 수정 1회라, 세면 충돌 하나가 review findings를 고칠 round를 빼앗는다). 대신 attempt당 **2회**(상수)까지다. 세 번째 충돌은 지금처럼 attempt 실패 `merge_conflict`(§4.3 "attempt 실패 시" 그대로. salvage·§17.22-4 판정). **attempt 실패 시 worktree에 `MERGE_HEAD`가 있으면 salvage 전에 `git merge --abort`한다** (해소 중이던 내용은 버린다. 표식이 든 파일을 carry commit이나 salvage에 넣지 않는다. abort 뒤 HEAD는 `C`다). abort가 남긴 새 경로·관련 없는 편집도 `add -A` 뒤 staged blob에서 표식을 검사한다. 표식 짝이 남은 변경 경로만 `git --literal-pathspecs restore --source=HEAD --staged --worktree -- <path>`로 되돌린다 (HEAD에 없는 새 파일은 제거). 표식 없는 편집은 유지한다. abort 뒤의 **base는 `H`가 아니라 `continue.previous_base`(`B`)다**: `C`는 `H`를 포함하지 않으므로 `H`를 base로 남기면 다음 attempt의 이어받기(§17.22-4)가 "head가 base와 같다"고 보아 병합을 건너뛰고, 그 뒤 merge의 fast-forward 판정이 `C`를 거부한다. 그래서 실패를 기록하는 그 run의 result에 `"after_abort":{"base":"<B>","candidate":"<C>"}`를 적고, attempt 상태와 §17.22-4의 "기록한 마지막 commit"·base 판정은 run을 거슬러 읽을 때 이 값을 `continue`보다 우선한다 (durable 기록은 run result뿐이다). 다음 attempt의 이어받기(§17.22-4)는 17.32-2대로 head 병합이 충돌해도 이어받되 병합하지 않으며, 그 attempt의 첫 capture 뒤 17.32-1이 새 허용량(2회)으로 round를 연다. round 번호의 의미는 바뀌지 않는다 (implement round 하나가 열릴 때 1 오르고 그 round의 capture·gate·review·merge run이 같은 번호를 쓴다). 바뀌는 것은 두 한도 비교(`attempt.go`의 `rounds` 루프와 `merge_gate.go`의 `mergedGate`)다: `round` 대신 **보통 round 수** = 1(최초 구현) + gate_failed·review_rejected·merged_gate_failed가 연 round 수를 `max_fix_rounds`와 비교한다. 충돌 round(conflict·conflict_unresolved가 연 것)는 세지 않는다. 재시작 뒤에는 그 attempt의 run 행에서 각 implement run 앞에 닫힌 stage의 failure·`continue.kind`로 같은 수를 다시 센다. 예: `max_fix_rounds` 2에서 충돌 round 뒤 review `changes_requested`는 fix round를 열고(보통 round 2), 그 다음 review 거절은 attempt 실패다.

**복원 (§17.2·§17.16·§17.22-2-5와 같은 자리).** `continue.kind == "conflict"`인 `merge_conflict` run(merge 또는 17.32-2의 capture)을 읽으면 base를 `H`로, candidate를 비우고 `previous_candidate`를 `C`로 기억한다. 재진입: (a) 가장 최근 run이 그 run이면 round+1 implement를 연다. 2의 worktree 판정(`MERGE_HEAD` 있음·HEAD `C` → 그대로, 없음·HEAD `C` → 병합 실행, 그 밖 → `internal_error`)을 하고, RoundMessage는 3을 result에서 다시 만들며, 대화는 가장 최근 implement run에서 복원한다. (b) round+1 implement에 `model_request`가 없으면 (a)와 같다. (c) 있으면 §17.2의 implement 행대로 잇는다 (worktree 판정은 (a)와 같다). `conflict_unresolved` capture run 뒤의 재진입도 같다 (가장 최근 run이 그 capture면 round+1 implement를 (a)처럼 연다. 표식 검사는 다음 capture가 다시 한다). **capture의 "이미 커밋됨" 판정**(§17.2의 capture 행. `restart_stages.go`는 지금 HEAD가 직전 candidate와 다르면 커밋된 것으로 본다)은 충돌 round에서는 다르다: 이 round가 충돌 round면 "커밋됨"은 **`H`가 HEAD의 조상이고 `MERGE_HEAD`가 없음**이며, HEAD가 `C`이고 `MERGE_HEAD`가 있으면 아직 capture 전이다 (HEAD ≠ base(`H`)라는 사실만으로 커밋됐다고 보지 않는다).

#### 17.32-2 head sync: 재개와 capture에서 먼저 맞춘다

- **재개 때 (§17.16-2, §17.2 시작 시 재진입, §17.22-4 이어받기).** 같은 attempt의 implement run을 이어 열기 직전(첫 요청 전), 통합 head `H`가 attempt의 base와 다르면 **먼저 worktree 상태를 본다**: `MERGE_HEAD`가 있으면(충돌 round 진행 중) sync하지 않는다 (outcome `pending_merge`. 그 round의 capture 뒤 17.32-2의 capture sync가 받는다); `git status --porcelain`이 비어 있지 않으면(커밋 전 편집이 남은 implement run) sync하지 않는다 (outcome `dirty`. 편집을 보존한다. 충돌·sync는 capture 뒤로 미룬다); 둘 다 아니면 `git merge --no-ff --no-edit <H>`를 시도한다. **깨끗하면** base = `H`로 바꾸고(열리는 implement run의 `base_commit`이 `H`. 이어진 run 행의 열도 새 값), **round ≥ 2라 candidate `C`가 있으면 candidate도 그 병합 commit `M`으로 바꾼다** (변경 없이 submit하면 capture가 `M`을 그대로 쓰고 review는 `H..M`을 본다. `C`를 다시 쓰지 않는다). **sync는 이전 gate 결과를 무효로 한다**: 변경 없는 capture 뒤 gate를 건너뛰고 review로 가는 지금의 지름길(`round_stages.go`: capture 전후의 candidate가 같으면 gate 생략)은 **그 candidate에 대해 이 attempt에서 `succeeded`로 끝난 gate run이 있을 때만** 쓴다. `M`은 아직 gate를 지나지 않았으므로 gate가 돈다 (재시작 뒤에도 run 행의 gate 기록으로 같은 판정), `# Restart`(또는 `# Attempt`) 메시지에 한 문장을 더한다: "통합 브랜치가 `<이전 base 12자>`에서 `<H 12자>`로 움직여 엔진이 그 head를 이 worktree에 병합했다 (HEAD `<12자>`). diff의 기준은 이제 `<H>`다." **충돌이면 `git merge --abort`하고 아무것도 바꾸지 않는다** (implementer가 작업 중인 worktree에 표식을 끼얹지 않는다. 충돌은 capture 뒤 17.32-1이 받는다). git이 병합을 시작하지 못하고 거부한 경우(`MERGE_HEAD` 없이 exit≠0)는 `dirty`와 같이 다룬다. §17.22-4의 3단계("conflict면 이어받지 않는다")는 **이어받되 병합하지 않는다**로 바꾼다: 이어받기의 가치는 worktree와 대화이고, 충돌은 그 attempt의 첫 capture 뒤 17.32-1이 round로 푼다. 어느 쪽이든 결과를 그 run의 `note` `{"head_sync":{"from":"<이전 base>","to":"<H>","outcome":"merged"|"conflict"|"same"|"dirty"|"pending_merge","candidate":"<M 또는 빈 값>"}}`로 남기며, **복원은 이 note를 읽어** `merged`면 base·candidate를 `to`·`candidate`로 바꾼다 (note가 durable 기록이다. 그 run이 `interrupted`로 끝나도 다음 재진입은 worktree HEAD(`M`)와 note가 맞는지 확인하고 같은 값을 쓴다). 병합 tree fix round의 요청 없는 implement도 복원된 sync를 이전 merged continuation보다 먼저 적용하며, 이전 base·candidate로 되돌리지 않는다.
- **capture 뒤 (§4.3-3과 4 사이).** capture가 candidate `C`를 커밋한 직후, 통합 head `H`가 base `B`와 다르면 **먼저 capture run에 `note` `{"capture_sync":{"from":"<B>","to":"<H>","candidate":"<C>"}}`를 남기고**(durable 의도. worktree를 건드리기 전) 그 다음 Task worktree에서 `git merge --no-ff --no-edit <H>`를 시도한다. **깨끗하면** 그 병합 commit `M`이 candidate가 되고 base = `H`다 (capture run result에 `"synced":{"base":"<H>","candidate":"<M>"}`). 그러면 gate·review가 **최종 tree**를 보고, merge 6-1에서 head가 여전히 `H`면 fast-forward라 **병합 tree gate(6-2)를 돌지 않는다** (지금은 head가 움직였으면 gate를 두 번 돈다. `M`의 gate는 이 round의 gate가 한다 — 위 "sync는 이전 gate 결과를 무효로 한다"). **충돌이면** 17.32-1의 1·3을 capture run 안에서 바로 한다: 표식을 남긴 채 capture run을 `merge_conflict`(`continue.kind:"conflict"`, `previous_base` = `B`, `previous_candidate` = `C`, attempt 소모 없음)로 닫고 round+1 implement를 연다 (gate·review 전이므로 가장 싸다). 한도는 17.32-1과 같다. **복원 (capture run이 `capture_sync` note를 남긴 채 `interrupted`로 끝났을 때).** 재진입은 그 capture를 다시 열지 않고 **같은 round의 새 capture run 하나를 열어** worktree 상태에 따라 **보통의 durable result로 바로 닫는다** (그 뒤의 모든 판정 — §17.2 순서 검사·재진입·17.32-1의 복원·round 세기 — 은 이 새 run의 result를 읽는다. implement run의 note에 continuation을 두지 않는다): (i) HEAD가 `C`이고 `MERGE_HEAD`가 있음 → 충돌이 났던 것이다. `git diff --name-only --diff-filter=U`로 `files`를 다시 읽어 새 capture run을 `merge_conflict` + `continue{kind:conflict, previous_base:B, previous_candidate:C, files, commits}`로 닫고 17.32-1의 3(round+1 implement)으로 간다. (ii) HEAD가 부모 `C`·`H`를 가진 병합 commit → 깨끗한 sync가 끝났으나 result를 쓰기 전에 죽은 것이다. 새 capture run을 `succeeded` + `synced{base:H, candidate:HEAD}`로 닫고 gate로 간다. (iii) HEAD가 `C`이고 `MERGE_HEAD`가 없음 → sync 전(또는 abort됨)이다. 새 capture run이 note를 다시 남기고 sync를 다시 한다 (보통 경로). 반복 중단도 같다: 새 capture run이 result 전에 또 죽으면 다음 재진입이 같은 세 경우를 다시 판정한다. 새 run의 첫 note 전 중단이면 같은 attempt·round에서 연속된 interrupted capture run들을 거슬러 원래 `capture_sync` 의도를 찾는다 (완료된 capture·다른 stage·다른 round를 넘지 않는다). §17.2의 capture 행("HEAD가 직전 candidate와 다르면 커밋된 것")은 `capture_sync` note가 있는 interrupted run에는 적용하지 않는다 — 이 절차가 대신한다.
- **바뀌지 않는 것.** merge 6-1~6-5의 절차와 CAS·`main_checkout_dirty`, 병합 tree gate와 §17.22-1·2(head가 review 중에 움직인 경우에 여전히 필요하다), `touches` 배제(§4.5), salvage(한도 초과의 attempt 실패에 그대로), `merge_raced`.

#### 17.32-3 gitops와 기록

- `core/gitops`에 `MergeHead(ctx, worktree, commit string) (conflicts []string, err error)`: `git merge --no-ff --no-edit <commit>`; exit 0이면 `nil, nil`; conflict(`MERGE_HEAD`가 생김)면 `git diff --name-only --diff-filter=U`의 목록과 `nil`; `MERGE_HEAD` 없이 exit≠0이면(dirty 거부 등) sentinel `ErrMergeRefused`; 그 밖의 오류는 `err`. `PendingMerge(ctx, worktree) bool`은 `MERGE_HEAD` 존재. 호출자가 abort할지 정한다 (`AbortMerge(ctx, worktree)` = `git merge --abort`). `force`·`reset --hard`·`clean`은 쓰지 않는다 (§9). 기존 안전 테스트 `TestNoForbiddenGitArguments`는 금지 인자만 보므로 바꾸지 않고 그대로 통과해야 하며, 새 명령은 행위 테스트(`TestGitMergeHeadReportsConflicts`)로 검증한다. `UpstreamLog(ctx, from, to) []string`은 `git log --oneline <from>..<to>` 50줄. `Capture`는 `MERGE_HEAD`가 있으면 빈 status에도 commit한다 (17.32-1-4).
- 표식 검사는 `core/engine`의 순수 함수(파일 내용 → 남은 줄 번호)다.
- `theora log`·콘솔 로그: `head_sync` note와 `continue.kind:"conflict"` result는 다른 note·result처럼 보인다. 콘솔 Task 상세의 run 머리줄에 `merge_conflict`가 `continue`를 가지면 `(round로 이어감)`을 덧붙인다 (§17.29의 요약 규칙 자리).

#### 17.32-4 바뀌는 문장과 예산

이 절의 Task가 고친다: §1.2 표의 "Maestro conflict repair" 행 Phase 1 열("merge conflict는 attempt 실패…"를 "텍스트 충돌은 같은 attempt의 round로 푼다(§17.32). 3회째는 attempt 실패"로), §4.3-3(capture 뒤 sync)·§4.3-6-2(conflict 분기)·"attempt 실패 시" 머리, §4.4(`conflict_unresolved` 추가, 소모하지 않는 목록에 `continue`가 있는 `merge_conflict`·`conflict_unresolved`), §9(허용 git 명령), §17.2 재진입 표(conflict merge·capture 행), §17.16-2(재개 sync 한 문장), §17.22-4-3(이어받되 병합하지 않음), §17.22-5 표(`merge_conflict` 행은 한도 초과 경우만). §0.4 표의 "Spill" 행은 그대로다 (라운드 소진 뒤 통합하지 않는다는 결정은 바뀌지 않는다).

예산: `core/engine` 약 220줄(충돌 round·sync·표식 검사·round 세기·복원), `core/gitops` 약 50줄, `core/graph` 0~10줄(failure enum). `core/engine`은 지금 상한 6,500·측정 6,452라 **넘을 것이다**: 같은 PR에서 측정값으로 올리고 `core/policy`의 값과 §3.1 표를 고친다 (2026-10-07 사용자 결정: 상한을 올리지 쪼개지 않는다). `core/**` 합계도 같다.

**측정 (병합 뒤 두 Goal, 운영 세션).** events로 센다: `head_sync` outcome 분포(same·merged·conflict), 충돌 round 수와 걸린 시간·비캐시 토큰(17.32-1의 3~5 전체), `conflict_unresolved` 수, 한도 초과 `merge_conflict` 수, 병합 tree gate(6-2)가 돌지 않은 비율. 이번 관측의 기준값: 충돌 하나 = attempt 하나(재구현 13분 + gate·review).

#### 17.32-5 Task (Goal `p2-conflict-round`)

절 순서와 무관하게 §17.31 뒤에 등록한다 (2026-10-09 사용자 결정). Task 둘을 차례로 (둘 다 `core/engine`). 테스트는 임시 저장소(§17.22-6의 규칙)와 scripted provider만 쓴다.

1. **`conflict-round`** (17.32-1, 17.32-3, 17.32-4의 §4.4·§9). 완료 조건: `TestE2EMergeConflictOpensRound`(fake 저장소: 후보가 base 위에서 파일 F를 바꾸고 통합 head가 그 사이 F를 다르게 바꿈 → merge run이 `merge_conflict`+`continue.kind:conflict`·`previous_candidate`·files `[F]`·commits로 닫히고(worktree는 아직 그대로) attempt·Task 상태 불변, 다음 implement run이 첫 요청 전에 worktree를 병합해 `MERGE_HEAD`와 표식을 남기고 같은 대화(`continued_from` 없음, Prior 있음)에 `# Round`·`# Merge conflict`·`# Conflict files`·`# Upstream commits`; scripted implementer가 표식을 풀고 submit → capture가 부모 둘인 commit, gate → review(packet에 sync 문장과 `# Conflict files`) → merge가 fast-forward·병합 tree gate 없음 → `done`; 변형: 해소 결과가 `C`의 tree와 같아도 capture가 부모 둘인 commit을 만든다), `TestCaptureRejectsLeftConflictMarkers`(표식이 남은 채 submit → capture `conflict_unresolved`, 커밋 없음, round+1의 `# Conflict markers left`에 파일·줄 번호, 다음 submit에서 통과; 짝 밖의 `=======` 한 줄(Markdown 밑줄)만 있는 문서는 통과; 표식이 든 파일을 다른 경로로 옮겨도 잡힘), `TestConflictRoundsDoNotCountAsFixRounds`(`max_fix_rounds` 2에서 충돌 round 뒤 review `changes_requested` → fix round가 열림, 그 다음 review 거절은 attempt 실패 `review_rejected`; 충돌 round 셋째는 attempt 실패 `merge_conflict`이고 salvage 전에 `MERGE_HEAD`가 abort돼 HEAD가 `C`이며 result `after_abort`의 base가 `B`이고 attempt 상태의 base 판정이 그 값을 쓴다; 재시작 뒤에도 같은 수로 센다. 이어받기 뒤 다시 충돌 round가 열리는 것은 `head-sync`의 `TestInheritKeepsWorktreeOnConflict`가 본다), `TestConflictRoundRestoresAfterRestart`(세 중단 지점: merge run이 `continue`로 닫힌 직후(worktree 병합 전) → round+1 implement가 병합을 수행; round+1의 첫 요청 뒤(`MERGE_HEAD` 있음) → 그대로 이어 감; 해소 submit 뒤 capture 커밋 전 → capture가 "커밋됨"으로 오판하지 않고 부모 둘인 commit을 만듦), `TestGitMergeHeadReportsConflicts`(core/gitops: 깨끗/충돌/`ErrMergeRefused`(dirty worktree)/오류, `PendingMerge`, `AbortMerge` 뒤 worktree가 병합 전과 같음, `UpstreamLog` 50줄 상한, `Capture`가 `MERGE_HEAD` 있을 때 빈 status에도 commit), 기존 `TestNoForbiddenGitArguments`는 바꾸지 않고 통과.
   - 변경 허용 경로: `core/engine/**`, `core/gitops/**`, `core/graph/**`(failure enum·소모 규칙만), `core/store/runs.go`(failure 검증 목록에 `graph.ConflictUnresolved` 추가)·`core/store/runs_test.go`(그 검증 추가만; 2026-10-09 사용자 승인), `core/agent/**`(RoundMessage 제목을 agent가 받는다면 그 부분만), `core/policy/**`(상한만), `docs/core/DESIGN.md`(§1.2·§4.3·§4.4·§9·§17.2·§17.22-5의 17.32-4 문장, §3.1의 측정한 상한 변경, §17.32만), `docs/core/TASKS.md`.
2. **`head-sync`** (17.32-2, 17.32-3의 note·콘솔 머리줄, 17.32-4의 §17.16·§17.22-4). 완료 조건: `TestRestartSyncsCleanHead`(§17.16 재개와 시작 시 재진입 둘 다: head가 base와 다르고 worktree가 깨끗하며 병합이 깨끗 → 이어 연 implement run의 `base_commit`이 `H`, worktree HEAD가 병합 commit `M`, `# Restart`에 sync 문장, note `head_sync` `merged`+`candidate`; round ≥ 2(review fix round)면 candidate가 `M`이고 변경 없이 submit하면 capture가 `M`을 쓰며 **gate가 `M`에서 돌고 나서** review가 `H..M`을 본다(gate 생략 없음. 한 번 더 재시작해도 같다); 같으면 `same`이고 문장 없음; 그 run이 `interrupted`로 끝난 뒤 재진입이 note로 같은 base·candidate를 복원), `TestRestartSyncConflictLeavesWorktree`(충돌 → abort, worktree·base 불변, note `conflict`, 그 뒤 capture에서 17.32-1이 round를 엶; 커밋 전 편집이 남은 worktree → 병합 시도 없이 note `dirty`, 편집 보존; `MERGE_HEAD`가 있는 worktree → note `pending_merge`, 그대로), `TestInheritKeepsWorktreeOnConflict`(§17.22-4 3단계: head 병합이 충돌해도 이어받고 base는 이전 값, note `conflict`; 앞 attempt가 한도 초과 `merge_conflict`로 끝나 `after_abort{base:B}`를 남겼고 통합 head가 그대로 `H`면 base `B`로 이어받아 첫 capture 뒤 sync가 새 허용량으로 충돌 round를 연다 — 건너뛰지 않음), `TestCaptureSyncSkipsMergedGate`(capture 뒤 head가 움직였고 깨끗 → result `synced`, candidate가 병합 commit, gate·review가 그 tree, merge가 fast-forward이고 6-2 gate run이 없음), `TestCaptureSyncConflictOpensRound`(capture 뒤 충돌 → `capture_sync` note가 병합 전에 있고 capture run `merge_conflict`+`continue`(`previous_base`·`previous_candidate`), round+1의 `# Merge conflict`, gate·review 없음; 중단 세 지점: `C` 커밋 뒤 note 전 → 보통 복원, note 뒤 병합 충돌 뒤 result 전 → 새 capture run이 `continue`로 닫히고 round+1, 깨끗한 병합 뒤 result 전 → 새 capture run이 `synced`로 닫히고 gate; 두 번째 재시작: 새 capture run이 result 전에 또 죽음 → 같은 판정, round+1 implement의 첫 요청 전·뒤에 또 죽음 → §17.2 순서 검사가 거부하지 않고 17.32-1 복원 (a)·(c)대로 이어 감), `TestConsoleLogMarksContinuedConflict`(콘솔 로그 run 머리줄에 `(round로 이어감)`).
   - 변경 허용 경로: `core/engine/**`, `core/gitops/**`, `cmd/theora/console_log*.go`·`cmd/theora/*_test.go`(머리줄만), `core/policy/**`(상한만), `docs/core/DESIGN.md`(§4.3·§17.2·§17.16·§17.22-4의 17.32-4 문장, §3.1의 측정한 상한 변경, §17.32만).
- 운영 확인(Goal 뒤 운영 세션): 다음에 두 Goal을 함께 돌려 `head_sync` note와 충돌 round가 실제로 나오는지, attempt가 늘지 않는지 DB로 본다. 17.32-4의 측정을 시작하고 근거는 `.theora/evidence/`에 남긴다. 설계 PR을 구현 중인 Task와 겹치는 파일에 병합할 때는 그 Task의 merge 뒤로 미루는 운영 규칙을 OPERATOR-BRIEF에 적는다 (충돌 round가 있어도 공짜는 아니다).

### 17.33 Task 로그: 모델은 run 머리에, 토큰은 동작 줄에, 색으로 읽는다

**사용자 요청 (2026-10-09 밤, 콘솔 Task 로그 run 1477 화면).** (1) `모델` 줄이 왜 자꾸 보이나. 모델은 run 머리(틀고정 줄)에 쓰고, 토큰은 각 동작 줄에 박는다. (2) 더 알록달록하게. `edit_file`의 `−a`는 빨강, `+b`는 초록.

**지금 (`7c2ce87b`).** agent loop는 모델 응답 → tool 실행 → 다음 모델 요청을 되풀이한다(§7). 그래서 §17.29-1의 모델 줄(`model_request`·`model_response` 한 쌍)이 tool 줄 사이마다 끼어 (응답 하나가 호출 하나인 흔한 경우 1:1로 번갈아 줄 수가 두 배가 되고. 응답 하나가 여러 호출을 내면 그 호출 줄들 앞에 한 번), 모델 줄마다 같은 `gpt-6.1-sol`이 반복된다. 모델 줄 본문(Model·Effort·CacheKey, `대화 N개`, `[tool_result call_…]` 참조)은 대부분 바로 앞 tool 줄의 되풀이다. tool 칩은 종류와 상관없이 회색 `kind-tool`이고 오류만 빨강이다. edit 요약 `경로 · −a +b줄`은 한 색 문자열이고, 펼친 edit 본문도 `--- old`·`+++ new` 한 색 텍스트다.

#### 17.33-1 run 머리의 모델

- `consoleEvent`는 `model_request`에 `model`(요청의 `Model`)과 `effort`(요청의 `Effort`, 비면 싣지 않는다)를 싣는다. `model_response`의 `model`(provider/model@account)은 지금 그대로다.
- `console.js`는 run 구역마다 마지막 응답의 `model`(첫 응답 전에는 마지막 요청의 `model`)과 마지막 요청의 `effort`를 기억하고, `.run-heading`을 `run.header` 텍스트와 그 뒤 `.run-model` span(` · codex/gpt-6.1-sol@codex · high`, accent 색)으로 그린다. 증분 받기마다 `run.header`를 다시 써도 기억한 모델은 남는다.
- 같은 run에서 응답의 `model`이 앞 응답의 것과 다르면(§17.15 전환) 그 자리에 단독 줄 하나를 둔다: 칩 `모델 전환`(`kind-model`), 내용 `이전 → 새`. 머리는 새 모델로 바뀐다.

#### 17.33-2 토큰은 동작 줄에

- 모델 요청·응답은 더 이상 짝 줄(`응답 대기…`가 달린 `모델` 줄)을 만들지 않는다.
- `consoleEvent`는 `model_response`에 `usage`(`81k (캐시 99%) · 출력 796`. 입력이 10,000 이상이면 천 단위 반올림 정수에 `k`, 아니면 쉼표. 출력은 쉼표. 캐시 비율은 §17.29-1 그대로), `usage_title`(`입력 81,166 · 캐시 80,412 · 출력 796`), `calls`(function_call item 수), `message`(message text 첫 줄, rune 경계 160자, 없으면 빈 값)를 싣고, `text`는 `message`다.
- **화면.** `model_request`는 줄을 만들지 않고 구역에 seq와 `at`을 기억하며, run이 열려 있으면 구역 끝에 `.event-waiting` 한 줄(`모델 응답 대기…`, 펼침 없음)을 둔다. `model_response`가 오면 대기 줄을 지우고 사용량 `usage · N초`(N은 기억한 요청 `at`과의 차)를 만든다. 사용량은 응답 하나에 한 번만 보인다.
  - `message`가 있거나 `calls`가 0이면 모델 줄 하나를 그린다: 칩 `모델`, 내용 `message`(비면 `(빈 응답)`), 끝에 사용량. 이 줄의 seq는 [요청, 응답]이다. message와 호출이 함께 있는 응답은 모델 줄이 사용량을 갖고 뒤따르는 호출 줄에는 사용량이 없다.
  - 아니면 보류 하나를 구역에 둔다: 그 응답의 요청 seq·응답 seq·`at`·`calls`·만든 사용량 문자열의 사본이다 (이후 `model_request`가 기억한 요청을 바꿔도 보류의 요청 seq는 바뀌지 않는다). 보류는 그 뒤 처음 오는 `tool_call` 줄에 사용량을 붙이고 사라진다 (같은 응답의 둘째 이후 호출 줄에는 붙이지 않는다). 그 줄의 seq 목록 끝에 응답 seq를 더한다. 요청 seq는 어느 tool 줄에도 넣지 않는다 (원문 토글로 본다).
  - 보류가 남은 채 다음 `model_response`가 오면 새 응답을 처리하기 전에 보류를 위 모델 줄로 그린다 (내용 `(호출 N개)`, seq는 보류의 [요청, 응답]). 예: `요청 A → 응답 A(호출, 실행 없음) → 요청 B → 응답 B`면 A의 줄은 [요청 A, 응답 A]다.
  - **마무리.** `loadLog`는 받은 run마다 그 run의 event를 모두 처리한 **뒤에** `run.open`이 거짓이면 남은 보류를 같은 모델 줄로 그리고 대기 줄을 지운다 (event가 없는 증분 받기도 같다). 처음 받을 때 이미 닫힌 run도 event 반복 중에는 보류를 그리지 않고 반복 뒤에 마무리하므로 호출 줄 앞에 모델 줄이 생기지 않는다.
  - 증분 받기에서 요청과 응답, 응답과 호출이 다른 받기에 와도 같다 (기억·보류는 구역에 둔다).
- **사용량 칸.** 내용 칸(`.event-content`)을 `display:flex; flex-wrap:wrap; gap`으로 하고 끝에 `.event-usage`(muted, 11px, `white-space:nowrap`, `margin-left:auto`, `title`=`usage_title`)를 둔다. 좁으면 다음 줄 오른쪽으로 내려간다.
- **펼친 본문의 구분 줄**은 붙는 seq의 kind로 정한다: `tool_result` → `── 결과 ──`, `model_response` → `── 모델 응답 ──`.

#### 17.33-3 색

- **칩.** `views.js eventChip`은 tool 종류로 색을 나눈다 (`tone`이 `error`면 지금처럼 빨강이 이긴다): `read_file`·`list_dir`·`search` → `kind-read`(파랑, `--ready`·`--ready-bg`), `edit_file`·`write_file`·`delete_file` → `kind-write`(주황, `--warn`과 새 `--warn-bg`: light `#fef4e2`, dark `rgba(245,165,36,.18)`), `run` → `kind-run`(보라, `--running`·`--running-bg`), `submit`·`ask_user` → `kind-submit`(초록, `--done`·`--done-bg`), 그 밖 tool → 지금 `kind-tool`. 합친 줄에서 결과의 `tone`이 `error`면 `kind-error`로 바뀌는 것(§17.29-1)은 그대로다. 모델·note·start 칩은 지금대로.
- **edit·write 요약.** `consoleEvent`는 `edit_file` 호출에 `path`·`removed`·`added`(old·new 줄 수), `write_file` 호출에 `path`·`added`(content 줄 수)를 싣는다 (`text`는 지금 요약 그대로). 화면은 이 값이 있으면 내용을 `경로 · <span class="diff-del">−a</span> <span class="diff-add">+b</span>줄`(write는 `경로 · <span class="diff-add">+N</span>줄`)로 그린다. `.diff-del`은 `--blocked`, `.diff-add`는 `--done` 글자색에 굵게.
- **결과 칸.** `tone` `ok`는 `--done`, `error`는 `--blocked` 글자색. `실행 중…`·`—`는 지금처럼 muted.
- **펼친 edit 본문.** `?event=`는 `edit_file` 호출에 `diff:{"path","old","new"}`(전문)를 더 싣는다 (`text`는 지금 그대로). 화면은 그 seq 부분을 텍스트 대신 경로 한 줄, old 각 줄을 `- ` 접두의 `.diff-del-line`(`--blocked` 글자, `--blocked-bg` 배경), new 각 줄을 `+ ` 접두의 `.diff-add-line`(`--done` 글자, `--done-bg` 배경)로 그린다. 줄 단위 diff 계산은 하지 않는다 (old 전부 빨강, new 전부 초록). 200,000자 자르기는 `text`와 같은 규칙을 old·new 합에 적용한다.

#### 17.33-4 바뀌는 문장, 예산, Task (Goal `p2-log-model`)

- §17.29-1의 "모델 줄" 항목과 "화면" 항목의 `model_request` 줄 짝짓기 문장, §17.29-2 "화면"의 "모델 줄도 요청·응답 둘을 같은 방식으로 잇는다"는 이 절이 대신한다 (§17.29에 그 표시 한 줄을 둔다). briefer log tool 출력과 `engine.BriefEventSummary`는 바꾸지 않는다.
- 예산: §3.1 상한(`cmd/theora` 생산 줄 수)을 넘으면 쪼개지 않고 같은 PR에서 측정값으로 상한을 올린다.
- Node 기반 브라우저 테스트는 쓰지 않는다 (2026-10-08 사용자 결정). httptest 응답과 제공되는 정적 자원 내용으로 단언한다.

1. **`log-model`** (17.33-1~3). 완료 조건: `TestConsoleLogModelFields`(`consoleEvent`가 `model_request`에 `model`·`effort`, `model_response`에 `usage` `81k (캐시 99%) · 출력 796`(입력 81,166)과 입력 9,876이면 `9,876`, `usage_title`, `calls`, `message` 첫 줄과 message가 없을 때 빈 `text`, `edit_file` 호출에 `path`·`removed`·`added`, `write_file` 호출에 `path`·`added`를 싣는다), `TestConsoleLogEventDetail`(기존 단언에 더해 `edit_file`의 `diff` old·new 전문), `TestConsoleLogRowsJoin`(새 규칙으로 고친다: `console.js`가 `model_request`로 줄을 만들지 않고 `.event-waiting`을 두는 분기, `message`가 없고 `calls`>0인 응답의 사용량·응답 seq를 다음 첫 `tool_call` 줄에만 붙이는 분기, `message`가 있거나 `calls` 0이면 모델 줄(message와 호출이 함께면 모델 줄이 사용량을 갖는 분기), 보류가 요청 seq 사본을 가지며 다음 응답 처리 전에 [보류 요청, 보류 응답] 모델 줄로 그려지는 분기, `loadLog`의 event 반복 **뒤에** 닫힌 run의 보류·대기 줄을 마무리하는 분기, `모델 전환` 줄, `.run-model`이 `run.header` 재작성 뒤에도 남는 분기, `── 모델 응답 ──` 구분, `.diff-del`·`.diff-add` 요약과 `.diff-del-line`·`.diff-add-line` 본문 그리기; `views.js`의 `kind-read`·`kind-write`·`kind-run`·`kind-submit`과 `error` 우선; `console.css`에 그 class들과 `--warn-bg`(light·dark), `.event-usage`, `.event-waiting`, 결과 칸 tone 색). 기존 `TestConsoleLogToolSummaries`의 `model_response` 단언은 새 필드에 맞춰 고친 뒤 통과하고 briefer 테스트는 고치지 않고 통과. 변경 허용 경로: `cmd/theora/console/**`, `cmd/theora/console*.go`, `cmd/theora/console*_test.go`, `core/policy/**`(§3.1 상한만), `docs/core/DESIGN.md`(§17.33, §3.1의 측정한 상한 변경만).
- 운영 확인(Goal 뒤 운영 세션): UI 재시작 뒤 진행 중 Task와 끝난 Task의 로그에서 tool 줄 사이의 `모델` 줄이 17.33-2가 정한 경우(message가 있거나 호출 없는 응답, 실행되지 않은 호출의 보류 `(호출 N개)`)와 `모델 전환` 줄에만 남고, run 머리에 모델·effort가 보이며, 응답마다 토큰·시간이 한 번(그 응답의 모델 줄, 아니면 처음 실행된 동작 줄, 아니면 보류 모델 줄) 붙고, 칩이 종류별 색이며, edit 줄의 `−a`·`+b`가 빨강·초록이고 펼친 edit 본문이 빨강·초록 줄인지 light·dark 둘 다 본다. 근거는 `.theora/evidence/`에 남긴다.

### 17.34 Role 카드: 모델은 눌러서 고르고, fast는 아이콘, 창 크기는 provider 목록에서

**사용자 결정 (2026-10-10 새벽, 콘솔 확인 뒤).** (1) `claude-fable-5-1`을 고르면 컨텍스트 창을 모른다며 `context_tokens` 0(자동)을 쓸 수 없다. 손으로 적은 값은 그 역할 항목의 `context_tokens`에만 저장되고 모델별 매핑이 아니어서 다른 역할에서 같은 모델을 고르면 또 적어야 한다. Claude·xAI 모델 목록이 창 크기를 준다. 읽어서 자동으로 한다. (2) 모델을 고를 때 아래로 편집 영역(`.model-edit`)을 펼치지 않는다. 모델 이름을 누르면 목록이 열리고 거기서 고른다. (3) fast mode는 모델 이름 왼쪽의 아이콘 토글이다. (4) `+ 모델 추가` 위에 구분선을 긋는다. (5) "변경은 다음 theora run 시작부터 적용" 문구는 없앤다 (Role 카드와 설정 머리 모두. §17.31-2의 그 문장을 대체한다). (6) "보일 모델" 카드는 **"사용 모델"** multi-select 드롭다운이 된다.

#### 17.34-1 세 provider의 창 크기 카탈로그

- **관측 (2026-10-10 운영 토큰).** `GET https://api.anthropic.com/v1/models?limit=100`의 `data[]`에 `max_input_tokens`와 `max_tokens`가 있다: `claude-fable-5-1`·`claude-fable-5`·`claude-opus-5-5`·`claude-opus-5`·`claude-sonnet-5-5`·`claude-sonnet-5`·`claude-haiku-5-5`·`claude-opus-4-6`~`4-8`·`claude-sonnet-4-6`은 1,000,000이고 `claude-opus-4-5-20251101`·`claude-sonnet-4-5-20250929`·`claude-haiku-4-5-20251001`은 200,000이다 (그래서 지금 표의 "`claude-opus-*`는 1,000,000"은 `opus-4-5`에 틀린다). `GET https://api.x.ai/v1/models`의 `data[]`에 `context_length`가 있다: `grok-4.7`·`grok-4.6`·`grok-4.5` 500,000, `grok-4.3`·`grok-4.20-*` 1,000,000, `grok-build-0.1` 256,000. 이미지·비디오 모델은 없거나 작다.
- **`codex.Client.ModelIDs`를 `ModelWindows(ctx) (map[string]int, error)`로 바꾼다.** 키는 `data[].id`, 값은 `max_input_tokens`, 없으면 `context_length`, 둘 다 없으면 0이다 (id는 값이 0이어도 키로 남는다. 목록에 있다는 뜻이다). 요청·상한·`NoRefresh`·오류는 지금 `ModelIDs`와 같다. 지금 호출하는 곳(`cmd/theora/console_settings.go`, `core/claude/models_test.go`의 `TestClaudeModelIDs`, `core/codex/quota_test.go`의 `TestXAIModelIDs`와 `NoRefresh` 단언)은 같은 Task가 새 이름과 반환값으로 고친다.
- **`config.ResolveContextTokens`의 카탈로그 단계는 provider를 가리지 않는다**: 설정값 → `catalog[role.Model] > 0` → 표. 세 provider의 모델 id는 겹치지 않으므로(`gpt-`·`claude-`·`grok-`) 카탈로그는 지금처럼 `id → 창` 하나다. 표는 카탈로그를 받지 못했을 때를 위해 그대로 둔다.
- **콘솔.** `consoleModelNames`가 claude·xai도 `Catalog`를 채운다 (`ModelWindows`의 0보다 큰 값만). `settingsModels`와 `queryModels`가 보관하는 카탈로그(§17.31-1)는 세 provider의 합이다 (지금 codex만). 그래서 항목의 `context_tokens`, `POST /settings/roles`의 저장 검사(`roleWindows`), 화면의 "창 미확인" 판정이 모두 이 합을 본다. 보관은 provider마다 받았는지를 따로 적는다 (합친 map 하나의 nil 검사가 아니다). `roleWindows`는 역할에 쓰인 provider 중 이 프로세스에서 아직 카탈로그를 받지 않은 provider만 그 자리에서 한 번씩 받는다 (지금은 codex만이며 `catalog == nil`로 판단한다). 그래서 codex만 쓰는 저장 뒤에 `claude-fable-5-1`을 `context_tokens` 0으로 저장해도 Claude 목록을 받아 200이다.
- **엔진.** `runRoles`의 client 인자를 `func(provider string) (*codex.Client, error)`로 바꾸고 역할(fallback 목록 포함)에 쓰인 provider마다 카탈로그를 받아 합친다: codex는 지금처럼 `Catalog`, claude·xai는 `ModelWindows`. 각 실패는 지금 codex처럼 Info 로그(`<provider> catalog unavailable; falling back to context table`) 뒤 진행한다. `role context window` 로그의 `source`는 그대로 `config|catalog|table`이다.

#### 17.34-2 Role 카드: 눌러서 고르는 모델, fast 아이콘

- **항목 한 줄.** `[⚡] 모델 이름 ▾ / provider` · effort 슬라이더 · 상태 배지. `.model-edit` 영역과 그 안의 `<select name="model">`·fast 체크박스·`고급`(`context_tokens`)·↑↓·삭제 버튼을 없앤다. 드래그(§17.31-2)는 그대로다.
- **모델 목록.** 모델 이름 버튼(`.model-name`)을 누르면 그 바로 아래에 떠 있는 목록(`.model-menu`, `role="listbox"`, `position:absolute`라 카드 높이가 바뀌지 않는다)이 열린다. provider 그룹 머리(Codex·Claude·xAI) 아래 후보는 §17.31-2b와 같다 (사용 모델 ∪ 설정된 역할 모델, 사용 모델이 비면 전부). 지금 값에 ✓, `listed:false`면 `(목록에 없음)`. 후보(`role="option"`)를 누르면 고르고 닫고 §17.31-2의 자동 저장을 부른다 (provider는 지금처럼 value에서). Babysitter는 첫 후보가 `끄기`다. 바깥 클릭·Esc로 닫고, 한 번에 목록 하나만 열린다. 키보드: 버튼에서 Enter·Space로 열고 ↑↓로 옮기고 Enter로 고른다. 목록 맨 아래 구분선 뒤에 `위로`·`아래로`·`삭제`(항목이 둘 이상일 때) 동작을 둔다 (없앤 ↑↓·삭제 버튼의 자리이며 드래그의 키보드 대안이다). 드래그 6px 문턱 전에 뗀 클릭이 목록을 연다 (지금 펼치기와 같은 자리).
- **fast 아이콘.** 모델 이름 왼쪽에 ⚡ 아이콘 버튼(`.fast-toggle`, `aria-pressed`, `aria-label="fast mode"`). 켜짐은 accent 색, 꺼짐은 흐림. codex가 아니면 `disabled`이고 툴팁 "fast는 Codex만"이다. 누르면 `service_tier`를 `priority` ↔ 기본으로 바꾸고 자동 저장한다. 지금의 `.fast-mark` 표시를 대신한다.
- **창을 모르는 모델.** 17.34-1의 합친 카탈로그와 표 모두 0인 모델을 고르면 그 항목 줄 아래에 `컨텍스트 창 (토큰)` 숫자 칸을 `required` 표식으로 보이고, 0인 동안 저장하지 않는다 (§17.31-2 규칙 그대로, 자리만 `고급`에서 줄 아래로). 항목에 `context_tokens`가 이미 0보다 크면 같은 칸이 보여 고치거나 0으로 지울 수 있다. 둘 다 아니면 칸은 없다. 저장을 막는 것은 **모델의 창(카탈로그·표)과 칸의 값이 모두 0일 때뿐**이다: 창을 아는 모델에서 칸을 0으로 지우면 저장한다 (0 = 자동).
- **`+ 모델 추가` 위 구분선.** 항목 사이 구분선과 같은 `1px solid var(--line)`.
- **문구.** Role 카드의 `<small>변경은 다음 theora run 시작부터 적용</small>`과 설정 머리의 같은 문구를 없앤다.

#### 17.34-3 사용 모델 드롭다운

- "보일 모델" 카드(§17.31-2b)를 Role·모델 탭 맨 위의 드롭다운 하나로 바꾼다: 버튼 `사용 모델 · N개 ▾`(`models.shown`이 비면 `사용 모델 · 전부 ▾`). 누르면 떠 있는 패널(`.shown-menu`, 17.34-2 목록과 같은 열고 닫기 규칙)이 열리고 provider 그룹마다 체크박스 후보, 그룹 머리의 세 상태 문구(§17.31-2b), 맨 아래 `새 모델 갱신` 버튼이 있다. 설정된 역할 모델은 체크된 채 `disabled`(툴팁 "역할에 설정됨"), 새 모델 배지·debounce 저장·`POST /settings/models`는 그대로다. 설정 키 `models.shown`과 API는 바뀌지 않는다 (화면 문구만 "사용 모델"). **열린 패널은 다시 그려도 열린 채다**: 체크 변경(`fillModelChoices` → `paintShownModels`)과 `새 모델 갱신`이 카드를 다시 그릴 때, 그리기 전에 패널이 열려 있었는지와 포커스가 있던 요소(체크박스의 `<provider>:<id>` 값 또는 갱신 버튼)를 기억했다가 그린 뒤 패널을 다시 열고 같은 요소에 포커스를 돌린다. 버튼의 `N개`는 그때 새 값으로 바뀐다.

#### 17.34-4 Task (Goal `p2-role-picker`)

Task 둘을 차례로. Node 기반 브라우저 테스트는 쓰지 않는다 (2026-10-08 사용자 결정). JS·CSS는 Go 테스트가 제공 파일의 문자열을 단언한다. 테스트는 실제 provider 네트워크와 운영 `.theora/`를 쓰지 않는다. §3.1 상한을 넘으면 같은 PR에서 측정값으로 올린다 (쪼개지 않는다).

1. **`model-windows`** (17.34-1). 완료 조건: `TestModelWindowsReadsBothFields`(httptest: Claude 형태 `max_input_tokens`, xAI 형태 `context_length`, 둘 다 없는 id는 0으로 키에 남음, 깨진 JSON은 오류), `TestResolveContextTokensAnyProviderCatalog`(claude·xai 역할도 카탈로그 값이 표보다 먼저, 카탈로그에 없으면 표, 설정값이 가장 먼저), `TestSettingsModelsCarryContextTokens`(고침: claude·xai 항목의 `context_tokens`가 fixture 목록의 창), `TestRolesSaveAcceptsListedWindow`(fixture Claude 목록에 창이 있는 `claude-fable-5-1`은 `context_tokens` 0으로 200, 목록에 창이 없는 모델은 지금처럼 400; codex만 쓰는 roles POST로 codex 카탈로그만 보관된 뒤 이어지는 POST의 `claude-fable-5-1` 0도 Claude 목록을 한 번 받아 200), `TestRunRolesMergesProviderCatalogs`(codex·claude·xai 역할에서 provider마다 client를 한 번 묻고 세 카탈로그를 합치며, 한 provider가 실패해도 나머지 카탈로그와 표로 진행). 변경 허용 경로: `core/codex/**`, `core/config/**`, `core/claude/models_test.go`, `cmd/theora/*.go`, `core/policy/**`(상한만), `docs/core/DESIGN.md`(§3.1의 측정한 상한, §17.31-1의 카탈로그 문장, §17.34).
2. **`role-picker`** (17.34-2·17.34-3). 완료 조건: `TestConsoleRoleModelMenu`(제공되는 `views.js`: `roleEntry`에 `.model-edit`·`<select name="model">`·`role-up`·`role-down` 버튼이 없고 `.model-name`과 `.model-menu`(`role="listbox"`, 후보 `role="option"`, provider 그룹 머리, `(목록에 없음)` 분기, babysitter `끄기`, `위로`·`아래로`·`삭제` 동작)가 있음; `console.js`: 이름 클릭으로 목록 열기, 바깥 클릭·Esc 닫기, 한 번에 하나, ↑↓·Enter 키 처리, 고르면 자동 저장 함수 호출), `TestConsoleFastToggle`(`views.js`가 모델 이름 앞에 `.fast-toggle`을 `aria-pressed`로 그리고 codex가 아니면 `disabled`; `console.js`가 누르면 `service_tier`를 바꾸고 자동 저장; `fast-mark`·`name="fast"`가 없음), `TestConsoleWindowFieldInline`(창 0인 모델이나 `context_tokens`>0인 항목에서만 줄 아래 숫자 칸; 저장을 막는 분기는 모델 창과 칸 값이 모두 0일 때만이고, 창을 아는 모델의 칸을 0으로 지우는 경로는 저장 함수를 부름), `TestConsoleRoleCardText`(`views.js`·`console.js` 어디에도 `변경은 다음 theora run 시작부터 적용`과 `보일 모델`이 없고 `사용 모델`이 있음; `console.css`에서 `role-add` 버튼 위 `border-top`), `TestConsoleShownModelsMenu`(`사용 모델 · N개`·`전부` 버튼, `.shown-menu` 안의 체크박스·세 상태 문구·`새 모델 갱신`, 설정된 모델 `disabled`; `paintShownModels`가 다시 그리기 전 열림 상태와 포커스 요소를 기억하고 그린 뒤 패널을 다시 열어 같은 요소에 포커스를 돌리는 분기). 기존 `TestConsoleRoleSelectOnly`·`TestConsoleShownModelsCard`·`TestConsoleRoleDragReorder`·`TestConsoleRolesAutosave`·`TestConsoleUnknownWindowMarksRequired`는 새 화면에 맞게 고친 뒤 통과한다 (드래그·자동 저장 단언은 유지). 변경 허용 경로: `cmd/theora/console/**`, `cmd/theora/*_test.go`, `core/policy/**`(상한만), `docs/core/DESIGN.md`(§17.31-2·§17.31-2b의 대체된 문장, §17.34).
- 운영 확인(Goal 뒤 운영 세션): UI 재시작 뒤 Role·모델 탭에서 `claude-fable-5-1`을 고르면 창 칸 없이 바로 `저장됨`이 뜨고, 모델 이름을 누르면 카드가 늘지 않고 목록이 뜨며, ⚡가 codex 항목에서만 눌리고, `사용 모델` 드롭다운에서 체크가 저장되는지 1440×900 light·dark에서 본다. 근거는 `.theora/evidence/`에 남긴다.

### 17.35 교훈과 관련 파일을 implement 컨텍스트에 넣는다 (판정 모델 Jev, curator 역할)

**사용자 요청 (2026-10-10).** (1) 판정 모델(TypeSafe Jev)을 쓸 자리를 찾는다. (2) 코드만이 아니라 실행 기록(log)에서 과거 실패로부터 "하면 안 되는 것"과 해결 방법을 배워 가게 한다. (3) 교훈 파일을 만드는 모델은 설정할 수 있어야 한다. (4) graphify처럼 관계를 더하면 더 정확한가.

**Jev.** TypeSafe AI의 판정 모델(2026-09-15 공개, 측정 시 `jev-1.13.0`)이다. 문장을 만들지 않고, 하나의 `state`(텍스트) 위에서 선언한 질문들에 병렬로 답한다: `noul`(예일 확률 0~1), `choice`(보기 ≤255개 중 하나와 보기별 확률), `score`(2~10단계). `POST https://api.typesafe.ai/v1/systemone`, `Authorization: Bearer <key>`. 입력 100만 토큰당 $0.042이고 출력은 무료이며, 측정한 응답 시간 중앙값은 0.2초다. state와 가장 긴 질문의 합은 32k 토큰까지다. TypeSafe가 밝힌 약점은 글자 그대로 읽기, 셈·날짜 비교, 여러 단계 추론, 크고 지저분한 state다.

**측정 (2026-10-10, `core.sqlite3` 읽기 전용. 스크립트와 결과는 `.theora/evidence/jev-20261010/`).**
- **토큰이 어디에 쓰이나.** 과금 토큰(`Input − CachedInput + Output`)의 84.7%가 implement, 13.3%가 review이고 판정 단계(maestro·watch·release)는 합쳐 2%다. 병합된 round 1 implement run 155개는 첫 쓰기 전에 과금의 **46.2%**를 쓰고, 첫 쓰기 전 tool 호출은 중앙값 20·p90 52다. 판정 단계를 다른 모델로 바꿔 아낄 몫은 작고, 탐색이 크다.
- **넓은 판정은 안 된다.** babysitter의 네 질문을 그대로 noul로 묻고 attempt 결과(병합·실패)로 채점하면 AUROC 0.50~0.75였고, 후보 diff의 바뀐 파일 수(0.734)보다 낫지 않았다. 같은 기준(`criteria`)을 6.1-sol에게도 주고 일치도를 재면 "범위 확장"이 AUROC 0.81(kappa 0.29)이었다.
- **좁은 판정은 된다.** 엔진이 기계적으로 뽑은 짧은 state(목표·근거·변경·다음 행동 중 둘)에 관계 하나만 물으면(529 항목, 정답은 6.1-sol): "실패 직후 호출이 실패에 나온 것을 다루는가" AUROC 0.936(kappa 0.74), "이 문장이 코드에 대한 사실을 단정하는가" 0.913, "지운 assert를 Task가 바꾸라고 하는가" 0.836.
- **관련 파일 고르기.** attempt 84개, 테스트가 아닌 Go 파일 평균 104개, 정답은 round 1 후보가 고친 파일(평균 3.9개)이다. recall@5/@10/@20은 spec 경로 언급 0.606/0.723/0.833, 단어 겹침 0.599/0.782/0.881, nomic 임베딩 0.560/0.707/0.815, EmbeddingGemma 2 0.565/0.723/0.845, **Jev(파일마다 noul) 0.831/0.918/0.971, 경로 언급 + Jev 0.812/0.928/0.980**(상위 20에 정답 전부 0.90)이다. 임베딩 상위 30 → Jev는 0.788/0.858/0.887로, 임베딩 단계가 recall을 깎는다. 같은 패키지(+0.3)·패키지 import 관계(+0.15)를 더해도 0.926@10으로 달라지지 않았다 (Jev가 이미 경로·package·시그니처를 본다).
- **반복되는 실수.** reviewer finding 116개(39 Task) 중, 이전 다른 Task의 finding이 있는 round 1 finding 70개 가운데 33개(47%)가 같은 종류의 실수였다 (6.1-sol 확인. Jev가 고른 가장 가까운 하나만 확인했으므로 하한이다). 같은 파일이 아니라 실패 방식이 반복된다 (늦은 결과가 상태를 덮어씀, 설계가 요구한 WARN 누락 등). Task spec으로 finding 카드를 직접 고르면 recall@5가 0.34(EmbeddingGemma 2)에 그쳤다.
- **유형으로 좁히면.** 6.1-sol이 finding 116개를 실패 방식 12유형으로 묶었고(기타 3개), 유형마다 Don't·Fix를 쓰면 전부 6.5K자다. Jev `choice`의 finding 분류는 sol과 85% 일치했다(확신 0.7 이상인 94개는 95%). Task spec에 유형별 조건 noul을 물으면(지적받은 Task 26개 + 깨끗한 Task 71개) 합친 AUROC가 0.82이고, 0.7 기준으로 실제 finding 유형의 85%를 짚으며 Task당 4.3유형을 고른다. 12유형 전부는 1~2K 토큰이고 Task와 무관해 캐시된다. 유형 정의가 미래 finding까지 보고 만든 것이라 이 수치는 표본 안 평가다.
- **기존 저장소.** memory-manager는 nomic 임베딩 cosine 상위 5개와 점수 간격 자르기, auto-relay는 단어 겹침 점수를 쓰고, igor-sir는 모델이 MCP로 직접 조회한다. 셋 다 재정렬 단계가 없고, memory-manager의 측정은 hit 36 대 순위 실패 51이었다. auto-relay는 "Task마다 바뀌는 메뉴는 캐시 접두를 깬다"를 교훈으로 남겼다.

**사용자 결정 (2026-10-10).**
1. 교훈은 고르지 않고 전부 넣는다: 저장소의 `theora.lessons.md`를 implementer instructions 끝에 붙인다 (17.35-1). 유형이 늘어 전부 넣기 무거워지면 그때 유형별 조건 noul로 고른다 (이 절에서는 만들지 않는다).
2. 관련 파일은 Jev가 고른다: round 1 packet에 `# Relevant files`(경로와 시그니처, 본문 없음)를 넣는다 (17.35-2). 임베딩·관계 그래프는 쓰지 않는다.
3. 판정 모델은 설정 `judge`로 정한다 (17.35-3. §17.44부터 기본으로 켜져 있고 설정 화면 토글로 끈다). 키는 자격 파일이며, 꺼져 있거나 키가 없거나 실행 중 판정 호출이 실패하면 그 섹션 없이 진행한다 (fail-open).
4. 교훈 파일은 새 역할 `curator`가 갱신한다. 모델은 `roles.curator`로 정한다 (opt-in, 17.35-4). 갱신은 일반 Goal처럼 gate·review·merge를 거친다.
5. 하지 않는 것: gate 판정, reviewer 대체, attempt 실패 예측에는 Jev를 쓰지 않는다. babysitter 앞단 거름망(좁은 판정으로 점검 run을 열지 정함)은 §17.28-4 운영 측정 뒤 따로 설계한다. EmbeddingGemma 2(llama.cpp)는 후보가 수천 개가 될 때 1차 거르기로 다시 본다. 관계 그래프는 고르기가 아니라 영향 범위 확인(바뀐 함수를 실제로 부르는 테스트가 있는가)과, 교훈의 Fix에 실제 수정 diff를 붙이는 쪽에서 나중에 본다.
6. finding은 **하나라도** 교훈에 남긴다: 갱신 문턱이 없고 "기타"로 버리지 않는다. 모든 finding은 정확히 한 유형의 count를 올린다 (17.35-4).
7. 비슷한 상황에서 비슷한 교훈이 따로 생기는 것을 막는다: Jev가 finding마다 가장 가까운 기존 유형을 미리 붙이고, 새 유형은 가장 가까운 기존 유형과의 차이를 적어야 하며, 기존 유형과 같은 실패 방식인 새 유형은 reviewer가 blocking으로 막는다 (17.35-4).
8. 주입한 정보가 쓸모 있었는지는 implementer의 자기 보고(auto-relay·memory-manager의 사용 echo는 실측이 거의 쌓이지 않았고 hit만 세는 편향이 있었다)가 아니라 기록으로 판별한다: 관련 파일은 실제로 읽거나 고쳤는지, 교훈은 받은 Task에서 같은 실패 방식의 finding이 다시 나왔는지(재발)를 본다. 재발은 curator가 그 유형의 Don't·Fix를 고치는 입력이 된다 (17.35-4·17.35-5).

#### 17.35-1 교훈 파일 `theora.lessons.md`

p2-goal-branch 7절로 대체됨.

- **위치.** 대상 프로젝트 루트에 커밋된 `theora.lessons.md` (`theora.gate.json`과 같은 자리). 교훈은 그 저장소의 리뷰에서 나오므로 프로젝트에 속한다. 이 저장소의 첫 판은 이 절의 PR이 넣는다 (12유형, finding `1534.1`까지 116개 전부. 6.1-sol이 유형을 정하지 못한 3개는 Jev `choice`가 고른 `representation_misinterpretation`에 셌다).
- **형식.** 첫 줄은 정확히 `<!-- theora-lessons through=<run>.<index> -->`다 (반영한 마지막 finding의 위치: review·release run id와 그 run의 `findings` 안 0부터의 순번. 17.35-4). 그 뒤에 `# Lessons`, 안내 문단 하나, 그리고 유형마다 `## <id> (<count>)` 제목과 그 아래 정확히 세 줄 `- When: `·`- Don't: `·`- Fix: `, 그리고 선택 넷째 줄 `- Merged: <id>, <id>`가 온다. `<id>`는 snake_case, `<count>`는 그 유형으로 분류된 finding 수다. `Merged`는 이 유형에 합쳐지거나 이름이 바뀐 옛 유형 id의 누적 목록이다 (한 번 쓴 id는 지우지 않고, 합쳐진 유형의 `Merged`도 넘겨받는다. 파일 전체에서 한 id는 제목이나 `Merged` 중 한 곳에만 나온다). 재발 판정(17.35-4 (e))이 옛 id로 받은 교훈을 찾는 데 쓴다. 전체 12,000자(rune) 이하, 유형 16개 이하.
- **읽기.** engine은 implement Spec을 만들 때 `git show <그 attempt의 prepare run base_commit>:theora.lessons.md`로 읽는다 (worktree의 파일이 아니라 base의 것이다. 같은 base의 Task들은 같은 instructions를 받는다). 병합 tree gate·충돌 round(§17.22-2·§17.32)가 attempt의 base를 바꿔도 교훈은 prepare의 base에서 읽은 것을 쓴다 (한 attempt 안에서 instructions가 바뀌지 않는다). 파일이 없으면 교훈 없이 진행한다. 첫 줄 형식이 틀렸거나 12,000자를 넘으면 WARN(`task`·사유) 한 줄을 남기고 교훈 없이 진행한다 (run을 실패시키지 않는다).
- **붙이기.** `agent.Spec.Lessons`(첫 줄을 뺀 본문)가 비어 있지 않고 역할이 `implementer`이면, `prepareSpec`이 instructions 맨 끝(tool 안내 뒤)에 빈 줄과 본문을 붙인다. 계약과 tool 안내로 된 접두는 교훈이 바뀌어도 그대로라 캐시된다. reviewer·maestro·briefer·babysitter·curator에는 붙이지 않는다. 이어 가는 run(§17.2·§17.16)과 fix round도 같은 prepare base에서 읽으므로 같은 본문이다. instructions는 `model_request` 기록에 이미 남으므로 note를 따로 쓰지 않는다.
- **안내 문단.** 교훈은 "과거 리뷰에서 반복된 실패 방식이며 계획·테스트의 점검표다. 지금 코드에 대한 사실이 아니며 저장소가 정답이다"라고 적는다. implementer 계약은 바꾸지 않는다.

#### 17.35-2 관련 파일 `# Relevant files`

- **언제.** Jev가 활성(17.35-3, §17.44)이고 implement가 새 대화로 시작할 때다 (attempt의 round 1, §17.22-5의 "새 대화" 포함). 이어 가는 대화(§17.2·§17.16·§17.22-5 "이어 감")와 fix round에는 넣지 않는다. prepare run이 base에서 고르고 implement packet에 넣는다.
- **후보.** `git ls-tree -r --name-only <base_commit>`의 파일 중 확장자가 `.go .ts .tsx .js .mjs .py .rs .java .kt .cs .rb .php .swift .c .h .cpp`인 것. 경로에 `_test.`·`.test.`·`.spec.`이 있거나, 경로 조각이 `test`·`tests`·`__tests__`·`testdata`·`vendor`·`node_modules`·`.theora`인 것은 뺀다. 후보가 0개이거나 **600개를 넘으면** 고르지 않는다 (note `{"relevant_files":{"skipped":"none"|"too_many","candidates":<n>}}`. 수천 개 규모의 1차 거르기는 나중 일이다).
- **요약.** 파일마다 경로 한 줄과, blob에서 `^\s*(package|func|type|class|def|fn|pub fn|struct|interface|export|enum|trait|impl)\b`에 맞는 줄을 앞에서부터 최대 12줄이다. 각 줄은 선언 머리만 남긴다. **Go 파일**은 `package`·`func`·`type` 줄에서 처음 나오는 `{`·`=`·`"`·`` ` ``·`//` 중 가장 앞의 것부터 끝까지 지우고 앞뒤 공백을 지운 뒤 120 rune에서 자른다 (이름·receiver·매개변수·결과 타입이 남는다. Go의 이 세 선언은 그 앞에 실행식을 둘 수 없다). **그 밖의 언어**는 키워드(위 목록, `export` 뒤에 `default`·`async`가 오면 그것까지)와 바로 뒤의 식별자 하나(`[A-Za-z_$][A-Za-z0-9_$]*`)만 남기고, 그 자리에 식별자가 없으면 줄을 버린다. 그래서 본문·초기값·인자·문자열 literal은 남지 않는다 (예: `func value() string { return "x" }` → `func value() string`, `export const key = "x";` → `export const key`, `export default createClient(process.env.T);` → 버림, `def token; Secret.value; end` → `def token`, `export function f(a: T): R {` → `export function f`). 측정은 Go 파일로만 했다. 다른 언어는 이름만 보내므로 정확도가 낮을 수 있고 17.35-5에서 본다.
- **판정.** state는 `# Task\n` + Task spec 앞 6,000 rune이다. 질문은 파일마다 noul 하나다: instructions `Doing the work in this Task requires reading or changing the file below.\n<요약>`, criteria true `The Task names this file, its package, or a function/type in it, or describes behavior this file implements`, false `The Task concerns other packages or behavior; this file is unrelated`. 40문항씩 나눠 보내고 동시 요청은 4개까지다.
- **점수와 고르기.** 점수 = noul + 경로 언급 가산이다 (Goal·Task spec에 전체 경로가 있으면 2, 파일 이름이 있으면 1, `<디렉터리>/`가 있으면 0.5). 점수 내림차순(같으면 경로 오름차순)으로 **상위 10개**를 고른다.
- **packet.** `# Repository` 다음, `# Previous attempt` 앞에 `# Relevant files`를 둔다. 머리줄 "Candidates ranked by a classifier from the Task text. Read before relying on them; other files may matter. The repository is the source of truth." 뒤에 파일마다 `- <경로>`와 두 칸 들여쓴 요약 줄을 둔다. 본문은 넣지 않는다 (읽을지는 모델이 정한다).
- **기록.** prepare run에 note `{"relevant_files":{"paths":[...],"scores":[...],"candidates":<n>,"requests":<n>,"input_tokens":<n>,"ms":<n>}}`를 남긴다.
- **사용 판별.** 넣은 attempt의 round 1 capture run에 note `{"relevant_files_used":{"read":[...],"edited":[...],"unused":[...],"missed":[...]}}`를 남긴다: `read`·`edited`는 넣은 10개 중 그 attempt의 round 1 implement run들이 `read_file`·`edit_file`·`write_file`(성공한 호출)로 다룬 경로, `unused`는 둘 다 아닌 것, `missed`는 고쳤지만 넣지 않은 후보 경로다. implementer에게 묻지 않고 tool 기록만 쓴다. 기록 실패는 WARN만 남긴다.
- **실패는 run을 실패시키지 않는다 (fail-open).** HTTP 오류·응답 형식 오류·전체 60초 초과면 WARN(`task`·사유. 키 값은 쓰지 않는다)과 note `{"relevant_files":{"error":"<사유>"}}`를 남기고 섹션 없이 진행한다. ctx 취소는 prepare의 기존 판정 그대로다. Jev가 꺼져 있거나 키가 없으면 판정 자체를 하지 않으며 WARN·note·`judge_usage` 행도 없다 (§17.44. 시작 검사는 없다).

#### 17.35-3 판정 모델 설정 `judge`와 클라이언트

- **설정.** 최상위 선택 키 `judge`: `{"provider": "typesafe", "model": "jev-latest"}`. 키가 없으면 이 기본값으로 켜져 있다 (§17.44. `Default()`·`init`은 이 키를 쓰지 않는다). 켜기·끄기는 설정 화면 토글(`judge.json`)이다. provider는 `typesafe`(System One 프로토콜)만 허용하고 model은 비어 있지 않은 문자열이다. 선택 `url`(절대 http·https URL)은 같은 프로토콜을 받는 다른 서버를 가리킨다: 예를 들어 같은 API 경로를 여는 오픈 가중치 판정 모델 Laya의 로컬 서버 `http://127.0.0.1:<port>/v1/systemone`. 그 밖은 설정 오류(exit 2)다. Laya는 입력이 512(typed-decisions 판 1,024) 토큰이라 17.35-2의 state(Task spec 6,000 rune)를 다 담지 못하므로, 다른 서버로 바꾸기 전에 17.35-5와 같은 방식으로 정확도를 재고 상수(state 길이)를 고치는 설계 PR을 먼저 한다. OpenRouter는 Jev를 chat 형식으로 중계하며 System One 질문 형식을 받는지 확인하지 않았으므로 쓰지 않는다.
- **키.** §3.2대로 비밀은 환경 변수가 아니라 자격 파일이다: `.theora/config/typesafe-auth.json` `{"api_key": "<key>"}` (사람이 쓰거나 §17.42의 설정 화면에서 넣는다. login 명령은 만들지 않는다). 이 파일이 없거나 읽을 수 없거나 `api_key`가 비면 `url`이 없는 한 판정을 하지 않고 fail-open으로 진행한다 (§17.44. 시작 검사·exit 2는 없다). `url`이 있으면 파일은 선택이며 있으면 Bearer로 보낸다 (로컬 서버는 키가 없을 수 있다). 엔진은 판정 호출마다 다시 읽는다 (§17.44). 키는 설정 파일·DB·log·오류 문자열에 쓰지 않는다.
- **클라이언트 (`core/codex`).** HTTP provider 클라이언트를 모은 패키지라 여기에 둔다 (§2.1의 패키지 수 10개를 늘리지 않는다). `codex.Judge{Model, Key, URL, HTTP}`의 `Nouls(ctx, state string, qs []JudgeQuestion) (map[string]float64, JudgeUsage, error)`는 40문항씩 `POST <URL>`(기본 `https://api.typesafe.ai/v1/systemone`)을 보낸다. 본문은 `{"state","model","questions":{"<id>":{"type":"noul","instructions","criteria":{"true","false"}}}}`이고, 응답의 `answers.<id>.noul`과 `usage.input_tokens`를 읽는다. 17.35-4는 같은 클라이언트의 `Choice(ctx, state string, q JudgeChoice) (choice string, p float64, JudgeUsage, error)`(질문 하나, `type: choice`, criteria = 보기 id → 설명, 응답 `answers.<id>.choice`와 `probabilities.<choice>`)를 쓴다. 요청마다 30초 제한이다. HTTP 2xx가 아니거나 답이 빠지면 오류다 (오류에는 응답 본문 앞 200바이트만 넣고 키는 넣지 않는다).
- **§13.** `judge`를 켜면 다음을 외부(`api.typesafe.ai`)로 보낸다: 관련 파일 고르기(17.35-2)에는 Task spec과 파일 경로·선언 머리 줄(17.35-2의 요약 규칙으로 본문·초기값·literal을 지운 것), curator Goal의 후보 유형(17.35-4)에는 review finding의 `file`·`summary`·reason 첫 1,200 rune과 통합 브랜치 head `theora.lessons.md`의 유형별 When·Don't. finding의 reason에는 reviewer가 인용한 코드·출력 발췌가 들어 있을 수 있다. 그 밖의 파일 내용·diff·log·worktree는 보내지 않는다. `judge`를 켜는 것이 이 전송의 동의다.
- **사용량과 비용 (`judge_usage`).** Jev는 provider 구독과 따로 과금된다 (입력 100만 토큰당 $0.042, 출력 무료. 2026-10 공시가). 판정 요청마다 store 표 `judge_usage`(`id INTEGER PRIMARY KEY AUTOINCREMENT, at TEXT NOT NULL, purpose TEXT NOT NULL CHECK (purpose IN ('relevant_files','curator')), goal_id TEXT NOT NULL, task_id TEXT NOT NULL, run_id INTEGER, model TEXT NOT NULL, requests INTEGER NOT NULL, input_tokens INTEGER NOT NULL, output_tokens INTEGER NOT NULL, error TEXT NOT NULL DEFAULT ''`)에 한 행을 쓴다 (관련 파일 고르기는 prepare run 하나에 한 행, curator 후보 유형은 등록하는 Goal 하나에 한 행. 실패한 요청도 `error`와 함께 쓴다). 추정 비용 = 입력 토큰 × `judge.usd_per_million_input`(선택 숫자, 기본 0.042) ÷ 1,000,000이며 출력은 더하지 않는다.
- **보이는 곳.** `theora usage`와 콘솔 사용량 탭에 provider 행과 따로 `Jev (TypeSafe)` 행: 오늘·이번 달(UTC)·전체의 요청 수, 입력·출력 토큰, 추정 비용(`$0.0123`처럼 소수 4자리, "추정" 표시). Goal별 표에도 Jev 열(그 Goal의 `judge_usage` 합). 사이드바 한도 목록(§17.25-6)에 `Jev` 한 줄: 이번 달 추정 비용, 한도가 있으면 `/ $<cap>`과 비율, 상태(정상·한도 도달·인증 오류).
- **잔액은 API로 알 수 없다.** 2026-10-10 실측: `api.typesafe.ai`의 응답 헤더에는 `x-typesafe-request-id`만 있고 한도·잔액 헤더가 없으며, API 키로 `/v1/usage`·`/v1/balance`·`/v1/billing`·`/v1/credits`·`/v1/account`·`/v1/me`는 404, `/v1/models`만 200이다. 공식 오류 표도 401·422·429·529뿐이다. 잔액과 일별 사용량은 웹 콘솔(`https://console.typesafe.ai/usage`, 로그인 세션)에만 있다: 화면은 `GET /api/usage?granularity=day`와 페이지 서버 액션으로 받아 오는데, 콘솔 도메인은 브라우저가 아닌 클라이언트를 Cloudflare 확인 페이지(HTTP 403)로 막고 API 키를 받지 않는다. 엔진은 로그인 세션을 쓰지 않고 봇 확인을 우회하지 않으므로 잔액을 읽지 않고 표시하지 않는다 (2026-10-10 사용자 결정: 잔액은 지금 다루지 않는다). 사이드바 `Jev` 줄과 사용량 탭에는 콘솔 링크만 둔다.
- **비용 상한 (선택).** `judge.monthly_usd_cap`(선택 숫자, 없거나 0이면 상한 없음). 이번 달(UTC) 추정 비용이 상한 이상이면 판정 요청을 보내지 않고 17.35-2·17.35-4의 fail-open 경로로 간다 (note·WARN 사유 `judge_cap`). WARN은 달마다 한 번이다. 달이 바뀌면 다시 보낸다.
- **인증 오류.** 판정 요청이 401이면 키가 바뀌거나(§17.44) 그 엔진 자식이 끝날 때까지 판정을 멈추고(키가 틀렸거나 결제 문제일 수 있다) 사이드바 `Jev` 줄에 `인증 오류 (HTTP 401)`을 띄운다. 멈춘 동안의 판정은 요청 없이 사유 `judge_unauthorized`로 fail-open 경로를 간다 (행은 쓰지 않는다. 상한으로 보내지 않은 판정도 같다). 429·529는 그 요청만 실패로 둔다 (fail-open, 다음 요청은 보낸다).

#### 17.35-4 교훈 갱신: 역할 `curator`

p2-goal-branch 7절로 대체됨.

여섯 번째 역할이며, §1.3·§17 머리의 "역할 추가" 금지는 이 역할에 한해 푼다 (`maestro`·`briefer`·`babysitter`와 같은 예외).

- **설정 `roles.curator`** (§11 형식, 선택). **키가 없으면 교훈 갱신은 꺼진다** (opt-in. 자동으로 Goal을 만들고 비용이 든다). 키가 있으면 object는 `roles.maestro`(그것도 없으면 implementer) 첫 항목의 키별 상속 후 길이 1, 배열은 상속 없이 필수 값을 직접 적는다. `config.SaveRoles`는 `babysitter`와 같은 규칙으로 다룬다 (비어 있지 않으면 항상 쓰고, 빈 값이면 키를 지운다). 설정 화면 Role·모델에 카드 "Curator — 교훈 갱신"을 더한다 (§17.31의 자동 저장과 §17.34-2의 눌러서 고르는 모델 목록·fast 아이콘. 다른 Role 카드와 같은 모양).
- **언제 Goal을 만드나.** tick의 완료 수거 직후, 이 tick에서 `done`·`closed` Goal 집합이 직전 tick보다 늘었고(§17.9 (a)와 같은 메모리 비교), `roles.curator`가 있으며, id가 `theora-lessons-`로 시작하는 Goal이 하나도 열려 있지 않을 때 판정한다:
  위치는 finding 하나를 가리키는 `<run id>.<index>`다 (index는 그 run의 result `findings` 배열 안의 0부터 순번). 위치는 (run id, index) 순으로 비교한다.
  1. **시작 위치** = 다음 둘 중 큰 것: 통합 브랜치 head의 `theora.lessons.md` 첫 줄의 `through`(파일이 없거나 형식이 틀리면 `0.-1`), 그리고 `done`·`closed`인 `theora-lessons-<run>-<index>` Goal들의 id가 가리키는 끝 위치 중 가장 큰 것. 사람이 닫은 배치(`closed`)의 finding은 사람의 결정으로 버린다. curator가 병합했지만 `through`를 올리지 않은 배치(`done`)도 다시 제안하지 않는다. 그래서 같은 배치가 반복되거나 뒤 배치가 막히지 않는다.
  2. **모으기.** 시작 위치보다 뒤의 finding을 위치 순으로 모은다. 대상 run은 `status`가 `running`이 아니고 result의 `findings`가 비지 않은 run으로, `stage='review'`이면서 Goal id가 `theora-`로 시작하지 않는 run(curator Task 자신의 리뷰는 교훈 파일에 대한 것이므로 뺀다)과 **모든** `stage='release'` run(§17.9의 release 리뷰는 통합 브랜치 전체를 보며, 어느 Task에 매달렸는지와 무관하다. curator Task가 마지막 병합이어도 그 release run의 finding은 모은다)이다. **상한:** `running`인 review·release run이 있으면 그중 가장 작은 id보다 작은 run만 모은다 (run id는 시작 순서라 병렬 리뷰가 역순으로 끝날 수 있다. 끝나지 않은 run보다 뒤를 처리 범위에 넣으면 그 run의 finding을 영구히 건너뛴다).
  3. 모은 finding이 없으면 하지 않는다. **하나라도 있으면** Task spec을 만든다: 머리글("새 through는 `<run>.<index>`다"와 아래 수용 기준) 뒤에 finding마다 항목 하나 — `n. [<goal>/<task> run <run> #<index>] <file 200 rune>: <summary 300 rune>` 줄, Jev가 활성이면(§17.44) 그 아래 `   후보 유형: <id> (p=<0.00>)` 또는 `   후보 유형: 없음 (p=<0.00>)` 한 줄, 그 아래 `   받은 교훈: <유형 id, 쉼표로>` 한 줄(그 finding이 나온 Task의 attempt가 17.35-1로 받은 교훈 파일, 즉 그 attempt의 prepare base의 `theora.lessons.md`의 유형 id들. 받지 않았으면 `없음`. release finding은 `없음`), 그리고 reason 첫 1,200 rune. 각 필드를 rune 상한에서 자르므로 항목 하나는 6 KiB를 넘지 않는다. 항목을 위치 순으로 더하다가 다음 항목을 더하면 spec이 60 KiB를 넘으면 거기서 멈춘다 (한 run의 중간에서 멈출 수 있다). 끝 위치 `<run>.<index>`는 넣은 마지막 finding이며, 그 뒤는 다음 Goal이 모은다.
     - **후보 유형 (Jev `choice`).** Jev가 활성이면(§17.44) engine이 finding마다 state `# Review finding\n<file>\n<summary>\n<reason 첫 1,200 rune>`, 질문 하나(`type: choice`, instructions `Which failure mode does this review finding show?`, criteria = 통합 브랜치 head의 `theora.lessons.md`의 유형마다 `<id>` → `<When> <Don't>`, 그리고 `none` → `None of the listed failure modes fits this finding`)를 보내고 고른 보기와 그 확률을 적는다. 측정에서 sol과 85%(확률 0.7 이상이면 95%) 일치했다. 판정 오류면 WARN 한 줄 뒤 후보 줄 없이 만든다 (fail-open).
     - **수용 기준 (spec 머리글에 적어 reviewer가 본다).** (a) spec의 모든 finding 번호가 submit summary의 대응표 `n → <유형 id>`에 정확히 한 번 있고, 각 유형의 count가 그 유형에 대응된 finding 수만큼 늘었다. (b) 새 유형마다 submit summary에 가장 가까운 기존 유형 id와 다른 점 한 문장이 있고, 그 차이가 실패 방식의 차이다 (기능·파일·표현만 다르면 같은 유형이므로 blocking). (c) 후보 유형의 확률이 0.7 이상인데 다른 유형이나 새 유형으로 보냈으면 그 이유가 summary에 있다. (d) 첫 줄 `through`가 spec의 값이고, `theora.lessons.md` 밖은 바뀌지 않았다. (e) finding을 대응시킨 유형의 id 또는 그 유형의 `Merged` 목록의 id가 그 finding의 `받은 교훈`에 하나라도 있으면 **재발**이다 (유형이 합쳐지거나 이름이 바뀐 뒤에도 같은 실패 방식의 교훈을 이미 받았다는 사실이 남는다): 그 유형의 Don't·Fix가 이 경우를 막도록 고쳐졌고, summary의 재발 목록 `n → <유형 id>: <무엇을 고쳤나>`에 있다.
  4. Goal 하나를 `goal add`와 같은 검증(§10)으로 등록한다: id `theora-lessons-<run>-<index>`(끝 위치), title `교훈 갱신 (finding ≤ <run>.<index>)`, spec은 아래 갱신 규칙 요약과 "설계는 DESIGN §17.35-4"다. Task는 하나다: id `lessons`, title `theora.lessons.md를 갱신한다`, `touches` `["theora.lessons.md"]`, spec은 3의 spec이다. 1이 끝 위치를 시작 위치로 올리므로 같은 id가 다시 나오지 않는다. 그래도 같은 id의 Goal이 있으면(다른 경로로 등록된 경우) 등록하지 않고 WARN 한 줄(`goal`·상태)을 남긴다.
  5. 등록은 run 없이 하며 INFO 한 줄(`goal`·finding 수)을 남긴다. 등록의 기록은 Goal 자체다.
  6. **tick 밖에서 한다.** tick은 1·2(store 읽기와 통합 브랜치 head의 파일 읽기)까지만 하고, 모은 finding과 시작 위치의 사본을 넘겨 3~5를 엔진이 추적하는 별도 goroutine 하나로 시작한다 (§17.9 release와 같은 방식: tick mutex 밖, 한 번에 하나, 엔진 종료 시 취소하고 30초 안에 기다린다). 후보 유형 요청(Jev `choice`)은 그 goroutine 안에서만 보내며 tick은 응답을 기다리지 않는다. 후보 유형 요청 전체에 120초 제한을 두고, 넘으면 남은 finding은 후보 줄 없이 만든다 (WARN, fail-open). goroutine이 도는 동안 다음 tick은 curator 판정을 하지 않는다. 4의 등록 직전에 열린 `theora-lessons-` Goal이 없는지와 같은 id가 없는지를 다시 확인하고, 있으면 등록하지 않는다 (WARN). 엔진이 끝나 취소되면 등록하지 않으며, 다음 엔진 자식의 첫 Goal 완료 판정이 처음부터 다시 한다.
- **실행.** Goal id가 `theora-lessons-`로 시작하는 Task의 implement stage는 역할 `curator`로 돈다: 계약 `roles/curator/agent.md`, 모델 `roles.curator`, tool은 implementer와 같다. 그 Task에는 17.35-1의 교훈을 붙이지 않고 17.35-2의 관련 파일도 고르지 않는다. gate·review·merge·release는 일반 Task 그대로다. 이 Goal은 숨기지 않는다 (사람이 교훈의 변경을 본다).
- **계약 `roles/curator/agent.md`** (4,000~16,000자). spec의 finding을 **모두** 지금 `theora.lessons.md`의 유형에 하나씩 대응시키고 count를 늘린다 ("기타"는 없다). 먼저 후보 유형을 보고, 기존 유형의 When·Don't·Fix를 넓히거나 다듬어 담을 수 있으면 새 유형을 만들지 않는다. 어느 기존 유형과도 실패 방식이 다를 때만 새 유형을 만들며 (finding이 하나뿐이어도 만든다), 가장 가까운 기존 유형과의 차이를 summary에 적는다. 유형은 기능·파일이 아니라 실패 방식으로 묶는다. 같은 실패 방식을 다른 상황의 말로 다시 쓴 유형이 이미 있으면 합친다. When은 Task 글만 보고 판정할 수 있는 조건 하나, Don't는 한 문장, Fix는 finding이 보여 준 해결을 한두 문장으로 쓴다. 16유형·12,000자를 넘으면 가까운 유형을 합친다. 유형을 합치거나 이름을 바꾸면 사라지는 id를 남는 유형의 `- Merged:` 줄에 더한다 (사라지는 유형의 `Merged`도 함께 옮긴다). 첫 줄의 `through`를 spec의 값으로 바꾼다. `theora.lessons.md` 밖의 파일은 바꾸지 않는다. 재발(대응시킨 유형이나 그 `Merged`의 id가 받은 교훈에 있는 finding)이면 그 교훈이 이 경우를 막지 못한 것이므로, 같은 일반성을 유지하며 Don't·Fix를 고친다. submit summary에는 finding 대응표(`n → <유형 id>`, 모든 번호), 재발 목록, 추가·수정·합친 유형, 새 유형마다 가장 가까운 기존 유형과 차이를 적는다. finding 원문을 그대로 옮기지 않고, 특정 Task·파일 이름을 교훈에 쓰지 않는다.
- **형식 검사.** 이 저장소에서는 `core/policy`의 테스트가 `theora.lessons.md`의 17.35-1 형식을 검사한다 (gate가 curator의 잘못된 출력을 막는다). 다른 프로젝트에는 engine의 읽기 규칙(형식이 틀리면 교훈 없이 진행)만 적용된다.
- **하지 않는 것 (지금).** 유형별 When noul로 교훈을 골라 넣는 것 (유형이 늘어 교훈이 무거워질 때 다시 본다). 확률이 높은 finding의 대응을 curator 없이 engine이 확정하는 것 (모든 갱신은 curator와 reviewer를 거친다).

#### 17.35-5 측정과 사용 판별 (이 절이 병합된 뒤 첫 두 Goal, 운영 세션)

`.theora/evidence/jev-20261010/`의 스크립트로 같은 방식으로 다시 센다: 병합된 round 1 implement run의 첫 쓰기 전 과금 비율(기준 46.2%)과 첫 쓰기 전 읽기 호출 수(기준 중앙값 20·p90 52), Task당 round 1 finding 수와 유형 분포, Jev 요청 수·입력 토큰·시간, fail-open 발생 수.

- **관련 파일이 쓰였나.** capture note의 `read`·`edited`·`unused`·`missed`로 센다. 기준(같은 고르기를 지난 기록에 적용, attempt 83개): 넣었을 10개 중 실제로 읽거나 고친 것 평균 4.9개, round 1이 읽은 Go 파일 중 10개 안에 있던 비율 72%, 쓰이지 않은 것 평균 5.1개, recall@10 0.928. `unused`가 계속 많으면 개수를 줄이고 `missed`가 많으면 요약·판정 문장을 고친다 (이 절의 상수를 고치는 설계 PR로).
- **교훈이 막았나.** 유형별로 "받은 교훈에 있었는데 다시 나온 finding"(재발, curator spec의 `받은 교훈`)과 "교훈을 받은 Task 수 대비 그 유형 finding 수"를 교훈 도입 전 기준(finding 116개의 유형 분포, Task당 유형별 빈도)과 비교한다. 재발이 줄지 않는 유형은 curator의 Don't·Fix 수정이 효과가 없다는 뜻이므로 사람이 본다. 교훈이 늘 전부 들어가므로 한 Task 단위로 "이 교훈 덕분"을 판정하지 않는다 (대조군이 없다). 유형별 빈도의 전후 비교만 한다.

결과를 이 절에 적는다.

#### 17.35-6 바뀌는 문장, 예산

이 절의 Task가 고친다: §1.3·§17 머리(역할 추가 예외에 `curator`), §3.2(자격 파일 목록에 `typesafe-auth.json`), §2.1(`roles/curator/`, `theora.lessons.md` 한 줄, `core/codex` 설명에 판정 클라이언트), §7.7(packet의 `# Relevant files` 자리, instructions 끝의 교훈), §11(기본값 JSON 블록은 바꾸지 않는다. 블록 뒤에 opt-in 예시 두 줄 `"judge": {"provider": "typesafe", "model": "jev-latest"}`, `"curator": {"provider": "codex", "model": "gpt-6.1-sol", "effort": "high"}`와 "키가 없으면 꺼짐" 문장, "`roles.babysitter`를 제외한 모든 키는 기본값이 있어 `init`이 전부 써 넣는다"를 `roles.babysitter`·`roles.curator`·`judge` 제외로), §12(curator 계약 한 줄, "다섯 파일" → "여섯 파일"), §13(판정 요청이 보내는 것), §5(표 `judge_usage`), §16.2·§17.11-2(사용량의 Jev 행·사이드바 한도 줄).

예산: `core/gitops` 약 30줄(base tree의 파일 목록과 blob 읽기), `core/codex` 약 90줄(판정 클라이언트), `core/config` 약 40줄(`judge`·`roles.curator`), `core/agent` 약 20줄(`Spec.Lessons`, 역할 목록), `core/engine` 약 230줄(교훈 읽기, 관련 파일 고르기·packet, curator Goal 등록·역할 선택), `cmd/theora` 약 40줄(키 검사, 설정 카드), `core/store` 약 40줄과 `cmd/theora` 약 80줄(`judge_usage`, 사용량 행, 사이드바 줄, 상한·인증 오류 상태). §3.1 상한을 넘으면 같은 PR에서 측정값으로 올리고 `core/policy`의 값을 고친다 (쪼개지 않는다, 2026-10-07 사용자 결정).

#### 17.35-7 Task (Goal `p2-lessons`)

Task 넷을 차례로 진행한다 (모두 `core/engine`·`core/policy`·DESIGN을 고칠 수 있어 의존 사슬). curator의 후보 유형 요청도 `judge_usage`에 purpose `curator`로 쓴다. 테스트는 실제 provider·TypeSafe 네트워크와 운영 `.theora/`를 쓰지 않는다 (판정은 httptest 서버나 fake).

1. **`lessons-inject`** (17.35-1). 완료 조건: `TestLessonsAppendedToImplementerInstructions`(core/agent: `Spec.Lessons`가 있으면 implementer instructions가 tool 안내 뒤 빈 줄과 본문으로 끝나고, 비면 지금과 같으며, reviewer·maestro·briefer·babysitter에는 붙지 않는다), `TestLessonsReadFromBaseCommit`(core/engine: 임시 저장소에서 prepare base의 `theora.lessons.md`와 worktree에서 바꾼 내용이 다르면 base 것을 쓰고 첫 줄을 뺀다. 병합 tree gate round로 attempt base가 바뀐 뒤에도 prepare base의 것이다. 파일 없음 → 빈 값. 첫 줄 형식 오류·12,000자 초과 → 빈 값과 WARN), `TestLessonsFileFormat`(core/policy: 저장소의 `theora.lessons.md`가 첫 줄(`through=<run>.<index>`)·`# Lessons`·유형 제목·When/Don't/Fix 세 줄과 선택 `Merged` 줄·12,000자·16유형 규칙을 지키고, 한 id가 제목과 `Merged`를 통틀어 한 번만 나온다).
   - 변경 허용 경로: `core/agent/**`, `core/engine/**`, `core/gitops/**`(base 파일 읽기가 `FileAt`으로 안 될 때만), `core/policy/**`, `theora.lessons.md`(형식 맞춤만), `docs/core/DESIGN.md`(§2.1·§7.7의 17.35-6 문장, §3.1의 측정한 상한 변경, §17.35만).
2. **`relevant-files`** (17.35-2·17.35-3). 완료 조건: `TestJudgeConfigOptIn`(core/config: 키 없음 → 꺼짐, `Default()`·`init` 파일에 키 없음, provider가 `typesafe`가 아니거나 model이 비거나 `url`이 절대 http·https URL이 아니면 오류), `TestJudgeNoulBatches`(core/codex: httptest 서버로 95문항 → 40·40·15 세 요청, Bearer 헤더, 본문 형식, 답 합치기, usage 합. 4xx·답 누락 → 오류이고 오류 문자열에 키가 없다), `TestBaseTreeFiles`(core/gitops: 임시 저장소의 commit에서 파일 경로 목록과 blob을 읽는다), `TestRelevantFilesPacketSection`(core/engine: fake 판정기로 후보 거르기(테스트·vendor·`.theora`·확장자), 경로 언급 가산, 상위 10개 순서, `# Repository` 다음 자리, 요약 12줄·120 rune, prepare note 필드), `TestDeclarationHeadsDropBodies`(요약 규칙: `func value() string { return "x" }` → `func value() string`, `export const key = "x";` → `export const key`, Python `def f(a):  return 1` → `def f`, `export default createClient(x);` → 버림, Ruby `def token; Secret.value; end` → `def token`, TS `export function f(a: T): R {` → `export function f`, 주석·문자열 literal·인자가 남지 않는다), `TestRelevantFilesSkipsOnJudgeError`(판정 오류·60초 초과 → 섹션 없음, note `error`, attempt 계속), `TestRelevantFilesOnlyForNewConversation`(fix round·이어 가는 대화에는 없음), `TestRelevantFilesUsageNote`(round 1 implement의 성공한 `read_file`·`edit_file`·`write_file` 경로로 capture note의 read·edited·unused·missed를 만들고, 실패한 호출은 세지 않는다), `TestRunRequiresJudgeKey`(cmd/theora: `judge`가 있고 `url`이 없을 때 `typesafe-auth.json`이 없거나 `api_key`가 비면 exit 2, `url`이 있으면 파일 없이 시작한다, 키 값은 출력에 없다. §17.44이 시작 검사를 없애 `TestRunJudgeFailsOpen`·`TestRunStartsWithoutJudgeKey`로 바꾸었다).
   - 변경 허용 경로: `core/codex/**`, `core/config/**`, `core/gitops/**`(base tree 파일 목록·blob 읽기와 그 테스트), `core/engine/**`, `core/agent/**`(packet 자리만), `cmd/theora/**`, `core/policy/**`(상한만), `docs/core/DESIGN.md`(§2.1·§3.2·§7.7·§11·§13의 17.35-6 문장, §3.1의 측정한 상한 변경, §17.35만).
3. **`judge-usage`** (17.35-3의 사용량·비용·잔액·상한·인증 오류). 완료 조건: `TestJudgeUsageRows`(core/store: `judge_usage` 행 쓰기·합계, purpose CHECK, 오늘·이번 달(UTC)·전체·Goal별 합), `TestJudgeCostEstimate`(입력 토큰 × `judge.usd_per_million_input`(기본 0.042), 출력은 더하지 않음, 소수 4자리), `TestJudgeMonthlyCap`(이번 달 추정 비용이 `judge.monthly_usd_cap` 이상이면 요청을 보내지 않고 사유 `judge_cap`으로 fail-open, WARN은 달마다 한 번, 달이 바뀌면 다시 보냄), `TestJudgeStopsAfterUnauthorized`(401 뒤에는 그 엔진 자식이 끝날 때까지 요청을 보내지 않고, 429·529는 그 요청만 실패), `TestUsageShowsJudgeRow`(cmd/theora: `theora usage` 텍스트와 콘솔 사용량 API에 `Jev (TypeSafe)` 행·Goal별 Jev 열, 사이드바 한도 목록에 `Jev` 줄(추정 비용·상한·상태·TypeSafe 콘솔 링크)이 있다). 17.35-2의 prepare 경로가 요청마다 `judge_usage`를 쓰도록 고친다.
   - 변경 허용 경로: `core/store/**`, `core/config/**`, `core/codex/**`(판정 클라이언트의 상태 코드 구분만), `core/engine/**`, `cmd/theora/**`, `core/policy/**`(표 수·상한만), `docs/core/DESIGN.md`(§5·§16.2·§17.11-2의 17.35-6 문장, §3.1의 측정한 상한 변경, §17.35만).
4. **`curator`** (17.35-4). 완료 조건: `TestCuratorRoleOptIn`(core/config: 키 없음 → 꺼짐, object → maestro 첫 항목 상속 후 길이 1, 배열 그대로, `SaveRoles`는 비어 있지 않으면 쓰고 빈 값이면 키를 지운다), `TestCuratorGoalAfterGoalDone`(core/engine: Goal 완료 뒤 `through`보다 뒤의 finding이 1개 이상이면 `theora-lessons-<run>-<index>` Goal과 Task `lessons`(touches `theora.lessons.md`, spec에 finding 항목과 새 through)를 한 번 등록한다. review run과 release run의 finding을 모두 모으고, `theora-lessons-` Task에 매달린 release run의 finding도 모은다. 새 finding이 없거나, `theora-` Goal의 finding뿐이거나, 열린 `theora-lessons-` Goal이 있으면 등록하지 않는다), `TestCuratorWaitsForRunningReview`(running review run 1600과 끝난 1610이 있으면 1600보다 작은 run만 모으고, 1600이 끝난 뒤의 판정에서 1600·1610을 모은다), `TestCuratorSpecCutsAtFindingLimit`(file·summary·reason을 rune 상한에서 자르고, 64개 finding·긴 summary의 run 하나도 60 KiB 앞에서 run 중간에 멈추며 id는 넣은 마지막 finding의 위치다. 다음 판정은 그 다음 finding부터 모은다), `TestJudgeChoiceAnswer`(core/codex: httptest 서버의 choice 응답에서 고른 보기와 그 확률을 읽고, 보기 밖 값·누락은 오류), `TestCuratorSpecMarksReceivedLessons`(finding마다 그 attempt의 prepare base `theora.lessons.md`의 유형 id를 `받은 교훈`으로 적고, 파일이 없던 attempt와 release finding은 `없음`이며, 머리글에 수용 기준 (e)가 있다), `TestCuratorSpecShowsCandidateTypes`(fake 판정기: finding마다 `후보 유형: <id> (p=…)` 줄이 있고 보기는 head 교훈 파일의 유형과 `none`이며, 판정 오류면 후보 줄 없이 WARN, `judge`가 없으면 후보 줄이 없다. spec 머리글에 수용 기준 (a)~(d)가 있다), `TestCuratorStartsAfterFinishedBatches`(`closed`·`done`인 `theora-lessons-<run>-<index>` Goal의 끝 위치가 파일의 `through`보다 뒤면 그 뒤부터 모으고, 크기 상한에 걸린 배치를 닫아도 다음 배치가 그 뒤 finding으로 등록되며, 같은 id가 다시 나오지 않는다), `TestCuratorJudgeOutsideTick`(fake 판정기가 응답을 막고 있어도 다음 tick이 다른 Task의 완료 수거·시작을 하고, curator 판정은 하나만 돌며, 응답이 오면 Goal을 등록한다. 120초 제한을 넘으면 후보 줄 없이 등록하고, 엔진 종료로 취소되면 등록하지 않는다), `TestCuratorStageUsesCuratorRole`(그 Task의 implement는 역할 `curator`·`roles.curator` 모델이고 교훈·관련 파일이 없으며, review는 reviewer 그대로다). 역할 계약 길이·내용을 검사하는 `core/agent/packet_test.go`의 `TestRoleContractsLengthAndContent`는 curator를 포함하도록 고친다. curator의 tool은 implementer와 같다 (`submit`으로 끝난다).
   - 변경 허용 경로: `core/config/**`, `core/codex/**`(판정 클라이언트의 `Choice`와 그 테스트만), `core/engine/**`, `core/agent/**`(역할 목록과 `TestRoleContractsLengthAndContent`만), `roles/curator/**`, `cmd/theora/**`, `core/policy/**`(역할 목록·상한만), `docs/core/DESIGN.md`(§1.3·§2.1·§11·§12·§13·§17 머리의 17.35-6 문장, §3.1의 측정한 상한 변경, §17.35만), `docs/core/TASKS.md`.
- 운영 확인(Goal 뒤 운영 세션): `.theora/config/theora.json`에 `judge`와 `roles.curator`를 넣고 `.theora/config/typesafe-auth.json`을 사람이 쓴 뒤 재빌드·재시작한다. 다음 Goal의 implement `model_request` instructions 끝에 교훈이 있는지, packet에 `# Relevant files`가 있고 prepare note가 남는지, Goal 완료 뒤 finding이 5개 이상이면 `theora-lessons-*` Goal이 생기고 그 Task가 curator 모델로 돌아 gate(형식 검사)·review·merge를 거치는지를 실제 DB로 본다. 17.35-5의 측정을 시작한다. 근거는 `.theora/evidence/`에 남긴다.

### 17.36 독립된 tool 호출은 한 응답에 묶는다

**관측 (2026-10-10, `core.sqlite3`, implement 응답 중 function_call이 있는 것).** 요청은 이미 `parallel_tool_calls: true`(§8)지만 호출 하나뿐인 응답이 많다. 응답의 `Model` 기준으로 호출 하나뿐인 응답 비율·응답당 호출 수·run당 요청 수는 grok-4.7 49%·2.04·56.2 (run 51, 응답 2,868), gpt-6.1-sol 49%·3.10·20.5 (60, 1,232), gpt-6-luna 85%·1.41·50.8 (13, 661)이고, `Model`을 기록하기 전의 응답 7,233개는 84%·1.57이다. 왕복마다 대화 전체(평균 입력 67k~102k, 캐시 적중 95~98%)를 다시 보내고 2~7초가 든다. §7.6 예산은 캐시 입력을 세지 않으므로 이 비용은 예산에 거의 보이지 않지만 지연·캐시 입력 과금·provider 한도는 쓴다. 예: run 1596(p2-lessons `lessons-inject`)에서 `search` 1개 → `edit_file` 1개 → `edit_file` 5개 → `search` 1개 → `search` 1개 → `read_file` 1개가 각각 별도 응답이었다.

**결정.** 고정 tool 안내 `toolInstructions`(§7.7, implementer·reviewer 공통)에 `Put independent calls (several reads, searches or edits) in one response; they run in order.`를 넣는다. 실행 순서(§7.2의 순서대로·병렬 없음)와 종료 tool 뒤 호출을 무시하는 규칙은 그대로다. maestro·briefer·babysitter 안내는 바꾸지 않는다.

**측정.** 운영 세션이 `.theora/evidence/batch-calls-20261010/calls_per_response.py`(읽기 전용)로 센다. 집단은 run의 `model_request`에 이 문장이 있는 implement run(`batch`)과 나머지(`before`)이고, 모델은 각 응답의 `Model`이다. 모델별 호출 하나뿐인 응답 비율, 응답당 호출 수, run당 요청 수, 평균 입력과 캐시 적중 비율을 출력한다. `batch` 집단이 implement run 30개 이상이 되면 위 관측과 같은 모델끼리 비교해 이 절에 적는다. 줄지 않으면 문장을 뺀다. 지연은 이 스크립트가 세지 않는다 (events `at`의 요청·응답 간격으로 따로 본다).

**구현 순서와 범위.** 상수 한 문장이고 §17.35의 Task와 겹치는 코드가 없으므로 §17.35 Goal 진행 중에 이 절의 PR이 함께 고친다 (절 순서의 예외). 문장 자체를 고정하는 테스트는 두지 않는다 (문장 수정만 막는다). 완료 조건(기존 테스트가 그대로 통과): `TestLoopEndsOnSubmitAndIgnoresLaterCalls`(한 응답의 여러 호출을 순서대로 실행하고 종료 tool 뒤는 무시), `TestLessonsAppendedToImplementerInstructions`(implementer·reviewer instructions가 `toolInstructions`로 끝나고 교훈은 그 뒤), `TestCodexBodyEnablesParallelToolCalls`(요청 본문의 `parallel_tool_calls: true`), 그리고 gate exit 0. 변경 허용 경로: `core/agent/loop.go`(`toolInstructions`만), `docs/core/DESIGN.md`(§17.36만).

### 17.37 계정 한도는 Provider 계정 표에서 본다 (사용량 계정별 탭 없앰)

**사용자 요청 (2026-10-10).** 사용량 › 계정별과 설정 › Provider 계정을 두 곳에서 나눠 볼 필요가 없다. Provider 계정의 상세는 그대로 두고 사용량·리셋 열만 더한다. 클릭 없이 보인다.

- **Provider 계정 표.** 열은 `계정 / 사용량 / 리셋 / 상세 / 동작`이다 (사용자 결정 2026-10-10 2차: 상세보다 한도를 먼저 본다). 열 머리는 새로고침 버튼 아래 한 번(`.provider-head`)이고 그 아래에 Codex·Claude·xAI 묶음이 온다 (묶음별 thead는 열 폭·스크린리더용으로 남기고 시각적으로 숨긴다). `사용량`·`리셋` 칸은 `views.js quotaCells(q)`가 그린다: 연결된 계정의 창마다 `quota-line`(창 칩, 막대, 굵은 %, 값)과 `reset-line`(창 칩 + `resetText`), 창이 없거나 연결 안 됨이면 `한도 정보 없음` / `—`. 상세 칸(사용 중 배지, account id, 토큰·구독 만료, 오류)은 바뀌지 않는다.
- **갱신.** 계정 행은 설정을 읽을 때만 다시 그리므로, `console.js accountQuotas()`가 설정 표를 그린 직후(겹친 refresh로 그 refresh의 serial이 낡아도 칸이 비지 않게), 매 `refresh()`의 `/api/quotas` 읽기 뒤, 409 재적재 뒤에 `tr[data-account]`의 `.quota-use`·`.quota-reset`만 다시 채운다.
- **사용량 화면.** 분절 버튼은 `Goal별 / 역할별 / 모델별`이고 처음 값은 `goal`이다. 계정별 표(`accountUsage`)와 그 오른쪽 분석 패널(`accountPanel`, `data-usage-account`, `state.account`)은 없앤다. 플랜·credits·관측 시각은 사이드바 한도 카드(§17.11-2)에 그대로 있다.
- 열 폭: 첫 열 20%, 리셋 250px(가장 긴 `1주 · Fable` 칩 + `6일 23시간 후 · 10/17 10:17`이 실측 226px라 줄바꿈하지 않는다), 동작 110px(`연결 해제` 하나). 머리 표와 묶음들은 `.provider-scroll`(`overflow-x:auto`) 하나에 싸고 각 표 최소 폭 880px라 1440×900의 본문(약 950px)에서는 스크롤이 없고 더 좁으면 함께 가로 스크롤한다. 사용량 칸의 %는 정수로 반올림하고(Claude utilization 소수 표시 방지), 값(`42.00M / 80.00M`)은 칸이 모자라면 말줄임하고 `title`에 전체를 둔다.

- **순서는 드래그로 바꾼다 (사용자 결정 2026-10-10 2차).** 동작 칸의 ↑·↓ 버튼(`provider-order` 동작, `data-step`)을 없앤다. 계정 행(`tr[data-account]`, `data-provider`·`tabindex="0"`·`aria-roledescription="드래그로 순서 변경 · Alt+↑↓"`)을 잡아 같은 provider 묶음 안에서 끈다. 드래그 코드는 §17.31-2의 Role 모델 드래그와 **하나**다: `console.js dragKinds`가 종류마다 `{handle, skip, item, list, drop}`을 주고 (`.model-line`/`.role-entry`/`.role-entries`/`roleDropped`, `.provider-table tr[data-account]`/`tr[data-account]`/`tbody`/`accountDropped`, 두 종류 모두 버튼·메뉴 위에서는 시작하지 않음), 시작(6px)·ghost·placeholder·FLIP 재배치·취소·클릭 억제는 공통 `pointerdown`·`pointermove`·`finishDrag`가 한다. 표의 행은 표 밖에서 그려지지 않으므로 ghost는 원래 칸 폭을 복사한 한 행짜리 `table.provider-table.drag-ghost`다. 클래스는 `.drag-ghost`·`.drag-placeholder`로 이름을 바꾼다. 놓아서 순서가 바뀌면 `accountDropped`가 묶음의 새 key 순서를 `POST /provider/order`(§17.14, 서버가 순열만 받음)로 보내고 `refresh(true)`로 다시 읽는다. 저장은 한 번에 하나만 보내고(`accountOrderBusy`), 보내는 동안 바뀐 순서는 provider마다 마지막 것만 모아(`accountOrders`) 이어서 보낸다 — 빠른 두 번째 이동이 앞선 요청에 덮이지 않는다. 드래그 중에는 설정 표를 다시 그리지 않는다(`view`가 읽기 전과 `/api/settings` 응답 뒤 두 번 `state.dragging`을 보고, 드래그 중이면 `settingsDirty`를 켠 채 표를 그리지 않고 돌아가며, 순서가 바뀌지 않은 drop·취소 뒤 `finishDrag`가 `refresh()`). 키보드는 계정 행에서 `Alt+↑`/`Alt+↓`가 한 칸 옮기고 같은 저장을 한다.

완료 조건: `TestConsoleAccountDragOnly`(자산에 `provider-order`·`data-step`·`rolePointer`·`finishRoleDrag`·`role-ghost`·`role-placeholder` 없음, 행 ghost가 `provider-table drag-ghost` 표이고 칸 폭을 복사, 행 CSS `cursor:grab;touch-action:none;user-select:none`, 리셋 열 250px, `.reset-line`이 `nowrap`), `TestConsoleRoleDragReorder`(공통 `dragKinds`·`finishDrag`·`roleDropped`로 기존 Role 드래그 조건 유지), `TestConsoleAccountQuotaColumns`(state 처음 값 `usage:'goal'`, `/api/usage?by='+state.usage`, `accountQuotas()`가 `V.quotaCells(state.quotas.find(q=>q.key===row.dataset.account))`로 칸을 채우고 `refresh`에서 `accountQuotas();scrollReleaseCard();` 순서, 머리 다섯 열(`계정 / 사용량 / 리셋 / 상세 / 동작`)·`quota-use`/`quota-reset` 칸·`colspan="5"`, 자산에 `계정별`·`accountUsage`·`accountPanel`·`data-usage-account`·`state.account` 없음), `TestQuotaResetText`(`quotaCells`가 `resetText(w.resets_at)`을 씀). 변경 허용 경로: `cmd/theora/console/**`, `cmd/theora/console*_test.go`, `docs/core/DESIGN.md`.

### 17.38 Task 로그: 병합 tree gate는 merge run 안에 접는다

**사용자 질문 (2026-10-10, 콘솔 Task 로그 run 1619·1620 화면).** `merge-r1 [running]`과 `gate-r1 [running]`이 나란히 보여 merge와 gate가 동시에 도는 것처럼 읽힌다. 사용자 결정: 화면에서는 merge 하나로 보인다 ("merge 중으로 퉁친다"). 저장소의 run 행은 그대로 둔다 (병합 tree gate run은 실패 출력을 갖고 §17.22·§17.32·Maestro가 그 행을 읽는다).

**지금 (`1a2ba433`).** 병합 tree gate(§4.3-6-2, §17.22-1의 재실행 포함)는 열린 `merge` run 안에서 따로 `gate` run을 연다. 그래서 run 1619 merge(01:25:53~01:32:17)와 run 1620 gate(01:25:54~01:32:15, worktree `.theora/worktrees/integration`)가 겹친다. 이 merge run은 event가 없고 gate run은 명령 결과 `tool_result`만 갖는다 (merge run에도 §17.22-1 재실행 note `merged_gate_rerun`이나 stash note가 붙을 수 있다). `consoleLog`는 run마다 구역 하나를 만들고 닫힌 run을 열린 run 앞에 두므로, gate가 먼저 끝나면 gate 구역이 merge 구역 위로 올라간다. Task 카드의 단계(`console_snapshot.go`, `LatestTaskRuns`의 가장 큰 running run)는 그동안 `gate · r1`이다. 엔진은 병합 tree gate를 `stage`가 `gate`이고 worktree 이름이 `integration`인 run으로 가린다 (`core/engine/restart_stages.go integrationGate`). `TaskLog`의 run 머리는 worktree를 읽지 않는다.

#### 17.38-1 로그 API

- `store.TaskLog`·`LatestTaskLog`는 run 머리에 `worktree`(NULL이면 빈 값)를 더 읽는다.
- `consoleLog`는 응답의 run 목록에서 병합 tree gate run(`stage` `gate`, `filepath.Base(worktree)` `integration`)의 부모를 찾는다: 그 run보다 id가 작은 `merge` run 가운데 id가 가장 큰 것이고, attempt·round가 같아야 한다. 부모가 응답에 있으면 gate run은 최상위 행이 되지 않고 부모 행의 `gates` 배열에 id 순서로 들어간다 (모든 행은 `gates`를 갖고 없으면 빈 배열). 부모가 응답에 없으면(`run=` 필터) 지금처럼 단독 행이다. `TaskLog`는 `after` 뒤 event가 없는 run도 머리를 돌려주므로 증분 받기에서도 부모는 응답에 있다.
- 접힌 gate 행의 `header`는 `병합 tree gate · run 1620 [succeeded]`이고 `run`·`open`·`events`는 지금 행과 같다. 부모 merge 행의 `header` 뒤에는 열린 접힌 gate가 있으면 ` · 병합 tree gate 중`을 붙인다.
- 닫힌 행을 열린 행 앞에 두는 정렬은 최상위 행에만 적용한다. 접힌 gate의 열림 여부는 부모의 자리를 바꾸지 않는다.

#### 17.38-2 화면

- `console.js loadLog`는 run 하나를 그리는 부분을 함수로 떼어 최상위 행과 `gates`의 행에 같이 쓴다. `gates`의 행은 부모 구역 안 끝의 `.run-nested` 구역(`id` `log-run-<gate run>`)에 그린다. 머리는 `.run-heading`이 아닌 `.run-nested-heading`(틀고정 없음, muted 글자, 왼쪽 경계선)이고, 줄 그리기·짝짓기·펼치기·닫힌 run 마무리는 지금 run 구역과 같다. 부모 merge 자신의 event(note 등)는 지금처럼 부모 구역에 그리고, 증분 받기에서 새로 온 부모 event도 `.run-nested` 구역들 위(부모 구역의 첫 `.run-nested` 앞)에 넣는다. 증분 받기에서 이미 있는 `.run-nested`는 다시 만들지 않는다.
- Task 카드: `consoleSnapshot`은 Task의 열린 run이 병합 tree gate면 `stage`를 `merge`로 싣는다 (round는 그대로). 카드는 `merge · r1`이다.
- 바뀌지 않는 것: run 행·event·엔진, Task 개요의 run 표(모든 run을 그대로 보인다), `theora log`(CLI) 출력, briefer log tool.

#### 17.38-3 예산과 Task (Goal `p2-merge-gate-view`)

- 예산: §3.1 상한을 넘으면 쪼개지 않고 같은 PR에서 측정값으로 상한을 올린다.
- Node 기반 브라우저 테스트는 쓰지 않는다 (2026-10-08 사용자 결정). httptest 응답과 제공되는 정적 자원 내용으로 단언한다.

1. **`merge-gate-view`** (17.38-1~2). 완료 조건: `TestTaskLogReadsWorktree`(`TaskLog`·`LatestTaskLog`의 run 머리에 worktree, NULL은 빈 값), `TestConsoleLogFoldsMergedGate`(merge run 하나와 병합 tree gate 두 개(재실행)가 merge 행의 `gates`에 id 순서로 들어가고 최상위 행에 없다, 접힌 gate의 `header` `병합 tree gate · run N [status]`, 열린 접힌 gate가 있으면 merge `header` 끝 ` · 병합 tree gate 중`, gate가 닫히고 merge가 열려 있어도 gate가 최상위로 merge 앞에 오지 않는다, `after` 증분 받기에서도 `gates`에 들어간다, 같은 attempt·round에서 `merge M1 → gate G1 → merge M2 → gate G2`(재기동)면 G1은 M1, G2는 M2의 `gates`에 들어간다(`after` 응답 포함), 후보 worktree의 gate는 단독 행, attempt나 round가 다른 merge는 부모가 아니다, `run=<gate id>`면 단독 행), `TestConsoleSnapshotMergedGateStage`(열린 병합 tree gate의 Task 카드 `stage`는 `merge`, 후보 worktree gate는 `gate`), `TestConsoleLogNestedSections`(`console.js`가 `gates`를 부모 구역 안 `.run-nested`에 같은 그리기 함수로 그리는 분기와 `.run-nested-heading`, 이미 있는 `.run-nested`를 다시 만들지 않는 분기, 부모의 새 event를 첫 `.run-nested` 앞에 넣는 분기, `console.css`의 `.run-nested`·`.run-nested-heading`). 기존 `TestConsoleLogRowsJoin`·`TestConsoleLogToolSummaries`·`task_log` 테스트는 새 필드에 맞춰 고친 뒤 통과한다. 변경 허용 경로: `cmd/theora/console/**`, `cmd/theora/console*.go`, `cmd/theora/console*_test.go`, `core/store/task_log.go`, `core/store/task_log*_test.go`, `core/policy/**`(§3.1 상한만), `docs/core/DESIGN.md`(§17.38, §3.1의 측정한 상한 변경만).
- 운영 확인(Goal 뒤 운영 세션): UI 재시작 뒤 병합 tree gate가 도는 Task의 로그에서 gate가 merge 구역 안에 접혀 보이고, merge 머리에 ` · 병합 tree gate 중`, 카드에 `merge · rN`이 보이는지 light·dark 둘 다 본다. 근거는 `.theora/evidence/`에 남긴다.

### 17.39 한도는 사용량으로 판단한다 (계정 잠금 없앰, 크레딧 허용 설정, 10분 조회)

**관측 (2026-10-10, 운영 세션).**
- 09:40 KST reviewer(`roles.reviewer` = `claude-fable-5-1`, run 1600)가 Anthropic 429 `rate_limit_error`를 받았다. 이번 주 Fable 전용 주간 한도가 100%였다. §17.14-3대로 `anthropic-ratelimit-unified-status: rejected`이므로 `ErrAccountExhausted{Until: unified-reset}`가 되었고, reset이 주간 리셋(3시간 뒤)이라 §17.14-2의 상한으로 `exhausted_until` = 지금 + 1시간이 됐다. 상태가 계정 단위(§17.15 결정 6)라 같은 계정의 `claude-opus-5-5`도 10:40까지 쓰지 못했다. implementer는 codex로 넘어갔고, reviewer를 Opus로 바꾼 뒤의 run 1613~1615는 요청 없이 `account_exhausted`로 실패했다. 같은 시각 `oauth/usage`는 5h 5%, 주간 전체 77%, `weekly_scoped`(Fable) 100%였고 Opus 요청은 200이었다. 운영 세션이 엔진을 멈추고 `accounts.state`의 claude 항목을 지운 뒤 다시 켰다.
- **Fable 거절 응답 원문 (같은 날, 운영 자격으로 한 번 보냄).** HTTP 429, 본문 `{"type":"error","error":{"type":"rate_limit_error","message":"This request would exceed your account's rate limit. Please try again later."},…}`. 헤더: `anthropic-ratelimit-unified-status: rejected`, `-representative-claim: seven_day_overage_included`, `-7d_oi-utilization: 1.0`, `-7d_oi-status: rejected`, `-7d_oi-reset`, `-7d_oi-surpassed-threshold: 1.0`, `-7d-utilization: 0.77`, `-7d-status: allowed_warning`, `-5h-utilization: 0.09`, `-5h-status: allowed`, `-overage-status: rejected`, `-overage-disabled-reason: out_of_credits`, `retry-after: 8417`(리셋까지 초). **거절 응답에도 창마다 사용률이 온다.** `unified-status`는 계정 전체 값처럼 보이지만 Fable 창 하나로 `rejected`가 됐다. 같은 계정의 Opus 200 응답에는 `7d_oi` 헤더가 없다 (§17.11 재관측과 같다).
- 같은 날 xAI billing(`?format=credits`): `creditUsagePercent` 72, `onDemandCap.val` 0, `onDemandUsed.val` 0, `prepaidBalance.val` 0. Codex 응답 헤더: `x-codex-credits-has-credits: True`, `-balance: 62400.65…`, `-unlimited: False`.
- 지금의 잠금은 "방금 거절됐으니 당분간 묻지 않는다"는 기억이다. 요청마다 목록 첫 항목부터 보므로(§17.15-3) 기억이 없으면 매 턴 429를 받는다. 그런데 기억이 리셋 시각(최대 1시간)까지 가므로, 리셋권·크레딧 충전으로 풀려도 엔진은 계속 피하고, 모델 전용 한도 하나가 같은 계정의 다른 모델까지 막는다.

**사용자 결정 (2026-10-10).**
1. 시각으로 잠그지 않는다. 사용량을 알고 있으므로 **해당 창이 100%면 그 대상을 건너뛰고** 목록의 다음으로 간다.
2. 429를 받으면 그 응답 헤더의 사용률로 사용량을 갱신한다 (거절 응답에 값이 있다. 값을 지어내는 대비책은 두지 않는다).
3. 크레딧(한도 뒤 과금) 사용 여부는 provider마다 설정에서 정한다.
4. Codex·xAI에도 같은 규칙을 쓴다.
5. 건너뛰는 대상이 있는 동안 그 계정의 사용량을 10분마다 조회한다.

이 결정은 §17.15 결정 4("미리 건너뛰지 않는다")와 결정 6의 소진 부분(계정 단위)을 바꾼다. 거부(`rejected`)와 모델 미지원(§17.19-1)은 이 절이 바꾸지 않는다.

#### 17.39-1 창과 모델

- **창의 적용 범위.** 라벨이 `<기간> · <이름>` 꼴인 창(지금은 Claude의 `1주 · Fable`)은 **모델 전용**이며, 모델 id를 소문자로 바꾼 값에 `<이름>`의 소문자가 들어 있는 모델에만 적용된다 (`1주 · Fable` → `claude-fable-5-1`). 그 밖의 창은 그 계정의 모든 모델에 적용된다 (Claude `5h`·`1주`, Codex `5h`·`1주`·`<시간>h`, xAI `1주`).
- **판단에 쓰지 않는 창.** `ResetsAt`이 zero인 창(xAI 헤더의 `요청`·`토큰`)과 `ResetsAt`이 지난 창. 리셋이 지난 창은 값이 낡았으므로 다음 응답·조회가 새 값을 줄 때까지 100%로 보지 않는다.
- **Claude 헤더의 모르는 창.** §17.11-3은 `5h`·`7d`·`7d_oi` 밖의 `k`를 버린다. 이를 바꿔, 모르는 `k`는 그 요청의 모델 전용 창으로 둔다: 라벨 `<k> · <요청 모델 id>`. 이런 헤더는 그 모델 응답에만 온다고 본다 (`7d_oi`가 Fable 요청에만 오는 것과 같다). 그래서 `QuotaFromHeaders`는 요청 모델 id를 인자로 받는다. `7d_oi` → `1주 · Fable` 표는 그대로다 (`oauth/usage`의 `weekly_scoped` 라벨과 같아야 두 출처가 같은 창을 갱신한다).

#### 17.39-2 크레딧

- **설정.** `.theora/config/credits.json` (0600, temp+rename): `{"claude":true,"codex":false}`. provider 키가 없거나 파일이 없으면 `false`(크레딧을 쓰지 않는다). `accounts.json`과 같은 이유로 `theora.json`에 넣지 않으며 같은 규칙으로 읽는다: `fileProvider`가 mtime이 바뀌었을 때만 다시 읽고, 형식이 틀리면 WARN 한 줄과 함께 파일이 없는 것처럼 읽는다 (§17.14-1).
- **쓸 수 있는 크레딧 (계정마다, `Quota.CreditState` `"usable"`·`"none"`·`""`(모름)).** 응답 헤더와 조회가 모두 갱신한다. 규칙은 하나다: 출처가 아래 필드를 주면 그 값으로 바꾸고, 그 필드가 없으면(헤더가 빠진 응답, 형식에 필드가 없는 조회) 이전 값을 남긴다. `""`는 아직 어느 출처도 값을 주지 않은 계정뿐이다. 아래 필드는 모두 `usable`·`none` 중 하나를 정하므로, 충전·활성화 뒤의 조회(17.39-4)는 `none`을 `usable`로 바꾼다.
  - Claude: 헤더 `anthropic-ratelimit-unified-overage-status`가 `allowed`·`allowed_warning`이면 `usable`, `rejected`면 `none`. 조회는 `extra_usage.is_enabled`가 참이면 `usable`, 거짓이면 `none`.
  - Codex: 헤더 `x-codex-credits-unlimited`가 `True`이거나 `x-codex-credits-has-credits`가 `True`면 `usable`, `has-credits`가 `False`면 `none`. 조회는 `credits.unlimited`·`credits.has_credits`로 같게 정한다.
  - xAI: 조회의 `prepaidBalance.val` > 0이거나 `onDemandUsed.val` < `onDemandCap.val`이면 `usable`, 아니면 `none` (필드 이름대로의 해석이며 0이 아닌 값은 관측하지 않았다. 처음 관측하면 운영 세션이 이 항목에 적는다). 헤더는 갱신하지 않는다.
- **store.** `quotas`에 열 `credit_state TEXT NOT NULL DEFAULT ''`를 더한다. `SaveQuota`·`MergeQuota` 모두 값이 비어 있지 않을 때만 바꾼다 (위 규칙). `MergeQuota`는 바뀌면 `true`다. `GET /api/quotas` 행에 `credit_state`를 더한다.

#### 17.39-3 고르기 (`fileProvider`)

- **건너뛰기.** §17.15-3에서 항목의 계정이 "쓸 수 있다"의 조건에 하나를 더한다: 그 계정의 창 중 그 항목 모델에 적용되고(17.39-1) 판단에 쓰는 창이 `UsedPercent` ≥ 100이면 쓸 수 없다. 단 `credits.json`의 그 provider가 `true`이고 그 계정의 `CreditState`가 `usable` 또는 `""`이면 쓸 수 있다 (모르면 보내고 provider가 판단하게 한다. 거절되면 그 응답 헤더가 `none`을 준다). 판단은 요청마다 메모리 사본으로 한다: 엔진 자식이 시작할 때 `quotas` 표를 읽고, `MergeQuota`·`SaveQuota`를 부를 때 같은 값으로 바꾼다. 재시작을 넘는 기억은 `quotas` 표이며 따로 두지 않는다.
- **시도 단위.** 한 `Complete`에서 같은 (계정, 모델)을 두 번 쓰지 않는다. 사용량 때문에 끝난 시도(`ErrQuotaReached`, 아래 SSE failed)는 그 (계정, 모델)만 시도한 것으로 두고, 같은 계정은 목록의 다른 모델에 다시 쓸 수 있다 (예: Fable 429 → 같은 claude 계정의 Opus). 거부·모델 미지원은 §17.14-2·§17.15-3대로 계정 단위다.
- **429 (`Client`).** 429 응답에도 `QuotaFromHeaders`를 부른다. 돌려받은 창 중 `UsedPercent` ≥ 100인 것이 있거나, Codex 본문 `error.type`이 `usage_limit_reached`면 재시도 없이 `ErrQuotaReached{Quota, Body}`로 끝낸다 (`Quota`는 헤더에서 읽은 창. 없으면 빈 값. `Unwrap`은 `ErrProviderUnavailable`. Body는 scrub한 본문). Codex `usage_not_included`는 지금처럼 거부다. 그 밖의 429는 지금처럼 백오프 재시도(§8.2)이며, 재시도 한도에 닿으면 `ErrProviderUnavailable`이다. 백오프한 429의 헤더도 버리지 않는다: `Client`는 이번 호출에서 읽은 헤더(429들과 최종 응답)를 창 라벨·필드별로 누적한다. 같은 라벨의 창과 같은 필드(plan·credits·`CreditState`)는 나중 관측이 이기고, 다른 라벨의 창은 남는다 (§17.11-3 `MergeQuota`와 같은 규칙). 최종 결과(성공 응답 또는 재시도 한도 오류와 함께 돌려주는 `Response`)의 `Quota`는 이 누적값이다. `fileProvider`는 지금처럼 오류와 관계없이 `Response.Quota`가 있으면 병합한다.
- **`ErrQuotaReached` (`fileProvider`).** 그 계정 key로 `Quota`를 병합한 뒤 위 판단을 다시 한다. 그 대상이 이제 쓸 수 없으면 같은 요청을 다음 계정·항목으로 보낸다. 쓸 수 있다고 나오면(헤더에 그 모델의 100% 창이 없음: Codex 본문만 있던 경우, xAI의 `요청`·`토큰`) 그 계정의 `Client.Quota` 조회를 곧바로 한 번 하고 (15초 ctx, 계정마다 1분에 한 번까지. 성공은 `SaveQuota`, 실패는 `SaveQuotaError`. §17.11-3 새로고침과 같은 코드) 다시 판단한다. 그래도 쓸 수 있으면 일시적 거절로 보고 이번 `Complete`에서만 그 계정을 시도한 것으로 둔 채 다음 계정·항목으로 같은 요청을 보낸다. 어느 경우에도 `accounts.state`의 계정 상태는 바꾸지 않는다.
- **SSE failed 응답.** `ErrorCode`가 `usage_limit_reached`·`rate_limit_exceeded`·`insufficient_quota`인 응답(§17.14-2)은 빈 `Quota`의 `ErrQuotaReached`와 같이 처리한다 (조회 후 판단). 이 응답은 `Status` `failed`인 채로 돌려주지 않는다 (engine `observedProvider`가 auth pause로 보지 않게). `context_length_exceeded`는 지금처럼 전환 없이 그대로 돌려주고, `server_is_overloaded`·`server_error`는 지금처럼 `Client`가 재시도한다 (§17.19-1). 그 밖의 code는 지금처럼 거부다.
- **쓸 수 있는 것이 없으면.** 목록의 대상 중 하나라도 사용량(건너뛰기·`ErrQuotaReached`·위 SSE failed) 또는 모델 미지원(§17.19-1)으로 막혔으면 `Response{Tried}`(failed 응답은 담지 않는다)와 `ErrAccountExhausted`를 돌려준다. `Until`은 건너뛰게 한 창의 `ResetsAt`과 모델 미지원 `exhausted_until` 중 가장 이른 값이고, 일시적 거절만 있어 아는 시각이 없으면 zero다. agent loop는 지금처럼 `provider_unavailable`·§4.4 백오프다. 막힌 이유가 거부뿐이면 지금처럼 이번 `Complete`의 마지막 결과(거부 또는 failed 응답 → auth pause)다. 아무것도 시도하지 못했으면 지금처럼 `not logged in`이다.
- **없애는 것.** 사용량 때문에 `accounts.state`에 `exhausted`를 쓰는 것, 그 `until`의 1시간 상한과 zero면 10분 규칙(§17.14-2·§17.15-3), Codex·Claude `Limit` hook의 `ErrAccountExhausted`(§17.14-3. 위 `Client` 규칙이 대신한다), 429 재시도 한도 뒤의 `ErrAccountExhausted{Until: zero}` fallback(§17.14-3). `exhausted`는 모델 미지원(§17.19-1)에만 남는다. §17.15-3의 `exhausted_until` 규칙은 모델 미지원에만 남는다. 엔진 자식이 시작할 때 `accounts.state`의 `exhausted` 중 `reason`이 `model_unsupported: `로 시작하지 않는 것은 되살리지 않는다.
- **기록.** 대상을 건너뛸 때마다 INFO를 남기지 않는다 (요청마다 나온다). 계정·모델별 건너뛰기 판단이 바뀔 때(시작·끝) INFO `provider quota skip`(account, model, 창 라벨, used_percent, resets_at, credits 설정·상태) 한 줄을 남기고 wake 주소에 접속한다. 전환 로그 `provider model switch`·`provider account switch`의 reason은 `quota`다.

#### 17.39-4 10분 조회 (엔진 자식)

- 엔진 자식은 tick마다 메모리 사본을 보고, **지금 건너뛰는 창이 하나라도 있는 계정** 중 마지막 조회(성공·실패 모두, 17.39-3의 즉시 조회 포함)가 10분보다 오래된 계정을 §17.11-3 새로고침 작업과 같은 goroutine으로 조회한다 (돌고 있으면 그 작업이 덮는다). 건너뛰는 계정이 없으면 조회하지 않는다. 리셋권을 쓰거나 크레딧을 충전하면 늦어도 10분 뒤 조회가 100% 미만이나 `usable`을 주고 다음 요청부터 그 대상으로 돌아온다. 새로고침 버튼은 바로 반영한다.
- 마지막 조회 시각은 메모리에만 둔다 (재시작 직후 건너뛰는 계정은 곧바로 한 번 조회된다).

#### 17.39-5 화면

- **설정 → Provider 계정.** provider 묶음 머리마다 체크박스 `한도 뒤 크레딧 사용`(처음 값은 `credits.json`). 바꾸면 `POST /provider/credits` `{provider, allow}`(provider는 `codex`·`claude`·`xai`, allow는 bool. 아니면 400)가 `credits.json`을 쓰고 wake한다. 엔진이 꺼져 있어도 쓴다. `GET /api/settings`에 `credits:{"codex":bool,"claude":bool,"xai":bool}`.
- **사용량 칸.** `quotaCells`(§17.37)의 창 줄에서, 판단에 쓰는 창이 100% 이상이면 `건너뜀` 칩을 붙인다 (그 provider가 크레딧 허용이고 `credit_state`가 `none`이 아니면 대신 `크레딧` 칩). 계정 배지 `한도 소진 · <until>까지`는 모델 미지원에만 남는다.

#### 17.39-6 구현 순서와 범위

이 절의 Task가 고친다: §3.2 "설정은 한 파일"의 예외에 `credits.json`(17.39-2), §17.11-3(429 응답의 헤더 hook, `QuotaFromHeaders`의 모델 인자, Claude 모르는 `k`, `credit_state`, "주기 조회는 없다" → 17.39-4), §17.14-2·§17.14-3·§17.15-3(위 "없애는 것"과 시도 단위), §17.15 결정 4·6 끝에 "사용량 판단은 §17.39가 바꿨다" 한 줄, §17.15-5의 전환 reason에 `quota`, §17.19-1-3의 "§17.14-2의 상한" 참조.

1. **`quota-skip`** — 17.39-1, 17.39-2(설정 읽기·`CreditState`·store), 17.39-3. 완료 조건:
   - `TestClaudeRejectedHeadersMergeQuota`: 위 관측의 Fable 429 헤더 → 재시도 없이 `ErrQuotaReached`, 창 `1주 · Fable` 100·`1주` 77·`5h` 9, `CreditState` `none`.
   - `TestScopedWindowSkipsOnlyThatModel`: 같은 claude 계정에서 `1주 · Fable` 100 → 목록 `[fable, opus]`의 요청이 opus로 가고 `accounts.state`의 claude 계정이 `exhausted`·`until`을 갖지 않음 (성공의 `active` 기록은 지금 그대로).
   - `TestFableQuotaThenOpusSameAccount`: 미리 아는 사용량 없이 Fable 요청이 위 관측의 429를 받음 → 같은 `Complete`에서 같은 claude 계정의 Opus로 보내 성공, 다음 `Complete`는 Fable을 건너뜀.
   - `TestBackoff429HeadersReachQuota`: 100% 창이 없는 429(`5h` 77) 뒤 헤더 없는 200 → `Response.Quota`에 77이 담겨 병합됨. 429 `5h` 77 뒤 200 `1주` 20 → 둘 다 담김. 429 `5h` 77 뒤 429 `1주` 20 뒤 헤더 없는 200 → 둘 다 담김. 429 `5h` 77 뒤 429 `5h` 80 → 80. 재시도 한도까지 429면 오류와 함께 누적값.
   - `TestBlockedTargetsResult`: (사용량 건너뛰기 + 거부) → `ErrAccountExhausted`(사용량 창의 리셋), (거부만) → 마지막 거부, (사용량 SSE failed만) → 돌려준 `Response.Status`가 `failed`가 아님, `context_length_exceeded` 응답은 전환 없이 그대로.
   - `TestAccountWindowSkipsAllModels`: `5h` 100 → 그 계정의 모든 모델을 건너뛰고 다음 계정으로.
   - `TestWindowPastResetIsIgnored`, `TestZeroResetWindowIsIgnored`(xAI `요청` 100).
   - `TestCreditsSettingKeepsTarget`: (허용, `usable`)·(허용, `""`) → 보냄, (허용, `none`)·(금지, `usable`) → 건너뜀. `credits.json` mtime이 바뀌면 다음 요청부터 적용.
   - `TestTransientQuotaTriesNextTarget`: xAI `토큰` 100(리셋 zero)의 429 → 조회가 100 미만 → 이번 요청만 다음 대상, 다음 `Complete`는 다시 첫 대상.
   - `TestCodexLimitBodyQueriesQuota`: Codex 429 `usage_limit_reached`(사용률 헤더 없음) → 재시도 없이 `wham/usage` 조회 한 번 → 100이면 건너뜀, 99면 이번 요청만 다음 대상. 1분 안의 두 번째는 조회하지 않음.
   - `TestPlain429KeepsBackoff`: 100% 창도 Codex 한도 본문도 없는 429 → 지금의 백오프 재시도, 한도에 닿으면 `ErrProviderUnavailable`.
   - `TestAllTargetsSkippedReturnsEarliestReset`(모델 미지원 cooldown이 섞이면 둘 중 이른 값), `TestClaudeUnknownWindowIsModelScoped`(`7d_xx` → `7d_xx · <모델 id>`).
   - 기존 `TestFileProviderSwitchesOnExhausted`·`TestFileProviderNoUsableAccount`·`TestRunDepsWithAccountCooldown`은 사용량 경로에 맞게 고치고, 모델 미지원 경로는 그대로 통과한다.
2. **`quota-poll-credits`** (선행 `quota-skip`) — 17.39-4, 17.39-5. 완료 조건: `TestSkippedAccountPolledEveryTenMinutes`(건너뛰는 계정은 10분 뒤 조회, 그 전과 건너뛰는 계정이 없을 때는 조회 없음, 조회가 99를 주면 다음 요청이 그 대상으로 감), `TestConsoleProviderCredits`(POST 검증·파일 쓰기·`/api/settings`의 `credits`·체크박스와 `건너뜀`·`크레딧` 칩 자산).

두 Task 모두 gate exit 0. 변경 허용 경로: `core/codex/**`, `core/claude/**`, `core/store/**`, `cmd/theora/**`, `core/policy/**`(§3.1 상한을 측정값으로 올릴 때만), `docs/core/DESIGN.md`(위에 적은 절과 §3.1 측정값, §17.39. §3.2는 `credits.json` 예외 문장만).

- 운영 확인(Goal 뒤 운영 세션): Fable 주간이 100%인 동안 reviewer 목록을 `[fable, opus]`로 두고 opus로 가는지, `provider quota skip` INFO와 10분 조회를 본다. Codex·xAI의 실제 한도 429를 처음 만나면 원문(토큰 제외)을 이 절의 관측에 적는다.

### 17.40 계정 이메일·플랜·구독 만료를 세 provider 모두 보인다

**사용자 요청 (2026-10-10).** Provider 계정 상세는 Codex만 정보가 많다 (Codex id_token에는 이메일·플랜·구독 기간이 있고 Claude·xAI 자격 파일에는 없다). Claude·xAI의 구독 정보도 찾아 보이고, 만료일은 시작일로부터 매월(30~31일)로 계산한다.

**출처 (2026-10-10, 운영 자격으로 읽기 GET 한 번씩).**
- Claude: `GET https://api.anthropic.com/api/oauth/profile` (Bearer, `anthropic-beta: oauth-2025-04-20`, 자격 파일의 claude-cli `User-Agent`) → `account.email`, `organization.{organization_type: claude_max, rate_limit_tier: default_claude_max_5x, subscription_status: active, subscription_created_at}`. 만료·갱신일 필드는 없다 (`/api/oauth/account/settings`·`/api/claude_cli/bootstrap`에도 없음).
- xAI: `GET https://cli-chat-proxy.grok.com/v1/user?include=subscription` (Bearer; grok CLI `subscription_check`가 쓰는 경로) → `email`, `subscriptionTier: GrokPro`. 시작·만료일이 없다. `/v1/billing`의 `billingPeriodStart/End`는 주간 한도·월 종량 청구 기간이라 구독 기간이 아니다.
- Codex: 지금처럼 id_token의 `chatgpt_plan_type`·`chatgpt_subscription_active_until`.

**동작 (`cmd/theora/console_profile.go`).**
- `refreshProfiles`는 설정 읽기(`consoleSettings`)에서만 돈다. Claude·xAI 계정마다 자격 파일 mtime이 마지막 답보다 새롭거나(로그인, 엔진의 토큰 갱신) 답이 24시간보다 오래됐을 때만 위 주소를 한 번 묻는다 (timeout 10초). 답은 `.theora/data/account-profiles.json`(0600, temp+rename)에 key별로 둔다. 실패하면 이전 필드를 두고 `error`·시각만 바꿔, 24시간이 지나도 다음 자격 변경까지 다시 묻지 않는다. 새로고침은 프로세스 안에서 한 번에 하나(`profileMu`)이고 조회는 설정 요청의 context를 따라 취소된다 (UI 재시작의 5초 종료 안에 끝나도록). 캐시 쓰기가 실패하면 임시 파일을 지우고 이전 파일을 그대로 둔다. 콘솔은 토큰을 갱신하지 않는다 (결정 9).
- `consoleAccount`는 캐시만 읽는다 (한도 목록 등 다른 경로는 네트워크를 타지 않는다). 행에 `plan`·`subscription_status`를 더하고, 이름은 자격 파일 이메일이 없으면 프로필 이메일이다. Claude `plan`은 `rate_limit_tier`에서 `default_claude_`를 뗀 말(`Max 5x`), 없으면 `organization_type`에서 `claude_`를 뗀 말이다. `subscription_until`은 Codex는 id_token 값, Claude는 `monthlyRenewal(subscription_created_at, now)` — 시작일의 다음 매월 같은 날(그 달에 그 날짜가 없으면 말일) 중 지금 뒤의 첫 날이다. xAI는 비운다.
- 화면: 상세 칸에 `플랜 <plan> · <status>` 줄, `구독 만료` 줄은 값이 있는 계정 모두 (Codex 외에는 ` (시작일 기준 매월)`을 붙인다). account id가 비면 앞의 ` · `를 그리지 않는다.
- 예산: §3.1 `cmd/theora` 상한을 측정값 6,940으로 올린다.

완료 조건: `TestAccountProfileRefresh`(httptest: Claude 요청의 Bearer·beta·User-Agent, 두 provider 한 번씩, 자격 파일이 그대로면 다시 묻지 않고 mtime이 바뀌면 다시 묻는다, 실패한 답은 하루가 지나도 다시 묻지 않는다, 취소된 context는 묻지 않는다, `/api/settings` 행의 이름·`plan`·`subscription_status`·`subscription_until`, 캐시 파일 생성), `TestAccountProfileFailureKeepsFields`, `TestMonthlyRenewal`(23일 시작, 말일 시작의 2월·3월, 잘못된 날짜), `TestMain`이 테스트의 조회 주소를 닫힌 포트로 바꾼다, `checkAccountRowAssets`의 새 문자열. 변경 허용 경로: `cmd/theora/console_profile*.go`, `cmd/theora/console_accounts.go`, `cmd/theora/console_settings.go`, `cmd/theora/console_api.go`·`cmd/theora/telegram_settings.go`(`consoleSettings`에 요청 context를 넘기는 호출부만 — 조회 취소용), `cmd/theora/console/views.js`, `cmd/theora/console*_test.go`, `core/policy/*_test.go`(상한만), `docs/core/DESIGN.md`.

### 17.41 git 프로세스를 줄인다 (검증한 저장소를 branch만 바꿔 다시 쓴다)

**관측 (2026-10-10, 74741009, `go test ./core/engine -count=1`, 16코어 Windows).** engine 테스트 패키지 하나가 `core/gitops`를 거쳐 git을 28,204번 띄운다 (`executeCommand`에 커밋하지 않은 카운터를 넣어 셌다. 호출처별 표는 `.theora/evidence/git-spawns-20261010/git-calls-by-site.txt`). Defender가 검사하는 TMP에서는 테스트 동안 16코어가 99%였고 그중 MsMpEng가 약 4코어였다. 검사 제외 TMP와 #548의 병렬화 뒤에도 패키지 시간(151초)은 프로세스 수에 따라 간다. 운영 engine도 같은 경로로 git을 띄운다.
- `gitops.Open`이 1,846번이다 (production engine 1,395, 테스트 fixture 450, `TestReleaseRestartRedoes`의 직접 호출 1). Open은 git을 다섯 번 띄운다: `--version`, `rev-parse --is-bare-repository`, `rev-parse --show-toplevel`, `check-ref-format`, `Head`. engine은 시작 때 검증된 같은 저장소를 branch만 바꿔 쓰려고 단계마다 Open을 부른다 (12곳: `capture_sync.go`, `conflict.go` 셋, `conflict_entry.go`, `conflict_markers.go`, `head_sync.go`, `inherit.go` 둘, `merge_continue.go`, `restart.go`, `restart_stages.go`). `restart.go`는 branch가 있는지 확인하려고 Open을 부른다.
- `check-ref-format`은 Open 밖에서도 768번이다 (`AddWorktree` 392, `Upstream` 254, `Push` 59, `Fetch` 34, `PushCommit` 29). 대부분 같은 이름을 다시 검사한다.
- 고르지 않은 것: 충돌 표식 검사(§17.32-1)의 staged 읽기를 `cat-file --batch` 하나로 묶기 — 지금은 파일마다 `worktree list`·`ls-files`·`cat-file -s`·`cat-file blob` 넷(364파일에 `cat-file` 728번)이고 묶으면 검사마다 `ls-files`·`cat-file --batch-check`·`cat-file --batch` 셋이 되지만, 검사 한 번에 파일이 평균 0.9개(364/406)라 줄어드는 것은 약 250번(1% 미만)이다. `worktree list`(3,263번)는 소유 worktree 확인이라 결과를 기억하지 않는다 (등록은 다른 단계가 바꾼다). `FileAt`(2,430번)의 commit별 기억은 gate·교훈 파일을 라운드마다 다른 commit에서 읽어 적중이 불확실하므로 측정 뒤로 미룬다.

**결정.**
1. **ref 이름 기억.** `gitops.Repo`에 `refs *refNames`(`sync.Mutex`와 `map[string]bool`)를 두고 `Open`이 만든다. `check-ref-format refs/heads/<branch>`를 부르는 모든 곳(`Open`, `AddWorktree`, `Upstream`, `Push`, `PushCommit`, `Fetch`)은 새 `(*Repo).checkRef(ctx, branch)`를 거친다. 통과한 이름은 다시 묻지 않고, 실패한 이름은 기억하지 않는다 (다음 호출이 다시 묻고 같은 오류를 낸다). 같은 `Repo`에서 나온 복사본은 같은 `refs`를 쓴다. 패키지 전역 변수가 아니다 (§3.2).
2. **`(*Repo).WithBranch(ctx, branch) (*Repo, error)`.** 같은 경로·`refs`에 branch만 바꾼 새 `Repo`를 돌려준다. `checkRef`와 `Head`(그 branch의 commit이 있는가)만 검사하고 오류 문구는 Open의 같은 검사와 같다. 저장소 검사(git 버전, bare, toplevel, `.git` 디렉터리, 경로 길이)는 원본을 연 Open이 이미 했다. 원본의 branch는 바뀌지 않는다.
3. **engine은 저장소를 한 번 연다.** `Engine`에 `opened *gitops.Repo`와 그것만 지키는 `repoMu sync.Mutex`를 두고, 새 `e.repo(ctx, branch)`가 처음 부를 때 `gitops.Open(ctx, e.deps.ProjectPath, e.deps.Branch)`을 한 번 해 둔 뒤 `opened.WithBranch(ctx, branch)`를 돌려준다. Open이 실패하면 두지 않고 다음 호출이 다시 연다. 위 12곳의 `gitops.Open(ctx, e.deps.ProjectPath, <branch>)`는 `e.repo(ctx, <branch>)`로 바꾼다 (branch가 없을 때의 오류와 `restart.go`의 확인은 `Head`가 그대로 한다). `Deps.Git`과 그 interface는 바꾸지 않는다. `cmd/theora`의 Open 세 곳은 프로세스당 한 번이라 그대로다. `repoMu`는 `e.mu`와 따로이고 `e.repo`는 `e.mu`를 잡지 않는다 (이미 `e.mu`를 쥔 호출 경로 — 예: `Tick → resetTasks → restartAttempt → checkRestartTree` — 는 지금처럼 쥔 채 부른다).

결과로 engine의 Open 자리마다 git은 다섯에서 하나(`Head`. 처음 보는 branch 이름이면 둘)가 된다. 기대 감소는 약 6,000번(21%)이다.

**측정.** Goal 뒤 운영 세션이 같은 카운터(커밋하지 않음)로 engine 테스트의 git 수와 `go test ./core/engine -count=1` 시간을 검사 제외 TMP(`I:\theora-tmp`)에서 재고 이 절에 적는다. 기준은 74741009의 28,204번·151초다.

**측정 결과 (2026-10-10, 60c25010, TMP는 Defender 검사 제외인 `.theora\tmp`로 옮김).** engine 테스트의 git 수는 28,204 → 24,909번(−11.7%)이다 (호출처별 표 `.theora/evidence/git-spawns-20261010/git-calls-by-site-60c25010.txt`). `gitops.Open`은 1,846 → 898번이다: engine의 Open은 `Engine`마다 한 번(446)인데 테스트는 fixture마다 `Engine`을 새로 만들므로 fixture 자신의 Open(451)과 함께 fixture당 두 번이 남는다. 운영 engine은 프로세스당 한 번이라 단계마다 git 다섯이 하나가 된다. `check-ref-format`은 2,614 → 1,735번이다 (`refs`는 `Repo`별이고 fixture마다 새 `Repo`·새 branch 이름이다). 시간은 엔진이 쉬는 동안 74741009와 60c25010을 번갈아 두 번씩 재서 179·302초 대 163·149초였다. 302초는 다른 작업이 겹친 이상치로 본다. 나머지 차이(약 10%)는 git 수 감소와 맞지만 같은 commit의 회차 간 편차(151~179초)와 크기가 비슷해 시간 효과는 확정하지 않는다.

**후속: `Deps.Git`의 Repo를 그대로 쓴다 (2026-10-10, Goal `p2-git-spawns-2`).** engine에 넘어오는 `Deps.Git`은 이미 같은 저장소·branch로 검증한 `*gitops.Repo`다. 운영은 `cmd/theora/run.go`가 `gitops.Open(cfg.Project.Path, cfg.Project.Branch)`의 결과를 넘기고, 테스트 fixture는 `gitops.Open(dir, "main")`의 `f.git`을 넘긴다. 그런데 `e.repo`는 이것을 쓰지 않고 `gitops.Open`을 한 번 더 한다. 그래서 테스트에서 446번 × git 다섯 = 약 2,200번이 중복이다.
- **결정.** `e.repo`가 `opened`를 처음 정할 때 `e.deps.Git`이 `*gitops.Repo`이면 그 값을 `opened`로 쓰고 `gitops.Open`을 부르지 않는다. 아니면(테스트의 `pushGit` 같은 wrapper나 다른 구현) 지금처럼 `gitops.Open(ctx, e.deps.ProjectPath, e.deps.Branch)`을 한다. `Deps.Git`과 `ProjectPath`는 같은 저장소라는 전제는 지금도 같다 (두 호출자 모두 같은 경로로 연다). `Deps`에 새 필드를 두는 안은 `cmd/theora`·fixture까지 바꿔야 해서 고르지 않는다. 형 확인은 `e.repo` 한 곳뿐이다.
- **완료 조건.** `TestEngineUsesDepsRepository`(`core/engine`: `Deps.Git`이 `*gitops.Repo`면 `e.repo` 뒤 `opened`가 그 포인터와 같다. `Deps.Git`이 wrapper면 `opened`는 새로 연 Repo이고 wrapper 안의 Repo와 다르다. 두 경우 모두 돌려준 Repo의 `Head`가 요청한 branch의 commit이다). 기존 `TestEngineReusesRepository`와 `core/engine`·`core/gitops` 테스트는 고치지 않고 통과하고 gate exit 0. 변경 허용 경로: `core/engine/repo.go`, `core/engine/repo_test.go`, `docs/core/DESIGN.md`(§17.41의 측정 결과 줄만).
- **측정.** Goal 뒤 운영 세션이 같은 카운터로 engine 테스트의 git 수를 다시 세어 이 절에 적는다. 기대는 약 22,700번(24,909 − 약 2,200)이다.

**완료 조건.** `TestCheckRefRemembersValidNames`(`core/gitops` 내부 테스트: 유효한 이름은 `checkRef` 뒤 `refs`에 있고, `bad..name`은 오류이며 `refs`에 없다, `WithBranch` 복사본은 같은 `refs`를 가리킨다), `TestWithBranch`(같은 경로, 새 branch의 `Head`가 그 branch의 commit, 없는 branch와 잘못된 이름은 오류, 원본의 `Head`는 그대로), `TestEngineReusesRepository`(`core/engine`: `e.repo`를 두 branch로 두 번 부르면 `opened`는 처음 것 그대로이고 돌려준 두 Repo의 `Head`가 각 branch의 commit, 없는 branch는 오류이며 `opened`는 남는다). 기존 `core/gitops`·`core/engine` 테스트는 고치지 않고 통과하고 gate exit 0. 변경 허용 경로: `core/gitops/repo.go`, `core/gitops/push.go`, `core/gitops/release.go`, `core/gitops/worktree.go`, `core/gitops/*_test.go`(새 테스트), `core/engine/types.go`(필드 둘), 새 `core/engine/repo.go`·`core/engine/repo_test.go`, 위 12곳이 있는 `core/engine` 파일들(Open 호출의 교체와 그로 인해 쓰지 않게 된 `gitops` import 정리만), `core/policy/**`(§3.1 상한만), `docs/core/DESIGN.md`(§17.41, §3.1의 측정한 상한 변경만). §3.1 상한을 넘으면 쪼개지 않고 같은 PR에서 측정값으로 올린다.

### 17.42 Jev API 키를 설정 화면에서 넣는다

**사용자 요청 (2026-10-10).** Jev(§17.35)의 API 키를 Telegram 봇 토큰처럼 설정 화면에서 넣는다. 지금은 `typesafe-auth.json`을 사람이 직접 써야 한다.

**동작.**
- **화면.** 설정 `Provider 계정` 탭의 provider 그룹들 아래에 카드 `Jev (TypeSafe)`: `type="password"`·`autocomplete="off"` 입력 `API 키`와 `확인` 버튼. `확인`은 입력을 비운 뒤 `POST /judge/key {"key": "<key>"}`를 보내고, 성공하면 설정을 다시 읽는다. 안내 문구·켜기·끄기·키 삭제·상태 줄·콘솔 링크는 §17.44이 정한다.
- **`POST /judge/key`.** 다른 쓰기 경로와 같은 JSON 본문 검사(모르는 필드 400)를 거친다. 키는 1~1,024바이트의 출력 가능한 ASCII(공백 제외)여야 하며 아니면 400 "API 키 형식 오류"이고 요청을 보내지 않는다. 확인은 `GET https://api.typesafe.ai/v1/models`(Bearer, 10초 제한, 리다이렉트를 따라가지 않음) 한 번이다 (2026-10-10 실측: API 키로 200을 주는 유일한 읽기 경로, §17.35-3). 연결 실패는 502 "TypeSafe 연결 실패", 200이 아니면 400 "TypeSafe 키 확인 실패 (HTTP <code>)"이며 파일을 쓰지 않는다. 200이면 `writeConfigJSON`(0600 temp+rename, provider 계정 파일과 같은 쓰기)으로 `typesafe-auth.json` `{"api_key": "<key>"}`를 쓰고 `{}`를 돌려준다. `judge.url`(다른 서버)이 있어도 확인은 TypeSafe로 한다 (키는 TypeSafe 키다).
- **비밀.** 키는 응답·오류 문자열·log·`/api/settings`에 없다. `/api/settings`의 `judge`는 `{"key": <typesafe-auth.json의 api_key가 비어 있지 않음>, "enabled": <judge.json 토글>, "url": <TypeSafe 콘솔 주소>}`뿐이다 (§17.44). 파일 읽기는 엔진의 판정(`runJudge`)과 같은 `readJudgeKey`를 쓴다.
- **적용 시점.** §17.44: 엔진이 판정 호출마다 키를 읽으므로 저장한 키는 실행 중인 엔진의 다음 판정부터 쓴다.
- 예산: §3.1 `cmd/theora` 상한을 측정값 7,296로 올린다.

완료 조건: `TestConsoleJudgeKey`(httptest: 설정 전 `key` 거짓(`enabled`는 §17.44부터 기본 참), 형식 오류 본문 다섯이 400이고 요청을 보내지 않음, 틀린 키는 400 `HTTP 401`, 302 응답은 따라가지 않고 400 `HTTP 302`이며 둘 다 파일 없음, 맞는 키는 200과 0600 파일·`readJudgeKey` 값·`key` 참, 연결 실패 502, 응답·설정에 키 없음, views.js·console.js의 카드·동작 문자열), 기존 `runJudge` 테스트. 변경 허용 경로: `cmd/theora/console_judge*.go`, `cmd/theora/console*_test.go`(설정 다시 읽기 줄을 고정한 기존 문자열만), `cmd/theora/judge.go`, `cmd/theora/console_write.go`, `cmd/theora/console_settings.go`, `cmd/theora/console/views.js`, `cmd/theora/console/console.js`, `core/policy/*_test.go`(상한만), `docs/core/DESIGN.md`.

### 17.43 engine 분할 1단계: briefer와 release 문안을 패키지로 뺀다

**관측 (2026-10-10, 91f74e99).** `core/engine` production은 52파일 8,277 logical lines로 §3.1 패키지 상한(8,277)과 같고, 테스트는 90파일 15,595 logical lines(테스트 함수 302개)다. 상한은 Phase 1의 3,000에서 여러 번 측정값으로 올랐다. "쪼개지 말고 상한을 올린다"는 결정은 상한을 조금 넘을 때 내린 것이고 지금은 그 두 배를 넘으므로 분할을 다시 한다. 목적은 구조와 agent의 읽기 비용(§12)이며 gate 시간이 아니다 (gate 시간은 #548·§17.41·#553이 따로 다뤘다). `core/` 아래 패키지는 정확히 10개(agent, claude, codex, config, engine, gate, gitops, graph, policy, store)라 새 패키지는 같은 PR에서 §3.1 패키지 수를 올려야 한다. 분할은 단계로 나눈다 (사용자 결정).

`*Engine` 메서드가 없는 파일과 briefer 파일을 파일 단위 식별자 참조(go/types)로 확인했다. "engine 의존"은 그 파일이 쓰는 같은 패키지의 다른 파일 식별자다.

| 파일 | 줄 | `*Engine` 메서드 | engine 의존 | 판정 |
| --- | ---: | ---: | --- | --- |
| `brief_log.go` | 141 | 0 | `briefCut` | briefer로 |
| `brief_reads.go` | 128 | 0 | `briefActions`가 `*Engine`을 쥐고 `deps.Store`·`Wake`만 쓴다 | briefer로 (Store와 `Wake` 함수를 받는다) |
| `brief_task.go` | 49 | 0 | `deps.Store` | briefer로 |
| `brief_packet.go` | 125 | 3 | `deps.Store`·`deps.Clock`·`state`/`stateMu`·`ref`·`TaskHandedOver` | 얇은 `briefPacket`만 남기고 briefer로 |
| `brief.go` | 115 | 4 | `closeStage`·`agentSpec`·`pauseAuth`·`maestroJob`·`canStart` | engine에 남는다 (run 수명) |
| `release_text.go` | 160 | 0 | `gateText`(`stages.go`) 하나 | release로 (`gateText`는 gate로) |
| `conversation_events.go` | 90 | 0 | 없음 | 남긴다: engine 안의 소비자가 restart·inherit·answer뿐이라 2단계에서 그 묶음과 같이 옮긴다 (`cmd/theora`도 `CompactRequests`·`RunRequestEvents`를 쓴다) |
| `declarations.go` | 69 | 0 | 없음 | 남긴다: 소비자가 `relevant*.go`의 `*Engine` 메서드뿐이고 69줄로 패키지를 만들면 읽기 비용이 는다 |
| `maestro_actions.go` | 66 | 0 | 구조체가 `*Engine`을 쥐고 `e.mu`·`deps.Store`·`Wake`를 쓴다 | 2단계 |
| `maestro_packet.go` | 174 | 4 | `readPatch`·`deps.Store`·`deps.Logger`·`ref` | 2단계 (메서드 없는 파일이 아니다) |
| `restart_order.go` | 181 | 0 | `conflictContinue`·`succeededCandidate`·`mergeContinue`·`providerFailure`·`attemptRunResult`·`fixTrigger`·`integrationGate` | 2단계 |
| `types.go` | 216 | 0 | `Engine`·`Deps`·`Clock`을 정의한다 | engine에 남는다 |

밖에서 쓰는 식별자: `cmd/theora`는 `engine.BriefEventSummary`(`console_log_summary.go`)와 `engine.TaskHandedOver`(`console_snapshot.go`·`telegram_notices.go`), `engine.CompactRequests`(`events.go`)·`engine.RunRequestEvents`(`output.go`), 테스트에서 `engine.RunRequests`를 쓴다. briefer 파일의 core import는 `brief_log.go`의 `codex`(`codex.Response`)와 `store`, `brief_log_test.go`의 `gate`(`gate.CommandResult`)와 `store`, 나머지의 `graph`·`store`다. release 문안 식별자는 engine 안(`release.go`·`release_input.go`·`release_run.go`)과 `release_text_test.go`만 쓴다. `gateText`는 `stages.go`·`reset.go`·`release_text.go`가, `gateOutputLimit`은 그 밖에 `inherit.go`(`attemptNotice`)가 쓰고, 테스트는 `gate_feedback_test.go`·`history_test.go`가 쓴다.

**결정.** 두 Task로 패키지 둘을 만든다. 동작은 바뀌지 않는다: 같은 입력에서 packet·도구 응답·PR 본문·코멘트·fix Goal 문자열은 바이트 단위로 지금과 같다.

1. **`core/briefer` (Task `briefer-package`).** `brief_log.go`·`brief_reads.go`·`brief_task.go`·`brief_packet.go`의 내용을 `core/briefer/log.go`·`reads.go`·`task.go`·`packet.go`로 옮긴다. 수출하는 것:
   - `EventSummary(event store.Event) (string, string)` (지금의 `BriefEventSummary`).
   - `Actions struct { Ctx context.Context; Store *store.Store; ID int64; Wake func() }`와 메서드 `Task`·`Log`·`Usage`·`Tell`. `agent.BriefActions`(agent가 정의한 interface)를 구조로 만족한다. `Tell`은 새로 기록했을 때만 `Wake`를 부른다 (지금의 `e.Wake()`).
   - `PacketInput struct { Briefing store.Briefing; Now time.Time; State string; HandedOver func(context.Context, graph.Task) (bool, error) }`와 `Packet(ctx context.Context, s *store.Store, in PacketInput) (string, error)`. `State`는 `run.state` 줄에 그대로 쓰는 JSON이고, `HandedOver`는 Inbox의 escalate·limit 알림을 보일지 정할 때 지금의 `TaskHandedOver` 자리에서 부른다.
   - 나머지(`briefTaskRef`·JSON·자르기·`taskView`·status·task 행·Inbox)는 수출하지 않는다. 시각은 `in.Now`만 쓰고 `time.Now`를 부르지 않는다. goroutine·패키지 전역 상태가 없다.

   engine에 남는 것: `brief.go`의 `startBrief`·`collectBrief`·`runBrief`·`resetBrief`·`briefRef`와 같은 서명의 `(e *Engine) briefPacket(ctx, b store.Briefing) (string, error)`. 이 메서드는 `e.deps.Clock.Now()`를 읽고, `e.stateMu`를 쥔 채 `e.state`를 JSON으로 만든 뒤 놓고, `HandedOver`에 `TaskHandedOver(ctx, e.deps.Store, task)`를 넘겨 `briefer.Packet`을 부른다. `runBrief`는 `spec.Brief = briefer.Actions{Ctx: ctx, Store: e.deps.Store, ID: b.ID, Wake: e.Wake}`다. `TaskHandedOver`·`MaestroBlockingRun`은 `maestro.go`에 그대로 둔다 (maestro가 쓰고 2단계 대상이다). `cmd/theora/console_log_summary.go`는 `briefer.EventSummary`를 쓴다.

2. **`core/release` (Task `release-text-package`, 1 뒤).** `release_text.go`를 `core/release/text.go`로 옮기고 이름에서 패키지 이름을 뺀다: `ReleaseGoal`→`Goal`, `ReleaseInput`→`Input`, `BuildReleasePacket`→`Packet`, `BuildReleasePRBody`→`PRBody`, `BuildReleaseComment`→`Comment`, `BuildReleaseFixGoal`→`FixGoal`. 수출하지 않는 함수(`releaseExcerpt` 등)는 수출하지 않은 채 둔다. engine의 `release.go`·`release_input.go`·`release_run.go`는 `release.` 이름을 쓴다 (패키지 이름을 가리는 지역 변수 `release`가 있으면 그 이름만 바꾼다). 2단계에서 release run이 이 패키지로 온다.

   `gateText`는 gate 출력을 64 KiB로 자르는 문자열이라 `core/gate/text.go`로 옮긴다: `const TextLimit = 64 << 10`, `type Text struct`(지금의 `buf`·`total`), `(*Text).Add(part string)`(지금의 `write`), `(*Text).String() string`(지금의 `string`). 자르는 위치와 `\n[truncated N bytes]` 표식은 같다. `stages.go`·`reset.go`·`core/release`가 `gate.Text`를, `inherit.go`의 `attemptNotice`가 `gate.TextLimit`을 쓴다 (그 함수의 매개변수 `gate`가 패키지 이름을 가리므로 매개변수 이름만 바꾼다).

3. **import 방향 (§2.2, `core/policy`).** Task 1 뒤 `cmd/theora → … , briefer`, `engine → … , briefer`, `briefer → codex, gate, graph, store` (`codex`는 `EventSummary`의 `codex.Response`, `gate`는 옮기는 `log_test.go`의 `gate.CommandResult`. policy는 테스트 파일의 import도 검사한다). Task 2 뒤 `engine → … , release`, `release → agent, gate, graph, store`. 역방향(`briefer`·`release` → `engine`)과 `cmd/theora → release`는 금지다. §3.2의 `time.Now`·`time.Sleep` 금지와 §3.4-6 검사는 `core/briefer`·`core/release`에도 적용한다 (engine에서 옮긴 코드다).

4. **예산 (§3.1, `core/policy`).** 패키지 수는 Task 1에서 11, Task 2에서 12. 각 Task는 `core/<pkg>` 하나의 상한을 분할 뒤 가장 큰 패키지(engine)의 측정값으로 **내리고**(분할로 줄인 몫이 다음 기능에 말없이 다시 쓰이지 않게. 다음 기능은 지금처럼 측정값으로 올린다), `core/**` 합계 상한은 측정값으로 고친다 (파일 머리·import 줄만큼 늘 수 있으며 Task 시작 시점 base 측정값+60을 넘으면 그 Task가 잘못 옮긴 것이다). 예상: engine Task 1 뒤 약 7,840, Task 2 뒤 약 7,640.

**Task 1 분할 뒤 측정.** `core/engine` production 7,891 logical lines, `core/briefer` 447, `core/**` 합계 19,723, 패키지 수 11. 이전 상한: 패키지 8,321, 합계 19,707, 패키지 수 10 (§17.44 포함 base).

**Task 2 분할 뒤 측정.** `core/engine` production 7,692 logical lines, `core/release` 160, `core/gate` 326, `core/**` 합계 19,732, 패키지 수 12. 이전 상한: 패키지 7,891, 합계 19,723, 패키지 수 11. Task 시작 시점 base 합계 19,723 대비 +9 (허용 증가 기준 19,723+60=19,783 이하).

**완료 조건.**
- Task 1: `TestPacketWithoutEngine`(`core/briefer`: `t.TempDir()`의 `store.Open`에 Goal 하나·Task 하나를 넣고 고정 `Now`·`State` `{"x":1}`·호출 수를 세는 `HandedOver`로 `Packet`을 부르면 `# Briefing`·`Now: <Now의 RFC3339 UTC>`·`run.state: {"x":1}`·그 Task 행·`# Finish`가 있다), `TestActionsTellWakesOnce`(같은 store에서 `StartRun`으로 run이 하나 있는 Task에 같은 `ID`로 `Tell` 두 번: 첫 응답 `전달했습니다`·두 번째 `이미 전달됨`, `Wake`는 한 번, 예약 briefing Task를 가리키는 ref는 오류이고 `Wake`를 부르지 않는다), `brief_log_test.go`를 옮긴 `core/briefer/log_test.go`(테스트 함수 이름 그대로), `TestPolicyImports`에 추가한 사례(`engine_briefer`·`command_briefer`·`briefer_codex` 허용, `briefer_engine` 금지).
- Task 2: `release_text_test.go`를 옮긴 `core/release/text_test.go`(테스트 함수 이름 그대로), `TestGateTextBound`를 옮긴 `core/gate/text_test.go`, `TestPolicyImports`에 추가한 사례(`engine_release` 허용, `release_engine`·`command_release` 금지).
- 두 Task 모두: 옮기지 않은 기존 테스트는 옮긴 식별자의 참조만 바꾸고(`briefActions{ctx: c, e: f.e, id: n}` → `briefer.Actions{Ctx: c, Store: f.db, ID: n, Wake: f.e.Wake}`, `briefJSON` → `brief_test.go`의 테스트용 함수, `gateText`·`gateOutputLimit` → `gate.Text`·`gate.TextLimit`) 단언·시나리오는 바꾸지 않고 통과한다. `go run ./cmd/structurecheck -root .`에 hard finding이 없고 `theora gate` exit 0.

**변경 허용 경로.**
- Task 1: 새 `core/briefer/**`, `core/engine/brief.go`, 지우는 `core/engine/brief_log.go`·`brief_reads.go`·`brief_task.go`·`brief_packet.go`·`brief_log_test.go`, `core/engine/brief_packet_test.go`·`brief_retry_test.go`·`brief_test.go`(위 참조 교체만), `cmd/theora/console_log_summary.go`(import와 호출 한 줄), `core/policy/*_test.go`(방향·시계 대상·상한·패키지 수와 사례), `docs/core/DESIGN.md`(§2.1 디렉터리 블록에 새 패키지 한 줄과 패키지 수 문장, §2.2 방향 블록, §3.1 측정한 상한과 패키지 수, §3.2·§3.4-6의 시계 대상, 이 절에 측정값 기록만).
- Task 2: 새 `core/release/**`, 새 `core/gate/text.go`·`core/gate/text_test.go`, `core/engine/stages.go`·`reset.go`(`gateText` 제거·교체만), `core/engine/inherit.go`(`gateOutputLimit` 참조·import 교체와 `attemptNotice` 매개변수 이름만), `core/engine/release.go`·`release_input.go`·`release_run.go`(이름 교체만), 지우는 `core/engine/release_text.go`·`release_text_test.go`, `core/engine/gate_feedback_test.go`(`TestGateTextBound` 제거와 참조 교체만)·`history_test.go`(참조 교체만), `core/policy/*_test.go`, `docs/core/DESIGN.md`(Task 1과 같은 곳).

**나중 (별도 설계).** 2단계: scheduler가 부르는 묶음 — release run(`release.go`·`release_input.go`·`release_run.go`, 약 560줄), maestro(`maestro*.go`, 약 680줄), restart·inherit(`restart*.go`·`inherit*.go`와 `conversation_events.go`, 약 1,840줄) — 을 패키지로 옮긴다. 이들은 `attemptState`·`closeStage`·`deps`·`providerMu` 등 engine 내부를 쓰므로 새 경계에서 engine이 쓰는 쪽(소비자)이 interface를 정의해야 하며, 1단계 측정 뒤 따로 설계한다. 3단계(선택): fixture 기반 engine 테스트를 영역별 패키지로 나누려면 수출하는 테스트 fixture 패키지가 필요하고 그것도 패키지 한 칸을 쓴다.

### 17.44 Jev는 기본으로 켜고, 설정 화면에서 끄고 키를 지운다 (fail-open)

**사용자 요청 (2026-10-10).** Jev 켜기·끄기 토글을 넣고 기본은 켜짐이다. Jev가 꺼졌거나 키가 지워졌으면 fail-open으로 Jev 없이 진행하는 것이 옳다. 키 삭제와 TypeSafe 콘솔 링크를 넣는다.

**동작.**
- **기본값.** `theora.json`에 `judge`가 없으면 `{"provider": "typesafe", "model": "jev-latest"}`로 켜져 있다 (`judgeSettings`. `Default()`·`init`은 여전히 쓰지 않는다). `judge`가 있으면 model·url·가격·월 상한을 덮어쓰는 용도다.
- **토글 `judge.json`.** `.theora/config/judge.json` `{"enabled": <bool>}` (0600, `writeConfigJSON`). `credits.json`처럼 실행 중 바로 적용되는 설정이라 `theora.json` 밖에 둔다 (§3.2). 파일이 없거나 읽을 수 없거나 `enabled`가 없으면 켜짐이다.
- **활성.** Jev는 토글이 켜져 있고 `typesafe-auth.json`의 `api_key`가 비어 있지 않거나 `judge.url`이 있을 때 활성이다 (`judgeActive`). 키가 있고 토글이 켜져 있는 것이 §13 외부 전송의 동의다.
- **엔진 (fail-open).** `theora run`은 키가 없어도 시작한다 (§17.35-3의 시작 검사와 exit 2를 없앤다). 엔진의 `Judge`는 판정 호출마다 토글과 키를 읽는 `liveJudge`이며 `Ready()`(= 활성)와 `Revision()`(키의 SHA-256 hex. 키 원문은 아님)을 낸다. engine은 판정마다 `judgeAdmit`에서 `judgeReady()`로 확인하고(curator는 finding마다 다시), `liveJudge`의 `Nouls`·`Choice`는 호출마다 키를 한 번만 읽어 그 값으로 활성 확인과 요청을 함께 하고(확인과 요청 사이에 키가 지워져 키 없이 보내는 일이 없다), 활성이 아니면 `engine.ErrJudgeOff`를 돌려준다. 활성이 아니면 판정 없이 진행한다: 관련 파일 섹션 없음(17.35-2), curator 후보 유형 없음(17.35-4). 이때 요청·`judge_usage` 행·WARN·관련 파일 note는 없다. curator 배치 도중 꺼지면 남은 finding은 후보 줄 없이 만든다. 토글·키 저장·키 삭제는 실행 중인 엔진의 다음 판정부터 적용된다 (재시작 없음).
- **401.** 실패한 요청의 오류는 그 요청에 쓴 키의 revision을 `KeyRevision()`으로 낸다 (`keyedJudgeError`, `errors.As`로 상태 코드도 그대로 읽힌다). engine은 401을 그 revision으로 멈추고, 오류가 revision을 내지 않으면 `judgeAdmit`이 돌려준 revision을 쓴다 (curator는 실패한 finding 요청의 revision). 401이 왔을 때 이미 키가 바뀌었으면(늦게 온 옛 키의 401) 멈추지 않고, 옛 키로 멈춰 있는 동안 현재 키의 401이 오면 멈춘 키를 현재 키로 바꾼다. 멈춘 판정은 `Revision()`이 달라지면(키를 새로 넣음) 다시 시작하고 `run.state`의 `judge_unauthorized`를 지운다 (INFO `judge restarted after key change`). 같은 키면 그 엔진 자식이 끝날 때까지 멈춰 있다 (§17.35-3). 멈춤·재시작과 `run.state` 쓰기는 `judgeMu`를 잡은 채(그 안에서 `stateMu`) 해서 순서가 뒤바뀌지 않는다.
- **화면.** `Jev (TypeSafe)` 카드(§17.42): 제목 옆 체크박스 `사용`(`data-judge-enabled`, `/api/settings`의 `judge.enabled`). 바꾸면 `POST /judge/enabled {"enabled": <bool>}`이고 실패하면 체크를 되돌린다. 안내 "판정 모델 API 키를 확인한 뒤 저장합니다. 켜기·끄기와 키 저장·삭제는 실행 중인 엔진에 바로 적용되며, 꺼져 있거나 키가 없으면 Jev 없이 진행합니다." `확인` 옆 `키 삭제`(키가 없으면 비활성) → `POST /judge/delete {}`: `typesafe-auth.json`을 지우고(없어도 200) 설정을 다시 읽는다. 상태 줄 `키 저장됨|없음 · TypeSafe 콘솔 →`. 링크는 `/api/settings`의 `judge.url`(`https://console.typesafe.ai`, 새 창, `noopener noreferrer`)이다 (정적 자원에는 URL을 넣지 않는다).
- **요청 검사.** 두 경로 모두 다른 쓰기 경로와 같은 JSON 검사를 거친다. `/judge/enabled`는 bool `enabled`가 꼭 있어야 하고(`null`도 400), `/judge/delete`는 필드 없는 object `{}`여야 하며 거부되면 키 파일은 그대로다. 아니면 400 "Jev 요청 형식 오류".
- **표시.** `theora usage`·콘솔 사용량·사이드바 `Jev` 줄은 Jev가 활성이거나 `judge_usage` 행이 있을 때 보인다 (이전: `judge` 설정 여부). 상태는 토글이 꺼져 있으면 `꺼짐`, 켜져 있는데 활성이 아니면 `키 없음`이고, 그 밖에는 §17.35-3대로(`정상`·`한도 도달`·`인증 오류 (HTTP 401)`)다.
- 예산: §3.1 상한을 측정값으로 올린다: `core/**` 19,707, `core/<pkg>` 8,321, `cmd/theora` 7,376.

완료 조건: `TestRunJudgeFailsOpen`(설정 없으면 typesafe·jev-latest, 키 파일 없음·빈 값·공백·형식 오류면 준비 아님이고 `Nouls`·`Choice`가 `ErrJudgeOff`, 키를 바꾸면 클라이언트 키와 `Revision`이 바로 바뀌고 `Revision`에 키가 없음, `judge.json` 꺼짐·빈 object·형식 오류·켜짐, `judge.url`이면 키 없이 준비), `TestRunStartsWithoutJudgeKey`(키 없이 자식 의존성이 만들어지고 판정은 준비 아님), `TestJudgeRestartsAfterKeyChange`(engine: 401 뒤 같은 revision은 요청 없음, revision이 바뀌면 다시 요청하고 `run.state`의 401을 지움, 준비 아님이면 요청·섹션 없음), `TestJudgeLateUnauthorizedAndMidCallOff`(요청 중 키가 바뀐 뒤 온 401은 멈추지 않음, 호출 안에서 꺼지면 요청·행·WARN 없음, admit 뒤 요청 전에 저장된 새 키의 401은 그 키를 멈춤), `TestJudgeStopMovesToCurrentKey`(키 a로 멈춘 뒤 현재 키 b의 401이면 b가 멈춘 키가 되어 다음 admit이 거부), `TestJudgeErrorCarriesKeyRevision`(cmd: 401 오류가 보낸 키의 revision과 상태 코드를 내고 키 원문은 없음), `TestCuratorJudgeOffMidBatch`(첫 finding 뒤 꺼지면 후보 줄 하나, 행의 요청 1, WARN 없음), `TestConsoleJudgeKey`(설정 기본 `enabled` 참·`url`, 토글 끄기·켜기, 형식 오류 다섯(`enabled` 없음·문자열·`null`, 삭제에 필드) 400과 키 유지, 키 삭제 두 번 200과 파일 없음, 카드·체크박스·삭제 버튼·링크·console.js 문자열), `TestUsageShowsJudgeRow`(사용 기록이 있을 때 `꺼짐`·`키 없음`). 변경 허용 경로: `cmd/theora/judge*.go`, `cmd/theora/console_judge*.go`, `cmd/theora/console_write.go`, `cmd/theora/console_settings.go`, `cmd/theora/run.go`, `cmd/theora/catalog_test.go`(`runJudge` 반환값만), `cmd/theora/console*_test.go`(설정 다시 읽기 줄을 고정한 기존 문자열만), `cmd/theora/console/views.js`, `cmd/theora/console/console.js`, `core/engine/judge_usage.go`, `core/engine/judge_live_test.go`, `core/engine/curator_judge_test.go`, `core/engine/types.go`, `core/engine/relevant.go`, `core/engine/curator_spec.go`, `core/policy/*_test.go`(상한만), `docs/core/DESIGN.md`.

### 17.45 engine 분할 2단계: release 흐름을 `core/release`로 옮긴다

**관측 (2026-10-10, 24e67965. §17.43 1단계는 G-71로 등록되어 아직 구현 전이다).** §17.43이 2단계 후보로 둔 세 묶음을 같은 go/types 파일 간 식별자 지도로 다시 쟀다 (`.theora/review/engine-split-2/engine-file-deps.txt`·`bundle-coupling.txt`). 묶음이 engine의 다른 파일에서 쓰는 식별자(밖으로)와 engine의 다른 파일이 묶음에서 쓰는 식별자(안으로):

| 묶음 | 물리 줄 | 밖으로 | 안으로 | 비고 |
| --- | ---: | ---: | ---: | --- |
| release (`release.go`·`release_input.go`·`release_run.go`) | 597 | 82 | 3 (`resetRelease`·`checkRelease`·`collectRelease`) | 밖으로 82 중 22는 1단계가 `core/release`로 옮기는 `release_text.go`의 것이라 1단계 뒤에는 패키지 import가 된다. 나머지 60 중 37은 `Deps` 필드와 `Git`·`Hosting`·`Clock` 메서드, `attemptState` 필드다 |
| maestro (`maestro*.go` 5개) | 749 | 43 | 9 | `maestroJob`을 `brief.go`·`curator.go`·`rebuild.go`·`release*.go`·`scheduler.go`·`types.go`가 쓴다 |
| restart·inherit (`restart*.go`·`inherit*.go`·`conversation_events.go`) | 1,994 | 87 | 20 | `attemptState` 필드 30개 이상을 쓰고, `writeNote`·`restartAttempt`·`treeHead`를 engine 전역이 쓴다 |

release가 가장 느슨하고 engine이 쓰는 입구가 셋뿐이라 2단계는 release다. 1단계가 `brief.go`를 engine에 남긴 것과 달리 이번에는 **흐름째** 옮긴다: 사용자 결정(2026-10-10)은 "줄 수 상한은 다시 정하더라도 구조를 제대로 가져간 뒤 정한다"이며, 2단계의 목적은 scheduler가 부르는 묶음과 engine 사이의 경계를 한 번 제대로 긋고 그 틀을 maestro에 다시 쓰는 것이다. restart·inherit는 `attemptState`와 한 몸이라 이 틀로 떨어지지 않는다 (아래 "나중").

**경계.** release가 engine에서 필요로 하는 것은 run 수명의 네 조각 — attempt 수준 run 열고 닫기(`stage`·`closeStage`), reviewer 실행(`agentSpec`), gate 자식 run(`gate`), 인증 멈춤·admission(`pauseAuth`·`canStart`) — 과 worktree 소유 규칙(`removeTaskTree`), `run.state` 쓰기(`statePush`)다. §3.2대로 **소비자인 release가 `Host` interface를 정의**하고 engine이 만족한다. import는 `engine → release` 한 방향이고, engine은 자기 어댑터를 값으로 넘긴다. goroutine과 job 슬롯(`e.release *maestroJob`)은 engine의 것으로 남는다: `rebuild.go`의 재기동 판정·`waitingRuns`, scheduler의 정지, 테스트 fixture가 그 슬롯을 직접 본다.

**결정 (Task `release-flow-package` 하나, G-71 뒤).** 동작은 바뀌지 않는다: 같은 입력에서 run 행(stage·round·commit·worktree), run 결과 JSON, `note`·`tool_call`·`tool_result` event payload와 순서, PR 제목·본문·코멘트·fix Goal, `run.state`의 `push_failed`·`auth_paused`, release 시작·건너뜀·재시도 판정은 지금과 같다.

1. **`core/release/host.go` — 소비자가 정의하는 interface.**
   - `Host interface { CanStart() bool; Gate(ctx context.Context, r *Run) (gate.Report, string, error); Review(ctx context.Context, r *Run, packet string) (agent.Review, store.Usage, error); Finish(ctx context.Context, r *Run, cause error) error; RemoveTree(ctx context.Context, path string) error; PushState(failed bool) }`.
   - `Git interface { Head; Upstream; Push; PushCommit; Fetch; MergeBase; RevList; IsAncestor; AddWorktree; DiffStat }` (engine `Git`의 같은 서명 10개), `Hosting interface { OpenPR; CreatePR; CommentPR; PRHead; ReadyPR; MergePR }` (engine `Hosting`과 같은 6개), `Clock interface { Now() time.Time; WithTimeout(context.Context, time.Duration) (context.Context, context.CancelFunc) }`. engine의 `Deps.Git`·`Deps.Hosting`·`Deps.Clock` 값이 구조로 만족한다. engine의 `Hosting`은 지우지 않는다 (`Deps.Hosting`의 타입이고 `cmd/theora/run.go`가 `var hosting engine.Hosting`으로 쓰며 `cmd/theora → release`는 금지다). `var _ Hosting = gitops.GitHub{}`는 release에도 둔다.

2. **`core/release/runner.go` — 지금의 `release.go`.**
   - `Runner struct { Store *store.Store; Git Git; Hosting Hosting; Clock Clock; Logger *slog.Logger; Host Host; ProjectPath, Branch, ReleaseBranch string; State *State }`. engine이 **호출마다** `e.deps`로 만드는 값이다 (테스트가 `New` 뒤에 `f.e.deps.Hosting`·`ReleaseBranch`를 바꾸므로 `Deps`를 복사해 두지 않는다). 상태는 `State`에만 있다.
   - `State struct { finishedGoals map[string]bool; pending, changed, startup bool; retried int64 }` (지금의 `Engine` 필드 `finishedGoals`·`releasePending`·`releaseChanged`·`releaseStartup`·`releaseRetried`. 수출하지 않는 필드다). `Engine`은 `releaseState release.State` 한 필드로 든다. 지금처럼 tick goroutine만 만진다.
   - `Path() string` (지금의 `releasePath`), `Reset(ctx) error` (지금의 `resetRelease`. 마지막 `removeTaskTree`는 `Host.RemoveTree(ctx, Path())`), `Next(ctx, busy bool) (Start, bool, error)` (지금의 `checkRelease`+`startRelease`에서 goroutine 시작 직전까지. `busy`는 `e.release != nil`이고 `canStart`는 지금 자리에서 `Host.CanStart()`로 부른다. 시작할 것이 없으면 `false`를, 있으면 `Target{Task graph.Task; Head string}`을 돌려준다. `releasePending`·`releaseChanged`·`releaseRetried`를 바꾸는 자리와 순서, "release skipped: no merged Task" INFO, `prior.Head == head && prior.FixLimit` 건너뜀은 그대로다), `Release(ctx, t Target, started func(runID int64)) error` (지금의 `runRelease`. 타입 `Run`과 겹치지 않게 메서드 이름은 `Release`다. `StartRun` 뒤 `started(a.runID)`를 부른다 — 지금 `j.mu`를 쥐고 `j.runID`에 쓰는 자리다).
   - `observeReleaseGoals`는 수출하지 않는 메서드로 그대로 옮긴다.

3. **`core/release/run.go`·`input.go` — 지금의 `release_run.go`·`release_input.go`.**
   - `Run struct { Task graph.Task; Round int; RunID int64; Worktree, Base, Candidate string; Result *Result; Usage store.Usage }`. release 안에서 `attemptState` 자리를 대신하며 `Host` 메서드의 인자다. `releaseResult` → `Result`(필드·JSON 태그 그대로), `releaseHeadBranch` → `const HeadBranch = "theora-release"`.
   - `Run`의 메서드로 옮기는 것 (몸체는 같고 `e.deps.X`·`a.Y`·`e.deps.Clock.Now()`를 `rn.X`·`r.Y`·`rn.Clock.Now()`로 바꾼다. `rn`은 `*Runner`, `r`은 `*Run`): `releaseSteps`·`releaseBase`·`releasePublish`·`releasePushCommit`·`releasePR`·`releaseFinish`·`releaseMerge`·`releaseRecords`·`releaseBody`·`noteReleaseStep`·`releaseInput`·`releasePrior`. 모두 수출하지 않는다 (`(rn *Runner) steps(ctx, r *Run, out *Result) error` 꼴). `e.statePush(err != nil)`은 `rn.Host.PushState(err != nil)`, `ref(task)`는 `graph.TaskRef{GoalID: task.GoalID, ID: task.ID}`.
   - `releaseGate`는 release에 남는 부분과 `Host.Gate`로 나뉜다: release가 `note "gate"`·`Host.RemoveTree(ctx, r.Worktree)`·`Git.AddWorktree(ctx, r.Worktree, "", r.Candidate)`를 한 뒤 `report, output, err := rn.Host.Gate(ctx, r)`를 부르고, `out.Gate`·`in.Gate`·`in.GateOutput`을 그 값으로 채운다. `releaseReview`는 `releasePrior`·`note "review"` 뒤 `review, usage, err := rn.Host.Review(ctx, r, Packet(*in))`이고 `r.Usage = usage`를 err 확인 **앞에서** 한다 (지금 `a.usage`가 err와 무관하게 쓰이는 것과 같다). `runRelease` 끝의 `pauseAuth`·`closeStage`·`removeTaskTree`는 `errors.Join(rn.Host.Finish(writeCtx, r, err), rn.Host.RemoveTree(writeCtx, r.Worktree))`이고 `ctx.Err() != nil`이면 `err`를 `Interrupted` `RunError`로 바꾸는 줄은 release에 남는다.

4. **engine에 남는 것 (`core/engine/release.go` 하나, 약 90줄).**
   - `func (e *Engine) releaser() *release.Runner { return &release.Runner{Store: e.deps.Store, Git: e.deps.Git, Hosting: e.deps.Hosting, Clock: e.deps.Clock, Logger: e.deps.Logger, Host: releaseHost{e}, ProjectPath: e.deps.ProjectPath, Branch: e.deps.Branch, ReleaseBranch: e.deps.ReleaseBranch, State: &e.releaseState} }`. `Deps.Hosting`이 nil이면 `Next`가 지금처럼 바로 `false`다 (`Runner.Hosting == nil || ReleaseBranch == ""`).
   - `resetRelease(ctx)` = `e.releaser().Reset(ctx)`. `checkRelease(ctx)`: `t, ok, err := e.releaser().Next(ctx, e.release != nil)`; `ok`면 지금의 goroutine 시작 코드 그대로 — `workCtx`·`maestroJob{cancel, done}`·`e.release = j`·`go func() { defer cancel(); j.done <- rn.Release(workCtx, t, func(id int64) { j.mu.Lock(); j.runID = id; j.mu.Unlock() }); e.Wake() }()` (`rn`은 goroutine 밖에서 만든 `Runner` 값. `Wake`는 engine에 남으므로 `Host`에 없다). `collectRelease`는 그대로다.
   - `type releaseHost struct{ e *Engine }`와 메서드: `CanStart` = `e.canStart()`. `Gate(ctx, r)` = `child := &attemptState{task: r.Task, round: r.Round, base: r.Base, candidate: r.Candidate, worktree: r.Worktree}`로 `e.stage(ctx, child, "gate", func() error { return e.gate(ctx, child, r.Worktree, r.Candidate, false) })`; err면 30초 `writeCtx`로 `closeStage(child, err)`하고 `failure(err) != graph.GateFailed`면 err를, 아니면 `Passed=false`로 보고를 돌려준다 (지금 `releaseGate`의 뒷부분 그대로. `child := *a` 복사가 아니라 필드를 옮겨 적는 것뿐이고 `openStage`·`gate`·`closeStage`가 읽는 나머지 필드 `syncHead`·`job`·`continuedFrom`·`headNote`·`outputOnly`·`afterAbort`는 release 부모에서도 영값이고 `result`·`usage`는 `openStage`가 비운다). `Review(ctx, r, packet)` = `a := &attemptState{task: r.Task, stage: "release", round: r.Round, base: r.Base, candidate: r.Candidate, worktree: r.Worktree, runID: r.RunID}`로 `spec := e.agentSpec(ctx, a, "reviewer"); spec.Packet = packet; result, err := agent.Run(ctx, spec)`; usage를 만들어 err와 함께 돌려주고, `result.Review == nil`이면 `NoSubmit` `RunError`다. `Finish(ctx, r, cause)` = 같은 꼴의 `attemptState`에 `result: r.Result, usage: r.Usage`를 더해, `failure(cause) == graph.ProviderRejected`면 `providerMu` 안에서 `pauseAuth(task, r.RunID, "release", cause)`를 하고 `closeStage(ctx, a, cause, "")`를 돌려준다. `RemoveTree(ctx, path)` = `e.removeTaskTree(ctx, path, "")`. `PushState` = `e.statePush`.
   - `types.go`: `finishedGoals`·`releasePending`·`releaseChanged`·`releaseStartup`·`releaseRetried` 다섯 필드를 지우고 `releaseState release.State`를 둔다. `release *maestroJob`은 그대로다.

5. **import 방향 (§2.2, `core/policy`).** `release → agent, gate, gitops, graph, store` (`gitops`는 `records`의 `gitops.CommandResult`와 `var _ Hosting = gitops.GitHub{}`). §3.2 "interface는 소비자가 정의한다"에 한 문장을 더한다: "분할한 흐름 패키지(`core/release`, 뒤의 maestro)가 engine에서 필요로 하는 `Host`는 그 패키지가 정의하고 engine이 어댑터로 만족한다. import는 `engine → <패키지>` 한 방향이다."

6. **예산 (§3.1).** 패키지 수 12 그대로. `core/<pkg>` 상한은 옮긴 뒤 engine 측정값으로 내리고(§17.43-4와 같은 이유), `core/**` 합계는 측정값으로 고친다 (interface 넷·`Run`·`State`·`releaseHost`·파일 머리만큼 늘 수 있다. §17.43 뒤 합계 +120을 넘으면 잘못 옮긴 것이다). 예상: engine 약 7,640 → 약 7,200. **패키지 수 상한의 규칙**(사용자 결정 2026-10-10): §2.1의 "10개 이하 … 새 패키지가 필요하면 이 문서를 먼저 고친다"는 Phase 1 규모의 숫자였다. 앞으로 패키지 수는 §3.1의 다른 상한과 같은 규칙이다 — 경계가 정당한(소비자 interface가 서고 역방향 import가 없는) 패키지는 설계 절에서 측정값으로 올린다. §2.1의 그 문장을 "패키지 수 상한은 §3.1에 있고, 새 패키지는 설계 절이 경계를 정한 뒤 올린다"로 고친다.

**분할 뒤 측정.** `core/engine` production 7,235 logical lines, `core/release` 747, `core/**` 합계 20,000, 패키지 수 12. 이전 상한: 패키지 7,705, 합계 19,883 (§17.47 교차 Goal 의존과 §17.43 Task 2 병합 뒤 통합 base). Task 시작 시점 합계 19,883 대비 +117 (19,883+120=20,003 이하). §17.43 Task 2 단독 측정 19,732와 통합 base의 차이는 +151이다.

**완료 조건.**
- `core/release/runner_test.go`(가짜 `Host`·`Git`·`Hosting`·`Clock`은 이 파일 안에 둔다. 테스트 전부 `store.Open(filepath.Join(t.TempDir(), "core.sqlite3"))`의 실제 store를 쓴다. `store.Open`은 디렉터리가 아니라 DB 파일 경로를 받는다):
  - `TestNextObservesEveryTick`: Goal 둘·Task 셋을 넣고, (a) `Hosting` nil이면 `Next`가 `false`이고 `State`도 바뀌지 않는다, (b) Task 하나가 done이 아니면 `false`, (c) (b) 뒤에 모두 done으로 바꾼 호출은(`finishedGoals`가 이미 있어 `grew`) `CanStart`가 거짓이어도 `pending`을 세우고 `false`, 다음 호출에서 `CanStart` 참·`busy` 거짓이면 `Target{Task: LatestMergedTask, Head: Git.Head}`를 한 번만 돌려주고 그 다음 호출은 `false`, (d) 마지막 release run이 `provider_unavailable`이면 `pending` 없이도 한 번 더 시작하고 같은 run으로는 두 번 시작하지 않는다, (e) `LatestMergedTask`가 없으면 `false`이고 INFO 한 줄, (f) `State` 영값에서 바로 모두 done이면 `finishedGoals`가 nil이라 `grew`가 아니고 `startup`도 아니라 시작하지 않는다 — 운영에서는 `Reset`이 `startup`을 세운다 (`Reset` 뒤 첫 호출은 시작한다).
  - `TestRunPassesAndMerges`: `Host.Gate`가 통과 보고와 출력 `"ok\n"`을, `Host.Review`가 verdict `pass`(agent 계약의 두 값은 `pass`·`changes_requested`다)를 주고 가짜 `Hosting`이 호출마다 record 하나를 돌려주며 `OpenPR`이 draft가 아닌 열린 PR 7을 찾으면 `Release`가 run 결과 `Result{PR: 7, URL, Head, Gate: "pass", Verdict: pass, MergedCommit}`를 `Host.Finish`에 넘기고(`cause` nil, `Usage`는 `Review`가 준 값), 그 run의 event는 `note push`·`tool_call`·`tool_result`(push)·`tool_call`·`tool_result`(fetch)·`tool_call`·`tool_result`(push commit)·`note gate`·`note pr`·`tool_call`·`tool_result`(OpenPR)·`note review`·`note comment`·`tool_call`·`tool_result`(CommentPR)·`note merge`·`tool_call`·`tool_result`(PRHead)·`tool_call`·`tool_result`(MergePR) 순서이며, `started`가 그 run id로 한 번, `Host.RemoveTree`가 `Worktree`로 두 번(gate 앞·끝) 불린다.
  - `TestRunGateFailOpensFixGoal`: `Host.Gate`가 통과하지 않은 보고를 주면 `Host.Review`는 불리지 않고 `Result.Gate`는 `fail`·`Verdict`는 nil, `fix-7-` Goal이 store에 하나 생기며 `FixGoal`이 그 id이고 `Hosting.MergePR`은 불리지 않는다. 같은 테스트에서 `fix-7-` Goal이 셋 있으면 `FixLimit` 참·새 Goal 없음.
  - `TestRunProviderRejectedReachesFinish`: `Host.Review`가 `provider_rejected` `RunError`를 주면 `Host.Finish`가 그 오류를 `cause`로 받고 `Usage`는 `Review`가 준 값이며 `RemoveTree`는 불린다 (인증 멈춤 자체는 engine `Finish`의 몫이라 engine 테스트 `TestReleaseProviderRejectedWaitsForAuth`가 그대로 본다).
- engine: `release_test.go`·`release_boundary_test.go`·`release_branch_test.go`·`release_step_test.go`·`rebuild_release_test.go`·`rebuild_boundary_test.go`·`fixture_test.go`는 단언·시나리오를 바꾸지 않고 통과한다. 바꾸는 참조는 `release_fixture_test.go`의 `releaseValue`(`release.Result`)와 `release_test.go`의 `f.e.releasePath()` 두 곳(`f.e.releaser().Path()`)뿐이다.
- `TestPolicyImports`에 `release_gitops`(허용) 사례. `go run ./cmd/structurecheck -root .`에 hard finding이 없고 `theora gate` exit 0.

**변경 허용 경로.** 새 `core/release/host.go`·`runner.go`·`run.go`·`input.go`·`runner_test.go`, `core/engine/release.go`(위 4항의 내용으로 교체), 지우는 `core/engine/release_input.go`·`release_run.go`, `core/engine/types.go`(필드 다섯 → `releaseState` 하나), `core/engine/release_fixture_test.go`·`release_test.go`(위 참조 교체만), `core/policy/*_test.go`(방향·상한과 사례), `docs/core/DESIGN.md`(§2.1의 `core/release` 설명 한 줄과 패키지 수 문장, §2.2 방향 블록, §3.1 측정한 상한, §3.2의 `Host` 문장, 이 절에 측정값 기록만).

**나중 (별도 설계).** maestro는 같은 틀로 간다: `maestroJob` 슬롯과 goroutine은 engine, 판정·packet·run은 `core/maestro`, maestro가 engine에서 필요로 하는 것(`agentSpec`·`closeStage`·`readPatch`·`stateRestart`·`e.mu` 아래의 Task 조작)은 maestro가 정의하는 `Host`다. 2단계 측정 뒤 설계한다. restart·inherit는 `attemptState` 자체를 수출 타입으로 바꾸지 않는 한 패키지로 떨어지지 않으며, 그것은 분할이 아니라 engine 재구성이라 §17.43의 3단계(테스트 분할)보다 뒤다.

### 17.46 설정 저장은 실행 중인 엔진의 다음 run부터 쓴다 (재시작 없음)

**사용자 요청 (2026-10-10).** "설정 변경은 엔진 재시작 없이 핫로드 가능하게." 지금 `theora run` 자식은 `theora.json`을 시작할 때 한 번 읽는다 (`cmd/theora/main.go`의 `config.Load` → `assembleRunDeps`의 `runRoles`·`engineLimits`). 콘솔 Role·모델 탭의 저장(§17.11-6 `SaveRoles`)은 파일만 바꾸므로 엔진을 정지·시작해야 적용되고, 정지는 열린 run을 `interrupted`로 닫아 gate·review를 처음부터 다시 돌린다 (§17.10 관측). §8의 "roles는 `theora run` 시작 시 읽으므로 모델을 바꾸면 재시작한다"가 지금 상태다.

**결정 (Task `settings-reload` 하나).** 자식이 tick마다 `theora.json`이 바뀌었는지 보고, 바뀌었으면 검증한 값을 바꿔 든다. **열린 run은 시작할 때 고른 값을 끝까지 쓰고, 그 뒤에 여는 run부터 새 값이다.** 자식 재시작·교체(§17.10)는 일어나지 않는다. 감지를 run 시작마다 하지 않고 tick에 두는 이유(사용자 확인 2026-10-10): 새 attempt·Maestro·release는 tick의 admission이 열고, 콘솔 저장은 엔진을 깨우므로(4) 저장 뒤 여는 run은 새 값을 쓴다. `max_parallel_tasks`·`tick_interval`·backoff는 run이 아니라 tick이 쓰는 값이다. 바뀌지 않은 tick의 비용은 몇 KB 파일 읽기와 sha256 하나이고, 네트워크 조회(catalog)는 내용이 바뀐 tick에만 있다.

1. **바꿔 드는 키와 적용 시점.**

   | 키 | 적용 시점 |
   | --- | --- |
   | `roles.*` (아래 babysitter 제외) | 다음에 여는 run(`agentSpec`)부터. 열린 run의 모델·fallback 목록은 그대로다. 이어 가는 run(§17.2·§17.16·§17.22)도 새 run이라 새 모델이며, 다른 모델로 대화를 잇는 것은 §17.15 자동 전환과 같다 (입력 상한은 새 모델의 `ContextTokens`, 넘으면 §7.5 축약. 작은 창으로 바꿔 축약이 실패하면 지금의 실패 경로다). `roles.curator`를 끄면 이미 등록한 교훈 Goal은 지금처럼 implementer로 돈다 |
   | `roles.babysitter` | 켜기는 **다음 implement run**부터 (watch callback은 implement run을 열 때 붙고, 열린 implement에는 붙지 않는다). 끄기와 모델 변경은 **다음 watch run**부터: callback이 머리에서 `settings()`를 한 번 읽어(snapshot) 그 babysitter가 꺼져 있으면 run을 열지 않고 `"", nil`을 돌려주고, 켜져 있으면 `openWatch` 뒤 spec도 **같은 snapshot**으로 만든다 (판정과 spec 사이에 바꿔 들어도 그 watch run은 판정 때의 모델이다) |
   | `limits.max_parallel_tasks` | 다음 admission (바꿔 든 그 tick 포함). 낮춰도 도는 Task는 멈추지 않는다 |
   | `limits.max_attempts`·`max_fix_rounds` | 그 판정을 하는 때 (진행 중 attempt의 다음 실패·fix round 판정부터) |
   | `limits.max_total_tokens`·`max_run_duration`·`no_progress_window`, `tools.run_timeout` | 다음에 여는 run의 `agent.Limits`, 그리고 implement를 다시 열기 전의 이월 확인(§17.2). 열린 run의 예산은 그대로다 |
   | `limits.tick_interval`·`provider_backoff_initial`·`provider_backoff_max` | 다음 대기·다음 backoff 계산 |
   | `tools.run_allow` | 다음에 여는 run의 spec부터, packet은 다음에 만드는 것(`taskPacket`: prepare와 §17.2 재진입)부터. 이어 가는 run(같은 attempt의 복원 §17.2·§17.16, 새 attempt의 대화 상속 §17.22 `bindTalk`)은 대화(`Prior`)에 옛 packet의 목록이 남고 실제 허용은 새 목록이다. **이 어긋남은 받아들인다**: 지금도 `run_allow`를 고치고 재시작한 뒤 이어 가면 `restartAttempt`가 `taskPacket`을 다시 불러 같은 상태가 되며, 좁힌 목록 밖의 호출은 `tool_denied: argv does not match run_allow` 결과로 모델이 안다. attempt마다 목록을 고정·복원하는 것은 이 절의 범위 밖이다 |
   | `models.shown` | 콘솔만 읽는다 (§17.31. 지금도 실행에 영향이 없다) |

   **바꿔 들지 않는 키: `project.*`, `judge`.** 저장소 경로·브랜치·release 브랜치·역할 계약 경로는 `run.lock`·wake·저장소 검증(§17.41)·release 선행 검사와 묶여 있고, `judge`의 url·model은 시작 때 만든 `liveJudge`의 것이다 (켜기·끄기와 키는 이미 호출마다 읽는다, §17.44). 이 키가 시작 때와 다르면 WARN 한 줄(`settings change needs restart`, 키 이름)을 남기고 나머지는 바꿔 든다. 같은 파일로는 한 번만 남긴다 (2-a).

   **인증 멈춤은 바꾸지 않는다.** 역할을 바꿔도 `authPaused`는 지금처럼 자격 파일이 바뀔 때(`canStart`)나 재시작으로 풀린다. 역할 변경으로 멈춤을 푸는 것은 run마다 그 run이 쓴 역할을 들고 있어야 하고 (교체 전에 연 run의 늦은 거부가 새 설정을 다시 멈추지 않게), `fileProvider`의 계정 거부 상태(§17.15-3)도 함께 정해야 해서 이 절의 범위 밖이다 (나중). `pauseAuth`·`authRole`은 `settings()`의 지금 역할을 읽으므로, 교체 전에 연 run의 agent 판정 실패가 교체 뒤에 오면 새 역할의 provider로 멈추고 그 provider의 자격 파일 변경으로 풀린다. 드문 경우이고 멈춤 자체는 맞으므로 받아들인다.

2. **감지 (`cmd/theora`).** `core/config`에 `func Parse(path string, data []byte) (Config, error)`를 둔다 (지금 `Load`의 파일 읽기 뒤 몸체. `Load`는 읽고 `Parse`를 부른다. `path`는 `project.path` 기본값과 오류 문구에 쓰인다). `assembleRunDeps`가 `engine.Deps.Reload func(context.Context) (*engine.Settings, error)`를 채운다. 닫힌 상태는 마지막으로 읽은 파일 바이트의 sha256(§17.11-6 revision과 같은 값)과 시작 때의 `project`·`judge` 값이다. sha256의 초기값은 **빈 문자열**이다: 시작 때 `main.go`가 읽은 바이트는 `assembleRunDeps`에 오지 않으므로 첫 tick이 파일을 한 번 다시 읽어 검증한다 (시작과 첫 tick 사이에 저장된 내용도 이렇게 들어온다. 같은 내용이면 3의 비교에서 바뀐 묶음이 없어 로그도 없다). 호출마다:
   - (a) 파일을 **한 번** 읽는다. 읽지 못하면 오류 (sha256은 적지 않으므로 다음 tick에 다시 본다). 그 바이트의 sha256이 마지막과 같으면 `nil, nil`. 다르면 **먼저** 새 sha256을 마지막 값으로 적는다 — 같은 잘못된 파일로는 오류를 한 번만 돌려준다.
   - (b) 같은 바이트로 `config.Parse` 실패 → 오류. hash와 적용 값은 언제나 같은 파일 버전이다.
   - (c) `project`·`judge`가 시작 때와 다르면 1의 WARN.
   - (d) `runRoles` (catalog 조회와 `ContextTokens` 해석, 시작과 같은 함수) 실패 → 오류. 시작 검사 `checkRoleClients`는 부르지 않는다: 로그인·계정 상태는 run의 요청이 지금처럼 판정하고(인증 멈춤·계정 전환), 클라이언트를 얻지 못한 provider는 `runRoles`가 지금처럼 context 표로 해석한다 (`catalog unavailable` INFO). 그래서 계정이 거부된 상태여도 설정 적용은 막히지 않는다.
   - (e) `&engine.Settings{Roles: roles, Limits: engineLimits(cfg), RunAllow: cfg.Tools.RunAllow}`.

3. **바꿔 들기 (`core/engine`).**
   - `type Settings struct { Roles Roles; Limits Limits; RunAllow [][]string }`와 `Deps.Reload` (nil이면 감지하지 않는다. 테스트 기본값).
   - `Engine.settingsMu sync.Mutex`가 `New` 뒤의 `e.deps.Roles`·`e.deps.Limits`·`e.deps.RunAllow`를 지킨다. 읽기는 `func (e *Engine) settings() Settings` (mutex 아래 복사) 하나로 하고, production 코드의 이 세 필드 직접 읽기를 모두 바꾼다 (2026-10-10 측정 25줄·참조식 30개, `types.go`의 `New`·`validateDeps` 제외). 한 판정·한 spec 안에서는 한 번 읽은 값을 쓴다. 바꿔 들 때 slice는 통째로 바꾸고 제자리에서 고치지 않는다. 테스트가 `New` 뒤 run 전에 `f.e.deps.Limits`·`Roles`를 고치는 것(52줄)은 그대로 둔다 — `settings()`가 `e.deps`를 읽기 때문이다.
   - `Tick` 첫머리, `e.mu`를 잡기 **전에**, `ctx.Err()`가 nil이면 `Reload`를 부른다. catalog 조회 동안 `e.mu`를 쥐지 않으므로 Maestro Actions(§17.5)처럼 `e.mu`를 잡는 goroutine을 막지 않는다 (`Tick`은 `Run`에서 직렬이라 그 tick의 완료 수집·admission은 조회가 끝날 때까지 늦어진다. 조회는 파일이 바뀐 tick에만 있다). 오류 → WARN `settings reload rejected`(error), 지금 값 유지. 단 `ctx`가 취소되어 생긴 오류는 남기지 않는다 (종료 중). 값이 오면 Briefer 빈 값을 `New`처럼 Maestro로 채운 뒤(같은 함수로 뺀다) `validateLimits`와 `validateDeps`의 `ContextTokens` 검사를 통과해야 한다 (실패 → 같은 WARN, 지금 값 유지). 통과하면 mutex 아래 세 필드를 바꾸고 INFO `settings reloaded`(바뀐 묶음 `roles`·`limits`·`run_allow`)를 남긴다. 바뀐 묶음이 없으면 (공백·`models.shown`·`project`만 바뀜, 첫 tick의 같은 내용) 로그도 없다.
   - `agentSpec(ctx, a, role)`은 `settings()`를 한 번 읽어 `agentSpecWith(ctx, a, role, s Settings)`를 부른다 (몸체는 지금의 `agentSpec`이고 `e.deps`의 세 필드 대신 `s`를 읽는다). `watchCallback`의 반환 함수는 머리에서 `s := e.settings()`를 읽어 `s.Roles.Babysitter.Provider`가 비었으면 `"", nil`을 돌려주고, 아니면 `openWatch` 뒤 `e.agentSpecWith(ctx, w, "babysitter", s)`로 spec을 만든다 (1의 babysitter 행). 교차 실행을 재현하도록 `Engine`에 테스트만 채우는 훅 `afterWatchCheck func()`(nil이면 부르지 않음, `afterSelectedHead`와 같은 꼴)를 두고 판정 직후 부른다.
   - `taskPacket`·`agentSpec`의 `RunAllow`는 각각 그때의 `settings().RunAllow`다 (1의 `tools.run_allow` 행. 지금과 같은 자리에서 읽는 값만 바뀐다).

4. **콘솔.** `POST /settings/roles`가 저장에 성공하면 `connectWake`로 자식을 깨운다 (`/goal/add`와 같다. `tick_interval`을 기다리지 않는다). 409·400·500이면 깨우지 않는다. Role·모델 탭 머리 설명에 한 줄: `저장하면 실행 중인 엔진이 다음 run부터 씁니다. 진행 중인 run은 원래 모델로 끝납니다.` 거부(2의 오류)는 엔진 로그 WARN만 남긴다: 콘솔의 저장은 이미 같은 검사(창 크기 §17.34, 목록 선택 §17.31)를 하므로 거부는 손으로 고친 파일에서만 생긴다.

**바뀌는 문장.** 이 Task가 고친다: §8의 "roles는 `theora run` 시작 시 읽으므로 모델을 바꾸면 재시작한다" → "roles·limits·tools는 실행 중에도 다시 읽어 다음 run부터 쓴다 (§17.46)". §11의 `context_tokens` 문단 "`theora run` 시작 시" 뒤에 "(§17.46으로 다시 읽을 때도)"를 넣는다. §11 끝에 "`project`·`judge` 밖의 키는 저장하면 실행 중인 자식이 다음 tick에 바꿔 든다 (§17.46)." 한 줄.

**예산.** `core/engine` 약 +50 (`Settings`·mutex·읽기 함수·`Tick` 머리·검증·watch snapshot·`agentSpecWith`), `core/config` 약 +5 (`Parse`), `cmd/theora` 약 +40 (감지 closure·wake). §3.1 상한에 막히면 측정값으로 올리고 `core/policy`를 같은 PR에서 고친다 (사용자 규칙). §17.45 뒤 engine 상한은 내려간 측정값이 기준이다.

**순서.** engine을 건드리므로 열린 engine Goal(G-71 `p2-engine-split-1`, 그 뒤 `p2-engine-split-2`)이 끝난 뒤 등록한다. §17.45 뒤 release 흐름은 `core/release`의 `Runner`가 호출마다 `e.deps`에서 만드는데, 거기서 읽는 `ReleaseBranch` 등은 바꿔 들지 않는 값이고 reviewer 모델은 `Host.Review` → `agentSpec`이 `settings()`로 고른다.

**완료 조건.**
- `core/engine/settings_reload_test.go` (fixture, scripted provider):
  - `TestSettingsReloadNextRun`: `MaxParallelTasks` 1, implementer 모델 A로 Task 1의 implement run이 열려 provider 응답을 기다리는 동안 `Reload`가 implementer 모델 B와 `MaxParallelTasks` 2를 돌려주면, 그 tick에 Task 2가 시작되고 Task 2의 첫 `model_request`는 B, Task 1의 열린 run의 다음 `model_request`는 A다. INFO `settings reloaded`의 묶음은 `roles`·`limits`다. 다음 tick의 `Reload`가 `nil, nil`이면 로그가 없고, 같은 값의 `Settings`가 와도 로그가 없다.
  - `TestSettingsReloadRejected`: `Reload` 오류 → WARN `settings reload rejected`, `settings()` 그대로; `TickInterval` 0인 값 → WARN, 그대로; implementer `ContextTokens` 0인 값 → WARN, 그대로; 취소된 `ctx`의 오류 → WARN 없음.
  - `TestSettingsReloadBabysitter`: babysitter가 켜진 채 열린 implement run의 watch 트리거 전에 `Reload`가 babysitter를 끄면 watch run이 열리지 않는다; 꺼진 채 연 implement run 도중 켜면 그 run에는 watch run이 없고 다음 implement run에는 있다; `afterWatchCheck`에서 babysitter 모델을 A에서 B로 바꿔 들거나 끄면 그 watch run의 `model_request`는 A이고, 다음 watch 트리거는 B로 열리거나(바꾼 경우) 열리지 않는다(끈 경우).
  - `TestSettingsReloadRunAllow`: implement run이 목록 X로 열린 뒤 `Reload`가 목록 Y를 주면, 그 run의 spec은 X로 끝나고 같은 attempt의 다음 run(review) spec과 다음 attempt의 packet·spec은 Y다.
  - 기존 engine 테스트는 단언을 바꾸지 않고 통과한다.
- `core/config/parse_test.go`의 `TestParseMatchesLoad`: 같은 바이트로 `Parse`와 `Load`가 같은 `Config`를 돌려준다 (`project.path` 기본값 포함).
- `cmd/theora/settings_reload_test.go` (네트워크 없음, fake provider·`httptest`): 첫 호출은 시작과 같은 파일이어도 `Settings`를 돌려준다; 그다음 같은 파일 → `nil, nil`; `roles.implementer` 모델 변경 → 새 `Settings` (catalog 없는 fixture에서 context table로 `ContextTokens`); 잘못된 JSON → 오류 한 번, 같은 파일로 다시 부르면 `nil, nil`, 고친 파일 → `Settings`; `project.branch` 변경 → WARN 한 줄과 나머지 적용, 같은 파일로 다시 부르면 WARN 없음; 로그인하지 않은 provider의 역할 → 오류가 아니라 context table로 해석한 `Settings`; 읽기 사이 저장 — 테스트 훅으로 (a)의 읽기 직후 파일을 바꾸면 그 호출은 읽은 바이트의 값을, 다음 호출은 바뀐 파일의 값을 돌려준다.
- `TestConsoleRolesSaveWakes` (`cmd/theora/console_write_test.go`): `POST /settings/roles` 성공 → wake 리스너가 접속 하나를 받는다; revision 불일치 409 → 접속 없음.
- `go run ./cmd/structurecheck -root .`에 hard finding이 없고 `theora gate` exit 0.

**변경 허용 경로.** `core/engine/*.go` 중 production 파일(세 필드 읽기 교체, `Tick` 머리, watch snapshot·`agentSpecWith`·`afterWatchCheck`)과 새 `core/engine/settings.go`·`settings_reload_test.go`, `core/config/config.go`·새 `core/config/parse_test.go`, `cmd/theora/run.go`·`model_roles.go`·`console_write.go`·`console_write_test.go`·새 `cmd/theora/settings_reload.go`·`settings_reload_test.go`, `cmd/theora/console/views.js`(문구 한 줄), `core/policy/*_test.go`(상한), `docs/core/DESIGN.md`(§3.1 측정값, 위 바뀌는 문장, 이 절에 측정값 기록만).

**나중.** 역할 변경으로 인증 멈춤 풀기 (run별 역할 기록, 계정 거부 상태 정리). `project`·`judge` 바꿔 들기. 콘솔의 거부 표시.

**운영 확인 (Goal 뒤 운영 세션).** 교체 뒤 콘솔에서 implementer 모델을 바꾸고 엔진 로그에 `settings reloaded`가 뜨는지, 이미 열린 implement run은 원래 모델로, 그 뒤 run은 새 모델로 `model_request`가 남는지 실제 DB로 본다. 근거는 `.theora/evidence/`에 남긴다.

### 17.47 Goal 사이의 Task 의존 (`deps: ["<goal>/<task>"]`)

**관측 (2026-10-10, 54e0a309).** Task `deps`는 같은 Goal의 Task id만 가리킨다 (§10 검증 "deps는 같은 Goal의 Task", `graph.Edge{GoalID, From, To}`, `task_edges`의 FOREIGN KEY `(goal_id, from_task)`). Goal 사이의 순서를 정하는 수단은 없다: `touches` 겹침은 동시 실행만 막고(§4.5) 순서를 정하지 않으며, `Ready`는 의존 수 → Task id → Goal id 순이라(§4.2) 의존이 없는 새 Goal의 Task가 먼저 등록된 Goal의 의존 있는 Task보다 앞에 선다. 그래서 §17.45의 `p2-engine-split-2`(G-71 `p2-engine-split-1/release-text-package`가 만든 `core/release` 위에서만 성립)는 G-71이 끝날 때까지 등록을 미루고 있었고, engine 분할은 maestro·3단계(테스트 분할)로 서너 단계 더 이어진다. 사용자 결정(2026-10-10): 등록은 바로 하고 순서는 graph가 정한다. 의존이 없는 Goal은 병렬로, 있는 Goal은 순서대로 돈다. "engine을 건드리는 Goal은 하나씩 등록"하던 운영 규칙은 이 절로 대체한다.

**결정.** Task `deps` 항목에 `/`가 있으면 다른 Goal의 Task(`<goal>/<task>`, §4.1의 전역 참조)이고, 없으면 지금처럼 같은 Goal의 Task다. p2-goal-branch 5절로 교차 의존의 ready 조건을 대체한다: 다른 Goal의 Task에 의존하는 Task가 하나라도 있는 Goal은 선행 Goal들이 모두 landed가 될 때까지 Task를 하나도 ready로 만들지 않는다. Goal 안의 의존은 지금처럼 모든 선행 Task가 done이면 풀린다.

1. **형식과 검증 (`core/graph`).**
   - `Edge`에 `FromGoal`을 더한다: `Edge{GoalID, FromGoal, From, To}`. `GoalID`는 의존하는 Task(`To`)의 Goal이고 `FromGoal`은 선행 Task(`From`)의 Goal이다. 같은 Goal의 의존은 `FromGoal == GoalID`다. 빈 `FromGoal`은 어디서나(`Validate`·`Ready`·store의 INSERT) `GoalID`와 같은 뜻이다 — 이름 있는 필드로 edge를 만드는 기존 engine fixture(`fixture_test.go`)를 고치지 않기 위해서다. `ParseGoalSpec`은 언제나 채우므로, `core/graph`·`core/store` 테스트의 위치 리터럴 `Edge{"g", "a", "b"}`(필드 수)와 `ParseGoalSpec` 결과의 기대값(`FromGoal`)은 구현 Task가 보정한다. `ParseGoalSpec`이 `deps` 항목을 `/`로 한 번 나눠 두 조각이 모두 §4.1의 slug 형식이면 `FromGoal`·`From`에 넣고, 아니면 `deps_format`(path `$.tasks[i].deps[j]`)으로 거부한다. `<자기 Goal>/<task>`는 `deps_format`으로 거부한다 (같은 Goal의 의존은 짧은 형식 하나만 둔다. `goal update`의 "deps 변경 없음" 비교가 두 표기를 같은 edge로 보지 않아도 되게 한다).
   - `Validate(tasks, edges)`는 지금처럼 주어진 Task 집합 안에서 검사한다: `FromGoal == GoalID`인 edge는 지금처럼 `missing_dependency`·`self_dependency`·`duplicate_edge`·사이클을 보고, `FromGoal != GoalID`인 edge는 `To`만 집합에 있는지 보고 `From`은 보지 않는다 (store에 있다. 2항). 같은 `(FromGoal, From, To)`가 둘이면 `duplicate_edge`다.
   - `Ready(tasks, edges)`는 `states[taskKey{edge.FromGoal, edge.From}]`로 선행의 상태를 본다. 선행이 `tasks`에 없으면(등록 뒤 Goal이 사라질 길은 없으므로 예약 Goal뿐이다. 2항이 막는다) done이 아닌 것으로 본다. engine의 `graph(ctx)`(`scheduler.go`)는 이미 `Goals()`의 모든 Goal의 Task와 edge를 한 목록으로 모아 `Ready`에 넘긴다. 2항의 `Edges`가 양쪽을 돌려주면 교차 edge가 두 Goal의 조회에 한 번씩 나와 `counts`에 두 번 세이므로, `graph(ctx)`는 `edge.GoalID == goal.ID`인 edge만 합친다 (한 줄 필터. 교차 의존 하나와 같은 Goal 의존 하나는 같은 의존 수다). **정렬은 그대로** 의존 수 → Task id → Goal id이며 교차 의존도 의존 수에 센다. 교차 의존이 보장하는 것은 **ready 시점**(선행이 done이기 전에는 pending)이지 ready 사이의 우선순위가 아니다: 선행이 done이 된 뒤에는 그 Task가 다른 Goal의 ready Task와 같은 규칙으로 줄을 선다. Goal 사이에 우선순위를 주는 기능은 이 절에 없다 (필요하면 별도 설계).

2. **저장 (`core/store`).** `task_edges`에 `from_goal` 컬럼을 두고 선행 쪽 FOREIGN KEY를 `(from_goal, from_task)`로 바꾼다: `goal_id TEXT NOT NULL, from_goal TEXT NOT NULL, from_task TEXT NOT NULL, to_task TEXT NOT NULL, PRIMARY KEY (goal_id, from_goal, from_task, to_task), FOREIGN KEY (from_goal, from_task) REFERENCES tasks(goal_id, id), FOREIGN KEY (goal_id, to_task) REFERENCES tasks(goal_id, id)`. §5 schema 블록은 `TestSchemaMatchesDesign`이 `schema.sql`과 대조하므로 구현 Task가 `schema.sql`과 함께 고친다 (이 설계 PR은 §5의 예외 문단만 고친다). 테이블 수는 9 그대로다. 컬럼을 더하면서 FOREIGN KEY도 바뀌므로 `ALTER TABLE ADD COLUMN`으로는 안 되고, `runs`의 stage CHECK와 같은 **재구성**(§5 넷째 예외)이다: open 시 `PRAGMA table_info(task_edges)`에 `from_goal`이 없으면 `PRAGMA foreign_keys=OFF` → 트랜잭션(`task_edges_next` 생성, `INSERT INTO task_edges_next(goal_id,from_goal,from_task,to_task) SELECT goal_id,goal_id,from_task,to_task FROM task_edges`, `DROP TABLE task_edges`, `ALTER TABLE task_edges_next RENAME TO task_edges`) → `foreign_keys=ON`. 동시 open 충돌 뒤 다시 읽어 `from_goal`이 있으면 성공으로 본다. SQL은 `core/store`의 Go 문자열 상수다 (`runs_rebuild.go`와 같은 꼴).
   - `AddGoal`은 트랜잭션 안에서 `FromGoal != goal.ID`인 edge마다 선행 Task가 `tasks`에 있고 그 Goal이 `Goals()`가 돌려주는 Goal인지(예약 Goal `theora-briefer`·`theora-babysitter` 제외) 확인한다. 없으면 `*graph.SpecError{Rule: "missing_dependency", Path: "$.tasks[i].deps[j]", Detail: "<goal>/<task> is not registered"}`로 거부하고 부분 등록은 없다. `cmd/theora/tasks.go`의 `addGoal`은 지금 store 오류를 모두 exit 1로 보내므로, `updateGoal`처럼 `*graph.SpecError`면 exit 2로 바꾼다 (`POST /goal/add`·Maestro `add_goal`은 오류 문자열을 그대로 돌려준다). FOREIGN KEY는 그 뒤의 최종 방어다. **가리키는 Goal·Task는 등록돼 있어야 한다.** 근거: (a) Goal id는 사람이 적는 slug라 등록되지 않은 참조는 오타와 구별할 수 없고, 그런 Task는 이유 없이 영원히 pending이 된다. (b) 이 기능의 용도(앞 Goal이 끝나기 전에 뒤 Goal을 등록)에서 선행 Goal은 언제나 먼저 등록돼 있다. (c) `done`인 Task를 가리키는 것은 허용이며 그 edge는 바로 만족된다. `closed: ` reason으로 blocked인 Task를 가리키는 것도 허용이며, 그 Task가 `task retry`로 done이 되기 전까지 pending으로 남고 3항의 표시로 보인다.
   - **사이클.** Goal 경계를 넘는 사이클은 등록 순서로 배제된다: 교차 edge의 선행은 이미 등록된 Goal의 Task여야 하고(위), 등록된 Goal의 `deps`는 `goal update`·Maestro `update_goal`이 바꾸지 못하므로(§16.7-3, `deps_changed`) 교차 edge는 언제나 먼저 등록된 Goal에서 나중 Goal로만 향한다. 따라서 전체 DAG 탐색 없이 `AddGoal`의 "등록된 Goal만, 자기 Goal 제외" 두 검사가 교차 사이클 검증이다. Goal 안의 사이클은 지금처럼 `Validate`가 본다.
   - `dependenciesMissing`의 JOIN을 `t.goal_id=e.from_goal AND t.id=e.from_task`로 바꾼다. `ApplyTransition`의 pending·blocked 검사, `Retry`, `DependenciesDone`이 모두 이 한 함수를 쓰므로 `task retry`가 다른 Goal의 의존이 남았을 때 pending으로 돌아가는 것(§4.2)은 자동으로 성립한다.
   - `Edges(ctx, goalID)`는 `goal_id=? OR from_goal=?`로 **그 Goal이 의존하는 쪽과 의존받는 쪽을 모두** 돌려준다 (`ORDER BY goal_id,from_goal,from_task,to_task`). 호출자는 id만 비교하던 것을 `(Goal, id)` 쌍으로 비교하고(다른 Goal에 같은 Task id가 있을 수 있다), 여러 Goal의 결과를 합치는 곳(engine `graph`)은 `GoalID`가 그 Goal인 edge만 취한다. `AddGoal`·`goalUpdateEdges`의 쓰기·비교는 `goal_id=?`인 edge만 다룬다.

3. **읽는 곳.** 교차 의존의 표기는 어디서나 `<goal>/<task>`, 같은 Goal은 지금처럼 Task id다.
   - **packet** (`core/engine/stages.go`): `Dependencies`는 `edge.GoalID == a.task.GoalID && edge.To == a.task.ID`인 edge의 선행을 `TaskRef{FromGoal, From}`로 읽는다. 교차 의존의 `PacketDependency.Title`은 `<goal>/<task>: <title>`이다 (implementer가 다른 Goal의 결과임을 안다). `MergedCommit`은 그대로다.
   - **Maestro packet의 등록 Goal JSON** (`maestro_packet.go`): `Deps`에 교차 의존은 `<goal>/<task>`로 쓴다. Maestro의 `update_goal`은 같은 문자열을 돌려주므로 `deps_changed`에 걸리지 않는다.
   - **briefer의 Task 보기** (`brief_reads.go`, §17.43 1단계 뒤에는 `core/briefer/reads.go`): 선행·후행 목록에 다른 Goal의 Task는 `<goal>/<task>`로 적는다.
   - **콘솔** (`cmd/theora/console_snapshot.go`·`console_related.go`·`console/views.js`): Task 행의 `deps`(done 아닌 선행)·`before`·`after`에 다른 Goal의 Task는 `<goal>/<task>` 문자열이다. `views.js`의 pending 힌트("대기: …")는 `/`가 있으면 그 Goal·id로 Task를 찾아 `T-<n> <제목>` 라벨을 만들고, 못 찾으면 문자열 그대로 보인다. `/api/task`의 `related`는 다른 Goal의 Task도 `store.Task`로 읽어 같은 행 형식(`goal`·`id`·`seq`·`title`·`status`)으로 넣는다 (지금의 같은 Goal `byID` 지도 대신 edge마다 `Task` 조회). 콘솔 자산 변경은 `views.js`의 그 두 자리뿐이다.
   - **`theora status`** (`cmd/theora/output.go`): `pending` Task의 `BLOCKED_REASON` 칸에 `waits <선행>[, <선행>…]`을 쓴다 (done이 아닌 선행만. 같은 Goal은 Task id, 다른 Goal은 `<goal>/<task>`). 지금은 `-`다. blocked·ready·running·done 행은 그대로다.
   - **`goal close`**(§16.7-5)는 바뀌지 않는다: 닫은 Goal의 Task를 선행으로 둔 다른 Goal의 Task는 pending으로 남고 `waits`에 보인다. 그 Task를 진행시키려면 선행을 `task retry`로 다시 열거나, 뒤 Goal을 닫고 **새 Goal id로** `deps` 없이 다시 등록한다 (`CloseGoal`은 행을 지우지 않으므로 같은 id는 거부된다). Goal 상태(§4.2 파생값)와 release의 `finishedGoals` 판정(§17.9)은 바뀌지 않는다.
   - **Telegram·`theora log`**: 변경 없음.

4. **예산 (§3.1).** 새 패키지·테이블 없음. `core/**`·`cmd/theora/**` 상한은 구현 Task가 측정값으로 고친다 (예상: graph +25, store +70(재구성 40), engine +15, cmd/theora +50). **측정:** §17.43 Task 2 병합 뒤 `core/**` 19,883 (이전 통합 상한 19,732; 병합 전 측정 19,874), `core/engine` 7,705 (이전 통합 상한 7,692; 병합 전 측정 7,904), `cmd/theora/**` 7,438 (이전 7,376).

**완료 조건.**
- `core/graph`: `TestParseGoalSpecCrossGoalDeps`(`"other/t1"`은 `Edge{g, "other", "t1", "t2"}`, `"g/t1"`·`"a/b/c"`·`"/t1"`·`"other/"`는 `deps_format`에 path `$.tasks[i].deps[j]`, 같은 `other/t1` 둘은 `duplicate_edge`), `TestReadyWaitsForOtherGoal`(Goal B의 Task가 A/t1에 의존: A/t1이 ready면 B의 Task는 결과에 없고, done이면 있으며, 의존 수 정렬에 교차 edge가 센다 — 교차 선행 하나인 B/a와 같은 Goal 선행 하나인 B/z가 모두 만족되면 a가 앞이다. 선행이 `tasks`에 없으면 결과에 없다. 빈 `FromGoal`은 `GoalID`로 본다).
- `core/store`: `TestAddGoalRejectsUnregisteredDependency`(없는 Goal, 없는 Task, 예약 Goal `theora-briefer/brief` 세 경우 모두 `missing_dependency`에 path `$.tasks[0].deps[0]`, Goal·Task 행이 하나도 남지 않음), `TestCrossGoalEdgeRoundTrip`(A 등록 → B가 `a/t1`에 의존 → `Edges(ctx, "a")`와 `Edges(ctx, "b")`가 모두 그 edge를 `FromGoal "a"`로 돌려주고, `DependenciesDone(b/t2)`는 A/t1이 done이 된 뒤에만 참, `Retry(b/t2)`는 그 전에는 pending·뒤에는 ready, `UpdateGoal`이 같은 deps면 통과·빠뜨리면 `deps_changed`), `TestTaskEdgesRebuiltOnOldDB`(`from_goal` 없는 옛 schema DB에 같은 Goal edge 둘을 넣고 열면 `from_goal=goal_id`로 채워지고 FOREIGN KEY가 새 정의이며, 두 store가 동시에 열어도 둘 다 성공하고 행이 둘 그대로).
- `core/engine`: `TestSchedulerStartsAfterOtherGoalDone`(fixture로 Goal A·B 등록, B의 Task가 `a/t1`에 의존. 첫 tick에 A/t1만 시작하고 B는 pending; A/t1이 merge로 done이 된 다음 tick에 B의 Task가 ready→running이고 그 packet `Dependencies`가 `a/t1: <title>`과 merged commit을 담는다. `graph(ctx)`가 돌려주는 edge 목록에 그 교차 edge는 한 번만 있다). 기존 engine fixture의 `Edge` 리터럴은 고치지 않는다 (graph·store 테스트의 필드 수·기대값 보정은 허용).
- `cmd/theora`: `TestGoalAddUnregisteredDependencyExit2`(`goal add`가 없는 선행에 exit 2와 `missing_dependency`), `TestStatusShowsWaits`(pending 행의 `BLOCKED_REASON`이 `waits a/t1`, 같은 Goal 선행은 `waits t1`), `TestSnapshotCrossGoalDeps`(`/api/snapshot`의 Task 행 `deps`·`before`가 `a/t1`, `/api/task`의 `related`에 Goal A의 Task 행).
- `go run ./cmd/structurecheck -root .`에 hard finding이 없고 `theora gate` exit 0.

**변경 허용 경로.** `core/graph/model.go`·`spec.go`·`dag.go`·`ready.go`와 테스트, `core/store/schema.sql`·`tasks.go`·`goal_update.go`·`store.go`와 새 `edges_rebuild.go`, 테스트, `core/engine/scheduler.go`·`stages.go`·`maestro_packet.go`와 그 테스트(새 `cross_goal_test.go`), `core/briefer/reads.go`·`task.go`(taskView의 deps 계산만)와 그 테스트 (1단계 이동 뒤 경로 보완 — Maestro 결정), `cmd/theora/tasks.go`·`output.go`·`console_snapshot.go`·`console_related.go`·`console/views.js`와 테스트, `core/policy/*_test.go`(상한만), `docs/core/DESIGN.md`(§3.1 측정한 상한, §5 schema 블록의 `task_edges`, 이 절의 측정값 기록만. §4.2·§5 예외 문단·§10은 이 설계 PR이 고쳤다).

### 17.48 Goal 브랜치와 main 착륙 → `docs/design/p2-goal-branch.md`

설계는 [docs/design/p2-goal-branch.md](../design/p2-goal-branch.md)가 정본이다 (Goal `p2-goal-branch`). 요지: 통합 브랜치와 release run을 없애고, Goal마다 `main`에서 갈라진 `goal/<goal-id>` 브랜치에서 Task를 병합한 뒤 착륙 worker가 한 번에 하나씩 main과 동기화·gate·Goal review를 거쳐 Goal당 PR 하나로 병합한다. 교훈은 저장소 밖 `.theora/lessons/`로 옮긴다. **이 절부터 새 Goal의 설계는 DESIGN.md에 절을 더하지 않고 `docs/design/<goal-id>.md`에 쓴다** (절 번호 충돌과 이 파일의 크기 때문. 기존 규칙을 바꾸면 그 Goal이 해당 문장을 고친다).
