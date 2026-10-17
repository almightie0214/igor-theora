## 11. 설정 파일 `.theora/config/theora.json`

```json
{
  "project": {"path": "<절대 경로>", "branch": "main", "role_contracts": "<Theora checkout의 roles 절대 경로>", "harness_contract": "<Theora checkout의 AGENTS.md 절대 경로>"},
  "roles": {"implementer": [{"provider": "codex", "model": "gpt-6.1-sol", "effort": "high"}], "reviewer": {"provider": "codex", "model": "gpt-6.1-sol", "effort": "high"}, "maestro": {"provider": "codex", "model": "gpt-6.1-sol", "effort": "high"}, "briefer": {"provider": "codex", "model": "gpt-6.1-sol", "effort": "high"}},
  "models": {"shown": []},
  "retro": {"every": "1d", "at": "09:00"},
  "limits": {"shared_paths": ["docs/"],
             "max_parallel_tasks": 2, "max_attempts": 3, "max_fix_rounds": 2,
             "max_total_tokens": 1000000, "max_run_duration": "2h",
             "no_progress_window": 4,
             "provider_backoff_initial": "1m", "provider_backoff_max": "30m"},
  "tools": {"run_allow": [["go"],["git","status"],["git","diff"],["git","log"]], "run_timeout": "15m"}
}
```

### 비서를 켠 예

```json
{
  "assistant": {
    "mode": "sandbox",
    "folders": [],
    "detect_threshold": 0.8,
    "rules": [
      {"kind":"run", "target":["theora","status"], "outside":true, "action":"allow"},
      {"kind":"run", "target":["theora","usage"], "outside":true, "action":"allow"}
    ]
  }
}
```

최상위 `assistant`가 없으면 비서는 꺼져 있으며 `Default()`·`init`은 이 키를 쓰지 않는다. 켜기는 `DefaultAssistant()`의 위 값에서 시작한다. `mode`는 `sandbox` 또는 `unrestricted`, `folders`는 쓰기를 허용할 절대 경로 목록(대소문자를 무시한 중복 금지), `detect_threshold`는 0보다 크고 1 이하인 주입 감지 임계값이다. 설정은 다음 비서 턴부터 적용된다.

`rules` 항목의 `kind`는 `run`(명령) 또는 `send`(MCP 쓰기 도구), `target`은 비어 있지 않은 argv 앞부분 또는 MCP 도구 이름 하나, `action`은 `allow`·`ask`·`deny`다. `outside`는 run에만 쓰며 샌드박스 밖 실행 여부까지 일치해야 한다. 기본 명령 둘은 `.theora/data`의 DB를 열어야 하므로 `outside: true`다. 맞는 규칙은 거부 > 묻기 > 허용 순으로 이기며 없으면 묻는다. 파일 쓰기에는 항상 허용 규칙이 없다.

`SaveAssistantSettings`는 최신 규칙을 유지한 채 모드·폴더·임계값만 바꾸고, 끄면 `assistant` 키를 지운다(규칙도 삭제). `AddAssistantRule`은 정확히 같은 규칙의 중복 추가를 막고, `DeleteAssistantRule`은 정확히 같은 규칙 하나만 지운다(없으면 오류). 모두 설정 쓰기 잠금 안에서 `assistant` 밖의 원문 필드 값을 보존한다. 설정 저장의 `after(old, new)`는 파일을 쓴 뒤 같은 잠금 안에서 한 번 호출된다. 콜백 오류는 호출자에게 돌려주되 저장은 유지한다(콘솔의 Low 레이블 변경 자리).

옛 `roles.babysitter` 키는 값을 해석하지 않고 무시하며 WARN 한 줄 "roles.babysitter는 더 이상 쓰이지 않는다"를 남긴다. `SaveRoles` 뒤에는 키가 사라진다 (§17.28, 철회). 기본 설정 JSON은 바뀌지 않는다.

opt-in 예: 최상위 `"judge": {"provider": "typesafe", "model": "jev-latest"}`. `judge` 키가 없으면 이 기본값으로 켜져 있으며(§17.44) `Default()`·`init`은 쓰지 않는다. 끄기는 설정 화면 토글(`judge.json`)이다. 선택 `url`은 같은 System One 프로토콜의 다른 절대 http·https URL이다. 자격 파일과 시작 검사는 §17.35-3을 따른다.

opt-in 예: `"curator": {"provider": "codex", "model": "gpt-6.1-sol", "effort": "high"}`. `roles.curator` 키가 없으면 꺼짐(교훈 갱신 Goal을 만들지 않음)이며 `Default()`·`init`은 이 키를 쓰지 않는다. object는 Maestro 첫 항목의 키별 상속 후 길이 1, 배열은 상속 없음이다 (§17.35-4).

선택 `roles.designer`는 설계 채팅에서 초안을 작성하는 역할이다 ([designer-chat §4](../../design/designer-chat.md#4-역할-designer)). 키가 없으면 Maestro 목록 전체를 물려받고, object는 Maestro 첫 항목의 키별 상속 후 길이 1, 배열은 상속 없음이다. `SaveRoles`는 원래 키가 없고 새 목록이 Maestro와 같으면 키를 쓰지 않는다. `context_tokens`는 다른 역할과 같은 규칙으로 해석한다.

`models.shown`은 콘솔에 보일 `<provider>:<id>` 배열이며 키 없음·빈 배열은 전부 보임이다 (§17.31). 모르는 provider 접두·빈 id는 설정 오류이며 `Default()`·`init`은 빈 배열을 쓴다. 실행 모델 선택에는 영향이 없다.

`roles.<role>`은 object(길이 1) 또는 비어 있지 않은 배열이다 (§17.15-1). 배열 순서는 우선순위이고 항목의 provider·model·effort는 필수이며 상속하지 않는다. 같은 (provider, model) 중복, 빈 배열, 배열 항목의 빈 필수 값은 exit 2다. Maestro ← Implementer, Briefer ← Maestro에서 키 없음은 목록 전체 상속, object는 부모 첫 항목의 키별 상속(길이 1), 배열은 상속 없음이다. service_tier·context_tokens 검증은 항목마다 적용하고 실행 시 윈도우는 항목별 해석의 최솟값이다.

엔진은 wake로만 깨어나며 주기 tick 설정은 없다. `limits.tick_interval`을 포함한 모르는 키는 오류다 (`DisallowUnknownFields`). gate는 §16.6에 따라 프로젝트에 커밋된 `theora.gate.json`이며, 설정 파일에 `gate` 키가 있으면 "gate는 theora.gate.json으로 옮겨졌다"는 설정 오류다. `roles.curator`·`roles.retro`·`judge`·`assistant`를 제외한 모든 키는 기본값이 있어 `init`이 전부 써 넣는다. `roles.<role>.provider`는 `codex`·`claude`·`xai` 중 하나이며 다른 값은 설정 오류(exit 2)다 (§16.3).

`roles.<role>.service_tier`는 선택 문자열이며 기본값은 빈 값이다. `"default"`는 fast 끔이며 빈 값과 마찬가지로 요청 본문 키를 보내지 않는다. claude·xai 역할에도 빈 값·`"default"`는 허용한다. 그 밖의 값은 Codex 역할에만 설정할 수 있고 claude·xai 역할에 있으면 "roles.<role>.service_tier는 codex provider에만 쓴다"는 설정 오류다. 그 밖의 값 자체는 검증하지 않고 전달한다 (§8.3). 예: `{"provider":"codex","model":"gpt-6.1-sol","effort":"high","service_tier":"priority"}`. Maestro ← Implementer(§17.5), 이후 Briefer ← Maestro(§17.13)의 키별 상속에서 `"default"`와 기존 파일의 명시적 빈 문자열 `""`는 모두 상속 해제다. 키가 없을 때만 물려받으며 로드는 빈 문자열을 `"default"`로 바꾸지 않는다. 역할마다 다른 값을 쓸 수 있으며 `theora run` 시작 INFO("role context window")에 함께 남긴다.

`roles.<role>.context_tokens`는 선택 정수이며 0 또는 생략은 미설정, 음수는 설정 오류다. 역할 예시의 모델은 `theora run` 시작 시(§17.46으로 다시 읽을 때도) 설정 → Codex 카탈로그 → 모델 표 순으로 윈도우를 해석한다 (§17.1). 직접 지정할 때는 예를 들어 `{"provider":"codex","model":"gpt-6.1-sol","effort":"high","context_tokens":1050000}`로 쓴다. 표에 없는 모델도 설정 로드는 통과하며, 실행에 필요한 윈도우를 얻지 못할 때만 exit 2다. `limits.max_input_chars`가 있으면 "limits.max_input_chars는 roles.<role>.context_tokens로 옮겨졌다"는 설정 오류다.

`limits.shared_paths`는 병렬 판정에서 제외할 경로 접두 목록이며 기본값은 `["docs/"]`이다. `theora.budget.json`은 Task 변경 범위와 무관하게 엔진만 변경한다. touches와 같은 상대 경로 접두 검증(절대 경로·`..` 금지)을 적용하며 최대 50개다. 빈 배열은 공유 경로가 없음을 뜻한다. 다음 admission부터 적용한다 (§4.5·§17.46).

`project.path`의 기본값은 `init`의 cwd 또는 `--project`이며, 로드 시 생략되면 설정 파일 위치의 프로젝트 루트다. `project.role_contracts`는 §7.7대로 역할 파일들이 있는 Theora checkout의 `roles/`를 가리킨다. 로컬 빌드의 소스 경로에서 이 기본값을 구하며, 소스 절대 경로를 제거한 빌드는 `init`의 cwd(로드 시 프로젝트 루트)의 `roles/`를 사용한다. 바이너리를 소스 checkout 없이 옮겨 실행할 때에는 이 값을 실제 역할 디렉터리로 지정한다.

`project.harness_contract`는 하네스 지시 파일의 절대 경로다 (§7.7). 기본값과 키 없는 기존 설정은 `DefaultHarness()`로 Theora 소스 checkout의 `AGENTS.md`를 가리킨다. 소스 절대 경로를 제거한 빌드에서는 빈 값이며, `DefaultRoles`와 달리 대상 프로젝트 경로로 대체하지 않는다. 명시적 빈 값은 유지한다. 이 값도 비어 있고 `<project>/.theora/AGENTS.md`가 없으면 `theora run` 시작은 `project.harness_contract를 적어라`로 exit 2다. 해당 프로젝트 파일이 있으면 시작할 수 있다. 프로젝트 `.theora/AGENTS.md`가 있으면 이 설정 파일보다 우선하며, `.theora/roles/<role>/`은 해당 역할의 설정 `role_contracts`보다 우선한다. 복사 없이 매 agent run마다 탐색하고, 프로젝트 계약이 읽기 불가·디렉터리·링크이면 오류이며 Theora 것으로 물러나지 않는다. 길이·WARN 규칙은 §7.7을 따른다.

`limits.land_gate`는 없어진 설정이다. 값과 무관하게 이 키가 있으면 "land_gate는 task-to-main으로 없어졌다: limits에서 지운다"는 설정 오류다. Task gate만 남으며 착륙 worker·gate·Goal 브랜치는 없다 ([task-to-main](../../design/task-to-main.md)).

최상위 `retro`는 `{"every":"1d","at":"09:00"}`가 기본값이다. `every`는 `off|12h|1d|3d|7d`, `at`은 로컬 시각 `HH:MM`이다. 다음 tick부터 적용한다. 선택 `roles.retro`는 키가 없으면 끔, object는 Maestro 첫 항목의 키별 상속 후 길이 1, 배열은 상속 없음이다. 기본 설정은 retro 역할을 쓰지 않는다. 수동 요청은 빈도 off에도 실행할 수 있다 ([retro §3](../../design/retro.md#3-회고-run-retro-run-production)).

`project`·`judge` 밖의 키는 저장하면 실행 중인 자식이 다음 tick에 바꿔 든다 (§17.46).

