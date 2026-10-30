# Igor Theora

Theora는 Git 저장소의 변경 작업을 구현부터 검사·독립 리뷰·재작업·main 반영까지 사람 대신 계속 진행시키는 로컬 실행기다. 사용자는 Goal(결과와 확인 방법, Task 목록)을 정하고 질문에 답하며, 정상적인 검사 실패·리뷰 지적의 수정 반복은 엔진이 한다.

```text
Goal 등록 (콘솔 설계 대화 또는 goal.json)
→ 의존이 끝난 Task를 자동 선택
→ Implementer가 Task 전용 worktree에서 구현
→ theora.gate.json이 있으면 후보 tree 검사 (없으면 검사 없이 리뷰)
→ 독립 Reviewer가 diff 검토 (지적이면 같은 worktree에서 수정 round)
→ 통합 head와 병합, 필요하면 병합 tree gate → upstream이 있으면 non-force push, 없으면 로컬 refs/theora/<branch> 착륙 → Task done
→ 다음 ready Task 자동 시작 → Task가 둘 이상이면 마지막에 Goal 전체 리뷰
```

## 전제

- Go 1.26 이상
- Git 2.36 이상
- GitHub·원격은 선택이다. 통합 브랜치에 upstream이 있으면 push하고, `gh auth status`도 성공하면 Goal issue 사본을 만든다. upstream이 없으면 로컬 통합 ref `refs/theora/<branch>`에 착륙한다.
- gate는 선택이다. `theora.gate.json`이 있으면 실행하고, 없으면 검사 없이 독립 리뷰한다.
- ChatGPT(codex)·Claude·xAI 중 하나의 계정

Windows에서 네이티브로 돈다. Linux/macOS에서는 아래 바이너리 이름의 `.exe`를 생략한다.

## 처음 한 번

아래 명령은 Theora checkout에서 실행한다. 본문의 `theora`는 `.theora/bin/theora.exe`를 뜻한다. `<프로젝트 절대 경로>`는 대상 디렉터리 경로로 바꾼다 (빈 디렉터리도 가능하다). foreground 실행 뒤의 명령은 다른 터미널에서 실행한다.

1. **빌드.**
   ```powershell
   go build -o .theora/bin/theora.exe ./cmd/theora
   ```
   끝나면 보이는 것: `.theora/bin/theora.exe` 바이너리.
2. **프로젝트 추가.** 기존 디렉터리를 검증하고, git이 없으면 `main`으로 초기화한다. `.gitignore`에 `.theora/`를 넣고 설정을 만든다. 이미 쓰던 프로젝트도 같은 절차로 오른다: 있는 파일과 설정은 그대로 두고 없는 것만 만든다. `project.role_contracts`는 Theora checkout의 `roles/`, `project.harness_contract`는 루트 `AGENTS.md`를 가리키므로 checkout을 옮기면 고친다.
   ```powershell
   .theora/bin/theora.exe project add "<프로젝트 절대 경로>" --name "<이름>"
   ```
   이름을 생략하면 디렉터리 마지막 이름을 쓴다. 브랜치는 넘기지 않는다: 설정이 있으면 그 `project.branch`, 없으면 HEAD의 `main`·`master`, 새 저장소면 `main`이다 (다른 브랜치의 HEAD는 exit 2).
   빈 디렉터리의 출력 예 (`commit` 값은 실행마다 다르다):
   ```text
   + .gitignore
   gate 없음: 검사를 두려면 theora.gate.json을 commit하라 (형식: README 링크)
   + .theora/config/theora.json
   gate: 없음
   git: initialized
   commit: 0123456789ab
   목록: 기록됨
   계약을 이 프로젝트에 맞게 바꾸려면 .theora/AGENTS.md 또는 .theora/roles/<role>/agent.md를 둔다 (없으면 Theora 것을 쓴다)
   ```
   끝나면 보이는 것: 대상의 `.theora/config/theora.json`과 `.gitignore`만 담은 첫 commit. 표지가 있으면 `go.mod` → `Cargo.toml` → `package.json`(test script 필요) → `pyproject.toml` 순서로 첫 해당 표지의 `theora.gate.json` 초안도 생성·commit한다. 초안을 확인하고 필요하면 수정해 **통합 브랜치에 다시 커밋한다** (엔진은 커밋된 gate를 읽는다). 표지가 없으면 gate는 없음이며, 검사가 필요할 때 직접 추가·commit한다. 형식 예는 [이 저장소의 theora.gate.json](theora.gate.json)이다. 사용자 index의 다른 staged 파일과 작업 변경은 commit하지 않고 그대로 둔다. 대상 두 파일에 이미 stage·수정이 있으면 commit하거나 되돌린 뒤 다시 실행한다. 목록은 홈의 `.theora/projects.json`에 이름·경로로 기록되며 `theora project list`로 이름·경로·설정의 브랜치·설정 존재 여부를 본다. 등록 끝에 프로젝트 DB를 열어 만들며, DB를 만들지 못하면 목록은 바뀌지 않는다. 홈 기록이 실패해도 WARN과 함께 추가는 성공한다. `project remove <이름>`은 목록에서만 빼고 디렉터리는 그대로 둔다. `project rename <이름> <새 이름>`은 목록 이름만 바꾼다. `project path <이름> <경로>`는 새 디렉터리에 같은 추가 절차를 먼저 밟은 뒤 경로만 바꾼다. 엔진·콘솔이 실행 중인 프로젝트는 remove·path가 exit 2로 거절되고 rename은 된다.
   **프로젝트별 계약(선택).** 계약은 복사하지 않는다. 대상의 `.theora/AGENTS.md`를 두면 설정의 Theora 하네스 파일 대신 쓰고, `.theora/roles/<role>/agent.md`와 `skills/*.md`를 두면 그 역할 디렉터리 전체를 대신 쓴다 (없는 역할은 Theora 것). 대상 저장소 루트의 AGENTS.md는 지시로 읽지 않는다. 계약은 매 agent run 시작에 다시 읽으며 시작 INFO `contracts`에 하네스·역할별 `theora|project` 출처가 남는다. 있는 프로젝트 계약이 읽기 불가·디렉터리·링크이거나 역할 디렉터리에 agent.md가 없으면 오류다. 역할 계약은 4,000자 이상·64 KiB 이하, 하네스는 16,000자 초과 시 WARN 뒤 생략하며 Theora 파일로 물러나지 않는다. `.theora/`는 로컬 운영 설정이라 commit하지 않는다.
3. **로그인.** `codex` 대신 `claude` 또는 `xai`를 선택할 수 있다. codex·claude는 출력된 URL을 브라우저로 열어 승인한다 (codex callback은 `127.0.0.1:1455`, claude는 임의 포트). xai는 출력된 URL을 열고 출력된 코드를 입력한다. 역할 기본값은 비어 있으므로 콘솔의 `설정 → Role·모델` 또는 홈 `~/.theora/config/theora.json`에서 필수 역할인 구현자(`implementer`)·검토자(`reviewer`)·조율자(`maestro`)의 provider·model·effort를 설정한다. 조율자 키를 생략하면 구현자의 모델 목록을 상속하고 검토자는 별도로 설정한다. 선택 역할은 정리자·회고자·착륙 확인·사서이며, 역할 표는 모두 일곱 역할을 편집한다. 남아 있는 `roles.briefer`는 모르는 키로 버리므로 직접 지우지 않아도 된다. 다른 설정과 기존 로그·사용량·이력은 유지한다.
   ```powershell
   .theora/bin/theora.exe login --provider codex --project "<프로젝트 절대 경로>"
   ```
   끝나면 보이는 것: 대상의 `.theora/config/<provider>-auth.json`(첫 계정), 추가 계정은 `<provider>-auth-<n>.json`(n은 2부터, 모두 0600). 자격은 자체 파일에만 저장하고 외부 CLI나 그 자격 파일을 읽지 않는다. 삭제는 `logout --provider <provider> [--account <key>] --project "<프로젝트 절대 경로>"`.
4. **실행.** foreground 부모가 엔진 자식과 콘솔 `http://127.0.0.1:7470/`을 띄운다.
   ```powershell
   .theora/bin/theora.exe run --start --project "<프로젝트 절대 경로>"
   ```
   끝나면 보이는 것: 콘솔과 실행 중인 엔진. `--start` 없는 `run`은 선택·자동시작을 비운 **대기 상태**로 뜨며 콘솔 시작 버튼이나 `theora start [goal[/task]]`로 범위를 선택한다. 시작은 필요한 미완료 선행을 포함한다. `theora stop [goal[/task]]`은 그 범위의 작업을 즉시 중단 요청하고 자료를 유지하며, 부모·엔진 자체의 종료는 Ctrl+C 또는 엔진 메뉴로 한다. `--until`·`stop --now`는 제거 안내와 exit 2다 ([§10.1](docs/core/design/10-cli.md#101-명령과-인자)). 별도 터미널의 start·stop에도 `--project "<프로젝트 절대 경로>"`를 붙인다.
5. **Goal 등록.** 콘솔 `설계` 페이지의 설계 대화로 결과·확인 방법·Task를 정하고 등록한다 (등록 전 검토자 검토를 거친다). 또는 아래 예제를 Theora checkout의 `.theora/goal.json`에 저장해 등록한다. 대상의 `README.md` 한 줄을 고치는 docs Task다.
   ```json
   {
     "id": "first-doc", "title": "첫 문서 변경", "spec": "README에 Theora 문서 자동화 안내를 추가한다. main에 병합·push된 README.md에 안내 문장이 있는지 확인한다.",
     "tasks": [{
       "id": "docs", "title": "README에 안내 한 줄 추가",
       "spec": "README.md 마지막에 '이 프로젝트는 Theora로 문서 변경을 자동화합니다.' 한 줄을 추가한다. 다른 내용은 바꾸지 않는다. main의 README.md에 이 문장이 있으면 완료다.",
       "touches": ["README.md"], "allowed": ["README.md"]
     }]
   }
   ```
   ```powershell
   .theora/bin/theora.exe goal add .theora/goal.json --project "<프로젝트 절대 경로>"
   ```
   끝나면 보이는 것: 콘솔 Goal 보드의 `first-doc`. 형식의 정본은 [설계 §10](docs/core/design/10-cli.md)이다. Task가 둘 이상이면 엔진이 마지막 `goal-review`를 덧붙인다.
6. **확인.** 콘솔 Goal 보드에서 Task 상태(ready → running → done)와 로그를 본다. 터미널에서도 `status [goal]`로 조회한다.
   ```powershell
   .theora/bin/theora.exe status first-doc --project "<프로젝트 절대 경로>"
   ```
   끝나면 보이는 것: Goal·Task 상태. Task `done`은 통합 head에 들어간 상태다. upstream이 있으면 push되고, 없으면 `refs/theora/<branch>`에 착륙한다. 사용자 checkout은 통합 브랜치에 있고 깨끗하면 같은 commit으로 전진한다. GitHub가 연결돼 있으면 Goal issue 사본이 생기고 마지막 Task 뒤 닫힌다.

## 시작이 거부될 때

| 메시지 | 할 일 |
|---|---|
| `프로젝트 검증 실패` | 함께 출력된 모든 원인을 고친다: 디렉터리·primary 저장소·통합 브랜치 checkout·경로 길이·대상 파일의 미커밋 변경 |
| `commit 게시 거부` | 실행 중 head가 움직였는지 확인하고 다시 실행 |
| `이미 추가된 프로젝트: 이름 `x`` | 이름이나 경로가 이미 목록에 있다. `project rename`·`project path`로 바꾸거나 `project list`에서 확인 |
| `프로젝트가 사용 중이다` | 엔진이나 콘솔이 그 프로젝트에서 살아 있다 (`remove`·`path`). 종료하거나 rename을 쓴다 |
| `1455 포트를 쓰는 프로세스를 종료하라` | codex 로그인 포트 충돌: 해당 프로세스를 종료하고 다시 로그인 |
| 콘솔 계정 탭에 provider가 `연결 안 됨` | 그 provider로 `login`. 해당 계정이 없다면 3번처럼 역할의 provider/model을 보유 계정으로 바꾼다 (역할이 쓰는 provider마다 자격 필요) |

## 멈춤·질문·재시작

Task에 답이 필요한 질문이 있으면 콘솔 받은편지함에서 연결된 Task 대화로 이동해 답하거나, Task 상세의 작성란 또는 `task tell <goal>/<task> "답"`으로 보낸다. 질문·답은 비종료 입력이며 답 접수만으로 사용자 정지나 실행 선택 해제를 풀지 않는다. 일반 소모 실패는 실패 판단을 거쳐 새 attempt로 이어진다. 닫힌 Task만 `task reopen <goal>/<task>`로 다시 연다. reopen은 의존에 따라 ready/pending·attempt 0의 미선택 상태로 열며, 실행하려면 새 `theora start <goal>/<task>`가 필요하다. 설계·Task 추가는 `goal update <goal.json>` (엔진이 덧붙인 goal-review는 저장된 그대로 둔다).

바이너리를 다시 빌드하면 부모를 재시작한다. 설정 중 `roles`·`limits`·`tools`(`run_allow`·`run_timeout`)·`retro`는 다음 run부터 재시작 없이 적용된다 ([§11.6](docs/core/design/11-config.md#116-저장과-적용-시점)).

로그는 콘솔 또는 `log <goal>/<task> [--attempt n] [--run id]`. 이 절의 CLI 명령 앞에도 `.theora/bin/theora.exe`를 쓰고 `--project "<프로젝트 절대 경로>"`를 붙인다.

## 신뢰 경계

모델의 파일 도구는 자기 worktree 밖을 읽고 쓰지 못하고, 명령 실행은 allowlist argv를 worktree cwd에서 돌린다. **그 명령(`go test` 등)은 사용자 계정의 OS 권한으로 돈다. 샌드박스가 없다.** 그래서 Theora는 자기가 신뢰하는 저장소에서 자기 계정으로 쓰는 도구다. 신뢰하지 않는 코드를 Goal로 주거나 모르는 저장소를 대상으로 하면 그 저장소의 테스트·빌드 스크립트가 사용자 권한으로 실행된다. 기본 연결은 provider API·GitHub(`gh`, release 조회)·통합 브랜치의 Git upstream remote(push·fetch)이고, 설정에서 Jev(`judge`)를 켜면 `api.typesafe.ai` 또는 설정한 `judge.url`로도 Task 자료(제목·spec·경로·finding 요약)를 보낸다. host 목록과 전송 범위는 [§13](docs/core/design/13-security.md)을 따른다. provider 토큰은 `.theora/config/*-auth*.json`과 메모리에만 있고 로그·DB·콘솔 응답에 없다.

## 설정과 문서

일반 설정은 홈 `~/.theora/config/theora.json`에 둔다 (역할별 provider·model·effort, limits, tools). 콘솔 설정 페이지도 이 파일을 고치며 프로젝트의 `.theora/config/theora.json`은 `project` 블록만 담는다. 기기별 push는 콘솔 알림 설정에서 켠다.

`theora gate [--all] --project "<프로젝트 절대 경로>"`는 현재 tree의 gate 파일을 설정 파일 없이도 실행하고 명령별 argv·exit code·stdout·stderr를 출력한다. 순서대로 실행해 첫 실패에서 멈추며, 모두 통과하면 exit 0, 명령 실패는 1, 파일이 없으면 `검사 없음` 안내와 exit 0, 형식이 틀리면 2다. gate에 affected가 정의돼 있으면 기본은 영향받는 패키지만 테스트하고 `--all`은 전체를 테스트한다. 엔진은 시작 시 통합 브랜치 head의 gate를 검증하고 후보 tree는 base commit의, 병합 tree는 새 head의 gate로 검사한다. 이 저장소의 gate는 Go build·vet·영향받는 패키지 test와 structurecheck(구조·gofmt)·uicheck를 실행한다.

[설계](docs/core/DESIGN.md) · [운영 브리프](docs/core/OPERATOR-BRIEF.md) · [리뷰 절차](docs/core/REVIEW-PROTOCOL.md) · [구조 정책](docs/code-structure-policy.md)

## 참고 계보

- [Auto Relay](https://github.com/almightie0214/Auto-Relay): queue, wave/member, worktree, review/fix, rotation, salvage와 integration의 행동 참고
- [Igor-sir](https://github.com/almightie0214/igor-sir): 직접 provider protocol, durable conversation ledger, compaction, Tool authority와 RPC 경계 참고
- [Igor-Thrago](https://github.com/almightie0214/igor-thrago): Role routing, 공용 Tool model, UI, Task Graph, worktree와 provenance 참고
- [zvec-grep](https://github.com/zvec-ai/zvec-grep): local-first FTS/BM25/vector hybrid retrieval과 embedding model 배포 방식 참고

이들은 새 제품의 runtime dependency나 호환성 정본이 아니다. Igor Theora의 현재 문서와 구현이 유일한 authority가 된다.
