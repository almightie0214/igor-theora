## 2. 저장소 배치와 의존 규칙

### 2.1 디렉터리와 책임

| 경로 | 책임 |
| --- | --- |
| `cmd/theora/` | CLI·감독 부모·운영 콘솔(쓰기 포함)의 조립. 인증과 프로젝트 명령을 연결한다 (§10·§15·§18). |
| `cmd/affected/` | gate의 affected 패키지 선택기. 표준 라이브러리만 쓴다 (§6). |
| `cmd/gatetest/` | 선택된 Go 테스트 묶음 실행·진행 출력 (§6). |
| `cmd/structurecheck/`·`internal/structurecheck/` | Go 구조 검사 CLI와 구현. 제품 패키지가 import하지 않고 gate가 명령으로 실행한다. |
| `contracts.go` (루트 `theora` 패키지) | `AGENTS.md`·`roles/`를 담은 `Contracts embed.FS`. 소스 없는 배포의 계약 원본이며 `core/config`에서만 import한다 (§11·§12). |
| `core/config/` | 설정 로드·검증·기본값·부분 저장과 내장 계약 게시 (§11). |
| `core/lang/` | PC 전체의 홈 언어 파일과 Go·콘솔 공용 번역 표. 표준 라이브러리·embed만 쓰는 leaf 패키지 (§11.6·§18.4). |
| `core/graph/` | Goal·Task·edge 모델, DAG 검증, ready 계산, 순수 상태 전이. SQLite를 모른다 (§4). |
| `core/store/` | SQLite open·schema·쿼리. graph 타입을 저장한다 (§5). |
| `core/gitops/` | worktree·candidate commit·merge·통합 head 게시. upstream이 있으면 non-force push, 없으면 `refs/theora/*` CAS를 쓴다. Git은 git CLI, Goal issue 사본은 gh issue로 다룬다 (§9·§19). |
| `core/gate/` | 프로젝트 명령 실행·출력 캡처·프로세스 종료. 프로젝트 언어를 모른다 (§6). |
| `core/codex/` | 인증·refresh·OAuth 로그인·CLI 버전 조회·bearer 스트리밍·SSE·Responses 프로토콜(Codex·xAI)·Chat Completions 프로토콜, Jev 판정 클라이언트 (§8·§12). |
| `core/claude/` | Claude Messages 인코딩·디코딩 hook과 preset. codex.Client 위에서 동작한다 (§8). |
| `core/agent/` | tool·프롬프트·모델 루프·예산·무진전 감시·설계 채팅 턴의 MCP 클라이언트 세션 (§7). |
| `core/engine/` | 스케줄러·attempt·단계 전이·통합 직렬화·재기동 초기화 (§4). |
| `core/briefer/` | briefer packet·읽기 tool·로그 요약. engine에는 run 수명과 `briefPacket` 어댑터를 둔다 (§12). |
| `core/policy/` | 저장소 기계 규칙 테스트와 검사·콘솔이 함께 쓰는 예산 읽기·측정 (§3.4). |
| `roles/<role>/` | 설정 역할 여덟(librarian 포함)과 designer·cause의 `agent.md`·Theora 전용 `theora.md`·`tools.md`·`skills/*.md`. 역할마다 필요한 파일을 두고 공용 tool 설명은 `roles/tools.md`다 (§12). |
| `theora.gate.json` | 이 저장소 merge gate. 통합 조건은 gate exit 0이다 (§6). |

core 패키지는 12개다. 새 패키지는 설계가 경계를 정한 뒤 §3.1의 `core_packages` 승인으로 늘린다. 패키지를 나눈다는 이유만으로 역방향 import나 새 상태 소유자를 만들지 않는다. 교훈 digest는 curator가 프로젝트 `.theora/lessons/digest.md`와 홈 공용 `~/.theora/lessons/digest.md`에 각각 작성하고, reviewer 자료는 각 디렉터리의 `reviewer/digest.md`에 분리하며 저장소 루트 파일이 아니다 (§12). gate 출력 요약은 `core/gate.Summary`에 모아 여러 소비자가 같은 실패 발췌 경계를 쓴다. 실패 명령의 발췌는 최대 16 KiB이며 stdout·stderr 캡처는 각각 최대 1 MiB다 (§6).

### 2.2 import와 외부 의존

`core/**`·`cmd/theora/**`는 Go 표준 라이브러리, 아래 직접 의존 허용 목록, 허용 방향의 `core/**`만 import한다. 테스트에도 같은 방향을 적용하며 외부 테스트가 자기 패키지를 import하는 것은 허용한다. 내장 계약을 읽는 `core/config`만 루트 `theora` 패키지를 import할 수 있다. `internal/**`·`web/**`·그 밖의 서드파티는 import하지 않는다. 폐기된 코어를 import하지 않고 필요한 작은 코드는 현재 경계 안에 둔다. 의존을 늘리려면 설계부터 바꾼다. 검사기와 제품의 결합을 막기 위해 `internal/structurecheck`는 gate의 `go run ./cmd/structurecheck`로만 연결한다.

Go 직접 의존은 `modernc.org/sqlite`·`golang.org/x/sys`·`github.com/modelcontextprotocol/go-sdk`·`github.com/wailsapp/go-webview2`의 부분집합이다. MCP SDK(MIT·Apache-2.0)는 `core/agent`에서만 import한다. WebView2 모듈(MIT)은 `cmd/theora`의 Windows 창 호스트에서 `webviewloader` 패키지만 import한다. 순수 Go 로더로 설치된 런타임을 쓰고 별도 DLL을 배포하지 않는다. `pkg/edge`·`pkg/webview2`는 인자 ABI와 입력 오류 시 강제 종료 정책이 호스트의 수명·오류 경계에 맞지 않아 쓰지 않으며, COM 호출과 이벤트 처리기는 호스트가 직접 소유한다. 간접 의존 목록을 제품의 새 직접 의존 허가로 사용하지 않는다.

허용 방향은 다음과 같으며 역방향은 금지다. 모든 core 패키지와 `cmd/theora`는 아래 기존 방향에 더해 `lang`을 import할 수 있고, `lang`은 다른 core 패키지를 import하지 않는다. `graph`는 `lang`을 쓰더라도 파일을 읽지 않는 표 조회만 사용하여 순수성을 지킨다. `agent → gitops`는 실행 파일 경로 탐색과 실행 중 설치한 도구의 PATH 갱신만, `agent → gate`는 tool의 프로세스 실행, `claude → codex`는 프로토콜 타입·오류·Options·Frames 연결에 쓴다.

```text
cmd/theora → engine, config, store, graph, gitops, gate, codex, claude, briefer, policy
engine     → graph, store, gitops, gate, codex, agent, config, briefer
briefer    → codex, gate, graph, store
agent      → codex, gate, gitops
claude     → codex
store      → graph
config     → theora (모듈 루트, 내장 계약)
config, graph, gitops, gate, codex, policy → lang
lang       → (core 내부 import 없음)
cmd/affected → (표준 라이브러리만)
```

콘솔 정적 JavaScript 예외는 elkjs **0.12.0**의 수정하지 않은 `lib/elk.bundled.js` 하나다. 로컬 자산 `cmd/theora/console/elk.bundled.js`는 **1,609,707 bytes**, SHA-256 **`1222e44f953ce7746af23801e723708f8e6f436b8b377a6a5fc7552f34a307b3`**, 원본은 `https://cdn.jsdelivr.net/npm/elkjs@0.12.0/lib/elk.bundled.js`다. EPL-2.0 라이선스 사본은 `cmd/theora/console/elk-license.txt`다. npm 빌드 시스템·추가 Go 모듈·CDN 런타임 요청·CSP 완화 없이 고정 자산을 embed하여 오프라인에서도 같은 배치를 계산한다. 그래프 동작은 §18에 둔다.
