---
description: 채팅(설계 대화) 실행이 관리 Tick과 분리된 이유, chatMu·채팅 루프·chatWait의 구조, 호스트 Wake 직접 전달, 종료·교체 경계, 확인하지 못한 것
---

# 채팅 스탠바이: 관리 작업과 분리된 채팅 시작

설계 정본은 `docs/design/chat-standby.md`(Goal `chat-standby`, Task `chat-dispatch`), 규칙 정본은 `docs/core/design/20-design-chat.md` §20.3, `15-engine.md`, `08-providers.md` §8.6이다. 대화 자체는 [[design-chat]], 프로세스와 교체는 [[engine-process]]를 본다.

## 왜 바꿨나

사용자가 채팅을 보낸 뒤 '시작하는 중'에서 2분 넘게 기다린 관찰이 출발점이다(chat 132 / turn 814, 호출 전 146초 지연). 설계는 어느 함수가 그 시간을 썼는지는 확정하지 않았고, 원인을 코드 구조로 짚었다. 채팅 실행·중지·완료 수거가 태스크 관리의 `Tick` 한 번과 `e.mu` 소유권에 묶여 있어, 관리 작업(태스크 캐시·문서 발행·로컬 main 전진·ready 계산)이 진행 중이면 이미 도착한 메시지도 풀리지 않는다는 것이다. 함수 순서만 바꾸는 것은 이미 관리 작업 중에 도착한 입력을 풀지 못해 해결이 아니라고 설계가 못박았다.

결과는 이것이다. 엔진 초기화가 끝난 뒤에는 ready 채팅 입력, 해당 대화의 완료·정지 신호를 관리 순회와 독립적으로 처리한다. 고정 답이나 표시만 먼저 내는 응답 경로는 없고, 첫 실제 provider 요청이 시작되는 것이 기준이다.

하지 않는 것: 별도 프로세스·설정·의존성·가짜 응답·전역 에이전트 풀, 영속 큐나 주기 polling은 만들지 않았다. 모델 응답 속도, 채팅의 필수 문맥·MCP 준비, 사용자가 요청한 도구 실행 시간의 상한은 보장하지 않는다. 인증·권한·지출 검사도 우회하지 않는다.

## 코드 구조

| 책임 | 위치 |
| --- | --- |
| 채팅 루프·직접 Tick 진입·종료 표시·마지막 수거 | `core/engine/chat_dispatch.go` (`runLoops`, `tickChats`, `startChatLoop`, `chatLoop`, `closeChats`, `collectStoppedChats`) |
| 대화별 provider 대기 | `core/engine/chat_wait.go` (`chatWait`, `chatReady`, `observeChatWait`, `rejectChatWait`, `keepChatWait`) |
| 설계 턴 선발·시작 | `core/engine/designer.go` (`startDesigner`, `startDesignTurn`, `openDesignTurn`, `runDesigner`) |
| 정지·수거·답 뒤 캐시 | `core/engine/designer_stop.go` (`stopDesigner`, `collectDesigners`, `startChatCache`) |
| 소유 필드 | `core/engine/types.go` (`chatMu`, `chatWake`, `chatRunning`, `chatStopping`, `designers`, `chatWaits`) |
| wake 분리 | `core/engine/wake.go`의 `Engine.Wake` |
| 호스트 Wake 직접 전달 | `cmd/theora/engine_host.go` (`Wake`, `startProjects`, `leave`, `wakeMu`, `wakeProjects`) |
| 계약 검사 | `core/engine/contract_chat_standby_test.go`의 `TestChatStandby`, `cmd/theora/host_chat_wake_test.go` |

### 소유권과 루프

- `e.designers`(대화별 `backgroundJob` 하나)·`chatWaits`·`chatRunning`·`chatStopping`은 `chatMu`가 소유한다. `chatMu`는 `e.mu`를 잡지 않는 별도 잠금이다(`types.go` 주석). 그래서 관리 Tick이 `e.mu`를 쥐고 있어도 채팅 쪽은 막히지 않는다.
- `Engine.Run`은 `Reset` 뒤 `runLoops`에서 설정을 읽고 `tickChats`를 한 번 돌린 다음 채팅 루프 goroutine(`startChatLoop`→`chatLoop`)을 시작하고, 자신은 기존 `Tick`/`waitTick` 관리 루프를 돈다. 그래서 초기화가 끝나기 전에는 어느 쪽도 일을 받지 않는다.
- `Engine.Wake`는 서로 다른 두 버퍼 1 채널(`chatWake`, `wake`)에 각각 신호를 넣는다. 한 쪽이 상대 wake를 소비하지 않으며 중복 신호는 합쳐진다. 저장된 입력과 claim/CAS가 정본이라 신호가 합쳐져도 입력을 잃지 않는다.
- `tickChats`는 `chatMu` 아래 `stopDesigner`(정지 요청된 턴 취소) → `collectDesigners`(끝난 job 수거) → `startDesigner`(후보 선발·시작) 순서다. `Run`이 채팅 루프를 소유하는 동안 직접 `Tick`이 부르는 `tickChats(ctx, true)`는 아무것도 하지 않고(`chatRunning`), Run 없이 `Tick`만 부르는 호출자(테스트 등)는 같은 채팅 처리를 동기로 실행한다.
- 채팅 루프의 오류는 `cancel()`로 관리 Tick 대기까지 끊고, Run 종료 때 `workerError(runFailure(...))`로 합쳐 보존한다. 취소로 가려지지 않는다 (`TestChatStandby`의 `dispatch error` 행).

### 채팅은 Task admission을 타지 않는다

`startDesigner`는 `canStart()`(전역 backoff·인증 대기·필수 Task 역할 미설정 판정, `core/engine/provider.go`)를 부르지 않는다. 입력에 저장된 모델 snapshot이 있는 일반 채팅은 Task 슬롯이 0이거나 implementer·reviewer 역할이 비었거나 다른 provider가 backoff·인증 대기 중이어도 시작한다 (`TestChatStandby`의 `no task slots`, `missing task roles`, `other provider backoff`, `other provider auth` 행). 반대로 채팅 요청의 실패는 `observedProvider`를 거치므로 Task admission 쪽 전역 상태에는 계속 반영된다. 채팅이 영향을 받지 않을 뿐이다.

## 채팅 자신의 실패 대기 (chatWait)

원인: `canStart` 없이도 `PauseDesignQueue`만으로 자기 실패 턴의 재선발이 막힌다고 가정했지만, `core/store/design_delivery.go`는 미완료 run에 연결된 턴을 일부러 계속 후보로 삼는다. 저장 계약을 바꾸는 대신 원인 경계인 엔진에 대화별 대기를 뒀다 ([[review-lessons]]의 L16049.0).

- `openDesignTurn`이 턴마다 `chatWait`를 만들고(이전 대기가 같은 턴이면 `backoff`를 이어받는다), `observedProvider`가 실제 요청마다 `observeChatWait`로 결과를 기록한다. 이 기록은 요청 worker가 쓰고 `backgroundJob.chatWait`로 들고 있다가 `collectDesigners`→`keepChatWait`가 `chatMu` 소유자인 `e.chatWaits[chat]`로 넘긴다.
- unavailable(계정 소진 포함, `codex.ErrProviderUnavailable`): `limits.ProviderBackoffInitial`부터 같은 턴의 연속 실패마다 두 배로 늘려 `ProviderBackoffMax`까지, `wait.after`를 정하고 `wakeAfter`로 그 시각에 wake한다. completed 응답이면 backoff를 비운다.
- rejected(자격 거절 `ErrProviderRejected`와 `usage_not_included` failed 응답, `runDesigner`가 보는 agent 수준 `ProviderRejected`): `rejectChatWait`가 요청 모델 provider와 그 시점의 자격 파일 시각(`roleAuthTime`, fallback provider 포함)을 기록한다. `chatReady`는 이 시각이 달라질 때까지 그 턴을 다시 시작하지 않는다.
- 요청 거부(`ErrRequestRejected`)·코드 없는 failed 응답·같은 run 안의 반복 incomplete 응답은 자격 문제가 아니므로 `chatWait`를 만들지 않는다. `failure(err)`가 `internal_error`가 되어 `runDesigner`의 마무리가 그 턴에 "설계자가 답하지 못했습니다 (internal_error)."를 쓰고 끝내며(`FailDesignTurn`), 전역 `authPaused`·backoff도 바꾸지 않는다. 후속 입력은 새 턴으로 정상 시작한다 (`core/engine/designer.go`, `contract_chat_wait_test.go`의 `checkChatTerminalFailure`).
- `startDesigner`는 `chatReady(turn)`가 거짓이면 그 턴만 건너뛴다. 다른 대화의 성공이나 중복 wake는 대기를 풀지 않는다. 후보에서 빠진 턴(완료·정지·삭제)의 대기는 `startDesigner` 끝에서 지운다.

## 호스트 Wake 직접 전달

교체 대기 중 `cmd/theora/engine_host_replace.go`의 `decide`가 프로젝트 관리 잠금을 기다리는 동안에도 새 채팅이 시작돼야 한다. 처음에는 `engineHost.Wake`가 호스트 순회용 `h.wake`만 올려서 외부 wake가 그 순회가 풀릴 때까지 프로젝트 엔진에 닿지 않았다(L16049.1). 지금은 `Wake`가 `h.wake`를 올린 뒤, 전용 `wakeMu` 아래 `wakeProjects`(시작한 엔진 집합)의 snapshot을 읽어 잠금 밖에서 각 `Engine.Wake`를 부른다. `startProjects`가 `Run` 시작 때 집합에 넣고 `leave`가 빼므로 프로젝트 수명과 맞고, 이탈한 엔진에 늦게 전달돼도 메모리 신호일 뿐이다. 교체 안전 판정과 확정은 기존 잠금 아래 그대로다. 같은 `h.Wake`를 쓰는 endpoint·quota·등록·forward 경로가 모두 이 경로를 탄다 (`docs/core/design/15-engine.md` §15.3).

## 종료와 교체

- 종료: `Run`은 채팅 루프를 취소·합류(`runLoops`가 `<-chats`)하고, `stopWorkers`가 `closeChats`로 `chatStopping`을 세워 새 턴과 답 뒤 캐시 시작을 막은 뒤 designer job·캐시 worker를 취소·합류하며, 마지막 `collectStoppedChats`가 Store를 놓기 전에 결과를 수거한다 (`core/engine/scheduler.go`의 `stop`/`stopWorkers`).
- 교체: `CancelSwitch`(`core/engine/rebuild.go`)가 `closeChats`를 부르므로 교체 확정 뒤에는 채팅 루프가 새 턴을 시작하지 못한다. 이미 시작한 designer는 교체 안전 판정을 막지 않고 끊긴 턴을 새 엔진이 잇는다 ([[engine-process]]). `backgroundWorkers`는 designer snapshot을 `chatMu` 아래서 만든다.
- 답 뒤 캐시 worker는 `e.designers`·`readWorkersActive`에 들지 않는다.

## 검증 범위와 미확인

- `TestChatStandby`(`docs/core/TESTS.md` 등록)는 실제 `Engine.Run`의 관리 순회를 차단 가능한 Git 대역에 묶은 채 채팅의 첫 provider 요청·정지·중복 wake·종료 합류를 보고, 실패 대기는 원인(unavailable·exhausted·rejected·credit·usage_not_included)×입력 종류(input·answer) 열 개 행(`checkChatFailureWait`)으로, 끝나는 실패는 원인(request·failed·incomplete)×입력 종류 여섯 행(`checkChatTerminalFailure`)으로 본다. 호스트 쪽은 `cmd/theora/host_chat_wake_test.go`가 교체 대기와 `e.mu`를 쥔 Git 조회가 막힌 상태의 새 채팅 요청·정지를 본다. 이 위키는 위 테스트를 직접 실행하지 않았고 결과는 교훈 자료의 서술이다.
- 설계 §4는 정상 자식 바이너리 교체 뒤 실제 채팅의 입력 수용·run 시작·첫 `model_request` 시각과 적용 binary revision 확인을 착륙 뒤 몫으로 두었다. 이 위키는 그 결과를 확인하지 못했고, 기존 146초 지연이 재현됐다고 주장하지 않는다.
