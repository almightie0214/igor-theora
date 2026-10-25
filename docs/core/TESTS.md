# 테스트 계약 목록

## 규칙

계약은 한 문장으로 적을 수 있고 DESIGN 절 번호가 있는 외부 관찰 약속이다. 거부·충돌·사이클 같은 실패 입력의 약속도 계약이다. 오류 문구·필드 유무·내부 상태 전이 순서·같은 경로의 다른 입력 같은 구현 분기는 계약이 아니다.

패키지별로 `계약 이름 — 한 문장 — DESIGN §n`을 적고 `Test<계약 이름>` top-level 테스트 하나로 검사한다. 입력 변형은 그 테스트 안의 표 한 줄이다. 이 목록에 없는 테스트는 보호 대상이 아니며 그 삭제는 범위 위반이 아니다. 목록의 계약을 검사하는 테스트의 삭제·개명은 Task가 명시적으로 요구할 때만 허용한다.

DESIGN §3.3의 세 층(순수 로직 표 테스트, 가짜 Git·실행기·provider의 엔진·명령 계약, 지정 다섯 파일의 실제 실행 스모크)을 따른다. 테스트 필요 기준은 DESIGN §3.3, 이 목록과 최상위 Test 이름의 대응은 `TestContractList`가 검사한다. `os/exec` 허용 파일 목록은 `core/policy/tests_test.go`가 고정한다. 허용 목록은 기존 항목을 삭제하거나 같은 패키지의 지정 최종 파일로 교체만 하며 다섯 파일 밖으로 늘리지 않는다.

이 목록의 패키지별 계약 이름과 최상위 `Test<계약 이름>`은 1:1로 대응하며 `TestContractList`가 실제 저장소와 fixture에서 이를 검사한다. 같은 계약의 성공·거부·취소·재기동·경계 입력은 한 테스트의 표에 둔다. 여러 패키지에 비슷한 이름이 있어도 생산자 저장 계약, 소비자 동작 계약, 명령의 외부 응답은 서로 다른 경계다.

DESIGN은 `docs/core/DESIGN.md`가 연결하는 하위 시스템별 분할 문서다. 현행 규칙과 그 이유는 해당 장 본문을 따른다. Task의 직접 통합·전체 리뷰는 §4.3·§4.9, 절차 규칙 알림은 §7.8이 정한다. AGENTS.md의 하네스 우선·Task 범위·엔진 소유 병합·Goal review·step cap 없음·검증 원문 보고는 각각 아래 RoleInstructions, SubmitScope, TaskMerge, GoalReview, RunLimits, RoleFiles에 대응한다.

## core/agent

- RoleInstructions — 프로젝트의 명시적 하네스·역할 대체와 Theora 전용 규칙·엔진 tool 안내를 출처 경계대로 조립하고 designer에는 worktree 전용 공용 안내를 제외하고 cause에는 reviewer 계약 없이 자기 계약·하네스·공용 도구 안내만 붙이고 checker에는 하네스 없이 자기 계약과 코드 상수 tool 안내를 붙이며 읽을 수 없는 필수 계약으로 run을 시작하지 않는다. — DESIGN §7.7·§12
- RoleFiles — 저장소 역할 계약과 skill은 지정 길이·형식 및 역할별 권한·작업·검증 보고 규칙을 지키며 checker 계약은 착륙 뒤 항목 선정·증거 기반 pass/fail/manual·이전 실패 재확인·코드 수정 금지를 지키며 cause 계약은 fixed 원인 판정·읽기 전용·submit_cause 경계를 지키고 designer tools에는 Theora 콘솔 경로의 `theora://` 표기와 `theora project list`의 이름을 쓰는 `?project=<name>` 안내가 있다. — DESIGN §12·§20.9
- SkillLoading — 역할의 유효한 skill만 정해진 순서·개수로 제공하고 skill 호출은 안내를 읽을 뿐 권한을 늘리지 않는다. — DESIGN §7.7·§12
- Packet — 작업 packet은 Goal·Task·의존 결과·저장소·이전 시도·현재 round를 구분해 전달하며 이전 시도 지적을 현재 disposition 의무로 만들지 않는다. cause packet은 Goal·Task·허용 경로·판정 diff·범위 대조·직전 지적과 dispositions·fixed 번호·판정 질문만 싣는다. 범위 밖 파일은 `_test.go`·`_test.mjs`·`_test.js`를 test로, allowed 생산 파일과 같은 디렉터리를 same-dir로, 나머지를 other로 분류해 §3.5 근거와 대조한다. — DESIGN §7.7·§7.8·§3.5
- AgentLoop — 응답의 호출을 순서대로 실행하고 종료 tool 뒤 호출은 실행하거나 다음 대화에 넣지 않으며, 직전 본 응답(compaction delta 제외, engine이 넘긴 이전 run 상태 포함)이 판정 조건을 만족하면 모델·계정·앞부분·본 요청 간격으로 끊김과 이유(압축은 compaction) 또는 간격 구간 적중을 직전 Input과 함께 model_response에 남긴다. 모든 본 응답은 판정 여부와 무관하게 Cache.Add의 비용 합을 남기며 끊김에는 reinput을 더한다. implementer의 tool·delegate·Join 대기 시작 시 마지막 본 응답의 provider가 현재 설정에서 켜져 있으면 마지막 본 요청·실제 송신 값으로 주기적 Refresh와 ka_* 비용을 기록하고 사용량만 더하며, 성공 뒤 첫 본 응답도 직전 본 요청과 판정한다. 그 사이 5분 이상 지났고 같은 target·앞부분을 이은 캐시 적중만 ka_kept_tokens로 남기며 계정·접두 변경은 제외한다. 성공한 도구 Refresh 뒤 실제 압축을 거친 같은 target의 5분 이후 양수 캐시 읽기에도 기여가 없고 compaction 원인은 남는다. provider 오류는 note 뒤 worker를 끝내고 모든 호출 종료 경로에서 cancel·join하며, Refresh 요청·응답·오류 note의 저장 실패는 internal_error로 run을 끝낸다. — DESIGN §7.2·§7.6
- RunLimits — step cap 없이 캐시 입력을 뺀 토큰·실행 시간·무진전·거부 한도를 적용하고, reply 역할(designer·briefer)의 호출 없는 글 응답은 assistant message만 순서대로 빈 줄로 이어 원문 공백을 유지한 답으로 끝내며, provider 실패·context 초과·취소를 해당 실패로 돌려준다. — DESIGN §7.2·§7.6
- SubmitContract — implement와 review의 종료 결과는 summary·검증 근거·현재 지적별 disposition 및 prior 판정의 유효성을 검사한 뒤에만 받아들인다. cause의 submit_cause는 지정된 fixed 번호만 정확히 한 번씩 덮고 미해결 reason은 증상만 막음으로 시작해야 하며 submit 확인 hook은 부모 loop context를 받는다. — DESIGN §7.3·§12
- PathBoundary — 저장소 파일 tool은 링크를 푼 실제 경로까지 작업 경계를 지켜 `.git`·`.theora`·외부 경로에 닿지 않는다. — DESIGN §7.3
- FileTools — 읽기·쓰기·치환(한 호출의 여러 치환은 순서대로 적용하고 첫 실패에서 멈춘다)·목록·검색·diff는 허용 경로의 텍스트만 처리하고 잘못된 인자·바이너리·읽기 실패를 숨기지 않는다. — DESIGN §7.3
- RunTool — run은 허용 argv만 제한된 환경·시간·출력으로 실행하며 실행 실패와 exit 결과를 구별해 모델에 돌려준다. — DESIGN §7.3
- RunTemporaryPaths — run별 임시 경로는 tool 경로와 argv에서 같은 격리 디렉터리를 가리키고 다른 작업 자료와 섞이지 않는다. — DESIGN §7.3
- OutputReferences — 잘린 tool·gate 원문은 소유 run·Task 경계 안에서 줄 offset으로 다시 읽을 수 있고 UTF-8 경계와 생략량을 보존한다. — DESIGN §7.3·§7.4·§6.5
- RequestHistory — 요청 참조 압축은 loop 밖에서 먼저 기록된 요청·응답을 포함한 run 기록 전체로 참조를 매기며 대화 원문과 tool 호출·결과 대응을 바꾸지 않고 유효하지 않은 기록·참조를 거부한다. — DESIGN §7.4
- Compaction — 요청 전체 문자와 실측 입력 토큰의 비율로 응답할 모델의 창에서 고정 프롬프트를 뺀 기준 창을 구해 시작선을 설정 비율(기본 50%, 50–95%)에 두고, 작은 창에는 그 창에 맞춰 줄이거나 group 경계에서 나눠 순서대로 요약하며, 성공 note의 checkpoint는 대화가 실제로 실은 trim 결과와 같고, packet·현재 지시·유효 호출 쌍·전달 전 look 이미지를 보호하고 전달 뒤 look은 이미지 없이 이름으로 요약하며 안전하게 줄일 수 없으면 재시도 없이 실패한다. — DESIGN §7.5
- ChatCheckpointRequest — 대화 요약 요청은 run checkpoint와 같은 instructions·schema·자료 머리말 및 판별 경계를 쓰며 대화 model snapshot을 유지한다. — DESIGN §7.5
- Checkpoint — 요약은 이전 checkpoint의 활성 항목과 제거 기록을 함께 받아 지정 스키마의 전체 목록·증분만 돌려주고 변경 파일·명령·예산 등 기계 필드는 실행 기록에서 만들어 모델이 덮어쓰지 못하며 delta는 OutputSchema 유무로 식별한다. — DESIGN §7.5
- ContinuedBudget — 이어 간 대화의 첫 응답과 모델 전환은 이전 입력을 다시 과금하지 않으며 새 창의 입력 적합성은 직전 실측으로 판정한다. — DESIGN §7.5·§7.6
- DirectionNotices — implementer의 성공한 범위 밖 쓰기·테스트 삭제에만 run당 규칙별 한 번 알리고 이를 finding이나 쓰기 거부로 취급하지 않는다. — DESIGN §7.8
- RoleTools — reviewer·Maestro·briefer·designer·curator·retro·checker는 각 역할에 허용된 tool과 종료 동작만 사용할 수 있고 checker는 worktree 읽기·임시 경로 쓰기·정의 접두 명령만 실행하며 형식이 유효한 submit_check로 끝낸다. Spec.Look이 있는 run만 path·url·evidence 중 하나로 이미지를 받아 tool 결과 뒤 user message로 한 번 전달한 뒤 이름으로 바꾸며 evidence로 같은 바이트를 다시 본다. — DESIGN §7.2·§7.3·§12
- DesignerReply — 설계 답변은 유효한 결정 카드·초안 행동만 내고 리뷰 요청과 등록 요청을 구별하고 카드 답은 리뷰만 요청할 수 있으며 사용자 선택을 등록 권한으로 오해하지 않는다. — DESIGN §12·§20.5
- DesignStream — 설계 응답 preview는 유효한 답변 텍스트와 생각 요약만 제한 크기로 전달하고 실패한 HTTP 시도의 조각을 다음 시도에 남기지 않는다. — DESIGN §7.2·§20.8·§8.2
- DesignSteer — 설계 중 steer를 관측하면 실행 중 호출의 결과까지만 남기고 나머지 배치를 실행·재전송하지 않는다. — DESIGN §20.7
- ChatTurn — 대화의 파일 변경·승인 명령·초안 저장·답은 한 designer run에서 함께 실행되고 파일 변경은 되돌릴 수 있다. — DESIGN §7.3·§12.6
- AssistantPolicy — PC 비서의 파일·실행·MCP·메모리 행동은 정책상 승인과 되돌림 경계를 지키고, 외부 노출·규칙 없는 행동은 사용자 글과 행동만 보는 판정으로 실행·차단하며, 프로젝트의 commit 그대로인 파일·메모리 읽기는 감지·오염하지 않고 주입 의심 결과는 이스케이프한 자료로 전달하고 비밀을 메모리에 넣지 않으며, 승인 snapshot 뒤 최종 쓰기에서 대상 수정·생성·삭제를 거부하고 거부 시점 언어의 도구 결과를 낸다. — DESIGN §12·§20.1
- MCPSession — MCP는 허용된 연결의 전체 tool을 노출하되 읽기 선언은 실행 정책을 분류하고 전송·표시 오류에서 자격을 감추며 세션 출력을 제한하고 주입 의심 결과는 이스케이프한 자료로 전달한다. — DESIGN §7.3·§12
- ToolOutputValidUTF8 — 모든 tool 결과는 자르기 전에 잘못된 바이트 열을 U+FFFD 하나로 바꿔 대화와 event에 같은 유효한 UTF-8을 남기고 요청 JSON 왕복을 통과하며, 유효한 출력·64 KiB 상한·run의 exit 꼬리·read_output의 끝까지 페이지 읽기와 원본 출력 파일은 유지한다. — DESIGN §7.3·§7.4

## core/briefer

- BriefPacket — 브리핑은 고정된 현재 시각·실행 상태·사용자 대화와 결과 중심 Goal·Task·사람 넘김 정보를 예약 내부 작업과 구분해 제공하며 사람 대상이 아닌 Maestro escalate 본문은 빼고 한도는 남긴다. — DESIGN §12.5·§19.1
- BriefReads — 브리핑 읽기 tool은 실제 Task·로그·사용량을 조회하고 교차 Goal 의존과 작업 실행 기록을 잃지 않는다. — DESIGN §12.5·§4.9
- BriefTell — 같은 브리핑의 같은 지시는 한 번만 기록·wake하고 예약 내부 Task에는 전달하지 않는다. — DESIGN §12.5
- EventSummary — 브리핑 로그 요약은 명령의 실패·사용량·사건을 한정된 텍스트로 보여 주고 명령 원문 출력을 요약에 쏟지 않는다. — DESIGN §18.6

## core/claude

- MessagesProtocol — Messages 요청과 SSE 응답은 tool·메시지·이미지·캐시 시간·쓰기 시간별 사용량을 보존하고 Refresh는 출력 상한만 바꾸며 다른 프로토콜 본문에는 영향을 주지 않고 Options.Reject의 가린 context 초과 오류와 잘못된 입력·provider 실패를 구별한다. — DESIGN §8.2
- ClaudeAuthentication — OAuth와 API 키는 각자의 헤더·갱신·거부 규칙을 지키고 Claude Code 첫 system 문장은 OAuth에만 보내며 키 요청은 캐시 설정을 유지한 instructions만 보내거나 system을 생략하고 실행 중 바뀐 같은 종류의 계정 자격을 다음 요청부터 쓴다. — DESIGN §8.1·§8.2
- ClaudeQuota — Claude Options의 헤더·Limit·Reject와 Quota 파서가 성공·거부 응답과 조회의 한도·크레딧을 읽고 모델 전용 창을 계정 전체 한도로 오인하지 않는다. — DESIGN §8.5
- ClaudeModels — 모델 목록에서 각 id의 알려진 창을 반환하고 모르는 창을 지어내지 않는다. — DESIGN §8.3
- ClaudeStream — 끊긴 Messages 스트림은 부분 결과를 버려 같은 요청으로 재시도하며 preview에는 서명·redacted 블록을 내보내지 않고 생각 요약만 summary로 보내며 observer 실패·취소를 전파한다. — DESIGN §8.2

## core/codex

- ResponsesProtocol — Codex·xAI의 Responses Refresh는 출력 상한만 16(명시 상한 우선)으로 바꾸며 본문과 SSE는 전체 대화·tool·이미지·요약 스키마·사용량을 보존하며 종료 없는 스트림을 성공으로 만들지 않는다. — DESIGN §8.2
- CompletionsProtocol — Chat Completions Refresh는 출력 상한만 16(명시 상한 우선)으로 바꾸며 본문과 SSE는 전체 대화·tool 호출과 결과의 대응·이미지·요약 스키마·사용량을 보존하고 생각을 기록에 남기지 않으며 종료 없는 스트림을 성공으로 만들지 않는다. — DESIGN §8.2
- Authentication — 기다리지 않는 파일 잠금은 경합에서 즉시 미획득을 반환하고 해제 뒤 재획득하며 경로 오류는 숨기지 않고, 등록 표로 LoadAuth·Reload의 키 자격·표시·헤더를 정하고 Reload·갱신 중 파일 채택은 헤더·본문·조회가 일치하도록 OAuth/키 종류 변경을 거부해 살아 있는 자격을 유지하고 CheckAccess의 단일 GET 결과를 구별하며 토큰을 원자 갱신하되 동시 로그인·logout·갱신 실패가 새 자격이나 마지막 유효 파일을 덮지 않고 같은 파일을 쓰는 여러 프로세스의 갱신과 UA 저장은 같은 잠금을 써 최신 토큰·UA를 유지하고 교환을 한 번으로 줄이며 기다리는 쪽은 자기 ctx로 끝난다. — DESIGN §8.1·§8.4·§15.4
- InteractiveLogin — PKCE와 device 로그인은 해당 provider의 state·loopback·만료·취소 규칙을 지키며 성공한 계정만 저장한다. — DESIGN §8.1
- ProviderRetry — 연결·일시 HTTP·과부하·broken stream만 정해진 backoff로 같은 본문을 재시도하고 Options.Reject에 원문과 가린 본문을 분리해 넘겨 훅 결과·공용 거부·취소·모델 미지원을 구별한다. — DESIGN §8.2
- SecretRedaction — 요청·토큰 갱신·stream·로그 오류 어디에도 현재 또는 요청에 사용한 비밀을 노출하지 않는다. — DESIGN §8.1·§8.2·§13.2
- ProviderQuota — 응답과 Options.Quota 조회 파서에서 얻은 창·크레딧을 누적하며 파서 없는 조회·사용량 한도·API 크레딧 소진·일시 429를 서로 다른 결과로 돌려주고, Hive 포털 쿠키 잔액·조직과 Set-Cookie 갱신, Claude Console 세션 잔액과 키 조직을 읽는다. — DESIGN §8.5
- ModelCatalog — provider 목록의 창·공개 capability와 조회 실패를 구별하고 확인되지 않은 reasoning·Fast 지원을 만들어내지 않는다. 지정 모델의 창·강도는 preset의 Encode·readResponse를 쓰는 Probe로 재서, 수용(200이고 completed·incomplete로 종결)·창 초과(400이고 message가 창 초과를 이름)·거부(그 밖의 400)·실패(그 밖의 상태·네트워크·취소·디코드·failed)를 구별하고, 창은 입력 토큰 + 수용되는 가장 큰 출력 상한(25회 이하)이며 상한을 무시하는 서버·탐색 중 거부·탐색 중 500·failed 종결은 숫자 없이 실패하고, 강도는 거부되지 않은 값(5회 이하, 하나라도 실패하거나 모두 거부되면 목록 없음)이며 모든 경로에서 비밀을 가린다. — DESIGN §8.3
- StreamObserver — HTTP 시도마다 begin과 유효 fragment를 보내고 재시도·실패 전에 preview를 무효화하며 observer 오류를 provider 장애로 재시도하지 않는다. — DESIGN §8.2
- JudgeRequests — 판정 질문을 정해진 크기·동시성으로 전송해 id별 답과 완료된 사용량을 합치고 누락·HTTP 실패·취소를 감추지 않는다. 이미지 asset은 `assets` 맵과 danger-zone 헤더로만 보낸다. — DESIGN §8.2·§12.9

## core/config

- ShownModelCapabilities — 보일 모델의 이름과 능력을 원자 저장하고 미확인·빈 능력을 구별하며 목록 밖 능력·잘못된 형식·revision 충돌을 처리한다. — DESIGN §11.3·§11.6
- ConfigParsing — 파일과 같은 바이트의 파싱은 동일한 기본값(provider별 캐시 유지·압축 비율 50 포함)을 적용하고 압축 비율은 50–95 정수만 받으며 허용되지 않은 값을 일관되게 거부하며 모르는 키는 경로를 모아 버리고 프로젝트 경로는 언제나 프로젝트 설정 파일의 위치에서 구한다. `project.landing`은 생략·빈 문자열이면 push, push·pr만 허용하며 그 밖의 값·null·비문자열은 거부한다. Load는 홈 `~/.theora/config/theora.json`의 `project` 밖 키와 프로젝트 파일의 `project`를 합치고 홈 파일이 없으면 기본값으로 읽는다. 프로젝트 파일의 다른 키와 `project.settings`는 버린 키로 보고하며 홈 `project`는 어떤 대소문자 표기로도 결과에 들어가지 않고 프로젝트 `PROJECT`도 유효하다. 중복 객체는 멤버 순서대로 필드별로 합쳐 읽어 홈 `limits`의 서로 다른 한도와 프로젝트 `project`의 앞선 branch를 잃지 않는다. 존재하는 홈 파일의 읽기 오류·빈·null·객체 아닌 형식은 기본값으로 숨기지 않는다. — DESIGN §11.1
- RoleConfiguration — 역할 목록은 명시값·상속·선택 역할(checker 포함) 끄기를 구분하고 checker를 저장·해제할 수 있으며 object의 상속 적용 뒤에도 배열과 같이 빈 provider·model·effort를 로드 오류로 거부하며 유효한 provider·모델·effort·tier만 실행 설정으로 만든다. — DESIGN §11.2·§12.1
- ContextWindow — 모델 창은 저장 능력·provider 카탈로그·알려진 표 순으로 결정하고 모르는 모델은 역할 항목에 창이 있어도 실행하지 않으며 역할 항목은 창을 저장하지 않는다. — DESIGN §11.2
- ConfigWrites — 역할·보일 모델·limits(병렬 수와 압축 비율을 원자 저장)·retro·비서·provider별 캐시 유지 설정 저장은 revision 충돌·동시 writer·검증 실패 때 기존 파일을 유지하고 해당 설정 밖의 아는 키를 보존하고 모르는 키는 남기지 않는다. 중복(대소문자 무시) 최상위 키나 소문자가 아닌 아는 최상위 키는 키 이름을 담은 오류로 저장을 거부하고 파일 바이트를 그대로 둔다. 프로젝트 설정 저장은 기본 push 키를 생략하고 pr은 보존하며 잘못된 landing 값은 파일을 바꾸지 않는다. 저장은 게시할 바이트 자체를 검증해 게시 뒤 읽기에서 거부될 판본을 쓰지 않는다. 대상 파일이 없으면 빈 객체 `{}`와 그 바이트의 hash revision으로 읽고 첫 저장이 디렉터리를 만들고 파일을 원자적으로 게시한다. — DESIGN §11.6
- HarnessConfiguration — 계약 출처·공유 경로·MCP·비서 설정은 지정된 경로·형식·기본값을 따르며 기본 경로는 존재하는 소스 checkout만 가리키며 자격을 일반 설정에 넣지 않는다. — DESIGN §3.2·§11·§12

## core/engine
- ReviewCurrentTask — 복원 문맥을 쓰는 리뷰에도 현재 등록 Task·허용 경로·Operator answer와 현재 리뷰 증거를 전달한다. — DESIGN §7.7·§7.8

- RoleLanguage — implement·review·설계 리뷰·Goal 리뷰·designer·Maestro·briefer·retro·checker의 실제 provider 요청은 run 시작 시 선택된 언어를 # Language로 받고 이어가는 run도 바뀐 언어를 다시 읽는다. — DESIGN §7.7·§12

- LanguageTalk — 새 대화 플랫폼 안내·승인 거부와 요청 닫음의 도구 결과·로그 실패 요약·MCP 생략 표시·자동 goal-review 제목은 작성 시점의 언어를 따르고 사용자·agent 글과 리뷰 머리·정지 표식은 원문이며 모든 언어에서 정지는 취소다. — DESIGN §4.1·§20.1·§20.7

- Lanes — implementer의 병렬 lane은 겹치지 않는 쓰기 범위와 독립 run 기록을 가지며 합류·취소·정지·재기동이 종료와 결과를 보존한다. — DESIGN §4.3-2·§4.7·§4.10·§7.4·§7.6

- DesignInputSnapshot — 설계 입력은 유효한 모델 snapshot 없이 provider를 호출하지 않고 선택 모델과 인증 대기를 snapshot에 묶으며 설계 대화 계약은 유지한다. — DESIGN §8.6·§20.2
- DesignQuota — 사용량 한도는 입력 종류와 무관하게 입력을 종료하고 다음 요청은 답하지 못한 입력을 보존하되 이전 도구 결과와 표시 오류를 잇지 않는다. — DESIGN §20.3·§20.4
- DesignQuotaContinue — provider 장애나 대화 원인 실패 뒤 새 packet은 못 답한 입력만 보존하며 이전 run의 도구 결과를 잇지 않고, 한도 오류에는 가장 이른 미래의 소진 창 리셋 시각만 표시한다. — DESIGN §20.3·§20.4
- DesignReviseModel — 모델 없는 방의 자동 revise도 reviewer 첫 항목을 대체 없이 snapshot하고 방 선택과 함께 기록하며 창은 보일 모델의 저장 능력만 참조한다. — DESIGN §20.2·§20.6
- AssistantQuotaTelegram — Telegram 비서 입력의 사용량 부족은 재실행 없이 표시하고 다음 요청은 오류 없이 앞 글을 읽는다. — DESIGN §12.6·§20.3
- DesignUnansweredContext — 답 없는 오류 입력은 문구와 무관하게 사용자 글·첨부만 모델 문맥에 들어간다. — DESIGN §20.4·§12.6

- TaskAdmission — 완료된 직접 선행·실행 선택·슬롯·touches 조건을 만족한 Task를 우선순위·뒤쪽 사슬 길이·최초 요청·등록 순으로 시작하며 구현 진입 사건에 우선 후보의 자리 양보를 다시 판단하고 보류·비교 쌍의 슬롯 규칙을 함께 지키며 주입된 슬롯의 그룹 취득 거부·시작 실패·미시작·worker 종료에 예약을 누수하지 않고 비교·내부 역할을 일반 실행 범위와 섞지 않는다. 설계 admission fetch 실패·main hash 불일치로 보류한 Goal의 touches 예약은 제거해 같은 touches의 다른 Goal을 그 Tick에 시작하며, 뒤에서 touches 대기만 하는 Goal을 미리 fetch하지 않는다. 앞 Goal의 admission fetch 중 선택이 해제돼도 미검증 뒤 Goal을 대신 dispatch하지 않고 다음 admission에서 main의 설계를 확인해 시작하거나 재발행까지 보류한다. — DESIGN §4.2·§4.3-1·§4.5·§4.9·§4.10
- TaskAttempt — 구현·capture·선택적 gate·독립 review를 거친 후보만 병합으로 보내며 실패는 정해진 round·attempt 한도와 피드백으로 처리하고, implement 뒤 대기는 provider·켜짐과 무관하게 snapshot을 만들고 시작 시 현재 설정에서 켜진 provider만 고정 snapshot의 Refresh·비용 합·사용량을 기록하되 다음 implement·merge 전에 취소·합류한다. 다음 구현 run은 이전 run events의 마지막 본 요청·응답 및 그 뒤 성공한 도구·round Refresh 상태를 받아 첫 응답도 판정하고 같은 캐시 항목의 5분 이상 적중만 ka_kept_tokens로 남긴다. round 캐시 유지가 꺼져 있어도 판정하며 도구 대기 Refresh 뒤 꺼진 토글도 이미 살린 캐시의 기여를 지우지 않는다. 지적 round의 fixed submit은 reviewer 설정의 읽기 전용 자식 원인 판정을 한 번 받고 미해결 안내 뒤 같은 round에서 재제출하며 판정 실패는 fail-open, 부모 한도·취소는 interrupted 자식 종료와 미제출로 처리한다. — DESIGN §4.3·§4.4
- TaskMerge — 검증한 후보를 통합 head에 non-force push 또는 엔진 ref CAS로 게시하고 게시 확인과 성공 결과 저장 뒤에만 done으로 기록한다. — DESIGN §4.3
- PullLanding — PR 착륙은 검증 tree를 같은 브랜치에 non-force로 갱신하고 mutex 밖에서 기다리며 기록 의도의 저장소·attempt와 실제 병합 범위를 판정해 done으로 끝내고, 원격 필수 검사 실패는 로컬 gate 정의·부가 로그 조회 성공 여부와 무관하게 출력·gh 원문을 기록해 같은 attempt의 fix round로, 저장소 거부는 중첩 gate 뒤에도 답 뒤 같은 merge를 다시 여는 질문으로 보내며, 성공 밖으로 떠나거나 정지할 때 auto-merge 꺼짐을 확인하지 못하면 running과 자료를 유지한다. 설계 PR은 auto-merge 없이 같은 hash head를 재사용하고 뒤처지거나 다른 hash인 head는 후손으로 갱신하며, 원격 전용 PR head를 확보한 뒤 병합 가능할 때만 요청하고 fetch한 main의 등록 hash가 확인된 뒤 Task를 시작한다. 되돌린 설계의 이전 PR에는 병합을 요청하지 않으며 지연 병합·admission fetch 실패에서도 표식만으로 Task를 시작하지 않는다. — DESIGN §4.3-1·§4.3-6-6·§4.4·§4.7·§4.8·§4.10
- MergeGate — head 이동 뒤 병합한 최종 tree를 그 head의 gate로 검사하고 무관한 Go 실패만 한 번 재검사하며 계속 실패하면 같은 attempt의 fix round로 돌린다. — DESIGN §4.3·§4.8
- ConflictRound — 충돌과 남은 표식은 두 변경의 의도를 지킬 같은 대화의 별도 충돌 round에서 풀며 재기동 뒤에도 해소 중인 작업을 잇는다. — DESIGN §4.8
- HeadSynchronization — 재진입·capture에서 움직인 head를 안전하게 맞추고 편집·pending merge를 잃지 않으며 병합하지 못한 head와 submit 절차를 알리고 동기화한 새 tree를 검사 없이 통과시키지 않는다. — DESIGN §4.3-3·§4.7·§4.8
- AttemptInheritance — 실패한 작업·출력을 먼저 남기고 다음 attempt가 소유·HEAD·남은 변경을 확인해 이어받거나 안전하게 새 작업을 시작하며 새 대화와 이어지는 대화 모두에 병합하지 못한 head와 submit 절차를 알린다. — DESIGN §4.7
- AttemptBaseFetch — 보통 Task는 새 worktree·이어받기 모두 upstream fetch 뒤의 head를 base로 쓰고 fetch 실패는 기존 ref로 진행하며 비교 base는 고정한다. — DESIGN §4.3-1·§4.7
- Restart — 중단된 단계는 기록·worktree·호출 쌍을 검증해 재진입하고 이미 게시한 후보나 끝난 tool을 다시 적용하지 않으며, look 결과 저장 뒤의 미전달 이미지는 다음 요청에 유지하고 completed 본 응답 저장 뒤에는 이름만 남기며 Refresh 쌍은 대화·이월 토큰·시간·target에 영향을 주지 않는다. 열린 원인 판정 자식은 interrupted로 닫아 다시 판정하고 succeeded 결과는 안내 저장 전 재시작에도 재사용하며 lane 재진입 안내에는 implement 자식만 포함한다. — DESIGN §4.6·§4.7·§7.2
- ProviderContinuation — provider 장애는 attempt를 소모하지 않고 backoff·인증 해제 뒤 같은 round의 작업·대화·남은 예산을 잇는다. — DESIGN §4.4·§4.7
- AnswerContinuation — 질문의 답은 작업·현재 지적·남은 예산과 함께 같은 attempt·round로 전달하고 복원할 수 없을 때만 prepare로 돌아간다. — DESIGN §4.7
- TaskStop — 계약 1의 종료와 우선 후보를 위한 양보는 실제 종료·정리 뒤 자료와 attempt를 유지해 paused로 만들고 최신 시작 의도나 이미 게시된 done을 되돌리지 않으며, 양보는 실행 선택을 유지하고 오래된 판단·부분 종료로 우선 후보의 자리를 빼앗지 않는다. — DESIGN §4.2·§4.5·§4.10
- ExecutionControl — 계약 0의 정지·여기까지·drain과 계약 1의 선택 admission은 활성 계약대로 동작하며 재기동이 요청 범위를 넓히지 않는다. — DESIGN §4.2·§10
- ProviderAdmission — 일시 장애는 backoff만 걸고 인증 거부만 해당 provider 자격 변경까지 새 요청을 멈추며 Refresh는 admission 상태를 바꾸지 않는다. — DESIGN §4.4·§8.6
- GateDefinition — attempt base와 병합 head의 gate 정의를 각각 사용하고 없음은 gate 없이 review로 보내되 읽기·파싱 오류를 없음으로 숨기지 않는다. — DESIGN §4.3·§6
- GateFeedback — gate의 명령별 진행·요약·실패 발췌와 원문 참조를 기록하고 affected·통과 패키지 생략은 검증된 범위만 건너뛴다. — DESIGN §4.3·§6
- SubmitScope — 후보의 실제 변경을 allowed·adjacent와 대조해 범위 밖 변경을 reviewer에게 알리고 재기동에도 같은 검사 근거를 전달한다. — DESIGN §3.5·§4.3
- CodeBudget — 후보·병합 tree의 실제 코드 예산을 게시 전에 검사하고 권한 있는 증액·구조 오류 수정만 허용하며 원본 예산 파일의 임의 변경을 거부한다. — DESIGN §3.1·§3.4
- BudgetGrant — 예산 때문에 멈춘 작업은 유효한 증액으로 같은 작업을 잇고 재시도에서 지난 임시 증액을 새 권한으로 되살리지 않는다. — DESIGN §7.6·§3.6·§12.4
- GoalDesignPublication — 등록 설계는 통합 head에 판본별로 게시하고 실패는 해당 Goal만 보류하며 Task가 바꾼 설계를 과거 판본으로 덮지 않는다. Task admission·Goal review 시작은 같은 발행 표식이 있어도 fetch한 main의 최근 설계 hash가 다르거나 fetch가 실패하면 보류하고 다시 발행한 뒤 시작하며, 실제 Task 자리를 고른 Goal은 Tick당 한 번만 최신성을 확인하고 자리 대기만 하는 Tick은 fetch하지 않는다. — DESIGN §4.3·§4.9
- GoalReview — 복수 Task Goal의 마지막 리뷰는 touches를 점유하지 않고 현재 결과 전체를 독립 판정해 pass면 바로 done으로, 지적이면 현재 allowed로 원자적으로 거른 지적 파일을 touches로 저장해 재기동 뒤에도 fix round의 잠금에 쓰며 비거나 상한을 넘으면 등록 합집합을 유지한다. — DESIGN §4.2·§4.3·§4.9
- GoalRevert — 되돌림 Task의 새 worktree는 착륙 N을 base로 한 역방향 commit R에서 시작하고 무변경 submit·main 동기화·충돌 round·이어받기·prepare 직후 재기동이 이를 일반 후보처럼 처리하며 게시 범위 누락·불일치는 준비를 거부한다. — DESIGN §4.3-1·§4.3-3·§4.7·§4.8
- LandingCheck — 착륙 확인 요청이 있는 done Goal을 정의의 앱으로 확인해 증거와 결과를 남기고, 실패를 한 번만 합집합 경로의 수정 Goal로 등록·시작하며 재시작에도 사용자 종료를 유지한다. 수정 역할은 연결된 결과와 evidence 전용 look을 받고 수정 Goal의 재실패는 새 Goal을 만들지 않으며, 정의·설계가 없거나 역할이 꺼지면 요청하지 않고 두 번 실패하면 원인을 남기고 포기한다. — DESIGN §12.10
- GoalIssueCopy — issue는 로컬 Goal의 사본일 뿐이며 생성·댓글·checklist·닫기 실패나 응답 유실이 검증된 Task 병합을 취소하지 않는다. — DESIGN §4.3·§10
- LocalMain — upstream 없는 프로젝트는 엔진 ref를 통합 head로 쓰고 사용자 main의 dirty·분기·다른 checkout을 덮지 않으며 가능한 경우에만 ff-only로 따라가고, 조상 판정 git 오류는 정상적인 뒤처짐 판정과 다른 WARN(exit_code 포함)을 남긴 후 1분 뒤 재시도하며 기한 전 다른 wake에는 같은 조회·WARN을 반복하지 않는다. — DESIGN §4.3·§9·§15.3
- Maestro — blocked·tell 사건은 제한된 슬롯 밖 Maestro가 이력과 실패 근거로 스스로 판정하고 human만 목적지로 허용하며 상담을 시작하지 않고 같은 Goal의 patch를 포함한 유효한 action만 원자 적용해 성공 뒤 wake하며 다른 Goal patch 거부 뒤에도 run을 계속하며 touches_required 후보는 엔진 goalHead tree에서 읽는다. — DESIGN §12.4·§10.4
- TaskHandedOver — 사람 넘김은 현재 blocked 원인 뒤의 human escalate·한도에만 성립하고 이미 해결된 사건을 새 질문으로 보이지 않는다. — DESIGN §12.4·§19.1
- ApprovedRun — 표시한 seq의 유효한 승인만 해당 worktree·제한 환경에서 실행하고 만료·거부는 실행하지 않되 결과 기록 전 재기동에서는 재실행을 허용한다. — DESIGN §10·§12.4
- BriefRun — 브리핑은 Task·Maestro와 별도로 실행되어 답·원문 지시·사용량 또는 오류를 해당 브리핑에 기록한다. — DESIGN §12.5
- DesignConversation — 채팅별 설계 대화는 표시 전용 안내를 모델 문맥에서 빼고 결정 카드 답 턴의 이미지·text 첨부를 provider 요청에 실으며 모델·첨부·초안·대기 입력을 분리해 이어 가며 중단·재기동·늦은 답이 다른 채팅이나 최신 판본을 덮지 않는다. 정지한 턴의 run 종료 뒤 수거 전 삭제는 다음 tick을 막지 않고 해당 job만 수거하며, dispatch 뒤 claim 전 삭제는 새 run을 interrupted로 닫고 오류 없이 건너뛴다. — DESIGN §12·§20
- DraftRegister — PASS 뒤 초안 판본 검사·Goal 추가/갱신·초안 연결은 한 transaction이고 같은 판본은 어느 등록 경로로든 한 번만 Goal을 쓰며, 실패 안내와 재시작 확인은 registered_run의 판본을 따른다. — DESIGN §20.6
- DraftReviewHistory — 같은 revision 번호인 다른 초안의 리뷰와 지적 이력을 섞지 않고 각 초안의 재리뷰·등록을 독립적으로 이어 간다. — DESIGN §20.6
- DesignRegistration — PASS 답은 직전 PASS 뒤 모든 지적의 대응표를 보이며, 리뷰만 요청한 PASS는 등록하지 않고 명시적인 등록 요청은 등록 준비 판본을 reviewer 호출·토큰 없이 재사용하고 아니면 리뷰 PASS 뒤 그 판본을 등록하며, 재사용 조회 실패도 Goal을 쓰지 않고 오류 턴과 실패 run으로 끝나며, 결정 카드 답은 리뷰만 시작할 수 있고 끊긴 리뷰 전용 PASS도 등록 시도·등록 실패 안내 없이 끝나며 지적·steer·중단·중복 요청은 미확정 등록을 실행하지 않는다. — DESIGN §12·§20.6
- DesignPreview — 설계 stream은 해당 채팅·run·HTTP 시도의 유효 preview와 진행만 게시하고 취소·오류 뒤 조각을 확정 답으로 남기지 않는다. — DESIGN §20.8·§8.2
- AssistantTurn — 일반 대화의 PC 도구·초안·답·승인·되돌림은 같은 turn에 귀속되고 승인은 11분 뒤에도 기다리며 대상 변경 때 닫음 저장 실패를 재시도해 종료 기록을 남긴 뒤 행동과 늦은 승인을 거부하며 저장 실패 중 취소도 run을 닫아 늦은 승인을 거부하고 끊긴 run 연결 일반 입력은 기록된 대화에서 이어 가 결과가 기록된 도구를 다시 실행하지 않으며 끊긴 run의 오염을 물려받고 외부 노출·규칙 없는 행동은 이번 요청과 행동만 보는 판정으로 실행·차단하며, 결정 답은 카드 run의 오염과 무관하게 질문·고른 id의 선택지 설명·사용자 글만 요청에 넣고 답 구조 없는 턴은 답 글만 쓰며, handover·forward 입력은 시작부터 각각의 assistant_taint note와 함께 오염되어 첨부를 제외한 고정 두 줄의 턴 글로 허용 행동을 판정하고 Task 명령은 승인 카드로 보낸다. — DESIGN §12·§20
- ChatTurn — review 턴은 재시작 뒤 새 review run으로 실행하고 읽기 도구는 프로세스 cwd와 다른 프로젝트 checkout을 기준으로 읽으며 답을 저장하고, save_draft는 다른 대화의 같은 id 초안을 경고하되 현재 대화의 revision 갱신은 충돌로 경고하지 않고, 등록된 같은 id의 일반 Goal은 등록 시 갱신됨을, `theora-` 접두 Goal은 초안으로 갱신 불가함을 경고한다. — DESIGN §20
- ChatCheckpoint — 긴 대화는 턴 시작에 오래된 완료 턴을 절반까지, 수동 압축은 완료 턴 전부를 접어 checkpoint·오염을 유지하고 미완료 입력은 보존하며 실패에도 진행하고 압축한 일반 턴이 끊겨도 기록된 대화·도구 결과를 이어 가며 초기화는 기록을 남긴다. — DESIGN §20.3·§20.11
- ChatPacket — 모든 대화 packet은 지정 순서와 대화 범위·checkout Base를 담고 이전 도구 결과·notice·등록 초안을 제외하며 Base 조회 실패는 표시만 하고 대화를 막지 않는다. — DESIGN §20.4
- DesignNoWorktree — 일반 설계 대화는 designer worktree 없이 실행한다. — DESIGN §20.3
- MemoryPick — 모든 대화는 현재 요청·초기화나 압축으로 접히지 않은 직전 답으로 전역 메모리를 판정해 색인과 p≥0.7 본문을 확률 순·12,000 rune까지 넣고, 판정 불가 때 색인 8,000 rune으로 진행하며 선택 note·목적별 사용량을 남긴다. — DESIGN §12.9·§12.6
- LessonSelection — prepare는 현재 작업·최신 유효 지적에 적용되는 교훈을 선택해 attempt 동안 고정하고 판정 불가 때 정해진 fail-open 자료로 진행한다. — DESIGN §12.7
- RelevantFiles — 새 대화에는 직접 대상·이름 신호에 따른 파일 선언만 추천하고 미추천·실패·실제 사용을 구별해 기록하며 추천을 코드 사실로 간주하지 않는다. — DESIGN §12.9
- JudgeAdmission — 판정은 월 상한·현재 토글·키별 인증 멈춤을 따르고 꺼짐·키 없음·실패가 Task 진행을 막지 않는다. — DESIGN §12.9
- CuratorDigest — 검토 지적과 수정의 새 쌍만 digest에 반영하고 검증 실패·불완전 쌍·게시 실패가 현재 교훈판이나 처리 위치를 잃게 하지 않는다. — DESIGN §12.7
- RetroCards — 정해진 기간의 운영 지표와 현재 작업 트리의 코드 중복·패키지별 줄 수 근거로 회고 카드를 만들고 같은 제안을 중복 등록하지 않으며 초안별 PASS 등록의 Goal을 채택·알림·완료 동기화하고 issue 연동 실패가 엔진 tick을 막지 않는다. — DESIGN §12.8·§19.8
- Comparison — 비교 arm은 원 Task의 base·모델을 고정하고 독립 실행·리뷰·사용량만 남기며 일반 Task 병합과 실행 선택에 참여하지 않는다. — DESIGN §4.2·§4.3·§10
- SettingsReload — 유효한 새 설정은 다음 run·admission부터 적용하고 열린 run의 모델·한도를 바꾸거나 잘못된 설정으로 마지막 유효 값을 잃지 않으며 각 엔진은 같은 판본을 재적용하지 않고 바뀐 판본을 적용한다. — DESIGN §15.5·§11.6
- Rebuild — 빌드 폴더를 성공·실패에도 남기고 다음 빌드가 같은 폴더를 새 head로 맞춰 head 밖 파일을 지우며, 맞추기 실패에는 폴더를 대체하지 않고 빌드 실패로 끝내고 폴더 없이 owner만 남으면 새로 만들며, 링크 revision으로 .build를 검증해 성공만 .new로 게시하며 실패는 이전 후보를 유지하고 자기 소스 엔진만 시작 잔존물을 비대기 정리하며 경합은 기존 재시도로 미루되 정리 성공 전에 빌드를 켜지 않고, 통합 head의 제품 변경만 빌드해 진행 중 작업을 정해진 경계에서 기다리거나 취소한 뒤 부모 교체를 요청하고 실패·정지에서도 worker를 남기지 않으며, 유효한 복귀 skip을 첫 판정 기준으로 삼아 같은 실패 head는 빌드하지 않고 후속 head는 그 기준의 diff·갈라짐 규칙으로 판정하며, 초기 binary revision 존재 확인·head 조회를 포함한 판정 git 오류는 Tick 오류 대신 WARN을 남긴 후 1분 뒤 재시도하고 기한 전 다른 wake에는 같은 조회·WARN을 반복하지 않는다. Switch가 있으면 소스만 빌드하고 성공을 호스트에 알려 자체 교체 결정을 하지 않으며 호스트의 잠금·안전 판정·표시 취소 경계는 잠금 해제와 Leave 사이에 완료 Tick이 끼어도 running을 유지해 같은 attempt·round·대화를 이어 가게 한다. 종료 중·종료 후 CanSwitch는 새 빌드를 시작하거나 수용 후보를 바꾸지 않는다. — DESIGN §15.3·§15.4
- EventWake — 완료·제어·backoff 해제·게시 재시도 등 사건은 엔진을 깨우고 유휴 엔진은 주기 폴링 없이 기다린다. — DESIGN §15.3
- EngineState — 엔진은 자기 관측과 냉기동 완료 부모 pid를 run.state에 유지하며 HostState가 있으면 엔진 관측은 callback에, 프로젝트 관측은 파일에 나누고 한쪽 쓰기 실패가 다른 쪽이나 작업 결과·부모 기록을 덮지 않는다. — DESIGN §15.6
- ProjectProviderKeys — ProjectKey가 있으면 provider에 전달하는 cache key와 run id에 프로젝트 접두를 붙이고 빈 키는 원래 식별자를 쓴다. — DESIGN §15.6
- ProjectLeave — 프로젝트 이탈은 tick 잠금을 쥔 설계 발행의 네트워크 대기에도 Run 취소를 먼저 전달하고 새 시작을 막으며 Run과 worker에 무기한 합류한 뒤 마지막 run 기록을 마친다. — DESIGN §15.2
- FakeGitContract — 엔진 가짜 Git의 반환 결과 종류는 실제 gitops의 성공·충돌·거부·오류와 같은 의미다. — DESIGN §3.3
- ConflictRoundsDoNotCountAsFixRounds — 충돌 round는 보통 수정 round 한도 밖에서 attempt의 현재 실행당 두 번까지 열리며, retry 뒤 같은 attempt 번호에도 새 충돌 round를 연다. — DESIGN §4.8

## core/gate

- GateCommands — 명령은 지정 디렉터리·리터럴 argv로 순서대로 실행되고 첫 실패에서 멈춘다. — DESIGN §6
- GateAffected — affected는 현재 정의의 placeholder만 결정된 패키지로 확장하며 빈 결과는 해당 명령을 생략하고 실패·잘림은 gate 실패다. — DESIGN §6
- GateProcess — 전체 명령 목록의 deadline이나 취소는 자식 process tree를 끝내고 출력 핸들이 남아도 반환을 무기한 막지 않으며, desktop 실행은 창을 보이고 launcher가 먼저 끝나도 stop이 그 그룹(손자 포함)을 끝내고 launcher를 회수하며 두 번째 stop은 아무것도 하지 않는다. 배경 Start는 지정 cwd·허용 환경·출력을 적용하고 조기 종료를 Done으로 알리며 Stop은 손자까지 끝내고 exit 오류를 반환하지 않으며 재호출은 무동작이다. — DESIGN §6
- GateOutput — 출력은 정해진 상한·생략량과 UTF-8 경계를 지키며 진행·명령 종료·실패 요약과 원문 읽기를 제공한다. — DESIGN §6·§4.3·§7.4
- GateEnvironment — gate 자식은 표준 범주(Windows 시스템·프로필, POSIX 사용자·locale, XDG 기본 디렉터리)와 실행 공통·명시적 예외 변수만 상속하고 호출자 덮어쓰기를 중복 없이 적용하며 THEORA_BUDGET_FILE은 명시적으로 전달한 값만 쓴다. — DESIGN §6.6

GateProcess 자동 검사는 Windows Job 핸들 종료 자체를 별도 행으로 검사하지 않는다. 소스 리뷰는 `Start`와 `StartDesktop`이 모두 소유자 수명 옵션을 켜고 Windows 실행기의 같은 `endWithOwner` 경로로 `KILL_ON_JOB_CLOSE`를 설정하는지 확인한다. Windows 엔진 강제 종료 뒤 serve 자손이 남지 않는지 확인하는 일은 착륙 뒤 운영자 관찰이며 리뷰 전 필수 검사가 아니다.

## core/gitops

실제 Git 스모크는 다음 아홉 계약을 `smoke_test.go`에 모은다(10개 이하); 안전 인자·경로·직렬화 표 검사는 프로세스 없이 한다. `GitPathSkipsWrapper`는 이미 병합된 git-path Task의 프로세스 없는 경로 선택 계약이다.

- Repository — primary non-bare 저장소를 검증하고 WithBranch는 원본을 바꾸지 않은 채 해당 branch의 실제 head를 가리킨다. — DESIGN §9.1
- ProjectInitialization — 프로젝트 초기화는 대상 파일만 임시 index로 commit·CAS하고 사용자 staged·worktree 변경을 보존하며, 실제 Git에서 clone한 저장소는 기본 브랜치·upstream을 갖고 빈 bare 원격은 방금 clone했거나 미리 clone해 둔 저장소에서 fetch한 뒤에도 첫 게시가 원격 브랜치·upstream을 만들고 없는 저장소 주소는 `repository_not_found`다. — DESIGN §10·§9.1
- OwnedWorktree — 생성·이동·삭제·중단 뒤 재진입은 소유가 확인된 worktree와 branch만 다루고 재사용된 타인 경로를 지우지 않으며, 소유 detached worktree만 전체 commit id로 그 자리에서 맞춰 추적 수정·untracked·무시 파일을 지우고 소유권·경로·branch·head 검증 실패는 폴더를 바꾸지 않으며, 등록·owner만 남고 .git 연결이 없을 때도 거부하여 상위 사용자 checkout의 HEAD·branch·index·미커밋 내용을 바꾸지 않는다. — DESIGN §9.3
- CandidateCapture — capture와 submit tree는 gitignore를 지키며 남은 변경·pending merge를 올바른 candidate로 만들고 읽기·salvage는 사용자 index를 바꾸지 않는다. — DESIGN §9.3
- MergeHead — 깨끗한 병합·충돌 표식·dirty 거부를 구별하고 abort는 병합 전 작업 상태로 돌려준다. — DESIGN §9.3
- RevertCommit — 착륙 범위의 역방향 tree와 마지막 commit을 부모로 가진 commit을 사용자 index·worktree·ref 변경 없이 만들고 예산·설계 경로는 마지막 판본으로 유지하며 이후 main 병합의 무관한 변경·충돌을 보존한다. — DESIGN §9.3
- RefPublication — 엔진 ref CAS는 기대 head와 symbolic ref 경계를 지키고 원격 게시·조회는 non-force push의 거절과 fetch한 head를 정확히 돌려주며, PR 갱신 commit은 검사한 tree와 두 부모를 유지해 non-force 게시되고 PR head fetch는 양수 번호만 받으며, GitHub 대상은 system URL 재작성을 포함한 단일 동일 조회·push 주소의 세 지원 형식만 허용하고 IntegrationHead는 fetch 없이 upstream tracking·엔진 ref·ref가 없을 때 로컬 브랜치 순으로 고르고 조회 오류를 반환한다. — DESIGN §4.3·§9
- TreeReads — commit·staged blob·diff·조상 관계·upstream 조회는 요청한 판본과 literal 경로만 읽고 없거나 유효하지 않은 대상을 오류와 구별한다. — DESIGN §9
- LocalBranchAdvance — checkout된 사용자 branch만 기대 head에서 ff-only로 전진시키며 dirty·다른 checkout·분기 상태를 덮지 않는다. — DESIGN §4.3·§9
- GitSafety — 엔진 Git 명령은 remote get-url 조회의 --push만 허용하면서 다른 push·force 인자와 상속 GIT 환경을 차단하고 hook·fsmonitor 및 읽기 명령의 외부 diff·textconv를 억제하며, 네트워크 분류 명령(fetch·push·ls-remote·clone)과 GitHub 대상 URL 조회만 system 설정을 읽고 나머지 로컬 명령은 숨기며, 오류에 private 경로·자격을 내보내지 않고 실패 원인을 원문 없이 고정 이름으로 분류한다. — DESIGN §9.1·§9.2·§13
- GitConcurrency — 같은 Repo와 branch 사본의 로컬 reader는 병행하되 writer는 배타 처리하고 대기 취소·실행 실패 뒤 잠금을 풀며 네트워크 명령은 잠금 밖에 둔다. — DESIGN §9.2
- HostingCommands — GitHub 호출은 유효한 issue·PR 입력과 기대 head로 실행되고 Repo가 있으면 --repo로 고정하며 Repository()는 빈 값도 포함해 Repo를 그대로 반환하고, PR 목록 잘림 가능성과 검사 bucket은 JSON으로 읽어 checks의 양수 exit code와 구별하고 실패·취소·비밀을 안전한 오류로 돌려준다. — DESIGN §9·§10
- GitPathSkipsWrapper — PATH의 Git이 `cmd/git.exe`이고 같은 설치의 `mingw64/bin/git.exe`가 있으면 직접 실행하고, 없거나 다른 설치 형태면 PATH 결과를 그대로 쓴다. — DESIGN §9.1

## core/graph

- GoalSpec — Goal·Task·brief·allowed·touches·deps는 지정 형식과 크기·포함 조건으로 파싱되고 잘못된 그래프·참조·사이클을 거부한다. — DESIGN §10.3·§4.9
- TaskTransitions — 허용된 이벤트와 조건만 Task 상태·attempt·실패·commit을 바꾸고 retry·answer·paused·비교 완료의 의미를 구별한다. — DESIGN §4.2·§4.4
- TaskReadiness — ready 후보는 직접 선행 완료 뒤 결정적 순서로 반환하고 미완료 후행 사슬 길이를 계산하며 touches의 양방향 경로 포함·순위·점유·병렬 수로 시작·보류·멈춤을 함께 고르되 루트는 전체를 포함하고 shared_paths가 포함하는 선언만 제외하며, 파일 이름 접두가 다른 경로를 잠그지 않고 권한용 이름 접두·슬롯 밖 역할 경계를 지킨다. — DESIGN §4.2·§4.5·§4.9·§4.10
- GoalStatus — Goal 상태는 Task들의 done·closed·blocked 상태에서 계산하며 따로 저장된 상태를 요구하지 않는다. — DESIGN §4.2
- ExecutionSelection — 실행 scope는 필요한 미완료 선행만 포함하고 선택된 pending·ready·paused 중 의존을 만족하는 후보만 반환하며 우선 Goal 묶음은 공유 전이 선행을 포함해 가장 높은 순위를 전파한다. — DESIGN §4.2·§4.10
- GoalReviewTask — 여러 Task의 Goal에는 마지막 리뷰 Task 하나와 전 Task의 의존·변경 범위 합집합을 덧붙이고 예약·비교 Goal에는 붙이지 않으며, fix round touches는 allowed 안의 비어 있지 않은 지적 파일을 정렬·중복 제거해 만들되 비거나 상한을 넘으면 축약 없이 빈 목록을 돌려준다. — DESIGN §10·§4.9
- SuggestedTouches — 명시된 작업 경로에서 유효한 제한 개수의 touches만 제안하며 제안은 allowed 권한을 넓히지 않는다. — DESIGN §10

## core/lang

- LanguageSetting — 홈의 언어 파일은 다섯 코드만 원자 저장하고 없거나 잘못되면 ko(잘못되면 WARN)를 쓰며 중단된 임시 파일이 다음 저장을 막지 않고 저장 뒤 다음 Current 호출에 새 값이 보인다. — DESIGN §11.6

## core/policy

- ContractList — core/**·cmd/**의 디렉터리별 최상위 Test 이름과 TESTS.md 그 디렉터리 절의 계약 이름은 서로 같은 집합이다. — DESIGN §3.3·§3.4
- ExecAllowedFiles — `core/**`·`cmd/**`의 `_test.go`는 허용 파일 목록 안에서만 `os/exec`를 import한다. — DESIGN §3.3·§3.4(9번)
- RepositoryPolicy — 실제 저장소는 코드·표·패키지 예산, import 방향·의존성, 금지 식별자, 직접 시계·플랫폼 테스트 금지를 지킨다. — DESIGN §2.2·§3.4
- BudgetMeasurement — 저장소 예산은 지정 범위의 Go 토큰 줄·패키지·테이블을 재고 잘못된 예산 입력이나 측정 실패를 성공으로 숨기지 않는다. — DESIGN §3.1·§3.4
- DuplicateScan — 저장소의 정규화 본문이 같은 6줄 이상 함수 묶음을 테스트·vendor 밖에서 물리 줄로 결정적으로 세고, Go 파일이 없으면 빈 결과를 내며 파싱 실패를 0으로 숨기지 않는다 — DESIGN §12.8
- ContractSeparation — 공용 하네스는 다른 프로젝트에 Theora 저장소 전용 규칙을 강요하지 않고 역할별 규칙은 지정 파일에 둔다. — DESIGN §12
- LessonsFormat — 교훈 digest 형식 검사는 fixture의 유형별 When·Don't·Fix와 합친 id의 유일성을 검사하고 잘못된 입력을 거부하며 저장소의 운영 digest는 검사하지 않는다. — DESIGN §12.7

## core/store

- WriterWait — 쓰기 Store의 쓰기 transaction은 다른 프로세스가 쓰는 동안 기다렸다 그 commit 뒤 상태로 진행하고, 읽기 전용 조회는 다른 쓰기 중에도 기다리지 않는다. — DESIGN §5

- DesignChatModels — 방 모델은 입력·큐 수정·revise·Telegram 수용 시 원자 snapshot되며 거부·중복 요청이 방 선택을 덮지 않는다. — DESIGN §20.2
- DesignChatModelAddition — 방 모델 열 추가와 마지막 입력 snapshot 백필은 한 번만 적용되고 재open은 새 방 선택을 유지한다. — DESIGN §5.1
- DesignUnread — 완료 턴의 미읽음 정상 답+오류는 대화별로 합산하며 Telegram·steered·미완료 턴과 0인 대화는 집계에서 빠지고, 읽음 표시는 그 대화의 지정한 턴만 지워 집계가 줄거나 키가 사라지며 재open에도 유지되고, unread 열이 없는 DB의 읽기 연결은 ErrReadSchemaUnsupported다. — DESIGN §5.1·§5.2·§20.1

- StoreOpen — 새 DB·기존 DB·동시 open은 필요한 schema와 pragma를 일관되게 준비하고 runs 재구성에서 기존 행·사건·캐시와 다른 표의 참조를 포함한 trigger·view 동작을 유지하며 실패한 schema 변경으로 기존 행이나 schema 객체를 잃지 않는다. — DESIGN §5
- GoalRegistration — Goal과 Task·edge·자동 goal-review·표시 번호 및 내부 reverts는 한 번에 등록·조회되며 reverts는 Goal JSON으로 받지 않고 중복·미등록 선행·잘못된 입력은 부분 행 없이 거부된다. 착륙 확인 수정 Goal의 등록·실행 선택·연결도 원자적이며 연결된 run의 재호출은 사용자의 종료를 덮지 않는다. — DESIGN §5·§10·§4.9·§12.10
- GoalUpdate — 갱신은 바꿀 부분만 담은 patch를 저장값과 합쳐 허용된 Task 추가·선행 추가·본문·범위만 원자 적용하고 완료된 작업·기존 의존·누락 Task·필드·brief 원문의 저장값을 잃지 않으며 잘못된 patch는 그 입력 위치의 오류로 거부한다. — DESIGN §10.4
- GoalClose — 닫기는 done을 유지하고 미완료만 사유와 함께 닫으며 running이 있거나 기록 실패면 전체를 바꾸지 않는다. — DESIGN §4.2·§10
- TaskActions — retry·answer·tell·grant는 의존·현재 질문·권한을 다시 검사해 전이와 행위자 note를 한 transaction에 기록한다. — DESIGN §4.2·§5.3·§12.4
- TaskStateWriter — Task 상태·attempt·merged commit은 유효한 전이 결과만 쓰고 FOREIGN KEY·trigger가 잘못된 직접 쓰기를 거부한다. — DESIGN §5
- RunEvents — run의 식별·결과·실패·사용량과 append-only events는 자기 Task에 귀속되며 실패한 쓰기는 부분 결과를 남기지 않는다. 첫 착륙 확인의 예약 행·run도 원자적으로 생성해 재사용한다. — DESIGN §5·§12.10
- RequestReferences — 대화 요청 압축·치환은 검증된 run만 원자 변경하고 실패 run과 다른 run의 events를 바꾸지 않는다. — DESIGN §5.4·§10.6
- TaskLogs — 필터·증분·원문 조회는 해당 Task의 run·event만 일관된 snapshot으로 읽고 event 없는 run 머리와 중첩 gate 관계를 잃지 않는다. — DESIGN §5.4·§18.6
- UsageQueries — Goal·Task·stage·모델·attempt 집계는 캐시·tried와 종료 run의 Refresh 사용량 가산을 구별해 실제 사용량을 합산하고 사용 기록 없는 예약 Goal을 숨기며, 응답 비용 Add와 판정한 Result는 run에 실제 provider/model별로 누적되고 Result 없는 비용은 follows를 세지 않는다. CacheStats는 input 키가 있는 모델 통계 행만 기간 안 run에서 합산하며 집계 시작도 같은 정의로 기간과 무관하게 구한다. Open은 다른 본문의 캐시 트리거를 원자적으로 교체하고 기존 합은 유지하며 백필 없이 새 응답부터 더한다. — DESIGN §5.4·§8.5·§10.7
- QuotaStorage — 관측 갱신은 조회 snapshot과 헤더 병합 규칙을 지키며 조회 실패가 마지막 성공 관측을 지우지 않는다. — DESIGN §5.5·§8.5
- JudgeUsage — 판정의 요청·토큰·오류를 purpose별로 기록하고 UTC 오늘·월·전체·Goal별 집계를 제공하며, 옛 CHECK의 DB는 open에서 `memory` purpose를 받도록 재구성된다. — DESIGN §5.1·§5.5·§12.9
- MaestroNotices — 사람 면의 Maestro 알림은 사람 대상이 아닌 escalate 내용만 비우고 한도와 run 식별자는 유지한다. Maestro 결정·한도는 원인 run과 목적지를 기준으로 읽어 해결된 사건을 현재 사람 넘김으로 오인하지 않으며 상담·parent 트리거 생성을 거부하고 저장된 상담은 이력에만 남긴다. — DESIGN §12.4·§19.1
- Briefings — 브리핑 입력·run·답·오류·중복 지시는 예약 Task 아래에 영속화되고 일반 Goal 질의에 섞이지 않는다. — DESIGN §5.5·§12.5
- DesignTurns — 채팅별 turn·초안 revision·첨부·메타·run·모델 답·표시 전용 안내는 원자 기록되며 중복·잘못된 상태·취소에 다른 turn을 바꾸지 않는다. — DESIGN §12·§20.1·§20.2
- DesignDrafts — 한 대화의 초안 여럿은 `(chat_id,id)`로 각자의 revision과 Goal 연결을 유지하고, 등록 준비는 그 초안의 최신 리뷰가 끝난 현재 판본 PASS이고 그 판본으로 등록되지 않은 동안만이며 등록 중에는 직접 등록을 거부하고, 준비 판본의 직접 등록은 Goal·초안 연결과 같은 transaction에서 그 PASS 턴의 안내를 `Goal <id>를 등록했습니다. [Goal 확인](/projects).`로 바꾸되 턴의 자리·답·미읽음은 바꾸지 않고, 같은 판본의 중복 등록은 writer와 무관하게 Goal 쓰기와 함께 되돌리며 등록 판본을 읽을 수 없으면 오류로 돌려준다. 어느 대화에서든 같은 id 초안을 PASS 뒤 등록하면 기존 일반 Goal을 갱신하며 빠진 Task·deps와 다른 대화의 초안 행·기록을 유지하고, 먼저 PASS한 미등록 판본도 나중에 등록하면 이기되 같은 판본 재등록·완료 Goal·`theora-` 접두 Goal 갱신은 거부하며 실패는 Goal·Task·초안 연결을 바꾸지 않는다. Goal이 등록된 대화도 turn 수용·초안 저장·dispatch를 계속 받는다. — DESIGN §5.5·§20.1·§20.6
- ChatDelete — run 연결 미완료 턴 또는 열린 run이 있는 대화는 정지·답 저장 뒤에도 Running이 참이고 삭제를 행 변경 없이 거부하며, run 종료와 턴 완료 뒤에는 턴·첨부·초안·대화 행만 지우고 Goal·run·events와 다른 대화는 남긴다. run 없는 ready·queued 입력만 있으면 Running이 거짓이고 함께 지운다. — DESIGN §5.5·§20.1
- TelegramChatLookup — Telegram 대화 조회는 commit하지 않고 없을 때만 쓰기 잠금 안에서 하나를 만들며, ask 조회는 대화 종류와 관계없이 실행 중인 design run의 요청만 돌려주고 차단 note 조회는 design_turns의 run 집합에서 한 번씩 seq 순서로 낸다. — DESIGN §5.1·§20.1·§20.10
- DesignChatScope — 대화의 mode·folders는 저장 전에 검증하고 실패는 저장값을 바꾸지 않으며 새 대화는 설정 기본값을 복사한다. — DESIGN §5.1·§20.1
- GoalWriteTx — Goal·Task 쓰기의 transaction 변형은 바깥 transaction의 되돌림에 함께 되돌려진다. — DESIGN §5.3
- DesignQueue — 대기 입력의 순서·편집·claim은 최신 유효 snapshot만 dispatch하고 동시 입력·중단·재기동에도 수용한 입력을 잃거나 동시에 중복 dispatch하지 않는다. — DESIGN §20.1·§20.7
- NewChatChoice — new-chat 선택은 사용자 글·첨부·범위를 새 대화의 ready 입력으로 옮기고 원래 답 턴에 안내하며 재요청은 중복 생성하지 않는다. — DESIGN §20.5
- DesignDecisions — 선택 카드의 답은 질문 순서의 option id·원문 글·첨부 수와 답 글·답별 첨부를 답 턴에 원자 저장하고 동일 요청 재전송은 같은 행을 반환하고 Open 열 보충·재전송은 기존 답의 빈 구조를 채우지 않으며 첨부만인 직접 입력도 받고 해당 질문에 한 번만 적용되고 오래된 카드나 첨부 bytes를 포함해 불일치하는 요청을 거부한다. — DESIGN §12·§20.5·§20.6
- DesignProjection — 설계 progress·stream 읽기는 연결된 채팅·run의 유효 판본만 반환하고 확정된 답을 preview로 덮지 않는다. — DESIGN §20.8
- ExecutionCommands — 계약 1 실행 선택은 요청 generation·범위·선행 closure·최초 순서·프로젝트 종료의 자동시작 OFF를 함께 commit하고 stale 요청은 바꾸지 않으며, Goal 우선순위도 generation 경계에서 원자 저장하고 부적격 목록은 거부하며 끝난 Goal의 순위를 지우는 쓰기도 generation을 올린다. — DESIGN §4.2·§4.10
- ExecutionActivation — 지원 부모 냉기동 전환만 계약 1과 빈 선택·자동시작을 원자 활성화하며 자식 교체·옛 reader는 이를 초기화하거나 쓰지 못한다. — DESIGN §10·§15.1
- RunControl — 계약 0 실행 mode·target의 경쟁 쓰기는 원자 처리하고 계약 1의 개별 선택이나 비교 실행을 덮지 않는다. — DESIGN §4.2·§10
- RunApproval — 표시한 실행 요청의 승인·거부는 유효한 seq 하나에 한 번만 기록되고 이미 결정·만료·불일치한 요청에는 적용되지 않으며, 현재 넘김은 현재 막힘 뒤 최신 비-consult Maestro run의 성공한 미소진 human escalate id로 정하되 기존 사람 넘김 bool 의미를 유지한다. — DESIGN §10·§12.4
- AssistantDecisions — 비서 승인·Telegram 연결·undo 기록은 해당 turn·요청에 한 번만 귀속되며 승인 요청은 시간과 무관하게 활성 run·미답 턴에서 열려 있고 사람 결정·엔진 닫음의 경합은 먼저 확정된 기록 하나만 남겨 닫음 뒤 늦은 승인을 거부한다. — DESIGN §12
- CommitSignals — 변경 신호는 다른 연결에서 commit을 읽을 수 있는 시점에 표별로 합쳐 전달하고 rollback·연결 교체·종료의 알림 수명을 지키되 commit 훅 뒤 실패의 거짓 알림은 허용한다. — DESIGN §5.2·§15.3·§18.3
- ScreenQueries — 화면 cursor·run 머리·변경 행은 같은 읽기 snapshot으로 반환하고 취소·다른 출처의 결과를 섞지 않는다. — DESIGN §18.3
- ReadOnlyStore — 조회용 연결은 운영 schema를 바꾸거나 write하지 않으며 취소·SQL 오류를 호출자에게 돌려준다. GoalCard는 Goal·Task·edge를 한 읽기 transaction의 snapshot으로 반환하여 조회 사이 다른 연결의 Task·의존 갱신 commit에도 판본을 섞지 않는다. 설계 전달 상태는 쓰기 Open에서 초기화한 출처·상태·순서를 쓰기 조회와 같게 반환하고, 전달 상태 조회 자체는 어느 연결에서도 출처를 보충하지 않으며 빈 대화·없는 대화는 빈 결과다. 계약 읽기는 새 보드 열이 없어도 저장된 계약을 돌려주고 일부만 있는 실행 열과 없는 제어 표는 거부한다. — DESIGN §5.2·§10.4·§18.3
- RetroMetrics — 운영 지표와 attempt 장부는 지정 기간의 실행·대기·실패 근거를 보존하고 미완료·보류·비교를 성공 표본으로 꾸미지 않으며 과거 parent trigger run은 Task 대기 지표에서 제외하고 새 parent trigger 저장은 거부한다. — DESIGN §10·§12
- IssueCopies — Goal issue 번호와 닫기 결과는 경쟁 writer에도 한 사본으로 기록되며 사본 쓰기 실패가 로컬 Goal을 지우지 않는다. — DESIGN §4.3·§10
- AttemptRunsCurrentExecution — attempt 번호 조회는 interrupted만 있는 prepare 구간을 잇는 현재 실행의 run을 id 순으로 반환하며, prepare 없는 조회와 전체 조회는 모든 run을 유지한다. — DESIGN §5

## cmd/affected

- AffectedPackages — 변경 파일·문서 언급·역 import에서 영향 패키지를 결정적으로 고르고 전역 영향 파일·Go 변경의 policy 포함·조회 실패를 올바르게 처리한다. — DESIGN §6

## cmd/gatetest

- GateTestExecution — 패키지 테스트를 정해진 그룹·인자로 실행하고 목록 조회·자식 실패에서 멈추며 자식의 취소 오류도 실패로 보고한다. 프로세스 트리 종료는 gate 실행기가 맡는다. — DESIGN §3.3·§6

## cmd/structurecheck

- StructureReport — 구조 검사는 같은 입력에 결정적 진단·실제 소스 위치와 종료 코드를 내고 잘못된 옵션을 거부하며 운영 오류를 hard finding보다 우선한다. — DESIGN §3.4

## cmd/theora

- RoleConfiguration — 선택 checker의 꺼짐과 provider별 창·fallback 모델 사슬을 엔진 설정으로 옮기며 프로젝트별 checker 계약 출처를 contracts 로그로 알린다. — DESIGN §11.2·§12.1·§12.10

- EngineHost — 프로젝트 밖에서도 홈 부모·자식의 OS 잠금 하나로 등록 프로젝트를 돌리고, 중복 기동·부모만 종료된 자식 잔존·정비와의 경합을 거부하며, 정규화한 등록 프로젝트 참가·실패 격리·worker 합류 뒤 이탈·재등록·계약 0 최초 활성화·냉기동 완료 인계·공유 설정 판본·provider 대화 키를 유지하고 protocol 2 부모 아래에서는 작업 없이 끝난다. 실제 호스트의 계약 0 halt는 합류·기록·후보 정리 성공 뒤 exit 3으로 이어지고, stop·Ctrl+C는 후보를 정리한 정상 종료이며 정리 실패는 재기동 성공으로 숨기지 않는다. Theora 규칙 표지는 로컬 checkout이 아닌 통합 head tree에서 읽고 head 조회 오류를 반환한다. 다른 프로젝트 전달은 등록 이름의 대소문자를 무시하되 host가 맡은 running 대상에만 고정 두 줄·출처와 글 첨부·공유 키·기본 모델·대상 기본 mode·빈 folders로 대화를 열고 엔진을 깨우며, 자신·미등록·활성화 거부·leaving 대상에는 대화를 만들지 않는다. 같은 키는 같은 대화를 반환하고 삭제 뒤 도구 재호출은 사건 기록으로 거부하되 버튼으로 재생성한 대화는 반환하며, 첨부 검증 실패는 사건 기록까지 되돌린다. — DESIGN §4.5·§4.10·§8·§12.1·§15.1–§15.4·§15.7·§20.12
- SharedSlots — 프로젝트들의 합친 자리 취득은 한도 안에서 그룹 전체로만 이루어지고 반납은 기다리는 프로젝트를 깨우며 프로젝트 안의 우선순위 양보를 유지한다. — DESIGN §4.5
- HostReplace — 소스 프로젝트 하나만 재빌드하며 소스 인계는 기존 worker 합류 뒤 새 엔진을 깨우고, 수용한 후보와 교체 대기·3분 상한을 유지하여 모든 프로젝트의 안전 snapshot 아래 함께 교체하고, 실제 호스트 교체 결정의 시각·head는 마지막 프로젝트 snapshot 뒤에도 홈 last_restart에 남으며, 종료 취소된 호스트는 worker 합류 뒤 목록이 비어도 대기 후보를 교체로 확정하지 않는다. — DESIGN §15.4·§15.6

- LanguageNotice — 새 Telegram·받은편지함 플랫폼 문구는 현재 언어로 나오며 저장된 글은 유지하고, 이전 언어 승인 카드와 모든 지원 언어 답장을 판독하며 retro 문제 라벨·등록 채택은 언어 전환 뒤에도 유효하고 문제 라벨 없는 수정은 거부한다. — DESIGN §19.2·§19.4·§19.5·§19.8
- LanguageCli — CLI·로그인 콜백·touches 후보 안내는 현재 언어로 표시하며 프로젝트 중복의 오류 원인·HTTP 400, 목록 기록 경고의 warn 필드·지속 토스트, 다섯 언어 포트 점유 판정은 언어와 무관하게 유지한다. Task 오류 안내는 CLI·콘솔에서 번역하되 sentinel과 run 없는 tell의 exit 1·HTTP 409 및 빈 tell·answer의 exit 2·HTTP 400을 유지하고, Goal update·close 완료 문구도 현재 언어로 표시하되 기본 ko 출력과 저장값은 유지한다. — DESIGN §10
- LanguageApi — 콘솔 API의 오류·안내는 현재 언어로 표시하고 오류 상태·자격 보호·portal 오류 정체성은 유지하며 quota 창은 원문 label과 별도의 label_text 및 관측값을 반환한다. — DESIGN §18.11
- LanguageLog — en의 로그·사용량·키 계정 라벨은 사용자 글을 바꾸지 않고 번역하며 quota 저장·병합 키와 콘솔이 파싱하는 머리·실패·정상 신호는 원문을 유지하고 quota 표시는 고정 부분과 모델 기본 이름만 번역한다. — DESIGN §18.2·§18.6·§18.10
- LanguageChat — 영어 대화 목록·작성란·결정 카드·비서·받은편지함의 플랫폼 문구와 원문 리뷰 머리·정지 표식·코드 제목은 표시에서 번역하고 사람·agent 글과 결정 답·retro 상담의 원문 첫 줄 및 출처는 언어와 무관하게 유지한다. 공용 추론 표시의 접근 이름과 지원 미확인·미지원·목록 밖 안내는 번역하되 지원 시 빈 안내·저장 값·비활성을 유지하며, retro 창의 취소·모델 미선택·카드 부재는 어느 언어에서도 전송하지 않는다. — DESIGN §19.2·§20.1·§20.5·§20.9
- LanguageTables — 콘솔 t와 Go lang.Text·lang.All의 리터럴 메시지 id는 네 번역 표 모두에 있고 원문의 자리표시자(콘솔 {n}, Go fmt 동사 순서)를 지킨다. — DESIGN §18.2·§11.6
- LanguageBoard — 영어 보드·그래프·표·이름표는 사용자 글 밖의 플랫폼 문구를 번역하고 모듈 평가 시 열·상태 이름도 번역하며, 원문 병합 gate 머리와 실패 신호의 묶음·오류 판정 및 계정 종류별 삭제·연결 해제 아이콘은 언어와 무관하게 유지한다. — DESIGN §18.2·§18.4·§18.5·§18.6
- LanguageSettings — 설정 일곱 탭의 실제 본문·탭 이동, 프로젝트·사용량·비교와 프로젝트·폴더·계정·비교 대화상자의 플랫폼 문구(사용자 표시 안의 폴더 선택 안내 포함)는 현재 언어로 표시하고 quota 창·요약은 label_text를 쓰며 정상 경고 판정과 개요 표의 사용자 데이터 행은 언어와 무관하게 유지한다. 잘못된 병렬 수와 비교의 모델 미선택·중복 arm·Task 미선택은 같은 입력을 유지한 채 현재 언어 안내로 거부하고 쓰지 않는다. — DESIGN §18.2·§18.8·§18.9·§18.10
- LanguageDetail — 영어 상세 작성란·로그 제어·실행 요청·셸·토스트의 플랫폼 문구는 번역되고 사용자 글과 실행 접수·실패 판정은 그대로 남는다. — DESIGN §18.2·§18.4·§18.6·§18.7
- ConsoleLanguage — 언어 API는 다섯 코드만 저장하고 no-store 현재 사전과 언어별 HTML shell을 제공하며 접힌 지구본 목록은 부모 메뉴·트리거를 유지하고 Esc로 버튼에 돌아가며, 선택은 설정·첨부·초안 작업을 기다린 뒤 폴더 추가·삭제를 포함한 작성 여부를 확인하여 취소·실패에는 입력을 남기고 확정에는 저장·다시 읽기 뒤 초안·첨부를 지킨다. — DESIGN §18.2·§18.4·§18.9·§18.11

- HandoverNotice — 현재 넘김의 첫 분석 답·오류를 Telegram과 받은편지함에 내고 연결 seed·중복 방지·해제·삭제(앞선 알림·수신 응답의 전송 대기와 잠금 획득 뒤 송신 직전 변경 포함)를 따르며, 분석·비서 출력 답장을 원래 대화의 queue 입력으로 받아 그 답을 한 번 보내고 삭제된 대화는 재생성하지 않는다. — DESIGN §19.2·§19.4·§19.5
- HandoverChat — UI 시작 프로젝트의 현재 human escalate마다 기본 모델·범위와 고정 요청·전문 첨부를 가진 분석 대화를 Telegram 설정과 무관하게 한 번만 열고 삭제·재시작 뒤에도 사건 기록으로 재생성을 막으며, 조회 뒤 생성 전에 만료된 넘김에는 대화·턴·기록을 남기지 않고 Maestro 한도 표시를 유지한다. — DESIGN §19.1·§20.1·§20.3

- ProjectFolders — 폴더 목록은 엄격한 단일 path query로 파일·링크 없이 대소문자 무시 이름순의 이름·절대 경로와 Clean 경로·상위(뿌리는 빈 값)를 주며 빈 path는 OS 분기 없는 드라이브 목록을 준다. 상대 경로·없는 폴더·파일·누락·반복·미지·잘못 인코딩한 query를 거부한다. 새 폴더는 절대 경로 아래에 trim한 이름으로 실제 생성하며 기존 이름·빈 이름·금지 문자·끝의 점·없는/상대/파일 부모·미지 키를 디스크 변경 없이 거부하고 OS의 읽기·생성 실패는 원인 문구와 500으로 돌려준다. 두 경로의 cross-site Sec-Fetch-Site는 403이고 외부 출처의 생성 쓰기는 400이다. — DESIGN §18.11·§13.3

- ProjectPrefix — 등록 목록은 두 JSON 모양을 읽어 접두를 순서대로 자동 지정·보정하되 읽기는 파일을 쓰지 않고, 첫 변경과 새 항목 추가는 접두를 최상위 배열에 저장하며 이름을 바꿔도 접두를 유지한다; 자동값 `IT·ITI·TH·P·TT`, 저장값 유지·무효값과 중복 보정, `/project/prefix`의 공백 제거·대문자 저장과 형식·예약값·중복·없는 이름의 무쓰기 거절과 잠금 경합 POST의 400·원인 오류·파일 바이트 유지, `/api/projects`의 등록 접두·미등록 및 읽기 실패의 `G`와 출처 오류, 배열 재읽기 및 `{projects}` 구조체의 배열 해석 실패·다른 시작 문자의 형식 오류를 검증한다. — DESIGN §10.2·§18.11

- ConsoleDesignDefaultReads — 기본 모델의 설정·창 해석 실패는 저장 대화 읽기를 막지 않고 입력 검증에서만 거부하며 숨긴 모델의 능력을 창으로 쓰지 않는다. — DESIGN §20.2·§20.10
- ConsoleDesignRoomModels — 명시 선택은 새 방 생성 없이 홈 설정 디렉터리에 마지막 모델·추론·Fast로 기록되어 설정·모델 없는 방·Telegram·생략 입력의 초기값이 되고, 없거나 잘못된 기록은 reviewer 첫 항목으로 돌아가며 읽기·전송·거부는 기록을 바꾸지 않는다. 방 선택의 즉시 저장·입력·질문 답 snapshot과 저장 능력 창 검증을 지키며 파일 쓰기 실패는 500이고 이미 저장한 방 선택은 남는다. 마지막 고름이 없거나 무효이고 reviewer 첫 target이 보일 목록 밖이어도 실제 새 대화 화면의 고정 시작값 payload를 수용하며, 이후 다른 기기의 고름으로 작성 중 선택을 바꾸거나 전송으로 마지막 고름을 덮지 않는다. 창 생략 입력도 같은 reviewer target을 수용하되 다른 target·effort·tier·잘못된 창과 목록 밖 고름 저장은 거부한다. — DESIGN §11.6·§20.2·§20.10

- CLICommands — 명령은 지정된 인자·프로젝트·종료 코드로 store와 엔진 경계를 호출하고 잘못된 입력으로 상태나 잠금을 만들지 않는다. — DESIGN §10
- InstallHome — 임시 홈과 별도 프로젝트에서 홈 설정이 없어도 콘솔 역할 첫 저장·API 키 저장은 홈 config만 바꾸며 홈 config 디렉터리가 없는 MCP 첫 저장도 성공하고, project add는 project 블록만 써 홈 목록에 등록하며, 프로젝트 밖의 가짜 login은 홈 자격 저장과 등록 프로젝트 엔진 wake를 하고 홈 설정 변경은 재로딩에 보인다. — DESIGN §10.1·§10.2·§11.1·§11.6
- ProjectAdd — CLI와 콘솔 `/project/add`의 프로젝트 추가는 같은 절차(“있으면 두고 없으면 만든다”)로 이름·경로 중복·저장소·기존 설정을 검증하고 대상 초기 파일만 게시해 사용자 변경을 지키며 등록 끝에 DB를 만든다. 브랜치는 설정·HEAD에서 자동 결정하고, 있는 설정을 읽지 못하거나 `project.branch`가 비면 쓰기 전에 거부한다. `.gitignore`·gate 파일·`.theora/*` 상태 경로와 DB 파일의 링크는 쓰기 전에 거부하므로 `.theora/data`가 밖을 가리키는 프로젝트는 등록되지 않고 바깥도 바뀌지 않는다. 없는 경로는 디렉터리를 만든 뒤 실제 경로로 다시 정규화해 저장한다. unborn 저장소는 쓸 파일이 없어도 첫 commit을 만든다. remove·rename·path는 그 프로젝트의 UI 사용 중 파일 신호를 공유하며 목록을 한 잠금 아래 바꾸고 홈 엔진에 wake를 보내되 실행 중 Task는 제거·경로 변경을 막지 않으며, UI 사용 중 조건은 절차 전과 잠금 안에서 두 번 보며, `rename`의 새 이름이 비면 목록을 쓰기 전에 거부한다(이름 없는 항목은 읽기 형식 오류다). 검증 실패는 없는 경로를 만들지 않는다. 콘솔의 `/project/remove`·`/project/rename`·`/project/path`는 같은 함수를 부르고, `/api/project/inspect`는 같은 검증의 실패 줄과 `projectPlan`을 쓰기를 하지 않고 돌려준다. `TestProjectAdd`의 하위 사례가 이름 기본값·중복(다른 경로의 같은 이름)·자동 브랜치·목록 변경·사용 중 거부·사용 중 재검사·빈 이름 거부·DB·DB 링크 거부·생성 뒤 실제 경로·unborn 첫 commit·깨진 설정 거부·계획 무쓰기·출처 브랜치·`--clone`·`/project/add` 입력·목록 신호·홈 설정(명령 실행 위치와 관계없이 새 프로젝트 파일에는 `project` 블록만 쓰며 홈 설정이 없어도 만들지 않는다)·빈 디렉터리 clone·clone 실패·clone 거부·목록 쓰기 실패 뒤 경로 안내·원격 동기화·게시 순서·빈 원격 게시·무게시 등록을 덮는다. `--clone`은 없는 경로·빈 디렉터리에만 받고 받아 온 기본 브랜치를 설정의 `project.branch`로 쓰며, 기본 브랜치가 `main`·`master`가 아니거나 비어 있지 않은 디렉터리·이미 `.git`·`-`로 시작하는 주소면 Clone 전에 또는 받은 뒤 exit 2로 끝나고 디렉터리·목록은 그대로다. clone 뒤 어느 단계가 실패해도(목록 쓰기와 `project path`의 마지막 사용 중 재검사 포함) 받아 온 디렉터리는 남고 그 경로를 출력에 적으며, exit 코드는 실패 종류(검증·head 비교 exit 2, 게시 거부 등 실행 실패 exit 1)를 따른다. 실패 출력에는 주소·stderr 원문이 없고 원인 이름만 있다. `project path --clone`도 같은 절차이며, 원격이 있는 저장소의 add는 commit 전에 로컬 head와 원격 추적 head를 비교해 다르면 쓰지 않고 exit 2, 같으면 commit→`PushCommit`→로컬 CAS→설정 순으로 진행하며, 방금 clone은 fetch하지 않고, 미리 clone해 둔 빈 원격은 원격의 설정된 refspec으로 fetch한 뒤 unborn 로컬과 같음으로 보며, push 거부는 exit 1로 설정·목록을 남기지 않고, 원격이 없으면 push를 부르지 않는다. — DESIGN §10.2·§18.11
- GoalCommands — Goal 등록·갱신·닫기·issue·되돌림 요청은 CLI와 HTTP에서 같은 검증·원자성을 사용하고 issue 실패에도 로컬 Goal을 정본으로 두며, 되돌림은 done·실행 계약 1·열린 의존 Goal 없음·되돌릴 변경 있음을 검증한 뒤 실제 착륙의 조상 순서를 뒤집은 Task 사슬을 새 Goal로 등록·시작 요청하고 대상은 done으로 유지하며, CLI goal show는 같은 읽기 snapshot의 저장 카드를 goal add 형식 JSON으로 읽기 전용 출력하고 DB 부재·지원하지 않는 schema에서도 파일·표를 만들지 않는다. — DESIGN §10.1·§10.3·§10.4·§18.6·§18.11
- TaskCommands — retry·answer·tell·grant·approve는 현재 대상·질문·표시 seq를 검사하고 같은 store transaction으로 처리해 성공 뒤에만 wake한다. — DESIGN §10.4
- NumberArguments — Goal·Task 표시 번호는 재사용하지 않으며 명령 인자는 기존 slug를 우선하고 자기 프로젝트 접두를 대소문자 무시로 받아 같은 대상을 가리키되 다른 프로젝트 접두와 잘못된 접두·없는 번호는 exit 2로 상태 변경 없이 거부하고, 목록 읽기 실패의 번호 인자는 표시용 G로 판정하지 않고 exit 1로 거부하되 slug는 허용하며, CLI status·Goal 시작/종료·attempt 표는 등록 접두를 쓰고 목록 파일 없음·미등록·읽기 실패의 표시는 G를 쓴다. — DESIGN §10.1·§10.4·§10.5·§10.7
- StatusOutput — status는 미완료 중심의 Goal·Task·대기·현재 엔진·Maestro 정보를 표시하고 지정 대상·전체 조회·비교 실패를 구별하며, 바이너리·부모 revision의 통합 head 비교는 조회 출처와 무관하게 홈 source_project의 설정 브랜치로 고른 통합 head만 쓰고 소스 없음은 생략·잘못된 소스는 대체 없이 비교 오류로 표시한다. — DESIGN §10
- LogOutput — 텍스트와 원문 log는 run별 사건 순서와 원문 대화를 보존하고 잘못된 참조를 정상 대화로 출력하지 않는다. — DESIGN §10.6
- UsageOutput — 사용량·회고·attempt 명령은 지정 기간·필터의 캐시 제외 입력·전체 입력·출력과 판정 추정 비용을 구별해 보여 준다. — DESIGN §10.7·§8.5·§12.9
- GateCommand — gate 명령은 현재 tree 정의·affected·없음 규칙으로 실행하고 결과·revision·exit를 보고하며, run 시작 검사는 통합 head의 정의가 잘못되면 거부하고 없으면 INFO gate: none으로 허용한다. — DESIGN §6·§10
- UICheck — uicheck는 fixture 콘솔 화면을 정해진 수만큼 캡처해 모두 캡처한 뒤 각각 asset 하나와 질문 표로 판정을 요청하고, enabled 질문의 임계값 초과만 실패로 하며 판정 꺼짐·캡처 실패는 요청 없이, Jev 요청 오류는 요청 뒤에 SKIPPED로 통과시키되 SKIPPED도 요약과 `--out` 보고서를 남기고, calibrate는 캡처를 먼저 모두 끝낸 뒤 질문별 AUROC와 두 집합을 분리하는 임계값을 내되 양성·음성 표본은 그 질문 행의 적용 화면과 그 행의 변형에서만 만든다. 명령 초기화는 캡처 홈 격리 전에 판정 설정·자격 출처를 정해 일반 검사·보정·키 없는 URL·꺼짐을 원래 홈에서 판정하고, 캡처 API에는 원래 설정·계정·등록 목록을 노출하지 않는다. `--serve <port>`는 같은 격리 fixture를 지정 loopback 포트에 판정 요청 없이 유지하고 취소 시 닫으며 다른 플래그·잘못된 포트를 exit 2로 거부하고, 저장소의 착륙 확인 정의는 허용 명령과 fixture serve 명령·URL 형식을 지킨다. — DESIGN §14.2·§10·§11.6
- LoginAccounts — 등록 표·설정의 provider ID와 생성자 대응이 같고 추가한 키 provider도 auth 파일로 로드·요청하며, CLI는 Login인 항목만 받고 로그인·logout은 다음 계정 연결·지정 계정 해제와 엔진 알림을 한다. — DESIGN §8.1·§8.4
- AccountSelection — 요청은 역할 모델·계정 순서를 따르며 거부·모델 미지원·사용량·크레딧에 따라 같은 요청을 다음 유효 대상으로 보내고 창이 부족한 대상에는 보내지 않고, reasoning은 provider 출처·계정 전환 규칙대로 전달하며 Claude 요청·응답에만 고정 5m 캐시 시간을 붙이고 실제 송신 강도·tier를 응답에 남기며 Refresh는 마지막 계정·송신 값을 유지하고 quota 헤더 외 상태를 바꾸지 않는다. — DESIGN §8.4·§8.5
- AccountProfiles — 프로필 조회는 허용 시점·provider만 읽어 이메일·플랜·추정 갱신일을 표시하고 실패 때 이전 유효 정보를 지킨다. — DESIGN §8.5
- QuotaRefresh — 사용량은 계정별 저장 관측으로 읽고 명시 새로고침, 제한된 한도 거부 조회, 포털 세션 키 계정(Hive·Claude)의 30초 조회(세션 없는 키·OAuth 제외)를 수행해 로그아웃된 계정을 되살리지 않으며, 조회 중 도착한 30초 표시와 수동 신호는 전체 한 차례로 합쳐지고, 실패 응답이 바꾸든 쿠키도 잠근 비교 규칙 안에서 저장하되 저장 실패는 관측이 아닌 오류로 남기며, 거부된 세션의 중단 표시는 그 요청이 실제로 보낸 세션 내용이다. — DESIGN §8.5
- JudgeSettings — Jev 키 검증·토글·삭제는 비밀을 응답에 싣지 않으며 다음 판정부터 반영되고 키가 없어도 엔진은 fail-open으로 시작하며, 설정 모델의 401 외 실패는 jev-latest로 한 번 재시도한다. — DESIGN §13.2·§12.9
- SettingsReload — 저장된 유효 설정만 다음 run·admission에 전달하고 provider별 캐시 유지 켜짐은 다음 유지 시작부터 적용하며 한 판본(자기 파일과 공용 파일)을 한 번 읽어 검증하며 잘못된 새 파일은 마지막 유효 설정을 대체하지 않는다. 공용 파일이 빈·null·깨졌거나 공용 파일만 바뀌어도 변경 판정과 거부가 그 두 파일을 따른다. — DESIGN §15.5·§11.6·§4
- InPlaceBinary — 성공 후보만 같은 진입 경로에 설치하고 연속 교체·후보 없는 재시작·실제 자식 시작 실패의 비대기 정리·빠른 실패 복귀와 revision 건너뛰기를 지키며 잠금 중 정리는 건너뛰고 삭제 거부 이미지는 다음에 정리하며 빌드 엔진만 후보를 정리한다. — DESIGN §15.2·§15.4·§15.6
- EngineParent — 부모는 단일 소유·정상 종료와 전체 revision 확인 교체 수용을 지키고, 자식의 냉기동은 백업·실행 계약 활성화·선택 초기화를 수행하되 자동 교체는 실행 선택을 유지하며 선택된 Theora 하네스 파일을 읽을 수 없으면 설정 오류로 시작하지 않는다. PR 모드는 upstream·인증·GitHub 주소 확인 실패를 설정 오류로 거부하고 성공하면 명시 저장소의 Pulls만 연결하며 issue 기본 저장소는 바꾸지 않는다. — DESIGN §9.5·§10·§15.1·§15.2
- ParentSupervise — 부모는 프로젝트 Store·Maestro 없이 프로세스만 감독하고 미완료 냉기동 표시를 다음 자식에게 넘기며, 독립 상태 파일에 반복 실패·정상화·교체 실패를 남겨 자식이 수정 Goal을 한 번 등록하고 미지원 계약·protocol 자식은 재시작 안내와 exit 0으로 작업 없이 끝난다. — DESIGN §15.1·§15.2·§15.6
- ExecutionRequests — CLI·HTTP·Telegram 실행은 출처·계약·generation 경계를 공유해 요청 snapshot만 선택하고 제거된 명령이나 다른 프로젝트를 바꾸지 않는다. `POST /execution/priority`도 `/execution`과 같은 출처·`?project`·generation 경계를 지켜 순서 있는 Goal 목록을 저장하고 외부 프로젝트 출처에도 닿으며, 엔진을 새로 띄우지 않는다. 콘솔 쓰기는 `?project=<출처>`가 가리키는 프로젝트의 DB·엔진만 바꾸고 시작 프로젝트는 그대로 두며, 계약 0 Goal 등록도 홈 endpoint만 깨우고 endpoint 없음·검증 실패이면 DB 쓰기만 하며 고정 포트로 보내지 않고, 출처를 받지 않는 경로에 다른 출처를 지정하거나 모르는·반복 출처를 보내면 store를 열기 전에 400이다. — DESIGN §10.1·§15.7·§18.11·§19.5
- EngineWake — UI는 검증된 홈 endpoint 발행 뒤에만 프로젝트·SSE 수와 무관한 감시 하나로 접속하고, CLI·콘솔·목록 변경의 홈 wake와 출처별 hub는 성공한 변경과 관측을 해당 소비자에게 전달하며 실패·분리·재연결에서 닫힌 연결에 쓰지 않는다. — DESIGN §15.3·§18.3
- UILifecycle — UI 시작·정지·재시작은 listener·pid 소유와 HTTP 응답을 검사해 엔진과 독립된 수명을 유지하며, 자동 교체 계보는 UI의 시작 프로젝트가 아닌 호스트의 소스 저장소에서 확인해 같은 15초 대기를 적용하고, Shutdown 제한 초과는 WARN 후 강제로 닫아 오류 없이 정지하거나 모든 HTTP 핸들러·로그인 반환과 감시·허브·pid 정리를 마친 뒤 한 번 새 UI를 띄우고, 종료 경계 뒤 HTTP 요청·로그인은 각각 503·409로 시작 전에 거부한다. — DESIGN §3.2·§15.6·§18.9
- HTTPBoundary — 콘솔은 loopback·Host·Origin·method·JSON·크기 경계를 검사하고 읽기·쓰기 경로에 올바른 상태 코드·보안 헤더를 준다. `/project/remove`·`/project/rename`·`/project/path`도 외부 Origin을 거부하고, `/api/project/inspect`의 cross-site Sec-Fetch-Site는 403이다. `/static/<이름>`은 이름에 `/`가 없고 확장자가 `.js`·`.css`·`.txt`일 때만, 묶음 디렉터리가 있으면 그 파일을 이름순으로 구분자 없이 이어 붙인 바이트를, 없으면 그 파일을, 확장자의 MIME으로 보내고, 없는 이름·조각 경로·다른 확장자는 404다. 묶음에 조각을 더해도 이름 목록을 고치지 않고 그 조각이 이름 순서 자리에 실려 200이다. — DESIGN §18.2
- ConsoleData — 보드·상세·완료·프로젝트·사용량 API는 번호·관련 선행·범위·실행 관측을 일관되게 보여 주고 예약·닫힌·끝난 항목을 조회 계약대로 구분하며 작업 이력의 Goal 필터 라벨은 프로젝트 접두 번호와 제목을 쓴다. issue 닫기 실패는 출처별 issue 번호(없으면 0)로 전달해 화면에서 현재 Goal 접두를 붙인다. — DESIGN §10.1·§18.5·§18.6·§18.8·§19.7
- ConsoleScreen — 정상 base 뒤 한 출처의 엔진 관측 실패·복구와 실패 중 새 base도 읽을 수 있는 행을 유지하고 같은 다중 출처 SSE의 다른 출처 갱신을 끊지 않으며, 모든 출처 base·행의 engine은 그 출처의 상태이고 동일 필드 구성을 가지며, 최초 base 뒤 변경 행·로그·tables를 출처별 cursor로 보내고 재연결·busy·삭제에서도 같은 판본의 화면을 구성하며, provider 연결 표시는 프로젝트와 무관하게 홈 설정 디렉터리의 계정 파일을 센다. 대화 설정 줄의 컨텍스트 막대는 마지막 완료 요청 측정의 값·채움·색과 측정 없음·창 모름 상태를 구분해 보인다. 전달 시점 짝은 응답 중에만 상태 줄의 마지막에 있고 설정 줄 구성은 응답 여부로 바뀌지 않는다. — DESIGN §18.3·§4·§20.9
- ConsoleInbox — 모든 프로젝트의 SSE base에 출처 있는 받은편지함을 싣고 외부 항목의 처리·같은 사건 키의 dismiss는 그 프로젝트만 바꾼다. 받은편지함은 현재 사람 넘김·승인·엔진 정지·반복 실패와 정상화·회고·등록 준비 설계·소비된 착륙 확인의 실패와 사람 몫을 보여 주고 사람 대상이 아닌 Maestro escalate 본문은 빼되 한도는 남기며 Maestro가 스스로 푼 사건은 넣지 않으며 해결된 사건은 제거하고 dismiss는 다른 사건을 숨기지 않는다. 착륙 확인은 여러 줄 항목 이름을 포함한 요약·증거 폴더와 원 Goal 제목·수정 Task 이동을 제공하고 같은 run의 dismiss를 유지하며 모두 통과하면 숨긴다. 회고 카드는 창을 열 때 받은 `design_model`(없으면 reviewer 첫 항목)의 모델·추론으로 시작하며, 그대로 확정하거나 모델·추론을 바꾸면 그 선택으로 설계 상담을 열고 취소·읽기 실패·사라진 카드에는 전송하지 않으며 전송 실패에는 선택을 유지한다. — DESIGN §19.1·§19.2·§19.3
- ConsoleLog — Refresh 쌍은 본 대화에 영향을 주지 않는 `캐시 갱신` 한 행으로 보이고, 호출·결과·토큰(직전 입력 재사용률)·모델 전환·병합 gate를 해당 run에 결합해 증분 표시하고 펼친 원문·스크롤을 유지하며 다른 Task 원문은 읽지 못한다. 펼친 행의 머리줄은 한 줄로 자르지 않고 줄바꿈하며 run 제목줄의 실제 높이 바로 아래에 붙고, 그 높이를 관찰하는 소유자는 상세·원본 전환이나 로그 재그리기로 문서에서 빠진 제목줄을 더 이상 관찰하지 않으며 현재 로그의 제목줄은 계속 측정한다. 맨 아래를 보던 때만 새 로그를 따라가 그 밖에는 scrollTop과 `새 로그 n개` 안내를 지킨다. — DESIGN §18.6
- ConsoleNavigation — 콘솔의 `theora://` Markdown 표기는 허용 경로·번호·쿼리를 검사해 종류·번호 이름(명시한 링크 글은 그 글)의 내부 링크가 되고, 실제 대화 답·초안의 문단·제목·상하위 목록·인용·굵은 글·표 머리·표 칸과 Goal 요약·Task spec·brief·로그 모두 글의 프로젝트를 끝까지 따른다. 프로젝트 이름은 목록에서 대소문자 구분 없이 찾으며 다른 프로젝트일 때만 목록 이름을 앞에 붙이고, 보드·작업 이력도 그 출처 범위로 연다. 왼쪽 누름은 새로고침 없는 현재 탭 탐색으로 대화 답·목록 강조·주소·상세 실행·설정 탭·Goal 프로젝트 패널을 갱신하고, 외부 HTTPS 링크는 가로채지 않는다. 잘못된 표기·코드 칸·코드 블록은 링크가 되지 않으며 끝 문장부호·조사는 글로 남고 이름의 태그 모양 글자는 요소·속성을 만들지 않는다. escape된 따옴표·작은따옴표·꺾쇠는 주소를 끝내되 여러 쿼리의 &는 유지하며, 명시적 링크의 URL 모양 글은 강조·코드를 유지하면서 추가 링크를 만들지 않고 지정한 내부·외부 목적지로 이동한다. 그래프의 화면 상태가 done인 카드(외부 Goal 선행 포함)에만 보조기기에 숨긴 `DONE` 도장이 정확히 하나 있고 `완료` 라벨이 남으며, 실행 중으로 바꿔 `push()`하면 사라졌다가 done으로 돌아오면 하나만 다시 생기고 상태별·Goal별 표에는 도장이 없다. 그래프 카드와 상태별·Goal별 표의 Task 행은 화면 상태를 `data-status`로 갖고 running인 Task만 running 값을 쓰며 blocked는 blocked이고, 같은 Task를 일시정지·대기로 바꿔 `push()`하면 paused·pending으로 갱신되며 상태별 표는 같은 행 요소에서 바뀌고, 실행 중 행의 `selected` class와 `data-status="running"`은 공존한다. 전체 프로젝트의 상태별·Goal별 보드는 기본 OFF인 프로젝트 묶기 토글과 출처 순서의 이름·접두·개수 띠를 제공하며 토글·프로젝트 접힘은 두 보기와 새 컨트롤러에서 유지하고 잘못된 접힘 저장값은 모두 펼친다. 검색·열 필터로 빈 띠는 숨기고 단일 프로젝트·그래프에는 묶기를 보이지 않으며 접어도 같은 띠 버튼의 포커스가 남고, 묶은 상태 띠의 일괄 시작은 그 프로젝트 Task만 확인하고 scope:task로 보내 다른 프로젝트의 버튼을 잠그지 않는다. 상태별 Goal 칸·Goal 머리·그래프 외부 노드·Task 상세·Goal 필터와 issue 닫기 실패 경고는 출처별 접두를 쓰고 접두가 없으면 G를 쓴다. 경고는 프로젝트 목록만 다시 읽어도 기존 Goal 행에 새 접두를 반영한다. 프로젝트 행 메뉴의 Goal 접두 수정은 현재 값으로 열리고 한 번만 제출하며 목록 재조회 뒤 보드에 반영되고, 400이면 입력·대화상자·서버 이유가 남으며 개요에도 Goal 접두를 보인다. 열 너비를 끄는 동안 표를 다시 그려도 폭과 드래그가 이어지며 놓은 뒤 갱신에도 확정 폭이 남는다. 설계 목록은 최근 활동 순 프로젝트 접힘 그룹과 뒤따르는 빈 프로젝트 그룹을 보이고 조회 실패 프로젝트는 오류에만 남기며, 행에는 프로젝트 이름·날짜를 반복하지 않고 그룹 +로 그 출처의 새 대화를 연다. 그룹마다 5개씩 더 보되 열린 대화·답하는 중·안 읽은 답 또는 오류가 있는 대화는 늘 보이고 이미 읽은 마지막 오류만으로는 예외가 아니며, 더 보기·접기는 요청 없이 목록만 바꾸고 새 행 또는 같은 더 보기·머리로 포커스를 잇는다. 접힘은 localStorage에 기억하고 잘못된 저장값은 모두 펼침이며, 늘린 범위는 갱신·이동·접기에 남되 새 컨트롤러에서는 5로 돌아간다. 직접 진입의 새 대화 프로젝트는 보드 필터가 기본값(전체면 명시 선택 필수)이며 하단 버튼을 실제로 열어 원래 순서·값의 항목을 고르면 주소·버튼 이름·첫 전송 출처가 그 프로젝트를 따른다. 빈 항목은 보드 필터가 있으면 그 기본값, 전체면 미선택으로 돌아가 전송하지 않는다. 화살표·Home·End 후 Enter·Space로 확정하고 Esc·바깥 누름·Tab·트리거 재누름은 출처·text·Blob·선택 범위·모델·쓰기를 바꾸지 않으며 viewport 재배치도 요청하지 않는다. IME 조합 키와 닫힌 목록은 선택하지 않고 선택·Esc·바깥 누름은 현재 버튼으로 포커스를 잇되 Tab과 다른 화면의 포커스를 빼앗지 않으며 늦은 toggle도 실제 열림 상태를 따른다. 포인터의 선행 light-dismiss·뒤따르는 click·native 기본 토글 순서에서도 마우스·터치로 트리거를 다시 누르면 닫히며 출처·작성값·모델·요청은 바뀌지 않는다. 선택 이동 조회 실패는 기존 오류를 보이고 작성값을 남기며 이전 출처로 전송하지 않는다. 설계 입력·상세·stream과 기존 대화 id의 작성값·정지 대기는 출처별로 격리한다. 기존 대화의 시작 프로젝트 숫자 chat 키에 저장된 미전송 text·Blob은 새 controller에서도 그 프로젝트에만 복원·전송되고 수용 뒤 되살아나지 않는다. 새 대화의 text·Blob은 출처와 무관하게 숫자 키 0에 남고 프로젝트를 왕복해도 글·첨부 미리보기·모델·추론·Fast가 유지되며 선택한 프로젝트로 전송하고 수용 뒤 키 0에서 지운다. 새 대화는 진입·기존 대화에서 이동할 때마다 앞선 모델 저장이 끝난 뒤 설정을 읽어 `design_model`(null이면 reviewer 첫 항목)로 시작하고 다른 기기의 고름도 반영하되 작성 중 프로젝트 이동에는 다시 읽거나 선택을 바꾸지 않는다. 새 대화의 확정 전송 거절 뒤 프로젝트를 바꾸면 같은 글·첨부·모델을 새 request_id로 고른 출처에 보내고, 서버·연결 오류로 결과가 불확실하면 원래 출처·request_id·payload로 확인한다. 새 대화의 고름도 chat 0으로 저장하며, 늦은 설정 응답은 그 뒤의 화면 고름을 덮지 않고 기존 대화에서 새 대화로 갈 때 조회가 실패해도 마지막으로 안 시작값으로 입력할 수 있다. 저장 실패는 오류를 보이고 선택을 남기되 다음 새 대화 하나에만 적용하며 그다음 새 대화는 서버 값을 다시 따른다. 또한 서로 다른 출처의 설계 갱신이 겹쳐도 뒤늦은 이전 결과·오류가 최신 답·등록 준비·입력 상태를 덮지 않고, 설계 목록의 일부 실패는 읽힌 대화와 함께 빠진 출처·registry 오류를 보이며 성공 때 지운다. 이미 읽은 외부 설계 작업 기록은 숨긴 동안 놓친 호출·결과와 run 종료 뒤에도 복귀·새로고침에서 그 출처 cursor 뒤를 보충하고 중복 없이 cursor를 올리며, 겹친 상세 그리기 세대가 그 보충을 버리지 않는다. 받은편지함은 모든 출처를 구독하고 항목 처리·대화 이동·감추기를 항목 출처로 보내며 모두 읽음 실패는 실패한 출처만 되돌린다. 비서 분석 행은 등록 동작 없이 해당 출처의 `/design/<chat>`으로 이동한다. 대화에서 알림 Task를 누르면 출처·주소와 함께 Task 보드와 해당 상세로 이동하고 브라우저 뒤로 가기는 원래 대화를 다시 그리며, 보드 위의 알림 Task는 목록을 바꾸지 않고 상세만 열고 뒤로 가기는 상세를 닫는다. 열린 사용현황이 `/api/quotas` 성공으로 계정·한도 창·오류를 추가하거나 조회 실패 안내로 갱신되면 viewport 이벤트 없이 최종 내용을 배치 경계가 소비하고 선택·목록 위치·포커스를 지키며 추가 요청은 보내지 않는다. 긴 사용현황 목록을 아래까지 읽은 뒤 셸의 viewport resize·scroll이 임시 상한 확장으로 동기 layout clamp를 일으켜도 목록 위치·고른 계정·포커스는 남고 쓰지 않는다. 열 필터의 검색 결과를 다시 그리면 갱신된 목록으로 배치하고 입력·선택·쓰기를 유지한다. 열린 메뉴·열 필터의 viewport 변화는 선택·입력·요청 대상을 바꾸지 않고 Esc·바깥 누름은 트리거로 돌아가며 닫힌 표면은 포커스를 받지 않는다. 화면·상세 주소·검색·보기·정렬·페이지·포커스는 전환과 갱신 뒤 같은 출처·선택 문맥을 유지하고, 목록에서 연 Task 상세와 프로젝트 상세는 새 history 항목이며 뒤로 가기·브라우저 뒤로 가기·닫기가 그 상세를 덮던 목록으로 돌아와 출처·검색·필터·정렬·페이지·보기를 그대로 두고 선택을 풀며 포커스를 연 행(사라졌으면 같은 Task의 보이는 행, 그것도 없으면 표 스크롤 영역)이나 프로젝트의 `Goal · 개요` 버튼에 돌려주고 그 목록의 페이지 스크롤과 표·그래프 영역 위치를 각 영역 키로 되찾으며, 좁은 내용 영역이나 확대한 상세가 목록을 덮는 동안 목록은 inert이고 상세가 열린 채 목록을 다시 그려도 그대로이며, 비교 보고서에서 목록으로 돌아오면 연 행에 포커스가 가며, 셸 높이는 가시 화면 측정(무효 값·API 부재·확대에서는 CSS `100dvh`)을 따르며 그 변화가 경로·검색·입력 노드·쓰기를 바꾸지 않고, 편집 포커스 동안 아래 내비가 헤더 메뉴로 접혀 그 링크로 같은 화면에 가면 원래 내비로 돌아오며, 한 동작 이름에 처리기 하나, 한 화면 이름에 `onScreen` 등록 하나만 있고 다시 등록하면 예외이며, 등록한 화면의 제목·머리 도구 표시·그리기와 가로채는 링크가 등록값대로 동작하고 저장된 `quota` 선택이 부팅 기본값에 덮이지 않으며, 프로젝트 추가·행 메뉴의 디렉터리 바꾸기의 찾아보기는 기존 창 위에 폴더 찾기를 열어 칸 값(비면 current 프로젝트의 상위, 없으면 드라이브)에서 시작하고 시작 읽기 실패 때만 상위로 재시도한다. 드라이브부터 시작 폴더까지 사슬을 펼쳐 단계·선택 상태를 전하고 시작 행을 골라 스크롤하며, 사슬은 같은 부모 아래 이름의 정확한 일치 우선·유일한 대소문자 일치만 쓰고 조상 대소문자 차이를 정본 path에 반영한다. 정확한 Work·work는 별개 행이고 모호한 이름이나 조상 읽기 실패는 끊긴 사슬을 드라이브 뒤의 맨 위 행으로 두며 실패 이유를 보인다. 빈 시작에는 드라이브 행만 있고 고르기 전에는 선택·새 폴더가 비활성이며 드라이브도 고를 수 있다. 행 누름은 읽기 없이 고르기만 하고 펼침 표시·두 번 누름은 한 단계 읽기와 캐시된 펼치기·접기를 하며, 읽어서 빈 행은 펼침 상태를 갖지 않고 고른 자손의 조상을 접으면 그 조상을 고른다. 로딩 중 반복 누름은 읽기를 늘리지 않고 펼침 실패는 닫힌 행·이유와 다른 행·고르기를 남기며 닫힌 창의 늦은 응답은 다음 창을 덮지 않는다. 트리의 ↑·↓와 Home·End는 보이는 행 순서로 고르기·경로·포커스와 유일한 tabindex 0을 옮겨 스크롤하고, →는 한 번 읽어 펼친 뒤 첫 자식으로, ←는 접은 뒤 부모로 가며 Enter는 펼치기·접기를 한다. 조합 중·새 폴더 전송 중인 키는 고르기·펼침·요청을 바꾸지 않고 처리한 키만 기본 동작을 막는다. 새 폴더는 고른 정본 path에 두 번 누름·Enter에도 한 번만 만들고 대상을 다시 읽어 펼쳐 새 자식을 고른다. 생성 뒤 다시 읽기 실패는 이전 자식·대상 고르기·이유를 남기며 접었다 펼치면 다시 읽고, stale 재조회 중 캐시된 자식으로 키보드 이동한 뒤 실패해 접히면 부모로 선택·경로·포커스와 유일한 tabindex 0을 옮겨 이후 키 이동과 재시도를 유지하며, 생성 전 읽기의 늦은 성공·실패는 새 행·고르기·오류를 덮지 않는다. 생성 실패는 이름·트리·이유를 남긴다. 선택은 고른 정본 path로 경로 칸과 고치지 않은 이름을 채워 300ms 뒤 상태 확인을 한 번 부르고 폴더 창만 닫아 경로 칸에 포커스를 주며 취소·Esc는 칸을 바꾸지 않고 찾아보기로 돌아온다. 프로젝트 추가 대화상자는 고치지 않은 이름을 경로에서 채우고 git이 없을 때만 init/clone을 보이며 clone 주소가 없으면 보내지 않고 실패해도 입력을 지키며 진행 중 취소는 요청을 중단하고 닫고, 행 메뉴의 제거·디렉터리 바꾸기는 목록 busy 이유로 비활성이며 제거는 확인 뒤에만 목록 이름으로 보내고, 프로젝트의 프로젝트 추가를 제공하고 보드의 모든 범위에서 Goal 추가의 프로젝트 선택(기본값은 보드 범위, 전체면 필수)을 제공하며, 어느 프로젝트의 행·상세·알림 동작도 그 출처로 가고 전체 보드의 행은 Goal 번호의 프로젝트 이름 툴팁과 행 aria-label로 출처를 알리며 엔진 메뉴는 보드 필터를 따르고 전체면 프로젝트별 목록을 보이며 프로젝트 표 엔진 열의 켜기·끄기는 그 출처로 가고 출처를 받지 않는 설정 쓰기는 query를 붙이지 않으며, 같은 출처의 Task 시작과 `/execution/priority` 우선순위 변경은 하나의 실행 큐에서 앞 응답의 generation을 다음 요청에 반영하고, 설정 메뉴는 현재 탭 이름을 보이는 접힘 하나로 일곱 링크를 담고 그것을 열고 닫거나 Esc로 닫는 것이 본문을 다시 그리거나 저장하지 않으며 포커스를 트리거로 돌려주고, 메뉴에서 고른 탭과 브라우저 뒤로 가기가 탭을 옮기며 늦은 설정 응답은 그 탭과 아직 저장하지 않은 값을 지키며, 외부 자산 없이 작동하고, 스타일 조각만 바뀌면 스타일 해시만, JS 조각만 바뀌면 페이지 해시만 바뀐다. 내용을 교체하는 영역의 포커스는 같은 키 요소 → 남은 키 조상 → 화면의 대체 대상 순으로 돌아오며, 그린 뒤 붙은 속성은 식별에 쓰지 않는다. 이 계약의 브라우저 검사는 준비만 담아 import하는 것만으로는 아무 단언도 돌리지 않는 `console_dom_fixture.mjs`와, 각자 자기 상태를 부팅하는 기능별 `console_route_<기능>_test.mjs` 시나리오가 준비 디렉터리에 놓인 이름순으로 모두 돌며(시나리오 파일을 더해도 Go 목록을 고치지 않는다), 한 시나리오의 `PASS` 줄은 다른 검사를 돌릴 때 함께 찍히지 않는다. — DESIGN §18.3·§18.4·§18.5·§18.6·§18.7·§18.8·§18.9·§18.11·§20.9
- ConsoleTheme — 팔레트가 열린 채 viewport가 바뀌어도 부분 입력·선택 범위·포커스가 남고, Esc는 안쪽 표면에서 소비되며 닫힌 입력은 포커스를 받지 않고 교체된 현재 트리거로 돌아간다. 테마 탭은 토큰마다 자동·섞기·직접 값을 즉시 적용하고 저장한 테마를 팝오버와 재방문에 유지하며 지운 테마가 선택 중이면 그 바탕 테마로 돌아간다. 편집 중에 설정 메뉴를 열고 닫거나 가시 화면·폭이 바뀌어도 편집 맵·이름 입력의 값과 선택 범위·포커스는 남고 메뉴를 닫아도 저장한 테마로 되돌리지 않는다. — DESIGN §18.9
- LanguageTheme — 영어 테마 패널·편집기·샘플과 동적 팔레트·순환·복사·삭제 문구는 사용자 이름을 바꾸지 않고 번역하며 실제 공통 표·로그 칩을 쓴 샘플의 오류 표시 항목은 ko와 같다. — DESIGN §18.2·§18.9
- ThemeContrast — 테마 블록 28개는 파생 규칙을 같은 수식으로 풀어 모든 scheme에서 §3.9 조합을 만족한다. — UI 표준 §3.1·§3.9
- ConsoleTables — 공통 표 틀의 폭은 사용자 폭·구성별 잰 폭·표별 영역 폭·제스처에서 계산하고, 같은 구성과 영역의 새 DOM에도 작업 폭과 드래그가 이어지며 다른 영역의 같은 구성 표는 자기 영역에 맞춘다. 경계는 왼쪽 열을 손 방향으로 바꾸고, 오른쪽 남는 폭 열(없으면 바로 오른쪽 열)이 바닥까지 내주면 표 안 가로 스크롤로 넘치며, 줄일 때는 넘친 폭부터 줄이고 왼쪽 열 최소 폭에서만 멈추며 상한은 없다. Home은 최소 폭, End는 흡수 열 바닥 지점이고 aria 최대는 현재 폭과 End 중 큰 값이며, 취소는 사용자 폭을 바꾸지 않는다. 확정은 모든 열을 사용자 폭으로 기억하여 같은 영역 재그리기에 그대로이고 넓어지면 남는 폭 열만 늘며 좁아져도 줄지 않는다. 모든 표 머리는 기본 → 첫 방향 → 반대 → 기본의 세 상태를 돌며, 그 상태는 다시 그리는 갱신·칸만 바꾸는 갱신 뒤에도 남고 페이지 메모리에만 둔다. 칸만 바꾸는 갱신은 행이 이미 그 순서면 행을 옮기지 않고, 행을 옮겨야 할 때도 그 안의 조작에서 잃은 포커스를 같은 요소로 돌려준다. 저장 열은 고정 구성 표에서 localStorage에, 가변 구성 표에서 페이지 메모리에 두고 남는 폭 열·역할 provider 같은 비저장 열은 페이지 메모리에만 두며, 유한한 수이고 최소 폭 이상이면 2000을 넘겨도 읽는다. 같은 이름의 서로 다른 열 구성은 정의·정렬·폭이 서로 섞이지 않으며 Markdown은 머리 글자도 구분한다. 연결된 영역의 scroll 이벤트에서 보관한 숫자를 표 id(없으면 일반 표 구성 키)로 교체 뒤 잇고, 제거된 영역의 scrollLeft가 0이거나 뒤늦은 scroll 이벤트가 와도 보관한 위치를 잃지 않는다. Markdown id는 범위와 원문 해시라 앞에 다른 표가 끼어도 남지만 원문 변경·중복 원문은 스크롤을 초기화한다. HTML에는 폭과 aria 현재/최대 값이 없어 사용자 폭 변화가 같은 데이터의 HTML을 바꾸지 않는다. 반복 재그리기로 제거한 표는 수거 가능하고 스크롤 영역 관찰도 해제된다. Goal 접기·열 필터·포인터와 키보드의 같은 결과는 그대로다. 바닥은 최소 폭과 전체 머리 폭 중 큰 값이며 상한이 없고, 자동 고정 열은 바닥과 내용 폭(올림, 320 상한) 중 큰 폭으로 시작하여 바닥까지의 여유에 비례해 줄어들며, 남는 폭 열은 바닥·사용자 폭·나머지 중 큰 폭을 받는다. 잰 폭은 구성별 한 번만 재며 사용량 표는 캐시 적중을 보인다. — DESIGN §18.4·§18.5·§18.8·§18.9
- ConsoleGraph — 그래프는 직접 의존·파일 대기와 프로젝트 경계를 표시하고 비동기 결과가 최신 화면만 갱신하며 노드 조작은 원 Task 상세로 이어지고, 상세를 뒤로·닫기로 닫거나 브라우저 뒤로로 돌아오면 그래프는 상세를 연 그 표시 Goal의 노드 선택 강조와 포커스, 그리고 영역별로 키가 유지된 스크롤 위치를 지킨다. — DESIGN §18.5
- ConsoleExecution — 공유 엔진 기동 뒤에도 각 프로젝트의 generation을 독립 검증하여 첫 프로젝트의 참가 실패·준비 중 취소가 다른 프로젝트의 유효 요청을 거부하지 않고 오래된 요청은 계속 거부한다. 상태별 열은 Goal·Task·진행·동작이고 Task 칸은 번호·제목을 함께 보이며 기본은 접두·Goal seq·Task seq 오름차순이다. Goal별 열과 ID 기본 오름차순은 그대로다. Task·Goal·프로젝트 실행 조작은 실제 요청 대상의 pending·실패·종료 중 상태를 유지하고, 응답의 접수는 HTTP 성공이 아니라 출처가 맞는 응답의 `accepted`로 판정해 접수·거부·미확인·미전송을 구분하며(출처가 없는 오류 본문은 그 오류 문구를 원인으로 남긴다) `accepted:true`와 오류가 함께 온 경우도 접수로 세고 그 행의 대기를 유지하고, 성공 응답의 pending은 그 행의 generation이 응답에 닿을 때까지 남으며, 확정된 일괄 목록은 첫 전송 전에 전체 고정 키를 예약해 아직 보내지 않은 대상의 개별 클릭과 다른 일괄 요청을 막고 자기 전송은 막지 않으며, 각 대상을 보내기 직전에 그 행 제어의 generation을 출처 최근 값으로 반영하고, 첫 실패에서 뒤의 전송을 멈추고 미전송 예약을 풀며, 출처별 최근 generation으로 직렬 전송하고 행 열기·다른 출처 조작과 섞이지 않는다. 보드의 우선순위는 모든 보기·프로젝트 범위에서 머리 토글로 여는 오른쪽 패널의 프로젝트별 묶음이며 넣은 열린 일반 Goal만 순위 순으로 보이고 Goal 머리의 `우선 n` 칩은 전체 범위에서도 보인다. Goal 머리의 넣기·빼기와 묶음 안 드래그·Alt+↑/↓는 해당 출처의 전체 목록을 즉시 저장하고 응답까지 그 묶음과 같은 출처 머리 버튼만 비활성화한다. 다른 프로젝트로의 드롭과 취소 드래그는 쓰지 않으며 계약 1이 아닌 묶음은 제어 불가·비활성이고 머리 넣기 버튼이 없다. 성공 응답이 SSE보다 먼저 와도 그 generation의 서버 행이 올 때까지 접수된 순서로 연속 편집하며 행·손잡이에서 시작한 Alt 이동은 같은 Goal에 포커스를 남긴다. 단일 프로젝트의 마지막 빼기는 응답·SSE 뒤에도 제목 포커스를 지키고, Goal 머리 조작은 저장 중 같은 Goal 접기 버튼으로 포커스를 잇고 활성 머리·패널 조작의 포커스도 SSE 재그리기에 남는다. 거부·전송 실패는 오류와 함께 서버 순서로 돌아가고 generation 충돌은 최신 행을 읽으며 패널이 닫힌 첫 넣기 거부도 서버 이유를 토스트로 알린다. Task 상세가 우선순위 패널을 대체했다 닫기·브라우저 뒤로로 돌아오면 패널이 다시 보이고 활성 분할 목록의 연 행 또는 목록이 inert일 때 패널 제목으로 포커스를 반환한다. 패널 닫기는 머리 토글 또는 접힌 도구의 더 보기로 포커스를 반환하고 다른 화면을 왕복해도 열림을 기억한다. 상태별 보드의 실행 중·대기 묶음 머리 `정지`·`시작`은 그 보드의 필터 결과(프로젝트·검색·Goal 열 필터·실행 중 칩·화면 상태)에서 고른 대상만 확인창에 고정해 `scope:task`로 보내며, 접힘·칩·상세 선택을 바꾸지 않고 취소·Esc·빈 대상·계약 1 없는 출처·확인 중 바뀐 대상은 전송 0건이며, 예약 Goal(`theora-*`)·닫힌 Goal 행은 행 버튼과 같이 목록에서 빠지고 계약 1이 아닌 출처의 실행 중 행은 이유를 붙여 보이므로 조용히 일부만 처리하지 않으며, 첫 전송 전 잠금과 부분 결과는 보기 이동·재그리기를 넘어 남는다. — DESIGN §18.5·§18.7
- ConsoleSettings — 계정 표의 한도 줄은 라벨·리셋·사용률 순서의 막대와 표시 칩 자리 둘로 구성하고, 긴 라벨의 전체 이름 툴팁·포커스와 막대의 색 판정을 지키며 `accountQuotas()` 뒤 CSSOM `--used`가 `data-used`와 같다. `건너뜀`·`크레딧`은 막대 밖 칩 자리에 둔다. 비교 dialog의 모델 목록에서 Tab으로 다른 필드로 나간 뒤 Esc를 눌러도 목록만 닫히고 폼·미저장 입력·트리거 포커스는 남는다. 열린 역할 모델 목록의 후보가 늘어도 최종 목록으로 다시 배치하고 고른 모델 포커스와 쓰기 수를 유지한다. 열린 역할 모델 목록·사용 모델 편집의 viewport 변화는 선택·부분 입력·포커스와 원래 저장 대상을 지킨다. 역할·사용 모델·계정 순서·limits(병렬 수와 50–95% 압축 시작 bar)·provider별 Keep Alive 토글 편집은 유효한 값만 직렬 자동 저장하고 revision 충돌 때 최신 파일로 돌아가며 편집·드래그 도중 임시 순서를 저장하지 않는다. 캐시 유지는 알려진 provider의 boolean 객체 전체를 저장하고 생략은 Claude만 켜짐이며 다른 아는 키 원문을 보존하고 잘못된 형태·provider·값을 거부한다. 토글은 provider 이름과 aria-pressed로 대상을 알리고 전체 map을 직렬 자동 저장한다. 실행 설정은 최대 병렬작업 허용 설정값·작업/대화 압축 타이밍·프롬프트 캐시 세 카드이며 병렬 수 입력도 같은 접근 이름을 갖는다. 캐시 통계는 인자 없이 최근 7일만 읽고(3일 전 응답 포함·24일 전 제외) query 인자는 모두 거부한다. provider별 그룹 안의 모델 행은 효과(절약·더 씀·미상), 여섯 원인의 끊김 합, 평균 재입력, 0이 아닌 원인만 횟수 내림차순 칩으로 보이며 빈 그룹은 최근 7일 기록 없음이다. 서버의 입력 토큰 환산 효과는 모델별 읽기·쓰기 배수로 본 응답과 캐시 유지 비용 및 살린 캐시를 비교하고, ka_reads 0·모르는 단가·분모 0은 null이다. 집계 시작은 input 비용 키가 있는 모델 통계 행을 가진 가장 이른 시작(기간 밖도 포함)을 주고 옛 비용 없는 행은 행·시작 모두에서 제외하며 그런 행뿐이면 null이다. 표는 탭 진입 때만 읽고 같은 방문의 재표시에서는 재조회하지 않으며 앞선 방문의 늦은 성공·실패는 현재 표를 덮지 않는다. 통계의 늦은 성공·실패 뒤에도 같은 provider 토글의 포커스가 남고, 표의 정렬 머리·열 경계·스크롤 영역에 둔 포커스도 교체 뒤 같은 대상으로 이어진다. 빈 그룹에도 집계 시작과 5분 만료 가정 안내를 남기고 읽기 실패를 0이나 빈 기록으로 숨기지 않는다. 충돌 뒤 다시 읽은 저장 능력은 조회 항목과 섞이지 않아 provider가 준 창이 있는 모델에는 창 편집 버튼이 없고 provider 값이 계속 저장 본문 창이 된다. Role·모델 탭의 위 `사용 모델` 절은 기본 접힘이며 머리의 접기 버튼이 펼침 상태·이름을 알리고 설명·찾기 줄·표·빈 결과 안내를 함께 숨기되 저장 오류는 보이며, 접기 조작은 재표시·저장 없이 열린 편집 popover를 닫고 편집 값을 지킨다. 펼침은 페이지 메모리에만 남아 탭 재진입과 목록·설정 재표시에도 유지한다. 아래 `역할별 모델` 절은 제목·설명과 역할 표를 담고 절 자체는 접지 않으며 역할 그룹은 기본 펼침이다. 사용 모델 표는 provider 묶음별 `tbody`·머리와 `고른 수 / 전체 수`를 보이며, `쓰는 모델만`(기본 켜짐)과 대소문자 무시 찾기가 행을 좁히고 일치 없는 묶음은 머리까지 숨기며 모두 걸리면 `일치하는 모델 없음`을 보이고 빈 찾기에서는 어떤 묶음도 숨기지 않는다. 재표시는 찾기 값·글자 커서·선택 범위·두 메모리 상태를 유지한다. 같은 입력에서 사용 모델 표·편집 버튼·popover·저장 본문의 창·강도·Fast 판정은 일치한다. provider가 주지 않은 창·강도만 칸 버튼으로 popover를 열어 값을 적고, popover의 `창 측정`·`강도 측정`은 누른 항목 하나만 `/settings/models/measure`로 물어 돌아온 값을 편집 값처럼 자동 저장하며, 도는 동안 입력·버튼을 비활성하고 닫으면 요청을 취소하며 실패는 `측정 실패 (<오류>)`로 남긴다. 역할 표는 착륙 확인(checker)을 포함한 일곱 역할 묶음별 `tbody`·그룹 머리(접기·이름·설명·상속 안내·모델 수·저장 표시·모델 추가)와 저장 배열 순서의 `tr[data-role-row]`를 그리고, 선택 checker의 모델 선택·추가·끄기와 maestro 부분 상속도 같은 저장·충돌 경계를 따르며, 모든 편집은 그 역할의 초안 배열을 바꿔 그 `tbody`만 다시 그린 뒤 역할별 자동 저장을 하며 화면 DOM 순서는 저장에 쓰지 않는다. 순서 바꾸기는 기본 순서에서 같은 역할 안에서만 받고 정렬 중에는 드래그·Alt+↑/↓·메뉴 위로/아래로·터치 손잡이를 모두 막아 안내 글자를 바꾼다. 터치 행 본문·열 경계·강도 슬라이더의 pointer는 계정 `/provider/order`와 역할 배열 순서를 바꾸지 않고, 터치 순서 이동 손잡이의 drop만 그 순서를 보내며, 정렬 중·pointercancel·드래그 손잡이의 capture 상실은 드래그 전 순서를 유지하고 저장하지 않는다. 손잡이 아이콘 자식에서 touch를 시작해 암묵적 capture가 손잡이로 정상 이전되면 취소하지 않고 drop의 계정·역할 순서를 저장한다. 마우스 행 드래그·Alt+위/아래·역할 메뉴 이동은 그대로다. 강도 목록이 없는 모델은 단계 대신 현재 값과 `지원 미확인`·`강도 미지원`만 보이고, 목록이 하나뿐이어도 그 값으로 저장 값을 바꿀 수 있으며, 사용 모델 저장이 성공해 어떤 역할이 쓰는 모델의 저장 창·강도가 달라지면 그 역할의 행만 다시 그려 새 값을 보이고 다른 역할의 행은 그대로 둔다. 보낸 배열과 현재 배열이 같은 동안에만 `roles.<역할>[<n>]` 오류를 그 행에 남기고, 그 사이 배열이 바뀌었으면 역할 저장 표시에만 남긴다. 설정 writer는 홈 `~/.theora/config`의 파일을 바꾸고 revision은 홈 설정 파일의 hash이며 프로젝트 파일은 그대로 둔다. 좁은 설정 메뉴는 현재 탭 이름을 보이는 접힘 하나와 일곱 링크로 그려지고, 열고 닫거나 Esc로 닫는 조작이 폼을 다시 그리거나 POST를 보내지 않으며 닫힐 때 포커스가 트리거로 돌아가고, 실제 변경만 기존 자동 저장 큐로 저장되며, 명시적 저장 폼에 아직 저장하지 않은 입력이 있으면(입력 이벤트가 아니라 지금 본문 값과 마지막으로 그린 값의 비교로 판단하며, 버튼으로 지운 작업 폴더 줄과 별도 즉시 저장 뒤 남은 이름 변경을 포함하고, 입력을 취소해 그린 값으로 되돌리면 다음 응답을 다시 그린다) 늦은 설정 응답이 그 탭의 입력 값과 포커스를 지키고, 응답은 설정 상태에는 반영되어 다음 저장·그리기가 그것을 읽으며, 그 폼을 다시 그리는 동작(그 폼의 저장·탭 이동·주소 변경)이 기준값을 새로 잡아 그때 받아들인 값(예: 키를 저장한 뒤 `키 있음`과 활성 삭제 버튼)을 보인다. 이 계약의 브라우저 검사는 계정·설정 응답과 DOM 준비를 담은 `console_account_setup.mjs`와, 각자 준비를 다시 한 뒤 자기 단언만 하는 기능별 `console_account_<기능>_test.mjs` 시나리오가 준비 디렉터리에 놓인 이름순으로 모두 돈다(시나리오 파일을 더해도 Go 목록을 고치지 않는다). — DESIGN §18.9·§11.6·§4
- SavedModelChoices — 대화·비교 후보와 입력 검증은 저장된 보일 모델·능력만 쓰며 provider 조회와 역할 모델 합집합에 의존하지 않는다. — DESIGN §8.3·§18.9·§20.2
- ConsoleModels — 모델 후보·창·capability의 확인됨·미확인·실패를 구별해 제공하고 저장한 설정을 추측한 지원값으로 지우거나 낮추지 않는다. `/settings/models/measure`는 `{provider,model,window,efforts}`로 요청한 항목만 첫 계정으로 재어 `{context_tokens,reasoning_efforts,window_error,efforts_error}`를 돌려주며(한 항목이 실패해도 다른 항목은 돌려줌) 설정 파일을 쓰지 않고 NoRefresh로 보내며(만료된 토큰은 갱신 없이 측정 오류) 한 번에 하나만 돌리되(동시 측정은 provider에 겹치지 않음) 기다리는 요청이 취소되면 그 요청만 끝난다. — DESIGN §8.3·§18.9
- ConsoleAccounts — API·events snapshot은 같은 등록 순서의 providers를 주고 Login·Key 허용과 공용 Client의 키 확인·헤더·저장을 따르며, 계정은 자기 한도·크레딧·플랜·토큰 갱신 상태를 표시하고 포털 세션 키 계정(Hive·Claude)을 조회 대상으로 세고 OAuth의 인접 세션 파일은 무시하되 세션 파일 이름은 계정으로 세지 않으며, 연결·해제·순서 변경은 지정 계정에만 적용된다. — DESIGN §8.4·§8.5·§18.9
- PortalBrowser — 포털 로그인은 기본 브라우저가 Chrome이면 Chrome, 아니면 Edge를 자동화 플래그 없이 전용 프로필로 열고, 창이 닫힌 뒤 같은 프로필의 쿠키를 CDP로 읽으며 1MiB까지의 단일 응답 frame을 받고, 어느 경로로 끝나도 띄운 브라우저를 남기지 않으며 오류에 프로필 경로·응답 본문을 담지 않는다. — DESIGN §8.1·§13
- PortalLogin — 설정의 포털 로그인은 포털 세션 키 계정(Hive·Claude)마다 하나만 진행하며 provider 표의 주소·쿠키 host·조직 조회를 따르고, Claude는 첫 잔액으로 키 조직 접근을 확인해 403·404면 저장하지 않으며 무응답도 ctx 종료에 pending·잠금을 풀고, 결과를 계정 행 상태와 login 신호로 알리며 키 삭제는 포털 세션과 프로필을 함께 지운다. — DESIGN §8.1·§18.9
- GoalIssueSync — goal issue는 기존 issue도 현재 등록된 Goal 본문과 checklist로 갱신하며 실패를 보고한다. — DESIGN §20.6
- ConsoleDesign — 목록은 모든 프로젝트의 대화를 출처와 함께 모으고 외부 출처의 상세·첨부·턴 stream은 그 DB와 변경 신호만 읽으며 새 입력은 그 출처에만 저장한다. 결정 카드 답은 덧붙인 글·답별 첨부를 16 MiB 본문까지 받고 상세·첨부 GET으로 원 bytes를 제공하며 본문 초과·최상위 첨부·MIME 오류는 질문 소비 없이 400으로 거부한다. 대화는 첨부·선택·대기 입력·중단·steer·preview·초안별 판본과 등록 결과를 구별하고 등록 뒤에도 입력을 받고 등록 준비인 판본을 모델 없이 등록하며 준비가 아니면 409로 거부하고, 오래된 응답으로 편집이나 최신 결정을 덮지 않는다. — DESIGN §12·§20
- ConsoleDesignUnread — 출처별 base와 시작 프로젝트 snapshot의 design_unread는 그 프로젝트의 정상 답+오류 수 맵이며 읽음 뒤 해당 출처만 비고, 대화 목록은 시각·글자 상태 배지 대신 접근 이름 있는 spinner/triangle과 열린 (출처, 대화)를 뺀 합산 숫자 하나를 보이고 Telegram 배지는 유지하며, 사이드바·아래 탐색의 대화 숫자는 어느 화면에서든 모든 출처 합에서 열린 대화만 빼서 push·탐색으로 갱신되고 0이면 숨으며 링크 aria-label을 지우고, 보이는 탭에서 본문이 보인 대화의 미읽음 턴만 `/design/read`로 읽음이 되며 숨긴 탭·떠난 대화·좁은 화면에서 목록이나 초안에 가린 본문의 그리기는 읽음으로 저장하지 않고 본문 복귀 뒤 본 그 턴만 보낸다. — DESIGN §18.3·§18.11·§20.9·§20.10
- ConsoleChat — 한 대화 화면·API는 시간과 무관하게 열린 승인 카드를 pending·결정 200, 닫음 기록이 있는 카드를 expired·결정 410으로 처리하고 진행 타이머가 돌아도 승인 버튼이 동작하며 모든 종류의 turn에 승인·차단·되돌림과 여러 초안을 표시하며 표시 본문과 JSON 복사에 같은 열린 초안을 쓰고 등록 준비 초안의 등록 버튼으로 표시 중인 판본을 등록하며 콘솔 대화 복사·Telegram 생성/재생성과 범위·기본값 변경을 직렬화하고 대화별 범위·합집합 라벨·삭제 충돌·압축 요청·문맥 초기화 및 끄기 없는 공유 설정을 적용한다. 목록·상세의 running은 정지 뒤 run 정리까지 참이고 삭제는 같은 동안 409와 중지 안내로 거부되며 run 종료 뒤 삭제할 수 있다. 공용 기본값에서 폴더를 제거해도 다른 등록 프로젝트 대화가 쓰면 Low 라벨을 유지하고 마지막 대화가 놓을 때만 해제한다. 모델 선택 목록은 첫 열림·검색 결과 변경·짧게 필터한 뒤 재열림에서 배치 경계가 현재 렌더된 선택지를 소비하며 검색·활성 옵션을 지킨다. 원래 DOM의 top-layer popover에서 검색·키보드 선택·이벤트 위임을 유지하며 열린 표면의 viewport 변화는 입력·선택·대상을 지킨다. 이 검사는 실제 셸의 visualViewport resize·scroll listener와 대화 controller를 함께 실행하여 검색어·활성 옵션·작성 선택과 실패 dialog의 폼·오류·원래 chat 재확정 payload를 확인한다. 새 대화의 저장 범위는 실제 쓰기 도구에 전달되며 대화 머리·목록 행 메뉴는 같은 설정·압축·초기화·삭제 동작과 공통 키 탐색·포커스 복귀·취소·확정을 따른다. 열린 행 메뉴에서 폭 변경이나 목록 닫기로 소유 목록이 숨겨지면 메뉴도 닫혀 숨은 대상의 동작을 받지 않고 보이는 곳으로 포커스가 돌아온다. 행 링크와 메뉴 버튼은 형제이며 다른 출처 행의 삭제는 그 출처에 한 번 보내고 이동 없이 열린 작성 text를 유지하며, 열린 대화 삭제만 /design으로 이동한다. 행·머리의 running 삭제는 비활성 접근 상태·툴팁과 누를 때의 info 토스트로 이유를 알리고 확인 창·요청을 만들지 않으며, 확인 뒤 409면 서버 문구를 창 안에 남긴다. 좁은 화면은 본문·목록·초안 중 하나만 조작 가능하고 나머지는 숨김·inert이며, 목록·초안을 열고 돌아와도 작성 text·Blob·선택 범위·목록 위치가 남고 포커스는 연 트리거나 대화 입력으로 돌아간다. 지금 열린 대화·새 대화를 다시 골라도 본문으로 돌아오지만 스스로 고르지 않은 재그리기는 열린 패널을 바꾸지 않고, 전환 실패로 본문과 입력부가 비면 목록을 남겨 그 안에서 같은 대화를 다시 고를 수 있다. 모델·추론 도구·대화 누적 사용량·턴별 모델·토큰 상세는 좁은 화면에서 각자의 펼침에 접혀 보조 공간을 줄이고, 펼치고 접는 것만으로는 모델 저장을 보내지 않는다. 펼침 상태는 DOM을 다시 만드는 모든 그리기 경로에서 다시 적용되고 포커스는 교체 전 트리거에서 읽어 새 트리거로 옮긴다. 폭 변화·같은 대화의 재그리기·전송 수용 뒤 상세 GET 실패에도 열어 둔 펼침·작성 text·Blob·선택 범위·읽기 anchor가 남고 사라진 턴의 펼침은 지운다. IME 조합 중에는 키·send가 전송하지 않고 조합 종료가 스스로 전송하지 않는다. 응답 중인 대화 칸의 첫 Esc는 1초짜리 status 안내를 보이고 event.timeStamp 기준 1초 안의 두 번째 별도 누름만 기존 중지 요청을 한 번 보낸다. 자동 반복은 셈·시각·안내·중지에 쓰지 않으며, 길게 눌러도 안내를 늘리거나 다시 띄우지 않는다. 조합 중·이미 소비된 키·열린 popover/dialog·응답 없음·정지 대기·전송 중에는 세지 않고, 대화 이동·응답 종료에는 셈과 안내를 지운다. 전송이 거절되면 같은 IndexedDB를 읽는 새 controller에서도 그 text와 Blob이 남고 빈 입력은 여전히 거절된다. 다른 프로젝트로 보내기는 저장된 원본 답만 고정 두 줄과 출처·답 전문 첨부로 대상의 기본 모델·기본 mode·빈 folders 새 대화에 수용하고, 안내만 있는 답·없는 턴·미등록/같은 대상·미지 필드는 생성 없이 거부한다. 안정된 request_id의 재요청은 이름 변경·동시 전송에도 같은 대화를 반환하며, HTTP 재요청은 대상 설정·기본 모델을 읽지 못해도 이미 수용한 대화를 반환하고 받은 대화 삭제 뒤에는 새로 만든다. 입력 필드·같은 대상·빈 원본 답의 세 검증 오류는 지원하는 다섯 언어로 표시하되 고정 첫 입력은 번역하지 않는다. 프로젝트 이름에 줄바꿈·지시문이 있어도 첫 입력은 고정이며 기존 handover의 삭제 뒤 재생성 금지를 유지한다. DOM은 forwardable이 참인 답에만 버튼을 보이고 현재 출처를 뺀 목록을 쓰며 성공 뒤 대상 대화로 이동한다. — DESIGN §11.5·§18.9·§18.11·§20.9·§20.12
- AssistantAvatar — 비서 사진은 PNG·JPEG·WebP 1 MiB 이하만 저장하고 sniff한 형식·nosniff로 읽으며 명시적 삭제 뒤에는 없고 공유 설정 저장·거부는 사진을 지우지 않는다 — DESIGN §18.11
- ConsoleMCP — MCP 연결·preset·자격 편집은 비밀을 snapshot에 싣지 않고 손상 파일·오류 때 기존 유효 설정을 지킨다. — DESIGN §7.3·§13.5·§18.9
- ConsoleEngine — parent_restart_required 관측이면 꺼짐과 함께 엔진 재기동 필요를 메뉴에 보인다. /run/goal은 계약 0·1 모두 일반 Goal을 DB·wake 효과 없이 거부하고 비교 Goal과 계약 0 CLI 동작은 유지하며, 정상 base 뒤 엔진 관측 실패·복구도 같은 SSE 경로로 메뉴·행·조작을 갱신하며 엔진 관측 실패는 출처별 진단으로 남고 읽을 수 있는 보드 행·개수·실행 관측을 숨기거나 상태를 추정한 엔진 조작을 제공하지 않으며, 부모가 UI를 띄울 때 홈 설정 유무와 무관하게 명령의 시작 프로젝트를 dispatch·Store·대화 문맥으로 유지하며, 엔진 메뉴는 보드 필터와 무관한 홈 엔진 하나의 켜기·끄기·UI 재시작과 맡지 못함·내보내는 중 프로젝트의 이름·사유를 보이고 제거 확인에는 실행 중 Task 수가 나타나며, 실행 선택은 홈 엔진의 해당 프로젝트 참가 상태로 준비를 판정하고, next_ready는 화면 출처와 무관하게 홈 source_project에서 UI revision과 installed의 계보를 검사하고 소스 없음·잘못된 경로·git 실패에는 다른 저장소를 대신 쓰지 않으며, 엔진 사건 알림은 부모의 종료 코드 0·3을 정상으로 분류하여 중간 재시작 관측이 있거나 합쳐진 SSE 교체도 오류 대신 완료 안내로 보이고 실제 실패 코드는 출처별 중복 없는 오류로 남기며, 엔진 메뉴·교체·UI 재시작·오류 토스트는 접수와 실제 완료를 구별해 관측이 바뀔 때까지 진행 상태를 유지하며, 홈 엔진 POST를 기다리는 동안 SSE가 표를 교체한 뒤 409·500·연결 오류로 실패해도 현재 메뉴·표의 대기를 해제하고 같은 엔진 동작을 재시도하며, 등록 준비 알림의 형제 버튼은 대화 이동과 판본 등록을 구별하고 등록 성공·충돌·warning을 알리고 초안 변경 알림은 열린 대화를 다시 읽는다. — DESIGN §18.4·§15.6·§19.2·§20.9
- ConsoleQuota — 사용현황은 계정별 실제 관측과 리셋을 표시하고 갱신 중에도 선택·스크롤·펼침을 유지하며 API 키를 구독 한도로 조회하지 않는다. 한도 창 하나는 라벨·리셋·사용률 순서의 세 자식을 가진 막대 하나이며, 라벨은 전체 이름 툴팁과 키보드 포커스를 제공하고 반올림·색 판정·0–100 채움 경계를 지키며 패널을 그린 뒤 CSSOM `--used`가 `data-used`와 같다. 콘솔 Markdown 표 칸의 escape된 `|`는 칸 구분이 아니라 글자로 보이며 HTTP·HTTPS 링크에는 `target="_blank" rel="noopener noreferrer"`를 붙이고 안전한 상대 링크에는 target을 붙이지 않는다. — DESIGN §18.10·§8.5·§18.6
- TelegramBinding — Telegram은 설정된 private chat만 연결해 토큰을 감추고 재연결·polling 중단·backoff를 안전하게 처리한다. — DESIGN §19.4
- TelegramNotices — 부모의 반복 실패와 정상화를 각각 사건 키별 한 번 알린다. Telegram은 사건 키별 전송 기록으로 중복을 억제하되 전송 성공 뒤 기록 전 중단의 중복은 허용하고 연결 직후 지난 이력 대신 답이 필요한 현재 질문·승인은 보내며 Maestro가 넘긴 질문의 답은 해당 Task에 전달한다. 사람 대상이 아닌 Maestro escalate 본문은 🧭·❓에서 빼고 같은 알림의 한도는 남기며 ❓는 Task 질문을 보낸다. 진행 중 Task의 tell 뒤 사람 대상(목적지 생략 포함) escalate도 🧭로 한 번 보낸다. Goal 완료 알림은 등록 프로젝트의 Goal 접두를 쓰고 미등록 프로젝트는 G로 표시한다. 알림 검사·전송은 설정 잠금 밖에서 그 순간의 토큰·chat과 세션으로 하고, 사건 키 전송과 기록·답장 처리는 한 전송 잠금으로 순서를 지키며 세션이 바뀌면 진행 중 전송을 취소하고 남은 후보를 보내지 않고 늦은 실패는 토큰 거부 표시를 덮지 않는다. — DESIGN §19.1·§19.4·§19.5
- TelegramConversation — Telegram 답장은 Task 질문·브리핑의 원래 요청에 적용하고 대화 답·안내와 승인 카드의 내용을 표시하며, `항상` 답장의 허용 규칙은 홈 설정 디렉터리에 저장해 다음 턴의 설정 읽기에 보인다(자기 프로젝트 파일을 바꾸지 않는다). — DESIGN §12·§19.5·§4
- TelegramChat — 일반 글은 설정 유무와 관계없이 Telegram 대화의 queue 입력으로 수용해 답을 한 번 송신하고 모든 대화의 새 제목 승인 답장을 원래 요청에 결정하며 닫힌 요청(옛 제목 포함)은 제목보다 먼저 만료됨으로, 사람이 결정한 요청은 이미 처리됨으로 판정하고 압축·초기화·삭제 뒤 재생성을 지원하고, 새 대화는 설정 기본 범위를 복사하되 기존 개별 범위는 유지한다. — DESIGN §19.5·§20.11
- ComparisonViews — 비교 등록·실행·보고는 같은 원 Task의 arm과 단일 attempt 장부를 사용하고 일반 Goal 실행·병합·issue와 섞이지 않는다. — DESIGN §10
- RoleWindows — 실행 역할 창은 남은 첫 항목의 창이고 항목마다 자기 창을 싣고 보일 모델의 저장 능력·provider 카탈로그·알려진 표 순으로 정하며 역할 항목의 남은 창 키는 모르는 키로 버리고, 창을 모르는 항목은 모델 사슬에서 빼고 남는 항목이 없을 때만 시작을 거부하고 비교 arm은 항목을 빼지 않고 거부한다. — DESIGN §11.2
- RetroControls — 회고 설정·즉시 실행·지표·카드·알림은 같은 기간과 근거를 표시하고 현재 작업 트리의 코드 중복 지표를 기간과 무관하게 보이며 카드 채택 전 Task 등록을 실행하지 않는다. 현재 tree 줄 수 지표는 retro packet에만 실리고 CLI·콘솔 지표에는 보이지 않는다. — DESIGN §10·§12.8·§19.8

## 계약이 아닌 것

**테스트 이름의 접두어 자체는 보호 단위가 아니다.** 위 목록과 정확히 같은 이름만 보호 계약명이다. 입력·실패 분기는 해당 계약의 표에서 검사하며 구현·fixture·표현만 고정하는 별도 계약은 두지 않는다. 아래 표는 계약 경계에 따른 분류이며 접두어의 `Test`는 생략했다.

### 통합할 입력·실패 분기

| 패키지 | 기존 접두어 | 별도 계약으로 두지 않는 이유·통합 대상 |
| --- | --- | --- |
| core/agent | Agent, Budget, Clock, Context, Continuation, Continued, Default, Events, Incomplete, Items, Loop, Model, No, Ordinary, Prior, Provider, Terminal, Token, Tried | 실행 순서·예산·오류·대화 입력 변형이므로 AgentLoop·RunLimits·ContinuedBudget·RequestHistory로 통합한다. |
| core/agent | Assemble, Build, Compact, Request | 요청 참조 표현·오류의 변형이므로 RequestHistory로 통합한다. |
| core/agent | Checkpoint, Compaction, Plan | 보호 대상과 요약의 입력 경계이므로 Compaction·Checkpoint 안의 표로 둔다. |
| core/agent | Diff, Directory, Edit, File, Missing, Path, Read, Run, Search, Tool, Full, Head, Truncated | tool마다 다른 인자·출력·오류 입력이므로 PathBoundary·FileTools·RunTool·RunTemporaryPaths·OutputReferences로 통합한다. |
| core/agent | Briefer, Curator, Designer, Harness, Implementer, Maestro, Project, Repository, Required, Reviewer, Role, Shared, Skill, Skills, Theora | 역할 파일의 출처·권한·형식 변형이므로 RoleInstructions·RoleFiles·RoleTools·SkillLoading으로 통합한다. |
| core/agent | Contract, Empty, Escalate, Packet, Previous, Review, Round, Submit, Validate | packet·종료 검증의 입력 변형이므로 Packet·SubmitContract·DesignerReply로 통합한다. |
| core/agent | Design, Reply, Direction, Rule, Lessons, Assistant, MCP, Retro | 설계 reply·preview·규칙·교훈·비서·연결의 개별 사례이므로 DesignerReply·DesignStream·DesignSteer·DirectionNotices·RoleInstructions·AssistantPolicy·MCPSession으로 통합한다. |
| core/briefer | Actions, Brief, Log, Packet, Task | 패킷·질의·지시·요약의 입력 변형이므로 BriefPacket·BriefReads·BriefTell·EventSummary로 통합한다. |
| core/claude | Claude, Decode, Encode, Limit, Options | provider별 메시지·인증·조회·stream 사례이므로 MessagesProtocol·ClaudeAuthentication·ClaudeQuota·ClaudeModels·ClaudeStream으로 통합한다. |
| core/codex | Account, Cancelled, Claude, Email, Expiry, In, Load, Login, Refresh, Set, Shared, Unauthorized, XAI | 자격·로그인·동시 갱신·provider 입력 변형이므로 Authentication·InteractiveLogin·SecretRedaction·ProviderQuota로 통합한다. |
| core/codex | Backoff429, Broken, Complete, Connection, Model, No, Overloaded, Plain429, Provider, Quota, Retry, Terminal | 실패·한도·모델 조회의 개별 경계이므로 ProviderRetry·ProviderQuota·ModelCatalog·SecretRedaction으로 통합한다. |
| core/codex | Catalog, Codex, Decode, Frames, Image, Latest, Limit, Listed, Options, Redact, Redirects, Request, Responses, Service, Stream | wire 표현·stream·catalog의 입력 변형이므로 ResponsesProtocol·StreamObserver·ModelCatalog·SecretRedaction으로 통합한다. |
| core/codex | Judge, Nouls | 질문 묶음·동시성의 변형이므로 JudgeRequests 하나로 통합한다. |
| core/config | Assistant, Babysitter, Briefer, Config, Curator, Default, Designer, Judge, Load, Maestro, Max, Parse, Retro, Role, Roles, Save, Service, Shown, Validate | 키·상속·revision·오류 순서별 분기이므로 ConfigParsing·RoleConfiguration·ConfigWrites·HarnessConfiguration으로 통합하고 철회된 babysitter 키 처리도 파싱 표에 둔다. |
| core/config | Context, Resolve | 같은 창 해석 우선순위의 provider 입력이므로 ContextWindow로 통합한다. |
| core/engine | Admit, Compare, Control, Execution, Scheduler, Stopped, Touch, Task, Auth, Automatic, Message, Tell, Role, Service, Codex, Spec | admission·선택·설정·사람 넘김의 변형이므로 TaskAdmission·ExecutionControl·TaskStop·ProviderAdmission·Maestro·TaskHandedOver·SettingsReload로 통합한다. |
| core/engine | Attempt, First, History, Internal, Prepare, Unchanged, Provider, Context, Compaction, Continuation, Prior, Agent, Read, Input | 단계·실패·이전 시도·출력 입력 변형이므로 TaskAttempt·ProviderContinuation·GateFeedback·Restart로 통합한다. |
| core/engine | Answer, Inherit, Next, Reset, Restart, Retry, Sync, Interrupted, Conversation, Compact | 복원 위치·HEAD·예산·대화 material의 분기이므로 Restart·AttemptInheritance·AnswerContinuation·HeadSynchronization으로 통합한다. |
| core/engine | Abort, Absent, Capture, Conflict, Deferred, Merge, Merged, Missing, Main, Local, Gate | 충돌·최종 tree 검사·게시·정리의 변형이므로 ConflictRound·HeadSynchronization·MergeGate·TaskMerge·GateDefinition·GateFeedback·LocalMain으로 통합한다. |
| core/engine | Budget, Candidate, Line, Packet, Submit, Unmeasured | 예산·범위·판정 자료의 분기이므로 BudgetGrant·CodeBudget·SubmitScope·DesignConversation으로 통합한다. |
| core/engine | Maestro, Approved, Brief, Goal, Card, Curate, Curator, Digest, Declaration, Jev, Judge, Lesson, Lessons, Relevant, Retro | 각 내부 역할·선택 자료의 세부 분기이므로 Maestro·ApprovedRun·BriefRun·GoalReview·CuratorDigest·LessonSelection·RelevantFiles·JudgeAdmission·RetroCards로 통합한다. |
| core/engine | Design, Designer, Designers, Assistant | 채팅·등록·stream·비서의 race와 입력 변형이므로 DesignConversation·DesignRegistration·DesignPreview·AssistantTurn·ChatTurn으로 통합한다. |
| core/engine | Background, Binary, Bind, Build, Engine, Rebuild, Reload, Run, Settings, Wake | job·바이너리·wake·상태·설정 경계의 사례이므로 Rebuild·EventWake·EngineState·SettingsReload·ExecutionControl로 통합한다. |
| core/engine | E2E | E2E는 비용·실행 방식이지 약속이 아니므로 이름에서 떼고 TaskAttempt·TaskMerge·MergeGate·Restart·ProviderContinuation·GoalReview 등 해당 동작 계약으로 통합한다. |
| core/gate | Affected, Budget, Cancel, Environment, Exit, Gate, Inherited, Invalid, Is, Label, Output, Run, Stops, Successful, Timeout | 명령·영향 범위·환경·출력·process 종료의 입력 변형이므로 GateCommands·GateAffected·GateProcess·GateOutput·GateEnvironment로 통합한다. |
| core/gitops | Advance, Base, Build, Capture, Cas, Commit, Detached, Diff, Drop, Execute, Failed, Fast, File, First, Forbidden, Git, Goal, Hooks, Hosting, Inspect, Interrupted, Is, Latest, Maestro, Merge, No, Open, Prepare, Push, Release, Remove, Repo, Salvage, Staged, Submit, Sync, Upstream, With, Worktree | 명령·소유·병합·게시·안전 입력의 변형이므로 위 스모크 여덟 계약과 GitSafety·GitConcurrency·HostingCommands로 묶으며 옛 release 전용 worktree도 별도 기능 계약이 아니다. |
| core/graph | Attempt, Close, Execution, Goal, Isolated, Live, Next, Parse, Ready, Review, Startable, Suggest, Summary, Touch, Touches, Up, Validate, With | 전이표·후보·형식·그래프의 입력 변형이므로 GoalSpec·TaskTransitions·TaskReadiness·GoalStatus·ExecutionSelection·GoalReviewTask·SuggestedTouches로 통합한다. |
| core/policy | Exec, Harness, Lessons, MCP, Measure, Policy, Read, Test | 검사 구현의 개별 항목·오류 경계이므로 ContractList·ExecAllowedFiles·RepositoryPolicy·BudgetMeasurement·ContractSeparation·LessonsFormat로 통합한다. |
| core/store | Accept, Add, Apply, Approve, Assistant, Attempt, Brief, Budget, Canceled, Compact, Compare, Console, Consult, Cross, Design, Edge, Events, Execution, Failure, Finish, Foreign, Goal, Grant, Graph, Handed, Issue, Judge, Latest, Line, Maestro, Missing, Open, Pending, Read, Record, Replace, Request, Retro, Run, Runs, Schema, Screen, Seq, Set, Stage, Start, Status, Store, Task, Telegram, Tell, Tool, Unpublished, Usage, Watch | 테이블·메서드·이전 schema·SQL 실패마다 별도 테스트를 두지 않고 위 저장 경계 계약에 성공·rollback·동시 writer·취소·재open을 표 입력으로 둔다. |
| cmd/affected | Affected | 영향 계산의 파일·문서·역 import·실패 입력이므로 AffectedPackages로 통합한다. |
| cmd/gatetest | Gate | 실행 그룹·인자·실패·취소의 변형이므로 GateTestExecution으로 통합한다. |
| cmd/structurecheck | Built, Files, Report | 빌드한 바이너리마다 같은 검사를 반복하지 않고 StructureReport를 run 직접 호출로 검사하며 files 옵션도 같은 명령의 입력으로 둔다. |
| cmd/theora | Account, Accounts, All, Blocked, Briefer, Claude, Codex, Credit, Credits, Fable, File, Login, Logout, Monthly, No, Poll, Quota, Reasoning, Role, Roles, Scoped, Stream, Transient, Tried, Window, Zero | 계정·provider·모델·크레딧·catalog의 입력 변형이므로 AccountSelection·LoginAccounts·AccountProfiles·QuotaRefresh·ConsoleModels로 통합한다. |
| cmd/theora | Arguments, Brief, Compare, Detail, Dirty, Events, Gate, Goal, Inbox, Judge, Line, Log, Other, Output, Project, Projects, Register, Retro, Retry, Save, Seq, Settings, Snapshot, Status, Task, Tell, Usage | 명령·API·표시의 세부 입력이므로 CLICommands·GoalCommands·TaskCommands·ProjectAdd·NumberArguments·StatusOutput·LogOutput·UsageOutput·GateCommand·ComparisonViews·RetroControls와 해당 Console 계약으로 통합한다. |
| cmd/theora | Child, Control, Engine, Execution, Failed, Hub, Next, Parent, Projection, Run, Screen, UI, Wake, Writes | 부모·자식·선택·화면 cursor·wake의 분기이므로 EngineParent·ExecutionRequests·EngineWake·UILifecycle·ConsoleScreen·HTTPBoundary·SettingsReload로 통합한다. |
| cmd/theora | Console | 접두어가 같아도 HTTP 데이터·로그·설계·표·그래프·설정·비서·실행은 독립 외부 기능이므로 위 Console 계약들로 나누고 문자열·CSS 모양마다 별도 계약을 만들지 않는다. |
| cmd/theora | Telegram | 연결·알림·대화·실행 입력을 TelegramBinding·TelegramNotices·TelegramConversation·ExecutionRequests로 나누며 메시지 표현마다 별도 계약을 두지 않는다. |
| cmd/theora | Design, E2E, Theora | 대화 흐름·tell·하네스 marker 사례이므로 ConsoleDesign·TelegramConversation·EngineWake·SettingsReload로 통합하며 E2E 자체를 보존하지 않는다. |

### 구현·fixture·표현 고정이라 남기지 않는 접두어

| 패키지 | 기존 접두어 또는 더 좁은 접두어 | 이유 |
| --- | --- | --- |
| core/agent | Affected | skill 변경이 검사 대상을 고르는 사례는 agent 동작이 아니라 cmd/affected의 AffectedPackages 입력으로 둔다. |
| core/agent | Base | 상수의 문구·이름을 고정하는 별도 테스트가 아니라 RoleFiles·RoleInstructions의 실제 출처/권한 계약으로 검사한다. |
| core/agent | Injection | 탐지 패턴 문자열마다 별도 계약을 만들지 않고 AssistantPolicy에서 외부 입력의 승인 하한이 실제로 적용되는지를 검사한다. |
| core/agent | NoElision, NoStepCap | 대화 생략과 step cap 부재는 별도 계약명을 늘리지 않고 AgentLoop의 대화 보존과 RunLimits의 실제 실행에서 검사한다. |
| core/engine | Conditional, Later, Nested, Serial, Wrong | 실제 Test 선언이 아니라 parallel 검사 테스트의 raw string 안에 있는 파서 입력이며 사용자 약속이 아니다. |
| core/engine | Fixture, Process, Real, Until, Wait, Parallel | fixture 구성·템플릿·대기·병렬도·실제 git 소비자 수를 보존하지 않으며 새 신호 기반 fixture로 교체한다. |
| core/engine | Fake, Git, EngineUsesGitInterface, EngineBindsInjectedGit, EngineTestsParallel | FakeGitContract의 실제 결과 대조만 남기고 가짜 내부 fault·복사·배선 모양은 독립 계약으로 두지 않으며 실제 엔진 계약이 관찰 결과를 검사한다. |
| core/gitops | Check | ref cache 포인터·내부 map 유무는 외부 약속이 아니며 Repository·GitSafety의 결과만 보호한다. |
| cmd/gatetest | Child, Fixture | 테스트 실행기용 자식 진입점이며 GateTestExecution의 외부 약속을 늘리지 않는다. |
| cmd/theora | Test, ConsoleCSS, ConsoleVisual, ConsoleGraphRouteAsset | 임시 환경 상속·CSS 한 줄 문법·화면 높이·자산 문자열 고정은 별도 외부 동작 계약이 아니며 동작은 ConsoleNavigation·ConsoleTables·ConsoleGraph에서 검사한다. |
| core/codex, core/claude | Live | 실제 provider·운영 자격을 요구하는 선택 smoke는 이 Goal의 격리 gate 계약이 아니며 동일 프로토콜은 httptest fixture로 검사한다. |

철회된 LLM babysitter·Goal 브랜치 착륙·release 흐름의 옛 이름이나 완료 조건은 현행 동작의 근거가 아니다. 남아 있는 옛 DB 행을 읽는 것은 StoreOpen·UsageQueries의 입력 사례이고, 새로운 watch/release run을 만드는 계약은 없다. 스타일·viewport sweep `.mjs`도 계약 수에 넣지 않으며 남길 JS 검사는 위 콘솔의 사용자 동작을 검사하는 것뿐이다.
