# gate·run 자식이 OS 기본 환경 변수를 받는다 (child-os-env)

엔진 gate, 에이전트 `run` 도구, 에이전트 git 읽기가 띄우는 자식 프로세스는 OS·로그온 세션이 정하는 폴더 위치·사용자·locale 변수(Windows 시스템·프로필, POSIX 사용자·locale, XDG 기본 디렉터리)를 닫힌 이름 목록으로 받는다. 값은 부모 값 그대로다. 그래서 dotnet·node·python·git처럼 기본 폴더와 사용자 설정을 이 변수로 찾는 도구가 사용자 터미널과 같은 조건에서 돈다. provider 키·토큰 같은 그 밖의 사용자 정의 변수는 지금처럼 넘기지 않는다.

## 0. 결과

사용자 요청(2026-10-25): board-game 설계 대화에서 "그럼 theora쪽에 이 내용을 넣어서 개선하게끔 해줄래?" 이어서 이 세션에서 대화를 분석한 뒤 "1번(gate·run 환경 변수)과 2번(대화 압축 뒤 이어가기 실패)부터 .theora/drafts에 Goal 초안으로 써 줘."

관측(2026-10-24, board-game chat 2):

- 설계자 `run`으로 `game/`에서 `dotnet build BoardGame.sln`을 실행하면 복원 단계에서 `Failed to load NuGet settings. Value cannot be null. (Parameter 'path1')`이 나고 exit 1로 끝난다. 사용자 터미널에서는 같은 명령이 exit 0이고 `dotnet test`도 126개가 모두 통과한다.
- 설계자가 `cmd /c set`으로 보니 `run` 자식에는 `APPDATA`, `ProgramData`, `ALLUSERSPROFILE`, `ProgramFiles`, `ProgramFiles(x86)`, `HOMEDRIVE`, `HOMEPATH`가 없었다. 이 7개를 채우면 build와 test가 모두 exit 0이었다. 하나씩만 채우면 실패했다.
- `SystemDrive`도 없었다. `cmd /c`로 `%SystemDrive%`가 들어간 경로를 다루자 글자 그대로 된 `%SystemDrive%\ProgramData\Microsoft\Windows\Caches` 빈 폴더가 board-game 저장소 맨 위에 생겼다.
- 엔진 gate와 에이전트 `run` 도구는 `core/gate`의 `commandEnvironment` 하나로 자식 환경을 만든다(`gate.Run`, `gate.Start`). 허용 목록은 `PATH HOME USERPROFILE SystemRoot LocalAppData TEMP TMP TMPDIR`와 Go·proxy·인증서 변수다. 그래서 board-game에 평범한 `dotnet build` gate를 두면 Task마다 복원 단계에서 실패한다. 사용자는 Theora가 고쳐질 때까지 board-game Goal 등록을 미루기로 했다.
- 목록은 도구가 실패할 때마다 하나씩 늘었다. `LocalAppData`는 Go build cache가 없다는 gate 실패(p1-t09 증거) 뒤에 더해졌다. 이 방식을 이어 가면 dotnet·node·python마다 또 변수를 하나씩 더하게 된다.
- 에이전트 git 읽기(`commandExecutor.ReadGit`)는 따로 더 작은 목록(`PATH HOME USERPROFILE SystemRoot TEMP TMP TMPDIR`)을 쓴다.
- DESIGN §6.6은 "환경 상속 allowlist는 §13을 따른다", §13은 "환경 allowlist는 §6을 따른다"라고 서로 미룬다. 무엇을 왜 넘기는지 적은 곳이 없다.

결과:

- **자식 환경은 한 함수가 닫힌 이름 목록 하나로 정한다.** 접두나 패턴으로 고르지 않고, 목록에 적힌 이름만 넘긴다. 접두로 고르면 `LC_PROJECT_TOKEN` 같은 임의의 사용자 정의 이름이 섞여 들어가기 때문이다.
- **목록에 넣는 기준은 하나다.** OS나 로그온 세션이 정하는 값으로서 시스템·사용자 폴더의 위치, 사용자·컴퓨터 이름, locale·시간대, 셸·실행 파일 탐색을 알려 주는 변수만 넣는다. 특정 도구의 설정이나 자격으로 가는 통로는 넣지 않는다. 이름을 더할 때는 실패한 도구가 요구했다는 이유가 아니라 이 기준으로 판단하고, §6.6의 표를 고친다. 아래 범주는 이 기준에 맞는 이름을 출처별로 묶은 것이다.
  1. **Windows 시스템·프로필 변수**: Windows가 로그온 세션의 환경 블록에 넣는 시스템 폴더·프로필·셸 변수다. `ALLUSERSPROFILE APPDATA LOCALAPPDATA ProgramData ProgramFiles ProgramFiles(x86) ProgramW6432 CommonProgramFiles CommonProgramFiles(x86) CommonProgramW6432 SystemDrive SystemRoot windir ComSpec PATHEXT HOMEDRIVE HOMEPATH USERPROFILE USERNAME USERDOMAIN COMPUTERNAME PUBLIC OS PROCESSOR_ARCHITECTURE PROCESSOR_IDENTIFIER NUMBER_OF_PROCESSORS`
  2. **POSIX 사용자·locale 변수** (POSIX.1-2024 Base Definitions 8장): `HOME LOGNAME SHELL TZ LANG LANGUAGE NLSPATH LC_ALL LC_COLLATE LC_CTYPE LC_MESSAGES LC_MONETARY LC_NUMERIC LC_TIME`. 여기에 POSIX 밖이지만 같은 기준에 맞는 `USER`와 glibc locale 범주 `LC_ADDRESS LC_IDENTIFICATION LC_MEASUREMENT LC_NAME LC_PAPER LC_TELEPHONE`을 더한다. 같은 장의 `TERM`·`COLUMNS`·`LINES`는 화면 변수라서 넣지 않는다(아래).
  3. **XDG 기본 디렉터리 변수** (freedesktop XDG Base Directory 명세): `XDG_CONFIG_HOME XDG_CACHE_HOME XDG_DATA_HOME XDG_STATE_HOME XDG_RUNTIME_DIR XDG_CONFIG_DIRS XDG_DATA_DIRS`. git 같은 도구가 이 값으로 사용자 설정을 찾기 때문에 빠지면 터미널과 다른 설정을 읽는다.
  4. **실행 공통**: `PATH TEMP TMP TMPDIR`.
  5. **명시적 예외**: Theora 개발 toolchain인 Go의 `GOPATH GOCACHE GOMODCACHE GOFLAGS GOTOOLCHAIN GOPROXY`와 네트워크 설정 `HTTPS_PROXY HTTP_PROXY NO_PROXY SSL_CERT_FILE`. 둘 다 지금 넘기는 값이고, 표준 범주가 아니라 Theora 자신의 gate와 네트워크 접근에 필요한 예외로 따로 적는다.
  6. **호출자가 정한 값**: 실행별 `TMP·TEMP·TMPDIR`, candidate gate의 `THEORA_BUDGET_FILE`. `THEORA_BUDGET_FILE`은 부모에서 읽지 않는다.
- 부모에 없는 이름은 건너뛴다. 운영체제별로 나누지 않고 한 규칙을 쓴다.
- 그 밖의 변수는 넘기지 않는다. 엔진 프로세스 환경에는 provider 키·토큰이 있을 수 있는데, gate와 모델이 고른 명령에는 그 값이 필요 없기 때문이다.
- 넣지 않는 범주와 그 이유도 §6.6에 적는다.
  - 터미널·화면 변수(`TERM`, `COLUMNS`, `LINES`, `DISPLAY`, `WAYLAND_DISPLAY` 등): 자식은 창 없는 배경 프로세스이며 tty나 화면이 없다.
  - 인증 agent 변수(`SSH_AUTH_SOCK`, `GPG_AGENT_INFO` 등): 사용자 자격으로 가는 통로라서 넘기지 않는다.
  - 도구별 위치 변수(`DOTNET_*`, `NUGET_*`, `NODE_*`, `PYTHON*` 등): 이 도구들은 위 범주만 있으면 기본 위치를 찾는다. 사용자가 이런 변수로 기본 위치를 바꿔 둔 경우 자식은 기본 위치를 쓴다. 이것이 이 규칙의 한계다.
- Windows 환경 변수 이름은 대소문자를 가리지 않는다. 지금 목록의 `LocalAppData`는 범주 1의 `LOCALAPPDATA` 하나로 바꾼다. 같은 이름이 두 번 들어가지 않는다.
- 에이전트 git 읽기도 같은 함수로 환경을 만들고, 그 뒤에 지금의 `GIT_TERMINAL_PROMPT=0`, `GIT_CONFIG_NOSYSTEM=1`을 붙인다.
- DESIGN §6.6이 이 규칙·표·이유를 소유한다. §13은 §6.6을 가리키기만 한다.
- MCP 서버(사용자 환경 + mcp.json env, §13)와 엔진 자신의 git·`gh` 실행(`gitops`)은 바꾸지 않는다.

확인 방법:

- 리뷰 전 필수: `TestGateEnvironment`(core/gate)는 기대 이름을 생산 코드의 표에서 가져오지 않고 테스트 안에 따로 적는다. 범주마다 대표 이름을 `t.Setenv`로 채운 뒤, 자식 환경에 그 값이 그대로 있는지 확인한다.
  - 범주 1: `SystemDrive APPDATA ProgramData ALLUSERSPROFILE ProgramFiles(x86) HOMEDRIVE HOMEPATH ComSpec PATHEXT LOCALAPPDATA`
  - 범주 2: `LANG LANGUAGE NLSPATH LC_CTYPE LC_MESSAGES LC_PAPER`
  - 범주 3: `XDG_CONFIG_HOME XDG_CACHE_HOME`
  - 목록 밖의 `SECRET`·`THEORA_LIVE`·`TERM`·`SSH_AUTH_SOCK`·`DOTNET_ROOT`, `LC_`로 시작하지만 목록에 없는 `LC_PROJECT_TOKEN`, 부모의 `THEORA_BUDGET_FILE`은 빠진다.
  - 호출자 덮어쓰기(TMP·TEMP·TMPDIR·`THEORA_BUDGET_FILE`·Go 변수)는 그대로 적용되고, 같은 이름이 두 번 나오지 않는다.
  - 값은 `t.Setenv`로 주므로 어느 OS에서 돌려도 같은 결과다. 지금 코드에서는 범주 1·2·3 단언이 실패한다.
- 착륙 뒤 운영자 관측(evidence `.theora/evidence/child-os-env/`): 엔진을 새 바이너리로 재시작한 뒤 board-game 설계 대화의 `run`으로 `game/`에서 `dotnet build BoardGame.sln`과 `dotnet test tests/BoardGame.Core.Tests.csproj`를 실행해 둘 다 exit 0임을 원문으로 남긴다. `cmd /c echo %SystemDrive%`가 `C:`를 낸다.

## 1. 부족한 것

1. 자식 환경 허용 목록이 표준 범주가 아니라 실패한 도구가 요구한 이름(Go 변수, `LocalAppData`)으로 자라 왔다(`commandEnvironment`). 그래서 Windows 시스템·프로필 변수 대부분(`APPDATA`, `ProgramData`, `ALLUSERSPROFILE`, `ProgramFiles*`, `SystemDrive`, `HOMEDRIVE`, `HOMEPATH`, `ComSpec`, `PATHEXT` 등), POSIX locale 변수(`LANG`, `LC_*`), XDG 기본 디렉터리 변수가 빠져 있다.
2. 에이전트 git 읽기가 따로 목록을 둔다(`commandExecutor.ReadGit`). 같은 결정이 두 곳에 있다.
3. 넘기는 기준과 이유가 DESIGN에 없다. §6.6과 §13이 서로를 가리킨다.
4. `TestGateEnvironment`는 비밀 값이 빠지는 것과 덮어쓰기만 본다. 표준 범주 변수가 넘어가는지는 보지 않는다.

## 2. 설계

- `core/gate/gate.go`: `commandEnvironment`를 `Environment(overrides map[string]string) []string`로 내보낸다. 닫힌 이름 표 하나(범주 1–5와 `THEORA_BUDGET_FILE`)만 읽는다. 지금처럼 이름마다 `os.LookupEnv`를 부르고 접두 검색은 하지 않는다. 호출자 덮어쓰기는 지금처럼 같은 이름의 부모 값을 대신한다. `THEORA_BUDGET_FILE`은 부모에서 읽지 않고 덮어쓰기 값만 쓴다. `gate.Run`과 `gate.Start`가 이 함수를 쓴다.
- `core/agent/search.go`: `commandExecutor.ReadGit`가 자체 목록 대신 `gate.Environment(nil)`을 쓰고 git 변수를 덧붙인다. `core/agent`는 이미 `core/gate`를 import한다.
- `docs/core/design/06-gate.md` §6.6: 닫힌 목록이라는 것과 이름을 넣는 기준, 범주와 출처(POSIX 판본 포함), 이름 목록, 명시적 예외, 넣지 않는 범주와 이유·한계, 대소문자 규칙, 에이전트 git 읽기도 같은 함수라는 것을 적는다. `docs/core/design/13-security.md`의 "환경 allowlist는 §6을 따른다"는 §6.6 참조로 둔다.
- `docs/core/TESTS.md` `GateEnvironment`: "gate 자식은 표준 범주(Windows 시스템·프로필, POSIX 사용자·locale, XDG 기본 디렉터리)와 실행 공통·명시적 예외 변수만 상속하고 …"로 고친다.

## 3. 하지 않는 것

- 부모 환경 전체를 넘기고 비밀로 보이는 이름만 빼는 방식은 쓰지 않는다. 키 이름은 정할 수 없어서 새 비밀이 새어 나갈 수 있다.
- 설계자가 말한 "run 환경에서 `git`이 PATH에 없다"는 관측은 이 Goal에서 다루지 않는다. PATH는 지금도 부모 값을 그대로 넘기므로 원인이 엔진 프로세스 자신의 PATH에 있을 수 있고, 확인하지 못했다.
- 이미 생긴 board-game의 `%SystemDrive%` 빈 폴더는 사용자가 지운다(board-game 대화에서 안내함).

## 4. Task

### child-env

부족한 것 1–4. 변경 허용 경로:

- `core/gate/gate.go`
- `core/gate/contracts_test.go`
- `core/agent/search.go`
- `docs/core/design/06-gate.md`
- `docs/core/design/13-security.md`
- `docs/core/TESTS.md`

읽을 절: DESIGN §6.6, §13. 완료 조건: `TestGateEnvironment`(core/gate)가 통과한다. 생산 코드는 약 25줄로 본다.
