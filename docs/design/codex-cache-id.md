# 전송 캐시 키를 64자 해시로 바꾼다 (codex-cache-id)

Codex API 키 요청이 캐시 식별자 길이 때문에 거절되지 않고 프로젝트·대화·역할별 캐시 분리를 유지한다.

## 0. 결과

사용자 요청 원문: “codex api key 로 넣은거, 에러나.” 실행 시점 확인: “대화·작업 실행할 때”.

사용자 승인 원문(2026-10-31): “그럼 64자 해시키로 수정하는 Goal 등록하고 실행해줘.” 앞서 “먼저 64자 해시키로 했을때 제대로 호출이 되는지부터 확인해보자”라는 요청에 따라 실제 API의 성공을 확인했다. 이 결정은 Goal 전체에 적용한다.

Codex API 키로 실행한 대화와 Task가 `prompt_cache_key` 길이 때문에 거절되지 않는다. 프로젝트·대화·역할별 캐시 분리와 같은 작업의 후속 요청 안정성은 유지한다.

리뷰 전 검증은 구현자가 임시 HTTP fixture와 기존 TestResponsesProtocol에서 확인하며 후보 gate가 revision에 묶인 결과를 검토자에게 전달한다. 착륙 뒤 운영 세션이 실제 Theora 호출의 길이 오류 해소를 로그와 최소 호출로 관찰한다. 구현자에게 운영 자격·DB를 제공하지 않는다. 캐시 적중률 측정은 완료 조건이 아니다.

## 1. 부족한 것과 원인

- 홈 runtime/run.log의 2026-10-30 00:29:43 및 00:50:44 KST 기록: `codex-2` 요청이 `Invalid 'prompt_cache_key': string too long. Expected a string with maximum length 64`로 거절됐다. 실제 길이는 105 또는 117이었다. API 키 값은 읽거나 출력하지 않았다.
1-1. `cmd/theora/engine_host.go:300`은 `project:`와 프로젝트 경로 SHA-256 hex로 프로젝트 구분 키를 만든다. `core/engine/types.go:280`의 `projectProvider.Complete`가 이 키를 CacheKey·RunID 앞에 붙인다. 프로젝트 접두만 이미 72자이며 프로젝트 분리를 위해 유지해야 한다.
1-2. `core/codex/types.go:121`의 `Request.cacheID`가 길이 제한 없는 내부 CacheKey(없으면 RunID)를 그대로 반환하며 같은 파일 293행의 Responses 본문이 이 값을 전송한다.
1-3. 짧은 캐시 키만 검사하는 기존 TestResponsesProtocol fixture는 이 경계를 확인하지 않는다. 공통 Responses 인코더·OAuth session_id·RunID 대체 경로·refresh에도 같은 원인의 수정과 검증이 필요하다.

상위 전체안은 이 대화의 API 키 오류 수정과 §0의 사용자 결정이다. 명시 관련 Goal은 없다. 등록 Task의 파일 겹침을 확인했으며 관련 경로를 가진 옛 blocked Task는 모두 execution_selected=0이다. 다른 Goal의 책임을 옮기거나 파일 겹침만으로 실행 선행을 만들지 않는다.

## 2. 수정 방향

내부 캐시 키와 전송 식별자의 표현을 `core/codex`의 기존 공통 요청 경계에서 구분한다. 원래 식별자 전체의 SHA-256 hex로 전송 식별자를 만들면 길이는 64자이고 프로젝트·대화·역할의 구분은 유지된다. 입력 일부를 자르거나 프로젝트 접두를 제거하지 않는다. Codex OAuth의 session_id와 prompt_cache_key는 같은 전송 식별자를 쓴다. 계정 선택·고정, 로그와 DB의 원래 CacheKey·RunID는 유지한다. 동일 경계의 Responses provider, CacheKey 없는 RunID 경로, refresh 요청도 함께 확인한다. 최초 배포 직후 전송 키가 바뀌어 기존 캐시 적중이 일시적으로 줄 수 있다.

표준 crypto/sha256과 기존 표기 방식을 사용하며 dependency·설정·새 계층을 만들지 않는다. 같은 원인의 기존 fixture 기대값은 전송 표현에 맞추되 나머지 요청·오류 검증은 유지한다. DESIGN §8.2에 내부 식별자와 전송 표현의 차이를 적는다.

## 3. 제외

프로젝트 namespace·계정/모델 전환 정책·운영 설정·계정 상태·운영 DB·자격 파일은 변경하지 않는다. 인증·요금·모델 접근 오류는 별개다. 실제 API probe를 production 코드나 자동 외부 테스트로 넣지 않는다.

## 4. Task

width: tasks 1 chain 1 start 1 review-deps 0

**`wire-cache-id` — 전송 식별자를 64자 해시로 만든다** (~40 production lines). 한 Task로 구현·문서·회귀 검증을 묶는다. 읽을 것: 이 설계 §0~5, DESIGN §3.2~3.5, §8.2, §12.2. 부족한 것: 1-1~1-3. 전체 검사는 gate가 한다.

- allowed: `core/codex/`, `docs/core/design/08-providers.md`.
- touches: `core/codex/types.go`, `core/codex/contract_responses_protocol_test.go`, `docs/core/design/08-providers.md`. 같은 원인의 기존 fixture 조정은 allowed 안에서 함께 한다.
- 기존 `TestResponsesProtocol`에서 실제 프로젝트 접두가 있는 대화·Task 입력, 같은 입력의 안정성, 서로 다른 프로젝트/역할의 분리, CacheKey 없는 RunID, OAuth session_id와 본문 일치 및 refresh를 각 경계의 필요에 맞게 검사한다. API 키 HTTP fixture는 길이가 64자를 넘으면 400을 반환하고 유효한 요청에는 정상 SSE를 반환하여 현재 코드에서 실패하고 수정 뒤 통과하게 한다. 새 최상위 테스트나 실제 자격은 필요 없다.
- checks: `[["go","test","./core/codex","-run","^TestResponsesProtocol$","-count=1"]]`.
- deps: 없음. switch_on_merge: false. 단독 Task의 독립 리뷰가 Goal 리뷰이며 Goal done 때 기존 재빌드 절차를 따른다.
- brief — 이유: 길이 제한 없는 내부 식별자가 API로 전송되어 400으로 거절된다. 결과: 64자 전송 식별자로 정상 요청하고 프로젝트·역할별 분리를 유지한다. 방법: 기존 core/codex cacheID에서 원래 식별자 전체를 SHA-256 hex로 표현한다.
- 독립 검토에는 위 사용자 요청 원문과 최초 방향을 전달한다. gate와 독립 리뷰 뒤 엔진이 착륙한다. 운영 설정·계정 상태·운영 DB는 수정하지 않는다.
- 구현 중 필수 확인이 불가능하거나 시점이 모순되면 ask_reviewer로 묻고 독립 작업을 계속하며 답만 남으면 wait_answer를 사용한다. 답 없이 해당 판단에 의존한 제출을 하지 않고 일반 검사 실패는 수정한다. agent가 통합 브랜치에 직접 commit·push·merge하지 않는다.

## 5. 검증 근거와 상태

현재 사용자 승인을 받아 등록을 준비하고 있으며 구현·착륙은 수행하지 않았다. 이전 프로토콜 검사 시도는 중단했으나, 등록 전 main a9d193f863c3cfa380c955d244d31b5753b6dbb2에서 위 checks 명령을 다시 직접 실행해 exit 0을 확인했다. 출력: `ok github.com/almightie0214/igor-theora/core/codex 0.308s`. 아직 후보 변경 후 검증을 뜻하지 않는다.

2026-10-31 03:03 KST 사용자 지시 “먼저 64자 해시키로 했을때 제대로 호출이 되는지부터 확인해보자”에 따라 저장된 Codex API 키 계정을 프로세스 안에서 사용해 실제 `https://api.openai.com/v1/responses`를 호출했다. 117자 합성 프로젝트·작업 식별자 전체를 SHA-256 hex 64자로 바꾸고 Theora와 같은 Responses 본문 필드·SSE 방식을 사용했다. `gpt-6.1-sol`에서 HTTP 200, `response.completed`, status `completed`, 출력 `OK`, 입력 18·출력 5토큰으로 성공했다. 원문 결과는 `.theora/probes/codex-cache-id/result.json`, 재실행 스크립트는 같은 디렉터리의 `probe.py`다. 키 값은 출력·증거에 넣지 않았고 운영 코드·설정·DB를 바꾸지 않았다. 이는 64자 키의 실제 API 수용 확인이며 Theora 변경 후 통합 검증이나 캐시 적중 검증은 아니다.
