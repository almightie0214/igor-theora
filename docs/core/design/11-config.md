## 11. 홈 설정과 프로젝트 설정

프로젝트 파일 `<프로젝트>/.theora/config/theora.json`은 `project` 블록만 담는다.

```json
{
  "project": {"branch": "main"}
}
```

일반 설정 파일 `~/.theora/config/theora.json`은 아래처럼 `project` 밖 키를 담는다. 두 예제는 서로 다른 파일이며, 홈 파일이 없으면 아래 기본값으로 읽고 첫 저장이 파일을 만든다.

```json
{
  "roles": {},
  "models": {"shown": []},
  "retro": {"every": "1d", "at": "09:00"},
  "cache": {"chat_minutes": 10},
  "limits": {"shared_paths": ["docs/"],
             "max_parallel_tasks": 2, "max_fix_rounds": 2, "compaction_percent": 50,
             "human_wait": "20m",
             "no_progress_window": 4,
             "provider_backoff_initial": "1m", "provider_backoff_max": "30m"},
  "tools": {"run_idle_timeout": "30m"}
}
```

### 11.1 로드·기본값과 경로

PC에 Theora 홈은 사용자 홈의 `~/.theora` 하나다. `config.HomeDir()`가 `os.UserHomeDir()` 아래 `.theora`를 정하며 홈 아래 경로의 계산은 이 함수를 쓴다. `config.SettingsDir()`는 프로젝트 인자 없이 홈의 `config` 디렉터리를 돌려준다. 바이너리도 관례상 `~/.theora/theora.exe`에 두지만 실행 파일 위치로 홈을 바꾸지 않는다. 자격과 실행 중 별도로 적용하는 파일은 §11.6에 둔다. `config.Load(projectFile)`은 프로젝트 파일의 `project`와 홈 `config/theora.json`의 `project` 밖 키를 합쳐 기본값을 채운 뒤 검증한다. `Parse`는 주어진 바이트만 해석한다. JSON object 하나만 받으며 아는 키의 null·잘못된 값은 설정 오류(exit 2)다. 모르는 키는 버리고 설정 다시 읽기(첫 tick 포함)가 경로마다 WARN `config unknown key`를 남긴다. 필드를 없애는 변경이 운영 파일 수동 정리를 요구하지 않게 하기 위해서다. engine의 주기 tick 설정은 없다.

`theora project add`는 `project.branch`만 담은 프로젝트 파일을 만들며 계약 경로를 고정하거나 홈 설정을 만들지 않는다. curator·retro·checker·librarian 역할, judge·assistant는 생략 시 각 기본 동작을 쓰고 나머지 일반 설정은 위 기본값을 쓴다. 실행·gate 파일 등록 절차는 [§10](10-cli.md)을 따른다.

Task 병합·설계 발행·위키 게시는 완전한 upstream에 non-force push하는 한 경로를 쓴다. 원격 설정이 없으면 로컬 bare origin을 upstream으로 준비한다(§9.4). 설정에 남은 `project.landing`과 `roles.briefer`는 다른 모르는 키와 같이 경로를 모아 버리며 엔진 참가를 막지 않는다. `roles.briefer`의 값은 역할 검증·상속에 쓰지 않고 설정 저장에서도 제거한다. `limits.max_total_tokens`·`limits.max_run_duration`·`limits.max_attempts`도 값 종류와 관계없이 모르는 키로 경고 후 버리고 저장에서 제거한다. 남은 설정을 유지하며 운영 파일의 수동 정리를 요구하지 않는다. 누적 토큰·실행 시간은 종료 권한이 아니며 무제한을 나타내는 숫자나 설정은 두지 않는다. 나머지 설정과 역할 상속은 유지한다.

`project.path`는 설정 파일에 쓰지 않는다. 프로젝트 경로의 정본은 설정 파일의 위치이며 `<프로젝트>/.theora/config/theora.json`이 있는 곳이 그 프로젝트다. 그래서 파일에 `project.path`가 있으면 모르는 키처럼 경로별로 버리고(§11.1), 폴더를 옮기거나 통째로 복사해도 새 위치가 프로젝트 경로다. `project.role_contracts`는 절대 경로, branch는 비어 있지 않아야 한다. 기본 역할 경로와 하네스는 하나의 출처 판정을 쓴다. `core/config.BuildSourceRoot`는 링크 시점 `-X`로 지정하는 문자열이며 실제 소스 경로를 컴파일 상수나 생성 파일에 넣지 않는다. 컴파일 경로와 계약 출처를 분리하기 위해 비어 있지 않은 주입값은 절대 경로일 때만 정리해서 소스 루트로 쓴다. 상대 주입값은 소스 루트로 인정하지 않고 내장 계약을 쓰며, 주입값이 비었을 때만 기존 `runtime.Caller`의 절대 파일 경로에서 checkout을 찾는다. 대상 프로젝트의 cwd나 AGENTS.md를 대체 출처로 쓰지 않는다. 선택한 빌드 소스 Theora checkout 아래에 내장 FS의 모든 파일이 같은 상대 경로의 읽을 수 있는 일반 파일로 있을 때만 그 checkout의 `roles/`·`AGENTS.md`를 쓴다. 루트가 없거나 비어 있거나 역할·tool·skill 중 하나라도 빠졌으면 바이너리에 담은 계약을 쓴다. 필수 목록은 별도로 두지 않고 내장 FS에서 얻는다.

직접 Go 컴파일 명령의 준비는 `config.GoBuildArgs`가 소유한다. 호출자는 실제 실행 디렉터리·argv·자식 환경을 넘기고 준비된 argv 또는 오류만 받으며 config는 프로세스를 실행하지 않는다. 실제 module이 `github.com/almightie0214/igor-theora`인 checkout의 `go build`·`test`·`run`·`vet`와 컴파일 산출물을 요구하는 `list`만 `-trimpath` 및 `-X github.com/almightie0214/igor-theora/core/config.BuildSourceRoot=<실제 소스 루트>`를 조합한다. 하위 명령 앞 또는 바로 뒤의 `-C`·`-C=`는 이동한 디렉터리에서 루트를 찾으며, 이동 옵션이 첫 플래그로 남도록 그 뒤에 빌드 옵션을 조합한다. 다른 module·비Go·비컴파일 명령은 그대로 둔다. 패키지·테스트 선택·timeout·race·tags·출력 경로와 기존 `-ldflags`의 `BuildRevision`·다른 링크 옵션을 보존하고 공백 경로·분리/등호 형식·반복 준비를 처리한다. `list`의 컴파일 여부는 환경 또는 기본 사용자 Go 설정에서 읽은 유효 `GOFLAGS`를 먼저 적용하고 명시 argv로 덮어쓴 `-export`·`-compiled` 값으로 판정한다. 둘 다 꺼져 있으면 빌드 옵션을 조합하지 않아 비컴파일 명령의 의미를 보존한다. 상속 `GOFLAGS`와 기본 사용자 Go 설정을 지우거나 쓰지 않으며 안전한 조합 또는 실제 디렉터리를 확정할 수 없으면 대상 Theora 빌드를 명시적인 오류로 중단한다. 컴파일 식별에서 worktree 절대 경로를 빼고 계약 출처만 링크에 남겨 기존 GOCACHE를 공유한다. 새 캐시 위치·설정이나 shell 래퍼는 만들지 않으며 소스·Go 버전·빌드 의미가 다르면 산출물도 구별된다. stack trace의 파일명은 모듈 경로가 될 수 있지만 기본 계약은 주입한 checkout을 사용한다.

프로젝트 파일의 `project` 밖 키와 `project.settings`는 모르는 키처럼 경로별 WARN 후 버린다. 홈 파일의 `project`는 대소문자 표기와 무관하게 읽지 않으며, 프로젝트 파일의 `PROJECT`도 `project`로 알아본다. 병합은 두 파일의 최상위 멤버를 문서 순서대로 옮기되 중복 키를 압축하지 않아 중복 객체를 필드별로 합쳐 읽는다. 그래서 `limits`를 두 번 쓴 홈 파일의 두 한도가 모두 남고 프로젝트 파일의 두 번째 `project` 객체도 첫 객체의 `branch`를 지우지 않는다. 홈 파일이 없으면 빈 객체로 합쳐 기본값을 쓰지만, 존재하는 파일이 빈·null·JSON object가 아닌 경우나 읽기 오류는 설정 오류이며 기본값으로 숨기지 않는다. 한 홈 설정이 모든 프로젝트에 적용되며 각 엔진의 적용 시점은 §11.6을 따른다. 프로젝트 DB는 각 프로젝트의 `.theora/data/`에 분리하고, 계정 상태 `accounts.state`와 사용량 관측 DB는 홈 `~/.theora/data/`에 둔다. 계정 프로필 캐시도 홈 `~/.theora/data/account-profiles.json`에 둔다.

`project.harness_contract`는 비어 있거나 절대 경로다. 생략하면 `DefaultHarness()`가 위 출처의 `AGENTS.md`를 가리키며 대상 프로젝트의 AGENTS.md로 대체하지 않는다. 명시한 빈 값도 유지한다. 내장 계약은 파일 경로와 내용의 SHA-256 앞 12자를 digest로 삼아 홈 `contracts/<digest>/`에 한 번 푼다. 완전한 폴더가 있으면 다시 쓰지 않는다. 없으면 같은 부모의 고유 임시 폴더에 전부 쓴 뒤 rename으로 게시한다. 동시 게시에서 다른 프로세스가 먼저 완전한 폴더를 게시했으면 그것을 쓰고 자기 임시 폴더를 지운다. 게시 실패는 오류이며 기본 하네스는 빈 값이다. 판본별 폴더는 실행 중인 파일을 덮어쓰지 않고 옛 폴더도 지우지 않아 판본마다 수백 KB가 쌓일 수 있다. 자동 재빌드의 완전한 소스 checkout은 `.theora/worktrees/build`다. 그 내용은 마지막 맞추기를 시도한 head여서 실행 바이너리와 판본이 다르거나 섞일 수 있지만 파일이 빠지면 내장 계약을 쓴다(§15.4). 프로젝트 `.theora/AGENTS.md`가 설정 경로보다, `.theora/roles/<role>/`가 해당 역할의 role_contracts보다 우선한다. run 시작에 harness 경로도 프로젝트 파일도 없거나, 프로젝트 파일이 없어 선택된 설정 harness 파일이 일반 파일이 아니거나 읽을 수 없으면 설정 오류이며 홈 엔진은 그 프로젝트를 맡지 못한다. 매 agent run에 복사 없이 읽고 읽기 불가·디렉터리·링크인 프로젝트 계약은 오류이지 기본 계약으로 물러날 이유가 아니다. 탐색·길이·WARN의 정본은 [§7.7](07-agent.md)이다.

`limits.human_wait`의 기본값은 20분이며 생략과 명시한 양수 duration을 구분한다. 0·음수·잘못된 duration·숫자·null·duration 표현 범위 초과는 설정 오류다. 사람 답 대기만을 위한 준비 설정으로, 검토자 실행이나 일반 명령의 한도로 쓰지 않는다.

gate는 프로젝트에 커밋된 `theora.gate.json`에서 읽는다([§6](06-gate.md)). 대화 모델은 방과 입력 snapshot이 소유하며 설정 역할로 두지 않는다.

근거 구현: [로드·기본값·검증](../../../core/config/config.go), [역할 검증·창](../../../core/config/context.go), [프로젝트 등록](../../../cmd/theora/project.go).

### 11.2 역할 목록과 모델 창

`roles.<role>`은 object(길이 1) 또는 비어 있지 않은 배열이다. 배열 순서가 요청 우선순위다. object와 배열의 각 항목에는 provider·model·effort를 모두 직접 쓰며 기본값이나 부모에서 채우지 않는다. 빠진 필드·빈 문자열·공백은 그 필드 이름을 담은 오류다. provider는 `core/config.Providers` 허용 목록(등록 표와 같다, §8.1)의 이름만 허용한다. 빈 배열·같은 (provider,model) 중복도 오류다. 설정 역할은 implementer·reviewer·maestro·curator·retro·checker·librarian 일곱이다. 홈 설정에 roles가 없으면 세 필수 역할(implementer·reviewer·maestro)은 모두 미설정이며 특정 provider를 요구하지 않는다. 역할 집합의 JSON 직렬화와 전체 설정 저장은 빈 역할 키를 생략하므로 빈 설정이나 일부 역할만 로드한 설정도 저장 후 같은 역할 의미로 다시 읽힌다. 미설정을 필수 필드가 빈 명시 object로 쓰지 않는다. 모델/effort 값의 실제 수용 여부와 계정·모델 전환은 [§8](08-providers.md)을 따른다.

상속은 설정 로드의 `inheritRoles` 하나가 소유한다. maestro의 부모는 implementer이며 키가 없으면 부모 목록 전체를 받고, object면 필수 필드를 직접 적은 길이 1, 배열이면 상속 없음이다. reviewer는 implementer를 상속하지 않고 생략하면 미설정이다. implementer만 적으면 maestro도 그 값을 받지만 reviewer는 미설정이다. 선택 Curator·Retro·Checker·Librarian은 키 없음이면 끄고, object와 배열의 필수 필드도 직접 쓴다. 선택 역할 object의 생략 `service_tier`만 reviewer 첫 항목에서 상속하며, reviewer가 미설정이면 빈 값이다. 명시 tier와 배열은 상속하지 않는다. 선택 역할의 선택 필드는 검토자 설정을 기준으로 해석하되 조율자 설정과 실행은 독립적으로 유지한다. 역할의 책임은 [§12](12-roles.md)을 따른다. librarian의 콘솔 이름은 `사서`이며 다른 선택 역할과 같이 저장·해제하고 모델 창·fallback을 해석한다. curator가 없으면 로컬 digest를 갱신하는 curate run을 열지 않을 뿐 짝 기록과 교훈 주입은 계속한다. checker의 콘솔 이름은 `착륙 확인`이며 모델의 끄기를 고르면 역할 키를 삭제한다. checker도 다른 역할과 같은 모델 창·한도를 쓰고 `check` stage의 모델과 인증 대기는 checker의 provider·fallback 목록을 따른다.

`service_tier`는 선택 문자열(기본 빈 값)이다. 빈 값·`default`는 Fast 끔으로 모든 provider에 허용하고 요청 키를 생략한다. 그 밖은 Codex 역할에만 허용하고 값은 검증·변환하지 않고 전달한다(예: `priority`). object 상속에서 키 생략만 상속이며 명시적 빈 문자열·default는 상속 해제다. 로드는 빈 문자열을 default로 바꾸지 않는다.

역할 항목에는 창 필드가 없다. 창의 정본은 모델마다 `models.capabilities`의 `context_tokens` 하나다. run 시작과 설정 다시 읽기에서 항목별로 **`models.shown`에 있는 저장 능력의 양수 창 → 그 provider 카탈로그 양수 창 → 코드 표** 순으로 정한다. provider별 카탈로그 필드는 §8.3을 따른다. 엔진 실행 판에서는 먼저 `fileProvider`가 읽을 수 있는 연결 계정이 없다고 답한 provider 항목을 빼고 남은 항목의 창을 푼다. 연결 여부는 계정 순서 전체에서 로드 가능한 자격이 하나라도 있는지로 판단하며, 앞 계정의 읽기·형식 오류가 뒤의 정상 계정을 가리지 않는다. 이 연결 확인은 rejected·소진 여부와 무관하며 해당 상태를 해제하지 않는다. 남은 항목이 처음부터 없으면 설정 오류가 아니라 미설정 역할이다. 이 제외는 저장 설정을 바꾸지 않으며 비교 arm 고정·콘솔 역할 저장에는 적용하지 않는다. 남은 역할 목록에 쓰인 provider마다 한 번 조회하고 실패는 INFO 후 표로 간다. 카탈로그는 provider별 map이며 같은 모델 이름이라도 다른 provider의 창을 쓰지 않는다. 표는 `gpt-6.1-sol` 1,050,000, `grok-4.7` 500,000, 접두 `claude-opus-` 1,000,000이다. 각 항목의 값·출처(catalog/table, 저장 능력도 catalog)·service_tier를 INFO `role context window`로 남긴다. 계정 있는 항목에서 창을 모르는 항목은 WARN `role context window unknown`(role·index·provider·model) 후 그 역할의 모델 사슬에서 빼고, 계정 있는 항목이 있었으나 모두 창을 모르면 오류(exit 2)다.

역할 창(`engine.Role.ContextTokens`)은 남은 첫 항목의 값이고, 각 fallback 항목은 자기 창을 실행 사슬에 실어 보내는 모델의 창으로 쓴다. 시작선과 compaction 판정은 그 요청을 받을 모델의 창으로 한다([§7](07-agent.md)). 창을 모르는 항목은 실행 사슬에서 빠지고, 계정 있는 항목이 있었으나 모두 창을 모르면 실행이 실패한다. 남은 첫 항목이 주 모델, 나머지가 대체 순서다. 일반 Task에 저장된 다음 attempt 모델 계획이 있으면 그 snapshot의 선택 항목이 주 모델이며 순환한 나머지가 대체 순서다(§8.4). 이는 설정 파일이나 다른 역할을 바꾸는 것이 아니라 해당 attempt의 구현 모델 계획만 고정한다. 계획 없는 attempt는 기존 역할 해석을 따르고 비교 arm 메타는 변하지 않는다. 비교 arm은 항목을 빼지 않고 창을 모르는 항목이 있으면 거부한다. 콘솔 역할 저장은 같은 창 해석을 먼저 검사해 미확인이면 400과 role·index·model 안내를 주며 파일을 쓰지 않는다. provider별 카탈로그와 표시 metadata는 §8.3이 소유한다.

### 11.3 limits·tools·캐시·표시·회고

limits의 max_parallel_tasks·max_fix_rounds·no_progress_window는 양수, human_wait·provider_backoff_initial/max와 tools.run_idle_timeout도 양수 duration이다. 실제 사용량·캐시 관측과 모델 창·압축은 유지하지만 attempt 횟수 상한이나 누적 토큰·실행 시간을 차감하거나 승인 배수로 늘리는 설정은 없다. 소모 실패의 확정 선택으로 새 attempt를 잇고 round·무진전·provider 대기·구조 하드 상한·캐시 유지 비용 경계는 유지한다. backoff_max는 initial 이상이어야 한다. `limits.compaction_percent`는 압축 시작 비율이며 50–95 정수만 받고 기본은 50이다. 다음 run부터 적용하고 열린 run은 시작 값을 유지한다. `limits.max_parallel_tasks` 로드는 양수면 통과하지만 콘솔 `SaveLimits(path, maxParallel, compactionPercent, idle, humanWait, maxFixRounds, revision)`는 병렬 수 1–16과 압축 비율 50–95 정수, 양수 무출력 duration과 사람 답 대기 duration을 받아 `limits`의 병렬 수·압축 비율·사람 답 대기와 `tools.run_idle_timeout`을 함께 바꾼다. 선택 포인터 `maxFixRounds`는 생략(nil)하면 저장된 `max_fix_rounds`를 유지하고, 주어지면 양의 정수만 부분 교체한다. 수정 round 수에는 별도 최대치를 두지 않으며 기존 round 판정 시점부터 적용한다. 같은 설정 쓰기 잠금 안에서 게시할 판본 검증 후 임시 파일·rename으로 쓰며 다른 아는 필드를 보존한다.

`limits.human_wait`는 화면에서 **답변 대기 제한 시간**으로 표시하며 기본은 20m이다. 사람 답에만 적용하고 새 대기를 시작할 때 값을 고정하므로 설정 변경으로 이미 시작한 대기의 기한을 늘리지 않는다. 양수 duration의 표현 범위 외 상한이나 0=무한 의미는 없다. 현재는 검증·저장·실행 설정 전달을 제공하며 사람 답 대기의 실행 소비는 하지 않는다.

`cache.chat_minutes`는 정상 답 뒤 대화방 캐시 유지 시간으로 1–60 정수 분만 받고 생략하면 10이다. 0·61·소수·문자열·null은 로드 오류다. provider별 값이 아니며 도구 대기·round 사이 유지 시간에는 쓰지 않는다. TTL이 있는 마지막 응답만 유지 대상으로 삼고, 시작·끝은 §20.3을 따른다.

캐시 유지는 하네스의 고정 규칙이므로 켜기·끄기 설정은 없다. `cache.keep_alive`·`cache.claude_ttl`은 모르는 키로 버린다. `SaveChatMinutes(path, minutes, revision)`는 1–60 정수 분을 받아 `SaveLimits`와 같은 쓰기 잠금·게시할 판본 검증·임시 파일·rename으로 `cache.chat_minutes`만 바꾸고 다른 아는 키 원문을 보존하며 잘못된 값은 파일을 바꾸지 않고 거부한다. Claude 요청 TTL은 늘 `5m`이며 캐시 유지 시작 조건은 마지막 응답의 TTL이다(§7.2·§4.3-2).

`limits.shared_paths`는 병렬 판정에서 제외하는 상대 경로 접두 목록(기본 docs/, 최대 50개)이다. 절대 경로·상위 이동은 거부하며 빈 배열은 공유 접두 없음이다. 변경은 다음 admission에 적용한다. 이 목록은 병렬 배제만 바꾸며 파일 쓰기 권한이나 제출·리뷰 범위를 늘리지 않는다. 병렬 판정은 [§4](04-execution.md)를 따른다.

`tools.run_idle_timeout`은 구현 명령의 무출력 한도이며 기본은 30분이다. 이전 `tools.run_allow`·`tools.run_timeout`은 모르는 키로 경고 후 버리고 설정 저장에서 제거한다. 착륙 확인의 별도 명령 목록과 비서 명령의 내부 총시간은 유지한다. 직접 명령 정책은 sandbox가 아니며 도구 경계는 §7.3·[§13](13-security.md)을 따른다.

`models.shown`은 콘솔에서 고를 `<provider>:<id>` 배열이며 생략·빈 배열은 후보 없음이다. provider 접두는 `core/config.Providers` 허용 목록(등록 표와 같다, §8.1)의 이름만 허용하며 모르는 접두·빈 id는 오류다. 선택 키 `models.capabilities`는 같은 이름을 키로 `context_tokens`(0/생략은 미확인, 음수 오류)·`reasoning_efforts`(문자열 배열)·`service_tiers`(id·name·description 문자열 객체 배열)를 저장한다. 저장 API 입력의 capability 생략·null은 미확인으로 받아 설정 파일에는 키를 빼고 저장한다. 설정 파일에서 키 생략은 미확인이고 명시적 null은 다른 설정 값처럼 오류다. 빈 배열은 확인된 지원 없음이다. 이름만 저장된 설정도 읽으며 능력을 추측하지 않는다. 저장은 shown 밖 능력을 버리고 이름과 능력을 한 번에 교체한다. 서버는 형식·provider를 검사할 뿐 저장 때 provider에 확인하지 않는다. 대화·비교 후보와 입력 모델 검증은 이 저장 목록만 읽으며 역할 모델을 합치지 않는다. 역할 실행 설정은 바꾸지 않는다. 화면 동작은 [§18](18-console.md)을 따른다.

최상위 `retro` 기본은 `{"every":"1d","at":"09:00"}`다. every는 off|12h|1d|3d|7d, at은 로컬 시각 HH:MM이다. 수동 회고는 빈도가 off여도 요청할 수 있다. 선택 roles.retro와 실행 조건은 §12를 따른다.

### 11.4 판정 모델 설정

`judge`가 없으면 typesafe·jev-preview가 기본이다. provider는 `typesafe` 또는 `core/config.Providers`의 채팅 provider다. model은 비어 있지 않은 문자열이어야 하며 채팅 provider에서는 반드시 명시한다. `typesafe`의 선택 url은 자격·fragment 없는 절대 http(s) URL로 같은 System One 프로토콜의 로컬 서버를 지정하고, 이 주소에는 TypeSafe 키를 보내지 않는다. 채팅 provider에는 url을 허용하지 않는다. 로컬 서버 자격은 지원하지 않는다. `usd_per_million_input`은 유한한 0 이상 숫자(생략=0.042), `monthly_usd_cap`도 유한한 0 이상 숫자이며 생략은 $5, 명시한 0은 상한 없음이다. 0은 직렬화에서도 생략하지 않는다. 추정 비용은 TypeSafe 입력 토큰×호출 시작 단가/1,000,000이고 출력 비용은 더하지 않는다. 현재 방식이 Jev(`typesafe`, url 없음)일 때만 PC 전체 홈 원장의 UTC 월 합계를 상한과 비교하고 상한 이상이면 새 판정 요청을 생략한다. 등록 프로젝트·홈 감사의 현재 월 행을 매 admission에 재조사하여 늦게 완료된 구 writer의 지출도 포함하며, 기표한 금액은 이후 단가 변경으로 다시 계산하지 않는다. 이미 시작한 배치·재시도의 결과로 상한을 넘을 수 있으므로 외부 청구의 절대 상한은 아니다. 로컬·채팅 행에는 달러 비용을 붙이지 않는다. 판정 실패·401·교훈 선택과 행 출처 해석은 §12, 외부로 보내는 자료는 §13이 정한다.

`~/.theora/config/judge.json`의 `{"enabled":<bool>}`은 기본 켜짐이며 파일이 없거나 읽지 못하거나 enabled가 없으면 켜짐이다. 활성 조건은 토글이 켜져 있고 Jev는 비어 있지 않은 TypeSafe 키, 로컬 서버는 url, 채팅은 해당 provider의 쓸 수 있는 계정이 있는 것이다. 준비되지 않아도 run 시작을 막지 않는다. 판정 호출마다 현재 설정과 토글·Jev 키 snapshot 하나를 고정하고 admission·실제 요청·사용량·입력 기록에 함께 쓴다. 토글·Jev 키·방식·provider·model·url·단가·상한 변경은 다음 판정 호출부터 적용하며 진행 중 호출은 시작 설정으로 끝난다. 채팅 계정은 묶음마다 현재 계정 상태로 고르고 자격 갱신·quota 관측은 §8의 provider 경계를 따른다. 비밀 파일과 키 확인은 §13을 따른다.

근거 구현: [judge 설정·비용](../../../core/config/judge.go), [실행 시 토글·키](../../../cmd/theora/judge.go).

### 11.5 대화 설정

최상위 assistant는 대화의 이름·규칙·판정 기준과 새 대화의 범위 기본값이다. 키가 없어도 대화 run은 DefaultAssistant() 값으로 동작한다. 기본값은 아래와 같으며 Default()·project add는 이 키를 쓰지 않는다.

```json
{
  "assistant": {
    "mode": "sandbox",
    "folders": [],
    "detect_threshold": 0.65,
    "rules": [
      {"kind":"run", "target":["theora","status"], "outside":true, "action":"allow"},
      {"kind":"run", "target":["theora","usage"], "outside":true, "action":"allow"},
      {"kind":"run", "target":["theora","task"], "outside":true, "action":"ask"},
      {"kind":"run", "target":["theora","task"], "outside":false, "action":"ask"},
      {"kind":"run","target":["gh","status"],"outside":false,"action":"allow"},
      {"kind":"run","target":["gh","status"],"outside":true,"action":"allow"},
      {"kind":"run","target":["gh","issue","list"],"outside":false,"action":"allow"},
      {"kind":"run","target":["gh","issue","list"],"outside":true,"action":"allow"},
      {"kind":"run","target":["gh","issue","view"],"outside":false,"action":"allow"},
      {"kind":"run","target":["gh","issue","view"],"outside":true,"action":"allow"},
      {"kind":"run","target":["gh","issue","status"],"outside":false,"action":"allow"},
      {"kind":"run","target":["gh","issue","status"],"outside":true,"action":"allow"},
      {"kind":"run","target":["gh","pr","list"],"outside":false,"action":"allow"},
      {"kind":"run","target":["gh","pr","list"],"outside":true,"action":"allow"},
      {"kind":"run","target":["gh","pr","view"],"outside":false,"action":"allow"},
      {"kind":"run","target":["gh","pr","view"],"outside":true,"action":"allow"},
      {"kind":"run","target":["gh","pr","status"],"outside":false,"action":"allow"},
      {"kind":"run","target":["gh","pr","status"],"outside":true,"action":"allow"},
      {"kind":"run","target":["gh","pr","diff"],"outside":false,"action":"allow"},
      {"kind":"run","target":["gh","pr","diff"],"outside":true,"action":"allow"},
      {"kind":"run","target":["gh","pr","checks"],"outside":false,"action":"allow"},
      {"kind":"run","target":["gh","pr","checks"],"outside":true,"action":"allow"},
      {"kind":"run","target":["gh","run","list"],"outside":false,"action":"allow"},
      {"kind":"run","target":["gh","run","list"],"outside":true,"action":"allow"},
      {"kind":"run","target":["gh","run","view"],"outside":false,"action":"allow"},
      {"kind":"run","target":["gh","run","view"],"outside":true,"action":"allow"},
      {"kind":"run","target":["gh","run","watch"],"outside":false,"action":"allow"},
      {"kind":"run","target":["gh","run","watch"],"outside":true,"action":"allow"},
      {"kind":"run","target":["gh","workflow","list"],"outside":false,"action":"allow"},
      {"kind":"run","target":["gh","workflow","list"],"outside":true,"action":"allow"},
      {"kind":"run","target":["gh","workflow","view"],"outside":false,"action":"allow"},
      {"kind":"run","target":["gh","workflow","view"],"outside":true,"action":"allow"},
      {"kind":"run","target":["gh","search","issues"],"outside":false,"action":"allow"},
      {"kind":"run","target":["gh","search","issues"],"outside":true,"action":"allow"},
      {"kind":"run","target":["gh","search","prs"],"outside":false,"action":"allow"},
      {"kind":"run","target":["gh","search","prs"],"outside":true,"action":"allow"},
      {"kind":"run","target":["gh","search","repos"],"outside":false,"action":"allow"},
      {"kind":"run","target":["gh","search","repos"],"outside":true,"action":"allow"},
      {"kind":"run","target":["gh","search","code"],"outside":false,"action":"allow"},
      {"kind":"run","target":["gh","search","code"],"outside":true,"action":"allow"},
      {"kind":"run","target":["gh","search","commits"],"outside":false,"action":"allow"},
      {"kind":"run","target":["gh","search","commits"],"outside":true,"action":"allow"},
      {"kind":"run","target":["gh","repo","view"],"outside":false,"action":"allow"},
      {"kind":"run","target":["gh","repo","view"],"outside":true,"action":"allow"},
      {"kind":"run","target":["gh","repo","list"],"outside":false,"action":"allow"},
      {"kind":"run","target":["gh","repo","list"],"outside":true,"action":"allow"},
      {"kind":"run","target":["gh","release","list"],"outside":false,"action":"allow"},
      {"kind":"run","target":["gh","release","list"],"outside":true,"action":"allow"},
      {"kind":"run","target":["gh","release","view"],"outside":false,"action":"allow"},
      {"kind":"run","target":["gh","release","view"],"outside":true,"action":"allow"},
      {"kind":"run","target":["gh","label","list"],"outside":false,"action":"allow"},
      {"kind":"run","target":["gh","label","list"],"outside":true,"action":"allow"},
      {"kind":"run","target":["gh","extension","list"],"outside":false,"action":"allow"},
      {"kind":"run","target":["gh","extension","list"],"outside":true,"action":"allow"},
      {"kind":"run","target":["gh","secret","list"],"outside":false,"action":"allow"},
      {"kind":"run","target":["gh","secret","list"],"outside":true,"action":"allow"},
      {"kind":"run","target":["gh","variable","list"],"outside":false,"action":"allow"},
      {"kind":"run","target":["gh","variable","list"],"outside":true,"action":"allow"},
      {"kind":"run","target":["gh","issue","create"],"outside":false,"action":"allow"},
      {"kind":"run","target":["gh","issue","create"],"outside":true,"action":"allow"},
      {"kind":"run","target":["gh","issue","comment"],"outside":false,"action":"allow"},
      {"kind":"run","target":["gh","issue","comment"],"outside":true,"action":"allow"},
      {"kind":"run","target":["gh","issue","edit"],"outside":false,"action":"allow"},
      {"kind":"run","target":["gh","issue","edit"],"outside":true,"action":"allow"},
      {"kind":"run","target":["gh","issue","close"],"outside":false,"action":"allow"},
      {"kind":"run","target":["gh","issue","close"],"outside":true,"action":"allow"},
      {"kind":"run","target":["gh","issue","reopen"],"outside":false,"action":"allow"},
      {"kind":"run","target":["gh","issue","reopen"],"outside":true,"action":"allow"},
      {"kind":"run","target":["gh","pr","create"],"outside":false,"action":"allow"},
      {"kind":"run","target":["gh","pr","create"],"outside":true,"action":"allow"},
      {"kind":"run","target":["gh","pr","comment"],"outside":false,"action":"allow"},
      {"kind":"run","target":["gh","pr","comment"],"outside":true,"action":"allow"},
      {"kind":"run","target":["gh","pr","edit"],"outside":false,"action":"allow"},
      {"kind":"run","target":["gh","pr","edit"],"outside":true,"action":"allow"},
      {"kind":"run","target":["gh","pr","close"],"outside":false,"action":"allow"},
      {"kind":"run","target":["gh","pr","close"],"outside":true,"action":"allow"},
      {"kind":"run","target":["gh","pr","reopen"],"outside":false,"action":"allow"},
      {"kind":"run","target":["gh","pr","reopen"],"outside":true,"action":"allow"},
      {"kind":"run","target":["gh","pr","review"],"outside":false,"action":"allow"},
      {"kind":"run","target":["gh","pr","review"],"outside":true,"action":"allow"},
      {"kind":"run","target":["gh","pr","ready"],"outside":false,"action":"allow"},
      {"kind":"run","target":["gh","pr","ready"],"outside":true,"action":"allow"},
      {"kind":"run","target":["gh","run","rerun"],"outside":false,"action":"allow"},
      {"kind":"run","target":["gh","run","rerun"],"outside":true,"action":"allow"},
      {"kind":"run","target":["gh","run","cancel"],"outside":false,"action":"allow"},
      {"kind":"run","target":["gh","run","cancel"],"outside":true,"action":"allow"},
      {"kind":"run","target":["gh","workflow","run"],"outside":false,"action":"allow"},
      {"kind":"run","target":["gh","workflow","run"],"outside":true,"action":"allow"}
    ]
  }
}
```

선택 문자열 name은 앞뒤 공백을 자른 1–20 rune이며 제어 문자를 받지 않는다. 공백만인 입력은 거부하고 빈 문자열은 키를 빼고 저장한다. 표시 이름은 `config.AssistantDisplayName` 한 곳에서 name의 앞뒤 공백을 자른 값으로 정하고 비었거나 assistant 설정이 없으면 `Theora`다. 엔진 입력·콘솔은 이 이름을 쓰며 고유 이름은 번역하지 않는다. 이름 뒤에 받침에 따라 달라지는 조사는 붙이지 않고 주어는 `<이름>: <문장>`으로 쓴다. 사진은 설정이 아니라 `.theora/data/assistant-avatar` 상태 파일이다(§18.11).

일반 새 대화는 mode·folders 기본값을 복사한다. 엔진이 만드는 Task 방의 초기값 callback은 일반 초기 모델 해석과 기본 mode만 반환하며 folders는 반환하거나 생성에 전달하지 않는다. 새 질문과 기존 미답의 방은 모두 저장 경계에서 folders=[]로 시작하므로 기본 folders 제거와 생성의 순서에 무관하게 라벨 합집합에 기여하지 않는다. 이후 명시 폴더 부여만 기존 UI 범위/라벨 잠금을 통과하며 새 프로세스 간 잠금이나 라벨 writer를 두지 않는다. 기존 방의 모델·mode·명시 folders는 후속 질문과 재시작이 덮지 않는다.

mode는 sandbox 또는 unrestricted, folders는 쓰기 허용 절대 경로(대소문자 무시 중복 금지), detect_threshold는 0보다 크고 1 이하인 주입 감지와 행동 판정의 기준값이다. name·rules·detect_threshold는 다음 대화 턴부터 적용한다. 실행 정책의 mode·folders는 설정 기본값이 아니라 해당 대화의 저장된 범위를 쓰며 메모리 폴더를 허용 폴더에 더한다.

rules의 kind는 run 또는 send(MCP 쓰기 도구 또는 `forward_chat`), target은 비어 있지 않은 argv 접두 또는 send 도구 이름 하나, action은 allow·ask·deny다. outside는 run에만 쓰며 sandbox 밖 실행 여부도 일치해야 한다. theora 기본 읽기 두 명령은 DB를 열어야 해 outside=true다. `theora task` 접두는 reopen·tell처럼 Task 상태를 바꾸거나 입력을 저장하는 명령을 묶어 outside=true·false 모두 ask다. sandbox·unrestricted 어느 범위에서든 사람이 실제 실행 argv를 승인 카드에서 보고 결정하며, 오염된 run에서도 ask는 행동 판정으로 바뀌지 않는다. 예외는 소유 기록과 넘김 입력이 함께 있는 대화의 해당 프로젝트·넘김 Task로 보내는 정확한 tell argv 다섯 인자다. 소유 기록이 없는 대화는 기존 규칙을 따른다. 이 실행은 deny 규칙이 아니면 ask·오염 재판정·행동 판정보다 앞서 허용한다(§12.6). 기본 규칙 값과 넘김 아닌 대화의 정책은 바꾸지 않는다. 맞는 규칙은 거부 > 묻기 > 허용 순, 없으면 행동 판정을 거친다. 파일 쓰기에는 항상 허용 규칙이 없다. 실행·주입 감지와 승인 경계는 §7·§12·§13을 따른다.

gh 기본 규칙은 위 표의 끝 명령 42개만 프로젝트 안·밖(`outside=false`·`true`) 모두 allow한다. 조회 27개는 어떤 인자를 붙여도 GitHub나 외부에 쓰거나 보내지 않고, 사용자 파일을 바꾸지 않고, 인자를 다른 프로그램에 넘기지 않고, 자격 정보를 출력하지 않는 명령이다. gh 자체의 로그 캐시 기록과 `--web` 브라우저 열기는 허용한다. `secret list`는 이름만, `variable list`는 비밀이 아닌 변수를 조회한다. 일반 쓰기 15개는 사용자가 묻지 않기로 정한 issue·PR 생성·댓글·수정·닫기·다시 열기, PR 리뷰·ready, 실행 재시도·취소, 워크플로 실행이다. 이 쓰기의 `--body-file`·`-F`를 통한 로컬 파일 내용 업로드와 `pr close --delete-branch`의 로컬·원격 PR 브랜치 삭제 위험도 허용 범위에 포함한다.

`gh`나 `gh issue` 같은 상위 접두와 묻기 예외 규칙은 두지 않는다. 원래 argv 앞부분만 비교하므로 끝 명령 앞 플래그(`gh issue -R o/r delete`)·별칭(`gh pr co`)은 맞지 않으며, 나열하지 않은 merge·로컬 쓰기·인자 넘김·자격 출력·삭제·관리 명령도 모두 판정에 남는다. Jev가 활성화돼 있으면 판정이 결정하고 그렇지 않으면 승인 요청이다. 외부 글로 오염된 대화에서는 gh allow도 기존대로 판정한다. 새 끝 명령은 조회 기준을 만족하거나 사용자가 일반 쓰기로 허용한 경우에만 이 규칙 표에 더한다.

SaveAssistantSettings는 최신 rules를 둔 채 name·mode·folders·threshold를 바꾸며 assistant 키를 삭제하지 않는다. 켜기·끄기는 없고 키가 없으면 기본 프로필·규칙을 쓴다. AddAssistantRule은 정확히 같은 규칙의 중복을 막고 DeleteAssistantRule은 정확히 같은 규칙 하나만 지우며 없으면 오류다. assistant 키가 이미 있는 설정의 rules는 바꾸지 않으며 gh 기본 규칙이나 `theora task` ask 두 규칙을 자동으로 더하지 않는다. 필요한 규칙은 운영자가 추가한다. 모두 같은 설정 쓰기 잠금 아래 assistant 밖 아는 키의 원문 값을 보존한다. after(old,new)는 파일 저장 뒤 같은 잠금 안에서 한 번 부르며 callback 오류는 반환하지만 저장을 되돌리지 않는다.

sandbox 폴더의 Low 라벨은 등록된 모든 프로젝트의 sandbox 대화 folders와 sandbox 기본값 folders, 공용 tmp의 합집합이다. OS 라벨은 호스트 전역 권한이므로 기본값 저장도 범위 변경·삭제와 같은 전체 프로젝트 대화 목록을 쓴다. 기본값 저장·대화 범위 변경·삭제 뒤 합집합에서 빠진 폴더만 해제하므로 다른 대화나 다음 새 대화의 권한을 잃지 않는다. 실행 중 run의 snapshot 때문에 해제를 미루지는 않는다. 콘솔의 첫 입력·범위 변경·삭제·기본값 저장은 UI 인스턴스가 소유한 같은 대화 범위 잠금 안에서 처리한다. 설정 읽기부터 대화 생성·입력 수용, 범위 목록 읽기부터 저장·라벨 적용까지 한 경계로 묶어, 지난 기본값을 가진 대화가 그 폴더의 라벨 해제 뒤 생성되지 않게 한다. 다른 프로젝트에서 전달받는 대화는 버튼·엔진 경로 모두 대상 기본값의 mode만 쓰고 folders는 빈 목록으로 시작한다. 같은 프로젝트의 `new_chat` 대화는 원래 대화의 mode만 쓰고 folders는 빈 목록으로 시작한다. 두 생성 모두 지정 폴더가 없어 Low 라벨 합집합을 바꾸지 않으므로 UI의 대화 범위 잠금 밖에서 처리하며 엔진에서도 할 수 있다. 생성 뒤 사용자가 폴더를 고르면 기존 범위 변경 경계에서 라벨을 붙인다.

근거 구현: [대화 설정](../../../core/config/assistant.go).

### 11.6 저장과 적용 시점

프로젝트 추가에서 기존 `project.branch`를 바꿀 때는 저장된 프로젝트 객체의 다른 아는 필드 원문 값과 생략 여부를 유지한다. 로더가 채운 `role_contracts`·`harness_contract` 기본값을 직렬화하지 않아 브랜치 선택이 계약 판본을 고정하지 않으며, 명시한 계약 경로는 유지한다. 이 부분 저장도 모르는 키는 버리고 중복·비정규 표기의 최상위 키는 원본 파일을 바꾸지 않고 거부한다.

SaveRole·SaveShownModels·SaveJudge·SaveJudgeCap·SaveRetro·SaveLimits·SaveChatMinutes·비서 설정 저장은 같은 프로세스 mutex와 같은 디렉터리 0600 임시 파일·rename을 쓴다. SaveLimits는 두 객체의 필수 네 값과 선택 수정 round 수를 하나의 잠금과 게시로 바꾸어 일부 설정만 저장되는 일을 막는다. 공통 파일 읽기 경계는 대상 파일이 없으면 빈 객체(`{}`)를 원본으로 삼고 그 바이트의 SHA-256을 revision으로 쓴다. 다른 읽기 오류는 그대로 반환한다. 첫 저장은 디렉터리를 만들고 임시 파일·rename으로 게시한다. MCP·판정기 등 별도 JSON 설정의 공통 writer도 홈 설정 디렉터리가 없으면 만든 뒤 게시한다. 임시 경로를 `Load`하여 다른 파일을 검증하지 않고, 게시할 바이트 자체를 해석·검증하므로 검증 실패는 파일을 만들거나 바꾸지 않는다. SaveShownModels·SaveRetro는 원본 바이트 SHA-256 revision 비교와 지정 최상위 키의 RawMessage 치환을 하며 다른 아는 키 원문을 보존한다. SaveRole은 잠금 아래 현재 해석된 대상 역할 목록을 before와 비교하고 roles 객체의 역할 키 하나만 교체하여 다른 아는 역할 키와 다른 아는 최상위 키 원문을 보존한다. 해당 비교 불일치는 ErrConfigChanged(콘솔 409)다. 검증 실패는 파일을 바꾸지 않는다. 외부 편집과의 프로세스 간 잠금은 아니다. 모든 부분 저장은 모르는 키를 남기지 않고 다른 아는 키의 값 원문을 보존하며, 최상위는 키 정렬·두 칸 들여쓰기로 다시 쓴다. SaveRole·SaveJudge·SaveLimits·SaveChatMinutes는 대상 객체에서 교체·삭제하는 키의 모든 대소문자 변형을 로더와 같은 기준으로 제거하고, 다른 아는 멤버의 값 원문과 순서를 보존한다. 중복 멤버를 재정렬하면 저장하지 않은 설정의 해석값이 바뀔 수 있기 때문이다. 대소문자를 무시하고 같은 최상위 키가 두 번 이상 나오거나 아는 최상위 키가 정확한 소문자 표기가 아니면, 그 키 이름을 담은 오류를 반환하고 파일 바이트를 그대로 둔다. 저장기는 최상위 객체에서 로더의 중복 병합 규칙(§11.1)을 재현하지 않아 관계없는 값을 바꾸거나 잃지 않는다.

SaveLimits·SaveChatMinutes·SaveAssistantSettings·AddAssistantRule·DeleteAssistantRule의 선택 `*string revision`은 nil이면 기존 부분 저장이고, 주어지면 같은 설정 쓰기 잠금 안에서 원본 hash와 비교한다. 불일치는 ErrConfigChanged이며 파일과 포인터는 그대로다. 성공 시 포인터는 writeConfig가 실제 게시한 바이트의 revision으로 바뀐다. HTTP는 검증된 원본 revision과 이 게시 revision을 별도로 반환한다. 뒤따른 조회가 다른 판본을 읽어도 자기 저장의 게시 판본으로 사용하지 않는다. SaveRole의 선택 previous 출력은 성공 때 잠금 안에서 실제 읽은 원본 hash를 돌려주며, 역할별 before 비교를 파일 전체 CAS로 바꾸지 않는다.

`SaveJudge(path, judge, revision)`는 같은 잠금 안에서 원본 바이트 revision을 비교하고 `judge.provider`·`model`·`url`만 부분 교체한다. 성공 결과에는 새 revision과, 저장 전 원본과 게시 판본을 로더의 기본값까지 해석한 provider·model·url이 실제로 다른지 담는다. 파일 형식만 다시 쓰거나 원래 생략된 기본값을 명시하는 일은 방식 변경이 아니다. 원본을 해석할 수 없더라도 유효한 새 판본을 게시할 수 있으면 변경으로 알린다. 빈 url은 모든 대소문자 변형의 키를 지우며 기존 단가·월 상한과 다른 아는 설정의 값 원문·멤버 순서 및 생략 여부는 유지한다. 입력·게시할 설정 검증이나 쓰기에 실패하면 변경 결과도 false이며, revision 불일치는 ErrConfigChanged(콘솔 409)다. 사용 안 함은 별도 `judge.json` 토글만 바꾸므로 저장된 방식은 남는다. `SaveJudgeCap(path, capUSD, revision)`는 같은 부분 저장·revision 비교 경계에서 `judge.monthly_usd_cap`만 바꾼다. 유한한 0 이상 금액만 받고 명시적 0을 보존하며, 방식·단가와 다른 아는 키 원문·멤버 순서를 유지한다. 판정 설정이 없으면 기본 Jev provider·model과 상한을 담은 객체를 저장한다. 성공 결과는 새 revision과 실제 상한 변경 여부다.

콘솔은 `{role,before,entries}`로 역할 하나를 SaveRole에 저장한다. 창 검사도 대상 역할만 본다. SaveRole은 길이 1을 object, 2 이상을 배열로 쓴다. 키가 없던 상속 역할이 부모와 같은 목록이면 생략하고 선택 역할은 비면 삭제, 비지 않으면 항상 쓴다. object의 선택값은 부모 첫 항목(maestro는 implementer, curator·retro·checker·librarian은 reviewer)과 비교해 상속을 끊어야 할 때 tier `default`를 명시한다. 로드와 저장이 같은 부모를 사용하므로 저장 후 다시 읽어도 선택 역할의 tier 의미가 바뀌지 않는다. 저장 비교에서 빈 tier와 default는 같은 끔이다. 배열은 상속 없이 받은 항목을 쓰고 빈 tier는 생략한다.

콘솔·CLI의 모든 설정·자격 writer(역할·보일 모델·limits·캐시·회고·비서·계정·순서·크레딧·인증·MCP·판정기)는 `~/.theora/config`에 쓰며 프로젝트 파일은 바꾸지 않는다. 엔진의 설정 다시 읽기·설계 대화·설계 리뷰·MCP·인증 관측도 같은 홈 설정을 읽는다. revision은 홈 설정 파일 원본의 hash다. 판정기는 생성 시 홈 설정 디렉터리를 정하고 요청마다 그 디렉터리의 키·토글을 다시 읽는다. `uicheck`의 일반 검사와 보정은 캡처용 임시 HOME으로 바꾸기 전에 판정 설정·자격 출처를 정하므로 원래 홈 설정의 Jev 전용 목적 사용 여부로 검사·보정을 결정하면서도 캡처 콘솔에는 원래 설정·계정·등록 목록을 노출하지 않는다. 헤더의 언어 선택은 아래 홈의 별도 언어 파일에 쓴다.

일반 설정은 실행 중 다시 읽는다. roles·limits·tools.run_idle_timeout·retro는 다음 run부터 쓰고 열린 run은 시작 snapshot을 유지한다. 병렬 수·공유 경로는 다음 admission, attempt·수정 round 수는 기존의 다음 판정 시점부터 적용한다. 프로젝트 설정 파일 변경은 호스트가 그 프로젝트를 기존 `leave` 경로로 내보내 worker 합류·Store 닫기를 마친 뒤 다음 갱신에 새 설정으로 다시 참가시킨다. 호스트는 참가 때 읽은 프로젝트 설정 바이트를 기억하고 갱신마다 비교하며 읽기 실패도 변경으로 본다. 목록 제거 직후 재추가를 호스트가 관찰하지 못해도 통합 브랜치 등 참가 설정이 오래 남지 않게 하기 위해서다. judge 변경은 다음 판정 호출부터, models.shown·capabilities는 콘솔의 다음 읽기·입력 검증에 적용한다. shared_paths는 다음 admission, assistant는 다음 턴이다. `cache.chat_minutes`는 run snapshot이 아니라 deps의 현재 설정 함수 `ChatKeepMinutes()`로 읽으므로 다음 대화방 캐시 유지 worker 시작부터 새 값을 쓴다. 이미 시작한 worker의 끝 시각은 바꾸지 않는다. 대화방 worker는 다음 턴 문맥 결정 전과 엔진 종료 때 cancel·join하며 교체 대기의 활성 읽기 작업에는 세지 않는다(§15·§20.3). Claude 요청 TTL은 설정과 무관하게 `5m`이고 다른 provider 요청은 TTL이 없다. 홈 역할 다시 읽기의 변경 판정은 홈 `theora.json` bytes의 hash와 읽을 수 있는 연결 계정이 있는 provider 이름 집합을 함께 본다. 따라서 설정 파일을 바꾸지 않은 로그인·로그아웃도 역할을 다시 풀며, 세 필수 역할이 모두 실행 가능해지면 다음 admission부터 새 run을 시작한다. 미설정 역할이 있어도 엔진은 시작하고 이미 열린 run은 건드리지 않으며 `setup_needed`로 빠진 역할을 안내한다. 인증 멈춤은 해당 provider 자격 파일 시각이 바뀔 때만 풀리며 설정 변경만으로는 풀리지 않는다(§8.6·§15.5). 한 판본의 bytes를 그대로 파싱에 넘겨 읽은 판본과 검증하는 판본이 다르지 않게 한다. 프로젝트 파일은 별도 참가 수명에 묶여 있으며 홈 일반 설정을 프로젝트마다 다시 풀지 않는다. 감지·wake·오류 처리의 정본은 [§15](15-engine.md)이다.

일반 설정과 다른 수명·비밀을 가진 파일은 분리한다. 아래 절대 홈 경로를 적은 파일 외에는 모두 `~/.theora/config/` 아래다.

| 파일 | 소유 규칙 |
| --- | --- |
| `<provider>-auth*.json`, accounts.json, credits.json | 인증·계정·요청별 순서와 구독 크레딧, §8 |
| push.json | VAPID 개인 키와 origin별 구독 id·endpoint·시작 journal 번호. 자격 자료이며 공개 키와 해당 기기 id만 응답한다(§13·§19.10). |
| `~/.theora/data/push.json` | 단조 증가 번호·사건 중복 방지 집합·journal·기기별 발신 위치. 조회 위치는 별도다(§19.10). |
| typesafe-auth.json, judge.json | 판정마다 읽는 키·토글, §11.4·§13 |
| mcp.json | MCP 서버·토큰·환경·도구 선언, §13·§7 |
| design-model.json | 사람이 마지막으로 고른 대화 모델의 provider·model·effort·service_tier 하나(빈 tier 생략). 창은 저장하지 않고 읽을 때 계산한다. §20.2·§20.10 |
| `~/.theora/language.json` | PC 전체의 언어 코드 하나. 프로젝트 설정과 독립이며 `core/lang`이 읽고 쓴다. |

언어 파일은 `{"language":"<code>"}`이며 내장된 `core/lang/<code>/` 표 디렉터리의 코드만 받는다. `Languages()`가 각 디렉터리의 `name.txt`에서 자기 이름을 읽어 코드와 함께 돌려주며, `ko`가 먼저이고 나머지는 코드순이다. 언어 추가는 자기 이름과 영역별 표를 담은 디렉터리 추가만으로 이루어지고 허용 값 목록을 코드에 따로 두지 않는다. 파일이 없으면 `ko`, 읽을 수 없거나 형식·값이 잘못되면 WARN을 남기고 `ko`다. `lang.Read(home)`는 지정 홈에서, `lang.Current()`는 현재 홈에서 매번 읽으므로 저장 뒤 다음 호출에 새 값이 보이며 프로세스별 언어 상태를 두지 않는다. `lang.Save(home, code)`는 값을 검증한 뒤 같은 디렉터리의 고유 임시 파일을 rename하여 파일 전체를 교체한다. 한 값의 마지막 쓰기가 남는 방식이라 잠금이 없고, 중단된 쓰기의 임시 파일이 다음 저장을 막지 않는다. 잘못된 코드는 기존 파일을 바꾸지 않고 거부한다.

번역 표는 `core/lang/<code>/name.txt`와 `<영역>.json`을 embed하며 한국어 원문을 메시지 id로 쓴다. 한국어 원문 id는 `ko`에서 그대로 쓰며, 판정 카드의 `judge.unused.<purpose>`처럼 API 기능 id로 찾는 안내만 `ko`에도 JSON 표를 둔다. `Languages()`·`Name(code)`·`Text(code,id)`·`All(id)`·`Table(code)`은 내장 파일 시스템만 읽고 운영 파일은 읽지 않는다. 표 로딩은 `*.json`만 읽어 자기 이름 파일을 표로 해석하지 않는다. `Text`는 fmt 포맷 문자열만 돌려주고, `All`은 `Languages()` 순서로 모든 지원 언어의 후보를 주어 여러 언어로 이미 쓰인 글을 판독한다. 표에 없는 id는 원문을 쓴다. 이 장의 일반 설정 revision이나 프로젝트별 언어 필드는 만들지 않는다.

`design-model.json`은 `~/.theora/config`에 두어 모든 프로젝트·기기가 한 선택을 본다. `/design/model`의 명시 선택만 같은 디렉터리 0600 임시 파일과 rename으로 기록하고 동시 저장은 마지막 쓰기가 남는다. 다음 초기값 요청마다 현재 설정으로 검증하여 읽으며 없거나 잘못된 선택은 reviewer 첫 항목으로 돌아간다. `theora.json`의 revision과 엔진 설정 다시 읽기를 고를 때마다 바꾸지 않도록 별도 파일로 둔다. 이미 작성 중인 대화의 선택을 실시간으로 바꾸는 파일은 아니다.

MCP 자격 파일은 `{"servers":{"<이름>":{...}}}`다. 이름은 소문자·숫자·하이픈 1–16자, 서버는 command(argv 배열) 또는 url 중 정확히 하나다. url은 자격정보 없는 절대 https, command 첫 값은 비지 않아야 한다. 선택 env는 문자열 사전, token은 HTTP Bearer, tools는 annotations가 없는 도구의 읽기 이름 배열이다. command의 argv와 env 값에 `{worktree}` 또는 `{serve}`를 쓸 수 있다. `{worktree}`는 연결 때 Task run의 worktree 또는 대화 프로젝트 checkout으로, `{serve}`는 checker run의 실제 serve URL origin으로 치환한다. 해당 run이 채울 수 없는 알려진 자리가 하나라도 있으면 그 서버는 연결하지 않고 다른 중괄호 글자는 원문으로 둔다. 파일 없음은 서버 없음, 잘못된 서버 항목은 비밀 값 없이 개별 오류로 격리한다. run별 연결·조회 범위는 §7을 따른다.

근거 구현: [역할 저장](../../../core/config/roles.go), [설정 다시 읽기](../../../cmd/theora/settings_reload.go), [MCP 자격 형식](../../../core/config/mcp.go).
