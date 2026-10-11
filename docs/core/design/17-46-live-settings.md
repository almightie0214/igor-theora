### 17.46 설정 저장은 실행 중인 엔진의 다음 run부터 쓴다 (재시작 없음)

**사용자 요청 (2026-10-10).** "설정 변경은 엔진 재시작 없이 핫로드 가능하게." 지금 `theora run` 자식은 `theora.json`을 시작할 때 한 번 읽는다 (`cmd/theora/main.go`의 `config.Load` → `assembleRunDeps`의 `runRoles`·`engineLimits`). 콘솔 Role·모델 탭의 저장(§17.11-6 `SaveRoles`)은 파일만 바꾸므로 엔진을 정지·시작해야 적용되고, 정지는 열린 run을 `interrupted`로 닫아 gate·review를 처음부터 다시 돌린다 (§17.10 관측). §8의 "roles는 `theora run` 시작 시 읽으므로 모델을 바꾸면 재시작한다"가 지금 상태다.

**결정 (Task `settings-reload` 하나).** 자식이 tick마다 `theora.json`이 바뀌었는지 보고, 바뀌었으면 검증한 값을 바꿔 든다. **열린 run은 시작할 때 고른 값을 끝까지 쓰고, 그 뒤에 여는 run부터 새 값이다.** 자식 재시작·교체(§17.10)는 일어나지 않는다. 감지를 run 시작마다 하지 않고 tick에 두는 이유(사용자 확인 2026-10-10): 새 attempt·Maestro·release는 tick의 admission이 열고, 콘솔 저장은 엔진을 깨우므로(4) 저장 뒤 여는 run은 새 값을 쓴다. `max_parallel_tasks`·`tick_interval`·backoff는 run이 아니라 tick이 쓰는 값이다. 바뀌지 않은 tick의 비용은 몇 KB 파일 읽기와 sha256 하나이고, 네트워크 조회(catalog)는 내용이 바뀐 tick에만 있다.

1. **바꿔 드는 키와 적용 시점.**

   | 키 | 적용 시점 |
   | --- | --- |
   | `roles.*` (아래 babysitter 제외) | 다음에 여는 run(`agentSpec`)부터. 열린 run의 모델·fallback 목록은 그대로다. 이어 가는 run(§17.2·§17.16·§17.22)도 새 run이라 새 모델이며, 다른 모델로 대화를 잇는 것은 §17.15 자동 전환과 같다 (입력 상한은 새 모델의 `ContextTokens`, 넘으면 §7.5 축약. 작은 창으로 바꿔 축약이 실패하면 지금의 실패 경로다). `roles.curator`를 끄면 이미 등록한 교훈 Goal은 지금처럼 implementer로 돈다 |
   | `roles.babysitter` | 켜기는 **다음 implement run**부터 (watch callback은 implement run을 열 때 붙고, 열린 implement에는 붙지 않는다). 끄기와 모델 변경은 **다음 watch run**부터: callback이 머리에서 `settings()`를 한 번 읽어(snapshot) 그 babysitter가 꺼져 있으면 run을 열지 않고 `"", nil`을 돌려주고, 켜져 있으면 `openWatch` 뒤 spec도 **같은 snapshot**으로 만든다 (판정과 spec 사이에 바꿔 들어도 그 watch run은 판정 때의 모델이다) |
   | `limits.max_parallel_tasks` | 다음 admission (바꿔 든 그 tick 포함). 낮춰도 도는 Task는 멈추지 않는다 |
   | `limits.shared_paths` | 다음 admission (바꿔 든 그 tick 포함). 도는 Task는 멈추지 않는다 |
   | `limits.max_attempts`·`max_fix_rounds` | 그 판정을 하는 때 (진행 중 attempt의 다음 실패·fix round 판정부터) |
   | `limits.max_total_tokens`·`max_run_duration`·`no_progress_window`, `tools.run_timeout` | 다음에 여는 run의 `agent.Limits`, 그리고 implement를 다시 열기 전의 이월 확인(§17.2). 열린 run의 예산은 그대로다 |
   | `limits.tick_interval`·`provider_backoff_initial`·`provider_backoff_max` | 다음 대기·다음 backoff 계산 |
   | `tools.run_allow` | 다음에 여는 run의 spec부터, packet은 다음에 만드는 것(`taskPacket`: prepare와 §17.2 재진입)부터. 이어 가는 run(같은 attempt의 복원 §17.2·§17.16, 새 attempt의 대화 상속 §17.22 `bindTalk`)은 대화(`Prior`)에 옛 packet의 목록이 남고 실제 허용은 새 목록이다. **이 어긋남은 받아들인다**: 지금도 `run_allow`를 고치고 재시작한 뒤 이어 가면 `restartAttempt`가 `taskPacket`을 다시 불러 같은 상태가 되며, 좁힌 목록 밖의 호출은 `tool_denied: argv does not match run_allow` 결과로 모델이 안다. attempt마다 목록을 고정·복원하는 것은 이 절의 범위 밖이다 |
   | `models.shown` | 콘솔만 읽는다 (§17.31. 지금도 실행에 영향이 없다) |

   **바꿔 들지 않는 키: `project.*`, `judge`.** 저장소 경로·브랜치·release 브랜치·역할 계약 경로는 `run.lock`·wake·저장소 검증(§17.41)·release 선행 검사와 묶여 있고, `judge`의 url·model은 시작 때 만든 `liveJudge`의 것이다 (켜기·끄기와 키는 이미 호출마다 읽는다, §17.44). 이 키가 시작 때와 다르면 WARN 한 줄(`settings change needs restart`, 키 이름)을 남기고 나머지는 바꿔 든다. 같은 파일로는 한 번만 남긴다 (2-a).

   **인증 멈춤은 바꾸지 않는다.** 역할을 바꿔도 `authPaused`는 지금처럼 자격 파일이 바뀔 때(`canStart`)나 재시작으로 풀린다. 역할 변경으로 멈춤을 푸는 것은 run마다 그 run이 쓴 역할을 들고 있어야 하고 (교체 전에 연 run의 늦은 거부가 새 설정을 다시 멈추지 않게), `fileProvider`의 계정 거부 상태(§17.15-3)도 함께 정해야 해서 이 절의 범위 밖이다 (나중). `pauseAuth`·`authRole`은 `settings()`의 지금 역할을 읽으므로, 교체 전에 연 run의 agent 판정 실패가 교체 뒤에 오면 새 역할의 provider로 멈추고 그 provider의 자격 파일 변경으로 풀린다. 드문 경우이고 멈춤 자체는 맞으므로 받아들인다.

2. **감지 (`cmd/theora`).** `core/config`에 `func Parse(path string, data []byte) (Config, error)`를 둔다 (지금 `Load`의 파일 읽기 뒤 몸체. `Load`는 읽고 `Parse`를 부른다. `path`는 `project.path` 기본값과 오류 문구에 쓰인다). `assembleRunDeps`가 `engine.Deps.Reload func(context.Context) (*engine.Settings, error)`를 채운다. 닫힌 상태는 마지막으로 읽은 파일 바이트의 sha256(§17.11-6 revision과 같은 값)과 시작 때의 `project`·`judge` 값이다. sha256의 초기값은 **빈 문자열**이다: 시작 때 `main.go`가 읽은 바이트는 `assembleRunDeps`에 오지 않으므로 첫 tick이 파일을 한 번 다시 읽어 검증한다 (시작과 첫 tick 사이에 저장된 내용도 이렇게 들어온다. 같은 내용이면 3의 비교에서 바뀐 묶음이 없어 로그도 없다). 호출마다:
   - (a) 파일을 **한 번** 읽는다. 읽지 못하면 오류 (sha256은 적지 않으므로 다음 tick에 다시 본다). 그 바이트의 sha256이 마지막과 같으면 `nil, nil`. 다르면 **먼저** 새 sha256을 마지막 값으로 적는다 — 같은 잘못된 파일로는 오류를 한 번만 돌려준다.
   - (b) 같은 바이트로 `config.Parse` 실패 → 오류. hash와 적용 값은 언제나 같은 파일 버전이다.
   - (c) `project`·`judge`가 시작 때와 다르면 1의 WARN.
   - (d) `runRoles` (catalog 조회와 `ContextTokens` 해석, 시작과 같은 함수) 실패 → 오류. 시작 검사 `checkRoleClients`는 부르지 않는다: 로그인·계정 상태는 run의 요청이 지금처럼 판정하고(인증 멈춤·계정 전환), 클라이언트를 얻지 못한 provider는 `runRoles`가 지금처럼 context 표로 해석한다 (`catalog unavailable` INFO). 그래서 계정이 거부된 상태여도 설정 적용은 막히지 않는다.
   - (e) `&engine.Settings{Roles: roles, Limits: engineLimits(cfg), RunAllow: cfg.Tools.RunAllow}`.

3. **바꿔 들기 (`core/engine`).**
   - `type Settings struct { Roles Roles; Limits Limits; RunAllow [][]string }`와 `Deps.Reload` (nil이면 감지하지 않는다. 테스트 기본값).
   - `Engine.settingsMu sync.Mutex`가 `New` 뒤의 `e.deps.Roles`·`e.deps.Limits`·`e.deps.RunAllow`를 지킨다. 읽기는 `func (e *Engine) settings() Settings` (mutex 아래 복사) 하나로 하고, production 코드의 이 세 필드 직접 읽기를 모두 바꾼다 (2026-10-10 측정 25줄·참조식 30개, `types.go`의 `New`·`validateDeps` 제외). 한 판정·한 spec 안에서는 한 번 읽은 값을 쓴다. 바꿔 들 때 slice는 통째로 바꾸고 제자리에서 고치지 않는다. 테스트가 `New` 뒤 run 전에 `f.e.deps.Limits`·`Roles`를 고치는 것(52줄)은 그대로 둔다 — `settings()`가 `e.deps`를 읽기 때문이다.
   - `Tick` 첫머리, `e.mu`를 잡기 **전에**, `ctx.Err()`가 nil이면 `Reload`를 부른다. catalog 조회 동안 `e.mu`를 쥐지 않으므로 Maestro Actions(§17.5)처럼 `e.mu`를 잡는 goroutine을 막지 않는다 (`Tick`은 `Run`에서 직렬이라 그 tick의 완료 수집·admission은 조회가 끝날 때까지 늦어진다. 조회는 파일이 바뀐 tick에만 있다). 오류 → WARN `settings reload rejected`(error), 지금 값 유지. 단 `ctx`가 취소되어 생긴 오류는 남기지 않는다 (종료 중). 값이 오면 Briefer 빈 값을 `New`처럼 Maestro로 채운 뒤(같은 함수로 뺀다) `validateLimits`와 `validateDeps`의 `ContextTokens` 검사를 통과해야 한다 (실패 → 같은 WARN, 지금 값 유지). 통과하면 mutex 아래 세 필드를 바꾸고 INFO `settings reloaded`(바뀐 묶음 `roles`·`limits`·`run_allow`)를 남긴다. 바뀐 묶음이 없으면 (공백·`models.shown`·`project`만 바뀜, 첫 tick의 같은 내용) 로그도 없다.
   - `agentSpec(ctx, a, role)`은 `settings()`를 한 번 읽어 `agentSpecWith(ctx, a, role, s Settings)`를 부른다 (몸체는 지금의 `agentSpec`이고 `e.deps`의 세 필드 대신 `s`를 읽는다). `watchCallback`의 반환 함수는 머리에서 `s := e.settings()`를 읽어 `s.Roles.Babysitter.Provider`가 비었으면 `"", nil`을 돌려주고, 아니면 `openWatch` 뒤 `e.agentSpecWith(ctx, w, "babysitter", s)`로 spec을 만든다 (1의 babysitter 행). 교차 실행을 재현하도록 `Engine`에 테스트만 채우는 훅 `afterWatchCheck func()`(nil이면 부르지 않음, `afterSelectedHead`와 같은 꼴)를 두고 판정 직후 부른다.
   - `taskPacket`·`agentSpec`의 `RunAllow`는 각각 그때의 `settings().RunAllow`다 (1의 `tools.run_allow` 행. 지금과 같은 자리에서 읽는 값만 바뀐다).

4. **콘솔.** `POST /settings/roles`가 저장에 성공하면 `connectWake`로 자식을 깨운다 (`/goal/add`와 같다. `tick_interval`을 기다리지 않는다). 409·400·500이면 깨우지 않는다. Role·모델 탭 머리 설명에 한 줄: `저장하면 실행 중인 엔진이 다음 run부터 씁니다. 진행 중인 run은 원래 모델로 끝납니다.` 거부(2의 오류)는 엔진 로그 WARN만 남긴다: 콘솔의 저장은 이미 같은 검사(창 크기 §17.34, 목록 선택 §17.31)를 하므로 거부는 손으로 고친 파일에서만 생긴다.

**바뀌는 문장.** 이 Task가 고친다: §8의 "roles는 `theora run` 시작 시 읽으므로 모델을 바꾸면 재시작한다" → "roles·limits·tools는 실행 중에도 다시 읽어 다음 run부터 쓴다 (§17.46)". §11의 `context_tokens` 문단 "`theora run` 시작 시" 뒤에 "(§17.46으로 다시 읽을 때도)"를 넣는다. §11 끝에 "`project`·`judge` 밖의 키는 저장하면 실행 중인 자식이 다음 tick에 바꿔 든다 (§17.46)." 한 줄.

**예산.** `core/engine` 약 +50 (`Settings`·mutex·읽기 함수·`Tick` 머리·검증·watch snapshot·`agentSpecWith`), `core/config` 약 +5 (`Parse`), `cmd/theora` 약 +40 (감지 closure·wake). §3.1 상한에 막히면 측정값으로 올리고 `core/policy`를 같은 PR에서 고친다 (사용자 규칙). §17.45 뒤 engine 상한은 내려간 측정값이 기준이다.

**순서.** engine을 건드리므로 열린 engine Goal(G-71 `p2-engine-split-1`, 그 뒤 `p2-engine-split-2`)이 끝난 뒤 등록한다. §17.45 뒤 release 흐름은 `core/release`의 `Runner`가 호출마다 `e.deps`에서 만드는데, 거기서 읽는 `ReleaseBranch` 등은 바꿔 들지 않는 값이고 reviewer 모델은 `Host.Review` → `agentSpec`이 `settings()`로 고른다.

**완료 조건.**
- `core/engine/settings_reload_test.go` (fixture, scripted provider):
  - `TestSettingsReloadNextRun`: `MaxParallelTasks` 1, implementer 모델 A로 Task 1의 implement run이 열려 provider 응답을 기다리는 동안 `Reload`가 implementer 모델 B와 `MaxParallelTasks` 2를 돌려주면, 그 tick에 Task 2가 시작되고 Task 2의 첫 `model_request`는 B, Task 1의 열린 run의 다음 `model_request`는 A다. INFO `settings reloaded`의 묶음은 `roles`·`limits`다. 다음 tick의 `Reload`가 `nil, nil`이면 로그가 없고, 같은 값의 `Settings`가 와도 로그가 없다.
  - `TestSettingsReloadRejected`: `Reload` 오류 → WARN `settings reload rejected`, `settings()` 그대로; `TickInterval` 0인 값 → WARN, 그대로; implementer `ContextTokens` 0인 값 → WARN, 그대로; 취소된 `ctx`의 오류 → WARN 없음.
  - `TestSettingsReloadBabysitter`: babysitter가 켜진 채 열린 implement run의 watch 트리거 전에 `Reload`가 babysitter를 끄면 watch run이 열리지 않는다; 꺼진 채 연 implement run 도중 켜면 그 run에는 watch run이 없고 다음 implement run에는 있다; `afterWatchCheck`에서 babysitter 모델을 A에서 B로 바꿔 들거나 끄면 그 watch run의 `model_request`는 A이고, 다음 watch 트리거는 B로 열리거나(바꾼 경우) 열리지 않는다(끈 경우).
  - `TestSettingsReloadRunAllow`: implement run이 목록 X로 열린 뒤 `Reload`가 목록 Y를 주면, 그 run의 spec은 X로 끝나고 같은 attempt의 다음 run(review) spec과 다음 attempt의 packet·spec은 Y다.
  - 기존 engine 테스트는 단언을 바꾸지 않고 통과한다.
- `core/config/parse_test.go`의 `TestParseMatchesLoad`: 같은 바이트로 `Parse`와 `Load`가 같은 `Config`를 돌려준다 (`project.path` 기본값 포함).
- `cmd/theora/settings_reload_test.go` (네트워크 없음, fake provider·`httptest`): 첫 호출은 시작과 같은 파일이어도 `Settings`를 돌려준다; 그다음 같은 파일 → `nil, nil`; `roles.implementer` 모델 변경 → 새 `Settings` (catalog 없는 fixture에서 context table로 `ContextTokens`); 잘못된 JSON → 오류 한 번, 같은 파일로 다시 부르면 `nil, nil`, 고친 파일 → `Settings`; `project.branch` 변경 → WARN 한 줄과 나머지 적용, 같은 파일로 다시 부르면 WARN 없음; 로그인하지 않은 provider의 역할 → 오류가 아니라 context table로 해석한 `Settings`; 읽기 사이 저장 — 테스트 훅으로 (a)의 읽기 직후 파일을 바꾸면 그 호출은 읽은 바이트의 값을, 다음 호출은 바뀐 파일의 값을 돌려준다.
- `TestConsoleRolesSaveWakes` (`cmd/theora/console_write_test.go`): `POST /settings/roles` 성공 → wake 리스너가 접속 하나를 받는다; revision 불일치 409 → 접속 없음.
- `go run ./cmd/structurecheck -root .`에 hard finding이 없고 `theora gate` exit 0.

**변경 허용 경로.** `core/engine/*.go` 중 production 파일(세 필드 읽기 교체, `Tick` 머리, watch snapshot·`agentSpecWith`·`afterWatchCheck`)과 새 `core/engine/settings.go`·`settings_reload_test.go`, `core/config/config.go`·새 `core/config/parse_test.go`, `cmd/theora/run.go`·`model_roles.go`·`console_write.go`·`console_write_test.go`·새 `cmd/theora/settings_reload.go`·`settings_reload_test.go`, `cmd/theora/console/views.js`(문구 한 줄), `core/policy/*_test.go`(상한), `docs/core/DESIGN.md`(§3.1 측정값, 위 바뀌는 문장, 이 절에 측정값 기록만).

**나중.** 역할 변경으로 인증 멈춤 풀기 (run별 역할 기록, 계정 거부 상태 정리). `project`·`judge` 바꿔 들기. 콘솔의 거부 표시.

**운영 확인 (Goal 뒤 운영 세션).** 교체 뒤 콘솔에서 implementer 모델을 바꾸고 엔진 로그에 `settings reloaded`가 뜨는지, 이미 열린 implement run은 원래 모델로, 그 뒤 run은 새 모델로 `model_request`가 남는지 실제 DB로 본다. 근거는 `.theora/evidence/`에 남긴다.

