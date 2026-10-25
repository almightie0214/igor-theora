# 대화방이 직전 턴의 조사를 이어받는다 (chat-continue)

대화방의 다음 턴은 직전 턴의 대화를 도구 호출·결과까지 그대로 이어받아 시작한다. 이어받은 대화는 바꾸지 않고 뒤에만 붙인다. 창이 차면 기존 압축이 줄인다. 캐시가 5분에 만료되는 Claude는 대화방 답 뒤 설정한 시간(`cache.chat_minutes`, 기본 10분)까지, 구현 작업은 escalate 대기를 포함한 모든 대기 동안 엔진이 캐시를 유지한다. 유지 비용이 다시 쓰기 한 번에 닿으면 멈춘다. 캐시 카드는 토글 없이 "Claude 대화방은 5분 캐시와 답 뒤 [N]분의 KA를 사용합니다." 한 문장과 그 안의 분 입력만 보인다.

## 0. 결과

사용자 요청(2026-10-25), 대화 순서대로:

1. "캐시 5분 + KA를 넣은 상태에서 대화방의 채팅은 어떻게 되는거지? 영원히 KA하나?"
2. 대화방에는 캐시 유지가 없다는 답을 듣고: "대화방은 대화방만의 KA가 있어야 할 것 같은데. 5분은 너무 짧지. 캐시로 아낄 수 있으면 아낄 수 있는 방향으로 가는게 맞아."
3. "현재 시각을 컨텍스트로 넣고있었던거야? 그냥 화면에서 보여주기만 하고있는게 아니고??"
4. "같은, 각 대화 아래에 작게 표시되는 항목들도 컨텍스트에 들어가고 있는거야?" 이어서 "도구 결과를 버리는 이유는 뭐야?"
5. 기록된 이유가 없다는 답을 듣고: "도구는 이어가는게 좋겠어. 굳이 버릴 필요가 없는것 같아."
6. 이어받기가 토큰을 더 쓴다는 첫 계산을 듣고: "조사 결과를 기억하는게 더 질 좋은 답변을 할 수 있지 않을까?", "chatgpt 나 claude의 windows app 에서는 어떤식으로 처리하고있지?"
7. "업계 공통을 따르되 우리만의 설계를 한번 해보는게 좋을것 같아."
8. 설계 요지(답 뒤 KA 10분)를 듣고: "좋아. KA 몇분까지 할 지는 설정화면에서 설정할 수 있게 하고, 프로바이더 별로 추천/비추천 과 그 이유도 같이 알 수 있게 해줘."
9. "생각해보니 코덱스는 캐시가 24시간 이상이라 KA 없어도 될걸?", "클로드에서 ttl=5m 으로 지정하는 대신, 15m 으로 지정해도 200 나오고 15분이 될까?", "codex에서 prompt_cache_retention을 요청에 넣으면 가격이 더 비싸지나?", 그리고 OpenAI의 "로그인 사용자는 Codex에서 캐시를 계속 유지한다"는 게시물.
10. 프롬프트 캐시 카드 화면을 보고: "codex나 다른건 '캐시를 안쓴다' 가 아니라 '5분+KA는 사용하지 않지만 기본 캐싱기능은 사용한다.' 여야 하는데, 저러면 캐시를 꺼버리는것 같잖아."
11. "생각해보니 저걸 꼭 껐다켰다 할 필요가 없는것 같아. 하네스 자체의 기능으로서 클로드는 5+KA로 가져가고 나머지는 프로바이더측 관리로 가져가면 될것같은데? 뭐 프로바이더 추가할때나 아니면 뭐가 업데이트된걸 확인하고 싶을때를 대비해서 캐시 보존 방식 측정기 하나 있으면 좋긴 하겠지만 말야." 이어서 대화방 KA 시간은 설정으로 남기고, 측정기는 별도 Goal로 하기로 골랐다.
12. provider별 캐시 방식 표시를 넣은 설계를 듣고: "음? 아니야, 저 표시 자체가 필요 없는거야. 그냥, '클로드는 5분 캐시와 N분의 KA를 사용합니다.' 면 돼. 잠깐, 근데 이건 채팅에서만이야. 구현작업은 작업이 끝날때까지 쭉 이어져야되는거야."
13. "아, escalate된걸 유저가 파악하지 못하면 계속 KA떄문에 토큰이 낭비되려나?", "그럼 escalate된 후 6분이 지나면 캐시가 지워지는거야? 구현을 claude로 했을때의 얘기지만." 이어서 비용 기준 상한을 사람 대기에도 쓰는 규칙에: "좋아. 그렇게 하자."

결과:

- **이어받기.** 대화방 턴 T의 직전 턴 P가 정상 답으로 끝났고(§2.1), 이어 가는 조건(§2.2)이 모두 맞으면, T의 run은 P run의 대화로 시작한다. P run의 대화는 마지막 본 요청, 그 응답, 결과가 기록된 도구 결과다. 그 뒤에 `# Turn` 메시지 하나를 붙인다. 조건이 하나라도 맞지 않으면 지금처럼 새 packet으로 시작한다.
- **낡은 기억 막기.** 이어받는 시작마다 엔진은 이어받은 대화에 결과가 남아 있는 `read_file`·`list_dir` 호출을 같은 인자로 다시 실행한다. 기록된 결과와 다르거나 지금 실패하는 경로를 `# Turn`에 알린다. 읽은 결과 자체를 비교하므로, 어느 폴더의 파일이든, 커밋이든 미커밋이든, 중간에 바뀌었다가 되돌려졌든 정확하다. 검색·명령·웹·MCP 결과는 다시 실행하지 않는다는 것도 매 턴 쓴다.
- **캐시 유지는 하네스의 고정 규칙.** 요청에 캐시 TTL을 붙이는 provider(지금은 Claude, `5m`)만 캐시 유지(4분 30초마다 다시 읽기)를 한다. 나머지 provider는 provider가 보존을 관리하므로 다시 읽지 않는다. 켜고 끄는 설정은 없다. 구현 작업은 작업이 끝날 때까지 이어 간다. 도구 대기, round 사이(capture·gate·review 대기), 사람 대기(escalate로 blocked) 모두 같은 규칙이고, 시간 상한 대신 비용 상한이 있다. 다시 읽은 누적 비용(Refresh 응답에 기록된 실제 읽기·쓰기 토큰으로 센다)이 대화를 한 번 다시 쓰는 비용에 닿으면 멈춘다(Opus에서 모두 적중하면 다시 읽기 24번, 약 108분). 대화방은 P가 정상 답으로 끝나면 P의 마지막 본 요청을 다시 읽는다. 시각은 그 요청 시작부터 4분 30초 간격이고, 수거보다 이르지 않으며, run 종료 + `cache.chat_minutes`(기본 10분)까지다.
- **화면.** `프롬프트 캐시` 카드에서 provider별 Keep Alive 토글이 없어진다. 안내는 한 문장이다: `Claude 대화방은 5분 캐시와 답 뒤 [N]분의 KA를 사용합니다.` `[N]`은 숫자 입력(1–60)이고, 바꾸면 자동 저장된다. provider별 캐시 방식 문장은 두지 않는다.
- **Claude 요청 유효성.** 이어받기는 지시·도구를 고정하고 대화를 뒤에만 붙인다. 앞부분이 바뀌는 경우(기존 압축 등)를 위해, Claude 요청은 늘 `thinking.block_binding.prefix_mismatch_behavior: "drop_block"`과 beta `thinking-binding-controls-2026-08-01`을 보낸다. 앞부분이 바뀐 뒤의 생각 블록은 API가 버리고, 요청은 성공한다.
- 현재 시각은 `# Turn`에만 둔다. 새 packet의 `# Chat`에서도 뺀다.

업계와 같은 점은 셋이다. 대화를 이어받고, 대화는 뒤에만 붙이며, 창이 차면 요약한다. Claude Code·Codex CLI·Claude 앱이 이 방식이다. 우리 방식에서 다른 점은 둘이다.

- 이어받은 파일 읽기 결과가 낡았는지 같은 읽기를 다시 실행해 매 턴 알린다.
- 캐시 유지는 provider의 보존 방식에 따라 정한다. 요청 TTL이 5분인 Claude만 유지하고, 보존 시간을 provider가 정하는 나머지는 유지하지 않는다.

확인:

- 엔진·화면 계약 테스트는 Task별 완료 조건(§6)을 돌린다.
- 착륙 뒤 운영자 확인:
  1. 한 대화에서 파일을 읽게 한 뒤 1분 안에 이어 묻는다. 둘째 턴이 같은 파일을 다시 읽지 않는지, 첫 응답의 캐시 읽기가 직전 마지막 요청의 Input과 맞는지 본다.
  2. 같은 대화를 8분 뒤 이어 묻는다. 로그에 `캐시 갱신` 행이 있고, 첫 응답이 캐시를 읽었는지 본다.
  3. 하루 뒤 대화방의 다시 읽기 비율(지금 20%)과 턴 시간을 본다.

### 0.1 실측과 비용 모의 (2026-10-25, 이 프로젝트 DB)

스크립트는 `.theora/review/chat-continue/`의 `reread.py`·`toolsize.py`·`growth.py`·`retention.py`·`chatsim.py`다.

- **지금 턴 사이 캐시.** 맞는 것은 모든 대화가 공유하는 지시·도구 약 34.5k뿐이다. 새 packet은 매 턴 새로 쓴다.
- **다시 읽기.** 같은 대화의 앞 턴이 읽은 경로를 다시 읽은 호출은 2,661번 중 382번이고, 읽기 출력 1,094만 자 중 216만 자(20%)다. 같은 경로라도 파일이 바뀌었거나 다른 범위를 읽은 경우가 섞여 있어, 전부 없앨 수 있는 낭비는 아니다.
- **턴 사이 간격.** p50 4.0분이다. 5분 안이 62%, 15분 안 87%, 30분 안 91%다. 뒤에 턴이 없는 마지막 턴이 22%다.
- **provider별 보존(문서와 실험).** 판단 근거는 provider가 밝힌 보존 방식이다. DB의 캐시 판정 기록은 앞부분 불변·Refresh 부재를 보증하지 않으므로 근거로 쓰지 않는다.
  - Claude: 요청 TTL이 보존을 정한다. 허용값은 `5m`·`1h`이고, `15m`은 400으로 거부됐다(2026-10-25 실험 `.theora/tmp/cachettl15`).
  - Codex(gpt-6.x): OpenAI 문서상 기본 최소 보존이 30분이다(`prompt_cache_options.ttl` 기본 `30m`, 쓰기 1.25배. `12h`는 쓰기 2.5배). 로그인 사용자의 Codex 캐시를 계속 유지한다는 OpenAI 발표(2026-10-21)도 있다. 같은 접두를 20분 뒤, 그리고 그 뒤 45분(처음부터 65분) 뒤 다시 읽은 실험(`.theora/tmp/codexsession`)에서 같은 session_id·새 session_id 모두 매번 8,454 중 8,320을 읽었다. API의 쓰기 배수(1.25배·2.5배)는 API 요금이고, Theora의 로그인 Codex 호출은 Codex 크레딧으로 계산된다.
  - xAI: 문서상 캐시는 언제든 비워질 수 있고 보존 시간을 밝히지 않는다.
  - Hive: 보존 시간을 밝힌 문서는 없다. 새 접두 다섯 개를 한 번에 쓰고 각각 10·15·20·30·45분 뒤 한 번씩만 읽은 실험(`.theora/tmp/hiveretention`, DeepSeek v4.1 flash)에서 모두 9,170 중 8,960을 읽었다. 2026-10-23 실험에서는 61분 뒤 빗나갔다. 보존은 45–61분 사이다.
  - Coral: 보존 시간을 밝힌 문서도, 실험도 없다.
- **Claude 생각 블록(실험 `.theora/tmp/thinkbind`, Opus 5.5).** 지시를 바꾼 뒤 이전 생각 블록을 다시 보내면, 설정 없이는 성공하고(이 계정은 2026-08-31 전에 만들어져 기본 검사를 하지 않는다), `error`는 400, `drop_block`은 블록을 버리고 성공한다. 2026-08-31 이후 만든 계정은 기본이 `error`다. 지금 압축은 최근 턴을 생각 블록째 남기므로 그런 계정에서 400이 난다.
- **비용 모의(`chatsim.py <r> <w> [5m|long]`).** 지금 방식(새 packet)과 이어받기를 같은 캐시 모델로 비교한, 입력 토큰 환산이다. 표본은 2026-10-16 이후 성공한 대화방 사용자 턴 217개(Claude 응답만)다.
  - 턴의 2번째 이후 요청은 기록된 비용을 쓰고, 이어받기는 여기에 더 실은 문맥을 읽기 단가로 더한다.
  - 첫 요청에서 새 packet은 공유 앞부분 적중 + 나머지 쓰기다. 이어받기는 직전 턴 마지막 요청 적중 + 아직 캐시되지 않은 꼬리(마지막 출력 + 새 메시지) 쓰기다.
  - 적중 확률은 `5m`이면 마지막 읽기 뒤 5분 안에서만 1이고, `long`이면 0.95다.
  - KA는 마지막 요청 시작 + 4.5분 간격으로, 수거 이후 run 종료 + C분까지 읽는다.
  - 다른 대화의 공유 앞부분 적중, 압축, target 변경, 다시 읽기 감소는 넣지 않았다.

| 보존 · 단가(읽기/쓰기) | 이어받기, KA 없음 | KA 10분 | KA 30분 |
| --- | --- | --- | --- |
| 5분(Claude) · Fable 0.025/1.25 | +21.6% | **−6.2%** | −7.4% |
| 5분(Claude) · Opus·Sonnet 0.05/1.25 | +26.6% | **+6.3%** | +10.0% |
| 5분(Claude) · Haiku 0.1/1.25 | +33.4% | +23.3% | +33.7% |
| 긴 보존 · 0.05/1.25 | **−0.6%** | +14.8% | +37.1% |

  늘어나는 비용의 대부분은 한 턴의 모든 요청이 더 큰 문맥을 읽는 캐시 읽기다. 다시 읽기가 사라진다고 보는 낙관적 경우, 쓰기와 그 뒤 읽기로 Opus 환산 약 1.9M(지금의 약 7%)이 더 빠진다.

결정:

- 이어받는다. 사용자는 비용을 듣고도 조사 결과를 기억해 더 나은 답을 하는 쪽을 골랐다(요청 5–7). 위 모의로는 긴 보존 provider에서 비용이 같고, Claude Opus에서 +6% 안팎이다. 품질 효과는 착륙 뒤 관측한다.
- 이어받은 대화는 바꾸지 않는다. 오래된 도구 출력을 정리하는 안을 검토했으나 넣지 않는다. Claude는 앞부분을 고치면 그 뒤의 생각 블록이 무효가 되고, 캐시가 살아 있을 때 고치면 뒤를 전부 다시 쓴다. 크기는 기존 압축(`limits.compaction_percent`)이 맡는다.
- 앞부분이 바뀌는 경우는 Claude 인코더 한 곳에서 `drop_block`으로 처리한다. 원인은 Claude의 생각 블록이 보낸 앞부분에 묶인다는 규칙이고, 압축·계정 차이·실수 어느 쪽이든 같은 규칙에 걸리기 때문이다. 버려진 블록은 과금되지 않지만, 모델이 그 추론을 다시 만드느라 출력이 늘 수 있다. 이런 일은 앞부분이 바뀐 뒤 그 무효 블록이 대화에 남아 있는 요청마다 생긴다. 대화를 뒤에만 붙이는 이어받기에서는 생기지 않는다.
- 캐시 유지는 사용자가 고르는 기능이 아니라 하네스의 고정 규칙이다(요청 11). 기준은 응답의 `CacheTTL`이 비어 있지 않다는 것 하나다. 요청에 TTL을 붙이는 곳이 provider 송신(`sendAccount`) 한 곳이고, TTL이 있다는 것은 캐시가 그 시간에 만료된다는 뜻이기 때문이다. provider 이름 목록을 엔진에 두지 않는다. 근거는 provider별 보존 방식이다.
  - Claude: 요청 TTL 5분에 만료된다. 이어받기를 고정한 모의에서 KA 10분은 세 단가 모두 비용을 줄였다(Fable +21.6%→−6.2%, Opus +26.6%→+6.3%, Haiku +33.4%→+23.3%).
  - Codex: 문서상 최소 30분 보존이고, 실험에서 45분 공백 뒤에도 적중했다.
  - Hive: 실험에서 읽지 않고 45분 뒤에도 적중했다. 사용자가 물었다("아까 hive로 사용하는 딥시크는 ka 넣는게 효과적이라고 하지 않았나?"). 그 답은 5분 만료 가정의 계산이었다.
  - xAI: 보존을 보장하지 않으므로 다시 읽어도 남는다는 보장이 없고, 읽기 단가가 쓰기의 25%다.
  - Coral: 보존 시간이 공개되지 않았다.
- 그래서 `cache.keep_alive` 키, 카드 토글, `/settings/cache`의 `keep_alive`, 엔진·agent의 `KeepAlive` 설정 함수를 없앤다. 기존 설정 파일의 `keep_alive` 키는 모르는 키로 버려진다.
- 대화방 KA 시간은 설정 `cache.chat_minutes` 하나(1–60 정수, 기본 10분)다. TTL이 있는 provider만 쓰므로 provider별로 두지 않는다. 10분은 비교한 후보 중 Opus에서 가장 싸고 Fable에서 30분과 1.2%p 차이다. 최적값이라는 뜻은 아니다. 분 설정은 대화방에만 쓴다(요청 12).
- 구현 작업의 캐시 유지는 작업이 끝날 때까지 이어 가는 하나의 규칙이다(요청 12·13). 도구 대기, round 사이 대기, 사람 대기(escalate로 blocked)가 모두 들어간다. 대기가 끝나면 같은 대화가 이어지기 때문이다. 다음 implement가 지적을 받아 잇거나, 사람의 답을 받아 잇거나, 병합으로 작업이 끝난다. 사람 대기는 지금 KA를 보내지 않아서, escalate 뒤 5분이 지나면 답이 와도 대화 전체를 다시 쓴다(G-328 때 사람 대기를 없애는 방향이라 넣지 않았다).
- 시간 상한(round 사이 60분) 대신 비용 상한을 둔다. 마지막 본 요청 뒤 Refresh들에 실제로 쓴 비용의 누계가, 캐시가 만료돼 다시 쓸 때 더 내는 비용 `(w − r) × 마지막 본 요청 Input`에 닿으면 멈춘다. r·w는 그 모델의 캐시 읽기·쓰기 배수다. 다음 Refresh는 그것이 적중할 때의 비용(`r × Input`)까지 더해도 예산 안일 때만 보낸다. 그래서 모두 적중하면 다시 읽기 `floor((w − r) / r)`번이고, 만료된 뒤의 Refresh는 실제 다시 쓰기 비용으로 세므로 그만큼 일찍 멈춘다. 대기가 아무리 길어도, 사용자가 escalate를 못 보고 지나도, Refresh에 쓰는 비용은 예산에 Refresh 한 번의 최대 비용(`w × Input`)을 더한 값을 넘지 않는다. 응답을 받지 못한 Refresh는 그 최대 비용으로 세므로, 오류·재기동이 반복돼도 더 보내지 않는다. 그보다 짧은 대기에서는 다시 쓰기를 아예 없앤다. Fable 49번(약 220분), Opus·Sonnet 24번(약 108분), Haiku 11번(약 50분)이다. 대화방은 `cache.chat_minutes`와 이 상한 중 먼저 닿는 쪽에서 멈춘다.
- 새 provider를 더하거나 보존 방식이 바뀌었는지 확인할 캐시 보존 측정기는 별도 Goal로 한다.
- KA 기여(`ka_kept_tokens`)는 "Refresh가 없었다면 5분 TTL로 만료됐을 앞부분"을 뜻한다. 그래서 TTL `5m` 응답에서, 마지막 성공 Refresh 시작 뒤 5분 안에 시작한 요청에만 센다. 카드의 `효과` 열은 그 가정이 맞는 Claude에만 보이고, 나머지는 `—`다.

## 1. 부족한 것

1. 새 일반 입력과 revise는 늘 새 packet으로 시작하고, 이전 run의 도구 호출·결과를 잇지 않는다(§20.4·§20.6, `designChatContext`→`designPacket`). Prior는 끊긴 같은 입력의 이어 가기(`designContinuation`)에만 쓴다.
2. 이어받은 대화 뒤에 붙일 턴 메시지가 없다.
3. 압축·초기화(`RequestDesignCompact`·`ResetDesignChat`)는 그 순간 완료된 턴에만 표식을 찍는다. 대화를 이어받으면, 그때 실행 중이던 턴이 나중에 끝나면서 표식 없이 앞 턴들의 원문을 실어 나를 수 있다. 문맥을 가져온 시점을 기록하는 곳도 없다.
4. 이어받은 도구 결과가 낡았는지 판단할 근거가 없다. run이 기록하는 base(`openDesignTurn`의 `goalHead`)는 엔진 ref이고, 두 시점의 checkout을 비교해도 그 사이 바뀌었다가 되돌려진 파일이나 checkout 밖 파일은 놓친다. 판단하려면 읽은 결과 자체를 지금과 비교해야 한다.
5. `previous_turn_id`는 claim(`writeDesignClaim`)이 기록한다. `startDesignTurn`이 들고 있는 turn 값은 claim 전의 것이다. claim 뒤 첫 요청 전에 끊긴 run은 지금 새 packet으로 다시 시작한다.
6. "정상 답으로 끝난 턴"의 판정이 한 곳에 없다. stage `design`에는 정상 답·실패·정지·steered·compact가 섞인다.
7. 대화방 턴이 끝난 뒤 캐시를 살리는 요청이 없다. `startCache`·`keepCache`의 끝은 마지막 본 요청 시작 + 60분으로 고정돼 있어, 구현 작업의 gate·review 대기가 길면 작업 도중에 캐시가 끊긴다. 캐시 유지 여부는 provider별 토글(`cache.keep_alive`)로 정하는데, 다시 읽기가 이득인지는 provider의 보존 방식(TTL)으로 이미 정해진다.
8. 다음 대화방 턴의 agent Spec에 직전 캐시 상태(`PriorCache`)가 없어서, 첫 응답의 판정과 KA 기여(`ka_kept_tokens`)가 남지 않는다.
9. 엔진 `stop`의 마지막 tick이 완료 job을 수거한다. 그 자리에서 새 worker를 시작하지 않는다는 규칙이 필요하다.
10. 캐시 유지 시간 설정 키·저장·화면이 없다. 카드의 provider 전원 토글은 그 provider의 캐시를 끄는 것처럼 보인다. 저장 동작(`56-settings-save.js`)과 초안 재적용(`34-settings.js`)은 `keep_alive`만 다룬다. 효과 열은 모든 provider에 5분 만료를 가정한다.
11. `# Chat`의 `지금:`이 `# Turn`과 겹친다.
12. Claude 생각 블록은 보낸 앞부분에 묶인다. 지금 압축은 최근 턴을 생각 블록째 남기므로, 2026-08-31 이후 만든 계정에서는 압축 뒤 요청이 400이다. 이어받기로 대화가 길어지면 압축이 더 자주 돈다.
13. 지시·도구는 agent loop 안(`prepareSpec`·`specTools`)에서 완성되고, MCP는 `designChatContext` 뒤에 열린다. 엔진이 문맥을 정하는 시점에는 실제로 보낼 지시·도구를 모른다.
14. agent는 지정 폴더 밖 자료 읽기·MCP 결과로 실행 중 오염 상태를 켜지만, 영속 note는 주입 감지 때만 남긴다. 원문 도구 결과를 이어받는 턴은 그 run이 외부 자료에 노출됐는지 알 수 없다.
15. 구현 작업의 사람 대기(escalate로 blocked)에는 캐시 유지가 없다. round 사이 캐시 유지는 60분 시간 상한이라, 그보다 긴 gate·review 대기에서는 끊기고 짧은 대기에서는 비용과 무관하게 60분을 채운다. 비용으로 멈추는 규칙이 없다.
16. `keptTokens`는 TTL과 Refresh 시각을 보지 않아, 보존을 provider가 정하는 경우의 자연 적중이나 오래전 Refresh 뒤의 적중도 KA 기여로 센다.

## 2. 이어받기 (Task 1 `chat-taint-record`는 §2.5의 기록, Task 2 `chat-continue`는 나머지)

### 2.1 정상 답 판정

`chatTurnAnswered(turn)`는 대화방 턴이 정상 답으로 끝났는지 store의 영속 값으로 판정한다. 이어받기의 P 조건과 턴 뒤 캐시 유지(§3)가 이 함수 하나를 쓴다. 다음을 모두 만족해야 참이다.

- kind가 일반·`answer`·`revise`다.
- `run_id`가 있다.
- `answer`가 비어 있지 않다. 그래서 steered 안내만 남은 턴은 빠진다.
- `error`가 비어 있다. 그래서 실패·정지·한도 턴은 빠진다.

### 2.2 순서·사슬·조건

**순서.** 지금처럼 run을 열고 claim한 뒤 job이 시작된다. 문맥은 job 안(`designChatContext`)에서 정한다.

1. MCP 연결을 연다. 지금은 `designChatContext` 뒤에 열지만, 최종 도구 목록을 알아야 조건 6을 판정할 수 있으므로 앞으로 옮긴다.
2. claim 뒤의 T를 store에서 다시 읽어 `previous_turn_id`로 P를 정한다.
3. 조건을 판정한다.
4. 이어받으면 문맥을 정한 직후에, 새 packet이면 packet을 만든 직후에 `chat_chain` note를 남긴다.
5. 그다음 agent가 첫 요청을 보낸다.

**사슬.** `chat_chain` note는 `{start, prior, turns, checkpoint}`다. 이 run이 실제로 가져온 문맥 전체를 가리킨다.

- `turns`는 문맥에 든 대화 턴 id 목록이고, 이 run 자신의 턴을 포함한다.
- `checkpoint`는 문맥에 든 대화 checkpoint 본문의 SHA-256이다. 없으면 빈 값이다.
- 새 packet으로 시작한 run: `start`는 자기 run, `prior`는 없음이다. `turns`는 packet의 Conversation에 넣은 완료 턴들과 자기 턴이다. `checkpoint`는 packet에 넣은 checkpoint의 hash다. packet은 대화·checkpoint·턴 목록을 store의 한 읽기 transaction에서 읽는다. 그래서 checkpoint를 읽은 뒤 턴 목록을 읽기 전에 초기화가 끼어드는 일이 없다.
- 이어받은 run: `start`·`checkpoint`는 P run의 값이고, `prior`는 P run, `turns`는 P run의 `turns`에 자기 턴을 더한 것이다.

**조건.** 다음을 모두 만족하면 이어받는다. 하나라도 아니면 새 packet으로 시작하고 WARN `design turn starts fresh`(chat·turn·prior run·reason)를 남긴다.

1. T의 kind가 일반·`answer`·`revise`다.
2. `chatTurnAnswered(P)`가 참이고, P run에 `chat_chain` note가 있다. note가 없는 지난 run은 이어받지 않는다.
3. P run이 가져온 문맥이 아직 유효하다. 두 가지를 본다. 하나는 P run의 `turns`(P 자신 포함)에 든 턴 중 지금 `compacted_at`이 있는 것이 없다는 것이다. 다른 하나는 대화의 지금 checkpoint hash가 P run의 `checkpoint`와 같다는 것이다. 압축·초기화는 그 순간 완료된 턴에 표식을 찍고 checkpoint를 바꾸거나 비운다. 그러니 둘 중 하나라도 달라졌다면, 사용자가 사슬이 실은 문맥을 접거나 지운 것이다. 사슬 안의 이어받기는 checkpoint를 바꾸지 않는다(자동 압축은 새 packet 시작에서만 돈다). 시각이 아니라 영속 값으로 보므로, packet 조립 도중이든 실행 중이든 언제 초기화해도 다음 이어받기가 그것을 본다.
4. `conversationFromEvents(P run events)`가 대화를 돌려준다.
5. T spec의 provider와 모델이 P run의 마지막 본 응답의 provider·모델과 같다. 모델이 바뀌면 이전 모델의 생각 블록을 이어 보내지 않는다.
6. T가 실제로 보낼 Instructions·Tools가 P run의 마지막 본 요청과 바이트 단위로 같다. 실제 값은 agent가 요청을 만들 때 쓰는 함수 하나(`agent.RequestFrame(spec)`, 지금 `prepareSpec`·`specTools`가 하는 조립)로 구하고, agent loop도 같은 함수를 쓴다. MCP 연결 상태·계약 판본이 바뀌어 지시나 도구 목록이 달라지면, 이전 대화를 새 지시·도구에 이어 보내지 않는다. Claude는 지시·도구가 바뀌면 이전 생각 블록이 무효가 된다.
7. 이어받아 보낼 첫 요청 후보가 한도 안이다. 후보는 `RequestFrame`의 지시·도구, 복원 Items(마지막 응답·도구 결과 포함), 턴 메시지, 이번 이미지다. agent의 함수 하나(`agent.ContinuationFits(spec)`)가 판정하고, agent loop의 압축 판정(`requestWindow`)과 같은 계산을 쓴다.
   - 창 필요량이 압축 시작점(`limits.compaction_percent`) 아래다. 이어받자마자 압축하지 않기 위해서다.
   - 후보에 든 이미지 전체(이전 턴의 이미지와 이번 이미지)가 새 packet과 같은 상한(합계 15 MiB·20개) 안이다.
   - 넘으면 새 packet이 대화를 checkpoint·Conversation·첨부 예산으로 다시 담는다.

**끊긴 run의 다시 시작.** 끊긴 run에 본 요청이 기록돼 있으면, 지금의 이어 가기(`designContinuation`)를 따르되 다음을 더한다.

- 그 run의 조건 3을 먼저 본다. 표식이 있으면 기록된 대화 대신 새 packet으로 그 입력을 처음부터 처리한다.
- 새 run은 끊긴 run의 `chat_chain`을 그대로 물려받는다.
- 새 run은 복원한 대화에 §2.3의 다시 읽기를 하고, 바뀐 경로를 `# Restart` 안내에 `## Base` 절(§2.4와 같은 문장)로 붙인다. 그래서 끊기기 전에 읽은 파일이 그 사이 바뀌어도 알린다.

본 요청이 기록되기 전에 끊겼으면 처음 시작과 같은 순서·조건으로 다시 정한다. 그래서 claim 직후에 끊겨도 같은 P를 이어받는다.

**spec.** `Prior` = 복원 대화, `PriorTarget` = P run의 마지막 응답 target, `Continued` = true, `RoundMessage` = 턴 메시지, `RoundImages` = T의 이미지 첨부다. CacheKey·한도는 지금과 같다.

### 2.3 읽은 결과 다시 확인

이어받는 시작(다음 턴, 끊긴 run의 다시 시작)은 모두 같은 확인을 한다. agent의 함수 하나(`agent.ChangedReads(spec, items)`)가 복원 Items에서 결과가 함께 남아 있는 `read_file`·`list_dir` 호출을 찾는다. 그 호출을 같은 인자·같은 도구 구현·같은 정책으로 다시 실행해, 기록된 출력과 바이트 단위로 비교한다.

- 출력이 다르거나 지금 오류인 호출의 경로가 바뀐 경로다. 같은 경로를 여러 번 읽었으면 한 번만 쓴다.
- 이 다시 읽기는 결과를 대화에 넣지 않고, 도구 호출로 기록하지 않는다. 읽기 도구는 승인이 필요 없는 도구다(§12.6).
- 압축으로 결과가 이미 대화에서 빠진 호출은 확인하지 않는다. 모델이 그 내용을 들고 있지 않기 때문이다.
- `search`·`run`·웹·MCP 결과는 다시 실행하지 않는다. 다시 실행하면 외부에 효과가 있거나 결과가 원래부터 매번 다르다.

### 2.4 턴 메시지

**규칙.** 턴 메시지는 새 packet과 같은 조립 함수들로 만든다. 새 packet에서 빼는 것은 이미 문맥에 든 부분뿐이다. 그래서 새 packet에 매 턴 들어가는 값(이름·시각·모드·폴더·메모리 폴더·프로젝트 경로·Base, 그 사이 끝난 다른 턴, 초안, Goal, 메모리, 첨부, Finish)은 이어받는 턴에도 그대로 들어간다. 조립 함수가 하나라서, 나중에 packet에 필드가 늘면 턴 메시지에도 같이 늘어난다.

- 빼는 것은 셋이다. `# Chat`(대화 id·제목, 첫 packet에 있다), `# Checkpoint`(사슬의 checkpoint가 문맥에 있다), 그리고 사슬 `turns`에 이미 든 턴의 Conversation 블록이다.
- 메모리 색인은 첫 packet(items[0], 압축 보호)에 있으므로, 이번 입력으로 고른 주제 본문만 넣는다.

**순서.** 첫 줄은 `# Turn`이다. 압축은 가장 최근 `# Turn` 하나를 보호한다. 순서는 다음과 같이 고정한다.

1. `## 그 사이 대화`: 압축되지 않은 완료 턴 중 사슬 `turns`에 없는 것(T 제외)을 새 packet의 Conversation과 같은 블록(`assistantTurnBlock`, 답하지 못한 메시지 안내 포함)으로, id 순으로 넣는다. 예를 들면 P 뒤의 리뷰 답(판정·요약·대응표)과, 자동 revise 대신 사용자가 보낸 입력의 앞 턴이다. 없으면 이 절을 뺀다. 여기 넣은 턴은 T run의 `turns`에 더한다. 그래서 그 턴의 초기화도 다음 판정이 본다.
2. `## Draft`: 새 packet의 Draft와 같다. 압축이 `save_draft` 인자를 지울 수 있어 매 턴 보낸다.
3. `## Goals`: `designGoals` 그대로.
4. `## Memory`: 이번 입력으로 고른 주제 본문. 없으면 이 절을 뺀다.
5. `writeDesignTurn`의 본문 그대로: 이름(현재 설정)·지금·모드·지정 폴더·메모리 폴더·프로젝트 경로·`## Base`·`## Message`. `## Base`에는 이어받기에서만 두 줄을 더 붙인다.
   - 바뀐 경로가 있으면 그 전체 목록과 `전에 읽은 결과가 지금과 다르다. 이 경로는 근거로 쓰기 전에 다시 읽는다.`
   - 늘 `검색·명령·웹·MCP 결과는 다시 확인하지 않았다.`
6. T의 첨부(`designAttachments`, 새 packet과 같은 형식·상한)와 `## Finish`.

### 2.5 오염

이어받은 문맥은 P run의 문맥과 같으므로, P run이 끝날 때의 실효 오염 상태도 이어받는다.

**원인.** 지금 agent는 네 자리에서 실행 중 오염 상태(`l.tainted`)를 켠다. 지정 폴더 밖 `list_dir`, 지정 폴더 밖 비신뢰 파일 읽기(`assistantReadBytes`), MCP 호출 결과, 주입 감지다. 이 중 영속 note를 남기는 것은 주입 감지(`assistant_blocked`)뿐이다. 그래서 감지 없이 외부 자료를 읽은 run은 기록상 깨끗하다. 새 packet은 답 글만 잇기 때문에 지금까지는 문제가 없었지만, 원문 도구 결과를 잇는 이어받기에서는 그 외부 자료가 문맥에 그대로 남는다.

**수정.** agent의 오염 전환을 함수 하나(`l.taint(source)`)로 모은다. 네 자리가 모두 이 함수를 부른다. 처음 켜질 때 한 번 `assistant_exposed: {source, call_id}` note를 남기고, 그 note 저장이 실패하면 run을 `internal_error`로 끝낸다. 기록되지 않은 오염을 전제로 진행하지 않기 위해서다. store는 `AssistantExposedRuns(runs)`로 `assistant_blocked`·`assistant_taint`·`assistant_exposed` 중 하나라도 있는 run을 돌려준다.

**규칙.**

- 이어받기: P run이 `AssistantExposedRuns`에서 참이거나 대화의 `checkpoint_tainted`가 참이면, 오염된 채 시작하고 `assistant_taint: "continued"` note를 남긴다. 이 note가 다음 이어받기로 전해진다.
- 끊긴 run의 다시 시작: 지금의 보수 규칙(감지 없는 도구 호출만 있어도 오염된 채 시작)을 유지한다. 그 시작에서도 `assistant_taint: "continued"` note를 남겨, 다시 시작한 run을 이어받는 다음 턴이 오염을 이어받게 한다.
- 새 packet의 시작 오염(답 글이 문맥에 남은 run의 `AssistantTaintedRuns`)은 바꾸지 않는다. 새 packet에는 도구 결과가 들어가지 않기 때문이다.
- 오염된 채 시작한 run에는 지금과 같은 경계(메모리 쓰기 승인, 허용 행동 재판정, §12.6)가 그대로 적용된다.

### 2.6 새 packet과 설계자 계약

- `# Chat`은 `<id> — <제목>`만 담는다. 새 packet 경로의 자동 압축(§20.11)·첨부 예산은 그대로다.
- `roles/designer/agent.md`에 다음을 더한다. 직전 턴의 도구 결과가 대화에 남아 있을 수 있다. `# Turn`의 Base가 알린 경로는 이전 결과를 근거로 삼기 전에 다시 읽는다. 검색·명령·웹·MCP의 이전 결과는 시간이 지났을 수 있음을 감안한다.

## 3. 대기 중 캐시 유지 (Task 3 대화방, Task 4 구현 작업 대기·비용 상한)

**시작.** tick의 `collectDesigners`가 대화방 job을 수거할 때, 다음을 모두 만족하면 대화별 worker를 시작한다.

- 엔진이 stopping이 아니다.
- 그 job의 턴이 `chatTurnAnswered`다(store에서 다시 읽는다).
- run events로 만든 `cacheSnapshot`이 있다.
- 그 응답의 `CacheTTL`이 비어 있지 않다.

같은 대화에 worker가 있으면 먼저 cancel·join한다.

**일정.** `startCache`·`keepCache`는 끝 시각을 인자로 받는다(없으면 끝 없음). round의 끝은 아래 "구현 작업의 대기"를 따른다. 대화방은 run 종료 + 시작 시점의 `cache.chat_minutes`분이다. 엔진은 현재 설정을 읽는 함수 `ChatKeepMinutes() int`를 deps로 받는다. 구현자 도구 대기(agent `keepCache`)와 round 사이(`startCache`)의 시작 조건도 같은 기준(마지막 응답의 `CacheTTL`이 있음)으로 바꾸고, `Spec.KeepAlive`·`Deps.KeepAlive`를 없앤다. 읽기 시각은 지금 `keepCache`대로 마지막 본 요청(또는 직전 성공 Refresh) 시작 + 4분 30초이고, 그 시각이 지났으면 바로 읽는다. 그래서 첫 읽기는 수거보다 이를 수 없고, 마지막 요청이 오래 걸린 턴에서는 수거 직후다. 요청 모양·기록(`refreshCache`: 그 run events, `AddRunUsage`, `RefreshResponse`)은 같다.

**끝.**

- 같은 대화의 다음 턴 job이 `designChatContext`에서 P를 정하기 전에 cancel·join한다. 다음 턴의 문맥은 마지막 Refresh 기록까지 읽는다.
- 끝 시각에 닿는다. 진행 중 호출도 취소한다.
- 오류·failed·`ErrRefreshSkipped`가 나면 WARN을 남기고 끝난다. 같은 원본으로는 다시 시작하지 않는다(아래 "실패 뒤 멈춤").
- 엔진 `stop`이 처음에 cancel하고, 마지막 tick 뒤 store를 놓기 전에 join한다. stopping 중에는 시작하지 않는다.

worker는 `e.designers`·`readWorkersActive`에 들지 않는다. 그래서 dispatch와 엔진 교체 대기를 막지 않는다.

**다음 턴의 판정.** 이어받는 턴의 `designSpec`은 P run의 `cacheSnapshot.basis`를 `PriorCache`로 넘긴다. basis에는 마지막 본 요청·응답·시각, 그 뒤 마지막으로 성공한 Refresh 요청·target·시작 시각, 압축 여부가 들어 있다. 첫 응답은 기존 규칙대로 판정된다. 새 packet 턴은 지금처럼 basis가 없다.

**KA 기여.** `keptTokens`는 지금 조건(같은 target, 같은 Instructions·Tools, Refresh Items로 시작, 직전 본 요청부터 5분 이상, CachedInput 양수)에 두 가지를 더한다. 하나는 응답의 `CacheTTL`이 `5m`이라는 것, 다른 하나는 마지막 성공 Refresh 시작부터 이 요청 시작까지 5분 미만이라는 것이다. 기여는 "Refresh가 없었다면 TTL로 만료됐을 앞부분"이다. 보존을 provider가 정하는 경우에는 자연 적중과 구별할 수 없고, 오래전에 끝난 Refresh는 그 적중을 살리지 못했다. 이 조건은 구현자 도구 대기·round 사이 캐시 유지에도 같이 적용된다. basis가 Refresh 시작 시각을 담도록 `CacheBasis`·`cacheSnapshot.read`를 고친다.

**구현 작업의 대기(Task 4).** 구현 작업의 대기는 두 worker가 나눠 맡는다.

- 도구 대기: agent loop의 지금 worker 그대로다(run 안).
- run 밖의 모든 대기: Task별 worker 하나가 맡는다. 지금 `roundStages`의 round worker(`defer startCache`)를 이것으로 바꾼다. 그래서 capture·gate·review 대기, 병합 잠금·병합 tree gate 대기, Maestro 판단과 사람 대기(escalate로 blocked)가 모두 한 worker의 범위다. `cacheRefreshWindow`는 없앤다.

**Task worker의 수명은 저장된 run 상태로 정한다.** 특정 함수 호출(수거·답·특정 재진입 분기)에 묶지 않는다. 그 Task가 어느 경로로 다음 단계에 가든, 다음 implement가 어디서 시작하든 같은 규칙이 맞도록 하기 위해서다.

- 캐시 원본: 그 Task 현재 attempt의 implement run들 중 가장 최근의 본 요청(비-checkpoint·비-Refresh)이다. 모델을 부르지 않고 끝난 implement run(받은 commit 채택 등)은 원본을 바꾸지 않는다. 원본의 응답이 TTL 응답이어야 한다. 다음 이어받기의 `PriorCache`도 같은 원본으로 만든다.
- 배타: 그 Task에 running인 implement run이 있으면 worker는 없어야 한다.
- 유지 조건(살아 있는 worker를 둘지): Task가 done·closed가 아니고, attempt가 끝나지 않았고, running인 implement run이 없고, 실행 선택에서 선택돼 있고 사용자 정지(paused·stopping)가 아니며, worker의 원본이 지금 캐시 원본과 같다. tick은 이 조건이 깨질 때만 살아 있는 worker를 cancel·join한다. 비용 예산과 실패 판단은 tick이 하지 않고 worker가 다음 Refresh를 보내기 직전에 스스로 한다. 그래서 응답을 기다리는 중인 정상 Refresh를 tick이 "응답 없음"으로 오인해 끊지 않는다.
- 시작 조건(worker가 없을 때 새로 둘지): 유지 조건에 더해, 캐시 원본 뒤에 실패하거나 결과를 모르는 Refresh가 없고 다음 Refresh가 예산 안이어야 한다. 이때 응답 없는 Refresh는 소유자가 사라진 전송(이전 worker의 종료·엔진 재기동)이므로 결과를 모르는 것으로 본다. worker는 Task별로 하나라서, 살아 있는 worker가 있는 동안에는 이 판정을 하지 않는다. 그래서 escalate로 사람의 답을 기다리는 Task는 유지하고, 사용자가 Task·Goal·프로젝트 실행을 멈추면 다음 tick에 합류하며 다시 시작하지 않는다.
- 깨우기: implement run의 종료를 저장한 뒤, 그리고 Task의 실행 선택·상태가 바뀐 뒤 엔진을 깨운다(`Wake`). 그래서 다른 일이 없는 엔진에서도 긴 gate가 시작되면 바로 다음 tick이 worker를 맞춘다.
- 맞추기: tick이 `collectCompleted` 뒤에 모든 Task에 대해 유지·시작 조건을 store에서 읽어, 살아 있는 worker는 유지 조건이 깨질 때만 cancel·join하고, worker가 없으면 시작 조건이 맞을 때 시작한다. stopping 중에는 시작하지 않는다. 그래서 수거 뒤 Maestro가 나중에 넘김을 만들거나, Task가 닫히거나, 엔진이 다시 시작해도 다음 tick이 맞춘다.
- 합류: `implement`는 새 implement run을 연 직후, 이어 갈 대화를 정하기 전에 그 Task의 worker를 cancel·join한다. 그 run이 running인 동안은 배타 조건으로 다시 시작되지 않는다. 그 run이 본 요청을 보냈으면 원본이 바뀌어 새 예산으로 센다. 모델을 부르지 않고 끝났으면 원본·누계가 그대로라, 다음 tick이 같은 원본으로 이어 간다. 모든 재진입 경로(지적 round, 답 뒤 `answeredImplement`, `grantedLinesEntry`, 충돌 commit 채택, 재기동)가 `implement`를 지나므로 이 한 곳으로 충분하다.
- attempt가 끝나면(done·attempt 실패) 다음 tick이 유지 조건이 깨진 것으로 보고 합류한다. 엔진 `stop`은 처음에 cancel하고, 마지막 tick 뒤 store를 놓기 전에 join한다.
- 이 worker는 `readWorkersActive`에 들지 않는다.

**비용 상한.** 모든 캐시 유지 worker(구현자 도구 대기, Task worker, 대화방)는 같은 예산을 쓴다.

- 예산: `(w − r) × I`. I는 대상인 마지막 본 요청의 응답 Input이다. 캐시가 만료돼 다음 요청이 다시 쓸 때 더 내는 비용이다.
- 누계: 그 본 요청 뒤 기록된 Refresh 요청마다 비용을 더한다. 응답이 기록된 요청은 `cached × r + write × w + (input − cached − write)`이고, 응답이 없거나(전송 중 종료·취소·오류) 응답에 사용량이 없는 요청은 최대 비용 `w × I`다. 결과를 모르는 전송을 가장 비싸게 세므로, 재기동·worker 교체·오류가 몇 번 있어도 비용을 덜 세지 않는다. 값은 응답 Usage(`CachedInput`, `CacheWrite5m`+`CacheWrite1h`, `Input`)에서 읽는다. 그래서 만료된 뒤의 Refresh는 실제로 쓴 다시 쓰기 비용으로 들어간다.
- 누계는 events(요청·응답 쌍)만으로 계산한다. worker가 바뀌어도(Task worker 재시작, 엔진 재기동) 다음 본 요청 전까지 이어진다. 새 본 요청이 오면 그 요청부터 다시 센다.
- 다음 Refresh를 보내기 전에 `누계 + r × I`가 예산을 넘으면 보내지 않고 멈추며 WARN `cache refresh stopped: cost cap`(task 또는 chat·run·refreshes·spent·budget)을 남긴다. 모두 적중하면 정확히 `floor((w − r) / r)`번 보낸다. 보낸 마지막 Refresh가 다시 쓰기가 되거나 결과를 모르면 예산을 그 한 번만큼(최대 `w × I`) 넘을 수 있고, 그 뒤에는 보내지 않는다.
- 실패 뒤 멈춤: 비용과 별개로, 캐시 원본 뒤 기록된 Refresh 중 응답이 `failed`이거나 `ErrRefreshSkipped`로 끝난 것, 또는 소유자 없이 응답이 없는 것(시작 조건 참고)이 하나라도 있으면 그 원본으로는 더 보내지 않는다. 살아 있는 worker는 자기 Refresh가 실패하면 그 자리에서 끝난다. 판정은 events의 요청·응답 쌍만으로 한다. 그래서 사용량이 기록된 실패든 결과를 모르는 전송이든, 반복 wake·재기동·worker 전환(도구 대기 worker → Task worker, 대화방 worker 재시작)이 같은 원본에 다시 보내지 않는다. 새 본 요청이 오면 원본이 바뀌어 다시 시작할 수 있다. 실패의 원인(provider 장애 등)이 한 번에 풀리지 않는 일이 흔하고, 실패한 전송을 반복하면 캐시를 살리지 못한 채 비용만 쓰기 때문이다.
- Refresh는 한 번만 보낸다. provider Client는 `Request.Refresh`이면 스트림 단절 재시도(`retryBroken`)를 포함한 어떤 재전송도 하지 않고 오류를 돌려준다. `Fallback`은 지금처럼 nil이다. 재시도는 비용을 기록하지 않은 전송을 만들기 때문이다. 그 오류는 응답 없는 요청으로 세진다.
- r·w는 `codex.CacheRates(provider, model)` 한 곳의 표(지금 콘솔 효과 계산의 단가 표를 옮긴 것)에서 읽는다. 표에 없는 모델의 TTL 응답은 r 0.1·w 1.25로 계산한다.

**설정 키.** `cache.chat_minutes`는 1–60 정수 분이다. 키가 없으면 10이다. 범위 밖·정수가 아닌 값은 로드 오류다. 다시 읽기는 현재 설정 함수로 하며, 이미 시작한 worker의 끝 시각은 바꾸지 않는다.

**표시.** 로그는 기존 `캐시 갱신` 행이다.

## 4. 설정 화면 (Task 5)

**없애는 것.** `cache.keep_alive` 키(`config.Cache.KeepAlive`·`Enabled`·검증·기본값, `SaveKeepAlive`), `fileProvider`의 `setKeepAlive`·`keepAlive`, 설정 다시 읽기의 `withKeepAlive`, 비교 실행의 `setKeepAlive`, 카드의 provider 토글과 그 저장·초안 처리, `/settings/cache`·`/api/settings`의 `keep_alive`. Task 3이 엔진·agent에서 이 설정을 더는 읽지 않으므로, 이 Task는 남은 쓰기·표시 경로를 지운다.

**저장.** `/settings/cache`는 `{chat_minutes}`만 받는다. `saveKeys` 경로의 `SaveChatMinutes`가 `cache.chat_minutes`만 바꾸고 다른 아는 키 원문을 보존한다. 다른 형태·범위 밖·정수가 아닌 값은 400이고 파일을 바꾸지 않는다. `/api/settings`의 `cache`는 `{chat_minutes}`(없으면 기본값 10)다. 화면 저장은 `56-settings-save.js`의 자동 저장 큐가 다른 설정과 같은 방식으로 초안·전송·응답 반영·409를 다룬다. 설정 재조회 때 초안을 다시 얹는 `34-settings.js`의 `applySettingsDrafts`는 `cache.chat_minutes` 초안만 다시 얹는다.

**효과 열.** 효과는 Claude에만 계산하고, 나머지는 null(`—`)이다. 5분 만료를 가정한 반사실 계산이기 때문이다. 단가 표(`codex.CacheRates`)는 줄이지 않는다. 화면이 효과를 Claude 행에만 보일 뿐이다. 모델 행·통계 표는 지금과 같다.

**카드.**

- provider 머리: 이름만 둔다. 토글·캐시 방식 문장은 없다.
- 카드 안내: 한 문장 `Claude 대화방은 5분 캐시와 답 뒤 [N]분의 KA를 사용합니다.` `[N]`은 숫자 입력(1–60 정수, 접근 이름 `대화 캐시 유지 시간`)이다. 값이 바뀌면 자동 저장된다. 저장된 값은 1–60 어떤 정수든 그대로 보인다.
- 새 글자는 기존 화면 글자처럼 언어 표(`core/lang/*/board.json`)에 넣는다.

## 5. 하지 않는 것

- 이어받은 대화의 도구 출력·생각 블록 정리. 크기는 기존 압축이 맡는다. 서버 쪽 정리(Claude context editing·on-demand compaction)와 압축 방식 변경은 따로 검토한다.
- 대화방에 `read_output`(저장된 원문 다시 읽기) 주기.
- 검색·명령·웹·MCP 결과의 최신성 확인.
- provider·모델별 분 설정, 구현 작업 대기의 시간 설정, 캐시 유지를 켜고 끄는 설정.
- 캐시 보존 측정기(새 provider·보존 변경 확인용). 별도 Goal로 한다.
- Codex 요청의 `session_id`·`prompt_cache_options` 변경. 보존 실험이 따로 진행 중이다.
- design_review·compact·등록 run의 이어받기와 그 뒤 캐시 유지. 다른 provider·모델로의 대화 변환.
- escalate 자동 대응 개선. 사용자가 따로 다루겠다고 했다("escalate에 대한 자동 대응을 더 완벽하게 할 수 있어야겠네.").

## 6. Task

1. **`chat-taint-record` — 대화방 run이 외부 자료에 노출된 사실을 기록한다** (~60)
   - 읽을 DESIGN: §12.6 오염·외부 자료 노출·승인 경계, §20.3 오염 판정.
   - 바꿀 것: `core/agent/assistant.go`·`core/agent/assistant_run.go`(오염 전환 네 자리를 `l.taint(source)` 하나로 모으고 처음 켜질 때 `assistant_exposed` note), `core/store/assistant.go`(`AssistantExposedRuns`).
   - DESIGN: §12.6에 오염 전환은 한 함수가 하고 처음 켜질 때 `assistant_exposed` note를 남긴다는 문장과 그 이유(실행 중 오염은 감지 note 없이도 켜지므로, 문맥을 잇는 쪽이 영속 기록으로 알 수 있어야 한다). §20.3에 `AssistantExposedRuns`. 새 packet의 시작 오염 규칙은 바꾸지 않는다.
   - 완료 조건 테스트:
     1. `go test ./core/agent -run '^TestAgentLoop$' -count=1` exit 0. 오염 상태를 켜는 네 자리(지정 폴더 밖 list_dir, 지정 폴더 밖 비신뢰 읽기, MCP 결과, 주입 감지)가 각각 처음 한 번만 `assistant_exposed` note를 남기고, note 저장 실패는 `internal_error`로 run을 끝낸다. 지정 폴더 안 읽기·메모리 읽기는 남기지 않는다.
     2. `go test ./core/engine -run '^TestAssistantTurn$' -count=1` exit 0. `AssistantExposedRuns`는 `assistant_blocked`·`assistant_taint`·`assistant_exposed` 중 하나라도 있는 run을 돌려주고, 새 packet 턴의 시작 오염은 지금과 같다.
     3. `go test ./core/policy -count=1` exit 0.
   - TESTS.md: AgentLoop 줄에 오염 전환의 `assistant_exposed` note를, AssistantTurn 줄에 `AssistantExposedRuns`를 더한다.
   - 전체 검사는 gate가 한다.
   - 변경 허용 경로: `core/agent/assistant.go`, `core/agent/assistant_run.go`, `core/store/assistant.go`, `docs/core/design/12-roles.md`, `docs/core/design/20-design-chat.md`, `docs/core/TESTS.md`, `core/agent/contract_agent_loop_test.go`, `core/agent/contract_assistant_policy_test.go`, `core/engine/contract_assistant_test.go`, `core/engine/contracts_test.go`, `core/policy/tests_test.go`.

2. **`chat-continue` — 대화방 턴이 직전 턴의 대화를 이어받는다** (~290, deps `chat-taint-record`)
   - 읽을 DESIGN: §4.7 대화 복원, §7.2 요청 조립, §7.5 압축·보호 제목, §8.2 Claude Messages 요청, §12.6 오염·외부 자료 노출·승인 경계, §20.1, §20.3, §20.4, §20.6, §20.11.
   - 바꿀 것: `core/engine/designer_continue.go`(`chatTurnAnswered`, claim 뒤 P 결정·사슬·조건, 복원, 턴 메시지, 끊긴 run의 다시 시작), `core/agent/continuation.go`(새 파일: `RequestFrame`·`ContinuationFits`·`ChangedReads`), `core/store/design_chats.go`(packet용 대화·checkpoint·턴 목록 한 읽기 transaction), `core/engine/designer.go`(`designChatContext`의 이어받기 분기·spec·note 순서), `core/engine/designer_packet.go`(`# Chat` 시각 제거, 새 packet과 턴 메시지가 같은 조립 함수를 쓰고 이미 문맥에 든 부분만 빼도록 나눔), `core/engine/assistant.go`(이어받기 오염 시작),  `roles/designer/agent.md`, `core/agent/loop.go`·`core/agent/maestro.go`(`RequestFrame` 하나로 지시·도구 조립), `core/engine/designer.go`의 MCP 여는 순서, `core/claude/encode.go`·`core/claude/options.go`(`drop_block`과 beta 헤더).
   - DESIGN: §12.6에 이어받기의 오염 계승(이유: 원문 도구 결과가 문맥에 남는다), §7.2에 요청 지시·도구를 `RequestFrame` 하나가 만든다는 문장, §8.2 Claude Messages에 `drop_block`과 그 이유(생각 블록은 보낸 앞부분에 묶이고 압축 등으로 앞부분이 바뀌면 무효가 된다), §20.4의 "새 입력은 이전 run의 tool 호출·결과를 잇지 않는다"를 §2의 판정·순서·사슬·조건·읽은 결과 다시 확인·턴 메시지·새 packet으로 바꾸고 이유(조사 결과를 다음 턴이 근거로 쓰고 다시 읽기를 줄인다. 대화는 뒤에만 붙인다)를 쓴다. §20.3에 정상 답 판정·note 순서·끊긴 run의 다시 시작·이어받기 오염을, §20.6에 revise도 같은 규칙으로 이어받는다를, §20.11에 압축·초기화가 사슬을 끊는다를 더한다. 수치는 쓰지 않는다.
   - 완료 조건 테스트:
     1. `go test ./core/engine -run '^TestDesignConversation$' -count=1` exit 0. 행 `DesignerContinuesPriorTurn`을 더한다. 첫 턴에 read_file을 쓴 가짜 provider 대화에서 다음이 성립한다. 둘째 턴의 첫 본 요청 Items는 첫 턴 마지막 본 요청 Items·응답·도구 결과로 시작해 `# Turn` 메시지로 끝난다. 첫 턴 run의 `chat_chain`은 start가 자기 run이고 turns가 packet의 Conversation 턴과 자기 턴이며 checkpoint가 packet에 넣은 checkpoint의 hash다. 둘째·셋째 턴은 같은 start·checkpoint에 자기 턴이 더해진 turns를 갖는다. 첫 턴이 읽은 파일을 그 뒤 바꾸면, 또는 첫 턴 도중 A→B로 바뀐 파일을 B로 읽은 뒤 A로 되돌리면, 둘째 턴 `## Base`가 그 경로를 알린다. 바뀌지 않은 파일·압축으로 결과가 빠진 호출·search 결과는 알리지 않고, 다시 읽기는 도구 호출 event를 남기지 않는다. 새 packet이 되는 경우는 다음이며 각각 WARN이 남는다: provider·모델 변경, MCP 도구 목록 변경(최종 Tools 비교), 마지막 응답이 커서 후보 요청이 압축 시작점 이상, 이전 턴과 이번 턴의 이미지 합이 15 MiB 또는 20개 초과, P 실패·정지·steered, P에 `chat_chain` 없음, 첫 턴 완료 → 초기화 → 둘째 턴 시작(P 자신에 표식), 첫 턴 packet이 checkpoint를 읽은 뒤 수동 압축·초기화(checkpoint hash 불일치), 둘째 턴 실행 중 초기화 → 둘째 턴 완료 → 셋째 턴 시작. claim 뒤 첫 요청 전에 끊긴 둘째 턴을 다시 처리하면 같은 P를 이어받고, 본 요청 뒤 끊긴 둘째 턴은 사이에 초기화가 있었으면 새 packet이고, 없었으면 끊긴 run의 `chat_chain`을 물려받으며, 끊기기 전에 읽은 파일이 그 사이 바뀌었으면 `# Restart`의 `## Base`가 알린다. packet용 store 읽기는 대화·checkpoint·턴 목록을 한 transaction에서 읽는다. 턴 메시지는 새 packet과 같은 조립으로 이름·시각·모드·폴더·메모리 폴더·프로젝트 경로·Base·Draft·Goals·첨부·Finish를 담는다. 비서 이름을 P 뒤에 바꾸면 이어받은 첫 요청에 새 이름이 들어간다. P가 리뷰를 제안하고 리뷰 턴 R이 PASS 또는 changes_requested 답을 저장한 뒤 사용자가 일반 입력 T를 보내면, T의 `## 그 사이 대화`에 R의 답이 있고 T run의 `turns`에 R이 들어간다. 그 뒤 R에 초기화 표식이 생기면 다음 턴은 새 packet이다. 오염된 P 뒤의 턴은 오염된 채 `continued` note로 시작한다. 주입 감지 없이 지정 폴더 밖 파일을 search·read_file·list_dir로 읽거나 MCP를 부른 P 뒤의 턴도 오염된 채 시작해, 메모리 쓰기가 승인 카드를 요구하고 허용 행동이 재판정된다. 그런 P가 끊긴 뒤 다시 시작해 끝났을 때도 다음 턴이 오염을 이어받는다. 새 packet 턴의 시작 오염은 지금과 같다. revise 턴도 직전 설계 턴을 이어받는다.
     2. `go test ./core/engine -run '^TestChatPacket$' -count=1` exit 0. `# Chat`이 `<id> — <제목>` 한 줄이고 `지금:`은 `# Turn`에만 있다.
     3. `go test ./core/claude -count=1` exit 0. Messages 요청 본문의 `thinking`에 `block_binding.prefix_mismatch_behavior: drop_block`이 있고, 키·OAuth 두 경로의 `anthropic-beta`에 `thinking-binding-controls-2026-08-01`이 있다.
     4. `go test ./core/agent -run '^TestAgentLoop$' -count=1` exit 0. 요청의 Instructions·Tools가 `RequestFrame(spec)`과 같다. `ContinuationFits`는 loop의 압축 판정과 같은 창 필요량으로 판정하고 이미지 합계 15 MiB·20개를 넘으면 거짓이다. `ChangedReads`는 결과가 남은 read_file·list_dir만 다시 실행해 출력이 다르거나 오류인 경로를 돌려준다.
     5. `go test ./core/policy -count=1` exit 0.
   - TESTS.md: Claude 요청 계약 줄에 drop_block과 beta 헤더를, AgentLoop 줄에 RequestFrame을, DesignConversation 줄에 "정상 답으로 끝난 같은 provider·모델·최종 지시·도구의 직전 턴은 사슬이 실은 턴에 압축·초기화 표식이 없고 압축 시작점 아래일 때 도구 결과까지 이어받고, 이어받은 read_file·list_dir 결과 중 지금과 다른 경로를 알리며, 조건이 깨지면 새 packet"을, ChatPacket 줄에 "현재 시각은 Turn에만"을 더한다.
   - 전체 검사는 gate가 한다.
   - 변경 허용 경로: `core/engine/designer_continue.go`, `core/engine/designer.go`, `core/engine/designer_packet.go`, `core/engine/assistant.go`, `core/engine/design_review.go`, `docs/core/design/12-roles.md`, `core/agent/continuation.go`, `core/agent/loop.go`, `core/agent/maestro.go`, `core/store/design_chats.go`, `core/claude/encode.go`, `core/claude/options.go`, `roles/designer/agent.md`, `docs/core/design/07-agent.md`, `docs/core/design/08-providers.md`, `docs/core/design/20-design-chat.md`, `docs/core/TESTS.md`, `core/agent/contract_agent_loop_test.go`, `core/engine/contract_assistant_test.go`, `core/agent/tools.go`, `core/agent/compaction_run.go`, `core/store/design_delivery.go`, `core/store/contract_design_turns_test.go`, `core/claude/contract_claude_authentication_test.go`, `core/claude/contract_messages_protocol_test.go`, `core/engine/conversation_events.go`, `core/engine/designer_stop.go`, `core/engine/contract_designer_turn_continue_test.go`, `core/engine/contracts_test.go`, `core/engine/contract_chat_packet_test.go`, `core/engine/contract_designer_continue_test.go`, `core/engine/contract_designer_test.go`, `core/policy/tests_test.go`.

3. **`chat-cache-keep` — Claude 대화방 답 뒤 설정한 시간 동안 캐시를 이어 간다** (~220, deps `chat-continue`)
   - 읽을 DESIGN: §4.3-2 round 캐시 유지, §7.2 캐시 판정·도구 대기 캐시 유지·`ka_kept_tokens`, §8.2 Request.Refresh·CacheTTL, §11.1·§11.3·§11.6, §15 엔진 종료·교체 대기, §20.3.
   - 바꿀 것: `core/config/config.go`(`cache.chat_minutes` 읽기·검증·기본값), `cmd/theora/run.go`·`cmd/theora/settings_reload.go`(현재 분 함수 전달, `KeepAlive` 전달 제거), `core/agent/types.go`·`core/agent/cache_refresh.go`(도구 대기 캐시 유지를 마지막 응답 `CacheTTL`로 시작, `Spec.KeepAlive` 제거, `CacheBasis`의 Refresh 시각, `keptTokens`의 TTL·Refresh 시각 조건), `core/engine/types.go`(deps `ChatKeepMinutes`, `Deps.KeepAlive` 제거, 대화별 worker), `core/engine/cache_refresh.go`(끝 시각 인자, `CacheTTL` 시작 조건, run id로 snapshot basis 읽기, basis의 Refresh 시작 시각), `core/engine/stages.go`(`KeepAlive` 전달 제거), `core/engine/round_stages.go`(호출 인자), `core/engine/designer_stop.go`(수거 때 시작), `core/engine/designer.go`(다음 턴의 cancel·join, `PriorCache`), `core/engine/scheduler.go`(stop의 cancel·join, stopping 중 시작 금지).
   - DESIGN: §20.3에 대화방 캐시 유지 문단(언제·무엇을·왜·끝), §4.3-2·§7.2에 캐시 유지 시작 기준이 마지막 응답의 `CacheTTL`이라는 문장과 그 이유(TTL이 있는 캐시만 만료되며 송신 한 곳이 TTL을 정한다)·KA 기여의 두 조건(TTL `5m`, 마지막 성공 Refresh 뒤 5분 안), §11.1 예시·§11.3에 `cache.chat_minutes`, §11.6·§15에 대화방 worker의 적용 시점과 종료·교체 규칙.
   - 완료 조건 테스트:
     1. `go test ./core/engine -run '^TestDesignConversation$' -count=1` exit 0. 행 `DesignerChatCacheKeep`을 더한다. 가짜 시계에서 Claude(응답 `CacheTTL` `5m`) 대화방 턴이 정상 답으로 끝나면 다음이 성립한다. 마지막 본 요청 시작 + 4분 30초·9분에 그 run events에 마지막 본 요청과 같은 Refresh 요청과 `ka_reads` 응답이 있고 run 사용량이 더해진다. run 종료 + 10분 뒤에는 없다. `cache.chat_minutes=20`이면 18분 Refresh가 있고 종료 + 20분 뒤에는 없다. 마지막 본 요청 시작 뒤 6분에 수거된 턴은 수거 직후 첫 Refresh가 있다. 다음 턴이 시작되면 그 문맥을 정하기 전에 worker가 끝나고, 다른 대화의 worker는 남는다. 응답 `CacheTTL`이 빈 provider이거나 턴이 실패·정지·steered·compact이면 없다. 마지막 본 요청 뒤 6분(마지막 Refresh 시작 뒤 1분 30초)에 이어받은 다음 턴의 첫 응답에는 `ka_kept_tokens`가 있다. 엔진 `Run` 종료가 열린 worker를 합류한 뒤 끝나고, 종료 중 완료된 대화방 job은 worker를 만들지 않으며, worker가 있어도 `readWorkersActive`는 거짓이다.
     2. `go test ./core/agent -run '^TestAgentLoop$' -count=1` exit 0. 구현자 도구 대기 캐시 유지는 마지막 응답 `CacheTTL`이 있으면 시작하고 비었으면 시작하지 않는다. 직전 본 요청 0분, 성공한 Refresh 4분 30초, 같은 target의 다음 본 요청 6분이 캐시를 읽으면 TTL `5m` 응답에 `ka_kept_tokens`가 있다. 다음 본 요청이 10분(마지막 Refresh 시작 뒤 5분 30초)이거나 응답 TTL이 비었으면 없다.
     3. `go test ./core/engine -run '^TestTaskAttempt$' -count=1` exit 0. round 사이 캐시 유지는 마지막 응답 `CacheTTL`이 있을 때만 시작한다.
     4. `go test ./core/config -run '^TestConfigParsing$' -count=1` exit 0. `cache.chat_minutes`가 없으면 10이고, 1–60 정수를 읽으며, 0·61·소수·문자열은 로드 오류다.
     5. `go test ./cmd/theora -run '^TestSettingsReload$' -count=1` exit 0(바뀐 `chat_minutes`가 다음 캐시 유지부터 쓰인다).
     6. `go test ./core/policy -count=1` exit 0.
   - TESTS.md: DesignConversation 줄에 "정상 답으로 끝난 대화방 턴은 응답에 캐시 TTL이 있으면 run 종료 뒤 설정 분까지 마지막 본 요청을 다시 읽고 다음 턴 문맥 결정·엔진 종료 전에 합류하며 이어받은 다음 턴은 그 상태로 판정한다"를, AgentLoop·TaskAttempt 줄의 캐시 유지 시작 조건을 "현재 설정에서 켜진 provider"에서 "마지막 응답에 캐시 TTL이 있음"으로,  ka_kept_tokens 조건에 TTL `5m`과 Refresh 뒤 5분을, ConfigParsing·SettingsReload 줄에 `cache.chat_minutes`를 더한다.
   - 전체 검사는 gate가 한다.
   - 변경 허용 경로: `core/config/config.go`, `cmd/theora/run.go`, `cmd/theora/settings_reload.go`, `core/agent/types.go`, `core/agent/cache_refresh.go`, `core/engine/types.go`, `core/engine/cache_refresh.go`, `core/engine/stages.go`, `core/engine/round_stages.go`, `core/engine/designer_stop.go`, `core/engine/designer.go`, `core/engine/scheduler.go`, `docs/core/design/20-design-chat.md`, `docs/core/design/04-execution.md`, `docs/core/design/07-agent.md`, `docs/core/design/11-config.md`, `docs/core/design/15-engine.md`, `docs/core/TESTS.md`, `core/agent/contract_agent_loop_test.go`, `core/agent/loop.go`, `core/engine/rebuild.go`, `core/engine/designer_continue.go`, `core/engine/contract_chat_cache_test.go`, `core/engine/contracts_test.go`, `core/engine/contract_cache_refresh_test.go`, `core/config/contracts_test.go`, `cmd/theora/contracts_test.go`, `cmd/theora/account_switch.go`, `cmd/theora/compare.go`, `core/policy/tests_test.go`.

4. **`work-cache-keep` — 구현 작업이 끝날 때까지 캐시를 잇고 유지 비용이 다시 쓰기에 닿으면 멈춘다** (~220, deps `chat-cache-keep`)
   - 읽을 DESIGN: §4.3-2 round 캐시 유지, §4.3-7 done과 attempt 실패, §4.7 사람 대기와 답, §7.2 도구 대기 캐시 유지, §8.2 Request.Refresh, §15 엔진 종료·교체 대기, §18.9 효과 계산의 단가 표.
   - 바꿀 것: `core/codex/cache_rates.go`(새 파일: `CacheRates(provider, model)` 표, 콘솔 효과의 단가 표를 옮김), `core/codex/client.go`(`Request.Refresh`는 어떤 재전송도 없음), `core/agent/cache_refresh.go`(도구 대기 worker의 비용 예산), `core/engine/cache_refresh.go`(Task worker, 저장 상태로 유지·시작 조건 계산, 캐시 원본 = 가장 최근 본 요청, events의 요청·응답 쌍으로 비용 누계(응답 없는 요청은 최대 비용)와 실패 뒤 멈춤, `cacheRefreshWindow` 제거, 대화방 worker의 비용 예산), `core/engine/round_stages.go`(round worker 제거), `core/engine/scheduler.go`(collectCompleted 뒤 Task worker 맞추기, 실행 선택·정지 반영, stop의 cancel·join, stopping 중 시작 금지), `core/engine/attempt.go`(implement 종료 저장 뒤 `Wake`), `core/engine/stages.go`(`implement`가 새 run을 연 직후 Task worker cancel·join), `core/engine/types.go`(Task별 worker), `cmd/theora/console_cache.go`(효과 계산이 `codex.CacheRates`를 씀).
   - DESIGN: §4.3-2에 run 밖 대기의 캐시 유지는 Task worker 하나가 저장 상태로 맞춰 시작·합류하며 시간 상한 없이 비용 예산까지라는 문장과 이유(작업 하나를 끝까지 잇고, 아무리 길어도 Refresh 비용이 다시 쓰기 추가 비용의 두 배를 넘지 않는다), §4.7에 사람 대기도 같은 worker 범위라는 문장, §7.2에 도구 대기의 비용 상한, §15에 사람 대기 worker의 종료·교체 규칙, §18.9에 단가 표의 위치, §20.3 대화방 캐시 유지의 끝을 `cache.chat_minutes`와 비용 예산 중 먼저 닿는 쪽으로, §8.2에 Refresh는 Client 재시도가 없다는 문장과 이유(비용을 기록하지 않은 전송을 만든다).
   - 완료 조건 테스트:
     1. `go test ./core/engine -run '^TestTaskAttempt$' -count=1` exit 0. 가짜 시계에서 Claude Opus(r 0.05·w 1.25) implement 뒤 gate가 90분 걸리면 그동안 4분 30초마다 Refresh가 이어지고, 모두 적중하면 정확히 24번 보낸 뒤 멈추며 `cost cap` WARN이 남는다. Haiku(r 0.1·w 1.25)는 11번이다. 첫 Refresh가 만료 뒤 다시 쓰기(write = Input)로 기록되면 그 한 번으로 예산에 닿아 더 보내지 않는다. 테스트는 엔진을 깨우는 외부 신호 없이 `Engine.Run`으로 돌려, implement가 끝나고 긴 gate가 시작되면 worker가 시작되는지 본다. 사용자가 Task를 멈추면(paused) 다음 tick에 합류하고, 다른 wake가 와도 다시 시작하지 않는다. capturedHead가 있어 모델 호출 없이 끝나는 implement 뒤에도 이전 본 요청을 원본으로 같은 누계로 이어 가고, 긴 gate 뒤 수정 round의 `PriorCache`도 그 원본이다. Refresh 요청 event만 기록하고 응답 전에 엔진이 멈추면, 재기동 뒤 그 요청이 최대 비용으로 세져 예산이 남지 않으면 다시 보내지 않는다. Refresh가 provider 오류로 끝나거나, 사용량이 기록된 `failed` 응답(cached = Input)으로 끝나면 예산이 남아도 그 뒤 wake 열 번·재기동에 추가 Refresh가 없다. 도구 대기 worker의 Refresh가 실패한 run이 끝난 뒤 Task worker도 같은 원본에 보내지 않는다. 새 본 요청 뒤에는 다시 시작한다. provider 응답을 채널로 붙잡아 둔 동안 다른 Task 완료로 wake를 다섯 번 보내도, 진행 중 Refresh는 취소되거나 두 번 보내지지 않고, 응답이 오면 유지가 계속된다. review 지적으로 다음 round가 시작되면 새 implement run을 연 직후 worker가 합류하고, 그 뒤 tick이 옛 run의 worker를 다시 시작하지 않는다. 병합 tree gate가 실패해 수정 round로 돌아오는 동안에도 Refresh가 이어진다. 비용 누계는 엔진 재기동 뒤에도 events로 이어진다. 표에 없는 모델의 TTL 응답은 r 0.1·w 1.25로 계산한다.
     2. `go test ./core/engine -run '^TestAnswerContinuation$' -count=1` exit 0. 구현자 `ask_user` 뒤 Maestro가 다음 tick에 사람에게 넘겨도 마지막 implement run에 4분 30초마다 Refresh가 이어진다. 30분 뒤 답이 오면 새 implement run을 연 직후 worker가 합류하고, 이어진 첫 본 응답에 `ka_kept_tokens`가 있다. line 승인(`grantedLinesEntry`)으로 다시 들어가도 같다. 답이 오지 않으면 비용 예산에서 멈추고, Task를 닫거나 엔진이 멈춰도 다음 tick에 끝난다. 응답 `CacheTTL`이 빈 provider에는 worker가 없다. worker가 있어도 `readWorkersActive`는 거짓이다.
     3. `go test ./core/engine -run '^TestDesignConversation$' -count=1` exit 0. Claude Haiku(r 0.1·w 1.25) 대화방에서 `cache.chat_minutes=60`이어도 대화방 worker가 비용 예산에서 먼저 멈춘다(모두 적중이면 정확히 11번).
     4. `go test ./core/agent -run '^TestAgentLoop$' -count=1` exit 0. 도구 대기 worker도 같은 비용 예산(기록된 Refresh 요청·응답의 누계, 응답 없는 요청은 최대 비용)에서 멈추고 note를 남긴다.
     5. `go test ./core/codex -run '^TestProviderRetry$' -count=1` exit 0. 입력 사용량을 보낸 뒤 스트림이 끊기면 본 요청은 지금처럼 다시 보내고, `Refresh` 요청은 한 번만 보내고 오류를 돌려준다.
     6. `go test ./cmd/theora -run '^TestConsoleSettings$' -count=1` exit 0(효과 계산 값이 그대로다).
     7. `go test ./core/policy -count=1` exit 0.
   - TESTS.md: ProviderRetry 줄에 Refresh는 재시도하지 않는다를, DesignConversation 줄의 대화방 캐시 유지 끝을 설정 분과 비용 예산 중 먼저 닿는 쪽으로, TaskAttempt 줄의 round 사이 60분 상한을 Task worker와 비용 예산으로, AnswerContinuation 줄에 사람 대기 캐시 유지를, AgentLoop 줄에 도구 대기의 비용 상한을 쓴다.
   - 전체 검사는 gate가 한다.
   - 변경 허용 경로: `core/codex/cache_rates.go`, `core/codex/client.go`, `core/agent/cache_refresh.go`, `core/engine/cache_refresh.go`, `core/engine/round_stages.go`, `core/engine/scheduler.go`, `core/engine/stages.go`, `core/engine/attempt.go`, `core/engine/types.go`, `cmd/theora/console_cache.go`, `docs/core/design/04-execution.md`, `docs/core/design/07-agent.md`, `docs/core/design/08-providers.md`, `docs/core/design/15-engine.md`, `docs/core/design/18-console.md`, `docs/core/design/20-design-chat.md`, `docs/core/TESTS.md`, `core/codex/contract_cache_rates_test.go`, `core/codex/contract_provider_retry_test.go`, `core/agent/contract_agent_loop_test.go`, `core/engine/contract_cache_refresh_test.go`, `core/engine/contract_answer_cache_test.go`, `core/engine/contract_chat_cache_test.go`, `core/engine/contracts_test.go`, `core/engine/rebuild.go`, `core/engine/answer.go`, `core/engine/execution.go`, `core/engine/wake.go`, `core/engine/conflict_entry.go`, `core/engine/designer_continue.go`, `core/engine/designer.go`, `core/engine/line_budget.go`, `core/engine/maestro.go`, `cmd/theora/contracts_test.go`, `core/policy/tests_test.go`.

5. **`chat-ka-settings` — 캐시 카드에서 토글을 없애고 Claude 대화방 KA 시간을 한 문장으로 보인다** (~200, deps `work-cache-keep`)
   - 읽을 DESIGN: §11.3·§11.6, §18.9 자동 저장과 프롬프트 캐시 카드, §18.11 `/settings/cache`·`/api/settings`·`/api/settings/cache` 행, §20.1 언어.
   - 바꿀 것: `core/config/config.go`·`core/config/limits.go`(`cache.keep_alive`·`SaveKeepAlive` 제거, `SaveChatMinutes`), `cmd/theora/account_switch.go`·`cmd/theora/settings_reload.go`·`cmd/theora/compare.go`·`cmd/theora/run.go`·`cmd/theora/engine_host.go`(남은 keep_alive 경로 제거: `setKeepAlive`·`keepAlive`·`withKeepAlive`와 그 호출), `cmd/theora/console_write.go`(`/settings/cache`의 `chat_minutes`), `cmd/theora/console_settings.go`(`cache` 응답), `cmd/theora/console_cache.go`(효과 대상을 Claude로), `cmd/theora/console/console.js.d/56-settings-save.js`(토글 저장 제거, `chat_minutes` 초안·전송·응답 반영·409), `cmd/theora/console/console.js.d/34-settings.js`(`applySettingsDrafts`), `cmd/theora/console/views.js.d/42-cache.js`(토글 제거, 안내 한 문장과 그 안의 분 입력), `core/lang/*/board.json`.
   - DESIGN: §18.9 프롬프트 캐시 카드 문단(토글 없음과 그 이유: 캐시 유지는 하네스의 고정 규칙이다, 안내 한 문장과 분 입력, 효과는 Claude에만), §18.11 세 행, §11.3에서 `cache.keep_alive` 제거와 `SaveChatMinutes`.
   - 완료 조건 테스트:
     1. `go test ./cmd/theora -run '^TestConsoleSettings$' -count=1` exit 0. `console_account_cache_test.mjs`가 다음을 단언한다. provider 머리에 전원 토글이 없다. 카드 안내는 `Claude 대화방은 5분 캐시와 답 뒤 [N]분의 KA를 사용합니다.` 한 문장이고, `[N]`은 접근 이름 `대화 캐시 유지 시간`인 숫자 입력으로 기본 10이며, 바꾸면 `/settings/cache`로 `{chat_minutes}`만 자동 저장된다. 저장된 12분은 그대로 보이고, 늦게 온 저장 응답은 그 뒤 편집을 덮지 않으며, 분을 바꾼 뒤 설정을 다시 읽어도 초안이 남는다. Codex 행의 효과는 `—`다. 통계 읽기 실패 뒤에도 문장과 분 입력이 남는다. provider별 캐시 방식 문장은 없다. 같은 테스트의 행 `ConsoleCacheSettings`는 `/settings/cache`가 `{chat_minutes}`만 받아 그 키만 바꾸고 다른 아는 키 원문을 보존하며, `keep_alive` 키·빈 본문·0·61·소수는 400이고 파일을 바꾸지 않음을 확인한다.
     2. `go test ./core/config -run '^TestConfigWrites$' -count=1` exit 0(`SaveChatMinutes`, 옛 `cache.keep_alive` 키가 있는 파일은 로드에서 버려진다).
     3. `go test ./core/policy -count=1` exit 0.
   - TESTS.md: ConsoleSettings 줄에서 provider별 Keep Alive 토글·`keep_alive` 저장을 지우고 안내 한 문장과 분 입력·Claude만의 효과와 `/settings/cache`의 `chat_minutes`를, ConfigWrites 줄에 `SaveChatMinutes`와 `cache.keep_alive` 제거를 쓴다.
   - 전체 검사는 gate가 한다.
   - 변경 허용 경로: `core/config/config.go`, `core/config/limits.go`, `cmd/theora/account_switch.go`, `cmd/theora/settings_reload.go`, `cmd/theora/compare.go`, `cmd/theora/run.go`, `cmd/theora/engine_host.go`, `cmd/theora/console_write.go`, `cmd/theora/console_settings.go`, `cmd/theora/console_cache.go`, `cmd/theora/console/console.js.d/56-settings-save.js`, `cmd/theora/console/console.js.d/34-settings.js`, `cmd/theora/console/views.js.d/42-cache.js`, `core/lang/en/board.json`, `core/lang/ja/board.json`, `core/lang/zh-Hans/board.json`, `core/lang/zh-Hant/board.json`, `docs/core/design/18-console.md`, `docs/core/design/11-config.md`, `docs/core/TESTS.md`, `core/config/contracts_test.go`, `core/config/settings_contract_test.go`, `core/config/files_contract_test.go`, `cmd/theora/install_home_contract_test.go`, `cmd/theora/console_route_settings_test.mjs`, `cmd/theora/console_route_focus_test.mjs`, `cmd/theora/console_account_cache_test.mjs`, `cmd/theora/console_account_setup.mjs`, `cmd/theora/console_write_contract_test.go`, `cmd/theora/contracts_test.go`, `core/lang/language_test.go`, `core/policy/tests_test.go`.
