# Telegram 알림을 기기별 PWA 푸시로 바꾼다 (telegram-to-push)

사용자는 설치한 Theora 웹 앱에서 기기마다 알림을 켜고 끄며, 대화의 새 답·승인 요청과 운영 알림을 받고 원래 화면으로 이동한다.

## 0. 결과

원래 요청은 https://github.com/almightie0214/igor-theora/issues/945 의 3번을 현재 코드로 검토하고 초안을 만드는 것이다. Telegram·보고자 경로를 PWA Web Push로 바꾸되 새 Go 모듈을 넣지 않는다. 사양 변경이므로 defect_of는 두지 않는다.

사용자 결정:
- 본문 없는 push를 유지한다. PC에서 내용을 읽지 못하면 ‘Theora에 새 알림이 있습니다’라는 일반 알림을 표시한다.
- 알림 설정에는 ‘이 기기에서 알림 받기’, ‘이 기기 알림 끄기’, ‘테스트 알림’을 둔다. 여러 기기를 동시에 구독할 수 있고 각 기기에서 자기 구독만 켜고 끈다. 다른 기기를 원격 관리하는 목록은 만들지 않는다.
- 실제 폰의 설치·권한·잠금 화면 수신 확인은 반영 후 사용자가 자기 환경에서 진행한다. 기종·OS·일정·증거 제출을 등록 전 필수 조건으로 요구하지 않는다. 이 확인은 미실행으로 남기며 자동 검사나 Goal 완료로 실제 수신 성공을 주장하지 않는다.
- 이슈에서 승인된 조율자 넘김의 푸시 공백을 유지한다. 이 Goal 뒤에는 자동 넘김 분석 대화를 새로 만들지 않고 현재 사람 넘김은 받은편지함에 남긴다. 향후 7번의 escalate 대화 생성은 이 Goal에서 구현하지 않는다.

관찰 가능한 결과:
1. 기기 A·B가 서로 독립된 구독을 갖는다. A의 끄기·읽기·구독 만료가 B의 구독과 처리 위치를 바꾸지 않는다.
2. 모든 대화의 새 완료 답·표시 안내·오류와 활성 비서 승인 요청을 알린다. 자기 입력·스트리밍 조각·사용자 중지 자체는 알림으로 만들지 않는다. 엔진이 만든 전달 대화의 첫 입력도 새 메시지다.
3. Jev의 양수 월 상한에 대한 90% 도달은 UTC 월별 한 사건으로 알린다. 상한 기본값·설정 화면 변경은 9번의 범위이며 이 Goal은 현재 설정된 상한을 읽는다. 부모의 반복 실패와 §19.6의 비사용자 엔진 정지도 알린다. 기존 받은편지함과 Goal issue 사본은 유지한다.
4. push는 VAPID 인증된 빈 HTTP 본문이다. service worker가 같은 출처의 `/api/notices`를 읽어 알림을 표시하고, 클릭하면 출처 프로젝트를 포함한 대화·설정·보드 화면으로 간다. 조회 실패에도 알림은 표시한다.
5. Telegram 송수신·설정 경로와 보고자 실행·설정·전용 표를 제거한다. 기존 대화·초안·Goal·Task·run·events·사용량 및 대화 생성 중복 방지 기록은 잃지 않는다.

검증:
- 검토 전: 구현자가 임시 HOME·임시 DB·가짜 HTTP 경계·주입 시각/ticker로 §8의 계약 테스트를 수행한다. 전체 검사는 gate가 한다. 기존 theora.gate.json의 build·vet·affected 테스트·구조 검사·uicheck를 바꾸지 않는다. 별도 Task checks는 []다. 이 설계 대화에서는 빌드·테스트·gate를 실행하지 않았다.
- 착륙 뒤 화면: 운영 세션이 [REVIEW-PROTOCOL §8](../../docs/core/REVIEW-PROTOCOL.md#8-콘솔-화면-검수-착륙-뒤-운영자)에 따라 신판본 UI를 1440×900·1024×768·390×844와 라이트·다크로 확인한다. [UI 디자인 표준](../../docs/core/ui-design-standard.md)·[UI/UX 원칙](../../docs/core/uiux-principles.md)의 영향 범위와 미확인 항목을 revision·환경·캡처와 함께 `.theora/evidence/telegram-to-push/`에 남긴다.
- 착륙 뒤 실제 수신: 사용자가 자기 폰·Tailscale HTTPS 환경에서 여러 기기, 한 기기만 끄기, 앱 종료 상태, PC 조회 실패의 일반 알림, 클릭 이동을 확인한다. 아직 미확인이다.

## 1. 부족한 것과 근거

checkout main의 직접 확인 기준은 `f64834385cfa6af68bddae8ec6f5cc6aff141979`다. 아래 파일을 이 판본 수정 전에 직접 다시 확인했다.

1-1. 설치 manifest는 scope `/`, standalone이다(`cmd/theora/console_manifest.go:12–22`). 그러나 DESIGN은 worker를 두지 않는다(`docs/core/design/18-console.md:28`). 설치 자산을 재사용하고 push-only worker를 더한다.
1-2. 알림 데이터·화면은 Telegram 하나다(`cmd/theora/console_settings.go:101–112`, `cmd/theora/console/views.js.d/44-settings.js:11`). 기기별 구독·journal·발신/조회 격리가 필요하다. control 보유 GET 진입점은 `cmd/theora/ui.go:85–92`이고 일반 조회에는 control이 없다(`cmd/theora/console_api.go:108,288`). 새 상태 소유 GET은 그 진입점에서 연결한다.
1-3. DataVersion·60초 안전망·자동 넘김 생성·전송이 Telegram 감시에 묶여 있다(`cmd/theora/ui_lifecycle.go:334–355,357–415`). 감시 하나를 재사용한다.
1-4. 새 대화/전달의 삭제 표식은 telegram_messages에 쓴다(`core/store/assistant.go:133–177`). 넘김 생성과 소유 표식도 같은 표에 쓰며(`core/store/assistant.go:180–219`, `core/store/design_chats.go:565–579`), 엔진 소유 확인·지시 기록도 이 표를 쓴다(`core/engine/assistant.go:172–196`). 전환 중 reader/writer의 저장 사실을 분리하면 중복 방지와 권한이 깨진다.
1-5. 자동 넘김 생성은 telegramBot 메서드다(`cmd/theora/handover_chat.go:40–50`). 생성은 제거하되 기존 대화·소유 권한·받은편지함은 유지한다.
1-6. 보고자는 별도 job·예약 run을 열고(`core/engine/brief.go:30–71`), Open은 예약 Task를 만들며(`core/store/store.go:58–64`), 설정에도 포함된다(`core/config/config.go:72–80`). 실행·설정 소비자를 먼저 없앤다.
1-7. 콘솔 일반 사건 요약이 보고자 패키지를 부른다(`cmd/theora/console_log_summary.go:490–508`). 필요한 요약을 옮긴 뒤 패키지를 지운다.
1-8. Jev는 월 상한에서 차단·경고하지만 90% 알림은 없다(`core/engine/judge_usage.go:111–132`). 비용 산정과 UTC 월 집계를 재사용한다.
1-9. UI가 polling·알림의 시작·취소·합류를 소유한다(`cmd/theora/ui_lifecycle.go:63–67,79–100`). 삭제 계약의 선언 파일도 필요하다: `cmd/theora/contracts_test.go:810,817,826`, `core/engine/contracts_test.go:264`, `core/store/contract_telegram_chat_test.go:12`.
1-10. Tailscale HTTPS는 평문 HTTP UI에 전달되고(`docs/core/design/18-console.md:15–17`, `cmd/theora/ui_lifecycle.go:68–70`), 기존 Origin 판정도 `.ts.net`에는 HTTPS를 명시한다(`cmd/theora/ui.go:96–101`). backend scheme·TLS·전달 헤더로 앱 origin을 만들면 안 된다.
1-11. Open은 schema 적용 뒤 보충 변경을 실행하고(`core/store/store.go:44–64`), 새 등록 경로의 기존 DB도 연다(`cmd/theora/project_registry.go:172–182`). 중간 VIEW가 없는 DB도 최종 Open으로 직접 이전해야 한다. drop-notice-tables가 해결한다.
1-12. Open은 호출마다 전체 schema를 적용하며(`core/store/store.go:44–54`) 그 안에는 두 전용 표 생성문이 있다(`core/store/schema.sql:64–70`). 외부 프로젝트 쓰기는 새 Store.Open을 호출한다(`cmd/theora/console_project_detail.go:123–128,151–171`). 자동 빠른 실패 복귀도 직전 바이너리를 띄운다(`docs/core/design/15-engine.md:38–40`). 따라서 이미 열린 연결의 SQL만 맞아서는 부족하다. 최종 TABLE을 다시 여는 직전 지원 판본의 schema 설치·보충 변경도 전용 표·VIEW·trigger·예약 행을 재생성하지 않도록 먼저 준비해야 한다. notice-open과 drop-notice-tables가 함께 해결한다.

외부 프로토콜 근거는 [WebKit iOS Web Push](https://webkit.org/blog/13878/web-push-for-web-apps-on-ios-and-ipados/), [표시 요구](https://webkit.org/blog/12945/meet-web-push/), [RFC 8030](https://www.rfc-editor.org/rfc/rfc8030), [RFC 8292](https://www.rfc-editor.org/rfc/rfc8292)다. 실제 폰의 Tailscale 백그라운드 연결은 측정하지 않았다.

## 2. 소유권·저장·기기별 대상

새 core 패키지·역할·Go 모듈은 만들지 않는다. consoleControl이 홈 기기 설정·journal·HTTP 전송·감시를 소유한다. core/store는 대화/승인 조회와 대화 표식 transaction을 소유한다.

- 홈 `config/push.json`: VAPID P-256 개인 키와 구독 배열. 구독은 id·origin·endpoint·시작 journal 번호다. id는 정규화한 origin과 endpoint의 SHA-256이다. 개인 키·endpoint는 자격 자료이며 공개 응답·로그·오류에 넣지 않는다. 브라우저에는 공개 키와 자기 id만 준다. payload 암호화용 p256dh·auth는 저장하지 않는다.
- 홈 `data/push.json`: 단조 증가 seq, `(project,event key)` 중복 방지 집합, journal, 기기별 발신 위치. 행은 `seq,key,project,title,body,url,target`이다. target은 빈 문자열이면 전체 활성 기기, 아니면 구독 id 하나다. 일반 사건은 전체, 테스트는 요청 기기다. target은 서버가 정한다.
- 사건 key·seq·본문·target을 한 파일 교체로 저장하고 성공한 뒤 전송한다. 구독 시작 번호는 설정 등록에 함께 저장한다. 활성 구독 재요청은 시작 번호를 밀지 않고 해제 후 재등록은 그 이후부터 받는다. 등록 전 답은 소급 발송하지 않는다.
- 디렉터리 0700·파일 0600·고유 임시 파일+rename과 UI 소유 mutex를 쓴다. 네트워크 동안 전역 설정 잠금을 잡지 않는다. 손상·I/O 실패는 빈 값으로 덮지 않는다. journal 정리 worker·자동 만료·측정하지 않은 상한은 넣지 않는다.

조회·발신은 같은 대상 판정을 쓴다. 기기 d의 후보는 등록 시작 번호와 처리 위치 뒤이며 `target=='' || target==d`인 행이다. 다른 기기용 본문·url을 반환하거나 전송 계기로 쓰지 않는다.

검사에서 journal 현재 번호 J를 고정한다. 기기 위치 S 이후 J까지 대상이 없으면 push 없이 위치만 J로 저장한다. 대상이 있으면 빈 push 한 번을 보내고 수용될 때만 J로 저장한다. 실패는 전진하지 않는다. 제외된 seq는 대상이 바뀌지 않으므로 건너뛸 수 있다. J 이후 새 사건은 다음 검사 대상이다. A 테스트만으로 B를 깨우지 않는다.

브라우저 표시 위치와 서버 발신 위치는 별개다. notices GET은 journal·발신 위치·다른 기기·받은편지함 숨김·unread를 바꾸지 않는다. 서비스 수용 뒤 기록 전 중단은 재전송될 수 있고 안정된 tag로 중복 표시를 줄인다. 정확히 한 번 수신을 보장하지 않으며 서비스 수용은 폰 수신 성공이 아니다.

## 3. 외부 origin·구독·전송 HTTP

### 외부 앱 origin

push_origin.go의 한 함수가 모든 push GET/POST와 VAPID sub의 origin을 정한다. 기존 Host·Funnel 검사를 통과한 포트 없는 `.ts.net` Host는 `https://<정규화한 Host>`다. backend TLS·URL scheme·Forwarded·X-Forwarded-Proto·X-Forwarded-Host·본문 origin을 근거로 쓰지 않는다. DNS 이름은 소문자로 정규화하고 허용 Host 집합은 넓히지 않는다.

로컬 HTTP 콘솔은 유지하지만 이번 폰 push의 구독 origin은 아니다. 로컬 GET /api/push는 supported=false·비활성 상태만 주고 다른 origin 구독은 보이지 않는다. 로컬의 다른 push 경로는 부작용 없이 409다. HTTP 주소를 VAPID sub로 쓰거나 로컬 브라우저 push 지원을 더하지 않는다.

공통 Host/Origin/Funnel과 민감 GET/설정 POST의 Sec-Fetch-Site 검사를 적용한다. Origin이 있으면 canonical HTTPS origin과 같아야 하며 공통 판정이 허용하던 로컬 Origin을 `.ts.net` 구독 origin으로 저장하지 않는다. Origin 생략은 기존 정책을 유지한다. 기기 id로 접근 권한을 넓히지 않는다.

### 경로

- `GET /api/push?device=<id>`: 공개 키와 해당 origin의 자기 상태. device 생략은 미등록. endpoint·개인 키·다른 기기 목록은 주지 않는다.
- `POST /settings/push/subscribe {endpoint}`: 검증·baseline 동기화 뒤 origin+endpoint별 멱등 등록하고 `{device,after}`를 준다. 활성 구독의 재요청은 시작 위치를 바꾸지 않는다.
- `POST /settings/push/unsubscribe {device}`: 해당 origin의 그 구독만 해제한다. 없음은 멱등 성공, 다른 origin은 404다. 해제를 저장하고 진행 중 기기 전송을 취소·합류한 뒤 응답한다. 늦은 결과가 구독을 살리거나 재등록 상태를 덮지 못한다. 브라우저는 서버 해제 뒤 unsubscribe하고 실패를 구분한다. 이미 수용된 push는 회수하지 못한다.
- `POST /settings/push/test {device}`: 해당 id로 target을 고정한 새 테스트 사건을 기록하고 같은 빈 push 경로를 쓴다. target·origin을 입력으로 받지 않으며 발신·조회 모두 격리한다. 성공은 서비스 수용이다.
- `GET /api/notices?device=<id>&after=<seq>`: 시작 시 journal 번호 J를 고정하고 기기의 시작 위치/after 이후 J까지 대상 행만 준다. through=J는 제외된 행도 포함한다. 공개 행은 `seq,key,project,title,body,url`이며 다른 기기 target은 노출하지 않는다. 음수·비정수·J 초과·중복/미지 query는 400, 없거나 다른 origin 기기는 404다. 사라진 대화/출처는 안전한 현재 화면 이동으로 처리하며 GET으로 승인·완료·읽음을 처리하지 않는다.

GET은 ui.go의 control 보유 분기에서 control의 읽기 handler로 연결하고 쓰기는 기존 action 경계를 쓴다. 전역 상태를 새로 숨겨 넣지 않으며 응답은 no-store다.

### 빈 전송

표준 crypto/ecdsa·elliptic·rand·sha256·encoding/json·base64·net/http로 VAPID를 만든다. ES256 aud는 endpoint origin, exp는 RFC 8292의 24시간 이내, sub는 canonical HTTPS 앱 origin, 서명은 고정 폭 R||S base64url이다. 본문 길이는 0이고 TTL은 RFC 8030의 정수 헤더다. 새 포맷·SDK는 없다.

endpoint는 자격정보·fragment 없는 절대 https와 기본 포트이며 `fcm.googleapis.com`, `updates.push.services.mozilla.com`, `push.apple.com`의 하위 host만 받는다. IP literal·임의 host·로컬/사설 주소·redirect를 거부하고 실제 dial에서도 주소를 검사한다. endpoint가 섞인 오류/응답 본문은 노출하지 않는다. 2xx만 수용, 404/410은 그 구독만 해제, 다른 실패는 위치를 유지하고 기존 감시의 다음 깨어남에 시도한다. UI ctx·기존 10초 HTTP 경계를 쓰며 새 즉시 재시도 루프는 없다.

## 4. 사건과 감시

design_notices.go는 저장된 완료 턴·활성 비서 승인을 읽는다. 완료는 answer·notice·error·delivery의 기존 판정과 맞추고 unread와 무관하다. 낮은 turn id의 늦은 완료를 놓치지 않도록 key 집합을 쓴다. 승인은 run/seq, 답과 엔진이 만든 전달 첫 입력은 turn id로 구별한다. 자기 입력·스트리밍·steered·사용자 중지는 제외한다. 과거 자동 분석 글을 소급 알리지 않고 조율자 넘김만으로 push하지 않는다. 향후 escalate 생성은 구현하지 않는다.

제목/요약은 기존 한 줄 미리보기를 재사용하고 project를 포함한 콘솔 상대 링크를 쓴다. 승인 현재성을 표시 전 조회에서 확인하며 클릭으로 결정하지 않는다. target은 생성 후 바꾸지 않는다.

Jev 방식·cap>0에서 시작/등록 프로젝트를 경로로 중복 제거해 기존 JudgeTotals의 UTC 월 TypeSafe 입력 합과 Cost를 쓴다. cost>=0.9*cap이면 홈 key `judge-90:<UTC 월>`을 한 번 기록한다. 재시작·설정 변경·다른 프로젝트 commit으로 같은 월 사건을 늘리지 않는다. cap=0·로컬/채팅은 제외하고 상한 기본값·강제는 바꾸지 않는다.

부모 restart_failing 시작 시각과 §19.6 비사용자 정지는 홈에서만 만든다. 실패 횟수 갱신은 같은 사건이다. 정상화는 기존 받은편지함 표시만 유지한다.

기존 감시를 notice_watch.go로 옮겨 noticeCommits 소비자 하나를 유지한다. 실제 commit·DataVersion·목록 변경·기존 60초 안전망·홈 run.state를 재사용한다. 초기 완료 답은 baseline이며 새 사건만 기록한다. 조회/저장 실패한 출처는 완료로 확정하지 않고 다음 깨어남에 처리한다. 기기/출처 실패는 다른 대상을 막지 않는다. ctx 취소 뒤 전송·감시·store를 합류하고 새 UI를 띄운다. DB transaction에서 네트워크를 기다리지 않는다.

## 5. 폰과 설정

`/push-worker.js`는 scope `/`의 push·notificationclick만 맡고 fetch 가로채기·오프라인/API 캐시는 없다. 기능 탐지·공개 키·worker 준비를 클릭 전에 끝내며 권한은 ‘이 기기에서 알림 받기’의 직접 조작 안에서 요청한다. 홈 화면 설치·미지원·권한 거부·서버 등록 실패·브라우저 해제 실패를 구분한다. 로컬 HTTP는 미지원 상태이며 세 버튼·자기 상태 외의 목록·이름 입력을 만들지 않는다.

서버 등록 뒤 device·after를 origin별 IndexedDB에 저장한다. 저장 실패를 성공으로 표시하지 않고 서버 구독을 해제한다. 재방문은 상태를 대조하되 동의 없이 구독을 만들지 않는다.

worker는 event.waitUntil 안에서 자기 device·위치로 notices를 읽고 push 처리를 직렬화한다. 자기 대상 행의 showNotification을 모두 완료한 뒤 응답 through를 저장하며 미표시 행을 넘지 않는다. tag는 origin·project·key로 안정되게 만든다. 빈/중복 push·조회/DB 오류에도 일반 알림 한 번을 표시하고 조회 불가 알림은 /design으로 이동한다. 플랫폼 표시 실패를 수신 성공으로 저장하지 않는다.

클릭은 같은 origin의 허용 콘솔 상대 주소만 기존 창 이동·focus 또는 새 창으로 연다. 외부·scheme-relative·javascript 주소는 거부한다. 설정은 기존 작은 라벨 버튼·상태·오류 표현을 따른다.

## 6. 대화 표식·Open 준비·최종 전환

### 표식 이름 전환

chat-marks는 별도 물리 표에 일회 복사하지 않고 기존 telegram_messages의 record-only 표식을 읽는 chat_marks VIEW와 INSTEAD OF INSERT trigger를 더한다. 열은 key·goal_id·task_id·at이며 at은 sent_at 투영이다. chat_id=0·message_id=0인 유효한 newchat·forward·handover·handover-chat·handover-told key만 대상이다. 전송용·잘못된 key를 소유 증거로 승격하지 않는다. 같은 투영을 최종 이전에도 쓴다.

모든 해당 reader/writer를 논리 이름으로 바꾸고 trigger는 원래 물리 표에 쓴다. 구 직접 writer와 새 API는 같은 committed 사실을 본다. 이중 쓰기·두 복사본·주기 동기화·판본 플래그는 없다. VIEW RowsAffected에 기대지 않고 같은 immediate writer transaction에서 key 존재를 확인한 뒤 plain INSERT한다. VIEW에 UPSERT를 붙이지 않는다. 기존 입력 우선·삭제 뒤 재생성 거부·실패 rollback·첫 생성 하나를 유지한다.

### 채널과 역할 제거

push 연결 뒤 Telegram polling·발신·설정·등록 seed·자동 넘김 생성을 제거한다. 잠금과 일반 settings handler·consoleRoleName·받은편지함 책임은 consoleControl/콘솔에 남긴다. 기존 넘김 대화와 소유에 따른 tell은 유지한다. 다음으로 보고자 job·도구·필수 검사·설정·계약을 제거한다. 필수 역할은 구현자·검토자·조율자이며 선택 역할 상속은 그대로다. engine 필드와 모든 어댑터는 함께 바꾸고 일반 로그 요약은 콘솔에 옮긴 뒤 core/briefer를 지운다. 운영 설정·자격·DB는 도구로 직접 편집하지 않는다.

### 최종 TABLE을 다시 여는 준비 판본

물리 전환 전에 별도 notice-open Task를 착륙한다. 이 Task는 실제 전환을 하지 않지만 **매 Store.Open의 설치 소유 전체**를 준비한다.

1. 기존 schema.sql에서 telegram_messages·briefings의 DDL을 분리해 notice_schema.sql에 둔다. 공통 schema.sql에는 전용 표·chat_marks VIEW/trigger를 재생성하는 문장을 남기지 않는다. 별도 스크립트는 준비 기간의 비최종 DB를 여는 데만 쓴다.
2. Open은 immediate transaction 안에서 객체 종류를 먼저 확인한다. chat_marks가 정상 TABLE이면 공통 schema만 적용하고 전용 스크립트·VIEW/trigger 설치·addBriefTask를 모두 건너뛴다. 표식과 대화 자료를 그대로 두고 일반 쓰기를 허용한다.
3. chat_marks가 아직 TABLE이 아닌 초기/기존/VIEW 상태는 준비 기간의 기존 설치 방식으로 연다. 전용 DDL·VIEW/trigger·보고자 예약 행 생성에 필요한 모든 효과를 이 판정과 **같은 transaction**에서 수행한다. addBriefTask는 같은 transaction을 받도록 분리하고 무조건 실행되는 보충 변경 목록에서 뺀다. 별도 transaction의 늦은 설치가 최종 전환 뒤 옛 객체를 만들 수 없게 한다.
4. 공통 DDL·보충 변경 중 다른 곳에서도 전용 표·VIEW/trigger·예약 행을 설치하지 않는지 전부 확인한다. 객체 판정과 설치는 잠금 안에 있으므로 준비 Open이 먼저면 그 설치가 끝난 뒤 최종 변환하고, 최종 변환이 먼저면 준비 Open은 TABLE을 보고 전용 설치를 하지 않는다.

이 준비는 버전 번호·이중 reader가 아니라 한 Open 소유점의 실제 객체 판정이다. 최종 전환 뒤 공유 UI의 외부 프로젝트 쓰기와 자동 실패 복귀 자식이 **새 연결을 열어도** 정상 동작해야 한다. 이미 열린 연결에서 SQL만 통하는 것으로 준비 완료를 판정하지 않는다.

준비 Task는 최종 TABLE 형태의 임시 DB를 실제 준비 Open으로 새로 열고 일반 대화 쓰기·표식 쓰기·닫기·재open을 수행한다. 최종 Task는 준비 착륙본의 Open 설치 절차를 고정한 테스트 전용 fixture를 사용해 최종 변환 → 준비 판본의 새 Open 설치 및 일반 쓰기 → 최종 Open 순서를 실제 SQLite 연결들에서 검사한다. fixture와 선행 준비 착륙본의 schema/설치 절차 대응을 구현자 요약에 제시하고 검토자가 대조한다. 현재 Open을 호출하는 대용 함수를 직전 판본 검사라고 부르지 않으며 구 생산용 설치기를 최종 제품에 남기지 않는다. 이 검사는 이전 바이너리 프로세스를 실행한 스모크라고 주장하지 않는다.

### 활성화 조건

최종 Task의 구현·활성화 전에 조율자가 홈 엔진·공유 UI·최종 교체 때 보관되어 자동 복귀할 직전 실행 파일이 notice-open 준비를 포함하는 판본임을 확인한다. 실행 revision·설치된 실행 파일과 준비 착륙본의 포함 관계를 기록하고 Task done·시간 경과만으로 추정하지 않는다. 준비 전 직접 writer가 남거나 복귀 대상이 준비되지 않았으면 ask_user로 올려 활성화를 요청하고 전환을 강행하지 않는다. 임의 kill·수동 DB 편집은 하지 않는다. 이 관측은 프로세스 조건이지 모든 DB가 중간 판본에서 열렸다는 조건은 아니다.

### 최종 자료 전환

최종 Open은 같은 immediate transaction에서 정본 CREATE TABLE보다 먼저 객체를 판정한다.

| 출발 상태 | 판정 | 동작 |
| --- | --- | --- |
| 초기 DB | chat_marks·telegram_messages 없음 | 최종 물리 chat_marks와 공통 schema를 만든다. |
| 중간 미실행 기존 DB | chat_marks 없음·telegram_messages TABLE | 중간 VIEW를 설치하지 않고 같은 유효 표식 투영으로 직접 이전한다. 나중에 재등록된 DB도 포함한다. |
| 중간 VIEW DB | chat_marks VIEW·telegram_messages TABLE | 같은 투영으로 이전하고 전환 VIEW/trigger를 제거한다. |
| 최종 DB | chat_marks TABLE·telegram_messages 없음 | 표식·메타를 다시 쓰지 않고 멱등 적용한다. 남은 briefings 정리도 표식을 초기화하지 않는다. |

자료 이전은 chat_marks_data 생성·투영 복사·VIEW/trigger 제거·chat_marks 이름 전환·전용 두 표 제거·Telegram kind 일반화·관련 최종 schema 적용을 같은 transaction에서 한다. VIEW와 충돌하는 CREATE TABLE을 먼저 실행하지 않는다. 필요한 열 부재·잘못된 객체 조합·chat_marks TABLE과 telegram_messages TABLE 동시 존재는 변경 없이 오류다. 실패는 DDL·자료·kind를 모두 rollback한다.

최종 Task는 notice_schema.sql과 준비 기간 전용 설치 경로를 제거한다. 다만 직전 준비 바이너리는 이미 설치된 TABLE을 새로 열 때 해당 경로를 실행하지 않으므로 옛 표를 다시 만들지 않는다. 네 출발 상태는 등록 목록/중간 실행 이력이 아닌 DB 객체로 판정하며 최종 reader/writer는 chat_marks 하나만 쓴다. 중간 바이너리 선실행이나 상시 이중 조회를 요구하지 않는다.

준비 판본에서 전환 전에 열어 둔 연결의 전환 후 조회/plain INSERT 검사도 유지한다. 별도로 전환 뒤 준비 판본의 **새 연결 설치·쓰기·닫기 후 최종 재open**을 검사해 객체 조합·표식이 유지됨을 확인한다. 최종 변환 중 실패 뒤에도 준비 Open과 최종 Open 양쪽으로 재시도할 수 있어야 한다. 지원하지 않는 준비 전 바이너리의 수동 재기동과 지원하는 직전 준비 바이너리의 자동 복귀를 혼동하지 않는다.

대화·첨부·초안·Goal·Task·run·events·사용량·기존 번호는 유지한다. 최종 fresh DB에는 보고자 예약 행을 만들지 않고 과거 id·brief stage는 이력 조회에 필요한 범위만 둔다. 기존 번호를 다시 매기지 않는다.

## 7. 제외와 변경 경계

advisor·escalate 생성·조율자 제거·상한 기본값 5달러·예산 폐지·승인 명령 제거는 제외한다. G-455·G-451이 같은 파일을 바꿀 수 있으므로 새 base를 다시 읽고 지운 기능을 되살리지 않는다. 없는 교차 의존은 만들지 않는다.

payload 암호화·새 모듈·Funnel/공개 인터넷·임의 endpoint·오프라인 앱·다른 기기 원격 관리는 제외한다. 클릭으로 승인·답변·Task 실행을 하지 않는다. Telegram /status·보고자를 복제하지 않고 홈 telegram.json도 자동 삭제하지 않는다. README·운영 브리프는 채널·역할 안내만 맞추고 위키는 편집하지 않는다.

줄 수는 측정치가 아닌 분할 추정이다. 신규 제어 로직을 Task당 약 300줄 이하로 나누고 이동·기계적 삭제는 따로 표시한다. 모든 중간 착륙은 빌드·실행 가능해야 하며 예산 파일은 바꾸지 않는다.

## 8. Task

공통: 전체 검사는 gate가 한다. checks는 모두 []다. 지정 DESIGN 절은 같은 Task에서 현행 규칙·이유로 고친다. 새 계약은 TESTS.md에 등록하고 입력 변형은 기존 검사에 합친다. 선언 파일까지 허용한 제거 전용 계약만 지우며 일반 약속을 약화하지 않는다. 금지 어휘의 새 이름과 t.Helper()를 추가하지 않는다.

1. **`push-wire` — 빈 Web Push 전송을 더한다** (약 220줄). 읽기: 이 설계 §2–§3, DESIGN §3·§13.2–§13.4·§19.4. 부족한 것: 1-2. 완료 조건: TestPushWire는 공개 키로 VAPID 서명·aud·exp를 검증하고 빈 본문·TTL·목적지/redirect 거부·2xx/404/410/일시 실패·취소·비밀 비노출을 가짜 transport로 구별한다. 허용 경로: cmd/theora/push_wire, cmd/theora/push_keys, docs/core/design/13-security.md, docs/core/design/19-notify.md, docs/core/TESTS.md. touches: cmd/theora/push_wire.go, cmd/theora/push_keys.go, docs/core/design/13-security.md, docs/core/design/19-notify.md. deps: 없음. checks: []. §19.9에 빈 전송, §13.2·§13.4에 자격과 발신 경계를 쓴다. 내부 전송 구현만 만들고 새 도구·수출 API는 만들지 않는다.

brief — 이유: 인증과 목적지 제한을 한 경계에서 지킨다. 결과: 표준 인증의 빈 push를 보낸다. 방법: 기존 HTTP 방식과 표준 암호 라이브러리를 쓴다.

2. **`push-devices` — 기기별 구독을 저장한다** (약 300줄). 읽기: 이 설계 §2–§3, DESIGN §3·§11.6·§13.3·§18.2·§18.11·§19.9. 부족한 것: 1-2·1-10. 완료 조건: TestPushDevices는 두 기기의 등록/해제·멱등성·origin 분리·재open·손상/저장 실패 보존과 A 테스트 뒤 B 일반 조회에서 A 행이 빠지고 through는 전진함을 검사한다. TestConsolePushAPI는 TLS 없는 backend와 .ts.net Host에서 HTTPS origin을 모든 경로가 공유함, 전달 헤더가 origin을 바꾸지 못함, 로컬 HTTP의 상태 조회/나머지 거부, 엄격한 입력·Host/Origin/Fetch-Site·비밀 비노출을 검사한다. 허용 경로: cmd/theora/push_state, cmd/theora/push_devices, cmd/theora/push_origin, cmd/theora/console_push, cmd/theora/console_write.go, cmd/theora/console_api.go, cmd/theora/ui.go, docs/core/design/11-config.md, docs/core/design/13-security.md, docs/core/design/18-console.md, docs/core/design/19-notify.md, docs/core/TESTS.md. touches: cmd/theora/push_state.go, cmd/theora/push_devices.go, cmd/theora/push_origin.go, cmd/theora/console_push.go, cmd/theora/console_write.go, cmd/theora/console_api.go, cmd/theora/ui.go, docs/core/design/11-config.md, docs/core/design/13-security.md, docs/core/design/18-console.md, docs/core/design/19-notify.md. deps: push-wire. checks: []. ui.go의 control 보유 GET 분기에 읽기 handler를 연결한다. §19.10에 target·through·구독/HTTP, §11.6·§13.3·§18.2·§18.11에 파일과 외부 origin을 쓴다. journal 저장·조회·테스트는 연결하되 대화 감시는 다음 Task다.

brief — 이유: 발신뿐 아니라 조회도 기기별로 격리해야 한다. 결과: 외부 HTTPS origin별 구독과 기기 전용 테스트를 저장한다. 방법: consoleControl과 홈 파일 교체·같은 대상 판정을 쓴다.

3. **`push-notices` — 새 대화와 운영 사건을 모은다** (약 280줄). 읽기: 이 설계 §4, DESIGN §3·§5.2·§11.4·§19.1·§19.6·§20.1. 부족한 것: 1-3·1-8. 완료 조건: TestPushNotices는 프로젝트별 같은 번호·낮은 turn id의 늦은 완료·답/안내/오류/승인과 제외 입력·동일 반복 실패·UTC 월/90%·양수/0 cap·프로젝트 합산·재open 중복 방지·저장 실패를 구별한다. 일반 사건의 target은 전체로 고정한다. 허용 경로: core/store/design_notices, cmd/theora/push_notices, cmd/theora/push_state, cmd/theora/console_design.go, docs/core/design/19-notify.md, docs/core/TESTS.md. touches: core/store/design_notices.go, cmd/theora/push_notices.go, cmd/theora/push_state.go, cmd/theora/console_design.go, docs/core/design/19-notify.md. deps: push-devices. checks: []. §19.11에 사건 key·원천·Jev 기준을 쓴다. 기존 미리보기를 재사용하고 상한 강제·기본값은 바꾸지 않는다.

brief — 이유: 콘솔의 모든 새 답과 운영 사건을 원천으로 삼아야 한다. 결과: 출처와 안정된 key가 있는 알림을 만든다. 방법: 저장된 턴·승인·비용 집계와 부모 상태를 읽는다.

4. **`notice-watch` — 알림 감시에 기기별 발신을 연결한다** (이동 외 약 250줄). 읽기: 이 설계 §2–§4, DESIGN §3·§18.3·§19.9–§19.11·§15.6. 부족한 것: 1-3·1-9. 완료 조건: TestPushWatch는 commit/DataVersion·출처 추가/제거·안전망·실패 재검사·기기별 독립 진행·재시작 위치 유지·수용 뒤 기록 실패·끄기 경합·ctx 취소/합류를 검사한다. A 전용 행만 있으면 B를 보내지 않고 B 위치만 검사 끝으로 전진하며 뒤의 일반 사건은 B에 보내는 경우를 포함한다. 허용 경로: cmd/theora/notice_watch, cmd/theora/push_send, cmd/theora/push_devices, cmd/theora/ui_lifecycle.go, cmd/theora/console_write.go, docs/core/design/03-budgets.md, docs/core/design/15-engine.md, docs/core/design/19-notify.md, docs/core/TESTS.md. touches: cmd/theora/notice_watch.go, cmd/theora/push_send.go, cmd/theora/push_devices.go, cmd/theora/ui_lifecycle.go, cmd/theora/console_write.go, docs/core/design/03-budgets.md, docs/core/design/15-engine.md, docs/core/design/19-notify.md. deps: push-notices. checks: []. 감시를 이동하여 noticeCommits 소비자 하나를 유지하고 이 단계에서는 Telegram polling·발신을 유지한다. §19.12·§3.2·§15.6에 소유·합류를 쓴다.

brief — 이유: 엔진 정지 중에도 알리고 감시를 중복 생성하지 않는다. 결과: UI 감시 하나가 기기별로 발신한다. 방법: 기존 commit·버전·안전망을 이동한다.

5. **`push-device-ui` — 알림 받기와 클릭 이동을 붙인다** (약 280줄). 읽기: 이 설계 §3·§5, DESIGN §3·§18.2·§18.9·§18.11·§19.9–§19.12, UI 디자인 표준 §3·§5·§9, UI/UX 원칙 5·7–10. 부족한 것: 1-1·1-2. 완료 조건: TestConsolePush는 console_browser_test.go runner로 console_push_test.mjs를 실행해 직접 조작 전 권한 미요청·허용/거부/미지원/저장 실패·기기별 끄기·A 테스트 뒤 B의 일반 push 조회에서 A 테스트 미표시와 through 저장·worker 재시작·빈/중복/조회 실패의 일반 알림·표시 뒤 위치 저장·push 직렬화·안전한 클릭 이동을 검사한다. 모양 sweep은 하지 않는다. 허용 경로: cmd/theora/console/push-worker.js, cmd/theora/console/console.js.d/66-push.js, cmd/theora/console/views.js.d/44-settings.js, cmd/theora/console_manifest.go, cmd/theora/console_api.go, cmd/theora/console_push, cmd/theora/console_browser_test.go, cmd/theora/console_push_test.mjs, core/lang/, docs/core/design/18-console.md, docs/core/design/19-notify.md, docs/core/TESTS.md. touches: cmd/theora/console/push-worker.js, cmd/theora/console/console.js.d/66-push.js, cmd/theora/console/views.js.d/44-settings.js, cmd/theora/console_manifest.go, cmd/theora/console_api.go, docs/core/design/18-console.md, docs/core/design/19-notify.md, core/lang/en/settings.json, core/lang/ja/settings.json, core/lang/zh-Hans/settings.json, core/lang/zh-Hant/settings.json, core/lang/en/notice.json, core/lang/ja/notice.json, core/lang/zh-Hans/notice.json, core/lang/zh-Hant/notice.json. deps: notice-watch. checks: []. 문구 영역은 settings·notice다. §18.2·§18.9·§18.11·§19.10에 push-only worker·설정·표시 위치를 쓴다. Telegram 설정은 제거 Task까지 남기며 실제 폰 수신은 착륙 뒤 미확인 관찰이다.

brief — 이유: 수신 내용과 관리 동작이 실제 기기를 따라야 한다. 결과: 자기 구독 세 버튼과 알림 클릭 이동을 제공한다. 방법: 같은 출처 worker·IndexedDB·기존 설정과 탐색을 쓴다.

6. **`chat-marks` — 대화 생성 기록을 전송 기록에서 떼어낸다** (약 280줄). 읽기: 이 설계 §6, DESIGN §3·§5.1·§5.5·§12.6·§19.4·§20.1·§20.5·§20.12. 부족한 것: 1-4. 완료 조건: TestChatMarks는 옛 형식 표식을 가진 DB에 view를 설치한 뒤 별도 연결의 옛 writer가 새 key를 쓰면 새 API가 읽고, 새 API의 insert는 옛 reader가 읽음을 newchat/forward/handover/handover-chat/handover-told별로 검사한다. 두 연결의 중복 생성·기존 입력 우선·삭제 뒤 재요청·재open·실패 rollback·VIEW RowsAffected에 기대지 않는 판정을 포함한다. 기존 DesignTurns·NewChatChoice·엔진 넘김 소유 계약은 같은 권한을 지킨다. 허용 경로: core/store/chat_marks, core/store/schema.sql, core/store/store.go, core/store/assistant.go, core/store/design_chats.go, core/store/telegram.go, core/store/contract_design_turns_test.go, core/store/contract_assistant_decisions_test.go, core/engine/assistant.go, core/engine/contract_assistant_handover_test.go, cmd/theora/handover_chat.go, cmd/theora/telegram_assistant.go, cmd/theora/telegram_notices.go, docs/core/design/05-storage.md, docs/core/design/12-roles.md, docs/core/design/19-notify.md, docs/core/design/20-design-chat.md, docs/core/TESTS.md. touches: core/store/chat_marks.go, core/store/schema.sql, core/store/store.go, core/store/assistant.go, core/store/design_chats.go, core/store/telegram.go, core/engine/assistant.go, cmd/theora/handover_chat.go, cmd/theora/telegram_assistant.go, cmd/theora/telegram_notices.go, docs/core/design/05-storage.md, docs/core/design/12-roles.md, docs/core/design/19-notify.md, docs/core/design/20-design-chat.md. deps: 없음. checks: []. §5.1·§5.5에 같은 물리 표의 view/insert trigger·writer transaction, §12.6·§19.4·§20.1·§20.5·§20.12에 논리 표식 소유를 쓴다. 일회 복사·별도 물리 표·이중 쓰기를 넣지 않고 모든 해당 reader/writer를 함께 바꾼다.

brief — 이유: 구 UI와 새 엔진이 다른 표식 사실을 보면 안 된다. 결과: 논리 이름을 바꿔도 저장 사실은 하나다. 방법: 기존 물리 표 위의 쓰기 가능한 view와 writer transaction을 쓴다.

7. **`drop-telegram` — Telegram 송수신과 자동 넘김 생성을 걷어낸다** (제어 변경 약 220줄, 나머지 삭제·이동). 읽기: 이 설계 §6–§7, DESIGN §3·§10.1–§10.2·§11.5–§11.6·§12.4·§12.6·§13·§15.2·§15.6·§18.2·§18.6·§18.9·§18.11·§19·§20.1·§20.2·§20.9·§20.12. 부족한 것: 1-3·1-5·1-9. 완료 조건: 기존 ConsoleChat·ConsoleSettings·ConsoleInbox·ProjectAdd·ExecutionRequests·PushWatch가 범위 잠금·입력·등록·받은편지함·push를 유지하고 human 넘김이 받은편지함에 남음을 검사한다. TelegramBinding·TelegramNotices·TelegramConversation·TelegramChat·HandoverNotice·HandoverChat의 제거되는 전용 계약만 삭제하며 일반 약속을 남긴다. 허용 경로: cmd/theora/telegram, cmd/theora/handover_chat.go, cmd/theora/handover_chat_contract_test.go, cmd/theora/handover_notice_contract_test.go, cmd/theora/contracts_test.go, cmd/theora/console_inbox_contract_test.go, cmd/theora/ui_lifecycle.go, cmd/theora/console_settings_http.go, cmd/theora/console_roles.go, cmd/theora/notice_watch.go, cmd/theora/console_write.go, cmd/theora/console_settings.go, cmd/theora/console_assistant_settings.go, cmd/theora/console_chat.go, cmd/theora/console_design.go, cmd/theora/console_design_choices.go, cmd/theora/project_registry.go, cmd/theora/issue_notice.go, cmd/theora/console/console.js.d/32-view.js, cmd/theora/console/console.js.d/34-settings.js, cmd/theora/console/console.js.d/40-accounts.js, cmd/theora/console/views.js.d/34-accounts.js, cmd/theora/console/views.js.d/44-settings.js, core/store/assistant.go, core/store/telegram.go, docs/core/design/10-cli.md, docs/core/design/11-config.md, docs/core/design/12-roles.md, docs/core/design/13-security.md, docs/core/design/15-engine.md, docs/core/design/18-console.md, docs/core/design/19-notify.md, docs/core/design/20-design-chat.md, docs/core/TESTS.md, roles/designer/agent.md, roles/maestro/agent.md, README.md, docs/core/OPERATOR-BRIEF.md. touches: cmd/theora/telegram.go, cmd/theora/telegram_assistant.go, cmd/theora/telegram_brief.go, cmd/theora/telegram_notices.go, cmd/theora/telegram_poll.go, cmd/theora/telegram_settings.go, cmd/theora/telegram_status.go, cmd/theora/handover_chat.go, cmd/theora/ui_lifecycle.go, cmd/theora/console_settings_http.go, cmd/theora/console_roles.go, cmd/theora/notice_watch.go, cmd/theora/console_write.go, cmd/theora/console_settings.go, cmd/theora/console_assistant_settings.go, cmd/theora/console_chat.go, cmd/theora/console_design.go, cmd/theora/console_design_choices.go, cmd/theora/project_registry.go, cmd/theora/issue_notice.go, cmd/theora/console/console.js.d/32-view.js, cmd/theora/console/console.js.d/34-settings.js, cmd/theora/console/console.js.d/40-accounts.js, cmd/theora/console/views.js.d/34-accounts.js, cmd/theora/console/views.js.d/44-settings.js, core/store/assistant.go, core/store/telegram.go, docs/core/design/10-cli.md, docs/core/design/11-config.md, docs/core/design/12-roles.md, docs/core/design/13-security.md, docs/core/design/15-engine.md, docs/core/design/18-console.md, docs/core/design/19-notify.md, docs/core/design/20-design-chat.md, roles/designer/agent.md, roles/maestro/agent.md, README.md, docs/core/OPERATOR-BRIEF.md. deps: push-device-ui, chat-marks. checks: []. ui_lifecycle.go의 polling 시작·합류도 이 Task에서 제거한다. 일반 settings handler·consoleRoleName·받은편지함 책임과 범위 잠금만 콘솔로 옮긴다. §19.4·§19.5·§20.1의 채널/자동 생성과 열거한 나머지 DESIGN 절의 Telegram 참조를 현행화한다. 자격 파일·운영 DB를 직접 지우지 않는다.

brief — 이유: 대체 경로가 착륙한 뒤 기존 채널을 끊는다. 결과: 콘솔·PWA와 받은편지함만 남긴다. 방법: 호출·route·polling을 제거하고 콘솔 책임은 옮긴다.

8. **`drop-brief-run` — 보고자 run과 전용 도구를 걷어낸다** (제어 변경 약 150줄, 나머지 삭제). 읽기: 이 설계 §6, DESIGN §3·§4.5·§7.2·§7.3·§7.7·§12.1·§12.5·§15.5. 부족한 것: 1-6. 완료 조건: ProviderAdmission·SettingsReload·RoleTools·RoleInstructions·기존 교체/종료 계약으로 세 필수 역할의 시작/대기와 남는 background job 취소·합류를 확인한다. BriefRun의 최상위 선언과 보고자 전용 도구/언어 사례만 삭제한다. 허용 경로: core/engine/brief.go, core/engine/scheduler.go, core/engine/reset.go, core/engine/provider.go, core/engine/settings.go, core/engine/stages.go, core/engine/types.go, core/engine/contracts_test.go, core/engine/contract_brief_test.go, core/engine/contract_provider_errors_test.go, core/engine/contract_settings_reload_test.go, core/engine/contract_rebuild_pending_test.go, core/engine/role_language_contract_test.go, core/agent/brief.go, core/agent/types.go, core/agent/packet.go, core/agent/loop.go, core/agent/schema.go, core/agent/text_reply.go, cmd/theora/run.go, cmd/theora/engine_host.go, cmd/theora/model_roles.go, docs/core/design/04-execution.md, docs/core/design/07-agent.md, docs/core/design/12-roles.md, docs/core/design/15-engine.md, docs/core/TESTS.md. touches: core/engine/brief.go, core/engine/scheduler.go, core/engine/reset.go, core/engine/provider.go, core/engine/settings.go, core/engine/stages.go, core/engine/types.go, core/agent/brief.go, core/agent/types.go, core/agent/packet.go, core/agent/loop.go, core/agent/schema.go, core/agent/text_reply.go, cmd/theora/run.go, cmd/theora/engine_host.go, cmd/theora/model_roles.go, docs/core/design/04-execution.md, docs/core/design/07-agent.md, docs/core/design/12-roles.md, docs/core/design/15-engine.md. deps: drop-telegram. checks: []. §4.5·§7.2·§7.3·§7.7·§12.5·§15.5의 보고자 실행 규칙을 제거한다. 기존 미완료 brief run은 재실행하지 않고 interrupted 이력으로 닫는다. engine 역할 필드를 삭제하면 model_roles 등 모든 소비자를 같은 Task에서 바꾼다. 설정 타입과 로그 요약의 남은 소비자는 다음 Task에서 제거한다.

brief — 이유: 요청 채널이 없어진 보고자 job은 필요 없다. 결과: 세 필수 역할로 실행하고 보고자 run을 더 열지 않는다. 방법: scheduler·agent dispatch·슬롯과 그 어댑터를 함께 바꾼다.

9. **`drop-brief-role` — 보고자 설정을 지우고 로그 요약을 옮긴다** (이동 외 약 220줄). 읽기: 이 설계 §6, DESIGN §3·§1.1·§2.1–§2.2·§11.1–§11.2·§12.1·§18.6·§18.9. 부족한 것: 1-6·1-7. 완료 조건: ConfigParsing·RoleConfiguration·ConfigWrites에서 남은 briefer 키는 모르는 키로 버리고 나머지 설정/상속은 유지한다. EventSummary 계약을 콘솔로 이동해 명령 exit·사용량·note·원문 연결을 검사하고 ConsoleSettings의 일곱 역할 편집을 유지한다. BriefPacket·BriefReads·BriefTell 전용 계약은 삭제한다. 허용 경로: core/config/config.go, core/config/context.go, core/config/roles.go, core/config/contracts_test.go, core/config/settings_contract_test.go, core/briefer/, roles/briefer/, cmd/theora/model_roles.go, cmd/theora/console_roles.go, cmd/theora/run.go, cmd/theora/console_log_summary.go, cmd/theora/console_event_text, cmd/theora/console/console.js.d/24-inbox.js, cmd/theora/console/views.js.d/12-names.js, cmd/theora/console/views.js.d/30-models.js, cmd/theora/console/views.js.d/32-roles.js, cmd/theora/console/views.js.d/14-base.js, docs/core/design/01-scope.md, docs/core/design/02-dependencies.md, docs/core/design/03-budgets.md, docs/core/design/11-config.md, docs/core/design/12-roles.md, docs/core/design/18-console.md, docs/core/TESTS.md, README.md, docs/core/OPERATOR-BRIEF.md. touches: core/config/config.go, core/config/context.go, core/config/roles.go, core/briefer/, roles/briefer/, cmd/theora/model_roles.go, cmd/theora/console_roles.go, cmd/theora/run.go, cmd/theora/console_log_summary.go, cmd/theora/console_event_text.go, cmd/theora/console/console.js.d/24-inbox.js, cmd/theora/console/views.js.d/12-names.js, cmd/theora/console/views.js.d/30-models.js, cmd/theora/console/views.js.d/32-roles.js, cmd/theora/console/views.js.d/14-base.js, docs/core/design/01-scope.md, docs/core/design/02-dependencies.md, docs/core/design/03-budgets.md, docs/core/design/11-config.md, docs/core/design/12-roles.md, docs/core/design/18-console.md, README.md, docs/core/OPERATOR-BRIEF.md. deps: drop-brief-run. checks: []. §1.1·§2.1–§2.2의 역할/패키지/import, §3.2·§3.4의 패키지 참조, §11.1–§11.2·§12.1의 설정, §18.6의 요약 소유·§18.9의 역할 표를 바꾼다. 과거 역할명 번역과 일반 로그는 유지하며 단순 패키지 개명으로 남기지 않는다.

brief — 이유: 보고자 삭제가 일반 로그·설정을 깨뜨리면 안 된다. 결과: 보고자 설정 없이 남은 역할과 로그를 쓴다. 방법: 필요한 요약만 콘솔로 옮기고 전용 패키지를 지운다.

10. **`notice-open` — 최종 표를 다시 여는 경로를 준비한다** (약 200줄). 읽기: 이 설계 §6, DESIGN §3·§5.1–§5.2·§5.5·§15.2·§15.6. 부족한 것: 1-12. 완료 조건: TestNoticeOpen은 실제 준비 Open으로 초기/기존/VIEW DB를 열어 기존 약속을 유지하고, 최종 chat_marks TABLE fixture에는 새 연결로 Open·일반 대화/표식 쓰기·닫기·다시 Open을 수행해 표식이 남고 두 전용 표·VIEW/trigger·보고자 예약 행이 다시 생기지 않음을 자료와 객체 상태로 확인한다. 준비 Open과 TABLE 전환의 순서 경합을 두 연결·명시적 transaction 신호로 검사해 판정 뒤 늦은 전용 설치가 없음을 확인한다. 허용 경로: core/store/store.go, core/store/schema.sql, core/store/chat_marks.go, core/store/briefings.go, core/store/notice_open, core/store/notice_schema.sql, docs/core/design/05-storage.md, docs/core/design/15-engine.md, docs/core/TESTS.md. touches: core/store/store.go, core/store/schema.sql, core/store/chat_marks.go, core/store/briefings.go, core/store/notice_open.go, core/store/notice_schema.sql, docs/core/design/05-storage.md, docs/core/design/15-engine.md. deps: drop-brief-role. checks: []. 전용 DDL을 공통 schema에서 분리하고 매 Open의 객체 판정·전용 설치·VIEW/trigger·조건부 예약 행 생성을 같은 immediate transaction에 둔다. 무조건 보충 목록에서 addBriefTask를 빼며 최종 TABLE이면 그 효과 전부를 건너뛴다. 아직 물리 표를 전환/삭제하지 않는다. §5.1·§5.2·§5.5와 §15.2·§15.6에 새 연결·지원 직전 판본의 저장 계약을 쓴다.

brief — 이유: 직전 UI와 복귀 자식도 최종 DB를 새로 열 수 있어야 한다. 결과: 최종 TABLE에서 옛 설치를 되풀이하지 않는 준비 판본을 만든다. 방법: Open의 설치 소유 전체를 잠금 안의 객체 판정으로 묶는다.

11. **`drop-notice-tables` — 전용 표를 없애고 기존 대화를 이어 쓴다** (약 290줄). 읽기: 이 설계 §6–§7, DESIGN §3·§5.1–§5.2·§5.5·§10.1·§15.2·§15.6·§20.1·§20.9–§20.10. 부족한 것: 1-4·1-6·1-9·1-11·1-12. 완료 조건: TestNoticeDataChange는 초기 DB·중간 VIEW 없는 기존 DB·VIEW DB·최종 TABLE DB를 준비하고, 중간 미실행 DB의 다섯 유효 표식/메타·삭제 후 중복 거부·소유/지시 읽기·번호/대화/실행/사용량·재open·SQL 실패 rollback을 검사한다. 최종 전환 → 고정한 준비 Open 설치 fixture의 새 연결/일반 대화·표식 쓰기/닫기 → 최종 재Open 순서를 검사해 객체 조합과 표식이 유지됨을 확인한다. 준비 Task의 실제 Open 검사 근거와 fixture/선행 착륙본 대응을 검토자에게 제공하며 이전 바이너리를 실행했다고 주장하지 않는다. 전환 전 열어 둔 새 API 연결의 전환 후 조회/plain INSERT도 유지한다. TestNoticeOpen의 준비 판본 재열기 약속은 이 계약의 교차판본 입력으로 통합하고 중복 최상위 선언만 제거한다. fresh Goal 등록·일반 대화 검사를 유지하고 Briefings·TelegramChatLookup·AssistantQuotaTelegram의 제거 전용 사례만 지운다. 허용 경로: core/store/schema.sql, core/store/store.go, core/store/chat_marks.go, core/store/notice_data, core/store/notice_open, core/store/notice_schema.sql, core/store/telegram.go, core/store/briefings.go, core/store/brief_tell.go, core/store/assistant.go, core/store/design_choices.go, core/store/design_unread.go, core/store/design_chats.go, core/store/contract_briefings_test.go, core/store/contract_telegram_chat_test.go, core/store/contract_design_turns_test.go, core/store/contract_assistant_decisions_test.go, core/store/contract_quota_storage_test.go, core/engine/contract_assistant_quota_test.go, cmd/theora/console/design.js.d/00-templates.js, cmd/theora/console_chat_test.mjs, cmd/theora/console_unread_test.mjs, docs/core/design/05-storage.md, docs/core/design/10-cli.md, docs/core/design/15-engine.md, docs/core/design/18-console.md, docs/core/design/20-design-chat.md, docs/core/TESTS.md, roles/implementer/skills/store-and-config.md. touches: core/store/schema.sql, core/store/store.go, core/store/chat_marks.go, core/store/notice_data.go, core/store/notice_open.go, core/store/notice_schema.sql, core/store/telegram.go, core/store/briefings.go, core/store/brief_tell.go, core/store/assistant.go, core/store/design_choices.go, core/store/design_unread.go, core/store/design_chats.go, cmd/theora/console/design.js.d/00-templates.js, docs/core/design/05-storage.md, docs/core/design/10-cli.md, docs/core/design/15-engine.md, docs/core/design/18-console.md, docs/core/design/20-design-chat.md, roles/implementer/skills/store-and-config.md. deps: notice-open, chat-marks. checks: []. 먼저 조율자가 엔진·공유 UI·최종 교체의 복귀 대상 실행 파일에 notice-open 준비가 포함됐음을 관측한다. 미확인이면 ask_user이며 강행하지 않는다. 같은 immediate transaction에서 네 출발 상태를 판정·이전하고 준비 기간의 전용 DDL/설치 경로를 제거한다. 중간 바이너리 선실행이나 상시 이중 조회는 없다. §5.1–§5.2·§5.5·§10.1·§15.2·§15.6·§18.9·§18.11·§20.1·§20.9–§20.10을 함께 고친다. 운영 DB를 직접 수정하지 않는다.

brief — 이유: 기존 DB와 직전 지원 판본의 재열기를 함께 지켜야 한다. 결과: 네 출발 상태가 같은 최종 표에 수렴하고 재설치로 되돌아가지 않는다. 방법: 준비 판본 활성화 뒤 원자 이전과 새 연결 순환 검사를 수행한다.
