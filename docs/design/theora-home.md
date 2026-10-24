# 설정과 등록 목록을 홈 ~/.theora에 둔다 (theora-home)

PC에 Theora는 하나이고 그 홈은 `~/.theora`(사용자 홈의 `.theora`)다. 설정·자격·계정 순서·크레딧·MCP·판정기·Telegram·대화 모델 선택은 `~/.theora/config/`에, 등록 목록은 `~/.theora/projects.json`(지금 그대로)에, UI 변경 주소는 `~/.theora/ui-changes.addr`(지금 그대로)에, 계정 프로필 캐시는 `~/.theora/data/account-profiles.json`에, 언어는 `~/.theora/language.json`(ui-language 그대로)에 둔다. 바이너리도 관례상 `~/.theora/theora.exe`에 둔다. 프로젝트의 `.theora/config/theora.json`에는 그 프로젝트의 `project` 블록만 있다. 로그인·로그아웃은 프로젝트 없이 된다.

## 0. 결과

사용자 요청(2026-10-24): "igor-theora가 항상 모든 유저의 프로젝트 대상이라고는 정해지지 않았어." "엔진이야 뭐 설치위치에 따라 다를 수 있지 않을까?" "홈은 그냥 theora가 설치되어있는곳에 남겨야 하는거 아닌가?" "theora를 설치하게끔 해야하나...? 그냥 실행한 바이너리가 있는곳을 설치 위치로 놓으면 어떨까 싶은데." 이후 등록된 `ui-language`(언어를 `~/.theora/language.json`에 PC당 하나)와의 충돌을 두고 "애초에 theora를 멀티구동시킬 생각이 없는데"라고 했고, 홈을 `~/.theora`로 고정하고 바이너리를 거기 두는 안을 골랐다("1로 하자."). 설정은 어느 프로젝트의 것이 아니라 그 PC의 Theora 하나의 것이다. 이 Goal은 `in-place-binary` 뒤, `one-engine` 앞이다.

관측(2026-10-24):

- 설정·자격 파일은 `I:\project\igor-theora\.theora\config`에 있고 board-game은 `project.settings`로 그곳을 가리킨다. 설정 경로는 호출하는 곳마다 프로젝트 경로에서 구한다(`config.Load(projectFile)`, `config.SettingsDir(projectFile)`, cmd의 `settingsDir(project)`·`settingsFileIn`·`settingsPath`·`authPath`).
- 등록 목록(`projectRegistryFile`)·UI 변경 주소(change_hub.go)·언어(core/lang `Current`)는 이미 `os.UserHomeDir()`의 `.theora`를 쓴다.
- 계정 프로필 캐시는 프로젝트 `.theora/data/account-profiles.json`이다(console_profile.go).
- `login`은 프로젝트 설정을 읽은 뒤에만 실행된다(`dispatch`). 설정 저장 함수는 파일이 없으면 실패한다(roles.go `SaveRole`, limits.go `saveKeys`).

결과:

- **홈은 `~/.theora` 하나다.** core/config의 `config.HomeDir()`가 `os.UserHomeDir()`의 `.theora`를 돌려주고, 홈 아래 경로가 필요한 곳은 모두 이 함수를 부른다(지금 등록 목록·UI 주소가 각자 계산하던 것도 이 함수로 모은다). 사용자 홈은 환경 값에서 오므로 전역 가변 상태나 테스트 전용 함수가 필요 없다. 테스트는 `USERPROFILE`·`HOME`을 임시 폴더로 둔다.
- **설정은 홈 하나다.** `config.Load(projectFile)`은 `~/.theora/config/theora.json`의 `project` 밖 키와 프로젝트 파일의 `project` 블록을 합친다. 합성은 지금 공유 파일 규칙 그대로다(최상위 멤버 순서, 중복 객체 필드별 합침, 홈 파일의 `project`는 읽지 않음). 홈 파일이 없으면 §11 기본값이다. 프로젝트 파일의 `project` 밖 키와 `project.settings`는 모르는 키처럼 경로별 WARN 후 버린다. `config.SettingsDir()`는 인자 없이 `~/.theora/config`를 돌려준다. 설정 다시 읽기의 변경 판정은 지금처럼 두 파일 bytes의 hash다.
- **첫 저장이 파일을 만든다.** 설정 저장 함수들이 함께 쓰는 파일 읽기 경계에서 파일이 없으면 빈 객체(`{}`)를 원본으로 삼는다. 이미 함께 쓰는 필드 해석(`configFields`)과 검증은 그대로다. revision은 그 빈 원본의 hash이고, 저장은 디렉터리를 만들고 temp+rename으로 첫 파일을 게시한다.
- **설정 writer와 reader는 홈을 본다.** 콘솔·CLI의 모든 설정·자격 writer와 engine의 설정 읽기(`designer.go`·`design_review.go`, `openDesignMCP`, `providerAuthTime`)가 `~/.theora/config`를 쓴다. 엔진은 아직 프로젝트마다 돌지만 모두 같은 홈 설정을 읽는다(지금 `project.settings`로 공유하던 것과 같은 운영).
- **계정 프로필은 홈이다.** `accounts.state`와 사용량 관측은 엔진 provider가 프로젝트마다 쓰므로 `one-engine`까지 프로젝트에 둔다.
- **`project add`는 `project` 블록만 쓴다.** 홈 설정이 없으면 만들지 않는다(기본값으로 읽고 첫 저장이 만든다).
- **로그인·로그아웃은 프로젝트 없이 된다.** `login`·`logout`은 설정 없이 도는 명령으로 홈 `config/`에 쓰고, 등록된 모든 프로젝트와 `--project`/현재 프로젝트의 엔진에 wake를 보낸다.
- **새 사람용 문구는 번역 표와 함께 들어간다.** 이 Goal이 더하거나 바꾸는 화면·Telegram·받은편지함·CLI 문구는 등록된 `ui-language`의 규칙대로 `lang.Text` id로 쓰고, 같은 Task에서 `core/lang`의 en·ja·zh-Hans·zh-Hant 표에 함께 넣는다. `TestLanguageTables`가 빠진 번역을 검사한다.

확인 방법:

- 리뷰 전 필수:
  - `TestInstallHome`(cmd/theora, `USERPROFILE`·`HOME`을 임시 폴더로, 프로젝트는 다른 임시 폴더):
    - 홈 설정 파일이 없을 때 콘솔 역할 저장이 `~/.theora/config/theora.json`을 새로 만들고, API 키 저장이 홈 `config/`에 쓰이며 프로젝트 `.theora/config`는 바뀌지 않는다.
    - `project add`가 `project` 블록만 쓰고 등록이 홈 `projects.json`에 남는다.
    - 프로젝트 밖 폴더에서 `login` 가짜 흐름이 홈 `config/`에 자격을 쓰고 등록 프로젝트 엔진 endpoint로 wake를 보낸다.
    - 홈 설정을 바꾸면 설정 재로더가 새 판을 읽는다.
  - core/config `TestConfigParsing` 표: 홈 파일과 프로젝트 `project` 블록의 합성, 홈 파일 없음의 기본값, 프로젝트 파일의 다른 키·`project.settings`가 버린 키로 보고됨. `TestConfigWrites` 표: 없는 파일의 첫 저장과 그 revision.
  - 기존 cmd/theora·core/engine 계약이 임시 홈으로 통과한다. 전체 설정을 프로젝트 파일에 쓰던 테스트 fixture는 임시 홈의 `config/theora.json`에 쓰도록 바뀐다.
- 운영자 단계(evidence `.theora/evidence/theora-home/`), 홈은 `C:\Users\user\.theora`:
  - 등록 전: `C:\Users\user\.theora\config`를 `I:\project\igor-theora\.theora\config`를 가리키는 directory junction으로 만든다. 옛 코드와 새 코드가 같은 파일을 보므로 착륙과 자동 교체 사이에 자격 공백이 없다(자격을 복사하면 refresh token 회전으로 사본이 낡는다). igor-theora 파일이 홈 설정과 프로젝트 파일을 겸하는 동안 `project` 밖 키 WARN이 난다.
  - 착륙 뒤: 엔진과 UI를 끄고 junction을 실제 폴더로 바꾼다(파일 이동). igor-theora·board-game 설정 파일에 `project` 블록만 남기고 `.theora/data/account-profiles.json`을 홈 `data/`로 옮긴 뒤 igor-theora를 등록하고 UI와 엔진을 켠다. 옛 위치를 읽는 이행 코드는 없다.
  - 관측: 콘솔에서 역할 모델 하나를 바꾸면 `C:\Users\user\.theora\config\theora.json`이 바뀌고 두 프로젝트 엔진의 `settings reloaded` 로그가 같은 값을 보인다.

## 1. 부족한 것

1. 설정 디렉터리가 프로젝트에서 나온다. `config.SettingsDir`가 프로젝트 파일의 `project.settings`를 따라가고(`settingsTarget`), cmd의 `settingsDir`(project.go)과 engine의 `openDesignMCP`(designer.go)·`providerAuthTime`(provider.go)이 이를 부른다.
2. 설정 해석이 자기 파일과 공유 파일 합성이다(`config.Sources`·`ParseWith`, 설정 재로더 `settingsReader.reload`).
3. 홈 경로를 구하는 곳이 여럿이다(`projectRegistryFile`, change_hub.go의 주소 경로).
4. 설정 저장이 없는 파일을 만들지 못한다. core/config의 assistant.go·config.go·limits.go·mcp.go·models.go·retro.go·roles.go 저장 함수가 먼저 `os.ReadFile`한다.
5. 계정 프로필 캐시가 프로젝트에 있다(console_profile.go).
6. `project add`가 `project.settings` 또는 기본 설정 전체를 쓴다(project.go의 추가 절차).
7. `login`·`logout`이 프로젝트 설정을 요구하고 그 프로젝트만 깨운다(`dispatch`, `authenticate`의 `connectProjectWake`).
8. 위치를 규정하는 문서가 옛 위치를 적는다: DESIGN §3.2, §5, §8.1, §10, §11.1·§11.6, §12(판정기 자격), §13.2(자격), §18·§20(설정 디렉터리 문장), §19.4(Telegram 설정), OPERATOR-BRIEF(설정 파일 위치), TESTS.md `ConfigParsing`·`ConfigWrites`.

## 2. 설계

- `config.HomeDir()` 하나가 `~/.theora`를 정한다. `config.SettingsDir()`·`projectRegistryFile`·UI 주소·계정 프로필 경로가 이것을 쓴다. core/lang `Current`도 같은 위치를 쓰므로 바꾸지 않는다.
- `config.SettingsDir`는 인자를 없애고 cmd의 `settingsDir`·`settingsFileIn`·`settingsPath`·`authPath`도 프로젝트 인자를 뺀다. 호출자는 대부분 한 줄이 바뀐다.
- 저장 함수의 원본 읽기는 core/config 한 함수로 모은다. `login`·`logout`은 `dispatchSettingsFree`로 옮긴다.
- 문서 범위는 옮기는 경로 이름(`project.settings`, `.theora/config`, `*-auth.json`, `accounts.json`, `credits.json`, `mcp.json`, `judge.json`, `telegram.json`, `design-model.json`, `account-profiles`, `설정 디렉터리`)으로 docs 전체를 찾아 위치를 규정한 문장이 있는 파일 전부다.

## 3. 하지 않는 것

- 엔진 프로세스를 합치지 않는다(`one-engine`).
- `accounts.state`·사용량 관측 DB를 옮기지 않는다(`one-engine`).
- `theora ui`·`theora run`의 프로젝트 문맥은 바꾸지 않는다.
- PC에 Theora 여러 벌을 두는 경우, 실행 바이너리 위치에 따라 홈을 바꾸는 일, 설치 프로그램은 다루지 않는다.
- 옛 위치를 읽는 이행 코드를 두지 않는다.

## 4. Task

### home-move

부족한 것 1–8. 홈 함수, 설정 해석·저장, 경로, `project add`, `login`·`logout`, 문서를 한 번에 옮긴다. writer와 reader가 다른 위치를 보는 중간 판본이 생기지 않도록 한 Task로 둔다. 변경 허용 경로:

- `core/config`
- `core/lang`
- `core/engine/designer.go`
- `core/engine/design_review.go`
- `core/engine/provider.go`
- `core/engine/contracts_test.go`
- `cmd/theora`
- `docs/core/design/03-budgets.md`
- `docs/core/design/05-storage.md`
- `docs/core/design/08-providers.md`
- `docs/core/design/10-cli.md`
- `docs/core/design/11-config.md`
- `docs/core/design/12-roles.md`
- `docs/core/design/13-security.md`
- `docs/core/design/18-console.md`
- `docs/core/design/19-notify.md`
- `docs/core/design/20-design-chat.md`
- `docs/core/OPERATOR-BRIEF.md`
- `docs/core/TESTS.md`

읽을 절: DESIGN §3.2, §5, §8.1, §10, §11.1·§11.6, §12, §13.2, §19.4. 완료 조건: §0 확인 방법의 테스트, `TestLanguageTables`와 기존 core/config·core/engine·cmd/theora 계약이 통과한다. 생산 코드는 약 260줄(홈 함수 약 10, 설정 합성 약 90, 저장 원본 읽기 약 40, 명령·`project add` 약 70, 호출자 인자 제거 약 50의 한 줄 변경)이며 테스트 fixture를 임시 홈으로 옮기는 변경이 크다.
