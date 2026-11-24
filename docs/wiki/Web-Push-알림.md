---
description: 대화 알림 push가 기기 키로 암호화되어 대화 주소를 싣고, 서비스 워커가 알림 클릭 때 열린 콘솔 창 안에서 그 대화로 이동하는 현재 구조와 이유
---

# Web Push 알림

폰 알림을 누르면 그 알림이 가리키는 대화가 바로 열린다. 앱이 떠 있으면 페이지를 다시 부르지 않고 그 창 안에서 이동하고, 없으면 그 주소로 새로 연다. 이를 위해 대화 알림 push는 주소·제목·본문 앞부분을 기기 키로 암호화해 싣는다. 콘솔 전체 구조는 [[콘솔]], 알림 감시 goroutine이 속한 호스트는 [[엔진-호스트와-CLI]]에 있다. 설계 결정은 `docs/core/DESIGN.md` §16·§19에도 적혀 있다.

## 한눈에 보는 흐름

1. 폰의 설정 화면이 구독을 만들고 `endpoint`·`p256dh`·`auth`를 서버에 보낸다(`web/src/screens/push/PushController.ts`의 `/settings/push/subscribe` 호출, `cmd/theora/console_push.go`).
2. 알림 감시(`cmd/theora/notice_watch.go`)가 프로젝트 DB의 새 알림 키를 기록하며 보낼 메시지를 메모리 outbox에 넣는다(`cmd/theora/push_notices.go`).
3. 감시 round마다 `sendPending`이 outbox를 기기별 대기열로 옮기고 기기당 송신 goroutine 하나가 암호화해 보낸다(`cmd/theora/push_send.go`, `cmd/theora/push_crypt.go`, `cmd/theora/push_wire.go`).
4. 서비스 워커가 받아 알림을 띄우고, 누르면 열린 창에 메시지를 보내거나 새 창을 연다(`web/public/push-worker.js`, 서버는 `/push-worker.js`로 `dist`의 같은 파일을 내준다: `cmd/theora/console_manifest.go`).
5. 콘솔이 메시지를 받아 앱 안 `navigate`로 대화 화면에 간다(`web/src/screens/push/PushServices.tsx`).

## 기기 기록과 구독

- `pushDevice`(`cmd/theora/push_state.go`)는 `id`(origin+endpoint의 sha256)·`origin`·`endpoint`·`p256dh`·`auth`를 홈 `secrets/push.json`에 둔다. VAPID 키는 같은 파일의 `key`다. 경로는 `pushStore.configPath()`(`config.SecretsIn(p.home)`)가 한 곳에서 계산한다. 송신 상태는 비밀이 아니라 `<home>/data/push.json`이다(`pushStore.data`). 콘솔 push 상태 조회는 키 파일이 없으면 새 키를 만들어 `secrets/`에 저장한다 → [[홈-비밀-디렉터리]].
- `/settings/push/subscribe`는 정확히 `endpoint`·`p256dh`·`auth` 세 문자열만 받는다. 빠짐·중복·추가 필드·빈 값·뒤따르는 자료는 400이다(`pushInput`, `console_push.go`). `unsubscribe`·`test`는 `device` 하나만 받는다. `p256dh`는 base64url 65바이트 P-256 점, `auth`는 16바이트여야 한다(`pushKeys`, `push_crypt.go`).
- 같은 id로 다시 구독하면 키를 새 값으로 바꾼다(`subscribe`, `push_devices.go`).
- `config()`는 키가 없거나 잘못된 기기 기록을 `invalid push state`로 거부한다. 옛 형식(키 없는 기록)을 읽는 분기는 없다. 그래서 이 판본으로 바뀐 뒤 기존 기기 목록은 운영자가 한 번 비우고(`devices`를 빈 목록으로, VAPID `key`는 유지) 폰에서 알림을 다시 켜야 한다. 이 절차와 실제 폰 확인은 DESIGN 밖의 운영 몫이며 이 위키를 쓴 시점에 수행 결과는 확인하지 못했다.

## 암호화와 전송

- `encryptPush`(`push_crypt.go`)는 RFC 8291 aes128gcm이다. 평문·기기 공개 키·auth·서버 임시 ECDH 키·salt를 받아 `salt ‖ rs(4096) ‖ idlen(65) ‖ 임시 공개 키 ‖ 레코드 하나(평문 ‖ 0x02)`를 낸다. 키 유도는 표준 `crypto/hkdf`(SHA-256)다. 평문이 3993바이트를 넘으면 거부한다. 임시 키와 salt를 호출자가 넣는 이유는 RFC 부록의 고정 값으로 같은 바이트를 검사하려는 것이다(`cmd/theora/push_crypt_test.go`, `push_wire_test.go`의 `TestPushWire`).
- `sendPush`(`push_wire.go`)는 선택 `*pushPayload{Body, Topic}`를 받는다. `nil`이면 본문 없는 POST이고, 있으면 `Content-Encoding: aes128gcm`·`Content-Type: application/octet-stream`과 선택 `Topic`(base64url 32자 이하)을 붙인다. VAPID, TTL 86400, redirect 거부, 접속 주소 검증, 404·410 만료 처리는 payload와 무관하게 같다.
- `pushMessage.encrypt`(`push_send.go`)가 메시지를 JSON으로 만들고 기기 키와 새 임시 키·salt로 암호화한다. `Topic`은 sha256(tag) 앞 24바이트의 base64url이다. push 서비스가 `Topic`을 지원하면 폰이 꺼진 동안 쌓인 같은 대화 알림이 마지막 하나로 합쳐진다. 지원 여부는 보장하지 않고 운영에서만 확인한다.

## payload 계약

서버와 워커가 함께 지키는 UTF-8 JSON `{"url","title","body","tag"}`이다(`pushMessage`).

| 필드 | 값 |
|---|---|
| `url` | `/design/<chat>?source=<project 64 hex>` — 출처 id는 프로젝트 경로(슬래시 정규화)의 sha256이다(`noticeRecordProject`). |
| `title` | 대화 제목. Goal 대화(`design_chats.goal_id`가 있는 대화)는 Goal의 현재 제목이고 목적지·tag는 그 대화 그대로다([[Goal-대화]]). 공백을 정리하고 100자(rune)를 넘으면 자르고 `…`. 비면 `Theora`. |
| `body` | 알림 글(답 본문·승인 이유·전달 입력). 연속 공백·줄바꿈을 한 칸으로, 100자 초과 시 `…`. 비면 번역 키 "Theora에 새 알림이 있습니다". |
| `tag` | `theora:chat:<project>:<chat>` |

`pushChatMessage`와 `pushExcerpt`(`push_notices.go`)가 만든다. 대화가 아닌 알림(엔진 정지·재시작, Jev 비용 경고, 실패 선택)과 테스트 알림은 payload 없이 본문 없는 push로 가고, 누르면 `/design`이 열린다. 이 구분은 사람이 정한 범위다.

## 서버: 알림 하나가 push 하나가 되는 길

- **알림 자료.** `pushNotice`의 `Chat`·`Title`·`Text`는 `json:"-"`라 저장되지 않는다. `pushProjectNotices`가 `Store.DesignNotices`(`core/store/design_notices.go`)의 `ChatID`·`Title`·`Text`로 채운다. 새 DB 쿼리는 없다. 실패 선택·엔진·Jev 알림은 `Chat`이 0이다. 실패 선택 알림은 끝나지 않은 Task의 것만 후보가 된다 → [[실패-선택-알림의-수명]].
- **프로젝트 표식.** `noticeRecordProject`(`notice_watch.go`)는 프로젝트를 살필 때마다 `{Key:"project", Baseline:true}`를 함께 기록한다. `recordNotices`는 이 표식이 **이전에** 기록돼 있던 프로젝트의 대화 알림만 대화별 push로 만든다. 표식이 없던 프로젝트(새로 등록했거나 기록 파일이 없음)에서 처음 들어온 새 키는 대화별 push 대신 일반 push 하나가 된다. 새 프로젝트의 지난 대화마다 폰이 울리는 일을 막으려는 것이다.
- **outbox.** `recordNotices`(`push_notices.go`)는 오류만 돌려준다. `Baseline`이 아닌 새 키를 모두 메모리 `pushStore.outbox`에 넣되, 키 집합을 디스크에 저장한 **뒤에만** 공개한다. 같은 tag는 나중 것이 앞 것의 자리에서 덮는다(`pushEnqueue`). tag가 없는 일반 항목은 따로 쌓인다. outbox는 디스크에 쓰지 않으므로 보내기 전에 프로세스가 죽으면 그 push는 나가지 않는다(받은편지함과 안 읽은 표시는 그대로 남는다). 예전의 "보낼 것 있음" bool과 `noticeWatch.fresh` 누적은 없다.
- **보내기.** `sendPending(ctx, wg)`은 outbox가 비면 설정 파일도 읽지 않고 돌아간다. 아니면 기기마다 `queueDevice`로 대기열에 넣는다. 대기 중인 같은 tag는 내용만 바뀐다. 일반 항목은 그 기기에 일반 push가 보내는 중이거나 대기 중이면 버린다. 이 호출은 `noticeWatch.dispatch`가 round마다 한다.
- **송신 goroutine의 수명.** 기기마다 대기열이 있을 때만 `sendDevice` goroutine 하나가 돈다. `pushFlight`로 `p.flights[device]`에 등록하고 `noticeWatch.sends` WaitGroup에 더하며, 대기열이 비면 등록을 지우고 끝난다. 구독 해제와 404·410 만료가 쓰는 기존 `cancelFlights`가 그 ctx를 취소하면 남은 대기열을 버리고 끝나고, 해제는 종료를 기다린다(`push_devices.go`). 404·410이면 `expire`로 기기를 지운다. `test()`는 대기열과 별개의 본문 없는 1회 송신이다. 보낼 것이 없으면 goroutine도, 폴링도 타이머도 없다.
- **취소된 송신은 세지 않는다.** `queueDevice`는 그 기기의 `p.flights`를 훑을 때 `flight.ctx.Err() != nil`인 flight를 건너뛴다. 건너뛴 flight는 송신자 후보(`flight.queue`)도 아니고 일반 알림이 진행 중인지 보는 `generalActive`에도 들지 않는다. 살아 있는 송신자가 없으면 새 flight와 `sendDevice`가 시작되므로, 구독을 해제하거나 만료된 뒤 같은 기기를 다시 등록했을 때 그 뒤 알림은 새 송신으로 한 번 도착한다. 건너뛰기를 두지 않으면 알림이 곧 끝날 취소된 flight의 queue에 붙어 보내지지 않고 버려지고, 취소된 flight의 `active`가 일반 알림이면 새 일반 알림도 막힌다. 등록과 삭제 시점은 바꾸지 않았다. flight 등록은 "끝나지 않은 송신"의 추적도 맡아서 `unsubscribe`가 `cancelFlights`가 돌려준 flight의 `done`을 기다리는 데 쓰이기 때문이다. 그래서 살아 있는지는 등록 여부가 아니라 flight 자신의 ctx가 답한다. 취소된 이전 송신의 transport 호출이 돌아오기 전에 새 송신이 시작될 수 있으나, 살아 있는 queue 송신자는 기기마다 하나라는 규칙은 유지된다. `test()`의 flight도 요청 ctx를 `pushFlight.ctx`에 담아(`push_devices.go`) 요청이 취소되면 transport가 돌아오기 전에도 새 일반 알림을 막지 않는다. 취소가 없을 때의 동작(진행 중 송신에 이어 붙기, 진행 중인 일반 알림이 있으면 일반 알림 버리기)은 그대로다.
- **깨우는 수의 상한.** 한 round에 대화당 하나, 대화가 아닌 알림이 있으면 일반 하나를 더한 것을 넘지 않는다. 같은 대화의 새 글이 보내는 중에 오면 끝난 뒤 새 글 하나가 나간다.

## 서비스 워커와 콘솔

- **push 받기**(`web/public/push-worker.js`의 `showNotice`). `event.data.json()`의 `url`이 `^/design/[1-9]\d*\?source=[0-9a-f]{64}$`와 맞고, `tag`가 `theora:chat:<같은 source>:<같은 chat>`이며 `title`·`body`가 문자열일 때만 `showNotification(title, {body, tag, renotify:true, data:{url}})`을 띄운다. 그 밖(본문 없음, 깨진 JSON)은 `theora:general` tag의 일반 알림이고 `data.url`은 `/design`이다. 같은 tag는 알림 하나를 바꿔 끼우므로 서로 다른 대화의 알림은 따로 남는다. 기존 직렬화 큐는 유지한다. 워커는 fetch를 하지 않는다.
- **클릭.** 검증된 `data.url`(실패 시 `/design`)을 목적지로 삼아 같은 origin 창을 focused → visible → 첫 창 순으로 고르고 `focus()`를 먼저 부른다. 성공한 창에만 `postMessage({type:'theora-open', url})`를 보내고, focus가 실패했거나 창이 없을 때만 `openWindow(url)`을 부른다. 이렇게 순서를 정한 이유는 같은 알림으로 두 창이 이동하는 일을 막는 것이다. 예전처럼 `WindowClient.navigate()`로 페이지를 다시 부르지 않는다. 그 방식은 HTML·JS·SSE `base`와 스켈레톤을 모두 다시 거쳤다.
- **콘솔 쪽**(`PushServices`의 `destination`·`sameChat`). `navigator.serviceWorker`의 `message`에서 `type`이 `theora-open`이고 URL이 같은 origin이며 콘솔이 아는 화면 주소(`readAddress`)일 때만 받는다. 이미 같은 대화(경로와 `source`가 같음)가 열려 있으면 아무것도 하지 않는다. 아니면 문서 재로드 보류가 풀리기를 기다린 뒤(`useReload().settle()`) 앱 안 `navigate(url)`로 이동한다. 기다리는 동안 다른 주소 이동이 있으면 순번이 바뀌어 이 이동은 버려지고, 이동이 실패하면 `다시 시도` 링크가 든 토스트를 띄운다. 입력 중이던 초안은 앱 안 이동이 보존하고 문서 재로드만 막는다.
- **재접속.** 숨었던 앱이 다시 보이면 기존 규칙대로 SSE를 다시 열고 `base`로 따라잡는다([[콘솔#브라우저 자산]]). 알림으로 이동한 대화는 `base`를 기다리지 않고 바로 그리므로 대화 읽기가 한 번 더 일어날 수 있다. 첫 표시를 빠르게 하는 쪽을 골랐고 정합성은 `base`가 맡는다.

## 하지 않기로 한 것

- 완전히 종료된 앱의 냉기동 단축(대화 읽기를 SSE `base`와 나란히 미리 시작하는 것): 미리 읽은 뒤 `base` cursor 전의 변경을 놓칠 수 있어 서버 쪽 일관성 설계가 따로 필요하다. 목록을 거치지 않는 데까지만 했다.
- outbox 영속, 기기별 journal·위치·baseline.
- 대화가 아닌 알림의 목적지·내용 확장: 지금처럼 `/design`, 본문 없음.
- Apple·FCM의 `Topic` 지원, iOS의 `renotify`·`focus` 동작은 보장하지 않는다.

## 테스트

- 서버: `cmd/theora/push_wire_test.go`·`push_crypt_test.go`(암호화·요청 형태), `push_devices_test.go`(`TestPushDevices`), `console_push_test.go`(`TestConsolePushAPI` 등), `push_notices_test.go`(`TestPushNotices`), `push_send_test.go`(대기열·교체·해제, `checkPushCancelledFlight`가 구독 해제 중 대화·일반 알림과 취소된 `test` 요청 세 경우에서 transport가 첫 송신을 잡고 있는 동안 새 알림이 정확히 한 번 도착하는지 본다), `notice_watch_test.go`(`TestPushWatch`).
- 화면·워커: `web/src/screens/push/settings.test.tsx`(구독·켜기·끄기), `web/src/screens/push/worker.test.ts`(`web/public/push-worker.js`를 읽어 워커 동작을 돈다), `web/src/screens/push/navigation.test.tsx`(메시지를 받아 이동). 서버가 `/push-worker.js`를 내주는 경로는 `cmd/theora/console_browser_test.go`가 본다. 이 위키를 쓰면서 테스트를 실행하지는 않았다.
- 실제 폰의 표시·소리·잠금 화면, Tailscale HTTPS 주소에서의 동작은 자동 검사로 확인되지 않는다.
