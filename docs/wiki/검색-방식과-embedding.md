---
description: 관련 파일·교훈·memory·skill 선택을 판정기(Jev·Google Decisions 등)나 embedding(Gemini·로컬 Ollama)으로 고르는 설정 retrieval.method의 구조, 실패 처리, 콘솔 화면 규칙
---

# 검색 방식과 embedding

검색은 판정기의 질문 답이 아니라 후보 목록에서 고르는 네 곳의 일이다. 관련 파일(`relevant_files`), 교훈 유형(`lessons`), memory 주제(`memory`), skill(`lessons`라는 목적 이름으로 기록)이다. 설정 `retrieval.method`가 이 네 곳이 판정기(`decision`, 기본)를 쓸지 embedding(`embedding`)을 쓸지 정한다. 사용자의 요청은 "지금 있는 판정기를 버리지 않고 설정에서 고르게" 하는 것이었고, 선택 품질 비교는 이 기능의 목표가 아니다(Goal rag-retrieval 설계). 판정기 쪽 배경은 [[교훈-판정기-회고]], 설정 파일 규칙은 [[설정]]이다.

비서 행동 판정(`assistant_review`·`assistant_detect`)과 화면 검사(`uicheck`)는 방식과 무관하게 계속 판정기만 쓴다. 이 둘은 평가된 Jev에서만 동작한다(`liveJudge.Supports`, `cmd/theora/judge.go`).

## 설정

- `retrieval` 블록은 `core/config/retrieval.go`의 `Retrieval{Method, Provider, Model, URL}`이다. 키가 없으면 `method: decision`이다. `validateRetrieval`이 규칙을 가진다: `embedding`이면 provider(`gemini`|`local`)가 필수이고, `gemini`는 모델 기본값 `gemini-embedding-001`에 `url`을 받지 않으며, `local`은 `model`과 http/https `url`(자격·fragment 없음, `validateServiceURL`)이 필요하다.
- `config.SaveRetrieval`이 revision을 비교하고 `retrieval` 키만 바꿔 쓴다. 다른 키의 원문은 보존한다(저장 규칙은 [[설정#저장과 적용]]).
- 판정기 설정 `judge`에는 provider `google`(모델 `gemini-decision-1`)이 더해졌다. `url`은 `typesafe`에서만 받는다(`validateJudge`, `core/config/judge.go`).
- 두 기능이 같은 Google API 키를 쓴다. 키는 홈 `secrets/google-auth.json`의 `{"api_key": …}`이고 읽기는 `readAPIKey(dir, googleAuthFile)`(`cmd/theora/judge.go`)다. `dir`은 `secretsDir()`이며 `liveJudge`·`liveEmbedder`와 콘솔 키 저장이 같다. `config/`에만 있는 옛 파일은 읽히지 않는다 → [[홈-비밀-디렉터리]].

## 판정기로서 Google Decisions

- `codex.Judge`의 `Google` 필드가 wire를 고른다(`core/codex/judge.go`). `noulBatch`가 `Batch`(채팅 모델) → `googleBatch`(`core/codex/judge_google.go`) → `systemBatch`(Jev·로컬) 순으로 나눈다. 누락·범위 검사와 키 가림(`responseError`)은 세 경로가 같다.
- Google 요청은 `v1beta/decisions`에 `x-goog-api-key` 헤더로 가고 질문은 `criteria{true_description,false_description}`이다. 질문 ID가 파일 경로처럼 `/`·`.`를 담으므로 요청에서는 `q0`, `q1`… 순번 key를 쓰고 답을 원래 ID로 되돌린다. 입력은 문자열이어야 하고 그림은 허용하지 않는다(`validateInput`). 묶음 크기는 Google 1,000, 그 밖은 40이다. usage 입력은 `usage.total_input_tokens`가 있을 때만 보고된 값이고 출력은 응답에 없어 NULL로 남는다([[판정-사용량-요청-단위]]).
- `IsJev`가 아니므로 Jev 월 상한·추정 비용은 적용되지 않는다. 한도는 Google의 거절(429 등)로 나타나고 선택은 fail-open으로 끝난다. Jev fallback 모델 재시도는 `typesafe`에만 있다. `liveJudge.client`는 provider `google`이면 Google 키 파일을 읽고 키가 없으면 준비 안 됨이다.
- 이 Goal이 Google에서 쓰지 않기로 한 것: 비서 판정·화면 검사(평가한 Jev 전용), Vertex·서비스 계정(Decisions API가 Gemini Developer API 전용이라는 설계 조사), `choice`·`score` 질문 형식.

## Embedding 클라이언트

`core/codex/embed.go`의 `Embedder{Provider, Model, URL, Key, HTTP}.Embed(ctx, texts, query)`가 벡터를 만든다.

- `gemini`: `models/<model>:batchEmbedContents`에 100개씩 나눠 보낸다(100은 응답 크기와 실패 범위를 줄이려는 값이지 API 상한이 아니다). 질의는 `RETRIEVAL_QUERY`, 문서는 `RETRIEVAL_DOCUMENT` taskType이다. 입력 사용량은 응답에 `usageMetadata.promptTokenCount`가 있을 때만 보고된 값이다.
- `local`: `<url>/api/embed {model, input}`(Ollama). 키를 보내지 않는다. 사용량은 `prompt_eval_count`가 있을 때만 보고된 입력이다.
- 응답 읽기 상한은 요청에서 계산한다(문장 수 × 8,192차원 × 24바이트 + 64 KiB). 판정기의 응답 상한으로는 3,072차원 벡터 100개가 들어가지 않기 때문이다. 개수 불일치·빈 벡터·8,192차원 초과·차원 불일치·NaN/Inf는 오류다. 30초 timeout, 리다이렉트를 따르지 않음, 오류 문구에서 키 가림은 판정 클라이언트와 같다.
- `Embed`는 합계가 아니라 요청마다 `[]RequestUsage`(모델, 보고된 입력, `Failed`)를 돌려준다. 출력 토큰은 모름이다. 일부 묶음이 실패해도 이미 끝난 요청의 항목은 돌려주고 실패한 묶음의 항목은 `Failed`다.

## 호스트 쪽 연결과 문서 벡터 저장

`cmd/theora/embed.go`의 `liveEmbedder`가 `engine.Embedder`를 구현한다(`Ready`·`Embed`·`Snapshot`).

- `Snapshot()`은 호출 시점의 설정·endpoint·Google 키를 한 번 고정한 `embeddingSnapshot`을 돌려준다. 한 검색의 질의·문서 벡터가 같은 snapshot을 쓰므로 호출 중 설정이 바뀌어도 그 검색은 처음 설정으로 끝난다. 준비 조건은 `method == embedding`이고 provider가 `local`이거나 `gemini`+키 있음이다. 준비가 안 되면 `errEmbedderOff`.
- 문서 벡터는 `<홈>/cache/embeddings/<sha256(provider, 실제 endpoint, model, 문서 문장)>.f32`(little-endian float32)에 저장해 다시 쓴다. endpoint를 key에 넣는 이유는 같은 모델 이름을 내는 다른 서버의 벡터를 섞지 않기 위해서다. 질의 벡터는 저장하지 않는다. 읽을 수 없거나 길이가 맞지 않는 파일은 다시 요청해 덮어쓴다. 질의를 먼저 임베딩해 얻은 차원으로 저장분의 차원을 확인한다(`engine.Embedder` 주석). DB 표는 만들지 않았고 지우는 규칙도 없다.
- 호스트는 `settingsReader.retrievalSettings`(`cmd/theora/settings_reload.go`)를 읽기 함수로 넘겨 `Deps.Embedder`를 채운다(`cmd/theora/engine_host.go`, `cmd/theora/run.go`). 설정은 호출마다 읽으므로 콘솔에서 바꾼 방식이 다음 검색부터 적용된다.

## 엔진의 점수 함수 하나

`core/engine/retrieval_rank.go`의 `rankCandidates`가 네 곳의 점수 경로를 모았다. 입력 `rankRequest`는 목적·Goal/Task/run·state(판정기에 보내던 것과 같은 상태 문장)·후보(`rankCandidate`: 판정 질문과 문서 문장)다. 결과 `rankResult`는 후보 ID별 점수·방식(`Method`)·판정 입력 note·요청 수와 입력 토큰이다. 후보를 고르는 규칙은 각 곳이 그대로 가진다.

- 방식은 `retrievalSnapshot()`의 `retrieval.method`로만 정한다. `decision`이면 `rankDecision`이 `judgeCall`·`Nouls`와 답 검증(누락·0~1 밖이면 오류)을 한 곳에서 부른다. 이전에 네 곳에 중복되던 검증 반복문이 여기로 모였다. 판정 입력 note(`judgeCallInput`)는 이 경로에서만 만든다.
- `embedding`이면 `rankEmbedding`이 판정기를 부르지 않고 질의 1개와 문서 벡터의 cosine을 점수로 낸다(`embeddingScores`, `cosine`). `Deps.Embedder`가 없거나 준비되지 않았거나(키 없음·꺼짐) 오류거나 60초를 넘으면 오류를 돌려준다. **판정기로 대신 부르지 않는다.** 오류는 각 곳의 지금 판정 실패 분기로 간다.
- 사용량은 판정과 같은 행 만들기 함수(`JudgeRows`)와 저장 함수(`recordJudgeUsage` → `store.AddJudgeCall`)로 목적 이름과 provider(`gemini`/`local`)·모델로 남는다. 추정 비용은 없다. **embedding 요청 하나가 행 하나**이고(질의 요청, 100개씩 나눈 문서 요청 각각) 입력 토큰은 응답이 보고했을 때만 숫자, 출력은 늘 NULL이다. 문서 벡터를 저장분으로만 채운 검색은 요청이 없어 행도 없다. 규칙의 이유와 판정 쪽 대응은 [[판정-사용량-요청-단위]].
- 모든 선택 note는 `method`를 남긴다. 점수가 필요 없었던 분기(후보 없음, 이름 신호 0~20개)에도 `selectionMethod`가 설정된 방식을 적는다.

### 곳마다 달라지는 선택

| 곳 | 문서 문장 | `decision` | `embedding` |
| --- | --- | --- | --- |
| 관련 파일(이름 신호 20개 초과 분기만) | 경로 + 선언부(`declarationHeads`) | 확률 + 경로 가산점, finding 우선, 상위 5 | cosine만(가산점 없음), finding 우선, 상위 5 |
| 교훈(`rankedLessonTypes`, `core/engine/lessons.go`) | 유형의 `When` | 0.7 이상 | cosine 상위 5 |
| memory(`memoryBodies`, `core/engine/memory_pick.go`) | 주제 설명 | 0.7 이상 | cosine 상위 3 |
| skill(`selectSkills`, `core/engine/skill_select.go`) | skill 설명 | 0.7 이상 | cosine 상위 3 |

cosine에는 문턱을 두지 않았다. 모델마다 점수 분포가 달라 근거 있는 값이 없기 때문이다. 상위 수(5·3·3)는 이 기능이 새로 정한 값이다. 관련 파일 상위 5는 기존 상한이다. 관련 파일은 `relevantScores`가 후보가 20개를 넘는 경우에만 `rankCandidates`를 부르므로 이름 신호 0~20개 분기는 방식과 상관없다(`core/engine/relevant.go`).

점수 호출이 실패하면: 교훈은 digest를 `lessonsFallbackRunes` 안에서 넣고, memory는 색인 앞부분(8,000자)으로, skill은 유효한 후보 전체로 돌아간다. 노트의 `selection`/`outcome`은 embedding 오류에도 `judge_error`로 적히고 `method`가 어느 방식이었는지 알려 준다. 선택 note와 입력은 [[교훈-판정기-회고#교훈]]의 `lessons_given`, 관련 파일 note와 같은 곳에 남는다.

## 콘솔

- 설정 응답은 `consoleSettings`(`cmd/theora/console_settings.go`)가 한 번 읽은 설정에서 `judge`와 `retrieval`을 같이 만든다. `consoleJudge(settings, retrieval)`은 mode `google`, `google_key`(있음/없음), `google_console_url`을 싣고, 판정을 쓰지 않는 기능 목록 `unused`에 `embedding`이면 `lessons`·`relevant_files`·`memory`를 넣는다(skill은 `lessons` 목적이다).
- 키 서비스는 표 하나다(`judgeService`, `cmd/theora/console_judge.go`). `/judge/key`와 `/judge/delete`가 본문 `service`(`typesafe` 기본, `google`)로 확인 주소·헤더·저장 파일·문구를 고른다. Google 키는 `GET v1beta/models`에 `x-goog-api-key`를 붙여 200이면 저장한다. 키는 응답·오류에 나오지 않는다. 판정 방식 저장 `/judge/settings`는 mode `google`을 받는다(모델 `gemini-decision-1` 고정).
- 검색 저장은 `/retrieval/save`(`cmd/theora/console_retrieval.go`의 `retrievalSave`)다. revision이 다르면 409이고 응답은 판정 저장과 같은 `judgeSaved` 모양(`judge`·`retrieval` 포함)이다.
- 화면은 `judgeKeyCard`와 `retrievalCard`(`cmd/theora/console/views.js.d/34-accounts.js`)다. `Google API 키` 칸은 판정 방식과 무관하게 늘 보이고(Jev를 판정기로 두고 Gemini embedding용 키만 저장할 수 있다), 무료 등급에서 보낸 내용을 Google이 제품 개선에 쓸 수 있다는 안내와 AI Studio 링크가 있다. 검색 카드는 방식·provider·모델·로컬 주소를 받고 Gemini에서는 키 있음/없음을 보인다.

### 설정 화면에서 지킨 규칙(리뷰 교훈)

세 번의 리뷰 지적이 같은 계열이다. 한 폼의 초안이 다른 폼의 실제 상태 표시를 막거나 지난 상태를 남기면 안 된다.

- **초안이 있어도 관측 상태는 갱신한다.** `paintSettings`(`console.js.d/34-settings.js`)는 편집 중인 폼이 있으면 폼 교체를 미루지만, 그 분기에서도 `paintJudgeStatus`로 키 있음/없음·삭제 버튼·준비 상태·미사용 기능 목록은 바꾼다. 입력 요소와 포커스는 건드리지 않는다. 처음 렌더링과 부분 갱신이 `judgeKeyStatus`(`views.js.d/34-accounts.js`)를 공유한다.
- **필드 오류는 필드 옆에.** 키 저장 실패는 토스트만이 아니라 입력 아래(`judge-key-error`, `google-key-error`)에 `aria-invalid`와 함께 남고, 취소·성공·재시도 시작에서 지워진다(`judgeKeyError`, `console.js.d/40-accounts.js`).
- **취소는 표시도 지운다.** `saveMarks`에 항목이 없다는 것은 "그리지 않음"이 아니라 "빈 상태"다. `paintSaveMarks`(`console.js.d/56-settings-save.js`)가 부재를 빈 phase/error로 그려 취소한 검색·판정 방식 폼의 오류·재시도·실패 표시를 지운다(`cancelRankingSettings`).

콘솔 테스트의 공용 서버 모사 `console_account_setup.mjs`가 Google mode·키·검색 저장·revision을 안다. 테스트 파일마다 서버를 따로 덧대지 않는다. 회귀 검사는 `cmd/theora/console/console_account_settings_test.mjs`다.

## 확인하지 않은 것

- 실제 Google 키·Ollama로 운영 검색을 돌려 본 결과(`usage` 행, 선택 note의 `method`)는 이 위키를 쓴 시점에 확인하지 못했다. 설계는 착륙 뒤 운영 관찰을 프로젝트의 `<project>/.theora/evidence/rag-retrieval/`에 남기도록 정했다.
- 선택 품질(embedding이 판정기보다 나은지)은 목표가 아니며 측정하지 않았다.
- 계약 테스트 위치: `core/codex/contract_embed_requests_test.go`, `core/engine/contract_retrieval_rank_test.go`, `cmd/theora/embed_contract_test.go`, `cmd/theora/judge_contract_test.go`(`caseGoogleJudge`), `cmd/theora/console_retrieval_contract_test.go`, `core/config/settings_contract_test.go`.
