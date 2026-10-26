# 교체 뒤 curate를 시작해 끝까지 돌린다 (curate-after-swap)

병합 뒤 엔진은 재빌드·교체가 끝난 다음 curate를 시작하고, 교체로 끊기거나 미뤄진 curate는 재시작 뒤 남은 쌍을 다시 보고 시작해 digest가 갱신된다.

## 0. 결과

**요청.** retro 카드 R12658.1: curate run 42번이 모두 interrupted로 끝났고 curate 토큰은 0이었다. 교훈 digest가 새로 정리되지 않는다.

**사람의 결정.**
- 교체는 curate를 기다리지 않는다. curate를 교체가 끝난 뒤에 시작한다(교체가 기다리는 방식은 새 Task 시작이 멈추고 3분 상한도 늘려야 해서 고르지 않았다).
- 끊긴 curate도 이어서 할 수 있어야 한다. curate run은 모델 요청 하나와 그 응답으로 끝나므로(§1-5), 같은 batch를 재시작 뒤 처음부터 다시 돌리는 것으로 이어 간다.
- 실패한 batch는 새 쌍 없이 다시 돌리지 않는 규칙을 유지한다.
- 착륙 뒤 관찰은 사람이 다음 retro 지표로 맡는다.

**결과(관찰 가능한 상태).**
- 재빌드 중이거나 교체 대기 중(엔진 자체 대기 또는 host Switch 준비됨)인 tick은 curate run을 열지 않고 curateDue 알림을 남긴다. 병합 뒤 같은 tick에서 빌드가 시작되는 경우도 포함한다.
- 엔진이 시작(재시작 reset)하면 curate 알림을 한 번 넣는다. 그래서 끊긴 run이나 미뤄진 알림이 있었으면 정리 안 된 쌍이 20개 이상일 때 curate가 다시 시작한다.
- 자료(implementer·reviewer)마다, 그 자료의 가장 최근 curate run이 failed이고 지금 batch의 through가 그 run과 같으면 그 자료는 시작 대상이 아니다. 사이에 다른 자료의 성공 run이나 재시작이 있어도 마찬가지이며, 그 자료에 새 쌍이 붙어 through가 바뀌면 다시 대상이 된다. 막힌 자료 때문에 다른 자료의 batch가 밀리지 않는다.
- 교체는 여전히 curator를 기다리지 않는다.

**확인 방법.**
- 리뷰 전 필수(구현자, attempt worktree): §7의 완료 조건 테스트. 실행은 기존 gate가 한다. `theora.gate.json:6`의 `go run ./cmd/gatetest -timeout=45m {affected}`가 `core/engine` 변경을 포함해 테스트를 돌리고, 그 후보에 묶인 결과가 `Gate results:`로 리뷰어에게 간다. 별도 Task `checks`는 두지 않는다. 리뷰어는 gate 결과와 테스트 소스로 완료 조건을 확인한다.
- 착륙 뒤 관찰(사람, 운영 엔진, 착륙 뒤 첫 retro 기간, 근거는 retro 카드 지표): interrupted@curate가 42보다 크게 줄고, tokens_m@curate가 0보다 크며, `.theora/lessons/digest.md` 첫 줄의 through가 481보다 커진다. 그대로라면 끊긴 curate run 시각을 교체 시각과 직접 대조한다.

## 1. 빈 곳

1. tick이 curate를 빌드 판정보다 먼저 본다. `core/engine/scheduler.go:65`의 `checkCurator`가 `:68`의 `checkRebuild`보다 앞이고, 빌드는 `checkRebuild` 안 `startBuild`에서 `e.building`을 설정한다(`core/engine/rebuild.go:305`). 그래서 병합 tick에서 curate가 먼저 열리고 같은 tick에 빌드가 시작된다. DESIGN도 이 순서를 적는다(`docs/core/design/04-execution.md:222`, `docs/core/design/15-engine.md:107`).
2. `checkCurator`는 빌드·교체 상태를 보지 않는다(`core/engine/curator.go:31-55`). 알림을 되넣는 경우는 `mergeMu.TryLock` 실패뿐이다(`curator.go:49-55`).
3. 교체는 curator를 기다리지 않고(`rebuild.go:181-183`, `:124`), 엔진 자체 교체 대기는 3분 상한에서 작업과 무관하게 교체한다(`rebuild.go:22`, `:68-70`). 정지는 curator를 취소한다(`scheduler.go:596-602`). 이 규칙은 유지한다(예전에 교체가 curator를 기다려 30분 상한까지 밀린 기록: `docs/design/lessons-select.md:14`).
4. 알림은 메모리 채널에만 있다(`core/engine/types.go:276`). 새 엔진은 빈 채널로 시작하고(`types.go:369`), 시작 reset의 `resetCurator`는 열린 curate run을 interrupted로 닫기만 한다(`curator.go:210-230`, `core/engine/reset.go:94`). DESIGN도 "재시작 때 알림은 비어 있고"라고 적는다(`docs/core/design/12-roles.md:171`). 그래서 끊긴 batch와 교체로 미뤄진 알림이 재시작 때 사라진다.
5. curate run note는 자료 종류만 남긴다(`curator.go:71`의 `{"material": ...}`). 같은 실패 batch인지 가릴 through가 없다. 관찰(운영 DB 읽기 전용, 2026-10-26): 성공 run 9579·11089는 model_request·model_response·tool_call·tool_result가 각 1개, 중단 run 12226·12245는 model_request 1개뿐이다. 즉 run 하나는 요청 하나이며 끊긴 run에는 이어 받을 중간 결과가 없다.
6. 실패 반복 방지는 지금 알림 경계에만 기대고 있다. 실패·중단은 재알림하지 않지만(`docs/core/design/12-roles.md:173`, `core/engine/curator_spec.go:52-54`), 병합마다 알림이 오므로(`core/engine/merge.go:41-42`) 새 쌍 없는 병합 뒤에도 같은 실패 batch가 다시 열린다. 시작 알림을 더하면 재시작마다 같은 실패 batch가 다시 열린다. 지금 엔진이 기억하는 curate 이력은 자료를 가리지 않는 전역 마지막 run 하나뿐이고(`curator.go:105-139` `lastCuratorMaterial`), 이 값은 교대 선택용이다(`curator.go:95-102`). 실패 이력은 자료마다 다르므로, 이 값으로 실패 batch를 가리면 다른 자료의 run 하나가 끼는 순간 실패 이력이 사라진다.
7. 운영 관찰(읽기 전용, 2026-10-26): curate run 결과는 succeeded 11·failed 96·interrupted 212이다. 최근 interrupted 12656·12649·12628은 5초~92초 만에 닫혔다. implementer digest는 `through=481`이고 log는 553줄이다. reviewer log는 1줄, digest는 없다. 이전 관찰로 성공 run 시간은 약 4.5분(11089)·5.7분(9579)이다.
8. 기존 테스트 `core/engine/contract_curator_test.go:218-226`은 실패·중단 뒤 알림 없이 다시 열지 않는 것과, 다른 자료 알림 뒤 교대를 단언한다. 교체가 curator를 기다리지 않는다는 단언은 엔진 테스트에 없다(`contract_rebuild*_test.go`에 curator 언급 없음). DESIGN §12.7의 문장(`12-roles.md:171`, `:173`)과 TESTS.md의 CuratorDigest 문장(`docs/core/TESTS.md:146`)이 새 규칙과 어긋나게 된다.

## 2. 흐름

1. tick의 `schedule`은 `checkRebuild`를 먼저 하고 그다음 `checkCurator`를 부른다(`scheduler.go:65-70`의 두 호출 순서만 바꾼다). `checkRebuild`가 교체(`ErrRestartInto`)로 돌아오면 curate는 보지 않는다. 남은 알림은 재시작 reset에서 다시 넣는다(2-3).
2. `checkCurator`는 알림을 받은 뒤 역할·ancillary·`canStart` 검사 다음, `mergeMu.TryLock` 앞에서 `e.building != nil`, `e.switching != nil`, `e.deps.Switch != nil && e.deps.Switch.Pending()` 중 하나라도 참이면 알림을 되넣고 돌아온다. `TryLock` 실패 때 되넣는 것과 같은 처리다. 빌드가 끝나거나 교체가 취소된 뒤의 tick이 알림을 다시 본다.
3. `resetCurator`는 열린 curate run을 닫은 뒤 `lessonsDue`로 알림을 한 번 넣는다. 첫 tick이 2의 조건과 기존 20쌍 기준·교대 규칙으로 시작 여부를 정한다. 시작 대상 자료가 없으면 기존처럼 알림을 버린다.
4. `curatorInput`은 자료마다 시작 대상인지 먼저 정한다. 이전 through보다 새 쌍이 20개 이상이고, 그 자료의 가장 최근 curate run(§3-2)이 "failed이면서 note through가 지금 batch through와 같음"이 아니어야 한다. 대상이 하나면 그것을, 둘이면 지금처럼 전역 마지막 run의 자료 반대쪽을 고른다. 이 판정은 재시작 알림만이 아니라 모든 알림에 적용된다.

## 3. 기록·판정 규칙

1. curate run note는 `{"material": <implementer|reviewer>, "through": <batch.through>}`이다. 같은 note 하나에 담으며 새 표·이벤트 종류는 없다.
2. 자료별 가장 최근 curate run: 모든 Task의 curate run을 id 내림차순으로 보면서 note를 읽어, 자료마다 처음 만나는 run을 그 자료의 최근 run으로 삼는다. 두 자료를 모두 찾으면 멈춘다. material이 없는 예전 note는 지금 규칙(`curator.go:138`)대로 implementer로 보고, through가 없으면 0으로 본다. 0은 batch through(20 이상)와 같을 수 없으므로 막지 않는다. 같은 조회에서 전역 마지막 run의 자료도 얻어 교대 선택에 쓴다. 지금의 `lastCuratorMaterial`을 이 조회로 바꾼다.
3. failed만 막는다. interrupted·succeeded·run 없음은 막지 않는다. interrupted 반복은 재시작 수(교체·정지)로만 생기므로 tick 단위 반복이 아니다.
4. 시간 판단은 없다. 빌드·교체 상태는 엔진이 이미 가진 값(`e.building`, `e.switching`, `Switch.Pending`)만 읽는다.

## 4. 실패 경로와 경계

1. 교체가 판정되면 지금처럼 `stop`이 curator를 취소하고 그 run은 interrupted로 닫힌다(`curator_spec.go:31-33`, 프로세스가 먼저 죽으면 `resetCurator`). 다음 엔진의 reset 알림이 같은 batch를 다시 연다.
2. 빌드가 실패하면 `e.building`이 비고 `switching`이 생기지 않는다(`rebuild.go:161-163`). 되넣은 알림은 빌드 완료 wake의 tick에서 다시 판정된다.
3. 실행 제어가 ancillary를 막거나 역할이 꺼져 있으면 기존처럼 알림을 버린다(`curator.go:41-47`). 이 검사가 빌드·교체 검사보다 앞이므로 정지 상태에서 알림이 쌓이지 않는다.
4. host Switch(엔진 하나가 여러 프로젝트를 돌림)에서는 엔진 자체 3분 상한이 없고 host가 교체를 정한다. `Switch.Pending()`이 참인 동안 미루는 규칙만 더하며 host 판정은 바꾸지 않는다.
5. `readWorkersActive`·`canSwitchJobs`는 바꾸지 않는다. curate가 도는 중에도 교체 판정은 미뤄지지 않는다.
6. 한 자료가 실패로 막힌 동안 다른 자료가 성공하면 기존 성공 재알림(`curator_spec.go:52-54`)이 다음 tick을 연다. 막힌 자료는 대상이 아니므로 그 tick은 run을 열지 않고 알림을 버린다.

## 5. DESIGN 수정

- §12.7 Digest run(`docs/core/design/12-roles.md:171`, `:173`): 빌드·교체 대기 중 알림 보존, 재시작 reset의 알림 한 번, note through와 자료별 최근 failed run으로 같은 실패 batch를 시작 대상에서 빼는 규칙으로 고쳐 쓴다. "재시작 때 알림은 비어 있고"와 "실패·중단은 재알림하지 않으며 …" 문장을 현재 규칙으로 바꾼다.
- §4.5(`docs/core/design/04-execution.md:222`): tick 순서를 "로컬 main 전진, 설계 발행, 재빌드·교체 판정, curator"로 고친다.
- §15.4(`docs/core/design/15-engine.md:107`): "card sync·curator 확인은 switching 분기 앞에서 계속한다"를 curator가 교체 판정 뒤에 오고 대기 중에는 알림만 남긴다는 문장으로 고친다. `:109`의 "curator는 기다리지 않음"은 유지한다.
- `docs/core/TESTS.md:146` CuratorDigest 문장에 빌드·교체 대기 중 보존, 재시작 뒤 다시 시작, 자료별 같은 실패 batch 제외를 더한다.

## 6. 제외

1. 교체가 curate 완료를 기다리게 하거나 3분 상한을 바꾸는 일.
2. 끊긴 curate의 모델 대화를 implementer처럼 이어 가는 일. run은 요청 하나라 이어 받을 중간 결과가 없다(§1-5). 거절된 digest를 고치는 중에 끊긴 경우도 같은 batch를 처음부터 다시 돈다.
3. 알림을 DB·파일에 남기는 일. 재시작 reset의 알림 한 번과 log·digest의 through로 충분하다.
4. 실패 curate의 시간 기반 재시도·backoff.
5. curate 실패 96건의 원인 분석과 curator 계약·digest 형식 변경.
6. 끊긴 curate run 시각과 교체 시각의 과거 대조. 착륙 뒤 결과가 그대로일 때만 한다(§0).
7. gate 명령·Task `checks` 추가. 완료 조건 테스트는 기존 gate가 실행한다.

## 7. Task

1. **`curate-timing` — curate 시작을 교체 뒤로 미루고 재시작 때 다시 본다** (~280) — 이 설계 §0–§6, DESIGN §3, §4.5, §12.7, §15.4. Gaps: 1–8. Completion-condition tests: `TestCuratorDigest`(`core/engine/contracts_test.go`) 표에 사례를 더하며 실행은 기존 gate(`theora.gate.json`의 gatetest)가 한다. (a) `CuratorWaitsForRebuild`: 쌍 20개와 알림이 있을 때 `e.building` 설정, `e.switching` 설정, host Switch `Pending()` 참(기존 `testSwitch` 사용) 각각에서 tick 뒤 curate run이 0개이고 `len(curateDue)==1`이다. 상태를 풀고 tick하면 run이 정확히 1개 생겨 succeeded로 끝난다. 빌드 대상 변경이 있는 병합 직후의 첫 tick에서 빌드가 시작되면 같은 tick에 curate run이 0개이고 알림이 남는다(호출 순서를 되돌리면 실패해야 한다). curate가 도는 중에도 `canSwitchJobs`가 curator 때문에 false가 되지 않는다. (b) `CuratorStartsAfterRestart`: curate가 interrupted로 닫힌 뒤, 그리고 미룬 알림만 있고 run이 없던 경우 각각 `New(f.deps)`로 새 엔진을 만들어 reset을 거치는 tick을 하면 새 쌍 없이 curate run이 정확히 1개 더 생겨 succeeded로 끝나고 이후 tick들에서는 더 생기지 않는다. curate run note에 material과 through가 함께 남는다. (c) `CuratorSkipsFailedBatch`: implementer·reviewer 모두 20쌍 이상에서 implementer batch가 failed로 닫힌 뒤 재시작하면 reviewer run이 succeeded로 끝나고, 그 성공 재알림 tick·다음 재시작·여러 tick 어디에서도 새 쌍 없는 implementer run이 생기지 않는다. implementer가 막힌 동안 reviewer에 새 쌍 20개를 더해 알림을 넣으면(교대 순서가 implementer여도) reviewer run이 생긴다. implementer log에 쌍 하나를 더하고 알림을 넣으면 implementer run이 1개 생긴다. 예전 note(through 없음)의 failed run은 막지 않는다. 기존 `contract_curator_test.go:218-226`의 단언(실패·중단 뒤 알림 없이 다시 열지 않음, 다른 자료 교대)을 유지한다. Allowed paths: `core/engine/curator.go`, `core/engine/scheduler.go`, `core/engine/contract_curator_test.go`, `core/engine/contracts_test.go`, `docs/core/design/12-roles.md`, `docs/core/design/04-execution.md`, `docs/core/design/15-engine.md`, `docs/core/TESTS.md`. touches: `core/engine/curator.go`, `core/engine/scheduler.go`, `docs/core/design/12-roles.md`, `docs/core/design/04-execution.md`, `docs/core/design/15-engine.md`, `docs/core/TESTS.md`. deps: 없음.

   brief — why: 병합 tick에서 curate가 빌드보다 먼저 열리고 교체가 그 run을 끊으며, 재시작하면 알림이 사라져 digest가 갱신되지 않는다. what: 빌드·교체 대기 중에는 알림만 남기고, 재시작 reset이 알림을 한 번 넣으며, 자료별로 같은 실패 batch는 새 쌍 없이 다시 열지 않는다. how: `schedule`의 호출 순서, `checkCurator`의 기존 알림 되넣기 처리, `resetCurator`, `curatorInput`의 자료 선택과 curate run note.
