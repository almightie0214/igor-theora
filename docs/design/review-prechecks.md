# 기계로 가릴 리뷰 지적을 제출 전에 막는다 (review-prechecks)

리뷰 지적 뒤의 수정 round는 앞 문맥 전체를 다시 읽어 비싸다. 최근 blocking 지적 중 일부는 판단 없이 기계 규칙만으로 정해지는 것이었다. 그런 지적을 구현자가 submit 전에 거치는 경로(submit 검증·gate) 안에서 잡아 같은 round·같은 문맥에서 고치게 한다. 새 단계나 LLM 판정은 넣지 않는다. Task 필수 검사를 엔진이 실행하는 일은 check-results Goal이 맡고, 이 Goal은 그 뒤에 남은 두 가지를 한다.

## 0. 결과

사용자 결정(2026-10-26, 운영 세션 경유): Theora와 다른 하네스의 토큰·품질 비교(harness-compare) 뒤 추가 비용이 리뷰 지적 뒤 수정 round에서 나온다는 결과를 보고, 리뷰 지적 중 "오탐 없이 기계로 잡을 수 있는 것만" 사전검사로 옮기기로 했다. 엔진 판단은 기계 규칙, 새 단계 없음, 코드는 적게. 같은 날 범위 변경: Task `checks` 필드와 그 실행은 같은 필드를 설계하는 check-results Goal에 맡기고, 이 Goal의 두 Task는 check-results가 착륙한 뒤 시작한다(§4).

측정(일반 Goal review run의 blocking 지적, 시작 시각 UTC 2026-10-18 이상 2026-10-25 미만 297건. `.theora/evidence/precheck`에서 `python metrics.py 2026-10-18 2026-10-25`의 출력이 `baseline-20261026.txt`다. 스크립트는 지적·implement run·리뷰 여부를 모두 같은 기간으로 자르므로, 이미 끝난 기간이면 같은 명령이 같은 값을 낸다):

- 허용 경로 밖 변경으로 분류된 10건(3.4%, 요약 정규식 적중). 4건(cache-ttl, table-unify 두 번, chat-project-button)은 reviewer packet이 이미 `근거 없음` 또는 `§3.5 밖`으로 분류한 파일이었다. 지금 submit 범위 점검은 같은 누락을 한 번만 알리고, adjacent에 같은 파일 항목이 있기만 하면 규칙이 맞는지 보지 않는다. 3건(goal-revert, text-reply 두 번)은 Maestro 경로 승인이 리뷰 packet에 닿지 않던 결함으로 review-current-task가 이미 고쳤고, 2건은 근거 내용의 타당성 판단, 1건은 범위 위반이 아닌 문서 누락 지적이다.
- 테스트 벽시계 정규식 적중 4건(1.3%). 내용상 해당은 Go 테스트의 상수 시간 `context.WithTimeout`·`time.After`·`time.Sleep` 2건(chat-unify, role-model-tables)이고, 나머지 2건은 시간 한도 실패 분류·종료 순서 검사 지적이다.
- 같은 본문 함수 중복 0건. "중복" 지적 14건은 기존 함수의 논리를 다른 본문으로 다시 쓴 의미 중복이거나 테스트 표의 같은 입력 반복이었다.
- 리뷰를 거친 Task 335개 중 round≥2가 166개(49.6%), implement input token 중 round≥2 몫 28.5%.

결과(착륙 뒤 참이어야 하는 것):

1. submit 때 allowed 밖의 실제 변경 파일마다 reviewer packet과 같은 판정(`근거 없음`·`§3.5 밖`·규칙 맞음)을 하고, 근거 없음·`§3.5 밖`인 파일이 하나라도 있으면 그 submit을 **매번** 거절한다(비종료 결과, 같은 응답의 남은 호출 버림). 판정은 착륙한 check-results의 규칙 그대로다: rule `2a` 항목은 `check` argv가 있어야 규칙 맞음이다. 한 번 안내 뒤 같은 누락으로 재제출하면 리뷰로 가던 경로와 summary에 "spec 예외"를 적어 넘기는 경로는 없어진다. 구현자는 자신의 불필요한 변경을 되돌리거나, §3.5 규칙에 맞는 adjacent(2a는 `check` 포함)를 적거나, 경로가 필요하면 ask_user로 allowed 확장을 받는다(Maestro, DESIGN §12.4). 규칙에 맞는 근거의 내용 타당성은 지금처럼 reviewer가 보고, 2a `check`의 base 실패 여부는 check-results의 gate 기록이 보인다.
2. `core/policy`가 `core/**`·`cmd/**`의 `_test.go`에서 상수 시간 길이를 받는 벽시계 호출을 거부한다(§2.2). 지금 main의 위반 자리는 같은 Task에서 DESIGN §3.3의 방식으로 고친다.

확인(착륙 뒤, 운영자):

- 이 Goal의 마지막 Task 착륙일을 D라 하고 D 이후 일반 Goal review run이 50개 이상 쌓인 뒤, 이미 지난 UTC 날짜 E를 끝으로 `.theora/evidence/precheck`에서 `python metrics.py <D> <E>`를 실행해 `baseline-20261026.txt`와 비교한다. 정규식 적중은 내용을 읽어 분류한다. 기대: `outside_allowed` 적중의 내용이 모두 근거 내용 판단(packet 분류가 `rule …`인 파일)이거나 범위 밖 지적이 아닌 것이고, `test_wallclock` 적중 중 Go 상수 시간 형태는 0이다. round≥2 Task 비율과 round≥2 implement input 비율을 baseline(49.6%·28.5%)과 함께 기록한다. 이 Goal이 겨냥한 몫이 작아 감소 폭은 약속하지 않으며, check-results의 효과와 섞이므로 두 Goal 착륙 뒤의 합으로 본다.

## 1. 부족한 것

- 1-1 submit 범위 점검(`checkSubmitScope`)은 adjacent에 같은 파일 항목이 있기만 하면 통과시키며 규칙(1·2a·2b)과 파일 종류(test·same-dir·other)가 맞는지 보지 않는다. 그 판정은 packet의 `adjacentMatch`·`outsideKind`에만 있다(check-results의 `adjacent-base-check`가 여기에 2a `check` 조건을 더한다). 같은 `{Base,Tree,Allowed,Missing}` 키는 한 번만 안내하고(`storedSubmitNotice`) 두 번째 제출은 리뷰로 간다. DESIGN §3.5(4)와 REVIEW-PROTOCOL §3이 "spec이 명시적으로 허용한" 예외를 summary 설명으로 받는다.
- 1-2 §3.3이 금지한 sleep·벽시계 제한을 기계로 보는 규칙이 없다. `core/policy`의 직접 시간 호출 검사(§3.4-6, `PolicyNoDirectClock`)는 `core/engine`·`core/agent`·`core/briefer` 파일의 `time.Now`·`time.Sleep`만 본다. 현재 main의 위반 자리(`8c0e1102`에서 다시 확인): `core/claude` `TestClaudeStream`의 15초, `core/codex` `TestAuthentication`의 10초 세 곳과 200ms 한 곳, `TestStreamObserver`의 15초, `cmd/theora` `telegramReplyWaitsForRecord`의 20ms 타이머.

## 2. 변경

### 2.1 `submit-reject` — 근거 없는 범위 밖 변경은 submit을 매번 거절한다

- agent: `adjacentMatch`·`outsideKind`의 판정을 packet과 engine이 같이 쓰는 exported 함수 하나로 바꾼다. 결과는 그때 packet 표시(`[kind] — rule …: …`·`근거 없음`·`§3.5 밖`)와 규칙 맞음 여부다. check-results가 더한 2a `check` 조건을 포함해 판정 규칙은 바꾸지 않고 옮기기만 한다. packet(`writeAllowedEntries`)은 그 함수를 쓴다. 2a `check` argv의 `run_allow`·`go test` 검증은 check-results의 submit 검증 그대로이며 다시 만들지 않는다.
- engine `checkSubmitScope`: `SubmitTree`의 실제 변경 파일 중 `CoversPath(allowed)` 밖이고 규칙 맞음이 아닌 파일을 모은다. 하나라도 있으면 매번 지금의 안내 경로(Result 미설정 비종료 결과, 같은 응답의 남은 호출 버림)로 거절한다. 범위 점검의 반복 억제 키·hash 머리와 `storedSubmitNotice` 호출을 지운다(`storedSubmitNotice` 자체는 원인 판정 안내가 계속 쓴다). allowed 없음·누락 없음·Git 오류의 처리는 지금과 같다. 거절 본문은 파일마다 JSON 문자열 경로와 판정, 그리고 할 수 있는 셋(되돌림, §3.5 규칙에 맞는 adjacent, ask_user로 경로 확장 요청)을 적는다. finding이 아니며 dispositions에 넣지 않는다는 기존 문장은 둔다.
- 거절이 구현자를 가두지 않는 근거: Maestro의 경로 승인(`update_goal`) 뒤 재개는 `startTask`가 Task를 다시 읽어 `a.task.Allowed`가 새 값이고, lane은 부모 합류 뒤 부모 submit에서 검사된다.
- packet `writeAllowedReview`의 "spec이 명시적으로 허용했거나" 예외 문구를 지운다. 리뷰에 닿는 allowed 밖 파일은 이제 모두 규칙 맞는 adjacent를 가진다.
- 문서와 계약: "비어 있지 않은 allowed 밖 변경을 spec이 허용할 수 있다"는 규칙이 있는 모든 자리를 위 동작(allowed 밖은 §3.5 규칙에 맞는 adjacent 또는 allowed 확장뿐)으로 바꾼다. 찾는 방법: `docs/core`·`roles`·`core`·`cmd`에서 `spec이 명시적|명시적 spec|spec 예외|spec 또는 §3.5|spec or DESIGN §3.5|spec·adjacent|explicit spec`을 검색한다. 2026-10-26 main에서 찾은 자리: DESIGN §3.5(4)의 제출 전 점검 문단, §12.3 reviewer 단락의 "allowed 밖 변경은 spec 또는 §3.5의 허용", §7.8의 submit scope notice 문장, REVIEW-PROTOCOL §3의 예외 문장과 §5 verdict 형식의 `spec·adjacent 근거`, `roles/reviewer/agent.md`의 "unless spec or DESIGN §3.5 permits them", packet `writeAllowedReview`·submit 안내 본문. allowed가 빈 Task의 범위를 spec 산문으로 판정하는 규칙(§10.3, reviewer 계약의 "otherwise use spec prose")은 submit 점검 대상이 아니므로 그대로 둔다. TESTS.md SubmitScope를 맞춘다.

### 2.2 `test-wallclock` — 테스트의 상수 벽시계 제한을 policy가 거부한다

- core/policy: `core/**`·`cmd/**`의 `_test.go`에서 `time.Sleep`·`time.After`·`time.AfterFunc`·`time.NewTimer`·`time.NewTicker`·`time.Tick`·`context.WithTimeout` 호출의 시간 인자가 `time` 패키지 단위 상수(`Nanosecond`…`Hour`)를 쓰는 상수식이면 위반이다. 변수·매개변수·`t.Deadline()`에서 온 값은 보지 않는다. 가짜 Clock이 production이 요청한 시간을 그대로 넘기는 forwarder와 실제 프로세스 경계의 지연 함수를 오탐하지 않기 위해서다. 문자열 리터럴 안의 글자는 호출이 아니다. import 이름 해석(별칭·dot import)은 기존 직접 시간 호출 검사와 같은 방식을 쓰며, 그 검사의 표에 위반·통과 줄을 더한다.
- 위반 자리 수정: 신호를 기다리는 실패 제한은 `t.Deadline()`으로 만든 context(패키지에 이미 있는 deadline 함수)로 바꾼다. 잠금 대기 중 호출자 context를 따르는지 보는 200ms 검사는 기존 `authLockContext`·`awaitAuthStep`처럼 잠금 대기 진입 신호를 받은 뒤 호출자 context를 끝내고 그 오류가 돌아오는지 본다. 이미 끝난 context는 잠금 대기 전에 반환되므로 대체가 아니다. telegram의 20ms "일어나면 안 됨" 창은 §3.3대로 순서를 channel 수신으로 확인하도록 바꾸고, 그 단언이 약속이 깨지면 계속 실패하는지 확인한다. 시작 시점 main에 새 위반 자리가 생겼으면 같은 방식으로 함께 고친다(새 검사가 찾는다). 다른 테스트는 고치지 않는다.
- 문서: DESIGN §3.4 6번을 이 규칙까지 넓혀 적고, TESTS.md core/policy의 해당 계약 문장을 맞춘다.

## 3. 하지 않는 것

- CSS·소스 문자열 단언과 UI 치수 단언은 규칙으로 넣지 않는다. 콘솔 테스트가 `console.css`를 읽는 정당한 경우(테마 토큰 대비 계산, 테마 편집기의 토큰 해석)와 모양 단언을 글자 패턴으로 가를 수 없고, `'844px'` 같은 단언도 동작 값과 구별되지 않는다. 리뷰가 §3.3으로 판단한다.
- `.mjs` 테스트의 `setTimeout`·`Date.now` 폴링도 넣지 않는다. 저장소에 JS 파서가 없고 정규식으로는 가짜 타이머 정의·주입과 실제 타이머 호출을 가를 수 없다.
- 같은 본문 함수 묶음(retro dup-metric)을 gate로 만들지 않는다. 측정 기간의 해당 지적이 0건이고, 현재 main의 14묶음 중에는 §2.2 import 방향 때문에 합칠 수 없는 묶음(예: `cmd/theora`·`core/codex`의 대기 함수)이 있어 같은 본문이 곧 결함이 아니다. 사람이 retro 카드로 정하는 지금 방식을 둔다.
- 규칙에 맞는 근거의 내용 타당성(2a 원인 수정인지, 기계적 딸림인지)과 의미 중복은 판단이 필요해 reviewer 몫으로 남긴다.
- 범위 밖: 주석 규칙 검사, UI 표준 측정(uicheck), 수정 round 문맥 축소. 뒤로 미룸: round≥2 implement input 28%의 직접 원인인 수정 round 문맥 크기는 별도 Goal 후보다.

## 4. Task

두 Task는 서로의 결과를 쓰지 않는다. 같은 문서(`03-budgets.md`·`TESTS.md`)를 함께 고치면 §4.8의 충돌 round가 푼다. 각 Task가 끝나면 엔진이 동작하는 상태다.

**선행 관계와 등록 순서.** 두 Task 모두 `deps`에 `check-results/goal-review`를 둔다(DESIGN §10.3의 다른 Goal 선행 `<goal>/<task>`). check-results는 Task가 셋이라 등록 때 마지막 `goal-review`가 붙고, 그 Task의 done이 check-results 전체 착륙이다. `submit-reject`는 check-results의 `adjacent-base-check`가 고치는 `adjacentMatch`·submit 검증 위에서 판정을 옮기고, `test-wallclock`은 사용자 결정으로 같은 순서를 따른다. 다른 Goal 선행은 등록된 Task만 받으므로(`missing_dependency`), check-results를 먼저 등록하고 이 Goal을 그 뒤에 등록한다. 이 Goal은 등록 직후 시작을 요청해도 선행이 done이 될 때까지 기다린다.

1. **`submit-reject` — 근거 없는 허용 경로 밖 변경은 submit을 매번 거절한다** (production 순감소 예상 + 문서). deps: `check-results/goal-review`. 읽기: 이 설계 §0~3, 착륙한 `docs/design/check-results.md`의 2a `check` 규칙, DESIGN §3.5, §7.8의 submit scope notice 문장, §12.3 reviewer 단락, §12.4 경로 승인, REVIEW-PROTOCOL §3·§5. 코드: `core/agent/packet.go`(`writeAllowedReview`·`writeAllowedEntries`·`outsideKind`·`adjacentMatch`), `core/engine/submit_scope.go`(`checkSubmitScope`; `storedSubmitNotice`는 `cause_check.go`가 쓰므로 남긴다). 부족한 것: 1-1. 완료 조건: §0 결과 1이 코드·문서·역할 계약에 반영되고, `TestSubmitScope`에 (a) 규칙 밖 adjacent(같은 디렉터리 아닌 파일의 2a, test 아닌 파일의 1, `check` 없는 2a)만 있는 파일이 거절되는 줄, (b) 같은 누락으로 두 번째 submit도 거절되는 줄, (c) 규칙 맞는 adjacent·allowed 안·allowed 없음은 통과하는 줄이 있고, `TestPacket`이 공유 판정으로 같은 분류를 내며 gate가 통과한다. 리뷰 전 필수 검사는 `go test ./core/engine -run '^TestSubmitScope$' -count=1`, `go test ./core/agent -run '^(TestPacket|TestRoleFiles)$' -count=1`이다. 전체 검사는 gate가 한다. 변경 허용 경로: `core/agent/packet.go`, `core/agent/contract_packet_test.go`, `core/agent/contract_role_files_test.go`, `core/engine/submit_scope.go`, `core/engine/contract_submit_scope_contract_test.go`, `docs/core/design/03-budgets.md`, `docs/core/design/07-agent.md`, `docs/core/design/12-roles.md`, `docs/core/REVIEW-PROTOCOL.md`, `docs/core/TESTS.md`, `roles/implementer/agent.md`, `roles/reviewer/agent.md`.
2. **`test-wallclock` — 테스트의 상수 벽시계 제한을 policy가 거부한다** (policy 검사 약 20~30줄 + 위반 일곱 자리 수정 + 문서). deps: `check-results/goal-review`. 읽기: 이 설계 §0~3, DESIGN §3.3·§3.4. 코드: `core/policy/source_contract_test.go`(직접 시간 호출 검사), 위반 자리 네 파일. 부족한 것: 1-2. 완료 조건: §0 결과 2가 반영되고 직접 시간 호출 검사의 표에 위반 줄(상수 시간 `context.WithTimeout`·`time.After`·`time.Sleep`, 별칭 import)과 통과 줄(변수 시간 인자, `t.Deadline()` 기반 context, 문자열 리터럴)이 있으며, 실제 저장소 검사가 위반 없이 통과하고 고친 테스트가 약속을 계속 검사해 gate가 통과한다. 리뷰 전 필수 검사는 `go test ./core/policy -count=1`, `go test ./core/codex -run '^(TestAuthentication|TestStreamObserver)$' -count=1`, `go test ./core/claude -run '^TestClaudeStream$' -count=1`, `go test ./cmd/theora -run '^TestTelegram' -count=1`이다. 전체 검사는 gate가 한다. 변경 허용 경로: `core/policy/source_contract_test.go`, `core/policy/contracts_test.go`, `core/claude/contract_claude_stream_test.go`, `core/codex/contract_authentication_test.go`, `core/codex/contract_stream_observer_test.go`, `cmd/theora/telegram_contract_test.go`, `docs/core/design/03-budgets.md`, `docs/core/TESTS.md`.

설계자 확인: 위 리뷰 전 필수 검사 명령을 적힌 그대로 2026-10-26 main `8c0e1102`에서 실행해 모두 exit 0이었다(`.theora/evidence/precheck/precheck-main.txt`).
