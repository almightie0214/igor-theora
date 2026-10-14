# 방향 점검을 없애고 규칙 위반은 엔진이 즉시 알린다 (babysitter-remove)

babysitter 역할과 점검 run(stage `watch`)을 제거한다. 과거 nudge의 4/23이었던 절차 위반 둘(변경 허용 경로 밖 쓰기, 기존 테스트 삭제)은 implementer run 안에서 엔진이 행동 직후 비용 없이 알린다. 나머지(테스트 범위 규칙 포함)는 리뷰어 몫이다. 사용자 결정 (2026-10-14): 예외가 다섯 개 붙은 `package_test` 규칙은 빼고 규칙 둘만 둔다. 운영 설정 `roles.babysitter`는 2026-10-14에 이미 뺐다 (§17.46 적용, 다음 run부터 점검 없음).

이 파일이 이 Goal의 설계 정본이다.

## 0. 결과

**요청 (사용자, 2026-10-14).** 처음 질문은 "nudge 판단은 좋은데 토큰이 많이 든다, 시점을 어디에 둘까"였고, 측정 끝에 "기존 astra가 지적한 건 '방향'의 문제가 아니라 그냥 중간 리뷰를 한 셈이 아닌가"를 거쳐 "기계 규칙만 남기고 babysitter를 없애는 방향"으로 결정했다. 설정은 먼저 껐다.

**관측 (2026-10-14, 운영 DB 읽기 전용. 스크립트와 결과는 `.theora/evidence/babysitter-trigger/`).**
- watch run 3880 이후 점검 166회, 청구 4.88M = implement 청구의 32%. 점검당 비캐시 입력 약 29K, 출력 0.8%.
- 전체 nudge 23개의 종류: 코드 결함(리뷰 finding과 같은 종류) 7, 전제·범위·완료 기준 7, 절차 규칙 6(허용 경로 밖 3, 바꾸지 않은 패키지 테스트 3), 충돌 해소에서 한쪽 의도 상실 3. 17.28-6의 측정에서 nudge 17개 중 15개는 submit 직전에도 같은 지적이었다. 즉 궤적이 아니라 그 시점의 diff를 읽은 리뷰였다.
- `written_200` ok 뒤 submit 점검 41회 nudge 0. 리뷰 round 하나(review 약 70K + fix run 약 78K + gate)를 아끼려면 nudge율 약 19%가 필요한데 실제 4~7%. round 1 changes_requested 15%(9/60) 대 기준 19~23%는 2건 차이다.
- Jev 거름망: packet 전체 state의 넓은 질문(AUROC 0.50~0.68)과 Task별 원자 규칙 × hunk 격자(noul·criteria·Choice, ok packet과 nudge packet의 개방률 동일) 둘 다 신호 없음. 깨진 규칙이 Task별 목록에 없거나, 있어도 진짜 쌍(0.7~0.78)이 packet당 900쌍의 잡음대 안이었다.
- #405가 겨냥한 "헤매는 run"(396 요청·19.6M 입력)은 그 뒤 §7.6 무진전 판정·예산과 줄 수 상한·Maestro가 맡게 됐고 현재 implementer에서 관측되지 않는다.

**관측할 결과.**
1. `roles.babysitter`, `watch` stage의 새 run, 예약 Goal `theora-babysitter`의 생성, 설정 화면의 다섯째 카드, `Spec.Watch`가 코드에서 사라진다. 옛 설정 파일의 `roles.babysitter` 키는 거부하지 않고 무시한다. 옛 DB의 `watch` run 행과 예약 Goal 행은 그대로 읽힌다.
2. implementer run에서 두 규칙 위반이 그 tool 호출 직후 `# Direction check` user message로 알려진다 (run당 규칙마다 한 번). LLM run은 열리지 않는다. 역할 설정과 무관하다.
3. 리뷰어 계약이 충돌 round 후보의 `base_commit..candidate_commit` diff에서 upstream 변경의 되돌림·의도 상실을 확인하라고 적는다.
4. §17.28은 철회 소절로 끝나고 측정과 결론이 남는다. 다른 절의 babysitter 언급은 사라진다.

**확인 방법.** 4절의 완료 조건. 착륙 뒤 3절의 측정.

## 1. 부족한 것

1-1. **규칙 위반을 LLM이 찾는다.** 쓰기 tool은 worktree 경계만 본다 (`core/agent/tools.go:135-170`, 경로는 `core/agent/paths.go:28`에서 내부 링크까지 푼 상대 경로). Task의 `allowed`는 agent `Spec`에 없다 (`core/engine/stages.go:102-110`). `run`은 `run_allow` 접두사만 본다 (`tools.go:296-298`). 기존 테스트 삭제는 아무도 보지 않는다.

1-2. **점검 체계가 비용만 쓴다.** 0절. 코드 자리: `core/agent/watch.go`(185줄)·`loop.go:73,400,426`·`schema.go:29`·`skills.go:16`·`tools.go:132`, `core/engine/watch.go`(133줄)·`stages.go:132-134,169`·`types.go:114`·`designer.go:198`·`settings_reload`·`core/store/watch.go`(예약 Goal)·`design_chats.go:14`·`runs.go:64`, `core/config/config.go:68,385`·`roles.go:23,98`·`context.go:49`, `cmd/theora/run.go:222-223`·`console_roles.go:20,35,67`·`console_settings.go:324`·`console/console.js` 다섯째 카드, `roles/babysitter/agent.md`, 테스트 `core/agent/watch_test.go`(408)·`watch_trace_test.go`(169)·`core/engine/watch_test.go`(367)·`core/store/watch_test.go`·`core/config/babysitter_test.go`·`cmd/theora/babysitter_role_test.go`·`console_babysitter_test.go`.

1-3. **충돌 round의 "양쪽 의도 보존" 점검은 babysitter 계약에만 적혀 있었다** (17.28-1). 그러나 §17.32 뒤 충돌 round의 `base_commit`은 병합한 upstream head이므로, upstream 변경을 잃은 해소는 리뷰어가 보는 `base_commit..candidate_commit` diff에 되돌림 hunk로 드러난다. 두 부모 diff 배선은 필요 없고, 리뷰어 계약(`roles/reviewer/agent.md:27`)에 그 diff에서 무엇을 볼지 한 문장이 없을 뿐이다. 3절에서 리뷰어가 실제로 잡는지 센다.

## 2. 설계

### 2-1. 규칙 알림 (`core/agent`, LLM 없음)

engine이 implementer `Spec`에 `Allowed []string`(Task의 `allowed`, 문장 표시용)과 `AllowedPath func(rel string) bool`(engine이 `graph.CoversPath(a.task.Allowed, rel)`로 만든 판정 함수. agent는 `graph`를 import하지 못한다, §2.2 `agent → codex, gate`)을 넣는다. `allowed`가 비면 둘 다 nil이다. touches는 판정에 쓰지 않는다 (REVIEW-PROTOCOL §3: touches는 스케줄 선언이지 허용 경로가 아니다).

implementer run에서 tool 호출을 실행한 직후(`executeTool` 뒤, `loop.go:397-401` 자리) 아래 규칙을 판정하고, 위반이면 그 반복의 끝에 user message `# Direction check` + 빈 줄 + 고정 문장을 붙인다 (`loop.go:412-414`의 자리. 머리말은 그대로 둔다: compaction 보호(§17.4, `compaction.go:209`)와 implementer 계약의 단락을 재사용한다). 규칙마다 **run당 한 번**이며 같은 반복에 둘 이상이면 한 메시지에 줄을 바꿔 이어 쓴다. note는 `{"watch":{"rule":"<이름>","detail":"<경로>","names":[…]}}` (`names`는 `test_deleted`에서 사라진 선언 이름 배열, `allowed`는 생략) (`watch` note 종류를 재사용해 옛 측정기와 호환). 거부된 호출과 `tool_error:` 결과는 판정하지 않는다. 판정 중 파일 읽기 오류는 그 규칙을 건너뛰고 WARN 한 줄이다 (fail-open). 다른 역할의 run에는 규칙이 없다.

| 규칙 | 조건 | 문장 (고정) |
| --- | --- | --- |
| `allowed` | `write_file`·`edit_file`·`delete_file`이 실행됐고 `AllowedPath`가 nil이 아니며 **실제 쓰기에 쓴 상대 경로**(`paths.go:28`의 `rel`, 링크를 푼 값)에 대해 거짓 | `<rel>`은 이 Task의 변경 허용 경로 밖이다 (허용: `<Allowed 목록>`). DESIGN §3.5의 딸린 변경이면 submit의 `adjacent`에 `file`·`rule`(1·2a·2b)·`reason`을 적어라. 아니면 되돌려라. 허용 경로 안에서 풀 수 없으면 그 이유를 `submit.summary`에 남기고 범위를 넓히지 마라. |
| `test_deleted` | `*_test.go`에 대한 `write_file`·`edit_file`·`delete_file`에서, 실행 **전** 파일을 `go/parser`(`ParseFile`, `SkipObjectResolution`)로 읽어 최상위 `*ast.FuncDecl` 중 수신자 없는 `Test`·`Benchmark`·`Fuzz` 접두 이름 집합을 만들고, 실행 **후** 파일(삭제면 빈 집합)의 같은 집합에 없는 이름이 하나라도 있다. 어느 쪽이든 파싱에 실패하면(편집 도중 문법 오류) 판정하지 않는다. 주석·raw string 안의 `func TestX(`는 선언이 아니므로 세지 않는다 | `<파일>`에서 `<이름들>`이 사라졌다 (이름 변경 포함). 기존 테스트 삭제·개명은 Task가 명시적으로 요구할 때만 허용된다 (DESIGN §3.5·§12). 요구가 없으면 복원하고, 있으면 `submit.summary`에 그 Task 문장을 적어라. |

판정은 경로 비교와 표준 라이브러리 `go/parser`뿐이며 git도 외부 프로세스도 부르지 않는다. 규칙은 거부가 아니라 조언이다: 호출은 이미 실행됐고 결과도 그대로다 (§3.5의 예외가 있어서다). `# Direction check`는 §7.6 무진전 판정을 초기화하지 않는다 (지금과 같다). 테스트 범위 규칙(바꾼 패키지만 `-run`으로 좁혀 돌린다)은 기계 규칙으로 두지 않는다: 정확히 하려면 좁힘·gate 재현·`core/policy`·모듈 경로·비-Go 입력 등 예외가 다섯 개 필요했고 그러고도 과거 사례 3건 중 1건만 잡았다. 계약 문장과 리뷰어에 맡긴다.

`roles/implementer/agent.md:15-17`의 "Direction check during a run" 단락을 바꾼다: 감독의 조언이 아니라 엔진의 규칙 알림이며, 두 규칙의 이름과 뜻, finding이 아니고 `dispositions`에 넣지 않으며, 맞으면 고치고 아니면(§3.5 딸린 변경·Task가 요구한 테스트 교체) 그 근거를 `submit.adjacent`(딸린 변경) 또는 `submit.summary`(그 밖의 설명. `notes`는 리뷰어에게 가지 않는다)에 적고 계속한다는 것. 16,000자 안이다 (지금 14,807자).

### 2-2. 제거 (`core/agent`, `core/engine`, `core/config`, `core/store`, `cmd/theora`, 계약)

- **agent.** `watch.go`를 지운다. `loop.go`의 `checkDirection` 호출 둘(`:73`, `:426`)과 `watchState`·`directionHeld`·`directionPending`을 지우고, `acceptTerminal`은 submit 앞 점검 없이 `dispatchTerminal`로 간다. `# Direction check` 메시지 붙이기(`:412-414`)는 2-1의 규칙 알림이 쓴다. `schema.go:29`의 babysitter tool 분기, `skills.go:16`의 역할 목록, `tools.go:132`의 읽기 권한 목록, `loop.go:117-119,156,452`의 역할 분기에서 `babysitter`를 뺀다. `Spec.Watch`와 `Result.Watch`(`types.go:116`)·`WatchResult`를 지운다. `compaction.go:209`의 `# Direction check` 보호는 남기고, `watch_trace_test.go:93`의 `TestCompactionProtectsLatestDirectionCheck`는 `compaction_test.go`로 옮겨 규칙 알림 메시지로 검사한다. `watch_edges_test.go`는 지운다.
- **engine.** `watch.go`, `watchMu`·`watchBackoff*`·`afterWatchCheck`(`types.go`), `stages.go:132-134`의 `Spec.Watch` 배선, `:169`와 `designer.go:198`의 역할 목록, `Roles.Babysitter`(`types.go:114`), `settings`·`reloadSettings`의 복사·비교, 재기동의 `resetWatch`는 **남긴다**: 옛 DB에 `running`인 `watch` run 행이 있으면 시작 때 `interrupted`로 닫는다 (일반 reset `reset.go:40`은 running Task만 보고 예약 Task는 blocked라 대신 처리하지 않는다). `TestResetClosesOpenWatchRun`은 옛 행을 직접 심은 fixture로 유지한다. 새 watch run을 만드는 코드는 모두 지운다.
- **store.** `watch.go`의 예약 Goal 생성과 open 시 호출을 지운다. `WatchGoal` 상수는 `design_chats.go:14`의 `reservedGoals` 목록(옛 행의 표시 제외)에 문자열로 남는다. `runs.go:64`의 attempt 0 허용 stage와 `schema.sql` CHECK의 `watch`는 옛 행 때문에 남긴다 (§5의 `land`·`release`와 같은 유산 규칙; 새 run은 만들지 않는다). `StageUsage`의 `watch` 표시는 run이 있을 때만 나오는 기존 규칙 그대로다. 새 DB의 예약 행은 셋(briefer·designer·retro)이 되므로 `boundary_test.go:41`·`failure_test.go:71`의 "넷" 단언을 셋으로 고치고, 옛 DB의 네 행이 그대로 읽히는 사례를 하나 둔다.
- **config.** `Roles.Babysitter`의 해석(`config.go:385`)·검증(`context.go:49`)·`SaveRoles`의 특례(`roles.go:23,98`)를 지운다. 필드는 `Babysitter json.RawMessage `json:"babysitter,omitempty"``로 남겨 옛 설정 파일을 거부하지 않고(`DisallowUnknownFields`, `config.go:177`) 무시하며, 값이 있으면 WARN 한 줄 "roles.babysitter는 더 이상 쓰이지 않는다". `SaveRoles`는 그 키를 쓰지 않으므로 다음 저장에서 사라진다. `config.Default()`와 기본 설정 JSON은 바뀌지 않는다 (키가 원래 없다).
- **cmd/theora.** `run.go:222-223`의 역할 목록, `console_roles.go:20,35,67`과 `console_settings.go:324`의 babysitter 항목을 지운다 (`consoleWatchEntries`는 curator·retro가 쓰므로 남긴다). 렌더러 `console/views.js:354,395`의 선택 역할 셋에서 babysitter를 빼면 카드는 **일곱**이다. 사용량 역할 탭의 `watch` 이름 매핑은 옛 run 표시를 위해 남긴다.
- **계약.** `roles/babysitter/agent.md`를 지우고 §12의 babysitter 줄을 지운다. `roles/implementer/skills/store-and-config.md:46`의 babysitter 켜기·끄기 문장을 지운다.
- **리뷰어.** `roles/reviewer/agent.md:27`의 충돌 round 문장에 한 문장을 더한다: "In a conflict round, check in that diff that the resolution did not revert or drop the intent of the upstream changes it merged." 계약은 17,628자이고 상한은 18,000자(`core/agent/packet_test.go:136`)다.
- **테스트.** 1-2의 watch 테스트 파일을 지우고, `settings_reload_test.go`·`console_model_save_test.go`·`console_select_test.go`·`console_curator_test.go:16,32`·`catalog_test.go`·`babysitter_role_test.go`·`console_babysitter_test.go`·`real_git_variants_test.go`·`packet_test.go`·`skills_test.go`·`lessons_test.go`·`seq_test.go`·`retro_runs_test.go`·`cross_goal_test.go`·`boundary_test.go`·`failure_test.go`·`run_temp_test.go`의 babysitter·watch 기대를 지우거나 "무시된다"로 바꾼다. `brief_rebuild_test.go:11`의 `TestStageCheckAddsLandAndCurate`의 watch 사례는 "CHECK에 `watch`가 남고 옛 행이 읽힌다"로 남긴다.

### 2-3. 바뀌는 문장

- `docs/core/design/17-28-babysitter.md`: 머리에 "**철회 (2026-10-14)**" 한 단락과 새 소절 **17.28-7 "철회와 규칙 알림"**: 0절의 관측(비용, nudge 종류, 0/41, 손익분기, Jev 두 실험), 결정, 2-1의 규칙 표, 충돌 round 점검을 리뷰어의 기존 `base_commit..candidate_commit` 범위에 맡기는 결정(1-3), 3절의 측정 계획. 17.28-1~6은 이력으로 남긴다 (17.28-6의 측정 표 다음에 "17.28-7에서 철회"). `babysitter-dry-run`·`measure-notes-2` 초안의 17.28 단락은 이 소절에 흡수한다.
- `docs/core/design/01-scope.md` §1.3과 `17-00-intro.md`의 역할 추가 예외에서 `babysitter` 제거(이력 각주로 "§17.28, 철회"). `02-dependencies.md` §2.1의 `roles/babysitter/`. `05-storage.md` §5의 `watch`는 "옛 stage(§17.28 철회), CHECK에만 남는다"로. `07-agent.md` §7.2 의사코드의 점검 단계 두 줄을 규칙 알림 한 줄로, §7.7의 `# Direction check` 문장을 규칙 알림으로. `11-config.md`의 opt-in 예시와 "없으면 꺼짐" 문장 제거, "옛 키는 무시" 한 줄. `12-roles.md` 네 파일. `17-04-compaction.md` 보호 목록의 `# Direction check`는 규칙 알림으로 의미만 바뀐다. `17-11-console.md`·`17-13-briefing.md`·`17-20-console-fixes.md`의 `SaveRoles` 특례·카드·`theora-babysitter` 행 문장 제거 (사용량 행은 "옛 run이 있을 때만"으로). `17-26-console-cleanup.md` §17.26-4의 Babysitter 카드 배치·순서 규칙을 일곱 카드 기준으로 고친다. `17-30`·`17-31`·`17-32`·`17-34`·`17-35`·`17-36`·`17-46`·`17-47`의 언급은 "(§17.28, 철회)" 표시 또는 제거.
- `docs/core/TASKS.md`에 Goal 행.
- §3.1 상한은 line-auto-grant가 처리한다 (감소가 대부분이다).

## 3. 측정 (운영 세션, 착륙 뒤)

측정기 `.theora/evidence/babysitter-remove/measure.py`(읽기 전용, 운영 세션이 쓴다. Task가 아니다)는 **착륙 commit 뒤 처음 시작한 implement run 100개의 id 집합**을 먼저 고정하고, 그 run들의 events와 같은 Task·attempt의 review run으로 아래를 센다. review가 60개에 못 미치면 60개가 될 때까지 run 집합을 늘린다.

| 지표 | 셈 | 기준 | 기대 |
| --- | --- | --- | --- |
| watch run 수, watch 청구 | `runs.stage='watch'`이고 id가 집합의 최소 id 이상 | 1.32/run, implement의 32% | 0 |
| 규칙 알림 수 (규칙별) | implement run의 note `{"watch":{"rule":…}}` | — | 두 규칙 모두 0이 아니면 조건이 살아 있다; 한 규칙이 run의 30%를 넘게 울리면 조건을 다시 본다 |
| 알림 후속 조치율 (이벤트만으로 센다) | note의 seq 뒤 같은 run의 tool_call 10개와 그 run의 submit 인자 안에서: `allowed`는 알림을 만든 tool_call과 **원문 `path` 인자가 같은** 후속 쓰기·삭제(대리지표다. 링크를 푼 `rel`은 이벤트에 없으므로 다른 원문 경로로 같은 파일을 고친 경우는 세지 못한다), 또는 `submit.adjacent`에 그 파일, 또는 `submit.summary`에 그 경로; `test_deleted`는 note의 `names`에 든 이름이 뒤의 쓰기 인자나 `submit.summary`에 다시 나타남. 설명 필드는 `submit.summary`뿐이다 (`notes`는 리뷰어에게 가지 않는다, §3.5-4). 분모는 알림 수, 분자는 조건을 만족한 알림. 10호출 전에 run이 끝난 경우는 따로 센다. 내용이 실제로 복원됐는지는 이벤트로 알 수 없으므로 재지 않는다 | — | 80% 이상 (따로 센 것 제외) |
| round 1 review changes_requested 비율 | 집합 중 **round 1 implement run이 착륙 뒤 시작한 attempt**만 (`goal_id, task_id, attempt`); 그 attempt의 `(round=1, stage='review')` run 중 `runs.result`의 `verdict`가 pass 또는 changes_requested인 첫 것 하나 (gate 실패로 round가 올라 round 1 리뷰가 없는 attempt는 분모에서 뺀다). 60개 미달로 확대할 때도 같은 기준 | 15% (9/60, 기존 measure.py의 `round == 1` 기준) | **30%를 넘지 않는다.** 넘으면 수치와 함께 사용자에게 보고한다 (babysitter 복원이 아니라 §7.6·예산·lessons 쪽을 먼저 본다) |
| findings/review | 같은 review run의 `result.findings` 수 평균 | 0.27 | 보고만 한다 |
| 충돌 round 리뷰의 "의도 상실" finding | `# Merge conflict` round 뒤 review findings 중 upstream 변경 되돌림을 지적한 것 (사람이 읽어 분류) | 과거 nudge 3건 | 횟수를 적는다 |

결과는 17.28-7에 한 단락으로 적는다.

## 4. Task

1. **`rule-notices`** — 2-1, 2-3의 §7.2·§7.7 문장과 implementer 계약 단락. 완료 조건 (scripted provider, 임시 git 저장소, 실제 provider·운영 `.theora/` 없음):
   - `TestRuleAllowedOutsidePath`: `Allowed` 있음 → 밖 경로 `edit_file` 뒤 다음 요청의 마지막 user message가 `# Direction check`이고 문장에 `rel`과 허용 목록, note `{"watch":{"rule":"allowed",…}}`; 같은 run의 두 번째 위반은 알리지 않음; 허용 디렉터리 안의 내부 링크가 허용 밖 파일을 가리키면 푼 경로로 판정해 알림(note `detail`은 푼 `rel`, 이벤트의 tool_call 인자는 원문 경로); `Allowed` 비면 알림 없음; 쓰기는 실행된 채; `delete_file`도 같음; touches 밖이지만 allowed 안이면 없음.
   - `TestRuleTestDeleted`: `edit_file`로 `func TestA(` 제거 → 알림(파일·이름, note `names`에 `TestA`); `old:"TestA", new:"TestA2"`의 부분 치환 → 알림(이름 변경); 블록 주석이나 raw string 안의 `func TestFake(` 제거는 없음; 문법 오류로 파싱이 안 되는 중간 상태는 판정 생략; `_test.go` 아니면 없음; `write_file` 덮어쓰기로 사라짐과 `delete_file`도 알림; 추가만은 없음; `Benchmark`·`Fuzz`도 같음.
   - `TestRuleNoticesOnlyForImplementer`: reviewer·maestro·briefer·designer run에 규칙 없음; `Spec.Watch` 없이도(역할 미설정) 알림; 두 규칙이 같은 반복이면 메시지 하나; `run` 호출은 어떤 argv여도 알림 없음.
   - `TestSpecCarriesAllowed`(core/engine): implement `Spec`에 `Allowed`와 `AllowedPath`가 Task에서 채워지고 `CoversPath`와 같은 판정이다; `allowed` 빈 Task는 nil.
   - 변경 허용 경로(접두사 비교다. 별표는 쓰지 않는다): `core/agent/`, `core/engine/`, `roles/implementer/agent.md`, `docs/core/design/07-agent.md`, `docs/core/design/17-28-babysitter.md`(17.28-7의 규칙 표만), `core/policy/`(상한만). touches: `core/agent/loop.go`, `core/agent/rules.go`(새), `core/agent/rules_test.go`(새), `core/agent/schema.go`, `core/engine/stages.go`, `core/engine/rules_test.go`(새), 위 문서·계약.
2. **`remove-watch`** (deps: `rule-notices`) — 2-2, 2-3의 나머지. 완료 조건:
   - `TestBabysitterKeyIgnored`(core/config): `roles.babysitter`가 있는 옛 설정이 파싱되고 WARN 한 줄, `SaveRoles` 뒤 키가 없다; 기존 `TestConfigDefaultsMatchDesign` 통과.
   - `TestStageCheckAddsLandAndCurate`의 watch 사례 유지: `watch` 행이 있는 옛 DB가 열리고 행이 남는다. `TestResetClosesOpenWatchRun`: 옛 `running` watch 행이 시작 때 `interrupted`가 되고 예약 Goal이 새로 생기지 않는다; 새 DB의 예약 행은 셋.
   - `TestNoWatchRunDuringImplement`(core/engine, 기존 `TestE2EWatchRunDuringImplement` 자리; 실제 Git fixture를 쓰므로 `real_git_cases_test.go:105`의 등록 목록을 새 이름과 목적으로 고친다): implement가 write→test→submit해도 `theora-babysitter` run이 없고 `# Direction check`는 규칙 위반이 있을 때만.
   - 리뷰어 계약에 위 문장이 있고 18,000자 안이다 (기존 `packet_test.go:136` 검사).
   - `TestConsoleSettingsSevenRoleCards`(httptest): 설정 snapshot에 babysitter 없음, 옛 설정 저장 시 키 소거; `views.js`의 선택 역할 목록에 babysitter 없음.
   - production 파일(`_test.go` 제외)에서 `grep -ri babysit core cmd roles`가 `reservedGoals`의 문자열, config의 무시 필드와 WARN 문장, 사용량 탭 이름 매핑, `resetWatch`의 stage 문자열 외에는 없다 (완료 조건에 적되 테스트로 강제하지 않는다. 호환성 테스트와 fixture의 문자열은 남는다).
   - 변경 허용 경로(접두사): `core/agent/`, `core/engine/`, `core/store/`, `core/config/`, `cmd/theora/`, `roles/babysitter/`(삭제), `roles/implementer/skills/store-and-config.md`, `roles/reviewer/agent.md`, `docs/core/design/`(2-3의 절만), `docs/core/TASKS.md`, `core/policy/`(표 수·상한). touches: 1-2의 파일 목록과 2-3의 문서.

운영 확인 (Goal 뒤): 재빌드·재시작 뒤 첫 implement run에서 watch run이 없고 규칙 note가 남는지 실제 DB로 보고 3절 측정을 시작한다. 보류 초안 `babysitter-dry-run.md`·`measure-notes-2.md`는 이 Goal 등록 때 지운다.
