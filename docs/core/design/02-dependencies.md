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
core/agent/            tool 집합, 프롬프트 조립, 모델 루프, 예산·무진전 감시, 설계 채팅 턴의 MCP 클라이언트 세션.
core/engine/           스케줄러. attempt 수행, 단계 전이, merge 직렬화, 재기동 초기화.
core/briefer/          briefer의 읽기 tool·packet·로그 요약 (§17.43).
core/release/          release 흐름·packet·PR 본문·코멘트·fix Goal 문안 (§17.43·§17.45).
core/policy/           이 문서의 기계적 규칙을 검사하는 테스트와, 그 검사·콘솔이 함께 쓰는 예산 읽기·측정(`budget.go`)을 둔다 (§3.4).
roles/implementer/     구현 역할 계약 agent.md (§12).
roles/reviewer/        독립 리뷰 역할 계약 agent.md (§12).
roles/maestro/         읽기 전용 운영·조율 역할 계약 agent.md (§12, §17.5).
roles/curator/         theora.lessons.md 갱신 역할 계약 agent.md (§12, §17.35-4).
theora.gate.json       이 저장소의 merge gate (§16.6). merge 조건은 `theora gate` exit 0이다.
theora.lessons.md      과거 리뷰에서 반복된 실패 방식의 교훈. implementer instructions 끝에 붙는다 (§17.35-1).
```

패키지 수 상한은 §3.1에 있고, 새 패키지는 설계 절이 경계를 정한 뒤 올린다.

### 2.2 import 규칙 (policy 테스트가 강제)

- `core/**`와 `cmd/theora/**`가 import할 수 있는 것: Go 표준 라이브러리, `modernc.org/sqlite`, `golang.org/x/sys`, `github.com/modelcontextprotocol/go-sdk`(MIT·Apache-2.0, `core/agent`에서만), `core/**`. `internal/structurecheck`는 import하지 않고 이 저장소의 gate가 binary(`go run ./cmd/structurecheck`)로만 실행한다 (§16.6).
- `internal/**`, `web/**`, 그 밖의 서드파티 모듈은 금지다. 새 의존을 넣으려면 이 문서를 고친다.
- 콘솔 정적 JavaScript 예외 하나: elkjs 0.12.0의 수정하지 않은 `lib/elk.bundled.js`와 EPL-2.0 라이선스를 로컬 embed 자산으로 제공한다. 버전·원본·해시는 `docs/design/graph-compact.md` §2와 `cmd/theora/console/elk-license.txt`에 고정한다. npm 빌드 시스템·Go 모듈·CDN 런타임 요청·CSP 완화는 추가하지 않는다.
- `core/` 내부 허용 방향 (화살표 반대는 금지):

```text
cmd/theora → engine, config, store, graph, gitops, gate, codex, claude, briefer, policy
engine     → graph, store, gitops, gate, codex, agent, config, briefer, release
briefer    → codex, gate, graph, store
release    → agent, gate, gitops, graph, store
agent      → codex, gate   (gate는 `run` tool의 프로세스 실행에만 쓴다)
claude     → codex         (타입·오류·Options·Frames만)
store      → graph
config, graph, gitops, gate, codex, policy → (core 내부 import 없음)
```

- 기존 코드(`internal/**`)는 `git show legacy-core:<path>`로 읽는 참고 자료다. 복사한 함수에는 `// ported from legacy-core:<path>` 주석을 남긴다.

### 2.3 Phase 1 작업 브랜치

- 이 설계 PR은 `main`에 병합한다 (문서만).
- 이후 모든 Phase 1 PR은 `main`에서 만든 장기 브랜치 **`core/p1`** 을 base로 한다. Task 하나가 PR 하나다.
- **main의 기존 코어 수정은 2026-10-05부로 이미 중단됐다.** `core/p1` 진행 중 main에는 이 설계 PR 외의 커밋을 넣지 않는다. 현재 운영 중인 서버는 `legacy-core` 빌드를 계속 쓴다. 병행하면 `core/p1`→`main` 병합이 불가능해진다.
- `P1-T09`(실계정 수용) 완료 후 `core/p1`을 `main`에 non-force 병합한다.
- 폐기 전 main은 태그 `legacy-core`(= `1bc7bb63ab3637c171c07d96e9735d2a40cc8d5e`)로 고정한다.

