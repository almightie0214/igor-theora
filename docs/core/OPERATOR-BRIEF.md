# 운영 브리프

사람은 Goal의 결과·범위·확인 방법을 정하고 필요한 답·지시·중단을 맡는다. 구현·재작업·검사·독립 검토·병합은 엔진이 맡는다. 등록이나 답 접수는 구현 완료가 아니다. 구조와 신뢰 경계는 [DESIGN](DESIGN.md)을 본다.

## 1. 시작 점검

대상 checkout에서 확인한다. 빌드는 [README](../../README.md), 명령·설정은 [DESIGN §10·§11](DESIGN.md#10-cli)을 따른다.

```text
theora project list
git status --short
git branch --show-current
theora status --all
```

- 프로젝트 경로와 `project.branch`를 확인한다. Theora는 Go·TS/JS·Python·Rust 등 임의의 Git 프로젝트를 한 호스트에서 관리한다. Task는 프로젝트별 worktree에서 실행되고 병합·upstream 게시도 프로젝트별로 직렬화된다. Theora 자체 통합 브랜치는 `main`이지만 사용자가 지정한 개발 브랜치·변경을 보존한다.
- `theora run`의 플래그 없는 냉기동은 선택을 비우고 기다린다. `theora start G-<n>` 또는 `theora start G-<n>/T-<m>`으로 시작한다. 미완료 선행도 함께 선택한다. `run --start`는 등록된 모든 프로젝트를 시작하므로 범위를 확인한다.
- 콘솔에서 필수 `implementer`·`reviewer`의 provider/model/effort를 각각 설정한다. 기본 모델은 없다. 역할 계약은 `implementer`, `reviewer`, `cause`, `advisor`, `designer`, `librarian` 6개이며, 독립 설정 슬롯은 구현·검토·선택적 사서다. 배경 슬롯은 `issue`, `wiki`, `goal_review` 3개다.
- 일반 설정은 `~/.theora/config/theora.json`, 프로젝트 `.theora/config/theora.json`은 `project` 블록만, 자격은 홈 `secrets/`에 둔다. 모르는 설정 키는 무시되고 경고되며 잘못된 값은 오류다. Goal JSON의 모르는 키는 거부한다.
- 개발 빌드의 직접 Go 의존은 `modernc.org/sqlite`, `golang.org/x/sys`, `github.com/modelcontextprotocol/go-sdk` 3개다. Engine 내부 소유권은 8개 상태 struct로 나뉘며, 개발 시 [잠금 순서](DESIGN.md#17-engine-상태와-잠금)를 따른다.

**업데이트·DB 버전 확인.** 현재 schema는 v5이고 내부 예약 seed는 `-1`(설계), `-3`(lane), `-5`(위키)다. 쓰기 Open(`theora run` 포함)과 `theora db migrate`는 v4 → v5를 자동 이관한다. 이후 버전도 registry에 등록된 순차 단계를 따른다. 먼저 WAL의 commit된 내용까지 백업하고, 모든 단계와 최신 schema 적용을 한 트랜잭션에서 실행한 뒤 FK·무결성을 검사한다. 실패하면 rollback하고 오류에 백업 경로를 남긴다. v4보다 오래된 DB와 바이너리보다 새로운 DB는 거부한다. 읽기 전용 조회는 이관하지 않고 `db migrate` 또는 새 바이너리를 안내한다.

바이너리 교체·복원 전에는 엔진 부모(Ctrl+C 또는 콘솔 엔진 중지)와 콘솔(`theora ui stop`)을 각각 종료하고 모든 DB 사용자의 종료를 확인한다. `theora stop`은 Task 선택 해제이므로 프로세스 종료 증거가 아니다. 프로젝트 `.theora/`, 홈 설정·자격과 사용 중 바이너리는 DB와 별도로 백업한다.

```text
theora db backup [--out <path>] [--home | --project <dir>]
theora db migrate [--home | --project <dir>]
theora db restore <backup-path> [--home | --project <dir>]
```

기본 대상은 현재 checkout의 `.theora/data/core.sqlite3`, `--home`은 `~/.theora/data/core.sqlite3`다. 프로젝트 설정 파일 없이도 실행되며 `--home`과 `--project`는 함께 쓸 수 없다. `backup`은 버전을 바꾸지 않으며 기본 이름은 `<db>.bak-v<version>-<UTC-timestamp>`다. 기존 출력은 덮어쓰지 않는다. `migrate`는 적용 단계·이전/현재 버전·백업 경로 또는 이미 최신임을 출력한다. DB가 없으면 최신 schema로 초기화한다.

`restore`는 백업의 `quick_check`·버전을 확인하고 교체 파일을 준비한 뒤, 기존 DB가 있으면 안전 백업을 만든다. 기존 WAL을 checkpoint하고 `-wal`·`-shm`을 정리한 뒤 원자적으로 교체한다. 손상된 백업은 live DB를 바꾸기 전에 거부한다. 복원된 DB는 백업의 버전을 유지한다. v4 복원 뒤 새 바이너리를 계속 쓰려면 `db migrate`로 다시 이관한다. 명령 종료 코드는 성공 0, 실행 오류 1, 인자 오류 2다. 버전 숫자만 임의 수정하지 않는다. 현재 표·열·인덱스 계약은 [DESIGN §5](DESIGN.md#5-저장)와 schema가 정본이다.

## 2. Goal 작성 체크리스트 (등록 전)

설계 대화는 checkout 안 `read_file`·`list_dir`·`search`, `goal_show`·`project_list`와 첨부로 조사한다. 임의 PC 쓰기·명령 실행은 없고 Claude CLI native tools도 비활성화한다. `save_draft`로 저장한 `D-<k>` 판본의 독립 설계 검토 PASS와 사람의 등록 요청을 구분한다. 로컬 Goal 카드가 정본이고 GitHub issue는 선택적 사본이다.

기존 Goal을 바꾸기 전 `theora goal show G-<n>`과 `theora goal show G-<n> --design`을 읽는다.

- **결과와 확인:** 사용자 결과·대상·확인 방법·제외 범위를 적는다. 초안·설계 검토·등록·실행·완료를 같은 성공으로 쓰지 않는다.
- **관련 Goal:** 다른 미완료 작업과 책임이 겹치면 먼저 사양을 정리한다.
- **Task와 의존:** 한 구현 실행에 맞는 크기로 나눈다. `deps`는 실제 소비 계약에만 두고 파일 겹침·서술 순서만으로 선행을 만들지 않는다.
- **경로:** `allowed`에 필요한 수정 경로를 모두 넣고 밖 경로를 섞지 않는다. 구현 중 추가 경로는 reviewer 승인이 필요하다. `touches`는 동시 실행 배제 선언이다.
- **전환:** 호환 분기·활성화 표식을 계획하지 않는다. 한 Task 또는 Goal 전체로 전환한다. DB 변경은 버전 상수·schema·순차 이관 단계와 백업·rollback·검증 테스트를 함께 계획한다.
- **검사:** spec에 “전체 검사는 gate가 한다”를 적는다. 엔진은 리뷰 전에 Task `checks`와 2a base/candidate 회귀 검사를 실행하고, 리뷰 PASS 뒤 프로젝트 gate를 실행한다. gate 파일이 없어도 Task checks는 돈다.
- **등록 전 검증:** 필수 argv를 `checks`에 넣고 현재 통합 브랜치에서 exit 0을 확인한다. `go test`는 `-timeout=0`을 명시한다. gate 정의가 있으면 `theora gate --all`을 실행한다. 실행 파일·정의 문제로 시작할 수 없는 검사는 먼저 고친다.
- **최종 안전망:** 구현 Task가 2개 이상이면 마지막 `goal_review`가 추가된다. 직접 PASS와 수정 경로 모두 정의된 전체 gate를 `--all` 의미로 실행한 뒤 완료된다. gate 정의 부재는 검사 생략이다.
- **도구 밖 확인:** 실제 IME·터치·보조기기·운영 관찰은 담당·환경·시점·증거를 등록 전에 정한다.
- **비용·성능:** 필요한 분할·비용 한도를 설정하고 새 반복 작업은 [성능 예산](DESIGN.md#16-성능-예산)에 맞춘다.

## 3. 사람이 하는 일

받은편지함·Task 상세·보드에서 **Goal 대화**를 열고 답할 Task·질문·필요·추천을 확인한다. 확정한 답을 보내고 Task 입력이 접수됐는지 본다. 알림을 숨기거나 추천을 읽은 것만으로 답하지 않는다.

- 결과·화면·권한·비용·환경 변경은 사람이 결정하고 브라우저 로그인·결제·비밀 입력도 사람이 한다.
- `theora task tell G-<n>/T-<m> "<지시>"`는 다음 구현 입력으로 전달된다. 진행 attempt를 끊거나 done·closed를 다시 열지 않는다.
- 답·tell은 stop을 해제하지 않는다. 계속하려면 명시적으로 start한다.

| 목적 | 명령·확인 |
| --- | --- |
| 정지 | `theora stop G-<n>` 또는 `theora stop G-<n>/T-<m>`. 인자 없는 stop은 프로젝트 자동시작도 끈다. status에서 정리 완료를 확인한다. |
| 재개 | `theora start G-<n>` 또는 `theora start G-<n>/T-<m>`. 출력은 요청 접수다. |
| 닫기 | 먼저 stop·run 종료 확인 뒤 `theora goal close G-<n> "<이유>"`. done은 유지하고 미완료 Task를 닫는다. 닫힘은 완료가 아니다. |
| 다시 열기 | `theora task reopen G-<n>/T-<m>` 뒤 필요하면 start한다. |
| 사양 변경 | 설계 대화에서 초안·검토·갱신 또는 `theora goal update <patch.json>`. 새 선행은 tell 대신 `add_deps`로 등록한다. |

단일 `T-<m>`·프로젝트 접두 `<PREFIX>-<n>` 참조도 사용할 수 있다. 다른 프로젝트 명령은 `--project "<경로>"`를 명시한다.

**검사 중 정지.** candidate checks의 `checkOptions`와 gate 모두 `RunIdleTimeout` + `Clock`으로 마지막 출력 이후의 무진전을 감시한다(`tools.run_idle_timeout`, 기본 30분). 총 실행시간 제한이 아니다. 사람이 stop하면 `stopped_check`와 중단 위치·출력·미완료 단위를 남기며, 재개한 구현자가 그 근거를 받는다. 중단은 통과가 아니다.

**Goal 한도 인계.** `limits.max_split_depth`는 Goal 전체의 적용된 분할 횟수를 세며, 도달하면 해당 Task를 멈춘다. `limits.goal_budget_usd`는 기록된 비용이 한도에 닿으면 Goal을 멈춘다. 두 값의 기본 0은 무제한이다. 받은편지함의 이유와 `usage`·사양을 읽고 한도·작업을 조정한 뒤 start한다. 비용은 미기록·진행 중 호출을 포함한 실시간 청구 상한이 아니다.

## 4. 사용 확인

- 콘솔 Goal 카드와 `theora status G-<n>`에서 마지막 Goal 검토 Task를 포함한 모든 Task의 `done`을 확인한다. 등록·설계 검토 PASS·닫힘을 완료로 세지 않는다.
- Task 상세의 `MERGED_COMMIT`과 통합 브랜치 upstream을 대조한다. 사용자 checkout 전진 실패와 upstream 게시 실패를 구분한다.
- `theora log G-<n>/T-<m>`·`theora usage G-<n>`과 실제 결과를 확인한다. 자격·토큰을 출력하지 않는다.
- 위키는 `librarian`의 비동기 작업이다. `docs/wiki/index.md`·`[[wikilink]]`와 `Wiki-Base`·`Wiki-Goals` trailers로 반영 범위를 확인하며 코드가 정본이다. Goal done과 위키 게시 완료는 별개다.
- Hybrid Code GraphRAG의 `graph_expanded`와 `Read`/`Edited`/`Unused`/`Missed`는 검색 사용 telemetry다. 분석 실패 시 그래프 확장이 생략될 수 있고 검색 점수가 관련성의 정답을 보장하지 않는다.
- 실제 환경의 새 판본으로 관찰하고 `.theora/evidence/G-<n>/`에 revision·환경·확인 항목·원문·남은 사람 일을 남긴다. **확인·실패·미확인**을 구분한다.
- **콘솔 화면:** 1440×900, 1024×768, 390×844 × 라이트·다크를 확인하고 [UI 디자인 표준](ui-design-standard.md)·[UI/UX 원칙](uiux-principles.md)을 적용한다. `uicheck`·`Judge.NoulsImages`는 스크린샷 판정 경로지만 현재 기본 질문의 실패 차단은 모두 꺼져 있다. 자동 점수를 실제 터치·IME·보조기기 검증으로 대체하지 않는다.
- [CI](../../.github/workflows/ci.yml)의 Go `-race` 대상·structurecheck·Web 검증 범위와 실제 실행 결과를 구분한다. [SWE-bench 하네스](../../benchmarks/swebench/)는 로컬 단위 검증과 준비 상태이며 실제 Docker + Provider 평가는 별도 미검증 단계다. 실행하지 않은 점수를 보고하지 않는다.

## 5. 보호할 경계

- Theora 파일 쓰기는 Task worktree 안으로 제한한다. 기본 `ReadDeny`는 `~/.theora/secrets/`, `~/.ssh`, `~/.aws`, `~/.gnupg`, `~/.codex`, `~/.claude`를 보호한다. `tools.outside_read_off: true`로 Task 도구의 밖 읽기 전체를 끈다. Designer는 설정과 관계없이 checkout 안만 읽는다.
- **OS sandbox가 아니다.** 명령·저장소 스크립트·외부 CLI는 사용자 OS 권한으로 실행된다. 파일 도구의 제한이 그 실행 내부까지 막는다고 가정하지 않는다. 신뢰하지 않는 저장소 실행의 격리는 별도 환경이 필요하다.
- 토큰·자격을 읽어 출력·전송하거나 대화·첨부·증거에 넣지 않는다. 브라우저 로그인·비밀 입력을 대행하지 않는다.
- 운영 DB·설정·events, 사용자 작업물·stash·worktree·salvage를 임의로 수정·삭제하지 않는다. 승인된 DB 업그레이드는 Store의 백업·순차 이관·검증 경로를 사용하며 버전 숫자 변경으로 우회하지 않는다.
- gate·독립 리뷰를 건너뛰어 통합하거나 통합 브랜치에 직접 commit·push하지 않는다. force push로 우회하지 않는다.
- 요청 접수·검사 생략을 구현 완료나 운영 검증 성공으로 보고하지 않는다.
