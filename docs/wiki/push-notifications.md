---
description: Telegram을 대신하는 기기별 PWA Web Push의 현재 구조. 사건 키 집합, 본문 없는 빈 푸시 발신, 구독 파일, 일반 알림만 보이는 서비스 worker, 소유 경계와 확인하지 못한 부분
---

# 기기별 푸시 알림 (본문 없는 푸시)

사람에게 알리는 길은 콘솔 받은편지함과 **기기별 Web Push** 둘이다. Telegram 봇·`/run` 같은 명령 채널·보고자 브리핑은 코드에서 사라졌다. 규칙 정본은 `docs/core/DESIGN.md` §16("알림")·§19다(예전 위키가 가리킨 `docs/core/design/` 장 폴더는 현재 저장소에 없다). 아래는 현재 코드를 읽어 쓴 것이며 테스트를 다시 실행하지 않았다.

## 결과

- **푸시는 본문이 없다.** 발신은 VAPID로 서명한 빈 POST 하나(`TTL: 86400`)이고 알릴 내용도 URL도 서비스에 보내지 않는다 (`cmd/theora/push_wire.go`의 `sendPushWithDial`, 요청 본문 `nil`). 내용은 기기가 받은편지함에서 읽는다. 그래서 payload 암호화 키를 저장하지 않고, 서비스 수용이 곧 기기 수신을 뜻하지도 않는다.
- **알림 서버 쪽 상태는 키 집합 하나뿐이다.** 예전에 있던 journal(제목·본문·URL)과 `seq`, 기기별 발신 위치(`positions`), 구독 시작 번호, `/api/notices` 조회, 처음 보는 출처의 baseline 표식은 모두 없다. 어느 기기가 무엇을 이미 보았는지 서버가 추적하지 않는다.
- 알림 대상은 UI 프로세스가 소유한다. 엔진이 꺼져도 UI의 감시와 발신은 계속된다 (`cmd/theora/ui_lifecycle.go`가 `control.watchNotices`를 띄우고 종료 때 취소·합류한다, [[engine-process]]).
- 하지 않는 것: 푸시 표시를 읽음·승인·답으로 취급하는 것, 정상화(`restart_steady`)를 푸시 사건으로 만드는 것, 로컬 HTTP(`127.0.0.1`)에서의 푸시. 외부 앱 origin은 포트 없는 `.ts.net` HTTPS(폰의 `tailscale serve`)뿐이다 (`push_wire.go`의 `pushOriginValid`, `push_origin.go`의 `pushOrigin`, [[console-ui]]). 착륙 확인 결과는 받은편지함에도 푸시에도 사건으로 오르지 않는다 ([[mcp-and-landing-check]]).

## 한눈에 보는 흐름

```text
출처 DB 커밋 신호 / 홈 run.state 변화 / 프로젝트 목록 변화 / Jev 90% 신호   (타이머 없음)
  → notice_watch.go: noticeWatch.check → inspect → noticeRecordProject
  → push_notices.go: recordNotices   (새 키를 data/push.json 한 번의 저장으로 기록, 푸시를 요구하는 새 키가 있었는가를 돌려줌)
  → notice_watch.go: dispatch → push_send.go: sendPending   (기기마다 독립 flight, 이미 발신 중인 기기는 건너뜀)
  → push_wire.go: sendPush           (본문 없는 VAPID POST)
  → 기기: push-worker.js             (고정 일반 알림 표시, 클릭하면 /design)
```

## 코드 위치

| 책임 | 위치 |
| --- | --- |
| 사건 원천 읽기 | `core/store/design_notices.go`의 `Store.DesignNotices`(턴 완료·전달 첫 입력·활성 비서 승인)와 `FailureChoiceNotices`(실패 선택 알림), `cmd/theora/push_notices.go`의 `pushProjectNotices`, `cmd/theora/cycle_notice.go`의 `pushCycleNotices` |
| 운영 사건 | `push_notices.go`의 `pushSystemNotices`(`console_snapshot.go`의 `consoleStopNotice` 키 재사용), `judge_notice.go`의 `judgeNotices`·`consoleSignals.judgeWarning` |
| 감시 루프 | `cmd/theora/notice_watch.go`의 `consoleControl.watchNotices`, `noticeWatch`(`refresh`·`check`·`inspect`·`dispatch`) |
| 상태 파일과 구독 | `push_state.go`(`pushStore`, `pushConfig`, `pushData`, `pushDevice`), `push_devices.go`(`status`·`subscribe`·`unsubscribe`·`test`·`expire`) |
| 발신 | `push_send.go`(`sendPending`, `sendDevice`), `push_wire.go`(`sendPush`, `pushConnections`), `push_keys.go`(VAPID ES256) |
| HTTP | `console_push.go`(`consolePushRoutes`·`consolePushWriteRoutes`, `pushRead`, `pushWrite`, `consolePushJSON`), `push_origin.go`(`pushOrigin`, `pushRequestAllowed`) |
| 기기 쪽 | `cmd/theora/console/console.js.d/66-push.js`(권한·구독·IndexedDB 기기 기록), `console/push-worker.js`, 설정 화면의 `notify` 탭(`#push-settings`, `views.js.d/44-settings.js`) |

## 사건 키와 푸시 여부

- 사건은 `(project, key)` 문자열 하나다 (`pushNotice{Key, Project, Baseline}`). 키 예: 대화 완료 답 `turn:<id>`, 전달 첫 입력 `delivery:<id>`, 활성 비서 승인 `approval:<run>:<seq>`, 실패 선택(재시도·분할) `failure-choice:<seq>`, 엔진 정지 `engine-stopped:<시각>`·`parent-restart-required`, Jev 90% `jev-warning:<UTC 월>`. 번호 워터마크가 아니라 키 집합을 쓰는 이유는 턴이 먼저 만들어져도 늦게 끝날 수 있기 때문이다 (`pushProjectNotices` 주석).
- `recordNotices`는 한 번의 `saveData`로 새 키를 기록하고, **`Baseline`이 아닌 새 키가 하나라도 있었을 때만** 참을 돌려준다. 이미 기록된 키·빈 키는 푸시를 요구하지 않고(빈 키는 오류) 저장 실패는 이전 파일을 그대로 둔다.
- `Baseline`은 "기록하되 푸시를 요구하지 않는다"는 뜻이다. `DesignNotices`의 SQL은 Task 질문 턴 중 연결된 사람 질문의 범주가 `login`·`account`·`outcome`이 아닌 것(옛 형식 질문 포함)에 이를 붙인다. 오래된 미답 질문이 뒤늦게 연결돼도 새 푸시가 쏟아지지 않게 하려는 장치이며 키는 남아 있어 반복되지 않는다 (`cmd/theora/push_notices_contract_test.go`의 `checkPushTaskQuestions`).
- 엔진 정지 사건은 홈에서만 만든다: `state=="stopped"`이고 정지 이유가 `exit`·`port`일 때, 또는 부모 재시작이 필요할 때 키가 생긴다. Jev 90%는 Jev 판정 admission(`jevCall.admit`)이 프로젝트 `usage` 합계로 계산해 UI로 보내는 `jevWarning` 신호를 감시가 받아 월별 키로 기록한다 ([[judge-service]]).
- 푸시 문구는 서버가 보내지 않으므로 사건 문구의 언어 문제는 없다. 서비스 worker의 고정 문구만 서버가 `/push-worker.js`를 낼 때 PC 선택 언어로 바꿔 준다 (`cmd/theora/console_manifest.go`). HTTP 오류는 `consolePushJSON`이 응답 시점의 PC 언어로 번역한다 (번역 id는 `core/lang/<code>/notice.json`).

## 전달 첫 입력의 출처 (`chat_marks`의 `delivery`)

엔진이 다른 대화로 전달해 만든 **첫 입력**만 알림이 되고 사용자가 직접 보낸 입력은 알리지 않는다. 처음에는 `newchat` 삭제 방지 표식과 request_id로 이를 추정했지만 삭제 뒤 같은 접미의 사용자 입력이 전달로 오인되었다 ([[review-lessons]]의 L14793.0). 현재는 새 대상 대화·턴을 만드는 `addInputChat`(`core/store/assistant.go`)이 같은 transaction 안에서 `chat_marks`에 `delivery:<chat>:<turn>` 표식을 쓰고, `DesignNotices`는 이 표식만 본다(`designNoticeDeliverySQL`). 일반 입력 경로는 예약 접두 request_id를 중복 조회 전에 거부한다 (`core/store/design_chats.go`의 `checkDesignUserRequest`). 저장 규칙은 [[storage-sqlite]]의 `chat_marks` 절에 있다.

## 상태 파일과 구독

| 파일 | 내용 |
| --- | --- |
| 홈 `config/push.json` | VAPID 개인 키(`key`)와 구독 배열 `devices[]{id,origin,endpoint}` |
| 홈 `data/push.json` | 기록된 사건 키 집합 `keys` 하나 |

- 기기 id는 `sha256(origin + "\x00" + endpoint)`다 (`pushID`). `config()`가 읽을 때 id가 origin·endpoint와 맞는지, endpoint가 허용 서비스인지, 중복 id가 없는지 검사한다.
- 쓰기는 공용 JSON 저장기 `writeConfigJSON`을 `pushWrite`가 감싼 것이다. 별도 파일 교체 절차를 다시 만들지 않으며 오류에는 경로·endpoint를 넣지 않는다. 손상·읽기·저장 실패는 빈 상태로 덮지 않고 오류로 올린다.
- 설정 파일이 없을 때 `status`가 처음 호출되면 키를 만들어 저장한다.
- 구독은 같은 id가 이미 있으면 그대로 돌려주고 아니면 목록에 더한다. 시작 번호나 baseline 동기화가 없으므로 구독 등록은 알림 감시와 같은 잠금을 잡지 않는다. 새 기기는 등록 뒤 처음 생기는 푸시 요구 키부터 받는다.
- endpoint는 HTTPS 기본 포트·자격정보 없음·IP 아님·`fcm.googleapis.com`·`updates.push.services.mozilla.com`·`push.apple.com` 하위 host만 받는다 (`pushEndpoint`).

### HTTP 경로

`GET /api/push?device=`(공개 키와 같은 origin의 자기 상태), `POST /settings/push/subscribe|unsubscribe|test`. 로컬 HTTP에서는 `/api/push`만 미지원으로 답하고 쓰기는 409다. 입력 필드는 정확히 하나이고(구독은 `endpoint`, 나머지는 `device`) 대소문자·중복 변형은 거부한다 (`pushInput`). 다른 origin의 기기는 404다 (`pushMissing`). 알림 내용을 읽는 HTTP 경로는 없다.

## 발신과 소유 경계

- `dispatch`가 이번 깨어남에서 푸시를 요구하는 새 키가 있었는지(`fresh`)를 모아 `sendPending`을 부른다. `sendPending`은 잠금 아래에서 기기마다 flight를 열고 `sendDevice`를 고루틴으로 띄운다. **이미 발신 중인 기기는 건너뛴다**: 같은 빈 푸시가 가는 중이기 때문이다. 네트워크를 기다리는 동안 상태 잠금을 잡지 않는다.
- 발신 결과는 두 가지만 처리한다. 404·410이면 그 구독을 만료로 지우고(`expire`), 그 밖의 실패는 경고 로그만 남긴다. 키는 발신 전에 이미 기록돼 있어 같은 키를 다시 보내는 경로는 코드에서 찾지 못했다(실패한 푸시는 사라질 수 있고 사건은 받은편지함에 남는다).
- **늦은 결과가 새 구독을 덮지 않는다.** `expire`는 flight 시작 때의 구독 값 전체와 지금 저장된 값이 같을 때만 지우고, 만료·해제는 같은 기기의 진행 flight를 `cancelFlights`로 취소한다. `unsubscribe`는 반환 전에 합류한다. [[review-lessons]]의 L14683.0이 이 경계를 고친 이력이다.
- **요청이 끝나도 연결 작업이 남지 않는다.** `sendPush`는 호출자 context에 10초 제한을 건다. 기본 transport를 쓸 때는 `pushConnections`가 DNS 조회·TCP dial·TLS handshake를 **전송 소유 context**로 실행하고 반환 전에 `close()`로 늦은 시작을 막고 진행 중 수립을 합류하며 연결을 닫는다 (L14538.0). DNS 결과가 loopback·사설·링크로컬·`100.64.0.0/10` 주소면 연결하지 않고 redirect는 따르지 않는다 (`pushDialWith`).
- 테스트의 발신 카운터: transport 대역은 기기마다 도는 `sendDevice` 고루틴에서 상태 잠금을 잡기 전에 동시에 불린다. 그래서 `push_send_test.go`의 `pushSends`(잠금이 있는 `add`/`count`)가 호출 수를 센다 ([[review-lessons]]의 L18624.0).
- UI 종료는 context를 취소하고 `noticeWatch.sends`로 모든 발신을 합류한 뒤 Store를 닫는다 (`watchNotices`의 defer).

## 기기 테스트의 송신 경계

`cmd/theora/push_devices_test.go`의 `TestPushDevices`는 허용된 서비스 형식의 endpoint로 구독하지만, `pushStore.transport`에 `pushTestTransport`를 주입해 외부 서비스에 송신하지 않는다. 대역은 `cmd/theora/push_wire_test.go`에 정의된 `http.RoundTripper` 함수 어댑터다. 정상 사례는 201 응답을 돌려주어 `p.test`의 200 결과를 확인한다. 쓰기 실패 사례는 별도 Store에서 410을 돌려주고 `p.write` 실패를 주입해 만료 저장이 실패하면 500을 반환하고 기존 설정 파일이 바뀌지 않는지 확인한다.

이 경계는 구독·서명·응답 분류와 만료 처리의 실제 호출 경로를 유지하면서 외부 네트워크와 서비스 상태에 의존하지 않기 위한 것이다. `pushStore.test`는 저장된 구독과 transport를 읽어 `sendPush`에 넘기며, transport가 없을 때만 기본 네트워크 transport를 만든다 (`cmd/theora/push_devices.go`, `cmd/theora/push_wire.go`). 별도의 `TestPushWire`는 대역으로 빈 본문·서명과 상태 분류를 확인하고 주입한 dial과 `net.Pipe`로 취소 수명도 검사한다. 이 테스트 코드를 읽은 것은 실제 서비스 수용이나 기기 수신을 확인한 뜻이 아니다.

## 감시

`watchNotices`는 한 소비자가 출처별 Store `DataVersion`, 커밋 신호(`c.signals.takeCommits`), 프로젝트 목록 변경, 홈 `run.state` 변화, Jev 경고 신호를 공유한다. **타이머나 60초 안전망은 없다.** 출처마다 마지막 `DataVersion`을 기억해 바뀌지 않았으면 읽지 않고, 조회·저장에 실패한 출처는 `failed`에 두고 다음 깨어남에 다시 검사하며 다른 출처를 막지 않는다. 등록 목록에서 빠진 출처의 Store는 닫는다. `inspect`와 `dispatch`의 홈 사건 기록은 `noticeMu`를 잡아 두 쪽의 기록 순서를 하나로 정한다 (테스트는 `sync.Locker` 래퍼로 같은 잠금에 닿는지 확인한다, L14995.0). 운영에서 쓰는 감시 진입은 `consoleControl.watchNotices` 하나다 (L14900.0).

## 기기 쪽

- `66-push.js`는 권한을 **받기 버튼의 직접 조작에서만** 요청한다. 구독 뒤 서버 등록이 성공하면 `{device}`를 같은 출처의 IndexedDB(`theora-push`/`state`/`device`)에 쓰며, 저장에 실패하면 서버 구독을 해제한다. 끄기는 이 기기만 대상임을 확인하는 대화상자 뒤 서버 해제 → 브라우저 구독 해제 순으로 하고 각 실패를 따로 알린다. iOS는 홈 화면 앱으로 추가한 뒤에만 켠다. 방문할 때 상태를 대조하되 동의 없이 구독을 만들지 않는다. 세 버튼은 휴대폰에서 넘치지 않도록 공용 `row` 규칙을 함께 쓴다 (L14935.0).
- `push-worker.js`는 푸시를 받으면 **언제나 같은 일반 알림**(제목 `Theora`, 본문 `Theora에 새 알림이 있습니다`, tag `theora:general`)을 직렬 큐로 하나 표시한다. 서버에 사건 내용을 묻지 않고 위치도 저장하지 않는다. 알림을 누르면 같은 origin의 열린 창을 `/design`으로 옮기거나 새 창을 연다. 표시는 서버의 사건 기록과 별개이며 읽음·승인 처리가 아니다.

## 받은편지함과의 관계

받은편지함(`docs/core/DESIGN.md` §19)은 그대로 있다. 푸시는 "새 일이 있다"는 신호일 뿐이고 읽음·숨기기·Task 상태를 바꾸지 않는다. 설정의 알림 탭은 기기 알림 영역(`#push-settings`)과 회고 카드를 담는다.

## 아직 확인하지 못한 것

- 실제 폰에서의 수신, 설치형 PWA에서 켜기→테스트→클릭 이동, 착륙 뒤 화면은 설계상 운영자·착륙 확인의 몫이며 이 위키는 결과를 확인하지 못했다. 서비스 수용은 기기 수신을 보장하지 않는다.
- 넘김(handover) 분석 대화를 새로 여는 운영 코드는 없다. 이미 저장된 넘김 대화는 일반 대화로 읽히고 쓸 수 있다 ([[design-chat]]).
- 본문 없는 푸시로 바꾼 작업의 설계 파일(`docs/design/cleanup-console.md`)과 원 설계 `docs/design/telegram-to-push.md`는 저장소에서 읽지 못했다. 위 내용은 현재 코드와 `docs/core/DESIGN.md`로 확인한 것이다.

관련 페이지: [[review-lessons]], [[storage-sqlite]], [[console-ui]], [[engine-process]], [[recent-goals]].
