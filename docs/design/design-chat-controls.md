# 설계 채팅 입력·정지·읽기를 편하게 한다 (design-chat-controls)

설계 채팅에서 입력·생성 정지·읽는 위치를 편하게 다루고, 초안 패널과 시각·제목·현재 모델의 컨텍스트 점유율을 일관되게 보여준다.

이 파일이 이 Goal의 설계 정본이다. 설계 채팅 #1(2026-10-13) 초안 r3을 두 Goal로 나눈 앞쪽이다. 대화로 등록·삭제하기, 설계자 턴 이어받기는 Goal `design-chat-flow`가 맡는다.

## 0. 결과

**요청과 결정 (사용자, 2026-10-13, 설계 채팅 #1).** 참고 이미지처럼 입력 영역을 정리한다. 첨부는 아래 왼쪽, 모델·추론 강도는 아래 오른쪽에 작게 둔다. 전송 버튼은 입력창 안에 남기고 생각 중·대답 중에는 정지 버튼으로 바꾼다. 버튼·선택 컨트롤은 테두리 없이 hover 배경만 조금 진하게 하며 키보드 포커스를 유지한다. 하단을 보고 있으면 메시지·입력 높이 변경 때 하단을 따라가고, 위로 읽고 있으면 읽는 위치를 유지한다. 입력창은 대화를 덮지 않고 메시지 영역을 줄이며 위로 자란다. 초안은 로그 화면 같은 설계·Task·JSON 탭으로 바꾸고 × 닫기는 없앤다. 토글 하나는 설계 화면 우상단의 같은 위치에 남는다. 시각은 브라우저 현지 시간 HH:MM, 날짜 경계에는 날짜를 표시한다. 목록과 머리 제목을 일치시킨다. 컨텍스트는 누적 비용이 아니라 현재 모델의 창 점유율이다. 모델 변경은 대화를 지우지 않으며 다른 모델의 측정값을 0%나 새 모델의 값으로 보여주지 않는다. compaction 자체 수정은 제외한다. 사용자는 초안을 두 Goal로 나누라고 했다 (이 세션). 등록 버튼·dialog 제거는 대화 확인 등록과 함께 `design-chat-flow`가 한다.

**관측할 결과.** 설계 채팅에서 입력·생성 정지·읽는 위치를 편하게 다루고, 초안 패널과 시각·제목·현재 모델의 컨텍스트 점유율을 일관되게 보여준다.

**확인 방법.** store·engine·HTTP 회귀 테스트로 정지의 영속성·실제 요청 취소·다른 실행 비간섭, 실제 모델과 측정값의 대응을 확인한다. 브라우저에서는 밝은·어두운 테마, 기존 좁은 화면 분기와 375px 폭에서 입력 배치·hover·키보드 포커스·정지→전송·고정 토글·날짜 경계·제목·모델 변경을 확인한다. 하단 추적/과거 읽기 위치/여러 줄 입력과 삭제/이미지 로딩/패널 토글/진행 로그 갱신 때 겹침과 점프가 없어야 한다. 정적 자원 단언은 브라우저 동작 통과 증거가 아니다. 이 설계에서는 테스트를 실행하지 않았다. 실제 겹침 재현·provider 중단·응답 헤더의 별도 컨텍스트 정보는 미검증이다.

## 1. 부족한 것

1-1. **입력창과 버튼.** 첨부·모델·effort·전송이 한 줄이고 모델 select가 남은 폭을 채운다(`cmd/theora/console/design.js:14–15`, `cmd/theora/console/console.css:28`). 공통 버튼·select에는 테두리가 있다(`cmd/theora/console/console.css:5`). 기존 첨부·붙여넣기·모델 선택·Ctrl+Enter 배선을 재사용한다(`cmd/theora/console/design.js:81–88`).

1-2. **스크롤·높이.** 갱신 뒤 scrollTop을 그대로 복원하고 resizeText는 높이만 바꾼다(`cmd/theora/console/design.js:72–100,184–187`). flex 메시지 영역과 입력 영역은 이미 있으나 실제 겹침 원인은 브라우저에서 확인해야 한다(`cmd/theora/console/console.css:28`). 기존 로그의 하단 판정은 남은 높이 40px 미만이다(`cmd/theora/console/console.js:804–817`); 새 측정값이 아니라 기존 UI 규칙을 재사용한다.

1-3. **생성 정지.** pending이면 전송만 비활성화하고 개별 정지 HTTP가 없다(`cmd/theora/console/design.js:81`, `cmd/theora/console_write.go:54–59,143–144`). 현재 designer job은 cancel과 runID를 가지지만 대화·턴 식별은 없다(`core/engine/designer.go:56–63`, `core/engine/maestro.go:19–24`). interrupted는 턴을 미완료로 남기므로 사용자 정지와 구별해야 한다(`core/engine/designer.go:149–160`). pending 조회·조건부 답 쓰기를 재사용한다(`core/store/design_chats.go:146–167`).

1-4. **패널.** 패널 ×가 있고 토글은 가운데 대화 머리에 있다(`cmd/theora/console/design.js:29,40,94–96`). 좁은 화면 overlay는 z-index 3이다(`cmd/theora/console/console.css:28`). 기존 `.panel-tabs`의 테두리 없는 버튼·선택 밑줄을 재사용한다(`cmd/theora/console/console.css:14`).

1-5. **시각·제목.** 시각은 title 속성만, 목록은 초안 제목 우선·머리는 첫 메시지 제목이다(`cmd/theora/console/design.js:23–28`). 첫 메시지 title은 처음 생성 때 60 rune까지 저장한다(`core/store/design_chats.go:78–84`). 기존 시각·제목을 재사용하고 자동 제목 생성은 하지 않는다.

1-6. **컨텍스트 대응.** API는 마지막 답의 used/window만 머리에 주고 모델·측정 턴을 주지 않는다(`cmd/theora/console_design.go:71–99`). 창이 없어도 화면은 0%를 표시한다(`cmd/theora/console/design.js:5`). agent Last는 마지막 본 요청의 응답이지만 engine은 실제 응답 모델에 최초 spec 창을 붙인다(`core/agent/loop.go:216–225`, `core/engine/designer.go:122`); fallback에서 어긋날 가능성이 있다. Codex usage는 SSE 본문, 창은 설정·카탈로그·내장 표에서 온다(`core/codex/stream.go:74–97`, `core/config/context.go:11–30`). delta도 model_response event이므로 최신 event를 무조건 쓰면 안 된다(`core/agent/compaction_run.go:63–87`). 헤더에 별도 점유율 정보가 있다는 근거는 없다.

1-7. **진행 표시와 중복 경계.** G-137 `design-progress`의 정본이 `SetDesignTurnRun`·시작 때 연결·진행 로그 node 보존·로그 하단 추적을 맡는다(`docs/design/design-progress.md:39–44,63–67,74–84`; 외부 스크롤은 §4의 6번, `:67`). 이 Goal은 그 Task를 선행으로 기다리고 연결과 진행 UI를 재구현하지 않는다.

## 2. 소유권과 정본

UI는 cmd/theora, 턴 정지 표식은 store, 요청 취소·마지막 본 응답 메타데이터는 engine이 맡는다. 기존 SQLite 쓰기 lock·context·wake/SSE를 재사용한다. 새 역할·테이블·열·자동 재시도·상한·의존 모듈은 추가하지 않는다.

G-137 `design-progress/design-progress`를 첫 Task의 선행으로 둔다. 그 Task의 `SetDesignTurnRun`과 진행 로그 UI가 main에 들어온 뒤 확장한다. 진행 표시·폴링·node 보존은 유지하고 정지·외부 메시지 영역 스크롤과 연결만 한다.

DESIGN §5에는 store 계약 참조, §17.11-2·5에는 UI/HTTP 참조를 추가한다. designer-chat §3과 design-chat-ui §4의 변경 항목은 이 Goal을 가리키게 하고 옛 Task 이력은 바꾸지 않는다. design-progress §2의 조건부 연결 확장과 §4 6번의 외부 스크롤은 이 Goal §3·§5.1을 가리킨다.

`design-chat-flow`와 같은 파일(`core/engine/designer.go`, `cmd/theora/console_design.go`, `cmd/theora/console/design.js`, `core/store/design_chats.go`)을 고친다. 두 Goal 사이에 기능 의존은 없고, 같은 파일은 엔진의 touches 직렬화와 main head base로 순서대로 들어간다. 새 HTTP 처리는 이 Goal의 파일 `cmd/theora/console_design_stop.go`에 두어 `design-chat-flow`의 새 파일과 겹치지 않게 한다. 등록 UI(버튼·dialog·`/design/register`)는 `design-chat-flow`가 소유한다. 이 Goal은 Task base에 등록 배선이 있으면 새 탭 머리로 배치만 옮기고, 이미 없으면 다시 만들지 않는다. 어느 병합 순서에서도 최종 main에는 등록 버튼이 없다.

## 3. 해당 턴의 생성만 정지한다

`POST /design/stop {chat,turn}`를 추가한다. 양수·같은 대화의 현재 pending 턴만 받는다. 기존 same-origin/JSON/64 KiB 제한을 따른다. 잘못된 값 400, 없음 404, 다른 대화·완료/등록된 턴 409다. `StopDesignTurn`은 쓰기 transaction에서 pending을 검사하고 error에 `사용자가 생성을 정지했습니다.`와 answered_at에 정지 시각을 저장한다. 별도 열 없이 이 고정 정지 표식을 사용한다. 200은 영속 정지 의도 저장이지 provider 종료 완료가 아니다. wake한다.

G-137의 `SetDesignTurnRun`을 재사용하고 조건부 연결의 성공 여부를 호출자가 구별할 수 있게 확장한다. engine은 StartRun 뒤 launch 전 연결하고, 정지가 먼저면 열린 run을 interrupted로 닫고 launch하지 않는다. DB 오류도 열린 run을 방치하지 않고 정리하며 원인을 반환한다. 일반 재시작은 pending일 때만 새 run_id를 연결한다. 별도 Attach 함수와 이중 연결을 만들지 않는다. designer 전용 job에 chatID/turnID를 두고 tick의 수집/시작 판정 전에 해당 턴의 정지 표식을 확인해 그 job의 cancel만 호출한다. 실행 정지 모드에서도 취소 확인은 한다. 정지 턴은 pending 조회에서 빠지므로 reset 때 다시 실행되지 않는다. 다른 대화·Task·Maestro·brief·엔진 제어는 건드리지 않는다.

정지와 reply는 조건부 쓰기의 단일 승자로 판정한다. 정지가 먼저면 늦은 reply는 덮지 않고 정상 정리한다. reply가 먼저면 stop은 409다. engine save_draft는 `SaveDesignTurnDraft`로 턴 pending을 초안 쓰기와 같은 transaction에서 검사해 정지 뒤 저장을 거부한다. 정지 전에 저장된 초안은 남는다. 취소 run은 기존 interrupted·usage·worktree 정리를 따른다. 정지 뒤 finish는 이미 연결된 run_id와 정지 문구·시각을 유지하고 유효 측정 메타데이터만 보완한다.

API는 턴에 연결된 실제 열린 run을 기준으로 해당 대화의 정리 중 상태를 준다. 그동안 버튼은 비활성 정지 상태, 정리 뒤 전송 상태다. HTTP로 들어온 다음 메시지는 저장할 수 있으나 다음 designer run은 기존 job 정리 뒤 시작한다. 시작 전 대기 턴은 즉시 정지할 수 있다. 진행 로그의 마지막 조회·보관 node는 유지한다. 새 스트리밍 UI는 만들지 않는다.

## 4. 입력창과 패널

입력 외형·전송 전 이미지 썸네일은 [chat-compose §2–4](chat-compose.md#2-배치와-소유권)를 따른다. 얇은 상자 안 textarea 우측에 전송/정지 아이콘을 두고, 테두리 밖 다음 형제 도구 줄은 첨부 왼쪽·모델/effort 오른쪽이다. textarea 강조선과 두 네이티브 select의 화살표·전용 여백만 제거한다. 기존 textarea 220px 상한과 첨부·모델·전송 검증은 유지한다. 모델의 전체 폭 flex를 없애고 긴 이름은 제한 폭/말줄임으로 처리한다. 좁으면 도구 줄을 감싸되 아이콘은 입력창 안에 남고 가로 넘침이 없어야 한다. 음성·명령 메뉴는 없다.

입력 DOM 수명·한글 조합 및 첫 전송 연결은 [chat-input-stability §2–4](chat-input-stability.md#2-연결된-입력창을-유지한다)를 따른다. 같은 대화 갱신·초안 탭 전환에는 textarea와 조상을 계속 연결하고 value/selection/focus를 쓰지 않는다. composer 생성 때만 이벤트를 연결하며 조합 중 단축키·send는 전송하지 않는다. 파일 준비는 chat ID와 현재 연결된 composer 수명을 함께 확인한다. 다른 대화 이동·화면 이탈·등록 후 읽기 전용 전환은 편집 종료다.

설계 화면 컨트롤만 테두리를 없애고 기존 테마 변수로 hover 배경을 약간 진하게 한다. 버튼/select의 focus-visible·accessible name은 유지한다. pending 클릭만 정확한 chat/turn stop이며 Ctrl+Enter는 전송 전용이다. 중복 요청을 막고 오류 시 작성 text·첨부를 보존한다. 진행 로그의 접기/펼치기와 폴링을 유지한다.

초안은 `.panel-tabs` 모양과 선택 속성을 사용하고 JSON 복사를 유지한다. ×를 제거한다. 등록 버튼·dialog는 `design-chat-flow`가 소유한다(§2): base에 있으면 탭 머리 안으로 배치만 옮기고 동작은 바꾸지 않으며, 없으면 다시 만들지 않는다. 토글 하나는 layout 우상단에서 열림/닫힘 전후 좌표가 같다. overlay보다 위이며 머리에 공간을 확보한다. 기존 localStorage 상태를 유지한다.

## 5. 읽는 위치와 표시

### 5.1 스크롤

같은 대화 갱신 직전 `scrollHeight-scrollTop-clientHeight < 40`으로 하단 여부를 캡처한다(기존 로그 규칙). 하단이면 DOM·입력·첨부 변경 뒤 새 하단, 아니면 상단에 보이는 메시지의 안정된 키(turn id + user/answer)와 상대 위치를 보존한다. anchor가 없어졌을 때만 이전 scrollTop을 가능한 범위로 제한한다. 새 대화 진입은 하단이며 다른 대화 anchor를 가져오지 않는다. 사용자가 위로 읽으면 추적 해제, 다시 하단이면 추적한다. 전송 성공도 강제 하단 이동하지 않는다.

전체 높이를 제한하고 메시지 영역 min-height:0, 입력은 흐름 안의 flex-none으로 둔다. 입력/첨부/오류 높이만큼 메시지 영역이 줄어든다. resizeText·첨부 추가/삭제·패널 토글·화면 폭·이미지 로딩·진행 로그 펼침/갱신 때 같은 외부 스크롤 보정 경계를 쓴다. G-137의 별도 외부 scrollTop 쓰기를 통합하되 내부 로그 스크롤은 바꾸지 않는다. 프로그램 보정이 추적 모드를 바꾸지 않게 한다. [chat-input-stability §2](chat-input-stability.md#2-연결된-입력창을-유지한다)에 따라 같은 대화 갱신은 메시지 내용만 교체하고 연결된 메시지/입력 영역의 observer를 중복 없이 유지한다. 다른 대화 이동·화면 이탈에는 observer를 해제한다. 진행 로그 node·커서·열림 상태는 잃지 않는다.

### 5.2 시각·제목

사용자는 created_at, 답은 answered_at을 현지 HH:MM으로 항상 보인다. 메시지 블록 순서의 현지 날짜가 달라지는 지점에 YYYY-MM-DD 구분선을 넣고 자정을 넘긴 사용자/답 사이에도 넣는다. 진행 중에는 가짜 시각이 없고 옛 실패 데이터의 없는 시각도 꾸미지 않는다. 정지는 저장한 시각이다. 전체 시각 title은 유지할 수 있다.

목록/머리의 공유 제목은 초안이 있으면 `<draft id> (<draft title>)`, 없으면 기존 title이다. 등록 뒤 동일 제목에 G 번호·상태·링크를 붙인다. 초안이 비면(`design-chat-flow`의 초안 삭제 포함) 양쪽은 기존 title로 돌아온다. 자동 제목 생성이나 DB title 변경은 없다.

### 5.3 컨텍스트

누적 입력/캐시/출력 비용과 점유율을 구별한다. 점유율은 최신 본 요청의 측정 하나와 모델·턴을 연결하며 합산하지 않고 캐시도 빼지 않는다. 마지막 완료 요청의 관측값이라고 표시하고 실시간 추정은 하지 않는다.

API는 `context_model`, `context_turn`을 used/window와 함께 준다. engine은 실제 모델=spec 모델일 때만 spec 창을 붙인다. 다른 실제 모델은 동일 provider/model의 명시 역할 창 또는 기존 config 내장 표로 해석할 때만 붙이며 명시 창이 여럿이면 기존 콘솔처럼 가장 작은 값을 쓴다. 카탈로그를 새로 조회하지 않고 근거 없으면 window=0이다. provider나 모델 없는 Last는 측정으로 쓰지 않는다. 실패/정지의 유효 Last는 보존한다. API는 가장 최근 측정 모델이 있는 턴을 선택하며, 최근 턴에 측정이 없으면 이전 관측을 이전 모델·턴으로만 표시한다. 이전 관측을 최근 턴의 새 측정으로 대입하지 않는다. compaction delta event 대신 agent Last를 사용한다.

명시 선택 모델 또는 기본 첫 모델과 측정 모델이 같고 used/window가 유효하면 U/W와 비율을 보인다. 모델 변경·fallback 불일치이면 선택 모델의 점유율은 `다음 요청에서 확인`, 실제 측정 모델의 값은 별도로 설명한다. `측정값 없음`·`창 크기 미확인`을 구별하고 측정 모델이 있는 실제 입력 0만 0%다. 기본 역할 변경도 같은 비교다. compaction 뒤 값 감소는 정상 가능하다. 헤더 파싱·누적 합산으로 reset하지 않는다.

## 6. 하지 않는 것

1. compaction 알고리즘·첨부 상한 변경, provider 헤더 조사/파싱. 1-6의 delta 오인 방지는 표시 범위에만 포함한다.
2. 대화로 등록·초안 삭제, 등록 버튼·dialog 제거, 설계자 턴 이어받기 — `design-chat-flow`.
3. 채팅 전체/다른 화면 재디자인, 음성·명령 메뉴·스트리밍·턴 편집·실패 재전송.
4. 대화·첨부·등록 Goal 삭제, 자동 제목 생성/이름 바꾸기.
5. 새 예산·timeout·모듈·표·열·프레임워크, 운영 DB/설정으로 구현 검증.
6. G-137의 진행 로그·폴링·시작 연결을 다시 구현하기. 그 계약을 재사용해 정지와 외부 스크롤에 필요한 부분만 확장한다.

## 7. Task

크기는 예상 변경량이지 측정값이 아니다. 각 Task는 해당 경계만 고치며 의존 작업을 재구현하지 않는다. 테스트 결과는 실제 수행한 것으로만 기록한다.

1. **`turn-stop` — 사용자 정지를 턴에 남긴다** (약 160줄) — §2, §3의 store. HTTP는 엔진 차단과 함께 `design-cancel`이 연다(중간 main에서 정지를 받은 뒤 늦은 저장이 들어가지 않게). 부족한 것: 1-3, 1-7의 연결 확장. 완료 조건 테스트: `TestStoreDesignTurnStop`(pending만 정지·시각 저장·재open 후 pending 아님·다른 대화/초안/첨부 유지·reply와 단일 승자), `TestStoreDesignTurnRun`(기존 SetDesignTurnRun의 pending 연결 유지·정지 뒤 연결 거부를 구별·정지 finish는 run/메타만 보완하고 표시 유지), `TestStoreDesignTurnDraft`(정지 뒤 해당 턴 save 거부·정지 전 save 유지). 변경 허용 경로: `core/store/design_stops.go`, `core/store/design_stops_test.go`, `core/store/design_chats.go`, `core/store/design_chats_test.go`, `docs/core/design/05-storage.md`, `docs/design/design-progress.md`. touches: `core/store/design_stops.go`, `core/store/design_chats.go`, `docs/core/design/05-storage.md`, `docs/design/design-progress.md`. deps: `design-progress/design-progress`.

brief — 왜: cancel만으로는 재시작 때 다시 실행되는 것과 늦은 저장을 막지 못한다. 무엇을: 정지·조건부 저장을 턴에 영속 적용한다. 어떻게: G-137의 SetDesignTurnRun을 확장하고 기존 pending 조건·SQLite 쓰기 lock을 쓴다. 아직 아무도 부르지 않으므로 동작은 바뀌지 않는다.

2. **`design-cancel` — 해당 설계 생성만 멈춘다** (약 300줄) — §2, §3의 engine·HTTP. 부족한 것: 1-3, 1-7의 연결 재사용. 완료 조건 테스트: `TestDesignTurnCancel`(붙잡은 provider context 취소·run interrupted·worktree 정리·정지 표시 보존·다른 Task/brief/대화 비간섭), `TestDesignTurnStopReset`(시작/연결 경합과 reset에서 정지 턴 재실행 없음·연결 DB 오류에 열린 run 방치 없음·일반 interrupted는 기존 재시작), `TestDesignTurnLateReply`(늦은 reply/save 무효·다음 메시지는 정리 뒤 실행), `TestDesignStopWhilePaused`(실행 정지 모드에서도 job 취소), `TestConsoleDesignAPI`(연결한 실제 run의 정리 중 상태·종료 뒤 해제), `TestConsoleDesignStop`(정확한 chat/turn 200과 wake, 잘못된 값 400·없음 404·다른 대화/완료/등록됨 409·cross-site 403·거부 무변경, engine save_draft가 `SaveDesignTurnDraft`를 써서 200 뒤 같은 턴 저장이 거부됨). 변경 허용 경로: `core/engine/designer.go`, `core/engine/designer_stop.go`, `core/engine/designer_stop_test.go`, `core/engine/types.go`, `core/engine/scheduler.go`, `cmd/theora/console_design.go`, `cmd/theora/console_design_test.go`, `cmd/theora/console_design_stop.go`, `cmd/theora/console_design_stop_test.go`, `cmd/theora/console_write.go`, `docs/core/design/17-11-console.md`, `docs/design/designer-chat.md`. touches: `core/engine/designer.go`, `core/engine/designer_stop.go`, `core/engine/types.go`, `core/engine/scheduler.go`, `cmd/theora/console_design.go`, `cmd/theora/console_design_stop.go`, `cmd/theora/console_write.go`, `docs/core/design/17-11-console.md`, `docs/design/designer-chat.md`. deps: `turn-stop`.

brief — 왜: 정지 의도만 저장해서는 실제 요청을 멈췄다고 할 수 없다. 무엇을: 해당 designer job만 취소하고 정리한다. 어떻게: 기존 시작 연결·job context·tick·closeStage·reset과 HTTP 검증·wake를 쓰며, 엔진의 조건부 저장과 정지 HTTP를 같은 Task에서 연다. 전역 정지는 호출하지 않는다.

3. **`chat-layout` — 입력창과 초안 패널을 정리한다** (약 200줄) — §2, §3의 UI 상태, §4. 부족한 것: 1-1, 1-4, 1-7의 진행 UI 유지. 완료 조건 테스트: `TestConsoleDesignControls`(pending 클릭의 정확한 stop·Ctrl+Enter 전송 전용·중복 방지·오류 입력/첨부 보존·제거한 × 배선 없음·진행 로그 배선 유지·등록 배선을 새로 만들지 않음 — base에 있으면 동작 유지, 없으면 없음), `TestConsoleDesignPanel`(panel-tabs·선택 속성·복사/localStorage 유지·우상단 토글과 overlay 위 배치). 브라우저 확인 `설계 입력과 패널`(밝은/어두운·375px에서 승인 배치·안쪽 전송·실제 정지→정리→전송·hover/포커스·패널 전후 토글 동일 좌표·긴 이름과 첨부 가로 넘침 없음·진행 표시 접기/펼치기 유지). 변경 허용 경로: `cmd/theora/console/design.js`, `cmd/theora/console/console.css`, `cmd/theora/console_design_test.go`, `cmd/theora/console_design_controls_test.go`, `docs/design/design-chat-ui.md`. touches: `cmd/theora/console/design.js`, `cmd/theora/console/console.css`, `docs/design/design-chat-ui.md`. deps: `design-cancel`.

brief — 왜: 입력 도구와 패널이 무겁고 정지·토글을 찾기 어렵다. 무엇을: 승인한 입력 배치·테두리 없는 컨트롤/탭·고정 토글. 어떻게: 기존 composer·첨부·모델·panel-tabs·진행 표시와 개별 stop 경계를 쓴다.

4. **`chat-context` — 컨텍스트를 측정 모델에 맞춘다** (약 150줄) — §2, §5.3. 부족한 것: 1-6. 완료 조건 테스트: `TestDesignContextModel`(실제=spec 창 대응·다른 실제 모델의 확실한 창만 사용·미확인 0·Last 본 응답을 쓰며 delta 오인 없음), `TestConsoleDesignContext`(context_model/context_turn과 used/window 대응·실패/정지 유효 측정 보존·없는 측정에 이전 값을 최신 턴 값으로 대입하지 않음·이전 관측은 원래 턴으로 표시). 변경 허용 경로: `core/engine/designer.go`, `core/engine/designer_context_test.go`, `cmd/theora/console_design.go`, `cmd/theora/console_design_context_test.go`, `docs/design/design-chat-ui.md`. touches: `core/engine/designer.go`, `cmd/theora/console_design.go`, `docs/design/design-chat-ui.md`. deps: `design-cancel`.

brief — 왜: 다른 실제 모델에 최초 모델의 창을 붙이면 점유율이 틀린다. 무엇을: 측정값·모델·턴·확실한 창을 함께 반환한다. 어떻게: agent Last·기존 역할 설정과 config 해석을 쓰고 새 provider 조회나 추정은 하지 않는다.

5. **`chat-reading` — 읽는 위치와 대화 표시를 맞춘다** (약 240줄) — §2, §5. 부족한 것: 1-2, 1-5, 1-6, 1-7의 외부 스크롤 통합. 완료 조건 테스트: `TestConsoleDesignReading`(하단/anchor 보정·resize/이미지/observer 해제·공유 제목·현지 날짜/HH:MM·선택 모델 비교와 미확인 문구 배선·진행 node/커서 보존과 외부 보정 통합). 브라우저 확인 `설계 읽는 위치`(하단에서 전송/답/입력 확대·축소/첨부/이미지 로딩/패널 토글/진행 로그 펼침과 갱신 뒤 하단, 위로 읽으면 동일 메시지·상대 위치 유지하고 전송해도 점프 없음, 입력 겹침 없음·새 대화 하단·SSE 요청 중 입력 보존·진행 로그 커서/열림 상태 유지, 현지 자정 사용자/답 날짜 경계·목록/머리 일치·초안이 빈 대화의 title, 모델 변경 시 다음 요청 확인→해당 모델 실측 비율·미측정/창 미확인 구별, 밝은/어두운·375px). 변경 허용 경로: `cmd/theora/console/design.js`, `cmd/theora/console/console.css`, `cmd/theora/console_design_test.go`, `cmd/theora/console_design_reading_test.go`, `docs/design/design-chat-ui.md`, `docs/design/design-progress.md`. touches: `cmd/theora/console/design.js`, `cmd/theora/console/console.css`, `docs/design/design-chat-ui.md`, `docs/design/design-progress.md`. deps: `chat-layout`, `chat-context`.

brief — 왜: 새 답과 입력 확대가 읽는 위치를 잃게 하고 표시 대상이 다르다. 무엇을: 읽는 위치·시각·제목·선택 모델 점유율을 일관되게 보인다. 어떻게: 로그 하단 규칙·메시지 키·기존 시각/제목·측정 API·진행 node를 재사용하며 누적 합산하지 않는다.
