# Telegram 알림을 기기별 PWA 푸시로 바꾼다 — 등록 설계 보충

기본 설계는 docs/design/telegram-to-push.md의 §0–§8 전체이며 그대로 적용한다. 이 보충은 2026-10-27 사용자가 승인한 전달 턴 출처 변경을 §4·§6 및 관련 미완료 Task에 반영한다. 아래 명시한 부분만 기본 설계보다 우선하며 나머지 결과·경계·의존·검사·활성화 조건을 대체하거나 축소하지 않는다. 설계 파일의 등록 당시 경로 목록은 다시 쓰지 않고 현재 등록 Task의 allowed/touches를 적용한다.

## §4 사건 출처 보충

telegram-to-push/push-notices 검토 지적 1의 원인은 삭제 방지 표식을 실제 생성 대상 턴의 출처 증거로 사용한 것이다. core/store/assistant.go의 addInputChat은 원본 chat/turn key를 저장하지만 생성된 대상 턴의 출처를 연결하지 않았고, 일반 입력의 수용 경계는 newchat:·carried:를 허용했다. 따라서 삭제 후 같은 접미를 가진 사용자 입력을 접두와 삭제 표식으로 판정해서는 안 된다.

전달 첫 입력 알림은 전용 생성 시점에 기록된 실제 대상 chat/turn 출처 사실만 근거로 한다. AddTopicChat의 깨끗한/오염 입력과 AddForwardChat의 버튼 keep=false/도구 keep=true를 함께 조사하고 실제 새 대상 생성과 같은 writer transaction에서 별도 출처 사실을 저장한다. 기존 입력 우선 반환에는 출처를 소급 기록하지 않는다. 일반 입력의 콘솔 turnInput과 store AcceptDesignTurn 등 모든 수용 경계에서 newchat:·carried:를 handover:·forward:와 함께 중복 조회 전에 거부한다. 전용 생성과 기존 자료 조회는 유지한다.

과거 DB 및 출처를 기록하지 않는 이전 writer가 만든 출처 불명 턴은 전달 첫 입력 알림에서만 제외한다. 완료 답·안내·오류는 기존 완료/제외 규칙대로 계속 알린다. 본문·번호·시각·접두와 삭제 표식 조합으로 출처를 추측하거나 과거 사용자 입력에 출처를 소급 부여하지 않는다. 기존 대화 내용을 삭제·재작성하지 않는다. 넘김 생성·권한 확대나 넘김 자체 push를 추가하지 않는다. 일반 사건 target, 프로젝트별 사건 key, baseline, 운영 사건과 감시 분리는 기존 설계를 유지한다.

## §6 단일 저장 사실과 이전 보충

기존 다섯 종류의 표식과 newchat 삭제 중복 방지 key의 의미는 바꾸지 않는다. 별도 알림 출처는 기존 chat_marks 논리 경계와 단일 물리 저장소에 최소 추가 key로 저장한다. 새 표·복사본·이중 쓰기·판본 플래그를 만들지 않는다. 새 유효 key의 VIEW 투영과 INSERT 검증을 일치시키며 기존 표식·메타와 구 직접 writer의 동작을 보존한다. 전송 행이나 잘못된 key는 출처로 승격하지 않는다.

기존 VIEW는 CREATE VIEW IF NOT EXISTS만으로 갱신되지 않는다. push-notices에서 Open의 설치·기존 VIEW 갱신을 같은 immediate transaction으로 원자 처리한다. DESIGN §5.1–§5.2·§5.5의 파싱되는 schema와 §20.1·§20.5·§20.12 및 §19.11을 동작 변경과 같은 Task에서 현행화한다. done인 chat-marks는 변경하지 않는다. 최종 물리 TABLE 전환은 push-notices에서 앞당기지 않는다.

notice-open은 새 출처의 유효 투영·INSERT 검증·기존 VIEW 갱신과 초기/기존/VIEW/최종 TABLE 재열기 보존을 포함한다. 실제 준비 Open의 새 연결에서 일반 대화·표식 쓰기 후 닫기·재Open에도 출처와 메타가 유지되어야 한다. 최종 TABLE에서 전용 표·VIEW/trigger·보고자 예약 행을 다시 설치하지 않는 잠금 경계는 그대로다.

drop-notice-tables는 초기/중간 미실행/VIEW/TABLE 네 출발 상태의 원자 이전에서 기존 다섯 표식과 새 대상 chat/turn 출처·메타를 함께 보존한다. 유효 투영·직접 이전·최종 INSERT 검증은 같은 사실을 보존한다. 최종 전환 → 고정한 준비 착륙본 설치 fixture의 새 연결/일반 쓰기/닫기 → 최종 재Open 검사에 출처 보존을 포함한다. fixture와 실제 준비 Open의 대응을 검토자에게 제공하며 이전 바이너리 실행을 주장하지 않는다. 준비 판본 활성화와 엔진·공유 UI·자동 복귀 실행 파일 포함 관계 관측, 실패 rollback, 기존 자료·번호 보존 조건은 그대로 유지한다. 운영 DB 수동 변경은 없다.

## §8 관련 Task와 검증 보충

현재 등록된 push-notices, notice-open, drop-notice-tables spec과 allowed/touches가 위 보충의 구현 분담이다. 다른 Task 및 done인 chat-marks의 등록 내용은 변경하지 않는다.

push-notices: TestDesignNotices는 삭제된 실제 전달 표식과 같은 접미의 사용자 입력 미알림, 새 실제 대상만 첫 입력 알림, 출처 불명 턴의 완료 출력 유지, 깨끗한/오염 주제·버튼/도구 전달을 검사한다. TestDesignTurns·TestConsoleChat은 두 예약 접두를 기존 request_id 중복 조회 전에 거부하고 전용 생성·기존 조회를 유지하는지 검사한다. TestChatMarks·TestNewChatChoice는 기존 입력 우선과 삭제 후 중복 거부를 유지하며 무소급·두 연결 중복 생성·출처 기록 실패 시 대화/턴/첨부/삭제 표식의 전체 rollback·옛 VIEW 갱신·잘못된 key 거부·재Open을 검사한다. TestPushNotices의 원래 사건·비용·재open·저장 실패 조건은 유지한다.

notice-open: TestNoticeOpen에 새 출처와 메타의 실제 준비 Open 새 연결 쓰기·재열기 보존을 포함한다. drop-notice-tables: TestNoticeDataChange에 네 상태의 직접 이전과 교차판본 새 연결 순환의 출처·메타 보존을 포함한다. 지정된 중복 최상위 계약 통합 외에 일반 테스트를 삭제·skip하거나 단언을 약화하지 않는다.

구현자는 작성·변경한 계약과 gofmt·해당 패키지 structurecheck를 실행하고 결과를 기록한다. checks는 []이며 전체 검사는 gate가 한다. 독립 검토를 거친다. 이 등록 보충은 사용자 판단과 재개 지시의 반영이며 구현·검증·병합 완료 증거가 아니다. 실제 폰 수신과 착륙 뒤 화면 확인은 원래 설계대로 미확인이다.