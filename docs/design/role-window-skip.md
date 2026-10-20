# 창 크기를 모르는 모델 하나 때문에 엔진이 멈추지 않게 한다 (role-window-skip)

## 0. 결과

사용자 요청(2026-10-20): 모델의 context 창 크기를 모른다고 엔진 전체가 멈추는 것은 말이 안 된다. 설계를 바꾼다.

- 엔진 시작과 설정 다시 읽기는 역할 항목의 창을 **설정 양수 값 → 저장된 보일 모델 능력의 창 → 그 provider 카탈로그 → 코드 표** 순으로 정한다. 콘솔 역할 저장 검사(§8.3)와 같은 순서다. 콘솔이 이미 저장해 둔 창을 provider 조회 실패 때문에 버리지 않는다.
- 그래도 창을 모르는 항목은 WARN `role context window unknown`(role·index·provider·model)을 남기고 그 역할의 모델 사슬에서 뺀다. 남은 항목 중 첫 항목이 주 모델, 나머지가 대체 순서다. 역할 창은 남은 항목의 최솟값이다.
- 역할에 남는 항목이 하나도 없을 때만 지금처럼 시작(또는 그 설정 다시 읽기)을 거부한다(exit 2, 기존 안내 문구).
- 비교 arm은 지정한 사슬 그대로를 측정하므로 항목을 빼지 않고, 창을 모르는 항목이 있으면 지금처럼 거부한다. 저장 능력의 창은 비교에서도 쓴다.
- 창 카탈로그는 provider별로 둔다. 같은 모델 이름이라도 다른 provider의 창을 쓰지 않는다.
- 확인: 가짜 provider client로 (1) 카탈로그 조회가 실패해도 저장 능력의 창이 있으면 그 항목을 쓴다, (2) 창을 모르는 첫 항목은 빠지고 다음 항목이 주 모델이 되며 역할 창은 남은 항목의 최솟값이다, (3) 모든 항목의 창을 모르면 오류다, (4) 설정 양수 값이 저장 능력보다 우선한다, (5) 같은 모델 이름의 다른 provider 창을 쓰지 않는다, (6) 비교 arm은 창을 모르는 항목이 있으면 오류다를 단언한다.

### 관측 (2026-10-20, main bc98d8ff)

- 06:22 재빌드 교체와 09:22·09:23 수동 시작이 모두 exit 2로 끝났다. `run.log`: `coral catalog unavailable; falling back to context table`(HTTP 403 `card_required`) 뒤 `role context_tokens configuration error: 모델 deepseek-v4.1-flash-fast의 context_tokens를 roles.implementer에 적어라`.
- `roles.implementer`는 `coral:deepseek-v4.1-flash-fast` → `codex:gpt-6.1-sol` → `xai:grok-4.7` → `claude:claude-opus-5-5`다. 뒤 세 항목은 창을 알 수 있지만 첫 항목 하나로 엔진 전체가 멈췄다.
- 설정 `models.capabilities["coral:deepseek-v4.1-flash-fast"].context_tokens`는 1048576이고 `models.shown`에 있다. 콘솔 역할 저장(`console_settings.go` `roleWindows`)과 설계 대화(§20)는 이 저장값을 쓰지만 엔진 시작 경로(`model_roles.go` `runRoleCatalog`·`resolveRoleList`)는 실시간 카탈로그와 코드 표만 본다. 그래서 저장은 통과하고 실행은 거부했다.
- 창은 compaction·이어가기 판정 기준(§7.4)일 뿐이다. 한 항목의 창을 모르면 그 항목만 쓸 수 없을 뿐, 다른 항목과 다른 역할의 실행을 막을 이유가 없다.

## 1. 부족한 것

1. 엔진 시작·설정 다시 읽기의 창 해석이 저장된 보일 모델 능력을 보지 않는다.
2. 한 항목의 창을 모르면 그 역할 전체와 엔진 시작이 실패한다.

## 2. Task

### role-window-skip — 실행 역할 창에 저장 능력을 쓰고 창을 모르는 항목은 사슬에서 뺀다

읽을 것: 본 설계 §0~2, DESIGN §11.2의 `context_tokens` 두 문단(`docs/core/design/11-config.md`), §8.3 마지막 문단(콘솔 역할 저장의 창 순서).

- `cmd/theora/model_roles.go` `runRoleCatalog`: 설정의 `models`를 받고 카탈로그를 provider별 map(`provider → model → 창`)으로 돌려준다. 역할 목록에 쓰인 provider마다 `models.shown` 항목 중 저장 능력 `context_tokens`가 양수인 것을 먼저 넣고(콘솔 `consoleSavedCatalog`와 같은 규칙; 재사용한다), 실시간 카탈로그 창은 그 provider에서 저장값이 없는 모델에만 채운다. provider 조회와 실패 INFO는 그대로다. 같은 모델 이름이라도 provider가 다르면 창을 섞지 않는다.
- `resolveRoleList`: 각 항목은 그 provider의 map만 `config.ResolveContextTokens`에 넘긴다. 엔진 역할(run 시작·설정 다시 읽기)에서는 항목의 해석이 오류면 WARN `role context window unknown`(role, index, provider, model)을 남기고 그 항목을 건너뛴다. 결과 `engine.Role`의 Provider·Model·Effort·ServiceTier는 남은 첫 항목, `Fallback`은 남은 나머지 항목, `ContextTokens`는 남은 항목의 최솟값이다. 남은 항목이 없으면 지금처럼 `errRunContextInvalid`로 감싼 마지막 오류를 돌려준다. INFO `role context window`는 남은 항목만 남긴다.
- `runRoles` 호출부(`run.go`, `settings_reload.go`)와 `compare.go`의 카탈로그 호출은 설정의 `models`를 넘기고 provider별 카탈로그를 받도록만 바꾼다.
- 비교 arm(`compare.go` `addComparePlan`)은 항목을 빼지 않는다. 비교는 지정한 모델 사슬 그대로를 측정하므로 arm의 어느 항목이든 창을 모르면 지금처럼 거부한다(exit 2). 저장 능력의 창은 비교에서도 쓴다. 이 구분은 `resolveRoleList`의 인자 하나(항목 빼기 허용 여부)로 둔다.
- `config.ResolveContextTokens`, 콘솔 역할 저장의 400 검사, 설계 대화·revise 경로는 바꾸지 않는다.

생산 변경 예상: Go 약 20~35줄. 새 설정 키·API·저장은 없다.

테스트:
- `cmd/theora/model_roles_test.go`에 `TestRoleWindows` 하나를 두고 표로 §0 확인 (1)~(4)를 검사하고, (5) 같은 모델 이름의 다른 provider 창이 섞이지 않는다, (6) 항목 빼기를 허용하지 않는 호출(비교)은 창을 모르는 항목이 하나라도 있으면 오류다를 더한다. provider client는 가짜 함수(오류 또는 고정 창)이며 네트워크·프로세스를 쓰지 않는다.
- `docs/core/TESTS.md` `## cmd/theora`에 `- RoleWindows — 실행 역할 창은 명시 설정·저장된 보일 모델 능력·provider 카탈로그·알려진 표 순으로 정하고 창을 모르는 항목은 모델 사슬에서 빼며 남는 항목이 없을 때만 시작을 거부하며, 비교 arm은 항목을 빼지 않고 거부한다. — DESIGN §11.2`를 더한다.
- 전체 검사는 gate가 한다.

DESIGN (`docs/core/design/11-config.md` §11.2):
- `context_tokens` 문단의 순서를 "설정 양수 값 → `models.shown`에 있는 저장 능력의 양수 창 → 그 provider 카탈로그 양수 창 → 코드 표"로 바꾸고, "→ 오류(exit 2)"를 "창을 모르는 항목은 WARN `role context window unknown` 후 그 역할의 모델 사슬에서 빼고, 남는 항목이 없을 때만 오류(exit 2)"로 바꾼다. 로그 출처 이름(config/catalog/table)은 저장 능력도 catalog로 적는다.
- 다음 문단의 "표에 없는 모델도 설정 로드는 통과하고 실행에 필요한 창을 얻지 못할 때만 실패한다"를 "창을 모르는 항목은 실행 사슬에서 빠지고 역할의 모든 항목이 그럴 때만 실행이 실패한다"로 바꾼다. 역할 창은 남은 항목의 최솟값이다. 비교 arm은 항목을 빼지 않고 창을 모르는 항목이 있으면 거부한다. 콘솔 역할 저장의 400 검사 문장은 그대로다.

변경 허용 경로:
- `cmd/theora/model_roles.go`
- `cmd/theora/model_roles_test.go`
- `cmd/theora/run.go`
- `cmd/theora/settings_reload.go`
- `cmd/theora/compare.go`
- `cmd/theora/console_shown.go`
- `docs/core/design/11-config.md`
- `docs/core/TESTS.md`
- `core/policy/tests_test.go`

touches: `cmd/theora/model_roles.go`, `cmd/theora/model_roles_test.go`, `cmd/theora/run.go`, `cmd/theora/settings_reload.go`, `cmd/theora/compare.go`, `docs/core/design/11-config.md`, `docs/core/TESTS.md`. deps: 없음.

완료 조건:
- `TestRoleWindows`가 §0 확인 (1)~(4)를 통과한다.
- 엔진 시작 경로가 카탈로그 조회 실패 시에도 저장 능력의 창을 쓰고, 창을 모르는 항목 하나로 시작을 거부하지 않는다.

brief — 왜: coral 카탈로그 조회가 403으로 실패하자 implementer 첫 항목의 창을 몰라 엔진 시작이 exit 2로 멈췄다. 콘솔은 같은 모델의 창을 저장해 두었고 나머지 세 항목은 창을 알았다. 무엇을: 엔진 시작·설정 다시 읽기의 창 해석에 저장 능력을 콘솔과 같은 순서로 쓰고, 그래도 창을 모르는 항목은 경고 후 사슬에서 빼며 남는 항목이 없을 때만 거부한다. 어떻게: `runRoleCatalog`가 설정 `models`의 저장 창을 먼저 채우고, `resolveRoleList`가 실패 항목을 건너뛰어 남은 항목으로 주 모델·대체·최소 창을 만든다.

## 3. 착륙 뒤 운영자 확인

- 엔진을 다시 시작해 `run.log`에 coral 항목의 `role context window`(저장 창 1048576) 또는 `role context window unknown` WARN이 남고 엔진이 계속 도는지 본다.
