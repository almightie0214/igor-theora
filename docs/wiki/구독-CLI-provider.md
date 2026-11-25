---
description: 구독 CLI(agy·claudecode)를 provider 요청 하나(turn)로 돌리는 codex.CLIClient의 구조 — 세션 표, 두 프로토콜, 끝 답의 도구 호출 변환, 실패 분류, 환경 걸러내기, 사슬·계정·콘솔 연결
---

# 구독 CLI provider

provider 연결에 CLI 방식 둘이 있다. `agy`(Google Antigravity CLI의 `agy acp`, JSON-RPC)와 `claudecode`(공식 Claude Code의 `claude -p` stream-json)다. 연결된 CLI provider의 모델은 다른 provider 모델과 같이 모든 역할의 모델 사슬·사용 모델 표에 들어간다. 로그인·토큰 갱신·모델 요청은 사용자가 터미널에서 로그인한 공식 바이너리가 한다. Windows의 agy는 Theora가 자격 증명 관리자 칸을 계정별로 복사해 교대하는 예외가 있다 → [[agy-계정과-사용량]]. 다른 바이너리의 로그인 파일은 읽지 않는다. 직접 로그인하는 `claude` provider(자격 파일)는 그대로이며 이름을 겹치지 않으려고 CLI 쪽은 `claudecode`다 → [[Provider와-계정]].

이 페이지는 provider 쪽(요청 하나가 어떻게 바이너리 turn이 되는가)을 설명한다. 그 turn이 루프·엔진과 만나는 경계(작업 폴더, 측정, lane)는 [[CLI-대상의-루프와-작업-폴더]]에 있다. 실제 바이너리로 돌린 운영 결과는 이 위키가 읽지 못했다. 아래는 코드와 가짜 상대 테스트가 확인하는 계약이다.

## 왜 provider 요청 하나로 넣었나

- 별도 CLI 에이전트 루프를 만들면 역할마다 종료 경로·대화·기록·실패·backoff를 다시 이어야 하고 한 역할에 묶인다. provider `Complete` 하나로 넣으면 모든 역할·사슬·계정 상태·전역 backoff가 지금 코드로 간다.
- 바이너리는 자기 도구(읽기·쓰기·명령)를 이미 갖고 있으므로 Theora 도구를 MCP로 넘기지 않는다. 바이너리 안의 일은 Theora가 판정하거나 막지 않고 권한 요청에는 모두 허용으로 답한다(사용자 결정; 긴 메시지를 나눠 보내는 중 앞 조각 동안만 거절). Theora 파일·`run` 도구의 경계, checker의 명령 prefix, 비서의 행동 판정은 Theora 도구에만 적용된다.
- 바이너리 도구가 아닌 Theora 도구(종료 도구 포함)는 turn 끝 답 JSON으로 부른다. 그래서 인자 검증·종료·안내·거절은 HTTP provider와 같은 루프 경로를 탄다.
- 프로세스를 run 동안 살려 두지 않는다. run 끝을 provider가 알 길이 없어 수명 관리가 생기기 때문이다. turn마다 띄우고 세션을 이어 쓴다.

## 코드 위치

| 위치 | 책임 |
| --- | --- |
| `core/codex/cli_turn.go` | `CLIClient.Complete`(turn 하나), 세션 표(`takeSession`·`saveSession`), system prompt 조립(`cliInstructions`), 끝 답 변환(`cliAnswer`), 프로세스 수명(`process`), 무출력 감시(`cliWait`), 환경 걸러내기(`cliEnvironment`), 실패 문구(`cliUnavailable`), 모델 목록 입구(`CLIModels`) |
| `core/codex/cli_stream.go` | claudecode: argv, stream-json 판독(`claudeCLIState`), 사용량·한도·오류 분류 |
| `core/codex/cli_acp.go` | agy: ACP 호출 순서, 긴 메시지 나누기(`acpPrompt`·`acpSplitText`·`acpMessageLimit`), 권한 응답, 도구 진행 관측, 사용량, prompt별 한도 분류, `acpCLIModels` |
| `core/codex/cli_acp_quota.go` | agy의 관측된 한도 안내 전체 형식 판별과 `ErrQuotaReached` 변환 |
| `core/codex/usage_observation.go` | `Usage.add`(두 관측의 합, `Known`은 양쪽이 알 때만 참)와 `observe` |
| `core/codex/types.go` | `Request.CLI`(`CLIContext`: `Dir`·`Paths`·`IdleTimeout`·`Tool`), `Response.Agent` |
| `cmd/theora/account_files.go` | `startCLIAgent`(`gate.StartPipe`로 프로세스를 띄우는 `codex.StartAgent` 구현), `cliBinary`, CLI 계정 목록 |
| `cmd/theora/run.go` | `fileProvider.cli`: provider별 기본 `CLIClient`, Windows agy는 계정별 client도 사용 |
| `core/config/context.go` | `Providers`에 두 이름이 있고 `CLIProviders`가 CLI 둘을 가리킨다 |

`core/codex`는 `gate`를 import하지 않는다. 그래서 프로세스 시작은 주입받은 `StartAgent` 함수이고, 테스트는 pipe 위의 가짜 상대 goroutine으로 두 프로토콜을 흉내 낸다(`core/codex/contract_cli_test.go`, `core/codex/contract_cli_acp_test.go`).

## turn 하나의 흐름

`CLIClient.Complete(ctx, Request)`가 turn 하나다.

1. `Request.Refresh`(캐시 유지 요청)는 프로세스를 띄우지 않고 `ErrRefreshSkipped`다.
2. 세션을 찾는다(아래). 작업 폴더 `Request.CLI.Dir`이 비어 있으면(루프 밖 요청, 예: 설계 대화 압축) 그 turn만의 빈 임시 폴더를 만들고 `Complete`가 끝나기 전에 지운다. 무출력 한도는 `CLIContext.IdleTimeout`, 없으면 client 기본값(엔진 쪽은 `tools.run_idle_timeout` 기본값, 없으면 30분)이다.
3. driver(`cliDrivers`의 agy `acpTurn`, claudecode `claudeTurn`)가 `process`로 바이너리를 띄우고 프로토콜을 진행한다. 끝나면 프로세스 트리를 멈추고 두 pipe를 닫는다. ctx 취소면 ctx 오류를 돌려준다.
4. 응답에는 Provider·Model(대상 모델)·Effort를 채우고 `Agent: true`, Status `completed`(실패면 `failed`와 `Error`)를 둔다. `Served`는 agy가 알린 현재 모델 값, claudecode는 `system/init`의 `model`이다. 대상 식별(Model)과 실제 모델(`Served`)을 나눈 것은 사슬·cache key·전환 기록이 대상으로 식별되기 때문이다.

### 프로토콜별 실행

- **claudecode**(`claudeTurn`): `claude -p --input-format stream-json --output-format stream-json --verbose --permission-prompt-tool stdio --permission-mode default --safe-mode --model <모델> --effort <강도> --append-system-prompt-file <turn 임시 파일>`, 이어 쓰기면 `--resume <id>`가 붙는다. `--safe-mode`는 작업 폴더의 CLAUDE.md가 Theora 계약과 겨루지 않게 한다. 세션 이어 쓰기에 저장이 필요하므로 `--no-session-persistence`는 쓰지 않고, OAuth를 읽지 않는 `--bare`도 쓰지 않는다. 권한 요청(`control_request`의 `can_use_tool`)에는 `behavior: allow`와 받은 input을 그대로 돌려준다.
- **agy**(`acpTurn`): `agy acp --disable-telemetry`에 `initialize` → `session/new`(또는 `session/load`) → `session/set_config_option` `model` → 그 응답에 `thought_level`이 있을 때만 `thought_level` → `session/prompt`. system prompt는 `_meta.antigravity.systemPrompt.append`로 넘기고 mode는 기본 그대로 둔다(`plan`은 읽기 전용 보장이 아니다). `session/prompt`는 메시지가 한도를 넘으면 여러 번 간다(아래 "agy의 긴 메시지 나누기"). 권한 요청은 마지막 prompt 동안 `allow_once` 선택지로 답하고(앞 조각 동안은 `reject_once`), 알리지 않은 클라이언트 요청(`fs/*`·`terminal/*` 등)에는 method-not-found(-32601)로 답한다. `set_config_option`의 -32602는 모델 미지원이다.
- 두 프로토콜 모두 입력은 새 세션이면 Items 전체, 이어 쓰기면 기록 뒤 항목을 한 메시지로 만든다(`cliMessage`: 사용자 message, 도구 결과, 앞선 모델 답·호출을 표지가 붙은 글로, `reasoning` 항목은 제외, 사용자 그림은 image block). 그래서 `look` 결과와 첨부 그림이 다음 turn에 간다.

### agy의 긴 메시지 나누기

agy는 사용자 메시지 하나에서 앞 192,000바이트만 모델에 넘기고 나머지를 버린다(설계 때 agy 1.5.9로 잰 값). 프로토콜에 잘림 신호가 없고 텍스트 블록을 여럿으로 나눠도 하나로 합쳐진 뒤 잘리므로, Theora가 보내는 쪽에서 나눈다. 한도는 `core/codex/cli_acp.go`의 상수 `acpMessageLimit`이며, 바이너리가 바뀌어 한도가 달라지면 이 값을 고친다. 새 세션의 첫 요청(Items 전체), 이어 쓰는 세션의 큰 도구 결과 하나가 이 크기가 될 수 있다.

- **나누기.** `acpPrompt`가 `cliMessage` 텍스트를 `acpSplitText`로 조각 낸다. 각 조각은 머리를 포함해 한도 이하이며 한도 안의 마지막 줄바꿈 뒤에서 자른다. 줄바꿈이 없으면 UTF-8 글자 경계에서 자른다. 머리의 자릿수가 조각 수에 달려 있어 실제 조각 수의 자릿수가 가정과 다르면 다시 나눈다. 조각이 하나면 머리를 달지 않아 이전과 같은 wire다. 이미지 블록은 마지막 조각에만 붙는다.
- **머리 문구.** 앞 조각은 `Part k/n of one message. Do not act yet; reply only with ok.`, 마지막 조각은 `Part n/n. End of message. Respond to all parts now.`(`acpPartHeader`). 머리를 뗀 조각을 이으면 원래 텍스트와 바이트 단위로 같다.
- **보내기.** `acpState.prompt`가 조각마다 같은 세션에 `session/prompt`를 보낸다. 조각마다 `stopReason`이 있어야 한다. 한 조각이 실패하면 turn 전체가 실패하므로 세션을 저장하지 않고(`saveSession`은 성공에서만), 다음 요청은 새 세션으로 Items 전체를 보낸다.
- **권한.** 아직 메시지를 다 받지 않은 모델이 행동하지 않게, 앞 조각 동안 `session/request_permission`에는 `reject_once` 선택지로 답한다(`acpState.lastPrompt`가 거짓일 때). 그 선택지가 없으면 오류다. 마지막 조각 동안은 지금까지처럼 `allow_once`다.
- **답과 사용량.** 각 조각 시작에 `acpState.text`를 비우고 정상 완료된 각 prompt에서 한도 안내를 먼저 판별한다. 앞 조각에서 한도면 뒤 조각은 보내지 않는다. `Response.Items`는 마지막 조각의 정상 답만으로 만든다(앞 조각의 "ok"는 섞이지 않는다). 앞 조각 중의 `tool_call` 관찰은 평소처럼 Tool 관찰자로 간다. 사용량은 조각별 `acpUsage`를 `Usage.add`로 더하며 실패 응답에도 관측된 사용량을 남긴다.
- **범위 밖.** claudecode는 같은 잘림이 관측되지 않아 나누지 않는다. agy system prompt 덧붙임의 한도는 재지 않았다.

근거: `core/codex/cli_acp.go`, `core/codex/usage_observation.go`, 계약 테스트 `core/codex/contract_cli_acp_test.go`(`TestCLIACP`). 이 테스트는 조각 번호뿐 아니라 위치별 머리 지시(`checkACPPartHeader`: 앞 조각은 대기, 마지막은 메시지 끝)를 가짜 상대 wire에서 확인한다. 번호만 확인하면 두 지시가 뒤바뀌어도 통과했기 때문이다(교훈). 실제 agy로 `transcript_full.jsonl`에 `<truncated` 표시가 없는지 보는 운영 관찰은 이 위키가 읽은 범위에서는 확인하지 못했다.

### system prompt

`cliInstructions`는 `Request.Instructions` 뒤에 고정 안내와 별칭(`{tmp}`·`{assets}`·`{tools}`)의 실제 경로, Theora 도구 schema를 붙인다. 안내는 Theora 계약의 `read_file`·`list_dir`·`search`·`write_file`·`edit_file`·`delete_file` 대신 바이너리 도구를 쓰라고 한다. 일반 명령도 native 도구로 하되 submit에 인용할 검사는 Theora `run`으로 돌리라고 한다(native 명령은 엔진 검사 기록이 아니라 `tests_run`에 인용할 수 없다 → [[검사-증거-실행-기록#구독 CLI 구현자]]). 나머지 Theora 도구는 turn을 끝내는 답으로 부르라고 한다: `{"calls":[{"name":…,"arguments":{…}}]}`. `CLIToolAllowed`가 여섯 개 대체 도구(`run` 제외)와 `delegate`를 도구 목록에서 뺀다. `OutputSchema`가 있는 요청(compaction checkpoint)은 그 schema의 JSON 하나로 답하라는 안내로 바뀐다.

두 경우 모두 `finalAnswer` 문장이 붙는다: 최종 답이 Theora turn을 끝내고, 그때 띄워 둔 백그라운드 명령·하위 작업은 멈추며 결과가 오지 않으니 필요한 결과는 기다린 뒤 답하라는 것이다. turn마다 바이너리 프로세스를 새로 띄우고 끝나면 멈추므로(위 "왜 provider 요청 하나로 넣었나") 모델이 "다음 turn에 결과가 온다"고 믿지 않게 하려는 안내다. 프로세스와 백그라운드 작업을 turn 뒤에도 살려 두는 일은 하지 않기로 했다.

### 끝 답 → 도구 호출

한 prompt 안에서 답이 여러 번 나올 수 있다. agy는 모델이 앞서 띄운 백그라운드 명령이 끝나면 시스템 메시지를 prompt 중간에 넣고, 모델이 같은 답을 다시 낸 일이 있었다. ACP `agent_message_chunk`에는 메시지 경계가 없어 수집기(`acpState`)는 글을 한 버퍼에 이어 붙이고, claudecode는 `result` 줄을 쓴다. 그래서 경계는 수집이 아니라 답 계약(답 하나 = JSON 값 하나)에서 찾으며, 두 provider가 공유하는 `cliAnswer`(`core/codex/cli_turn.go`) 한 곳에서 고른다. 수집기는 이 때문에 바꾸지 않았다.

- **마지막 답 고르기.** `cliJSONAnswers`가 글을 앞에서부터 답 조각으로 읽는다. 조각 하나는 JSON 값 하나이거나 코드 울타리(```` ``` ````·```` ```json ````) 안의 JSON 값 하나이고 조각 사이에는 공백(`unicode.IsSpace`)만 온다(`cliAnswerPart`). 모든 조각이 읽히면 마지막 조각이 답이며, 호출 해석과 `OutputSchema` 요청의 답 메시지가 그 조각으로 이루어진다. 조각이 하나면 이전과 같은 결과다.
- **하나라도 안 읽히면 글 전체가 메시지다.** 일반 글 뒤에 JSON이 붙은 경우(예: "기다린다" 뒤 `{"calls":…}`)는 호출을 만들지 않는다. 호출 후보는 표시용으로 가공한 글이 아니라 판독이 성공한 조각에서만 나온다(`cliLastAnswer`의 `parsed`). 판독 실패를 호출 경로와 분리한 것이 이 규칙의 핵심이다.
- **표시용 울타리 벗기기.** 판독에 실패한 글이 일반 답 하나를 한 겹의 울타리로 감싼 것이면 `cliUnfenceMessage`가 바깥 울타리만 벗겨 메시지로 보인다(기존 표시 유지). 벗기기는 호출 해석에 쓰이지 않는다. 글 중간에 닫는 경계나 별도 답의 여는 울타리가 있으면(`cliEarlierFenceClose`·`cliLineFenceBoundary`·`cliNextFence`) 여러 답이 붙은 글로 보고 원문을 그대로 둔다. 4칸 이상 또는 탭으로 들여쓴 줄, 같은 줄에서 짝이 맞는 인라인 코드, 따옴표 안의 백틱은 본문으로 취급한다. 원문 보존이 우선이며, 모호한 경우도 호출을 만들지 않는 쪽이다. 이 경계는 리뷰에서 여러 번 좁혀졌고 `TestCLITurn`의 `answer` 표에 사례가 쌓여 있다.
- **호출 변환.** 마지막 조각이 `{"calls":[…]}` 모양이면 호출마다 `function_call` 항목을 만든다(call id는 `cli_<무작위>`로 새로 만든다). 응답 Items는 답 글 message 다음에 호출 항목들이다. 모양이 틀리면(이름 없음, arguments가 객체가 아님) 답 글 message만 준다.

이후는 루프의 기존 규칙이다: 호출은 `executeCall`(기록·검증·종료·안내), 목록에 없는 이름은 `unknown tool`, 호출 없는 답은 "tool 호출이 없다" 안내와 `no_progress`다. 응답이 CLI 대상(`Response.Agent`)이면 `withoutCalls`(`core/agent/loop.go`)의 안내에 한 문장이 더 붙어 Theora tool은 최종 답 전체를 `{"calls":[{"name":…,"arguments":{}}]}` JSON 값 하나로 써서 부른다고 알린다. 해석 실패가 "호출 없음"으로 보이는 CLI에서 모델이 "호출했는데 막혔다"고 오해하지 않게 하려는 것이다. HTTP 대상 알림에는 이 문장이 없고 두 번째 빈 응답의 `no_progress`는 그대로다 → [[에이전트-루프]].

근거 테스트: `TestCLIACP`(`core/codex/contract_cli_acp_test.go`: 같은·다른·울타리 두 답, 앞 조각이 일반 글인 경우), `TestCLITurn`(`core/codex/contract_cli_test.go`, `core/codex/contract_cli_answer_test.go`: 출력 schema 요청과 울타리 표시 사례), `TestCLILoop`·`TestRunLimits`(`core/agent/contract_cli_loop_test.go`, `core/agent/contract_run_limits_test.go`: 안내 문장 유무). 실제 agy로 운영 중 `no_progress`·"호출을 찾지 못했다" 알림 수를 센 관찰은 이 위키가 읽은 범위에서는 확인하지 못했다.

## 세션 표

`CLIClient.sessions`는 열쇠가 (provider, `Request.CacheKey`, 비면 `RunID`)이고 값은 바이너리 세션 id, 그 세션이 본 Items 수, 그 Items(요청 Items + 응답 Items)의 SHA-256, 시각이다.

- 다음 요청의 Items 앞부분이 기록과 같으면(수와 hash) 세션을 이어 쓰고(agy `session/load`, claude `--resume`) 그 뒤 항목만 보낸다. 다르면(첫 turn, 엔진 재시작, compaction·checkpoint로 앞부분이 바뀜, 응답 항목 제거) 새 세션을 열고 Items 전체를 보낸다.
- `takeSession`이 turn 시작에 그 열쇠의 기록을 지우고, 성공한 turn만 `saveSession`으로 새 기록을 넣는다. 실패·취소된 turn은 바이너리가 입력·도구 호출을 이미 자기 세션에 남겼을 수 있어 다시 쓰지 않는다. 24시간 지난 기록은 새 기록을 넣을 때 지운다.
- 세션 정보를 Items에 싣지 않는다. 처음 설계(응답 항목에 세션 id를 싣기)는 요청 기록·재구성이 그 항목을 되돌리지 못했고 앞부분 재작성도 알 수 없어 버렸다. 그래서 다른 provider의 요청·기록 재구성에 영향이 없다.
- 도구 결과는 wire JSON에 이름이 없다. run 복원이 호출 이름을 결과에 되살려(`core/engine/conversation_events.go`의 `answeredConversationItems`) 라이브 Items와 복원 Items가 같은 지문을 갖는다. 이름이 빠지면 Theora 도구를 쓴 설계 대화의 다음 턴이 세션을 잃었다(교훈).
- 이어 쓰기 실패 재시도는 prompt를 보내기 전에 복원 실패가 확인될 때 한 번뿐이다: agy는 `session/load`가 JSON-RPC 오류로 답했을 때, claude는 `--resume` 프로세스가 프로토콜 줄을 하나도 내기 전에 끝났을 때다(`cliTurnResult.retry`). 모델 요청이 없었으므로 사용량도 없고 Items 전체로 새 세션을 연다. prompt 뒤의 실패는 이미 한 쓰기·명령을 되풀이하지 않으려고 다시 보내지 않는다.

## 사용량

응답 usage는 그 turn 몫이다. 뜻은 `core/claude` 변환과 같다: Input = 비캐시 입력 + 캐시 읽기 + 캐시 쓰기, CachedInput = 캐시 읽기.

- agy: `session/prompt` 응답의 `usage`. 캐시 쓰기의 5분·1시간 구분이 없어 캐시 쓰기 필드가 없으면 Input을 확정으로 보지 않는다(`acpUsage`). 메시지를 나눠 보낸 turn은 조각별 값을 `Usage.add`로 더한다.
- 더하기(`Usage.add`, `core/codex/usage_observation.go`)는 두 관측 모두에서 알려진 항목만 `Known`으로 남긴다. agy 조각 합과 claudecode step 합이 이것을 같이 쓴다.
- claudecode: `result.usage`가 우선이고, 없으면 `result` 전에 종료된 경우를 위해 주 에이전트의 `assistant` 메시지 id를 한 번씩만 더한 입력·캐시 값(출력은 확정 전이라 제외)을 쓴다(`recordStepUsage`, `turnUsage`). `modelUsage`는 세션 누적이라 쓰지 않는다. step 합도 `Usage.add`다.
- 이 usage는 바이너리 안 여러 요청의 합이어서 Theora 대화 크기의 측정이 아니다. 루프는 `Response.Agent`로 그 사실을 알아 측정에 쓰지 않는다 → [[CLI-대상의-루프와-작업-폴더#측정이 아닌 응답]].
- 오류로 끝난 turn의 usage도 버리지 않는다. `fileProvider.Complete`의 `triedError`가 마지막 실패 응답을 `Tried`에 넣고, `sendAccount`가 실패 응답에도 Provider·Model·Account를 채운다. 루프가 `provider_tried` note로 남겨 `usage` 표 `tried` 행이 생긴다 → [[판정-사용량-요청-단위]]. HTTP provider도 같은 규칙이다.

## 실패 분류

CLI 신호를 지금 provider 오류 타입으로 바꾼다(`cliProcessError`, `claudeCLIError`, `acpState.configure`). 그래서 사슬 전환·계정 상태·전역 backoff·attempt 판정이 HTTP와 같다.

| 신호 | 오류 | 결과 |
| --- | --- | --- |
| agy `set_config_option` -32602, claude 오류 `model_not_found` | `ErrModelUnsupported` | 그 대상(provider·모델·강도) 1시간 쉼, 사슬 다음 대상. 문구에 "correct model/effort" |
| agy의 정상 완료 prompt 답 전체가 관측된 `⚠ Individual quota reached. … Resets in 4h45m22s.` 형식과 일치 | `ErrQuotaReached`, 안내문은 Body에 보존 | 현재 요청에서 계정·모델을 제외하고 다음 후보 선택, 검증된 창은 별도 재조회 → [[agy-계정과-사용량#선택과 사용량]] |
| claude `rate_limit_event`의 `status == "rejected"` | `ErrQuotaReached`, 창은 `unifiedWindows`의 `five_hour`("5h")·`seven_day`("1주") 사용률·`resetsAt` | 그 창이 끝날 때까지 건너뜀 |
| 그 밖: 바이너리를 띄우지 못함, turn 끝 전 종료, 읽을 수 없는 줄, 무출력 한도, agy의 그 밖 JSON-RPC 오류, claude의 그 밖 오류 종류(인증·계정·결제 포함, 창 없는 rate limit 포함) | `ErrProviderUnavailable`(`cliUnavailable`) | 전역 backoff, attempt를 쓰지 않음. 문구에 stderr 끝(64 KiB)과 설치·PATH·터미널 로그인(`agy`·`claude`) 안내 |

- agy는 `acpQuotaNotice`가 양끝 공백을 제외한 전체 문구와 순서대로 나오는 `d`·`h`·`m`·`s` 정수 기간을 확인한다. chunk 경계는 무관하고 경고 기호 뒤 variation selector도 허용한다. 인용·코드 울타리·유사 문구·도구 출력만으로는 판정하지 않는다. 텍스트만으로 동일 문장을 모델이 작성한 경우와 CLI 안내를 구별할 수는 없다. `acpState.prompt`는 RPC·전송·observer 오류, 누락된 `stopReason`, usage 파싱 오류를 먼저 반환하며 이 경우 텍스트를 quota 오류로 합치지 않는다. 부모 취소도 기존 취소 경로가 우선한다. 근거와 사례는 `core/codex/cli_acp_quota.go`, `core/codex/contract_cli_acp_quota_test.go`에 있다.
- 사용량 멈춤은 확정된 결과다. rejected 창이 한 번 정해지면 뒤따르는 `assistant` 오류 줄이나 창 없는 `rate_limit_event`가 분류를 덮어쓰지 못하고 설명으로만 붙는다(`claudeCLIState.turnFailure`; 교훈).
- 일반 CLI 로그인 문제는 일시 장애로 다룬다. Windows agy는 별도 상태 조회에서 저장 자격의 명시적 거절이 확인된 경우에만 해당 계정을 `rejected`로 기록한다. 일반 agy 실행 장애 뒤 사용량도 재확인한다 → [[agy-계정과-사용량#선택과 사용량]].

## 환경 걸러내기

`cliEnvironment`가 부모 환경에서 바이너리가 계정·모델·강도를 정하는 데 쓸 수 있는 값을 뺀다. 저장된 로그인이 계정을 고르고, 모델과 강도는 요청이 고르는 것이 계약이기 때문이다. `CLAUDE_CODE_*`, `ANTHROPIC_*`, `AGY_*`, `GOOGLE_APPLICATION_*`·`GOOGLE_CLOUD_*`·`GOOGLE_GENAI_*`·`GOOGLE_GEMINI_*`·`GOOGLE_VERTEX_*` 계열과 `GEMINI_API_KEY`·`GOOGLE_API_KEY`·`MAX_THINKING_TOKENS`를 통째로 제외한다. 이름 하나씩 막으면 새 판의 설정 이름이 새어 들어와서 계열 단위로 막았다. 사용자의 셸 선택·네이티브 명령 제한·선택적 통신 차단 같은 `CLAUDE_CODE_*` 몇 개만 이유를 적어 명시적으로 남긴다. 이 경계가 없으면 구독 로그인 대신 Google ADC가 쓰이거나 부모의 강도 설정이 `--effort`를 이기거나 bare 모드·세션 저장 끄기가 이어 쓰기를 깨뜨릴 수 있었다(교훈). PATH·HOME·설정 경로는 그대로 상속한다.

## 모델 목록

`codex.CLIModels(ctx, provider, start)`가 콘솔용 목록을 `ModelCapabilities`로 준다.

- agy(`acpCLIModels`): 바이너리를 띄워 `initialize`·`session/new` 뒤 `configOptions`의 `model` 값마다 `set_config_option`을 보내 그 응답의 `thought_level` 선택지를 강도 목록으로 삼는다. 선택지가 없으면 빈 목록 = 강도 미지원이다(모델 미지원이 아님). prompt는 보내지 않는다.
- claudecode(`claudeCLIModels`): 바이너리를 띄우지 않고 별칭 `fable`·`opus`·`sonnet`·`haiku`와 강도 `low`·`medium`·`high`·`xhigh`·`max`를 준다.

## 사슬·계정·설정에 잇기

`cmd/theora`가 CLI를 기존 사슬에 얹는다. `claudecode`와 지원하지 않는 OS의 agy는 계정 하나이며, Windows agy는 여러 저장 계정이 한 칸을 번갈아 쓴다.

- **계정.** 바이너리가 PATH에 없으면 선택 목록이 비고, 단일 계정 CLI는 key가 provider 이름이다. Windows agy는 계정 파일·순서와 비재사용 표식을 사용하며 계정별 client가 칸을 획득한다(`accountClient`, `agyClient`, `cmd/theora/account_files.go`) → [[agy-계정과-사용량]].
- **쓸 수 있음은 요청마다 본다.** 설정을 읽을 때 연결 안 된 대상을 사슬에서 미리 지우는 규칙(`roleProviders`·`availableRoles`, `cmd/theora/model_roles.go`)은 CLI를 항상 연결된 것으로 둔다. 미리 지우면 "설치하면 쓸 수 있는 대상"이라는 사실이 요청·`noTarget`·인증 대기 해제까지 전달되지 않고, 인증 대기는 자격 파일이 바뀔 때만 풀리는데 바이너리 설치는 그것을 바꾸지 않는다. `liveRoleWindows`도 CLI에 live 목록을 묻지 않는다.
- **바이너리가 없으면.** 선택 단계의 `blockedTargets.missing`이 "바이너리 없음으로 빠진 CLI 대상"을 센다. 대상이 하나도 남지 않으면 `noTarget`이 사용량 창·쉼이 있으면 그 오류를 먼저 내고, 그다음 바이너리 없음이면 `ErrProviderUnavailable`(전역 backoff 재시도, 문구에 설치·PATH·터미널 로그인 안내)이며, 그 밖은 기존 규칙(자격 거절이면 인증 대기)이다. 설치로 풀릴 대상이 사슬에 있으면 다른 대상의 자격 거절이 있어도 인증 대기에 들어가지 않는다. HTTP만 있는 사슬의 규칙은 바뀌지 않는다.
- **모델 미지원 쉼은 대상 단위다.** HTTP는 계정 하나가 모델을 거절하면 그 계정·모델이 1시간 쉰다. CLI는 모델·강도 조합별로 따로 처리한다. 그래서 `accountResult`가 CLI의 `exhausted`를 `accounts.state`의 `cli_cooldowns`(키 `cliTargetKey` = provider·모델·강도)에 `recordCLICooldown`으로 적고 `targetBlocked`가 그 조합만 건너뛴다. 같은 모델의 다른 강도와 같은 provider의 다른 모델은 호출된다. 1시간이 지나면 다시 골라진다. 쉼 사유(대상·바이너리가 준 원인·고치라는 안내)는 `blockedTargets.cooldown.Body`로 `noTarget`의 `ErrAccountExhausted`에 실려 최종 실패 문구에 남는다. 사용량 멈춤은 강도를 가리지 않는다. agy에서 검증된 창이 없을 때의 요청 내 제외 범위는 계정 전체가 아니라 계정·모델이다.
- **판정기는 CLI를 받지 않는다.** `validateJudge`(`core/config/judge.go`)가 거절한다. 판정은 run 하나에 여러 번 짧은 시간에 오는 요청이라 요청마다 바이너리를 띄우는 길에 맞지 않고, 판정기는 역할이 아니다 → [[교훈-판정기-회고]].
- **창.** 예외가 없다. 목록·표에 없는 CLI 모델은 사용 모델 표에 창을 직접 적는다(`ResolveContextTokens`). 창 측정·강도 측정은 자격 파일과 HTTP client를 쓰므로 CLI에는 없다(서버는 `accountProviders` 밖 provider 측정을 400으로 거절한다). 창은 설계 대화 packet 예산, 설계 대화 이어가기 판정, 사슬이 작은 창의 HTTP 대상(또는 `claudecode`)으로 넘어갈 때의 compaction에 쓰인다. agy 대상 자신의 요청에는 Theora 창 판정이 없다 → [[CLI-대상의-루프와-작업-폴더#agy에는 창을 맡긴다]].
- **로그인 목록과 분리.** 로그인 provider 목록(`codex.Providers`, `accountProviders`, `theora login`)에는 CLI를 넣지 않는다. 역할 provider = 로그인 provider + CLI provider다.

## 콘솔

- provider 행(`consoleProviderRows`, `cmd/theora/console_snapshot.go`)에 CLI 행 둘이 있다: `{id, name, cli: true, command, connected}`, 이름은 `Antigravity CLI`·`Claude Code CLI`, `connected`는 바이너리가 PATH에 있는지다.
- 모델 목록(`settingsModels`, `cmd/theora/console_settings.go`)은 연결된 CLI만 자격 확인 없이 `codex.CLIModels`로 조회한다(`cliModelLookup`). 바이너리가 없으면 live 목록·상태를 지우되 저장된 모델·창은 남긴다. 설치된 agy의 조회 실패는 그 provider의 상태 줄에 남는다. HTTP 조회와 CLI 조회를 분리해 CLI 때문에 기존 HTTP 카탈로그 경로가 깨지지 않게 했다. 계정 provider와 CLI provider의 조회는 동시에 돈다 → [[콘솔-모델-목록-읽기]].
- 연결된 CLI 행이 `providerIDs`에 들어가므로 모든 역할 메뉴·사용 모델 표·설계 대화 모델·회고 시작에 CLI 모델이 나온다(역할·모델 편집은 `web/src/screens/roles-models/`, 계정 표는 CLI provider를 별도 행으로 그리는 `web/src/screens/accounts/accountsModel.ts`·`CliAccounts.tsx`). 판정기 채팅 모델 메뉴가 CLI를 빼는 규칙은 `web/src/screens/settings/RankingSections.tsx`의 `ChatModel`이 연결된 계정에서 `agy`·`claudecode`를 걸러서 정한다.
- 새 계정 화면은 Windows agy에 계정 행과 추가·완료·취소 흐름을 제공한다. 다른 CLI는 연결 상태와 터미널 로그인 안내를 보인다 → [[agy-계정과-사용량#콘솔 경로]]. CLI 모델의 창·강도 측정은 지원하지 않는다.
- 설계 대화 모델로 강도 선택지가 없는 agy 모델을 고르면 강도는 `none`으로 정규화된다. 빈 목록은 "강도 미지원 확정"이지 잘못된 값이 아니기 때문이다(`checkDesignModel`, `cmd/theora/console_design_delivery.go`). 목록이 있는 모델에 잘못된 강도를 주면 여전히 400이다.

## 테스트와 확인하지 못한 것

계약 테스트는 실제 바이너리·네트워크를 쓰지 않고 `StartAgent`를 주입한다: `core/codex/contract_cli_test.go`(claude), `core/codex/contract_cli_acp_test.go`(agy), `cmd/theora/cli_route_contract_test.go`(사슬·계정), `cmd/theora/console_cli_contract_test.go`(콘솔). 가짜 상대의 줄 모양은 설계 때 이 PC에서 잰 실측 기록(agy 1.5.9, Claude Code 2.1.292)을 따른다. 설계가 정한 착륙 뒤 운영 관찰(실제 바이너리로 구현자·검토자를 돌려 Task가 gate를 지나 done이 되는지, `usage` 행 수)은 이 위키가 읽은 범위에서는 확인하지 못했다. 두 회사가 문서로 지원하는 경로라는 것이지 계정 조치가 없다는 보장은 아니다.
