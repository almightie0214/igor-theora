# Igor Theora

Theora는 Git 저장소의 변경 작업을 구현부터 검사·독립 검토·재작업·통합 브랜치 반영까지 계속 진행시키는 로컬 실행기다. 사람은 Goal의 결과와 확인 방법을 정하고 필요한 답·지시·중단을 맡는다. 정상적인 검사 실패와 검토 지적의 수정 반복·병합은 엔진이 맡는다. **초안 저장·설계 검토 PASS·등록은 구현 완료가 아니다.**

```text
Goal 초안·독립 설계 검토·사람의 등록 요청 (또는 CLI goal.json 등록)
→ 실행 선택과 선행 완료를 만족하는 Task를 빈자리에 시작
→ 구현자가 Task 전용 worktree에서 구현
→ 커밋된 theora.gate.json이 있으면 후보 tree 검사
→ 독립 검토자가 diff 검토 (지적이면 같은 worktree에서 수정 round)
→ 통합 head와 병합, 필요하면 병합 tree gate → upstream에 non-force push → Task done
→ 선택된 다음 Task → Task가 둘 이상이면 마지막 Goal 검토 Task → Goal done
```

## 전제

- 개발 빌드는 Go 1.26 이상과 Node.js 24 이상(npm), 실행은 Git 2.36 이상이 필요하다.
- 사용할 provider의 계정과 필수 역할 **구현자·검토자**의 provider/model/effort 설정이 필요하다. 역할의 기본 모델은 없다.
- GitHub·`gh`는 선택적인 Goal issue 사본 연동이지 병합 조건이 아니다. **등록된 로컬 Goal 카드가 정본**이다.
- 착륙은 `project.branch`의 upstream에 non-force push하는 한 경로다. 원격 설정이 없으면 프로젝트 추가·엔진 참가가 `<프로젝트>/.theora/origin.git`의 로컬 bare origin과 `theora-local` 원격을 준비한다. 불완전한 사용자 upstream은 자동으로 덮어쓰지 않는다 ([DESIGN §9](docs/core/DESIGN.md)).
- gate 정의는 선택이다. 파일이 없으면 **검사 없음**으로 독립 검토하며, 검사 통과라고 하지 않는다. 정의가 있는데 검사에 실패하면 병합하지 않는다.

Windows에서 네이티브로 실행한다. Linux/macOS에서는 아래 바이너리 이름의 `.exe`를 생략한다. 자체 앱 창은 Windows 전용이다.

## 처음 한 번

아래 명령은 Theora checkout에서 실행한다. 본문의 `theora`는 빌드한 `.theora/bin/theora.exe`를 뜻한다 (PATH에 추가하지 않았다면 전체 실행 경로로 바꾼다). `<프로젝트 절대 경로>`와 `<이름>`은 대상에 맞게 바꾼다. foreground 실행 뒤의 명령은 다른 터미널에서 실행한다.

### 1. 빌드와 프로젝트 추가

```powershell
npm --prefix web ci
npm --prefix web run build
go build -o .theora/bin/theora.exe ./cmd/theora
.theora/bin/theora.exe project add "<프로젝트 절대 경로>" --name "<이름>"
.theora/bin/theora.exe project list
```

웹 빌드(`npm --prefix web run build`) 없이 `go build`한 바이너리는 컴파일되지만 `theora ui`가 `웹 빌드 없음` 오류로 시작을 거부한다.

대상은 기존 저장소나 빈 디렉터리여도 된다. 이름을 생략하면 디렉터리 마지막 이름을 쓴다. 통합 브랜치는 설정의 `project.branch`, 없으면 현재 HEAD 브랜치, 새 저장소면 `main`이다. `main`·`master`로 제한하지 않는다. 다른 브랜치를 고르려면 `--branch <이름>`, 현재 HEAD에서 새로 만들려면 여기에 `--new-branch`를 더한다. 선택 시 사용자 checkout도 전환하므로 먼저 작업 상태를 확인한다.

추가 뒤 확인할 것:

- 프로젝트 `.theora/config/theora.json`의 `project.branch`, 프로젝트 DB, 홈 `~/.theora/projects.json`의 목록 기록. 목록 기록이 WARN이면 `project list`로 실제 등록 여부를 확인한다.
- `.gitignore`의 `.theora/`와 필요할 때 생성된 `theora.gate.json` 초안. 기존 파일은 유지하고 없는 것만 만든다. Go·Rust·Node(test script)·Python 표지가 있으면 gate 초안을 생성·commit하며 표지가 없으면 검사 없음이다.
- 초기 commit은 `.gitignore`·`theora.gate.json`만 대상으로 하며 다른 사용자 staged 파일·작업 변경을 섞지 않는다. `.theora/`의 설정·DB·자격은 commit하지 않는다. 생성된 gate는 읽어 확인하고 필요한 수정은 통합 브랜치에 commit하여 upstream에도 반영한다. 엔진은 작업 파일이 아닌 커밋된 정의를 쓴다.

프로젝트 추가가 필요한 commit을 만들면 원격에도 게시하므로 네트워크·권한이 필요할 수 있다. 원격 head와 다르다는 안내가 나오면 사용자 변경을 보존하며 먼저 맞춘다. 불완전 upstream 경고는 추가 성공과 별개로 엔진 참가를 막는다. clone·경로 변경·목록 관리와 실패 경계의 상세는 [DESIGN §10.2](docs/core/DESIGN.md)를 본다. `project remove`는 목록에서만 빼고 디렉터리와 이력은 지우지 않는다.

### 2. 계정 연결과 엔진 켜기

콘솔의 계정 추가를 쓰거나 CLI로 로그인한다. 예의 `codex` 대신 `claude`·`xai`도 선택할 수 있다.

```powershell
.theora/bin/theora.exe login --provider codex
.theora/bin/theora.exe run --project "<프로젝트 절대 경로>"
```

로그인 안내의 URL을 사람이 브라우저로 열어 승인한다 (xAI는 출력된 코드도 입력). 자격은 프로젝트가 아닌 홈 `~/.theora/secrets/`의 `<provider>-auth.json`(첫 계정), `<provider>-auth-<n>.json`(두 번째부터, n≥2)에 0600으로 저장한다. Theora의 로그인은 외부 모델 CLI의 자격을 읽지 않는다. 계정 종류별 절차는 [DESIGN §8](docs/core/DESIGN.md)을 따른다. 로그아웃은 `theora logout --provider <provider> [--account <key>]`다.

`run`은 홈에서 등록 프로젝트 전체를 맡는 foreground 부모와 엔진 자식을 띄우고 콘솔 `http://127.0.0.1:7470/`을 재사용하거나 시작한다. 예의 `--project`는 콘솔 시작 프로젝트를 지정하며 엔진이 맡는 범위를 한 프로젝트로 좁히지 않는다. **`--start` 없는 냉기동은 실행 선택·자동시작을 비우고 대기한다.** 엔진이 켜졌다는 것과 Task가 선택됐다는 것은 다르다. Ctrl+C는 부모·자식을 종료하며 Task 범위의 stop과 다르다. `run --start`는 초기화 뒤 처음 들인 프로젝트 전체를 시작하므로 처음에는 위처럼 대기로 켜고 필요한 범위를 고르는 편이 명확하다 ([DESIGN §15.1](docs/core/DESIGN.md)).

콘솔 **설정 → 계정**, **설정 → Role·모델**에서 연결 계정과 구현자(`implementer`)·검토자(`reviewer`)의 provider/model/effort를 각각 설정·저장한다. 서로 상속하거나 codex로 자동 설정되지 않는다. 연결되지 않은 provider만 남거나 필수 역할이 미설정이면 엔진은 켜지지만 Task는 대기하며 `setup_needed`/받은편지함의 처음 설정에서 안내한다. 선택 역할 회고자·착륙 확인·사서는 키 생략 시 꺼짐이다. 일반 대화의 모델 선택과 Task 역할 설정은 별개다.

### 3. Goal 초안·검토·등록

**기본 경로 — 콘솔 대화.** 프로젝트를 고르고 대화에서 결과·대상·확인 방법·제외 범위를 정한 뒤 초안 작성을 요청한다. 설계자가 저장한 초안의 독립 설계 검토와 사람의 등록 요청은 별개다. 검토 PASS 뒤 등록을 요청하거나 준비된 초안을 등록한다. 등록 전 [운영 브리프 §2](docs/core/OPERATOR-BRIEF.md#2-goal-작성-체크리스트-등록-전)를 확인한다.

Goal을 처음 등록한 설계 대화가 아직 어느 Goal에도 연결되지 않았다면 그 Goal의 대화가 된다. 이후 다른 대화에서 갱신해도 바뀌지 않는다. 대화 없는 Goal에는 사람에게 묻는 첫 Task 질문이 올라오거나 그 Goal로 첫 메시지가 접수될 때 대화가 생긴다.

대화 등록은 **새 Task와 필요한 미완료 선행을 자동으로 시작 선택**한다 (자동시작 ON/OFF와 무관). 기등록 Goal(`G-<n>`) 갱신에서 새 Task가 없으면 기존 Task를 새로 시작하지 않는다. 등록 안내·Goal 보드·상태를 확인한다. 설계 검토 PASS만 요청한 경우에는 등록하거나 실행하지 않는다 ([DESIGN §20](docs/core/DESIGN.md#20-설계-대화)).

**선택 경로 — CLI JSON.** 아래를 Theora checkout의 `.theora/goal.json`에 저장한다. 대상 프로젝트 README에 한 줄을 추가하는 Task 하나의 예다. 새 카드에는 Goal·Task 모두 `id`를 적지 않으며 등록 시 엔진이 `G-1`·`T-1`부터 번호를 부여한다. CLI 등록 자체가 대화의 독립 설계 검토를 수행하지는 않지만 구현 뒤 gate·독립 검토는 동일하다.

```json
{
  "title": "첫 문서 변경",
  "spec": "README에 문서 자동화 안내를 추가한다. 통합 브랜치 upstream에 게시된 README.md에 안내 문장이 있는지 확인한다.",
  "tasks": [{
    "title": "README에 안내 한 줄 추가",
    "spec": "README.md 마지막에 '이 프로젝트는 Theora로 문서 변경을 자동화합니다.' 한 줄을 추가한다. 다른 내용은 바꾸지 않는다. upstream의 README.md에 이 문장이 있으면 완료다. 전체 검사는 gate가 한다.",
    "touches": ["README.md"], "allowed": ["README.md"]
  }]
}
```

```powershell
.theora/bin/theora.exe goal add .theora/goal.json --project "<프로젝트 절대 경로>"
.theora/bin/theora.exe start G-1 --project "<프로젝트 절대 경로>"
.theora/bin/theora.exe status G-1 --project "<프로젝트 절대 경로>"
```

CLI 등록은 현재 자동시작이 ON일 때 새 Task만 선택한다. 위의 대기 냉기동에서는 OFF이므로 등록 뒤 **명시적 start**가 필요하다. start는 필요한 미완료 선행도 포함하며, 등록만으로 기존 선택 범위가 넓어지는 것은 아니다. Task가 둘 이상이면 엔진이 마지막 Goal 검토 Task(`T-<m>`)를 붙인다. JSON 형식·필수 필드·deps·`related_goals`의 정본은 [DESIGN §10](docs/core/DESIGN.md#10-cli)이다. 관련 Goal 목록은 함께 읽을 문맥이지 실행 선행이 아니다.

## 멈춤·질문·재시작

받은편지함의 질문 줄, Task 상세의 질문, 보드의 답 대기 줄에서 **Goal 대화**를 열 수 있다. 같은 Goal의 Task 질문이 한 대화에 모인다. 답할 질문의 필요·이유·추천을 읽고 확정한 답을 보낸다. 모호하면 설계자와 뜻을 확인한다. 추천을 읽거나 알림을 숨긴 것만으로 답한 것이 아니다. 대화 표시가 아직 없으면 Task 상세에서 질문·추천·이유를 확인한다. 결정 근거는 콘솔 결정 목록·Task 결정 탭에서 읽을 수 있다.

일반 방향 지시는 `theora task tell G-<n>/T-<m> "<지시>"`(단일 `T-<m>`·프로젝트 접두 `<PREFIX>-<n>/T-<m>` 허용) 또는 Task 상세 작성란으로 보낸다. 빈 지시는 거부된다. 엔진이 프로젝트 초기화를 마친 뒤에는 첫 구현 run 전에도 저장되며 gate·review·merge 중 입력은 **다음 구현 본 요청까지 보관**한다. tell은 진행 중 attempt를 끊거나 수정 round를 강제하지 않고 done·closed를 다시 열지 않는다. 초기화 전 run 없는 Task의 tell 거부는 엔진 참가·초기화 상태와 구별해 확인한다.

미답 질문이 있으면 상세/tell 입력이 가장 이른 미답에 연결될 수 있으므로 **특정 질문의 답은 Goal 대화에서 어느 Task의 질문인지 확인해 보낸다.** 답은 설계자가 확정된 답을 답글과 함께 접수할 때 Task 입력이 된다. 접수는 환경 작업 성공·구현 반영·Task 성공이 아니다. 답·tell 자체는 사용자 stop·선택 해제를 풀지 않는다. 접수 여부는 Goal 대화에서, 다음 구현 요청에 전달됐는지는 Task 상세·로그에서 확인한다.

아래 CLI에도 빌드한 실행 경로와 `--project "<프로젝트 절대 경로>"`를 사용한다. 번호 인자에는 정본 `G-<n>`·`G-<n>/T-<m>` 외에 프로젝트 등록 접두 `<PREFIX>-<n>`과 단일 `T-<m>`도 쓸 수 있다.

| 목적 | 명령과 확인 |
| --- | --- |
| 일시정지·선택 해제 | `theora stop G-<n>` 또는 `theora stop G-<n>/T-<m>`. 지정 범위만 해제하며 함께 켠 선행까지 자동 정지하지 않는다. 프로젝트 전체 `theora stop`은 자동시작도 OFF로 저장한다. status에서 중단·정리 완료를 확인한다. |
| 이어 실행 | `theora start G-<n>` 또는 `theora start G-<n>/T-<m>`. 필요한 미완료 선행도 선택한다. start/stop 성공은 요청 접수이지 실제 실행·정리 완료가 아니다. |
| 닫기 | 실행 중이면 먼저 stop하고 정리를 확인한 뒤 `theora goal close G-<n> "<이유>"`. running Task가 있으면 거부하며 done은 두고 미완료 Task를 닫는다. **닫힘은 완료가 아니다.** |
| 닫힘 취소 | 닫힌 Task만 `theora task reopen G-<n>/T-<m>` 후 필요한 `theora start G-<n>/T-<m>`. 의존에 따라 ready/pending·attempt 0으로 열지만 미선택이며 자동 실행되지 않는다. 일반 blocked의 재시작과 다르다. |
| 등록본 수정 | 카드를 `theora goal show G-<n>`, 설계 본문을 `theora goal show G-<n> --design`으로 각각 읽고 거기서 시작하여 대화의 초안·검토·등록/갱신을 거친다. CLI는 `theora goal update <patch.json>`으로 바꿀 부분만 보낸다. Goal review 시작 뒤 design 변경은 거부되므로 필요하면 닫고 새 Goal로 설계한다. |

실행 제어 상세는 [DESIGN §4.4](docs/core/DESIGN.md), 입력·갱신은 [§10](docs/core/DESIGN.md)를 본다. 일반 소모 실패는 엔진의 실패 판단으로 새 attempt를 잇는다. 사람에게 매 오류마다 retry·명령 승인을 요구하지 않는다.

`status`에 부모 코드 변경·재시작 필요가 표시되면 `run` 부모를 재시작하고 실행 선택을 다시 확인한다. 자동 자식 교체와 부모 재시작은 다르다. roles·limits·tools.run_idle_timeout·retro는 다음 run부터 적용되고 열린 run은 시작 snapshot을 유지한다 ([DESIGN §11](docs/core/DESIGN.md)).

## 완료 확인

- 콘솔 Goal 카드와 `theora status G-<n>`에서 Goal `done` 및 마지막 Goal 검토 Task를 포함한 모든 Task의 `done`을 확인한다. Task 하나인 Goal은 그 Task의 독립 검토가 Goal 검토다. 여러 Task의 최종 검토 PASS는 수정·병합 없이 done일 수도 있다.
- 실제 게시 결과는 Task 상세·`MERGED_COMMIT`·성공 merge run 범위와 통합 브랜치 upstream을 대조한다. 사용자 checkout의 ff-only 전진은 별도의 최선 노력이며 자동으로 전진하지 못했다고 게시 실패인 것은 아니다. GitHub issue는 선택적인 사본이므로 그 생성·닫힘만으로 완료를 판단하지 않는다.
- `theora log G-<n>/T-<m> [--attempt n] [--run id]`, `theora usage G-<n>`와 실제 사용자 결과를 확인한다. 등록·설계 검토 PASS·닫힘·검사 없음은 완료나 검사 통과가 아니다. 후보 gate·독립 검토도 착륙 뒤 실제 사용 관찰을 대신하지 않는다.

운영 관찰의 담당·환경·근거와 **확인·실패·미확인** 구별은 [운영 브리프 §4](docs/core/OPERATOR-BRIEF.md#4-사용-확인)를 따른다. UI가 바뀐 Goal의 착륙 뒤 화면 검수도 같은 절에 있다.

## 시작이 거부될 때

| 메시지·상태 | 할 일 |
| --- | --- |
| 프로젝트 검증 실패 | 함께 출력된 원인을 모두 확인한다: 디렉터리·primary 저장소·통합 브랜치·경로 길이·대상 파일의 미커밋 변경. 사용자 변경을 임의로 지우지 않는다. |
| 원격과 head 불일치·게시 거부 | 로컬/원격 head와 작업 상태를 확인하고 원격과 맞춘 뒤 다시 추가한다. 강제 push로 우회하지 않는다. |
| upstream 불완전 | `project.branch`의 remote·merge·추적 ref를 사람이 맞춘다. 추가 성공과 엔진 참가 성공은 별개다. |
| 처음 설정·`setup_needed` | 콘솔 계정 탭과 필수 구현자·검토자 역할을 각각 설정한다. 로그인만으로 역할이 채워지지 않는다. |
| provider 인증 거부 | 해당 run의 오류와 계정 상태를 확인하고 사람이 로그인·자격을 바로잡는다. 토큰 원문을 대화·로그에 붙이지 않는다. |
| gate 없음 / gate 형식 오류·실패 | 없음은 미검사다. 필요한 검사 정의를 추가·commit한다. 정의 오류나 검사 실패는 원인을 고치며 검사를 빼서 통과시키지 않는다. |
| 엔진은 켜졌는데 작업 대기 | 실행 선택·미완료 선행·필수 역할·프로젝트 참가 상태를 함께 본다. 플래그 없는 냉기동은 대기가 정상이다. |

## 신뢰 경계

**신뢰하는 저장소에서 자기 계정으로 쓰는 도구다.** Task 역할의 `read_file`(path·paths)·`list_dir`·`search`는 절대 경로로 worktree 밖을 읽는다. 링크를 푼 실제 경로를 따르되 `~/.theora/secrets/`(링크 포함)는 거부하며 `~/.theora/config/`를 포함한 나머지 밖 경로는 읽는다. 절대 경로 목록은 이름을 거르지 않는다. 절대 검색은 Git checkout의 `git ls-files` 목록을 쓰고 `.gitignore`를 존중한다. 비밀 디렉터리 검색 루트는 Git 실행 전에 거부하고 비밀 대상을 가리키는 후보는 제외하여 개수를 표시한다. 허용된 검색 루트의 목록 실패는 Git 오류 원문과 `list_dir`·`read_file` 안내를 돌려준다. 상대 경로는 worktree 기준이고 부모 탐색·`.git`·`.theora` 조각·밖 링크는 거부한다. 쓰기는 worktree 안에서만 하며 절대 경로를 거부한다. 별칭·diff·lane·run의 경계는 별도다. Task에 필요한 밖 자료만 읽는다. Task 명령과 저장소의 빌드·테스트 스크립트도 사용자 계정의 OS 권한으로 돈다. 직접 위험 Git·`gh`·`theora` 명령의 고정 거부는 사고 예방이지 **OS sandbox나 계정 분리**가 아니다. 이름 변경·별칭·스크립트 내부 호출·SSH·로컬 bare 원격 쓰기까지 차단한다고 보장하지 않는다. Task 구현 명령에는 사람의 개별 명령 승인을 요구하지 않으며 **비서 대화의 PC 행동 판정·승인은 별도**다.

provider API에는 작업 자료가 전송되며 Git upstream에는 fetch·push, 선택적인 GitHub 연동에는 `gh`·release 조회가 있다. 판정기가 활성화되면 설정된 TypeSafe/Jev·로컬 서버·채팅 provider에도 판정 자료를 보낸다. MCP를 설정하면 사용자 지정 command/HTTPS 연결도 추가된다. 허용 host·전송 자료·보호의 상세는 [DESIGN §13](docs/core/DESIGN.md)을 확인한다. Theora 자신의 인증 처리는 자격을 홈의 자체 파일과 메모리에서 취급하고 로그·DB·콘솔 응답에 원문을 노출하지 않는다. 그러나 모든 Task 역할(특히 run이 없는 검토자·`cause`·`advisor`·회고자·사서)의 파일 읽기 도구는 `~/.theora/secrets/`(링크 포함)를 제외하면 사용자 계정으로 읽히는 PC 파일을 읽을 수 있다. 다른 저장소의 `.git`, 프로젝트 `.theora`의 저장 도구 출력·evidence·다른 Task worktree, Theora 홈의 `config/` 설정과 `~/.ssh`·`~/.codex`·`~/.claude` 같은 다른 도구의 자격 파일도 포함한다. OS 권한과 기존 이진 파일 거절은 남지만, 파일 도구가 읽은 자격 글은 가림 없이 모델 대화·이벤트와 그 결과를 담은 요청 기록에 남는다. OS sandbox가 없으므로 `run`이 있는 역할은 비밀 파일과 네트워크를 직접 쓸 수 있고, 링크 해석과 열기 사이의 링크 변경 경합도 남는다. 비밀을 Goal·대화·증거에 넣지 않으며 브라우저 로그인·계정/권한·비용 변경은 사람이 맡는다.

## 설정과 문서

| 위치 | 용도 |
| --- | --- |
| `~/.theora/config/theora.json` | PC 공통 일반 설정: 역할 provider/model/effort, limits, tools 등. 콘솔 설정도 여기에 저장한다. 파일 부재는 기본값이지만 잘못된 파일은 오류다. |
| `<프로젝트>/.theora/config/theora.json` | `project` 블록만: 통합 브랜치·선택적인 계약 경로. 일반 설정·자격 저장 위치가 아니다. |
| `~/.theora/config/` | 비밀 없는 일반 설정(`theora.json`)·설계 모델(`design-model.json`)·Jev 켜기/끄기(`judge.json`). |
| `~/.theora/secrets/` | 계정 자격·포털 세션·브라우저 프로필·잠금·계정 순서·크레딧·판정기 키(TypeSafe·Google)·MCP·telegram·push 키와 구독·`keys/`. |
| `<프로젝트>/.theora/data/core.sqlite3` | 프로젝트 Goal·Task·실행 기록. 계정 상태·사용량 관측은 홈 `~/.theora/data/`에 분리한다. |

모든 역할은 Theora 공통 하네스 계약(`roles/AGENTS.md`, 설정 `project.harness_contract`로 지정 가능)을 먼저 받는다. 프로젝트 `.theora/AGENTS.md`가 있으면 공통 계약 뒤에 프로젝트 규칙으로 더해진다. `.theora/roles/<role>/agent.md`와 `skills/`는 그 역할 디렉터리를 대신하며, 없으면 Theora 역할 계약을 쓴다. 대상 저장소 루트의 AGENTS.md·CLAUDE.md는 직접 읽지 않는다. 공통 계약을 읽지 못하거나 프로젝트 계약이 잘못되면 기본으로 물러나지 않고 오류다. 계약 구조는 [DESIGN §12](docs/core/DESIGN.md#12-역할), 설정은 [§11](docs/core/DESIGN.md#11-설정)을 본다.

알림은 콘솔 받은편지함에서 확인한다. 기기별 PWA push는 **설정 → 알림**에서 각 기기마다 켜고 테스트하며 서비스 수용과 실제 기기 수신을 구별한다 ([DESIGN §19](docs/core/DESIGN.md)).

`theora gate [--all] --project "<프로젝트 절대 경로>"`는 현재 tree의 gate를 설정 파일 없이도 실행하고 명령별 argv·exit code·stdout·stderr를 출력한다. 첫 실패에서 멈추며 모두 통과하면 exit 0, 명령 실패는 1, 파일 없음은 `검사 없음`과 exit 0, 잘못된 형식은 2다. 기본은 바뀐 선언·경로에 닿는 검사만 고르고, `--all`은 전체를 실행한다. **파일 없음의 exit 0은 검사 통과 증거가 아니다.** 정의 예는 [theora.gate.json](theora.gate.json), 후보/base와 병합/head의 정의 선택은 [DESIGN §6](docs/core/DESIGN.md)을 따른다. 이 저장소의 전체 검사는 gate가 한다.

[설계](docs/core/DESIGN.md) · [운영 브리프](docs/core/OPERATOR-BRIEF.md) · [구조 정책](docs/code-structure-policy.md)

## 참고 계보

- [Auto Relay](https://github.com/almightie0214/Auto-Relay): queue, wave/member, worktree, review/fix, rotation, salvage와 integration의 행동 참고
- [Igor-sir](https://github.com/almightie0214/igor-sir): 직접 provider protocol, durable conversation ledger, compaction, Tool authority와 RPC 경계 참고
- [Igor-Thrago](https://github.com/almightie0214/igor-thrago): Role routing, 공용 Tool model, UI, Task Graph, worktree와 provenance 참고
- [zvec-grep](https://github.com/zvec-ai/zvec-grep): local-first FTS/BM25/vector hybrid retrieval과 embedding model 배포 방식 참고

이들은 새 제품의 runtime dependency나 호환성 정본이 아니다. Igor Theora의 현재 문서와 구현이 유일한 authority가 된다.
