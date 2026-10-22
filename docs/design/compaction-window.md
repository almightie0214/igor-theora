# 압축 시작선을 응답할 모델의 창과 설정 비율로 정한다 (compaction-window)

## 0. 결과

**원래 요청 (사용자, 2026-10-22)**
- 구현자 run 로그 캡처(입력 265k에서 compaction, 다음 응답 `110k (재사용 5%)`)를 보고: "비용은 들지만, 저걸 265때 하는건 좀 너무 이른게 아닌가 싶어. 컨텍스트 윈도우가 1M인데 왜 265에서 진행한거지?"
- 원인을 듣고: "설계가 잘못돼있네. 모델이 바뀔때 ctx도 바뀌니까 압축 시작선도 모델에 따라 바뀌어야 하는게 맞아."
- "최대 컨텍스트 윈도우 크기의 몇%에서 컴팩션을 시작할지도 설정에서 bar로 드래그해서 결정할 수 있게 하자. 최소값 50%. 최대값 95%"
- 95%의 위험(시작선 위 여유가 고정 프롬프트·출력·도구 결과를 받아야 함)을 듣고: "최대값을 95%로 하되, 그건 최대 창 크기가 아니라 최대창 - 고정값 으로 가져가자." 요약 요청이 작은 모델로 넘어간 경우 나눠 요약하는 것에 동의.

**계기 (직접 잰 관찰, 2026-10-22)**
- implementer 사슬은 hive deepseek-v4.1-flash(1,048,576) → codex gpt-6.1-sol(872,000) → claude-opus-5-5(1,000,000) → xai grok-4.7(500,000)이다(`.theora/config/theora.json`의 `models.capabilities`).
- 역할 창은 사슬 항목 창의 최솟값이다(`cmd/theora/model_roles.go:80` `slices.Min(windows)`, DESIGN §11.2·§7.5). 그래서 deepseek가 응답하는 run도 grok 창 500,000 × 50% = 250,000에서 compaction했다(캡처의 265k).
- 대체 모델 선택은 요청마다 `fileProvider.nextModel`(`cmd/theora/account_switch.go:96`)이 하므로 loop는 보내기 전에 어느 모델이 받을지 모른다. 그래서 최솟값으로 막아 왔다.
- 수위 추정 `inputChars(items) / r`은 instructions·tool 정의(고정 프롬프트)를 넣지 않는다(DESIGN §7.5).

**결과 (관찰할 상태)**
- **시작선은 이번 요청을 실제로 받을 모델의 창으로 정한다.** 받을 모델은 요청마다 fileProvider가 고르므로(사슬 첫 항목부터 쓸 수 있는 첫 대상) 판정도 거기서 한다. loop가 요청 전에 창을 짐작해 하던 compaction(`needsCompaction`)은 없앤다.
  - 기준 창은 `창 − 고정 프롬프트 추정`이고, 고정 프롬프트 추정은 그 요청의 `(requestChars − inputChars(items)) / r`이다. `inputChars(items) / r ≥ 기준 창 × p`(p = 설정 비율)이면 그 모델에는 compaction이 필요하다.
  - loop는 요청마다 `NeedsWindow = floor(inputChars/(r×p) + 고정/r) + 1`(이 입력이 compaction 없이 들어가는 가장 작은 창, 실측 전이면 0)과 첫 대상의 창 `ContextTokens`를 싣는다.
  - fileProvider는 쓸 수 있는 대상을 고른 뒤 그 대상의 창이 양수이고 `NeedsWindow`보다 작으면 보내지 않고 `codex.ErrWindowTooSmall{Provider, Model, ContextTokens}`를 돌려준다. 다음 대상으로 넘어가지 않는다(사슬 순서가 우선순위다). 창 0이나 `NeedsWindow` 0은 지금처럼 보낸다.
  - loop는 그 창의 기준 창으로 compaction한 뒤 요청을 다시 만든다. low-water 25%와 checkpoint 5%도 그 기준 창에 적용한다. 다시 만든 요청이 또 거절되면 거절 창이 직전 compaction 창보다 작을 때만 다시 줄이고, 아니면 `compaction_failed`다.
  - 그래서 작은 대체 모델이 응답한 뒤 큰 첫 모델이 다시 쓸 수 있게 되면 그 큰 창으로 판정한다. 거절된 요청의 model_request event는 응답 없이 남고 대화 복원은 다음 요청이 덮는다(지금 provider 오류 뒤와 같다).
- **요약 요청도 같은 검사를 받고, 작은 창에서는 나눠 요약한다.** checkpoint delta 요청도 `NeedsWindow`를 싣는다. 평소에는 지금처럼 한 번에 요약한다. `ErrWindowTooSmall`이 오면 제거할 causal group을 원래 순서로 묶음마다 그 창에 들어가게 나눠 차례로 요약한다. 각 묶음의 "이전 checkpoint"는 그 앞까지 병합한 다섯 의미 필드다. 묶음 요약 중 더 작은 창으로 또 거절되면 남은 group을 그 창으로 다시 나눈다. group 하나가 그 창에 안 들어가면 `compaction_failed`다(group은 쪼개지 않는다). 기계 필드는 지금처럼 제거 전체에서 한 번 만든다.
  - 묶음 요청마다 보내기 전에 run 예산(`budget`)을 보고, 한도에 닿으면 다음 묶음을 보내지 않고 그 예산 오류로 끝낸다. 묶음 응답의 사용량은 받을 때마다 더한다.
  - 모두 성공하면 compaction note 다음에 묶음 요청·응답 쌍을 순서대로 남긴다(지금처럼 note가 delta 쌍 앞). 중간에 실패하면 note 없이 그때까지의 쌍과 실패한 요청(응답이 있으면 응답도)을 남긴다.
- **설정 비율은 50–95%다.** `limits.compaction_percent`(정수, 기본 50, 50–95 밖은 로드 거부)이며 콘솔 `실행 설정` 탭의 병렬 수 카드에 range bar(min 50, max 95, step 5, 옆에 `N%`)로 두고 바꾸면 자동 저장한다. 다음 run부터 적용하며 열린 run은 바꾸지 않는다.
- **로그로 확인할 수 있다.** compaction note에 `context_tokens`(쓴 창), `start_tokens`(기준 창 × 비율, 정수), `chunks`(delta 요청 수)를 더한다. INFO `role context window`는 항목별 값만 남기고 `minimum`을 뺀다.
- 쓰는 곳이 없는 `agent.ContinuationFits`는 지운다(호출부 0, 테스트 0).
- 저장된 비교 arm snapshot(`tasks.compare`의 Role)은 바꾸지 않는다. 2026-10-22 운영 DB의 비교 Task 18개(done 12, blocked 6)는 모두 `Fallback: null`이고 주 모델 창(1,048,576 또는 500,000)을 가져, 첫 대상 창 `ContextTokens`만으로 같은 판정을 받는다. 새로 만드는 snapshot은 Fallback 대상마다 창을 싣는다(`codex.Target`의 새 필드가 JSON에 들어간다).
- 실제 context 초과가 나면 지금처럼 `budget_exhausted`다. 95%에서는 시작선 위 여유가 기준 창의 5%(1M 창이면 약 48k)라 한 걸음의 큰 출력·도구 결과로 넘칠 수 있고, 그 선택은 사용자 몫이다.

**확인 방법**
- **리뷰 전 필수** (담당: Task 구현자, 환경: attempt worktree의 엔진 candidate gate). 각 Task 단락의 명령이다. designer가 2026-10-22 main ed218dd3에서 두 Task의 명령을 그대로 실행해 모두 exit 0을 확인했다. 전체 검사는 gate가 한다.
- 단언할 내용:
  1. (Task 1, Compaction) 요청의 `NeedsWindow`는 식대로이고 실측 전에는 0이다. instructions를 F자 키우면 같은 Items에서 `NeedsWindow`가 F/r만큼 커진다(시작선은 p × F/r만큼 내려간다). note의 `context_tokens`·`start_tokens`·`chunks`가 쓴 값이다.
  2. (Task 1, Compaction) 가짜 provider가 창 W보다 큰 `NeedsWindow`에 `ErrWindowTooSmall{ContextTokens: W}`를 주면 loop가 W로 compaction(note `context_tokens` W)한 뒤 다시 보내고, 다시 보낸 요청의 `NeedsWindow`는 W 이하다. 같은 대화에서 작은 창 거절 뒤 큰 창 대상이 다시 받으면(거절 없음) 더 compaction하지 않는다. 같은 창으로 다시 거절되면 `compaction_failed`다.
  3. (Task 1, Compaction) delta 요청이 `ErrWindowTooSmall`을 받으면 group 경계에서 나눈 delta 요청들이 차례로 가고 각 `NeedsWindow`가 그 창 이하이며, 둘째 묶음의 이전 checkpoint는 첫 묶음 결과를 담고, 병합 checkpoint의 decisions는 묶음 순서대로 모두 있고 note `chunks`가 묶음 수다. group 하나가 창보다 크면 `compaction_failed`다. 첫 묶음 응답으로 토큰 한도를 넘기면 둘째 묶음을 보내지 않고 `budget_exhausted`(limit)이며 첫 묶음 사용량이 결과 Usage에 있다. 이 예산 중단과 둘째 묶음 provider 실패 두 경우 모두 events에 성공 compaction note가 없고, 첫 묶음 요청·응답 쌍이 그 순서로 남으며, provider 실패 경우에는 그 뒤에 둘째 묶음 요청이 남는다.
  4. (Task 1, AccountSelection) 첫 대상의 계정이 사용량으로 막히고 둘째 대상의 창이 `NeedsWindow`보다 작으면 둘째 대상에 요청을 보내지 않고 `ErrWindowTooSmall`(둘째 대상 provider·model·창)을 돌려준다. 창이 충분하거나 `NeedsWindow` 0이거나 대상 창 0이면 보낸다.
  5. (Task 1, RoleWindows) 엔진 역할의 `ContextTokens`는 첫 항목의 창이고 각 Fallback 대상은 자기 창을 갖는다.
  6. (Task 2, ConfigParsing·ConfigWrites) 기본 50, 50·95 통과, 49·96 거부. `SaveLimits`가 두 키를 쓰고 다른 키를 보존한다.
  7. (Task 2, Compaction) `CompactionPercent` 80이면 같은 입력의 `NeedsWindow`가 50일 때보다 작아져 50에서 거절되던 창이 받고, compaction이 날 때 `start_tokens`가 기준 창의 80%다.
  8. (Task 2, SettingsReload·ConsoleSettings) 바뀐 `compaction_percent`가 다음 run의 agent Limits로 가고 열린 run은 그대로다. `/settings/limits`가 `{max_parallel_tasks, compaction_percent}`를 받아 범위 밖이면 400이고 파일을 쓰지 않는다. 설정 화면 fixture에서 bar가 min 50·max 95·step 5이고 값 글자가 `N%`이며 바꾸면 두 값을 저장한다.
- **착륙 뒤 운영 관찰** (담당: 운영자, 환경: 새 판본 엔진·콘솔): 두 Task 착륙과 엔진 교체 뒤 implementer run의 compaction note에서 deepseek가 응답한 run의 `context_tokens`가 1,048,576이고 `start_tokens`가 대략 `(1,048,576 − 고정) × 50%`인지, INFO `role context window`에 `minimum`이 없는지 본다. 설정 화면에서 bar를 옮겨 `theora.json`의 `limits.compaction_percent`가 바뀌는지 본다.

## 1. 부족한 것

- 1-1. 역할 창이 사슬 최솟값 하나다(`cmd/theora/model_roles.go:80`). 대상별 창이 요청·provider까지 가지 않는다(`codex.Target`에 창이 없다).
- 1-2. 시작선이 창 전체 × 상수 50%이고 고정 프롬프트를 빼지 않으며, 받을 모델을 모르는 loop가 요청 전에 판정한다(`core/agent/compaction_run.go:13·32`, `compaction.go` 수위 함수).
- 1-3. fileProvider가 작은 창의 대상으로 그대로 보낸다(`cmd/theora/account_switch.go` `nextModel`). 작은 창을 알릴 오류가 없다(`core/codex/types.go`).
- 1-4. checkpoint delta는 한 요청뿐이다(`compaction_run.go` `compactIfNeeded`·`checkpointRequest`). 작은 창에서 나눌 길이 없다.
- 1-5. 비율 설정과 화면이 없다(`core/config` Limits, `cmd/theora/console_write.go` `limits`, `cmd/theora/console/views.js` `limitsCard`).
- 1-6. DESIGN §7.5·§8.4·§11.2·§11 limits 단락·§18.9·§18 경로 표가 최솟값 창과 고정 50%를 적는다.

## 2. Task

**`compaction-window` — 시작선을 응답할 모델의 창 − 고정 프롬프트로 정하고 작은 창으로 넘어가면 그 창에 맞춘다** — §0 결과 중 비율 설정을 뺀 전부(비율은 상수 50%). 부족한 것 1-1~1-4, 1-6의 §7.5·§8.4·§11.2.

- `core/codex/types.go`: `Target`에 `ContextTokens int`, `Request`에 `ContextTokens int \`json:"-"\``(첫 대상의 창)·`NeedsWindow int \`json:"-"\``, `ErrWindowTooSmall{Provider, Model string; ContextTokens int}`(Error 문구 `context window too small: <provider>/<model> <창>`)를 더한다.
- `cmd/theora/model_roles.go`: `engine.Role.ContextTokens`는 남은 첫 항목의 창, Fallback 대상마다 자기 창을 싣는다. INFO `role context window`에서 `minimum`을 뺀다.
- `cmd/theora/account_switch.go`: `nextModel`이 대상의 창을 고른 요청의 `ContextTokens`로 옮기고, `Complete`가 고른 대상의 창이 양수이고 `NeedsWindow`보다 작으면 보내지 않고 `Response{Tried}`와 `ErrWindowTooSmall`을 돌려준다. 계정 상태·전환 기록은 바꾸지 않는다.
- `core/agent/loop.go`·`core/agent/compaction_run.go`·`core/agent/compaction.go`: 요청 전 판정(`needsCompaction`과 run 반복의 `compactIfNeeded` 호출)을 없애고, 본 요청과 delta 요청에 `NeedsWindow`·`ContextTokens`(Spec의 첫 대상 창)를 싣는다. 본 요청의 `ErrWindowTooSmall`은 그 창의 기준 창(창 − 고정 추정)으로 compaction하고 다시 요청한다(§0의 재거절 규칙). 기준 창은 지금 `window`를 받는 계획·병합·trim 함수에 넘긴다. 같은 요청 event는 응답 없는 요청으로 남고 대화 복원은 다음 요청이 덮는다(`core/engine/conversation_events.go`는 바꾸지 않는다). delta의 `ErrWindowTooSmall`은 §0대로 group 경계에서 나눠 차례로 요약하고 묶음마다 `budget`을 본다. note에 `context_tokens`·`start_tokens`·`chunks`를 더한다. `ContinuationFits`를 지운다. 비율 상수 50%는 이 Task에서 그대로다. 같은 디렉터리 테스트의 가짜 provider는 `NeedsWindow`가 자기 창보다 크면 `ErrWindowTooSmall`을 주도록 맞춘다.
- `docs/core/design/07-agent.md` §7.5: "엔진은 설정에서 구한 역할 창 ContextTokens를 그대로 넘기며, fallback 목록의 창은 항목별 창의 최솟값이다(§11)"와 "`inputChars / r ≥ context_tokens × 50%`"·low-water·checkpoint 문장을 §0의 기준 창·`NeedsWindow`와 provider의 받을 모델 판정·재거절 규칙·나눠 요약과 묶음 예산·note 필드로 바꾼다.
- `docs/core/design/08-providers.md` §8.4 결과 표: "창 부족(대상 창 < NeedsWindow) | 보내지 않고 `ErrWindowTooSmall` 반환, 전환 없음" 행을 더한다.
- `docs/core/design/11-config.md` §11.2(41·43행): "역할 최솟값"과 "역할 창은 남은 항목 값의 최솟값이며"를 "항목마다 자기 창을 실행 사슬에 싣고 첫 항목 창이 역할 창이다"로 바꾼다.
- `docs/core/TESTS.md`: Compaction 계약에 "응답할 모델의 창에서 고정 프롬프트를 뺀 기준으로 수위를 보고 작은 창에는 그 창에 맞춰 줄이거나 나눠 요약하며", AccountSelection 계약에 "창이 부족한 대상에는 보내지 않고", RoleWindows 계약에 "항목마다 자기 창을 싣고"를 넣는다. 근거 절은 그대로다.
- 테스트: §0 단언 1~3은 `core/agent/contract_compaction_test.go`의 `TestCompaction` 표에, 단언 4는 `cmd/theora/contracts_test.go`의 `TestAccountSelection`에, 단언 5는 `cmd/theora/model_roles_test.go`의 `TestRoleWindows`에 넣는다. `cmd/theora/compare_contract_test.go`(144행 근처, 첫 창 400k·대체 200k에 역할 창 200k를 기대)의 기대값은 첫 항목 창과 대상별 창으로 바꾼다. 새 테스트 파일·새 Go 테스트 함수·TESTS.md 계약 줄은 만들지 않는다.
- 변경 허용 경로: `core/codex/types.go`, `cmd/theora/model_roles.go`, `cmd/theora/account_switch.go`, `core/agent/loop.go`, `core/agent/compaction_run.go`, `core/agent/compaction.go`, `core/agent/checkpoint.go`, `core/agent/contract_compaction_test.go`, `cmd/theora/contracts_test.go`, `cmd/theora/model_roles_test.go`, `cmd/theora/compare_contract_test.go`, `docs/core/design/07-agent.md`, `docs/core/design/08-providers.md`, `docs/core/design/11-config.md`, `docs/core/TESTS.md`.
- touches: 위와 같다.
- 리뷰 전 필수 검사: `go test ./core/agent -run '^(TestCompaction|TestContinuedBudget|TestAgentLoop)$' -count=1`, `go test ./cmd/theora -run '^(TestAccountSelection|TestRoleWindows|TestComparisonViews)$' -count=1`. 전체 검사는 gate가 한다.
- 읽을 DESIGN 절: §7.5 실측 입력과 compaction, §8.4 계정 순서와 모델 사슬, §11.2 역할 창, §3.3 테스트 규칙.

**`compaction-percent` — 압축 시작 비율을 설정 bar로 50–95% 사이에서 정한다** — §0의 비율 설정·단언 6~8. 부족한 것 1-5, 1-6의 §11 limits·§18. deps: `compaction-window`.

- `core/config/config.go`: `Limits.CompactionPercent int \`json:"compaction_percent"\``, 기본 50, 로드 검증 50–95 정수.
- `core/config/limits.go`: `SaveLimits(path, maxParallel, compactionPercent)`가 두 키를 같은 잠금 안에서 쓴다(1–16, 50–95 검사).
- `core/engine/types.go`·`core/engine/settings.go`·`cmd/theora/run.go`: 엔진 `Limits.CompactionPercent`를 설정에서 옮기고 비교·검증에 넣는다(다음 run부터).
- `core/agent/types.go`·`core/agent/loop.go`·`core/agent/compaction_run.go`: `agent.Limits.CompactionPercent`(0이면 50, 50–95 밖은 거부)가 상수 50%를 대신한다. `core/engine/stages.go`·`core/engine/lanes.go`가 settings에서 넘긴다.
- `cmd/theora/console_write.go`·`cmd/theora/console_settings.go`: `/settings/limits`가 `{max_parallel_tasks, compaction_percent}`를 받고 설정 응답 `limits`에 두 값을 싣는다.
- `cmd/theora/console/views.js`·`cmd/theora/console/console.js`: `limitsCard` 제목을 `병렬 수와 압축`으로 하고 `compaction-percent` range 행(라벨 `압축 시작`, 옆 `<output>`에 `N%`, 설명 "창에서 instructions·도구 정의를 뺀 크기의 몇 %에서 대화를 압축할지 정합니다. 높을수록 압축이 드물고 호출마다 입력이 커집니다. 다음 run부터 적용됩니다.")을 더한다. `change`에 자동 저장하고 `input`에는 글자만 바꾼다. 저장 payload·상태 갱신은 두 값을 함께 다룬다.
- `docs/core/design/11-config.md`: 11행 예시와 47행에 `compaction_percent`(50–95 정수, 기본 50, 콘솔 `SaveLimits`가 두 키를 쓴다)를 넣는다. `docs/core/design/07-agent.md` §7.5의 50%를 "`limits.compaction_percent`(기본 50)"로 바꾼다. `docs/core/design/18-console.md` 242행·279행·316행에 압축 시작 bar와 `{max_parallel_tasks, compaction_percent}`를 적는다.
- `docs/core/TESTS.md`: ConfigParsing·ConfigWrites·ConsoleSettings 계약 문구에 압축 비율을 더한다(새 계약 줄 없음).
- 테스트: 단언 6은 `core/config/contracts_test.go`의 `TestConfigParsing`·`TestConfigWrites`, 단언 7은 `core/agent/contract_compaction_test.go`의 `TestCompaction`, 단언 8은 `core/engine/contracts_test.go`·`cmd/theora/contracts_test.go`의 `TestSettingsReload`와 `cmd/theora/console_write_contract_test.go`(`TestConsoleSettings`의 limits 사례)·`cmd/theora/console_account_table_test.mjs`(같은 테스트의 settingsBrowser)에 넣는다. 새 테스트 파일·새 Go 테스트 함수는 만들지 않는다.
- 변경 허용 경로: `core/config/config.go`, `core/config/limits.go`, `core/config/contracts_test.go`, `core/engine/types.go`, `core/engine/settings.go`, `core/engine/stages.go`, `core/engine/lanes.go`, `core/engine/contracts_test.go`, `cmd/theora/run.go`, `core/agent/types.go`, `core/agent/loop.go`, `core/agent/compaction_run.go`, `core/agent/contract_compaction_test.go`, `cmd/theora/console_write.go`, `cmd/theora/console_settings.go`, `cmd/theora/console/views.js`, `cmd/theora/console/console.js`, `cmd/theora/contracts_test.go`, `cmd/theora/console_write_contract_test.go`, `cmd/theora/console_account_table_test.mjs`, `docs/core/design/07-agent.md`, `docs/core/design/11-config.md`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`.
- touches: 위와 같다.
- 리뷰 전 필수 검사: `go test ./core/config -run '^(TestConfigParsing|TestConfigWrites)$' -count=1`, `go test ./core/agent -run '^TestCompaction$' -count=1`, `go test ./core/engine -run '^TestSettingsReload$' -count=1`, `go test ./cmd/theora -run '^(TestSettingsReload|TestConsoleSettings)$' -count=1`. 전체 검사는 gate가 한다.
- 읽을 DESIGN 절: §7.5, §11 limits 단락(47행), §18.9 설정 화면(236–242행)과 경로 표, §15.5 설정 다시 읽기, §3.3 테스트 규칙.
