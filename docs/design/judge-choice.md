# 판정을 Jev·로컬 서버·채팅 모델 중에서 고른다 (judge-choice)

판정(교훈·관련 파일·메모리 선택, 비서 행동 검토·주입 탐지, 화면 판정 검사)이 TypeSafe Jev 키에만 기대지 않게 한다. 설정 화면에서 방식 하나를 고른다: Jev(TypeSafe 키), 로컬 서버(Jev 호환 주소, 예: Unsloth로 띄운 Laya), 채팅 모델(이미 연결한 계정의 모델, 예: codex `gpt-6-luna`, coral DeepSeek), 사용 안 함. 비서 행동 검토·주입 탐지(승인 경계)와 화면 판정 검사(이미지)는 Jev에서만 판정하고, 다른 방식에서는 지금의 판정 없음 동작을 유지한다. 판정이 없거나 일부 기능에 쓰이지 않으면 판정 카드가 "어떤 기능이 어떻게 바뀌는지"를 보인다.

## 0. 결과

사용자 결정(2026-10-26, 운영 세션): "jev 대신 로컬 laya 같은걸 대신 사용할 수 있게 하고, 그것도 안쓴다면 '이런 기능이 있지만 사용할 수 없게 된다.' 하고 안내해주는게 좋겠어. 아니면 아주 저렴한 luna 나 딥시크로 같은 일을 할 수 있게 설정할 수 있게 하는것도 좋겠고."

지금의 동작(코드 확인, origin/main `dfb56e1f`):

- 설정 `judge`는 `provider`가 `typesafe`만 허용되고(`validateJudge`), 선택 `url`이 같은 System One 프로토콜을 받는 다른 서버를 가리킨다. `url`이 있으면 `typesafe-auth.json`의 TypeSafe 키를 그 주소로 Bearer 전송한다(`liveJudge.client`). 콘솔에는 키 입력(TypeSafe `/v1/models`로 검증 후 저장)·삭제·켜기 토글만 있고 `url`·model을 바꾸는 자리가 없다.
- 판정 설정의 출처가 둘이다: 호출은 엔진 호스트가 첫 설정으로 한 번 만든 `liveJudge`(`engine_host.loadSettings`), 상한·기록 모델명·입력 기록은 프로젝트 조립 때 고정한 `Deps.JudgeSettings`(`assembleProjectDeps` → `judgeAdmit`·`judgeRecord`·`judgeCallInput`). 설정 변경은 `settings_reload.go`가 WARN 후 이전 값을 유지한다(재시작 필요). 401 정지는 `liveJudge.Revision`(TypeSafe 키 해시)으로 식별한다.
- 기존 기록(2026-10-26 확인): 등록된 두 프로젝트 DB의 `judge_usage.model`은 `jev-preview`·`jev-latest`뿐이다(igor-theora 2,681행, board-game 326행). 지금까지 판정은 TypeSafe에서만 돌았다.
- 비용은 `config.Judge.Cost`가 단가 미지정이면 Jev 단가를 쓰며, 소비자는 엔진 월 상한(`judgeAdmit` 경로), 콘솔 판정 행(`judgeView`), 콘솔 사용량(`consoleUsage`), CLI 사용량 출력(`output.go`)이다. 사용량 행은 `judge_usage(model, …)`에 남고 provider 칸은 없다. 표시 이름은 고정 "Jev (TypeSafe)"다.
- `codex.Judge.NoulsImages`는 질문을 40개씩 나눠 최대 4개를 동시에 보내고, 답은 `*float64`로 받아 빠짐·null·범위 밖을 오류로 본다(`noulBatch`). 관련 파일은 질문을 최대 600개 만든다.
- 비활성(꺼짐·키 없음)이면 `ErrJudgeOff`로 fail-open한다. 소비자별 동작: 교훈은 점수 없이 고정 길이까지 자주 나온 유형 순(`readRoleLessons` fallback), 관련 파일은 후보가 20개를 넘으면 현재 지적 파일 우선 후 경로순 최대 5개(`relevantPaths`), 메모리는 새 대화 턴에 색인만 넣고 주제 본문을 넣지 않음(`pickMemory`), 비서 행동은 규칙이 `review`로 정한 행동만 자동 허용 대신 사용자 승인 요청(`assistantPermit`·`assistantJudge`, 명시 allow·ask·deny 규칙은 그대로), 비서 주입 탐지는 패턴 검사만, `theora uicheck`는 SKIPPED(exit 0).
- 채팅 provider wire: codex·xai·coral은 Responses, hive는 Chat Completions, claude는 Messages encoder이며 모두 `codex.Request.OutputSchema`와 `Item.Images`를 직렬화한다(압축 checkpoint·설계 대화 이미지가 사용). Claude 구조화 출력은 숫자 `minimum`·`maximum`을 지원하지 않는다.
- Laya(Convai, Apache 2.0, ModernBERT-large 421M)는 Unsloth나 모델 카드의 서버로 Jev 호환 API를 띄울 수 있고 입력 한도는 판에 따라 512~1,024 토큰이며 넘으면 잘린다. 텍스트 판정 모델이라 이미지를 보지 않으며 Jev 호환 서버는 모르는 필드를 무시한다(모델 카드). `theora uicheck`는 화면을 `assets`로 보내고 돌아온 점수로 결과를 만든다(`ask`·`judgeRun`). 비서 행동 검토는 사용자 요청 뒤에 행동 자료를 붙이므로(`reviewAssistant`) 잘리면 행동이 빠진 채 점수가 나온다.

결과(착륙 뒤 참이어야 하는 것):

1. `judge.provider`는 `typesafe` 또는 `config.Providers`의 채팅 provider다. 채팅 provider면 `model`이 필수이고 `url`은 쓰지 않는다. `typesafe`+`url`(로컬 서버)이면 TypeSafe 키를 보내지 않는다(키는 TypeSafe 주소에만 간다). 로컬 서버의 키는 이 Goal에서 다루지 않는다(키 없는 로컬 서버).
2. 판정 요청은 한 갈래다: `codex.Judge`의 40개 분할·동시 4개·사용량 합산·답 검사(빠짐·null·숫자 아님·0~1 밖은 오류)를 그대로 쓰고, 묶음 하나를 보내는 방법만 방식에 따라 다르다. 채팅 방식의 묶음 하나는 `fileProvider.Complete`(역할과 같은 계정 선택·사용량 관측)로 요청 한 번이다: 고정 판정 지시문, 사용자 항목 하나(state와 그 묶음의 질문 JSON, 이미지가 있으면 `Item.Images`), 질문 id마다 `{"type":"number"}`인 필수 속성과 `additionalProperties:false`의 `OutputSchema`(범위는 응답 검사가 맡는다). 판정 요청은 "본 대화가 아닌 요청"이다(§8의 Refresh와 같은 분류): 계정 선택은 `fileProvider`의 지금 상태를 읽어 rejected·소진·사용량 막힘 계정을 피하고, 응답의 quota 관측은 저장하지만, 계정 상태(rejected·exhausted·active)와 cache key·전환 기록은 쓰지 않으며 Task admission의 인증 멈춤(`observedProvider`)도 거치지 않는다. 그래서 판정 요청의 400·401·실패가 같은 계정의 역할 요청이나 Task 실행을 막지 않는다. `jev-latest` 재시도는 `typesafe`에만 있다.
3. 판정 설정의 출처는 하나다: 엔진은 판정 호출마다 `Judge`에서 현재 설정 snapshot을 받아 admission(상한·정지 확인)·요청·기록(모델명·입력 기록)에 같은 snapshot을 쓴다. `Deps.JudgeSettings`와 judge 재시작 WARN을 없애며, 설정 변경은 다음 판정 호출부터 적용된다. 진행 중인 호출은 시작 때의 snapshot으로 끝난다. 401 정지의 식별자(`Revision`)는 방식·provider·model·url과 쓰인 키를 함께 해시하므로 설정을 바꾸면 정지가 새 설정을 막지 않는다.
4. Jev 전용 목적: `assistant_review`·`assistant_detect`(승인 경계)와 `uicheck`(이미지 판정)는 방식이 `typesafe`이고 `url`이 없을 때만 판정을 부른다. 그 밖의 방식에서는 지금의 판정 없음과 같다(검토 → 사용자 승인 요청, 탐지 → 패턴, uicheck → SKIPPED와 이유 "판정 방식이 화면 판정을 하지 않음", exit 0). 이 조건은 `liveJudge`가 판정할 수 있는 목적을 답하는 한 곳에 두고 세 소비자가 묻는다. 그래서 채팅 경로는 이미지를 보내지 않는다. 나머지 목적(교훈·관련 파일·메모리)은 고른 방식으로 판정한다.
5. 사용량·비용: 새 판정 행의 model은 출처를 앞에 붙여 기록한다: Jev는 `typesafe:<model>`, 로컬 서버는 `local:<model>`, 채팅은 `<provider>:<model>`. 출처 없는 옛 행은 TypeSafe 행이다(위 기록 확인; 이 해석은 행을 읽는 함수 하나에 둔다). 달러 비용은 TypeSafe 행만으로 계산하고(`Cost`의 모든 소비자: `judgeView`, `consoleUsage`, CLI 출력), 로컬·채팅 행은 요청·토큰만 보이며 비용 칸을 비운다. 월 상한은 현재 방식이 Jev(`typesafe`, url 없음)일 때만 TypeSafe 행의 월 합계로 판정한다. 그래서 Jev 상한에 닿은 뒤 다른 방식으로 바꾸면 그 방식은 막히지 않는다. 판정 행의 이름은 현재 방식(`Jev (TypeSafe)`·`로컬 서버 <model>`·`<provider> <model>`)을 보인다.
6. 계정 탭의 판정 카드에서 방식을 고른다: Jev(키 입력, 지금 그대로) / 로컬 서버(주소와 model 이름, 예: `http://127.0.0.1:<port>/v1/systemone`) / 채팅 모델(연결된 계정의 모델 후보 중 하나) / 사용 안 함(기존 `judge.json` 토글). 방식 저장은 홈 `theora.json`의 `judge`에 `provider`·`model`·`url`만 부분 갱신하고(기존 `usd_per_million_input`·`monthly_usd_cap`은 유지), 설정 화면의 revision이 다르면 409로 거부한다. 사용 안 함은 기존 `/judge/enabled`이며 저장된 방식은 그대로 남아 다시 켜면 그 방식이다. 카드는 현재 상태(사용 중·꺼짐·키 없음·계정 없음)를 보이며, 판정을 쓰지 않는 기능이 있으면 그 기능과 바뀐 동작을 목록으로 보인다: 사용 안 함·준비 안 됨이면 위 여섯 줄 전부, 로컬 서버·채팅 모델이면 Jev 전용 세 줄(비서 행동 검토·주입 탐지·화면 판정 검사)이다. 목록은 결과 4의 같은 질문으로 정한다. 로컬 서버를 고르면 "입력이 길면 서버가 자를 수 있음(Laya 512~1,024 토큰)"을 한 줄로 알린다. 목록 문구는 `core/lang` 표 한 곳에 둔다.

확인(운영자, 착륙 뒤):

- 판정 카드에서 채팅 모델 `codex:gpt-6-luna`를 저장 → 엔진 재시작 없이 다음 Task prepare의 `lessons_given` note가 `ranked`(또는 `below_threshold`)이고 `judge_usage`에 `codex:gpt-6-luna` 행이 생기며 비용 칸이 비어 있다. coral DeepSeek로 바꿔도 같다. 이 상태에서 설계 대화의 비서가 `review` 규칙 행동을 하면 승인 카드가 뜬다.
- 사용 안 함 → 카드에 여섯 줄 목록이 보이고, 다음 prepare note가 `judge_off`다. 다시 켜면 직전 방식이다.
- 로컬 Laya 서버(Unsloth)를 띄울 수 있으면 주소를 넣어 교훈 선택 note를 확인한다. 띄울 수 없으면 이 줄은 건너뛰었다고 적는다.

## 1. 부족한 것

1-1. 판정이 System One HTTP 한 가지로만 묶음을 보낸다. 채팅 모델로 같은 분할·검사를 거쳐 점수를 받는 길이 없다.
1-2. 판정 설정의 출처가 둘(`liveJudge` 첫 설정, `Deps.JudgeSettings`)이라 변경이 재시작을 요구하고, 401 정지 식별이 키만 본다.
1-3. 로컬 주소로 TypeSafe 키가 간다.
1-4. 비용 계산이 판정 방식과 무관하게 모든 행에 Jev 단가를 쓰고, 표시 이름이 고정이다.
1-5. 승인 경계 두 목적과 이미지 판정이 판정 방식과 무관하게 같은 판정을 쓴다. 판정 행에 출처가 없어 비용·상한이 방식을 가르지 못한다.
1-6. 콘솔에서 방식·주소·모델을 고를 수 없고, 판정을 쓰지 않는 기능을 알려 주지 않는다.

## 2. 변경

### 2.1 `judge-chat`

- `core/codex/judge.go`: `Judge`에 묶음 하나를 보내는 함수 필드(`Batch`)를 둔다. 비면 지금의 System One 요청이다. 답 검사(`*float64`로 빠짐·null·범위)는 두 경로가 함께 쓰는 함수 하나로 뺀다.
- `core/config/judge.go`: `validateJudge`가 채팅 provider를 받는다(`url` 금지, `model` 필수). TypeSafe 여부를 행 model로 가르는 함수 하나를 두고, `Cost`·`Capped`는 TypeSafe 행 합계만 받는다.
- `core/store/judge_usage.go`: 합계(`JudgeTotals`)에 TypeSafe 행 합계를 함께 돌려준다(Goal별 합계도 같다).
- `cmd/theora/judge.go`: `liveJudge`는 현재 설정을 읽는 함수와 `fileProvider`를 갖고, `client()`가 방식별 `codex.Judge`(채팅이면 `Batch`에 `fileProvider.Complete` 요청)와 설정 snapshot을 함께 돌려준다. 활성 판정: 토글 on이고, `typesafe`면 키(url 없을 때) 또는 url, 채팅이면 그 provider에 쓸 수 있는 계정이 있음. `Revision`은 결과 3의 식별자다. url이 있으면 키를 싣지 않는다.
- `core/engine`: `Judge` 인터페이스가 설정 snapshot을 주고(`types.go`), `judgeAdmit`이 snapshot을 받아 `judgeRecord`·`judgeCallInput`까지 넘긴다(`judge_usage.go`, `judge_input.go`). `Deps.JudgeSettings`를 지운다(`cmd/theora/run.go`). `assistantJudgeCall`(`assistant_ask.go`)과 `uicheck`는 결과 4의 질문(`liveJudge`가 그 목적을 판정하는가)이 아니면 판정을 부르지 않는다(`ErrJudgeOff`·SKIPPED).
- `cmd/theora/account_switch.go`: `fileProvider`에 판정 요청 경로 하나를 둔다(계정 선택은 `nextAccount` 읽기, quota는 `saveQuota`, `accountResult`의 상태 쓰기·cache key·전환 기록은 하지 않음). DESIGN §8의 Refresh 단락 옆에 같은 분류로 적는다.
- `cmd/theora/engine_host.go`·`settings_reload.go`·`uicheck.go`: judge를 한 번 만들고 설정 함수로 읽으며 재시작 WARN을 지운다.
- 기록·비용: `judgeRecord`가 출처 붙은 model을 쓴다. 비용 소비자 `cmd/theora/judge_usage.go`(`judgeView`, 이름), `cmd/theora/console_api.go`(`consoleUsage`), `cmd/theora/output.go`(CLI)와 엔진 상한(`judgeAdmit`)이 결과 5를 따른다.
- 문서: DESIGN §8(판정 요청 분류), §15.5(judge 변경 재시작 문장), §13.4(사용자 지정 url도 주입 판별 원문을 받는다는 문장 → Jev 전용), §14.2(uicheck: Jev 전용 목적이 아니면 판정·보정 모두 요청 없이 SKIPPED와 이유), §11 judge, §12.9를 고친다.

### 2.2 `judge-card`

- `core/config`: 판정 방식 부분 저장 함수(`SaveJudge`)를 다른 홈 설정 writer와 같은 잠금·revision 규칙(`SaveShownModels`와 같은 방식)으로 둔다. `provider`·`model`·`url`만 바꾸고 다른 judge 필드는 유지한다.
- `cmd/theora/console_judge.go`: `/judge/settings` 쓰기 하나(`{mode: "jev"|"local"|"chat", url?, model?, provider?, revision}`)가 `SaveJudge`를 부른다. `jev`는 `{provider:"typesafe", model:"jev-preview"}`·url 제거, `local`은 `typesafe`+`url`+model, `chat`은 provider+model·url 제거다. 사용 안 함은 기존 `/judge/enabled`, 키는 기존 `/judge/key`(Jev 방식에서만 보임)다.
- `cmd/theora/console_settings.go`의 `judge` 행에 `mode`·`provider`·`model`·`url`·`ready`·`unused`(판정을 쓰지 않는 기능 id 목록, 결과 4의 질문으로 계산)를 싣는다. DESIGN §13.2의 설정 응답 범위 문장(키 유무·enabled·링크)을 이 필드로 넓힌다(키·비밀은 계속 싣지 않는다).
- `views.js.d/34-accounts.js` 판정 카드: 방식 선택과 방식별 입력, 상태, `unused` 목록, 로컬 서버 안내 줄. 채팅 모델 후보는 역할 탭이 쓰는 `/api/settings/models`에서 연결된 계정의 것만 보인다.

## 3. 하지 않는 것

- 승인 경계 두 목적과 화면 판정에 로컬 서버·채팅 모델을 쓰지 않는다. 승인 경계를 열려면 `judgeprobe`·`detectprobe`로 그 모델의 판정을 Jev와 비교한 뒤, 화면 판정은 이미지를 보는 모델로 별도 Goal에서 연다.
- Laya 입력 한도에 맞춰 state 길이를 줄이거나 방식별 길이를 두지 않는다. 교훈·관련 파일·메모리는 선택 품질에만 영향이 있다.
- 채팅 모델 점수의 보정(임계값 방식별 조정)을 하지 않는다. 문제가 보이면 그때 잰다.
- 판정을 여러 방식에 차례로 보내는 fallback 사슬을 두지 않는다(Jev의 `jev-latest` 한 번 재시도만 남는다).
- 로컬 서버 키, 채팅 판정의 달러 비용 추정, `judge_usage` 표 구조 변경은 하지 않는다.
- Laya 서버를 Theora가 설치·기동하지 않는다. 첫 설정 안내(inbox)에 판정을 넣지 않는다.

## 4. Task

`judge-card`는 `judge-chat`의 설정 snapshot·방식 값을 쓰므로 그 뒤다. first-run-setup Goal과는 `cmd/theora/engine_host.go`·`settings_reload.go`·`docs/core/design/11-config.md`·`core/lang/`·`docs/core/TESTS.md`를 함께 고치지만 서로 다른 항목이며 병합 충돌은 해당 Task의 round가 푼다. Task가 둘이라 등록 때 `goal-review` Task가 붙는다.

1. **`judge-chat` — 판정을 채팅 모델로도 보내고 설정 출처를 하나로 한다** (production 약 200줄). 읽기: 이 설계 §0~3, DESIGN §8 계정 선택, §11 judge, §12.9 Jev 판정, §13.4 주입 판별, §14.2 uicheck, §15.5 설정 재읽기, 비서 판정 절(§20). 코드: `core/codex/judge.go`의 `Judge`·`NoulsImages`·`noulBatch`, `core/config/judge.go`, `core/store/judge_usage.go`의 `JudgeTotals`, `cmd/theora/judge.go`, `cmd/theora/run.go`의 `assembleProjectDeps`·`selectedClient`, `cmd/theora/engine_host.go`의 `loadSettings`, `cmd/theora/settings_reload.go`, `cmd/theora/uicheck.go`, `cmd/theora/judge_usage.go`, `cmd/theora/console_api.go`의 `consoleUsage`, `cmd/theora/output.go`, `core/engine/types.go`, `core/engine/judge_usage.go`, `core/engine/judge_input.go`, `core/engine/assistant_ask.go`. 부족한 것: 1-1~1-5. 완료 조건: §0 결과 1~5가 반영되고, `TestJudgeRequests`에 `Batch` 경로의 40개 분할·답 검사(null·숫자 아님 → 오류) 사례가, `cmd/theora/judge_contract_test.go`(`TestJudgeSettings`)에 채팅 방식(가짜 provider가 받은 요청의 schema 필수 id·`number` 형, 계정 없음 → `ErrJudgeOff`)·로컬 url에 키 미전송 사례가, `TestSettingsReload`(cmd/theora)에 judge 변경이 재시작 없이 다음 호출의 요청·기록 모델에 쓰이는 사례가, `TestJudgeAdmission`에 Jev 401 정지 뒤 채팅으로 바꾸면 판정이 다시 도는 사례, Jev 월 상한 도달 뒤 채팅으로 바꾸면 판정이 도는 사례, 로컬 서버 행에 비용이 붙지 않는 사례, 채팅 방식에서 `assistant_review`·`assistant_detect`가 `ErrJudgeOff`(검토는 승인 요청으로 이어짐) 사례가, `TestJudgeUsage`에 출처 붙은 행과 옛 행의 TypeSafe 합계 사례가, `TestAccountSelection`에 판정 요청이 400·401을 받은 뒤 같은 계정의 역할 요청이 그 계정을 쓰고, 판정 응답의 quota 관측은 저장되는 사례가, uicheck 검사(`cmd/theora/uicheck_contract_test.go`)에 채팅·로컬 방식에서 판정 요청 없이 SKIPPED 사례가 있다. 리뷰 전 필수 검사: `go test ./core/codex -run '^TestJudgeRequests$' -count=1`, `go test ./core/config -run '^TestConfigParsing$' -count=1`, `go test ./core/store -run '^TestJudgeUsage$' -count=1`, `go test ./core/engine -run '^TestJudgeAdmission$' -count=1`, `go test ./cmd/theora -run '^(TestJudgeSettings|TestSettingsReload|TestAccountSelection)$' -count=1`. 변경 허용 경로: `core/codex/judge.go`, `core/codex/contract_judge_requests_test.go`, `core/config/judge.go`, `core/config/contracts_test.go`, `core/config/unknown_contract_test.go`, `core/store/judge_usage.go`, `core/store/contract_judge_usage_test.go`, `cmd/theora/judge.go`, `cmd/theora/run.go`, `cmd/theora/account_switch.go`, `cmd/theora/account_switch_contract_test.go`, `cmd/theora/contracts_test.go`, `cmd/theora/engine_host.go`, `cmd/theora/settings_reload.go`, `cmd/theora/uicheck.go`, `cmd/theora/judge_usage.go`, `cmd/theora/console_api.go`, `cmd/theora/output.go`, `cmd/theora/judge_contract_test.go`, `cmd/theora/settings_reload_contract_test.go`, `cmd/theora/uicheck_contract_test.go`, `cmd/theora/language_log_contract_test.go`, `cmd/theora/run_contract_test.go`, `core/engine/types.go`, `core/engine/judge_usage.go`, `core/engine/judge_input.go`, `core/engine/assistant_ask.go`, `core/engine/contract_judge_usage_test.go`, `core/engine/contract_lessons_pick_test.go`, `core/engine/contract_assistant_test.go`, `core/engine/contracts_test.go`, `docs/core/design/08-providers.md`, `docs/core/design/11-config.md`, `docs/core/design/12-roles.md`, `docs/core/design/13-security.md`, `docs/core/design/14-checks.md`, `docs/core/design/15-engine.md`, `docs/core/design/20-design-chat.md`, `docs/core/TESTS.md`.
2. **`judge-card` — 판정 카드에서 방식을 고르고 판정을 쓰지 않는 기능을 보인다** (production 약 130줄). 선행: `judge-chat`. 읽기: 이 설계 §0~3, DESIGN §11.6 설정 저장, §12.9, §13.2 설정 응답의 비밀, §18 설정 계정 탭, UI 디자인 기준. 코드: `core/config/models.go`의 `SaveShownModels`, `core/config/roles.go`의 설정 writer, `cmd/theora/console_judge.go`, `cmd/theora/console_settings.go`, `cmd/theora/console_write.go`의 `/judge/` 분기, `cmd/theora/console/views.js.d/34-accounts.js`, `cmd/theora/console/console.js.d/34-settings.js`·`56-settings-save.js`. 부족한 것: 1-6. 완료 조건: §0 결과 6이 반영되고, `TestConfigParsing` 또는 core/config 저장 검사에 `SaveJudge`의 부분 갱신(단가·상한 유지)·revision 충돌 거부 사례가, `TestJudgeSettings`에 세 방식 저장·검증 오류(잘못된 url, 모르는 provider, 빈 model)·revision 409·응답에 키가 없음·사용 안 함 뒤 다시 켜면 직전 방식 사례가, 콘솔 계정 시나리오(`console_account_settings_test.mjs`)에 방식 전환·상태·`unused` 목록(여섯 줄/세 줄)·로컬 서버 안내 줄 사례가 있다. 리뷰 전 필수 검사: `go test ./core/config -run '^TestConfigParsing$' -count=1`, `go test ./cmd/theora -run '^(TestJudgeSettings|TestConsoleSettings)$' -count=1`. 변경 허용 경로: `core/config/judge.go`, `core/config/models.go`, `core/config/roles.go`, `core/config/contracts_test.go`, `cmd/theora/console_judge.go`, `cmd/theora/console_settings.go`, `cmd/theora/console_write.go`, `cmd/theora/console_judge_contract_test.go`, `cmd/theora/judge_contract_test.go`, `cmd/theora/console/views.js.d/34-accounts.js`, `cmd/theora/console/console.js.d/34-settings.js`, `cmd/theora/console/console.js.d/56-settings-save.js`, `cmd/theora/console/console.css.d/`, `cmd/theora/console_account_settings_test.mjs`, `cmd/theora/console_account_setup.mjs`, `cmd/theora/console_dom_fixture.mjs`, `core/lang/`, `docs/core/design/11-config.md`, `docs/core/design/13-security.md`, `docs/core/design/18-console.md`, `docs/core/TESTS.md`.
