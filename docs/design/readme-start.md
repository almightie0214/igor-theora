# README만 보고 첫 Goal을 돌릴 수 있게 한다 (readme-start)

README가 지금의 한 가지 시작 절차(전제 → 처음 한 번 → 시작 거부 메시지와 할 일 → 멈춤·질문·재시작 → 신뢰 경계)를 적는다. 설명을 듣지 않은 사람이 README만 보고 예제 Goal 하나를 등록·실행·확인한다.

이 파일이 이 Goal의 설계 정본이다.

## 0. 결과

**요청 (사용자, 2026-10-14, 외부 리뷰 §4.2·§4.5를 받아).** 리뷰: "README는 Claude/xAI의 기존 CLI 로그인에서 자격을 가져오는 흐름을 설명하지만 현재 코드는 자체 PKCE·device 로그인이다. 엔진 시작에는 upstream과 `gh` 인증 확인이 있다. README는 `theora run`을 기본으로 안내하지만 새 `run`은 정지로 뜨고 즉시 실행은 `--start`다. 처음 온 사용자는 '문서대로 했는데 왜 안 되지'로 받아들인다. 필요한 것은 설치 마법사가 아니라 하나의 현재 절차다." 그리고 "파일 도구가 worktree 밖으로 못 나간다는 것과 실행한 프로그램이 worktree 밖에 영향을 줄 수 없다는 것은 다른 보장이다. README에 신뢰 경계를 적어라." 사용자: "1번 README부터."

**관측 (2026-10-14, main 5e275dc4).** [README.md](../../README.md)와 코드가 어긋나는 곳:
- README 33행: "`claude auth login` 또는 `grok login --oauth`로 CLI에 로그인한 뒤 … CLI 자격을 한 번 가져오고". 코드는 §17.12대로 Claude PKCE(`127.0.0.1:0` callback)·xAI device flow(URL과 코드 출력)이고 CLI 자격 복사는 지워졌다 (`core/codex/login_profile.go`, `cmd/theora/account_login.go`).
- README 22·26행: `run --project …`가 기본 흐름. 코드는 플래그 없는 `run`이 정지 상태로 뜨고 `--start`가 즉시 실행, `--until <goal>[/<task>]`가 경계까지 실행이다 (`cmd/theora/main.go:79`, OPERATOR-BRIEF 1절).
- README에 없는 시작 전제: 엔진 자식은 통합 브랜치의 upstream과 `gh auth status` exit 0을 요구한다 (`cmd/theora/run.go:46-57`). 이 검사는 `release_branch`와 무관하게 항상 돈다 (오류 문구만 "release에는 …"으로 낡았다).
- README에 없는 것: `run` 부모가 콘솔(`http://127.0.0.1:7470/`)을 함께 띄운다 (`cmd/theora/parent_ui.go:17`). Goal 등록 경로가 CLI `goal add` 외에 콘솔 설계 채팅(G-146 register-review)이다. `start`·`stop` 명령. Telegram은 선택이며 콘솔 설정에서 넣는다 (`.theora/config/telegram.json`).
- README 3행 "Phase 1은 이 최소 루프를 작은 코드 예산 안에서 구축한다": Phase 표현은 G-104 이후 걷어 내기로 했다 (2026-10-11).
- 신뢰 경계 문장이 없다. DESIGN §13 3행: "모델이 닿을 수 있는 파일시스템은 자기 worktree뿐이다. `run`은 allowlist argv만, cwd는 worktree". 그러나 그 argv(`go test` 등)는 사용자 OS 권한으로 돌고 샌드박스는 없다 (§13 마지막 줄 "이 경계 밖(샌드박스 …)은 Phase 2다").
- README 35행 "xAI 모델은 사용자가 지정한다 (예: `grok-4.5`)": 지금 역할 기본값은 §17.15 모델 체인이고 콘솔 설정 `roles`에서 고른다 (G-62 role-picker).

**관측할 결과.**
- README 하나가 다음 순서로 읽힌다: (1) 한 문단 소개와 흐름 그림, (2) 전제, (3) 처음 한 번, (4) 시작이 거부될 때, (5) 멈춤·질문·재시작, (6) 신뢰 경계, (7) 설정과 문서. 내용은 2절이 정한다.
- README의 모든 명령·플래그·경로·메시지가 main head의 코드와 같다. 없는 명령(`theora structurecheck`)과 없는 흐름(CLI 자격 복사)은 언급도 없다.
- "Phase 1"이라는 표현이 README에 없다.

**확인 방법.**
1. 테스트: README를 파싱하는 테스트는 없다 (`core/engine/inherit_test.go:827`·`cmd/theora/settings_reload_test.go:51`은 문자열 "README.md"만 쓴다). gate exit 0.
2. 리뷰어: README의 명령·플래그·오류 문구를 `cmd/theora/main.go`의 `parseArguments`·`validateArguments`·`flagAllowed`, `cmd/theora/run.go`의 `requireRunRelease`·`errRunGateInvalid`, `cmd/theora/gate.go`의 `draftGate`와 대조한다. 하나라도 코드에 없으면 blocking.
3. 착륙 뒤 운영 세션 (리뷰가 말한 성공 기준: "개발자의 설명 없이 첫 작업을 완료하는 데 걸리는 시간"): 새 디렉터리에 Theora를 clone하고 README **외의 문서를 열지 않고** README 3절·예제 Goal 그대로 따라간다. 적는 것: 걸린 시간, README에 없어서 다른 문서·코드를 봐야 했던 지점(각각 한 줄), 예제 Goal의 done 여부. 결과를 이 설계 파일 5절에 적는다. 이 PC에는 Go·`gh`·provider 자격이 이미 있으므로 "깨끗한 환경"은 checkout과 `.theora/`뿐이다. 그 한계도 같이 적는다.

## 1. 부족한 것

1-1. **로그인 절이 지워진 흐름을 안내한다.** 33행 CLI 자격 복사. 지금은 `login --provider codex|claude|xai`가 각각 브라우저 PKCE(codex 고정 포트 1455, claude 임의 포트)·device flow(xai, URL과 코드)다.
1-2. **시작 전제가 없다.** upstream·`gh` 인증·gate 파일이 없으면 엔진 자식이 바로 끝나는데 README는 셋 중 gate만 말한다.
1-3. **`run`의 정지 기본값과 콘솔 자동 기동이 없다.** 처음 사용자는 `run` 뒤 아무 일도 안 일어나는 것을 고장으로 본다.
1-4. **Goal 등록 경로가 CLI JSON 하나다.** 콘솔 설계 채팅이 정식 경로가 됐고 (등록 전 리뷰어 PASS, G-146) JSON 직접 등록은 보조다. 예제 Goal JSON도 없어서 "첫 작업"을 만들 재료가 없다.
1-5. **시작 거부 메시지와 할 일의 대응표가 없다.** 메시지는 코드에 다 있다 (`theora.gate.json을 정의하라 (theora init이 초안을 쓴다)`, `release에는 upstream이 필요하다: git push -u <remote> <branch>`, `release에는 gh 인증이 필요하다: gh auth login`, `config already exists`, `1455 포트를 쓰는 프로세스를 종료하라`). README가 그대로 옮기면 된다. 별도 `doctor` 명령은 만들지 않는다 (3절).
1-6. **신뢰 경계 문장이 없다.** 리뷰 §4.5의 지적 그대로다.
1-7. **낡은 표현.** "Phase 1", `grok-4.5` 예시, `theora structurecheck 명령은 없다` 같은 부정 안내, "작업 큐 TASKS.md" 링크.

## 2. 설계 (README 본문)

README는 2-1~2-7 순서의 절로 다시 쓴다. 각 절의 **사실**은 아래에 고정하고, 문장은 implementer가 쓴다. 명령은 PowerShell 블록 하나씩, 경로는 `<프로젝트 절대 경로>` 자리표시자, Linux/macOS는 `.exe` 생략 한 줄로만 다룬다. 전체 길이는 지금 README(약 60행)의 두 배를 넘지 않는다.

2-1. **소개.** 한 문단: Theora는 Git 저장소의 변경 작업을 구현부터 검사·독립 리뷰·재작업·main 반영까지 사람 대신 계속 진행시키는 로컬 실행기다. 사용자는 Goal(결과와 확인 방법, Task 목록)을 정하고 질문에 답하며, 정상적인 검사 실패·리뷰 지적의 수정 반복은 엔진이 한다. 흐름 그림은 지금 것을 고친다:

```text
Goal 등록 (콘솔 설계 채팅 또는 goal.json)
→ 의존이 끝난 Task를 자동 선택
→ Implementer가 Task 전용 worktree에서 구현
→ 후보 tree에 theora.gate.json 실행
→ 독립 Reviewer가 diff 검토 (지적이면 같은 worktree에서 수정 round)
→ main과 병합, 필요하면 병합 tree gate, upstream에 non-force push → Task done
→ 다음 ready Task 자동 시작 → Task가 둘 이상이면 마지막에 Goal 전체 리뷰
```

"Phase" 표현은 쓰지 않는다.

2-2. **전제.** 목록 다섯 줄: Go 1.26 이상, Git 2.36 이상, GitHub CLI `gh`가 로그인된 상태(`gh auth status`가 exit 0. 엔진이 Goal issue를 쓰고 push 전제를 확인한다), 대상 프로젝트의 통합 브랜치(`main`)에 upstream(`git push -u origin main`), ChatGPT(codex)·Claude·xAI 중 하나의 계정. Windows에서 네이티브로 돈다.

2-3. **처음 한 번.** 번호 목록, 각 번호에 명령 블록과 "끝나면 보이는 것" 한 줄.
1. 빌드: `go build -o .theora/bin/theora.exe ./cmd/theora` (Theora checkout에서).
2. `init --project <경로> --branch main`: `.theora/config/theora.json`을 쓰고, `theora.gate.json`이 없으면 go.mod·Cargo.toml·package.json·pyproject.toml 순서로 첫 표지의 초안을 쓰고 출력한다. 초안을 확인해 **커밋한다** (엔진은 커밋된 gate 파일을 읽는다). 표지가 없으면 직접 쓴다. 형식은 이 저장소의 `theora.gate.json`을 예로 보인다. 기존 설정·gate 파일은 덮어쓰지 않는다. `project.role_contracts`는 Theora checkout의 `roles/`를 가리키며 checkout을 옮기면 고친다.
3. `login --provider codex|claude|xai --project <경로>`: codex·claude는 출력된 URL을 브라우저로 열어 승인한다 (codex는 127.0.0.1:1455, claude는 임의 포트의 callback). xai는 출력된 URL을 열고 출력된 코드를 입력한다. 자격은 `.theora/config/<provider>-auth-<n>.json`(0600)에만 있고 외부 CLI나 그 자격 파일을 읽지 않는다. `logout --provider <provider> [--account <key>]`가 지운다.
4. `run --start --project <경로>`: foreground 부모가 엔진 자식과 콘솔 `http://127.0.0.1:7470/`을 띄운다. 플래그 없는 `run`은 **정지 상태**로 뜨며 콘솔의 시작 버튼이나 `theora start`로 시작한다. `--until <goal>[/<task>]`는 거기까지만 실행한다. 종료는 Ctrl+C 또는 `theora stop`(`--now`는 진행 중 작업을 끊는다).
5. Goal 등록: 콘솔 `설계` 페이지의 설계 채팅으로 결과·확인 방법·Task를 정하고 등록한다 (등록 전 리뷰어 검토를 거친다). 또는 `goal add <goal.json> --project <경로>`. 예제 goal.json을 README에 넣는다: Task 하나, 대상 프로젝트의 문서 한 줄을 고치는 docs Task (`touches`·`allowed`에 그 파일, `spec`에 바꿀 문장). 형식의 정본은 [설계 §10](docs/core/design/10-cli.md)이다. Task가 둘 이상이면 엔진이 마지막 `goal-review`를 덧붙인다.
6. 확인: 콘솔 Goal 보드에서 Task 상태(ready → running → done)와 로그를 보고, `status [goal]`로 같은 것을 터미널에서 본다. Task `done`은 main에 병합되어 push된 상태다. Goal issue가 GitHub에 사본으로 생기고 마지막 Task 뒤 닫힌다.

2-4. **시작이 거부될 때.** 표 하나: 메시지(코드의 문구 그대로) → 할 일.

| 메시지 | 할 일 |
|---|---|
| `theora.gate.json을 정의하라 (theora init이 초안을 쓴다)` | gate 파일을 쓰고 통합 브랜치에 커밋 |
| `release에는 upstream이 필요하다: git push -u <remote> <branch>` | 통합 브랜치에 upstream 설정 (문구의 release는 옛 이름이고 모든 run에 해당) |
| `release에는 gh 인증이 필요하다: gh auth login` | `gh auth login` |
| `config already exists` | `init`은 한 번. 설정은 `.theora/config/theora.json`을 직접 고치거나 콘솔 설정에서 |
| `1455 포트를 쓰는 프로세스를 종료하라` | codex 로그인 포트 충돌 |
| 콘솔 계정 탭에 provider가 `연결 안 됨` | 그 provider로 `login` (역할이 쓰는 provider마다 자격이 있어야 한다) |

2-5. **멈춤·질문·재시작.** 짧은 단락 셋: Task가 질문으로 멈추면 콘솔 받은편지함 또는 `task answer <goal>/<task> "답"`. attempt를 다 쓴 `blocked`는 `task retry`. 설계·Task 추가는 `goal update <goal.json>`(엔진이 덧붙인 goal-review는 저장된 그대로 둔다). 바이너리를 다시 빌드하면 부모를 재시작한다. 설정 중 `roles`·`limits`·`tools`는 다음 run부터 재시작 없이 적용된다 (§17.46). 로그는 콘솔 또는 `log <goal>/<task> [--attempt n] [--run id]`.

2-6. **신뢰 경계.** 한 단락, §13과 같은 말로: 모델의 파일 도구는 자기 worktree 밖을 읽고 쓰지 못하고, 명령 실행은 allowlist argv를 worktree cwd에서 돌린다. **그 명령(`go test` 등)은 사용자 계정의 OS 권한으로 돌며 샌드박스가 없다.** 그래서 Theora는 자기가 신뢰하는 저장소에서 자기 계정으로 쓰는 도구다. 신뢰하지 않는 코드를 Goal로 주거나 모르는 저장소를 대상으로 하면 그 저장소의 테스트·빌드 스크립트가 사용자 권한으로 실행된다. 외부로 나가는 네트워크는 기본으로 provider API·GitHub(`gh`, release 조회)·통합 브랜치의 Git upstream remote(push·fetch)·설정했을 때 Telegram이고, 설정에서 Jev(`judge`)를 켜면 `api.typesafe.ai` 또는 설정한 `judge.url`로도 Task 자료(제목·spec·경로·finding 요약)를 보낸다 (host 목록과 전송 범위는 §13). 토큰은 `.theora/config/*-auth*.json`과 메모리에만 있고 로그·DB·콘솔 응답에 없다.

2-7. **설정과 문서.** `.theora/config/theora.json` 하나 (역할별 provider·model, limits, tools). 콘솔 설정 페이지가 같은 파일을 고친다. Telegram은 선택이며 콘솔 설정에서 넣는다. 문서 링크: [설계](docs/core/DESIGN.md), [운영 브리프](docs/core/OPERATOR-BRIEF.md), [리뷰 절차](docs/core/REVIEW-PROTOCOL.md), [구조 정책](docs/code-structure-policy.md). `theora gate [--all]` 설명은 지금 README의 문장을 한 단락으로 줄여 여기에 둔다. "참고 계보" 절은 그대로 둔다.

2-8. **지운다.** CLI 자격 복사 단락(33행), `theora structurecheck 명령은 없다`, `grok-4.5` 예시, "Phase 1", `docs/core/TASKS.md` 링크(작업 큐는 콘솔이 보여 준다).

**결정 보완 (2026-10-14, T-392 needs_input에 답하며).** 2-6의 네트워크 문장은 §13 8·9행대로 Git upstream remote와 선택 기능 Jev를 포함한다. 위 2-6 문장이 그 결과다.

## 3. 하지 않는 것

- `theora doctor` 같은 사전 점검 명령. 시작 거부 메시지가 이미 원인을 말하고, README 2-4 표가 그 메시지를 할 일로 잇는다. 메시지가 모자라면 그때 코드 Goal이다.
- `run.go`의 낡은 오류 문구("release에는 …") 수정. 문구를 바꾸면 테스트와 README 표를 같이 바꿔야 하므로 별도 작은 Goal로 둔다. README는 지금 문구를 그대로 적는다.
- 설치 스크립트·바이너리 배포·외부 프로젝트 온보딩 가이드. 이 Goal은 Theora checkout에서 빌드하는 사람이 대상이다.
- DESIGN·OPERATOR-BRIEF 변경. README가 그 문서들을 가리키기만 한다.
- 콘솔 화면 변경.

## 4. Task

1. **`readme-start`** — 2절 전부. 완료 조건:
   - README가 2-1~2-7 절 순서이고 2-8의 문장이 없다.
   - README의 모든 `theora` 명령·플래그가 `cmd/theora/main.go`의 `validateArguments`·`flagAllowed`에 있다. 2-4 표의 메시지가 `cmd/theora/run.go`·`main.go`·`core/codex/login.go`의 문자열과 글자까지 같다.
   - 예제 goal.json이 §10의 필수 필드(`id`·`title`·`tasks[].id`·`title`·`spec`·`touches`)를 갖추고 `allowed`가 `touches`를 포함한다.
   - 2-6 단락이 §13 3행과 모순되지 않고, "샌드박스가 없다"와 "사용자 계정의 OS 권한으로 돈다"를 명시한다.
   - gate exit 0 (README는 affected 패키지가 없으므로 build·vet·structurecheck만 돈다).
   - 변경 허용 경로: `README.md`. touches: `README.md`. deps: 없음.

Task가 하나라 goal-review는 붙지 않는다. `README.md`를 건드리는 열린 Goal은 없다.

## 5. 측정 (착륙 뒤 운영 세션이 적는다)

0절 확인 방법 3의 결과: 걸린 시간, README 밖을 봐야 했던 지점, 예제 Goal의 done 여부, 환경 한계.
