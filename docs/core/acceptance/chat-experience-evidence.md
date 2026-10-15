# chat-experience 검증 증거

## 1. 대상·환경·경계

- Task: `chat-experience-checks`. tested base: `7a12fc4cb1ba9f848bf27fb98e652db2c79c2727` + 이 Task의 변경 작업 트리. 후보 commit hash를 미리 가정하지 않는다.
- 실행 환경 원문: `go version go1.26.5 windows/amd64` (exit 0). 실행된 Node 원문: `v24.16.0 win32 x64`.
- tested assets: base의 실제 embedded `cmd/theora/console/design.js`, `views.js`, `graph.js`, `console.css` (이 Task에서 수정하지 않음). HTTP GET으로 제공한 세 JS 모듈을 Node가 실행하고 CSS도 GET한다. 시안 예시 응답·모델·usage를 production에 복사하지 않았다.
- 변경: `cmd/theora/console_design_experience_test.go`, `core/engine/designer_experience_test.go`, `core/store/design_delivery_test.go`, 이 evidence 및 운영자 승인에 따른 `core/store/design_reviews.go`, `design_stops.go`, `design_chats.go`의 SQL 각 1문장. 추가로 운영자가 확인한 DESIGN §3.5 rule 2a 딸린 변경 `core/store/runs.go`는 동일 transaction에서 상태 조회 전 writer 권한을 확보하는 데 한정했다.
- 임시 SQLite, 임시 Git 저장소/local bare remote, httptest 임의 포트, fixture provider/clock 사용. 운영 DB·설정·실계정·고정 포트 7470 접근 없음. 새 브라우저 설치·dependency·패키지·테이블 없음. engine 단위 시나리오는 기존 fake Git fixture를 사용한다.
- 새 통합 fixture는 실제 engine/agent observer → 저장 events → 실제 HTTP SSE → 실행된 embedded UI 경로를 잇는다. EventSource의 HTTP bytes 어댑터와 합성 DOM/geometry만 대체한다. 브라우저 native EventSource·레이아웃·스크린리더·OS IME 확인이라고 주장하지 않는다.
- 아래는 실제 출력의 관련 발췌다(일반 context INFO와 병렬 테스트 scheduling 줄은 생략). 패키지 시간은 실행 출력일 뿐 streaming latency 측정치가 아니다. 지연 경계는 terminal 채널을 열기 **전** 두 공개 조각의 도착/미확정 answer를 단언하는 순서 증거다.

## 2. 필수 통합 시나리오 — 경합 수정 후 PASS

### 실제 HTTP queue→steer→choice→answer→final / 재Open

최종 명령: `go test ./cmd/theora -run '^TestDesignChat(Flow|StreamFlow)$' -count=1 -v -timeout=2m`, exit **0**. 같은 명령의 `-count=3` 반복도 exit **0** (총 6개 scenario PASS, 패키지 출력 `6.728s`). 아래는 수정 전 실패와 원인 회귀 및 수정 후 최종 결과를 구분한 기록이다.

### 수정 전 통합 경합 재현 — 아래 회귀로 원인 입증 후 해결

중복 SSE frame 검사를 조건부가 아닌 필수 단언으로 강화하고 UI의 폐기 terminal 부재 단언도 추가한 뒤 같은 명령을 재실행했다. exit **1**, 실제 원문:

```text
AssertionError [ERR_ASSERTION]: waiting for answer then FIFO completion
console_design_experience_test.go:124: finish open run: database is locked (5) (SQLITE_BUSY)
--- FAIL: TestDesignChatFlow (21.07s)
channel-blocked partial SQLite projection unchanged after independent Open
channel-blocked provider -> observer -> SQLite -> HTTP SSE -> embedded DOM: two early fragments, reconnect, duplicate filtering, one stored final, connected draft OK v24.16.0 win32 x64
console_design_experience_test.go:240: independent SQLite Open: complete delivery projection unchanged
--- PASS: TestDesignChatStreamFlow (1.01s)
FAIL
FAIL github.com/almightie0214/igor-theora/cmd/theora 22.107s
```

수정 전 FinishRun은 deferred transaction에서 SELECT status 후 terminal UPDATE를 했다. 독립 콘솔 연결의 선택 답변 writer가 그 사이 commit하면 read snapshot을 writer로 승격할 수 없다. 운영자 지시대로 DESIGN §3.5 rule 2a의 딸린 변경인 `core/store/runs.go`에서 같은 transaction의 상태 조회 **전** no-op `UPDATE runs SET status=status WHERE id=?`로 writer 권한을 먼저 확보했다. 전역 설정·API·goroutine·retry·오류 무시·fallback 추가 없이 기존 상태/오류/결과 계약을 유지한다.

허용된 `core/store/design_delivery_test.go`의 `TestDesignFinishRunConcurrentWriter`는 기존 `controlConnector`를 재사용하여 실제 SQLite 호출에 위임하면서 첫 Exec 직전에 독립 Store의 AnswerDesignChoice가 commit하도록 한다. 수정 전에는 SELECT snapshot 뒤, 수정 후에는 첫 snapshot 전이므로 문제 순서를 timer/스케줄 확률 없이 통제한다. 운영 DB·가짜 SQL 결과는 쓰지 않는다.

수정 전 명령: `go test ./core/store -run '^TestDesignFinishRunConcurrentWriter$' -count=1 -v -timeout=2m`, exit **1**:

```text
=== RUN   TestDesignFinishRunConcurrentWriter
    design_delivery_test.go:110: FinishRun after independent choice-answer commit: finish open run: database is locked (517) (writes=1)
--- FAIL: TestDesignFinishRunConcurrentWriter (0.03s)
FAIL
FAIL github.com/almightie0214/igor-theora/core/store 0.040s
```

수정 후 명령: `go test ./core/store -run '^(TestDesign(FinishRunConcurrentWriter|CompletedProjection)|TestRun(FinishRoundTrip|FinishStoresModel|AndEventRejections))$' -count=1 -v -timeout=2m`, exit **0**. 원문 발췌:

```text
--- PASS: TestDesignCompletedProjection (0.10s)
    --- PASS: TestDesignCompletedProjection/reply (0.03s)
    --- PASS: TestDesignCompletedProjection/choice (0.02s)
    --- PASS: TestDesignCompletedProjection/stop (0.02s)
    --- PASS: TestDesignCompletedProjection/failure (0.02s)
=== RUN   TestDesignFinishRunConcurrentWriter
    design_delivery_test.go:129: independent SQLite choice-answer commit before first finish write; terminal result/usage/model saved once; second finish rejected
--- PASS: TestDesignFinishRunConcurrentWriter (0.03s)
--- PASS: TestRunFinishStoresModel (0.16s)
--- PASS: TestRunFinishRoundTrip (0.03s)
--- PASS: TestRunAndEventRejections (0.02s)
PASS
ok   github.com/almightie0214/igor-theora/core/store 0.347s
```

회귀는 질문 답과 기존 대기 큐가 보존되고 status/result/usage/model/finished_at이 한 번 저장됨을 검사한다. 중복 종료는 ErrRunAlreadyFinished, 없는 run은 ErrRunNotFound이고 기존 invalid-input·terminal별 모델 검사는 그대로 실행했다. 테스트 작성 중 Delivery와 DesignTurn의 필드를 혼동한 compile 오류, choiceSource의 기존 waiting 큐를 누락한 행 수 오류도 수정했다. 이는 production 수정 효과나 기존 단언 약화가 아니다.

### 수정 후 최종 통합 실행 원문

```text
=== RUN   TestDesignChatFlow
    console_design_metadata_test.go:23: assets served and executed: design.js + views.js + graph.js; console.css fetched (not rendered)
        HTTP queue -> steer safe boundary -> choice -> two-tab answer -> final -> FIFO; UI reopen OK v24.16.0 win32 x64
    console_design_experience_test.go:223: consumed provider order: original, steer (queue absent), choice answer (queue absent), FIFO
    console_design_experience_test.go:240: independent SQLite Open: complete delivery projection unchanged
--- PASS: TestDesignChatFlow (1.28s)
=== RUN   TestDesignChatStreamFlow
    console_design_metadata_test.go:23: assets served and executed: design.js + views.js + graph.js; console.css fetched (not rendered)
        channel-blocked partial SQLite projection unchanged after independent Open
        channel-blocked provider -> observer -> SQLite -> HTTP SSE -> embedded DOM: two early fragments, reconnect, duplicate filtering, one stored final, connected draft OK v24.16.0 win32 x64
    console_design_experience_test.go:240: independent SQLite Open: complete delivery projection unchanged
--- PASS: TestDesignChatStreamFlow (0.97s)
PASS
ok   github.com/almightie0214/igor-theora/cmd/theora 2.258s
```

`TestDesignChatFlow`의 첫 응답은 실제 provider 안에서 도구 공개 경계까지 막는다. HTTP로 queue와 steer를 수용한 뒤 기존 실행이 끝나지 않았고 steer가 아직 적용되지 않았음을 확인한다. 경계를 연 뒤 폐기 terminal은 UI/새 요청에 없고 모델 생성 질문 카드가 서버 잠금을 건다. 일반 send 409, 두 tab 답변의 단일 저장(200/409, 동일 request 재전송은 기존 turn), 답 우선 실행, 그 뒤 FIFO를 검사한다. 실제 소비된 provider `req.Items`에서 미실행 queue·폐기 terminal 부재를 검사한다. reload UI와 독립 SQLite Open 후 전체 `DesignDeliveries` projection을 비교한다.

`TestDesignChatStreamFlow`는 기존 `streamProvider`의 next/terminal 채널과 실제 observer를 사용한다. 첫 조각과 두 번째 조각이 terminal보다 먼저 도착하고 authoritative answer가 아직 비어 있음을 단언한다. 그때 독립 Open 전후 `ReadDesignStream` 전체가 같음을 검사한다. HTTP 재접속 snapshot 교체, 같은 seq 재전달 무시, 공개 events에 private request/reasoning 없음, 저장 final 1회 교체, 미전송 composer의 연결·focus·selection 보존을 검사한다. 최종 텍스트만 검사하는 테스트가 아니다.

### 질문→답→새 질문과 engine 재기동 / reviewer 입력

명령: `go test ./core/engine -run '^TestDesignerChat(QuestionRestart|ReviewInputs)$' -count=1 -v -timeout=2m`, exit **0**.

```text
    designer_experience_test.go:114: independent reviewer consumed actual source packet without cancelled text, text attachment or image
--- PASS: TestDesignerChatReviewInputs (0.06s)
    designer_experience_test.go:83: model question -> reopen -> answer -> new question -> reopen -> free answer -> reopen -> FIFO; cancelled image and unsent queue excluded from consumed requests
--- PASS: TestDesignerChatQuestionRestart (0.13s)
PASS
ok   github.com/almightie0214/igor-theora/core/engine 0.307s
```

모델이 실제로 두 decision을 생성하며 질문 전후 worker가 닫힌 상태에서 DB/engine을 세 번 다시 연다. 질문 잠금 중 queue가 실행되지 않고 답의 predecessor·source 순서와 FIFO가 유지된다. `초안삭제 r1`을 포함한 자유 답은 draft 삭제 확인이 아니며 기존 draft를 그대로 유지한다. reviewer 경로도 실제 소비된 요청의 text/attachment/image를 검사한다. pending queue가 reviewer보다 앞서는 계약은 기존 `TestDesignReviewInputOrder`로 별도 확인했다.

## 3. 재현 결함과 승인된 수정

최초 통합 실행 및 `go test ./core/store -run '^TestDesignCompletedProjection$' -count=1 -v`는 exit **1**이었다. 네 terminal 경로 모두 다음 원문을 냈다(각 reply/choice/stop/failure에서 동일):

```text
terminal reply delivery=running, want done before Open
terminal projection changed on Open: running -> done
terminal choice delivery=running, want done before Open
terminal stop delivery=running, want done before Open
terminal failure delivery=running, want done before Open
```

Open의 `fillDesignFields`만 done으로 보충하고 terminal writer 자체는 delivery를 닫지 않았다. 운영자 승인에 따라 AnswerDesignTurnThen, StopDesignTurn, FailDesignTurn의 **기존 UPDATE에 `delivery='done'`만** 더했다. 같은 transaction/SQL의 WHERE, steer 분기, 질문 잠금, 큐 정지, API는 변경하지 않았다.

최종 명령: `go test ./core/store -run '^TestDesignCompletedProjection$' -count=1 -v`, exit **0**:

```text
=== RUN   TestDesignCompletedProjection
=== RUN   TestDesignCompletedProjection/reply
=== RUN   TestDesignCompletedProjection/choice
=== RUN   TestDesignCompletedProjection/stop
=== RUN   TestDesignCompletedProjection/failure
--- PASS: TestDesignCompletedProjection (0.11s)
    --- PASS: TestDesignCompletedProjection/reply (0.03s)
    --- PASS: TestDesignCompletedProjection/choice (0.03s)
    --- PASS: TestDesignCompletedProjection/stop (0.03s)
    --- PASS: TestDesignCompletedProjection/failure (0.03s)
PASS
ok   github.com/almightie0214/igor-theora/core/store 0.125s
```

기존 `TestDesignQueuePromoteAfterEnd`의 stale-running 입력은 writer의 옛 부작용에 기대던 fixture였다. 의도한 terminal 변경 뒤 이 테스트 6개 subtest가 `done`으로 실패했다. 이제 historical stale marker를 명시적으로 seed하여 기존 running 단언·promotion 단언·값·timeout을 그대로 보존했다. 해당 focused suite 재실행은 아래처럼 PASS다. 새 projection 회귀는 현재 writer가 done을 써야 함을 별도로 강제한다.

초기 테스트 자체의 미처리 AbortError는 네트워크 어댑터에서 연결별 AbortController를 캡처하여 수정했다. 초기 stream 부재 단언이 사용자 원문 `private raw request`까지 금지하던 문제는 UI에서는 private reasoning, SSE frame에서는 private request/reasoning 부재를 각각 검사하도록 고쳤다. UI 카드 도착 대기는 서버 pending만이 아니라 실제 렌더된 카드와 disabled composer까지 기다린다. 초기 gofmt 누락은 `go fmt ./cmd/theora`, `go fmt ./core/store`, `go fmt ./core/engine`(모두 exit 0)로 해결했다.

## 4. §9 focused 회귀와 실행 원문

아래 명령은 같은 base + 변경 작업 트리, 위 Windows/Node 환경에서 실행했다. focused 기능 검사는 exit **0**; Round 1 로컬 policy의 line cap 실패는 구조·정책 절에 따로 명시한다. 이후 엔진 gate와 Round 2 결과는 §6에 구분한다. 전체 repo build/vet/test/gate는 실행하지 않았다(엔진 소유).

### 큐/끼어들기/질문/모델/Fast/metadata/읽기

```text
go test ./cmd/theora -run '^TestConsoleDesign(QueueView|StopRunningView|QueueAfterRejectedView|SteerSendView|ChoiceView|ChoiceLateAnswerView|ChoiceInputUpdate|ModelControls|ModelSnapshot|ModelFastTier|StreamView|StreamReading|Metadata)$' -count=1 -v -timeout=5m
```

관련 Node 원문(동일 실행, 모두 `v24.16.0 win32 x64`):

```text
choice view HTTP/store: explicit selection/free text, recommendation-only, locks/cancel/model access, lost response idempotency, next card, IME guard, connected composer text/selection/attachment retained and sent after unlock v24.16.0 win32 x64
two tabs: late duplicate 409 converges to server second card; no duplicate answer or lost composer v24.16.0 win32 x64
same-source card stays continuously connected with focus/selection/composition across actual other-tab queue cancellation; completed text accepted v24.16.0 win32 x64
metadata: serialized completion, duration, actual model, tokens/cache/context, cumulative, missing, error/stop/read-only OK v24.16.0 win32 x64
model controls: 3/5/6 steps, max/ultra, independent actual Fast tier/default, unsupported/unknown, saved selections, lookup failure, search/keyboard/focus OK v24.16.0 win32 x64
model snapshot: selection captured before attachment await, accepted queue unchanged, refusal keeps text/attachment/model and retry, no config writes OK v24.16.0 win32 x64
Fast tier: saved turn/role flex is off and explained, preserved until click, on uses actual-priority, off uses default, effort unchanged OK v24.16.0 win32 x64
queue HTTP/store: lost first response + immutable request retry, immediate transcript, attachment edit, 409 retention, CAS version, promotion/cancel, Stop pause/reload/explicit restart, 503 snapshot retry OK v24.16.0 win32 x64
Stop real HTTP/store: lower ready id preserved, higher running id stopped, queue paused and preserved; control=design-stop v24.16.0 win32 x64
after run cleanup: default send clears pause, outranks older ready, and preserves existing inputs v24.16.0 win32 x64
Stop real HTTP/store: lower ready id preserved, higher running id stopped, queue paused and preserved; control=design-send v24.16.0 win32 x64
queue edit after actual 400: nonempty draft/attachments protected, cleared rejection abandoned, queue edit succeeds, unknown response still protected v24.16.0 win32 x64
queue edit after actual 409: nonempty draft/attachments protected, cleared rejection abandoned, queue edit succeeds, unknown response still protected v24.16.0 win32 x64
steer controls: connected selector, honest safe-boundary description, IME/Shift+Enter guard, Enter send, request id and accepted-not-applied state OK v24.16.0 win32 x64
stream view: two live fragments, safe partial Markdown, seq/identity filtering, reconnect replacement, retry/request reset, tool lifecycle, truncation, stored final/metadata OK v24.16.0 win32 x64
stream reading: anchor/bottom/jump, connected composer/focus/selection/composition/attachment, same-chat redraw, run/chat separation, Stop and departure/timer cleanup OK v24.16.0 win32 x64
simultaneous independent tab documents: chat/run isolation, one departure leaves the other streaming OK v24.16.0 win32 x64
PASS
ok   github.com/almightie0214/igor-theora/cmd/theora 1.829s
```

여기서 IME guard/composition, anchor, keyboard/focus는 합성 DOM의 이벤트 계약이며 OS IME·실제 화면 확인이 아니다.

### API capability, 옛 tab, 입력 보호, SSE 종단

```text
go test ./cmd/theora -run '^TestConsoleDesign(OriginalRequestRetry|AttachmentOnly|ChoiceCapability|ChoiceClient|ChoicePendingReload|UnconfirmedEffort|InputProtection|StreamRejects|StreamEndPaths)$' -count=1 -v -timeout=3m
```

```text
new embedded page sends true; missing flag API/old tab remains false; pending card old send 409 with question-answer guidance; other chat accepted v24.16.0 win32 x64
new page loads durable pending card after reload v24.16.0 win32 x64
--- PASS: TestConsoleDesignStreamEndPaths (0.56s)
    --- PASS: TestConsoleDesignStreamEndPaths/stop (0.18s)
    --- PASS: TestConsoleDesignStreamEndPaths/new_run (0.18s)
    --- PASS: TestConsoleDesignStreamEndPaths/closed_run (0.18s)
    --- PASS: TestConsoleDesignStreamEndPaths/cancel (0.03s)
--- PASS: TestConsoleDesignStreamRejects (0.03s)
--- PASS: TestConsoleDesignInputProtection (0.03s)
--- PASS: TestConsoleDesignAttachmentOnly (0.04s)
--- PASS: TestConsoleDesignUnconfirmedEffort (0.04s)
--- PASS: TestConsoleDesignOriginalRequestRetry (0.04s)
--- PASS: TestConsoleDesignChoiceCapability (0.04s)
PASS
ok   github.com/almightie0214/igor-theora/cmd/theora 0.927s
```

### store transaction / provider 입력 / 등록 race

```text
go test ./core/store -run '^(TestDesign(FinishRunConcurrentWriter|CompletedProjection|Queue|Dispatch|Choice|Register|Source|Delivery|OldClient|ReviewSource|Stream)|TestStoreDesignRegistrationLock)' -count=1 -timeout=3m
ok   github.com/almightie0214/igor-theora/core/store 2.470s

go test ./core/engine -run '^(TestDesigner(Chat|Queue|Steer|Choice)|TestDesign(ReviewInputOrder|ReviewSteer|Stream|ReviewRegisters|ReviewRegistrationDeadline|RegisterRequestsReview|TurnCancel|TurnStopDuringCleanup))' -count=1 -timeout=5m
ok   github.com/almightie0214/igor-theora/core/engine 1.696s

go test ./core/store -run '^TestDesignRegisterInputRace$' -count=1 -v -timeout=2m
--- PASS: TestDesignRegisterInputRace (0.00s)
    --- PASS: TestDesignRegisterInputRace/input (0.04s)
    --- PASS: TestDesignRegisterInputRace/register (0.04s)
    --- PASS: TestDesignRegisterInputRace/concurrent (0.04s)
PASS
ok   github.com/almightie0214/igor-theora/core/store 0.057s
```

포함 계약: queue edit/claim/cancel/promote와 request id/payload 충돌, choice answer 단일 수용, terminal/steer 및 claim의 양쪽 순서, DB 두 연결의 등록/input 선착순과 동시 실행, 등록 중 입력 거부와 실패 뒤 해제, source 백필, 재기동 큐/capability, fresh/continued 실제 provider 입력의 미전송·취소 text/첨부/image 부재(`TestDesignerQueueAttachments`), reviewer의 source/소비된 답/미실행 입력 제외(`TestDesignReviewInputOrder`)다. 새 reviewer 회귀는 취소 image 자체의 부재도 검사한다. 실행하지 않은 live 계정/모델 전환을 이 fixture 결과로 PASS 처리하지 않는다.

### 구조·정책·schema

`go test ./core/policy -count=1`은 FinishRun 변경 전 exit 0 (`ok .../core/policy 2.216s`)이었다. **Round 1 최종 로컬 실행은 exit 1**이며 원문은 다음과 같다. PASS로 주장하지 않는다.

```text
--- FAIL: TestPolicyLineBudget (0.22s)
    --- FAIL: TestPolicyLineBudget/repository (0.15s)
        policy_test.go:100: core: 32356 logical lines > 32353
FAIL
FAIL github.com/almightie0214/igor-theora/core/policy 1.747s
```

이 3 production logical lines는 FinishRun의 최소 writer 획득문/오류 반환에 필요하다. 지시대로 `theora.budget.json`은 수정하지 않았다. 엔진이 제출 시 측정·증액하는 전역 budget 절차 대상이며, 로컬 policy 성공이나 승인으로 꾸미지 않는다. identifier/import 검사를 포함한 이 실행의 유일한 실패 출력은 위 line cap이다. 전체 gate는 엔진이 별도 수행한다.

schema 검사 `go test ./core/store -run '^TestSchemaMatchesDesign$' -count=1`은 exit 0, 원문 `ok github.com/almightie0214/igor-theora/core/store 0.016s`. schema 변경은 없다.

`go run ./cmd/structurecheck -root cmd/theora`, `-root core/store`, `-root core/engine` 모두 exit **0**. 관련 raw summary 필드: cmd/theora `files:222,functions:2444,soft_warnings:41,hard_findings:0,blocking_findings:0,complete:true`; core/store `files:111,functions:869,soft_warnings:15,hard_findings:0,blocking_findings:0,complete:true`; core/engine 최종 검사 `files:262,functions:3310,soft_warnings:59,hard_findings:0,blocking_findings:0,complete:true`. `git diff --check`도 exit 0.

## 5. §9 browser matrix — 미확인 구분

| 항목 | 실행 결과 / 후속 소유자 |
| --- | --- |
| HTTP로 실제 embedded JS/CSS 서비스 및 Node의 JS 실행 | §2–4 원문. JS 실행 PASS, CSS GET 성공; CSS 렌더링 아님 |
| terminal 이전 두 조각, 부분 상태, 재접속/중복 seq, 단일 final, partial/final Open 동일 | TestDesignChatStreamFlow PASS |
| 끼어들기/큐/질문/stop/재시작/등록 경합, 모델·Fast·metadata | §2–4 focused fixture PASS. FinishRun 경합은 수정 전 FAIL/수정 후 PASS를 §2에 기록. 브라우저/실계정 관측 아님 |
| desktop light | **미확인 — Goal 완료 뒤 운영자 확인** |
| desktop dark | **미확인 — Goal 완료 뒤 운영자 확인** |
| 375~390px narrow light | **미확인 — Goal 완료 뒤 운영자 확인** |
| 375~390px narrow dark | **미확인 — Goal 완료 뒤 운영자 확인** |
| 한/여러 줄 +/send 정렬, 조건부 send, 좌측 queue/steer·우측 설정 | 실제 화면 **미확인 — Goal 완료 뒤 운영자 확인** |
| 초안 탭·기존 metadata, 읽기 anchor, keyboard/focus/스크린리더 이름 | 실제 화면/보조기술 **미확인 — Goal 완료 뒤 운영자 확인**. 합성 DOM 관측과 구분 |
| 실제 OS 한글 IME | **미확인 — Goal 완료 뒤 운영자 확인**. 합성 composition은 대체 증거 아님 |
| 화면 스크린샷 | 없음 — 브라우저 미실행, 운영자가 실제 콘솔에서 기록 |
| live provider smoke | **미실행 / 미확인** — 실계정 접근·THEORA_LIVE 요청 없음. fixture 성공은 smoke PASS 아님 |

agent 실행 도구에 브라우저/OS IME가 없고 별도 설치는 범위 밖이다. §9에 따라 이것을 사유로 ask_user하지 않았다. 운영 후 관측(아직 실행하지 않음): owner=운영자, 환경=Goal 완료 뒤 실제 콘솔/브라우저·OS IME. 네 화면, 한/여러 줄, 설정·초안·metadata, 읽기·키보드·스크린리더 이름, 실제 한글 조합과 화면 이미지를 확인하고 결함을 후속 Goal로 기록한다. 전체 gate는 이 운영 관측을 대신하지 않는다.

## 6. Round 2 gate 실패의 fixture 수정과 재검증

이 라운드 tested revision: `3417cb5036b8dc8211319c128edcb9b673609e33` + `core/store/design_decisions_test.go`의 아래 setup 수정 및 이 evidence. 동일 Windows/amd64·Go 1.26.5 환경, HTTP 실행 Node `v24.16.0 win32 x64`. 실제 embedded JS/CSS와 production 코드는 이 라운드에서 바꾸지 않았다.

엔진 제공 gate 출력에서는 affected/build/vet이 exit 0이고, affected package tests가 exit 1이었다. cmd/theora·engine을 포함한 다른 package와 core/policy(`2.512s`)는 통과했지만 store에서 다음 실패가 있었다. 이는 앞선 로컬 line cap 실패와 구분한다. 전체 structurecheck는 test 단계가 실패했으므로 실행되지 않았고 PASS로 주장하지 않는다.

```text
--- FAIL: TestDesignDecisionEligible (0.13s)
    --- FAIL: TestDesignDecisionEligible/no_answer (0.01s)
        design_chats_test.go:21: error: latest design turn has no eligible proposal; want design turn is pending
FAIL github.com/almightie0214/igor-theora/core/store 29.318s
```

수정 전 직접 재현 명령: `go test ./core/store -run '^TestDesignDecisionEligible$' -count=1 -v`, exit **1**. 같은 no_answer 오류이며 다른 네 subtest는 PASS, 패키지 원문 `FAIL github.com/almightie0214/igor-theora/core/store 0.060s`.

원인: decisionProposal은 완료된 답을 만들고 이제 terminal writer가 delivery도 done으로 쓴다. no_answer fixture가 answer만 NULL로 되돌리면 done이 남아 pending 입력을 나타내지 못한다. DESIGN §3.5 rule 1에 따라 기존 테스트의 setup SQL에 `delivery='ready'`를 함께 복원했다. 기존 ErrDesignTurnPending 기대, proposal 부재 및 거부 전후 chat/turn 비변경 단언, 모든 subtest 이름과 timeout은 그대로다. production의 오류 계약을 바꾸지 않았다.

수정 후 같은 focused 명령 exit **0**, 원문:

```text
=== RUN   TestDesignDecisionEligible
=== RUN   TestDesignDecisionEligible/no_answer
=== RUN   TestDesignDecisionEligible/error
=== RUN   TestDesignDecisionEligible/different_run
=== RUN   TestDesignDecisionEligible/missing_run
=== RUN   TestDesignDecisionEligible/invalid_result
--- PASS: TestDesignDecisionEligible (0.05s)
    --- PASS: TestDesignDecisionEligible/no_answer (0.01s)
    --- PASS: TestDesignDecisionEligible/error (0.00s)
    --- PASS: TestDesignDecisionEligible/different_run (0.01s)
    --- PASS: TestDesignDecisionEligible/missing_run (0.00s)
    --- PASS: TestDesignDecisionEligible/invalid_result (0.00s)
PASS
ok github.com/almightie0214/igor-theora/core/store 0.063s
```

추가 focused 검사(모두 이 라운드 직접 실행, exit **0**):

```text
go test ./core/store -run '^(TestDesign(Decision|FinishRunConcurrentWriter|CompletedProjection)|TestRun(FinishRoundTrip|FinishStoresModel|AndEventRejections))' -count=1 -timeout=2m
ok github.com/almightie0214/igor-theora/core/store 0.606s

go test ./cmd/theora -run '^TestDesignChat(Flow|StreamFlow)$' -count=1 -v -timeout=2m
assets served and executed: design.js + views.js + graph.js; console.css fetched (not rendered)
HTTP queue -> steer safe boundary -> choice -> two-tab answer -> final -> FIFO; UI reopen OK v24.16.0 win32 x64
consumed provider order: original, steer (queue absent), choice answer (queue absent), FIFO
independent SQLite Open: complete delivery projection unchanged
--- PASS: TestDesignChatFlow (1.50s)
channel-blocked partial SQLite projection unchanged after independent Open
channel-blocked provider -> observer -> SQLite -> HTTP SSE -> embedded DOM: two early fragments, reconnect, duplicate filtering, one stored final, connected draft OK v24.16.0 win32 x64
independent SQLite Open: complete delivery projection unchanged
--- PASS: TestDesignChatStreamFlow (1.06s)
PASS
ok github.com/almightie0214/igor-theora/cmd/theora 2.584s
```

`go fmt ./core/store` exit 0 (변경 출력 없음). `go run ./cmd/structurecheck -root core/store` exit 0, 원문 summary 필드 `files:111,functions:869,findings:15,soft_warnings:15,hard_findings:0,blocking_findings:0,complete:true`. 전체 gate 재실행은 엔진 소유이며 이 focused 결과로 전체 PASS를 선포하지 않는다. §5의 화면·실제 OS 한글 IME 및 live provider 미확인 상태는 그대로다.
