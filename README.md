# Igor Theora

[English](README.en.md) · 한국어

Theora는 Git 저장소의 변경 작업을 끝까지 진행시키는 로컬 실행기다. 구현, 검사, 독립 검토, 지적 수정, 통합 브랜치 반영을 엔진이 이어서 한다. 사람은 Goal에 무엇을 바꾸고 어떻게 확인할지 정하고, 엔진이 묻는 질문에 답하거나 방향을 지시하거나 멈춘다.

```text
Goal 등록 (콘솔 설계 대화 또는 CLI goal.json)
→ 선택된 Task를 빈자리에 시작
→ 구현자가 Task 전용 worktree에서 구현
→ 커밋된 theora.gate.json이 있으면 검사
→ 독립 검토자가 diff 검토 (지적이 있으면 같은 worktree에서 수정)
→ 통합 브랜치와 병합 → upstream에 non-force push → Task done
→ Task가 둘 이상이면 마지막에 Goal 검토 Task → Goal done
```

**초안 저장, 설계 검토 PASS, 등록, 닫힘은 완료가 아니다.** gate 파일이 없어 검사하지 않은 것도 검사 통과가 아니다.

## 필요한 것

- 빌드: Go 1.26 이상, Node.js 24 이상(npm). 실행: Git 2.36 이상.
- 모델 provider 계정. CLI 로그인은 `codex`·`claude`·`xai`이고, API 키 provider는 콘솔에서 추가한다.
- 필수 역할 **구현자(`implementer`)·검토자(`reviewer`)**의 provider/model/effort 설정. 기본 모델은 없고 서로 물려받지 않는다.
- Windows에서 네이티브로 돈다. Linux/macOS에서는 바이너리 이름의 `.exe`를 뺀다. 앱 창(`theora window`)은 Windows 전용이다.

GitHub와 `gh`는 선택이다. Goal의 정본은 로컬에 등록된 Goal 카드이고 GitHub issue는 사본이다.

## 처음 실행

Theora checkout에서 실행한다. 아래의 `theora`는 빌드한 `.theora/bin/theora.exe`다.

### 1. 빌드와 프로젝트 추가

```powershell
npm --prefix web ci
npm --prefix web run build
go build -o .theora/bin/theora.exe ./cmd/theora
.theora/bin/theora.exe project add "<프로젝트 절대 경로>" --name "<이름>"
.theora/bin/theora.exe project list
```

웹 빌드 없이 만든 바이너리는 콘솔을 띄우지 못한다(`웹 빌드 없음`).

대상은 기존 저장소나 빈 디렉터리다. 통합 브랜치는 `project.branch` 설정, 없으면 현재 HEAD 브랜치, 새 저장소면 `main`이다. 다른 브랜치는 `--branch <이름>`, 새로 만들려면 `--new-branch`를 더한다. 이때 사용자 checkout도 그 브랜치로 바뀐다.

프로젝트 추가가 하는 일:

- `.gitignore`에 `.theora/`를 넣고, `go.mod`·`Cargo.toml`·`package.json`(test script)·`pyproject.toml`이 있으면 `theora.gate.json` 초안을 만든다. 이미 있는 파일은 건드리지 않는다.
- 이 두 파일만 commit해 upstream에 push한다. 다른 staged 파일이나 작업 중 변경은 섞지 않는다. 그래서 네트워크와 push 권한이 필요할 수 있다.
- 원격이 없으면 `<프로젝트>/.theora/origin.git` 로컬 bare 원격(`theora-local`)을 만든다. 설정이 불완전한 사용자 upstream은 덮어쓰지 않는다.

생성된 gate 초안은 읽어 보고, 고칠 것은 통합 브랜치에 commit한다. 엔진은 작업 파일이 아니라 커밋된 정의를 쓴다. `project remove`는 목록에서만 빼고 파일은 남긴다.

### 2. 로그인과 엔진 켜기

```powershell
.theora/bin/theora.exe login --provider codex
.theora/bin/theora.exe run --project "<프로젝트 절대 경로>"
```

로그인 안내의 URL을 브라우저로 열어 승인한다(xAI는 출력된 코드도 입력). 자격은 홈 `~/.theora/secrets/`에 저장되고, 다른 모델 CLI의 자격은 읽지 않는다. 콘솔의 계정 추가로도 된다.

`run`은 등록된 프로젝트 전체를 맡는 foreground 프로세스다. 콘솔 `http://127.0.0.1:7470/`도 함께 띄운다. `--project`는 콘솔이 처음 보여 줄 프로젝트일 뿐이다. **`--start` 없이 켜면 아무 Task도 고르지 않고 대기한다.** `--start`는 등록된 모든 프로젝트를 시작하므로, 처음에는 빼고 켜서 필요한 범위만 `start`하는 편이 낫다. Ctrl+C는 엔진 전체를 끈다(Task 정지와 다르다).

콘솔 **설정 → 계정**과 **설정 → Role·모델**에서 구현자·검토자를 각각 설정한다. 로그인만으로는 역할이 채워지지 않는다. 회고(`retro`)·착륙 확인(`checker`)·사서(`librarian`) 역할은 선택이며 설정하지 않으면 꺼져 있다.

### 3. Goal 등록

**콘솔 설계 대화(기본).** 프로젝트를 고르고 대화로 결과·대상·확인 방법·제외 범위를 정한 뒤 초안을 요청한다. 설계자가 초안을 쓰면 독립 설계 검토가 돌고, 등록은 사람이 따로 요청한다. 대화로 등록하면 새 Task가 바로 실행 대상으로 선택된다. 등록 전 점검표는 [운영 브리프 §2](docs/core/OPERATOR-BRIEF.md#2-goal-작성-체크리스트-등록-전)다.

**CLI JSON.** 설계 검토 없이 카드를 바로 등록한다. 구현 뒤 gate·독립 검토는 같다. `id`는 적지 않는다. 엔진이 `G-1`·`T-1`부터 붙인다.

```json
{
  "title": "첫 문서 변경",
  "spec": "README에 문서 자동화 안내를 추가한다. 통합 브랜치 upstream에 게시된 README.md에 안내 문장이 있는지 확인한다.",
  "tasks": [{
    "title": "README에 안내 한 줄 추가",
    "spec": "README.md 마지막에 '이 프로젝트는 Theora로 문서 변경을 자동화합니다.' 한 줄을 추가한다. 다른 내용은 바꾸지 않는다. upstream의 README.md에 이 문장이 있으면 완료다.",
    "touches": ["README.md"], "allowed": ["README.md"]
  }]
}
```

```powershell
.theora/bin/theora.exe goal add .theora/goal.json --project "<프로젝트 절대 경로>"
.theora/bin/theora.exe start G-1 --project "<프로젝트 절대 경로>"
.theora/bin/theora.exe status G-1 --project "<프로젝트 절대 경로>"
```

CLI 등록은 자동시작이 켜져 있을 때만 새 Task를 고른다. 대기 상태로 켰다면 `start`가 필요하다. JSON 형식(필수 필드, `deps`, `related_goals`)은 [DESIGN §10](docs/core/DESIGN.md#10-cli)에 있다.

## 실행 중 다루기

모든 명령은 `--project "<프로젝트 절대 경로>"`를 받는다. 번호는 `G-<n>`, `G-<n>/T-<m>`, 프로젝트 접두 `<PREFIX>-<n>`, 단일 `T-<m>`을 쓸 수 있다. 전체 명령은 `theora help`.

| 하려는 것 | 명령 |
| --- | --- |
| 멈추기 | `theora stop G-<n>[/T-<m>]`. 그 범위만 멈춘다. 인자 없는 `theora stop`은 자동시작도 끈다. |
| 이어 하기 | `theora start G-<n>[/T-<m>]`. 끝나지 않은 선행 Task도 함께 고른다. |
| 지시 보내기 | `theora task tell G-<n>/T-<m> "<지시>"` 또는 Task 상세 입력란. 진행 중인 시도를 끊지 않고 다음 구현 요청에 실린다. 멈춘 Task를 다시 돌리거나 닫힌 Task를 열지는 않는다. |
| 질문에 답하기 | 받은편지함·Task 상세·보드에서 **Goal 대화**를 연다. 같은 Goal의 질문이 한 대화에 모인다. 어느 Task의 질문인지 확인하고 답한다. |
| 닫기 | 먼저 stop한 뒤 `theora goal close G-<n> "<이유>"`. 끝나지 않은 Task를 닫는다. **닫힘은 완료가 아니다.** |
| 닫힌 Task 다시 열기 | `theora task reopen G-<n>/T-<m>` 뒤 `theora start`. 다시 열어도 자동으로 돌지 않는다. |
| 등록된 Goal 고치기 | `theora goal show G-<n> [--design]`으로 읽고 설계 대화에서 갱신하거나, `theora goal update <patch.json>`. Goal 검토가 시작된 뒤에는 설계를 바꿀 수 없다. |

start·stop·tell이 성공했다는 것은 요청이 접수됐다는 뜻이다. 실제로 멈추거나 반영됐는지는 `status`와 Task 상세에서 본다. 일반적인 실패는 엔진이 새 시도로 이어 가며, 오류마다 사람에게 재시도를 묻지 않는다. `status`가 재시작 필요를 표시하면 `run`을 다시 켠다. 역할·한도 같은 설정은 다음 실행부터 적용된다. 상세는 [DESIGN §4](docs/core/DESIGN.md#4-실행-모델)·[§15](docs/core/DESIGN.md#15-엔진-프로세스).

## 완료 확인

- 콘솔 Goal 카드나 `theora status G-<n>`에서 Goal과 모든 Task(마지막 Goal 검토 Task 포함)가 `done`인지 본다.
- 실제 반영은 Task 상세의 `MERGED_COMMIT`과 통합 브랜치 upstream을 대조한다. 사용자 checkout을 앞으로 당기는 것은 최선 노력이라, 못 당겼다고 게시 실패는 아니다.
- `theora log G-<n>/T-<m>`, `theora usage G-<n>`과 실제 결과를 본다. gate와 독립 검토가 착륙 뒤 실제 사용 확인을 대신하지는 않는다. 확인 방법은 [운영 브리프 §4](docs/core/OPERATOR-BRIEF.md#4-사용-확인).

## 시작이 거부될 때

| 증상 | 할 일 |
| --- | --- |
| 프로젝트 검증 실패 | 출력된 원인(디렉터리, 저장소, 통합 브랜치, 경로 길이, 대상 파일의 미커밋 변경)을 모두 본다. 사용자 변경을 지우지 않는다. |
| 원격과 head 불일치·push 거부 | 원격과 맞춘 뒤 다시 추가한다. 강제 push로 우회하지 않는다. |
| upstream 불완전 | `project.branch`의 remote·merge·추적 ref를 맞춘다. 프로젝트 추가는 성공해도 엔진 참가가 막힌다. |
| `setup_needed` | 구현자·검토자 역할을 설정한다. |
| provider 인증 거부 | run 오류와 계정 상태를 보고 다시 로그인한다. 토큰 원문을 대화·로그에 붙이지 않는다. |
| gate 형식 오류·검사 실패 | 원인을 고친다. 검사를 빼서 통과시키지 않는다. |
| 엔진은 켜졌는데 대기만 함 | 실행 선택, 끝나지 않은 선행, 필수 역할, 프로젝트 참가 상태를 본다. `--start` 없이 켰다면 대기가 정상이다. |

## 신뢰 경계

**신뢰하는 저장소에서 자기 계정으로 쓰는 도구다. OS sandbox는 없다.**

- 모델의 쓰기는 Task worktree 안으로 제한된다. 상대 경로의 `..`·`.git`·`.theora`·밖으로 나가는 링크는 거부한다.
- **읽기 도구(`read_file`·`list_dir`·`search`)는 절대 경로로 worktree 밖도 읽는다.** 막는 곳은 `~/.theora/secrets/`(링크 포함)뿐이다. 다른 저장소, `~/.ssh`·`~/.codex`·`~/.claude` 같은 다른 도구의 자격, `~/.theora/config/`도 읽힌다. 읽힌 글은 가리지 않고 모델 대화와 기록에 남는다.
- Task 명령과 저장소의 빌드·테스트 스크립트는 사용자 OS 권한으로 돈다. 위험한 Git·`gh`·`theora` 명령을 고정 거부하지만 사고 예방일 뿐이고, 별칭·스크립트 내부 호출까지 막는다고 보장하지 않는다. Task 명령마다 사람 승인을 받지 않는다(비서 대화의 PC 행동 승인은 별개).
- 밖으로 나가는 것: provider API(작업 자료), Git upstream(fetch·push), 선택적 GitHub 연동, 켜면 판정기·embedding 서비스, 설정한 MCP 서버. 상세는 [DESIGN §13](docs/core/DESIGN.md#13-보안).

Theora 자신은 자격을 홈의 자체 파일과 메모리에서만 다루고 로그·DB·콘솔 응답에 내보내지 않는다. 비밀을 Goal·대화·증거에 넣지 않는다. 브라우저 로그인, 계정·권한·비용 변경은 사람이 한다.

## 설정과 문서

| 위치 | 내용 |
| --- | --- |
| `~/.theora/config/theora.json` | PC 공통 설정: 역할 provider/model/effort, 한도, 도구. 콘솔 설정도 여기에 저장된다. 없으면 기본값, 잘못되면 오류. |
| `~/.theora/config/` | 그 밖의 비밀 없는 설정(`design-model.json`, `judge.json`). |
| `~/.theora/secrets/` | 비밀 전부: 계정 자격, 포털 세션, 브라우저 프로필, 판정기·Google 키, MCP, telegram, push 키 등. |
| `<프로젝트>/.theora/config/theora.json` | `project` 블록만: 통합 브랜치, 선택적 계약 경로. |
| `<프로젝트>/.theora/data/core.sqlite3` | 프로젝트의 Goal·Task·실행 기록. 계정 상태·사용량은 홈 `~/.theora/data/`. |

모든 역할은 공통 계약 `roles/AGENTS.md`(`project.harness_contract`로 바꿀 수 있음)를 먼저 받고, 프로젝트에 `.theora/AGENTS.md`가 있으면 그 뒤에 더해진다. `.theora/roles/<role>/`이 있으면 그 역할의 기본 계약을 대신한다. 대상 저장소 루트의 `AGENTS.md`·`CLAUDE.md`는 읽지 않는다. 계약을 못 읽으면 기본값으로 물러나지 않고 오류다. 상세는 [DESIGN §11](docs/core/DESIGN.md#11-설정)·[§12](docs/core/DESIGN.md#12-역할).

**gate.** `theora gate [--all] --project "<프로젝트 절대 경로>"`가 현재 tree의 검사를 돌리고 명령별 argv·exit code·출력을 보인다. 기본은 바뀐 곳에 닿는 검사만, `--all`은 전체다. 종료 코드는 통과 0, 실패 1, 형식 오류 2이고, 파일이 없으면 `검사 없음`과 0이다(통과가 아니다). 정의 예는 [theora.gate.json](theora.gate.json), 규칙은 [DESIGN §6](docs/core/DESIGN.md#6-gate).

**알림.** 콘솔 받은편지함에서 본다. 기기별 PWA push는 **설정 → 알림**에서 켜고 테스트한다([DESIGN §19](docs/core/DESIGN.md#19-알림받은편지함)).

문서: [설계](docs/core/DESIGN.md) · [운영 브리프](docs/core/OPERATOR-BRIEF.md) · [구조 정책](docs/code-structure-policy.md) · [위키](docs/wiki/index.md)

## 참고 계보

- [Auto Relay](https://github.com/almightie0214/Auto-Relay): queue, wave/member, worktree, review/fix, rotation, salvage, integration
- [Igor-sir](https://github.com/almightie0214/igor-sir): 직접 provider protocol, 지속 대화 기록, compaction, Tool 권한과 RPC 경계
- [Igor-Thrago](https://github.com/almightie0214/igor-thrago): Role routing, 공용 Tool 모델, UI, Task Graph, worktree, provenance

이들은 runtime 의존성이나 호환 기준이 아니다. Igor Theora의 현재 문서와 구현만이 기준이다.
