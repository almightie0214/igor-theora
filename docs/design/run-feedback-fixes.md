# 구현 run이 실측 입력으로 압축하고 gate 실패를 요약으로 받는다 (run-feedback-fixes)

구현 run의 compaction이 이 대화에서 잰 실제 입력(보낸 글자와 provider가 센 토큰)으로 판단하고 쓰이지 않는 축약(§7.5 스텁)을 없앤다. gate 결과는 명령별 한 줄과 실패 발췌로 전하고 원문은 늘 `read_output`으로 읽게 한다. implementer는 임시 스크립트를 소스 트리가 아니라 엔진이 run마다 만드는 임시 디렉터리(`{tmp}`)에 두고, 바꾼 값을 단언하는 테스트를 이름이 아니라 그 값으로 찾는다.

이 파일이 이 Goal의 설계 정본이다.

## 0. 결과

**관측 (운영 세션, 2026-10-16~17, T-541 `console-standard/base-tokens` attempt 1, `core.sqlite3` run 6195·6197·6198).**

1. **compaction이 실제 입력의 31%·23%에서 일어났다.** implementer 목록(gpt-6.1-sol 872,000 → claude-opus-5-5 1,000,000 → grok-4.7 500,000)의 최솟값으로 역할 `context_tokens` = 500,000, 수위 50% = 250,000이다 (`run.log`의 `role context window` INFO). 그런데 run 6195의 두 compaction note는 `input_before` 155,839와 114,916이다. 트리거는 §17.4-1 (b) `inputChars / 2.4 ≥ 수위`였다.
   - 2.4는 2026-10-06에 잰 `Items 문자 / Input`의 최솟값 근처(관측 최소 2.48)로 정한 고정 환산이다 (§17.1). 이 run의 실제 비율은 약 3.8이었다.
   - 첫 compaction 직전 대화의 `inputChars`는 약 59만 자이고, 그중 16만 자가 codex reasoning item의 `Raw`(대부분 `encrypted_content`)다. 같은 구간 67개 응답의 `Usage.Input`을 (reasoning `Raw` 문자, 그 밖의 문자)로 최소제곱 회귀하면 그 밖의 문자는 2.99자/토큰, reasoning `Raw`는 약 422자/토큰이다 (RMSE 1,289토큰). 암호화된 reasoning은 문자 수만 키우고 입력 토큰은 거의 늘리지 않는다. 그래서 2.4 환산 추정(약 246,500)이 실제(155,839)의 1.6배였다.
   - compaction 계획도 같은 환산으로 low-water 25%(125,000)를 맞추므로 더 많이 지웠다: compaction 직후 첫 응답의 Input은 43,582(gen 1)와 64,601(gen 2. 그 앞 63,721은 delta 응답이다)이다.
   - 같은 일이 계속됐다: 2026-10-10 이후 compaction note 176건 가운데 implement 174건 전부가 실제 Input 250,000 미만이었다 (150,000 미만 90건, 중앙값 149,381). 154개 run에서 일어났고 17개 run은 두 번 이상이다.
   - 엔진은 응답마다 provider가 센 실제 입력 토큰(`Usage.Input`, codex는 스트림 완료 이벤트의 `input_tokens`, `core/codex/stream.go:66`)을 받고, 그 요청에 보낸 Items도 안다. 이 둘이면 이 대화의 실제 문자/토큰 비율을 잴 수 있다.
2. **round 2가 실패한 테스트 이름을 받지 못했다.** gate의 `go test ./cmd/theora ./core/policy` stdout은 98,760바이트였다(events에는 base64로 131,680자). 그중 실패 정보는 4줄(`--- FAIL:` 두 줄과 그 아래 assertion 두 줄)과 `FAIL\tgithub.com/.../cmd/theora` 줄뿐이고 나머지는 테스트가 stdout에 흘린 slog 줄이다. 실패 줄은 출력 끝 쪽(527줄 중 414·415·487·488·525줄)에 있었다.
   - `gate.Text`(`core/gate/text.go`)는 64 KiB에서 **끝을 잘라** round 2 메시지에는 `[truncated 33488 bytes]` 앞의 slog 줄만 남았다. implementer는 실패를 찾으려고 `go test ./cmd/theora ./core/policy -json`을 다시 돌렸다(node 래퍼, 3분 30초).
   - 원문은 gate run의 명령별 `tool_result` events에 있지만 `call_id`가 없어 `read_output`으로 읽을 수 없다.
   - round 메시지에 넣은 것은 대화에 붙어 이후 모든 요청에 다시 실린다. T-541 round 2는 slog 줄 약 67,000자를 그 run의 남은 요청 전부에 실었다.
   - 2026-10-01 이후 실패한 gate run 323건 가운데 출력이 잘린 것은 73건(23%)이고, 그중 12건은 `--- FAIL`·`FAIL\t`·`panic:` 줄이 하나도 남지 않았다 (run result `output` 기준).
   - 엔진은 이미 `{affected}` 명령의 `go test` 출력에서 패키지별 `ok`·`FAIL` 줄을 읽어 진행률을 낸다(`core/gate/gate.go:93-112`).
3. **implementer가 회귀 검사를 테스트 이름으로 골라 두 테스트를 놓쳤다.** round 1은 `console.css`의 `border-radius:10px`·`.btn-danger{border-color:var(--blocked)`를 바꾼 뒤 `go test ./cmd/theora -run TestConsole|TestInbox`만 돌려 "관련 회귀 exit 0"이라고 보고했다. 그 옛 값을 단언하던 `TestSettingsSecondNav`(`console_mockup_test.go`)와 `TestDetailOverviewShowsSlug`(`console_board_test.go`)는 이름이 `TestConsole`로 시작하지 않아 빠졌고 gate에서 실패했다.
4. **implementer가 일괄 치환용 스크립트 파일을 소스 디렉터리에 만들고 지웠다.** round 1은 `cmd/theora/console_token_edit.js`를 다섯 번, round 2는 `cmd/theora/console_gate_check.js`를 한 번 쓰고 `node`로 실행한 뒤 지웠다. 지우기 전에 run이 끊기면 candidate에 섞인다.
   - 하네스 계약(AGENTS.md)은 임시 자료를 `.theora/` 아래에 두라고 한다. 엔진은 이미 run마다 `<project>/.theora/tmp/run-<id>-<role>`를 만들고(`core/engine/run_temp.go:14`) run이 끝나면 지우며(`core/agent/loop.go:39-44`), `run` 명령에 `TMP`·`TEMP`·`TMPDIR`로 그 경로를 준다(`core/agent/tools.go:311-312`). 이 디렉터리는 worktree 밖이다.
   - 그러나 agent 파일 tool은 worktree 기준 경로만 받고 `.theora`를 거부한다(`core/agent/paths.go:54`). 그래서 implementer는 그 임시 디렉터리에 스크립트를 쓸 수 없었고, 쓸 수 있는 곳은 소스 트리뿐이었다.
5. **§7.5 축약(스텁)은 compaction이 생긴 뒤 한 번도 실제로 돌지 않았고, 지금 규칙으로는 돌 수 없다.**
   - 축약은 요청 직전 대화 문자 수가 문자 상한(`context_tokens × 2.4`, §17.1)을 넘으면 가장 오래된 tool 출력부터 `[elided: N bytes of <tool> output; …; read_output "<call_id>"]`로 바꾸는 마지막 방어선이다(`core/agent/loop.go:85`, `elideInput` 521행). compaction(§17.4, 2026-10-07 첫 note) 전에는 유일한 장치였다.
   - 2026-10-07 이후 요청 payload에서 실제 call id(`call_`·`toolu_`·`fc_`)를 담은 스텁은 0건이다. `[elided:` 문자열이 걸린 3개 run(1204·5425·5426)은 implementer가 읽은 테스트 코드 안의 예시 문자열이었다.
   - 계산상으로도 닿지 않는다. 같은 요청 안에서 `compactIfNeeded`(`loop.go:79`)가 `elideInput`(85행)보다 먼저 돈다. compaction은 문자 수가 문자 상한의 절반일 때 이미 걸리고, 남는 양을 low-water로 줄이거나 실패하면 run을 `compaction_failed`로 끝낸다. 작은 창의 모델로 대화를 이어갈 때(§17.46)도 첫 요청 전에 compaction이 먼저 돈다.
   - 창을 실제로 넘긴 요청은 provider가 보고한 context 초과(`ErrContextOverflow`·스트림 `context_length_exceeded`)로 `budget_exhausted`가 된다 (일반 HTTP 400은 지금처럼 `provider_rejected`)(`TestContextOverflowIsBudgetExhausted`). 축약이 없어도 run은 이 경로로 멈춘다.

**결과.**

1. **compaction은 이 대화의 실측으로 판단한다. 고정 환산 2.4를 쓰지 않는다.**
   - **실측.** 응답을 받을 때마다 그 요청에 보낸 Items의 문자 수(`inputChars`, 응답 item을 붙이기 전)와 응답의 `Usage.Input`을 한 쌍(`chars`, `tokens`)으로 기록한다. 둘 다 양수일 때만 유효 실측으로 기록한다. Input이 0이거나 없는 응답은 기존 `r`을 바꾸지 않는다. compaction의 delta 요청·응답은 대화가 아니므로 기록하지 않는다. 비율 `r = chars / tokens`.
   - **다음 요청 추정.** `지금 대화 문자 / r`. `r`이 마지막 실측의 `chars / tokens`이므로 이 값은 "직전 요청의 실제 토큰 + 그 뒤 새로 붙은 문자 / r"과 같다 — 같은 provider로 항목만 덧붙여 온 구간에서는 지난 요청까지가 provider가 센 값 그대로이고 새로 붙은 부분만 이 대화의 비율로 환산된다. compaction 뒤(항목이 지워지고 checkpoint로 바뀜)나 provider 전환 뒤에도 마지막 `r`을 그대로 쓴다. 그때는 다음 유효 실측까지 전체 입력의 추정이 빗나갈 수 있고, 다음 유효 응답이 새 실측으로 바꾼다. `r`의 분모(`Usage.Input`)에는 instructions·tool 정의 토큰도 들어 있어 `r`은 Items만의 비율보다 조금 작고, 추정은 그만큼 크게 나온다.
   - **트리거.** 추정이 역할 `context_tokens`의 50% 이상이면 다음 요청 전에 compaction한다. 지금의 (a) "직전 Input ≥ 50%"는 이 식에 포함된다 (새로 붙은 문자가 0일 때). 유효 실측이 한 번도 없으면(새 run의 첫 요청, 또는 지금까지 Input이 모두 0인 경우) 판정하지 않는다. 첫 요청은 packet과 보호 항목뿐이라 compaction으로 줄일 것이 없다. 이어 가는 run은 아래 이어받기 실측을 쓴다.
   - **계획.** low-water(25%) 판정과 checkpoint 상한(창의 5%)의 문자 환산이 `r`을 쓴다. compaction은 실측이 있을 때만 걸리므로 계획 시점에 `r`이 늘 있다.
   - **이어받기 실측.** events로 대화를 다시 만들 때(`conversationFromEvents`) 마지막 유효(Input 양수) 대화 요청·응답 쌍의 실측(조립한 요청 Items의 문자 수, 응답 `Usage.Input`)을 대화와 함께 돌려준다. 이어 가는 run은 그것을 첫 기준으로 쓴다. `ContinuationFits`(설계 대화 이어가기의 사전 판정)도 그 실측으로 같은 식을 쓴다. 실측이 없는 대화(응답이 하나도 없던 run)는 이어 가기에 맞지 않는다고 보고 새로 시작한다 (지금의 "design turn starts fresh" 경로).
   - **보장하지 않는 것.** 이 추정은 실제 토큰과의 오차 상한을 보장하지 않는다. 새로 붙은 부분의 구성이 지난 대화와 크게 다르거나(예: reasoning 위주 대화에 큰 소스 출력), `inputChars`가 세지 않는 이미지(설계 대화 첨부. 이미지 크기는 `designImagesFit`이 따로 본다)가 붙거나, 이어 가며 provider가 바뀌어 토크나이저가 다르면 빗나갈 수 있다. 같은 provider로 항목만 덧붙인 구간에서는 오차가 새로 붙은 부분에만 생기고, compaction·provider 전환 뒤에는 다음 유효 실측까지 전체에 생길 수 있다. 수위 50%가 보통의 차이를 받는다. 그래도 창을 넘긴 요청은 지금처럼 provider가 보고한 context 초과(`ErrContextOverflow`·스트림 `context_length_exceeded`) → `budget_exhausted`로 끝난다.
   - T-541 run 6195로 따지면: 첫 compaction 시점의 추정은 155,839 + (그 뒤 붙은 tool 출력) / 3.8로, 수위 250,000에 닿지 않아 compaction이 없었을 것이다.
2. **§7.5 축약을 없앤다.** `elideInput`, 그 호출, `Limits.MaxInputChars`(기본 400,000·검증·engine과 designer의 `context_tokens × 12/5` 채움)를 지운다. §17.1의 "역할의 문자 상한"과 환산 2.4도 없어진다 — 역할 창(`context_tokens`)은 compaction 수위와 이어받기 판정에만 쓴다. 설정의 `limits.max_input_chars` 키 거부(옮겨졌다는 설정 오류)는 그대로 둔다. 이미 저장된 대화에 남은 옛 스텁을 checkpoint가 `read_output`으로 되읽는 처리(`checkpoint_fields.go:48`)는 그대로 둔다.
3. **gate 결과는 요약으로 전하고 원문은 늘 `read_output`으로 읽는다.**
   - **요약.** gate 명령마다 한 줄: argv, exit code, stdout·stderr 바이트 수, `read_output "gate-<gate run id>-<n>"`(n은 run result의 `output_event`). 건너뛴 명령(`skipped`)과 gate 앞 오류(runErr, 줄 수 측정 오류)는 지금처럼 그 문장을 싣는다. DESIGN §6대로 첫 실패에서 멈추므로 그 뒤 명령은 줄이 없다.
   - **실패 발췌.** exit code가 0이 아닌 명령에 한해 줄 아래에 발췌를 싣는다. 출력은 stdout 다음 stderr다.
     - `go test` 명령(argv가 `go`, `test`로 시작): 다음 줄만 원래 순서로 뽑는다. (i) `--- FAIL:`로 시작하는 줄(들여쓴 하위 테스트 포함)과 그 바로 뒤에 이어지는 4칸 이상 들여쓴 줄, (ii) `FAIL` 단독 줄과 `FAIL` + 공백으로 시작하는 줄, (iii) `panic:`으로 시작하는 줄부터 그 뒤 두 번째 빈 줄 앞까지(테스트 시간 초과의 `running tests:` 목록과 첫 goroutine 스택이 여기에 든다), (iv) `# `로 시작하는 패키지 머리 줄과 `<파일>.go:<줄>:` 형식의 컴파일 오류 줄, `[build failed]`를 담은 줄. 뽑은 줄이 없으면 아래 꼬리 규칙을 쓴다.
     - 그 밖의 명령: 출력이 상한 안이면 전부, 넘으면 끝에서부터 상한만큼(UTF-8 경계, 줄 경계를 지키지 않는다. structurecheck 보고서는 한 줄 JSON이다)과 표시문.
     - 발췌는 명령당 표시문과 줄바꿈을 포함해 16 KiB 이하다. 두 규칙 모두 표시문 한 줄의 자리를 먼저 빼고 남은 자리를 쓴다: `go test`에서 뽑은 줄은 앞에서부터 줄 단위로 들어가는 만큼 싣고(줄을 자르지 않는다. 한 줄이 남은 자리보다 길면 그 줄부터 생략), 그 밖의 명령은 남은 바이트만큼 끝부분을 싣는다. 표시문은 앞의 경우 `[N more lines; read_output "gate-<run>-<n>"]`, 뒤의 경우 `[first N bytes omitted; read_output "gate-<run>-<n>"]`다. 근거(2026-10-01 이후 실패 gate의 명령별 원문, 이 규칙으로 뽑은 크기): 실패한 `go test` 274건 모두 뽑힌 줄이 있었고(빈 발췌 0건), 뽑은 크기는 중앙값 523바이트·p90 7,785·p99 67,821·최대 568,200바이트다. 16 KiB 안에 다 들어가는 것은 263건(96.0%), 8 KiB는 90.1%, 32 KiB는 98.5%다. 그 밖의 실패 명령은 `go vet` 4건(최대 1,592바이트)·`go build`·`cmd/affected` 각 1건(200바이트 미만)과 structurecheck 6건(49~211 KB, 한 줄 JSON)이다.
   - 요약이 round 메시지, 다음 attempt packet(`attemptNotice`), 병합 tree round(`merge_continue`), reviewer packet의 gate 요약(`stages.go:564`), run result `output`에 모두 들어간다. 64 KiB 위치 자르기(`gate.Text`)는 없어진다 — 요약은 명령 수와 발췌 상한으로 이미 묶인다.
   - **원문 읽기.** `read_output`이 정확히 `gate-<숫자>-<숫자>` 형식의 id를 받으면 출력 디렉터리 파일을 보지 않고 엔진 콜백으로 보낸다. 엔진은 그 run이 같은 Task의 run이고 그 run의 n번째 `tool_result`가 gate 명령 결과(`Argv` 필드가 있음)인지 확인한 뒤 `Stdout`(줄바꿈)`Stderr`를 디코드해 `read_file`처럼 줄 번호를 붙여 돌려준다 (`offset`·`limit`도 같다). 캡처 때 잘렸으면(`StdoutTruncated`·`StderrTruncated`) 첫 줄에 그 사실을 적는다. `read_output`의 줄 번호는 원문 줄이되, tool 결과 상한(64 KiB, `toolOutputLimit`)에 머리와 함께 들어가지 않는 긴 줄은 들어가는 크기의 조각으로 나눠(UTF-8 경계) 조각마다 한 줄로 센다. 그래서 211 KB 한 줄 JSON도 `offset`을 넘기며 끝까지 읽힌다. 이 규칙은 run 출력 파일의 `read_output`에도 같다. 다른 Task의 run, gate 결과가 아닌 event, 범위 밖 n은 지금의 모르는 id와 같은 tool 오류다. events에서 읽으므로 새 attempt로 넘어가 출력 디렉터리가 지워져도 읽힌다. implementer와 reviewer 모두 읽을 수 있다. 실제 call id(`call_`·`toolu_`·`fc_`로 시작)는 이 형식이 아니라 기존 조회가 그대로다.
   - 사람이 돌리는 `theora gate`(`cmd/theora/gate.go:64`, 명령별 원문 직접 출력)와 콘솔 로그 상세(`console_log_detail.go:118`, events 원문)는 바뀌지 않는다.
4. **implementer가 run 임시 디렉터리를 `{tmp}`로 쓴다.**
   - implementer의 `read_file`·`list_dir`·`write_file`·`edit_file`·`delete_file`은 정확히 `{tmp}`이거나 `{tmp}/`로 시작하는 경로를 그 run의 `TempDir` 기준으로 푼다. `{tmp}/` 뒤의 상대 경로는 worktree 경로와 같은 문법 검사(절대 경로·`..`·`:` 거부)를 받고, `os.Root(TempDir)`로 열어 링크로 그 밖에 나갈 수 없다. `{tmp}x`·`{TMP}/a`처럼 정확히 맞지 않는 경로는 worktree 경로로 보고 지금 규칙대로 처리된다. `TempDir`이 없으면 `{tmp}` 경로는 tool 오류다. 다른 역할은 `{tmp}` 경로를 쓸 수 없다 (tool 오류. curator는 지금처럼 `submit_digest` 밖의 tool이 없다). `search`는 바꾸지 않는다.
   - `run`의 argv에서 정확히 `{tmp}`이거나 `{tmp}/`로 시작하는 인자는 `run_allow` 검사가 끝난 뒤 그 앞부분을 `TempDir`의 절대 경로로 바꿔 실행한다 (gate의 `{affected}`와 같은 자리 표시). events의 tool_call에는 `{tmp}` 그대로 남는다.
   - `{tmp}` 쓰기는 worktree 쓰기가 아니므로 범위 감시(`# Direction check`의 `allowed`·`test_deleted`) 대상이 아니다.
   - 디렉터리 수명은 지금 그대로다: run 시작 때 만들고 run이 끝나면 엔진이 지운다. worktree에는 아무것도 남지 않으므로 후보·gate·변경 목록에 섞일 수 없다. 다음 round·이어 가는 run은 새 run이라 새 `{tmp}`를 받는다.
   - 계약 문장(결과 6의 Task가 넣는다): 일괄 편집 스크립트 같은 실행용 임시 파일은 `{tmp}/`에만 만들고 소스 트리에 만들지 않는다. 다 쓰면 지운다 (run이 끝나면 엔진이 지우는 것은 안전장치다).
5. **implementer 계약이 회귀 검사를 값으로 찾게 한다.** 테스트 실행 문단에 다음 뜻의 문장을 넣는다: 기존 테스트가 단언하는 값(문자열·CSS·메시지·상수)을 바꿨으면 바꾸기 전 값을 테스트 파일(`*_test.go`와 테스트가 실행하는 `.mjs`·`.js`)에서 검색해 그 테스트를 고치고 돌린다. 테스트 이름 접두로만 고르지 않는다.
6. **역할 문서는 G-196 role-contracts-trim 뒤에 고친다.** G-196은 역할 계약을 역할의 일과 그 역할의 tool만 담게 다시 짠다: 공용 tool 규칙은 `roles/tools.md`로, Theora 전용 규칙은 `roles/<role>/theora.md`로 옮기고 `toolInstructions`를 없애며(Task 5 `contract-move`), skill의 계약 되풀이 문장을 지운다(Task 6 `skill-steps`). 이 Goal의 역할 문서 변경(결과 4의 계약 문장과 tool 규칙의 `{tmp}` 한 줄, 결과 5의 문장, `gate-failure` skill의 gate 요약·`read_output` 안내)은 모두 마지막 Task 하나에 모으고, 그 Task는 G-196의 `contract-wording`에 cross-goal dep을 건다. 길이 상한은 G-196이 정한 규칙을 따른다 (G-196 §0-8이 이 두 규칙의 자리와 약 400자의 여유를 남겼다).

**하지 않는 것.**
- `tools.run_allow`의 `["node"]`·`["go"]`는 그대로 둔다. `go run`·`node`는 임의 실행이 가능해 접두 목록은 sandbox가 아니며, `node`만 빼도 `go run`으로 같은 일을 할 수 있다. 격리는 attempt worktree와 엔진이 하는 병합이 맡는다.
- reasoning item을 `inputChars`에서 빼지 않는다. 실측 비율이 provider와 무관하게 구성을 반영한다.
- 요청 전에 토큰을 세는 provider API(count tokens)는 쓰지 않는다. 요청마다 호출이 하나 늘고 provider마다 다르며, 지난 요청까지의 실측으로 충분하다.
- cmd/theora 테스트가 stdout에 남기는 slog 줄은 이 Goal에서 줄이지 않는다. 발췌가 실패 줄만 뽑는다.
- 기존 상한인 gate 캡처 stream당 1 MiB(§6)와 tool 결과 64 KiB(§7.4)는 바꾸지 않는다. 원문 읽기는 이 상한 안에서 긴 줄 조각으로 끝까지 읽힌다.
- `go test` 밖의 도구별 발췌 규칙은 만들지 않는다. 상한 안 전부 또는 끝부분과 `read_output`으로 둔다.

## 1. 부족한 것

- 1-1. compaction 트리거 (b)·계획·checkpoint 상한이 고정 환산 2.4를 써, 암호화된 reasoning이 쌓인 run에서 실제 입력의 절반 남짓에서 compaction하고 low-water보다 훨씬 많이 지운다. 이어 가는 대화에는 실측이 넘어가지 않는다.
- 1-2. 닿지 않는 §7.5 축약과 그 문자 상한(`MaxInputChars`)이 코드·설정 채움·테스트·DESIGN에 남아 있다.
- 1-3. DESIGN §7.5·§17.1·§17.4·§17.15·§17.46·§1.2 표와 TASKS.md가 "환산 2.4"와 "문자 상한의 스텁은 마지막 방어선"을 적는다.
- 2-1. gate 출력을 64 KiB에서 끝을 잘라 round 메시지에 통째로 싣는다. 실패 줄이 빠지고 slog 잡음이 대화에 남는다.
- 2-2. gate 원문 events에 `call_id`가 없어 implementer·reviewer가 원문을 `read_output`으로 읽을 수 없다.
- 2-3. DESIGN §4(`04-execution.md` 73행)·§7.3 `read_output` 행과 implementer `gate-failure` skill이 64 KiB 출력과 끝 자르기를 전제한다.
- 3-1. 엔진이 run마다 만드는 임시 디렉터리에 agent 파일 tool이 닿지 못해, implementer가 임시 파일을 소스 트리에 만든다.
- 3-2. implementer 계약에 "바꾼 값으로 테스트를 찾는다"·"임시 파일은 `{tmp}/`에 만들고 지운다"가 없다.

## 2. Task

### measured-ratio — compaction이 이 대화의 실측으로 판단하고 축약을 없앤다

읽을 것: 본 설계 §0·§1(결과 1·2), DESIGN §7.5(`docs/core/design/07-agent.md` 90-95행), §17.4(`docs/core/design/17-04-compaction.md` 3·16·21·29·31·51·57행), §17.1(`docs/core/design/17-01-input-cap.md` 5·8·15행), §17.15(`17-15-model-chain.md` 30행), §17.46(`17-46-live-settings.md` 11행), §1.2 표(`01-scope.md` 18행), DESIGN §3, `core/agent/compaction.go`·`compaction_run.go`·`checkpoint.go`(272행)·`loop.go`(79-90행, 응답 처리 215-240행, 170-190행 기본값·검증, 521-546행 `elideInput`)·`types.go`(`Limits`·`Conversation`), `core/engine/conversation_events.go`·`designer_continue.go`(75행)·`stages.go`(110행)·`designer.go`(117행).

구현:
- loop 상태에 마지막 실측 비율 `r`(없음 가능)을 두고 결과 1대로 갱신한다. `needsCompaction`은 결과 1의 추정 하나로 판정한다. `planCompaction`·`compactionFits`·checkpoint 상한이 `r`을 받는다. `compactionCharsPerToken`(2.4) 상수를 지운다.
- `agent.Conversation`에 이어받기 실측 비율을 두고 `conversationFromEvents`가 마지막 대화 요청·응답 쌍(요청의 instructions가 `CheckpointInstructions`가 아닌 것)에서 채운다. loop는 `Prior`의 실측을 첫 기준으로 쓴다. `ContinuationFits`는 그 실측을 인자로 받아 같은 식을 쓰고, 실측이 없으면 false다.
- compaction note에 쓴 비율을 `chars_per_token`(소수 둘째 자리)으로 더한다.
- `elideInput`·`toolLocator`(다른 호출자가 없으면)와 loop의 호출, `Limits.MaxInputChars` 필드·기본값·검증, `stages.go`·`designer.go`의 채움을 지운다(결과 2). 축약만 검사하는 테스트(`elision_test.go`의 `TestElisionStubKeepsHead`, `core/agent/context_test.go`의 축약 경우, `limits_test.go`의 `elideInput` 경우)는 지우고, 같은 파일의 다른 테스트(`TestItemsAppendOnlyUntilCompaction` 등)와 `MaxInputChars`를 설정만 하는 테스트(`compaction_run_test.go`, `image_test.go`, `request_emit_test.go`, `core/engine/context_test.go`, `designer_attach_test.go`)는 그 설정·단언만 빼고 남긴다. `checkpoint_fields.go`의 옛 스텁 되읽기는 둔다.
- DESIGN을 고친다: §7.5는 compaction 문단을 결과 1로 바꾸고 둘째 문단(축약)을 "창을 넘긴 요청은 provider가 보고한 context 초과(`ErrContextOverflow`·스트림 `context_length_exceeded`) → `budget_exhausted`"로 바꾼다. §17.4는 1(트리거)·2(계획 환산)·3(1단계 스텁 절)·4의 스텁 언급·측정 목록·완료 조건의 `TestElisionStubKeepsHead`를 맞추고 0절 관측 요약(176건·회귀 결과·스텁 0건)을 더한다. §17.1은 문자 상한·환산 2.4 문장(5·8행)과 완료 조건(15행)의 축약 요구를 지우고 창이 compaction 수위·이어받기 판정에 쓰인다고 고친다. §17.15 30행과 §17.46 11행의 문자 상한·§7.5 축약 문장을 compaction(이어받기 실측과 `ContinuationFits`)과 창 초과 시 `budget_exhausted`로 고친다. §1.2 표 18행의 "문자 하드캡의 스텁은 마지막 방어선"을 지운다. `docs/core/TASKS.md` 527행 근처의 축약 요구도 새 동작으로 고친다. 과거 Goal JSON(`docs/core/goals/p2-compaction.json`·`p2-input-cap.json` 등)은 등록 당시 기록이라 고치지 않는다 — 그 파일을 파싱하는 테스트가 축약 존재를 단언하면 그 단언만 고치고 submit summary에 적는다.
- 생산 변경 예상: 추가 약 50~70줄, 삭제 약 60줄. 전체 검사는 gate가 한다. implementer는 `go test ./core/agent -count=1`과 `go test ./core/engine -run '<바꾼 테스트 이름>' -count=1`만 돌린다.

완료 조건 테스트:
- `TestCompactionUsesMeasuredInput` (`core/agent/compaction_run_test.go`): 창 500,000. fake provider가 각 응답의 Input을 요청 문자 / 4로 보고한다. (1) 첫 요청 전에는 판정하지 않는다, (2) 문자 / 2.4로는 수위를 넘지만 실측 기준으로는 넘지 않는 대화가 compaction 없이 진행한다, (3) 직전 Input이 수위 바로 아래이고 새로 붙은 tool 출력의 문자 / 4가 남은 자리를 넘으면 그 요청 전에 정확히 한 번 compaction하고 note의 `chars_per_token`이 4.00이다, (4) 직전 Input이 수위 이상이면 새로 붙은 것이 없어도 compaction한다 (지금의 (a)), (5) `r` = 4를 잰 뒤 Input 0인 응답이 와도 `r`은 4로 남아 다음 판정에 쓰인다.
- `TestCompactionPlanUsesMeasuredRatio`: 같은 items·window에서 비율 4의 계획은 비율 2.4의 계획보다 적게 지우고, 남은 것의 `chars / 4 + checkpoint 상한`이 low-water 이하다. checkpoint 상한의 문자 수가 `window × 5% × 4`다. `TestPlanCompactionIsPure`는 그대로 통과한다.
- `TestContinuationUsesPriorMeasure`: events에서 만든 대화가 마지막 유효 대화 요청·응답의 비율을 담고 delta 쌍과 Input 0인 쌍은 건너뛴다. 이어 가는 run의 첫 요청 판정이 그 실측을 기준으로 한다. `ContinuationFits`는 실측이 있으면 같은 식으로, 없으면 false다.
- `TestCompactionTriggersAtHalfWindow`는 새 판정에 맞춘다: 실측이 있는 상태에서 직전 Input 50% 이상 또는 추정 50% 이상이면 다음 요청 전 1회, 재arm 없음.
- `TestNoElisionBeforeRequest`: compaction 수위 아래에서 tool 결과가 커도 요청 Items의 `function_call_output`이 원문 그대로다 (`[elided:`가 없다).
- `TestContextOverflowIsBudgetExhausted`는 그대로 통과한다.

변경 허용 경로:
- `core/agent/` (`compaction*.go`, `checkpoint.go`, `loop.go`, `types.go`, 위에 적은 테스트 파일)
- `core/engine/conversation_events.go`
- `core/engine/conversation_events_test.go`
- `core/engine/designer_continue.go`
- `core/engine/stages.go`
- `core/engine/designer.go`
- `core/engine/context_test.go`
- `core/engine/designer_attach_test.go`
- `docs/core/design/01-scope.md`
- `docs/core/design/07-agent.md`
- `docs/core/design/17-01-input-cap.md`
- `docs/core/design/17-04-compaction.md`
- `docs/core/design/17-15-model-chain.md`
- `docs/core/design/17-46-live-settings.md`
- `docs/core/TASKS.md`

touches: `core/agent/compaction.go`, `core/agent/compaction_run.go`, `core/agent/loop.go`, `core/agent/compaction_run_test.go`, `core/engine/conversation_events.go`, `docs/core/design/17-04-compaction.md`. deps: 없음.

brief — 왜: 고정 환산 2.4가 암호화된 reasoning이 쌓인 대화의 입력을 1.6배로 잡아, 구현 run이 실제 입력의 30% 안팎에서 compaction하고 필요보다 많이 지운다. 마지막 방어선인 축약은 compaction 뒤로 한 번도 돌지 않았고 계산상 닿지 않는다. 무엇을: compaction 판단·계획을 이 대화의 실측(보낸 글자와 provider가 센 토큰)으로 하고, 이어 가는 대화에도 실측을 넘기며, 축약과 문자 상한을 없앤다. 어떻게: 응답마다 (요청 문자, Input)을 기록해 "직전 실측 + 새로 붙은 문자 / 실측 비율"로 추정하고, events에서 대화를 만들 때 실측을 함께 돌려주며, `elideInput`·`MaxInputChars`·2.4와 그 테스트·DESIGN 문장을 지운다.

### gate-summary — gate 결과를 명령별 요약과 실패 발췌로 전하고 원문을 `read_output`으로 읽게 한다

읽을 것: 본 설계 §0·§1(결과 3), DESIGN §6(첫 실패에서 멈춤), DESIGN §4의 gate 출력 문단(`docs/core/design/04-execution.md` 73행), §7.3 tool 표의 `read_output` 행(`docs/core/design/07-agent.md` 59행), DESIGN §3, `core/gate/gate.go`(`Report`·`CommandResult`, 93-112행 go test 줄 읽기)·`text.go`·`text_test.go`, `core/engine/stages.go`(`checkedGate` 339-400행, `agentSpec`의 `ReadOutput` 115행), `line_error.go`, `reset.go` 200-210행, `inherit.go`(`attemptNotice`·`clipRunes`), `merge_continue.go`, `merge_gate.go`, `restart.go`·`restart_runs.go`(gate 출력 복원), `core/store/events.go`(`ToolOutput`·`TaskEvent`), `core/agent/tools.go`(`readOutputTool`).

구현:
- `core/gate`에 `Report`(와 run id, 건너뛴 패키지 문장, runErr)를 받아 결과 3의 요약 문자열을 만드는 순수 함수를 둔다. go test 줄 뽑기는 같은 패키지의 기존 줄 읽기와 나란히 둔다. `checkedGate`·`line_error.go`가 `gate.Text` 대신 이 요약을 `a.gateOutput`·run result `output`에 쓴다. `gate.Text`는 다른 쓰임이 없으면 지운다. `reset.go`의 이전 attempt gate 출력 재포장과 `attemptNotice`의 `clipRunes`도 요약을 그대로 쓰도록 고친다 (요약은 이미 묶여 있다. 옛 바이너리의 64 KiB 출력도 64 KiB 이하다).
- `readOutputTool`은 정확히 `gate-<숫자>-<숫자>`인 id를 출력 디렉터리 파일보다 먼저 콜백으로 보낸다. `read_output`의 줄 번호 매김이 결과 3의 긴 줄 조각 규칙을 따른다 (`read_file`은 바꾸지 않는다). 엔진의 `ReadOutput` 콜백이 그 id를 store의 새 조회로 보낸다: run이 같은 Task의 run이고 그 run의 tool_result를 seq 순으로 셀 때 n번째가 `Argv`를 가진 gate 결과인지 확인한 뒤 `Stdout`·`Stderr`(JSON의 base64 `[]byte`)를 디코드해 돌려준다. 잘림 표시는 결과 3대로다.
- DESIGN §4 73행을 결과 3으로 고친다(64 KiB 끝 자르기 → 요약·발췌·`read_output` id). §7.3의 `read_output` 행에 gate id를 적는다.
- 생산 변경 예상 약 80~120줄(뽑기 규칙 포함). 전체 검사는 gate가 한다. implementer는 `go test ./core/gate ./core/store -count=1`과 `go test ./core/engine -run '<바꾼 테스트 이름>' -count=1`만 돌린다.

완료 조건 테스트:
- `TestGateSummaryGoTestFailures` (`core/gate`): T-541 모양의 fixture(slog JSON 줄 사이에 `--- FAIL:` 블록 둘과 그 들여쓴 assertion 줄, 끝에 `FAIL`·`FAIL\t<pkg>\t<time>`·`ok  \t<pkg>`)에서 요약의 발췌가 정확히 그 FAIL 블록 4줄과 `FAIL` 줄들이고, slog 줄과 `ok` 줄은 없으며, 명령 줄에 `read_output "gate-<run>-<n>"`과 바이트 수가 있다.
- `TestGateSummaryPanicAndBuild`: `panic: test timed out after 25m0s`, `running tests:` 목록, 빈 줄, 첫 goroutine 스택, 빈 줄, 두 번째 goroutine 스택이 있는 출력에서 panic 줄부터 첫 goroutine 스택까지만, 빌드 실패(`# pkg`, `a.go:3:5: undefined: x`, `FAIL\tpkg [build failed]`)에서 세 줄이 뽑힌다.
- `TestGateSummaryCaps`: (1) `go test` 경계 fixture(표시문 자리를 빼면 정확히 들어가는 FAIL 블록 줄들 + 그 뒤 생략될 줄 다섯 개, 그리고 남은 자리보다 긴 한 줄)에서 발췌가 표시문 포함 16 KiB 이하이고 줄 단위로 끊기며 `[N more lines; …]`의 N이 생략한 줄 수와 같다. (2) go test가 아닌 명령은 상한 안이면 전부, 넘으면(20 KiB 한 줄 JSON fixture) 끝부분과 `[first N bytes omitted; …]`이고 표시문 포함 16 KiB 이하이며 N이 생략한 바이트 수와 같다. (3) 통과한 명령은 발췌가 없다.
- `TestReadOutputGateResult` (`core/engine` 또는 `core/store`): 실패 gate 뒤 같은 Task의 implement run에서 `read_output("gate-<run>-<n>")`이 원문 끝의 `--- FAIL:` 줄을 포함한 전체 출력을 줄 번호와 함께 돌려주고 `offset`·`limit`가 동작한다. 다른 Task의 run, gate 결과가 아닌 tool_result, 범위 밖 n은 tool 오류다. 새 attempt(이전 출력 디렉터리 삭제 뒤)에서도 읽힌다. 출력 디렉터리에 `gate-<run>-<n>.txt` 이름의 파일이 있어도 그 파일이 아니라 gate 원문을 돌려준다. 200 KiB 한 줄 원문을 `executeTool`의 최종 상한을 거쳐 `offset`을 늘리며 읽으면 모든 바이트가 빠짐없이 한 번씩 나온다.
- 기존 `core/engine`의 gate 출력 단언(`gate_feedback_test.go`, `history_test.go`, `inherit_test.go` 등)은 요약 형식에 맞춘다. 실패 원인을 implementer에게 전한다는 단언은 유지한다.

변경 허용 경로:
- `core/gate/`
- `core/engine/stages.go`
- `core/engine/line_error.go`
- `core/engine/reset.go`
- `core/engine/inherit.go`
- `core/engine/merge_continue.go`
- `core/engine/merge_gate.go`
- `core/engine/restart.go`
- `core/engine/restart_runs.go`
- `core/engine/` 의 `_test.go` 중 gate 출력을 단언하는 것과 새 `gate_summary_test.go`
- `core/store/events.go`
- `core/store/events_test.go`
- `core/agent/tools.go`
- `core/agent/schema.go`
- `core/agent/feedback_tools_test.go` (또는 `read_output` 테스트가 있는 파일)
- `docs/core/design/04-execution.md`
- `docs/core/design/07-agent.md`

touches: `core/gate/gate.go`, `core/gate/text.go`, `core/engine/stages.go`, `core/engine/inherit.go`, `core/store/events.go`, `docs/core/design/04-execution.md`. deps: 없음.

brief — 왜: gate 출력을 64 KiB에서 끝을 잘라 통째로 실어, `--- FAIL:` 줄이 빠지고(실패 gate의 23%가 잘리고 그중 12건은 실패 줄이 하나도 없음) slog 잡음이 대화에 남으며, 원문을 읽을 길이 없어 implementer가 전체 테스트를 다시 돌렸다. 무엇을: gate 결과를 명령별 한 줄(+`read_output` id)과 실패 발췌로 전하고, 원문은 events에서 `read_output`으로 읽게 한다. 어떻게: `core/gate`에 요약·go test 실패 줄 뽑기를 두고 `checkedGate`가 그것을 쓰며, `read_output`이 `gate-<run>-<n>`을 같은 Task의 gate tool_result로 풀고, DESIGN §4·§7.3을 맞춘다.

### run-tmp — implementer가 run 임시 디렉터리를 `{tmp}`로 쓴다

읽을 것: 본 설계 §0·§1(결과 4), AGENTS.md(로컬 임시 자료는 `.theora/` 아래), DESIGN §7.3 tool 표와 경로 규칙(`docs/core/design/07-agent.md` 55-70행), DESIGN §3, `core/engine/run_temp.go`, `core/agent/loop.go` 36-50행(`TempDir` 수명), `core/agent/paths.go`, `core/agent/tools.go`(`fileTool`·`toolAvailable`·`run`의 `argvAllowed`·`TempDir` env 300-320행), `core/agent/rules.go`(쓰기 감시가 불리는 곳), `core/agent/schema.go`(tool 설명), `core/gate/gate.go`의 `expandAffected`(자리 표시 선례).

구현:
- 파일 tool이 경로를 풀 때 implementer이고 경로가 정확히 `{tmp}`이거나 `{tmp}/`로 시작하면 결과 4대로 `spec.TempDir` 기준으로 푼다. 나머지 문법 검사는 worktree 경로와 같은 함수를 쓰고, 열기는 `os.Root(TempDir)`로 한다.
- `run`이 `argvAllowed` 검사 뒤 결과 4대로 `{tmp}` 인자를 바꾼다.
- `{tmp}` 쓰기는 worktree 쓰기 감시(`rules.go`의 before/after)를 거치지 않는다.
- `schema.go`의 파일 tool·`run` 설명에 `{tmp}` 한 구절을 더한다 (implementer만). DESIGN §7.3의 tool 표·경로 규칙에 `{tmp}`를 적는다.
- 생산 변경 예상 약 30~50줄. 전체 검사는 gate가 한다. implementer는 `go test ./core/agent -count=1`만 돌린다.

완료 조건 테스트:
- `TestRunTempPaths` (`core/agent`): implementer의 `write_file("{tmp}/a/b.js")`가 `TempDir/a/b.js`를 만들고 worktree에는 아무 파일도 생기지 않는다(`git status` 비어 있음). `read_file`·`edit_file`·`delete_file`·`list_dir("{tmp}")`·`list_dir("{tmp}/a")`가 같은 파일·디렉터리에 동작한다. `{tmp}/../x`, `{tmp}/C:/x`, 그리고 `{tmp}/link`가 `TempDir` 밖을 가리키는 링크일 때의 `{tmp}/link/a`는 거부된다 (Windows에서 `os.Symlink`가 권한으로 실패하면 junction으로 만드는 DESIGN §7.3 53행의 방식). `{tmp}x/a`는 worktree 경로로 처리된다. `TempDir`이 빈 spec과 reviewer의 `read_file("{tmp}/a/b.js")`는 tool 오류다.
- `TestRunTempArgv`: `run(["go","run","{tmp}/main.go"])`가 `{tmp}`에 쓴 프로그램을 실행해 그 출력을 돌려주고, events의 tool_call argv에는 `{tmp}/main.go`가 남는다. `run_allow` 밖 명령은 `{tmp}`가 있어도 지금처럼 거부된다.
- `TestRunTempNoDirectionCheck`: `{tmp}/a.js` 쓰기는 `# Direction check`를 내지 않고, 같은 run에서 허용 경로 밖 worktree `src/x.go` 쓰기는 지금처럼 `allowed` 알림을 낸다.
- run이 끝난 뒤 `TempDir`이 없다는 기존 단언은 그대로 통과한다.

변경 허용 경로:
- `core/agent/paths.go`
- `core/agent/tools.go`
- `core/agent/rules.go`
- `core/agent/schema.go`
- `core/agent/run_temp_test.go` (새 파일)
- `core/agent/feedback_tools_test.go`
- `docs/core/design/07-agent.md`

touches: `core/agent/paths.go`, `core/agent/tools.go`, `core/agent/run_temp_test.go`. deps: 없음.

brief — 왜: 하네스 계약은 임시 자료를 `.theora/` 아래에 두라고 하고 엔진도 run마다 그런 임시 디렉터리를 만드는데, agent 파일 tool이 거기에 닿지 못해 implementer가 일괄 치환 스크립트를 소스 디렉터리에 만들고 지웠다. 무엇을: implementer가 `{tmp}` 경로로 run 임시 디렉터리에 파일을 쓰고 읽고 실행한다. worktree에는 아무것도 남지 않는다. 어떻게: 파일 tool이 implementer의 `{tmp}` 경로를 `TempDir` 기준 `os.Root`로 풀고, `run`이 허용 검사 뒤 `{tmp}` 인자를 절대 경로로 바꾸며, 그 쓰기는 worktree 범위 감시에서 뺀다.

### role-texts — implementer 계약·tool 규칙·gate-failure skill에 이 Goal의 규칙을 적는다

읽을 것: 본 설계 §0·§1(결과 4·5·6), G-196 role-contracts-trim 설계(`docs/design/role-contracts-trim.md`, 특히 §0-8과 길이 규칙), DESIGN §12의 역할 계약 규칙(`docs/core/design/12-roles.md`), G-196 뒤의 `roles/implementer/agent.md`·`roles/tools.md`(또는 G-196이 정한 implementer tool 규칙 파일)·`roles/implementer/skills/gate-failure.md`, `core/agent/packet_test.go`의 `TestRoleContractsLengthAndContent`, G-196의 계약 대응표 테스트(`core/agent/contract_map_test.go`·`core/agent/testdata/role-contract-map.json`).

구현:
- implementer 계약의 테스트 실행 문단에 결과 5의 문장을, 같은 절에 결과 4의 계약 문장(`{tmp}/`에만 만들고 다 쓰면 지운다)을 영어로 넣는다. G-196 §0-8이 정한 자리를 따른다.
- 공용 tool 규칙 파일의 경로 규칙에 "implementer만 `{tmp}/` 경로로 run 임시 디렉터리를 쓸 수 있다"는 한 줄을 넣는다.
- `gate-failure` skill의 gate 출력 읽기 단계를 바꾼다: 먼저 round 메시지의 명령별 요약과 실패 발췌를 보고, 더 필요하면 `read_output "gate-<run>-<n>"`으로 원문을 읽는다. 전체 테스트를 다시 돌리지 않는다는 지시는 G-196 뒤의 문장 그대로 둔다.
- 다른 문장은 바꾸지 않는다. 새 규칙 두 개와 `{tmp}` 한 줄은 계약 내용 테스트(`TestRoleContractsLengthAndContent`의 구절 목록)로 검사한다. G-196 대응표(`role-contract-map.json`)의 `old`·`base`는 고정 hash 대상이므로 건드리지 않고, 기존 문장을 바꾼 항목(`gate-failure` skill의 읽기 단계)만 `new`·`where`를 갱신한다. 길이는 G-196이 정한 상한을 따르고, 넘으면 문장을 줄이지 말고 ask_user로 알린다.
- 생산 코드 변경은 없다. 전체 검사는 gate가 한다. implementer는 `go test ./core/agent -run '^(TestRoleContractsLengthAndContent|TestRoleContractMap)$' -count=1`만 돌린다.

완료 조건: `TestRoleContractsLengthAndContent`·`TestRoleContractMap`이 새 구절로 통과한다. diff는 위 세 파일의 추가·한 단계 교체와 테스트 구절뿐이다.

변경 허용 경로:
- `roles/implementer/agent.md`
- `roles/tools.md`
- `roles/implementer/tools.md`
- `roles/implementer/skills/gate-failure.md`
- `core/agent/packet_test.go`
- `core/agent/contract_map_test.go`
- `core/agent/testdata/role-contract-map.json`

touches: `roles/implementer/agent.md`, `roles/implementer/skills/gate-failure.md`, `core/agent/packet_test.go`. deps: `run-tmp`, `gate-summary`, `role-contracts-trim/contract-wording` (cross-goal dep, §17.47). deps만으로는 부족하다: 빌드 중에도 새 Task가 시작될 수 있어(`core/engine/scheduler.go:55`) 옛 바이너리가 새 문서를 읽을 수 있다. 그래서 이 Task는 자동시작에서 빼고, 운영자가 `theora status`의 엔진 줄로 실행 중 바이너리가 `run-tmp`·`gate-summary` 병합 commit을 포함함을 확인한 뒤 시작한다 (G-196 `contract-move`와 같은 절차).

brief — 왜: implementer가 회귀 검사를 테스트 이름 접두로 골라 바꾼 값을 단언하던 두 테스트를 놓쳤고, 임시 스크립트를 소스 디렉터리에 만들었다. gate 요약과 `{tmp}`가 생기면 skill과 tool 규칙도 그에 맞아야 한다. 무엇을: 계약에 "바꾼 값으로 테스트를 찾는다"·"임시 파일은 `{tmp}/`에 만들고 다 쓰면 지운다"를, tool 규칙에 `{tmp}` 한 줄을, gate-failure skill에 요약·`read_output` 읽기 순서를 넣는다. 어떻게: G-196이 다시 짠 역할 문서 위에 그 자리만 고치고 계약 내용 테스트·대응표를 맞춘다.

## 3. 설계 리뷰 네 질문

1. 엔진 밖 행위자: 바뀌는 것은 run 안의 추정, gate 결과 전달, 파일 tool의 `{tmp}` 경로, 역할 문서다. provider가 Input을 보고하지 않거나 0이면 그 응답은 실측을 바꾸지 않는다 (유효 실측이 한 번도 없으면 판정하지 않는다). 창을 넘기면 provider가 보고한 context 초과(`ErrContextOverflow`·스트림 `context_length_exceeded`) → `budget_exhausted`다. 사람이 돌리는 `theora gate`와 콘솔 로그 상세는 원문 그대로다. `{tmp}`는 엔진이 이미 만들고 지우는 run 디렉터리라 사람 쪽 파일에 닿지 않는다.
2. 엔진 자기 수정: `core/agent`·`core/gate`·`core/engine`·`core/store` 변경은 병합 뒤 재빌드되는 엔진 경로다. 각 Task는 단독으로 엔진이 동작하는 상태로 끝난다: measured-ratio는 판정식 교체와 닿지 않는 경로 삭제다. gate-summary는 전달 형식 변경과 읽기 경로 추가다. run-tmp는 경로 하나와 argv 자리 표시다. role-texts는 run-tmp·gate-summary의 병합과 그것을 담은 바이너리 확인 뒤에 시작해 문서가 아직 없는 기능을 가리키지 않는다. 진행 중 run은 옛 바이너리로 끝나고 재빌드 뒤 새 run부터 적용된다. 옛 바이너리가 만든 run result `output`(64 KiB 잘린 출력)은 새 바이너리의 이전 attempt packet에도 그대로 실린다 (64 KiB 이하라 묶여 있다). 옛 대화를 이어 갈 때는 `conversationFromEvents`가 옛 events에서도 실측을 만든다 (요청·응답 events 형식은 바뀌지 않았다).
3. 전환: DB·설정 형식을 바꾸지 않는다. compaction note에 `chars_per_token` 키가 더해지고 run result `output`의 형식이 요약으로 바뀐다. 콘솔이 `output`을 원문처럼 보여 주는 곳이 있으면 implementer가 검색해 요약이 그대로 읽히는지 확인한다. 이미 저장된 대화의 옛 스텁은 checkpoint가 지금처럼 되읽는다. `limits.max_input_chars` 설정 키 거부는 그대로다.
4. 다른 Goal: 열린 Goal은 G-193 console-standard(`cmd/theora/console/`·`cmd/theora/console_standard_*`)와 G-196 role-contracts-trim이다. 앞의 것과는 겹치지 않는다. G-196과는 `core/agent/loop.go`(G-196 Task 2·3·5의 touches, measured-ratio의 touches)·`core/agent/rules.go`(G-196 Task 4 `notice-text`의 touches, run-tmp의 allowed)가 겹칠 수 있다. touches가 겹치는 파일은 파일 대기로, allowed만 겹치는 파일은 §17.32의 충돌 round로 풀린다. 역할 문서는 role-texts 하나에 모았고 G-196의 마지막 문서 Task(`contract-wording`)에 cross-goal dep을 건다. G-196에서 이 Goal로 가는 dep은 없다. 이 Goal 안에서는 `07-agent.md`가 세 Task의 allowed, `core/agent/tools.go`가 두 Task의 allowed(run-tmp는 touches)에 있다. touches는 겹치지 않아 병렬로 돌고 충돌은 §17.32가 푼다. 오래된 blocked Task(p2-attempt-continue 등)의 touches가 `core/agent/`·`core/engine/`을 넓게 잡고 있으나 실행되지 않는다.
