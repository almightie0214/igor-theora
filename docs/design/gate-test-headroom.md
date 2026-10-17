# gate 대기 여유를 늘리고 cmd 검사를 나눈다 (gate-test-headroom)

운영자는 기존 검사를 유지하면서 테스트 완료를 더 오래 기다리고, 같은 gate의 다른 패키지 검사와 cmd/theora 검사가 겹치지 않게 한다.

## 0. 결과

사용자 요청(2026-10-18): "전체적으로 타임아웃 늘리고 cmd/theora만 별도로 가져가는 goal 하나 만들어보자."

- 이 저장소의 gate 전체 상한을 30분에서 60분으로, Go 테스트의 패키지별 상한을 25분에서 45분으로 늘린다. 60분은 build·vet·두 테스트 묶음·structurecheck가 공유하는 총 상한이며, 두 묶음에 각각 45분을 보장하는 뜻은 아니다.
- 기존 affected 결과에 든 패키지를 빠짐없이 한 번씩 검사한다. 나머지 패키지의 go test가 끝난 뒤 cmd/theora만 별도 go test로 실행한다. 나머지 패키지 내부의 기본 병렬성은 유지한다.
- 저장소 전반의 Go·브라우저 테스트에서 정상 완료를 기다리는 fixture 대기는 기존 값의 3배로 늘린다. 5초→15초, 10초→30초, 15초→45초, 60초→180초 등이 해당한다. 제품 동작과 실패 판정은 유지한다.
- 원인이 부하라고 확정하거나 모든 flake가 사라진다고 약속하지 않는다. 검사 분리와 더 긴 유한 대기가 관찰 가능한 완료 조건이다.

리뷰 전 필수: implementer가 아래 Task의 좁은 검사를 수행하고 원문을 `.theora/evidence/gate-test-headroom/`에 보관한다. 전체 검사는 gate가 한다. 각 Task는 gate exit 0과 독립 리뷰 PASS 뒤 엔진이 병합한다.

착륙 뒤 운영 관찰: 운영자가 새 정의를 사용하는 실제 gate에서 나머지 패키지와 cmd/theora가 서로 다른 명령으로 순차 실행되고, 실패·취소가 여전히 실패로 남는지 run argv·exit·시간을 확인한다. 다음 T-574 또는 같은 실행 fixture를 검사하는 작업이 있으면 결과를 함께 기록하되, 이미 완료된 Task를 재시작하지 않는다. 이 관찰 전에는 안정성 개선을 실측 완료로 쓰지 않는다.

## 1. 부족한 것

1-1. `theora.gate.json:7`은 `go test {affected} -count=1 -timeout=25m` 한 번으로 모든 선택 패키지를 함께 검사하고 `theora.gate.json:10`의 총 상한은 30m다. `core/gate/gate.go:132`는 선언된 명령을 순차 실행하며 총 deadline·첫 실패 중단·출력·프로세스 종료를 이미 소유한다. 이 경계를 재사용한다.

1-2. `core/gate/gate.go:172`와 `core/gate/gate.go:224`는 affected 선택·추가 패키지·빈 집합 skip·`--all`의 `./...`를 처리한다. 별도 cmd 검사를 무조건 추가하거나 cmd를 selector에서 빼면 선택 집합이 달라질 수 있다. 선택 뒤에 정확히 분할해야 한다.

1-3. `cmd/theora/execution_contract_test.go:213`은 provider 호출을 10초, `cmd/theora/execution_contract_test.go:773`은 실행 fixture 호출을 15초 기다린다. `cmd/theora/console_write_test.go:109`의 공용 신호 대기는 5초다. `core/engine/fixture_test.go:466`은 waitWindow=60초를 쓴다. `cmd/theora/console_execution_test.mjs:13`은 브라우저 완료를 45초/180초, 같은 파일 29·168·297행의 루프는 짧은 DOM 완료 시간을 가진다. 정상 완료 대기와 timeout 동작을 검증하는 제한을 구별해 손봐야 한다.

1-4. T-574 gate #6799(00:44:19~00:54:07 KST)는 build·vet와 나머지 7개 패키지가 통과하고 cmd/theora의 TestConsoleTaskExecution, TestExecutionCommandTransition/telegram, TestExecutionColdStartComparison/{manual,manual-open,replacement}이 fixture provider 대기에서 실패했다. 같은 후보 a3901f62의 #6802(01:00:23~01:06:55)는 cmd/theora만 재검사하여 387.988초에 통과했다. 원문은 `.theora/evidence/t574-gate-6799.txt`·`t574-gate-6802.txt`다. #6799에 겹친 이 저장소의 다른 gate는 없었다. 호스트의 단독 TestExecutionColdStartComparison은 24.783초에 통과했다(`t574-cold-comparison-host.txt`). 이는 분리·대기 확대의 근거이며 구체적인 자원 병목 증명은 아니다.

1-5. `core/engine/gate_skip.go:64`는 직접 go test 명령이 정확히 하나인 정의에만 이전 통과 패키지 재사용을 허용한다. `core/engine/merge_gate.go:159`·194행의 추가 재검사 판정도 마지막 명령이 직접 go test여야 한다. 저장소 검사 도구로 바꿀 때 이 최적화가 적용되지 않는 점을 명시해야 한다. 이 Goal은 두 판정을 우회하거나 출력에서 거짓 통과 증거를 만들지 않는다.

## 2. 저장소 검사 명령에서 테스트를 나눈다

Theora 공통 gate schema·실행기는 바꾸지 않는다. 새 설정 키·placeholder 문법·전역 세마포어 대신, 이 저장소 전용 `cmd/gatetest/main.go`와 그 테스트를 둔다. 표준 라이브러리만 사용한다. 이 도구는 선택 패키지의 두 묶음을 순차 실행하는 데만 책임을 가진다.

`theora.gate.json`의 테스트 명령은 `go run ./cmd/gatetest -timeout=45m {affected}`로 바꾼다. build·vet·structurecheck의 순서와 명령은 그대로이며 총 timeout만 60m로 올린다. 일반 대상 프로젝트의 gate 기본 30m나 init 초안은 바꾸지 않는다.

도구의 동작:

1. 양수 timeout과 비어 있지 않은 패키지 인자를 받는다. 인자가 없거나 잘못되면 실패한다. gate의 빈 affected는 기존 core/gate에서 명령 자체를 skip하므로 인자 없는 go test가 현재 디렉터리를 우연히 검사해서는 안 된다.
2. `go list`로 입력 패턴을 실제 패키지로 펼친다. `./...`, `--all`, 명시 경로, 중복 인자에서 선택 집합의 합집합을 중복 없이 만든다. 이 저장소의 cmd/theora를 정확히 식별하고 나머지와 분리한다. 목록 조회 실패 또는 성공 후 실제 선택 집합이 비어 있는 경우는 즉시 nonzero로 실패하며 전체 검사나 무검사 성공으로 대체하지 않는다. 명령을 shell 문자열로 만들지 않는다.
3. 나머지가 있으면 `go test ... -count=1 -timeout=<입력>`로 한 번 검사하고, 성공한 뒤에만 선택된 cmd/theora를 별도 한 번 검사한다. cmd가 선택되지 않았으면 추가하지 않으며, 한 묶음만 있으면 그것만 실행한다. 남은 패키지를 각각 별도 프로세스로 직렬화하지 않는다.
4. 각 실제 go test의 argv·시작·종료·exit를 출력하고 stdout/stderr는 기존 gate 캡처 경로로 전달한다. 앞 묶음 실패 시 cmd를 시작하지 않고, 어느 묶음이든 실패하면 도구도 nonzero다. 실패 후 재시도·성공 처리·오류 무시는 하지 않는다. 부모 gate 취소/timeout의 프로세스 tree 종료 경계에서 벗어나는 detached 자식을 만들지 않는다.
5. 기존 `affected`는 전체 선택 집합이고 도구 출력의 패키지 결과는 실제 결과다. core/gate의 progress·events·출력 상한은 그대로 쓴다. 도구 명령은 직접 go test가 아니므로 후보의 통과 패키지 재사용과 untouched-package 자동 추가 재검사는 기존 조건대로 비활성화된다. 실패한 gate는 일반 fix round로 돌아가 전체 affected를 재검사한다. 성능 최적화를 유지하려고 core/engine을 넓혀 고치지 않는다. 다른 프로젝트의 직접 go test gate는 바뀌지 않는다.

설계 정본 반영: `docs/core/design/03-budgets.md` §3.3의 이 저장소 Go 테스트 상한을 45분으로, `docs/core/design/16-phase2-first.md` §16.6의 이 저장소 명령·총 상한 설명을 새 정의로 고친다. `docs/core/design/06-gate.md` §6에는 이 저장소 도구와 보수적인 재사용 제외를 적는다. 공통 argv·timeout·취소 계약은 그대로다.

## 3. 테스트의 완료 대기를 전반적으로 늘린다

대상은 `cmd/`, `core/`, `internal/` 아래 기존 `_test.go`와 cmd/theora의 브라우저 테스트 자산이다. Task 카드 allowed는 현재 timeout·timer·완료 루프가 있는 테스트 파일을 열거한다. 이 목록은 점검 범위이며 제한 자체를 검증하는 테스트까지 무조건 바꾸라는 뜻은 아니다.

- provider·엔진 진척·자식 시작/완료·브라우저/DOM 준비·테스트 cleanup처럼 정상 완료를 기다리는 유한 벽시계 한도만 3배로 한다. 같은 경로에서 바깥 테스트 context가 더 짧게 끊는 경우 해당 fixture 한도도 함께 3배로 한다. 예: 10초 provider 대기→30초, 15초 호출 대기→45초, waitWindow 60초→180초, 브라우저 45초/180초→135초/540초.
- 횟수×간격으로 기다리는 DOM loop는 횟수만 3배로 하며 poll 간격은 유지한다. 무조건 sleep·debounce·재시도 backoff·가짜 시계에서 흘리는 시간·"일어나면 안 됨" 관찰 창·성능 단언·제품 timeout 동작을 검증하는 입력은 늘리지 않는다.
- core/gate의 deadline·process tree 종료 테스트, 네트워크 timeout/cancel을 검증하는 provider 테스트 등은 제한 자체가 검증 대상이면 유지한다. 실패 메시지·단언·테스트 수·기대 상태는 유지한다. 부하와 관계없는 timeout 결함·wake 누락·cleanup 권한 문제를 이 변경으로 고쳤다고 쓰지 않는다.
- 제품 코드의 요청·연결·종료·보안 제한, Agent Run 시간/토큰 예산, 운영 DB·설정은 바꾸지 않는다. 테스트 전용 환경변수·전역 배율·새 대기 abstraction은 추가하지 않는다. 기존 상수나 직접 duration을 고친다.
- 구현자가 변경·유지한 대기의 파일/함수·기존 값·새 값·분류 근거를 각 Task의 `.theora/evidence/gate-test-headroom/<task-id>/fixture-waits.md`에 남긴다. 이것은 검증 근거이며 새 설정/운영 상태가 아니다. 현재 검색에서 빠진 같은 디렉터리의 테스트 파일이 실제 대기 상한을 소유하면, 범위 확장 절차를 통해 allowed에 추가하며 production으로 범위를 넓히지 않는다.

## 4. 하지 않는 것

- flake의 자원 병목 조사·성능 최적화·gate 동시 실행 상한·모든 패키지의 직렬화·테스트 삭제/skip/새 자동 재시도는 하지 않는다.
- 공통 gate schema·config 기본값·core/gate 또는 core/engine의 판정 로직을 바꾸지 않는다. 출력 포맷을 속여 기존 재사용 조건을 통과시키지 않는다.
- 고정 포트·운영 DB·운영 설정·자격·실제 provider를 검사나 구현에 사용하지 않는다. main에 직접 commit·push·병합하지 않는다. 새 외부 의존성은 넣지 않는다.

## 5. Task

1. **`split-checks` — gate 상한을 늘리고 cmd 검사를 나눈다** (production 약 100~180줄). 읽기: 이 설계 §0~2·4, DESIGN §3·6·16.6. 부족한 것: 1-1·1-2·1-4·1-5. 완료 조건 테스트: `TestGateTestGroups`는 나머지+cmd, cmd만, 나머지만, 중복·패턴 전체 목록에서 선택 집합 보존·cmd 정확히 한 번·실제 실행 순서를 검사한다. `TestGateTestStopsOnFailure`는 첫 묶음 실패 뒤 cmd 미실행, cmd 실패의 nonzero 전파를 검사한다. `TestGateTestListFailure`는 목록 조회 실패와 비어 있지 않은 패턴의 빈 확장 결과 모두에서 도구 nonzero·테스트 미실행을, `TestGateTestArgs`는 빈 입력·잘못된 timeout 거부를 검사한다. 기존 gate의 process tree timeout/cancel 검사를 유지하고 도구를 둔 임시 fixture에서도 취소 뒤 자식 종료를 확인한다. 임시 모듈·임시 패키지·fake 실행 입력을 사용하며 운영 저장소의 gate를 테스트 안에서 재귀 실행하지 않는다. 변경 허용 경로: `cmd/gatetest/`, `theora.gate.json`, `docs/core/design/03-budgets.md`, `docs/core/design/06-gate.md`, `docs/core/design/16-phase2-first.md`. touches: `cmd/gatetest/`, `theora.gate.json`, `docs/core/design/03-budgets.md`, `docs/core/design/06-gate.md`, `docs/core/design/16-phase2-first.md`. deps: 없음.

   brief — 왜: 같은 go test에서 cmd와 다른 패키지가 함께 실행된다. 무엇을: 선택 집합을 유지한 두 순차 명령과 60분/45분 상한. 어떻게: 기존 gate가 저장소 전용 Go 검사 명령을 실행하게 하고 보수적인 재검사 동작을 명시한다. 리뷰 전 필수 검사는 `go test ./cmd/gatetest -count=1`과 변경 JSON/설계 값 대조이며, 전체 검사는 gate가 한다.

2. **`cmd-waits` — 명령·브라우저 테스트의 완료 대기를 늘린다** (기존 테스트 duration·loop 상한의 기계적 변경). 읽기: 이 설계 §0·1·3·4, DESIGN §3.2~3.5·6. 부족한 것: 1-3·1-4. 완료 조건: §3의 분류에 따라 cmd 테스트의 정상 완료 대기만 3배로 변경한다. 기존 `TestConsoleTaskExecution`, `TestExecutionCommandTransition`, `TestExecutionColdStartComparison`과 변경한 공용 fixture를 사용하는 좁은 테스트를 직접 실행한다. 단언·종료 동작·timeout 동작 검증의 제한은 유지한다. 변경 허용 경로: `cmd/theora/account_key_test.go` · `cmd/theora/account_provider_test.go` · `cmd/theora/account_quota_test.go` · `cmd/theora/account_switch_state_test.go` · `cmd/theora/account_switch_test.go` · `cmd/theora/change_hub_test.go` · `cmd/theora/child_signals_test.go` · `cmd/theora/console_design_choice_ui_test.go` · `cmd/theora/console_design_delivery_test.go` · `cmd/theora/console_design_experience_test.go` · `cmd/theora/console_design_input_test.go` · `cmd/theora/console_design_stream_test.go` · `cmd/theora/console_design_test.go` · `cmd/theora/console_events_test.go` · `cmd/theora/console_execution_test.go` · `cmd/theora/console_execution_test.mjs` · `cmd/theora/console_execution_view_test.go` · `cmd/theora/console_graph_interaction_test.mjs` · `cmd/theora/console_lifecycle_test.go` · `cmd/theora/console_log_join_test.go` · `cmd/theora/console_log_test.go` · `cmd/theora/console_mockup_test.go` · `cmd/theora/console_model_items_test.go` · `cmd/theora/console_nav_test.go` · `cmd/theora/console_project_route_test.mjs` · `cmd/theora/console_provider_key_test.go` · `cmd/theora/console_restart_test.go` · `cmd/theora/console_restart_test.mjs` · `cmd/theora/console_run_control_test.go` · `cmd/theora/console_select_test.go` · `cmd/theora/console_shell_test.go` · `cmd/theora/console_table_test.mjs` · `cmd/theora/console_toast_test.mjs` · `cmd/theora/console_usage_panel_test.mjs` · `cmd/theora/console_write_test.go` · `cmd/theora/execution_boundary_test.go` · `cmd/theora/execution_contract_test.go` · `cmd/theora/execution_endpoint_test.go` · `cmd/theora/gate_test.go` · `cmd/theora/goal_issue_test.go` · `cmd/theora/line_project_test.go` · `cmd/theora/parent_test.go` · `cmd/theora/parent_ui_test.go` · `cmd/theora/provider_login_test.go` · `cmd/theora/quota_poll_test.go` · `cmd/theora/run_test.go` · `cmd/theora/screen_rows_test.go` · `cmd/theora/telegram_brief_test.go` · `cmd/theora/telegram_poll_test.go` · `cmd/theora/telegram_test.go` · `cmd/theora/tell_test.go` · `cmd/theora/ui_stop_test.go` · `cmd/theora/ui_test.go` · `cmd/theora/wake_test.go`. touches: `cmd/theora/execution_contract_test.go`, `cmd/theora/execution_boundary_test.go`, `cmd/theora/console_write_test.go`, `cmd/theora/console_execution_test.mjs`. deps: `split-checks`.

   brief — 왜: 명령·브라우저 fixture의 정상 완료가 짧은 한도에서 끊긴다. 무엇을: 완료 대기 상한 3배. 어떻게: 기존 duration·최대 반복을 바꾸고 poll 간격·시간 계약 테스트는 유지한다. 리뷰 전 필수 검사는 위 세 테스트와 변경한 fixture의 focused 실행이다. 기존/새 값·분류 근거·원문을 `.theora/evidence/gate-test-headroom/cmd-waits/`에 남기며 전체 검사는 gate가 한다.

3. **`core-waits` — 코어 테스트의 완료 대기를 늘린다** (기존 테스트 duration의 기계적 변경). 읽기: 이 설계 §0·1·3·4, DESIGN §3.2~3.5·6. 부족한 것: 1-3·1-4. 완료 조건: §3의 분류에 따라 core 테스트의 정상 완료 대기만 3배로 변경한다. `core/engine/fixture_test.go`의 waitWindow=60초는 180초로 하고, 같은 준비/진척 대기의 바깥 fixture 한도도 함께 점검한다. 제품의 timeout/cancel·process tree 종료를 검사하는 시간 입력과 단언은 유지한다. 변경 허용 경로: `core/agent/loop_test.go` · `core/agent/tools_test.go` · `core/claude/client_test.go` · `core/claude/stream_progress_test.go` · `core/codex/admission_test.go` · `core/codex/auth_test.go` · `core/codex/device_test.go` · `core/codex/judge_concurrent_test.go` · `core/codex/limit_test.go` · `core/codex/login_test.go` · `core/codex/options_test.go` · `core/codex/request_test.go` · `core/codex/stream_progress_test.go` · `core/codex/transport_test.go` · `core/config/config_test.go` · `core/config/gate_test.go` · `core/config/limits_test.go` · `core/engine/approved_run_test.go` · `core/engine/background_jobs_test.go` · `core/engine/brief_test.go` · `core/engine/cross_goal_test.go` · `core/engine/curator_judge_test.go` · `core/engine/curator_target_test.go` · `core/engine/curator_test.go` · `core/engine/design_review_register_test.go` · `core/engine/designer_stop_test.go` · `core/engine/designer_stream_test.go` · `core/engine/designer_test.go` · `core/engine/edge_test.go` · `core/engine/fixture_test.go` · `core/engine/gate_affected_test.go` · `core/engine/gate_file_test.go` · `core/engine/gate_progress_test.go` · `core/engine/gate_skip_test.go` · `core/engine/goal_branch_test.go` · `core/engine/goal_review_restart_test.go` · `core/engine/goal_review_test.go` · `core/engine/issue_cancel_test.go` · `core/engine/maestro_admission_test.go` · `core/engine/no_tick_test.go` · `core/engine/own_wakeups_test.go` · `core/engine/rebuild_pending_test.go` · `core/engine/rebuild_state_test.go` · `core/engine/rebuild_switch_test.go` · `core/engine/rebuild_test.go` · `core/engine/rebuild_worker_test.go` · `core/engine/relevant_test.go` · `core/engine/repo_test.go` · `core/engine/restart_boundary_test.go` · `core/engine/restart_test.go` · `core/engine/retro_cards_test.go` · `core/engine/run_state_test.go` · `core/engine/wait_progress_test.go` · `core/engine/wake_test.go` · `core/gate/command_test.go` · `core/gate/gate_test.go` · `core/gate/observe_test.go` · `core/gate/process_test.go` · `core/gitops/git_command_test.go` · `core/gitops/git_identity_test.go` · `core/gitops/git_lock_test.go` · `core/gitops/git_stress_test.go` · `core/gitops/repo_test.go` · `core/gitops/worktree_test.go` · `core/store/changes_test.go` · `core/store/design_delivery_test.go` · `core/store/retro_periods_test.go` · `core/store/run_control_test.go` · `core/store/runs_rebuild_test.go` · `core/store/store_test.go`. touches: `core/engine/fixture_test.go`. deps: `split-checks`.

   brief — 왜: 코어 fixture의 정상 진척도 같은 gate 부하를 받는다. 무엇을: 완료 대기 상한 3배. 어떻게: 기존 duration을 분류하여 변경하고 timeout 동작을 검증하는 제한은 유지한다. 리뷰 전 필수 검사는 변경한 fixture를 사용하는 기존 테스트의 focused 실행이다. 기존/새 값·분류 근거·원문을 `.theora/evidence/gate-test-headroom/core-waits/`에 남기며 전체 검사는 gate가 한다.

등록 시 엔진이 세 Task 모두에 의존하는 마지막 `goal-review`를 자동으로 붙인다. Goal review는 분리·대기 확대·검사 범위·실패 전파의 전체 목적과 정합성을 확인한다.
