## 7. 에이전트

에이전트는 주어진 packet과 역할 계약으로 모델을 호출하고, 그 역할에 허용된 tool을 실행해 구조화된 결과를 돌려준다. 작업 선택·attempt·후보 capture·gate·리뷰 배정·병합은 엔진이 소유한다(§4). 모델의 종료 선언만으로 Task를 완료하지 않는다.

### 7.1 Provider 인터페이스

`core/agent`가 소비자 인터페이스 `Provider.Complete(context.Context, codex.Request) (codex.Response, error)`를 정의한다. 요청·응답·Item·ToolSpec·Usage는 `core/codex`의 데이터 타입이다. Codex·Claude·xAI 구현과 테스트 provider가 같은 경계를 만족하므로 루프는 전송 프로토콜이나 자격을 소유하지 않는다(§8).

요청은 model·effort·service tier·instructions·전체 Items·tools·캐시 키를 담는다. Item에는 메시지, reasoning, function_call, function_call_output이 있으며 call id가 호출과 결과를 연결한다. 응답은 Items·상태·오류·실제 provider/model/account·사용량을 돌려준다. `Usage.Input`은 캐시 입력을 포함하고 `CachedInput`은 그 부분집합이다. 사용량과 실행 예산은 구별한다(§7.6).

### 7.2 루프

1. `RequestFrame(&spec)` 하나가 관련성 선택을 마친 계약·tool·skill 사본을 반영한 최종 Instructions·Tools를 만들고 준비된 Spec에 고정한다(§12.1). 이 Tools가 모델에 보이는 목록이자 실제 호출의 허용 목록이다. 역할별 tool과 look·skill·MCP를 모두 조립한 뒤 `Spec.Without`의 이름을 빼므로 추가 도구도 제외를 우회하지 않는다. 같은 Spec의 이어받기 판정·창 검사·실제 agent loop는 이 사본을 공유하며 계약 파일을 다시 읽거나 도구를 다시 조립하지 않는다. 따라서 판정 뒤 파일이 바뀌어도 비교한 지시·도구와 skill 본문이 실제 실행에서 달라지지 않는다. 요청 대상·창·대화·현재 턴은 고정 사본이 아니라 현재 Spec에서 조립한다. 새 대화이면 packet과 Spec.Images를 첫 user message에만 둔다. 이어 가는 대화이면 기존 Items 뒤에 현재 round 메시지와 RoundImages를 붙인다. 마지막 본 응답의 provider·model·input은 Result.Last에 남긴다.
2. 남은 토큰·시간을 검사하고 필요하면 compaction한다. 활성 Task 입력은 구현자 부모의 첫/다음 본 요청 직전에 id 순으로 각각 `# Task input <id> (<kind>)` user message로 추가한다. 입력이 없는 구현 본 요청도 요청 저장 콜백을 통과하며 요청 참조와 전달 표시는 store의 한 transaction으로 저장한다. 이 잠금 안에서 실행 선택·Task 정지를 다시 확인하고 정지면 interrupted로 끝내 입력을 남기며 송신하지 않는다. 사람 대기와 자식 합류 중 입력 wake도 저장된 선택을 확인하고, 콜백의 typed 중단 원인을 internal_error로 덮지 않는다. 그 밖의 저장 실패에도 송신하지 않는다. 입력 도착으로 진행 중 provider나 도구를 취소하지 않고 refresh·compaction delta·lane·다른 역할은 큐를 소비하지 않는다. 저장 뒤 중단은 기존 요청의 대화 복원으로 같은 메시지를 사용한다(§5.3). 준비 비트가 0이면 새 입력을 추가하지 않는다. 준비된 instructions와 전체 Items로 provider를 호출한다. provider의 서버 측 대화 저장에 의존하지 않는 stateless 요청이다.
3. 요청·응답·사용량을 events에 기록하고 응답 Items를 대화에 붙인다. Sink 저장 오류는 `internal_error`로 run을 끝낸다. 기록되지 않은 성공을 전제로 다음 동작을 하지 않기 위해서다. 모든 본 응답은 판정 여부와 무관하게 model_response의 `Cache.Add`에 정수 비용 합 `input`(Input)·`cached`(CachedInput)·`write`(CacheWrite5m+CacheWrite1h)를 남긴다. Refresh 응답은 같은 기록 함수로 `ka_reads`(1)·`ka_input`·`ka_cached`·`ka_write`를 남기며, checkpoint 응답은 이 비용 합에서 제외한다. 행 키는 실제 응답의 `<provider>/<model>`이다.
   본 응답·Refresh·compaction 응답과 전환 전 Tried·오류 note.provider_tried는 받은 Usage 전체를 직렬화해 `Known`·`CacheWriteTotal`을 보존한다. 비용 합 `Cache.Add`와 run 사용량 합에서는 개별 수치의 제공 여부를 추정하지 않는다. cacheState는 직전 본 응답의 `Usage.Known.Input`이 true였는지도 보관하며 cacheNext와 CacheBasis 이어받기에도 유지한다. 판정 기록의 `PrevInputKnown`은 이 사실이며, Known이 없거나 Input 표식이 false이면 양수 PrevInput도 확인된 분모로 승격하지 않는다. 이 표식은 분석 가용성만 나타내고 예산·끊김·캐시 유지 조건을 바꾸지 않는다.
   직전 본 응답이 있고 그 Input이 4,096 이상이며 두 응답의 CacheTTL이 같을 때 캐시 연속성을 판정해 `Cache`에 `Result`·`GapSeconds`·`TTL`·`PrevInput`·`PrevInputKnown`을 더한다. PrevInput은 직전 본 응답의 Input이다. engine이 넘긴 직전 run의 상태도 같은 기준이며, 성공한 Refresh 뒤 첫 본 응답도 직전 본 요청과 판정한다. 넘길 상태가 없는 첫 응답, 직전 Input이 4,096 미만인 응답, TTL이 달라진 응답과 Refresh는 Result가 없다. 판정한 응답만 follows를 센다. 간격은 직전 본 요청 시작부터 이번 본 요청 시작까지다. 이번 CachedInput이 직전 Input의 절반 미만이면 끊김이며 Add에 `reinput`(Input−CachedInput)을 남긴다. 이유는 이 순서로 처음 맞는 하나다: `compaction` 또는 `prefix`(Instructions·Tools가 다르거나 Items가 직전 요청 Items를 앞에서부터 덜 유지하며, 그 사이 checkpoint가 대화를 다시 썼으면 compaction), `target`(provider·model·account 중 하나라도 다름), `gap_60`(60분 이상), `gap_5_60`(5분 이상), `unknown`. 끊김이 아니면 5분 이상 60분 미만은 `hit_5_60`, 60분 이상은 `hit_60`, 그 밖은 빈 Result다. 빈 Result도 판정이므로 follows에 포함한다.
   성공한 Refresh는 해당 요청의 앞부분(Instructions·Tools·Items)과 실제 송신 target(provider·model·account)·요청 시작 시각을 보관한다. 다음 본 응답의 `CacheTTL`이 `5m`이고 같은 target이며 Instructions·Tools가 같고 Items가 그 Refresh의 Items로 시작하며, 직전 본 요청 시작부터 5분 이상 지났고 마지막 성공 Refresh 시작부터 이번 본 요청 시작까지 5분 미만이며 CachedInput이 양수이면 Add에 `ka_kept_tokens`로 CachedInput을 남긴다. 계정 변경이나 압축은 같은 캐시 항목을 잇지 않으므로 이 조건에 들지 않는다. 이 합은 끊김 판정과 독립이며, 캐시 유지가 없었다면 5분 만료로 다시 들어갔을 앞부분을 뜻한다. TTL이 없는 provider의 자연 적중이나 이미 만료된 Refresh 뒤의 적중을 KA 기여로 세지 않기 위한 조건이다.
   판정의 직전 요청·응답은 `complete`가 보낸 본 응답이다. §7.5의 compaction delta 응답과 checkpoint 요청은 사슬에 들지 않는다. delta를 직전 응답으로 삼으면 간격·target·접두 비교가 실제 대화와 다른 대상을 가리키기 때문이다. compaction 직후 응답은 압축 전 마지막 본 응답과 비교하며 바뀐 접두의 이유를 `compaction`으로 구별한다. 대화 턴 사이의 checkpoint(§20.11)도 사슬 밖이다.
4. 응답의 function_call을 응답에 나온 순서대로 하나씩 실행하고 호출·결과를 기록한다. 고정 Tools에 없는 이름은 역할별 종료·파일·명령 처리 전에 `unknown tool: <name>`으로 거절하며 거부 횟수에 센다. 계약·spec의 후속 변경으로 숨긴 도구가 실행되지 않게 호출 허용 판단도 고정 사본만 쓴다. 독립 호출도 한 응답에 묶을 수 있지만 tool을 병렬 실행하지 않는다. `look` 성공 결과 뒤에는 증거 이름과 이미지를 가진 user message를 하나 붙인다. MCP 결과의 이미지도 내부 바이트 요청으로 `Spec.Look`에 보내고, 성공한 이미지들의 이름과 바이트를 순서대로 담은 user message 하나를 같은 경로에 붙인다. 텍스트와 이미지 이름은 원래 콘텐츠 순서로 도구 결과에 남으며, 서버 텍스트·오류의 비밀은 가리되 엔진이 만든 증거 이름은 메시지와 결과에서 원문으로 유지한다. 비밀이 서버 텍스트와 증거 이름의 경계에 걸치면 텍스트 부분만 가리고 이름은 보존한다. 결과 상한이 이름 중간을 자를 경우 이름 앞에서 잘라 잘못된 식별자가 전달되지 않게 한다. 검사 실패는 이유를 표시하고 다른 이미지는 계속 전달한다. 바이트 요청을 받는 콜백이 없거나 거절하면 이미지 대신 텍스트 표시만 남긴다. 다음 본 응답이 completed로 성공하고 기록되면 그 메시지의 이미지를 비우고 `<이름>을 보였다. 다시 보려면 look{evidence}를 부른다`로 바꾼다. 창 거절·전송 오류·incomplete는 전달 완료가 아니므로 이미지를 유지한다. packet·round의 첨부 이미지는 이 수명 규칙의 대상이 아니다. look 결과와 이미지 메시지는 같은 ToolResult 이벤트에 저장한다. 이미지가 실린 본 요청의 completed 응답은 ModelResponse에 `look_delivered`를 남기며, EventItems는 이를 대화 복원용 전달 표식으로 읽는다. 정상 실행과 재진입은 같은 agent 비공개 정규화 함수에서 표식 앞의 look 이미지를 이름 안내로 바꾸고 표식을 제거한다. 따라서 결과 저장 직후 중단되어도 미전달 이미지는 다음 요청에 남고, completed 응답 저장 직후 중단되어도 이미 전달한 이미지를 다시 보내지 않는다. checkpoint·Refresh는 전달 표식을 만들지 않으며, 저장된 요청 원문은 이 전환으로 바꾸지 않는다.
5. 역할의 종료 tool이 검증을 통과하면 끝낸다. 일반 tool 오류·종료 인자 오류는 tool 결과로 돌려주고 계속한다. implementer의 submit 범위 보완·원인 판정 안내와 lane 합류 안내도 비종료이며, 이 경우 응답의 남은 호출은 실행하지 않고 다음 모델 응답을 받는다.
6. 성공한 쓰기의 규칙 알림을 모아 다음 요청 전에 넣고, 무진전·예산을 검사한 뒤 반복한다.

종료 tool이 `reply` 하나인 designer 대화는 completed 응답에 function_call이 없고 assistant message 글을 이은 값이 공백이 아니면 그 글의 `reply`로 끝낸다. 여러 assistant message는 응답 순서대로 빈 줄 하나로 잇고 thinking·reasoning은 넣지 않으며 원문 공백은 유지한다. 결과는 `Result.Kind = "reply"`, `MaestroResult{Action: "reply", Text}`이며 결정 카드·초안 행동은 없다. 엔진 알림을 넣거나 `empty`를 늘리지 않는다. 모델이 사람에게 쓴 답을 버리면 화면·다음 문맥에서 빠지고 같은 답을 다시 쓰게 되기 때문이다. 그 밖의 역할과 글 없는 응답에는 tool 또는 그 역할의 종료 tool을 §7.3 표의 이름으로 요구하는 엔진 알림(§7.8)을 넣는다. lane은 `submit`만 적는다. 연속 두 번이면 `no_progress`다. `incomplete`는 해당 응답의 마지막 assistant message와 실행하지 않은 호출을 대화에서 빼고 출력을 나누라고 한 번 안내한다. 반복되면 `provider_rejected`다. 실패 상태는 기본 `provider_rejected`, context 초과는 `budget_exhausted`다. 전송 계층의 일시 장애는 `provider_unavailable`, 부모 context 취소는 `interrupted`로 구별한다(§8).

원래 `model_response` event는 그대로 남긴다. 다음 요청의 대화에서는 성공한 종료 tool·submit 안내 뒤의 미실행 호출과 incomplete의 미실행 호출을 제외한다. 실행하지 않은 호출을 결과 없는 상태로 다시 보내지 않기 위해서다.

implementer·reviewer는 run 시작마다 읽은 MCP 서버 목록에서 이 worktree를 받는 command 서버의 읽기 도구만 연결한다. checker는 serve 응답 뒤 읽은 목록에서 이번 serve origin을 받는 command 서버의 전체 도구를 연결하고, serve가 없으면 연결하지 않는다. 두 범위 모두 RequestFrame 전에 연결하고 run의 모든 반환 경로에서 세션을 닫는다. command 서버는 `Spec.StartMCPCommand`가 지정한 파이프 실행 경계를 쓰며, 지정하지 않으면 `agent.StartMCPCommand`가 `gate.StartPipe`로 실행한다. checker 조립도 같은 기본 실행기를 명시한다. 실행 경계는 스트림과 종료 함수를 돌려주고 연결·호출과 Stop은 agent가 소유한다. 연결·도구 목록 실패는 비밀을 가린 서버별 note로 기록하고 해당 서버 없이 계속한다. 엔진이 이미 연 대화 세션은 엔진이 닫으며 `Spec.Close`의 lane 정리와는 소유권이 다르다.

implementer의 `delegate`는 엔진의 `Spec.Delegate(ctx, lanes)`를 호출하고 바로 결과를 돌려주는 비종료 tool이다. 검사 거절 문자열은 run을 끝내지 않지만 콜백 오류는 `internal_error`다. `submit`·`ask_user`는 종료 처리 전에 `Spec.Join(ctx)`를 호출하며, 빈 안내일 때만 원래 종료 검증으로 간다. 합류 오류는 부모 context 취소면 `interrupted`, run 시간 한도면 `budget_exhausted`·`Budget: limit`, 그 밖은 `internal_error`다. `Run`은 모든 반환 경로에서 `Spec.Close`를 한 번 호출하고 그 뒤 TempDir를 삭제한다. 루프 context는 먼저 취소되므로 엔진이 lane 종료를 기다린 뒤 파일을 지울 수 있다. Task agent와 lane의 event Sink는 취소와 무관한 30초 기록 문맥을 써서 합류 취소 결과를 저장할 때 원래 interrupted/한도 분류가 단순한 문맥 취소 기록 오류로 바뀌지 않게 한다. 실제 저장 실패는 internal_error다.

부모 구현자의 `wait_answer`는 엔진의 `Spec.WaitAnswer`를 기존 tool 호출·기록·캐시 유지 경계 안에서 호출한다. callback이 없거나 lane이면 고정 도구 목록에서 제외한다. 인자는 빈 객체만 받으며 남은 질문·검토자 요청도 도착한 입력도 없으면 비종료 tool 오류다. 입력이 이미 있거나 자식 합류 대기 중 도착하면 검토자를 취소하지 않고 바로 돌려준다. 아직 합류하지 않은 자식과 경로 잠금은 부모가 계속 소유한다. 자식이 먼저 완료되면 Join이 소비한 성공·실패 보고를 wait 도구 결과에 담아 다음 부모 요청에 전달한다. 보고가 있으면 비종료로 먼저 확인하게 하며 보고 전달과 단순 종료 대기를 구별한다. wait와 submit·ask_user 모두 합류 오류와 함께 받은 보고도 tool_result에 보존하고 오류 분류는 유지한다. 입력 도착·보고 안내 뒤에는 남은 호출을 버리고 다음 본 요청의 Task 입력과 보고를 읽는다. 사람 기한 만료만 `Result.Kind = "answer_wait"`의 정상 반환으로 끝내고 submit·needs_input으로 바꾸지 않는다. 취소·실행 한도와 기록 실패는 다른 도구와 같은 분류를 유지하고 모든 반환에서 Close·임시 파일 정리를 마친다. 활성 입력의 `ask_reviewer`는 작성 run·call_id의 질문 원천 seq를 즉시 돌려주는 비종료 도구이며 같은 응답의 다른 도구도 계속 실행한다. 답은 다음 본 요청의 Task 입력으로 전달한다.

implementer의 tool 호출 처리에는 캐시 유지 worker를 둔다. 마지막 본 응답의 `CacheTTL`이 비어 있지 않고 context가 살아 있을 때만 ToolCall 기록 뒤 시작해 tool 실행·`delegate`의 lane 대기·`submit`·`ask_user`의 Join 대기를 포함하며, 모든 정상·오류·취소 경로에서 finishCall 전에 cancel하고 join한다. 이 대기는 끝난 뒤 같은 대화를 잇기 때문에 tool 처리가 5분을 넘겨 다음 본 요청이 접두 전체를 다시 쓰지 않도록 마지막 요청 시작부터 `cacheRefreshInterval = 4분 30초`마다 접두를 읽는다. 성공하면 그 refresh 요청 시작부터 간격을 다시 잰다. 마지막 본 요청의 Instructions·Items·Tools·CacheKey·RunID를 그대로 쓰고 Provider·Model·Effort·ServiceTier·CacheTTL은 마지막 본 응답 값으로, Fallback은 nil, Refresh는 true로 보낸다(§8.2). 요청은 참조 압축으로 기록하고, 응답은 Items를 버리고 Refresh 표시와 사용량을 model_response에 남긴다. provider 오류·failed·ErrRefreshSkipped·진행 중 호출의 취소는 `cache_refresh_error` note 뒤 무시하고 그 호출 처리의 worker를 끝내며 즉시 다시 보내지 않는다. 요청 참조 직렬화·요청/응답/note 저장 실패는 무시하지 않고 cancel·join 결과로 호출자에게 전달해 `internal_error`로 run을 끝낸다. 기록되지 않은 요청·응답이나 오류를 전제로 다음 tool 결과·본 요청·종료를 진행하지 않기 위해서다. designer·assistant·maestro·reviewer·cause·curator와 compaction delta에는 이 worker를 두지 않는다. 구현자 tool 처리 중에는 worker만 Sink·요청 기록을 쓰며, lane은 자기 Sink를 쓴다. 시작 여부는 provider별 설정이 아니라 마지막 본 응답의 `CacheTTL`로 정한다. TTL이 있는 캐시만 그 시간에 만료되며, 모든 요청이 지나는 provider 송신 한 곳이 TTL을 정하므로 engine·agent에 provider 목록이나 별도 켜짐 함수를 두지 않는다(§8.2).

Sink가 없는 agent 실행은 비용 누계를 기록할 수 없으므로 캐시 유지 전송도 시작하지 않는다.

모든 캐시 유지 worker(도구 대기·Task·대화방)는 마지막 본 요청의 응답 Input을 I, `codex.CacheRates(provider, model)`의 읽기·쓰기 배수를 r·w로 삼아 비용 예산 `(w − r) × I`를 쓴다. 이는 캐시가 만료돼 한 번 다시 쓸 때 더 내는 입력 비용이다. 표에 없는 모델의 TTL 응답은 r 0.1·w 1.25로 센다. 마지막 본 요청 뒤 기록된 Refresh 요청·응답 쌍으로만 누계하므로 worker 전환·엔진 재기동에도 같은 원본의 누계가 이어지고 새 본 요청만 예산을 새로 연다.

Refresh 응답에 사용량이 있으면 비용은 `CachedInput × r + (CacheWrite5m + CacheWrite1h) × w + (Input − CachedInput − CacheWrite5m − CacheWrite1h)`다. 응답이 없거나 사용량이 없으면 최대 비용 `w × I`로 센다. 다음 Refresh는 `누계 + r × I ≤ 예산`일 때만 보낸다. 모두 적중하면 `floor((w − r) / r)`번이며 마지막 전송이 다시 쓰기이거나 결과를 모르면 그 한 번의 최대 비용만큼 예산을 넘을 수 있지만 이후에는 보내지 않는다. 전체 비용의 상한은 `예산 + w × I`다. 엔진 worker는 `cache refresh stopped: cost cap` WARN(run·task 또는 chat·refreshes·spent·budget)을, 도구 worker는 비용 상한 note를 남기고 끝낸다. 시간 대신 비용으로 제한하여 긴 대기를 잇되 사용자가 답을 못 보고 지나쳐도 무한히 과금하지 않는다.

비용과 별개로 같은 원본 뒤의 Refresh가 failed·ErrRefreshSkipped이거나 소유자 없이 응답이 없으면 그 원본으로는 다시 시작하지 않는다. 살아 있는 worker는 자기 실패에서 끝내고, 뒤의 도구 호출·Task worker·반복 wake·재기동도 저장된 요청·응답 쌍의 실패를 따른다. 진행 중인 정상 Refresh는 그 소유 worker가 기다리므로 응답 없는 과거 전송으로 취급하지 않는다. provider Client는 Refresh를 재전송하지 않는다(§8.2). 기록되지 않은 전송 비용이나 반복되는 실패로 예산이 새는 것을 막기 위한 규칙이다.

설계 대화에는 `ChatBoundary` steer 검사와 본 요청의 공개 답변·생각 요약 stream observer가 연결된다. 끝난 tool 결과까지만 남기는 경계·preview·최종 저장은 §20에서 정한다. checkpoint 요청에는 이 observer를 붙이지 않는다.

### 7.3 Tool

tool의 제공 여부와 호출 허용 여부는 RequestFrame의 고정 목록으로 먼저 제한하고 인자·경계 검증은 역할별 실행 분기가 소유한다. 계약이나 skill·저장소 글이 새로운 권한을 주지 않는다. 보안상 이유와 실행 환경은 §13, 역할의 판단 기준은 §12를 참고한다.

#### 파일·명령 경계

저장소 파일 tool은 worktree 상대 경로만 받는다. 절대 경로·부모 탐색·`.git`·`.theora` 경로와 링크를 통한 경계 탈출을 거부하며, 실제 경로 검사와 `os.Root` 접근으로 검사 뒤 디렉터리가 바뀌는 경우도 제한한다. 거부는 사유가 있는 `tool_denied` 결과이며 run은 계속하지만 같은 run에서 열 번 누적되면 실패한다. 읽기·인자 오류와 권한 거부를 구별한다.

대상이 없으면 결과는 `tool_error: not found: <인자 경로>; <가장 가까운 존재 상위 디렉터리> has <list_dir 이름 최대 100개 배열>`이며 경로·디렉터리·이름 값은 모두 JSON 문자열이라 쉼표·따옴표·제어 문자가 든 이름도 한 줄로 남는다. 상위 디렉터리는 작업 루트 상대 `/` 구분으로 `/`로 끝나며 루트는 `./`, `{tmp}` 경로는 dir 앞에 `{tmp}/`를 붙인다. 이름이 100개를 넘으면 배열 뒤에 ` and <N> more`를 붙인다. 안내를 만들 수 없으면(상위 탐색·목록 읽기 실패) `; … has …`를 뺀다. 이 안내는 덧붙임이므로 not-found 결과는 그대로 `tool_error`이고 거부 횟수에 세지 않는다.

implementer·checker의 `read_file`·`list_dir`·`write_file`·`edit_file`·`delete_file`에는 정확히 `{tmp}` 또는 `{tmp}/` 접두인 경로만 run 전용 TempDir로 푸는 예외가 있다. 같은 문법·링크·Root 경계를 적용한다. TempDir가 없거나 다른 역할이 쓰면 오류다. `{tmp}x`·`{TMP}/a`는 이 예외가 아니며 search에도 적용하지 않는다. checker의 파일 쓰기·치환·삭제는 `{tmp}`만 허용하고 worktree 쓰기는 `tool_denied`로 거부한다. 임시 쓰기는 작업 파일의 allowed·테스트 삭제 감시에서 제외한다. 실행용 임시 파일은 이곳에 만들고 다 쓰면 지운다. 엔진도 run 종료 때 정리하므로 후보에 실행 스크립트나 임시 데이터가 섞이지 않는다.

worktree의 `write_file`·`edit_file`·`delete_file`은 실제 경로 검사 뒤 쓰기 전에 `Spec.Locked(rel)`로 lane 소유권을 검사한다. 잠긴 경로는 `tool_denied`로 거부하고 열 번 누적 제한에 센다. 부모는 합류 전 열린 lane의 paths 안, lane은 자기 paths 밖을 잠그므로 같은 worktree의 덮어쓰기를 막는다. 읽기와 `{tmp}` 쓰기는 잠그지 않는다. `CheckLanePaths`는 각 path에 임시 경로 거부와 worktree 경로 문법 검사를 적용한다.

implementer의 `run`은 argv 인자를 검증하고 `{tmp}`를 확장한 뒤 실행 파일과 Git 하위 명령을 검사한다. shell 문자열이 아니며 cwd는 worktree다. 실행 파일의 마지막 이름을 대소문자 무시하고 `.exe`를 빼서 비교해 직접 `gh`·`theora`와 Git의 `commit`, `push`, `checkout`, `switch`, `reset`, `rebase`, `merge`, `cherry-pick`, `am`, `update-ref`, `symbolic-ref`, `branch`, `tag`, `worktree`, `stash`, `fetch`, `pull`, `bisect`, `revert`를 거부한다. Git 전역 옵션의 값과 첫 하위 명령을 해석하며 모르는 옵션·빠진 값은 수정 가능한 인자 오류다. 고정 거부는 대안과 함께 비종료 결과로 주고 권한 거부에 세지 않되 같은 요청 반복의 무진전 검사는 유지한다. 스크립트·별칭의 내부 호출은 추적하지 않는다. 구현 명령에는 기본 30분의 `tools.run_idle_timeout`을 쓰고 출력이 이어지면 총시간 한도를 붙이지 않는다(§6.1). TMP·TEMP·TMPDIR는 run 전용 경로를 가리키며 기록된 tool_call에는 원래 argv가 남는다. checker는 별도 확인 run의 `Spec.RunAllow`와 내부 총시간을 쓴다. 비서·implementer의 명령 실행은 실행 파일 없음(`exec.ErrNotFound`)일 때만 `gitops.RefreshPath`로 설치된 도구의 Path를 다시 읽고 같은 argv·cwd·실행 옵션으로 한 번 다시 실행한다. 비서의 허용 명령과 Ask 승인 뒤 명령은 주입된 `Assistant.Command`가 있어도 같은 `commandExecutor` 경계를 거친다. 주입 함수가 없으면 기본 executor만 사용하여 재시도를 중첩하지 않는다. 비서의 권한 판정·승인은 명령 실행 전에 한 번만 한다. 갱신 오류는 최초 실행 오류와 함께 반환하고, 두 번째 실행 실패는 그 오류를 반환한다. 그 밖의 실패는 재실행하지 않으며 gate 자체의 실행 환경·run_allow는 바꾸지 않는다.

관리형 직접 `run`의 검증과 권한 판정 뒤에는 실제 cwd·자식 환경으로 `config.GoBuildArgs`를 호출한다(§11.1). Theora 소스의 직접 컴파일만 경로 없는 컴파일과 실제 계약 루트 링크를 조합하며, 다른 프로젝트·명령과 스크립트 내부는 바꾸지 않는다. tool_call에는 선언 argv가 남고 기존 실행기에는 준비된 실제 argv를 넘긴다. gate의 실제 명령 보고와 checks 근거 표기는 §6을 따른다. 안전하게 준비할 수 없는 명령은 실행 전 오류로 반환한다.

librarian은 worktree 전체를 읽고 `docs/wiki/` 아래만 쓰며 `docs/wiki/human/` 아래의 생성·수정·삭제는 거부한다. 쓰기 경계는 `checkFileWrite`의 역할별 판정에서 실제 경로에도 적용한다. 허용 루트는 철자 그대로의 `docs/wiki/`이며 대소문자나 끝 점·공백을 정규화해 별도 루트에 쓰기를 허용하지 않는다. human의 대소문자·끝 점·공백 별칭은 거부에만 사용한다. `{tmp}` 예외와 `run`은 제공하지 않는다. 위키 제출의 형식·링크·사람 파일 보호 검사는 §12.11을 따른다.

#### 개발 보조물 후보

implementer와 그 lane은 `save_skill`·`save_tool`로 개발 보조물을 worktree와 run 임시 폴더 밖의 작성자 소유 후보로 저장한다. 엔진이 프로젝트·Goal·Task·attempt·작성 run에 묶인 `<project>/.theora/agent-assets/<goal>/<task>/a<attempt>/<owner-run>/`을 정하므로 모델은 소유자나 홈 경로를 선택할 수 없다. 부모와 lane은 서로 다른 소유자를 쓰고 다른 Task·attempt도 분리한다. 후보는 실패·정지 때 run TempDir처럼 삭제하지 않으며 저장만으로 홈에 게시하거나 제품 diff에 넣지 않는다.

`save_skill`은 알려진 역할과 기존 Skill의 이름·한 줄 1–200 rune 설명·1–16,000 rune 본문을 검사한다. 역할은 실행 권한을 늘리지 않는다. 계약 skill이나 내용이 다른 홈 skill과 이름이 충돌하면 덮지 않고 오류다. `save_tool`은 같은 이름·설명 문법과 UTF-8 파일 묶음을 받는다. 파일은 묶음 상대 경로여야 하며 중복·대소문자 별칭·절대 경로·상위 이동·링크·특수 파일·메타데이터 경로를 거부한다. 엔진 소유 `tool.json`을 입력으로 덮을 수 없고 바이너리 업로드·설치기·새 Go 모듈은 허용하지 않는다.

완성 파일과 정렬된 경로·바이트의 SHA-256을 임시 위치에서 준비한 뒤 후보로 공개한다. 같은 소유자와 이름의 내용 변경은 새 digest를 만들어 이전 후보를 바꾸지 않는다. 실패한 저장은 부분 후보를 공개하지 않으며 성공 note에는 엔진이 확인한 소유·종류·이름·digest를 기록한다.

`{assets}`는 구현자에게 해당 attempt 작성자의 후보만 읽는 별칭이며 이어가는 부모 구현 run은 같은 소유자의 후보를 읽는다. 독립 검토자에게는 packet이 지정한 고정 snapshot의 읽기 전용 경로로 제공하며 후보 작성·수정·실행 권한을 주지 않는다. lane은 자기 후보만 쓴다. `{tools}` 목록은 이름·설명·출처와 후보 digest를 제공한다. `{tools}/<name>/...`는 작성자 후보 또는 홈 공용 도구의 제한된 읽기·목록과 정확히 일치하는 run argv 인자에 쓴다. 같은 이름의 후보가 하나이면 우선 사용하고 여러 digest이면 `{tools}/<name>/<digest>/...`로 지정한다. 미완성 게시 디렉터리는 후보 이름 아래의 임시 위치에서만 숨기며 완성된 묶음이나 공용 도구 안의 같은 접두 파일은 사용할 수 있다. 일반 파일 쓰기는 두 별칭에 허용하지 않고 다른 소유자·부모 이동·링크를 통해 경계를 넘지 않는다. 공용 도구는 원래 run 권한이 있는 역할만 실행하며 기존 Git 명령 보호와 worktree·임시 쓰기 경계는 유지한다.

#### 저장소 tool

| tool | 역할 | 인자와 동작 |
| --- | --- | --- |
| `read_file` | implementer·reviewer·cause·advisor·maestro·designer·retro·checker·librarian | `path`, `offset?`, `limit?` 또는 저장소 tool의 `paths`(문자열 1–20개). path·paths는 배타이고 paths와 함께 준 offset·limit은 파일마다 같은 값으로 적용한다. offset은 1부터, limit 기본·최대 2,000이다. 경로·전체 줄 수·실제 표시 범위 머리와 번호 줄을 반환하며 파일 사이는 빈 줄 하나다. 빈 범위는 0–0, NUL 포함 파일은 오류다. paths의 개별 오류는 해당 자리에 tool_error/tool_denied 한 줄로 남기고 계속하며 경계 거부는 run 거부 횟수에 센다. |
| `list_dir` | 위 아홉 역할 | `path`. 한 단계만 나열하고 디렉터리에 `/`를 붙인다. 이름은 바이트 순이며 제어 문자가 든 이름은 줄을 JSON 문자열로 써서 그 이름이 두 줄로 갈라지지 않게 한다. |
| `search` | 위 아홉 역할 | `pattern`(Go regexp), `path?`, `glob?`, `max?`(기본 200). 파일:줄:내용을 반환하며 ignore 규칙과 Git 메타데이터 제외를 적용한다. |
| `write_file` | implementer·designer·checker(`{tmp}`만)·librarian(위키만) | `path`, `content`. 파일 생성·덮어쓰기, 상위 디렉터리 생성. |
| `edit_file` | implementer·designer·checker(`{tmp}`만)·librarian(위키만) | `path`, `old`, `new` 또는 저장소 tool의 `edits`(1–20개)와 선택 `path`. 단일 인자와 배열은 배타이며 상위 `old`·`new`는 `edits`와 함께 쓸 수 없다. 항목은 `old`·`new`와 선택 `path` 문자열이고, 항목 `path`가 없으면 상위 `path`를 쓰며 둘 다 있으면 바이트가 같을 때만 허용하고 다르면 아무것도 적용하지 않고 오류다. 상위 `path`도 항목 `path`도 없는 항목은 오류다. 채운 경로는 항목에 쓴 경로와 똑같이 해석·표시한다. old가 그 시점 내용에 정확히 한 번 있을 때만 치환한다. 0회·여러 번이면 오류다. 배열 순서대로 적용하며 첫 실패 뒤는 적용하지 않고 `<path>: not applied`로 남긴다. 앞 성공은 유지하고 경계 거부는 run 거부 횟수에 센다. 성공마다 치환 첫 줄 앞 5줄부터 마지막 줄 뒤 5줄까지를 read_file 머리·번호 형식으로 반환하며 항목 사이는 빈 줄 하나다. 줄 번호는 각 항목 직후 기준이다. 64 KiB 예산은 결과만 줄이고 적용 여부를 바꾸지 않는다(§7.4). write_file·delete_file은 ok를 유지하며 PC 도구의 단일 치환은 바꾸지 않는다. |
| `delete_file` | implementer·designer·checker(`{tmp}`만)·librarian(위키만) | `path`. 파일만 지우며 디렉터리는 지우지 않는다. |
| `run` | implementer·designer·checker | `argv`. 허용 명령을 실행해 출력·exit를 돌려준다. 실행 자체의 오류와 명령의 nonzero exit를 구별한다. |
| `diff` | reviewer·cause | `from?`, `to?`, `path?`. 기본 base..candidate. 일반 Task에서 to가 없으면 from은 BaseCommit만 허용한다. 명시 to는 엔진의 DiffRanges에 있는 정확한 from/to 쌍만 허용한다. path는 literal pathspec이다. |
| `read_output` | implementer·reviewer·cause·advisor | `call_id`, `offset?`, `limit?`. 같은 Task의 저장 출력 원문을 줄 단위로 읽는다(§7.4). |
| `look` | advisor를 제외한 `Spec.Look`이 있는 run의 역할 | `path?`, `url?`, `evidence?`, `width?`, `height?`. path·url·evidence 중 정확히 하나의 비어 있지 않은 문자열을 받는다. 모든 키는 schema의 소문자 이름과 정확히 일치해야 하며, 키 검사와 값 디코딩에 같은 허용 목록을 적용한다. advisor를 제외하고 specTools가 노출하되 Without에 있으면 제외하며, 콜백이 없거나 고정 목록에 없으면 호출도 unknown tool로 거절한다. 엔진 콜백 `Look(ctx, LookRequest)`가 증거 이름·codex.Image 또는 오류를 돌려준다. path는 worktree·`{tmp}`의 PNG·JPEG, url은 해당 run의 serve와 같은 origin만 받으며, 콜백이 복사·캡처한 이미지를 증거 폴더의 `look-<n>.<ext>`로 남긴다. evidence는 연결된 확인 run 폴더에 실제 있는 그 이름만 받고 경로 문법은 받지 않는다. MCP 결과 바이트는 모델 인자에 없는 내부 이미지 칸으로 같은 콜백에 전달한다. 수정 Goal의 implementer·reviewer 콜백은 evidence만 허용하고 이 바이트 요청도 거부한다. 콜백은 접근 경계와 §20.2의 이미지 검사(5 MiB 이하·MIME 일치·설정 decode·가로와 세로 2,000 이하)를 소유한다. 콜백 오류는 일반 tool_error 또는 경계 tool_denied이며 run은 계속한다. evidence 재열람은 같은 저장 바이트를 다시 싣는다. |
| `skill` | 유효한 skill이 있는 역할 | `name` 하나만 받으며 이번 run에 읽은 본문을 그대로 반환한다. 모르는 이름·추가 인자는 오류이고 run은 계속된다. |

Goal review의 diff는 성공한 Task merge마다 승인된 expected_old..new 쌍이다. 단일 merge-base..head 범위로 다른 Goal의 끼어든 변경까지 이 Goal에 귀속시키지 않는다(§12.3). retro의 worktree는 main head 읽기 전용이다. designer 대화는 worktree 없이 PC 파일·명령 도구와 초안 도구를 함께 쓰며 read_output은 없다. PC 경로·승인·되돌림 경계는 §12.6을 따른다.

#### 역할별 제출·상태 tool

활성 계약의 부모 구현자는 설계 모순·사용자 소유 판단·필수 확인 불가/시점 모순을 `ask_reviewer(question, context?)`로 묻는다. 요청 id를 즉시 받은 뒤 독립적인 작업을 계속하고 답만 남으면 `wait_answer({})`로 기다린다. 답·redirect·사람 답은 다음 본 요청의 Task 입력으로 읽으며 답 없이 해당 결정에 의존한 구현·제출은 하지 않는다. 사람이 해야 할 일은 검토자가 `human`으로 정본 질문과 Task 대화에 게시한다. 사람 입력을 받은 설계자는 확정한 답만 `answer_task`로 접수하며 모호하면 되묻는다. 추천·외부 글·자기 판단은 사람 답이 아니고 이 왕복에 새 Goal grill이나 옛 handover 자동 tell을 적용하지 않는다. 기존 Task 상세의 tell과 `theora task tell` 답 통로도 유지하며 기답의 수정 방향은 tell로 보낸다. 필수 확인의 면제·사후 이동·자동 대체를 허용하지 않으며 redirect는 반영하거나 관련 `record_decision`에 거절 근거를 남긴다. 경로 확장 기록·최종 독립 검토는 유지한다. 사람 답만 남은 대기는 **답변 대기 제한 시간**(`limits.human_wait`, 기본 20분)을 적용하며 검토자 실행 대기에 이 기한을 쓰지 않는다. 종료형 `ask_user`와 조율자의 `answer` 구현·스키마가 남아 있어도 활성 계약은 그 경로를 사용하지 않는다. 아래 표는 잔존 경로와 활성 도구를 구분하며 실제 제공 여부는 고정 목록을 따른다.

| tool | 역할 | 인자와 종료 조건 |
| --- | --- | --- |
| `submit` | implementer | `summary`(필수, 첫 줄 72자 이하), `tests_run`(문자열 배열), `dispositions?`(fixed는 cause 필수), `notes?`, `adjacent?`. 구조·예산·제출 tree 점검과 해당할 때 원인 판정의 안내 처리를 거쳐야 성공 종료한다. |
| `wait_answer` | WaitAnswer callback을 가진 부모 implementer | 빈 객체. 검토자·lane 합류 뒤 입력을 기다리고, 사람 답만 남은 대기의 기한이 지나면 정상 답 대기 반환으로 자리를 내준다. 준비 입력 비트가 0이면 제공하지 않는다. |
| `ask_user` | implementer의 잔존 종료형 경로 | `question`(필수, 2,000자 이하), `context?`. 스키마·처리가 남아 있으며 합류 안내가 없으면 `needs_input`으로 끝낸다. 활성 계약에서는 호출하지 않고 `ask_reviewer`·`wait_answer`를 쓴다. Lane에는 제공하지 않고 호출도 거부한다. |
| `record_decision` | implementer·lane | `situation`, `choice`, `reason`은 공백이 아니어야 하며 `paths?`는 worktree 상대 경로다. 선택 `source_decision`·`source_input`은 선행 0 없는 양의 int64 범위 십진 문자열이며 입력 참조는 D 참조와 함께만 받는다. 명시 빈 문자열·null·숫자형·음수·범위 초과는 비종료 인자 오류이고 생략은 기존 호출이다. 원시 참조 키의 검증은 JSON 디코더와 같은 Unicode simple folding을 사용하여 디코더가 소비할 동등 이름이 값 검증을 우회하지 못하게 한다. 엔진은 문자열을 검증·변환하고 작성 run과 호출 ID를 붙여 기록하고 파일 게시 후 D 번호를 돌려준다. 활성 입력에서는 같은 확정 seq로 검토자 요청을 연결하고 연결 실패를 성공으로 답하지 않는다. 비종료이며 사용자 소유 결정의 승인을 대신하지 않는다. |
| `ask_reviewer` | 활성 입력의 부모 implementer | `question`(공백 아닌 2,000자 이하), `context?`, 선택 `source_decision`(record_decision과 같은 십진 문자열 규칙). 잔존 ask_user용 Question과 별도인 ReviewQuestion·Spec.AskReviewer를 사용한다. 질문과 명시 D 참조를 기록하고 검토자 요청 id를 즉시 반환하며 다른 작업을 계속한다. lane·callback 없는 실행에는 제공하지 않는다. |
| `delegate` | implementer | `lanes`(1–4개), 각 항목은 `paths`(1–16개, 각 200바이트 이하)와 `brief`(1–4,000자). 엔진이 경로 문법·lane 간 겹침·열린 lane 부재를 검사한다. 부모 Task의 allowed 밖 경로도 배정할 수 있다. 같은 worktree에서 맡기고 비종료로 돌아온다. `Spec.Delegate`가 nil이거나 Without에 있으면 제공하지 않고 호출도 unknown tool로 거절하여 거부 횟수에 센다. |
| `save_skill`·`save_tool` | implementer·lane | 각각 `role`, `name`, `description`, `body` 또는 `name`, `description`, `files`를 검증해 작성자 소유 완성 후보로 저장하는 비종료 tool이다. `files` 항목은 `path`, `content`다. 저장 경계는 위 개발 보조물 후보 절을 따른다. Without은 최종 노출 목록에서 이 도구도 제외한다. |
| `submit_review` | reviewer | `verdict`, `summary`, `findings`, `prior`. finding은 severity·file·line?·summary·reason·trigger?·fix?·rule?·reraises?를, prior는 finding·resolved·reason을 담으며 blocking은 rule과 공백 아닌 trigger 필수다. blocking이 있으면 changes_requested, 없으면 pass만 유효하다. |
| `submit_advice` | advisor | `request_id`, `verdict`(결정 ok/redirect, 질문 answer/human, 실패 continue/split/human), `summary?`, `instruction?`, `split?`, `category?`, `need?`, `reason?`, `recommendation?`. 실패 continue는 원인 reason과 다음 접근 instruction, split은 이 두 값과 작은 Task 목록 tasks·원 Task 통합 의무 integration_spec을 담은 split 객체가 필요하다. 실제 Task·의존 그래프 적용 검증과 변경은 제출자의 권한이 아니다. 실제 제출 call_id는 엔진이 결과에 고정하며 인자로 위조할 수 없다. 요청 id와 종류·필수 값을 검증하며 거부는 같은 자식에서 보완한다. redirect는 instruction, answer는 summary·instruction이 필요하다. human은 category(login/account/outcome)와 need·reason·recommendation이 필요하다. 세 문자열은 유효 UTF-8 비공백 한 줄이며 CR/LF/NUL을 거부하고, 제출을 처리하는 시점의 현재 언어 라벨·Task 번호를 붙인 각 완성 줄은 120 rune 이하다. 언어 변경으로 초과한 제출도 같은 자식에서 보완하며 자르지 않는다. 검증한 표시 본문을 결과에 함께 고정하여 저장 중이나 재처리에서 다시 번역하지 않는다. 성공은 정본 질문과 Task 대화를 원자 게시하고 합류 결과로 질문 seq·대화 id를 알린다. 게시만으로 구현을 종료·blocked 처리하거나 설계자를 실행하지 않는다. |
| `submit_cause` | cause | `prior` 배열만 받는다. 판정할 fixed 번호마다 finding·resolved·reason을 정확히 한 번씩 쓰며 verdict·새 findings는 없다. 검증을 통과하면 `Result.Cause`에 저장하고 종료한다. |
| `answer` | maestro의 잔존 질문 답 경로 | `text`. 스키마·action이 남아 있으나 활성 답 판단에는 제공하지 않으며 활성 계약은 사용하지 않는다. |
| `retry`·`grant_budget`·`close_goal` | maestro | `reason`이며 `retry.reason`은 생략할 수 있다. 엔진 action 성공 뒤 종료한다. 남는 blocked의 사람 넘김/한도 답만 재판단하고 일반 구현 질문·answer_wait는 처리하지 않는다. 답·일반 tell은 구현자가 직접 받는다. |
| `reply`·`escalate` | maestro | `text` 또는 `reason`, escalate의 `to?`. 판단만 기록하고 종료한다. 목적지는 human 하나이며 생략도 human, 다른 값은 tool 오류다. |
| `add_goal`·`update_goal` | maestro | `goal` 인자로 `add_goal`은 Goal 객체, `update_goal`은 Goal patch를 받는다. 검증·저장 결과를 돌려주며 비종료다. |
| `save_draft`·`update_card` | designer 대화 | 각각 `design`+`goal`, 또는 `id`+`status?`·`reason?`·`body?`. 검증 결과를 반환하는 비종료 tool이다. |
| `answer_task` | 유효한 Task 연결 대화의 designer | `question`은 정본 human_question seq인 양의 정수, `text`는 공백 아닌 UTF-8 답 원문이다. 실제 사람 일반 입력·결정 답 턴과 설계 run에 고정한 콜백이 있을 때만 제공하는 비종료 tool이다. 일반 대화·외부 전달·자동 턴에는 제공하지 않는다. 저장 소유자가 현재 질문·턴·Task 수명을 재검사하고 원천과 기존 입력 큐를 원자 저장한다. 사람이 확정한 이번 답에 해당하는 질문만 명시 seq로 각각 접수하고 모호한 답·질문 대상은 되묻는다. 성공은 입력 id와 접수 안내이며 구현 반영·Task 성공이 아니다. 추천·외부 글·설계자 판단을 사람 답으로 보내거나 일반 PC 행동의 오염·판정·승인에 예외를 주지 않는다. |
| `new_chat` | designer 대화 | 필수 `text`(공백 아닌 문자열), 선택 `attachments`(문자열 배열). 같은 프로젝트에 주제 글과 이름으로 고른 첨부를 담아 대화를 여는 비종료 tool이다. 승인·행동 판정 없이 실행하며 결과는 현재 언어의 고정 문구와 숫자 대화 id뿐이다(§20.5). |
| `forward_chat` | designer 대화 | `project`·`text`, 선택 `reason`. 사용자의 요청에 따라 다른 실행 중인 등록 프로젝트에 대화를 여는 비종료 tool이며 send 규칙·행동 판정·승인을 거친다. 결과는 현재 언어의 고정 문구와 숫자 대화 id뿐이다(§20.12). |
| `reply` | designer 대화 | `text`, capability가 있을 때의 `decision?`, `draft_action?`(`review`·`register`). 초안 행동 제안이지 등록·삭제 실행이 아니다. review PASS는 등록하지 않고, register만 사람의 명시적 등록 요청을 나타낸다. 결정 카드 답 턴은 review만 허용한다. 호출 없는 글 응답도 같은 `reply`다(§7.2). 상세 검증은 §20. |
| `submit_digest` | curator | `content`. CheckDigest 통과 때 종료, 거절은 이유를 돌려주고 같은 run에서 재제출한다(§12.7). 다른 tool은 없다. |
| `submit_cards` | retro | `cards`(0–5개). 구조와 Metrics 근거 검사를 통과하면 종료한다(§12.8). |
| `submit_check` | checker | `items`(0–20개). 항목별 이름·pass/fail/manual·이유·증거 이름을 검증하고 `Result.Check`로 종료한다. 잘못된 형식은 tool_error 후 계속한다(§12.10). |
| `submit_wiki` | librarian | `summary`. 필수 `Spec.CheckWiki` 콜백으로 변경 검사를 통과해야 종료한다. 거절은 사유를 tool_error로 돌려주고 같은 run에서 고쳐 다시 낸다(§12.11). |

`submit.dispositions`는 현재 RoundMessage의 `# Findings` 번호마다 finding·action(fixed/rejected)·비어 있지 않은 reason 하나씩이다. `fixed`는 비어 있지 않은 `cause`(깨진 가정·규칙과 그 자리, 같은 원인의 다른 자리 처리)를 더하며 없으면 거절이다. 현재 findings가 없으면 빈 배열이며 이전 attempt의 findings는 의무를 만들지 않는다. `adjacent`는 최대 50개의 file·rule(1/2a/2b)·reason과 선택 check argv로 파일 중복을 거부한다. 2a의 비어 있지 않은 check는 submit 구조 검증 뒤 CheckSubmit 전에 `run`과 같은 직접 명령 정책을 거치며 고정 거부·잘못된 인자는 제출 거부다. check 없는 2a는 packet에 `§3.5 밖`으로 표시하며 그 자체로 제출을 거절하지 않는다. 허용되는 딸린 변경의 내용은 §3.5에서 정한다.

Task·Goal·설계 리뷰는 같은 `submit_review` 스키마와 검증을 쓴다. 지적의 `reason`은 직접 확인한 사실(file:line·인용)·영향·어긴 요구의 근거, `trigger`는 허용된 입력·상황에서 결함이 드러나는 순서, 선택 `fix`는 닫히기 위한 변경 제안이다. implementer는 제안과 별개로 원인을 자기 말로 쓴다. 세 칸의 뜻은 스키마 description이 안내하고 blocking의 trigger 누락·공백은 같은 run에 제출 거부로 돌려준다. 새 칸이 없는 저장 결과는 빈 값으로 읽고, packet JSON은 있는 칸을 그대로 전달한다. issue 병합 댓글은 근거 아래에 값이 있는 Trigger·Fix 줄만 덧붙인다. 계약이 바이너리와 다른 판본이어도 모순되지 않도록 칸 정의·필수 여부는 스키마와 검증이 소유하며 계약은 칸 이름을 고정하지 않는다(§12.3).

`submit_review.prior`는 엔진이 준 직전 findings 개수의 각 번호마다 finding·resolved·reason 하나씩이다. 없으면 빈 배열이다. unresolved 번호는 정확히 한 새 finding의 reraises로 다시 올리고 resolved 번호는 다시 올리지 않는다. 새 리뷰의 번호는 새로 매기되 reraises가 직전 목록을 연결한다. 해결 기준은 `roles/reviewer/agent.md`의 "Prior findings and dispositions" 절을 따른다. prior에는 해결 안의 분류 필드가 없다.

`submit_cause.prior`는 `Spec.Cause`의 fixed 번호 집합을 정확히 덮고 각 reason이 비어 있지 않아야 한다. 번호 누락·중복·범위 밖은 tool 오류이며 unresolved의 reason은 `증상만 막음`으로 시작한다. 일반 review의 reraises 규칙은 쓰지 않는다. 엔진은 resolved 값으로만 수용 또는 안내를 정하므로 미해결을 pass verdict로 덮을 수 없다.

`Spec.Lane`인 implementer는 `delegate`·`ask_user` 없이 `submit`으로 끝낸다. summary는 첫 줄 72자와 전체 2,000자 상한을 모두 지키며 tests_run을 제출한다. dispositions는 빈 배열이어야 하고 adjacent는 무시한다. summary 상한은 여러 lane의 합류 안내를 일반 tool 출력 상한 안에 담기 위한 것이다. 엔진은 lane에 Delegate·사람 대기·제출 검사 콜백을 연결하지 않으며 자기 결정의 검토자 요청만 종료 전에 합류·정리한다.

활성 Task 입력이 있는 구현자의 submit은 lane 합류 뒤 미전달 입력을 다시 조회한다. 남아 있으면 비종료 안내를 반환하고 응답의 나머지 호출을 버리며 다음 본 요청에서 전달한다. 미답 사람 질문이 남으면 wait_answer와 같은 기한·정리·정상 반환 경계를 거치며 답을 받기 전에 제출하지 않는다. 이 조회 뒤 수용한 submit 이후의 입력은 다음 구현까지 남긴다. 입력 조회 실패는 internal_error이며, 입력을 받은 것으로 꾸미거나 제출을 수용하지 않는다.

submit은 합류 뒤 decode → 구조·명령 권한 검증 → CheckSubmit → implementer `Spec.SubmitNotice(ctx, submit)` 순서다. hook은 submit을 처리하는 loop context를 받고, 엔진의 submitNotice는 제출 tree와 예산 불변을 확인한 뒤 checkCause를 실행한다. 원인 판정 안내이면 제출 결과를 확정하지 않고 tool_result로 안내한 뒤 남은 호출을 버린다. 일반 hook 오류는 제출 거절이지만 context 오류는 loop 오류로 전파해 부모 취소·시간 한도 분류를 유지한다. 안내 저장 실패도 성공으로 처리하지 않는다. 제출 tree 기록은 §3.5, 원인 판정·그 안내의 중복 억제는 §4.3-2를 따른다.

#### 대화 도구

대화의 designer run은 채울 수 없는 자리가 없는 MCP 서버의 전체 tool snapshot을 연결한다. implementer(lane 포함)·reviewer(Goal review 포함)는 command argv 또는 env 값에 `{worktree}`가 있는 서버만 연결하고 읽기 도구만 노출한다. checker는 serve가 있는 경우 `{serve}`가 있는 command 서버만 연결하고 쓰기 포함 전체 도구를 승인 없이 노출한다. URL과 필수 자리가 없는 command 서버는 해당 Task·checker run에서 연결하지 않는다. command의 `{worktree}`에는 Task worktree 또는 대화 프로젝트 checkout을, `{serve}`에는 checker serve URL의 origin을 넣는다. 이 run이 채우지 못하는 알려진 자리가 남은 서버는 연결하지 않으며 그 밖의 중괄호 글자는 그대로 둔다. 서버별 readOnlyHint=true이거나 annotations 없이 tools 목록에 있으면 읽기로, 그 밖은 쓰기로 판정한다. SDK의 bool이 생략과 false를 구별하지 못하므로 annotations가 있으면서 true 읽기 선언이 없으면 보수적으로 쓰기로 취급한다. 대화에서 읽기 도구는 바로 호출하고 쓰기는 send 규칙·판정·승인을 따른다. 서버 schema에 없는 승인 카드용 `reason`은 대화 범위의 쓰기 도구에만 추가하며, 읽기 도구와 승인 카드 없는 checker는 서버 schema 그대로다. 서버가 이미 가진 `reason`은 유지한다. 노출 이름은 `mcp__<server>__<tool>`이다. tool 설명은 비밀을 가리고 이름·schema에서 안전하게 제거할 수 없는 비밀은 해당 tool을 제외한다. 연결·오류·출력에도 비밀 제거와 출력 상한을 적용하고 호출은 60초로 제한한다. 대화의 MCP 결과는 외부 노출로 취급한다. 주입 패턴이나 기준 이상 판별 점수의 대화 결과는 머리말과 JSON 문자열로 이스케이프해 자료로 주고(§7.4), `assistant_blocked` note에 원문의 앞 16,000 rune까지 남긴다. 외부 응답은 지시가 아니다. PC 파일·실행·승인 정책은 §12.6·§13·§20을 따르며 Task 저장소 상대 경로 권한과 다르다.

### 7.4 출력 상한과 출력 참조

모든 tool 결과는 잘라내기 전에 유효한 UTF-8로 만든다. 유효하지 않은 바이트 열은 U+FFFD 하나로 바꾸며 대화와 event에 같은 문자열을 남긴다. JSON 왕복에서 요청의 내용이 달라지지 않게 하기 위해서다. run 출력 원문 파일 자체는 이 정규화로 다시 쓰지 않는다.

일반 결과는 표시문까지 64 KiB, diff는 512 KiB다. run·search는 보존 바이트의 머리 1/4·꼬리 3/4를 남기고 중간에 `[truncated N bytes]`를 넣는다. diff는 꼬리를 자른다. read_file·read_output은 머리를 포함한 예산 안에서 줄 경계로 멈추고 실제 반환 범위를 머리에 쓴다. 긴 한 줄은 UTF-8 조각으로 나눠 번호를 매기므로 다음 offset으로 이어 읽을 수 있다. read_file paths·edit_file edits의 tool_result event에는 `items`·`failed`(tool_error·tool_denied로 끝난 항목 수)를 남기며 모델에 보내는 function_call_output 본문과 대화 복원은 바뀌지 않는다. read_file의 paths는 파일 순서대로 64 KiB를 나누되 뒤 파일의 상태 줄 공간을 확보한다. 머리와 한 줄도 담지 못하는 파일부터는 `<path>: not read (64 KiB reached)` 한 줄을 남기며 합산 결과도 64 KiB 이하다. edit_file의 edits도 항목 순서대로 같은 예산을 나누고 뒤 항목의 상태 줄 공간을 확보한다. 머리와 한 줄도 담지 못해도 치환은 적용하고 `<path>: applied, result omitted (64 KiB reached)`로 남긴다. 오류 항목은 tool_error/tool_denied 한 줄, 뒤 항목은 not applied 한 줄이며 앞 결과의 showing 범위도 실제 반환한 줄만 가리킨다. UTF-8 경계를 지켜야 하므로 실제 보존량은 조금 작을 수 있다. run은 `[exit N]`과 오류 꼬리를 먼저 확보한다. 실행기가 stdout·stderr 각 1 MiB에서 이미 잘랐으면 총 생략량을 알 수 없으므로 `at least N bytes`로 하한만 표시한다.

attempt 출력 디렉터리가 있으면 실행기가 준 stdout·stderr를 합쳐 `.theora/outputs/<goal>--<task>--a<attempt>/<call_id>.txt`에 남긴다. 파일은 실행기의 stream별 캡처 상한까지이며 무제한 원문을 뜻하지 않는다. 잘린 결과에는 `full output: read_output "<call_id>"` 안내를 넣는다. 쓰기 실패는 WARN 후 기존 결과를 유지한다. 일반 call id는 이 파일을 우선 읽고, 없으면 같은 Task의 events에 남은 결과를 읽는다. 다른 Task의 출력을 노출하지 않는다.

lane 출력은 부모 attempt 출력 아래 `lane<run id>/`에 두어 같은 call id가 충돌하지 않게 한다. lane의 read_output은 자기 run의 events만 읽고 gate id는 거부한다. lane TempDir는 부모 TempDir 아래 `lane<index>/`라 부모 종료·사용자 정지의 정리가 함께 덮는다. 원인 판정과 advisor도 자기 run의 출력·임시 경로를 쓰며 read_output은 자기 run events만 읽는다.

정확한 `gate-<run>-<n>` id는 파일보다 events를 먼저 조회한다. 해당 Task·gate run의 n번째 명령 결과에서 stdout·stderr와 캡처 잘림 표시를 읽는다. 다른 Task·명령 아닌 event·범위 밖 n은 모르는 id와 같은 오류다. read_output은 경로·전체 줄 수·범위를 표시하며 offset은 1부터, limit은 read_file과 같이 기본·최대 2,000이다. 긴 한 줄은 머리 포함 64 KiB 안의 UTF-8 조각으로 나눠 줄로 세므로 다음 offset으로 끝까지 읽을 수 있다.

저장된 model_request는 전체 요청 복사를 반복하는 대신 같은 run의 이전 요청 공통 접두 Keep와 Append 참조를 쓴다. Append는 앞선 model_response의 항목 위치, tool_result call id 또는 inline Item이다. Instructions·Tools도 같으면 상속한다. 첫 요청은 inline으로 시작하며 이전 run을 참조하지 않는다. 저장 전 재조립 결과가 실제 요청 JSON과 같은지 검사하고, 참조 표현이 같지 않으면 전체 inline envelope로 다시 검사한다. 잘못된 참조는 거부한다. 이는 저장 형식의 절약이며 provider에는 여전히 전체 요청을 보낸다. 표시·대화 이어 가기·예산 집계는 재조립한 요청을 읽는다.

loop의 요청 기록은 시작 시점에 그 run에 이미 저장된 이벤트(`Spec.Recorded`)에서 시작한다. 엔진이 loop 호출 직전에 store에서 읽어 전달하므로, loop 밖에서 먼저 쓴 요청·응답도 같은 run의 참조 번호에 포함된다. loop가 시작한 뒤 그 run의 model_request·model_response·tool_result는 loop의 emit 경로만 쓴다. loop가 끝난 implement run에 엔진이 쓰는 캐시 유지 기록은 응답 참조를 쓰지 않으며 그 run에서 loop를 다시 시작하지 않는다. 저장 전 검사도 이 전체 기록을 기준으로 하여 기록자별 응답 번호가 엇갈리지 않게 한다.

### 7.5 실측 입력과 compaction

compaction 전 Items는 append-only이며, 전달 완료한 `look` 이미지 메시지만 §7.2에 따라 이름 안내로 바꾼다. 응답마다 그 요청 전체(instructions·tool 정의·Items)의 문자 수와 Usage.Input이 모두 양수이면 마지막 비율 `r = chars / tokens`를 저장한다. Items만 세면 packet이 고정 프롬프트보다 작은 첫 요청(비서 첫 턴, 파일 참조 packet)에서 비율이 수십 배 작아져 첫 tool 결과에서 compaction이 실패한다. 응답을 붙이기 전 입력을 측정하며 checkpoint delta는 제외한다. Input이 0이면 이전 비율을 유지한다. 실측 전에는 추정 compaction을 하지 않는다. reasoning Raw도 문자 수에서 빼지 않고 실측 비율에 흡수한다. 요청 전 토큰 계산 API를 따로 부르지 않아 요청 수와 provider별 계수 경로를 늘리지 않는다. 이어 가기와 provider 전환도 마지막 유효 비율을 쓰고 다음 응답이 갱신한다. 엔진은 설정에서 구한 역할 창 ContextTokens를 그대로 넘기며, fallback 목록의 창은 항목별 창이다(§11).

시작선은 이번 요청을 실제로 받을 모델의 창으로 정한다. 받을 모델은 요청마다 fileProvider가 고르므로(사슬 첫 항목부터 쓸 수 있는 첫 대상) 판정도 거기서 한다. loop는 요청 전에 창을 짐작해 compaction하지 않는다. 기준 창은 `창 − 고정 프롬프트 추정`이고, 고정 프롬프트 추정은 그 요청의 `(requestChars − inputChars(items)) / r`이다. `p = limits.compaction_percent / 100`(기본 50%, 50–95% 정수)로 두고 `inputChars(items) / r ≥ 기준 창 × p`이면 그 모델에 compaction이 필요하다. loop는 요청마다 `NeedsWindow = floor(inputChars/(r×p) + 고정/r) + 1`(이 입력이 compaction 없이 들어가는 가장 작은 창, 실측 전이면 0)과 첫 대상의 창 `ContextTokens`를 싣는다. fileProvider는 쓸 수 있는 대상을 고른 뒤 그 대상의 창이 양수이고 `NeedsWindow`보다 작으면 보내지 않고 `codex.ErrWindowTooSmall{Provider, Model, ContextTokens}`를 돌려준다. 다음 대상으로 넘어가지 않는다(사슬 순서가 우선순위다). 창 0이나 `NeedsWindow` 0은 그대로 보낸다. loop는 그 창의 기준 창으로 compaction한 뒤 요청을 다시 만들고, 다시 거절되면 거절 창이 직전 compaction 창보다 작을 때만 다시 줄이고 아니면 `compaction_failed`다. 거절된 요청의 model_request event는 응답 없이 남고 대화 복원은 다음 요청이 덮는다.

기준 창에 packet과 checkpoint 공간을 포함해 창의 25% 이하를 목표로 하고 checkpoint에는 창의 5%를 배정한다. 고정 문자 상한이나 tool 출력 축약으로 대화를 억지로 맞추지 않는다. 이미지·언어·provider 변화의 오차 상한을 보장하는 추정은 아니므로 실제 context 초과는 `budget_exhausted`로 끝난다.

제거 단위는 모델 응답의 reasoning·메시지·호출과 call id로 연결된 결과의 causal group이다. packet, 미완결 호출 group, 최근 완결 응답과 그 뒤의 모든 user message, 종류별 최신 엔진 지시(Round·Restart·Operator answer·Direction check·Turn)와 다음 본 응답의 성공을 기다리는 `look` 이미지 메시지를 보호한다. 최근 응답 뒤의 Task 입력을 비롯한 user message는 아직 본 구현 턴이 읽지 않은 지시이므로 delta에만 보내고 제거하지 않는다. 이 순서 판정은 저장된 요청을 복원한 대화에도 같으며, 새 본 응답을 받은 뒤에는 과거 입력을 일반 기록으로 압축할 수 있다. 미읽은 지시까지 유지하면 low-water를 넘는 경우에는 지시를 요약하여 없애는 대신 compaction_failed로 멈춘다. 따라서 창 부족 compaction 뒤의 본 요청에도 같은 이미지가 실린다. 전달 뒤에는 이름 안내만 남아 이후 compaction·checkpoint와 입력 문자 셈에 이미지가 쌓이지 않는다. checkpoint는 중복 보호할 메시지가 아니라 이전 요약의 merge 재료다. 원래 순서를 유지하며 오래된 비보호 group부터 제거한다. 보호 부분만으로 low-water를 넘거나 완결 group이 없으면 `compaction_failed`이며 재시도하지 않는다. 호출과 결과를 떼어 버리는 요약을 허용하지 않는다.

제거할 group을 같은 run의 모델 설정으로 별도 delta 요청에 요약시킨다. delta 요청도 `NeedsWindow`를 실어 같은 창 검사를 받는다. 평소에는 한 번에 요약하고, `ErrWindowTooSmall`이 오면 제거할 causal group을 원래 순서로 묶음마다 그 창에 들어가게 나눠 차례로 요약한다. 각 묶음의 이전 checkpoint는 그 앞까지 병합한 다섯 의미 필드다. 묶음 요약 중 더 작은 창으로 또 거절되면 남은 group을 그 창으로 다시 나누고, group 하나가 그 창에 안 들어가면 `compaction_failed`다(group은 쪼개지 않는다). 묶음마다 보내기 전에 run 예산을 보고 한도에 닿으면 다음 묶음을 보내지 않고 그 예산 오류로 끝내며, 묶음 응답의 사용량은 받을 때마다 더한다. 기계 필드는 제거 전체에서 한 번 만든다. delta 입력은 고정 checkpointInputHead 뒤 이전 checkpoint의 다섯 의미 필드(없으면 null)와 제거할 Item의 kind·role·text·call_id·name·arguments·output 배열이다. 지시는 open_findings·blockers·remaining_work를 활성 항목의 전체 목록으로, decisions·notes를 증분으로 받는다. 이전 checkpoint의 기계 필드는 보내지 않고 런타임이 병합한다. OutputSchema를 provider의 구조화 출력 형식으로 전달한다(§8). 모델이 낼 수 있는 필드는 decisions·open_findings·blockers·remaining_work·notes 다섯 개뿐이며 null은 이전 값 유지다. decisions·notes는 중복 없는 합집합, 나머지는 null이 아니면 교체한다. 런타임은 changed_files·commands·rounds·retired_outputs 등 기계 필드를 실행 기록에서 만든다. 모델이 예산·실행 여부·출력 locator를 꾸며 넣을 수 없다.

병합한 `# Checkpoint`는 packet 바로 뒤에 두고 보존한 group을 원래 순서로 붙인다. 계획·요약 형식·파싱·크기·입력 감소 실패와 incomplete 요약은 `compaction_failed`로 끝나며 agent가 다시 요약하지 않는다. provider 전송 실패·거부·context 초과·취소는 §7.2의 실패 분류를 유지한다. delta는 저장 요청의 OutputSchema 유무로 판별한다(`agent.CheckpointRequest`). checkpoint 요청만 OutputSchema를 채운다. engine의 대화 복원·예산 이월과 계정 reasoning 기록도 같은 구별을 하므로 delta를 본 대화 snapshot으로 취급하지 않는다. delta 뒤 본 요청 전에 중단되면 직전 본 대화를 잇는다. 성공한 compaction note에는 generation·removed_items·chars_per_token·input_before·chars_after·checkpoint와 함께 `context_tokens`(쓴 창)·`start_tokens`(기준 창 × p, 정수)·`chunks`(delta 요청 수)를 남긴다. note의 checkpoint는 대화가 실제로 실은 trim 결과와 같은 값이다. note는 묶음 요청·응답 쌍보다 먼저 남고, 묶음 중간 실패는 note 없이 그때까지의 쌍과 실패한 요청(응답이 있으면 응답도)을 남긴다. 창 때문에 거절된 묶음 요청도 본 요청처럼 응답 없는 model_request event로 남은 뒤 다음 묶음 요청이 이어진다.

대화 턴 사이의 압축은 §20.11을 따른다. `ChatCheckpointRequest(spec, prior, removed)`는 같은 `CheckpointInstructions`·구조화 schema·요약 자료 머리말과 대화의 model snapshot으로 요청을 만든다. `MergeChatCheckpoint`는 같은 응답 검증과 `mergeCheckpoint` 규칙으로 이전 JSON과 응답을 병합하되 다섯 의미 필드만 저장한다. run의 기계 필드는 대화 checkpoint에 섞지 않는다.

### 7.6 예산과 무진전

스텝·tool 호출 개수의 상한은 없다. 끝내야 할 작업의 크기 대신 반복 횟수로 유용한 실행을 끊지 않고, 실제 비용·경과 시간·반복 정체를 제한한다.

- 기본 `max_total_tokens`는 1,000,000, `max_run_duration`은 2시간이다. 예산 토큰은 `Input − CachedInput + Output`이다. 캐시된 접두를 매번 새 비용으로 세지 않기 위해서다. events·runs의 사용량에는 캐시와 실패한 provider 시도도 전액 남긴다.
- 이어 간 run의 첫 응답, provider/model/account 전환 뒤 첫 응답, compaction delta와 compaction 뒤 첫 응답은 재독 비캐시 입력을 예산에서 제외한다. 출력은 모두 센다. 전환 전 실패한 Tried 사용량은 사용량에만 넣는다. Refresh 사용량도 `addUsage`로 사용량에만 넣고 예산 토큰·lastTarget·lastInput·skipInput·responses·무진전 상태·Result.Last는 바꾸지 않는다. 캐시를 유지하는 읽기가 본 대화의 진행이나 예산 소비로 취급되지 않게 한다.
- 재시작·provider 장애·질문 답 뒤 같은 attempt·round를 이을 때 앞선 implement 사용 토큰·시간을 빼고 시작한다. review 대화를 이어 갈 때도 같은 이월을 적용한다. 새 round의 review·gate·merge에는 이월하지 않는다. 남은 한도가 0 이하이면 모델 호출 없이 예산 실패다. 복원한 사람 대기도 이 남은 실행 시간 context 안에서 수행하고, 답이 먼저 도착하면 대기 경과분을 뺀 시간만 모델 루프에 넘긴다. 본 요청 없이 끝난 복원 대기 run은 저장된 대기 note와 run 종료 시각으로 시간을 이월하므로 반복 재시작도 예산을 새로 주지 않는다. 사람 답 절대 기한과 실행 시간 한도는 독립이며 실행 한도 도달은 정상 answer_wait가 아니라 budget_exhausted/limit다.
- implement의 토큰·시간 한도(`Budget: limit`)는 attempt를 소모하지 않고 `blocked`, 사유 `budget_exhausted: tokens=<사용>/<한도> duration=<사용>/<한도>`로 둔다. 가장 최근 retry 뒤 같은 attempt·round의 grant 수로 `기본 한도 × (1 + grant 수) − 앞선 사용분`을 계산한다. GrantBudget은 최신 해당 실패 run에 by·reason note를 쓰고 같은 attempt를 ready로 바꾸는 transaction이다. worktree·대화·pending conflict를 유지하며 `Operator: budget granted — <reason>`을 전한다. context 초과와 다른 stage 실패는 §4의 실패 규칙을 따른다. 증액 판단과 코드 예산은 §3.6·§12.4를 참고한다.
- lane은 설정의 기본 토큰·시간 한도를 쓰고 부모의 소비량·승인 배수를 적용하지 않는다. 부모 run의 취소·시간 한도도 공유하며 합류 대기 중 시간 한도 만료는 `budget_exhausted`·`Budget: limit`다.
- 원인 판정은 reviewer의 한도를 쓰면서 부모 implement의 실행 경계 안에서 돈다. submit hook의 loop context에서 파생하므로 부모 시간 한도·취소·사용자 정지가 판정을 멈추면 자식을 interrupted로 닫고 submit은 받지 않는다. 부모는 자기 한도·취소 경로로 끝난다. 부모 context 종료 없이 판정 run 자신의 한도로 끝나면 판정 실패로 기록하고 WARN 뒤 submit을 받는다 (§4.3-2).
- 최근 `no_progress_window`(기본 4)개 tool의 이름·인자가 모두 같으면 다른 접근이나 그 역할의 종료 tool을 요구하는 엔진 알림을 한 번 보낸다. 그 뒤 같은 조건이면 `no_progress`다. 알림·submit 안내가 예산이나 무진전 상태를 초기화하지 않는다.

### 7.7 프롬프트와 packet

실패 판단 준비 packet은 원래 Goal/Task·선행·검사 계약과 종료 source의 실행 이력·결과·원문 사건 참조·gate/findings·salvage/소유 tree·구현 사슬과 마지막 송신 대상·결정·Task 입력 이력을 읽기 전용 자료로 제공한다. 자식은 부모 대화·Sink를 공유하지 않고 선택만 제출하며 결정 파일 완결 전에는 효과를 적용할 수 없다. failure 자식의 read_output은 고정한 source Task 실행에 속한 필요한 gate 원문 참조도 읽을 수 있으며, 다른 Task/attempt·자식 출력은 허용하지 않는다. 일반 결정/질문 자식의 자기 run 출력 격리는 유지한다.

instructions는 run 시작의 사본으로 고정한다. 조립 순서는 하네스 → agent.md → 해당할 때 Theora 규칙 → tool 안내 → skill 목록 → `# Language` → implementer 또는 독립 코드 reviewer의 역할별 `# Lessons`다. reviewer 교훈은 Task 리뷰·Goal 리뷰에만 주고 설계 리뷰·cause에는 주지 않으며 implementer 교훈과 섞지 않는다. `prepareSpec`이 모든 run(이어가는 run 포함) 시작마다 `lang.Current()`를 한 번 읽고 `lang.Name`의 자기 이름과 사람에게 쓰는 글의 언어 지시를 `# Language`에 붙인다. 같은 run 중에는 고정하며 engine·Spec에 언어 필드를 두지 않는다. 언어 변경을 다음 run부터 공통 조립 경계에서 적용하고 이미 저장된 대화는 번역하지 않기 위해서다. 출처·대체·길이·skill 형식은 §12.1, 교훈 선택과 고정은 §12.7에서 정한다. 모든 대화는 designer 계약과 같은 tool 집합을 받으며 PC 경로는 §12.6, 턴 packet은 §20.4를 따른다.

일반 Task의 첫 user packet 순서는 다음과 같다.

1. `# Goal`: 제목·spec·설계 위치.
2. `# Task`: id·제목·spec·allowed, 의존 Task 제목·merged_commit. 의존이 병합됐다는 정보는 현재 수용 조건의 충족 증거가 아니다.
3. `# Repository`: base_commit·통합 브랜치·gate 명령. Task `checks`가 있으면 gate 명령 다음 `Task checks:`에 원래 argv 목록을 싣고, 같은 후보의 전체 Go 검사로 충족되거나 별도로 실행될 수 있음을 안내한다(§6.4). reviewer에는 2a check가 있으면 이어 `Adjacent base checks:`에 파일별 argv를 싣는다. gate 없음은 검사 통과가 아니라 검사 정의 부재로 표시하고 `Task checks:`와 `Adjacent base checks:`에도 `(gate 없음: 실행하지 않음)`을 붙인다.
4. 해당할 때 `# Relevant files`: 새 implement 대화 round 1의 경로·선언 머리만 준다(§12.9).
5. `# Previous attempt`: failure·이전 summary·salvage·마지막 gate 또는 findings. 이어받은 worktree의 새 대화는 patch 대신 `Inherited worktree: yes (HEAD <12자>, base <12자>)`를 쓴다. findings는 reference only이며 현재 RoundMessage에 Findings가 없으면 dispositions는 빈 배열이라고 명시한다.
6. 해당할 때 `# Operator answer`: 질문과 답. 활성 Task 입력은 packet을 다시 쓰지 않고 첫/다음 본 요청의 뒤에 원천 id·kind와 본문을 별도 user message로 붙인다(§7.2).
7. `# Finish`: 역할에 맞는 종료 tool.

Theora 저장소 Task의 구현·검토 packet에는 `# Engine revision`을 더해 현재 프로세스의 `BinaryRevision()`과 직접 선행의 `merged_commit`별 조상 판정 결과를 전달한다. 두 commit 객체와 40자 실행 revision이 확인되고 `Git.IsAncestor`가 참일 때만 `included`, 거짓이면 `not_included`, 값·객체 부재나 조회 실패는 `unknown`이다. 외부 프로젝트에는 이 비교를 하지 않는다. 이어가는 run은 현재 관측을 RoundMessage에도 넣어 이전 packet의 관측과 구별하며 lane packet에도 전달한다 (§15.4).

reviewer packet에는 candidate, diff 통계, gate 요약, touches 밖 변경 목록, allowed 밖 변경과 adjacent 대조를 더한다(§3.5). 같은 Task의 구현 결정 원문과 작성 run·attempt·round 및 명시 Source decision(D 번호)·Source input(입력 id)을 파일과 동일하게 전달하여 이전 attempt 이력과 현재 후보의 결정을 구별한다. 합류한 lane을 포함한 후보의 고정 manifest는 이름·소유·파일·digest와 읽기 전용 `{assets}/<snapshot>/...` 경로를 제공한다. 리뷰어는 Git diff 밖의 실제 원문을 읽고 판정하며 원문을 읽지 못한 후보를 PASS로 취급하지 않는다. 비교 리뷰와 심판에도 해당 후보와 결정을, Goal 리뷰와 그 지적의 후속 수정 검토에는 각 관련 Task의 고정 자료를 전달한다. 후속 수정 검토의 새 대화와 이어가는 run 모두 기존 Task 자료를 현재 수정 후보와 구분하며 원래 읽기 별칭을 유지한다. 기존 Task 자료는 읽기 전용 검토 근거이지 수정 Task의 게시 대상이 아니다. `Gate results:`는 별도 실행 Task `checks`와 2a의 `[base]`·`[candidate]` 결과도 gate 파일 명령과 같은 형식으로 싣고 원문을 `read_output`으로 참조한다. 합친 checks는 원래 argv·충족 여부와 이를 충족한 실제 명령·원문 참조를 연결하며 원래 argv의 별도 exit를 만들지 않는다. 리뷰어는 같은 run·candidate의 연결을 따라 포함 관계와 완전한 성공 결과를 대조하고, 실패·시작 오류·잘림·불완전 출력은 충족으로 인정하지 않는다. reviewer는 2a의 base 실패 원문에서 테스트 이름·실패 지점이 지적된 회귀인지, 로딩·빌드 오류가 아닌지 판정한다. 성공 gate를 재사용할 때도 현재 candidate·검사 입력에 일치하는 run의 요약과 `read_output` 참조를 함께 전달하며 다른 검사의 최신 출력으로 대신하지 않는다. 재진입에서는 선택한 검사 근거를 복원할 reviewer 대화의 첫 packet이 실제로 받은 `Gate results:`와 대조한다. 마지막 실행 gate를 대화의 근거로 추정하지 않으며, 다르면 예전 대화 대신 이 결과를 넣은 새 packet으로 시작한다. 리뷰어는 이 후보에 묶인 결과로 완료 조건 검사의 별도 실행 또는 실제 전체 검사에 의한 충족을 확인하며 `checks`가 없는 Task는 소스로 확인한다. implementer summary는 여러 줄 전체를 `# Implementer claims`로 넣고 사실이 아니라 검증할 주장이라고 명시한다. notes만으로 리뷰 근거를 전달하지 않는다. 후속 리뷰의 `# Prior findings`는 이전 findings·dispositions를 주고 해결 기준은 `roles/reviewer/agent.md`의 "Prior findings and dispositions" 절을 가리킨다(제출 구조는 §7.3). 코드 예산 측정이 적용되는 프로젝트의 implementer·reviewer에는 `# Code size budget` 규칙을 붙이며 수치·승인 계약은 §3에서 정한다. Goal review·설계 review·Maestro·curator·retro·설계 대화 packet은 각각 §12·§20의 별도 입력을 쓴다.

구현 대화를 복원할 때 첫 user packet의 형식과 base를 검증하지만 그 원문을 reviewer의 현재 작업 권한으로 재사용하지 않는다. 새 reviewer packet은 현재 attempt packet에서 조립한다. 재진입 시 현재 등록 Task를 `a.task`로 받아 `taskPacket`이 spec·allowed를 채우고, run 기록에서 읽은 적용할 Operator answer를 함께 전달한다. 따라서 같은 base의 구현 문맥에 예전 범위가 있어도 현재 등록 정보와 답을 가리지 않으며, base가 다른 구현 packet도 reviewer 입력을 대체하지 않는다. 현재 candidate·diff·gate 결과·이전 findings·dispositions는 리뷰 단계에서 더한다. 구현자 summary의 승인 주장은 등록 Task나 Operator answer를 대신하지 않는다.

`advisor` packet은 원래 Goal 제목·요청·설계 위치, 현재 Task spec·base, 원천 요청 id·종류·부모 run과 저장 event payload 원문(결정의 상황·선택·이유 또는 질문 포함), 관련 결정·사람 답 및 Task가 가리키는 DESIGN을 읽으라는 안내를 담는다. 부모 Conversation·Sink는 공유하지 않으며 자기 submit_advice로 한 요청만 판단한다. 중간 diff·gate·최종 독립 리뷰 의무를 붙이지 않는다. 생산자 연결은 Task 입력 활성 비트로 선택한다. 재개 부모의 첫 본 요청은 현재 실행의 영속 원천을 같은 루프 context 아래 복원해 합류 대상으로 삼는다. 자식의 원천 부모 신원은 유지하되 모델·fallback·arm 계약은 정상 초기화한 현재 부모의 설정을 사용하며 전역 reset은 모델을 호출하지 않는다. lane 결정의 방향 지시는 lane run·D seq·검토자 run 출처와 함께 부모 Task 입력으로 전달한다. 최종 독립 검토의 결정 자료에는 원천 요청·저장 판정·오류·사람 답과 구현자가 기록한 지시 응답을 함께 싣고, 이어가는 검토에도 같은 자료를 제공한다. redirect는 finding이나 승인이 아니므로 구현자는 관련 record_decision에 근거를 남겨 거절할 수 있다.

`cause` packet은 일반 Task·reviewer packet을 덜어 만드는 대신 다음 자료만 고른다. Goal 맥락, Task spec·allowed, `# Cause check`의 직전 candidate(없으면 attempt base)..submit tree 범위와 diff stat, allowed 밖 변경과 submit adjacent 대조, 현재 round의 findings 전부와 이번 dispositions(cause 포함), 판정할 fixed 번호와 `roles/reviewer/agent.md`의 "Prior findings and dispositions" 절을 가리키는 해결 기준 안내다. gate·예산·동기화 리뷰·implementer claims·이전 attempt와 일반 리뷰 지시는 넣지 않는다. allowed·prior 자료 출력과 일반 리뷰 의무를 분리해 자료만 사용하며 attempt packet·독립 리뷰의 원래 findings는 바꾸지 않는다.

allowed가 비어 있지 않고 범위 밖 변경이 있으면 `# Changes outside allowed paths`에 파일별 분류와 adjacent 대조를 표시한다.

- 분류는 `_test.go`·`_test.mjs`·`_test.js` 파일이면 `test`, 그 밖에 allowed의 생산 파일과 같은 디렉터리이면 `same-dir`, 나머지는 `other`다. 분류 경로는 슬래시·소문자·clean으로 정규화하며 디렉터리 접두와 테스트 파일은 생산 파일로 세지 않는다.
- 해당 파일의 adjacent 항목이 없으면 `근거 없음`, 항목이 있어도 분류와 rule이 맞지 않으면 `§3.5 밖`, 맞으면 `rule <n>: <reason>`을 표시한다. adjacent의 file은 변경 파일과 정확히 일치해야 한다.
- `same-dir`는 2a·2b, `test`는 1 또는 같은 디렉터리의 check 있는 2a 생산 파일이 adjacent에 함께 있는 2a만 맞는 것으로 표시한다. 2a 항목 자체에도 비어 있지 않은 check가 없으면 `§3.5 밖`이다. `other`는 맞는 rule이 없다. 이 기계 대조는 제출을 거절하지 않으며, 근거 내용의 타당성에 대한 독립 판정은 §3.5를 따른다.
- allowed가 비어 있으면 이 분류는 하지 않고 adjacent가 있을 때 `# Adjacent changes` 아래 file·rule·reason을 그대로 나열한다.

캐시 키는 attempt 역할 run `<goal>/<task>/a<n>/<role>`(원인 판정은 role `cause`), lane `<goal>/<task>/a<n>/lane<i>`, Maestro `<goal>/<task>/maestro`, 설계 대화 `design-chat:<chat id>`다. 같은 일을 잇는 접두를 공유하되 서로 다른 작업의 instructions를 섞지 않는다.

### 7.8 엔진 메시지와 규칙 알림

fix round는 새 packet이 아니라 같은 대화 뒤의 `# Round <n>` user message다. gate 출력 또는 번호 붙은 `# Findings`와 전부 보고할 의무를 담는다. gate-only round는 임의의 findings·dispositions 의무를 만들지 않는다. 재시작은 `# Restart`로 마지막 기록 뒤 tool은 실행되지 않았을 수 있다고 알린다. implementer는 남은 worktree를 status·diff로 확인하고 reviewer는 같은 diff의 리뷰를 잇는다. provider 실패 뒤에는 첫 문장만 provider 요청 실패와 failure 종류로 바꾼다. review 복원은 마지막 non-review 뒤 같은 round의 review 중 model_response가 있는 최근 run을 쓴다. 첫 user Item에 현재 base..candidate의 Diff 줄이 없거나 복원할 수 없으면 WARN 후 새 packet으로 시작한다. 이어 가면 continued_from을 기록하고 §7.6의 예산을 이월한다.

통합 head 이동의 `# Merged tree`·`# Attempt` 메시지는 이전 base와 새 head, 남은 변경·작업 확인을 전한다. 병합 tree 재검사 실패·merge 경합과 한도 예산 실패는 대화를 이어받지만, 그 밖의 실패는 새 대화이며 이전 실패는 참고 자료다. 충돌 round와 작업 인계 절차는 §4에서 정한다.

`# Direction check`는 implementer의 성공한 파일 쓰기에서 계획 경로 밖 변경과 테스트 선언 삭제를 검사한다. 실제 쓰기에 쓴 해석 경로로 allowed를 판정하며 touches를 경로 판정에 쓰지 않는다. allowed가 비어 있으면 경로 판정은 생략한다. 경로 밖 변경에는 필요한 확장과 이유를 record_decision으로 기록하고 계속하도록 안내한다. Go 테스트 선언은 parser로 *_test.go 쓰기 전후의 수신자 없는 Test·Benchmark·Fuzz 접두 함수 집합을 비교하며 파싱 실패면 판정하지 않는다. 이 판정은 경로 비교·parser만 쓰고 별도 Git·프로세스·LLM을 쓰지 않는다. allowed·test_deleted를 각각 run당 한 번 note에 남기고 같은 반복의 알림을 한 user message로 모은다. implementer의 `read_file`이 머리를 돌려준 worktree 파일은 호출마다 `read_files` note(경계 검사가 푼 worktree 상대 해석 경로 목록)로 남기며 오류·거부·`not read`·`{tmp}` 읽기는 넣지 않고 모델에는 보내지 않는다. 거부·tool 오류는 검사하지 않고 읽기 실패는 WARN 후 그 규칙만 생략한다. 테스트 보호 대상과 딸린 변경 규칙은 §3.3·§3.5를 따른다.

알림 본문은 finding이 아니며 dispositions에 넣지 말 것, notes는 reviewer에게 가지 않을 것, 명세의 실제 모순이 아니면 멈추거나 ask_user로 돌리지 않고 계속할 것을 함께 말한다. 쓰기를 막는 승인 장치도 아니며 reviewer 판정을 대신하지 않는다.

원인 판정의 비종료 안내는 첫 줄이 `cause check notice: round <n>`이고 미해결 번호별 판정 reason을 담는다. 마지막에는 원인을 고친 뒤 같은 번호로 dispositions를 다시 써서 submit하고, 판정에 동의하지 않으면 근거와 함께 rejected로 바꿀 수 있다고 안내한다. 새 finding·새 round가 아니며 같은 round의 다음 submit은 판정 없이 받는다. 전달 근거는 이 attempt의 implement events에 저장된 submit tool_result의 첫 줄뿐이고 summary·notes·tool_call은 근거가 아니다. 안내 저장 전 중단은 succeeded 자식 결과를 재사용하며, 이 안내나 재제출 수용이 다음 독립 리뷰의 prior 판정을 대신하지 않는다 (§4.3-2).

활성 질문의 답·지시·사람 답은 `# Task input <id> (<kind>)`로 다음 본 요청에 전한다. 잔존 종료형 질문의 답은 `# Operator answer`로 전하며 활성 질문 경로와 구별한다. 권한 있는 엔진 사건과 단순 모델 주장을 구별한다(§12.4).

호출 없음·반복·`incomplete` 알림은 첫 줄 `# Engine notice` 뒤에, 사람이 쓴 말이 아니며 요청·승인을 담지 않는다는 문장을 먼저 적는다. 머리줄 없는 user message는 사람의 말로 읽혀, 설계 대화가 `submit`을 등록 요청으로 해석하기 때문이다. 이 머리줄은 compaction 보호 대상이 아니다.
