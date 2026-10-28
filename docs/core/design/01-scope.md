## 1. 범위

### 1.1 포함

- 단일 바이너리 `cmd/theora`가 CLI, 감독 부모·엔진 자식(§15), `127.0.0.1` 운영 콘솔(§18)을 제공한다. UI는 엔진과 별개 프로세스여서 엔진 정지·교체 중에도 조회와 조작을 할 수 있다.
- provider는 `codex`(ChatGPT 계정 Responses)·`claude`(Messages)·`xai`(Responses)·`coral`(Coral Bricks API 키 Responses)·`hive`(Hive API 키 Chat Completions)이다. 로그인·refresh는 외부 provider CLI 없이 직접 한다 (§8).
- 설정 역할은 implementer·reviewer·maestro·curator·retro·checker·librarian 일곱이며 설계 대화 계약(`roles/designer/`)은 별도로 유지한다. 별도 판정기 Jev를 쓴다. 역할별 권한·활성 조건은 §12에 둔다.
- Goal의 Task DAG에서 실행 가능한 Task를 선택하고 Task별 worktree에서 병렬 실행하되 통합은 직렬화한다. attempt·round·재시작 뒤 이어 가기·충돌 round와 프로젝트별 실행 선택은 §4, 기본 한도는 §11을 따른다.
- 홈 `~/.theora`의 엔진 프로세스 하나가 등록된 모든 프로젝트를 맡고 콘솔도 함께 본다. 프로젝트별 `engine.Engine`은 Store·Git·gate·worktree·병합을 따로 소유하고, provider·계정 상태·사용량 관측·설정 판본·동시 Task 한도·바이너리 교체는 호스트 하나가 소유한다. 프로젝트 등록·명령 경계는 §10, 화면은 §18을 따른다.

### 1.2 명시적 단순화

단순화는 결함이 아니라 상태·정책의 중복을 막는 경계다.

- 별도 checkpoint·정산 상태를 만들지 않는다. 재시작은 기존 runs·events·worktree로 잇고 불가능하면 reset한다 (§4). 진행 보존을 위해 또 하나의 상태 체계를 유지하지 않는다.
- 충돌 해소 전용 역할·자동 rebase는 없다. 텍스트 충돌은 같은 attempt의 충돌 round에서 implementer가 푼다 (§4). 구현과 충돌 해소의 책임을 같은 변경 소유자에 둔다.
- 중간 diff를 감시하는 LLM 방향 감독은 두지 않는다. 별도 모델이 중간 diff를 리뷰하면 비용이 들면서 reviewer finding·절차 규칙과 책임이 겹친다. 확정 결정·질문에 답하는 읽기 전용 자식 `advisor`는 reviewer 사슬을 쓰며 diff 감독이나 최종 독립 리뷰를 대신하지 않는다. 엔진 초기화가 Task 입력을 활성화한 뒤 확정 결정·비동기 질문과 그 답을 같은 영속 입력 경로로 연결한다 (§4.3-2·§5.3·§12.3-2). 절차 위반 둘은 엔진이 기계적으로 알린다 (§7). submit 시점의 원인 판정은 중간 diff의 방향 감독이 아니라 직전 리뷰 지적의 `fixed`만 다시 판단하며, 변경 전체의 독립 리뷰를 대신하지 않는다 (§4.3-2·§12.3-1).
- 전역 resource reservation·quota group은 없다. 동시 Task 수는 한도 하나로 제어하고, 계정 전환은 provider별 `accounts.json` 순서와 역할별 모델 목록 순서를 따른다 (§8·§11). 별도 자원 스케줄러를 만들지 않는다.
- 역할 context가 차면 compaction과 `read_output` 참조로 필요한 내용을 유지한다 (§7). 별도 검색·paging 서비스는 두지 않는다.
- 자격은 파일로 보관하고 토큰 refresh는 엔진 자식이 소유한다 (§8·§13). 같은 자격 파일의 자동 갱신은 프로세스 간 OS 파일 잠금으로 직렬화한다 (§8.1).
- 표 수 상한은 `theora.budget.json`의 `sqlite_tables`이고, 표 목록은 §5 schema다 (§3.1). 별도 Room·Lane·Plugin 수명 모델은 없다.

### 1.3 범위 밖

§12 밖의 역할(fixer·conductor 등), Design Room, 자가개선 Analyst, Plugin과 그 밖의 요구하지 않은 확장점은 두지 않는다. 운영 회고·교훈의 현행 범위는 §12를 따르며 새 실행 코어나 플러그인 체계로 넓히지 않는다.

등록 프로젝트별 실행은 지원하지만 프로젝트 사이 의존·숫자 우선순위·통합 실행 큐·자리 분배 규칙은 없다. 프로젝트 안의 우선순위는 다음 빈자리의 후보 순서에만 쓰고, 합친 빈자리는 먼저 시작하는 job이 얻는다. 실행 자료와 정책을 합친 별도 스케줄러를 만들지 않기 위해서다.

Windows 바이너리 서명·Defender 오탐 대응은 범위 밖이다. 다른 PC에는 빌드한 `theora.exe`를 복사해 실행하는 방식으로 홈 `~/.theora`에 설치한다. 미룬 기능이나 확장점을 spec 없이 구현하는 것은 유용해 보여도 범위 위반이다.
