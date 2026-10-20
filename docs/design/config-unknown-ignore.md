# 모르는 설정 키는 경고만 하고 무시한다 (config-unknown-ignore)

## 0. 결과

사용자 요청(2026-10-20, 설계 대화 22): 설정 필드를 없애는 변경마다 사람이 운영 중인 `theora.json`에서 그 키를 먼저 지워야 하는 일을 없앤다. "아는 키만 추출"한다.

- `theora.json`을 읽을 때 Theora가 모르는 키는 거부하지 않고 버린다. 아는 키만 해석한다. 버린 키의 경로(`roles.implementer[0].context_tokens` 꼴)를 모은다.
- 엔진의 설정 다시 읽기는 버린 키마다 WARN `config unknown key`(path)를 남긴다. 다시 읽기는 첫 tick에 시작 파일도 검증하고 그 뒤에는 파일이 바뀐 때만 해석하므로(§15), 같은 파일의 경고는 시작 직후 한 번이다. 오타도 이 경고로 드러난다.
- 콘솔의 설정 저장(역할·보일 모델·limits·retro·비서)은 모르는 키를 파일에 남기지 않는다. 모르는 키가 없으면 지금처럼 그 설정 밖의 바이트를 그대로 둔다.
- 옛 키마다 따로 둔 안내·예외 코드를 지운다: 최상위 `gate`, `project.release_branch`, `limits.land_gate`·`dirty_poll_interval`·`dirty_wait_limit`·`max_input_chars`의 오류, `roles.babysitter`의 별도 필드·WARN·null 예외. 모두 일반 모르는 키가 된다.
- 바뀌지 않는 것: 아는 키의 잘못된 값·null·타입 오류, JSON object가 아닌 파일, 두 번째 JSON 값은 지금처럼 설정 오류(exit 2)다. 비교 plan의 arm 역할 목록은 사람이 방금 쓴 입력이므로 모르는 키를 지금처럼 거부한다. `theora.gate.json`·자격·`accounts.json`·`judge.json`·`mcp.json`과 콘솔 HTTP 본문은 지금 검사 정책을 그대로 둔다.
- 확인: `Parse`가 (1) 최상위·중첩·역할 목록 항목·map 값 안의 모르는 키를 버리고 경로를 돌려주며 아는 값은 같게 해석한다, (2) 모르는 키 안의 null은 오류가 아니고 아는 키의 null은 오류다, (3) 옛 키(`gate`·`release_branch`·`land_gate`·`max_input_chars`·`babysitter`·`designer`·`tick_interval`)가 있어도 성공한다, (4) 아는 키의 잘못된 값은 여전히 오류다. 설정 저장 하나가 모르는 키를 지우고, 모르는 키가 없는 파일은 그 설정 밖의 바이트를 바꾸지 않는다. 설정 다시 읽기는 WARN을 남기고 새 설정을 적용한다.

### 관측 (2026-10-20, main 401edf06)

- 설계 대화 22(`model-window-roles` r1)는 `Role.ContextTokens` 필드를 지우려 했다. 그러자 설계자가 "등록 전에 운영 `theora.json`에서 `roles.*.context_tokens`를 지워 달라"를 사용자 할 일로 남겼다. 지우지 않으면 첫 Task 병합 뒤 재빌드된 엔진이 설정 오류로 시작하지 않는다. 운영 파일은 현재 `roles.implementer[0]`에 `"context_tokens":1048576` 한 곳이 있다.
- 사용자는 "아는 키만 추출하면 안 되나"라고 물었다. 설계자는 오타가 묻힌다는 이유로 거부 유지를 추천했다. 사용자는 이 방향(경고 후 무시)으로 정했다.
- 이 거부 규칙 때문에 옛 키마다 전용 오류 코드가 쌓였다. `config.go:156` `rejectLandGate`, `:163` `release_branch`, `:166` → `context.go:82` `rejectMovedKeys`(gate·dirty_*·max_input_chars), `config.go:69` `Roles.Babysitter`와 `:254` null 예외·`:432` WARN이 그 예다.

## 1. 부족한 것

1. 모르는 키를 거부한다. `core/config/config.go:175` `decoder.DisallowUnknownFields()`, 역할 항목은 `core/config/role_list.go:62-66` `strictRoleJSON`이다. DESIGN `docs/core/design/11-config.md:20`("null·모르는 키는 설정 오류(exit 2)")과 `:28` "받지 않는 키" 문단이 이 규칙이다. 그 결과 필드 하나를 지우는 Goal도 운영 파일 수동 정리가 먼저 필요하다.
2. 옛 키마다 별도 코드가 있다. `config.go:156-168`·`:192-208` `rejectLandGate`, `context.go:82-104` `rejectMovedKeys`, `config.go:69` `Babysitter json.RawMessage`, `:248-258` `rejectNull`의 babysitter 예외, `:432-434` WARN이다. DESIGN `12-roles.md:9`의 babysitter 문장, `15-engine.md:21`의 "`project.release_branch`는 설정 오류다"도 여기에 딸려 있다.
3. 설정 저장은 원문을 고쳐 쓰므로 모르는 키를 그대로 옮긴다. 모든 raw writer가 `core/config/roles.go:107` `writeConfig`로 쓴다(`roles.go:78`, `limits.go:38`, `models.go:78`, `retro.go:56`, `assistant.go:186`). 지금은 `writeConfig`의 `Load` 검증이 모르는 키를 거부해 저장이 실패한다. 무시로만 바꾸면 죽은 키가 파일에 영구히 남는다.
4. 엔진은 버린 키를 알릴 곳이 없다. 다시 읽기 `cmd/theora/settings_reload.go:44`가 그 자리다. 이 함수는 hash가 바뀔 때만 `Parse`하고, 초기 hash가 비어 있어 첫 tick에 시작 파일도 해석한다(`settings_reload.go:29`, `15-engine.md:81`).
5. 비교 arm 검증이 `config.Parse`를 빌려 쓴다(`cmd/theora/compare.go:110`, 콘솔 `console_compare.go:123`도 같은 경로). `Parse`가 모르는 키를 버리면 arm의 오타가 조용히 통과한다.
6. 문서와 역할 계약이 거부 규칙을 전제한다. `11-config.md:46`·`:88`·`:94`는 저장이 다른 키의 원문을 보존한다고 쓰고, `OPERATOR-BRIEF.md:36`(`release_branch`는 삭제)·`:38`(`limits.land_gate`가 남아 있으면 시작 시 설정 오류이므로 지운다)은 옛 키 정리를 운영자에게 시킨다. `REVIEW-PROTOCOL.md:50`·`roles/reviewer/agent.md:33`은 `land_gate`를 설정 오류로, `roles/implementer/skills/store-and-config.md:22`~`:25`는 `DisallowUnknownFields`와 dirty 키 거부를 구현 규칙으로 적는다.

## 2. Task

### unknown-keys — 설정을 아는 키만으로 읽고 모르는 키는 경고한다

읽을 것: 본 설계 §0~1, DESIGN §11.1(`docs/core/design/11-config.md` 첫 문단과 "받지 않는 키"), §11.6 설정 저장 문단, §15의 설정 다시 읽기 문단(`15-engine.md:83`).

- `core/config`에 `theora.json` 원문과 `Config` 타입을 받아 모르는 키를 지운 바이트와 지운 경로 목록을 돌려주는 함수 하나를 둔다. 규칙은 다음과 같다.
  - struct는 json tag 이름(`encoding/json`처럼 대소문자 무시)이 맞는 키만 남긴다. `json:"-"`는 모르는 키다.
  - 포인터(`Judge`·`Assistant`)는 원소 타입으로 내려간다. JSON `null`은 지우지 않고 그대로 두어 기존 null 검사가 거부한다.
  - map은 키를 데이터로 보고 값만 원소 타입으로 검사한다. slice는 원소 타입으로 검사한다.
  - 원문이 배열인데 타입이 struct면(역할 목록) 각 원소를 그 struct로 검사한다.
  - 그 밖의 값은 그대로 둔다. 숫자·문자열은 원문 그대로 유지한다.
  - 지운 것이 없으면 입력 바이트를 그대로 돌려준다. 키를 지운 object만 다시 쓰며, 그 안에 남은 값은 원문 그대로다(공백은 바뀔 수 있다).
  - 경로는 `a.b[0].c` 꼴이며 정렬한다.
- `Parse`: 이 함수로 지운 바이트에 지금의 null 검사·엄격 디코드(`DisallowUnknownFields` 유지)·검증을 한다. 지운 경로는 `Config`의 `json:"-"` 필드(`Unknown []string`)에 담는다. `rejectLandGate`, `release_branch` 검사, `rejectMovedKeys`, `Roles.Babysitter` 필드와 WARN, `rejectNull`의 babysitter 예외를 지운다.
- `writeConfig`: 쓰기 전에 같은 함수로 모르는 키를 지운다. 지운 것이 없으면 바이트를 바꾸지 않는다.
- `settings_reload.go` `reload`: Parse 성공 뒤 `cfg.Unknown`의 경로마다 WARN `config unknown key`(path)를 남긴다. 첫 tick이 시작 파일을 해석하므로 시작 경로(`run.go`)에는 따로 두지 않는다. 다른 `config.Load` 호출부(콘솔 등)는 로그를 남기지 않는다.
- `compare.go` 비교 arm 검증: `config.Parse` 뒤 `Unknown`이 비어 있지 않으면 `compare arm <name>: unknown key <path>`로 거부한다(첫 경로). CLI와 콘솔 `/compare/add`가 같은 경로라 둘 다 지금처럼 거부한다.
- `theora.gate.json`(`gate.go`)의 엄격 디코드, 콘솔 HTTP 본문 검사(`decodeConsole`), 다른 설정 파일의 검사는 바꾸지 않는다.

생산 변경 예상: Go 약 +50 / −60줄. 새 설정 키·API·저장은 없다.

테스트:
- `core/config/contracts_test.go` `TestConfigParsing`: invalid 표에서 모르는 키·옛 키 행(`gate`·`tick_interval`·`dirty_*`·`release_branch`·`land_gate`)을 빼고, 성공 표에 §0 확인 (1)~(3)을 더한다. 기대 `Unknown` 경로와 해석된 값을 단언한다. (1)에는 `assistant`·`judge` 안의 모르는 키를 넣는다. (4)는 기존 invalid 행이 덮고 `{"assistant":null}`·`{"judge":null}`은 여전히 오류다. `contracts_test.go:161`의 assistant `"unknown":1` 행은 성공·경로 단언으로 옮긴다.
- `TestConfigWrites`: 모르는 키가 있는 파일에서 `SaveLimits` 하나가 성공하고 결과 파일에 그 키가 없다. 모르는 키가 없는 파일은 저장 범위 밖 바이트가 같다.
- `TestSettingsReload`: `cmd/theora/settings_reload_contract_test.go`의 `caseSettingsReloadFileVersions`에 모르는 키가 든 파일이 적용되고 WARN `config unknown key`가 한 번 남으며, 같은 파일을 다시 읽으면 경고가 늘지 않는 사례를 더한다. 기존 거부 사례가 모르는 키를 무효 입력으로 쓰면 다른 무효 값으로 바꾼다(§3.5 준비).
- 비교: `cmd/theora/compare_contract_test.go` `caseCompareAddRejections`(`TestComparisonViews`)에 arm 항목의 모르는 키(`{"provider":"codex","model":"m","effort":"high","efort":"low"}`)가 거부되는 행을 더한다.
- `docs/core/TESTS.md` `## core/config`의 두 줄을 바꾼다.
  - `ConfigParsing — 파일과 같은 바이트의 파싱은 동일한 기본값을 적용하고 허용되지 않은 값을 일관되게 거부하며 모르는 키는 경로를 모아 버린다. — DESIGN §11`
  - `ConfigWrites`의 "해당 설정 밖의 키를 보존한다"를 "해당 설정 밖의 아는 키를 보존하고 모르는 키는 남기지 않는다"로 바꾼다.
- 전체 검사는 gate가 한다.

DESIGN·운영 문서:
- `11-config.md` §11.1 첫 문단: "null·모르는 키는 설정 오류(exit 2)다. engine의 주기 tick 설정은 없고 `limits.tick_interval`도 모르는 키다. 실행을 주기 설정과 결합하지 않기 위한 경계다."를 다음으로 바꾼다. "아는 키의 null·잘못된 값은 설정 오류(exit 2)다. 모르는 키는 버리고 설정 다시 읽기(첫 tick 포함)가 경로마다 WARN `config unknown key`를 남긴다. 필드를 없애는 변경이 운영 파일 수동 정리를 요구하지 않게 하기 위해서다. engine의 주기 tick 설정은 없다."
- 같은 절 "받지 않는 키" 문단을 지운다. 그 안의 현행 사실 두 개는 남긴다. 하나는 "gate는 프로젝트에 커밋된 `theora.gate.json`에서 읽는다(§6)", 다른 하나는 "설계·비서 모델은 방과 입력 snapshot이 소유하며 설정 역할로 두지 않는다"이다. `max_input_chars` 안내 문장은 지운다.
- 저장의 보존 약속을 아는 키로 좁힌다. `11-config.md:46`의 "다른 필드를 보존한다", `:88`의 "assistant 밖 원문 값을 보존한다", `:94`의 "다른 키 원문을 보존한다"와 "다른 역할 키와 다른 최상위 키 원문을 보존한다"를 각각 "아는" 키·필드로 한정한다. §11.6 첫 문단 끝에 "모든 저장은 모르는 키를 남기지 않으며, 모르는 키가 없으면 저장 범위 밖 바이트를 바꾸지 않는다(§11.1)."를 더한다.
- `10-cli.md:126` 비교 plan 문단에 "arm 항목의 모르는 키는 거부한다."를 더한다.
- `12-roles.md:9`: "`roles.babysitter` 입력은 무시하고 WARN하며 설정 저장 때 쓰지 않는다(§11)."를 "`roles.babysitter`는 모르는 키다(§11.1)."로 바꾼다.
- `15-engine.md:21`의 "`project.release_branch`는 설정 오류다."를 지운다.
- `OPERATOR-BRIEF.md:36`의 "(`release_branch`는 삭제)"와 `:38`의 "`limits.land_gate`가 남아 있으면 시작 시 설정 오류이므로 지운다." 문장을 지운다.
- 역할 계약도 같은 규칙으로 맞춘다. 착륙 gate·설정에 따른 skipped 예외가 없다는 규칙은 그대로 둔다.
  - `REVIEW-PROTOCOL.md:50`의 "`limits.land_gate`는 값과 무관하게 설정 오류이며"를 "`limits.land_gate`는 모르는 키로 버려지며"로 바꾼다.
  - `roles/reviewer/agent.md:33`의 "`limits.land_gate` is a configuration error (DESIGN §11)"를 "`limits.land_gate` is an unknown key that configuration drops (DESIGN §11)"로 바꾼다.
  - `roles/implementer/skills/store-and-config.md:22`의 "load it with unknown-field rejection"을 "parse it and check that `Unknown` is empty"로 바꾼다.
  - 같은 파일 `:24`의 "retaining raw values of other top-level keys"를 "retaining raw values of other known top-level keys; unknown keys are dropped"로 바꾼다.
  - `roles/implementer/skills/store-and-config.md:23`의 "Config parsing uses `DisallowUnknownFields`; do not add a silent fallback for an unknown key"를 "`theora.json` parsing drops unknown keys with a path WARN through one generic rule; do not add per-key reject, ignore, or conversion code"로 바꾼다.
  - 같은 파일 `:25`의 4번 항목을 "A removed key needs no code; it becomes an unknown key. Test key handling with temporary files or byte input; never change the operational `.theora/config/theora.json`."로 바꾼다.

변경 허용 경로:
- `core/config/`
- `cmd/theora/settings_reload.go`
- `cmd/theora/settings_reload_contract_test.go`
- `cmd/theora/compare.go`
- `cmd/theora/compare_contract_test.go`
- `docs/core/design/10-cli.md`
- `docs/core/design/11-config.md`
- `docs/core/design/12-roles.md`
- `docs/core/design/15-engine.md`
- `docs/core/TESTS.md`
- `docs/core/OPERATOR-BRIEF.md`
- `docs/core/REVIEW-PROTOCOL.md`
- `roles/reviewer/agent.md`
- `roles/implementer/skills/store-and-config.md`

touches: `core/config/config.go`, `core/config/context.go`, `core/config/roles.go`, `core/config/contracts_test.go`, `core/config/files_contract_test.go`, `cmd/theora/settings_reload.go`, `cmd/theora/compare.go`, `docs/core/design/10-cli.md`, `docs/core/design/11-config.md`, `docs/core/design/12-roles.md`, `docs/core/design/15-engine.md`, `docs/core/TESTS.md`, `docs/core/OPERATOR-BRIEF.md`, `docs/core/REVIEW-PROTOCOL.md`, `roles/reviewer/agent.md`, `roles/implementer/skills/store-and-config.md`. deps: 없음.

완료 조건:
- `TestConfigParsing`·`TestConfigWrites`·`TestSettingsReload`가 §0 확인을 통과하고, `TestComparisonViews`의 `CompareAddRejections`가 arm의 모르는 키를 거부한다.
- 운영 파일과 같은 형태(`roles.implementer[0]`에 알 수 없는 키가 있는 파일)에서도 `Parse`가 성공한다는 것을 `TestConfigParsing`의 사례 하나가 보인다. 그 사례는 `json:"-"` 필드로 흉내 내지 않고, 실제로 모르는 이름의 키로 만든다.

brief — 왜: 설정 필드를 없애는 변경마다 사람이 운영 `theora.json`에서 그 키를 먼저 지워야 했다. 지우지 않으면 재빌드된 엔진이 시작하지 않는다. 그래서 옛 키마다 안내 코드도 쌓였다. 무엇을: 아는 키만 해석하고 모르는 키는 경로 WARN 뒤 버린다. 콘솔 저장은 모르는 키를 남기지 않는다. 옛 키별 예외 코드를 지운다. 비교 arm은 지금처럼 거부한다. 어떻게: `Config` 타입을 따라 원문에서 모르는 키를 지우는 함수 하나를 `Parse`와 `writeConfig`가 같이 쓴다. 설정 다시 읽기만 WARN하고, 비교 arm은 `Unknown`이 있으면 거부한다.

## 3. 착륙 뒤 운영자 확인

- 엔진이 다시 빌드·교체된 뒤 `run.log`에 WARN이 없는지(지금 운영 파일에는 모르는 키가 없다) 본다. `model-window-roles`가 `Role.ContextTokens`를 지운 뒤에는 `config unknown key path=roles.implementer[0].context_tokens`가 한 번 보이는지 본다. 콘솔에서 역할 하나를 저장한 뒤 파일에서 그 키가 사라졌는지도 본다.
