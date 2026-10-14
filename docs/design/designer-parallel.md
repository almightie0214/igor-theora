# 설계 대화를 동시에 돌리고 모델을 바꿔도 이어 간다 (designer-parallel)

설계 대화 여러 개에 메시지를 보내면 대화마다 바로 설계자 run이 시작되어 동시에 답한다. 같은 대화에서 모델·provider를 바꾸거나 이미지를 붙이거나 직전 턴이 실패해도 대화(읽은 파일·tool 기록)를 이어 가고, 앞서 쓰던 모델로 돌아가면 그 모델의 prefix cache를 다시 읽는다. 대화의 시각은 메시지·답과 같은 줄에 붙는다.

이 파일이 이 Goal의 설계 정본이다.

## 0. 결과

**요청 (사용자, 2026-10-14~15, 운영 세션).**
- 설계 채팅 화면 캡처와 함께: "시간은 굳이 독립 row를 가질 필요가 없어." "설계자 차례를 기다린다는게 뭔지 모르겠어."
- (원인 설명 뒤) "그럼 대화창이 여러개인 이유가 없잖아. 설계자는 role이 하나더라도 병렬로 호출이 가능해야지. 구현자도 롤은 하나지만 병렬작업 하잖아."
- (igor-sir·igor-thrago와 세션 관리를 비교한 뒤) 이미지 턴·provider 변경·실패 턴에서 새로 시작하는 것을 고치기로 했다.
- "리즈닝은 빼되, 각 프로바이더에 던진 캐시는 그대로 가져가서 prefix cache가 깨지지 않는것까지 확인했으면 좋겠어." (probe 뒤) "킵방식으로 가져가자."

**관측할 결과.**
- 병렬: 지금은 2026-10-14 운영 DB에서 대화 5의 turn 31(run 4921, 14:48:15 시작)이 도는 동안 14:49:55에 보낸 대화 6의 turn 32에 `run_id`가 없었고, 화면에 `설계자 차례를 기다리는 중 · 5분 10초`가 보였다. 바뀐 뒤에는 엔진이 켜져 있고 `canStart`이면 다른 대화의 run과 상관없이 다음 tick에 run이 붙는다. 대화마다 run은 하나다.
- 이어 가기: 설계 턴 중 첫 턴이 아닌 턴은 지금 다음 경우에 새 packet(질문·답 텍스트 요약)으로 시작한다: 직전 턴과 provider가 다를 때, 이번 턴에 이미지가 있을 때, 직전 턴이 실패했을 때. 바뀐 뒤에는 셋 다 이어 간다(실패는 마지막 성공 턴에서). 이어 간 run은 `continued_from` note가 있다.
- 캐시: 같은 CacheKey의 대화가 provider·모델을 오가도, 각 요청은 그 대상 provider가 만든 reasoning을 남긴 채 보낸다. 그래서 앞서 쓰던 모델로 돌아간 첫 요청이 그 모델의 직전 요청 prefix를 캐시에서 읽는다. 근거는 1-4의 probe다.
- 화면: run이 아직 붙지 않은 순간의 문구는 `시작하는 중 · <경과>`다(`설계자 차례를 기다리는 중`은 없어진다). 내 메시지의 시각은 말풍선 왼쪽 같은 줄, 리뷰·지적 반영 줄의 시각은 문구 뒤 같은 줄, 답의 시각은 메타 줄 맨 앞(`23:42 · codex/gpt-6-astra · 입력 …`)이다. 메타가 없는 답(오류·정지)은 시각만 그 자리에 둔다.

**확인 방법.**
1. 테스트: 3절의 완료 조건.
2. 착륙 뒤 운영 확인 (엔진 재빌드·UI 재시작 뒤):
   - 대화 두 개에서 거의 동시에 메시지를 보내고, 운영 DB에서 두 턴의 run이 겹친 시간에 `running`이고 worktree가 `designer-<chat>` 둘인지 본다.
   - 한 대화에서 모델을 luna → haiku → luna로 바꿔 세 턴을 보내고, 셋째 턴 run의 `continued_from` note와 첫 `model_response`의 cached input이 첫째 턴 마지막 luna 요청 input의 대부분인지 본다. 이미지를 붙인 턴도 `continued_from`이 있는지 본다.
   - 화면에서 시각이 따로 한 줄을 차지하지 않는지 본다.

## 1. 부족한 것

1-1. **엔진이 설계자 job을 하나만 둔다.** 배경 job은 공통 `backgroundJob`이고 슬롯 하나(`**backgroundJob`)에 `startBackground`가 넣고 `collectBackground`가 거둔다(`core/engine/background_jobs.go`). 설계자는 슬롯 `e.designer` 하나를 쓴다: `startDesigner`는 `e.designer != nil`이면 시작하지 않고(`designer.go:27`), `store.PendingDesignTurn`(`core/store/design_chats.go:155`)은 모든 대화에서 가장 오래된 pending 턴 하나만 준다. 같은 슬롯을 `stopDesigner`(`designer_stop.go:28`), `readWorkersActive`·`waitingRuns`(`rebuild.go:161,173`), tick의 슬롯 수거 목록(`scheduler.go:262`), `stop`(`scheduler.go:336`)이 본다. 테스트 `TestBackgroundStartWiring`(`background_start_test.go:112`)과 `background_jobs_test.go:45,91`도 `&e.designer` 슬롯을 단언한다.

1-2. **worktree 경로가 하나다.** `designTree()`는 `.theora/worktrees/designer`이고 run마다 지우고 다시 만든다(`runDesigner`). 두 run이 같은 경로를 쓰면 뒤 run의 `removeTaskTree`가 앞 run이 읽는 파일을 지운다. `resetDesigner`도 이 경로 하나만 지운다. 또 detached worktree의 이름은 `core/gitops/maestro.go:35` `maestroPath`가 `maestro`·`build`·`release`·`designer`·`retro`만 허용하므로 다른 이름은 만들기·지우기가 모두 거부된다. 세션(대화를 이어 가는 단위)은 이미 대화마다 따로다: CacheKey `design-chat:<chat>`과 직전 run의 events에서 대화를 다시 만드는 `designContinue`. worktree는 run 동안 읽는 main head 스냅샷일 뿐이다.

1-3. **reasoning 규칙이 계정·모델·provider 변경을 하나로 묶어 자기 reasoning까지 영구히 뺀다.** `cmd/theora/account_state.go` `accountRequest`는 이미 요청에서만 reasoning을 빼고 agent의 items·events는 건드리지 않는다(`withoutReasoning`이 새 slice를 만든다). 그러나 판정이 거칠다.
- `accountCache`(`account_state.go:26`)는 CacheKey마다 마지막 `Account`·`Model` 하나만 기억한다. 계정 키는 provider 이름을 머리로 한다(`codex`, `codex-2`, `claude`, `xai`). 그래서 luna → haiku → luna는 `codex` → `claude` → `codex`로 "계정이 바뀐" 것이 되어 `Switched`가 켜진다.
- `Switched`는 한 번 켜지면 그 CacheKey 동안 꺼지지 않는다(`cacheChanged`). codex·xai 대상 요청은 그때부터 자기 것을 포함한 reasoning을 모두 뺀다. 모델만 바뀌어도(luna → sol) 같다(§17.15-4).
- 이 규칙의 근거는 "다른 계정·모델의 `encrypted_content`는 풀리지 않을 수 있다"이며 §17.14-2에 "관측 아님"으로 적혀 있다.
- Claude 대상은 이미 원하는 모양이다: 전환 여부와 관계없이 Responses reasoning만 빼고 자기 `thinking`·`redacted_thinking`은 남긴다(`claudeReasoning`).

1-4. **probe (2026-10-15, 운영 자격, `.theora/probe-continue/main.go`, 출력 `out.log`~`out6.log`).** 같은 대화를 tool `lookup` 3회(tool 결과마다 약 1,500 토큰), packet 약 3,000 토큰, effort high로 모델을 바꿔 가며 이어 보냈다. xAI는 한도 100%라 쓰지 않았다.
- 다른 provider의 reasoning을 그대로 보내면 400이다. luna→haiku는 `Input tag 'reasoning' … does not match`, haiku→luna는 `Unknown parameter: 'input[1].signature'`.
- 대상 provider가 만든 것이 아닌 reasoning만 빼면 luna→haiku, haiku→luna, luna→haiku→luna, haiku→luna→haiku, luna→haiku→luna→haiku, haiku→luna→haiku→luna가 모두 completed였고, 이어 간 턴은 tool을 다시 부르지 않고 앞서 받은 값을 맞혔다.
- 같은 Codex 안에서 모델만 바꾸면(luna→sol→luna→sol) luna의 reasoning을 sol 요청에 그대로 남겨도 completed였다.
- 이어 붙인 사용자 메시지에 이미지(PNG)를 넣어도 luna→luna, haiku→haiku, luna→haiku, haiku→luna→haiku 모두 받아들였고 색을 맞혔다.
- 앞서 쓰던 모델로 돌아간 첫 요청의 cached input / input:

  | 경로 | keep (대상이 만든 reasoning은 남김) | 비교 대상 |
  |---|---|---|
  | luna→haiku→luna (`out6.log`) | 9,728 / 10,283 (94%) | 지금 규칙(전환 뒤 Responses reasoning 모두 뺌): 3,584 / 10,307 (34%) |
  | luna→sol→luna (`out6.log`) | 9,728 / 10,014 (97%) | 지금 규칙: 5,632 / 10,244 (54%) |
  | haiku→luna→haiku (`out3.log`) | 14,968 / 15,284 (97%) | 전환 때 기록에서 지움: 6,091 / 14,943 (40%) |
  | 넷째 턴(둘째 모델로 복귀, `out4.log`) | haiku 97%, luna 92% | — |

  `out6.log`는 tool을 부르기 전에 계산을 먼저 하게 해 reasoning이 요청 앞쪽에 생기게 한 실행이다. reasoning이 마지막 응답에만 있으면 빼도 꼬리만 잃어 차이가 작고, 그 경우 지운 쪽이 몇 %p 높게 나온 실행도 있었다(`out4.log`: luna 90% 대 94%, haiku 97% 대 99%, 넷째 luna 92% 대 95%). keep이 크게 낮았던 실행은 없었고, reasoning이 앞쪽에 있는 실행에서 keep이 크게 높았다. Codex 캐시는 보장이 없어 같은 조건에서도 실행마다 흔들린다(같은 규칙의 tool 루프 요청이 0%~75%).
- 출처 판정: 운영 DB의 `model_response` events(seq ≤ 207286)에서 provider가 기록된 Responses reasoning item 12,385개와 Claude `thinking` 965개를 보면 Claude는 `type`이 `thinking`·`redacted_thinking`, Responses는 `reasoning`이다. Responses 중 xAI(2,951개)는 모두 `id`가 `rs_` + 대시가 있는 UUID(`rs_hhhhhhhh-hhhh-hhhh-hhhh-hhhhhhhhhhhh`)이고 `status` 키가 있으며, Codex(9,434개)는 모두 `rs_` + 대시 없는 hex(표본 50자리)이고 `content` 키가 있다. 예외는 없었다.
- 계정 전환(같은 provider의 다른 계정)은 Codex 계정이 하나뿐이라 probe하지 못했다. 그래서 2.2는 계정 전환에 지금의 보수적 규칙을 provider별로 남긴다.

1-5. **설계자의 이어 가기 조건이 세 경우를 막는다.** `core/engine/designer_continue.go` `designPrior`는 직전 턴 P를 id가 가장 큰 non-review 턴 하나로 정하고, 다음이면 새로 시작한다: P의 error가 `설계자가 답하지 못했습니다`로 시작함, 이번 턴에 text가 아닌 첨부가 있음(`current turn has an image`), P run의 마지막 본 응답 provider가 이번 provider와 다름(`previous response provider differs`). 문서는 [design-chat-flow §3.1](../../docs/design/design-chat-flow.md) 조건 2·4·6이다. 이미지를 막는 이유는 이어받기 메시지가 text만 붙기 때문이고(`core/agent/loop.go:59–61` `l.message`), provider를 막는 이유는 1-3의 reasoning 규칙이 이 경우를 다루지 못했기 때문이다. 운영 DB에서 이어 가기 기능이 생긴 뒤의 첫 턴이 아닌 턴은 13개가 이어 갔고 1개(이미지 턴)가 새로 시작했다.

1-6. **화면이 기다림을 설명하지 못하고, 시각이 한 줄을 차지한다.** `cmd/theora/console/design.js` `paintProgress`는 `run_id`가 0이면 `설계자 차례를 기다리는 중`이라고만 쓴다. `console.css`의 `#design-thread time{display:block;…}` 때문에 `thread`가 메시지·답 뒤에 붙이는 `<time>`이 따로 한 줄이다.

## 2. 설계

### 2.1 대화마다 설계자 run을 따로 돌린다

**store (`core/store/design_chats.go`).** `PendingDesignTurns(ctx) ([]DesignTurn, error)`를 더한다. `PendingDesignTurn`과 같은 조건(`answer IS NULL AND error=''`, 등록되지 않은 대화)에서 대화마다 가장 오래된 턴 하나를 턴 id 순으로 준다. `PendingDesignTurn`은 그대로 둔다(store·engine·console 테스트가 상태 확인에 쓴다). 엔진은 새 함수만 부른다.

**engine.**
- 슬롯 `e.designer *backgroundJob`을 `e.designers map[int64]*backgroundJob`(key: chat id)로 바꾼다. map은 tick이 `e.mu` 아래에서만 읽고 쓴다(지금 슬롯과 같다). 시작은 지역 슬롯 변수로 `startBackground(ctx, &slot, j, work)`를 부른 뒤 `e.designers[chat]=slot`, 수거는 map 원소마다 지역 변수로 `collectBackground(&slot)`을 불러 nil이 되면 그 key를 지운다. map은 `startDesigner`가 처음 넣을 때 만든다(nil map 읽기·순회·`len`은 그대로 된다). `backgroundJob`·`startBackground`·`collectBackground`는 바꾸지 않는다.
- `designTree()`를 `designTree(chat int64)`로 바꾼다: `.theora/worktrees/designer-<chat>`. `core/gitops/maestro.go` `maestroPath`의 허용 이름에 `designer-` + 10진수(1 이상, 앞 0 없음)를 더한다. `designer`는 이전 경로 정리를 위해 남긴다.
- `startDesigner`: `!e.canStart()`면 돌아간다. `PendingDesignTurns`의 턴마다, 그 대화에 job이 있으면 건너뛰고, 없으면 지금 본문(라운드 계산·`StartRun`·`linkDesigner`·goroutine 시작)을 그 턴과 `designTree(turn.ChatID)`로 한다. 동시 개수 상한은 두지 않는다(대화마다 하나, 사용자가 보낸 만큼). 라운드는 같은 tick 안에서 `StartRun` 뒤에 다음 턴을 세므로 겹치지 않는다.
- tick의 슬롯 수거 목록(`scheduler.go:262`)에서 `&e.designer`를 빼고, 수거 자리에서 map의 job을 위처럼 거둔다. 오류는 `errors.Join`으로 모은다.
- `stopDesigner`: map의 job마다 지금 판정(`designStopped`)을 하고 정지된 job만 `cancel`한다.
- `readWorkersActive`는 `len(e.designers)>0`을 본다. `waitingRuns`와 `stop`(`scheduler.go:336`)은 map의 job을 모두 넣는다.
- `resetDesigner`: 열린 design run을 닫는 것은 그대로다. worktree는 `.theora/worktrees/designer`(이전 경로)와 `designer-<숫자>` 디렉터리를 모두 `removeTaskTree`로 지운다.
- 바꾸지 않는 것: run의 Goal·Task(`theora-designer/designer`), 등록 리뷰 경로, 정지 계약([designer-chat](../../docs/design/designer-chat.md) 정지 단락), 한 턴 상한, CacheKey.

### 2.2 reasoning은 대상 provider가 만든 것만 남긴다 (keep)

판정은 지금처럼 `fileProvider.accountRequest` 한 곳에서, 보낼 요청의 items 사본에만 한다. agent의 `Conversation.Items`와 `model_request` events는 모든 reasoning을 그대로 둔다(대화는 events에서 다시 만드므로 여기서 빼면 다음 턴부터 지운 것과 같아진다, 1-4).

- **출처 함수.** `reasoningOwner(raw json.RawMessage) string`: `type`이 `thinking`·`redacted_thinking`이면 `claude`. `type`이 `reasoning`이고 `id`가 `rs_` + 8-4-4-4-12 소문자 hex UUID면 `xai`. 그 밖의 `type` `reasoning`은 `codex`. 판정할 수 없으면(raw가 object가 아님, `type` 없음) `""`.
- **CacheKey 기록을 provider별로 나눈다.** `accountCache`에 `Accounts map[string]string`(JSON `accounts`, provider → 그 CacheKey에서 그 provider로 마지막에 보낸 계정)과 `SwitchedProviders []string`(JSON `switched_providers`, 그 CacheKey에서 계정이 바뀐 적이 있는 provider, 정렬, 중복 없음)을 더한다. `Model`·`Account`는 마지막 요청 값으로 계속 쓴다. `Switched` 필드는 읽기만 하고 새로 쓰지 않는다(아래 이전 기록).
- **계정 전환 (provider별).** 요청 provider P, 계정 a에 대해: (1) `Accounts[P]`가 있고 a와 다르면 P를 `SwitchedProviders`에 넣는다. (2) `Accounts[P]`가 없는데 이번 요청 items에 출처가 P인 reasoning이 있으면 그 reasoning을 만든 계정을 알 수 없으므로 P를 `SwitchedProviders`에 넣는다(기록이 만료됐거나, 같은 CacheKey의 다른 provider·compaction delta 요청이 기록을 먼저 만든 경우 모두). 그 뒤 `Accounts[P]=a`. 다른 provider로 가는 것, 같은 provider 안에서 모델만 바뀌는 것은 전환이 아니다(1-4: 모델 변경은 받아들였다). **compaction delta 요청은 기록을 쓰지 않는다**: `req.Instructions == agent.CheckpointInstructions`인 요청(`core/agent/compaction_run.go` `checkpointRequest`, 같은 CacheKey)은 reasoning 없이 만들어지므로 대화에 남은 reasoning의 출처 계정에 대한 증거가 아니다. 이런 요청에도 items 필터(아래)는 그대로 걸고, `Accounts`·`SwitchedProviders`는 읽기만 한다. 그래서 기록이 만료된 뒤 같은 provider의 새 계정으로 delta가 먼저 가도, 이어지는 본 요청이 옛 reasoning을 가지면 (2)로 전환이 된다.
- **요청 items.** 대상 P의 요청에서 reasoning item은 `reasoningOwner(raw)==P`이고 P가 `SwitchedProviders`에 없을 때만 남긴다. Claude 대상은 계정 전환이어도 자기 `thinking`을 남기는 지금 동작을 유지한다(`SwitchedProviders`를 Claude에는 적용하지 않는다). reasoning이 아닌 item은 모두 남긴다.
- **이전 기록.** `accounts`가 없는 기존 기록은 읽을 때 다음으로 바꾼다: `switched`가 true면 `SwitchedProviders`=`["codex","xai"]`(지금처럼 보수적). false이고 `model`이 있으면 `Accounts[<account의 provider 머리>]=account`. `model`이 없으면 빈 기록이다. 그 밖의 경우는 위 (2)가 다룬다(기록이 통째로 없을 때의 지금 규칙 "reasoning이 있으면 전환됨"이 provider별로 바뀐 것이다). 기록은 다음 쓰기 때 새 모양으로 저장하고 `switched` 키는 더 쓰지 않는다.
- **바꾸지 않는 것:** 7일 만료, 저장 위치(`accounts.state`의 `cache_keys`), 계정 고르기·모델 체인 fallback 순서, Claude 대상의 Responses reasoning 제거, 예산의 모델 전환 첫 입력 제외(§17.15).
- **문서.** `docs/core/design/17-14-accounts.md`의 "같은 run을 이어 가기" 단락과 `docs/core/design/17-15-model-chain.md`의 "reasoning item" 단락을 이 규칙으로 고치고 이 설계와 1-4의 관측을 참조한다.

### 2.3 설계자 이어 가기 조건을 넓힌다

[design-chat-flow §3.1](../../docs/design/design-chat-flow.md)을 다음으로 바꾼다.

- **조건 2 (실패 턴).** P를 "id가 T보다 작고 kind가 review가 아니며 error가 `설계자가 답하지 못했습니다`로 시작하지 않는 턴 중 가장 큰 것"으로 정한다. 그 사이의 실패 턴들(P보다 크고 T보다 작은 non-review 실패 턴)은 `missed`로 모은다. 실패 턴의 run 대화는 쓰지 않는다(실패 원인이 대화일 수 있다는 지금 이유를 지킨다). P가 없으면 지금처럼 새 packet이다.
- **조건 4 (provider) 삭제.** provider가 달라도 이어 간다. reasoning은 2.2가 요청마다 정리한다. `PriorTarget`은 지금처럼 P run의 마지막 응답 target이다(예산의 전환 첫 입력 제외가 쓴다).
- **조건 6 (이미지) 바꿈.** 이번 턴의 이미지는 이어받기 메시지와 같은 user item의 `Images`로 붙인다. 넣을 이미지는 지금 `designTurnMessage`가 첨부 예산으로 고르는 `included` 중 text가 아닌 것이다(새 packet의 `designPacket`과 같은 기준). 요청 전체 이미지 상한(design-chat-ui §2·§3: 20개·15 MiB, `designer_packet.go`의 `designImageBytes`)은 이어 갈 때도 지킨다: 복원한 대화 items에 이미 있는 이미지와 이번 턴 이미지의 개수·바이트 합이 상한을 넘으면 이어 가지 않고 새 packet으로 시작한다(새 packet은 지금처럼 오래된 이미지부터 뺀다). WARN reason은 `images over request limit`이다. `inputChars`는 이미지를 세지 않으므로 이 판정은 `ContinuationFits`와 따로 한다.
- **이어받기 메시지(§3.3).** `missed`가 있으면 `## Message` 앞에 `## 답하지 못한 메시지` 절을 넣고, 턴마다 `- <턴 created_at RFC3339>: <text>`를 시간 순으로 쓴다. 실패 턴에 첨부가 있으면 그 줄 끝에 `(첨부 <n>개는 다시 보내지 않았다)`를 붙인다. `# Turn` 제목·나머지 절 순서는 그대로다.
- **agent.** `agent.Spec`에 `RoundImages []codex.Image`를 더한다. `Run`에서 `RoundMessage`를 붙일 때 그 item의 `Images`로 넣는다. 다른 역할은 비워 두므로 동작이 같다.
- **조건 5(창에 들어감)** 판정은 그대로이며 이미지는 판정 대상이 아니다(지금 새 packet의 이미지 예산 기준을 따른다).
- 이어 간 run은 지금처럼 `continuationNote(P.RunID)`를 남긴다. 새로 시작하는 나머지 이유(run 없음, events 없음, base 없음, 창 초과, ChangedFiles 오류)와 WARN 줄은 그대로다.

### 2.4 화면 (`cmd/theora/console/design.js`, `console.css`)

- `paintProgress`의 `'설계자 차례를 기다리는 중'`을 `'시작하는 중'`으로 바꾼다.
- `thread`: 답의 시각(`answer.clock`)을 따로 두지 않고 메타 `<small>` 맨 앞에 넣는다. 메타가 있으면 `<small>${answer.clock} · ${model} · …</small>`, 없고 시각만 있으면 `<small>${answer.clock}</small>`.
- `turnRequest`: 내 메시지는 `<div class="design-user-row">${clock}<p class="design-message">…</p></div>`로 시각을 말풍선 왼쪽에 둔다(첨부 줄은 그 아래 그대로). 리뷰·지적 반영 줄은 `<p>${label} ${clock}</p>`로 같은 줄에 둔다.
- `console.css`: `#design-thread time{display:block;…margin-top:6px…}`를 `#design-thread time{color:var(--muted);font-size:11px;font-variant-numeric:tabular-nums}`로 바꾸고 `.design-user-row{display:flex;align-items:flex-end;justify-content:flex-end;gap:6px;max-width:100%}`를 더한다. `.design-message`의 `max-width:80%`는 그대로다.
- 바꾸지 않는 것: 날짜 구분선, `<time>`의 `datetime`·`title`, `data-message` anchor(읽기 위치 계약), 진행 표시의 나머지.

## 3. Task

1. **`parallel-designers` — 대화마다 설계자 run을 따로 동시에 돌린다** — 2.1. 완료 조건 (`core/engine`, 기존 designer 테스트 fixture의 scripted provider로):
   - `TestDesignersRunPerChat`: 대화 두 개에 pending 턴이 하나씩 있을 때 한 tick 뒤 두 턴 모두 `run_id`가 있고 두 run이 동시에 `running`이며 worktree가 각각 `designer-<chat>`이다. 한 대화의 run이 끝나도 다른 대화의 run은 계속된다.
   - `TestDesignerStopOnlyThatChat`: 두 대화가 도는 중 한 대화의 턴을 정지하면 그 job만 취소되고 다른 대화의 run은 `succeeded`로 끝난다.
   - `TestDesignerResetRemovesChatTrees`: `designer`·`designer-3`·`designer-7` worktree가 있는 상태에서 reset 뒤 모두 없다.
   - `core/store` `TestPendingDesignTurnsPerChat`: 대화 A·B에 pending 턴이 하나씩(B가 먼저), 대화 C에 오류 턴, 등록된 대화 D에 pending 턴이 있을 때 B·A 턴 둘을 그 순서로 준다.
   - `core/gitops` `TestDetachedTreeNames`(`maestro_test.go`, 실제 임시 Git 저장소): `designer-3`·`designer-12` detached worktree를 만들고 지울 수 있고, `designer-0`·`designer-03`·`designer-x`·`designer-`는 만들기와 지우기가 모두 거부된다. 기존 이름(`maestro`·`designer`·`retro`) 사례는 그대로 통과한다.
   - 기존 테스트 갱신: designer·design 테스트의 `designTree()` 호출을 `designTree(chat)`으로, `TestBackgroundStartWiring`(`background_start_test.go:112`)의 designer 행을 새 시작 코드(지역 슬롯 + `e.designers[`)로, `background_jobs_test.go`의 슬롯 목록(`:45,91`)과 `background_start_test.go`의 `&e.designer` 사용(`:27–98`)을 다른 슬롯이나 map 사례로 바꾼다. 단언하던 동작(슬롯 게시 뒤 실행, 결과 한 번 수거, 취소 수거)은 그대로 단언한다.
   - 변경 허용 경로(경로 접두): `core/engine/designer`(designer*.go와 그 테스트), `core/engine/design_`(design_*_test.go의 `designTree` 호출과 `e.designer` 슬롯 관찰만: `design_request_test.go:130`, `design_review_register_test.go:75,247` 등은 그 chat의 `e.designers` 항목 관찰로 바꾸고 재실행 금지 단언은 유지한다), `core/engine/background_start_test.go`, `core/engine/background_jobs_test.go`, `core/engine/types.go`(슬롯 필드 선언만), `core/engine/rebuild.go`, `core/engine/scheduler.go`, `core/gitops/maestro.go`, `core/gitops/maestro_test.go`, `core/store/design_chats.go`, `core/store/design_chats_test.go`, `docs/design/designer-chat.md`(worktree 단락: `designer-<chat>`·대화마다 run 하나·동시 실행, 이 설계 참조). touches: 같은 경로.
   - brief — 왜: 설계자 job이 엔진 전체에 하나뿐이라 다른 대화의 답이 끝날 때까지 새 턴에 run이 붙지 않는다. 무엇을: 대화마다 run 하나를 동시에 돌리고 worktree를 대화마다 나눈다. 어떻게: `e.designer`를 chat id map으로, `designTree`에 chat을 받게 하고 store가 대화마다 가장 오래된 pending 턴을 준다.
2. **`reasoning-keep` — 대상 provider의 reasoning만 남겨 보낸다** — 2.2. 완료 조건 (`cmd/theora`):
   - `TestReasoningOwner`: 1-4의 실제 모양(Codex `{"type":"reasoning","id":"rs_<50 hex>","content":[],"summary":[],"encrypted_content":"…"}`, xAI `{"type":"reasoning","id":"rs_<UUID>","status":"completed","summary":[],"encrypted_content":"…"}`, Claude `thinking`·`redacted_thinking`, 깨진 raw)에 대해 `codex`·`xai`·`claude`·`""`.
   - `TestFileProviderKeepsOwnReasoning`: CacheKey 하나로 codex(모델 A) → claude → codex(모델 A) → codex(모델 B) → xai 순서로 보낸다. 각 요청은 Codex·xAI·Claude reasoning이 섞인 같은 items를 갖는다. claude 요청에는 Claude reasoning만, codex 요청(모델 B 포함)에는 Codex reasoning만, xai 요청에는 xAI reasoning만 남고 reasoning이 아닌 item은 모두 남는다. 넘긴 `req.Items` slice와 그 원소는 바뀌지 않는다. `accounts.state`의 그 CacheKey에 `accounts`가 claude·codex·xai 세 provider의 계정이고 `switched_providers`가 비어 있다.
   - `TestFileProviderAccountSwitchPerProvider`: 같은 CacheKey에서 codex 계정이 `codex` → `codex-2`로 바뀌면 그 뒤 codex 요청은 Codex reasoning을 모두 빼고(`switched_providers`=`["codex"]`), 같은 CacheKey의 xai 요청은 xAI reasoning을, claude 요청은 Claude reasoning을 그대로 남긴다. 만료된 기록 사례 둘: (i) 계정 `codex`가 만든 Codex reasoning이 있는 대화에서 기록 없이 `codex-2`로 compaction delta 요청(`Instructions`=`agent.CheckpointInstructions`)이 먼저 가면 기록이 생기지 않고, 이어지는 `codex-2` 본 요청은 codex를 `switched_providers`에 넣고 옛 Codex reasoning을 뺀다. (ii) Codex reasoning이 있는 대화에서 기록 없이 claude 요청과 reasoning 없는 compaction delta 요청(같은 CacheKey)이 먼저 가서 `accounts`에 claude만 생긴 뒤 codex 요청이 가면, codex가 `switched_providers`에 들어가고 Codex reasoning을 뺀다.
   - `TestFileProviderOldCacheRecord`: `accounts` 없는 기록 세 가지 — `switched:true` → codex·xai 요청이 Responses reasoning을 모두 뺌, `switched:false`·`model` 있음·`account:"codex"` → codex 요청이 Codex reasoning을 남김, `model` 없음 + Responses reasoning 있는 요청 → 그 출처 provider가 `switched_providers`에 들어가고 뺌.
   - 기존 테스트 갱신: `TestFileProviderDropsReasoningOnModelSwitch`(`model_reasoning_test.go`)는 이름을 `TestFileProviderKeepsReasoningOnModelSwitch`로 바꾸고, 모델만 바뀐 codex 요청이 자기 reasoning을 남기는 것으로 단언을 바꾼다(Claude 단언과 old-key 단언은 그대로). `account_reasoning_test.go`는 요청에서 reasoning이 빠지는지의 동작 단언을 그대로 두고, 저장 상태 단언(`:118`·`:151`·`:195` 근처의 `cache.Switched`)을 `accounts`·`switched_providers` 값으로 바꾼다. xAI 대상 사례의 reasoning raw는 xAI 모양(UUID id)으로 고친다.
   - 변경 허용 경로: `cmd/theora/account_state.go`, `cmd/theora/account_reasoning_test.go`, `cmd/theora/model_reasoning_test.go`, 새 `cmd/theora/reasoning_owner_test.go`, `docs/core/design/17-14-accounts.md`, `docs/core/design/17-15-model-chain.md`. touches: 같은 경로.
   - brief — 왜: CacheKey의 계정 기록이 provider를 가리지 않아 provider·모델만 바뀌어도 Codex·xAI 요청이 자기 reasoning까지 영구히 빼고 prefix cache를 잃는다. 무엇을: 요청마다 대상 provider가 만든 reasoning만 남기고, 계정 전환은 provider별로 판정한다. 어떻게: `accountRequest`에 raw 모양으로 출처를 가리는 함수와 provider별 계정 기록(`accounts`·`switched_providers`)을 더한다. agent items와 events는 그대로다.
   - 운영자 승인(T-433, 2026-10-15): gate run 5034·5046의 실패는 `TestE2EMaestroRepliesToTell`(`tell_test.go:124` no reply, `:82` context deadline exceeded)뿐이며 같은 시간대 다른 Task의 gate(5032·5048)도 같은 실패를 냈다. gate가 겹쳐 `cmd/theora` 패키지가 186–322 s로 느려졌을 때 30초 hang guard 안에 tell 7회가 끝나지 못한 것이다. `cmd/theora/tell_test.go`를 변경 허용 경로에 더하며(touches는 그대로), 범위는 이 테스트의 context deadline을 2분으로 올리는 한 줄뿐이다. 단언·round 수·tick은 바꾸지 않는다.

3. **`continue-more` — 이미지·provider 변경·실패 뒤에도 대화를 잇는다** — 2.3. deps: `parallel-designers`(같은 engine 파일), `reasoning-keep`(provider 변경을 이어 가려면 2.2가 먼저 있어야 한다). 완료 조건:
   - `core/agent` `TestRoundMessageImages`: `Prior`·`RoundMessage`·`RoundImages`를 준 run의 첫 요청에서 마지막 item이 그 text와 이미지를 가진 user message다. `RoundImages`가 비면 지금과 같은 item이다.
   - `core/engine` `TestDesignerContinueFresh`의 `provider`·`image`·`delta-B` 모드를 continued 쪽으로 옮긴다(`continued := mode == "limit" || mode == "stopped" || mode == "delta-A" || mode == "provider" || mode == "image" || mode == "delta-B"`). 나머지 모드의 단언은 그대로다.
   - `TestDesignerContinueImage`: 이미지 첨부 턴의 요청에서 마지막 item이 `# Turn`으로 시작하는 text와 그 PNG를 가진 user message이고 `continued_from`이 P run이다.
   - `TestDesignerContinueAfterFailed`: 성공 턴(run A) → 실패 턴(`설계자가 답하지 못했습니다 (internal_error).`, 첨부 1개) → 이번 턴. 요청의 첫 item들이 run A의 대화이고, 마지막 메시지에 `## 답하지 못한 메시지`와 실패 턴 text, `(첨부 1개는 다시 보내지 않았다)`가 `## Message`보다 앞에 있으며 `continued_from`이 run A다. 실패 턴만 있고 그 전에 성공 턴이 없으면 지금처럼 새 packet과 WARN이다(`failed` 모드 그대로).
   - `TestDesignerContinueImageLimit`: 직전 run의 대화 items(request event)에 이미지 18개가 있고 이번 턴에 이미지 3개를 붙이면 이어 가지 않고 새 packet(이미지 20개 이하)과 WARN `images over request limit`이다. 직전 대화에 이미지 2개·이번 턴 1개면 이어 간다. 바이트 상한도 한 사례로 본다(직전 14 MiB + 이번 2 MiB → 새 packet).
   - 변경 허용 경로: `core/agent/types.go`, `core/agent/loop.go`, 새 `core/agent/round_images_test.go`, `core/engine/designer_continue.go`, `core/engine/designer_continue_test.go`, `docs/design/design-chat-flow.md`(§3.1 조건 2·4·6, §3.3 메시지 절). touches: 같은 경로.
   - brief — 왜: 설계자는 이미지 턴·provider 변경·직전 실패 턴에서 새 packet으로 시작해 읽은 파일과 tool 기록을 잃는다. 무엇을: 셋 다 이어 간다: 이미지는 이어받기 메시지에, provider 변경은 reasoning-keep에 맡기고, 실패 턴은 마지막 성공 턴에서 이어 실패한 질문을 붙인다. 어떻게: `designPrior`의 조건 2·4·6을 바꾸고 `agent.Spec.RoundImages`를 더한다.
4. **`inline-clock` — 시각을 메시지·답 줄에 붙이고 문구를 고친다** — 2.4. 완료 조건 (`cmd/theora`, 콘솔 텍스트 검사):
   - `TestConsoleDesignInlineClock`(`console_design_test.go`): `design.js`에 `design-user-row`가 있고 `thread`의 답 메타 `<small>`이 `${answer.clock}`으로 시작한다. `${answer.clock}<small>` 형태가 없다. `console.css`에 `#design-thread time{display:block`이 없고 `.design-user-row{display:flex;`가 있다.
   - `TestConsoleDesignProgressScreen`(767행 근처)·`TestConsoleDesignScreen`(795행 근처)의 `설계자 차례를 기다리는 중` 단언을 `시작하는 중`으로 바꾼다. `design.js`에 `설계자 차례를 기다리는 중`이 없다.
   - 다른 설계 채팅 테스트(읽기 위치 `data-message`, system 줄 단언 860–867행)는 그대로 통과한다.
   - 변경 허용 경로: `cmd/theora/console/design.js`, `cmd/theora/console/console.css`, `cmd/theora/console_design_test.go`. touches: 같은 경로.
   - brief — 왜: 시각이 메시지·답 아래 따로 한 줄을 차지하고, run이 붙기 전 문구가 무엇을 기다리는지 알 수 없다. 무엇을: 시각을 말풍선 옆·메타 줄 앞에 붙이고 문구를 `시작하는 중`으로 바꾼다. 어떻게: `thread`·`turnRequest`·`paintProgress`와 `#design-thread time` CSS만 고친다.

Task가 넷이라 등록 때 `goal-review`가 붙는다. `inline-clock`은 지금 도는 `chat-input-stability`와 `design.js`·`console.css`가 겹치므로 touches 직렬화로 그 뒤에 돈다. 테스트는 실제 provider 네트워크와 운영 `.theora/`를 쓰지 않는다.
