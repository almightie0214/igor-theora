### 17.28 방향 감독 (babysitter): implement run 도중 흔적과 diff를 읽고 한 마디 한다

**철회 (2026-10-14).** 비용·nudge 분류·Jev 실험 측정 뒤 사용자는 "기계 규칙만 남기고 babysitter를 없앤다", 이어 "package_test 규칙은 빼고 둘만"으로 결정했다. 역할·새 watch run·예약 Goal 생성·설정 카드는 제거한다. 17.28-1~6은 이력이며 현재 계약은 17.28-7이다. 옛 설정 키는 무시·WARN 뒤 역할 저장에서 소거하고 옛 DB 행은 유지한다.

**배경 (Issue #405, 2026-10-09 사용자 결정으로 설계).** 지금 implement run을 보는 눈은 둘뿐이고 둘 다 늦다. reviewer는 submit 뒤의 diff를 보고, Maestro는 `blocked`·`tell`일 때만 돈다. 기계적으로는 열심히 진행하지만 spec이 요구하지 않는 범용 엔진·새 상태 모델·설정 화면을 만들거나, 확인하지 않은 API·제약을 사실로 놓고 그 위에 쌓거나, 반례가 나왔는데 같은 접근을 반복하거나, 완료 기준을 자기 편하게 바꾸는 run은 submit까지 아무도 돌려세우지 않는다 (p2-ops implement 하나가 요청 396개·전체 입력 19.6M이었다, §17.4). 이 절은 run 도중 **두 번 이하**의 짧은 점검으로 그런 방향을 되돌릴 기회를 만든다. 완성된 결과의 사후 리뷰(reviewer)와 막힌 Task의 복구(Maestro)를 대체하지 않는다.

**사용자 결정 (2026-10-09).** (1) 시점은 첫 쓰기와 run 예산의 33%·66%다 (2026-10-12 개정: 17.28-6). (2) 점검 동안 implementer는 기다린다 (동기). (3) 권한은 조언뿐이다: `ok` 또는 `nudge`. 중단·실패·전이는 없다.

#### 17.28-1 역할 `babysitter`

다섯 번째 역할이며 §1.3·§17 머리의 "역할 추가" 금지는 이 역할에 한해 푼다 (`maestro`·`briefer`와 같은 예외). `roles/babysitter/agent.md`(4,000~16,000자, §12). Maestro 계약은 16,000자에 닿아 있어 거기에 얹지 않는다.

- **설정 `roles.babysitter`** (§11 형식, 선택). **키가 없으면 감독은 꺼진다** (opt-in. briefer와 다르다: 비용이 드는 새 run이므로 설정한 사람만 켠다). 키가 있으면 object는 `roles.maestro`(그것도 없으면 implementer, §17.5) 첫 항목의 키별 상속 후 길이 1, 배열은 상속 없이 필수 값을 직접 적는다 (§17.15-1·§17.13과 같은 규칙). `config.SaveRoles`(§17.11-6)는 `babysitter` 키를 다른 역할과 **다르게** 다룬다: 비어 있지 않은 값은 물려받을 값(maestro)과 같아도 **항상 쓴다** (§17.11-6의 "물려받을 값과 같으면 쓰지 않는다" 규칙을 적용하면 켠 것이 사라진다), **빈 값으로 저장하면 키를 지운다** (끄기). 설정 화면 Role·모델 카드는 다섯째(`babysitter`)이며 "끄기"는 카드의 provider를 비우는 것이다.
- **읽는 것.** implementer의 worktree(§7.3 `read_file`·`list_dir`·`search`, 같은 경로 경계). implementer는 점검 동안 멈춰 있으므로(17.28-3) 읽기는 안전하다. `run`·쓰기 tool·`read_output`은 없다.
- **종료 tool.** `ok`(인자 없음. 아무것도 바꾸지 않는다), `nudge`(`text`, ≤2,000자. implementer에게 보내는 한 마디). 둘 다 종료 tool이며 §7.2대로 뒤의 호출은 무시한다. result는 `{"action":"ok"}` 또는 `{"action":"nudge","text":..}`.
- **계약 `roles/babysitter/agent.md`.** #405의 네 질문이 전부다: (a) 현재 접근의 핵심 전제를 실제 코드·tool 결과가 뒷받침하는가 (존재하지 않는 API·확인하지 않은 제약을 사실로 쓰고 있지 않은가), (b) 새 작업·추상화·파일이 Task spec 달성에 필요한가 (별도 개선이나 막연한 미래 요구를 끌어오지 않았는가), (c) 반례(실패한 test·gate 출력·finding)가 나왔는데 같은 접근을 반복하는가, (d) 원래 문제 대신 테스트·완료 기준을 자기에게 편하게 바꾸고 있지 않은가. 원칙 셋을 계약에 쓴다. **변경이 크다는 것은 사유가 아니다** (근거와 대안 비교가 있는 재설계는 둔다). **주장과 관측을 가른다** (implementer의 message·summary는 주장이고 diff·tool 결과·읽은 코드가 근거다. 주장이 판정을 가르면 tool로 코드를 읽어 확인한다). **근거가 없으면 `ok`다** (의심만으로 nudge하지 않는다. nudge는 무엇을 봤는지(파일·호출·diff 줄), 그것이 spec의 어느 문장과 어긋나는지, 무엇을 확인하거나 바꾸라는지 세 가지를 담고 새 요구를 만들지 않는다). DESIGN은 Task spec이 가리키는 절만 읽는다 (§12). 같은 run의 이전 `# Direction check`(17.28-2의 흔적에 들어 있다)를 반복하지 않는다.

- **reviewer와의 경계.** gate 뒤 후보 전체의 일반 정확성 검사는 reviewer의 일이다. babysitter는 submit 직전 완성된 diff에도 네 질문만 적용하고, Task가 이름 붙인 완료 조건 테스트의 존재·Touches와 Allowed 밖 변경의 Task 또는 §3.5 근거·충돌 해소의 양쪽 의도 유지를 확인한다. 일반 오류 경로·취소·경계 입력을 찾아 리뷰하지 않는다. 우연히 본 구체적 결함이 Task 문장과 모순되면 첫 질문의 근거로 nudge할 수 있다.

#### 17.28-2 시점과 재료 (`core/agent`)

implement run에서만 (reviewer·maestro·briefer·`MaestroOnce`·compaction delta 요청에는 없다). `agent.Spec.Watch func(ctx context.Context, trigger, trace string) (string, error)`가 nil이면(역할 미설정) 아무것도 하지 않는다.

- **시점 (2026-10-12 개정).** 두 조건이 각각 **run마다 한 번**이며 run당 최대 2회다.
  1. `written_200`: 이 run의 작성 줄 수가 200 이상이 된 뒤 처음 오는 §7.2 반복 머리에서, `budget` 검사 다음·compaction 전에 판정한다. 상수 `watchLines = 200`이다. 실행된 쓰기의 합으로 `write_file`은 `content`, `edit_file`은 `new`의 줄 수(`strings.Count(s, "\n")+1`), `delete_file`은 1이다. 거부됐거나 결과가 `tool_error:`인 호출은 세지 않는다.
  2. `submit`: implementer가 `submit`을 부르면 **받아들이기 전에** 판정한다. 이 run에서 실행된 쓰기가 하나라도 있거나, 이어 간 run(`Spec.Continued`)이고 worktree에 base 대비 변경이 있으면 열린다. 변경은 `checkpointChangedFiles`의 목록이 비어 있지 않은지로 판정하며 git 읽기 실패도 점검한다 (점검 자체는 fail-open). 쓰기 상태는 loop에 남으므로 compaction에도 잃지 않는다. 새 fix round는 `Continued`가 거짓이라 앞 round 변경만으로 점검하지 않는다.
  같은 순간 둘이 참이면 한 번 점검하고 trigger는 `written_200,submit`이다. `written_200` 뒤 더 쓰지 않아도 submit 점검은 따로 온다. 쓰기와 변경이 없는 submit, `ask_user`에는 점검이 없다. `budget_33`·`budget_66`은 없앤다. 오래 헤매는 run은 §7.6 무진전 판정이 맡는다.
  **셈은 run 단위.** 이어 간 run(§17.2·§17.16)·fix round도 작성 줄과 소진 표시를 0부터 센다. `Spec.Prior`의 호출은 세지 않는다 (앞 round 대화도 들어온다). 같은 round에서 끊겼다 이어 가면 200줄을 다시 쓰거나 submit nudge 직후 다시 submit할 때 점검이 반복될 수 있다. 이 반복은 받아들이고 17.28-6의 측정에 남긴다.
  **submit 앞의 점검 장치.** 같은 응답에 쓰기와 submit이 와도 두 조건 중 미결인 것을 합쳐 점검한다. `ok`(또는 실패)면 submit을 받아들인다. `nudge`면 submit을 받아들이지 않고 그 `function_call`에 `function_call_output` `tool_error: direction check pending; read the # Direction check message, then adjust or submit again`을 붙인 뒤 `# Direction check`를 붙이고 다음 요청으로 간다 (호출은 답을 받았으므로 대화는 유효하다, §7.2). 그 run에서 submit 시점은 소진됐으므로 다시 온 submit은 바로 받아들인다. 종료 tool 뒤의 호출 무시 규칙은 그대로다.
- **흔적 `trace`.** agent가 만든다 (items의 형식을 agent가 소유한다). packet(`items[0]`)을 뺀 대화를 순서대로 한 줄씩: tool 호출은 `<n>. <tool>(<인자 머리 120자>) → <결과 머리 80자 또는 [N bytes]>`, engine이 넣은 user message(`# Round`·`# Checkpoint`·`# Operator answer`·`# Restart`·`# Direction check`)는 제목과 본문 (`# Checkpoint`는 8 KiB까지), assistant `message` text는 전문(항목당 2,000자까지). `reasoning`은 넣지 않는다 (Codex는 암호화돼 있고 Claude·xAI도 쓰지 않는다. 판정 재료는 행동과 결과다). 전체가 64 KiB를 넘으면 **가장 오래된 줄부터** 접고 첫 줄에 `[N earlier lines omitted]`를 둔다 (checkpoint가 있으면 그 전 기록은 이미 요약돼 있다).
- **변경 `changes`.** agent가 worktree에서 만든다 (§17.4 checkpoint의 `changed_files`와 같은 `readGit`): `git status --porcelain`, `git diff --stat <base_commit>`, `git diff <base_commit>` 본문. 본문은 64 KiB까지이며 넘으면 끝을 잘라 `[truncated N bytes]` (§7.3 `diff`와 같은 규칙. 순서가 의미다). `trace` 끝에 `# Changes` 제목으로 붙여 하나의 `trace` 문자열로 넘긴다.
- **결과.** `Watch`가 돌려준 text가 비어 있지 않으면 대화 끝에 user message **`# Direction check`** + 빈 줄 + text를 붙이고 다음 요청으로 간다. 비어 있으면 아무것도 붙이지 않는다. 어느 쪽이든 implement run에 `note` `{"watch":{"trigger":"<trigger>","nudged":true|false}}`를 남긴다 (text는 다음 `model_request`에 있으므로 note에 중복하지 않는다).
- **실패는 run을 실패시키지 않는다 (fail-open).** `Watch`가 오류를 돌려주면 WARN(`task`·`run`·`trigger`·사유) 한 줄과 note `{"watch":{"trigger":..,"error":"<사유>"}}`를 남기고 그 반복을 계속한다 (compaction의 fail-closed와 반대다. 조언이 없다고 구현을 멈추지 않는다). 예외는 run 자체의 취소다: 부모 ctx가 끝났으면(Ctrl+C·교체·`max_run_duration`) `interrupted`·`budget_exhausted` 등 §7.2의 기존 판정 그대로다.
- **§17.4 보호.** compaction은 종류별 가장 최근 `# Direction check`를 보호 목록에 더한다 (`# Round`·`# Restart`·`# Operator answer`와 같은 자리). 더 오래된 것은 제거 대상이며 checkpoint delta의 `decisions`가 받아 적는다.
- **무진전·예산.** `# Direction check`는 §7.6 무진전 판정을 초기화하지 않는다. 점검 run의 토큰은 implement run의 예산에 더하지 않는다 (별도 run이다, 17.28-3).
- **implementer 계약 (`roles/implementer/agent.md`, 16,000자 안).** 한 단락을 더한다: "`# Direction check`는 네 흔적과 diff를 그 시점에 읽은 감독의 한 마디다. finding이 아니며 `dispositions`에 넣지 않는다. 지적이 맞으면 방향을 바꾸고, 아니면 왜 현재 방향이 맞는지 한두 문장으로 적고 계속한다. 이것 때문에 멈추거나 `ask_user`하지 않는다 (spec의 실제 모순을 드러낸 경우만 예외)."

#### 17.28-3 점검 run (`core/engine`)

engine이 `Spec.Watch`를 채운다. 호출은 implement run의 attempt goroutine 안에서 **동기로** 일어나며(implementer는 돌아올 때까지 기다린다) tick의 mutex를 잡지 않는다. 동시 점검 수는 동시 implement run 수를 넘지 않는다 (슬롯을 따로 쓰지 않는다. Maestro·brief·release와 따로 센다).

- **run 행.** `stage='watch'`(§5 CHECK에 더한다. 재구성 규칙은 §17.9와 같다). brief run처럼 작업 Task에 매달지 않고 **예약 Goal `theora-babysitter`**(Task `babysitter` 하나, §17.13의 `theora-briefer`와 같은 멱등 생성·`closed: reserved for watch runs`·표시 제외 규칙)에 매단다. 이유는 §17.13과 같다: 작업 Task의 "가장 최근 run"을 보는 판정(§17.2 재진입·§17.16·§17.22 이어받기·Maestro 시작 조건·`status`의 현재 stage)이 `maestro`를 문자열로 제외하는 자리가 스무 곳이라, 거기에 `watch`를 더하는 대신 attempt 밖에 둔다. `attempt`는 0, `round`는 그 Task의 watch run 순번, `worktree`는 implementer의 worktree 경로(기록용. 만들지도 지우지도 않는다), `base_commit`은 implement run의 base. 점검 run의 첫 `note`는 `{"watch_of":{"run":<implement run id>,"task":"<goal>/<task>","trigger":"<trigger>"}}`다 (작업 Task와의 연결은 이 note와 implement run의 `watch` note 둘이다). 사용량은 Goal별 사용량에 `theora-babysitter` 행으로(run이 있을 때만, §17.20-6), 역할별 탭에 `watch`로 보인다 (`store.StageUsage`). 작업 Task의 run 목록·log에는 점검 run이 없고 note와 다음 `model_request`의 `# Direction check`만 보인다.
- **시작 조건과 provider 격리.** `roles.babysitter`가 있고 아래 **watch backoff** 중이 아닐 때만 run을 연다. 아니면 run 없이 `("", nil)`을 돌려주고 implement run에 note `{"watch":{"trigger":..,"skipped":"<failure>"}}`를 남긴다 (조언을 기다리느라 implementer를 세우지 않는다). 점검 run의 provider 실패는 **engine의 admission 상태를 건드리지 않는다**: `Spec.Provider`는 다른 stage의 `observedProvider`(요청 실패를 engine 전역 `authPaused`·`backoff`에 반영한다)가 아니라 `Deps.Provider` 그대로이고, `pauseAuth`·`stopForAuth`를 부르지 않는다 (조언 역할의 장애가 건강한 implementer provider의 새 Task 시작을 막아서는 안 된다). 대신 engine은 메모리에 `watchBackoffUntil`(시각)과 사유 하나를 둔다: 점검 run이 `provider_unavailable`·`provider_rejected`로 끝나면 지금부터 **30분**(상수) 동안 모든 점검을 건너뛰고 WARN 한 줄(`provider`·사유·해제 시각)을 남긴다. 그 밖의 실패(`budget_exhausted`·`no_progress` 등)는 backoff를 만들지 않는다. 재시작하면 backoff는 사라진다. `run.state`·`status`에는 더하지 않는다 (note와 WARN으로 충분하다).
- **packet (§7.7 순서).** `# Goal`(title, spec), `# Task`(id, title, spec, `touches`, `Allowed` 경로, attempt, round), `# Trigger`(trigger와 "이 점검은 run당 최대 2회 중 몇 번째"), `# Trace`(17.28-2의 trace. `# Changes`를 포함한다), `# Finish`("근거 있는 이탈이면 `nudge`, 아니면 `ok`"). packet 조립은 engine의 순수 함수(`watchPacket`)다.
- **Spec.** 역할 `babysitter`, `CacheKey` = `<goal>/<task>/a<attempt>/babysitter`, tools는 17.28-1, `Limits`는 역할 기본값에 **`MaxRunDuration` 10분**(상수. implementer가 기다리는 시간의 상한)·`MaxTotalTokens`는 설정값. `Actions`는 없다 (상태를 바꾸지 않는다). `OutputDir`는 implement run의 것(§17.6. 읽기 tool만이라 쓰지 않는다).
- **결과.** `ok` → `("", nil)`. `nudge` → `(text, nil)`. 종료 tool 없이 끝난 run(`budget_exhausted`·`no_progress`·`no_submit`·`compaction_failed`·`provider_*`·`tool_denied`)은 그 failure로 닫고 `("", err)`를 돌려준다 (agent가 17.28-2의 fail-open으로 처리한다). `provider_unavailable`·`provider_rejected`는 위 watch backoff만 세운다 (`pauseAuth` 없음). ctx 취소면 `interrupted`로 닫고 ctx 오류를 돌려준다.
- **재기동 (§4.6 자리).** 엔진 자식이 시작할 때 `running`인 watch run을 `interrupted`로 닫는다 (`resetBrief`와 같다). implement run의 §17.2 복원은 바뀌지 않는다: 점검 중 끊기면 implement run의 마지막 `model_request`로 복원되고(nudge는 아직 요청에 없다), 복원한 run은 자기 run의 trigger를 다시 센다. `submit`은 worktree 변경으로도 열린다. 같은 round 반복은 받아들이고 17.28-6의 측정에 남긴다.
- **§17.10 교체 대기.** 점검 run은 engine이 따로 추적하는 작업이 아니다. implement run이 열려 있다는 판정(§17.10-4)이 그대로 적용되며, 교체가 implement run을 끊으면 ctx 취소로 점검 run도 `interrupted`가 된다.
- **§13.** babysitter가 닿는 파일시스템은 implementer의 worktree뿐이고(읽기), 네트워크·외부 CLI는 더하지 않는다.

#### 17.28-4 바뀌는 문장과 예산

이 절의 Task가 고친다: §1.3·§17 머리(역할 추가 예외에 `babysitter`), §2.1(`roles/babysitter/`), §5(CHECK에 `watch`), §7.2(루프 의사코드에 점검 단계 한 줄), §7.7(engine이 넣는 메시지에 `# Direction check`), §11(기본값 JSON 블록은 바꾸지 않는다 — `config_test`가 `Default()`와 글자 단위로 비교하고 `init`이 그것을 쓴다. 블록 뒤에 opt-in 예시 한 줄 `"babysitter": {"provider": "codex", "model": "gpt-6-astra", "effort": "high"}`과 "없으면 꺼짐" 문장을 더한다), §12(다섯 파일, babysitter 한 줄), §17.4(보호 목록), §17.11-6(`SaveRoles`의 `babysitter` 키와 끄기), §17.13(설정 화면 카드 다섯째), §17.20-6(`theora-babysitter` 행).

예산: `core/agent` 약 100줄(trigger 상태 셋, trace·changes 조립, callback·메시지·note, 역할·tool schema), `core/engine` 약 160줄(예약 Goal, 점검 run, packet, 시작 조건, reset), `core/config`·`core/store` 약 30줄, `cmd/theora` 약 30줄(설정 카드·사용량 탭 이름). §3.1 상한을 넘으면 같은 PR에서 올리고 `core/policy`의 값을 고친다 (2026-10-07 사용자 결정: 상한을 올리지 쪼개지 않는다). 예상: `core/engine` 6,400 → 6,600, `core/**` 합계 16,700 → 17,100.

**측정 (이 절이 병합된 뒤 첫 두 Goal, 운영 세션).** events로 센다: implement run당 점검 수와 trigger 분포, `nudge` 비율, nudge 뒤 implementer가 방향을 바꿨는지(다음 10개 호출의 파일·명령이 nudge가 가리킨 것인지)와 거절한 비율, 점검 run의 토큰·시간(implementer 대기 시간), 점검 실패·건너뜀 수. nudge가 reviewer finding을 줄였는지는 같은 Task의 review round 1 findings 수로 본다. 결과는 17.28-6에 적고 시점과 상한을 조정한다.

#### 17.28-5 Task (Goal `p2-babysitter`)

절 순서와 무관하게 지금 등록한다 (2026-10-09 사용자 결정). Task 둘을 차례로 (둘 다 `core/policy`와 DESIGN을 고칠 수 있어 의존 사슬). 테스트는 실제 provider 네트워크와 운영 `.theora/`를 쓰지 않는다.

1. **`babysit-agent`** (17.28-1의 역할·tool·계약, 17.28-2 전부). 완료 조건: `TestWatchTriggersOnFirstWriteAndBudgetThirds`(scripted provider: 두 번째 응답의 `edit_file` 뒤 다음 요청 전에 `Watch`가 trigger `first_write`로 한 번, 누적이 1/3·2/3를 넘는 반복에서 `budget_33`·`budget_66`으로 각 한 번, 그 뒤 없음. 거부된 `write_file`은 세지 않음. 같은 반복에 둘이 참이면 한 번에 `first_write,budget_33`. 같은 응답에 `write_file`과 `submit`이 함께 오면 submit을 받아들이기 전에 `first_write` 점검이 한 번 있고, `nudge`면 submit은 `tool_error`로 거절되고 `# Direction check` 뒤 다음 요청이 가며 그 다음 `submit`은 바로 받아들여짐, `ok`면 submit이 그대로 받아들여짐. reviewer·maestro·briefer run과 `Watch` nil에서는 호출 없음. 이어 간 run(`Continued`)은 복원한 대화의 쓰기를 세지 않음), `TestWatchNudgeAppendsDirectionCheck`(`Watch`가 text를 돌려주면 다음 `model_request`의 마지막 item이 `# Direction check` user message이고 note `{"watch":{"trigger","nudged":true}}`; 빈 문자열이면 item 없음·`nudged:false`), `TestWatchFailureDoesNotFailRun`(`Watch` 오류 → WARN·note `error`, run은 submit까지 감. 부모 ctx 취소 중의 오류는 `interrupted`), `TestWatchTraceOmitsReasoningAndFoldsOldest`(trace에 reasoning 없음, tool 줄 형식, engine 메시지 전문, 64 KiB 초과 시 오래된 줄부터 접고 머리줄 개수, 끝에 `# Changes`의 status·stat·diff), `TestCompactionProtectsLatestDirectionCheck`(가장 최근 것은 남고 더 오래된 것은 제거 대상), `TestBabysitterEndsWithOkOrNudge`(역할 `babysitter`: `ok` → result action ok, `nudge` text 2,000자 초과는 tool 오류, 쓰기 tool·`run`·`read_output` 호출은 모르는 tool로 거부, `.git`·`.theora` 경로 거부). `roles/babysitter/agent.md`(17.28-1의 네 질문·세 원칙)와 implementer 계약의 한 단락(§12의 글자 수 안)을 이 Task가 쓴다.
   - 변경 허용 경로: `core/agent/**`, `roles/babysitter/**`, `roles/implementer/agent.md`, `core/policy/**`(상한만), `docs/core/DESIGN.md`(§7.2·§7.7·§12·§17.4의 17.28-4 문장, §3.1의 측정한 상한 변경, §17.28만).
2. **`babysit-engine`** (17.28-1의 설정·저장·카드, 17.28-3 전부). 완료 조건: `TestBabysitterRoleOptIn`(core/config: 키 없음 → `Roles.Babysitter`가 비어 있고 engine `Spec.Watch` nil; object → maestro 첫 항목 상속 후 길이 1; 배열 → 그대로), `TestSaveRolesBabysitterKey`(키가 없던 파일에 값을 쓰면 생기고 — maestro와 같은 값이어도 — 빈 값으로 저장하면 키가 사라짐; `Default()`와 `init`이 쓰는 파일에는 키가 없고 그 설정으로 engine의 `Spec.Watch`는 nil), `TestRunsRebuildAddsWatchStage`(`brief`까지 있는 옛 CHECK의 DB → 행 그대로, `watch` 수용), `TestE2EWatchRunDuringImplement`(core/engine fake: implement run의 두 번째 응답이 `write_file` → `theora-babysitter/babysitter`에 `stage='watch'` run 하나(attempt 0, round 1, 첫 note `watch_of`에 implement run id·trigger), packet에 `# Goal`·`# Task`(touches 포함)·`# Trigger`·`# Trace`(그 `write_file` 줄과 `# Changes`의 diff) → babysitter가 `nudge` → implement run의 다음 `model_request` 끝에 `# Direction check`; `ok`면 없음. 점검 run의 usage가 `theora-babysitter`에만 더해지고 implement run의 예산 판정에 들어가지 않음. 점검 중 implement run의 다음 요청이 없음(동기)), `TestWatchProviderFailureIsScoped`(점검 run이 `provider_rejected`로 끝남 → engine `authPaused` 거짓·`startAfter` 그대로이고 다른 ready Task가 다음 tick에 시작함, WARN 한 줄, 그 뒤 30분 안의 점검은 run 없이 note `skipped:"provider_rejected"`, 가짜 시계 30분 뒤 다시 run을 염; `provider_unavailable`도 같음), `TestWatchRunDurationCap`(가짜 시계 10분 → `budget_exhausted`로 닫히고 implement는 계속), `TestResetClosesOpenWatchRun`(시작 시 `running` watch run → `interrupted`, implement run의 복원은 그대로), `TestConsoleSettingsBabysitterCard`(httptest: 설정 snapshot에 다섯째 역할, 비우면 저장 뒤 키 없음; `console.js`가 다섯째 카드를 그림), `TestUsageShowsWatchStage`(`StageUsage`에 `watch`, Goal별에 run이 있을 때만 `theora-babysitter`).
   - 변경 허용 경로: `core/engine/**`, `core/config/**`, `core/store/**`, `cmd/theora/**`, `core/policy/**`(표 수·상한), `docs/core/DESIGN.md`(§1.3·§2.1·§5·§11·§17 머리·§17.11-6·§17.13·§17.20-6의 17.28-4 문장, §3.1의 측정한 상한 변경, §17.28만), `docs/core/TASKS.md`.
- 운영 확인(Goal 뒤 운영 세션): `.theora/config/theora.json`에 `roles.babysitter`(astra high default)를 넣고 재빌드·재시작한 뒤 첫 Goal에서 점검 run·`# Direction check`·note를 실제 DB로 보고 17.28-4의 측정을 시작한다. 근거는 `.theora/evidence/`에 남긴다.

#### 17.28-6 측정과 시점 개정 (2026-10-12)

설계 정본과 측정 출처는 [babysitter-check](../../design/babysitter-check.md) 0·1·4절이다. 운영 DB를 읽기 전용으로 조사했으며, 아래는 그 설계에 기록된 과거 측정이지 구현 테스트 결과가 아니다.

| 항목 | run ≥1489 | run ≥1916 (T-168 이후) |
| --- | --- | --- |
| 점검 수와 trigger | 257: first_write 255, budget_33 2, budget_66 0 | 200: first_write 199, budget_33 1 |
| 결과 | ok 239, nudge 17 (6.6%), provider 실패 1 | ok 187, nudge 13 (6.5%) |
| nudge 뒤 10호출 안에 가리킨 파일을 다룸 | 15/15 (파일 없는 2개 제외) | 11/11 |
| 점검 때까지 쓴 줄 비율 중앙값 | 30%, round 1 약 18%; 전체 작성 줄의 15%만 점검 전 | 38% |
| 점검 전 tool 호출 중앙값 | 18 (p90 41) | 19 |
| 같은 attempt·round 같은 trigger 반복 | 20 (235 round) | 14 (185 round) |
| implement 과금 토큰 (예산 2M) | p50 42,804 · p90 206,068 · p99 929,651; 1/3 이상 9/377, 2/3 이상 2 | 1/3 이상 5개, 2/3 이상 0개 |
| 점검 비용 / implement 과금 | 7.21M (19.9%); 점검당 중앙값 25,670 | 5.52M (23.5%) |
| implementer 대기 합 | 3,505 s (중앙값 12 s, p90 20 s) | 2,817 s |
| round 1 review changes_requested / findings | 18/78 (23.1%), 31 (0.40/review) | 11/58 (19.0%), 12 (0.21/review) |

nudge 17개는 Task 문장과 어긋난 코드 8, 충돌 해소에서 한쪽 의도 상실 3, touches·허용 경로 밖 변경 3, 금한 전체 패키지 테스트 실행 2, spec 누락 1이었다. 15개는 submit 직전에도 같은 지적이다. ok였던 round의 review findings 74개(≥1916은 48개)는 대부분 오류 경로·취소·재시작·경계 입력 같은 일반 정확성 결함이며 reviewer의 몫이다. nudge 뒤 review된 8 round 중 changes_requested는 3, nudge 없는 135 round 중 41이라 표본으로 효과를 단정하지 않는다.

**개정 근거.** 첫 쓰기는 diff가 덜 쌓인 시점이고 예산 시점은 거의 열리지 않았다. round 1 implement 147 run의 작성 줄 중앙값은 203이다. 상수 200을 넘는 run은 쓰기 있는 255개 중 85개이며 넘는 시점은 tool 호출의 중앙값 49%다. 같은 기록 380 run에 새 규칙을 적용하면 written_200 85, submit 244, 합 329 (기존 257 대비 +28%), 같은 round 반복 5다. worktree 변경은 앞 run의 쓰기로 근사했다. submit은 완성된 후보를 보고 reviewer와 17.28-1의 경계를 지킨다. 점검 수와 diff 크기가 늘어 비용도 오를 수 있으며 점검당 비용 상승은 아직 재지 않았다. run 단위 반복은 별도 이월 경로를 만들지 않고 받아들인다.

**Jev 거름망은 채택하지 않는다.** 시점을 여는 엔진 결정은 측정한 고정 규칙으로 한다. nudge가 17개뿐이라 거름망이 놓치는 nudge를 잴 수 없다. 비용 문제는 시점 하나를 끄는 쪽으로 검토하며, 모델 호출마다 점검 여부를 판정하지 않는다 (§17.35 결정 5).

**착륙 뒤 측정 (운영 세션).** 설계 작업 폴더의 `measure.py`를 `.theora/evidence/babysitter-check/`로 옮기고 첫 watch run id부터 100 점검을 잰다. `python -I measure.py --selftest`는 메모리 DB로 두 시점·이어 간 submit 반복·합친 trigger·nudge 수용·round 1 review 집계를 단언한다. 쉼표 trigger는 각 성분의 분모·분자에 한 번씩 센다. repeated는 같은 attempt·round의 같은 성분이 다시 온 것만 센다 (written_200 뒤 submit은 의도된 두 점검). 운영 측정은 구현 Task가 실행하거나 운영 상태를 바꾸는 일이 아니다.

| 지표 | 기준 (≥1489 / ≥1916) | 기대 또는 판단 |
| --- | --- | --- |
| trigger별 nudge 비율 | 6.6% / 6.5% | submit은 기준 이상, written_200은 따로 본다 |
| 점검 때까지 쓴 줄 비율 중앙값 | 30% (round 1 약 18%) / 38% | written_200은 200줄 이상, submit은 100% |
| 같은 round 같은 trigger 반복 | 20 / 14 | 받아들임; 시뮬레이션은 5/329 |
| nudge 뒤 가리킨 파일을 다룸 | 15/15 / 11/11 | 유지 |
| round 1 review changes_requested · findings/review | 23.1%, 0.40 / 19.0%, 0.21 | 낮아지는지 본다; 인과나 목표 수치는 단정하지 않는다 |
| 점검 비용 / implement 과금, 대기 합 | 19.9%, 3,505 s / 23.5%, 2,817 s | +28% 점검과 점검당 비용 상승을 수치로 보고한다 |

**17.28-7에서 철회.** 아래 제안은 당시 측정 계획의 이력이다.

100 점검 뒤 written_200 nudge가 0이면 그 시점 제거를 제안한다. submit nudge가 3% 미만이고 round 1 changes_requested가 기준보다 낮지 않으면 submit 점검 제거를 제안한다. 둘 다 수치와 함께 사용자에게 묻는다. 문턱 200도 넘는 run 수와 넘는 시점 측정으로 다시 본다.

#### 17.28-7 철회와 규칙 알림

설계 정본은 [babysitter-remove](../../design/babysitter-remove.md) 0·2·3절이다. 운영 DB 읽기 전용 측정(2026-10-14, watch run 3880 이후)에서 점검 166회가 4.88M, implement 청구의 32%였다. nudge 23개는 코드 결함 7·전제/범위/완료 기준 7·절차 규칙 6(허용 경로 밖 3·테스트 범위 3)·충돌 해소의 의도 상실 3으로, 대부분 리뷰 finding·절차 규칙이었다. 앞 측정 17개 중 15개는 submit 직전에도 같은 지적이다. written_200 ok 뒤 submit 점검 41회의 nudge는 0이었다. 리뷰+fix round 하나를 아끼는 손익분기 nudge율은 약 19%인데 실제는 4~7%; round 1 changes_requested 15%(9/60)와 기준 19~23%의 차이는 2건뿐이다. Jev의 packet 전체 state 넓은 질문(AUROC 0.50~0.68)과 Task별 원자 규칙×hunk 격자(noul·criteria·Choice, ok/nudge 개방률 동일) 두 실험 모두 신호가 없었다. #405의 헤매는 run은 이제 §7.6·예산·Maestro가 맡는다. 이 수치는 운영 관측이며 구현 테스트 결과가 아니다.

LLM 방향 감독은 제거하고 다음 두 규칙만 implementer의 성공한 쓰기 직후 비용 없이 알린다. run당 규칙마다 한 번, 같은 반복의 알림은 한 `# Direction check` user message로 합친다. 거부·tool_error는 판정하지 않고 읽기/파싱 실패는 WARN 뒤 해당 규칙을 생략한다. 다른 역할에는 없다. note는 `{"watch":{"rule":"<이름>","detail":"<경로>","names":[…]}}`이며 names는 test_deleted만 쓴다. git·외부 프로세스·LLM 없이 경로 비교와 go/parser만 쓴다. 조언이지 쓰기 거부가 아니며 무진전 판정을 초기화하지 않는다. package_test는 예외가 다섯이고도 과거 3건 중 1건만 잡아 넣지 않는다; 계약과 리뷰어에 맡긴다.

`# Direction check` 머리 아래에는 공통 처리법을 한국어로 더한다: 이 알림은 finding이 아니며 dispositions에 넣지 않는다. notes는 reviewer에게 가지 않는다. 명세의 실제 모순이 아니면 멈추거나 ask_user를 부르지 않고 계속한다. 규칙별 문장은 그대로 둔다 ([role-contracts-trim §0-2](../../design/role-contracts-trim.md#0-2-엔진-알림-b)).

| 규칙 | 조건 | 문장 (고정) |
| --- | --- | --- |
| `allowed` | implementer의 성공한 `write_file`·`edit_file`·`delete_file`에서 `AllowedPath`가 nil이 아니고 실제 쓰기에 쓴 링크를 푼 상대 경로에 대해 거짓. Task의 `allowed`가 비면 `Allowed`·`AllowedPath` 모두 nil이고 touches는 판정에 쓰지 않는다 | `<rel>`은 이 Task의 변경 허용 경로 밖이다 (허용: `<Allowed 목록>`). DESIGN §3.5의 딸린 변경이면 submit의 `adjacent`에 `file`·`rule`(1·2a·2b)·`reason`을 적어라. 아니면 되돌려라. 허용 경로 안에서 풀 수 없으면 그 이유를 `submit.summary`에 남기고 범위를 넓히지 마라. |
| `test_deleted` | implementer의 성공한 `*_test.go` 쓰기·삭제에서 실행 전후 `go/parser.ParseFile`(`SkipObjectResolution`)의 수신자 없는 최상위 `*ast.FuncDecl` 중 `Test`·`Benchmark`·`Fuzz` 접두 이름 집합을 비교해 사라진 이름이 있음. 삭제 후는 빈 집합이며 어느 쪽이든 파싱 실패면 생략. 주석·raw string의 가짜 선언은 제외 | `<파일>`에서 `<이름들>`이 사라졌다 (이름 변경 포함). 기존 테스트 삭제·개명은 Task가 명시적으로 요구할 때만 허용된다 (DESIGN §3.5·§12). 요구가 없으면 복원하고, 있으면 `submit.summary`에 그 Task 문장을 적어라. |


충돌 round는 §17.32 뒤 base_commit이 병합한 upstream head이므로 리뷰어가 기존 `base_commit..candidate_commit` diff에서 upstream 변경의 되돌림·의도 상실을 확인한다. 두 부모 diff 배선은 추가하지 않는다. 가장 최근 규칙 알림은 §17.4 compaction이 계속 보호한다. 시작 때 resetWatch는 옛 running watch run만 interrupted로 닫고 예약 Goal을 만들지 않는다. stage CHECK와 attempt 0 허용, reservedGoals의 옛 id 제외, 옛 run 사용량 표시는 남는다.

**착륙 뒤 측정 (운영 세션, Task 아님).** 착륙 commit 뒤 처음 시작한 implement run 100개의 id 집합을 먼저 고정한다. 해당 run events와 같은 Task·attempt의 review로 센다. round 1 implement가 착륙 뒤 시작한 attempt 중 round 1 review의 첫 실제 pass/changes_requested 결과만 분모로 삼고, gate 실패로 round 1 review가 없으면 제외한다. review가 60개 미달이면 같은 기준으로 run 집합을 늘린다.

| 지표 | 기준·기대 |
| --- | --- |
| watch run 수·청구 (집합의 최소 id 이상) | 기존 1.32/run·implement의 32% → 0 |
| 규칙별 watch.rule note 수 | 둘 다 0이 아니면 조건이 살아 있다; run의 30% 초과면 조건 재검토 |
| 알림 후속 조치율 | note 뒤 같은 run의 10 tool_call 및 submit에서 대응: allowed는 원문 path가 같은 쓰기/삭제 또는 adjacent의 해당 파일 또는 summary의 해당 경로; test_deleted는 names가 쓰기 인자 또는 summary에 재등장. 실제 복원 여부는 재지 않는다. 10호출 전 종료는 별도, 나머지 기대 80% 이상. notes는 세지 않는다 |
| round 1 review changes_requested | 기준 15%(9/60), 30%를 넘으면 사용자에게 수치 보고; 역할 복원이 아니라 §7.6·예산·lessons부터 검토 |
| findings/review | 기준 0.27, 보고만 한다 |
| 충돌 round 리뷰의 의도 상실 finding | # Merge conflict 뒤 upstream 되돌림 지적을 사람이 분류해 횟수 보고 (과거 nudge 3건) |

읽기 전용 측정기의 작성·운영 DB 확인·재빌드/재시작과 결과 한 단락 기록은 착륙 뒤 운영 세션이 한다. 보류 초안의 17.28 논의는 이 철회 결정과 측정 계획에 흡수한다.
