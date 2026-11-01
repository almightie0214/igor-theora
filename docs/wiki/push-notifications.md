---
description: Telegram을 대신하는 기기별 PWA Web Push의 사건 수집·journal·구독·발신·서비스 worker 구조와 소유 경계, 지워진 Telegram 경로, 확인하지 못한 부분
---

# 기기별 푸시 알림 (telegram-to-push)

설계 `docs/design/telegram-to-push.md`의 결과다. 이 파일에는 등록 당시 보충(전달 첫 입력의 출처 변경)만 남아 있어, 전체 규칙은 `docs/core/design/19-notify.md`의 §19.4·§19.9–§19.12와 `13-security.md`·`18-console.md`의 push origin 절이 정본이다. 위키는 읽은 코드로 아래를 확인했고 테스트를 다시 실행하지 않았다.

## 결과

- 사람에게 알리는 길은 콘솔 받은편지함과 **기기별 Web Push** 둘이다. Telegram 봇·`telegram.json`·`/run` 같은 명령 채널·보고자(briefer) 브리핑은 코드에서 사라졌다. `cmd/theora`와 `core`에서 Telegram을 읽거나 쓰는 운영 코드는 찾지 못했다. 남은 이름은 옛 DB를 새 표로 옮기는 `core/store/notice_data.go`, 옛 대화 `kind='telegram'`을 세는 테스트, 테스트 helper 이름(`telegram_contract_test.go`), 버튼 렌더 예외 목록의 옛 액션 이름(`views.js.d/14-base.js`)이다 ([[storage-sqlite]]).
- 푸시는 **본문이 빈 신호**다. 서비스에는 알릴 내용을 보내지 않고 PC의 journal에서 기기가 직접 읽어 간다. 그래서 payload 암호화 키를 저장하지 않고, 서비스 수용이 곧 기기 수신을 뜻하지도 않는다 (`cmd/theora/console/push-worker.js` 첫 주석, `push_wire.go`, §19.9).
- 알림 대상은 UI 프로세스가 소유한다. 엔진이 꺼져도 UI의 감시와 발신은 계속된다 (`cmd/theora/ui_lifecycle.go`의 `serveConsoleControl`이 `watchNotices`를 띄운다, [[engine-process]]).
- 하지 않는 것: 푸시 표시를 읽음·승인·답으로 취급하는 것(표시 위치는 서버 발신 위치와 별개다), 정상화(`restart_steady`)를 푸시 사건으로 만드는 것, 로컬 HTTP(`127.0.0.1`)에서의 푸시. 외부 앱 origin은 포트 없는 `.ts.net` HTTPS(폰의 `tailscale serve`)뿐이다 (`push_wire.go`의 `pushOriginValid`, `push_origin.go`의 `pushOrigin`, [[console-ui]]).

## 한눈에 보는 흐름

```text
출처 DB 커밋 / 홈 run.state / 프로젝트 목록 / 60초 안전망
  → notice_watch.go: noticeWatch.check → inspect → noticeRecordProject
  → push_notices.go: recordNotices   (사건 키 집합 + journal 항목을 한 번의 파일 교체로 저장)
  → push_send.go: sendPending        (기기마다 독립 flight)
  → push_wire.go: sendPush           (VAPID 서명한 빈 POST)
  → 기기: push-worker.js             (GET /api/notices → 알림 표시 → 위치 저장)
```

## 코드 위치

| 책임 | 위치 |
| --- | --- |
| 사건 원천 읽기: 대화 완료 답·전달 첫 입력·활성 비서 승인·첫 모델 순환 | `core/store/design_notices.go`의 `Store.DesignNotices`·`ModelCycleNotices`, `cmd/theora/push_notices.go`의 `pushProjectNotices`와 `cmd/theora/cycle_notice.go` ([[fresh-attempt]]) |
| 운영 사건: 반복 재기동 실패·엔진 정지·Jev 90% | `push_notices.go`의 `pushSystemNotices`와 `notice_watch.go`의 `dispatch`(`judgeNotices`), 원문 판정은 `console_parent_notice.go`·`console_snapshot.go`의 `consoleRestartNotice`·`consoleStopNotice` |
| 감시 루프 | `cmd/theora/notice_watch.go`의 `consoleControl.watchNotices` / `watchNoticeTicks`, `noticeWatch`, `noticeBaseline` |
| 상태 파일과 구독 | `push_state.go`(`pushStore`, `pushConfig`, `pushData`), `push_devices.go`(`subscribe`·`unsubscribe`·`notices`·`test`·`sent`·`expire`) |
| 발신 | `push_send.go`(`sendPending`, `sendDevice`), `push_wire.go`(`sendPush`, `pushConnections`), `push_keys.go`(VAPID ES256) |
| HTTP | `console_push.go`(`ownedRequest`, `pushRead`, `pushWrite`, `consolePushJSON`), `push_origin.go`(`pushPath`, `pushRequestAllowed`) |
| 기기 쪽 | `cmd/theora/console/console.js.d/66-push.js`(권한·구독·IndexedDB 기기 기록), `console/push-worker.js`(알림 표시·클릭 이동), 설정 화면 `views.js.d/44-settings.js`의 `notify` 탭(`#push-settings`) |

## 사건과 journal

- journal 행은 `seq,key,project,title,body,url,target`이다 (`pushNotice`). `target`이 비면 모든 기기, 값이 있으면 그 기기 id 하나가 대상이며 조회(`pushStore.notices`)와 발신(`sendPending`)이 같은 판정 `pushForDevice`를 쓴다. 테스트 알림만 target을 가진다 (`pushStore.test`).
- 중복 방지는 번호의 최대값이 아니라 `(project, key)` 집합(`pushData.Keys`)이다. 턴이 먼저 만들어져도 늦게 끝날 수 있어 번호 워터마크로는 놓치기 때문이다 (`pushProjectNotices` 주석). `recordNotices`가 새 키와 journal 항목을 한 번의 `saveData`로 게시하므로 키만 남고 알림이 빠지지 않는다.
- **baseline.** 처음 보는 출처는 `watch-baseline` 표식을 함께 기록하며 그때 존재하던 완료 답·전달 입력은 key만 저장하고 journal 항목을 만들지 않는다. 오래된 사건을 소급 발송하지 않으려는 것이다. 예외로 `approval:` 키(현재 활성 승인)는 baseline에서도 알린다 (`recordNotices`).
- 운영 사건은 홈에서만 만든다. 반복 재기동 실패는 시작 시각의 `restart-failing:<시각>` 하나이고(횟수 갱신은 새 사건이 아니다), 정상화 `restart_steady`는 받은편지함에만 보인다. Jev 90%는 Jev 판정 admission(`jevCall.admit`)이 프로젝트 `usage` 합계로 계산해 UI 프로세스로 보내는 `jevWarning` 신호를 알림 감시가 받아 `jev-warning:<UTC 월>` 키로 journal에 기록한다(`noticeWatch.dispatch`의 `judgeNotices`, `cmd/theora/judge_notice.go`, `notice_watch.go`; 홈 원장이나 경고 행 저장소는 없다, [[judge-service]]). 이전 키 `judge-90:<UTC 월>`을 잡는 별칭 코드는 현재 저장소에서 찾지 못했다.
- 플랫폼 문구(테스트 알림, Jev 알림, 운영 사건)는 만드는 순간 `lang.Current()`로 번역해 저장하고 이후 번역·재작성하지 않는다. 사람·agent가 쓴 대화 원문도 그대로다. HTTP 오류는 `consolePushJSON`이 응답 시점의 PC 언어로 번역하며 상태 코드는 그대로다. 번역 id는 `core/lang/<code>/notice.json`에 있다.

## 전달 첫 입력의 출처 (`chat_marks`의 `delivery`)

엔진이 다른 대화로 전달해 만든 **첫 입력**만 알림이 되고 사용자가 직접 보낸 입력은 알리지 않는다. 처음에는 `newchat` 삭제 방지 표식과 request_id로 이를 추정했지만 삭제 뒤 같은 접미의 사용자 입력이 전달로 오인되었다 ([[review-lessons]]의 L14793.0). 현재는 새 대상 대화·턴을 만드는 `addInputChat`(`core/store/assistant.go`, `AddForwardChat`·`AddTopicChat`이 공유)이 같은 transaction 안에서 `chat_marks`에 `delivery:<chat>:<turn>` 표식을 쓴다. 같은 request_id의 기존 입력을 돌려주는 경로에는 표식을 소급해 쓰지 않는다. `DesignNotices`는 이 표식만 보고(`designNoticeDeliverySQL`), 표식이 없는 과거·옛 writer의 턴은 첫 입력 알림에서만 제외한다. 완료 답·안내·오류는 계속 알린다. 일반 입력 경로는 `handover:`·`forward:`·`newchat:`·`carried:` 접두 request_id를 중복 조회 전에 거부한다 (`core/store/design_chats.go`의 `checkDesignUserRequest`, `cmd/theora/console_design_delivery.go`). 저장 규칙은 [[storage-sqlite]]의 `chat_marks` 절을 본다.

## 상태 파일과 구독

| 파일 | 내용 |
| --- | --- |
| 홈 `config/push.json` | VAPID 개인 키(`key`)와 구독 배열 `devices[]{id,origin,endpoint,start}` |
| 홈 `data/push.json` | 단조 증가 `seq`, 키 집합 `keys`, `journal`, 기기별 발신 위치 `positions` |

- 기기 id는 `sha256(origin + "\x00" + endpoint)`다 (`pushID`). `config()`가 읽을 때 id가 origin·endpoint와 맞는지, 시작 번호가 음수가 아닌지, endpoint가 허용 서비스인지 검사한다.
- 쓰기는 기존 공용 JSON 저장기 `writeConfigJSON`(임시 파일+rename, 디렉터리 0700·파일 0600)을 `pushWrite`가 감싼 것이다. 별도 파일 교체 절차를 다시 만들지 않으며 오류에는 경로·endpoint를 넣지 않는다. 손상·읽기·저장 실패는 빈 상태로 덮지 않고 오류로 올린다.
- 설정 파일이 없을 때 `status`가 처음 호출되면 키를 만들어 저장한다 (`pushStore.status`).
- 구독 등록은 알림 감시와 같은 잠금(`consoleControl.noticeMu`) 안에서 모든 출처를 `noticeBaseline`으로 먼저 동기화한 뒤 그 시점의 `seq`를 시작 번호로 저장한다. 그래서 새 기기는 등록 전 사건을 받지 않는다. 출처 목록이나 DB 조회가 실패하면 등록하지 않는다. 이미 활성인 구독을 다시 등록해도 시작 번호를 밀지 않고, 해제 뒤 재등록은 새 시작 번호를 받는다.
- endpoint는 HTTPS 기본 포트·자격정보 없음·`fcm.googleapis.com`·`updates.push.services.mozilla.com`·`push.apple.com` 하위 host만 받는다 (`pushEndpoint`).

### HTTP 경로

`GET /api/push?device=`(공개 키와 같은 origin의 자기 상태), `GET /api/notices?device=&after=`(고정 번호 J까지의 자기 대상 행과 `through`), `POST /settings/push/subscribe|unsubscribe|test`. 로컬 HTTP에서는 `/api/push`만 미지원으로 답하고 나머지는 409다. 입력 필드는 정확히 하나이고 대소문자·중복 변형은 거부한다 (`pushInput`). 조회는 journal·발신 위치·받은편지함 숨김을 바꾸지 않는다. 다른 origin의 기기는 404다 (`pushMissing`).

## 발신과 소유 경계

- `sendPending`은 잠금 아래에서 journal 경계 `d.Seq`를 고정한 뒤 기기마다 flight를 연다. 기기 위치(`max(positions, start)`) 뒤에 그 기기 대상 행이 없으면 푸시 없이 위치만 경계로 올리고(`sent`), 있으면 빈 푸시가 수용된 뒤에만 저장한다. 한 기기의 진행 중 발신은 중복 시작하지 않는다. 네트워크를 기다리는 동안 설정·journal 잠금을 잡지 않는다.
- 수용 뒤 기록 실패나 중단은 재전송될 수 있다(최소 한 번). 서비스가 404·410이면 그 구독을 만료로 지운다 (`expire`).
- **늦은 결과가 새 구독을 덮지 않는다.** 결과를 적용할 때는 flight 시작 때의 구독 snapshot(`pushDevice` 값 전체)과 지금 저장된 구독이 같은지 비교한다 (`sent`, `expire`). 같은 endpoint로 해제 후 재등록한 구독은 시작 번호가 달라 다른 값이다. 만료·해제는 같은 기기의 다른 진행 flight를 `cancelFlights`로 취소하고, `unsubscribe`는 반환 전에 합류한다. L14683.0이 이 경계를 고친 이력이다.
- **요청이 끝나도 연결 작업이 남지 않는다.** `sendPush`는 호출자 context에 10초 제한을 건다. 기본 transport를 쓸 때는 `http.Client.Timeout`이나 `DisableKeepAlives`만 믿지 않고 `pushConnections`가 DNS 조회·TCP dial·TLS handshake를 요청과 분리된 transport context 대신 **전송 소유 context**로 실행하고, 반환 전에 `close()`로 늦은 시작을 막고 진행 중인 수립을 합류하며 열린 연결을 닫는다 (`push_wire.go`, L14538.0). DNS 결과가 loopback·사설·링크로컬·`100.64.0.0/10` 주소면 연결하지 않고 redirect는 따르지 않는다 (`pushDialWith`).
- UI 종료는 context를 취소하고 `noticeWatch.sends`로 모든 발신을 합류한 뒤 Store를 닫는다 (`watchNoticeTicks`의 defer). 기기 끄기는 그 기기의 진행 발신만 취소·합류한다.

## 감시

`watchNoticeTicks`는 한 소비자가 출처별 Store `DataVersion`, 커밋 신호(`c.signals.takeCommits`), 프로젝트 목록 변경, 홈 `run.state` 변화, 60초 안전망을 공유한다. 출처마다 마지막 `DataVersion`을 기억해 바뀌지 않았으면 읽지 않고, 조회·저장에 실패한 출처는 `failed`에 두고 다음 깨어남에 다시 검사하며 다른 출처를 막지 않는다. 등록 목록에서 빠진 출처의 Store는 닫는다. `inspect`와 `dispatch`의 홈 사건 기록은 `noticeMu`를 잡는다. 이 하나의 잠금이 감시와 구독 등록의 순서를 정한다 (테스트는 `sync.Locker` 래퍼로 두 쪽이 같은 잠금에 닿는지 확인한다, L14995.0). 진행 중 새 journal 행이 생기면 `sendDevice`가 수용 뒤 감시를 다시 깨운다.

운영에서 쓰는 감시 진입은 `consoleControl.watchNotices` 하나다. Telegram 시절의 별도 감시 wrapper와 nil push 분기는 제거되었다 (L14900.0).

## 기기 쪽

- `66-push.js`는 권한을 **받기 버튼의 직접 조작에서만** 요청한다. 구독 뒤 서버 등록이 성공하면 `{device, after}`를 같은 출처의 IndexedDB(`theora-push`/`state`/`device`)에 쓰며, 저장에 실패하면 서버 구독을 해제한다. 끄기는 이 기기만 대상임을 확인하는 대화상자 뒤 서버 해제 → 브라우저 구독 해제 순으로 하고 각 실패를 따로 알린다. iOS는 홈 화면 앱으로 추가한 뒤에만 켠다. 방문할 때 상태를 대조하되 동의 없이 구독을 만들지 않는다.
- 세 버튼(`이 기기에서 알림 받기`·`이 기기 알림 끄기`·`테스트 알림`)은 휴대폰에서 넘치지 않도록 공용 `row` 규칙을 함께 쓴다 (`44-settings.js`, L14935.0).
- `push-worker.js`는 서버가 `/push-worker.js`로 낼 때 일반 알림 문구 `Theora에 새 알림이 있습니다`를 PC 선택 언어로 치환해 보낸다 (`console_manifest.go`의 `consoleAppAsset`). 푸시를 받으면 직렬 큐로 `readState` → `/api/notices?device=&after=`를 읽고 대상 알림을 모두 표시한 뒤에만 `through`를 저장한다 (`savePosition`은 그 사이 기기가 해제·교체되지 않았을 때만 쓴다). 빈 결과·조회 실패·저장 실패에도 일반 알림 `Theora에 새 알림이 있습니다`(이동 `/design`)를 보여 준다. 알림 tag는 `[origin, project, key]`라 같은 사건은 하나로 합쳐진다. 클릭은 `consolePath`가 허용한 같은 origin의 콘솔 상대 주소만 열고 외부 주소는 `/design`으로 바꾼다. 표시 위치는 서버의 발신 위치와 별개이며 읽음·승인 처리가 아니다.

## 받은편지함과의 관계

받은편지함(`docs/core/design/19-notify.md` §19.1–§19.3)은 그대로 있다. 푸시 사건은 이 위에 겹친 별도 journal이라 읽음·숨기기·Task 상태를 바꾸지 않는다. 설정의 알림 탭은 이제 기기 알림 영역(`#push-settings`)과 회고 카드를 담는다. 착륙 확인 실패 알림은 받은편지함에만 보이고 푸시 사건 원천에 들어 있지 않다 (`pushSystemNotices`·`DesignNotices`에 착륙 확인이 없음, [[mcp-and-landing-check]]).

## 아직 확인하지 못한 것

- 실제 폰에서의 수신, 설치형 PWA에서 켜기→테스트→클릭 이동, 착륙 뒤 화면은 설계상 운영자·착륙 확인의 몫이며 이 위키는 결과를 확인하지 못했다. 서비스 수용은 기기 수신을 보장하지 않는다.
- 넘김(handover) 분석 대화를 새로 여는 운영 코드는 없다. `AddHandoverChat`은 조율자와 함께 지워졌고 이전에는 Telegram 감시가 열었다 ([[design-chat]]). 이미 저장된 넘김 대화는 일반 대화로 읽히고 쓸 수 있다.
- 기본 설계 §0–§8의 원문은 저장소의 해당 설계 파일에 없어 읽지 못했다. 위 내용은 `19-notify.md` 등 DESIGN과 코드로 확인한 것이다.

관련 페이지: [[review-lessons]], [[storage-sqlite]], [[console-ui]], [[engine-process]], [[recent-goals]].
