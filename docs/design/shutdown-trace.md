# 교체 결정 뒤 stop도 종료로 하고 경위를 남긴다 (shutdown-trace)

교체를 결정한 뒤라도 자식이 끝나기 전에 닿은 stop·Ctrl+C는 code 0과 후보 삭제로 끝나고, 호스트·부모가 어떤 신호·판정·프로젝트 상태로 어떻게 끝났는지가 엔진 로그와 실패한 테스트 출력에 남는다.

## 0. 결과

**처음 요청.** retro 카드 R11857.2: `TestEngineHost/shutdown_signal_meaning/stop_with_pending_candidate`가 서로 다른 Goal의 gate run 11566·11664에서 실패했다. 원인을 찾아 관련 없는 Goal의 gate가 막히지 않게 한다.

**사람의 결정.**
- 카드 대화 1안: 확인된 결함을 고치고, 재발하면 원인이 보이게 한다.
- "재발했을 때 원인을 파악할 수 있어야 한다. 원인 파악용 로그는 좁게 하지 말고 넓게 한다."
- 로그 범위는 호스트·신호·교체 판정·부모의 종료 해석까지다. `core/engine` worker 수명 로그는 넣지 않는다.

**결과(관찰 가능한 상태).**
1. 교체 결정 전이든 후든 자식이 종료 code를 정하기 전에 닿은 stop·Ctrl+C는 code 0으로 끝나고 `<bin>.new` 후보를 지운다. 신호 없이 교체를 결정한 종료는 지금처럼 후보를 남긴 code 3이다. halt는 지금처럼 정리 성공 뒤 code 3이다.
2. 엔진 호스트의 종료 경위가 엔진 로그(slog JSON stderr, 콘솔이 띄운 엔진은 `~/.theora/runtime/run.log`)에 남는다. 신호를 본 일·소비한 일(Ctrl+C·부모 취소 포함), 교체 대기·모든 교체 판정(참여 프로젝트 목록과 프로젝트별 판정)·교체 결정, 프로젝트 들어옴·`Run` 종료·나감, 종료 요약(원인·halt·대기·결정 여부·후보 처리), 부모가 자식 종료 code를 어떻게 해석했는지가 대상이다.
   - **적용 경계.** 호스트 기록은 이 Goal이 착륙해 자식이 자동 교체되면 새 자식부터 나온다. 부모는 자동 교체로 바뀌지 않고 옛 바이너리로 남으므로(DESIGN §15.2, `docs/core/design/15-engine.md:44`) 부모 기록 `child exited`는 사람이 부모를 새 바이너리로 다시 띄운 뒤부터 나온다. 그 전에는 부모 기록이 없다.
3. `TestEngineHost`의 호스트 fixture가 이 로그를 모으고, 실패한 하위 테스트는 그 로그를 테스트 출력에 낸다. 그래서 gate 실패 출력만으로 순서를 읽을 수 있다.

**확인 방법.**
- 리뷰 전(구현자, attempt worktree, candidate gate에 기록됨): `TestEngineHost/shutdown_signal_meaning`에 "switch decision without signal"·"stop after switch decision"·"interrupt after switch decision" 행을 둔다. 앞 행은 code 3과 `.new` 유지, 뒤 두 행은 code 0과 `.new` 삭제를 단언한다. 2절 수정을 되돌리면 뒤 두 행이 code 3으로 실패하고, 정리 단계의 `ctx.Err()`로 신호를 판단하면 앞 행이 code 0으로 실패해야 한다.
- 리뷰 전: 같은 표의 행마다 4절 표의 기록과 순서를 단언한다. `TestEngineHost/shutdown log`, `TestHostReplace/switch check log`, `TestParentSupervise/exit-interpretation-log`도 둔다.
- 착륙 뒤 관찰 1(운영자, 운영 PC): 다음 retro에서 `test_failed_goals@TestEngineHost/...stop_with_pending_candidate` 키가 사라졌는지 본다. 증거는 retro 카드 근거다. 재발하면 그 gate run 출력에 남은 로그 순서로 원인을 가른다. 이번 두 실패의 원인을 이 Goal이 고친다는 보장은 없다.
- 착륙 뒤 관찰 2(사람이 직접, 운영 PC, candidate gate의 요구가 아님): `trace-records`가 통합 head에 들어가고 자식 자동 교체가 끝난 뒤, 진행 중 Task가 없는 때에 콘솔에서 엔진 끄기 뒤 엔진 켜기로 부모를 새 바이너리로 다시 띄운다. 그다음 두 가지를 확인한다.
  - 홈 `~/.theora/data/parent.state`의 `binary_revision`이 `trace-records`를 포함한 revision이다.
  - 그 뒤 처음 자식이 끝날 때(다음 자동 교체나 엔진 끄기) `run.log`에 `child exited` 한 줄이 생긴다.
  - 증거: 그 `binary_revision` 값과 `child exited` 줄을 다음 retro 상담 대화에 붙인다. 확인 전까지 운영 로그의 종료 경위에는 부모 해석이 빠져 있다.

## 1. 빈틈

관찰(통합 head 0e376efe에서 직접 읽음)과 이 대화의 앞선 실행 결과를 구분해 적는다.

1. **교체 결정 뒤 stop·Ctrl+C가 code 3이 된다.** 호스트 `Run`은 판정이 참이면 `h.restart()`를 반환한다(`cmd/theora/engine_host.go:599-607`). 정리 defer는 교체 결정이면 halt가 아닌 한 후보를 지우지 않는다(`:560-561`). code 3을 0으로 되돌리는 분기는 halt뿐이다(`:567`). 모든 프로젝트를 합류시키는 동안(`:551-558`) 닿은 stop 파일이나 부모 ctx 취소는 다시 보지 않는다. DESIGN §15.7(`docs/core/design/15-engine.md:123`)의 "교체 대기 후보는 실제 바이너리 교체 종료에만 남기며 halt·stop·Ctrl+C에서는 지운다"와 §15.4(`:91`)의 "Ctrl+C·엔진 끄기는 교체 대신 종료한다"에 어긋난다. 부모는 stop 파일을 먼저 소비해 다시 띄우지 않는다(`cmd/theora/parent.go:156-159`). 그래서 남는 결과는 code 3과 남은 후보다.
2. **정리 단계의 ctx로는 외부 신호를 가를 수 없다.** 정리 defer는 먼저 `h.signals.close()`를 부르고(`engine_host.go:549`), `close`는 `s.cancel()`로 `serveHost`가 만든 ctx를 취소한다(`cmd/theora/child_signals.go:202`, `cmd/theora/host_run.go:74-78`). 그래서 정리 단계에서는 신호가 없어도 `ctx.Err()`가 항상 취소다. `childSignals`는 stop을 봤다는 사실을 남기지 않고(halt만 `halted`, `child_signals.go:113-129`), `serveHost`가 받은 바깥 ctx(Ctrl+C·부모 취소)를 들고 있지 않다(`host_run.go:73-78`).
3. **결정 뒤 순서를 검사하는 행이 없다.** 종료 표(`cmd/theora/host_signals_contract_test.go:24-31`)는 신호를 교체 결정 전에만 보낸다(`:56-59`). 기대 code는 `:79-81`에서 단언한다. 신호 없는 교체 결정의 후보 유지는 `TestHostReplace`가 `h.Run`을 직접 불러 확인하므로 `childSignals`가 없는 경로만 본다(`cmd/theora/engine_host_replace_test.go:13-47`).
4. **신호 처리에 기록이 없다.** `childSignals.control`은 halt 소비·stop 확인·취소를 로그 없이 한다(`child_signals.go:113-129`). quota 소비도 같다(`:102-110`). 호스트 `Run`의 `ctx.Done` 분기(`engine_host.go:584`)도 취소가 어디서 왔는지 남기지 않는다. 설계 대화에서 code 3이 나올 수 있는 다른 경로로 halt 파일을 짚었지만, 그 파일이 생긴 곳은 찾지 못했다.
5. **교체 판정에 기록이 없다.** `decide`는 프로젝트별 결과를 남기지 않는다(`cmd/theora/engine_host_replace.go:109-146`). 호스트는 오류(`engine_host.go:600-602`)와 상한 도달(`:604-606`)만 WARN으로 남긴다. 참여 프로젝트가 없으면 판정 loop를 건너뛰어 안전으로 끝난다(`engine_host_replace.go:126-138`). 이것은 원인 후보이며 확인되지 않았다.
6. **교체 대기 시작에 호스트 기록이 없다.** `Ready`는 상태만 바꾼다(`engine_host_replace.go:75-91`). `rebuild ready; waiting` INFO는 호스트가 없는 엔진 경로에만 있다(`core/engine/rebuild.go:165-174`).
7. **프로젝트 `Run` 종료와 나감에 기록이 없다.** `collect`는 `Run`이 먼저 끝난 프로젝트를 unavailable로 바꾸고 내보낸다(`engine_host.go:512-517`). 이때 로그는 없고, 나간 프로젝트는 판정 목록에서 빠진다(`:524-531`). 나감 결과는 오류일 때만 WARN으로 남는다(`:498-503`). 참가 실패는 상태에만 남는다(`:256-259`).
8. **종료 요약이 없다.** 정리가 실패할 때만 `host shutdown failed`를 남긴다(`engine_host.go:564-566`). 원인·halt·대기·결정·후보 처리는 남지 않는다.
9. **부모의 해석 기록이 없다.** 부모는 자식 code를 받아(`parent.go:134-145`) 멈춤·재기동·설치·복귀를 고른다. 로그는 복귀(`:288`)와 설치 거부(`:300`)에만 있다. 부모는 자동 교체로 바뀌지 않으므로 이 기록의 운영 적용에는 사람의 부모 재시작이 필요하다(`15-engine.md:44`).
10. **테스트가 로그를 버린다.** 호스트 fixture는 호스트와 프로젝트 logger에 `quietLogger()`를 쓴다(`cmd/theora/engine_host_contract_test.go:65`, `:79`). 이 logger는 `io.Discard`로 쓴다(`cmd/theora/model_roles_test.go:44-45`).
11. **DESIGN·TESTS가 이 동작을 적지 않는다.** `15-engine.md:91`·`:123`은 결정 뒤 신호를 다루지 않고, 종료 진단 기록은 정의가 없다. `docs/core/TESTS.md:265`(EngineHost)와 `:309`(ParentSupervise)도 같다.

**앞선 실행 결과(이 대화에서 실행).** 두 gate run 모두 `host_signals_contract_test.go:80: host lost shutdown meaning 3 <nil>`로 실패했다. 통합 head worktree에서 이 행을 40회, shutdown 표 전체를 `-cpu=1,2`로 60회 돌렸고 모두 통과했다. 11566에서는 `TestSharedSlots`도 `projects.json: Access is denied`로 실패했다. 이 실패들의 원인은 확인되지 않았다.

## 2. 교체 결정 뒤 신호의 종료 의미

- **신호 사실을 남긴다.** `childSignals`에 `serveHost`가 받은 바깥 ctx(`parent`)와 `stopSeen`·`interrupted` 표시를 더한다. `control()`은 지금 순서를 지킨다: halt 파일을 지우면 `halted`, stop 파일이 있으면 `stopSeen`, 둘 다 없고 `parent`가 취소됐으면 `interrupted`를 세운다. 반환값과 `s.cancel()` 호출은 지금과 같다. `cause()`는 halt·stop·interrupt·빈 값 중 하나를 이 순서로 돌려준다. `h.signals`가 nil이면(호스트를 직접 돌리는 테스트) 빈 값이다.
- **판정 시점.** 호스트 `Run`의 정리는 지금처럼 신호 worker를 닫고 모든 프로젝트를 나가게 하고 합류를 기다린다. 그 뒤 교체를 결정한 종료(`Run`이 `ErrRestartInto`를 반환)에서만, 후보 처리와 반환 오류를 정하기 직전에 `control()`을 한 번 더 부르고 `cause()`를 읽는다. 정리 단계의 `ctx.Err()`는 `close`가 취소한 값이므로 판단에 쓰지 않는다(빈틈 2).
- **결정.**
  - halt면 지금 규칙을 따른다. 후보를 지우고, 정리가 성공하면 경로 없는 `ErrRestartInto`(code 3)를 반환한다.
  - stop이나 interrupt면 교체를 버린다. 후보를 지우고 `context.Canceled`를 반환한다. `serveHost`(`host_run.go:83-86`)가 이를 nil로 바꾸므로 `runChild`는 code 0이다.
  - 빈 값이면 지금처럼 후보를 남기고 code 3이다.
  - 교체를 결정하지 않은 종료는 다시 확인하지 않고 지금 규칙 그대로다.
- **경계.** 이 마지막 확인 뒤에 닿은 stop은 자식이 이미 끝난 뒤와 같다. 부모가 stop을 소비해 exit 0하고, 남은 `.new`는 다음 소스 엔진이 시작할 때 지운다(§15.4). 마지막 확인을 반복하거나 기다리지 않는다.
- **기록 유지.** 결정 때 호스트가 쓴 `last_restart`(`engine_host.go:534-544`)와 `CancelSwitch`로 running을 유지한 attempt는 그대로 둔다. 다음 시작의 Reset과 재진입이 같은 기록을 처리한다(§15.2).
- **소유.** `engine_host.go`는 production 하드 상한(600 logical lines, DESIGN §3.1)에 가깝다. 그래서 정리 defer의 결정 본문은 새 파일 `cmd/theora/host_shutdown.go`의 함수로 옮기고, `Run`은 그 함수를 부르기만 한다.

## 3. 종료 진단 기록

모두 기존 호스트 logger(`h.logger`, slog JSON stderr, DESIGN §3.2)와 부모 `opts.logger`에 쓴다. 메시지와 키는 아래로 고정한다. 프로젝트를 가리키는 키는 `project`(저장소 경로)다.

| 메시지 | 수준 | 쓰는 곳·때 | 키 |
| --- | --- | --- | --- |
| `host signal` | INFO | `childSignals.control`과 `check`. stop·interrupt는 한 자식에서 `stopSeen`·`interrupted`가 처음 설 때 한 번, halt·quota는 파일을 소비할 때마다 | `signal`(stop·halt·quota·interrupt), `action`(stop·interrupt는 seen, halt·quota는 consumed), `path`(신호 파일 경로, interrupt는 빈 값) |
| `switch pending` | INFO | `Ready`가 대기를 시작하거나 head를 바꿀 때 | `head`, `source`, `since` |
| `switch check` | INFO | 대기 중 모든 `decide` 호출 | `head`, `forced`, `projects`(판정에 든 경로 목록, 빈 목록도 그대로), `verdicts`(판정한 프로젝트별 `safe`·`unsafe`·`error: <오류>`), `ready`, `error` |
| `switch decided` | INFO | `decide`가 참을 돌려줄 때 | `head`, `forced`, `projects` |
| `host project` | INFO, 오류면 WARN | 참가 성공·실패, `Run`이 먼저 끝남, 나감 시작, 나감 완료 | `event`(enter·enter_failed·run_ended·leave·left), `error` |
| `host shutdown` | INFO, 정리 오류면 WARN | `Run` 정리 결정 직후 한 번. 지금의 `host shutdown failed`를 대신한다 | `cause`(stop·halt·interrupt·switch·error), `error`(원래 반환 오류), `halted`, `stop_seen`, `pending`, `switching`(교체 결정 여부), `candidate`(removed·kept·failed·not_pending), `result`(restart·stop·failure), `cleanup_error` |
| `child exited` | INFO | 부모가 자식 종료 code를 해석한 직후, launch마다 한 번 | `code`, `elapsed_ms`, `action`(stop·config·replace·restart·rollback·retry), `stop_reason`(stop일 때 user·port·exit) |

- **interrupt를 보는 곳.** `control()`은 wake마다(`port.serve` → `check`), 교체 결정 종료의 마지막 확인에서, 그리고 호스트 `Run`의 `ctx.Done` 분기가 반환하기 전에 한 번 불린다. 마지막 호출 자리는 이 Task가 더하며 `h.signals`가 nil이면 건너뛴다. 그래서 Ctrl+C·부모 취소는 결정 전에는 `ctx.Done` 분기에서, 결정 뒤에는 마지막 확인에서 `host signal`(interrupt)로 남는다.
- `cause`는 `childSignals.cause()`가 빈 값이 아니면 그 값, 빈 값이고 교체 결정이면 switch, 나머지는 error다. `result`는 최종 반환이 `ErrRestartInto`면 restart, nil이나 취소면 stop, 그 밖은 failure다.
- `switch check`의 `verdicts`를 모으려고 `switchProjects`는 엔진과 함께 프로젝트 경로를 돌려주고 `decide`는 그 쌍을 받는다. `decide`가 판정을 건너뛰면(`forced`) `verdicts`는 빈 목록이다. 판정 오류로 중간에 멈추면 거기까지만 담는다.
- 부모 `action`의 뜻은 이렇다. `parentExit`가 멈춤을 고르면 stop이다. 빠른 실패 복귀면 rollback, code 2면 config다. code 3에서 `.new`를 설치하면 replace이고, 후보가 없거나 설치를 거부해 같은 바이너리를 띄우면 restart다. 그 밖은 retry다.
- 이 기록은 판정에 쓰지 않는다. 기록을 위해 새 상태 파일·DB 표·재시도를 두지 않는다.

## 4. 테스트 출력과 행별 단언

- 호스트 fixture(`newHostFixture`)는 `quietLogger()` 대신 테스트가 소유한 버퍼 logger를 호스트와 프로젝트 Deps에 준다. 버퍼는 mutex로 보호한다.
- fixture가 처음 등록한 `t.Cleanup`은 하위 테스트가 실패했을 때만 버퍼를 `t.Log`로 낸다. 이 Cleanup은 가장 나중에 돌므로 호스트 합류 뒤의 기록까지 포함한다. 테스트가 끝난 뒤 goroutine이 쓴 기록은 버퍼에만 들어가므로 `t.Log` 사용 시점 오류가 나지 않는다.
- 같은 버퍼를 단언에도 쓴다. JSON 줄을 메시지·키로 읽고, "A가 B보다 먼저"는 버퍼 안 줄 순서로 확인한다.
- `TestEngineHost/shutdown_signal_meaning` 행별 기록(모든 행은 그 프로젝트의 `host project` enter → leave → left도 단언한다):

| 행 | 기록과 순서 |
| --- | --- |
| halt 세 행 | `host signal`(halt, consumed) → `host shutdown`(cause halt, halted true). 정리 오류 행은 result failure와 비어 있지 않은 cleanup_error, 나머지는 result restart |
| stop 두 행 | `host signal`(stop, seen, path=runtime stop 경로) → `host shutdown`(cause stop, result stop) |
| context cancellation 두 행 | `host signal`(interrupt, seen, path 빈 값) → `host shutdown`(cause interrupt, result stop) |
| pending 세 행(halt·stop·cancellation with pending candidate) | 위 기록에 더해 `switch pending`(head next), `host shutdown`의 pending true와 candidate removed |
| switch decision without signal | `switch pending` → `switch check`(forced true, ready true, projects에 그 경로) → `switch decided` → `host shutdown`(switching true, cause switch, candidate kept, result restart). `host signal` 기록은 없다 |
| stop after switch decision | `switch check`(forced true, ready true) → `switch decided` → `host signal`(stop, seen) → `host shutdown`(switching true, cause stop, candidate removed, result stop) |
| interrupt after switch decision | `switch check`(forced true, ready true) → `switch decided` → `host signal`(interrupt, seen) → `host shutdown`(switching true, cause interrupt, candidate removed, result stop) |

- pending 행에서는 대기 뒤 `decide`가 신호보다 먼저 불린다는 보장이 없으므로 `switch check`를 단언하지 않는다. 판정 기록 내용은 `TestHostReplace/switch check log`가 `decide`를 직접 불러 확인한다.

## 5. 고칠 문서

- DESIGN §15.4(`15-engine.md:91`)와 §15.7(`:123`): 교체 결정 뒤라도 마지막 확인 전에 닿은 stop·Ctrl+C는 교체를 버리고 후보를 지운 code 0이라는 점, 그리고 마지막 확인 뒤의 경계를 적는다(Task 1).
- DESIGN §15.2: 종료 진단 기록 단락에 3절 표의 메시지·키·시점을 적고, 부모 기록은 부모 재시작 뒤에 적용된다는 기존 경계(`:44`)와 이어 쓴다(Task 2).
- `docs/core/TESTS.md`: EngineHost(`:265`)와 ParentSupervise(`:309`)의 문장을 바뀐 약속에 맞춘다.

## 6. 제외

1. 참여 프로젝트 목록이 비면 `decide`가 안전으로 보는 동작(빈틈 5)은 바꾸지 않는다. 원인 후보일 뿐이며, 이번 `switch check`·`host project` 기록으로 확인한 뒤 따로 다룬다.
2. halt 파일이 어디서 생기는지는 조사하지 않는다. `host signal` 기록으로 그 경로가 실제로 쓰였는지만 드러낸다.
3. 교체를 버린 종료에서도 결정 때 쓴 `last_restart`는 지우지 않는다.
4. `TestSharedSlots`의 `projects.json: Access is denied` 실패는 다루지 않는다.
5. `core/engine` worker(설계·Task·백그라운드)의 시작·취소·합류 로그는 넣지 않는다(사람의 범위 선택).
6. 이 테스트를 재시도·건너뛰기·sleep으로 감추지 않는다. 마지막 확인 뒤에 닿은 stop의 후보는 다음 시작 정리에 맡긴다.
7. 부모를 자동으로 다시 띄우거나 부모 재시작 필요를 화면에 새로 알리는 장치는 두지 않는다. 부모 재시작은 0절의 착륙 뒤 관찰 2로 사람이 한다.

## 7. Task

1. **`switch-stop-exit` — 교체 결정 뒤 stop·Ctrl+C를 종료로 한다** (~130) — 이 설계 0·1·2·5절, DESIGN §3, §15.2, §15.4, §15.7. Gaps: 1, 2, 3, 11(§15.4·§15.7·TESTS EngineHost 부분). Completion-condition tests: `TestEngineHost/shutdown_signal_meaning` 표에 교체 결정 여부와 후보 유지 기대를 더하고 세 행을 추가한다. 세 행 모두 `serveHost` 시작 전에 `h.replace.now`를 테스트가 `sync/atomic`으로 앞당기는 시각으로 바꾸고, `Ready("next")` 뒤 시각을 3분 앞당겨 `h.Wake()`로 강제 판정을 부른 뒤 설계 worker의 `model.cancelled` 수신으로 호스트가 결정 뒤 합류 중임을 확인한다. 그다음 "switch decision without signal"은 신호 없이 `model.exit`를 닫고 code 3, `.new` 유지, 설계 run interrupted를 단언한다. "stop after switch decision"은 `writeRuntimeSignal("", "stop")`과 `connectProjectWake`를, "interrupt after switch decision"은 `serveHost`에 준 ctx의 `cancel()`을 보낸 뒤 `model.exit`를 닫고 code 0, 오류 없음, `.new` 없음, 설계 run interrupted를 단언한다. 2절 수정을 되돌리면 뒤 두 행이 code 3으로, 정리 단계의 `ctx.Err()`로 신호를 판단하면 첫 행이 code 0으로 실패해야 한다. 기존 일곱 행과 `TestHostReplace`는 그대로 통과한다. sleep·폴링은 쓰지 않는다. Allowed paths: `cmd/theora/engine_host.go`, `cmd/theora/host_shutdown.go`, `cmd/theora/child_signals.go`, `cmd/theora/host_run.go`, `cmd/theora/host_signals_contract_test.go`, `docs/core/design/15-engine.md`, `docs/core/TESTS.md`. touches: `cmd/theora/engine_host.go`, `cmd/theora/host_shutdown.go`, `cmd/theora/child_signals.go`, `cmd/theora/host_run.go`, `docs/core/design/15-engine.md`, `docs/core/TESTS.md`. deps: none.
   brief — why: 교체를 결정한 뒤 합류하는 동안 닿은 stop·Ctrl+C가 code 3과 남은 후보로 끝나 §15.7과 어긋난다. what: 마지막 확인 전에 닿은 stop·Ctrl+C는 후보를 지운 code 0이 되고, 신호 없는 교체는 그대로 code 3이다. how: `childSignals`가 바깥 ctx와 stop·interrupt 표시를 들고, 호스트 `Run` 정리가 교체 결정 종료에서만 합류 뒤 `control()`과 `cause()`로 다시 확인해 기존 `clearCandidateBinary`와 `serveHost`의 취소 처리로 code를 정한다.
2. **`trace-records` — 호스트·부모의 종료 경위를 로그로 남긴다** (~250) — 이 설계 0·1·3·4·5절, DESIGN §3(특히 §3.2 로그·§3.3 테스트), §15.2, §15.4, §15.7. Gaps: 4, 5, 6, 7, 8, 9, 10, 11(§15.2·TESTS 부분). Completion-condition tests:
   - `TestEngineHost/shutdown_signal_meaning` 표의 모든 행이 4절 표의 기록과 순서를 단언한다.
   - 새 하위 테스트 `TestEngineHost/shutdown log`: 하나는 `Run`이 오류로 끝나는 프로젝트다. 가짜 build가 미리 닫은 Store로 Reset을 실패시키면 `host project` run_ended와 그 오류가 남는다. 다른 하나는 하위 테스트 실패 때 fixture가 버퍼 기록을 출력으로 낸다는 점이다. 실패한 `testing.T`를 흉내 낼 수 없다면 출력 함수가 실패 여부를 인자로 받도록 해 두 경우를 표로 검사한다.
   - 새 하위 테스트 `TestHostReplace/switch check log`: 버퍼 logger를 준 `hostReplace`에 `Ready` 뒤 `decide`를 직접 부른다. 참여 프로젝트 빈 목록(ready true, projects·verdicts 빈 목록, 뒤이어 `switch decided`), safe와 unsafe 두 프로젝트(ready false, verdicts safe·unsafe), 판정 오류(verdicts에 `error: ` 항목, error 키), 3분 경과(forced true, verdicts 빈 목록)를 단언한다.
   - 새 하위 테스트 `TestParentSupervise/exit-interpretation-log`: 가짜 launch가 code 0, 2, 3(`.new` 있음), 3(`.new` 없음), 1, 그리고 stop 파일과 함께 끝나는 경우마다 `child exited`의 `action`(stop·config·replace·restart·retry·stop)과 `stop_reason`을 단언한다.
   - 기록을 빼면 각 단언이 실패해야 한다.

   Allowed paths: `cmd/theora/host_shutdown.go`, `cmd/theora/engine_host.go`, `cmd/theora/engine_host_replace.go`, `cmd/theora/child_signals.go`, `cmd/theora/host_run.go`, `cmd/theora/parent.go`, `cmd/theora/host_signals_contract_test.go`, `cmd/theora/engine_host_contract_test.go`, `cmd/theora/engine_host_replace_test.go`, `cmd/theora/parent_supervise_contract_test.go`, `docs/core/design/15-engine.md`, `docs/core/TESTS.md`. touches: `cmd/theora/host_shutdown.go`, `cmd/theora/engine_host.go`, `cmd/theora/engine_host_replace.go`, `cmd/theora/child_signals.go`, `cmd/theora/host_run.go`, `cmd/theora/parent.go`, `docs/core/design/15-engine.md`, `docs/core/TESTS.md`. deps: switch-stop-exit.
   brief — why: 같은 gate 실패가 재현되지 않아 원인을 가를 기록이 없다. what: 신호(Ctrl+C 포함)·교체 판정·프로젝트 수명·종료 요약·부모 해석이 엔진 로그에 남고, 실패한 호스트 테스트는 그 순서를 출력한다. how: 기존 slog JSON logger(`h.logger`, `opts.logger`)를 `hostReplace`·`childSignals`에 넘기고 기록 함수는 `host_shutdown.go`에 모으며, 테스트 fixture의 `quietLogger()`를 버퍼 logger로 바꾼다.
